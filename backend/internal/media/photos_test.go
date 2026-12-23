package media

import (
	"bytes"
	"context"
	"database/sql"
	"image"
	"image/png"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/exifmeta/exiftest"
)

func newTestService(t *testing.T) (*Service, *sql.DB) {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s, err := NewService(conn, filepath.Join(dir, "media"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s, conn
}

func TestBackfillMetadata(t *testing.T) {
	s, conn := newTestService(t)
	ctx := context.Background()
	photo := exiftest.JPEG(exiftest.Photo{Make: "SONY", Model: "ILCE-7M4", DateTimeOrig: "2024:05:01 13:45:10"}, 8, 8)
	m, err := s.Save(ctx, "a.jpg", bytes.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Save(ctx, "b.mp4", bytes.NewReader([]byte("video")))
	if err != nil {
		t.Fatal(err)
	}

	// 이번 기능 전에 올린 파일처럼 만든다 (마이그레이션 직후 상태).
	if _, err := conn.ExecContext(ctx, `UPDATE media SET camera_make = NULL, camera_model = NULL, device_key = NULL,
		taken_at = NULL, meta_version = 0, sort_at = substr(created_at, 1, 19) || '.000'`); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, m.ID)
	if got.Camera != nil {
		t.Fatalf("precondition: camera = %+v", got.Camera)
	}

	n, err := s.BackfillMetadata(ctx)
	if err != nil || n != 2 {
		t.Fatalf("backfill = %d, %v", n, err)
	}
	got, _ = s.Get(ctx, m.ID)
	if got.Camera == nil || got.Camera.DeviceID != "sony-ilce-7m4" || got.TakenAt == nil || *got.TakenAt != "2024-05-01T13:45:10" {
		t.Errorf("after backfill = %+v", got.PhotoInfo)
	}
	if got.SortAt != "2024-05-01T13:45:10.000" {
		t.Errorf("sortAt = %q", got.SortAt)
	}
	gv, _ := s.Get(ctx, v.ID)
	if want := gv.CreatedAt.In(s.loc).Format(sortLayout); gv.SortAt != want {
		t.Errorf("video sortAt = %q, want %q", gv.SortAt, want)
	}

	// 두 번째 실행은 할 일이 없다.
	if n, err := s.BackfillMetadata(ctx); err != nil || n != 0 {
		t.Errorf("second backfill = %d, %v", n, err)
	}
}

func TestSortAtUsesServerTimezoneForUploads(t *testing.T) {
	s, _ := newTestService(t)
	s.loc = time.FixedZone("KST", 9*3600)
	s.now = func() time.Time { return time.Date(2026, 12, 12, 20, 30, 0, 0, time.UTC) } // 한국 시각 12-13 05:30
	m, err := s.Save(context.Background(), "x.png", bytes.NewReader([]byte("\x89PNG\r\n\x1a\n")))
	if err != nil {
		t.Fatal(err)
	}
	if m.SortAt != "2026-12-13T05:30:00.000" {
		t.Errorf("sortAt = %q", m.SortAt)
	}
	if got := s.Today().Format(time.DateOnly); got != "2026-12-13" {
		t.Errorf("Today = %s", got)
	}
}

func TestCursorRoundTrip(t *testing.T) {
	c := encodeCursor("2024-05-01T13:45:10.000", "0193-abc")
	sortAt, id, ok := decodeCursor(c)
	if !ok || sortAt != "2024-05-01T13:45:10.000" || id != "0193-abc" {
		t.Errorf("decode = %q %q %v", sortAt, id, ok)
	}
	for _, bad := range []string{"", "!!!", encodeCursor("", "x"), "bm8tc2VwYXJhdG9y"} {
		if _, _, ok := decodeCursor(bad); ok {
			t.Errorf("decodeCursor(%q) ok", bad)
		}
	}
}

func TestValidators(t *testing.T) {
	for d, want := range map[string]bool{"2024": true, "2024-05": true, "2024-05-01": true, "2024-5": false, "2024-13": false, "2024-05-32": false, "": false} {
		if ValidDate(d) != want {
			t.Errorf("ValidDate(%q) != %v", d, want)
		}
	}
	for d, want := range map[string]bool{"unknown": true, "sony-ilce-7m4": true, "Sony": false, "a--b": false, "-a": false, "a b": false} {
		if ValidDevice(d) != want {
			t.Errorf("ValidDevice(%q) != %v", d, want)
		}
	}
}

// 가로·세로는 EXIF 값이 아니라 파일의 실제 픽셀 크기다 (편집본은 EXIF 크기가 원본 그대로 남는다).
func TestPixelSizeFromFileHeader(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	photo := exiftest.JPEG(exiftest.Photo{Make: "SONY", Model: "ILCE-7M4", PixelX: 6000, PixelY: 4000}, 12, 8)
	m, err := s.Save(ctx, "a.jpg", bytes.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, m.ID)
	if got.Width == nil || got.Height == nil || *got.Width != 12 || *got.Height != 8 {
		t.Errorf("jpeg size = %v x %v", got.Width, got.Height)
	}

	// EXIF 가 없는 PNG 도 크기가 나온다.
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 5, 7))); err != nil {
		t.Fatal(err)
	}
	p, err := s.Save(ctx, "b.png", &buf)
	if err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, p.ID)
	if got.Width == nil || *got.Width != 5 || *got.Height != 7 {
		t.Errorf("png size = %v x %v", got.Width, got.Height)
	}
}

// PNG·WebP 편집본은 EXIF 가 없지만 원본의 촬영 시각을 그대로 갖는다.
func TestEditKeepsCaptureTime(t *testing.T) {
	s, conn := newTestService(t)
	ctx := context.Background()
	photo := exiftest.JPEG(exiftest.Photo{Make: "SONY", Model: "ILCE-7M4", DateTimeOrig: "2024:05:01 13:45:10", OffsetTimeOrig: "+09:00"}, 8, 8)
	src, err := s.Save(ctx, "a.jpg", bytes.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	pngBytes := func() *bytes.Buffer {
		var buf bytes.Buffer
		if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
			t.Fatal(err)
		}
		return &buf
	}
	e1, err := s.SaveEdit(ctx, src, "a 편집본.png", pngBytes(), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	e2, err := s.SaveEdit(ctx, e1, "a 편집본.png", pngBytes(), `{}`)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := s.Save(ctx, "screenshot.png", pngBytes())
	if err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		for _, id := range []string{e1.ID, e2.ID} {
			got, err := s.Get(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if got.TakenAt == nil || *got.TakenAt != "2024-05-01T13:45:10+09:00" || got.SortAt != src.SortAt {
				t.Errorf("%s: takenAt = %v, sortAt = %q", when, got.TakenAt, got.SortAt)
			}
		}
		if got, _ := s.Get(ctx, plain.ID); got.TakenAt != nil {
			t.Errorf("%s: plain takenAt = %v", when, *got.TakenAt)
		}
	}
	if e1.TakenAt == nil || *e1.TakenAt != *src.TakenAt {
		t.Errorf("SaveEdit takenAt = %v", e1.TakenAt)
	}
	check("save")

	// 이 기능 전에 저장한 편집본은 서버를 시작할 때 채운다 (파일은 다시 읽지 않는다).
	if _, err := conn.ExecContext(ctx, `UPDATE media SET taken_at = NULL, taken_offset = NULL,
		sort_at = substr(created_at, 1, 19) || '.000' WHERE source_id IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	if n, err := s.BackfillMetadata(ctx); err != nil || n != 0 {
		t.Fatalf("backfill = %d, %v", n, err)
	}
	check("backfill")
}

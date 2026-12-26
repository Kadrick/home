package gallery

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/exifmeta/exiftest"
	"github.com/Kadrick/home/backend/internal/media"
)

type fixture struct {
	g     *Service
	media *media.Service
	dir   string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mediaDir := filepath.Join(dir, "media")
	ms, err := media.NewService(conn, mediaDir, log)
	if err != nil {
		t.Fatal(err)
	}
	g, err := New(conn, ms, mediaDir, log)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{g: g, media: ms, dir: mediaDir}
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (f *fixture) save(t *testing.T, name string, data []byte) media.Media {
	t.Helper()
	m, err := f.media.Save(context.Background(), name, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestListPaginationNewestCaptureFirst(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	taken := func(at string) media.Media {
		return f.save(t, "p.jpg", exiftest.JPEG(exiftest.Photo{Make: "SONY", DateTimeOrig: at}, 20, 10))
	}
	// 올린 순서와 공개한 순서 모두 촬영 순서와 다르다.
	mid := taken("2025:05:01 10:00:00")
	burst1 := taken("2025:08:03 14:05:33") // 같은 초에 찍은 두 장은 id 가 큰 것이 먼저
	burst2 := taken("2025:08:03 14:05:33")
	old := taken("2024:01:01 09:00:00")
	noDate := f.save(t, "p.jpg", jpegBytes(t, 20, 10)) // 촬영 시각이 없으면 업로드 시각(지금)
	taken("2025:12:25 00:00:00")                       // 공개하지 않은 사진은 나오지 않는다
	for _, m := range []media.Media{noDate, burst2, mid, burst1, old} {
		if _, err := f.g.Publish(ctx, m.ID); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{noDate.ID, burst2.ID, burst1.ID, mid.ID, old.ID}

	var got []string
	cursor := ""
	for page := 0; ; page++ {
		items, next, err := f.g.List(ctx, 2, cursor)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			got = append(got, it.ID)
		}
		if next == "" {
			break
		}
		if page > 5 {
			t.Fatal("페이지가 끝나지 않습니다")
		}
		cursor = next
	}
	if !slices.Equal(got, want) {
		t.Errorf("순서 = %v, want %v", got, want)
	}

	// 페이지를 넘기는 사이 마지막 사진의 공개를 취소해도 이어서 볼 수 있다.
	_, next, err := f.g.List(ctx, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.g.Unpublish(ctx, burst2.ID); err != nil {
		t.Fatal(err)
	}
	if items, _, err := f.g.List(ctx, 1, next); err != nil || len(items) != 1 || items[0].ID != burst1.ID {
		t.Errorf("공개 취소 뒤 다음 페이지 = %v, %v", items, err)
	}

	if _, _, err := f.g.List(ctx, 2, "!!not-a-cursor"); !errors.Is(err, ErrBadCursor) {
		t.Errorf("bad cursor: err = %v", err)
	}
}

// 이미 공개한 사진을 다시 공개해도 공개 시각은 바뀌지 않는다.
func TestPublishAgainKeepsTime(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.save(t, "p.jpg", jpegBytes(t, 20, 10))
	base := time.Date(2026, 12, 13, 7, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{base, base.Add(time.Hour)} {
		f.g.now = func() time.Time { return at }
		it, err := f.g.Publish(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !it.PublishedAt.Equal(base) {
			t.Errorf("publishedAt = %v, want %v", it.PublishedAt, base)
		}
	}
}

func TestPreviewGeneratesOnceForConcurrentRequests(t *testing.T) {
	f := newFixture(t)
	m := f.save(t, "big.jpg", jpegBytes(t, 2500, 1500))

	var wg sync.WaitGroup
	paths := make([]string, 8)
	errs := make([]error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			size := SizeThumb
			if i%2 == 0 {
				size = SizeDisplay
			}
			paths[i], errs[i] = f.g.Preview(context.Background(), m, size)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(f.dir, "derived", m.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("파생본 파일 = %v, want 썸네일·크게 보기 2개 (임시 파일이 남으면 안 됨)", names)
	}
}

func TestPreviewRemovesStaleVersions(t *testing.T) {
	f := newFixture(t)
	m := f.save(t, "a.jpg", jpegBytes(t, 100, 100))
	dir := filepath.Join(f.dir, "derived", m.ID)
	os.MkdirAll(dir, 0o755)
	old := filepath.Join(dir, "v0-thumb.jpg")
	os.WriteFile(old, []byte("old"), 0o644)

	if _, err := f.g.Preview(context.Background(), m, SizeThumb); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("예전 버전 파생본이 남아 있습니다")
	}
}

func TestBrokenFileIsRememberedUntilForget(t *testing.T) {
	f := newFixture(t)
	m := f.save(t, "broken.jpg", []byte("\xFF\xD8\xFF garbage"))
	if m.MimeType != "image/jpeg" {
		t.Fatalf("mime = %s", m.MimeType)
	}
	ctx := context.Background()
	if _, err := f.g.Preview(ctx, m, SizeThumb); !errors.Is(err, ErrNoPreview) {
		t.Fatalf("err = %v, want ErrNoPreview", err)
	}
	if _, ok := f.g.failed.Load(m.ID); !ok {
		t.Error("실패한 미디어를 기억해야 합니다")
	}
	if _, err := f.g.Publish(ctx, m.ID); !errors.Is(err, ErrNoPreview) {
		t.Errorf("publish: err = %v, want ErrNoPreview", err)
	}
	f.g.Forget(m.ID)
	if _, ok := f.g.failed.Load(m.ID); ok {
		t.Error("Forget 뒤에는 잊어야 합니다")
	}
}

func TestStatusAndNotFound(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	m := f.save(t, "a.png", nil)
	if _, public, err := f.g.Status(ctx, m.ID); err != nil || public {
		t.Errorf("Status = %v, %v", public, err)
	}
	const missing = "0190a0b0-0000-7000-8000-000000000000"
	if _, _, err := f.g.Status(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Errorf("Status(missing) err = %v", err)
	}
	if err := f.g.Unpublish(ctx, missing); !errors.Is(err, ErrNotFound) {
		t.Errorf("Unpublish(missing) err = %v", err)
	}
	if _, err := f.g.PublicMedia(ctx, m.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("비공개 사진의 PublicMedia err = %v", err)
	}
	if err := f.g.Forget("../../etc"); err != nil {
		t.Errorf("Forget 은 id 가 아닌 값을 무시해야 합니다: %v", err)
	}
}

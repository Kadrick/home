package autotag

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/media"
)

type recordingSink struct {
	mu  sync.Mutex
	got map[string][]Label
	err error
}

func (s *recordingSink) ApplyAutoTags(ctx context.Context, id string, labels []Label, partial bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.got == nil {
		s.got = map[string][]Label{}
	}
	s.got[id] = labels
	return s.err
}

// pathAnalyzer 는 분석기가 받은 파일이 EXIF 없는 JPEG 파생본인지 확인하려고 기록한다.
type pathAnalyzer struct {
	fakeAnalyzer
	mu    sync.Mutex
	paths []string
}

func (p *pathAnalyzer) Analyze(ctx context.Context, img Image) ([]Label, error) {
	p.mu.Lock()
	p.paths = append(p.paths, img.Path)
	p.mu.Unlock()
	return p.fakeAnalyzer.Analyze(ctx, img)
}

type env struct {
	media *media.Service
	tags  *Service
}

func newEnv(t *testing.T, a Analyzer, sink TagSink) env {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	log := slog.New(slog.DiscardHandler)
	mediaDir := filepath.Join(dir, "media")
	msvc, err := media.NewService(conn, mediaDir, log)
	if err != nil {
		t.Fatal(err)
	}
	gal, err := gallery.New(conn, msvc, mediaDir, log)
	if err != nil {
		t.Fatal(err)
	}
	svc := New(conn, msvc, gal, Options{Analyzer: a, MinConfidence: 0.5, Sink: sink, Timeout: 5 * time.Second})
	return env{media: msvc, tags: svc}
}

func jpegBytes(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 80, 60))
	for y := range 60 {
		for x := range 80 {
			img.Set(x, y, color.RGBA{uint8(x * 3), 150, uint8(y * 4), 255})
		}
	}
	var buf bytes.Buffer
	jpeg.Encode(&buf, img, nil)
	return buf.Bytes()
}

func (e env) save(t *testing.T, name string, data []byte) media.Media {
	t.Helper()
	m, err := e.media.Save(context.Background(), name, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// run 은 Run 을 돌리고 cond 가 참이 될 때까지 기다린 뒤 멈춘다.
func (e env) runUntil(t *testing.T, cond func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.tags.Run(ctx) }()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("timed out waiting for analysis")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil && !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func (e env) status(t *testing.T, id string) Analysis {
	t.Helper()
	a, err := e.tags.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestServiceAnalyzesUploadsAndBackfill(t *testing.T) {
	a := &pathAnalyzer{fakeAnalyzer: fakeAnalyzer{name: "fake", labels: []Label{
		{Tag: "portrait", Confidence: 0.9}, {Tag: "cosplay", Confidence: 0.55},
		{Tag: "night", Confidence: 0.2},   // 기준(0.5) 미만 → 버림
		{Tag: "selfie", Confidence: 0.99}, // 목록 밖 → 버림
	}}}
	sink := &recordingSink{}
	e := newEnv(t, a, sink)
	ctx := context.Background()

	old := e.save(t, "old.jpg", jpegBytes(t)) // 자동 태깅 전에 올라온 사진 (Run 시작 때 큐에 들어감)
	fresh := e.save(t, "new.jpg", jpegBytes(t))
	if err := e.tags.Enqueue(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	text := e.save(t, "note.txt", []byte("hello"))
	if err := e.tags.Enqueue(ctx, text); err != nil {
		t.Fatal(err)
	}
	heic := e.save(t, "raw.heic", append([]byte("\x00\x00\x00\x18ftypheic"), make([]byte, 64)...))

	if s := e.status(t, fresh.ID).Status; s != StatusPending {
		t.Fatalf("fresh: %s", s)
	}
	e.runUntil(t, func() bool {
		return e.status(t, old.ID).Status == StatusDone && e.status(t, fresh.ID).Status == StatusDone &&
			e.status(t, heic.ID).Status != StatusPending
	})

	got := e.status(t, fresh.ID)
	if got.Analyzer != "fake" || len(got.Labels) != 2 || got.Labels[0].Tag != "portrait" || got.Labels[1].Tag != "cosplay" ||
		got.Labels[0].Analyzer != "fake" || got.UpdatedAt == nil {
		t.Fatalf("analysis %+v", got)
	}
	if len(sink.got[fresh.ID]) != 2 || len(sink.got[old.ID]) != 2 {
		t.Fatalf("sink %+v", sink.got)
	}
	if s := e.status(t, text.ID).Status; s != StatusNone {
		t.Errorf("text file should not be analyzed: %s", s)
	}
	if heic.Type != media.KindImage || gallery.CanPreview(heic) {
		t.Fatalf("test setup: heic should be an image without preview: %+v", heic)
	}
	if s := e.status(t, heic.ID).Status; s != StatusSkipped {
		t.Errorf("heic: %s", s)
	}
	for _, p := range a.paths {
		if !strings.Contains(filepath.ToSlash(p), "/derived/") {
			t.Errorf("analyzer should get the EXIF-free derivative, got %s", p)
		}
	}
	counts, err := e.tags.Counts(ctx)
	if err != nil || counts[StatusDone] != 2 {
		t.Fatalf("counts %v %v", counts, err)
	}
}

func TestServiceFailureAndRetry(t *testing.T) {
	a := &fakeAnalyzer{name: "flaky", err: errors.New("api down")}
	e := newEnv(t, a, nil)
	m := e.save(t, "a.jpg", jpegBytes(t))
	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusFailed })
	if got := e.status(t, m.ID); !strings.Contains(got.Error, "api down") {
		t.Fatalf("%+v", got)
	}

	// 다음 실행 때 실패 건을 자동으로 다시 시도한다
	a.set([]Label{{Tag: "food", Confidence: 0.8}}, nil)
	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusDone })
	if got := e.status(t, m.ID); got.Error != "" || got.Labels[0].Tag != "food" {
		t.Fatalf("%+v", got)
	}
}

func TestServiceGivesUpAfterRetries(t *testing.T) {
	a := &fakeAnalyzer{name: "broken", err: errors.New("nope")}
	e := newEnv(t, a, nil)
	m := e.save(t, "a.jpg", jpegBytes(t))
	for range maxAutoRetry {
		before := a.callCount()
		e.runUntil(t, func() bool { return a.callCount() > before && e.status(t, m.ID).Status == StatusFailed })
	}
	calls := a.callCount()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	e.tags.Run(ctx)
	if a.callCount() != calls {
		t.Fatal("should stop retrying automatically after maxAutoRetry")
	}
	// 직접 다시 분석은 언제든 된다
	if err := e.tags.Enqueue(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	e.runUntil(t, func() bool { return a.callCount() > calls })
}

func TestServiceSinkError(t *testing.T) {
	a := &fakeAnalyzer{name: "fake", labels: []Label{{Tag: "food", Confidence: 0.8}}}
	e := newEnv(t, a, &recordingSink{err: errors.New("db locked")})
	m := e.save(t, "a.jpg", jpegBytes(t))
	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusFailed })
	if got := e.status(t, m.ID); !strings.Contains(got.Error, "apply tags") || len(got.Labels) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestServiceDisabled(t *testing.T) {
	e := newEnv(t, nil, nil)
	m := e.save(t, "a.jpg", jpegBytes(t))
	if e.tags.Enabled() || e.tags.Enqueue(context.Background(), m) != nil || e.tags.Run(context.Background()) != nil {
		t.Fatal("disabled service should be a no-op")
	}
	if s := e.status(t, m.ID).Status; s != StatusNone {
		t.Fatal(s)
	}
	var nilSvc *Service
	if nilSvc.Enabled() || nilSvc.AnalyzerName() != "" {
		t.Fatal("nil service")
	}
}

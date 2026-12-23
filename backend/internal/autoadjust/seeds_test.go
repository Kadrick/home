package autoadjust

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

// fakeTeacher 는 사진마다 밝기 +0.3, 노출 0.2 를 정답으로 준다. fail 에 든 id 는 실패한다.
type fakeTeacher struct {
	mu     sync.Mutex
	graded []string // 받은 파생본 경로
	fail   map[string]bool
}

func (f *fakeTeacher) Name() string { return "fake-teacher" }

func (f *fakeTeacher) Grade(_ context.Context, path string, base imageedit.Adjust) (Correction, error) {
	f.mu.Lock()
	f.graded = append(f.graded, path)
	f.mu.Unlock()
	if f.fail[strings.TrimSuffix(filepath.Base(path), ".preview.jpg")] {
		return Correction{}, errors.New("teacher is tired")
	}
	base.Brightness += 0.3
	return Correction{Adjust: base, Grade: &imageedit.Grade{Exposure: 0.2}, Reason: "피부를 밝게"}, nil
}

// fakePreviews 는 원본 옆에 "<id>.preview.jpg" 를 만들어 준다 (실제는 EXIF 를 지운 파생본).
type fakePreviews struct{ dir string }

func (f fakePreviews) Preview(_ context.Context, m media.Media, size gallery.Size) (string, error) {
	if size != gallery.SizeDisplay {
		return "", errors.New("want display size")
	}
	path := filepath.Join(f.dir, m.ID+".preview.jpg")
	return path, os.WriteFile(path, []byte("preview"), 0o644)
}

func waitBootstrap(t *testing.T, s *Service) Status {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		st := s.Status(context.Background())
		if st.Bootstrap != nil && !st.Bootstrap.Running && !st.Training {
			return st
		}
		if time.Now().After(deadline) {
			t.Fatalf("bootstrap did not finish: %+v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// 상태를 읽는 도중에 처음 정답 만들기와 학습이 끝나도, 배우기 전 숫자와 "끝남"을 섞어서 돌려주면 안 된다.
// 웹은 끝났다고 하면 더 묻지 않으므로 옛 숫자가 화면에 남는다.
func TestStatusDoesNotMixOldSamplesWithFinishedBootstrap(t *testing.T) {
	s, store, _ := newFake(t, "ok", Config{})
	now := time.Now()
	s.boot = BootstrapStatus{Running: true, Total: 1, StartedAt: &now}
	store.onPairs = func() { // 학습기에 상태를 물은 뒤에 불린다
		s.mu.Lock()
		s.boot.Running, s.boot.Done = false, 1
		s.mu.Unlock()
	}
	if st := s.Status(context.Background()); !st.Bootstrap.Running {
		t.Fatalf("says finished with samples from before training: %+v", st)
	}
	if st := s.Status(context.Background()); st.Bootstrap.Running {
		t.Fatalf("next status should say finished: %+v", st)
	}
}

func TestBootstrapGradesTrainsAndYieldsToMyEdits(t *testing.T) {
	data := t.TempDir()
	s, store, log := newFakeIn(t, "ok", Config{}, data)
	teacher := &fakeTeacher{fail: map[string]bool{"p4": true}}
	s.SetTeacher(teacher, fakePreviews{dir: t.TempDir()})
	ctx := context.Background()

	for _, id := range []string{"p0", "p1", "p2", "p3", "p4", "p5", "p6", "p7"} {
		store.photo(t, id)
	}
	// 이미 편집한 사진(p1)과 편집본은 고르지 않는다.
	store.pairs = append(store.pairs, media.EditPair{EditID: "e1", Source: store.photos[1], Recipe: `{"adjust":{"warmth":0.2}}`})
	copyOf := jpegMedia("copy")
	copyOf.SourceID = "p0"
	store.photos = append(store.photos, copyOf)

	if st := s.Status(ctx); st.Teacher != "fake-teacher" || st.Bootstrap != nil {
		t.Fatalf("status before = %+v", st)
	}
	st, err := s.Bootstrap(ctx, nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Running || st.Total != 4 {
		t.Fatalf("started = %+v", st)
	}
	if _, err := s.Bootstrap(ctx, nil, 4); !errors.Is(err, ErrBootstrapping) && !errors.Is(err, ErrNoCandidates) {
		t.Fatalf("second bootstrap: %v", err)
	}
	final := waitBootstrap(t, s)
	// 후보 7장(p0,p2..p7) 중 고르게 4장: p0, p2, p4, p6. p4 는 실패.
	b := final.Bootstrap
	if b.Done != 3 || b.Failed != 1 || !strings.Contains(b.Error, "tired") || b.FinishedAt == nil {
		t.Fatalf("bootstrap = %+v", b)
	}
	if final.Seeds != 3 || final.Available != 4 || final.Samples != 4 {
		t.Fatalf("status after = %+v", final)
	}

	seeds, err := s.Seeds()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, sd := range seeds {
		ids = append(ids, sd.SourceID)
		if sd.Origin != "fake-teacher" || sd.Reason != "피부를 밝게" || sd.Adjust.Brightness != 0.3 || sd.Grade == nil || sd.Grade.Exposure != 0.2 || sd.Name == "" {
			t.Errorf("seed = %+v", sd)
		}
	}
	if strings.Join(ids, ",") != "p0,p2,p6" {
		t.Fatalf("seeded %v", ids)
	}
	if _, err := os.Stat(filepath.Join(data, "autoadjust", "seeds.json")); err != nil {
		t.Fatal(err)
	}

	// 학습기에 간 재료: 내 편집 1 + 정답 3. 정답의 사진은 원본 파일이다 (파생본이 아니라).
	var sent []sample
	raw, _ := os.ReadFile(log)
	if err := json.Unmarshal(raw, &sent); err != nil || len(sent) != 4 {
		t.Fatalf("sent %s %v", raw, err)
	}
	if sent[1].Image != store.FilePath(store.photos[0]) || sent[1].Target.Brightness != 0.3 || sent[1].Extra["exposure"] != 0.2 {
		t.Fatalf("seed sample = %+v", sent[1])
	}

	// 같은 사진을 내가 편집하면 내 편집이 이긴다.
	store.pairs = append(store.pairs, media.EditPair{EditID: "e2", Source: store.photos[0], Recipe: `{"adjust":{"contrast":-0.2}}`})
	if st := s.Status(ctx); st.Seeds != 2 || st.Available != 4 {
		t.Fatalf("after my edit = %+v", st)
	}
	// 마음에 안 드는 정답은 지운다.
	if err := s.DeleteSeed("p2"); err != nil {
		t.Fatal(err)
	}
	if st := s.Status(ctx); st.Seeds != 1 || st.Available != 3 {
		t.Fatalf("after delete = %+v", st)
	}
	// 새로 띄운 서비스도 파일에서 읽는다.
	again, _, _ := newFakeIn(t, "ok", Config{}, data)
	if seeds, _ := again.Seeds(); len(seeds) != 2 {
		t.Fatalf("reloaded %d seeds", len(seeds))
	}
}

func TestBootstrapByIDsAndErrors(t *testing.T) {
	ctx := context.Background()

	builtin, _, _ := newFake(t, "", Config{Mode: "builtin"})
	if _, err := builtin.Bootstrap(ctx, nil, 10); !errors.Is(err, ErrBuiltin) {
		t.Fatalf("builtin: %v", err)
	}
	s, store, _ := newFake(t, "ok", Config{})
	if _, err := s.Bootstrap(ctx, nil, 10); !errors.Is(err, ErrNoTeacher) {
		t.Fatalf("no teacher: %v", err)
	}
	s.SetTeacher(&fakeTeacher{}, fakePreviews{dir: t.TempDir()})
	if _, err := s.Bootstrap(ctx, nil, 10); !errors.Is(err, ErrNoCandidates) {
		t.Fatalf("no photos: %v", err)
	}
	store.photo(t, "a")
	store.photo(t, "b")
	video := media.Media{ID: "v", Type: media.KindVideo, MimeType: "video/mp4"}
	store.photos = append(store.photos, video)
	if _, err := s.Bootstrap(ctx, []string{"nope"}, 10); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}
	if _, err := s.Bootstrap(ctx, []string{"v"}, 10); !errors.Is(err, imageedit.ErrUnsupported) {
		t.Fatalf("video: %v", err)
	}
	st, err := s.Bootstrap(ctx, []string{"b"}, 10)
	if err != nil || st.Total != 1 {
		t.Fatalf("by id: %+v %v", st, err)
	}
	if final := waitBootstrap(t, s); final.Seeds != 1 || final.Samples != 1 {
		t.Fatalf("final = %+v", final)
	}
}

func TestMoveSeed(t *testing.T) {
	s := New(Config{Mode: "builtin"}, nil, t.TempDir(), slog.New(slog.DiscardHandler))
	if err := s.addSeeds(Seed{SourceID: "old", Name: "a.jpg", Reason: "밝게"}, Seed{SourceID: "other"}); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveSeed("none", media.Media{ID: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := s.MoveSeed("old", media.Media{ID: "new", Name: "b.jpg"}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Seeds()
	if err != nil || len(got) != 2 || got[0].SourceID != "new" || got[0].Name != "b.jpg" || got[0].Reason != "밝게" || got[1].SourceID != "other" {
		t.Errorf("seeds = %+v, %v", got, err)
	}
}

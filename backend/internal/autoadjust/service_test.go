package autoadjust

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

// 테스트 바이너리를 가짜 학습기로도 쓴다 (AUTOADJUST_FAKE 가 있으면 JSON 한 줄씩 응답).
func TestMain(m *testing.M) {
	if mode := os.Getenv("AUTOADJUST_FAKE"); mode != "" {
		fakeLearner(mode)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeLearner(mode string) {
	n, key := 0, ""
	out := bufio.NewWriter(os.Stdout)
	fmt.Fprintln(out, "loading model...") // 라이브러리가 찍는 잡음은 건너뛰어야 한다
	out.Flush()
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	for sc.Scan() {
		var req struct {
			ID       int64            `json:"id"`
			Op       string           `json:"op"`
			Image    string           `json:"image"`
			Baseline imageedit.Adjust `json:"baseline"`
			Samples  []sample         `json:"samples"`
			Tags     []string         `json:"tags"`
			TagsKey  string           `json:"tagsKey"`
		}
		_ = json.Unmarshal(sc.Bytes(), &req)
		var resp map[string]any
		switch req.Op {
		case "suggest":
			if mode == "crash" {
				os.Exit(3)
			}
			if mode == "slow" {
				time.Sleep(3 * time.Second)
			}
			a := req.Baseline
			a.Brightness += 0.1
			if len(req.Tags) > 0 { // 태그가 왔는지 테스트가 볼 수 있게
				a.Warmth = float64(len(req.Tags)) / 10
			}
			resp = map[string]any{"adjust": a, "extra": map[string]float64{"exposure": 0.2, "tint": 0.001, "background.blur": 0.4}, "method": "personal-v1", "samples": n}
		case "train":
			n, key = len(req.Samples), req.TagsKey
			if path := os.Getenv("FAKE_TRAIN_LOG"); path != "" {
				b, _ := json.Marshal(req.Samples)
				_ = os.WriteFile(path, b, 0o644)
			}
			resp = map[string]any{"samples": n, "method": "personal-v1", "trainedAt": "2026-12-18T00:00:00Z", "tagsKey": key, "subjects": map[string]int{"people": n},
				"tags":    []string{"category:night", "character:A:B"},
				"metrics": map[string]any{"folds": 5, "baselineMae": 0.1, "modelMae": 0.05}}
		case "status":
			resp = map[string]any{"samples": n, "method": "personal-v1", "trainedAt": nil, "metrics": map[string]any{}, "tagsKey": key}
		default:
			resp = map[string]any{"error": "unknown op"}
		}
		resp["id"] = req.ID
		b, _ := json.Marshal(resp)
		fmt.Fprintln(out, string(b))
		out.Flush()
	}
}

type fakeStore struct {
	dir    string
	pairs  []media.EditPair
	photos []media.Media // List 가 돌려줄 사진 (최신 것 먼저)

	onPairs func() // EditPairs 를 부를 때 끼어들 일 (순서가 얽히는 경우 재현용)

	held atomic.Int32 // LocalPath 로 빌려 가고 아직 돌려주지 않은 수
}

func (f *fakeStore) EditPairs(context.Context) ([]media.EditPair, error) {
	if f.onPairs != nil {
		f.onPairs()
	}
	return f.pairs, nil
}
func (f *fakeStore) FilePath(m media.Media) string { return filepath.Join(f.dir, m.Path) }
func (f *fakeStore) ReadFile(_ context.Context, m media.Media) ([]byte, error) {
	return os.ReadFile(f.FilePath(m))
}
func (f *fakeStore) LocalPath(_ context.Context, m media.Media) (string, func(), error) {
	p := f.FilePath(m) // 로컬 저장소처럼 파일이 있는지는 보지 않는다
	f.held.Add(1)
	var once sync.Once
	return p, func() { once.Do(func() { f.held.Add(-1) }) }, nil
}

func (f *fakeStore) Get(_ context.Context, id string) (media.Media, error) {
	for _, m := range f.photos {
		if m.ID == id {
			return m, nil
		}
	}
	for _, p := range f.pairs {
		if p.Source.ID == id {
			return p.Source, nil
		}
	}
	return media.Media{}, media.ErrNotFound
}

// List 는 두 장씩 끊어서 돌려준다 (페이지 넘김 확인용).
func (f *fakeStore) List(_ context.Context, opt media.ListOptions) ([]media.Media, string, error) {
	start := 0
	if opt.Cursor != "" {
		fmt.Sscan(opt.Cursor, &start)
	}
	end := min(len(f.photos), start+2)
	next := ""
	if end < len(f.photos) {
		next = fmt.Sprint(end)
	}
	return f.photos[start:end], next, nil
}

// photo 는 List 에 나올 사진을 만든다 (파일도 쓴다).
func (f *fakeStore) photo(t *testing.T, id string) media.Media {
	t.Helper()
	m := jpegMedia(id)
	m.Name = id + ".jpg"
	if err := os.WriteFile(f.FilePath(m), []byte("photo "+id), 0o644); err != nil {
		t.Fatal(err)
	}
	f.photos = append(f.photos, m)
	return m
}

func (f *fakeStore) add(t *testing.T, id, recipe string, typ, mime string) media.Media {
	t.Helper()
	src := media.Media{ID: id, Path: id + ".jpg", Type: typ, MimeType: mime}
	if err := os.WriteFile(f.FilePath(src), []byte("photo "+id), 0o644); err != nil {
		t.Fatal(err)
	}
	f.pairs = append(f.pairs, media.EditPair{EditID: "e" + fmt.Sprint(len(f.pairs)), Source: src, Recipe: recipe})
	return src
}

func newFake(t *testing.T, mode string, cfg Config) (*Service, *fakeStore, string) {
	return newFakeIn(t, mode, cfg, t.TempDir())
}

func newFakeIn(t *testing.T, mode string, cfg Config, dataDir string) (*Service, *fakeStore, string) {
	t.Helper()
	store := &fakeStore{dir: t.TempDir()}
	if cfg.Mode == "" {
		cfg.Mode = "command"
	}
	cfg.Command = []string{os.Args[0], "-test.run=^$"}
	if cfg.RetrainEvery == 0 {
		cfg.RetrainEvery = 5
	}
	if cfg.SuggestTimeout == 0 {
		cfg.SuggestTimeout = 10 * time.Second
	}
	cfg.TrainTimeout = time.Minute
	s := New(cfg, store, dataDir, nil)
	log := filepath.Join(t.TempDir(), "train.json")
	if s.cmd != nil {
		s.cmd.Env = append(s.cmd.Env, "AUTOADJUST_FAKE="+mode, "FAKE_TRAIN_LOG="+log)
	}
	s.baseline = func(data []byte, _ string) (imageedit.Adjust, error) {
		return imageedit.Adjust{Contrast: 0.2}, nil
	}
	t.Cleanup(func() { s.Close() })
	return s, store, log
}

func jpegMedia(id string) media.Media {
	return media.Media{ID: id, Path: id + ".jpg", Type: media.KindImage, MimeType: "image/jpeg"}
}

func TestBuiltinSuggestIsAutoLevels(t *testing.T) {
	s, _, _ := newFake(t, "", Config{Mode: "builtin"})
	got, err := s.Suggest(context.Background(), jpegMedia("a"), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if got != (Suggestion{Adjust: imageedit.Adjust{Contrast: 0.2}, Method: imageedit.AutoMethod}) {
		t.Fatalf("got %+v", got)
	}
	if _, err := s.Train(context.Background()); !errors.Is(err, ErrBuiltin) {
		t.Fatalf("train builtin: %v", err)
	}
	s.EditSaved(imageedit.Recipe{Adjust: imageedit.Adjust{Brightness: 0.3}}) // 아무 일도 없어야 한다
}

func TestCommandSuggestAndTrain(t *testing.T) {
	s, store, log := newFake(t, "ok", Config{})
	ctx := context.Background()

	got, err := s.Suggest(ctx, jpegMedia("a"), []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Method != "personal-v1" || got.Adjust != (imageedit.Adjust{Brightness: 0.1, Contrast: 0.2}) ||
		got.Grade == nil || got.Grade.Exposure != 0.2 || got.Grade.Tint != 0 {
		t.Fatalf("suggest = %+v", got)
	}
	if n := store.held.Load(); n != 0 {
		t.Fatalf("%d local copies not released after suggest", n)
	}

	store.add(t, "s1", `{"adjust":{"brightness":0.1}}`, media.KindImage, "image/jpeg")
	store.add(t, "s2", `{"rotate":90,"adjust":{}}`, media.KindImage, "image/jpeg")          // 색은 안 바꿈 → 뺀다
	store.add(t, "s3", `{"adjust":{"warmth":0.3}}`, media.KindVideo, "video/mp4")           // 사진 아님 → 뺀다
	store.add(t, "s4", `not json`, media.KindImage, "image/jpeg")                           // 못 읽음 → 뺀다
	store.pairs = append(store.pairs, media.EditPair{EditID: "e9", Source: jpegMedia("s1"), // 같은 원본 → 최근 것만
		Recipe: `{"adjust":{"brightness":0.4,"saturation":-0.1}}`})
	gone := jpegMedia("gone") // 파일이 없는 원본 → 뺀다
	store.pairs = append(store.pairs, media.EditPair{EditID: "e10", Source: gone, Recipe: `{"adjust":{"brightness":0.5}}`})

	st := s.Status(ctx)
	if st.Mode != "command" || st.Samples != 0 || st.Available != 2 || st.Training {
		t.Fatalf("status before = %+v", st)
	}

	st, err = s.Train(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Samples != 1 || st.Available != 1 || st.Metrics == nil || st.Metrics.ModelMAE != 0.05 || *st.TrainedAt == "" {
		t.Fatalf("train status = %+v", st)
	}
	var sent []sample
	b, _ := os.ReadFile(log)
	if err := json.Unmarshal(b, &sent); err != nil {
		t.Fatal(err)
	}
	want := sample{
		Image:    store.FilePath(jpegMedia("s1")),
		Baseline: imageedit.Adjust{Contrast: 0.2},
		Target:   imageedit.Adjust{Brightness: 0.4, Saturation: -0.1},
	}
	if len(sent) != 1 || sent[0].Image != want.Image || sent[0].Baseline != want.Baseline || sent[0].Target != want.Target {
		t.Fatalf("sent = %+v", sent)
	}
	if n := store.held.Load(); n != 0 {
		t.Fatalf("%d local copies not released after training", n)
	}

	got, _ = s.Suggest(ctx, jpegMedia("a"), []byte("x"))
	if got.Samples != 1 {
		t.Fatalf("suggest after train = %+v", got)
	}
}

type fakeLabels struct {
	byID map[string]catalog.Labels
	err  error
}

func (f *fakeLabels) LabelsFor(context.Context, []string) (map[string]catalog.Labels, error) {
	return f.byID, f.err
}

func TestTagsGoToTheLearner(t *testing.T) {
	s, store, log := newFake(t, "ok", Config{})
	ctx := context.Background()
	labels := &fakeLabels{byID: map[string]catalog.Labels{"s1": {
		Tags:   []catalog.TagRef{{Kind: "category", Name: "night"}, {Kind: "character", Name: "A:B"}},
		People: []catalog.PersonRef{{Name: "하루"}},
	}}}
	s.SetLabels(labels)
	store.add(t, "s1", `{"adjust":{"brightness":0.1}}`, media.KindImage, "image/jpeg")
	store.add(t, "s2", `{"adjust":{"brightness":0.2}}`, media.KindImage, "image/jpeg")

	st, err := s.Train(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Tag{{"category", "night"}, {"character", "A:B"}}; !slices.Equal(st.Tags, want) {
		t.Fatalf("status tags = %+v", st.Tags)
	}
	var sent []sample
	b, _ := os.ReadFile(log)
	if err := json.Unmarshal(b, &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || !slices.Equal(sent[0].Tags, []string{"category:night", "character:A:B", "person:하루"}) || sent[1].Tags != nil {
		t.Fatalf("sent = %+v", sent)
	}
	got, _ := s.Suggest(ctx, jpegMedia("s1"), []byte("x"))
	if got.Adjust.Warmth != 0.3 {
		t.Fatalf("suggest did not send tags: %+v", got)
	}
	// 태그를 못 읽어도 색만으로 추천한다
	labels.err = errors.New("db busy")
	if got, err = s.Suggest(ctx, jpegMedia("s1"), []byte("x")); err != nil || got.Method != "personal-v1" || got.Adjust.Warmth != 0 {
		t.Fatalf("without tags: %+v %v", got, err)
	}
}

// 자동 분류는 업로드보다 늦게 끝난다. 배운 뒤에 태그가 붙으면 한 번 다시 배워야 한다.
func TestRetrainWhenTagsArrive(t *testing.T) {
	s, store, log := newFake(t, "ok", Config{})
	s.tagsEvery = 10 * time.Millisecond
	labels := &fakeLabels{byID: map[string]catalog.Labels{}}
	s.SetLabels(labels)
	store.add(t, "s1", `{"adjust":{"brightness":0.1}}`, media.KindImage, "image/jpeg")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := s.Train(ctx)
	if err != nil || st.Subjects["people"] != 1 {
		t.Fatalf("train: %+v %v", st, err)
	}
	trained := func() bool { _, err := os.Stat(log); return err == nil }
	forget := func() { _ = os.Remove(log) }

	forget()
	s.retrainIfTagged(ctx)
	if trained() {
		t.Fatal("retrained though nothing changed")
	}
	labels.err = errors.New("db busy")
	s.retrainIfTagged(ctx)
	if trained() {
		t.Fatal("retrained though tags could not be read")
	}
	labels.err = nil
	labels.byID = map[string]catalog.Labels{"s1": {Tags: []catalog.TagRef{{Kind: "category", Name: "cosplay"}}}}
	s.Start(ctx)
	for deadline := time.Now().Add(10 * time.Second); !trained(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("not retrained after tags arrived")
		}
	}
	for s.training.Load() {
		time.Sleep(time.Millisecond)
	}
	forget()
	time.Sleep(200 * time.Millisecond)
	if trained() {
		t.Fatal("keeps retraining")
	}
}

// 전문 보정을 쓴 편집: 노출을 grade 로 올린 것이 빠지면 학습기는 "밝기를 거의 안 올렸다"고 잘못 배운다.
func TestGradeGoesToTheLearner(t *testing.T) {
	s, store, log := newFake(t, "ok", Config{RetrainEvery: 1})
	store.add(t, "both", `{"adjust":{"brightness":0.05},"grade":{"exposure":0.4,"mixer":{"orange":{"luminance":0.2}}}}`, media.KindImage, "image/jpeg")
	store.add(t, "only", `{"adjust":{},"grade":{"shadows":0.3}}`, media.KindImage, "image/jpeg")
	store.add(t, "none", `{"rotate":90,"adjust":{},"grade":{}}`, media.KindImage, "image/jpeg")
	if _, err := s.Train(context.Background()); err != nil {
		t.Fatal(err)
	}
	var sent []sample
	b, _ := os.ReadFile(log)
	if err := json.Unmarshal(b, &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || !maps.Equal(sent[0].Extra, map[string]float64{"exposure": 0.4, "mixer.orange.luminance": 0.2}) ||
		!maps.Equal(sent[1].Extra, map[string]float64{"shadows": 0.3}) {
		t.Fatalf("sent = %+v", sent)
	}
	if !changesColor(imageedit.Recipe{Grade: &imageedit.Grade{Shadows: 0.3}}) || changesColor(imageedit.Recipe{Rotate: 90, Grade: &imageedit.Grade{}}) {
		t.Fatal("changesColor")
	}
}

// 배경 정리: 마스크는 빼고 세 숫자만 배우고, 추천에는 background 로 돌려준다.
func TestBackgroundGoesToTheLearner(t *testing.T) {
	s, store, log := newFake(t, "ok", Config{})
	ctx := context.Background()
	store.add(t, "bg", `{"adjust":{"brightness":0.05},"background":{"blur":0.5,"mute":0.3,"brightness":0}}`, media.KindImage, "image/jpeg")
	store.add(t, "erase", `{"adjust":{"brightness":0.05},"background":{"blur":0,"mute":0,"brightness":0}}`, media.KindImage, "image/jpeg")
	if _, err := s.Train(ctx); err != nil {
		t.Fatal(err)
	}
	var sent []sample
	b, _ := os.ReadFile(log)
	if err := json.Unmarshal(b, &sent); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 || !maps.Equal(sent[0].Extra, map[string]float64{"background.blur": 0.5, "background.mute": 0.3}) || len(sent[1].Extra) != 0 {
		t.Fatalf("sent = %+v", sent)
	}
	got, err := s.Suggest(ctx, jpegMedia("bg"), []byte("x"))
	if err != nil || got.Background == nil || *got.Background != (imageedit.BackgroundAmount{Blur: 0.4}) {
		t.Fatalf("suggest = %+v %v", got, err)
	}
	out, err := s.Export(ctx)
	if err != nil || len(out) != 2 || out[0].Background == nil || out[0].Background.Mute != 0.3 || out[1].Background != nil {
		t.Fatalf("export = %+v %v", out, err)
	}
}

func TestRetrainAfterEdits(t *testing.T) {
	s, store, _ := newFake(t, "ok", Config{RetrainEvery: 2})
	store.add(t, "s1", `{"adjust":{"brightness":0.1}}`, media.KindImage, "image/jpeg")
	store.add(t, "s2", `{"adjust":{"brightness":0.2}}`, media.KindImage, "image/jpeg")

	color := imageedit.Recipe{Adjust: imageedit.Adjust{Brightness: 0.1}}
	s.EditSaved(imageedit.Recipe{Rotate: 90}) // 색을 안 바꾼 편집은 세지 않는다
	s.EditSaved(color)
	time.Sleep(100 * time.Millisecond)
	if st := s.Status(context.Background()); st.Samples != 0 {
		t.Fatalf("trained too early: %+v", st)
	}
	s.EditSaved(color)
	deadline := time.Now().Add(10 * time.Second)
	for {
		st := s.Status(context.Background())
		if st.Samples == 2 && !st.Training {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not retrained: %+v", st)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestStartTrainsMissedEdits(t *testing.T) {
	s, store, _ := newFake(t, "ok", Config{})
	store.add(t, "s1", `{"adjust":{"brightness":0.1}}`, media.KindImage, "image/jpeg")
	s.Start(context.Background())
	deadline := time.Now().Add(10 * time.Second)
	for s.Status(context.Background()).Samples != 1 {
		if time.Now().After(deadline) {
			t.Fatal("startup training did not run")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestFallbackToAutoLevels(t *testing.T) {
	for _, mode := range []string{"crash", "slow"} {
		t.Run(mode, func(t *testing.T) {
			s, _, _ := newFake(t, mode, Config{SuggestTimeout: 500 * time.Millisecond})
			got, err := s.Suggest(context.Background(), jpegMedia("a"), []byte("x"))
			if err != nil {
				t.Fatal(err)
			}
			if got.Method != imageedit.AutoMethod || got.Adjust != (imageedit.Adjust{Contrast: 0.2}) {
				t.Fatalf("got %+v", got)
			}
		})
	}
	t.Run("missing program", func(t *testing.T) {
		s, _, _ := newFake(t, "ok", Config{})
		s.cmd.Args = []string{filepath.Join(t.TempDir(), "no-such-python")}
		got, err := s.Suggest(context.Background(), jpegMedia("a"), []byte("x"))
		if err != nil || got.Method != imageedit.AutoMethod {
			t.Fatalf("got %+v %v", got, err)
		}
		if st := s.Status(context.Background()); st.Error == "" {
			t.Fatalf("status should show error: %+v", st)
		}
	})
}

func TestConfigFromEnv(t *testing.T) {
	env := func(kv ...string) func(string) string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return func(k string) string { return m[k] }
	}
	c, err := ConfigFromEnv(env())
	if err != nil || c.Mode != "builtin" || c.RetrainEvery != 5 || c.SuggestTimeout != 30*time.Second || c.Prior != "" {
		t.Fatalf("defaults = %+v %v", c, err)
	}
	c, err = ConfigFromEnv(env("AUTOADJUST", "Command", "AUTOADJUST_COMMAND", `"C:\Program Files\py.exe" a.py`,
		"AUTOADJUST_PRIOR", "skin-bright", "AUTOADJUST_RETRAIN_EVERY", "3", "AUTOADJUST_TIMEOUT_SEC", "9"))
	if err != nil || c.Mode != "command" || len(c.Command) != 2 || c.Command[0] != `C:\Program Files\py.exe` ||
		c.Prior != "skin-bright" || c.RetrainEvery != 3 || c.SuggestTimeout != 9*time.Second {
		t.Fatalf("command = %+v %v", c, err)
	}
	for _, bad := range [][]string{
		{"AUTOADJUST", "magic"},
		{"AUTOADJUST", "command"},
		{"AUTOADJUST_COMMAND", `"unclosed`},
		{"AUTOADJUST_PRIOR", "pink"},
		{"AUTOADJUST_RETRAIN_EVERY", "0"},
		{"AUTOADJUST_TIMEOUT_SEC", "x"},
	} {
		if _, err := ConfigFromEnv(env(bad...)); err == nil {
			t.Errorf("%v: want error", bad)
		}
	}
}

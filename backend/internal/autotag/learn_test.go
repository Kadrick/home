package autotag

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/media"
)

// fakeLearner 는 받은 정답을 기억하고, 배운 뒤에는 cosplay 를 확신하는 분석기다.
type fakeLearner struct {
	fakeAnalyzer
	lmu     sync.Mutex
	samples [][]Sample
	state   Learned
	err     error
}

func (f *fakeLearner) LearnStatus(ctx context.Context) (Learned, error) {
	f.lmu.Lock()
	defer f.lmu.Unlock()
	return f.state, f.err
}

func (f *fakeLearner) Learn(ctx context.Context, samples []Sample, threshold float64) (Learned, error) {
	f.lmu.Lock()
	defer f.lmu.Unlock()
	f.samples = append(f.samples, samples)
	n := 0
	for _, s := range samples {
		n += len(s.Tags)
	}
	at := "2026-12-22T00:00:00Z"
	f.state = Learned{Labels: n, Tags: []string{"cosplay"}, TrainedAt: &at, Metrics: &LearnMetrics{Tested: n, Before: 0, After: n}}
	return f.state, f.err
}

func (f *fakeLearner) trainings() int {
	f.lmu.Lock()
	defer f.lmu.Unlock()
	return len(f.samples)
}

type learnEnv struct {
	env
	cat *catalog.Service
}

func newLearnEnv(t *testing.T, a Analyzer) learnEnv {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	log := slog.New(slog.DiscardHandler)
	msvc, err := media.NewService(conn, filepath.Join(dir, "media"), log)
	if err != nil {
		t.Fatal(err)
	}
	gal, err := gallery.New(conn, msvc, filepath.Join(dir, "media"), log)
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.NewService(conn)
	return learnEnv{env{media: msvc, tags: New(conn, msvc, gal, Options{Analyzer: a, MinConfidence: 0.5, Sink: NewCatalogSink(conn, cat)})}, cat}
}

func (e learnEnv) setTags(t *testing.T, id string, slugs ...string) {
	t.Helper()
	var in catalog.LabelsInput
	for _, s := range slugs {
		tag, err := e.cat.EnsureTag(context.Background(), catalog.KindCategory, s, nil)
		if err != nil {
			t.Fatal(err)
		}
		in.Tags = append(in.Tags, tag.ID)
	}
	if err := e.cat.SetLabels(context.Background(), id, in); err != nil {
		t.Fatal(err)
	}
}

func (e learnEnv) learning(t *testing.T) Learning {
	t.Helper()
	l, err := e.tags.Learning(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestLearnsFromCorrections(t *testing.T) {
	a := &fakeLearner{fakeAnalyzer: fakeAnalyzer{name: "command", labels: []Label{{Tag: "food", Confidence: 0.9}}}}
	e := newLearnEnv(t, Chain{Builtin{}, a})
	ctx := context.Background()
	if err := e.tags.RequestTraining(ctx); !errors.Is(err, ErrNoLabels) {
		t.Fatalf("no labels yet: %v", err)
	}
	fixed := e.save(t, "a.jpg", jpegBytes(t))
	plain := e.save(t, "b.jpg", jpegBytes(t))
	e.runUntil(t, func() bool {
		return e.status(t, fixed.ID).Status == StatusDone && e.status(t, plain.ID).Status == StatusDone
	})
	// 자동 태그 food 를 지우고 cosplay 를 직접 단다 → 정답 2개. 아직 적어서 저절로 배우지는 않는다
	e.setTags(t, fixed.ID, "cosplay")
	if l := e.learning(t); !l.Supported || l.Labels != 2 || l.Learned != nil {
		t.Fatalf("%+v", l)
	}
	if err := e.tags.RequestTraining(ctx); err != nil {
		t.Fatal(err)
	}
	if !e.learning(t).Training {
		t.Fatal("requested training should show at once")
	}
	e.runUntil(t, func() bool { return e.learning(t).Learned != nil })
	if l := e.learning(t); l.Training || l.Learned.Labels != 2 || l.Learned.Metrics.After != 2 {
		t.Fatalf("%+v", l)
	}
	got := a.samples[0]
	if len(got) != 2 || got[0].Group != fixed.ID || got[0].Tags["cosplay"] != 1 || len(got[0].Tags) != 2 || len(got[1].Tags) != 0 {
		t.Fatalf("samples %+v", got)
	}
	if v, ok := got[0].Tags["food"]; !ok || v != 0 {
		t.Fatalf("removed tag should be a negative: %+v", got[0])
	}
	for _, s := range got {
		if !strings.Contains(filepath.ToSlash(s.Image), "/derived/") {
			t.Errorf("should learn from the EXIF-free derivative: %s", s.Image)
		}
	}
}

func TestRetrainsWhenEnoughLabels(t *testing.T) {
	a := &fakeLearner{fakeAnalyzer: fakeAnalyzer{name: "command"}}
	e := newLearnEnv(t, a)
	m := e.save(t, "a.jpg", jpegBytes(t))
	n := e.save(t, "b.jpg", jpegBytes(t))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.tags.Run(ctx) }()
	defer func() { cancel(); <-done }()
	wait := func(what string, cond func() bool) {
		t.Helper()
		for end := time.Now().Add(10 * time.Second); !cond(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("timed out: " + what)
			}
		}
	}
	wait("analysis", func() bool { return e.status(t, n.ID).Status == StatusDone && e.status(t, m.ID).Status == StatusDone })
	e.setTags(t, m.ID, "cosplay", "portrait", "indoor")
	e.tags.LabelsChanged()
	time.Sleep(100 * time.Millisecond)
	if a.trainings() != 0 {
		t.Fatal("3 labels should not trigger training")
	}
	e.setTags(t, n.ID, "cosplay", "portrait", "indoor", "night", "group", "food", "plant")
	e.tags.LabelsChanged()
	wait("training", func() bool { return a.trainings() == 1 && !e.learning(t).Training })
}

func TestLearnsAtStartupWhenLabelsChanged(t *testing.T) {
	a := &fakeLearner{fakeAnalyzer: fakeAnalyzer{name: "command"}}
	e := newLearnEnv(t, a)
	m := e.save(t, "a.jpg", jpegBytes(t))
	e.setTags(t, m.ID, "cosplay")
	e.runUntil(t, func() bool { return a.trainings() == 1 && !e.learning(t).Training })
	// 바뀐 것이 없으면 다시 켜도 다시 배우지 않는다
	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusDone })
	time.Sleep(50 * time.Millisecond)
	if a.trainings() != 1 {
		t.Fatalf("trained %d times", a.trainings())
	}
}

func TestLearningErrorIsShown(t *testing.T) {
	a := &fakeLearner{fakeAnalyzer: fakeAnalyzer{name: "command", labels: []Label{{Tag: "food", Confidence: 0.9}}}, err: errors.New("no numpy")}
	e := newLearnEnv(t, a)
	m := e.save(t, "a.jpg", jpegBytes(t))
	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusDone }) // 배우지 못해도 분석은 된다
	if l := e.learning(t); l.Error != "no numpy" || l.Learned != nil {
		t.Fatalf("%+v", l)
	}
	plain := newLearnEnv(t, Builtin{})
	if l := plain.learning(t); l.Supported {
		t.Fatalf("builtin cannot learn: %+v", l)
	}
	if err := plain.tags.RequestTraining(context.Background()); !errors.Is(err, ErrNoLearner) {
		t.Fatal(err)
	}
}

func TestReanalyzeAll(t *testing.T) {
	a := &fakeAnalyzer{name: "fake", labels: []Label{{Tag: "food", Confidence: 0.9}}}
	e := newEnv(t, a, nil)
	m := e.save(t, "a.jpg", jpegBytes(t))
	e.save(t, "note.txt", []byte("hello"))
	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusDone })
	a.set([]Label{{Tag: "plant", Confidence: 0.9}}, nil)
	if n, err := e.tags.ReanalyzeAll(context.Background()); err != nil || n != 1 {
		t.Fatalf("queued %d %v", n, err)
	}
	e.runUntil(t, func() bool { s := e.status(t, m.ID); return s.Status == StatusDone && s.Labels[0].Tag == "plant" })
}

func TestPartialFailureKeepsOldAutoTags(t *testing.T) {
	good := &fakeAnalyzer{name: "good", labels: []Label{{Tag: "night", Confidence: 0.9}}}
	ai := &fakeAnalyzer{name: "ai", labels: []Label{{Tag: "cosplay", Confidence: 0.9}}}
	e := newLearnEnv(t, Chain{good, ai})
	m := e.save(t, "a.jpg", jpegBytes(t))
	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusDone })
	ai.set(nil, errors.New("python is gone"))
	if _, err := e.tags.ReanalyzeAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusFailed })
	all, err := e.cat.LabelsFor(context.Background(), []string{m.ID})
	if err != nil || len(all[m.ID].Tags) != 2 {
		t.Fatalf("tags of the failed analyzer should stay: %+v %v", all, err)
	}
	if msg, err := e.tags.LastError(context.Background()); err != nil || !strings.Contains(msg, "python is gone") {
		t.Fatalf("%q %v", msg, err)
	}
}

func TestChainPrefersLearned(t *testing.T) {
	builtin := &fakeAnalyzer{name: "builtin", labels: []Label{{Tag: "night", Confidence: 0.95}}}
	ai := &fakeAnalyzer{name: "ai", labels: []Label{{Tag: "night", Confidence: 0.1, Learned: true}}}
	for _, c := range []Chain{{builtin, ai}, {ai, builtin}} {
		got, err := c.Analyze(context.Background(), Image{})
		if err != nil || len(got) != 1 || got[0].Confidence != 0.1 {
			t.Fatalf("%+v %v", got, err)
		}
	}
}

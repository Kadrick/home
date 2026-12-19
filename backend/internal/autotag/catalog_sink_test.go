package autotag

import (
	"context"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/media"
)

func TestCatalogSinkAppliesAndRespectsUserChoices(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	conn, err := db.Open(ctx, filepath.Join(dir, "media.db"))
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
	a := &fakeAnalyzer{name: "fake", labels: []Label{
		{Tag: "portrait", Confidence: 0.9}, {Tag: "cosplay", Confidence: 0.8}, {Tag: "indoor", Confidence: 0.7},
	}}
	e := env{media: msvc, tags: New(conn, msvc, gal, Options{Analyzer: a, MinConfidence: 0.5, Sink: NewCatalogSink(conn, cat)})}
	m := e.save(t, "a.jpg", jpegBytes(t))

	labels := func() map[string]catalog.TagRef {
		t.Helper()
		all, err := cat.LabelsFor(ctx, []string{m.ID})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]catalog.TagRef{}
		for _, tg := range all[m.ID].Tags {
			out[tg.Name] = tg
		}
		return out
	}
	names := func(l map[string]catalog.TagRef) string {
		var n []string
		for k := range l {
			n = append(n, k)
		}
		sort.Strings(n)
		return strings.Join(n, ",")
	}

	e.runUntil(t, func() bool { return e.status(t, m.ID).Status == StatusDone })
	got := labels()
	if names(got) != "cosplay,indoor,portrait" {
		t.Fatalf("tags %v", names(got))
	}
	p := got["portrait"]
	if p.Kind != catalog.KindCategory || p.Source != catalog.SourceAuto || p.Confidence == nil || *p.Confidence != 0.9 || p.Analyzer != "fake" {
		t.Fatalf("portrait %+v", p)
	}

	// 사용자가 cosplay 를 지우고(rejected), indoor 는 남기고, 직접 태그를 하나 단다
	mine, err := cat.EnsureTag(ctx, catalog.KindGeneral, "야외촬영회", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := cat.SetLabels(ctx, m.ID, catalog.LabelsInput{Tags: []string{got["portrait"].ID, got["indoor"].ID, mine.ID}}); err != nil {
		t.Fatal(err)
	}

	// 다시 분석: 이번엔 portrait 대신 group, cosplay 는 또 나옴, indoor 는 안 나옴
	a.set([]Label{{Tag: "group", Confidence: 0.85}, {Tag: "cosplay", Confidence: 0.95}}, nil)
	if err := e.tags.Enqueue(ctx, m); err != nil {
		t.Fatal(err)
	}
	before := a.callCount()
	e.runUntil(t, func() bool { return a.callCount() > before && e.status(t, m.ID).Status == StatusDone })

	got = labels()
	// 지운 cosplay 는 다시 안 붙고, 예전 자동 태그(portrait, indoor)는 새 결과로 바뀌고, 직접 단 태그는 그대로
	if names(got) != "group,야외촬영회" {
		t.Fatalf("after reanalysis %v", names(got))
	}
	if got["야외촬영회"].Source != catalog.SourceManual {
		t.Fatalf("manual tag changed: %+v", got["야외촬영회"])
	}
}

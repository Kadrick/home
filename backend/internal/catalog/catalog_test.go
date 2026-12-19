package catalog_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/db/dbq"
)

type fixture struct {
	svc *catalog.Service
	q   *dbq.Queries
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return fixture{svc: catalog.NewService(conn), q: dbq.New(conn)}
}

func (f fixture) addMedia(t *testing.T, id, sortAt string) {
	t.Helper()
	ctx := context.Background()
	err := f.q.CreateMedia(ctx, dbq.CreateMediaParams{
		ID: id, Name: id + ".jpg", MimeType: "image/jpeg", Type: "image", Size: 1,
		Sha256: "x", Path: "originals/" + id + ".jpg", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.q.UpdateMediaMetadata(ctx, dbq.UpdateMediaMetadataParams{ID: id, SortAt: sortAt}); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeHandle(t *testing.T) {
	ig := regexp.MustCompile(`^[A-Za-z0-9._]{1,30}$`)
	hosts := []string{"instagram.com"}
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"", "", true},
		{"  @cos.player_1 ", "cos.player_1", true},
		{"cos.player_1", "cos.player_1", true},
		{"https://www.instagram.com/cos.player_1/", "cos.player_1", true},
		{"instagram.com/cos.player_1?igsh=abc", "cos.player_1", true},
		{"https://evil.example.com/cos", "", false},
		{"공백 있는 이름", "공백 있는 이름", false},
	}
	for _, c := range cases {
		got, ok := catalog.NormalizeHandle(c.in, hosts, ig)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("NormalizeHandle(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestPeopleCRUDAndSort(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	a, err := f.svc.CreatePerson(ctx, catalog.PersonInput{Name: "  하루 ", Instagram: "@haru_cos", X: "https://x.com/haru_cos"})
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "하루" || a.Instagram != "haru_cos" || a.X != "haru_cos" {
		t.Errorf("created = %+v", a)
	}
	if _, err := f.svc.CreatePerson(ctx, catalog.PersonInput{Name: "하루"}); !errors.Is(err, catalog.ErrDuplicate) {
		t.Errorf("duplicate name: err = %v", err)
	}
	if _, err := f.svc.CreatePerson(ctx, catalog.PersonInput{Name: ""}); !errors.Is(err, catalog.ErrInvalid) {
		t.Errorf("empty name: err = %v", err)
	}
	if _, err := f.svc.CreatePerson(ctx, catalog.PersonInput{Name: "z", X: "twitter.com/" + "toolonghandle_1234"}); !errors.Is(err, catalog.ErrInvalid) {
		t.Errorf("bad X: err = %v", err)
	}
	b, err := f.svc.CreatePerson(ctx, catalog.PersonInput{Name: "Aki"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := f.svc.CreatePerson(ctx, catalog.PersonInput{Name: "Mio"})
	if err != nil {
		t.Fatal(err)
	}

	// 하루: 사진 2장(옛날), Aki: 1장(최근), Mio: 0장
	f.addMedia(t, "m1", "2025-01-01T10:00:00.000")
	f.addMedia(t, "m2", "2025-01-02T10:00:00.000")
	f.addMedia(t, "m3", "2026-05-05T10:00:00.000")
	for _, id := range []string{"m1", "m2"} {
		if err := f.svc.SetLabels(ctx, id, catalog.LabelsInput{People: []string{a.ID}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.svc.SetLabels(ctx, "m3", catalog.LabelsInput{People: []string{b.ID, a.ID}}); err != nil {
		t.Fatal(err)
	}

	names := func(sortBy string) string {
		ps, err := f.svc.People(ctx, sortBy)
		if err != nil {
			t.Fatal(err)
		}
		s := ""
		for _, p := range ps {
			s += fmt.Sprintf("%s:%d ", p.Name, p.MediaCount)
		}
		return s
	}
	if got, want := names(catalog.SortName), "Aki:1 Mio:0 하루:3 "; got != want {
		t.Errorf("by name = %q, want %q", got, want)
	}
	if got, want := names(catalog.SortCount), "하루:3 Aki:1 Mio:0 "; got != want {
		t.Errorf("by count = %q, want %q", got, want)
	}
	if got, want := names(catalog.SortRecent), "Aki:1 하루:3 Mio:0 "; got != want {
		t.Errorf("by recent = %q, want %q", got, want)
	}

	// 합사 순서는 넣은 순서 그대로
	labels, err := f.svc.LabelsFor(ctx, []string{"m3"})
	if err != nil {
		t.Fatal(err)
	}
	if ps := labels["m3"].People; len(ps) != 2 || ps[0].ID != b.ID || ps[1].ID != a.ID {
		t.Errorf("m3 people = %+v", ps)
	}

	if _, err := f.svc.UpdatePerson(ctx, c.ID, catalog.PersonInput{Name: "aki"}); !errors.Is(err, catalog.ErrDuplicate) {
		t.Errorf("rename to existing (case-insensitive): err = %v", err)
	}
	up, err := f.svc.UpdatePerson(ctx, c.ID, catalog.PersonInput{Name: "Mio", Instagram: "mio.cos", Note: "메모"})
	if err != nil || up.Instagram != "mio.cos" || up.Note != "메모" {
		t.Errorf("update = %+v, %v", up, err)
	}
	if err := f.svc.DeletePerson(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	labels, _ = f.svc.LabelsFor(ctx, []string{"m1", "m3"})
	if len(labels["m1"].People) != 0 || len(labels["m3"].People) != 1 {
		t.Errorf("after delete: %+v", labels)
	}
	if err := f.svc.DeletePerson(ctx, a.ID); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("delete again: err = %v", err)
	}
}

func TestTagsKindsAndParents(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	work, created, err := f.svc.CreateTag(ctx, catalog.TagInput{Kind: catalog.KindWork, Name: "블루 아카이브"})
	if err != nil || !created {
		t.Fatalf("create work: %+v %v %v", work, created, err)
	}
	again, created, err := f.svc.CreateTag(ctx, catalog.TagInput{Kind: catalog.KindWork, Name: "  블루   아카이브 "})
	if err != nil || created || again.ID != work.ID {
		t.Errorf("same work again: %+v %v %v", again, created, err)
	}
	ch, _, err := f.svc.CreateTag(ctx, catalog.TagInput{Kind: catalog.KindCharacter, Name: "Hoshino", ParentID: work.ID})
	if err != nil || ch.ParentID != work.ID {
		t.Fatalf("character: %+v %v", ch, err)
	}
	// 같은 이름이라도 작품이 다르면 다른 캐릭터
	other, _, _ := f.svc.CreateTag(ctx, catalog.TagInput{Kind: catalog.KindWork, Name: "다른 게임"})
	ch2, _, err := f.svc.CreateTag(ctx, catalog.TagInput{Kind: catalog.KindCharacter, Name: "hoshino", ParentID: other.ID})
	if err != nil || ch2.ID == ch.ID {
		t.Errorf("same name in other work: %+v %v", ch2, err)
	}

	bad := []catalog.TagInput{
		{Kind: "person", Name: "x"},
		{Kind: catalog.KindEvent, Name: " "},
		{Kind: catalog.KindEvent, Name: "행사", ParentID: work.ID},      // 행사에는 부모 없음
		{Kind: catalog.KindCharacter, Name: "c", ParentID: ch.ID},     // 부모는 작품이어야
		{Kind: catalog.KindCharacter, Name: "c", ParentID: "missing"}, // 없는 부모
		{Kind: catalog.KindCategory, Name: "Landscape Photo"},         // 자동 분류는 slug
	}
	for _, in := range bad {
		if _, _, err := f.svc.CreateTag(ctx, in); !errors.Is(err, catalog.ErrInvalid) {
			t.Errorf("CreateTag(%+v): err = %v, want invalid", in, err)
		}
	}

	if _, err := f.svc.UpdateTag(ctx, ch2.ID, catalog.TagInput{Name: "Hoshino", ParentID: work.ID}); !errors.Is(err, catalog.ErrDuplicate) {
		t.Errorf("rename into duplicate: err = %v", err)
	}
	renamed, err := f.svc.UpdateTag(ctx, work.ID, catalog.TagInput{Name: "Blue Archive"})
	if err != nil || renamed.Name != "Blue Archive" || renamed.Kind != catalog.KindWork {
		t.Errorf("rename: %+v %v", renamed, err)
	}

	// 작품을 지우면 캐릭터는 남고 연결만 끊긴다
	if err := f.svc.DeleteTag(ctx, work.ID); err != nil {
		t.Fatal(err)
	}
	left, err := f.svc.Tag(ctx, ch.ID)
	if err != nil || left.ParentID != "" {
		t.Errorf("character after work deleted: %+v %v", left, err)
	}
	works, _ := f.svc.Tags(ctx, catalog.KindWork)
	if len(works) != 1 || works[0].ID != other.ID {
		t.Errorf("works = %+v", works)
	}
}

func TestSetLabelsAndAutoTags(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.addMedia(t, "m1", "2026-01-01T00:00:00.000")

	event, _, _ := f.svc.CreateTag(ctx, catalog.TagInput{Kind: catalog.KindEvent, Name: "코믹월드 2026 여름"})
	general, _, _ := f.svc.CreateTag(ctx, catalog.TagInput{Kind: catalog.KindGeneral, Name: "야외"})
	portrait, err := f.svc.EnsureTag(ctx, catalog.KindCategory, "portrait", nil)
	if err != nil {
		t.Fatal(err)
	}
	same, err := f.svc.EnsureTag(ctx, catalog.KindCategory, "portrait", nil)
	if err != nil || same.ID != portrait.ID {
		t.Fatalf("EnsureTag twice: %v %v", same.ID, err)
	}
	landscape, _ := f.svc.EnsureTag(ctx, catalog.KindCategory, "landscape", nil)

	// 분석기가 두 태그를 붙인다
	for _, tg := range []dbq.Tag{portrait, landscape} {
		if err := f.svc.AttachAutoTag(ctx, "m1", tg.ID, 0.8, "heuristic"); err != nil {
			t.Fatal(err)
		}
	}
	// 사용자가 캡션·행사·일반 태그를 달고, landscape 는 지우고 portrait 는 남긴다
	err = f.svc.SetLabels(ctx, "m1", catalog.LabelsInput{
		Caption: "  2일차 야외 촬영 ",
		Tags:    []string{event.ID, general.ID, portrait.ID, event.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	sources := func() map[string]string {
		l, err := f.svc.LabelsFor(ctx, []string{"m1"})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, tg := range l["m1"].Tags {
			out[tg.Name] = tg.Source
			if tg.Source == catalog.SourceAuto && (tg.Confidence == nil || tg.Analyzer == "") {
				t.Errorf("auto tag without confidence/analyzer: %+v", tg)
			}
		}
		return out
	}
	want := map[string]string{"코믹월드 2026 여름": "manual", "야외": "manual", "portrait": "auto"}
	if got := sources(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("tags = %v, want %v", got, want)
	}
	caps, _ := f.q.ListCaptions(ctx, []string{"m1"})
	if caps[0].Caption != "2일차 야외 촬영" {
		t.Errorf("caption = %q", caps[0].Caption)
	}

	// 분석기를 다시 돌려도 지운 태그는 안 살아나고, 직접 단 태그는 자동이 되지 않는다
	for _, tg := range []string{landscape.ID, general.ID, portrait.ID} {
		if err := f.svc.AttachAutoTag(ctx, "m1", tg, 0.9, "heuristic"); err != nil {
			t.Fatal(err)
		}
	}
	if got := sources(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("after re-analysis tags = %v, want %v", got, want)
	}

	// 사용자가 지웠던 자동 태그를 다시 달면 직접 단 태그가 된다
	err = f.svc.SetLabels(ctx, "m1", catalog.LabelsInput{Tags: []string{landscape.ID}})
	if err != nil {
		t.Fatal(err)
	}
	want = map[string]string{"landscape": "manual"}
	if got := sources(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("after re-adding tags = %v, want %v", got, want)
	}

	// 공개용: 자동 분류(category)와 내부 정보는 빠진다
	_ = f.svc.SetLabels(ctx, "m1", catalog.LabelsInput{Caption: "c", Tags: []string{event.ID, landscape.ID}})
	pub, err := f.svc.PublicLabelsFor(ctx, []string{"m1", "nope"})
	if err != nil {
		t.Fatal(err)
	}
	if p := pub["m1"]; p.Caption != "c" || len(p.Tags) != 1 || p.Tags[0].ID != event.ID || p.Tags[0].Analyzer != "" {
		t.Errorf("public labels = %+v", p)
	}
	if p := pub["nope"]; p.People == nil || p.Tags == nil {
		t.Errorf("missing media should still get empty lists: %+v", p)
	}

	// 잘못된 입력
	if err := f.svc.SetLabels(ctx, "missing", catalog.LabelsInput{}); !errors.Is(err, catalog.ErrMediaAbsent) {
		t.Errorf("missing media: err = %v", err)
	}
	if err := f.svc.SetLabels(ctx, "m1", catalog.LabelsInput{Tags: []string{"nope"}}); !errors.Is(err, catalog.ErrInvalid) {
		t.Errorf("unknown tag: err = %v", err)
	}
	if err := f.svc.SetLabels(ctx, "m1", catalog.LabelsInput{People: []string{"nope"}}); !errors.Is(err, catalog.ErrInvalid) {
		t.Errorf("unknown person: err = %v", err)
	}
	// 실패한 요청은 아무것도 바꾸지 않는다 (트랜잭션)
	caps, _ = f.q.ListCaptions(ctx, []string{"m1"})
	if caps[0].Caption != "c" {
		t.Errorf("caption changed by failed request: %q", caps[0].Caption)
	}
}

func TestCopyLabels(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.addMedia(t, "src", "2026-01-01T00:00:00.000")
	f.addMedia(t, "edit", "2026-01-01T00:00:00.000")
	p, _ := f.svc.CreatePerson(ctx, catalog.PersonInput{Name: "하루"})
	ev, _, _ := f.svc.CreateTag(ctx, catalog.TagInput{Kind: catalog.KindEvent, Name: "행사"})
	auto, _ := f.svc.EnsureTag(ctx, catalog.KindCategory, "cosplay", nil)
	_ = f.svc.AttachAutoTag(ctx, "src", auto.ID, 0.7, "x")
	if err := f.svc.SetLabels(ctx, "src", catalog.LabelsInput{Caption: "캡션", People: []string{p.ID}, Tags: []string{ev.ID, auto.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.CopyLabels(ctx, "src", "edit"); err != nil {
		t.Fatal(err)
	}
	l, _ := f.svc.LabelsFor(ctx, []string{"edit"})
	if len(l["edit"].People) != 1 || len(l["edit"].Tags) != 1 || l["edit"].Tags[0].ID != ev.ID {
		t.Errorf("copied = %+v", l["edit"])
	}
	caps, _ := f.q.ListCaptions(ctx, []string{"edit"})
	if caps[0].Caption != "캡션" {
		t.Errorf("caption = %q", caps[0].Caption)
	}
}

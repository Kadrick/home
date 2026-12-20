package media

import (
	"context"
	"strings"
	"testing"
)

func TestEditPairs(t *testing.T) {
	s, _ := newTestService(t)
	ctx := context.Background()
	src, err := s.Save(ctx, "a.jpg", strings.NewReader("source"))
	if err != nil {
		t.Fatal(err)
	}
	if pairs, err := s.EditPairs(ctx); err != nil || len(pairs) != 0 {
		t.Fatalf("empty: %v %v", pairs, err)
	}
	e1, err := s.SaveEdit(ctx, src, "a 편집본.jpg", strings.NewReader("one"), `{"adjust":{"brightness":0.1}}`)
	if err != nil {
		t.Fatal(err)
	}
	e2, err := s.SaveEdit(ctx, src, "a 편집본.jpg", strings.NewReader("two"), `{"adjust":{"brightness":0.2}}`)
	if err != nil {
		t.Fatal(err)
	}
	pairs, err := s.EditPairs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 2 || pairs[0].EditID != e1.ID || pairs[1].EditID != e2.ID {
		t.Fatalf("pairs = %+v", pairs)
	}
	p := pairs[1]
	if p.Recipe != `{"adjust":{"brightness":0.2}}` || p.Source.ID != src.ID || p.Source.Path != src.Path ||
		p.Source.MimeType != src.MimeType || p.Source.Type != src.Type || p.Source.Name != "a.jpg" {
		t.Fatalf("pair = %+v (source %+v)", p, src)
	}
	p1, _, err1 := s.LocalPath(ctx, p.Source)
	p2, _, err2 := s.LocalPath(ctx, src)
	if err1 != nil || err2 != nil || p1 != p2 {
		t.Fatal("file path differs")
	}

	// 원본을 지우면 연결이 끊긴 편집본은 학습 재료에서 빠진다.
	if err := s.Delete(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	if pairs, _ := s.EditPairs(ctx); len(pairs) != 0 {
		t.Fatalf("after delete: %+v", pairs)
	}
}

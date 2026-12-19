package recommend_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/recommend"
)

var pngHeader = []byte("\x89PNG\r\n\x1a\n0000IHDR")

func newService(t *testing.T) *media.Service {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	svc, err := media.NewService(conn, filepath.Join(dir, "media"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func saveImages(t *testing.T, svc *media.Service, n int) []string {
	t.Helper()
	var ids []string
	for i := range n {
		m, err := svc.Save(context.Background(), fmt.Sprintf("p%d.png", i), bytes.NewReader(pngHeader))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	return ids
}

func TestNextOnlyPicksRequestedKind(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	if _, err := svc.Save(ctx, "a.mp4", bytes.NewReader([]byte("video"))); err != nil {
		t.Fatal(err)
	}
	p := recommend.NewPicker(svc, 5)

	if _, err := p.Next(ctx, "wall", media.RandomFilter{Kind: media.KindImage}, nil); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("no images: err = %v, want ErrNotFound", err)
	}
	img := saveImages(t, svc, 1)[0]
	for range 3 {
		m, err := p.Next(ctx, "wall", media.RandomFilter{Kind: media.KindImage}, nil)
		if err != nil {
			t.Fatal(err)
		}
		// 한 장뿐이면 반복되더라도 계속 그 한 장을 준다.
		if m.ID != img || m.Type != media.KindImage {
			t.Fatalf("got %+v, want image %s", m, img)
		}
	}
}

func TestNextAvoidsRecentPerDevice(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	ids := saveImages(t, svc, 5)
	p := recommend.NewPicker(svc, 5)

	// 기록 창(5) 안에서는 5장을 모두 한 번씩 보여준다.
	for round := range 3 {
		seen := map[string]bool{}
		for range len(ids) {
			m, err := p.Next(ctx, "wall", media.RandomFilter{Kind: media.KindImage}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if seen[m.ID] {
				t.Fatalf("round %d: %s repeated before all were shown", round, m.ID)
			}
			seen[m.ID] = true
		}
	}

	// 다른 기기는 기록을 따로 가진다.
	seen := map[string]bool{}
	for range len(ids) {
		m, err := p.Next(ctx, "kitchen", media.RandomFilter{Kind: media.KindImage}, nil)
		if err != nil {
			t.Fatal(err)
		}
		seen[m.ID] = true
	}
	if len(seen) != len(ids) {
		t.Fatalf("kitchen saw %d distinct, want %d", len(seen), len(ids))
	}
}

func TestNextNeverRepeatsImmediately(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	saveImages(t, svc, 3)
	// 기록 창이 사진 수보다 커서 창이 다 차면 바로 직전 것만 피한다.
	p := recommend.NewPicker(svc, 10)

	prev := ""
	for i := range 30 {
		m, err := p.Next(ctx, "", media.RandomFilter{Kind: media.KindImage}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if m.ID == prev {
			t.Fatalf("step %d: %s repeated immediately", i, m.ID)
		}
		prev = m.ID
	}
}

func TestNextHonoursExclude(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	ids := saveImages(t, svc, 3)
	p := recommend.NewPicker(svc, 1)

	for i := range 10 {
		// 기기마다 기록이 따로라서, 새 기기에서는 exclude 만으로 고른다.
		m, err := p.Next(ctx, fmt.Sprintf("dev%d", i), media.RandomFilter{Kind: media.KindImage}, ids[:2])
		if err != nil {
			t.Fatal(err)
		}
		if m.ID != ids[2] {
			t.Fatalf("got %s, want %s", m.ID, ids[2])
		}
	}
}

func TestNextSkipsImagesBrowsersCannotShow(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	for _, name := range []string{"a.heic", "b.svg"} {
		m, err := svc.Save(ctx, name, bytes.NewReader([]byte("x")))
		if err != nil {
			t.Fatal(err)
		}
		if m.Type != media.KindImage {
			t.Fatalf("%s type = %s, want image", name, m.Type)
		}
	}
	p := recommend.NewPicker(svc, 5)
	if _, err := p.Next(ctx, "wall", media.RandomFilter{Kind: media.KindImage}, nil); !errors.Is(err, media.ErrNotFound) {
		t.Fatalf("only heic/svg: err = %v, want ErrNotFound", err)
	}
	jpg := saveImages(t, svc, 1)[0]
	for range 5 {
		m, err := p.Next(ctx, "wall", media.RandomFilter{Kind: media.KindImage}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if m.ID != jpg {
			t.Fatalf("picked %s (%s), want displayable %s", m.Name, m.MimeType, jpg)
		}
	}
}

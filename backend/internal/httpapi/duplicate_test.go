package httpapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Kadrick/home/backend/internal/autoadjust"
	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/media"
)

// 같은 사진을 두 번 올렸을 때, 보정값이 붙은 쪽을 지워도 보정값은 남은 사진으로 옮겨진다.
func TestDeleteDuplicateMovesAnswer(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	svc, err := media.NewService(conn, filepath.Join(dir, "media"), log)
	if err != nil {
		t.Fatal(err)
	}
	gal, err := gallery.New(conn, svc, filepath.Join(dir, "media"), log)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.New(httpapi.Options{
		Media: svc, Gallery: gal, Catalog: catalog.NewService(conn), MaxUploadBytes: 1 << 20, Logger: log,
		AutoAdjust: autoadjust.New(autoadjust.Config{Mode: "builtin"}, svc, dir, log),
	}))
	t.Cleanup(srv.Close)

	photo := testJPEG(t)
	items := upload(t, srv.URL, file{"a.jpg", photo}, file{"a.jpg", photo})
	seeds := filepath.Join(dir, "autoadjust", "seeds.json")
	if err := os.MkdirAll(filepath.Dir(seeds), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seeds, []byte(`[{"sourceId":"`+items[1].ID+`","name":"a.jpg","adjust":{"brightness":0.2},"origin":"x"}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	mustStatus(t, do(t, http.MethodDelete, srv.URL+"/api/media/"+items[1].ID), http.StatusNoContent)
	out := decode[struct {
		Items []struct {
			MediaID string
			Adjust  struct{ Brightness float64 }
		}
	}](t, get(t, srv.URL+"/api/auto-adjust/answers"))
	if len(out.Items) != 1 || out.Items[0].MediaID != items[0].ID || out.Items[0].Adjust.Brightness != 0.2 {
		t.Fatalf("answers = %+v, want one for %s", out, items[0].ID)
	}
}

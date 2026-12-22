package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/Kadrick/home/backend/internal/update"
)

func updateRouter() http.Handler {
	r := chi.NewRouter()
	r.Route("/api/update", updateAPI{u: update.New(update.Options{Current: update.Build{Version: "dev"}})}.routes)
	return r
}

func TestUpdateStatusAndRefusal(t *testing.T) {
	h := updateRouter()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "http://192.168.0.2/api/update", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"supported":false`) || !strings.Contains(w.Body.String(), `"phase":"idle"`) {
		t.Errorf("status %d: %s", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "http://192.168.0.2/api/update/apply", nil))
	if w.Code != 409 || !strings.Contains(w.Body.String(), "update_unsupported") {
		t.Errorf("apply %d: %s", w.Code, w.Body)
	}
}

// 다른 사이트나 남의 도메인으로 온 요청이 서버를 업데이트시키지 못한다.
func TestUpdateRejectsForeignRequests(t *testing.T) {
	for _, path := range []string{"check", "apply"} {
		cross := httptest.NewRequest("POST", "http://192.168.0.2/api/update/"+path, nil)
		cross.Header.Set("Origin", "https://evil.example")
		rebind := httptest.NewRequest("POST", "http://evil.example/api/update/"+path, nil)
		for name, req := range map[string]*http.Request{"cross origin": cross, "foreign host": rebind} {
			w := httptest.NewRecorder()
			updateRouter().ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Errorf("%s %s = %d, want 403", path, name, w.Code)
			}
		}
	}
}

func TestUpdateNotOnPublicServer(t *testing.T) {
	h := NewPublic(PublicOptions{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/update", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("GET /api/update = %d, want 404", w.Code)
	}
}

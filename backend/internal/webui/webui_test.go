package webui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func serve(t *testing.T, h http.Handler, method, target string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	resp := rec.Result()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func TestNotBuiltShowsGuide(t *testing.T) {
	h := Handler(fstest.MapFS{".gitkeep": {}})
	resp, body := serve(t, h, "GET", "/upload")
	if resp.StatusCode != 200 || !strings.Contains(body, "go generate ./internal/webui") {
		t.Fatalf("status=%d body=%q", resp.StatusCode, body)
	}
}

func TestHiddenFilesAndMethods(t *testing.T) {
	h := Handler(fstest.MapFS{
		"index.html":  {Data: []byte("index")},
		".gitkeep":    {},
		"favicon.svg": {Data: []byte("<svg/>")},
	})
	if resp, _ := serve(t, h, "GET", "/.gitkeep"); resp.StatusCode != 404 {
		t.Errorf("/.gitkeep status = %d, want 404", resp.StatusCode)
	}
	if resp, body := serve(t, h, "GET", "/favicon.svg"); resp.StatusCode != 200 || body != "<svg/>" {
		t.Errorf("/favicon.svg status=%d body=%q", resp.StatusCode, body)
	}
	if resp, body := serve(t, h, "GET", "/index.html"); resp.StatusCode != 200 || body != "index" {
		t.Errorf("/index.html status=%d body=%q", resp.StatusCode, body)
	}
	if resp, _ := serve(t, h, "POST", "/"); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST / status = %d", resp.StatusCode)
	}
	if resp, body := serve(t, h, "HEAD", "/media/abc"); resp.StatusCode != 200 || body != "" {
		t.Errorf("HEAD status=%d body=%q", resp.StatusCode, body)
	}
}

func TestEmbeddedDistIsUsable(t *testing.T) {
	// 웹을 빌드하지 않은 상태(.gitkeep 만 있음)에서도 빌드·실행이 되어야 한다.
	resp, _ := serve(t, Handler(Dist()), "GET", "/")
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

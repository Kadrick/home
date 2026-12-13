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

func TestPWAFiles(t *testing.T) {
	h := Handler(fstest.MapFS{
		"index.html":             {Data: []byte("index")},
		"sw.js":                  {Data: []byte("self.addEventListener('fetch', () => {})")},
		"manifest.webmanifest":   {Data: []byte(`{"name":"home"}`)},
		"assets/index-abc123.js": {Data: []byte("js")},
		"icon-192.png":           {Data: []byte("png")},
	})

	resp, _ := serve(t, h, "GET", "/sw.js")
	if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("/sw.js status=%d cache=%q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("/sw.js content-type = %q", ct)
	}

	resp, body := serve(t, h, "GET", "/manifest.webmanifest")
	if resp.StatusCode != 200 || body != `{"name":"home"}` {
		t.Fatalf("/manifest.webmanifest status=%d body=%q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/manifest+json" {
		t.Errorf("manifest content-type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Errorf("manifest cache-control = %q", cc)
	}

	resp, _ = serve(t, h, "GET", "/assets/index-abc123.js")
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Errorf("asset cache-control = %q", cc)
	}
	resp, _ = serve(t, h, "GET", "/icon-192.png")
	if cc := resp.Header.Get("Cache-Control"); cc != "" {
		t.Errorf("icon cache-control = %q, want default", cc)
	}
}

func TestShareTargetWithoutServiceWorker(t *testing.T) {
	h := Handler(fstest.MapFS{"index.html": {Data: []byte("index")}})
	resp, _ := serve(t, h, "POST", ShareTargetPath)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303", resp.StatusCode)
	}
	if loc := resp.Header.Get("Location"); loc != "/upload?shared=unavailable" {
		t.Errorf("location = %q", loc)
	}
	// 다른 경로의 POST 는 그대로 막는다.
	if resp, _ := serve(t, h, "POST", "/upload"); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("POST /upload status = %d", resp.StatusCode)
	}
}

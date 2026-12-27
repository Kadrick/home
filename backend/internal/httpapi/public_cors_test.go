package httpapi_test

import (
	"net/http"
	"testing"
)

// 블로그처럼 다른 도메인의 스크립트가 공개 갤러리를 읽을 수 있어야 하고,
// 관리용 서버는 같은 경로라도 다른 도메인에 열리면 안 된다.
func TestGalleryCORSOnlyOnPublicServer(t *testing.T) {
	s := newTestServer(t, 10<<20)
	photo := s.uploadOne(t, "a.jpg", photoWithSecret(t, 50, 50, "x"))
	mustStatus(t, do(t, "PUT", s.URL+"/api/media/"+photo.ID+"/public"), http.StatusOK).Body.Close()

	const allow = "Access-Control-Allow-Origin"
	base := "/api/gallery/" + photo.ID
	for path, status := range map[string]int{
		"/api/gallery":         http.StatusOK,
		base:                   http.StatusOK,
		base + "/thumb.jpg":    http.StatusOK,
		base + "/display.jpg":  http.StatusOK,
		"/api/gallery/missing": http.StatusNotFound, // 오류 내용도 블로그에서 읽을 수 있게
	} {
		res := mustStatus(t, do(t, "GET", s.public.URL+path), status)
		res.Body.Close()
		if got := res.Header.Get(allow); got != "*" {
			t.Errorf("공개 서버 %s: %s = %q, want *", path, allow, got)
		}
		res = mustStatus(t, do(t, "GET", s.URL+path), status)
		res.Body.Close()
		if got := res.Header.Get(allow); got != "" {
			t.Errorf("관리용 서버 %s: %s = %q, 없어야 합니다", path, allow, got)
		}
	}
}

func TestPublicServerAnswersHead(t *testing.T) {
	s := newTestServer(t, 10<<20)
	photo := s.uploadOne(t, "a.jpg", photoWithSecret(t, 50, 50, "x"))
	mustStatus(t, do(t, "PUT", s.URL+"/api/media/"+photo.ID+"/public"), http.StatusOK).Body.Close()

	for _, path := range []string{"/api/gallery", "/api/gallery/" + photo.ID + "/display.jpg"} {
		res := mustStatus(t, do(t, "HEAD", s.public.URL+path), http.StatusOK)
		if body := readAll(t, res); len(body) != 0 {
			t.Errorf("HEAD %s 에 본문이 있습니다: %d바이트", path, len(body))
		}
	}
	mustStatus(t, do(t, "HEAD", s.public.URL+"/api/media"), http.StatusNotFound).Body.Close()
}

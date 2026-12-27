package httpapi

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/gallery"
)

// PublicOptions 는 공개 갤러리 서버 설정이다.
type PublicOptions struct {
	Gallery *gallery.Service
	Catalog *catalog.Service // nil 이면 캡션·모델·태그 없이 내보낸다
	Logger  *slog.Logger
	WebUI   http.Handler // /api 이외의 경로. nil 이면 404.
}

// NewPublic 은 인터넷에 여는 읽기 전용 서버의 핸들러다.
//
// 여기에는 공개한 사진의 목록과 파생본(썸네일·크게 보기용)만 있다. 업로드·삭제·편집,
// 전체 미디어 목록, 원본 파일 경로는 라우트 자체가 없으므로 실수로 열릴 일이 없다.
// GET/HEAD 가 아닌 요청은 라우팅 전에 거절한다.
func NewPublic(opt PublicOptions) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(requestLogger(opt.Logger))
	r.Use(middleware.Recoverer)
	r.Use(publicHeaders)
	r.Use(readOnly)
	r.Use(headAsGet)

	api := &galleryAPI{g: opt.Gallery, cat: opt.Catalog, log: opt.Logger, public: true}
	r.Route("/api", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})
		r.Get("/site", siteInfo("public"))
		r.Route("/gallery", func(r chi.Router) {
			r.Use(allowAnyOrigin)
			api.routes(r)
		})
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "not_found", "API 경로가 없습니다")
		})
	})
	if opt.WebUI != nil {
		r.Handle("/*", opt.WebUI)
	}
	return r
}

// siteInfo 는 웹 화면이 어느 서버에 붙었는지 알 수 있게 한다.
// "public" 이면 보기 전용 갤러리 화면을, "admin" 이면 업로드·관리 화면을 보여주면 된다.
func siteInfo(mode string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]string{"mode": mode})
	}
}

func readOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "이 서버는 보기만 할 수 있습니다")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// headAsGet 은 HEAD 를 같은 경로의 GET 라우트로 보낸다 (링크 검사기 등이 쓴다). 본문은 net/http 가 뺀다.
// chi 의 middleware.GetHead 는 Route 로 묶은 경로의 맨 앞("/api/gallery")을 놓쳐 405 가 된다.
func headAsGet(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			chi.RouteContext(r.Context()).RouteMethod = http.MethodGet
		}
		next.ServeHTTP(w, r)
	})
}

// allowAnyOrigin 은 다른 사이트(블로그 등)의 스크립트가 응답을 읽을 수 있게 한다.
// 누구나 로그인 없이 볼 수 있는 공개 사진에만 쓴다. 관리용 서버에는 절대 붙이지 않는다:
// 붙이면 방문한 아무 웹사이트나 비공개 사진을 읽을 수 있게 된다.
func allowAnyOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		next.ServeHTTP(w, r)
	})
}

// publicHeaders 는 인터넷에 열린 서버에 붙이는 기본 보안 헤더다.
func publicHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

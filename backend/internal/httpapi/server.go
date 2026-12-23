// Package httpapi 는 HTTP 라우팅과 /api 핸들러를 맡는다.
package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/Kadrick/home/backend/internal/autoadjust"
	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/backup"
	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/cutout"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/recommend"
)

// Options 는 라우터 설정이다.
type Options struct {
	Media          *media.Service
	Gallery        *gallery.Service
	Autotag        *autotag.Service // nil 이면 자동 태깅 없음
	Catalog        *catalog.Service
	MaxUploadBytes int64
	Logger         *slog.Logger
	WebUI          http.Handler // /api 이외의 경로. nil 이면 404.
	// AutoAdjust 는 편집 화면의 자동 보정 추천. nil 이면 자동 레벨만 쓴다.
	AutoAdjust *autoadjust.Service
	// Cutout 은 사진에서 인물을 나눈다. nil 이면 꺼져 있다.
	Cutout *cutout.Service
	// Server 는 웹의 서버 상태·설정 화면. nil 이면 그 API 가 없다.
	Server *ServerInfo
	// Backup 은 매일 백업 상태·지금 백업하기. nil 이면 백업이 꺼져 있다.
	Backup BackupControl
}

// BackupControl 은 매일 백업 스케줄러(backup.Scheduler)다.
type BackupControl interface {
	Status() backup.Status
	Trigger() bool
}

type server struct {
	media     *media.Service
	gallery   *gallery.Service
	autotag   *autotag.Service
	catalog   *catalog.Service
	picker    *recommend.Picker
	maxUpload int64
	log       *slog.Logger
	autoadj   *autoadjust.Service
	cutout    *cutout.Service
	backup    BackupControl
	// editSlots 는 동시에 돌릴 사진 편집 수를 제한한다 (큰 사진 한 장이 수백 MB 메모리를 쓴다).
	editSlots chan struct{}
}

// New 는 관리용 서버(업로드·삭제·편집 포함)의 HTTP 핸들러를 만든다.
// 인증이 없으므로 이 서버는 집 내부망·Tailscale 에만 열고 인터넷에는 NewPublic 을 연다.
func New(opt Options) http.Handler {
	s := &server{
		media:     opt.Media,
		gallery:   opt.Gallery,
		autotag:   opt.Autotag,
		catalog:   opt.Catalog,
		picker:    recommend.NewPicker(opt.Media, recommend.DefaultRecent),
		maxUpload: opt.MaxUploadBytes,
		log:       opt.Logger,
		editSlots: make(chan struct{}, maxConcurrentEdits),
		autoadj:   opt.AutoAdjust,
		cutout:    opt.Cutout,
		backup:    opt.Backup,
	}
	if s.autoadj == nil {
		s.autoadj = autoadjust.New(autoadjust.Config{Mode: "builtin"}, opt.Media, "", opt.Logger)
		s.autoadj.SetPreviews(opt.Gallery)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(requestLogger(opt.Logger))
	r.Use(middleware.Recoverer)

	r.Route("/api", func(r chi.Router) {
		r.Get("/health", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		})
		r.Route("/media", func(r chi.Router) {
			r.Get("/", s.listMedia)
			r.Get("/devices", s.listDevices)
			r.Get("/dates", s.listDates)
			r.Get("/on-this-day", s.onThisDay)
			r.Post("/", s.uploadMedia)
			r.Post("/check-names", s.checkNames)
			r.Post("/compare", s.compareUpload)
			r.Get("/{id}", s.getMedia)
			r.Delete("/{id}", s.deleteMedia)
			r.Get("/{id}/content", s.mediaContent)
			r.Get("/{id}/thumb.jpg", s.mediaPreview(gallery.SizeThumb))
			r.Get("/{id}/display.jpg", s.mediaPreview(gallery.SizeDisplay))
			r.Get("/{id}/public", s.getPublic)
			r.Put("/{id}/public", s.publish)
			r.Delete("/{id}/public", s.unpublish)
			r.Get("/{id}/auto-adjust", s.autoAdjust)
			r.Get("/{id}/subject.png", s.subjectMask)
			r.Post("/{id}/edits", s.createEdit)
			r.Get("/{id}/analysis", s.getAnalysis)
			r.Post("/{id}/analysis", s.reanalyze)
			r.Put("/{id}/labels", s.setLabels)
		})
		r.Route("/people", func(r chi.Router) {
			r.Get("/", s.listPeople)
			r.Post("/", s.createPerson)
			r.Get("/{id}", s.getPerson)
			r.Put("/{id}", s.updatePerson)
			r.Delete("/{id}", s.deletePerson)
		})
		r.Route("/tags", func(r chi.Router) {
			r.Get("/", s.listTags)
			r.Post("/", s.createTag)
			r.Put("/{id}", s.updateTag)
			r.Delete("/{id}", s.deleteTag)
		})
		// 공개 갤러리에 보이는 그대로 (관리 화면에서 미리 보기용)
		r.Route("/gallery", (&galleryAPI{g: opt.Gallery, cat: opt.Catalog, log: opt.Logger}).routes)
		r.Get("/site", siteInfo("admin"))
		r.Route("/auto-adjust", func(r chi.Router) {
			r.Get("/status", s.autoAdjustStatus)
			r.Post("/train", s.trainAutoAdjust)
			r.Post("/bootstrap", s.bootstrapAutoAdjust)
			r.Get("/seeds", s.listSeeds)
			r.Get("/answers", s.exportAnswers)
			r.Post("/answers", s.importAnswers)
			r.Delete("/seeds/{id}", s.deleteSeed)
		})
		r.Get("/autotag", s.autotagInfo)
		r.Group(func(r chi.Router) {
			// 분석기가 claude 면 사진마다 요금이 드니, 다른 사이트가 몰래 시키지 못하게 막는다.
			host := ""
			if opt.Server != nil {
				host = opt.Server.PublicHost
			}
			r.Use(adminGuard(host))
			r.Post("/autotag/reanalyze", s.reanalyzeAll)
			r.Post("/autotag/train", s.trainAutotag)
		})
		if opt.Server != nil {
			(&serverAPI{server: s, info: *opt.Server}).routes(r)
		}
		r.Get("/backup", s.backupStatus)
		r.Post("/backup/run", s.runBackup)
		r.Route("/recommendations", func(r chi.Router) {
			r.Get("/random", s.randomRecommendation)
			r.Get("/random/content", s.randomRecommendationContent)
		})
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "not_found", "API 경로가 없습니다")
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "허용되지 않는 메서드입니다")
		})
	})

	if opt.WebUI != nil {
		r.Handle("/*", opt.WebUI)
	}
	return r
}

// requestLogger 는 요청 하나마다 slog 로 한 줄을 남긴다.
func requestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			log.Info("http",
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"bytes", ww.BytesWritten(),
				"dur", time.Since(start).Round(time.Millisecond),
				"req_id", middleware.GetReqID(r.Context()),
			)
		})
	}
}

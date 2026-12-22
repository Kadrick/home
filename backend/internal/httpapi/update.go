package httpapi

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Kadrick/home/backend/internal/update"
)

type updateAPI struct {
	u          *update.Updater
	publicHost string
}

// routes 는 관리용 서버에만 붙인다 (NewPublic 에는 없다).
func (a updateAPI) routes(r chi.Router) {
	r.Get("/", a.status)
	r.Group(func(r chi.Router) {
		r.Use(adminGuard(a.publicHost))
		r.Post("/check", a.check)
		r.Post("/apply", a.apply)
	})
}

func (a updateAPI) status(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, a.u.Status())
}

// check 는 확인에 실패해도 200 이다. 화면은 checkFailed 를 보고 알린다.
func (a updateAPI) check(w http.ResponseWriter, r *http.Request) {
	_ = a.u.Check(r.Context())
	a.status(w, r)
}

func (a updateAPI) apply(w http.ResponseWriter, r *http.Request) {
	switch err := a.u.Apply(); {
	case errors.Is(err, update.ErrBusy):
		writeError(w, http.StatusConflict, "update_busy", "이미 업데이트하는 중입니다")
	case errors.Is(err, update.ErrUpToDate):
		writeError(w, http.StatusConflict, "up_to_date", "설치할 새 버전이 없습니다")
	case errors.Is(err, update.ErrUnsupported):
		writeError(w, http.StatusConflict, "update_unsupported", "서비스로 설치한 서버만 업데이트할 수 있습니다")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "internal", "업데이트를 시작하지 못했습니다")
	default:
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusAccepted, a.u.Status())
	}
}

package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/media"
)

type autotagInfo struct {
	Enabled    bool             `json:"enabled"`
	Analyzer   string           `json:"analyzer"`
	Vocabulary []string         `json:"vocabulary"`
	Counts     map[string]int64 `json:"counts"`
	// LastError 는 실패한 사진이 있을 때 가장 최근 이유다.
	LastError string           `json:"lastError,omitempty"`
	Learning  autotag.Learning `json:"learning"`
}

// GET /api/autotag : 자동 태깅 설정과 진행 상황
func (s *server) autotagInfo(w http.ResponseWriter, r *http.Request) {
	info := autotagInfo{Enabled: s.autotag.Enabled(), Analyzer: s.autotag.AnalyzerName(), Vocabulary: autotag.Tags(), Counts: map[string]int64{}}
	if s.autotag != nil {
		counts, err := s.autotag.Counts(r.Context())
		if err != nil {
			s.internalError(w, r, err)
			return
		}
		info.Counts = counts
		if info.LastError, err = s.autotag.LastError(r.Context()); err != nil {
			s.internalError(w, r, err)
			return
		}
		if info.Learning, err = s.autotag.Learning(r.Context()); err != nil {
			s.internalError(w, r, err)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, info)
}

// POST /api/autotag/reanalyze : 모든 사진을 다시 분석 → 202 {"queued": n}
func (s *server) reanalyzeAll(w http.ResponseWriter, r *http.Request) {
	if !s.autotag.Enabled() {
		writeError(w, http.StatusConflict, "autotag_disabled", "자동 태깅이 꺼져 있습니다 (AUTOTAG_ANALYZERS)")
		return
	}
	n, err := s.autotag.ReanalyzeAll(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	s.log.Info("autotag: reanalyze all requested", "photos", n)
	writeJSON(w, http.StatusAccepted, map[string]int64{"queued": n})
}

// POST /api/autotag/train : 직접 고친 태그를 지금 배우기 → 202, 진행은 GET /api/autotag 의 learning 으로 확인
func (s *server) trainAutotag(w http.ResponseWriter, r *http.Request) {
	err := s.autotag.RequestTraining(r.Context())
	switch {
	case errors.Is(err, autotag.ErrNoLearner):
		writeError(w, http.StatusConflict, "autotag_no_learner", "이 PC의 AI(command 분석기)를 켜야 배울 수 있습니다")
	case errors.Is(err, autotag.ErrNoLabels):
		writeError(w, http.StatusConflict, "autotag_no_labels", "아직 직접 고친 분류 태그가 없습니다")
	case err != nil:
		s.internalError(w, r, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// GET /api/media/{id}/analysis : 사진의 자동 분석 상태와 결과
func (s *server) getAnalysis(w http.ResponseWriter, r *http.Request) {
	m, ok := s.lookup(w, r)
	if !ok {
		return
	}
	if s.autotag == nil {
		writeJSON(w, http.StatusOK, autotag.Analysis{MediaID: m.ID, Status: autotag.StatusNone, Labels: []autotag.Label{}})
		return
	}
	a, err := s.autotag.Get(r.Context(), m.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

// POST /api/media/{id}/analysis : 다시 분석 (202, 결과는 GET 으로 확인)
func (s *server) reanalyze(w http.ResponseWriter, r *http.Request) {
	m, ok := s.lookup(w, r)
	if !ok {
		return
	}
	if !s.autotag.Enabled() {
		writeError(w, http.StatusConflict, "autotag_disabled", "자동 태깅이 꺼져 있습니다 (AUTOTAG_ANALYZERS)")
		return
	}
	if m.Type != media.KindImage {
		writeError(w, http.StatusBadRequest, "not_image", "사진만 분석할 수 있습니다")
		return
	}
	if err := s.autotag.Enqueue(r.Context(), m); err != nil {
		s.internalError(w, r, err)
		return
	}
	a, err := s.autotag.Get(r.Context(), m.ID)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, a)
}

// queueAutotag 는 새로 올린 사진을 분석 큐에 넣는다. 실패해도 업로드는 성공으로 둔다
// (다음 서버 시작 때 분석 안 된 사진을 다시 큐에 넣는다).
func (s *server) queueAutotag(ctx context.Context, items []media.Media) {
	if !s.autotag.Enabled() {
		return
	}
	ctx = context.WithoutCancel(ctx)
	for _, m := range items {
		if err := s.autotag.Enqueue(ctx, m); err != nil {
			s.log.Warn("autotag: enqueue", "id", m.ID, "err", err)
		}
	}
}

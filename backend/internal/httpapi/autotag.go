package httpapi

import (
	"context"
	"net/http"

	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/media"
)

type autotagInfo struct {
	Enabled    bool             `json:"enabled"`
	Analyzer   string           `json:"analyzer"`
	Vocabulary []string         `json:"vocabulary"`
	Counts     map[string]int64 `json:"counts"`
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
	}
	writeJSON(w, http.StatusOK, info)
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

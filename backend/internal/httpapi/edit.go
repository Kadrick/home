package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Kadrick/home/backend/internal/autoadjust"
	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

const (
	maxConcurrentEdits = 2
	// 리터치 획의 좌표와 배경 마스크 PNG 가 들어가므로 넉넉하게 잡는다 (개수와 크기는 imageedit 이 따로 제한한다).
	maxRecipeBytes = 4 << 20
)

// GET /api/media/{id}/auto-adjust
// 사진을 분석해 자동 보정 값을 돌려준다 (autoadjust.Suggestion). 파일은 바꾸지 않는다.
// method 는 "auto-levels-v1"(자동 레벨) 또는 "personal-v1"(내 편집을 배운 값) 등이다.
// 웹은 이 값을 편집 화면의 슬라이더에 넣어 미리 보여 주고, 저장은 POST /edits 로 한다.
func (s *server) autoAdjust(w http.ResponseWriter, r *http.Request) {
	m, data, ok := s.loadEditable(w, r)
	if !ok {
		return
	}
	var sug autoadjust.Suggestion
	err := s.withEditSlot(r.Context(), func() (err error) {
		sug, err = s.autoadj.Suggest(r.Context(), m, data)
		return err
	})
	if err != nil {
		s.editError(w, r, err)
		return
	}
	// 편집을 저장할수록 추천이 바뀌므로 캐시하지 않는다.
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, sug)
}

// POST /api/media/{id}/edits  (본문: imageedit.Recipe JSON)
// 편집을 적용한 새 미디어를 만들어 201 로 돌려준다. 원본은 그대로 두고 sourceId 로 연결한다.
func (s *server) createEdit(w http.ResponseWriter, r *http.Request) {
	var recipe imageedit.Recipe
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxRecipeBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&recipe); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_edit", "편집 내용(JSON)을 읽지 못했습니다")
		return
	}
	if err := recipe.Validate(); err != nil {
		s.editError(w, r, err)
		return
	}
	if recipe.IsNoop() {
		writeError(w, http.StatusBadRequest, "no_changes", "바뀐 내용이 없습니다")
		return
	}

	src, data, ok := s.loadEditable(w, r)
	if !ok {
		return
	}
	var out imageedit.Output
	err := s.withEditSlot(r.Context(), func() (err error) {
		out, err = imageedit.Render(data, src.MimeType, recipe)
		return err
	})
	data = nil // 원본 바이트는 더 이상 필요 없다
	if err != nil {
		s.editError(w, r, err)
		return
	}

	// 배경 마스크는 수백 KB 라서 남기지 않는다. 목록을 읽을 때마다 딸려 오는데 다시 쓰는 곳은 없다.
	if recipe.Background != nil {
		kept := *recipe.Background
		kept.Mask = nil
		recipe.Background = &kept
	}
	recipeJSON, _ := json.Marshal(recipe)
	m, err := s.media.SaveEdit(r.Context(), src, media.EditName(src.Name, out.Ext),
		bytes.NewReader(out.Data), string(recipeJSON))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	s.autoadj.EditSaved(recipe) // 자동 보정 학습기가 켜져 있으면 편집이 쌓일 때 다시 학습한다
	// 편집본도 원본의 캡션·모델·직접 단 태그를 그대로 갖는다.
	if err := s.catalog.CopyLabels(r.Context(), src.ID, m.ID); err != nil {
		s.log.Warn("copy labels to edit", "source", src.ID, "edit", m.ID, "err", err)
	} else if fresh, err := s.media.Get(r.Context(), m.ID); err == nil {
		m = fresh
		if err := s.attachLabels(r.Context(), []*media.Media{&m}); err != nil {
			s.log.Warn("load labels", "id", m.ID, "err", err)
		}
	}
	writeJSON(w, http.StatusCreated, m)
}

// GET /api/auto-adjust/status
// 자동 보정 학습 상태 (몇 장을 배웠는지, 자동 레벨보다 얼마나 가까운지).
func (s *server) autoAdjustStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.autoadj.Status(r.Context()))
}

// POST /api/auto-adjust/train
// 지금까지 저장한 편집으로 바로 다시 학습한다. 끝날 때까지 기다렸다가 상태를 돌려준다.
func (s *server) trainAutoAdjust(w http.ResponseWriter, r *http.Request) {
	st, err := s.autoadj.Train(r.Context())
	switch {
	case errors.Is(err, autoadjust.ErrTraining):
		writeError(w, http.StatusConflict, "training", "이미 학습 중입니다")
	case errors.Is(err, autoadjust.ErrBuiltin):
		writeError(w, http.StatusConflict, "autoadjust_builtin",
			"학습기가 꺼져 있습니다. 서버 PC 의 관리자 터미널에서 home autoadjust install 을 실행하세요")
	case err != nil:
		s.internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, st)
	}
}

// loadEditable 은 편집할 수 있는 사진인지 확인하고 원본 파일을 읽는다.
func (s *server) loadEditable(w http.ResponseWriter, r *http.Request) (media.Media, []byte, bool) {
	m, ok := s.lookup(w, r)
	if !ok {
		return m, nil, false
	}
	if m.Type != media.KindImage || !imageedit.Supported(m.MimeType) {
		s.editError(w, r, imageedit.ErrUnsupported)
		return m, nil, false
	}
	data, err := s.media.ReadFile(r.Context(), m)
	if err != nil {
		s.fileError(w, r, err)
		return m, nil, false
	}
	return m, data, true
}

// withEditSlot 은 편집 자리가 날 때까지 기다렸다가 fn 을 실행한다.
func (s *server) withEditSlot(ctx context.Context, fn func() error) error {
	select {
	case s.editSlots <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-s.editSlots }()
	return fn()
}

func (s *server) editError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, imageedit.ErrInvalidRecipe):
		writeError(w, http.StatusBadRequest, "invalid_edit", err.Error())
	case errors.Is(err, imageedit.ErrUnsupported):
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_image",
			"이 형식은 아직 편집할 수 없습니다. JPEG, PNG, WebP 사진만 편집할 수 있습니다")
	case errors.Is(err, imageedit.ErrTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "image_too_large", "사진이 너무 커서 편집할 수 없습니다")
	case errors.Is(err, context.Canceled), errors.Is(err, io.ErrUnexpectedEOF):
		// 클라이언트가 떠났으니 응답할 곳이 없다.
	default:
		s.internalError(w, r, err)
	}
}

// POST /api/auto-adjust/bootstrap  본문(선택): {"count":10} 또는 {"ids":["..."]}
// 편집 기록이 없을 때, 사진 몇 장을 Teacher(Claude)에게 맡겨 처음 정답을 만들고 학습한다.
// 뒤에서 돌므로 202 와 진행 상황을 바로 돌려주고, 진행은 GET /api/auto-adjust/status 의 bootstrap 에 있다.
func (s *server) bootstrapAutoAdjust(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Count int      `json:"count"`
		IDs   []string `json:"ids"`
	}
	if r.ContentLength != 0 {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_request", "요청(JSON)을 읽지 못했습니다")
			return
		}
	}
	if req.Count == 0 {
		req.Count = 10
	}
	st, err := s.autoadj.Bootstrap(r.Context(), req.IDs, req.Count)
	switch {
	case errors.Is(err, autoadjust.ErrBuiltin):
		writeError(w, http.StatusConflict, "autoadjust_builtin",
			"학습기가 꺼져 있습니다. 서버 PC 의 관리자 터미널에서 home autoadjust install 을 실행하세요")
	case errors.Is(err, autoadjust.ErrNoTeacher):
		writeError(w, http.StatusConflict, "no_teacher",
			"처음 정답을 만들 모델이 꺼져 있습니다. .env 에 AUTOADJUST_TEACHER=claude 와 ANTHROPIC_API_KEY 를 넣어 주세요")
	case errors.Is(err, autoadjust.ErrBootstrapping):
		writeError(w, http.StatusConflict, "bootstrapping", "이미 처음 정답을 만드는 중입니다")
	case errors.Is(err, autoadjust.ErrNoCandidates):
		writeError(w, http.StatusConflict, "no_candidates", "정답을 받을 사진이 없습니다 (아직 편집하지 않은 JPEG·PNG·WebP 사진이 필요합니다)")
	case errors.Is(err, media.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "고른 사진을 찾을 수 없습니다")
	case errors.Is(err, imageedit.ErrUnsupported):
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_image", "JPEG, PNG, WebP 사진(편집본 아님)만 고를 수 있습니다")
	case err != nil:
		s.internalError(w, r, err)
	default:
		writeJSON(w, http.StatusAccepted, st)
	}
}

// GET /api/auto-adjust/seeds
// Teacher 가 만든 처음 정답 목록 (사진 id, 이름, 값, 이유).
func (s *server) listSeeds(w http.ResponseWriter, r *http.Request) {
	seeds, err := s.autoadj.Seeds()
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if seeds == nil {
		seeds = []autoadjust.Seed{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": seeds})
}

// answersFile 은 보정값 파일이다. 내보낸 파일을 그대로 다시 가져올 수 있다.
type answersFile struct {
	Items []autoadjust.Answer `json:"items"`
}

// GET /api/auto-adjust/answers
// 저장한 편집과 처음 정답의 보정값 전부를 파일로 내려준다.
func (s *server) exportAnswers(w http.ResponseWriter, r *http.Request) {
	items, err := s.autoadj.Export(r.Context())
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="home-edits.json"`)
	writeJSON(w, http.StatusOK, answersFile{Items: items})
}

// POST /api/auto-adjust/answers  {"items":[{"name":"a.jpg","sha256":"...","look":"...","adjust":{...},"grade":{...}}]}
// 보정값 파일을 처음 정답으로 가져온다. 서버에 있는 같은 사진을 찾아 붙이고, 뒤에서 다시 배운다.
func (s *server) importAnswers(w http.ResponseWriter, r *http.Request) {
	var req answersFile
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_answers", "보정값 파일이 아니거나 이 버전에서 읽을 수 없는 파일입니다")
		return
	}
	res, err := s.autoadj.Import(r.Context(), req.Items)
	switch {
	case errors.Is(err, autoadjust.ErrBuiltin):
		writeError(w, http.StatusConflict, "autoadjust_builtin",
			"학습기가 꺼져 있습니다. 서버 PC 의 관리자 터미널에서 home autoadjust install 을 실행하세요")
	case errors.Is(err, autoadjust.ErrBadAnswers):
		writeError(w, http.StatusBadRequest, "invalid_answers", "보정값 파일의 값이 올바르지 않습니다: "+err.Error())
	case err != nil:
		s.internalError(w, r, err)
	default:
		writeJSON(w, http.StatusOK, res)
	}
}

// DELETE /api/auto-adjust/seeds/{id}
// 마음에 들지 않는 정답을 지운다. 다음 학습부터 빠진다.
func (s *server) deleteSeed(w http.ResponseWriter, r *http.Request) {
	if err := s.autoadj.DeleteSeed(chi.URLParam(r, "id")); err != nil {
		s.internalError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

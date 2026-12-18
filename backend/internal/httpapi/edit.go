package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"

	"github.com/Kadrick/home/backend/internal/imageedit"
	"github.com/Kadrick/home/backend/internal/media"
)

const (
	maxConcurrentEdits = 2
	maxRecipeBytes     = 16 << 10
)

type autoAdjustResponse struct {
	Adjust imageedit.Adjust `json:"adjust"`
	// Method 는 보정 값을 계산한 방식이다. 지금은 "auto-levels-v1"(히스토그램 분석).
	Method string `json:"method"`
}

// GET /api/media/{id}/auto-adjust
// 사진을 분석해 자동 보정 값을 돌려준다. 파일은 바꾸지 않는다.
// 웹은 이 값을 편집 화면의 슬라이더에 넣어 미리 보여 주고, 저장은 POST /edits 로 한다.
func (s *server) autoAdjust(w http.ResponseWriter, r *http.Request) {
	m, data, ok := s.loadEditable(w, r)
	if !ok {
		return
	}
	var adj imageedit.Adjust
	err := s.withEditSlot(r.Context(), func() (err error) {
		adj, err = imageedit.AutoAdjust(data, m.MimeType)
		return err
	})
	if err != nil {
		s.editError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	writeJSON(w, http.StatusOK, autoAdjustResponse{Adjust: adj, Method: imageedit.AutoMethod})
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

	recipeJSON, _ := json.Marshal(recipe)
	m, err := s.media.SaveEdit(r.Context(), src, media.EditName(src.Name, out.Ext),
		bytes.NewReader(out.Data), string(recipeJSON))
	if err != nil {
		s.internalError(w, r, err)
		return
	}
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
	data, err := os.ReadFile(s.media.FilePath(m))
	if errors.Is(err, os.ErrNotExist) {
		writeError(w, http.StatusNotFound, "file_missing", "원본 파일이 디스크에 없습니다")
		return m, nil, false
	}
	if err != nil {
		s.internalError(w, r, err)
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

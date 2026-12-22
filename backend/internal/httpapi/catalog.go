package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/media"
)

const maxLabelsBody = 64 << 10

// attachLabels 는 미디어 JSON 에 모델·태그를 채운다.
func (s *server) attachLabels(ctx context.Context, items []*media.Media) error {
	ids := make([]string, 0, len(items))
	for _, m := range items {
		ids = append(ids, m.ID)
	}
	labels, err := s.catalog.LabelsFor(ctx, ids)
	if err != nil {
		return err
	}
	for _, m := range items {
		l := labels[m.ID]
		if l.People != nil {
			m.People = l.People
		}
		if l.Tags != nil {
			m.Tags = l.Tags
		}
	}
	return nil
}

func ptrs(items []media.Media) []*media.Media {
	out := make([]*media.Media, len(items))
	for i := range items {
		out[i] = &items[i]
	}
	return out
}

// catalogError 는 catalog 오류를 API 오류로 바꾼다. 처리했으면 true.
func (s *server) catalogError(w http.ResponseWriter, r *http.Request, err error, notFound string) {
	var inv *catalog.InvalidError
	switch {
	case errors.As(err, &inv):
		writeError(w, http.StatusBadRequest, "invalid_"+inv.Field, inv.Message)
	case errors.Is(err, catalog.ErrDuplicate):
		writeError(w, http.StatusConflict, "duplicate", "같은 이름이 이미 있습니다")
	case errors.Is(err, catalog.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", notFound)
	case errors.Is(err, catalog.ErrMediaAbsent):
		writeError(w, http.StatusNotFound, "not_found", "미디어를 찾을 수 없습니다")
	default:
		s.internalError(w, r, err)
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLabelsBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "요청 본문 JSON 이 올바르지 않습니다")
		return false
	}
	return true
}

type itemsResponse[T any] struct {
	Items []T `json:"items"`
}

// GET /api/people?sort=name|count|recent
func (s *server) listPeople(w http.ResponseWriter, r *http.Request) {
	sortBy := r.URL.Query().Get("sort")
	switch sortBy {
	case "", catalog.SortName, catalog.SortCount, catalog.SortRecent:
	default:
		writeError(w, http.StatusBadRequest, "invalid_sort", "sort 는 name, count, recent 중 하나여야 합니다")
		return
	}
	people, err := s.catalog.People(r.Context(), sortBy)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, itemsResponse[catalog.Person]{Items: people})
}

// POST /api/people {name, instagram, x, note}
func (s *server) createPerson(w http.ResponseWriter, r *http.Request) {
	var in catalog.PersonInput
	if !decodeBody(w, r, &in) {
		return
	}
	p, err := s.catalog.CreatePerson(r.Context(), in)
	if err != nil {
		s.catalogError(w, r, err, "")
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// GET /api/people/{id}
func (s *server) getPerson(w http.ResponseWriter, r *http.Request) {
	p, err := s.catalog.Person(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		s.catalogError(w, r, err, "모델을 찾을 수 없습니다")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// PUT /api/people/{id} {name, instagram, x, note}
func (s *server) updatePerson(w http.ResponseWriter, r *http.Request) {
	var in catalog.PersonInput
	if !decodeBody(w, r, &in) {
		return
	}
	p, err := s.catalog.UpdatePerson(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		s.catalogError(w, r, err, "모델을 찾을 수 없습니다")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// DELETE /api/people/{id}
func (s *server) deletePerson(w http.ResponseWriter, r *http.Request) {
	if err := s.catalog.DeletePerson(r.Context(), chi.URLParam(r, "id")); err != nil {
		s.catalogError(w, r, err, "모델을 찾을 수 없습니다")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/tags?kind=
func (s *server) listTags(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != "" && !catalog.ValidKind(kind) {
		writeError(w, http.StatusBadRequest, "invalid_kind", "kind 는 event, work, character, general, category 중 하나여야 합니다")
		return
	}
	tags, err := s.catalog.Tags(r.Context(), kind)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, itemsResponse[catalog.Tag]{Items: tags})
}

// POST /api/tags {kind, name, parentId}
// 같은 태그가 있으면 200 으로 그것을, 새로 만들었으면 201 을 돌려준다.
func (s *server) createTag(w http.ResponseWriter, r *http.Request) {
	var in catalog.TagInput
	if !decodeBody(w, r, &in) {
		return
	}
	t, created, err := s.catalog.CreateTag(r.Context(), in)
	if err != nil {
		s.catalogError(w, r, err, "")
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, t)
}

// PUT /api/tags/{id} {name, parentId}
func (s *server) updateTag(w http.ResponseWriter, r *http.Request) {
	var in catalog.TagInput
	if !decodeBody(w, r, &in) {
		return
	}
	t, err := s.catalog.UpdateTag(r.Context(), chi.URLParam(r, "id"), in)
	if err != nil {
		s.catalogError(w, r, err, "태그를 찾을 수 없습니다")
		return
	}
	writeJSON(w, http.StatusOK, t)
}

// DELETE /api/tags/{id}
func (s *server) deleteTag(w http.ResponseWriter, r *http.Request) {
	if err := s.catalog.DeleteTag(r.Context(), chi.URLParam(r, "id")); err != nil {
		s.catalogError(w, r, err, "태그를 찾을 수 없습니다")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PUT /api/media/{id}/labels {caption, people: [id], tags: [id]}
// 캡션·모델·태그를 통째로 바꾸고 바뀐 미디어를 돌려준다.
func (s *server) setLabels(w http.ResponseWriter, r *http.Request) {
	var in catalog.LabelsInput
	if !decodeBody(w, r, &in) {
		return
	}
	id := chi.URLParam(r, "id")
	if err := s.catalog.SetLabels(r.Context(), id, in); err != nil {
		s.catalogError(w, r, err, "")
		return
	}
	s.autotag.LabelsChanged()
	m, ok := s.lookup(w, r)
	if !ok {
		return
	}
	if err := s.attachLabels(r.Context(), []*media.Media{&m}); err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

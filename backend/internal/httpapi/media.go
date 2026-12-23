package httpapi

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/storage"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

var errBadMultipart = errors.New("bad multipart body")

type listResponse struct {
	Items      []media.Media `json:"items"`
	NextCursor *string       `json:"nextCursor"`
}

type uploadResponse struct {
	Items []media.Media `json:"items"`
	// Replace 는 replace= 로 올렸을 때 어떻게 됐는지다.
	Replace *replaceResult `json:"replace,omitempty"`
}

// GET /api/media?type=&sort=&device=&date=&from=&to=&person=&tag=&limit=&cursor=
func (s *server) listMedia(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	opt := media.ListOptions{
		Type: q.Get("type"), Sort: q.Get("sort"), Device: q.Get("device"),
		From: q.Get("from"), To: q.Get("to"), Cursor: q.Get("cursor"),
		Person: q.Get("person"), Tag: q.Get("tag"),
	}
	if d := q.Get("date"); d != "" {
		opt.From, opt.To = d, d
	}
	if !validTypeParam(w, opt.Type) || !validDeviceParam(w, opt.Device) {
		return
	}
	if opt.Sort == "" {
		opt.Sort = media.SortUploaded
	}
	if opt.Sort != media.SortUploaded && opt.Sort != media.SortTaken {
		writeError(w, http.StatusBadRequest, "invalid_sort", "sort 는 uploaded 또는 taken 이어야 합니다")
		return
	}
	for _, d := range []string{opt.From, opt.To} {
		if d != "" && !media.ValidDate(d) {
			writeError(w, http.StatusBadRequest, "invalid_date", "날짜는 YYYY, YYYY-MM, YYYY-MM-DD 중 하나여야 합니다")
			return
		}
	}
	limit, ok := limitParam(w, q.Get("limit"), defaultListLimit, maxListLimit)
	if !ok {
		return
	}
	opt.Limit = limit

	items, next, err := s.media.List(r.Context(), opt)
	if errors.Is(err, media.ErrBadCursor) {
		writeError(w, http.StatusBadRequest, "invalid_cursor", "cursor 는 이전 응답의 nextCursor 여야 합니다")
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	if err := s.attachLabels(r.Context(), ptrs(items)); err != nil {
		s.internalError(w, r, err)
		return
	}
	resp := listResponse{Items: items}
	if next != "" {
		resp.NextCursor = &next
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/media (multipart/form-data, 필드 이름 "files", 여러 개 가능)
// ?replace={id} 이면 파일 하나를 올려 그 미디어를 대치한다 (replace.go).
func (s *server) uploadMedia(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, s.maxUpload)
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_upload", "multipart/form-data 요청이어야 합니다")
		return
	}

	replaceID := r.URL.Query().Get("replace")

	var saved []media.Media
	fail := func(err error) {
		// 요청 하나는 전부 성공하거나 전부 실패하도록, 이미 저장한 파일은 되돌린다.
		// 클라이언트가 끊겨 요청 context 가 취소돼도 정리는 끝까지 한다.
		ctx := context.WithoutCancel(r.Context())
		for _, m := range saved {
			if derr := s.media.Delete(ctx, m.ID); derr != nil {
				s.log.Warn("rollback upload", "id", m.ID, "err", derr)
			}
		}
		var maxErr *http.MaxBytesError
		switch {
		case errors.As(err, &maxErr):
			writeError(w, http.StatusRequestEntityTooLarge, "too_large",
				"업로드 최대 크기("+strconv.FormatInt(s.maxUpload>>20, 10)+"MB)를 넘었습니다")
		case errors.Is(err, errReplaceMany):
			writeError(w, http.StatusBadRequest, "replace_one", "대치할 때는 파일을 하나만 올려야 합니다")
		case errors.Is(err, errBadMultipart):
			writeError(w, http.StatusBadRequest, "invalid_upload", "multipart 본문 형식이 잘못됐습니다")
		case errors.Is(err, storage.ErrUnavailable):
			s.fileError(w, r, err)
		case errors.Is(err, io.ErrUnexpectedEOF):
			writeError(w, http.StatusBadRequest, "upload_interrupted", "업로드가 중간에 끊겼습니다")
		default:
			s.internalError(w, r, err)
		}
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var maxErr *http.MaxBytesError
			if !errors.As(err, &maxErr) && !errors.Is(err, io.ErrUnexpectedEOF) {
				err = errors.Join(errBadMultipart, err)
			}
			fail(err)
			return
		}
		if part.FormName() != "files" || part.FileName() == "" {
			part.Close()
			continue
		}
		if replaceID != "" && len(saved) > 0 {
			part.Close()
			fail(errReplaceMany)
			return
		}
		m, err := s.media.Save(r.Context(), part.FileName(), part)
		part.Close()
		if err != nil {
			fail(err)
			return
		}
		saved = append(saved, m)
	}

	if len(saved) == 0 {
		writeError(w, http.StatusBadRequest, "no_files", `"files" 필드에 파일이 없습니다`)
		return
	}
	resp := uploadResponse{Items: saved}
	if replaceID != "" {
		m, res, err := s.replaceMedia(r.Context(), replaceID, saved[0], r.URL.Query().Get("different") == "1")
		if err != nil {
			fail(err)
			return
		}
		resp.Items, resp.Replace = []media.Media{m}, &res
	}
	if resp.Replace == nil || resp.Replace.Result != replaceIdentical {
		s.queueAutotag(r.Context(), resp.Items)
	}
	writeJSON(w, http.StatusCreated, resp)
}

// GET /api/media/{id}
func (s *server) getMedia(w http.ResponseWriter, r *http.Request) {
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

// DELETE /api/media/{id}
func (s *server) deleteMedia(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	twin, err := s.media.Twin(r.Context(), id) // 지우고 나면 찾을 수 없다
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	err = s.media.Delete(r.Context(), id)
	if errors.Is(err, media.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "미디어를 찾을 수 없습니다")
		return
	}
	if err != nil {
		s.fileError(w, r, err)
		return
	}
	// 공개 목록은 DB 가 함께 지운다. 남은 파생본 파일만 정리한다.
	if err := s.gallery.Forget(id); err != nil {
		s.log.Warn("remove previews", "id", id, "err", err)
	}
	// 두 번 올린 사진의 한쪽을 지운 것이면, 배운 보정값은 남은 사진으로 옮긴다.
	if twin != "" {
		if err := s.autoadj.MoveSeed(id, twin); err != nil {
			s.log.Warn("move auto adjust answer", "id", id, "to", twin, "err", err)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/media/{id}/content
// Range 요청을 지원하므로 <video>, <audio>, <img> 의 src 로 바로 쓸 수 있다.
// ?download=1 이면 다운로드(attachment)로 보낸다.
func (s *server) mediaContent(w http.ResponseWriter, r *http.Request) {
	m, ok := s.lookup(w, r)
	if !ok {
		return
	}
	f, err := s.media.Open(r.Context(), m)
	if err != nil {
		s.fileError(w, r, err)
		return
	}
	defer f.Close()

	disposition := "inline"
	if m.Type == media.KindOther || r.URL.Query().Get("download") == "1" {
		disposition = "attachment"
	}
	h := w.Header()
	h.Set("Content-Type", m.MimeType)
	h.Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": m.Name}))
	h.Set("ETag", `"`+m.SHA256+`"`)
	h.Set("Cache-Control", "private, max-age=86400")
	// 업로드된 파일(예: SVG, HTML)을 직접 열어도 스크립트가 실행되지 않게 막는다.
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "sandbox")
	// 원본은 바뀌지 않으므로 올린 시각을 수정 시각으로 쓴다 (원격 저장소도 같은 값).
	http.ServeContent(w, r, "", m.CreatedAt, f)
}

func (s *server) lookup(w http.ResponseWriter, r *http.Request) (media.Media, bool) {
	m, err := s.media.Get(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, media.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "미디어를 찾을 수 없습니다")
		return media.Media{}, false
	}
	if err != nil {
		s.internalError(w, r, err)
		return media.Media{}, false
	}
	return m, true
}

// fileError 는 원본 파일을 열거나 읽지 못했을 때의 응답이다.
func (s *server) fileError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		writeError(w, http.StatusNotFound, "file_missing", "원본 파일이 저장소에 없습니다")
	case errors.Is(err, storage.ErrUnavailable):
		s.log.Error("storage unavailable", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusServiceUnavailable, "storage_unavailable",
			"사진 저장소("+s.media.Store().Kind()+")에 연결하지 못했습니다. 저장소 PC·서버가 켜져 있는지 확인해 주세요")
	default:
		s.internalError(w, r, err)
	}
}

func (s *server) internalError(w http.ResponseWriter, r *http.Request, err error) {
	s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "서버 오류가 발생했습니다")
}

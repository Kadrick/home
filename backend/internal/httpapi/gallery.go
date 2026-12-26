package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/preview"
)

const (
	defaultGalleryLimit = 30
	maxGalleryLimit     = 100
)

// galleryAPI 는 공개 갤러리 조회 API 다. 공개 서버와 관리용 서버에 똑같이 붙는다.
// 공개된 사진의 파생본만 보내며, 원본·촬영 위치·촬영한 시각(시·분)은 절대 보내지 않는다.
// 정보 화면에 보여줄 사진 이름(확장자 뺌)과 찍은 날은 보낸다.
type galleryAPI struct {
	g      *gallery.Service
	cat    *catalog.Service // 캡션·모델(SNS 크레딧)·태그. 자동 분류 태그와 출처 정보는 내보내지 않는다
	log    *slog.Logger
	public bool // 공개 서버면 CDN·브라우저가 캐시하도록 public 캐시 헤더를 쓴다
}

func (a *galleryAPI) routes(r chi.Router) {
	r.Get("/", a.list)
	r.Get("/{id}", a.get)
	r.Get("/{id}/thumb.jpg", a.image(gallery.SizeThumb))
	r.Get("/{id}/display.jpg", a.image(gallery.SizeDisplay))
}

// galleryItem 은 공개 사진 하나의 API 모양이다.
type galleryItem struct {
	gallery.Item
	gallery.Details
	catalog.PublicLabels
	ThumbURL string `json:"thumbUrl"`
	ImageURL string `json:"imageUrl"`
}

func toGalleryItem(it gallery.Item, d gallery.Details, l catalog.PublicLabels) galleryItem {
	base := "/api/gallery/" + it.ID
	if l.People == nil {
		l.People = []catalog.PersonRef{}
	}
	if l.Tags == nil {
		l.Tags = []catalog.TagRef{}
	}
	return galleryItem{Item: it, Details: d, PublicLabels: l, ThumbURL: base + "/thumb.jpg", ImageURL: base + "/display.jpg"}
}

// publicItems 는 사진마다 이름·찍은 날과 캡션·모델·태그를 붙인다.
func (a *galleryAPI) publicItems(r *http.Request, items []gallery.Item) ([]galleryItem, error) {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	details, err := a.g.DetailsFor(r.Context(), ids)
	if err != nil {
		return nil, err
	}
	labels := map[string]catalog.PublicLabels{}
	if a.cat != nil {
		if labels, err = a.cat.PublicLabelsFor(r.Context(), ids); err != nil {
			return nil, err
		}
	}
	out := make([]galleryItem, 0, len(items))
	for _, it := range items {
		out = append(out, toGalleryItem(it, details[it.ID], labels[it.ID]))
	}
	return out, nil
}

type galleryListResponse struct {
	Items      []galleryItem `json:"items"`
	NextCursor *string       `json:"nextCursor"`
}

// cacheJSON 은 목록·정보 응답의 캐시 헤더다. 관리용 서버에서는 공개/비공개를 바꾼 결과가
// 바로 보여야 하므로 캐시하지 않는다.
func (a *galleryAPI) cacheJSON(w http.ResponseWriter, maxAge int) {
	if a.public {
		w.Header().Set("Cache-Control", "public, max-age="+strconv.Itoa(maxAge))
	} else {
		w.Header().Set("Cache-Control", "no-store")
	}
}

// GET /api/gallery?limit=&cursor=
func (a *galleryAPI) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := defaultGalleryLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "limit 은 1 이상의 숫자여야 합니다")
			return
		}
		limit = min(n, maxGalleryLimit)
	}
	items, next, err := a.g.List(r.Context(), limit, q.Get("cursor"))
	if errors.Is(err, gallery.ErrBadCursor) {
		writeError(w, http.StatusBadRequest, "invalid_cursor", "cursor 는 이전 응답의 nextCursor 값이어야 합니다")
		return
	}
	if err != nil {
		internalError(a.log, w, r, err)
		return
	}
	out, err := a.publicItems(r, items)
	if err != nil {
		internalError(a.log, w, r, err)
		return
	}
	resp := galleryListResponse{Items: out}
	if next != "" {
		resp.NextCursor = &next
	}
	a.cacheJSON(w, 60)
	writeJSON(w, http.StatusOK, resp)
}

// GET /api/gallery/{id}
func (a *galleryAPI) get(w http.ResponseWriter, r *http.Request) {
	it, err := a.g.Get(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, gallery.ErrNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "사진을 찾을 수 없습니다")
		return
	}
	if err != nil {
		internalError(a.log, w, r, err)
		return
	}
	out, err := a.publicItems(r, []gallery.Item{it})
	if err != nil {
		internalError(a.log, w, r, err)
		return
	}
	a.cacheJSON(w, 300)
	writeJSON(w, http.StatusOK, out[0])
}

// GET /api/gallery/{id}/thumb.jpg, /display.jpg
func (a *galleryAPI) image(size gallery.Size) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, err := a.g.PublicMedia(r.Context(), chi.URLParam(r, "id"))
		if errors.Is(err, gallery.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "사진을 찾을 수 없습니다")
			return
		}
		if err != nil {
			internalError(a.log, w, r, err)
			return
		}
		// 공개를 취소하면 하루 안에 캐시(브라우저·CDN)에서도 사라진다.
		cache := "public, max-age=86400"
		if !a.public {
			cache = "private, max-age=86400"
		}
		servePreview(a.g, a.log, w, r, m, size, cache)
	}
}

// servePreview 는 m 의 파생본 파일을 보낸다 (없으면 만든다).
func servePreview(g *gallery.Service, log *slog.Logger, w http.ResponseWriter, r *http.Request, m media.Media, size gallery.Size, cacheControl string) {
	p, err := g.Preview(r.Context(), m, size)
	if errors.Is(err, gallery.ErrNoPreview) {
		writeError(w, http.StatusNotFound, "no_preview", "이 파일은 미리보기를 만들 수 없습니다")
		return
	}
	if err != nil {
		if r.Context().Err() != nil {
			return // 클라이언트가 끊었다
		}
		internalError(log, w, r, err)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		internalError(log, w, r, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		internalError(log, w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", cacheControl)
	h.Set("ETag", fmt.Sprintf(`"%s-v%d-%s"`, m.ID, preview.Version, size))
	h.Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", info.ModTime(), f)
}

// GET /api/media/{id}/thumb.jpg, /display.jpg (관리용: 공개 여부와 상관없이 모든 사진)
func (s *server) mediaPreview(size gallery.Size) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m, ok := s.lookup(w, r)
		if !ok {
			return
		}
		servePreview(s.gallery, s.log, w, r, m, size, "private, max-age=604800")
	}
}

type publicStatus struct {
	Public bool         `json:"public"`
	Item   *galleryItem `json:"item,omitempty"`
}

func (s *server) writePublicStatus(w http.ResponseWriter, r *http.Request, it gallery.Item, public bool, err error) {
	switch {
	case errors.Is(err, gallery.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "미디어를 찾을 수 없습니다")
	case errors.Is(err, gallery.ErrNoPreview):
		writeError(w, http.StatusUnprocessableEntity, "not_publishable",
			"이 파일은 아직 공개할 수 없습니다 (JPEG, PNG, WebP, GIF 사진만 공개할 수 있습니다)")
	case err != nil:
		if r.Context().Err() != nil {
			return
		}
		s.internalError(w, r, err)
	default:
		resp := publicStatus{Public: public}
		if public {
			gi := toGalleryItem(it, gallery.Details{}, catalog.PublicLabels{})
			resp.Item = &gi
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, resp)
	}
}

// GET /api/media/{id}/public
func (s *server) getPublic(w http.ResponseWriter, r *http.Request) {
	it, public, err := s.gallery.Status(r.Context(), chi.URLParam(r, "id"))
	s.writePublicStatus(w, r, it, public, err)
}

// PUT /api/media/{id}/public: 공개한다. 이때 파생본을 만들므로 큰 사진은 1~2초 걸린다.
func (s *server) publish(w http.ResponseWriter, r *http.Request) {
	it, err := s.gallery.Publish(r.Context(), chi.URLParam(r, "id"))
	s.writePublicStatus(w, r, it, err == nil, err)
}

// DELETE /api/media/{id}/public: 공개를 취소한다.
func (s *server) unpublish(w http.ResponseWriter, r *http.Request) {
	err := s.gallery.Unpublish(r.Context(), chi.URLParam(r, "id"))
	s.writePublicStatus(w, r, gallery.Item{}, false, err)
}

func internalError(log *slog.Logger, w http.ResponseWriter, r *http.Request, err error) {
	log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal", "서버 오류가 발생했습니다")
}

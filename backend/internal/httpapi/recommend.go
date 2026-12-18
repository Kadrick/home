package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/Kadrick/home/backend/internal/media"
)

const maxExclude = 100

var deviceName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

type randomResponse struct {
	Item       media.Media `json:"item"`
	ContentURL string      `json:"contentUrl"`
}

// GET /api/recommendations/random?type=image&device=wall&exclude=id1,id2&person=&tag=
// person(모델 id), tag(태그 id; 작품이면 그 캐릭터 포함)로 고를 범위를 좁힐 수 있다.
// 무작위 미디어 하나와 원본 주소를 돌려준다. 같은 device 에는 최근에 보낸 것을 다시 주지 않는다.
func (s *server) randomRecommendation(w http.ResponseWriter, r *http.Request) {
	m, ok := s.pickRandom(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if err := s.attachLabels(r.Context(), []*media.Media{&m}); err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, randomResponse{Item: m, ContentURL: contentURL(m.ID)})
}

// GET /api/recommendations/random/content?type=image&device=wall
// 무작위 미디어의 원본으로 302 이동한다. 디스플레이 기기가 고정 주소 하나를
// <img src> 로 주기적으로 다시 불러오기만 하면 되도록 만든 주소다.
func (s *server) randomRecommendationContent(w http.ResponseWriter, r *http.Request) {
	m, ok := s.pickRandom(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, contentURL(m.ID), http.StatusFound)
}

func (s *server) pickRandom(w http.ResponseWriter, r *http.Request) (media.Media, bool) {
	q := r.URL.Query()
	kind := q.Get("type")
	if kind == "" {
		kind = media.KindImage
	}
	if !media.ValidKind(kind) {
		writeError(w, http.StatusBadRequest, "invalid_type", "type 은 video, image, audio, other 중 하나여야 합니다")
		return media.Media{}, false
	}
	device := q.Get("device")
	if device != "" && !deviceName.MatchString(device) {
		writeError(w, http.StatusBadRequest, "invalid_device", "device 는 영문, 숫자, . _ - 로 된 64자 이하 이름이어야 합니다")
		return media.Media{}, false
	}
	var exclude []string
	for _, v := range q["exclude"] {
		for id := range strings.SplitSeq(v, ",") {
			if id = strings.TrimSpace(id); id != "" {
				exclude = append(exclude, id)
			}
		}
	}
	if len(exclude) > maxExclude {
		writeError(w, http.StatusBadRequest, "invalid_exclude", "exclude 는 100개까지 줄 수 있습니다")
		return media.Media{}, false
	}

	f := media.RandomFilter{Kind: kind, Person: q.Get("person"), Tag: q.Get("tag")}
	m, err := s.picker.Next(r.Context(), device, f, exclude)
	if errors.Is(err, media.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no_media", "추천할 미디어가 없습니다")
		return media.Media{}, false
	}
	if err != nil {
		s.internalError(w, r, err)
		return media.Media{}, false
	}
	return m, true
}

func contentURL(id string) string {
	return "/api/media/" + url.PathEscape(id) + "/content"
}

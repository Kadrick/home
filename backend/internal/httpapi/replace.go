package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/media"
)

// maxCheckNames 는 한 번에 물어볼 수 있는 파일 이름 수다.
const maxCheckNames = 1000

var errReplaceMany = errors.New("replace takes one file")

// POST /api/media/check-names {"names": [...]} → {"taken": [...]}
// 올리기 전에, 이미 보관함에 있는 이름을 골라 준다.
func (s *server) checkNames(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "본문은 {\"names\": [파일 이름]} 이어야 합니다")
		return
	}
	if len(in.Names) > maxCheckNames {
		writeError(w, http.StatusBadRequest, "too_many_names", "이름은 한 번에 "+strconv.Itoa(maxCheckNames)+"개까지 물어볼 수 있습니다")
		return
	}
	taken, err := s.media.TakenNames(r.Context(), in.Names)
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"taken": taken})
}

type compareResponse struct {
	// Media 는 이름이 같은 파일 중 가장 비슷한 것이다. 그 사이 지워져 없으면 null 이고 나머지 값도 비어 있다.
	Media *media.Media   `json:"media"`
	Kind  media.Sameness `json:"kind,omitempty"`
	Count int            `json:"count"`
}

// POST /api/media/compare?name=&size= (본문: 파일 앞부분, 최대 media.CompareHead)
// 올리려는 파일이 이름이 같은 파일과 같은 사진인지 알려준다. 아무것도 저장하지 않는다.
func (s *server) compareUpload(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	size, err := strconv.ParseInt(q.Get("size"), 10, 64)
	if err != nil || size < 0 || q.Get("name") == "" {
		writeError(w, http.StatusBadRequest, "invalid_compare", "name 과 size 가 필요합니다")
		return
	}
	head, err := io.ReadAll(http.MaxBytesReader(w, r.Body, media.CompareHead))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_compare", "파일 앞부분은 "+strconv.Itoa(media.CompareHead>>10)+"KB까지 보낼 수 있습니다")
		return
	}
	// 앞부분이 모자라면 짧은 우연의 일치를 같은 파일로 볼 수 있다.
	if int64(len(head)) != min(size, media.CompareHead) {
		writeError(w, http.StatusBadRequest, "invalid_compare", "본문의 길이가 파일 앞부분과 맞지 않습니다")
		return
	}
	match, err := s.media.Compare(r.Context(), q.Get("name"), size, head)
	if errors.Is(err, media.ErrNotFound) {
		writeJSON(w, http.StatusOK, compareResponse{})
		return
	}
	if err != nil {
		s.internalError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, compareResponse{Media: &match.Media, Kind: match.Kind, Count: match.Count})
}

// 대치 결과.
const (
	replaceDone      = "replaced"  // 새 파일로 바꿨다
	replaceIdentical = "identical" // 내용이 똑같아서 있던 파일을 그대로 두었다
	replaceKept      = "kept"      // 다른 사진이라 지우지 않고 둘 다 두었다
)

type replaceResult struct {
	Result string `json:"result"`
	// Unpublished 는 공개 중이던 사진이 대치하면서 비공개가 됐는지다.
	Unpublished bool `json:"unpublished,omitempty"`
}

// replaceMedia 는 방금 저장한 m 으로 oldID 를 대치한다. 옮기는 것은 두 파일이 얼마나 같은지에 따라 다르다:
//   - 같은 파일: 있던 것을 그대로 두고 m 을 지운다.
//   - 같은 때 찍은 사진: 캡션·모델·태그, 공개, 편집본 연결을 옮긴다. 보정 정답은 색도 같을 때만 옮긴다.
//   - 알 수 없음: 캡션·모델·태그만 옮긴다. 다른 사진이 모르는 사이에 공개되면 안 되므로 공개는 옮기지 않는다.
//   - 다른 사진: 아무것도 옮기지 않는다. 사용자가 다른 사진인 줄 알고 골랐을 때(allowDifferent)만 지우고,
//     아니면 둘 다 둔다.
//
// 오류면 oldID 는 그대로다. m 은 부른 쪽이 되돌린다.
func (s *server) replaceMedia(ctx context.Context, oldID string, m media.Media, allowDifferent bool) (media.Media, replaceResult, error) {
	old, err := s.media.Get(ctx, oldID)
	if errors.Is(err, media.ErrNotFound) {
		return m, replaceResult{Result: replaceDone}, nil // 그 사이 지워졌다: 새로 올린 것과 같다
	}
	if err != nil {
		return m, replaceResult{}, err
	}

	kind := media.CompareSaved(old, m)
	if kind == media.SameFile {
		if err := s.media.Delete(ctx, m.ID); err != nil {
			return m, replaceResult{}, err
		}
		return old, replaceResult{Result: replaceIdentical}, s.attachLabels(ctx, []*media.Media{&old})
	}
	if kind == media.Different && !allowDifferent {
		return m, replaceResult{Result: replaceKept}, nil
	}

	_, wasPublic, err := s.gallery.Status(ctx, old.ID)
	if err != nil {
		return m, replaceResult{}, err
	}
	res := replaceResult{Result: replaceDone, Unpublished: wasPublic}
	carry := media.Carry{Labels: kind != media.Different}
	if kind == media.SameShot {
		carry.Edits = true
		carry.Answers = s.autoadj.SameLook(ctx, old, m)
		switch err := s.gallery.CopyPublic(ctx, old.ID, m.ID); {
		case err == nil:
			res.Unpublished = false
		case !errors.Is(err, gallery.ErrNoPreview): // 새 형식이 HEIC 등이면 공개할 수 없다
			return m, replaceResult{}, err
		}
	}
	seedTo := m.ID // 처음 정답을 옮길 사진. 색이 다르면 old 와 똑같은 다른 사진으로 (없으면 버린다)
	if !carry.Answers {
		if seedTo, err = s.media.Twin(ctx, old.ID); err != nil {
			return m, replaceResult{}, err
		}
	}
	replaced, err := s.media.Replace(ctx, old, m, carry)
	if err != nil {
		return m, replaceResult{}, err
	}
	s.log.Info("media replaced", "old", old.ID, "new", m.ID, "kind", kind)

	// 여기부터는 이미 대치가 끝났으므로 실패해도 되돌리지 않는다.
	if err := s.gallery.Forget(old.ID); err != nil {
		s.log.Warn("remove previews", "id", old.ID, "err", err)
	}
	if seedTo != "" {
		if err := s.autoadj.MoveSeed(old.ID, seedTo); err != nil {
			s.log.Warn("move auto adjust answer", "old", old.ID, "to", seedTo, "err", err)
		}
	}
	if err := s.attachLabels(ctx, []*media.Media{&replaced}); err != nil {
		s.log.Warn("read labels", "id", m.ID, "err", err)
	}
	return replaced, res, nil
}

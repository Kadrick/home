package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"github.com/Kadrick/home/backend/internal/exifmeta/exiftest"
)

type replaceJSON struct {
	Items   []labeledMediaJSON `json:"items"`
	Replace *struct {
		Result      string `json:"result"`
		Unpublished bool   `json:"unpublished"`
	} `json:"replace"`
}

func shot(taken string, w int) []byte {
	return exiftest.JPEG(exiftest.Photo{Make: "SONY", Model: "ILCE-7M4", DateTimeOrig: taken}, w, 48)
}

func (s *testServer) replace(t *testing.T, query, name string, data []byte) replaceJSON {
	t.Helper()
	body, ct := multipartBody(t, "files", file{name, data})
	resp, err := http.Post(s.URL+"/api/media?replace="+query, ct, body)
	if err != nil {
		t.Fatal(err)
	}
	return decode[replaceJSON](t, mustStatus(t, resp, http.StatusCreated))
}

func (s *testServer) ids(t *testing.T) []string {
	t.Helper()
	list := decode[listJSON](t, do(t, "GET", s.URL+"/api/media"))
	return idsOf(list.Items, func(m mediaJSON) string { return m.ID })
}

func (s *testServer) isPublic(t *testing.T, id string) bool {
	t.Helper()
	return decode[publicStatusJSON](t, mustStatus(t, do(t, "GET", s.URL+"/api/media/"+id+"/public"), http.StatusOK)).Public
}

// label 은 사진에 캡션·모델·태그를 붙이고 공개한다.
func (s *testServer) label(t *testing.T, id string) {
	t.Helper()
	person := decode[personJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/people", map[string]string{"name": "하루"}), http.StatusCreated))
	tag := decode[tagJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "general", "name": "야외"}), http.StatusCreated))
	mustStatus(t, sendJSON(t, "PUT", s.URL+"/api/media/"+id+"/labels", map[string]any{
		"caption": "첫날", "people": []string{person.ID}, "tags": []string{tag.ID},
	}), http.StatusOK)
	mustStatus(t, do(t, "PUT", s.URL+"/api/media/"+id+"/public"), http.StatusOK)
}

func (s *testServer) labels(t *testing.T, id string) labeledMediaJSON {
	t.Helper()
	return decode[labeledMediaJSON](t, mustStatus(t, do(t, "GET", s.URL+"/api/media/"+id), http.StatusOK))
}

func (s *testServer) originals(t *testing.T) int {
	t.Helper()
	n := 0
	filepath.WalkDir(filepath.Join(s.mediaDir, "originals"), func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestCheckNames(t *testing.T) {
	s := newTestServer(t, 10<<20)
	s.uploadOne(t, norm.NFD.String("여행 사진.jpg"), shot("2024:05:01 10:00:00", 64))
	s.uploadOne(t, "DSC1.JPG", shot("2024:05:01 10:00:01", 64))

	resp := sendJSON(t, "POST", s.URL+"/api/media/check-names", map[string]any{
		"names": []string{"DSC1.JPG", "DSC2.JPG", "여행 사진.jpg", norm.NFD.String("여행 사진.jpg")},
	})
	got := decode[map[string][]string](t, mustStatus(t, resp, http.StatusOK))["taken"]
	want := []string{"DSC1.JPG", "여행 사진.jpg", norm.NFD.String("여행 사진.jpg")}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("taken = %q, want %q", got, want)
	}

	resp = sendJSON(t, "POST", s.URL+"/api/media/check-names", map[string]any{"names": []string{}})
	if b := readAll(t, mustStatus(t, resp, http.StatusOK)); strings.TrimSpace(string(b)) != `{"taken":[]}` {
		t.Errorf("empty = %s", b)
	}
	mustStatus(t, sendJSON(t, "POST", s.URL+"/api/media/check-names", map[string]any{"names": make([]string, 1001)}), http.StatusBadRequest)
}

func TestCompareUpload(t *testing.T) {
	s := newTestServer(t, 10<<20)
	photo := shot("2024:05:01 10:00:00", 64)
	s.uploadOne(t, "DSC1.JPG", shot("2020:01:01 10:00:00", 64)) // 번호가 한 바퀴 돌기 전의 다른 사진
	want := s.uploadOne(t, "DSC1.JPG", photo)
	noExif := bytes.Repeat([]byte("0123456789"), 20<<10)
	video := s.uploadOne(t, "a.mp4", noExif)

	compare := func(name string, data []byte) (string, string, int) {
		t.Helper()
		u := s.URL + "/api/media/compare?name=" + url.QueryEscape(name) + "&size=" + strconv.Itoa(len(data))
		resp, err := http.Post(u, "application/octet-stream", bytes.NewReader(data[:min(len(data), 128<<10)]))
		if err != nil {
			t.Fatal(err)
		}
		got := decode[struct {
			Media *mediaJSON `json:"media"`
			Kind  string     `json:"kind"`
			Count int        `json:"count"`
		}](t, mustStatus(t, resp, http.StatusOK))
		if got.Media == nil {
			return "", got.Kind, got.Count
		}
		return got.Media.ID, got.Kind, got.Count
	}
	changed := append([]byte{}, noExif...)
	changed[0] = 'x'

	for _, c := range []struct {
		title, name string
		data        []byte
		id, kind    string
		count       int
	}{
		{"똑같은 파일", "DSC1.JPG", photo, want.ID, "same", 2},
		{"다시 내보낸 사진", "DSC1.JPG", shot("2024:05:01 10:00:00", 80), want.ID, "sameShot", 2},
		{"이름만 같은 사진", "DSC1.JPG", shot("2025:09:09 10:00:00", 64), want.ID, "different", 2},
		{"큰 파일은 앞부분만", "a.mp4", noExif, video.ID, "same", 1},
		{"크기만 같은 파일", "a.mp4", changed, video.ID, "unknown", 1},
		{"없는 이름", "new.jpg", photo, "", "", 0},
	} {
		if id, kind, count := compare(c.name, c.data); id != c.id || kind != c.kind || count != c.count {
			t.Errorf("%s: got %s %s %d, want %s %s %d", c.title, id, kind, count, c.id, c.kind, c.count)
		}
	}

	// 앞부분이 모자라거나 크기가 없으면 받지 않는다.
	for _, q := range []string{"name=a.mp4&size=99999", "name=a.mp4", "size=3"} {
		resp, err := http.Post(s.URL+"/api/media/compare?"+q, "application/octet-stream", strings.NewReader("abc"))
		if err != nil {
			t.Fatal(err)
		}
		mustStatus(t, resp, http.StatusBadRequest)
	}
}

func TestReplaceIdenticalKeepsOld(t *testing.T) {
	s := newTestServer(t, 10<<20)
	data := shot("2024:05:01 10:00:00", 64)
	old := s.uploadOne(t, "DSC1.JPG", data)
	s.label(t, old.ID)

	got := s.replace(t, old.ID, "DSC1.JPG", data)
	if got.Replace.Result != "identical" || got.Items[0].ID != old.ID || got.Items[0].Caption != "첫날" || len(got.Items[0].Tags) != 1 {
		t.Errorf("got %+v", got)
	}
	if ids := s.ids(t); len(ids) != 1 || !s.isPublic(t, old.ID) || s.originals(t) != 1 {
		t.Errorf("ids %v, files %d", ids, s.originals(t))
	}
}

func TestReplaceSameShotCarriesEverything(t *testing.T) {
	s := newTestServer(t, 10<<20)
	old := s.uploadOne(t, "DSC1.JPG", shot("2024:05:01 10:00:00", 64))
	s.label(t, old.ID)
	edit := decode[mediaJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/media/"+old.ID+"/edits",
		map[string]any{"rotate": 0, "adjust": map[string]float64{"brightness": 0.2}}), http.StatusCreated))
	published := decode[publicStatusJSON](t, do(t, "GET", s.URL+"/api/media/"+old.ID+"/public")).Item.PublishedAt

	// 색은 같고 크기만 다른 파일
	got := s.replace(t, old.ID, "DSC1.JPG", shot("2024:05:01 10:00:00", 128))
	m := got.Items[0]
	if got.Replace.Result != "replaced" || got.Replace.Unpublished || m.ID == old.ID {
		t.Fatalf("got %+v", got)
	}
	if l := s.labels(t, m.ID); l.Caption != "첫날" || len(l.People) != 1 || len(l.Tags) != 1 {
		t.Errorf("labels = %+v", l)
	}
	pub := decode[publicStatusJSON](t, do(t, "GET", s.URL+"/api/media/"+m.ID+"/public"))
	if !pub.Public || pub.Item.PublishedAt != published || pub.Item.Width != 128 {
		t.Errorf("public = %+v", pub)
	}
	src := decode[struct {
		SourceID string `json:"sourceId"`
	}](t, do(t, "GET", s.URL+"/api/media/"+edit.ID))
	if src.SourceID != m.ID {
		t.Errorf("edit source = %q, want %q", src.SourceID, m.ID)
	}
	if a := s.answers(t); len(a) != 1 || a[0] != m.ID {
		t.Errorf("answers = %v, want [%s]", a, m.ID)
	}
	mustStatus(t, do(t, "GET", s.URL+"/api/media/"+old.ID), http.StatusNotFound)
	if s.originals(t) != 2 {
		t.Errorf("files = %d, want 2", s.originals(t))
	}
	if _, err := os.Stat(filepath.Join(s.mediaDir, "derived", old.ID)); !os.IsNotExist(err) {
		t.Errorf("old previews remain: %v", err)
	}
}

// answers 는 자동 보정이 배우는 사진의 id 다.
func (s *testServer) answers(t *testing.T) []string {
	t.Helper()
	var got struct {
		Items []struct {
			MediaID string `json:"mediaId"`
		} `json:"items"`
	}
	if err := json.Unmarshal(readAll(t, mustStatus(t, do(t, "GET", s.URL+"/api/auto-adjust/answers"), http.StatusOK)), &got); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, it := range got.Items {
		ids = append(ids, it.MediaID)
	}
	return ids
}

func TestReplaceRecoloredForgetsAnswers(t *testing.T) {
	s := newTestServer(t, 10<<20)
	taken := exiftest.Photo{DateTimeOrig: "2024:05:01 10:00:00"}
	old := s.uploadOne(t, "a.jpg", exiftest.JPEG(taken, 64, 48))
	edit := decode[mediaJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/media/"+old.ID+"/edits",
		map[string]any{"rotate": 0, "adjust": map[string]float64{"brightness": 0.8}}), http.StatusCreated))
	if a := s.answers(t); len(a) != 1 {
		t.Fatalf("answers = %v", a)
	}
	// 밝게 고친 편집본을 내려받아 원본 자리에 올린 경우: 같은 때 찍었지만 색이 다르다.
	bright := readAll(t, do(t, "GET", s.URL+"/api/media/"+edit.ID+"/content"))
	got := s.replace(t, old.ID, "a.jpg", bright)
	if got.Replace.Result != "replaced" {
		t.Fatalf("got %+v", got.Replace)
	}
	if a := s.answers(t); len(a) != 0 {
		t.Errorf("answers = %v, want none", a)
	}
	src := decode[struct {
		SourceID string `json:"sourceId"`
	}](t, do(t, "GET", s.URL+"/api/media/"+edit.ID))
	if src.SourceID != got.Items[0].ID {
		t.Errorf("edit source = %q", src.SourceID)
	}
}

func TestReplaceUnsureKeepsLabelsButUnpublishes(t *testing.T) {
	s := newTestServer(t, 10<<20)
	old := s.uploadOne(t, "a.jpg", photoWithSecret(t, 64, 48, "one"))
	s.label(t, old.ID)
	got := s.replace(t, old.ID, "a.jpg", photoWithSecret(t, 64, 48, "two"))
	id := got.Items[0].ID
	if got.Replace.Result != "replaced" || !got.Replace.Unpublished || s.isPublic(t, id) {
		t.Errorf("got %+v", got.Replace)
	}
	if l := s.labels(t, id); l.Caption != "첫날" || len(l.Tags) != 1 {
		t.Errorf("labels = %+v", l)
	}
}

func TestReplaceDifferentPhoto(t *testing.T) {
	s := newTestServer(t, 10<<20)
	old := s.uploadOne(t, "DSC1.JPG", shot("2020:01:01 10:00:00", 64))
	s.label(t, old.ID)
	other := shot("2024:05:01 10:00:00", 64)

	// 다른 사진인 줄 모르고 고른 대치로는 지우지 않는다.
	got := s.replace(t, old.ID, "DSC1.JPG", other)
	if got.Replace.Result != "kept" || len(s.ids(t)) != 2 || !s.isPublic(t, old.ID) {
		t.Fatalf("got %+v, ids %v", got.Replace, s.ids(t))
	}
	mustStatus(t, do(t, "DELETE", s.URL+"/api/media/"+got.Items[0].ID), http.StatusNoContent)

	// 알고 골랐으면 지우되, 옛 사진의 태그나 공개는 새 사진에 붙이지 않는다.
	got = s.replace(t, old.ID+"&different=1", "DSC1.JPG", other)
	id := got.Items[0].ID
	if got.Replace.Result != "replaced" || !got.Replace.Unpublished || s.isPublic(t, id) {
		t.Errorf("got %+v", got.Replace)
	}
	if l := s.labels(t, id); l.Caption != "" || len(l.Tags) != 0 || len(l.People) != 0 {
		t.Errorf("labels = %+v", l)
	}
	if ids := s.ids(t); len(ids) != 1 || ids[0] != id {
		t.Errorf("ids = %v", ids)
	}
}

func TestReplaceEdges(t *testing.T) {
	s := newTestServer(t, 1<<20)
	old := s.uploadOne(t, "a.jpg", shot("2024:05:01 10:00:00", 64))

	// 파일 두 개로는 대치할 수 없고, 실패하면 아무것도 바뀌지 않는다.
	body, ct := multipartBody(t, "files", file{"a.jpg", []byte("1")}, file{"b.jpg", []byte("2")})
	resp, err := http.Post(s.URL+"/api/media?replace="+old.ID, ct, body)
	if err != nil {
		t.Fatal(err)
	}
	if e := decode[errJSON](t, mustStatus(t, resp, http.StatusBadRequest)); e.Error.Code != "replace_one" {
		t.Errorf("code = %s", e.Error.Code)
	}
	body, ct = multipartBody(t, "files", file{"a.jpg", make([]byte, 2<<20)})
	resp, err = http.Post(s.URL+"/api/media?replace="+old.ID, ct, body)
	if err != nil {
		t.Fatal(err)
	}
	mustStatus(t, resp, http.StatusRequestEntityTooLarge)
	if ids := s.ids(t); len(ids) != 1 || ids[0] != old.ID {
		t.Errorf("ids = %v", ids)
	}

	// 대치할 사진이 그 사이 지워졌으면 그냥 올린다.
	mustStatus(t, do(t, "DELETE", s.URL+"/api/media/"+old.ID), http.StatusNoContent)
	if got := s.replace(t, old.ID, "a.jpg", shot("2024:05:01 10:00:00", 64)); got.Replace.Result != "replaced" || len(s.ids(t)) != 1 {
		t.Errorf("got %+v", got)
	}
}

// 두 번 올린 사진의 한쪽을 다른 사진으로 대치하면, 편집본과 보정값은 남은 한쪽으로 간다.
func TestReplaceDifferentMovesEditsToTwin(t *testing.T) {
	s := newTestServer(t, 10<<20)
	data := shot("2020:01:01 10:00:00", 64)
	old := s.uploadOne(t, "DSC1.JPG", data)
	twin := s.uploadOne(t, "DSC1.JPG", data)
	mustStatus(t, sendJSON(t, "POST", s.URL+"/api/media/"+old.ID+"/edits",
		map[string]any{"rotate": 0, "adjust": map[string]float64{"brightness": 0.2}}), http.StatusCreated)

	s.replace(t, old.ID+"&different=1", "DSC1.JPG", shot("2024:05:01 10:00:00", 64))
	if a := s.answers(t); len(a) != 1 || a[0] != twin.ID {
		t.Errorf("answers = %v, want [%s]", a, twin.ID)
	}
}

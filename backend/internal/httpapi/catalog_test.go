package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
)

type personJSON struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Instagram  string `json:"instagram"`
	X          string `json:"x"`
	Note       string `json:"note"`
	MediaCount int    `json:"mediaCount"`
}

type tagJSON struct {
	ID         string   `json:"id"`
	Kind       string   `json:"kind"`
	Name       string   `json:"name"`
	ParentID   string   `json:"parentId"`
	ParentName string   `json:"parentName"`
	Source     string   `json:"source"`
	Confidence *float64 `json:"confidence"`
	Analyzer   string   `json:"analyzer"`
	MediaCount int      `json:"mediaCount"`
}

type labeledMediaJSON struct {
	ID      string       `json:"id"`
	Caption string       `json:"caption"`
	People  []personJSON `json:"people"`
	Tags    []tagJSON    `json:"tags"`
}

func sendJSON(t *testing.T, method, url string, body any) *http.Response {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(method, url, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func mustStatus(t *testing.T, resp *http.Response, want int) *http.Response {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d: %s", resp.Request.Method, resp.Request.URL.Path, resp.StatusCode, want, readAll(t, resp))
	}
	return resp
}

func idsOf[T any](items []T, id func(T) string) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, id(it))
	}
	slices.Sort(out)
	return out
}

func TestPeopleAndTagsAPI(t *testing.T) {
	s := newTestServer(t, 10<<20)

	haru := decode[personJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/people",
		map[string]string{"name": "하루", "instagram": "https://instagram.com/haru.cos/", "x": "@haru_cos"}), http.StatusCreated))
	if haru.Instagram != "haru.cos" || haru.X != "haru_cos" {
		t.Errorf("person = %+v", haru)
	}
	if e := decode[errJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/people", map[string]string{"name": "하루"}), http.StatusConflict)); e.Error.Code != "duplicate" {
		t.Errorf("duplicate code = %q", e.Error.Code)
	}
	if e := decode[errJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/people", map[string]string{"name": "x", "instagram": "https://example.com/a"}), http.StatusBadRequest)); e.Error.Code != "invalid_instagram" {
		t.Errorf("bad instagram code = %q", e.Error.Code)
	}
	mustStatus(t, sendJSON(t, "POST", s.URL+"/api/people", map[string]any{"name": "x", "unknown": 1}), http.StatusBadRequest).Body.Close()

	upd := decode[personJSON](t, mustStatus(t, sendJSON(t, "PUT", s.URL+"/api/people/"+haru.ID,
		map[string]string{"name": "하루", "instagram": "haru.cos", "note": "주로 블루 아카이브"}), http.StatusOK))
	if upd.Note != "주로 블루 아카이브" || upd.X != "" {
		t.Errorf("updated = %+v", upd)
	}
	mustStatus(t, do(t, "GET", s.URL+"/api/people/nope"), http.StatusNotFound).Body.Close()
	mustStatus(t, do(t, "GET", s.URL+"/api/people?sort=age"), http.StatusBadRequest).Body.Close()

	work := decode[tagJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "work", "name": "블루 아카이브"}), http.StatusCreated))
	mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "work", "name": "블루 아카이브"}), http.StatusOK).Body.Close()
	ch := decode[tagJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "character", "name": "호시노", "parentId": work.ID}), http.StatusCreated))
	if ch.ParentID != work.ID {
		t.Errorf("character = %+v", ch)
	}
	mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "event", "name": "e", "parentId": work.ID}), http.StatusBadRequest).Body.Close()
	mustStatus(t, do(t, "GET", s.URL+"/api/tags?kind=nope"), http.StatusBadRequest).Body.Close()

	list := decode[struct{ Items []tagJSON }](t, mustStatus(t, do(t, "GET", s.URL+"/api/tags?kind=character"), http.StatusOK))
	if len(list.Items) != 1 || list.Items[0].ID != ch.ID {
		t.Errorf("characters = %+v", list.Items)
	}

	mustStatus(t, do(t, "DELETE", s.URL+"/api/tags/"+ch.ID), http.StatusNoContent).Body.Close()
	mustStatus(t, do(t, "DELETE", s.URL+"/api/tags/"+ch.ID), http.StatusNotFound).Body.Close()
	mustStatus(t, do(t, "DELETE", s.URL+"/api/people/"+haru.ID), http.StatusNoContent).Body.Close()
}

func TestMediaLabelsFilterAndRandom(t *testing.T) {
	s := newTestServer(t, 10<<20)
	a := s.uploadOne(t, "a.png", pngHeader)
	b := s.uploadOne(t, "b.png", pngHeader)
	c := s.uploadOne(t, "c.png", pngHeader)

	haru := decode[personJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/people", map[string]string{"name": "하루", "instagram": "haru.cos"}), http.StatusCreated))
	aki := decode[personJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/people", map[string]string{"name": "Aki"}), http.StatusCreated))
	work := decode[tagJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "work", "name": "블루 아카이브"}), http.StatusCreated))
	ch := decode[tagJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "character", "name": "호시노", "parentId": work.ID}), http.StatusCreated))
	event := decode[tagJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "event", "name": "코믹월드"}), http.StatusCreated))

	// a: 하루 + 캐릭터, b: 하루·Aki + 작품 + 행사, c: 라벨 없음
	got := decode[labeledMediaJSON](t, mustStatus(t, sendJSON(t, "PUT", s.URL+"/api/media/"+a.ID+"/labels",
		map[string]any{"caption": "코믹월드 2일차", "people": []string{haru.ID}, "tags": []string{ch.ID}}), http.StatusOK))
	if got.Caption != "코믹월드 2일차" || len(got.People) != 1 || got.People[0].Instagram != "haru.cos" ||
		len(got.Tags) != 1 || got.Tags[0].ParentName != "블루 아카이브" || got.Tags[0].Source != "manual" {
		t.Errorf("labels response = %+v", got)
	}
	mustStatus(t, sendJSON(t, "PUT", s.URL+"/api/media/"+b.ID+"/labels",
		map[string]any{"people": []string{aki.ID, haru.ID}, "tags": []string{work.ID, event.ID}}), http.StatusOK).Body.Close()
	mustStatus(t, sendJSON(t, "PUT", s.URL+"/api/media/nope/labels", map[string]any{}), http.StatusNotFound).Body.Close()
	mustStatus(t, sendJSON(t, "PUT", s.URL+"/api/media/"+c.ID+"/labels", map[string]any{"tags": []string{"nope"}}), http.StatusBadRequest).Body.Close()

	// 상세에도 라벨이 실린다, 라벨 없는 것은 빈 목록
	got = decode[labeledMediaJSON](t, mustStatus(t, do(t, "GET", s.URL+"/api/media/"+b.ID), http.StatusOK))
	if len(got.People) != 2 || got.People[0].Name != "Aki" || len(got.Tags) != 2 {
		t.Errorf("detail = %+v", got)
	}
	raw := string(readAll(t, mustStatus(t, do(t, "GET", s.URL+"/api/media/"+c.ID), http.StatusOK)))
	if !bytes.Contains([]byte(raw), []byte(`"people":[]`)) || !bytes.Contains([]byte(raw), []byte(`"tags":[]`)) {
		t.Errorf("unlabeled detail = %s", raw)
	}

	listIDs := func(query string) []string {
		l := decode[struct{ Items []labeledMediaJSON }](t, mustStatus(t, do(t, "GET", s.URL+"/api/media?"+query), http.StatusOK))
		return idsOf(l.Items, func(m labeledMediaJSON) string { return m.ID })
	}
	sorted := func(v ...string) []string { slices.Sort(v); return v }
	cases := map[string][]string{
		"person=" + haru.ID:                     sorted(a.ID, b.ID),
		"person=" + aki.ID:                      {b.ID},
		"tag=" + ch.ID:                          {a.ID},
		"tag=" + work.ID:                        sorted(a.ID, b.ID), // 작품은 그 캐릭터도 포함
		"tag=" + event.ID + "&sort=taken":       {b.ID},
		"tag=" + ch.ID + "&person=" + aki.ID:    {},
		"person=" + haru.ID + "&tag=" + work.ID: sorted(a.ID, b.ID),
	}
	for q, want := range cases {
		if got := listIDs(q); !slices.Equal(got, want) {
			t.Errorf("GET /api/media?%s = %v, want %v", q, got, want)
		}
	}

	// 모델 목록의 사진 수
	people := decode[struct{ Items []personJSON }](t, mustStatus(t, do(t, "GET", s.URL+"/api/people?sort=count"), http.StatusOK))
	if len(people.Items) != 2 || people.Items[0].ID != haru.ID || people.Items[0].MediaCount != 2 {
		t.Errorf("people by count = %+v", people.Items)
	}

	// 랜덤 추천도 태그·모델 범위 안에서만
	for range 5 {
		r := decode[struct {
			Item labeledMediaJSON `json:"item"`
		}](t, mustStatus(t, do(t, "GET", s.URL+"/api/recommendations/random?device=t1&tag="+ch.ID), http.StatusOK))
		if r.Item.ID != a.ID || r.Item.Caption != "코믹월드 2일차" || len(r.Item.Tags) != 1 {
			t.Fatalf("random in character = %+v", r.Item)
		}
		r = decode[struct {
			Item labeledMediaJSON `json:"item"`
		}](t, mustStatus(t, do(t, "GET", s.URL+"/api/recommendations/random?device=t2&person="+aki.ID), http.StatusOK))
		if r.Item.ID != b.ID {
			t.Fatalf("random for aki = %s", r.Item.ID)
		}
	}
	mustStatus(t, do(t, "GET", s.URL+"/api/recommendations/random?tag="+event.ID+"&person="+haru.ID+"&type=video"), http.StatusNotFound).Body.Close()
}

func TestPublicGalleryShowsCredits(t *testing.T) {
	s := newTestServer(t, 10<<20)
	photo := s.uploadOne(t, "DSC0001.JPG", photoWithSecret(t, 120, 80, "secret"))
	haru := decode[personJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/people",
		map[string]string{"name": "하루", "instagram": "haru.cos", "note": "비공개 메모"}), http.StatusCreated))
	ev := decode[tagJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "event", "name": "코믹월드"}), http.StatusCreated))
	cat := decode[tagJSON](t, mustStatus(t, sendJSON(t, "POST", s.URL+"/api/tags", map[string]string{"kind": "category", "name": "portrait"}), http.StatusCreated))
	mustStatus(t, sendJSON(t, "PUT", s.URL+"/api/media/"+photo.ID+"/labels",
		map[string]any{"caption": "야외 촬영", "people": []string{haru.ID}, "tags": []string{ev.ID, cat.ID}}), http.StatusOK).Body.Close()
	mustStatus(t, do(t, "PUT", s.URL+"/api/media/"+photo.ID+"/public"), http.StatusOK).Body.Close()

	type pubItem struct {
		ID      string       `json:"id"`
		Caption string       `json:"caption"`
		People  []personJSON `json:"people"`
		Tags    []tagJSON    `json:"tags"`
	}
	check := func(it pubItem) {
		t.Helper()
		if it.Caption != "야외 촬영" || len(it.People) != 1 || it.People[0].Instagram != "haru.cos" {
			t.Errorf("public item = %+v", it)
		}
		if len(it.Tags) != 1 || it.Tags[0].ID != ev.ID {
			t.Errorf("public tags = %+v (category tags must be hidden)", it.Tags)
		}
	}
	list := decode[struct{ Items []pubItem }](t, mustStatus(t, do(t, "GET", s.public.URL+"/api/gallery"), http.StatusOK))
	if len(list.Items) != 1 {
		t.Fatalf("gallery = %+v", list.Items)
	}
	check(list.Items[0])
	body := readAll(t, mustStatus(t, do(t, "GET", s.public.URL+"/api/gallery/"+photo.ID), http.StatusOK))
	var one pubItem
	if err := json.Unmarshal(body, &one); err != nil {
		t.Fatal(err)
	}
	check(one)
	if bytes.Contains(body, []byte("비공개 메모")) || bytes.Contains(body, []byte("source\":\"auto")) {
		t.Errorf("public item leaks private fields: %s", body)
	}
	// 공개 서버에는 모델·태그 관리 API 가 없다
	mustStatus(t, do(t, "GET", s.public.URL+"/api/people"), http.StatusNotFound).Body.Close()
}

package httpapi_test

import (
	"bytes"
	"crypto/sha256"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"strings"
	"testing"
)

type editedJSON struct {
	mediaJSON
	SourceID string `json:"sourceId"`
}

// testJPEG 는 가로 60 x 세로 40, 왼쪽은 어둡고 오른쪽은 밝은 JPEG 이다.
func testJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 60, 40))
	for y := range 40 {
		for x := range 60 {
			v := uint8(60 + x*2)
			img.SetNRGBA(x, y, color.NRGBA{v, v, uint8(min(255, int(v)+30)), 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func postJSON(t *testing.T, url, body string) *http.Response {
	t.Helper()
	resp, err := http.Post(url, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func sha(t *testing.T, url string) [32]byte {
	t.Helper()
	resp := get(t, url)
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return sha256.Sum256(b)
}

func TestAutoAdjustAndCreateEdit(t *testing.T) {
	s := newTestServer(t, 10<<20)
	up := decode[struct{ Items []mediaJSON }](t, s.upload(t, file{"DSC01234.JPG", testJPEG(t)}))
	src := up.Items[0]
	before := sha(t, s.URL+"/api/media/"+src.ID+"/content")

	// 자동 보정 값
	resp := get(t, s.URL+"/api/media/"+src.ID+"/auto-adjust")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("auto-adjust status = %d", resp.StatusCode)
	}
	auto := decode[struct {
		Adjust map[string]float64 `json:"adjust"`
		Method string             `json:"method"`
	}](t, resp)
	if auto.Method != "auto-levels-v1" || len(auto.Adjust) != 4 {
		t.Fatalf("auto = %+v", auto)
	}
	if auto.Adjust["warmth"] <= 0 { // 푸른 기가 있는 사진
		t.Errorf("warmth = %v", auto.Adjust["warmth"])
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" { // 학습하면 추천이 바뀐다
		t.Errorf("Cache-Control = %q", cc)
	}

	// 편집본 저장: 90° 회전 + 왼쪽 절반 자르기 + 밝기
	resp = postJSON(t, s.URL+"/api/media/"+src.ID+"/edits",
		`{"rotate":90,"flipH":false,"crop":{"x":0,"y":0,"width":0.5,"height":1},"adjust":{"brightness":0.2,"contrast":0,"saturation":0,"warmth":0}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("edit status = %d", resp.StatusCode)
	}
	ed := decode[editedJSON](t, resp)
	if ed.SourceID != src.ID || ed.ID == src.ID || ed.Name != "DSC01234 편집본.jpg" ||
		ed.MimeType != "image/jpeg" || ed.Type != "image" {
		t.Fatalf("edited = %+v", ed)
	}

	// 편집본 내용: 회전 후 40 x 60 의 왼쪽 절반 → 20 x 60
	resp = get(t, s.URL+"/api/media/"+ed.ID+"/content")
	img, err := jpeg.Decode(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 20 || b.Dy() != 60 {
		t.Fatalf("edited size = %v", b)
	}

	// 원본은 그대로, 단건 조회에도 sourceId 가 나온다. 원본에는 sourceId 가 없다.
	if sha(t, s.URL+"/api/media/"+src.ID+"/content") != before {
		t.Fatal("original changed")
	}
	if got := decode[editedJSON](t, get(t, s.URL+"/api/media/"+ed.ID)); got.SourceID != src.ID {
		t.Errorf("get edited = %+v", got)
	}
	if got := decode[editedJSON](t, get(t, s.URL+"/api/media/"+src.ID)); got.SourceID != "" {
		t.Errorf("get source = %+v", got)
	}

	// 편집본을 다시 편집해도 이름이 "편집본 편집본"이 되지 않는다.
	resp = postJSON(t, s.URL+"/api/media/"+ed.ID+"/edits", `{"rotate":180}`)
	ed2 := decode[editedJSON](t, resp)
	if ed2.Name != "DSC01234 편집본.jpg" || ed2.SourceID != ed.ID {
		t.Errorf("edit of edit = %+v", ed2)
	}

	// 전문 보정(grade)만 있어도 편집본이 되고, 노출을 올린 만큼 밝아진다.
	resp = postJSON(t, s.URL+"/api/media/"+src.ID+"/edits",
		`{"grade":{"exposure":0.5,"mixer":{"orange":{"luminance":0.2}},"curves":{"rgb":[{"x":0,"y":0},{"x":1,"y":0.9}]}}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("grade status = %d", resp.StatusCode)
	}
	graded := decode[editedJSON](t, resp)
	resp = get(t, s.URL+"/api/media/"+graded.ID+"/content")
	img, err = jpeg.Decode(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := img.At(5, 20).RGBA(); r>>8 < 85 { // 원본은 70
		t.Errorf("graded red = %d", r>>8)
	}

	// EXIF 프레임만 둘러도 편집본이 된다 (60x40 → 여백 2, 아래 띠 4)
	resp = postJSON(t, s.URL+"/api/media/"+src.ID+"/edits",
		`{"frame":{"style":"classic","background":"white","camera":"Sony ILCE-7M4","lens":"","settings":"35mm  f/2.8  1/250s  ISO 200"}}`)
	framed := decode[editedJSON](t, resp)
	resp = get(t, s.URL+"/api/media/"+framed.ID+"/content")
	img, err = jpeg.Decode(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 64 || b.Dy() != 46 {
		t.Fatalf("framed size = %v", b)
	}

	// 새 옵션: 위쪽 띠, 테두리 0 → 60x(40+4)
	resp = postJSON(t, s.URL+"/api/media/"+src.ID+"/edits",
		`{"frame":{"background":"black","position":"top","align":"left","padding":0,"camera":"Sony ILCE-7M4","lens":"","settings":"35mm"}}`)
	framed = decode[editedJSON](t, resp)
	resp = get(t, s.URL+"/api/media/"+framed.ID+"/content")
	img, err = jpeg.Decode(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 60 || b.Dy() != 44 {
		t.Fatalf("top band size = %v", b)
	}

	// 원본을 지우면 편집본은 남고 연결만 끊긴다.
	req, _ := http.NewRequest("DELETE", s.URL+"/api/media/"+src.ID, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if got := decode[editedJSON](t, get(t, s.URL+"/api/media/"+ed.ID)); got.ID != ed.ID || got.SourceID != "" {
		t.Errorf("after source delete = %+v", got)
	}
}

func TestEditErrors(t *testing.T) {
	s := newTestServer(t, 10<<20)
	up := decode[struct{ Items []mediaJSON }](t, s.upload(t,
		file{"photo.jpg", testJPEG(t)},
		file{"clip.mp4", []byte("not really a video")},
		file{"broken.png", pngHeader},
	))
	photo, clip, broken := up.Items[0], up.Items[1], up.Items[2]

	cases := []struct {
		name, url, body string
		status          int
		code            string
	}{
		{"not json", "/api/media/" + photo.ID + "/edits", `{`, 400, "invalid_edit"},
		{"unknown field", "/api/media/" + photo.ID + "/edits", `{"rotate":90,"blur":3}`, 400, "invalid_edit"},
		{"bad rotate", "/api/media/" + photo.ID + "/edits", `{"rotate":45}`, 400, "invalid_edit"},
		{"bad grade", "/api/media/" + photo.ID + "/edits", `{"grade":{"exposure":2}}`, 400, "invalid_edit"},
		{"bad mixer color", "/api/media/" + photo.ID + "/edits", `{"grade":{"mixer":{"teal":{"hue":1}}}}`, 400, "invalid_edit"},
		{"empty grade", "/api/media/" + photo.ID + "/edits", `{"grade":{}}`, 400, "no_changes"},
		{"bad crop", "/api/media/" + photo.ID + "/edits", `{"crop":{"x":0.8,"y":0,"width":0.5,"height":1}}`, 400, "invalid_edit"},
		{"bad frame", "/api/media/" + photo.ID + "/edits", `{"frame":{"style":"polaroid","background":"white"}}`, 400, "invalid_edit"},
		{"empty frame", "/api/media/" + photo.ID + "/edits", `{"frame":{"background":"none","position":"none","camera":"","lens":"","settings":""}}`, 400, "invalid_edit"},
		{"no changes", "/api/media/" + photo.ID + "/edits", `{"rotate":0,"adjust":{}}`, 400, "no_changes"},
		{"video", "/api/media/" + clip.ID + "/edits", `{"rotate":90}`, 415, "unsupported_image"},
		{"broken image", "/api/media/" + broken.ID + "/edits", `{"rotate":90}`, 415, "unsupported_image"},
		{"missing", "/api/media/nope/edits", `{"rotate":90}`, 404, "not_found"},
	}
	for _, c := range cases {
		resp := postJSON(t, s.URL+c.url, c.body)
		e := decode[errJSON](t, resp)
		if resp.StatusCode != c.status || e.Error.Code != c.code {
			t.Errorf("%s: %d %q, want %d %q", c.name, resp.StatusCode, e.Error.Code, c.status, c.code)
		}
	}

	resp := get(t, s.URL+"/api/media/"+clip.ID+"/auto-adjust")
	if e := decode[errJSON](t, resp); resp.StatusCode != 415 || e.Error.Code != "unsupported_image" {
		t.Errorf("auto-adjust video: %d %+v", resp.StatusCode, e)
	}

	// 실패한 요청은 아무것도 만들지 않는다.
	list := decode[listJSON](t, get(t, s.URL+"/api/media"))
	if len(list.Items) != 3 {
		t.Errorf("items = %d, want 3", len(list.Items))
	}
}

// 학습기를 켜지 않은 기본 설정: 상태는 보이고, 학습 요청은 어떻게 켜는지 알려 준다.
func TestAutoAdjustStatusBuiltin(t *testing.T) {
	s := newTestServer(t, 10<<20)
	type statusJSON struct {
		Mode      string `json:"mode"`
		Method    string `json:"method"`
		Samples   int    `json:"samples"`
		Available int    `json:"available"`
	}
	st := decode[statusJSON](t, get(t, s.URL+"/api/auto-adjust/status"))
	if st != (statusJSON{Mode: "builtin", Method: "auto-levels-v1"}) {
		t.Fatalf("status = %+v", st)
	}

	up := decode[struct{ Items []mediaJSON }](t, s.upload(t, file{"a.jpg", testJPEG(t)}))
	src := up.Items[0]
	// 색을 바꾼 편집만 학습 재료로 센다 (자르기만 한 편집은 빼고, 같은 원본은 한 번만).
	for _, body := range []string{
		`{"rotate":90,"adjust":{"brightness":0,"contrast":0,"saturation":0,"warmth":0}}`,
		`{"rotate":0,"adjust":{"brightness":0.2,"contrast":0,"saturation":0,"warmth":0}}`,
		`{"rotate":0,"adjust":{"brightness":0.3,"contrast":0,"saturation":0,"warmth":0}}`,
	} {
		if resp := postJSON(t, s.URL+"/api/media/"+src.ID+"/edits", body); resp.StatusCode != http.StatusCreated {
			t.Fatalf("edit %s: %d", body, resp.StatusCode)
		}
	}
	st = decode[statusJSON](t, get(t, s.URL+"/api/auto-adjust/status"))
	if st.Available != 1 || st.Samples != 0 {
		t.Fatalf("status after edits = %+v", st)
	}

	resp := postJSON(t, s.URL+"/api/auto-adjust/train", "")
	if e := decode[errJSON](t, resp); resp.StatusCode != http.StatusConflict || e.Error.Code != "autoadjust_builtin" {
		t.Fatalf("train builtin: %d %+v", resp.StatusCode, e)
	}
	resp = postJSON(t, s.URL+"/api/auto-adjust/bootstrap", `{"count":10}`)
	if e := decode[errJSON](t, resp); resp.StatusCode != http.StatusConflict || e.Error.Code != "autoadjust_builtin" {
		t.Fatalf("bootstrap builtin: %d %+v", resp.StatusCode, e)
	}
	resp = postJSON(t, s.URL+"/api/auto-adjust/bootstrap", `{"cnt":1}`)
	if e := decode[errJSON](t, resp); resp.StatusCode != http.StatusBadRequest || e.Error.Code != "invalid_request" {
		t.Fatalf("bootstrap bad body: %d %+v", resp.StatusCode, e)
	}
	resp = postJSON(t, s.URL+"/api/auto-adjust/answers", `{"items":[{"name":"a.jpg","adjust":{"brightness":0.1}}]}`)
	if e := decode[errJSON](t, resp); resp.StatusCode != http.StatusConflict || e.Error.Code != "autoadjust_builtin" {
		t.Fatalf("import builtin: %d %+v", resp.StatusCode, e)
	}
	for _, body := range []string{`not json`, `{"photos":[]}`} {
		resp = postJSON(t, s.URL+"/api/auto-adjust/answers", body)
		if e := decode[errJSON](t, resp); resp.StatusCode != http.StatusBadRequest || e.Error.Code != "invalid_answers" {
			t.Fatalf("import %s: %d %+v", body, resp.StatusCode, e)
		}
	}
	// 학습기가 꺼져 있어도 저장한 편집의 보정값은 내보낼 수 있다.
	type answers struct {
		Items []struct {
			MediaID, Name, SHA256, Origin string
			Adjust                        struct{ Brightness float64 }
		}
	}
	if out := decode[answers](t, get(t, s.URL+"/api/auto-adjust/answers")); len(out.Items) != 1 || out.Items[0].MediaID != src.ID ||
		out.Items[0].Name != "a.jpg" || len(out.Items[0].SHA256) != 64 || out.Items[0].Origin != "me" || out.Items[0].Adjust.Brightness != 0.3 {
		t.Fatalf("export = %+v", out)
	}
	seeds := decode[struct{ Items []any }](t, get(t, s.URL+"/api/auto-adjust/seeds"))
	if seeds.Items == nil || len(seeds.Items) != 0 {
		t.Fatalf("seeds = %+v", seeds)
	}
	req, _ := http.NewRequest(http.MethodDelete, s.URL+"/api/auto-adjust/seeds/nope", nil)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete seed: %v %v", resp, err)
	}
}

func TestRetouchEdit(t *testing.T) {
	s := newTestServer(t, 10<<20)
	src := decode[struct{ Items []mediaJSON }](t, s.upload(t, file{"face.jpg", testJPEG(t)})).Items[0]
	stroke := `{"tool":"heal","points":[[0.5,0.5]],"radius":0.05,"strength":1,"offset":[0.2,0]}`
	edit := func(retouch string) *http.Response {
		return postJSON(t, s.URL+"/api/media/"+src.ID+"/edits", `{"rotate":0,"flipH":false,"adjust":{},"retouch":[`+retouch+`]}`)
	}
	// 획이 많아 본문이 커도(예전 한도 16KB) 저장된다.
	for name, body := range map[string]string{"one": stroke, "many": strings.Repeat(stroke+",", 299) + stroke} {
		resp := edit(body)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("%s: status = %d", name, resp.StatusCode)
		}
		if ed := decode[editedJSON](t, resp); ed.SourceID != src.ID {
			t.Errorf("%s: %+v", name, ed)
		}
	}
	resp := edit(`{"tool":"paint","points":[[0.5,0.5]],"radius":0.05,"strength":1}`)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("bad tool status = %d", resp.StatusCode)
	}
}

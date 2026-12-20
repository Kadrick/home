package httpapi_test

import (
	"net/http"
	"testing"
)

// 형식 변환·크기로 자르기: 바뀐 게 형식뿐이어도 새 파일을 만들고, 크기는 실제 픽셀로 나온다.
func TestCreateEditConvertAndResize(t *testing.T) {
	s := newTestServer(t, 10<<20)
	up := decode[struct{ Items []mediaJSON }](t, s.upload(t, file{"DSC01234.JPG", testJPEG(t)}))
	src := up.Items[0]

	type sized struct {
		editedJSON
		Width  *int `json:"width"`
		Height *int `json:"height"`
	}
	got := decode[sized](t, get(t, s.URL+"/api/media/"+src.ID))
	if got.Width == nil || *got.Width != 60 || *got.Height != 40 {
		t.Fatalf("source size = %v x %v", got.Width, got.Height)
	}

	// WebP 로 변환만
	resp := postJSON(t, s.URL+"/api/media/"+src.ID+"/edits", `{"output":{"format":"webp","quality":80}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("convert status = %d", resp.StatusCode)
	}
	conv := decode[sized](t, resp)
	if conv.Name != "DSC01234 편집본.webp" || conv.MimeType != "image/webp" || conv.Type != "image" {
		t.Fatalf("converted = %+v", conv)
	}

	// 가운데 정사각형을 잘라 20 x 20 으로
	resp = postJSON(t, s.URL+"/api/media/"+src.ID+"/edits",
		`{"crop":{"x":0.1666667,"y":0,"width":0.6666667,"height":1},"resize":{"width":20,"height":20}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("resize status = %d", resp.StatusCode)
	}
	small := decode[sized](t, resp)
	if small.Width == nil || *small.Width != 20 || *small.Height != 20 {
		t.Fatalf("resized size = %v x %v", small.Width, small.Height)
	}

	// 잘못된 값
	for _, body := range []string{
		`{"output":{"format":"bmp"}}`,
		`{"resize":{"width":0,"height":10}}`,
	} {
		resp := postJSON(t, s.URL+"/api/media/"+src.ID+"/edits", body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s → %d", body, resp.StatusCode)
		}
	}
}

package httpapi_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/cutout"
)

// testCutout 은 다음에 만드는 테스트 서버가 쓸 인물 분리 프로그램이다 (nil 이면 꺼짐).
var testCutout *cutout.Service

func leftHalfMask(t *testing.T, erase bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 60, 40))
	for y := range 40 {
		for x := range 60 {
			c := color.NRGBA{A: 255}
			if x < 30 {
				c.R = 255
			} else if erase && x > 50 {
				c.G = 255
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestSubjectMaskOff(t *testing.T) {
	s := newTestServer(t, 10<<20)
	id := decode[struct{ Items []mediaJSON }](t, s.upload(t, file{"a.jpg", testJPEG(t)})).Items[0].ID
	resp := get(t, s.URL+"/api/media/"+id+"/subject.png")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(string(body), "cutout_off") {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if resp := get(t, s.public.URL+"/api/media/"+id+"/subject.png"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("공개 서버에서는 보이면 안 된다: %d", resp.StatusCode)
	}
}

func TestSubjectMask(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 이 없다")
	}
	mask := leftHalfMask(t, false)
	script := filepath.Join(t.TempDir(), "fake.py")
	os.WriteFile(script, []byte(`import json, os, sys
for line in sys.stdin:
    r = json.loads(line)
    assert os.path.exists(r["image"])
    print(json.dumps({"id": r["id"], "mask": "`+base64.StdEncoding.EncodeToString(mask)+`"}), flush=True)
`), 0o644)
	c, err := cutout.New(`"`+filepath.ToSlash(py)+`" "`+filepath.ToSlash(script)+`"`, "auto", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	testCutout = c
	defer func() { testCutout = nil; c.Close() }()

	s := newTestServer(t, 10<<20)
	id := decode[struct{ Items []mediaJSON }](t, s.upload(t, file{"a.jpg", testJPEG(t)})).Items[0].ID
	resp := get(t, s.URL+"/api/media/"+id+"/subject.png")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, mask) {
		t.Fatalf("%d %s (%d bytes)", resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
	}
}

func TestCreateEditWithBackground(t *testing.T) {
	s := newTestServer(t, 10<<20)
	id := decode[struct{ Items []mediaJSON }](t, s.upload(t, file{"a.jpg", testJPEG(t)})).Items[0].ID
	post := func(mask []byte, blur, brightness float64) *http.Response {
		body, _ := json.Marshal(map[string]any{"background": map[string]any{"mask": mask, "blur": blur, "mute": 0.2, "brightness": brightness}})
		return postJSON(t, s.URL+"/api/media/"+id+"/edits", string(body))
	}
	resp := post(leftHalfMask(t, true), 0.5, -1)
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	edited := decode[editedJSON](t, resp)
	img, _, err := image.Decode(get(t, s.URL+"/api/media/"+edited.ID+"/content").Body)
	if err != nil {
		t.Fatal(err)
	}
	level := func(x int) uint8 { return color.GrayModel.Convert(img.At(x, 20)).(color.Gray).Y }
	if level(10) < 60 || level(55) > 60 {
		t.Errorf("인물 %d, 배경 %d: 배경만 어두워져야 한다", level(10), level(55))
	}
	if resp := post([]byte("no"), 0.5, 0); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("잘못된 마스크 = %d", resp.StatusCode)
	}
}

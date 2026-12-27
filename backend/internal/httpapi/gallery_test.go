package httpapi_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/exifmeta/exiftest"
)

// photoWithSecret 은 EXIF(방향 6 = 세로 사진, 설명란에 secret)가 들어간 w×h JPEG 이다.
func photoWithSecret(t *testing.T, w, h int, secret string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 128, 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	tiff := le.AppendUint32([]byte("II*\x00"), 8)
	tiff = le.AppendUint16(tiff, 2)
	tiff = le.AppendUint16(tiff, 0x0112)
	tiff = le.AppendUint16(tiff, 3)
	tiff = le.AppendUint32(tiff, 1)
	tiff = le.AppendUint32(tiff, 6)
	tiff = le.AppendUint16(tiff, 0x010E)
	tiff = le.AppendUint16(tiff, 2)
	tiff = le.AppendUint32(tiff, uint32(len(secret)+1))
	tiff = le.AppendUint32(tiff, 8+2+24+4)
	tiff = le.AppendUint32(tiff, 0)
	tiff = append(append(tiff, secret...), 0)
	body := append([]byte("Exif\x00\x00"), tiff...)
	seg := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(body)+2))
	seg = append(seg, body...)
	jpg := buf.Bytes()
	return append(append(append([]byte{}, jpg[:2]...), seg...), jpg[2:]...)
}

type galleryItemJSON struct {
	ID          string `json:"id"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	PublishedAt string `json:"publishedAt"`
	ThumbURL    string `json:"thumbUrl"`
	ImageURL    string `json:"imageUrl"`
}

type galleryListJSON struct {
	Items      []galleryItemJSON `json:"items"`
	NextCursor *string           `json:"nextCursor"`
}

type publicStatusJSON struct {
	Public bool             `json:"public"`
	Item   *galleryItemJSON `json:"item"`
}

func do(t *testing.T, method, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func readAll(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (s *testServer) uploadOne(t *testing.T, name string, data []byte) mediaJSON {
	t.Helper()
	resp := s.upload(t, file{name, data})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload %s: status %d", name, resp.StatusCode)
	}
	return decode[struct{ Items []mediaJSON }](t, resp).Items[0]
}

func TestPublishFlow(t *testing.T) {
	s := newTestServer(t, 10<<20)
	const secret = "GPS 37.5665N 126.9780E"
	photo := s.uploadOne(t, "DSC01234.JPG", photoWithSecret(t, 300, 200, secret))
	hidden := s.uploadOne(t, "비공개.jpg", photoWithSecret(t, 100, 100, secret))

	// 공개 전: 공개 서버에는 아무것도 없다.
	list := decode[galleryListJSON](t, do(t, "GET", s.public.URL+"/api/gallery"))
	if len(list.Items) != 0 {
		t.Fatalf("공개 전 목록 = %+v", list.Items)
	}
	if resp := do(t, "GET", s.public.URL+"/api/gallery/"+photo.ID+"/display.jpg"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("공개 전 사진: status %d, want 404", resp.StatusCode)
	}
	st := decode[publicStatusJSON](t, do(t, "GET", s.URL+"/api/media/"+photo.ID+"/public"))
	if st.Public || st.Item != nil {
		t.Errorf("공개 전 상태 = %+v", st)
	}

	// 공개 (관리용 서버에서만 된다). 두 번 해도 같다.
	for range 2 {
		resp := do(t, "PUT", s.URL+"/api/media/"+photo.ID+"/public")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("publish: status %d: %s", resp.StatusCode, readAll(t, resp))
		}
		st = decode[publicStatusJSON](t, resp)
	}
	if !st.Public || st.Item == nil || st.Item.ID != photo.ID {
		t.Fatalf("공개 후 상태 = %+v", st)
	}
	// 방향 6 → 세로 사진으로 세운 크기
	if st.Item.Width != 200 || st.Item.Height != 300 {
		t.Errorf("공개 사진 크기 = %dx%d, want 200x300", st.Item.Width, st.Item.Height)
	}

	list = decode[galleryListJSON](t, do(t, "GET", s.public.URL+"/api/gallery"))
	if len(list.Items) != 1 || list.Items[0].ID != photo.ID || list.Items[0].ID == hidden.ID {
		t.Fatalf("공개 목록 = %+v", list.Items)
	}
	it := list.Items[0]
	if it.ThumbURL != "/api/gallery/"+photo.ID+"/thumb.jpg" || it.ImageURL != "/api/gallery/"+photo.ID+"/display.jpg" {
		t.Errorf("urls = %q %q", it.ThumbURL, it.ImageURL)
	}

	// 사진 이름은 확장자를 떼고 나가고, 파일명 그대로는 나가지 않는다.
	raw := readAll(t, do(t, "GET", s.public.URL+"/api/gallery/"+photo.ID))
	if !bytes.Contains(raw, []byte(`"title":"DSC01234"`)) || bytes.Contains(raw, []byte("DSC01234.JPG")) || bytes.Contains(raw, []byte(`"name"`)) {
		t.Errorf("공개 정보의 이름이 다릅니다: %s", raw)
	}

	for _, u := range []string{it.ThumbURL, it.ImageURL} {
		resp := do(t, "GET", s.public.URL+u)
		body := readAll(t, resp)
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/jpeg" {
			t.Fatalf("%s: status %d, type %q", u, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if bytes.Contains(body, []byte(secret)) || bytes.Contains(body, []byte("Exif")) {
			t.Errorf("%s: 파생본에 EXIF(위치 정보)가 남아 있습니다", u)
		}
		if cc := resp.Header.Get("Cache-Control"); cc != "public, max-age=86400" {
			t.Errorf("%s: Cache-Control = %q", u, cc)
		}
		etag := resp.Header.Get("ETag")
		if etag == "" {
			t.Fatalf("%s: ETag 없음", u)
		}
		req, _ := http.NewRequest("GET", s.public.URL+u, nil)
		req.Header.Set("If-None-Match", etag)
		resp2, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp2.Body.Close()
		if resp2.StatusCode != http.StatusNotModified {
			t.Errorf("%s: 같은 ETag 로 다시 요청하면 304 여야 합니다, got %d", u, resp2.StatusCode)
		}
	}
	thumb, _, err := image.DecodeConfig(bytes.NewReader(readAll(t, do(t, "GET", s.public.URL+it.ThumbURL))))
	if err != nil || thumb.Width != 200 || thumb.Height != 300 {
		t.Errorf("thumb = %+v, %v", thumb, err)
	}

	// 공개 취소 → 공개 서버에서 사라진다. 두 번 해도 오류가 아니다.
	for range 2 {
		resp := do(t, "DELETE", s.URL+"/api/media/"+photo.ID+"/public")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("unpublish: status %d", resp.StatusCode)
		}
		if st := decode[publicStatusJSON](t, resp); st.Public {
			t.Errorf("공개 취소 후 상태 = %+v", st)
		}
	}
	for _, u := range []string{"/api/gallery/" + photo.ID, it.ThumbURL, it.ImageURL} {
		if resp := do(t, "GET", s.public.URL+u); resp.StatusCode != http.StatusNotFound {
			t.Errorf("공개 취소 후 %s: status %d, want 404", u, resp.StatusCode)
		}
	}
}

func TestGalleryDetails(t *testing.T) {
	s := newTestServer(t, 10<<20)
	// 시간대를 바꾸면 날짜가 달라지는 새벽 사진: 카메라 시계의 날짜 그대로 나가야 한다.
	dated := s.uploadOne(t, "코믹월드_2일차.jpg", exiftest.JPEG(exiftest.Photo{
		DateTimeOrig: "2024:05:01 03:45:10", OffsetTimeOrig: "+09:00",
	}, 64, 48))
	undated := s.uploadOne(t, "b.jpg", exiftest.JPEG(exiftest.Photo{}, 32, 48))
	for _, id := range []string{dated.ID, undated.ID} {
		mustStatus(t, do(t, "PUT", s.URL+"/api/media/"+id+"/public"), http.StatusOK).Body.Close()
	}

	type details struct{ ID, Title, TakenOn string }
	want := map[string]details{
		dated.ID:   {dated.ID, "코믹월드 2일차", "2024-05-01"},
		undated.ID: {undated.ID, "b", ""},
	}
	list := decode[struct{ Items []details }](t, do(t, "GET", s.public.URL+"/api/gallery"))
	if len(list.Items) != 2 {
		t.Fatalf("목록 = %+v", list.Items)
	}
	for _, it := range list.Items {
		if it != want[it.ID] {
			t.Errorf("목록의 사진 = %+v, want %+v", it, want[it.ID])
		}
	}
	raw := readAll(t, do(t, "GET", s.public.URL+"/api/gallery/"+dated.ID))
	if !bytes.Contains(raw, []byte(`"takenOn":"2024-05-01"`)) || bytes.Contains(raw, []byte("03:45")) {
		t.Errorf("찍은 날만 나가야 합니다: %s", raw)
	}
}

func TestPublicServerIsReadOnly(t *testing.T) {
	s := newTestServer(t, 10<<20)
	photo := s.uploadOne(t, "a.jpg", photoWithSecret(t, 50, 50, "x"))
	if resp := do(t, "PUT", s.URL+"/api/media/"+photo.ID+"/public"); resp.StatusCode != http.StatusOK {
		t.Fatalf("publish: %d", resp.StatusCode)
	}

	cases := []struct{ method, path string }{
		{"GET", "/api/media"},                            // 전체 목록
		{"GET", "/api/media/" + photo.ID},                // 정보 (파일명 포함)
		{"GET", "/api/media/" + photo.ID + "/content"},   // 원본
		{"GET", "/api/media/" + photo.ID + "/thumb.jpg"}, // 비공개 사진도 되는 관리용 썸네일
		{"POST", "/api/media"},                           // 업로드
		{"DELETE", "/api/media/" + photo.ID},             // 삭제
		{"PUT", "/api/media/" + photo.ID + "/public"},    // 공개 설정
		{"DELETE", "/api/media/" + photo.ID + "/public"}, // 공개 취소
	}
	for _, c := range cases {
		resp := do(t, c.method, s.public.URL+c.path)
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound && resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("공개 서버 %s %s: status %d, want 404 또는 405", c.method, c.path, resp.StatusCode)
		}
	}
	// 공개 서버에서 막혀도 사진은 그대로다.
	if resp := do(t, "GET", s.URL+"/api/media/"+photo.ID); resp.StatusCode != http.StatusOK {
		t.Errorf("관리용 서버에서 사진이 사라졌습니다: %d", resp.StatusCode)
	}

	resp := do(t, "GET", s.public.URL+"/api/site")
	if got := decode[map[string]string](t, resp)["mode"]; got != "public" {
		t.Errorf("공개 서버 mode = %q", got)
	}
	if got := decode[map[string]string](t, do(t, "GET", s.URL+"/api/site"))["mode"]; got != "admin" {
		t.Errorf("관리용 서버 mode = %q", got)
	}
	resp = do(t, "GET", s.public.URL+"/")
	readAll(t, resp)
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" || resp.Header.Get("Referrer-Policy") == "" {
		t.Errorf("공개 서버 보안 헤더가 없습니다: %v", resp.Header)
	}
}

func TestPublishRejectsNonPhotos(t *testing.T) {
	s := newTestServer(t, 10<<20)
	video := s.uploadOne(t, "clip.mp4", bytes.Repeat([]byte("v"), 100))
	heic := s.uploadOne(t, "IMG_0001.HEIC", []byte("\x00\x00\x00\x18ftypheic0000"))
	broken := s.uploadOne(t, "broken.jpg", []byte("\xFF\xD8\xFF\xE0 not really a jpeg"))

	for _, m := range []mediaJSON{video, heic, broken} {
		resp := do(t, "PUT", s.URL+"/api/media/"+m.ID+"/public")
		if resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: publish status %d, want 422", m.Name, resp.StatusCode)
		}
		if e := decode[errJSON](t, resp); e.Error.Code != "not_publishable" {
			t.Errorf("%s: code %q", m.Name, e.Error.Code)
		}
		resp = do(t, "GET", s.URL+"/api/media/"+m.ID+"/thumb.jpg")
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: thumb status %d, want 404", m.Name, resp.StatusCode)
		}
		if e := decode[errJSON](t, resp); e.Error.Code != "no_preview" {
			t.Errorf("%s: thumb code %q", m.Name, e.Error.Code)
		}
	}
	if resp := do(t, "PUT", s.URL+"/api/media/0190a0b0-0000-7000-8000-000000000000/public"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("없는 미디어 publish: %d", resp.StatusCode)
	}
}

func TestAdminPreviewAndDeleteCleansUp(t *testing.T) {
	s := newTestServer(t, 10<<20)
	photo := s.uploadOne(t, "a.jpg", photoWithSecret(t, 3000, 1000, "x"))

	// 관리용 썸네일은 공개하지 않아도 된다 (갤러리 격자를 원본 대신 이것으로 그리면 빠르다).
	resp := do(t, "GET", s.URL+"/api/media/"+photo.ID+"/thumb.jpg")
	body := readAll(t, resp)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("thumb: status %d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.HasPrefix(cc, "private") {
		t.Errorf("관리용 썸네일은 private 캐시여야 합니다: %q", cc)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(body))
	if err != nil || cfg.Width != 213 || cfg.Height != 640 { // 세우면 1000x3000 → 크게 보기 683x2048 → 썸네일 213x640
		t.Errorf("thumb = %+v, %v", cfg, err)
	}
	if do(t, "PUT", s.URL+"/api/media/"+photo.ID+"/public").StatusCode != http.StatusOK {
		t.Fatal("publish 실패")
	}

	derived := filepath.Join(s.mediaDir, "derived", photo.ID)
	if _, err := os.Stat(derived); err != nil {
		t.Fatalf("파생본 폴더가 없습니다: %v", err)
	}
	if resp := do(t, "DELETE", s.URL+"/api/media/"+photo.ID); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.StatusCode)
	}
	if _, err := os.Stat(derived); !os.IsNotExist(err) {
		t.Errorf("미디어를 지우면 파생본도 지워져야 합니다: %v", err)
	}
	list := decode[galleryListJSON](t, do(t, "GET", s.public.URL+"/api/gallery"))
	if len(list.Items) != 0 {
		t.Errorf("지운 사진이 공개 목록에 남아 있습니다: %+v", list.Items)
	}
}

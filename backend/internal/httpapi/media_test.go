package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Kadrick/home/backend/internal/catalog"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/gallery"
	"github.com/Kadrick/home/backend/internal/httpapi"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/storage"
	"github.com/Kadrick/home/backend/internal/webui"
)

type testServer struct {
	*httptest.Server
	mediaDir string
	// public 은 같은 DB·파일을 쓰는 공개 갤러리 서버다 (GALLERY_PORT).
	public *httptest.Server
}

func newTestServer(t *testing.T, maxUpload int64) *testServer {
	t.Helper()
	return newTestServerWith(t, maxUpload, nil)
}

// newTestServerWith 는 원본을 store 에 두는 서버다 (nil 이면 MEDIA_DIR).
func newTestServerWith(t *testing.T, maxUpload int64, store storage.Store) *testServer {
	t.Helper()
	dir := t.TempDir()
	conn, err := db.Open(context.Background(), filepath.Join(dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mediaDir := filepath.Join(dir, "media")
	svc, err := media.NewServiceWith(conn, mediaDir, log, media.Options{Store: store, CacheBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	web := webui.Handler(fstest.MapFS{
		"index.html":    {Data: []byte("<!doctype html><title>app</title>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	})
	gal, err := gallery.New(conn, svc, mediaDir, log)
	if err != nil {
		t.Fatal(err)
	}
	cat := catalog.NewService(conn)
	srv := httptest.NewServer(httpapi.New(httpapi.Options{
		Media: svc, Gallery: gal, Catalog: cat, MaxUploadBytes: maxUpload, Logger: log, WebUI: web, Cutout: testCutout,
	}))
	t.Cleanup(srv.Close)
	pub := httptest.NewServer(httpapi.NewPublic(httpapi.PublicOptions{Gallery: gal, Catalog: cat, Logger: log, WebUI: web}))
	t.Cleanup(pub.Close)
	return &testServer{Server: srv, mediaDir: mediaDir, public: pub}
}

type file struct {
	name string
	data []byte
}

func multipartBody(t *testing.T, field string, files ...file) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range files {
		w, err := mw.CreateFormFile(field, f.name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write(f.data)
	}
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func (s *testServer) upload(t *testing.T, files ...file) *http.Response {
	t.Helper()
	body, ct := multipartBody(t, "files", files...)
	resp, err := http.Post(s.URL+"/api/media", ct, body)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func decode[T any](t *testing.T, resp *http.Response) T {
	t.Helper()
	defer resp.Body.Close()
	var v T
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

type mediaJSON struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	MimeType  string `json:"mimeType"`
	Type      string `json:"type"`
	Size      int64  `json:"size"`
	CreatedAt string `json:"createdAt"`
}

type listJSON struct {
	Items      []mediaJSON `json:"items"`
	NextCursor *string     `json:"nextCursor"`
}

type errJSON struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

var pngHeader = []byte("\x89PNG\r\n\x1a\n0000IHDR")

func TestUploadListGetContentDelete(t *testing.T) {
	s := newTestServer(t, 10<<20)

	video := bytes.Repeat([]byte("0123456789"), 1000) // 10,000 bytes
	resp := s.upload(t,
		file{"여행 영상.mp4", video},
		file{`C:\Users\me\사진.png`, pngHeader},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status = %d", resp.StatusCode)
	}
	up := decode[struct{ Items []mediaJSON }](t, resp)
	if len(up.Items) != 2 {
		t.Fatalf("uploaded %d items, want 2", len(up.Items))
	}
	v, img := up.Items[0], up.Items[1]
	if v.Name != "여행 영상.mp4" || v.Type != "video" || v.MimeType != "video/mp4" || v.Size != int64(len(video)) {
		t.Errorf("video = %+v", v)
	}
	if img.Name != "사진.png" || img.Type != "image" || img.MimeType != "image/png" {
		t.Errorf("image = %+v", img)
	}
	if v.CreatedAt == "" || v.ID == "" {
		t.Errorf("missing id/createdAt: %+v", v)
	}

	// 목록: 최신순
	list := decode[listJSON](t, get(t, s.URL+"/api/media"))
	if len(list.Items) != 2 || list.Items[0].ID != img.ID || list.NextCursor != nil {
		t.Fatalf("list = %+v", list)
	}
	// type 필터
	list = decode[listJSON](t, get(t, s.URL+"/api/media?type=video"))
	if len(list.Items) != 1 || list.Items[0].ID != v.ID {
		t.Fatalf("video list = %+v", list)
	}

	// 단건 조회
	one := decode[mediaJSON](t, get(t, s.URL+"/api/media/"+v.ID))
	if one != v {
		t.Errorf("get = %+v, want %+v", one, v)
	}

	// 전체 내용
	resp = get(t, s.URL+"/api/media/"+v.ID+"/content")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !bytes.Equal(body, video) {
		t.Fatalf("content status=%d len=%d", resp.StatusCode, len(body))
	}
	if ct := resp.Header.Get("Content-Type"); ct != "video/mp4" {
		t.Errorf("Content-Type = %q", ct)
	}
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "inline;") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if resp.Header.Get("Accept-Ranges") != "bytes" {
		t.Errorf("Accept-Ranges missing")
	}

	// Range 요청 (영상 탐색)
	req, _ := http.NewRequest("GET", s.URL+"/api/media/"+v.ID+"/content", nil)
	req.Header.Set("Range", "bytes=100-199")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || !bytes.Equal(body, video[100:200]) {
		t.Fatalf("range status=%d body=%q", resp.StatusCode, body)
	}
	if cr := resp.Header.Get("Content-Range"); cr != fmt.Sprintf("bytes 100-199/%d", len(video)) {
		t.Errorf("Content-Range = %q", cr)
	}

	// 삭제
	req, _ = http.NewRequest("DELETE", s.URL+"/api/media/"+v.ID, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}
	if resp := get(t, s.URL+"/api/media/"+v.ID); resp.StatusCode != 404 {
		t.Errorf("get after delete = %d", resp.StatusCode)
	}
	if n := countFiles(t, filepath.Join(s.mediaDir, "originals")); n != 1 {
		t.Errorf("files on disk after delete = %d, want 1", n)
	}
}

func TestListPagination(t *testing.T) {
	s := newTestServer(t, 10<<20)
	var ids []string
	for i := range 5 {
		resp := s.upload(t, file{fmt.Sprintf("f%d.mp3", i), []byte("ID3abc")})
		ids = append(ids, decode[struct{ Items []mediaJSON }](t, resp).Items[0].ID)
	}

	var got []string
	url := s.URL + "/api/media?limit=2"
	for page := 0; ; page++ {
		if page > 5 {
			t.Fatal("too many pages")
		}
		list := decode[listJSON](t, get(t, url))
		for _, m := range list.Items {
			got = append(got, m.ID)
			if m.Type != "audio" {
				t.Errorf("type = %q", m.Type)
			}
		}
		if list.NextCursor == nil {
			break
		}
		url = s.URL + "/api/media?limit=2&cursor=" + *list.NextCursor
	}
	if len(got) != 5 {
		t.Fatalf("got %d items over pages, want 5", len(got))
	}
	for i := range got {
		if got[i] != ids[len(ids)-1-i] {
			t.Fatalf("order = %v, want newest first of %v", got, ids)
		}
	}
}

func TestUploadErrors(t *testing.T) {
	s := newTestServer(t, 1<<20) // 1MB

	t.Run("too large", func(t *testing.T) {
		resp := s.upload(t, file{"big.mp4", make([]byte, 2<<20)})
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if e := decode[errJSON](t, resp); e.Error.Code != "too_large" {
			t.Errorf("code = %q", e.Error.Code)
		}
	})
	t.Run("too large rolls back earlier files", func(t *testing.T) {
		resp := s.upload(t, file{"ok.png", pngHeader}, file{"big.mp4", make([]byte, 2<<20)})
		resp.Body.Close()
		if resp.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d", resp.StatusCode)
		}
		if list := decode[listJSON](t, get(t, s.URL+"/api/media")); len(list.Items) != 0 {
			t.Errorf("items after failed upload = %d", len(list.Items))
		}
		if n := countFiles(t, s.mediaDir); n != 0 {
			t.Errorf("files on disk = %d", n)
		}
	})
	t.Run("no files", func(t *testing.T) {
		body, ct := multipartBody(t, "other", file{"a.png", pngHeader})
		resp, err := http.Post(s.URL+"/api/media", ct, body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 400 || decode[errJSON](t, resp).Error.Code != "no_files" {
			t.Fatalf("status = %d", resp.StatusCode)
		}
	})
	t.Run("not multipart", func(t *testing.T) {
		resp, err := http.Post(s.URL+"/api/media", "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 400 || decode[errJSON](t, resp).Error.Code != "invalid_upload" {
			t.Fatalf("status = %d", resp.StatusCode)
		}
	})
	t.Run("bad query", func(t *testing.T) {
		for _, q := range []string{"type=movie", "limit=0", "limit=x"} {
			if resp := get(t, s.URL+"/api/media?"+q); resp.StatusCode != 400 {
				t.Errorf("%s: status = %d", q, resp.StatusCode)
			}
		}
	})
	t.Run("not found", func(t *testing.T) {
		for _, p := range []string{"/api/media/nope", "/api/media/nope/content", "/api/nope"} {
			resp := get(t, s.URL+p)
			if resp.StatusCode != 404 || decode[errJSON](t, resp).Error.Code != "not_found" {
				t.Errorf("%s: status = %d", p, resp.StatusCode)
			}
		}
	})
}

func TestOtherFilesDownloadAndAreSandboxed(t *testing.T) {
	s := newTestServer(t, 1<<20)
	resp := s.upload(t, file{"page.html", []byte("<html><script>alert(1)</script>")})
	m := decode[struct{ Items []mediaJSON }](t, resp).Items[0]
	if m.Type != "other" {
		t.Fatalf("type = %q", m.Type)
	}
	resp = get(t, s.URL+"/api/media/"+m.ID+"/content")
	resp.Body.Close()
	if cd := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(cd, "attachment;") {
		t.Errorf("Content-Disposition = %q", cd)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); csp != "sandbox" {
		t.Errorf("CSP = %q", csp)
	}
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("nosniff missing")
	}
}

func TestWebUIFallback(t *testing.T) {
	s := newTestServer(t, 1<<20)
	for _, p := range []string{"/", "/upload", "/media/0193-abc"} {
		resp := get(t, s.URL+p)
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(body), "<title>app</title>") {
			t.Errorf("%s: status=%d body=%q", p, resp.StatusCode, body)
		}
	}
	resp := get(t, s.URL+"/assets/app.js")
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("asset: status=%d cache=%q", resp.StatusCode, resp.Header.Get("Cache-Control"))
	}
	if resp := get(t, s.URL+"/assets/missing.js"); resp.StatusCode != 404 {
		t.Errorf("missing asset status = %d", resp.StatusCode)
	}
	if resp := get(t, s.URL+"/api/health"); resp.StatusCode != 200 {
		t.Errorf("health status = %d", resp.StatusCode)
	}
}

// 서비스 워커 없이 휴대폰 공유 메뉴의 POST 가 서버까지 오면 올리기 화면으로 돌려보낸다.
func TestShareTargetFallsBackToUploadPage(t *testing.T) {
	s := newTestServer(t, 1<<20)
	body, ct := multipartBody(t, "files", file{"DSC00012.JPG", []byte("jpg")})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Post(s.URL+"/share-target", ct, body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/upload?shared=unavailable" {
		t.Errorf("status=%d location=%q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if n := countFiles(t, s.mediaDir); n != 0 {
		t.Errorf("공유 POST 로 파일이 저장됨: %d", n)
	}
}

func get(t *testing.T, url string) *http.Response {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func countFiles(t *testing.T, root string) int {
	t.Helper()
	n := 0
	filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

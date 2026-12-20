package httpapi_test

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/storage"
	"github.com/Kadrick/home/backend/internal/storage/storagetest"
)

// 원본을 다른 PC 의 FTP 서버에 두어도 업로드·재생(Range)·삭제가 그대로 된다.
func TestMediaOnFTP(t *testing.T) {
	root := t.TempDir()
	st, err := storage.NewFTP(storagetest.FTP(t, root))
	if err != nil {
		t.Fatal(err)
	}
	srv := newTestServerWith(t, 1<<20, st)
	video := bytes.Repeat([]byte("0123456789"), 2000)
	resp := srv.upload(t, file{"clip.mp4", video})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload status %d", resp.StatusCode)
	}
	up := decode[struct{ Items []mediaJSON }](t, resp)
	id := up.Items[0].ID
	matches, _ := filepath.Glob(filepath.Join(root, "originals", "*", "*", id+".mp4"))
	if len(matches) != 1 {
		t.Fatalf("file not on ftp server: %v", matches)
	}

	// 사본을 지워서 FTP 에서 읽게 한다.
	os.RemoveAll(filepath.Join(srv.mediaDir, "cache"))
	req, _ := http.NewRequest("GET", srv.URL+"/api/media/"+id+"/content", nil)
	req.Header.Set("Range", "bytes=10000-10009")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "0123456789" {
		t.Fatalf("range: %d %q", resp.StatusCode, body)
	}

	req, _ = http.NewRequest("DELETE", srv.URL+"/api/media/"+id, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status %d", resp.StatusCode)
	}
	if _, err := os.Stat(matches[0]); !os.IsNotExist(err) {
		t.Fatalf("file still on ftp: %v", err)
	}
}

// 저장소 PC 가 꺼져 있으면 503 storage_unavailable 로 알린다 (500 이 아니라).
func TestUploadWhenStorageDown(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	st, _ := storage.NewFTP(storage.FTPConfig{Addr: addr, Timeout: time.Second})
	srv := newTestServerWith(t, 1<<20, st)
	resp := srv.upload(t, file{"a.jpg", []byte("jpg")})
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status %d", resp.StatusCode)
	}
	body := decode[struct {
		Error struct{ Code, Message string }
	}](t, resp)
	if body.Error.Code != "storage_unavailable" {
		t.Fatalf("error = %+v", body.Error)
	}
}

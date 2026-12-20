package storage_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/storage"
	"github.com/Kadrick/home/backend/internal/storage/storagetest"
)

// stores 는 같은 시험을 돌릴 저장소들이다: 이 PC 폴더, 가짜 S3, 실제 FTP 서버.
func stores(t *testing.T) map[string]storage.Store {
	t.Helper()
	s3cfg := storagetest.S3(t)
	s3, err := storage.NewS3(s3cfg)
	if err != nil {
		t.Fatal(err)
	}
	s3cfg.Prefix = "home/media"
	s3Prefixed, err := storage.NewS3(s3cfg)
	if err != nil {
		t.Fatal(err)
	}
	ftp, err := storage.NewFTP(storagetest.FTP(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	ftpCfg := storagetest.FTP(t, t.TempDir())
	ftpCfg.Dir = "/photos/home"
	ftpDir, err := storage.NewFTP(ftpCfg)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]storage.Store{
		"local":      storage.NewLocal(t.TempDir()),
		"s3":         s3,
		"s3-prefix":  s3Prefixed,
		"ftp":        ftp,
		"ftp-subdir": ftpDir,
	}
}

func TestStoreContract(t *testing.T) {
	ctx := context.Background()
	data := bytes.Repeat([]byte("0123456789abcdef"), 4096) // 64KB
	for name, st := range stores(t) {
		t.Run(name, func(t *testing.T) {
			if err := st.Check(ctx); err != nil {
				t.Fatalf("check: %v", err)
			}
			key := "originals/2026/12/a.jpg"
			if _, err := st.Open(ctx, key); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("open missing: %v", err)
			}
			if err := st.Put(ctx, key, bytes.NewReader([]byte("old")), 3); err != nil {
				t.Fatalf("put: %v", err)
			}
			// 같은 키에 다시 쓰면 덮어쓴다.
			if err := st.Put(ctx, key, bytes.NewReader(data), int64(len(data))); err != nil {
				t.Fatalf("put again: %v", err)
			}
			obj, err := st.Open(ctx, key)
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			if obj.Size() != int64(len(data)) {
				t.Fatalf("size = %d", obj.Size())
			}
			got, err := io.ReadAll(obj)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatalf("read all: %v (%d bytes)", err, len(got))
			}
			// 중간으로 Seek 해서 읽기 (영상 Range 요청)
			if _, err := obj.Seek(40000, io.SeekStart); err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 100)
			if _, err := io.ReadFull(obj, buf); err != nil || !bytes.Equal(buf, data[40000:40100]) {
				t.Fatalf("read after seek: %v", err)
			}
			if end, err := obj.Seek(0, io.SeekEnd); err != nil || end != int64(len(data)) {
				t.Fatalf("seek end = %d %v", end, err)
			}
			// ReadAt 은 현재 위치를 바꾸지 않는다 (EXIF 읽기)
			if _, err := obj.ReadAt(buf[:10], 16); err != nil || string(buf[:10]) != "0123456789" {
				t.Fatalf("read at: %q %v", buf[:10], err)
			}
			if n, err := obj.ReadAt(buf, int64(len(data))-4); n != 4 || !errors.Is(err, io.EOF) {
				t.Fatalf("read at end: %d %v", n, err)
			}
			if err := obj.Close(); err != nil {
				t.Fatalf("close: %v", err)
			}

			// 크기를 모르는 업로드도 된다.
			if err := st.Put(ctx, "originals/b.bin", strings.NewReader("hello"), -1); err != nil {
				t.Fatalf("put unknown size: %v", err)
			}
			if b := readAll(t, st, "originals/b.bin"); b != "hello" {
				t.Fatalf("b = %q", b)
			}

			if err := st.Delete(ctx, key); err != nil {
				t.Fatalf("delete: %v", err)
			}
			if _, err := st.Open(ctx, key); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("open deleted: %v", err)
			}
			if err := st.Delete(ctx, key); err != nil {
				t.Fatalf("delete twice: %v", err)
			}
			for _, bad := range []string{"", "/etc/passwd", "../x", "a/../../x", `a\b`, "a//b"} {
				if err := st.Put(ctx, bad, strings.NewReader("x"), 1); err == nil {
					t.Fatalf("put %q: want error", bad)
				}
			}
			if st.Describe() == "" || strings.Contains(st.Describe(), "secret") || strings.Contains(st.Describe(), "pw") {
				t.Fatalf("describe = %q", st.Describe())
			}
		})
	}
}

func readAll(t *testing.T, st storage.Store, key string) string {
	t.Helper()
	obj, err := st.Open(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	defer obj.Close()
	b, err := io.ReadAll(obj)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// 원격 저장소의 파일을 http.ServeContent 로 Range 요청에 답할 수 있어야 한다 (영상 재생).
func TestServeContentRangeOverFTP(t *testing.T) {
	st, err := storage.NewFTP(storagetest.FTP(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	data := []byte(strings.Repeat("abcdefghij", 1000))
	if err := st.Put(ctx, "v.mp4", bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		obj, err := st.Open(r.Context(), "v.mp4")
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		defer obj.Close()
		http.ServeContent(w, r, "v.mp4", time.Time{}, obj)
	}))
	defer srv.Close()
	req, _ := http.NewRequest("GET", srv.URL, nil)
	req.Header.Set("Range", "bytes=5000-5009")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusPartialContent || string(body) != string(data[5000:5010]) {
		t.Fatalf("status %d body %q", resp.StatusCode, body)
	}
}

func TestFTPUnavailable(t *testing.T) {
	ctx := context.Background()
	// 아무도 받지 않는 포트
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	st, _ := storage.NewFTP(storage.FTPConfig{Addr: addr, User: "u", Password: "pw-secret", Timeout: 2 * time.Second})
	err := st.Put(ctx, "a.jpg", strings.NewReader("x"), 1)
	if !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("put to closed port: %v", err)
	}

	// 비밀번호가 틀리면: 닿지 못한 것으로 보고, 오류에 비밀번호를 넣지 않는다.
	cfg := storagetest.FTP(t, t.TempDir())
	cfg.Password = "wrong-secret"
	st, _ = storage.NewFTP(cfg)
	err = st.Check(ctx)
	if !errors.Is(err, storage.ErrUnavailable) || strings.Contains(err.Error(), "wrong-secret") {
		t.Fatalf("bad password: %v", err)
	}
}

func TestS3MissingBucket(t *testing.T) {
	cfg := storagetest.S3(t)
	cfg.Bucket = "nope"
	st, _ := storage.NewS3(cfg)
	if err := st.Check(context.Background()); !errors.Is(err, storage.ErrUnavailable) || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("check missing bucket: %v", err)
	}
}

func TestFTPFilesLandInDir(t *testing.T) {
	root := t.TempDir()
	cfg := storagetest.FTP(t, root)
	cfg.Dir = "/photos"
	st, _ := storage.NewFTP(cfg)
	if err := st.Put(context.Background(), "originals/2026/12/x.jpg", strings.NewReader("img"), 3); err != nil {
		t.Fatal(err)
	}
	// 다른 PC 의 FTP 폴더에 같은 구조로 저장된다 (임시 파일은 남지 않는다).
	matches, _ := filepath.Glob(filepath.Join(root, "photos", "originals", "2026", "12", "*"))
	if len(matches) != 1 || filepath.Base(matches[0]) != "x.jpg" {
		t.Fatalf("files = %v", matches)
	}
}

// Package storagetest 는 저장소 어댑터를 실제 통신으로 확인하는 테스트용 서버를 띄운다.
// 테스트 코드에서만 쓴다.
package storagetest

import (
	"net"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	ftpserver "goftp.io/server/v2"
	"goftp.io/server/v2/driver/file"

	"github.com/Kadrick/home/backend/internal/storage"
)

// S3 는 메모리에 저장하는 가짜 S3 서버를 띄우고, 그 서버를 쓰는 설정을 돌려준다 (버킷 "photos").
func S3(t testing.TB) storage.S3Config {
	t.Helper()
	backend := s3mem.New()
	if err := backend.CreateBucket("photos"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(gofakes3.New(backend).Server())
	t.Cleanup(srv.Close)
	return storage.S3Config{
		Endpoint:  strings.TrimPrefix(srv.URL, "http://"),
		Secure:    false,
		Region:    "us-east-1",
		Bucket:    "photos",
		AccessKey: "test-access",
		SecretKey: "test-secret",
		PathStyle: true,
	}
}

// FTP 는 root 폴더에 저장하는 FTP 서버를 띄우고, 그 서버를 쓰는 설정을 돌려준다.
func FTP(t testing.TB, root string) storage.FTPConfig {
	t.Helper()
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	driver, err := file.NewDriver(root)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	srv, err := ftpserver.NewServer(&ftpserver.Options{
		Driver:       driver,
		Auth:         &ftpserver.SimpleAuth{Name: "home", Password: "pw"},
		Perm:         ftpserver.NewSimplePerm("home", "home"),
		Hostname:     "127.0.0.1",
		PublicIP:     "127.0.0.1",
		Port:         port,
		PassivePorts: "", // 아무 빈 포트
		Logger:       &ftpserver.DiscardLogger{},
	})
	if err != nil {
		t.Fatal(err)
	}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Shutdown() })
	return storage.FTPConfig{Addr: "127.0.0.1:" + strconv.Itoa(port), User: "home", Password: "pw"}
}

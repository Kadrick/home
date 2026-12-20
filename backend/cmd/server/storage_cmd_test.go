package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/media"
	"github.com/Kadrick/home/backend/internal/storage"
	"github.com/Kadrick/home/backend/internal/storage/storagetest"
)

// clearStorageEnv 는 이 테스트 프로세스의 저장소 환경 변수를 비운다 (ExportFile 이 설정 파일 값을 올린다).
func clearStorageEnv(t *testing.T) {
	for _, k := range storage.EnvKeys {
		t.Setenv(k, "")
	}
	t.Setenv("MEDIA_DIR", "")
	t.Setenv("DATA_DIR", "")
}

func TestStorageCheckLocal(t *testing.T) {
	clearStorageEnv(t)
	h := newHarness(t)
	if code := h.run(t, "storage", "check"); code != 1 || !strings.Contains(h.errw.String(), "--dotenv") {
		t.Fatalf("no config file: exit %d %s", code, h.errw)
	}
	if err := config.Set(h.cfgPath, map[string]string{"MEDIA_DIR": filepath.Join(h.dir, "media")}); err != nil {
		t.Fatal(err)
	}
	if code := h.run(t, "storage", "check"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if !strings.Contains(h.out.String(), "storage: local") || !strings.Contains(h.out.String(), "check: OK") {
		t.Fatalf("out = %s", h.out)
	}
	if code := h.run(t, "storage", "migrate"); code != 1 || !strings.Contains(h.errw.String(), "STORAGE is local") {
		t.Fatalf("migrate on local: exit %d %s", code, h.errw)
	}
	if code := h.run(t, "storage", "nope"); code != 1 {
		t.Fatalf("bad subcommand exit %d", code)
	}
}

func TestStorageMigrateToFTP(t *testing.T) {
	clearStorageEnv(t)
	h := newHarness(t)
	mediaDir := filepath.Join(h.dir, "media")
	dataDir := filepath.Join(h.dir, "data")

	// 먼저 로컬 저장소로 사진 하나를 올려 둔다 (예전 상태).
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(context.Background(), filepath.Join(dataDir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := media.NewService(conn, mediaDir, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.Save(context.Background(), "old.jpg", bytes.NewReader([]byte("old photo")))
	conn.Close()
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	ftp := storagetest.FTP(t, root)
	err = config.Set(h.cfgPath, map[string]string{
		"MEDIA_DIR": mediaDir, "DATA_DIR": dataDir,
		"STORAGE": "ftp", "FTP_ADDR": ftp.Addr, "FTP_USER": ftp.User, "FTP_PASSWORD": ftp.Password, "FTP_DIR": "/photos",
	})
	if err != nil {
		t.Fatal(err)
	}
	if code := h.run(t, "storage", "migrate", "--delete-local"); code != 0 {
		t.Fatalf("exit %d: %s %s", code, h.out, h.errw)
	}
	out := h.out.String()
	if !strings.Contains(out, "1 uploaded") || !strings.Contains(out, "1 local files deleted") || strings.Contains(out+h.errw.String(), ftp.Password+"@") {
		t.Fatalf("out = %s", out)
	}
	if b, err := os.ReadFile(filepath.Join(root, "photos", filepath.FromSlash(m.Path))); err != nil || string(b) != "old photo" {
		t.Fatalf("on ftp: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(mediaDir, filepath.FromSlash(m.Path))); !os.IsNotExist(err) {
		t.Fatalf("local copy should be gone: %v", err)
	}
}

func TestConfigSetChecksStorage(t *testing.T) {
	clearStorageEnv(t)
	h := newHarness(t)
	if code := h.run(t, "config", "set", "STORAGE=ftp"); code != 1 || !strings.Contains(h.errw.String(), "FTP_ADDR") {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
}

package media

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/exifmeta/exiftest"
	"github.com/Kadrick/home/backend/internal/storage"
	"github.com/Kadrick/home/backend/internal/storage/storagetest"
)

type remoteEnv struct {
	dir      string // DB 와 MEDIA_DIR 이 있는 폴더
	mediaDir string
	ftpRoot  string // 다른 PC 의 FTP 폴더 역할
	store    storage.Store
}

func newRemoteEnv(t *testing.T) remoteEnv {
	t.Helper()
	dir := t.TempDir()
	root := filepath.Join(t.TempDir(), "ftp")
	st, err := storage.NewFTP(storagetest.FTP(t, root))
	if err != nil {
		t.Fatal(err)
	}
	return remoteEnv{dir: dir, mediaDir: filepath.Join(dir, "media"), ftpRoot: root, store: st}
}

func (e remoteEnv) open(t *testing.T, store storage.Store) *Service {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(e.dir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	s, err := NewServiceWith(conn, e.mediaDir, slog.New(slog.NewTextHandler(io.Discard, nil)), Options{Store: store, CacheBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSaveToFTP(t *testing.T) {
	e := newRemoteEnv(t)
	s := e.open(t, e.store)
	ctx := context.Background()
	photo := exiftest.JPEG(exiftest.Photo{Make: "SONY", Model: "ILCE-7M4", DateTimeOrig: "2024:05:01 13:45:10"}, 8, 8)
	m, err := s.Save(ctx, "a.jpg", bytes.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	// 원본은 FTP 서버 폴더에 있고, 이 PC 의 originals 에는 없다.
	if b, err := os.ReadFile(filepath.Join(e.ftpRoot, filepath.FromSlash(m.Path))); err != nil || !bytes.Equal(b, photo) {
		t.Fatalf("file on ftp: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.mediaDir, filepath.FromSlash(m.Path))); !os.IsNotExist(err) {
		t.Fatalf("original should not be in MEDIA_DIR: %v", err)
	}
	// 촬영 정보는 그대로 읽힌다.
	if m.TakenAt == nil || !strings.HasPrefix(*m.TakenAt, "2024-05-01T13:45:10") {
		t.Fatalf("takenAt = %v", m.TakenAt)
	}

	// 방금 올린 사진은 사본이 있어서 FTP 가 꺼져도 열린다. 사본을 지우면 FTP 에서 읽는다.
	if got, err := s.ReadFile(ctx, m); err != nil || !bytes.Equal(got, photo) {
		t.Fatalf("read (cached): %v", err)
	}
	s.cache.Remove(m.Path)
	if got, err := s.ReadFile(ctx, m); err != nil || !bytes.Equal(got, photo) {
		t.Fatalf("read (remote): %v", err)
	}
	p, release, err := s.LocalPath(ctx, m)
	if err != nil || !strings.HasPrefix(p, filepath.Join(e.mediaDir, "cache")) {
		t.Fatalf("local path = %q %v", p, err)
	}
	release()

	if err := s.Delete(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.ftpRoot, filepath.FromSlash(m.Path))); !os.IsNotExist(err) {
		t.Fatalf("file should be deleted on ftp: %v", err)
	}
	if _, ok := s.cache.Lookup(m.Path); ok {
		t.Fatal("cached copy should be deleted")
	}
}

// 로컬에 올려 둔 사진은 원격으로 바꾼 뒤에도 보이고, migrate 로 옮길 수 있다.
func TestSwitchToRemoteKeepsOldPhotos(t *testing.T) {
	e := newRemoteEnv(t)
	ctx := context.Background()
	local := e.open(t, nil)
	old, err := local.Save(ctx, "old.jpg", strings.NewReader("old photo"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := local.MigrateLocal(ctx, false, nil); !errors.Is(err, ErrLocalStore) {
		t.Fatalf("migrate on local: %v", err)
	}

	s := e.open(t, e.store)
	if got, err := s.ReadFile(ctx, old); err != nil || string(got) != "old photo" {
		t.Fatalf("old photo before migrate: %q %v", got, err)
	}
	if p, release, err := s.LocalPath(ctx, old); err != nil || !strings.HasPrefix(p, filepath.Join(e.mediaDir, "originals")) {
		t.Fatalf("old local path = %q %v", p, err)
	} else {
		release()
	}
	gone := Media{ID: "x", Path: "originals/2020/01/gone.jpg"}
	if _, err := s.Open(ctx, gone); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}

	newer, err := s.Save(ctx, "new.jpg", strings.NewReader("new photo"))
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	res, err := s.MigrateLocal(ctx, true, func(m Media, r string) { seen = append(seen, m.Name+":"+r) })
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 1 || res.Already != 1 || res.Removed != 1 || res.Missing != 0 || res.Failed != 0 {
		t.Fatalf("result = %+v (%v)", res, seen)
	}
	if b, err := os.ReadFile(filepath.Join(e.ftpRoot, filepath.FromSlash(old.Path))); err != nil || string(b) != "old photo" {
		t.Fatalf("old photo on ftp: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(e.mediaDir, filepath.FromSlash(old.Path))); !os.IsNotExist(err) {
		t.Fatalf("local copy should be deleted: %v", err)
	}
	if got, err := s.ReadFile(ctx, old); err != nil || string(got) != "old photo" {
		t.Fatalf("old photo after migrate: %v", err)
	}
	// 다시 실행해도 안전하다.
	res, err = s.MigrateLocal(ctx, true, nil)
	if err != nil || res.Copied != 0 || res.Already != 2 || res.Removed != 0 {
		t.Fatalf("second migrate = %+v %v", res, err)
	}
	_ = newer
}

// 저장소 PC 가 꺼져 있으면: 올리기는 "저장소에 닿지 못함"으로 실패하고, 지우기는 목록에서도 지우지 않는다.
func TestRemoteUnavailable(t *testing.T) {
	e := newRemoteEnv(t)
	ctx := context.Background()
	s := e.open(t, e.store)
	m, err := s.Save(ctx, "a.jpg", strings.NewReader("photo"))
	if err != nil {
		t.Fatal(err)
	}

	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	down, _ := storage.NewFTP(storage.FTPConfig{Addr: addr, Timeout: time.Second})
	s = e.open(t, down)

	if _, err := s.Save(ctx, "b.jpg", strings.NewReader("photo b")); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("save while down: %v", err)
	}
	if entries, _ := os.ReadDir(s.tmpDir()); len(entries) != 0 {
		t.Fatalf("temp files left: %v", entries)
	}
	if err := s.Delete(ctx, m.ID); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("delete while down: %v", err)
	}
	if _, err := s.Get(ctx, m.ID); err != nil {
		t.Fatalf("media should still be listed: %v", err)
	}
	if _, err := s.MigrateLocal(ctx, false, nil); !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("migrate while down: %v", err)
	}
}

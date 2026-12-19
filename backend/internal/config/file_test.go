package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadFileResolvesPathsNextToFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	write(t, path, "SERVER_PORT=9001\nMEDIA_DIR=pics\n")

	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 9001 {
		t.Errorf("Port = %d", cfg.Port)
	}
	// 상대 경로와 기본값은 현재 폴더가 아니라 설정 파일 폴더 기준이어야 한다.
	if want := filepath.Join(dir, "pics"); cfg.MediaDir != want {
		t.Errorf("MediaDir = %q, want %q", cfg.MediaDir, want)
	}
	if want := filepath.Join(dir, "data"); cfg.DataDir != want {
		t.Errorf("DataDir = %q, want %q", cfg.DataDir, want)
	}
	if want := filepath.Join(dir, "logs"); cfg.LogDir != want {
		t.Errorf("LogDir = %q, want %q", cfg.LogDir, want)
	}
}

func TestLoadFileEnvWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	write(t, path, "SERVER_PORT=9001\n")
	t.Setenv("SERVER_PORT", "9002")

	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 9002 {
		t.Errorf("환경 변수가 설정 파일보다 우선해야 합니다: Port = %d", cfg.Port)
	}
}

func TestLoadFileMissing(t *testing.T) {
	if _, err := LoadFile(filepath.Join(t.TempDir(), "nope.env")); err == nil {
		t.Error("없는 설정 파일은 오류여야 합니다")
	}
}

func TestSetCreatesFileFromTemplate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", FileName)
	if err := Set(path, map[string]string{"MEDIA_DIR": `D:\media`, "SERVER_PORT": "8081"}); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	if !strings.Contains(got, "# Home Media Server settings") {
		t.Errorf("기본 주석이 있어야 합니다:\n%s", got)
	}
	// Windows 경로의 \ 는 / 로 저장한다.
	if !strings.Contains(got, "\nMEDIA_DIR=D:/media\n") || !strings.Contains(got, "\nSERVER_PORT=8081\n") {
		t.Errorf("값이 제자리에 바뀌어야 합니다:\n%s", got)
	}
	if strings.Count(got, "SERVER_PORT=") != 1 {
		t.Errorf("SERVER_PORT 줄은 하나여야 합니다:\n%s", got)
	}
	vals, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}
	if vals["MEDIA_DIR"] != "D:/media" {
		t.Errorf("다시 읽은 MEDIA_DIR = %q", vals["MEDIA_DIR"])
	}
}

func TestSetKeepsCommentsAndOtherLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	write(t, path, "# my note\r\nSERVER_PORT=8080\r\nMAX_UPLOAD_MB=10\r\n")
	if err := Set(path, map[string]string{"SERVER_PORT": "9000", "DATA_DIR": "C:/Program Files/x"}); err != nil {
		t.Fatal(err)
	}
	want := "# my note\r\nSERVER_PORT=9000\r\nMAX_UPLOAD_MB=10\r\nDATA_DIR='C:/Program Files/x'\r\n"
	if got := read(t, path); got != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
	cfg, err := LoadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" && cfg.DataDir != `C:\Program Files\x` {
		t.Errorf("공백 있는 경로를 다시 읽어야 합니다: %q", cfg.DataDir)
	}
}

func TestSetEmptyValueRemovesLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	write(t, path, "MEDIA_DIR=/x\nSERVER_PORT=8080\n")
	if err := Set(path, map[string]string{"MEDIA_DIR": ""}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); got != "SERVER_PORT=8080\n" {
		t.Errorf("got %q", got)
	}
}

func TestSetRejectsBadValuesWithoutWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	before := "SERVER_PORT=8080\n"
	write(t, path, before)
	for _, u := range []map[string]string{
		{"SERVER_PORT": "abc"},
		{"SERVER_PORT": "70000"},
		{"NOT_A_KEY": "1"},
		{"MEDIA_DIR": `a"b`},
		{"GALLERY_PORT": "8080"}, // 관리 포트와 같으면 안 됨
	} {
		if err := Set(path, u); err == nil {
			t.Errorf("%v: want error", u)
		}
	}
	if got := read(t, path); got != before {
		t.Errorf("잘못된 값이면 파일을 바꾸지 않아야 합니다: %q", got)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("임시 파일이 남으면 안 됩니다: %v", entries)
	}
}

func TestDefaultFilePath(t *testing.T) {
	p := DefaultFilePath()
	if !filepath.IsAbs(p) || filepath.Base(p) != FileName {
		t.Errorf("DefaultFilePath() = %q", p)
	}
	if runtime.GOOS == "windows" && !strings.Contains(p, `\HomeMedia\`) {
		t.Errorf("Windows 는 ProgramData\\HomeMedia 아래여야 합니다: %q", p)
	}
}

func write(t *testing.T, path, s string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

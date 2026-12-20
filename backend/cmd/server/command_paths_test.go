package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
)

// repoResolver 는 저장소 폴더에서 터미널을 연 상황을 흉내 낸다: 스크립트가 있고, py 는 내 계정 Python 을 고른다.
func repoResolver(t *testing.T) (pathResolver, string, string) {
	t.Helper()
	repo := t.TempDir()
	script := filepath.Join(repo, "backend", "tools", "autoadjust", "autoadjust.py")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	python := filepath.Join(repo, "Users", "me", "Python312", "python.exe")
	return pathResolver{
		cwd:       repo,
		lookPath:  func(p string) (string, error) { return "", errors.New("not found") },
		pythonExe: func(string) (string, error) { return python, nil },
		exists:    fileExists,
	}, script, python
}

func TestNormalizeCommandMakesPathsAbsolute(t *testing.T) {
	r, script, python := repoResolver(t)
	got, err := normalizeCommand("py backend/tools/autoadjust/autoadjust.py --fast", r)
	if err != nil {
		t.Fatal(err)
	}
	args, err := autotag.SplitCommand(got)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.ToSlash(python), filepath.ToSlash(script), "--fast"}
	if strings.Join(args, "|") != strings.Join(want, "|") {
		t.Errorf("got %q\nwant %q", args, want)
	}
}

func TestNormalizeCommandKeepsUnknownParts(t *testing.T) {
	r, _, _ := repoResolver(t)
	r.pythonExe = func(string) (string, error) { return "", errors.New("no python") }
	// Python 을 못 찾고 스크립트도 없으면 그대로 둔다 (서비스 시작 때 한 번 더 찾는다).
	got, err := normalizeCommand("py missing/x.py", r)
	if err != nil {
		t.Fatal(err)
	}
	if got != "py missing/x.py" {
		t.Errorf("got %q", got)
	}
	if _, err := normalizeCommand(`py "unclosed`, r); err == nil {
		t.Error("닫히지 않은 따옴표는 오류여야 합니다")
	}
}

func TestNormalizeCommandQuotesSpaces(t *testing.T) {
	r, _, _ := repoResolver(t)
	r.pythonExe = func(string) (string, error) {
		return filepath.Join(r.cwd, "Program Files", "Python312", "python.exe"), nil
	}
	got, err := normalizeCommand("python backend/tools/autoadjust/autoadjust.py", r)
	if err != nil {
		t.Fatal(err)
	}
	args, _ := autotag.SplitCommand(got)
	if len(args) != 2 || !strings.Contains(args[0], "Program Files") {
		t.Errorf("공백 있는 경로는 따옴표로 묶어 한 인자로 남아야 합니다: %q → %q", got, args)
	}
}

func TestConfigSetSavesAbsoluteCommand(t *testing.T) {
	h := newHarness(t)
	r, script, python := repoResolver(t)
	h.d.resolver = r
	if code := h.run(t, "config", "set", "AUTOADJUST_COMMAND=py backend/tools/autoadjust/autoadjust.py"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	vals, err := config.Read(h.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	args, _ := autotag.SplitCommand(vals["AUTOADJUST_COMMAND"])
	if len(args) != 2 || args[0] != filepath.ToSlash(python) || args[1] != filepath.ToSlash(script) {
		t.Errorf("saved %q", vals["AUTOADJUST_COMMAND"])
	}
	if !strings.Contains(h.out.String(), "AUTOADJUST_COMMAND") {
		t.Errorf("바꾼 내용을 알려줘야 합니다:\n%s", h.out)
	}
}

func TestServiceInstallFixesExistingCommandsButNotSecrets(t *testing.T) {
	h := newHarness(t)
	r, script, _ := repoResolver(t)
	h.d.resolver = r
	if err := os.MkdirAll(filepath.Dir(h.cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	const secret = "sk-secret-value"
	if err := os.WriteFile(h.cfgPath, []byte("AUTOTAG_COMMAND=py backend/tools/autoadjust/autoadjust.py\nANTHROPIC_API_KEY="+secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := h.run(t, "service", "install"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	vals, _ := config.Read(h.cfgPath)
	if !strings.Contains(vals["AUTOTAG_COMMAND"], filepath.ToSlash(script)) {
		t.Errorf("설치할 때 명령을 절대 경로로 바꿔야 합니다: %q", vals["AUTOTAG_COMMAND"])
	}
	if vals["ANTHROPIC_API_KEY"] != secret {
		t.Error("API 키는 그대로 남아야 합니다")
	}
	if strings.Contains(h.out.String()+h.errw.String(), secret) {
		t.Error("API 키를 화면에 출력하면 안 됩니다")
	}
}

func TestFindPythonPicksNewest(t *testing.T) {
	root := t.TempDir()
	for _, v := range []string{"Python39", "Python312", "Python311"} {
		p := filepath.Join(root, "Users", "me", v, "python.exe")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o755)
	}
	got := findPython([]string{filepath.Join(root, "Users", "*", "Python3*", "python.exe")})
	if filepath.Base(filepath.Dir(got)) != "Python312" {
		t.Errorf("got %q", got)
	}
	if findPython([]string{filepath.Join(root, "nope", "*.exe")}) != "" {
		t.Error("없으면 빈 문자열")
	}
}

func TestFixServiceCommands(t *testing.T) {
	root := t.TempDir()
	py := filepath.Join(root, "Python312", "python.exe")
	os.MkdirAll(filepath.Dir(py), 0o755)
	os.WriteFile(py, nil, 0o755)
	patterns := []string{filepath.Join(root, "Python3*", "python.exe")}
	notFound := func(string) (string, error) { return "", errors.New("not found") }

	t.Setenv("AUTOTAG_COMMAND", "py C:/src/clip_tagger.py")
	t.Setenv("AUTOADJUST_COMMAND", "ffmpegish -x")
	notes := fixServiceCommands(notFound, patterns)

	args, _ := autotag.SplitCommand(os.Getenv("AUTOTAG_COMMAND"))
	if len(args) != 2 || args[0] != filepath.ToSlash(py) || args[1] != "C:/src/clip_tagger.py" {
		t.Errorf("서비스가 Python 을 못 찾으면 설치 위치의 python.exe 로 바꿔야 합니다: %q", args)
	}
	if os.Getenv("AUTOADJUST_COMMAND") != "ffmpegish -x" {
		t.Error("Python 이 아닌 프로그램은 바꾸지 않아야 합니다")
	}
	if len(notes) != 2 {
		t.Errorf("로그 안내 = %q", notes)
	}

	// 이미 절대 경로면 건드리지 않는다.
	// 경로로 적은 프로그램(절대 경로, venv 같은 상대 경로)은 건드리지 않는다.
	abs := joinCommand([]string{filepath.Join(root, "py", "python.exe"), "x.py"})
	t.Setenv("AUTOTAG_COMMAND", abs)
	t.Setenv("AUTOADJUST_COMMAND", "venv/Scripts/python.exe y.py")
	if notes := fixServiceCommands(notFound, patterns); len(notes) != 0 || os.Getenv("AUTOTAG_COMMAND") != abs || os.Getenv("AUTOADJUST_COMMAND") != "venv/Scripts/python.exe y.py" {
		t.Errorf("notes=%q cmd=%q", notes, os.Getenv("AUTOTAG_COMMAND"))
	}
}

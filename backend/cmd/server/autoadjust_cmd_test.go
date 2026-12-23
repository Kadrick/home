package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/config"
	autoadjusttool "github.com/Kadrick/home/backend/tools/autoadjust"
)

func TestAutoadjustInstall(t *testing.T) {
	h, w := pythonHarness(t, "windows", map[string]string{"py": "3.12"}, map[string]string{"ANTHROPIC_API_KEY": "sk-secret"})
	h.world.installed, h.world.running = true, true
	install := func() map[string]string {
		t.Helper()
		w.runs = nil
		if code := cli([]string{"autoadjust", "install"}, h.d); code != 0 {
			t.Fatalf("exit %d: %s", code, h.errw)
		}
		vals, err := config.Read(h.cfgPath)
		if err != nil {
			t.Fatal(err)
		}
		return vals
	}

	vals := install()
	if len(w.runs) != 2 || !strings.HasPrefix(w.runs[0], "py -m venv") || !strings.Contains(w.runs[1], "pip install") {
		t.Fatalf("runs %q", w.runs)
	}
	if vals["AUTOADJUST"] != "command" || vals["AUTOADJUST_COMMAND"] != joinCommand(w.checked) || vals["AUTOADJUST_PRIOR"] != "skin-bright" {
		t.Fatalf("settings %q %q %q", vals["AUTOADJUST"], vals["AUTOADJUST_COMMAND"], vals["AUTOADJUST_PRIOR"])
	}
	if vals["ANTHROPIC_API_KEY"] != "sk-secret" || strings.Contains(h.out.String()+h.errw.String(), "sk-secret") {
		t.Fatal("secret lost or printed")
	}
	if !strings.Contains(h.out.String(), "restarted") {
		t.Fatalf("out %s", h.out)
	}

	// 웹에서 기본 성향을 "없음"으로 바꿨으면 다시 설치해도 그대로 둔다
	if err := config.Set(h.cfgPath, map[string]string{"AUTOADJUST_PRIOR": ""}); err != nil {
		t.Fatal(err)
	}
	if vals = install(); vals["AUTOADJUST_PRIOR"] != "" || len(w.runs) != 1 {
		t.Fatalf("second install: prior %q, runs %q", vals["AUTOADJUST_PRIOR"], w.runs)
	}
}

func TestAutoadjustInstallFailureKeepsSettings(t *testing.T) {
	h, w := pythonHarness(t, "linux", map[string]string{"python3": "3.12"}, map[string]string{})
	w.checkErr = errors.New("ModuleNotFoundError: x")
	if code := cli([]string{"autoadjust", "install"}, h.d); code == 0 || !strings.Contains(h.errw.String(), "ModuleNotFoundError: x") {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	vals, _ := config.Read(h.cfgPath)
	if vals["AUTOADJUST"] != "" || vals["AUTOADJUST_COMMAND"] != "" || vals["AUTOADJUST_PRIOR"] != "" {
		t.Fatalf("settings changed: %v", vals)
	}
	if code := cli([]string{"autoadjust"}, h.d); code == 0 {
		t.Fatal("needs a subcommand")
	}
}

func TestRefreshAutoadjustTool(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), config.FileName)
	dir := autoadjustDir(cfg)
	script := filepath.Join(dir, autoadjusttool.Script)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(script, []byte("old"), 0o644)
	t.Setenv("AUTOTAG_COMMAND", "")
	t.Setenv("AUTOADJUST_COMMAND", joinCommand([]string{"python", script}))
	if notes := refreshPythonTools(cfg); len(notes) != 1 || !strings.Contains(notes[0], "autoadjust") {
		t.Fatalf("notes %v", notes)
	}
	if b, _ := os.ReadFile(script); !strings.Contains(string(b), "class Engine") || !fileExists(filepath.Join(dir, "model.py")) {
		t.Fatal("script not updated")
	}
	if fileExists(autotagDir(cfg)) {
		t.Fatal("autotag is not installed, so nothing should be written for it")
	}
}

// 실행 파일에 담긴 파일만 풀어 놓고 진짜 Python 으로 배우고 추천받아 본다 (빠진 모듈이 있으면 여기서 걸린다).
func TestCheckLearnerWithEmbeddedScript(t *testing.T) {
	py := ""
	for _, name := range []string{"python3", "python"} {
		if exec.Command(name, "-c", "import numpy, PIL").Run() == nil {
			py = name
			break
		}
	}
	if py == "" {
		t.Skip("Python with NumPy and Pillow is not here")
	}
	dir := t.TempDir()
	if _, err := autoadjusttool.Write(dir); err != nil {
		t.Fatal(err)
	}
	if err := checkLearner([]string{py, filepath.Join(dir, autoadjusttool.Script)}); err != nil {
		t.Fatal(err)
	}
	// 파일이 빠지면 Python 이 남긴 이유까지 보여준다
	os.Remove(filepath.Join(dir, "color.py"))
	if err := checkLearner([]string{py, filepath.Join(dir, autoadjusttool.Script)}); err == nil || !strings.Contains(err.Error(), "No module named 'color'") {
		t.Fatalf("err = %v", err)
	}
}

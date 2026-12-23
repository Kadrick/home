package main

import (
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
	"time"
)

// 설치하고 GPU 용으로 바꾼 뒤에는 예전 CPU 용 환경만 지울 수 있다.
func TestAIFilesAfterGPUSetup(t *testing.T) {
	g, _, _ := gpuSetupHarness(t)
	if err := g.Start(); err != nil {
		t.Fatal(err)
	}
	dir := autotagDir(g.configPath)
	for _, env := range []string{cpuEnv, gpuEnv} {
		os.MkdirAll(filepath.Join(dir, env), 0o755)
		os.WriteFile(filepath.Join(dir, env, "pyvenv.cfg"), []byte("version = 3.12.1\n"), 0o644)
	}
	old := time.Now().Add(-time.Hour)
	filepath.WalkDir(dir, func(p string, _ os.DirEntry, _ error) error { return os.Chtimes(p, old, old) })

	busy := false
	c := newAIFiles(g.configPath, func(string) string { return "" }, func() bool { return busy }, slog.New(slog.DiscardHandler))
	state := func() (removable []string) {
		items, err := c.List()
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			// 가짜 환경이라 Python 이 없어 모두 고장으로 보인다. 쓰는지만 본다.
			if !it.Used {
				removable = append(removable, it.ID)
			}
		}
		return removable
	}
	if got := state(); !slices.Equal(got, []string{"autotag/venv"}) {
		t.Errorf("안 쓰는 것 = %v", got)
	}
	// 설정 파일만 바뀌고 서버는 아직 예전 환경으로 돌고 있으면 둘 다 쓰는 것이다.
	c = newAIFiles(g.configPath, func(k string) string {
		if k == "AUTOTAG_COMMAND" {
			return joinCommand([]string{venvPython(dir), "x.py"})
		}
		return ""
	}, func() bool { return busy }, slog.New(slog.DiscardHandler))
	if got := state(); len(got) != 0 {
		t.Errorf("안 쓰는 것 = %v", got)
	}
	if newAIFiles("", os.Getenv, nil, nil) != nil {
		t.Error("개발용 실행에서는 꺼져 있어야 한다")
	}
}

func TestEnvWorks(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 이 없다")
	}
	venv := filepath.Join(t.TempDir(), "venv")
	if envWorks(venv) {
		t.Error("없는 환경")
	}
	if out, err := exec.Command(py, "-m", "venv", "--without-pip", venv).CombinedOutput(); err != nil {
		t.Skipf("venv: %v %s", err, out)
	}
	if !envWorks(venv) {
		t.Error("멀쩡한 환경")
	}
}

// 웹에서 "안 씀"으로 보이는 모델과 프로그램이 실제로 읽는 모델이 어긋나지 않게 한다.
func TestCutoutModelsMatchScript(t *testing.T) {
	src, err := os.ReadFile(filepath.FromSlash("../../tools/cutout/cutout.py"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range regexp.MustCompile(`"file": "([^"]+)"`).FindAllSubmatch(src, -1) {
		names = append(names, string(m[1]))
	}
	if !slices.Equal(names, cutoutModels) {
		t.Errorf("cutout.py = %v, Go = %v", names, cutoutModels)
	}
}

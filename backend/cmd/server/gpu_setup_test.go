package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/config"
	autotagtool "github.com/Kadrick/home/backend/tools/autotag"
)

// gpuSetupHarness 는 CPU 용으로 설치가 끝난 PC 다. 설치는 Start 안에서 바로 끝난다.
func gpuSetupHarness(t *testing.T) (g *gpuSetup, w *fakePythonWorld, restarts *int) {
	t.Helper()
	h, w := pythonHarness(t, "linux", map[string]string{"python3": "3.12"}, map[string]string{})
	if code := cli([]string{"autotag", "install", "--device", "cpu"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	w.runs, w.card = nil, &testCard
	restarts = new(int)
	return &gpuSetup{
		ctx: context.Background(), configPath: h.cfgPath, restart: func() { *restarts++ },
		card: func() *aidevice.Card { return w.card }, log: slog.New(slog.DiscardHandler),
		start: func(fn func()) { fn() },
		tools: func(_ context.Context, out io.Writer) pythonTools {
			tools := w.tools("linux")
			run := tools.run
			tools.run = func(d deps, name string, args ...string) error {
				io.WriteString(out, "Collecting x\n")
				return run(d, name, args...)
			}
			return tools
		},
		freeBytes: func(string) (uint64, error) { return 1 << 40, nil },
	}, w, restarts
}

func TestGPUSetup(t *testing.T) {
	g, w, restarts := gpuSetupHarness(t)
	if !g.Available() {
		t.Fatal("버튼이 보여야 합니다")
	}
	if err := g.Start(); err != nil {
		t.Fatal(err)
	}
	// 쓰던 환경의 Python 으로 새 환경을 만들고, 모델은 다시 받지 않는다
	dir := autotagDir(g.configPath)
	if len(w.runs) != 3 || !strings.HasPrefix(w.runs[0], venvPython(dir)+" -m venv") || !strings.Contains(w.runs[1], "--index-url") {
		t.Fatalf("runs %q", w.runs)
	}
	vals, _ := config.Read(g.configPath)
	want := joinCommand([]string{envPython(filepath.Join(dir, gpuEnv)), filepath.Join(dir, autotagtool.Script), "--model", filepath.Join(dir, "model")})
	if vals["AUTOTAG_COMMAND"] != want || vals["AUTOTAG_DEVICE"] != "auto" {
		t.Fatalf("settings %v", vals)
	}
	if st := g.Status(); *restarts != 1 || !st.Running || st.Step != 5 {
		t.Fatalf("restarts %d, status %+v", *restarts, st)
	}
	if err := g.Start(); !errors.Is(err, aidevice.ErrRunning) {
		t.Fatalf("err = %v", err)
	}
}

func TestGPUSetupFailureKeepsSettings(t *testing.T) {
	g, w, restarts := gpuSetupHarness(t)
	before, _ := config.Read(g.configPath)
	w.noCUDA = true
	if err := g.Start(); err != nil {
		t.Fatal(err)
	}
	after, _ := config.Read(g.configPath)
	if after["AUTOTAG_COMMAND"] != before["AUTOTAG_COMMAND"] || after["AUTOTAG_DEVICE"] != "cpu" || *restarts != 0 {
		t.Fatalf("settings %v, restarts %d", after, *restarts)
	}
	if st := g.Status(); st.Running || !strings.Contains(st.Error, "could not use the GPU") {
		t.Fatalf("status %+v", st)
	}
}

func TestGPUSetupRefuses(t *testing.T) {
	g, w, _ := gpuSetupHarness(t)
	g.freeBytes = func(string) (uint64, error) { return 1 << 30, nil }
	if err := g.Start(); !errors.Is(err, aidevice.ErrDiskSpace) {
		t.Errorf("err = %v", err)
	}
	w.card = nil
	if err := g.Start(); !errors.Is(err, aidevice.ErrNoCard) || g.Available() {
		t.Errorf("err = %v", err)
	}
	// 직접 정한 다른 프로그램은 건드리지 않는다
	if err := config.Set(g.configPath, map[string]string{"AUTOTAG_COMMAND": "python /my/tagger.py"}); err != nil {
		t.Fatal(err)
	}
	if err := g.Start(); !errors.Is(err, aidevice.ErrNotInstalled) {
		t.Errorf("err = %v", err)
	}
	if len(w.runs) != 0 {
		t.Errorf("runs %q", w.runs)
	}
}

func TestLineLogKeepsPipError(t *testing.T) {
	l := &lineLog{log: slog.New(slog.DiscardHandler)}
	io.WriteString(l, "Collecting torch\r\nERROR: No matching dist")
	io.WriteString(l, "ribution found for torch\n[notice] update pip\n")
	if got := l.lastError(); got != "ERROR: No matching distribution found for torch" {
		t.Errorf("got %q", got)
	}
}

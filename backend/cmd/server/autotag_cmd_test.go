package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/cutout"
	autotagtool "github.com/Kadrick/home/backend/tools/autotag"
)

// fakePythonWorld 는 Python·winget 대신 부른 명령만 기록하고, venv 와 모델 파일을 만든 척한다.
type fakePythonWorld struct {
	pythons  map[string]string // 실행 파일 → 버전
	runs     []string
	failOn   string // 이 글자가 든 명령은 실패
	checkErr error
	checked  []string
	// cutterFails 는 인물 분리 시험이 처음 몇 번 실패할지다 (큰 모델이 메모리가 모자란 경우).
	cutterFails int
	card        *aidevice.Card
	noCUDA      bool // GPU 용을 설치해도 GPU 에서 돌지 않는다
}

func (w *fakePythonWorld) tools(goos string) pythonTools {
	return pythonTools{
		goos: goos,
		run: func(d deps, name string, args ...string) error {
			line := strings.Join(append([]string{name}, args...), " ")
			w.runs = append(w.runs, line)
			if w.failOn != "" && strings.Contains(line, w.failOn) {
				return errors.New("exit status 1")
			}
			switch {
			case name == "winget":
				w.pythons["py"] = "3.12"
			case slices.Contains(args, "venv"):
				w.pythons[envPython(args[len(args)-1])] = "3.12"
			case slices.Contains(args, "--kind"): // 인물 분리 모델
			case slices.Contains(args, "--download"):
				model := args[len(args)-1]
				os.MkdirAll(model, 0o755)
				return os.WriteFile(filepath.Join(model, "tokenizer_config.json"), nil, 0o644)
			}
			return nil
		},
		pythonVersion: func(exe string) (string, error) {
			if v, ok := w.pythons[exe]; ok {
				return v, nil
			}
			return "", os.ErrNotExist
		},
		checkTagger: func(args []string, gpu bool) error {
			w.checked = args
			if gpu && w.noCUDA {
				return errors.New("it could not use the GPU (no_gpu)")
			}
			return w.checkErr
		},
		card:          func() *aidevice.Card { return w.card },
		checkAdjuster: func(args []string) error { w.checked = args; return w.checkErr },
		checkCutter: func(args []string) (cutout.Runtime, error) {
			w.checked = args
			if w.cutterFails > 0 {
				w.cutterFails--
				return cutout.Runtime{}, errors.New("cutout process exited")
			}
			return cutout.Runtime{Device: "dml"}, w.checkErr
		},
	}
}

func pythonHarness(t *testing.T, goos string, pythons map[string]string, settings map[string]string) (*harness, *fakePythonWorld) {
	t.Helper()
	h := newHarness(t)
	w := &fakePythonWorld{pythons: pythons}
	h.d.python = w.tools(goos)
	if err := os.MkdirAll(filepath.Dir(h.cfgPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := config.Set(h.cfgPath, settings); err != nil {
		t.Fatal(err)
	}
	return h, w
}

func TestAutotagInstall(t *testing.T) {
	h, w := pythonHarness(t, "windows", map[string]string{"py": "3.9"}, map[string]string{"AUTOTAG_ANALYZERS": "claude", "ANTHROPIC_API_KEY": "sk-secret"})
	if code := cli([]string{"autotag", "install"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	dir := autotagDir(h.cfgPath)
	// py 3.9 는 오래돼서 winget 으로 새로 설치한 뒤 venv → pip → 모델 순서
	if len(w.runs) != 4 || !strings.HasPrefix(w.runs[0], "winget install") || !strings.HasPrefix(w.runs[1], "py -m venv") ||
		!strings.Contains(w.runs[2], "pip install") || !strings.Contains(w.runs[3], "--download") {
		t.Fatalf("runs %q", w.runs)
	}
	if !fileExists(filepath.Join(dir, autotagtool.Script)) || !fileExists(filepath.Join(dir, "learn.py")) {
		t.Fatal("scripts not written")
	}
	vals, err := config.Read(h.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if vals["AUTOTAG_ANALYZERS"] != "claude,command" || vals["ANTHROPIC_API_KEY"] != "sk-secret" {
		t.Fatalf("settings: analyzers %q", vals["AUTOTAG_ANALYZERS"])
	}
	if vals["AUTOTAG_COMMAND"] != joinCommand(w.checked) || !strings.Contains(vals["AUTOTAG_COMMAND"], "--model") {
		t.Fatalf("command %q", vals["AUTOTAG_COMMAND"])
	}
	if strings.Contains(h.out.String()+h.errw.String(), "sk-secret") {
		t.Fatal("secret printed")
	}

	// 다시 실행하면 받은 것은 건너뛰고 라이브러리만 확인한다
	w.runs = nil
	if code := cli([]string{"autotag", "install"}, h.d); code != 0 {
		t.Fatalf("second run: %s", h.errw)
	}
	if len(w.runs) != 1 || !strings.Contains(w.runs[0], "pip install") {
		t.Fatalf("second runs %q", w.runs)
	}
}

func TestAutotagInstallRestartsRunningService(t *testing.T) {
	h, _ := pythonHarness(t, "linux", map[string]string{"python3": "3.12"}, map[string]string{})
	h.world.installed, h.world.running = true, true
	if code := cli([]string{"autotag", "install"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if !strings.Contains(h.out.String(), "restarted") {
		t.Fatalf("out %s", h.out)
	}
}

func TestAutotagInstallFailureKeepsSettings(t *testing.T) {
	for name, tc := range map[string]struct {
		pythons  map[string]string
		failOn   string
		checkErr error
		want     string
	}{
		"no python":     {map[string]string{}, "", nil, "Python 3.10"},
		"pip fails":     {map[string]string{"python3": "3.12"}, "-m pip", nil, "install the libraries"},
		"model blocked": {map[string]string{"python3": "3.12"}, "--download", nil, "download the model"},
		"check fails":   {map[string]string{"python3": "3.12"}, "", errors.New("ImportError: x"), "ImportError: x"},
	} {
		t.Run(name, func(t *testing.T) {
			h, w := pythonHarness(t, "linux", tc.pythons, map[string]string{"AUTOTAG_ANALYZERS": "builtin"})
			w.failOn, w.checkErr = tc.failOn, tc.checkErr
			if code := cli([]string{"autotag", "install"}, h.d); code == 0 || !strings.Contains(h.errw.String(), tc.want) {
				t.Fatalf("exit %d: %s", code, h.errw)
			}
			vals, _ := config.Read(h.cfgPath)
			if vals["AUTOTAG_ANALYZERS"] != "builtin" || vals["AUTOTAG_COMMAND"] != "" {
				t.Fatalf("settings changed: %v", vals)
			}
		})
	}
	// 서비스 설치 전이면 먼저 할 일을 알려준다
	h := newHarness(t)
	if code := cli([]string{"autotag", "install"}, h.d); code == 0 || !strings.Contains(h.errw.String(), "service install") {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
}

func TestRefreshAutotagTool(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), config.FileName)
	dir := autotagDir(cfg)
	script := filepath.Join(dir, autotagtool.Script)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(script, []byte("old"), 0o644)

	t.Setenv("AUTOTAG_COMMAND", "python /somewhere/else/clip_tagger.py")
	if notes := refreshPythonTools(cfg); notes != nil {
		t.Fatalf("should not touch other programs: %v", notes)
	}
	if b, _ := os.ReadFile(script); string(b) != "old" {
		t.Fatal("script changed")
	}

	t.Setenv("AUTOTAG_COMMAND", joinCommand([]string{"python", script, "--model", "x"}))
	if notes := refreshPythonTools(cfg); len(notes) != 1 {
		t.Fatalf("notes %v", notes)
	}
	if b, _ := os.ReadFile(script); !strings.Contains(string(b), "class Tagger") || !fileExists(filepath.Join(dir, "learn.py")) {
		t.Fatal("script not updated")
	}
	if notes := refreshPythonTools(cfg); notes != nil {
		t.Fatalf("already up to date: %v", notes)
	}
}

var testCard = aidevice.Card{Name: "NVIDIA GeForce RTX 4070 Ti SUPER", MemoryMB: 16376, Driver: "591.44"}

func TestAutotagInstallGPU(t *testing.T) {
	h, w := pythonHarness(t, "windows", map[string]string{"py": "3.12"}, map[string]string{})
	w.card = &testCard
	if code := cli([]string{"autotag", "install"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	// 새 환경에 GPU 용 PyTorch 를 먼저 설치하고, 나머지를 설치한다
	if len(w.runs) != 4 || !strings.HasSuffix(w.runs[0], gpuEnv) ||
		!strings.Contains(w.runs[1], "torch --index-url https://download.pytorch.org/whl/cu130") || !strings.Contains(w.runs[2], "requirements.txt") {
		t.Fatalf("runs %q", w.runs)
	}
	vals, _ := config.Read(h.cfgPath)
	if !strings.Contains(vals["AUTOTAG_COMMAND"], "/"+gpuEnv+"/") || vals["AUTOTAG_DEVICE"] != "" {
		t.Fatalf("settings %v", vals)
	}
}

func TestAutotagInstallGPUFallsBackToCPU(t *testing.T) {
	h, w := pythonHarness(t, "linux", map[string]string{"python3": "3.12"}, map[string]string{})
	w.card, w.noCUDA = &testCard, true
	if code := cli([]string{"autotag", "install"}, h.d); code != 0 || !strings.Contains(h.out.String(), "CPU version instead") {
		t.Fatalf("exit %d: %s%s", code, h.out, h.errw)
	}
	vals, _ := config.Read(h.cfgPath)
	if !strings.Contains(vals["AUTOTAG_COMMAND"], "/"+cpuEnv+"/") {
		t.Fatalf("settings %v", vals)
	}

	// GPU 를 꼭 집어 시켰으면 CPU 로 바꾸지 않고 실패한다
	if code := cli([]string{"autotag", "install", "--device", "gpu"}, h.d); code == 0 || !strings.Contains(h.errw.String(), "could not use the GPU") {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	w.card = nil
	h.errw.Reset()
	if code := cli([]string{"autotag", "install", "--device", "gpu"}, h.d); code == 0 || !strings.Contains(h.errw.String(), "no NVIDIA GPU") {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
}

func TestAutotagInstallCPUChoice(t *testing.T) {
	h, w := pythonHarness(t, "linux", map[string]string{"python3": "3.12"}, map[string]string{})
	w.card = &testCard
	for _, args := range [][]string{{"--device", "cpu"}, nil} { // 두 번째는 저장된 cpu 선택을 따른다
		if code := cli(append([]string{"autotag", "install"}, args...), h.d); code != 0 {
			t.Fatalf("exit %d: %s", code, h.errw)
		}
		vals, _ := config.Read(h.cfgPath)
		if vals["AUTOTAG_DEVICE"] != "cpu" || strings.Contains(vals["AUTOTAG_COMMAND"], gpuEnv) {
			t.Fatalf("settings %v", vals)
		}
	}
}

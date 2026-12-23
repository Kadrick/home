package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/config"
	cutouttool "github.com/Kadrick/home/backend/tools/cutout"
)

func TestCutoutInstall(t *testing.T) {
	h, w := pythonHarness(t, "windows", map[string]string{"py": "3.12"}, map[string]string{"ANTHROPIC_API_KEY": "sk-secret"})
	h.world.installed, h.world.running = true, true
	if code := cli([]string{"cutout", "install"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if len(w.runs) != 3 || !strings.Contains(w.runs[2], "--kind auto --download") {
		t.Fatalf("runs %q", w.runs)
	}
	vals, err := config.Read(h.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if vals["CUTOUT_COMMAND"] != joinCommand(w.checked) || vals["ANTHROPIC_API_KEY"] != "sk-secret" {
		t.Fatalf("CUTOUT_COMMAND = %q", vals["CUTOUT_COMMAND"])
	}
	if out := h.out.String(); !strings.Contains(out, "restarted") || !strings.Contains(out, "GPU") || strings.Contains(out, "sk-secret") {
		t.Fatalf("out %s", out)
	}
}

// 큰 모델이 메모리 때문에 죽으면 가벼운 모델로 바꿔 설치한다.
func TestCutoutInstallFallsBackToLightModel(t *testing.T) {
	h, w := pythonHarness(t, "linux", map[string]string{"python3": "3.12"}, map[string]string{})
	w.cutterFails = 1
	if code := cli([]string{"cutout", "install"}, h.d); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if last := w.runs[len(w.runs)-1]; !strings.Contains(last, "--kind isnet") {
		t.Fatalf("runs %q", w.runs)
	}
	if vals, _ := config.Read(h.cfgPath); vals["CUTOUT_COMMAND"] == "" {
		t.Fatal("not turned on")
	}
}

func TestCutoutInstallFailureKeepsSettings(t *testing.T) {
	h, w := pythonHarness(t, "linux", map[string]string{"python3": "3.12"}, map[string]string{})
	w.checkErr = errors.New("ModuleNotFoundError: x")
	if code := cli([]string{"cutout", "install"}, h.d); code == 0 || !strings.Contains(h.errw.String(), "ModuleNotFoundError: x") {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if vals, _ := config.Read(h.cfgPath); vals["CUTOUT_COMMAND"] != "" {
		t.Fatalf("settings changed: %v", vals)
	}
	if code := cli([]string{"cutout", "install", "--model", "huge"}, h.d); code == 0 {
		t.Fatal("unknown model")
	}
	if code := cli([]string{"cutout"}, h.d); code == 0 {
		t.Fatal("needs a subcommand")
	}
}

func TestRefreshCutoutTool(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), config.FileName)
	script := filepath.Join(cutoutDir(cfg), cutouttool.Script)
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(script, []byte("old"), 0o644)
	t.Setenv("AUTOTAG_COMMAND", "")
	t.Setenv("AUTOADJUST_COMMAND", "")
	t.Setenv("CUTOUT_COMMAND", joinCommand([]string{"python", script, "--model", "x"}))
	if notes := refreshPythonTools(cfg); len(notes) != 1 || !strings.Contains(notes[0], "cutout") {
		t.Fatalf("notes %v", notes)
	}
	if b, _ := os.ReadFile(script); !strings.Contains(string(b), "class Cutter") {
		t.Fatal("script not updated")
	}
}

// makeTinyModel 은 진짜 모델과 이름·입출력이 같은 아주 작은 ONNX 파일을 만든다 (밝은 곳을 인물로 본다).
const makeTinyModel = `
import sys, onnx
from onnx import helper as h, TensorProto as T
g = h.make_graph([h.make_node("ReduceMean", ["x"], ["y"], axes=[1], keepdims=1)], "g",
    [h.make_tensor_value_info("x", T.FLOAT, [1, 3, 1024, 1024])], [h.make_tensor_value_info("y", T.FLOAT, [1, 1, 1024, 1024])])
onnx.save(h.make_model(g, opset_imports=[h.make_opsetid("", 13)], ir_version=8), sys.argv[1])
`

// 실행 파일에 담긴 스크립트를 진짜 Python·ONNX Runtime 으로 띄워 본다.
func TestCheckCutoutWithEmbeddedScript(t *testing.T) {
	if exec.Command("python3", "-c", "import numpy, PIL, onnxruntime, onnx").Run() != nil {
		t.Skip("Python with ONNX Runtime is not here")
	}
	dir := t.TempDir()
	if _, err := cutouttool.Write(dir); err != nil {
		t.Fatal(err)
	}
	model := filepath.Join(dir, "model")
	os.MkdirAll(model, 0o755)
	command := []string{"python3", filepath.Join(dir, cutouttool.Script), "--model", model}
	if _, err := checkCutout(command); err == nil || !strings.Contains(err.Error(), "no model") {
		t.Fatalf("err = %v", err)
	}
	if out, err := exec.Command("python3", "-c", makeTinyModel, filepath.Join(model, "isnet-general-use.onnx")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if runtime, err := checkCutout(command); err != nil || runtime.Device == "" {
		t.Fatal(runtime, err)
	}
}

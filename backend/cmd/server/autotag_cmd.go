package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/kardianos/service"

	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
	autotagtool "github.com/Kadrick/home/backend/tools/autotag"
)

// autotagDir 는 이 PC 의 AI(CLIP) 분석기를 설치하는 폴더다: 스크립트, venv(Python 환경), model.
func autotagDir(configPath string) string {
	return filepath.Join(config.DataBase(configPath), "autotag")
}

func venvPython(dir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, "venv", "Scripts", "python.exe")
	}
	return filepath.Join(dir, "venv", "bin", "python")
}

// autotagTools 는 설치 명령이 바깥 프로그램과 닿는 부분이다. 테스트에서 바꿔 끼운다.
type autotagTools struct {
	// run 은 프로그램을 끝날 때까지 실행한다 (출력은 터미널로).
	run func(d deps, name string, args ...string) error
	// pythonVersion 은 "3.12" 같은 버전이다. 실행할 수 없으면 오류.
	pythonVersion func(exe string) (string, error)
	// check 는 설치한 분석기로 시험 사진 한 장을 분석해 본다.
	check func(args []string) error
	// searchDirs 는 PATH 에 없는 Python 을 찾아볼 위치다.
	searchDirs []string
	goos       string
}

func defaultAutotagTools() autotagTools {
	return autotagTools{
		run: func(d deps, name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = d.stdout, d.stderr
			return cmd.Run()
		},
		pythonVersion: func(exe string) (string, error) {
			out, err := exec.Command(exe, "-c", "import sys; print('%d.%d' % sys.version_info[:2])").Output()
			return strings.TrimSpace(string(out)), err
		},
		check:      checkAnalyzer,
		searchDirs: pythonSearchDirs(),
		goos:       runtime.GOOS,
	}
}

func cmdAutotag(args []string, d deps) error {
	fs := flag.NewFlagSet("autotag", flag.ContinueOnError)
	cfgPath := fs.String("config", d.configPath, "")
	python := fs.String("python", "", "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 || rest[0] != "install" {
		return usageError{msg: "usage: home autotag install [--python FILE]"}
	}
	abs, err := filepath.Abs(*cfgPath)
	if err != nil {
		return err
	}
	return autotagInstall(d, abs, *python)
}

// autotagInstall 은 이 PC 에서 도는 AI 분석기를 설치하고 켠다. 몇 번을 다시 실행해도 되고,
// 이미 끝난 단계는 건너뛴다. 시험 분석까지 되어야만 설정을 바꾸므로, 중간에 실패해도 서버는 그대로다.
func autotagInstall(d deps, configPath, python string) error {
	vals, err := config.Read(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("no settings file at %s: run \"home service install\" first", configPath)
	}
	if err != nil {
		return adminHint(err)
	}
	// 오래 걸리는 내려받기 전에 권한부터 확인한다 (내용은 그대로 다시 쓴다).
	if err := config.Set(configPath, map[string]string{}); err != nil {
		return adminHint(err)
	}
	dir := autotagDir(configPath)
	if _, err := autotagtool.Write(dir); err != nil {
		return adminHint(err)
	}

	py := venvPython(dir)
	if _, err := d.autotag.pythonVersion(py); err != nil {
		base, err := choosePython(d, python)
		if err != nil {
			return err
		}
		fmt.Fprintf(d.stdout, "[1/4] Creating a Python environment with %s\n", base)
		if err := d.autotag.run(d, base, "-m", "venv", "--clear", filepath.Join(dir, "venv")); err != nil {
			return fmt.Errorf("create the Python environment: %w", err)
		}
	} else {
		fmt.Fprintln(d.stdout, "[1/4] Python environment: already there")
	}

	fmt.Fprintln(d.stdout, "[2/4] Installing PyTorch and CLIP libraries (over 1 GB, can take several minutes)")
	if err := d.autotag.run(d, py, "-m", "pip", "install", "--disable-pip-version-check", "-r", filepath.Join(dir, "requirements.txt")); err != nil {
		return fmt.Errorf("install the libraries: %w", err)
	}

	model := filepath.Join(dir, "model")
	script := filepath.Join(dir, autotagtool.Script)
	// tokenizer_config.json 은 내려받기의 마지막에 쓰인다. 있으면 끝까지 받은 것이다.
	if fileExists(filepath.Join(model, "tokenizer_config.json")) {
		fmt.Fprintln(d.stdout, "[3/4] AI model: already there")
	} else {
		fmt.Fprintln(d.stdout, "[3/4] Downloading the AI model (about 600 MB)")
		if err := d.autotag.run(d, py, script, "--download", model); err != nil {
			return fmt.Errorf("download the model: %w", err)
		}
	}

	command := []string{py, script, "--model", model}
	fmt.Fprintln(d.stdout, "[4/4] Trying it on a test picture")
	if err := d.autotag.check(command); err != nil {
		return fmt.Errorf("the analyzer does not work yet, settings were not changed: %w", err)
	}
	updates := map[string]string{
		"AUTOTAG_COMMAND":   joinCommand(command),
		"AUTOTAG_ANALYZERS": withCommand(vals["AUTOTAG_ANALYZERS"]),
	}
	if err := config.Set(configPath, updates); err != nil {
		return adminHint(err)
	}

	svc, err := d.newService(configPath, "")
	if err != nil {
		return err
	}
	if st, err := svc.Status(); err == nil && st == service.StatusRunning {
		if err := svc.Restart(); err != nil {
			return adminHint(fmt.Errorf("installed, but could not restart the service: %w", err))
		}
		fmt.Fprintln(d.stdout, "\nDone. The service was restarted and new photos are tagged by the AI on this PC.")
	} else {
		fmt.Fprintln(d.stdout, "\nDone. Start the service to use it: home service start")
	}
	fmt.Fprintln(d.stdout, "For photos you already uploaded, open the Server page and press \"Analyze all photos again\" (전체 다시 분석).")
	return nil
}

// withCommand 는 분석기 목록에 command 를 더한다. 비었거나 꺼져 있으면 builtin,command.
func withCommand(spec string) string {
	var names []string
	for _, n := range strings.Split(strings.ToLower(spec), ",") {
		if n = strings.TrimSpace(n); n != "" && n != "off" && n != "none" {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		names = []string{"builtin"}
	}
	if !slices.Contains(names, "command") {
		names = append(names, "command")
	}
	return strings.Join(names, ",")
}

// choosePython 은 venv 를 만들 Python(3.10 이상)을 찾는다. Windows 에 없으면 winget 으로 설치한다.
func choosePython(d deps, given string) (string, error) {
	if given != "" {
		if err := pythonOK(d, given); err != nil {
			return "", fmt.Errorf("--python %s: %w", given, err)
		}
		return given, nil
	}
	find := func() string {
		candidates := []string{"python3", "python"}
		if d.autotag.goos == "windows" {
			candidates = []string{"py", "python"}
		}
		if p := findPython(d.autotag.searchDirs); p != "" {
			candidates = append(candidates, p)
		}
		for _, c := range candidates {
			if pythonOK(d, c) == nil {
				return c
			}
		}
		return ""
	}
	if p := find(); p != "" {
		return p, nil
	}
	if d.autotag.goos != "windows" {
		return "", errors.New("Python 3.10 or newer is needed: install python3 and python3-venv, then run this again")
	}
	fmt.Fprintln(d.stdout, "Python was not found, installing it with winget")
	err := d.autotag.run(d, "winget", "install", "-e", "--id", "Python.Python.3.12",
		"--accept-package-agreements", "--accept-source-agreements")
	if p := find(); p != "" {
		return p, nil
	}
	msg := "Python 3.10 or newer is needed: install it from https://www.python.org/downloads/ and run this again"
	if err != nil {
		return "", fmt.Errorf("%s (winget: %w)", msg, err)
	}
	return "", errors.New(msg)
}

func pythonOK(d deps, exe string) error {
	v, err := d.autotag.pythonVersion(exe)
	if err != nil {
		return err
	}
	var major, minor int
	if _, err := fmt.Sscanf(v, "%d.%d", &major, &minor); err != nil {
		return fmt.Errorf("unknown version %q", v)
	}
	if major != 3 || minor < 10 {
		return fmt.Errorf("version %s is too old (3.10 or newer is needed)", v)
	}
	return nil
}

// checkAnalyzer 는 서버가 쓰는 방식 그대로 분석기를 띄워 작은 사진 하나를 분석해 본다.
func checkAnalyzer(args []string) error {
	tmp, err := os.MkdirTemp("", "home-autotag-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for y := range 240 {
		for x := range 320 {
			img.Set(x, y, color.RGBA{uint8(x / 2), 140, uint8(255 - y), 255})
		}
	}
	path := filepath.Join(tmp, "test.jpg")
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := errors.Join(jpeg.Encode(f, img, nil), f.Close()); err != nil {
		return err
	}
	c := &autotag.Command{Args: args, Timeout: 5 * time.Minute, Env: []string{
		"AUTOTAG_MODEL_PATH=" + filepath.Join(tmp, "learned.json"), "PYTHONIOENCODING=utf-8",
	}}
	defer c.Close()
	labels, err := c.Analyze(context.Background(), autotag.Image{Path: path, MimeType: "image/jpeg"})
	if err != nil {
		return err
	}
	if len(labels) == 0 {
		return errors.New("it returned no tags")
	}
	_, err = c.LearnStatus(context.Background())
	return err
}

// refreshAutotagTool 은 AUTOTAG_COMMAND 가 설치 폴더의 스크립트를 쓰고 있으면 이 실행 파일에 든 것으로 바꾼다.
// 웹에서 서버를 업데이트하면 분석기도 함께 새 버전이 된다. 직접 둔 다른 스크립트는 건드리지 않는다.
func refreshAutotagTool(configPath string) []string {
	dir := autotagDir(configPath)
	args, err := autotag.SplitCommand(os.Getenv("AUTOTAG_COMMAND"))
	if err != nil || !slices.ContainsFunc(args, func(a string) bool {
		return samePath(filepath.FromSlash(a), filepath.Join(dir, autotagtool.Script))
	}) {
		return nil
	}
	changed, err := autotagtool.Write(dir)
	if err != nil {
		return []string{"could not update the autotag program: " + err.Error()}
	}
	if changed {
		return []string{"updated the autotag program in " + filepath.ToSlash(dir)}
	}
	return nil
}

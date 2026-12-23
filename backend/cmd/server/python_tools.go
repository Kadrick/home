package main

import (
	"errors"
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

	"github.com/kardianos/service"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/cutout"
	autoadjusttool "github.com/Kadrick/home/backend/tools/autoadjust"
	autotagtool "github.com/Kadrick/home/backend/tools/autotag"
	cutouttool "github.com/Kadrick/home/backend/tools/cutout"
)

// 이 파일은 home autotag·autoadjust·cutout install 이 같이 쓰는 부분이다:
// Python 찾기, 전용 환경(venv) 만들기, 서비스 다시 시작, 서버 업데이트 때 스크립트 바꾸기.

// 설치 폴더 안의 Python 환경 이름. GPU 용은 따로 만들어 시험까지 끝난 뒤에 바꿔 쓴다. 그래서 큰 파일을
// 받는 동안에도 지금 쓰는 환경은 그대로 돌고, 중간에 실패해도 망가지지 않는다.
const (
	cpuEnv = "venv"
	gpuEnv = "venv-gpu"
)

func envPython(venv string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venv, "Scripts", "python.exe")
	}
	return filepath.Join(venv, "bin", "python")
}

func venvPython(dir string) string { return envPython(filepath.Join(dir, cpuEnv)) }

// pythonTools 는 설치 명령이 바깥 프로그램과 닿는 부분이다. 테스트에서 바꿔 끼운다.
type pythonTools struct {
	// run 은 프로그램을 끝날 때까지 실행한다 (출력은 터미널로).
	run func(d deps, name string, args ...string) error
	// pythonVersion 은 "3.12" 같은 버전이다. 실행할 수 없으면 오류.
	pythonVersion func(exe string) (string, error)
	// checkTagger 는 설치한 분석기로 시험 사진 한 장을 분석해 본다. gpu 면 정말 GPU 에서 돌아야 성공이다.
	checkTagger func(args []string, gpu bool) error
	// checkAdjuster 는 설치한 보정 학습기로 시험 사진을 배우고 추천받아 본다.
	checkAdjuster func(args []string) error
	// checkCutter 는 설치한 인물 분리 프로그램으로 시험 사진을 나눠 본다.
	checkCutter func(args []string) (cutout.Runtime, error)
	// searchDirs 는 PATH 에 없는 Python 을 찾아볼 위치다.
	searchDirs []string
	goos       string
	// card 는 이 PC 의 NVIDIA 그래픽카드다. 없으면 nil.
	card func() *aidevice.Card
	// onStep 은 단계가 바뀔 때마다 부른다 (웹 화면의 진행 표시). nil 이어도 된다.
	onStep func(n int)
}

// step 은 설치 단계를 터미널과 화면에 알린다.
func (d deps) step(n, total int, format string, args ...any) {
	fmt.Fprintf(d.stdout, "[%d/%d] %s\n", n, total, fmt.Sprintf(format, args...))
	if d.python.onStep != nil {
		d.python.onStep(n)
	}
}

func defaultPythonTools() pythonTools {
	return pythonTools{
		run: func(d deps, name string, args ...string) error {
			cmd := exec.Command(name, args...)
			cmd.Stdout, cmd.Stderr = d.stdout, d.stderr
			return cmd.Run()
		},
		pythonVersion: func(exe string) (string, error) {
			out, err := exec.Command(exe, "-c", "import sys; print('%d.%d' % sys.version_info[:2])").Output()
			return strings.TrimSpace(string(out)), err
		},
		checkTagger:   checkAnalyzer,
		checkAdjuster: checkLearner,
		checkCutter:   checkCutout,
		searchDirs:    pythonSearchDirs(),
		goos:          runtime.GOOS,
		card:          aidevice.Detect,
	}
}

// pythonToolSettings 는 설치를 시작하기 전에 설정 파일이 있고 고칠 수 있는지 확인하고 지금 값을 돌려준다.
func pythonToolSettings(configPath string) (map[string]string, error) {
	vals, err := config.Read(configPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no settings file at %s: run \"home service install\" first", configPath)
	}
	if err != nil {
		return nil, adminHint(err)
	}
	// 오래 걸리는 내려받기 전에 권한부터 확인한다 (내용은 그대로 다시 쓴다).
	if err := config.Set(configPath, map[string]string{}); err != nil {
		return nil, adminHint(err)
	}
	return vals, nil
}

// pythonEnv 는 설치할 Python 환경 하나다.
type pythonEnv struct {
	dir        string // 설치 폴더. 여기의 requirements.txt 를 설치한다
	name       string // 환경 폴더 이름 (cpuEnv, gpuEnv)
	python     string // 환경을 만들 Python. 비면 찾는다
	steps      int    // 화면에 보여줄 전체 단계 수
	libraries  string // 화면에 보여줄 라이브러리 설명
	torchIndex string // GPU 용 PyTorch 를 받을 곳. 비면 requirements.txt 만 설치한다
}

// installPythonEnv 는 dir/venv 에 Python 환경을 만들고 dir/requirements.txt 를 설치한다.
func installPythonEnv(d deps, dir, python string, steps int, libraries string) (string, error) {
	return pythonEnv{dir: dir, name: cpuEnv, python: python, steps: steps, libraries: libraries}.install(d)
}

// install 은 Python 환경을 만들고(1단계) 라이브러리를 설치한 뒤(2단계) 그 환경의 Python 경로를 돌려준다.
func (e pythonEnv) install(d deps) (string, error) {
	venv := filepath.Join(e.dir, e.name)
	py := envPython(venv)
	if _, err := d.python.pythonVersion(py); err != nil {
		base, err := choosePython(d, e.python)
		if err != nil {
			return "", err
		}
		d.step(1, e.steps, "Creating a Python environment with %s", base)
		if err := d.python.run(d, base, "-m", "venv", "--clear", venv); err != nil {
			return "", fmt.Errorf("create the Python environment: %w", err)
		}
	} else {
		d.step(1, e.steps, "Python environment: already there")
	}
	d.step(2, e.steps, "Installing %s", e.libraries)
	pip := []string{"-m", "pip", "install", "--disable-pip-version-check"}
	if e.torchIndex != "" {
		// PyPI 의 Windows 용 PyTorch 는 CPU 전용이라 GPU 용을 먼저 설치한다 (다음 줄은 이미 있으면 건너뛴다).
		// 몇 GB 짜리 파일이 캐시에 한 벌 더 남지 않게 한다.
		pip = append(pip, "--no-cache-dir")
		if err := d.python.run(d, py, append(slices.Clone(pip), "torch", "--index-url", e.torchIndex)...); err != nil {
			return "", fmt.Errorf("install PyTorch for the GPU: %w", err)
		}
	}
	if err := d.python.run(d, py, append(pip, "-r", filepath.Join(e.dir, "requirements.txt"))...); err != nil {
		return "", fmt.Errorf("install the libraries: %w", err)
	}
	return py, nil
}

// restartForTool 은 서비스가 돌고 있으면 다시 시작해 새 설정을 적용한다. effect 는 이제 무엇이 되는지다.
func restartForTool(d deps, configPath, effect string) error {
	svc, err := d.newService(configPath, "")
	if err != nil {
		return err
	}
	if st, err := svc.Status(); err != nil || st != service.StatusRunning {
		fmt.Fprintln(d.stdout, "\nDone. Start the service to use it: home service start")
		return nil
	}
	if err := svc.Restart(); err != nil {
		return adminHint(fmt.Errorf("installed, but could not restart the service: %w", err))
	}
	fmt.Fprintf(d.stdout, "\nDone. The service was restarted and %s.\n", effect)
	return nil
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
		if d.python.goos == "windows" {
			candidates = []string{"py", "python"}
		}
		if p := findPython(d.python.searchDirs); p != "" {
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
	if d.python.goos != "windows" {
		return "", errors.New("Python 3.10 or newer is needed: install python3 and python3-venv, then run this again")
	}
	fmt.Fprintln(d.stdout, "Python was not found, installing it with winget")
	err := d.python.run(d, "winget", "install", "-e", "--id", "Python.Python.3.12",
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
	v, err := d.python.pythonVersion(exe)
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

// writeTestPicture 는 설치한 프로그램을 시험할 작은 사진을 dir 에 만든다.
func writeTestPicture(dir string) (string, error) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 240))
	for y := range 240 {
		for x := range 320 {
			img.Set(x, y, color.RGBA{uint8(x / 2), 140, uint8(255 - y), 255})
		}
	}
	path := filepath.Join(dir, "test.jpg")
	f, err := os.Create(path)
	if err != nil {
		return "", err
	}
	return path, errors.Join(jpeg.Encode(f, img, nil), f.Close())
}

// refreshPythonTools 는 설정한 명령이 설치 폴더의 스크립트를 쓰고 있으면 이 실행 파일에 든 것으로 바꾼다.
// 웹에서 서버를 업데이트하면 분석기·학습기도 함께 새 버전이 된다. 직접 둔 다른 스크립트는 건드리지 않는다.
func refreshPythonTools(configPath string) []string {
	var notes []string
	for _, t := range []struct {
		name, key, dir, script string
		write                  func(dir string) (bool, error)
	}{
		{"autotag", "AUTOTAG_COMMAND", autotagDir(configPath), autotagtool.Script, autotagtool.Write},
		{"autoadjust", "AUTOADJUST_COMMAND", autoadjustDir(configPath), autoadjusttool.Script, autoadjusttool.Write},
		{"cutout", "CUTOUT_COMMAND", cutoutDir(configPath), cutouttool.Script, cutouttool.Write},
	} {
		args, err := autotag.SplitCommand(os.Getenv(t.key))
		if err != nil || !slices.ContainsFunc(args, func(a string) bool {
			return samePath(filepath.FromSlash(a), filepath.Join(t.dir, t.script))
		}) {
			continue
		}
		changed, err := t.write(t.dir)
		if err != nil {
			notes = append(notes, "could not update the "+t.name+" program: "+err.Error())
		} else if changed {
			notes = append(notes, "updated the "+t.name+" program in "+filepath.ToSlash(t.dir))
		}
	}
	return notes
}

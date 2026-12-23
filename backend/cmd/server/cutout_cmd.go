package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/cutout"
	cutouttool "github.com/Kadrick/home/backend/tools/cutout"
)

// cutoutDir 는 인물 분리 프로그램을 설치하는 폴더다: 스크립트, venv(Python 환경), model.
func cutoutDir(configPath string) string {
	return filepath.Join(config.DataBase(configPath), "cutout")
}

func cmdCutout(args []string, d deps) error {
	fs := flag.NewFlagSet("cutout", flag.ContinueOnError)
	cfgPath := fs.String("config", d.configPath, "")
	python := fs.String("python", "", "")
	model := fs.String("model", "auto", "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 || rest[0] != "install" || !slices.Contains([]string{"auto", "large", "birefnet", "isnet"}, *model) {
		return usageError{msg: "usage: home cutout install [--model auto|large|birefnet|isnet] [--python FILE]"}
	}
	abs, err := filepath.Abs(*cfgPath)
	if err != nil {
		return err
	}
	return cutoutInstall(d, abs, *python, *model)
}

// cutoutInstall 은 사진에서 인물을 나누는 프로그램을 설치하고 켠다. 몇 번을 다시 실행해도 된다.
// 시험 사진까지 되어야만 설정을 바꾸므로, 중간에 실패해도 서버는 그대로다.
func cutoutInstall(d deps, configPath, python, kind string) error {
	if _, err := pythonToolSettings(configPath); err != nil {
		return err
	}
	dir := cutoutDir(configPath)
	if _, err := cutouttool.Write(dir); err != nil {
		return adminHint(err)
	}
	py, err := installPythonEnv(d, dir, python, 4, "ONNX Runtime, NumPy and Pillow (about 200 MB)")
	if err != nil {
		return err
	}

	script, model := filepath.Join(dir, cutouttool.Script), filepath.Join(dir, "model")
	download := func(kind string) error {
		if err := d.python.run(d, py, script, "--kind", kind, "--download", model); err != nil {
			return fmt.Errorf("download the model: %w", err)
		}
		return nil
	}
	fmt.Fprintln(d.stdout, "[3/4] Downloading the AI model (about 220 MB, large: 1 GB, skipped if it is already there)")
	if err := download(kind); err != nil {
		return err
	}

	command := []string{py, script, "--model", model}
	fmt.Fprintln(d.stdout, "[4/4] Trying it on a test picture")
	runtime, err := d.python.checkCutter(command)
	if err != nil {
		// 큰 모델은 메모리가 모자라면 죽는다. 가벼운 모델로 한 번 더 해 본다.
		fmt.Fprintf(d.stdout, "It did not work (%v). Trying the lighter model instead\n", err)
		if err := download("isnet"); err != nil {
			return err
		}
		if runtime, err = d.python.checkCutter(command); err != nil {
			return fmt.Errorf("the program does not work yet, settings were not changed: %w", err)
		}
	}
	if runtime.OnGPU() {
		fmt.Fprintln(d.stdout, "It works, and runs on the graphics card (GPU)")
	} else {
		fmt.Fprintln(d.stdout, "It works, but no usable graphics card was found, so it runs on the CPU (slower, same result)")
	}
	if err := config.Set(configPath, map[string]string{"CUTOUT_COMMAND": joinCommand(command)}); err != nil {
		return adminHint(err)
	}
	return restartForTool(d, configPath, `the photo editor can find people ("배경" tab)`)
}

// checkCutout 은 서버가 쓰는 방식 그대로 프로그램을 띄워 시험 사진을 나눠 보고, 어디서 도는지 돌려준다.
func checkCutout(args []string) (cutout.Runtime, error) {
	tmp, err := os.MkdirTemp("", "home-cutout-*")
	if err != nil {
		return cutout.Runtime{}, err
	}
	defer os.RemoveAll(tmp)
	picture, err := writeTestPicture(tmp)
	if err != nil {
		return cutout.Runtime{}, err
	}
	c, err := cutout.New(joinCommand(args), aidevice.Auto, slog.New(slog.DiscardHandler))
	if err != nil {
		return cutout.Runtime{}, err
	}
	defer c.Close()
	res, err := c.Mask(context.Background(), picture)
	return res.Runtime, err
}

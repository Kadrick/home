package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
	autotagtool "github.com/Kadrick/home/backend/tools/autotag"
)

// autotagDir 는 이 PC 의 AI(CLIP) 분석기를 설치하는 폴더다: 스크립트, venv(Python 환경), model.
func autotagDir(configPath string) string {
	return filepath.Join(config.DataBase(configPath), "autotag")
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
	vals, err := pythonToolSettings(configPath)
	if err != nil {
		return err
	}
	dir := autotagDir(configPath)
	if _, err := autotagtool.Write(dir); err != nil {
		return adminHint(err)
	}
	py, err := installPythonEnv(d, dir, python, 4, "PyTorch and CLIP libraries (over 1 GB, can take several minutes)")
	if err != nil {
		return err
	}

	model := filepath.Join(dir, "model")
	script := filepath.Join(dir, autotagtool.Script)
	// tokenizer_config.json 은 내려받기의 마지막에 쓰인다. 있으면 끝까지 받은 것이다.
	if fileExists(filepath.Join(model, "tokenizer_config.json")) {
		fmt.Fprintln(d.stdout, "[3/4] AI model: already there")
	} else {
		fmt.Fprintln(d.stdout, "[3/4] Downloading the AI model (about 600 MB)")
		if err := d.python.run(d, py, script, "--download", model); err != nil {
			return fmt.Errorf("download the model: %w", err)
		}
	}

	command := []string{py, script, "--model", model}
	fmt.Fprintln(d.stdout, "[4/4] Trying it on a test picture")
	if err := d.python.checkTagger(command); err != nil {
		return fmt.Errorf("the analyzer does not work yet, settings were not changed: %w", err)
	}
	updates := map[string]string{
		"AUTOTAG_COMMAND":   joinCommand(command),
		"AUTOTAG_ANALYZERS": withCommand(vals["AUTOTAG_ANALYZERS"]),
	}
	if err := config.Set(configPath, updates); err != nil {
		return adminHint(err)
	}

	if err := restartForTool(d, configPath, "new photos are tagged by the AI on this PC"); err != nil {
		return err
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

// checkAnalyzer 는 서버가 쓰는 방식 그대로 분석기를 띄워 작은 사진 하나를 분석해 본다.
func checkAnalyzer(args []string) error {
	tmp, err := os.MkdirTemp("", "home-autotag-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	path, err := writeTestPicture(tmp)
	if err != nil {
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

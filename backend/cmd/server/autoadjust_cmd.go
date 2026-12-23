package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/autoadjust"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/imageedit"
	autoadjusttool "github.com/Kadrick/home/backend/tools/autoadjust"
)

// autoadjustDir 는 내 편집을 배우는 보정 학습기를 설치하는 폴더다: 스크립트, venv(Python 환경).
// 배운 모델은 여기가 아니라 DATA_DIR/autoadjust/model.json 에 있다 (백업 대상).
func autoadjustDir(configPath string) string {
	return filepath.Join(config.DataBase(configPath), "autoadjust")
}

func cmdAutoadjust(args []string, d deps) error {
	fs := flag.NewFlagSet("autoadjust", flag.ContinueOnError)
	cfgPath := fs.String("config", d.configPath, "")
	python := fs.String("python", "", "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 || rest[0] != "install" {
		return usageError{msg: "usage: home autoadjust install [--python FILE]"}
	}
	abs, err := filepath.Abs(*cfgPath)
	if err != nil {
		return err
	}
	return autoadjustInstall(d, abs, *python)
}

// autoadjustInstall 은 내 편집을 배우는 보정 학습기를 설치하고 켠다. 몇 번을 다시 실행해도 된다.
// 시험 학습까지 되어야만 설정을 바꾸므로, 중간에 실패해도 서버는 그대로다.
func autoadjustInstall(d deps, configPath, python string) error {
	vals, err := pythonToolSettings(configPath)
	if err != nil {
		return err
	}
	dir := autoadjustDir(configPath)
	if _, err := autoadjusttool.Write(dir); err != nil {
		return adminHint(err)
	}
	py, err := installPythonEnv(d, dir, python, 3, "NumPy and Pillow (about 100 MB)")
	if err != nil {
		return err
	}

	command := []string{py, filepath.Join(dir, autoadjusttool.Script)}
	fmt.Fprintln(d.stdout, "[3/3] Trying it on a test picture")
	if err := d.python.checkAdjuster(command); err != nil {
		return fmt.Errorf("the learner does not work yet, settings were not changed: %w", err)
	}
	updates := map[string]string{"AUTOADJUST": "command", "AUTOADJUST_COMMAND": joinCommand(command)}
	// 처음 설치할 때는 배운 편집이 없으므로 기본 성향(피부를 밝고 맑게)으로 시작한다.
	// 다시 설치할 때는 웹에서 "없음"으로 바꾼 선택을 되돌리지 않는다.
	if vals["AUTOADJUST_COMMAND"] == "" && vals["AUTOADJUST_PRIOR"] == "" {
		updates["AUTOADJUST_PRIOR"] = "skin-bright"
	}
	if err := config.Set(configPath, updates); err != nil {
		return adminHint(err)
	}
	if err := restartForTool(d, configPath, "auto adjust learns from your edits"); err != nil {
		return err
	}
	fmt.Fprintln(d.stdout, "Edits you already saved are learned first. The Server page shows how many it has learned (it needs 3).")
	return nil
}

// checkLearner 는 서버가 쓰는 방식 그대로 학습기를 띄워 시험 사진을 배우고 추천받아 본다.
func checkLearner(args []string) error {
	tmp, err := os.MkdirTemp("", "home-autoadjust-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	picture, err := writeTestPicture(tmp)
	if err != nil {
		return err
	}
	c := autoadjust.NewCommand(args, []string{
		"AUTOADJUST_MODEL_PATH=" + filepath.Join(tmp, "model.json"), "PYTHONIOENCODING=utf-8",
	}, slog.New(slog.DiscardHandler))
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	sample := map[string]any{"image": picture, "baseline": imageedit.Adjust{}, "target": imageedit.Adjust{Brightness: 0.2},
		"extra": map[string]float64{"exposure": 0.4}}
	var trained struct {
		Samples int `json:"samples"`
	}
	if err := c.Call(ctx, map[string]any{"op": "train", "samples": []any{sample, sample, sample}}, &trained); err != nil {
		return err
	}
	if trained.Samples != 3 {
		return fmt.Errorf("it learned %d of 3 test edits", trained.Samples)
	}
	var got struct {
		autoadjust.Suggestion
		Extra map[string]float64 `json:"extra"`
	}
	if err := c.Call(ctx, map[string]any{"op": "suggest", "image": picture, "baseline": imageedit.Adjust{}}, &got); err != nil {
		return err
	}
	if !strings.HasPrefix(got.Method, "personal") || got.Adjust.Brightness <= 0 || got.Extra["exposure"] <= 0 {
		return fmt.Errorf("it did not use what it learned (%s)", got.Method)
	}
	return nil
}

package main

import (
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"time"

	"github.com/Kadrick/home/backend/internal/aifiles"
	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
)

// cutoutModels 는 cutout.py 의 MODELS 파일 이름이다. 순서도 같아야 한다: 폴더에 여러 개 있으면 앞의 것을 쓴다.
var cutoutModels = []string{
	"BiRefNet-general-bb_swin_v1_tiny-epoch_232.onnx",
	"BiRefNet-general-epoch_244.onnx",
	"isnet-general-use.onnx",
}

// newAIFiles 는 서버 화면의 "설치된 파일 정리"다. 설정 파일 없이 개발용으로 실행했으면 nil 이다.
// getenv 는 지금 도는 서버가 쓰는 설정이다. 설정 파일만 바뀌고 아직 다시 시작하지 않았을 수 있어 둘 다 본다.
func newAIFiles(configPath string, getenv func(string) string, busy func() bool, log *slog.Logger) *aifiles.Cleaner {
	if configPath == "" {
		return nil
	}
	var running []string
	for _, k := range commandKeys {
		running = append(running, getenv(k))
	}
	return aifiles.New(aifiles.Options{
		Tools: []aifiles.Tool{
			{Name: "autotag", Dir: autotagDir(configPath), ModelParts: []string{"config.json", "tokenizer_config.json"}},
			{Name: "autoadjust", Dir: autoadjustDir(configPath)},
			{Name: "cutout", Dir: cutoutDir(configPath), ModelFiles: cutoutModels},
		},
		Commands: func() ([]string, error) {
			vals, err := config.Read(configPath)
			if err != nil {
				return nil, err
			}
			commands := running
			for _, k := range commandKeys {
				commands = append(commands[:len(commands):len(commands)], vals[k])
			}
			var all []string
			for _, c := range commands {
				args, err := autotag.SplitCommand(c)
				if err != nil {
					return nil, err
				}
				all = append(all, args...)
			}
			return all, nil
		},
		Works: envWorks,
		Busy:  busy,
		Log:   log,
	})
}

// envWorks 는 환경의 Python 을 지금 이 계정(서비스라면 시스템 계정)으로 실행해 본다. 설치한 사람의 계정에서는
// 되는데 서비스에서는 안 되는 Python(Microsoft Store 판 등)이 여기서 드러난다.
func envWorks(venv string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, envPython(venv), "-c", "")
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	// PC 가 바빠서 늦은 것은 고장이 아니다.
	return err == nil || errors.Is(ctx.Err(), context.DeadlineExceeded)
}

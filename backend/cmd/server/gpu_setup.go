package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/sysinfo"
	autotagtool "github.com/Kadrick/home/backend/tools/autotag"
)

// gpuSetupBytes 는 GPU 용 환경을 받고 푸는 데 넉넉한 빈 공간이다.
const gpuSetupBytes = 10 << 30

// gpuSetup 은 웹에서 누르는 "GPU용으로 설치" 다. home autotag install 로 이미 설치한 태깅 AI 를 GPU 용으로 바꾼다.
//
// 웹에서 받는 값은 없고, 정해진 곳(download.pytorch.org, PyPI)에서 정해진 것만 설치한다. 서비스 안에서
// 시험하므로 실제로 돌 조건에서 GPU 가 되는지 확인된다. 시험까지 성공해야 설정을 바꾸고 다시 시작한다.
type gpuSetup struct {
	ctx        context.Context
	configPath string
	restart    func()
	card       func() *aidevice.Card
	log        *slog.Logger
	start      func(func()) // 뒤에서 돌리기 (serve 가 끝날 때 기다려 준다)
	tools      func(ctx context.Context, out io.Writer) pythonTools
	freeBytes  func(dir string) (uint64, error)

	mu     sync.Mutex
	status aidevice.Setup
}

func newGPUSetup(ctx context.Context, run runInfo, card func() *aidevice.Card, log *slog.Logger, start func(func())) *gpuSetup {
	return &gpuSetup{
		ctx: ctx, configPath: run.configPath, restart: run.restart, card: card, log: log, start: start,
		tools: serverPythonTools,
		freeBytes: func(dir string) (uint64, error) {
			disk, err := sysinfo.DiskOf(dir)
			return disk.Free, err
		},
	}
}

// serverPythonTools 는 서버가 끝나면 함께 멈추고, 출력을 out 에 남기는 pythonTools 다.
func serverPythonTools(ctx context.Context, out io.Writer) pythonTools {
	t := defaultPythonTools()
	t.run = func(_ deps, name string, args ...string) error {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Stdout, cmd.Stderr = out, out
		cmd.WaitDelay = 5 * time.Second
		return cmd.Run()
	}
	return t
}

func (g *gpuSetup) Status() aidevice.Setup {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.status
}

// installed 는 home autotag install 로 설치한 분석기를 쓰고 있으면 그 Python 경로를 돌려준다.
func (g *gpuSetup) installed() (python string, vals map[string]string, err error) {
	if g.configPath == "" || g.restart == nil {
		return "", nil, aidevice.ErrNotInstalled
	}
	vals, err = config.Read(g.configPath)
	if err != nil {
		return "", nil, err
	}
	args, err := autotag.SplitCommand(vals["AUTOTAG_COMMAND"])
	script := filepath.Join(autotagDir(g.configPath), autotagtool.Script)
	if err != nil || !slices.ContainsFunc(args, func(a string) bool { return samePath(filepath.FromSlash(a), script) }) {
		return "", nil, aidevice.ErrNotInstalled
	}
	return filepath.FromSlash(args[0]), vals, nil
}

// Available 은 버튼을 보여 줄지다.
func (g *gpuSetup) Available() bool {
	_, _, err := g.installed()
	return err == nil && g.card() != nil
}

// Start 는 설치를 뒤에서 시작하고 바로 돌아온다. 진행은 Status 로 본다.
func (g *gpuSetup) Start() error {
	python, _, err := g.installed()
	if err != nil {
		return err
	}
	card := g.card()
	if card == nil {
		return aidevice.ErrNoCard
	}
	if free, err := g.freeBytes(autotagDir(g.configPath)); err == nil && free < gpuSetupBytes {
		return aidevice.ErrDiskSpace
	}
	g.mu.Lock()
	busy := g.status.Running
	if !busy {
		g.status = aidevice.Setup{Running: true, Step: 1}
	}
	g.mu.Unlock()
	if busy {
		return aidevice.ErrRunning
	}
	g.start(func() {
		err := g.install(python, *card)
		g.mu.Lock()
		if err != nil {
			g.status = aidevice.Setup{Error: err.Error()}
		}
		g.mu.Unlock()
		if err != nil {
			g.log.Error("gpu setup failed", "err", err)
			return
		}
		// 성공이면 다시 시작할 때까지 Running 으로 둔다. 새로 뜬 서버는 빈 상태에서 시작한다.
		g.log.Info("gpu setup done, restarting")
		g.restart()
	})
	return nil
}

func (g *gpuSetup) install(python string, card aidevice.Card) error {
	out := &lineLog{log: g.log}
	d := deps{stdout: out, stderr: out, python: g.tools(g.ctx, out)}
	d.python.onStep = g.setStep
	command, err := installTagger(d, autotagDir(g.configPath), python, &card)
	if err != nil {
		var exit *exec.ExitError
		if last := out.lastError(); errors.As(err, &exit) && last != "" {
			return fmt.Errorf("%w: %s", err, last)
		}
		return err
	}
	if err := g.ctx.Err(); err != nil {
		return err
	}
	g.setStep(5)
	// 받는 동안 웹에서 설정을 바꿨을 수 있으니 지금 값을 다시 읽는다.
	_, vals, err := g.installed()
	if err != nil {
		return err
	}
	updates := taggerSettings(vals, command)
	if strings.EqualFold(vals["AUTOTAG_DEVICE"], aidevice.CPU) {
		updates["AUTOTAG_DEVICE"] = aidevice.Auto
	}
	return config.Set(g.configPath, updates)
}

func (g *gpuSetup) setStep(n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.status.Step = n
}

// lineLog 는 설치 프로그램의 출력을 한 줄씩 서버 로그로 보내고, 실패했을 때 보여 줄 줄을 기억한다.
type lineLog struct {
	log *slog.Logger

	mu        sync.Mutex
	buf       []byte
	last, err string
}

func (l *lineLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, p...)
	for {
		i := bytes.IndexByte(l.buf, '\n')
		if i < 0 {
			return len(p), nil
		}
		line := strings.TrimSpace(string(l.buf[:i]))
		l.buf = l.buf[i+1:]
		if line == "" {
			continue
		}
		l.log.Info("gpu setup", "out", line)
		l.last = line
		if strings.HasPrefix(line, "ERROR:") { // pip 은 오류 뒤에 다른 안내를 더 쓰기도 한다
			l.err = line
		}
	}
}

func (l *lineLog) lastError() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.err != "" {
		return l.err
	}
	return l.last
}

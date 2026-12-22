package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/Kadrick/home/backend/internal/config"
	"github.com/kardianos/service"
)

const (
	serviceName        = "HomeMedia"
	serviceDisplayName = "Home Media Server"
	firewallRuleName   = "Home Media Server" // deploy/windows/setup-firewall.ps1 과 같은 이름
	logFileName        = "server.log"
	logRotateBytes     = 10 << 20
)

// serviceConfig 는 OS 서비스 등록 정보다. 서비스는 "run --config <파일>" 로 실행된다.
func serviceConfig(configPath, exe string) *service.Config {
	return &service.Config{
		Name:        serviceName,
		DisplayName: serviceDisplayName,
		Description: "Home media server: upload, browse and share your photos and videos.",
		Executable:  exe,
		Arguments:   []string{"run", "--config", configPath},
		Option: service.KeyValue{
			// Windows: 자동 시작 + 비정상 종료 시 10초 뒤 다시 시작
			"StartType":              "automatic",
			"OnFailure":              "restart",
			"OnFailureDelayDuration": "10s",
			"OnFailureResetPeriod":   600,
			// systemd: 비정상 종료 시 다시 시작 / launchd: 항상 살아 있게
			"Restart":   "on-failure",
			"KeepAlive": true,
			"RunAtLoad": true,
		},
	}
}

func newOSService(configPath, exe string) (svcControl, error) {
	return service.New(&program{configPath: configPath}, serviceConfig(configPath, exe))
}

// runService 는 "home run" 이다. 서비스 관리자가 부르면 서비스로, 터미널에서 부르면 Ctrl+C 까지 실행된다.
func runService(configPath string) error {
	p := &program{configPath: configPath}
	s, err := service.New(p, serviceConfig(configPath, ""))
	if err != nil {
		return err
	}
	return s.Run()
}

// program 은 kardianos/service 가 부르는 Start/Stop 을 구현한다.
type program struct {
	configPath string

	cancel   context.CancelFunc
	done     chan struct{}
	closeLog func()
	update   selfUpdate
}

func (p *program) Start(s service.Service) error {
	// 방금 업데이트한 버전이면 잘 뜨는지 지켜본다. 설정을 읽기도 전에 실패해도 되돌릴 수 있게 맨 먼저 한다.
	p.update.begin()
	err := p.start()
	if err != nil {
		p.update.failed(err)
	}
	return err
}

func (p *program) start() error {
	// 아래에서 현재 폴더를 옮기므로 상대 경로는 먼저 절대 경로로 바꾼다.
	path, err := filepath.Abs(p.configPath)
	if err != nil {
		return err
	}
	env := &config.Environment{}
	notes, err := prepareServiceEnv(env, path)
	if err != nil {
		return err
	}
	cfg, err := config.LoadFile(path)
	if err != nil {
		return err
	}
	interactive := service.Interactive()
	log, closeLog, err := newLogger(cfg.LogDir, interactive)
	if err != nil {
		return err
	}
	p.closeLog = closeLog
	log.Info("starting", "version", version, "config", path)
	p.update.log = log
	for _, n := range notes {
		log.Warn("command setting", "note", n)
	}

	sup := &supervisor{configPath: path, env: env, log: log, mode: "terminal", serve: serve, update: &p.update}
	if !interactive {
		sup.mode, sup.logPath = "service", filepath.Join(cfg.LogDir, logFileName)
		if runtime.GOOS == "windows" {
			sup.portChanged = windowsFirewallPort
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.update.stop = cancel
	p.done = make(chan struct{})
	go func() {
		defer close(p.done)
		err := sup.run(ctx, cfg)
		if p.update.restarting.Load() {
			p.update.relaunch()
		}
		if err != nil && ctx.Err() == nil {
			// 포트가 이미 쓰이는 등 실행 중 실패: 프로세스를 끝내야 서비스 관리자가 다시 시작한다.
			log.Error("server stopped", "err", err)
			p.update.failed(err)
			closeLog()
			os.Exit(1)
		}
	}()
	return nil
}

// prepareServiceEnv 는 설정 파일 값을 환경 변수로 올리고, 현재 폴더를 설정 파일 폴더로 바꾼다.
// 서비스는 현재 폴더가 C:\Windows\System32 (systemd 는 /) 라서, 자동 태깅·보정 명령의 상대 경로가
// 엉뚱한 곳을 가리키지 않게 설정 파일 폴더를 기준으로 삼는다.
// 명령의 프로그램을 서비스 계정이 못 찾으면 Python 설치 위치에서 찾아 바꾸고, 그 내용을 notes 로 돌려준다.
func prepareServiceEnv(env *config.Environment, configPath string) (notes []string, err error) {
	abs, err := filepath.Abs(configPath)
	if err != nil {
		return nil, err
	}
	if err := env.Apply(abs); err != nil {
		return nil, err
	}
	if err := os.Chdir(filepath.Dir(abs)); err != nil {
		return nil, err
	}
	notes = fixServiceCommands(exec.LookPath, pythonSearchDirs())
	return append(notes, refreshAutotagTool(abs)...), nil
}

func (p *program) Stop(s service.Service) error {
	if p.cancel != nil {
		p.cancel()
		select {
		case <-p.done:
		case <-time.After(15 * time.Second):
		}
	}
	if p.closeLog != nil {
		p.closeLog()
	}
	return nil
}

// runDev 는 인자 없이 "home" 을 실행했을 때다: 현재 폴더 .env 로 실행 (개발용, 예전과 같음).
func runDev() int {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		log.Error("server stopped", "err", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx, log, cfg, runInfo{mode: "dev"}); err != nil {
		log.Error("server stopped", "err", err)
		return 1
	}
	return 0
}

// newLogger 는 터미널이면 화면에, 서비스면 LOG_DIR/server.log 에 쓰는 로거를 만든다.
// 서비스에는 화면이 없어서 표준 출력에 쓰면 사라진다.
func newLogger(logDir string, interactive bool) (*slog.Logger, func(), error) {
	if interactive {
		return slog.New(slog.NewTextHandler(os.Stdout, nil)), func() {}, nil
	}
	f, err := openLogFile(logDir)
	if err != nil {
		return nil, nil, err
	}
	var once sync.Once
	return slog.New(slog.NewTextHandler(f, nil)), func() { once.Do(func() { f.Close() }) }, nil
}

// openLogFile 은 로그 파일을 연다. 10MB 를 넘었으면 server.log.1 로 옮기고 새로 시작한다 (한 벌만 보관).
func openLogFile(logDir string) (io.WriteCloser, error) {
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return nil, err
	}
	path := filepath.Join(logDir, logFileName)
	if fi, err := os.Stat(path); err == nil && fi.Size() > logRotateBytes {
		_ = os.Remove(path + ".1")
		_ = os.Rename(path, path+".1")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
}

// windowsFirewall 은 서버 포트를 집 내부망과 Tailscale(100.64.0.0/10)에서만 받는 방화벽 규칙을 만든다.
// deploy/windows/setup-firewall.ps1 과 같은 규칙이다. remove 면 규칙만 지운다.
func windowsFirewall(port int, remove bool) error {
	script := fmt.Sprintf(`$ErrorActionPreference='Stop'
Get-NetFirewallRule -DisplayName '%[1]s' -ErrorAction SilentlyContinue | Remove-NetFirewallRule`, firewallRuleName)
	if !remove {
		script += fmt.Sprintf(`
New-NetFirewallRule -DisplayName '%[1]s' -Description 'Home media server: allow LAN and Tailscale only' -Direction Inbound -Action Allow -Protocol TCP -LocalPort %[2]s -RemoteAddress @('LocalSubnet','100.64.0.0/10') -Profile Any | Out-Null`,
			firewallRuleName, strconv.Itoa(port))
	}
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

// windowsFirewallPort 는 웹에서 포트를 바꿨을 때 이미 있는 방화벽 규칙의 포트만 고친다.
// 규칙 없이 설치했으면(--no-firewall) 새로 만들지 않는다.
func windowsFirewallPort(port int) error {
	script := fmt.Sprintf(`$ErrorActionPreference='Stop'
Get-NetFirewallRule -DisplayName '%s' -ErrorAction SilentlyContinue | Set-NetFirewallRule -Protocol TCP -LocalPort %d`, firewallRuleName, port)
	out, err := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, out)
	}
	return nil
}

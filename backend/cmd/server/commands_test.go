package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/autoadjust"
	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
	"github.com/kardianos/service"
)

// fakeSvc 는 서비스 관리자 대신 호출만 기록한다.
type fakeSvc struct {
	world *fakeWorld
	exe   string
}

type fakeWorld struct {
	installed bool
	running   bool
	exe       string // 등록된 실행 파일
	calls     []string
}

func (f *fakeSvc) Install() error {
	f.world.calls = append(f.world.calls, "install:"+f.exe)
	f.world.installed, f.world.exe = true, f.exe
	return nil
}
func (f *fakeSvc) Uninstall() error {
	f.world.calls = append(f.world.calls, "uninstall")
	f.world.installed = false
	return nil
}
func (f *fakeSvc) Start() error {
	f.world.calls = append(f.world.calls, "start")
	f.world.running = true
	return nil
}
func (f *fakeSvc) Stop() error {
	f.world.calls = append(f.world.calls, "stop")
	f.world.running = false
	return nil
}
func (f *fakeSvc) Restart() error { f.world.calls = append(f.world.calls, "restart"); return nil }
func (f *fakeSvc) Status() (service.Status, error) {
	if !f.world.installed {
		return service.StatusUnknown, service.ErrNotInstalled
	}
	if f.world.running {
		return service.StatusRunning, nil
	}
	return service.StatusStopped, nil
}

type harness struct {
	d          deps
	world      *fakeWorld
	out, errw  *bytes.Buffer
	dir        string
	cfgPath    string
	copies     [][2]string
	firewalls  []int
	ranWith    string
	exe        string
	newSvcArgs []string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	exe := filepath.Join(dir, "downloads", "home.exe")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	exe, _ = filepath.EvalSymlinks(exe)
	h := &harness{world: &fakeWorld{}, out: &bytes.Buffer{}, errw: &bytes.Buffer{}, dir: dir, exe: exe}
	h.cfgPath = filepath.Join(dir, "cfg", config.FileName)
	h.d = deps{
		stdout:    h.out,
		stderr:    h.errw,
		runDev:    func() int { return 0 },
		runServer: func(p string) error { h.ranWith = p; return nil },
		newService: func(cfgPath, exe string) (svcControl, error) {
			h.newSvcArgs = append(h.newSvcArgs, cfgPath)
			return &fakeSvc{world: h.world, exe: exe}, nil
		},
		executable: func() (string, error) { return exe, nil },
		copyFile:   func(src, dst string) error { h.copies = append(h.copies, [2]string{src, dst}); return nil },
		firewall: func(port int, remove bool) error {
			h.firewalls = append(h.firewalls, map[bool]int{true: -1, false: port}[remove])
			return nil
		},
		configPath:  h.cfgPath,
		installPath: filepath.Join(dir, "Program Files", "HomeMedia", "home.exe"),
		sleep:       func(time.Duration) {},
		resolver: pathResolver{
			cwd:       dir,
			lookPath:  func(p string) (string, error) { return "", os.ErrNotExist },
			pythonExe: func(string) (string, error) { return "", os.ErrNotExist },
			exists:    fileExists,
		},
	}
	return h
}

func (h *harness) run(t *testing.T, args ...string) int {
	t.Helper()
	h.out.Reset()
	h.errw.Reset()
	return cli(args, h.d)
}

func TestServiceInstallFresh(t *testing.T) {
	h := newHarness(t)
	media := filepath.Join(h.dir, "D", "media")
	if code := h.run(t, "service", "install", "--media-dir", media, "--port", "8081"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}

	// 설정 파일이 만들어지고 준 값이 들어간다.
	cfg, err := config.LoadFile(h.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MediaDir != media || cfg.Port != 8081 {
		t.Errorf("cfg = %+v", cfg)
	}
	// 미디어·데이터·로그 폴더를 미리 만든다.
	for _, d := range []string{cfg.MediaDir, cfg.DataDir, cfg.LogDir} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s 폴더가 있어야 합니다: %v", d, err)
		}
	}
	// 실행 파일을 설치 위치로 복사하고, 그 파일로 서비스를 등록·시작한다.
	if len(h.copies) != 1 || h.copies[0][0] != h.exe || h.copies[0][1] != h.d.installPath {
		t.Errorf("copies = %v", h.copies)
	}
	if want := []string{"install:" + h.d.installPath, "start"}; !slices.Equal(h.world.calls, want) {
		t.Errorf("calls = %v, want %v", h.world.calls, want)
	}
	if !slices.Equal(h.firewalls, []int{8081}) {
		t.Errorf("firewall = %v", h.firewalls)
	}
	if !strings.Contains(h.out.String(), "http://localhost:8081") {
		t.Errorf("접속 주소를 알려줘야 합니다:\n%s", h.out)
	}
}

func TestServiceInstallAgainUpdates(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "service", "install", "--media-dir", filepath.Join(h.dir, "m1")); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	h.world.calls = nil
	// 두 번째 설치(업데이트): 멈춤 → 지움 → 복사 → 등록 → 시작, 그리고 전에 준 설정은 남는다.
	if code := h.run(t, "service", "install", "--no-firewall"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if want := []string{"stop", "uninstall", "install:" + h.d.installPath, "start"}; !slices.Equal(h.world.calls, want) {
		t.Errorf("calls = %v, want %v", h.world.calls, want)
	}
	if len(h.firewalls) != 1 {
		t.Errorf("--no-firewall 이면 방화벽을 건드리지 않아야 합니다: %v", h.firewalls)
	}
	cfg, err := config.LoadFile(h.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MediaDir != filepath.Join(h.dir, "m1") {
		t.Errorf("이전 설정이 남아야 합니다: %s", cfg.MediaDir)
	}
}

func TestServiceInstallNoCopy(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "service", "install", "--no-copy"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if len(h.copies) != 0 || h.world.exe != h.exe {
		t.Errorf("--no-copy 면 지금 파일로 등록해야 합니다: copies=%v exe=%s", h.copies, h.world.exe)
	}
}

func TestServiceInstallRejectsBadPortWithoutRegistering(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "service", "install", "--port", "99999"); code == 0 {
		t.Fatal("잘못된 포트는 실패해야 합니다")
	}
	if len(h.world.calls) != 0 || len(h.copies) != 0 {
		t.Errorf("실패하면 아무것도 등록하지 않아야 합니다: %v %v", h.world.calls, h.copies)
	}
	if _, err := os.Stat(h.cfgPath); err == nil {
		t.Error("실패하면 설정 파일도 만들지 않아야 합니다")
	}
}

func TestServiceUninstall(t *testing.T) {
	h := newHarness(t)
	h.run(t, "service", "install")
	h.world.calls = nil
	if code := h.run(t, "service", "uninstall"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if want := []string{"stop", "uninstall"}; !slices.Equal(h.world.calls, want) {
		t.Errorf("calls = %v", h.world.calls)
	}
	if h.firewalls[len(h.firewalls)-1] != -1 {
		t.Errorf("방화벽 규칙도 지워야 합니다: %v", h.firewalls)
	}
	if _, err := os.Stat(h.cfgPath); err != nil {
		t.Error("설정 파일(과 데이터)은 남겨야 합니다")
	}
}

func TestServiceStatus(t *testing.T) {
	h := newHarness(t)
	h.run(t, "service", "status")
	if got := strings.TrimSpace(h.out.String()); got != "not installed" {
		t.Errorf("status = %q", got)
	}
	h.run(t, "service", "install")
	h.run(t, "service", "status")
	if got := strings.TrimSpace(h.out.String()); got != "running" {
		t.Errorf("status = %q", got)
	}
	h.run(t, "service", "stop")
	h.run(t, "service", "status")
	if got := strings.TrimSpace(h.out.String()); got != "stopped" {
		t.Errorf("status = %q", got)
	}
}

func TestConfigSetAndShow(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "config", "set", `media_dir=C:\media`, "SERVER_PORT=9000"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	vals, err := config.Read(h.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if vals["MEDIA_DIR"] != "C:/media" || vals["SERVER_PORT"] != "9000" {
		t.Errorf("vals = %v", vals)
	}
	if !strings.Contains(h.out.String(), "home service restart") {
		t.Errorf("다시 시작하라고 알려줘야 합니다:\n%s", h.out)
	}

	if code := h.run(t, "config", "show"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if !strings.Contains(h.out.String(), "SERVER_PORT=9000") {
		t.Errorf("show:\n%s", h.out)
	}

	if code := h.run(t, "config", "set", "NOPE=1"); code == 0 {
		t.Error("모르는 키는 실패해야 합니다")
	}
	if code := h.run(t, "config", "set", "SERVER_PORT"); code == 0 {
		t.Error("KEY=VALUE 가 아니면 실패해야 합니다")
	}
}

func TestConfigFlagAnywhere(t *testing.T) {
	h := newHarness(t)
	other := filepath.Join(h.dir, "other.env")
	if code := h.run(t, "config", "set", "SERVER_PORT=7000", "--config", other); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("--config 는 인자 뒤에 와도 읽어야 합니다: %v", err)
	}
	h.run(t, "config", "path", "--config", other)
	if strings.TrimSpace(h.out.String()) != other {
		t.Errorf("path = %q", h.out)
	}
}

func TestRunUsesConfig(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "run"); code != 0 || h.ranWith != h.cfgPath {
		t.Errorf("run: code=%d config=%q", code, h.ranWith)
	}
	if code := h.run(t, "run", "--config", "x.env"); code != 0 || h.ranWith != "x.env" {
		t.Errorf("run --config: code=%d config=%q", code, h.ranWith)
	}
}

func TestUnknownCommand(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "bogus"); code != 2 {
		t.Errorf("code = %d", code)
	}
	if !strings.Contains(h.errw.String(), "home service install") {
		t.Errorf("사용법을 보여줘야 합니다:\n%s", h.errw)
	}
	if code := h.run(t, "service"); code == 0 {
		t.Error("service 만 쓰면 실패해야 합니다")
	}
}

func TestServiceConfigRunsWithConfigFile(t *testing.T) {
	c := serviceConfig("/etc/home-media/home.env", "/usr/local/bin/home-media")
	if !slices.Equal(c.Arguments, []string{"run", "--config", "/etc/home-media/home.env"}) {
		t.Errorf("Arguments = %v", c.Arguments)
	}
	if c.Option["OnFailure"] != "restart" || c.Option["StartType"] != "automatic" {
		t.Errorf("Windows 는 자동 시작 + 실패 시 재시작이어야 합니다: %v", c.Option)
	}
}

func TestOpenLogFileRotates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, logFileName)
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), logRotateBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := openLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if fi, err := os.Stat(path); err != nil || fi.Size() != 0 {
		t.Errorf("새 로그 파일은 비어 있어야 합니다: %v", err)
	}
	if fi, err := os.Stat(path + ".1"); err != nil || fi.Size() != logRotateBytes+1 {
		t.Errorf("예전 로그는 .1 로 옮겨야 합니다: %v", err)
	}
}

// 서비스로 실행할 때 home.env 의 자동 태깅·보정 설정과 API 키가 환경 변수로 보여야 한다
// (serve 가 autotag/autoadjust.ConfigFromEnv(os.Getenv) 로 읽고, Anthropic SDK 도 환경 변수를 읽는다).
func TestPrepareServiceEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, config.FileName)
	if err := os.WriteFile(path, []byte("AUTOTAG_ANALYZERS=off\nAUTOADJUST_TEACHER=claude\nANTHROPIC_API_KEY=k\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"AUTOTAG_ANALYZERS", "AUTOADJUST_TEACHER", "ANTHROPIC_API_KEY"} {
		t.Setenv(k, "")
	}
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })

	if _, err := prepareServiceEnv(&config.Environment{}, path); err != nil {
		t.Fatal(err)
	}
	tagCfg, err := autotag.ConfigFromEnv(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if len(tagCfg.Analyzers) != 0 {
		t.Errorf("AUTOTAG_ANALYZERS=off 가 적용돼야 합니다: %+v", tagCfg)
	}
	adjCfg, err := autoadjust.ConfigFromEnv(os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	if adjCfg.Teacher != "claude" || os.Getenv("ANTHROPIC_API_KEY") != "k" {
		t.Errorf("자동 보정 teacher·API 키가 적용돼야 합니다: %+v", adjCfg)
	}
	// 명령의 상대 경로가 설정 파일 폴더 기준이 되도록 현재 폴더를 옮긴다.
	got, _ := os.Getwd()
	want, _ := filepath.EvalSymlinks(dir)
	if got, _ = filepath.EvalSymlinks(got); got != want {
		t.Errorf("현재 폴더 = %q, want %q", got, want)
	}
}

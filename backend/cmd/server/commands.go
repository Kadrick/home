package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/config"
	"github.com/kardianos/service"
)

// svcControl 은 OS 서비스 관리자에 대한 조작이다. kardianos/service 의 Service 가 이것을 만족하고,
// 테스트에서는 기록만 하는 가짜를 쓴다.
type svcControl interface {
	Install() error
	Uninstall() error
	Start() error
	Stop() error
	Restart() error
	Status() (service.Status, error)
}

// deps 는 cli 가 바깥 세상(서비스 관리자, 파일 복사, 방화벽)과 닿는 부분이다.
type deps struct {
	stdout, stderr io.Writer
	runDev         func() int
	runServer      func(configPath string) error
	newService     func(configPath, exe string) (svcControl, error)
	executable     func() (string, error)
	copyFile       func(src, dst string) error
	firewall       func(port int, remove bool) error // Windows 만. 다른 OS 는 nil
	configPath     string                            // 기본 설정 파일 위치
	installPath    string                            // 실행 파일을 복사해 둘 위치
	sleep          func(time.Duration)
	python         pythonTools  // home autotag·autoadjust·cutout install 이 쓰는 바깥 프로그램
	resolver       pathResolver // 명령(AUTOTAG_COMMAND 등)의 경로를 절대 경로로 풀 때
}

func defaultDeps() deps {
	d := deps{
		stdout:      os.Stdout,
		stderr:      os.Stderr,
		runDev:      runDev,
		runServer:   runService,
		newService:  newOSService,
		executable:  os.Executable,
		copyFile:    copyFile,
		configPath:  config.DefaultFilePath(),
		installPath: defaultInstallPath(),
		sleep:       time.Sleep,
		python:      defaultPythonTools(),
		resolver:    defaultResolver(),
	}
	if runtime.GOOS == "windows" {
		d.firewall = windowsFirewall
	}
	return d
}

func defaultInstallPath() string {
	if runtime.GOOS == "windows" {
		base := os.Getenv("ProgramFiles")
		if base == "" {
			base = `C:\Program Files`
		}
		return filepath.Join(base, "HomeMedia", "home.exe")
	}
	return "/usr/local/bin/home-media"
}

func defaultConfigPathForHelp() string  { return config.DefaultFilePath() }
func defaultInstallPathForHelp() string { return defaultInstallPath() }
func keysForHelp() string               { return strings.Join(config.Keys, ", ") }

// parseFlags 는 플래그와 일반 인자가 섞여 있어도 읽는다 (예: config set PORT=1 --config x).
func parseFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, usageError{msg: err.Error(), showUsage: true}
		}
		args = fs.Args()
		if len(args) == 0 {
			return rest, nil
		}
		rest = append(rest, args[0])
		args = args[1:]
	}
}

func cmdRun(args []string, d deps) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	cfgPath := fs.String("config", d.configPath, "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return usageError{msg: "run takes no arguments: " + strings.Join(rest, " "), showUsage: true}
	}
	return d.runServer(*cfgPath)
}

func cmdConfig(args []string, d deps) error {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	cfgPath := fs.String("config", d.configPath, "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		return usageError{msg: "config needs a subcommand: path, show or set", showUsage: true}
	}
	switch rest[0] {
	case "path":
		fmt.Fprintln(d.stdout, *cfgPath)
		return nil
	case "show":
		cfg, err := config.LoadFile(*cfgPath)
		if err != nil {
			return err
		}
		printConfig(d.stdout, *cfgPath, cfg)
		return nil
	case "set":
		if len(rest) < 2 {
			return usageError{msg: "usage: home config set KEY=VALUE [KEY=VALUE...]", showUsage: false}
		}
		updates := map[string]string{}
		for _, kv := range rest[1:] {
			k, v, ok := strings.Cut(kv, "=")
			if !ok {
				return usageError{msg: fmt.Sprintf("%q is not KEY=VALUE", kv)}
			}
			updates[strings.ToUpper(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
		changed, err := normalizeCommandUpdates(updates, d.resolver)
		if err != nil {
			return err
		}
		if err := config.Set(*cfgPath, updates); err != nil {
			return adminHint(err)
		}
		printCommandChanges(d.stdout, changed)
		fmt.Fprintf(d.stdout, "Saved %s\nRun \"home service restart\" to apply.\n", *cfgPath)
		if _, ok := updates["SERVER_PORT"]; ok && d.firewall != nil {
			fmt.Fprintln(d.stdout, "Port changed: run \"home service install\" again to update the firewall rule.")
		}
		return nil
	default:
		return usageError{msg: fmt.Sprintf("unknown config command %q", rest[0]), showUsage: true}
	}
}

func cmdService(args []string, d deps) error {
	fs := flag.NewFlagSet("service", flag.ContinueOnError)
	cfgPath := fs.String("config", d.configPath, "")
	mediaDir := fs.String("media-dir", "", "")
	dataDir := fs.String("data-dir", "", "")
	port := fs.String("port", "", "")
	noCopy := fs.Bool("no-copy", false, "")
	noFirewall := fs.Bool("no-firewall", false, "")
	role := fs.String("role", "", "")
	backupDir := fs.String("backup-dir", "", "")
	rest, err := parseFlags(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return usageError{msg: "service needs one of: install, uninstall, start, stop, restart, status", showUsage: true}
	}
	abs, err := filepath.Abs(*cfgPath)
	if err != nil {
		return err
	}

	switch rest[0] {
	case "install":
		return serviceInstall(d, installOptions{
			configPath: abs, mediaDir: *mediaDir, dataDir: *dataDir, port: *port,
			copy: !*noCopy, firewall: !*noFirewall,
			role: strings.ToLower(*role), backupDir: *backupDir,
		})
	case "uninstall":
		svc, err := d.newService(abs, "")
		if err != nil {
			return err
		}
		if st, _ := svc.Status(); st == service.StatusRunning {
			if err := svc.Stop(); err != nil {
				return adminHint(err)
			}
		}
		if err := svc.Uninstall(); err != nil {
			return adminHint(err)
		}
		if d.firewall != nil {
			if err := d.firewall(0, true); err != nil {
				fmt.Fprintln(d.stderr, "warning: could not remove firewall rule:", err)
			}
		}
		fmt.Fprintf(d.stdout, "Service removed. Your media and data were not deleted (settings: %s).\n", abs)
		return nil
	case "start", "stop", "restart":
		svc, err := d.newService(abs, "")
		if err != nil {
			return err
		}
		op := map[string]func() error{"start": svc.Start, "stop": svc.Stop, "restart": svc.Restart}[rest[0]]
		if err := op(); err != nil {
			return adminHint(err)
		}
		fmt.Fprintf(d.stdout, "Service %s: ok\n", rest[0])
		return nil
	case "status":
		svc, err := d.newService(abs, "")
		if err != nil {
			return err
		}
		st, err := svc.Status()
		if errors.Is(err, service.ErrNotInstalled) {
			fmt.Fprintln(d.stdout, "not installed")
			return nil
		}
		if err != nil {
			return adminHint(err)
		}
		fmt.Fprintln(d.stdout, statusText(st))
		return nil
	default:
		return usageError{msg: fmt.Sprintf("unknown service command %q", rest[0]), showUsage: true}
	}
}

type installOptions struct {
	configPath, mediaDir, dataDir, port string
	copy, firewall                      bool
	role, backupDir                     string // --role backup: 다른 PC 의 백업을 받는 수신기로 설치
}

// serviceInstall 은 설정 파일을 만들거나 고치고, 실행 파일을 설치 위치로 복사한 뒤
// 서비스로 등록하고 시작한다. 이미 설치돼 있으면 멈추고 새 실행 파일·설정으로 다시 등록한다(업데이트).
func serviceInstall(d deps, o installOptions) error {
	updates := map[string]string{}
	if o.mediaDir != "" {
		abs, err := filepath.Abs(o.mediaDir)
		if err != nil {
			return err
		}
		updates["MEDIA_DIR"] = abs
	}
	if o.dataDir != "" {
		abs, err := filepath.Abs(o.dataDir)
		if err != nil {
			return err
		}
		updates["DATA_DIR"] = abs
	}
	if o.port != "" {
		if _, err := strconv.Atoi(o.port); err != nil {
			return fmt.Errorf("--port: %q is not a number", o.port)
		}
		updates["SERVER_PORT"] = o.port
	}
	switch o.role {
	case "", config.RoleServer:
		if o.role != "" {
			updates["ROLE"] = config.RoleServer
		}
	case config.RoleBackup:
		if err := backupRoleUpdates(o, updates); err != nil {
			return err
		}
	default:
		return usageError{msg: fmt.Sprintf("--role: %q must be server or backup", o.role)}
	}
	// 파일이 없으면 기본 내용으로 만든다. 있으면 준 값만 바꾼다.
	if err := config.Set(o.configPath, updates); err != nil {
		return adminHint(err)
	}
	// 자동 태깅·보정 명령을 서비스(시스템 계정)에서도 찾을 수 있게 절대 경로로 바꿔 둔다.
	changed, err := normalizeConfigCommands(o.configPath, d.resolver)
	if err != nil {
		return adminHint(err)
	}
	printCommandChanges(d.stdout, changed)
	cfg, err := config.LoadFile(o.configPath)
	if err != nil {
		return err
	}
	dirs := []string{cfg.MediaDir, cfg.DataDir, cfg.LogDir}
	if cfg.Role == config.RoleBackup {
		dirs = []string{backupDirOf(o.configPath), cfg.LogDir}
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return adminHint(fmt.Errorf("create %s: %w", dir, err))
		}
	}

	exe, err := d.executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}

	// 이미 설치돼 있으면 멈추고 지운 뒤 다시 등록한다 (실행 중인 파일은 Windows 에서 덮어쓸 수 없다).
	old, err := d.newService(o.configPath, "")
	if err != nil {
		return err
	}
	if st, err := old.Status(); err == nil {
		if st == service.StatusRunning {
			fmt.Fprintln(d.stdout, "Stopping the running service...")
			if err := old.Stop(); err != nil {
				return adminHint(err)
			}
			waitStopped(d, old)
		}
		if err := old.Uninstall(); err != nil {
			return adminHint(err)
		}
	}

	target := exe
	if o.copy && !samePath(exe, d.installPath) {
		if err := d.copyFile(exe, d.installPath); err != nil {
			return adminHint(fmt.Errorf("copy to %s: %w", d.installPath, err))
		}
		target = d.installPath
	}

	svc, err := d.newService(o.configPath, target)
	if err != nil {
		return err
	}
	if err := svc.Install(); err != nil {
		return adminHint(err)
	}
	if o.firewall && d.firewall != nil {
		if err := d.firewall(cfg.Port, false); err != nil {
			fmt.Fprintln(d.stderr, "warning: could not add firewall rule (run deploy/windows/setup-firewall.ps1):", err)
		}
	}
	if err := svc.Start(); err != nil {
		return adminHint(err)
	}

	if cfg.Role == config.RoleBackup {
		printBackupInstalled(d.stdout, o.configPath, cfg, target)
		return nil
	}
	fmt.Fprintf(d.stdout, `Installed and started. It will start again after every reboot.

  Open:      http://localhost:%d
  Program:   %s
  Settings:  %s
  Media:     %s
  Data:      %s
  Logs:      %s

Change a setting:  home config set MEDIA_DIR=D:/media   then  home service restart
`, cfg.Port, target, o.configPath, cfg.MediaDir, cfg.DataDir, cfg.LogDir)
	return nil
}

// printCommandChanges 는 절대 경로로 바꾼 명령을 알려준다. 명령 키만 다루므로 비밀값은 나오지 않는다.
func printCommandChanges(w io.Writer, changed map[string]string) {
	keys := make([]string, 0, len(changed))
	for k := range changed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "%s: saved with full paths so the service can find it: %s\n", k, changed[k])
	}
}

func waitStopped(d deps, svc svcControl) {
	for range 40 {
		if st, err := svc.Status(); err != nil || st != service.StatusRunning {
			return
		}
		d.sleep(250 * time.Millisecond)
	}
}

func samePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func statusText(st service.Status) string {
	switch st {
	case service.StatusRunning:
		return "running"
	case service.StatusStopped:
		return "stopped"
	default:
		return "unknown"
	}
}

func printConfig(w io.Writer, path string, c config.Config) {
	rows := map[string]string{
		"BIND_ADDR":         c.BindAddr,
		"SERVER_PORT":       strconv.Itoa(c.Port),
		"GALLERY_BIND_ADDR": c.GalleryAddr,
		"GALLERY_PORT":      strconv.Itoa(c.GalleryPort),
		"MEDIA_DIR":         c.MediaDir,
		"DATA_DIR":          c.DataDir,
		"LOG_DIR":           c.LogDir,
		"LOG_KEEP_DAYS":     strconv.Itoa(c.LogKeepDays),
		"MAX_UPLOAD_MB":     strconv.FormatInt(c.MaxUploadBytes>>20, 10),
	}
	keys := make([]string, 0, len(rows))
	for k := range rows {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(w, "# %s\n", path)
	for _, k := range keys {
		fmt.Fprintf(w, "%s=%s\n", k, rows[k])
	}
}

// adminHint 는 권한 오류에 "관리자 권한으로 실행" 안내를 붙인다.
func adminHint(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	if errors.Is(err, os.ErrPermission) || strings.Contains(msg, "access is denied") || strings.Contains(msg, "permission denied") {
		if runtime.GOOS == "windows" {
			return fmt.Errorf("%w\nRun this in an Administrator terminal (right-click Terminal > Run as administrator)", err)
		}
		return fmt.Errorf("%w\nRun this with sudo", err)
	}
	return err
}

// copyFile 은 src 를 dst 로 복사한다 (임시 파일에 쓰고 이름 바꾸기).
func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, in); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil && runtime.GOOS != "windows" {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), dst)
}

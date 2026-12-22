package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/joho/godotenv"

	"github.com/Kadrick/home/backend/internal/backup"
	"github.com/Kadrick/home/backend/internal/config"
)

// isolateEnv 는 "home backup" 이 설정 파일 값을 환경 변수로 올려도 다른 테스트에 남지 않게 한다.
func isolateEnv(t *testing.T) {
	t.Helper()
	for _, k := range config.Keys {
		t.Setenv(k, "")
	}
}

func TestServiceInstallBackupRole(t *testing.T) {
	h := newHarness(t)
	bdir := filepath.Join(h.dir, "D", "HomeBackup")
	if code := h.run(t, "service", "install", "--role", "backup", "--backup-dir", bdir); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	cfg, err := config.LoadFile(h.cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Role != config.RoleBackup || cfg.Port != backup.DefaultReceiverPort {
		t.Fatalf("cfg = %+v", cfg)
	}
	vals, _ := godotenv.Read(h.cfgPath)
	token := vals["BACKUP_TOKEN"]
	if len(token) < backup.MinTokenLen || filepath.FromSlash(vals["BACKUP_DIR"]) != bdir {
		t.Fatalf("vals = %v", vals)
	}
	// 받을 폴더는 만들고, 미디어·DB 폴더는 만들지 않는다.
	if _, err := os.Stat(bdir); err != nil {
		t.Error("backup dir not created")
	}
	if _, err := os.Stat(cfg.MediaDir); err == nil {
		t.Error("media dir should not be created on a backup PC")
	}
	// 서버 PC 에 넣을 명령을 알려준다.
	out := h.out.String()
	if !strings.Contains(out, "BACKUP_TOKEN="+token) || !strings.Contains(out, ":8091") {
		t.Errorf("output = %s", out)
	}
	if len(h.firewalls) != 1 || h.firewalls[0] != backup.DefaultReceiverPort {
		t.Errorf("firewall = %v", h.firewalls)
	}

	// 다시 설치해도 토큰과 바꾼 포트는 그대로다.
	if code := h.run(t, "config", "set", "SERVER_PORT=9100"); code != 0 {
		t.Fatal(h.errw)
	}
	if code := h.run(t, "service", "install", "--role", "backup"); code != 0 {
		t.Fatalf("reinstall exit %d: %s", code, h.errw)
	}
	vals2, _ := godotenv.Read(h.cfgPath)
	if vals2["BACKUP_TOKEN"] != token || vals2["SERVER_PORT"] != "9100" {
		t.Errorf("reinstall changed values: %v", vals2)
	}
}

func TestServiceInstallBackupRoleNeedsDir(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "service", "install", "--role", "backup"); code == 0 {
		t.Fatal("installed without --backup-dir")
	}
	if h.world.installed {
		t.Error("service registered despite the error")
	}
	if code := h.run(t, "service", "install", "--role", "nas"); code == 0 {
		t.Fatal("bad role accepted")
	}
}

func TestBackupToken(t *testing.T) {
	h := newHarness(t)
	if code := h.run(t, "backup", "token"); code != 0 {
		t.Fatal(h.errw)
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}\n$`).MatchString(h.out.String()) {
		t.Errorf("token = %q", h.out)
	}
}

func TestBackupRunWhenOff(t *testing.T) {
	h := newHarness(t)
	isolateEnv(t)
	if err := config.Set(h.cfgPath, map[string]string{"DATA_DIR": filepath.Join(h.dir, "data")}); err != nil {
		t.Fatal(err)
	}
	if code := h.run(t, "backup", "run"); code == 0 || !strings.Contains(h.errw.String(), "BACKUP_URL") {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	if code := h.run(t, "backup", "nope"); code == 0 {
		t.Fatal("unknown subcommand accepted")
	}
}

func TestBackupRunToLocalFolder(t *testing.T) {
	h := newHarness(t)
	dest := filepath.Join(h.dir, "usb")
	isolateEnv(t)
	if err := config.Set(h.cfgPath, map[string]string{
		"DATA_DIR": filepath.Join(h.dir, "data"), "MEDIA_DIR": filepath.Join(h.dir, "media"),
		"BACKUP_TARGET": "local", "BACKUP_DIR": dest,
	}); err != nil {
		t.Fatal(err)
	}
	if code := h.run(t, "backup", "run"); code == 0 {
		t.Fatal("ran without a data folder")
	}
	os.MkdirAll(filepath.Join(h.dir, "data"), 0o755)
	if code := h.run(t, "backup", "run"); code != 0 {
		t.Fatalf("exit %d: %s", code, h.errw)
	}
	ents, _ := os.ReadDir(filepath.Join(dest, "snapshots"))
	if len(ents) != 1 {
		t.Fatalf("snapshots = %v", ents)
	}
	if _, err := os.Stat(filepath.Join(dest, "snapshots", ents[0].Name(), "media.db")); err != nil {
		t.Error("no database snapshot")
	}
	if code := h.run(t, "backup", "status"); code != 0 || !strings.Contains(h.out.String(), ents[0].Name()) {
		t.Fatalf("status exit %d: %s %s", code, h.out, h.errw)
	}
}

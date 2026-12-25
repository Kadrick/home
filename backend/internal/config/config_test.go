package config

import (
	"path/filepath"
	"testing"
)

func TestFromEnv(t *testing.T) {
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }

	cfg, err := FromEnv(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 || cfg.MaxUploadBytes != 4096<<20 || !filepath.IsAbs(cfg.MediaDir) || !filepath.IsAbs(cfg.DataDir) {
		t.Errorf("defaults = %+v", cfg)
	}

	env["SERVER_PORT"] = "9000"
	env["MAX_UPLOAD_MB"] = "10"
	cfg, err = FromEnv(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 9000 || cfg.MaxUploadBytes != 10<<20 {
		t.Errorf("cfg = %+v", cfg)
	}

	for k, v := range map[string]string{
		"SERVER_PORT": "abc", "MAX_UPLOAD_MB": "0",
		"BIND_ADDR": "localhost:80", "GALLERY_BIND_ADDR": "example.com",
		"GALLERY_PORT": "70000",
	} {
		env := map[string]string{k: v}
		if _, err := FromEnv(func(k string) string { return env[k] }); err == nil {
			t.Errorf("%s=%s: want error", k, v)
		}
	}
}

func TestListenAddrs(t *testing.T) {
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }

	cfg, err := FromEnv(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr() != "0.0.0.0:8080" {
		t.Errorf("Addr() = %q", cfg.Addr())
	}
	if cfg.GalleryListenAddr() != "" {
		t.Errorf("공개 갤러리는 기본으로 꺼져 있어야 합니다: %q", cfg.GalleryListenAddr())
	}

	env["BIND_ADDR"] = "127.0.0.1"
	env["GALLERY_PORT"] = "8090"
	cfg, err = FromEnv(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Addr() != "127.0.0.1:8080" || cfg.GalleryListenAddr() != "127.0.0.1:8090" {
		t.Errorf("Addr() = %q, GalleryListenAddr() = %q", cfg.Addr(), cfg.GalleryListenAddr())
	}

	env["GALLERY_BIND_ADDR"] = "::"
	cfg, err = FromEnv(getenv)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.GalleryListenAddr() != "[::]:8090" {
		t.Errorf("IPv6: GalleryListenAddr() = %q", cfg.GalleryListenAddr())
	}

	env["GALLERY_PORT"] = "8080"
	if _, err := FromEnv(getenv); err == nil {
		t.Error("GALLERY_PORT 와 SERVER_PORT 가 같으면 오류여야 합니다")
	}
}

func TestRole(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	c, err := FromEnv(get(nil))
	if err != nil || c.Role != RoleServer {
		t.Fatalf("default role = %q %v", c.Role, err)
	}
	c, err = FromEnv(get(map[string]string{"ROLE": "Backup"}))
	if err != nil || c.Role != RoleBackup {
		t.Fatalf("backup role = %q %v", c.Role, err)
	}
	if _, err := FromEnv(get(map[string]string{"ROLE": "nas"})); err == nil {
		t.Fatal("bad role accepted")
	}
}

func TestLogKeepDays(t *testing.T) {
	for in, want := range map[string]int{"": DefaultLogKeepDays, "0": 0, "7": 7, "-1": -1, "x": -1, "99999": -1} {
		cfg, err := FromEnv(func(k string) string {
			if k == "LOG_KEEP_DAYS" {
				return in
			}
			return ""
		})
		if want < 0 {
			if err == nil {
				t.Errorf("%q 는 오류여야 합니다", in)
			}
			continue
		}
		if err != nil || cfg.LogKeepDays != want {
			t.Errorf("%q = %d, %v", in, cfg.LogKeepDays, err)
		}
	}
}

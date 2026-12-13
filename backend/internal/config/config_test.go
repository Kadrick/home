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

	for k, v := range map[string]string{"SERVER_PORT": "abc", "MAX_UPLOAD_MB": "0"} {
		env := map[string]string{k: v}
		if _, err := FromEnv(func(k string) string { return env[k] }); err == nil {
			t.Errorf("%s=%s: want error", k, v)
		}
	}
}

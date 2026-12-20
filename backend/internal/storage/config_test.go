package storage_test

import (
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/storage"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestConfigDefaultsToLocal(t *testing.T) {
	c, err := storage.ConfigFromEnv(env(nil))
	if err != nil || c.Kind != "local" || c.CacheBytes != 2048<<20 {
		t.Fatalf("%+v %v", c, err)
	}
	st, err := c.Build(t.TempDir())
	if err != nil || st.Kind() != "local" {
		t.Fatalf("build: %v %v", st, err)
	}
}

func TestConfigS3(t *testing.T) {
	c, err := storage.ConfigFromEnv(env(map[string]string{
		"STORAGE": "S3", "S3_ENDPOINT": "http://192.168.0.10:9000/", "S3_BUCKET": "photos", "S3_PREFIX": "/home/",
		"S3_ACCESS_KEY_ID": "id", "S3_SECRET_ACCESS_KEY": "secret", "S3_PATH_STYLE": "true", "STORAGE_CACHE_MB": "0",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Kind != "s3" || c.S3.Endpoint != "192.168.0.10:9000" || c.S3.Secure || c.S3.Prefix != "home" || !c.S3.PathStyle || c.CacheBytes != 0 {
		t.Fatalf("%+v", c)
	}
	st, err := c.Build("")
	if err != nil || st.Kind() != "s3" || strings.Contains(st.Describe(), "secret") {
		t.Fatalf("build: %v %v", st, err)
	}
	// 주소만 쓰면 https
	c, _ = storage.ConfigFromEnv(env(map[string]string{
		"STORAGE": "s3", "S3_ENDPOINT": "s3.ap-northeast-2.amazonaws.com", "S3_BUCKET": "b", "S3_ACCESS_KEY_ID": "i", "S3_SECRET_ACCESS_KEY": "s",
	}))
	if !c.S3.Secure {
		t.Fatal("bare endpoint should use https")
	}
}

func TestConfigFTP(t *testing.T) {
	c, err := storage.ConfigFromEnv(env(map[string]string{
		"STORAGE": "ftp", "FTP_ADDR": "192.168.0.20", "FTP_USER": "home", "FTP_PASSWORD": "pw", "FTP_DIR": "/photos",
		"FTP_TLS": "explicit", "FTP_TLS_SKIP_VERIFY": "yes",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.FTP.Addr != "192.168.0.20" || c.FTP.TLS != "explicit" || !c.FTP.TLSSkipVerify {
		t.Fatalf("%+v", c.FTP)
	}
	st, err := c.Build("")
	if err != nil {
		t.Fatal(err)
	}
	if d := st.Describe(); !strings.Contains(d, "192.168.0.20:21") || !strings.Contains(d, "ftps://") || strings.Contains(d, "pw") {
		t.Fatalf("describe = %q", d)
	}
}

func TestConfigErrors(t *testing.T) {
	cases := map[string]map[string]string{
		"STORAGE: \"dropbox\"":          {"STORAGE": "dropbox"},
		"S3_ACCESS_KEY_ID, S3_BUCKET":   {"STORAGE": "s3", "S3_ENDPOINT": "x", "S3_SECRET_ACCESS_KEY": "s"},
		"without a path":                {"STORAGE": "s3", "S3_ENDPOINT": "https://x.com/bucket", "S3_BUCKET": "b", "S3_ACCESS_KEY_ID": "i", "S3_SECRET_ACCESS_KEY": "s"},
		"needs FTP_ADDR":                {"STORAGE": "ftp"},
		"FTP_TLS":                       {"STORAGE": "ftp", "FTP_ADDR": "h", "FTP_TLS": "maybe"},
		"FTP_ADDR: write only":          {"STORAGE": "ftp", "FTP_ADDR": "ftp://h"},
		"STORAGE_CACHE_MB":              {"STORAGE_CACHE_MB": "-1"},
		"FTP_TLS_SKIP_VERIFY: \"sure\"": {"STORAGE": "ftp", "FTP_ADDR": "h", "FTP_TLS_SKIP_VERIFY": "sure"},
	}
	for want, vals := range cases {
		_, err := storage.ConfigFromEnv(env(vals))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v, want %q", vals, err, want)
		}
	}
}

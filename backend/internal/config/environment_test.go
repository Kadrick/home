package config

import (
	"os"
	"path/filepath"
	"testing"
)

// 설정 파일을 고친 뒤 다시 읽으면 새 값이 보이고, 지운 값은 사라지고, 바깥 환경 변수는 그대로여야 한다.
func TestEnvironmentReapply(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	t.Setenv("SERVER_PORT", "")
	t.Setenv("AUTOTAG_ANALYZERS", "")
	t.Setenv("MAX_UPLOAD_MB", "7")
	write(t, path, "SERVER_PORT=8081\nAUTOTAG_ANALYZERS=off\nMAX_UPLOAD_MB=1\n")
	var env Environment
	if err := env.Apply(path); err != nil {
		t.Fatal(err)
	}
	if !env.Fixed("MAX_UPLOAD_MB") || env.Fixed("SERVER_PORT") {
		t.Error("바깥에서 준 값만 Fixed 여야 합니다")
	}
	write(t, path, "SERVER_PORT=8082\n")
	if err := env.Apply(path); err != nil {
		t.Fatal(err)
	}
	if a, b, c := os.Getenv("SERVER_PORT"), os.Getenv("AUTOTAG_ANALYZERS"), os.Getenv("MAX_UPLOAD_MB"); a != "8082" || b != "" || c != "7" {
		t.Errorf("env = %q %q %q", a, b, c)
	}
}

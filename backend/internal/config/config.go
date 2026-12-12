// Package config 는 환경 변수(.env 포함)에서 서버 설정을 읽는다.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"

	"github.com/joho/godotenv"
)

// Config 는 서버 실행에 필요한 설정이다.
type Config struct {
	Port           int    // SERVER_PORT
	MediaDir       string // MEDIA_DIR: 업로드한 원본 파일을 둘 폴더 (절대 경로로 바뀜)
	DataDir        string // DATA_DIR: SQLite 등 서버 데이터 폴더 (절대 경로로 바뀜)
	MaxUploadBytes int64  // MAX_UPLOAD_MB: 업로드 요청 하나의 최대 크기
}

// Load 는 현재 폴더의 .env 가 있으면 먼저 읽고(이미 있는 환경 변수가 우선),
// 환경 변수에서 설정을 만든다.
func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("read .env: %w", err)
	}
	return FromEnv(os.Getenv)
}

// FromEnv 는 getenv 로 값을 읽어 Config 를 만든다. 테스트에서 쓰기 쉽게 분리했다.
func FromEnv(getenv func(string) string) (Config, error) {
	port, err := intVar(getenv, "SERVER_PORT", 8080)
	if err != nil {
		return Config{}, err
	}
	if port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("SERVER_PORT: %d is out of range", port)
	}
	maxMB, err := intVar(getenv, "MAX_UPLOAD_MB", 4096)
	if err != nil {
		return Config{}, err
	}
	if maxMB < 1 {
		return Config{}, fmt.Errorf("MAX_UPLOAD_MB: must be at least 1")
	}
	mediaDir, err := absDir(getenv, "MEDIA_DIR", "./media")
	if err != nil {
		return Config{}, err
	}
	dataDir, err := absDir(getenv, "DATA_DIR", "./data")
	if err != nil {
		return Config{}, err
	}
	return Config{
		Port:           port,
		MediaDir:       mediaDir,
		DataDir:        dataDir,
		MaxUploadBytes: int64(maxMB) << 20,
	}, nil
}

func intVar(getenv func(string) string, key string, def int) (int, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %q is not a number", key, v)
	}
	return n, nil
}

func absDir(getenv func(string) string, key, def string) (string, error) {
	v := getenv(key)
	if v == "" {
		v = def
	}
	abs, err := filepath.Abs(v)
	if err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}
	return abs, nil
}

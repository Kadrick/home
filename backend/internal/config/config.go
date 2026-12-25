// Package config 는 환경 변수(.env 포함)에서 서버 설정을 읽는다.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// Config 는 서버 실행에 필요한 설정이다.
type Config struct {
	BindAddr       string // BIND_ADDR: 관리용 서버가 받을 주소 (기본 0.0.0.0 = 모든 네트워크)
	Port           int    // SERVER_PORT: 관리용 서버(업로드·삭제·편집 포함) 포트
	GalleryAddr    string // GALLERY_BIND_ADDR: 공개 갤러리 서버가 받을 주소 (기본 127.0.0.1)
	GalleryPort    int    // GALLERY_PORT: 공개 갤러리 서버(읽기 전용) 포트. 0 이면 끈다
	MediaDir       string // MEDIA_DIR: 업로드한 원본 파일을 둘 폴더 (절대 경로로 바뀜)
	DataDir        string // DATA_DIR: SQLite 등 서버 데이터 폴더 (절대 경로로 바뀜)
	LogDir         string // LOG_DIR: 서비스로 실행할 때 로그 파일 폴더 (절대 경로로 바뀜)
	LogKeepDays    int    // LOG_KEEP_DAYS: 로그를 보관할 날수. 0 이면 지우지 않는다
	MaxUploadBytes int64  // MAX_UPLOAD_MB: 업로드 요청 하나의 최대 크기
	Role           string // ROLE: server(기본) | backup (다른 PC 의 백업을 받기만 하는 수신기)
}

// DefaultLogKeepDays 는 로그를 보관하는 기본 날수다.
const DefaultLogKeepDays = 30

// 역할 값.
const (
	RoleServer = "server"
	RoleBackup = "backup"
)

// Load 는 현재 폴더의 .env 가 있으면 먼저 읽고(이미 있는 환경 변수가 우선),
// 환경 변수에서 설정을 만든다.
func Load() (Config, error) {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Config{}, fmt.Errorf("read .env: %w", err)
	}
	return FromEnv(os.Getenv)
}

// FromEnv 는 getenv 로 값을 읽어 Config 를 만든다. 테스트에서 쓰기 쉽게 분리했다.
func FromEnv(getenv func(string) string) (Config, error) { return fromEnv(getenv, "") }

// fromEnv 는 base 폴더를 기준으로 상대 경로를 푼다. base 가 비어 있으면 현재 폴더 기준이다.
func fromEnv(getenv func(string) string, base string) (Config, error) {
	port, err := intVar(getenv, "SERVER_PORT", 8080)
	if err != nil {
		return Config{}, err
	}
	if port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("SERVER_PORT: %d is out of range", port)
	}
	bindAddr, err := hostVar(getenv, "BIND_ADDR", "0.0.0.0")
	if err != nil {
		return Config{}, err
	}
	galleryAddr, err := hostVar(getenv, "GALLERY_BIND_ADDR", "127.0.0.1")
	if err != nil {
		return Config{}, err
	}
	galleryPort, err := intVar(getenv, "GALLERY_PORT", 0)
	if err != nil {
		return Config{}, err
	}
	if galleryPort < 0 || galleryPort > 65535 {
		return Config{}, fmt.Errorf("GALLERY_PORT: %d is out of range (0 = off)", galleryPort)
	}
	if galleryPort == port {
		return Config{}, fmt.Errorf("GALLERY_PORT: must differ from SERVER_PORT (%d)", port)
	}
	maxMB, err := intVar(getenv, "MAX_UPLOAD_MB", 4096)
	if err != nil {
		return Config{}, err
	}
	if maxMB < 1 {
		return Config{}, fmt.Errorf("MAX_UPLOAD_MB: must be at least 1")
	}
	mediaDir, err := absDir(getenv, base, "MEDIA_DIR", "./media")
	if err != nil {
		return Config{}, err
	}
	dataDir, err := absDir(getenv, base, "DATA_DIR", "./data")
	if err != nil {
		return Config{}, err
	}
	logDir, err := absDir(getenv, base, "LOG_DIR", "./logs")
	if err != nil {
		return Config{}, err
	}
	keepDays, err := intVar(getenv, "LOG_KEEP_DAYS", DefaultLogKeepDays)
	if err != nil {
		return Config{}, err
	}
	if keepDays < 0 || keepDays > 3650 {
		return Config{}, fmt.Errorf("LOG_KEEP_DAYS: %d is out of range", keepDays)
	}
	role := strings.ToLower(strings.TrimSpace(getenv("ROLE")))
	switch role {
	case "":
		role = RoleServer
	case RoleServer, RoleBackup:
	default:
		return Config{}, fmt.Errorf("ROLE: %q must be server or backup", getenv("ROLE"))
	}
	return Config{
		Role:           role,
		BindAddr:       bindAddr,
		Port:           port,
		GalleryAddr:    galleryAddr,
		GalleryPort:    galleryPort,
		MediaDir:       mediaDir,
		DataDir:        dataDir,
		LogDir:         logDir,
		LogKeepDays:    keepDays,
		MaxUploadBytes: int64(maxMB) << 20,
	}, nil
}

// Addr 는 관리용 서버의 listen 주소다 (예: "0.0.0.0:8080").
func (c Config) Addr() string { return net.JoinHostPort(c.BindAddr, fmt.Sprint(c.Port)) }

// GalleryListenAddr 는 공개 갤러리 서버의 listen 주소다. 꺼져 있으면 빈 문자열이다.
func (c Config) GalleryListenAddr() string {
	if c.GalleryPort == 0 {
		return ""
	}
	return net.JoinHostPort(c.GalleryAddr, fmt.Sprint(c.GalleryPort))
}

// hostVar 는 IP 주소 값을 읽는다 (예: 0.0.0.0, 127.0.0.1, 100.x.y.z, ::).
func hostVar(getenv func(string) string, key, def string) (string, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	if net.ParseIP(v) == nil {
		return "", fmt.Errorf("%s: %q is not an IP address", key, v)
	}
	return v, nil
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

func absDir(getenv func(string) string, base, key, def string) (string, error) {
	v := getenv(key)
	if v == "" {
		v = def
	}
	if base != "" && !filepath.IsAbs(v) {
		v = filepath.Join(base, v)
	}
	abs, err := filepath.Abs(v)
	if err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}
	return abs, nil
}

package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/joho/godotenv"

	"github.com/Kadrick/home/backend/internal/backup"
	"github.com/Kadrick/home/backend/internal/storage"
)

// FileName 은 서비스로 설치했을 때 쓰는 설정 파일 이름이다.
const FileName = "home.env"

// Keys 는 설정 파일에 쓸 수 있는 키 목록이다. 오타로 엉뚱한 키가 들어가지 않게 이것만 받는다.
var Keys = append([]string{
	"BIND_ADDR", "SERVER_PORT", "GALLERY_PORT", "GALLERY_BIND_ADDR",
	"PUBLIC_URL", "TRUSTED_PROXIES",
	"MEDIA_DIR", "DATA_DIR", "LOG_DIR", "LOG_KEEP_DAYS", "MAX_UPLOAD_MB",
	// 자동 태깅 (internal/autotag)
	"AUTOTAG_ANALYZERS", "AUTOTAG_MIN_CONFIDENCE", "AUTOTAG_TIMEOUT_SEC", "AUTOTAG_COMMAND", "AUTOTAG_DEVICE", "AUTOTAG_CLAUDE_MODEL",
	// 자동 보정 (internal/autoadjust)
	"AUTOADJUST", "AUTOADJUST_COMMAND", "AUTOADJUST_PRIOR", "AUTOADJUST_RETRAIN_EVERY", "AUTOADJUST_TIMEOUT_SEC",
	"AUTOADJUST_TEACHER", "AUTOADJUST_TEACHER_MODEL", "AUTOADJUST_TEACHER_STYLE",
	// 인물 분리 (internal/cutout)
	"CUTOUT_COMMAND", "CUTOUT_DEVICE",
	// Claude API 키 (자동 태깅 claude, 자동 보정 teacher). Anthropic SDK 가 환경 변수에서 읽는다
	"ANTHROPIC_API_KEY",
	// 이 기계의 역할: server(기본, 미디어 서버) | backup (다른 PC 의 백업을 받는 수신기)
	"ROLE",
	// 원본 사진 저장소 (internal/storage): STORAGE=local(기본)|s3|ftp, S3_*, FTP_*
}, append(storage.EnvKeys,
	// 매일 백업 (internal/backup): BACKUP_URL, BACKUP_TOKEN, BACKUP_DIR, BACKUP_AT, ...
	backup.EnvKeys...)...)

// pathKeys 는 경로 값을 갖는 키다. Windows 의 \ 는 / 로 바꿔 저장한다 (.env 파서가 \ 를 이스케이프로 볼 수 있어서).
var pathKeys = []string{"MEDIA_DIR", "DATA_DIR", "LOG_DIR", "BACKUP_DIR"}

// DefaultDir 는 OS 별 설정 폴더다. 설정 파일과, 따로 지정하지 않았을 때 data·logs·media 폴더가 여기에 생긴다.
//
//   - Windows: %ProgramData%\HomeMedia  (보통 C:\ProgramData\HomeMedia)
//   - macOS:   /Library/Application Support/HomeMedia
//   - Linux:   /etc/home-media  (데이터는 /var/lib/home-media)
func DefaultDir() string {
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("ProgramData")
		if base == "" {
			base = `C:\ProgramData`
		}
		return filepath.Join(base, "HomeMedia")
	case "darwin":
		return "/Library/Application Support/HomeMedia"
	default:
		return "/etc/home-media"
	}
}

// DefaultFilePath 는 OS 별 기본 설정 파일 경로다.
func DefaultFilePath() string { return filepath.Join(DefaultDir(), FileName) }

// defaultDataBase 는 설정 파일 모드에서 data·logs·media 기본 폴더를 만들 위치다.
// Linux 는 /etc 에 데이터를 두지 않도록 /var/lib 을 쓰고, 나머지는 설정 파일 옆에 둔다.
func defaultDataBase(configPath string) string {
	if runtime.GOOS == "linux" && filepath.Clean(configPath) == filepath.Clean(DefaultFilePath()) {
		return "/var/lib/home-media"
	}
	return filepath.Dir(configPath)
}

// DataBase 는 설정 파일을 쓰는 설치에서 따로 지정하지 않은 폴더(data, logs, autotag 등)가 생기는 곳이다.
func DataBase(configPath string) string { return defaultDataBase(configPath) }

// LoadFile 은 설정 파일에서 설정을 읽는다. 서비스로 실행할 때 쓴다.
// 값 우선순위: 환경 변수 → 설정 파일 → 기본값.
// 상대 경로와 경로 기본값(./media, ./data, ./logs)은 현재 폴더가 아니라 설정 파일 위치를 기준으로 한다
// (Windows 서비스는 현재 폴더가 C:\Windows\System32 라서).
func LoadFile(path string) (Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Config{}, err
	}
	vals, err := godotenv.Read(abs)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", abs, err)
	}
	return fromFileValues(abs, vals, os.LookupEnv)
}

func fromFileValues(path string, vals map[string]string, lookup func(string) (string, bool)) (Config, error) {
	getenv := func(k string) string {
		if v, ok := lookup(k); ok && v != "" {
			return v
		}
		return vals[k]
	}
	return fromEnv(getenv, defaultDataBase(path))
}

// ExportFile 은 설정 파일의 값을 이 프로세스의 환경 변수로 올린다. 이미 값이 있는 환경 변수는 그대로 둔다
// (LoadFile 과 같은 우선순위). 서비스로 실행할 때 Config 밖에서 환경 변수를 직접 읽는 설정
// (AUTOTAG_*, AUTOADJUST*, Anthropic SDK 가 읽는 ANTHROPIC_API_KEY)과 서버가 띄우는 학습기·분석기
// 프로그램도 home.env 값을 보게 하려고 쓴다.
func ExportFile(path string) error { return new(Environment).Apply(path) }

// Set 은 설정 파일의 값을 바꾼다. 파일이 없으면 기본 내용으로 새로 만든다.
// 주석과 다른 줄은 그대로 두고, 바꾼 결과가 올바른 설정인지 확인한 뒤에만 저장한다.
// 저장은 임시 파일에 쓰고 바꿔치기해서 중간에 꺼져도 파일이 깨지지 않는다.
// 빈 값("")을 주면 그 키를 기본값으로 되돌린다(줄을 지운다).
func Set(path string, updates map[string]string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	for k, v := range updates {
		if !slices.Contains(Keys, k) {
			return fmt.Errorf("unknown setting %q (known: %s)", k, strings.Join(Keys, ", "))
		}
		if strings.ContainsAny(v, "'\r\n") {
			return fmt.Errorf("%s: value must not contain single quotes or line breaks", k)
		}
		if slices.Contains(pathKeys, k) {
			updates[k] = strings.ReplaceAll(v, `\`, "/")
		}
	}

	old, err := os.ReadFile(abs)
	if errors.Is(err, fs.ErrNotExist) {
		old = []byte(defaultFileContent)
	} else if err != nil {
		return err
	}
	content := applyUpdates(old, updates)

	vals, err := godotenv.Unmarshal(string(content))
	if err != nil {
		return fmt.Errorf("config would not parse: %w", err)
	}
	// 환경 변수는 보지 않고 파일 내용만으로 검사한다.
	noEnv := func(string) (string, bool) { return "", false }
	if _, err := fromFileValues(abs, vals, noEnv); err != nil {
		return err
	}
	if _, err := storage.ConfigFromEnv(func(k string) string { return vals[k] }); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	return writeAtomic(abs, content)
}

// Read 는 설정 파일의 값을 그대로 읽는다 (기본값은 채우지 않음).
func Read(path string) (map[string]string, error) { return godotenv.Read(path) }

// Restore 는 설정 파일을 예전 내용으로 되돌린다. 되돌리기 전 내용은 <파일>.failed 로 남긴다.
func Restore(path string, content []byte) error {
	if cur, err := os.ReadFile(path); err == nil {
		if err := writeAtomic(path+".failed", cur); err != nil {
			return err
		}
	}
	return writeAtomic(path, content)
}

var lineKey = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=`)

func applyUpdates(old []byte, updates map[string]string) []byte {
	var out bytes.Buffer
	done := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(old))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	nl := "\n"
	if bytes.Contains(old, []byte("\r\n")) {
		nl = "\r\n"
	}
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if m := lineKey.FindStringSubmatch(line); m != nil {
			if v, ok := updates[m[1]]; ok {
				if done[m[1]] || v == "" {
					continue // 같은 키가 여러 줄이면 첫 줄만 남기고, 빈 값이면 줄을 지운다
				}
				done[m[1]] = true
				line = formatLine(m[1], v)
			}
		}
		out.WriteString(line + nl)
	}
	keys := make([]string, 0, len(updates))
	for k := range updates {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !done[k] && updates[k] != "" {
			out.WriteString(formatLine(k, updates[k]) + nl)
		}
	}
	return out.Bytes()
}

func formatLine(k, v string) string {
	if strings.ContainsAny(v, " #\t\"") {
		return k + "='" + v + "'"
	}
	return k + "=" + v
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // 이름을 바꾼 뒤에는 없는 파일이라 무시된다
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// defaultFileContent 는 설정 파일을 처음 만들 때 쓰는 내용이다.
// 경로를 비워 두면 설정 파일 옆(Linux 는 /var/lib/home-media)의 media, data, logs 폴더를 쓴다.
const defaultFileContent = `# Home Media Server settings
# Change with:  home config set KEY=VALUE   then:  home service restart
# Docs: https://github.com/Kadrick/home/blob/main/docs/deployment.md

# Admin server (upload, delete, edit). Keep it on the home network / Tailscale only.
BIND_ADDR=0.0.0.0
SERVER_PORT=8080

# Read-only public gallery server. 0 = off
GALLERY_PORT=0
GALLERY_BIND_ADDR=127.0.0.1

# Where uploaded media goes (a big disk), e.g. D:/media
# Empty = "media" folder next to this file
MEDIA_DIR=

# Database and thumbnails (back this up). Empty = "data" folder next to this file
DATA_DIR=

# Log files when running as a service. Empty = "logs" folder next to this file
LOG_DIR=
# Days to keep logs. 0 = never delete
LOG_KEEP_DAYS=30

MAX_UPLOAD_MB=4096

# Where original photos are kept: local (MEDIA_DIR, default), s3 (S3-compatible: AWS, R2, B2, MinIO, NAS)
# or ftp (FTP server on another PC). See .env.example in the repository, e.g.
#   STORAGE=ftp  FTP_ADDR=192.168.0.20  FTP_USER=home  FTP_PASSWORD=...  FTP_DIR=/photos
# After switching, run:  home storage check   then:  home storage migrate
STORAGE=

# Auto tagging and auto adjust (see .env.example in the repository for details), e.g.
#   AUTOTAG_ANALYZERS=builtin,claude
#   AUTOADJUST=command
#   AUTOADJUST_COMMAND=py C:/src/home/backend/tools/autoadjust/autoadjust.py
#   AUTOADJUST_TEACHER=claude
#   ANTHROPIC_API_KEY=...
# Relative paths in commands start from this folder. Absolute paths are safest.

# Daily backup to another PC (see docs/backup.md). On the backup PC run:
#   home service install --role backup --backup-dir D:/HomeBackup
# then copy the address and token it prints here, e.g.
#   BACKUP_URL=http://192.168.0.20:8091
#   BACKUP_TOKEN=...
#   BACKUP_AT=03:00
BACKUP_URL=
`

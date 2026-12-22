// Package backup 은 서버의 사진 원본과 DB 를 다른 기계(예: 집의 남는 랩탑)에 매일 복사한다.
//
// 보내는 쪽(서버)은 Runner 와 Scheduler, 받는 쪽(랩탑)은 Receiver 다. 받는 쪽은 같은 home 실행 파일을
// ROLE=backup 으로 띄운 것이어서, 랩탑에 따로 FTP·공유 폴더를 설정할 필요가 없다.
//
// 백업 폴더 모양 (받는 쪽 BACKUP_DIR, 또는 BACKUP_TARGET=local 의 BACKUP_DIR):
//
//	originals/YYYY/MM/<id>.<ext>          원본 (MEDIA_DIR 과 같은 모양. 서버에서 지워도 백업에서는 지우지 않는다)
//	snapshots/<YYYYMMDD-HHMMSS>/media.db  그날의 DB 사본 (VACUUM INTO 로 만든 일관된 사본)
//	snapshots/<...>/data/...              DATA_DIR 의 나머지 작은 파일 (자동 보정 모델 등)
//	snapshots/<...>/manifest.json         다 보낸 뒤 마지막에 쓴다. 이것이 있는 스냅숏만 온전하다
//
// 썸네일(MEDIA_DIR/derived)은 원본에서 다시 만들 수 있어서 보내지 않는다.
package backup

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Kadrick/home/backend/internal/storage"
)

// 받는 쪽 기본 포트. 서버(8080)와 겹치지 않게.
const DefaultReceiverPort = 8091

// MinTokenLen 은 BACKUP_TOKEN 의 최소 길이다.
const MinTokenLen = 16

// EnvKeys 는 이 패키지가 읽는 설정 키다 (home.env 에 쓸 수 있는 키 목록에 들어간다).
var EnvKeys = append([]string{
	"BACKUP_TARGET", "BACKUP_URL", "BACKUP_TOKEN", "BACKUP_DIR", "BACKUP_AT", "BACKUP_KEEP",
}, prefixedStorageKeys()...)

// prefixedStorageKeys 는 BACKUP_TARGET=ftp|s3 일 때 쓰는 키다: 원본 저장소의 FTP_*, S3_* 앞에 BACKUP_ 을 붙인 것.
func prefixedStorageKeys() []string {
	var out []string
	for _, k := range storage.EnvKeys {
		if k == "STORAGE" || k == "STORAGE_CACHE_MB" {
			continue
		}
		out = append(out, "BACKUP_"+k)
	}
	return out
}

// Config 는 백업 설정이다.
type Config struct {
	// Target 은 보낼 곳의 종류다: "" (끔), home (랩탑에서 도는 home 수신기, BACKUP_URL),
	// local (이 PC 의 폴더·외장 디스크, BACKUP_DIR), ftp, s3 (BACKUP_FTP_*, BACKUP_S3_*).
	Target string
	URL    string // BACKUP_URL: 수신기 주소, 예 http://192.168.0.20:8091
	Token  string // BACKUP_TOKEN: 수신기와 같은 값
	Dir    string // BACKUP_DIR: local 일 때 보낼 폴더, 받는 쪽(ROLE=backup)에서는 받아 둘 폴더
	Hour   int    // BACKUP_AT 의 시 (기본 03:00)
	Minute int
	Keep   int // BACKUP_KEEP: DB 스냅숏을 몇 개까지 남길지 (기본 14)

	store storage.Config // ftp, s3 일 때
}

// ConfigFromEnv 는 getenv 로 설정을 읽고 확인한다.
// BACKUP_TARGET 을 비워 두면 BACKUP_URL 이 있을 때 home, 없으면 끈다.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{
		Target: strings.ToLower(strings.TrimSpace(getenv("BACKUP_TARGET"))),
		URL:    strings.TrimRight(strings.TrimSpace(getenv("BACKUP_URL")), "/"),
		Token:  strings.TrimSpace(getenv("BACKUP_TOKEN")),
		Dir:    strings.TrimSpace(getenv("BACKUP_DIR")),
		Hour:   3,
		Keep:   14,
	}
	if c.Target == "" && c.URL != "" {
		c.Target = "home"
	}
	if v := strings.TrimSpace(getenv("BACKUP_AT")); v != "" {
		h, m, err := parseClock(v)
		if err != nil {
			return Config{}, err
		}
		c.Hour, c.Minute = h, m
	}
	if v := strings.TrimSpace(getenv("BACKUP_KEEP")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("BACKUP_KEEP: %q must be a number of 1 or more", v)
		}
		c.Keep = n
	}

	switch c.Target {
	case "", "off":
		c.Target = ""
	case "home":
		if c.URL == "" {
			return Config{}, fmt.Errorf("BACKUP_TARGET=home needs BACKUP_URL (the backup PC, e.g. http://192.168.0.20:%d)", DefaultReceiverPort)
		}
		if !strings.HasPrefix(c.URL, "http://") && !strings.HasPrefix(c.URL, "https://") {
			return Config{}, fmt.Errorf("BACKUP_URL: %q must start with http:// or https://", c.URL)
		}
		if len(c.Token) < MinTokenLen {
			return Config{}, fmt.Errorf("BACKUP_TOKEN must be set to the same value as on the backup PC (at least %d characters)", MinTokenLen)
		}
	case "local":
		if c.Dir == "" {
			return Config{}, fmt.Errorf("BACKUP_TARGET=local needs BACKUP_DIR (a folder or external disk, e.g. E:/HomeBackup)")
		}
	case "ftp", "s3":
		getenv2 := func(k string) string {
			switch k {
			case "STORAGE":
				return c.Target
			case "STORAGE_CACHE_MB":
				return "0"
			}
			return getenv("BACKUP_" + k)
		}
		st, err := storage.ConfigFromEnv(getenv2)
		if err != nil {
			return Config{}, fmt.Errorf("backup (BACKUP_TARGET=%s, keys start with BACKUP_, e.g. BACKUP_FTP_ADDR): %w", c.Target, err)
		}
		c.store = st
	default:
		return Config{}, fmt.Errorf("BACKUP_TARGET: %q must be home, local, ftp, s3 or off", c.Target)
	}
	return c, nil
}

// Enabled 는 백업이 켜져 있는지다.
func (c Config) Enabled() bool { return c.Target != "" }

// Schedule 은 "03:00" 모양의 매일 백업 시각이다.
func (c Config) Schedule() string { return fmt.Sprintf("%02d:%02d", c.Hour, c.Minute) }

// BuildTarget 은 보낼 곳을 만든다.
func (c Config) BuildTarget() (Target, error) {
	switch c.Target {
	case "home":
		return NewHTTPTarget(c.URL, c.Token, nil), nil
	case "local":
		return StoreTarget{Store: storage.NewLocal(c.Dir)}, nil
	case "ftp", "s3":
		st, err := c.store.Build("")
		if err != nil {
			return nil, err
		}
		return StoreTarget{Store: st}, nil
	}
	return nil, fmt.Errorf("backup is off (set BACKUP_URL and BACKUP_TOKEN, or BACKUP_TARGET)")
}

func parseClock(v string) (int, int, error) {
	hs, ms, ok := strings.Cut(v, ":")
	h, err1 := strconv.Atoi(hs)
	m, err2 := strconv.Atoi(ms)
	if !ok || err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("BACKUP_AT: %q must be a time like 03:00", v)
	}
	return h, m, nil
}

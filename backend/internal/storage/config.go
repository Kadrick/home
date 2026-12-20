package storage

import (
	"fmt"
	"strconv"
	"strings"
)

// Config 는 원본 파일 저장소 설정이다 (환경 변수 또는 home.env).
type Config struct {
	Kind       string // STORAGE: local(기본) | s3 | ftp
	CacheBytes int64  // STORAGE_CACHE_MB: 원격 저장소일 때 이 PC 에 둘 원본 사본의 최대 크기
	S3         S3Config
	FTP        FTPConfig
}

// EnvKeys 는 이 패키지가 읽는 설정 키다 (home.env 에 쓸 수 있는 키 목록에 들어간다).
var EnvKeys = []string{
	"STORAGE", "STORAGE_CACHE_MB",
	"S3_ENDPOINT", "S3_REGION", "S3_BUCKET", "S3_PREFIX", "S3_ACCESS_KEY_ID", "S3_SECRET_ACCESS_KEY", "S3_PATH_STYLE",
	"FTP_ADDR", "FTP_USER", "FTP_PASSWORD", "FTP_DIR", "FTP_TLS", "FTP_TLS_SKIP_VERIFY",
}

// ConfigFromEnv 는 getenv 로 설정을 읽고 확인한다.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{Kind: strings.ToLower(strings.TrimSpace(getenv("STORAGE")))}
	if c.Kind == "" {
		c.Kind = "local"
	}
	mb := 2048
	if v := getenv("STORAGE_CACHE_MB"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return Config{}, fmt.Errorf("STORAGE_CACHE_MB: %q is not a number (0 or more)", v)
		}
		mb = n
	}
	c.CacheBytes = int64(mb) << 20

	switch c.Kind {
	case "local":
	case "s3":
		endpoint, secure := strings.TrimSpace(getenv("S3_ENDPOINT")), true
		switch {
		case strings.HasPrefix(endpoint, "https://"):
			endpoint = strings.TrimPrefix(endpoint, "https://")
		case strings.HasPrefix(endpoint, "http://"):
			endpoint, secure = strings.TrimPrefix(endpoint, "http://"), false
		}
		endpoint = strings.TrimRight(endpoint, "/")
		if strings.Contains(endpoint, "/") {
			return Config{}, fmt.Errorf("S3_ENDPOINT: %q must be a host[:port] without a path (put the folder in S3_PREFIX)", getenv("S3_ENDPOINT"))
		}
		pathStyle, err := boolVar(getenv, "S3_PATH_STYLE")
		if err != nil {
			return Config{}, err
		}
		c.S3 = S3Config{
			Endpoint: endpoint, Secure: secure,
			Region:    getenv("S3_REGION"),
			Bucket:    strings.TrimSpace(getenv("S3_BUCKET")),
			Prefix:    strings.Trim(getenv("S3_PREFIX"), "/"),
			AccessKey: getenv("S3_ACCESS_KEY_ID"),
			SecretKey: getenv("S3_SECRET_ACCESS_KEY"),
			PathStyle: pathStyle,
		}
		var missing []string
		for k, v := range map[string]string{"S3_ENDPOINT": endpoint, "S3_BUCKET": c.S3.Bucket, "S3_ACCESS_KEY_ID": c.S3.AccessKey, "S3_SECRET_ACCESS_KEY": c.S3.SecretKey} {
			if v == "" {
				missing = append(missing, k)
			}
		}
		if len(missing) > 0 {
			return Config{}, fmt.Errorf("STORAGE=s3 needs %s", strings.Join(sorted(missing), ", "))
		}
	case "ftp":
		skip, err := boolVar(getenv, "FTP_TLS_SKIP_VERIFY")
		if err != nil {
			return Config{}, err
		}
		c.FTP = FTPConfig{
			Addr:          strings.TrimSpace(getenv("FTP_ADDR")),
			User:          getenv("FTP_USER"),
			Password:      getenv("FTP_PASSWORD"),
			Dir:           getenv("FTP_DIR"),
			TLS:           strings.ToLower(strings.TrimSpace(getenv("FTP_TLS"))),
			TLSSkipVerify: skip,
		}
		if strings.HasPrefix(c.FTP.Addr, "ftp://") || strings.HasPrefix(c.FTP.Addr, "ftps://") {
			return Config{}, fmt.Errorf("FTP_ADDR: write only host[:port], e.g. 192.168.0.20:21 (use FTP_TLS for FTPS)")
		}
		if c.FTP.Addr == "" {
			return Config{}, fmt.Errorf("STORAGE=ftp needs FTP_ADDR")
		}
		if _, err := NewFTP(c.FTP); err != nil { // FTP_TLS 값 확인
			return Config{}, err
		}
	default:
		return Config{}, fmt.Errorf("STORAGE: %q is not local, s3 or ftp", c.Kind)
	}
	return c, nil
}

// Build 는 설정대로 Store 를 만든다. mediaDir 은 local 일 때 원본을 두는 폴더다.
func (c Config) Build(mediaDir string) (Store, error) {
	switch c.Kind {
	case "s3":
		return NewS3(c.S3)
	case "ftp":
		return NewFTP(c.FTP)
	default:
		return NewLocal(mediaDir), nil
	}
}

func boolVar(getenv func(string) string, key string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(getenv(key))) {
	case "", "0", "false", "no", "off":
		return false, nil
	case "1", "true", "yes", "on":
		return true, nil
	}
	return false, fmt.Errorf("%s: %q is not true or false", key, getenv(key))
}

func sorted(s []string) []string {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
	return s
}

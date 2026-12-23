package settings

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kadrick/home/backend/internal/config"
)

const secret = "sk-do-not-show"

// newManager 는 content 로 설정 파일을 만들고, 서버가 시작할 때처럼 환경 변수로 올린다.
func newManager(t *testing.T, content string) *Manager {
	t.Helper()
	for _, k := range config.Keys { // 테스트가 끝나면 원래 환경으로 돌아간다
		if _, ok := os.LookupEnv(k); !ok {
			t.Setenv(k, "")
		}
	}
	path := filepath.Join(t.TempDir(), config.FileName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	env := &config.Environment{}
	if err := env.Apply(path); err != nil {
		t.Fatal(err)
	}
	m, err := New(path, env)
	if err != nil {
		t.Fatal(err)
	}
	m.listen = func(string) error { return nil }
	return m
}

func find(t *testing.T, vals []Value, key string) Value {
	t.Helper()
	for _, v := range vals {
		if v.Key == key {
			return v
		}
	}
	t.Fatalf("%s not listed", key)
	return Value{}
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	var se *Error
	if !errors.As(err, &se) || se.Code != code {
		t.Fatalf("err = %v, want code %s", err, code)
	}
}

func TestSaveAndPending(t *testing.T) {
	m := newManager(t, "# my note\nSERVER_PORT=8080\nMEDIA_DIR=D:/media\n")
	vals, err := m.Save(map[string]string{"SERVER_PORT": "9000", "AUTOTAG_ANALYZERS": "off", "MAX_UPLOAD_MB": "4096"})
	if err != nil {
		t.Fatal(err)
	}
	if v := find(t, vals, "SERVER_PORT"); v.Value != "9000" || !v.Pending {
		t.Errorf("SERVER_PORT = %+v", v)
	}
	if v := find(t, vals, "MAX_UPLOAD_MB"); v.Pending {
		t.Errorf("기본값과 같은 값은 바뀐 것이 아닙니다: %+v", v)
	}
	if p, _ := m.Pending(); !p {
		t.Error("저장한 뒤에는 다시 시작이 필요해야 합니다")
	}
	b, _ := os.ReadFile(m.Path())
	if s := string(b); !strings.Contains(s, "# my note") || !strings.Contains(s, "MEDIA_DIR=D:/media") || strings.Contains(s, "MAX_UPLOAD_MB") {
		t.Errorf("다른 줄은 그대로여야 합니다:\n%s", s)
	}
	// 원래대로 돌려놓으면 다시 시작할 필요가 없다.
	if _, err := m.Save(map[string]string{"SERVER_PORT": "8080", "AUTOTAG_ANALYZERS": "builtin"}); err != nil {
		t.Fatal(err)
	}
	if v := find(t, must(m.List()), "AUTOTAG_ANALYZERS"); v.Pending {
		t.Errorf("AUTOTAG_ANALYZERS = %+v", v)
	}
}

func must(v []Value, err error) []Value {
	if err != nil {
		panic(err)
	}
	return v
}

// 로그인이 없는 화면이라, 프로그램 실행·비밀값·폴더·저장소 주소는 절대 바꿀 수 없어야 한다.
func TestSaveRefusesOtherKeys(t *testing.T) {
	m := newManager(t, "SERVER_PORT=8080\n")
	before, _ := os.ReadFile(m.Path())
	for _, k := range []string{"AUTOTAG_COMMAND", "AUTOADJUST_COMMAND", "CUTOUT_COMMAND", "ANTHROPIC_API_KEY", "MEDIA_DIR", "DATA_DIR",
		"LOG_DIR", "BIND_ADDR", "GALLERY_BIND_ADDR", "STORAGE", "S3_ENDPOINT", "FTP_ADDR", "FTP_PASSWORD", "PUBLIC_URL", "PATH",
		"ROLE", "BACKUP_URL", "BACKUP_TOKEN", "BACKUP_DIR"} {
		_, err := m.Save(map[string]string{k: "x", "SERVER_PORT": "9000"})
		wantCode(t, err, "unknown_setting")
	}
	if after, _ := os.ReadFile(m.Path()); string(after) != string(before) {
		t.Errorf("하나라도 틀리면 아무것도 저장하지 않아야 합니다:\n%s", after)
	}
}

func TestSaveRejectsBadValues(t *testing.T) {
	m := newManager(t, "SERVER_PORT=8080\n")
	for _, c := range []struct{ key, value, code string }{
		{"SERVER_PORT", "70000", "invalid_setting"},
		{"SERVER_PORT", "abc", "invalid_setting"},
		{"GALLERY_PORT", "8080", "invalid_setting"}, // 관리용 포트와 같음
		{"MAX_UPLOAD_MB", "0", "invalid_setting"},
		{"MAX_UPLOAD_MB", "10\nMEDIA_DIR=/x", "invalid_setting"},
		{"AUTOTAG_MIN_CONFIDENCE", "1.5", "invalid_setting"},
		{"AUTOTAG_MIN_CONFIDENCE", "NaN", "invalid_setting"},
		{"CUTOUT_DEVICE", "tpu", "invalid_setting"},
		{"AUTOADJUST_PRIOR", "x", "invalid_setting"},
		{"AUTOTAG_ANALYZERS", "builtin,builtin", "invalid_setting"},
		{"AUTOTAG_ANALYZERS", "builtin,claude", NeedsAPIKey},
		{"AUTOADJUST", "command", NeedsCommand},
	} {
		_, err := m.Save(map[string]string{c.key: c.value})
		var se *Error
		if !errors.As(err, &se) || se.Code != c.code || se.Key != c.key {
			t.Errorf("%s=%q: err = %#v, want %s", c.key, c.value, err, c.code)
		}
	}
}

func TestPortInUse(t *testing.T) {
	m := newManager(t, "SERVER_PORT=8080\nGALLERY_PORT=8090\n")
	m.listen = func(string) error { return errors.New("in use") }
	_, err := m.Save(map[string]string{"SERVER_PORT": "9000"})
	wantCode(t, err, "port_in_use")
	// 지금 이 서버가 쓰는 두 포트를 서로 바꾸는 것은 된다.
	if _, err := m.Save(map[string]string{"SERVER_PORT": "8090", "GALLERY_PORT": "8080"}); err != nil {
		t.Errorf("swap: %v", err)
	}
}

func TestEnvironmentWins(t *testing.T) {
	t.Setenv("SERVER_PORT", "7000")
	m := newManager(t, "SERVER_PORT=8080\n")
	if v := find(t, must(m.List()), "SERVER_PORT"); v.Value != "7000" || !v.Fixed || v.Pending {
		t.Errorf("SERVER_PORT = %+v", v)
	}
	_, err := m.Save(map[string]string{"SERVER_PORT": "9000"})
	wantCode(t, err, "setting_fixed")
}

func TestSecretsAreNotListed(t *testing.T) {
	m := newManager(t, "ANTHROPIC_API_KEY="+secret+"\nFTP_PASSWORD="+secret+"\nAUTOTAG_COMMAND=py x.py\n")
	vals := must(m.List())
	for _, v := range vals {
		if strings.Contains(v.Value, secret) {
			t.Errorf("%s 에 비밀값이 보입니다", v.Key)
		}
	}
	// 키와 명령이 있으면 고를 수 있게 열린다.
	for _, o := range find(t, vals, "AUTOTAG_ANALYZERS").Options {
		if o.Blocked != "" {
			t.Errorf("%s blocked: %s", o.Value, o.Blocked)
		}
	}
}

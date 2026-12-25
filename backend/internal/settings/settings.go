// Package settings 는 웹 "서버" 화면에서 바꿀 수 있는 설정을 다룬다 (home.env 의 일부).
//
// 관리용 서버에는 로그인이 없다. 그래서 웹에서는 아래 Fields 에 있는 키만 바꿀 수 있고, 다음은 일부러 뺐다.
//   - 실행할 프로그램(AUTOTAG_COMMAND, AUTOADJUST_COMMAND, CUTOUT_COMMAND): 서비스 권한으로 아무 프로그램이나 띄울 수 있게 된다.
//   - 비밀값(API 키, 저장소 비밀번호)과 저장소 주소: 값을 보여주지도, 바꾸지도 않는다.
//   - 폴더와 BIND_ADDR: 잘못 바꾸면 사진이 안 보이거나 다른 기기에서 접속이 끊긴다.
//
// 이런 값은 서버 PC 에서 home config set 으로 바꾼다.
package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Kadrick/home/backend/internal/aidevice"
	"github.com/Kadrick/home/backend/internal/autoadjust"
	"github.com/Kadrick/home/backend/internal/autotag"
	"github.com/Kadrick/home/backend/internal/config"
)

// Kind 는 값의 모양이다.
type Kind string

const (
	KindInt    Kind = "int"
	KindNumber Kind = "number"
	KindChoice Kind = "choice"
	KindMulti  Kind = "multi" // 쉼표로 나눈 여러 개. 하나도 없으면 "off"
)

// Field 는 웹에서 바꿀 수 있는 설정 하나의 정의다.
type Field struct {
	Key     string
	Kind    Kind
	Default string
	Min     float64
	Max     float64
	Options []string // choice, multi
}

// Fields 는 웹에서 바꿀 수 있는 설정 전부다. 새 키를 넣기 전에 패키지 설명의 기준을 확인할 것.
var Fields = []Field{
	{Key: "SERVER_PORT", Kind: KindInt, Default: "8080", Min: 1, Max: 65535},
	{Key: "GALLERY_PORT", Kind: KindInt, Default: "0", Min: 0, Max: 65535},
	{Key: "MAX_UPLOAD_MB", Kind: KindInt, Default: "4096", Min: 1, Max: 1 << 20},
	{Key: "AUTOTAG_ANALYZERS", Kind: KindMulti, Default: "builtin", Options: []string{"builtin", "command", "claude"}},
	{Key: "AUTOTAG_MIN_CONFIDENCE", Kind: KindNumber, Default: "0.5", Min: 0, Max: 1},
	{Key: "AUTOTAG_DEVICE", Kind: KindChoice, Default: aidevice.Auto, Options: aidevice.Choices},
	{Key: "CUTOUT_DEVICE", Kind: KindChoice, Default: aidevice.Auto, Options: aidevice.Choices},
	{Key: "AUTOADJUST", Kind: KindChoice, Default: "builtin", Options: []string{"builtin", "command"}},
	{Key: "AUTOADJUST_PRIOR", Kind: KindChoice, Default: "", Options: append([]string{""}, autoadjust.Priors...)},
	{Key: "AUTOADJUST_RETRAIN_EVERY", Kind: KindInt, Default: "5", Min: 1, Max: 1000},
	{Key: "AUTOADJUST_TEACHER", Kind: KindChoice, Default: "", Options: []string{"", "claude"}},
	{Key: "LOG_KEEP_DAYS", Kind: KindChoice, Default: strconv.Itoa(config.DefaultLogKeepDays), Options: []string{"7", "30", "0"}},
}

// 막힌 선택지의 이유.
const (
	NeedsCommand = "needs_command" // 실행할 프로그램이 아직 설정되지 않음
	NeedsAPIKey  = "needs_api_key" // ANTHROPIC_API_KEY 가 없음
)

// Value 는 화면에 보낼 설정 하나의 지금 상태다.
type Value struct {
	Key     string   `json:"key"`
	Kind    Kind     `json:"kind"`
	Value   string   `json:"value"` // 설정 파일(없으면 기본값) 기준. 다시 시작하면 이 값이 된다
	Default string   `json:"default"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Options []Option `json:"options,omitempty"`
	// Fixed 면 바깥 환경 변수로 정해져 있어 여기서 바꿀 수 없다.
	Fixed bool `json:"fixed"`
	// Pending 이면 저장했지만 아직 다시 시작하지 않아 적용되지 않았다.
	Pending bool `json:"pending"`
}

// Option 은 고를 수 있는 값이다. Blocked 가 있으면 그 이유로 지금은 고를 수 없다.
type Option struct {
	Value   string `json:"value"`
	Blocked string `json:"blocked,omitempty"`
}

// Error 는 화면이 어느 칸이 왜 틀렸는지 보여줄 수 있는 오류다.
type Error struct {
	Code    string // invalid_setting, unknown_setting, setting_fixed, port_in_use, needs_command, needs_api_key, not_writable
	Key     string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Manager 는 설정 파일 하나를 읽고 고친다. 여러 고루틴에서 함께 써도 된다.
type Manager struct {
	path string
	env  *config.Environment

	mu      sync.Mutex
	running map[string]string // 서버가 시작할 때 읽은 파일 값
	listen  func(addr string) error
}

// New 는 path 의 지금 내용을 "실행 중인 값"으로 기억하는 Manager 를 만든다. 서버를 시작할 때마다 새로 만든다.
func New(path string, env *config.Environment) (*Manager, error) {
	vals, err := config.Read(path)
	if err != nil {
		return nil, err
	}
	return &Manager{path: path, env: env, running: vals, listen: tryListen}, nil
}

func tryListen(addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return l.Close()
}

// Path 는 설정 파일 위치다.
func (m *Manager) Path() string { return m.path }

// Pending 은 설정 파일이 서버를 시작한 뒤 바뀌었는지 알려준다 (home config set 으로 바꾼 것도 포함).
func (m *Manager) Pending() (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	vals, err := config.Read(m.path)
	if err != nil {
		return false, err
	}
	for _, k := range config.Keys {
		if vals[k] != m.running[k] && !m.env.Fixed(k) {
			return true, nil
		}
	}
	return false, nil
}

// List 는 웹에서 바꿀 수 있는 설정의 지금 상태다. 비밀값은 들어가지 않는다.
func (m *Manager) List() ([]Value, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.list()
}

func (m *Manager) list() ([]Value, error) {
	vals, err := config.Read(m.path)
	if err != nil {
		return nil, err
	}
	get := m.getter(vals)
	out := make([]Value, 0, len(Fields))
	for _, f := range Fields {
		v := Value{Key: f.Key, Kind: f.Kind, Value: f.show(get(f.Key)), Default: f.Default, Fixed: m.env.Fixed(f.Key)}
		if f.Kind == KindInt || f.Kind == KindNumber {
			v.Min, v.Max = &f.Min, &f.Max
		}
		for _, o := range f.Options {
			v.Options = append(v.Options, Option{Value: o, Blocked: blocked(f.Key, o, get)})
		}
		v.Pending = !v.Fixed && v.Value != f.show(m.running[f.Key])
		out = append(out, v)
	}
	return out, nil
}

// getter 는 서버가 다시 시작하면 보게 될 값이다: 바깥 환경 변수 → 파일.
func (m *Manager) getter(vals map[string]string) func(string) string {
	return func(k string) string {
		if m.env.Fixed(k) {
			return os.Getenv(k)
		}
		return vals[k]
	}
}

// show 는 파일에 적힌 값을 화면이 비교하기 쉬운 모양으로 맞춘다.
func (f Field) show(v string) string {
	v = strings.TrimSpace(v)
	if f.Kind == KindMulti || f.Kind == KindChoice {
		v = strings.ToLower(v)
	}
	if f.Kind == KindMulti {
		if v == "none" {
			return "off"
		}
		var parts []string
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, p)
			}
		}
		v = strings.Join(parts, ",")
	}
	if f.Key == "AUTOADJUST_TEACHER" && (v == "off" || v == "none") {
		return ""
	}
	if v == "" {
		return f.Default
	}
	return v
}

// blocked 는 선택지를 고르려면 먼저 서버 PC 에서 해 둬야 할 일이 있는지 알려준다.
func blocked(key, option string, get func(string) string) string {
	switch {
	case option == "claude" && get("ANTHROPIC_API_KEY") == "":
		return NeedsAPIKey
	case option == "command" && key == "AUTOTAG_ANALYZERS" && strings.TrimSpace(get("AUTOTAG_COMMAND")) == "",
		option == "command" && key == "AUTOADJUST" && strings.TrimSpace(get("AUTOADJUST_COMMAND")) == "":
		return NeedsCommand
	}
	return ""
}

// Save 는 값을 확인하고 설정 파일에 저장한다. 하나라도 틀리면 아무것도 저장하지 않는다.
// 저장한 값은 서버를 다시 시작해야 적용된다.
func (m *Manager) Save(updates map[string]string) ([]Value, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	vals, err := config.Read(m.path)
	if err != nil {
		return nil, err
	}
	current := m.getter(vals)
	changes := map[string]string{}
	for k, raw := range updates {
		i := slices.IndexFunc(Fields, func(f Field) bool { return f.Key == k })
		if i < 0 {
			return nil, &Error{Code: "unknown_setting", Key: k, Message: fmt.Sprintf("%s 은(는) 웹에서 바꿀 수 없는 설정입니다", k)}
		}
		f := Fields[i]
		v := f.show(raw)
		if v == f.show(current(k)) {
			continue // 안 바뀐 값은 파일을 건드리지 않는다
		}
		if m.env.Fixed(k) {
			return nil, &Error{Code: "setting_fixed", Key: k, Message: fmt.Sprintf("%s 은(는) 환경 변수로 정해져 있어 여기서 바꿀 수 없습니다", k)}
		}
		if err := f.check(v, current); err != nil {
			return nil, err
		}
		changes[k] = v
	}
	if len(changes) == 0 {
		return m.list()
	}

	merged := func(k string) string {
		if v, ok := changes[k]; ok {
			return v
		}
		return current(k)
	}
	cfg, err := m.validate(merged)
	if err != nil {
		return nil, err
	}
	if err := m.checkPorts(cfg, changes); err != nil {
		return nil, err
	}
	if err := config.Set(m.path, changes); err != nil {
		if errors.Is(err, fs.ErrPermission) {
			return nil, &Error{Code: "not_writable", Message: "설정 파일을 고칠 권한이 없습니다: " + m.path}
		}
		return nil, fmt.Errorf("save settings: %w", err)
	}
	return m.list()
}

func (f Field) check(v string, get func(string) string) error {
	bad := func(msg string) error {
		return &Error{Code: "invalid_setting", Key: f.Key, Message: f.Key + ": " + msg}
	}
	switch f.Kind {
	case KindInt, KindNumber:
		var n float64
		var err error
		if f.Kind == KindInt {
			var i int
			i, err = strconv.Atoi(v)
			n = float64(i)
		} else {
			n, err = strconv.ParseFloat(v, 64)
		}
		if err != nil || !(n >= f.Min && n <= f.Max) { // NaN 도 거른다
			return bad(fmt.Sprintf("%v ~ %v 사이의 숫자여야 합니다", int(f.Min), int(f.Max)))
		}
	case KindChoice, KindMulti:
		parts := []string{v}
		if f.Kind == KindMulti {
			if v == "off" {
				return nil
			}
			parts = strings.Split(v, ",")
		}
		for i, p := range parts {
			if !slices.Contains(f.Options, p) || slices.Contains(parts[:i], p) {
				return bad(fmt.Sprintf("고를 수 없는 값입니다 (%s)", p))
			}
			switch blocked(f.Key, p, get) {
			case NeedsAPIKey:
				return &Error{Code: NeedsAPIKey, Key: f.Key, Message: "먼저 서버 PC 에서 ANTHROPIC_API_KEY 를 설정하세요"}
			case NeedsCommand:
				return &Error{Code: NeedsCommand, Key: f.Key, Message: "먼저 서버 PC 에서 실행할 프로그램(" + commandKey(f.Key) + ")을 설정하세요"}
			}
		}
	}
	return nil
}

func commandKey(key string) string {
	if key == "AUTOADJUST" {
		return "AUTOADJUST_COMMAND"
	}
	return "AUTOTAG_COMMAND"
}

// validate 는 서버가 시작할 때 하는 확인을 미리 해 본다. 여기를 통과하면 설정 때문에 못 뜨는 일이 없다.
func (m *Manager) validate(get func(string) string) (config.Config, error) {
	cfg, err := config.FromEnv(get)
	if err == nil {
		_, err = autotag.ConfigFromEnv(get)
	}
	if err == nil {
		_, err = autoadjust.ConfigFromEnv(get)
	}
	if err == nil {
		_, err = aidevice.ParseChoice("CUTOUT_DEVICE", get("CUTOUT_DEVICE"))
	}
	if err != nil {
		key, _, _ := strings.Cut(err.Error(), ":")
		if !slices.ContainsFunc(Fields, func(f Field) bool { return f.Key == key }) {
			key = ""
		}
		return config.Config{}, &Error{Code: "invalid_setting", Key: key, Message: err.Error()}
	}
	return cfg, nil
}

// checkPorts 는 바꾸려는 포트를 다른 프로그램이 쓰고 있지 않은지 본다.
// 지금 이 서버가 열고 있는 포트는 다시 시작하면 비므로 괜찮다.
func (m *Manager) checkPorts(cfg config.Config, changes map[string]string) error {
	ours := map[string]bool{}
	run := m.getter(m.running)
	for _, f := range Fields[:2] {
		ours[f.show(run(f.Key))] = true
	}
	for _, c := range []struct{ key, addr string }{{"SERVER_PORT", cfg.Addr()}, {"GALLERY_PORT", cfg.GalleryListenAddr()}} {
		port, changed := changes[c.key]
		if !changed || c.addr == "" || ours[port] {
			continue
		}
		if err := m.listen(c.addr); err != nil {
			return &Error{Code: "port_in_use", Key: c.key, Message: fmt.Sprintf("포트 %s 을(를) 열 수 없습니다. 다른 프로그램이 쓰고 있는지 확인하세요", port)}
		}
	}
	return nil
}

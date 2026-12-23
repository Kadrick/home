package autotag

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kadrick/home/backend/internal/aidevice"
)

// Config 는 환경 변수에서 읽은 자동 태깅 설정이다.
//
//	AUTOTAG_ANALYZERS        쉼표로 나눈 분석기 목록: builtin, command, claude (기본 builtin, off = 끄기)
//	AUTOTAG_MIN_CONFIDENCE   이보다 낮은 결과는 버림 (기본 0.5)
//	AUTOTAG_TIMEOUT_SEC      사진 한 장 분석 제한 시간 (기본 180)
//	AUTOTAG_COMMAND          command 분석기로 띄울 명령 (예: python tools/autotag/clip_tagger.py)
//	AUTOTAG_DEVICE           command 분석기의 연산 장치: auto(기본, 되면 GPU), cpu, gpu
//	AUTOTAG_CLAUDE_MODEL     claude 분석기 모델 (기본 claude-opus-5-5). API 키는 ANTHROPIC_API_KEY
type Config struct {
	Analyzers     []string
	MinConfidence float64
	Timeout       time.Duration
	Command       []string
	Device        string
	ClaudeModel   string
}

// ConfigFromEnv 는 getenv 로 설정을 읽는다.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{MinConfidence: 0.5, Timeout: 3 * time.Minute, ClaudeModel: getenv("AUTOTAG_CLAUDE_MODEL")}
	spec := strings.ToLower(strings.TrimSpace(getenv("AUTOTAG_ANALYZERS")))
	if spec == "" {
		spec = "builtin"
	}
	if spec != "off" && spec != "none" {
		for _, name := range strings.Split(spec, ",") {
			name = strings.TrimSpace(name)
			switch name {
			case "":
				continue
			case "builtin", "command", "claude":
				c.Analyzers = append(c.Analyzers, name)
			default:
				return Config{}, fmt.Errorf("AUTOTAG_ANALYZERS: unknown analyzer %q (builtin, command, claude, off)", name)
			}
		}
	}
	if v := getenv("AUTOTAG_MIN_CONFIDENCE"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || f > 1 {
			return Config{}, fmt.Errorf("AUTOTAG_MIN_CONFIDENCE: %q must be a number between 0 and 1", v)
		}
		c.MinConfidence = f
	}
	if v := getenv("AUTOTAG_TIMEOUT_SEC"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("AUTOTAG_TIMEOUT_SEC: %q must be a positive number", v)
		}
		c.Timeout = time.Duration(n) * time.Second
	}
	args, err := SplitCommand(getenv("AUTOTAG_COMMAND"))
	if err != nil {
		return Config{}, fmt.Errorf("AUTOTAG_COMMAND: %w", err)
	}
	c.Command = args
	if c.Device, err = aidevice.ParseChoice("AUTOTAG_DEVICE", getenv("AUTOTAG_DEVICE")); err != nil {
		return Config{}, err
	}
	for _, a := range c.Analyzers {
		if a == "command" && len(c.Command) == 0 {
			return Config{}, fmt.Errorf("AUTOTAG_ANALYZERS has command but AUTOTAG_COMMAND is empty")
		}
	}
	return c, nil
}

// Build 는 설정대로 분석기를 만든다. 하나도 없으면 nil (자동 태깅 꺼짐).
// command 분석기가 배운 것은 dataDir 아래 autotag/learned.json 에 둔다.
func (c Config) Build(log *slog.Logger, dataDir string) Analyzer {
	var chain Chain
	for _, name := range c.Analyzers {
		switch name {
		case "builtin":
			chain = append(chain, Builtin{})
		case "command":
			chain = append(chain, &Command{Args: c.Command, Timeout: c.Timeout, Log: log, Env: []string{
				"AUTOTAG_MODEL_PATH=" + filepath.Join(dataDir, "autotag", "learned.json"),
				"AUTOTAG_DEVICE=" + c.Device,
				"PYTHONIOENCODING=utf-8", // Windows 에서 한글 경로·로그가 깨지지 않게
			}})
		case "claude":
			chain = append(chain, NewClaude(c.ClaudeModel))
		}
	}
	switch len(chain) {
	case 0:
		return nil
	case 1:
		return chain[0]
	}
	return chain
}

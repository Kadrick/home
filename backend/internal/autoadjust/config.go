package autoadjust

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Config 는 환경 변수에서 읽은 자동 보정 설정이다.
//
//	AUTOADJUST                 builtin(기본: 자동 레벨만) 또는 command(내 편집을 배우는 Python 학습기)
//	AUTOADJUST_COMMAND         command 일 때 띄울 명령 (예: py backend/tools/autoadjust/autoadjust.py)
//	AUTOADJUST_PRIOR           편집 기록이 적을 때 쓸 기본 성향. 비우면 없음, skin-bright = 피부가 보이면 밝고 맑게
//	AUTOADJUST_RETRAIN_EVERY   색을 바꾼 편집을 이만큼 저장할 때마다 다시 학습 (기본 5)
//	AUTOADJUST_TIMEOUT_SEC     추천 한 번을 기다리는 시간. 넘으면 자동 레벨 값을 쓴다 (기본 30)
//	AUTOADJUST_TEACHER         처음 정답을 만들어 줄 모델: 비우면 끔, claude = Claude API (ANTHROPIC_API_KEY 필요)
//	AUTOADJUST_TEACHER_MODEL   claude 모델 (기본 claude-opus-5-5)
//	AUTOADJUST_TEACHER_STYLE   Claude 에게 알려 줄 내 보정 취향 (영어 권장, 비우면 DefaultTeacherStyle)
type Config struct {
	Mode           string
	Command        []string
	Prior          string
	RetrainEvery   int
	SuggestTimeout time.Duration
	TrainTimeout   time.Duration
	Teacher        string
	TeacherModel   string
	TeacherStyle   string
}

// Priors 는 학습기(model.py 의 PRIORS)가 아는 기본 성향이다.
var Priors = []string{"skin-bright"}

// ConfigFromEnv 는 getenv 로 설정을 읽는다.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{Mode: "builtin", RetrainEvery: 5, SuggestTimeout: 30 * time.Second, TrainTimeout: 10 * time.Minute}
	switch mode := strings.ToLower(strings.TrimSpace(getenv("AUTOADJUST"))); mode {
	case "", "builtin":
	case "command":
		c.Mode = mode
	default:
		return Config{}, fmt.Errorf("AUTOADJUST: unknown mode %q (builtin, command)", mode)
	}
	args, err := SplitCommand(getenv("AUTOADJUST_COMMAND"))
	if err != nil {
		return Config{}, fmt.Errorf("AUTOADJUST_COMMAND: %w", err)
	}
	c.Command = args
	if c.Mode == "command" && len(c.Command) == 0 {
		return Config{}, fmt.Errorf("AUTOADJUST=command needs AUTOADJUST_COMMAND")
	}
	if p := strings.TrimSpace(getenv("AUTOADJUST_PRIOR")); p != "" {
		known := false
		for _, k := range Priors {
			known = known || p == k
		}
		if !known {
			return Config{}, fmt.Errorf("AUTOADJUST_PRIOR: unknown prior %q (%s)", p, strings.Join(Priors, ", "))
		}
		c.Prior = p
	}
	if v := getenv("AUTOADJUST_RETRAIN_EVERY"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("AUTOADJUST_RETRAIN_EVERY: %q must be a positive number", v)
		}
		c.RetrainEvery = n
	}
	if v := getenv("AUTOADJUST_TIMEOUT_SEC"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return Config{}, fmt.Errorf("AUTOADJUST_TIMEOUT_SEC: %q must be a positive number", v)
		}
		c.SuggestTimeout = time.Duration(n) * time.Second
	}
	switch t := strings.ToLower(strings.TrimSpace(getenv("AUTOADJUST_TEACHER"))); t {
	case "", "off", "none":
	case "claude":
		c.Teacher = t
	default:
		return Config{}, fmt.Errorf("AUTOADJUST_TEACHER: unknown teacher %q (claude, or empty to turn off)", t)
	}
	c.TeacherModel = strings.TrimSpace(getenv("AUTOADJUST_TEACHER_MODEL"))
	c.TeacherStyle = strings.TrimSpace(getenv("AUTOADJUST_TEACHER_STYLE"))
	return c, nil
}

// BuildTeacher 는 설정대로 Teacher 를 만든다. 꺼져 있으면 nil.
func (c Config) BuildTeacher() Teacher {
	if c.Teacher == "claude" {
		return NewClaude(c.TeacherModel, c.TeacherStyle)
	}
	return nil
}

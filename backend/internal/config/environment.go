package config

import (
	"fmt"
	"os"

	"github.com/joho/godotenv"
)

// Environment 는 설정 파일 값을 이 프로세스의 환경 변수로 올리고, 무엇을 올렸는지 기억한다.
// 서버를 다시 시작하지 않고 설정만 새로 읽을 때(웹 설정 화면) 예전에 올린 값을 먼저 걷어내야
// "환경 변수가 파일보다 우선"이라는 규칙 때문에 옛 값이 남는 일이 없다.
type Environment struct {
	exported map[string]bool
}

// Apply 는 예전에 올린 값을 지우고 path 의 값을 새로 올린다. 바깥에서 준 환경 변수는 건드리지 않는다.
func (e *Environment) Apply(path string) error {
	vals, err := godotenv.Read(path)
	if err != nil {
		return fmt.Errorf("read config %s: %w", path, err)
	}
	for k := range e.exported {
		if err := os.Unsetenv(k); err != nil {
			return fmt.Errorf("unset %s: %w", k, err)
		}
	}
	e.exported = map[string]bool{}
	for k, v := range vals {
		if cur, ok := os.LookupEnv(k); ok && cur != "" {
			continue
		}
		if err := os.Setenv(k, v); err != nil {
			return fmt.Errorf("set %s: %w", k, err)
		}
		e.exported[k] = true
	}
	return nil
}

// Fixed 는 key 가 바깥에서 준 환경 변수로 정해져 있어 설정 파일을 고쳐도 바뀌지 않는지 알려준다.
func (e *Environment) Fixed(key string) bool {
	return !e.exported[key] && os.Getenv(key) != ""
}

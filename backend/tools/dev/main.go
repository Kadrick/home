// dev 는 git clone 한 저장소에서 명령 하나로 웹·서버를 빌드하고 실행·검사하는 개발용 도구다.
// macOS/Linux/Windows 에서 똑같이 돌도록 셸 스크립트 대신 Go 로 작성했고,
// 저장소 루트의 dev.sh(macOS/Linux)와 dev.cmd(Windows)는 이 프로그램을 부르기만 한다.
//
//	./dev.sh            # = run: 웹 빌드 → 서버 실행 파일 빌드 → http://localhost:8080 실행
//	./dev.sh dev        # API 서버 + 웹 개발 서버(5173, 고치면 바로 반영) 함께 실행
//	./dev.sh check      # 테스트 전부 + 빌드 + 실제 서버를 띄워 업로드까지 확인
//
// 명령 목록은 ./dev.sh help.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// command 는 dev 의 하위 명령 하나다.
type command struct {
	name    string
	summary string
	run     func(ctx context.Context, e *env, args []string) error
}

func commands() []command {
	return []command{
		{"run", "웹과 서버를 빌드하고 실행 파일 하나로 실행 (기본 명령, http://localhost:8080)", cmdRun},
		{"dev", "API 서버(8080) + 웹 개발 서버(5173)를 함께 실행. 웹을 고치면 바로 반영", cmdDev},
		{"mock", "서버 없이 가짜 데이터로 웹 화면만 실행 (http://localhost:5173)", cmdMock},
		{"build", "웹 빌드 → 서버에 내장 → backend/bin/home(.exe) 만들기", cmdBuild},
		{"test", "CI 와 같은 검사: go vet, go test, 웹 typecheck·lint·format·test", cmdTest},
		{"smoke", "빌드한 실행 파일을 임시 폴더로 띄워 상태·화면·업로드·목록 확인", cmdSmoke},
		{"check", "test + build + smoke 를 차례로 (PR 올리기 전 확인용)", cmdCheck},
		{"doctor", "필요한 도구(Go, Node.js, npm)와 버전 확인", cmdDoctor},
		{"clean", "빌드 결과 지우기 (bin, web/dist, 내장용 복사본). 미디어·DB 는 그대로", cmdClean},
	}
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	e, err := newEnv(os.Stdout, os.Stderr)
	if err == nil {
		err = dispatch(ctx, e, os.Args[1:])
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			os.Exit(130)
		}
		fmt.Fprintf(os.Stderr, "\n[dev] 실패: %v\n", err)
		os.Exit(1)
	}
}

func dispatch(ctx context.Context, e *env, args []string) error {
	name := "run"
	if len(args) > 0 {
		name, args = args[0], args[1:]
	}
	switch name {
	case "help", "-h", "--help":
		usage(e.out)
		return nil
	}
	for _, c := range commands() {
		if c.name == name {
			return c.run(ctx, e, args)
		}
	}
	usage(e.err)
	return fmt.Errorf("모르는 명령: %q", name)
}

func usage(w io.Writer) {
	script := "./dev.sh"
	if runtime.GOOS == "windows" {
		script = `.\dev.cmd`
	}
	fmt.Fprintf(w, "사용법: %s [명령] [옵션]\n\n명령:\n", script)
	for _, c := range commands() {
		fmt.Fprintf(w, "  %-7s %s\n", c.name, c.summary)
	}
	fmt.Fprint(w, `
옵션:
  run, build, check:  --skip-web   웹 빌드를 건너뛰고 이미 내장된 화면으로 빌드
  run:                --port N     포트 (기본 SERVER_PORT 또는 8080)
  test:               --go | --web 한쪽만 검사

설정은 backend/.env 에서 읽습니다 (예시: .env.example). 올린 파일은 backend/media,
DB 는 backend/data 에 생기며 git 에는 올라가지 않습니다.
`)
}

// env 는 저장소 위치와 출력, 외부 명령 실행을 묶는다.
type env struct {
	root    string // 저장소 루트
	out     io.Writer
	err     io.Writer
	goos    string
	exec    execer
	nowFunc func() time.Time
}

func newEnv(out, errw io.Writer) (*env, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	root, err := findRoot(wd)
	if err != nil {
		return nil, err
	}
	return &env{root: root, out: out, err: errw, goos: runtime.GOOS, exec: osExec{}, nowFunc: time.Now}, nil
}

// findRoot 는 dir 에서 위로 올라가며 backend/go.mod 와 web/package.json 이 함께 있는 폴더를 찾는다.
func findRoot(dir string) (string, error) {
	for {
		if isFile(filepath.Join(dir, "backend", "go.mod")) && isFile(filepath.Join(dir, "web", "package.json")) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("저장소 루트를 찾지 못했습니다 (backend/go.mod 와 web/package.json 이 있는 폴더에서 실행하세요)")
		}
		dir = parent
	}
}

func (e *env) backend() string { return filepath.Join(e.root, "backend") }
func (e *env) web() string     { return filepath.Join(e.root, "web") }

// binPath 는 서버 실행 파일 경로다. Windows 는 .exe 가 붙는다.
func (e *env) binPath() string {
	name := "home"
	if e.goos == "windows" {
		name += ".exe"
	}
	return filepath.Join(e.backend(), "bin", name)
}

// npm 은 OS 에 맞는 npm 실행 이름이다 (Windows 는 npm.cmd 여야 exec 로 실행된다).
func (e *env) npm() string {
	if e.goos == "windows" {
		return "npm.cmd"
	}
	return "npm"
}

func (e *env) step(format string, a ...any) {
	fmt.Fprintf(e.out, "\n[dev] "+format+"\n", a...)
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// flags 는 하위 명령의 간단한 옵션이다 (flag 패키지는 한글 도움말·순서 없는 인자 처리에 맞지 않아 직접 읽는다).
type flags struct {
	skipWeb bool
	port    string
	goOnly  bool
	webOnly bool
}

func parseFlags(args []string, allowed ...string) (flags, error) {
	var f flags
	ok := map[string]bool{}
	for _, a := range allowed {
		ok[a] = true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		name, val, hasVal := strings.Cut(a, "=")
		if !ok[name] {
			return f, fmt.Errorf("모르는 옵션: %s", a)
		}
		switch name {
		case "--skip-web":
			f.skipWeb = true
		case "--go":
			f.goOnly = true
		case "--web":
			f.webOnly = true
		case "--port":
			if !hasVal {
				if i+1 >= len(args) {
					return f, errors.New("--port 뒤에 포트 번호가 필요합니다")
				}
				i++
				val = args[i]
			}
			if !isPort(val) {
				return f, fmt.Errorf("잘못된 포트: %q", val)
			}
			f.port = val
		}
	}
	if f.goOnly && f.webOnly {
		return f, errors.New("--go 와 --web 은 함께 쓸 수 없습니다")
	}
	return f, nil
}

func isPort(s string) bool {
	if s == "" || len(s) > 5 {
		return false
	}
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
		n = n*10 + int(r-'0')
	}
	return n >= 1 && n <= 65535
}

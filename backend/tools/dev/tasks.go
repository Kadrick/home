package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// spec 는 실행할 외부 명령 하나다.
type spec struct {
	dir  string
	name string
	args []string
	env  []string // os.Environ() 에 덧붙일 KEY=VALUE
}

func (s spec) String() string { return strings.TrimSpace(s.name + " " + strings.Join(s.args, " ")) }

// execer 는 외부 명령 실행을 감싼다. 테스트에서는 기록만 하는 가짜로 바꾼다.
type execer interface {
	// run 은 명령을 끝날 때까지 실행한다. 출력은 그대로 터미널로 보낸다.
	run(ctx context.Context, s spec) error
	// lookPath 는 PATH 에서 실행 파일을 찾는다.
	lookPath(name string) (string, error)
	// output 은 명령의 표준 출력을 돌려준다 (버전 확인용).
	output(ctx context.Context, s spec) (string, error)
}

type osExec struct{}

func (osExec) command(ctx context.Context, s spec) *exec.Cmd {
	cmd := exec.CommandContext(ctx, s.name, s.args...)
	cmd.Dir = s.dir
	cmd.Env = append(os.Environ(), s.env...)
	// 표준 입력은 넘기지 않는다: 유닉스에서 자식은 별도 프로세스 그룹이라 터미널을 읽으면 멈춘다.
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	// Ctrl+C 나 다른 프로세스가 끝나서 멈출 때 자식 프로세스(npm → node 등)까지 함께 정리한다.
	setupProcess(cmd)
	cmd.WaitDelay = 10 * time.Second
	return cmd
}

func (o osExec) run(ctx context.Context, s spec) error {
	if err := o.command(ctx, s).Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%s: %w", s, err)
	}
	return nil
}

func (osExec) lookPath(name string) (string, error) { return exec.LookPath(name) }

func (osExec) output(ctx context.Context, s spec) (string, error) {
	cmd := exec.CommandContext(ctx, s.name, s.args...)
	cmd.Dir = s.dir
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// ---------- 웹 ----------

// webDepsStale 는 web/node_modules 를 (다시) 설치해야 하는지 알려 준다.
// npm 은 설치할 때 node_modules/.package-lock.json 을 남기므로, 그 파일이 없거나
// package-lock.json 보다 오래됐으면 의존성이 바뀐 것이다 (git pull 로 lock 파일이 바뀐 경우 등).
func webDepsStale(webDir string) bool {
	lock, err := os.Stat(filepath.Join(webDir, "package-lock.json"))
	if err != nil {
		return true
	}
	installed, err := os.Stat(filepath.Join(webDir, "node_modules", ".package-lock.json"))
	if err != nil {
		return true
	}
	return installed.ModTime().Before(lock.ModTime())
}

func ensureWebDeps(ctx context.Context, e *env) error {
	if !webDepsStale(e.web()) {
		return nil
	}
	e.step("웹 의존성 설치 (npm ci)")
	return e.exec.run(ctx, spec{dir: e.web(), name: e.npm(), args: []string{"ci"}})
}

func npmRun(ctx context.Context, e *env, script string) error {
	return e.exec.run(ctx, spec{dir: e.web(), name: e.npm(), args: []string{"run", script}})
}

// ---------- build ----------

func build(ctx context.Context, e *env, skipWeb bool) error {
	if skipWeb {
		e.step("웹 빌드 건너뜀 (--skip-web): 이미 내장된 화면을 그대로 씁니다")
	} else {
		if err := ensureWebDeps(ctx, e); err != nil {
			return err
		}
		e.step("웹 빌드 (npm run build)")
		if err := npmRun(ctx, e, "build"); err != nil {
			return err
		}
		e.step("웹 빌드 결과를 서버에 내장할 폴더로 복사")
		// 복사는 기존 tools/syncweb 을 그대로 쓴다 (npm 빌드는 위에서 했으니 건너뜀).
		if err := e.exec.run(ctx, spec{
			dir: e.backend(), name: "go", args: []string{"generate", "./internal/webui"},
			env: []string{"SYNCWEB_SKIP_BUILD=1"},
		}); err != nil {
			return err
		}
	}
	e.step("서버 빌드 → %s", rel(e.root, e.binPath()))
	return e.exec.run(ctx, spec{
		dir: e.backend(), name: "go", args: []string{"build", "-o", e.binPath(), "./cmd/server"},
		env: []string{"CGO_ENABLED=0"},
	})
}

func cmdBuild(ctx context.Context, e *env, args []string) error {
	f, err := parseFlags(args, "--skip-web")
	if err != nil {
		return err
	}
	if err := build(ctx, e, f.skipWeb); err != nil {
		return err
	}
	e.step("완료: %s", rel(e.root, e.binPath()))
	return nil
}

// ---------- run / dev / mock ----------

func cmdRun(ctx context.Context, e *env, args []string) error {
	f, err := parseFlags(args, "--skip-web", "--port")
	if err != nil {
		return err
	}
	if err := build(ctx, e, f.skipWeb); err != nil {
		return err
	}
	var extra []string
	port := "8080"
	if v := os.Getenv("SERVER_PORT"); v != "" {
		port = v
	}
	if f.port != "" {
		port = f.port
		extra = append(extra, "SERVER_PORT="+port)
	}
	e.step("서버 실행: http://localhost:%s  (끄려면 Ctrl+C)", port)
	fmt.Fprintf(e.out, "      설정 backend/.env · 미디어 backend/media · DB backend/data\n")
	return ignoreCancel(ctx, e.exec.run(ctx, spec{dir: e.backend(), name: e.binPath(), env: extra}))
}

func cmdDev(ctx context.Context, e *env, args []string) error {
	if _, err := parseFlags(args); err != nil {
		return err
	}
	if err := ensureWebDeps(ctx, e); err != nil {
		return err
	}
	e.step("API 서버(8080)와 웹 개발 서버를 함께 실행합니다. 브라우저에서 http://localhost:5173 (끄려면 Ctrl+C)")
	return ignoreCancel(ctx, parallel(ctx,
		func(ctx context.Context) error {
			return e.exec.run(ctx, spec{dir: e.backend(), name: "go", args: []string{"run", "./cmd/server"}})
		},
		func(ctx context.Context) error { return npmRun(ctx, e, "dev") },
	))
}

func cmdMock(ctx context.Context, e *env, args []string) error {
	if _, err := parseFlags(args); err != nil {
		return err
	}
	if err := ensureWebDeps(ctx, e); err != nil {
		return err
	}
	e.step("가짜 데이터로 웹 화면 실행: http://localhost:5173 (끄려면 Ctrl+C)")
	return ignoreCancel(ctx, npmRun(ctx, e, "dev:mock"))
}

// parallel 은 함수들을 함께 돌리고, 하나가 끝나거나 실패하면 나머지도 멈춘다.
func parallel(ctx context.Context, fns ...func(context.Context) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	errs := make([]error, len(fns))
	var wg sync.WaitGroup
	for i, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = fn(ctx)
			cancel()
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	}
	return ctx.Err()
}

// ignoreCancel 은 사용자가 Ctrl+C 로 끈 경우를 실패로 보지 않는다.
func ignoreCancel(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		fmt.Println("\n[dev] 종료했습니다")
		return nil
	}
	return err
}

// ---------- test / check ----------

type check struct {
	name string
	s    spec
}

func testChecks(e *env, f flags) []check {
	var cs []check
	if !f.webOnly {
		for _, a := range [][]string{{"vet", "./..."}, {"test", "./..."}} {
			cs = append(cs, check{"go " + a[0], spec{dir: e.backend(), name: "go", args: a}})
		}
	}
	if !f.goOnly {
		for _, s := range []string{"typecheck", "lint", "format:check", "test"} {
			cs = append(cs, check{"web " + s, spec{dir: e.web(), name: e.npm(), args: []string{"run", s}}})
		}
	}
	return cs
}

// runChecks 는 실패해도 나머지 검사를 계속 돌리고, 끝에 결과를 모아 보여 준다.
func runChecks(ctx context.Context, e *env, cs []check) error {
	type result struct {
		name string
		err  error
		took time.Duration
	}
	var results []result
	failed := 0
	for _, c := range cs {
		e.step("%s  (%s)", c.name, c.s)
		start := e.nowFunc()
		err := e.exec.run(ctx, c.s)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			failed++
		}
		results = append(results, result{c.name, err, e.nowFunc().Sub(start)})
	}
	fmt.Fprintln(e.out, "\n[dev] 결과")
	for _, r := range results {
		mark := "통과"
		if r.err != nil {
			mark = "실패"
		}
		fmt.Fprintf(e.out, "  %s  %-16s %s\n", mark, r.name, r.took.Round(100*time.Millisecond))
	}
	if failed > 0 {
		return fmt.Errorf("검사 %d개 중 %d개 실패", len(results), failed)
	}
	return nil
}

func cmdTest(ctx context.Context, e *env, args []string) error {
	f, err := parseFlags(args, "--go", "--web")
	if err != nil {
		return err
	}
	if !f.goOnly {
		if err := ensureWebDeps(ctx, e); err != nil {
			return err
		}
	}
	return runChecks(ctx, e, testChecks(e, f))
}

func cmdCheck(ctx context.Context, e *env, args []string) error {
	f, err := parseFlags(args, "--skip-web")
	if err != nil {
		return err
	}
	if err := cmdTest(ctx, e, nil); err != nil {
		return err
	}
	if err := build(ctx, e, f.skipWeb); err != nil {
		return err
	}
	return cmdSmoke(ctx, e, nil)
}

// ---------- doctor / clean ----------

// minVersions 는 필요한 최소 버전이다. Go 는 go.mod 의 go 줄보다 낮으면 자동으로 맞는 버전을 받는다.
var minVersions = map[string][2]int{"node": {22, 0}}

func cmdDoctor(ctx context.Context, e *env, args []string) error {
	if _, err := parseFlags(args); err != nil {
		return err
	}
	var problems []string
	for _, tool := range []struct{ name, bin, hint string }{
		{"go", "go", "https://go.dev/dl/ 에서 설치 (Windows: winget install GoLang.Go, macOS: brew install go)"},
		{"node", "node", "https://nodejs.org/ 에서 22 이상 설치 (Windows: winget install OpenJS.NodeJS.LTS, macOS: brew install node)"},
		{"npm", e.npm(), "Node.js 와 함께 설치됩니다"},
	} {
		if _, err := e.exec.lookPath(tool.bin); err != nil {
			problems = append(problems, fmt.Sprintf("%s 없음: %s", tool.name, tool.hint))
			continue
		}
		args := []string{"--version"}
		if tool.name == "go" {
			args = []string{"version"}
		}
		v, err := e.exec.output(ctx, spec{dir: e.root, name: tool.bin, args: args})
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s 버전 확인 실패: %v", tool.name, err))
			continue
		}
		fmt.Fprintf(e.out, "  %-5s %s\n", tool.name, v)
		if min, ok := minVersions[tool.name]; ok {
			if major, minor, ok := parseVersion(v); ok && (major < min[0] || major == min[0] && minor < min[1]) {
				problems = append(problems, fmt.Sprintf("%s %d.%d 이상이 필요합니다 (지금 %s)", tool.name, min[0], min[1], v))
			}
		}
	}
	if len(problems) > 0 {
		for _, p := range problems {
			fmt.Fprintf(e.err, "  ! %s\n", p)
		}
		return errors.New("필요한 도구가 준비되지 않았습니다")
	}
	fmt.Fprintln(e.out, "  준비 완료")
	return nil
}

// parseVersion 은 "v22.11.0", "go version go1.26.0 darwin/arm64" 같은 문자열에서 major.minor 를 읽는다.
func parseVersion(s string) (major, minor int, ok bool) {
	for _, field := range strings.Fields(s) {
		field = strings.TrimPrefix(strings.TrimPrefix(field, "go"), "v")
		parts := strings.SplitN(field, ".", 3)
		if len(parts) < 2 {
			continue
		}
		if _, err := fmt.Sscanf(parts[0]+" "+parts[1], "%d %d", &major, &minor); err == nil {
			return major, minor, true
		}
	}
	return 0, 0, false
}

func cmdClean(ctx context.Context, e *env, args []string) error {
	if _, err := parseFlags(args); err != nil {
		return err
	}
	targets := []string{
		filepath.Join(e.backend(), "bin"),
		filepath.Join(e.web(), "dist"),
		filepath.Join(e.web(), "dist-preview"),
	}
	for _, t := range targets {
		if err := os.RemoveAll(t); err != nil {
			return err
		}
		fmt.Fprintf(e.out, "  지움 %s\n", rel(e.root, t))
	}
	// 내장용 폴더는 자리(.gitkeep)만 남긴다.
	dist := filepath.Join(e.backend(), "internal", "webui", "dist")
	entries, err := os.ReadDir(dist)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, en := range entries {
		if en.Name() == ".gitkeep" {
			continue
		}
		if err := os.RemoveAll(filepath.Join(dist, en.Name())); err != nil {
			return err
		}
	}
	fmt.Fprintf(e.out, "  지움 %s (.gitkeep 제외)\n", rel(e.root, dist))
	return nil
}

func rel(root, p string) string {
	if r, err := filepath.Rel(root, p); err == nil {
		return filepath.ToSlash(r)
	}
	return p
}

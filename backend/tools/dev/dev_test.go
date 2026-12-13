package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeExec 는 실행할 명령을 기록만 하고, fail 에 든 명령은 실패시킨다.
type fakeExec struct {
	ran  []spec
	fail map[string]bool
	path map[string]bool
	out  map[string]string
}

func (f *fakeExec) run(_ context.Context, s spec) error {
	f.ran = append(f.ran, s)
	if f.fail[s.String()] {
		return errors.New("exit status 1")
	}
	return nil
}

func (f *fakeExec) lookPath(name string) (string, error) {
	if f.path[name] {
		return "/usr/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (f *fakeExec) output(_ context.Context, s spec) (string, error) { return f.out[s.name], nil }

func (f *fakeExec) commands() []string {
	var out []string
	for _, s := range f.ran {
		out = append(out, s.String())
	}
	return out
}

// newRepo 는 저장소 모양(backend/go.mod, web/package.json)의 임시 폴더를 만든다.
func newRepo(t *testing.T, goos string) (*env, *fakeExec, *bytes.Buffer) {
	t.Helper()
	root := t.TempDir()
	write(t, filepath.Join(root, "backend", "go.mod"), "module x\n")
	write(t, filepath.Join(root, "web", "package.json"), "{}")
	write(t, filepath.Join(root, "web", "package-lock.json"), "{}")
	fx := &fakeExec{fail: map[string]bool{}, path: map[string]bool{}, out: map[string]string{}}
	var out bytes.Buffer
	return &env{root: root, out: &out, err: &out, goos: goos, exec: fx, nowFunc: time.Now}, fx, &out
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func markInstalled(t *testing.T, e *env) {
	t.Helper()
	p := filepath.Join(e.web(), "node_modules", ".package-lock.json")
	write(t, p, "{}")
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(p, future, future); err != nil {
		t.Fatal(err)
	}
}

func TestFindRoot(t *testing.T) {
	e, _, _ := newRepo(t, "linux")
	deep := filepath.Join(e.root, "backend", "tools", "dev")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := findRoot(deep)
	if err != nil || got != e.root {
		t.Fatalf("findRoot = %q, %v; want %q", got, err, e.root)
	}
	if _, err := findRoot(t.TempDir()); err == nil {
		t.Fatal("저장소 밖에서는 오류여야 함")
	}
}

func TestBinaryAndNpmNamesPerOS(t *testing.T) {
	win, _, _ := newRepo(t, "windows")
	if !strings.HasSuffix(win.binPath(), "home.exe") || win.npm() != "npm.cmd" {
		t.Errorf("windows: %s %s", win.binPath(), win.npm())
	}
	mac, _, _ := newRepo(t, "darwin")
	if filepath.Base(mac.binPath()) != "home" || mac.npm() != "npm" {
		t.Errorf("darwin: %s %s", mac.binPath(), mac.npm())
	}
}

func TestWebDepsStale(t *testing.T) {
	e, _, _ := newRepo(t, "linux")
	if !webDepsStale(e.web()) {
		t.Error("node_modules 가 없으면 설치가 필요함")
	}
	markInstalled(t, e)
	if webDepsStale(e.web()) {
		t.Error("방금 설치했으면 다시 설치할 필요 없음")
	}
	// git pull 로 lock 파일이 바뀐 경우
	lock := filepath.Join(e.web(), "package-lock.json")
	later := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(lock, later, later); err != nil {
		t.Fatal(err)
	}
	if !webDepsStale(e.web()) {
		t.Error("lock 파일이 더 새로우면 다시 설치해야 함")
	}
}

func TestRunBuildsWebThenServerThenStarts(t *testing.T) {
	e, fx, _ := newRepo(t, "linux")
	if err := dispatch(context.Background(), e, nil); err != nil { // 명령 없이 = run
		t.Fatal(err)
	}
	want := []string{
		"npm ci",
		"npm run build",
		"go generate ./internal/webui",
		"go build -o " + e.binPath() + " ./cmd/server",
		e.binPath(),
	}
	if got := fx.commands(); !slices.Equal(got, want) {
		t.Fatalf("commands =\n%q\nwant\n%q", got, want)
	}
	if !slices.Contains(fx.ran[2].env, "SYNCWEB_SKIP_BUILD=1") {
		t.Error("syncweb 은 복사만 해야 함 (npm 빌드 중복 방지)")
	}
	if !slices.Contains(fx.ran[3].env, "CGO_ENABLED=0") {
		t.Error("서버는 cgo 없이 빌드해야 Windows 에서 C 컴파일러가 필요 없음")
	}
	if fx.ran[4].dir != e.backend() {
		t.Error("서버는 backend 폴더에서 실행해야 backend/.env 를 읽음")
	}
}

func TestRunSkipWebAndPort(t *testing.T) {
	e, fx, _ := newRepo(t, "windows")
	if err := dispatch(context.Background(), e, []string{"run", "--skip-web", "--port", "9000"}); err != nil {
		t.Fatal(err)
	}
	got := fx.commands()
	if len(got) != 2 || !strings.HasPrefix(got[0], "go build") {
		t.Fatalf("commands = %q", got)
	}
	if !slices.Contains(fx.ran[1].env, "SERVER_PORT=9000") {
		t.Errorf("env = %q", fx.ran[1].env)
	}
}

func TestBuildSkipsNpmCiWhenInstalled(t *testing.T) {
	e, fx, _ := newRepo(t, "linux")
	markInstalled(t, e)
	if err := dispatch(context.Background(), e, []string{"build"}); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(fx.commands(), "npm ci") {
		t.Error("이미 설치돼 있으면 npm ci 를 건너뛰어야 함")
	}
}

func TestBuildStopsOnWebFailure(t *testing.T) {
	e, fx, _ := newRepo(t, "linux")
	markInstalled(t, e)
	fx.fail["npm run build"] = true
	if err := dispatch(context.Background(), e, []string{"build"}); err == nil {
		t.Fatal("웹 빌드가 실패하면 오류여야 함")
	}
	if len(fx.ran) != 1 {
		t.Errorf("실패 뒤에는 멈춰야 함: %q", fx.commands())
	}
}

func TestTestRunsAllChecksAndReportsFailures(t *testing.T) {
	e, fx, out := newRepo(t, "linux")
	markInstalled(t, e)
	fx.fail["go test ./..."] = true
	err := dispatch(context.Background(), e, []string{"test"})
	if err == nil || !strings.Contains(err.Error(), "1개 실패") {
		t.Fatalf("err = %v", err)
	}
	want := []string{"go vet ./...", "go test ./...", "npm run typecheck", "npm run lint", "npm run format:check", "npm run test"}
	if got := fx.commands(); !slices.Equal(got, want) {
		t.Fatalf("하나가 실패해도 나머지를 돌려야 함: %q", got)
	}
	if !strings.Contains(out.String(), "실패  go test") {
		t.Errorf("결과 요약이 없음:\n%s", out)
	}
}

func TestTestGoOnly(t *testing.T) {
	e, fx, _ := newRepo(t, "linux")
	if err := dispatch(context.Background(), e, []string{"test", "--go"}); err != nil {
		t.Fatal(err)
	}
	if got := fx.commands(); !slices.Equal(got, []string{"go vet ./...", "go test ./..."}) {
		t.Fatalf("commands = %q", got)
	}
}

func TestParseFlags(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		allowed []string
		ok      bool
		port    string
	}{
		{[]string{"--port=8081"}, []string{"--port"}, true, "8081"},
		{[]string{"--port", "70000"}, []string{"--port"}, false, ""},
		{[]string{"--port"}, []string{"--port"}, false, ""},
		{[]string{"--nope"}, []string{"--port"}, false, ""},
		{[]string{"--skip-web"}, nil, false, ""},
		{[]string{"--go", "--web"}, []string{"--go", "--web"}, false, ""},
	} {
		f, err := parseFlags(tc.args, tc.allowed...)
		if (err == nil) != tc.ok || f.port != tc.port {
			t.Errorf("parseFlags(%q) = %+v, %v", tc.args, f, err)
		}
	}
}

func TestUnknownCommand(t *testing.T) {
	e, fx, _ := newRepo(t, "linux")
	if err := dispatch(context.Background(), e, []string{"deploy"}); err == nil || len(fx.ran) != 0 {
		t.Fatalf("err = %v, ran = %q", err, fx.commands())
	}
	if err := dispatch(context.Background(), e, []string{"help"}); err != nil {
		t.Fatal(err)
	}
}

func TestParseVersion(t *testing.T) {
	for in, want := range map[string][2]int{
		"v22.11.0":                         {22, 11},
		"go version go1.26.0 darwin/arm64": {1, 26},
		"10.9.2":                           {10, 9},
	} {
		major, minor, ok := parseVersion(in)
		if !ok || major != want[0] || minor != want[1] {
			t.Errorf("parseVersion(%q) = %d.%d %v", in, major, minor, ok)
		}
	}
}

func TestDoctor(t *testing.T) {
	e, fx, _ := newRepo(t, "linux")
	fx.path = map[string]bool{"go": true, "node": true, "npm": true}
	fx.out = map[string]string{"go": "go version go1.26.0 linux/amd64", "node": "v22.11.0", "npm": "10.9.0"}
	if err := dispatch(context.Background(), e, []string{"doctor"}); err != nil {
		t.Fatal(err)
	}
	fx.out["node"] = "v20.10.0"
	if err := dispatch(context.Background(), e, []string{"doctor"}); err == nil {
		t.Error("Node 20 은 너무 오래됨")
	}
	delete(fx.path, "node")
	if err := dispatch(context.Background(), e, []string{"doctor"}); err == nil {
		t.Error("Node 가 없으면 오류")
	}
}

func TestCleanKeepsGitkeepAndData(t *testing.T) {
	e, _, _ := newRepo(t, "linux")
	dist := filepath.Join(e.backend(), "internal", "webui", "dist")
	write(t, filepath.Join(dist, ".gitkeep"), "")
	write(t, filepath.Join(dist, "index.html"), "x")
	write(t, filepath.Join(e.backend(), "bin", "home"), "x")
	write(t, filepath.Join(e.web(), "dist", "index.html"), "x")
	write(t, filepath.Join(e.backend(), "media", "a.jpg"), "x")
	write(t, filepath.Join(e.backend(), "data", "media.db"), "x")
	if err := dispatch(context.Background(), e, []string{"clean"}); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]bool{
		filepath.Join(dist, ".gitkeep"):                true,
		filepath.Join(dist, "index.html"):              false,
		filepath.Join(e.backend(), "bin", "home"):      false,
		filepath.Join(e.web(), "dist", "index.html"):   false,
		filepath.Join(e.backend(), "media", "a.jpg"):   true,
		filepath.Join(e.backend(), "data", "media.db"): true,
	} {
		if isFile(p) != want {
			t.Errorf("%s 남아 있음 = %v, want %v", p, isFile(p), want)
		}
	}
}

func TestParallelStopsOthersWhenOneFails(t *testing.T) {
	boom := errors.New("boom")
	start := time.Now()
	err := parallel(context.Background(),
		func(context.Context) error { return boom },
		func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() },
	)
	if !errors.Is(err, boom) || time.Since(start) > 5*time.Second {
		t.Fatalf("err = %v", err)
	}
}

// fakeAPI 는 smoke 가 부르는 API 계약(backend/README.md)만 흉내 내는 서버다.
// 실제 서버와의 확인은 CI 의 dev.sh check(빌드한 실행 파일에 smoke)가 맡는다.
func fakeAPI(t *testing.T, uiBuilt bool) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	files := map[string][]byte{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /api/media", func(w http.ResponseWriter, r *http.Request) {
		f, h, err := r.FormFile("files")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		b, _ := io.ReadAll(f)
		mu.Lock()
		id := "id" + strconv.Itoa(len(files)+1)
		files[id] = b
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"items": []mediaItem{{ID: id, Name: h.Filename, Type: "other", Size: int64(len(b))}}})
	})
	mux.HandleFunc("GET /api/media", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		items := []mediaItem{}
		for id, b := range files {
			items = append(items, mediaItem{ID: id, Size: int64(len(b))})
		}
		json.NewEncoder(w).Encode(map[string]any{"items": items, "nextCursor": nil})
	})
	mux.HandleFunc("/api/media/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		b, ok := files[r.PathValue("id")]
		mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	})
	mux.HandleFunc("/api/media/{id}", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		id := r.PathValue("id")
		if _, ok := files[id]; !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodDelete {
			delete(files, id)
			w.WriteHeader(http.StatusNoContent)
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if uiBuilt {
			w.Write([]byte(`<!doctype html><div id="root"></div>`))
		} else {
			w.Write([]byte(`<h1>웹 화면이 아직 빌드되지 않았습니다</h1>`))
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestSmokeChecks(t *testing.T) {
	for _, built := range []bool{true, false} {
		srv := fakeAPI(t, built)
		var passed []string
		err := smokeChecks(context.Background(), srv.Client(), srv.URL, func(format string, a ...any) {
			passed = append(passed, fmt.Sprintf(format, a...))
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(passed) != 7 {
			t.Errorf("통과한 단계 %d개: %q", len(passed), passed)
		}
		if got := strings.Contains(passed[1], "내장되지 않은"); got == built {
			t.Errorf("built=%v: %q", built, passed[1])
		}
		if err := waitHealthy(context.Background(), srv.Client(), srv.URL, time.Second, make(chan error)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSmokeChecksCatchesBrokenUpload(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			http.Error(w, "nope", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	err := smokeChecks(context.Background(), srv.Client(), srv.URL, func(string, ...any) {})
	if err == nil || !strings.Contains(err.Error(), "POST") {
		t.Fatalf("err = %v", err)
	}
}

func TestWaitHealthyFailsFastWhenServerExits(t *testing.T) {
	exited := make(chan error, 1)
	exited <- errors.New("exit status 1")
	port, err := freePort()
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Timeout: time.Second}
	start := time.Now()
	err = waitHealthy(context.Background(), c, "http://127.0.0.1:"+strconv.Itoa(port), time.Minute, exited)
	if err == nil || time.Since(start) > 10*time.Second {
		t.Fatalf("err = %v after %s", err, time.Since(start))
	}
}

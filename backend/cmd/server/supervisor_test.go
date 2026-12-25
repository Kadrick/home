package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/config"
	"github.com/Kadrick/home/backend/internal/logfile"
)

type superHarness struct {
	path string
	runs []config.Config
	last []runInfo
	port []int
}

// runSupervisor 는 가짜 serve 로 supervisor 를 돌린다. serve 는 실행 순서(0부터)를 받는다.
func runSupervisor(t *testing.T, serve func(n int, ctx context.Context, cfg config.Config, r runInfo) error) (*superHarness, error) {
	t.Helper()
	for _, k := range config.Keys {
		t.Setenv(k, "")
	}
	dir := t.TempDir() // Windows 는 현재 폴더를 지울 수 없어서, 아래 Cleanup(먼저 실행됨)이 폴더를 옮긴 뒤 지우게 한다
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	h := &superHarness{path: filepath.Join(dir, config.FileName)}
	writeConfig(t, h.path, "SERVER_PORT=8081\n")
	ports := make(chan int, 4)
	s := &supervisor{configPath: h.path, env: &config.Environment{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		portChanged: func(p int) error { ports <- p; return nil },
		serve: func(ctx context.Context, _ *slog.Logger, cfg config.Config, r runInfo) error {
			h.runs, h.last = append(h.runs, cfg), append(h.last, r)
			return serve(len(h.runs)-1, ctx, cfg, r)
		}}
	cfg, err := s.reload()
	if err != nil {
		t.Fatal(err)
	}
	err = s.run(context.Background(), cfg)
	for {
		select {
		case p := <-ports:
			h.port = append(h.port, p)
		case <-time.After(100 * time.Millisecond):
			return h, err
		}
	}
}

func writeConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

var errDone = errors.New("done")

func TestSupervisorRestartAppliesNewSettings(t *testing.T) {
	var path string
	h, err := runSupervisor(t, func(n int, ctx context.Context, cfg config.Config, r runInfo) error {
		r.ready()
		if n == 1 {
			return errDone
		}
		path = r.settings.Path()
		writeConfig(t, path, "SERVER_PORT=8082\n")
		r.restart()
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, errDone) || len(h.runs) != 2 || h.runs[1].Port != 8082 {
		t.Fatalf("err %v, runs %+v", err, h.runs)
	}
	if r := h.last[1].lastRestart; r == nil || r.RolledBack {
		t.Errorf("lastRestart = %+v", r)
	}
	if len(h.port) != 1 || h.port[0] != 8082 {
		t.Errorf("방화벽 포트 = %v", h.port)
	}
}

func TestSupervisorRollsBack(t *testing.T) {
	for name, bad := range map[string]string{
		"시작 실패":   "SERVER_PORT=8082\n",
		"읽을 수 없음": "SERVER_PORT=nope\n",
	} {
		t.Run(name, func(t *testing.T) {
			h, err := runSupervisor(t, func(n int, ctx context.Context, cfg config.Config, r runInfo) error {
				if cfg.Port == 8082 {
					return errors.New("port in use")
				}
				r.ready()
				if n > 0 {
					return errDone
				}
				writeConfig(t, r.settings.Path(), bad)
				r.restart()
				<-ctx.Done()
				return nil
			})
			if !errors.Is(err, errDone) {
				t.Fatal(err)
			}
			end := len(h.runs) - 1
			if h.runs[end].Port != 8081 || h.last[end].lastRestart == nil || !h.last[end].lastRestart.RolledBack {
				t.Errorf("이전 설정으로 돌아와야 합니다: %+v %+v", h.runs[end], h.last[end].lastRestart)
			}
			if b, _ := os.ReadFile(h.path); string(b) != "SERVER_PORT=8081\n" {
				t.Errorf("config = %s", b)
			}
			if b, _ := os.ReadFile(h.path + ".failed"); string(b) != bad {
				t.Errorf("failed copy = %s", b)
			}
		})
	}
}

// 처음 시작에 실패하면 되돌릴 것이 없으니 그대로 끝나 서비스 관리자에게 맡긴다.
func TestSupervisorFirstStartFails(t *testing.T) {
	h, err := runSupervisor(t, func(int, context.Context, config.Config, runInfo) error { return errDone })
	if !errors.Is(err, errDone) || len(h.runs) != 1 {
		t.Fatalf("err %v, runs %d", err, len(h.runs))
	}
}

// 보관 기간은 웹에서 저장하고 다시 시작하면 바로 적용된다 (프로세스는 그대로라 로그 파일도 그대로다).
func TestSupervisorAppliesLogKeepDays(t *testing.T) {
	for _, k := range config.Keys {
		t.Setenv(k, "")
	}
	dir := t.TempDir()
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	logs, err := logfile.Open(filepath.Join(dir, "logs"), 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { logs.Close() })
	path := filepath.Join(dir, config.FileName)
	writeConfig(t, path, "LOG_KEEP_DAYS=0\n")
	var seen []int
	s := &supervisor{configPath: path, env: &config.Environment{}, log: slog.New(slog.DiscardHandler), logs: logs,
		serve: func(_ context.Context, _ *slog.Logger, _ config.Config, run runInfo) error {
			run.ready()
			seen = append(seen, run.logs.KeepDays())
			if len(seen) == 2 {
				return errDone
			}
			writeConfig(t, path, "LOG_KEEP_DAYS=7\n")
			run.restart()
			return nil
		}}
	cfg, err := s.reload()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.run(context.Background(), cfg); err == nil || len(seen) != 2 || seen[0] != 0 || seen[1] != 7 {
		t.Errorf("seen = %v, err = %v", seen, err)
	}
}

// 진짜 서버로: 웹 API 로 포트를 바꾸고 다시 시작하면 새 포트에서 답한다.
func TestRestartOverHTTP(t *testing.T) {
	for _, k := range config.Keys {
		t.Setenv(k, "")
	}
	dir := t.TempDir() // Windows 는 현재 폴더를 지울 수 없어서, 아래 Cleanup(먼저 실행됨)이 폴더를 옮긴 뒤 지우게 한다
	wd, _ := os.Getwd()
	t.Cleanup(func() { os.Chdir(wd) })
	path := filepath.Join(dir, config.FileName)
	p1, p2 := freePort(t), freePort(t)
	writeConfig(t, path, "BIND_ADDR=127.0.0.1\nSERVER_PORT="+strconv.Itoa(p1)+"\n")
	s := &supervisor{configPath: path, env: &config.Environment{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), mode: "service", serve: serve}
	cfg, err := s.reload()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.run(ctx, cfg) }()

	base := func(p int) string { return "http://127.0.0.1:" + strconv.Itoa(p) }
	waitOK(t, base(p1)+"/api/health")
	req, _ := http.NewRequest("PUT", base(p1)+"/api/settings", strings.NewReader(`{"values":{"SERVER_PORT":"`+strconv.Itoa(p2)+`"}}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("save: %d", resp.StatusCode)
	}
	resp, err = http.Post(base(p1)+"/api/server/restart", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	waitOK(t, base(p2)+"/api/server")
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("did not stop")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func waitOK(t *testing.T, url string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if resp, err := http.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
	}
	t.Fatalf("%s never answered", url)
}

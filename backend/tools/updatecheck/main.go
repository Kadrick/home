// updatecheck 는 웹 업데이트가 이 OS 에서 실제로 되는지 처음부터 끝까지 확인한다.
// 빌드 세 개를 만들어 가짜 릴리스 서버에 올리고, 설치된 build-1 에게 API 로 업데이트를 시킨다.
//
//  1. build-2: 새 버전으로 바뀌고, 다시 시작하고, 잘 떴다고 기록하는지
//  2. build-3(DB 구조를 바꾼 뒤 시작에 실패하게 만든 빌드): build-2 와 이전 DB 로 되돌아오는지
//
// 사용법 (backend 폴더에서):
//
//	go run ./tools/updatecheck             서버를 직접 실행해서 확인 (Linux, macOS)
//	go run ./tools/updatecheck --service   OS 서비스로 설치해서 확인 (관리자 권한 필요, 끝나면 제거)
//
// --service 는 이 PC 의 HomeMedia 서비스를 바꾸므로, 이미 설치돼 있으면 아무것도 하지 않고 끝낸다.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	good = 2
	bad  = 3
	// 시작 대기: Windows 서비스는 끝난 지 10초 뒤에 다시 켜지고, 확인에 10초가 더 걸린다.
	waitUpdate = 90 * time.Second
)

func main() {
	asService := flag.Bool("service", false, "install as an OS service")
	flag.Parse()
	if err := check(*asService); err != nil {
		fmt.Fprintln(os.Stderr, "updatecheck: FAIL:", err)
		os.Exit(1)
	}
	fmt.Println("updatecheck: ok")
}

type status struct {
	StartedAt time.Time `json:"startedAt"`
	Current   struct {
		Version string `json:"version"`
	} `json:"current"`
	Available bool   `json:"available"`
	Phase     string `json:"phase"`
	Error     string `json:"error"`
	Last      *struct {
		Status string `json:"status"`
		To     string `json:"to"`
		Error  string `json:"error"`
	} `json:"last"`
}

func check(asService bool) (err error) {
	if !asService && runtime.GOOS == "windows" {
		return errors.New("on Windows only a service can update itself: use --service")
	}
	tmp, err := os.MkdirTemp("", "updatecheck-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	base := "http://" + ln.Addr().String()
	releases := map[string]string{} // 지금 "최신"인 릴리스 폴더
	for n := 1; n <= bad; n++ {
		dir := filepath.Join(tmp, fmt.Sprint("build-", n))
		if err := buildRelease(n, dir, base, tmp); err != nil {
			return err
		}
		releases[fmt.Sprint("build-", n)] = dir
	}
	latest := make(chan string, 1)
	latest <- "build-1"
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/update.json", func(w http.ResponseWriter, r *http.Request) {
		v := <-latest
		latest <- v
		http.ServeFile(w, r, filepath.Join(releases[v], "update.json"))
	})
	mux.HandleFunc("/download/{version}/{file}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, filepath.Join(releases[r.PathValue("version")], filepath.Base(r.PathValue("file"))))
	})
	go http.Serve(ln, mux)

	exe := filepath.Join(tmp, "app", "home")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(releases["build-1"], assetName()), exe); err != nil {
		return err
	}
	port, err := freePort()
	if err != nil {
		return err
	}
	config := filepath.Join(tmp, "app", "home.env")
	if err := os.WriteFile(config, fmt.Appendf(nil, "BIND_ADDR=127.0.0.1\nSERVER_PORT=%d\nAUTOTAG_ANALYZERS=off\n", port), 0o600); err != nil {
		return err
	}
	stop, err := start(asService, exe, config)
	if err != nil {
		return err
	}
	defer func() {
		stop()
		if err != nil {
			dumpLog(filepath.Join(tmp, "app", "logs", "server.log"))
		}
	}()

	api := fmt.Sprintf("http://127.0.0.1:%d/api", port)
	first, err := waitFor(api, "build-1 running", func(s status) bool { return s.Current.Version == "build-1" })
	if err != nil {
		return err
	}

	setLatest := func(n int) { <-latest; latest <- fmt.Sprint("build-", n) }

	setLatest(good)
	if err := apply(api); err != nil {
		return err
	}
	second, err := waitFor(api, "updated to build-2", func(s status) bool {
		return s.Current.Version == "build-2" && s.Phase == "idle" && s.Last != nil && s.Last.Status == "ok"
	})
	if err != nil {
		return err
	}
	if !second.StartedAt.After(first.StartedAt) {
		return errors.New("server did not restart")
	}

	setLatest(bad)
	if err := apply(api); err != nil {
		return err
	}
	rolled, err := waitFor(api, "build-3 rolled back to build-2", func(s status) bool {
		return s.Current.Version == "build-2" && s.Phase == "idle" && s.Last != nil && s.Last.Status == "rolled_back" && s.Last.To == "build-3"
	})
	if err != nil {
		return err
	}
	if !strings.Contains(rolled.Last.Error, "updatecheck") || strings.Contains(rolled.Last.Error, "restore database") {
		return fmt.Errorf("unexpected rollback reason %q", rolled.Last.Error)
	}
	if _, err := os.Stat(filepath.Join(tmp, "app", "data", "media.db.failed-update")); err != nil {
		return fmt.Errorf("database was not restored: %w", err)
	}
	res, err := http.Get(api + "/media")
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("media list after rollback: %s", res.Status)
	}
	return nil
}

func assetName() string {
	name := "home-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return name
}

// buildRelease 는 실제 릴리스와 같은 도구로 이 OS 용 빌드 하나를 만든다.
func buildRelease(n int, out, base, tmp string) error {
	fmt.Println("==> build", n)
	args := []string{"run", "./tools/release", "--build", fmt.Sprint(n), "--out", out,
		"--platforms", runtime.GOOS + "/" + runtime.GOARCH,
		"--ldflags", "-X github.com/Kadrick/home/backend/internal/update.releaseBase=" + base}
	cmd := exec.Command("go", args...)
	cmd.Env = os.Environ()
	if n == bad {
		overlay, err := brokenOverlay(tmp)
		if err != nil {
			return err
		}
		cmd.Env = append(cmd.Env, "GOFLAGS=-overlay="+overlay)
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

// brokenOverlay 는 DB 마이그레이션을 하나 적용한 뒤 시작에 실패하는 db.go 를 빌드에만 끼워 넣는다.
func brokenOverlay(tmp string) (string, error) {
	src, err := filepath.Abs(filepath.Join("internal", "db", "db.go"))
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	const from = "\treturn conn, nil\n}"
	code := strings.ReplaceAll(string(b), "\r\n", "\n")
	if strings.Count(code, from) != 1 {
		return "", errors.New("db.go changed: update brokenOverlay")
	}
	code = strings.Replace(code, from, `	if _, err := conn.Exec("INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, 1)"); err != nil {
		return nil, err
	}
	conn.Close()
	return nil, fmt.Errorf("updatecheck: broken on purpose")
}`, 1)
	broken := filepath.Join(tmp, "db_broken.go")
	if err := os.WriteFile(broken, []byte(code), 0o644); err != nil {
		return "", err
	}
	j, err := json.Marshal(map[string]map[string]string{"Replace": {src: broken}})
	if err != nil {
		return "", err
	}
	path := filepath.Join(tmp, "overlay.json")
	return path, os.WriteFile(path, j, 0o644)
}

func run(exe string, args ...string) error {
	fmt.Println("==>", filepath.Base(exe), strings.Join(args, " "))
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd.Run()
}

func start(asService bool, exe, config string) (stop func(), err error) {
	if !asService {
		cmd := exec.Command(exe, "run", "--config", config)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }, nil
	}
	out, err := exec.Command(exe, "service", "status").CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("service status: %w: %s", err, out)
	}
	if strings.TrimSpace(string(out)) != "not installed" {
		return nil, fmt.Errorf("the Home Media service is already installed on this computer (%s)", strings.TrimSpace(string(out)))
	}
	if err := run(exe, "service", "install", "--config", config, "--no-copy", "--no-firewall"); err != nil {
		_ = run(exe, "service", "uninstall", "--config", config)
		return nil, err
	}
	return func() { _ = run(exe, "service", "uninstall", "--config", config) }, nil
}

func apply(api string) error {
	for _, step := range []string{"check", "apply"} {
		res, err := http.Post(api+"/update/"+step, "", nil)
		if err != nil {
			return err
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode >= 300 {
			return fmt.Errorf("%s: %s: %s", step, res.Status, body)
		}
	}
	return nil
}

func waitFor(api, what string, ok func(status) bool) (status, error) {
	started := time.Now()
	var last string
	for time.Since(started) < waitUpdate {
		s, err := get(api)
		if err != nil {
			last = err.Error()
		} else {
			if s.Error != "" {
				return s, fmt.Errorf("%s: update failed: %s", what, s.Error)
			}
			if ok(s) {
				fmt.Printf("==> %s (%s)\n", what, time.Since(started).Round(100*time.Millisecond))
				return s, nil
			}
			last = fmt.Sprintf("%+v %+v", s, s.Last)
		}
		time.Sleep(200 * time.Millisecond)
	}
	return status{}, fmt.Errorf("timed out waiting for: %s (last: %s)", what, last)
}

func get(api string) (s status, err error) {
	c := http.Client{Timeout: 5 * time.Second}
	res, err := c.Get(api + "/update")
	if err != nil {
		return s, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return s, errors.New(res.Status)
	}
	return s, json.NewDecoder(res.Body).Decode(&s)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func dumpLog(path string) {
	if b, err := os.ReadFile(path); err == nil {
		fmt.Printf("==> %s\n%s\n", path, b)
	}
}

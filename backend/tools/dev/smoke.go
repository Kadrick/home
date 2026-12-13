package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// cmdSmoke 는 빌드한 실행 파일을 임시 폴더(미디어·DB)와 빈 포트로 띄워 실제로 동작하는지 본다.
// 개발용 backend/media, backend/data 는 건드리지 않는다.
func cmdSmoke(ctx context.Context, e *env, args []string) error {
	if _, err := parseFlags(args); err != nil {
		return err
	}
	bin := e.binPath()
	if !isFile(bin) {
		return fmt.Errorf("%s 가 없습니다. 먼저 build 를 실행하세요", rel(e.root, bin))
	}
	tmp, err := os.MkdirTemp("", "home-smoke-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	port, err := freePort()
	if err != nil {
		return err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	e.step("실행 파일 확인: %s 를 %s 로 띄웁니다 (임시 폴더 사용)", rel(e.root, bin), base)

	srvCtx, stop := context.WithCancel(ctx)
	defer stop()
	var logs lockedBuffer
	cmd := osExec{}.command(srvCtx, spec{
		dir:  tmp, // 실행 폴더의 .env 를 읽지 않도록 빈 임시 폴더에서 실행
		name: bin,
		env: []string{
			fmt.Sprintf("SERVER_PORT=%d", port),
			"MEDIA_DIR=" + filepath.Join(tmp, "media"),
			"DATA_DIR=" + filepath.Join(tmp, "data"),
		},
	})
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	defer func() {
		stop()
		<-exited
	}()

	client := &http.Client{Timeout: 10 * time.Second}
	err = waitHealthy(ctx, client, base, 60*time.Second, exited)
	if err == nil {
		err = smokeChecks(ctx, client, base, func(format string, a ...any) {
			fmt.Fprintf(e.out, "  통과  "+format+"\n", a...)
		})
	}
	if err != nil {
		fmt.Fprintf(e.err, "\n[dev] 서버 로그:\n%s\n", logs.String())
		return fmt.Errorf("실행 확인 실패: %w", err)
	}
	e.step("실행 확인 완료")
	return nil
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// waitHealthy 는 /api/health 가 200 을 줄 때까지 기다린다. 서버가 먼저 꺼지면 바로 실패한다.
func waitHealthy(ctx context.Context, c *http.Client, base string, timeout time.Duration, exited <-chan error) error {
	deadline := time.Now().Add(timeout)
	for {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/health", nil)
		if resp, err := c.Do(req); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%s 안에 /api/health 가 응답하지 않았습니다", timeout)
		}
		select {
		case err := <-exited:
			return fmt.Errorf("서버가 시작하자마자 꺼졌습니다: %v", err)
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

type mediaItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// smokeChecks 는 사용자가 처음 하는 일(화면 열기 → 올리기 → 목록 → 보기 → 지우기)을 API 로 따라 한다.
func smokeChecks(ctx context.Context, c *http.Client, base string, pass func(string, ...any)) error {
	// 1. 상태
	if _, err := expect(ctx, c, http.MethodGet, base+"/api/health", nil, "", http.StatusOK); err != nil {
		return err
	}
	pass("GET /api/health")

	// 2. 웹 화면 (내장된 index.html, 화면 경로는 SPA fallback)
	for _, p := range []string{"/", "/upload"} {
		resp, body, err := do(ctx, c, http.MethodGet, base+p, nil, "")
		if err != nil {
			return err
		}
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
			return fmt.Errorf("GET %s: %d %s", p, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if strings.Contains(string(body), "아직 빌드되지 않았습니다") {
			pass("GET %s (웹 화면이 내장되지 않은 빌드: API 만 확인)", p)
		} else {
			pass("GET %s (웹 화면)", p)
		}
	}

	// 3. 업로드
	content := []byte("home smoke test " + time.Now().UTC().Format(time.RFC3339Nano))
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("files", "smoke.txt")
	if err != nil {
		return err
	}
	fw.Write(content)
	mw.Close()
	body, err := expect(ctx, c, http.MethodPost, base+"/api/media", &buf, mw.FormDataContentType(), http.StatusCreated)
	if err != nil {
		return err
	}
	var up struct{ Items []mediaItem }
	if err := json.Unmarshal(body, &up); err != nil || len(up.Items) != 1 || up.Items[0].ID == "" {
		return fmt.Errorf("POST /api/media: 예상과 다른 응답 %s", body)
	}
	item := up.Items[0]
	if item.Size != int64(len(content)) {
		return fmt.Errorf("POST /api/media: size = %d, want %d", item.Size, len(content))
	}
	pass("POST /api/media (id %s)", item.ID)

	// 4. 목록에 보이는지
	body, err = expect(ctx, c, http.MethodGet, base+"/api/media?limit=50", nil, "", http.StatusOK)
	if err != nil {
		return err
	}
	var list struct{ Items []mediaItem }
	if err := json.Unmarshal(body, &list); err != nil {
		return fmt.Errorf("GET /api/media: %w", err)
	}
	found := false
	for _, it := range list.Items {
		found = found || it.ID == item.ID
	}
	if !found {
		return fmt.Errorf("GET /api/media: 올린 파일 %s 가 목록에 없습니다", item.ID)
	}
	pass("GET /api/media (목록에 있음)")

	// 5. 원본이 그대로 내려오는지
	body, err = expect(ctx, c, http.MethodGet, base+"/api/media/"+item.ID+"/content", nil, "", http.StatusOK)
	if err != nil {
		return err
	}
	if !bytes.Equal(body, content) {
		return errors.New("GET /api/media/{id}/content: 올린 내용과 다릅니다")
	}
	pass("GET /api/media/{id}/content (내용 일치)")

	// 6. 지우기
	if _, err := expect(ctx, c, http.MethodDelete, base+"/api/media/"+item.ID, nil, "", http.StatusNoContent); err != nil {
		return err
	}
	if _, err := expect(ctx, c, http.MethodGet, base+"/api/media/"+item.ID, nil, "", http.StatusNotFound); err != nil {
		return err
	}
	pass("DELETE /api/media/{id}")
	return nil
}

func do(ctx context.Context, c *http.Client, method, url string, body io.Reader, contentType string) (*http.Response, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("%s %s: %w", method, url, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp, b, err
}

func expect(ctx context.Context, c *http.Client, method, url string, body io.Reader, contentType string, want int) ([]byte, error) {
	resp, b, err := do(ctx, c, method, url, body, contentType)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != want {
		return nil, fmt.Errorf("%s %s: 상태 %d (기대 %d) %s", method, url, resp.StatusCode, want, truncate(b, 300))
	}
	return b, nil
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		return string(b[:n]) + "…"
	}
	return string(b)
}

// lockedBuffer 는 서버 로그를 모아 두는 동시성 안전한 버퍼다.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

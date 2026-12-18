package autotag

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Command 은 로컬 프로그램(예: Python + CLIP 모델)에 분석을 맡기는 어댑터다.
//
// 프로그램은 한 번 띄워 두고 계속 쓴다 (모델을 매번 다시 읽지 않도록).
// 표준 입력으로 요청을 JSON 한 줄씩 보내고, 표준 출력으로 응답을 JSON 한 줄씩 받는다:
//
//	요청: {"id":1,"image":"/abs/path.jpg","vocabulary":[{"tag":"landscape","prompt":"...","hint":"..."}]}
//	응답: {"id":1,"labels":[{"tag":"landscape","confidence":0.83}]}  또는  {"id":1,"error":"..."}
//
// 표준 오류는 서버 로그로 보낸다. 응답이 Timeout 안에 오지 않거나 프로세스가 죽으면
// 프로세스를 끝내고 다음 요청 때 다시 띄운다.
type Command struct {
	Args    []string // 실행할 프로그램과 인자
	Dir     string   // 작업 폴더 (비면 서버 폴더)
	Timeout time.Duration
	Log     *slog.Logger

	mu     sync.Mutex
	proc   *exec.Cmd
	stdin  io.WriteCloser
	lines  chan string
	nextID int64
}

func (c *Command) Name() string { return "command" }

type commandRequest struct {
	ID         int64      `json:"id"`
	Image      string     `json:"image"`
	Vocabulary []Category `json:"vocabulary"`
}

type commandResponse struct {
	ID     int64   `json:"id"`
	Labels []Label `json:"labels"`
	Error  string  `json:"error"`
}

func (c *Command) Analyze(ctx context.Context, img Image) ([]Label, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.start(); err != nil {
		return nil, err
	}
	c.nextID++
	req, err := json.Marshal(commandRequest{ID: c.nextID, Image: img.Path, Vocabulary: Vocabulary})
	if err != nil {
		return nil, err
	}
	if _, err := c.stdin.Write(append(req, '\n')); err != nil {
		c.stop()
		return nil, fmt.Errorf("write request: %w", err)
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			// 응답이 늦게 와서 다음 요청과 섞이지 않도록 프로세스를 끝낸다.
			c.stop()
			return nil, ctx.Err()
		case <-timer.C:
			c.stop()
			return nil, fmt.Errorf("no response in %s", timeout)
		case line, ok := <-c.lines:
			if !ok {
				c.stop()
				return nil, errors.New("analyzer process exited")
			}
			var resp commandResponse
			if err := json.Unmarshal([]byte(line), &resp); err != nil {
				// 모델 라이브러리가 표준 출력에 찍는 잡음은 건너뛴다.
				c.logger().Debug("autotag command: skip non-JSON line", "line", truncate(line, 200))
				continue
			}
			if resp.ID != c.nextID {
				continue // 예전 요청의 늦은 응답
			}
			if resp.Error != "" {
				return nil, errors.New(resp.Error)
			}
			return resp.Labels, nil
		}
	}
}

// start 는 프로세스가 없으면 띄운다. c.mu 를 잡은 상태에서 부른다.
func (c *Command) start() error {
	if c.proc != nil {
		return nil
	}
	if len(c.Args) == 0 {
		return errors.New("AUTOTAG_COMMAND is empty")
	}
	cmd := exec.Command(c.Args[0], c.Args[1:]...)
	cmd.Dir = c.Dir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", c.Args[0], err)
	}
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	log := c.logger()
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			log.Info("autotag command", "stderr", truncate(sc.Text(), 500))
		}
	}()
	go cmd.Wait() //nolint:errcheck // 종료는 lines 가 닫히는 것으로 안다
	c.proc, c.stdin, c.lines = cmd, stdin, lines
	log.Info("autotag command started", "cmd", strings.Join(c.Args, " "), "pid", cmd.Process.Pid)
	return nil
}

// stop 은 프로세스를 끝낸다. c.mu 를 잡은 상태에서 부른다.
func (c *Command) stop() {
	if c.proc == nil {
		return
	}
	c.stdin.Close()
	c.proc.Process.Kill() //nolint:errcheck
	c.proc, c.stdin, c.lines = nil, nil, nil
}

// Close 는 프로세스를 끝낸다.
func (c *Command) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stop()
	return nil
}

func (c *Command) logger() *slog.Logger {
	if c.Log != nil {
		return c.Log
	}
	return slog.New(slog.DiscardHandler)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// SplitCommand 는 명령줄을 인자로 나눈다. 큰따옴표로 공백이 든 경로를 묶을 수 있다
// (예: "C:\Program Files\Python312\python.exe" tools\autotag\clip_tagger.py).
func SplitCommand(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inQuote, has := false, false
	for _, r := range s {
		switch {
		case r == '"':
			inQuote = !inQuote
			has = true
		case (r == ' ' || r == '\t') && !inQuote:
			if has {
				args = append(args, cur.String())
				cur.Reset()
				has = false
			}
		default:
			cur.WriteRune(r)
			has = true
		}
	}
	if inQuote {
		return nil, errors.New("unclosed quote")
	}
	if has {
		args = append(args, cur.String())
	}
	return args, nil
}

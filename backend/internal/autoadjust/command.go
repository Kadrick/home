package autoadjust

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Command 은 로컬 학습기(backend/tools/autoadjust/autoadjust.py)를 한 번 띄워 두고 쓰는 어댑터다.
// 같은 방식으로 말하는 인물 분리 프로그램(internal/cutout)도 이것을 쓴다.
//
// 표준 입력으로 요청을 JSON 한 줄씩 보내고, 표준 출력으로 같은 id 의 응답을 JSON 한 줄씩 받는다.
// 표준 오류는 서버 로그로 보낸다. 응답이 늦거나 프로세스가 죽으면 끝내고 다음 요청 때 다시 띄운다.
// 프로토콜은 autoadjust.py 맨 위 설명을 보라.
type Command struct {
	Args []string
	Env  []string // 더 넣을 환경 변수 (KEY=VALUE)
	Log  *slog.Logger
	Name string // 로그와 오류에 쓸 이름

	slot  chan struct{} // 한 번에 요청 하나 (학습기는 한 줄씩 처리한다)
	proc  *exec.Cmd
	stdin io.WriteCloser
	lines chan string
	// lastErr 는 프로세스가 끝나면 마지막 표준 오류 줄을 한 번 준다 (왜 죽었는지 화면에 알려 주려고).
	lastErr chan string
	nextID  int64
}

// NewCommand 는 Command 를 만든다. 프로세스는 첫 요청 때 띄운다.
func NewCommand(args, env []string, log *slog.Logger) *Command {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Command{Args: args, Env: env, Log: log, Name: "autoadjust", slot: make(chan struct{}, 1)}
}

// Call 은 요청 하나를 보내고 응답을 resp 에 채운다. ctx 가 끝나면 기다리기를 그만둔다.
// req 는 JSON 객체가 되는 값이어야 하고, "id" 는 여기서 채운다.
func (c *Command) Call(ctx context.Context, req map[string]any, resp any) error {
	select {
	case c.slot <- struct{}{}:
	case <-ctx.Done():
		return fmt.Errorf("%s busy: %w", c.Name, ctx.Err())
	}
	defer func() { <-c.slot }()

	// 쉬는 동안 죽은 프로세스(메모리 부족 등)에 보낸 요청은 새로 띄워서 한 번 더 해 본다.
	reused := c.proc != nil
	err := c.exchange(ctx, req, resp)
	if reused && errors.Is(err, errDied) {
		c.Log.Warn(c.Name+" command had exited, starting it again", "err", err)
		err = c.exchange(ctx, req, resp)
	}
	return err
}

// errDied 는 답을 주기 전에 프로세스가 끝났다는 뜻이다.
var errDied = errors.New("process exited")

func (c *Command) exchange(ctx context.Context, req map[string]any, resp any) error {
	if err := c.start(); err != nil {
		return err
	}
	c.nextID++
	req["id"] = c.nextID
	line, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if _, err := c.stdin.Write(append(line, '\n')); err != nil {
		c.stop()
		return fmt.Errorf("%s %w: write request: %v", c.Name, errDied, err)
	}
	for {
		select {
		case <-ctx.Done():
			// 늦은 응답이 다음 요청과 섞이지 않게 프로세스를 끝낸다.
			c.stop()
			return ctx.Err()
		case out, ok := <-c.lines:
			if !ok {
				err := c.exitError()
				c.stop()
				return err
			}
			var head struct {
				ID    int64  `json:"id"`
				Error string `json:"error"`
			}
			if json.Unmarshal([]byte(out), &head) != nil {
				c.Log.Debug(c.Name+": skip non-JSON line", "line", truncate(out, 200))
				continue
			}
			if head.ID != c.nextID {
				continue // 예전 요청의 늦은 응답
			}
			if head.Error != "" {
				return errors.New(head.Error)
			}
			return json.Unmarshal([]byte(out), resp)
		}
	}
}

// exitError 는 프로그램이 죽기 전에 표준 오류에 남긴 마지막 줄(Python 이면 오류 이름)을 붙인다.
func (c *Command) exitError() error {
	err := fmt.Errorf("%s %w", c.Name, errDied)
	select {
	case last := <-c.lastErr:
		if last != "" {
			return fmt.Errorf("%w: %s", err, truncate(last, 300))
		}
	case <-time.After(2 * time.Second):
	}
	return err
}

func (c *Command) start() error {
	if c.proc != nil {
		return nil
	}
	if len(c.Args) == 0 {
		return errors.New("AUTOADJUST_COMMAND is empty")
	}
	cmd := exec.Command(c.Args[0], c.Args[1:]...)
	cmd.Env = append(os.Environ(), c.Env...)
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
	lines, lastErr := make(chan string, 16), make(chan string, 1)
	var readers sync.WaitGroup
	readers.Go(func() {
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	})
	readers.Go(func() {
		last := ""
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if t := strings.TrimSpace(sc.Text()); t != "" {
				last = t
				c.Log.Info(c.Name+" command", "stderr", truncate(t, 500))
			}
		}
		lastErr <- last
	})
	go func() {
		readers.Wait() // Wait 은 파이프를 닫으므로 다 읽은 뒤에 부른다
		cmd.Wait()     //nolint:errcheck // 종료는 lines 가 닫히는 것으로 안다
	}()
	c.proc, c.stdin, c.lines, c.lastErr = cmd, stdin, lines, lastErr
	c.Log.Info(c.Name+" command started", "cmd", strings.Join(c.Args, " "), "pid", cmd.Process.Pid)
	return nil
}

func (c *Command) stop() {
	if c.proc == nil {
		return
	}
	c.stdin.Close()
	c.proc.Process.Kill() //nolint:errcheck
	c.proc, c.stdin, c.lines, c.lastErr = nil, nil, nil, nil
}

// Close 는 프로세스를 끝낸다. 요청이 진행 중이면 끝날 때까지 기다린다(최대 5초).
func (c *Command) Close() error {
	select {
	case c.slot <- struct{}{}:
		defer func() { <-c.slot }()
	case <-time.After(5 * time.Second):
	}
	c.stop()
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// SplitCommand 는 명령줄을 인자로 나눈다. 큰따옴표로 공백이 든 경로를 묶을 수 있다.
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

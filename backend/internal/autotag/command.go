package autotag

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

	"github.com/Kadrick/home/backend/internal/aidevice"
)

// gpuRetryAfter 는 GPU 를 잠깐 못 써서 CPU 로 도는 프로그램을 다시 띄워 보는 간격이다.
const gpuRetryAfter = 30 * time.Minute

// Command 은 로컬 프로그램(예: Python + CLIP 모델)에 분석을 맡기는 어댑터다.
//
// 프로그램은 한 번 띄워 두고 계속 쓴다 (모델을 매번 다시 읽지 않도록).
// 표준 입력으로 요청을 JSON 한 줄씩 보내고, 표준 출력으로 응답을 JSON 한 줄씩 받는다:
//
//	요청: {"id":1,"image":"/abs/path.jpg","vocabulary":[{"tag":"landscape","prompt":"...","hint":"..."}]}
//	응답: {"id":1,"labels":[{"tag":"landscape","confidence":0.83}]}  또는  {"id":1,"error":"..."}
//
// 응답에 "runtime" 을 넣으면(aidevice.Runtime) 어느 장치에서 도는지 화면에 보인다.
//
// 학습을 지원하는 프로그램은 직접 고친 태그도 배운다 (지원하지 않으면 error 로 답하면 된다):
//
//	요청: {"id":2,"op":"train","threshold":0.5,"vocabulary":[...],"samples":[{"image":"...","group":"...","tags":{"cosplay":1,"food":0}}]}
//	요청: {"id":3,"op":"status"}
//	응답: {"id":2,"learned":{"labels":42,"tags":["cosplay"],"trainedAt":"...","metrics":{"tested":42,"before":10,"after":35}}}
//
// 표준 오류는 서버 로그로 보낸다. 응답이 Timeout 안에 오지 않거나 프로세스가 죽으면
// 프로세스를 끝내고 다음 요청 때 다시 띄운다.
type Command struct {
	Args    []string // 실행할 프로그램과 인자
	Dir     string   // 작업 폴더 (비면 서버 폴더)
	Env     []string // 더 넘길 환경 변수 (예: 학습 결과를 둘 위치)
	Timeout time.Duration
	Log     *slog.Logger

	mu    sync.Mutex
	proc  *exec.Cmd
	stdin io.WriteCloser
	lines chan string
	// lastErr 로 프로그램이 끝날 때 표준 오류의 마지막 줄이 한 번 온다.
	lastErr chan string
	nextID  int64
	started time.Time

	// runtime 은 프로그램이 마지막으로 알려 준 실행 상태다. 분석하는 동안에도 화면이 읽을 수 있게 따로 지킨다.
	runtimeMu sync.Mutex
	runtime   *aidevice.Runtime
}

// Runtime 은 프로그램이 어느 장치에서 도는지다. 아직 모르거나 알려 주지 않는 프로그램이면 nil.
func (c *Command) Runtime() *aidevice.Runtime {
	c.runtimeMu.Lock()
	defer c.runtimeMu.Unlock()
	return c.runtime
}

func (c *Command) Name() string { return "command" }

type commandRequest struct {
	ID         int64      `json:"id"`
	Op         string     `json:"op,omitempty"` // 비면 분석, train = 학습, status = 학습 상태
	Image      string     `json:"image,omitempty"`
	Vocabulary []Category `json:"vocabulary,omitempty"`
	Samples    []Sample   `json:"samples,omitempty"`
	Threshold  float64    `json:"threshold,omitempty"`
}

type commandResponse struct {
	ID      int64    `json:"id"`
	Labels  []Label  `json:"labels"`
	Learned *Learned `json:"learned"`
	Error   string   `json:"error"`
	// Runtime 은 알려 주지 않아도 된다.
	Runtime *aidevice.Runtime `json:"runtime"`
}

func (c *Command) Analyze(ctx context.Context, img Image) ([]Label, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	resp, err := c.call(ctx, commandRequest{Image: img.Path, Vocabulary: Vocabulary}, timeout)
	return resp.Labels, err
}

// LearnStatus 는 프로그램을 띄워 지난 학습 결과를 묻는다.
func (c *Command) LearnStatus(ctx context.Context) (Learned, error) {
	return c.learn(ctx, commandRequest{Op: "status"})
}

// Learn 은 직접 고친 태그를 배우게 한다.
func (c *Command) Learn(ctx context.Context, samples []Sample, threshold float64) (Learned, error) {
	return c.learn(ctx, commandRequest{Op: "train", Vocabulary: Vocabulary, Samples: samples, Threshold: threshold})
}

func (c *Command) learn(ctx context.Context, req commandRequest) (Learned, error) {
	resp, err := c.call(ctx, req, learnTimeout)
	if err != nil {
		return Learned{}, err
	}
	if resp.Learned == nil {
		return Learned{}, errors.New("this analyzer program does not support learning")
	}
	return *resp.Learned, nil
}

// call 은 요청 하나를 보내고 그 응답을 기다린다.
func (c *Command) call(ctx context.Context, r commandRequest, timeout time.Duration) (commandResponse, error) {
	var none commandResponse
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.proc != nil && time.Since(c.started) > gpuRetryAfter && c.Runtime().MayRecover() {
		c.logger().Info("autotag command: trying the GPU again")
		c.stop()
	}
	if err := c.start(); err != nil {
		return none, err
	}
	c.nextID++
	r.ID = c.nextID
	req, err := json.Marshal(r)
	if err != nil {
		return none, err
	}
	if _, err := c.stdin.Write(append(req, '\n')); err != nil {
		err = c.exitError(fmt.Errorf("write request: %w", err))
		c.stop()
		return none, err
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			// 응답이 늦게 와서 다음 요청과 섞이지 않도록 프로세스를 끝낸다.
			c.stop()
			return none, ctx.Err()
		case <-timer.C:
			c.stop()
			return none, fmt.Errorf("no response in %s", timeout)
		case line, ok := <-c.lines:
			if !ok {
				err := c.exitError(errors.New("analyzer process exited"))
				c.stop()
				return none, err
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
			if resp.Runtime != nil {
				c.runtimeMu.Lock()
				c.runtime = resp.Runtime
				c.runtimeMu.Unlock()
			}
			if resp.Error != "" {
				return none, errors.New(resp.Error)
			}
			return resp, nil
		}
	}
}

// exitError 는 프로그램이 죽기 전에 표준 오류에 남긴 마지막 줄(Python 이면 오류 이름)을 붙인다.
// 서버 로그를 열지 않아도 화면에서 이유를 볼 수 있게 하려는 것이다.
func (c *Command) exitError(err error) error {
	select {
	case last := <-c.lastErr:
		if last != "" {
			return fmt.Errorf("%w: %s", err, truncate(last, 300))
		}
	case <-time.After(2 * time.Second):
	}
	return err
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
	lastErr := make(chan string, 1)
	go func() {
		last := ""
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			if t := strings.TrimSpace(sc.Text()); t != "" {
				last = t
				log.Info("autotag command", "stderr", truncate(t, 500))
			}
		}
		lastErr <- last
	}()
	go cmd.Wait() //nolint:errcheck // 종료는 lines 가 닫히는 것으로 안다
	c.proc, c.stdin, c.lines, c.lastErr, c.started = cmd, stdin, lines, lastErr, time.Now()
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

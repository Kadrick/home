package autotag

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// 테스트 실행 파일 자신을 가짜 분석 프로그램으로 띄운다 (Python 없이 프로토콜만 확인).
func TestMain(m *testing.M) {
	if mode := os.Getenv("AUTOTAG_FAKE_COMMAND"); mode != "" {
		fakeCommand(mode)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeCommand(mode string) {
	fmt.Fprintln(os.Stderr, "fake analyzer ready")
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req commandRequest
		json.Unmarshal(sc.Bytes(), &req)
		switch {
		case mode == "slow":
			time.Sleep(time.Hour)
		case mode == "crash":
			fmt.Fprintln(os.Stderr, "ModuleNotFoundError: No module named 'torch'")
			os.Exit(3)
		case req.Op == "train":
			fmt.Printf(`{"id":%d,"learned":{"labels":%d,"tags":["%s"],"trainedAt":"2026-12-22T00:00:00Z"}}`+"\n",
				req.ID, len(req.Samples), os.Getenv("AUTOTAG_MODEL_PATH"))
		case req.Op == "status" && mode == "old":
			fmt.Printf(`{"id":%d,"error":"KeyError: 'image'"}`+"\n", req.ID)
		case strings.Contains(req.Image, "bad"):
			fmt.Printf(`{"id":%d,"error":"cannot read image"}`+"\n", req.ID)
		default:
			fmt.Println("Loading weights... (noise on stdout)")
			if mode == "gpu-lost" {
				fmt.Printf(`{"id":%d,"labels":[],"runtime":{"device":"cpu","reason":"gpu_failed","detail":"%d"}}`+"\n", req.ID, os.Getpid())
				continue
			}
			fmt.Printf(`{"id":%d,"labels":[{"tag":"landscape","confidence":0.8},{"tag":"%s","confidence":0.6}]}`+"\n",
				req.ID, req.Vocabulary[0].Tag)
		}
	}
}

func fakeCommandAnalyzer(t *testing.T, mode string, timeout time.Duration) *Command {
	t.Helper()
	t.Setenv("AUTOTAG_FAKE_COMMAND", mode)
	c := &Command{Args: []string{os.Args[0], "-test.run=^$"}, Timeout: timeout}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestCommandReusesProcess(t *testing.T) {
	c := fakeCommandAnalyzer(t, "ok", 10*time.Second)
	ctx := context.Background()
	pid := 0
	for range 3 {
		got, err := c.Analyze(ctx, Image{Path: "/x.jpg"})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].Tag != "landscape" || got[1].Tag != Vocabulary[0].Tag {
			t.Fatalf("got %+v", got)
		}
		if pid == 0 {
			pid = c.proc.Process.Pid
		} else if c.proc.Process.Pid != pid {
			t.Fatal("process should be reused")
		}
	}
	if _, err := c.Analyze(ctx, Image{Path: "/bad.jpg"}); err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Fatalf("want analyzer error, got %v", err)
	}
	// 오류 응답 뒤에도 같은 프로세스로 계속된다
	if _, err := c.Analyze(ctx, Image{Path: "/x.jpg"}); err != nil {
		t.Fatal(err)
	}
}

func TestCommandTimeoutRestarts(t *testing.T) {
	c := fakeCommandAnalyzer(t, "slow", 300*time.Millisecond)
	if _, err := c.Analyze(context.Background(), Image{Path: "/x.jpg"}); err == nil || !strings.Contains(err.Error(), "no response") {
		t.Fatalf("got %v", err)
	}
	if c.proc != nil {
		t.Fatal("timed-out process should be stopped")
	}
}

func TestCommandCrash(t *testing.T) {
	c := fakeCommandAnalyzer(t, "crash", 10*time.Second)
	if _, err := c.Analyze(context.Background(), Image{Path: "/x.jpg"}); err == nil || !strings.Contains(err.Error(), "No module named 'torch'") {
		t.Fatalf("got %v", err)
	}
	if _, err := c.Analyze(context.Background(), Image{Path: "/x.jpg"}); err == nil {
		t.Fatal("still crashing, want error (after restart)")
	}
}

func TestCommandMissingProgram(t *testing.T) {
	c := &Command{Args: []string{"/no/such/program"}}
	if _, err := c.Analyze(context.Background(), Image{}); err == nil {
		t.Fatal("want error")
	}
}

func TestCommandLearn(t *testing.T) {
	c := fakeCommandAnalyzer(t, "ok", 10*time.Second)
	c.Env = []string{"AUTOTAG_MODEL_PATH=here"}
	got, err := c.Learn(context.Background(), []Sample{{Image: "/x.jpg", Tags: map[string]int{"food": 0}}}, 0.5)
	if err != nil || got.Labels != 1 || got.Tags[0] != "here" {
		t.Fatalf("%+v %v", got, err)
	}
	old := fakeCommandAnalyzer(t, "old", 10*time.Second)
	if _, err := old.LearnStatus(context.Background()); err == nil {
		t.Fatal("a program without learning should report an error")
	}
}

func TestCommandRetriesGPU(t *testing.T) {
	c := fakeCommandAnalyzer(t, "gpu-lost", 10*time.Second)
	analyze := func() string {
		t.Helper()
		if _, err := c.Analyze(context.Background(), Image{Path: "/x.jpg"}); err != nil {
			t.Fatal(err)
		}
		return c.Runtime().Detail // 프로세스 번호
	}
	if c.Runtime() != nil {
		t.Fatal("띄우기 전에는 몰라야 합니다")
	}
	first := analyze()
	if analyze() != first {
		t.Fatal("바로 다시 띄우면 안 됩니다")
	}
	c.started = time.Now().Add(-gpuRetryAfter - time.Minute)
	if analyze() == first {
		t.Fatal("시간이 지나면 다시 띄워 GPU 를 써 봐야 합니다")
	}
}

func TestDeviceConfig(t *testing.T) {
	env := map[string]string{"AUTOTAG_ANALYZERS": "command", "AUTOTAG_COMMAND": "python x.py", "AUTOTAG_DEVICE": "GPU"}
	cfg, err := ConfigFromEnv(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if c := cfg.Build(nil, "/data").(*Command); !slices.Contains(c.Env, "AUTOTAG_DEVICE=gpu") {
		t.Fatalf("env %v", c.Env)
	}
	env["AUTOTAG_DEVICE"] = "npu"
	if _, err := ConfigFromEnv(func(k string) string { return env[k] }); err == nil {
		t.Fatal("모르는 장치는 오류여야 합니다")
	}
}

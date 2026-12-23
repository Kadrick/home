package cutout

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

// TestMain 은 이 테스트 실행 파일을 가짜 인물 분리 프로그램으로도 쓴다 (Python 없이 어디서나 돈다).
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_CUTOUT") == "" {
		os.Exit(m.Run())
	}
	var buf bytes.Buffer
	png.Encode(&buf, image.NewGray(image.Rect(0, 0, 4, 2)))
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		var req struct{ ID int }
		json.Unmarshal(sc.Bytes(), &req)
		mask := base64.StdEncoding.EncodeToString(buf.Bytes())
		switch {
		case strings.Contains(sc.Text(), "bad.jpg"):
			mask = "AAAA"
		case strings.Contains(sc.Text(), "fail.jpg"):
			fmt.Printf(`{"id":%d,"error":"no person"}`+"\n", req.ID)
			continue
		}
		fmt.Printf(`{"id":%d,"mask":%q,"model":"isnet","runtime":{"device":"dml"}}`+"\n", req.ID, mask)
		if strings.Contains(sc.Text(), "last.jpg") {
			return
		}
	}
}

func fake(t *testing.T, idle time.Duration, log io.Writer) *Service {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_CUTOUT", "1")
	s := newService([]string{exe}, slog.New(slog.NewTextHandler(log, nil)), idle)
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMask(t *testing.T) {
	s := fake(t, time.Minute, io.Discard)
	res, err := s.Mask(context.Background(), "a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := png.DecodeConfig(bytes.NewReader(res.PNG)); err != nil || cfg.Width != 4 || cfg.Height != 2 || !res.Runtime.OnGPU() || s.Status() != res.Status {
		t.Fatalf("mask %v %v %v", cfg, err, res.Status)
	}
	if _, err := s.Mask(context.Background(), "fail.jpg"); err == nil || err.Error() != "no person" {
		t.Errorf("err = %v", err)
	}
	if _, err := s.Mask(context.Background(), "bad.jpg"); err == nil {
		t.Error("PNG 가 아닌 답은 오류여야 한다")
	}
	if _, err := s.Mask(context.Background(), "a.jpg"); err != nil {
		t.Errorf("오류 뒤에도 계속 쓸 수 있어야 한다: %v", err)
	}
}

func TestStopsWhenIdleAndStartsAgain(t *testing.T) {
	var log bytes.Buffer
	s := fake(t, 20*time.Millisecond, &log)
	if _, err := s.Mask(context.Background(), "a.jpg"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if _, err := s.Mask(context.Background(), "a.jpg"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if n := strings.Count(log.String(), "cutout command started"); n != 2 {
		t.Errorf("%d번 띄웠다, 쉬는 동안 끝냈다가 다시 띄워야 한다", n)
	}
}

// 쉬는 동안 프로그램이 죽어도(메모리 부족 등) 다음 사진은 새로 띄워서 처리한다.
func TestRestartsAfterCrash(t *testing.T) {
	s := fake(t, time.Minute, io.Discard)
	for range 3 {
		if _, err := s.Mask(context.Background(), "last.jpg"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestOff(t *testing.T) {
	s, err := New("  ", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Mask(context.Background(), "a.jpg"); !errors.Is(err, ErrOff) {
		t.Errorf("err = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Error(err)
	}
	if _, err := New(`"py`, nil); err == nil {
		t.Error("따옴표가 안 닫힌 명령은 오류여야 한다")
	}
}

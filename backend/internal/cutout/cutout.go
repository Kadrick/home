// Package cutout 은 사진에서 인물만 가려낸 마스크를 만든다. 편집 화면의 배경 정리에 쓴다.
//
// 모델은 저장소에 없다. home cutout install 로 서버 PC 에 설치한 프로그램(tools/cutout/cutout.py)이 맡고,
// 설치하지 않았으면 꺼져 있다.
package cutout

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"log/slog"
	"sync"
	"time"

	"github.com/Kadrick/home/backend/internal/autoadjust"
)

// ErrOff 는 인물 분리 프로그램이 설치되지 않았을 때 돌려준다.
var ErrOff = errors.New("cutout is off")

const (
	// callTimeout 은 한 장을 기다리는 시간이다. 처음에는 모델도 읽어야 하고, GPU 가 없으면 느리니 넉넉히 잡는다.
	callTimeout = 3 * time.Minute
	// idleAfter 동안 쓰지 않으면 프로그램을 끝내 메모리(그래픽 메모리 포함)를 돌려준다.
	idleAfter = 5 * time.Minute
)

// Service 는 인물 분리 프로그램 하나를 필요할 때 띄워서 쓴다. nil 이면 꺼진 것과 같다.
type Service struct {
	cmd  *autoadjust.Command
	slot chan struct{} // 한 번에 한 장
	// idle 은 after 동안 쓰지 않으면 프로그램을 끝낸다.
	idle  *time.Timer
	after time.Duration

	mu   sync.Mutex
	last Status
}

// New 는 CUTOUT_COMMAND 값으로 Service 를 만든다. 비었으면 꺼진 Service 다.
// device 는 연산 장치(CUTOUT_DEVICE)다: auto, cpu, gpu.
func New(command, device string, log *slog.Logger) (*Service, error) {
	args, err := autoadjust.SplitCommand(command)
	if err != nil {
		return nil, fmt.Errorf("CUTOUT_COMMAND: %w", err)
	}
	if len(args) == 0 {
		return nil, nil
	}
	s := newService(args, log, idleAfter)
	s.cmd.Env = append(s.cmd.Env, "CUTOUT_DEVICE="+device)
	return s, nil
}

func newService(args []string, log *slog.Logger, idle time.Duration) *Service {
	cmd := autoadjust.NewCommand(args, []string{"PYTHONIOENCODING=utf-8"}, log)
	cmd.Name = "cutout"
	s := &Service{cmd: cmd, slot: make(chan struct{}, 1)}
	s.idle = time.AfterFunc(idle, func() {
		select {
		case s.slot <- struct{}{}:
			cmd.Close()
			<-s.slot
		default: // 쓰는 중이면 끝날 때 시계를 다시 맞춘다
		}
	})
	s.idle.Stop()
	s.after = idle
	return s
}

// Result 는 가려낸 결과다.
type Result struct {
	// PNG 는 인물이 흰색인 흑백 그림이다.
	PNG []byte `json:"mask"`
	Status
}

// Status 는 프로그램이 마지막으로 알려준 상태다. 아직 한 번도 쓰지 않았으면 비어 있다.
type Status struct {
	Model   string  `json:"model"`
	Runtime Runtime `json:"runtime"`
}

// Runtime 은 모델이 실제로 도는 곳이다.
type Runtime struct {
	Device     string `json:"device"` // cpu, dml(Windows GPU), cuda
	DeviceName string `json:"deviceName"`
	Reason     string `json:"reason"` // GPU 를 못 쓴 이유: cpu_build, gpu_failed
	Library    string `json:"library"`
}

// OnGPU 는 그래픽카드로 도는지 알려준다.
func (r Runtime) OnGPU() bool { return r.Device != "" && r.Device != "cpu" }

// Status 는 마지막 상태를 돌려준다. 프로그램을 새로 띄우지 않는다.
func (s *Service) Status() Status {
	if s == nil {
		return Status{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// Mask 는 path 의 사진에서 인물을 가려낸다.
func (s *Service) Mask(ctx context.Context, path string) (Result, error) {
	var res Result
	if s == nil {
		return res, ErrOff
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	select {
	case s.slot <- struct{}{}:
	case <-ctx.Done():
		return res, ctx.Err()
	}
	defer func() {
		s.idle.Reset(s.after)
		<-s.slot
	}()
	if err := s.cmd.Call(ctx, map[string]any{"op": "mask", "image": path}, &res); err != nil {
		return res, err
	}
	if _, err := png.DecodeConfig(bytes.NewReader(res.PNG)); err != nil {
		return res, fmt.Errorf("cutout returned a bad mask: %w", err)
	}
	s.mu.Lock()
	s.last = res.Status
	s.mu.Unlock()
	return res, nil
}

// Close 는 프로그램을 끝낸다.
func (s *Service) Close() error {
	if s == nil {
		return nil
	}
	s.idle.Stop()
	return s.cmd.Close()
}

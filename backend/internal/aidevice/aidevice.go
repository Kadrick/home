// Package aidevice 는 AI 모델을 CPU 와 GPU 중 어디서 돌릴지에 대한 공통 부분이다:
// 설정 값(auto, cpu, gpu), 이 PC 의 NVIDIA GPU 찾기, 모델 프로그램이 알려 주는 실제 실행 상태.
package aidevice

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 설정에서 고를 수 있는 값. GPU 를 쓸 수 없으면 모델은 멈추지 않고 CPU 로 돈다.
const (
	Auto = "auto" // GPU 를 쓸 수 있으면 GPU
	CPU  = "cpu"
	GPU  = "gpu"
)

// Choices 는 설정 화면에 보이는 순서다.
var Choices = []string{Auto, CPU, GPU}

// ParseChoice 는 설정 값을 읽는다. 비면 auto 다.
func ParseChoice(key, value string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(value)); v {
	case "":
		return Auto, nil
	case Auto, CPU, GPU:
		return v, nil
	default:
		return "", fmt.Errorf("%s: unknown device %q (%s)", key, v, strings.Join(Choices, ", "))
	}
}

// GPU 를 쓰려고 했지만 CPU 로 도는 이유 (Runtime.Reason).
const (
	ReasonCPUBuild = "cpu_build"  // CPU 용 라이브러리가 설치됨
	ReasonNoGPU    = "no_gpu"     // 라이브러리가 GPU 를 찾지 못함
	ReasonFailed   = "gpu_failed" // GPU 에서 오류가 남 (메모리 부족 등)
)

// Runtime 은 모델 프로그램이 알려 주는 실제 실행 상태다.
type Runtime struct {
	Device     string   `json:"device"` // cpu | cuda | dml(DirectML, Windows GPU)
	DeviceName string   `json:"deviceName,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Detail     string   `json:"detail,omitempty"` // gpu_failed 일 때 오류 내용
	Library    string   `json:"library,omitempty"`
	Model      string   `json:"model,omitempty"`
	PhotoMs    *float64 `json:"photoMs,omitempty"` // 마지막 사진 한 장에 걸린 시간
}

// MayRecover 는 프로그램을 다시 띄우면 GPU 를 쓰게 될 수도 있는지다. PC 를 켠 직후라 드라이버가
// 덜 떴거나, 게임이 GPU 메모리를 다 쓰고 있었던 경우다.
func (r *Runtime) MayRecover() bool {
	return r != nil && r.Device == CPU && (r.Reason == ReasonNoGPU || r.Reason == ReasonFailed)
}

// Card 는 이 PC 의 NVIDIA 그래픽카드다.
type Card struct {
	Name     string `json:"name"`
	MemoryMB int    `json:"memoryMB"`
	Driver   string `json:"driver"`
}

// TorchIndex 는 이 카드의 드라이버로 돌릴 수 있는 GPU 용 PyTorch 를 받을 곳이다.
// CUDA 13 은 드라이버 580 부터, CUDA 12 는 528 부터 된다.
func (c Card) TorchIndex() (string, error) {
	major, _, _ := strings.Cut(c.Driver, ".")
	n, err := strconv.Atoi(major)
	switch {
	case err == nil && n >= 580:
		return "https://download.pytorch.org/whl/cu130", nil
	case err == nil && n < 528:
		return "", fmt.Errorf("the NVIDIA driver %s is too old: update it from https://www.nvidia.com/drivers and try again", c.Driver)
	}
	return "https://download.pytorch.org/whl/cu126", nil
}

// Detect 는 nvidia-smi(드라이버에 들어 있음)로 그래픽카드를 찾는다. 없으면 nil.
func Detect() *Card {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi",
		"--query-gpu=name,memory.total,driver_version", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	return parseCard(string(out))
}

func parseCard(out string) *Card {
	line, _, _ := strings.Cut(strings.TrimSpace(out), "\n") // 여러 장이면 PyTorch 가 쓰는 첫 번째
	parts := strings.Split(line, ",")
	if len(parts) != 3 {
		return nil
	}
	mb, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
	return &Card{Name: strings.TrimSpace(parts[0]), MemoryMB: mb, Driver: strings.TrimSpace(parts[2])}
}

// Cached 는 화면이 자주 물어도 detect 를 every 마다 한 번만 부르게 한다.
func Cached(detect func() *Card, every time.Duration) func() *Card {
	var mu sync.Mutex
	var at time.Time
	var card *Card
	return func() *Card {
		mu.Lock()
		defer mu.Unlock()
		if at.IsZero() || time.Since(at) > every {
			card, at = detect(), time.Now()
		}
		return card
	}
}

// Setup 은 웹에서 시키는 "GPU용으로 설치" 의 진행 상황이다.
type Setup struct {
	Running bool   `json:"running"`
	Step    int    `json:"step"` // 1: Python 환경, 2: 내려받기, 3: 모델, 4: 시험, 5: 다시 시작
	Error   string `json:"error,omitempty"`
}

// 설치를 시작할 수 없는 이유.
var (
	ErrRunning      = errors.New("already installing")
	ErrNoCard       = errors.New("no NVIDIA GPU found on this PC")
	ErrNotInstalled = errors.New("the tagging AI was not installed with \"home autotag install\"")
	ErrDiskSpace    = errors.New("not enough free disk space")
)

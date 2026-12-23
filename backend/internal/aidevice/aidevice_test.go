package aidevice

import (
	"strings"
	"testing"
	"time"
)

func TestParseChoice(t *testing.T) {
	for in, want := range map[string]string{"": Auto, " GPU ": GPU, "cpu": CPU, "auto": Auto} {
		if got, err := ParseChoice("K", in); err != nil || got != want {
			t.Errorf("%q → %q, %v", in, got, err)
		}
	}
	if _, err := ParseChoice("AUTOTAG_DEVICE", "tpu"); err == nil || !strings.HasPrefix(err.Error(), "AUTOTAG_DEVICE:") {
		t.Errorf("err = %v", err)
	}
}

func TestParseCard(t *testing.T) {
	c := parseCard("NVIDIA GeForce RTX 4070 Ti SUPER, 16376, 591.44\r\nNVIDIA Other, 1, 2\r\n")
	if c == nil || *c != (Card{"NVIDIA GeForce RTX 4070 Ti SUPER", 16376, "591.44"}) {
		t.Fatalf("card = %+v", c)
	}
	for _, out := range []string{"", "No devices were found"} {
		if c := parseCard(out); c != nil {
			t.Errorf("%q → %+v", out, c)
		}
	}
}

func TestTorchIndex(t *testing.T) {
	for driver, want := range map[string]string{"591.44": "/cu130", "580.10": "/cu130", "566.36": "/cu126", "?": "/cu126"} {
		if got, err := (Card{Driver: driver}).TorchIndex(); err != nil || !strings.HasSuffix(got, want) {
			t.Errorf("%s → %s, %v", driver, got, err)
		}
	}
	if _, err := (Card{Driver: "472.12"}).TorchIndex(); err == nil {
		t.Error("오래된 드라이버는 업데이트하라고 해야 합니다")
	}
}

func TestCached(t *testing.T) {
	n := 0
	get := Cached(func() *Card { n++; return nil }, time.Hour)
	get()
	get()
	if n != 1 {
		t.Errorf("detect called %d times", n)
	}
}

func TestMayRecover(t *testing.T) {
	var none *Runtime
	for _, tc := range []struct {
		r    *Runtime
		want bool
	}{
		{none, false},
		{&Runtime{Device: "cuda"}, false},
		{&Runtime{Device: "cpu"}, false},
		{&Runtime{Device: "cpu", Reason: ReasonCPUBuild}, false},
		{&Runtime{Device: "cpu", Reason: ReasonNoGPU}, true},
		{&Runtime{Device: "cpu", Reason: ReasonFailed}, true},
	} {
		if got := tc.r.MayRecover(); got != tc.want {
			t.Errorf("%+v → %v", tc.r, got)
		}
	}
}

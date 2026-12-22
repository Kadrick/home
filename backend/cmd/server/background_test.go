package main

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestBackgroundWait(t *testing.T) {
	var b background
	var finished atomic.Bool
	release := make(chan struct{})
	b.start(func() { <-release; finished.Store(true) })
	if b.wait(20 * time.Millisecond) {
		t.Fatal("아직 도는 일이 있으면 false 여야 합니다")
	}
	close(release)
	if !b.wait(5*time.Second) || !finished.Load() {
		t.Fatal("일이 끝난 뒤에 돌아와야 합니다")
	}
}

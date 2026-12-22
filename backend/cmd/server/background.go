package main

import (
	"sync"
	"time"
)

// backgroundStopTimeout 은 뒤에서 도는 일이 멈추기를 기다리는 시간이다. 넘으면 기다리지 않고 진행한다
// (멈추지 않는 일 하나 때문에 다시 시작이 끝나지 않는 일을 막는다).
const backgroundStopTimeout = 30 * time.Second

// background 는 serve 가 뒤에서 돌리는 일을 모아 두었다가 끝날 때까지 기다린다.
type background struct{ wg sync.WaitGroup }

func (b *background) start(fn func()) { b.wg.Go(fn) }

// wait 은 모두 끝나면 true, timeout 이 지나면 false 다.
func (b *background) wait(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() { b.wg.Wait(); close(done) }()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

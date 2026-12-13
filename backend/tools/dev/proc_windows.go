//go:build windows

package main

import (
	"os/exec"
	"strconv"
)

// setupProcess 는 멈출 때 taskkill /T 로 자식 프로세스 트리 전체를 끝낸다.
// Windows 에서는 npm.cmd → node 처럼 손자 프로세스가 생기는데, 부모만 끝내면 node 가 남아
// 포트와 node_modules 파일을 계속 잡고 있기 때문이다.
func setupProcess(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
}

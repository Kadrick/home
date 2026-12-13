//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// setupProcess 는 자식 프로세스를 새 프로세스 그룹으로 띄우고, 멈출 때 그룹 전체에 SIGINT 를 보낸다.
// npm run dev 처럼 손자 프로세스(node)를 만드는 명령도 함께 정리되고, 서버는 정상 종료 처리를 한다.
// 그래도 WaitDelay 안에 안 꺼지면 exec 가 강제로 끝낸다.
func setupProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT)
	}
}

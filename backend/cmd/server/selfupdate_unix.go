//go:build !windows

package main

import (
	"os"
	"syscall"
)

// execSelf 는 이 프로세스를 exe 로 바꾼다. PID 가 그대로라 systemd·launchd 는 다시 시작한 줄 모르고,
// systemd 의 재시작 대기 시간(120초)도 기다리지 않는다.
func execSelf(exe string) error {
	if startDir != "" {
		if err := os.Chdir(startDir); err != nil {
			return err
		}
	}
	return syscall.Exec(exe, append([]string{exe}, os.Args[1:]...), startEnv)
}

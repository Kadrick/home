package main

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/Kadrick/home/backend/internal/update"
	"github.com/kardianos/service"
)

// confirmAfter 만큼 새 버전이 문제없이 돌면 업데이트가 잘 된 것으로 본다.
const confirmAfter = 10 * time.Second

// 다시 시작할 때 처음과 같은 조건을 주려고 시작할 때의 값을 둔다. home.env 값은 환경 변수로 올라가는데
// (prepareServiceEnv), 그대로 물려주면 다음에 home.env 를 고쳐도 예전 값이 이긴다.
var (
	startEnv    = os.Environ()
	startDir, _ = os.Getwd()
)

// selfUpdate 는 서비스가 자기 실행 파일을 바꾸고 다시 시작하는 일을 맡는다.
type selfUpdate struct {
	exe        string
	boot       *update.Boot
	log        *slog.Logger // 로그 파일을 열기 전에는 nil
	stop       func()       // 서버 전체를 멈춘다
	restarting atomic.Bool  // 멈춘 뒤 새 실행 파일로 다시 시작할지
	confirming atomic.Bool

	relaunchFn func() // 테스트용
}

func (u *selfUpdate) logger() *slog.Logger {
	if u.log != nil {
		return u.log
	}
	return slog.Default()
}

func (u *selfUpdate) begin() {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		u.logger().Error("cannot find own executable: updates are off", "err", err)
		return
	}
	u.beginAt(exe)
}

func (u *selfUpdate) beginAt(exe string) {
	u.exe = exe
	boot, giveUp, err := update.Begin(exe)
	if err != nil {
		u.logger().Error("read update state", "err", err)
	}
	u.boot = boot
	if giveUp {
		u.failed(errNotStarting)
	}
}

type constError string

func (e constError) Error() string { return string(e) }

const errNotStarting = constError("the new version stopped before it finished starting")

// failed 는 새 버전이 뜨지 못했을 때 이전 버전으로 되돌리고 다시 시작한다.
// 업데이트 직후가 아니면 아무것도 하지 않는다. DB 를 닫은 뒤에 불러야 한다.
func (u *selfUpdate) failed(cause error) {
	if !u.boot.Pending() {
		return
	}
	log := u.logger()
	log.Error("new version failed, restoring the previous version", "err", cause)
	if err := u.boot.Rollback(cause); err != nil {
		log.Error("could not restore the previous version", "err", err)
		return
	}
	u.relaunch()
}

// updateInfo 는 serve 에 넘기는, 업데이트에 필요한 것이다.
type updateInfo struct {
	exe     string
	boot    *update.Boot
	restart func() // nil 이면 웹에서 업데이트할 수 없다 (개발용)
}

func (u *selfUpdate) info() updateInfo {
	if u == nil || u.exe == "" {
		return updateInfo{}
	}
	i := updateInfo{exe: u.exe, boot: u.boot}
	if canRelaunch() {
		i.restart = func() {
			u.restarting.Store(true)
			u.stop()
		}
	}
	return i
}

// ready 는 서버가 포트를 모두 열었을 때 부른다. ctx 는 프로세스가 끝날 때까지 살아 있는 것이다.
func (u *selfUpdate) ready(ctx context.Context) {
	if u != nil && u.boot.Pending() && u.confirming.CompareAndSwap(false, true) {
		go u.confirm(ctx, confirmAfter)
	}
}

func (u *selfUpdate) confirm(ctx context.Context, wait time.Duration) {
	select {
	case <-ctx.Done():
		return // 그 전에 멈췄으면 다음 시작 때 다시 본다
	case <-time.After(wait):
	}
	if err := u.boot.Confirm(); err != nil {
		u.logger().Error("save update result", "err", err)
		return
	}
	u.logger().Info("update finished", "version", version)
}

// canRelaunch: Windows 는 서비스 관리자가 다시 켜 줘야 하므로 서비스로 실행 중일 때만 된다.
// 다른 OS 는 같은 프로세스가 새 실행 파일로 바뀌므로 언제나 된다.
func canRelaunch() bool { return runtime.GOOS != "windows" || !service.Interactive() }

// relaunch 는 u.exe 로 다시 시작한다. 돌아오지 않는다.
func (u *selfUpdate) relaunch() {
	if u.relaunchFn != nil {
		u.relaunchFn()
		return
	}
	if err := execSelf(u.exe); err != nil {
		u.logger().Error("restart", "err", err)
	}
	// 정상 종료가 아니어야 서비스 관리자가 다시 시작한다 (Windows 는 10초 뒤, serviceConfig).
	os.Exit(1)
}

func versionLine() string {
	b := update.CurrentBuild(version)
	if len(b.Commit) < 7 {
		return b.Version
	}
	return b.Version + " (" + b.Commit[:7] + ")"
}

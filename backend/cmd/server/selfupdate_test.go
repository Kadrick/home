package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pendingInstall 은 방금 실행 파일을 바꾼 상태의 폴더를 만든다.
func pendingInstall(t *testing.T, attempts int) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "home.exe")
	state, _ := json.Marshal(map[string]any{"status": "pending", "from": "build-1", "to": "build-2", "attempts": attempts})
	for path, content := range map[string]string{
		exe: "new",
		strings.TrimSuffix(exe, ".exe") + ".old.exe":     "old",
		strings.TrimSuffix(exe, ".exe") + ".update.json": string(state),
	} {
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return exe
}

func content(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSelfUpdateRestoresPreviousVersion(t *testing.T) {
	for name, attempts := range map[string]int{"start fails": 0, "crashed twice before": 2} {
		t.Run(name, func(t *testing.T) {
			exe := pendingInstall(t, attempts)
			relaunched := 0
			u := selfUpdate{relaunchFn: func() { relaunched++ }}
			u.beginAt(exe)
			if attempts == 0 {
				if relaunched != 0 {
					t.Fatal("gave up on the first start")
				}
				u.failed(errors.New("port in use"))
			}
			if relaunched != 1 || content(t, exe) != "old" {
				t.Errorf("relaunched %d, exe %q", relaunched, content(t, exe))
			}
			u.failed(errors.New("again")) // 되돌린 뒤에는 평소 실패처럼 다룬다
			if relaunched != 1 {
				t.Error("rolled back twice")
			}
		})
	}
}

func TestSelfUpdateConfirm(t *testing.T) {
	exe := pendingInstall(t, 0)
	u := selfUpdate{relaunchFn: func() { t.Error("relaunched") }}
	u.beginAt(exe)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	u.confirm(ctx, time.Minute)
	if !u.boot.Pending() {
		t.Error("confirmed although the server was stopped")
	}
	u.confirm(context.Background(), 0)
	if u.boot.Pending() {
		t.Error("not confirmed")
	}
	u.failed(errors.New("later problem"))
	if content(t, exe) != "new" {
		t.Error("rolled back after it was confirmed")
	}
}

func TestSelfUpdateWithoutUpdateDoesNothing(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "home")
	u := selfUpdate{relaunchFn: func() { t.Error("relaunched") }}
	u.beginAt(exe)
	u.failed(errors.New("boom"))
	var none *selfUpdate
	none.ready(context.Background())
	if none.info().restart != nil {
		t.Error("nil selfUpdate can restart")
	}
}

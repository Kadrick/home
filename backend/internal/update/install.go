package update

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// 실행 파일 옆에 두는 파일들. Windows 는 실행 중인 파일을 덮어쓸 수 없지만 이름은 바꿀 수 있어서,
// 지금 파일을 .old 로 옮기고 새 파일을 그 자리에 놓는다.
//
//	home.exe              지금 버전
//	home.update.exe       내려받은 새 버전 (바꾸기 전)
//	home.old.exe          이전 버전 (되돌릴 때 쓴다)
//	home.failed.exe       되돌린 뒤 남은, 뜨지 않은 버전
//	home.update.json      업데이트 진행·결과 (state)
func sibling(exe, tag string) string {
	ext := ""
	if strings.EqualFold(filepath.Ext(exe), ".exe") {
		ext = filepath.Ext(exe)
	}
	return strings.TrimSuffix(exe, ext) + "." + tag + ext
}

func statePath(exe string) string {
	return strings.TrimSuffix(sibling(exe, "update"), ".exe") + ".json"
}

// 업데이트 결과
const (
	ResultPending    = "pending"     // 실행 파일을 바꿨고, 새 버전이 잘 뜨는지 아직 모른다
	ResultOK         = "ok"          // 새 버전이 잘 떴다
	ResultRolledBack = "rolled_back" // 새 버전이 뜨지 않아 이전 버전으로 되돌렸다
)

// Result 는 마지막 업데이트의 결과다.
type Result struct {
	Status string    `json:"status"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	At     time.Time `json:"at"`
	Error  string    `json:"error,omitempty"`
}

type state struct {
	Result
	Attempts int    `json:"attempts"`           // 새 버전으로 시작해 본 횟수
	DB       string `json:"db,omitempty"`       // 서버 DB
	Snapshot string `json:"snapshot,omitempty"` // 바꾸기 전 DB 사본
}

func readState(exe string) (*state, error) {
	b, err := os.ReadFile(statePath(exe))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s state
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("read %s: %w", statePath(exe), err)
	}
	return &s, nil
}

func writeState(exe string, s state) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := statePath(exe) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return rename(tmp, statePath(exe))
}

// rename 은 백신 등이 파일을 잠깐 붙잡고 있을 때(Windows)를 위해 몇 번 더 해 본다.
func rename(from, to string) error {
	var err error
	for i := range 10 {
		if err = os.Rename(from, to); err == nil || errors.Is(err, fs.ErrNotExist) {
			return err
		}
		time.Sleep(time.Duration(i+1) * 50 * time.Millisecond)
	}
	return err
}

// swap 은 staged 를 exe 자리에 놓고, 지금 파일은 .old 로 남긴다.
// 상태를 먼저 적어 두므로 바꾼 직후 꺼져도 다음 시작 때 이어서 확인한다.
func swap(exe, staged string, s state) error {
	old := sibling(exe, "old")
	if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	prev, _ := readState(exe)
	if err := writeState(exe, s); err != nil {
		return err
	}
	undoState := func() {
		if prev != nil {
			_ = writeState(exe, *prev)
		} else {
			_ = os.Remove(statePath(exe))
		}
	}
	if err := rename(exe, old); err != nil {
		undoState()
		return err
	}
	if err := rename(staged, exe); err != nil {
		if back := rename(old, exe); back != nil {
			return errors.Join(err, back)
		}
		undoState()
		return err
	}
	return nil
}

// Boot 는 서버가 시작할 때 만드는, 방금 바뀐 실행 파일을 확인하는 장치다.
type Boot struct {
	exe string
	mu  sync.Mutex
	st  *state // nil 이면 확인할 것이 없다
}

// maxAttempts 번 시작해도 확인이 끝나지 않으면(시작하다 죽음, 멈춤) 되돌린다.
const maxAttempts = 2

// Begin 은 설정을 읽기 전, 시작하자마자 부른다. giveUp 이면 새 버전이 거듭 뜨지 못한 것이므로
// 부른 쪽이 Rollback 하고 다시 시작해야 한다.
func Begin(exe string) (b *Boot, giveUp bool, err error) {
	b = &Boot{exe: exe}
	s, err := readState(exe)
	if err != nil || s == nil || s.Status != ResultPending {
		return b, false, err
	}
	// 바꾸는 도중 꺼져서 실행 파일이 그대로인 경우: 되돌릴 것이 없다.
	if _, err := os.Stat(sibling(exe, "old")); err != nil {
		s.Status, s.Error = ResultRolledBack, "interrupted before the new version was installed"
		return b, false, writeState(exe, *s)
	}
	b.st = s
	if s.Attempts >= maxAttempts {
		return b, true, nil
	}
	s.Attempts++
	return b, false, writeState(exe, *s)
}

// Pending 은 새 버전을 확인하는 중인지 알려 준다.
func (b *Boot) Pending() bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.st != nil
}

// Confirm 은 새 버전이 잘 떴다고 적는다.
func (b *Boot) Confirm() error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.st == nil {
		return nil
	}
	s := *b.st
	s.Status, s.At = ResultOK, time.Now()
	if err := writeState(b.exe, s); err != nil {
		return err
	}
	b.st = nil
	return nil
}

// Rollback 은 이전 실행 파일을 제자리에 돌려놓는다. DB 를 닫은 뒤에 불러야 한다.
// 새 버전이 DB 구조를 바꿨으면 바꾸기 전 사본으로 되돌리고, 바뀐 DB 는 지우지 않고 옆에 남긴다.
func (b *Boot) Rollback(cause error) error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.st == nil {
		return nil
	}
	failed, old := sibling(b.exe, "failed"), sibling(b.exe, "old")
	if err := os.Remove(failed); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := rename(b.exe, failed); err != nil {
		return err
	}
	if err := rename(old, b.exe); err != nil {
		return errors.Join(err, rename(failed, b.exe))
	}
	s := *b.st
	b.st = nil
	s.Status, s.At = ResultRolledBack, time.Now()
	if cause != nil {
		s.Error = cause.Error()
	}
	if err := restoreDB(s.DB, s.Snapshot); err != nil {
		s.Error += "; restore database: " + err.Error()
	}
	return writeState(b.exe, s)
}

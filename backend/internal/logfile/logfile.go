// Package logfile 은 서비스 로그 파일을 날짜별로 나누고 오래된 것을 지운다.
//
// 지금 쓰는 파일은 언제나 server.log 다. 날이 바뀌거나 10MB 를 넘으면 server-2026-12-25.log
// (같은 날 여러 번이면 server-2026-12-25.2.log) 로 옮기고 새로 시작한다.
package logfile

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	// Name 은 지금 쓰는 로그 파일 이름이다.
	Name = "server.log"
	// legacyName 은 예전 버전이 넘겨 둔 파일이다.
	legacyName = Name + ".1"

	// maxFileBytes 를 넘으면 같은 날이라도 파일을 나눈다.
	maxFileBytes = 10 << 20
	// maxTotalBytes 는 보관 기간 안이라도 지난 로그를 모두 합쳐 넘지 않게 할 크기다
	// (오류가 끝없이 쌓여 디스크를 채우는 일을 막는다).
	maxTotalBytes = 200 << 20

	retryAfter = 10 * time.Minute
	tidyEvery  = time.Hour
)

var archiveName = regexp.MustCompile(`^server-(\d{4}-\d{2}-\d{2})(?:\.(\d+))?\.log$`)

// File 은 로그 파일이다. 여러 고루틴에서 함께 써도 된다.
type File struct {
	dir string
	now func() time.Time

	mu       sync.Mutex
	f        *os.File // nil 이면 다음에 쓸 때 다시 연다
	size     int64
	day      time.Time // f 에 쓰기 시작한 날
	keepDays int       // 0 이면 지우지 않는다
	retryAt  time.Time // 파일을 나누지 못했을 때 다시 해 볼 시각
	closed   bool
}

// Stats 는 로그가 차지하는 크기다.
type Stats struct {
	Files  int
	Bytes  int64
	Oldest time.Time // 가장 오래된 로그 파일의 날짜. 파일이 없으면 0
}

// Open 은 dir 에 로그 파일을 열고 keepDays 일이 지난 로그를 지운다. keepDays 가 0 이면 지우지 않는다.
func Open(dir string, keepDays int) (*File, error) { return open(dir, keepDays, time.Now) }

func open(dir string, keepDays int, now func() time.Time) (*File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	l := &File{dir: dir, now: now, keepDays: keepDays}
	if err := l.openCurrent(); err != nil {
		return nil, err
	}
	l.tidy(0)
	return l, nil
}

// Path 는 지금 쓰는 로그 파일 위치다.
func (l *File) Path() string { return filepath.Join(l.dir, Name) }

// Write 는 로그 한 줄을 쓴다.
func (l *File) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	if l.f == nil {
		if err := l.openCurrent(); err != nil {
			return 0, err
		}
	}
	if l.due(len(p)) {
		l.tidy(len(p))
		if l.f == nil {
			return 0, os.ErrClosed
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}

// Close 는 파일을 닫는다. 그 뒤에 쓰는 로그는 버려진다.
func (l *File) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return l.closeCurrent()
}

// SetKeepDays 는 보관 기간을 바꾸고 바로 적용한다.
func (l *File) SetKeepDays(days int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.keepDays == days {
		return
	}
	l.keepDays = days
	l.tidy(0)
}

// KeepDays 는 보관 기간(일)이다. 0 이면 지우지 않는다.
func (l *File) KeepDays() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.keepDays
}

// Run 은 ctx 가 끝날 때까지 가끔 정리한다. 쓰는 로그가 없어도 오래된 로그가 제때 지워지게 한다.
func (l *File) Run(ctx context.Context) {
	t := time.NewTicker(tidyEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.mu.Lock()
			if !l.closed {
				l.tidy(0)
			}
			l.mu.Unlock()
		}
	}
}

// Stats 는 지금 로그가 차지하는 크기를 잰다.
func (l *File) Stats() (Stats, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.stats()
}

func (l *File) stats() (Stats, error) {
	old, err := l.archives()
	if err != nil {
		return Stats{}, err
	}
	var st Stats
	for _, a := range old {
		st.Files++
		st.Bytes += a.size
		if st.Oldest.IsZero() || a.day.Before(st.Oldest) {
			st.Oldest = a.day
		}
	}
	if l.f != nil {
		st.Files++
		st.Bytes += l.size
		if st.Oldest.IsZero() {
			st.Oldest = l.day
		}
	}
	return st, nil
}

// Clear 는 지난 로그를 모두 지우고 지금 파일도 비운 뒤, 비운 바이트를 돌려준다.
// 오류가 있어도 지울 수 있는 것은 지운다.
func (l *File) Clear() (freed int64, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	old, err := l.archives()
	errs := []error{err}
	for _, a := range old {
		if err := os.Remove(filepath.Join(l.dir, a.name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
			continue
		}
		freed += a.size
	}
	// Windows 는 이어 쓰기로 연 파일을 비울 수 없어서 닫고 비운 다음 다시 연다.
	size := l.size
	errs = append(errs, l.closeCurrent())
	if err := os.Truncate(l.Path(), 0); err != nil && !errors.Is(err, fs.ErrNotExist) {
		errs = append(errs, err)
	} else {
		freed += size
	}
	errs = append(errs, l.openCurrent())
	return freed, errors.Join(errs...)
}

func (l *File) today() time.Time { return dayOf(l.now()) }

func dayOf(t time.Time) time.Time {
	t = t.Local()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
}

// openCurrent 는 server.log 를 이어 쓰기로 연다. 내용이 있으면 마지막으로 쓴 날의 파일로 본다.
func (l *File) openCurrent() error {
	f, err := os.OpenFile(l.Path(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	l.f, l.size, l.day = f, fi.Size(), l.today()
	if l.size > 0 {
		l.day = dayOf(fi.ModTime())
	}
	return nil
}

func (l *File) closeCurrent() error {
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// due 는 n 바이트를 쓰기 전에 파일을 나눠야 하는지다.
func (l *File) due(n int) bool {
	if l.now().Before(l.retryAt) {
		return false
	}
	return !l.day.Equal(l.today()) || (l.size > 0 && l.size+int64(n) > maxFileBytes)
}

// tidy 는 n 바이트를 쓰기 전에 필요하면 파일을 나누고 오래된 로그를 지운다. 로그를 쓰는 중에 부르므로 실패를 로그로 남기지 않고
// 다음에 다시 한다.
func (l *File) tidy(n int) {
	if l.f != nil && l.due(n) {
		l.rotate()
	}
	l.removeOld()
}

func (l *File) rotate() {
	if l.size == 0 {
		l.day = l.today()
		return
	}
	old, err := l.archives()
	if err != nil {
		l.retryAt = l.now().Add(retryAfter)
		return
	}
	day := l.day.Format(time.DateOnly)
	n := 1
	for _, a := range old {
		if a.name != legacyName && a.day.Equal(l.day) {
			n = max(n, a.n+1)
		}
	}
	name := "server-" + day + ".log"
	if n > 1 {
		name = fmt.Sprintf("server-%s.%d.log", day, n)
	}
	l.closeCurrent()
	if err := os.Rename(l.Path(), filepath.Join(l.dir, name)); err != nil {
		// Windows 에서 다른 프로그램이 로그를 열어 두면 이름을 못 바꾼다. 같은 파일에 이어 쓰다가 다시 해 본다.
		l.retryAt = l.now().Add(retryAfter)
	}
	_ = l.openCurrent() // 실패하면 f 가 nil 로 남아 다음에 쓸 때 다시 연다
}

func (l *File) removeOld() {
	if l.keepDays <= 0 {
		return
	}
	old, err := l.archives()
	if err != nil {
		return
	}
	cutoff := l.today().AddDate(0, 0, -l.keepDays)
	var total int64
	for _, a := range slices.Backward(old) { // 새것부터
		total += a.size
		if a.day.Before(cutoff) || total > maxTotalBytes {
			_ = os.Remove(filepath.Join(l.dir, a.name))
		}
	}
}

type archive struct {
	name string
	day  time.Time
	n    int
	size int64
}

// archives 는 지난 로그를 오래된 순서로 돌려준다. 이 패키지가 만들지 않은 파일은 넣지 않는다.
func (l *File) archives() ([]archive, error) {
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return nil, err
	}
	var out []archive
	for _, e := range entries {
		m := archiveName.FindStringSubmatch(e.Name())
		if (m == nil && e.Name() != legacyName) || !e.Type().IsRegular() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue // 그 사이 지워졌다
		}
		a := archive{name: e.Name(), size: fi.Size(), n: 1}
		if m == nil {
			a.day, a.n = dayOf(fi.ModTime()), 0
		} else {
			if a.day, err = time.ParseInLocation(time.DateOnly, m[1], time.Local); err != nil {
				continue
			}
			if m[2] != "" {
				if a.n, err = strconv.Atoi(m[2]); err != nil {
					continue
				}
			}
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b archive) int { return cmp.Or(a.day.Compare(b.day), cmp.Compare(a.n, b.n)) })
	return out, nil
}

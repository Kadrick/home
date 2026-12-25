package logfile

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func at(day string) *clock {
	t, err := time.ParseInLocation(time.DateOnly, day, time.Local)
	if err != nil {
		panic(err)
	}
	return &clock{t.Add(12 * time.Hour)}
}

func openAt(t *testing.T, dir string, keep int, c *clock) *File {
	t.Helper()
	l, err := open(dir, keep, c.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func put(t *testing.T, dir, name, content string, mod time.Time) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, l *File, s string) {
	t.Helper()
	if _, err := l.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
}

func wantFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range entries {
		got = append(got, e.Name())
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("files = %v, want %v", got, want)
	}
}

func read(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSplitsByDayAndRemovesOld(t *testing.T) {
	dir, c := t.TempDir(), at("2026-12-01")
	l := openAt(t, dir, 7, c)
	for i := range 10 { // 12-01 ~ 12-10
		if i > 0 {
			c.t = c.t.AddDate(0, 0, 1)
		}
		write(t, l, c.t.Format(time.DateOnly)+"\n")
	}
	wantFiles(t, dir, Name, "server-2026-12-03.log", "server-2026-12-04.log", "server-2026-12-05.log",
		"server-2026-12-06.log", "server-2026-12-07.log", "server-2026-12-08.log", "server-2026-12-09.log")
	if got := read(t, dir, "server-2026-12-05.log"); got != "2026-12-05\n" {
		t.Errorf("12-05 = %q", got)
	}
	if got := read(t, dir, Name); got != "2026-12-10\n" {
		t.Errorf("current = %q", got)
	}
}

func TestSplitsBigFileOnSameDay(t *testing.T) {
	dir, c := t.TempDir(), at("2026-12-01")
	l := openAt(t, dir, 7, c)
	big := strings.Repeat("x", maxFileBytes)
	write(t, l, big)
	write(t, l, big)
	write(t, l, "last")
	wantFiles(t, dir, Name, "server-2026-12-01.log", "server-2026-12-01.2.log")
	if got := read(t, dir, Name); got != "last" {
		t.Errorf("current = %q", got)
	}
}

// 예전 버전에서 올라오면 몇 달치가 한 파일에 있을 수 있다.
func TestOpenTakesOverOldFiles(t *testing.T) {
	dir, c := t.TempDir(), at("2026-12-25")
	put(t, dir, Name, "yesterday", c.t.AddDate(0, 0, -1))
	put(t, dir, legacyName, "old", c.t.AddDate(0, 0, -40))
	put(t, dir, "server-2026-11-01.log", "old", c.t)
	put(t, dir, "notes.log", "mine", c.t.AddDate(-1, 0, 0))
	openAt(t, dir, 30, c)
	wantFiles(t, dir, Name, "server-2026-12-24.log", "notes.log")
}

func TestKeepsSameDayFileOnReopen(t *testing.T) {
	dir, c := t.TempDir(), at("2026-12-25")
	put(t, dir, Name, "a", c.t.Add(-time.Hour))
	write(t, openAt(t, dir, 30, c), "b")
	wantFiles(t, dir, Name)
	if got := read(t, dir, Name); got != "ab" {
		t.Errorf("current = %q", got)
	}
}

func TestZeroKeepsEverythingUntilChanged(t *testing.T) {
	dir, c := t.TempDir(), at("2026-12-25")
	put(t, dir, "server-2020-01-01.log", "old", c.t)
	l := openAt(t, dir, 0, c)
	wantFiles(t, dir, Name, "server-2020-01-01.log")
	l.SetKeepDays(7)
	wantFiles(t, dir, Name)
	if l.KeepDays() != 7 {
		t.Errorf("KeepDays = %d", l.KeepDays())
	}
}

func TestTotalSizeLimitRemovesOldestFirst(t *testing.T) {
	dir, c := t.TempDir(), at("2026-12-25")
	for _, d := range []string{"22", "23", "24"} {
		name := "server-2026-12-" + d + ".log"
		put(t, dir, name, "", c.t)
		if err := os.Truncate(filepath.Join(dir, name), maxTotalBytes/2); err != nil {
			t.Fatal(err)
		}
	}
	openAt(t, dir, 30, c)
	wantFiles(t, dir, Name, "server-2026-12-23.log", "server-2026-12-24.log")
}

func TestStatsAndClear(t *testing.T) {
	dir, c := t.TempDir(), at("2026-12-25")
	put(t, dir, "server-2026-12-20.log", "12345", c.t)
	put(t, dir, legacyName, "123", c.t.AddDate(0, 0, -2))
	put(t, dir, "notes.log", "mine", c.t)
	l := openAt(t, dir, 30, c)
	write(t, l, "12")

	st, err := l.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if st.Files != 3 || st.Bytes != 10 || st.Oldest.Format(time.DateOnly) != "2026-12-20" {
		t.Errorf("stats = %+v", st)
	}
	freed, err := l.Clear()
	if err != nil || freed != 10 {
		t.Errorf("Clear = %d, %v", freed, err)
	}
	wantFiles(t, dir, Name, "notes.log")
	write(t, l, "after")
	if got := read(t, dir, Name); got != "after" {
		t.Errorf("비운 뒤에도 이어서 써야 합니다: %q", got)
	}
}

// 이름을 바꿀 수 없어도(Windows 에서 다른 프로그램이 열어 둔 경우) 로그는 계속 남아야 한다.
func TestKeepsWritingWhenRenameFails(t *testing.T) {
	dir, c := t.TempDir(), at("2026-12-01")
	l := openAt(t, dir, 7, c)
	write(t, l, "a")
	// 옮길 이름에 폴더가 있으면 어느 OS 에서든 실패한다.
	blocker := filepath.Join(dir, "server-2026-12-01.log")
	if err := os.MkdirAll(filepath.Join(blocker, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.AddDate(0, 0, 1)
	write(t, l, "b")
	if got := read(t, dir, Name); got != "ab" {
		t.Errorf("current = %q", got)
	}
	if err := os.RemoveAll(blocker); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(retryAfter)
	l.day = l.day.AddDate(0, 0, -1) // 방금 쓴 파일의 수정 시각은 실제 오늘이라 흉내 낸 날짜로 맞춘다
	write(t, l, "c")
	if got := read(t, dir, Name); got != "c" {
		t.Errorf("다시 시도해서 나눠야 합니다: %q", got)
	}
}

func TestWriteAfterClose(t *testing.T) {
	l := openAt(t, t.TempDir(), 7, at("2026-12-01"))
	l.Close()
	if n, err := l.Write(bytes.Repeat([]byte("x"), 3)); err == nil || n != 0 {
		t.Errorf("Write = %d, %v", n, err)
	}
	if _, err := l.Clear(); err == nil {
		t.Error("닫은 뒤에는 비울 수 없어야 합니다")
	}
}

package update

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/db"
)

// 이 테스트 실행 파일 자신이 "내려받은 새 버전" 역할을 한다: FAKE_VERSION 이 있으면 버전만 찍고 끝난다.
func TestMain(m *testing.M) {
	if v := os.Getenv("FAKE_VERSION"); v != "" && len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println(v, "(test)")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const (
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	shaC = "cccccccccccccccccccccccccccccccccccccccc"
)

var t0 = time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestNewer(t *testing.T) {
	m := Manifest{Version: "build-12", Commit: shaB, Time: t0}
	for name, tc := range map[string]struct {
		cur  Build
		want bool
	}{
		"older release":           {Build{Version: "build-9", Commit: shaA}, true},
		"same release":            {Build{Version: "build-12", Commit: shaB}, false},
		"newer release":           {Build{Version: "build-13", Commit: shaC}, false},
		"local build, same":       {Build{Version: "dev", Commit: shaB, Time: t0}, false},
		"local build, older":      {Build{Version: "dev", Commit: shaA, Time: t0.Add(-time.Hour)}, true},
		"local build, newer":      {Build{Version: "dev", Commit: shaC, Time: t0.Add(time.Hour)}, false},
		"local build, no details": {Build{Version: "dev"}, true},
	} {
		if got := newer(tc.cur, m); got != tc.want {
			t.Errorf("%s: newer = %v, want %v", name, got, tc.want)
		}
	}
}

func TestChangesSince(t *testing.T) {
	all := []Change{{shaC, "third", t0.Add(2 * time.Hour)}, {shaB, "second", t0.Add(time.Hour)}, {shaA, "first", t0}}
	if got := changesSince(Build{Commit: shaA, Time: t0}, all); len(got) != 2 || got[0].Title != "third" {
		t.Errorf("by commit: %v", got)
	}
	if got := changesSince(Build{Commit: "local", Time: t0.Add(90 * time.Minute)}, all); len(got) != 1 {
		t.Errorf("by time: %v", got)
	}
	if got := changesSince(Build{}, all); len(got) != 3 {
		t.Errorf("unknown build: %v", got)
	}
}

func TestManifestValidate(t *testing.T) {
	ok := func() Manifest {
		return Manifest{Version: "build-1", Commit: shaA, Assets: map[string]Asset{
			"linux/amd64": {Name: "home-linux-amd64", Size: 1, SHA256: strings.Repeat("0", 64)},
		}}
	}
	if err := ok().Validate(); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*Manifest){
		"version path": func(m *Manifest) { m.Version = "../build-1" },
		"commit":       func(m *Manifest) { m.Commit = "main" },
		"no assets":    func(m *Manifest) { m.Assets = nil },
		"name path":    func(m *Manifest) { m.Assets["linux/amd64"] = Asset{"../x", 1, strings.Repeat("0", 64)} },
		"no checksum":  func(m *Manifest) { m.Assets["linux/amd64"] = Asset{"x", 1, ""} },
		"huge":         func(m *Manifest) { m.Assets["linux/amd64"] = Asset{"x", maxAssetBytes + 1, strings.Repeat("0", 64)} },
	} {
		m := ok()
		edit(&m)
		if m.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

type fixture struct {
	u         *Updater
	exe       string
	dbPath    string
	restarted chan struct{}
	manifest  Manifest
	body      []byte
}

// newFixture 는 가짜 릴리스 서버와, "old" 라는 내용의 설치된 실행 파일을 준비한다.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	name := "home"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	dir := t.TempDir()
	f := &fixture{exe: filepath.Join(dir, name), dbPath: filepath.Join(dir, "data", "media.db"), restarted: make(chan struct{}, 1), body: body}
	write(t, f.exe, "old")
	if err := os.MkdirAll(filepath.Dir(f.dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	conn, err := db.Open(context.Background(), f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })

	sum := sha256.Sum256(body)
	f.manifest = Manifest{
		Version: "build-12", Commit: shaB, Time: t0,
		Changes: []Change{{shaB, "new thing", t0}, {shaA, "old thing", t0.Add(-time.Hour)}},
		Assets: map[string]Asset{runtime.GOOS + "/" + runtime.GOARCH: {
			Name: "home-test", Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]),
		}},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/latest/download/update.json", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(f.manifest)
	})
	mux.HandleFunc("/download/build-12/home-test", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write(f.body) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	f.u = New(Options{
		Current: Build{Version: "build-9", Commit: shaA, Time: t0.Add(-time.Hour)},
		Exe:     f.exe, DB: conn, DBPath: f.dbPath,
		Restart: func() { f.restarted <- struct{}{} },
		base:    srv.URL,
	})
	return f
}

func (f *fixture) apply(t *testing.T) Status {
	t.Helper()
	if err := f.u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := f.u.Apply(); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(30 * time.Second)
	for {
		select {
		case <-f.restarted:
			return f.u.Status()
		case <-deadline:
			t.Fatal("update did not finish")
		case <-time.After(10 * time.Millisecond):
			if s := f.u.Status(); s.Phase == PhaseIdle {
				return s
			}
		}
	}
}

func TestApplyInstallsAndRestarts(t *testing.T) {
	t.Setenv("FAKE_VERSION", "build-12")
	f := newFixture(t)
	s := f.apply(t)
	if s.Phase != PhaseRestarting || s.Error != "" || s.Downloaded != s.Total || s.Total == 0 {
		t.Fatalf("status = %+v", s)
	}
	if !s.Available || len(s.Latest.Changes) != 1 || s.Latest.Changes[0].Title != "new thing" {
		t.Errorf("latest = %+v", s.Latest)
	}
	if read(t, f.exe) != string(f.body) || read(t, sibling(f.exe, "old")) != "old" {
		t.Error("executable was not swapped")
	}
	if _, err := os.Stat(f.dbPath + ".before-update"); err != nil {
		t.Errorf("database copy: %v", err)
	}
	if err := f.u.Apply(); !errors.Is(err, ErrBusy) {
		t.Errorf("second apply = %v, want ErrBusy", err)
	}

	// 다시 시작한 새 버전: 확인이 끝나기 전에는 verifying, 끝나면 ok
	boot, giveUp, err := Begin(f.exe)
	if err != nil || giveUp || !boot.Pending() {
		t.Fatalf("begin = %v %v", giveUp, err)
	}
	next := New(Options{Exe: f.exe, Boot: boot, Restart: func() {}})
	if p := next.Status().Phase; p != PhaseVerifying {
		t.Errorf("phase = %s, want verifying", p)
	}
	if err := next.Apply(); !errors.Is(err, ErrBusy) {
		t.Errorf("apply while verifying = %v", err)
	}
	if err := boot.Confirm(); err != nil {
		t.Fatal(err)
	}
	if s := next.Status(); s.Phase != PhaseIdle || s.Last.Status != ResultOK || s.Last.From != "build-9" || s.Last.To != "build-12" {
		t.Errorf("after confirm = %+v", s)
	}
}

func TestApplyKeepsCurrentVersionOnFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		fakeVersion string
		edit        func(f *fixture)
		want        string
	}{
		"corrupted":     {"build-12", func(f *fixture) { f.body = append([]byte{'x'}, f.body[1:]...) }, "checksum"},
		"truncated":     {"build-12", func(f *fixture) { f.body = f.body[:100] }, "bytes"},
		"wrong version": {"build-11", func(f *fixture) {}, "not build-12"},
		"no such file": {"build-12", func(f *fixture) {
			f.manifest.Assets = map[string]Asset{"plan9/mips": {"x", 1, strings.Repeat("0", 64)}}
		}, "no file for"},
		"cannot copy db": {"build-12", func(f *fixture) { f.u.opt.DB.Close() }, "database"},
		"file server 404": {"build-12", func(f *fixture) {
			a := f.manifest.Assets
			for k, v := range a {
				v.Name = "gone"
				a[k] = v
			}
		}, "404"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("FAKE_VERSION", tc.fakeVersion)
			f := newFixture(t)
			tc.edit(f)
			s := f.apply(t)
			if s.Phase != PhaseIdle || !strings.Contains(s.Error, tc.want) {
				t.Errorf("phase %s, error %q, want %q", s.Phase, s.Error, tc.want)
			}
			if read(t, f.exe) != "old" {
				t.Error("executable changed")
			}
			for _, p := range []string{sibling(f.exe, "update"), statePath(f.exe)} {
				if _, err := os.Stat(p); err == nil {
					t.Errorf("%s left behind", filepath.Base(p))
				}
			}
		})
	}
}

func TestApplyRefused(t *testing.T) {
	f := newFixture(t)
	if err := f.u.Apply(); !errors.Is(err, ErrUpToDate) {
		t.Errorf("before check = %v", err)
	}
	f.u.opt.Current.Version = "build-12"
	if err := f.u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := f.u.Apply(); !errors.Is(err, ErrUpToDate) {
		t.Errorf("same version = %v", err)
	}
	f.u.opt.Restart = nil
	if err := f.u.Apply(); !errors.Is(err, ErrUnsupported) {
		t.Errorf("no restart = %v", err)
	}
}

func TestCheckFailureKeepsLastKnownVersion(t *testing.T) {
	f := newFixture(t)
	if err := f.u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.manifest.Version = "bad"
	if err := f.u.Check(context.Background()); err == nil {
		t.Fatal("bad manifest accepted")
	}
	if s := f.u.Status(); !s.CheckFailed || !s.Available {
		t.Errorf("status = %+v", s)
	}
}

func TestRedirectMustStayHTTPS(t *testing.T) {
	a, _ := http.NewRequest("GET", "https://github.com/x", nil)
	b, _ := http.NewRequest("GET", "http://example.com/x", nil)
	if checkRedirect(b, []*http.Request{a}) == nil {
		t.Error("downgrade to http allowed")
	}
}

func pendingExe(t *testing.T) (exe, dbPath, snap string) {
	t.Helper()
	dir := t.TempDir()
	exe = filepath.Join(dir, "home.exe")
	dbPath, snap = filepath.Join(dir, "media.db"), filepath.Join(dir, "before.db")
	write(t, exe, "old")
	write(t, sibling(exe, "update"), "new")
	conn, err := db.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := snapshotDB(context.Background(), conn, snap); err != nil {
		t.Fatal(err)
	}
	if err := swap(exe, sibling(exe, "update"), state{Result: Result{Status: ResultPending, From: "build-1", To: "build-2"}, DB: dbPath, Snapshot: snap}); err != nil {
		t.Fatal(err)
	}
	return exe, dbPath, snap
}

func TestRollbackAfterRepeatedFailedStarts(t *testing.T) {
	exe, _, _ := pendingExe(t)
	for i := range maxAttempts {
		if _, giveUp, err := Begin(exe); giveUp || err != nil {
			t.Fatalf("start %d: giveUp %v, err %v", i+1, giveUp, err)
		}
	}
	b, giveUp, err := Begin(exe)
	if !giveUp || err != nil {
		t.Fatalf("giveUp %v, err %v", giveUp, err)
	}
	if err := b.Rollback(errors.New("boom")); err != nil {
		t.Fatal(err)
	}
	if read(t, exe) != "old" || read(t, sibling(exe, "failed")) != "new" {
		t.Error("previous version not restored")
	}
	s, _ := readState(exe)
	if s.Status != ResultRolledBack || s.Error != "boom" {
		t.Errorf("state = %+v", s)
	}
	// 되돌린 이전 버전은 평소처럼 시작한다.
	if b, giveUp, err := Begin(exe); b.Pending() || giveUp || err != nil {
		t.Error("old version treated as pending")
	}
}

func TestRollbackRestoresDatabaseOnlyWhenSchemaChanged(t *testing.T) {
	for _, migrated := range []bool{false, true} {
		t.Run(fmt.Sprint("migrated=", migrated), func(t *testing.T) {
			exe, dbPath, _ := pendingExe(t)
			b, _, err := Begin(exe)
			if err != nil {
				t.Fatal(err)
			}
			conn, err := sql.Open("sqlite", dbPath)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := conn.Exec("CREATE TABLE from_new_version (id INTEGER)"); err != nil {
				t.Fatal(err)
			}
			if migrated {
				if _, err := conn.Exec("INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, 1)"); err != nil {
					t.Fatal(err)
				}
			}
			conn.Close()
			if err := b.Rollback(nil); err != nil {
				t.Fatal(err)
			}
			if s, _ := readState(exe); s.Error != "" {
				t.Fatalf("rollback error: %s", s.Error)
			}
			// 되돌린 DB 는 이전 버전으로 열린다.
			conn, err = db.Open(context.Background(), dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			var n int
			if err := conn.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name = 'from_new_version'").Scan(&n); err != nil {
				t.Fatal(err)
			}
			if (n == 0) != migrated {
				t.Errorf("table count = %d", n)
			}
			_, err = os.Stat(dbPath + ".failed-update")
			if (err == nil) != migrated {
				t.Errorf("kept copy: %v", err)
			}
		})
	}
}

func TestBeginWhenSwapWasInterrupted(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "home")
	write(t, exe, "old")
	if err := writeState(exe, state{Result: Result{Status: ResultPending}}); err != nil {
		t.Fatal(err)
	}
	b, giveUp, err := Begin(exe)
	if err != nil || giveUp || b.Pending() {
		t.Errorf("pending %v giveUp %v err %v", b.Pending(), giveUp, err)
	}
}

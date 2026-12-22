package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/db"
	"github.com/Kadrick/home/backend/internal/storage"
)

const testToken = "0123456789abcdef-test"

// memSource 는 메모리에 있는 원본 목록이다.
type memSource struct {
	mu    sync.Mutex
	files map[string][]byte
	opens int
}

func (m *memSource) add(key, content string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.files == nil {
		m.files = map[string][]byte{}
	}
	m.files[key] = []byte(content)
}

func (m *memSource) Each(ctx context.Context, fn func(File) error) error {
	m.mu.Lock()
	keys := make([]string, 0, len(m.files))
	for k := range m.files {
		keys = append(keys, k)
	}
	m.mu.Unlock()
	sort.Strings(keys)
	for _, k := range keys {
		m.mu.Lock()
		b := m.files[k]
		m.mu.Unlock()
		sum := sha256.Sum256(b)
		if err := fn(File{Key: k, Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:])}); err != nil {
			return err
		}
	}
	return nil
}

func (m *memSource) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.opens++
	b, ok := m.files[key]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

type env struct {
	t       *testing.T
	dataDir string
	recvDir string
	src     *memSource
	srv     *httptest.Server
	conn    *sql.DB
	runner  *Runner
	clock   time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, dataDir: t.TempDir(), recvDir: t.TempDir(), src: &memSource{}}
	rc, err := NewReceiver(e.recvDir, testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	e.srv = httptest.NewServer(rc)
	t.Cleanup(e.srv.Close)
	e.conn, err = db.Open(context.Background(), filepath.Join(e.dataDir, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.conn.Close() })
	if _, err := e.conn.Exec("CREATE TABLE backup_probe (v TEXT); INSERT INTO backup_probe VALUES ('hello')"); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(e.dataDir, "autoadjust"), 0o755)
	os.WriteFile(filepath.Join(e.dataDir, "autoadjust", "model.json"), []byte(`{"w":[1,2]}`), 0o644)
	e.clock = time.Date(2026, 12, 21, 3, 0, 0, 0, time.Local)
	e.runner = &Runner{
		DB: e.conn, DataDir: e.dataDir, Source: e.src,
		Target: NewHTTPTarget(e.srv.URL, testToken, nil), Keep: 2,
		Now: func() time.Time { e.clock = e.clock.Add(time.Second); return e.clock },
	}
	return e
}

func (e *env) recvFile(key string) []byte {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.recvDir, filepath.FromSlash(key)))
	if err != nil {
		e.t.Fatalf("backup file %s: %v", key, err)
	}
	return b
}

func (e *env) snapshots() []string {
	ents, _ := os.ReadDir(filepath.Join(e.recvDir, "snapshots"))
	var out []string
	for _, d := range ents {
		out = append(out, d.Name())
	}
	return out
}

func TestRunCopiesDBDataAndOriginals(t *testing.T) {
	e := newEnv(t)
	e.src.add("originals/2026/12/a.jpg", "photo-a")
	e.src.add("originals/2026/12/b.mp4", "video-b-bytes")

	res, err := e.runner.Run(context.Background(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 2 || res.Skipped != 0 || res.Failed != 0 {
		t.Fatalf("result = %+v", res)
	}
	if got := string(e.recvFile("originals/2026/12/a.jpg")); got != "photo-a" {
		t.Errorf("original = %q", got)
	}
	snap := "snapshots/" + res.Snapshot + "/"
	if got := string(e.recvFile(snap + "data/autoadjust/model.json")); got != `{"w":[1,2]}` {
		t.Errorf("data file = %q", got)
	}
	if !strings.Contains(string(e.recvFile(snap+"manifest.json")), res.Snapshot) {
		t.Error("manifest missing snapshot name")
	}
	// DB 사본은 열 수 있고 내용이 있어야 한다.
	copyDB, err := sql.Open("sqlite", filepath.Join(e.recvDir, "snapshots", res.Snapshot, "media.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer copyDB.Close()
	var v string
	if err := copyDB.QueryRow("SELECT v FROM backup_probe").Scan(&v); err != nil || v != "hello" {
		t.Fatalf("snapshot db: %q %v", v, err)
	}
	// 백업 상태 폴더 자체는 백업하지 않는다.
	if _, err := os.Stat(filepath.Join(e.recvDir, "snapshots", res.Snapshot, "data", "backup")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("DATA_DIR/backup must not be backed up")
	}
}

func TestRunSkipsAlreadySentAndSendsNew(t *testing.T) {
	e := newEnv(t)
	e.src.add("originals/a.jpg", "a")
	if _, err := e.runner.Run(context.Background(), Options{}); err != nil {
		t.Fatal(err)
	}
	e.src.add("originals/b.jpg", "bb")
	opens := e.src.opens
	res, err := e.runner.Run(context.Background(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 1 || res.Skipped != 1 {
		t.Fatalf("second run = %+v", res)
	}
	if e.src.opens-opens != 1 {
		t.Errorf("opened %d originals, want only the new one", e.src.opens-opens)
	}
}

func TestFullRunResendsFilesMissingOnTarget(t *testing.T) {
	e := newEnv(t)
	e.src.add("originals/a.jpg", "a")
	if _, err := e.runner.Run(context.Background(), Options{}); err != nil {
		t.Fatal(err)
	}
	// 백업 PC 에서 파일이 사라졌다: 보통 실행은 기록을 믿고, --full 은 확인해서 다시 보낸다.
	os.Remove(filepath.Join(e.recvDir, "originals", "a.jpg"))
	res, _ := e.runner.Run(context.Background(), Options{})
	if res.Copied != 0 {
		t.Fatalf("normal run copied %d", res.Copied)
	}
	res, err := e.runner.Run(context.Background(), Options{Full: true})
	if err != nil || res.Copied != 1 {
		t.Fatalf("full run = %+v, %v", res, err)
	}
	e.recvFile("originals/a.jpg")
}

func TestPruneKeepsLastSnapshots(t *testing.T) {
	e := newEnv(t)
	e.src.add("originals/a.jpg", "a")
	var last Result
	for range 4 {
		res, err := e.runner.Run(context.Background(), Options{})
		if err != nil {
			t.Fatal(err)
		}
		last = res
	}
	snaps := e.snapshots()
	if len(snaps) != 2 || snaps[1] != last.Snapshot {
		t.Fatalf("snapshots = %v, want 2 ending with %s", snaps, last.Snapshot)
	}
	// 원본은 정리하지 않는다.
	e.recvFile("originals/a.jpg")
	st, _ := e.runner.LoadState()
	if len(st.Snapshots) != 2 || st.LastSuccess == nil || st.LastError != "" {
		t.Fatalf("state = %+v", st)
	}
}

func TestMissingSourceFileIsCountedNotFatal(t *testing.T) {
	e := newEnv(t)
	e.runner.Source = &brokenSource{memSource: e.src, missing: "originals/gone.jpg"}
	e.src.add("originals/gone.jpg", "x")
	e.src.add("originals/ok.jpg", "y")
	res, err := e.runner.Run(context.Background(), Options{})
	if err != nil || res.Missing != 1 || res.Copied != 1 {
		t.Fatalf("res = %+v, %v", res, err)
	}
}

type brokenSource struct {
	*memSource
	missing string
}

func (b *brokenSource) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if key == b.missing {
		return nil, fs.ErrNotExist
	}
	return b.memSource.Open(ctx, key)
}

func TestTargetDownRecordsError(t *testing.T) {
	e := newEnv(t)
	e.src.add("originals/a.jpg", "a")
	e.srv.Close() // 백업 PC 가 꺼졌다
	_, err := e.runner.Run(context.Background(), Options{})
	if err == nil || !errors.Is(err, storage.ErrUnavailable) {
		t.Fatalf("err = %v, want unavailable", err)
	}
	st, _ := e.runner.LoadState()
	if st.LastError == "" || st.LastSuccess != nil {
		t.Fatalf("state = %+v", st)
	}
}

func TestWrongTokenIsRejected(t *testing.T) {
	e := newEnv(t)
	e.runner.Target = NewHTTPTarget(e.srv.URL, "wrong-token-wrong-token", nil)
	_, err := e.runner.Run(context.Background(), Options{})
	if err == nil || !strings.Contains(err.Error(), "BACKUP_TOKEN") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunIsExclusive(t *testing.T) {
	e := newEnv(t)
	// 다른 프로세스가 잡은 잠금 (방금 만든 것)
	os.MkdirAll(filepath.Join(e.dataDir, "backup"), 0o755)
	os.WriteFile(filepath.Join(e.dataDir, "backup", "run.lock"), []byte("pid 1"), 0o644)
	if _, err := e.runner.Run(context.Background(), Options{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
	// 오래된 잠금은 무시한다.
	old := time.Now().Add(-13 * time.Hour)
	os.Chtimes(filepath.Join(e.dataDir, "backup", "run.lock"), old, old)
	if _, err := e.runner.Run(context.Background(), Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestReceiver(t *testing.T) {
	dir := t.TempDir()
	rc, err := NewReceiver(dir, testToken, nil)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(rc)
	defer srv.Close()
	req := func(method, path, body string, hdr map[string]string) *http.Response {
		r, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if body == "" {
			r.Body = nil
		}
		r.Header.Set("Authorization", "Bearer "+testToken)
		for k, v := range hdr {
			r.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}

	// 토큰 없이는 아무것도 안 된다.
	resp, _ := http.Get(srv.URL + "/v1/ping")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("no token: %d", resp.StatusCode)
	}
	if r := req("GET", "/v1/ping", "", nil); r.StatusCode != 200 {
		t.Errorf("ping: %d", r.StatusCode)
	}
	sum := sha256.Sum256([]byte("data"))
	if r := req("PUT", "/v1/files/a/b.txt", "data", map[string]string{HeaderSHA256: hex.EncodeToString(sum[:])}); r.StatusCode != 201 {
		t.Errorf("put: %d", r.StatusCode)
	}
	if r := req("PUT", "/v1/files/a/c.txt", "data", map[string]string{HeaderSHA256: strings.Repeat("0", 64)}); r.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("bad hash: %d", r.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dir, "a", "c.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Error("file with bad hash must not be kept")
	}
	if r := req("HEAD", "/v1/files/a/b.txt", "", nil); r.StatusCode != 200 || r.ContentLength != 4 {
		t.Errorf("head: %d %d", r.StatusCode, r.ContentLength)
	}
	for _, bad := range []string{"/v1/files/../x", "/v1/files/a/../../x", "/v1/files/.tmp/x", "/v1/files/a%5Cb"} {
		if r := req("PUT", bad, "x", nil); r.StatusCode != http.StatusBadRequest && r.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", bad, r.StatusCode)
		}
	}
	if r := req("DELETE", "/v1/files/a/b.txt", "", nil); r.StatusCode != 204 {
		t.Errorf("delete: %d", r.StatusCode)
	}
	if r := req("HEAD", "/v1/files/a/b.txt", "", nil); r.StatusCode != 404 {
		t.Errorf("head after delete: %d", r.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "x")); err == nil {
		t.Error("path traversal wrote outside the backup folder")
	}
}

func TestReceiverNeedsDirAndToken(t *testing.T) {
	if _, err := NewReceiver("", testToken, nil); err == nil {
		t.Error("empty dir accepted")
	}
	if _, err := NewReceiver(t.TempDir(), "short", nil); err == nil {
		t.Error("short token accepted")
	}
}

func TestLocalTarget(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	cfg, err := ConfigFromEnv(mapEnv(map[string]string{"BACKUP_TARGET": "local", "BACKUP_DIR": dir}))
	if err != nil {
		t.Fatal(err)
	}
	e.runner.Target, _ = cfg.BuildTarget()
	e.src.add("originals/a.jpg", "a")
	if _, err := e.runner.Run(context.Background(), Options{Full: true}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "originals", "a.jpg")); string(b) != "a" {
		t.Errorf("local backup = %q", b)
	}
}

func mapEnv(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestConfigFromEnv(t *testing.T) {
	c, err := ConfigFromEnv(mapEnv(nil))
	if err != nil || c.Enabled() {
		t.Fatalf("empty = %+v %v", c, err)
	}
	c, err = ConfigFromEnv(mapEnv(map[string]string{"BACKUP_URL": "http://192.168.0.20:8091/", "BACKUP_TOKEN": testToken, "BACKUP_AT": "4:30", "BACKUP_KEEP": "7"}))
	if err != nil || c.Target != "home" || c.URL != "http://192.168.0.20:8091" || c.Schedule() != "04:30" || c.Keep != 7 {
		t.Fatalf("url = %+v %v", c, err)
	}
	c, err = ConfigFromEnv(mapEnv(map[string]string{"BACKUP_TARGET": "ftp", "BACKUP_FTP_ADDR": "nas:21", "BACKUP_FTP_DIR": "/bk"}))
	if err != nil || c.store.FTP.Addr == "" {
		t.Fatalf("ftp = %+v %v", c, err)
	}
	for name, env := range map[string]map[string]string{
		"no token":     {"BACKUP_URL": "http://x:8091"},
		"short token":  {"BACKUP_URL": "http://x:8091", "BACKUP_TOKEN": "abc"},
		"no scheme":    {"BACKUP_URL": "x:8091", "BACKUP_TOKEN": testToken},
		"local no dir": {"BACKUP_TARGET": "local"},
		"bad time":     {"BACKUP_TARGET": "local", "BACKUP_DIR": "/x", "BACKUP_AT": "25:00"},
		"bad keep":     {"BACKUP_TARGET": "local", "BACKUP_DIR": "/x", "BACKUP_KEEP": "0"},
		"bad target":   {"BACKUP_TARGET": "dropbox"},
		"s3 missing":   {"BACKUP_TARGET": "s3"},
	} {
		if _, err := ConfigFromEnv(mapEnv(env)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	for _, k := range EnvKeys {
		if !strings.HasPrefix(k, "BACKUP_") {
			t.Errorf("key %s must start with BACKUP_", k)
		}
	}
}

func TestSchedule(t *testing.T) {
	loc := time.FixedZone("KST", 9*3600)
	at := func(d, h, m int) time.Time { return time.Date(2026, 12, d, h, m, 0, 0, loc) }

	if got := NextDaily(at(21, 2, 0), 3, 0); !got.Equal(at(21, 3, 0)) {
		t.Errorf("before = %v", got)
	}
	if got := NextDaily(at(21, 3, 0), 3, 0); !got.Equal(at(22, 3, 0)) {
		t.Errorf("exactly at = %v", got)
	}
	// 처음 켰거나 하루 넘게 백업 못 했으면 곧바로(2분 뒤).
	if got := firstRun(at(21, 12, 0), time.Time{}, 3, 0); !got.Equal(at(21, 12, 2)) {
		t.Errorf("first ever = %v", got)
	}
	if got := firstRun(at(21, 12, 0), at(21, 3, 5), 3, 0); !got.Equal(at(22, 3, 0)) {
		t.Errorf("recent = %v", got)
	}
	// 실패하면 30분 뒤, 3번 실패하면 그날은 그만두고 다음 날 정해진 시각에.
	check := func(name string, now time.Time, failures int, want time.Time, wantRetry bool) {
		t.Helper()
		got, retrying := afterRun(now, failures, RetryAfter, 3, 0)
		if !got.Equal(want) || retrying != wantRetry {
			t.Errorf("%s = %v retry=%v, want %v retry=%v", name, got, retrying, want, wantRetry)
		}
	}
	check("1st failure", at(21, 3, 0), 1, at(21, 3, 30), true)
	check("2nd failure", at(21, 3, 30), 2, at(21, 4, 0), true)
	check("3rd failure", at(21, 4, 0), 3, at(22, 3, 0), false)
	check("retry near daily", at(22, 2, 50), 1, at(22, 3, 0), false)
	check("ok", at(21, 3, 10), 0, at(22, 3, 0), false)
}

func TestSchedulerGivesUpAfterThreeTries(t *testing.T) {
	e := newEnv(t)
	e.src.add("originals/a.jpg", "a")
	e.srv.Close() // 랩탑이 꺼져 있다

	now := time.Date(2026, 12, 21, 3, 0, 0, 0, time.Local)
	s := NewScheduler(e.runner, 3, 0)
	s.now = func() time.Time { return now }
	// 타이머는 기다리지 않고 바로 울리되, 시계를 예약한 시각으로 옮긴다.
	var waits []time.Time
	stopAt := 4
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.newTimer = func(d time.Duration) (<-chan time.Time, func() bool) {
		now = now.Add(d)
		waits = append(waits, now)
		if len(waits) == stopAt {
			cancel()
			return nil, func() bool { return true }
		}
		c := make(chan time.Time, 1)
		c <- now
		return c, func() bool { return true }
	}
	s.Run(ctx)
	// 시작(하루 넘게 백업 없음 → 2분 뒤), 30분 뒤, 30분 뒤, 그리고 다음 날 03:00.
	want := []time.Time{
		time.Date(2026, 12, 21, 3, 2, 0, 0, time.Local),
		time.Date(2026, 12, 21, 3, 32, 0, 0, time.Local),
		time.Date(2026, 12, 21, 4, 2, 0, 0, time.Local),
		time.Date(2026, 12, 22, 3, 0, 0, 0, time.Local),
	}
	if len(waits) != len(want) {
		t.Fatalf("waits = %v", waits)
	}
	for i := range want {
		if !waits[i].Equal(want[i]) {
			t.Errorf("attempt %d at %v, want %v", i+1, waits[i], want[i])
		}
	}
}

func TestSchedulerTriggerAndStatus(t *testing.T) {
	e := newEnv(t)
	e.src.add("originals/a.jpg", "a")
	s := NewScheduler(e.runner, 3, 0)
	// 타이머는 울리지 않게 하고 Trigger 로만 돌린다.
	s.newTimer = func(time.Duration) (<-chan time.Time, func() bool) { return nil, func() bool { return true } }
	// 이미 성공한 적이 있어야 시작하자마자 돌지 않는다 → 여기서는 타이머가 없으니 상관없다.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	if !s.Trigger() {
		t.Fatal("trigger refused")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if st := s.Status(); st.LastSuccess != nil && !st.Running {
			if st.Originals != 1 || st.Schedule != "03:00" || st.NextRun == nil || len(st.Snapshots) != 1 {
				t.Fatalf("status = %+v", st)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("backup did not run after Trigger")
}

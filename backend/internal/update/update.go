package update

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// releaseBase 는 릴리스 주소다. 받을 곳을 설정으로 바꿀 수 없게 코드에 박아 둔다
// (로컬 확인용 빌드만 -ldflags 로 바꾼다).
var releaseBase = "https://github.com/Kadrick/home/releases"

const (
	checkEvery     = 6 * time.Hour
	checkTimeout   = 30 * time.Second
	installTimeout = 30 * time.Minute
)

// 진행 단계
const (
	PhaseIdle        = "idle"
	PhaseDownloading = "downloading"
	PhaseInstalling  = "installing"
	PhaseRestarting  = "restarting"
	PhaseVerifying   = "verifying" // 새 버전으로 떠서, 잘 도는지 보는 중
)

var (
	ErrBusy        = errors.New("update already in progress")
	ErrUnsupported = errors.New("this server cannot update itself")
	ErrUpToDate    = errors.New("already up to date")
)

// Options 는 Updater 설정이다.
type Options struct {
	// Context 가 끝나면(서버가 멈추면) 내려받기도 그만둔다.
	Context context.Context
	Current Build
	Exe     string // 바꿀 실행 파일 (서비스로 등록된 파일)
	DB      *sql.DB
	DBPath  string
	Boot    *Boot
	// Restart 는 서버를 정리하고 Exe 로 다시 시작한다. nil 이면 업데이트를 지원하지 않는다(개발 실행 등).
	Restart func()
	Logger  *slog.Logger

	base   string // 테스트용
	client *http.Client
}

// Updater 는 새 버전 확인과 설치를 맡는다.
type Updater struct {
	opt     Options
	started time.Time

	checkMu sync.Mutex // 확인은 한 번에 하나

	mu         sync.Mutex
	latest     *Manifest
	checkedAt  time.Time
	checkErr   bool
	phase      string
	downloaded int64
	total      int64
	applyErr   string
}

// Status 는 화면에 보여 줄 상태다.
type Status struct {
	Supported bool      `json:"supported"`
	StartedAt time.Time `json:"startedAt"` // 다시 시작했는지 화면이 알아보는 값
	Current   Build     `json:"current"`
	Latest    *Latest   `json:"latest,omitempty"`
	Available bool      `json:"available"`
	CheckedAt time.Time `json:"checkedAt,omitzero"`
	// CheckFailed 면 마지막 확인이 실패했다 (인터넷 끊김, 릴리스 없음)
	CheckFailed bool    `json:"checkFailed"`
	Phase       string  `json:"phase"`
	Downloaded  int64   `json:"downloaded"`
	Total       int64   `json:"total"`
	Error       string  `json:"error,omitempty"` // 설치 실패 이유 (서버는 그대로 돈다)
	Last        *Result `json:"last,omitempty"`
}

// Latest 는 가장 새 릴리스와, 지금 버전 뒤로 바뀐 내용이다.
type Latest struct {
	Build
	Changes []Change `json:"changes"`
}

func New(opt Options) *Updater {
	if opt.base == "" {
		opt.base = releaseBase
	}
	if opt.client == nil {
		opt.client = &http.Client{CheckRedirect: checkRedirect}
	}
	if opt.Context == nil {
		opt.Context = context.Background()
	}
	if opt.Logger == nil {
		opt.Logger = slog.New(slog.DiscardHandler)
	}
	return &Updater{opt: opt, started: time.Now(), phase: PhaseIdle}
}

// checkRedirect 는 https 로 시작한 요청이 http 로 내려가지 않게 한다 (GitHub 는 파일 서버로 넘겨준다).
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("refusing redirect to a non-https address")
	}
	return nil
}

func (u *Updater) Status() Status {
	last := u.lastResult()
	u.mu.Lock()
	defer u.mu.Unlock()
	s := Status{
		Supported: u.opt.Restart != nil, StartedAt: u.started, Current: u.opt.Current,
		CheckedAt: u.checkedAt, CheckFailed: u.checkErr,
		Phase: u.phase, Downloaded: u.downloaded, Total: u.total, Error: u.applyErr, Last: last,
	}
	if s.Phase == PhaseIdle && last != nil && last.Status == ResultPending {
		s.Phase = PhaseVerifying
	}
	if m := u.latest; m != nil {
		s.Available = newer(u.opt.Current, *m)
		l := &Latest{Build: Build{Version: m.Version, Commit: m.Commit, Time: m.Time}, Changes: []Change{}}
		if s.Available {
			l.Changes = changesSince(u.opt.Current, m.Changes)
		}
		s.Latest = l
	}
	return s
}

func (u *Updater) lastResult() *Result {
	if u.opt.Exe == "" {
		return nil
	}
	st, err := readState(u.opt.Exe)
	if err != nil || st == nil {
		return nil
	}
	return &st.Result
}

// Run 은 시작할 때와 6시간마다 새 버전을 확인한다.
func (u *Updater) Run(ctx context.Context) {
	t := time.NewTicker(checkEvery)
	defer t.Stop()
	for {
		if err := u.Check(ctx); err != nil && ctx.Err() == nil {
			u.opt.Logger.Warn("update check failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Check 는 지금 새 버전이 있는지 확인한다.
func (u *Updater) Check(ctx context.Context) error {
	u.checkMu.Lock()
	defer u.checkMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	m, err := u.fetchManifest(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.checkedAt, u.checkErr = time.Now(), err != nil
	if err == nil {
		u.latest = m
	}
	return err
}

func (u *Updater) get(ctx context.Context, path string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.opt.base+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "home-media-updater")
	res, err := u.opt.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", path, res.Status)
	}
	return res, nil
}

func (u *Updater) fetchManifest(ctx context.Context) (*Manifest, error) {
	res, err := u.get(ctx, "/latest/download/"+ManifestName)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&m); err != nil {
		return nil, fmt.Errorf("read %s: %w", ManifestName, err)
	}
	return &m, m.Validate()
}

// Apply 는 업데이트를 뒤에서 시작하고 바로 돌아온다. 진행은 Status 로 본다.
func (u *Updater) Apply() error {
	verifying := u.opt.Boot.Pending()
	u.mu.Lock()
	defer u.mu.Unlock()
	switch {
	case u.opt.Restart == nil:
		return ErrUnsupported
	case u.phase != PhaseIdle || verifying:
		return ErrBusy
	case u.latest == nil || !newer(u.opt.Current, *u.latest):
		return ErrUpToDate
	}
	m := *u.latest
	u.phase, u.applyErr, u.downloaded, u.total = PhaseDownloading, "", 0, 0
	go func() {
		ctx, cancel := context.WithTimeout(u.opt.Context, installTimeout)
		defer cancel()
		if err := u.install(ctx, m); err != nil {
			u.opt.Logger.Error("update failed: the server keeps running the current version", "to", m.Version, "err", err)
			u.mu.Lock()
			u.phase, u.applyErr = PhaseIdle, err.Error()
			u.mu.Unlock()
			return
		}
		u.setPhase(PhaseRestarting)
		u.opt.Logger.Info("update installed, restarting", "from", u.opt.Current.Version, "to", m.Version)
		time.Sleep(time.Second) // 화면이 '다시 시작하는 중'을 볼 틈
		u.opt.Restart()
	}()
	return nil
}

func (u *Updater) setPhase(p string) {
	u.mu.Lock()
	u.phase = p
	u.mu.Unlock()
}

func (u *Updater) install(ctx context.Context, m Manifest) error {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	a, ok := m.Assets[platform]
	if !ok {
		return fmt.Errorf("%s has no file for %s", m.Version, platform)
	}
	staged := sibling(u.opt.Exe, "update")
	defer os.Remove(staged) // 자리로 옮겨졌으면 없는 파일이라 무시된다
	if err := u.download(ctx, m, a, staged); err != nil {
		return err
	}
	u.setPhase(PhaseInstalling)
	if err := checkRuns(ctx, staged, m); err != nil {
		return err
	}
	st := state{Result: Result{Status: ResultPending, From: u.opt.Current.Version, To: m.Version, At: time.Now()}}
	if u.opt.DB != nil {
		st.DB = u.opt.DBPath
		// media.db 로 시작하는 이름이라 매일 백업(internal/backup)에 겹쳐 들어가지 않는다.
		st.Snapshot = u.opt.DBPath + ".before-update"
		if err := snapshotDB(ctx, u.opt.DB, st.Snapshot); err != nil {
			return fmt.Errorf("copy database before update: %w", err)
		}
	}
	return swap(u.opt.Exe, staged, st)
}

func (u *Updater) download(ctx context.Context, m Manifest, a Asset, dst string) error {
	res, err := u.get(ctx, "/download/"+m.Version+"/"+a.Name)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	u.mu.Lock()
	u.total = a.Size
	u.mu.Unlock()

	f, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h, progress{u}), io.LimitReader(res.Body, a.Size+1))
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if n != a.Size {
		return fmt.Errorf("download %s: got %d bytes, want %d", a.Name, n, a.Size)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != strings.ToLower(a.SHA256) {
		return fmt.Errorf("download %s: checksum does not match", a.Name)
	}
	// 예전에 만든 파일이 남아 있었으면 실행 권한이 없을 수 있다.
	return os.Chmod(dst, 0o755)
}

type progress struct{ u *Updater }

func (p progress) Write(b []byte) (int, error) {
	p.u.mu.Lock()
	p.u.downloaded += int64(len(b))
	p.u.mu.Unlock()
	return len(b), nil
}

// checkRuns 는 받은 파일이 이 PC 에서 실행되고, 기대한 버전인지 본다.
func checkRuns(ctx context.Context, exe string, m Manifest) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("the new version does not run on this computer: %w", err)
	}
	if f := strings.Fields(string(out)); len(f) == 0 || f[0] != m.Version {
		return fmt.Errorf("the downloaded file is not %s", m.Version)
	}
	return nil
}

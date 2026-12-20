package backup

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Kadrick/home/backend/internal/storage"
)

// File 은 백업할 원본 하나다. Key 는 저장소 키(=백업 폴더 안 경로, 예 originals/2026/12/x.jpg)다.
type File struct {
	Key    string
	Size   int64
	SHA256 string // 모르면 빈 값
}

// Source 는 백업할 원본 목록과 내용을 준다 (서버에서는 media.Service).
type Source interface {
	// Each 는 모든 원본에 대해 fn 을 부른다. fn 이 오류를 돌려주면 멈춘다.
	Each(ctx context.Context, fn func(File) error) error
	// Open 은 원본을 연다. 없으면 fs.ErrNotExist 를 감싼 오류다.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
}

// Result 는 백업 한 번의 결과다.
type Result struct {
	Snapshot string    `json:"snapshot"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished"`
	Copied   int       `json:"copied"`  // 이번에 보낸 원본 수
	Skipped  int       `json:"skipped"` // 이미 백업에 있던 원본 수
	Missing  int       `json:"missing"` // 서버에서 파일을 찾지 못한 원본 수
	Failed   int       `json:"failed"`  // 보내지 못한 원본 수 (다음 실행 때 다시 보낸다)
	Bytes    int64     `json:"bytes"`   // 이번에 보낸 바이트 (DB 포함)
	Pruned   int       `json:"pruned"`  // 정리한 오래된 스냅숏 수
}

// ErrBusy 는 백업이 이미 도는 중일 때다.
var ErrBusy = errors.New("a backup is already running")

// Runner 는 백업 한 번을 실행한다.
type Runner struct {
	DB      *sql.DB
	DataDir string
	Source  Source
	Target  Target
	Keep    int
	Log     *slog.Logger
	Now     func() time.Time

	mu sync.Mutex
}

func (r *Runner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *Runner) log() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// workDir 는 백업 상태·임시 파일 폴더다 (DATA_DIR/backup). 이 폴더는 백업하지 않는다.
func (r *Runner) workDir() string { return filepath.Join(r.DataDir, "backup") }

// statePath 는 보낼 곳마다 따로 둔다 (보낼 곳을 바꾸면 처음부터 다시 보낸다).
func (r *Runner) statePath() string {
	sum := sha256.Sum256([]byte(r.Target.Describe()))
	return filepath.Join(r.workDir(), "state-"+hex.EncodeToString(sum[:4])+".json")
}

// State 는 지금까지 백업한 내용이다 (DATA_DIR/backup/state-*.json).
type State struct {
	Target      string           `json:"target"`
	Files       map[string]int64 `json:"files"`     // 보낸 원본 키 → 크기
	Snapshots   []SnapshotRecord `json:"snapshots"` // 오래된 것부터
	LastSuccess *Result          `json:"lastSuccess,omitempty"`
	LastRun     *Result          `json:"lastRun,omitempty"`
	LastError   string           `json:"lastError,omitempty"`
	LastErrorAt *time.Time       `json:"lastErrorAt,omitempty"`
}

// SnapshotRecord 는 스냅숏 하나와 그 안의 파일 키다 (정리할 때 지운다).
type SnapshotRecord struct {
	Name string   `json:"name"`
	Keys []string `json:"keys"`
}

// LoadState 는 저장된 상태를 읽는다. 없으면 빈 상태다.
func (r *Runner) LoadState() (State, error) {
	st := State{Target: r.Target.Describe(), Files: map[string]int64{}}
	b, err := os.ReadFile(r.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return State{Target: r.Target.Describe(), Files: map[string]int64{}}, fmt.Errorf("read %s: %w", r.statePath(), err)
	}
	if st.Files == nil {
		st.Files = map[string]int64{}
	}
	return st, nil
}

func (r *Runner) saveState(st State) error {
	if err := os.MkdirAll(r.workDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(r.workDir(), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), r.statePath())
}

// lock 은 다른 프로세스(서비스와 "home backup run")가 동시에 백업하지 않게 한다.
// 12시간 넘은 잠금은 꺼진 프로세스가 남긴 것으로 보고 지운다.
func (r *Runner) lock() (func(), error) {
	if err := os.MkdirAll(r.workDir(), 0o755); err != nil {
		return nil, err
	}
	p := filepath.Join(r.workDir(), "run.lock")
	for range 2 {
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintf(f, "pid %d at %s\n", os.Getpid(), r.now().Format(time.RFC3339))
			f.Close()
			return func() { os.Remove(p) }, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		fi, serr := os.Stat(p)
		if serr != nil || time.Since(fi.ModTime()) < 12*time.Hour {
			return nil, ErrBusy
		}
		os.Remove(p)
	}
	return nil, ErrBusy
}

// Options 는 Run 의 선택 사항이다.
type Options struct {
	// Full 이면 지난 기록을 믿지 않고 보낼 곳에 실제로 있는지(크기) 하나하나 확인한다.
	// 백업 PC 의 폴더를 지웠거나 바꿨을 때 쓴다.
	Full bool
	// Progress 는 원본마다 결과("copied", "skipped", "missing", "failed: ...")와 함께 불린다 (nil 가능).
	Progress func(key, result string)
}

// Run 은 백업을 한 번 한다: DB 스냅숏 → DATA_DIR 의 작은 파일 → 새 원본 → 스냅숏 완료 표시 → 오래된 스냅숏 정리.
// 원본 일부만 실패하면 스냅숏은 남기고 오류를 돌려준다 (다음 실행이 빠진 것만 다시 보낸다).
func (r *Runner) Run(ctx context.Context, opt Options) (res Result, err error) {
	if !r.mu.TryLock() {
		return res, ErrBusy
	}
	defer r.mu.Unlock()
	unlock, err := r.lock()
	if err != nil {
		return res, err
	}
	defer unlock()

	progress := opt.Progress
	if progress == nil {
		progress = func(string, string) {}
	}
	st, lerr := r.LoadState()
	if lerr != nil {
		r.log().Warn("backup state unreadable, starting over", "err", lerr)
	}
	res.Started = r.now()
	res.Snapshot = res.Started.Format("20060102-150405")
	defer func() {
		res.Finished = r.now()
		st.LastRun = &res
		if err != nil {
			st.LastError = err.Error()
			t := res.Finished
			st.LastErrorAt = &t
		} else {
			st.LastError, st.LastErrorAt = "", nil
			st.LastSuccess = &res
		}
		if serr := r.saveState(st); serr != nil && err == nil {
			err = serr
		}
	}()

	if err := r.Target.Check(ctx); err != nil {
		return res, fmt.Errorf("cannot reach %s: %w", r.Target.Describe(), err)
	}

	snap := SnapshotRecord{Name: res.Snapshot}
	prefix := "snapshots/" + res.Snapshot + "/"

	// 1. DB: 쓰는 중이어도 일관된 사본을 만들어 보낸다.
	n, err := r.sendDB(ctx, prefix+"media.db")
	if err != nil {
		return res, err
	}
	res.Bytes += n
	snap.Keys = append(snap.Keys, prefix+"media.db")

	// 2. DATA_DIR 의 나머지 작은 파일 (자동 보정 모델·정답 등).
	keys, n, err := r.sendDataFiles(ctx, prefix+"data/")
	snap.Keys = append(snap.Keys, keys...)
	res.Bytes += n
	if err != nil {
		return res, err
	}

	// 3. 원본: 지난번에 보낸 것은 건너뛴다.
	saved := 0
	err = r.Source.Each(ctx, func(f File) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !opt.Full {
			if size, ok := st.Files[f.Key]; ok && size == f.Size {
				res.Skipped++
				return nil
			}
		} else if size, serr := r.Target.Stat(ctx, f.Key); serr == nil && size == f.Size {
			st.Files[f.Key] = size
			res.Skipped++
			progress(f.Key, "skipped")
			return nil
		} else if serr != nil && errors.Is(serr, storage.ErrUnavailable) {
			return serr
		}
		n, err := r.sendFile(ctx, f)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			res.Missing++
			progress(f.Key, "missing")
			return nil
		case err != nil:
			res.Failed++
			progress(f.Key, "failed: "+err.Error())
			if errors.Is(err, storage.ErrUnavailable) {
				return err // 백업 PC 가 꺼졌거나 디스크가 찼다: 멈춘다
			}
			r.log().Warn("backup: file failed", "key", f.Key, "err", err)
			return nil
		}
		res.Copied++
		res.Bytes += n
		st.Files[f.Key] = f.Size
		progress(f.Key, "copied")
		// 오래 걸리는 첫 백업 중에 꺼져도 보낸 만큼은 기억한다.
		if saved++; saved%100 == 0 {
			_ = r.saveState(st)
		}
		return nil
	})
	if err != nil {
		return res, err
	}

	// 4. 스냅숏 완료 표시: manifest.json 이 있는 스냅숏만 온전하다.
	manifest, _ := json.MarshalIndent(map[string]any{
		"snapshot": res.Snapshot, "createdAt": res.Started.Format(time.RFC3339),
		"originals": len(st.Files), "files": snap.Keys,
	}, "", "  ")
	if err := r.Target.Put(ctx, prefix+"manifest.json", strings.NewReader(string(manifest)), int64(len(manifest)), sha256hex(manifest)); err != nil {
		return res, err
	}
	snap.Keys = append(snap.Keys, prefix+"manifest.json")
	st.Snapshots = append(st.Snapshots, snap)

	// 5. 오래된 스냅숏 정리 (원본은 지우지 않는다).
	res.Pruned = r.prune(ctx, &st)

	if res.Failed > 0 {
		return res, fmt.Errorf("%d files could not be backed up (they will be retried next time)", res.Failed)
	}
	return res, nil
}

func (r *Runner) sendDB(ctx context.Context, key string) (int64, error) {
	if err := os.MkdirAll(r.workDir(), 0o755); err != nil {
		return 0, err
	}
	tmp := filepath.Join(r.workDir(), "media-snapshot.db")
	os.Remove(tmp)
	defer os.Remove(tmp)
	if _, err := r.DB.ExecContext(ctx, "VACUUM INTO ?", tmp); err != nil {
		return 0, fmt.Errorf("snapshot database: %w", err)
	}
	return r.putLocal(ctx, key, tmp)
}

// sendDataFiles 는 DATA_DIR 의 DB·백업 상태를 뺀 파일을 보낸다.
func (r *Runner) sendDataFiles(ctx context.Context, prefix string) (keys []string, total int64, err error) {
	var paths []string
	werr := filepath.WalkDir(r.DataDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(r.DataDir, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "backup" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(rel, "media.db") || !d.Type().IsRegular() {
			return nil
		}
		paths = append(paths, rel)
		return nil
	})
	if werr != nil {
		return nil, 0, fmt.Errorf("read %s: %w", r.DataDir, werr)
	}
	sort.Strings(paths)
	for _, rel := range paths {
		key := prefix + rel
		if _, err := storage.CleanKey(key); err != nil {
			continue // 백업할 수 없는 이름 (예: 역슬래시)
		}
		n, err := r.putLocal(ctx, key, filepath.Join(r.DataDir, filepath.FromSlash(rel)))
		if errors.Is(err, fs.ErrNotExist) {
			continue // 그 사이 지워진 파일
		}
		if err != nil {
			return keys, total, err
		}
		keys = append(keys, key)
		total += n
	}
	return keys, total, nil
}

// putLocal 은 이 PC 의 파일 하나를 보낸다. 해시를 먼저 계산해 받는 쪽이 확인하게 한다.
func (r *Runner) putLocal(ctx context.Context, key, path string) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return 0, err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	if err := r.Target.Put(ctx, key, io.LimitReader(f, size), size, hex.EncodeToString(h.Sum(nil))); err != nil {
		return 0, err
	}
	return size, nil
}

func (r *Runner) sendFile(ctx context.Context, f File) (int64, error) {
	rc, err := r.Source.Open(ctx, f.Key)
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	if err := r.Target.Put(ctx, f.Key, io.LimitReader(rc, f.Size), f.Size, f.SHA256); err != nil {
		return 0, err
	}
	return f.Size, nil
}

// prune 은 Keep 개를 넘는 오래된 스냅숏을 지운다. 지우지 못하면 다음에 다시 시도한다.
func (r *Runner) prune(ctx context.Context, st *State) int {
	keep := r.Keep
	if keep < 1 {
		keep = 14
	}
	pruned := 0
	for len(st.Snapshots) > keep {
		old := st.Snapshots[0]
		// manifest 를 먼저 지워 반쯤 지운 스냅숏이 온전해 보이지 않게 한다.
		keys := append([]string(nil), old.Keys...)
		sort.SliceStable(keys, func(i, j int) bool {
			return strings.HasSuffix(keys[i], "/manifest.json") && !strings.HasSuffix(keys[j], "/manifest.json")
		})
		for _, k := range keys {
			if err := r.Target.Delete(ctx, k); err != nil {
				r.log().Warn("backup: could not remove old snapshot file", "key", k, "err", err)
				return pruned
			}
		}
		st.Snapshots = st.Snapshots[1:]
		pruned++
	}
	return pruned
}

func sha256hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

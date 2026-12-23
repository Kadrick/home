// Package aifiles 는 home autotag·autoadjust·cutout install 이 받아 둔 것(Python 환경, AI 모델)을 찾아
// 지금 쓰는지 알려주고, 안 쓰거나 고장 난 것을 지운다.
//
// 관리용 서버에는 로그인이 없으므로 지울 수 있는 것을 좁게 잡는다. 경로를 받지 않고 방금 찾은 목록의 ID 만
// 받으며, 목록에는 설치 폴더 안에서 알아볼 수 있는 것만 넣는다. 배운 모델(DATA_DIR/autoadjust/model.json 등)이나
// 스크립트, 사진, PC 에 깔린 Python 은 목록에 나오지 않는다.
package aifiles

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrUnknown = errors.New("no such item")
	ErrInUse   = errors.New("the item is in use")
	ErrBusy    = errors.New("an installation is running")
)

// Kind 는 항목의 종류다.
type Kind string

const (
	KindEnv      Kind = "env"      // Python 환경 (venv)
	KindModel    Kind = "model"    // AI 모델
	KindLeftover Kind = "leftover" // 받거나 지우다 만 것
)

// recentFor 안에 바뀐 파일이 있으면 터미널에서 설치하는 중일 수 있으므로 지우지 않는다.
const recentFor = 10 * time.Minute

// trashPrefix 는 지우는 중인 것을 옮겨 두는 폴더 이름의 앞부분이다.
const trashPrefix = ".removing-"

// Item 은 설치 폴더에서 찾은 것 하나다.
type Item struct {
	ID    string `json:"id"`   // "autotag/venv"
	Tool  string `json:"tool"` // autotag | autoadjust | cutout
	Kind  Kind   `json:"kind"`
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
	// Used 면 지금 설정이 이것을 쓴다.
	Used bool `json:"used"`
	// Broken 이면 서버가 실행하거나 읽을 수 없다.
	Broken bool `json:"broken"`
	// Recent 면 방금 바뀐 파일이 있어 설치하는 중일 수 있다.
	Recent    bool `json:"recent"`
	Removable bool `json:"removable"`
	// Python 환경이면 버전과, 그 환경을 만든 Python 폴더.
	Python     string `json:"python,omitempty"`
	PythonHome string `json:"pythonHome,omitempty"`
}

// Tool 은 설치 명령 하나가 쓰는 폴더다.
type Tool struct {
	Name string
	Dir  string
	// ModelFiles 는 모델 폴더의 파일 이름이다. 프로그램은 이 순서에서 처음 있는 것 하나만 쓴다.
	// 비면 모델 폴더 전체가 모델 하나다.
	ModelFiles []string
	// ModelParts 는 폴더 전체가 모델일 때 꼭 있어야 하는 파일이다. 없으면 받다 만 것이다.
	ModelParts []string
}

// Options 는 Cleaner 를 만드는 데 필요한 것이다.
type Options struct {
	Tools []Tool
	// Commands 는 지금 서버가 쓰는 명령과 설정 파일에 적힌 명령의 인자 전부다. 알 수 없으면 오류를 내고, 그러면 지우지 않는다.
	Commands func() ([]string, error)
	// Works 는 환경의 Python 을 서버 계정으로 실행할 수 있는지다.
	Works func(venv string) bool
	// Busy 면 웹에서 시킨 설치가 돌고 있다.
	Busy func() bool
	Log  *slog.Logger
}

// Cleaner 는 설치된 것을 찾고 지운다.
type Cleaner struct {
	opt Options
	mu  sync.Mutex
}

func New(opt Options) *Cleaner { return &Cleaner{opt: opt} }

// List 는 설치된 것을 모두 찾는다. 크기를 재고 Python 을 실행해 보므로 몇 초 걸릴 수 있다.
func (c *Cleaner) List() ([]Item, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.list()
}

func (c *Cleaner) list() ([]Item, error) {
	args, err := c.opt.Commands()
	if err != nil {
		return nil, err
	}
	items := []Item{}
	for _, t := range c.opt.Tools {
		found, err := t.scan()
		if err != nil {
			return nil, err
		}
		items = append(items, found...)
	}

	var wg sync.WaitGroup
	for i := range items {
		wg.Go(func() {
			it := &items[i]
			var newest time.Time
			it.Bytes, newest = measure(it.Path)
			it.Recent = time.Since(newest) < recentFor
			if it.Kind == KindEnv {
				it.Python, it.PythonHome = readVenv(it.Path)
				it.Broken = !c.opt.Works(it.Path)
			}
		})
	}
	wg.Wait()

	for i := range items {
		it := &items[i]
		if it.Kind == KindLeftover {
			continue
		}
		it.Used = slices.ContainsFunc(args, func(a string) bool { return refersTo(a, it.Path) })
	}
	c.pickModelFiles(items, args)
	// 쓰는 환경이 다른 환경의 Python 으로 만들어졌으면 그것도 쓰는 것이다.
	for i := range items {
		it := &items[i]
		it.Used = it.Used || it.Kind == KindEnv && slices.ContainsFunc(items, func(o Item) bool {
			return o.Used && o.ID != it.ID && o.PythonHome != "" && inside(o.PythonHome, it.Path)
		})
	}
	for i := range items {
		it := &items[i]
		// 지우다 만 것은 옮긴 시각과 상관없이 다시 지울 수 있다.
		if it.Kind == KindLeftover && strings.HasPrefix(filepath.Base(it.Path), trashPrefix) {
			it.Recent = false
		}
		it.Removable = (!it.Used || it.Broken) && !it.Recent
	}
	return items, nil
}

// pickModelFiles 는 명령이 모델 폴더를 가리킬 때 그 안에서 실제로 읽는 파일 하나를 골라 Used 로 둔다.
func (c *Cleaner) pickModelFiles(items []Item, args []string) {
	for _, t := range c.opt.Tools {
		if len(t.ModelFiles) == 0 {
			continue
		}
		dir := filepath.Join(t.Dir, "model")
		if !slices.ContainsFunc(args, func(a string) bool { return refersTo(a, dir) }) {
			continue
		}
		for _, name := range t.ModelFiles {
			i := slices.IndexFunc(items, func(it Item) bool { return samePath(it.Path, filepath.Join(dir, name)) })
			if i >= 0 {
				items[i].Used = true
				break
			}
		}
	}
}

// scan 은 설치 폴더에서 알아볼 수 있는 것만 고른다. 심볼릭 링크는 건드리지 않는다.
func (t Tool) scan() ([]Item, error) {
	var items []Item
	add := func(kind Kind, path string, broken bool) {
		rel, _ := filepath.Rel(t.Dir, path)
		items = append(items, Item{ID: t.Name + "/" + filepath.ToSlash(rel), Tool: t.Name, Kind: kind, Path: path, Broken: broken})
	}
	entries, err := os.ReadDir(t.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		path := filepath.Join(t.Dir, e.Name())
		switch {
		case !e.IsDir():
		case strings.HasPrefix(e.Name(), trashPrefix), strings.HasPrefix(e.Name(), "tmp") && isModelCache(path):
			add(KindLeftover, path, false)
		case e.Name() == "venv", e.Name() == "venv-gpu", exists(filepath.Join(path, "pyvenv.cfg")):
			add(KindEnv, path, false)
		case e.Name() == "model" && len(t.ModelParts) > 0:
			missing := slices.ContainsFunc(t.ModelParts, func(n string) bool { return !exists(filepath.Join(path, n)) })
			add(KindModel, path, missing)
		case e.Name() == "model" && len(t.ModelFiles) > 0:
			for _, name := range t.ModelFiles {
				if exists(filepath.Join(path, name)) {
					add(KindModel, filepath.Join(path, name), false)
				}
				if exists(filepath.Join(path, name+".part")) {
					add(KindLeftover, filepath.Join(path, name+".part"), false)
				}
			}
		}
	}
	return items, nil
}

// isModelCache 는 태깅 모델을 받다가 멈춰서 남은 임시 폴더인지 본다 (clip_tagger.py 의 download).
func isModelCache(dir string) bool {
	found, _ := filepath.Glob(filepath.Join(dir, "models--*"))
	return len(found) > 0
}

// Remove 는 ids 를 지우고 비운 크기를 돌려준다. 하나라도 지울 수 없는 것이면 아무것도 지우지 않는다.
func (c *Cleaner) Remove(ids []string) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.opt.Busy() {
		return 0, ErrBusy
	}
	items, err := c.list() // 화면을 연 뒤에 바뀌었을 수 있으니 다시 확인한다
	if err != nil {
		return 0, err
	}
	var picked []Item
	for _, id := range ids {
		i := slices.IndexFunc(items, func(it Item) bool { return it.ID == id })
		if i < 0 {
			return 0, fmt.Errorf("%w: %s", ErrUnknown, id)
		}
		if !items[i].Removable {
			return 0, fmt.Errorf("%w: %s", ErrInUse, id)
		}
		if !slices.ContainsFunc(picked, func(p Item) bool { return p.ID == id }) {
			picked = append(picked, items[i])
		}
	}
	var freed int64
	var errs []error
	for _, it := range picked {
		if err := c.remove(it); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", it.ID, err))
			continue
		}
		freed += it.Bytes
		c.opt.Log.Info("ai files removed", "item", it.ID, "bytes", it.Bytes)
	}
	return freed, errors.Join(errs...)
}

// remove 는 먼저 이름을 바꾸고 지운다. Windows 는 열려 있는 파일이 있으면 이름 바꾸기부터 실패하므로,
// 쓰는 중인 환경을 반만 지우는 일이 없다. 지우다 멈추면 목록에 "지우다 만 것"으로 남는다.
func (c *Cleaner) remove(it Item) error {
	i := slices.IndexFunc(c.opt.Tools, func(t Tool) bool { return t.Name == it.Tool })
	trash := it.Path
	if !strings.HasPrefix(filepath.Base(it.Path), trashPrefix) {
		var err error
		if trash, err = os.MkdirTemp(c.opt.Tools[i].Dir, trashPrefix); err != nil {
			return err
		}
		if err := os.Rename(it.Path, filepath.Join(trash, filepath.Base(it.Path))); err != nil {
			os.Remove(trash)
			return err
		}
	}
	return os.RemoveAll(trash)
}

// measure 는 path 의 전체 크기와 가장 최근에 바뀐 시각이다. 읽을 수 없는 것은 건너뛴다.
func measure(path string) (total int64, newest time.Time) {
	filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error { //nolint:errcheck
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return total, newest
}

// readVenv 는 pyvenv.cfg 에서 버전("3.13.1")과 환경을 만든 Python 폴더를 읽는다.
func readVenv(dir string) (version, home string) {
	f, err := os.Open(filepath.Join(dir, "pyvenv.cfg"))
	if err != nil {
		return "", ""
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		key, value, _ := strings.Cut(sc.Text(), "=")
		switch strings.TrimSpace(key) {
		case "version", "version_info":
			version = cmp.Or(version, strings.TrimSpace(value))
		case "home":
			home = strings.TrimSpace(value)
		}
	}
	return version, home
}

// refersTo 는 명령 인자 arg(또는 --이름=값)가 path 나 그 안의 것을 가리키는지다.
func refersTo(arg, path string) bool {
	_, value, _ := strings.Cut(arg, "=")
	return inside(arg, path) || value != "" && inside(value, path)
}

func inside(child, parent string) bool {
	child, parent = normalize(child), normalize(parent)
	return child == parent || strings.HasPrefix(child, parent+string(filepath.Separator))
}

func samePath(a, b string) bool { return normalize(a) == normalize(b) }

func normalize(p string) string {
	p = filepath.Clean(filepath.FromSlash(p))
	if runtime.GOOS == "windows" {
		p = strings.ToLower(p)
	}
	return p
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

package storage

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// Cache 는 원격 저장소의 원본을 이 PC 의 폴더에 사본으로 둔다.
// 외부 프로그램(자동 보정 학습기 등)에 파일 경로를 넘겨야 할 때와, 방금 올린 사진을
// 썸네일·태깅이 다시 내려받지 않게 할 때 쓴다. 전체 크기가 max 를 넘으면 오래 안 쓴 것부터 지운다.
type Cache struct {
	dir string
	max int64

	group  singleflight.Group
	mu     sync.Mutex     // 정리(evict)와 pinned
	pinned map[string]int // 쓰는 중이라 지우면 안 되는 사본 (경로 → 쓰는 곳 수)
}

// NewCache 는 dir 에 최대 max 바이트까지 사본을 두는 Cache 를 만든다. max 가 0 이면 사본을 남기지 않는다
// (Fetch 한 파일도 다음 정리 때 지워진다).
func NewCache(dir string, max int64) *Cache {
	return &Cache{dir: dir, max: max, pinned: map[string]int{}}
}

// Dir 은 사본 폴더다.
func (c *Cache) Dir() string { return c.dir }

func (c *Cache) path(key string) (string, error) {
	key, err := CleanKey(key)
	if err != nil {
		return "", err
	}
	return filepath.Join(c.dir, filepath.FromSlash(key)), nil
}

// Lookup 은 사본이 있으면 그 경로를 돌려준다 (쓴 시각을 갱신한다).
func (c *Cache) Lookup(key string) (string, bool) {
	p, err := c.path(key)
	if err != nil {
		return "", false
	}
	if info, err := os.Stat(p); err != nil || info.IsDir() {
		return "", false
	}
	now := time.Now()
	_ = os.Chtimes(p, now, now)
	return p, true
}

// Fetch 는 사본 경로를 돌려준다. 없으면 store 에서 내려받는다. 같은 키를 동시에 부르면 한 번만 받는다.
// release 를 부를 때까지 그 사본은 정리되지 않는다 (외부 프로그램이 읽는 동안 지워지지 않게).
func (c *Cache) Fetch(ctx context.Context, store Store, key string) (path string, release func(), err error) {
	for attempt := 0; ; attempt++ {
		p, err := c.fetch(ctx, store, key)
		if err != nil {
			return "", nil, err
		}
		release := c.pin(p)
		// 받은 뒤 고정하기 전 잠깐 사이에 다른 정리가 지웠을 수 있다.
		if _, serr := os.Stat(p); serr == nil || attempt > 0 {
			return p, release, nil
		}
		release()
	}
}

func (c *Cache) fetch(ctx context.Context, store Store, key string) (string, error) {
	if p, ok := c.Lookup(key); ok {
		return p, nil
	}
	v, err, _ := c.group.Do(key, func() (any, error) {
		if p, ok := c.Lookup(key); ok {
			return p, nil
		}
		obj, err := store.Open(ctx, key)
		if err != nil {
			return "", err
		}
		defer obj.Close()
		p, err := c.write(key, ctxReader{ctx, obj})
		if err != nil {
			return "", err
		}
		c.Evict(p)
		return p, nil
	})
	if err != nil {
		return "", err
	}
	return v.(string), nil
}

func (c *Cache) pin(p string) func() {
	c.mu.Lock()
	c.pinned[p]++
	c.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			if c.pinned[p]--; c.pinned[p] <= 0 {
				delete(c.pinned, p)
			}
			c.mu.Unlock()
		})
	}
}

// Add 는 이 PC 의 파일 src 를 key 의 사본으로 옮긴다 (방금 올린 파일). 실패하면 src 는 그대로다.
func (c *Cache) Add(key, src string) error {
	p, err := c.path(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, p); err != nil {
		return err
	}
	c.Evict(p)
	return nil
}

// Remove 는 key 의 사본을 지운다.
func (c *Cache) Remove(key string) {
	if p, err := c.path(key); err == nil {
		_ = os.Remove(p)
	}
}

func (c *Cache) write(key string, r io.Reader) (string, error) {
	p, err := c.path(key)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".fetch-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, r); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		return "", err
	}
	return p, nil
}

// Evict 는 사본 전체가 max 를 넘으면 오래 안 쓴 것부터 지운다. keep 경로는 지우지 않는다
// (방금 받아 곧 쓸 파일). 쓰는 중인 파일을 지우지 못하는 OS(Windows)에서는 그 파일을 건너뛴다.
func (c *Cache) Evict(keep string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	type entry struct {
		path string
		size int64
		mod  time.Time
	}
	var files []entry
	var total int64
	_ = filepath.WalkDir(c.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), ".fetch-") {
			return nil // 받는 중인 임시 파일은 건드리지 않는다
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		files = append(files, entry{p, info.Size(), info.ModTime()})
		total += info.Size()
		return nil
	})
	if total <= c.max {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files {
		if total <= c.max {
			break
		}
		if f.path == keep || c.pinned[f.path] > 0 {
			continue
		}
		if err := os.Remove(f.path); err == nil || errors.Is(err, fs.ErrNotExist) {
			total -= f.size
		}
	}
}

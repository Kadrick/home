package storage_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Kadrick/home/backend/internal/storage"
)

// countingStore 는 Open 횟수를 센다.
type countingStore struct {
	storage.Store
	opens atomic.Int32
}

func (c *countingStore) Open(ctx context.Context, key string) (storage.Object, error) {
	c.opens.Add(1)
	return c.Store.Open(ctx, key)
}

func TestCacheFetchOnceAndEvict(t *testing.T) {
	ctx := context.Background()
	remote := &countingStore{Store: storage.NewLocal(t.TempDir())}
	for _, k := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		if err := remote.Put(ctx, k, strings.NewReader(strings.Repeat("x", 100)), 100); err != nil {
			t.Fatal(err)
		}
	}
	cache := storage.NewCache(t.TempDir(), 250) // 두 장까지

	// 같은 사진을 동시에 여러 번 원해도 한 번만 받는다.
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, release, err := cache.Fetch(ctx, remote, "a.jpg")
			if err != nil {
				t.Error(err)
				return
			}
			release()
		}()
	}
	wg.Wait()
	if n := remote.opens.Load(); n != 1 {
		t.Fatalf("opens = %d, want 1", n)
	}

	// a 를 쓰는 중(release 전)이면 가장 오래됐어도 지우지 않는다.
	pa, releaseA, err := cache.Fetch(ctx, remote, "a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	os.Chtimes(pa, old, old)
	pb, releaseB, _ := cache.Fetch(ctx, remote, "b.jpg")
	releaseB()
	os.Chtimes(pb, old.Add(time.Minute), old.Add(time.Minute))
	_, releaseC, _ := cache.Fetch(ctx, remote, "c.jpg") // 300 > 250: 하나 지워야 한다
	releaseC()
	if _, err := os.Stat(pa); err != nil {
		t.Fatalf("pinned copy was evicted: %v", err)
	}
	if _, err := os.Stat(pb); !os.IsNotExist(err) {
		t.Fatalf("oldest unpinned copy should be evicted: %v", err)
	}
	releaseA()
	releaseA() // 두 번 불러도 괜찮다

	// 방금 올린 파일을 사본으로 옮겨 두면 내려받지 않는다.
	src := filepath.Join(t.TempDir(), "up")
	os.WriteFile(src, []byte("new"), 0o644)
	if err := cache.Add("originals/new.jpg", src); err != nil {
		t.Fatal(err)
	}
	if p, ok := cache.Lookup("originals/new.jpg"); !ok || filepath.Base(p) != "new.jpg" {
		t.Fatalf("lookup after add: %q %v", p, ok)
	}
	cache.Remove("originals/new.jpg")
	if _, ok := cache.Lookup("originals/new.jpg"); ok {
		t.Fatal("removed copy still there")
	}
}

package cache_test

import (
	"bytes"
	"errors"
	"sync"
	"testing"

	"github.com/coocood/freecache"

	"github.com/v-grabko1999/cache"
	"github.com/v-grabko1999/cache/drivers"
)

type barrierDriver struct {
	cache.CacheDriver
	mu      sync.Mutex
	enabled bool
	reads   int
	barrier chan struct{}
}

func (d *barrierDriver) CompareAndSwap(key, expected, value []byte, ttl int) (bool, error) {
	d.mu.Lock()
	wait := d.enabled && bytes.Equal(key, []byte("cache_package_chank_race"))
	if wait {
		d.reads++
		if d.reads == 2 {
			close(d.barrier)
		}
	}
	d.mu.Unlock()
	if wait {
		<-d.barrier
	}
	return d.CacheDriver.CompareAndSwap(key, expected, value, ttl)
}

func TestChunkConcurrentCommitCannotLoseUpdate(t *testing.T) {
	d := &barrierDriver{CacheDriver: drivers.NewFreeCacheDriver(freecache.NewCache(1 << 20)), barrier: make(chan struct{})}
	c := cache.NewCache(d)
	defer c.Close()
	a, err := c.Chunk("race", 60)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.Chunk("race", 60)
	if err != nil {
		t.Fatal(err)
	}
	a.SetRaw([]byte("a"), []byte("one"))
	b.SetRaw([]byte("b"), []byte("two"))
	d.mu.Lock()
	d.enabled = true
	d.mu.Unlock()
	results := make(chan error, 2)
	go func() { results <- a.SaveChanges() }()
	go func() { results <- b.SaveChanges() }()
	x, y := <-results, <-results
	if !(x == nil && errors.Is(y, cache.ErrChunkConflict) || y == nil && errors.Is(x, cache.ErrChunkConflict)) {
		t.Fatalf("expected one commit and one conflict, got %v and %v", x, y)
	}
}

func TestChunkConcurrentInitializationPreservesBothSnapshots(t *testing.T) {
	t.Run("freecache", func(t *testing.T) {
		checkInitialization(t, drivers.NewFreeCacheDriver(freecache.NewCache(1<<20)))
	})
	t.Run("badger", func(t *testing.T) {
		dir := t.TempDir()
		d, err := drivers.NewBadgerDBDriver(dir)
		if err != nil {
			t.Fatal(err)
		}
		checkInitialization(t, d)
		d, err = drivers.NewBadgerDBDriver(dir)
		if err != nil {
			t.Fatal(err)
		}
		c := cache.NewCache(d)
		defer c.Close()
		ch, err := c.Chunk("race", 60)
		if err != nil {
			t.Fatal(err)
		}
		if value, ok := ch.GetRaw([]byte("a")); !ok || string(value) != "one" {
			t.Fatalf("reopened winner = %q, %t", value, ok)
		}
		if _, ok := ch.GetRaw([]byte("b")); ok {
			t.Fatal("failed write persisted")
		}
		if err := c.Clear(); err != nil {
			t.Fatal(err)
		}
		ch.SetRaw([]byte("a"), []byte("stale"))
		if err := ch.SaveChanges(); !errors.Is(err, cache.ErrChunkConflict) {
			t.Fatalf("save after Clear: %v", err)
		}
	})
}

func checkInitialization(t *testing.T, driver cache.CacheDriver) {
	t.Helper()
	d := &barrierDriver{CacheDriver: driver, barrier: make(chan struct{}), enabled: true}
	c := cache.NewCache(d)
	defer c.Close()
	type result struct {
		chunk *cache.Chunk
		err   error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() { ch, err := c.Chunk("race", 60); results <- result{ch, err} }()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil {
		t.Fatalf("open: %v %v", a.err, b.err)
	}
	// Disable the test barrier for sequential commits.
	d.mu.Lock()
	d.enabled = false
	d.mu.Unlock()
	a.chunk.SetRaw([]byte("a"), []byte("one"))
	if err := a.chunk.SaveChanges(); err != nil {
		t.Fatal(err)
	}
	b.chunk.SetRaw([]byte("b"), []byte("two"))
	if err := b.chunk.SaveChanges(); !errors.Is(err, cache.ErrChunkConflict) {
		t.Fatalf("stale snapshot: %v", err)
	}
}

type failingSwap struct {
	cache.CacheDriver
	err error
}

func (d *failingSwap) CompareAndSwap(key, expected, value []byte, ttl int) (bool, error) {
	if d.err != nil {
		return false, d.err
	}
	return d.CacheDriver.CompareAndSwap(key, expected, value, ttl)
}

func TestChunkCommitFailureLeavesStoredSnapshotUnchanged(t *testing.T) {
	d := &failingSwap{CacheDriver: drivers.NewFreeCacheDriver(freecache.NewCache(1 << 20))}
	c := cache.NewCache(d)
	defer c.Close()
	ch, err := c.Chunk("failure", 60)
	if err != nil {
		t.Fatal(err)
	}
	ch.SetRaw([]byte("key"), []byte("value"))
	failure := errors.New("storage failed")
	d.err = failure
	if err := ch.SaveChanges(); !errors.Is(err, failure) {
		t.Fatalf("save: %v", err)
	}
	d.err = nil
	unchanged, err := c.Chunk("failure", 60)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := unchanged.GetRaw([]byte("key")); ok {
		t.Fatal("failed commit was published")
	}
	if err := ch.SaveChanges(); err != nil {
		t.Fatalf("retry: %v", err)
	}
	reopened, err := c.Chunk("failure", 60)
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := reopened.GetRaw([]byte("key")); !ok || string(b) != "value" {
		t.Fatalf("retry value %q, %v", b, ok)
	}
}

func TestChunkDeleteAndRecreateInvalidatesOldSnapshot(t *testing.T) {
	c := cache.NewCache(drivers.NewFreeCacheDriver(freecache.NewCache(1 << 20)))
	defer c.Close()
	old, err := c.Chunk("delete", 60)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteChunk("delete"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Chunk("delete", 60); err != nil {
		t.Fatal(err)
	}
	old.SetRaw([]byte("stale"), []byte("value"))
	if err := old.SaveChanges(); !errors.Is(err, cache.ErrChunkConflict) {
		t.Fatalf("stale save: %v", err)
	}
}

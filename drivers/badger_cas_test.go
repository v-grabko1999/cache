package drivers

import (
	"bytes"
	"sync"
	"testing"
	"time"

	"github.com/dgraph-io/badger/v4"
)

func TestBadgerAtomicSwapAndGCClose(t *testing.T) {
	db, err := badger.Open(badger.DefaultOptions("").WithInMemory(true).WithLogger(nil))
	if err != nil {
		t.Fatal(err)
	}
	d := &BadgerDBDriver{db: db, stop: make(chan struct{}), done: make(chan struct{})}
	started := make(chan struct{})
	var once sync.Once
	go gcLoop(d.stop, d.done, time.Millisecond, func() { once.Do(func() { close(started) }); _ = runVlogGC(db, 0.5) })
	defer d.Close()
	if ok, err := d.CompareAndSwap([]byte("key"), nil, []byte("initial"), 0); err != nil || !ok {
		t.Fatalf("initialize %v %v", ok, err)
	}
	if ok, err := d.CompareAndSwap([]byte("key"), nil, []byte("overwrite"), 0); err != nil || ok {
		t.Fatalf("second init %v %v", ok, err)
	}
	type result struct {
		ok  bool
		err error
	}
	results := make(chan result, 2)
	start := make(chan struct{})
	for _, value := range []string{"one", "two"} {
		go func(value string) {
			<-start
			ok, err := d.CompareAndSwap([]byte("key"), []byte("initial"), []byte(value), 0)
			results <- result{ok, err}
		}(value)
	}
	close(start)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.ok == b.ok {
		t.Fatalf("concurrent swap %+v %+v", a, b)
	}
	value, found, err := d.Get([]byte("key"))
	if err != nil || !found || (!bytes.Equal(value, []byte("one")) && !bytes.Equal(value, []byte("two"))) {
		t.Fatalf("stored %q %v %v", value, found, err)
	}
	if err := d.Del([]byte("key")); err != nil {
		t.Fatal(err)
	}
	if ok, err := d.CompareAndSwap([]byte("key"), value, []byte("stale"), 0); err != nil || ok {
		t.Fatalf("stale swap %v %v", ok, err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("GC did not start")
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-d.done:
	default:
		t.Fatal("Close returned before GC stopped")
	}
	if err := d.Close(); err != nil {
		t.Fatalf("repeated Close: %v", err)
	}
}

func TestBadgerCASExpiration(t *testing.T) {
	db, err := badger.Open(badger.DefaultOptions("").WithInMemory(true).WithLogger(nil))
	if err != nil {
		t.Fatal(err)
	}
	d := &BadgerDBDriver{db: db, stop: make(chan struct{}), done: make(chan struct{})}
	go gcLoop(d.stop, d.done, time.Hour, func() {})
	defer d.Close()
	key := []byte("ttl")
	if ok, err := d.CompareAndSwap(key, nil, []byte("old"), 1); err != nil || !ok {
		t.Fatalf("initialize %v %v", ok, err)
	}
	deadline := time.After(3 * time.Second)
	for {
		_, exists, err := d.Get(key)
		if err != nil {
			t.Fatal(err)
		}
		if !exists {
			break
		}
		select {
		case <-deadline:
			t.Fatal("key did not expire")
		case <-time.After(20 * time.Millisecond):
		}
	}
	if ok, err := d.CompareAndSwap(key, []byte("old"), []byte("stale"), 0); err != nil || ok {
		t.Fatalf("expired swap %v %v", ok, err)
	}
	if ok, err := d.CompareAndSwap(key, nil, []byte("new"), 0); err != nil || !ok {
		t.Fatalf("recreate %v %v", ok, err)
	}
}

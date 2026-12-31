package drivers

import (
	"sync"
	"testing"
	"time"
)

func TestGCLoopStopsAndWaitsForCurrentRun(t *testing.T) {
	stop, done := make(chan struct{}), make(chan struct{})
	started, finish := make(chan struct{}), make(chan struct{})
	var once sync.Once
	go gcLoop(stop, done, time.Millisecond, func() { once.Do(func() { close(started) }); <-finish })
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("GC did not start")
	}
	close(stop)
	select {
	case <-done:
		t.Fatal("GC stopped before current run finished")
	default:
	}
	close(finish)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("GC did not stop")
	}
}

package queue

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLimit(t *testing.T) {
	q := New(2)
	if !q.Reserve() || !q.Reserve() || q.Reserve() {
		t.Fatal("limit of 2 not enforced")
	}
	q.Fill("a")
	q.Release()
	if !q.Reserve() {
		t.Error("released place not reusable")
	}
	q.Push("accepted work bypasses the limit")
}

func TestWorkersAreBounded(t *testing.T) {
	q := New(100)
	const jobs, workers = 20, 3
	for range jobs {
		q.Push("x")
	}
	var running, peak atomic.Int32
	var done sync.WaitGroup
	done.Add(jobs)
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() {
		q.Run(ctx, workers, func(context.Context, string) {
			n := running.Add(1)
			for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
			}
			time.Sleep(5 * time.Millisecond)
			running.Add(-1)
			done.Done()
		})
		close(finished)
	}()
	done.Wait()
	cancel()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
	if peak.Load() > workers {
		t.Errorf("peak concurrency %d, want at most %d", peak.Load(), workers)
	}
}

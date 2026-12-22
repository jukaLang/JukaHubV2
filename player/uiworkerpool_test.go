package main

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestUIWorkerPoolCoalescing(t *testing.T) {
	pool := newUIWorkerPool(2, 4)
	defer pool.Close()

	var count atomic.Int32
	started := make(chan struct{}, 2)
	block := make(chan struct{})

	// First submission runs.
	ok1 := pool.Submit("key1", func(ctx context.Context) {
		count.Add(1)
		started <- struct{}{}
		<-block
	})
	if !ok1 {
		t.Fatal("first submit failed")
	}

	// Second submission with same key is coalesced.
	ok2 := pool.Submit("key1", func(ctx context.Context) {
		count.Add(1)
	})
	if ok2 {
		t.Fatal("duplicate key should be coalesced")
	}

	// Unblock.
	close(block)
	<-started
	time.Sleep(50 * time.Millisecond)

	if got := count.Load(); got != 1 {
		t.Fatalf("coalescing: ran %d times, want 1", got)
	}
}

func TestUIWorkerPoolBackpressure(t *testing.T) {
	pool := newUIWorkerPool(1, 1)
	defer pool.Close()

	block := make(chan struct{})
	started := make(chan struct{})

	// Fill the single worker and queue.
	pool.Submit("a", func(ctx context.Context) {
		started <- struct{}{}
		<-block
	})
	// Wait for worker to start.
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}

	// Fill the queue (capacity 1).
	pool.Submit("filler", func(ctx context.Context) {})
	// Queue is full (capacity 1, worker busy). Next submit should fail.
	ok := pool.Submit("b", func(ctx context.Context) {})
	if ok {
		t.Fatal("backpressure not applied")
	}

	close(block)
	time.Sleep(50 * time.Millisecond)
}

func TestUIWorkerPoolDifferentKeys(t *testing.T) {
	pool := newUIWorkerPool(2, 8)
	defer pool.Close()

	var count atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		key := "key" + string(rune('a'+i))
		pool.Submit(key, func(ctx context.Context) {
			count.Add(1)
			wg.Done()
		})
	}
	wg.Wait()
	if got := count.Load(); got != 4 {
		t.Fatalf("different keys: ran %d, want 4", got)
	}
}

func TestUIWorkerPoolPending(t *testing.T) {
	pool := newUIWorkerPool(1, 4)
	defer pool.Close()

	block := make(chan struct{})
	started := make(chan struct{})

	pool.Submit("x", func(ctx context.Context) {
		started <- struct{}{}
		<-block
	})
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("worker did not start")
	}

	// Submit more; they queue up.
	pool.Submit("y", func(ctx context.Context) {})
	pool.Submit("z", func(ctx context.Context) {})

	if got := pool.Pending(); got < 1 {
		t.Fatalf("pending: got %d, want >=1", got)
	}

	close(block)
	time.Sleep(100 * time.Millisecond)
}

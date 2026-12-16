package asyncfallback

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunnerBoundsConcurrencyRecoversPanicAndEnforcesTimeout(t *testing.T) {
	var (
		active        atomic.Int32
		maxSeen       atomic.Int32
		errorRecorded atomic.Int32
		panicRecorded atomic.Int32
		timedOut      atomic.Int32
	)
	runner := New(Options{
		MaxConcurrency: 2,
		QueueSize:      16,
		Timeout:        80 * time.Millisecond,
		OnError: func(string, error) {
			errorRecorded.Add(1)
		},
		OnPanic: func(string, any, []byte) {
			panicRecorded.Add(1)
		},
	})

	for i := 0; i < 6; i++ {
		if !runner.Submit("work", func(ctx context.Context) error {
			cur := active.Add(1)
			for {
				prev := maxSeen.Load()
				if cur <= prev || maxSeen.CompareAndSwap(prev, cur) {
					break
				}
			}
			time.Sleep(15 * time.Millisecond)
			active.Add(-1)
			return nil
		}) {
			t.Fatal("expected submit to succeed")
		}
	}

	runner.Submit("err", func(ctx context.Context) error {
		return errors.New("boom")
	})
	runner.Submit("panic", func(ctx context.Context) error {
		panic("unexpected panic")
	})
	runner.Submit("timeout", func(ctx context.Context) error {
		<-ctx.Done()
		timedOut.Add(1)
		return ctx.Err()
	})

	runner.Wait()

	if maxSeen.Load() > 2 {
		t.Fatalf("concurrency exceeded cap: max=%d", maxSeen.Load())
	}
	if errorRecorded.Load() != 2 { // "err" + "timeout"
		t.Fatalf("expected 2 errors, got %d", errorRecorded.Load())
	}
	if panicRecorded.Load() != 1 {
		t.Fatalf("expected 1 panic recovered, got %d", panicRecorded.Load())
	}
	if timedOut.Load() != 1 {
		t.Fatalf("expected timeout context cancellation, got %d", timedOut.Load())
	}
}

func TestRunnerDropsNonBlockingWhenQueueFull(t *testing.T) {
	block := make(chan struct{})
	var dropped atomic.Int32
	runner := New(Options{
		MaxConcurrency: 1,
		QueueSize:      1,
		Timeout:        time.Second,
		OnDrop: func(string) {
			dropped.Add(1)
		},
	})

	runner.Submit("hold-worker", func(ctx context.Context) error {
		<-block
		return nil
	})
	// Wait briefly until worker grabs the first task.
	time.Sleep(15 * time.Millisecond)
	runner.Submit("fill-queue", func(ctx context.Context) error { return nil })
	ok := runner.Submit("overflow", func(ctx context.Context) error { return nil })
	close(block)
	runner.Wait()

	if ok {
		t.Fatal("expected overflow task to be dropped without blocking")
	}
	if dropped.Load() != 1 {
		t.Fatalf("expected 1 drop callback, got %d", dropped.Load())
	}
}

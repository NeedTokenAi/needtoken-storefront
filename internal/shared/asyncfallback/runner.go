package asyncfallback

import (
	"context"
	"runtime/debug"
	"sync"
	"time"
)

const (
	defaultMaxConcurrency = 4
	defaultQueueSize      = 128
	defaultTimeout        = 10 * time.Second
)

// Options configures a bounded background fallback runner for queue-disabled deployments.
type Options struct {
	MaxConcurrency int
	QueueSize      int
	Timeout        time.Duration
	OnError        func(name string, err error)
	OnPanic        func(name string, recovered any, stack []byte)
	OnDrop         func(name string)
}

type taskItem struct {
	name string
	fn   func(ctx context.Context) error
}

// Runner executes best-effort fallback tasks asynchronously with bounded concurrency,
// bounded queueing (never blocking HTTP/webhook callers), per-task timeout, and panic recovery.
type Runner struct {
	maxConcurrency int
	timeout        time.Duration
	onError        func(name string, err error)
	onPanic        func(name string, recovered any, stack []byte)
	onDrop         func(name string)

	startOnce sync.Once
	tasks     chan taskItem
	inflight  sync.WaitGroup
}

// New creates a Runner with safe defaults.
func New(opts Options) *Runner {
	maxConcurrency := opts.MaxConcurrency
	if maxConcurrency <= 0 {
		maxConcurrency = defaultMaxConcurrency
	}
	queueSize := opts.QueueSize
	if queueSize <= 0 {
		queueSize = defaultQueueSize
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	return &Runner{
		maxConcurrency: maxConcurrency,
		timeout:        timeout,
		onError:        opts.OnError,
		onPanic:        opts.OnPanic,
		onDrop:         opts.OnDrop,
		tasks:          make(chan taskItem, queueSize),
	}
}

func (r *Runner) startWorkers() {
	r.startOnce.Do(func() {
		for i := 0; i < r.maxConcurrency; i++ {
			go r.workerLoop()
		}
	})
}

func (r *Runner) workerLoop() {
	for item := range r.tasks {
		r.runItem(item)
	}
}

func (r *Runner) runItem(item taskItem) {
	defer r.inflight.Done()
	defer func() {
		if recovered := recover(); recovered != nil && r.onPanic != nil {
			r.onPanic(item.name, recovered, debug.Stack())
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	if err := item.fn(ctx); err != nil && r.onError != nil {
		r.onError(item.name, err)
	}
}

// Submit enqueues fn without blocking the caller. Returns false when dropped.
func (r *Runner) Submit(name string, fn func(ctx context.Context) error) bool {
	if r == nil || fn == nil {
		return false
	}
	r.startWorkers()
	r.inflight.Add(1)
	select {
	case r.tasks <- taskItem{name: name, fn: fn}:
		return true
	default:
		r.inflight.Done()
		if r.onDrop != nil {
			r.onDrop(name)
		}
		return false
	}
}

// Wait blocks until all accepted tasks have finished (primarily for deterministic tests).
func (r *Runner) Wait() {
	if r == nil {
		return
	}
	r.inflight.Wait()
}

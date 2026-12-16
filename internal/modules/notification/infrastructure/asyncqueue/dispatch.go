package asyncqueue

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/modules/notification/contract"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/asyncfallback"

	"github.com/hibiken/asynq"
)

// FallbackDispatcher 在无 Redis 队列模式下同步执行通知分发。
type FallbackDispatcher func(ctx context.Context, payload queue.NotificationDispatchPayload) error

type Client struct {
	queue    *queue.Client
	mu       sync.RWMutex
	fallback FallbackDispatcher
	runner   *asyncfallback.Runner
}

func New(client *queue.Client) *Client {
	return &Client{
		queue: client,
		runner: asyncfallback.New(asyncfallback.Options{
			MaxConcurrency: 4,
			QueueSize:      128,
			Timeout:        10 * time.Second,
			OnError: func(name string, err error) {
				logger.Warnw("notification_fallback_dispatch_failed", "task", name, "error", err)
			},
			OnPanic: func(name string, recovered any, stack []byte) {
				logger.Errorw("notification_fallback_dispatch_panic", "task", name, "panic", recovered, "stack", string(stack))
			},
			OnDrop: func(name string) {
				logger.Warnw("notification_fallback_dispatch_dropped", "task", name)
			},
		}),
	}
}

// SetFallbackDispatcher 注册无队列降级时异步调用的分发器（通常为 NotificationService.Dispatch）。
func (c *Client) SetFallbackDispatcher(fn FallbackDispatcher) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.fallback = fn
	c.mu.Unlock()
}

func (c *Client) EnqueueNotificationDispatch(payload queue.NotificationDispatchPayload, maxRetry int) error {
	if c == nil {
		return nil
	}
	if c.queue != nil && c.queue.Enabled() {
		if maxRetry < 0 {
			maxRetry = 0
		}
		return c.queue.EnqueueNotificationDispatch(payload, asynq.MaxRetry(maxRetry))
	}
	c.mu.RLock()
	fallback := c.fallback
	c.mu.RUnlock()
	if fallback == nil || c.runner == nil {
		return nil
	}
	taskName := fmt.Sprintf("notification:%s:%s:%d", payload.EventType, payload.BizType, payload.BizID)
	c.runner.Submit(taskName, func(ctx context.Context) error {
		return fallback(ctx, payload)
	})
	return nil
}

// WaitFallbackIdle 等待无队列异步降级任务排空（仅用于单测断言）。
func (c *Client) WaitFallbackIdle() {
	if c == nil || c.runner == nil {
		return
	}
	c.runner.Wait()
}

var _ contract.DispatchQueue = (*Client)(nil)

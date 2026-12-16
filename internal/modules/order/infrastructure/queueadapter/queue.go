package queueadapter

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/logger"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/asyncfallback"
)

// StatusEmailFallback 在队列未启用时异步执行订单状态邮件发送。
type StatusEmailFallback func(ctx context.Context, payload queue.OrderStatusEmailPayload) error

// Queue 把平台异步队列适配为订单应用端口。
type Queue struct {
	client        *queue.Client
	emailFallback StatusEmailFallback
	emailRunner   *asyncfallback.Runner
}

var _ ordercontract.Queue = (*Queue)(nil)

func New(client *queue.Client) *Queue {
	return &Queue{client: client}
}

// NewWithEmailFallback 创建支持无队列模式受控异步发送状态邮件的订单队列适配器。
func NewWithEmailFallback(client *queue.Client, emailFallback StatusEmailFallback) *Queue {
	var runner *asyncfallback.Runner
	if emailFallback != nil {
		runner = asyncfallback.New(asyncfallback.Options{
			MaxConcurrency: 4,
			QueueSize:      128,
			Timeout:        10 * time.Second,
			OnError: func(name string, err error) {
				logger.Warnw("order_status_email_fallback_failed", "task", name, "error", err)
			},
			OnPanic: func(name string, recovered any, stack []byte) {
				logger.Errorw("order_status_email_fallback_panic", "task", name, "panic", recovered, "stack", string(stack))
			},
			OnDrop: func(name string) {
				logger.Warnw("order_status_email_fallback_dropped", "task", name)
			},
		})
	}
	return &Queue{
		client:        client,
		emailFallback: emailFallback,
		emailRunner:   runner,
	}
}

func (q *Queue) Enabled() bool {
	return q != nil && q.client != nil && q.client.Enabled()
}

func (q *Queue) EnqueueTimeoutCancel(orderID uint, delay time.Duration) error {
	if q == nil || q.client == nil || !q.client.Enabled() {
		return nil
	}
	return q.client.EnqueueOrderTimeoutCancel(queue.OrderTimeoutCancelPayload{OrderID: orderID}, delay)
}

func (q *Queue) EnqueueStatusEmail(orderID uint, status string) error {
	if q == nil {
		return nil
	}
	payload := queue.OrderStatusEmailPayload{
		OrderID: orderID,
		Status:  strings.TrimSpace(status),
	}
	if q.client != nil && q.client.Enabled() {
		return q.client.EnqueueOrderStatusEmail(payload)
	}
	if q.emailFallback == nil || q.emailRunner == nil {
		return nil
	}
	taskName := fmt.Sprintf("order_status_email:%d:%s", payload.OrderID, payload.Status)
	q.emailRunner.Submit(taskName, func(ctx context.Context) error {
		return q.emailFallback(ctx, payload)
	})
	return nil
}

// WaitEmailFallbackIdle 等待无队列邮件降级任务排空（仅用于测试）。
func (q *Queue) WaitEmailFallbackIdle() {
	if q == nil || q.emailRunner == nil {
		return
	}
	q.emailRunner.Wait()
}

package asyncqueue

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/queue"
)

func TestClientFallsBackToBoundedAsyncDispatchWhenQueueDisabled(t *testing.T) {
	client := New(nil)
	got := make(chan queue.NotificationDispatchPayload, 2)
	var panicCount atomic.Int32

	client.SetFallbackDispatcher(func(ctx context.Context, payload queue.NotificationDispatchPayload) error {
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			t.Error("expected fallback dispatch context to carry a timeout deadline")
		}
		if payload.EventType == "panic_event" {
			panicCount.Add(1)
			panic("simulated panic")
		}
		got <- payload
		return nil
	})

	if err := client.EnqueueNotificationDispatch(queue.NotificationDispatchPayload{
		EventType: "panic_event",
		BizType:   "order",
		BizID:     1,
	}, 3); err != nil {
		t.Fatalf("EnqueueNotificationDispatch panic_event: %v", err)
	}
	if err := client.EnqueueNotificationDispatch(queue.NotificationDispatchPayload{
		EventType: "order_paid_success",
		BizType:   "order",
		BizID:     42,
	}, 5); err != nil {
		t.Fatalf("EnqueueNotificationDispatch order_paid_success: %v", err)
	}

	client.WaitFallbackIdle()

	if panicCount.Load() != 1 {
		t.Fatalf("expected panic event to run and recover, count=%d", panicCount.Load())
	}
	select {
	case payload := <-got:
		if payload.EventType != "order_paid_success" || payload.BizID != 42 {
			t.Fatalf("unexpected fallback payload: %+v", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("expected fallback dispatcher to receive order_paid_success")
	}
}

package queueadapter

import (
	"context"
	"testing"
	"time"

	"github.com/dujiao-next/internal/queue"
)

func TestOrderQueueFallsBackToAsyncEmailWhenQueueDisabled(t *testing.T) {
	got := make(chan queue.OrderStatusEmailPayload, 1)
	q := NewWithEmailFallback(nil, func(ctx context.Context, payload queue.OrderStatusEmailPayload) error {
		if _, ok := ctx.Deadline(); !ok {
			t.Error("expected timeout deadline on fallback email context")
		}
		got <- payload
		return nil
	})
	if q.Enabled() {
		t.Fatal("expected Enabled() to remain false when queue client is nil")
	}
	if err := q.EnqueueStatusEmail(99, "paid"); err != nil {
		t.Fatalf("EnqueueStatusEmail: %v", err)
	}
	q.WaitEmailFallbackIdle()
	select {
	case payload := <-got:
		if payload.OrderID != 99 || payload.Status != "paid" {
			t.Fatalf("unexpected email payload: %+v", payload)
		}
	case <-time.After(time.Second):
		t.Fatal("expected async fallback email to be dispatched")
	}
}

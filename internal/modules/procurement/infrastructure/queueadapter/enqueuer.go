package queueadapter

import (
	"reflect"
	"time"

	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	"github.com/dujiao-next/internal/queue"

	"github.com/hibiken/asynq"
)

type Client interface {
	Enabled() bool
	EnqueueProcurementSubmit(payload queue.ProcurementSubmitPayload, opts ...asynq.Option) error
	EnqueueProcurementPollStatus(payload queue.ProcurementPollStatusPayload, delay time.Duration) error
}

type Enqueuer struct{ client Client }

var _ procurementcontract.Enqueuer = (*Enqueuer)(nil)

func isClientAvailable(client Client) bool {
	if client == nil {
		return false
	}
	v := reflect.ValueOf(client)
	switch v.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		if v.IsNil() {
			return false
		}
	}
	return client.Enabled()
}

func New(client Client) procurementcontract.Enqueuer {
	if !isClientAvailable(client) {
		return nil
	}
	return &Enqueuer{client: client}
}

func (e *Enqueuer) EnqueueSubmit(orderID uint, delay time.Duration) error {
	if e == nil || !isClientAvailable(e.client) {
		return procurementcontract.ErrQueueDisabled
	}
	if delay > 0 {
		return e.client.EnqueueProcurementSubmit(queue.ProcurementSubmitPayload{ProcurementOrderID: orderID}, asynq.ProcessIn(delay))
	}
	return e.client.EnqueueProcurementSubmit(queue.ProcurementSubmitPayload{ProcurementOrderID: orderID})
}

func (e *Enqueuer) EnqueuePoll(orderID uint, delay time.Duration) error {
	if e == nil || !isClientAvailable(e.client) {
		return procurementcontract.ErrQueueDisabled
	}
	return e.client.EnqueueProcurementPollStatus(queue.ProcurementPollStatusPayload{ProcurementOrderID: orderID}, delay)
}

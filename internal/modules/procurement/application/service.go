package application

import (
	"time"

	"github.com/dujiao-next/internal/logger"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	"github.com/dujiao-next/internal/shared/asyncfallback"
)

type Options struct {
	Repository                procurementcontract.Repository
	Orders                    procurementcontract.OrderRepository
	ProductMappings           procurementcontract.ProductMappingReader
	SKUMappings               procurementcontract.SKUMappingReader
	Connections               procurementcontract.ConnectionProvider
	Queue                     procurementcontract.Enqueuer
	OrderLifecycle            procurementcontract.OrderLifecycle
	DownstreamCallback        procurementcontract.DownstreamCallbackEnqueuer
	BotNotifier               procurementcontract.BotFulfillmentNotifier
	Notifications             procurementcontract.FailureNotifier
	PaymentGuard              procurementcontract.PaymentEnvironmentGuard
	EnableAsyncSubmitFallback bool
}

type Service struct {
	procRepo                  procurementcontract.Repository
	orderRepo                 procurementcontract.OrderRepository
	mappingRepo               procurementcontract.ProductMappingReader
	skuMapRepo                procurementcontract.SKUMappingReader
	connections               procurementcontract.ConnectionProvider
	queue                     procurementcontract.Enqueuer
	orderLifecycle            procurementcontract.OrderLifecycle
	downstreamCallback        procurementcontract.DownstreamCallbackEnqueuer
	botNotifier               procurementcontract.BotFulfillmentNotifier
	notifications             procurementcontract.FailureNotifier
	paymentGuard              procurementcontract.PaymentEnvironmentGuard
	enableAsyncSubmitFallback bool
	fallbackSubmitRunner      *asyncfallback.Runner
}

var _ procurementcontract.UseCase = (*Service)(nil)

func NewService(options Options) *Service {
	var runner *asyncfallback.Runner
	if options.EnableAsyncSubmitFallback {
		runner = asyncfallback.New(asyncfallback.Options{
			MaxConcurrency: 4,
			QueueSize:      128,
			Timeout:        35 * time.Second,
			OnError: func(name string, err error) {
				logger.Warnw("procurement_async_submit_fallback_failed", "task", name, "error", err)
			},
			OnPanic: func(name string, recovered any, stack []byte) {
				logger.Errorw("procurement_async_submit_fallback_panic", "task", name, "panic", recovered, "stack", string(stack))
			},
			OnDrop: func(name string) {
				logger.Warnw("procurement_async_submit_fallback_dropped", "task", name)
			},
		})
	}
	return &Service{
		procRepo: options.Repository, orderRepo: options.Orders,
		mappingRepo: options.ProductMappings, skuMapRepo: options.SKUMappings,
		connections: options.Connections, queue: options.Queue,
		orderLifecycle: options.OrderLifecycle, downstreamCallback: options.DownstreamCallback,
		botNotifier: options.BotNotifier, notifications: options.Notifications,
		paymentGuard:              options.PaymentGuard,
		enableAsyncSubmitFallback: options.EnableAsyncSubmitFallback,
		fallbackSubmitRunner:      runner,
	}
}

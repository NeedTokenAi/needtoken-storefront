package app

import (
	"errors"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/app/httpserver"
	"github.com/dujiao-next/internal/app/jobs"
	jobconsumer "github.com/dujiao-next/internal/app/jobs/consumer"
	"github.com/dujiao-next/internal/config"
	fulfillmentapp "github.com/dujiao-next/internal/modules/fulfillment/application"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	"github.com/dujiao-next/internal/workflows/paidfulfillment"
)

// BuildRunner 构建服务运行器
func BuildRunner(cfg *config.Config, mode string) (*Runner, error) {
	if cfg == nil {
		return nil, errors.New("config is nil")
	}

	dependencies, err := container.NewContainer(cfg)
	if err != nil {
		return nil, err
	}

	var services []Service

	// 初始化 HTTP 服务
	if mode == ModeAll || mode == ModeAPI {
		engine := httpserver.SetupRouter(cfg, dependencies)
		addr := cfg.Server.Host + ":" + cfg.Server.Port
		httpService := NewHTTPService(addr, engine)
		services = append(services, httpService)
	}

	// 初始化 Worker 服务
	if mode == ModeWorker && !cfg.Queue.Enabled {
		return nil, errors.New("queue disabled")
	}
	if cfg.Queue.Enabled && (mode == ModeAll || mode == ModeWorker) {
		consumer := jobconsumer.New(dependencies)
		workerService, err := jobs.NewService(&cfg.Queue, consumer)
		if err != nil {
			return nil, err
		}
		services = append(services, workerService)
	}

	// 如果没有服务被启动（例如模式错误或配置导致都没起），应该报错或至少打日志
	if len(services) == 0 {
		return nil, errors.New("no services initialized (check mode and config)")
	}

	paidRecovery := paidfulfillment.New(dependencies.PaymentStore, dependencies.ProcurementOrderService, dependencies.PaymentService)
	if autoScanner, ok := dependencies.OrderStore.(paidfulfillment.AutoFulfillOrderScanner); ok && dependencies.FulfillmentService != nil {
		paidRecovery.WithAutoFulfillFallback(autoScanner, autoFulfillRecoverer{fulfillments: dependencies.FulfillmentService})
	}
	services = append(services, &paidFulfillmentService{payments: paidRecovery})
	if !cfg.Queue.Enabled {
		services = append(services, newQueueFallbackService(dependencies))
	}
	if dependencies.WalletService != nil {
		services = append(services, &unifiedWalletRecoveryService{wallets: dependencies.WalletService})
	}
	if dependencies.RadarSubscriptionService != nil {
		services = append(services, &radarNotifyService{poller: dependencies.RadarSubscriptionService})
	}
	return NewRunner(services...), nil
}

type autoFulfillRecoverer struct {
	fulfillments *fulfillmentapp.Service
}

func (a autoFulfillRecoverer) AutoFulfill(orderID uint) error {
	if a.fulfillments == nil || orderID == 0 {
		return nil
	}
	_, err := a.fulfillments.CreateAuto(orderID)
	if err == nil ||
		errors.Is(err, fulfillmentapp.ErrFulfillmentExists) ||
		errors.Is(err, fulfillmentapp.ErrFulfillmentNotAuto) ||
		errors.Is(err, orderapp.ErrOrderStatusInvalid) ||
		errors.Is(err, orderapp.ErrOrderNotFound) {
		return nil
	}
	return err
}

// Run 应用启动入口
func Run(opts Options) error {
	opts = normalizeOptions(opts)
	if opts.Config == nil {
		return errors.New("config is nil")
	}

	runner, err := BuildRunner(opts.Config, opts.Mode)
	if err != nil {
		return err
	}

	addr := opts.Config.Server.Host + ":" + opts.Config.Server.Port
	opts.Logger.Infow("app_start", "addr", addr, "mode", opts.Mode)
	return RunWithOptions(runner, opts)
}

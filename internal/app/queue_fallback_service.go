package app

import (
	"context"
	"errors"
	"runtime/debug"
	"time"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/logger"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
)

const (
	queueFallbackDefaultStartupDelay   = 10 * time.Second
	queueFallbackDefaultMinuteInterval = 1 * time.Minute
	queueFallbackDefaultStockInterval  = 5 * time.Minute
	queueFallbackDefaultPollInterval   = 15 * time.Minute
	queueFallbackDefaultBatchLimit     = 50
)

type fallbackExpiredOrderScanner interface {
	ListExpiredPendingParentOrderIDs(now time.Time, limit int) ([]uint, error)
}

type fallbackOrderCanceler interface {
	CancelExpiredOrder(orderID uint) (*orderdomain.Order, error)
}

type fallbackExpiredRechargeScanner interface {
	ListExpiredPendingRechargePaymentIDs(cutoff time.Time, limit int) ([]uint, error)
}

type fallbackRechargeExpirer interface {
	ExpireWalletRechargePayment(paymentID uint) (*paymentdomain.Payment, error)
}

type fallbackProcurementScanner interface {
	ListRetryableOrderIDs(now time.Time, limit int) ([]uint, error)
	ListAcceptedOrderIDs(limit int) ([]uint, error)
}

type fallbackProcurementRunner interface {
	SubmitToUpstream(procurementOrderID uint) error
	PollUpstreamStatus(procurementOrderID uint) error
}

type fallbackStockSyncer interface {
	SyncAllStock(cfg settingsintegration.UpstreamSyncConfig) error
}

type fallbackAffiliateConfirmer interface {
	ConfirmDueCommissions(now time.Time) error
}

type fallbackResellerLedgerConfirmer interface {
	ConfirmDueLedgerEntries(now time.Time) (int64, error)
}

type queueFallbackOptions struct {
	expiredOrders        fallbackExpiredOrderScanner
	orderCanceler        fallbackOrderCanceler
	expiredRecharges     fallbackExpiredRechargeScanner
	rechargeExpirer      fallbackRechargeExpirer
	procurements         fallbackProcurementScanner
	procurementRunner    fallbackProcurementRunner
	stockSyncer          fallbackStockSyncer
	affiliateConfirmer   fallbackAffiliateConfirmer
	resellerConfirmer    fallbackResellerLedgerConfirmer
	settings             *settingsapp.Service
	defaultExpireMinutes int
	defaultStockInterval string
	startupDelay         time.Duration
	minuteInterval       time.Duration
	stockSyncInterval    time.Duration
	periodicPollInterval time.Duration
	batchLimit           int
	now                  func() time.Time
}

// queueFallbackService runs lightweight database-driven periodic reconciliation
// when Redis/Asynq queues are disabled (!cfg.Queue.Enabled).
// Every scan loads only IDs outside transactions and processes each record
// idempotently so SQLite MaxOpenConns=1 and PostgreSQL both stay safe.
type queueFallbackService struct {
	opts queueFallbackOptions
}

func newQueueFallbackService(deps *container.Container) *queueFallbackService {
	if deps == nil {
		return &queueFallbackService{}
	}
	var expiredOrders fallbackExpiredOrderScanner
	if scanner, ok := deps.OrderStore.(fallbackExpiredOrderScanner); ok {
		expiredOrders = scanner
	}
	var expiredRecharges fallbackExpiredRechargeScanner
	if deps.WalletRepo != nil {
		expiredRecharges = deps.WalletRepo
	}
	var procurements fallbackProcurementScanner
	if deps.ProcurementOrderRepo != nil {
		procurements = deps.ProcurementOrderRepo
	}
	var orderCanceler fallbackOrderCanceler
	if deps.OrderService != nil {
		orderCanceler = deps.OrderService
	}
	var rechargeExpirer fallbackRechargeExpirer
	if deps.PaymentService != nil {
		rechargeExpirer = deps.PaymentService
	}
	var procRunner fallbackProcurementRunner
	if deps.ProcurementOrderService != nil {
		procRunner = deps.ProcurementOrderService
	}
	var stockSyncer fallbackStockSyncer
	if deps.ProductMappingService != nil {
		stockSyncer = deps.ProductMappingService
	}
	var affiliateConfirmer fallbackAffiliateConfirmer
	if deps.AffiliateService != nil {
		affiliateConfirmer = deps.AffiliateService
	}
	var resellerConfirmer fallbackResellerLedgerConfirmer
	if deps.ResellerAccountingLedger != nil {
		resellerConfirmer = deps.ResellerAccountingLedger
	}

	defaultExpireMinutes := 0
	defaultStockInterval := "5m"
	if deps.Config != nil {
		defaultExpireMinutes = deps.Config.Order.PaymentExpireMinutes
		if deps.Config.Queue.UpstreamSyncInterval != "" {
			defaultStockInterval = deps.Config.Queue.UpstreamSyncInterval
		}
	}

	return newQueueFallbackServiceWithOptions(queueFallbackOptions{
		expiredOrders:        expiredOrders,
		orderCanceler:        orderCanceler,
		expiredRecharges:     expiredRecharges,
		rechargeExpirer:      rechargeExpirer,
		procurements:         procurements,
		procurementRunner:    procRunner,
		stockSyncer:          stockSyncer,
		affiliateConfirmer:   affiliateConfirmer,
		resellerConfirmer:    resellerConfirmer,
		settings:             deps.SettingService,
		defaultExpireMinutes: defaultExpireMinutes,
		defaultStockInterval: defaultStockInterval,
	})
}

func newQueueFallbackServiceWithOptions(opts queueFallbackOptions) *queueFallbackService {
	if opts.startupDelay == 0 {
		opts.startupDelay = queueFallbackDefaultStartupDelay
	}
	if opts.minuteInterval <= 0 {
		opts.minuteInterval = queueFallbackDefaultMinuteInterval
	}
	if opts.stockSyncInterval <= 0 {
		opts.stockSyncInterval = queueFallbackDefaultStockInterval
	}
	if opts.periodicPollInterval <= 0 {
		opts.periodicPollInterval = queueFallbackDefaultPollInterval
	}
	if opts.batchLimit <= 0 {
		opts.batchLimit = queueFallbackDefaultBatchLimit
	}
	if opts.defaultStockInterval == "" {
		opts.defaultStockInterval = "5m"
	}
	if opts.now == nil {
		opts.now = time.Now
	}
	return &queueFallbackService{opts: opts}
}

func (*queueFallbackService) Name() string { return "queue-fallback-reconciler" }

func (s *queueFallbackService) Start(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if s.opts.startupDelay > 0 {
		timer := time.NewTimer(s.opts.startupDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}

	// 启动后立即执行一轮高频补偿，避免容器重启后积压的待关单/待采购单继续空等。
	s.runMinuteTick(ctx)

	minuteTicker := time.NewTicker(s.opts.minuteInterval)
	stockTicker := time.NewTicker(s.opts.stockSyncInterval)
	pollTicker := time.NewTicker(s.opts.periodicPollInterval)
	defer minuteTicker.Stop()
	defer stockTicker.Stop()
	defer pollTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-minuteTicker.C:
			s.runMinuteTick(ctx)
		case <-stockTicker.C:
			s.runStockSyncTick(ctx)
		case <-pollTicker.C:
			s.runPeriodicPollTick(ctx)
		}
	}
}

func (*queueFallbackService) Stop(context.Context) error { return nil }

func (s *queueFallbackService) runMinuteTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	s.runSafe("cancel_expired_orders", func() {
		s.cancelExpiredOrders(ctx)
	})
	if ctx.Err() != nil {
		return
	}
	s.runSafe("expire_wallet_recharges", func() {
		s.expireWalletRecharges(ctx)
	})
	if ctx.Err() != nil {
		return
	}
	s.runSafe("submit_pending_procurements", func() {
		s.submitPendingProcurements(ctx)
	})
}

func (s *queueFallbackService) runStockSyncTick(ctx context.Context) {
	if ctx.Err() != nil || s.opts.stockSyncer == nil {
		return
	}
	s.runSafe("upstream_sync_stock", func() {
		cfg := settingsintegration.DefaultUpstreamSyncConfig()
		if s.opts.settings != nil {
			if loaded, err := s.opts.settings.GetUpstreamSyncConfig(s.opts.defaultStockInterval); err == nil {
				cfg = loaded
			} else {
				logger.Warnw("queue_fallback_load_upstream_sync_config_failed", "error", err)
			}
		}
		if err := s.opts.stockSyncer.SyncAllStock(cfg); err != nil {
			logger.Warnw("queue_fallback_upstream_sync_stock_failed", "error", err)
		}
	})
}

func (s *queueFallbackService) runPeriodicPollTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	s.runSafe("poll_accepted_procurements", func() {
		s.pollAcceptedProcurements(ctx)
	})
	if ctx.Err() != nil {
		return
	}
	s.runSafe("confirm_due_commissions", func() {
		if s.opts.affiliateConfirmer == nil {
			return
		}
		if err := s.opts.affiliateConfirmer.ConfirmDueCommissions(s.opts.now()); err != nil {
			logger.Warnw("queue_fallback_affiliate_confirm_failed", "error", err)
		}
	})
	if ctx.Err() != nil {
		return
	}
	s.runSafe("confirm_due_reseller_ledger", func() {
		if s.opts.resellerConfirmer == nil {
			return
		}
		if _, err := s.opts.resellerConfirmer.ConfirmDueLedgerEntries(s.opts.now()); err != nil {
			logger.Warnw("queue_fallback_reseller_confirm_ledger_failed", "error", err)
		}
	})
}

func (s *queueFallbackService) cancelExpiredOrders(ctx context.Context) {
	if s.opts.expiredOrders == nil || s.opts.orderCanceler == nil {
		return
	}
	ids, err := s.opts.expiredOrders.ListExpiredPendingParentOrderIDs(s.opts.now(), s.opts.batchLimit)
	if err != nil {
		logger.Warnw("queue_fallback_list_expired_orders_failed", "error", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.opts.orderCanceler.CancelExpiredOrder(id); err != nil {
			if errors.Is(err, orderapp.ErrOrderNotFound) {
				continue
			}
			logger.Warnw("queue_fallback_cancel_expired_order_failed", "order_id", id, "error", err)
		}
	}
}

func (s *queueFallbackService) expireWalletRecharges(ctx context.Context) {
	if s.opts.expiredRecharges == nil || s.opts.rechargeExpirer == nil {
		return
	}
	expireMinutes := orderapp.ResolvePaymentExpireMinutes(s.opts.settings, s.opts.defaultExpireMinutes)
	cutoff := s.opts.now().Add(-time.Duration(expireMinutes) * time.Minute)
	paymentIDs, err := s.opts.expiredRecharges.ListExpiredPendingRechargePaymentIDs(cutoff, s.opts.batchLimit)
	if err != nil {
		logger.Warnw("queue_fallback_list_expired_recharges_failed", "error", err)
		return
	}
	for _, paymentID := range paymentIDs {
		if ctx.Err() != nil {
			return
		}
		if _, err := s.opts.rechargeExpirer.ExpireWalletRechargePayment(paymentID); err != nil {
			if errors.Is(err, paymentapp.ErrPaymentNotFound) || errors.Is(err, walletcontract.ErrRechargeNotFound) {
				continue
			}
			logger.Warnw("queue_fallback_expire_wallet_recharge_failed", "payment_id", paymentID, "error", err)
		}
	}
}

func (s *queueFallbackService) submitPendingProcurements(ctx context.Context) {
	if s.opts.procurements == nil || s.opts.procurementRunner == nil {
		return
	}
	ids, err := s.opts.procurements.ListRetryableOrderIDs(s.opts.now(), s.opts.batchLimit)
	if err != nil {
		logger.Warnw("queue_fallback_list_retryable_procurements_failed", "error", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := s.opts.procurementRunner.SubmitToUpstream(id); err != nil {
			if errors.Is(err, procurementcontract.ErrNotFound) || errors.Is(err, procurementcontract.ErrStatusInvalid) {
				continue
			}
			logger.Warnw("queue_fallback_procurement_submit_failed", "procurement_order_id", id, "error", err)
		}
	}
}

func (s *queueFallbackService) pollAcceptedProcurements(ctx context.Context) {
	if s.opts.procurements == nil || s.opts.procurementRunner == nil {
		return
	}
	ids, err := s.opts.procurements.ListAcceptedOrderIDs(s.opts.batchLimit)
	if err != nil {
		logger.Warnw("queue_fallback_list_accepted_procurements_failed", "error", err)
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		if err := s.opts.procurementRunner.PollUpstreamStatus(id); err != nil {
			if errors.Is(err, procurementcontract.ErrNotFound) {
				continue
			}
			logger.Warnw("queue_fallback_procurement_poll_failed", "procurement_order_id", id, "error", err)
		}
	}
}

func (s *queueFallbackService) runSafe(task string, fn func()) {
	defer func() {
		if recovered := recover(); recovered != nil {
			logger.Errorw("queue_fallback_task_panic",
				"task", task,
				"panic", recovered,
				"stack", string(debug.Stack()),
			)
		}
	}()
	fn()
}

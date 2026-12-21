package application

import (
	"errors"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/logger"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	externalidentitycontract "github.com/dujiao-next/internal/modules/identity/externalidentity/contract"
	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcapabilities "github.com/dujiao-next/internal/modules/payment/application/capabilities"
	"github.com/dujiao-next/internal/modules/payment/application/plancheckout"
	reservationguard "github.com/dujiao-next/internal/modules/payment/application/reservation"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	"github.com/dujiao-next/internal/shared/asyncfallback"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

var (
	ErrPaymentInvalid                      = errors.New("payment invalid")
	ErrPaymentNotFound                     = errors.New("payment not found")
	ErrPaymentCreateFailed                 = errors.New("payment create failed")
	ErrPaymentUpdateFailed                 = errors.New("payment update failed")
	ErrPaymentStatusInvalid                = errors.New("payment status invalid")
	ErrPaymentAmountMismatch               = errors.New("payment amount mismatch")
	ErrPaymentCurrencyMismatch             = errors.New("payment currency mismatch")
	ErrPaymentChannelNotFound              = errors.New("payment channel not found")
	ErrPaymentChannelInactive              = errors.New("payment channel inactive")
	ErrPaymentProviderNotSupported         = errors.New("payment provider not supported")
	ErrPaymentChannelConfigInvalid         = errors.New("payment channel config invalid")
	ErrPaymentAmountTooSmall               = errors.New("payment amount too small")
	ErrPaymentAmountTooLarge               = errors.New("payment amount too large")
	ErrPaymentGatewayRequestFailed         = errors.New("payment gateway request failed")
	ErrPaymentGatewayResponseInvalid       = errors.New("payment gateway response invalid")
	ErrPaymentGatewayUnavailable           = errors.New("payment gateway unavailable")
	ErrPaymentChannelNoMethods             = errors.New("payment channel has no matching methods")
	ErrPaymentWebhookEnvMismatch           = errors.New("payment webhook environment mismatch")
	ErrPaymentWebhookSignatureInvalid      = errors.New("payment webhook signature invalid")
	ErrPaymentChannelNotAllowedForProduct  = errors.New("payment channel not allowed for product")
	ErrPaymentChannelNotAllowedForRecharge = errors.New("payment channel not allowed for wallet recharge")
	ErrProductFetchFailed                  = errors.New("product fetch failed")
	ErrQueueUnavailable                    = errors.New("queue unavailable")
	ErrCheckoutReservationUnavailable      = reservationguard.ErrUnavailable
	ErrCheckoutPolicyUnknown               = reservationguard.ErrPolicyUnknown
	ErrPaymentUnderpaidCredited            = errors.New("payment underpaid already credited to wallet")
	ErrPaymentCanceledOrderUnderpaid       = errors.New("canceled order payment does not cover total")
)

// PaymentService 支付服务
type PaymentService struct {
	*reservationguard.Guard
	*paymentcapabilities.Cache
	planCheckouts           *plancheckout.Guard
	orderRepo               ordercontract.Store
	productRepo             productcontract.Repository
	productSKURepo          productcontract.SKURepository
	paymentRepo             paymentcontract.Store
	channelRepo             paymentcontract.ChannelStore
	webhookLogRepo          paymentcontract.WebhookLogStore
	walletRepo              walletcontract.Repository
	userRepo                usercontract.Store
	userOAuthIdentityRepo   externalidentitycontract.Store
	queue                   paymentcontract.Queue
	walletSvc               *walletapp.Service
	settingService          *settingsapp.Service
	defaultEmailConfig      config.EmailConfig
	expireMinutes           int
	affiliateSvc            AffiliatePaymentLifecycle
	notificationSvc         notificationcontract.NotificationEnqueuer
	procurementSvc          ProcurementCreator
	downstreamCallbackSvc   DownstreamCallbackEnqueuer
	memberLevelSvc          MemberLevelProgressor
	paymentProviderRegistry paymentcontract.GatewayRegistry
	resellerAccounting      resellerAccountingTransactions
	autoFulfill             func(orderID uint) error
	autoFulfillRunner       *asyncfallback.Runner
	gatewayCancelRunner     *asyncfallback.Runner
}

type MemberLevelProgressor interface {
	OnOrderPaid(userID uint, amount decimal.Decimal) error
	OnRechargeCompleted(userID uint, amount decimal.Decimal) error
}

type ProcurementCreator interface {
	CreateForOrder(orderID uint) error
}

// DownstreamCallbackEnqueuer 是支付与交付上下文触发下游回调所需的最小端口。
type DownstreamCallbackEnqueuer interface {
	EnqueueCallback(orderID uint)
}

// AffiliatePaymentLifecycle 是支付成功回调所需的推广返利用例端口。
type AffiliatePaymentLifecycle interface {
	HandleOrderPaid(orderID uint) error
}

type resellerAccountingTransactions interface {
	PostOrderProfit(store resellercontract.AccountingLedgerStore, order *orderdomain.Order, payment *paymentdomain.Payment) error
}

// SetProcurementService 设置采购单服务（解决循环依赖）
func (s *PaymentService) SetProcurementService(svc ProcurementCreator) {
	s.procurementSvc = svc
}

// SetDownstreamCallbackService 设置下游回调服务（解决循环依赖）
func (s *PaymentService) SetDownstreamCallbackService(svc DownstreamCallbackEnqueuer) {
	s.downstreamCallbackSvc = svc
}

// SetMemberLevelService 设置会员等级服务
func (s *PaymentService) SetMemberLevelService(svc MemberLevelProgressor) {
	s.memberLevelSvc = svc
}

// PaymentServiceOptions 支付服务构造参数
type PaymentServiceOptions struct {
	OrderStore              ordercontract.Store
	ProductRepo             productcontract.Repository
	ProductSKURepo          productcontract.SKURepository
	PaymentStore            paymentcontract.Store
	ChannelStore            paymentcontract.ChannelStore
	WebhookLogStore         paymentcontract.WebhookLogStore
	WalletRepo              walletcontract.Repository
	UserStore               usercontract.Store
	ExternalIdentityStore   externalidentitycontract.Store
	Queue                   paymentcontract.Queue
	WalletService           *walletapp.Service
	SettingService          *settingsapp.Service
	DefaultEmailConfig      config.EmailConfig
	ExpireMinutes           int
	AffiliateService        AffiliatePaymentLifecycle
	NotificationService     notificationcontract.NotificationEnqueuer
	PaymentProviderRegistry paymentcontract.GatewayRegistry
	ResellerAccounting      resellerAccountingTransactions
	CheckoutReservations    paymentcontract.CheckoutReservationGate
	PlanEligibility         mappingcontract.PlanCheckoutChecker
	AutoFulfill             func(orderID uint) error
}

// NewPaymentService 创建支付服务
func NewPaymentService(opts PaymentServiceOptions) *PaymentService {
	svc := &PaymentService{
		Guard:                   reservationguard.New(opts.OrderStore, opts.ProductSKURepo, opts.CheckoutReservations),
		Cache:                   paymentcapabilities.New(),
		planCheckouts:           plancheckout.New(opts.OrderStore, opts.ProductRepo, opts.ProductSKURepo, opts.PlanEligibility),
		orderRepo:               opts.OrderStore,
		productRepo:             opts.ProductRepo,
		productSKURepo:          opts.ProductSKURepo,
		paymentRepo:             opts.PaymentStore,
		channelRepo:             opts.ChannelStore,
		webhookLogRepo:          opts.WebhookLogStore,
		walletRepo:              opts.WalletRepo,
		userRepo:                opts.UserStore,
		userOAuthIdentityRepo:   opts.ExternalIdentityStore,
		queue:                   opts.Queue,
		walletSvc:               opts.WalletService,
		settingService:          opts.SettingService,
		defaultEmailConfig:      opts.DefaultEmailConfig,
		expireMinutes:           opts.ExpireMinutes,
		affiliateSvc:            opts.AffiliateService,
		notificationSvc:         opts.NotificationService,
		paymentProviderRegistry: opts.PaymentProviderRegistry,
		resellerAccounting:      opts.ResellerAccounting,
		autoFulfill:             opts.AutoFulfill,
		autoFulfillRunner: asyncfallback.New(asyncfallback.Options{
			MaxConcurrency: 6,
			QueueSize:      128,
			Timeout:        30 * time.Second,
			OnError: func(name string, err error) {
				logger.Warnw("payment_auto_fulfill_fallback_failed", "task", name, "error", err)
			},
			OnPanic: func(name string, recovered any, stack []byte) {
				logger.Errorw("payment_auto_fulfill_fallback_panic", "task", name, "panic", recovered, "stack", string(stack))
			},
			OnDrop: func(name string) {
				logger.Warnw("payment_auto_fulfill_fallback_dropped", "task", name)
			},
		}),
		gatewayCancelRunner: asyncfallback.New(asyncfallback.Options{
			MaxConcurrency: 4,
			QueueSize:      128,
			Timeout:        gatewayCancelTimeout,
			OnPanic: func(name string, recovered any, stack []byte) {
				logger.Errorw("payment_gateway_cancel_panic", "task", name, "panic", recovered, "stack", string(stack))
			},
			OnDrop: func(name string) {
				logger.Warnw("payment_gateway_cancel_dropped", "task", name)
			},
		}),
	}
	if opts.WalletService != nil {
		opts.WalletService.SetUnifiedDebitOrderReconciler(svc)
	}
	return svc
}

// ListPayments 管理端支付列表。
func (s *PaymentService) ListPayments(filter paymentcontract.ListFilter) ([]paymentdomain.Payment, int64, error) {
	return s.paymentRepo.ListAdmin(filter)
}

// GetPayment 获取支付记录。
func (s *PaymentService) GetPayment(id uint) (*paymentdomain.Payment, error) {
	if id == 0 {
		return nil, ErrPaymentInvalid
	}
	payment, err := s.paymentRepo.GetByID(id)
	if err != nil {
		return nil, ErrPaymentUpdateFailed
	}
	if payment == nil {
		return nil, ErrPaymentNotFound
	}
	return payment, nil
}

// ListChannels 支付渠道列表。
func (s *PaymentService) ListChannels(filter paymentcontract.ChannelListFilter) ([]paymentdomain.PaymentChannel, int64, error) {
	return s.channelRepo.List(filter)
}

// GetChannel 获取支付渠道。
func (s *PaymentService) GetChannel(id uint) (*paymentdomain.PaymentChannel, error) {
	if id == 0 {
		return nil, ErrPaymentInvalid
	}
	channel, err := s.channelRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if channel == nil {
		return nil, ErrPaymentChannelNotFound
	}
	return channel, nil
}

func paymentLogger(kv ...interface{}) *zap.SugaredLogger {
	if len(kv) == 0 {
		return logger.S()
	}
	return logger.SW(kv...)
}

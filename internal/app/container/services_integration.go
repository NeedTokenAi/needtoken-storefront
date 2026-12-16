package container

import (
	"errors"
	"os"

	catalogmappingbootstrap "github.com/dujiao-next/internal/bootstrap/catalogmapping"
	redemptionbootstrap "github.com/dujiao-next/internal/bootstrap/redemption"
	telegrambroadcast "github.com/dujiao-next/internal/bootstrap/telegrambroadcast"
	"github.com/dujiao-next/internal/logger"
	apicredentialapp "github.com/dujiao-next/internal/modules/apicredential/application"
	auditlogapp "github.com/dujiao-next/internal/modules/auditlog/application"
	channelclientapp "github.com/dujiao-next/internal/modules/channelclient/application"
	contentapp "github.com/dujiao-next/internal/modules/content/application"
	localfilestore "github.com/dujiao-next/internal/modules/content/infrastructure/filestore/local"
	contentgormstore "github.com/dujiao-next/internal/modules/content/infrastructure/gormstore"
	dashboardapp "github.com/dujiao-next/internal/modules/dashboard/application"
	downstreamcallbackapp "github.com/dujiao-next/internal/modules/downstreamcallback/application"
	downstreamcallbackcontract "github.com/dujiao-next/internal/modules/downstreamcallback/contract"
	downstreamcallbackclient "github.com/dujiao-next/internal/modules/downstreamcallback/infrastructure/callbackclient"
	downstreamcallbackcredentialreader "github.com/dujiao-next/internal/modules/downstreamcallback/infrastructure/credentialreader"
	downstreamcallbackorderreader "github.com/dujiao-next/internal/modules/downstreamcallback/infrastructure/orderreader"
	downstreamcallbackqueue "github.com/dujiao-next/internal/modules/downstreamcallback/infrastructure/queueadapter"
	fulfillmentapp "github.com/dujiao-next/internal/modules/fulfillment/application"
	adminapitokenapp "github.com/dujiao-next/internal/modules/identity/adminapitoken/application"
	notificationapp "github.com/dujiao-next/internal/modules/notification/application"
	notificationasyncqueue "github.com/dujiao-next/internal/modules/notification/infrastructure/asyncqueue"
	notificationfeishu "github.com/dujiao-next/internal/modules/notification/infrastructure/feishu"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	subscriptionauth "github.com/dujiao-next/internal/modules/order/application/subscriptionauthorization"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentqueue "github.com/dujiao-next/internal/modules/payment/infrastructure/queueadapter"
	paymentreservations "github.com/dujiao-next/internal/modules/payment/infrastructure/reservationgateway"
	procurementapp "github.com/dujiao-next/internal/modules/procurement/application"
	procurementmapping "github.com/dujiao-next/internal/modules/procurement/infrastructure/mappingreader"
	procurementnotification "github.com/dujiao-next/internal/modules/procurement/infrastructure/notificationadapter"
	procurementorder "github.com/dujiao-next/internal/modules/procurement/infrastructure/orderreader"
	procurementpaymentguard "github.com/dujiao-next/internal/modules/procurement/infrastructure/paymentguard"
	procurementqueue "github.com/dujiao-next/internal/modules/procurement/infrastructure/queueadapter"
	procurementupstream "github.com/dujiao-next/internal/modules/procurement/infrastructure/upstreamgateway"
	reconciliationapp "github.com/dujiao-next/internal/modules/reconciliation/application"
	reconciliationnotification "github.com/dujiao-next/internal/modules/reconciliation/infrastructure/notificationadapter"
	reconciliationprocurement "github.com/dujiao-next/internal/modules/reconciliation/infrastructure/procurementreader"
	reconciliationqueue "github.com/dujiao-next/internal/modules/reconciliation/infrastructure/queueadapter"
	reconciliationupstream "github.com/dujiao-next/internal/modules/reconciliation/infrastructure/upstreamreader"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	broadcastapp "github.com/dujiao-next/internal/modules/telegram/broadcast/application"
	notifyapp "github.com/dujiao-next/internal/modules/telegram/notify/application"
	notifybotapi "github.com/dujiao-next/internal/modules/telegram/notify/infrastructure/botapi"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/workflows/checkoutreservation"
)

// initIntegrationServices 装配通知、站点对接、支付、采购、渠道与 Telegram 集成。
func (c *Container) initIntegrationServices() {
	c.AdminAPITokenService = adminapitokenapp.NewService(c.AdminAPITokenStore, c.AdminStore)
	c.UserLoginLogService = auditlogapp.NewUserLoginService(c.UserLoginLogRepo)
	c.AuthzAuditService = auditlogapp.NewAuthzService(c.AuthzAuditLogRepo)
	c.AdminLoginLogService = auditlogapp.NewAdminLoginService(c.AdminLoginLogRepo)
	c.NotificationLogService = notificationapp.NewLogService(c.NotificationLogRepo)
	c.DashboardService = dashboardapp.NewService(c.DashboardRepo, c.SettingService)
	telegramNotifyService := notifyapp.NewService(c.SettingService, c.Config.TelegramAuth, notifybotapi.New())
	notificationQueue := notificationasyncqueue.New(c.QueueClient)
	c.NotificationService = notificationapp.NewService(
		c.SettingService,
		c.EmailSender,
		notificationQueue,
		c.DashboardService,
		c.NotificationLogService,
		telegramNotifyService,
		notificationfeishu.New(),
	)
	notificationQueue.SetFallbackDispatcher(c.NotificationService.Dispatch)
	c.ApiCredentialService = apicredentialapp.NewService(c.ApiCredentialRepo)
	c.SiteConnectionService = siteconnectionapp.NewService(c.SiteConnectionRepo, c.Config.App.SecretKey, "uploads")
	mediaCore := contentapp.NewMediaService(
		contentgormstore.NewMediaStore(gormdb.DB),
		localfilestore.New(),
		contentapp.WarningLoggerFunc(logger.Warnw),
	)
	c.ContentMediaService = mediaCore
	productMappingService, err := catalogmappingbootstrap.New(catalogmappingbootstrap.Dependencies{
		Mappings:    c.ProductMappingRepo,
		SKUMappings: c.SKUMappingRepo,
		Products:    c.ProductRepo,
		SKUs:        c.ProductSKURepo,
		Categories:  c.CategoryRepo,
		Connections: c.SiteConnectionService,
		Media:       mediaCore,
	})
	if err != nil {
		logger.Errorw("provider_init_product_mapping_failed", "error", err)
		panic(err)
	}
	c.ProductMappingService = productMappingService
	c.ProductMappingService.SetCategoryCreator(c.CategoryService)
	c.ProductMappingService.SetSettings(c.SettingService)
	c.ProductMappingService.SetCardSecretStock(c.CardSecretRepo)
	c.ProductMappingService.SetOrderAuthorizationEnabled(c.OrderAuthorizationConfig().Enabled)
	c.SiteConnectionService.SetMarkupReapplier(c.ProductMappingService)
	c.OrderService.SetProductMappingService(c.ProductMappingService)
	var downstreamQueue downstreamcallbackcontract.CallbackQueue
	if c.QueueClient != nil {
		downstreamQueue = downstreamcallbackqueue.New(c.QueueClient)
	}
	c.DownstreamCallbackService = downstreamcallbackapp.NewService(downstreamcallbackapp.Options{
		References:  c.DownstreamOrderRefRepo,
		Orders:      downstreamcallbackorderreader.New(c.OrderStore),
		Credentials: downstreamcallbackcredentialreader.New(c.ApiCredentialRepo),
		Queue:       downstreamQueue,
		Deliverer:   downstreamcallbackclient.New(),
	})
	checkoutReservations := checkoutreservation.New(c.PaymentStore, paymentreservations.New(c.SiteConnectionService))
	var autoFulfillFn func(orderID uint) error
	if c.FulfillmentService != nil {
		fulfillments := c.FulfillmentService
		autoFulfillFn = func(orderID uint) error {
			_, err := fulfillments.CreateAuto(orderID)
			if err == nil ||
				errors.Is(err, fulfillmentapp.ErrFulfillmentExists) ||
				errors.Is(err, fulfillmentapp.ErrFulfillmentNotAuto) ||
				errors.Is(err, orderapp.ErrOrderStatusInvalid) ||
				errors.Is(err, orderapp.ErrOrderNotFound) {
				return nil
			}
			return err
		}
	}
	c.PaymentService = paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:              c.OrderStore,
		ProductRepo:             c.ProductRepo,
		ProductSKURepo:          c.ProductSKURepo,
		PaymentStore:            c.PaymentStore,
		ChannelStore:            c.PaymentChannelStore,
		WebhookLogStore:         c.PaymentWebhookLogStore,
		WalletRepo:              c.WalletRepo,
		UserStore:               c.UserStore,
		ExternalIdentityStore:   c.ExternalIdentityStore,
		Queue:                   paymentqueue.NewWithOrderQueue(c.QueueClient, c.OrderQueue),
		WalletService:           c.WalletService,
		SettingService:          c.SettingService,
		DefaultEmailConfig:      c.Config.Email,
		ExpireMinutes:           c.Config.Order.PaymentExpireMinutes,
		AffiliateService:        c.AffiliateService,
		NotificationService:     c.NotificationService,
		PaymentProviderRegistry: c.PaymentProviderRegistry,
		ResellerAccounting:      c.ResellerAccountingLedger,
		CheckoutReservations:    checkoutReservations,
		PlanEligibility:         c.ProductMappingService,
		AutoFulfill:             autoFulfillFn,
	})
	if c.OrderService != nil && c.PaymentService != nil {
		c.OrderService.SetGatewayPaymentCanceler(c.PaymentService)
	}
	queueEnabled := c.QueueClient != nil && c.QueueClient.Enabled()
	c.ProcurementOrderService = procurementapp.NewService(procurementapp.Options{
		Repository:                c.ProcurementOrderRepo,
		Orders:                    procurementorder.New(c.OrderStore),
		ProductMappings:           procurementmapping.NewProducts(c.ProductMappingRepo),
		SKUMappings:               procurementmapping.NewSKUs(c.SKUMappingRepo),
		Connections:               procurementupstream.New(c.SiteConnectionService),
		Queue:                     procurementqueue.New(c.QueueClient),
		OrderLifecycle:            c.ProcurementOrderRepo.NewLifecycle(c.StatusEmailQueue, c.SettingService, c.Config.Email),
		DownstreamCallback:        c.DownstreamCallbackService,
		BotNotifier:               c.FulfillmentService,
		Notifications:             procurementnotification.New(c.NotificationService),
		PaymentGuard:              procurementpaymentguard.New(c.PaymentStore),
		EnableAsyncSubmitFallback: !queueEnabled,
	})
	c.ReconciliationService = reconciliationapp.NewService(reconciliationapp.Options{
		Jobs: c.ReconciliationJobRepo, Items: c.ReconciliationItemRepo,
		Procurements:  reconciliationprocurement.New(c.ProcurementOrderRepo),
		Upstream:      reconciliationupstream.New(c.SiteConnectionService),
		Queue:         reconciliationqueue.New(c.QueueClient),
		Notifications: reconciliationnotification.New(c.NotificationService),
	})
	c.ChannelClientService = channelclientapp.NewService(c.ChannelClientStore, c.Config.App.SecretKey)
	c.TelegramBroadcastService = broadcastapp.NewService(
		c.TelegramBroadcastRepo,
		telegrambroadcast.NewUserDirectory(c.ExternalIdentityStore),
		telegrambroadcast.NewBotTokenResolver(c.ChannelClientService),
		telegrambroadcast.NewDispatcher(c.QueueClient),
		telegramNotifyService,
	)
	c.RedemptionService = redemptionbootstrap.NewService(redemptionbootstrap.Dependencies{
		RedemptionRepo:        c.RedemptionRepo,
		GuestCredentialSecret: c.Config.App.SecretKey,
		Products:              c.ProductRepo,
		ProductSKUs:           c.ProductSKURepo,
		CardSecrets:           c.CardSecretRepo,
		Settings:              c.SettingService,
		DefaultEmailConfig:    c.Config.Email,
		ProductMappings:       c.ProductMappingService,
		OrderStore:            c.OrderStore,
		PaymentStore:          c.PaymentStore,
		PaymentService:        c.PaymentService,
		ProcurementService:    c.ProcurementOrderService,
		FulfillmentService:    c.FulfillmentService,
		QueueClient:           c.QueueClient,
		OrderQueue:            c.OrderQueue,
		Reservations:          checkoutReservations,
	})
}

// OrderAuthorizationConfig keeps the pre-payment gate and the paid-order handler in sync.
func (c *Container) OrderAuthorizationConfig() subscriptionauth.Config {
	key := os.Getenv("STOREFRONT_ORDER_AUTH_KEY")
	if key == "" {
		key = c.Config.App.SecretKey
	}
	return subscriptionauth.Config{Enabled: os.Getenv("STOREFRONT_ORDER_AUTH_ENABLED") == "1" && len(key) >= 32 && c.OrderAuthStore != nil, Key: []byte(key)}
}

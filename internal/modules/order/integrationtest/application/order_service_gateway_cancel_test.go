package application_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	coupondomain "github.com/dujiao-next/internal/modules/coupon/domain"
	coupongormstore "github.com/dujiao-next/internal/modules/coupon/infrastructure/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	. "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	moincashadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/moincash"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type recordedCancelCall struct {
	Path           string
	Authorization  string
	IdempotencyKey string
	Reason         string
}

func setupOrderGatewayCancelIntegration(t *testing.T, handler http.HandlerFunc) (*gorm.DB, *OrderService, *paymentapp.PaymentService, *paymentdomain.PaymentChannel, *httptest.Server) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	dsn := fmt.Sprintf("file:order_gateway_cancel_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB failed: %v", err)
	}
	// 强制单连接（模拟生产 SQLite MaxOpenConns=1），验证 S2S 关单严格运行在 DB 事务外绝不发生自锁死锁。
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&coupondomain.Coupon{},
		&coupondomain.CouponUsage{},
		&cardsecretdomain.Batch{},
		&cardsecretdomain.Secret{},
		&paymentdomain.Payment{},
		&paymentdomain.PaymentChannel{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}

	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Test",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             server.URL,
			"api_key":             "ck_live_integration_cancel_key",
			"webhook_secret":      "whsec_integration_cancel_secret_123",
			"payment_environment": "live",
		},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create moincash channel failed: %v", err)
	}

	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", moincashadapter.NewMoinCashAdapter())

	secret := "test-guest-credential-secret-with-32-bytes"
	orderStore := ordergormstore.New(db, secret)
	paymentStore := paymentgormstore.New(db, secret)
	channelStore := paymentgormstore.NewChannelStore(db)

	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:              orderStore,
		PaymentStore:            paymentStore,
		ChannelStore:            channelStore,
		PaymentProviderRegistry: reg,
	})
	orderSvc := NewOrderService(OrderServiceOptions{
		OrderStore:       orderStore,
		ProductStore:     productgormstore.NewProductStore(db),
		ProductSKUStore:  productgormstore.NewSKUStore(db),
		CouponStore:      coupongormstore.New(db),
		CouponUsageStore: coupongormstore.NewUsageStore(db),
	})
	orderSvc.SetGatewayPaymentCanceler(paymentSvc)

	return db, orderSvc, paymentSvc, channel, server
}

func TestOrderCancelAndExpiredOrderTriggerMoinCashS2SCancelOutsideTx(t *testing.T) {
	var (
		mu          sync.Mutex
		calls       []recordedCancelCall
		delay       time.Duration
		replyStatus = http.StatusOK
	)

	db, orderSvc, paymentSvc, channel, _ := setupOrderGatewayCancelIntegration(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		d := delay
		st := replyStatus
		mu.Unlock()

		if d > 0 {
			time.Sleep(d)
		}

		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		reason, _ := body["reason"].(string)

		mu.Lock()
		calls = append(calls, recordedCancelCall{
			Path:           r.URL.Path,
			Authorization:  r.Header.Get("Authorization"),
			IdempotencyKey: r.Header.Get("Idempotency-Key"),
			Reason:         reason,
		})
		mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(st)
		if st == http.StatusOK {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":   true,
				"code": 200,
				"data": map[string]any{"cancelled": true, "alreadyCancelled": false},
			})
		} else {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":    false,
				"error": map[string]any{"code": "CASH_CHECKOUT_CANCEL_VERIFY_UNAVAILABLE", "message": "upstream unavailable"},
			})
		}
	})

	now := time.Now()
	const userID uint = 77

	// 1. User CancelOrder triggers S2S cancel for pending moincash payment (and skips epay / empty ProviderRef)
	userOrder := &orderdomain.Order{
		OrderNo:          "NT_S2S_USER_CANCEL_001",
		UserID:           userID,
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		OriginalAmount:   money.FromDecimal(decimal.NewFromInt(20)),
		TotalAmount:      money.FromDecimal(decimal.NewFromInt(20)),
		OnlinePaidAmount: money.FromDecimal(decimal.NewFromInt(20)),
		CreatedAt:        now.Add(-10 * time.Minute),
		UpdatedAt:        now.Add(-10 * time.Minute),
	}
	if err := db.Create(userOrder).Error; err != nil {
		t.Fatalf("create userOrder failed: %v", err)
	}
	moinPending := &paymentdomain.Payment{
		OrderID:         userOrder.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.NewFromInt(20)),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-user-cancel-001",
		GatewayOrderNo:  "DJP_USER_001",
		ProviderPayload: jsonmap.JSON{paymentcontract.GatewayPayloadPaymentEnvironment: "live"},
	}
	epayPending := &paymentdomain.Payment{
		OrderID:         userOrder.ID,
		ChannelID:       999,
		ProviderType:    constants.PaymentProviderEpay,
		ChannelType:     "alipay",
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(decimal.NewFromInt(20)),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "epay-ref-ignored",
	}
	emptyRefMoin := &paymentdomain.Payment{
		OrderID:         userOrder.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.NewFromInt(20)),
		Currency:        "USD",
		Status:          constants.PaymentStatusInitiated,
		ProviderRef:     "",
	}
	if err := db.Create([]*paymentdomain.Payment{moinPending, epayPending, emptyRefMoin}).Error; err != nil {
		t.Fatalf("create payments failed: %v", err)
	}

	canceled, err := orderSvc.CancelOrder(userOrder.ID, userID)
	if err != nil {
		t.Fatalf("CancelOrder failed: %v", err)
	}
	if canceled.Status != constants.OrderStatusCanceled {
		t.Fatalf("order status = %q, want canceled", canceled.Status)
	}
	paymentSvc.WaitGatewayCancelTasks()

	mu.Lock()
	if len(calls) != 1 {
		mu.Unlock()
		t.Fatalf("expected exactly 1 S2S cancel call, got %d: %+v", len(calls), calls)
	}
	gotCall := calls[0]
	mu.Unlock()

	if gotCall.Path != "/cash/v1/merchant/checkout/sessions/sess-user-cancel-001/cancel" {
		t.Fatalf("cancel path = %q", gotCall.Path)
	}
	if gotCall.Authorization != "Bearer ck_live_integration_cancel_key" {
		t.Fatalf("cancel auth header = %q", gotCall.Authorization)
	}
	if gotCall.IdempotencyKey == "" {
		t.Fatal("cancel Idempotency-Key must not be empty")
	}
	if gotCall.Reason != "order_canceled_by_user" {
		t.Fatalf("cancel reason = %q, want order_canceled_by_user", gotCall.Reason)
	}

	// 2. CancelExpiredOrder with slow/failing upstream (503 + 350ms delay) MUST NOT block local order expiration
	mu.Lock()
	delay = 350 * time.Millisecond
	replyStatus = http.StatusServiceUnavailable
	mu.Unlock()

	expiredAt := now.Add(-time.Minute)
	expiredOrder := &orderdomain.Order{
		OrderNo:          "NT_S2S_EXPIRED_002",
		UserID:           userID,
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		OriginalAmount:   money.FromDecimal(decimal.NewFromInt(30)),
		TotalAmount:      money.FromDecimal(decimal.NewFromInt(30)),
		OnlinePaidAmount: money.FromDecimal(decimal.NewFromInt(30)),
		ExpiresAt:        &expiredAt,
		CreatedAt:        now.Add(-time.Hour),
		UpdatedAt:        now.Add(-time.Hour),
	}
	if err := db.Create(expiredOrder).Error; err != nil {
		t.Fatalf("create expiredOrder failed: %v", err)
	}
	expiredMoin := &paymentdomain.Payment{
		OrderID:         expiredOrder.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.NewFromInt(30)),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-expired-002",
		GatewayOrderNo:  "DJP_EXPIRED_002",
		ProviderPayload: jsonmap.JSON{paymentcontract.GatewayPayloadPaymentEnvironment: "live"},
	}
	if err := db.Create(expiredMoin).Error; err != nil {
		t.Fatalf("create expiredMoin failed: %v", err)
	}

	start := time.Now()
	expiredResult, err := orderSvc.CancelExpiredOrder(expiredOrder.ID)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("CancelExpiredOrder failed despite non-blocking S2S cancel: %v", err)
	}
	if expiredResult.Status != constants.OrderStatusCanceled {
		t.Fatalf("expired order status = %q, want canceled", expiredResult.Status)
	}
	if elapsed >= 300*time.Millisecond {
		t.Fatalf("CancelExpiredOrder should not block on slow upstream S2S cancel (elapsed=%v)", elapsed)
	}

	paymentSvc.WaitGatewayCancelTasks()

	mu.Lock()
	if len(calls) != 2 {
		mu.Unlock()
		t.Fatalf("expected 2 total S2S cancel calls, got %d", len(calls))
	}
	secondCall := calls[1]
	mu.Unlock()

	if secondCall.Path != "/cash/v1/merchant/checkout/sessions/sess-expired-002/cancel" {
		t.Fatalf("second cancel path = %q", secondCall.Path)
	}
	if secondCall.Reason != "order_expired" {
		t.Fatalf("second cancel reason = %q, want order_expired", secondCall.Reason)
	}
}

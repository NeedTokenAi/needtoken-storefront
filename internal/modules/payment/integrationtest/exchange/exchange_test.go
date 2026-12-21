package exchange_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	moincashadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/moincash"
	paymentgateway "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"

	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"

	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"

	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"

	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	promotiondomain "github.com/dujiao-next/internal/modules/promotion/domain"
	promotiongormstore "github.com/dujiao-next/internal/modules/promotion/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// --- Integration tests: exchange rate with callback verification ---

func setupExchangeTest(t *testing.T) (*paymentapp.PaymentService, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:payment_exchange_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&userdomain.User{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&walletdomain.RechargeOrder{},
		&paymentdomain.PaymentChannel{},
		&paymentdomain.Payment{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db

	orderRepo := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	productRepo := productgormstore.NewProductStore(db)
	productSKURepo := productgormstore.NewSKUStore(db)
	paymentRepo := paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	channelRepo := paymentgormstore.NewChannelStore(db)
	walletRepo := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletRepo,
		Transactions: walletRepo,
	})
	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:     orderRepo,
		ProductRepo:    productRepo,
		ProductSKURepo: productSKURepo,
		PaymentStore:   paymentRepo,
		ChannelStore:   channelRepo,
		WalletRepo:     walletRepo,
		WalletService:  walletSvc,
		ExpireMinutes:  15,
	})
	return paymentSvc, db
}

func createExchangePaymentFixture(t *testing.T, db *gorm.DB, originalAmount decimal.Decimal, originalCurrency string, convertedAmount decimal.Decimal, convertedCurrency string, exchangeRate string) (*paymentdomain.Payment, *orderdomain.Order) {
	t.Helper()
	now := time.Now()

	user := &userdomain.User{
		Email:        fmt.Sprintf("exchange_test_%d@example.com", now.UnixNano()),
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}

	order := &orderdomain.Order{
		OrderNo:          fmt.Sprintf("DJEXTEST%d", now.UnixNano()),
		UserID:           user.ID,
		Status:           constants.OrderStatusPendingPayment,
		Currency:         originalCurrency,
		OriginalAmount:   money.FromDecimal(originalAmount),
		TotalAmount:      money.FromDecimal(originalAmount),
		OnlinePaidAmount: money.FromDecimal(decimal.Zero),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}

	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeAlipay,
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(convertedAmount),
		Currency:        convertedCurrency,
		FeeRate:         money.FromDecimal(decimal.Zero),
		FixedFee:        money.FromDecimal(decimal.Zero),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		Status:          constants.PaymentStatusPending,
		ProviderRef:     fmt.Sprintf("PAY-%d", now.UnixNano()),
		GatewayOrderNo:  order.OrderNo,
		ProviderPayload: jsonmap.JSON{
			"exchange_rate":     exchangeRate,
			"original_amount":   originalAmount.StringFixed(2),
			"original_currency": originalCurrency,
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	return payment, order
}

func TestCallbackMatchesConvertedAmount(t *testing.T) {
	svc, db := setupExchangeTest(t)
	// Order: $10 USD, converted to ¥72 CNY (rate 7.2)
	payment, order := createExchangePaymentFixture(t, db,
		decimal.NewFromInt(10), "USD",
		decimal.RequireFromString("72"), "CNY",
		"7.2",
	)

	now := time.Now()
	updated, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: "ALIPAY-SUCCESS-001",
		Amount:      money.FromDecimal(decimal.RequireFromString("72")),
		Currency:    "CNY",
		PaidAt:      &now,
	})
	if err != nil {
		t.Fatalf("callback should succeed with converted amount: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Errorf("status = %s, want %s", updated.Status, constants.PaymentStatusSuccess)
	}
}

func TestCallbackRejectsOriginalAmountWhenConverted(t *testing.T) {
	svc, db := setupExchangeTest(t)
	// Payment stored as ¥72 CNY (converted from $10 USD)
	payment, order := createExchangePaymentFixture(t, db,
		decimal.NewFromInt(10), "USD",
		decimal.RequireFromString("72"), "CNY",
		"7.2",
	)

	now := time.Now()
	_, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: "ALIPAY-FAIL-001",
		Amount:      money.FromDecimal(decimal.NewFromInt(10)), // original USD amount
		Currency:    "CNY",
		PaidAt:      &now,
	})
	if err != paymentapp.ErrPaymentAmountMismatch {
		t.Fatalf("callback with original amount should fail with paymentapp.ErrPaymentAmountMismatch, got: %v", err)
	}
}

func TestCallbackRejectsCurrencyMismatchAfterConversion(t *testing.T) {
	svc, db := setupExchangeTest(t)
	payment, order := createExchangePaymentFixture(t, db,
		decimal.NewFromInt(10), "USD",
		decimal.RequireFromString("72"), "CNY",
		"7.2",
	)

	now := time.Now()
	_, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: "REF-001",
		Amount:      money.FromDecimal(decimal.RequireFromString("72")),
		Currency:    "USD", // wrong currency
		PaidAt:      &now,
	})
	if err != paymentapp.ErrPaymentCurrencyMismatch {
		t.Fatalf("callback with wrong currency should fail with paymentapp.ErrPaymentCurrencyMismatch, got: %v", err)
	}
}

func TestCallbackRejectsMissingAmountForSuccess(t *testing.T) {
	svc, db := setupExchangeTest(t)
	payment, order := createExchangePaymentFixture(t, db,
		decimal.NewFromInt(10), "USD",
		decimal.RequireFromString("72"), "CNY",
		"7.2",
	)

	now := time.Now()
	_, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: "REF-002",
		Amount:      money.FromDecimal(decimal.Zero),
		Currency:    "CNY",
		PaidAt:      &now,
	})
	if err != paymentapp.ErrPaymentAmountMismatch {
		t.Fatalf("callback without amount should fail with ErrPaymentAmountMismatch, got: %v", err)
	}
	var stored paymentdomain.Payment
	if err := db.First(&stored, payment.ID).Error; err != nil {
		t.Fatalf("reload payment: %v", err)
	}
	if stored.Status == constants.PaymentStatusSuccess {
		t.Fatalf("missing amount callback must not mark payment successful")
	}
}

func TestCallbackRejectsMissingCurrencyForSuccess(t *testing.T) {
	svc, db := setupExchangeTest(t)
	payment, order := createExchangePaymentFixture(t, db,
		decimal.NewFromInt(10), "USD",
		decimal.RequireFromString("72"), "CNY",
		"7.2",
	)

	now := time.Now()
	_, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: "REF-003",
		Amount:      money.FromDecimal(decimal.RequireFromString("72")),
		Currency:    "", // empty = skip check
		PaidAt:      &now,
	})
	if err != paymentapp.ErrPaymentCurrencyMismatch {
		t.Fatalf("callback without currency should fail with ErrPaymentCurrencyMismatch, got: %v", err)
	}
	var stored paymentdomain.Payment
	if err := db.First(&stored, payment.ID).Error; err != nil {
		t.Fatalf("reload payment: %v", err)
	}
	if stored.Status == constants.PaymentStatusSuccess {
		t.Fatalf("missing currency callback must not mark payment successful")
	}
}

func TestCallbackNoConversionPaymentStillWorks(t *testing.T) {
	svc, db := setupExchangeTest(t)
	now := time.Now()

	user := &userdomain.User{
		Email: fmt.Sprintf("noconv_%d@example.com", now.UnixNano()), PasswordHash: "h", Status: constants.UserStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	order := &orderdomain.Order{
		OrderNo: fmt.Sprintf("DJNOCONV%d", now.UnixNano()), UserID: user.ID,
		Status: constants.OrderStatusPendingPayment, Currency: "USD",
		OriginalAmount:   money.FromDecimal(decimal.NewFromInt(25)),
		TotalAmount:      money.FromDecimal(decimal.NewFromInt(25)),
		OnlinePaidAmount: money.FromDecimal(decimal.Zero),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
		CreatedAt:        now, UpdatedAt: now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	payment := &paymentdomain.Payment{
		OrderID: order.ID, ChannelID: 1,
		ProviderType: constants.PaymentProviderOfficial, ChannelType: constants.PaymentChannelTypeStripe,
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.NewFromInt(25)), Currency: "USD",
		FeeRate: money.FromDecimal(decimal.Zero), FixedFee: money.FromDecimal(decimal.Zero),
		FeeAmount: money.FromDecimal(decimal.Zero),
		Status:    constants.PaymentStatusPending, ProviderRef: "pi_test",
		GatewayOrderNo: order.OrderNo, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	updated, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID: payment.ID, OrderNo: order.OrderNo, ChannelID: payment.ChannelID,
		Status: constants.PaymentStatusSuccess, ProviderRef: "pi_test",
		Amount: money.FromDecimal(decimal.NewFromInt(25)), Currency: "USD", PaidAt: &now,
	})
	if err != nil {
		t.Fatalf("callback without conversion should succeed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Errorf("status = %s, want %s", updated.Status, constants.PaymentStatusSuccess)
	}
}

func TestCallbackRejectsAmountMismatchWithoutConversion(t *testing.T) {
	svc, db := setupExchangeTest(t)
	now := time.Now()

	user := &userdomain.User{
		Email: fmt.Sprintf("mismatch_%d@example.com", now.UnixNano()), PasswordHash: "h", Status: constants.UserStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	order := &orderdomain.Order{
		OrderNo: fmt.Sprintf("DJMISMATCH%d", now.UnixNano()), UserID: user.ID,
		Status: constants.OrderStatusPendingPayment, Currency: "USD",
		OriginalAmount:   money.FromDecimal(decimal.NewFromInt(25)),
		TotalAmount:      money.FromDecimal(decimal.NewFromInt(25)),
		OnlinePaidAmount: money.FromDecimal(decimal.Zero),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
		CreatedAt:        now, UpdatedAt: now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	payment := &paymentdomain.Payment{
		OrderID: order.ID, ChannelID: 1,
		ProviderType: constants.PaymentProviderOfficial, ChannelType: constants.PaymentChannelTypeStripe,
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.NewFromInt(25)), Currency: "USD",
		FeeRate: money.FromDecimal(decimal.Zero), FixedFee: money.FromDecimal(decimal.Zero),
		FeeAmount: money.FromDecimal(decimal.Zero),
		Status:    constants.PaymentStatusPending, ProviderRef: "pi_test2",
		GatewayOrderNo: order.OrderNo, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	_, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID: payment.ID, OrderNo: order.OrderNo, ChannelID: payment.ChannelID,
		Status: constants.PaymentStatusSuccess, ProviderRef: "pi_test2",
		Amount: money.FromDecimal(decimal.NewFromInt(10)), Currency: "USD", PaidAt: &now,
	})
	if err != paymentapp.ErrPaymentAmountMismatch {
		t.Fatalf("callback with mismatched amount should fail, got: %v", err)
	}
}

func TestCallbackIdempotentSuccessWithConvertedAmount(t *testing.T) {
	svc, db := setupExchangeTest(t)
	payment, order := createExchangePaymentFixture(t, db,
		decimal.NewFromInt(10), "USD",
		decimal.RequireFromString("72"), "CNY",
		"7.2",
	)
	// Mark payment as already successful
	paidAt := time.Now()
	db.Model(payment).Updates(map[string]interface{}{
		"status":  constants.PaymentStatusSuccess,
		"paid_at": paidAt,
	})

	updated, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: "ALIPAY-IDEM-001",
		Amount:      money.FromDecimal(decimal.RequireFromString("72")),
		Currency:    "CNY",
		PaidAt:      &paidAt,
	})
	if err != nil {
		t.Fatalf("idempotent callback should succeed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Errorf("status = %s, want %s", updated.Status, constants.PaymentStatusSuccess)
	}
}

// --- Exchange rate conversion scenarios table test ---

func TestExchangeConversionScenarios(t *testing.T) {
	tests := []struct {
		name              string
		originalAmount    string
		originalCurrency  string
		convertedAmount   string
		convertedCurrency string
		exchangeRate      string
		callbackAmount    string
		callbackCurrency  string
		wantErr           error
	}{
		{
			name:           "alipay USD to CNY success",
			originalAmount: "10.00", originalCurrency: "USD",
			convertedAmount: "72.00", convertedCurrency: "CNY",
			exchangeRate:   "7.2",
			callbackAmount: "72.00", callbackCurrency: "CNY",
			wantErr: nil,
		},
		{
			name:           "wechat USD to CNY success",
			originalAmount: "5.50", originalCurrency: "USD",
			convertedAmount: "39.60", convertedCurrency: "CNY",
			exchangeRate:   "7.2",
			callbackAmount: "39.60", callbackCurrency: "CNY",
			wantErr: nil,
		},
		{
			name:           "stripe USD to EUR success",
			originalAmount: "100.00", originalCurrency: "USD",
			convertedAmount: "92.00", convertedCurrency: "EUR",
			exchangeRate:   "0.92",
			callbackAmount: "92.00", callbackCurrency: "EUR",
			wantErr: nil,
		},
		{
			name:           "epay USD to CNY success",
			originalAmount: "15.00", originalCurrency: "USD",
			convertedAmount: "108.00", convertedCurrency: "CNY",
			exchangeRate:   "7.2",
			callbackAmount: "108.00", callbackCurrency: "CNY",
			wantErr: nil,
		},
		{
			name:           "amount mismatch rejected",
			originalAmount: "10.00", originalCurrency: "USD",
			convertedAmount: "72.00", convertedCurrency: "CNY",
			exchangeRate:   "7.2",
			callbackAmount: "71.00", callbackCurrency: "CNY",
			wantErr: paymentapp.ErrPaymentAmountMismatch,
		},
		{
			name:           "currency mismatch rejected",
			originalAmount: "10.00", originalCurrency: "USD",
			convertedAmount: "72.00", convertedCurrency: "CNY",
			exchangeRate:   "7.2",
			callbackAmount: "72.00", callbackCurrency: "USD",
			wantErr: paymentapp.ErrPaymentCurrencyMismatch,
		},
		{
			name:           "original amount as callback rejected",
			originalAmount: "20.00", originalCurrency: "USD",
			convertedAmount: "144.00", convertedCurrency: "CNY",
			exchangeRate:   "7.2",
			callbackAmount: "20.00", callbackCurrency: "CNY",
			wantErr: paymentapp.ErrPaymentAmountMismatch,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, db := setupExchangeTest(t)
			payment, order := createExchangePaymentFixture(t, db,
				decimal.RequireFromString(tt.originalAmount), tt.originalCurrency,
				decimal.RequireFromString(tt.convertedAmount), tt.convertedCurrency,
				tt.exchangeRate,
			)

			now := time.Now()
			_, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
				PaymentID:   payment.ID,
				OrderNo:     order.OrderNo,
				ChannelID:   payment.ChannelID,
				Status:      constants.PaymentStatusSuccess,
				ProviderRef: fmt.Sprintf("REF-%d", now.UnixNano()),
				Amount:      money.FromDecimal(decimal.RequireFromString(tt.callbackAmount)),
				Currency:    tt.callbackCurrency,
				PaidAt:      &now,
			})

			if tt.wantErr != nil {
				if err != tt.wantErr {
					t.Fatalf("want err %v, got %v", tt.wantErr, err)
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			}
		})
	}
}

// --- ProviderPayload audit data verification ---

func TestProviderPayloadRetainsOriginalAfterConversion(t *testing.T) {
	svc, db := setupExchangeTest(t)
	payment, order := createExchangePaymentFixture(t, db,
		decimal.NewFromInt(10), "USD",
		decimal.RequireFromString("72"), "CNY",
		"7.2",
	)

	now := time.Now()
	updated, err := svc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: "AUDIT-001",
		Amount:      money.FromDecimal(decimal.RequireFromString("72")),
		Currency:    "CNY",
		PaidAt:      &now,
	})
	if err != nil {
		t.Fatalf("callback failed: %v", err)
	}

	// Reload from database to verify persisted data
	var dbPayment paymentdomain.Payment
	if err := db.First(&dbPayment, updated.ID).Error; err != nil {
		t.Fatalf("reload payment failed: %v", err)
	}

	if dbPayment.Amount.String() != "72.00" {
		t.Errorf("persisted Amount = %s, want 72.00", dbPayment.Amount.String())
	}
	if dbPayment.Currency != "CNY" {
		t.Errorf("persisted Currency = %s, want CNY", dbPayment.Currency)
	}

	// Verify audit trail in ProviderPayload
	if dbPayment.ProviderPayload == nil {
		t.Fatal("ProviderPayload should not be nil")
	}
	if dbPayment.ProviderPayload["original_amount"] != "10.00" {
		t.Errorf("original_amount = %v, want 10.00", dbPayment.ProviderPayload["original_amount"])
	}
	if dbPayment.ProviderPayload["original_currency"] != "USD" {
		t.Errorf("original_currency = %v, want USD", dbPayment.ProviderPayload["original_currency"])
	}
	if dbPayment.ProviderPayload["exchange_rate"] != "7.2" {
		t.Errorf("exchange_rate = %v, want 7.2", dbPayment.ProviderPayload["exchange_rate"])
	}
}

func TestRegionDiscountMoinCashExchangeAndWebhookNoFalseUnderpaid(t *testing.T) {
	dsn := fmt.Sprintf("file:region_moincash_exchange_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&promotiondomain.Promotion{},
		&userdomain.User{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&walletdomain.RechargeOrder{},
		&paymentdomain.PaymentChannel{},
		&paymentdomain.Payment{},
		&paymentdomain.PaymentWebhookLog{},
		&paymentdomain.PaidFulfillmentEvent{},
		&settingsstore.SettingRecord{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db

	now := time.Now().UTC()
	cat := &categorydomain.Category{
		Slug:      "gemini-recharge",
		NameJSON:  jsonmap.JSON{"zh-CN": "代充"},
		IsActive:  true,
		CreatedAt: now,
	}
	if err := db.Create(cat).Error; err != nil {
		t.Fatalf("create category failed: %v", err)
	}

	regionCfg, err := productdomain.NormalizeRegionDiscounts(jsonmap.JSON{
		"mode":               "optional",
		"allow_coupon_stack": false,
		"options": []interface{}{
			map[string]interface{}{
				"region_code":     "CL",
				"label":           map[string]interface{}{"zh-CN": "智利区", "en-US": "Chile"},
				"discount_type":   "fixed",
				"discount_amount": "50.00",
				"enabled":         true,
				"sort_order":      1,
			},
		},
	}, decimal.RequireFromString("150.00"))
	if err != nil {
		t.Fatalf("NormalizeRegionDiscounts failed: %v", err)
	}
	product := &productdomain.Product{
		CategoryID:          cat.ID,
		Slug:                "gemini-pro-moin-region",
		TitleJSON:           jsonmap.JSON{"zh-CN": "Gemini Pro 代充"},
		PriceAmount:         money.FromDecimal(decimal.RequireFromString("150.00")),
		RegionDiscountsJSON: regionCfg,
		PurchaseType:        constants.ProductPurchaseMember,
		FulfillmentType:     constants.FulfillmentTypeManual,
		ManualStockTotal:    constants.ManualStockUnlimited,
		IsActive:            true,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := db.Create(product).Error; err != nil {
		t.Fatalf("create product failed: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:        product.ID,
		SKUCode:          productdomain.DefaultSKUCode,
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("150.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.Create(sku).Error; err != nil {
		t.Fatalf("create sku failed: %v", err)
	}
	buyer := &userdomain.User{
		Email:        "region-moincash@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer failed: %v", err)
	}

	var capturedRequests []map[string]any
	sessionCounter := 0
	mockMoinServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sessionCounter++
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		capturedRequests = append(capturedRequests, body)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"mode":         "unified",
			"sessionId":    fmt.Sprintf("pr-region-%d", sessionCounter),
			"publicToken":  fmt.Sprintf("tok-region-%d", sessionCounter),
			"uiMode":       "hosted",
			"checkoutPath": fmt.Sprintf("/checkout/l/tok-region-%d", sessionCounter),
			"checkoutUrl":  fmt.Sprintf("https://moin.cash/checkout/l/tok-region-%d", sessionCounter),
			"session": map[string]any{
				"id":          fmt.Sprintf("pr-region-%d", sessionCounter),
				"environment": "live",
				"status":      "active",
				"currency":    body["currency"],
				"amount":      body["amount"],
			},
		})
	}))
	defer mockMoinServer.Close()

	webhookSecret := "whsec_live_region_test_secret_123456"
	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash USD",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "unified",
		InteractionMode: constants.PaymentInteractionRedirect,
		FeeRate:         money.FromDecimal(decimal.Zero),
		FixedFee:        money.FromDecimal(decimal.Zero),
		ConfigJSON: jsonmap.JSON{
			"api_url":             mockMoinServer.URL,
			"api_key":             "ck_live_region_test_key_123456",
			"webhook_secret":      webhookSecret,
			"payment_environment": "live",
			"allowed_currencies":  "USD",
			"target_currency":     "USD",
			"exchange_rate":       "0.14",
			"amount_precision":    2,
			"ui_mode":             "hosted",
			"return_url":          "https://store.example.com/pay",
		},
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create payment channel failed: %v", err)
	}

	orderRepo := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	productRepo := productgormstore.NewProductStore(db)
	productSKURepo := productgormstore.NewSKUStore(db)
	paymentRepo := paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	channelRepo := paymentgormstore.NewChannelStore(db)
	walletRepo := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletRepo,
		Transactions: walletRepo,
	})
	settingSvc := settingsapp.NewService(settingsstore.New(db))

	orderSvc := orderapp.NewOrderService(orderapp.OrderServiceOptions{
		OrderStore:      orderRepo,
		UserStore:       userstore.New(db),
		ProductStore:    productRepo,
		ProductSKUStore: productSKURepo,
		PromotionRepo:   promotiongormstore.New(db),
		SettingService:  settingSvc,
		ExpireMinutes:   15,
	})

	registry := paymentgateway.NewRegistry()
	registry.Register(constants.PaymentProviderMoinCash, "", moincashadapter.NewMoinCashAdapter())

	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:              orderRepo,
		ProductRepo:             productRepo,
		ProductSKURepo:          productSKURepo,
		PaymentStore:            paymentRepo,
		ChannelStore:            channelRepo,
		WalletRepo:              walletRepo,
		WalletService:           walletSvc,
		SettingService:          settingSvc,
		PaymentProviderRegistry: registry,
		ExpireMinutes:           15,
	})

	// Case 1: Select CL (-¥50) on ¥150 product -> ¥100.00 CNY -> $14.00 USD -> exact webhook succeeds without underpaid
	order1, err := orderSvc.CreateOrder(orderapp.CreateOrderInput{
		UserID: buyer.ID,
		Items:  []orderapp.CreateOrderItem{{ProductID: product.ID, SKUID: sku.ID, Quantity: 1, RegionCode: "CL"}},
	})
	if err != nil {
		t.Fatalf("CreateOrder CL failed: %v", err)
	}
	if order1.OriginalAmount.String() != "150.00" || order1.RegionDiscountAmount.String() != "50.00" || order1.TotalAmount.String() != "100.00" {
		t.Fatalf("unexpected order1 amounts: orig=%s region=%s total=%s",
			order1.OriginalAmount.String(), order1.RegionDiscountAmount.String(), order1.TotalAmount.String())
	}

	payRes1, err := paymentSvc.CreatePayment(paymentapp.CreatePaymentInput{
		OrderID:   order1.ID,
		ChannelID: channel.ID,
		ClientIP:  "127.0.0.1",
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("CreatePayment #1 failed: %v", err)
	}
	if len(capturedRequests) != 1 || capturedRequests[0]["amount"] != "14.00" || capturedRequests[0]["currency"] != "USD" {
		t.Fatalf("MoinCash create session payload mismatch: %#v", capturedRequests)
	}
	if payRes1.Payment.Amount.String() != "14.00" || payRes1.Payment.Currency != "USD" {
		t.Fatalf("stored payment mismatch: amount=%s currency=%s", payRes1.Payment.Amount.String(), payRes1.Payment.Currency)
	}
	origDec, origErr := decimal.NewFromString(fmt.Sprint(payRes1.Payment.ProviderPayload["original_amount"]))
	if origErr != nil || !origDec.Equal(decimal.NewFromInt(100)) || payRes1.Payment.ProviderPayload["exchange_rate"] != "0.14" {
		t.Fatalf("stored exchange snapshot mismatch: %#v", payRes1.Payment.ProviderPayload)
	}

	paidEventBody, err := json.Marshal(map[string]any{
		"id":          "evt_region_exact_001",
		"type":        "acquiring.order.paid",
		"createdAt":   time.Now().UTC().Format(time.RFC3339Nano),
		"dataVersion": 1,
		"data": map[string]any{
			"environment":      "live",
			"orderId":          "mc-ord-1",
			"paymentRequestId": payRes1.Payment.ProviderRef,
			"status":           "paid",
			"amount":           "14.00",
			"currency":         "USD",
			"metadata": map[string]any{
				"gateway_order_no": payRes1.Payment.GatewayOrderNo,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	sig1 := moincashadapter.SignWebhookHeader(webhookSecret, time.Now().UTC().Unix(), paidEventBody)
	updatedPayment, _, err := paymentSvc.HandleMoinCashWebhook(paymentapp.WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   map[string]string{"X-Cash-Signature": sig1},
		Body:      paidEventBody,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleMoinCashWebhook exact amount failed: %v", err)
	}
	if updatedPayment.Status != constants.PaymentStatusSuccess || updatedPayment.ExceptionCode != "" {
		t.Fatalf("expected clean success payment, got status=%s exception=%q", updatedPayment.Status, updatedPayment.ExceptionCode)
	}
	var reloadedOrder1 orderdomain.Order
	if err := db.First(&reloadedOrder1, order1.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloadedOrder1.PaidAt == nil || reloadedOrder1.OnlinePaidAmount.String() != "100.00" {
		t.Fatalf("order1 should be paid for ¥100.00 without underpaid, got status=%s paidAt=%v onlinePaid=%s",
			reloadedOrder1.Status, reloadedOrder1.PaidAt, reloadedOrder1.OnlinePaidAmount.String())
	}

	// Case 2: Underpaid webhook ($13.00 USD instead of $14.00 USD) must be rejected and not mark order paid
	order2, err := orderSvc.CreateOrder(orderapp.CreateOrderInput{
		UserID: buyer.ID,
		Items:  []orderapp.CreateOrderItem{{ProductID: product.ID, SKUID: sku.ID, Quantity: 1, RegionCode: "CL"}},
	})
	if err != nil {
		t.Fatalf("CreateOrder #2 failed: %v", err)
	}
	payRes2, err := paymentSvc.CreatePayment(paymentapp.CreatePaymentInput{
		OrderID:   order2.ID,
		ChannelID: channel.ID,
		ClientIP:  "127.0.0.1",
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("CreatePayment #2 failed: %v", err)
	}
	underpaidBody, _ := json.Marshal(map[string]any{
		"id":          "evt_region_underpaid_002",
		"type":        "acquiring.order.paid",
		"createdAt":   time.Now().UTC().Format(time.RFC3339Nano),
		"dataVersion": 1,
		"data": map[string]any{
			"environment":      "live",
			"orderId":          "mc-ord-2",
			"paymentRequestId": payRes2.Payment.ProviderRef,
			"status":           "paid",
			"amount":           "13.00",
			"currency":         "USD",
			"metadata": map[string]any{
				"gateway_order_no": payRes2.Payment.GatewayOrderNo,
			},
		},
	})
	sig2 := moincashadapter.SignWebhookHeader(webhookSecret, time.Now().UTC().Unix(), underpaidBody)
	if _, _, err := paymentSvc.HandleMoinCashWebhook(paymentapp.WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   map[string]string{"X-Cash-Signature": sig2},
		Body:      underpaidBody,
		Context:   context.Background(),
	}); err != paymentapp.ErrPaymentAmountMismatch {
		t.Fatalf("underpaid webhook must fail with ErrPaymentAmountMismatch, got %v", err)
	}
	var reloadedOrder2 orderdomain.Order
	if err := db.First(&reloadedOrder2, order2.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloadedOrder2.Status != constants.OrderStatusPendingPayment || reloadedOrder2.PaidAt != nil {
		t.Fatalf("underpaid order2 must remain pending_payment, got status=%s paidAt=%v", reloadedOrder2.Status, reloadedOrder2.PaidAt)
	}
}

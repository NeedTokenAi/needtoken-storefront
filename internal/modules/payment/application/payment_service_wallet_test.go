package application

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	alipayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/alipay"
	bepusdtadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/bepusdt"
	dujiaopayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/dujiaopay"
	epayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/epay"
	epusdtadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/epusdt"
	moincashadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/moincash"
	okpayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/okpay"
	paypaladapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/paypal"
	stripeadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/stripe"
	tokenpayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/tokenpay"
	wechatpayadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/wechatpay"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingscontract "github.com/dujiao-next/internal/modules/settings/contract"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
)

func setupPaymentServiceWalletTest(t *testing.T) (*PaymentService, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:payment_service_wallet_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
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
		&walletdomain.UnifiedOp{},
		&paymentdomain.PaymentChannel{},
		&paymentdomain.Payment{},
		&paymentdomain.PaymentWebhookLog{},
		&settingsstore.SettingRecord{},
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

	// 构建与 Container.BuildRunner 相同的 PaymentProviderRegistry，
	// 确保 applyProviderPayment 通过 Registry 路由时各 adapter 可以被找到。
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderOfficial, constants.PaymentChannelTypeStripe, stripeadapter.NewStripeAdapter())
	reg.Register(constants.PaymentProviderOfficial, constants.PaymentChannelTypePaypal, paypaladapter.NewPaypalAdapter())
	reg.Register(constants.PaymentProviderOfficial, constants.PaymentChannelTypeWechat, wechatpayadapter.NewWechatpayAdapter())
	reg.Register(constants.PaymentProviderOfficial, constants.PaymentChannelTypeAlipay, alipayadapter.NewAlipayAdapter())
	reg.Register(constants.PaymentProviderEpay, "", epayadapter.NewEpayAdapter())
	reg.Register(constants.PaymentProviderEpusdt, "", epusdtadapter.NewEpusdtAdapter())
	reg.Register(constants.PaymentProviderBepusdt, "", bepusdtadapter.NewBepusdtAdapter())
	reg.Register(constants.PaymentProviderDujiaoPay, "", dujiaopayadapter.NewDujiaoPayAdapter())
	reg.Register(constants.PaymentProviderTokenpay, "", tokenpayadapter.NewTokenpayAdapter())
	reg.Register(constants.PaymentProviderOkpay, "", okpayadapter.NewOkpayAdapter())
	reg.Register(constants.PaymentProviderMoinCash, "", moincashadapter.NewMoinCashAdapter())

	paymentSvc := NewPaymentService(PaymentServiceOptions{
		OrderStore:              orderRepo,
		ProductRepo:             productRepo,
		ProductSKURepo:          productSKURepo,
		PaymentStore:            paymentRepo,
		ChannelStore:            channelRepo,
		WebhookLogStore:         paymentgormstore.NewWebhookLogStore(db),
		WalletRepo:              walletRepo,
		UserStore:               userstore.New(db),
		WalletService:           walletSvc,
		SettingService:          settingsapp.NewService(settingsstore.New(db)),
		ExpireMinutes:           15,
		PaymentProviderRegistry: reg,
	})

	return paymentSvc, db
}

func TestCreateWalletRechargePaymentUsesSiteCurrency(t *testing.T) {
	for _, tc := range []struct {
		name         string
		provider     string
		siteCurrency string
		currency     string
		wantCurrency string
		wantError    bool
	}{
		{name: "默认使用站点币种", provider: constants.PaymentProviderBepusdt, wantCurrency: "CNY"},
		{name: "允许相同币种", provider: constants.PaymentProviderBepusdt, currency: "CNY", wantCurrency: "CNY"},
		{name: "归一化相同币种", provider: constants.PaymentProviderBepusdt, currency: " cny ", wantCurrency: "CNY"},
		{name: "拒绝美元污染记录", provider: constants.PaymentProviderBepusdt, currency: "USD", wantError: true},
		{name: "拒绝伪造币种", provider: constants.PaymentProviderBepusdt, currency: "ZZZ", wantError: true},
		{name: "拒绝日元充值套利", provider: constants.PaymentProviderOfficial, currency: "JPY", wantError: true},
		{name: "使用配置的站点币种", provider: constants.PaymentProviderOfficial, siteCurrency: "USD", wantCurrency: "USD"},
		{name: "允许配置的站点币种", provider: constants.PaymentProviderOfficial, siteCurrency: "USD", currency: "usd", wantCurrency: "USD"},
		{name: "非人民币站点拒绝人民币充值", provider: constants.PaymentProviderOfficial, siteCurrency: "USD", currency: "CNY", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = sqlDB.Close() })
			if tc.siteCurrency != "" {
				if _, err := settingsstore.New(db).Upsert(constants.SettingKeySiteConfig, jsonmap.JSON{constants.SettingFieldSiteCurrency: tc.siteCurrency}); err != nil {
					t.Fatal(err)
				}
			}
			user := &userdomain.User{Email: "recharge-currency@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
			if err := db.Create(user).Error; err != nil {
				t.Fatal(err)
			}
			channel := &paymentdomain.PaymentChannel{
				Name: "充值币种测试", ProviderType: tc.provider, ChannelType: constants.PaymentProviderBepusdt,
				InteractionMode: constants.PaymentInteractionRedirect, IsActive: true, ConfigJSON: jsonmap.JSON{},
			}
			if tc.provider == constants.PaymentProviderOfficial {
				channel.ChannelType = constants.PaymentChannelTypeStripe
			}
			if err := db.Create(channel).Error; err != nil {
				t.Fatal(err)
			}
			gatewayCalls := 0
			registerTestGateway(t, svc, channel.ProviderType, channel.ChannelType, emptyProviderRefProvider{onCreate: func(input paymentcontract.GatewayCreateInput) {
				gatewayCalls++
				if input.Currency != tc.wantCurrency {
					t.Fatalf("gateway currency = %q, want %q", input.Currency, tc.wantCurrency)
				}
			}})
			result, err := svc.CreateWalletRechargePayment(CreateWalletRechargePaymentInput{
				UserID: user.ID, ChannelID: channel.ID, Amount: money.FromDecimal(decimal.NewFromInt(10)), Currency: tc.currency,
			})
			if tc.wantError {
				if !errors.Is(err, ErrPaymentCurrencyMismatch) {
					t.Fatalf("error = %v, want ErrPaymentCurrencyMismatch", err)
				}
				if result != nil || gatewayCalls != 0 {
					t.Fatalf("rejected recharge reached gateway: result=%+v calls=%d", result, gatewayCalls)
				}
				for _, model := range []interface{}{&paymentdomain.Payment{}, &walletdomain.RechargeOrder{}} {
					var count int64
					if err := db.Model(model).Count(&count).Error; err != nil || count != 0 {
						t.Fatalf("rejected recharge persisted %T: count=%d error=%v", model, count, err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if gatewayCalls != 1 || result.Recharge.Currency != tc.wantCurrency || result.Payment.Currency != tc.wantCurrency {
				t.Fatalf("unexpected recharge currencies: calls=%d recharge=%q payment=%q", gatewayCalls, result.Recharge.Currency, result.Payment.Currency)
			}
		})
	}
}

func TestWalletRechargeCurrencyCheckedBeforeCredit(t *testing.T) {
	for _, tc := range []struct {
		name             string
		rechargeCurrency string
		paymentCurrency  string
		manual           bool
		wantError        bool
	}{
		{name: "历史美元充值拒绝自动入账", rechargeCurrency: "USD", paymentCurrency: "USD", wantError: true},
		{name: "历史日元充值拒绝自动入账", rechargeCurrency: "JPY", paymentCurrency: "JPY", wantError: true},
		{name: "历史美元充值拒绝人工入账", rechargeCurrency: "USD", paymentCurrency: "USD", manual: true, wantError: true},
		{name: "历史日元充值拒绝人工入账", rechargeCurrency: "JPY", paymentCurrency: "JPY", manual: true, wantError: true},
		{name: "人民币充值正常入账", rechargeCurrency: "CNY", paymentCurrency: "CNY"},
		{name: "人民币充值换汇美元支付正常入账", rechargeCurrency: "CNY", paymentCurrency: "USD"},
		{name: "人民币充值换汇美元支付允许人工确认", rechargeCurrency: "CNY", paymentCurrency: "USD", manual: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = sqlDB.Close() })
			payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
			payment.Currency = tc.paymentCurrency
			payment.ProviderType = constants.PaymentProviderOfficial
			payment.ChannelType = constants.PaymentChannelTypeStripe
			payment.InteractionMode = constants.PaymentInteractionRedirect
			if tc.rechargeCurrency == "CNY" && tc.paymentCurrency == "USD" {
				payment.Amount = money.FromDecimal(decimal.RequireFromString("12.32"))
				payment.ProviderPayload = jsonmap.JSON{"original_amount": "88.00", "original_currency": "CNY", "exchange_rate": "0.14"}
			}
			recharge.Currency = tc.rechargeCurrency
			if err := db.Save(payment).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Save(recharge).Error; err != nil {
				t.Fatal(err)
			}
			if tc.manual {
				_, err = svc.ManualConfirmWalletRecharge(ManualConfirmWalletRechargeInput{RechargeID: recharge.ID, PaymentID: payment.ID, AdminID: 1})
			} else {
				_, err = svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, payment.ProviderRef))
			}
			if !tc.wantError {
				if err != nil {
					t.Fatal(err)
				}
				assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
				return
			}
			if tc.manual && !errors.Is(err, ErrPaymentCurrencyMismatch) {
				t.Fatalf("error = %v, want ErrPaymentCurrencyMismatch", err)
			}
			if !tc.manual && err != nil {
				t.Fatalf("mismatched callback must be recorded, got error %v", err)
			}
			for _, model := range []interface{}{&walletdomain.Account{}, &walletdomain.Transaction{}} {
				var count int64
				if err := db.Model(model).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("rejected callback credited %T: count=%d error=%v", model, count, err)
				}
			}
			if err := db.First(payment, payment.ID).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.First(recharge, recharge.ID).Error; err != nil {
				t.Fatal(err)
			}
			if !tc.manual {
				// 自动回调：到账照常记录并带异常码，充值单关闭且不入账。
				if payment.Status != constants.PaymentStatusSuccess || payment.ExceptionCode != constants.PaymentExceptionClosedOrderSucceeded ||
					payment.PaidAt == nil || recharge.Status != constants.WalletRechargeStatusFailed || recharge.PaidAt != nil {
					t.Fatalf("mismatched callback not recorded as exception: payment=%+v recharge=%+v", payment, recharge)
				}
				return
			}
			if payment.Status != constants.PaymentStatusPending || recharge.Status != constants.WalletRechargeStatusPending || payment.PaidAt != nil || recharge.PaidAt != nil {
				t.Fatalf("rejected callback changed payment or recharge: payment=%+v recharge=%+v", payment, recharge)
			}
		})
	}
}

func TestCreatePaymentWalletFullAmountCreatesPaymentRecord(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()

	user := &userdomain.User{
		Email:        "wallet_pay_user@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}

	order := &orderdomain.Order{
		OrderNo:                 "DJTESTWALLETPAY001",
		UserID:                  user.ID,
		Status:                  constants.OrderStatusPendingPayment,
		Currency:                "CNY",
		OriginalAmount:          money.FromDecimal(decimal.NewFromInt(50)),
		DiscountAmount:          money.FromDecimal(decimal.Zero),
		PromotionDiscountAmount: money.FromDecimal(decimal.Zero),
		TotalAmount:             money.FromDecimal(decimal.NewFromInt(50)),
		WalletPaidAmount:        money.FromDecimal(decimal.Zero),
		OnlinePaidAmount:        money.FromDecimal(decimal.NewFromInt(50)),
		RefundedAmount:          money.FromDecimal(decimal.Zero),
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}

	account := &walletdomain.Account{
		UserID:    user.ID,
		Balance:   money.FromDecimal(decimal.NewFromInt(100)),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(account).Error; err != nil {
		t.Fatalf("create wallet account failed: %v", err)
	}

	result, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:    order.ID,
		ChannelID:  0,
		UseBalance: true,
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	if !result.OrderPaid {
		t.Fatalf("expected order_paid=true")
	}
	if result.Payment != nil {
		t.Fatalf("expected response payment to be nil for wallet full payment")
	}
	if !result.WalletPaidAmount.Decimal.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("wallet_paid_amount want 50 got %s", result.WalletPaidAmount.String())
	}
	if !result.OnlinePayAmount.Decimal.Equal(decimal.Zero) {
		t.Fatalf("online_pay_amount want 0 got %s", result.OnlinePayAmount.String())
	}

	var payment paymentdomain.Payment
	if err := db.Where("order_id = ?", order.ID).First(&payment).Error; err != nil {
		t.Fatalf("wallet payment record not found: %v", err)
	}
	if payment.ProviderType != constants.PaymentProviderWallet {
		t.Fatalf("provider_type want %s got %s", constants.PaymentProviderWallet, payment.ProviderType)
	}
	if payment.ChannelType != constants.PaymentChannelTypeBalance {
		t.Fatalf("channel_type want %s got %s", constants.PaymentChannelTypeBalance, payment.ChannelType)
	}
	if payment.InteractionMode != constants.PaymentInteractionBalance {
		t.Fatalf("interaction_mode want %s got %s", constants.PaymentInteractionBalance, payment.InteractionMode)
	}
	if payment.ChannelID != 0 {
		t.Fatalf("channel_id want 0 got %d", payment.ChannelID)
	}
	if payment.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, payment.Status)
	}
	if !payment.Amount.Decimal.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("payment amount want 50 got %s", payment.Amount.String())
	}
	if payment.PaidAt == nil {
		t.Fatalf("wallet payment should set paid_at")
	}

	var refreshedOrder orderdomain.Order
	if err := db.First(&refreshedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if refreshedOrder.Status != constants.OrderStatusPaid {
		t.Fatalf("order status want %s got %s", constants.OrderStatusPaid, refreshedOrder.Status)
	}
	if refreshedOrder.PaidAt == nil {
		t.Fatalf("order should set paid_at")
	}

	var refreshedAccount walletdomain.Account
	if err := db.Where("user_id = ?", user.ID).First(&refreshedAccount).Error; err != nil {
		t.Fatalf("reload wallet account failed: %v", err)
	}
	if !refreshedAccount.Balance.Decimal.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("wallet balance want 50 got %s", refreshedAccount.Balance.String())
	}
}

func TestExpireWalletRechargePaymentPendingToExpired(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	updated, err := svc.ExpireWalletRechargePayment(payment.ID)
	if err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	if updated == nil {
		t.Fatalf("expected updated payment")
	}
	if updated.Status != constants.PaymentStatusExpired {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusExpired, updated.Status)
	}
	if updated.ExpiredAt == nil {
		t.Fatalf("expected payment expired_at set")
	}

	var refreshedPayment paymentdomain.Payment
	if err := db.First(&refreshedPayment, payment.ID).Error; err != nil {
		t.Fatalf("reload payment failed: %v", err)
	}
	if refreshedPayment.Status != constants.PaymentStatusExpired {
		t.Fatalf("reloaded payment status want %s got %s", constants.PaymentStatusExpired, refreshedPayment.Status)
	}
	if refreshedPayment.ExpiredAt == nil {
		t.Fatalf("reloaded payment expected expired_at set")
	}

	var refreshedRecharge walletdomain.RechargeOrder
	if err := db.First(&refreshedRecharge, recharge.ID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if refreshedRecharge.Status != constants.WalletRechargeStatusExpired {
		t.Fatalf("recharge status want %s got %s", constants.WalletRechargeStatusExpired, refreshedRecharge.Status)
	}
}

func TestExpireWalletRechargePaymentDoesNotOverrideSuccess(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusSuccess, constants.WalletRechargeStatusSuccess)

	updated, err := svc.ExpireWalletRechargePayment(payment.ID)
	if err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	if updated == nil {
		t.Fatalf("expected updated payment")
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, updated.Status)
	}

	var refreshedPayment paymentdomain.Payment
	if err := db.First(&refreshedPayment, payment.ID).Error; err != nil {
		t.Fatalf("reload payment failed: %v", err)
	}
	if refreshedPayment.Status != constants.PaymentStatusSuccess {
		t.Fatalf("reloaded payment status want %s got %s", constants.PaymentStatusSuccess, refreshedPayment.Status)
	}
	if refreshedPayment.PaidAt == nil {
		t.Fatalf("success payment should keep paid_at")
	}

	var refreshedRecharge walletdomain.RechargeOrder
	if err := db.First(&refreshedRecharge, recharge.ID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if refreshedRecharge.Status != constants.WalletRechargeStatusSuccess {
		t.Fatalf("recharge status want %s got %s", constants.WalletRechargeStatusSuccess, refreshedRecharge.Status)
	}
}

func TestRefundedWalletRechargeCannotBeReopenedByPaymentUpdates(t *testing.T) {
	for _, amount := range []int64{40, 88} {
		t.Run(fmt.Sprintf("refund_%d", amount), func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			raw, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			raw.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = raw.Close() })
			payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
			if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, payment.ProviderRef)); err != nil {
				t.Fatal(err)
			}
			// 构造已退款快照，验证后续支付回调不会覆盖退款状态或重新入账。
			refundStatus := constants.WalletRechargeStatusPartiallyRefunded
			if amount == 88 {
				refundStatus = constants.WalletRechargeStatusRefunded
			}
			if err := db.Model(recharge).Updates(map[string]interface{}{"status": refundStatus, "refunded_amount": money.FromDecimal(decimal.NewFromInt(amount))}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&walletdomain.Account{}).Where("user_id = ?", recharge.UserID).Update("balance", money.FromDecimal(decimal.NewFromInt(88-amount))).Error; err != nil {
				t.Fatal(err)
			}
			for _, status := range []string{constants.PaymentStatusSuccess, constants.PaymentStatusPending, constants.PaymentStatusFailed, constants.PaymentStatusExpired} {
				if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, status, payment.ProviderRef)); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := svc.ManualConfirmWalletRecharge(ManualConfirmWalletRechargeInput{RechargeID: recharge.ID, PaymentID: payment.ID, AdminID: 1}); !errors.Is(err, walletcontract.ErrRechargeStatusInvalid) {
				t.Fatalf("manual confirmation after refund: %v", err)
			}
			if _, err := svc.ExpireWalletRechargePayment(payment.ID); err != nil {
				t.Fatal(err)
			}
			// 模拟网关请求的旧支付快照，失败处理也不能覆盖退款终态。
			if err := db.Model(payment).Update("status", constants.PaymentStatusPending).Error; err != nil {
				t.Fatal(err)
			}
			svc.failRechargeAttempt(payment.ID)
			for _, status := range []string{constants.PaymentStatusSuccess, constants.PaymentStatusFailed} {
				if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, status, payment.ProviderRef)); err != nil {
					t.Fatal(err)
				}
			}
			current, err := svc.walletRepo.GetRechargeOrderByPaymentID(payment.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := constants.WalletRechargeStatusPartiallyRefunded
			if amount == 88 {
				want = constants.WalletRechargeStatusRefunded
			}
			if current.Status != want || !current.RefundedAmount.Decimal.Equal(decimal.NewFromInt(amount)) {
				t.Fatalf("refund state overwritten: %+v", current)
			}
			account, err := svc.walletSvc.GetAccount(recharge.UserID)
			if err != nil || !account.Balance.Decimal.Equal(decimal.NewFromInt(88-amount)) {
				t.Fatalf("refund balance changed: %+v error=%v", account, err)
			}
			var credits int64
			if err := db.Model(&walletdomain.Transaction{}).Where("type = ?", constants.WalletTxnTypeRecharge).Count(&credits).Error; err != nil || credits != 1 {
				t.Fatalf("recharge credits: %d error=%v", credits, err)
			}
		})
	}
}

func TestExpireWalletRechargePaymentSkipsOrderPayment(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()
	payment := &paymentdomain.Payment{
		OrderID:         99,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeWechat,
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(decimal.NewFromInt(100)),
		FeeRate:         money.FromDecimal(decimal.Zero),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		Currency:        "CNY",
		Status:          constants.PaymentStatusPending,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	updated, err := svc.ExpireWalletRechargePayment(payment.ID)
	if err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	if updated == nil {
		t.Fatalf("expected payment result")
	}
	if updated.Status != constants.PaymentStatusPending {
		t.Fatalf("order payment should remain pending, got %s", updated.Status)
	}
}

func TestWalletRechargeLateSuccessWaitsForManualConfirmation(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	if _, err := svc.ExpireWalletRechargePayment(payment.ID); err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}

	updated, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-1"))
	if err != nil {
		t.Fatalf("handle wallet recharge callback failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, updated.Status)
	}

	var beforeConfirm walletdomain.RechargeOrder
	if err := db.First(&beforeConfirm, recharge.ID).Error; err != nil {
		t.Fatal(err)
	}
	if beforeConfirm.Status == constants.WalletRechargeStatusSuccess {
		t.Fatal("late callback credited closed recharge")
	}
	var credits int64
	if err := db.Model(&walletdomain.Transaction{}).Where("user_id = ?", recharge.UserID).Count(&credits).Error; err != nil {
		t.Fatal(err)
	}
	if credits != 0 {
		t.Fatalf("late callback created %d wallet transactions", credits)
	}
	if updated.ExceptionCode != constants.PaymentExceptionClosedOrderSucceeded {
		t.Fatalf("missing exception: %s", updated.ExceptionCode)
	}
	paidAt := *updated.PaidAt
	for i := 0; i < 2; i++ {
		confirmed, err := svc.ManualConfirmWalletRecharge(ManualConfirmWalletRechargeInput{RechargeID: recharge.ID, PaymentID: payment.ID, AdminID: 1, Remark: "verified"})
		if err != nil {
			t.Fatal(err)
		}
		if !confirmed.PaidAt.Equal(paidAt) || confirmed.ExceptionCode != "" {
			t.Fatal("manual confirmation lost gateway paid time or exception remains")
		}
	}
	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
}

func TestWalletRechargeCallbackSuccessThenExpireKeepsSuccess(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-2")); err != nil {
		t.Fatalf("handle wallet recharge callback failed: %v", err)
	}

	updated, err := svc.ExpireWalletRechargePayment(payment.ID)
	if err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, updated.Status)
	}

	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
}

func TestWalletRechargeCallbackDuplicateSuccessDoesNotDuplicateCredit(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-FIRST")); err != nil {
		t.Fatalf("handle first wallet recharge callback failed: %v", err)
	}
	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-SECOND")); err != nil {
		t.Fatalf("handle second wallet recharge callback failed: %v", err)
	}

	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)

	reference := fmt.Sprintf("recharge:%d:success", recharge.ID)
	var txnCount int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", reference).Count(&txnCount).Error; err != nil {
		t.Fatalf("count wallet transaction failed: %v", err)
	}
	if txnCount != 1 {
		t.Fatalf("wallet recharge success transaction count want 1 got %d", txnCount)
	}
}

func TestWalletRechargeCallbackConcurrentSuccessCreditsOnce(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get raw db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)

	const callbacks = 2
	var wait sync.WaitGroup
	errorsCh := make(chan error, callbacks)
	for index := 0; index < callbacks; index++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			input := buildWalletRechargeCallbackInput(
				payment,
				recharge,
				constants.PaymentStatusSuccess,
				fmt.Sprintf("CALLBACK-CONCURRENT-%d", index),
			)
			if _, callbackErr := svc.HandleCallback(input); callbackErr != nil {
				errorsCh <- callbackErr
			}
		}(index)
	}
	wait.Wait()
	close(errorsCh)
	for callbackErr := range errorsCh {
		t.Errorf("concurrent callback failed: %v", callbackErr)
	}

	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
	reference := fmt.Sprintf("recharge:%d:success", recharge.ID)
	var transactionCount int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", reference).Count(&transactionCount).Error; err != nil {
		t.Fatalf("count wallet transaction: %v", err)
	}
	if transactionCount != 1 {
		t.Fatalf("concurrent success callbacks created %d credits, want 1", transactionCount)
	}
}

func TestWalletRechargeCallbackPendingAfterExpireDoesNotReopen(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)

	if _, err := svc.ExpireWalletRechargePayment(payment.ID); err != nil {
		t.Fatalf("expire wallet recharge payment failed: %v", err)
	}
	updated, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusPending, "CALLBACK-PENDING-LATE"))
	if err != nil {
		t.Fatalf("handle wallet recharge callback failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusExpired {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusExpired, updated.Status)
	}

	var refreshedRecharge walletdomain.RechargeOrder
	if err := db.First(&refreshedRecharge, recharge.ID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if refreshedRecharge.Status != constants.WalletRechargeStatusExpired {
		t.Fatalf("recharge status want %s got %s", constants.WalletRechargeStatusExpired, refreshedRecharge.Status)
	}
}

func TestWalletRechargeCallbackTerminalStateMatrixDoesNotReopen(t *testing.T) {
	cases := []struct {
		name              string
		paymentStatus     string
		rechargeStatus    string
		callbackStatus    string
		wantPaymentStatus string
		wantRechargeState string
	}{
		{
			name:              "expired_to_pending",
			paymentStatus:     constants.PaymentStatusExpired,
			rechargeStatus:    constants.WalletRechargeStatusExpired,
			callbackStatus:    constants.PaymentStatusPending,
			wantPaymentStatus: constants.PaymentStatusExpired,
			wantRechargeState: constants.WalletRechargeStatusExpired,
		},
		{
			name:              "failed_to_pending",
			paymentStatus:     constants.PaymentStatusFailed,
			rechargeStatus:    constants.WalletRechargeStatusFailed,
			callbackStatus:    constants.PaymentStatusPending,
			wantPaymentStatus: constants.PaymentStatusFailed,
			wantRechargeState: constants.WalletRechargeStatusFailed,
		},
		{
			name:              "failed_to_expired",
			paymentStatus:     constants.PaymentStatusFailed,
			rechargeStatus:    constants.WalletRechargeStatusFailed,
			callbackStatus:    constants.PaymentStatusExpired,
			wantPaymentStatus: constants.PaymentStatusFailed,
			wantRechargeState: constants.WalletRechargeStatusFailed,
		},
		{
			name:              "expired_to_failed",
			paymentStatus:     constants.PaymentStatusExpired,
			rechargeStatus:    constants.WalletRechargeStatusExpired,
			callbackStatus:    constants.PaymentStatusFailed,
			wantPaymentStatus: constants.PaymentStatusExpired,
			wantRechargeState: constants.WalletRechargeStatusExpired,
		},
		{
			name:              "success_to_pending",
			paymentStatus:     constants.PaymentStatusSuccess,
			rechargeStatus:    constants.WalletRechargeStatusSuccess,
			callbackStatus:    constants.PaymentStatusPending,
			wantPaymentStatus: constants.PaymentStatusSuccess,
			wantRechargeState: constants.WalletRechargeStatusSuccess,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			payment, recharge := createWalletRechargeFixture(t, db, tc.paymentStatus, tc.rechargeStatus)

			providerRef := fmt.Sprintf("CALLBACK-%s-%d", tc.name, time.Now().UnixNano())
			updated, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, tc.callbackStatus, providerRef))
			if err != nil {
				t.Fatalf("handle wallet recharge callback failed: %v", err)
			}
			if updated.Status != tc.wantPaymentStatus {
				t.Fatalf("payment status want %s got %s", tc.wantPaymentStatus, updated.Status)
			}

			var refreshedPayment paymentdomain.Payment
			if err := db.First(&refreshedPayment, payment.ID).Error; err != nil {
				t.Fatalf("reload payment failed: %v", err)
			}
			if refreshedPayment.Status != tc.wantPaymentStatus {
				t.Fatalf("reloaded payment status want %s got %s", tc.wantPaymentStatus, refreshedPayment.Status)
			}

			var refreshedRecharge walletdomain.RechargeOrder
			if err := db.First(&refreshedRecharge, recharge.ID).Error; err != nil {
				t.Fatalf("reload recharge failed: %v", err)
			}
			if refreshedRecharge.Status != tc.wantRechargeState {
				t.Fatalf("recharge status want %s got %s", tc.wantRechargeState, refreshedRecharge.Status)
			}
		})
	}
}

func TestWalletRechargeFailedSuccessWaitsForManualConfirmation(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusFailed, constants.WalletRechargeStatusFailed)

	updated, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-SUCCESS-AFTER-FAILED"))
	if err != nil {
		t.Fatalf("handle wallet recharge callback failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, updated.Status)
	}

	var beforeConfirm walletdomain.RechargeOrder
	if err := db.First(&beforeConfirm, recharge.ID).Error; err != nil {
		t.Fatal(err)
	}
	if beforeConfirm.Status == constants.WalletRechargeStatusSuccess {
		t.Fatal("late callback credited closed recharge")
	}
	var credits int64
	if err := db.Model(&walletdomain.Transaction{}).Where("user_id = ?", recharge.UserID).Count(&credits).Error; err != nil {
		t.Fatal(err)
	}
	if credits != 0 {
		t.Fatalf("late callback created %d wallet transactions", credits)
	}
	if updated.ExceptionCode != constants.PaymentExceptionClosedOrderSucceeded {
		t.Fatalf("missing exception: %s", updated.ExceptionCode)
	}
	paidAt := *updated.PaidAt
	for i := 0; i < 2; i++ {
		confirmed, err := svc.ManualConfirmWalletRecharge(ManualConfirmWalletRechargeInput{RechargeID: recharge.ID, PaymentID: payment.ID, AdminID: 1, Remark: "verified"})
		if err != nil {
			t.Fatal(err)
		}
		if !confirmed.PaidAt.Equal(paidAt) || confirmed.ExceptionCode != "" {
			t.Fatal("manual confirmation lost gateway paid time or exception remains")
		}
	}
	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)

	reference := fmt.Sprintf("recharge:%d:success", recharge.ID)
	var txnCount int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", reference).Count(&txnCount).Error; err != nil {
		t.Fatalf("count wallet transaction failed: %v", err)
	}
	if txnCount != 1 {
		t.Fatalf("wallet recharge success transaction count want 1 got %d", txnCount)
	}
}

type failWalletRechargeReloadRepository struct {
	walletcontract.Repository
	getCalls int
}

func (r *failWalletRechargeReloadRepository) GetRechargeOrderByPaymentID(paymentID uint) (*walletdomain.RechargeOrder, error) {
	r.getCalls++
	if r.getCalls > 1 {
		return nil, fmt.Errorf("forced recharge reload failure")
	}
	return r.Repository.GetRechargeOrderByPaymentID(paymentID)
}

type recordingMemberLevelProgressor struct {
	rechargeUserID uint
	rechargeAmount decimal.Decimal
}

func (r *recordingMemberLevelProgressor) OnOrderPaid(uint, decimal.Decimal) error {
	return nil
}

func (r *recordingMemberLevelProgressor) OnRechargeCompleted(userID uint, amount decimal.Decimal) error {
	r.rechargeUserID = userID
	r.rechargeAmount = amount
	return nil
}

func TestWalletRechargeCallbackReloadFailureKeepsNotificationContext(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
	svc.walletRepo = &failWalletRechargeReloadRepository{Repository: svc.walletRepo}
	progressor := &recordingMemberLevelProgressor{}
	svc.SetMemberLevelService(progressor)

	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "CALLBACK-RELOAD-FAILURE")); err != nil {
		t.Fatalf("HandleCallback failed: %v", err)
	}
	if progressor.rechargeUserID != recharge.UserID {
		t.Fatalf("fallback recharge user id = %d, want %d", progressor.rechargeUserID, recharge.UserID)
	}
	if !progressor.rechargeAmount.Equal(recharge.Amount.Decimal) {
		t.Fatalf("fallback recharge amount = %s, want %s", progressor.rechargeAmount, recharge.Amount.String())
	}
}

func TestHandleDujiaoPayWebhookAppliesVerifiedWalletRecharge(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-wallet-paid","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"CNY","fiat_amount":"88.00","tx_id":"0xwallet","paid_at":"2026-07-27T00:00:01Z"}}`,
		payment.ProviderRef,
		recharge.RechargeNo,
	))
	headers := signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret")

	updated, status, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   headers,
		Body:      body,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleDujiaoPayWebhook failed: %v", err)
	}
	if status != constants.PaymentStatusSuccess || updated == nil || updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("webhook result status=%q payment=%+v", status, updated)
	}
	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
}

func TestHandleDujiaoPayWebhookMarksOrderPaid(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel := createDujiaoPayChannelFixture(t, db)
	now := time.Now()
	order := &orderdomain.Order{
		OrderNo:          fmt.Sprintf("DJ-DUJIAOPAY-%d", now.UnixNano()),
		UserID:           1,
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "CNY",
		OriginalAmount:   money.FromDecimal(decimal.NewFromInt(88)),
		TotalAmount:      money.FromDecimal(decimal.NewFromInt(88)),
		OnlinePaidAmount: money.FromDecimal(decimal.NewFromInt(88)),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderDujiaoPay,
		ChannelType:     channel.ChannelType,
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.NewFromInt(88)),
		Currency:        "CNY",
		Status:          constants.PaymentStatusPending,
		GatewayOrderNo:  fmt.Sprintf("PAY-DUJIAOPAY-%d", now.UnixNano()),
		ProviderRef:     fmt.Sprintf("do_order_%d", now.UnixNano()),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-order-paid","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"CNY","fiat_amount":"88.00","tx_id":"0xorder"}}`,
		payment.ProviderRef,
		payment.GatewayOrderNo,
	))
	updated, status, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret"),
		Body:      body,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleDujiaoPayWebhook failed: %v", err)
	}
	if status != constants.PaymentStatusSuccess || updated == nil || updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("webhook result status=%q payment=%+v", status, updated)
	}
	var storedOrder orderdomain.Order
	if err := db.First(&storedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if storedOrder.Status != constants.OrderStatusPaid || storedOrder.PaidAt == nil {
		t.Fatalf("DujiaoPay webhook did not mark order paid: %+v", storedOrder)
	}
}

func TestHandleDujiaoPayWebhookRejectsMismatchedMerchantOrderID(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-wallet-mismatch","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":"WRONG-MERCHANT-ORDER","fiat_currency":"CNY","fiat_amount":"88.00","tx_id":"0xmismatch"}}`,
		payment.ProviderRef,
	))
	headers := signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret")

	if _, _, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   headers,
		Body:      body,
		Context:   context.Background(),
	}); err != ErrPaymentInvalid {
		t.Fatalf("mismatched merchant order error = %v, want ErrPaymentInvalid", err)
	}

	var storedRecharge walletdomain.RechargeOrder
	if err := db.First(&storedRecharge, recharge.ID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if storedRecharge.Status != constants.WalletRechargeStatusPending {
		t.Fatalf("mismatched webhook changed recharge status to %s", storedRecharge.Status)
	}
}

func TestHandleDujiaoPayWebhookAdoptsSignedCurrencyForLegacyPendingPayment(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)
	channel.ConfigJSON["fiat_currency"] = "USD"
	if err := db.Model(channel).Update("config_json", channel.ConfigJSON).Error; err != nil {
		t.Fatalf("update channel fiat currency: %v", err)
	}

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-wallet-legacy-currency","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"USD","fiat_amount":"88.00","tx_id":"0xlegacycurrency"}}`,
		payment.ProviderRef,
		recharge.RechargeNo,
	))
	updated, status, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret"),
		Body:      body,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("legacy DujiaoPay webhook failed: %v", err)
	}
	if status != constants.PaymentStatusSuccess || updated == nil || updated.Currency != "USD" {
		t.Fatalf("legacy webhook status=%q payment=%+v", status, updated)
	}

	var stored paymentdomain.Payment
	if err := db.First(&stored, payment.ID).Error; err != nil {
		t.Fatalf("reload payment: %v", err)
	}
	if stored.Currency != "USD" {
		t.Fatalf("stored currency = %q, want signed legacy currency USD", stored.Currency)
	}
	if got := stored.ProviderPayload[paymentcontract.GatewayPayloadFiatCurrencySent]; got != "USD" {
		t.Fatalf("stored fiat currency snapshot = %#v, want USD", got)
	}
}

func TestHandleDujiaoPayWebhookKeepsStrictCurrencyCheckForSnapshottedPayment(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel, payment, recharge := createDujiaoPayWalletWebhookFixture(t, db)
	payment.ProviderPayload = jsonmap.JSON{
		paymentcontract.GatewayPayloadFiatCurrencySent: "CNY",
	}
	if err := db.Model(payment).Update("provider_payload", payment.ProviderPayload).Error; err != nil {
		t.Fatalf("store payment fiat currency snapshot: %v", err)
	}

	body := []byte(fmt.Sprintf(
		`{"event_id":"evt-wallet-strict-currency","event_type":"order.paid","event_version":"v1","created_at":"2026-07-27T00:00:00Z","data":{"order_id":%q,"merchant_order_id":%q,"fiat_currency":"USD","fiat_amount":"88.00","tx_id":"0xstrictcurrency"}}`,
		payment.ProviderRef,
		recharge.RechargeNo,
	))
	if _, _, err := svc.HandleDujiaoPayWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   signDujiaoPayWebhook(body, "test-dujiaopay-webhook-secret"),
		Body:      body,
		Context:   context.Background(),
	}); err != ErrPaymentCurrencyMismatch {
		t.Fatalf("snapshotted currency mismatch error = %v, want ErrPaymentCurrencyMismatch", err)
	}

	var stored paymentdomain.Payment
	if err := db.First(&stored, payment.ID).Error; err != nil {
		t.Fatalf("reload payment: %v", err)
	}
	if stored.Status != constants.PaymentStatusPending || stored.Currency != "CNY" {
		t.Fatalf("strict mismatch changed payment: %+v", stored)
	}
}

func createDujiaoPayWalletWebhookFixture(t *testing.T, db *gorm.DB) (*paymentdomain.PaymentChannel, *paymentdomain.Payment, *walletdomain.RechargeOrder) {
	t.Helper()
	channel := createDujiaoPayChannelFixture(t, db)
	now := time.Now()
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusPending, constants.WalletRechargeStatusPending)
	providerRef := fmt.Sprintf("do_wallet_%d", now.UnixNano())
	if err := db.Model(payment).Updates(map[string]interface{}{
		"channel_id":       channel.ID,
		"provider_type":    constants.PaymentProviderDujiaoPay,
		"channel_type":     channel.ChannelType,
		"interaction_mode": constants.PaymentInteractionRedirect,
		"gateway_order_no": recharge.RechargeNo,
		"provider_ref":     providerRef,
	}).Error; err != nil {
		t.Fatalf("update DujiaoPay payment fixture failed: %v", err)
	}
	payment.ChannelID = channel.ID
	payment.ProviderType = constants.PaymentProviderDujiaoPay
	payment.ChannelType = channel.ChannelType
	payment.InteractionMode = constants.PaymentInteractionRedirect
	payment.GatewayOrderNo = recharge.RechargeNo
	payment.ProviderRef = providerRef
	return channel, payment, recharge
}

func createDujiaoPayChannelFixture(t *testing.T, db *gorm.DB) *paymentdomain.PaymentChannel {
	t.Helper()
	now := time.Now()
	channel := &paymentdomain.PaymentChannel{
		Name:            "DujiaoPay test",
		ProviderType:    constants.PaymentProviderDujiaoPay,
		ChannelType:     "tron-usdt",
		InteractionMode: constants.PaymentInteractionRedirect,
		ConfigJSON: jsonmap.JSON{
			"api_base_url":   "https://pay.example.test",
			"api_key_id":     "test-key",
			"api_secret":     "test-api-secret",
			"webhook_secret": "test-dujiaopay-webhook-secret",
			"order_mode":     constants.PaymentDujiaoPayOrderModeTransaction,
			"chain":          "tron",
			"token_id":       "tron-usdt",
			"fiat_currency":  "CNY",
		},
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create DujiaoPay channel failed: %v", err)
	}
	return channel
}

func signDujiaoPayWebhook(body []byte, secret string) map[string]string {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "."))
	_, _ = mac.Write(body)
	return map[string]string{
		"DJP-Webhook-Timestamp": timestamp,
		"DJP-Webhook-Signature": hex.EncodeToString(mac.Sum(nil)),
	}
}

func createWalletRechargeFixture(t *testing.T, db *gorm.DB, paymentStatus string, rechargeStatus string) (*paymentdomain.Payment, *walletdomain.RechargeOrder) {
	t.Helper()
	now := time.Now()
	payment := &paymentdomain.Payment{
		OrderID:         0,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeWechat,
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(decimal.NewFromInt(88)),
		FeeRate:         money.FromDecimal(decimal.Zero),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		Currency:        "CNY",
		Status:          paymentStatus,
		ProviderRef:     fmt.Sprintf("RECHARGE-PAY-%d", now.UnixNano()),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if paymentStatus == constants.PaymentStatusSuccess {
		payment.PaidAt = &now
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	recharge := &walletdomain.RechargeOrder{
		RechargeNo:      fmt.Sprintf("WRTEST%d", now.UnixNano()),
		UserID:          1,
		PaymentID:       payment.ID,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeWechat,
		InteractionMode: constants.PaymentInteractionQR,
		Amount:          money.FromDecimal(decimal.NewFromInt(88)),
		PayableAmount:   money.FromDecimal(decimal.NewFromInt(88)),
		FeeRate:         money.FromDecimal(decimal.Zero),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		Currency:        "CNY",
		Status:          rechargeStatus,
		Remark:          "test",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if rechargeStatus == constants.WalletRechargeStatusSuccess {
		recharge.PaidAt = &now
	}
	if err := db.Create(recharge).Error; err != nil {
		t.Fatalf("create recharge failed: %v", err)
	}
	return payment, recharge
}

func buildWalletRechargeCallbackInput(payment *paymentdomain.Payment, recharge *walletdomain.RechargeOrder, status string, providerRef string) PaymentCallbackInput {
	return PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     recharge.RechargeNo,
		ChannelID:   payment.ChannelID,
		Status:      status,
		ProviderRef: providerRef,
		Amount:      payment.Amount,
		Currency:    payment.Currency,
		PaidAt:      ptrTime(time.Now()),
		Payload: jsonmap.JSON{
			"provider_ref": providerRef,
			"status":       status,
		},
	}
}

func assertWalletRechargeSuccessState(t *testing.T, db *gorm.DB, paymentID uint, rechargeID uint, userID uint, rechargeAmount decimal.Decimal) {
	t.Helper()

	var refreshedPayment paymentdomain.Payment
	if err := db.First(&refreshedPayment, paymentID).Error; err != nil {
		t.Fatalf("reload payment failed: %v", err)
	}
	if refreshedPayment.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want %s got %s", constants.PaymentStatusSuccess, refreshedPayment.Status)
	}
	if refreshedPayment.PaidAt == nil {
		t.Fatalf("payment should set paid_at")
	}

	var refreshedRecharge walletdomain.RechargeOrder
	if err := db.First(&refreshedRecharge, rechargeID).Error; err != nil {
		t.Fatalf("reload recharge failed: %v", err)
	}
	if refreshedRecharge.Status != constants.WalletRechargeStatusSuccess {
		t.Fatalf("recharge status want %s got %s", constants.WalletRechargeStatusSuccess, refreshedRecharge.Status)
	}
	if refreshedRecharge.PaidAt == nil {
		t.Fatalf("recharge should set paid_at")
	}

	var account walletdomain.Account
	if err := db.Where("user_id = ?", userID).First(&account).Error; err != nil {
		t.Fatalf("reload wallet account failed: %v", err)
	}
	if !account.Balance.Decimal.Equal(rechargeAmount) {
		t.Fatalf("wallet balance want %s got %s", rechargeAmount.String(), account.Balance.String())
	}
}

func ptrTime(v time.Time) *time.Time {
	return &v
}

func createUnderpaidChannel(t *testing.T, db *gorm.DB, svc *PaymentService, name, channelType string) *paymentdomain.PaymentChannel {
	t.Helper()
	now := time.Now()
	channel := &paymentdomain.PaymentChannel{
		Name: name, ProviderType: constants.PaymentProviderOfficial, ChannelType: channelType,
		InteractionMode: constants.PaymentInteractionQR,
		FeeRate:         money.FromDecimal(decimal.Zero), FixedFee: money.FromDecimal(decimal.Zero),
		ConfigJSON: jsonmap.JSON{}, IsActive: true, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create payment channel failed: %v", err)
	}
	registerTestGateway(t, svc, channel.ProviderType, channel.ChannelType, emptyProviderRefProvider{})
	return channel
}

func createUnderpaidOrder(t *testing.T, db *gorm.DB, orderNo string, userID uint, total int64) *orderdomain.Order {
	t.Helper()
	now := time.Now()
	order := &orderdomain.Order{
		OrderNo: orderNo, UserID: userID, Status: constants.OrderStatusPendingPayment, Currency: "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(total)), TotalAmount: money.FromDecimal(decimal.NewFromInt(total)),
		DiscountAmount: money.FromDecimal(decimal.Zero), PromotionDiscountAmount: money.FromDecimal(decimal.Zero),
		WalletPaidAmount: money.FromDecimal(decimal.Zero), OnlinePaidAmount: money.FromDecimal(decimal.NewFromInt(total)),
		RefundedAmount: money.FromDecimal(decimal.Zero), CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	return order
}

func walletBalance(t *testing.T, db *gorm.DB, userID uint) string {
	t.Helper()
	var account walletdomain.Account
	if err := db.Where("user_id = ?", userID).First(&account).Error; err != nil {
		t.Fatalf("load wallet account failed: %v", err)
	}
	return account.Balance.StringFixed(2)
}

// 余额 5 + 渠道 A 在线 10 混合支付后切到渠道 B，余额被退回、在线应付额抬到 15。
// 此时旧的 A 链接在网关侧仍可支付，只付 10 不得履约整单。
func TestSupersededPaymentUnderpaidDoesNotFulfillOrder(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()

	user := &userdomain.User{
		Email: "underpaid@example.com", PasswordHash: "hash", Status: constants.UserStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	if err := db.Create(&walletdomain.Account{
		UserID: user.ID, Balance: money.FromDecimal(decimal.NewFromInt(5)), CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create wallet account failed: %v", err)
	}

	channelA := createUnderpaidChannel(t, db, svc, "Underpaid Gateway A", constants.PaymentChannelTypeWechat)
	channelB := createUnderpaidChannel(t, db, svc, "Underpaid Gateway B", constants.PaymentChannelTypeAlipay)
	order := createUnderpaidOrder(t, db, "DJUNDERPAID001", user.ID, 15)

	resultA, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelA.ID, UseBalance: true, Context: context.Background(),
	})
	if err != nil {
		t.Fatalf("create payment on channel A failed: %v", err)
	}
	if got := resultA.Payment.Amount.StringFixed(2); got != "10.00" {
		t.Fatalf("channel A payment amount want 10.00 got %s", got)
	}

	if _, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelB.ID, UseBalance: false, Context: context.Background(),
	}); err != nil {
		t.Fatalf("switch to channel B failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "5.00" {
		t.Fatalf("balance want 5.00 after switching to online payment got %s", got)
	}

	var supersededA paymentdomain.Payment
	if err := db.First(&supersededA, resultA.Payment.ID).Error; err != nil {
		t.Fatalf("reload channel A payment failed: %v", err)
	}
	if supersededA.SupersededAt == nil {
		t.Fatalf("channel A payment should be superseded: %+v", supersededA)
	}

	paid, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: supersededA.ID, OrderNo: order.OrderNo, ChannelID: channelA.ID,
		Status: constants.PaymentStatusSuccess, Amount: supersededA.Amount, Currency: "CNY", ProviderRef: "underpaid-ref",
	})
	if err != nil {
		t.Fatalf("handle underpaid callback failed: %v", err)
	}
	if paid.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status want success got %s", paid.Status)
	}
	if paid.ExceptionCode != constants.PaymentExceptionUnderpaidSucceeded {
		t.Fatalf("exception code want %s got %s", constants.PaymentExceptionUnderpaidSucceeded, paid.ExceptionCode)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if reloadedOrder.Status != constants.OrderStatusPendingPayment || reloadedOrder.PaidAt != nil {
		t.Fatalf("underpaid callback must not fulfill the order: %+v", reloadedOrder)
	}

	// 用户实付的 10 元转入余额，加上退回的 5 元刚好可以补齐这一单。
	if got := walletBalance(t, db, user.ID); got != "15.00" {
		t.Fatalf("balance want 15.00 after underpaid credit got %s", got)
	}
	var credits []walletdomain.Transaction
	if err := db.Where("user_id = ? AND type = ?", user.ID, constants.WalletTxnTypeOrderUnderpaidCredit).Find(&credits).Error; err != nil {
		t.Fatalf("load underpaid credit transactions failed: %v", err)
	}
	if len(credits) != 1 || credits[0].Amount.StringFixed(2) != "10.00" {
		t.Fatalf("underpaid credit transactions unexpected: %+v", credits)
	}

	// 重复回调不得重复入账。
	if _, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: supersededA.ID, OrderNo: order.OrderNo, ChannelID: channelA.ID,
		Status: constants.PaymentStatusSuccess, Amount: supersededA.Amount, Currency: "CNY", ProviderRef: "underpaid-ref",
	}); err != nil {
		t.Fatalf("replay underpaid callback failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "15.00" {
		t.Fatalf("balance want 15.00 after replayed callback got %s", got)
	}

	// 余额补齐后用户可以正常完成订单。
	settled, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, UseBalance: true, Context: context.Background(),
	})
	if err != nil {
		t.Fatalf("settle order with wallet balance failed: %v", err)
	}
	if !settled.OrderPaid {
		t.Fatalf("order should be paid by wallet balance: %+v", settled)
	}
	if got := walletBalance(t, db, user.ID); got != "0.00" {
		t.Fatalf("balance want 0.00 after settling the order got %s", got)
	}
}

// 游客订单没有钱包账户：同样不得履约，只留异常码等待人工处理。
func TestUnderpaidGuestOrderIsNotFulfilled(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel := createUnderpaidChannel(t, db, svc, "Guest Underpaid Gateway", constants.PaymentChannelTypeWechat)
	order := createUnderpaidOrder(t, db, "DJUNDERPAID002", 0, 15)

	now := time.Now()
	stale := &paymentdomain.Payment{
		OrderID: order.ID, ChannelID: channel.ID, ProviderType: channel.ProviderType, ChannelType: channel.ChannelType,
		InteractionMode: channel.InteractionMode, Amount: money.FromDecimal(decimal.NewFromInt(10)),
		FeeAmount: money.FromDecimal(decimal.Zero), FeePolicy: constants.PaymentFeePolicyNone,
		Currency: "CNY", Status: constants.PaymentStatusPending, QRCode: "stale-link",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(stale).Error; err != nil {
		t.Fatalf("create stale payment failed: %v", err)
	}

	paid, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: stale.ID, OrderNo: order.OrderNo, ChannelID: channel.ID,
		Status: constants.PaymentStatusSuccess, Amount: stale.Amount, Currency: "CNY", ProviderRef: "guest-underpaid-ref",
	})
	if err != nil {
		t.Fatalf("handle guest underpaid callback failed: %v", err)
	}
	if paid.ExceptionCode != constants.PaymentExceptionUnderpaidSucceeded {
		t.Fatalf("exception code want %s got %s", constants.PaymentExceptionUnderpaidSucceeded, paid.ExceptionCode)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if reloadedOrder.Status != constants.OrderStatusPendingPayment || reloadedOrder.PaidAt != nil {
		t.Fatalf("guest underpaid callback must not fulfill the order: %+v", reloadedOrder)
	}
}

// 足额支付不受影响：金额守恒校验只拦欠额，不改变正常履约路径。
func TestFullyPaidCallbackStillFulfillsOrder(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel := createUnderpaidChannel(t, db, svc, "Full Amount Gateway", constants.PaymentChannelTypeWechat)
	order := createUnderpaidOrder(t, db, "DJUNDERPAID003", 0, 15)

	created, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channel.ID, Context: context.Background(),
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	paid, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: created.Payment.ID, OrderNo: order.OrderNo, ChannelID: channel.ID,
		Status: constants.PaymentStatusSuccess, Amount: created.Payment.Amount, Currency: "CNY", ProviderRef: "full-ref",
	})
	if err != nil {
		t.Fatalf("handle full amount callback failed: %v", err)
	}
	if paid.ExceptionCode != "" {
		t.Fatalf("full amount payment should not be flagged, got %s", paid.ExceptionCode)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if reloadedOrder.Status != constants.OrderStatusPaid || reloadedOrder.PaidAt == nil {
		t.Fatalf("full amount payment should fulfill the order: %+v", reloadedOrder)
	}
}

// 余额分配在"用余额 → 改在线 → 再用余额"之间来回切换时，每一轮都必须真实扣款。
// 轮次幂等键缺失时第二轮会命中上一轮早已退回的流水，订单被标记为已用余额、钱包却没扣钱。
func TestWalletBalanceReappliedAfterReleaseDebitsAgain(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	now := time.Now()

	user := &userdomain.User{
		Email: "reapply@example.com", PasswordHash: "hash", Status: constants.UserStatusActive,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	if err := db.Create(&walletdomain.Account{
		UserID: user.ID, Balance: money.FromDecimal(decimal.NewFromInt(5)), CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create wallet account failed: %v", err)
	}

	channelA := createUnderpaidChannel(t, db, svc, "Reapply Gateway A", constants.PaymentChannelTypeWechat)
	channelB := createUnderpaidChannel(t, db, svc, "Reapply Gateway B", constants.PaymentChannelTypeAlipay)
	order := createUnderpaidOrder(t, db, "DJUNDERPAID004", user.ID, 15)

	if _, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelA.ID, UseBalance: true, Context: context.Background(),
	}); err != nil {
		t.Fatalf("first wallet allocation failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "0.00" {
		t.Fatalf("balance want 0.00 after first allocation got %s", got)
	}

	if _, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelB.ID, UseBalance: false, Context: context.Background(),
	}); err != nil {
		t.Fatalf("switch to online payment failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "5.00" {
		t.Fatalf("balance want 5.00 after release got %s", got)
	}

	result, err := svc.CreatePayment(CreatePaymentInput{
		OrderID: order.ID, ChannelID: channelA.ID, UseBalance: true, Context: context.Background(),
	})
	if err != nil {
		t.Fatalf("second wallet allocation failed: %v", err)
	}
	if got := walletBalance(t, db, user.ID); got != "0.00" {
		t.Fatalf("balance want 0.00 after re-applying the balance got %s", got)
	}
	if got := result.WalletPaidAmount.StringFixed(2); got != "5.00" {
		t.Fatalf("wallet_paid_amount want 5.00 got %s", got)
	}
	if got := result.Payment.Amount.StringFixed(2); got != "10.00" {
		t.Fatalf("online payment amount want 10.00 got %s", got)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if got := reloadedOrder.WalletPaidAmount.StringFixed(2); got != "5.00" {
		t.Fatalf("order wallet_paid_amount want 5.00 got %s", got)
	}
}

func TestPaymentCoveredOrderAmount(t *testing.T) {
	tests := []struct {
		name      string
		amount    string
		feeAmount string
		feePolicy string
		want      string
	}{
		{name: "no fee", amount: "15.00", feeAmount: "0", feePolicy: constants.PaymentFeePolicyNone, want: "15"},
		{name: "merchant absorbed", amount: "100.00", feeAmount: "3.00", feePolicy: constants.PaymentFeePolicyMerchantAbsorbed, want: "100"},
		{name: "customer surcharge", amount: "103.00", feeAmount: "3.00", feePolicy: constants.PaymentFeePolicyCustomerSurcharge, want: "100"},
		{name: "legacy customer surcharge", amount: "103.00", feeAmount: "3.00", feePolicy: constants.PaymentFeePolicyLegacyCustomerSurcharge, want: "100"},
		{name: "missing policy snapshot with fee", amount: "103.00", feeAmount: "3.00", feePolicy: "", want: "100"},
		{name: "missing policy snapshot without fee", amount: "100.00", feeAmount: "0", feePolicy: "", want: "100"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			payment := &paymentdomain.Payment{
				Amount:    money.FromDecimal(decimal.RequireFromString(tt.amount)),
				FeeAmount: money.FromDecimal(decimal.RequireFromString(tt.feeAmount)),
				FeePolicy: tt.feePolicy,
			}
			if got := paymentCoveredOrderAmount(payment, decimal.Zero); got.String() != tt.want {
				t.Fatalf("paymentCoveredOrderAmount() = %s, want %s", got.String(), tt.want)
			}
		})
	}
}

// TestPaymentCoveredOrderAmountWithExchangeRateFullPayment 验证换汇渠道（如 Stripe
// 配置 target_currency=GBP、exchange_rate=0.11，订单 1 CNY 换算成 0.11 GBP 下单）
// 足额支付时，按渠道汇率把回调金额折算回订单币种，能正确判定覆盖了订单应付额，
// 不会拿 GBP 数值直接跟 CNY 总额硬比而误判为金额不足。
func TestPaymentCoveredOrderAmountWithExchangeRateFullPayment(t *testing.T) {
	payment := &paymentdomain.Payment{
		Amount:    money.FromDecimal(decimal.RequireFromString("0.11")),
		FeeAmount: money.FromDecimal(decimal.Zero),
		FeePolicy: constants.PaymentFeePolicyNone,
		Currency:  "GBP",
		ProviderPayload: jsonmap.JSON{
			"original_amount":   "1",
			"original_currency": "CNY",
			"exchange_rate":     "0.11",
		},
	}
	callbackAmount := decimal.RequireFromString("0.11")
	got := paymentCoveredOrderAmount(payment, callbackAmount)
	want := decimal.RequireFromString("1")
	if !got.Equal(want) {
		t.Fatalf("paymentCoveredOrderAmount() = %s, want %s", got.String(), want.String())
	}
}

// TestStripeExchangeRateFullPaymentFulfillsOrder 验证 Stripe 渠道配置了
// target_currency=GBP、exchange_rate=0.11（订单 1 CNY 换算成 0.11 GBP 下单），webhook
// 回调返回 GBP 原值 0.11 时，应按汇率折算回 1 CNY 判定为足额支付，而不是把 0.11 直接
// 当 CNY 数值比较误判为欠款。
func TestStripeExchangeRateFullPaymentFulfillsOrder(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel := createUnderpaidChannel(t, db, svc, "Stripe GBP", constants.PaymentChannelTypeStripe)
	order := createUnderpaidOrder(t, db, "STRIPE_GBP_FULL", 1, 1)

	now := time.Now()
	payment := &paymentdomain.Payment{
		OrderID: order.ID, ChannelID: channel.ID, ProviderType: channel.ProviderType, ChannelType: channel.ChannelType,
		InteractionMode: channel.InteractionMode,
		Amount:          money.FromDecimal(decimal.RequireFromString("0.11")),
		FeeAmount:       money.FromDecimal(decimal.Zero), FeePolicy: constants.PaymentFeePolicyNone,
		Currency: "GBP",
		Status:   constants.PaymentStatusPending,
		ProviderPayload: jsonmap.JSON{
			"original_amount":   "1",
			"original_currency": "CNY",
			"exchange_rate":     "0.11",
		},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	paid, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: payment.ID, OrderNo: order.OrderNo, ChannelID: channel.ID,
		Status: constants.PaymentStatusSuccess,
		Amount: money.FromDecimal(decimal.RequireFromString("0.11")), Currency: "GBP",
		ProviderRef: "stripe-gbp-full-ref",
	})
	if err != nil {
		t.Fatalf("handle stripe gbp full payment callback failed: %v", err)
	}
	if paid.ExceptionCode != "" {
		t.Fatalf("stripe gbp full payment should not be flagged, got exception_code=%s", paid.ExceptionCode)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if reloadedOrder.Status != constants.OrderStatusPaid || reloadedOrder.PaidAt == nil {
		t.Fatalf("stripe gbp full payment must fulfill the order, got status=%s paid_at=%v", reloadedOrder.Status, reloadedOrder.PaidAt)
	}
}

// TestStripeExchangeRateUnderpaidCallbackRejected 验证 Stripe GBP 换汇场景（订单 1
// CNY，应收 0.11 GBP，实际回调只有 0.05 GBP）被 validateCallbackPaymentFacts 精确
// 匹配直接拒绝——法币网关同样不允许少付，回调金额必须精确等于创建时的 payment.Amount。
func TestStripeExchangeRateUnderpaidCallbackRejected(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	channel := createUnderpaidChannel(t, db, svc, "Stripe GBP Underpaid", constants.PaymentChannelTypeStripe)
	order := createUnderpaidOrder(t, db, "STRIPE_GBP_UNDERPAID", 1, 1)

	now := time.Now()
	payment := &paymentdomain.Payment{
		OrderID: order.ID, ChannelID: channel.ID, ProviderType: channel.ProviderType, ChannelType: channel.ChannelType,
		InteractionMode: channel.InteractionMode,
		Amount:          money.FromDecimal(decimal.RequireFromString("0.11")),
		FeeAmount:       money.FromDecimal(decimal.Zero), FeePolicy: constants.PaymentFeePolicyNone,
		Currency: "GBP",
		Status:   constants.PaymentStatusPending,
		ProviderPayload: jsonmap.JSON{
			"original_amount":   "1",
			"original_currency": "CNY",
			"exchange_rate":     "0.11",
		},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	_, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: payment.ID, OrderNo: order.OrderNo, ChannelID: channel.ID,
		Status: constants.PaymentStatusSuccess,
		Amount: money.FromDecimal(decimal.RequireFromString("0.05")), Currency: "GBP",
		ProviderRef: "stripe-gbp-underpaid-ref",
	})
	if err != ErrPaymentAmountMismatch {
		t.Fatalf("stripe gbp underpaid callback should be rejected with ErrPaymentAmountMismatch, got: %v", err)
	}

	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	if reloadedOrder.Status != constants.OrderStatusPendingPayment || reloadedOrder.PaidAt != nil {
		t.Fatalf("rejected stripe gbp payment must not fulfill order, got status=%s paid_at=%v", reloadedOrder.Status, reloadedOrder.PaidAt)
	}
}

type recordingResellerAccounting struct{ orderIDs []uint }

func (r *recordingResellerAccounting) PostOrderProfit(_ resellercontract.AccountingLedgerStore, order *orderdomain.Order, _ *paymentdomain.Payment) error {
	r.orderIDs = append(r.orderIDs, order.ID)
	return nil
}

// 余额全额支付与在线支付回调一样要入账分销利润，否则分销站余额支付的订单利润丢失。
func TestCreatePaymentWalletFullAmountPostsResellerProfit(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	accounting := &recordingResellerAccounting{}
	svc.resellerAccounting = accounting
	now := time.Now()
	user := &userdomain.User{Email: "wallet_reseller@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
	order := &orderdomain.Order{
		OrderNo:     "DJTESTWALLETRESELLER",
		UserID:      user.ID,
		Status:      constants.OrderStatusPendingPayment,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.NewFromInt(50)),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	if err := db.Create(&walletdomain.Account{UserID: user.ID, Balance: money.FromDecimal(decimal.NewFromInt(100))}).Error; err != nil {
		t.Fatalf("create wallet account failed: %v", err)
	}
	if _, err := svc.CreatePayment(CreatePaymentInput{OrderID: order.ID, UseBalance: true}); err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	if len(accounting.orderIDs) != 1 || accounting.orderIDs[0] != order.ID {
		t.Fatalf("expected reseller profit posted once for order %d, got %v", order.ID, accounting.orderIDs)
	}
}

type failingAffiliate struct{}

func (failingAffiliate) HandleOrderPaid(uint) error { return errors.New("db busy") }

type affiliateRetryQueue struct {
	paymentcontract.Queue
	retried []uint
}

func (q *affiliateRetryQueue) Enabled() bool                         { return true }
func (q *affiliateRetryQueue) EnqueueOrderAutoFulfill(uint) error    { return nil }
func (q *affiliateRetryQueue) EnqueueStatusEmail(uint, string) error { return nil }
func (q *affiliateRetryQueue) EnqueueTimeoutCancel(uint, time.Duration) error {
	return nil
}
func (q *affiliateRetryQueue) EnqueueAffiliateOrderPaid(orderID uint) error {
	q.retried = append(q.retried, orderID)
	return nil
}

// 支付已提交后佣金写入失败，必须交给队列重试，而不是只记日志导致佣金永久丢失。
func TestEnqueueOrderPaidAsyncRetriesFailedAffiliateCommission(t *testing.T) {
	queue := &affiliateRetryQueue{}
	svc := &PaymentService{affiliateSvc: failingAffiliate{}, queue: queue}
	order := &orderdomain.Order{ID: 42, Items: []orderdomain.OrderItem{{FulfillmentType: constants.FulfillmentTypeAuto}}}
	svc.enqueueOrderPaidAsync(order, nil, zap.NewNop().Sugar())
	if len(queue.retried) != 1 || queue.retried[0] != 42 {
		t.Fatalf("expected affiliate retry enqueued for order 42, got %v", queue.retried)
	}
}

func TestManualConfirmWalletRechargeCreditsOnce(t *testing.T) {
	for _, status := range []string{constants.WalletRechargeStatusPending, constants.WalletRechargeStatusExpired, constants.WalletRechargeStatusFailed} {
		t.Run(status, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			payment, recharge := createWalletRechargeFixture(t, db, status, status)
			if _, err := svc.ManualConfirmWalletRecharge(ManualConfirmWalletRechargeInput{RechargeID: recharge.ID, PaymentID: payment.ID}); !errors.Is(err, ErrPaymentInvalid) {
				t.Fatalf("missing admin: %v", err)
			}
			for i := 0; i < 2; i++ {
				if _, err := svc.ManualConfirmWalletRecharge(ManualConfirmWalletRechargeInput{RechargeID: recharge.ID, PaymentID: payment.ID, AdminID: 1, Remark: "verified"}); err != nil {
					t.Fatal(err)
				}
			}
			assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
		})
	}
}

func TestWalletRechargeConcurrentLateCallbacksAndManualConfirmCreditOnce(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })
	payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusExpired, constants.WalletRechargeStatusExpired)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var err error
			if i%2 == 0 {
				_, err = svc.ManualConfirmWalletRecharge(ManualConfirmWalletRechargeInput{RechargeID: recharge.ID, PaymentID: payment.ID, AdminID: 1, Remark: "verified"})
			} else {
				_, err = svc.HandleCallback(buildWalletRechargeCallbackInput(payment, recharge, constants.PaymentStatusSuccess, "LATE-SUCCESS"))
			}
			if err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
	var count int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", fmt.Sprintf("recharge:%d:success", recharge.ID)).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("wallet credits: %d", count)
	}
}

func TestManualConfirmWalletRechargeValidatesPaymentAndRecordsProviderRef(t *testing.T) {
	for _, existingRef := range []string{"", "GATEWAY-ORDER-123"} {
		t.Run(existingRef, func(t *testing.T) {
			svc, db := setupPaymentServiceWalletTest(t)
			payment, recharge := createWalletRechargeFixture(t, db, constants.PaymentStatusExpired, constants.WalletRechargeStatusExpired)
			if err := db.Model(payment).Update("provider_ref", existingRef).Error; err != nil {
				t.Fatal(err)
			}
			input := ManualConfirmWalletRechargeInput{RechargeID: recharge.ID, AdminID: 1, ProviderRef: " TX-HASH-001 ", Remark: "verified receipt"}
			if _, err := svc.ManualConfirmWalletRecharge(input); !errors.Is(err, ErrPaymentInvalid) {
				t.Fatalf("missing payment: %v", err)
			}
			input.PaymentID = payment.ID + 1
			if _, err := svc.ManualConfirmWalletRecharge(input); !errors.Is(err, ErrPaymentInvalid) {
				t.Fatalf("other payment: %v", err)
			}
			var count int64
			if err := db.Model(&walletdomain.Transaction{}).Count(&count).Error; err != nil {
				t.Fatal(err)
			}
			if count != 0 {
				t.Fatal("invalid payment credited wallet")
			}
			input.PaymentID = payment.ID
			if _, err := svc.ManualConfirmWalletRecharge(input); err != nil {
				t.Fatal(err)
			}
			var updated paymentdomain.Payment
			if err := db.First(&updated, payment.ID).Error; err != nil {
				t.Fatal(err)
			}
			wantRef := existingRef
			if wantRef == "" {
				wantRef = "TX-HASH-001"
			}
			if updated.ProviderRef != wantRef {
				t.Fatalf("provider ref: %s", updated.ProviderRef)
			}
			audit, ok := updated.ProviderPayload["manual_confirm"].(map[string]interface{})
			if !ok || audit["provider_ref"] != "TX-HASH-001" || audit["remark"] != input.Remark {
				t.Fatalf("audit: %+v", updated.ProviderPayload)
			}
			assertWalletRechargeSuccessState(t, db, payment.ID, recharge.ID, recharge.UserID, recharge.Amount.Decimal)
		})
	}
}

type fakeUnifiedBalanceBridge struct {
	mu               sync.Mutex
	balance          map[uint]decimal.Decimal
	debits           map[string]decimal.Decimal
	credits          map[string]decimal.Decimal
	creditFailCnt    int
	debitDropRespCnt int
	queryFailCnt     int
	queryCalls       int
	debitStarted     chan string
	debitRelease     chan struct{}
	debitOps         []string
	creditOps        []string
}

func newFakeUnifiedBalanceBridge(initial map[uint]string) *fakeUnifiedBalanceBridge {
	b := &fakeUnifiedBalanceBridge{
		balance: make(map[uint]decimal.Decimal, len(initial)),
		debits:  make(map[string]decimal.Decimal),
		credits: make(map[string]decimal.Decimal),
	}
	for uid, val := range initial {
		b.balance[uid] = decimal.RequireFromString(val)
	}
	return b
}

func (f *fakeUnifiedBalanceBridge) Enabled() bool { return true }

func (f *fakeUnifiedBalanceBridge) SiteCurrency() string { return "CNY" }

func (f *fakeUnifiedBalanceBridge) FetchBalance(_ context.Context, userID uint, _ string) (money.Amount, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return money.FromDecimal(f.balance[userID]), true, nil
}

func (f *fakeUnifiedBalanceBridge) Credit(_ context.Context, userID uint, amount money.Amount, _ string, opID, _ string) (money.Amount, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.creditFailCnt > 0 {
		f.creditFailCnt--
		return money.Amount{}, errors.New("simulated newapi credit failure")
	}
	if _, exists := f.credits[opID]; exists {
		return money.FromDecimal(f.balance[userID]), nil
	}
	f.creditOps = append(f.creditOps, opID)
	f.credits[opID] = amount.Decimal.Round(2)
	f.balance[userID] = f.balance[userID].Add(amount.Decimal.Round(2)).Round(2)
	return money.FromDecimal(f.balance[userID]), nil
}

func (f *fakeUnifiedBalanceBridge) Debit(_ context.Context, userID uint, maxAmount money.Amount, _ string, allowPartial bool, opID, _ string) (money.Amount, money.Amount, bool, error) {
	if f.debitStarted != nil {
		select {
		case f.debitStarted <- opID:
		default:
		}
	}
	if f.debitRelease != nil {
		<-f.debitRelease
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, rolledBack := f.credits[opID+":rollback"]; rolledBack {
		return money.Amount{}, money.Amount{}, false, errors.New("operation_rolled_back")
	}
	if prev, exists := f.debits[opID]; exists {
		return money.FromDecimal(prev), money.FromDecimal(f.balance[userID]), true, nil
	}
	f.debitOps = append(f.debitOps, opID)
	avail := f.balance[userID]
	req := maxAmount.Decimal.Round(2)
	if !allowPartial && avail.LessThan(req) {
		return money.Amount{}, money.FromDecimal(avail), false, walletcontract.ErrInsufficientBalance
	}
	deduct := avail
	if deduct.GreaterThan(req) {
		deduct = req
	}
	if deduct.LessThanOrEqual(decimal.Zero) {
		return money.FromDecimal(decimal.Zero), money.FromDecimal(avail), false, nil
	}
	f.debits[opID] = deduct
	f.balance[userID] = avail.Sub(deduct).Round(2)
	if f.debitDropRespCnt > 0 {
		// Simulate gateway committed debit but HTTP response was lost in transit.
		f.debitDropRespCnt--
		return money.Amount{}, money.Amount{}, false, errors.New("simulated network timeout after debit")
	}
	return money.FromDecimal(deduct), money.FromDecimal(f.balance[userID]), false, nil
}

func (f *fakeUnifiedBalanceBridge) QueryOp(_ context.Context, userID uint, opID, kind, _ string) (*walletcontract.UnifiedOpAuthorityStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queryCalls++
	if f.queryFailCnt > 0 {
		f.queryFailCnt--
		return nil, errors.New("simulated transient query error")
	}
	if _, rolledBack := f.credits[opID+":rollback"]; rolledBack {
		return &walletcontract.UnifiedOpAuthorityStatus{
			Found:   true,
			Status:  "rolled_back",
			Amount:  money.FromDecimal(f.debits[opID]),
			Balance: money.FromDecimal(f.balance[userID]),
		}, nil
	}
	if amt, ok := f.debits[opID]; ok && (kind == "" || kind == "wallet_debit") {
		return &walletcontract.UnifiedOpAuthorityStatus{
			Found:   true,
			Status:  "debited",
			Amount:  money.FromDecimal(amt),
			Balance: money.FromDecimal(f.balance[userID]),
		}, nil
	}
	if amt, ok := f.credits[opID]; ok && (kind == "" || kind == "wallet_credit") {
		return &walletcontract.UnifiedOpAuthorityStatus{
			Found:   true,
			Status:  "credited",
			Amount:  money.FromDecimal(amt),
			Balance: money.FromDecimal(f.balance[userID]),
		}, nil
	}
	return &walletcontract.UnifiedOpAuthorityStatus{
		Found:   false,
		Status:  "not_found",
		Balance: money.FromDecimal(f.balance[userID]),
	}, nil
}

func (f *fakeUnifiedBalanceBridge) Redeem(_ context.Context, _ uint, _, _ string) (*walletcontract.UnifiedBalanceRedeemResult, error) {
	return nil, errors.New("not implemented")
}

func (f *fakeUnifiedBalanceBridge) balanceOf(userID uint) decimal.Decimal {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.balance[userID]
}

func TestUnifiedBalanceDebitReplayProtectionAndPendingReuseGuard(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	user := &userdomain.User{Email: "unified-p0@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	bridge := newFakeUnifiedBalanceBridge(map[uint]string{user.ID: "40.00"})
	svc.walletSvc.SetUnifiedBalanceBridge(bridge)

	channel := &paymentdomain.PaymentChannel{
		Name: "Epay Test", ProviderType: constants.PaymentProviderEpay, ChannelType: constants.PaymentChannelTypeAlipay,
		InteractionMode: constants.PaymentInteractionRedirect, IsActive: true, ConfigJSON: jsonmap.JSON{},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatal(err)
	}
	var gatewayAmounts []string
	registerTestGateway(t, svc, channel.ProviderType, channel.ChannelType, emptyProviderRefProvider{onCreate: func(input paymentcontract.GatewayCreateInput) {
		gatewayAmounts = append(gatewayAmounts, input.Amount.Decimal.StringFixed(2))
	}})

	createOrder := func(no, total string) *orderdomain.Order {
		t.Helper()
		o := &orderdomain.Order{
			OrderNo: no, UserID: user.ID, Status: constants.OrderStatusPendingPayment, Currency: "CNY",
			OriginalAmount:   money.FromDecimal(decimal.RequireFromString(total)),
			TotalAmount:      money.FromDecimal(decimal.RequireFromString(total)),
			OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString(total)),
			WalletPaidAmount: money.FromDecimal(decimal.Zero),
		}
		if err := db.Create(o).Error; err != nil {
			t.Fatal(err)
		}
		return o
	}

	// 1. 回滚后禁止重放零元购：先以 ChannelID=0 且余额不足全额失败 -> 自动冲正退回；再次选渠道发起必须使用新 op_id 真实扣款。
	order1 := createOrder("DJUNIFIED001", "100.00")
	if _, err := svc.CreatePayment(CreatePaymentInput{OrderID: order1.ID, ChannelID: 0, UseBalance: true}); !errors.Is(err, ErrPaymentInvalid) {
		t.Fatalf("expected ErrPaymentInvalid when balance partial without channel, got %v", err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("40.00")) {
		t.Fatalf("balance after rollback = %s, want 40.00", bridge.balanceOf(user.ID).StringFixed(2))
	}
	var ops []walletdomain.UnifiedOp
	if err := db.Where("order_id = ?", order1.ID).Order("id ASC").Find(&ops).Error; err != nil || len(ops) != 1 || ops[0].Status != walletdomain.UnifiedOpStatusRolledBack {
		t.Fatalf("expected rolled_back op, got %+v err=%v", ops, err)
	}
	firstOpID := ops[0].OpID

	res1, err := svc.CreatePayment(CreatePaymentInput{OrderID: order1.ID, ChannelID: channel.ID, UseBalance: true})
	if err != nil {
		t.Fatalf("retry payment after rollback failed: %v", err)
	}
	if !res1.WalletPaidAmount.Decimal.Equal(decimal.RequireFromString("40.00")) || !res1.OnlinePayAmount.Decimal.Equal(decimal.RequireFromString("60.00")) {
		t.Fatalf("unexpected split amounts: wallet=%s online=%s", res1.WalletPaidAmount.String(), res1.OnlinePayAmount.String())
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.Zero) {
		t.Fatalf("balance after retry debit = %s, want 0.00", bridge.balanceOf(user.ID).StringFixed(2))
	}
	if err := db.Where("order_id = ?", order1.ID).Order("id ASC").Find(&ops).Error; err != nil || len(ops) != 2 || ops[1].OpID == firstOpID || ops[1].Status != walletdomain.UnifiedOpStatusApplied {
		t.Fatalf("expected second distinct applied op, got %+v err=%v", ops, err)
	}

	// 2. 反向切回纯在线支付：不得复用旧差额链接，必须退回余额并通过确定性 Outbox 同步回 NewAPI。
	resSwitch, err := svc.CreatePayment(CreatePaymentInput{OrderID: order1.ID, ChannelID: channel.ID, UseBalance: false})
	if err != nil {
		t.Fatalf("switch back to online payment failed: %v", err)
	}
	if !resSwitch.WalletPaidAmount.Decimal.Equal(decimal.Zero) || !resSwitch.OnlinePayAmount.Decimal.Equal(decimal.RequireFromString("100.00")) {
		t.Fatalf("expected wallet=0 online=100 after switching online, got wallet=%s online=%s", resSwitch.WalletPaidAmount.String(), resSwitch.OnlinePayAmount.String())
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("40.00")) {
		t.Fatalf("balance after switch_online credit = %s, want 40.00", bridge.balanceOf(user.ID).StringFixed(2))
	}

	// 3. 旧在线支付链接复用守卫：当前已有 100 元 pending 链接（含 PayURL），再次勾选 UseBalance=true 选同渠道时绝不能复用旧链接白扣余额。
	if err := db.Model(&paymentdomain.Payment{}).Where("id = ?", resSwitch.Payment.ID).Update("pay_url", "https://pay.example.com/old").Error; err != nil {
		t.Fatal(err)
	}
	resWithBal, err := svc.CreatePayment(CreatePaymentInput{OrderID: order1.ID, ChannelID: channel.ID, UseBalance: true})
	if err != nil {
		t.Fatalf("enable balance over existing pending link failed: %v", err)
	}
	if resWithBal.Payment.ID == resSwitch.Payment.ID {
		t.Fatalf("must not reuse old full-online pending payment when applying balance")
	}
	if !resWithBal.WalletPaidAmount.Decimal.Equal(decimal.RequireFromString("40.00")) || !resWithBal.OnlinePayAmount.Decimal.Equal(decimal.RequireFromString("60.00")) {
		t.Fatalf("unexpected amounts after applying balance over pending link: wallet=%s online=%s", resWithBal.WalletPaidAmount.String(), resWithBal.OnlinePayAmount.String())
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.Zero) {
		t.Fatalf("balance must be 0.00 after applying to order, got %s", bridge.balanceOf(user.ID).StringFixed(2))
	}

	// 4. 并发双请求防误回滚：第一个请求阻塞在 NewAPI Debit 期间，第二个请求必须收到 ErrUnifiedOpInProgress 且不触发回滚。
	order2 := createOrder("DJUNIFIED002", "20.00")
	bridge.mu.Lock()
	bridge.balance[user.ID] = decimal.RequireFromString("50.00")
	bridge.debitStarted = make(chan string, 1)
	bridge.debitRelease = make(chan struct{})
	bridge.mu.Unlock()

	errCh := make(chan error, 1)
	go func() {
		_, e := svc.CreatePayment(CreatePaymentInput{OrderID: order2.ID, ChannelID: 0, UseBalance: true})
		errCh <- e
	}()
	<-bridge.debitStarted
	if _, err := svc.CreatePayment(CreatePaymentInput{OrderID: order2.ID, ChannelID: 0, UseBalance: true}); !errors.Is(err, walletcontract.ErrUnifiedOpInProgress) {
		close(bridge.debitRelease)
		t.Fatalf("expected ErrUnifiedOpInProgress for concurrent request, got %v", err)
	}
	close(bridge.debitRelease)
	if err := <-errCh; err != nil {
		t.Fatalf("first concurrent payment failed: %v", err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("30.00")) {
		t.Fatalf("balance after concurrent payment = %s, want 30.00", bridge.balanceOf(user.ID).StringFixed(2))
	}

	// 5. 进程崩溃遗留孤儿 debited 记录：超过 5 分钟后 RecoverUnifiedOps 自动冲正退回 NewAPI。
	staleTime := time.Now().Add(-10 * time.Minute)
	orphanOrderID := order2.ID
	orphanOp := &walletdomain.UnifiedOp{
		OpID: "order:orphan:debit:crash1", Direction: walletdomain.UnifiedOpDirectionDebit,
		Status: walletdomain.UnifiedOpStatusDebited, UserID: user.ID, OrderID: &orphanOrderID,
		Amount: money.FromDecimal(decimal.RequireFromString("12.00")), Currency: "CNY",
		Remark: "crash orphan", CreatedAt: staleTime, UpdatedAt: staleTime,
	}
	if err := db.Create(orphanOp).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.walletSvc.RecoverUnifiedOps(); err != nil {
		t.Fatalf("RecoverUnifiedOps failed: %v", err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("42.00")) {
		t.Fatalf("balance after orphan recovery = %s, want 42.00", bridge.balanceOf(user.ID).StringFixed(2))
	}
	var reloadedOrphan walletdomain.UnifiedOp
	if err := db.First(&reloadedOrphan, orphanOp.ID).Error; err != nil || reloadedOrphan.Status != walletdomain.UnifiedOpStatusRolledBack {
		t.Fatalf("expected orphan rolled_back, got %+v err=%v", reloadedOrphan, err)
	}
}

func TestUnifiedBalanceOutboxUnderpaidRefundAndAdminAdjust(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	user := &userdomain.User{Email: "unified-p1@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	bridge := newFakeUnifiedBalanceBridge(map[uint]string{user.ID: "10.00"})
	svc.walletSvc.SetUnifiedBalanceBridge(bridge)

	// 1. 欠付回调转余额：首次 NewAPI Credit 失败时保留 credit_pending Outbox，恢复后 RecoverUnifiedOps 自动补齐。
	bridge.creditFailCnt = 1
	order := &orderdomain.Order{
		OrderNo: "DJUNDERPAID001", UserID: user.ID, Status: constants.OrderStatusPendingPayment, Currency: "CNY",
		OriginalAmount:   money.FromDecimal(decimal.RequireFromString("100.00")),
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("100.00")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("100.00")),
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatal(err)
	}
	pay := &paymentdomain.Payment{
		OrderID: order.ID, ChannelID: 1, ProviderType: constants.PaymentProviderEpay,
		ChannelType: constants.PaymentChannelTypeAlipay, InteractionMode: constants.PaymentInteractionRedirect,
		Amount: money.FromDecimal(decimal.RequireFromString("35.00")), Currency: "CNY",
		Status: constants.PaymentStatusPending,
	}
	if err := db.Create(pay).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.HandleCallback(PaymentCallbackInput{
		PaymentID: pay.ID, OrderNo: order.OrderNo, ChannelID: 1, Status: constants.PaymentStatusSuccess,
		ProviderRef: "UNDERPAID-1", Amount: money.FromDecimal(decimal.RequireFromString("35.00")), Currency: "CNY",
	}); err != nil {
		t.Fatalf("underpaid callback failed: %v", err)
	}
	var outbox walletdomain.UnifiedOp
	opID := fmt.Sprintf("payment:%d:underpaid_credit", pay.ID)
	if err := db.Where("op_id = ?", opID).First(&outbox).Error; err != nil || outbox.Status != walletdomain.UnifiedOpStatusCreditPending {
		t.Fatalf("expected credit_pending outbox after transient failure, got %+v err=%v", outbox, err)
	}
	// 将 next_retry_at 拨回过去触发重试恢复
	past := time.Now().Add(-time.Minute)
	if err := db.Model(&outbox).Update("next_retry_at", &past).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.walletSvc.RecoverUnifiedOps(); err != nil {
		t.Fatalf("RecoverUnifiedOps failed: %v", err)
	}
	if err := db.Where("op_id = ?", opID).First(&outbox).Error; err != nil || outbox.Status != walletdomain.UnifiedOpStatusCredited {
		t.Fatalf("expected credited outbox after recovery, got %+v err=%v", outbox, err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("45.00")) {
		t.Fatalf("balance after underpaid credit recovery = %s, want 45.00", bridge.balanceOf(user.ID).StringFixed(2))
	}

	// 2. 后台调额：正数走 Outbox 同步 NewAPI；负数超额被 NewAPI 严格拒绝，不落本地扣款。
	if _, _, err := svc.walletSvc.AdminAdjustBalance(walletcontract.AdjustBalanceInput{
		UserID: user.ID, OperatorAdminID: 1, Delta: money.FromDecimal(decimal.RequireFromString("15.00")), Currency: "CNY", Remark: "人工补偿",
	}); err != nil {
		t.Fatalf("admin credit adjust failed: %v", err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("60.00")) {
		t.Fatalf("balance after admin credit = %s, want 60.00", bridge.balanceOf(user.ID).StringFixed(2))
	}
	if _, _, err := svc.walletSvc.AdminAdjustBalance(walletcontract.AdjustBalanceInput{
		UserID: user.ID, OperatorAdminID: 1, Delta: money.FromDecimal(decimal.RequireFromString("-999.00")), Currency: "CNY", Remark: "超额扣减",
	}); err == nil {
		t.Fatalf("expected over-debit admin adjust to fail")
	}
	if _, _, err := svc.walletSvc.AdminAdjustBalance(walletcontract.AdjustBalanceInput{
		UserID: user.ID, OperatorAdminID: 1, Delta: money.FromDecimal(decimal.RequireFromString("-20.00")), Currency: "CNY", Remark: "扣回误发",
	}); err != nil {
		t.Fatalf("admin debit adjust failed: %v", err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("40.00")) {
		t.Fatalf("balance after admin debit = %s, want 40.00", bridge.balanceOf(user.ID).StringFixed(2))
	}

	// 3. 充值退款：严格先扣 NewAPI，成功则同步扣回。
	rechargeOrder := &walletdomain.RechargeOrder{
		RechargeNo: "DJRECHARGE001", UserID: user.ID, PaymentID: 999,
		Amount:        money.FromDecimal(decimal.RequireFromString("25.00")),
		PayableAmount: money.FromDecimal(decimal.RequireFromString("25.00")),
		Currency:      "CNY", Status: constants.WalletRechargeStatusSuccess,
	}
	if err := db.Create(rechargeOrder).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.walletSvc.RefundRecharge(walletcontract.RechargeRefundInput{
		RechargeID: rechargeOrder.ID,
		AdminID:    1,
		RequestID:  "req_refund_unified_0001",
		Amount:     money.FromDecimal(decimal.RequireFromString("25.00")),
		Remark:     "充值原路退回",
	}); err != nil {
		t.Fatalf("RefundRecharge failed: %v", err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("15.00")) {
		t.Fatalf("balance after recharge refund = %s, want 15.00", bridge.balanceOf(user.ID).StringFixed(2))
	}
}

func TestUnifiedBalancePendingRecoveryAndOrderConvergence(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	user := &userdomain.User{Email: "unified-r04@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}
	bridge := newFakeUnifiedBalanceBridge(map[uint]string{user.ID: "100.00"})
	svc.walletSvc.SetUnifiedBalanceBridge(bridge)

	createOrder := func(no, total string, expiresAt *time.Time) *orderdomain.Order {
		t.Helper()
		o := &orderdomain.Order{
			OrderNo: no, UserID: user.ID, Status: constants.OrderStatusPendingPayment, Currency: "CNY",
			OriginalAmount:   money.FromDecimal(decimal.RequireFromString(total)),
			TotalAmount:      money.FromDecimal(decimal.RequireFromString(total)),
			OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString(total)),
			WalletPaidAmount: money.FromDecimal(decimal.Zero),
			ExpiresAt:        expiresAt,
		}
		if err := db.Create(o).Error; err != nil {
			t.Fatal(err)
		}
		return o
	}

	// 1. NewAPI 已扣款但响应丢失导致 op 停留在 pending；查询失败时不误结算也不改 op_id，恢复后完成活跃订单支付。
	future := time.Now().Add(10 * time.Minute)
	orderActive := createOrder("DJR04ACTIVE", "30.00", &future)
	bridge.debitDropRespCnt = 1
	bridge.queryFailCnt = 1
	if _, err := svc.CreatePayment(CreatePaymentInput{OrderID: orderActive.ID, ChannelID: 0, UseBalance: true}); err == nil {
		t.Fatalf("expected error when debit response dropped")
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("70.00")) {
		t.Fatalf("balance after dropped debit response = %s, want 70.00", bridge.balanceOf(user.ID).StringFixed(2))
	}
	var opActive walletdomain.UnifiedOp
	if err := db.Where("order_id = ?", orderActive.ID).First(&opActive).Error; err != nil || opActive.Status != walletdomain.UnifiedOpStatusPending {
		t.Fatalf("expected pending unified op after dropped response, got %+v err=%v", opActive, err)
	}
	origOpID := opActive.OpID

	// 首次恢复：QueryOp 瞬时失败，必须保持 pending 且不生成替代 op_id。
	if err := svc.walletSvc.RecoverUnifiedOps(); err != nil {
		t.Fatalf("RecoverUnifiedOps failed: %v", err)
	}
	if err := db.Where("order_id = ?", orderActive.ID).First(&opActive).Error; err != nil {
		t.Fatal(err)
	}
	if opActive.Status != walletdomain.UnifiedOpStatusPending || opActive.OpID != origOpID || opActive.Attempts < 2 {
		t.Fatalf("expected pending op unchanged after transient query failure, got %+v", opActive)
	}

	// 拨回 next_retry_at 并二次恢复：QueryOp 查出 debited -> 订单未过期且全额覆盖 -> 自动完成支付并置为 applied。
	past := time.Now().Add(-time.Minute)
	if err := db.Model(&opActive).Update("next_retry_at", &past).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.walletSvc.RecoverUnifiedOps(); err != nil {
		t.Fatalf("RecoverUnifiedOps second run failed: %v", err)
	}
	if err := db.Where("order_id = ?", orderActive.ID).First(&opActive).Error; err != nil || opActive.Status != walletdomain.UnifiedOpStatusApplied {
		t.Fatalf("expected applied op after convergence, got %+v err=%v", opActive, err)
	}
	var reloadedOrder orderdomain.Order
	if err := db.First(&reloadedOrder, orderActive.ID).Error; err != nil {
		t.Fatal(err)
	}
	if reloadedOrder.Status != constants.OrderStatusPaid || !reloadedOrder.WalletPaidAmount.Decimal.Equal(decimal.RequireFromString("30.00")) {
		t.Fatalf("expected active order paid=30.00, got status=%s wallet_paid=%s", reloadedOrder.Status, reloadedOrder.WalletPaidAmount.String())
	}

	// 2. 响应丢失 + 订单随后过期：恢复扫描查明已扣款但订单已过期 -> 自动幂等冲正退回 NewAPI。
	bridge.debitDropRespCnt = 1
	orderExpired := createOrder("DJR04EXPIRED", "20.00", &future)
	if _, err := svc.CreatePayment(CreatePaymentInput{OrderID: orderExpired.ID, ChannelID: 0, UseBalance: true}); err == nil {
		t.Fatalf("expected error on dropped response")
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("50.00")) {
		t.Fatalf("balance after second dropped debit = %s, want 50.00", bridge.balanceOf(user.ID).StringFixed(2))
	}
	expiredAt := time.Now().Add(-time.Minute)
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", orderExpired.ID).Update("expires_at", &expiredAt).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.walletSvc.RecoverUnifiedOps(); err != nil {
		t.Fatalf("RecoverUnifiedOps for expired order failed: %v", err)
	}
	if err := svc.walletSvc.RecoverUnifiedOps(); err != nil {
		t.Fatalf("idempotent RecoverUnifiedOps failed: %v", err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("70.00")) {
		t.Fatalf("balance after expired order rollback = %s, want 70.00", bridge.balanceOf(user.ID).StringFixed(2))
	}
	var opExpired walletdomain.UnifiedOp
	if err := db.Where("order_id = ?", orderExpired.ID).First(&opExpired).Error; err != nil || opExpired.Status != walletdomain.UnifiedOpStatusRolledBack {
		t.Fatalf("expected rolled_back op for expired order, got %+v err=%v", opExpired, err)
	}

	// 3. 进程崩溃遗留孤儿 pending 且 NewAPI 未曾扣款（not_found）：超时后扫描关闭为 cancelled，不冲正也不重复扣款。
	staleTime := time.Now().Add(-10 * time.Minute)
	orderMissing := createOrder("DJR04MISSING", "15.00", &future)
	oid := orderMissing.ID
	if err := db.Create(&walletdomain.UnifiedOp{
		OpID:      "order:r04missing:debit:crash",
		Direction: walletdomain.UnifiedOpDirectionDebit,
		Status:    walletdomain.UnifiedOpStatusPending,
		UserID:    user.ID,
		OrderID:   &oid,
		Amount:    money.FromDecimal(decimal.RequireFromString("15.00")),
		Currency:  "CNY",
		CreatedAt: staleTime,
		UpdatedAt: staleTime,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.walletSvc.RecoverUnifiedOps(); err != nil {
		t.Fatalf("RecoverUnifiedOps for not_found pending failed: %v", err)
	}
	var opMissing walletdomain.UnifiedOp
	if err := db.Where("order_id = ?", orderMissing.ID).First(&opMissing).Error; err != nil || opMissing.Status != walletdomain.UnifiedOpStatusCancelled {
		t.Fatalf("expected cancelled status for not_found pending, got %+v err=%v", opMissing, err)
	}
	if !bridge.balanceOf(user.ID).Equal(decimal.RequireFromString("70.00")) {
		t.Fatalf("balance must stay 70.00 when not_found closed, got %s", bridge.balanceOf(user.ID).StringFixed(2))
	}
}

func TestWalletRechargeBonusFirstAndTieredAndRefundCap(t *testing.T) {
	svc, db := setupPaymentServiceWalletTest(t)
	if err := db.AutoMigrate(&settingsstore.SettingRecord{}); err != nil {
		t.Fatal(err)
	}
	settingStore := settingsstore.New(db)
	settingSvc := settingsapp.NewService(settingStore)
	svc.settingService = settingSvc

	_, err := settingSvc.UpdateWalletRechargeBonusConfig(settingscontract.WalletRechargeBonusConfig{
		Enabled:                 true,
		FirstRechargeBonusType:  settingscontract.WalletBonusTypeFixed,
		FirstRechargeBonusValue: 5,
		FirstRechargeMinAmount:  20,
		Tiers: []settingscontract.WalletRechargeBonusTier{
			{MinAmount: 100, BonusType: settingscontract.WalletBonusTypeFixed, BonusValue: 15},
		},
		MaxBonusPerOrder: 50,
		CostRatePercent:  100,
	})
	if err != nil {
		t.Fatalf("update bonus config: %v", err)
	}

	now := time.Now().UTC()
	user := userdomain.User{
		Email: "bonus_user@example.com", DisplayName: "BonusUser", PasswordHash: "h",
		Status: constants.UserStatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}

	createRecharge := func(idx int, amount string) (*paymentdomain.Payment, *walletdomain.RechargeOrder) {
		p := paymentdomain.Payment{
			ID: uint(9000 + idx), ChannelID: 1, ProviderType: constants.PaymentProviderOfficial,
			ChannelType: constants.PaymentChannelTypeAlipay, InteractionMode: constants.PaymentInteractionQR,
			Amount: money.FromDecimal(decimal.RequireFromString(amount)), Currency: "CNY", Status: constants.PaymentStatusPending,
			CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
		r := walletdomain.RechargeOrder{
			ID: uint(9100 + idx), RechargeNo: fmt.Sprintf("RCH-BONUS-%d", idx), UserID: user.ID, PaymentID: p.ID,
			ChannelID: 1, ProviderType: constants.PaymentProviderOfficial, ChannelType: constants.PaymentChannelTypeAlipay,
			InteractionMode: constants.PaymentInteractionQR,
			Amount:          money.FromDecimal(decimal.RequireFromString(amount)),
			PayableAmount:   money.FromDecimal(decimal.RequireFromString(amount)),
			FeeRate:         money.FromDecimal(decimal.Zero), FeeAmount: money.FromDecimal(decimal.Zero),
			Currency: "CNY", Status: constants.WalletRechargeStatusPending, CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(&r).Error; err != nil {
			t.Fatal(err)
		}
		return &p, &r
	}

	// 1. 首充 100.00 -> 本金 100 + 满100赠15 + 首充加赠5 = 120.00
	p1, r1 := createRecharge(1, "100.00")
	cb1 := buildWalletRechargeCallbackInput(p1, r1, constants.PaymentStatusSuccess, "BONUS-REF-1")
	if _, err := svc.HandleCallback(cb1); err != nil {
		t.Fatalf("first recharge callback: %v", err)
	}
	// 重复回调不重复发放赠金
	if _, err := svc.HandleCallback(cb1); err != nil {
		t.Fatalf("duplicate first recharge callback: %v", err)
	}

	acc, err := svc.walletSvc.GetAccount(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !acc.Balance.Decimal.Equal(decimal.RequireFromString("120.00")) {
		t.Fatalf("balance after first recharge = %s, want 120.00", acc.Balance.String())
	}
	var bonusCount int64
	if err := db.Model(&walletdomain.Transaction{}).
		Where("user_id = ? AND type = ?", user.ID, constants.WalletTxnTypeRechargeBonus).
		Count(&bonusCount).Error; err != nil {
		t.Fatal(err)
	}
	if bonusCount != 1 {
		t.Fatalf("bonus txn count = %d, want 1", bonusCount)
	}

	// 2. 二次充值 100.00 -> 仅享受阶梯赠送 15，不再享受首充 5 -> 余额 120 + 115 = 235.00
	p2, r2 := createRecharge(2, "100.00")
	if _, err := svc.HandleCallback(buildWalletRechargeCallbackInput(p2, r2, constants.PaymentStatusSuccess, "BONUS-REF-2")); err != nil {
		t.Fatalf("second recharge callback: %v", err)
	}
	acc, err = svc.walletSvc.GetAccount(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !acc.Balance.Decimal.Equal(decimal.RequireFromString("235.00")) {
		t.Fatalf("balance after second recharge = %s, want 235.00", acc.Balance.String())
	}

	// 3. 对首笔充值申请超出实付本金 (105 > 100) 的退款应被拒绝（不退赠金）
	err = svc.walletSvc.RefundRecharge(walletcontract.RechargeRefundInput{
		RechargeID: r1.ID,
		AdminID:    1,
		Amount:     money.FromDecimal(decimal.RequireFromString("105.00")),
		RequestID:  "refund-bonus-cap-check-0001",
		Remark:     "exceed paid principal",
	})
	if !errors.Is(err, walletcontract.ErrRefundExceeded) {
		t.Fatalf("expected ErrRefundExceeded when exceeding principal, got %v", err)
	}
}

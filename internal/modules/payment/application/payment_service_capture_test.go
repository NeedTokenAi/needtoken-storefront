package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

// recordingCapturer 捕获传入 ValidateConfig 的第二参数,用于回归测试。
type recordingCapturer struct {
	receivedMode string
}

func (r *recordingCapturer) Type() string { return "test_capturer" }

func (r *recordingCapturer) ValidateConfig(_ jsonmap.JSON, mode string) error {
	r.receivedMode = mode
	return errors.New("stop-test")
}

func (r *recordingCapturer) CreatePayment(_ context.Context, _ jsonmap.JSON, _ paymentcontract.GatewayCreateInput) (*paymentcontract.GatewayCreateResult, error) {
	return nil, errors.New("not-implemented")
}

func (r *recordingCapturer) QueryPayment(_ context.Context, _ jsonmap.JSON, _ string) (*paymentcontract.GatewayQueryResult, error) {
	return nil, errors.New("not-implemented")
}

// 防止重新引入 stripe/wechat capture 全部失败的回归:
// captureViaRegistry 必须把 channel.InteractionMode(而非 channel.ChannelType)
// 传给 Capturer.ValidateConfig,否则 stripe/wechat adapter 会判定 mode 非法。
func TestCaptureViaRegistry_PassesInteractionModeNotChannelType(t *testing.T) {
	cap := &recordingCapturer{}
	reg := provider.NewRegistry()
	reg.Register("test_provider", "test_channel", cap)

	svc := &PaymentService{paymentProviderRegistry: reg}

	channel := &paymentdomain.PaymentChannel{
		ID:              1,
		ProviderType:    "test_provider",
		ChannelType:     "test_channel",
		InteractionMode: constants.PaymentInteractionQR,
	}
	payment := &paymentdomain.Payment{
		ID:          1,
		ChannelID:   1,
		ProviderRef: "ref-123",
	}

	_, _ = svc.captureViaRegistry(CapturePaymentInput{}, payment, channel)

	if cap.receivedMode != channel.InteractionMode {
		t.Fatalf("ValidateConfig received mode=%q, want %q (channel.InteractionMode)",
			cap.receivedMode, channel.InteractionMode)
	}
	if cap.receivedMode == channel.ChannelType {
		t.Fatalf("regression: ValidateConfig received channel.ChannelType=%q", cap.receivedMode)
	}
}

func TestCapturePayment_MoinCashPassesChannelTypeAndUpdatesOrder(t *testing.T) {
	// 1. Verify ValidateConfig receives channel.ChannelType for moincash
	cap := &recordingCapturer{}
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", cap)
	svcOnlyReg := &PaymentService{paymentProviderRegistry: reg}
	_, _ = svcOnlyReg.captureViaRegistry(CapturePaymentInput{}, &paymentdomain.Payment{
		ID:          1,
		ChannelID:   1,
		ProviderRef: "sess-1",
	}, &paymentdomain.PaymentChannel{
		ID:              1,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
	})
	if cap.receivedMode != "moincash" {
		t.Fatalf("moincash ValidateConfig received %q, want channel.ChannelType %q", cap.receivedMode, "moincash")
	}

	// 2. End-to-end CapturePayment against mock moin.cash server
	responseEnv := "live"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/cash/v1/merchant/checkout/sessions/sess-cap-1" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"mode":      "unified",
				"sessionId": "sess-cap-1",
				"session": map[string]any{
					"id":          "sess-cap-1",
					"environment": responseEnv,
					"status":      "completed",
					"currency":    "USD",
					"amount":      "25.00",
					"paidAmount":  "25.000000000000000000",
					"paidCount":   1,
					"completedAt": time.Now().UTC().Format(time.RFC3339),
				},
			},
		})
	}))
	defer server.Close()

	svc, db := setupPaymentServiceWalletTest(t)
	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Live",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             server.URL,
			"api_key":             "ck_live_capture_test_key",
			"webhook_secret":      "whsec_capture_test_secret_123456",
			"payment_environment": "live",
		},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	order := &orderdomain.Order{
		OrderNo:          "NT_CAP_001",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("25.00")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("25.00")),
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("25.00")),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-cap-1",
		GatewayOrderNo:  "DJP_CAP_001",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment: %v", err)
	}

	// Env mismatch must be rejected
	responseEnv = "sandbox"
	if _, err := svc.CapturePayment(CapturePaymentInput{PaymentID: payment.ID, Context: context.Background()}); !errors.Is(err, ErrPaymentWebhookEnvMismatch) {
		t.Fatalf("expected ErrPaymentWebhookEnvMismatch, got %v", err)
	}

	// Matching live response settles payment and order
	responseEnv = "live"
	updated, err := svc.CapturePayment(CapturePaymentInput{PaymentID: payment.ID, Context: context.Background()})
	if err != nil {
		t.Fatalf("CapturePayment failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status = %q, want success", updated.Status)
	}
	var refreshedOrder orderdomain.Order
	if err := db.First(&refreshedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order: %v", err)
	}
	if refreshedOrder.Status != constants.OrderStatusPaid {
		t.Fatalf("order status = %q, want paid", refreshedOrder.Status)
	}
}

func TestCapturePayment_MoinCashPersistsPaidAndLatestOrderIDWithoutWebhook(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/cash/v1/merchant/checkout/sessions/sess-paid-id-1" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"mode":          "unified",
				"sessionId":     "sess-paid-id-1",
				"latestOrderId": "att-latest-99",
				"paidOrderId":   "att-paid-88",
				"session": map[string]any{
					"id":          "sess-paid-id-1",
					"environment": "live",
					"status":      "completed",
					"currency":    "USD",
					"amount":      "30.00",
					"paidAmount":  "30.000000000000000000",
					"paidCount":   1,
					"completedAt": time.Now().UTC().Format(time.RFC3339),
				},
			},
		})
	}))
	defer server.Close()

	svc, db := setupPaymentServiceWalletTest(t)
	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Live",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             server.URL,
			"api_key":             "ck_live_paid_id_test_key",
			"webhook_secret":      "whsec_paid_id_test_secret_123456",
			"payment_environment": "live",
		},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	order := &orderdomain.Order{
		OrderNo:          "NT_PAID_ID_001",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("30.00")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("30.00")),
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("30.00")),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-paid-id-1",
		GatewayOrderNo:  "DJP_PAID_ID_001",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment: %v", err)
	}

	updated, err := svc.CapturePayment(CapturePaymentInput{PaymentID: payment.ID, Context: context.Background()})
	if err != nil {
		t.Fatalf("CapturePayment failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status = %q, want success", updated.Status)
	}

	var persisted paymentdomain.Payment
	if err := db.First(&persisted, payment.ID).Error; err != nil {
		t.Fatalf("reload payment: %v", err)
	}
	if got := persisted.ProviderPayload["moincash_attempt_order_id"]; got != "att-paid-88" {
		t.Fatalf("persisted moincash_attempt_order_id = %v, want att-paid-88", got)
	}
	if got := persisted.ProviderPayload["moincash_latest_order_id"]; got != "att-latest-99" {
		t.Fatalf("persisted moincash_latest_order_id = %v, want att-latest-99", got)
	}
	if got := persisted.ProviderPayload[paymentcontract.GatewayPayloadPaymentEnvironment]; got != "live" {
		t.Fatalf("frozen payment environment overwritten: got %v, want live", got)
	}
}

func TestCancelGatewayPayment_AlreadyPaidAndEnvMismatchAndChannelSwitch(t *testing.T) {
	canceledPaths := make(chan string, 8)
	var cancelStatus int
	var cancelBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/cash/v1/merchant/checkout/sessions":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":          true,
				"mode":        "unified",
				"sessionId":   "sess-new-switch-2",
				"checkoutUrl": "https://pay.moin.cash/s/sess-new-switch-2",
				"session": map[string]any{
					"id":          "sess-new-switch-2",
					"environment": "live",
					"status":      "active",
					"currency":    "USD",
					"amount":      "18.00",
				},
			})
		case r.Method == http.MethodPost && len(r.URL.Path) > len("/cancel") && r.URL.Path[len(r.URL.Path)-len("/cancel"):] == "/cancel":
			canceledPaths <- r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(cancelStatus)
			_ = json.NewEncoder(w).Encode(cancelBody)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	svc, db := setupPaymentServiceWalletTest(t)
	channelA := &paymentdomain.PaymentChannel{
		Name:            "MoinCash A",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "usdt-trc20",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             server.URL,
			"api_key":             "ck_live_cancel_svc_a",
			"webhook_secret":      "whsec_cancel_svc_secret_a_12345",
			"payment_environment": "live",
		},
	}
	channelB := &paymentdomain.PaymentChannel{
		Name:            "MoinCash B",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "card",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             server.URL,
			"api_key":             "ck_live_cancel_svc_b",
			"webhook_secret":      "whsec_cancel_svc_secret_b_12345",
			"payment_environment": "live",
		},
	}
	if err := db.Create(channelA).Error; err != nil {
		t.Fatalf("create channelA: %v", err)
	}
	if err := db.Create(channelB).Error; err != nil {
		t.Fatalf("create channelB: %v", err)
	}

	// 1. 409 already paid conflict MUST be surfaced by CancelGatewayPayment
	cancelStatus = http.StatusConflict
	cancelBody = map[string]any{
		"ok": false,
		"error": map[string]any{
			"code":    "CASH_CHECKOUT_NOT_CANCELLABLE",
			"message": "Checkout session cannot be cancelled in status paid.",
			"details": map[string]any{"status": "paid"},
		},
	}
	err := svc.CancelGatewayPayment(context.Background(), GatewayCancelTarget{
		PaymentID:         101,
		OrderID:           10,
		ChannelID:         channelA.ID,
		ProviderType:      constants.PaymentProviderMoinCash,
		ChannelType:       channelA.ChannelType,
		ProviderRef:       "sess-already-paid",
		FrozenEnvironment: "live",
	}, "order_canceled_by_user")
	if !errors.Is(err, paymentcontract.ErrGatewayCancelAlreadyPaid) {
		t.Fatalf("expected ErrGatewayCancelAlreadyPaid, got %v", err)
	}
	<-canceledPaths

	// 2. Environment mismatch skips upstream HTTP call completely
	err = svc.CancelGatewayPayment(context.Background(), GatewayCancelTarget{
		PaymentID:         102,
		OrderID:           10,
		ChannelID:         channelA.ID,
		ProviderType:      constants.PaymentProviderMoinCash,
		ChannelType:       channelA.ChannelType,
		ProviderRef:       "sess-wrong-env",
		FrozenEnvironment: "sandbox",
	}, "order_canceled_by_user")
	if !errors.Is(err, paymentcontract.ErrGatewayEnvMismatch) {
		t.Fatalf("expected ErrGatewayEnvMismatch, got %v", err)
	}
	select {
	case p := <-canceledPaths:
		t.Fatalf("unexpected upstream cancel call on env mismatch: %s", p)
	default:
	}

	// 3. Switching channel on the same order supersedes old pending moincash payment and cancels it S2S outside DB tx
	cancelStatus = http.StatusOK
	cancelBody = map[string]any{
		"ok":   true,
		"code": 200,
		"data": map[string]any{"cancelled": true, "alreadyCancelled": false},
	}
	expiresAt := time.Now().Add(30 * time.Minute)
	order := &orderdomain.Order{
		OrderNo:          "NT_SWITCH_CANCEL_001",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("18.00")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("18.00")),
		ExpiresAt:        &expiresAt,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	oldPayment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       channelA.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     channelA.ChannelType,
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("18.00")),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-old-switch-1",
		PayURL:          "https://pay.moin.cash/s/sess-old-switch-1",
		GatewayOrderNo:  "DJP_SWITCH_OLD_1",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(oldPayment).Error; err != nil {
		t.Fatalf("create oldPayment: %v", err)
	}

	res, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:   order.ID,
		ChannelID: channelB.ID,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("CreatePayment channel switch failed: %v", err)
	}
	if res == nil || res.Payment == nil || res.Payment.ProviderRef != "sess-new-switch-2" {
		t.Fatalf("unexpected new payment result: %+v", res)
	}
	svc.WaitGatewayCancelTasks()

	select {
	case gotPath := <-canceledPaths:
		if gotPath != "/cash/v1/merchant/checkout/sessions/sess-old-switch-1/cancel" {
			t.Fatalf("canceled path = %q, want old session path", gotPath)
		}
	default:
		t.Fatal("expected S2S cancel call for superseded moincash session")
	}
}

func TestCreatePayment_MoinCashMethodSwitchSupersedesCancelsAndPersistsExpiresAt(t *testing.T) {
	var createSeq atomic.Int32
	var lastFilter map[string]any
	canceledPaths := make(chan string, 8)
	sessionExpiresAt := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Second)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/cash/v1/merchant/checkout/sessions":
			seq := createSeq.Add(1)
			var reqBody map[string]any
			_ = json.NewDecoder(r.Body).Decode(&reqBody)
			if f, ok := reqBody["paymentMethodFilter"].(map[string]any); ok {
				lastFilter = f
			} else {
				lastFilter = nil
			}
			sessID := fmt.Sprintf("sess-method-switch-%d", seq)
			token := fmt.Sprintf("0123456789abcdef0123456789abcd%02d", seq)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"mode":         "unified",
				"sessionId":    sessID,
				"publicToken":  token,
				"uiMode":       "embedded",
				"checkoutPath": "/checkout/l/" + token,
				"session": map[string]any{
					"id":          sessID,
					"environment": "sandbox",
					"status":      "active",
					"currency":    "USD",
					"amount":      "22.00",
					"expiresAt":   sessionExpiresAt.Format(time.RFC3339),
				},
			})
		case r.Method == http.MethodPost && len(r.URL.Path) > len("/cancel") && r.URL.Path[len(r.URL.Path)-len("/cancel"):] == "/cancel":
			canceledPaths <- r.URL.Path
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":   true,
				"code": 200,
				"data": map[string]any{"cancelled": true, "alreadyCancelled": false},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	svc, db := setupPaymentServiceWalletTest(t)
	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Unified",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "unified",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             server.URL,
			"checkout_base_url":   "https://moin.cash",
			"api_key":             "ck_test_method_switch_key",
			"webhook_secret":      "whsec_method_switch_secret_1234",
			"payment_environment": "sandbox",
			"ui_mode":             "embedded",
		},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}

	orderExpiresAt := time.Now().UTC().Add(30 * time.Minute)
	order := &orderdomain.Order{
		OrderNo:          "NT_METHOD_SWITCH_001",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("22.00")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("22.00")),
		ExpiresAt:        &orderExpiresAt,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}

	// 0. 非法 payment_method 直接返回 ErrPaymentInvalid，不建单
	if _, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:       order.ID,
		ChannelID:     channel.ID,
		PaymentMethod: "../evil",
		Context:       context.Background(),
	}); !errors.Is(err, ErrPaymentInvalid) {
		t.Fatalf("invalid payment_method err = %v, want ErrPaymentInvalid", err)
	}

	// 1. 首次以 usdt-trc20 建单：落库 session.ExpiresAt（早于 order.ExpiresAt）和 moincash_selected_method
	first, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:       order.ID,
		ChannelID:     channel.ID,
		PaymentMethod: " USDT-TRC20 ",
		Context:       context.Background(),
	})
	if err != nil {
		t.Fatalf("first CreatePayment failed: %v", err)
	}
	if createSeq.Load() != 1 || first.Payment.ProviderRef != "sess-method-switch-1" {
		t.Fatalf("unexpected first payment: seq=%d ref=%s", createSeq.Load(), first.Payment.ProviderRef)
	}
	if first.Payment.ExpiredAt == nil || !first.Payment.ExpiredAt.Equal(sessionExpiresAt) {
		t.Fatalf("payment.ExpiredAt = %v, want %v (earlier of session and order)", first.Payment.ExpiredAt, sessionExpiresAt)
	}
	if got := first.Payment.ProviderPayload[paymentcontract.GatewayPayloadSelectedMethod]; got != "usdt-trc20" {
		t.Fatalf("moincash_selected_method = %v, want usdt-trc20", got)
	}
	if lastFilter == nil || lastFilter["defaultMethod"] != "usdt-trc20" {
		t.Fatalf("expected single-method filter usdt-trc20, got %+v", lastFilter)
	}

	// 2. 同单同渠道且相同 payment_method（未过期）：复用原支付单，不重建也不 cancel
	reused, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:       order.ID,
		ChannelID:     channel.ID,
		PaymentMethod: "usdt-trc20",
		Context:       context.Background(),
	})
	if err != nil {
		t.Fatalf("reuse CreatePayment failed: %v", err)
	}
	if createSeq.Load() != 1 || reused.Payment.ID != first.Payment.ID {
		t.Fatalf("expected reuse of payment %d, got seq=%d id=%d", first.Payment.ID, createSeq.Load(), reused.Payment.ID)
	}

	// 3. 同单同渠道切换为 usdt-bep20：不复用，创建新会话并异步 S2S cancel 旧会话
	switched, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:       order.ID,
		ChannelID:     channel.ID,
		PaymentMethod: "usdt-bep20",
		Context:       context.Background(),
	})
	if err != nil {
		t.Fatalf("switched CreatePayment failed: %v", err)
	}
	if createSeq.Load() != 2 || switched.Payment.ID == first.Payment.ID || switched.Payment.ProviderRef != "sess-method-switch-2" {
		t.Fatalf("expected new payment on method switch, got seq=%d id=%d ref=%s", createSeq.Load(), switched.Payment.ID, switched.Payment.ProviderRef)
	}
	if got := switched.Payment.ProviderPayload[paymentcontract.GatewayPayloadSelectedMethod]; got != "usdt-bep20" {
		t.Fatalf("switched moincash_selected_method = %v, want usdt-bep20", got)
	}
	if lastFilter == nil || lastFilter["defaultMethod"] != "usdt-bep20" {
		t.Fatalf("expected single-method filter usdt-bep20, got %+v", lastFilter)
	}

	svc.WaitGatewayCancelTasks()
	select {
	case canceledPath := <-canceledPaths:
		if canceledPath != "/cash/v1/merchant/checkout/sessions/sess-method-switch-1/cancel" {
			t.Fatalf("canceledPath = %q, want old trc20 session", canceledPath)
		}
	default:
		t.Fatal("expected S2S cancel call for superseded usdt-trc20 session")
	}

	var reloadedFirst paymentdomain.Payment
	if err := db.First(&reloadedFirst, first.Payment.ID).Error; err != nil {
		t.Fatalf("reload first payment: %v", err)
	}
	if reloadedFirst.Status != constants.PaymentStatusExpired || reloadedFirst.SupersededAt == nil {
		t.Fatalf("old payment should be expired & superseded, got status=%s superseded_at=%v", reloadedFirst.Status, reloadedFirst.SupersededAt)
	}

	// 4. P0-1 过期拦截：把当前支付单的 expired_at 置为过去时间后，再次用相同 usdt-bep20 发起支付必须新建会话而非复用死会话
	past := time.Now().Add(-1 * time.Minute)
	if err := db.Model(&paymentdomain.Payment{}).Where("id = ?", switched.Payment.ID).Update("expired_at", past).Error; err != nil {
		t.Fatalf("expire switched payment in db: %v", err)
	}
	recreated, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:       order.ID,
		ChannelID:     channel.ID,
		PaymentMethod: "usdt-bep20",
		Context:       context.Background(),
	})
	if err != nil {
		t.Fatalf("recreate after expiry failed: %v", err)
	}
	if createSeq.Load() != 3 || recreated.Payment.ID == switched.Payment.ID {
		t.Fatalf("expired payment must not be reused, got seq=%d id=%d", createSeq.Load(), recreated.Payment.ID)
	}
	svc.WaitGatewayCancelTasks()
}

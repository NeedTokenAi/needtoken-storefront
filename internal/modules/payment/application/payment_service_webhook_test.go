package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	moincashadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/moincash"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

func TestSupportsBlindWebhookCandidateMatching(t *testing.T) {
	cases := []struct {
		channelType string
		want        bool
	}{
		{constants.PaymentChannelTypeWechat, true},
		{constants.PaymentChannelTypeStripe, true},
		{constants.PaymentChannelTypePaypal, false},
		{constants.PaymentChannelTypeAlipay, false},
		{"", false},
		{"  WECHAT  ", true},
	}
	for _, tc := range cases {
		if got := supportsBlindWebhookCandidateMatching(tc.channelType); got != tc.want {
			t.Fatalf("channelType=%q: got %v, want %v", tc.channelType, got, tc.want)
		}
	}
}

// TestHandleWechatWebhookFallbackNoCandidate 验证 channel_id 为 0 且没有任何 active wechat
// channel 时,wechat webhook 返回 ErrPaymentChannelNotFound(而非 ErrPaymentInvalid);
// 这是相对 67bbc47 重构后回归行为(硬性拒绝 channel_id==0)的关键修复。
func TestHandleWechatWebhookFallbackNoCandidate(t *testing.T) {
	svc, _ := setupPaymentServiceWalletTest(t)

	_, _, err := svc.HandleWechatWebhook(WebhookCallbackInput{
		ChannelID: 0,
		Body:      []byte(`{"resource":{}}`),
		Headers:   map[string]string{},
	})
	if !errors.Is(err, ErrPaymentChannelNotFound) {
		t.Fatalf("expected ErrPaymentChannelNotFound for empty wechat candidate list, got: %v", err)
	}
}

// TestHandlePaypalWebhookRequiresChannelID 验证 paypal webhook 必须带 channel_id,
// 不具备盲匹配能力;channel_id==0 直接走 ErrPaymentInvalid。
func TestHandlePaypalWebhookRequiresChannelID(t *testing.T) {
	svc, _ := setupPaymentServiceWalletTest(t)

	_, _, err := svc.HandlePaypalWebhook(WebhookCallbackInput{
		ChannelID: 0,
		Body:      []byte(`{}`),
		Headers:   map[string]string{},
	})
	if !errors.Is(err, ErrPaymentInvalid) {
		t.Fatalf("expected ErrPaymentInvalid for paypal without channel_id, got: %v", err)
	}
}

func TestMergeProviderPayload_ProtectsFrozenPaymentEnvironment(t *testing.T) {
	existing := jsonmap.JSON{
		paymentcontract.GatewayPayloadPaymentEnvironment: "sandbox",
		"display_channel_type":                           "moincash",
	}
	incoming := jsonmap.JSON{
		paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		"moincash_attempt_order_id":                      "attempt-1",
	}
	merged := mergeProviderPayload(existing, incoming)
	if got := merged[paymentcontract.GatewayPayloadPaymentEnvironment]; got != "sandbox" {
		t.Fatalf("frozen payment environment was overwritten: got %v, want sandbox", got)
	}
	if merged["moincash_attempt_order_id"] != "attempt-1" {
		t.Fatalf("incoming non-frozen field was not merged: %+v", merged)
	}
	if existing[paymentcontract.GatewayPayloadPaymentEnvironment] != "sandbox" {
		t.Fatalf("existing map mutated")
	}
}

func TestHandleMoinCashWebhook_EndToEndSecurityAndLogs(t *testing.T) {
	t.Setenv("MOINCASH_WH_LIVE_API_KEY", "ck_live_env_test_key_001")
	t.Setenv("MOINCASH_WH_LIVE_SECRET", "whsec_live_env_secret_12345678")

	svc, db := setupPaymentServiceWalletTest(t)

	liveChannel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Live",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             "https://api.moin.cash",
			"api_key":             "env:MOINCASH_WH_LIVE_API_KEY",
			"webhook_secret":      "env:MOINCASH_WH_LIVE_SECRET",
			"payment_environment": "live",
		},
	}
	if err := db.Create(liveChannel).Error; err != nil {
		t.Fatalf("create live channel: %v", err)
	}

	order := &orderdomain.Order{
		OrderNo:          "NT_WH_001",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("19.99")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("19.99")),
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}

	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       liveChannel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("19.99")),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-wh-live-1",
		GatewayOrderNo:  "DJP_WH_001",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment: %v", err)
	}

	nowTS := time.Now().UTC().Unix()
	secret := "whsec_live_env_secret_12345678"

	// 1. 错签被拒并落库 signature_invalid（且脱敏头严禁包含 Authorization，X-Cash-Signature 保留 t 且签名掩码）
	badBody := []byte(`{"id":"evt-bad","type":"acquiring.order.paid","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"orderId":"att-bad","paymentRequestId":"sess-wh-live-1","amount":"19.990000000000000000","currency":"USD","metadata":{"order_no":"NT_WH_001","gateway_order_no":"DJP_WH_001"}}}`)
	_, _, err := svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: liveChannel.ID,
		Headers: map[string]string{
			"Authorization":    "Bearer should-never-be-logged",
			"Content-Type":     "application/json",
			"X-Cash-Signature": moincashadapter.SignWebhookHeader("whsec_wrong_secret_12345678", nowTS, badBody),
		},
		Body:     badBody,
		ClientIP: "203.0.113.10",
		Context:  context.Background(),
	})
	if !errors.Is(err, ErrPaymentWebhookSignatureInvalid) {
		t.Fatalf("expected ErrPaymentWebhookSignatureInvalid, got %v", err)
	}

	// 2. 沙箱事件打 live 渠道（即使不传 channel_id 盲遍历）也必须被拒并落库 env_mismatch
	sbxBody := []byte(`{"id":"evt-sbx","type":"sandbox.acquiring.order.paid","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"environment":"sandbox","orderId":"att-sbx","paymentRequestId":"sess-wh-live-1","amount":"19.990000000000000000","currency":"USD","metadata":{"order_no":"NT_WH_001","gateway_order_no":"DJP_WH_001"}}}`)
	_, _, err = svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: 0, // blind channel matching
		Headers: map[string]string{
			"X-Cash-Signature": moincashadapter.SignWebhookHeader(secret, nowTS, sbxBody),
		},
		Body:     sbxBody,
		ClientIP: "203.0.113.11",
		Context:  context.Background(),
	})
	if !errors.Is(err, ErrPaymentWebhookEnvMismatch) {
		t.Fatalf("expected ErrPaymentWebhookEnvMismatch for sandbox event on live channel, got %v", err)
	}

	// 3. 金额不匹配被拒并落库 amount_mismatch
	mismatchBody := []byte(`{"id":"evt-amt","type":"acquiring.order.paid","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"orderId":"att-amt","paymentRequestId":"sess-wh-live-1","amount":"1.000000000000000000","currency":"USD","metadata":{"order_no":"NT_WH_001","gateway_order_no":"DJP_WH_001"}}}`)
	_, _, err = svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: liveChannel.ID,
		Headers: map[string]string{
			"X-Cash-Signature": moincashadapter.SignWebhookHeader(secret, nowTS, mismatchBody),
		},
		Body:    mismatchBody,
		Context: context.Background(),
	})
	if !errors.Is(err, ErrPaymentAmountMismatch) {
		t.Fatalf("expected ErrPaymentAmountMismatch, got %v", err)
	}

	// 4. 非入账事件 merchant.test 验签通过后落库 ignored 并返回 nil（HTTP 200），不改支付状态
	testEventBody := []byte(`{"id":"evt-test","type":"merchant.test","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"ping":"pong"}}`)
	ignPay, ignType, err := svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: liveChannel.ID,
		Headers: map[string]string{
			"X-Cash-Signature": moincashadapter.SignWebhookHeader(secret, nowTS, testEventBody),
		},
		Body:    testEventBody,
		Context: context.Background(),
	})
	if err != nil || ignPay != nil || ignType != "merchant.test" {
		t.Fatalf("merchant.test got (%v, %q, %v), want (nil, merchant.test, nil)", ignPay, ignType, err)
	}

	// 5. metadata.gateway_order_no 与支付单不匹配必须拒绝
	wrongMetaBody := []byte(`{"id":"evt-meta","type":"acquiring.order.paid","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"orderId":"att-meta","paymentRequestId":"sess-wh-live-1","amount":"19.990000000000000000","currency":"USD","metadata":{"gateway_order_no":"DJP_WRONG_999"}}}`)
	_, _, err = svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: liveChannel.ID,
		Headers: map[string]string{
			"X-Cash-Signature": moincashadapter.SignWebhookHeader(secret, nowTS, wrongMetaBody),
		},
		Body:    wrongMetaBody,
		Context: context.Background(),
	})
	if !errors.Is(err, ErrPaymentInvalid) {
		t.Fatalf("expected ErrPaymentInvalid for mismatched metadata gateway_order_no, got %v", err)
	}

	// 6. 合法跨币种 quote + 18 位小数入账（盲匹配 channel_id=0 + 多 v1 签名）
	paidBody := []byte(`{"id":"evt-paid-1","type":"acquiring.order.paid","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"orderId":"attempt-uuid-999","orderNo":"MC-999","paymentRequestId":"sess-wh-live-1","status":"paid","amount":"19.990000000000000000","receivedAmount":"19.990000000000000000","currency":"USDT","paymentMethod":"usdt-trc20","quote":{"pricingCurrency":"USD","pricingAmount":"19.99","payCurrency":"USDT","payAmount":"19.99","rate":"1","source":"peg"},"metadata":{"order_no":"NT_WH_001","gateway_order_no":"DJP_WH_001"}}}`)
	multiSig := moincashadapter.SignWebhookHeader("whsec_old_key_1234567890", nowTS, paidBody) + ",v1=" + moincashadapter.ComputeWebhookSignature(secret, nowTS, paidBody)
	paid, evType, err := svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: 0,
		Headers: map[string]string{
			"X-Cash-Signature": multiSig,
			"CF-Ray":           "ray-12345",
		},
		Body:     paidBody,
		ClientIP: "203.0.113.12",
		Context:  context.Background(),
	})
	if err != nil {
		t.Fatalf("valid live webhook failed: %v", err)
	}
	if paid == nil || paid.Status != constants.PaymentStatusSuccess || evType != "acquiring.order.paid" {
		t.Fatalf("unexpected paid result: payment=%+v eventType=%q", paid, evType)
	}
	if got := paid.ProviderPayload["moincash_attempt_order_id"]; got != "attempt-uuid-999" {
		t.Fatalf("moincash_attempt_order_id = %v, want attempt-uuid-999", got)
	}
	if got := paid.FrozenPaymentEnvironment(); got != "live" {
		t.Fatalf("frozen env = %q, want live", got)
	}

	// 7. 幂等重放同一事件返回成功，绝不报错或重复履约
	replay, _, err := svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: liveChannel.ID,
		Headers: map[string]string{
			"X-Cash-Signature": moincashadapter.SignWebhookHeader(secret, nowTS, paidBody),
		},
		Body:    paidBody,
		Context: context.Background(),
	})
	if err != nil || replay == nil || replay.Status != constants.PaymentStatusSuccess {
		t.Fatalf("idempotent replay failed: payment=%+v err=%v", replay, err)
	}

	// 校验 payment_webhook_logs 落库完整性和脱敏策略
	var logs []paymentdomain.PaymentWebhookLog
	if err := db.Order("id asc").Find(&logs).Error; err != nil {
		t.Fatalf("query payment_webhook_logs: %v", err)
	}
	if len(logs) != 7 {
		t.Fatalf("expected 7 webhook log records, got %d", len(logs))
	}
	// 第一条为错签日志
	if logs[0].VerifyStatus != paymentdomain.WebhookVerifyStatusSignatureInvalid || logs[0].HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("log[0] = (%s, %d), want (signature_invalid, 401)", logs[0].VerifyStatus, logs[0].HTTPStatus)
	}
	if _, hasAuth := logs[0].HeadersJSON["Authorization"]; hasAuth {
		t.Fatalf("Authorization header leaked into webhook log: %+v", logs[0].HeadersJSON)
	}
	if sigVal, ok := logs[0].HeadersJSON["X-Cash-Signature"].(string); !ok || !strings.Contains(sigVal, "****") {
		t.Fatalf("X-Cash-Signature not properly masked: %+v", logs[0].HeadersJSON)
	}
	if !strings.Contains(logs[0].RawBody, "evt-bad") {
		t.Fatalf("raw_body missing payload content")
	}
	// 第二条为 env_mismatch
	if logs[1].VerifyStatus != paymentdomain.WebhookVerifyStatusEnvMismatch || logs[1].HTTPStatus != http.StatusBadRequest {
		t.Fatalf("log[1] = (%s, %d), want (env_mismatch, 400)", logs[1].VerifyStatus, logs[1].HTTPStatus)
	}
	// 第三条为 amount_mismatch
	if logs[2].VerifyStatus != paymentdomain.WebhookVerifyStatusAmountMismatch || logs[2].HTTPStatus != http.StatusBadRequest {
		t.Fatalf("log[2] = (%s, %d), want (amount_mismatch, 400)", logs[2].VerifyStatus, logs[2].HTTPStatus)
	}
	// 第四条为 ignored
	if logs[3].VerifyStatus != paymentdomain.WebhookVerifyStatusIgnored || logs[3].HTTPStatus != http.StatusOK {
		t.Fatalf("log[3] = (%s, %d), want (ignored, 200)", logs[3].VerifyStatus, logs[3].HTTPStatus)
	}
	// 第六条为 verified，且关联到真实 order_no 与 payment_id
	if logs[5].VerifyStatus != paymentdomain.WebhookVerifyStatusVerified || logs[5].HTTPStatus != http.StatusOK || logs[5].PaymentID != payment.ID || logs[5].OrderNo != "NT_WH_001" {
		t.Fatalf("log[5] unexpected: %+v", logs[5])
	}
}

func TestMoinCashExchangeRateEndToEndWebhookAndCapture(t *testing.T) {
	const (
		apiKey        = "ck_test_moincash_fx_e2e_key_001"
		webhookSecret = "whsec_moincash_fx_e2e_secret_1234"
		publicToken   = "11223344556677889900aabbccddeeff"
	)

	var lastCreateReq map[string]any
	sessionCounter := 0
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost && r.URL.Path == "/cash/v1/merchant/checkout/sessions" {
			sessionCounter++
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &lastCreateReq)
			sessID := fmt.Sprintf("sess-fx-e2e-%d", sessionCounter)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"mode":         "unified",
				"sessionId":    sessID,
				"publicToken":  publicToken,
				"uiMode":       "embedded",
				"checkoutPath": "/checkout/l/" + publicToken,
				"session": map[string]any{
					"id":          sessID,
					"environment": "sandbox",
					"status":      "active",
					"currency":    lastCreateReq["currency"],
					"amount":      lastCreateReq["amount"],
				},
			})
			return
		}
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/cash/v1/merchant/checkout/sessions/") {
			sessID := strings.TrimPrefix(r.URL.Path, "/cash/v1/merchant/checkout/sessions/")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"data": map[string]any{
					"mode":      "unified",
					"sessionId": sessID,
					"session": map[string]any{
						"id":          sessID,
						"environment": "sandbox",
						"status":      "completed",
						"currency":    "USD",
						"amount":      "4.66",
						"paidAmount":  "4.660000000000000000",
						"paidCount":   1,
						"completedAt": time.Now().UTC().Format(time.RFC3339),
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockServer.Close()

	svc, db := setupPaymentServiceWalletTest(t)

	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Sandbox Card FX",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "card",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             mockServer.URL,
			"checkout_base_url":   "https://checkout.moin.cash",
			"api_key":             apiKey,
			"webhook_secret":      webhookSecret,
			"payment_environment": "sandbox",
			"allowed_currencies":  "USD,EUR,USDC,USDT",
			"target_currency":     "USD",
			"exchange_rate":       "0.14",
			"amount_precision":    2,
			"ui_mode":             "embedded",
		},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create moincash fx channel: %v", err)
	}

	// 场景 1：33.28 CNY 订单 -> 换汇 4.66 USD 建单 -> Webhook 跨币种 quote + 18 位小数对账并精确覆盖 33.28 CNY 订单
	order1 := &orderdomain.Order{
		OrderNo:          "NT_FX_WH_001",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "CNY",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("33.28")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("33.28")),
	}
	if err := db.Create(order1).Error; err != nil {
		t.Fatalf("create order1: %v", err)
	}

	created1, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:   order1.ID,
		ChannelID: channel.ID,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("CreatePayment(order1) failed: %v", err)
	}
	if lastCreateReq["amount"] != "4.66" || lastCreateReq["currency"] != "USD" {
		t.Fatalf("moincash create request = (%v %v), want (4.66 USD)", lastCreateReq["amount"], lastCreateReq["currency"])
	}
	if created1.Payment == nil || created1.Payment.Currency != "USD" || !created1.Payment.Amount.Decimal.Equal(decimal.RequireFromString("4.66")) {
		t.Fatalf("payment after conversion = (%s %s), want (4.66 USD)", created1.Payment.Amount.String(), created1.Payment.Currency)
	}
	if created1.Payment.ProviderPayload["exchange_rate"] != "0.14" ||
		created1.Payment.ProviderPayload["original_amount"] != "33.28" ||
		created1.Payment.ProviderPayload["original_currency"] != "CNY" {
		t.Fatalf("missing fx audit payload fields: %+v", created1.Payment.ProviderPayload)
	}
	if covered := paymentCoveredOrderAmount(created1.Payment, decimal.RequireFromString("4.660000000000000000")); !covered.Equal(decimal.RequireFromString("33.28")) {
		t.Fatalf("paymentCoveredOrderAmount = %s, want 33.28", covered.String())
	}

	nowTS := time.Now().UTC().Unix()
	whBody := []byte(fmt.Sprintf(
		`{"id":"evt-fx-1","type":"sandbox.acquiring.order.paid","createdAt":"%s","dataVersion":1,"data":{"environment":"sandbox","orderId":"att-fx-1","paymentRequestId":"%s","amount":"4.660000000000000000","receivedAmount":"4.660000000000000000","currency":"USDT","paymentMethod":"usdt-trc20","quote":{"pricingCurrency":"USD","pricingAmount":"4.66","payCurrency":"USDT","payAmount":"4.66","rate":"1","source":"peg"},"metadata":{"order_no":"%s","gateway_order_no":"%s"}}}`,
		time.Now().UTC().Format(time.RFC3339),
		created1.Payment.ProviderRef,
		order1.OrderNo,
		created1.Payment.GatewayOrderNo,
	))
	paid1, _, err := svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers: map[string]string{
			"X-Cash-Signature": moincashadapter.SignWebhookHeader(webhookSecret, nowTS, whBody),
		},
		Body:    whBody,
		Context: context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleMoinCashWebhook(order1) failed: %v", err)
	}
	if paid1.Status != constants.PaymentStatusSuccess || paid1.ExceptionCode != "" {
		t.Fatalf("paid1 unexpected: status=%s exception=%s", paid1.Status, paid1.ExceptionCode)
	}
	var reloaded1 orderdomain.Order
	if err := db.First(&reloaded1, order1.ID).Error; err != nil {
		t.Fatalf("reload order1: %v", err)
	}
	if reloaded1.Status != constants.OrderStatusPaid || reloaded1.PaidAt == nil {
		t.Fatalf("order1 not paid after fx webhook: status=%s paid_at=%v", reloaded1.Status, reloaded1.PaidAt)
	}

	// 场景 2：33.28 CNY 订单 -> 换汇 4.66 USD 建单 -> 主动 CapturePayment (QueryPayment 返回 18 位小数 paidAmount) 精确对账入账
	order2 := &orderdomain.Order{
		OrderNo:          "NT_FX_CAP_002",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "CNY",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("33.28")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("33.28")),
	}
	if err := db.Create(order2).Error; err != nil {
		t.Fatalf("create order2: %v", err)
	}
	created2, err := svc.CreatePayment(CreatePaymentInput{
		OrderID:   order2.ID,
		ChannelID: channel.ID,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("CreatePayment(order2) failed: %v", err)
	}
	captured2, err := svc.CapturePayment(CapturePaymentInput{
		PaymentID: created2.Payment.ID,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("CapturePayment(order2) failed: %v", err)
	}
	if captured2.Status != constants.PaymentStatusSuccess || captured2.ExceptionCode != "" {
		t.Fatalf("captured2 unexpected: status=%s exception=%s", captured2.Status, captured2.ExceptionCode)
	}
	var reloaded2 orderdomain.Order
	if err := db.First(&reloaded2, order2.ID).Error; err != nil {
		t.Fatalf("reload order2: %v", err)
	}
	if reloaded2.Status != constants.OrderStatusPaid || reloaded2.PaidAt == nil {
		t.Fatalf("order2 not paid after fx capture: status=%s paid_at=%v", reloaded2.Status, reloaded2.PaidAt)
	}
}

func TestHandleMoinCashWebhook_ExpiredAndVoidedTransitionsWalletReleaseAndSuccessGuard(t *testing.T) {
	const (
		apiKey        = "ck_live_wh_expired_key_123456"
		webhookSecret = "whsec_wh_expired_secret_123456"
	)
	svc, db := setupPaymentServiceWalletTest(t)

	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Live",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "unified",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             "https://api.moin.cash",
			"api_key":             apiKey,
			"webhook_secret":      webhookSecret,
			"payment_environment": "live",
		},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}

	user := &userdomain.User{Email: "expired-webhook@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
	if err := db.Create(user).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	account := &walletdomain.Account{
		UserID:  user.ID,
		Balance: money.FromDecimal(decimal.RequireFromString("5.00")),
	}
	if err := db.Create(account).Error; err != nil {
		t.Fatalf("create wallet account: %v", err)
	}

	// 场景 1：待支付混合订单（钱包已扣 10.00，在线应付 20.00），收到 payment_request.expired：
	// 支付单置为 expired 并安全释放钱包占款（余额 5.00 -> 15.00，订单保持 pending_payment）。
	order1 := &orderdomain.Order{
		OrderNo:          "NT_WH_EXP_001",
		UserID:           user.ID,
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("30.00")),
		WalletPaidAmount: money.FromDecimal(decimal.RequireFromString("10.00")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("20.00")),
	}
	if err := db.Create(order1).Error; err != nil {
		t.Fatalf("create order1: %v", err)
	}
	pay1 := &paymentdomain.Payment{
		OrderID:         order1.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "unified",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("20.00")),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-exp-wallet-1",
		GatewayOrderNo:  "DJP_EXP_001",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(pay1).Error; err != nil {
		t.Fatalf("create pay1: %v", err)
	}

	nowTS := time.Now().UTC().Unix()
	expBody := []byte(`{"id":"evt-exp-1","type":"payment_request.expired","createdAt":"2026-12-21T10:00:00Z","dataVersion":1,"data":{"environment":"live","paymentRequestId":"sess-exp-wallet-1","metadata":{"gateway_order_no":"DJP_EXP_001"}}}`)
	updated1, evType, err := svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   map[string]string{"X-Cash-Signature": moincashadapter.SignWebhookHeader(webhookSecret, nowTS, expBody)},
		Body:      expBody,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleMoinCashWebhook(expired) failed: %v", err)
	}
	if evType != "payment_request.expired" || updated1 == nil || updated1.Status != constants.PaymentStatusExpired || updated1.ExpiredAt == nil {
		t.Fatalf("unexpected expired payment: type=%q payment=%+v", evType, updated1)
	}
	var refreshedAcc walletdomain.Account
	if err := db.Where("user_id = ?", user.ID).First(&refreshedAcc).Error; err != nil {
		t.Fatalf("reload wallet account: %v", err)
	}
	if !refreshedAcc.Balance.Decimal.Equal(decimal.RequireFromString("15.00")) {
		t.Fatalf("wallet balance = %s, want 15.00 after expired release", refreshedAcc.Balance.String())
	}
	var refreshedOrder1 orderdomain.Order
	if err := db.First(&refreshedOrder1, order1.ID).Error; err != nil {
		t.Fatalf("reload order1: %v", err)
	}
	if refreshedOrder1.Status != constants.OrderStatusPendingPayment || !refreshedOrder1.WalletPaidAmount.Decimal.IsZero() {
		t.Fatalf("order1 after expired release: status=%s wallet_paid=%s", refreshedOrder1.Status, refreshedOrder1.WalletPaidAmount.String())
	}

	// 场景 2：已支付成功的支付单收到迟到的 payment_request.voided，绝不回退状态！
	paidAt := time.Now().UTC().Add(-2 * time.Minute)
	order2 := &orderdomain.Order{
		OrderNo:          "NT_WH_VOID_SUCCESS_002",
		UserID:           user.ID,
		Status:           constants.OrderStatusPaid,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("25.00")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("25.00")),
		PaidAt:           &paidAt,
	}
	if err := db.Create(order2).Error; err != nil {
		t.Fatalf("create order2: %v", err)
	}
	pay2 := &paymentdomain.Payment{
		OrderID:         order2.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "unified",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("25.00")),
		Currency:        "USD",
		Status:          constants.PaymentStatusSuccess,
		PaidAt:          &paidAt,
		ProviderRef:     "sess-paid-never-revert",
		GatewayOrderNo:  "DJP_PAID_GUARD_002",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(pay2).Error; err != nil {
		t.Fatalf("create pay2: %v", err)
	}
	voidBody := []byte(`{"id":"evt-void-2","type":"payment_request.voided","createdAt":"2026-12-21T10:05:00Z","dataVersion":1,"data":{"environment":"live","paymentRequestId":"sess-paid-never-revert","metadata":{"gateway_order_no":"DJP_PAID_GUARD_002"}}}`)
	updated2, _, err := svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   map[string]string{"X-Cash-Signature": moincashadapter.SignWebhookHeader(webhookSecret, nowTS, voidBody)},
		Body:      voidBody,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleMoinCashWebhook(voided on success) failed: %v", err)
	}
	if updated2 == nil || updated2.Status != constants.PaymentStatusSuccess {
		t.Fatalf("paid payment must never revert on voided webhook, got status=%v", updated2)
	}
	var reloadedPay2 paymentdomain.Payment
	if err := db.First(&reloadedPay2, pay2.ID).Error; err != nil {
		t.Fatalf("reload pay2: %v", err)
	}
	if reloadedPay2.Status != constants.PaymentStatusSuccess {
		t.Fatalf("persisted pay2 status = %q, want success", reloadedPay2.Status)
	}

	// 场景 3：钱包充值单带有未来 session.ExpiredAt 时，过期前收到成功回调必须正常入账
	futureExp := time.Now().UTC().Add(15 * time.Minute)
	rechargePay := &paymentdomain.Payment{
		OrderID:         0,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "unified",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("10.00")),
		Currency:        "CNY",
		Status:          constants.PaymentStatusPending,
		ExpiredAt:       &futureExp,
		ProviderRef:     "sess-recharge-future-exp",
		GatewayOrderNo:  "DJP_RECH_EXP_001",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(rechargePay).Error; err != nil {
		t.Fatalf("create recharge payment: %v", err)
	}
	rechargeOrder := &walletdomain.RechargeOrder{
		RechargeNo:      "WR_FUTURE_EXP_001",
		UserID:          user.ID,
		PaymentID:       rechargePay.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "unified",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("10.00")),
		PayableAmount:   money.FromDecimal(decimal.RequireFromString("10.00")),
		Currency:        "CNY",
		Status:          constants.WalletRechargeStatusPending,
	}
	if err := db.Create(rechargeOrder).Error; err != nil {
		t.Fatalf("create recharge order: %v", err)
	}
	rechargePaidBody := []byte(`{"id":"evt-rech-1","type":"acquiring.order.paid","createdAt":"2026-12-21T10:01:00Z","dataVersion":1,"data":{"environment":"live","orderId":"att-rech-1","paymentRequestId":"sess-recharge-future-exp","amount":"10.00","currency":"CNY","metadata":{"gateway_order_no":"DJP_RECH_EXP_001"}}}`)
	rechUpdated, _, err := svc.HandleMoinCashWebhook(WebhookCallbackInput{
		ChannelID: channel.ID,
		Headers:   map[string]string{"X-Cash-Signature": moincashadapter.SignWebhookHeader(webhookSecret, nowTS, rechargePaidBody)},
		Body:      rechargePaidBody,
		Context:   context.Background(),
	})
	if err != nil {
		t.Fatalf("HandleMoinCashWebhook(recharge with future expires_at) failed: %v", err)
	}
	if rechUpdated.Status != constants.PaymentStatusSuccess || rechUpdated.ExceptionCode != "" {
		t.Fatalf("recharge payment unexpected: status=%s exception=%s", rechUpdated.Status, rechUpdated.ExceptionCode)
	}
	var reloadedAccAfterRech walletdomain.Account
	if err := db.Where("user_id = ?", user.ID).First(&reloadedAccAfterRech).Error; err != nil {
		t.Fatalf("reload wallet account after recharge: %v", err)
	}
	if !reloadedAccAfterRech.Balance.Decimal.Equal(decimal.RequireFromString("25.00")) {
		t.Fatalf("wallet balance after recharge = %s, want 25.00", reloadedAccAfterRech.Balance.String())
	}
}

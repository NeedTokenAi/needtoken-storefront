package application

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	moincashadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/moincash"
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

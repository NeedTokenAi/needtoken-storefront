package moincashadapter

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	gatewaycommon "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/common"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

const (
	webhookSignatureHeader = "X-Cash-Signature"
	webhookReplayWindowSec = 300
)

// ComputeWebhookSignature 使用 moin.cash 真实契约计算 HMAC-SHA256("<t>.<rawBody>") 十六进制签名。
func ComputeWebhookSignature(secret string, timestamp int64, rawBody []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	_, _ = mac.Write([]byte("."))
	_, _ = mac.Write(rawBody)
	return hex.EncodeToString(mac.Sum(nil))
}

// SignWebhookHeader 生成符合 moin.cash 格式的 X-Cash-Signature 请求头。
func SignWebhookHeader(secret string, timestamp int64, rawBody []byte) string {
	return fmt.Sprintf("t=%d,v1=%s", timestamp, ComputeWebhookSignature(secret, timestamp, rawBody))
}

// ParseCashSignatureHeader 解析 X-Cash-Signature: t=<unix>,v1=<hex>[,v1=<hex2>...]。
func ParseCashSignatureHeader(header string) (int64, []string, bool) {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return 0, nil, false
	}
	var (
		hasTS bool
		ts    int64
		sigs  []string
	)
	for _, part := range strings.Split(trimmed, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.ToLower(strings.TrimSpace(kv[0]))
		v := strings.TrimSpace(kv[1])
		switch k {
		case "t":
			parsed, err := strconv.ParseInt(v, 10, 64)
			if err != nil || parsed <= 0 {
				return 0, nil, false
			}
			ts = parsed
			hasTS = true
		case "v1":
			if v != "" {
				sigs = append(sigs, strings.ToLower(v))
			}
		}
	}
	if !hasTS || len(sigs) == 0 {
		return 0, nil, false
	}
	return ts, sigs, true
}

// MaskCashSignatureHeader 脱敏 X-Cash-Signature，保留时间戳与每段签名末 4 位。
func MaskCashSignatureHeader(header string) string {
	trimmed := strings.TrimSpace(header)
	if trimmed == "" {
		return ""
	}
	parts := strings.Split(trimmed, ",")
	masked := make([]string, 0, len(parts))
	for _, part := range parts {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		k := strings.TrimSpace(kv[0])
		v := strings.TrimSpace(kv[1])
		if strings.EqualFold(k, "t") {
			masked = append(masked, "t="+v)
			continue
		}
		if len(v) > 4 {
			masked = append(masked, k+"=****"+v[len(v)-4:])
		} else if v != "" {
			masked = append(masked, k+"=****")
		}
	}
	return strings.Join(masked, ",")
}

type webhookEnvelope struct {
	ID          string           `json:"id"`
	Type        string           `json:"type"`
	CreatedAt   string           `json:"createdAt"`
	DataVersion int              `json:"dataVersion"`
	Data        webhookEventData `json:"data"`
}

type webhookEventData struct {
	Environment       string                 `json:"environment"`
	OrderID           string                 `json:"orderId"`
	OrderNo           string                 `json:"orderNo"`
	PaymentRequestID  string                 `json:"paymentRequestId"`
	ClientReferenceID string                 `json:"clientReferenceId"`
	Status            string                 `json:"status"`
	Amount            string                 `json:"amount"`
	ReceivedAmount    string                 `json:"receivedAmount"`
	PayableAmount     string                 `json:"payableAmount"`
	Currency          string                 `json:"currency"`
	PaymentMethod     string                 `json:"paymentMethod"`
	CustodyMode       string                 `json:"custodyMode"`
	AddressMode       string                 `json:"addressMode"`
	Verification      string                 `json:"verification"`
	TxHash            string                 `json:"txHash"`
	Quote             *moinCashQuote         `json:"quote"`
	Metadata          map[string]interface{} `json:"metadata"`
}

func (a *moinCashAdapter) ParseWebhook(_ context.Context, raw jsonmap.JSON, headers map[string]string, body []byte, now time.Time) (*paymentcontract.GatewayCallbackResult, error) {
	cfg, err := parseConfig(raw)
	if err != nil {
		return nil, err
	}
	if len(body) == 0 {
		return nil, paymentcontract.ErrGatewayResponseInvalid
	}

	sigHeader := lookupHeaderCI(headers, webhookSignatureHeader)
	ts, sigs, ok := ParseCashSignatureHeader(sigHeader)
	if !ok {
		return nil, fmt.Errorf("%w: missing or malformed X-Cash-Signature", paymentcontract.ErrGatewaySignatureInvalid)
	}

	refNow := now
	if refNow.IsZero() {
		refNow = a.now()
	}
	diff := refNow.UTC().Unix() - ts
	if diff < 0 {
		diff = -diff
	}
	if diff > webhookReplayWindowSec {
		return nil, fmt.Errorf("%w: webhook timestamp outside replay window", paymentcontract.ErrGatewaySignatureInvalid)
	}

	if !verifyAnySignature(cfg.WebhookSecrets, ts, body, sigs) {
		return nil, fmt.Errorf("%w: X-Cash-Signature mismatch", paymentcontract.ErrGatewaySignatureInvalid)
	}

	var env webhookEnvelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("%w: invalid webhook JSON envelope", paymentcontract.ErrGatewayResponseInvalid)
	}
	eventType := strings.ToLower(strings.TrimSpace(env.Type))
	if eventType == "" {
		return nil, fmt.Errorf("%w: missing webhook event type", paymentcontract.ErrGatewayResponseInvalid)
	}

	expectedEnv := cfg.EffectiveEnvironment()
	dataEnv := strings.ToLower(strings.TrimSpace(env.Data.Environment))

	// 过期 / 作废事件：严格核对渠道环境隔离后映射为 PaymentStatusExpired，
	// 以便及时关闭本地 pending/initiated 支付单并安全释放未被取代的钱包占款（已 success 绝不回退）。
	switch eventType {
	case "payment_request.expired",
		"payment_request.voided",
		"sandbox.payment_request.expired",
		"sandbox.payment_request.voided":
		switch expectedEnv {
		case "live":
			if strings.HasPrefix(eventType, "sandbox.") || dataEnv == "sandbox" || (dataEnv != "" && dataEnv != "live") {
				return nil, fmt.Errorf("%w: live channel rejected event %s (env=%q)", paymentcontract.ErrGatewayEnvMismatch, eventType, dataEnv)
			}
		case "sandbox":
			if dataEnv == "live" || (dataEnv != "" && dataEnv != "sandbox") {
				return nil, fmt.Errorf("%w: sandbox channel rejected event %s (env=%q)", paymentcontract.ErrGatewayEnvMismatch, eventType, dataEnv)
			}
		default:
			return nil, fmt.Errorf("%w: unsupported channel environment %q", paymentcontract.ErrGatewayEnvMismatch, expectedEnv)
		}
		providerRef := gatewaycommon.PickFirstNonEmpty(env.Data.PaymentRequestID, env.Data.OrderID)
		orderNo := metadataString(env.Data.Metadata, "gateway_order_no")
		if providerRef == "" && orderNo == "" {
			return nil, fmt.Errorf("%w: webhook %s missing paymentRequestId, orderId and gateway_order_no", paymentcontract.ErrGatewayResponseInvalid, eventType)
		}
		return &paymentcontract.GatewayCallbackResult{
			OrderNo:     orderNo,
			ProviderRef: providerRef,
			Status:      constants.PaymentStatusExpired,
			Payload:     buildWebhookPayload(&env, dataEnv),
		}, nil
	}

	// 非入账事件：验签通过后允许忽略并返回 HTTP 200，但若明确存在跨环境 sandbox/live 错配仍需拦截。
	switch eventType {
	case "merchant.test",
		"acquiring.order.refund_updated",
		"acquiring.order.dispute_updated",
		"acquiring.order.funds_reorg_compensated",
		"payment_request.partially_paid",
		"payment_request.paid":
		if (expectedEnv == "live" && dataEnv == "sandbox") || (expectedEnv == "sandbox" && dataEnv == "live") {
			return nil, fmt.Errorf("%w: webhook event %s environment %q mismatches channel %q", paymentcontract.ErrGatewayEnvMismatch, eventType, dataEnv, expectedEnv)
		}
		return &paymentcontract.GatewayCallbackResult{
			ProviderRef: gatewaycommon.PickFirstNonEmpty(env.Data.PaymentRequestID, env.Data.OrderID),
			OrderNo:     metadataString(env.Data.Metadata, "gateway_order_no"),
			Status:      "",
			Payload:     buildWebhookPayload(&env, dataEnv),
		}, nil
	}

	// 双向环境硬隔离（入账事件）：
	switch expectedEnv {
	case "live":
		if strings.HasPrefix(eventType, "sandbox.") || dataEnv == "sandbox" || (dataEnv != "" && dataEnv != "live") {
			return nil, fmt.Errorf("%w: live channel rejected event %s (env=%q)", paymentcontract.ErrGatewayEnvMismatch, eventType, dataEnv)
		}
		if eventType != "acquiring.order.paid" && eventType != "acquiring.order.settled" {
			return &paymentcontract.GatewayCallbackResult{
				ProviderRef: gatewaycommon.PickFirstNonEmpty(env.Data.PaymentRequestID, env.Data.OrderID),
				OrderNo:     metadataString(env.Data.Metadata, "gateway_order_no"),
				Status:      "",
				Payload:     buildWebhookPayload(&env, dataEnv),
			}, nil
		}
	case "sandbox":
		if eventType == "acquiring.order.paid" || eventType == "acquiring.order.settled" || dataEnv == "live" {
			return nil, fmt.Errorf("%w: sandbox channel rejected live event %s (env=%q)", paymentcontract.ErrGatewayEnvMismatch, eventType, dataEnv)
		}
		if eventType != "sandbox.acquiring.order.paid" {
			return &paymentcontract.GatewayCallbackResult{
				ProviderRef: gatewaycommon.PickFirstNonEmpty(env.Data.PaymentRequestID, env.Data.OrderID),
				OrderNo:     metadataString(env.Data.Metadata, "gateway_order_no"),
				Status:      "",
				Payload:     buildWebhookPayload(&env, dataEnv),
			}, nil
		}
		if dataEnv != "sandbox" {
			return nil, fmt.Errorf("%w: sandbox event requires data.environment=sandbox, got %q", paymentcontract.ErrGatewayEnvMismatch, dataEnv)
		}
	default:
		return nil, fmt.Errorf("%w: unsupported channel environment %q", paymentcontract.ErrGatewayEnvMismatch, expectedEnv)
	}

	providerRef := gatewaycommon.PickFirstNonEmpty(env.Data.PaymentRequestID, env.Data.OrderID)
	if providerRef == "" {
		return nil, fmt.Errorf("%w: webhook missing paymentRequestId and orderId", paymentcontract.ErrGatewayResponseInvalid)
	}

	// 跨币种报价与 18 位小数核对：优先使用 data.quote 的标价金额与标价币种，否则用 data.amount / data.currency。
	reconcileAmountRaw := strings.TrimSpace(env.Data.Amount)
	reconcileCurrency := strings.ToUpper(strings.TrimSpace(env.Data.Currency))
	if env.Data.Quote != nil &&
		strings.TrimSpace(env.Data.Quote.PricingAmount) != "" &&
		strings.TrimSpace(env.Data.Quote.PricingCurrency) != "" {
		reconcileAmountRaw = strings.TrimSpace(env.Data.Quote.PricingAmount)
		reconcileCurrency = strings.ToUpper(strings.TrimSpace(env.Data.Quote.PricingCurrency))
	}
	amt, err := decimal.NewFromString(reconcileAmountRaw)
	if err != nil || !amt.IsPositive() {
		return nil, fmt.Errorf("%w: invalid webhook amount", paymentcontract.ErrGatewayResponseInvalid)
	}
	if reconcileCurrency == "" {
		return nil, fmt.Errorf("%w: missing webhook currency", paymentcontract.ErrGatewayResponseInvalid)
	}

	var paidAt *time.Time
	if createdAt := strings.TrimSpace(env.CreatedAt); createdAt != "" {
		if parsed, parseErr := time.Parse(time.RFC3339Nano, createdAt); parseErr == nil {
			utc := parsed.UTC()
			paidAt = &utc
		}
	}

	return &paymentcontract.GatewayCallbackResult{
		OrderNo:     metadataString(env.Data.Metadata, "gateway_order_no"),
		ProviderRef: providerRef,
		Status:      constants.PaymentStatusSuccess,
		Amount:      money.FromDecimal(amt),
		Currency:    reconcileCurrency,
		PaidAt:      paidAt,
		Payload:     buildWebhookPayload(&env, dataEnv),
	}, nil
}

func buildWebhookPayload(env *webhookEnvelope, dataEnv string) jsonmap.JSON {
	payload := jsonmap.JSON{
		"provider":            constants.PaymentProviderMoinCash,
		"moincash_event_id":   strings.TrimSpace(env.ID),
		"moincash_event_type": strings.TrimSpace(env.Type),
	}
	set := func(k, v string) {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			payload[k] = trimmed
		}
	}
	set("moincash_response_env", dataEnv)
	set("moincash_attempt_order_id", env.Data.OrderID)
	set("moincash_order_no", env.Data.OrderNo)
	set("moincash_payment_request_id", env.Data.PaymentRequestID)
	set("moincash_payment_method", env.Data.PaymentMethod)
	set("moincash_paid_currency", strings.ToUpper(strings.TrimSpace(env.Data.Currency)))
	set("moincash_paid_amount", env.Data.Amount)
	set("moincash_received_amount", env.Data.ReceivedAmount)
	set("moincash_payable_amount", env.Data.PayableAmount)
	set("moincash_custody_mode", env.Data.CustodyMode)
	set("moincash_address_mode", env.Data.AddressMode)
	set("moincash_verification", env.Data.Verification)
	set("moincash_tx_hash", env.Data.TxHash)
	if gwNo := metadataString(env.Data.Metadata, "gateway_order_no"); gwNo != "" {
		payload["moincash_metadata_gateway_order_no"] = gwNo
	}
	if bizNo := metadataString(env.Data.Metadata, "order_no"); bizNo != "" {
		payload["moincash_metadata_order_no"] = bizNo
	}
	if env.Data.Quote != nil {
		set("moincash_quote_pricing_currency", strings.ToUpper(strings.TrimSpace(env.Data.Quote.PricingCurrency)))
		set("moincash_quote_pricing_amount", env.Data.Quote.PricingAmount)
		set("moincash_quote_pay_currency", strings.ToUpper(strings.TrimSpace(env.Data.Quote.PayCurrency)))
		set("moincash_quote_pay_amount", env.Data.Quote.PayAmount)
		set("moincash_quote_rate", env.Data.Quote.Rate)
		set("moincash_quote_source", env.Data.Quote.Source)
	}
	return payload
}

func verifyAnySignature(secrets []string, ts int64, rawBody []byte, providedSigs []string) bool {
	for _, secret := range secrets {
		expectedHex := ComputeWebhookSignature(secret, ts, rawBody)
		expectedBytes, err := hex.DecodeString(expectedHex)
		if err != nil {
			continue
		}
		for _, candidate := range providedSigs {
			gotBytes, decErr := hex.DecodeString(candidate)
			if decErr != nil {
				continue
			}
			if hmac.Equal(gotBytes, expectedBytes) {
				return true
			}
		}
	}
	return false
}

func lookupHeaderCI(headers map[string]string, target string) string {
	for k, v := range headers {
		if strings.EqualFold(strings.TrimSpace(k), target) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func metadataString(meta map[string]interface{}, key string) string {
	if meta == nil {
		return ""
	}
	val, ok := meta[key]
	if !ok || val == nil {
		return ""
	}
	if s, ok := val.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(val))
}

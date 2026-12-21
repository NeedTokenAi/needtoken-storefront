package presenter

import (
	"net/url"
	"strings"

	"github.com/dujiao-next/internal/constants"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

const defaultMoinCashEmbedOrigin = "https://moin.cash"

// EmbeddedCheckoutInfo 是嵌入式收银台（如 moin.cash）需要向前端透出的公开只读会话信息。
// 仅包含公开会话令牌（32 位 publicToken，非 API Key）、UI 模式与安全派生的 embed_origin，
// 绝不包含任何商户密钥或内部回调字段。
type EmbeddedCheckoutInfo struct {
	ClientSecret   string
	CheckoutUIMode string
	EmbedOrigin    string
}

// HasAny 返回是否存在可供前端使用的嵌入式/无头收银会话字段。
func (info EmbeddedCheckoutInfo) HasAny() bool {
	return info.ClientSecret != "" && info.CheckoutUIMode != ""
}

// ExtractEmbeddedCheckoutInfo 从 Payment 的公开字段与 ProviderPayload 中提取嵌入式收银只读视图。
// 仅当 providerType 为 moincash、保存了合法的 moincash_public_token、且 moincash_ui_mode 为
// embedded 或 headless 时返回非空结构体；hosted 模式与其它渠道均返回零值，保持 100% 向后兼容。
func ExtractEmbeddedCheckoutInfo(providerType, payURL string, payload jsonmap.JSON) EmbeddedCheckoutInfo {
	if !strings.EqualFold(strings.TrimSpace(providerType), constants.PaymentProviderMoinCash) {
		return EmbeddedCheckoutInfo{}
	}
	if len(payload) == 0 {
		return EmbeddedCheckoutInfo{}
	}

	uiMode := strings.ToLower(strings.TrimSpace(readPayloadString(payload, "moincash_ui_mode")))
	if uiMode != "embedded" && uiMode != "headless" {
		return EmbeddedCheckoutInfo{}
	}

	publicToken := strings.TrimSpace(readPayloadString(payload, "moincash_public_token"))
	if !isValidPublicCheckoutToken(publicToken) {
		return EmbeddedCheckoutInfo{}
	}

	return EmbeddedCheckoutInfo{
		ClientSecret:   publicToken,
		CheckoutUIMode: uiMode,
		EmbedOrigin:    deriveSafeEmbedOrigin(payURL),
	}
}

// ExtractSelectedPaymentMethod 从 ProviderPayload 读取建单时锁定的具体支付方式码（空则省略）。
func ExtractSelectedPaymentMethod(payload jsonmap.JSON) string {
	if len(payload) == 0 {
		return ""
	}
	normalized, ok := paymentcontract.NormalizePaymentMethod(readPayloadString(payload, paymentcontract.GatewayPayloadSelectedMethod))
	if !ok {
		return ""
	}
	return normalized
}

func isValidPublicCheckoutToken(token string) bool {
	if len(token) < 8 || len(token) > 128 {
		return false
	}
	for i := 0; i < len(token); i++ {
		ch := token[i]
		if (ch >= 'a' && ch <= 'z') ||
			(ch >= 'A' && ch <= 'Z') ||
			(ch >= '0' && ch <= '9') ||
			ch == '_' || ch == '-' {
			continue
		}
		return false
	}
	return true
}

func deriveSafeEmbedOrigin(rawPayURL string) string {
	trimmed := strings.TrimSpace(rawPayURL)
	if trimmed == "" {
		return defaultMoinCashEmbedOrigin
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return defaultMoinCashEmbedOrigin
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	switch scheme {
	case "https":
		return scheme + "://" + parsed.Host
	case "http":
		host := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
		if host == "localhost" || host == "127.0.0.1" || host == "::1" {
			return scheme + "://" + parsed.Host
		}
		return defaultMoinCashEmbedOrigin
	default:
		return defaultMoinCashEmbedOrigin
	}
}

package contract

import (
	"context"
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
)

// GatewayPayloadFiatCurrencySent 标记创建支付时实际提交给网关的法币币种。
// 回调兼容逻辑用它区分具备新版事实快照的支付与升级前创建的在途支付。
const GatewayPayloadFiatCurrencySent = "_dujiao_next_fiat_currency_sent"

// GatewayPayloadPaymentEnvironment 标记创建在线支付时冻结的渠道运行环境（live / sandbox）。
// 缺失该字段的历史记录一律视为 unknown，不可凭后续渠道配置反推升级。
const GatewayPayloadPaymentEnvironment = "_needtoken_payment_environment"

// GatewayCreateInput 是统一支付网关创建输入。
type GatewayCreateInput struct {
	PaymentID      uint
	OrderID        uint
	OrderNo        string
	Subject        string
	Amount         money.Amount
	Currency       string
	Email          string
	NotifyURL      string
	ReturnURL      string
	ReturnURLQuery map[string]string
	ClientIP       string
	Locale         string
	ChannelType    string
	Extra          jsonmap.JSON
}

// GatewayCreateResult 是统一支付网关创建结果。
type GatewayCreateResult struct {
	ProviderRef        string
	RedirectURL        string
	QRCodeURL          string
	Payload            jsonmap.JSON
	DisplayChannelType string
	AmountSent         string
	CurrencySent       string
}

// GatewayQueryResult 是主动查询网关支付状态的结果。
type GatewayQueryResult struct {
	ProviderRef string
	Status      string
	Amount      money.Amount
	Currency    string
	PaidAt      *time.Time
	Payload     jsonmap.JSON
}

// GatewayCallbackResult 是同步回调或异步 Webhook 的标准结果。
type GatewayCallbackResult struct {
	OrderNo     string
	ProviderRef string
	Status      string
	Amount      money.Amount
	Currency    string
	PaidAt      *time.Time
	Payload     jsonmap.JSON
}

// GatewaySecurityTestResult 是支付网关安全能力的只读诊断结果。
// 结果只包含可公开的校验事实，不包含请求体、私钥或 API 密钥。
type GatewaySecurityTestResult struct {
	VerificationMode         string `json:"verification_mode"`
	ResponseSerial           string `json:"response_serial"`
	RequestSignatureAccepted bool   `json:"request_signature_accepted"`
	ResponseSignatureValid   bool   `json:"response_signature_valid"`
	EchoMessageMatched       bool   `json:"echo_message_matched"`
}

// GatewayProvider 是所有支付网关适配器必须实现的最小能力。
type GatewayProvider interface {
	Type() string
	ValidateConfig(cfg jsonmap.JSON, channelType string) error
	CreatePayment(ctx context.Context, cfg jsonmap.JSON, input GatewayCreateInput) (*GatewayCreateResult, error)
}

type GatewayCapturer interface {
	GatewayProvider
	QueryPayment(ctx context.Context, cfg jsonmap.JSON, providerRef string) (*GatewayQueryResult, error)
}

type GatewayWebhooker interface {
	GatewayProvider
	ParseWebhook(ctx context.Context, cfg jsonmap.JSON, headers map[string]string, body []byte, now time.Time) (*GatewayCallbackResult, error)
}

// GatewaySecurityTester 是支持非交易安全诊断的网关可选能力。
type GatewaySecurityTester interface {
	GatewayProvider
	TestSecurity(ctx context.Context, cfg jsonmap.JSON) (*GatewaySecurityTestResult, error)
}

// GatewayCancelInput 是主动取消网关未支付会话的输入。
type GatewayCancelInput struct {
	PaymentID      uint
	OrderID        uint
	OrderNo        string
	ProviderRef    string
	ChannelType    string
	Reason         string
	IdempotencyKey string
}

// GatewayCanceler 是支持商户侧 S2S 取消未支付会话的网关可选能力。
// 当上游会话已取消、已过期或已终态关闭时，实现方应幂等返回 nil；
// 若上游明确返回已支付或已检测到资金入账冲突，必须返回 ErrGatewayCancelAlreadyPaid，绝不静默吞掉。
type GatewayCanceler interface {
	GatewayProvider
	CancelPayment(ctx context.Context, cfg jsonmap.JSON, input GatewayCancelInput) error
}

// GatewayRefundInput 是原路退款输入（供二期退款扩展实现）。
type GatewayRefundInput struct {
	PaymentID      uint
	OrderNo        string
	ProviderRef    string
	AttemptOrderID string
	Amount         money.Amount
	Currency       string
	Reason         string
	IdempotencyKey string
	Extra          jsonmap.JSON
}

// GatewayRefundResult 是原路退款结果。
type GatewayRefundResult struct {
	RefundRef string
	Status    string
	Amount    money.Amount
	Currency  string
	Payload   jsonmap.JSON
}

// GatewayRefunder 是支持原路退款的网关可选能力（二期扩展预留）。
type GatewayRefunder interface {
	GatewayProvider
	RefundPayment(ctx context.Context, cfg jsonmap.JSON, input GatewayRefundInput) (*GatewayRefundResult, error)
}

type GatewayCallbackVerifier interface {
	GatewayProvider
	VerifyCallback(cfg jsonmap.JSON, form map[string][]string, body []byte) (*GatewayCallbackResult, error)
}

// GatewayRegistry 是应用层使用的只读网关注册表端口。
type GatewayRegistry interface {
	Lookup(providerType, channelType string) (GatewayProvider, bool)
}

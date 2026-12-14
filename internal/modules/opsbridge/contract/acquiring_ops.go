package contract

import (
	"context"
	"time"
)

// AcquiringPaymentsFilter 定义 OPS 收款支付单列表筛选条件。
type AcquiringPaymentsFilter struct {
	ProviderType       string
	Status             string
	OrderNo            string
	ProviderRef        string
	PaymentEnvironment string
	Page               int
	PageSize           int
}

// AcquiringPayment 表示暴露给 OPS 的单笔收款支付记录（严格脱敏）。
type AcquiringPayment struct {
	ID                 uint              `json:"id"`
	OrderNo            string            `json:"order_no"`
	GatewayOrderNo     string            `json:"gateway_order_no"`
	ProviderType       string            `json:"provider_type"`
	ChannelID          uint              `json:"channel_id"`
	ChannelName        string            `json:"channel_name"`
	ProviderRef        string            `json:"provider_ref"`
	Amount             string            `json:"amount"`
	Currency           string            `json:"currency"`
	Status             string            `json:"status"`
	PaymentEnvironment string            `json:"payment_environment"`
	CallbackAt         *time.Time        `json:"callback_at,omitempty"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
	LatestVerifyStatus string            `json:"latest_verify_status,omitempty"`
	Summary            map[string]string `json:"summary,omitempty"`
}

// AcquiringPaymentsResult 表示 OPS 收款支付单分页结果。
type AcquiringPaymentsResult struct {
	Source      string             `json:"source"`
	CollectedAt time.Time          `json:"collected_at"`
	Freshness   string             `json:"freshness"`
	Items       []AcquiringPayment `json:"items"`
	Total       int64              `json:"total"`
	Page        int                `json:"page"`
	PageSize    int                `json:"page_size"`
}

// AcquiringWebhookLogsFilter 定义 OPS 收款回调日志筛选条件。
type AcquiringWebhookLogsFilter struct {
	ProviderType string
	ChannelID    uint
	OrderNo      string
	EventID      string
	VerifyStatus string
	Page         int
	PageSize     int
}

// AcquiringWebhookLog 表示单条收款 Webhook 回调日志（已脱敏头 + 截断原始体）。
type AcquiringWebhookLog struct {
	ID                 uint           `json:"id"`
	ProviderType       string         `json:"provider_type"`
	ChannelID          uint           `json:"channel_id"`
	PaymentID          uint           `json:"payment_id"`
	OrderNo            string         `json:"order_no"`
	EventID            string         `json:"event_id"`
	EventType          string         `json:"event_type"`
	PaymentEnvironment string         `json:"payment_environment"`
	VerifyStatus       string         `json:"verify_status"`
	ErrorMessage       string         `json:"error_message,omitempty"`
	HTTPStatus         int            `json:"http_status"`
	ClientIP           string         `json:"client_ip,omitempty"`
	HeadersJSON        map[string]any `json:"headers_json,omitempty"`
	RawBody            string         `json:"raw_body"`
	ReceivedAt         time.Time      `json:"received_at"`
}

// AcquiringWebhookLogsResult 表示 OPS 收款回调日志分页结果。
type AcquiringWebhookLogsResult struct {
	Source      string                `json:"source"`
	CollectedAt time.Time             `json:"collected_at"`
	Freshness   string                `json:"freshness"`
	Items       []AcquiringWebhookLog `json:"items"`
	Total       int64                 `json:"total"`
	Page        int                   `json:"page"`
	PageSize    int                   `json:"page_size"`
}

// AcquiringOpsStore 定义 opsbridge 查询收款流水、主动刷新查单与回调日志的窄端口。
type AcquiringOpsStore interface {
	ListAcquiringPayments(filter AcquiringPaymentsFilter) (*AcquiringPaymentsResult, error)
	RefreshAcquiringPayment(ctx context.Context, id uint) (*AcquiringPayment, error)
	ListAcquiringWebhookLogs(filter AcquiringWebhookLogsFilter) (*AcquiringWebhookLogsResult, error)
}

// AcquiringOpsHandler 供 opsbridge HTTP Handler 调用的收款流水与回调日志接口。
type AcquiringOpsHandler interface {
	ListAcquiringPayments(filter AcquiringPaymentsFilter) (*AcquiringPaymentsResult, error)
	RefreshAcquiringPayment(ctx context.Context, id uint) (*AcquiringPayment, error)
	ListAcquiringWebhookLogs(filter AcquiringWebhookLogsFilter) (*AcquiringWebhookLogsResult, error)
}

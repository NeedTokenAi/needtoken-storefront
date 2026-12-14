package contract

import "time"

// ListFilter 定义管理端支付记录查询条件。
type ListFilter struct {
	Page               int
	PageSize           int
	UserID             uint
	OrderID            uint
	OrderNo            string
	ProviderRef        string
	PaymentEnvironment string
	ChannelID          uint
	ProviderType       string
	ChannelType        string
	Status             string
	CreatedFrom        *time.Time
	CreatedTo          *time.Time
	SkipCount          bool
	Lightweight        bool
}

// WebhookLogListFilter 定义支付 Webhook 原始回调日志查询条件。
type WebhookLogListFilter struct {
	Page         int
	PageSize     int
	ProviderType string
	ChannelID    uint
	OrderNo      string
	EventID      string
	VerifyStatus string
}

// ChannelListFilter 定义支付渠道查询条件。
type ChannelListFilter struct {
	Page         int
	PageSize     int
	ProviderType string
	ChannelType  string
	ActiveOnly   bool
}

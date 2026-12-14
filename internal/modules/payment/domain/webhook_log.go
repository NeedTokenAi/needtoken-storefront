package domain

import (
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	WebhookVerifyStatusVerified         = "verified"
	WebhookVerifyStatusSignatureInvalid = "signature_invalid"
	WebhookVerifyStatusEnvMismatch      = "env_mismatch"
	WebhookVerifyStatusAmountMismatch   = "amount_mismatch"
	WebhookVerifyStatusIgnored          = "ignored"
	WebhookVerifyStatusError            = "error"
)

// PaymentWebhookLog 持久化记录支付网关 Webhook 原始回调与验签结果（供排障、审计与对账）。
type PaymentWebhookLog struct {
	ID                 uint         `gorm:"primarykey" json:"id"`
	ProviderType       string       `gorm:"type:varchar(32);index;not null" json:"provider_type"`
	ChannelID          uint         `gorm:"index;not null;default:0" json:"channel_id"`
	PaymentID          uint         `gorm:"index;not null;default:0" json:"payment_id"`
	OrderNo            string       `gorm:"type:varchar(64);index;not null;default:''" json:"order_no"`
	EventID            string       `gorm:"type:varchar(128);index;not null;default:''" json:"event_id"`
	EventType          string       `gorm:"type:varchar(64);not null;default:''" json:"event_type"`
	PaymentEnvironment string       `gorm:"type:varchar(16);not null;default:''" json:"payment_environment"`
	VerifyStatus       string       `gorm:"type:varchar(32);index;not null" json:"verify_status"`
	ErrorMessage       string       `gorm:"type:varchar(512);not null;default:''" json:"error_message"`
	HTTPStatus         int          `gorm:"not null;default:0" json:"http_status"`
	ClientIP           string       `gorm:"type:varchar(64);not null;default:''" json:"client_ip"`
	HeadersJSON        jsonmap.JSON `gorm:"type:json" json:"headers_json"`
	RawBody            string       `gorm:"type:text" json:"raw_body"`
	ReceivedAt         time.Time    `gorm:"index;not null" json:"received_at"`
}

// TableName 指定表名。
func (PaymentWebhookLog) TableName() string {
	return "payment_webhook_logs"
}

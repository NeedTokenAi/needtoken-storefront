package domain

import (
	"time"

	"github.com/dujiao-next/internal/shared/money"
)

// RedemptionBatch 业务核销卡密（CDK）发行批次表。
// 每个批次精准绑定店面商品与 SKU，并冻结签发时的运行环境（live/sandbox）与售价快照。
type RedemptionBatch struct {
	ID                 uint         `gorm:"primarykey" json:"id"`
	BatchNo            string       `gorm:"type:varchar(48);uniqueIndex;not null" json:"batch_no"`
	Name               string       `gorm:"type:varchar(120);not null" json:"name"`
	Note               string       `gorm:"type:varchar(255);not null;default:''" json:"note"`
	ProductID          uint         `gorm:"index;not null" json:"product_id"`
	SKUID              uint         `gorm:"column:sku_id;index;not null" json:"sku_id"`
	Quantity           int          `gorm:"not null;default:0" json:"quantity"`
	FaceValueSnapshot  money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"face_value_snapshot"`
	Currency           string       `gorm:"type:varchar(16);not null;default:'CNY'" json:"currency"`
	PaymentEnvironment string       `gorm:"type:varchar(16);not null" json:"payment_environment"`
	ChannelTag         string       `gorm:"type:varchar(64);index;not null;default:''" json:"channel_tag"`
	ExpiresAt          *time.Time   `gorm:"index" json:"expires_at"`
	CreatedBy          string       `gorm:"type:varchar(64);not null;default:''" json:"created_by"`
	CreatedAt          time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt          time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt          *time.Time   `gorm:"index" json:"-"`
}

// TableName 指定批次表名。
func (RedemptionBatch) TableName() string {
	return "redemption_batches"
}

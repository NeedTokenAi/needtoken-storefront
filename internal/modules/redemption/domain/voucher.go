package domain

import (
	"strings"
	"time"
)

const (
	// VoucherStatusUnused 未使用（仍可核销，受 expires_at 约束）
	VoucherStatusUnused = "unused"
	// VoucherStatusLocked 核销中锁定态（用于需外部预留的稀缺商品两阶段提交）
	VoucherStatusLocked = "locked"
	// VoucherStatusRedeemed 已核销终态
	VoucherStatusRedeemed = "redeemed"
	// VoucherStatusVoided 已作废终态
	VoucherStatusVoided = "voided"
	// VoucherStatusExpired 展示/筛选用的过期派生状态（持久化仍为 unused）
	VoucherStatusExpired = "expired"

	// PaymentEnvironmentLive 生产真卡环境
	PaymentEnvironmentLive = "live"
	// PaymentEnvironmentSandbox 沙箱测试卡环境
	PaymentEnvironmentSandbox = "sandbox"
)

// RedemptionVoucher 业务核销卡密明细表。
// 遵循零明文存库原则：仅持久化 SHA-256 code_hash 与脱敏 code_masked，绝不落库明文或可逆密文。
type RedemptionVoucher struct {
	ID                   uint       `gorm:"primarykey" json:"id"`
	BatchID              uint       `gorm:"index;not null" json:"batch_id"`
	BatchNo              string     `gorm:"type:varchar(48);index;not null" json:"batch_no"`
	CodeHash             string     `gorm:"type:char(64);uniqueIndex;not null" json:"-"`
	CodeMasked           string     `gorm:"type:varchar(32);not null" json:"code_masked"`
	ProductID            uint       `gorm:"index;not null" json:"product_id"`
	SKUID                uint       `gorm:"column:sku_id;index;not null" json:"sku_id"`
	PaymentEnvironment   string     `gorm:"type:varchar(16);index;not null" json:"payment_environment"`
	ChannelTag           string     `gorm:"type:varchar(64);index;not null;default:''" json:"channel_tag"`
	Status               string     `gorm:"type:varchar(24);index;not null;default:'unused'" json:"status"`
	RedeemIdempotencyKey *string    `gorm:"type:varchar(64);uniqueIndex" json:"-"`
	LockedAt             *time.Time `gorm:"index" json:"locked_at,omitempty"`
	LockToken            string     `gorm:"type:varchar(64);not null;default:''" json:"-"`
	RedeemedAt           *time.Time `gorm:"index" json:"redeemed_at,omitempty"`
	RedeemedUserID       *uint      `gorm:"index" json:"redeemed_user_id,omitempty"`
	RedeemedGuestEmail   string     `gorm:"type:varchar(180);not null;default:''" json:"redeemed_guest_email,omitempty"`
	OrderID              *uint      `gorm:"uniqueIndex" json:"order_id,omitempty"`
	OrderNo              string     `gorm:"type:varchar(64);index;not null;default:''" json:"order_no,omitempty"`
	ExpiresAt            *time.Time `gorm:"index" json:"expires_at,omitempty"`
	VoidedAt             *time.Time `gorm:"index" json:"voided_at,omitempty"`
	VoidReason           string     `gorm:"type:varchar(200);not null;default:''" json:"void_reason,omitempty"`
	CreatedAt            time.Time  `gorm:"index" json:"created_at"`
	UpdatedAt            time.Time  `gorm:"index" json:"updated_at"`
	DeletedAt            *time.Time `gorm:"index" json:"-"`
}

// TableName 指定核销卡密表名。
func (RedemptionVoucher) TableName() string {
	return "redemption_vouchers"
}

// IsExpired 判断未使用卡密在给定时刻是否已过期。
func (v *RedemptionVoucher) IsExpired(now time.Time) bool {
	if v == nil || v.ExpiresAt == nil {
		return false
	}
	return !v.ExpiresAt.After(now)
}

// EffectiveStatus 计算对外展示与查询语义下的有效状态（未使用且过期视为 expired）。
func (v *RedemptionVoucher) EffectiveStatus(now time.Time) string {
	if v == nil {
		return ""
	}
	if v.Status == VoucherStatusUnused && v.IsExpired(now) {
		return VoucherStatusExpired
	}
	return v.Status
}

// NormalizePaymentEnvironment 校验并标准化运行环境（仅接受 live 或 sandbox）。
func NormalizePaymentEnvironment(raw string) (string, bool) {
	env := strings.ToLower(strings.TrimSpace(raw))
	if env == PaymentEnvironmentLive || env == PaymentEnvironmentSandbox {
		return env, true
	}
	return "", false
}

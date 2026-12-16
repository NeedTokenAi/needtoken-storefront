package domain

import (
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
)

// Payment 支付记录
type Payment struct {
	ID                    uint         `gorm:"primarykey" json:"id"`                                             // 主键
	OrderID               uint         `gorm:"index;not null" json:"order_id"`                                   // 订单ID
	ChannelID             uint         `gorm:"index;not null" json:"channel_id"`                                 // 支付渠道ID
	ProviderType          string       `gorm:"not null" json:"provider_type"`                                    // 提供方类型（official/epay）
	ChannelType           string       `gorm:"not null" json:"channel_type"`                                     // 渠道类型（wechat/alipay/qqpay/paypal）
	InteractionMode       string       `gorm:"not null" json:"interaction_mode"`                                 // 交互方式（qr/redirect）
	Amount                money.Amount `gorm:"type:decimal(20,2);not null" json:"amount"`                        // 用户实际支付金额（由 FeePolicy 快照确定）
	FeeRate               money.Amount `gorm:"type:decimal(6,2);not null;default:0" json:"fee_rate"`             // 手续费比例（百分比）
	FixedFee              money.Amount `gorm:"type:decimal(6,2);not null;default:0" json:"fixed_fee"`            // 固定手续费
	FeeAmount             money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"fee_amount"`          // 手续费金额
	FeePolicy             string       `gorm:"type:varchar(32);index;not null;default:'none'" json:"fee_policy"` // 创建时的手续费策略快照
	Currency              string       `gorm:"not null" json:"currency"`                                         // 币种
	Status                string       `gorm:"index;not null" json:"status"`                                     // 支付状态
	ExceptionCode         string       `gorm:"type:varchar(64);index" json:"exception_code,omitempty"`           // 迟到/重复成功等需人工关注的异常
	ProviderRef           string       `gorm:"index" json:"provider_ref"`                                        // 第三方流水号
	GatewayOrderNo        string       `gorm:"index;size:64" json:"gateway_order_no"`                            // 网关侧订单号
	ProviderPayload       jsonmap.JSON `gorm:"type:json" json:"provider_payload"`                                // 第三方回调数据
	PayURL                string       `gorm:"type:text" json:"pay_url"`                                         // 跳转链接
	QRCode                string       `gorm:"type:text" json:"qr_code"`                                         // 二维码内容/地址
	CreatedAt             time.Time    `gorm:"index" json:"created_at"`                                          // 创建时间
	UpdatedAt             time.Time    `gorm:"index" json:"updated_at"`                                          // 更新时间
	PaidAt                *time.Time   `gorm:"index" json:"paid_at"`                                             // 支付时间
	ExpiredAt             *time.Time   `gorm:"index" json:"expired_at"`                                          // 过期时间
	SupersededAt          *time.Time   `gorm:"index" json:"superseded_at,omitempty"`                             // 被新支付链接替换的时间
	SupersededByPaymentID *uint        `gorm:"index" json:"superseded_by_payment_id,omitempty"`                  // 替换此记录的新支付ID
	CallbackAt            *time.Time   `gorm:"index" json:"callback_at"`                                         // 回调时间
	DeletedAt             *time.Time   `gorm:"index" json:"-"`                                                   // 软删除时间
	ChannelName           string       `gorm:"-" json:"channel_name,omitempty"`                                  // 支付渠道名称（非数据库字段，JOIN 填充）
	DisplayChannelType    string       `gorm:"-" json:"display_channel_type,omitempty"`                          // 展示用渠道类型（非数据库字段）
}

// TableName 指定表名
func (Payment) TableName() string {
	return "payments"
}

const (
	// UpstreamProcurementBlockedCode 是沙箱/未验证支付单禁止提交真实上游采购的稳定原因码。
	UpstreamProcurementBlockedCode = "sandbox_payment_upstream_blocked"
)

// FrozenPaymentEnvironment 返回创建该在线支付单时持久冻结的运行环境（live / sandbox），缺失则为 unknown。
func (p *Payment) FrozenPaymentEnvironment() string {
	if p == nil || p.ProviderPayload == nil {
		return "unknown"
	}
	raw, ok := p.ProviderPayload["_needtoken_payment_environment"]
	if !ok {
		return "unknown"
	}
	env := strings.ToLower(strings.TrimSpace(fmt.Sprint(raw)))
	if env == "live" || env == "sandbox" {
		return env
	}
	return "unknown"
}

// EvaluateUpstreamProcurementEligibility 严格 fail-closed 校验订单关联支付记录是否允许向真实上游提交采购：
// - 在线网关支付单与兑换券（redemption_voucher）支付单必须明确冻结为 "live"，否则（"sandbox"/"unknown"）一律阻断；
// - 纯钱包余额 / 0 元全额优惠券支付单（有效成功支付单均为 provider_type="wallet"）放行；
// - 没有任何有效成功支付单时一律阻断。
func EvaluateUpstreamProcurementEligibility(payments []Payment) (bool, string) {
	hasWallet := false
	hasNonWallet := false
	validCount := 0
	for i := range payments {
		p := &payments[i]
		if strings.ToLower(strings.TrimSpace(p.Status)) != "success" ||
			p.SupersededAt != nil ||
			strings.TrimSpace(p.ExceptionCode) != "" {
			continue
		}
		validCount++
		provider := strings.ToLower(strings.TrimSpace(p.ProviderType))
		if provider == "wallet" {
			hasWallet = true
			continue
		}
		hasNonWallet = true
		env := p.FrozenPaymentEnvironment()
		if env != "live" {
			return false, fmt.Sprintf("%s: provider=%s payment_environment=%s payment_id=%d",
				UpstreamProcurementBlockedCode, provider, env, p.ID)
		}
	}
	if validCount == 0 {
		return false, UpstreamProcurementBlockedCode + ": missing_verified_payment"
	}
	if hasNonWallet || hasWallet {
		return true, ""
	}
	return false, UpstreamProcurementBlockedCode + ": missing_verified_payment"
}

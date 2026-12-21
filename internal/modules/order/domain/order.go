package domain

import (
	"bytes"
	"encoding/json"
	"io"
	"time"

	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	"github.com/dujiao-next/internal/shared/money"
)

// Order 订单表
type Order struct {
	InvoiceRequest          *InvoiceRequest `gorm:"type:json;serializer:json" json:"-"`                                               // 仅通过已授权订单详情展示
	ID                      uint            `gorm:"primarykey" json:"id"`                                                             // 主键
	OrderNo                 string          `gorm:"uniqueIndex;not null" json:"order_no"`                                             // 订单编号
	ParentID                *uint           `gorm:"index;index:idx_orders_risk_pending,priority:4" json:"parent_id,omitempty"`        // 父订单ID
	UserID                  uint            `gorm:"index;not null;index:idx_orders_risk_pending,priority:2" json:"user_id,omitempty"` // 用户ID（游客订单为 0）
	GuestEmail              string          `gorm:"index" json:"guest_email,omitempty"`                                               // 游客邮箱
	GuestPassword           string          `gorm:"type:varchar(200)" json:"-"`                                                       // 游客订单密码
	GuestLocale             string          `gorm:"type:varchar(20)" json:"guest_locale,omitempty"`                                   // 游客语言
	Status                  string          `gorm:"index;not null;index:idx_orders_risk_pending,priority:3" json:"status"`            // 订单状态
	Currency                string          `gorm:"not null" json:"currency"`                                                         // 币种
	OriginalAmount          money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"original_amount"`                     // 原始金额
	DiscountAmount          money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"discount_amount"`                     // 优惠金额
	MemberDiscountAmount    money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"member_discount_amount"`              // 会员优惠金额
	PromotionDiscountAmount money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"promotion_discount_amount"`           // 活动价优惠金额
	WholesaleDiscountAmount money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"wholesale_discount_amount"`           // 批发价优惠金额
	RegionDiscountAmount    money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"region_discount_amount"`              // 地区优惠金额
	TotalAmount             money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"total_amount"`                        // 实付金额
	WalletPaidAmount        money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"wallet_paid_amount"`                  // 钱包支付金额
	OnlinePaidAmount        money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"online_paid_amount"`                  // 在线支付金额
	RefundedAmount          money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"refunded_amount"`                     // 已退款金额（退回钱包）
	MemberLevelID           *uint           `gorm:"index" json:"member_level_id,omitempty"`                                           // 下单时等级快照
	CouponID                *uint           `gorm:"index" json:"coupon_id,omitempty"`                                                 // 优惠券ID
	PromotionID             *uint           `gorm:"index" json:"promotion_id,omitempty"`                                              // 活动价ID（单品订单）
	AffiliateProfileID      *uint           `gorm:"index" json:"affiliate_profile_id,omitempty"`                                      // 推广返利关联用户ID快照
	AffiliateCode           string          `gorm:"type:varchar(32);index" json:"affiliate_code,omitempty"`                           // 推广返利联盟ID快照
	ResellerID              *uint           `gorm:"index" json:"reseller_id,omitempty"`                                               // 分销商ID，主站订单为 NULL
	ResellerDomain          string          `gorm:"type:varchar(255);index" json:"reseller_domain,omitempty"`                         // 下单分销域名快照
	ResellerProfitAmount    money.Amount    `gorm:"type:decimal(20,2);not null;default:0" json:"reseller_profit_amount"`              // 分销差价快照
	ClientIP                string          `gorm:"type:varchar(64)" json:"client_ip,omitempty"`                                      // 下单客户端IP
	UserAgent               string          `gorm:"type:varchar(512);not null;default:''" json:"user_agent,omitempty"`                // 下单客户端 User-Agent
	ClientFingerprint       string          `gorm:"type:varchar(128);index;not null;default:''" json:"client_fingerprint,omitempty"`  // 下单浏览器/设备指纹
	RiskIP                  string          `gorm:"type:varchar(80);index;index:idx_orders_risk_pending,priority:1" json:"-"`         // 规范化风控IP（IPv6按/64）
	ExpiresAt               *time.Time      `gorm:"index" json:"expires_at"`                                                          // 过期时间
	PaidAt                  *time.Time      `gorm:"index" json:"paid_at"`                                                             // 支付时间
	CanceledAt              *time.Time      `gorm:"index" json:"canceled_at"`                                                         // 取消时间
	CreatedAt               time.Time       `gorm:"index" json:"created_at"`                                                          // 创建时间
	UpdatedAt               time.Time       `gorm:"index" json:"updated_at"`                                                          // 更新时间
	DeletedAt               *time.Time      `gorm:"index;index:idx_orders_risk_pending,priority:5" json:"-"`                          // 软删除时间

	Items []OrderItem `gorm:"foreignKey:OrderID" json:"items,omitempty"` // 订单项
	// 关联
	Fulfillment *fulfillmentdomain.Fulfillment `gorm:"foreignKey:OrderID" json:"fulfillment,omitempty"` // 交付记录
	Children    []Order                        `gorm:"foreignKey:ParentID" json:"children,omitempty"`   // 子订单
}

// TableName 指定表名
func (Order) TableName() string {
	return "orders"
}

// StripCostPrice 清除订单项中的成本价信息，避免前台用户看到成本价。
func (o *Order) StripCostPrice() {
	for i := range o.Items {
		o.Items[i].CostPrice = money.Amount{}
	}
	for i := range o.Children {
		o.Children[i].StripCostPrice()
	}
}

// MaskUpstreamFulfillmentType 将订单及子订单中的 upstream 交付类型替换为 manual，
// 避免前台用户感知到上游对接的存在。
func (o *Order) MaskUpstreamFulfillmentType() {
	const upstream = "upstream"
	const manual = "manual"
	for i := range o.Items {
		if o.Items[i].FulfillmentType == upstream {
			o.Items[i].FulfillmentType = manual
		}
	}
	if o.Fulfillment != nil && o.Fulfillment.Type == upstream {
		o.Fulfillment.Type = manual
	}
	for i := range o.Children {
		o.Children[i].MaskUpstreamFulfillmentType()
	}
}

// TruncateFulfillmentPayload 截断订单及子订单中超长的交付内容，防止前端渲染崩溃。
func (o *Order) TruncateFulfillmentPayload() {
	if o.Fulfillment != nil {
		o.Fulfillment.TruncatePayload(fulfillmentdomain.PayloadMaxPreviewLines)
	}
	for i := range o.Children {
		o.Children[i].TruncateFulfillmentPayload()
	}
}

// InvoiceRequest records the buyer's order-scoped request, not an issued invoice.
type InvoiceRequest struct {
	Type           string `json:"type"`
	TitleType      string `json:"title_type"`
	Title          string `json:"title"`
	TaxID          string `json:"tax_id,omitempty"`
	CompanyAddress string `json:"company_address,omitempty"`
	CompanyPhone   string `json:"company_phone,omitempty"`
	BankName       string `json:"bank_name,omitempty"`
	BankAccount    string `json:"bank_account,omitempty"`
	Email          string `json:"email"`
}

// UnmarshalJSON rejects unknown invoice fields rather than silently losing them.
func (r *InvoiceRequest) UnmarshalJSON(raw []byte) error {
	type payload InvoiceRequest
	var decoded payload
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err != nil {
			return err
		}
		return io.ErrUnexpectedEOF
	}
	*r = InvoiceRequest(decoded)
	return nil
}

// SubscriptionAuthorization stores an order-scoped ownership proof and buyer
// consent. It never stores the platform credential or the bearer session token.
type SubscriptionAuthorization struct {
	ID                 string     `gorm:"primarykey;size:128" json:"-"`
	OrderID            uint       `gorm:"index;not null" json:"-"`
	OrderNo            string     `gorm:"size:64;not null" json:"-"`
	TenantRef          string     `gorm:"size:128;not null" json:"-"`
	BuyerRef           string     `gorm:"size:128;not null" json:"-"`
	ConnectionID       uint       `gorm:"not null" json:"-"`
	UpstreamOrderID    uint       `gorm:"not null" json:"-"`
	SnapshotHash       string     `gorm:"size:64;not null" json:"-"`
	GlueSnapshotHash   string     `gorm:"size:64;not null" json:"-"`
	ContextHash        string     `gorm:"size:64;not null" json:"-"`
	Platform           string     `gorm:"size:32;not null" json:"-"`
	Route              string     `gorm:"size:32;not null" json:"-"`
	Plan               string     `gorm:"size:64;not null" json:"-"`
	Period             string     `gorm:"size:32;not null" json:"-"`
	PaymentEnvironment string     `gorm:"size:16;not null" json:"-"`
	CodeHash           string     `gorm:"size:64" json:"-"`
	Attempts           int        `gorm:"not null;default:0" json:"-"`
	CodeExpiresAt      time.Time  `json:"-"`
	VerifiedAt         *time.Time `json:"-"`
	ConsentPurchase    bool       `gorm:"not null;default:false" json:"-"`
	ConsentCancel      bool       `gorm:"not null;default:false" json:"-"`
	SessionTokenHash   string     `gorm:"size:64" json:"-"`
	Status             string     `gorm:"size:32;not null;index" json:"-"`
	CreatedAt          time.Time  `gorm:"index" json:"-"`
	ExpiresAt          time.Time  `gorm:"index" json:"-"`
}

func (SubscriptionAuthorization) TableName() string { return "order_subscription_authorizations" }

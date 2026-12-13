package contract

import (
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
)

const (
	// MaxGenerateQuantity 单次制卡上限。
	MaxGenerateQuantity = 500
	// MaxLookupCodes 单次自助批量查卡上限。
	MaxLookupCodes = 10

	// OrderKindRecharge 订阅/额度代充（走上游履约与买家凭据授权）
	OrderKindRecharge = "recharge"
	// OrderKindAsset 成品账号/资产库交付
	OrderKindAsset = "asset"
	// OrderKindAPIPlan API 网关套餐/会员额度
	OrderKindAPIPlan = "api_plan"
	// OrderKindCardSecret 站内自动发卡
	OrderKindCardSecret = "card_secret"
	// OrderKindManual 人工交付
	OrderKindManual = "manual"
)

// PreviewProductSummary C 端预检返回的脱敏商品摘要。
type PreviewProductSummary struct {
	ID              uint         `json:"id"`
	Slug            string       `json:"slug"`
	Title           jsonmap.JSON `json:"title"`
	CategorySlug    string       `json:"category_slug"`
	Icon            string       `json:"icon,omitempty"`
	FulfillmentKind string       `json:"fulfillment_kind"`
}

// PreviewSKUSummary C 端预检返回的脱敏 SKU 摘要。
type PreviewSKUSummary struct {
	ID          uint         `json:"id"`
	SKUCode     string       `json:"sku_code"`
	Title       jsonmap.JSON `json:"title"`
	PriceAmount string       `json:"price_amount"`
	Currency    string       `json:"currency"`
}

// PreviewResult 公开核销预检响应。
type PreviewResult struct {
	Status                string                 `json:"status"`
	CodeMasked            string                 `json:"code_masked"`
	Product               *PreviewProductSummary `json:"product,omitempty"`
	SKU                   *PreviewSKUSummary     `json:"sku,omitempty"`
	RequiresLogin         bool                   `json:"requires_login"`
	RequiresAuthorization bool                   `json:"requires_authorization"`
	AuthorizationPlatform string                 `json:"authorization_platform,omitempty"`
	ExpiresAt             *time.Time             `json:"expires_at,omitempty"`
	DeliverySummary       string                 `json:"delivery_summary"`
	OrderNoMasked         string                 `json:"order_no_masked,omitempty"`
	CanResumeOrder        bool                   `json:"can_resume_order"`
	ResumePath            string                 `json:"resume_path,omitempty"`
}

// RedeemInput 核销请求输入。
type RedeemInput struct {
	Code              string
	UserID            uint
	Email             string
	GuestPassword     string
	Locale            string
	IdempotencyKey    string
	ClientIP          string
	UserAgent         string
	ClientFingerprint string
	ResellerID        *uint
	ResellerDomain    string
}

// RedeemResult 核销成功响应。
type RedeemResult struct {
	OrderNo               string `json:"order_no"`
	GuestEmail            string `json:"guest_email,omitempty"`
	GuestPassword         string `json:"guest_password,omitempty"`
	OrderKind             string `json:"order_kind"`
	RequiresAuthorization bool   `json:"requires_authorization"`
	AuthorizationPlatform string `json:"authorization_platform,omitempty"`
	NextPath              string `json:"next_path"`
	Idempotent            bool   `json:"idempotent"`
}

// LookupItem 批量自助查卡单条脱敏结果。
type LookupItem struct {
	CodeMasked    string       `json:"code_masked"`
	Status        string       `json:"status"`
	ProductTitle  jsonmap.JSON `json:"product_title,omitempty"`
	SKUTitle      jsonmap.JSON `json:"sku_title,omitempty"`
	OrderNoMasked string       `json:"order_no_masked,omitempty"`
	ExpiresAt     *time.Time   `json:"expires_at,omitempty"`
	RedeemedAt    *time.Time   `json:"redeemed_at,omitempty"`
}

// LookupSummary 批量查卡汇总统计。
type LookupSummary struct {
	Total    int `json:"total"`
	Unused   int `json:"unused"`
	Redeemed int `json:"redeemed"`
	Voided   int `json:"voided"`
	Expired  int `json:"expired"`
	Invalid  int `json:"invalid"`
	GiftCard int `json:"gift_card"`
}

// LookupResult 批量自助查卡响应。
type LookupResult struct {
	Items   []LookupItem  `json:"items"`
	Summary LookupSummary `json:"summary"`
}

// GenerateInput OPS 批量制卡输入。
type GenerateInput struct {
	ProductID          uint       `json:"product_id"`
	SKUID              uint       `json:"sku_id"`
	Quantity           int        `json:"quantity"`
	PaymentEnvironment string     `json:"payment_environment"`
	Name               string     `json:"name"`
	ChannelTag         string     `json:"channel_tag"`
	Note               string     `json:"note"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	CreatedBy          string     `json:"created_by"`
}

// GeneratedVoucherDetail 制卡返回的脱敏卡密条目。
type GeneratedVoucherDetail struct {
	ID                 uint       `json:"id"`
	BatchID            uint       `json:"batch_id"`
	BatchNo            string     `json:"batch_no"`
	CodeMasked         string     `json:"code_masked"`
	Status             string     `json:"status"`
	PaymentEnvironment string     `json:"payment_environment"`
	ChannelTag         string     `json:"channel_tag,omitempty"`
	ExpiresAt          *time.Time `json:"expires_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

// GenerateResult OPS 制卡响应：codes 为唯一一次下发的明文列表，绝不落库。
type GenerateResult struct {
	Batch    BatchSummary             `json:"batch"`
	Codes    []string                 `json:"codes"`
	Vouchers []GeneratedVoucherDetail `json:"vouchers"`
}

// VoucherStats 卡密状态汇总统计。
type VoucherStats struct {
	TotalCount    int64 `json:"total_count"`
	UnusedCount   int64 `json:"unused_count"`
	LockedCount   int64 `json:"locked_count"`
	RedeemedCount int64 `json:"redeemed_count"`
	VoidedCount   int64 `json:"voided_count"`
	ExpiredCount  int64 `json:"expired_count"`
}

// Pagination 通用分页元数据。
type Pagination struct {
	Page      int   `json:"page"`
	PageSize  int   `json:"page_size"`
	Total     int64 `json:"total"`
	TotalPage int64 `json:"total_page"`
}

// VoucherListFilter OPS 卡密台账筛选条件。
type VoucherListFilter struct {
	Page               int
	PageSize           int
	BatchNo            string
	Status             string
	ProductID          uint
	SKUID              uint
	ChannelTag         string
	PaymentEnvironment string
	Keyword            string
}

// BatchListFilter OPS 批次列表筛选条件。
type BatchListFilter struct {
	Page               int
	PageSize           int
	BatchNo            string
	ProductID          uint
	SKUID              uint
	ChannelTag         string
	PaymentEnvironment string
	Keyword            string
}

// VoucherSummary OPS 台账单条脱敏卡密视图。
type VoucherSummary struct {
	ID                 uint         `json:"id"`
	BatchID            uint         `json:"batch_id"`
	BatchNo            string       `json:"batch_no"`
	BatchName          string       `json:"batch_name,omitempty"`
	CodeMasked         string       `json:"code_masked"`
	ProductID          uint         `json:"product_id"`
	ProductSlug        string       `json:"product_slug,omitempty"`
	ProductTitle       jsonmap.JSON `json:"product_title,omitempty"`
	SKUID              uint         `json:"sku_id"`
	SKUCode            string       `json:"sku_code,omitempty"`
	SKUTitle           jsonmap.JSON `json:"sku_title,omitempty"`
	FaceValueSnapshot  string       `json:"face_value_snapshot,omitempty"`
	Currency           string       `json:"currency,omitempty"`
	PaymentEnvironment string       `json:"payment_environment"`
	ChannelTag         string       `json:"channel_tag,omitempty"`
	Status             string       `json:"status"`
	EffectiveStatus    string       `json:"effective_status"`
	OrderID            *uint        `json:"order_id,omitempty"`
	OrderNo            string       `json:"order_no,omitempty"`
	RedeemedUserID     *uint        `json:"redeemed_user_id,omitempty"`
	RedeemedGuestEmail string       `json:"redeemed_guest_email,omitempty"`
	RedeemedAt         *time.Time   `json:"redeemed_at,omitempty"`
	LockedAt           *time.Time   `json:"locked_at,omitempty"`
	ExpiresAt          *time.Time   `json:"expires_at,omitempty"`
	VoidedAt           *time.Time   `json:"voided_at,omitempty"`
	VoidReason         string       `json:"void_reason,omitempty"`
	CreatedBy          string       `json:"created_by,omitempty"`
	CreatedAt          time.Time    `json:"created_at"`
	UpdatedAt          time.Time    `json:"updated_at"`
}

// BatchSummary OPS 批次及核销进度视图。
type BatchSummary struct {
	ID                 uint         `json:"id"`
	BatchNo            string       `json:"batch_no"`
	Name               string       `json:"name"`
	Note               string       `json:"note,omitempty"`
	ProductID          uint         `json:"product_id"`
	ProductSlug        string       `json:"product_slug,omitempty"`
	ProductTitle       jsonmap.JSON `json:"product_title,omitempty"`
	SKUID              uint         `json:"sku_id"`
	SKUCode            string       `json:"sku_code,omitempty"`
	SKUTitle           jsonmap.JSON `json:"sku_title,omitempty"`
	Quantity           int          `json:"quantity"`
	FaceValueSnapshot  money.Amount `json:"face_value_snapshot"`
	Currency           string       `json:"currency"`
	PaymentEnvironment string       `json:"payment_environment"`
	ChannelTag         string       `json:"channel_tag,omitempty"`
	ExpiresAt          *time.Time   `json:"expires_at,omitempty"`
	CreatedBy          string       `json:"created_by,omitempty"`
	CreatedAt          time.Time    `json:"created_at"`
	UpdatedAt          time.Time    `json:"updated_at"`
	UnusedCount        int64        `json:"unused_count"`
	LockedCount        int64        `json:"locked_count"`
	RedeemedCount      int64        `json:"redeemed_count"`
	VoidedCount        int64        `json:"voided_count"`
	ExpiredCount       int64        `json:"expired_count"`
}

// VoucherListResult OPS 卡密列表与汇总统计响应。
type VoucherListResult struct {
	Items      []VoucherSummary `json:"items"`
	Pagination Pagination       `json:"pagination"`
	Summary    VoucherStats     `json:"summary"`
}

// BatchListResult OPS 批次列表响应。
type BatchListResult struct {
	Items      []BatchSummary `json:"items"`
	Pagination Pagination     `json:"pagination"`
}

// VoidBatchResult OPS 批次批量作废响应。
type VoidBatchResult struct {
	BatchNo     string `json:"batch_no"`
	VoidedCount int64  `json:"voided_count"`
}

// ProductSKUPair 商品与 SKU 组合键。
type ProductSKUPair struct {
	ProductID uint
	SKUID     uint
}

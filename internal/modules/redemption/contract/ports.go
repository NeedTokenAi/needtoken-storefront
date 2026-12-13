package contract

import (
	"context"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	redemptiondomain "github.com/dujiao-next/internal/modules/redemption/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/jsonslice"
	"github.com/dujiao-next/internal/shared/money"
)

// ClaimRedeemParams 原子 CAS 核销参数（直接从 unused 切换至 redeemed）。
type ClaimRedeemParams struct {
	CodeHash       string
	Now            time.Time
	UserID         *uint
	GuestEmail     string
	IdempotencyKey *string
}

// LockVoucherParams 稀缺预留商品第一阶段 CAS 抢锁参数（unused -> locked）。
type LockVoucherParams struct {
	CodeHash       string
	Now            time.Time
	LockToken      string
	UserID         *uint
	GuestEmail     string
	IdempotencyKey *string
}

// FinalizeLockedParams 稀缺预留商品第二阶段确认核销参数（locked -> redeemed）。
type FinalizeLockedParams struct {
	VoucherID uint
	LockToken string
	OrderID   uint
	OrderNo   string
	Now       time.Time
}

// Repository 核销卡密与批次持久化端口。
type Repository interface {
	CreateBatchWithVouchers(batch *redemptiondomain.RedemptionBatch, vouchers []redemptiondomain.RedemptionVoucher) error
	GetVoucherByCodeHash(codeHash string) (*redemptiondomain.RedemptionVoucher, error)
	GetVoucherByID(id uint) (*redemptiondomain.RedemptionVoucher, error)
	GetVoucherByIdempotencyKey(key string) (*redemptiondomain.RedemptionVoucher, error)
	GetVouchersByCodeHashes(hashes []string) ([]redemptiondomain.RedemptionVoucher, error)
	GetBatchByNo(batchNo string) (*redemptiondomain.RedemptionBatch, error)
	GetBatchesByIDs(ids []uint) (map[uint]redemptiondomain.RedemptionBatch, error)
	ListVouchers(filter VoucherListFilter, now time.Time) ([]redemptiondomain.RedemptionVoucher, int64, VoucherStats, error)
	ListBatches(filter BatchListFilter, now time.Time) ([]redemptiondomain.RedemptionBatch, int64, map[uint]VoucherStats, error)
	VoidVoucher(id uint, reason string, now time.Time) (bool, error)
	VoidBatch(batchNo, reason string, now time.Time) (int64, error)
}

// RedeemTransaction 是核销短事务内全部纯 DB 操作的原子端口（严禁在闭包内发 HTTP 或读全局 DB）。
type RedeemTransaction interface {
	ClaimUnusedForRedeem(params ClaimRedeemParams) (bool, error)
	AttachOrder(voucherID, orderID uint, orderNo string, now time.Time) error
	LockUnused(params LockVoucherParams) (bool, error)
	FinalizeLocked(params FinalizeLockedParams) (bool, error)
	ReleaseLocked(voucherID uint, lockToken string, now time.Time) (bool, error)
	CreateOrder(order *orderdomain.Order, items []orderdomain.OrderItem) error
	UpdateOrderStatus(orderID uint, status string, updates map[string]interface{}) error
	CreatePayment(payment *paymentdomain.Payment) error
	RecordPaidFulfillment(orderID uint, now time.Time) error
	ReserveAutoCardSecret(productID, skuID, orderID uint, now time.Time) error
	ReserveAndConsumeManualStock(productID, skuID uint, enforceSKUStock bool) error
}

// RedeemTransactionRunner 驱动跨模块核销短事务。
type RedeemTransactionRunner interface {
	WithinRedeemTransaction(fn func(tx RedeemTransaction) error) error
}

// CatalogItem 核销流程所需的商品与 SKU 只读快照（全部在事务外读取）。
type CatalogItem struct {
	ProductID                uint
	ProductSlug              string
	ProductTitle             jsonmap.JSON
	CategorySlug             string
	ProductImages            jsonslice.Strings
	ProductTags              jsonslice.Strings
	ProductInstructions      jsonmap.JSON
	ProductPurchaseType      string
	MemberOnlyByCategory     bool
	ProductFulfillmentType   string
	ProductIsActive          bool
	ProductManualStockTotal  int
	SKUID                    uint
	SKUCode                  string
	SKUSpecValues            jsonmap.JSON
	SKUDisplayMeta           jsonmap.JSON
	SKUPriceAmount           money.Amount
	SKUCostPriceAmount       money.Amount
	SKUManualStockTotal      int
	SKUManualStockLocked     int
	SKUIsActive              bool
	EnforceManualSKUStock    bool
	ManualSKUAvailable       int
	EntitlementContractJSON  jsonmap.ExactJSON
	EntitlementContractHash  string
	RequiresReservation      bool
	ReservationPolicyKnown   bool
	ReservationContractJSON  jsonmap.JSON
	ReservationConnectionID  uint
	ReservationUpstreamSKUID uint
}

// CatalogReader 提供商品/SKU/库存与站点币种只读查询（全部运行在事务外）。
type CatalogReader interface {
	GetProductAndSKU(productID, skuID uint) (*CatalogItem, error)
	ListCatalogItems(pairs []ProductSKUPair) (map[ProductSKUPair]CatalogItem, error)
	CountAvailableCardSecrets(productID, skuID uint) (int64, error)
	GetSiteCurrency() string
}

// PlanRoute API 套餐冻结路由。
type PlanRoute struct {
	ConnectionID  uint
	UpstreamSKUID uint
}

// CheckoutPrechecker 提供事务外上游资格与库存预检端口。
type CheckoutPrechecker interface {
	CheckFulfillmentCheckout(localSKUID uint, kind, hash string) (bool, error)
	PreparePlanCheckout(localSKUID, userID uint, quantity int, rawContract []byte, hash string) (PlanRoute, error)
	EnsureUpstreamStock(localSKUID uint, quantity int) error
}

// ReservationEnsurer 为稀缺上游成品账号在事务外执行外部锁号。
type ReservationEnsurer interface {
	EnsureBeforePayment(ctx context.Context, rootOrderID uint) error
}

// PostRedeemDispatcher 在事务提交后非阻塞触发履约/采购/通知。
type PostRedeemDispatcher interface {
	DispatchUpstreamProcurement(orderID uint, hasReservation bool)
	DispatchAutoFulfillment(orderID uint)
	DispatchOrderPaidEmail(orderID uint)
}

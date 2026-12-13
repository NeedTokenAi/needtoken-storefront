package gormuow

import (
	"strings"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptiongormstore "github.com/dujiao-next/internal/modules/redemption/infrastructure/gormstore"

	"gorm.io/gorm"
)

// Runner 将核销卡密 CAS 抢锁、已支付订单写入、专属支付凭据与履约 Outbox 绑定到同一个短 GORM 事务。
// 事务内全部读写均经绑定到 tx 的句柄完成，严禁触碰全局 DB 连接（防止 SQLite MaxOpenConns=1 死锁）。
type Runner struct {
	vouchers              *redemptiongormstore.Store
	guestCredentialSecret string
}

// New 创建核销事务工作单元。
func New(vouchers *redemptiongormstore.Store, guestCredentialSecret string) *Runner {
	secret := strings.TrimSpace(guestCredentialSecret)
	if secret == "" {
		panic("redemption redeem uow: guest credential secret is required")
	}
	return &Runner{
		vouchers:              vouchers,
		guestCredentialSecret: secret,
	}
}

func (r *Runner) WithinRedeemTransaction(fn func(tx redemptioncontract.RedeemTransaction) error) error {
	if r == nil || r.vouchers == nil || fn == nil {
		return redemptioncontract.ErrNotConfigured
	}
	return r.vouchers.Transaction(func(tx *gorm.DB) error {
		return fn(&transaction{
			vouchers: r.vouchers.WithTx(tx),
			payment:  paymentgormstore.UseTransaction(tx, r.guestCredentialSecret),
		})
	})
}

type transaction struct {
	vouchers *redemptiongormstore.Store
	payment  paymentcontract.Transaction
}

func (t *transaction) ClaimUnusedForRedeem(params redemptioncontract.ClaimRedeemParams) (bool, error) {
	return t.vouchers.ClaimUnusedForRedeem(params)
}

func (t *transaction) AttachOrder(voucherID, orderID uint, orderNo string, now time.Time) error {
	return t.vouchers.AttachOrder(voucherID, orderID, orderNo, now)
}

func (t *transaction) LockUnused(params redemptioncontract.LockVoucherParams) (bool, error) {
	return t.vouchers.LockUnused(params)
}

func (t *transaction) FinalizeLocked(params redemptioncontract.FinalizeLockedParams) (bool, error) {
	return t.vouchers.FinalizeLocked(params)
}

func (t *transaction) ReleaseLocked(voucherID uint, lockToken string, now time.Time) (bool, error) {
	return t.vouchers.ReleaseLocked(voucherID, lockToken, now)
}

func (t *transaction) CreateOrder(order *orderdomain.Order, items []orderdomain.OrderItem) error {
	return t.payment.Orders().Create(order, items)
}

func (t *transaction) UpdateOrderStatus(orderID uint, status string, updates map[string]interface{}) error {
	return t.payment.Orders().UpdateStatus(orderID, status, updates)
}

func (t *transaction) CreatePayment(payment *paymentdomain.Payment) error {
	return t.payment.Payments().Create(payment)
}

func (t *transaction) RecordPaidFulfillment(orderID uint, now time.Time) error {
	return t.payment.Payments().RecordPaidFulfillment(orderID, now)
}

func (t *transaction) ReserveAutoCardSecret(productID, skuID, orderID uint, now time.Time) error {
	secretRepo := t.payment.CardSecrets()
	rows, err := secretRepo.ListAvailableByProductForUpdate(productID, skuID, 1)
	if err != nil {
		return err
	}
	if len(rows) < 1 {
		return redemptioncontract.ErrStockInsufficient
	}
	affected, err := secretRepo.Reserve([]uint{rows[0].ID}, orderID, now)
	if err != nil {
		return err
	}
	if affected != 1 {
		return redemptioncontract.ErrStockInsufficient
	}
	return nil
}

func (t *transaction) ReserveAndConsumeManualStock(_ uint, skuID uint, enforceSKUStock bool) error {
	if !enforceSKUStock || skuID == 0 {
		return nil
	}
	skuRepo := t.payment.ProductSKUs()
	affected, err := skuRepo.ReserveManualStock(skuID, 1)
	if err != nil {
		return err
	}
	if affected != 1 {
		return redemptioncontract.ErrStockInsufficient
	}
	affected, err = skuRepo.ConsumeManualStock(skuID, 1)
	if err != nil {
		return err
	}
	if affected != 1 {
		return redemptioncontract.ErrStockInsufficient
	}
	return nil
}

var _ redemptioncontract.RedeemTransactionRunner = (*Runner)(nil)
var _ redemptioncontract.RedeemTransaction = (*transaction)(nil)

package gormstore

import (
	"strings"
	"time"

	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"

	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	cardsecretcontract "github.com/dujiao-next/internal/modules/cardsecret/contract"
	cardsecretgormstore "github.com/dujiao-next/internal/modules/cardsecret/infrastructure/gormstore"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	couponcontract "github.com/dujiao-next/internal/modules/coupon/contract"
	coupongormstore "github.com/dujiao-next/internal/modules/coupon/infrastructure/gormstore"
	fulfillmentcontract "github.com/dujiao-next/internal/modules/fulfillment/contract"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	fulfillmentgormstore "github.com/dujiao-next/internal/modules/fulfillment/infrastructure/gormstore"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	resellergormstore "github.com/dujiao-next/internal/modules/reseller/infrastructure/gormstore"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"

	"github.com/dujiao-next/internal/constants"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type transaction struct {
	db                    *gorm.DB
	guestCredentialSecret []byte
}

var _ ordercontract.Transaction = transaction{}

// UseTransaction 把调用方已打开的数据库事务适配为订单工作单元。
// 跨领域工作流通过该入口保持同库原子性，同时不把 GORM 暴露给订单应用层。
func UseTransaction(tx *gorm.DB, guestCredentialSecret string) ordercontract.Transaction {
	if tx == nil {
		return nil
	}
	secret := []byte(strings.TrimSpace(guestCredentialSecret))
	if len(secret) == 0 {
		panic("order transaction: guest credential secret is required")
	}
	return useTransaction(tx, secret)
}

func useTransaction(tx *gorm.DB, guestCredentialSecret []byte) ordercontract.Transaction {
	if tx == nil {
		return nil
	}
	return transaction{db: tx, guestCredentialSecret: guestCredentialSecret}
}

func (tx transaction) Orders() ordercontract.Store {
	return &Store{db: tx.db, guestCredentialSecret: tx.guestCredentialSecret}
}

func (tx transaction) Products() productcontract.Repository {
	return productgormstore.NewProductStore(tx.db)
}

func (tx transaction) ProductSKUs() productcontract.SKURepository {
	return productgormstore.NewSKUStore(tx.db)
}

func (tx transaction) CardSecrets() cardsecretcontract.Repository {
	return cardsecretgormstore.New(tx.db)
}

func (tx transaction) Coupons() couponcontract.Repository {
	return coupongormstore.New(tx.db)
}

func (tx transaction) CouponUsages() couponcontract.UsageRepository {
	return coupongormstore.NewUsageStore(tx.db)
}

func (tx transaction) Fulfillments() fulfillmentcontract.Store {
	return fulfillmentgormstore.New(tx.db)
}

func (tx transaction) Wallets() walletcontract.Transaction {
	return walletgormstore.UseTransaction(tx.db)
}

func (tx transaction) Affiliates() affiliatecontract.Store {
	return affiliategormstore.New(tx.db)
}

func (tx transaction) ResellerOrders() ordercontract.ResellerOrderStore {
	return resellergormstore.New(tx.db)
}

func (tx transaction) ResellerAccounting() resellercontract.AccountingLedgerStore {
	return resellergormstore.New(tx.db)
}

func (tx transaction) ListPendingPaymentsByOrderIDs(orderIDs []uint) ([]ordercontract.CanceledPaymentSnapshot, error) {
	if len(orderIDs) == 0 {
		return nil, nil
	}
	var payments []paymentdomain.Payment
	if err := tx.db.Where(
		"deleted_at IS NULL AND order_id IN ? AND status IN ? AND provider_ref IS NOT NULL AND provider_ref <> ''",
		orderIDs,
		[]string{constants.PaymentStatusInitiated, constants.PaymentStatusPending},
	).Order("id asc").Find(&payments).Error; err != nil {
		return nil, err
	}
	if len(payments) == 0 {
		return nil, nil
	}
	snapshots := make([]ordercontract.CanceledPaymentSnapshot, 0, len(payments))
	for _, p := range payments {
		ref := strings.TrimSpace(p.ProviderRef)
		if ref == "" {
			continue
		}
		snapshots = append(snapshots, ordercontract.CanceledPaymentSnapshot{
			PaymentID:         p.ID,
			OrderID:           p.OrderID,
			ChannelID:         p.ChannelID,
			ProviderType:      strings.TrimSpace(p.ProviderType),
			ChannelType:       strings.TrimSpace(p.ChannelType),
			ProviderRef:       ref,
			GatewayOrderNo:    strings.TrimSpace(p.GatewayOrderNo),
			FrozenEnvironment: p.FrozenPaymentEnvironment(),
		})
	}
	return snapshots, nil
}

func (tx transaction) ExpirePendingPaymentsByOrderIDs(orderIDs []uint, expiredAt time.Time) (int64, error) {
	if len(orderIDs) == 0 {
		return 0, nil
	}
	result := tx.db.Model(&paymentdomain.Payment{}).
		Where("deleted_at IS NULL AND order_id IN ? AND status IN ?", orderIDs, []string{constants.PaymentStatusInitiated, constants.PaymentStatusPending}).
		Updates(map[string]interface{}{
			"status":     constants.PaymentStatusExpired,
			"expired_at": expiredAt,
			"updated_at": expiredAt,
		})
	return result.RowsAffected, result.Error
}

func (tx transaction) HasFulfillmentByOrderIDs(orderIDs []uint) (bool, error) {
	if len(orderIDs) == 0 {
		return false, nil
	}
	var count int64
	if err := tx.db.Model(&fulfillmentdomain.Fulfillment{}).
		Where("deleted_at IS NULL AND order_id IN ?", orderIDs).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (tx transaction) HasProcurementByOrderIDs(orderIDs []uint) (bool, error) {
	if len(orderIDs) == 0 {
		return false, nil
	}
	var count int64
	if err := tx.db.Model(&procurementdomain.Order{}).
		Where("deleted_at IS NULL AND local_order_id IN ?", orderIDs).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// RecordPaidFulfillment 在订单事务内原子写入或重激活 PaidFulfillmentEvent，
// 确保付款后填表提交后即使进程崩溃也能由 outbox 自动恢复推单。
func (tx transaction) RecordPaidFulfillment(orderID uint, now time.Time) error {
	if orderID == 0 {
		return nil
	}
	event := paymentdomain.PaidFulfillmentEvent{
		OrderID:       orderID,
		NextAttemptAt: now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	return tx.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "order_id"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"completed_at":    nil,
			"lease_id":        "",
			"lease_until":     nil,
			"next_attempt_at": now,
			"updated_at":      now,
		}),
	}).Create(&event).Error
}

func (s *Store) WithinTransaction(fn func(ordercontract.Transaction) error) error {
	if fn == nil {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return fn(useTransaction(tx, s.guestCredentialSecret))
	})
}

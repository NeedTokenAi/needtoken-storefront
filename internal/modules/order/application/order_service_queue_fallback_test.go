package application

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	coupondomain "github.com/dujiao-next/internal/modules/coupon/domain"
	coupongormstore "github.com/dujiao-next/internal/modules/coupon/infrastructure/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	orderstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	promotiondomain "github.com/dujiao-next/internal/modules/promotion/domain"
	promotiongormstore "github.com/dujiao-next/internal/modules/promotion/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
	"gorm.io/gorm"
)

type stubOrderQueue struct {
	enabled      bool
	enqueueErr   error
	enqueueCalls int
}

func (q *stubOrderQueue) Enabled() bool { return q.enabled }
func (q *stubOrderQueue) EnqueueTimeoutCancel(uint, time.Duration) error {
	q.enqueueCalls++
	return q.enqueueErr
}
func (q *stubOrderQueue) EnqueueStatusEmail(uint, string) error { return nil }

func setupOrderQueueFallbackTestEnv(t *testing.T, queue ordercontract.Queue) (*gorm.DB, *OrderService, *productdomain.Product, *productdomain.ProductSKU) {
	t.Helper()
	dsn := fmt.Sprintf("file:order_queue_fallback_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	raw, _ := db.DB()
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })

	if err := db.AutoMigrate(
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&orderdomain.OrderRefundRecord{},
		&fulfillmentdomain.Fulfillment{},
		&cardsecretdomain.Secret{},
		&coupondomain.Coupon{},
		&coupondomain.CouponUsage{},
		&promotiondomain.Promotion{},
		&paymentdomain.Payment{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	product := &productdomain.Product{
		Slug:            "queue-fallback-prod",
		TitleJSON:       jsonmap.JSON{"zh-CN": "测试商品"},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(30)),
		FulfillmentType: constants.FulfillmentTypeManual,
		PurchaseType:    constants.ProductPurchaseGuest,
		IsActive:        true,
	}
	if err := db.Create(product).Error; err != nil {
		t.Fatal(err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:        product.ID,
		SKUCode:          "DEFAULT",
		PriceAmount:      money.FromDecimal(decimal.NewFromInt(30)),
		ManualStockTotal: 10,
		IsActive:         true,
	}
	if err := db.Create(sku).Error; err != nil {
		t.Fatal(err)
	}

	svc := NewOrderService(OrderServiceOptions{
		OrderStore:       orderstore.New(db, "test-order-queue-fallback-secret-32"),
		ProductStore:     productstore.NewProductStore(db),
		ProductSKUStore:  productstore.NewSKUStore(db),
		CouponStore:      coupongormstore.New(db),
		CouponUsageStore: coupongormstore.NewUsageStore(db),
		PromotionRepo:    promotiongormstore.New(db),
		Queue:            queue,
		ExpireMinutes:    15,
	})
	return db, svc, product, sku
}

func TestCreateOrderAllowedWhenQueueDisabledAndExpiredOrderCanceledViaDBScan(t *testing.T) {
	for _, tc := range []struct {
		name  string
		queue ordercontract.Queue
	}{
		{name: "nil queue client", queue: nil},
		{name: "disabled queue client", queue: &stubOrderQueue{enabled: false, enqueueErr: errors.New("should not be called")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, svc, product, sku := setupOrderQueueFallbackTestEnv(t, tc.queue)
			order, err := svc.CreateOrder(CreateOrderInput{
				UserID: 7,
				Items:  []CreateOrderItem{{ProductID: product.ID, SKUID: sku.ID, Quantity: 1}},
			})
			if err != nil {
				t.Fatalf("CreateOrder failed when queue disabled: %v", err)
			}
			if order == nil || order.Status != constants.OrderStatusPendingPayment || order.ExpiresAt == nil {
				t.Fatalf("unexpected created order: %+v", order)
			}
			if q, ok := tc.queue.(*stubOrderQueue); ok && q.enqueueCalls != 0 {
				t.Fatalf("disabled queue should not invoke EnqueueTimeoutCancel, got %d calls", q.enqueueCalls)
			}

			// Simulate expiration and verify DB scan + CancelExpiredOrder cancels and releases stock.
			expiredAt := time.Now().Add(-time.Minute)
			if err := db.Model(&orderdomain.Order{}).Where("id = ?", order.ID).Update("expires_at", expiredAt).Error; err != nil {
				t.Fatal(err)
			}
			store := orderstore.New(db, "test-order-queue-fallback-secret-32")
			ids, err := store.ListExpiredPendingParentOrderIDs(time.Now(), 50)
			if err != nil {
				t.Fatal(err)
			}
			if len(ids) != 1 || ids[0] != order.ID {
				t.Fatalf("expired scan IDs = %v, want [%d]", ids, order.ID)
			}
			canceled, err := svc.CancelExpiredOrder(order.ID)
			if err != nil {
				t.Fatalf("CancelExpiredOrder: %v", err)
			}
			if canceled.Status != constants.OrderStatusCanceled {
				t.Fatalf("expected canceled status, got %q", canceled.Status)
			}
		})
	}
}

func TestCreateOrderRollsBackWhenEnabledQueueEnqueueFails(t *testing.T) {
	queue := &stubOrderQueue{enabled: true, enqueueErr: errors.New("redis connection refused")}
	db, svc, product, sku := setupOrderQueueFallbackTestEnv(t, queue)

	order, err := svc.CreateOrder(CreateOrderInput{
		UserID: 7,
		Items:  []CreateOrderItem{{ProductID: product.ID, SKUID: sku.ID, Quantity: 1}},
	})
	if !errors.Is(err, ErrQueueUnavailable) {
		t.Fatalf("expected ErrQueueUnavailable when enabled queue fails, got order=%+v err=%v", order, err)
	}
	if queue.enqueueCalls != 1 {
		t.Fatalf("expected 1 EnqueueTimeoutCancel call, got %d", queue.enqueueCalls)
	}

	var stored orderdomain.Order
	if err := db.Where("parent_id IS NULL").First(&stored).Error; err != nil {
		t.Fatalf("load rolled back order: %v", err)
	}
	if stored.Status != constants.OrderStatusCanceled {
		t.Fatalf("expected rolled-back order status canceled, got %q", stored.Status)
	}
}

type failingFulfillmentCheckoutMapping struct {
	err error
}

func (f failingFulfillmentCheckoutMapping) EnsureUpstreamStockForOrder(uint, int) error { return nil }
func (f failingFulfillmentCheckoutMapping) CheckFulfillmentCheckout(uint, string, string) (bool, error) {
	return false, f.err
}

func TestValidateItemsLogsStructuredRejectionOnFulfillmentCheckoutFailure(t *testing.T) {
	core, recorded := observer.New(zap.WarnLevel)
	prevLogger := logger.L
	logger.L = zap.New(core)
	t.Cleanup(func() { logger.L = prevLogger })

	db, svc, product, sku := setupOrderQueueFallbackTestEnv(t, nil)
	if err := db.Model(product).Update("fulfillment_type", constants.FulfillmentTypeUpstream).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(sku).Updates(map[string]any{
		"entitlement_contract_json": jsonmap.JSON{"kind": "recharge"},
		"entitlement_contract_hash": strings.Repeat("a", 64),
	}).Error; err != nil {
		t.Fatal(err)
	}
	svc.SetProductMappingService(failingFulfillmentCheckoutMapping{err: mappingcontract.ErrUpstreamProductNotFound})

	_, err := svc.PreviewOrder(CreateOrderInput{
		UserID: 7,
		Items:  []CreateOrderItem{{ProductID: product.ID, SKUID: sku.ID, Quantity: 1}},
	})
	if !errors.Is(err, ErrProductNotAvailable) {
		t.Fatalf("expected ErrProductNotAvailable, got %v", err)
	}

	entries := recorded.FilterMessage("fulfillment_checkout_rejected").All()
	if len(entries) == 0 {
		t.Fatal("expected structured warn log fulfillment_checkout_rejected")
	}
	ctxMap := entries[0].ContextMap()
	if ctxMap["reason"] != "fulfillment_checkout_check_failed" {
		t.Fatalf("unexpected log reason: %+v", ctxMap)
	}
	if ctxMap["sku_id"] != uint64(sku.ID) || ctxMap["product_id"] != uint64(product.ID) {
		t.Fatalf("missing sku_id/product_id in rejection log: %+v", ctxMap)
	}
}

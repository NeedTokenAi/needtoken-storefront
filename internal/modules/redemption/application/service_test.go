package application_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	redemptionapp "github.com/dujiao-next/internal/modules/redemption/application"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptiondomain "github.com/dujiao-next/internal/modules/redemption/domain"
	redemptiongormstore "github.com/dujiao-next/internal/modules/redemption/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/jsonslice"
	"github.com/dujiao-next/internal/shared/money"
	redemptionuow "github.com/dujiao-next/internal/workflows/redemptionredeem/infrastructure/gormuow"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const testGuestSecret = "test-redemption-guest-secret-key-32bytes"

type redemptionFixture struct {
	db           *gorm.DB
	store        *redemptiongormstore.Store
	orderStore   *ordergormstore.Store
	paymentStore *paymentgormstore.Store
	productStore *productgormstore.ProductStore
	skuStore     *productgormstore.SKUStore
	catalog      *fakeCatalogReader
	prechecker   *fakePrechecker
	reservations *fakeReservations
	dispatcher   *fakeDispatcher
	svc          *redemptionapp.Service
	now          time.Time
}

type fakeCatalogReader struct {
	products *productgormstore.ProductStore
	skus     *productgormstore.SKUStore
	db       *gorm.DB
	currency string
}

func (f *fakeCatalogReader) GetProductAndSKU(productID, skuID uint) (*redemptioncontract.CatalogItem, error) {
	p, err := f.products.GetByID(fmt.Sprint(productID))
	if err != nil || p == nil {
		return nil, err
	}
	s, err := f.skus.GetByID(skuID)
	if err != nil || s == nil || s.ProductID != p.ID {
		return nil, err
	}
	return &redemptioncontract.CatalogItem{
		ProductID:                p.ID,
		ProductSlug:              p.Slug,
		ProductTitle:             p.TitleJSON,
		CategorySlug:             p.Category.Slug,
		ProductImages:            p.Images,
		ProductTags:              p.Tags,
		ProductInstructions:      p.InstructionsJSON,
		ProductPurchaseType:      productdomain.EffectivePurchaseType(p),
		MemberOnlyByCategory:     p.MemberOnlyByCategory,
		ProductFulfillmentType:   p.FulfillmentType,
		ProductIsActive:          p.IsActive,
		ProductManualStockTotal:  p.ManualStockTotal,
		SKUID:                    s.ID,
		SKUCode:                  s.SKUCode,
		SKUSpecValues:            s.SpecValuesJSON,
		SKUDisplayMeta:           productdomain.PublicSKUDisplayMeta(s.DisplayMetaJSON),
		SKUPriceAmount:           s.PriceAmount,
		SKUCostPriceAmount:       s.CostPriceAmount,
		SKUManualStockTotal:      s.ManualStockTotal,
		SKUManualStockLocked:     s.ManualStockLocked,
		SKUIsActive:              s.IsActive,
		EnforceManualSKUStock:    productdomain.ShouldEnforceManualSKUStock(p, s),
		ManualSKUAvailable:       productdomain.ManualSKUAvailable(s),
		EntitlementContractJSON:  s.EntitlementContractJSON,
		EntitlementContractHash:  s.EntitlementContractHash,
		RequiresReservation:      s.RequiresReservation,
		ReservationPolicyKnown:   s.ReservationPolicyKnown,
		ReservationContractJSON:  s.ReservationContractJSON,
		ReservationConnectionID:  s.ReservationConnectionID,
		ReservationUpstreamSKUID: s.ReservationUpstreamSKUID,
	}, nil
}

func (f *fakeCatalogReader) ListCatalogItems(pairs []redemptioncontract.ProductSKUPair) (map[redemptioncontract.ProductSKUPair]redemptioncontract.CatalogItem, error) {
	out := make(map[redemptioncontract.ProductSKUPair]redemptioncontract.CatalogItem, len(pairs))
	for _, pair := range pairs {
		item, err := f.GetProductAndSKU(pair.ProductID, pair.SKUID)
		if err != nil {
			return nil, err
		}
		if item != nil {
			out[pair] = *item
		}
	}
	return out, nil
}

func (f *fakeCatalogReader) CountAvailableCardSecrets(productID, skuID uint) (int64, error) {
	var count int64
	err := f.db.Model(&cardsecretdomain.Secret{}).
		Where("product_id = ? AND sku_id = ? AND status = ? AND deleted_at IS NULL", productID, skuID, cardsecretdomain.StatusAvailable).
		Count(&count).Error
	return count, err
}

func (f *fakeCatalogReader) GetSiteCurrency() string {
	if f.currency == "" {
		return "CNY"
	}
	return f.currency
}

type fakePrechecker struct {
	fulfillmentOnline bool
	fulfillmentErr    error
	planRoute         redemptioncontract.PlanRoute
	planErr           error
	stockErr          error
	fulfillmentCalls  atomic.Int32
	planCalls         atomic.Int32
}

func (f *fakePrechecker) CheckFulfillmentCheckout(uint, string, string) (bool, error) {
	f.fulfillmentCalls.Add(1)
	return f.fulfillmentOnline, f.fulfillmentErr
}

func (f *fakePrechecker) PreparePlanCheckout(uint, uint, int, []byte, string) (redemptioncontract.PlanRoute, error) {
	f.planCalls.Add(1)
	if f.planErr != nil {
		return redemptioncontract.PlanRoute{}, f.planErr
	}
	if f.planRoute.ConnectionID == 0 {
		return redemptioncontract.PlanRoute{ConnectionID: 9, UpstreamSKUID: 99}, nil
	}
	return f.planRoute, nil
}

func (f *fakePrechecker) EnsureUpstreamStock(uint, int) error {
	return f.stockErr
}

type fakeReservations struct {
	err   error
	calls atomic.Int32
}

func (f *fakeReservations) EnsureBeforePayment(context.Context, uint) error {
	f.calls.Add(1)
	return f.err
}

type fakeDispatcher struct {
	mu                sync.Mutex
	upstreamOrderIDs  []uint
	autoOrderIDs      []uint
	paidEmailOrderIDs []uint
}

func (f *fakeDispatcher) DispatchUpstreamProcurement(orderID uint, _ bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upstreamOrderIDs = append(f.upstreamOrderIDs, orderID)
}

func (f *fakeDispatcher) DispatchAutoFulfillment(orderID uint) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.autoOrderIDs = append(f.autoOrderIDs, orderID)
}

func (f *fakeDispatcher) DispatchOrderPaidEmail(orderID uint) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paidEmailOrderIDs = append(f.paidEmailOrderIDs, orderID)
}

func newRedemptionFixture(t *testing.T) *redemptionFixture {
	t.Helper()
	dsn := fmt.Sprintf("file:redemption_app_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger:                                   gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql db failed: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&cardsecretdomain.Secret{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&paymentdomain.Payment{},
		&paymentdomain.PaidFulfillmentEvent{},
		&redemptiondomain.RedemptionBatch{},
		&redemptiondomain.RedemptionVoucher{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}

	store := redemptiongormstore.New(db)
	orderStore := ordergormstore.New(db, testGuestSecret)
	paymentStore := paymentgormstore.New(db, testGuestSecret)
	productStore := productgormstore.NewProductStore(db)
	skuStore := productgormstore.NewSKUStore(db)
	catalog := &fakeCatalogReader{products: productStore, skus: skuStore, db: db, currency: "CNY"}
	prechecker := &fakePrechecker{fulfillmentOnline: true}
	reservations := &fakeReservations{}
	dispatcher := &fakeDispatcher{}

	f := &redemptionFixture{
		db:           db,
		store:        store,
		orderStore:   orderStore,
		paymentStore: paymentStore,
		productStore: productStore,
		skuStore:     skuStore,
		catalog:      catalog,
		prechecker:   prechecker,
		reservations: reservations,
		dispatcher:   dispatcher,
		now:          time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC),
	}
	f.svc = redemptionapp.NewService(redemptionapp.Options{
		Repo:         store,
		UoW:          redemptionuow.New(store, testGuestSecret),
		Catalog:      catalog,
		Prechecker:   prechecker,
		Reservations: reservations,
		Dispatcher:   dispatcher,
		Now:          func() time.Time { return f.now },
	})
	return f
}

func (f *redemptionFixture) seedRechargeProduct(t *testing.T) (uint, uint) {
	t.Helper()
	cat := &categorydomain.Category{
		Slug:     "chatgpt-recharge",
		NameJSON: jsonmap.JSON{"zh-CN": "ChatGPT 充值", "en-US": "ChatGPT Top-up"},
		IsActive: true,
	}
	if err := f.db.Create(cat).Error; err != nil {
		t.Fatalf("seed category: %v", err)
	}
	prod := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "chatgpt-plus-recharge",
		TitleJSON:       jsonmap.JSON{"zh-CN": "ChatGPT Plus 代充", "en-US": "ChatGPT Plus Top-up"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("158.00")),
		Images:          jsonslice.Strings{"/uploads/chatgpt.png"},
		PurchaseType:    constants.ProductPurchaseGuest,
		FulfillmentType: constants.FulfillmentTypeUpstream,
		IsActive:        true,
	}
	if err := f.db.Create(prod).Error; err != nil {
		t.Fatalf("seed product: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:       prod.ID,
		SKUCode:         "PLUS-1M",
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("158.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("120.00")),
		DisplayMetaJSON: jsonmap.JSON{
			"title": map[string]interface{}{"zh-CN": "月付代充", "zh-TW": "月付代儲", "en-US": "Monthly"},
		},
		EntitlementContractJSON: jsonmap.ExactJSON{
			"kind": "recharge",
			"subscription_contract": map[string]interface{}{
				"version":        1,
				"platform":       "openai",
				"route":          "policy_routed",
				"route_version":  1,
				"plan":           "plus-monthly",
				"period":         "month",
				"renewal_policy": "single_cycle",
				"budget_minor":   "2000",
				"currency":       "USD",
			},
		},
		EntitlementContractHash: strings.Repeat("a", 64),
		ReservationPolicyKnown:  true,
		IsActive:                true,
	}
	if err := f.db.Create(sku).Error; err != nil {
		t.Fatalf("seed sku: %v", err)
	}
	return prod.ID, sku.ID
}

func (f *redemptionFixture) seedAPIPlanProduct(t *testing.T) (uint, uint) {
	t.Helper()
	cat := &categorydomain.Category{
		Slug:     "plans",
		NameJSON: jsonmap.JSON{"zh-CN": "API 套餐", "en-US": "API Plans"},
		IsActive: true,
	}
	if err := f.db.Create(cat).Error; err != nil {
		t.Fatalf("seed plans category: %v", err)
	}
	prod := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "api-starter-plan",
		TitleJSON:       jsonmap.JSON{"zh-CN": "API 入门套餐", "en-US": "API Starter Plan"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("99.00")),
		PurchaseType:    constants.ProductPurchaseMember,
		FulfillmentType: constants.FulfillmentTypeUpstream,
		IsActive:        true,
	}
	if err := f.db.Create(prod).Error; err != nil {
		t.Fatalf("seed api plan product: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:   prod.ID,
		SKUCode:     "API-STARTER",
		PriceAmount: money.FromDecimal(decimal.RequireFromString("99.00")),
		EntitlementContractJSON: jsonmap.ExactJSON{
			"kind":          "plan",
			"offering_kind": "api_plan",
			"quota_usd":     "20",
		},
		EntitlementContractHash: strings.Repeat("b", 64),
		ReservationPolicyKnown:  true,
		IsActive:                true,
	}
	if err := f.db.Create(sku).Error; err != nil {
		t.Fatalf("seed api plan sku: %v", err)
	}
	return prod.ID, sku.ID
}

func TestGenerateZeroPlaintextAndManageFlow(t *testing.T) {
	f := newRedemptionFixture(t)
	prodID, skuID := f.seedRechargeProduct(t)

	// payment_environment 必须显式指定 live 或 sandbox
	if _, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID: prodID, SKUID: skuID, Quantity: 2, PaymentEnvironment: "",
	}); !errors.Is(err, redemptioncontract.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty payment_environment, got %v", err)
	}
	if _, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID: prodID, SKUID: skuID, Quantity: 501, PaymentEnvironment: "live",
	}); !errors.Is(err, redemptioncontract.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for quantity > 500, got %v", err)
	}

	gen, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID:          prodID,
		SKUID:              skuID,
		Quantity:           5,
		PaymentEnvironment: "live",
		Name:               "闲鱼测试批",
		ChannelTag:         "xianyu",
		Note:               "首期分销",
		CreatedBy:          "ops-tester",
	})
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if len(gen.Codes) != 5 || len(gen.Vouchers) != 5 {
		t.Fatalf("unexpected generated counts: codes=%d vouchers=%d", len(gen.Codes), len(gen.Vouchers))
	}

	// 验证数据库零明文存库（只存 code_hash 和 code_masked）
	var storedRows []redemptiondomain.RedemptionVoucher
	if err := f.db.Find(&storedRows).Error; err != nil {
		t.Fatalf("query stored vouchers: %v", err)
	}
	if len(storedRows) != 5 {
		t.Fatalf("expected 5 rows, got %d", len(storedRows))
	}
	for i, plain := range gen.Codes {
		if storedRows[i].CodeHash != redemptiondomain.HashCode(plain) {
			t.Fatalf("row %d code_hash mismatch", i)
		}
		if storedRows[i].CodeMasked == plain || !strings.Contains(storedRows[i].CodeMasked, "****") {
			t.Fatalf("row %d code_masked leaked plaintext: %q", i, storedRows[i].CodeMasked)
		}
	}

	// 单张作废 + 重复作废拦截
	voided, err := f.svc.VoidVoucher(storedRows[0].ID, "测试作废")
	if err != nil {
		t.Fatalf("VoidVoucher failed: %v", err)
	}
	if voided.Status != redemptiondomain.VoucherStatusVoided || voided.VoidReason != "测试作废" {
		t.Fatalf("unexpected voided summary: %+v", voided)
	}
	if _, err := f.svc.VoidVoucher(storedRows[0].ID, "重复作废"); !errors.Is(err, redemptioncontract.ErrNotVoidable) {
		t.Fatalf("expected ErrNotVoidable on second void, got %v", err)
	}

	// 核销第 2 张后按批次作废，断言只作废剩余 3 张 unused，不影响已核销卡密
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[1],
		UserID: 1001,
	}); err != nil {
		t.Fatalf("Redeem failed: %v", err)
	}
	if _, err := f.svc.VoidVoucher(storedRows[1].ID, "试图作废已核销"); !errors.Is(err, redemptioncontract.ErrNotVoidable) {
		t.Fatalf("expected ErrNotVoidable for redeemed voucher, got %v", err)
	}

	batchVoid, err := f.svc.VoidBatch(gen.Batch.BatchNo, "批次回收")
	if err != nil {
		t.Fatalf("VoidBatch failed: %v", err)
	}
	if batchVoid.VoidedCount != 3 {
		t.Fatalf("expected VoidedCount=3, got %d", batchVoid.VoidedCount)
	}

	// 验证台账汇总与批次进度统计
	listRes, err := f.svc.ListVouchers(redemptioncontract.VoucherListFilter{
		BatchNo: gen.Batch.BatchNo,
	})
	if err != nil {
		t.Fatalf("ListVouchers failed: %v", err)
	}
	if listRes.Summary.TotalCount != 5 || listRes.Summary.RedeemedCount != 1 || listRes.Summary.VoidedCount != 4 || listRes.Summary.UnusedCount != 0 {
		t.Fatalf("unexpected voucher summary: %+v", listRes.Summary)
	}
	batchList, err := f.svc.ListBatches(redemptioncontract.BatchListFilter{ChannelTag: "xianyu"})
	if err != nil {
		t.Fatalf("ListBatches failed: %v", err)
	}
	if len(batchList.Items) != 1 || batchList.Items[0].RedeemedCount != 1 || batchList.Items[0].VoidedCount != 4 {
		t.Fatalf("unexpected batch list: %+v", batchList.Items)
	}
}

func TestRedeemConcurrentAntiDoubleSpend(t *testing.T) {
	f := newRedemptionFixture(t)
	prodID, skuID := f.seedRechargeProduct(t)

	gen, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID:          prodID,
		SKUID:              skuID,
		Quantity:           1,
		PaymentEnvironment: "live",
		Name:               "并发防双花测试",
	})
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	code := gen.Codes[0]

	const workers = 16
	var wg sync.WaitGroup
	start := make(chan struct{})
	var succeeded atomic.Int32
	var failed atomic.Int32
	results := make([]string, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			res, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
				Code:   code,
				UserID: uint(2000 + idx), // 16 个不同用户同时抢同一张卡
			})
			if err == nil {
				succeeded.Add(1)
				results[idx] = res.OrderNo
			} else {
				failed.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	if succeeded.Load() != 1 || failed.Load() != workers-1 {
		t.Fatalf("concurrent double-spend violation: succeeded=%d failed=%d", succeeded.Load(), failed.Load())
	}

	var orderCount int64
	f.db.Model(&orderdomain.Order{}).Count(&orderCount)
	if orderCount != 1 {
		t.Fatalf("expected exactly 1 order, got %d", orderCount)
	}
	var paymentCount int64
	f.db.Model(&paymentdomain.Payment{}).Count(&paymentCount)
	if paymentCount != 1 {
		t.Fatalf("expected exactly 1 payment, got %d", paymentCount)
	}
	var outboxCount int64
	f.db.Model(&paymentdomain.PaidFulfillmentEvent{}).Count(&outboxCount)
	if outboxCount != 1 {
		t.Fatalf("expected exactly 1 paid_fulfillment_event, got %d", outboxCount)
	}

	var payment paymentdomain.Payment
	if err := f.db.First(&payment).Error; err != nil {
		t.Fatalf("load payment: %v", err)
	}
	if payment.ProviderType != constants.PaymentProviderRedemptionVoucher ||
		payment.ChannelType != constants.PaymentChannelTypeCDK ||
		payment.Status != constants.PaymentStatusSuccess ||
		payment.FrozenPaymentEnvironment() != "live" ||
		!strings.HasPrefix(payment.ProviderRef, "cdk:"+gen.Batch.BatchNo+":") {
		t.Fatalf("unexpected redemption payment record: %+v", payment)
	}

	var order orderdomain.Order
	if err := f.db.First(&order).Error; err != nil {
		t.Fatalf("load order: %v", err)
	}
	if order.Status != constants.OrderStatusPaid ||
		order.PaidAt == nil ||
		!order.TotalAmount.Decimal.IsZero() ||
		order.OriginalAmount.String() != "158.00" ||
		order.DiscountAmount.String() != "158.00" ||
		order.AffiliateProfileID != nil ||
		order.AffiliateCode != "" {
		t.Fatalf("unexpected redemption order record: %+v", order)
	}
}

func TestGuestRedeemMemberRedeemAndIdempotency(t *testing.T) {
	f := newRedemptionFixture(t)
	prodID, skuID := f.seedRechargeProduct(t)

	gen, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID:          prodID,
		SKUID:              skuID,
		Quantity:           2,
		PaymentEnvironment: "sandbox",
		Name:               "游客与登录测试",
	})
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// 1. 游客缺少邮箱 / 密码过短
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code: gen.Codes[0],
	}); !errors.Is(err, redemptioncontract.ErrGuestEmailRequired) {
		t.Fatalf("expected ErrGuestEmailRequired, got %v", err)
	}
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:          gen.Codes[0],
		Email:         "guest@example.com",
		GuestPassword: "123",
	}); !errors.Is(err, redemptioncontract.ErrGuestPasswordTooShort) {
		t.Fatalf("expected ErrGuestPasswordTooShort, got %v", err)
	}

	// 2. 游客自动生成高强度随机密码并成功核销
	guestRes, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:           gen.Codes[0],
		Email:          "Guest@Example.com",
		IdempotencyKey: "idem-guest-001",
	})
	if err != nil {
		t.Fatalf("guest Redeem failed: %v", err)
	}
	if guestRes.OrderNo == "" ||
		guestRes.GuestEmail != "guest@example.com" ||
		len(guestRes.GuestPassword) < 12 ||
		guestRes.OrderKind != redemptioncontract.OrderKindRecharge ||
		!guestRes.RequiresAuthorization ||
		guestRes.AuthorizationPlatform != "openai" ||
		guestRes.NextPath != "/guest/orders/"+guestRes.OrderNo ||
		guestRes.Idempotent {
		t.Fatalf("unexpected guest redeem result: %+v", guestRes)
	}

	// 验证游客随机密码被 OrderStore 按 HMAC-SHA256 哈希保存且可用于查单鉴权
	loadedGuestOrder, err := f.orderStore.GetAnyByOrderNoAndGuest(guestRes.OrderNo, guestRes.GuestEmail, guestRes.GuestPassword)
	if err != nil || loadedGuestOrder == nil {
		t.Fatalf("guest credential failed OrderStore verification: order=%v err=%v", loadedGuestOrder, err)
	}
	if loadedGuestOrder.GuestPassword == guestRes.GuestPassword {
		t.Fatalf("guest password must not be stored in plaintext")
	}

	// 3. 同一 idempotency_key + 同邮箱重试 -> 幂等返回原单且不再暴露明文密码
	replayRes, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:           gen.Codes[0],
		Email:          "guest@example.com",
		IdempotencyKey: "idem-guest-001",
	})
	if err != nil {
		t.Fatalf("guest idempotent replay failed: %v", err)
	}
	if !replayRes.Idempotent || replayRes.OrderNo != guestRes.OrderNo || replayRes.GuestPassword != "" {
		t.Fatalf("unexpected idempotent replay result: %+v", replayRes)
	}

	// 4. 同一 idempotency_key 撞不同卡密 -> ErrConflict
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:           gen.Codes[1],
		Email:          "guest@example.com",
		IdempotencyKey: "idem-guest-001",
	}); !errors.Is(err, redemptioncontract.ErrConflict) {
		t.Fatalf("expected ErrConflict for reused idempotency_key across codes, got %v", err)
	}

	// 5. 登录用户核销 + 同用户无幂等键重复提交安全幂等返回 + 其他用户被拒
	memberRes, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[1],
		UserID: 77,
	})
	if err != nil {
		t.Fatalf("member Redeem failed: %v", err)
	}
	if memberRes.NextPath != "/me/orders/"+memberRes.OrderNo || memberRes.GuestPassword != "" || memberRes.Idempotent {
		t.Fatalf("unexpected member redeem result: %+v", memberRes)
	}
	memberReplay, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[1],
		UserID: 77,
	})
	if err != nil || !memberReplay.Idempotent || memberReplay.OrderNo != memberRes.OrderNo {
		t.Fatalf("expected same-user idempotent replay, got res=%+v err=%v", memberReplay, err)
	}
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[1],
		UserID: 88,
	}); !errors.Is(err, redemptioncontract.ErrAlreadyRedeemed) {
		t.Fatalf("expected ErrAlreadyRedeemed for other user, got %v", err)
	}
}

func TestAPIPlanRequiresLoginAndFreezesPlanSnapshot(t *testing.T) {
	f := newRedemptionFixture(t)
	prodID, skuID := f.seedAPIPlanProduct(t)

	gen, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID:          prodID,
		SKUID:              skuID,
		Quantity:           1,
		PaymentEnvironment: "live",
		Name:               "API套餐批",
	})
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	preview, err := f.svc.Preview(gen.Codes[0], 0)
	if err != nil {
		t.Fatalf("Preview failed: %v", err)
	}
	if !preview.RequiresLogin || preview.Product.FulfillmentKind != redemptioncontract.OrderKindAPIPlan {
		t.Fatalf("expected api_plan preview to require login, got %+v", preview)
	}

	// 游客核销必须拦截，且卡密保持 unused
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:  gen.Codes[0],
		Email: "guest@example.com",
	}); !errors.Is(err, redemptioncontract.ErrLoginRequired) {
		t.Fatalf("expected ErrLoginRequired for guest API plan redeem, got %v", err)
	}

	// 登录后核销成功并冻结 plan_checkout 快照
	res, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[0],
		UserID: 501,
	})
	if err != nil {
		t.Fatalf("member API plan Redeem failed: %v", err)
	}
	if res.OrderKind != redemptioncontract.OrderKindAPIPlan || f.prechecker.planCalls.Load() != 1 {
		t.Fatalf("unexpected api plan redeem: res=%+v planCalls=%d", res, f.prechecker.planCalls.Load())
	}
	order, err := f.orderStore.GetByOrderNoAndUser(res.OrderNo, 501)
	if err != nil || order == nil || len(order.Items) != 1 {
		t.Fatalf("failed to load api plan order: %+v err=%v", order, err)
	}
	snap := order.Items[0].SKUSnapshotJSON
	if snap["api_plan"] != true || snap["plan_checkout_connection_id"] != "9" || snap["plan_checkout_upstream_sku_id"] != "99" {
		t.Fatalf("missing frozen plan checkout snapshot: %+v", snap)
	}
}

func TestPreviewMaskingLookupAndReservationRollback(t *testing.T) {
	f := newRedemptionFixture(t)
	prodID, skuID := f.seedRechargeProduct(t)

	// 预检不存在和礼品卡 NTGC
	if _, err := f.svc.Preview("NTGC-8F2K-7M3X-9Q4P", 0); !errors.Is(err, redemptioncontract.ErrCodeIsGiftCard) {
		t.Fatalf("expected ErrCodeIsGiftCard, got %v", err)
	}
	if _, err := f.svc.Preview("NTCD-AAAA-BBBB-CCCC", 0); !errors.Is(err, redemptioncontract.ErrInvalidOrUnavailable) {
		t.Fatalf("expected ErrInvalidOrUnavailable, got %v", err)
	}

	gen, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID:          prodID,
		SKUID:              skuID,
		Quantity:           3,
		PaymentEnvironment: "live",
	})
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	redeemedRes, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[0],
		UserID: 42,
	})
	if err != nil {
		t.Fatalf("Redeem failed: %v", err)
	}
	_, _ = f.svc.VoidVoucher(gen.Vouchers[1].ID, "已作废")

	// 本人预览已核销卡密可见 resume_path；非本人/游客仅见脱敏订单号，绝不泄露完整订单号或邮箱
	selfPreview, err := f.svc.Preview(gen.Codes[0], 42)
	if err != nil || !selfPreview.CanResumeOrder || selfPreview.ResumePath != "/me/orders/"+redeemedRes.OrderNo || selfPreview.OrderNoMasked == redeemedRes.OrderNo {
		t.Fatalf("unexpected self preview: %+v err=%v", selfPreview, err)
	}
	otherPreview, err := f.svc.Preview(gen.Codes[0], 99)
	if err != nil || !otherPreview.CanResumeOrder || otherPreview.ResumePath != "" || otherPreview.OrderNoMasked == "" {
		t.Fatalf("unexpected other-user preview: %+v err=%v", otherPreview, err)
	}

	// Lookup 批量查卡上限与脱敏统计
	tooMany := make([]string, 11)
	for i := range tooMany {
		tooMany[i] = gen.Codes[2]
	}
	if _, err := f.svc.Lookup(tooMany); !errors.Is(err, redemptioncontract.ErrLookupLimitExceeded) {
		t.Fatalf("expected ErrLookupLimitExceeded, got %v", err)
	}
	lookupRes, err := f.svc.Lookup([]string{
		gen.Codes[0],
		gen.Codes[1],
		gen.Codes[2],
		"NTGC-8F2K-7M3X-9Q4P",
		"BAD-CODE",
	})
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	if lookupRes.Summary.Total != 5 || lookupRes.Summary.Redeemed != 1 || lookupRes.Summary.Voided != 1 ||
		lookupRes.Summary.Unused != 1 || lookupRes.Summary.GiftCard != 1 || lookupRes.Summary.Invalid != 1 {
		t.Fatalf("unexpected lookup summary: %+v", lookupRes.Summary)
	}
	if lookupRes.Items[0].OrderNoMasked == redeemedRes.OrderNo || !strings.Contains(lookupRes.Items[0].OrderNoMasked, "****") {
		t.Fatalf("lookup leaked full order_no: %q", lookupRes.Items[0].OrderNoMasked)
	}

	// 上游预检失败时卡密保持 unused
	f.prechecker.fulfillmentErr = errors.New("upstream unavailable")
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[2],
		UserID: 42,
	}); !errors.Is(err, redemptioncontract.ErrProductUnavailable) {
		t.Fatalf("expected ErrProductUnavailable on precheck failure, got %v", err)
	}
	f.prechecker.fulfillmentErr = nil

	// 稀缺预留失败时，两阶段锁必须回滚释放为 unused，随后预留恢复后可正常核销
	if err := f.db.Model(&productdomain.ProductSKU{}).Where("id = ?", skuID).Update("requires_reservation", true).Error; err != nil {
		t.Fatalf("enable requires_reservation: %v", err)
	}
	f.reservations.err = errors.New("scarce hold failed")
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[2],
		UserID: 42,
	}); !errors.Is(err, redemptioncontract.ErrStockInsufficient) {
		t.Fatalf("expected ErrStockInsufficient on reservation failure, got %v", err)
	}
	vAfterRollback, err := f.store.GetVoucherByCodeHash(redemptiondomain.HashCode(gen.Codes[2]))
	if err != nil || vAfterRollback == nil || vAfterRollback.Status != redemptiondomain.VoucherStatusUnused || vAfterRollback.OrderID != nil {
		t.Fatalf("expected voucher cleanly rolled back to unused, got %+v err=%v", vAfterRollback, err)
	}

	f.reservations.err = nil
	resAfterRecovery, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   gen.Codes[2],
		UserID: 42,
	})
	if err != nil || resAfterRecovery.OrderNo == "" {
		t.Fatalf("expected redemption to succeed once reservation recovers, got res=%+v err=%v", resAfterRecovery, err)
	}
}

func TestRedeemLocalAutoAndManualStockPaths(t *testing.T) {
	f := newRedemptionFixture(t)
	cat := &categorydomain.Category{
		Slug:     "local-goods",
		NameJSON: jsonmap.JSON{"zh-CN": "本地商品"},
		IsActive: true,
	}
	if err := f.db.Create(cat).Error; err != nil {
		t.Fatalf("seed category: %v", err)
	}

	// 1. 本地 auto 自动发卡商品：无库存拒绝且不消耗卡密；补库存后预留卡密并派发自动发货
	autoProd := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "local-auto-key",
		TitleJSON:       jsonmap.JSON{"zh-CN": "自动发卡激活码"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("29.90")),
		PurchaseType:    constants.ProductPurchaseGuest,
		FulfillmentType: constants.FulfillmentTypeAuto,
		IsActive:        true,
	}
	if err := f.db.Create(autoProd).Error; err != nil {
		t.Fatalf("seed auto product: %v", err)
	}
	autoSKU := &productdomain.ProductSKU{
		ProductID:   autoProd.ID,
		SKUCode:     "AUTO-1",
		PriceAmount: money.FromDecimal(decimal.RequireFromString("29.90")),
		IsActive:    true,
	}
	if err := f.db.Create(autoSKU).Error; err != nil {
		t.Fatalf("seed auto sku: %v", err)
	}
	autoGen, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID:          autoProd.ID,
		SKUID:              autoSKU.ID,
		Quantity:           1,
		PaymentEnvironment: "live",
	})
	if err != nil {
		t.Fatalf("generate auto voucher: %v", err)
	}
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   autoGen.Codes[0],
		UserID: 7,
	}); !errors.Is(err, redemptioncontract.ErrStockInsufficient) {
		t.Fatalf("expected ErrStockInsufficient without auto card secrets, got %v", err)
	}
	vAfterEmpty, _ := f.store.GetVoucherByCodeHash(redemptiondomain.HashCode(autoGen.Codes[0]))
	if vAfterEmpty == nil || vAfterEmpty.Status != redemptiondomain.VoucherStatusUnused {
		t.Fatalf("voucher must remain unused when auto stock insufficient: %+v", vAfterEmpty)
	}

	secret := &cardsecretdomain.Secret{
		ProductID: autoProd.ID,
		SKUID:     autoSKU.ID,
		Secret:    "LOCAL-KEY-001",
		Status:    cardsecretdomain.StatusAvailable,
	}
	if err := f.db.Create(secret).Error; err != nil {
		t.Fatalf("seed card secret: %v", err)
	}
	autoRes, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   autoGen.Codes[0],
		UserID: 7,
	})
	if err != nil || autoRes.OrderNo == "" || autoRes.OrderKind != "card_secret" {
		t.Fatalf("auto redeem failed: res=%+v err=%v", autoRes, err)
	}
	var reservedSecret cardsecretdomain.Secret
	if err := f.db.First(&reservedSecret, secret.ID).Error; err != nil {
		t.Fatalf("reload secret: %v", err)
	}
	if reservedSecret.Status != cardsecretdomain.StatusReserved || reservedSecret.OrderID == nil || *reservedSecret.OrderID == 0 {
		t.Fatalf("expected card secret reserved for order, got %+v", reservedSecret)
	}
	f.dispatcher.mu.Lock()
	autoDispatched := len(f.dispatcher.autoOrderIDs)
	f.dispatcher.mu.Unlock()
	if autoDispatched != 1 {
		t.Fatalf("expected 1 auto fulfillment dispatch, got %d", autoDispatched)
	}

	// 2. 本地 manual 有限库存商品：库存 1 时仅允许核销 1 张，第 2 张因库存不足被拒且保持 unused
	manualProd := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "local-manual-service",
		TitleJSON:       jsonmap.JSON{"zh-CN": "人工代办服务"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("99.00")),
		PurchaseType:    constants.ProductPurchaseGuest,
		FulfillmentType: constants.FulfillmentTypeManual,
		IsActive:        true,
	}
	if err := f.db.Create(manualProd).Error; err != nil {
		t.Fatalf("seed manual product: %v", err)
	}
	manualSKU := &productdomain.ProductSKU{
		ProductID:        manualProd.ID,
		SKUCode:          "MANUAL-1",
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("99.00")),
		ManualStockTotal: 1,
		IsActive:         true,
	}
	if err := f.db.Create(manualSKU).Error; err != nil {
		t.Fatalf("seed manual sku: %v", err)
	}
	manualGen, err := f.svc.Generate(redemptioncontract.GenerateInput{
		ProductID:          manualProd.ID,
		SKUID:              manualSKU.ID,
		Quantity:           2,
		PaymentEnvironment: "live",
	})
	if err != nil {
		t.Fatalf("generate manual vouchers: %v", err)
	}
	manualRes, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   manualGen.Codes[0],
		UserID: 7,
	})
	if err != nil || manualRes.OrderKind != "manual" {
		t.Fatalf("first manual redeem failed: res=%+v err=%v", manualRes, err)
	}
	var updatedSKU productdomain.ProductSKU
	if err := f.db.First(&updatedSKU, manualSKU.ID).Error; err != nil {
		t.Fatalf("reload manual sku: %v", err)
	}
	if updatedSKU.ManualStockSold != 1 || updatedSKU.ManualStockLocked != 0 {
		t.Fatalf("expected manual_stock_sold=1 locked=0, got sold=%d locked=%d", updatedSKU.ManualStockSold, updatedSKU.ManualStockLocked)
	}
	if _, err := f.svc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   manualGen.Codes[1],
		UserID: 7,
	}); !errors.Is(err, redemptioncontract.ErrStockInsufficient) {
		t.Fatalf("expected ErrStockInsufficient for second manual redeem, got %v", err)
	}
	v2, _ := f.store.GetVoucherByCodeHash(redemptiondomain.HashCode(manualGen.Codes[1]))
	if v2 == nil || v2.Status != redemptiondomain.VoucherStatusUnused {
		t.Fatalf("second manual voucher must stay unused when out of stock: %+v", v2)
	}
}

package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	cardsecretgormstore "github.com/dujiao-next/internal/modules/cardsecret/infrastructure/gormstore"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	mappinggormstore "github.com/dujiao-next/internal/modules/catalog/mapping/infrastructure/gormstore"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type bindTestUoW struct {
	products    *productgormstore.ProductStore
	skus        *productgormstore.SKUStore
	mappings    *mappinggormstore.MappingStore
	skuMappings *mappinggormstore.SKUMappingStore
}

func (u *bindTestUoW) WithinTransaction(fn func(mappingcontract.ImportRepositories) error) error {
	return u.products.Transaction(func(tx *gorm.DB) error {
		return fn(mappingcontract.ImportRepositories{
			Products:    u.products.BindTx(tx),
			SKUs:        u.skus.BindTx(tx),
			Mappings:    u.mappings.BindTx(tx),
			SKUMappings: u.skuMappings.BindTx(tx),
		})
	})
}

func (u *bindTestUoW) WithinBindTransaction(fn func(mappingcontract.BindRepositories) error) error {
	return u.products.Transaction(func(tx *gorm.DB) error {
		return fn(mappingcontract.BindRepositories{
			Products:    u.products.BindTx(tx),
			SKUs:        u.skus.BindTx(tx),
			Mappings:    u.mappings.BindTx(tx),
			SKUMappings: u.skuMappings.BindTx(tx),
		})
	})
}

type bindTestAdapter struct {
	upstream.Adapter
	products              map[uint]*upstream.UpstreamProduct
	lastIncludeInactive   bool
	getProductWithOptCall int
}

func (a *bindTestAdapter) GetProduct(_ context.Context, productID uint) (*upstream.UpstreamProduct, error) {
	p, ok := a.products[productID]
	if !ok {
		return nil, upstream.ErrUpstreamProductDeleted
	}
	copied := *p
	return &copied, nil
}

func (a *bindTestAdapter) GetProductWithOpts(_ context.Context, productID uint, opts upstream.GetProductOpts) (*upstream.UpstreamProduct, error) {
	a.getProductWithOptCall++
	a.lastIncludeInactive = opts.IncludeInactive
	p, ok := a.products[productID]
	if !ok {
		return nil, upstream.ErrUpstreamProductDeleted
	}
	if !opts.IncludeInactive && !p.IsActive {
		return nil, upstream.ErrUpstreamProductUnavailable
	}
	copied := *p
	return &copied, nil
}

func (a *bindTestAdapter) SubscriptionCredentialURL() (string, error) {
	return "https://glue.example.test/api/authorization/v1/credential", nil
}

type bindTestConnections struct {
	conns   map[uint]*siteconnectiondomain.Connection
	adapter upstream.Adapter
}

func (c *bindTestConnections) GetByID(id uint) (*siteconnectiondomain.Connection, error) {
	return c.conns[id], nil
}

func (c *bindTestConnections) GetAdapter(_ *siteconnectiondomain.Connection) (upstream.Adapter, error) {
	return c.adapter, nil
}

type bindTestFixture struct {
	db          *gorm.DB
	svc         *Service
	adapter     *bindTestAdapter
	connections *bindTestConnections
	categoryID  uint
	connID      uint
}

func setupBindTestFixture(t *testing.T) *bindTestFixture {
	t.Helper()
	dsn := fmt.Sprintf("file:mapping_bind_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql.DB: %v", err)
	}
	// 严格模拟生产 SQLite MaxOpenConns=1，第一时间暴露任何事务自锁。
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&cardsecretdomain.Secret{},
		&cardsecretdomain.Batch{},
		&siteconnectiondomain.Connection{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	cat := categorydomain.Category{
		Slug:     "ai-recharge",
		NameJSON: jsonmap.JSON{"zh-CN": "AI 代充"},
		IsActive: true,
	}
	if err := db.Create(&cat).Error; err != nil {
		t.Fatalf("seed category: %v", err)
	}

	conn := &siteconnectiondomain.Connection{
		ID:                 2,
		Name:               "ops-glue",
		BaseURL:            "https://glue.example.test",
		ApiKey:             "key",
		ApiSecret:          "secret",
		Protocol:           constants.ConnectionProtocolDujiaoNext,
		Status:             constants.ConnectionStatusActive,
		ExchangeRate:       decimal.NewFromFloat(7.2),
		PriceMarkupPercent: decimal.NewFromInt(20),
		PriceRoundingMode:  "none",
		AutoSyncPrice:      false,
	}
	adapter := &bindTestAdapter{products: map[uint]*upstream.UpstreamProduct{}}
	conns := &bindTestConnections{
		conns:   map[uint]*siteconnectiondomain.Connection{conn.ID: conn},
		adapter: adapter,
	}

	prodStore := productgormstore.NewProductStore(db)
	skuStore := productgormstore.NewSKUStore(db)
	mappingStore := mappinggormstore.NewMappingStore(db)
	skuMappingStore := mappinggormstore.NewSKUMappingStore(db)
	secretStore := cardsecretgormstore.New(db)

	svc, err := NewService(Options{
		Mappings:    mappingStore,
		SKUMappings: skuMappingStore,
		Products:    prodStore,
		SKUs:        skuStore,
		Connections: conns,
		Media:       &recordingMediaRecorder{},
		Transactions: &bindTestUoW{
			products:    prodStore,
			skus:        skuStore,
			mappings:    mappingStore,
			skuMappings: skuMappingStore,
		},
	})
	if err != nil {
		t.Fatalf("new mapping service: %v", err)
	}
	svc.SetCardSecretStock(secretStore)

	return &bindTestFixture{
		db:          db,
		svc:         svc,
		adapter:     adapter,
		connections: conns,
		categoryID:  cat.ID,
		connID:      conn.ID,
	}
}

func seedLocalProductWithSKUs(t *testing.T, db *gorm.DB, catID uint, prod productdomain.Product, skus ...productdomain.ProductSKU) (*productdomain.Product, []productdomain.ProductSKU) {
	t.Helper()
	prod.CategoryID = catID
	if err := db.Create(&prod).Error; err != nil {
		t.Fatalf("seed product: %v", err)
	}
	createdSKUs := make([]productdomain.ProductSKU, 0, len(skus))
	for _, s := range skus {
		s.ProductID = prod.ID
		if err := db.Create(&s).Error; err != nil {
			t.Fatalf("seed sku %s: %v", s.SKUCode, err)
		}
		createdSKUs = append(createdSKUs, s)
	}
	return &prod, createdSKUs
}

func TestBindLocalProductPreservesMetadataAndProtectsOrderSnapshots(t *testing.T) {
	fx := setupBindTestFixture(t)

	origProd, origSKUs := seedLocalProductWithSKUs(t, fx.db, fx.categoryID,
		productdomain.Product{
			Slug:             "gemini-plus-topup",
			TitleJSON:        jsonmap.JSON{"zh-CN": "Gemini Plus 官方代充"},
			DescriptionJSON:  jsonmap.JSON{"zh-CN": "本地精修中文文案"},
			PriceAmount:      money.FromDecimal(decimal.NewFromInt(148)),
			CostPriceAmount:  money.FromDecimal(decimal.NewFromInt(98)),
			PurchaseType:     constants.ProductPurchaseMember,
			FulfillmentType:  constants.FulfillmentTypeManual,
			ManualStockTotal: 10,
			IsActive:         true,
		},
		productdomain.ProductSKU{
			SKUCode:           "GEMINI-PLUS-1M",
			PriceAmount:       money.FromDecimal(decimal.NewFromInt(148)),
			CostPriceAmount:   money.FromDecimal(decimal.NewFromInt(98)),
			ManualStockTotal:  10,
			ManualStockLocked: 2, // 模拟在途待付款订单占用的手动库存
			IsActive:          true,
		},
	)

	// 模拟历史已完成订单项与在途待付款订单项快照（下单时冻结）
	histOrder := orderdomain.Order{OrderNo: "ORD-HIST-1", Status: constants.OrderStatusCompleted, Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(148))}
	pendingOrder := orderdomain.Order{OrderNo: "ORD-PEND-1", Status: constants.OrderStatusPendingPayment, Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(296))}
	if err := fx.db.Create(&histOrder).Error; err != nil {
		t.Fatalf("seed hist order: %v", err)
	}
	if err := fx.db.Create(&pendingOrder).Error; err != nil {
		t.Fatalf("seed pending order: %v", err)
	}
	histItem := orderdomain.OrderItem{
		OrderID:         histOrder.ID,
		ProductID:       origProd.ID,
		SKUID:           origSKUs[0].ID,
		TitleJSON:       origProd.TitleJSON,
		SKUSnapshotJSON: jsonmap.JSON{"sku_id": origSKUs[0].ID, "sku_code": "GEMINI-PLUS-1M"},
		FulfillmentType: constants.FulfillmentTypeManual,
		Quantity:        1,
		UnitPrice:       origProd.PriceAmount,
		TotalPrice:      origProd.PriceAmount,
	}
	pendingItem := orderdomain.OrderItem{
		OrderID:         pendingOrder.ID,
		ProductID:       origProd.ID,
		SKUID:           origSKUs[0].ID,
		TitleJSON:       origProd.TitleJSON,
		SKUSnapshotJSON: jsonmap.JSON{"sku_id": origSKUs[0].ID, "sku_code": "GEMINI-PLUS-1M"},
		FulfillmentType: constants.FulfillmentTypeManual,
		Quantity:        2,
		UnitPrice:       origProd.PriceAmount,
		TotalPrice:      money.FromDecimal(decimal.NewFromInt(296)),
	}
	if err := fx.db.Create(&histItem).Error; err != nil {
		t.Fatalf("seed hist item: %v", err)
	}
	if err := fx.db.Create(&pendingItem).Error; err != nil {
		t.Fatalf("seed pending item: %v", err)
	}

	hash := strings.Repeat("a", 64)
	requireAuth := false
	fx.adapter.products[2000001] = &upstream.UpstreamProduct{
		ID:                         2000001,
		CategoryID:                 3,
		Slug:                       "upstream-gemini-slug-should-not-overwrite",
		Title:                      jsonmap.JSON{"zh-CN": "上游英文原标题"},
		Description:                jsonmap.JSON{"zh-CN": "上游描述不应覆盖"},
		PriceAmount:                "20.00",
		Currency:                   "USD",
		FulfillmentType:            constants.FulfillmentTypeAuto,
		IsActive:                   true,
		OrderAuthorizationRequired: &requireAuth,
		ReservationPolicyDeclared:  true,
		ManualFormSchema:           jsonmap.JSON{"fields": []any{map[string]any{"key": "google_email", "label": "Google 邮箱", "required": true}}},
		EntitlementContract: jsonmap.ExactJSON{
			"version": 1,
			"kind":    "recharge",
			"subscription_contract": map[string]any{
				"version":        1,
				"platform":       "gemini",
				"route":          "policy_routed",
				"route_version":  1,
				"plan":           "plus-monthly",
				"period":         "month",
				"renewal_policy": "single_cycle",
				"budget_minor":   "2000",
				"currency":       "USD",
			},
		},
		EntitlementContractHash: hash,
		SKUs: []upstream.UpstreamSKU{{
			ID:                        2000001,
			SKUCode:                   "recharge-1",
			PriceAmount:               "20.00",
			StockQuantity:             -1,
			IsActive:                  true,
			ReservationPolicyDeclared: true,
		}},
	}

	res, err := fx.svc.BindLocalProduct(origProd.ID, BindLocalProductInput{
		ConnectionID:      fx.connID,
		UpstreamProductID: 2000001,
		SKUBindings:       []SKUBindingInput{{LocalSKUID: origSKUs[0].ID, UpstreamSKUID: 2000001}},
	})
	if err != nil {
		t.Fatalf("BindLocalProduct failed: %v", err)
	}
	if !fx.adapter.lastIncludeInactive {
		t.Fatalf("expected BindLocalProduct to request include_inactive=true")
	}
	if res.MappingID == 0 || res.EntitlementContractKind != "recharge" || res.EntitlementContractHash != hash {
		t.Fatalf("unexpected bind result: %+v", res)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "2 件待付款订单占用的手动库存") {
		t.Fatalf("expected manual_stock_locked warning, got %v", res.Warnings)
	}

	// 验证本地商品原地更新，关键展示/定价/标识字段 100% 保留
	var gotProd productdomain.Product
	if err := fx.db.First(&gotProd, origProd.ID).Error; err != nil {
		t.Fatalf("reload product: %v", err)
	}
	if gotProd.ID != origProd.ID ||
		gotProd.Slug != "gemini-plus-topup" ||
		gotProd.TitleJSON["zh-CN"] != "Gemini Plus 官方代充" ||
		gotProd.DescriptionJSON["zh-CN"] != "本地精修中文文案" ||
		gotProd.PriceAmount.String() != "148.00" ||
		gotProd.CostPriceAmount.String() != "98.00" ||
		gotProd.CategoryID != fx.categoryID ||
		!gotProd.IsActive {
		t.Fatalf("local product identity/price/content/active must be preserved: %+v", gotProd)
	}
	if gotProd.FulfillmentType != constants.FulfillmentTypeUpstream || !gotProd.IsMapped || gotProd.MaxPurchaseQuantity != 1 {
		t.Fatalf("expected upstream+mapped+max_qty=1, got %+v", gotProd)
	}
	if len(gotProd.ManualFormSchemaJSON) == 0 {
		t.Fatalf("expected manual_form_schema_json synced from upstream")
	}

	// 验证 SKU 写入契约与预留元数据且保留售价
	var gotSKU productdomain.ProductSKU
	if err := fx.db.First(&gotSKU, origSKUs[0].ID).Error; err != nil {
		t.Fatalf("reload sku: %v", err)
	}
	if gotSKU.PriceAmount.String() != "148.00" || gotSKU.EntitlementContractHash != hash || gotSKU.EntitlementContractJSON["kind"] != "recharge" || !gotSKU.ReservationPolicyKnown {
		t.Fatalf("unexpected bound sku: %+v", gotSKU)
	}

	// 验证新订单走 Glue 上游预检直接通过（非 OpenAI + policy_routed）
	onlineOnly, err := fx.svc.CheckFulfillmentCheckout(origSKUs[0].ID, "recharge", hash)
	if err != nil || onlineOnly {
		t.Fatalf("expected new order checkout to pass Glue verification, got onlineOnly=%v err=%v", onlineOnly, err)
	}

	// 验证历史已完成与在途待付款订单项快照完全未受影响
	var reloadHist, reloadPend orderdomain.OrderItem
	if err := fx.db.First(&reloadHist, histItem.ID).Error; err != nil {
		t.Fatalf("reload hist item: %v", err)
	}
	if err := fx.db.First(&reloadPend, pendingItem.ID).Error; err != nil {
		t.Fatalf("reload pending item: %v", err)
	}
	if reloadHist.FulfillmentType != constants.FulfillmentTypeManual || reloadPend.FulfillmentType != constants.FulfillmentTypeManual {
		t.Fatalf("existing order item snapshots must remain manual: hist=%q pend=%q", reloadHist.FulfillmentType, reloadPend.FulfillmentType)
	}
	if _, leaked := reloadPend.SKUSnapshotJSON["entitlement_contract"]; leaked {
		t.Fatalf("existing pending order item snapshot must not be mutated: %+v", reloadPend.SKUSnapshotJSON)
	}
}

func TestBindUnbindRebindCycleClearsContractsAndAvoidsSoftDeleteUniqueConflict(t *testing.T) {
	fx := setupBindTestFixture(t)

	prod, skus := seedLocalProductWithSKUs(t, fx.db, fx.categoryID,
		productdomain.Product{
			Slug:             "asset-chatgpt-team",
			TitleJSON:        jsonmap.JSON{"zh-CN": "ChatGPT 成品号"},
			PriceAmount:      money.FromDecimal(decimal.NewFromInt(120)),
			FulfillmentType:  constants.FulfillmentTypeManual,
			ManualStockTotal: 5,
			IsActive:         true,
		},
		productdomain.ProductSKU{
			SKUCode:          "ASSET-TEAM-30D",
			PriceAmount:      money.FromDecimal(decimal.NewFromInt(120)),
			ManualStockTotal: 5,
			IsActive:         true,
		},
	)

	hash1 := strings.Repeat("1", 64)
	fx.adapter.products[3000001] = &upstream.UpstreamProduct{
		ID:                        3000001,
		CategoryID:                4,
		FulfillmentType:           constants.FulfillmentTypeAuto,
		IsActive:                  true,
		RequiresReservation:       true,
		ReservationPolicyDeclared: true,
		ReservationContract:       reservationContract(),
		EntitlementContract:       jsonmap.ExactJSON{"version": 1, "kind": "asset"},
		EntitlementContractHash:   hash1,
		SKUs: []upstream.UpstreamSKU{{
			ID:                        3000001,
			SKUCode:                   "ASSET-TEAM-30D",
			PriceAmount:               "15.00",
			StockQuantity:             4,
			IsActive:                  true,
			RequiresReservation:       true,
			ReservationPolicyDeclared: true,
			ReservationContract:       reservationContract(),
		}},
	}

	// 1. 首次绑定
	bind1, err := fx.svc.BindLocalProduct(prod.ID, BindLocalProductInput{
		ConnectionID:      fx.connID,
		UpstreamProductID: 3000001,
	})
	if err != nil {
		t.Fatalf("first bind failed: %v", err)
	}

	// 2. 原地解绑（保持上架、保持原手动库存）
	keepActive := true
	keepStock := -1
	unbindRes, err := fx.svc.UnbindLocalProduct(prod.ID, UnbindLocalProductInput{
		TargetFulfillmentType: constants.FulfillmentTypeManual,
		KeepActive:            &keepActive,
		ManualStockTotal:      &keepStock,
	})
	if err != nil {
		t.Fatalf("unbind failed: %v", err)
	}
	if !unbindRes.Unbound || !unbindRes.WasMapped || unbindRes.ClearedMappingID != bind1.MappingID || unbindRes.ClearedSKUCount != 1 {
		t.Fatalf("unexpected unbind result: %+v", unbindRes)
	}

	// 校验产品与 SKU 上游契约和 reservation_* 已全部彻底清空
	var afterUnbindProd productdomain.Product
	if err := fx.db.First(&afterUnbindProd, prod.ID).Error; err != nil {
		t.Fatalf("reload product: %v", err)
	}
	if afterUnbindProd.IsMapped || afterUnbindProd.FulfillmentType != constants.FulfillmentTypeManual || !afterUnbindProd.IsActive || afterUnbindProd.ManualStockTotal != 5 {
		t.Fatalf("unexpected product state after unbind: %+v", afterUnbindProd)
	}
	var afterUnbindSKU productdomain.ProductSKU
	if err := fx.db.First(&afterUnbindSKU, skus[0].ID).Error; err != nil {
		t.Fatalf("reload sku: %v", err)
	}
	if len(afterUnbindSKU.EntitlementContractJSON) != 0 ||
		afterUnbindSKU.EntitlementContractHash != "" ||
		afterUnbindSKU.RequiresReservation ||
		afterUnbindSKU.ReservationPolicyKnown ||
		len(afterUnbindSKU.ReservationContractJSON) != 0 ||
		afterUnbindSKU.ReservationConnectionID != 0 ||
		afterUnbindSKU.ReservationUpstreamSKUID != 0 {
		t.Fatalf("expected all upstream contract and reservation fields cleared, got %+v", afterUnbindSKU)
	}

	// 3. 再次绑定新上游标品（验证软删后复活/重建无唯一键冲突，且旧 sku_mappings 不残留）
	hash2 := strings.Repeat("2", 64)
	fx.adapter.products[3000002] = &upstream.UpstreamProduct{
		ID:                        3000002,
		CategoryID:                4,
		FulfillmentType:           constants.FulfillmentTypeAuto,
		IsActive:                  true,
		ReservationPolicyDeclared: true,
		EntitlementContract:       jsonmap.ExactJSON{"version": 1, "kind": "asset"},
		EntitlementContractHash:   hash2,
		SKUs: []upstream.UpstreamSKU{{
			ID:                        3000002,
			SKUCode:                   "ASSET-TEAM-30D-V2",
			PriceAmount:               "18.00",
			StockQuantity:             0,
			IsActive:                  true,
			ReservationPolicyDeclared: true,
		}},
	}
	bind2, err := fx.svc.BindLocalProduct(prod.ID, BindLocalProductInput{
		ConnectionID:      fx.connID,
		UpstreamProductID: 3000002,
	})
	if err != nil {
		t.Fatalf("rebind after soft-delete failed: %v", err)
	}
	if bind2.UpstreamProductID != 3000002 || bind2.EntitlementContractHash != hash2 {
		t.Fatalf("unexpected rebind result: %+v", bind2)
	}

	var activeSKUMappings []mappingdomain.SKUMapping
	if err := fx.db.Where("deleted_at IS NULL AND product_mapping_id = ?", bind2.MappingID).Find(&activeSKUMappings).Error; err != nil {
		t.Fatalf("query active sku mappings: %v", err)
	}
	if len(activeSKUMappings) != 1 || activeSKUMappings[0].UpstreamSKUID != 3000002 {
		t.Fatalf("expected exactly 1 active sku mapping for 3000002, got %+v", activeSKUMappings)
	}
}

func TestBindLocalProductBlocksUnusedCardSecretsUnlessForced(t *testing.T) {
	fx := setupBindTestFixture(t)

	prod, skus := seedLocalProductWithSKUs(t, fx.db, fx.categoryID,
		productdomain.Product{
			Slug:            "auto-cdk-product",
			TitleJSON:       jsonmap.JSON{"zh-CN": "老自动卡密商品"},
			PriceAmount:     money.FromDecimal(decimal.NewFromInt(50)),
			FulfillmentType: constants.FulfillmentTypeAuto,
			IsActive:        true,
		},
		productdomain.ProductSKU{
			SKUCode:     "CDK-1",
			PriceAmount: money.FromDecimal(decimal.NewFromInt(50)),
			IsActive:    true,
		},
	)

	// 写入 2 张可用 + 1 张预占 + 1 张已用卡密 → 未用卡密应为 3
	for _, secret := range []cardsecretdomain.Secret{
		{ProductID: prod.ID, SKUID: skus[0].ID, Secret: "K1", Status: cardsecretdomain.StatusAvailable},
		{ProductID: prod.ID, SKUID: skus[0].ID, Secret: "K2", Status: cardsecretdomain.StatusAvailable},
		{ProductID: prod.ID, SKUID: skus[0].ID, Secret: "K3", Status: cardsecretdomain.StatusReserved},
		{ProductID: prod.ID, SKUID: skus[0].ID, Secret: "K4", Status: cardsecretdomain.StatusUsed},
	} {
		if err := fx.db.Create(&secret).Error; err != nil {
			t.Fatalf("seed card secret: %v", err)
		}
	}

	fx.adapter.products[1000001] = &upstream.UpstreamProduct{
		ID:                        1000001,
		CategoryID:                2,
		FulfillmentType:           constants.FulfillmentTypeAuto,
		IsActive:                  true,
		ReservationPolicyDeclared: true,
		EntitlementContract:       jsonmap.ExactJSON{"version": 1, "kind": "tokens"},
		EntitlementContractHash:   strings.Repeat("d", 64),
		SKUs: []upstream.UpstreamSKU{{
			ID:                        1000001,
			SKUCode:                   "tokens-1",
			PriceAmount:               "10.00",
			StockQuantity:             -1,
			IsActive:                  true,
			ReservationPolicyDeclared: true,
		}},
	}

	// 默认不传 force → 必须返回 BindConflictError 并带具体未使用数量
	_, err := fx.svc.BindLocalProduct(prod.ID, BindLocalProductInput{
		ConnectionID:      fx.connID,
		UpstreamProductID: 1000001,
	})
	var confErr *mappingcontract.BindConflictError
	if !errors.As(err, &confErr) || confErr.Code != "unused_card_secrets" {
		t.Fatalf("expected unused_card_secrets BindConflictError, got %v", err)
	}
	if gotCount, ok := confErr.Details["unused_card_secrets"].(int64); !ok || gotCount != 3 {
		t.Fatalf("expected unused_card_secrets=3 in details, got %+v", confErr.Details)
	}

	// 显式传 force_ignore_unused_secrets=true → 放行并返回 warning
	res, err := fx.svc.BindLocalProduct(prod.ID, BindLocalProductInput{
		ConnectionID:             fx.connID,
		UpstreamProductID:        1000001,
		ForceIgnoreUnusedSecrets: true,
	})
	if err != nil {
		t.Fatalf("forced bind should succeed, got %v", err)
	}
	if len(res.Warnings) == 0 || !strings.Contains(res.Warnings[0], "3 张本地未使用卡密") {
		t.Fatalf("expected warning about ignored card secrets, got %v", res.Warnings)
	}
}

func TestBindLocalProductRejectsMultipleActiveSKUsWithClearChineseMessage(t *testing.T) {
	fx := setupBindTestFixture(t)

	prod, skus := seedLocalProductWithSKUs(t, fx.db, fx.categoryID,
		productdomain.Product{
			Slug:            "multi-sku-product",
			TitleJSON:       jsonmap.JSON{"zh-CN": "多规格商品"},
			PriceAmount:     money.FromDecimal(decimal.NewFromInt(100)),
			FulfillmentType: constants.FulfillmentTypeManual,
			IsActive:        true,
		},
		productdomain.ProductSKU{SKUCode: "PLUS", PriceAmount: money.FromDecimal(decimal.NewFromInt(100)), IsActive: true},
		productdomain.ProductSKU{SKUCode: "PRO", PriceAmount: money.FromDecimal(decimal.NewFromInt(200)), IsActive: true},
	)

	_, err := fx.svc.BindLocalProduct(prod.ID, BindLocalProductInput{
		ConnectionID:      fx.connID,
		UpstreamProductID: 2000001,
	})
	var valErr *mappingcontract.BindValidationError
	if !errors.As(err, &valErr) || valErr.Code != "multiple_active_skus" {
		t.Fatalf("expected multiple_active_skus BindValidationError, got %v", err)
	}
	if !strings.Contains(valErr.Message, "1 个激活主 SKU") || !strings.Contains(valErr.Message, "拆分为独立商品") {
		t.Fatalf("expected clear Chinese guidance message, got %q", valErr.Message)
	}

	// 停用第二个 SKU 后，仅保留 1 个激活主 SKU → 允许绑定成功
	if err := fx.db.Model(&productdomain.ProductSKU{}).Where("id = ?", skus[1].ID).Update("is_active", false).Error; err != nil {
		t.Fatalf("deactivate second sku: %v", err)
	}
	fx.adapter.products[2000001] = &upstream.UpstreamProduct{
		ID:                        2000001,
		CategoryID:                3,
		FulfillmentType:           constants.FulfillmentTypeAuto,
		IsActive:                  true,
		ReservationPolicyDeclared: true,
		EntitlementContract:       jsonmap.ExactJSON{"version": 1, "kind": "recharge"},
		EntitlementContractHash:   strings.Repeat("e", 64),
		SKUs: []upstream.UpstreamSKU{{
			ID:                        2000001,
			SKUCode:                   "recharge-1",
			PriceAmount:               "20.00",
			StockQuantity:             -1,
			IsActive:                  true,
			ReservationPolicyDeclared: true,
		}},
	}
	if _, err := fx.svc.BindLocalProduct(prod.ID, BindLocalProductInput{
		ConnectionID:      fx.connID,
		UpstreamProductID: 2000001,
	}); err != nil {
		t.Fatalf("bind with single active sku should succeed, got %v", err)
	}
}

func TestSyncLocalProductKeepsZeroStockAssetActiveAndPreservesLocalPrice(t *testing.T) {
	fx := setupBindTestFixture(t)
	// 故意打开连接的 AutoSyncPrice，验证 SyncLocalProduct 默认 preserve_local_price=true 仍严锁本地售价
	fx.connections.conns[fx.connID].AutoSyncPrice = true

	prod, skus := seedLocalProductWithSKUs(t, fx.db, fx.categoryID,
		productdomain.Product{
			Slug:            "asset-zero-stock",
			TitleJSON:       jsonmap.JSON{"zh-CN": "成品账号（售罄保护测试）"},
			PriceAmount:     money.FromDecimal(decimal.NewFromInt(199)),
			CostPriceAmount: money.FromDecimal(decimal.NewFromInt(110)),
			FulfillmentType: constants.FulfillmentTypeManual,
			IsActive:        true,
		},
		productdomain.ProductSKU{
			SKUCode:         "ASSET-ZERO",
			PriceAmount:     money.FromDecimal(decimal.NewFromInt(199)),
			CostPriceAmount: money.FromDecimal(decimal.NewFromInt(110)),
			IsActive:        true,
		},
	)

	hash1 := strings.Repeat("5", 64)
	fx.adapter.products[3000010] = &upstream.UpstreamProduct{
		ID:                        3000010,
		CategoryID:                4,
		Title:                     jsonmap.JSON{"zh-CN": "Upstream Asset"},
		PriceAmount:               "10.00",
		FulfillmentType:           constants.FulfillmentTypeAuto,
		IsActive:                  true,
		ReservationPolicyDeclared: true,
		EntitlementContract:       jsonmap.ExactJSON{"version": 1, "kind": "asset"},
		EntitlementContractHash:   hash1,
		SKUs: []upstream.UpstreamSKU{{
			ID:                        3000010,
			SKUCode:                   "ASSET-ZERO",
			PriceAmount:               "10.00",
			StockQuantity:             3,
			IsActive:                  true,
			ReservationPolicyDeclared: true,
		}},
	}
	if _, err := fx.svc.BindLocalProduct(prod.ID, BindLocalProductInput{
		ConnectionID:      fx.connID,
		UpstreamProductID: 3000010,
	}); err != nil {
		t.Fatalf("bind failed: %v", err)
	}

	// 上游成品卖空：IsActive=true, StockQuantity=0，且更新契约哈希与表单 schema，价格也变了
	hash2 := strings.Repeat("6", 64)
	fx.adapter.products[3000010] = &upstream.UpstreamProduct{
		ID:                        3000010,
		CategoryID:                4,
		Title:                     jsonmap.JSON{"zh-CN": "Changed Upstream Title"},
		PriceAmount:               "5.00",
		FulfillmentType:           constants.FulfillmentTypeAuto,
		IsActive:                  true,
		ReservationPolicyDeclared: true,
		ManualFormSchema:          jsonmap.JSON{"fields": []any{map[string]any{"key": "note", "label": "备注"}}},
		EntitlementContract:       jsonmap.ExactJSON{"version": 1, "kind": "asset"},
		EntitlementContractHash:   hash2,
		SKUs: []upstream.UpstreamSKU{{
			ID:                        3000010,
			SKUCode:                   "ASSET-ZERO",
			PriceAmount:               "5.00",
			StockQuantity:             0,
			IsActive:                  true,
			ReservationPolicyDeclared: true,
		}},
	}

	syncRes, err := fx.svc.SyncLocalProduct(prod.ID, SyncLocalProductInput{})
	if err != nil {
		t.Fatalf("SyncLocalProduct failed: %v", err)
	}
	if syncRes.UpstreamStatus != mappingdomain.UpstreamStatusActive || syncRes.EntitlementContractHash != hash2 {
		t.Fatalf("unexpected sync result: %+v", syncRes)
	}

	var gotProd productdomain.Product
	if err := fx.db.First(&gotProd, prod.ID).Error; err != nil {
		t.Fatalf("reload product: %v", err)
	}
	if !gotProd.IsActive {
		t.Fatalf("0-stock active asset product must remain active (sold out), not deactivated")
	}
	if gotProd.PriceAmount.String() != "199.00" || gotProd.TitleJSON["zh-CN"] != "成品账号（售罄保护测试）" {
		t.Fatalf("SyncLocalProduct must preserve local price and title by default: %+v", gotProd)
	}
	if len(gotProd.ManualFormSchemaJSON) == 0 {
		t.Fatalf("expected manual_form_schema_json updated")
	}

	var gotSKU productdomain.ProductSKU
	if err := fx.db.First(&gotSKU, skus[0].ID).Error; err != nil {
		t.Fatalf("reload sku: %v", err)
	}
	if !gotSKU.IsActive || gotSKU.PriceAmount.String() != "199.00" || gotSKU.EntitlementContractHash != hash2 {
		t.Fatalf("unexpected synced sku: %+v", gotSKU)
	}

	var gotSM mappingdomain.SKUMapping
	if err := fx.db.Where("deleted_at IS NULL AND local_sku_id = ?", skus[0].ID).First(&gotSM).Error; err != nil {
		t.Fatalf("reload sku mapping: %v", err)
	}
	if !gotSM.UpstreamIsActive || gotSM.UpstreamStock != 0 {
		t.Fatalf("expected upstream_is_active=true & upstream_stock=0, got %+v", gotSM)
	}
}

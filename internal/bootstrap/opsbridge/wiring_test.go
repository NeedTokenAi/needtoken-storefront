package opsbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/app/container"
	catalogmappingbootstrap "github.com/dujiao-next/internal/bootstrap/catalogmapping"
	catalogproductbootstrap "github.com/dujiao-next/internal/bootstrap/catalogproduct"
	redemptionbootstrap "github.com/dujiao-next/internal/bootstrap/redemption"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	cardsecretgormstore "github.com/dujiao-next/internal/modules/cardsecret/infrastructure/gormstore"
	cartdomain "github.com/dujiao-next/internal/modules/cart/domain"
	cartgormstore "github.com/dujiao-next/internal/modules/cart/infrastructure/gormstore"
	categoryapp "github.com/dujiao-next/internal/modules/catalog/category/application"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	categorygormstore "github.com/dujiao-next/internal/modules/catalog/category/infrastructure/gormstore"
	mappingapp "github.com/dujiao-next/internal/modules/catalog/mapping/application"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	mappinggormstore "github.com/dujiao-next/internal/modules/catalog/mapping/infrastructure/gormstore"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	usergormstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	memberleveldomain "github.com/dujiao-next/internal/modules/memberlevel/domain"
	memberlevelgormstore "github.com/dujiao-next/internal/modules/memberlevel/infrastructure/gormstore"
	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	moincashadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/moincash"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptiondomain "github.com/dujiao-next/internal/modules/redemption/domain"
	redemptiongormstore "github.com/dujiao-next/internal/modules/redemption/infrastructure/gormstore"
	resellerapp "github.com/dujiao-next/internal/modules/reseller/application"
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	resellergormstore "github.com/dujiao-next/internal/modules/reseller/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingscontract "github.com/dujiao-next/internal/modules/settings/contract"
	settingsgormstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	siteconnectiongormstore "github.com/dujiao-next/internal/modules/siteconnection/infrastructure/gormstore"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func setupOpsBridgeTestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dsn := fmt.Sprintf("file:opsbridge_catalog_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	// Mirror production SQLite MaxOpenConns=1 to catch any transaction self-deadlock.
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&cardsecretdomain.Secret{},
		&cardsecretdomain.Batch{},
		&memberleveldomain.MemberLevelPrice{},
		&memberleveldomain.UserProductPrice{},
		&cartdomain.Item{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&paymentdomain.PaymentChannel{},
		&walletdomain.Transaction{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	catRepo := categorygormstore.NewCategoryStore(db)
	prodRepo := productgormstore.NewProductStore(db)
	skuRepo := productgormstore.NewSKUStore(db)
	cardSecretRepo := cardsecretgormstore.New(db)
	mappingRepo := mappinggormstore.NewMappingStore(db)
	skuMappingRepo := mappinggormstore.NewSKUMappingStore(db)
	orderStore := ordergormstore.New(db, "test-guest-secret-at-least-32-bytes")

	prodServices := catalogproductbootstrap.New(catalogproductbootstrap.Dependencies{
		Products:          prodRepo,
		SKUs:              skuRepo,
		CardSecrets:       cardSecretRepo,
		CardSecretBatches: cardsecretgormstore.NewBatch(db),
		Categories:        catRepo,
		MemberLevelPrices: memberlevelgormstore.NewPriceStore(db),
		UserPrices:        memberlevelgormstore.NewUserPriceStore(db),
		Carts:             cartgormstore.New(db),
		ProductMappings:   mappingRepo,
		Orders:            orderStore,
		PaymentChannels:   paymentgormstore.NewChannelStore(db),
	})

	c := &container.Container{
		OrderStore:          orderStore,
		CategoryRepo:        catRepo,
		CategoryService:     categoryapp.NewService(catRepo),
		ProductRepo:         prodRepo,
		ProductSKURepo:      skuRepo,
		ProductAdminService: prodServices.Admin,
		CardSecretRepo:      cardSecretRepo,
		ProductMappingRepo:  mappingRepo,
		SKUMappingRepo:      skuMappingRepo,
		WalletRepo:          walletgormstore.New(db),
	}

	h := NewHandler(c)
	r := gin.New()
	g := r.Group("/api/v1/channel/needtoken-ops")
	g.GET("/universal-gift-cards/claims/:claim_id", h.LookupUniversalGiftCardClaim)
	g.GET("/catalog/categories", h.Categories)
	g.POST("/catalog/categories", h.CreateCategory)
	g.PUT("/catalog/categories/:id", h.UpdateCategory)
	g.PATCH("/catalog/categories/:id", h.UpdateCategory)
	g.DELETE("/catalog/categories/:id", h.DeleteCategory)
	g.GET("/catalog/products", h.Products)
	g.POST("/catalog/products", h.CreateProduct)
	g.PATCH("/catalog/products/:id", h.UpdateProduct)
	g.DELETE("/catalog/products/:id", h.DeleteProduct)
	g.POST("/catalog/products/batch-delete", h.BatchDeleteProducts)
	g.POST("/catalog/products/:id/skus", h.CreateSKU)
	g.PATCH("/catalog/skus/:id", h.UpdateSKU)
	g.DELETE("/catalog/skus/:id", h.DeleteSKU)

	return r, db
}

func doOpsJSON(t *testing.T, r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestOpsBridgeCatalogCRUDAndSafeDeletesOnSQLite(t *testing.T) {
	r, db := setupOpsBridgeTestRouter(t)

	// 1. Create root category and second-level child category; reject third-level and missing parent.
	w := doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/catalog/categories", map[string]any{
		"parent_id":  0,
		"slug":       "ai-root",
		"name":       map[string]string{"zh-CN": "AI 服务", "en-US": "AI Services"},
		"icon":       "sparkles",
		"sort_order": 10,
		"is_active":  true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create root category: status=%d body=%s", w.Code, w.Body.String())
	}
	var rootResp struct {
		StatusCode int                  `json:"status_code"`
		Data       opscontract.Category `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rootResp)
	rootID := rootResp.Data.ID
	if rootID == 0 || rootResp.Data.Icon != "sparkles" {
		t.Fatalf("unexpected root category: %+v", rootResp.Data)
	}

	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/catalog/categories", map[string]any{
		"parent_id":  rootID,
		"slug":       "ai-child",
		"name":       map[string]string{"zh-CN": "API 套餐"},
		"sort_order": 5,
		"is_active":  false,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create child category: status=%d body=%s", w.Code, w.Body.String())
	}
	var childResp struct {
		Data opscontract.Category `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &childResp)
	childID := childResp.Data.ID
	if childID == 0 || childResp.Data.ParentID != rootID || childResp.Data.IsActive {
		t.Fatalf("unexpected child category: %+v", childResp.Data)
	}

	// Third-level category must fail with 400.
	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/catalog/categories", map[string]any{
		"parent_id": childID,
		"slug":      "ai-grandchild",
		"name":      map[string]string{"zh-CN": "三级非法"},
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("third-level category must return 400, got %d: %s", w.Code, w.Body.String())
	}

	// Missing parent must fail with 400.
	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/catalog/categories", map[string]any{
		"parent_id": 99999,
		"slug":      "orphan-child",
		"name":      map[string]string{"zh-CN": "孤儿分类"},
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("missing parent category must return 400, got %d: %s", w.Code, w.Body.String())
	}

	// 2. PUT full update + PATCH compatibility on category.
	w = doOpsJSON(t, r, http.MethodPut, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/categories/%d", childID), map[string]any{
		"parent_id":  rootID,
		"slug":       "ai-plans",
		"name":       map[string]string{"zh-CN": "API 订阅", "en-US": "API Plans"},
		"icon":       "zap",
		"sort_order": 20,
		"is_active":  true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("PUT category failed: status=%d body=%s", w.Code, w.Body.String())
	}
	_ = json.Unmarshal(w.Body.Bytes(), &childResp)
	if childResp.Data.Slug != "ai-plans" || childResp.Data.Icon != "zap" || !childResp.Data.IsActive || childResp.Data.SortOrder != 20 {
		t.Fatalf("unexpected PUT category result: %+v", childResp.Data)
	}

	w = doOpsJSON(t, r, http.MethodPatch, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/categories/%d", childID), map[string]any{
		"sort_order": 30,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH category failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// Deleting root category with children must return 409 + category_in_use.
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/categories/%d", rootID), nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("delete category with children must return 409, got %d: %s", w.Code, w.Body.String())
	}
	var errResp struct {
		ErrorCode string `json:"error_code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &errResp)
	if errResp.ErrorCode != "category_in_use" {
		t.Fatalf("expected error_code=category_in_use, got %+v (%s)", errResp, w.Body.String())
	}

	// 3. Bug fix: creating product under parent category (with children) must fail with 400.
	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/catalog/products", map[string]any{
		"category_id":      rootID,
		"slug":             "invalid-parent-prod",
		"title":            map[string]string{"zh-CN": "父分类商品"},
		"price_amount":     "20.00",
		"fulfillment_type": constants.FulfillmentTypeAuto,
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("product on parent category with children must fail 400, got %d: %s", w.Code, w.Body.String())
	}

	// Create auto-fulfillment product on leaf child category.
	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/catalog/products", map[string]any{
		"category_id":       childID,
		"slug":              "api-pack",
		"title":             map[string]string{"zh-CN": "API 额度包"},
		"price_amount":      "10.00",
		"cost_price_amount": "6.00",
		"fulfillment_type":  constants.FulfillmentTypeAuto,
		"sku_code":          "PACK-10",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create product: status=%d body=%s", w.Code, w.Body.String())
	}
	var prodResp struct {
		Data opscontract.Product `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &prodResp)
	prodID := prodResp.Data.ID
	sku1ID := prodResp.Data.SKUs[0].ID

	// Add second SKU at higher price (50.00).
	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d/skus", prodID), map[string]any{
		"sku_code":          "PACK-50",
		"price_amount":      "50.00",
		"cost_price_amount": "32.00",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create second sku: status=%d body=%s", w.Code, w.Body.String())
	}
	var sku2Resp struct {
		Data opscontract.ProductSKU `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &sku2Resp)
	sku2ID := sku2Resp.Data.ID

	// Bug fix: updating higher SKU to 55.00 must keep product price at lowest active SKU (10.00).
	w = doOpsJSON(t, r, http.MethodPatch, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/skus/%d", sku2ID), map[string]any{
		"price_amount": "55.00",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("patch sku2: status=%d body=%s", w.Code, w.Body.String())
	}
	var dbProd productdomain.Product
	if err := db.First(&dbProd, prodID).Error; err != nil {
		t.Fatalf("load product: %v", err)
	}
	if dbProd.PriceAmount.String() != "10.00" {
		t.Fatalf("expected product price_amount 10.00, got %s", dbProd.PriceAmount.String())
	}

	// Attach wholesale prices referencing both SKUs, and add available card secret to sku1.
	dbProd.WholesalePrices = productdomain.WholesalePriceTiers{
		{SKUID: sku1ID, SKUCode: "PACK-10", MinQuantity: 5, UnitPrice: money.FromDecimal(decimal.NewFromInt(8))},
		{SKUID: sku2ID, SKUCode: "PACK-50", MinQuantity: 5, UnitPrice: money.FromDecimal(decimal.NewFromInt(45))},
	}
	if err := db.Save(&dbProd).Error; err != nil {
		t.Fatalf("save wholesale prices: %v", err)
	}
	if err := db.Create(&cardsecretdomain.Secret{
		ProductID: prodID,
		SKUID:     sku1ID,
		Secret:    "CARD-AVAILABLE-1",
		Status:    cardsecretdomain.StatusAvailable,
	}).Error; err != nil {
		t.Fatalf("seed card secret: %v", err)
	}

	// Deleting product with stock must return 409 + product_has_stock.
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d", prodID), nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("delete product with stock must return 409, got %d: %s", w.Code, w.Body.String())
	}
	errResp.ErrorCode = ""
	_ = json.Unmarshal(w.Body.Bytes(), &errResp)
	if errResp.ErrorCode != "product_has_stock" {
		t.Fatalf("expected product_has_stock, got %q", errResp.ErrorCode)
	}

	// Deleting sku1 with available secret must return 409 + sku_has_card_secret_stock.
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/skus/%d", sku1ID), nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("delete sku with available secrets must return 409, got %d: %s", w.Code, w.Body.String())
	}
	errResp.ErrorCode = ""
	_ = json.Unmarshal(w.Body.Bytes(), &errResp)
	if errResp.ErrorCode != "sku_has_card_secret_stock" {
		t.Fatalf("expected sku_has_card_secret_stock, got %q", errResp.ErrorCode)
	}

	// Hard-delete sku2 (no card secrets): prunes wholesale price for sku2, keeps product price 10.00, allows reusing PACK-50 code.
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/skus/%d", sku2ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete sku2 failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var skuCount int64
	db.Unscoped().Model(&productdomain.ProductSKU{}).Where("id = ?", sku2ID).Count(&skuCount)
	if skuCount != 0 {
		t.Fatalf("sku2 must be hard-deleted, unscoped count=%d", skuCount)
	}
	if err := db.First(&dbProd, prodID).Error; err != nil {
		t.Fatalf("reload product: %v", err)
	}
	if len(dbProd.WholesalePrices) != 1 || dbProd.WholesalePrices[0].SKUID != sku1ID {
		t.Fatalf("wholesale tier for deleted sku2 not pruned: %+v", dbProd.WholesalePrices)
	}
	// Recreating PACK-50 succeeds without unique index collision because DeleteSKU hard-deletes.
	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d/skus", prodID), map[string]any{
		"sku_code":     "PACK-50",
		"price_amount": "48.00",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("recreate PACK-50 after hard delete failed: status=%d body=%s", w.Code, w.Body.String())
	}
	var recreatedSKU struct {
		Data opscontract.ProductSKU `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &recreatedSKU)
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/skus/%d", recreatedSKU.Data.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete recreated PACK-50 failed: status=%d body=%s", w.Code, w.Body.String())
	}

	// Mark card secret used and verify deleting last remaining active SKU returns 409 + product_requires_active_sku.
	db.Model(&cardsecretdomain.Secret{}).Where("product_id = ?", prodID).Update("status", cardsecretdomain.StatusUsed)
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/skus/%d", sku1ID), nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("delete last active sku must return 409, got %d: %s", w.Code, w.Body.String())
	}
	errResp.ErrorCode = ""
	_ = json.Unmarshal(w.Body.Bytes(), &errResp)
	if errResp.ErrorCode != "product_requires_active_sku" {
		t.Fatalf("expected product_requires_active_sku, got %q", errResp.ErrorCode)
	}

	// Create a second product with an order record to test product_has_order_record & batch delete.
	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/catalog/products", map[string]any{
		"category_id":  childID,
		"slug":         "ordered-prod",
		"title":        map[string]string{"zh-CN": "已成交商品"},
		"price_amount": "15.00",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("create ordered product: status=%d body=%s", w.Code, w.Body.String())
	}
	var orderedProdResp struct {
		Data opscontract.Product `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &orderedProdResp)
	orderedProdID := orderedProdResp.Data.ID
	if err := db.Create(&orderdomain.OrderItem{
		OrderID:   1,
		ProductID: orderedProdID,
		SKUID:     orderedProdResp.Data.SKUs[0].ID,
		TitleJSON: jsonmap.JSON{"zh-CN": "已成交商品"},
		Quantity:  1,
	}).Error; err != nil {
		t.Fatalf("seed order item: %v", err)
	}

	// Batch delete: prodID (now no available/reserved stock -> succeeds), orderedProdID (has order -> fails), 99999 (not found).
	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/catalog/products/batch-delete", map[string]any{
		"ids": []uint{prodID, orderedProdID, 99999},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("batch delete: status=%d body=%s", w.Code, w.Body.String())
	}
	var batchResp struct {
		Data opscontract.BatchDeleteResult `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &batchResp)
	if batchResp.Data.Total != 3 || batchResp.Data.Succeeded != 1 || batchResp.Data.Failed != 2 {
		t.Fatalf("unexpected batch delete result: %+v", batchResp.Data)
	}
	if batchResp.Data.Errors[0].Error != "product_has_order_record" || batchResp.Data.Errors[1].Error != "not_found" {
		t.Fatalf("unexpected batch delete errors: %+v", batchResp.Data.Errors)
	}

	// Deleting child category while orderedProdID still references it returns category_in_use; after deleting order item & product, child & root categories delete cleanly.
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/categories/%d", childID), nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("delete category with product must return 409, got %d: %s", w.Code, w.Body.String())
	}
	db.Where("product_id = ?", orderedProdID).Delete(&orderdomain.OrderItem{})
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d", orderedProdID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete product after clearing order item failed: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/categories/%d", childID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete empty child category failed: status=%d body=%s", w.Code, w.Body.String())
	}
	w = doOpsJSON(t, r, http.MethodDelete, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/categories/%d", rootID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("delete empty root category failed: status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestOpsBridgeLookupUniversalGiftCardClaim(t *testing.T) {
	r, db := setupOpsBridgeTestRouter(t)

	// 1. Missing claim returns HTTP 200 with found=false.
	w := doOpsJSON(t, r, http.MethodGet, "/api/v1/channel/needtoken-ops/universal-gift-cards/claims/sf_missing_1", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("lookup missing claim status=%d body=%s", w.Code, w.Body.String())
	}
	var missResp struct {
		StatusCode int                                      `json:"status_code"`
		Data       opscontract.UniversalGiftCardClaimStatus `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &missResp); err != nil {
		t.Fatalf("decode missing claim response: %v", err)
	}
	if missResp.StatusCode != 0 || missResp.Data.Found || missResp.Data.ClaimID != "sf_missing_1" {
		t.Fatalf("unexpected missing claim payload: %+v", missResp)
	}

	// 2. Existing wallet transaction referenced by universal_gift_card:<claim_id> returns found=true and exact txn_ref.
	now := time.Now().UTC()
	txn := &walletdomain.Transaction{
		UserID:        42,
		Type:          constants.WalletTxnTypeGiftCard,
		Direction:     constants.WalletTxnDirectionIn,
		Amount:        money.FromDecimal(decimal.RequireFromString("72.50")),
		BalanceBefore: money.FromDecimal(decimal.Zero),
		BalanceAfter:  money.FromDecimal(decimal.RequireFromString("72.50")),
		Currency:      "CNY",
		Reference:     "universal_gift_card:sf_claim_ok_1",
		Remark:        "通用礼品卡兑换",
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := db.Create(txn).Error; err != nil {
		t.Fatalf("seed wallet txn: %v", err)
	}
	w = doOpsJSON(t, r, http.MethodGet, "/api/v1/channel/needtoken-ops/universal-gift-cards/claims/sf_claim_ok_1", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("lookup credited claim status=%d body=%s", w.Code, w.Body.String())
	}
	var hitResp struct {
		StatusCode int                                      `json:"status_code"`
		Data       opscontract.UniversalGiftCardClaimStatus `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &hitResp); err != nil {
		t.Fatalf("decode hit claim response: %v", err)
	}
	wantRef := fmt.Sprintf("storefront:wallet_txn:%d", txn.ID)
	if !hitResp.Data.Found || hitResp.Data.UserID != 42 || hitResp.Data.TxnRef != wantRef || hitResp.Data.CreditDisplay != "72.50 CNY" {
		t.Fatalf("unexpected hit claim payload: %+v", hitResp.Data)
	}
}

type fakeUpstreamMappingSvc struct {
	products      []upstream.UpstreamProduct
	syncedIDs     []uint
	batchImported [][]uint
}

func (f *fakeUpstreamMappingSvc) ListUpstreamCategories(uint) ([]upstream.UpstreamCategory, bool, error) {
	return nil, false, nil
}

func (f *fakeUpstreamMappingSvc) ListUpstreamProducts(_ uint, page, _ int) (*upstream.ProductListResult, error) {
	if page > 1 {
		return &upstream.ProductListResult{Items: nil, Total: len(f.products)}, nil
	}
	return &upstream.ProductListResult{Items: f.products, Total: len(f.products)}, nil
}

func (f *fakeUpstreamMappingSvc) SyncProduct(mappingID uint) error {
	f.syncedIDs = append(f.syncedIDs, mappingID)
	return nil
}

func (f *fakeUpstreamMappingSvc) BatchImportUpstreamProducts(_ uint, ids []uint, _ uint, _ bool) ([]mappingapp.BatchUpstreamProductImportOutcome, error) {
	f.batchImported = append(f.batchImported, append([]uint(nil), ids...))
	out := make([]mappingapp.BatchUpstreamProductImportOutcome, 0, len(ids))
	for _, id := range ids {
		out = append(out, mappingapp.BatchUpstreamProductImportOutcome{UpstreamProductID: id})
	}
	return out, nil
}

func TestUpstreamStoreAdapterImportOrSyncSingleSKUStockOnly(t *testing.T) {
	_, db := setupOpsBridgeTestRouter(t)
	mappingRepo := mappinggormstore.NewMappingStore(db)
	if err := mappingRepo.Create(&mappingdomain.Mapping{
		ConnectionID:      7,
		UpstreamProductID: 3000001,
		LocalProductID:    101,
		IsActive:          true,
	}); err != nil {
		t.Fatalf("seed mapping 1: %v", err)
	}
	if err := mappingRepo.Create(&mappingdomain.Mapping{
		ConnectionID:      7,
		UpstreamProductID: 3000002,
		LocalProductID:    102,
		IsActive:          true,
	}); err != nil {
		t.Fatalf("seed mapping 2: %v", err)
	}

	fakeSvc := &fakeUpstreamMappingSvc{
		products: []upstream.UpstreamProduct{
			{ID: 3000001, Slug: "asset-chatgpt-plus", IsActive: false, SKUs: []upstream.UpstreamSKU{{ID: 1, SKUCode: "chatgpt-plus-30d"}}},
			{ID: 3000002, Slug: "asset-cursor-pro", IsActive: true, SKUs: []upstream.UpstreamSKU{{ID: 2, SKUCode: "cursor-pro-30d"}}},
			{ID: 3000003, Slug: "asset-unmapped", IsActive: true, SKUs: []upstream.UpstreamSKU{{ID: 3, SKUCode: "claude-pro-30d"}}},
		},
	}
	adapter := &upstreamStoreAdapter{mappings: fakeSvc, mappingRepo: mappingRepo}

	// 1. Single SKU stock-only sync matches even inactive upstream product and syncs ONLY that mapping.
	res, err := adapter.ImportOrSync(7, opscontract.ImportUpstreamProductsInput{
		SyncStockOnly: true,
		SKUCode:       "CHATGPT-PLUS-30D",
	})
	if err != nil {
		t.Fatalf("single SKU sync err: %v", err)
	}
	if res.Requested != 1 || res.SyncedCount != 1 || res.ImportedCount != 0 || len(fakeSvc.syncedIDs) != 1 || len(fakeSvc.batchImported) != 0 {
		t.Fatalf("single SKU sync must not fall back to full import: res=%+v synced=%v imported=%v", res, fakeSvc.syncedIDs, fakeSvc.batchImported)
	}

	// 2. Unknown SKU does NOT fall back to full catalog sync.
	fakeSvc.syncedIDs = nil
	resMiss, err := adapter.ImportOrSync(7, opscontract.ImportUpstreamProductsInput{
		SyncStockOnly: true,
		SKUCode:       "nonexistent-sku",
	})
	if err != nil {
		t.Fatalf("missing SKU sync err: %v", err)
	}
	if resMiss.Requested != 0 || resMiss.SyncedCount != 0 || resMiss.SkippedReason != "sku_not_found_in_upstream_catalog" || len(fakeSvc.syncedIDs) != 0 || len(fakeSvc.batchImported) != 0 {
		t.Fatalf("missing SKU must not sync unrelated products: res=%+v synced=%v", resMiss, fakeSvc.syncedIDs)
	}

	// 3. Unmapped SKU with sync_stock_only=true skips instead of auto-importing.
	resUnmapped, err := adapter.ImportOrSync(7, opscontract.ImportUpstreamProductsInput{
		SyncStockOnly: true,
		SKUCode:       "claude-pro-30d",
	})
	if err != nil {
		t.Fatalf("unmapped SKU sync err: %v", err)
	}
	if resUnmapped.SyncedCount != 0 || resUnmapped.ImportedCount != 0 || resUnmapped.SkippedCount != 1 || resUnmapped.SkippedReason != "target_sku_not_mapped" || len(fakeSvc.batchImported) != 0 {
		t.Fatalf("sync_stock_only must not import unmapped products: res=%+v imported=%v", resUnmapped, fakeSvc.batchImported)
	}
}

type failingUnifiedWalletRefundStub struct {
	creditErr error
	balance   money.Amount
}

func (s *failingUnifiedWalletRefundStub) Enabled() bool        { return true }
func (s *failingUnifiedWalletRefundStub) SiteCurrency() string { return "CNY" }
func (s *failingUnifiedWalletRefundStub) FetchBalance(_ context.Context, _ uint, _ string) (money.Amount, bool, error) {
	return s.balance, true, nil
}
func (s *failingUnifiedWalletRefundStub) Credit(_ context.Context, _ uint, amount money.Amount, _, _, _ string) (money.Amount, error) {
	if s.creditErr != nil {
		return money.Amount{}, s.creditErr
	}
	s.balance = money.FromDecimal(s.balance.Decimal.Add(amount.Decimal))
	return s.balance, nil
}
func (s *failingUnifiedWalletRefundStub) Debit(_ context.Context, _ uint, _ money.Amount, _ string, _ bool, _, _ string) (money.Amount, money.Amount, bool, error) {
	return money.Amount{}, money.Amount{}, false, nil
}
func (s *failingUnifiedWalletRefundStub) Redeem(_ context.Context, _ uint, _, _ string) (*walletcontract.UnifiedBalanceRedeemResult, error) {
	return nil, nil
}

func TestOrderRefundBridgeReflectsUnifiedBalanceSyncStateAndPendingOps(t *testing.T) {
	_, db := setupOpsBridgeTestRouter(t)
	if err := db.AutoMigrate(
		&userdomain.User{},
		&fulfillmentdomain.Fulfillment{},
		&orderdomain.OrderRefundRecord{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&walletdomain.UnifiedOp{},
		&paymentdomain.Payment{},
	); err != nil {
		t.Fatalf("migrate refund test tables: %v", err)
	}

	now := time.Now().UTC()
	userRepo := usergormstore.New(db)
	user := userdomain.User{
		Email: "ops_refund_sync@example.com", DisplayName: "Ops", PasswordHash: "h",
		Status: constants.UserStatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	orderStore := ordergormstore.New(db, "test-guest-secret-at-least-32-bytes")
	order := orderdomain.Order{
		OrderNo:          "ORD-BRIDGE-SYNC-1",
		UserID:           user.ID,
		Status:           constants.OrderStatusPaid,
		Currency:         "CNY",
		OriginalAmount:   money.FromDecimal(decimal.NewFromInt(30)),
		DiscountAmount:   money.FromDecimal(decimal.Zero),
		TotalAmount:      money.FromDecimal(decimal.NewFromInt(30)),
		OnlinePaidAmount: money.FromDecimal(decimal.NewFromInt(30)),
		PaidAt:           &now,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.Create(&order).Error; err != nil {
		t.Fatal(err)
	}

	walletRepo := walletgormstore.New(db)
	unifiedStub := &failingUnifiedWalletRefundStub{creditErr: fmt.Errorf("new-api unavailable")}
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletRepo,
		Transactions: walletRepo,
		Unified:      unifiedStub,
	})
	refundSvc := orderrefund.New(orderStore, userRepo, nil, nil, walletSvc, nil)
	adapter := &orderRefundStoreAdapter{
		orders:  orderStore,
		refunds: refundSvc,
		wallets: walletSvc,
	}

	res, err := adapter.RefundOrder(order.OrderNo, opscontract.RefundOrderInput{
		OperationID: "ops_refund_bridge_sync_op_1",
		Mode:        "wallet",
		Amount:      "10.00",
		Remark:      "partial refund test",
	})
	if err != nil {
		t.Fatalf("RefundOrder failed: %v", err)
	}
	if res.SettlementStatus != "balance_sync_failed" {
		t.Fatalf("settlement_status must not be settled while credit_pending errored, got %q", res.SettlementStatus)
	}
	if res.BalanceSyncStatus != "sync_error" || res.BalanceSyncError != "new-api unavailable" {
		t.Fatalf("expected balance_sync sync_error with error details, got %+v", res)
	}

	// R11 check: unifiedOpReaderAdapter exposes pending/errored unified ops on storefront snapshot.
	reader := &unifiedOpReaderAdapter{wallets: walletSvc}
	pendingOps, err := reader.ListPendingUnifiedOpsForOps(50)
	if err != nil || len(pendingOps) != 1 || pendingOps[0].OpID != res.BalanceSyncOpID || pendingOps[0].LastError != "new-api unavailable" {
		t.Fatalf("expected pending unified ops from adapter, got %+v err=%v", pendingOps, err)
	}
}
func TestOpsBridgeGrowthSummaryAndMutations(t *testing.T) {
	gin.SetMode(gin.TestMode)

	dsn := fmt.Sprintf("file:opsbridge_growth_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		&settingsgormstore.SettingRecord{},
		&userdomain.User{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Click{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&resellerdomain.Profile{},
		&resellerdomain.Domain{},
		&resellerdomain.LedgerEntry{},
		&resellerdomain.WithdrawRequest{},
		&resellerdomain.BalanceAccount{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	now := time.Now().UTC()
	settingSvc := settingsapp.NewService(settingsgormstore.New(db))
	userStore := usergormstore.New(db)
	walletRepo := walletgormstore.New(db)
	affiliateStore := affiliategormstore.New(db)
	affiliateSvc := affiliateapp.NewService(affiliateStore, userStore, nil, nil, nil, settingSvc)
	resellerStore := resellergormstore.New(db)
	resellerMgmt := resellerapp.NewManagementService(resellerStore, config.ResellerConfig{Enabled: true, SelfApplyEnabled: true})
	resellerWithdrawSvc := resellerapp.NewAccountingWithdrawService(resellerStore)

	user := userdomain.User{
		Email: "growth_user@example.com", DisplayName: "GrowthUser", PasswordHash: "h",
		Status: constants.UserStatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	affProfile := affiliatedomain.Profile{
		UserID: user.ID, AffiliateCode: "GRW12345", Status: constants.AffiliateProfileStatusActive, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&affProfile).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&affiliatedomain.Commission{
		AffiliateProfileID: affProfile.ID, OrderID: 10, CommissionType: "order", BaseAmount: money.FromDecimal(decimal.NewFromInt(100)),
		RatePercent: money.FromDecimal(decimal.NewFromInt(10)), CommissionAmount: money.FromDecimal(decimal.NewFromInt(10)),
		Status: constants.AffiliateCommissionStatusAvailable, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&walletdomain.Transaction{
		UserID: user.ID, Type: constants.WalletTxnTypeRechargeBonus, Direction: constants.WalletTxnDirectionIn,
		Amount: money.FromDecimal(decimal.NewFromInt(15)), Currency: "CNY", Reference: "recharge:1:bonus", Remark: "福利赠送",
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}
	resProfile := resellerdomain.Profile{
		UserID: user.ID, Status: resellerdomain.ProfileStatusPendingReview, SettlementStatus: resellerdomain.SettlementStatusNormal,
		ApplyReason: "apply reseller", CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(&resProfile).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&resellerdomain.LedgerEntry{
		ResellerID: resProfile.ID, Type: resellerdomain.LedgerTypeOrderProfit,
		Amount: money.FromDecimal(decimal.NewFromInt(20)), Currency: "CNY",
		IdempotencyKey: "reseller:profit:1", Status: resellerdomain.LedgerStatusAvailable,
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatal(err)
	}

	c := &container.Container{
		Config:                     &config.Config{Reseller: config.ResellerConfig{Enabled: true, SelfApplyEnabled: true}},
		SettingService:             settingSvc,
		AffiliateService:           affiliateSvc,
		WalletRepo:                 walletRepo,
		ResellerManagementService:  resellerMgmt,
		ResellerAccountingWithdraw: resellerWithdrawSvc,
		ResellerStore:              resellerStore,
	}
	h := NewHandler(c)
	r := gin.New()
	g := r.Group("/api/v1/channel/needtoken-ops")
	g.GET("/growth/summary", h.GrowthSummary)
	g.PATCH("/affiliate/settings", h.UpdateAffiliateSettings)
	g.PATCH("/wallet/recharge-bonus", h.UpdateRechargeBonus)
	g.POST("/resellers/:id/approve", h.ApproveResellerProfile)

	req := func(method, path string, body any) *httptest.ResponseRecorder {
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		httpReq := httptest.NewRequest(method, "/api/v1/channel/needtoken-ops"+path, bytes.NewReader(raw))
		if body != nil {
			httpReq.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, httpReq)
		return rec
	}

	// 1. 更新推广设置与充值福利
	affRec := req(http.MethodPatch, "/affiliate/settings", opscontract.AffiliateSettingDTO{
		Enabled: true, CommissionRate: 12.5, ConfirmDays: 7, MinWithdrawAmount: 50, WithdrawChannels: []string{"alipay"},
	})
	if affRec.Code != http.StatusOK {
		t.Fatalf("update affiliate settings code=%d body=%s", affRec.Code, affRec.Body.String())
	}
	bonusRec := req(http.MethodPatch, "/wallet/recharge-bonus", settingscontract.WalletRechargeBonusConfig{
		Enabled: true, FirstRechargeBonusType: "fixed", FirstRechargeBonusValue: 5, FirstRechargeMinAmount: 20, CostRatePercent: 80,
		Tiers: []settingscontract.WalletRechargeBonusTier{{MinAmount: 100, BonusType: "fixed", BonusValue: 15}},
	})
	if bonusRec.Code != http.StatusOK {
		t.Fatalf("update recharge bonus code=%d body=%s", bonusRec.Code, bonusRec.Body.String())
	}

	// 2. 审批分销商申请
	appRec := req(http.MethodPost, fmt.Sprintf("/resellers/%d/approve", resProfile.ID), opscontract.ApproveResellerInput{
		DefaultMarkupPercent: 10, MaxMarkupPercent: 50,
	})
	if appRec.Code != http.StatusOK {
		t.Fatalf("approve reseller code=%d body=%s", appRec.Code, appRec.Body.String())
	}

	// 3. 查询汇总核对三大成本指标（10 CNY = 1000分；15*80% = 1200分；20 CNY = 2000分）
	sumRec := req(http.MethodGet, "/growth/summary", nil)
	if sumRec.Code != http.StatusOK {
		t.Fatalf("growth summary code=%d body=%s", sumRec.Code, sumRec.Body.String())
	}
	var sumEnv struct {
		Data opscontract.GrowthSummaryResult `json:"data"`
	}
	if err := json.Unmarshal(sumRec.Body.Bytes(), &sumEnv); err != nil {
		t.Fatalf("unmarshal growth summary: %v", err)
	}
	d := sumEnv.Data
	if !d.Affiliate.Settings.Enabled || d.Affiliate.Stats.EffectiveCostByCurrency["CNY"] != 1000 {
		t.Fatalf("unexpected affiliate summary: %+v", d.Affiliate)
	}
	if !d.RechargeBonus.Settings.Enabled || d.RechargeBonus.Stats.TotalBonusByCurrency["CNY"] != 1500 || d.RechargeBonus.Stats.CostByCurrency["CNY"] != 1200 {
		t.Fatalf("unexpected recharge bonus summary: %+v", d.RechargeBonus)
	}
	if d.Reseller.Stats.ActiveCount != 1 || d.Reseller.Stats.ProfitCostByCurrency["CNY"] != 2000 {
		t.Fatalf("unexpected reseller summary: %+v", d.Reseller)
	}
}

func TestOpsBridgeProductsHTTPExposesMappingsAndCardSecretsOnSQLite(t *testing.T) {
	r, db := setupOpsBridgeTestRouter(t)
	now := time.Now().UTC()
	deletedAt := now.Add(-time.Hour)

	cat := &categorydomain.Category{
		Slug:      "finished-inventory",
		NameJSON:  jsonmap.JSON{"zh-CN": "成品库存"},
		IsActive:  true,
		CreatedAt: now,
	}
	if err := db.Create(cat).Error; err != nil {
		t.Fatalf("seed category: %v", err)
	}

	mappedProd := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "asset-chatgpt-plus",
		TitleJSON:       jsonmap.JSON{"zh-CN": "ChatGPT Plus 成品"},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(168)),
		FulfillmentType: constants.FulfillmentTypeUpstream,
		IsMapped:        true,
		IsActive:        true,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	localProd := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "local-cdk-only",
		TitleJSON:       jsonmap.JSON{"zh-CN": "本地卡密"},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(30)),
		FulfillmentType: constants.FulfillmentTypeAuto,
		IsMapped:        false,
		IsActive:        true,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(mappedProd).Error; err != nil {
		t.Fatalf("seed mapped product: %v", err)
	}
	if err := db.Create(localProd).Error; err != nil {
		t.Fatalf("seed local product: %v", err)
	}

	mappedSKU := &productdomain.ProductSKU{
		ProductID:   mappedProd.ID,
		SKUCode:     "CHATGPT-PLUS-30D",
		PriceAmount: money.FromDecimal(decimal.NewFromInt(168)),
		IsActive:    true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	localDefaultSKU := &productdomain.ProductSKU{
		ProductID:   localProd.ID,
		SKUCode:     "DEFAULT",
		PriceAmount: money.FromDecimal(decimal.NewFromInt(30)),
		IsActive:    true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	localProSKU := &productdomain.ProductSKU{
		ProductID:   localProd.ID,
		SKUCode:     "PRO",
		PriceAmount: money.FromDecimal(decimal.NewFromInt(60)),
		IsActive:    true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	for _, s := range []*productdomain.ProductSKU{mappedSKU, localDefaultSKU, localProSKU} {
		if err := db.Create(s).Error; err != nil {
			t.Fatalf("seed sku %s: %v", s.SKUCode, err)
		}
	}

	// Active product mapping + SKU mapping for mappedProd.
	pm := &mappingdomain.Mapping{
		ConnectionID:            5,
		LocalProductID:          mappedProd.ID,
		UpstreamProductID:       3000001,
		UpstreamCategoryID:      4,
		UpstreamFulfillmentType: constants.FulfillmentTypeManual,
		UpstreamStatus:          mappingdomain.UpstreamStatusActive,
		IsActive:                true,
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	if err := db.Create(pm).Error; err != nil {
		t.Fatalf("seed product mapping: %v", err)
	}
	if err := db.Create(&mappingdomain.SKUMapping{
		ProductMappingID: pm.ID,
		LocalSKUID:       mappedSKU.ID,
		UpstreamSKUID:    3000101,
		UpstreamStock:    7,
		UpstreamIsActive: true,
		CreatedAt:        now,
		UpdatedAt:        now,
	}).Error; err != nil {
		t.Fatalf("seed sku mapping: %v", err)
	}
	// Soft-deleted mapping on localProd must NOT appear.
	if err := db.Create(&mappingdomain.Mapping{
		ConnectionID:       5,
		LocalProductID:     localProd.ID,
		UpstreamProductID:  3999999,
		UpstreamCategoryID: 4,
		UpstreamStatus:     mappingdomain.UpstreamStatusDeleted,
		IsActive:           false,
		CreatedAt:          now,
		UpdatedAt:          now,
		DeletedAt:          &deletedAt,
	}).Error; err != nil {
		t.Fatalf("seed deleted product mapping: %v", err)
	}

	// Seed card secrets for localProd: 2 available on DEFAULT, 1 legacy (sku_id=0) available,
	// 1 available on PRO, plus reserved / used / soft-deleted secrets that must NOT be counted.
	secrets := []cardsecretdomain.Secret{
		{ProductID: localProd.ID, SKUID: localDefaultSKU.ID, Secret: "S-AVAIL-1", Status: cardsecretdomain.StatusAvailable},
		{ProductID: localProd.ID, SKUID: localDefaultSKU.ID, Secret: "S-AVAIL-2", Status: cardsecretdomain.StatusAvailable},
		{ProductID: localProd.ID, SKUID: 0, Secret: "S-LEGACY-1", Status: cardsecretdomain.StatusAvailable},
		{ProductID: localProd.ID, SKUID: localProSKU.ID, Secret: "S-PRO-1", Status: cardsecretdomain.StatusAvailable},
		{ProductID: localProd.ID, SKUID: localDefaultSKU.ID, Secret: "S-RESERVED", Status: cardsecretdomain.StatusReserved},
		{ProductID: localProd.ID, SKUID: localDefaultSKU.ID, Secret: "S-USED", Status: cardsecretdomain.StatusUsed},
		{ProductID: localProd.ID, SKUID: localDefaultSKU.ID, Secret: "S-DELETED", Status: cardsecretdomain.StatusAvailable, DeletedAt: &deletedAt},
	}
	for i := range secrets {
		if err := db.Create(&secrets[i]).Error; err != nil {
			t.Fatalf("seed secret %d: %v", i, err)
		}
	}

	w := doOpsJSON(t, r, http.MethodGet, "/api/v1/channel/needtoken-ops/catalog/products?page=1&page_size=20", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET catalog/products status=%d body=%s", w.Code, w.Body.String())
	}
	var env struct {
		StatusCode int                        `json:"status_code"`
		Data       opscontract.ProductsResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode products response: %v", err)
	}
	byID := map[uint]opscontract.Product{}
	for _, p := range env.Data.Products {
		byID[p.ID] = p
	}

	gotMapped, ok := byID[mappedProd.ID]
	if !ok {
		t.Fatalf("mapped product %d missing from response", mappedProd.ID)
	}
	if !gotMapped.IsMapped || gotMapped.UpstreamConnectionID != 5 || gotMapped.UpstreamProductID != 3000001 || gotMapped.UpstreamCategoryID != 4 || gotMapped.UpstreamStatus != "active" || gotMapped.CardSecretAvailable != 0 {
		t.Fatalf("unexpected mapped product payload: %+v", gotMapped)
	}
	if len(gotMapped.SKUs) != 1 || gotMapped.SKUs[0].UpstreamSKUID != 3000101 || gotMapped.SKUs[0].UpstreamStock == nil || *gotMapped.SKUs[0].UpstreamStock != 7 || gotMapped.SKUs[0].UpstreamIsActive == nil || !*gotMapped.SKUs[0].UpstreamIsActive {
		t.Fatalf("unexpected mapped sku payload: %+v", gotMapped.SKUs)
	}

	gotLocal, ok := byID[localProd.ID]
	if !ok {
		t.Fatalf("local product %d missing from response", localProd.ID)
	}
	if gotLocal.IsMapped || gotLocal.UpstreamConnectionID != 0 || gotLocal.UpstreamProductID != 0 || gotLocal.UpstreamCategoryID != 0 || gotLocal.CardSecretAvailable != 4 {
		t.Fatalf("unexpected local product payload: %+v", gotLocal)
	}
	skuCounts := map[uint]int64{}
	for _, s := range gotLocal.SKUs {
		skuCounts[s.ID] = s.CardSecretAvailable
	}
	if skuCounts[localDefaultSKU.ID] != 3 || skuCounts[localProSKU.ID] != 1 {
		t.Fatalf("expected DEFAULT=3 (2+1 legacy), PRO=1; got %+v", skuCounts)
	}

	// Never leak secret plaintext in catalog/products payload.
	if bytes.Contains(w.Body.Bytes(), []byte("S-AVAIL-1")) || bytes.Contains(w.Body.Bytes(), []byte("S-LEGACY-1")) {
		t.Fatalf("catalog/products must never expose card secret plaintext: %s", w.Body.String())
	}

	// PATCH product and PATCH sku preserve enriched mapping and card secret fields.
	w = doOpsJSON(t, r, http.MethodPatch, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d", mappedProd.ID), map[string]any{
		"sort_order": 9,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH product status=%d body=%s", w.Code, w.Body.String())
	}
	var patchProdEnv struct {
		Data opscontract.Product `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &patchProdEnv); err != nil {
		t.Fatalf("decode patch product: %v", err)
	}
	if patchProdEnv.Data.UpstreamProductID != 3000001 || patchProdEnv.Data.UpstreamCategoryID != 4 || len(patchProdEnv.Data.SKUs) != 1 || patchProdEnv.Data.SKUs[0].UpstreamSKUID != 3000101 {
		t.Fatalf("PATCH product lost mapping metadata: %+v", patchProdEnv.Data)
	}

	w = doOpsJSON(t, r, http.MethodPatch, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/skus/%d", mappedSKU.ID), map[string]any{
		"sort_order": 3,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("PATCH sku status=%d body=%s", w.Code, w.Body.String())
	}
	var patchSKUEnv struct {
		Data opscontract.ProductSKU `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &patchSKUEnv); err != nil {
		t.Fatalf("decode patch sku: %v", err)
	}
	if patchSKUEnv.Data.UpstreamSKUID != 3000101 || patchSKUEnv.Data.UpstreamStock == nil || *patchSKUEnv.Data.UpstreamStock != 7 {
		t.Fatalf("PATCH sku lost upstream mapping metadata: %+v", patchSKUEnv.Data)
	}

	// Regression check: nil SKUMappingRepo with non-nil ProductMappingRepo must not panic (typed-nil guard).
	partialHandler := NewHandler(&container.Container{
		ProductRepo:        productgormstore.NewProductStore(db),
		ProductSKURepo:     productgormstore.NewSKUStore(db),
		ProductMappingRepo: mappinggormstore.NewMappingStore(db),
	})
	partialRouter := gin.New()
	partialRouter.GET("/products", partialHandler.Products)
	w = doOpsJSON(t, partialRouter, http.MethodGet, "/products?page=1&page_size=20", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET products without SKUMappingRepo status=%d body=%s", w.Code, w.Body.String())
	}
}

type noopOpsBridgeMediaRecorder struct{}

func (noopOpsBridgeMediaRecorder) RecordLocalFile(context.Context, string, string) {}

func TestOpsBridgeInplaceUpstreamBindUnbindSyncHTTPFlowOnSQLite(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(upstream.SetRequestPacing(0, 0))

	dsn := fmt.Sprintf("file:opsbridge_inplace_bind_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql.DB: %v", err)
	}
	// 严格复刻生产 SQLite MaxOpenConns=1，验证全部事务路径无自锁。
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
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	var mu sync.Mutex
	hash1 := strings.Repeat("a", 64)
	hash2 := strings.Repeat("b", 64)
	upstreamProducts := map[string]upstream.UpstreamProduct{
		"3000001": {
			ID:                        3000001,
			CategoryID:                4,
			Slug:                      "asset-gpt-plus",
			Title:                     jsonmap.JSON{"zh-CN": "Upstream Asset Title"},
			PriceAmount:               "12.00",
			Currency:                  "USD",
			FulfillmentType:           constants.FulfillmentTypeAuto,
			IsActive:                  true,
			ReservationPolicyDeclared: true,
			ManualFormSchema:          jsonmap.JSON{"fields": []any{map[string]any{"key": "contact", "label": "联系邮箱"}}},
			EntitlementContract:       jsonmap.ExactJSON{"version": 1, "kind": "asset"},
			EntitlementContractHash:   hash1,
			SKUs: []upstream.UpstreamSKU{{
				ID:                        3000001,
				SKUCode:                   "ASSET-GPT-PLUS",
				PriceAmount:               "12.00",
				StockQuantity:             5,
				IsActive:                  true,
				ReservationPolicyDeclared: true,
			}},
		},
		"3000002": {
			ID:                        3000002,
			CategoryID:                4,
			Slug:                      "asset-gpt-pro",
			Title:                     jsonmap.JSON{"zh-CN": "Upstream Asset Pro"},
			PriceAmount:               "25.00",
			Currency:                  "USD",
			FulfillmentType:           constants.FulfillmentTypeAuto,
			IsActive:                  true,
			ReservationPolicyDeclared: true,
			EntitlementContract:       jsonmap.ExactJSON{"version": 1, "kind": "asset"},
			EntitlementContractHash:   hash2,
			SKUs: []upstream.UpstreamSKU{{
				ID:                        3000002,
				SKUCode:                   "ASSET-GPT-PRO",
				PriceAmount:               "25.00",
				StockQuantity:             2,
				IsActive:                  true,
				ReservationPolicyDeclared: true,
			}},
		},
	}
	var seenIncludeInactive bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Query().Get("include_inactive") == "true" {
			seenIncludeInactive = true
		}
		idStr := strings.TrimPrefix(r.URL.Path, "/api/v1/upstream/products/")
		prod, ok := upstreamProducts[idStr]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":"product_not_found","error_message":"not found"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      true,
			"product": prod,
		})
	}))
	defer server.Close()

	catRepo := categorygormstore.NewCategoryStore(db)
	prodRepo := productgormstore.NewProductStore(db)
	skuRepo := productgormstore.NewSKUStore(db)
	cardSecretRepo := cardsecretgormstore.New(db)
	mappingRepo := mappinggormstore.NewMappingStore(db)
	skuMappingRepo := mappinggormstore.NewSKUMappingStore(db)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:          "ops-glue",
		BaseURL:       server.URL,
		ApiKey:        "k",
		ApiSecret:     "s",
		Protocol:      constants.ConnectionProtocolDujiaoNext,
		AutoSyncPrice: true, // 故意开启，验证 bind/sync 默认锁价保护生效
	})
	if err != nil {
		t.Fatalf("create site connection: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate site connection: %v", err)
	}

	mappingSvc, err := catalogmappingbootstrap.New(catalogmappingbootstrap.Dependencies{
		Mappings:    mappingRepo,
		SKUMappings: skuMappingRepo,
		Products:    prodRepo,
		SKUs:        skuRepo,
		Categories:  catRepo,
		Connections: connSvc,
		Media:       noopOpsBridgeMediaRecorder{},
	})
	if err != nil {
		t.Fatalf("create mapping service: %v", err)
	}
	mappingSvc.SetCardSecretStock(cardSecretRepo)

	c := &container.Container{
		CategoryRepo:          catRepo,
		ProductRepo:           prodRepo,
		ProductSKURepo:        skuRepo,
		CardSecretRepo:        cardSecretRepo,
		ProductMappingRepo:    mappingRepo,
		SKUMappingRepo:        skuMappingRepo,
		SiteConnectionService: connSvc,
		ProductMappingService: mappingSvc,
	}
	h := NewHandler(c)
	r := gin.New()
	g := r.Group("/api/v1/channel/needtoken-ops")
	g.GET("/catalog/products", h.Products)
	g.POST("/catalog/products/:id/bind-upstream", h.BindProductUpstream)
	g.POST("/catalog/products/:id/unbind-upstream", h.UnbindProductUpstream)
	g.POST("/catalog/products/:id/sync-upstream", h.SyncProductUpstream)

	cat := &categorydomain.Category{Slug: "assets", NameJSON: jsonmap.JSON{"zh-CN": "成品"}, IsActive: true}
	if err := db.Create(cat).Error; err != nil {
		t.Fatalf("seed category: %v", err)
	}

	// A. 测试多激活 SKU 拒绝返回 400 + 清晰中文引导
	multiProd := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "multi-sku-local",
		TitleJSON:       jsonmap.JSON{"zh-CN": "多规格商品"},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(99)),
		FulfillmentType: constants.FulfillmentTypeManual,
		IsActive:        true,
	}
	if err := db.Create(multiProd).Error; err != nil {
		t.Fatalf("seed multi product: %v", err)
	}
	for _, code := range []string{"SKU-1", "SKU-2"} {
		if err := db.Create(&productdomain.ProductSKU{
			ProductID:   multiProd.ID,
			SKUCode:     code,
			PriceAmount: money.FromDecimal(decimal.NewFromInt(99)),
			IsActive:    true,
		}).Error; err != nil {
			t.Fatalf("seed multi sku: %v", err)
		}
	}
	w := doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d/bind-upstream", multiProd.ID), map[string]any{
		"connection_id":       conn.ID,
		"upstream_product_id": 3000001,
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("multi-sku bind must return 400, got %d: %s", w.Code, w.Body.String())
	}
	var errEnv struct {
		Msg       string         `json:"msg"`
		ErrorCode string         `json:"error_code"`
		Data      map[string]any `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &errEnv)
	if errEnv.ErrorCode != "multiple_active_skus" || !strings.Contains(errEnv.Msg, "1 个激活主 SKU") {
		t.Fatalf("unexpected multi-sku error payload: %+v", errEnv)
	}

	// B. 测试原 auto 商品有未售卡密 → 409 Conflict 并带数量 → force 放行
	autoProd := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "local-auto-asset",
		TitleJSON:       jsonmap.JSON{"zh-CN": "本地精修标题"},
		DescriptionJSON: jsonmap.JSON{"zh-CN": "本地精修描述"},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(168)),
		FulfillmentType: constants.FulfillmentTypeAuto,
		IsActive:        true,
	}
	if err := db.Create(autoProd).Error; err != nil {
		t.Fatalf("seed auto product: %v", err)
	}
	autoSKU := &productdomain.ProductSKU{
		ProductID:         autoProd.ID,
		SKUCode:           "LOCAL-MAIN",
		PriceAmount:       money.FromDecimal(decimal.NewFromInt(168)),
		ManualStockLocked: 2,
		IsActive:          true,
	}
	if err := db.Create(autoSKU).Error; err != nil {
		t.Fatalf("seed auto sku: %v", err)
	}
	for _, s := range []cardsecretdomain.Secret{
		{ProductID: autoProd.ID, SKUID: autoSKU.ID, Secret: "S1", Status: cardsecretdomain.StatusAvailable},
		{ProductID: autoProd.ID, SKUID: autoSKU.ID, Secret: "S2", Status: cardsecretdomain.StatusAvailable},
	} {
		if err := db.Create(&s).Error; err != nil {
			t.Fatalf("seed secret: %v", err)
		}
	}

	// 默认不带 force → 409 Conflict
	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d/bind-upstream", autoProd.ID), map[string]any{
		"connection_id":       conn.ID,
		"upstream_product_id": 3000001,
		"sku_bindings":        []map[string]any{{"local_sku_id": autoSKU.ID, "upstream_sku_id": 3000001}},
	})
	if w.Code != http.StatusConflict {
		t.Fatalf("unused card secrets bind must return 409, got %d: %s", w.Code, w.Body.String())
	}
	errEnv = struct {
		Msg       string         `json:"msg"`
		ErrorCode string         `json:"error_code"`
		Data      map[string]any `json:"data"`
	}{}
	_ = json.Unmarshal(w.Body.Bytes(), &errEnv)
	if errEnv.ErrorCode != "unused_card_secrets" || errEnv.Data["unused_card_secrets"] != float64(2) {
		t.Fatalf("expected 409 unused_card_secrets=2, got %+v (%s)", errEnv, w.Body.String())
	}

	// 带 force_ignore_unused_secrets=true → 200 原地绑定成功，保留原 id/slug/title/price/category/is_active
	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d/bind-upstream", autoProd.ID), map[string]any{
		"connection_id":               conn.ID,
		"upstream_product_id":         3000001,
		"sku_bindings":                []map[string]any{{"local_sku_id": autoSKU.ID, "upstream_sku_id": 3000001}},
		"force_ignore_unused_secrets": true,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("forced bind failed: status=%d body=%s", w.Code, w.Body.String())
	}
	if !seenIncludeInactive {
		t.Fatalf("expected upstream request to pass include_inactive=true")
	}
	var bindResp struct {
		Data opscontract.BindProductUpstreamResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &bindResp); err != nil {
		t.Fatalf("decode bind response: %v", err)
	}
	if bindResp.Data.MappingID == 0 || bindResp.Data.EntitlementContractKind != "asset" || bindResp.Data.EntitlementContractHash != hash1 || len(bindResp.Data.Warnings) < 2 {
		t.Fatalf("unexpected bind response: %+v", bindResp.Data)
	}
	if bindResp.Data.Product == nil || bindResp.Data.Product.Slug != "local-auto-asset" || bindResp.Data.Product.PriceAmount != "168.00" || bindResp.Data.Product.Title["zh-CN"] != "本地精修标题" || !bindResp.Data.Product.IsMapped || !bindResp.Data.Product.IsActive {
		t.Fatalf("bound product lost local fields: %+v", bindResp.Data.Product)
	}

	// C. 验证 GET /catalog/products 增量暴露 entitlement_contract_kind / hash / manual_stock_locked（兼容 PR #87）
	w = doOpsJSON(t, r, http.MethodGet, "/api/v1/channel/needtoken-ops/catalog/products?page=1&page_size=20", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET catalog/products failed: %d %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data opscontract.ProductsResult `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	var listed *opscontract.Product
	for i := range listResp.Data.Products {
		if listResp.Data.Products[i].ID == autoProd.ID {
			listed = &listResp.Data.Products[i]
			break
		}
	}
	if listed == nil || listed.EntitlementContractKind != "asset" || listed.EntitlementContractHash != hash1 || listed.ManualStockLocked != 2 || listed.UpstreamConnectionID != conn.ID || listed.UpstreamProductID != 3000001 {
		t.Fatalf("unexpected enriched catalog product DTO: %+v", listed)
	}
	if len(listed.SKUs) != 1 || listed.SKUs[0].EntitlementContractKind != "asset" || listed.SKUs[0].EntitlementContractHash != hash1 || listed.SKUs[0].ManualStockLocked != 2 || listed.SKUs[0].UpstreamStock == nil || *listed.SKUs[0].UpstreamStock != 5 {
		t.Fatalf("unexpected enriched catalog SKU DTO: %+v", listed.SKUs)
	}

	// D. 成品库存归零（IsActive=true, StockQuantity=0）+ 契约哈希变更 → POST /sync-upstream 保持上架售罄且锁价
	mu.Lock()
	updatedUp := upstreamProducts["3000001"]
	updatedUp.EntitlementContractHash = hash2
	updatedUp.PriceAmount = "3.00"
	updatedUp.SKUs[0].PriceAmount = "3.00"
	updatedUp.SKUs[0].StockQuantity = 0
	upstreamProducts["3000001"] = updatedUp
	mu.Unlock()

	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d/sync-upstream", autoProd.ID), map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("POST sync-upstream failed: %d %s", w.Code, w.Body.String())
	}
	var syncResp struct {
		Data opscontract.SyncProductUpstreamResult `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &syncResp)
	if syncResp.Data.EntitlementContractHash != hash2 || syncResp.Data.Product == nil || !syncResp.Data.Product.IsActive || syncResp.Data.Product.PriceAmount != "168.00" {
		t.Fatalf("unexpected sync-upstream result: %+v", syncResp.Data)
	}
	if len(syncResp.Data.Product.SKUs) != 1 || !syncResp.Data.Product.SKUs[0].IsActive || syncResp.Data.Product.SKUs[0].UpstreamStock == nil || *syncResp.Data.Product.SKUs[0].UpstreamStock != 0 {
		t.Fatalf("expected 0-stock active asset sku after sync: %+v", syncResp.Data.Product.SKUs)
	}

	// E. POST /unbind-upstream → 清理契约与预留字段，恢复 manual 且保持上架
	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d/unbind-upstream", autoProd.ID), map[string]any{
		"target_fulfillment_type": constants.FulfillmentTypeManual,
		"keep_active":             true,
		"manual_stock_total":      -1,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("POST unbind-upstream failed: %d %s", w.Code, w.Body.String())
	}
	var unbindResp struct {
		Data opscontract.UnbindProductUpstreamResult `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &unbindResp)
	if !unbindResp.Data.Unbound || !unbindResp.Data.WasMapped || unbindResp.Data.Product == nil || unbindResp.Data.Product.IsMapped || unbindResp.Data.Product.FulfillmentType != constants.FulfillmentTypeManual || !unbindResp.Data.Product.IsActive || unbindResp.Data.Product.EntitlementContractHash != "" || unbindResp.Data.Product.EntitlementContractKind != "" {
		t.Fatalf("unexpected unbind-upstream result: %+v", unbindResp.Data)
	}

	// F. 再次 POST /bind-upstream 绑定另一个上游标品 → 无软删唯一键冲突
	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/catalog/products/%d/bind-upstream", autoProd.ID), map[string]any{
		"connection_id":       conn.ID,
		"upstream_product_id": 3000002,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("rebind after unbind failed: %d %s", w.Code, w.Body.String())
	}
	bindResp = struct {
		Data opscontract.BindProductUpstreamResult `json:"data"`
	}{}
	_ = json.Unmarshal(w.Body.Bytes(), &bindResp)
	if bindResp.Data.UpstreamProductID != 3000002 || bindResp.Data.EntitlementContractHash != hash2 {
		t.Fatalf("unexpected rebind response: %+v", bindResp.Data)
	}
}

func TestOpsBridgeRedemptionsLifecycle(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dsn := fmt.Sprintf("file:opsbridge_redemptions_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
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
		&paymentdomain.Payment{},
		&paymentdomain.PaidFulfillmentEvent{},
		&redemptiondomain.RedemptionBatch{},
		&redemptiondomain.RedemptionVoucher{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	cat := &categorydomain.Category{Slug: "cdk-cat", NameJSON: jsonmap.JSON{"zh-CN": "代充服务"}, IsActive: true}
	if err := db.Create(cat).Error; err != nil {
		t.Fatalf("seed category: %v", err)
	}
	prod := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            "chatgpt-plus-cdk",
		TitleJSON:       jsonmap.JSON{"zh-CN": "ChatGPT Plus 代充", "en-US": "ChatGPT Plus"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("158.00")),
		PurchaseType:    constants.ProductPurchaseGuest,
		FulfillmentType: constants.FulfillmentTypeManual,
		IsActive:        true,
	}
	if err := db.Create(prod).Error; err != nil {
		t.Fatalf("seed product: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:        prod.ID,
		SKUCode:          "PLUS-1M",
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("158.00")),
		ManualStockTotal: -1,
		IsActive:         true,
	}
	if err := db.Create(sku).Error; err != nil {
		t.Fatalf("seed sku: %v", err)
	}

	redemptionRepo := redemptiongormstore.New(db)
	redemptionSvc := redemptionbootstrap.NewService(redemptionbootstrap.Dependencies{
		RedemptionRepo:        redemptionRepo,
		GuestCredentialSecret: "test-opsbridge-redemption-secret-32b",
		Products:              productgormstore.NewProductStore(db),
		ProductSKUs:           productgormstore.NewSKUStore(db),
		CardSecrets:           cardsecretgormstore.New(db),
	})

	c := &container.Container{
		RedemptionRepo:    redemptionRepo,
		RedemptionService: redemptionSvc,
	}
	h := NewHandler(c)
	r := gin.New()
	g := r.Group("/api/v1/channel/needtoken-ops")
	g.GET("/redemptions", h.Redemptions)
	g.GET("/redemptions/batches", h.RedemptionBatches)
	g.POST("/redemptions/generate", h.GenerateRedemptions)
	g.POST("/redemptions/:id/void", h.VoidRedemption)
	g.POST("/redemptions/batches/:batch_no/void", h.VoidRedemptionBatch)

	// 1. 非法 payment_environment 必须返回 400
	w := doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/redemptions/generate", map[string]any{
		"product_id":          prod.ID,
		"sku_id":              sku.ID,
		"quantity":            2,
		"payment_environment": "prod",
	})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid payment_environment, got %d: %s", w.Code, w.Body.String())
	}

	// 2. 制卡 3 张（live），响应一次性返回明文 codes[] 与脱敏 vouchers[]，数据库不落明文
	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/redemptions/generate", map[string]any{
		"product_id":          prod.ID,
		"sku_id":              sku.ID,
		"quantity":            3,
		"payment_environment": "live",
		"name":                "小红书双十二批次",
		"channel_tag":         "xiaohongshu",
		"note":                "代理采购",
		"created_by":          "ops-admin@needtoken.ai",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("generate redemptions failed: %d %s", w.Code, w.Body.String())
	}
	var genResp struct {
		StatusCode int                               `json:"status_code"`
		Data       redemptioncontract.GenerateResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &genResp); err != nil {
		t.Fatalf("decode generate response: %v", err)
	}
	if genResp.StatusCode != 0 || len(genResp.Data.Codes) != 3 || len(genResp.Data.Vouchers) != 3 {
		t.Fatalf("unexpected generate response: %+v", genResp)
	}
	if genResp.Data.Batch.PaymentEnvironment != "live" || genResp.Data.Batch.ChannelTag != "xiaohongshu" || !strings.HasPrefix(genResp.Data.Codes[0], "NTCD-") {
		t.Fatalf("unexpected batch or code: %+v", genResp.Data)
	}
	batchNo := genResp.Data.Batch.BatchNo

	// 3. 核销其中第 1 张，验证台账统计与已核销不可作废 (409)
	if _, err := redemptionSvc.Redeem(context.Background(), redemptioncontract.RedeemInput{
		Code:   genResp.Data.Codes[0],
		UserID: 1,
	}); err != nil {
		t.Fatalf("redeem first voucher: %v", err)
	}

	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/redemptions/%d/void", genResp.Data.Vouchers[0].ID), map[string]any{
		"void_reason": "attempt void redeemed",
	})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "voucher_not_voidable") {
		t.Fatalf("expected 409 voucher_not_voidable for redeemed voucher, got %d: %s", w.Code, w.Body.String())
	}

	// 4. 单张作废第 2 张
	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/redemptions/%d/void", genResp.Data.Vouchers[1].ID), map[string]any{
		"void_reason": "客户退货",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("void single voucher failed: %d %s", w.Code, w.Body.String())
	}
	var voidOneResp struct {
		Data redemptioncontract.VoucherSummary `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &voidOneResp); err != nil {
		t.Fatalf("decode void single voucher: %v", err)
	}
	if voidOneResp.Data.Status != redemptiondomain.VoucherStatusVoided || voidOneResp.Data.VoidReason != "客户退货" {
		t.Fatalf("unexpected void single voucher result: %+v", voidOneResp.Data)
	}

	// 5. GET /redemptions 筛选与统计
	w = doOpsJSON(t, r, http.MethodGet, "/api/v1/channel/needtoken-ops/redemptions?batch_no="+batchNo+"&channel_tag=xiaohongshu&payment_environment=live", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list redemptions failed: %d %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data redemptioncontract.VoucherListResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list redemptions: %v", err)
	}
	if listResp.Data.Summary.TotalCount != 3 || listResp.Data.Summary.UnusedCount != 1 || listResp.Data.Summary.RedeemedCount != 1 || listResp.Data.Summary.VoidedCount != 1 {
		t.Fatalf("unexpected redemption summary: %+v", listResp.Data.Summary)
	}
	// 确认列表接口绝不包含任何卡密明文
	for _, code := range genResp.Data.Codes {
		if strings.Contains(w.Body.String(), code) {
			t.Fatalf("list redemptions leaked plaintext code %s", code)
		}
	}

	// 6. GET /redemptions/batches 批次列表与进度
	w = doOpsJSON(t, r, http.MethodGet, "/api/v1/channel/needtoken-ops/redemptions/batches?channel_tag=xiaohongshu", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list batches failed: %d %s", w.Code, w.Body.String())
	}
	var batchResp struct {
		Data redemptioncontract.BatchListResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &batchResp); err != nil {
		t.Fatalf("decode batches: %v", err)
	}
	if batchResp.Data.Pagination.Total != 1 || len(batchResp.Data.Items) != 1 || batchResp.Data.Items[0].UnusedCount != 1 || batchResp.Data.Items[0].RedeemedCount != 1 || batchResp.Data.Items[0].VoidedCount != 1 {
		t.Fatalf("unexpected batches payload: %+v", batchResp.Data)
	}

	// 7. 批量作废批次中剩余 1 张 unused
	w = doOpsJSON(t, r, http.MethodPost, "/api/v1/channel/needtoken-ops/redemptions/batches/"+batchNo+"/void", map[string]any{
		"void_reason": "渠道下架清空",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("void batch failed: %d %s", w.Code, w.Body.String())
	}
	var voidBatchResp struct {
		Data redemptioncontract.VoidBatchResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &voidBatchResp); err != nil {
		t.Fatalf("decode void batch: %v", err)
	}
	if voidBatchResp.Data.VoidedCount != 1 || voidBatchResp.Data.BatchNo != batchNo {
		t.Fatalf("unexpected void batch result: %+v", voidBatchResp.Data)
	}
}

func TestOpsBridgeAcquiringSummaryPaymentsRefreshAndWebhookLogs(t *testing.T) {
	gin.SetMode(gin.TestMode)

	mockMoinCash := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/cash/v1/merchant/checkout/sessions/sess-ops-refresh-1" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"data": map[string]any{
					"mode":      "unified",
					"sessionId": "sess-ops-refresh-1",
					"session": map[string]any{
						"id":          "sess-ops-refresh-1",
						"environment": "sandbox",
						"status":      "completed",
						"currency":    "USD",
						"amount":      "12.50",
						"paidAmount":  "12.500000000000000000",
						"paidCount":   1,
						"completedAt": time.Now().UTC().Format(time.RFC3339),
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer mockMoinCash.Close()

	dsn := fmt.Sprintf("file:opsbridge_acquiring_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&paymentdomain.PaymentChannel{},
		&paymentdomain.Payment{},
		&paymentdomain.PaymentWebhookLog{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	secret := "test-guest-secret-at-least-32-bytes"
	orderStore := ordergormstore.New(db, secret)
	paymentStore := paymentgormstore.New(db, secret)
	channelStore := paymentgormstore.NewChannelStore(db)
	webhookLogStore := paymentgormstore.NewWebhookLogStore(db)

	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", moincashadapter.NewMoinCashAdapter())

	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:              orderStore,
		PaymentStore:            paymentStore,
		ChannelStore:            channelStore,
		WebhookLogStore:         webhookLogStore,
		PaymentProviderRegistry: reg,
	})

	c := &container.Container{
		OrderStore:              orderStore,
		PaymentStore:            paymentStore,
		PaymentChannelStore:     channelStore,
		PaymentWebhookLogStore:  webhookLogStore,
		PaymentService:          paymentSvc,
		PaymentProviderRegistry: reg,
	}

	h := NewHandler(c)
	r := gin.New()
	g := r.Group("/api/v1/channel/needtoken-ops")
	g.GET("/acquiring/channels", h.AcquiringChannels)
	g.GET("/acquiring/payments", h.AcquiringPayments)
	g.POST("/acquiring/payments/:id/refresh", h.RefreshAcquiringPayment)
	g.GET("/acquiring/webhook-logs", h.AcquiringWebhookLogs)

	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Sandbox",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":               mockMoinCash.URL,
			"checkout_base_url":     "https://checkout.moin.cash",
			"api_key":               "ck_test_opsbridge_secret_key",
			"webhook_secret":        "whsec_opsbridge_secret_value_1234",
			"payment_environment":   "sandbox",
			"target_currency":       "USD",
			"exchange_rate":         "0.14",
			"allowed_currencies":    "USD,USDT",
			"amount_precision":      2,
			"ui_mode":               "hosted",
			"cancel_url":            "https://shop.needtoken.ai/pay?cancel=1",
			"payment_method_filter": map[string]any{"includeCategories": []string{"crypto"}},
			"remark":                "sandbox acquiring test",
		},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}

	order := &orderdomain.Order{
		OrderNo:          "NT_OPS_001",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("12.50")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("12.50")),
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}

	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("12.50")),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-ops-refresh-1",
		GatewayOrderNo:  "DJP_OPS_001",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "sandbox",
			"moincash_mode":    "unified",
			"moincash_ui_mode": "hosted",
			"api_key":          "should-not-leak-in-summary",
		},
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment: %v", err)
	}

	logRecord := &paymentdomain.PaymentWebhookLog{
		ProviderType:       constants.PaymentProviderMoinCash,
		ChannelID:          channel.ID,
		PaymentID:          payment.ID,
		OrderNo:            order.OrderNo,
		EventID:            "evt-ops-log-1",
		EventType:          "sandbox.acquiring.order.paid",
		PaymentEnvironment: "sandbox",
		VerifyStatus:       paymentdomain.WebhookVerifyStatusSignatureInvalid,
		ErrorMessage:       "X-Cash-Signature mismatch",
		HTTPStatus:         http.StatusUnauthorized,
		ClientIP:           "198.51.100.7",
		HeadersJSON:        jsonmap.JSON{"X-Cash-Signature": "t=1700000000,v1=****abcd"},
		RawBody:            `{"id":"evt-ops-log-1"}`,
		ReceivedAt:         time.Now().UTC(),
	}
	if err := db.Create(logRecord).Error; err != nil {
		t.Fatalf("create webhook log: %v", err)
	}

	// 1. Channel summary includes new non-sensitive keys and excludes secrets
	w := doOpsJSON(t, r, http.MethodGet, "/api/v1/channel/needtoken-ops/acquiring/channels", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list channels failed: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "ck_test_opsbridge_secret_key") || strings.Contains(w.Body.String(), "whsec_opsbridge_secret_value_1234") {
		t.Fatalf("acquiring channels leaked secrets: %s", w.Body.String())
	}
	var chResp struct {
		Data opscontract.AcquiringChannelsResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &chResp); err != nil {
		t.Fatalf("decode channels: %v", err)
	}
	if len(chResp.Data.Channels) != 1 {
		t.Fatalf("expected 1 channel, got %d", len(chResp.Data.Channels))
	}
	summary := chResp.Data.Channels[0].ConfigSummary
	for _, key := range []string{"checkout_base_url", "target_currency", "exchange_rate", "allowed_currencies", "amount_precision", "ui_mode", "cancel_url", "payment_method_filter", "remark"} {
		if strings.TrimSpace(summary[key]) == "" {
			t.Fatalf("config_summary missing expected safe key %q: %+v", key, summary)
		}
	}
	if summary["checkout_base_url"] != "https://checkout.moin.cash" || summary["target_currency"] != "USD" || summary["exchange_rate"] != "0.14" {
		t.Fatalf("unexpected fx/base summary values: %+v", summary)
	}

	// 2. GET /acquiring/payments with filters returns latest_verify_status and sanitized summary
	w = doOpsJSON(t, r, http.MethodGet, "/api/v1/channel/needtoken-ops/acquiring/payments?provider_type=moincash&status=pending&order_no=NT_OPS_001&provider_ref=sess-ops-refresh-1&payment_environment=sandbox&page=1&page_size=10", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list acquiring payments failed: %d %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "should-not-leak-in-summary") {
		t.Fatalf("acquiring payments leaked unexpected payload field")
	}
	var payResp struct {
		Data opscontract.AcquiringPaymentsResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payResp); err != nil {
		t.Fatalf("decode payments: %v", err)
	}
	if payResp.Data.Total != 1 || len(payResp.Data.Items) != 1 {
		t.Fatalf("unexpected payments result: %+v", payResp.Data)
	}
	item := payResp.Data.Items[0]
	if item.OrderNo != "NT_OPS_001" || item.ChannelName != "MoinCash Sandbox" || item.PaymentEnvironment != "sandbox" || item.LatestVerifyStatus != "signature_invalid" {
		t.Fatalf("unexpected payment item: %+v", item)
	}

	// 3. POST /acquiring/payments/:id/refresh triggers CapturePayment and settles payment
	w = doOpsJSON(t, r, http.MethodPost, fmt.Sprintf("/api/v1/channel/needtoken-ops/acquiring/payments/%d/refresh", payment.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("refresh acquiring payment failed: %d %s", w.Code, w.Body.String())
	}
	var refreshResp struct {
		Data opscontract.AcquiringPayment `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &refreshResp); err != nil {
		t.Fatalf("decode refresh payment: %v", err)
	}
	if refreshResp.Data.Status != constants.PaymentStatusSuccess || refreshResp.Data.CallbackAt == nil {
		t.Fatalf("expected refreshed payment success with callback_at, got %+v", refreshResp.Data)
	}

	// 4. GET /acquiring/webhook-logs returns filtered logs with sanitized headers and raw_body
	w = doOpsJSON(t, r, http.MethodGet, fmt.Sprintf("/api/v1/channel/needtoken-ops/acquiring/webhook-logs?provider_type=moincash&channel_id=%d&order_no=NT_OPS_001&event_id=evt-ops-log-1&verify_status=signature_invalid", channel.ID), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list webhook logs failed: %d %s", w.Code, w.Body.String())
	}
	var logResp struct {
		Data opscontract.AcquiringWebhookLogsResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &logResp); err != nil {
		t.Fatalf("decode webhook logs: %v", err)
	}
	if logResp.Data.Total != 1 || len(logResp.Data.Items) != 1 {
		t.Fatalf("unexpected webhook logs result: %+v", logResp.Data)
	}
	if logResp.Data.Items[0].HTTPStatus != http.StatusUnauthorized || logResp.Data.Items[0].RawBody != `{"id":"evt-ops-log-1"}` {
		t.Fatalf("unexpected webhook log item: %+v", logResp.Data.Items[0])
	}
}

func setupDisplaySettingsTestEnv(t *testing.T) (*gin.Engine, *settingsapp.Service) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dsn := fmt.Sprintf("file:opsbridge_display_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)

	if err := db.AutoMigrate(&settingsgormstore.SettingRecord{}); err != nil {
		t.Fatalf("auto migrate settings: %v", err)
	}

	settingsSvc := settingsapp.NewService(settingsgormstore.New(db))
	handler := NewHandler(&container.Container{
		SettingService: settingsSvc,
	})

	router := gin.New()
	router.GET("/api/v1/channel/needtoken-ops/display-settings", handler.DisplaySettings)
	router.PATCH("/api/v1/channel/needtoken-ops/display-settings", handler.UpdateDisplaySettings)
	return router, settingsSvc
}

func TestOpsBridgeDisplaySettingsHTTPAndSiteConfigPreservation(t *testing.T) {
	router, settingsSvc := setupDisplaySettingsTestEnv(t)

	emptyLocalized := map[string]string{"zh-CN": "", "zh-TW": "", "en-US": ""}

	// 1. Cold start without site_config defaults to fiat_cards_only and empty footer maps.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/channel/needtoken-ops/display-settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET cold start status = %d body = %s", rec.Code, rec.Body.String())
	}
	var env struct {
		StatusCode int                         `json:"status_code"`
		Data       opscontract.DisplaySettings `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if env.StatusCode != 0 ||
		env.Data.Source != "storefront" ||
		env.Data.Freshness != "fresh" ||
		env.Data.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeFiatCardsOnly ||
		!reflect.DeepEqual(env.Data.FooterCopyright, emptyLocalized) ||
		!reflect.DeepEqual(env.Data.FooterLegalEntity, emptyLocalized) {
		t.Fatalf("unexpected cold start payload: %+v", env)
	}

	// 2. Seed existing site_config keys to ensure PATCH preserves every sibling field.
	if _, err := settingsSvc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"currency": "CNY",
		"brand": map[string]interface{}{
			"site_name": "NeedToken.AI",
			"site_url":  "https://needtoken.ai",
		},
		"needtoken_pricing": map[string]interface{}{
			"default_display_currency": "USD",
			"usd_cny_rate":             "7.25",
		},
		"needtoken_support": map[string]interface{}{
			"enabled":        true,
			"business_email": "business@needtoken.ai",
		},
	}); err != nil {
		t.Fatalf("seed site_config: %v", err)
	}

	// 3. Cycle through all 3 valid modes via PATCH and verify both GET and GetConfig().
	for _, want := range []string{
		opscontract.HomePaymentBadgesModeAll,
		opscontract.HomePaymentBadgesModeHidden,
		opscontract.HomePaymentBadgesModeFiatCardsOnly,
	} {
		body, _ := json.Marshal(map[string]string{"home_payment_badges_mode": want})
		patchRec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/channel/needtoken-ops/display-settings", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(patchRec, req)
		if patchRec.Code != http.StatusOK {
			t.Fatalf("PATCH(%s) status = %d body = %s", want, patchRec.Code, patchRec.Body.String())
		}
		var patchEnv struct {
			StatusCode int                         `json:"status_code"`
			Data       opscontract.DisplaySettings `json:"data"`
		}
		if err := json.Unmarshal(patchRec.Body.Bytes(), &patchEnv); err != nil {
			t.Fatalf("decode PATCH(%s): %v", want, err)
		}
		if patchEnv.Data.HomePaymentBadgesMode != want {
			t.Fatalf("PATCH(%s) returned mode %q", want, patchEnv.Data.HomePaymentBadgesMode)
		}

		// Verify public config projection reflects the latest value and keeps all sibling keys.
		pubCfg, err := settingsSvc.GetConfig(nil)
		if err != nil {
			t.Fatalf("GetConfig after PATCH(%s): %v", want, err)
		}
		display := pubCfg["needtoken_display"].(map[string]interface{})
		if display["home_payment_badges_mode"] != want {
			t.Fatalf("public config mode = %v, want %q", display["home_payment_badges_mode"], want)
		}
		brand := pubCfg["brand"].(map[string]interface{})
		if brand["site_name"] != "NeedToken.AI" || pubCfg["currency"] != "CNY" {
			t.Fatalf("sibling site_config keys mutated: brand=%#v currency=%v", brand, pubCfg["currency"])
		}
		pricing := pubCfg["needtoken_pricing"].(map[string]interface{})
		if pricing["default_display_currency"] != "USD" || pricing["usd_cny_rate"] != "7.25" {
			t.Fatalf("sibling needtoken_pricing mutated: %#v", pricing)
		}
	}

	// 4. PATCH footer fields only -> preserves home_payment_badges_mode and sibling keys.
	footerPatch := `{"footer_copyright":{"zh-CN":"  © {year}\r\nNeedToken.AI 版权所有  ","en-US":"© {year} NeedToken.AI. All rights reserved."},"footer_legal_entity":{"zh-CN":"由 NeedToken Technology Limited 运营\r\n\r\n香港中环示例大厦 1001 室","en-US":"Operated by NeedToken Technology Limited (Reg. No. 12345678)\nRoom 1001, Example Tower, Hong Kong"}}`
	footerRec := httptest.NewRecorder()
	footerReq := httptest.NewRequest(http.MethodPatch, "/api/v1/channel/needtoken-ops/display-settings", bytes.NewBufferString(footerPatch))
	footerReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(footerRec, footerReq)
	if footerRec.Code != http.StatusOK {
		t.Fatalf("PATCH(footer) status = %d body = %s", footerRec.Code, footerRec.Body.String())
	}
	var footerEnv struct {
		StatusCode int                         `json:"status_code"`
		Data       opscontract.DisplaySettings `json:"data"`
	}
	if err := json.Unmarshal(footerRec.Body.Bytes(), &footerEnv); err != nil {
		t.Fatalf("decode footer PATCH: %v", err)
	}
	wantCopyright := map[string]string{
		"zh-CN": "© {year} NeedToken.AI 版权所有",
		"zh-TW": "",
		"en-US": "© {year} NeedToken.AI. All rights reserved.",
	}
	wantEntity := map[string]string{
		"zh-CN": "由 NeedToken Technology Limited 运营\n香港中环示例大厦 1001 室",
		"zh-TW": "",
		"en-US": "Operated by NeedToken Technology Limited (Reg. No. 12345678)\nRoom 1001, Example Tower, Hong Kong",
	}
	if footerEnv.Data.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeFiatCardsOnly ||
		!reflect.DeepEqual(footerEnv.Data.FooterCopyright, wantCopyright) ||
		!reflect.DeepEqual(footerEnv.Data.FooterLegalEntity, wantEntity) {
		t.Fatalf("footer PATCH response = %+v", footerEnv.Data)
	}

	// 5. PATCH payment badges mode only -> preserves previously saved footer fields.
	modeOnlyRec := httptest.NewRecorder()
	modeOnlyReq := httptest.NewRequest(http.MethodPatch, "/api/v1/channel/needtoken-ops/display-settings", bytes.NewBufferString(`{"home_payment_badges_mode":"all"}`))
	modeOnlyReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(modeOnlyRec, modeOnlyReq)
	if modeOnlyRec.Code != http.StatusOK {
		t.Fatalf("PATCH(mode only) status = %d body = %s", modeOnlyRec.Code, modeOnlyRec.Body.String())
	}
	var modeOnlyEnv struct {
		Data opscontract.DisplaySettings `json:"data"`
	}
	if err := json.Unmarshal(modeOnlyRec.Body.Bytes(), &modeOnlyEnv); err != nil {
		t.Fatalf("decode mode-only PATCH: %v", err)
	}
	if modeOnlyEnv.Data.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeAll ||
		!reflect.DeepEqual(modeOnlyEnv.Data.FooterCopyright, wantCopyright) ||
		!reflect.DeepEqual(modeOnlyEnv.Data.FooterLegalEntity, wantEntity) {
		t.Fatalf("mode-only PATCH unexpectedly altered footer: %+v", modeOnlyEnv.Data)
	}

	// 6. Reject empty PATCH, invalid enums, null fields, unknown locales, over-limit/control chars with HTTP 400.
	for _, payload := range []string{
		`{}`,
		`{"home_payment_badges_mode":"crypto_only"}`,
		`{"home_payment_badges_mode":""}`,
		`{"home_payment_badges_mode":null}`,
		`{"footer_copyright":null}`,
		`{"footer_copyright":{"zh-CN":null}}`,
		`{"footer_copyright":{"zh-CN":123}}`,
		`{"footer_copyright":{"ja-JP":"© 2026"}}`,
		`{"footer_copyright":{"en-US":"bad\u0000ctrl"}}`,
		`{"footer_legal_entity":null}`,
		`{"footer_legal_entity":{"en-US":"line1\nline2\nline3"}}`,
		`{"footer_legal_entity":{"en-US":"line1\tline2"}}`,
		`not-json`,
	} {
		badRec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPatch, "/api/v1/channel/needtoken-ops/display-settings", bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(badRec, req)
		if badRec.Code != http.StatusBadRequest {
			t.Fatalf("PATCH(%s) status = %d, want 400, body = %s", payload, badRec.Code, badRec.Body.String())
		}
	}

	// Verify rejected PATCHes did not alter stored display settings.
	checkRec := httptest.NewRecorder()
	router.ServeHTTP(checkRec, httptest.NewRequest(http.MethodGet, "/api/v1/channel/needtoken-ops/display-settings", nil))
	var checkEnv struct {
		Data opscontract.DisplaySettings `json:"data"`
	}
	if err := json.Unmarshal(checkRec.Body.Bytes(), &checkEnv); err != nil {
		t.Fatalf("decode GET after invalid PATCH: %v", err)
	}
	if checkEnv.Data.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeAll ||
		!reflect.DeepEqual(checkEnv.Data.FooterCopyright, wantCopyright) ||
		!reflect.DeepEqual(checkEnv.Data.FooterLegalEntity, wantEntity) {
		t.Fatalf("invalid PATCH mutated stored settings: %+v", checkEnv.Data)
	}

	// 7. Explicitly clear footer fields via empty localized maps while preserving mode.
	clearRec := httptest.NewRecorder()
	clearReq := httptest.NewRequest(
		http.MethodPatch,
		"/api/v1/channel/needtoken-ops/display-settings",
		bytes.NewBufferString(`{"footer_copyright":{"zh-CN":"","zh-TW":"","en-US":""},"footer_legal_entity":{"zh-CN":"","zh-TW":"","en-US":""}}`),
	)
	clearReq.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(clearRec, clearReq)
	if clearRec.Code != http.StatusOK {
		t.Fatalf("PATCH(clear footer) status = %d body = %s", clearRec.Code, clearRec.Body.String())
	}
	var clearEnv struct {
		Data opscontract.DisplaySettings `json:"data"`
	}
	if err := json.Unmarshal(clearRec.Body.Bytes(), &clearEnv); err != nil {
		t.Fatalf("decode clear PATCH: %v", err)
	}
	if clearEnv.Data.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeAll ||
		!reflect.DeepEqual(clearEnv.Data.FooterCopyright, emptyLocalized) ||
		!reflect.DeepEqual(clearEnv.Data.FooterLegalEntity, emptyLocalized) {
		t.Fatalf("clear footer PATCH failed: %+v", clearEnv.Data)
	}
}

func TestDisplaySettingsStoreAdapterInvalidatesPublicConfigCacheOnWrite(t *testing.T) {
	_, settingsSvc := setupDisplaySettingsTestEnv(t)

	invalidations := 0
	adapter := &displaySettingsStoreAdapter{
		settings: settingsSvc,
		invalidatePublicConfig: func(context.Context) error {
			invalidations++
			return nil
		},
	}

	badMode := "crypto_only"
	if _, err := adapter.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{}); err != opscontract.ErrInvalidInput {
		t.Fatalf("expected ErrInvalidInput on empty update, got %v", err)
	}
	if _, err := adapter.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{HomePaymentBadgesMode: &badMode}); err != opscontract.ErrInvalidInput {
		t.Fatalf("expected ErrInvalidInput on invalid mode, got %v", err)
	}
	if _, err := adapter.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
		FooterLegalEntity: map[string]string{"en-US": "line1\nline2\nline3"},
	}); err != opscontract.ErrInvalidInput {
		t.Fatalf("expected ErrInvalidInput on >2 lines, got %v", err)
	}
	if invalidations != 0 {
		t.Fatalf("cache invalidation count = %d after failed writes, want 0", invalidations)
	}

	// Successful write must invalidate public config cache immediately.
	allMode := opscontract.HomePaymentBadgesModeAll
	updated, err := adapter.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
		HomePaymentBadgesMode: &allMode,
	})
	if err != nil {
		t.Fatalf("UpdateDisplaySettings(mode) failed: %v", err)
	}
	if updated.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeAll {
		t.Fatalf("updated mode = %q, want %q", updated.HomePaymentBadgesMode, opscontract.HomePaymentBadgesModeAll)
	}
	if invalidations != 1 {
		t.Fatalf("cache invalidation count = %d after successful write, want 1", invalidations)
	}

	// Footer-only write must preserve mode and invalidate cache immediately.
	updatedFooter, err := adapter.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
		FooterCopyright: map[string]string{"en-US": "© {year} NeedToken.AI"},
	})
	if err != nil {
		t.Fatalf("UpdateDisplaySettings(footer) failed: %v", err)
	}
	if updatedFooter.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeAll ||
		updatedFooter.FooterCopyright["en-US"] != "© {year} NeedToken.AI" {
		t.Fatalf("unexpected updated footer payload: %+v", updatedFooter)
	}
	if invalidations != 2 {
		t.Fatalf("cache invalidation count = %d after footer write, want 2", invalidations)
	}
}

func TestAcquiringStoreAdapterInvalidatesCapabilityCacheOnUpsert(t *testing.T) {
	dsn := fmt.Sprintf("file:opsbridge_cap_cache_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&paymentdomain.PaymentChannel{}, &settingsgormstore.SettingRecord{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"environment": "sandbox",
			"methods": []map[string]any{
				{"method": "usdt-trc20", "category": "crypto", "symbol": "USDT", "network": "tron"},
				{"method": "card", "category": "fiat"},
			},
		})
	}))
	defer server.Close()

	channelStore := paymentgormstore.NewChannelStore(db)
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", moincashadapter.NewMoinCashAdapter())
	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		ChannelStore:            channelStore,
		SettingService:          settingsapp.NewService(settingsgormstore.New(db)),
		PaymentProviderRegistry: reg,
	})
	adapter := &acquiringStoreAdapter{
		channels: channelStore,
		payments: paymentSvc,
	}

	active := true
	created, err := adapter.UpsertChannel(opscontract.UpsertAcquiringChannelInput{
		OpsChannelRef:      "ops_moin_sbx",
		Name:               "MoinCash Sandbox",
		ProviderType:       constants.PaymentProviderMoinCash,
		ChannelType:        "unified",
		InteractionMode:    constants.PaymentInteractionRedirect,
		PaymentEnvironment: "sandbox",
		IsActive:           &active,
		ConfigJSON: map[string]any{
			"api_url":        server.URL,
			"api_key":        "ck_test_ops_cache_key_1234",
			"webhook_secret": "whsec_ops_cache_secret_123456",
			"ui_mode":        "embedded",
		},
	})
	if err != nil {
		t.Fatalf("UpsertChannel(create) failed: %v", err)
	}

	// 首次拉取填充能力缓存
	if _, err := paymentSvc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{}); err != nil {
		t.Fatalf("GetAvailableChannels(1) failed: %v", err)
	}
	if hits != 1 {
		t.Fatalf("hits = %d, want 1", hits)
	}
	// 再次拉取命中缓存
	if _, err := paymentSvc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{}); err != nil {
		t.Fatalf("GetAvailableChannels(2) failed: %v", err)
	}
	if hits != 1 {
		t.Fatalf("hits = %d after cached call, want 1", hits)
	}

	// OPS 更新渠道配置必须触发 InvalidateChannelCapabilityCache，下一次请求立即重新拉取
	if _, err := adapter.UpsertChannel(opscontract.UpsertAcquiringChannelInput{
		ID:                 created.ID,
		OpsChannelRef:      "ops_moin_sbx",
		Name:               "MoinCash Sandbox",
		ProviderType:       constants.PaymentProviderMoinCash,
		ChannelType:        "unified",
		InteractionMode:    constants.PaymentInteractionRedirect,
		PaymentEnvironment: "sandbox",
		IsActive:           &active,
		ConfigJSON: map[string]any{
			"api_url":               server.URL,
			"api_key":               "ck_test_ops_cache_key_1234",
			"webhook_secret":        "whsec_ops_cache_secret_123456",
			"ui_mode":               "embedded",
			"payment_method_filter": map[string]any{"include": []string{"usdt-trc20"}},
		},
	}); err != nil {
		t.Fatalf("UpsertChannel(update) failed: %v", err)
	}

	channels, err := paymentSvc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{})
	if err != nil {
		t.Fatalf("GetAvailableChannels(3) failed: %v", err)
	}
	if hits != 2 {
		t.Fatalf("hits = %d after ops upsert invalidation, want 2", hits)
	}
	if len(channels) != 1 {
		t.Fatalf("channels len = %d, want 1", len(channels))
	}
	methods, _ := channels[0]["supported_methods"].([]paymentcontract.GatewayCapabilityMethod)
	if len(methods) != 1 || methods[0].Method != "usdt-trc20" {
		t.Fatalf("supported_methods after ops filter update = %#v, want [usdt-trc20]", methods)
	}
}

func TestIsSensitiveChannelConfigKeyAndMergeSemantics(t *testing.T) {
	sensitiveKeys := []string{
		"api_key",
		"API_KEY",
		"api_secret",
		"webhook_secret",
		"secret_key",
		"app_secret",
		"notify_secret",
		"mch_secret",
		"merchant_key",
		"private_key",
		"merchant_private_key",
		"public_key",
		"alipay_public_key",
		"wechat_public_key",
		"wechatpay_public_key",
		"platform_public_key",
		"api_v3_key",
		"client_secret",
		"access_token",
		"auth_token",
		"merchant_token",
		"token",
		"password",
		"cert_pem",
		"key_pem",
		"hmac_secret",
		"signing_secret",
		"custom_secret_field",
		"vendor_private_material",
		"gateway_password_v2",
		"service_bearer_token",
		"secondary_api_key",
		"custom_cert_pem",
		"_ops_channel_ref",
	}
	for _, k := range sensitiveKeys {
		if !isSensitiveChannelConfigKey(k) {
			t.Fatalf("expected %q to be classified as sensitive", k)
		}
	}

	publicKeys := []string{
		"payment_method_filter",
		"target_currency",
		"exchange_rate",
		"allowed_currencies",
		"checkout_base_url",
		"return_url",
		"cancel_url",
		"notify_url",
		"remark",
		"ui_mode",
		"amount_precision",
		"api_url",
		"gateway_url",
	}
	for _, k := range publicKeys {
		if isSensitiveChannelConfigKey(k) {
			t.Fatalf("expected %q to be classified as non-sensitive public key", k)
		}
	}

	existing := jsonmap.JSON{
		"_ops_channel_ref":      "ops_ref_1",
		"api_key":               "ck_test_keep_me",
		"webhook_secret":        "whsec_keep_me_123456",
		"private_key":           "-----BEGIN PRIVATE KEY-----",
		"alipay_public_key":     "-----BEGIN PUBLIC KEY-----",
		"payment_method_filter": `{"include":["card"]}`,
		"target_currency":       "USD",
		"exchange_rate":         "7.25",
		"remark":                "old remark",
		"cancel_url":            "https://needtoken.ai/cancel",
	}
	incoming := map[string]any{
		"api_key":               "",
		"webhook_secret":        nil,
		"private_key":           "   ",
		"alipay_public_key":     "",
		"_ops_channel_ref":      "",
		"payment_method_filter": "",
		"target_currency":       "   ",
		"remark":                nil,
		// exchange_rate and cancel_url intentionally omitted (legacy OPS compatibility)
	}

	merged := mergeAcquiringChannelConfig(existing, incoming)
	for _, preservedSecret := range []string{"_ops_channel_ref", "api_key", "webhook_secret", "private_key", "alipay_public_key"} {
		if merged[preservedSecret] != existing[preservedSecret] {
			t.Fatalf("sensitive/internal key %q must be preserved, got %#v want %#v", preservedSecret, merged[preservedSecret], existing[preservedSecret])
		}
	}
	for _, clearedPublic := range []string{"payment_method_filter", "target_currency", "remark"} {
		if _, exists := merged[clearedPublic]; exists {
			t.Fatalf("explicitly cleared public key %q must be deleted, got %#v", clearedPublic, merged[clearedPublic])
		}
	}
	for _, omittedPublic := range []string{"exchange_rate", "cancel_url"} {
		if merged[omittedPublic] != existing[omittedPublic] {
			t.Fatalf("omitted public key %q must remain unchanged, got %#v want %#v", omittedPublic, merged[omittedPublic], existing[omittedPublic])
		}
	}
}

func TestAcquiringStoreAdapterClearPublicChannelConfigPreservesSecretsAndRestoresCapabilities(t *testing.T) {
	dsn := fmt.Sprintf("file:opsbridge_clear_pub_cfg_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	if err := db.AutoMigrate(&paymentdomain.PaymentChannel{}, &settingsgormstore.SettingRecord{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	var mu sync.Mutex
	capabilityHits := 0
	getCapabilityHits := func() int {
		mu.Lock()
		defer mu.Unlock()
		return capabilityHits
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		capabilityHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"environment": "sandbox",
			"methods": []map[string]any{
				{"method": "usdt-trc20", "category": "crypto", "displayName": "USDT (TRC20)", "symbol": "USDT", "network": "tron", "currencies": []string{"USD"}},
				{"method": "usdt-erc20", "category": "crypto", "displayName": "USDT (ERC20)", "symbol": "USDT", "network": "ethereum", "currencies": []string{"USD"}},
				{"method": "usdc-erc20", "category": "crypto", "displayName": "USDC (ERC20)", "symbol": "USDC", "network": "ethereum", "currencies": []string{"USD"}},
				{"method": "card", "category": "fiat", "displayName": "Bank Card", "currencies": []string{"USD"}},
			},
		})
	}))
	defer server.Close()

	channelStore := paymentgormstore.NewChannelStore(db)
	moinAdapter := moincashadapter.NewMoinCashAdapter()
	discoverer, ok := moinAdapter.(paymentcontract.GatewayCapabilityDiscoverer)
	if !ok {
		t.Fatalf("moincash adapter must implement GatewayCapabilityDiscoverer")
	}
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", moinAdapter)
	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		ChannelStore:            channelStore,
		SettingService:          settingsapp.NewService(settingsgormstore.New(db)),
		PaymentProviderRegistry: reg,
	})

	publicConfigInvalidations := 0
	adapter := &acquiringStoreAdapter{
		channels: channelStore,
		payments: paymentSvc,
		invalidatePublicConfig: func(context.Context) error {
			publicConfigInvalidations++
			return nil
		},
	}

	const (
		origAPIKey        = "ck_test_moin_preserve_secret_123456"
		origWebhookSecret = "whsec_moin_preserve_secret_abcdef123456"
		cardOnlyFilter    = `{"include":["card"]}`
	)
	active := true

	// Scenario 1: sync payment_method_filter = '{"include":["card"]}' + api_key + webhook_secret.
	// Expect stored filter, summary echo, and DiscoverCapabilities / GetAvailableChannels returning only card.
	created, err := adapter.UpsertChannel(opscontract.UpsertAcquiringChannelInput{
		OpsChannelRef:      "ops_moin_clear_test",
		Name:               "MoinCash Sandbox",
		ProviderType:       constants.PaymentProviderMoinCash,
		ChannelType:        "unified",
		InteractionMode:    constants.PaymentInteractionRedirect,
		PaymentEnvironment: "sandbox",
		IsActive:           &active,
		ConfigJSON: map[string]any{
			"api_url":               server.URL,
			"api_key":               origAPIKey,
			"webhook_secret":        origWebhookSecret,
			"ui_mode":               "embedded",
			"payment_method_filter": cardOnlyFilter,
			"remark":                "initial remark",
		},
	})
	if err != nil {
		t.Fatalf("Scenario 1 UpsertChannel failed: %v", err)
	}
	if publicConfigInvalidations != 1 {
		t.Fatalf("Scenario 1 publicConfigInvalidations = %d, want 1", publicConfigInvalidations)
	}
	if created.ConfigSummary["payment_method_filter"] != cardOnlyFilter {
		t.Fatalf("Scenario 1 ConfigSummary[payment_method_filter] = %q, want %q", created.ConfigSummary["payment_method_filter"], cardOnlyFilter)
	}

	stored, err := channelStore.GetByID(created.ID)
	if err != nil || stored == nil {
		t.Fatalf("Scenario 1 load channel: stored=%v err=%v", stored, err)
	}
	if stored.ConfigJSON["payment_method_filter"] != cardOnlyFilter {
		t.Fatalf("Scenario 1 stored payment_method_filter = %#v, want %q", stored.ConfigJSON["payment_method_filter"], cardOnlyFilter)
	}

	discovered, err := discoverer.DiscoverCapabilities(context.Background(), stored.ConfigJSON, "USD")
	if err != nil {
		t.Fatalf("Scenario 1 DiscoverCapabilities failed: %v", err)
	}
	if len(discovered) != 1 || discovered[0].Method != "card" {
		t.Fatalf("Scenario 1 DiscoverCapabilities methods = %#v, want only [card]", discovered)
	}

	channels, err := paymentSvc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{})
	if err != nil {
		t.Fatalf("Scenario 1 GetAvailableChannels failed: %v", err)
	}
	if len(channels) != 1 {
		t.Fatalf("Scenario 1 channels len = %d, want 1", len(channels))
	}
	methods, _ := channels[0]["supported_methods"].([]paymentcontract.GatewayCapabilityMethod)
	if len(methods) != 1 || methods[0].Method != "card" {
		t.Fatalf("Scenario 1 supported_methods = %#v, want only [card]", methods)
	}
	if got := getCapabilityHits(); got != 2 {
		t.Fatalf("Scenario 1 capabilityHits = %d, want 2 (1 direct + 1 cached service fetch)", got)
	}

	// Scenario 3 (run before clearing): sync without payment_method_filter key (legacy OPS payload).
	// Expect existing payment_method_filter and secrets to remain intact.
	legacyUpdated, err := adapter.UpsertChannel(opscontract.UpsertAcquiringChannelInput{
		ID:                 created.ID,
		OpsChannelRef:      "ops_moin_clear_test",
		Name:               "MoinCash Sandbox Legacy Sync",
		ProviderType:       constants.PaymentProviderMoinCash,
		ChannelType:        "unified",
		InteractionMode:    constants.PaymentInteractionRedirect,
		PaymentEnvironment: "sandbox",
		IsActive:           &active,
		ConfigJSON: map[string]any{
			"api_url": server.URL,
			"ui_mode": "embedded",
		},
	})
	if err != nil {
		t.Fatalf("Scenario 3 UpsertChannel (omitted key) failed: %v", err)
	}
	if legacyUpdated.ConfigSummary["payment_method_filter"] != cardOnlyFilter {
		t.Fatalf("Scenario 3 ConfigSummary[payment_method_filter] = %q, want preserved %q", legacyUpdated.ConfigSummary["payment_method_filter"], cardOnlyFilter)
	}
	stored, err = channelStore.GetByID(created.ID)
	if err != nil || stored == nil {
		t.Fatalf("Scenario 3 load channel: stored=%v err=%v", stored, err)
	}
	if stored.ConfigJSON["payment_method_filter"] != cardOnlyFilter {
		t.Fatalf("Scenario 3 stored payment_method_filter = %#v, want preserved %q", stored.ConfigJSON["payment_method_filter"], cardOnlyFilter)
	}
	if stored.ConfigJSON["api_key"] != origAPIKey || stored.ConfigJSON["webhook_secret"] != origWebhookSecret {
		t.Fatalf("Scenario 3 secrets mutated: api_key=%#v webhook_secret=%#v", stored.ConfigJSON["api_key"], stored.ConfigJSON["webhook_secret"])
	}
	channels, err = paymentSvc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{})
	if err != nil {
		t.Fatalf("Scenario 3 GetAvailableChannels failed: %v", err)
	}
	methods, _ = channels[0]["supported_methods"].([]paymentcontract.GatewayCapabilityMethod)
	if len(methods) != 1 || methods[0].Method != "card" {
		t.Fatalf("Scenario 3 supported_methods = %#v, want still only [card]", methods)
	}
	if got := getCapabilityHits(); got != 3 {
		t.Fatalf("Scenario 3 capabilityHits = %d, want 3", got)
	}
	if publicConfigInvalidations != 2 {
		t.Fatalf("Scenario 3 publicConfigInvalidations = %d, want 2", publicConfigInvalidations)
	}

	// Scenario 2: sync with explicit payment_method_filter = "" and remark = nil, while api_key = "" and webhook_secret omitted.
	// Expect payment_method_filter & remark deleted from ConfigJSON, caches invalidated, all 4 methods restored, and both secrets intact.
	cleared, err := adapter.UpsertChannel(opscontract.UpsertAcquiringChannelInput{
		ID:                 created.ID,
		OpsChannelRef:      "ops_moin_clear_test",
		Name:               "MoinCash Sandbox",
		ProviderType:       constants.PaymentProviderMoinCash,
		ChannelType:        "unified",
		InteractionMode:    constants.PaymentInteractionRedirect,
		PaymentEnvironment: "sandbox",
		IsActive:           &active,
		ConfigJSON: map[string]any{
			"api_url":               server.URL,
			"api_key":               "",
			"ui_mode":               "embedded",
			"payment_method_filter": "",
			"remark":                nil,
		},
	})
	if err != nil {
		t.Fatalf("Scenario 2 UpsertChannel (clear public config) failed: %v", err)
	}
	if publicConfigInvalidations != 3 {
		t.Fatalf("Scenario 2 publicConfigInvalidations = %d, want 3", publicConfigInvalidations)
	}
	if _, exists := cleared.ConfigSummary["payment_method_filter"]; exists {
		t.Fatalf("Scenario 2 ConfigSummary still contains payment_method_filter: %+v", cleared.ConfigSummary)
	}
	if _, exists := cleared.ConfigSummary["remark"]; exists {
		t.Fatalf("Scenario 2 ConfigSummary still contains remark: %+v", cleared.ConfigSummary)
	}

	stored, err = channelStore.GetByID(created.ID)
	if err != nil || stored == nil {
		t.Fatalf("Scenario 2 load channel: stored=%v err=%v", stored, err)
	}
	if _, exists := stored.ConfigJSON["payment_method_filter"]; exists {
		t.Fatalf("Scenario 2 payment_method_filter must be deleted from ConfigJSON, got %#v", stored.ConfigJSON["payment_method_filter"])
	}
	if _, exists := stored.ConfigJSON["remark"]; exists {
		t.Fatalf("Scenario 2 remark must be deleted from ConfigJSON, got %#v", stored.ConfigJSON["remark"])
	}
	if stored.ConfigJSON["api_key"] != origAPIKey {
		t.Fatalf("Scenario 2 api_key lost or mutated: got %#v, want %q", stored.ConfigJSON["api_key"], origAPIKey)
	}
	if stored.ConfigJSON["webhook_secret"] != origWebhookSecret {
		t.Fatalf("Scenario 2 webhook_secret lost or mutated: got %#v, want %q", stored.ConfigJSON["webhook_secret"], origWebhookSecret)
	}

	discovered, err = discoverer.DiscoverCapabilities(context.Background(), stored.ConfigJSON, "USD")
	if err != nil {
		t.Fatalf("Scenario 2 DiscoverCapabilities failed: %v", err)
	}
	if len(discovered) != 4 {
		t.Fatalf("Scenario 2 DiscoverCapabilities len = %d (%#v), want 4", len(discovered), discovered)
	}

	channels, err = paymentSvc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{})
	if err != nil {
		t.Fatalf("Scenario 2 GetAvailableChannels failed: %v", err)
	}
	if got := getCapabilityHits(); got != 5 {
		t.Fatalf("Scenario 2 capabilityHits = %d, want 5 (cache must be invalidated)", got)
	}
	if len(channels) != 1 {
		t.Fatalf("Scenario 2 channels len = %d, want 1", len(channels))
	}
	methods, _ = channels[0]["supported_methods"].([]paymentcontract.GatewayCapabilityMethod)
	if len(methods) != 4 {
		t.Fatalf("Scenario 2 supported_methods len = %d (%#v), want all 4 methods restored", len(methods), methods)
	}
	gotMethods := make(map[string]bool, len(methods))
	for _, m := range methods {
		gotMethods[m.Method] = true
	}
	for _, wantMethod := range []string{"usdt-trc20", "usdt-erc20", "usdc-erc20", "card"} {
		if !gotMethods[wantMethod] {
			t.Fatalf("Scenario 2 missing expected method %q in %#v", wantMethod, methods)
		}
	}
}

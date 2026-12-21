package integrationtest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	promotiondomain "github.com/dujiao-next/internal/modules/promotion/domain"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	producthttp "github.com/dujiao-next/internal/modules/catalog/product/transport/http"
	productpresenter "github.com/dujiao-next/internal/modules/catalog/product/transport/presenter"
	contentcontract "github.com/dujiao-next/internal/modules/content/contract"
	promotionapp "github.com/dujiao-next/internal/modules/promotion/application"
	promotiongormstore "github.com/dujiao-next/internal/modules/promotion/infrastructure/gormstore"
	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type staticPublicProductQueries struct {
	product productdomain.Product
}

func (s staticPublicProductQueries) ListPublicForTenant(reseller.TenantContext, string, string, int, int) ([]productdomain.Product, int64, error) {
	return []productdomain.Product{s.product}, 1, nil
}

func (s staticPublicProductQueries) GetPublicBySlugForTenant(reseller.TenantContext, string) (*productdomain.Product, error) {
	product := s.product
	return &product, nil
}

func (staticPublicProductQueries) ApplyAutoStockCounts([]productdomain.Product) error {
	return nil
}

type emptyRelatedPostReader struct{}

func (emptyRelatedPostReader) ListPostsForProduct(context.Context, uint, int) ([]contentcontract.RelatedPost, error) {
	return nil, nil
}

func TestPublicProductHTTPPromotionUsesDisplayPrice(t *testing.T) {
	gin.SetMode(gin.TestMode)
	dsn := fmt.Sprintf("file:catalog_public_product_display_price_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&promotiondomain.Promotion{}); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}

	promotion := promotiondomain.Promotion{
		Name:       "fixed-10",
		ScopeType:  constants.ScopeTypeProduct,
		ScopeRefID: 1,
		Type:       constants.PromotionTypeFixed,
		Value:      money.FromDecimal(decimal.NewFromInt(10)),
		MinAmount:  money.FromDecimal(decimal.Zero),
		IsActive:   true,
	}
	if err := db.Create(&promotion).Error; err != nil {
		t.Fatalf("create promotion failed: %v", err)
	}

	queries := staticPublicProductQueries{product: productdomain.Product{
		ID:          1,
		Slug:        "display-price",
		PriceAmount: money.FromDecimal(decimal.RequireFromString("59.90")),
		SKUs: []productdomain.ProductSKU{
			{
				ID:          21,
				IsActive:    true,
				SortOrder:   100,
				PriceAmount: money.FromDecimal(decimal.RequireFromString("89.90")),
			},
			{
				ID:          22,
				IsActive:    true,
				SortOrder:   10,
				PriceAmount: money.FromDecimal(decimal.RequireFromString("49.90")),
			},
		},
	}}
	promotions := promotionapp.NewService(promotiongormstore.New(db))
	handler := producthttp.NewPublicHandler(queries, nil, promotions, nil, nil, nil, emptyRelatedPostReader{})

	router := gin.New()
	producthttp.RegisterPublicRoutes(router, handler)
	request := httptest.NewRequest(http.MethodGet, "/products/display-price", nil)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d body=%s", recorder.Code, recorder.Body.String())
	}

	var envelope struct {
		Data productpresenter.Product `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode product response: %v", err)
	}
	if envelope.Data.PromotionPriceAmount == nil {
		t.Fatal("expected promotion price amount")
	}

	expectedDisplay := decimal.RequireFromString("89.90")
	expectedPromotion := decimal.RequireFromString("79.90")
	if !envelope.Data.PriceAmount.Decimal.Equal(expectedDisplay) {
		t.Fatalf("expected display price %s, got %s", expectedDisplay, envelope.Data.PriceAmount.String())
	}
	if !envelope.Data.PromotionPriceAmount.Decimal.Equal(expectedPromotion) {
		t.Fatalf("expected promotion display price %s, got %s", expectedPromotion, envelope.Data.PromotionPriceAmount.String())
	}
}

type staticResellerPricer struct{}

func (staticResellerPricer) LoadDisplayPricingBatch(reseller.TenantContext, []productdomain.Product) (*reseller.DisplayPricingBatch, error) {
	return &reseller.DisplayPricingBatch{}, nil
}

func (staticResellerPricer) ResolveDisplayPrices(_ reseller.TenantContext, product *productdomain.Product, _ *reseller.DisplayPricingBatch) (*reseller.DisplayPriceResult, error) {
	prices := map[uint]money.Amount{}
	for _, sku := range product.SKUs {
		prices[sku.ID] = money.FromDecimal(sku.PriceAmount.Decimal.Add(decimal.NewFromInt(10)))
	}
	return &reseller.DisplayPriceResult{
		Visible:      true,
		ProductID:    product.ID,
		DisplayPrice: money.FromDecimal(product.PriceAmount.Decimal.Add(decimal.NewFromInt(10))),
		SKUPrices:    prices,
		HiddenSKUIDs: map[uint]bool{},
	}, nil
}

func TestPublicProductHTTPRegionDiscountsMainAndResellerTenant(t *testing.T) {
	gin.SetMode(gin.TestMode)

	prod := productdomain.Product{
		ID:          10,
		Slug:        "gemini-region-public",
		PriceAmount: money.FromDecimal(decimal.RequireFromString("150.00")),
		RegionDiscountsJSON: jsonmap.JSON{
			"mode":               "optional",
			"default_region":     "CL",
			"allow_coupon_stack": false,
			"options": []interface{}{
				map[string]interface{}{
					"region_code":     "CL",
					"label":           map[string]interface{}{"zh-CN": "智利区", "en-US": "Chile"},
					"discount_type":   "fixed",
					"discount_amount": "50.00",
					"enabled":         true,
					"sort_order":      1,
				},
				map[string]interface{}{
					"region_code":     "PH",
					"label":           map[string]interface{}{"zh-CN": "菲区", "en-US": "Philippines"},
					"discount_type":   "fixed",
					"discount_amount": "20.00",
					"enabled":         false,
					"sort_order":      2,
				},
			},
		},
		SKUs: []productdomain.ProductSKU{
			{ID: 101, SKUCode: "DEFAULT", IsActive: true, PriceAmount: money.FromDecimal(decimal.RequireFromString("150.00"))},
		},
	}

	handler := producthttp.NewPublicHandler(
		staticPublicProductQueries{product: prod},
		staticResellerPricer{},
		nil,
		nil,
		nil,
		nil,
		emptyRelatedPostReader{},
	)

	// Main tenant: only enabled option CL exposed
	mainRouter := gin.New()
	producthttp.RegisterPublicRoutes(mainRouter, handler)
	rec := httptest.NewRecorder()
	mainRouter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/gemini-region-public", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("main tenant status=%d body=%s", rec.Code, rec.Body.String())
	}
	var mainEnv struct {
		Data struct {
			RegionDiscounts jsonmap.JSON `json:"region_discounts"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &mainEnv); err != nil {
		t.Fatalf("decode main response: %v", err)
	}
	if mainEnv.Data.RegionDiscounts == nil {
		t.Fatalf("main tenant expected non-null region_discounts, body=%s", rec.Body.String())
	}
	pubOpts := mainEnv.Data.RegionDiscounts["options"].([]interface{})
	if len(pubOpts) != 1 || pubOpts[0].(map[string]interface{})["region_code"] != "CL" {
		t.Fatalf("main tenant expected only enabled CL option, got %#v", pubOpts)
	}

	// Reseller tenant: region_discounts must be hidden (JSON null)
	resellerRouter := gin.New()
	resellerRouter.Use(func(c *gin.Context) {
		ctx := reseller.WithTenantContext(c.Request.Context(), reseller.ResellerTenantContext("partner.example.com", 88, 100, "partner.example.com"))
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	producthttp.RegisterPublicRoutes(resellerRouter, handler)
	rec = httptest.NewRecorder()
	resellerRouter.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/products/gemini-region-public", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("reseller tenant status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resellerRaw struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resellerRaw); err != nil {
		t.Fatalf("decode reseller response: %v", err)
	}
	if string(resellerRaw.Data["region_discounts"]) != "null" {
		t.Fatalf("reseller tenant must hide region_discounts as null, got %s", string(resellerRaw.Data["region_discounts"]))
	}
}

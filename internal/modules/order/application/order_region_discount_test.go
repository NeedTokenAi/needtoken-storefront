package application

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	coupondomain "github.com/dujiao-next/internal/modules/coupon/domain"
	coupongormstore "github.com/dujiao-next/internal/modules/coupon/infrastructure/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	memberlevelapp "github.com/dujiao-next/internal/modules/memberlevel/application"
	memberleveldomain "github.com/dujiao-next/internal/modules/memberlevel/domain"
	memberlevelgormstore "github.com/dujiao-next/internal/modules/memberlevel/infrastructure/gormstore"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	promotiondomain "github.com/dujiao-next/internal/modules/promotion/domain"
	promotiongormstore "github.com/dujiao-next/internal/modules/promotion/infrastructure/gormstore"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	resellergormstore "github.com/dujiao-next/internal/modules/reseller/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type regionDiscountOrderFixture struct {
	db      *gorm.DB
	svc     *OrderService
	user    userdomain.User
	product productdomain.Product
	sku     productdomain.ProductSKU
}

func setupRegionDiscountOrderFixture(t *testing.T, basePrice string, regionCfg jsonmap.JSON) *regionDiscountOrderFixture {
	t.Helper()
	dsn := fmt.Sprintf("file:order_region_discount_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&promotiondomain.Promotion{},
		&coupondomain.Coupon{},
		&coupondomain.CouponUsage{},
		&userdomain.User{},
		&memberleveldomain.MemberLevel{},
		&memberleveldomain.MemberLevelPrice{},
		&memberleveldomain.UserProductPrice{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&resellerdomain.Profile{},
		&resellerdomain.ProductSetting{},
		&resellerdomain.OrderSnapshot{},
		&resellerdomain.RelatedAccount{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}

	now := time.Now()
	cat := categorydomain.Category{
		Slug:      "recharge-region",
		NameJSON:  jsonmap.JSON{"zh-CN": "代充"},
		IsActive:  true,
		CreatedAt: now,
	}
	if err := db.Create(&cat).Error; err != nil {
		t.Fatalf("create category failed: %v", err)
	}

	priceDec := decimal.RequireFromString(basePrice)
	prod := productdomain.Product{
		CategoryID:          cat.ID,
		Slug:                "gemini-region-test",
		TitleJSON:           jsonmap.JSON{"zh-CN": "Gemini Pro 代充"},
		PriceAmount:         money.FromDecimal(priceDec),
		RegionDiscountsJSON: regionCfg,
		PurchaseType:        constants.ProductPurchaseGuest,
		FulfillmentType:     constants.FulfillmentTypeManual,
		ManualStockTotal:    constants.ManualStockUnlimited,
		IsActive:            true,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := db.Create(&prod).Error; err != nil {
		t.Fatalf("create product failed: %v", err)
	}
	sku := productdomain.ProductSKU{
		ProductID:        prod.ID,
		SKUCode:          productdomain.DefaultSKUCode,
		PriceAmount:      money.FromDecimal(priceDec),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.Create(&sku).Error; err != nil {
		t.Fatalf("create sku failed: %v", err)
	}
	user := userdomain.User{
		Email:        "region-buyer@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}

	memberSvc := memberlevelapp.NewService(
		memberlevelgormstore.NewLevelStore(db),
		memberlevelgormstore.NewPriceStore(db),
		memberlevelgormstore.NewUserStore(db),
		memberlevelgormstore.NewUserPriceStore(db),
	)
	resellerStore := resellergormstore.New(db)
	svc := NewOrderService(OrderServiceOptions{
		OrderStore:              ordergormstore.New(db, "test-guest-secret-32-bytes-minimum"),
		UserStore:               userstore.New(db),
		ProductStore:            productgormstore.NewProductStore(db),
		ProductSKUStore:         productgormstore.NewSKUStore(db),
		CouponStore:             coupongormstore.New(db),
		CouponUsageStore:        coupongormstore.NewUsageStore(db),
		PromotionRepo:           promotiongormstore.New(db),
		MemberLevelService:      memberSvc,
		ResellerPricingResolver: NewResellerPricingResolver(resellerStore),
		ExpireMinutes:           15,
	})
	return &regionDiscountOrderFixture{db: db, svc: svc, user: user, product: prod, sku: sku}
}

func TestMergeCreateOrderItemsSeparatesDifferentRegions(t *testing.T) {
	merged, err := mergeCreateOrderItems([]CreateOrderItem{
		{ProductID: 1, SKUID: 10, Quantity: 1, RegionCode: " cl "},
		{ProductID: 1, SKUID: 10, Quantity: 2, RegionCode: "CL"},
		{ProductID: 1, SKUID: 10, Quantity: 1, RegionCode: "PH"},
		{ProductID: 1, SKUID: 10, Quantity: 1, RegionCode: ""},
	})
	if err != nil {
		t.Fatalf("mergeCreateOrderItems failed: %v", err)
	}
	if len(merged) != 3 {
		t.Fatalf("expected 3 distinct product:sku:region rows, got %d: %+v", len(merged), merged)
	}
	if merged[0].RegionCode != "CL" || merged[0].Quantity != 3 {
		t.Fatalf("expected CL merged quantity=3, got %+v", merged[0])
	}
	if merged[1].RegionCode != "PH" || merged[1].Quantity != 1 {
		t.Fatalf("expected PH quantity=1, got %+v", merged[1])
	}
	if merged[2].RegionCode != "" || merged[2].Quantity != 1 {
		t.Fatalf("expected empty region quantity=1, got %+v", merged[2])
	}
}

func TestBuildOrderResultRegionDiscountPricingAndAccountingIdentity(t *testing.T) {
	regionCfg := jsonmap.JSON{
		"mode":               "optional",
		"default_region":     "",
		"allow_coupon_stack": true,
		"options": []interface{}{
			map[string]interface{}{
				"region_code":     "CL",
				"label":           map[string]interface{}{"zh-CN": "智利区", "zh-TW": "智利區", "en-US": "Chile"},
				"discount_type":   "fixed",
				"discount_amount": "50.00",
				"enabled":         true,
				"sort_order":      1,
			},
			map[string]interface{}{
				"region_code":     "GLOBAL",
				"label":           map[string]interface{}{"zh-CN": "标准不限区", "en-US": "Global"},
				"discount_type":   "fixed",
				"discount_amount": "0.00",
				"enabled":         true,
				"sort_order":      2,
			},
		},
	}
	f := setupRegionDiscountOrderFixture(t, "200.00", regionCfg)

	// Promotion: -20 -> 180.00
	if err := f.db.Create(&promotiondomain.Promotion{
		Name:       "promo-20",
		ScopeType:  constants.ScopeTypeProduct,
		ScopeRefID: f.product.ID,
		Type:       constants.PromotionTypeFixed,
		Value:      money.FromDecimal(decimal.NewFromInt(20)),
		IsActive:   true,
	}).Error; err != nil {
		t.Fatal(err)
	}
	// Member level: 10% off -> 180 * 0.9 = 162.00 (member discount = 18.00)
	level := memberleveldomain.MemberLevel{
		NameJSON:     jsonmap.JSON{"zh-CN": "VIP"},
		Slug:         "vip-region",
		DiscountRate: money.FromDecimal(decimal.NewFromInt(90)),
		IsActive:     true,
	}
	if err := f.db.Create(&level).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&f.user).Update("member_level_id", level.ID).Error; err != nil {
		t.Fatal(err)
	}
	// Region CL: -50.00 -> 112.00
	// Coupon: -12.00 -> 100.00
	if err := f.db.Create(&coupondomain.Coupon{
		Code:        "STACK12",
		Type:        constants.CouponTypeFixed,
		Value:       money.FromDecimal(decimal.NewFromInt(12)),
		MinAmount:   money.FromDecimal(decimal.NewFromInt(100)),
		ScopeType:   constants.ScopeTypeProduct,
		ScopeRefIDs: fmt.Sprintf("[%d]", f.product.ID),
		IsActive:    true,
	}).Error; err != nil {
		t.Fatal(err)
	}

	result, err := f.svc.buildOrderResult(orderCreateParams{
		UserID:     f.user.ID,
		CouponCode: "STACK12",
		Items: []CreateOrderItem{{
			ProductID:  f.product.ID,
			SKUID:      f.sku.ID,
			Quantity:   1,
			RegionCode: " cl ",
		}},
	})
	if err != nil {
		t.Fatalf("buildOrderResult failed: %v", err)
	}

	if result.OriginalAmount.StringFixed(2) != "200.00" ||
		result.PromotionDiscountAmount.StringFixed(2) != "20.00" ||
		result.MemberDiscountAmount.StringFixed(2) != "18.00" ||
		result.RegionDiscountAmount.StringFixed(2) != "50.00" ||
		result.DiscountAmount.StringFixed(2) != "12.00" ||
		result.TotalAmount.StringFixed(2) != "100.00" {
		t.Fatalf("pricing breakdown mismatch: orig=%s promo=%s member=%s region=%s coupon=%s total=%s",
			result.OriginalAmount.StringFixed(2),
			result.PromotionDiscountAmount.StringFixed(2),
			result.MemberDiscountAmount.StringFixed(2),
			result.RegionDiscountAmount.StringFixed(2),
			result.DiscountAmount.StringFixed(2),
			result.TotalAmount.StringFixed(2),
		)
	}

	// Accounting identity check
	lhs := result.OriginalAmount.
		Sub(result.PromotionDiscountAmount).
		Sub(result.WholesaleDiscountAmount).
		Sub(result.MemberDiscountAmount).
		Sub(result.RegionDiscountAmount).
		Sub(result.DiscountAmount)
	if !lhs.Equal(result.TotalAmount) {
		t.Fatalf("accounting identity violated: lhs=%s total=%s", lhs.String(), result.TotalAmount.String())
	}

	item := result.Plans[0].Item
	if item.RegionCode != "CL" || item.RegionDiscount.String() != "50.00" {
		t.Fatalf("item region fields mismatch: code=%q disc=%s", item.RegionCode, item.RegionDiscount.String())
	}
	snap, ok := item.SKUSnapshotJSON["region_discount"].(jsonmap.JSON)
	if !ok || snap["region_code"] != "CL" || snap["discount_amount"] != "50.00" {
		t.Fatalf("region_discount snapshot mismatch: %#v", item.SKUSnapshotJSON["region_discount"])
	}
	labelMap := snap["label"].(map[string]interface{})
	if labelMap["zh-CN"] != "智利区" || labelMap["en-US"] != "Chile" {
		t.Fatalf("region_discount label snapshot mismatch: %#v", labelMap)
	}

	// GLOBAL applies zero discount and still snapshots GLOBAL
	globalRes, err := f.svc.buildOrderResult(orderCreateParams{
		UserID: f.user.ID,
		Items: []CreateOrderItem{{
			ProductID:  f.product.ID,
			SKUID:      f.sku.ID,
			Quantity:   1,
			RegionCode: "GLOBAL",
		}},
	})
	if err != nil {
		t.Fatalf("GLOBAL buildOrderResult failed: %v", err)
	}
	if !globalRes.RegionDiscountAmount.IsZero() || globalRes.Plans[0].Item.RegionCode != "GLOBAL" {
		t.Fatalf("GLOBAL expected 0 discount and region_code=GLOBAL, got disc=%s code=%q", globalRes.RegionDiscountAmount.String(), globalRes.Plans[0].Item.RegionCode)
	}
}

func TestBuildOrderResultRegionDiscountGuardsAndFloorProtection(t *testing.T) {
	// 1. Unconfigured product rejects any region_code
	fNoCfg := setupRegionDiscountOrderFixture(t, "100.00", nil)
	if _, err := fNoCfg.svc.buildOrderResult(orderCreateParams{
		UserID: fNoCfg.user.ID,
		Items:  []CreateOrderItem{{ProductID: fNoCfg.product.ID, SKUID: fNoCfg.sku.ID, Quantity: 1, RegionCode: "CL"}},
	}); !errors.Is(err, ErrRegionDiscountInvalid) {
		t.Fatalf("unconfigured product should return ErrRegionDiscountInvalid, got %v", err)
	}

	// 2. Required mode, disabled region, non-stackable coupon (default false), runtime floor 0.01
	regionCfg := jsonmap.JSON{
		"mode": "required",
		"options": []interface{}{
			map[string]interface{}{
				"region_code":     "CL",
				"label":           map[string]interface{}{"zh-CN": "智利区"},
				"discount_type":   "fixed",
				"discount_amount": "50.00",
				"enabled":         true,
				"sort_order":      1,
			},
			map[string]interface{}{
				"region_code":     "PH",
				"label":           map[string]interface{}{"zh-CN": "菲区"},
				"discount_type":   "fixed",
				"discount_amount": "20.00",
				"enabled":         false,
				"sort_order":      2,
			},
			map[string]interface{}{
				"region_code":     "GLOBAL",
				"label":           map[string]interface{}{"zh-CN": "标准不限区"},
				"discount_type":   "fixed",
				"discount_amount": "0.00",
				"enabled":         true,
				"sort_order":      3,
			},
		},
	}
	f := setupRegionDiscountOrderFixture(t, "100.00", regionCfg)
	if err := f.db.Create(&coupondomain.Coupon{
		Code:        "NOSTACK10",
		Type:        constants.CouponTypeFixed,
		Value:       money.FromDecimal(decimal.NewFromInt(10)),
		ScopeType:   constants.ScopeTypeProduct,
		ScopeRefIDs: fmt.Sprintf("[%d]", f.product.ID),
		IsActive:    true,
	}).Error; err != nil {
		t.Fatal(err)
	}

	// Missing region_code when mode == required -> ErrRegionDiscountRequired
	if _, err := f.svc.buildOrderResult(orderCreateParams{
		UserID: f.user.ID,
		Items:  []CreateOrderItem{{ProductID: f.product.ID, SKUID: f.sku.ID, Quantity: 1}},
	}); !errors.Is(err, ErrRegionDiscountRequired) {
		t.Fatalf("required mode without region_code want ErrRegionDiscountRequired, got %v", err)
	}

	// Disabled region PH -> ErrRegionDiscountInvalid
	if _, err := f.svc.buildOrderResult(orderCreateParams{
		UserID: f.user.ID,
		Items:  []CreateOrderItem{{ProductID: f.product.ID, SKUID: f.sku.ID, Quantity: 1, RegionCode: "PH"}},
	}); !errors.Is(err, ErrRegionDiscountInvalid) {
		t.Fatalf("disabled region PH want ErrRegionDiscountInvalid, got %v", err)
	}

	// Non-stackable (allow_coupon_stack defaults to false) + region discount > 0 + coupon -> ErrRegionDiscountCouponNotStackable
	if _, err := f.svc.buildOrderResult(orderCreateParams{
		UserID:     f.user.ID,
		CouponCode: "NOSTACK10",
		Items:      []CreateOrderItem{{ProductID: f.product.ID, SKUID: f.sku.ID, Quantity: 1, RegionCode: "CL"}},
	}); !errors.Is(err, ErrRegionDiscountCouponNotStackable) {
		t.Fatalf("non-stackable region + coupon want ErrRegionDiscountCouponNotStackable, got %v", err)
	}

	// GLOBAL has 0 region discount -> coupon is still allowed even when allow_coupon_stack is false
	globalWithCoupon, err := f.svc.buildOrderResult(orderCreateParams{
		UserID:     f.user.ID,
		CouponCode: "NOSTACK10",
		Items:      []CreateOrderItem{{ProductID: f.product.ID, SKUID: f.sku.ID, Quantity: 1, RegionCode: "GLOBAL"}},
	})
	if err != nil {
		t.Fatalf("GLOBAL + coupon should succeed, got %v", err)
	}
	if globalWithCoupon.DiscountAmount.StringFixed(2) != "10.00" || globalWithCoupon.TotalAmount.StringFixed(2) != "90.00" {
		t.Fatalf("unexpected GLOBAL + coupon amounts: disc=%s total=%s", globalWithCoupon.DiscountAmount.StringFixed(2), globalWithCoupon.TotalAmount.StringFixed(2))
	}

	// Runtime floor protection: lower SKU price to 30.00 after config was saved with 50.00 discount
	if err := f.db.Model(&f.sku).Update("price_amount", money.FromDecimal(decimal.RequireFromString("30.00"))).Error; err != nil {
		t.Fatal(err)
	}
	floored, err := f.svc.buildOrderResult(orderCreateParams{
		UserID: f.user.ID,
		Items:  []CreateOrderItem{{ProductID: f.product.ID, SKUID: f.sku.ID, Quantity: 2, RegionCode: "CL"}},
	})
	if err != nil {
		t.Fatalf("runtime floor protection failed: %v", err)
	}
	// Each unit clamped: 30.00 - 29.99 = 0.01; qty=2 -> total=0.02, regionDiscount=59.98
	if floored.RegionDiscountAmount.StringFixed(2) != "59.98" || floored.TotalAmount.StringFixed(2) != "0.02" {
		t.Fatalf("floor protection mismatch: region=%s total=%s", floored.RegionDiscountAmount.StringFixed(2), floored.TotalAmount.StringFixed(2))
	}
	if floored.Plans[0].Item.UnitPrice.String() != "0.01" {
		t.Fatalf("unit price after floor want 0.01 got %s", floored.Plans[0].Item.UnitPrice.String())
	}
}

func TestPreviewAndCreateOrderRegionDiscountAndResellerIsolation(t *testing.T) {
	regionCfg := jsonmap.JSON{
		"mode":               "optional",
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
		},
	}
	f := setupRegionDiscountOrderFixture(t, "150.00", regionCfg)

	// Preview on main site
	preview, err := f.svc.PreviewOrder(CreateOrderInput{
		UserID: f.user.ID,
		Items:  []CreateOrderItem{{ProductID: f.product.ID, SKUID: f.sku.ID, Quantity: 1, RegionCode: "CL"}},
	})
	if err != nil {
		t.Fatalf("PreviewOrder failed: %v", err)
	}
	if preview.RegionDiscountAmount.String() != "50.00" || preview.TotalAmount.String() != "100.00" {
		t.Fatalf("preview mismatch: region=%s total=%s", preview.RegionDiscountAmount.String(), preview.TotalAmount.String())
	}
	if len(preview.Items) != 1 || preview.Items[0].RegionCode != "CL" || preview.Items[0].RegionDiscount.String() != "50.00" {
		t.Fatalf("preview item mismatch: %+v", preview.Items)
	}

	// CreateOrder persists parent, child, order_item and presenter outputs region fields
	created, err := f.svc.CreateOrder(CreateOrderInput{
		UserID: f.user.ID,
		Items:  []CreateOrderItem{{ProductID: f.product.ID, SKUID: f.sku.ID, Quantity: 1, RegionCode: "CL"}},
	})
	if err != nil {
		t.Fatalf("CreateOrder failed: %v", err)
	}
	if created.RegionDiscountAmount.String() != "50.00" || created.TotalAmount.String() != "100.00" {
		t.Fatalf("created parent mismatch: region=%s total=%s", created.RegionDiscountAmount.String(), created.TotalAmount.String())
	}
	if len(created.Children) != 1 || created.Children[0].RegionDiscountAmount.String() != "50.00" {
		t.Fatalf("created child mismatch: %+v", created.Children)
	}
	if len(created.Items) == 0 || created.Items[0].RegionCode != "CL" || created.Items[0].RegionDiscount.String() != "50.00" {
		t.Fatalf("created order item region fields mismatch: %+v", created.Items)
	}

	// Reseller tenant must zero out region discount and ignore region_code
	resellerOwner := userdomain.User{Email: "reseller-owner@example.com", PasswordHash: "hash", Status: constants.UserStatusActive}
	if err := f.db.Create(&resellerOwner).Error; err != nil {
		t.Fatal(err)
	}
	profile := resellerdomain.Profile{
		UserID:               resellerOwner.ID,
		Status:               resellerdomain.ProfileStatusActive,
		DefaultMarkupPercent: money.FromDecimal(decimal.NewFromInt(10)),
		MaxMarkupPercent:     money.FromDecimal(decimal.NewFromInt(200)),
	}
	if err := f.db.Create(&profile).Error; err != nil {
		t.Fatal(err)
	}
	resellerTenant := resellercontract.ResellerTenantContext("partner.example.com", profile.ID, resellerOwner.ID, "partner.example.com")
	resellerPreview, err := f.svc.PreviewOrder(CreateOrderInput{
		UserID: f.user.ID,
		Tenant: resellerTenant,
		Items:  []CreateOrderItem{{ProductID: f.product.ID, SKUID: f.sku.ID, Quantity: 1, RegionCode: "CL"}},
	})
	if err != nil {
		t.Fatalf("reseller PreviewOrder failed: %v", err)
	}
	// Base 150 + 10% markup = 165.00, zero region discount
	if resellerPreview.RegionDiscountAmount.String() != "0.00" || resellerPreview.TotalAmount.String() != "165.00" {
		t.Fatalf("reseller preview must ignore region discount: region=%s total=%s", resellerPreview.RegionDiscountAmount.String(), resellerPreview.TotalAmount.String())
	}
	if resellerPreview.Items[0].RegionCode != "" || resellerPreview.Items[0].RegionDiscount.String() != "0.00" {
		t.Fatalf("reseller item must clear region_code and region_discount: %+v", resellerPreview.Items[0])
	}
	if _, exists := resellerPreview.Items[0].SKUSnapshotJSON["region_discount"]; exists {
		t.Fatalf("reseller item must not include region_discount snapshot")
	}
}

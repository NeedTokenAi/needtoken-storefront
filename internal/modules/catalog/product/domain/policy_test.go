package productdomain

import (
	"errors"
	"testing"

	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

func TestValidatePurchaseQuantityKeepsLimitSemantics(t *testing.T) {
	product := &Product{MinPurchaseQuantity: 2, MaxPurchaseQuantity: 5}
	tests := []struct {
		name     string
		quantity int
		wantErr  error
	}{
		{name: "non-positive", quantity: 0, wantErr: ErrPurchaseQuantityInvalid},
		{name: "below minimum", quantity: 1, wantErr: ErrMinPurchaseNotMet},
		{name: "minimum boundary", quantity: 2},
		{name: "maximum boundary", quantity: 5},
		{name: "above maximum", quantity: 6, wantErr: ErrMaxPurchaseExceeded},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidatePurchaseQuantity(product, test.quantity)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("ValidatePurchaseQuantity(%d) want %v got %v", test.quantity, test.wantErr, err)
			}
		})
	}
}

func TestNormalizePurchaseQuantityLimitDisablesNonPositiveValues(t *testing.T) {
	for _, value := range []int{-1, 0} {
		if got := NormalizePurchaseQuantityLimit(value); got != 0 {
			t.Fatalf("NormalizePurchaseQuantityLimit(%d) want 0 got %d", value, got)
		}
	}
	if got := NormalizePurchaseQuantityLimit(3); got != 3 {
		t.Fatalf("NormalizePurchaseQuantityLimit(3) want 3 got %d", got)
	}
}

func TestAPIPlanMembershipPolicyIncludesInactiveAncestorsAndDeepDescendants(t *testing.T) {
	categories := []categorydomain.Category{
		{ID: 1, Slug: "plans", IsActive: false},
		{ID: 2, Slug: "plans-personal", ParentID: 1},
		{ID: 3, Slug: "api-team", ParentID: 2},
		{ID: 4, Slug: "recharge"},
		{ID: 5, Slug: "chatgpt", ParentID: 4},
		{ID: 6, Slug: "cycle", ParentID: 6},
	}
	ids := APIPlanCategoryIDs(categories)
	if !ids[1] || !ids[2] || !ids[3] || ids[4] || ids[5] || ids[6] {
		t.Fatalf("unexpected API-plan category policy: %#v", ids)
	}
	if got := EffectivePurchaseType(&Product{PurchaseType: constants.ProductPurchaseGuest, MemberOnlyByCategory: true}); got != constants.ProductPurchaseMember {
		t.Fatalf("category restriction was overridden by guest flag: %s", got)
	}
	if got := EffectivePurchaseType(&Product{PurchaseType: constants.ProductPurchaseGuest}); got != constants.ProductPurchaseGuest {
		t.Fatalf("ordinary guest product changed: %s", got)
	}
	if got := EffectivePurchaseType(&Product{PurchaseType: constants.ProductPurchaseGuest, SKUs: []ProductSKU{{EntitlementContractJSON: jsonmap.ExactJSON{"kind": "plan"}}}}); got != constants.ProductPurchaseMember {
		t.Fatalf("misclassified native API plan remained guest-purchasable: %s", got)
	}
}

func TestManualSKUStockPolicyPreservesLegacyDefaultFallback(t *testing.T) {
	product := &Product{SKUs: []ProductSKU{
		{SKUCode: DefaultSKUCode, IsActive: true},
		{SKUCode: "SECOND", IsActive: true},
	}}
	legacyDefault := &ProductSKU{SKUCode: DefaultSKUCode, ManualStockTotal: -2}
	if !ShouldEnforceManualSKUStock(product, legacyDefault) {
		t.Fatal("legacy DEFAULT SKU must enforce stock when multiple active SKUs exist")
	}
	if got := ManualSKUAvailable(legacyDefault); got != 0 {
		t.Fatalf("legacy negative stock want 0 available got %d", got)
	}

	unlimited := &ProductSKU{SKUCode: "SECOND", ManualStockTotal: constants.ManualStockUnlimited}
	if ShouldEnforceManualSKUStock(product, unlimited) {
		t.Fatal("unlimited SKU must not enforce manual stock")
	}
	if got := ManualSKUAvailable(unlimited); got <= 0 {
		t.Fatalf("unlimited SKU must expose a positive sentinel, got %d", got)
	}
}

func TestProductConfigurationNormalizersKeepDefaultsAndRejectUnknownValues(t *testing.T) {
	if got := NormalizePurchaseType(""); got != constants.ProductPurchaseMember {
		t.Fatalf("empty purchase type want %q got %q", constants.ProductPurchaseMember, got)
	}
	if got := NormalizePurchaseType(constants.ProductPurchaseGuest); got != constants.ProductPurchaseGuest {
		t.Fatalf("guest purchase type want %q got %q", constants.ProductPurchaseGuest, got)
	}
	if got := NormalizePurchaseType("invalid"); got != "" {
		t.Fatalf("invalid purchase type must be rejected, got %q", got)
	}

	if got := NormalizeFulfillmentType(""); got != constants.FulfillmentTypeManual {
		t.Fatalf("empty fulfillment type want %q got %q", constants.FulfillmentTypeManual, got)
	}
	if got := NormalizeFulfillmentType(constants.FulfillmentTypeUpstream); got != constants.FulfillmentTypeUpstream {
		t.Fatalf("upstream fulfillment type want %q got %q", constants.FulfillmentTypeUpstream, got)
	}
	if got := NormalizeFulfillmentType("invalid"); got != "" {
		t.Fatalf("invalid fulfillment type must be rejected, got %q", got)
	}

	if got := NormalizeStockDisplayMode(""); got != constants.ProductStockDisplayExact {
		t.Fatalf("empty stock display mode want %q got %q", constants.ProductStockDisplayExact, got)
	}
	if got := NormalizeStockDisplayMode(constants.ProductStockDisplayHidden); got != constants.ProductStockDisplayHidden {
		t.Fatalf("hidden stock mode want %q got %q", constants.ProductStockDisplayHidden, got)
	}
	if got := NormalizeStockDisplayMode("invalid"); got != "" {
		t.Fatalf("invalid stock display mode must be rejected, got %q", got)
	}
}

type categoryAssignmentRepositoryStub struct {
	category *categorydomain.Category
	children int64
}

func (stub categoryAssignmentRepositoryStub) GetByID(string) (*categorydomain.Category, error) {
	return stub.category, nil
}

func (stub categoryAssignmentRepositoryStub) CountChildren(string) (int64, error) {
	return stub.children, nil
}

func TestValidateCategoryAssignmentPreservesCompatibilityError(t *testing.T) {
	compatibilityError := errors.New("legacy category invalid")
	repository := categoryAssignmentRepositoryStub{
		category: &categorydomain.Category{ID: 10},
		children: 1,
	}

	if err := ValidateCategoryAssignment(repository, 10, 0, compatibilityError); !errors.Is(err, compatibilityError) {
		t.Fatalf("new parent assignment want compatibility error, got %v", err)
	}
	if err := ValidateCategoryAssignment(repository, 10, 10, compatibilityError); err != nil {
		t.Fatalf("keeping current parent assignment must remain valid, got %v", err)
	}
}

func TestPruneWholesalePricesForSKUs(t *testing.T) {
	tiers := WholesalePriceTiers{
		{SKUID: 7, SKUCode: "A", MinQuantity: 10}, // 编码被改为 A2：保留并刷新编码
		{SKUID: 8, SKUCode: "B", MinQuantity: 10}, // SKU 已删除：丢弃
		{SKUCode: "legacy", MinQuantity: 10},      // 仅按编码引用且编码已不存在：丢弃
		{SKUCode: "c", MinQuantity: 10},           // 仅按编码引用且编码存在（大小写不敏感）：保留
		{MinQuantity: 20},                         // 商品级阶梯：保留
	}
	skus := []ProductSKU{{ID: 7, SKUCode: "A2"}, {ID: 9, SKUCode: "C"}}

	got := PruneWholesalePricesForSKUs(tiers, skus)
	if len(got) != 3 {
		t.Fatalf("expected 3 tiers kept, got %d: %+v", len(got), got)
	}
	if got[0].SKUID != 7 || got[0].SKUCode != "A2" {
		t.Fatalf("expected renamed tier refreshed to A2, got %+v", got[0])
	}
	if got[1].SKUCode != "c" || got[2].SKUID != 0 || got[2].SKUCode != "" {
		t.Fatalf("unexpected kept tiers: %+v", got)
	}
}

func TestSKUDisplayMetadataNormalizesOnlyPublicFields(t *testing.T) {
	if PublicSKUDisplayMeta(nil) != nil {
		t.Fatal("unconfigured metadata must remain distinguishable from an explicit cleared reference")
	}
	cleared, err := NormalizeSKUDisplayMeta(map[string]interface{}{})
	if err != nil || PublicSKUDisplayMeta(cleared) == nil || PublicSKUDisplayMeta(cleared)["official_price_usd"] != "" {
		t.Fatal("explicit cleared metadata must retain its empty reference")
	}
	meta, err := NormalizeSKUDisplayMeta(map[string]interface{}{
		"label":              map[string]interface{}{"zh-CN": " 月度 ", "unsupported": "hidden"},
		"feature_lines":      map[string]interface{}{"zh-CN": " 第一条\r\n\n第二条 "},
		"official_price_usd": " 200 ",
		"token":              "not-public",
	})
	if err != nil {
		t.Fatal(err)
	}
	if meta["official_price_usd"] != "200.00" || meta["token"] != nil {
		t.Fatalf("unexpected metadata: %#v", meta)
	}
	label := meta["label"].(map[string]interface{})
	if label["zh-CN"] != "月度" || len(label) != 3 {
		t.Fatalf("unexpected label: %#v", label)
	}
	if meta["feature_lines"].(map[string]interface{})["zh-CN"] != "第一条\n第二条" {
		t.Fatalf("unexpected features: %#v", meta)
	}
	if PublicSKUDisplayMeta(map[string]interface{}{"password": "private"})["password"] != nil {
		t.Fatal("public metadata leaked unknown fields")
	}
}

func TestSKUDisplayMetadataRejectsInvalidOfficialPricesAndCopy(t *testing.T) {
	invalid := []map[string]interface{}{
		{"official_price_usd": "-1"}, {"official_price_usd": "0"}, {"official_price_usd": "1e3"},
		{"official_price_usd": "1.001"}, {"official_price_usd": 200.0}, {"official_price_usd": "100000000"},
		{"title": "wrong type"}, {"label": map[string]interface{}{"zh-CN": 42}},
		{"feature_lines": map[string]interface{}{"zh-CN": "1\n2\n3\n4\n5\n6\n7\n8\n9"}},
	}
	for _, meta := range invalid {
		if _, err := NormalizeSKUDisplayMeta(meta); !errors.Is(err, ErrSKUDisplayMetaInvalid) {
			t.Fatalf("accepted invalid metadata %#v: %v", meta, err)
		}
	}
}

func TestNormalizeRegionDiscountsDefaultsAndSorting(t *testing.T) {
	if got, err := NormalizeRegionDiscounts(nil, decimal.NewFromInt(100)); err != nil || got != nil {
		t.Fatalf("nil raw should return nil, got=%#v err=%v", got, err)
	}
	if got, err := NormalizeRegionDiscounts(jsonmap.JSON{"options": []interface{}{}}, decimal.NewFromInt(100)); err != nil || got != nil {
		t.Fatalf("empty options should clear config, got=%#v err=%v", got, err)
	}

	raw := jsonmap.JSON{
		"default_region": " cl ",
		"options": []interface{}{
			map[string]interface{}{
				"region_code":     "ph",
				"label":           map[string]interface{}{"zh-CN": " 菲区 ", "zh-TW": "菲區", "en-US": "Philippines"},
				"discount_amount": "20",
				"sort_order":      2,
			},
			map[string]interface{}{
				"region_code":     "global",
				"label":           map[string]interface{}{"zh-CN": "标准不限区", "en-US": "Global"},
				"discount_amount": "15.00",
				"sort_order":      3,
			},
			map[string]interface{}{
				"region_code":     " cl ",
				"label":           map[string]interface{}{"zh-CN": "智利区", "zh-TW": "智利區", "en-US": "Chile"},
				"discount_type":   "FIXED",
				"discount_amount": "50.00",
				"enabled":         true,
				"sort_order":      1,
			},
			map[string]interface{}{
				"region_code":     "TR",
				"label":           map[string]interface{}{"zh-CN": "土区"},
				"discount_amount": "99.99",
				"enabled":         false,
				"sort_order":      1,
			},
		},
	}

	normalized, err := NormalizeRegionDiscounts(raw, decimal.RequireFromString("100.00"))
	if err != nil {
		t.Fatalf("NormalizeRegionDiscounts unexpected err: %v", err)
	}
	if normalized["mode"] != RegionDiscountModeOptional {
		t.Fatalf("default mode want optional, got %#v", normalized["mode"])
	}
	if normalized["allow_coupon_stack"] != false {
		t.Fatalf("default allow_coupon_stack must be false, got %#v", normalized["allow_coupon_stack"])
	}
	if normalized["default_region"] != "CL" {
		t.Fatalf("default_region want CL, got %#v", normalized["default_region"])
	}
	opts := normalized["options"].([]interface{})
	if len(opts) != 4 {
		t.Fatalf("want 4 sorted options, got %d", len(opts))
	}
	// Stable sort by sort_order ascending: CL(1), TR(1), PH(2), GLOBAL(3)
	wantOrder := []string{"CL", "TR", "PH", "GLOBAL"}
	for i, wantCode := range wantOrder {
		opt := opts[i].(map[string]interface{})
		if opt["region_code"] != wantCode {
			t.Fatalf("option[%d] region_code want %s got %v", i, wantCode, opt["region_code"])
		}
	}
	// GLOBAL forced to 0.00
	if opts[3].(map[string]interface{})["discount_amount"] != "0.00" {
		t.Fatalf("GLOBAL discount_amount must be forced to 0.00, got %v", opts[3].(map[string]interface{})["discount_amount"])
	}
	// PH formatted to 20.00 and label trimmed
	if opts[2].(map[string]interface{})["discount_amount"] != "20.00" {
		t.Fatalf("PH discount_amount want 20.00 got %v", opts[2].(map[string]interface{})["discount_amount"])
	}
	if opts[2].(map[string]interface{})["label"].(map[string]interface{})["zh-CN"] != "菲区" {
		t.Fatalf("PH label should be trimmed")
	}

	// Public projection filters out disabled option TR
	publicView := PublicRegionDiscounts(normalized)
	pubOpts := publicView["options"].([]interface{})
	if len(pubOpts) != 3 {
		t.Fatalf("public view want 3 enabled options, got %d", len(pubOpts))
	}
	for _, rawOpt := range pubOpts {
		if rawOpt.(map[string]interface{})["region_code"] == "TR" {
			t.Fatal("disabled option TR must not appear in public view")
		}
	}

	// All disabled options -> PublicRegionDiscounts returns nil
	allDisabled := jsonmap.JSON{
		"mode": "optional",
		"options": []interface{}{
			map[string]interface{}{
				"region_code":     "CL",
				"label":           map[string]interface{}{"zh-CN": "智利区"},
				"discount_type":   "fixed",
				"discount_amount": "50.00",
				"enabled":         false,
				"sort_order":      1,
			},
		},
	}
	if PublicRegionDiscounts(allDisabled) != nil {
		t.Fatal("all disabled options must project to nil in public view")
	}
}

func TestNormalizeRegionDiscountsRejectsInvalidInputs(t *testing.T) {
	minPrice := decimal.RequireFromString("100.00")
	tooMany := make([]interface{}, 0, MaxRegionDiscountOptions+1)
	for i := 0; i < MaxRegionDiscountOptions+1; i++ {
		code := string([]byte{'A' + byte(i/26), 'A' + byte(i%26)})
		tooMany = append(tooMany, map[string]interface{}{
			"region_code":     code,
			"label":           map[string]interface{}{"zh-CN": code},
			"discount_type":   "fixed",
			"discount_amount": "1.00",
		})
	}

	cases := []struct {
		name string
		raw  jsonmap.JSON
	}{
		{
			name: "invalid mode",
			raw: jsonmap.JSON{
				"mode": "forced",
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利"}, "discount_amount": "10.00"},
				},
			},
		},
		{
			name: "invalid allow_coupon_stack type",
			raw: jsonmap.JSON{
				"allow_coupon_stack": "yes",
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利"}, "discount_amount": "10.00"},
				},
			},
		},
		{
			name: "invalid region_code format",
			raw: jsonmap.JSON{
				"options": []interface{}{
					map[string]interface{}{"region_code": "USA", "label": map[string]interface{}{"zh-CN": "美国"}, "discount_amount": "10.00"},
				},
			},
		},
		{
			name: "duplicate region_code",
			raw: jsonmap.JSON{
				"options": []interface{}{
					map[string]interface{}{"region_code": "cl", "label": map[string]interface{}{"zh-CN": "智利1"}, "discount_amount": "10.00"},
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利2"}, "discount_amount": "20.00"},
				},
			},
		},
		{
			name: "exceeds max options",
			raw:  jsonmap.JSON{"options": tooMany},
		},
		{
			name: "unsupported discount_type percent",
			raw: jsonmap.JSON{
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利"}, "discount_type": "percent", "discount_amount": "10.00"},
				},
			},
		},
		{
			name: "negative discount_amount",
			raw: jsonmap.JSON{
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利"}, "discount_amount": "-5.00"},
				},
			},
		},
		{
			name: "discount equals minActiveSKUPrice violates 0.01 floor",
			raw: jsonmap.JSON{
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利"}, "discount_amount": "100.00"},
				},
			},
		},
		{
			name: "discount exceeds minActiveSKUPrice",
			raw: jsonmap.JSON{
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利"}, "discount_amount": "100.01"},
				},
			},
		},
		{
			name: "default_region points to disabled option",
			raw: jsonmap.JSON{
				"default_region": "CL",
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利"}, "discount_amount": "10.00", "enabled": false},
				},
			},
		},
		{
			name: "required mode with zero enabled options",
			raw: jsonmap.JSON{
				"mode": "required",
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "智利"}, "discount_amount": "10.00", "enabled": false},
				},
			},
		},
		{
			name: "empty label",
			raw: jsonmap.JSON{
				"options": []interface{}{
					map[string]interface{}{"region_code": "CL", "label": map[string]interface{}{"zh-CN": "   "}, "discount_amount": "10.00"},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NormalizeRegionDiscounts(tc.raw, minPrice); !errors.Is(err, ErrRegionDiscountsInvalid) {
				t.Fatalf("case %q expected ErrRegionDiscountsInvalid, got %v", tc.name, err)
			}
		})
	}
}

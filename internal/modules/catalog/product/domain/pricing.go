package productdomain

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

var (
	ErrWholesalePriceInvalid  = errors.New("wholesale price invalid")
	ErrRegionDiscountsInvalid = errors.New("region discounts invalid")
)

const (
	RegionDiscountModeOptional = "optional"
	RegionDiscountModeRequired = "required"
	RegionDiscountTypeFixed    = "fixed"
	RegionCodeGlobal           = "GLOBAL"
	MaxRegionDiscountOptions   = 20
	maxRegionLabelRuneLen      = 80
)

var (
	regionCodePattern    = regexp.MustCompile(`^(?:[A-Z]{2}|GLOBAL)$`)
	minRegionPayableUnit = decimal.RequireFromString("0.01")
	allowedRegionLocales = map[string]struct{}{"zh-CN": {}, "zh-TW": {}, "en-US": {}}
)

// RegionDiscountOption 描述单个商品地区优惠选项。
type RegionDiscountOption struct {
	RegionCode     string
	Label          map[string]string
	DiscountType   string
	DiscountAmount decimal.Decimal
	Enabled        bool
	SortOrder      int
}

// RegionDiscountConfig 描述商品级地区优惠完整配置。
type RegionDiscountConfig struct {
	Mode             string
	DefaultRegion    string
	AllowCouponStack bool
	Options          []RegionDiscountOption
}

// NormalizeRegionCode 规范化地区编码（trim + upper）。
func NormalizeRegionCode(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// HasEnabledOptions 返回配置中是否存在至少一个已启用的地区选项。
func (c *RegionDiscountConfig) HasEnabledOptions() bool {
	if c == nil {
		return false
	}
	for i := range c.Options {
		if c.Options[i].Enabled {
			return true
		}
	}
	return false
}

// FindEnabledOption 按规范化地区编码查找已启用的地区选项。
func (c *RegionDiscountConfig) FindEnabledOption(regionCode string) (*RegionDiscountOption, bool) {
	if c == nil {
		return nil, false
	}
	target := NormalizeRegionCode(regionCode)
	if target == "" {
		return nil, false
	}
	for i := range c.Options {
		if c.Options[i].Enabled && c.Options[i].RegionCode == target {
			copied := c.Options[i]
			copied.Label = copyRegionLabelMap(copied.Label)
			return &copied, true
		}
	}
	return nil, false
}

// NormalizeRegionDiscounts 校验并规范化商品级地区优惠配置。
// minActiveSKUPrice 为商品当前最低活跃 SKU 售价，用于确保非 GLOBAL 地区定额直减后仍至少保留 0.01 实付底线。
// 当 raw 为空或 options 为空数组时返回 (nil, nil) 表示清空配置。
func NormalizeRegionDiscounts(raw jsonmap.JSON, minActiveSKUPrice decimal.Decimal) (jsonmap.JSON, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	cfg, err := parseRegionDiscountConfig(raw, &minActiveSKUPrice, true)
	if err != nil {
		return nil, err
	}
	if cfg == nil || len(cfg.Options) == 0 {
		return nil, nil
	}
	return cfg.toJSONMap(false), nil
}

// ParseRegionDiscounts 解析已存储的商品地区优惠配置，不做售价下限校验（供运行时下单/展示使用）。
func ParseRegionDiscounts(raw jsonmap.JSON) (*RegionDiscountConfig, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	return parseRegionDiscountConfig(raw, nil, false)
}

// PublicRegionDiscounts 将商品地区优惠配置投影为公开展示 DTO：
// 仅保留 enabled == true 的选项（按 sort_order 稳定排序），无启用项时返回 nil（JSON 序列化为 null）。
func PublicRegionDiscounts(raw jsonmap.JSON) jsonmap.JSON {
	cfg, err := ParseRegionDiscounts(raw)
	if err != nil || cfg == nil || !cfg.HasEnabledOptions() {
		return nil
	}
	return cfg.toJSONMap(true)
}

// BuildRegionDiscountSnapshot 构造写入 order_items.sku_snapshot["region_discount"] 的不可变快照。
func BuildRegionDiscountSnapshot(opt RegionDiscountOption, effectiveDiscount decimal.Decimal) jsonmap.JSON {
	discount := effectiveDiscount.Round(2)
	if discount.LessThan(decimal.Zero) {
		discount = decimal.Zero
	}
	labelJSON := make(map[string]interface{}, len(opt.Label))
	for k, v := range opt.Label {
		labelJSON[k] = v
	}
	return jsonmap.JSON{
		"region_code":     NormalizeRegionCode(opt.RegionCode),
		"label":           labelJSON,
		"discount_amount": discount.StringFixed(2),
	}
}

func (c *RegionDiscountConfig) toJSONMap(onlyEnabled bool) jsonmap.JSON {
	if c == nil {
		return nil
	}
	options := make([]interface{}, 0, len(c.Options))
	enabledSet := make(map[string]struct{}, len(c.Options))
	for _, opt := range c.Options {
		if onlyEnabled && !opt.Enabled {
			continue
		}
		if opt.Enabled {
			enabledSet[opt.RegionCode] = struct{}{}
		}
		labelMap := make(map[string]interface{}, len(opt.Label))
		for k, v := range opt.Label {
			labelMap[k] = v
		}
		options = append(options, map[string]interface{}{
			"region_code":     opt.RegionCode,
			"label":           labelMap,
			"discount_type":   opt.DiscountType,
			"discount_amount": opt.DiscountAmount.Round(2).StringFixed(2),
			"enabled":         opt.Enabled,
			"sort_order":      opt.SortOrder,
		})
	}
	if len(options) == 0 {
		return nil
	}
	defaultRegion := c.DefaultRegion
	if defaultRegion != "" {
		if _, ok := enabledSet[defaultRegion]; !ok {
			defaultRegion = ""
		}
	}
	return jsonmap.JSON{
		"mode":               c.Mode,
		"default_region":     defaultRegion,
		"allow_coupon_stack": c.AllowCouponStack,
		"options":            options,
	}
}

func parseRegionDiscountConfig(raw jsonmap.JSON, minActiveSKUPrice *decimal.Decimal, strictWrite bool) (*RegionDiscountConfig, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if strictWrite {
		for key := range raw {
			switch key {
			case "mode", "default_region", "allow_coupon_stack", "options":
			default:
				return nil, ErrRegionDiscountsInvalid
			}
		}
	}

	mode := RegionDiscountModeOptional
	if val, exists := raw["mode"]; exists && val != nil {
		text, ok := val.(string)
		if !ok {
			return nil, ErrRegionDiscountsInvalid
		}
		trimmed := strings.ToLower(strings.TrimSpace(text))
		switch trimmed {
		case "", RegionDiscountModeOptional:
			mode = RegionDiscountModeOptional
		case RegionDiscountModeRequired:
			mode = RegionDiscountModeRequired
		default:
			return nil, ErrRegionDiscountsInvalid
		}
	}

	allowCouponStack := false
	if val, exists := raw["allow_coupon_stack"]; exists && val != nil {
		flag, ok := val.(bool)
		if !ok {
			return nil, ErrRegionDiscountsInvalid
		}
		allowCouponStack = flag
	}

	defaultRegion := ""
	if val, exists := raw["default_region"]; exists && val != nil {
		text, ok := val.(string)
		if !ok {
			return nil, ErrRegionDiscountsInvalid
		}
		defaultRegion = NormalizeRegionCode(text)
	}

	rawOptions, hasOptions := raw["options"]
	if !hasOptions || rawOptions == nil {
		if strictWrite && defaultRegion != "" {
			return nil, ErrRegionDiscountsInvalid
		}
		return nil, nil
	}
	optionMaps, ok := coerceRegionOptionMaps(rawOptions)
	if !ok {
		return nil, ErrRegionDiscountsInvalid
	}
	if len(optionMaps) == 0 {
		if strictWrite && defaultRegion != "" {
			return nil, ErrRegionDiscountsInvalid
		}
		return nil, nil
	}
	if len(optionMaps) > MaxRegionDiscountOptions {
		return nil, ErrRegionDiscountsInvalid
	}

	seenCodes := make(map[string]struct{}, len(optionMaps))
	enabledCodes := make(map[string]struct{}, len(optionMaps))
	options := make([]RegionDiscountOption, 0, len(optionMaps))

	var minPrice decimal.Decimal
	if minActiveSKUPrice != nil {
		minPrice = minActiveSKUPrice.Round(2)
	}

	for _, item := range optionMaps {
		if strictWrite {
			for key := range item {
				switch key {
				case "region_code", "label", "discount_type", "discount_amount", "enabled", "sort_order":
				default:
					return nil, ErrRegionDiscountsInvalid
				}
			}
		}

		rawCode, exists := item["region_code"]
		if !exists || rawCode == nil {
			return nil, ErrRegionDiscountsInvalid
		}
		codeText, ok := rawCode.(string)
		if !ok {
			return nil, ErrRegionDiscountsInvalid
		}
		code := NormalizeRegionCode(codeText)
		if !regionCodePattern.MatchString(code) {
			return nil, ErrRegionDiscountsInvalid
		}
		if _, dup := seenCodes[code]; dup {
			return nil, ErrRegionDiscountsInvalid
		}
		seenCodes[code] = struct{}{}

		label, err := normalizeRegionLabel(item["label"], strictWrite)
		if err != nil {
			return nil, err
		}

		discountType := RegionDiscountTypeFixed
		if val, exists := item["discount_type"]; exists && val != nil {
			text, ok := val.(string)
			if !ok {
				return nil, ErrRegionDiscountsInvalid
			}
			trimmed := strings.ToLower(strings.TrimSpace(text))
			if trimmed == "" {
				trimmed = RegionDiscountTypeFixed
			}
			if trimmed != RegionDiscountTypeFixed {
				return nil, ErrRegionDiscountsInvalid
			}
			discountType = trimmed
		}

		discountAmount, err := parseRegionDiscountAmount(item["discount_amount"], code == RegionCodeGlobal)
		if err != nil {
			return nil, err
		}
		if code == RegionCodeGlobal {
			discountAmount = decimal.Zero
		} else if minActiveSKUPrice != nil {
			// 保存校验：至少保留 0.01 实付底线（等价于两位小数下严格 < minActiveSKUPrice）。
			if minPrice.Sub(discountAmount).LessThan(minRegionPayableUnit) {
				return nil, ErrRegionDiscountsInvalid
			}
		}

		enabled := true
		if val, exists := item["enabled"]; exists && val != nil {
			flag, ok := val.(bool)
			if !ok {
				return nil, ErrRegionDiscountsInvalid
			}
			enabled = flag
		}

		sortOrder := 0
		if val, exists := item["sort_order"]; exists && val != nil {
			parsedSort, ok := parseRegionSortOrder(val)
			if !ok {
				return nil, ErrRegionDiscountsInvalid
			}
			sortOrder = parsedSort
		}

		if enabled {
			enabledCodes[code] = struct{}{}
		}
		options = append(options, RegionDiscountOption{
			RegionCode:     code,
			Label:          label,
			DiscountType:   discountType,
			DiscountAmount: discountAmount.Round(2),
			Enabled:        enabled,
			SortOrder:      sortOrder,
		})
	}

	sort.SliceStable(options, func(i, j int) bool {
		return options[i].SortOrder < options[j].SortOrder
	})

	if strictWrite {
		if mode == RegionDiscountModeRequired && len(enabledCodes) == 0 {
			return nil, ErrRegionDiscountsInvalid
		}
		if defaultRegion != "" {
			if _, ok := enabledCodes[defaultRegion]; !ok {
				return nil, ErrRegionDiscountsInvalid
			}
		}
	} else if defaultRegion != "" {
		if _, ok := enabledCodes[defaultRegion]; !ok {
			defaultRegion = ""
		}
	}

	return &RegionDiscountConfig{
		Mode:             mode,
		DefaultRegion:    defaultRegion,
		AllowCouponStack: allowCouponStack,
		Options:          options,
	}, nil
}

func coerceRegionOptionMaps(raw interface{}) ([]map[string]interface{}, bool) {
	switch list := raw.(type) {
	case []interface{}:
		out := make([]map[string]interface{}, 0, len(list))
		for _, elem := range list {
			switch m := elem.(type) {
			case map[string]interface{}:
				out = append(out, m)
			case jsonmap.JSON:
				out = append(out, map[string]interface{}(m))
			default:
				return nil, false
			}
		}
		return out, true
	case []map[string]interface{}:
		return list, true
	case []jsonmap.JSON:
		out := make([]map[string]interface{}, 0, len(list))
		for _, m := range list {
			out = append(out, map[string]interface{}(m))
		}
		return out, true
	default:
		return nil, false
	}
}

func normalizeRegionLabel(raw interface{}, strictWrite bool) (map[string]string, error) {
	if raw == nil {
		return nil, ErrRegionDiscountsInvalid
	}
	result := make(map[string]string)
	appendEntry := func(locale, text string) error {
		key := strings.TrimSpace(locale)
		if strictWrite {
			if _, ok := allowedRegionLocales[key]; !ok {
				return ErrRegionDiscountsInvalid
			}
		} else if key == "" {
			return nil
		}
		if !utf8.ValidString(text) || strings.ContainsRune(text, '\x00') {
			return ErrRegionDiscountsInvalid
		}
		trimmed := strings.TrimSpace(text)
		if utf8.RuneCountInString(trimmed) > maxRegionLabelRuneLen {
			return ErrRegionDiscountsInvalid
		}
		if trimmed != "" {
			result[key] = trimmed
		}
		return nil
	}

	switch typed := raw.(type) {
	case map[string]interface{}:
		for locale, val := range typed {
			if val == nil {
				continue
			}
			text, ok := val.(string)
			if !ok {
				return nil, ErrRegionDiscountsInvalid
			}
			if err := appendEntry(locale, text); err != nil {
				return nil, err
			}
		}
	case jsonmap.JSON:
		for locale, val := range typed {
			if val == nil {
				continue
			}
			text, ok := val.(string)
			if !ok {
				return nil, ErrRegionDiscountsInvalid
			}
			if err := appendEntry(locale, text); err != nil {
				return nil, err
			}
		}
	case map[string]string:
		for locale, text := range typed {
			if err := appendEntry(locale, text); err != nil {
				return nil, err
			}
		}
	default:
		return nil, ErrRegionDiscountsInvalid
	}

	if len(result) == 0 {
		return nil, ErrRegionDiscountsInvalid
	}
	return result, nil
}

func parseRegionDiscountAmount(raw interface{}, isGlobal bool) (decimal.Decimal, error) {
	if raw == nil {
		if isGlobal {
			return decimal.Zero, nil
		}
		return decimal.Zero, ErrRegionDiscountsInvalid
	}
	var dec decimal.Decimal
	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			if isGlobal {
				return decimal.Zero, nil
			}
			return decimal.Zero, ErrRegionDiscountsInvalid
		}
		parsed, err := decimal.NewFromString(trimmed)
		if err != nil {
			return decimal.Zero, ErrRegionDiscountsInvalid
		}
		dec = parsed
	case json.Number:
		parsed, err := decimal.NewFromString(strings.TrimSpace(v.String()))
		if err != nil {
			return decimal.Zero, ErrRegionDiscountsInvalid
		}
		dec = parsed
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return decimal.Zero, ErrRegionDiscountsInvalid
		}
		dec = decimal.NewFromFloat(v)
	case int:
		dec = decimal.NewFromInt(int64(v))
	case int64:
		dec = decimal.NewFromInt(v)
	case decimal.Decimal:
		dec = v
	case money.Amount:
		dec = v.Decimal
	default:
		return decimal.Zero, ErrRegionDiscountsInvalid
	}
	if dec.IsNegative() {
		return decimal.Zero, ErrRegionDiscountsInvalid
	}
	if !dec.Equal(dec.Round(2)) {
		return decimal.Zero, ErrRegionDiscountsInvalid
	}
	return dec.Round(2), nil
}

func parseRegionSortOrder(raw interface{}) (int, bool) {
	switch v := raw.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
			return 0, false
		}
		return int(v), true
	case json.Number:
		parsed, err := v.Int64()
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	default:
		return 0, false
	}
}

func copyRegionLabelMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// WholesalePriceInput 描述一个待校验并持久化的批发价阶梯。
type WholesalePriceInput struct {
	SKUID       uint
	SKUCode     string
	MinQuantity int
	UnitPrice   decimal.Decimal
}

// NormalizeWholesalePrices 校验、排序并规范化批发价阶梯。
func NormalizeWholesalePrices(inputs []WholesalePriceInput) (WholesalePriceTiers, error) {
	if len(inputs) == 0 {
		return WholesalePriceTiers{}, nil
	}

	seen := make(map[string]struct{}, len(inputs))
	tiers := make(WholesalePriceTiers, 0, len(inputs))
	for _, input := range inputs {
		skuCode := strings.TrimSpace(input.SKUCode)
		minQuantity := input.MinQuantity
		unitPrice := input.UnitPrice.Round(2)
		if minQuantity <= 0 || unitPrice.LessThanOrEqual(decimal.Zero) {
			return nil, ErrWholesalePriceInvalid
		}
		key := wholesaleTierUniqueKey(input.SKUID, skuCode, minQuantity)
		if _, ok := seen[key]; ok {
			return nil, ErrWholesalePriceInvalid
		}
		seen[key] = struct{}{}
		tiers = append(tiers, WholesalePriceTier{
			SKUID:       input.SKUID,
			SKUCode:     skuCode,
			MinQuantity: minQuantity,
			UnitPrice:   money.FromDecimal(unitPrice),
		})
	}

	sort.SliceStable(tiers, func(i, j int) bool {
		scopeI := wholesaleTierScopeKey(tiers[i].SKUID, tiers[i].SKUCode)
		scopeJ := wholesaleTierScopeKey(tiers[j].SKUID, tiers[j].SKUCode)
		if scopeI != scopeJ {
			return scopeI < scopeJ
		}
		return tiers[i].MinQuantity < tiers[j].MinQuantity
	})

	lastKey := ""
	var lastPrice decimal.Decimal
	for i, tier := range tiers {
		key := wholesaleTierScopeKey(tier.SKUID, tier.SKUCode)
		if i == 0 || key != lastKey {
			lastKey = key
			lastPrice = tier.UnitPrice.Decimal
			continue
		}
		if tier.UnitPrice.Decimal.GreaterThanOrEqual(lastPrice) {
			return nil, ErrWholesalePriceInvalid
		}
		lastPrice = tier.UnitPrice.Decimal
	}
	return tiers, nil
}

// NormalizeWholesalePricesForSKUs 校验 SKU 归属并把 SKU 编码规范为商品当前值。
func NormalizeWholesalePricesForSKUs(inputs []WholesalePriceInput, skus []ProductSKU) (WholesalePriceTiers, error) {
	if len(inputs) == 0 {
		return NormalizeWholesalePrices(inputs)
	}

	skuByID := make(map[uint]ProductSKU, len(skus))
	skuByCode := make(map[string]ProductSKU, len(skus))
	for _, sku := range skus {
		code := strings.TrimSpace(sku.SKUCode)
		if sku.ID > 0 {
			skuByID[sku.ID] = sku
		}
		if code != "" {
			skuByCode[strings.ToLower(code)] = sku
		}
	}

	normalized := make([]WholesalePriceInput, 0, len(inputs))
	for _, input := range inputs {
		skuCode := strings.TrimSpace(input.SKUCode)
		switch {
		case input.SKUID > 0:
			sku, ok := skuByID[input.SKUID]
			if !ok {
				return nil, ErrWholesalePriceInvalid
			}
			if skuCode != "" && !strings.EqualFold(skuCode, sku.SKUCode) {
				return nil, ErrWholesalePriceInvalid
			}
			input.SKUCode = strings.TrimSpace(sku.SKUCode)
		case skuCode != "":
			sku, ok := skuByCode[strings.ToLower(skuCode)]
			if !ok {
				return nil, ErrWholesalePriceInvalid
			}
			input.SKUID = sku.ID
			input.SKUCode = strings.TrimSpace(sku.SKUCode)
		default:
			input.SKUCode = ""
		}
		normalized = append(normalized, input)
	}
	return NormalizeWholesalePrices(normalized)
}

func wholesaleTierUniqueKey(skuID uint, skuCode string, minQuantity int) string {
	return fmt.Sprintf("%s:%d", wholesaleTierScopeKey(skuID, skuCode), minQuantity)
}

// PruneWholesalePricesForSKUs 丢弃引用了已不存在 SKU 的批发价阶梯。
//
// 与 NormalizeWholesalePricesForSKUs 不同，这里不返回错误：删除 SKU 之后残留的
// 阶梯属于预期内的清理场景，直接丢弃即可。若不清理，残留阶梯会让后续的批发价
// 编辑因为「引用了不存在的 SKU」而校验失败。
//
// 与 NormalizeWholesalePricesForSKUs 的语义一致：带 SKUID 的阶梯只按 ID 判定存活，
// 并把编码刷新为 SKU 当前值，避免仅修改 SKU 编码就把该规格的批发价清掉。
func PruneWholesalePricesForSKUs(tiers WholesalePriceTiers, skus []ProductSKU) WholesalePriceTiers {
	if len(tiers) == 0 {
		return tiers
	}
	liveByID := make(map[uint]ProductSKU, len(skus))
	liveCodes := make(map[string]struct{}, len(skus))
	for _, sku := range skus {
		if sku.ID > 0 {
			liveByID[sku.ID] = sku
		}
		if code := strings.ToLower(strings.TrimSpace(sku.SKUCode)); code != "" {
			liveCodes[code] = struct{}{}
		}
	}

	kept := make(WholesalePriceTiers, 0, len(tiers))
	for _, tier := range tiers {
		if tier.SKUID > 0 {
			sku, ok := liveByID[tier.SKUID]
			if !ok {
				continue
			}
			tier.SKUCode = strings.TrimSpace(sku.SKUCode)
		} else if code := strings.ToLower(strings.TrimSpace(tier.SKUCode)); code != "" {
			if _, ok := liveCodes[code]; !ok {
				continue
			}
		}
		kept = append(kept, tier)
	}
	return kept
}

func wholesaleTierScopeKey(skuID uint, skuCode string) string {
	if code := strings.ToLower(strings.TrimSpace(skuCode)); code != "" {
		return "code:" + code
	}
	if skuID > 0 {
		return fmt.Sprintf("id:%d", skuID)
	}
	return "all"
}

// ResolveWholesaleUnitPrice 根据商品批发价阶梯解析成交单价。
// 仅在阶梯单价低于当前基准单价时生效，避免错误配置导致价格上浮。
func ResolveWholesaleUnitPrice(product *Product, baseUnitPrice decimal.Decimal, quantity int) (unitPrice decimal.Decimal, discount decimal.Decimal, matched bool) {
	return resolveWholesaleUnitPrice(product, baseUnitPrice, 0, "", quantity, quantity)
}

// ResolveWholesaleUnitPriceForSKU 按指定 SKU 的批发价阶梯解析成交单价。
func ResolveWholesaleUnitPriceForSKU(product *Product, baseUnitPrice decimal.Decimal, skuID uint, skuCode string, matchQuantity, quantity int) (unitPrice decimal.Decimal, discount decimal.Decimal, matched bool) {
	return resolveWholesaleUnitPrice(product, baseUnitPrice, skuID, skuCode, matchQuantity, quantity)
}

// resolveWholesaleUnitPrice 解析单个订单行的批发成交价。
// matchQuantity 用于判定通用档位，quantity 为当前行数量、仅用于计算本行优惠金额。
// SKU 专属批发价优先于通用批发价；某 SKU 配了专属阶梯后，不再回退通用阶梯。
func resolveWholesaleUnitPrice(product *Product, baseUnitPrice decimal.Decimal, skuID uint, skuCode string, matchQuantity, quantity int) (unitPrice decimal.Decimal, discount decimal.Decimal, matched bool) {
	base := baseUnitPrice.Round(2)
	if product == nil || matchQuantity <= 0 || quantity <= 0 || base.LessThanOrEqual(decimal.Zero) || len(product.WholesalePrices) == 0 {
		return base, decimal.Zero, false
	}

	hasSpecificTier := hasWholesaleSpecificTier(product.WholesalePrices, skuID, skuCode)
	var best *WholesalePriceTier
	for i := range product.WholesalePrices {
		tier := &product.WholesalePrices[i]
		if tier.MinQuantity <= 0 || tier.UnitPrice.Decimal.LessThanOrEqual(decimal.Zero) {
			continue
		}
		priority := wholesaleTierMatchPriority(tier, skuID, skuCode)
		if priority <= 0 {
			continue
		}
		if hasSpecificTier && priority < 2 {
			continue
		}
		if !hasSpecificTier && priority != 1 {
			continue
		}
		tierMatchQuantity := matchQuantity
		if priority >= 2 {
			tierMatchQuantity = quantity
		}
		if tierMatchQuantity < tier.MinQuantity {
			continue
		}
		if best == nil || tier.UnitPrice.Decimal.LessThan(best.UnitPrice.Decimal) {
			best = tier
		}
	}
	if best == nil {
		return base, decimal.Zero, false
	}

	tierPrice := best.UnitPrice.Decimal.Round(2)
	if tierPrice.GreaterThanOrEqual(base) {
		return base, decimal.Zero, false
	}

	discount = base.Sub(tierPrice).Mul(decimal.NewFromInt(int64(quantity))).Round(2)
	return tierPrice, discount, true
}

func hasWholesaleSpecificTier(tiers WholesalePriceTiers, skuID uint, skuCode string) bool {
	for i := range tiers {
		if wholesaleTierMatchPriority(&tiers[i], skuID, skuCode) >= 2 {
			return true
		}
	}
	return false
}

func wholesaleTierMatchPriority(tier *WholesalePriceTier, skuID uint, skuCode string) int {
	if tier == nil {
		return 0
	}
	if tier.SKUID <= 0 && strings.TrimSpace(tier.SKUCode) == "" {
		return 1
	}
	tierCode := strings.ToLower(strings.TrimSpace(tier.SKUCode))
	skuCode = strings.ToLower(strings.TrimSpace(skuCode))
	if tier.SKUID > 0 {
		if skuID <= 0 || tier.SKUID != skuID {
			return 0
		}
		if tierCode != "" && tierCode != skuCode {
			return 0
		}
		return 3
	}
	if tierCode != "" && tierCode == skuCode {
		return 2
	}
	return 0
}

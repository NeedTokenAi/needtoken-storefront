package opsbridge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	cardsecretcontract "github.com/dujiao-next/internal/modules/cardsecret/contract"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	categoryapp "github.com/dujiao-next/internal/modules/catalog/category/application"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	mappingapp "github.com/dujiao-next/internal/modules/catalog/mapping/application"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productadmin "github.com/dujiao-next/internal/modules/catalog/product/application/admin"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"
	opsapp "github.com/dujiao-next/internal/modules/opsbridge/application"
	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	opstransport "github.com/dujiao-next/internal/modules/opsbridge/transport/http"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	redemptionapp "github.com/dujiao-next/internal/modules/redemption/application"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	resellerapp "github.com/dujiao-next/internal/modules/reseller/application"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	resellergormstore "github.com/dujiao-next/internal/modules/reseller/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingscontract "github.com/dujiao-next/internal/modules/settings/contract"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/jsonslice"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func NewHandler(c *container.Container) *opstransport.Handler {
	svc := opsapp.NewWithCatalog(
		c.OrderStore,
		c.PaymentStore,
		c.ProcurementOrderRepo,
		c.CategoryRepo,
		c.ProductRepo,
		c.ProductSKURepo,
		c.CouponRepo,
	)
	if c.CategoryService != nil {
		svc.WithCategoryStore(&categoryStoreAdapter{svc: c.CategoryService})
	}
	if c.ProductAdminService != nil {
		svc.WithProductDeleteStore(&productDeleteStoreAdapter{svc: c.ProductAdminService})
	}
	if c.CardSecretRepo != nil {
		svc.WithCardSecretStock(c.CardSecretRepo)
		svc.WithCardSecretBatchCounter(&cardSecretBatchAdapter{repo: c.CardSecretRepo})
	}
	if c.ProductMappingRepo != nil {
		var skuMappingRepo mappingcontract.SKUMappingRepository
		if c.SKUMappingRepo != nil {
			skuMappingRepo = c.SKUMappingRepo
		}
		svc.WithProductMappings(&productMappingReaderAdapter{
			mappings:    c.ProductMappingRepo,
			skuMappings: skuMappingRepo,
		})
	}
	if c.ProductRepo != nil && c.ProductSKURepo != nil {
		svc.WithSKUDeleteUoW(&skuDeleteUoWAdapter{
			products: c.ProductRepo,
			skus:     c.ProductSKURepo,
		})
	}
	if c.SettingService != nil || c.SiteConnectionService != nil {
		svc.WithPricing(&pricingStoreAdapter{
			settings:    c.SettingService,
			connections: c.SiteConnectionService,
		})
	}
	if c.SettingService != nil {
		svc.WithDisplaySettings(&displaySettingsStoreAdapter{
			settings: c.SettingService,
		})
	}
	if c.GiftCardRepo != nil {
		svc.WithGiftCards(c.GiftCardRepo)
	}
	if c.WalletRepo != nil {
		svc.WithUniversalGiftCardClaims(&universalGiftCardClaimAdapter{wallets: c.WalletRepo})
	}
	if c.PaymentChannelStore != nil || c.SettingService != nil || c.PaymentStore != nil || c.PaymentWebhookLogStore != nil {
		var defaultEmail config.EmailConfig
		if c.Config != nil {
			defaultEmail = c.Config.Email
		}
		acq := &acquiringStoreAdapter{
			channels:     c.PaymentChannelStore,
			payments:     c.PaymentService,
			paymentStore: c.PaymentStore,
			orderStore:   c.OrderStore,
			webhookLogs:  c.PaymentWebhookLogStore,
			settings:     c.SettingService,
			defaultEmail: defaultEmail,
		}
		svc.WithAcquiring(acq)
		svc.WithAcquiringOps(acq)
	}
	if c.SiteConnectionService != nil && c.ProductMappingService != nil {
		svc.WithUpstream(&upstreamStoreAdapter{
			connections: c.SiteConnectionService,
			mappings:    c.ProductMappingService,
			mappingRepo: c.ProductMappingRepo,
		})
	}
	if c.ProductMappingService != nil {
		svc.WithProductUpstreamBinder(&productUpstreamBinderAdapter{
			svc: c.ProductMappingService,
		})
	}
	if c.OrderStore != nil && c.OrderRefundService != nil {
		svc.WithOrderRefunds(&orderRefundStoreAdapter{
			orders:  c.OrderStore,
			refunds: c.OrderRefundService,
			wallets: c.WalletService,
		})
	}
	if c.UserStore != nil {
		svc.WithUserSessionRevoker(&userSessionRevokerAdapter{users: c.UserStore})
		svc.WithUsers(&userStoreAdapter{
			users:    c.UserStore,
			wallets:  c.WalletService,
			oauth:    c.ExternalIdentityStore,
			userAuth: c.UserAuthService,
			settings: c.SettingService,
			sessions: c.UserSessionService,
		})
		if c.UserSessionService != nil {
			svc.WithUserDevices(&userDeviceStoreAdapter{
				users:    c.UserStore,
				sessions: c.UserSessionService,
			})
		}
		svc.WithOrderEnricher(&orderEnricherAdapter{users: c.UserStore})
	}
	if c.OrderStore != nil || c.ProcurementOrderService != nil {
		svc.WithOrderActions(&orderActionStoreAdapter{
			orders:       c.OrderStore,
			orderService: c.OrderService,
			payments:     c.PaymentStore,
			paymentSvc:   c.PaymentService,
			fulfillments: c.FulfillmentService,
			procurements: c.ProcurementOrderService,
		})
	}
	if c.RadarSubscriptionRepo != nil && c.UserStore != nil {
		svc.WithRadarSubscriptions(&radarSubscriptionAdapter{
			radar: c.RadarSubscriptionRepo,
			users: c.UserStore,
		})
	}
	if c.WalletService != nil {
		svc.WithUnifiedOps(&unifiedOpReaderAdapter{wallets: c.WalletService})
	}
	svc.WithGrowth(&growthStoreAdapter{
		cfg:              c.Config,
		settings:         c.SettingService,
		affiliate:        c.AffiliateService,
		wallets:          c.WalletRepo,
		resellerMgmt:     c.ResellerManagementService,
		resellerWithdraw: c.ResellerAccountingWithdraw,
		resellerStore:    c.ResellerStore,
	})
	if c.RedemptionService != nil {
		svc.WithRedemptions(&redemptionStoreAdapter{svc: c.RedemptionService})
	}
	return opstransport.New(svc)
}

type categoryStoreAdapter struct {
	svc *categoryapp.Service
}

func mapCategoryModel(c categorydomain.Category) *opscontract.Category {
	name := map[string]string{}
	for k, v := range c.NameJSON {
		if str, ok := v.(string); ok {
			name[k] = str
		}
	}
	return &opscontract.Category{
		ID:        c.ID,
		ParentID:  c.ParentID,
		Slug:      c.Slug,
		Name:      name,
		Icon:      c.Icon,
		SortOrder: c.SortOrder,
		IsActive:  c.IsActive,
		CreatedAt: c.CreatedAt,
	}
}

func translateCategoryError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, categoryapp.ErrNotFound):
		return opscontract.ErrNotFound
	case errors.Is(err, categoryapp.ErrParentInvalid):
		return opscontract.ErrInvalidInput
	case errors.Is(err, categoryapp.ErrSlugExists):
		return opscontract.ErrConflict
	case errors.Is(err, categoryapp.ErrInUse):
		return opscontract.ErrCategoryInUse
	default:
		return err
	}
}

func (a *categoryStoreAdapter) Create(parentID uint, slug string, name map[string]any, icon string, sortOrder int, isActive bool) (*opscontract.Category, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	created, err := a.svc.Create(categoryapp.UpsertInput{
		ParentID:  parentID,
		Slug:      slug,
		NameJSON:  name,
		Icon:      icon,
		SortOrder: sortOrder,
	})
	if err != nil {
		return nil, translateCategoryError(err)
	}
	if !isActive {
		updated, activeErr := a.svc.SetActive(strconv.FormatUint(uint64(created.ID), 10), false)
		if activeErr != nil {
			return nil, translateCategoryError(activeErr)
		}
		created = updated
	}
	return mapCategoryModel(*created), nil
}

func (a *categoryStoreAdapter) Update(id string, parentID uint, slug string, name map[string]any, icon string, sortOrder int, isActive *bool) (*opscontract.Category, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	updated, err := a.svc.Update(id, categoryapp.UpsertInput{
		ParentID:  parentID,
		Slug:      slug,
		NameJSON:  name,
		Icon:      icon,
		SortOrder: sortOrder,
	})
	if err != nil {
		return nil, translateCategoryError(err)
	}
	if isActive != nil && updated.IsActive != *isActive {
		updated, err = a.svc.SetActive(id, *isActive)
		if err != nil {
			return nil, translateCategoryError(err)
		}
	}
	return mapCategoryModel(*updated), nil
}

func (a *categoryStoreAdapter) Delete(id string) error {
	if a.svc == nil {
		return opscontract.ErrNotConfigured
	}
	return translateCategoryError(a.svc.Delete(id))
}

type productDeleteStoreAdapter struct {
	svc *productadmin.AdminService
}

func (a *productDeleteStoreAdapter) Delete(id string) error {
	if a.svc == nil {
		return opscontract.ErrNotConfigured
	}
	err := a.svc.Delete(id)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, productcontract.ErrNotFound):
		return opscontract.ErrNotFound
	case errors.Is(err, productcontract.ErrProductHasStock):
		return opscontract.ErrProductHasStock
	case errors.Is(err, productcontract.ErrProductHasOrderRecord):
		return opscontract.ErrProductHasOrderRecord
	default:
		return err
	}
}

type skuDeleteUoWAdapter struct {
	products *productgormstore.ProductStore
	skus     *productgormstore.SKUStore
}

func (u *skuDeleteUoWAdapter) WithinTransaction(fn func(products productcontract.Repository, skus productcontract.SKURepository) error) error {
	if u.products == nil || u.skus == nil {
		return opscontract.ErrNotConfigured
	}
	return u.products.Transaction(func(tx *gorm.DB) error {
		return fn(u.products.BindTx(tx), u.skus.BindTx(tx))
	})
}

type cardSecretBatchAdapter struct {
	repo cardsecretcontract.Repository
}

func (a *cardSecretBatchAdapter) CountAvailableByProducts(productIDs []uint) (map[uint]opscontract.ProductCardSecretStock, error) {
	if a.repo == nil || len(productIDs) == 0 {
		return map[uint]opscontract.ProductCardSecretStock{}, nil
	}
	rows, err := a.repo.CountStockByProductIDs(productIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uint]opscontract.ProductCardSecretStock)
	for _, row := range rows {
		if row.Status != cardsecretdomain.StatusAvailable {
			continue
		}
		stock := out[row.ProductID]
		if stock.BySKU == nil {
			stock.BySKU = map[uint]int64{}
		}
		stock.TotalAvailable += row.Total
		stock.BySKU[row.SKUID] += row.Total
		out[row.ProductID] = stock
	}
	return out, nil
}

type productMappingReaderAdapter struct {
	mappings    mappingcontract.MappingRepository
	skuMappings mappingcontract.SKUMappingRepository
}

func (a *productMappingReaderAdapter) LookupByLocalProductIDs(productIDs []uint) (map[uint]opscontract.ProductMappingSummary, error) {
	if a.mappings == nil || len(productIDs) == 0 {
		return map[uint]opscontract.ProductMappingSummary{}, nil
	}
	rows, err := a.mappings.ListByLocalProductIDs(productIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[uint]opscontract.ProductMappingSummary, len(rows))
	mappingIDs := make([]uint, 0, len(rows))
	productIDByMappingID := make(map[uint]uint, len(rows))
	for _, row := range rows {
		out[row.LocalProductID] = opscontract.ProductMappingSummary{
			ConnectionID:       row.ConnectionID,
			LocalProductID:     row.LocalProductID,
			UpstreamProductID:  row.UpstreamProductID,
			UpstreamCategoryID: row.UpstreamCategoryID,
			UpstreamStatus:     strings.TrimSpace(row.UpstreamStatus),
			SKUs:               map[uint]opscontract.SKUMappingSummary{},
		}
		if row.ID > 0 {
			mappingIDs = append(mappingIDs, row.ID)
			productIDByMappingID[row.ID] = row.LocalProductID
		}
	}
	if a.skuMappings != nil && len(mappingIDs) > 0 {
		skuRows, err := a.skuMappings.ListByProductMappingIDs(mappingIDs)
		if err != nil {
			return nil, err
		}
		for _, sm := range skuRows {
			localProductID, ok := productIDByMappingID[sm.ProductMappingID]
			if !ok {
				continue
			}
			summary := out[localProductID]
			summary.SKUs[sm.LocalSKUID] = opscontract.SKUMappingSummary{
				LocalSKUID:       sm.LocalSKUID,
				UpstreamSKUID:    sm.UpstreamSKUID,
				UpstreamStock:    sm.UpstreamStock,
				UpstreamIsActive: sm.UpstreamIsActive,
			}
			out[localProductID] = summary
		}
	}
	return out, nil
}

type pricingStoreAdapter struct {
	settings    *settingsapp.Service
	connections *siteconnectionapp.Service
}

func (p *pricingStoreAdapter) GetSitePricing() (string, string, string, string, error) {
	siteCurrency := constants.SiteCurrencyDefault
	displayCurrency := constants.SiteCurrencyDefault
	usdCnyRate := ""
	rateUpdatedAt := ""
	if p.settings == nil {
		return siteCurrency, displayCurrency, usdCnyRate, rateUpdatedAt, nil
	}
	cfg, err := p.settings.GetConfig(map[string]interface{}{
		constants.SettingFieldSiteCurrency: constants.SiteCurrencyDefault,
	})
	if err != nil {
		return "", "", "", "", err
	}
	if cur, ok := cfg[constants.SettingFieldSiteCurrency].(string); ok && strings.TrimSpace(cur) != "" {
		siteCurrency = strings.ToUpper(strings.TrimSpace(cur))
		displayCurrency = siteCurrency
	}
	if rawPricing, ok := cfg["needtoken_pricing"].(map[string]interface{}); ok {
		if cur, ok := rawPricing["default_display_currency"].(string); ok && strings.TrimSpace(cur) != "" {
			displayCurrency = strings.ToUpper(strings.TrimSpace(cur))
		}
		if rate, ok := rawPricing["usd_cny_rate"].(string); ok {
			usdCnyRate = strings.TrimSpace(rate)
		}
		if updated, ok := rawPricing["rate_updated_at"].(string); ok {
			rateUpdatedAt = strings.TrimSpace(updated)
		}
	}
	return siteCurrency, displayCurrency, usdCnyRate, rateUpdatedAt, nil
}

func (p *pricingStoreAdapter) UpdateSitePricing(siteCurrency, defaultDisplayCurrency, usdCnyRate *string) error {
	if p.settings == nil {
		return opscontract.ErrNotConfigured
	}
	existing, err := p.settings.GetByKey(constants.SettingKeySiteConfig)
	if err != nil {
		return err
	}
	merged := map[string]interface{}{}
	for k, v := range existing {
		merged[k] = v
	}
	if siteCurrency != nil {
		cur := strings.ToUpper(strings.TrimSpace(*siteCurrency))
		if cur == "" || len(cur) > 16 {
			return opscontract.ErrInvalidInput
		}
		merged[constants.SettingFieldSiteCurrency] = cur
	}
	pricing := map[string]interface{}{}
	if raw, ok := merged["needtoken_pricing"].(map[string]interface{}); ok {
		for k, v := range raw {
			pricing[k] = v
		}
	}
	if defaultDisplayCurrency != nil {
		pricing["default_display_currency"] = strings.ToUpper(strings.TrimSpace(*defaultDisplayCurrency))
	}
	if usdCnyRate != nil {
		pricing["usd_cny_rate"] = strings.TrimSpace(*usdCnyRate)
		pricing["rate_updated_at"] = time.Now().UTC().Format(time.RFC3339)
	}
	if len(pricing) > 0 {
		merged["needtoken_pricing"] = pricing
	}
	if _, err := p.settings.Update(constants.SettingKeySiteConfig, merged); err != nil {
		var fieldErr *settingsapp.SettingFieldError
		if errors.As(err, &fieldErr) {
			return opscontract.ErrInvalidInput
		}
		return err
	}
	return nil
}

func (p *pricingStoreAdapter) ListConnectionPricing() ([]opscontract.ConnectionPricing, error) {
	if p.connections == nil {
		return []opscontract.ConnectionPricing{}, nil
	}
	rows, _, err := p.connections.List(siteconnectioncontract.ListFilter{Page: 1, PageSize: 50})
	if err != nil {
		return nil, err
	}
	out := make([]opscontract.ConnectionPricing, 0, len(rows))
	for _, c := range rows {
		out = append(out, opscontract.ConnectionPricing{
			ID:                 c.ID,
			Name:               c.Name,
			Protocol:           c.Protocol,
			Status:             c.Status,
			ExchangeRate:       c.ExchangeRate.String(),
			PriceMarkupPercent: c.PriceMarkupPercent.String(),
			PriceRoundingMode:  c.PriceRoundingMode,
			AutoSyncPrice:      c.AutoSyncPrice,
			UpdatedAt:          c.UpdatedAt,
		})
	}
	return out, nil
}

func (p *pricingStoreAdapter) UpdateConnectionPricing(id uint, exchangeRate, markupPercent *float64, roundingMode *string, autoSyncPrice *bool) error {
	if p.connections == nil {
		return opscontract.ErrNotConfigured
	}
	_, err := p.connections.Update(id, siteconnectionapp.UpdateInput{
		ExchangeRate:       exchangeRate,
		PriceMarkupPercent: markupPercent,
		PriceRoundingMode:  roundingMode,
		AutoSyncPrice:      autoSyncPrice,
	})
	if errors.Is(err, siteconnectioncontract.ErrNotFound) {
		return opscontract.ErrNotFound
	}
	return err
}

type acquiringStoreAdapter struct {
	channels               paymentcontract.ChannelStore
	payments               *paymentapp.PaymentService
	paymentStore           paymentcontract.Store
	orderStore             ordercontract.Store
	webhookLogs            paymentcontract.WebhookLogStore
	settings               *settingsapp.Service
	defaultEmail           config.EmailConfig
	invalidatePublicConfig func(context.Context) error
}

func (a *acquiringStoreAdapter) invalidatePublicConfigCache() {
	if a.invalidatePublicConfig != nil {
		_ = a.invalidatePublicConfig(context.Background())
		return
	}
	_ = cache.DelAllPublicConfig(context.Background())
}

// knownPublicChannelConfigKeys 是明确允许通过传入 nil 或空白字符串清除的公开配置键白名单。
var knownPublicChannelConfigKeys = map[string]struct{}{
	"payment_method_filter": {},
	"target_currency":       {},
	"exchange_rate":         {},
	"allowed_currencies":    {},
	"checkout_base_url":     {},
	"return_url":            {},
	"cancel_url":            {},
	"notify_url":            {},
	"remark":                {},
	"ui_mode":               {},
	"amount_precision":      {},
}

// sensitiveChannelConfigKeys 是既有支付渠道与常见网关的显式密钥/敏感配置键集合。
// 同步时收到 nil 或空白字符串必须跳过以保留原有密文，绝不可删除。
var sensitiveChannelConfigKeys = map[string]struct{}{
	"api_key":              {},
	"api_secret":           {},
	"webhook_secret":       {},
	"secret_key":           {},
	"app_secret":           {},
	"notify_secret":        {},
	"mch_secret":           {},
	"merchant_key":         {},
	"private_key":          {},
	"merchant_private_key": {},
	"public_key":           {},
	"alipay_public_key":    {},
	"wechat_public_key":    {},
	"wechatpay_public_key": {},
	"platform_public_key":  {},
	"api_v3_key":           {},
	"client_secret":        {},
	"access_token":         {},
	"auth_token":           {},
	"merchant_token":       {},
	"token":                {},
	"password":             {},
	"cert_pem":             {},
	"key_pem":              {},
	"hmac_secret":          {},
	"signing_secret":       {},
}

var sensitiveChannelConfigSubstrings = []string{
	"secret",
	"private",
	"password",
	"passwd",
	"token",
	"api_key",
	"public_key",
	"_pem",
}

func isSensitiveChannelConfigKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	if normalized == "" || strings.HasPrefix(normalized, "_") {
		return true
	}
	if _, ok := knownPublicChannelConfigKeys[normalized]; ok {
		return false
	}
	if _, ok := sensitiveChannelConfigKeys[normalized]; ok {
		return true
	}
	for _, sub := range sensitiveChannelConfigSubstrings {
		if strings.Contains(normalized, sub) {
			return true
		}
	}
	return false
}

func isEmptyChannelConfigValue(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok && strings.TrimSpace(s) == "" {
		return true
	}
	return false
}

func mergeAcquiringChannelConfig(existing jsonmap.JSON, incoming map[string]any) jsonmap.JSON {
	mergedCfg := jsonmap.JSON{}
	for k, v := range existing {
		mergedCfg[k] = v
	}
	for k, v := range incoming {
		if strings.TrimSpace(k) == "" {
			continue
		}
		if isEmptyChannelConfigValue(v) {
			if isSensitiveChannelConfigKey(k) {
				continue
			}
			delete(mergedCfg, k)
			continue
		}
		mergedCfg[k] = v
	}
	return mergedCfg
}

var safeChannelSummaryKeys = []string{
	"app_id", "mch_id", "merchant_id", "pid", "client_id",
	"api_url", "gateway_url", "checkout_base_url", "notify_url", "return_url", "cancel_url",
	"trade_type", "order_mode", "payment_environment",
	"target_currency", "exchange_rate",
	"allowed_currencies", "amount_precision", "ui_mode", "payment_method_filter", "remark",
}

func formatChannelSummaryValue(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case []string:
		cleaned := make([]string, 0, len(val))
		for _, item := range val {
			if s := strings.TrimSpace(item); s != "" {
				cleaned = append(cleaned, s)
			}
		}
		return strings.Join(cleaned, ",")
	case []any:
		cleaned := make([]string, 0, len(val))
		allStrings := true
		for _, item := range val {
			if s, ok := item.(string); ok {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					cleaned = append(cleaned, trimmed)
				}
			} else {
				allStrings = false
				break
			}
		}
		if allStrings {
			return strings.Join(cleaned, ",")
		}
		encoded, err := json.Marshal(val)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(encoded))
	case map[string]any, jsonmap.JSON:
		encoded, err := json.Marshal(val)
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(encoded))
	default:
		return strings.TrimSpace(fmt.Sprint(val))
	}
}

func mapAcquiringChannel(ch paymentdomain.PaymentChannel) opscontract.AcquiringChannel {
	summary := map[string]string{}
	opsRef := ""
	if ch.ConfigJSON != nil {
		if rawRef, ok := ch.ConfigJSON["_ops_channel_ref"]; ok && rawRef != nil {
			opsRef = strings.TrimSpace(fmt.Sprint(rawRef))
		}
		for _, k := range safeChannelSummaryKeys {
			if v, ok := ch.ConfigJSON[k]; ok && v != nil {
				str := formatChannelSummaryValue(v)
				if str != "" {
					summary[k] = str
				}
			}
		}
	}
	return opscontract.AcquiringChannel{
		ID:                 ch.ID,
		OpsChannelRef:      opsRef,
		Name:               ch.Name,
		Icon:               ch.Icon,
		ProviderType:       ch.ProviderType,
		ChannelType:        ch.ChannelType,
		InteractionMode:    ch.InteractionMode,
		PaymentEnvironment: ch.ResolvePaymentEnvironment(),
		FeeRate:            ch.FeeRate.String(),
		FixedFee:           ch.FixedFee.String(),
		MinAmount:          ch.MinAmount.String(),
		MaxAmount:          ch.MaxAmount.String(),
		PaymentRoles:       append([]string(nil), ch.PaymentRoles...),
		PaymentTypes:       append([]string(nil), ch.PaymentTypes...),
		ConfigSummary:      summary,
		IsActive:           ch.IsActive,
		SortOrder:          ch.SortOrder,
		UpdatedAt:          ch.UpdatedAt,
	}
}

func parseOptionalMoney(raw string) (money.Amount, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return money.FromDecimal(decimal.Zero), nil
	}
	dec, err := decimal.NewFromString(trimmed)
	if err != nil || dec.IsNegative() {
		return money.Amount{}, opscontract.ErrInvalidInput
	}
	return money.FromDecimal(dec), nil
}

func (a *acquiringStoreAdapter) ListChannels() ([]opscontract.AcquiringChannel, int64, error) {
	if a.channels == nil {
		return nil, 0, opscontract.ErrNotConfigured
	}
	rows, total, err := a.channels.List(paymentcontract.ChannelListFilter{Page: 1, PageSize: 200})
	if err != nil {
		return nil, 0, err
	}
	out := make([]opscontract.AcquiringChannel, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapAcquiringChannel(row))
	}
	return out, total, nil
}

func (a *acquiringStoreAdapter) UpsertChannel(input opscontract.UpsertAcquiringChannelInput) (*opscontract.AcquiringChannel, error) {
	if a.channels == nil {
		return nil, opscontract.ErrNotConfigured
	}
	opsRef := strings.TrimSpace(input.OpsChannelRef)
	env := strings.ToLower(strings.TrimSpace(input.PaymentEnvironment))
	if env == "" {
		env = "live"
	}
	if env != "live" && env != "sandbox" {
		return nil, opscontract.ErrInvalidInput
	}
	feeRate, err := parseOptionalMoney(input.FeeRate)
	if err != nil {
		return nil, err
	}
	fixedFee, err := parseOptionalMoney(input.FixedFee)
	if err != nil {
		return nil, err
	}
	minAmount, err := parseOptionalMoney(input.MinAmount)
	if err != nil {
		return nil, err
	}
	maxAmount, err := parseOptionalMoney(input.MaxAmount)
	if err != nil {
		return nil, err
	}

	var target *paymentdomain.PaymentChannel
	if input.ID > 0 {
		existing, getErr := a.channels.GetByID(input.ID)
		if getErr != nil {
			return nil, getErr
		}
		if existing == nil {
			return nil, opscontract.ErrNotFound
		}
		target = existing
	} else if opsRef != "" {
		rows, _, listErr := a.channels.List(paymentcontract.ChannelListFilter{Page: 1, PageSize: 200})
		if listErr != nil {
			return nil, listErr
		}
		for i := range rows {
			if rows[i].ConfigJSON != nil && strings.TrimSpace(fmt.Sprint(rows[i].ConfigJSON["_ops_channel_ref"])) == opsRef {
				found := rows[i]
				target = &found
				break
			}
		}
	}

	var existingCfg jsonmap.JSON
	if target != nil {
		existingCfg = target.ConfigJSON
	}
	mergedCfg := mergeAcquiringChannelConfig(existingCfg, input.ConfigJSON)
	if opsRef != "" {
		mergedCfg["_ops_channel_ref"] = opsRef
	}
	mergedCfg["payment_environment"] = env

	active := true
	if target != nil {
		active = target.IsActive
	}
	if input.IsActive != nil {
		active = *input.IsActive
	}

	roles := input.PaymentRoles
	if len(roles) == 0 && target != nil {
		roles = target.PaymentRoles
	}
	if len(roles) == 0 {
		roles = []string{constants.PaymentRoleMember, constants.PaymentRoleGuest}
	}
	types := input.PaymentTypes
	if len(types) == 0 && target != nil {
		types = target.PaymentTypes
	}
	if len(types) == 0 {
		types = []string{constants.PaymentTypeOrder}
	}

	now := time.Now().UTC()
	var ch paymentdomain.PaymentChannel
	if target != nil {
		ch = *target
	} else {
		ch.CreatedAt = now
	}
	ch.Name = strings.TrimSpace(input.Name)
	if strings.TrimSpace(input.Icon) != "" || target == nil {
		ch.Icon = strings.TrimSpace(input.Icon)
	}
	ch.ProviderType = strings.ToLower(strings.TrimSpace(input.ProviderType))
	ch.ChannelType = strings.ToLower(strings.TrimSpace(input.ChannelType))
	ch.InteractionMode = strings.ToLower(strings.TrimSpace(input.InteractionMode))
	ch.FeeRate = feeRate
	ch.FixedFee = fixedFee
	ch.MinAmount = minAmount
	ch.MaxAmount = maxAmount
	ch.HideAmountOutRange = input.HideAmountOutRange
	ch.PaymentRoles = jsonslice.Strings(roles)
	ch.PaymentTypes = jsonslice.Strings(types)
	ch.ConfigJSON = mergedCfg
	ch.IsActive = active
	ch.SortOrder = input.SortOrder
	ch.UpdatedAt = now

	if a.payments != nil {
		if valErr := a.payments.ValidateChannel(&ch); valErr != nil {
			return nil, opscontract.ErrInvalidInput
		}
	}
	if target != nil {
		if err := a.channels.Update(&ch); err != nil {
			return nil, err
		}
	} else {
		if err := a.channels.Create(&ch); err != nil {
			return nil, err
		}
	}
	if a.payments != nil {
		a.payments.InvalidateChannelCapabilityCache(ch.ID)
	}
	a.invalidatePublicConfigCache()
	out := mapAcquiringChannel(ch)
	return &out, nil
}

func (a *acquiringStoreAdapter) UpdateChannelStatus(id uint, active bool) (*opscontract.AcquiringChannel, error) {
	if a.channels == nil {
		return nil, opscontract.ErrNotConfigured
	}
	ch, err := a.channels.GetByID(id)
	if err != nil {
		return nil, err
	}
	if ch == nil {
		return nil, opscontract.ErrNotFound
	}
	ch.IsActive = active
	ch.UpdatedAt = time.Now().UTC()
	if err := a.channels.Update(ch); err != nil {
		return nil, err
	}
	if a.payments != nil {
		a.payments.InvalidateChannelCapabilityCache(ch.ID)
	}
	a.invalidatePublicConfigCache()
	out := mapAcquiringChannel(*ch)
	return &out, nil
}

func (a *acquiringStoreAdapter) MailHealth() (*opscontract.MailHealthResult, error) {
	now := time.Now().UTC()
	res := &opscontract.MailHealthResult{
		Source:      "storefront",
		CollectedAt: now,
		Freshness:   "fresh",
		Enabled:     a.defaultEmail.Enabled,
		Host:        strings.TrimSpace(a.defaultEmail.Host),
		Port:        a.defaultEmail.Port,
		From:        strings.TrimSpace(a.defaultEmail.From),
	}
	if a.settings != nil {
		if smtp, err := a.settings.GetSMTPSetting(a.defaultEmail); err == nil {
			res.Enabled = smtp.Enabled
			res.Host = strings.TrimSpace(smtp.Host)
			res.Port = smtp.Port
			res.From = strings.TrimSpace(smtp.From)
		}
	}
	res.Configured = res.Host != "" && res.Port > 0 && res.From != ""
	switch {
	case res.Enabled && res.Configured:
		res.Status = "ready"
	case res.Configured && !res.Enabled:
		res.Status = "disabled"
	default:
		res.Status = "unconfigured"
	}
	return res, nil
}

var safeAcquiringPaymentSummaryKeys = []string{
	"moincash_mode",
	"moincash_ui_mode",
	"moincash_attempt_order_id",
	"moincash_order_no",
	"moincash_payment_method",
	"moincash_paid_currency",
	"moincash_paid_amount",
	"moincash_received_amount",
	"moincash_quote_pricing_currency",
	"moincash_quote_pricing_amount",
	"moincash_quote_pay_currency",
	"moincash_quote_pay_amount",
	"moincash_quote_rate",
	"moincash_quote_source",
	"moincash_tx_hash",
	"moincash_custody_mode",
	"moincash_verification",
	"display_channel_type",
}

func buildAcquiringPaymentSummary(p paymentdomain.Payment) map[string]string {
	summary := map[string]string{}
	if p.ProviderPayload != nil {
		for _, k := range safeAcquiringPaymentSummaryKeys {
			if raw, ok := p.ProviderPayload[k]; ok && raw != nil {
				if val := formatChannelSummaryValue(raw); val != "" {
					summary[k] = val
				}
			}
		}
	}
	if exc := strings.TrimSpace(p.ExceptionCode); exc != "" {
		summary["exception_code"] = exc
	}
	if len(summary) == 0 {
		return nil
	}
	return summary
}

func (a *acquiringStoreAdapter) mapAcquiringPayments(rows []paymentdomain.Payment) ([]opscontract.AcquiringPayment, error) {
	orderIDSet := make(map[uint]struct{}, len(rows))
	channelIDSet := make(map[uint]struct{}, len(rows))
	paymentIDs := make([]uint, 0, len(rows))
	for _, row := range rows {
		paymentIDs = append(paymentIDs, row.ID)
		if row.OrderID > 0 {
			orderIDSet[row.OrderID] = struct{}{}
		}
		if row.ChannelID > 0 {
			channelIDSet[row.ChannelID] = struct{}{}
		}
	}

	orderNoByID := make(map[uint]string, len(orderIDSet))
	if a.orderStore != nil && len(orderIDSet) > 0 {
		ids := make([]uint, 0, len(orderIDSet))
		for id := range orderIDSet {
			ids = append(ids, id)
		}
		orders, err := a.orderStore.GetByIDs(ids)
		if err != nil {
			return nil, err
		}
		for _, o := range orders {
			orderNoByID[o.ID] = strings.TrimSpace(o.OrderNo)
		}
	}

	channelNameByID := make(map[uint]string, len(channelIDSet))
	if a.channels != nil && len(channelIDSet) > 0 {
		ids := make([]uint, 0, len(channelIDSet))
		for id := range channelIDSet {
			ids = append(ids, id)
		}
		channels, err := a.channels.ListByIDs(ids)
		if err != nil {
			return nil, err
		}
		for _, ch := range channels {
			channelNameByID[ch.ID] = strings.TrimSpace(ch.Name)
		}
	}

	latestLogByPaymentID := make(map[uint]paymentdomain.PaymentWebhookLog)
	if a.webhookLogs != nil && len(paymentIDs) > 0 {
		logsMap, err := a.webhookLogs.GetLatestByPaymentIDs(paymentIDs)
		if err != nil {
			return nil, err
		}
		latestLogByPaymentID = logsMap
	}

	items := make([]opscontract.AcquiringPayment, 0, len(rows))
	for _, row := range rows {
		latestVerify := ""
		if rec, ok := latestLogByPaymentID[row.ID]; ok {
			latestVerify = strings.TrimSpace(rec.VerifyStatus)
		}
		channelName := strings.TrimSpace(row.ChannelName)
		if channelName == "" {
			channelName = channelNameByID[row.ChannelID]
		}
		items = append(items, opscontract.AcquiringPayment{
			ID:                 row.ID,
			OrderNo:            orderNoByID[row.OrderID],
			GatewayOrderNo:     strings.TrimSpace(row.GatewayOrderNo),
			ProviderType:       strings.TrimSpace(row.ProviderType),
			ChannelID:          row.ChannelID,
			ChannelName:        channelName,
			ProviderRef:        strings.TrimSpace(row.ProviderRef),
			Amount:             row.Amount.String(),
			Currency:           strings.ToUpper(strings.TrimSpace(row.Currency)),
			Status:             strings.TrimSpace(row.Status),
			PaymentEnvironment: row.FrozenPaymentEnvironment(),
			CallbackAt:         row.CallbackAt,
			CreatedAt:          row.CreatedAt,
			UpdatedAt:          row.UpdatedAt,
			LatestVerifyStatus: latestVerify,
			Summary:            buildAcquiringPaymentSummary(row),
		})
	}
	return items, nil
}

func (a *acquiringStoreAdapter) ListAcquiringPayments(filter opscontract.AcquiringPaymentsFilter) (*opscontract.AcquiringPaymentsResult, error) {
	if a.paymentStore == nil {
		return nil, opscontract.ErrNotConfigured
	}
	rows, total, err := a.paymentStore.ListAdmin(paymentcontract.ListFilter{
		Page:               filter.Page,
		PageSize:           filter.PageSize,
		ProviderType:       filter.ProviderType,
		Status:             filter.Status,
		OrderNo:            filter.OrderNo,
		ProviderRef:        filter.ProviderRef,
		PaymentEnvironment: filter.PaymentEnvironment,
	})
	if err != nil {
		return nil, err
	}
	items, err := a.mapAcquiringPayments(rows)
	if err != nil {
		return nil, err
	}
	return &opscontract.AcquiringPaymentsResult{
		Source:      "storefront",
		CollectedAt: time.Now().UTC(),
		Freshness:   "fresh",
		Items:       items,
		Total:       total,
		Page:        filter.Page,
		PageSize:    filter.PageSize,
	}, nil
}

func (a *acquiringStoreAdapter) RefreshAcquiringPayment(ctx context.Context, id uint) (*opscontract.AcquiringPayment, error) {
	if a.payments == nil {
		return nil, opscontract.ErrNotConfigured
	}
	updated, err := a.payments.CapturePayment(paymentapp.CapturePaymentInput{
		PaymentID: id,
		Context:   ctx,
	})
	if err != nil {
		switch {
		case errors.Is(err, paymentapp.ErrPaymentNotFound), errors.Is(err, paymentapp.ErrPaymentChannelNotFound):
			return nil, opscontract.ErrNotFound
		case errors.Is(err, paymentapp.ErrPaymentInvalid),
			errors.Is(err, paymentapp.ErrPaymentProviderNotSupported),
			errors.Is(err, paymentapp.ErrPaymentChannelConfigInvalid),
			errors.Is(err, paymentapp.ErrPaymentStatusInvalid),
			errors.Is(err, paymentapp.ErrPaymentWebhookEnvMismatch),
			errors.Is(err, paymentapp.ErrPaymentAmountMismatch),
			errors.Is(err, paymentapp.ErrPaymentCurrencyMismatch):
			return nil, opscontract.ErrInvalidInput
		default:
			return nil, err
		}
	}
	if updated == nil {
		return nil, opscontract.ErrNotFound
	}
	items, err := a.mapAcquiringPayments([]paymentdomain.Payment{*updated})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, opscontract.ErrNotFound
	}
	out := items[0]
	return &out, nil
}

func (a *acquiringStoreAdapter) ListAcquiringWebhookLogs(filter opscontract.AcquiringWebhookLogsFilter) (*opscontract.AcquiringWebhookLogsResult, error) {
	if a.webhookLogs == nil {
		return nil, opscontract.ErrNotConfigured
	}
	rows, total, err := a.webhookLogs.List(paymentcontract.WebhookLogListFilter{
		Page:         filter.Page,
		PageSize:     filter.PageSize,
		ProviderType: filter.ProviderType,
		ChannelID:    filter.ChannelID,
		OrderNo:      filter.OrderNo,
		EventID:      filter.EventID,
		VerifyStatus: filter.VerifyStatus,
	})
	if err != nil {
		return nil, err
	}
	items := make([]opscontract.AcquiringWebhookLog, 0, len(rows))
	for _, row := range rows {
		var headers map[string]any
		if len(row.HeadersJSON) > 0 {
			headers = make(map[string]any, len(row.HeadersJSON))
			for k, v := range row.HeadersJSON {
				headers[k] = v
			}
		}
		items = append(items, opscontract.AcquiringWebhookLog{
			ID:                 row.ID,
			ProviderType:       row.ProviderType,
			ChannelID:          row.ChannelID,
			PaymentID:          row.PaymentID,
			OrderNo:            row.OrderNo,
			EventID:            row.EventID,
			EventType:          row.EventType,
			PaymentEnvironment: row.PaymentEnvironment,
			VerifyStatus:       row.VerifyStatus,
			ErrorMessage:       row.ErrorMessage,
			HTTPStatus:         row.HTTPStatus,
			ClientIP:           row.ClientIP,
			HeadersJSON:        headers,
			RawBody:            row.RawBody,
			ReceivedAt:         row.ReceivedAt,
		})
	}
	return &opscontract.AcquiringWebhookLogsResult{
		Source:      "storefront",
		CollectedAt: time.Now().UTC(),
		Freshness:   "fresh",
		Items:       items,
		Total:       total,
		Page:        filter.Page,
		PageSize:    filter.PageSize,
	}, nil
}

type upstreamMappingService interface {
	ListUpstreamCategories(connectionID uint) ([]upstream.UpstreamCategory, bool, error)
	ListUpstreamProducts(connectionID uint, page, pageSize int) (*upstream.ProductListResult, error)
	SyncProduct(mappingID uint) error
	BatchImportUpstreamProducts(connectionID uint, upstreamProductIDs []uint, categoryID uint, autoCreateCategory bool) ([]mappingapp.BatchUpstreamProductImportOutcome, error)
}

type upstreamStoreAdapter struct {
	connections *siteconnectionapp.Service
	mappings    upstreamMappingService
	mappingRepo mappingcontract.MappingRepository
}

type productUpstreamBinderService interface {
	BindLocalProduct(localProductID uint, input mappingapp.BindLocalProductInput) (*mappingapp.BindLocalProductResult, error)
	UnbindLocalProduct(localProductID uint, input mappingapp.UnbindLocalProductInput) (*mappingapp.UnbindLocalProductResult, error)
	SyncLocalProduct(localProductID uint, input mappingapp.SyncLocalProductInput) (*mappingapp.SyncLocalProductResult, error)
}

type productUpstreamBinderAdapter struct {
	svc productUpstreamBinderService
}

func translateProductUpstreamBindError(err error) error {
	if err == nil {
		return nil
	}
	var valErr *mappingcontract.BindValidationError
	if errors.As(err, &valErr) {
		return &opscontract.InvalidInputError{
			Code:    valErr.Code,
			Message: valErr.Message,
			Details: valErr.Details,
		}
	}
	var confErr *mappingcontract.BindConflictError
	if errors.As(err, &confErr) {
		return &opscontract.ConflictError{
			Code:    confErr.Code,
			Message: confErr.Message,
			Details: confErr.Details,
		}
	}
	switch {
	case errors.Is(err, mappingcontract.ErrLocalProductNotFound),
		errors.Is(err, mappingcontract.ErrMappingNotFound),
		errors.Is(err, mappingcontract.ErrUpstreamProductNotFound),
		errors.Is(err, siteconnectioncontract.ErrNotFound):
		return opscontract.ErrNotFound
	case errors.Is(err, mappingcontract.ErrConnectionNotActive):
		return &opscontract.InvalidInputError{
			Code:    "upstream_connection_inactive",
			Message: "指定的上游连接未处于启用状态，请先启用后再绑定",
		}
	case errors.Is(err, mappingcontract.ErrBindInvalidInput):
		return opscontract.ErrInvalidInput
	case errors.Is(err, mappingcontract.ErrMappingAlreadyExists),
		errors.Is(err, mappingcontract.ErrBindConflict):
		return &opscontract.ConflictError{
			Code:    "upstream_product_already_mapped",
			Message: "该上游标品已被其他本地商品绑定",
		}
	default:
		return err
	}
}

func (a *productUpstreamBinderAdapter) BindProductUpstream(productID uint, input opscontract.BindProductUpstreamInput) (*opscontract.BindProductUpstreamResult, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	skuBindings := make([]mappingapp.SKUBindingInput, 0, len(input.SKUBindings))
	for _, b := range input.SKUBindings {
		skuBindings = append(skuBindings, mappingapp.SKUBindingInput{
			LocalSKUID:    b.LocalSKUID,
			UpstreamSKUID: b.UpstreamSKUID,
		})
	}
	res, err := a.svc.BindLocalProduct(productID, mappingapp.BindLocalProductInput{
		ConnectionID:             input.ConnectionID,
		UpstreamProductID:        input.UpstreamProductID,
		SKUBindings:              skuBindings,
		PreserveLocalPrice:       input.PreserveLocalPrice,
		PreserveLocalContent:     input.PreserveLocalContent,
		SyncManualForm:           input.SyncManualForm,
		ForceIgnoreUnusedSecrets: input.ForceIgnoreUnusedSecrets,
	})
	if err != nil {
		return nil, translateProductUpstreamBindError(err)
	}
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return &opscontract.BindProductUpstreamResult{
		Source:                  "storefront",
		CollectedAt:             time.Now().UTC(),
		MappingID:               res.MappingID,
		ConnectionID:            res.ConnectionID,
		UpstreamProductID:       res.UpstreamProductID,
		UpstreamStatus:          res.UpstreamStatus,
		LocalSKUID:              res.LocalSKUID,
		UpstreamSKUID:           res.UpstreamSKUID,
		UpstreamSKUCode:         res.UpstreamSKUCode,
		UpstreamStock:           res.UpstreamStock,
		EntitlementContractKind: res.EntitlementContractKind,
		EntitlementContractHash: res.EntitlementContractHash,
		Warnings:                warnings,
	}, nil
}

func (a *productUpstreamBinderAdapter) UnbindProductUpstream(productID uint, input opscontract.UnbindProductUpstreamInput) (*opscontract.UnbindProductUpstreamResult, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	res, err := a.svc.UnbindLocalProduct(productID, mappingapp.UnbindLocalProductInput{
		TargetFulfillmentType: input.TargetFulfillmentType,
		KeepActive:            input.KeepActive,
		ManualStockTotal:      input.ManualStockTotal,
	})
	if err != nil {
		return nil, translateProductUpstreamBindError(err)
	}
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return &opscontract.UnbindProductUpstreamResult{
		Source:                "storefront",
		CollectedAt:           time.Now().UTC(),
		Unbound:               res.Unbound,
		WasMapped:             res.WasMapped,
		ClearedMappingID:      res.ClearedMappingID,
		ClearedSKUCount:       res.ClearedSKUCount,
		TargetFulfillmentType: res.TargetFulfillmentType,
		Warnings:              warnings,
	}, nil
}

func (a *productUpstreamBinderAdapter) SyncProductUpstream(productID uint, input opscontract.SyncProductUpstreamInput) (*opscontract.SyncProductUpstreamResult, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	res, err := a.svc.SyncLocalProduct(productID, mappingapp.SyncLocalProductInput{
		PreserveLocalPrice:   input.PreserveLocalPrice,
		PreserveLocalContent: input.PreserveLocalContent,
		SyncManualForm:       input.SyncManualForm,
		IncludeInactive:      input.IncludeInactive,
	})
	if err != nil {
		return nil, translateProductUpstreamBindError(err)
	}
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return &opscontract.SyncProductUpstreamResult{
		Source:                  "storefront",
		CollectedAt:             time.Now().UTC(),
		MappingID:               res.MappingID,
		ConnectionID:            res.ConnectionID,
		UpstreamProductID:       res.UpstreamProductID,
		UpstreamStatus:          res.UpstreamStatus,
		EntitlementContractKind: res.EntitlementContractKind,
		EntitlementContractHash: res.EntitlementContractHash,
		Warnings:                warnings,
	}, nil
}

func mapUpstreamConn(c siteconnectiondomain.Connection) opscontract.UpstreamConnection {
	return opscontract.UpstreamConnection{
		ID:                 c.ID,
		Name:               c.Name,
		BaseURL:            c.BaseURL,
		ApiKey:             c.ApiKey,
		Protocol:           c.Protocol,
		CallbackURL:        c.CallbackURL,
		Status:             c.Status,
		LastPingAt:         c.LastPingAt,
		LastPingOK:         c.LastPingOK,
		ExchangeRate:       c.ExchangeRate.StringFixed(4),
		PriceMarkupPercent: c.PriceMarkupPercent.StringFixed(2),
		PriceRoundingMode:  c.PriceRoundingMode,
		AutoSyncPrice:      c.AutoSyncPrice,
		UpdatedAt:          c.UpdatedAt.UTC(),
	}
}

func (u *upstreamStoreAdapter) ListConnections() ([]opscontract.UpstreamConnection, int64, error) {
	if u.connections == nil {
		return nil, 0, opscontract.ErrNotConfigured
	}
	rows, total, err := u.connections.List(siteconnectioncontract.ListFilter{Page: 1, PageSize: 100})
	if err != nil {
		return nil, 0, err
	}
	out := make([]opscontract.UpstreamConnection, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapUpstreamConn(row))
	}
	return out, total, nil
}

func (u *upstreamStoreAdapter) SaveConnection(input opscontract.SaveUpstreamConnectionInput) (*opscontract.UpstreamConnection, error) {
	if u.connections == nil {
		return nil, opscontract.ErrNotConfigured
	}
	baseURL := strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	targetID := input.ID
	if targetID == 0 {
		existing, _, err := u.connections.List(siteconnectioncontract.ListFilter{Page: 1, PageSize: 100})
		if err != nil {
			return nil, err
		}
		for _, item := range existing {
			if strings.EqualFold(strings.TrimRight(strings.TrimSpace(item.BaseURL), "/"), baseURL) {
				targetID = item.ID
				break
			}
		}
	}

	var saved *siteconnectiondomain.Connection
	var err error
	if targetID > 0 {
		saved, err = u.connections.Update(targetID, siteconnectionapp.UpdateInput{
			Name:               input.Name,
			BaseURL:            baseURL,
			ApiKey:             input.ApiKey,
			ApiSecret:          input.ApiSecret,
			Protocol:           input.Protocol,
			CallbackURL:        input.CallbackURL,
			ExchangeRate:       input.ExchangeRate,
			PriceMarkupPercent: input.PriceMarkupPercent,
			PriceRoundingMode:  input.PriceRoundingMode,
			AutoSyncPrice:      input.AutoSyncPrice,
		})
	} else {
		if strings.TrimSpace(input.ApiSecret) == "" {
			return nil, opscontract.ErrInvalidInput
		}
		exRate := 1.0
		if input.ExchangeRate != nil && *input.ExchangeRate > 0 {
			exRate = *input.ExchangeRate
		}
		markup := 0.0
		if input.PriceMarkupPercent != nil && *input.PriceMarkupPercent >= 0 {
			markup = *input.PriceMarkupPercent
		}
		rounding := "none"
		if input.PriceRoundingMode != nil && strings.TrimSpace(*input.PriceRoundingMode) != "" {
			rounding = strings.TrimSpace(*input.PriceRoundingMode)
		}
		autoSync := false
		if input.AutoSyncPrice != nil {
			autoSync = *input.AutoSyncPrice
		}
		saved, err = u.connections.Create(siteconnectionapp.CreateInput{
			Name:               input.Name,
			BaseURL:            baseURL,
			ApiKey:             input.ApiKey,
			ApiSecret:          input.ApiSecret,
			Protocol:           input.Protocol,
			CallbackURL:        input.CallbackURL,
			ExchangeRate:       exRate,
			PriceMarkupPercent: markup,
			PriceRoundingMode:  rounding,
			AutoSyncPrice:      autoSync,
		})
	}
	if err != nil {
		if errors.Is(err, siteconnectioncontract.ErrInvalid) {
			return nil, opscontract.ErrInvalidInput
		}
		if errors.Is(err, siteconnectioncontract.ErrNotFound) {
			return nil, opscontract.ErrNotFound
		}
		return nil, err
	}

	shouldPing := true
	if input.Ping != nil {
		shouldPing = *input.Ping
	}
	var pingSite, pingErrStr string
	if shouldPing {
		pingRes, pingErr := u.connections.Ping(saved.ID)
		if pingErr != nil {
			pingErrStr = pingErr.Error()
		} else if pingRes != nil {
			pingSite = pingRes.SiteName
		}
		if reloaded, getErr := u.connections.GetByID(saved.ID); getErr == nil && reloaded != nil {
			saved = reloaded
		}
	}
	out := mapUpstreamConn(*saved)
	out.PingSiteName = pingSite
	out.PingError = pingErrStr
	return &out, nil
}

func (u *upstreamStoreAdapter) UpdateConnectionStatus(id uint, status string) (*opscontract.UpstreamConnection, error) {
	if u.connections == nil {
		return nil, opscontract.ErrNotConfigured
	}
	if err := u.connections.SetStatus(id, status); err != nil {
		if errors.Is(err, siteconnectioncontract.ErrNotFound) {
			return nil, opscontract.ErrNotFound
		}
		return nil, err
	}
	reloaded, err := u.connections.GetByID(id)
	if err != nil {
		return nil, err
	}
	if reloaded == nil {
		return nil, opscontract.ErrNotFound
	}
	out := mapUpstreamConn(*reloaded)
	return &out, nil
}

func (u *upstreamStoreAdapter) DeleteConnection(id uint) error {
	if u.connections == nil {
		return opscontract.ErrNotConfigured
	}
	conn, err := u.connections.GetByID(id)
	if err != nil {
		if errors.Is(err, siteconnectioncontract.ErrNotFound) {
			return opscontract.ErrNotFound
		}
		return err
	}
	if conn == nil {
		return opscontract.ErrNotFound
	}
	if strings.EqualFold(strings.TrimSpace(conn.Status), constants.ConnectionStatusActive) {
		return &opscontract.ConflictError{Code: "upstream_connection_active"}
	}
	if err := u.connections.Delete(id); err != nil {
		if errors.Is(err, siteconnectioncontract.ErrNotFound) {
			return opscontract.ErrNotFound
		}
		return err
	}
	return nil
}

func (u *upstreamStoreAdapter) FetchCatalog(connectionID uint) (*opscontract.UpstreamCatalogResult, error) {
	if u.mappings == nil {
		return nil, opscontract.ErrNotConfigured
	}
	cats, catSupported, catErr := u.mappings.ListUpstreamCategories(connectionID)
	if catErr != nil {
		if errors.Is(catErr, siteconnectioncontract.ErrNotFound) {
			return nil, opscontract.ErrNotFound
		}
		return nil, catErr
	}
	var allProducts []opscontract.UpstreamCatalogProduct
	total := 0
	mappedByUpID := map[uint]mappingdomain.Mapping{}
	if u.mappingRepo != nil {
		if existing, _, listErr := u.mappingRepo.List(mappingcontract.ListFilter{ConnectionID: connectionID, Page: 1, PageSize: 500}); listErr == nil {
			for _, m := range existing {
				mappedByUpID[m.UpstreamProductID] = m
			}
		}
	}

	for page := 1; page <= 10; page++ {
		prodRes, prodErr := u.mappings.ListUpstreamProducts(connectionID, page, 50)
		if prodErr != nil {
			return nil, prodErr
		}
		total = prodRes.Total
		for _, item := range prodRes.Items {
			m, isMapped := mappedByUpID[item.ID]
			skuCodes := make([]string, 0, len(item.SKUs))
			for _, sku := range item.SKUs {
				if code := strings.TrimSpace(sku.SKUCode); code != "" {
					skuCodes = append(skuCodes, code)
				}
			}
			allProducts = append(allProducts, opscontract.UpstreamCatalogProduct{
				ID:                      item.ID,
				CategoryID:              item.CategoryID,
				Slug:                    item.Slug,
				Title:                   map[string]any(item.Title),
				PriceAmount:             item.PriceAmount,
				Currency:                item.Currency,
				IsActive:                item.IsActive,
				SKUCount:                len(item.SKUs),
				SKUCodes:                skuCodes,
				RequiresReservation:     item.RequiresReservation,
				EntitlementContractHash: item.EntitlementContractHash,
				Mapped:                  isMapped,
				MappingID:               m.ID,
				LocalProductID:          m.LocalProductID,
			})
		}
		if len(prodRes.Items) < 50 || page*50 >= prodRes.Total {
			break
		}
	}

	outCats := make([]opscontract.UpstreamCatalogCategory, 0, len(cats))
	for _, c := range cats {
		outCats = append(outCats, opscontract.UpstreamCatalogCategory{
			ID:        c.ID,
			ParentID:  c.ParentID,
			Slug:      c.Slug,
			Name:      map[string]any(c.Name),
			SortOrder: c.SortOrder,
		})
	}
	return &opscontract.UpstreamCatalogResult{
		Source:              "storefront",
		CollectedAt:         time.Now().UTC(),
		Freshness:           "fresh",
		ConnectionID:        connectionID,
		CategoriesSupported: catSupported,
		Categories:          outCats,
		Products:            allProducts,
		Total:               total,
	}, nil
}

func (u *upstreamStoreAdapter) ImportOrSync(connectionID uint, input opscontract.ImportUpstreamProductsInput) (*opscontract.ImportUpstreamProductsResult, error) {
	if u.mappings == nil || u.mappingRepo == nil {
		return nil, opscontract.ErrNotConfigured
	}
	autoCreate := true
	if input.AutoCreateCategory != nil {
		autoCreate = *input.AutoCreateCategory
	}
	skuCode := strings.TrimSpace(input.SKUCode)
	targetIDs := append([]uint(nil), input.UpstreamProductIDs...)
	res := &opscontract.ImportUpstreamProductsResult{
		Source:       "storefront",
		CollectedAt:  time.Now().UTC(),
		ConnectionID: connectionID,
	}

	if len(targetIDs) == 0 && skuCode != "" {
		cat, err := u.FetchCatalog(connectionID)
		if err != nil {
			return nil, err
		}
		for _, p := range cat.Products {
			matched := strings.EqualFold(strings.TrimSpace(p.Slug), skuCode)
			if !matched {
				for _, sc := range p.SKUCodes {
					if strings.EqualFold(strings.TrimSpace(sc), skuCode) {
						matched = true
						break
					}
				}
			}
			if matched {
				targetIDs = append(targetIDs, p.ID)
			}
		}
		if len(targetIDs) == 0 {
			res.SkippedReason = "sku_not_found_in_upstream_catalog"
			return res, nil
		}
	} else if len(targetIDs) == 0 && input.SyncStockOnly {
		existingList, _, err := u.mappingRepo.List(mappingcontract.ListFilter{ConnectionID: connectionID, Page: 1, PageSize: 500})
		if err != nil {
			return nil, err
		}
		for _, m := range existingList {
			if m.UpstreamProductID > 0 {
				targetIDs = append(targetIDs, m.UpstreamProductID)
			}
		}
		if len(targetIDs) == 0 {
			res.SkippedReason = "no_mapped_products"
			return res, nil
		}
	} else if len(targetIDs) == 0 {
		cat, err := u.FetchCatalog(connectionID)
		if err != nil {
			return nil, err
		}
		for _, p := range cat.Products {
			if p.IsActive {
				targetIDs = append(targetIDs, p.ID)
			}
		}
	}

	res.Requested = len(targetIDs)
	var toImport []uint
	for _, upID := range targetIDs {
		if upID == 0 {
			continue
		}
		existing, err := u.mappingRepo.GetByConnectionAndUpstreamID(connectionID, upID)
		if err != nil {
			res.Failures = append(res.Failures, opscontract.ImportUpstreamProductsFailure{UpstreamProductID: upID, Error: err.Error()})
			continue
		}
		if existing != nil {
			if syncErr := u.mappings.SyncProduct(existing.ID); syncErr != nil {
				res.Failures = append(res.Failures, opscontract.ImportUpstreamProductsFailure{UpstreamProductID: upID, Error: syncErr.Error()})
			} else {
				res.SyncedCount++
			}
			continue
		}
		if input.SyncStockOnly {
			res.SkippedCount++
			continue
		}
		toImport = append(toImport, upID)
	}
	if input.SyncStockOnly && res.SyncedCount == 0 && res.SkippedCount > 0 && len(res.Failures) == 0 {
		res.SkippedReason = "target_sku_not_mapped"
	}
	if len(toImport) > 0 {
		outcomes, err := u.mappings.BatchImportUpstreamProducts(connectionID, toImport, input.LocalCategoryID, autoCreate)
		if err != nil {
			return nil, err
		}
		for _, out := range outcomes {
			if out.Err != nil {
				res.Failures = append(res.Failures, opscontract.ImportUpstreamProductsFailure{UpstreamProductID: out.UpstreamProductID, Error: out.Err.Error()})
			} else {
				res.ImportedCount++
			}
		}
	}
	return res, nil
}

type orderRefundStoreAdapter struct {
	orders  ordercontract.Store
	refunds *orderrefund.Service
	wallets *walletapp.Service
}

func findExactOrderByNo(rows []orderdomain.Order, orderNo string) *orderdomain.Order {
	for i := range rows {
		if strings.EqualFold(strings.TrimSpace(rows[i].OrderNo), orderNo) {
			found := rows[i]
			return &found
		}
		for j := range rows[i].Children {
			if strings.EqualFold(strings.TrimSpace(rows[i].Children[j].OrderNo), orderNo) {
				found := rows[i].Children[j]
				return &found
			}
		}
	}
	return nil
}

func mapRefundErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, orderrefund.ErrOrderNotFound):
		return opscontract.ErrNotFound
	case errors.Is(err, orderrefund.ErrRefundOperationInvalid),
		errors.Is(err, walletcontract.ErrInvalidAmount):
		return opscontract.ErrInvalidInput
	case errors.Is(err, orderrefund.ErrRefundOperationConflict),
		errors.Is(err, orderrefund.ErrOrderStatusInvalid),
		errors.Is(err, orderrefund.ErrOrderRefundExpired),
		errors.Is(err, walletcontract.ErrRefundExceeded),
		errors.Is(err, walletcontract.ErrNotSupportedForGuest),
		errors.Is(err, walletcontract.ErrAccountNotFound):
		return opscontract.ErrConflict
	default:
		return err
	}
}

func (a *orderRefundStoreAdapter) RefundOrder(orderNo string, input opscontract.RefundOrderInput) (*opscontract.RefundOrderResult, error) {
	if a.orders == nil || a.refunds == nil {
		return nil, opscontract.ErrNotConfigured
	}
	orderNo = strings.TrimSpace(orderNo)
	opID := strings.TrimSpace(input.OperationID)
	amount, err := a.refunds.ParseRefundAmount(input.Amount)
	if err != nil {
		return nil, opscontract.ErrInvalidInput
	}

	rows, _, err := a.orders.ListAdmin(ordercontract.ListFilter{OrderNo: orderNo, Page: 1, PageSize: 20})
	if err != nil {
		return nil, err
	}
	target := findExactOrderByNo(rows, orderNo)
	if target == nil {
		return nil, opscontract.ErrNotFound
	}

	remark := strings.TrimSpace(input.Remark)
	if remark == "" {
		remark = fmt.Sprintf("ops_refund channel=%s tx=%s", strings.TrimSpace(input.Channel), strings.TrimSpace(input.ExternalTxRef))
	}

	if input.Mode == "wallet" {
		if opID == "" {
			return nil, opscontract.ErrInvalidInput
		}
		updatedOrder, _, record, wErr := a.refunds.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
			OperationID: opID,
			OrderID:     target.ID,
			Amount:      amount,
			Remark:      remark,
		})
		if wErr != nil {
			return nil, mapRefundErr(wErr)
		}
		res := &opscontract.RefundOrderResult{
			Source:           "storefront",
			CollectedAt:      time.Now().UTC(),
			OrderID:          updatedOrder.ID,
			OrderNo:          updatedOrder.OrderNo,
			Status:           updatedOrder.Status,
			TotalAmount:      updatedOrder.TotalAmount.String(),
			RefundedAmount:   updatedOrder.RefundedAmount.String(),
			Currency:         updatedOrder.Currency,
			RefundRecordID:   record.ID,
			RefundType:       record.Type,
			SettlementStatus: "settled",
			OperationID:      opID,
		}
		if a.wallets != nil && a.wallets.HasUnifiedBalance() {
			unifiedOpID := fmt.Sprintf("order:%d:refund:%d", target.ID, record.ID)
			op, opErr := a.wallets.GetUnifiedOpByOpID(unifiedOpID)
			switch {
			case opErr != nil:
				res.SettlementStatus = "balance_sync_failed"
				res.BalanceSyncStatus = "sync_error"
				res.BalanceSyncOpID = unifiedOpID
				res.BalanceSyncError = opErr.Error()
			case op != nil && op.Status == walletdomain.UnifiedOpStatusCredited:
				updatedAt := op.UpdatedAt
				res.SettlementStatus = "settled"
				res.BalanceSyncStatus = "credited"
				res.BalanceSyncOpID = op.OpID
				res.BalanceSyncUpdatedAt = &updatedAt
			case op != nil && op.Status == walletdomain.UnifiedOpStatusCreditPending:
				updatedAt := op.UpdatedAt
				res.BalanceSyncOpID = op.OpID
				res.BalanceSyncError = op.LastError
				res.BalanceSyncUpdatedAt = &updatedAt
				if strings.TrimSpace(op.LastError) != "" {
					res.SettlementStatus = "balance_sync_failed"
					res.BalanceSyncStatus = "sync_error"
				} else {
					res.SettlementStatus = "balance_syncing"
					res.BalanceSyncStatus = "syncing"
				}
			case op != nil:
				updatedAt := op.UpdatedAt
				res.SettlementStatus = "balance_syncing"
				res.BalanceSyncStatus = op.Status
				res.BalanceSyncOpID = op.OpID
				res.BalanceSyncError = op.LastError
				res.BalanceSyncUpdatedAt = &updatedAt
			default:
				res.SettlementStatus = "settled"
				res.BalanceSyncStatus = "credited"
				res.BalanceSyncOpID = unifiedOpID
			}
		}
		return res, nil
	}

	updatedOrder, record, mErr := a.refunds.AdminManualRefund(orderrefund.AdminManualRefundInput{
		OperationID:        opID,
		OrderID:            target.ID,
		Amount:             amount,
		Remark:             remark,
		PaymentFeeRefunded: input.PaymentFeeRefunded,
	})
	if mErr != nil {
		return nil, mapRefundErr(mErr)
	}
	return &opscontract.RefundOrderResult{
		Source:           "storefront",
		CollectedAt:      time.Now().UTC(),
		OrderID:          updatedOrder.ID,
		OrderNo:          updatedOrder.OrderNo,
		Status:           updatedOrder.Status,
		TotalAmount:      updatedOrder.TotalAmount.String(),
		RefundedAmount:   updatedOrder.RefundedAmount.String(),
		Currency:         updatedOrder.Currency,
		RefundRecordID:   record.ID,
		RefundType:       record.Type,
		SettlementStatus: "settled",
		OperationID:      opID,
	}, nil
}

type userSessionRevokerAdapter struct {
	users usercontract.Store
}

func (a *userSessionRevokerAdapter) RevokeUserSessions(userID uint) (bool, error) {
	if a == nil || a.users == nil || userID == 0 {
		return false, nil
	}
	user, err := a.users.GetByID(userID)
	if err != nil {
		return false, err
	}
	if user == nil {
		return false, nil
	}
	now := time.Now()
	user.TokenVersion++
	user.TokenInvalidBefore = &now
	user.UpdatedAt = now
	if err := a.users.Update(user); err != nil {
		return false, err
	}
	_ = cache.SetUserAuthState(context.Background(), cache.BuildUserAuthState(user))
	return true, nil
}

type universalGiftCardClaimAdapter struct {
	wallets walletcontract.Repository
}

func (a *universalGiftCardClaimAdapter) LookupUniversalGiftCardClaim(claimID string) (*opscontract.UniversalGiftCardClaimStatus, error) {
	if a == nil || a.wallets == nil {
		return nil, opscontract.ErrNotConfigured
	}
	claimID = strings.TrimSpace(claimID)
	if claimID == "" {
		return nil, opscontract.ErrInvalidInput
	}
	now := time.Now().UTC()
	txn, err := a.wallets.GetTransactionByReference("universal_gift_card:" + claimID)
	if err != nil {
		return nil, err
	}
	if txn == nil {
		return &opscontract.UniversalGiftCardClaimStatus{
			Source:      "storefront",
			CollectedAt: now,
			ClaimID:     claimID,
			Found:       false,
		}, nil
	}
	createdAt := txn.CreatedAt.UTC()
	return &opscontract.UniversalGiftCardClaimStatus{
		Source:        "storefront",
		CollectedAt:   now,
		ClaimID:       claimID,
		Found:         true,
		UserID:        txn.UserID,
		TransactionID: txn.ID,
		Amount:        txn.Amount.Decimal.StringFixed(2),
		Currency:      strings.TrimSpace(txn.Currency),
		TxnRef:        fmt.Sprintf("storefront:wallet_txn:%d", txn.ID),
		CreditDisplay: fmt.Sprintf("%s %s", txn.Amount.Decimal.StringFixed(2), strings.TrimSpace(txn.Currency)),
		CreatedAt:     &createdAt,
	}, nil
}

type unifiedOpReaderAdapter struct {
	wallets *walletapp.Service
}

func (a *unifiedOpReaderAdapter) ListPendingUnifiedOpsForOps(limit int) ([]opscontract.PendingUnifiedOp, error) {
	if a == nil || a.wallets == nil || !a.wallets.HasUnifiedBalance() {
		return nil, nil
	}
	rows, err := a.wallets.ListUnresolvedUnifiedOps(limit)
	if err != nil {
		return nil, err
	}
	out := make([]opscontract.PendingUnifiedOp, 0, len(rows))
	for _, row := range rows {
		out = append(out, opscontract.PendingUnifiedOp{
			OpID:      row.OpID,
			UserID:    row.UserID,
			Kind:      row.Direction,
			Status:    row.Status,
			Amount:    row.Amount.String(),
			Currency:  row.Currency,
			Attempts:  row.Attempts,
			LastError: strings.TrimSpace(row.LastError),
			UpdatedAt: row.UpdatedAt.UTC(),
		})
	}
	return out, nil
}

const opsSystemAdminID uint = 1

type growthStoreAdapter struct {
	cfg              *config.Config
	settings         *settingsapp.Service
	affiliate        *affiliateapp.Service
	wallets          walletcontract.Repository
	resellerMgmt     *resellerapp.ManagementService
	resellerWithdraw *resellerapp.AccountingWithdrawService
	resellerStore    *resellergormstore.Store
}

func decimalToMinor(d decimal.Decimal) int64 {
	return d.Mul(decimal.NewFromInt(100)).Round(0).IntPart()
}

func (a *growthStoreAdapter) siteCurrency() string {
	curr := constants.SiteCurrencyDefault
	if a.settings != nil {
		if c, err := a.settings.GetSiteCurrency(constants.SiteCurrencyDefault); err == nil && strings.TrimSpace(c) != "" {
			curr = strings.ToUpper(strings.TrimSpace(c))
		}
	}
	return curr
}

func (a *growthStoreAdapter) GrowthSummary() (*opscontract.GrowthSummaryResult, error) {
	siteCurrency := a.siteCurrency()
	res := &opscontract.GrowthSummaryResult{
		Source:       "storefront",
		CollectedAt:  time.Now().UTC(),
		SiteCurrency: siteCurrency,
	}
	res.Affiliate.Stats = opscontract.AffiliateStatsSummary{
		PendingCommissionByCurrency:   map[string]int64{},
		AvailableCommissionByCurrency: map[string]int64{},
		WithdrawnCommissionByCurrency: map[string]int64{},
		EffectiveCostByCurrency:       map[string]int64{},
	}
	res.RechargeBonus.Settings = settingscontract.DefaultWalletRechargeBonusConfig()
	res.RechargeBonus.Stats = opscontract.RechargeBonusStatsSummary{
		TotalBonusByCurrency: map[string]int64{},
		CostByCurrency:       map[string]int64{},
	}
	res.Reseller.Stats = opscontract.ResellerStatsSummary{
		ProfitCostByCurrency: map[string]int64{},
	}

	if a.settings != nil {
		if aff, err := a.settings.GetAffiliateSetting(); err == nil {
			res.Affiliate.Settings = opscontract.AffiliateSettingDTO{
				Enabled:           aff.Enabled,
				CommissionRate:    aff.CommissionRate,
				ConfirmDays:       aff.ConfirmDays,
				MinWithdrawAmount: aff.MinWithdrawAmount,
				WithdrawChannels:  aff.WithdrawChannels,
			}
		}
		res.RechargeBonus.Settings = a.settings.GetWalletRechargeBonusConfig()
	}

	if a.affiliate != nil {
		var pendingSum, availSum, withdrawnSum decimal.Decimal
		for page := 1; ; page++ {
			items, total, err := a.affiliate.ListAdminUsers(affiliateapp.AdminProfileListFilter{Page: page, PageSize: 200})
			if err != nil {
				break
			}
			res.Affiliate.Stats.ProfileCount = total
			for _, item := range items {
				pendingSum = pendingSum.Add(item.Stats.PendingCommission.Decimal)
				availSum = availSum.Add(item.Stats.AvailableCommission.Decimal)
				withdrawnSum = withdrawnSum.Add(item.Stats.WithdrawnCommission.Decimal)
			}
			if len(items) < 200 || int64(page*200) >= total {
				break
			}
		}
		res.Affiliate.Stats.PendingCommissionByCurrency[siteCurrency] = decimalToMinor(pendingSum)
		res.Affiliate.Stats.AvailableCommissionByCurrency[siteCurrency] = decimalToMinor(availSum)
		res.Affiliate.Stats.WithdrawnCommissionByCurrency[siteCurrency] = decimalToMinor(withdrawnSum)
		res.Affiliate.Stats.EffectiveCostByCurrency[siteCurrency] = decimalToMinor(availSum.Add(withdrawnSum))

		if _, pendingW, err := a.affiliate.ListAdminWithdraws(affiliateapp.AdminWithdrawListFilter{
			Page:     1,
			PageSize: 1,
			Status:   constants.AffiliateWithdrawStatusPendingReview,
		}); err == nil {
			res.Affiliate.Stats.PendingWithdrawCount = pendingW
		}
	}

	if a.wallets != nil {
		costRate := decimal.NewFromFloat(res.RechargeBonus.Settings.CostRatePercent).Div(decimal.NewFromInt(100))
		bonusSums := map[string]decimal.Decimal{}
		for page := 1; ; page++ {
			txns, total, err := a.wallets.ListTransactions(walletcontract.TransactionListFilter{
				Page:     page,
				PageSize: 200,
				Type:     constants.WalletTxnTypeRechargeBonus,
			})
			if err != nil {
				break
			}
			res.RechargeBonus.Stats.BonusCount = total
			for _, txn := range txns {
				curr := strings.ToUpper(strings.TrimSpace(txn.Currency))
				if curr == "" {
					curr = siteCurrency
				}
				bonusSums[curr] = bonusSums[curr].Add(txn.Amount.Decimal)
			}
			if len(txns) < 200 || int64(page*200) >= total {
				break
			}
		}
		for curr, sum := range bonusSums {
			res.RechargeBonus.Stats.TotalBonusByCurrency[curr] = decimalToMinor(sum)
			res.RechargeBonus.Stats.CostByCurrency[curr] = decimalToMinor(sum.Mul(costRate))
		}
	}

	if a.cfg != nil {
		res.Reseller.Config = opscontract.ResellerConfigSummary{
			Enabled:               a.cfg.Reseller.Enabled,
			SelfApplyEnabled:      a.cfg.Reseller.SelfApplyEnabled,
			SubdomainBase:         strings.TrimSpace(a.cfg.Reseller.SubdomainBase),
			SettlementConfirmDays: a.cfg.Reseller.SettlementConfirmDays,
		}
	}

	if a.resellerStore != nil {
		if _, total, err := a.resellerStore.ListProfiles(resellercontract.ProfileListFilter{Page: 1, PageSize: 1}); err == nil {
			res.Reseller.Stats.TotalProfiles = total
		}
		if _, pending, err := a.resellerStore.ListProfiles(resellercontract.ProfileListFilter{Page: 1, PageSize: 1, Status: resellerdomain.ProfileStatusPendingReview}); err == nil {
			res.Reseller.Stats.PendingReviewCount = pending
		}
		if _, active, err := a.resellerStore.ListProfiles(resellercontract.ProfileListFilter{Page: 1, PageSize: 1, Status: resellerdomain.ProfileStatusActive}); err == nil {
			res.Reseller.Stats.ActiveCount = active
		}
		if _, pendingW, err := a.resellerStore.ListAdminResellerWithdrawRequests(resellercontract.AdminWithdrawListFilter{
			Page:     1,
			PageSize: 1,
			Status:   resellerdomain.WithdrawStatusPending,
		}); err == nil {
			res.Reseller.Stats.PendingWithdrawCount = pendingW
		}
		ledgerSums := map[string]decimal.Decimal{}
		for page := 1; ; page++ {
			entries, total, err := a.resellerStore.ListAdminResellerLedgerEntries(resellercontract.AdminLedgerListFilter{
				Page:     page,
				PageSize: 200,
			})
			if err != nil {
				break
			}
			for _, entry := range entries {
				if entry.Status == resellerdomain.LedgerStatusCanceled {
					continue
				}
				if entry.Type != resellerdomain.LedgerTypeOrderProfit &&
					entry.Type != resellerdomain.LedgerTypeRefundDeduct &&
					entry.Type != resellerdomain.LedgerTypeManualAdjust {
					continue
				}
				curr := strings.ToUpper(strings.TrimSpace(entry.Currency))
				if curr == "" {
					curr = siteCurrency
				}
				ledgerSums[curr] = ledgerSums[curr].Add(entry.Amount.Decimal)
			}
			if len(entries) < 200 || int64(page*200) >= total {
				break
			}
		}
		for curr, sum := range ledgerSums {
			if sum.IsPositive() {
				res.Reseller.Stats.ProfitCostByCurrency[curr] = decimalToMinor(sum)
			} else {
				res.Reseller.Stats.ProfitCostByCurrency[curr] = 0
			}
		}
	}

	return res, nil
}

func (a *growthStoreAdapter) UpdateAffiliateSettings(input opscontract.AffiliateSettingDTO) (*opscontract.AffiliateSettingDTO, error) {
	if a.settings == nil {
		return nil, opscontract.ErrNotConfigured
	}
	updated, err := a.settings.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{
		Enabled:           input.Enabled,
		CommissionRate:    input.CommissionRate,
		ConfirmDays:       input.ConfirmDays,
		MinWithdrawAmount: input.MinWithdrawAmount,
		WithdrawChannels:  input.WithdrawChannels,
	})
	if err != nil {
		return nil, mapGrowthError(err)
	}
	_ = cache.DelAllPublicConfig(context.Background())
	return &opscontract.AffiliateSettingDTO{
		Enabled:           updated.Enabled,
		CommissionRate:    updated.CommissionRate,
		ConfirmDays:       updated.ConfirmDays,
		MinWithdrawAmount: updated.MinWithdrawAmount,
		WithdrawChannels:  updated.WithdrawChannels,
	}, nil
}

func (a *growthStoreAdapter) ListAffiliateWithdraws(page, pageSize int, status string) (*opscontract.AffiliateWithdrawsResult, error) {
	if a.affiliate == nil {
		return nil, opscontract.ErrNotConfigured
	}
	siteCurrency := a.siteCurrency()
	rows, total, err := a.affiliate.ListAdminWithdraws(affiliateapp.AdminWithdrawListFilter{
		Page:     page,
		PageSize: pageSize,
		Status:   status,
	})
	if err != nil {
		return nil, mapGrowthError(err)
	}
	items := make([]opscontract.AffiliateWithdrawItem, 0, len(rows))
	for _, row := range rows {
		item := opscontract.AffiliateWithdrawItem{
			ID:                 row.ID,
			AffiliateProfileID: row.AffiliateProfileID,
			AffiliateCode:      row.AffiliateProfile.AffiliateCode,
			Amount:             row.Amount.String(),
			Currency:           siteCurrency,
			Channel:            row.Channel,
			Account:            row.Account,
			Status:             row.Status,
			RejectReason:       row.RejectReason,
			ProcessedAt:        row.ProcessedAt,
			CreatedAt:          row.CreatedAt,
		}
		if row.AffiliateProfile.UserID > 0 {
			item.UserID = row.AffiliateProfile.UserID
		}
		if row.AffiliateProfile.User.ID > 0 {
			item.UserEmail = row.AffiliateProfile.User.Email
		}
		items = append(items, item)
	}
	return &opscontract.AffiliateWithdrawsResult{
		Source:      "storefront",
		CollectedAt: time.Now().UTC(),
		Items:       items,
		Total:       total,
		Page:        page,
		PageSize:    pageSize,
	}, nil
}

func (a *growthStoreAdapter) ReviewAffiliateWithdraw(id uint, action, rejectReason string) (*opscontract.AffiliateWithdrawItem, error) {
	if a.affiliate == nil {
		return nil, opscontract.ErrNotConfigured
	}
	row, err := a.affiliate.ReviewWithdraw(opsSystemAdminID, id, action, rejectReason)
	if err != nil {
		return nil, mapGrowthError(err)
	}
	item := &opscontract.AffiliateWithdrawItem{
		ID:                 row.ID,
		AffiliateProfileID: row.AffiliateProfileID,
		AffiliateCode:      row.AffiliateProfile.AffiliateCode,
		Amount:             row.Amount.String(),
		Currency:           a.siteCurrency(),
		Channel:            row.Channel,
		Account:            row.Account,
		Status:             row.Status,
		RejectReason:       row.RejectReason,
		ProcessedAt:        row.ProcessedAt,
		CreatedAt:          row.CreatedAt,
	}
	return item, nil
}

func (a *growthStoreAdapter) UpdateRechargeBonus(input settingscontract.WalletRechargeBonusConfig) (*settingscontract.WalletRechargeBonusConfig, error) {
	if a.settings == nil {
		return nil, opscontract.ErrNotConfigured
	}
	updated, err := a.settings.UpdateWalletRechargeBonusConfig(input)
	if err != nil {
		return nil, mapGrowthError(err)
	}
	_ = cache.DelAllPublicConfig(context.Background())
	return &updated, nil
}

func (a *growthStoreAdapter) ListResellerProfiles(page, pageSize int, status, keyword string) (*opscontract.ResellerProfilesResult, error) {
	if a.resellerStore == nil {
		return nil, opscontract.ErrNotConfigured
	}
	rows, total, err := a.resellerStore.ListProfiles(resellercontract.ProfileListFilter{
		Page:     page,
		PageSize: pageSize,
		Status:   status,
		Keyword:  keyword,
	})
	if err != nil {
		return nil, mapGrowthError(err)
	}
	items := make([]opscontract.ResellerProfileItem, 0, len(rows))
	for i := range rows {
		domains, _ := a.resellerStore.ListDomainsByResellerID(rows[i].ID)
		items = append(items, mapResellerProfileItem(&rows[i], domains))
	}
	return &opscontract.ResellerProfilesResult{
		Source:      "storefront",
		CollectedAt: time.Now().UTC(),
		Items:       items,
		Total:       total,
		Page:        page,
		PageSize:    pageSize,
	}, nil
}

func (a *growthStoreAdapter) ApproveResellerProfile(id uint, input opscontract.ApproveResellerInput) (*opscontract.ResellerProfileItem, error) {
	if a.resellerMgmt == nil {
		return nil, opscontract.ErrNotConfigured
	}
	res, err := a.resellerMgmt.ApproveProfile(context.Background(), opsSystemAdminID, id, resellerapp.ResellerApproveInput{
		DefaultMarkupPercent: decimal.NewFromFloat(input.DefaultMarkupPercent).Round(2),
		MaxMarkupPercent:     decimal.NewFromFloat(input.MaxMarkupPercent).Round(2),
	})
	if err != nil {
		return nil, mapGrowthError(err)
	}
	item := mapResellerProfileItem(res.Profile, nil)
	return &item, nil
}

func (a *growthStoreAdapter) RejectResellerProfile(id uint, input opscontract.RejectResellerInput) (*opscontract.ResellerProfileItem, error) {
	if a.resellerMgmt == nil {
		return nil, opscontract.ErrNotConfigured
	}
	profile, err := a.resellerMgmt.RejectProfile(opsSystemAdminID, id, input.Reason)
	if err != nil {
		return nil, mapGrowthError(err)
	}
	item := mapResellerProfileItem(profile, nil)
	return &item, nil
}

func (a *growthStoreAdapter) UpdateResellerProfileStatus(id uint, input opscontract.UpdateResellerStatusInput) (*opscontract.ResellerProfileItem, error) {
	if a.resellerMgmt == nil {
		return nil, opscontract.ErrNotConfigured
	}
	var (
		profile *resellerdomain.Profile
		err     error
	)
	if input.Status == resellerdomain.ProfileStatusDisabled {
		profile, err = a.resellerMgmt.DisableProfile(opsSystemAdminID, id, input.Reason)
	} else {
		profile, err = a.resellerMgmt.RestoreProfile(opsSystemAdminID, id)
	}
	if err != nil {
		return nil, mapGrowthError(err)
	}
	item := mapResellerProfileItem(profile, nil)
	return &item, nil
}

func (a *growthStoreAdapter) ListResellerWithdraws(page, pageSize int, status string) (*opscontract.ResellerWithdrawsResult, error) {
	if a.resellerStore == nil {
		return nil, opscontract.ErrNotConfigured
	}
	rows, total, err := a.resellerStore.ListAdminResellerWithdrawRequests(resellercontract.AdminWithdrawListFilter{
		Page:     page,
		PageSize: pageSize,
		Status:   status,
	})
	if err != nil {
		return nil, mapGrowthError(err)
	}
	items := make([]opscontract.ResellerWithdrawItem, 0, len(rows))
	for _, row := range rows {
		item := opscontract.ResellerWithdrawItem{
			ID:           row.ID,
			ResellerID:   row.ResellerID,
			Amount:       row.Amount.String(),
			Currency:     row.Currency,
			Channel:      row.Channel,
			Account:      row.Account,
			Status:       row.Status,
			RejectReason: row.RejectReason,
			ProcessedAt:  row.ProcessedAt,
			CreatedAt:    row.CreatedAt,
		}
		if row.Profile != nil {
			item.UserID = row.Profile.UserID
			if row.Profile.User != nil {
				item.UserEmail = row.Profile.User.Email
			}
		}
		items = append(items, item)
	}
	return &opscontract.ResellerWithdrawsResult{
		Source:      "storefront",
		CollectedAt: time.Now().UTC(),
		Items:       items,
		Total:       total,
		Page:        page,
		PageSize:    pageSize,
	}, nil
}

func (a *growthStoreAdapter) ReviewResellerWithdraw(id uint, action, rejectReason string) (*opscontract.ResellerWithdrawItem, error) {
	if a.resellerWithdraw == nil {
		return nil, opscontract.ErrNotConfigured
	}
	row, err := a.resellerWithdraw.ReviewWithdraw(opsSystemAdminID, id, action, rejectReason)
	if err != nil {
		return nil, mapGrowthError(err)
	}
	item := &opscontract.ResellerWithdrawItem{
		ID:           row.ID,
		ResellerID:   row.ResellerID,
		Amount:       row.Amount.String(),
		Currency:     row.Currency,
		Channel:      row.Channel,
		Account:      row.Account,
		Status:       row.Status,
		RejectReason: row.RejectReason,
		ProcessedAt:  row.ProcessedAt,
		CreatedAt:    row.CreatedAt,
	}
	return item, nil
}

func mapResellerProfileItem(profile *resellerdomain.Profile, domains []resellerdomain.Domain) opscontract.ResellerProfileItem {
	if profile == nil {
		return opscontract.ResellerProfileItem{}
	}
	item := opscontract.ResellerProfileItem{
		ID:                   profile.ID,
		UserID:               profile.UserID,
		Status:               profile.Status,
		SettlementStatus:     profile.SettlementStatus,
		ApplyReason:          profile.ApplyReason,
		RejectReason:         profile.RejectReason,
		DefaultMarkupPercent: profile.DefaultMarkupPercent.String(),
		MaxMarkupPercent:     profile.MaxMarkupPercent.String(),
		ReviewedAt:           profile.ReviewedAt,
		CreatedAt:            profile.CreatedAt,
	}
	if profile.User != nil {
		item.UserEmail = profile.User.Email
		item.UserDisplayName = profile.User.DisplayName
	}
	for _, d := range domains {
		if d.IsPrimary || item.PrimaryDomain == "" {
			item.PrimaryDomain = d.Domain
		}
	}
	return item
}

func mapGrowthError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, affiliateapp.ErrNotFound):
		return opscontract.ErrNotFound
	case errors.Is(err, affiliateapp.ErrWithdrawStatusInvalid),
		errors.Is(err, resellercontract.ErrProfileStatusInvalid),
		errors.Is(err, resellercontract.ErrWithdrawStatusInvalid),
		errors.Is(err, resellercontract.ErrMarkupExceeded):
		return opscontract.ErrInvalidInput
	default:
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "not found") {
			return opscontract.ErrNotFound
		}
		if strings.Contains(msg, "invalid") {
			return opscontract.ErrInvalidInput
		}
		return err
	}
}

type redemptionStoreAdapter struct {
	svc *redemptionapp.Service
}

func (a *redemptionStoreAdapter) ListRedemptions(filter redemptioncontract.VoucherListFilter) (*redemptioncontract.VoucherListResult, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	res, err := a.svc.ListVouchers(filter)
	return res, mapRedemptionOpsError(err)
}

func (a *redemptionStoreAdapter) ListRedemptionBatches(filter redemptioncontract.BatchListFilter) (*redemptioncontract.BatchListResult, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	res, err := a.svc.ListBatches(filter)
	return res, mapRedemptionOpsError(err)
}

func (a *redemptionStoreAdapter) GenerateRedemptions(input redemptioncontract.GenerateInput) (*redemptioncontract.GenerateResult, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	res, err := a.svc.Generate(input)
	return res, mapRedemptionOpsError(err)
}

func (a *redemptionStoreAdapter) VoidRedemption(id uint, reason string) (*redemptioncontract.VoucherSummary, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	res, err := a.svc.VoidVoucher(id, reason)
	return res, mapRedemptionOpsError(err)
}

func (a *redemptionStoreAdapter) VoidRedemptionBatch(batchNo, reason string) (*redemptioncontract.VoidBatchResult, error) {
	if a.svc == nil {
		return nil, opscontract.ErrNotConfigured
	}
	res, err := a.svc.VoidBatch(batchNo, reason)
	return res, mapRedemptionOpsError(err)
}

func mapRedemptionOpsError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, redemptioncontract.ErrNotConfigured):
		return opscontract.ErrNotConfigured
	case errors.Is(err, redemptioncontract.ErrInvalidInput):
		return opscontract.ErrInvalidInput
	case errors.Is(err, redemptioncontract.ErrNotFound):
		return opscontract.ErrNotFound
	case errors.Is(err, redemptioncontract.ErrNotVoidable):
		return &opscontract.ConflictError{
			Code:    "voucher_not_voidable",
			Message: "Only unused redemption vouchers can be voided.",
		}
	default:
		return err
	}
}

type displaySettingsStoreAdapter struct {
	settings               *settingsapp.Service
	invalidatePublicConfig func(context.Context) error
}

func extractDisplayLocalizedMap(raw interface{}) map[string]string {
	out := make(map[string]string, len(constants.SupportedLocales))
	for _, lang := range constants.SupportedLocales {
		out[lang] = ""
	}
	switch value := raw.(type) {
	case map[string]interface{}:
		for _, lang := range constants.SupportedLocales {
			if text, ok := value[lang].(string); ok {
				out[lang] = text
			}
		}
	case map[string]string:
		for _, lang := range constants.SupportedLocales {
			out[lang] = value[lang]
		}
	}
	return out
}

func displaySettingsDataFromMap(raw interface{}) opscontract.DisplaySettingsData {
	data := opscontract.DisplaySettingsData{
		HomePaymentBadgesMode: settingsapp.HomePaymentBadgesModeFiatCardsOnly,
		FooterCopyright:       extractDisplayLocalizedMap(nil),
		FooterLegalEntity:     extractDisplayLocalizedMap(nil),
	}
	display, ok := raw.(map[string]interface{})
	if !ok {
		return data
	}
	if mode, ok := display["home_payment_badges_mode"].(string); ok && strings.TrimSpace(mode) != "" {
		data.HomePaymentBadgesMode = strings.TrimSpace(mode)
	}
	data.FooterCopyright = extractDisplayLocalizedMap(display["footer_copyright"])
	data.FooterLegalEntity = extractDisplayLocalizedMap(display["footer_legal_entity"])
	return data
}

func localizedStringMapToAny(in map[string]string) map[string]interface{} {
	out := make(map[string]interface{}, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (d *displaySettingsStoreAdapter) GetDisplaySettings() (opscontract.DisplaySettingsData, error) {
	if d.settings == nil {
		return opscontract.DisplaySettingsData{}, opscontract.ErrNotConfigured
	}
	cfg, err := d.settings.GetConfig(nil)
	if err != nil {
		return opscontract.DisplaySettingsData{}, err
	}
	return displaySettingsDataFromMap(cfg["needtoken_display"]), nil
}

func (d *displaySettingsStoreAdapter) UpdateDisplaySettings(input opscontract.UpdateDisplaySettingsInput) (opscontract.DisplaySettingsData, error) {
	if d.settings == nil {
		return opscontract.DisplaySettingsData{}, opscontract.ErrNotConfigured
	}
	if input.HomePaymentBadgesMode == nil && input.FooterCopyright == nil && input.FooterLegalEntity == nil {
		return opscontract.DisplaySettingsData{}, opscontract.ErrInvalidInput
	}
	existing, err := d.settings.GetByKey(constants.SettingKeySiteConfig)
	if err != nil {
		return opscontract.DisplaySettingsData{}, err
	}
	merged := make(map[string]interface{}, len(existing)+1)
	for k, v := range existing {
		merged[k] = v
	}
	display := map[string]interface{}{}
	if raw, ok := merged["needtoken_display"].(map[string]interface{}); ok {
		for k, v := range raw {
			display[k] = v
		}
	}
	if input.HomePaymentBadgesMode != nil {
		display["home_payment_badges_mode"] = strings.ToLower(strings.TrimSpace(*input.HomePaymentBadgesMode))
	}
	if input.FooterCopyright != nil {
		display["footer_copyright"] = localizedStringMapToAny(input.FooterCopyright)
	}
	if input.FooterLegalEntity != nil {
		display["footer_legal_entity"] = localizedStringMapToAny(input.FooterLegalEntity)
	}
	merged["needtoken_display"] = display
	stored, err := d.settings.Update(constants.SettingKeySiteConfig, merged)
	if err != nil {
		var fieldErr *settingsapp.SettingFieldError
		if errors.As(err, &fieldErr) {
			return opscontract.DisplaySettingsData{}, opscontract.ErrInvalidInput
		}
		return opscontract.DisplaySettingsData{}, err
	}
	if d.invalidatePublicConfig != nil {
		_ = d.invalidatePublicConfig(context.Background())
	} else {
		_ = cache.DelAllPublicConfig(context.Background())
	}
	return displaySettingsDataFromMap(stored["needtoken_display"]), nil
}

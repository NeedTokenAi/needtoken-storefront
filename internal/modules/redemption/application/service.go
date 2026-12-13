package application

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dujiao-next/internal/constants"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	"github.com/dujiao-next/internal/shared/fulfillmentterms"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/jsonslice"
)

// Options 构造核销卡密服务所需的全部端口依赖。
type Options struct {
	Repo         redemptioncontract.Repository
	UoW          redemptioncontract.RedeemTransactionRunner
	Catalog      redemptioncontract.CatalogReader
	Prechecker   redemptioncontract.CheckoutPrechecker
	Reservations redemptioncontract.ReservationEnsurer
	Dispatcher   redemptioncontract.PostRedeemDispatcher
	Now          func() time.Time
}

// Service 实现核销卡密的 C 端预检/核销/查卡与 OPS 制卡/台账/作废用例。
type Service struct {
	repo         redemptioncontract.Repository
	uow          redemptioncontract.RedeemTransactionRunner
	catalog      redemptioncontract.CatalogReader
	prechecker   redemptioncontract.CheckoutPrechecker
	reservations redemptioncontract.ReservationEnsurer
	dispatcher   redemptioncontract.PostRedeemDispatcher
	now          func() time.Time
}

// NewService 创建核销卡密服务。
func NewService(opts Options) *Service {
	clock := opts.Now
	if clock == nil {
		clock = time.Now
	}
	return &Service{
		repo:         opts.Repo,
		uow:          opts.UoW,
		catalog:      opts.Catalog,
		prechecker:   opts.Prechecker,
		reservations: opts.Reservations,
		dispatcher:   opts.Dispatcher,
		now:          clock,
	}
}

type itemClassification struct {
	orderKind             string
	deliverySummary       string
	requiresLogin         bool
	requiresAuthorization bool
	authorizationPlatform string
	isAPIPlan             bool
}

func classifyCatalogItem(item *redemptioncontract.CatalogItem) itemClassification {
	if item == nil {
		return itemClassification{
			orderKind:       redemptioncontract.OrderKindManual,
			deliverySummary: "manual_fulfillment",
		}
	}
	isPlan := item.MemberOnlyByCategory ||
		strings.EqualFold(strings.TrimSpace(item.CategorySlug), "plans") ||
		isPlanContract(item.EntitlementContractJSON)
	requiresLogin := isPlan || strings.EqualFold(strings.TrimSpace(item.ProductPurchaseType), constants.ProductPurchaseMember)

	if isPlan {
		return itemClassification{
			orderKind:       redemptioncontract.OrderKindAPIPlan,
			deliverySummary: "api_plan_grant",
			requiresLogin:   true,
			isAPIPlan:       true,
		}
	}

	switch fulfillmentterms.SingleUnitKind(item.EntitlementContractJSON) {
	case "recharge":
		requiresAuth, platform := resolveRechargeAuthorization(item.EntitlementContractJSON)
		summary := "recharge_progress"
		if requiresAuth {
			summary = "recharge_authorization"
		}
		return itemClassification{
			orderKind:             redemptioncontract.OrderKindRecharge,
			deliverySummary:       summary,
			requiresLogin:         requiresLogin,
			requiresAuthorization: requiresAuth,
			authorizationPlatform: platform,
		}
	case "asset":
		return itemClassification{
			orderKind:       redemptioncontract.OrderKindAsset,
			deliverySummary: "asset_vault_claim",
			requiresLogin:   requiresLogin,
		}
	}

	if normalizeFulfillmentType(item.ProductFulfillmentType) == constants.FulfillmentTypeAuto {
		return itemClassification{
			orderKind:       redemptioncontract.OrderKindCardSecret,
			deliverySummary: "auto_card_secret",
			requiresLogin:   requiresLogin,
		}
	}
	return itemClassification{
		orderKind:       redemptioncontract.OrderKindManual,
		deliverySummary: "manual_fulfillment",
		requiresLogin:   requiresLogin,
	}
}

func isPlanContract(contract jsonmap.ExactJSON) bool {
	if len(contract) == 0 {
		return false
	}
	raw, err := json.Marshal(contract)
	if err != nil {
		return false
	}
	var shape struct {
		Kind         string `json:"kind"`
		OfferingKind string `json:"offering_kind"`
	}
	return json.Unmarshal(raw, &shape) == nil &&
		(strings.EqualFold(strings.TrimSpace(shape.Kind), "plan") ||
			strings.EqualFold(strings.TrimSpace(shape.OfferingKind), "api_plan"))
}

func resolveRechargeAuthorization(contract jsonmap.ExactJSON) (bool, string) {
	if len(contract) == 0 {
		return false, ""
	}
	raw, err := json.Marshal(contract)
	if err != nil {
		return false, ""
	}
	var parsed struct {
		Kind         string                 `json:"kind"`
		Subscription fulfillmentterms.Terms `json:"subscription_contract"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return false, ""
	}
	if parsed.Kind != "recharge" || !parsed.Subscription.SupportsAuthorization() {
		return false, ""
	}
	return true, parsed.Subscription.Platform
}

func normalizeFulfillmentType(raw string) string {
	ft := strings.ToLower(strings.TrimSpace(raw))
	if ft == "" {
		return constants.FulfillmentTypeManual
	}
	return ft
}

func resolveSKUTitle(item *redemptioncontract.CatalogItem) jsonmap.JSON {
	if item == nil {
		return jsonmap.JSON{}
	}
	for _, key := range []string{"title", "label"} {
		if raw, ok := item.SKUDisplayMeta[key]; ok {
			if localized := toNonEmptyLocalizedMap(raw); len(localized) > 0 {
				return localized
			}
		}
	}
	if len(item.SKUSpecValues) > 0 {
		return cloneJSONMap(item.SKUSpecValues)
	}
	code := strings.TrimSpace(item.SKUCode)
	if code == "" {
		return jsonmap.JSON{}
	}
	return jsonmap.JSON{
		constants.LocaleZhCN: code,
		constants.LocaleZhTW: code,
		constants.LocaleEnUS: code,
	}
}

func toNonEmptyLocalizedMap(raw any) jsonmap.JSON {
	var src map[string]interface{}
	switch v := raw.(type) {
	case jsonmap.JSON:
		src = map[string]interface{}(v)
	case map[string]interface{}:
		src = v
	default:
		return nil
	}
	out := make(jsonmap.JSON, len(src))
	hasText := false
	for k, val := range src {
		if str, ok := val.(string); ok {
			trimmed := strings.TrimSpace(str)
			if trimmed != "" {
				hasText = true
			}
			out[k] = trimmed
		}
	}
	if !hasText {
		return nil
	}
	return out
}

func firstImage(images jsonslice.Strings) string {
	for _, raw := range images {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func cloneJSONMap(src jsonmap.JSON) jsonmap.JSON {
	if src == nil {
		return nil
	}
	out := make(jsonmap.JSON, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func buildOrderNextPath(userID uint, orderNo string) string {
	if userID > 0 {
		return "/me/orders/" + orderNo
	}
	return "/guest/orders/" + orderNo
}

func trimToRunes(raw string, maxRunes int) string {
	trimmed := strings.TrimSpace(raw)
	if maxRunes <= 0 || utf8.RuneCountInString(trimmed) <= maxRunes {
		return trimmed
	}
	runes := []rune(trimmed)
	return string(runes[:maxRunes])
}

func trimToBytes(raw string, maxBytes int) string {
	trimmed := strings.TrimSpace(raw)
	if maxBytes <= 0 || len(trimmed) <= maxBytes {
		return trimmed
	}
	for len(trimmed) > maxBytes {
		_, size := utf8.DecodeLastRuneInString(trimmed)
		if size <= 0 {
			break
		}
		trimmed = trimmed[:len(trimmed)-size]
	}
	return trimmed
}

func normalizePagination(page, pageSize, defaultSize, maxSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = defaultSize
	}
	if maxSize > 0 && pageSize > maxSize {
		pageSize = maxSize
	}
	return page, pageSize
}

func buildPagination(page, pageSize int, total int64) redemptioncontract.Pagination {
	totalPage := int64(0)
	if total > 0 && pageSize > 0 {
		totalPage = (total + int64(pageSize) - 1) / int64(pageSize)
	}
	return redemptioncontract.Pagination{
		Page:      page,
		PageSize:  pageSize,
		Total:     total,
		TotalPage: totalPage,
	}
}

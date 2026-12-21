package moincashadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dujiao-next/internal/logger"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	checkoutCapabilitiesPath = "/cash/v1/merchant/checkout/capabilities"
	capabilitiesHTTPTimeout  = 4 * time.Second
)

var _ paymentcontract.GatewayCapabilityDiscoverer = (*moinCashAdapter)(nil)

type moinCashCapabilityMethod struct {
	Method      string   `json:"method"`
	Category    string   `json:"category"`
	DisplayName string   `json:"displayName"`
	Symbol      string   `json:"symbol"`
	Network     string   `json:"network"`
	MinAmount   string   `json:"minAmount"`
	MaxAmount   string   `json:"maxAmount"`
	Currencies  []string `json:"currencies"`
	RequiresKYC bool     `json:"requiresKyc"`
}

type moinCashCapabilitiesPayload struct {
	OK          *bool                      `json:"ok"`
	Environment string                     `json:"environment"`
	Methods     []moinCashCapabilityMethod `json:"methods"`
	Data        json.RawMessage            `json:"data"`
}

// DiscoverCapabilities 向 Moin.Cash 拉取商户当前环境下真实可用的支付方式，
// 强制核对环境隔离，并按渠道配置的 payment_method_filter 求交集裁剪。
//
// 当上游不可达或响应异常（非配置/环境错误）时：
//   - 若 payment_method_filter 配有非空 include，返回内置静态映射生成的降级列表并附带错误；
//   - 否则返回空切片并附带错误，由调用方优先使用陈旧缓存或回退单 Tab。
//
// 若上游返回的环境与渠道配置不匹配，严禁采用或降级，直接记录告警并返回 ErrGatewayEnvMismatch。
func (a *moinCashAdapter) DiscoverCapabilities(ctx context.Context, raw jsonmap.JSON, pricingCurrency string) ([]paymentcontract.GatewayCapabilityMethod, error) {
	cfg, err := parseConfig(raw)
	if err != nil {
		return nil, err
	}

	effectiveCurrency := strings.ToUpper(strings.TrimSpace(cfg.TargetCurrency))
	if effectiveCurrency == "" {
		effectiveCurrency = strings.ToUpper(strings.TrimSpace(pricingCurrency))
	}

	endpoint := cfg.APIURL + checkoutCapabilitiesPath
	if effectiveCurrency != "" {
		endpoint += "?currency=" + url.QueryEscape(effectiveCurrency)
	}

	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(baseCtx, capabilitiesHTTPTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return buildStaticFallbackCapabilities(cfg.PaymentMethodFilter), paymentcontract.ErrGatewayRequestFailed
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Accept", "application/json")

	client := a.client
	if client == nil {
		client = &http.Client{Timeout: capabilitiesHTTPTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return buildStaticFallbackCapabilities(cfg.PaymentMethodFilter), fmt.Errorf("%w: moincash capabilities request failed", paymentcontract.ErrGatewayRequestFailed)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return buildStaticFallbackCapabilities(cfg.PaymentMethodFilter), paymentcontract.ErrGatewayResponseInvalid
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return buildStaticFallbackCapabilities(cfg.PaymentMethodFilter), mapMoinCashHTTPError(resp.StatusCode, body)
	}

	parsed, err := decodeCapabilitiesResponse(body)
	if err != nil {
		return buildStaticFallbackCapabilities(cfg.PaymentMethodFilter), err
	}

	expectedEnv := cfg.EffectiveEnvironment()
	respEnv := strings.ToLower(strings.TrimSpace(parsed.Environment))
	if respEnv == "" || respEnv != expectedEnv {
		logger.Warnw("moincash_capabilities_env_mismatch",
			"expected_env", expectedEnv,
			"response_env", respEnv,
			"api_url", cfg.APIURL,
		)
		return nil, fmt.Errorf("%w: moincash capabilities environment %q does not match channel environment %q", paymentcontract.ErrGatewayEnvMismatch, respEnv, expectedEnv)
	}

	filterRule := parseMethodFilterRule(cfg.PaymentMethodFilter)
	result := make([]paymentcontract.GatewayCapabilityMethod, 0, len(parsed.Methods))
	seen := make(map[string]struct{}, len(parsed.Methods))
	for _, item := range parsed.Methods {
		method := strings.ToLower(strings.TrimSpace(item.Method))
		if method == "" {
			continue
		}
		if _, dup := seen[method]; dup {
			continue
		}
		category := strings.ToLower(strings.TrimSpace(item.Category))
		if category == "" {
			category = inferMethodCategory(method)
		}
		if !filterRule.Allows(method, category) {
			continue
		}
		seen[method] = struct{}{}

		normalized := paymentcontract.GatewayCapabilityMethod{
			Method:      method,
			Category:    category,
			DisplayName: strings.TrimSpace(item.DisplayName),
			Symbol:      strings.ToUpper(strings.TrimSpace(item.Symbol)),
			Network:     strings.ToLower(strings.TrimSpace(item.Network)),
			MinAmount:   strings.TrimSpace(item.MinAmount),
			MaxAmount:   strings.TrimSpace(item.MaxAmount),
			Currencies:  normalizeCurrencySlice(item.Currencies),
			RequiresKYC: item.RequiresKYC,
		}
		result = append(result, normalized)
	}
	return result, nil
}

func decodeCapabilitiesResponse(body []byte) (*moinCashCapabilitiesPayload, error) {
	var top moinCashCapabilitiesPayload
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, paymentcontract.ErrGatewayResponseInvalid
	}
	if top.OK != nil && !*top.OK {
		return nil, mapMoinCashHTTPError(http.StatusBadRequest, body)
	}
	if top.Environment != "" || top.Methods != nil {
		return &top, nil
	}
	trimmedData := bytes.TrimSpace(top.Data)
	if len(trimmedData) > 0 && trimmedData[0] == '{' {
		var nested moinCashCapabilitiesPayload
		if err := json.Unmarshal(trimmedData, &nested); err != nil {
			return nil, paymentcontract.ErrGatewayResponseInvalid
		}
		if nested.Environment == "" {
			nested.Environment = top.Environment
		}
		return &nested, nil
	}
	return &top, nil
}

type methodFilterRule struct {
	include           map[string]struct{}
	includeOrder      []string
	exclude           map[string]struct{}
	includeCategories map[string]struct{}
	excludeCategories map[string]struct{}
}

func parseMethodFilterRule(raw map[string]any) methodFilterRule {
	rule := methodFilterRule{}
	if len(raw) == 0 {
		return rule
	}
	readList := func(keys ...string) ([]string, map[string]struct{}) {
		seen := map[string]struct{}{}
		order := make([]string, 0)
		add := func(val string) {
			norm := strings.ToLower(strings.TrimSpace(val))
			if norm == "" {
				return
			}
			if _, ok := seen[norm]; ok {
				return
			}
			seen[norm] = struct{}{}
			order = append(order, norm)
		}
		for _, target := range keys {
			for k, v := range raw {
				if !strings.EqualFold(strings.TrimSpace(k), target) || v == nil {
					continue
				}
				switch typed := v.(type) {
				case []string:
					for _, item := range typed {
						add(item)
					}
				case []any:
					for _, item := range typed {
						if item == nil {
							continue
						}
						add(fmt.Sprint(item))
					}
				case string:
					for _, part := range strings.Split(typed, ",") {
						add(part)
					}
				}
			}
		}
		if len(order) == 0 {
			return nil, nil
		}
		return order, seen
	}

	rule.includeOrder, rule.include = readList("include")
	_, rule.exclude = readList("exclude")
	_, rule.includeCategories = readList("includeCategories", "include_categories")
	_, rule.excludeCategories = readList("excludeCategories", "exclude_categories")
	return rule
}

func (r methodFilterRule) Allows(method, category string) bool {
	m := strings.ToLower(strings.TrimSpace(method))
	if m == "" {
		return false
	}
	c := strings.ToLower(strings.TrimSpace(category))
	if len(r.include) > 0 {
		if _, ok := r.include[m]; !ok {
			return false
		}
	}
	if len(r.exclude) > 0 {
		if _, blocked := r.exclude[m]; blocked {
			return false
		}
	}
	if len(r.includeCategories) > 0 {
		if _, ok := r.includeCategories[c]; !ok {
			return false
		}
	}
	if len(r.excludeCategories) > 0 {
		if _, blocked := r.excludeCategories[c]; blocked {
			return false
		}
	}
	return true
}

func buildStaticFallbackCapabilities(rawFilter map[string]any) []paymentcontract.GatewayCapabilityMethod {
	rule := parseMethodFilterRule(rawFilter)
	if len(rule.includeOrder) == 0 {
		return []paymentcontract.GatewayCapabilityMethod{}
	}
	out := make([]paymentcontract.GatewayCapabilityMethod, 0, len(rule.includeOrder))
	for _, method := range rule.includeOrder {
		if normalized, valid := paymentcontract.NormalizePaymentMethod(method); !valid || normalized == "" {
			continue
		}
		meta := inferStaticCapabilityMethod(method)
		if !rule.Allows(meta.Method, meta.Category) {
			continue
		}
		out = append(out, meta)
	}
	return out
}

func inferMethodCategory(method string) string {
	return inferStaticCapabilityMethod(method).Category
}

var knownStaticMethods = map[string]paymentcontract.GatewayCapabilityMethod{
	"usdt-trc20":       {Method: "usdt-trc20", Category: "crypto", DisplayName: "USDT (TRC20)", Symbol: "USDT", Network: "tron"},
	"usdt-erc20":       {Method: "usdt-erc20", Category: "crypto", DisplayName: "USDT (ERC20)", Symbol: "USDT", Network: "ethereum"},
	"usdt-bep20":       {Method: "usdt-bep20", Category: "crypto", DisplayName: "USDT (BEP20)", Symbol: "USDT", Network: "bsc"},
	"usdt-polygon":     {Method: "usdt-polygon", Category: "crypto", DisplayName: "USDT (Polygon)", Symbol: "USDT", Network: "polygon"},
	"usdt-arbitrum":    {Method: "usdt-arbitrum", Category: "crypto", DisplayName: "USDT (Arbitrum)", Symbol: "USDT", Network: "arbitrum"},
	"usdt-sol":         {Method: "usdt-sol", Category: "crypto", DisplayName: "USDT (Solana)", Symbol: "USDT", Network: "solana"},
	"usdt-solana":      {Method: "usdt-solana", Category: "crypto", DisplayName: "USDT (Solana)", Symbol: "USDT", Network: "solana"},
	"usdt-base":        {Method: "usdt-base", Category: "crypto", DisplayName: "USDT (Base)", Symbol: "USDT", Network: "base"},
	"usdt-tron-nile":   {Method: "usdt-tron-nile", Category: "crypto", DisplayName: "USDT (TRON Nile)", Symbol: "USDT", Network: "tron-nile"},
	"usdt-bsc-testnet": {Method: "usdt-bsc-testnet", Category: "crypto", DisplayName: "USDT (BSC Testnet)", Symbol: "USDT", Network: "bsc-testnet"},
	"usdc-trc20":       {Method: "usdc-trc20", Category: "crypto", DisplayName: "USDC (TRC20)", Symbol: "USDC", Network: "tron"},
	"usdc-erc20":       {Method: "usdc-erc20", Category: "crypto", DisplayName: "USDC (ERC20)", Symbol: "USDC", Network: "ethereum"},
	"usdc-bep20":       {Method: "usdc-bep20", Category: "crypto", DisplayName: "USDC (BEP20)", Symbol: "USDC", Network: "bsc"},
	"usdc-polygon":     {Method: "usdc-polygon", Category: "crypto", DisplayName: "USDC (Polygon)", Symbol: "USDC", Network: "polygon"},
	"usdc-arbitrum":    {Method: "usdc-arbitrum", Category: "crypto", DisplayName: "USDC (Arbitrum)", Symbol: "USDC", Network: "arbitrum"},
	"usdc-base":        {Method: "usdc-base", Category: "crypto", DisplayName: "USDC (Base)", Symbol: "USDC", Network: "base"},
	"usdc-sol":         {Method: "usdc-sol", Category: "crypto", DisplayName: "USDC (Solana)", Symbol: "USDC", Network: "solana"},
	"usdc-solana":      {Method: "usdc-solana", Category: "crypto", DisplayName: "USDC (Solana)", Symbol: "USDC", Network: "solana"},
	"btc":              {Method: "btc", Category: "crypto", DisplayName: "BTC", Symbol: "BTC", Network: "bitcoin"},
	"eth":              {Method: "eth", Category: "crypto", DisplayName: "ETH", Symbol: "ETH", Network: "ethereum"},
	"trx":              {Method: "trx", Category: "crypto", DisplayName: "TRX", Symbol: "TRX", Network: "tron"},
	"bnb":              {Method: "bnb", Category: "crypto", DisplayName: "BNB", Symbol: "BNB", Network: "bsc"},
	"sol":              {Method: "sol", Category: "crypto", DisplayName: "SOL", Symbol: "SOL", Network: "solana"},
	"card":             {Method: "card", Category: "fiat", DisplayName: "Card"},
	"stripe_copy":      {Method: "stripe_copy", Category: "fiat", DisplayName: "Card"},
	"alipay":           {Method: "alipay", Category: "fiat", DisplayName: "Alipay"},
	"wechat_pay":       {Method: "wechat_pay", Category: "fiat", DisplayName: "WeChat Pay"},
	"balance":          {Method: "balance", Category: "balance", DisplayName: "Moin Balance"},
	"card_pack":        {Method: "card_pack", Category: "card_pack", DisplayName: "Card Pack"},
}

var knownFiatWalletMethods = map[string]struct{}{
	"ideal": {}, "bancontact": {}, "eps": {}, "p24": {}, "blik": {},
	"twint": {}, "grabpay": {}, "fpx": {}, "paynow": {}, "promptpay": {},
	"cashapp": {}, "swish": {}, "mobilepay": {}, "revolut_pay": {},
	"amazon_pay": {}, "klarna": {}, "afterpay_clearpay": {},
}

func inferStaticCapabilityMethod(rawMethod string) paymentcontract.GatewayCapabilityMethod {
	method := strings.ToLower(strings.TrimSpace(rawMethod))
	if known, ok := knownStaticMethods[method]; ok {
		return known
	}
	if strings.HasPrefix(method, "usdt-") {
		suffix := strings.TrimPrefix(method, "usdt-")
		return paymentcontract.GatewayCapabilityMethod{
			Method:      method,
			Category:    "crypto",
			DisplayName: "USDT (" + strings.ToUpper(suffix) + ")",
			Symbol:      "USDT",
			Network:     normalizeStaticNetwork(suffix),
		}
	}
	if strings.HasPrefix(method, "usdc-") {
		suffix := strings.TrimPrefix(method, "usdc-")
		return paymentcontract.GatewayCapabilityMethod{
			Method:      method,
			Category:    "crypto",
			DisplayName: "USDC (" + strings.ToUpper(suffix) + ")",
			Symbol:      "USDC",
			Network:     normalizeStaticNetwork(suffix),
		}
	}
	if _, ok := knownFiatWalletMethods[method]; ok {
		return paymentcontract.GatewayCapabilityMethod{
			Method:      method,
			Category:    "fiat",
			DisplayName: method,
		}
	}
	return paymentcontract.GatewayCapabilityMethod{
		Method:      method,
		DisplayName: method,
	}
}

func normalizeStaticNetwork(suffix string) string {
	switch strings.ToLower(strings.TrimSpace(suffix)) {
	case "trc20", "tron":
		return "tron"
	case "erc20", "eth", "ethereum":
		return "ethereum"
	case "bep20", "bsc":
		return "bsc"
	case "sol", "solana":
		return "solana"
	default:
		return strings.ToLower(strings.TrimSpace(suffix))
	}
}

func normalizeCurrencySlice(items []string) []string {
	if len(items) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		code := strings.ToUpper(strings.TrimSpace(item))
		if code == "" {
			continue
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		out = append(out, code)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

package moincashadapter

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	gatewaycommon "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/common"
	"github.com/dujiao-next/internal/shared/jsonmap"

	"github.com/shopspring/decimal"
)

const (
	defaultAmountPrecision = 2
	maxAmountPrecision     = 8
	defaultUIMode          = "hosted"
	minWebhookSecretLen    = 16
)

// Config 表示解析后的 moin.cash 渠道运行配置（含内存瞬时解析的密钥，绝不序列化回库或打日志）。
type Config struct {
	gatewaycommon.ExchangeRateConfig
	APIURL              string
	CheckoutBaseURLRaw  string
	APIKey              string
	WebhookSecrets      []string
	ReturnURL           string
	CancelURL           string
	NotifyURL           string
	PaymentEnvironment  string
	AllowedCurrencies   []string
	AmountPrecision     int
	UIMode              string
	PaymentMethodFilter map[string]any
	Remark              string
}

func parseConfig(raw jsonmap.JSON) (*Config, error) {
	if raw == nil {
		return nil, paymentcontract.ErrGatewayConfigInvalid
	}
	getStr := func(key string) string {
		val, ok := raw[key]
		if !ok || val == nil {
			return ""
		}
		if s, ok := val.(string); ok {
			return strings.TrimSpace(s)
		}
		return strings.TrimSpace(fmt.Sprint(val))
	}

	apiURL := strings.TrimRight(getStr("api_url"), "/")
	parsedAPIURL, err := url.Parse(apiURL)
	if err != nil || parsedAPIURL.Host == "" || (parsedAPIURL.Scheme != "https" && parsedAPIURL.Scheme != "http") {
		return nil, fmt.Errorf("%w: moincash api_url invalid", paymentcontract.ErrGatewayConfigInvalid)
	}

	rawAPIKey := getStr("api_key")
	resolvedAPIKey, _, err := paymentdomain.ResolveMoinCashSecret(rawAPIKey)
	if err != nil {
		return nil, fmt.Errorf("%w: moincash api_key %v", paymentcontract.ErrGatewayConfigInvalid, err)
	}
	if resolvedAPIKey == "" {
		return nil, fmt.Errorf("%w: moincash api_key is required", paymentcontract.ErrGatewayConfigInvalid)
	}

	rawWebhookSecret := getStr("webhook_secret")
	webhookSecrets, err := paymentdomain.ResolveMoinCashSecretList(rawWebhookSecret)
	if err != nil {
		return nil, fmt.Errorf("%w: moincash webhook_secret %v", paymentcontract.ErrGatewayConfigInvalid, err)
	}
	if len(webhookSecrets) == 0 {
		return nil, fmt.Errorf("%w: moincash webhook_secret is required", paymentcontract.ErrGatewayConfigInvalid)
	}
	for _, secret := range webhookSecrets {
		if len(secret) < minWebhookSecretLen {
			return nil, fmt.Errorf("%w: moincash webhook_secret must be at least %d characters", paymentcontract.ErrGatewayConfigInvalid, minWebhookSecretLen)
		}
	}

	env := strings.ToLower(getStr("payment_environment"))
	if env != "" && env != "live" && env != "sandbox" {
		return nil, fmt.Errorf("%w: moincash payment_environment must be live or sandbox", paymentcontract.ErrGatewayConfigInvalid)
	}
	// 硬拦截密钥前缀与环境配置错配，绝不把 ck_test_* 放行进 live，也不把 ck_live_* 放行进 sandbox。
	if env == "live" && strings.HasPrefix(resolvedAPIKey, "ck_test_") {
		return nil, fmt.Errorf("%w: moincash live channel cannot use sandbox ck_test_ api_key", paymentcontract.ErrGatewayConfigInvalid)
	}
	if env == "sandbox" && strings.HasPrefix(resolvedAPIKey, "ck_live_") {
		return nil, fmt.Errorf("%w: moincash sandbox channel cannot use live ck_live_ api_key", paymentcontract.ErrGatewayConfigInvalid)
	}

	precision := defaultAmountPrecision
	if rawPrec, ok := raw["amount_precision"]; ok && rawPrec != nil {
		parsedPrec, precErr := parsePrecision(rawPrec)
		if precErr != nil {
			return nil, fmt.Errorf("%w: %v", paymentcontract.ErrGatewayConfigInvalid, precErr)
		}
		precision = parsedPrec
	}

	uiMode := strings.ToLower(getStr("ui_mode"))
	if uiMode == "" {
		uiMode = defaultUIMode
	}
	switch uiMode {
	case "hosted", "embedded", "headless":
	default:
		return nil, fmt.Errorf("%w: moincash ui_mode must be hosted, embedded or headless", paymentcontract.ErrGatewayConfigInvalid)
	}

	allowedCurrencies, err := parseAllowedCurrencies(raw["allowed_currencies"])
	if err != nil {
		return nil, fmt.Errorf("%w: %v", paymentcontract.ErrGatewayConfigInvalid, err)
	}

	methodFilter, err := parsePaymentMethodFilter(raw["payment_method_filter"])
	if err != nil {
		return nil, fmt.Errorf("%w: %v", paymentcontract.ErrGatewayConfigInvalid, err)
	}

	checkoutBaseURL := strings.TrimRight(getStr("checkout_base_url"), "/")
	if checkoutBaseURL != "" && !isValidCheckoutBaseURL(checkoutBaseURL) {
		return nil, fmt.Errorf("%w: moincash checkout_base_url invalid", paymentcontract.ErrGatewayConfigInvalid)
	}

	exchangeRateStr, err := parseExchangeRateString(raw["exchange_rate"])
	if err != nil {
		return nil, fmt.Errorf("%w: %v", paymentcontract.ErrGatewayConfigInvalid, err)
	}
	exchangeCfg := gatewaycommon.ExchangeRateConfig{
		TargetCurrency: getStr("target_currency"),
		ExchangeRate:   exchangeRateStr,
	}
	exchangeCfg.NormalizeExchangeRate()
	if err := validateExchangeRateConfig(exchangeCfg); err != nil {
		return nil, fmt.Errorf("%w: %v", paymentcontract.ErrGatewayConfigInvalid, err)
	}

	return &Config{
		ExchangeRateConfig:  exchangeCfg,
		APIURL:              apiURL,
		CheckoutBaseURLRaw:  checkoutBaseURL,
		APIKey:              resolvedAPIKey,
		WebhookSecrets:      webhookSecrets,
		ReturnURL:           getStr("return_url"),
		CancelURL:           getStr("cancel_url"),
		NotifyURL:           getStr("notify_url"),
		PaymentEnvironment:  env,
		AllowedCurrencies:   allowedCurrencies,
		AmountPrecision:     precision,
		UIMode:              uiMode,
		PaymentMethodFilter: methodFilter,
		Remark:              getStr("remark"),
	}, nil
}

// EffectiveEnvironment 返回该配置的权威运行环境（sandbox 或 live）。
func (c *Config) EffectiveEnvironment() string {
	if c == nil {
		return "live"
	}
	if strings.HasPrefix(c.APIKey, "ck_test_") {
		return "sandbox"
	}
	if strings.HasPrefix(c.APIKey, "ck_live_") {
		return "live"
	}
	if c.PaymentEnvironment == "sandbox" || c.PaymentEnvironment == "live" {
		return c.PaymentEnvironment
	}
	if strings.Contains(strings.ToLower(c.APIURL), "sandbox") {
		return "sandbox"
	}
	return "live"
}

// CheckoutBaseURL 在响应缺少绝对 checkoutUrl 时，用于拼接相对 checkoutPath。
func (c *Config) CheckoutBaseURL() string {
	if c == nil {
		return ""
	}
	if c.CheckoutBaseURLRaw != "" {
		return c.CheckoutBaseURLRaw
	}
	u, err := url.Parse(c.APIURL)
	if err != nil || u.Host == "" {
		return ""
	}
	host := u.Host
	if strings.HasPrefix(strings.ToLower(host), "api.") && len(host) > 4 {
		host = host[4:]
	}
	return u.Scheme + "://" + host
}

// AllowsCurrency 检查币种是否满足渠道白名单限制。
func (c *Config) AllowsCurrency(currency string) bool {
	if c == nil || len(c.AllowedCurrencies) == 0 {
		return true
	}
	target := strings.ToUpper(strings.TrimSpace(currency))
	if target == "" {
		return false
	}
	for _, allowed := range c.AllowedCurrencies {
		if allowed == target {
			return true
		}
	}
	return false
}

func parsePrecision(raw any) (int, error) {
	var prec int
	switch v := raw.(type) {
	case int:
		prec = v
	case int64:
		prec = int(v)
	case float64:
		if v != float64(int(v)) {
			return 0, fmt.Errorf("moincash amount_precision must be an integer")
		}
		prec = int(v)
	case json.Number:
		parsed, err := v.Int64()
		if err != nil {
			return 0, fmt.Errorf("moincash amount_precision must be an integer")
		}
		prec = int(parsed)
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return defaultAmountPrecision, nil
		}
		parsed, err := strconv.Atoi(trimmed)
		if err != nil {
			return 0, fmt.Errorf("moincash amount_precision must be an integer")
		}
		prec = parsed
	default:
		return 0, fmt.Errorf("moincash amount_precision must be an integer")
	}
	if prec < 0 || prec > maxAmountPrecision {
		return 0, fmt.Errorf("moincash amount_precision must be between 0 and %d", maxAmountPrecision)
	}
	return prec, nil
}

func parseAllowedCurrencies(raw any) ([]string, error) {
	if raw == nil {
		return nil, nil
	}
	seen := map[string]struct{}{}
	out := make([]string, 0)
	add := func(item string) {
		code := strings.ToUpper(strings.TrimSpace(item))
		if code == "" {
			return
		}
		if _, ok := seen[code]; ok {
			return
		}
		seen[code] = struct{}{}
		out = append(out, code)
	}

	switch v := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil, nil
		}
		if strings.HasPrefix(trimmed, "[") {
			var arr []string
			if err := json.Unmarshal([]byte(trimmed), &arr); err != nil {
				return nil, fmt.Errorf("moincash allowed_currencies JSON invalid")
			}
			for _, item := range arr {
				add(item)
			}
			return out, nil
		}
		for _, part := range strings.Split(trimmed, ",") {
			add(part)
		}
		return out, nil
	case []string:
		for _, item := range v {
			add(item)
		}
		return out, nil
	case []any:
		for _, item := range v {
			if item == nil {
				continue
			}
			add(fmt.Sprint(item))
		}
		return out, nil
	default:
		return nil, fmt.Errorf("moincash allowed_currencies must be a string or string list")
	}
}

func parsePaymentMethodFilter(raw any) (map[string]any, error) {
	if raw == nil {
		return nil, nil
	}
	switch v := raw.(type) {
	case map[string]any:
		if len(v) == 0 {
			return nil, nil
		}
		return v, nil
	case jsonmap.JSON:
		if len(v) == 0 {
			return nil, nil
		}
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[k] = val
		}
		return out, nil
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return nil, nil
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			return nil, fmt.Errorf("moincash payment_method_filter must be a valid JSON object")
		}
		if len(parsed) == 0 {
			return nil, nil
		}
		return parsed, nil
	default:
		return nil, fmt.Errorf("moincash payment_method_filter must be a JSON object")
	}
}

func isValidCheckoutBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme == "https" {
		return true
	}
	if scheme == "http" {
		host := strings.ToLower(strings.TrimSpace(u.Hostname()))
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	}
	return false
}

func parseExchangeRateString(raw any) (string, error) {
	if raw == nil {
		return "", nil
	}
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v), nil
	case json.Number:
		return strings.TrimSpace(v.String()), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	default:
		return "", fmt.Errorf("moincash exchange_rate must be a decimal string or number")
	}
}

func validateExchangeRateConfig(cfg gatewaycommon.ExchangeRateConfig) error {
	hasTarget := cfg.TargetCurrency != ""
	hasRate := cfg.ExchangeRate != ""
	if !hasTarget && !hasRate {
		return nil
	}
	if hasTarget != hasRate {
		return fmt.Errorf("moincash target_currency and exchange_rate must be configured together")
	}
	if !isValidCurrencyCode(cfg.TargetCurrency) {
		return fmt.Errorf("moincash target_currency %q is invalid", cfg.TargetCurrency)
	}
	rate, err := decimal.NewFromString(cfg.ExchangeRate)
	if err != nil || !rate.IsPositive() {
		return fmt.Errorf("moincash exchange_rate must be a positive decimal")
	}
	return nil
}

func isValidCurrencyCode(code string) bool {
	if len(code) < 2 || len(code) > 16 {
		return false
	}
	for i := 0; i < len(code); i++ {
		ch := code[i]
		if (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') {
			continue
		}
		return false
	}
	return true
}

package moincashadapter

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dujiao-next/internal/constants"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	gatewaycommon "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/common"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

const (
	checkoutSessionsPath   = "/cash/v1/merchant/checkout/sessions"
	maxResponseBytes       = 512 << 10
	minExpiresInSeconds    = 180
	maxExpiresInSeconds    = 86400
	maxMetadataBytes       = 4096
	maxTitleRunes          = 120
	errCodeSandboxNotReady = "CASH_API_SANDBOX_NOT_CONFIGURED"
	errCodePersonalKYC     = "CASH_PERSONAL_KYC_REQUIRED"
	errCodeNoMethods       = "CASH_PAYMENT_REQUEST_NO_METHODS"
	errCodeNoMatchingMeth  = "CASH_CHECKOUT_NO_MATCHING_METHODS"
)

type moinCashAdapter struct {
	client *http.Client
	now    func() time.Time
}

// NewMoinCashAdapter 创建 MoinCash（moin.cash）收单网关适配器。
func NewMoinCashAdapter() paymentcontract.GatewayProvider {
	return &moinCashAdapter{
		client: &http.Client{Timeout: 15 * time.Second},
		now:    time.Now,
	}
}

var (
	_ paymentcontract.GatewayProvider  = (*moinCashAdapter)(nil)
	_ paymentcontract.GatewayCapturer  = (*moinCashAdapter)(nil)
	_ paymentcontract.GatewayWebhooker = (*moinCashAdapter)(nil)
)

func (a *moinCashAdapter) Type() string {
	return constants.PaymentProviderMoinCash + ":"
}

func (a *moinCashAdapter) ValidateConfig(raw jsonmap.JSON, channelType string) error {
	if _, err := parseConfig(raw); err != nil {
		return err
	}
	ct := strings.ToLower(strings.TrimSpace(channelType))
	switch ct {
	case "", "moincash", "unified", "crypto", "usdt", "usdc", "usdt-trc20", "usdc-trc20", "usdt-erc20", "usdc-erc20", "usdt-bep20", "usdc-bep20", "card", "alipay", "wechat":
		return nil
	default:
		return fmt.Errorf("%w: moincash channel_type %s", paymentcontract.ErrGatewayUnsupportedChannel, channelType)
	}
}

func (a *moinCashAdapter) CreatePayment(ctx context.Context, raw jsonmap.JSON, input paymentcontract.GatewayCreateInput) (*paymentcontract.GatewayCreateResult, error) {
	cfg, err := parseConfig(raw)
	if err != nil {
		return nil, err
	}
	if err := a.ValidateConfig(raw, input.ChannelType); err != nil {
		return nil, err
	}
	if !input.Amount.Decimal.IsPositive() {
		return nil, fmt.Errorf("%w: moincash amount must be positive", paymentcontract.ErrGatewayConfigInvalid)
	}

	originalAmount := input.Amount.Decimal.String()
	originalCurrency := strings.ToUpper(strings.TrimSpace(input.Currency))
	payAmountDec := input.Amount.Decimal
	payCurrency := originalCurrency
	converted := false
	if cfg.NeedsCurrencyConversion() {
		convAmount, convCurrency, convErr := cfg.ConvertAmount(originalAmount, originalCurrency, int32(cfg.AmountPrecision))
		if convErr != nil {
			return nil, fmt.Errorf("%w: %v", paymentcontract.ErrGatewayConfigInvalid, convErr)
		}
		parsedConv, parseErr := decimal.NewFromString(convAmount)
		if parseErr != nil || !parsedConv.IsPositive() {
			return nil, fmt.Errorf("%w: moincash converted amount must be positive", paymentcontract.ErrGatewayConfigInvalid)
		}
		payAmountDec = parsedConv
		payCurrency = strings.ToUpper(strings.TrimSpace(convCurrency))
		converted = true
	}

	if payCurrency == "" || !cfg.AllowsCurrency(payCurrency) {
		return nil, fmt.Errorf("%w: moincash currency %s is not allowed", paymentcontract.ErrGatewayNoMatchingMethods, payCurrency)
	}

	gatewayOrderNo := strings.TrimSpace(input.OrderNo)
	if gatewayOrderNo == "" {
		return nil, fmt.Errorf("%w: moincash gateway_order_no is required", paymentcontract.ErrGatewayConfigInvalid)
	}
	idempotencyKey := gatewayOrderNo
	if input.PaymentID > 0 {
		idempotencyKey = fmt.Sprintf("%s:%d", gatewayOrderNo, input.PaymentID)
	}

	amountStr := payAmountDec.StringFixed(int32(cfg.AmountPrecision))

	baseReturnURL := gatewaycommon.PickFirstNonEmpty(input.ReturnURL, cfg.ReturnURL)
	returnQuery := copyStringMap(input.ReturnURLQuery)
	if returnQuery == nil {
		returnQuery = map[string]string{}
	}
	if _, exists := returnQuery["moincash_return"]; !exists {
		returnQuery["moincash_return"] = "1"
	}
	returnURL := gatewaycommon.AppendQueryParams(baseReturnURL, returnQuery)

	cancelBaseURL := ""
	if input.Extra != nil {
		if rawCancel, ok := input.Extra["cancel_url"].(string); ok {
			cancelBaseURL = strings.TrimSpace(rawCancel)
		}
	}
	cancelBaseURL = gatewaycommon.PickFirstNonEmpty(cancelBaseURL, cfg.CancelURL, baseReturnURL)
	cancelQuery := extractStringMap(input.Extra, "cancel_url_query")
	if len(cancelQuery) == 0 && len(input.ReturnURLQuery) > 0 {
		cancelQuery = copyStringMap(input.ReturnURLQuery)
		delete(cancelQuery, "moincash_return")
	}
	if cancelQuery == nil {
		cancelQuery = map[string]string{}
	}
	cancelQuery["moincash_cancel"] = "1"
	cancelURL := gatewaycommon.AppendQueryParams(cancelBaseURL, cancelQuery)

	businessOrderNo := gatewayOrderNo
	channelIDStr := ""
	if input.Extra != nil {
		if rawBiz, ok := input.Extra["business_order_no"].(string); ok && strings.TrimSpace(rawBiz) != "" {
			businessOrderNo = strings.TrimSpace(rawBiz)
		}
		if rawCh, ok := input.Extra["channel_id"]; ok && rawCh != nil {
			channelIDStr = strings.TrimSpace(fmt.Sprint(rawCh))
		}
	}

	metadata := map[string]string{
		"order_no":         businessOrderNo,
		"gateway_order_no": gatewayOrderNo,
	}
	if input.PaymentID > 0 {
		metadata["payment_id"] = strconv.FormatUint(uint64(input.PaymentID), 10)
	}
	if channelIDStr != "" && channelIDStr != "0" {
		metadata["channel_id"] = channelIDStr
	}
	if err := validateMetadata(metadata); err != nil {
		return nil, err
	}

	reqBodyMap := map[string]any{
		"amount":            amountStr,
		"currency":          payCurrency,
		"clientReferenceId": gatewayOrderNo,
		"uiMode":            cfg.UIMode,
		"metadata":          metadata,
	}
	if title := resolveMoinCashTitle(input); title != "" {
		reqBodyMap["title"] = title
	}
	if email := strings.TrimSpace(input.Email); email != "" && strings.Contains(email, "@") {
		reqBodyMap["payerEmail"] = email
	}
	if isAbsoluteHTTPURL(returnURL) {
		reqBodyMap["returnUrl"] = returnURL
	}
	if isAbsoluteHTTPURL(cancelURL) {
		reqBodyMap["cancelUrl"] = cancelURL
	}
	if expiresSec, ok := extractExpiresInSeconds(input.Extra); ok {
		reqBodyMap["expiresInSeconds"] = clampExpiresInSeconds(expiresSec)
	}
	if len(cfg.PaymentMethodFilter) > 0 {
		reqBodyMap["paymentMethodFilter"] = cfg.PaymentMethodFilter
	}

	rawBody, err := json.Marshal(reqBodyMap)
	if err != nil {
		return nil, paymentcontract.ErrGatewayRequestFailed
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.APIURL+checkoutSessionsPath, bytes.NewReader(rawBody))
	if err != nil {
		return nil, paymentcontract.ErrGatewayRequestFailed
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Idempotency-Key", idempotencyKey)

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: moincash checkout session request failed", paymentcontract.ErrGatewayRequestFailed)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, paymentcontract.ErrGatewayResponseInvalid
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, mapMoinCashHTTPError(resp.StatusCode, body)
	}

	parsed, err := decodeSessionResponse(body)
	if err != nil {
		return nil, err
	}

	sessionID := gatewaycommon.PickFirstNonEmpty(parsed.SessionID, parsed.Session.ID)
	if sessionID == "" {
		return nil, fmt.Errorf("%w: moincash missing sessionId", paymentcontract.ErrGatewayResponseInvalid)
	}

	expectedEnv := cfg.EffectiveEnvironment()
	respEnv := strings.ToLower(strings.TrimSpace(gatewaycommon.PickFirstNonEmpty(parsed.Session.Environment, parsed.Environment)))
	if respEnv != "" && respEnv != expectedEnv {
		return nil, fmt.Errorf("%w: moincash session environment %q does not match channel environment %q", paymentcontract.ErrGatewayEnvMismatch, respEnv, expectedEnv)
	}
	if strings.EqualFold(parsed.Mode, "unified") && respEnv == "" {
		return nil, fmt.Errorf("%w: moincash unified session missing environment", paymentcontract.ErrGatewayEnvMismatch)
	}

	payURL := strings.TrimSpace(parsed.CheckoutURL)
	if payURL == "" && strings.TrimSpace(parsed.CheckoutPath) != "" {
		base := cfg.CheckoutBaseURL()
		if base != "" {
			if strings.HasPrefix(parsed.CheckoutPath, "/") {
				payURL = base + parsed.CheckoutPath
			} else {
				payURL = base + "/" + parsed.CheckoutPath
			}
		}
	}
	if !isAbsoluteHTTPURL(payURL) {
		return nil, fmt.Errorf("%w: moincash missing checkoutUrl", paymentcontract.ErrGatewayResponseInvalid)
	}

	qrCode := ""
	redirectURL := payURL
	if input.Extra != nil {
		if mode, ok := input.Extra["interaction_mode"].(string); ok && strings.EqualFold(strings.TrimSpace(mode), constants.PaymentInteractionQR) {
			qrCode = payURL
			redirectURL = ""
		}
	}

	modeVal := strings.TrimSpace(parsed.Mode)
	if modeVal == "" {
		modeVal = "unified"
	}
	respUIMode := gatewaycommon.PickFirstNonEmpty(parsed.UIMode, parsed.Session.UIMode, cfg.UIMode)

	payload := jsonmap.JSON{
		"provider":              constants.PaymentProviderMoinCash,
		"moincash_mode":         modeVal,
		"moincash_session_id":   sessionID,
		"moincash_ui_mode":      respUIMode,
		"moincash_response_env": gatewaycommon.PickFirstNonEmpty(respEnv, expectedEnv),
	}
	if publicToken := strings.TrimSpace(parsed.PublicToken); publicToken != "" {
		payload["moincash_public_token"] = publicToken
	}
	if bp := strings.TrimSpace(parsed.HeadlessBootstrapPath); bp != "" {
		payload["moincash_headless_bootstrap_path"] = bp
	}
	if ip := strings.TrimSpace(parsed.HeadlessIntentsPath); ip != "" {
		payload["moincash_headless_intents_path"] = ip
	}
	if converted {
		payload["exchange_rate"] = strings.TrimSpace(cfg.ExchangeRate)
		payload["original_amount"] = originalAmount
		payload["original_currency"] = originalCurrency
	}

	return &paymentcontract.GatewayCreateResult{
		ProviderRef:  sessionID,
		RedirectURL:  redirectURL,
		QRCodeURL:    qrCode,
		AmountSent:   amountStr,
		CurrencySent: payCurrency,
		Payload:      payload,
	}, nil
}

func (a *moinCashAdapter) QueryPayment(ctx context.Context, raw jsonmap.JSON, providerRef string) (*paymentcontract.GatewayQueryResult, error) {
	cfg, err := parseConfig(raw)
	if err != nil {
		return nil, err
	}
	sessionID := strings.TrimSpace(providerRef)
	if sessionID == "" {
		return nil, paymentcontract.ErrGatewayRequestFailed
	}

	path := checkoutSessionsPath + "/" + url.PathEscape(sessionID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.APIURL+path, nil)
	if err != nil {
		return nil, paymentcontract.ErrGatewayRequestFailed
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	req.Header.Set("Accept", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: moincash query session request failed", paymentcontract.ErrGatewayRequestFailed)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, paymentcontract.ErrGatewayResponseInvalid
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, mapMoinCashHTTPError(resp.StatusCode, body)
	}

	parsed, err := decodeSessionResponse(body)
	if err != nil {
		return nil, err
	}

	expectedEnv := cfg.EffectiveEnvironment()
	respEnv := strings.ToLower(strings.TrimSpace(gatewaycommon.PickFirstNonEmpty(parsed.Session.Environment, parsed.Environment)))
	if respEnv != "" && respEnv != expectedEnv {
		return nil, fmt.Errorf("%w: moincash queried session environment %q does not match channel environment %q", paymentcontract.ErrGatewayEnvMismatch, respEnv, expectedEnv)
	}

	mode := strings.ToLower(strings.TrimSpace(parsed.Mode))
	rawStatus := strings.ToLower(strings.TrimSpace(parsed.Session.Status))
	mappedStatus := mapSessionStatus(mode, rawStatus, parsed.Session.PaidCount)

	resolvedCurrency := strings.ToUpper(strings.TrimSpace(parsed.Session.Currency))
	resolvedAmountRaw := strings.TrimSpace(parsed.Session.Amount)
	if parsed.Session.Quote != nil &&
		strings.TrimSpace(parsed.Session.Quote.PricingAmount) != "" &&
		strings.TrimSpace(parsed.Session.Quote.PricingCurrency) != "" {
		resolvedAmountRaw = strings.TrimSpace(parsed.Session.Quote.PricingAmount)
		resolvedCurrency = strings.ToUpper(strings.TrimSpace(parsed.Session.Quote.PricingCurrency))
	} else if mode == "unified" && mappedStatus == constants.PaymentStatusSuccess {
		if paidRaw := strings.TrimSpace(parsed.Session.PaidAmount); paidRaw != "" {
			if paidDec, decErr := decimal.NewFromString(paidRaw); decErr == nil && paidDec.IsPositive() {
				resolvedAmountRaw = paidRaw
			}
		}
	}

	var amount money.Amount
	if resolvedAmountRaw != "" {
		dec, decErr := decimal.NewFromString(resolvedAmountRaw)
		if decErr != nil {
			return nil, fmt.Errorf("%w: moincash session amount invalid", paymentcontract.ErrGatewayResponseInvalid)
		}
		amount = money.FromDecimal(dec)
	}
	if mappedStatus == constants.PaymentStatusSuccess {
		if !amount.Decimal.IsPositive() || resolvedCurrency == "" {
			return nil, fmt.Errorf("%w: moincash completed session missing positive amount or currency", paymentcontract.ErrGatewayResponseInvalid)
		}
		if mode == "unified" && respEnv == "" {
			return nil, fmt.Errorf("%w: moincash completed unified session missing environment", paymentcontract.ErrGatewayEnvMismatch)
		}
	}

	var paidAt *time.Time
	for _, tsRaw := range []string{parsed.Session.CompletedAt, parsed.Session.PaidAt} {
		if tsRaw = strings.TrimSpace(tsRaw); tsRaw != "" {
			if t, parseErr := time.Parse(time.RFC3339Nano, tsRaw); parseErr == nil {
				utc := t.UTC()
				paidAt = &utc
				break
			}
		}
	}

	resolvedRef := gatewaycommon.PickFirstNonEmpty(parsed.SessionID, parsed.Session.ID, sessionID)
	payload := jsonmap.JSON{
		"provider":                constants.PaymentProviderMoinCash,
		"moincash_mode":           gatewaycommon.PickFirstNonEmpty(mode, "unified"),
		"moincash_session_id":     resolvedRef,
		"moincash_session_status": rawStatus,
	}
	if respEnv != "" {
		payload["moincash_response_env"] = respEnv
	}
	if paidAmount := strings.TrimSpace(parsed.Session.PaidAmount); paidAmount != "" {
		payload["moincash_paid_amount"] = paidAmount
	}

	return &paymentcontract.GatewayQueryResult{
		ProviderRef: resolvedRef,
		Status:      mappedStatus,
		Amount:      amount,
		Currency:    resolvedCurrency,
		PaidAt:      paidAt,
		Payload:     payload,
	}, nil
}

type moinCashQuote struct {
	PricingCurrency string `json:"pricingCurrency"`
	PricingAmount   string `json:"pricingAmount"`
	PayCurrency     string `json:"payCurrency"`
	PayAmount       string `json:"payAmount"`
	Rate            string `json:"rate"`
	Source          string `json:"source"`
}

type moinCashSessionObject struct {
	ID          string         `json:"id"`
	Environment string         `json:"environment"`
	Status      string         `json:"status"`
	Currency    string         `json:"currency"`
	Amount      string         `json:"amount"`
	PaidAmount  string         `json:"paidAmount"`
	PaidCount   int            `json:"paidCount"`
	UIMode      string         `json:"uiMode"`
	CompletedAt string         `json:"completedAt"`
	PaidAt      string         `json:"paidAt"`
	ExpiresAt   string         `json:"expiresAt"`
	Quote       *moinCashQuote `json:"quote"`
}

type moinCashSessionPayload struct {
	OK                    *bool                 `json:"ok"`
	Mode                  string                `json:"mode"`
	Environment           string                `json:"environment"`
	SessionID             string                `json:"sessionId"`
	PublicToken           string                `json:"publicToken"`
	UIMode                string                `json:"uiMode"`
	CheckoutPath          string                `json:"checkoutPath"`
	CheckoutURL           string                `json:"checkoutUrl"`
	HeadlessBootstrapPath string                `json:"headlessBootstrapPath"`
	HeadlessIntentsPath   string                `json:"headlessIntentsPath"`
	Session               moinCashSessionObject `json:"session"`
	Data                  json.RawMessage       `json:"data"`
}

func decodeSessionResponse(body []byte) (*moinCashSessionPayload, error) {
	var top moinCashSessionPayload
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, paymentcontract.ErrGatewayResponseInvalid
	}
	if top.OK != nil && !*top.OK {
		return nil, mapMoinCashHTTPError(http.StatusBadRequest, body)
	}
	if top.SessionID != "" || top.Session.ID != "" || top.CheckoutURL != "" || top.CheckoutPath != "" {
		return &top, nil
	}
	trimmedData := bytes.TrimSpace(top.Data)
	if len(trimmedData) > 0 && trimmedData[0] == '{' {
		var nested moinCashSessionPayload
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

func mapSessionStatus(mode, rawStatus string, paidCount int) string {
	switch mode {
	case "single_channel":
		switch rawStatus {
		case "paid", "settled":
			return constants.PaymentStatusSuccess
		case "expired", "closed":
			return constants.PaymentStatusExpired
		case "failed":
			return constants.PaymentStatusFailed
		default:
			return constants.PaymentStatusPending
		}
	default:
		switch rawStatus {
		case "completed":
			if paidCount > 0 {
				return constants.PaymentStatusSuccess
			}
			// 兼容部分 mock 或网关响应未下发 paidCount 但状态已明确 completed 的情况，
			// 由上层继续核对正数金额和币种。
			return constants.PaymentStatusSuccess
		case "paid", "settled":
			return constants.PaymentStatusSuccess
		case "expired", "closed":
			return constants.PaymentStatusExpired
		case "paused", "archived", "failed":
			return constants.PaymentStatusFailed
		default:
			return constants.PaymentStatusPending
		}
	}
}

func mapMoinCashHTTPError(statusCode int, body []byte) error {
	var parsed struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Error   *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &parsed)

	code := strings.ToUpper(strings.TrimSpace(parsed.Code))
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Code) != "" {
		code = strings.ToUpper(strings.TrimSpace(parsed.Error.Code))
	}

	switch {
	case statusCode == http.StatusServiceUnavailable || code == errCodeSandboxNotReady:
		if code == "" {
			code = "HTTP_503"
		}
		return fmt.Errorf("%w: moincash %s", paymentcontract.ErrGatewayUnavailable, code)
	case statusCode == http.StatusForbidden && code == errCodePersonalKYC:
		return fmt.Errorf("%w: moincash %s", paymentcontract.ErrGatewayKYCRequired, code)
	case (statusCode == http.StatusBadRequest && code == errCodeNoMethods) ||
		(statusCode == http.StatusUnprocessableEntity && code == errCodeNoMatchingMeth) ||
		code == errCodeNoMethods || code == errCodeNoMatchingMeth:
		return fmt.Errorf("%w: moincash %s", paymentcontract.ErrGatewayNoMatchingMethods, code)
	case statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden:
		if code != "" {
			return fmt.Errorf("%w: moincash http %d %s", paymentcontract.ErrGatewayAuthFailed, statusCode, code)
		}
		return fmt.Errorf("%w: moincash http %d", paymentcontract.ErrGatewayAuthFailed, statusCode)
	default:
		if code != "" {
			return fmt.Errorf("%w: moincash http %d %s", paymentcontract.ErrGatewayRequestFailed, statusCode, code)
		}
		return fmt.Errorf("%w: moincash http %d", paymentcontract.ErrGatewayRequestFailed, statusCode)
	}
}

func validateMetadata(meta map[string]string) error {
	for k := range meta {
		if strings.HasPrefix(k, "__cash") {
			return fmt.Errorf("%w: moincash metadata key %q uses reserved __cash prefix", paymentcontract.ErrGatewayConfigInvalid, k)
		}
	}
	encoded, err := json.Marshal(meta)
	if err != nil {
		return paymentcontract.ErrGatewayConfigInvalid
	}
	if len(encoded) > maxMetadataBytes {
		return fmt.Errorf("%w: moincash metadata exceeds %d bytes", paymentcontract.ErrGatewayConfigInvalid, maxMetadataBytes)
	}
	return nil
}

func isAbsoluteHTTPURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	return err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")
}

func clampExpiresInSeconds(sec int) int {
	if sec < minExpiresInSeconds {
		return minExpiresInSeconds
	}
	if sec > maxExpiresInSeconds {
		return maxExpiresInSeconds
	}
	return sec
}

func extractExpiresInSeconds(extra jsonmap.JSON) (int, bool) {
	if extra == nil {
		return 0, false
	}
	raw, ok := extra["expires_in_seconds"]
	if !ok || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(v))
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func extractStringMap(extra jsonmap.JSON, key string) map[string]string {
	if extra == nil {
		return nil
	}
	raw, ok := extra[key]
	if !ok || raw == nil {
		return nil
	}
	switch v := raw.(type) {
	case map[string]string:
		return copyStringMap(v)
	case map[string]any:
		out := make(map[string]string, len(v))
		for k, val := range v {
			if val == nil {
				continue
			}
			out[k] = strings.TrimSpace(fmt.Sprint(val))
		}
		return out
	default:
		return nil
	}
}

func copyStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string]string, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	return string(runes[:max])
}

// resolveMoinCashTitle 优先使用上游订单的可读商品展示标题；
// 避免将含长数字串的机器订单号（如 DJ2026... / DJP...）传入面向买家的 title，
// 防止触发 moin.cash 公开投影电话脱敏而被截断为残缺前缀（如孤立的 "DJ"）。
func resolveMoinCashTitle(input paymentcontract.GatewayCreateInput) string {
	if input.Extra != nil {
		if raw, ok := input.Extra["display_title"].(string); ok {
			if cleaned := normalizeMoinCashTitle(raw); cleaned != "" && !containsConsecutiveDigits(cleaned, 8) {
				return truncateRunes(cleaned, maxTitleRunes)
			}
		}
	}
	subject := normalizeMoinCashTitle(input.Subject)
	if subject == "" || containsConsecutiveDigits(subject, 8) {
		return ""
	}
	return truncateRunes(subject, maxTitleRunes)
}

func normalizeMoinCashTitle(raw string) string {
	return strings.Join(strings.Fields(raw), " ")
}

func containsConsecutiveDigits(s string, minRun int) bool {
	if minRun <= 0 {
		return false
	}
	run := 0
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			run++
			if run >= minRun {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

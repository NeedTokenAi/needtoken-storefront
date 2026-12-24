package settingsapp

import (
	"encoding/json"
	"math/big"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dujiao-next/internal/constants"
	settingsvalue "github.com/dujiao-next/internal/modules/settings/schema/value"
	"github.com/dujiao-next/internal/shared/contactlink"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

var settingSupportedLanguages = append([]string(nil), constants.SupportedLocales...)
var settingCurrencyCodePattern = regexp.MustCompile(`^[A-Z]{3}$`)

const (
	settingSiteScriptsMaxCount       = 20
	settingSiteScriptNameMaxRuneSize = 120
	settingSiteScriptCodeMaxRuneSize = 20000

	settingSiteFooterLinksMaxCount       = 20
	settingSiteFooterLinkNameMaxRuneSize = 120
	settingSiteFooterLinkURLMaxRuneSize  = 2000

	settingNavCustomItemsMaxCount        = 10
	settingNavCustomItemTitleMaxRuneSize = 120
	settingNavCustomItemURLMaxRuneSize   = 2000

	settingRegistrationEmailDomainMaxCount  = 100
	settingRegistrationEmailDomainMaxLength = 253
)

// normalizeSiteSetting 归一化站点配置结构。
func normalizeSiteSetting(value map[string]interface{}) jsonmap.JSON {
	normalized := make(jsonmap.JSON, len(value)+8)
	for key, raw := range value {
		normalized[key] = raw
	}

	normalized["brand"] = normalizeSiteBrand(value["brand"])
	normalized["contact"] = normalizeSiteContact(value["contact"])
	normalized["needtoken_support"] = normalizeNeedtokenSupport(value["needtoken_support"])
	normalized["needtoken_resources"] = normalizeNeedtokenResources(value["needtoken_resources"])
	normalized["needtoken_pricing"] = normalizeNeedtokenPricing(value["needtoken_pricing"], normalizeSiteCurrency(value[constants.SettingFieldSiteCurrency]))
	normalized["needtoken_display"] = normalizeNeedtokenDisplay(value["needtoken_display"])
	normalized["seo"] = normalizeSiteLocalizedBlock(value["seo"], []string{"title", "keywords", "description"})
	normalized["legal"] = normalizeSiteLocalizedBlock(value["legal"], []string{"terms", "privacy", "user_agreement", "refund"})
	normalized["about"] = normalizeSiteAbout(value["about"])
	normalized["scripts"] = normalizeSiteScripts(value["scripts"])
	normalized["footer_links"] = normalizeSiteFooterLinks(value["footer_links"])
	normalized[constants.SettingFieldSiteCurrency] = normalizeSiteCurrency(value[constants.SettingFieldSiteCurrency])
	normalized["template_mode"] = normalizeSiteTemplateMode(value["template_mode"])
	normalized[constants.SettingFieldStorefrontTemplate] = normalizeStorefrontTemplate(value[constants.SettingFieldStorefrontTemplate])

	if raw, ok := value["languages"]; ok {
		normalized["languages"] = normalizeSiteLanguages(raw)
	}

	return normalized
}

func normalizeSiteScripts(raw interface{}) []interface{} {
	listRaw, ok := raw.([]interface{})
	if !ok {
		return make([]interface{}, 0)
	}

	result := make([]interface{}, 0, len(listRaw))
	for _, itemRaw := range listRaw {
		itemMap, ok := itemRaw.(map[string]interface{})
		if !ok {
			continue
		}

		code := normalizeSettingTextWithRuneLimit(itemMap["code"], settingSiteScriptCodeMaxRuneSize)
		if code == "" {
			continue
		}

		position := normalizeSettingText(itemMap["position"])
		if position != "head" && position != "body_end" {
			position = "head"
		}

		result = append(result, map[string]interface{}{
			"name":     normalizeSettingTextWithRuneLimit(itemMap["name"], settingSiteScriptNameMaxRuneSize),
			"enabled":  settingsvalue.ParseBool(itemMap["enabled"]),
			"position": position,
			"code":     code,
		})

		if len(result) >= settingSiteScriptsMaxCount {
			break
		}
	}

	return result
}

func normalizeSiteFooterLinks(raw interface{}) []interface{} {
	listRaw, ok := raw.([]interface{})
	if !ok {
		return make([]interface{}, 0)
	}

	result := make([]interface{}, 0, len(listRaw))
	for _, itemRaw := range listRaw {
		itemMap, ok := itemRaw.(map[string]interface{})
		if !ok {
			continue
		}

		name := normalizeSettingTextWithRuneLimit(itemMap["name"], settingSiteFooterLinkNameMaxRuneSize)
		if name == "" {
			continue
		}

		url := normalizeSettingTextWithRuneLimit(itemMap["url"], settingSiteFooterLinkURLMaxRuneSize)

		result = append(result, map[string]interface{}{
			"name": name,
			"url":  url,
		})

		if len(result) >= settingSiteFooterLinksMaxCount {
			break
		}
	}

	return result
}

func normalizeSiteContact(raw interface{}) map[string]interface{} {
	result := map[string]interface{}{
		"telegram": "",
		"whatsapp": "",
	}
	contactMap, ok := raw.(map[string]interface{})
	if !ok {
		return result
	}
	result["telegram"] = normalizeSettingText(contactMap["telegram"])
	result["whatsapp"] = normalizeSettingText(contactMap["whatsapp"])
	return result
}

// SettingFieldError 表示设置中某个字段校验失败，Field 供 handler 映射为 i18n 文案。
type SettingFieldError struct {
	Field string
}

func (e *SettingFieldError) Error() string {
	return "setting field invalid: " + e.Field
}

// validateSiteSetting 与分销站共用客服链接规则，避免两个入口对同一值给出不同结果。
func validateSiteSetting(value jsonmap.JSON) error {
	contact, _ := value["contact"].(map[string]interface{})
	if telegram, _ := contact["telegram"].(string); telegram != "" && !contactlink.IsTelegram(telegram) {
		return &SettingFieldError{Field: "contact_telegram"}
	}
	if whatsApp, _ := contact["whatsapp"].(string); whatsApp != "" && !contactlink.IsWhatsApp(whatsApp) {
		return &SettingFieldError{Field: "contact_whatsapp"}
	}
	if err := validateNeedtokenPricing(value); err != nil {
		return err
	}
	if err := validateNeedtokenDisplay(value); err != nil {
		return err
	}
	return validateNeedtokenSite(value)
}

func normalizeSiteBrand(raw interface{}) map[string]interface{} {
	// site_logo 用于前台导航栏、页脚等页面品牌展示，与浏览器 favicon 的 site_icon 保持独立。
	result := map[string]interface{}{
		"site_name":        "",
		"site_url":         "",
		"site_icon":        "",
		"site_logo":        "",
		"site_description": normalizeSiteLocalizedField(nil),
	}
	brandMap, ok := raw.(map[string]interface{})
	if !ok {
		return result
	}
	result["site_name"] = normalizeSettingText(brandMap["site_name"])
	result["site_url"] = strings.TrimRight(normalizeSettingText(brandMap["site_url"]), "/")
	result["site_icon"] = normalizeSettingText(brandMap["site_icon"])
	// 未配置 Logo 时保留空字符串，让前台继续使用各主题原有的 fallback 行为。
	result["site_logo"] = normalizeSettingText(brandMap["site_logo"])
	result["site_description"] = normalizeSiteLocalizedField(brandMap["site_description"])
	return result
}

func normalizeSiteLocalizedBlock(raw interface{}, fields []string) map[string]interface{} {
	result := make(map[string]interface{}, len(fields))
	blockMap, _ := raw.(map[string]interface{})

	for _, field := range fields {
		if blockMap == nil {
			result[field] = normalizeSiteLocalizedField(nil)
			continue
		}
		result[field] = normalizeSiteLocalizedField(blockMap[field])
	}

	return result
}

func normalizeSiteLocalizedField(raw interface{}) map[string]interface{} {
	fieldResult := make(map[string]interface{}, len(settingSupportedLanguages))
	for _, language := range settingSupportedLanguages {
		fieldResult[language] = ""
	}

	fieldRaw, ok := raw.(map[string]interface{})
	if !ok {
		return fieldResult
	}

	for _, language := range settingSupportedLanguages {
		fieldResult[language] = normalizeSettingText(fieldRaw[language])
	}

	return fieldResult
}

func normalizeSiteLocalizedList(raw interface{}, maxItems int) []interface{} {
	listRaw, ok := raw.([]interface{})
	if !ok {
		return make([]interface{}, 0)
	}

	result := make([]interface{}, 0, len(listRaw))
	for _, item := range listRaw {
		normalized := normalizeSiteLocalizedField(item)
		hasText := false
		for _, language := range settingSupportedLanguages {
			text, _ := normalized[language].(string)
			if text != "" {
				hasText = true
				break
			}
		}
		if !hasText {
			continue
		}

		result = append(result, normalized)
		if maxItems > 0 && len(result) >= maxItems {
			break
		}
	}

	return result
}

func normalizeSiteAbout(raw interface{}) map[string]interface{} {
	result := map[string]interface{}{
		"hero":         normalizeSiteLocalizedBlock(nil, []string{"title", "subtitle"}),
		"introduction": normalizeSiteLocalizedField(nil),
		"services": map[string]interface{}{
			"title": normalizeSiteLocalizedField(nil),
			"items": make([]interface{}, 0),
		},
		"contact": map[string]interface{}{
			"title": normalizeSiteLocalizedField(nil),
			"text":  normalizeSiteLocalizedField(nil),
		},
	}

	aboutMap, ok := raw.(map[string]interface{})
	if !ok {
		return result
	}

	result["hero"] = normalizeSiteLocalizedBlock(aboutMap["hero"], []string{"title", "subtitle"})
	result["introduction"] = normalizeSiteLocalizedField(aboutMap["introduction"])

	services := map[string]interface{}{
		"title": normalizeSiteLocalizedField(nil),
		"items": make([]interface{}, 0),
	}
	if servicesRaw, ok := aboutMap["services"].(map[string]interface{}); ok {
		services["title"] = normalizeSiteLocalizedField(servicesRaw["title"])
		services["items"] = normalizeSiteLocalizedList(servicesRaw["items"], 12)
	}
	result["services"] = services

	contact := map[string]interface{}{
		"title": normalizeSiteLocalizedField(nil),
		"text":  normalizeSiteLocalizedField(nil),
	}
	if contactRaw, ok := aboutMap["contact"].(map[string]interface{}); ok {
		contact["title"] = normalizeSiteLocalizedField(contactRaw["title"])
		contact["text"] = normalizeSiteLocalizedField(contactRaw["text"])
	}
	result["contact"] = contact

	return result
}

func normalizeSiteLanguages(raw interface{}) []string {
	list := make([]string, 0)
	switch value := raw.(type) {
	case []string:
		list = append(list, value...)
	case []interface{}:
		for _, item := range value {
			list = append(list, normalizeSettingText(item))
		}
	default:
		return append([]string(nil), settingSupportedLanguages...)
	}

	result := make([]string, 0, len(list))
	seen := make(map[string]struct{}, len(list))
	for _, item := range list {
		lang := strings.TrimSpace(item)
		if lang == "" {
			continue
		}
		if _, exists := seen[lang]; exists {
			continue
		}
		seen[lang] = struct{}{}
		result = append(result, lang)
	}
	if len(result) == 0 {
		return append([]string(nil), settingSupportedLanguages...)
	}
	return result
}

// normalizeSiteTemplateMode 归一化站点模板模式，允许 "card" 或 "list"，默认 "card"。
func normalizeSiteTemplateMode(raw interface{}) string {
	mode := normalizeSettingText(raw)
	if mode == "list" {
		return "list"
	}
	return "card"
}

// normalizeStorefrontTemplate 归一化店面模板，允许 "classic"、"vault"、"needtoken" 或 "atelier"，默认 "classic"。
func normalizeStorefrontTemplate(raw interface{}) string {
	switch value := normalizeSettingText(raw); value {
	case constants.StorefrontTemplateVault, constants.StorefrontTemplateNeedtoken, constants.StorefrontTemplateAtelier:
		return value
	default:
		return constants.StorefrontTemplateDefault
	}
}

func normalizeNavConfig(value map[string]interface{}) jsonmap.JSON {
	// builtin: blog / notice / about 开关，默认 true
	builtin := map[string]interface{}{
		"blog":   true,
		"notice": true,
		"about":  true,
	}
	if builtinRaw, ok := value["builtin"].(map[string]interface{}); ok {
		for _, key := range []string{"blog", "notice", "about"} {
			if raw, exists := builtinRaw[key]; exists {
				builtin[key] = settingsvalue.ParseBool(raw)
			}
		}
	}

	// custom_items: 自定义导航项
	customItems := make([]interface{}, 0)
	if itemsRaw, ok := value["custom_items"].([]interface{}); ok {
		for _, itemRaw := range itemsRaw {
			itemMap, ok := itemRaw.(map[string]interface{})
			if !ok {
				continue
			}

			title := normalizeSiteLocalizedField(itemMap["title"])
			// 跳过全空标题项
			allEmpty := true
			for _, lang := range settingSupportedLanguages {
				if s, _ := title[lang].(string); s != "" {
					allEmpty = false
					break
				}
			}
			if allEmpty {
				continue
			}
			// 截断标题长度
			for _, lang := range settingSupportedLanguages {
				if s, _ := title[lang].(string); s != "" {
					title[lang] = normalizeSettingTextWithRuneLimit(s, settingNavCustomItemTitleMaxRuneSize)
				}
			}

			linkType := normalizeSettingText(itemMap["link_type"])
			if linkType != "internal" && linkType != "external" {
				linkType = "internal"
			}

			target := normalizeSettingText(itemMap["target"])
			if target != "_self" && target != "_blank" {
				target = "_self"
			}

			url := normalizeSettingTextWithRuneLimit(itemMap["url"], settingNavCustomItemURLMaxRuneSize)

			sortOrder := 0
			if v, err := parseSettingInt(itemMap["sort_order"]); err == nil {
				sortOrder = v
			}

			icon := normalizeSettingText(itemMap["icon"])
			if icon == "" {
				icon = "link"
			}

			// 保留前端生成的 id
			id := float64(0)
			if v, ok := itemMap["id"].(float64); ok {
				id = v
			}

			customItems = append(customItems, map[string]interface{}{
				"id":         id,
				"title":      title,
				"link_type":  linkType,
				"url":        url,
				"target":     target,
				"sort_order": sortOrder,
				"enabled":    settingsvalue.ParseBool(itemMap["enabled"]),
				"icon":       icon,
			})

			if len(customItems) >= settingNavCustomItemsMaxCount {
				break
			}
		}
	}

	return jsonmap.JSON{
		"builtin":      builtin,
		"custom_items": customItems,
	}
}

func normalizeRegistrationEmailDomains(raw interface{}) []string {
	var candidates []string
	switch value := raw.(type) {
	case string:
		candidates = strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r' || r == '\t' || r == ' '
		})
	case []string:
		candidates = append(candidates, value...)
	case []interface{}:
		for _, item := range value {
			candidates = append(candidates, normalizeSettingText(item))
		}
	default:
		return []string{}
	}

	seen := make(map[string]struct{}, len(candidates))
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		domain := strings.ToLower(strings.TrimSpace(candidate))
		domain = strings.TrimPrefix(domain, "@")
		if len(domain) == 0 || len(domain) > settingRegistrationEmailDomainMaxLength {
			continue
		}
		if !isValidRegistrationEmailDomain(domain) {
			continue
		}
		if _, exists := seen[domain]; exists {
			continue
		}
		seen[domain] = struct{}{}
		result = append(result, domain)
		if len(result) >= settingRegistrationEmailDomainMaxCount {
			break
		}
	}
	return result
}

func isValidRegistrationEmailDomain(domain string) bool {
	if strings.Contains(domain, "..") || !strings.Contains(domain, ".") {
		return false
	}
	labels := strings.Split(domain, ".")
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for _, r := range label {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
				continue
			}
			return false
		}
	}
	return true
}

// normalizeRegistrationSetting 归一化注册配置。
func normalizeRegistrationSetting(value map[string]interface{}) jsonmap.JSON {
	normalized := make(jsonmap.JSON, 5)
	registrationEnabled := true
	if raw, ok := value[constants.SettingFieldRegistrationEnabled]; ok {
		registrationEnabled = settingsvalue.ParseBool(raw)
	}
	normalized[constants.SettingFieldRegistrationEnabled] = registrationEnabled

	emailVerificationEnabled := true
	if raw, ok := value[constants.SettingFieldEmailVerificationEnabled]; ok {
		emailVerificationEnabled = settingsvalue.ParseBool(raw)
	}
	normalized[constants.SettingFieldEmailVerificationEnabled] = emailVerificationEnabled

	emailDomainAllowlistEnabled := false
	if raw, ok := value[constants.SettingFieldEmailDomainAllowlistEnabled]; ok {
		emailDomainAllowlistEnabled = settingsvalue.ParseBool(raw)
	}
	normalized[constants.SettingFieldEmailDomainAllowlistEnabled] = emailDomainAllowlistEnabled
	normalized[constants.SettingFieldAllowedEmailDomains] = normalizeRegistrationEmailDomains(value[constants.SettingFieldAllowedEmailDomains])
	normalized[constants.SettingFieldRegistrationInviteOnly] = settingsvalue.ParseBool(value[constants.SettingFieldRegistrationInviteOnly])

	return normalized
}

const needtokenResourceLimit = 40

var needtokenResourceID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// Only explicitly public support and resource fields are accepted. Apple account
// credentials belong to the private asset system, never to public site settings.
func normalizeNeedtokenSupport(raw interface{}) map[string]interface{} {
	value, _ := raw.(map[string]interface{})
	enabled := true
	if field, ok := value["enabled"]; ok {
		enabled = settingsvalue.ParseBool(field)
	}
	email := "business@needtoken.ai"
	if field, ok := value["business_email"]; ok {
		email = normalizeSettingText(field)
	}
	return map[string]interface{}{
		"enabled":        enabled,
		"business_email": email,
		"service_hours":  normalizeSettingTextWithRuneLimit(value["service_hours"], 120),
		"contact_url":    normalizeSettingText(value["contact_url"]),
		"wecom_qr":       normalizeSettingText(value["wecom_qr"]),
		"qq_qr":          normalizeSettingText(value["qq_qr"]),
	}
}

func normalizeNeedtokenLocalized(raw interface{}, limit int) map[string]interface{} {
	value, _ := raw.(map[string]interface{})
	result := make(map[string]interface{}, len(settingSupportedLanguages))
	for _, language := range settingSupportedLanguages {
		result[language] = normalizeSettingTextWithRuneLimit(value[language], limit)
	}
	return result
}

func normalizeNeedtokenResources(raw interface{}) map[string]interface{} {
	value, _ := raw.(map[string]interface{})
	items, _ := value["apple_ids"].([]interface{})
	result := make([]interface{}, 0, min(len(items), needtokenResourceLimit+1))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]interface{})
		if !ok {
			continue
		}
		result = append(result, map[string]interface{}{
			"id":          normalizeSettingText(item["id"]),
			"title":       normalizeNeedtokenLocalized(item["title"], 160),
			"region":      normalizeSettingTextWithRuneLimit(item["region"], 80),
			"description": normalizeNeedtokenLocalized(item["description"], 600),
			"url":         normalizeSettingText(item["url"]),
			"enabled":     settingsvalue.ParseBool(item["enabled"]),
			"updated_at":  normalizeSettingText(item["updated_at"]),
		})
		// Keep one overflow row so validation rejects a too-large list instead
		// of silently deleting the operator's entries.
		if len(result) > needtokenResourceLimit {
			break
		}
	}
	return map[string]interface{}{"apple_ids": result}
}

func isNeedtokenPublicURL(value string, image bool) bool {
	if value == "" {
		return true
	}
	if len(value) > 2000 || strings.ContainsAny(value, "\r\n\t\\") {
		return false
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.User != nil {
		return false
	}
	if image && parsed.Host == "" && parsed.Scheme == "" && strings.HasPrefix(parsed.Path, "/uploads/") {
		return parsed.RawPath == "" && path.Clean(parsed.Path) == parsed.Path
	}
	return (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.Hostname() != "" && !strings.ContainsAny(parsed.Host, "<>\"' ")
}

func validateNeedtokenSite(value jsonmap.JSON) error {
	support, _ := value["needtoken_support"].(map[string]interface{})
	email, _ := support["business_email"].(string)
	if email != "" {
		address, err := mail.ParseAddress(email)
		if err != nil || address.Address != email || len(email) > 254 {
			return &SettingFieldError{Field: "needtoken_support"}
		}
	}
	for _, field := range []string{"contact_url", "wecom_qr", "qq_qr"} {
		text, _ := support[field].(string)
		if !isNeedtokenPublicURL(text, field != "contact_url") {
			return &SettingFieldError{Field: "needtoken_support"}
		}
	}
	resources, _ := value["needtoken_resources"].(map[string]interface{})
	items, _ := resources["apple_ids"].([]interface{})
	if len(items) > needtokenResourceLimit {
		return &SettingFieldError{Field: "needtoken_resources"}
	}
	seen := make(map[string]bool, len(items))
	for _, rawItem := range items {
		item, _ := rawItem.(map[string]interface{})
		id, _ := item["id"].(string)
		link, _ := item["url"].(string)
		if !needtokenResourceID.MatchString(id) || seen[id] || !isNeedtokenPublicURL(link, false) {
			return &SettingFieldError{Field: "needtoken_resources"}
		}
		seen[id] = true
		if enabled, _ := item["enabled"].(bool); enabled {
			title, _ := item["title"].(map[string]interface{})
			hasTitle := false
			for _, raw := range title {
				text, _ := raw.(string)
				hasTitle = hasTitle || text != ""
			}
			if link == "" || !hasTitle {
				return &SettingFieldError{Field: "needtoken_resources"}
			}
		}
		if timestamp, _ := item["updated_at"].(string); timestamp != "" {
			if _, err := time.Parse(time.RFC3339, timestamp); err != nil {
				return &SettingFieldError{Field: "needtoken_resources"}
			}
		}
	}
	return nil
}

func publicNeedtokenSupport(raw interface{}) map[string]interface{} {
	normalized := normalizeNeedtokenSupport(raw)
	for _, field := range []string{"contact_url", "wecom_qr", "qq_qr"} {
		if !isNeedtokenPublicURL(normalized[field].(string), field != "contact_url") {
			normalized[field] = ""
		}
	}
	if email := normalized["business_email"].(string); email != "" {
		address, err := mail.ParseAddress(email)
		if err != nil || address.Address != email || len(email) > 254 {
			normalized["business_email"] = ""
		}
	}
	return normalized
}

func publicNeedtokenResources(raw interface{}) map[string]interface{} {
	normalized := normalizeNeedtokenResources(raw)
	result := make([]interface{}, 0)
	for _, rawItem := range normalized["apple_ids"].([]interface{}) {
		item := rawItem.(map[string]interface{})
		link := item["url"].(string)
		if item["enabled"] == true && link != "" && isNeedtokenPublicURL(link, false) && validateNeedtokenSite(jsonmap.JSON{"needtoken_resources": map[string]interface{}{"apple_ids": []interface{}{item}}}) == nil {
			result = append(result, item)
		}
	}
	return map[string]interface{}{"apple_ids": result}
}

// Display pricing never rewrites a SKU amount or the order's settlement currency.
// Store exact decimal strings so a configured rate cannot become a binary float.
var needtokenRatePattern = regexp.MustCompile(`^[0-9]{1,4}(?:\.[0-9]{1,6})?$`)

func validNeedtokenRate(rate string) bool {
	if !needtokenRatePattern.MatchString(rate) {
		return false
	}
	value, ok := new(big.Rat).SetString(rate)
	return ok && value.Sign() > 0 && value.Cmp(big.NewRat(1000, 1)) <= 0
}

func needtokenDefaultDisplayCurrency(settlement string) string {
	if settlement == "USD" {
		return "USD"
	}
	return "CNY"
}

func normalizeNeedtokenPricing(raw interface{}, settlement string) map[string]interface{} {
	value, _ := raw.(map[string]interface{})
	currency := needtokenDefaultDisplayCurrency(settlement)
	if rawCurrency, exists := value["default_display_currency"]; exists {
		currency = strings.ToUpper(normalizeSettingText(rawCurrency))
	}
	rate := normalizeSettingText(value["usd_cny_rate"])
	if rawRate, exists := value["usd_cny_rate"]; exists && rawRate != nil {
		switch number := rawRate.(type) {
		case string:
		case float64:
			rate = strconv.FormatFloat(number, 'f', -1, 64)
		case int:
			rate = strconv.Itoa(number)
		case json.Number:
			rate = number.String()
		default:
			rate = "invalid"
		}
	}
	if validNeedtokenRate(rate) {
		parts := strings.SplitN(rate, ".", 2)
		integer := strings.TrimLeft(parts[0], "0")
		if integer == "" {
			integer = "0"
		}
		rate = integer
		if len(parts) == 2 {
			if fraction := strings.TrimRight(parts[1], "0"); fraction != "" {
				rate += "." + fraction
			}
		}
	}
	return map[string]interface{}{
		"default_display_currency": currency,
		"usd_cny_rate":             rate,
		"rate_updated_at":          normalizeSettingText(value["rate_updated_at"]),
	}
}

func validateNeedtokenPricing(value jsonmap.JSON) error {
	pricing, ok := value["needtoken_pricing"].(map[string]interface{})
	if !ok {
		return nil
	}
	currency, _ := pricing["default_display_currency"].(string)
	rate, _ := pricing["usd_cny_rate"].(string)
	if currency != "CNY" && currency != "USD" {
		return &SettingFieldError{Field: "needtoken_pricing"}
	}
	if rate != "" && !validNeedtokenRate(rate) {
		return &SettingFieldError{Field: "needtoken_pricing"}
	}
	settlement := normalizeSiteCurrency(value[constants.SettingFieldSiteCurrency])
	if (settlement == "CNY" || settlement == "USD") && currency != settlement && rate == "" {
		return &SettingFieldError{Field: "needtoken_pricing"}
	}
	if timestamp, _ := pricing["rate_updated_at"].(string); timestamp != "" {
		if _, err := time.Parse(time.RFC3339, timestamp); err != nil {
			return &SettingFieldError{Field: "needtoken_pricing"}
		}
	}
	return nil
}

func publicNeedtokenPricing(raw interface{}, settlement string) map[string]interface{} {
	normalized := normalizeNeedtokenPricing(raw, settlement)
	if !validNeedtokenRate(normalized["usd_cny_rate"].(string)) {
		normalized["usd_cny_rate"] = ""
		normalized["rate_updated_at"] = ""
		normalized["default_display_currency"] = needtokenDefaultDisplayCurrency(settlement)
	}
	if currency := normalized["default_display_currency"]; currency != "CNY" && currency != "USD" {
		normalized["default_display_currency"] = needtokenDefaultDisplayCurrency(settlement)
	}
	if timestamp := normalized["rate_updated_at"].(string); timestamp != "" {
		if _, err := time.Parse(time.RFC3339, timestamp); err != nil {
			normalized["rate_updated_at"] = ""
		}
	}
	return normalized
}

const (
	HomePaymentBadgesModeFiatCardsOnly = "fiat_cards_only"
	HomePaymentBadgesModeAll           = "all"
	HomePaymentBadgesModeHidden        = "hidden"

	NeedtokenFooterCopyrightMaxRunes   = 200
	NeedtokenFooterLegalEntityMaxRunes = 300
	NeedtokenFooterLegalEntityMaxLines = 2
)

func isValidHomePaymentBadgesMode(mode string) bool {
	switch mode {
	case HomePaymentBadgesModeFiatCardsOnly, HomePaymentBadgesModeAll, HomePaymentBadgesModeHidden:
		return true
	default:
		return false
	}
}

func isSupportedNeedtokenDisplayLocale(locale string) bool {
	for _, supported := range settingSupportedLanguages {
		if locale == supported {
			return true
		}
	}
	return false
}

func emptyNeedtokenDisplayLocalized() map[string]interface{} {
	result := make(map[string]interface{}, len(settingSupportedLanguages))
	for _, lang := range settingSupportedLanguages {
		result[lang] = ""
	}
	return result
}

func sanitizeNeedtokenFooterCopyrightText(text string) (string, bool) {
	var builder strings.Builder
	builder.Grow(len(text))
	inFoldedWhitespace := false
	for _, r := range text {
		if r == '\r' || r == '\n' || r == '\t' {
			if !inFoldedWhitespace {
				builder.WriteByte(' ')
				inFoldedWhitespace = true
			}
			continue
		}
		if unicode.IsControl(r) {
			return "", false
		}
		inFoldedWhitespace = false
		builder.WriteRune(r)
	}
	cleaned := strings.TrimSpace(builder.String())
	if utf8.RuneCountInString(cleaned) > NeedtokenFooterCopyrightMaxRunes {
		return "", false
	}
	return cleaned, true
}

func sanitizeNeedtokenFooterLegalEntityText(text string) (string, bool) {
	unified := strings.ReplaceAll(text, "\r\n", "\n")
	unified = strings.ReplaceAll(unified, "\r", "\n")
	for _, r := range unified {
		if unicode.IsControl(r) && r != '\n' {
			return "", false
		}
	}
	rawLines := strings.Split(unified, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, rawLine := range rawLines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) > NeedtokenFooterLegalEntityMaxLines {
		return "", false
	}
	cleaned := strings.Join(lines, "\n")
	if utf8.RuneCountInString(cleaned) > NeedtokenFooterLegalEntityMaxRunes {
		return "", false
	}
	return cleaned, true
}

func normalizeNeedtokenDisplayLocalized(raw interface{}, sanitize func(string) (string, bool)) (map[string]interface{}, bool) {
	result := emptyNeedtokenDisplayLocalized()
	switch value := raw.(type) {
	case map[string]interface{}:
		for lang, rawText := range value {
			if !isSupportedNeedtokenDisplayLocale(lang) {
				return nil, false
			}
			text, ok := rawText.(string)
			if !ok {
				return nil, false
			}
			cleaned, valid := sanitize(text)
			if !valid {
				return nil, false
			}
			result[lang] = cleaned
		}
		return result, true
	case map[string]string:
		for lang, text := range value {
			if !isSupportedNeedtokenDisplayLocale(lang) {
				return nil, false
			}
			cleaned, valid := sanitize(text)
			if !valid {
				return nil, false
			}
			result[lang] = cleaned
		}
		return result, true
	default:
		return nil, false
	}
}

func publicNeedtokenDisplayLocalized(raw interface{}, sanitize func(string) (string, bool)) map[string]interface{} {
	result := emptyNeedtokenDisplayLocalized()
	switch value := raw.(type) {
	case map[string]interface{}:
		for _, lang := range settingSupportedLanguages {
			text, ok := value[lang].(string)
			if !ok {
				continue
			}
			if cleaned, valid := sanitize(text); valid {
				result[lang] = cleaned
			}
		}
	case map[string]string:
		for _, lang := range settingSupportedLanguages {
			if cleaned, valid := sanitize(value[lang]); valid {
				result[lang] = cleaned
			}
		}
	}
	return result
}

func normalizeNeedtokenDisplay(raw interface{}) map[string]interface{} {
	mode := HomePaymentBadgesModeFiatCardsOnly
	var footerCopyright interface{} = emptyNeedtokenDisplayLocalized()
	var footerLegalEntity interface{} = emptyNeedtokenDisplayLocalized()

	if raw != nil {
		value, ok := raw.(map[string]interface{})
		if !ok {
			mode = "invalid"
		} else {
			if rawMode, exists := value["home_payment_badges_mode"]; exists {
				if text, ok := rawMode.(string); ok {
					mode = strings.ToLower(strings.TrimSpace(text))
				} else {
					mode = "invalid"
				}
			}
			if rawCopyright, exists := value["footer_copyright"]; exists {
				if normalized, ok := normalizeNeedtokenDisplayLocalized(rawCopyright, sanitizeNeedtokenFooterCopyrightText); ok {
					footerCopyright = normalized
				} else {
					footerCopyright = "invalid"
				}
			}
			if rawLegalEntity, exists := value["footer_legal_entity"]; exists {
				if normalized, ok := normalizeNeedtokenDisplayLocalized(rawLegalEntity, sanitizeNeedtokenFooterLegalEntityText); ok {
					footerLegalEntity = normalized
				} else {
					footerLegalEntity = "invalid"
				}
			}
		}
	}
	return map[string]interface{}{
		"home_payment_badges_mode": mode,
		"footer_copyright":         footerCopyright,
		"footer_legal_entity":      footerLegalEntity,
	}
}

func validateNeedtokenDisplay(value jsonmap.JSON) error {
	raw, exists := value["needtoken_display"]
	if !exists || raw == nil {
		return nil
	}
	display, ok := raw.(map[string]interface{})
	if !ok {
		return &SettingFieldError{Field: "needtoken_display"}
	}
	mode, _ := display["home_payment_badges_mode"].(string)
	if !isValidHomePaymentBadgesMode(mode) {
		return &SettingFieldError{Field: "needtoken_display"}
	}
	if rawCopyright, exists := display["footer_copyright"]; exists {
		if _, ok := normalizeNeedtokenDisplayLocalized(rawCopyright, sanitizeNeedtokenFooterCopyrightText); !ok {
			return &SettingFieldError{Field: "needtoken_display"}
		}
	}
	if rawLegalEntity, exists := display["footer_legal_entity"]; exists {
		if _, ok := normalizeNeedtokenDisplayLocalized(rawLegalEntity, sanitizeNeedtokenFooterLegalEntityText); !ok {
			return &SettingFieldError{Field: "needtoken_display"}
		}
	}
	return nil
}

func publicNeedtokenDisplay(raw interface{}) map[string]interface{} {
	mode := HomePaymentBadgesModeFiatCardsOnly
	var rawCopyright interface{}
	var rawLegalEntity interface{}
	if value, ok := raw.(map[string]interface{}); ok {
		if text, ok := value["home_payment_badges_mode"].(string); ok {
			candidate := strings.ToLower(strings.TrimSpace(text))
			if isValidHomePaymentBadgesMode(candidate) {
				mode = candidate
			}
		}
		rawCopyright = value["footer_copyright"]
		rawLegalEntity = value["footer_legal_entity"]
	}
	return map[string]interface{}{
		"home_payment_badges_mode": mode,
		"footer_copyright":         publicNeedtokenDisplayLocalized(rawCopyright, sanitizeNeedtokenFooterCopyrightText),
		"footer_legal_entity":      publicNeedtokenDisplayLocalized(rawLegalEntity, sanitizeNeedtokenFooterLegalEntityText),
	}
}

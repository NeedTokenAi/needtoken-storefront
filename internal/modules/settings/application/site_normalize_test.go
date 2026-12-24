package settingsapp

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"

	settingscontract "github.com/dujiao-next/internal/modules/settings/contract"
)

func TestUpdateOrderSettingNormalized(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	result, err := svc.Update(constants.SettingKeyOrderConfig, map[string]interface{}{
		constants.SettingFieldPaymentExpireMinutes: "20000",
		"extra": "keep",
	})
	if err != nil {
		t.Fatalf("update order config failed: %v", err)
	}

	minutes, err := parseSettingInt(result[constants.SettingFieldPaymentExpireMinutes])
	if err != nil {
		t.Fatalf("parse payment_expire_minutes failed: %v", err)
	}
	if minutes != 10080 {
		t.Fatalf("unexpected payment_expire_minutes, expected 10080 got %d", minutes)
	}
	if _, ok := result["extra"]; ok {
		t.Fatalf("unexpected extra field kept in normalized order config: %v", result["extra"])
	}
}

func TestUpdateCallbackRoutesSettingIncludesDujiaoPayWebhook(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	result, err := svc.Update(constants.SettingKeyCallbackRoutesConfig, map[string]interface{}{
		constants.SettingFieldPaymentCallback:  " /api/custom/payment ",
		constants.SettingFieldDujiaoPayWebhook: " /api/custom/dujiaopay?ignored=1 ",
		constants.SettingFieldPaypalWebhook:    " /api/custom/paypal/ ",
		constants.SettingFieldStripeWebhook:    " /api/custom/paypal ",
		constants.SettingFieldUpstreamCallback: " /api/v1/upstream/custom ",
		"unexpected_field_should_be_dropped":   "/api/custom/extra",
	})
	if err != nil {
		t.Fatalf("update callback routes failed: %v", err)
	}

	if result[constants.SettingFieldPaymentCallback] != "/api/custom/payment" {
		t.Fatalf("payment_callback = %v", result[constants.SettingFieldPaymentCallback])
	}
	if result[constants.SettingFieldDujiaoPayWebhook] != "/api/custom/dujiaopay" {
		t.Fatalf("dujiaopay_webhook = %v", result[constants.SettingFieldDujiaoPayWebhook])
	}
	if result[constants.SettingFieldPaypalWebhook] != "/api/custom/paypal" {
		t.Fatalf("paypal_webhook = %v", result[constants.SettingFieldPaypalWebhook])
	}
	if result[constants.SettingFieldStripeWebhook] != "" {
		t.Fatalf("duplicate stripe_webhook should be cleared, got %v", result[constants.SettingFieldStripeWebhook])
	}
	if _, ok := result["unexpected_field_should_be_dropped"]; ok {
		t.Fatalf("unexpected field kept in callback route setting")
	}
}

func TestGetSiteBrand(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	repo.store[constants.SettingKeySiteConfig] = map[string]interface{}{
		"brand": map[string]interface{}{
			"site_name": "  Demo Shop  ",
			"site_url":  "  https://example.com/path/  ",
		},
	}
	brand, err := svc.GetSiteBrand()
	if err != nil {
		t.Fatalf("get site brand failed: %v", err)
	}
	if brand.SiteName != "Demo Shop" {
		t.Fatalf("unexpected site name: %q", brand.SiteName)
	}
	if brand.SiteURL != "https://example.com/path" {
		t.Fatalf("unexpected site url: %q", brand.SiteURL)
	}

	repo.store[constants.SettingKeySiteConfig] = map[string]interface{}{
		"brand": map[string]interface{}{},
	}
	brand, err = svc.GetSiteBrand()
	if err != nil {
		t.Fatalf("get site brand with missing field failed: %v", err)
	}
	if brand.SiteName != "" || brand.SiteURL != "" {
		t.Fatalf("expected empty site brand, got %+v", brand)
	}
}

func TestUpdateSiteSettingNormalized(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	result, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"brand": map[string]interface{}{
			"site_name": 123,
			"site_url":  "  https://example.com/path/  ",
			"site_icon": "  /uploads/site/icon.png  ",
			"site_logo": "  /uploads/site/logo.png  ",
		},
		"contact": map[string]interface{}{
			"telegram": "  https://t.me/demo  ",
			"whatsapp": 123,
		},
		"seo": map[string]interface{}{
			"title": map[string]interface{}{
				"zh-CN": "  标题  ",
				"en-US": "  Title  ",
			},
		},
		"about": map[string]interface{}{
			"hero": map[string]interface{}{
				"title": map[string]interface{}{
					"zh-CN": "  关于我们  ",
					"en-US": "  About Us  ",
				},
				"subtitle": map[string]interface{}{
					"zh-CN": "  欢迎来到独角工作室  ",
				},
			},
			"introduction": map[string]interface{}{
				"zh-CN": "  我们致力于为用户提供可靠服务  ",
				"zh-TW": 123,
			},
			"services": map[string]interface{}{
				"title": map[string]interface{}{
					"zh-CN": "  我们的服务  ",
				},
				"items": []interface{}{
					map[string]interface{}{
						"zh-CN": "  服务项一  ",
						"en-US": "  Service One  ",
					},
					map[string]interface{}{
						"zh-CN": "",
						"zh-TW": "",
						"en-US": "",
					},
					"invalid",
				},
			},
			"contact": map[string]interface{}{
				"title": map[string]interface{}{
					"zh-CN": "  联系我们  ",
				},
				"text": map[string]interface{}{
					"zh-CN": "  通过以下方式联系我们  ",
					"en-US": "  Contact us via channels below  ",
				},
			},
		},
		"scripts": []interface{}{
			map[string]interface{}{
				"name":     "  Google Analytics  ",
				"enabled":  "true",
				"position": "head",
				"code":     "  window.dataLayer = window.dataLayer || [];  ",
			},
			map[string]interface{}{
				"name":     "Footer Tracker",
				"enabled":  1,
				"position": "body_end",
				"code":     "window.__footerTracker = true;",
			},
			map[string]interface{}{
				"name":     "Fallback Position",
				"enabled":  false,
				"position": "invalid",
				"code":     "console.log('fallback');",
			},
			map[string]interface{}{
				"name":     "Skip Empty",
				"enabled":  true,
				"position": "head",
				"code":     "   ",
			},
			"invalid",
		},
		"languages": []interface{}{" zh-CN ", "en-US", "", "en-US"},
		"currency":  "usdx",
	})
	if err != nil {
		t.Fatalf("update site config failed: %v", err)
	}

	brand, ok := result["brand"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid brand payload type: %T", result["brand"])
	}
	if brand["site_name"] != "" {
		t.Fatalf("unexpected brand.site_name: %v", brand["site_name"])
	}
	if brand["site_url"] != "https://example.com/path" {
		t.Fatalf("unexpected brand.site_url: %v", brand["site_url"])
	}
	if brand["site_icon"] != "/uploads/site/icon.png" {
		t.Fatalf("unexpected brand.site_icon: %v", brand["site_icon"])
	}
	if brand["site_logo"] != "/uploads/site/logo.png" {
		t.Fatalf("unexpected brand.site_logo: %v", brand["site_logo"])
	}

	config, err := svc.GetConfig(map[string]interface{}{})
	if err != nil {
		t.Fatalf("get site config after update failed: %v", err)
	}
	storedBrand, ok := config["brand"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid stored brand payload type: %T", config["brand"])
	}
	if storedBrand["site_logo"] != "/uploads/site/logo.png" {
		t.Fatalf("stored brand.site_logo was lost: %v", storedBrand["site_logo"])
	}

	contact, ok := result["contact"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid contact payload type: %T", result["contact"])
	}
	if contact["telegram"] != "https://t.me/demo" {
		t.Fatalf("unexpected telegram: %v", contact["telegram"])
	}
	if contact["whatsapp"] != "" {
		t.Fatalf("unexpected whatsapp: %v", contact["whatsapp"])
	}

	seo, ok := result["seo"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid seo payload type: %T", result["seo"])
	}
	title, ok := seo["title"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid seo.title payload type: %T", seo["title"])
	}
	if title["zh-CN"] != "标题" {
		t.Fatalf("unexpected seo.title.zh-CN: %v", title["zh-CN"])
	}
	if title["en-US"] != "Title" {
		t.Fatalf("unexpected seo.title.en-US: %v", title["en-US"])
	}
	if title["zh-TW"] != "" {
		t.Fatalf("unexpected seo.title.zh-TW: %v", title["zh-TW"])
	}

	legal, ok := result["legal"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid legal payload type: %T", result["legal"])
	}
	privacy, ok := legal["privacy"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid legal.privacy payload type: %T", legal["privacy"])
	}
	if privacy["zh-CN"] != "" || privacy["zh-TW"] != "" || privacy["en-US"] != "" {
		t.Fatalf("unexpected legal.privacy payload: %+v", privacy)
	}

	about, ok := result["about"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about payload type: %T", result["about"])
	}

	hero, ok := about["hero"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.hero payload type: %T", about["hero"])
	}
	heroTitle, ok := hero["title"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.hero.title payload type: %T", hero["title"])
	}
	if heroTitle["zh-CN"] != "关于我们" || heroTitle["en-US"] != "About Us" || heroTitle["zh-TW"] != "" {
		t.Fatalf("unexpected about.hero.title payload: %+v", heroTitle)
	}

	introduction, ok := about["introduction"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.introduction payload type: %T", about["introduction"])
	}
	if introduction["zh-CN"] != "我们致力于为用户提供可靠服务" || introduction["zh-TW"] != "" {
		t.Fatalf("unexpected about.introduction payload: %+v", introduction)
	}

	services, ok := about["services"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.services payload type: %T", about["services"])
	}
	serviceItems, ok := services["items"].([]interface{})
	if !ok {
		t.Fatalf("invalid about.services.items payload type: %T", services["items"])
	}
	if len(serviceItems) != 1 {
		t.Fatalf("unexpected about.services.items size: %d", len(serviceItems))
	}
	serviceItem, ok := serviceItems[0].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.services.items[0] payload type: %T", serviceItems[0])
	}
	if serviceItem["zh-CN"] != "服务项一" || serviceItem["en-US"] != "Service One" || serviceItem["zh-TW"] != "" {
		t.Fatalf("unexpected about.services.items[0] payload: %+v", serviceItem)
	}

	aboutContact, ok := about["contact"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.contact payload type: %T", about["contact"])
	}
	contactText, ok := aboutContact["text"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.contact.text payload type: %T", aboutContact["text"])
	}
	if contactText["zh-CN"] != "通过以下方式联系我们" || contactText["en-US"] != "Contact us via channels below" {
		t.Fatalf("unexpected about.contact.text payload: %+v", contactText)
	}

	languages, ok := result["languages"].([]string)
	if !ok {
		t.Fatalf("invalid languages payload type: %T", result["languages"])
	}
	if len(languages) != 2 || languages[0] != "zh-CN" || languages[1] != "en-US" {
		t.Fatalf("unexpected languages: %+v", languages)
	}
	currency, ok := result[constants.SettingFieldSiteCurrency].(string)
	if !ok {
		t.Fatalf("invalid currency payload type: %T", result[constants.SettingFieldSiteCurrency])
	}
	if currency != constants.SiteCurrencyDefault {
		t.Fatalf("unexpected currency: %s", currency)
	}

	scripts, ok := result["scripts"].([]interface{})
	if !ok {
		t.Fatalf("invalid scripts payload type: %T", result["scripts"])
	}
	if len(scripts) != 3 {
		t.Fatalf("unexpected scripts size: %d", len(scripts))
	}
	firstScript, ok := scripts[0].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid scripts[0] payload type: %T", scripts[0])
	}
	if firstScript["name"] != "Google Analytics" || firstScript["enabled"] != true || firstScript["position"] != "head" || firstScript["code"] != "window.dataLayer = window.dataLayer || [];" {
		t.Fatalf("unexpected scripts[0]: %+v", firstScript)
	}
	secondScript, ok := scripts[1].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid scripts[1] payload type: %T", scripts[1])
	}
	if secondScript["position"] != "body_end" || secondScript["enabled"] != true {
		t.Fatalf("unexpected scripts[1]: %+v", secondScript)
	}
	thirdScript, ok := scripts[2].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid scripts[2] payload type: %T", scripts[2])
	}
	if thirdScript["position"] != "head" || thirdScript["enabled"] != false {
		t.Fatalf("unexpected scripts[2]: %+v", thirdScript)
	}
}

func TestUpdateSiteSettingNormalizedDefaultAbout(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	result, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{})
	if err != nil {
		t.Fatalf("update site config failed: %v", err)
	}

	brand, ok := result["brand"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid brand payload type: %T", result["brand"])
	}
	if brand["site_name"] != "" {
		t.Fatalf("unexpected default brand payload: %+v", brand)
	}
	if brand["site_url"] != "" {
		t.Fatalf("unexpected default brand payload: %+v", brand)
	}
	if brand["site_icon"] != "" {
		t.Fatalf("unexpected default brand payload: %+v", brand)
	}
	if brand["site_logo"] != "" {
		t.Fatalf("unexpected default brand payload: %+v", brand)
	}
	scripts, ok := result["scripts"].([]interface{})
	if !ok {
		t.Fatalf("invalid scripts payload type: %T", result["scripts"])
	}
	if len(scripts) != 0 {
		t.Fatalf("unexpected default scripts payload: %+v", scripts)
	}
	if result[constants.SettingFieldSiteCurrency] != constants.SiteCurrencyDefault {
		t.Fatalf("unexpected default currency: %v", result[constants.SettingFieldSiteCurrency])
	}

	about, ok := result["about"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about payload type: %T", result["about"])
	}

	hero, ok := about["hero"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.hero payload type: %T", about["hero"])
	}
	heroTitle, ok := hero["title"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.hero.title payload type: %T", hero["title"])
	}
	if heroTitle["zh-CN"] != "" || heroTitle["zh-TW"] != "" || heroTitle["en-US"] != "" {
		t.Fatalf("unexpected default about.hero.title: %+v", heroTitle)
	}

	services, ok := about["services"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid about.services payload type: %T", about["services"])
	}
	serviceItems, ok := services["items"].([]interface{})
	if !ok {
		t.Fatalf("invalid about.services.items payload type: %T", services["items"])
	}
	if len(serviceItems) != 0 {
		t.Fatalf("unexpected default about.services.items size: %d", len(serviceItems))
	}
}

func TestUpdateSiteSettingNormalizedCurrency(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	result, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"currency": " usd ",
	})
	if err != nil {
		t.Fatalf("update site config failed: %v", err)
	}
	if result[constants.SettingFieldSiteCurrency] != "USD" {
		t.Fatalf("unexpected normalized currency: %v", result[constants.SettingFieldSiteCurrency])
	}
}

func TestUpdateOrderRefundSettingNormalized(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	result, err := svc.Update(constants.SettingKeyOrderConfig, map[string]interface{}{
		OrderConfigFieldMaxRefundDays: "0",
	})
	if err != nil {
		t.Fatalf("update order refund config failed: %v", err)
	}
	maxDays, err := parseSettingInt(result[OrderConfigFieldMaxRefundDays])
	if err != nil {
		t.Fatalf("parse normalized max_refund_days failed: %v", err)
	}
	if maxDays != 0 {
		t.Fatalf("unexpected normalized max_refund_days: %v", result[OrderConfigFieldMaxRefundDays])
	}

	result, err = svc.Update(constants.SettingKeyOrderConfig, map[string]interface{}{
		OrderConfigFieldMaxRefundDays: "-1",
	})
	if err != nil {
		t.Fatalf("update order refund config failed: %v", err)
	}
	maxDays, err = parseSettingInt(result[OrderConfigFieldMaxRefundDays])
	if err != nil {
		t.Fatalf("parse normalized max_refund_days failed: %v", err)
	}
	if maxDays != DefaultOrderRefundConfig().MaxRefundDays {
		t.Fatalf("unexpected normalized max_refund_days for negative value: %v", result[OrderConfigFieldMaxRefundDays])
	}

	result, err = svc.Update(constants.SettingKeyOrderConfig, map[string]interface{}{
		OrderConfigFieldMaxRefundDays: "5000",
	})
	if err != nil {
		t.Fatalf("update order refund config failed: %v", err)
	}
	maxDays, err = parseSettingInt(result[OrderConfigFieldMaxRefundDays])
	if err != nil {
		t.Fatalf("parse normalized max_refund_days failed: %v", err)
	}
	if maxDays != NormalizeOrderRefundConfig(settingscontract.OrderRefundConfig{MaxRefundDays: 5000}).MaxRefundDays {
		t.Fatalf("unexpected clamped max_refund_days: %v", result[OrderConfigFieldMaxRefundDays])
	}
}

func TestGetOrderRefundConfig(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	cfg, err := svc.GetOrderRefundConfig()
	if err != nil {
		t.Fatalf("get order refund config failed: %v", err)
	}
	if cfg.MaxRefundDays != DefaultOrderRefundConfig().MaxRefundDays {
		t.Fatalf("unexpected default max refund days: %d", cfg.MaxRefundDays)
	}

	repo.store[constants.SettingKeyOrderConfig] = map[string]interface{}{
		OrderConfigFieldMaxRefundDays: 45,
	}
	cfg, err = svc.GetOrderRefundConfig()
	if err != nil {
		t.Fatalf("get order refund config failed: %v", err)
	}
	if cfg.MaxRefundDays != 45 {
		t.Fatalf("unexpected max refund days: %d", cfg.MaxRefundDays)
	}
}

func TestGetOrderRefundConfigFallsBackToConfigOrder(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo, config.OrderConfig{
		MaxRefundDays: 7,
	})

	cfg, err := svc.GetOrderRefundConfig()
	if err != nil {
		t.Fatalf("get order refund config failed: %v", err)
	}
	if cfg.MaxRefundDays != 7 {
		t.Fatalf("unexpected max refund days fallback from config order: %d", cfg.MaxRefundDays)
	}
}

func TestGetOrderRefundConfigFallsBackToConfigOrderUnlimited(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo, config.OrderConfig{
		MaxRefundDays: 0,
	})

	cfg, err := svc.GetOrderRefundConfig()
	if err != nil {
		t.Fatalf("get order refund config failed: %v", err)
	}
	if cfg.MaxRefundDays != 0 {
		t.Fatalf("unexpected unlimited max refund days fallback from config order: %d", cfg.MaxRefundDays)
	}
}

func TestGetOrderConfigFallsBackToConfigWhenMissing(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	cfg, err := svc.GetOrderConfig(config.OrderConfig{
		PaymentExpireMinutes: 19,
	})
	if err != nil {
		t.Fatalf("get order config failed: %v", err)
	}
	if cfg.PaymentExpireMinutes != 19 {
		t.Fatalf("unexpected fallback payment_expire_minutes: %d", cfg.PaymentExpireMinutes)
	}
	if cfg.MaxRefundDays != DefaultOrderConfig().MaxRefundDays {
		t.Fatalf("unexpected default max_refund_days: %d", cfg.MaxRefundDays)
	}
}

func TestRegistrationSettingNormalizesEmailDomainAllowlist(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	result, err := svc.Update(constants.SettingKeyRegistrationConfig, map[string]interface{}{
		constants.SettingFieldRegistrationEnabled:         true,
		constants.SettingFieldEmailVerificationEnabled:    false,
		constants.SettingFieldEmailDomainAllowlistEnabled: "true",
		constants.SettingFieldAllowedEmailDomains:         []interface{}{" @QQ.COM ", "gmail.com", "qq.com", "bad-domain", "mail.163.com"},
	})
	if err != nil {
		t.Fatalf("update registration config failed: %v", err)
	}
	if result[constants.SettingFieldRegistrationEnabled] != true {
		t.Fatalf("registration_enabled should remain true")
	}
	if result[constants.SettingFieldEmailVerificationEnabled] != false {
		t.Fatalf("email_verification_enabled should remain false")
	}
	if result[constants.SettingFieldEmailDomainAllowlistEnabled] != true {
		t.Fatalf("email_domain_allowlist_enabled should be true")
	}
	domains, ok := result[constants.SettingFieldAllowedEmailDomains].([]string)
	if !ok {
		t.Fatalf("allowed_email_domains type = %T", result[constants.SettingFieldAllowedEmailDomains])
	}
	want := []string{"qq.com", "gmail.com", "mail.163.com"}
	if !reflect.DeepEqual(domains, want) {
		t.Fatalf("allowed domains = %#v, want %#v", domains, want)
	}
}

func TestRegistrationEmailDomainPolicyAndChecker(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)
	if _, err := svc.Update(constants.SettingKeyRegistrationConfig, map[string]interface{}{
		constants.SettingFieldEmailDomainAllowlistEnabled: true,
		constants.SettingFieldAllowedEmailDomains:         "QQ.COM\ngmail.com, 163.com",
	}); err != nil {
		t.Fatalf("update registration config failed: %v", err)
	}

	policy, err := svc.GetRegistrationEmailDomainPolicy()
	if err != nil {
		t.Fatalf("get policy failed: %v", err)
	}
	if !policy.Enabled {
		t.Fatalf("policy should be enabled")
	}
	if !reflect.DeepEqual(policy.AllowedDomains, []string{"qq.com", "gmail.com", "163.com"}) {
		t.Fatalf("domains = %#v", policy.AllowedDomains)
	}
	if err := CheckRegistrationEmailDomainAllowed("buyer@qq.com", policy); err != nil {
		t.Fatalf("qq.com should be allowed: %v", err)
	}
	if err := CheckRegistrationEmailDomainAllowed("buyer@mail.qq.com", policy); !errors.Is(err, ErrEmailDomainNotAllowed) {
		t.Fatalf("mail.qq.com should be rejected, got %v", err)
	}
	if err := CheckRegistrationEmailDomainAllowed("buyer@evilqq.com", policy); !errors.Is(err, ErrEmailDomainNotAllowed) {
		t.Fatalf("evilqq.com should be rejected, got %v", err)
	}
	if err := CheckRegistrationEmailDomainAllowed("not-an-email", policy); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("invalid email should be rejected, got %v", err)
	}
	if err := CheckRegistrationEmailDomainAllowed("Buyer <buyer@qq.com>", policy); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("display-name email should be rejected as invalid, got %v", err)
	}
	if err := CheckRegistrationEmailDomainAllowed("buyer@qq.com", RegistrationEmailDomainPolicy{Enabled: false}); err != nil {
		t.Fatalf("disabled policy should allow valid email: %v", err)
	}
	if err := CheckRegistrationEmailDomainAllowed("not-an-email", RegistrationEmailDomainPolicy{Enabled: false}); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("disabled policy should reject invalid email, got %v", err)
	}
	if err := CheckRegistrationEmailDomainAllowed("buyer@qq.com", RegistrationEmailDomainPolicy{Enabled: true}); !errors.Is(err, ErrEmailDomainNotAllowed) {
		t.Fatalf("enabled policy with empty allowlist should reject valid email, got %v", err)
	}
	if err := CheckRegistrationEmailDomainAllowed("buyer@qq.com", RegistrationEmailDomainPolicy{
		Enabled:        true,
		AllowedDomains: []string{"QQ.COM"},
	}); err != nil {
		t.Fatalf("checker should normalize policy allowed domains defensively: %v", err)
	}
}

func TestUpdateSiteSettingNormalizedScriptsLimit(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	scripts := make([]interface{}, 0, 25)
	for i := 0; i < 25; i++ {
		scripts = append(scripts, map[string]interface{}{
			"name":     "script",
			"enabled":  true,
			"position": "head",
			"code":     "console.log('ok');",
		})
	}

	result, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"scripts": scripts,
	})
	if err != nil {
		t.Fatalf("update site config failed: %v", err)
	}

	normalizedScripts, ok := result["scripts"].([]interface{})
	if !ok {
		t.Fatalf("invalid scripts payload type: %T", result["scripts"])
	}
	if len(normalizedScripts) != settingSiteScriptsMaxCount {
		t.Fatalf("unexpected scripts size: %d", len(normalizedScripts))
	}
}

func TestUpdateTelegramAuthSettingNormalized(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	result, err := svc.Update(constants.SettingKeyTelegramAuthConfig, map[string]interface{}{
		"enabled":              true,
		"bot_username":         " @demo_bot ",
		"bot_token":            " token-abc ",
		"mini_app_url":         " https://example.com/mini-app ",
		"login_expire_seconds": -10,
		"replay_ttl_seconds":   1,
	})
	if err != nil {
		t.Fatalf("update telegram auth config failed: %v", err)
	}

	if result["bot_username"] != "demo_bot" {
		t.Fatalf("unexpected bot_username: %v", result["bot_username"])
	}
	if result["bot_token"] != "token-abc" {
		t.Fatalf("unexpected bot_token: %v", result["bot_token"])
	}
	if result["mini_app_url"] != "https://example.com/mini-app" {
		t.Fatalf("unexpected mini_app_url: %v", result["mini_app_url"])
	}
	if result["login_expire_seconds"] != 300 {
		t.Fatalf("unexpected login_expire_seconds: %v", result["login_expire_seconds"])
	}
	if result["replay_ttl_seconds"] != 60 {
		t.Fatalf("unexpected replay_ttl_seconds: %v", result["replay_ttl_seconds"])
	}
}

func TestUpdateSiteSettingValidatesContactLinks(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	cases := []struct {
		contact map[string]interface{}
		field   string
	}{
		{map[string]interface{}{"whatsapp": "https://example.com/logo.png"}, "contact_whatsapp"},
		{map[string]interface{}{"telegram": "javascript:alert(1)"}, "contact_telegram"},
	}
	for _, tc := range cases {
		_, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{"contact": tc.contact})
		var fieldErr *SettingFieldError
		if !errors.As(err, &fieldErr) || fieldErr.Field != tc.field {
			t.Fatalf("contact %v: expected field error %s, got %v", tc.contact, tc.field, err)
		}
	}
	if _, ok := repo.store[constants.SettingKeySiteConfig]; ok {
		t.Fatalf("invalid site config must not be persisted")
	}

	if _, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"contact": map[string]interface{}{"telegram": "https://t.me/shop", "whatsapp": "https://wa.me/1234567890"},
	}); err != nil {
		t.Fatalf("valid contact links rejected: %v", err)
	}
	if _, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{"contact": map[string]interface{}{}}); err != nil {
		t.Fatalf("empty contact links rejected: %v", err)
	}
}

func TestNormalizeStorefrontTemplate(t *testing.T) {
	cases := []struct {
		raw  interface{}
		want string
	}{
		{raw: nil, want: constants.StorefrontTemplateClassic},
		{raw: "", want: constants.StorefrontTemplateClassic},
		{raw: "classic", want: constants.StorefrontTemplateClassic},
		{raw: "vault", want: constants.StorefrontTemplateVault},
		{raw: "  vault  ", want: constants.StorefrontTemplateVault},
		{raw: " needtoken ", want: constants.StorefrontTemplateNeedtoken},
		{raw: "atelier", want: constants.StorefrontTemplateAtelier},
		{raw: "  atelier  ", want: constants.StorefrontTemplateAtelier},
		{raw: "unknown", want: constants.StorefrontTemplateDefault},
		{raw: 123, want: constants.StorefrontTemplateDefault},
	}
	for _, tc := range cases {
		if got := normalizeStorefrontTemplate(tc.raw); got != tc.want {
			t.Fatalf("normalizeStorefrontTemplate(%v) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func needtokenResourceFixture(id string, enabled bool) map[string]interface{} {
	return map[string]interface{}{
		"id": id, "enabled": enabled,
		"title":       map[string]interface{}{"zh-CN": "授权共享资源"},
		"description": map[string]interface{}{"en-US": "An authorized download guide."},
		"url":         "https://example.com/download", "region": "US",
		"updated_at": "2026-11-05T01:00:00Z",
		"password":   "must-not-persist", "token": "must-not-persist",
	}
}

func TestNeedtokenSettingsRoundTripAndPublicProjection(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)
	stored, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"needtoken_support": map[string]interface{}{
			"enabled": false, "business_email": "business@example.com", "contact_url": "https://support.example.com",
			"wecom_qr": "/uploads/support/wecom.png", "qq_qr": "https://example.com/qq.png", "private_key": "must-not-persist",
		},
		"needtoken_resources": map[string]interface{}{"apple_ids": []interface{}{needtokenResourceFixture("public", true), needtokenResourceFixture("draft", false)}},
		"unrelated":           "preserved",
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored["unrelated"] != "preserved" {
		t.Fatal("unrelated site fields changed")
	}
	support := stored["needtoken_support"].(map[string]interface{})
	if support["enabled"] != false || support["business_email"] != "business@example.com" {
		t.Fatalf("support settings did not round-trip: %#v", support)
	}
	if _, exists := support["private_key"]; exists {
		t.Fatal("unknown support fields were retained")
	}
	items := stored["needtoken_resources"].(map[string]interface{})["apple_ids"].([]interface{})
	if len(items) != 2 {
		t.Fatal("admin drafts were lost")
	}
	if _, exists := items[0].(map[string]interface{})["password"]; exists {
		t.Fatal("account credentials retained in public resources")
	}
	public, err := svc.GetConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	visible := public["needtoken_resources"].(map[string]interface{})["apple_ids"].([]interface{})
	if len(visible) != 1 || visible[0].(map[string]interface{})["id"] != "public" {
		t.Fatalf("draft resource leaked to public config: %#v", visible)
	}
	// Publishing is a projection, not a destructive mutation of stored drafts.
	admin, _ := svc.GetByKey(constants.SettingKeySiteConfig)
	if len(admin["needtoken_resources"].(map[string]interface{})["apple_ids"].([]interface{})) != 2 {
		t.Fatal("public projection mutated the admin source")
	}
}

func TestNeedtokenSettingsRejectUnsafeValuesBeforeWrite(t *testing.T) {
	for _, link := range []string{"javascript:alert(1)", "data:image/svg+xml,a", "//example.com/qr.png", "https://user:password@example.com", "/uploads/../secrets", "/uploads/%2e%2e/secrets", "https://example.com\\@evil.test/", "https://example.com/\npath"} {
		t.Run(link, func(t *testing.T) {
			repo := newMockSettingRepo()
			svc := NewService(repo)
			_, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{"needtoken_support": map[string]interface{}{"wecom_qr": link}})
			var fieldError *SettingFieldError
			if !errors.As(err, &fieldError) || fieldError.Field != "needtoken_support" {
				t.Fatalf("expected support validation error, got %v", err)
			}
			if _, exists := repo.store[constants.SettingKeySiteConfig]; exists {
				t.Fatal("invalid settings persisted")
			}
		})
	}
	for _, invalid := range []string{"not-an-email", "Name <business@example.com>", strings.Repeat("x", 255) + "@example.com"} {
		if err := validateNeedtokenSite(map[string]interface{}{"needtoken_support": map[string]interface{}{"business_email": invalid}}); err == nil {
			t.Fatalf("invalid email accepted: %s", invalid)
		}
	}
}

func TestNeedtokenResourceValidationAndLegacyReads(t *testing.T) {
	tests := []struct {
		name   string
		change func(map[string]interface{})
	}{
		{"unsafe URL", func(item map[string]interface{}) { item["url"] = "javascript:alert(1)" }},
		{"relative URL", func(item map[string]interface{}) { item["url"] = "/private/accounts" }},
		{"invalid ID", func(item map[string]interface{}) { item["id"] = "a/b" }},
		{"invalid time", func(item map[string]interface{}) { item["updated_at"] = "unknown" }},
		{"published without URL", func(item map[string]interface{}) { item["url"] = "" }},
		{"published without title", func(item map[string]interface{}) { item["title"] = nil }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			item := needtokenResourceFixture("entry", true)
			test.change(item)
			svc := NewService(newMockSettingRepo())
			_, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{"needtoken_resources": map[string]interface{}{"apple_ids": []interface{}{item}}})
			var fieldError *SettingFieldError
			if !errors.As(err, &fieldError) || fieldError.Field != "needtoken_resources" {
				t.Fatalf("expected resource validation error, got %v", err)
			}
			if len(publicNeedtokenResources(map[string]interface{}{"apple_ids": []interface{}{item}})["apple_ids"].([]interface{})) != 0 {
				t.Fatal("invalid legacy row was published")
			}
		})
	}
	for _, count := range []int{2, 41} {
		items := make([]interface{}, count)
		for i := range items {
			id := fmt.Sprintf("entry-%d", i)
			if count == 2 {
				id = "duplicate"
			}
			items[i] = needtokenResourceFixture(id, true)
		}
		_, err := NewService(newMockSettingRepo()).Update(constants.SettingKeySiteConfig, map[string]interface{}{"needtoken_resources": map[string]interface{}{"apple_ids": items}})
		if err == nil {
			t.Fatal("duplicate or oversized resources accepted")
		}
	}
	safe := publicNeedtokenSupport(map[string]interface{}{"contact_url": "javascript:alert(1)", "wecom_qr": "/uploads/../private", "business_email": "bad"})
	if safe["contact_url"] != "" || safe["wecom_qr"] != "" || safe["business_email"] != "" {
		t.Fatalf("unsafe legacy support config published: %#v", safe)
	}
}

func TestNeedtokenDisplayPricingKeepsSettlementAndExactRate(t *testing.T) {
	svc := NewService(newMockSettingRepo())
	result, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"currency": "CNY", "brand": map[string]interface{}{"site_name": "NeedToken.AI"},
		"needtoken_pricing": map[string]interface{}{"default_display_currency": " usd ", "usd_cny_rate": " 7.250000 ", "rate_updated_at": "2026-11-04T16:00:00Z", "secret": "drop"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result["currency"] != "CNY" {
		t.Fatal("display currency changed settlement")
	}
	pricing := result["needtoken_pricing"].(map[string]interface{})
	if pricing["default_display_currency"] != "USD" || pricing["usd_cny_rate"] != "7.25" {
		t.Fatalf("unexpected pricing: %+v", pricing)
	}
	if _, exists := pricing["secret"]; exists {
		t.Fatal("unknown pricing field retained")
	}
	public, err := svc.GetConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(public["needtoken_pricing"], pricing) {
		t.Fatalf("unexpected public pricing: %+v", public["needtoken_pricing"])
	}
}

func TestNeedtokenDisplayPricingRejectsUnsafeAndAmbiguousRates(t *testing.T) {
	for _, rate := range []interface{}{"0", "-1", "NaN", "Infinity", "7e0", "7.1234567", "1000.000001", "1001", true, []string{"7"}, map[string]interface{}{"rate": "7"}} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			svc := NewService(newMockSettingRepo())
			_, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
				"currency": "CNY", "needtoken_pricing": map[string]interface{}{"default_display_currency": "CNY", "usd_cny_rate": rate},
			})
			var field *SettingFieldError
			if !errors.As(err, &field) || field.Field != "needtoken_pricing" {
				t.Fatalf("rate %v: expected field error, got %v", rate, err)
			}
		})
	}
}

func TestNeedtokenDisplayPricingRateRequirementAndLegacyDefaults(t *testing.T) {
	for _, currency := range []string{"CNY", "USD"} {
		svc := NewService(newMockSettingRepo())
		result, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{"currency": currency})
		if err != nil {
			t.Fatal(err)
		}
		pricing := result["needtoken_pricing"].(map[string]interface{})
		if pricing["default_display_currency"] != currency || pricing["usd_cny_rate"] != "" {
			t.Fatalf("invented FX default: %+v", pricing)
		}
		other := "USD"
		if currency == "USD" {
			other = "CNY"
		}
		_, err = svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{"currency": currency, "needtoken_pricing": map[string]interface{}{"default_display_currency": other}})
		if err == nil {
			t.Fatal("cross-currency default accepted without a rate")
		}
	}
	for _, rate := range []string{"0.000001", "1000", "1", "7.123456", "0007.25"} {
		if !validNeedtokenRate(rate) {
			t.Fatalf("valid rate rejected: %s", rate)
		}
	}
}

func TestNeedtokenDisplayPricingSanitizesLegacyPublicData(t *testing.T) {
	pricing := publicNeedtokenPricing(map[string]interface{}{"default_display_currency": "USD", "usd_cny_rate": "NaN", "rate_updated_at": "not-a-time", "token": "private"}, "CNY")
	if pricing["default_display_currency"] != "CNY" || pricing["usd_cny_rate"] != "" || pricing["rate_updated_at"] != "" || len(pricing) != 3 {
		t.Fatalf("invalid legacy public value: %+v", pricing)
	}
	_, err := NewService(newMockSettingRepo()).Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"currency": "CNY", "needtoken_pricing": map[string]interface{}{"default_display_currency": "CNY", "usd_cny_rate": "7", "rate_updated_at": "yesterday"},
	})
	if err == nil {
		t.Fatal("invalid rate timestamp accepted")
	}
}

func TestNeedtokenRateNormalizesNumericAndPaddedDecimalInputs(t *testing.T) {
	for _, rate := range []interface{}{7.25, "0007.250000"} {
		result, err := NewService(newMockSettingRepo()).Update(constants.SettingKeySiteConfig, map[string]interface{}{
			"currency": "CNY", "needtoken_pricing": map[string]interface{}{"default_display_currency": "USD", "usd_cny_rate": rate},
		})
		if err != nil {
			t.Fatalf("rate %v: %v", rate, err)
		}
		if result["needtoken_pricing"].(map[string]interface{})["usd_cny_rate"] != "7.25" {
			t.Fatalf("unexpected canonical rate: %+v", result["needtoken_pricing"])
		}
	}
}

func TestNeedtokenDisplayDefaultValidationAndPublicProjection(t *testing.T) {
	emptyLocalized := map[string]interface{}{
		"zh-CN": "",
		"zh-TW": "",
		"en-US": "",
	}

	// Cold start (empty DB) and nil service always project fiat_cards_only + empty footer maps.
	var nilSvc *Service
	nilCfg, err := nilSvc.GetConfig(nil)
	if err != nil {
		t.Fatalf("nil service GetConfig failed: %v", err)
	}
	if display, ok := nilCfg["needtoken_display"].(map[string]interface{}); !ok ||
		display["home_payment_badges_mode"] != HomePaymentBadgesModeFiatCardsOnly ||
		!reflect.DeepEqual(display["footer_copyright"], emptyLocalized) ||
		!reflect.DeepEqual(display["footer_legal_entity"], emptyLocalized) {
		t.Fatalf("nil service default needtoken_display = %#v", nilCfg["needtoken_display"])
	}

	emptyRepo := newMockSettingRepo()
	emptySvc := NewService(emptyRepo)
	coldCfg, err := emptySvc.GetConfig(nil)
	if err != nil {
		t.Fatalf("cold GetConfig failed: %v", err)
	}
	if display, ok := coldCfg["needtoken_display"].(map[string]interface{}); !ok ||
		display["home_payment_badges_mode"] != HomePaymentBadgesModeFiatCardsOnly ||
		!reflect.DeepEqual(display["footer_copyright"], emptyLocalized) ||
		!reflect.DeepEqual(display["footer_legal_entity"], emptyLocalized) {
		t.Fatalf("cold GetConfig needtoken_display = %#v", coldCfg["needtoken_display"])
	}

	// Legacy/corrupt DB rows safely normalize to fiat_cards_only + safe footer maps on read.
	for _, raw := range []interface{}{
		nil,
		"unexpected",
		map[string]interface{}{},
		map[string]interface{}{"home_payment_badges_mode": ""},
		map[string]interface{}{"home_payment_badges_mode": "crypto_only"},
		map[string]interface{}{"home_payment_badges_mode": 42},
		map[string]interface{}{
			"home_payment_badges_mode": "fiat_cards_only",
			"footer_copyright":         "not-a-map",
			"footer_legal_entity":      123,
		},
		map[string]interface{}{
			"home_payment_badges_mode": "fiat_cards_only",
			"footer_copyright": map[string]interface{}{
				"zh-CN": strings.Repeat("a", NeedtokenFooterCopyrightMaxRunes+1),
				"zh-TW": "bad\x00ctrl",
				"en-US": 999,
			},
			"footer_legal_entity": map[string]interface{}{
				"zh-CN": "line1\nline2\nline3",
				"zh-TW": "tab\tforbidden",
				"en-US": strings.Repeat("b", NeedtokenFooterLegalEntityMaxRunes+1),
			},
		},
	} {
		repo := newMockSettingRepo()
		repo.store[constants.SettingKeySiteConfig] = map[string]interface{}{
			"brand":             map[string]interface{}{"site_name": "NeedToken"},
			"needtoken_display": raw,
		}
		cfg, err := NewService(repo).GetConfig(nil)
		if err != nil {
			t.Fatalf("GetConfig(%#v) failed: %v", raw, err)
		}
		display, ok := cfg["needtoken_display"].(map[string]interface{})
		if !ok ||
			display["home_payment_badges_mode"] != HomePaymentBadgesModeFiatCardsOnly ||
			!reflect.DeepEqual(display["footer_copyright"], emptyLocalized) ||
			!reflect.DeepEqual(display["footer_legal_entity"], emptyLocalized) ||
			len(display) != 3 {
			t.Fatalf("GetConfig(%#v) needtoken_display = %#v", raw, cfg["needtoken_display"])
		}
	}

	// Partial corrupt legacy footer data keeps valid locales while dropping invalid ones.
	partialRepo := newMockSettingRepo()
	partialRepo.store[constants.SettingKeySiteConfig] = map[string]interface{}{
		"needtoken_display": map[string]interface{}{
			"home_payment_badges_mode": "all",
			"footer_copyright": map[string]interface{}{
				"zh-CN": "  © {year}\r\nNeedToken.AI  ",
				"en-US": "bad\x07bell",
				"ja-JP": "dropped",
			},
			"footer_legal_entity": map[string]interface{}{
				"en-US": "  Operated by Example Ltd  \r\n\r\n  Suite 1001, HK  ",
				"zh-CN": "line1\nline2\nline3",
			},
		},
	}
	partialCfg, err := NewService(partialRepo).GetConfig(nil)
	if err != nil {
		t.Fatalf("partial corrupt GetConfig failed: %v", err)
	}
	partialDisplay := partialCfg["needtoken_display"].(map[string]interface{})
	if partialDisplay["home_payment_badges_mode"] != HomePaymentBadgesModeAll ||
		!reflect.DeepEqual(partialDisplay["footer_copyright"], map[string]interface{}{
			"zh-CN": "© {year} NeedToken.AI",
			"zh-TW": "",
			"en-US": "",
		}) ||
		!reflect.DeepEqual(partialDisplay["footer_legal_entity"], map[string]interface{}{
			"zh-CN": "",
			"zh-TW": "",
			"en-US": "Operated by Example Ltd\nSuite 1001, HK",
		}) {
		t.Fatalf("partial public projection = %#v", partialDisplay)
	}

	// Valid modes persist cleanly, preserve legacy-omitted footer maps, and drop unknown top-level keys.
	for _, tc := range []struct {
		input string
		want  string
	}{
		{input: "fiat_cards_only", want: HomePaymentBadgesModeFiatCardsOnly},
		{input: " ALL ", want: HomePaymentBadgesModeAll},
		{input: "hidden", want: HomePaymentBadgesModeHidden},
	} {
		repo := newMockSettingRepo()
		svc := NewService(repo)
		stored, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
			"needtoken_display": map[string]interface{}{
				"home_payment_badges_mode": tc.input,
				"extra_secret":             "drop-me",
			},
		})
		if err != nil {
			t.Fatalf("Update(%q) failed: %v", tc.input, err)
		}
		display := stored["needtoken_display"].(map[string]interface{})
		if display["home_payment_badges_mode"] != tc.want ||
			!reflect.DeepEqual(display["footer_copyright"], emptyLocalized) ||
			!reflect.DeepEqual(display["footer_legal_entity"], emptyLocalized) ||
			len(display) != 3 {
			t.Fatalf("stored needtoken_display(%q) = %#v", tc.input, display)
		}
		pub, err := svc.GetConfig(nil)
		if err != nil {
			t.Fatalf("GetConfig(%q) failed: %v", tc.input, err)
		}
		pubDisplay := pub["needtoken_display"].(map[string]interface{})
		if pubDisplay["home_payment_badges_mode"] != tc.want ||
			!reflect.DeepEqual(pubDisplay["footer_copyright"], emptyLocalized) ||
			!reflect.DeepEqual(pubDisplay["footer_legal_entity"], emptyLocalized) {
			t.Fatalf("public needtoken_display(%q) = %#v", tc.input, pubDisplay)
		}
	}

	// Valid footer copyright and legal entity sanitize whitespace, collapse single-line tabs/newlines,
	// normalize CRLF/CR, strip empty lines, and accept exact rune limits.
	exactCopyright := strings.Repeat("权", NeedtokenFooterCopyrightMaxRunes)
	exactEntity := strings.Repeat("体", 150) + "\n" + strings.Repeat("址", NeedtokenFooterLegalEntityMaxRunes-151)
	repo := newMockSettingRepo()
	svc := NewService(repo)
	storedFooter, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"needtoken_display": map[string]interface{}{
			"home_payment_badges_mode": "fiat_cards_only",
			"footer_copyright": map[string]interface{}{
				"zh-CN": "  © {year}\r\n\tNeedToken.AI 版权所有  ",
				"en-US": exactCopyright,
			},
			"footer_legal_entity": map[string]interface{}{
				"zh-CN": "  由 NeedToken Technology Limited 运营  \r\n\r\n  香港中环示例大厦 1001 室  \r",
				"zh-TW": "\r\n   \n",
				"en-US": exactEntity,
			},
		},
	})
	if err != nil {
		t.Fatalf("Update valid footer settings failed: %v", err)
	}
	storedDisplay := storedFooter["needtoken_display"].(map[string]interface{})
	wantCopyright := map[string]interface{}{
		"zh-CN": "© {year} NeedToken.AI 版权所有",
		"zh-TW": "",
		"en-US": exactCopyright,
	}
	wantEntity := map[string]interface{}{
		"zh-CN": "由 NeedToken Technology Limited 运营\n香港中环示例大厦 1001 室",
		"zh-TW": "",
		"en-US": exactEntity,
	}
	if !reflect.DeepEqual(storedDisplay["footer_copyright"], wantCopyright) {
		t.Fatalf("stored footer_copyright = %#v, want %#v", storedDisplay["footer_copyright"], wantCopyright)
	}
	if !reflect.DeepEqual(storedDisplay["footer_legal_entity"], wantEntity) {
		t.Fatalf("stored footer_legal_entity = %#v, want %#v", storedDisplay["footer_legal_entity"], wantEntity)
	}

	// Write path strictly rejects non-whitelist modes, unknown locales, non-strings,
	// over-limit runes, >2 entity lines, and disallowed control characters without persisting.
	for _, invalid := range []interface{}{
		"all",
		map[string]interface{}{"home_payment_badges_mode": ""},
		map[string]interface{}{"home_payment_badges_mode": "   "},
		map[string]interface{}{"home_payment_badges_mode": "crypto_only"},
		map[string]interface{}{"home_payment_badges_mode": 123},
		map[string]interface{}{"home_payment_badges_mode": nil},
		map[string]interface{}{"footer_copyright": "not-a-map"},
		map[string]interface{}{"footer_copyright": nil},
		map[string]interface{}{"footer_copyright": map[string]interface{}{"ja-JP": "© 2026"}},
		map[string]interface{}{"footer_copyright": map[string]interface{}{"zh-CN": 123}},
		map[string]interface{}{"footer_copyright": map[string]interface{}{"zh-CN": nil}},
		map[string]interface{}{"footer_copyright": map[string]interface{}{"en-US": strings.Repeat("x", NeedtokenFooterCopyrightMaxRunes+1)}},
		map[string]interface{}{"footer_copyright": map[string]interface{}{"en-US": "© 2026\x00NeedToken"}},
		map[string]interface{}{"footer_copyright": map[string]interface{}{"en-US": "© 2026\x1b[31m"}},
		map[string]interface{}{"footer_legal_entity": "not-a-map"},
		map[string]interface{}{"footer_legal_entity": nil},
		map[string]interface{}{"footer_legal_entity": map[string]interface{}{"fr-FR": "SARL"}},
		map[string]interface{}{"footer_legal_entity": map[string]interface{}{"en-US": true}},
		map[string]interface{}{"footer_legal_entity": map[string]interface{}{"en-US": nil}},
		map[string]interface{}{"footer_legal_entity": map[string]interface{}{"en-US": "Line 1\nLine 2\nLine 3"}},
		map[string]interface{}{"footer_legal_entity": map[string]interface{}{"en-US": strings.Repeat("y", NeedtokenFooterLegalEntityMaxRunes+1)}},
		map[string]interface{}{"footer_legal_entity": map[string]interface{}{"en-US": "Line 1\tLine 2"}},
		map[string]interface{}{"footer_legal_entity": map[string]interface{}{"en-US": "Line 1\x00Line 2"}},
		map[string]interface{}{"footer_legal_entity": map[string]interface{}{"en-US": "Line 1\x7fLine 2"}},
	} {
		repo := newMockSettingRepo()
		svc := NewService(repo)
		_, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
			"needtoken_display": invalid,
		})
		var fieldErr *SettingFieldError
		if !errors.As(err, &fieldErr) || fieldErr.Field != "needtoken_display" {
			t.Fatalf("Update(%#v): expected SettingFieldError(needtoken_display), got %v", invalid, err)
		}
		if _, exists := repo.store[constants.SettingKeySiteConfig]; exists {
			t.Fatalf("Update(%#v): invalid display setting must not persist", invalid)
		}
	}
}

func TestUpdateSiteSettingNormalizedLegalFields(t *testing.T) {
	repo := newMockSettingRepo()
	svc := NewService(repo)

	stored, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"legal": map[string]interface{}{
			"terms": map[string]interface{}{
				"zh-CN": "  <p>条款与细则</p>  ",
				"zh-TW": "  <p>條款與細則</p>  ",
				"en-US": "  <p>Terms &amp; Conditions</p>  ",
				"ja-JP": "should-be-dropped",
			},
			"privacy": map[string]interface{}{
				"zh-CN": "  <p>隐私政策</p>  ",
				"en-US": "  <p>Privacy Policy</p>  ",
			},
			"user_agreement": map[string]interface{}{
				"zh-CN": "  <p>用户注册协议</p>  ",
				"zh-TW": "  <p>使用者註冊協議</p>  ",
				"en-US": "  <p>User Registration Agreement</p>  ",
			},
			"refund": map[string]interface{}{
				"zh-CN": "  <p>退款政策</p>  ",
				"zh-TW": 12345,
				"en-US": "  <p>Refund Policy</p>  ",
			},
			"unknown_policy": map[string]interface{}{
				"zh-CN": "must-not-persist",
			},
		},
	})
	if err != nil {
		t.Fatalf("update legal config failed: %v", err)
	}

	legal, ok := stored["legal"].(map[string]interface{})
	if !ok {
		t.Fatalf("invalid legal payload type: %T", stored["legal"])
	}
	if len(legal) != 4 {
		t.Fatalf("expected 4 legal keys, got %d (%#v)", len(legal), legal)
	}
	if _, exists := legal["unknown_policy"]; exists {
		t.Fatalf("unexpected unknown_policy key kept in normalized legal block")
	}

	expected := map[string]map[string]string{
		"terms": {
			"zh-CN": "<p>条款与细则</p>",
			"zh-TW": "<p>條款與細則</p>",
			"en-US": "<p>Terms &amp; Conditions</p>",
		},
		"privacy": {
			"zh-CN": "<p>隐私政策</p>",
			"zh-TW": "",
			"en-US": "<p>Privacy Policy</p>",
		},
		"user_agreement": {
			"zh-CN": "<p>用户注册协议</p>",
			"zh-TW": "<p>使用者註冊協議</p>",
			"en-US": "<p>User Registration Agreement</p>",
		},
		"refund": {
			"zh-CN": "<p>退款政策</p>",
			"zh-TW": "",
			"en-US": "<p>Refund Policy</p>",
		},
	}

	assertLegalMap := func(t *testing.T, label string, block map[string]interface{}, want map[string]map[string]string) {
		t.Helper()
		for field, langs := range want {
			gotField, ok := block[field].(map[string]interface{})
			if !ok {
				t.Fatalf("%s: legal.%s type = %T", label, field, block[field])
			}
			if len(gotField) != len(settingSupportedLanguages) {
				t.Fatalf("%s: legal.%s has unexpected language count: %#v", label, field, gotField)
			}
			for lang, wantVal := range langs {
				if gotField[lang] != wantVal {
					t.Fatalf("%s: legal.%s[%s] = %#v, want %q", label, field, lang, gotField[lang], wantVal)
				}
			}
		}
	}

	assertLegalMap(t, "Update", legal, expected)

	// Round-trip read via GetConfig must preserve all four legal fields.
	cfg, err := svc.GetConfig(nil)
	if err != nil {
		t.Fatalf("GetConfig after legal update failed: %v", err)
	}
	storedLegal, ok := cfg["legal"].(map[string]interface{})
	if !ok {
		t.Fatalf("GetConfig legal type = %T", cfg["legal"])
	}
	assertLegalMap(t, "GetConfig", storedLegal, expected)

	// Updating another site_config field while passing stored legal back keeps all four fields intact.
	nextPayload := map[string]interface{}{}
	for k, v := range cfg {
		nextPayload[k] = v
	}
	nextPayload["brand"] = map[string]interface{}{"site_name": "NeedToken.AI"}
	updatedAgain, err := svc.Update(constants.SettingKeySiteConfig, nextPayload)
	if err != nil {
		t.Fatalf("second Update failed: %v", err)
	}
	updatedLegal, ok := updatedAgain["legal"].(map[string]interface{})
	if !ok {
		t.Fatalf("second Update legal type = %T", updatedAgain["legal"])
	}
	assertLegalMap(t, "SecondUpdate", updatedLegal, expected)

	// Clearing individual legal fields persists empty strings so storefront defaults can take over.
	cleared, err := svc.Update(constants.SettingKeySiteConfig, map[string]interface{}{
		"legal": map[string]interface{}{
			"terms":          map[string]interface{}{"zh-CN": "   "},
			"privacy":        map[string]interface{}{},
			"user_agreement": map[string]interface{}{"zh-CN": "<p>保留注册协议</p>"},
			"refund":         map[string]interface{}{"en-US": ""},
		},
	})
	if err != nil {
		t.Fatalf("clear legal fields failed: %v", err)
	}
	clearedLegal, ok := cleared["legal"].(map[string]interface{})
	if !ok {
		t.Fatalf("cleared legal type = %T", cleared["legal"])
	}
	assertLegalMap(t, "Cleared", clearedLegal, map[string]map[string]string{
		"terms":          {"zh-CN": "", "zh-TW": "", "en-US": ""},
		"privacy":        {"zh-CN": "", "zh-TW": "", "en-US": ""},
		"user_agreement": {"zh-CN": "<p>保留注册协议</p>", "zh-TW": "", "en-US": ""},
		"refund":         {"zh-CN": "", "zh-TW": "", "en-US": ""},
	})
}

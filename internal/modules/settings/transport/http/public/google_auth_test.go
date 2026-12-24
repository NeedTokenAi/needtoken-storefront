package publicconfighttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/gin-gonic/gin"
)

type googleAuthPublicStub map[string]interface{}

func (s googleAuthPublicStub) PublicConfig() map[string]interface{} {
	return map[string]interface{}(s)
}

func TestResolveGoogleAuthPublicConfig(t *testing.T) {
	tests := []struct {
		name     string
		source   GoogleAuthPublic
		fallback GoogleAuthFallback
		want     map[string]interface{}
	}{
		{
			name:     "fallback enabled",
			fallback: GoogleAuthFallback{Enabled: true, ClientID: " fallback-client "},
			want:     map[string]interface{}{"enabled": true, "client_id": "fallback-client"},
		},
		{
			name:     "service overrides fallback",
			source:   googleAuthPublicStub{"enabled": true, "client_id": " runtime-client ", "unexpected": "private"},
			fallback: GoogleAuthFallback{Enabled: false, ClientID: "fallback-client"},
			want:     map[string]interface{}{"enabled": true, "client_id": "runtime-client"},
		},
		{
			name:     "missing client id fails closed",
			source:   googleAuthPublicStub{"enabled": true, "client_id": ""},
			fallback: GoogleAuthFallback{Enabled: true, ClientID: "fallback-client"},
			want:     map[string]interface{}{"enabled": false, "client_id": ""},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := resolveGoogleAuthPublicConfig(test.source, test.fallback); !reflect.DeepEqual(got, test.want) {
				t.Fatalf("public config = %#v, want %#v", got, test.want)
			}
		})
	}
}

type stubConfigCache struct{}

func (stubConfigCache) CacheKey(resellerID *uint) string {
	if resellerID == nil {
		return "public:config:main"
	}
	return "public:config:reseller"
}
func (stubConfigCache) GetJSON(context.Context, string, *map[string]interface{}) (bool, error) {
	return false, nil
}
func (stubConfigCache) SetJSON(context.Context, string, interface{}, time.Duration) error { return nil }

type stubPublicSettings struct {
	data map[string]interface{}
}

func (s stubPublicSettings) GetConfig(defaults map[string]interface{}) (map[string]interface{}, error) {
	out := make(map[string]interface{}, len(defaults)+len(s.data))
	for k, v := range defaults {
		out[k] = v
	}
	for k, v := range s.data {
		out[k] = v
	}
	return out, nil
}
func (stubPublicSettings) GetWalletRechargeChannelIDs() []uint { return nil }
func (stubPublicSettings) GetWalletOnlyPayment() bool          { return false }
func (stubPublicSettings) GetAffiliateSettingMap() (map[string]interface{}, error) {
	return map[string]interface{}{"enabled": false}, nil
}
func (stubPublicSettings) GetSMTPEnabled() bool                           { return false }
func (stubPublicSettings) GetRegistrationEnabled(bool) (bool, error)      { return true, nil }
func (stubPublicSettings) GetEmailVerificationEnabled(bool) (bool, error) { return false, nil }
func (stubPublicSettings) GetRegistrationInviteOnly() (bool, error)       { return false, nil }
func (stubPublicSettings) GetRegistrationEmailDomainPolicy() (bool, []string, error) {
	return false, []string{}, nil
}
func (stubPublicSettings) GetByKey(string) (interface{}, error)            { return nil, nil }
func (stubPublicSettings) GetActiveHomeAnnouncement() (jsonmap.JSON, bool) { return nil, false }

type stubPublicPayments struct{}

func (stubPublicPayments) GetOrderPaymentChannels() ([]map[string]interface{}, error) {
	return []map[string]interface{}{}, nil
}
func (stubPublicPayments) GetDisplayPaymentChannels() ([]map[string]interface{}, error) {
	return []map[string]interface{}{}, nil
}

func TestPublicConfigNeedtokenDisplayResellerIsolation(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewHandler(
		stubConfigCache{},
		stubPublicSettings{
			data: map[string]interface{}{
				"needtoken_support":   map[string]interface{}{"enabled": true},
				"needtoken_resources": map[string]interface{}{"apple_ids": []interface{}{}},
				"needtoken_pricing":   map[string]interface{}{"default_display_currency": "CNY"},
				"needtoken_display": map[string]interface{}{
					"home_payment_badges_mode": "all",
					"footer_copyright": map[string]interface{}{
						"zh-CN": "© {year} NeedToken.AI 版权所有",
						"zh-TW": "",
						"en-US": "© {year} NeedToken.AI. All rights reserved.",
					},
					"footer_legal_entity": map[string]interface{}{
						"zh-CN": "由 NeedToken Technology Limited 运营",
						"zh-TW": "",
						"en-US": "Operated by NeedToken Technology Limited (Reg. No. 12345678)",
					},
				},
			},
		},
		stubPublicPayments{},
		nil,
		nil,
		TelegramAuthFallback{},
		nil,
		GoogleAuthFallback{},
		nil,
	)

	fetch := func(tenant reseller.TenantContext) map[string]interface{} {
		t.Helper()
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/config", nil)
		req = req.WithContext(reseller.WithTenantContext(req.Context(), tenant))
		c.Request = req
		handler.GetConfig(c)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var env struct {
			Data map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		return env.Data
	}

	mainData := fetch(reseller.TenantContext{Host: "needtoken.ai"})
	display, ok := mainData["needtoken_display"].(map[string]interface{})
	if !ok || display["home_payment_badges_mode"] != "all" {
		t.Fatalf("main tenant missing needtoken_display: %#v", mainData["needtoken_display"])
	}
	footerCopyright, ok := display["footer_copyright"].(map[string]interface{})
	if !ok || footerCopyright["en-US"] != "© {year} NeedToken.AI. All rights reserved." {
		t.Fatalf("main tenant missing footer_copyright: %#v", display["footer_copyright"])
	}
	footerEntity, ok := display["footer_legal_entity"].(map[string]interface{})
	if !ok || footerEntity["en-US"] != "Operated by NeedToken Technology Limited (Reg. No. 12345678)" {
		t.Fatalf("main tenant missing footer_legal_entity: %#v", display["footer_legal_entity"])
	}

	resellerID := uint(42)
	resellerData := fetch(reseller.TenantContext{Host: "partner.needtoken.ai", ResellerID: &resellerID})
	if _, exists := resellerData["needtoken_display"]; exists {
		t.Fatalf("reseller tenant leaked needtoken_display: %#v", resellerData["needtoken_display"])
	}
	rawResellerJSON, _ := json.Marshal(resellerData)
	if strings.Contains(string(rawResellerJSON), "NeedToken Technology Limited") ||
		strings.Contains(string(rawResellerJSON), "footer_copyright") ||
		strings.Contains(string(rawResellerJSON), "footer_legal_entity") {
		t.Fatalf("reseller payload leaked main footer settings: %s", string(rawResellerJSON))
	}
}

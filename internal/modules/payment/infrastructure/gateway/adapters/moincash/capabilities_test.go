package moincashadapter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMoinCashDiscoverCapabilities_SuccessCurrencyAndFilterIntersection(t *testing.T) {
	var capturedAuth string
	var capturedCurrency string
	wrapped := false

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, checkoutCapabilitiesPath, r.URL.Path)
		capturedAuth = r.Header.Get("Authorization")
		capturedCurrency = r.URL.Query().Get("currency")

		methods := []map[string]any{
			{
				"method":      "USDT-TRC20",
				"category":    "CRYPTO",
				"displayName": "USDT (TRC20)",
				"symbol":      "usdt",
				"network":     "TRON",
				"minAmount":   "1",
				"maxAmount":   "50000",
				"currencies":  []string{"usd", "USD", "usdt"},
				"requiresKyc": false,
			},
			{
				"method":      "usdt-trc20", // duplicate after lowercase normalization
				"category":    "crypto",
				"displayName": "USDT (TRC20 Duplicate)",
				"symbol":      "USDT",
				"network":     "tron",
			},
			{
				"method":      "usdt-bep20",
				"category":    "crypto",
				"displayName": "USDT (BEP20)",
				"symbol":      "USDT",
				"network":     "bsc",
				"minAmount":   "1",
				"maxAmount":   "50000",
			},
			{
				"method":      "usdt-erc20",
				"category":    "crypto",
				"displayName": "USDT (ERC20)",
				"symbol":      "USDT",
				"network":     "ethereum",
			},
			{
				"method":      "card",
				"category":    "fiat",
				"displayName": "Card",
				"requiresKyc": true,
			},
			{
				"method":      "alipay",
				"category":    "fiat",
				"displayName": "Alipay",
			},
			{
				"method":      "balance",
				"category":    "balance",
				"displayName": "Moin Balance",
			},
		}

		w.Header().Set("Content-Type", "application/json")
		if wrapped {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"data": map[string]any{
					"environment": "live",
					"methods":     methods,
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"environment": "live",
			"methods":     methods,
		})
	}))
	defer server.Close()

	adapter := &moinCashAdapter{client: server.Client(), now: time.Now}

	// 1. 空 payment_method_filter：完整跟随平台，规范化输出并去重；未配 target_currency 使用传入 pricingCurrency
	baseCfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "ck_live_cap_key_12345",
		"webhook_secret":      "whsec_cap_secret_12345678",
		"payment_environment": "live",
	}
	allMethods, err := adapter.DiscoverCapabilities(context.Background(), baseCfg, "cny")
	require.NoError(t, err)
	assert.Equal(t, "Bearer ck_live_cap_key_12345", capturedAuth)
	assert.Equal(t, "CNY", capturedCurrency)
	require.Len(t, allMethods, 6)
	assert.Equal(t, paymentcontract.GatewayCapabilityMethod{
		Method:      "usdt-trc20",
		Category:    "crypto",
		DisplayName: "USDT (TRC20)",
		Symbol:      "USDT",
		Network:     "tron",
		MinAmount:   "1",
		MaxAmount:   "50000",
		Currencies:  []string{"USD", "USDT"},
		RequiresKYC: false,
	}, allMethods[0])
	assert.True(t, allMethods[3].RequiresKYC)

	// 2. 配置 target_currency 时优先使用 target_currency，且兼容 {ok, data} 嵌套响应
	wrapped = true
	fxCfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "ck_live_cap_key_12345",
		"webhook_secret":      "whsec_cap_secret_12345678",
		"payment_environment": "live",
		"target_currency":     "usd",
		"exchange_rate":       "0.14",
	}
	fxMethods, err := adapter.DiscoverCapabilities(context.Background(), fxCfg, "CNY")
	require.NoError(t, err)
	assert.Equal(t, "USD", capturedCurrency)
	require.Len(t, fxMethods, 6)

	// 3. include + exclude 大小写不敏感交集裁剪
	filteredCfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "ck_live_cap_key_12345",
		"webhook_secret":      "whsec_cap_secret_12345678",
		"payment_environment": "live",
		"payment_method_filter": map[string]any{
			"include": []string{"USDT-TRC20", "usdt-bep20", "CARD"},
			"exclude": []string{"usdt-bep20"},
		},
	}
	filtered, err := adapter.DiscoverCapabilities(context.Background(), filteredCfg, "USD")
	require.NoError(t, err)
	require.Len(t, filtered, 2)
	assert.Equal(t, "usdt-trc20", filtered[0].Method)
	assert.Equal(t, "card", filtered[1].Method)

	// 4. includeCategories + excludeCategories + exclude 组合裁剪
	catCfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "ck_live_cap_key_12345",
		"webhook_secret":      "whsec_cap_secret_12345678",
		"payment_environment": "live",
		"payment_method_filter": `{
			"includeCategories": ["CRYPTO", "fiat"],
			"excludeCategories": ["FIAT"],
			"exclude": ["USDT-ERC20"]
		}`,
	}
	catMethods, err := adapter.DiscoverCapabilities(context.Background(), catCfg, "USD")
	require.NoError(t, err)
	require.Len(t, catMethods, 2)
	assert.Equal(t, "usdt-trc20", catMethods[0].Method)
	assert.Equal(t, "usdt-bep20", catMethods[1].Method)
}

func TestMoinCashDiscoverCapabilities_RejectsEnvironmentMismatch(t *testing.T) {
	cases := []struct {
		name        string
		channelEnv  string
		apiKey      string
		responseEnv string
	}{
		{name: "live channel receives sandbox capabilities", channelEnv: "live", apiKey: "ck_live_env_check", responseEnv: "sandbox"},
		{name: "sandbox channel receives live capabilities", channelEnv: "sandbox", apiKey: "ck_test_env_check", responseEnv: "live"},
		{name: "missing response environment rejected", channelEnv: "live", apiKey: "ck_live_env_check", responseEnv: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"environment": tc.responseEnv,
					"methods": []map[string]any{
						{"method": "usdt-trc20", "category": "crypto", "symbol": "USDT", "network": "tron"},
					},
				})
			}))
			defer server.Close()

			adapter := &moinCashAdapter{client: server.Client(), now: time.Now}
			cfg := jsonmap.JSON{
				"api_url":               server.URL,
				"api_key":               tc.apiKey,
				"webhook_secret":        "whsec_env_check_secret_12345",
				"payment_environment":   tc.channelEnv,
				"payment_method_filter": map[string]any{"include": []string{"usdt-trc20"}},
			}
			methods, err := adapter.DiscoverCapabilities(context.Background(), cfg, "USD")
			require.ErrorIs(t, err, paymentcontract.ErrGatewayEnvMismatch)
			assert.Nil(t, methods, "env mismatch must reject without static fallback")
		})
	}
}

func TestMoinCashDiscoverCapabilities_FallbackOnUpstreamFailureAndTimeout(t *testing.T) {
	// 1. 上游返回 500：带 include 配置按内置静态映射降级
	server500 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"INTERNAL","message":"boom"}}`))
	}))
	defer server500.Close()

	adapter500 := &moinCashAdapter{client: server500.Client(), now: time.Now}
	cfgWithInclude := jsonmap.JSON{
		"api_url":             server500.URL,
		"api_key":             "ck_test_fallback_key",
		"webhook_secret":      "whsec_fallback_secret_123456",
		"payment_environment": "sandbox",
		"payment_method_filter": map[string]any{
			"include": []string{"USDT-TRC20", "usdt-bep20", "usdc-polygon", "card", "alipay", "wechat_pay", "balance"},
			"exclude": []string{"balance"},
		},
	}
	fallback, err := adapter500.DiscoverCapabilities(context.Background(), cfgWithInclude, "USD")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayRequestFailed)
	require.Len(t, fallback, 6)
	assert.Equal(t, paymentcontract.GatewayCapabilityMethod{
		Method: "usdt-trc20", Category: "crypto", DisplayName: "USDT (TRC20)", Symbol: "USDT", Network: "tron",
	}, fallback[0])
	assert.Equal(t, paymentcontract.GatewayCapabilityMethod{
		Method: "usdt-bep20", Category: "crypto", DisplayName: "USDT (BEP20)", Symbol: "USDT", Network: "bsc",
	}, fallback[1])
	assert.Equal(t, paymentcontract.GatewayCapabilityMethod{
		Method: "usdc-polygon", Category: "crypto", DisplayName: "USDC (Polygon)", Symbol: "USDC", Network: "polygon",
	}, fallback[2])
	assert.Equal(t, "fiat", fallback[3].Category)
	assert.Equal(t, "alipay", fallback[4].Method)
	assert.Equal(t, "wechat_pay", fallback[5].Method)

	// 2. 上游 500 且无 include 配置：返回空切片（前台回退单 Tab）
	cfgNoInclude := jsonmap.JSON{
		"api_url":             server500.URL,
		"api_key":             "ck_test_fallback_key",
		"webhook_secret":      "whsec_fallback_secret_123456",
		"payment_environment": "sandbox",
	}
	emptyFallback, err := adapter500.DiscoverCapabilities(context.Background(), cfgNoInclude, "USD")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayRequestFailed)
	assert.NotNil(t, emptyFallback)
	assert.Empty(t, emptyFallback)

	// 3. 上游超时（用短 ctx 模拟超时）：同样按静态 include 降级
	serverSlow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	defer serverSlow.Close()

	adapterSlow := &moinCashAdapter{client: serverSlow.Client(), now: time.Now}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	slowCfg := jsonmap.JSON{
		"api_url":               serverSlow.URL,
		"api_key":               "ck_test_timeout_key",
		"webhook_secret":        "whsec_timeout_secret_1234567",
		"payment_environment":   "sandbox",
		"payment_method_filter": map[string]any{"include": []string{"usdt-arbitrum"}},
	}
	slowFallback, err := adapterSlow.DiscoverCapabilities(ctx, slowCfg, "USD")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayRequestFailed)
	require.Len(t, slowFallback, 1)
	assert.Equal(t, "usdt-arbitrum", slowFallback[0].Method)
	assert.Equal(t, "USDT", slowFallback[0].Symbol)
	assert.Equal(t, "arbitrum", slowFallback[0].Network)

	// 4. 配置本身非法（live 配 ck_test_）：直接拒绝且不发 HTTP 请求
	var hits atomic.Int32
	serverCount := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer serverCount.Close()
	adapterCount := &moinCashAdapter{client: serverCount.Client(), now: time.Now}
	_, err = adapterCount.DiscoverCapabilities(context.Background(), jsonmap.JSON{
		"api_url":             serverCount.URL,
		"api_key":             "ck_test_invalid_for_live",
		"webhook_secret":      "whsec_timeout_secret_1234567",
		"payment_environment": "live",
	}, "USD")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayConfigInvalid)
	assert.Equal(t, int32(0), hits.Load())
}

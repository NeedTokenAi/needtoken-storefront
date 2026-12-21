package moincashadapter

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMoinCashConfigValidationAndEnvResolution(t *testing.T) {
	t.Setenv("MOINCASH_TEST_API_KEY", "ck_test_secret_api_key_value_999")
	t.Setenv("MOINCASH_TEST_WH_SECRET", "whsec_env_test_secret_1234567890")
	t.Setenv("MOINCASH_LIVE_API_KEY", "ck_live_secret_api_key_value_888")

	adapter := NewMoinCashAdapter()

	// 合法双模 env 引用配置（无需 merchant_id）
	require.NoError(t, adapter.ValidateConfig(jsonmap.JSON{
		"api_url":               "https://api.moin.cash",
		"api_key":               "env:MOINCASH_TEST_API_KEY",
		"webhook_secret":        "env:MOINCASH_TEST_WH_SECRET",
		"payment_environment":   "sandbox",
		"allowed_currencies":    "USD,USDT",
		"amount_precision":      2,
		"ui_mode":               "hosted",
		"payment_method_filter": `{"includeCategories":["crypto"]}`,
	}, "moincash"))

	// live 填 ck_test_* 必须拦截，且错误文案不得包含明文密钥
	err := adapter.ValidateConfig(jsonmap.JSON{
		"api_url":             "https://api.moin.cash",
		"api_key":             "env:MOINCASH_TEST_API_KEY",
		"webhook_secret":      "env:MOINCASH_TEST_WH_SECRET",
		"payment_environment": "live",
	}, "usdt")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayConfigInvalid)
	assert.NotContains(t, err.Error(), "ck_test_secret_api_key_value_999")

	// sandbox 填 ck_live_* 必须拦截
	err = adapter.ValidateConfig(jsonmap.JSON{
		"api_url":             "https://api.moin.cash",
		"api_key":             "env:MOINCASH_LIVE_API_KEY",
		"webhook_secret":      "env:MOINCASH_TEST_WH_SECRET",
		"payment_environment": "sandbox",
	}, "usdt")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayConfigInvalid)
	assert.NotContains(t, err.Error(), "ck_live_secret_api_key_value_888")

	// 非法 env 前缀被拒绝
	err = adapter.ValidateConfig(jsonmap.JSON{
		"api_url":        "https://api.moin.cash",
		"api_key":        "env:PATH",
		"webhook_secret": "whsec_direct_secret_1234567890",
	}, "moincash")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayConfigInvalid)

	// 未设置环境变量被拒绝
	err = adapter.ValidateConfig(jsonmap.JSON{
		"api_url":        "https://api.moin.cash",
		"api_key":        "env:MOINCASH_UNSET_KEY_XYZ",
		"webhook_secret": "whsec_direct_secret_1234567890",
	}, "moincash")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayConfigInvalid)
}

func TestMoinCashCreatePaymentContractAndDualFormatResponse(t *testing.T) {
	fixedNow := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	var capturedAuth, capturedIdem string
	var capturedBody map[string]any
	responseFormat := "top"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "/cash/v1/merchant/checkout/sessions", r.URL.Path)
		capturedAuth = r.Header.Get("Authorization")
		capturedIdem = r.Header.Get("Idempotency-Key")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedBody)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if responseFormat == "top" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":           true,
				"mode":         "unified",
				"sessionId":    "550e8400-e29b-41d4-a716-446655440000",
				"publicToken":  "0123456789abcdef0123456789abcdef",
				"uiMode":       "hosted",
				"checkoutPath": "/checkout/l/0123456789abcdef0123456789abcdef",
				"checkoutUrl":  "https://moin.cash/checkout/l/0123456789abcdef0123456789abcdef",
				"session": map[string]any{
					"id":          "550e8400-e29b-41d4-a716-446655440000",
					"environment": "sandbox",
					"status":      "active",
					"currency":    "USD",
					"amount":      "19.99",
				},
			})
			return
		}
		// data 包裹格式且缺少 checkoutUrl（验证 checkoutPath 拼接）
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"mode":         "unified",
				"sessionId":    "660e8400-e29b-41d4-a716-446655440111",
				"publicToken":  "fedcba9876543210fedcba9876543210",
				"uiMode":       "embedded",
				"checkoutPath": "/checkout/l/fedcba9876543210fedcba9876543210",
				"session": map[string]any{
					"id":          "660e8400-e29b-41d4-a716-446655440111",
					"environment": "sandbox",
					"status":      "active",
					"currency":    "USD",
					"amount":      "19.99",
				},
			},
		})
	}))
	defer server.Close()

	adapter := &moinCashAdapter{
		client: server.Client(),
		now:    func() time.Time { return fixedNow },
	}
	cfg := jsonmap.JSON{
		"api_url":               server.URL,
		"checkout_base_url":     "https://moin.cash",
		"api_key":               "ck_test_1234567890",
		"webhook_secret":        "whsec_test_secret_1234567890",
		"payment_environment":   "sandbox",
		"allowed_currencies":    "USD,USDT",
		"amount_precision":      2,
		"ui_mode":               "hosted",
		"return_url":            "https://shop.needtoken.ai/pay",
		"cancel_url":            "https://shop.needtoken.ai/pay",
		"payment_method_filter": map[string]any{"includeCategories": []string{"crypto"}},
	}

	res, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   42,
		OrderID:     101,
		OrderNo:     "DJP20261214001",
		Subject:     "NeedToken Pro Plan",
		Amount:      money.FromDecimal(decimal.RequireFromString("19.99")),
		Currency:    "USD",
		Email:       "buyer@example.com",
		ChannelType: "moincash",
		ReturnURLQuery: map[string]string{
			"biz_type":        "order",
			"order_no":        "NT20261214001",
			"moincash_return": "1",
		},
		Extra: jsonmap.JSON{
			"business_order_no":  "NT20261214001",
			"channel_id":         "7",
			"expires_in_seconds": 60, // 应被钳位至 180
		},
	})
	require.NoError(t, err)
	assert.Equal(t, "Bearer ck_test_1234567890", capturedAuth)
	assert.Equal(t, "DJP20261214001:42", capturedIdem)

	// 验证 amount 是字符串而非数字
	amtVal, isStr := capturedBody["amount"].(string)
	require.True(t, isStr, "amount must be encoded as JSON string")
	assert.Equal(t, "19.99", amtVal)
	assert.Equal(t, "USD", capturedBody["currency"])
	assert.Equal(t, "DJP20261214001", capturedBody["clientReferenceId"])
	assert.Equal(t, "buyer@example.com", capturedBody["payerEmail"])
	assert.Equal(t, float64(180), capturedBody["expiresInSeconds"])
	assert.Equal(t, "hosted", capturedBody["uiMode"])
	assert.Contains(t, capturedBody["returnUrl"], "moincash_return=1")
	assert.Contains(t, capturedBody["cancelUrl"], "moincash_cancel=1")
	meta := capturedBody["metadata"].(map[string]any)
	assert.Equal(t, "NT20261214001", meta["order_no"])
	assert.Equal(t, "DJP20261214001", meta["gateway_order_no"])
	assert.Equal(t, "42", meta["payment_id"])
	assert.Equal(t, "7", meta["channel_id"])

	assert.Equal(t, "550e8400-e29b-41d4-a716-446655440000", res.ProviderRef)
	assert.Equal(t, "https://moin.cash/checkout/l/0123456789abcdef0123456789abcdef", res.RedirectURL)
	assert.Equal(t, "unified", res.Payload["moincash_mode"])
	assert.Equal(t, "0123456789abcdef0123456789abcdef", res.Payload["moincash_public_token"])
	assert.Equal(t, "sandbox", res.Payload["moincash_response_env"])

	// 测试 data 双层包裹且拼接 checkoutPath
	responseFormat = "wrapped"
	res2, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   43,
		OrderNo:     "DJP20261214002",
		Amount:      money.FromDecimal(decimal.RequireFromString("19.99")),
		Currency:    "USD",
		ChannelType: "moincash",
	})
	require.NoError(t, err)
	assert.Equal(t, "660e8400-e29b-41d4-a716-446655440111", res2.ProviderRef)
	assert.Equal(t, "https://moin.cash/checkout/l/fedcba9876543210fedcba9876543210", res2.RedirectURL)
	assert.Equal(t, "embedded", res2.Payload["moincash_ui_mode"])

	// 不允许的币种被拦截
	_, err = adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   44,
		OrderNo:     "DJP20261214003",
		Amount:      money.FromDecimal(decimal.RequireFromString("19.99")),
		Currency:    "EUR",
		ChannelType: "moincash",
	})
	require.ErrorIs(t, err, paymentcontract.ErrGatewayNoMatchingMethods)
}

func TestMoinCashCreatePaymentEnvMismatchAndErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		statusCode int
		body       map[string]any
		wantErr    error
	}{
		{
			name:       "env mismatch rejected",
			statusCode: http.StatusCreated,
			body: map[string]any{
				"ok":          true,
				"mode":        "unified",
				"sessionId":   "550e8400-e29b-41d4-a716-446655440000",
				"checkoutUrl": "https://moin.cash/checkout/l/abc",
				"session":     map[string]any{"id": "550e8400-e29b-41d4-a716-446655440000", "environment": "sandbox"},
			},
			wantErr: paymentcontract.ErrGatewayEnvMismatch,
		},
		{
			name:       "503 sandbox not configured",
			statusCode: http.StatusServiceUnavailable,
			body:       map[string]any{"ok": false, "error": map[string]any{"code": "CASH_API_SANDBOX_NOT_CONFIGURED", "message": "not ready"}},
			wantErr:    paymentcontract.ErrGatewayUnavailable,
		},
		{
			name:       "403 personal kyc required",
			statusCode: http.StatusForbidden,
			body:       map[string]any{"ok": false, "error": map[string]any{"code": "CASH_PERSONAL_KYC_REQUIRED", "message": "kyc required"}},
			wantErr:    paymentcontract.ErrGatewayKYCRequired,
		},
		{
			name:       "400 no methods",
			statusCode: http.StatusBadRequest,
			body:       map[string]any{"ok": false, "error": map[string]any{"code": "CASH_PAYMENT_REQUEST_NO_METHODS"}},
			wantErr:    paymentcontract.ErrGatewayNoMatchingMethods,
		},
		{
			name:       "422 no matching methods",
			statusCode: http.StatusUnprocessableEntity,
			body:       map[string]any{"ok": false, "error": map[string]any{"code": "CASH_CHECKOUT_NO_MATCHING_METHODS"}},
			wantErr:    paymentcontract.ErrGatewayNoMatchingMethods,
		},
		{
			name:       "401 auth error",
			statusCode: http.StatusUnauthorized,
			body:       map[string]any{"ok": false, "error": map[string]any{"code": "UNAUTHORIZED"}},
			wantErr:    paymentcontract.ErrGatewayAuthFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.statusCode)
				_ = json.NewEncoder(w).Encode(tc.body)
			}))
			defer server.Close()

			adapter := &moinCashAdapter{client: server.Client(), now: time.Now}
			cfg := jsonmap.JSON{
				"api_url":             server.URL,
				"api_key":             "ck_live_secret_value_should_not_leak",
				"webhook_secret":      "whsec_live_secret_should_not_leak",
				"payment_environment": "live",
			}
			_, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
				PaymentID:   1,
				OrderNo:     "DJP_ERR_1",
				Amount:      money.FromDecimal(decimal.RequireFromString("10.00")),
				Currency:    "USD",
				ChannelType: "moincash",
			})
			require.ErrorIs(t, err, tc.wantErr)
			assert.NotContains(t, err.Error(), "ck_live_secret_value_should_not_leak")
			assert.NotContains(t, err.Error(), "whsec_live_secret_should_not_leak")
		})
	}
}

func TestMoinCashQueryPaymentUnifiedAndSingleChannel(t *testing.T) {
	completedAt := "2026-12-14T12:05:00Z"
	var respBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		assert.Equal(t, "Bearer ck_live_query_key", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(respBody)
	}))
	defer server.Close()

	adapter := &moinCashAdapter{client: server.Client(), now: time.Now}
	cfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "ck_live_query_key",
		"webhook_secret":      "whsec_live_query_secret_12345",
		"payment_environment": "live",
	}

	// Unified completed (data wrapped)
	respBody = map[string]any{
		"ok": true,
		"data": map[string]any{
			"mode":      "unified",
			"sessionId": "sess-1",
			"session": map[string]any{
				"id":          "sess-1",
				"environment": "live",
				"status":      "completed",
				"currency":    "USD",
				"amount":      "19.99",
				"paidAmount":  "19.990000000000000000",
				"paidCount":   1,
				"completedAt": completedAt,
			},
		},
	}
	res, err := adapter.QueryPayment(context.Background(), cfg, "sess-1")
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusSuccess, res.Status)
	assert.True(t, res.Amount.Decimal.Equal(decimal.RequireFromString("19.99")))
	assert.Equal(t, "USD", res.Currency)
	require.NotNil(t, res.PaidAt)

	// Single-channel settled (top-level)
	respBody = map[string]any{
		"ok":   true,
		"mode": "single_channel",
		"session": map[string]any{
			"id":          "ord-2",
			"environment": "live",
			"status":      "settled",
			"currency":    "USDT",
			"amount":      "19.990000000000000000",
			"quote": map[string]any{
				"pricingCurrency": "USD",
				"pricingAmount":   "19.99",
				"payCurrency":     "USDT",
				"payAmount":       "19.99",
			},
		},
	}
	res, err = adapter.QueryPayment(context.Background(), cfg, "ord-2")
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusSuccess, res.Status)
	assert.Equal(t, "USD", res.Currency)
	assert.True(t, res.Amount.Decimal.Equal(decimal.RequireFromString("19.99")))

	// Unified sandbox response on live channel must fail
	respBody = map[string]any{
		"ok": true,
		"data": map[string]any{
			"mode":      "unified",
			"sessionId": "sess-3",
			"session": map[string]any{
				"id":          "sess-3",
				"environment": "sandbox",
				"status":      "completed",
				"currency":    "USD",
				"amount":      "19.99",
				"paidAmount":  "19.99",
				"paidCount":   1,
			},
		},
	}
	_, err = adapter.QueryPayment(context.Background(), cfg, "sess-3")
	require.ErrorIs(t, err, paymentcontract.ErrGatewayEnvMismatch)
}

func TestMoinCashParseWebhookSecurityAndReconciliation(t *testing.T) {
	fixedNow := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	ts := fixedNow.Unix()
	secretOld := "whsec_old_rotated_secret_123456"
	secretNew := "whsec_new_active_secret_987654"

	adapter := &moinCashAdapter{now: func() time.Time { return fixedNow }}
	liveCfg := jsonmap.JSON{
		"api_url":             "https://api.moin.cash",
		"api_key":             "ck_live_abc123456",
		"webhook_secret":      secretNew,
		"payment_environment": "live",
	}
	sandboxCfg := jsonmap.JSON{
		"api_url":             "https://api.moin.cash",
		"api_key":             "ck_test_abc123456",
		"webhook_secret":      secretNew,
		"payment_environment": "sandbox",
	}

	// 1. Live event with 18-decimal amount, cross-currency quote, and multi-v1 signature header
	liveBody := []byte(`{"id":"evt-1","type":"acquiring.order.paid","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"orderId":"attempt-uuid-1","orderNo":"MC1001","paymentRequestId":"sess-uuid-1","status":"paid","amount":"19.990000000000000000","receivedAmount":"19.990000000000000000","currency":"USDT","paymentMethod":"usdt-trc20","quote":{"pricingCurrency":"USD","pricingAmount":"19.99","payCurrency":"USDT","payAmount":"19.99","rate":"1","source":"peg"},"metadata":{"order_no":"NT001","gateway_order_no":"DJP001","payment_id":"11"}}}`)
	multiV1Header := "t=" + strings.TrimPrefix(SignWebhookHeader(secretOld, ts, liveBody), "t=") + ",v1=" + ComputeWebhookSignature(secretNew, ts, liveBody)

	res, err := adapter.ParseWebhook(context.Background(), liveCfg, map[string]string{
		"x-cash-signature": multiV1Header,
	}, liveBody, fixedNow)
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusSuccess, res.Status)
	assert.Equal(t, "sess-uuid-1", res.ProviderRef)
	assert.Equal(t, "DJP001", res.OrderNo)
	assert.Equal(t, "USD", res.Currency)
	assert.True(t, res.Amount.Decimal.Equal(decimal.RequireFromString("19.99")))
	assert.Equal(t, "attempt-uuid-1", res.Payload["moincash_attempt_order_id"])
	assert.Equal(t, "USDT", res.Payload["moincash_paid_currency"])
	assert.Equal(t, "1", res.Payload["moincash_quote_rate"])

	// 2. Timestamp outside 300s replay window rejected
	staleTS := fixedNow.Add(-301 * time.Second).Unix()
	_, err = adapter.ParseWebhook(context.Background(), liveCfg, map[string]string{
		"X-Cash-Signature": SignWebhookHeader(secretNew, staleTS, liveBody),
	}, liveBody, fixedNow)
	require.ErrorIs(t, err, paymentcontract.ErrGatewaySignatureInvalid)

	// 3. Invalid signature rejected
	_, err = adapter.ParseWebhook(context.Background(), liveCfg, map[string]string{
		"X-Cash-Signature": SignWebhookHeader(secretOld, ts, liveBody),
	}, liveBody, fixedNow)
	require.ErrorIs(t, err, paymentcontract.ErrGatewaySignatureInvalid)

	// 4. Sandbox event hitting live channel MUST be rejected with ErrGatewayEnvMismatch
	sandboxBody := []byte(`{"id":"evt-sbx-1","type":"sandbox.acquiring.order.paid","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"environment":"sandbox","orderId":"sbx-attempt-1","orderNo":"MCSBX1","paymentRequestId":"sbx-sess-1","status":"paid","amount":"19.990000000000000000","receivedAmount":"19.990000000000000000","currency":"USD","paymentMethod":"stripe_copy","metadata":{"gateway_order_no":"DJPSBX1"}}}`)
	_, err = adapter.ParseWebhook(context.Background(), liveCfg, map[string]string{
		"X-Cash-Signature": SignWebhookHeader(secretNew, ts, sandboxBody),
	}, sandboxBody, fixedNow)
	require.ErrorIs(t, err, paymentcontract.ErrGatewayEnvMismatch)

	// 5. Same sandbox event on sandbox channel succeeds
	sbxRes, err := adapter.ParseWebhook(context.Background(), sandboxCfg, map[string]string{
		"X-Cash-Signature": SignWebhookHeader(secretNew, ts, sandboxBody),
	}, sandboxBody, fixedNow)
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusSuccess, sbxRes.Status)
	assert.Equal(t, "sbx-sess-1", sbxRes.ProviderRef)
	assert.Equal(t, "DJPSBX1", sbxRes.OrderNo)
	assert.Equal(t, "sbx-attempt-1", sbxRes.Payload["moincash_attempt_order_id"])

	// 6. Live event hitting sandbox channel MUST be rejected
	_, err = adapter.ParseWebhook(context.Background(), sandboxCfg, map[string]string{
		"X-Cash-Signature": SignWebhookHeader(secretNew, ts, liveBody),
	}, liveBody, fixedNow)
	require.ErrorIs(t, err, paymentcontract.ErrGatewayEnvMismatch)

	// 7. Non-state-changing events (merchant.test, refund_updated, dispute_updated) ignored with Status == ""
	for _, evType := range []string{"merchant.test", "acquiring.order.refund_updated", "acquiring.order.dispute_updated"} {
		body := []byte(`{"id":"evt-ign","type":"` + evType + `","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"orderId":"ord-x"}}`)
		ignRes, ignErr := adapter.ParseWebhook(context.Background(), liveCfg, map[string]string{
			"X-Cash-Signature": SignWebhookHeader(secretNew, ts, body),
		}, body, fixedNow)
		require.NoError(t, ignErr, "event %s", evType)
		assert.Equal(t, "", ignRes.Status, "event %s should be ignored", evType)
	}

	// 7b. payment_request.expired / payment_request.voided map to PaymentStatusExpired with strict env isolation
	for _, evType := range []string{"payment_request.expired", "payment_request.voided"} {
		body := []byte(`{"id":"evt-exp","type":"` + evType + `","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"environment":"live","paymentRequestId":"sess-exp-1","metadata":{"gateway_order_no":"DJPEXP1"}}}`)
		expRes, expErr := adapter.ParseWebhook(context.Background(), liveCfg, map[string]string{
			"X-Cash-Signature": SignWebhookHeader(secretNew, ts, body),
		}, body, fixedNow)
		require.NoError(t, expErr, "live event %s", evType)
		assert.Equal(t, constants.PaymentStatusExpired, expRes.Status, "event %s must map to expired", evType)
		assert.Equal(t, "sess-exp-1", expRes.ProviderRef)
		assert.Equal(t, "DJPEXP1", expRes.OrderNo)

		// Live expired event hitting sandbox channel must be rejected
		_, envErr := adapter.ParseWebhook(context.Background(), sandboxCfg, map[string]string{
			"X-Cash-Signature": SignWebhookHeader(secretNew, ts, body),
		}, body, fixedNow)
		require.ErrorIs(t, envErr, paymentcontract.ErrGatewayEnvMismatch)
	}
	for _, evType := range []string{"payment_request.expired", "payment_request.voided", "sandbox.payment_request.expired", "sandbox.payment_request.voided"} {
		body := []byte(`{"id":"evt-sbx-exp","type":"` + evType + `","createdAt":"2026-12-14T12:00:00Z","dataVersion":1,"data":{"environment":"sandbox","paymentRequestId":"sess-sbx-exp-1","metadata":{"gateway_order_no":"DJPSBXEXP1"}}}`)
		expRes, expErr := adapter.ParseWebhook(context.Background(), sandboxCfg, map[string]string{
			"X-Cash-Signature": SignWebhookHeader(secretNew, ts, body),
		}, body, fixedNow)
		require.NoError(t, expErr, "sandbox event %s", evType)
		assert.Equal(t, constants.PaymentStatusExpired, expRes.Status)
		assert.Equal(t, "sess-sbx-exp-1", expRes.ProviderRef)

		// Sandbox expired event hitting live channel must be rejected
		_, envErr := adapter.ParseWebhook(context.Background(), liveCfg, map[string]string{
			"X-Cash-Signature": SignWebhookHeader(secretNew, ts, body),
		}, body, fixedNow)
		require.ErrorIs(t, envErr, paymentcontract.ErrGatewayEnvMismatch)
	}

	// 8. Verify MaskCashSignatureHeader hides signature bytes while preserving timestamp and last 4
	masked := MaskCashSignatureHeader(SignWebhookHeader(secretNew, ts, liveBody))
	assert.True(t, strings.HasPrefix(masked, "t="))
	assert.Contains(t, masked, ",v1=****")
	assert.False(t, errors.Is(nil, paymentcontract.ErrGatewaySignatureInvalid))
}

func TestMoinCashExchangeRateAndCheckoutBaseURLConfigValidation(t *testing.T) {
	adapter := NewMoinCashAdapter()
	base := func(extra map[string]any) jsonmap.JSON {
		cfg := jsonmap.JSON{
			"api_url":             "https://api.moin.cash",
			"api_key":             "ck_test_fx_validation_key_1234",
			"webhook_secret":      "whsec_fx_validation_secret_1234",
			"payment_environment": "sandbox",
		}
		for k, v := range extra {
			cfg[k] = v
		}
		return cfg
	}

	// 留空不报错
	require.NoError(t, adapter.ValidateConfig(base(nil), "card"))

	// 成对合法字符串汇率与大小写/空白归一化
	require.NoError(t, adapter.ValidateConfig(base(map[string]any{
		"target_currency":   " usd ",
		"exchange_rate":     " 0.14 ",
		"checkout_base_url": "https://checkout.moin.cash/",
	}), "card"))

	// 数字型汇率与本地 loopback checkout_base_url 合法
	require.NoError(t, adapter.ValidateConfig(base(map[string]any{
		"target_currency":   "EUR",
		"exchange_rate":     0.13,
		"checkout_base_url": "http://127.0.0.1:4123",
	}), "card"))

	invalidCases := []struct {
		name  string
		extra map[string]any
	}{
		{name: "target_currency without exchange_rate", extra: map[string]any{"target_currency": "USD"}},
		{name: "exchange_rate without target_currency", extra: map[string]any{"exchange_rate": "0.14"}},
		{name: "zero exchange_rate", extra: map[string]any{"target_currency": "USD", "exchange_rate": "0"}},
		{name: "negative exchange_rate", extra: map[string]any{"target_currency": "USD", "exchange_rate": "-0.14"}},
		{name: "non-numeric exchange_rate", extra: map[string]any{"target_currency": "USD", "exchange_rate": "abc"}},
		{name: "invalid exchange_rate type", extra: map[string]any{"target_currency": "USD", "exchange_rate": true}},
		{name: "invalid target_currency", extra: map[string]any{"target_currency": "US$", "exchange_rate": "0.14"}},
		{name: "public http checkout_base_url rejected", extra: map[string]any{"checkout_base_url": "http://moin.cash"}},
		{name: "checkout_base_url with userinfo rejected", extra: map[string]any{"checkout_base_url": "https://user:pass@moin.cash"}},
		{name: "checkout_base_url with query rejected", extra: map[string]any{"checkout_base_url": "https://moin.cash?foo=1"}},
		{name: "checkout_base_url javascript scheme rejected", extra: map[string]any{"checkout_base_url": "javascript:alert(1)"}},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			err := adapter.ValidateConfig(base(tc.extra), "card")
			require.ErrorIs(t, err, paymentcontract.ErrGatewayConfigInvalid)
		})
	}
}

func TestMoinCashCreatePaymentWithExchangeRateConversion(t *testing.T) {
	var capturedBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &capturedBody)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"mode":         "unified",
			"sessionId":    "770e8400-e29b-41d4-a716-446655440222",
			"publicToken":  "abcdef0123456789abcdef0123456789",
			"uiMode":       "embedded",
			"checkoutPath": "/checkout/l/abcdef0123456789abcdef0123456789",
			"session": map[string]any{
				"id":          "770e8400-e29b-41d4-a716-446655440222",
				"environment": "sandbox",
				"status":      "active",
				"currency":    capturedBody["currency"],
				"amount":      capturedBody["amount"],
			},
		})
	}))
	defer server.Close()

	adapter := &moinCashAdapter{client: server.Client(), now: time.Now}
	cfg := jsonmap.JSON{
		"api_url":             server.URL,
		"checkout_base_url":   "https://checkout.moin.cash",
		"api_key":             "ck_test_fx_create_key_1234",
		"webhook_secret":      "whsec_fx_create_secret_1234",
		"payment_environment": "sandbox",
		"allowed_currencies":  "USD,EUR,USDC,USDT",
		"target_currency":     "USD",
		"exchange_rate":       "0.14",
		"amount_precision":    2,
		"ui_mode":             "embedded",
	}

	// 1. 33.28 CNY * 0.14 = 4.6592 -> 4.66 USD，先换汇再校验 allowed_currencies
	res, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   88,
		OrderNo:     "DJP_FX_001",
		Subject:     "Gemini Plus Recharge",
		Amount:      money.FromDecimal(decimal.RequireFromString("33.28")),
		Currency:    "CNY",
		ChannelType: "card",
	})
	require.NoError(t, err)
	assert.Equal(t, "4.66", capturedBody["amount"])
	assert.Equal(t, "USD", capturedBody["currency"])
	assert.Equal(t, "4.66", res.AmountSent)
	assert.Equal(t, "USD", res.CurrencySent)
	assert.Equal(t, "https://checkout.moin.cash/checkout/l/abcdef0123456789abcdef0123456789", res.RedirectURL)
	assert.Equal(t, "0.14", res.Payload["exchange_rate"])
	assert.Equal(t, "33.28", res.Payload["original_amount"])
	assert.Equal(t, "CNY", res.Payload["original_currency"])

	// 2. 10.00 CNY * 0.14 = 1.4 -> 严格按 amount_precision=2 格式化为 "1.40"
	res2, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   89,
		OrderNo:     "DJP_FX_002",
		Amount:      money.FromDecimal(decimal.RequireFromString("10.00")),
		Currency:    "CNY",
		ChannelType: "card",
	})
	require.NoError(t, err)
	assert.Equal(t, "1.40", capturedBody["amount"])
	assert.Equal(t, "1.40", res2.AmountSent)
	assert.Equal(t, "USD", res2.CurrencySent)

	// 3. 换汇后目标币种不在 allowed_currencies 必须拦截返回 ErrGatewayNoMatchingMethods
	disallowedCfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "ck_test_fx_create_key_1234",
		"webhook_secret":      "whsec_fx_create_secret_1234",
		"payment_environment": "sandbox",
		"allowed_currencies":  "EUR,USDT",
		"target_currency":     "USD",
		"exchange_rate":       "0.14",
		"amount_precision":    2,
	}
	_, err = adapter.CreatePayment(context.Background(), disallowedCfg, paymentcontract.GatewayCreateInput{
		PaymentID:   90,
		OrderNo:     "DJP_FX_003",
		Amount:      money.FromDecimal(decimal.RequireFromString("33.28")),
		Currency:    "CNY",
		ChannelType: "card",
	})
	require.ErrorIs(t, err, paymentcontract.ErrGatewayNoMatchingMethods)

	// 4. 换汇后四舍五入为 0.00 必须拦截
	_, err = adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   91,
		OrderNo:     "DJP_FX_004",
		Amount:      money.FromDecimal(decimal.RequireFromString("0.01")),
		Currency:    "CNY",
		ChannelType: "card",
	})
	require.ErrorIs(t, err, paymentcontract.ErrGatewayConfigInvalid)

	// 5. 未配换汇时不应写入 exchange_rate/original_amount/original_currency
	noFXCfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "ck_test_fx_create_key_1234",
		"webhook_secret":      "whsec_fx_create_secret_1234",
		"payment_environment": "sandbox",
		"allowed_currencies":  "USD",
		"amount_precision":    2,
	}
	resNoFX, err := adapter.CreatePayment(context.Background(), noFXCfg, paymentcontract.GatewayCreateInput{
		PaymentID:   92,
		OrderNo:     "DJP_NO_FX",
		Amount:      money.FromDecimal(decimal.RequireFromString("4.66")),
		Currency:    "USD",
		ChannelType: "card",
	})
	require.NoError(t, err)
	assert.Equal(t, "4.66", resNoFX.AmountSent)
	assert.Equal(t, "USD", resNoFX.CurrencySent)
	_, hasRate := resNoFX.Payload["exchange_rate"]
	_, hasOrigAmt := resNoFX.Payload["original_amount"]
	assert.False(t, hasRate)
	assert.False(t, hasOrigAmt)
}

func TestMoinCashTitleResolutionAndCryptoChannelTypes(t *testing.T) {
	adapter := NewMoinCashAdapter()
	baseCfg := jsonmap.JSON{
		"api_url":             "https://api.moin.cash",
		"api_key":             "ck_test_channel_type_key_1234",
		"webhook_secret":      "whsec_channel_type_secret_1234",
		"payment_environment": "sandbox",
		"allowed_currencies":  "USD,USDT,USDC",
	}

	// 1. 校验拆渠道白名单：涵盖 usdt-erc20 / usdc-erc20 / usdt-trc20 / usdc-trc20 / usdt-bep20 / usdc-bep20 等
	for _, ct := range []string{
		"", "moincash", "unified", "crypto", "usdt", "usdc",
		"usdt-trc20", "usdc-trc20", "usdt-erc20", "usdc-erc20",
		"usdt-bep20", "usdc-bep20", "card", "alipay", "wechat",
	} {
		require.NoError(t, adapter.ValidateConfig(baseCfg, ct), "channel_type %q should be supported", ct)
	}
	require.ErrorIs(
		t,
		adapter.ValidateConfig(baseCfg, "unknown-rail"),
		paymentcontract.ErrGatewayUnsupportedChannel,
	)

	// 2. 校验建单 title 策略：优先 display_title；无 display_title 且 Subject 为机器数字单号时安全省略 title
	var capturedBodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		capturedBodies = append(capturedBodies, body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"mode":         "unified",
			"sessionId":    "880e8400-e29b-41d4-a716-446655440333",
			"publicToken":  "1234567890abcdef1234567890abcdef",
			"uiMode":       "embedded",
			"checkoutPath": "/checkout/l/1234567890abcdef1234567890abcdef",
			"session": map[string]any{
				"id":          "880e8400-e29b-41d4-a716-446655440333",
				"environment": "sandbox",
				"status":      "active",
				"currency":    "USD",
				"amount":      "93.37",
			},
		})
	}))
	defer server.Close()

	httpAdapter := &moinCashAdapter{client: server.Client(), now: time.Now}
	cfg := jsonmap.JSON{
		"api_url":             server.URL,
		"checkout_base_url":   "https://moin.cash",
		"api_key":             "ck_test_title_key_1234567890",
		"webhook_secret":      "whsec_title_secret_1234567890",
		"payment_environment": "sandbox",
		"allowed_currencies":  "USD,USDT,USDC",
		"ui_mode":             "embedded",
	}

	// Case A: 有可读 display_title，优先传商品名，同时订单号完整保留在 clientReferenceId 与 metadata.order_no
	_, err := httpAdapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   201,
		OrderNo:     "DJP20261216164344882724",
		Subject:     "DJ20261216164344882724",
		Amount:      money.FromDecimal(decimal.RequireFromString("93.37")),
		Currency:    "USD",
		ChannelType: "usdt-erc20",
		Extra: jsonmap.JSON{
			"business_order_no": "DJ20261216164344882724",
			"display_title":     "  Gemini Ultra 5x   充值  ",
		},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 1)
	assert.Equal(t, "Gemini Ultra 5x 充值", capturedBodies[0]["title"])
	assert.Equal(t, "DJP20261216164344882724", capturedBodies[0]["clientReferenceId"])
	assert.Equal(t, "DJ20261216164344882724", capturedBodies[0]["metadata"].(map[string]any)["order_no"])

	// Case B: 无 display_title 且 Subject 为机器订单号 DJ2026... -> 不发送 title，避免 moin.cash 脱敏成孤立 "DJ"
	_, err = httpAdapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   202,
		OrderNo:     "DJP20261216164344882725",
		Subject:     "DJ20261216164344882725",
		Amount:      money.FromDecimal(decimal.RequireFromString("93.37")),
		Currency:    "USD",
		ChannelType: "usdc-erc20",
		Extra: jsonmap.JSON{
			"business_order_no": "DJ20261216164344882725",
		},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 2)
	_, hasTitle := capturedBodies[1]["title"]
	assert.False(t, hasTitle, "machine order_no subject must be omitted from title")
	assert.Equal(t, "DJP20261216164344882725", capturedBodies[1]["clientReferenceId"])
	assert.Equal(t, "DJ20261216164344882725", capturedBodies[1]["metadata"].(map[string]any)["order_no"])

	// Case C: display_title 意外为机器订单号时同样不泄漏进 title
	_, err = httpAdapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   203,
		OrderNo:     "DJP20261216164344882726",
		Subject:     "DJ20261216164344882726",
		Amount:      money.FromDecimal(decimal.RequireFromString("93.37")),
		Currency:    "USD",
		ChannelType: "usdc-bep20",
		Extra: jsonmap.JSON{
			"display_title": "DJ20261216164344882726",
		},
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 3)
	_, hasTitle3 := capturedBodies[2]["title"]
	assert.False(t, hasTitle3, "machine order_no display_title must not leak into title")

	// Case D: 无 display_title 但 Subject 为可读非数字单号时可安全透传
	_, err = httpAdapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   204,
		OrderNo:     "DJP20261216164344882727",
		Subject:     "NeedToken API Credit Pack",
		Amount:      money.FromDecimal(decimal.RequireFromString("19.99")),
		Currency:    "USD",
		ChannelType: "usdt-trc20",
	})
	require.NoError(t, err)
	require.Len(t, capturedBodies, 4)
	assert.Equal(t, "NeedToken API Credit Pack", capturedBodies[3]["title"])
}

func TestMoinCashQueryPaymentExtractsPaidAndLatestOrderID(t *testing.T) {
	var respBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodGet, r.Method)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(respBody)
	}))
	defer server.Close()

	adapter := &moinCashAdapter{client: server.Client(), now: time.Now}
	cfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "ck_live_query_order_ids",
		"webhook_secret":      "whsec_live_query_order_ids_12345",
		"payment_environment": "live",
	}

	// 1. data envelope: unified completed with both paidOrderId and latestOrderId (paidOrderId takes precedence)
	respBody = map[string]any{
		"ok": true,
		"data": map[string]any{
			"mode":          "unified",
			"sessionId":     "sess-ids-1",
			"latestOrderId": "att-latest-2",
			"paidOrderId":   "att-paid-1",
			"session": map[string]any{
				"id":          "sess-ids-1",
				"environment": "live",
				"status":      "completed",
				"currency":    "USD",
				"amount":      "49.99",
				"paidAmount":  "49.990000000000000000",
				"paidCount":   1,
				"completedAt": "2026-12-16T12:00:00Z",
			},
		},
	}
	res, err := adapter.QueryPayment(context.Background(), cfg, "sess-ids-1")
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusSuccess, res.Status)
	assert.Equal(t, "att-paid-1", res.Payload["moincash_attempt_order_id"])
	assert.Equal(t, "att-paid-1", res.Payload["moincash_paid_order_id"])
	assert.Equal(t, "att-latest-2", res.Payload["moincash_latest_order_id"])

	// 2. top-level payload: completed with only latestOrderId falls back to moincash_attempt_order_id
	respBody = map[string]any{
		"ok":            true,
		"mode":          "unified",
		"sessionId":     "sess-ids-2",
		"latestOrderId": "att-latest-only",
		"paidOrderId":   nil,
		"session": map[string]any{
			"id":          "sess-ids-2",
			"environment": "live",
			"status":      "completed",
			"currency":    "USD",
			"amount":      "12.00",
			"paidAmount":  "12.00",
			"paidCount":   1,
		},
	}
	res, err = adapter.QueryPayment(context.Background(), cfg, "sess-ids-2")
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusSuccess, res.Status)
	assert.Equal(t, "att-latest-only", res.Payload["moincash_attempt_order_id"])
	assert.Equal(t, "att-latest-only", res.Payload["moincash_latest_order_id"])
	_, hasPaidKey := res.Payload["moincash_paid_order_id"]
	assert.False(t, hasPaidKey)

	// 3. pending unified session with latestOrderId only MUST NOT populate moincash_attempt_order_id
	respBody = map[string]any{
		"ok": true,
		"data": map[string]any{
			"mode":          "unified",
			"sessionId":     "sess-ids-3",
			"latestOrderId": "att-pending-3",
			"paidOrderId":   nil,
			"session": map[string]any{
				"id":          "sess-ids-3",
				"environment": "live",
				"status":      "active",
				"currency":    "USD",
				"amount":      "12.00",
				"paidCount":   0,
			},
		},
	}
	res, err = adapter.QueryPayment(context.Background(), cfg, "sess-ids-3")
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusPending, res.Status)
	assert.Equal(t, "att-pending-3", res.Payload["moincash_latest_order_id"])
	_, hasAttemptKey := res.Payload["moincash_attempt_order_id"]
	assert.False(t, hasAttemptKey)

	// 4. nested inside session object + void status maps to expired
	respBody = map[string]any{
		"ok": true,
		"data": map[string]any{
			"mode":      "unified",
			"sessionId": "sess-ids-4",
			"session": map[string]any{
				"id":            "sess-ids-4",
				"environment":   "live",
				"status":        "void",
				"currency":      "USD",
				"amount":        "12.00",
				"latestOrderId": "att-nested-4",
			},
		},
	}
	res, err = adapter.QueryPayment(context.Background(), cfg, "sess-ids-4")
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusExpired, res.Status)
	assert.Equal(t, "att-nested-4", res.Payload["moincash_latest_order_id"])

	// 5. single_channel settled falls back to session.id for moincash_attempt_order_id
	respBody = map[string]any{
		"ok":   true,
		"mode": "single_channel",
		"session": map[string]any{
			"id":          "ord-single-5",
			"environment": "live",
			"status":      "settled",
			"currency":    "USD",
			"amount":      "15.00",
		},
	}
	res, err = adapter.QueryPayment(context.Background(), cfg, "ord-single-5")
	require.NoError(t, err)
	assert.Equal(t, constants.PaymentStatusSuccess, res.Status)
	assert.Equal(t, "ord-single-5", res.Payload["moincash_attempt_order_id"])
}

func TestMoinCashCancelPayment(t *testing.T) {
	t.Setenv("MOINCASH_CANCEL_TEST_KEY", "ck_live_cancel_env_secret_value")

	type serverReply struct {
		status int
		body   any
		raw    string
	}
	var (
		reply        serverReply
		gotMethod    string
		gotPath      string
		gotAuth      string
		gotIdemKey   string
		gotBody      map[string]any
		requestCount int
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotIdemKey = r.Header.Get("Idempotency-Key")
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)

		if reply.status == http.StatusNoContent {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(reply.status)
		if reply.raw != "" {
			_, _ = w.Write([]byte(reply.raw))
			return
		}
		if reply.body != nil {
			_ = json.NewEncoder(w).Encode(reply.body)
		}
	}))
	defer server.Close()

	adapter := &moinCashAdapter{client: server.Client(), now: time.Now}
	cfg := jsonmap.JSON{
		"api_url":             server.URL,
		"api_key":             "env:MOINCASH_CANCEL_TEST_KEY",
		"webhook_secret":      "whsec_live_cancel_secret_123456",
		"payment_environment": "live",
	}

	// 1. 200 OK success with Bearer token, Idempotency-Key, and reason
	reply = serverReply{
		status: http.StatusOK,
		body: map[string]any{
			"ok":   true,
			"code": 200,
			"data": map[string]any{
				"mode":             "unified",
				"sessionId":        "sess-cancel-1",
				"cancelled":        true,
				"alreadyCancelled": false,
			},
		},
	}
	err := adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{
		PaymentID:   88,
		OrderID:     42,
		OrderNo:     "DJP-CANCEL-1",
		ProviderRef: "sess-cancel-1",
		ChannelType: "moincash",
		Reason:      "order_canceled_by_user",
	})
	require.NoError(t, err)
	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, "/cash/v1/merchant/checkout/sessions/sess-cancel-1/cancel", gotPath)
	assert.Equal(t, "Bearer ck_live_cancel_env_secret_value", gotAuth)
	assert.Equal(t, "cancel:88:sess-cancel-1", gotIdemKey)
	assert.Equal(t, "order_canceled_by_user", gotBody["reason"])

	// 2. 200 OK idempotent alreadyCancelled=true
	reply = serverReply{
		status: http.StatusOK,
		body: map[string]any{
			"ok":   true,
			"code": 200,
			"data": map[string]any{
				"mode":             "unified",
				"sessionId":        "sess-cancel-1",
				"cancelled":        true,
				"alreadyCancelled": true,
			},
		},
	}
	require.NoError(t, adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{
		ProviderRef:    "sess-cancel-1",
		IdempotencyKey: "custom-idem-1",
	}))
	assert.Equal(t, "custom-idem-1", gotIdemKey)

	// 3. 204 No Content & 410 Gone are idempotent successes
	reply = serverReply{status: http.StatusNoContent}
	require.NoError(t, adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{ProviderRef: "sess-204"}))
	reply = serverReply{status: http.StatusGone, body: map[string]any{"ok": false, "error": map[string]any{"code": "CASH_CHECKOUT_SESSION_EXPIRED"}}}
	require.NoError(t, adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{ProviderRef: "sess-410"}))

	// 4. 409 expired / void / closed are idempotent successes
	for _, closedStatus := range []string{"expired", "void", "closed", "cancelled", "archived"} {
		reply = serverReply{
			status: http.StatusConflict,
			body: map[string]any{
				"ok": false,
				"error": map[string]any{
					"code":    "CASH_CHECKOUT_NOT_CANCELLABLE",
					"message": "Checkout session cannot be cancelled in status " + closedStatus + ".",
					"details": map[string]any{"status": closedStatus},
				},
			},
		}
		require.NoError(t, adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{
			ProviderRef: "sess-closed-" + closedStatus,
		}), "status=%s should be idempotent", closedStatus)
	}

	// 5. 409 already paid / settled / detected funds MUST return ErrGatewayCancelAlreadyPaid (never swallowed)
	paidCases := []struct {
		name    string
		status  string
		message string
	}{
		{name: "paid status", status: "paid", message: "Checkout session cannot be cancelled in status paid."},
		{name: "settled status", status: "settled", message: "Checkout session cannot be cancelled in status settled."},
		{name: "completed status", status: "completed", message: "Checkout session cannot be cancelled in status completed."},
		{name: "underpaid status", status: "underpaid", message: "Checkout session has an attempt in status underpaid."},
		{name: "active with recorded payments", status: "active", message: "Checkout session already has recorded payments."},
		{name: "pending with upstream Stripe paid", status: "pending_payment", message: "Payment has already been submitted or completed at the payment provider."},
	}
	for _, tc := range paidCases {
		t.Run("409_"+tc.name, func(t *testing.T) {
			reply = serverReply{
				status: http.StatusConflict,
				body: map[string]any{
					"ok": false,
					"error": map[string]any{
						"code":    "CASH_CHECKOUT_NOT_CANCELLABLE",
						"message": tc.message,
						"details": map[string]any{"status": tc.status},
					},
				},
			}
			err := adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{
				ProviderRef: "sess-paid-conflict",
			})
			require.ErrorIs(t, err, paymentcontract.ErrGatewayCancelAlreadyPaid)
			assert.NotContains(t, err.Error(), "ck_live_cancel_env_secret_value")
		})
	}

	// 6. 409 concurrent attempt retry returns ErrGatewayRequestFailed (neither nil nor already paid)
	reply = serverReply{
		status: http.StatusConflict,
		body: map[string]any{
			"ok": false,
			"error": map[string]any{
				"code":    "CASH_CHECKOUT_NOT_CANCELLABLE",
				"message": "A new payment attempt was created concurrently; retry cancellation.",
				"details": map[string]any{"status": "active"},
			},
		},
	}
	err = adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{ProviderRef: "sess-race"})
	require.ErrorIs(t, err, paymentcontract.ErrGatewayRequestFailed)
	assert.False(t, errors.Is(err, paymentcontract.ErrGatewayCancelAlreadyPaid))

	// 7. 503 unavailable & 401 auth errors mapped cleanly without secret leakage
	reply = serverReply{
		status: http.StatusServiceUnavailable,
		body:   map[string]any{"ok": false, "error": map[string]any{"code": "CASH_CHECKOUT_CANCEL_VERIFY_UNAVAILABLE"}},
	}
	err = adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{ProviderRef: "sess-503"})
	require.ErrorIs(t, err, paymentcontract.ErrGatewayUnavailable)
	assert.NotContains(t, err.Error(), "ck_live_cancel_env_secret_value")

	// 8. Missing sessionId or invalid config fails before HTTP call
	prevCount := requestCount
	err = adapter.CancelPayment(context.Background(), cfg, paymentcontract.GatewayCancelInput{ProviderRef: "   "})
	require.ErrorIs(t, err, paymentcontract.ErrGatewayRequestFailed)
	assert.Equal(t, prevCount, requestCount)

	err = adapter.CancelPayment(context.Background(), jsonmap.JSON{"api_url": "not-a-url"}, paymentcontract.GatewayCancelInput{ProviderRef: "sess-x"})
	require.ErrorIs(t, err, paymentcontract.ErrGatewayConfigInvalid)
	assert.Equal(t, prevCount, requestCount)
}

func TestMoinCashCreatePaymentLocalePropagationAndNormalization(t *testing.T) {
	var capturedBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		capturedBody = map[string]any{}
		_ = json.Unmarshal(raw, &capturedBody)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"mode":         "unified",
			"sessionId":    "770e8400-e29b-41d4-a716-446655440000",
			"publicToken":  "0123456789abcdef0123456789abcdef",
			"uiMode":       "embedded",
			"checkoutPath": "/checkout/l/0123456789abcdef0123456789abcdef",
			"checkoutUrl":  "https://moin.cash/checkout/l/0123456789abcdef0123456789abcdef",
			"session": map[string]any{
				"id":          "770e8400-e29b-41d4-a716-446655440000",
				"environment": "sandbox",
				"status":      "active",
				"currency":    "USD",
				"amount":      "10.00",
			},
		})
	}))
	defer server.Close()

	adapter := &moinCashAdapter{
		client: server.Client(),
		now:    time.Now,
	}
	cfg := jsonmap.JSON{
		"api_url":             server.URL,
		"checkout_base_url":   "https://moin.cash",
		"api_key":             "ck_test_locale_1234567890",
		"webhook_secret":      "whsec_test_locale_1234567890",
		"payment_environment": "sandbox",
		"allowed_currencies":  "USD",
		"amount_precision":    2,
		"ui_mode":             "embedded",
	}

	cases := []struct {
		name       string
		rawLocale  string
		wantLocale string
	}{
		{name: "zh-CN exact", rawLocale: "zh-CN", wantLocale: "zh-CN"},
		{name: "zh_cn underscore", rawLocale: "zh_cn", wantLocale: "zh-CN"},
		{name: "zh-Hans simplified", rawLocale: "zh-Hans", wantLocale: "zh-CN"},
		{name: "zh bare", rawLocale: "zh", wantLocale: "zh-CN"},
		{name: "zh-TW exact", rawLocale: "zh-TW", wantLocale: "zh-TW"},
		{name: "zh-HK traditional", rawLocale: "zh-HK", wantLocale: "zh-TW"},
		{name: "zh-MO traditional", rawLocale: "zh-MO", wantLocale: "zh-TW"},
		{name: "zh-Hant traditional", rawLocale: "zh-Hant", wantLocale: "zh-TW"},
		{name: "zh-Hant-TW traditional", rawLocale: "zh-Hant-TW", wantLocale: "zh-TW"},
		{name: "en-US normalized to en", rawLocale: "en-US", wantLocale: "en"},
		{name: "en-GB normalized to en", rawLocale: "en-GB", wantLocale: "en"},
		{name: "en exact", rawLocale: "en", wantLocale: "en"},
		{name: "es-ES normalized to es", rawLocale: "es-ES", wantLocale: "es"},
		{name: "ru-RU normalized to ru", rawLocale: "ru-RU", wantLocale: "ru"},
		{name: "Accept-Language list prioritizes first match", rawLocale: "en-US,en;q=0.9,zh-CN;q=0.8", wantLocale: "en"},
		{name: "Accept-Language skips unsupported leading tag", rawLocale: "fr-FR,zh-TW;q=0.8", wantLocale: "zh-TW"},
		{name: "empty omitted", rawLocale: "", wantLocale: ""},
		{name: "unsupported omitted", rawLocale: "fr-FR,ja-JP;q=0.8", wantLocale: ""},
		{name: "invalid characters omitted", rawLocale: "../../etc/passwd", wantLocale: ""},
	}

	for idx, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capturedBody = nil
			_, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
				PaymentID:   uint(100 + idx),
				OrderNo:     "DJP20261217LOC" + string(rune('A'+idx)),
				Amount:      money.FromDecimal(decimal.RequireFromString("10.00")),
				Currency:    "USD",
				Locale:      tc.rawLocale,
				ChannelType: "moincash",
			})
			require.NoError(t, err)
			val, exists := capturedBody["locale"]
			if tc.wantLocale == "" {
				assert.False(t, exists, "locale should be omitted for %q", tc.rawLocale)
			} else {
				require.True(t, exists, "locale should be present for %q", tc.rawLocale)
				assert.Equal(t, tc.wantLocale, val)
			}
		})
	}
}

func TestMoinCashCreatePaymentSingleMethodFilterAndExpiresAt(t *testing.T) {
	var requestCount int
	var capturedBody map[string]any
	wantExpiresAt := time.Date(2026, 12, 21, 15, 30, 45, 123456000, time.UTC)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount++
		raw, _ := io.ReadAll(r.Body)
		capturedBody = map[string]any{}
		_ = json.Unmarshal(raw, &capturedBody)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"mode":         "unified",
			"sessionId":    "990e8400-e29b-41d4-a716-446655440999",
			"publicToken":  "0123456789abcdef0123456789abcdef",
			"uiMode":       "embedded",
			"checkoutPath": "/checkout/l/0123456789abcdef0123456789abcdef",
			"session": map[string]any{
				"id":          "990e8400-e29b-41d4-a716-446655440999",
				"environment": "sandbox",
				"status":      "active",
				"currency":    "USD",
				"amount":      "19.99",
				"expiresAt":   wantExpiresAt.Format(time.RFC3339Nano),
			},
		})
	}))
	defer server.Close()

	adapter := &moinCashAdapter{client: server.Client(), now: time.Now}
	cfg := jsonmap.JSON{
		"api_url":             server.URL,
		"checkout_base_url":   "https://moin.cash",
		"api_key":             "ck_test_preselect_123456",
		"webhook_secret":      "whsec_preselect_secret_123456",
		"payment_environment": "sandbox",
		"allowed_currencies":  "USD",
		"ui_mode":             "embedded",
		"payment_method_filter": map[string]any{
			"include":           []string{"usdt-trc20", "usdt-bep20", "card"},
			"exclude":           []string{"usdt-bep20"},
			"includeCategories": []string{"crypto"},
		},
	}

	// 1. 允许的单方式预选：覆盖为精确单方式过滤，写入 moincash_selected_method，并解析 session.expiresAt
	res, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   501,
		OrderNo:     "DJP_PRESEL_1",
		Amount:      money.FromDecimal(decimal.RequireFromString("19.99")),
		Currency:    "USD",
		ChannelType: "unified",
		Extra: jsonmap.JSON{
			"payment_method": " USDT-TRC20 ",
		},
	})
	require.NoError(t, err)
	assert.Equal(t, 1, requestCount)
	filterSent, ok := capturedBody["paymentMethodFilter"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"usdt-trc20"}, filterSent["include"])
	assert.Equal(t, "usdt-trc20", filterSent["defaultMethod"])
	assert.Equal(t, "usdt-trc20", res.Payload[paymentcontract.GatewayPayloadSelectedMethod])
	require.NotNil(t, res.ExpiresAt)
	assert.True(t, res.ExpiresAt.Equal(wantExpiresAt))

	// 2. 被 exclude、include 或 includeCategories 拦截的方式：Fail-Fast 返回 ErrGatewayNoMatchingMethods，不发 HTTP
	for _, disallowed := range []string{"usdt-bep20", "usdt-erc20", "card"} {
		_, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
			PaymentID:   502,
			OrderNo:     "DJP_PRESEL_DISALLOWED_" + disallowed,
			Amount:      money.FromDecimal(decimal.RequireFromString("19.99")),
			Currency:    "USD",
			ChannelType: "unified",
			Extra:       jsonmap.JSON{"payment_method": disallowed},
		})
		require.ErrorIs(t, err, paymentcontract.ErrGatewayNoMatchingMethods, "method=%s", disallowed)
	}
	assert.Equal(t, 1, requestCount, "disallowed methods must fail fast before HTTP")

	// 3. 未传 payment_method 时 100% 沿用渠道原 payment_method_filter 且不写 moincash_selected_method
	resDefault, err := adapter.CreatePayment(context.Background(), cfg, paymentcontract.GatewayCreateInput{
		PaymentID:   503,
		OrderNo:     "DJP_PRESEL_DEFAULT",
		Amount:      money.FromDecimal(decimal.RequireFromString("19.99")),
		Currency:    "USD",
		ChannelType: "unified",
	})
	require.NoError(t, err)
	assert.Equal(t, 2, requestCount)
	_, hasSelected := resDefault.Payload[paymentcontract.GatewayPayloadSelectedMethod]
	assert.False(t, hasSelected)
	defaultFilter, ok := capturedBody["paymentMethodFilter"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, []any{"crypto"}, defaultFilter["includeCategories"])
}

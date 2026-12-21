package orderhttp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	orderhttp "github.com/dujiao-next/internal/modules/order/transport/http"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type stubOrderCreateService struct{}

func (stubOrderCreateService) CreateOrder(orderhttp.CreateOrderInput) (*orderdomain.Order, error) {
	return &orderdomain.Order{ID: 11, OrderNo: "NT20261214EMBED01", Currency: "USD"}, nil
}

func (stubOrderCreateService) CreateGuestOrder(orderhttp.CreateGuestOrderInput) (*orderdomain.Order, error) {
	return &orderdomain.Order{ID: 12, OrderNo: "NT20261214EMBED02", Currency: "USD"}, nil
}

type stubOrderPaymentCreator struct {
	payment *paymentdomain.Payment
}

func (s stubOrderPaymentCreator) CreatePayment(orderhttp.CreatePaymentInput) (*orderhttp.CreatePaymentResult, error) {
	return &orderhttp.CreatePaymentResult{
		Payment:          s.payment,
		OnlinePayAmount:  money.FromDecimal(decimal.RequireFromString("19.99")),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
	}, nil
}

func TestCreateAndPayExposesEmbeddedMoinCashFieldsWithoutLeakingSecrets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const publicToken = "0123456789abcdef0123456789abcdef"
	const secretAPIKey = "ck_live_do_not_leak_in_create_and_pay"

	embeddedPayment := &paymentdomain.Payment{
		ID:              99,
		OrderID:         11,
		ChannelID:       5,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		PayURL:          "https://moin.cash/checkout/l/" + publicToken,
		ProviderPayload: jsonmap.JSON{
			"moincash_public_token": publicToken,
			"moincash_ui_mode":      "embedded",
			"api_key":               secretAPIKey,
			"webhook_secret":        "whsec_never_expose",
		},
	}

	handler := orderhttp.NewCreateHandler(stubOrderCreateService{}, nil, nil, stubOrderPaymentCreator{payment: embeddedPayment})
	for _, tc := range []struct {
		name string
		fn   gin.HandlerFunc
		body string
	}{
		{
			name: "member create-and-pay",
			fn:   handler.CreateOrderAndPay,
			body: `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"channel_id":5}`,
		},
		{
			name: "guest create-and-pay",
			fn:   handler.CreateGuestOrderAndPay,
			body: `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"email":"buyer@example.com","order_password":"secret-password","channel_id":5}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Next() })
			router.POST("/create-and-pay", tc.fn)

			req := httptest.NewRequest(http.MethodPost, "/create-and-pay", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			raw := rec.Body.String()
			if strings.Contains(raw, secretAPIKey) || strings.Contains(raw, "webhook_secret") {
				t.Fatalf("create-and-pay leaked sensitive field: %s", raw)
			}

			var envelope struct {
				StatusCode int            `json:"status_code"`
				Data       map[string]any `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if envelope.StatusCode != 0 {
				t.Fatalf("status_code = %d, want 0; body=%s", envelope.StatusCode, raw)
			}
			if envelope.Data["client_secret"] != publicToken {
				t.Fatalf("client_secret = %v, want %q", envelope.Data["client_secret"], publicToken)
			}
			if envelope.Data["checkout_ui_mode"] != "embedded" {
				t.Fatalf("checkout_ui_mode = %v, want embedded", envelope.Data["checkout_ui_mode"])
			}
			if envelope.Data["embed_origin"] != "https://moin.cash" {
				t.Fatalf("embed_origin = %v, want https://moin.cash", envelope.Data["embed_origin"])
			}
			if envelope.Data["pay_url"] != embeddedPayment.PayURL {
				t.Fatalf("pay_url = %v, want %q", envelope.Data["pay_url"], embeddedPayment.PayURL)
			}
		})
	}
}

type failingOrderCreateService struct {
	err error
}

func (f failingOrderCreateService) CreateOrder(orderhttp.CreateOrderInput) (*orderdomain.Order, error) {
	return nil, f.err
}

func (f failingOrderCreateService) CreateGuestOrder(orderhttp.CreateGuestOrderInput) (*orderdomain.Order, error) {
	return nil, f.err
}

func TestMemberAndGuestOrderCreateMapErrQueueUnavailable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := orderhttp.NewCreateHandler(failingOrderCreateService{err: orderhttp.ErrQueueUnavailable}, nil, nil, nil)

	for _, tc := range []struct {
		name string
		fn   gin.HandlerFunc
		body string
	}{
		{
			name: "member POST /orders",
			fn:   handler.CreateOrder,
			body: `{"items":[{"product_id":1,"sku_id":2,"quantity":1}]}`,
		},
		{
			name: "member POST /orders/create-and-pay",
			fn:   handler.CreateOrderAndPay,
			body: `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"channel_id":5}`,
		},
		{
			name: "guest POST /guest/orders",
			fn:   handler.CreateGuestOrder,
			body: `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"email":"buyer@example.com","order_password":"secret-password"}`,
		},
		{
			name: "guest POST /guest/orders/create-and-pay",
			fn:   handler.CreateGuestOrderAndPay,
			body: `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"email":"buyer@example.com","order_password":"secret-password","channel_id":5}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Next() })
			router.POST("/orders", tc.fn)

			req := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept-Language", "en-US")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			var envelope struct {
				StatusCode int    `json:"status_code"`
				Msg        string `json:"msg"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode response: %v body=%s", err, rec.Body.String())
			}
			if envelope.StatusCode != 500 {
				t.Fatalf("status_code = %d, want 500; body=%s", envelope.StatusCode, rec.Body.String())
			}
			if strings.Contains(strings.ToLower(envelope.Msg), "failed to create order") ||
				!strings.Contains(strings.ToLower(envelope.Msg), "queue") {
				t.Fatalf("expected queue_unavailable message, got %q (body=%s)", envelope.Msg, rec.Body.String())
			}
		})
	}
}

type fxStubOrderCreateService struct{}

func (fxStubOrderCreateService) CreateOrder(orderhttp.CreateOrderInput) (*orderdomain.Order, error) {
	return &orderdomain.Order{
		ID:          21,
		OrderNo:     "NT20261216FX01",
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.RequireFromString("33.28")),
	}, nil
}

func (fxStubOrderCreateService) CreateGuestOrder(orderhttp.CreateGuestOrderInput) (*orderdomain.Order, error) {
	return &orderdomain.Order{
		ID:          22,
		OrderNo:     "NT20261216FX02",
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.RequireFromString("33.28")),
	}, nil
}

type fxStubOrderPaymentCreator struct {
	payment         *paymentdomain.Payment
	onlinePayAmount money.Amount
}

func (s fxStubOrderPaymentCreator) CreatePayment(orderhttp.CreatePaymentInput) (*orderhttp.CreatePaymentResult, error) {
	return &orderhttp.CreatePaymentResult{
		Payment:          s.payment,
		OnlinePayAmount:  s.onlinePayAmount,
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
	}, nil
}

func TestCreateAndPayReturnsSettlementAndFeeFieldsForExchangeRate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const publicToken = "fedcba9876543210fedcba9876543210"

	fxPayment := &paymentdomain.Payment{
		ID:              108,
		OrderID:         21,
		ChannelID:       1,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "card",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("4.66")),
		Currency:        "USD",
		FeeAmount:       money.FromDecimal(decimal.RequireFromString("0.50")),
		FeePolicy:       constants.PaymentFeePolicyCustomerSurcharge,
		PayURL:          "https://checkout.moin.cash/checkout/l/" + publicToken,
		ProviderPayload: jsonmap.JSON{
			"moincash_public_token": publicToken,
			"moincash_ui_mode":      "embedded",
			"exchange_rate":         "0.14",
			"original_amount":       "33.28",
			"original_currency":     "CNY",
		},
	}

	handler := orderhttp.NewCreateHandler(
		fxStubOrderCreateService{},
		nil,
		nil,
		fxStubOrderPaymentCreator{
			payment:         fxPayment,
			onlinePayAmount: money.FromDecimal(decimal.RequireFromString("33.28")),
		},
	)

	for _, tc := range []struct {
		name string
		fn   gin.HandlerFunc
		body string
	}{
		{
			name: "member create-and-pay with fx settlement fields",
			fn:   handler.CreateOrderAndPay,
			body: `{"items":[{"product_id":34,"sku_id":66,"quantity":1}],"channel_id":1}`,
		},
		{
			name: "guest create-and-pay with fx settlement fields",
			fn:   handler.CreateGuestOrderAndPay,
			body: `{"items":[{"product_id":34,"sku_id":66,"quantity":1}],"email":"buyer@example.com","order_password":"secret-password","channel_id":1}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Next() })
			router.POST("/create-and-pay", tc.fn)

			req := httptest.NewRequest(http.MethodPost, "/create-and-pay", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			var envelope struct {
				StatusCode int            `json:"status_code"`
				Data       map[string]any `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode response: %v", err)
			}
			if envelope.StatusCode != 0 {
				t.Fatalf("status_code = %d, want 0; body=%s", envelope.StatusCode, rec.Body.String())
			}
			if envelope.Data["currency"] != "USD" {
				t.Fatalf("currency = %v, want USD", envelope.Data["currency"])
			}
			if envelope.Data["payable_amount"] != "4.66" {
				t.Fatalf("payable_amount = %v, want 4.66", envelope.Data["payable_amount"])
			}
			if envelope.Data["fee_amount"] != "0.50" {
				t.Fatalf("fee_amount = %v, want 0.50", envelope.Data["fee_amount"])
			}
			if envelope.Data["fee_policy"] != constants.PaymentFeePolicyCustomerSurcharge {
				t.Fatalf("fee_policy = %v, want %q", envelope.Data["fee_policy"], constants.PaymentFeePolicyCustomerSurcharge)
			}
			// 保留既有字段，100% 向后兼容
			if envelope.Data["online_pay_amount"] != "33.28" {
				t.Fatalf("online_pay_amount = %v, want 33.28", envelope.Data["online_pay_amount"])
			}
			if envelope.Data["embed_origin"] != "https://checkout.moin.cash" {
				t.Fatalf("embed_origin = %v, want https://checkout.moin.cash", envelope.Data["embed_origin"])
			}
			orderMap, ok := envelope.Data["order"].(map[string]any)
			if !ok || orderMap["currency"] != "CNY" || orderMap["total_amount"] != "33.28" {
				t.Fatalf("unexpected order snapshot: %+v", envelope.Data["order"])
			}
		})
	}
}

type localeRecordingPaymentCreator struct {
	payment      *paymentdomain.Payment
	capturedLang string
}

func (s *localeRecordingPaymentCreator) CreatePayment(input orderhttp.CreatePaymentInput) (*orderhttp.CreatePaymentResult, error) {
	s.capturedLang = input.Locale
	return &orderhttp.CreatePaymentResult{
		Payment:          s.payment,
		OnlinePayAmount:  money.FromDecimal(decimal.RequireFromString("19.99")),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
	}, nil
}

func TestCreateAndPayPropagatesResolvedLocaleToPaymentCreator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	embeddedPayment := &paymentdomain.Payment{
		ID:              112,
		OrderID:         11,
		ChannelID:       5,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		PayURL:          "https://moin.cash/checkout/l/0123456789abcdef0123456789abcdef",
	}

	for _, tc := range []struct {
		name           string
		guest          bool
		xLang          string
		acceptLanguage string
		wantLocale     string
	}{
		{name: "member X-Lang en-US beats Accept-Language zh-CN", xLang: "en-US", acceptLanguage: "zh-CN,zh;q=0.9", wantLocale: constants.LocaleEnUS},
		{name: "guest X-Lang zh-TW propagated", guest: true, xLang: "zh-TW", acceptLanguage: "en-US,en;q=0.9", wantLocale: constants.LocaleZhTW},
		{name: "Accept-Language fallback when X-Lang absent", acceptLanguage: "en-US,en;q=0.9", wantLocale: constants.LocaleEnUS},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := &localeRecordingPaymentCreator{payment: embeddedPayment}
			handler := orderhttp.NewCreateHandler(stubOrderCreateService{}, nil, nil, recorder)
			router := gin.New()
			router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Next() })
			body := `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"channel_id":5}`
			fn := handler.CreateOrderAndPay
			if tc.guest {
				body = `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"email":"buyer@example.com","order_password":"secret-password","channel_id":5}`
				fn = handler.CreateGuestOrderAndPay
			}
			router.POST("/create-and-pay", fn)

			req := httptest.NewRequest(http.MethodPost, "/create-and-pay", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if tc.xLang != "" {
				req.Header.Set("X-Lang", tc.xLang)
			}
			if tc.acceptLanguage != "" {
				req.Header.Set("Accept-Language", tc.acceptLanguage)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("HTTP status = %d, want 200; body=%s", rec.Code, rec.Body.String())
			}
			if recorder.capturedLang != tc.wantLocale {
				t.Fatalf("CreatePaymentInput.Locale = %q, want %q", recorder.capturedLang, tc.wantLocale)
			}
		})
	}
}

type countingOrderCreateService struct {
	calls int
}

func (s *countingOrderCreateService) CreateOrder(orderhttp.CreateOrderInput) (*orderdomain.Order, error) {
	s.calls++
	return &orderdomain.Order{ID: 41, OrderNo: "NT20261221PM01", Currency: "USD"}, nil
}

func (s *countingOrderCreateService) CreateGuestOrder(orderhttp.CreateGuestOrderInput) (*orderdomain.Order, error) {
	s.calls++
	return &orderdomain.Order{ID: 42, OrderNo: "NT20261221PM02", Currency: "USD"}, nil
}

type methodRecordingPaymentCreator struct {
	calls          int
	capturedMethod string
}

func (s *methodRecordingPaymentCreator) CreatePayment(input orderhttp.CreatePaymentInput) (*orderhttp.CreatePaymentResult, error) {
	s.calls++
	s.capturedMethod = input.PaymentMethod
	payload := jsonmap.JSON{
		"moincash_public_token": "0123456789abcdef0123456789abcdef",
		"moincash_ui_mode":      "embedded",
	}
	if input.PaymentMethod != "" {
		payload["moincash_selected_method"] = input.PaymentMethod
	}
	return &orderhttp.CreatePaymentResult{
		Payment: &paymentdomain.Payment{
			ID:              120,
			OrderID:         input.OrderID,
			ChannelID:       input.ChannelID,
			ProviderType:    constants.PaymentProviderMoinCash,
			ChannelType:     "unified",
			InteractionMode: constants.PaymentInteractionRedirect,
			PayURL:          "https://moin.cash/checkout/l/0123456789abcdef0123456789abcdef",
			ProviderPayload: payload,
		},
		OnlinePayAmount:  money.FromDecimal(decimal.RequireFromString("19.99")),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
	}, nil
}

func TestCreateAndPayValidatesAndPropagatesPaymentMethod(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		name           string
		guest          bool
		rawMethod      string
		wantCode       int
		wantNormalized string
	}{
		{name: "member forwards normalized payment_method and exposes selected_method", rawMethod: " USDT-BEP20 ", wantCode: 0, wantNormalized: "usdt-bep20"},
		{name: "guest forwards normalized payment_method and exposes selected_method", guest: true, rawMethod: "card", wantCode: 0, wantNormalized: "card"},
		{name: "member omits selected_method when payment_method empty", rawMethod: "", wantCode: 0, wantNormalized: ""},
		{name: "member rejects invalid payment_method before creating order", rawMethod: "usdt/trc20", wantCode: 400},
		{name: "guest rejects invalid payment_method before creating order", guest: true, rawMethod: "_bad", wantCode: 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orderSvc := &countingOrderCreateService{}
			paySvc := &methodRecordingPaymentCreator{}
			handler := orderhttp.NewCreateHandler(orderSvc, nil, nil, paySvc)

			router := gin.New()
			router.Use(func(c *gin.Context) { c.Set("user_id", uint(7)); c.Next() })
			var body string
			if tc.guest {
				router.POST("/create-and-pay", handler.CreateGuestOrderAndPay)
				body = `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"email":"buyer@example.com","order_password":"secret-password","channel_id":5,"payment_method":"` + tc.rawMethod + `"}`
			} else {
				router.POST("/create-and-pay", handler.CreateOrderAndPay)
				body = `{"items":[{"product_id":1,"sku_id":2,"quantity":1}],"channel_id":5,"payment_method":"` + tc.rawMethod + `"}`
			}

			req := httptest.NewRequest(http.MethodPost, "/create-and-pay", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			var envelope struct {
				StatusCode int            `json:"status_code"`
				Data       map[string]any `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
				t.Fatalf("decode response: %v body=%s", err, rec.Body.String())
			}
			if envelope.StatusCode != tc.wantCode {
				t.Fatalf("status_code = %d, want %d; body=%s", envelope.StatusCode, tc.wantCode, rec.Body.String())
			}
			if tc.wantCode != 0 {
				if orderSvc.calls != 0 || paySvc.calls != 0 {
					t.Fatalf("invalid payment_method must fail before order/payment creation, orderCalls=%d payCalls=%d", orderSvc.calls, paySvc.calls)
				}
				return
			}
			if paySvc.calls != 1 || paySvc.capturedMethod != tc.wantNormalized {
				t.Fatalf("captured payment_method = %q (calls=%d), want %q", paySvc.capturedMethod, paySvc.calls, tc.wantNormalized)
			}
			if tc.wantNormalized == "" {
				if _, exists := envelope.Data["selected_method"]; exists {
					t.Fatalf("expected selected_method omitted when empty, got %v", envelope.Data["selected_method"])
				}
			} else if envelope.Data["selected_method"] != tc.wantNormalized {
				t.Fatalf("response selected_method = %v, want %q", envelope.Data["selected_method"], tc.wantNormalized)
			}
		})
	}
}

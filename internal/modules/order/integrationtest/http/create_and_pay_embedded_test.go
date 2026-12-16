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

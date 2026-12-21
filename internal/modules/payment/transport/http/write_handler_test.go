package paymenthttp

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"

	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

type latestPaymentErrorLookup struct{ err error }

func (l latestPaymentErrorLookup) GetLatestPendingByOrder(uint, time.Time) (*paymentdomain.Payment, error) {
	return nil, l.err
}

func TestLatestPaymentReturnsLocalizedPlanGuardErrors(t *testing.T) {
	for _, test := range []struct {
		err  error
		want string
	}{
		{mappingcontract.ErrPlanChanged, "该 API 套餐已更新，请返回套餐页重新选择规格并下单。"},
		{mappingcontract.ErrPlanAccountUnavailable, "已关联的 API 账号当前不可用，请联系客服核查后重试。"},
	} {
		c, recorder := newResponseTestContext()
		handler := &LatestHandler{payments: latestPaymentErrorLookup{err: test.err}}
		handler.respondLatestPayment(c, &orderdomain.Order{ID: 1, Status: constants.OrderStatusPendingPayment})
		assertErrorResponse(t, recorder, response.CodeBadRequest, test.want)
	}
}

func TestRespondPaymentCreateError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name string
		err  error
		code int
		msg  string
	}{
		{name: "upstream out of stock", err: mappingcontract.ErrUpstreamStockInsufficient, code: response.CodeBadRequest, msg: "商品不可用或已下架"},
		{name: "verified link required", err: fmt.Errorf("checkout: %w", mappingcontract.ErrPlanAccountLinkRequired), code: response.CodeBadRequest, msg: "请先自助绑定您的 API 账号后再购买；原有余额与用量会保留。"},
		{name: "eligibility unavailable", err: mappingcontract.ErrPlanEligibilityUnavailable, code: response.CodeBadRequest, msg: "暂时无法核实 API 套餐开通条件，尚未创建付款。请稍后重试或联系客服。"},
		{name: "plan changed", err: mappingcontract.ErrPlanChanged, code: response.CodeBadRequest, msg: "该 API 套餐已更新，请返回套餐页重新选择规格并下单。"},
		{
			name: "gateway response invalid",
			err:  ErrPaymentGatewayResponseInvalid,
			code: response.CodeBadRequest,
			msg:  "支付网关响应异常",
		},
		{
			name: "recharge channel not allowed",
			err:  ErrPaymentChannelNotAllowedForRecharge,
			code: response.CodeBadRequest,
			msg:  "钱包充值不支持此支付渠道",
		},
		{
			name: "unknown error",
			err:  errors.New("boom"),
			code: response.CodeInternal,
			msg:  "创建支付失败",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, recorder := newResponseTestContext()

			respondPaymentCreateError(c, tt.err)

			assertErrorResponse(t, recorder, tt.code, tt.msg)
		})
	}
}

func TestRespondPaymentCaptureError(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name string
		err  error
		code int
		msg  string
	}{
		{
			name: "amount mismatch",
			err:  ErrPaymentAmountMismatch,
			code: response.CodeBadRequest,
			msg:  "支付金额不匹配",
		},
		{
			name: "unknown error",
			err:  errors.New("boom"),
			code: response.CodeInternal,
			msg:  "支付回调处理失败",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, recorder := newResponseTestContext()

			respondPaymentCaptureError(c, tt.err)

			assertErrorResponse(t, recorder, tt.code, tt.msg)
		})
	}
}

func newResponseTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
	return c, recorder
}

func assertErrorResponse(t *testing.T, recorder *httptest.ResponseRecorder, wantCode int, wantMsg string) {
	t.Helper()
	if recorder.Code != http.StatusOK {
		t.Fatalf("HTTP status = %d, want %d", recorder.Code, http.StatusOK)
	}
	var body response.Response
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.StatusCode != wantCode {
		t.Fatalf("status_code = %d, want %d; body=%s", body.StatusCode, wantCode, recorder.Body.String())
	}
	if body.Msg != wantMsg {
		t.Fatalf("msg = %q, want %q; body=%s", body.Msg, wantMsg, recorder.Body.String())
	}
}

type stubUserOrders struct{}

func (stubUserOrders) GetOrderByUserOrderNoForTenant(reseller.TenantContext, string, uint) (*orderdomain.Order, error) {
	return &orderdomain.Order{ID: 31, OrderNo: "NT_PAY_METHOD_01"}, nil
}
func (stubUserOrders) GetOrderByUserForTenant(reseller.TenantContext, uint, uint) (*orderdomain.Order, error) {
	return &orderdomain.Order{ID: 31, OrderNo: "NT_PAY_METHOD_01"}, nil
}

type stubGuestOrders struct{}

func (stubGuestOrders) GetOrderByGuestOrderNoForTenant(reseller.TenantContext, string, string, string) (*orderdomain.Order, error) {
	return &orderdomain.Order{ID: 32, OrderNo: "NT_PAY_METHOD_02"}, nil
}
func (stubGuestOrders) GetOrderByGuestForTenant(reseller.TenantContext, uint, string, string) (*orderdomain.Order, error) {
	return &orderdomain.Order{ID: 32, OrderNo: "NT_PAY_METHOD_02"}, nil
}

type recordingPaymentWriter struct {
	calls int
	last  CreatePaymentInput
}

func (r *recordingPaymentWriter) CreatePayment(input CreatePaymentInput) (*CreatePaymentResult, error) {
	r.calls++
	r.last = input
	payload := jsonmap.JSON{}
	if input.PaymentMethod != "" {
		payload["moincash_selected_method"] = input.PaymentMethod
	}
	return &CreatePaymentResult{
		Payment: &paymentdomain.Payment{
			ID:              88,
			OrderID:         input.OrderID,
			ChannelID:       input.ChannelID,
			ProviderType:    constants.PaymentProviderMoinCash,
			ChannelType:     "unified",
			InteractionMode: constants.PaymentInteractionRedirect,
			PayURL:          "https://moin.cash/checkout/l/0123456789abcdef0123456789abcdef",
			ProviderPayload: payload,
		},
	}, nil
}
func (r *recordingPaymentWriter) GetPayment(uint) (*paymentdomain.Payment, error) {
	return nil, ErrPaymentNotFound
}
func (r *recordingPaymentWriter) CapturePayment(CapturePaymentInput) (*paymentdomain.Payment, error) {
	return nil, ErrPaymentNotFound
}

func TestWriteHandler_PaymentMethodValidationAndForwarding(t *testing.T) {
	gin.SetMode(gin.TestMode)

	for _, tc := range []struct {
		name           string
		guest          bool
		rawMethod      string
		wantCode       int
		wantNormalized string
	}{
		{name: "member valid method normalized", rawMethod: " USDT-TRC20 ", wantCode: 0, wantNormalized: "usdt-trc20"},
		{name: "member empty method allowed", rawMethod: "", wantCode: 0, wantNormalized: ""},
		{name: "member invalid method rejected 400", rawMethod: "../evil", wantCode: response.CodeBadRequest},
		{name: "guest valid method normalized", guest: true, rawMethod: "WeChat_Pay", wantCode: 0, wantNormalized: "wechat_pay"},
		{name: "guest invalid leading dash rejected 400", guest: true, rawMethod: "-usdt", wantCode: response.CodeBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writer := &recordingPaymentWriter{}
			handler := NewWriteHandler(stubGuestOrders{}, stubUserOrders{}, writer)
			router := gin.New()
			router.Use(func(c *gin.Context) {
				c.Set("user_id", uint(7))
				c.Next()
			})
			if tc.guest {
				router.POST("/payments", handler.CreateGuestPayment)
			} else {
				router.POST("/payments", handler.CreatePayment)
			}

			body := fmt.Sprintf(`{"order_no":"NT_PAY_METHOD_01","channel_id":5,"payment_method":%q}`, tc.rawMethod)
			req := httptest.NewRequest(http.MethodPost, "/payments", strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			if tc.guest {
				token := base64.RawURLEncoding.EncodeToString([]byte("buyer@example.com\nsecret-pass"))
				req.Header.Set("Authorization", "Guest "+token)
			}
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
				if writer.calls != 0 {
					t.Fatalf("invalid payment_method must not invoke CreatePayment, calls=%d", writer.calls)
				}
				return
			}
			if writer.calls != 1 || writer.last.PaymentMethod != tc.wantNormalized {
				t.Fatalf("forwarded payment_method = %q (calls=%d), want %q", writer.last.PaymentMethod, writer.calls, tc.wantNormalized)
			}
			if tc.wantNormalized == "" {
				if _, exists := envelope.Data["selected_method"]; exists {
					t.Fatalf("empty selected_method should be omitted, got %v", envelope.Data["selected_method"])
				}
			} else if envelope.Data["selected_method"] != tc.wantNormalized {
				t.Fatalf("response selected_method = %v, want %q", envelope.Data["selected_method"], tc.wantNormalized)
			}
		})
	}
}

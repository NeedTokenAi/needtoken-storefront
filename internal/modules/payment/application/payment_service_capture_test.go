package application

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

// recordingCapturer 捕获传入 ValidateConfig 的第二参数,用于回归测试。
type recordingCapturer struct {
	receivedMode string
}

func (r *recordingCapturer) Type() string { return "test_capturer" }

func (r *recordingCapturer) ValidateConfig(_ jsonmap.JSON, mode string) error {
	r.receivedMode = mode
	return errors.New("stop-test")
}

func (r *recordingCapturer) CreatePayment(_ context.Context, _ jsonmap.JSON, _ paymentcontract.GatewayCreateInput) (*paymentcontract.GatewayCreateResult, error) {
	return nil, errors.New("not-implemented")
}

func (r *recordingCapturer) QueryPayment(_ context.Context, _ jsonmap.JSON, _ string) (*paymentcontract.GatewayQueryResult, error) {
	return nil, errors.New("not-implemented")
}

// 防止重新引入 stripe/wechat capture 全部失败的回归:
// captureViaRegistry 必须把 channel.InteractionMode(而非 channel.ChannelType)
// 传给 Capturer.ValidateConfig,否则 stripe/wechat adapter 会判定 mode 非法。
func TestCaptureViaRegistry_PassesInteractionModeNotChannelType(t *testing.T) {
	cap := &recordingCapturer{}
	reg := provider.NewRegistry()
	reg.Register("test_provider", "test_channel", cap)

	svc := &PaymentService{paymentProviderRegistry: reg}

	channel := &paymentdomain.PaymentChannel{
		ID:              1,
		ProviderType:    "test_provider",
		ChannelType:     "test_channel",
		InteractionMode: constants.PaymentInteractionQR,
	}
	payment := &paymentdomain.Payment{
		ID:          1,
		ChannelID:   1,
		ProviderRef: "ref-123",
	}

	_, _ = svc.captureViaRegistry(CapturePaymentInput{}, payment, channel)

	if cap.receivedMode != channel.InteractionMode {
		t.Fatalf("ValidateConfig received mode=%q, want %q (channel.InteractionMode)",
			cap.receivedMode, channel.InteractionMode)
	}
	if cap.receivedMode == channel.ChannelType {
		t.Fatalf("regression: ValidateConfig received channel.ChannelType=%q", cap.receivedMode)
	}
}

func TestCapturePayment_MoinCashPassesChannelTypeAndUpdatesOrder(t *testing.T) {
	// 1. Verify ValidateConfig receives channel.ChannelType for moincash
	cap := &recordingCapturer{}
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", cap)
	svcOnlyReg := &PaymentService{paymentProviderRegistry: reg}
	_, _ = svcOnlyReg.captureViaRegistry(CapturePaymentInput{}, &paymentdomain.Payment{
		ID:          1,
		ChannelID:   1,
		ProviderRef: "sess-1",
	}, &paymentdomain.PaymentChannel{
		ID:              1,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
	})
	if cap.receivedMode != "moincash" {
		t.Fatalf("moincash ValidateConfig received %q, want channel.ChannelType %q", cap.receivedMode, "moincash")
	}

	// 2. End-to-end CapturePayment against mock moin.cash server
	responseEnv := "live"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/cash/v1/merchant/checkout/sessions/sess-cap-1" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true,
			"data": map[string]any{
				"mode":      "unified",
				"sessionId": "sess-cap-1",
				"session": map[string]any{
					"id":          "sess-cap-1",
					"environment": responseEnv,
					"status":      "completed",
					"currency":    "USD",
					"amount":      "25.00",
					"paidAmount":  "25.000000000000000000",
					"paidCount":   1,
					"completedAt": time.Now().UTC().Format(time.RFC3339),
				},
			},
		})
	}))
	defer server.Close()

	svc, db := setupPaymentServiceWalletTest(t)
	channel := &paymentdomain.PaymentChannel{
		Name:            "MoinCash Live",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":             server.URL,
			"api_key":             "ck_live_capture_test_key",
			"webhook_secret":      "whsec_capture_test_secret_123456",
			"payment_environment": "live",
		},
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}
	order := &orderdomain.Order{
		OrderNo:          "NT_CAP_001",
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "USD",
		TotalAmount:      money.FromDecimal(decimal.RequireFromString("25.00")),
		OnlinePaidAmount: money.FromDecimal(decimal.RequireFromString("25.00")),
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	payment := &paymentdomain.Payment{
		OrderID:         order.ID,
		ChannelID:       channel.ID,
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("25.00")),
		Currency:        "USD",
		Status:          constants.PaymentStatusPending,
		ProviderRef:     "sess-cap-1",
		GatewayOrderNo:  "DJP_CAP_001",
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment: %v", err)
	}

	// Env mismatch must be rejected
	responseEnv = "sandbox"
	if _, err := svc.CapturePayment(CapturePaymentInput{PaymentID: payment.ID, Context: context.Background()}); !errors.Is(err, ErrPaymentWebhookEnvMismatch) {
		t.Fatalf("expected ErrPaymentWebhookEnvMismatch, got %v", err)
	}

	// Matching live response settles payment and order
	responseEnv = "live"
	updated, err := svc.CapturePayment(CapturePaymentInput{PaymentID: payment.ID, Context: context.Background()})
	if err != nil {
		t.Fatalf("CapturePayment failed: %v", err)
	}
	if updated.Status != constants.PaymentStatusSuccess {
		t.Fatalf("payment status = %q, want success", updated.Status)
	}
	var refreshedOrder orderdomain.Order
	if err := db.First(&refreshedOrder, order.ID).Error; err != nil {
		t.Fatalf("reload order: %v", err)
	}
	if refreshedOrder.Status != constants.OrderStatusPaid {
		t.Fatalf("order status = %q, want paid", refreshedOrder.Status)
	}
}

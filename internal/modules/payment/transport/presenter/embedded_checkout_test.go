package presenter

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

func TestExtractEmbeddedCheckoutInfo(t *testing.T) {
	const validToken = "0123456789abcdef0123456789abcdef"

	tests := []struct {
		name         string
		providerType string
		payURL       string
		payload      jsonmap.JSON
		want         EmbeddedCheckoutInfo
	}{
		{
			name:         "moincash embedded extracts public token and https origin",
			providerType: constants.PaymentProviderMoinCash,
			payURL:       "https://moin.cash/checkout/l/" + validToken,
			payload: jsonmap.JSON{
				"moincash_public_token": validToken,
				"moincash_ui_mode":      "embedded",
			},
			want: EmbeddedCheckoutInfo{
				ClientSecret:   validToken,
				CheckoutUIMode: "embedded",
				EmbedOrigin:    "https://moin.cash",
			},
		},
		{
			name:         "moincash headless derives custom https origin",
			providerType: constants.PaymentProviderMoinCash,
			payURL:       "https://checkout.staging.moin.cash:8443/checkout/l/" + validToken + "?foo=bar",
			payload: jsonmap.JSON{
				"moincash_public_token": validToken,
				"moincash_ui_mode":      "HEADLESS",
			},
			want: EmbeddedCheckoutInfo{
				ClientSecret:   validToken,
				CheckoutUIMode: "headless",
				EmbedOrigin:    "https://checkout.staging.moin.cash:8443",
			},
		},
		{
			name:         "moincash embedded allows loopback http origin for local testing",
			providerType: constants.PaymentProviderMoinCash,
			payURL:       "http://127.0.0.1:4199/checkout/l/" + validToken,
			payload: jsonmap.JSON{
				"moincash_public_token": validToken,
				"moincash_ui_mode":      "embedded",
			},
			want: EmbeddedCheckoutInfo{
				ClientSecret:   validToken,
				CheckoutUIMode: "embedded",
				EmbedOrigin:    "http://127.0.0.1:4199",
			},
		},
		{
			name:         "moincash embedded falls back to default origin on unsafe pay url",
			providerType: constants.PaymentProviderMoinCash,
			payURL:       "http://evil.example.com/checkout/l/" + validToken,
			payload: jsonmap.JSON{
				"moincash_public_token": validToken,
				"moincash_ui_mode":      "embedded",
			},
			want: EmbeddedCheckoutInfo{
				ClientSecret:   validToken,
				CheckoutUIMode: "embedded",
				EmbedOrigin:    "https://moin.cash",
			},
		},
		{
			name:         "moincash embedded falls back to default origin when pay url has userinfo",
			providerType: constants.PaymentProviderMoinCash,
			payURL:       "https://user:pass@moin.cash/checkout/l/" + validToken,
			payload: jsonmap.JSON{
				"moincash_public_token": validToken,
				"moincash_ui_mode":      "embedded",
			},
			want: EmbeddedCheckoutInfo{
				ClientSecret:   validToken,
				CheckoutUIMode: "embedded",
				EmbedOrigin:    "https://moin.cash",
			},
		},
		{
			name:         "moincash hosted mode does not expose embedded fields",
			providerType: constants.PaymentProviderMoinCash,
			payURL:       "https://moin.cash/checkout/l/" + validToken,
			payload: jsonmap.JSON{
				"moincash_public_token": validToken,
				"moincash_ui_mode":      "hosted",
			},
			want: EmbeddedCheckoutInfo{},
		},
		{
			name:         "moincash embedded without public token returns empty",
			providerType: constants.PaymentProviderMoinCash,
			payURL:       "https://moin.cash/checkout/l/" + validToken,
			payload: jsonmap.JSON{
				"moincash_ui_mode": "embedded",
			},
			want: EmbeddedCheckoutInfo{},
		},
		{
			name:         "moincash embedded rejects malformed public token",
			providerType: constants.PaymentProviderMoinCash,
			payURL:       "https://moin.cash/checkout/l/" + validToken,
			payload: jsonmap.JSON{
				"moincash_public_token": "../../evil/path",
				"moincash_ui_mode":      "embedded",
			},
			want: EmbeddedCheckoutInfo{},
		},
		{
			name:         "non-moincash provider returns empty",
			providerType: constants.PaymentProviderOfficial,
			payURL:       "https://checkout.stripe.com/c/pay/cs_123",
			payload: jsonmap.JSON{
				"moincash_public_token": validToken,
				"moincash_ui_mode":      "embedded",
			},
			want: EmbeddedCheckoutInfo{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractEmbeddedCheckoutInfo(tc.providerType, tc.payURL, tc.payload)
			if got != tc.want {
				t.Fatalf("ExtractEmbeddedCheckoutInfo() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPaymentPresentersExposeEmbeddedFieldsWithoutLeakingSecrets(t *testing.T) {
	const publicToken = "a1b2c3d4e5f60718293a4b5c6d7e8f90"
	const secretAPIKey = "ck_live_super_secret_should_never_leak"
	const secretWebhook = "whsec_super_secret_should_never_leak"

	expiresAt := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	payment := &paymentdomain.Payment{
		ID:              42,
		OrderID:         100,
		ChannelID:       7,
		ChannelName:     "Moin.Cash",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "moincash",
		InteractionMode: constants.PaymentInteractionRedirect,
		Amount:          money.FromDecimal(decimal.RequireFromString("19.99")),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		FeePolicy:       constants.PaymentFeePolicyMerchantAbsorbed,
		Currency:        "USD",
		PayURL:          "https://moin.cash/checkout/l/" + publicToken,
		ExpiredAt:       &expiresAt,
		ProviderPayload: jsonmap.JSON{
			"moincash_public_token":          publicToken,
			"moincash_ui_mode":               "embedded",
			"moincash_selected_method":       "usdt-trc20",
			"moincash_session_id":            "550e8400-e29b-41d4-a716-446655440000",
			"_needtoken_payment_environment": "live",
			"api_key":                        secretAPIKey,
			"webhook_secret":                 secretWebhook,
		},
	}
	channel := &paymentdomain.PaymentChannel{
		ID:   7,
		Name: "Moin.Cash",
		ConfigJSON: jsonmap.JSON{
			"api_key":        secretAPIKey,
			"webhook_secret": secretWebhook,
		},
	}

	createResp := NewCreatePaymentResp(&CreatePaymentResultView{
		Payment:          payment,
		Channel:          channel,
		OnlinePayAmount:  payment.Amount,
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
	})
	latestResp := NewLatestPaymentResp(payment, "NT202612140001")

	for label, payload := range map[string]any{
		"CreatePaymentResp": createResp,
		"LatestPaymentResp": latestResp,
	} {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal %s: %v", label, err)
		}
		text := string(raw)
		if strings.Contains(text, secretAPIKey) || strings.Contains(text, secretWebhook) ||
			strings.Contains(text, `"api_key"`) || strings.Contains(text, `"webhook_secret"`) ||
			strings.Contains(text, `"moincash_session_id"`) {
			t.Fatalf("%s leaked sensitive field: %s", label, text)
		}

		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", label, err)
		}
		if decoded["client_secret"] != publicToken {
			t.Fatalf("%s client_secret = %v, want %q", label, decoded["client_secret"], publicToken)
		}
		if decoded["checkout_ui_mode"] != "embedded" {
			t.Fatalf("%s checkout_ui_mode = %v, want embedded", label, decoded["checkout_ui_mode"])
		}
		if decoded["embed_origin"] != "https://moin.cash" {
			t.Fatalf("%s embed_origin = %v, want https://moin.cash", label, decoded["embed_origin"])
		}
		if decoded["selected_method"] != "usdt-trc20" {
			t.Fatalf("%s selected_method = %v, want usdt-trc20", label, decoded["selected_method"])
		}
		if decoded["pay_url"] != payment.PayURL {
			t.Fatalf("%s pay_url = %v, want %q", label, decoded["pay_url"], payment.PayURL)
		}
	}

	// hosted 模式不输出三个嵌入式可选字段，保持对旧客户端 100% 兼容
	hostedPayment := *payment
	hostedPayment.ProviderPayload = jsonmap.JSON{
		"moincash_public_token": publicToken,
		"moincash_ui_mode":      "hosted",
	}
	hostedCreateRaw, err := json.Marshal(NewCreatePaymentResp(&CreatePaymentResultView{Payment: &hostedPayment, Channel: channel}))
	if err != nil {
		t.Fatalf("marshal hosted create resp: %v", err)
	}
	hostedLatestRaw, err := json.Marshal(NewLatestPaymentResp(&hostedPayment, "NT202612140002"))
	if err != nil {
		t.Fatalf("marshal hosted latest resp: %v", err)
	}
	for label, raw := range map[string][]byte{"hostedCreate": hostedCreateRaw, "hostedLatest": hostedLatestRaw} {
		var decoded map[string]any
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("unmarshal %s: %v", label, err)
		}
		for _, field := range []string{"client_secret", "checkout_ui_mode", "embed_origin", "selected_method"} {
			if _, exists := decoded[field]; exists {
				t.Fatalf("%s should omit %q in hosted mode without selected method, got %s", label, field, string(raw))
			}
		}
	}
}

package domain

import (
	"errors"
	"testing"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestResolveMoinCashSecret(t *testing.T) {
	t.Setenv("MOINCASH_SANDBOX_API_KEY", "ck_test_resolved_key_123456")

	val, fromEnv, err := ResolveMoinCashSecret("env:MOINCASH_SANDBOX_API_KEY")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !fromEnv || val != "ck_test_resolved_key_123456" {
		t.Fatalf("got (%q, %v), want (ck_test_resolved_key_123456, true)", val, fromEnv)
	}

	val, fromEnv, err = ResolveMoinCashSecret("ck_live_direct_key")
	if err != nil || fromEnv || val != "ck_live_direct_key" {
		t.Fatalf("direct secret got (%q, %v, %v)", val, fromEnv, err)
	}

	if _, _, err := ResolveMoinCashSecret("env:MOINCASH_NOT_SET_VAR"); !errors.Is(err, ErrMoinCashSecretEnvNotSet) {
		t.Fatalf("expected ErrMoinCashSecretEnvNotSet, got %v", err)
	}

	for _, bad := range []string{"env:PATH", "env:AWS_SECRET_ACCESS_KEY", "env:moincash_lower", "ENV:MOINCASH_SANDBOX_API_KEY", "env:MOINCASH_BAD-KEY"} {
		if _, _, err := ResolveMoinCashSecret(bad); !errors.Is(err, ErrInvalidMoinCashSecretRef) {
			t.Fatalf("input %q: expected ErrInvalidMoinCashSecretRef, got %v", bad, err)
		}
	}
}

func TestPaymentChannelResolvePaymentEnvironment_MoinCashSandboxForced(t *testing.T) {
	t.Setenv("MOINCASH_TEST_KEY", "ck_test_from_env_999")
	t.Setenv("MOINCASH_LIVE_KEY", "ck_live_from_env_999")

	cases := []struct {
		name string
		cfg  jsonmap.JSON
		want string
	}{
		{
			name: "ck_test overrides explicit live",
			cfg: jsonmap.JSON{
				"api_key":             "ck_test_abc123",
				"payment_environment": "live",
			},
			want: "sandbox",
		},
		{
			name: "env ck_test overrides explicit live",
			cfg: jsonmap.JSON{
				"api_key":             "env:MOINCASH_TEST_KEY",
				"payment_environment": "live",
			},
			want: "sandbox",
		},
		{
			name: "ck_test without explicit env",
			cfg: jsonmap.JSON{
				"api_key": "ck_test_only",
			},
			want: "sandbox",
		},
		{
			name: "env ck_live with explicit live",
			cfg: jsonmap.JSON{
				"api_key":             "env:MOINCASH_LIVE_KEY",
				"payment_environment": "live",
			},
			want: "live",
		},
		{
			name: "explicit sandbox without ck_test",
			cfg: jsonmap.JSON{
				"api_key":             "custom_key",
				"payment_environment": "sandbox",
			},
			want: "sandbox",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ch := &PaymentChannel{
				ProviderType: "moincash",
				ConfigJSON:   tc.cfg,
			}
			if got := ch.ResolvePaymentEnvironment(); got != tc.want {
				t.Fatalf("ResolvePaymentEnvironment() = %q, want %q", got, tc.want)
			}
		})
	}
}

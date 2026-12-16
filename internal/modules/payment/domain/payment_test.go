package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestEvaluateUpstreamProcurementEligibility(t *testing.T) {
	now := time.Now()

	tests := []struct {
		name        string
		payments    []Payment
		wantAllowed bool
		wantPrefix  string
	}{
		{
			name:        "empty payments fail closed",
			payments:    nil,
			wantAllowed: false,
			wantPrefix:  UpstreamProcurementBlockedCode,
		},
		{
			name: "pending payment only fail closed",
			payments: []Payment{
				{ID: 1, ProviderType: "moincash", Status: "pending", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "live"}},
			},
			wantAllowed: false,
			wantPrefix:  UpstreamProcurementBlockedCode,
		},
		{
			name: "superseded or exception payment ignored and fail closed",
			payments: []Payment{
				{ID: 1, ProviderType: "moincash", Status: "success", SupersededAt: &now, ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "live"}},
				{ID: 2, ProviderType: "moincash", Status: "success", ExceptionCode: "duplicate_succeeded", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "live"}},
			},
			wantAllowed: false,
			wantPrefix:  UpstreamProcurementBlockedCode,
		},
		{
			name: "live online gateway payment allowed",
			payments: []Payment{
				{ID: 10, ProviderType: "moincash", Status: "success", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "live"}},
			},
			wantAllowed: true,
		},
		{
			name: "sandbox online gateway payment blocked",
			payments: []Payment{
				{ID: 11, ProviderType: "moincash", Status: "success", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "sandbox"}},
			},
			wantAllowed: false,
			wantPrefix:  UpstreamProcurementBlockedCode,
		},
		{
			name: "unknown online gateway payment blocked fail closed",
			payments: []Payment{
				{ID: 12, ProviderType: "moincash", Status: "success"},
			},
			wantAllowed: false,
			wantPrefix:  UpstreamProcurementBlockedCode,
		},
		{
			name: "pure wallet balance or zero coupon payment allowed",
			payments: []Payment{
				{ID: 13, ProviderType: "wallet", ChannelType: "balance", Status: "success"},
			},
			wantAllowed: true,
		},
		{
			name: "mixed wallet plus sandbox online payment blocked",
			payments: []Payment{
				{ID: 14, ProviderType: "wallet", Status: "success"},
				{ID: 15, ProviderType: "moincash", Status: "success", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "sandbox"}},
			},
			wantAllowed: false,
			wantPrefix:  UpstreamProcurementBlockedCode,
		},
		{
			name: "mixed wallet plus live online payment allowed",
			payments: []Payment{
				{ID: 16, ProviderType: "wallet", Status: "success"},
				{ID: 17, ProviderType: "moincash", Status: "success", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "live"}},
			},
			wantAllowed: true,
		},
		{
			name: "live redemption voucher allowed",
			payments: []Payment{
				{ID: 18, ProviderType: "redemption_voucher", Status: "success", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "live"}},
			},
			wantAllowed: true,
		},
		{
			name: "sandbox redemption voucher blocked",
			payments: []Payment{
				{ID: 19, ProviderType: "redemption_voucher", Status: "success", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "sandbox"}},
			},
			wantAllowed: false,
			wantPrefix:  UpstreamProcurementBlockedCode,
		},
		{
			name: "unknown redemption voucher blocked",
			payments: []Payment{
				{ID: 20, ProviderType: "redemption_voucher", Status: "success"},
			},
			wantAllowed: false,
			wantPrefix:  UpstreamProcurementBlockedCode,
		},
		{
			name: "failed sandbox attempt ignored when live attempt succeeds",
			payments: []Payment{
				{ID: 21, ProviderType: "moincash", Status: "failed", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "sandbox"}},
				{ID: 22, ProviderType: "moincash", Status: "success", ProviderPayload: jsonmap.JSON{"_needtoken_payment_environment": "live"}},
			},
			wantAllowed: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			allowed, reason := EvaluateUpstreamProcurementEligibility(tc.payments)
			if allowed != tc.wantAllowed {
				t.Fatalf("allowed = %v (reason=%q), want %v", allowed, reason, tc.wantAllowed)
			}
			if !tc.wantAllowed && !strings.HasPrefix(reason, tc.wantPrefix) {
				t.Fatalf("reason = %q, want prefix %q", reason, tc.wantPrefix)
			}
		})
	}
}

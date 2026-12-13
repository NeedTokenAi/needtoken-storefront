package domain

import (
	"strings"
	"testing"
	"time"
)

func TestGenerateAndNormalizeCode(t *testing.T) {
	seen := make(map[string]struct{}, 100)
	for i := 0; i < 100; i++ {
		code, err := GenerateCode()
		if err != nil {
			t.Fatalf("GenerateCode failed: %v", err)
		}
		if !strings.HasPrefix(code, "NTCD-") || len(code) != 19 {
			t.Fatalf("unexpected generated code format: %q", code)
		}
		parts := strings.Split(code, "-")
		if len(parts) != 4 || parts[0] != "NTCD" || len(parts[1]) != 4 || len(parts[2]) != 4 || len(parts[3]) != 4 {
			t.Fatalf("unexpected generated code segments: %q", code)
		}
		body := parts[1] + parts[2] + parts[3]
		for _, ch := range body {
			if strings.ContainsRune("01IO", ch) {
				t.Fatalf("generated code contains ambiguous char %q: %q", ch, code)
			}
			if !strings.ContainsRune(CodeAlphabet, ch) {
				t.Fatalf("generated code contains char outside alphabet %q: %q", ch, code)
			}
		}
		if _, dup := seen[code]; dup {
			t.Fatalf("unexpected duplicate code generated: %q", code)
		}
		seen[code] = struct{}{}

		// Normalize should handle lowercase, spaces, compact format, unicode dashes.
		variants := []string{
			code,
			"  " + strings.ToLower(code) + "\n",
			strings.ReplaceAll(code, "-", ""),
			strings.ReplaceAll(strings.ToLower(code), "-", " — "),
		}
		for _, variant := range variants {
			got, isGiftCard, ok := NormalizeCode(variant)
			if !ok || isGiftCard || got != code {
				t.Fatalf("NormalizeCode(%q) = (%q, %v, %v), want (%q, false, true)", variant, got, isGiftCard, ok, code)
			}
		}

		masked := MaskCode(code)
		wantMask := "NTCD-" + parts[1] + "-****-" + parts[3]
		if masked != wantMask {
			t.Fatalf("MaskCode(%q) = %q, want %q", code, masked, wantMask)
		}
		hash := HashCode(code)
		if len(hash) != 64 || hash != strings.ToLower(hash) {
			t.Fatalf("unexpected SHA-256 hash: %q", hash)
		}
	}
}

func TestNormalizeCodeGiftCardAndInvalid(t *testing.T) {
	giftVariants := []string{
		"NTGC-8F2K-7M3X-9Q4P",
		" ntgc-abcd-efgh-ijkl ",
		"NTGC8F2K7M3X9Q4P",
	}
	for _, raw := range giftVariants {
		got, isGiftCard, ok := NormalizeCode(raw)
		if ok || !isGiftCard || got != "" {
			t.Fatalf("NormalizeCode(%q) = (%q, %v, %v), want gift card detection", raw, got, isGiftCard, ok)
		}
	}

	invalidVariants := []string{
		"",
		"   ",
		"NTCD-1234-5678-90AB", // contains 1 and 0
		"NTCD-IIII-OOOO-2345", // contains I and O
		"NTCD-AAAA-BBBB",      // too short
		"NTCD-AAAA-BBBB-CCCC-DDDD",
		"ABCD-AAAA-BBBB-CCCC",
		"NTCD-中文-BBBB-CCCC",
	}
	for _, raw := range invalidVariants {
		got, isGiftCard, ok := NormalizeCode(raw)
		if ok || isGiftCard || got != "" {
			t.Fatalf("NormalizeCode(%q) = (%q, %v, %v), want invalid", raw, got, isGiftCard, ok)
		}
	}
}

func TestMaskOrderNoAndEffectiveStatus(t *testing.T) {
	if got := MaskOrderNo("DJ20261214010203123456"); got != "DJ2026****3456" {
		t.Fatalf("MaskOrderNo long = %q", got)
	}
	if got := MaskOrderNo("DJ123456"); got != "DJ****56" {
		t.Fatalf("MaskOrderNo medium = %q", got)
	}
	if got := MaskOrderNo("1234"); got != "****" {
		t.Fatalf("MaskOrderNo short = %q", got)
	}
	if got := MaskOrderNo(""); got != "" {
		t.Fatalf("MaskOrderNo empty = %q", got)
	}

	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Second)
	future := now.Add(time.Hour)
	vExpired := &RedemptionVoucher{Status: VoucherStatusUnused, ExpiresAt: &past}
	if vExpired.EffectiveStatus(now) != VoucherStatusExpired {
		t.Fatalf("expected expired status, got %q", vExpired.EffectiveStatus(now))
	}
	vValid := &RedemptionVoucher{Status: VoucherStatusUnused, ExpiresAt: &future}
	if vValid.EffectiveStatus(now) != VoucherStatusUnused {
		t.Fatalf("expected unused status, got %q", vValid.EffectiveStatus(now))
	}
	vRedeemed := &RedemptionVoucher{Status: VoucherStatusRedeemed, ExpiresAt: &past}
	if vRedeemed.EffectiveStatus(now) != VoucherStatusRedeemed {
		t.Fatalf("redeemed voucher must stay redeemed even after expires_at, got %q", vRedeemed.EffectiveStatus(now))
	}

	if env, ok := NormalizePaymentEnvironment(" LIVE "); !ok || env != PaymentEnvironmentLive {
		t.Fatalf("expected live, got %q %v", env, ok)
	}
	if env, ok := NormalizePaymentEnvironment("sandbox"); !ok || env != PaymentEnvironmentSandbox {
		t.Fatalf("expected sandbox, got %q %v", env, ok)
	}
	if _, ok := NormalizePaymentEnvironment("prod"); ok {
		t.Fatalf("expected invalid environment to fail")
	}
}

package application_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/modules/opsbridge/application"
	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
)

type fakeDisplaySettingsStore struct {
	data        opscontract.DisplaySettingsData
	updateCalls int
	err         error
}

func (f *fakeDisplaySettingsStore) GetDisplaySettings() (opscontract.DisplaySettingsData, error) {
	if f.err != nil {
		return opscontract.DisplaySettingsData{}, f.err
	}
	return f.data, nil
}

func (f *fakeDisplaySettingsStore) UpdateDisplaySettings(input opscontract.UpdateDisplaySettingsInput) (opscontract.DisplaySettingsData, error) {
	f.updateCalls++
	if f.err != nil {
		return opscontract.DisplaySettingsData{}, f.err
	}
	if input.HomePaymentBadgesMode != nil {
		f.data.HomePaymentBadgesMode = *input.HomePaymentBadgesMode
	}
	if input.FooterCopyright != nil {
		f.data.FooterCopyright = input.FooterCopyright
	}
	if input.FooterLegalEntity != nil {
		f.data.FooterLegalEntity = input.FooterLegalEntity
	}
	return f.data, nil
}

func strPtr(v string) *string { return &v }

func TestOpsBridgeDisplaySettingsValidationAndDefaults(t *testing.T) {
	emptyLocalized := map[string]string{"zh-CN": "", "zh-TW": "", "en-US": ""}

	unconfigured := application.New(nil, nil, nil)
	if _, err := unconfigured.DisplaySettings(); !errors.Is(err, opscontract.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured on read, got %v", err)
	}
	if _, err := unconfigured.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
		HomePaymentBadgesMode: strPtr(opscontract.HomePaymentBadgesModeHidden),
	}); !errors.Is(err, opscontract.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured on write, got %v", err)
	}

	store := &fakeDisplaySettingsStore{
		data: opscontract.DisplaySettingsData{
			HomePaymentBadgesMode: "unknown_legacy_value",
		},
	}
	svc := application.New(nil, nil, nil).WithDisplaySettings(store)

	got, err := svc.DisplaySettings()
	if err != nil {
		t.Fatalf("DisplaySettings failed: %v", err)
	}
	if got.Source != "storefront" ||
		got.Freshness != "fresh" ||
		got.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeFiatCardsOnly ||
		!reflect.DeepEqual(got.FooterCopyright, emptyLocalized) ||
		!reflect.DeepEqual(got.FooterLegalEntity, emptyLocalized) {
		t.Fatalf("unexpected default display settings: %+v", got)
	}

	// Empty PATCH and invalid payloads must fail without touching store.
	invalidInputs := []opscontract.UpdateDisplaySettingsInput{
		{},
		{HomePaymentBadgesMode: strPtr("")},
		{HomePaymentBadgesMode: strPtr("   ")},
		{HomePaymentBadgesMode: strPtr("crypto_only")},
		{HomePaymentBadgesMode: strPtr("none")},
		{FooterCopyright: map[string]string{"ja-JP": "© 2026"}},
		{FooterCopyright: map[string]string{"en-US": strings.Repeat("a", opscontract.FooterCopyrightMaxRunes+1)}},
		{FooterCopyright: map[string]string{"en-US": "© 2026\x00Bad"}},
		{FooterLegalEntity: map[string]string{"fr-FR": "SARL"}},
		{FooterLegalEntity: map[string]string{"en-US": "Line 1\nLine 2\nLine 3"}},
		{FooterLegalEntity: map[string]string{"en-US": strings.Repeat("b", opscontract.FooterLegalEntityMaxRunes+1)}},
		{FooterLegalEntity: map[string]string{"en-US": "Tab\tNotAllowed"}},
		{FooterLegalEntity: map[string]string{"en-US": "Null\x00Byte"}},
	}
	for _, invalid := range invalidInputs {
		if _, err := svc.UpdateDisplaySettings(invalid); !errors.Is(err, opscontract.ErrInvalidInput) {
			t.Fatalf("UpdateDisplaySettings(%+v): expected ErrInvalidInput, got %v", invalid, err)
		}
	}
	if store.updateCalls != 0 {
		t.Fatalf("expected 0 store writes on invalid inputs, got %d", store.updateCalls)
	}

	// 1. Update payment badges mode only.
	for _, tc := range []struct {
		in   string
		want string
	}{
		{in: "all", want: opscontract.HomePaymentBadgesModeAll},
		{in: " HIDDEN ", want: opscontract.HomePaymentBadgesModeHidden},
		{in: "fiat_cards_only", want: opscontract.HomePaymentBadgesModeFiatCardsOnly},
	} {
		updated, err := svc.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
			HomePaymentBadgesMode: strPtr(tc.in),
		})
		if err != nil {
			t.Fatalf("UpdateDisplaySettings(%q) failed: %v", tc.in, err)
		}
		if updated.HomePaymentBadgesMode != tc.want || store.data.HomePaymentBadgesMode != tc.want {
			t.Fatalf("UpdateDisplaySettings(%q) = %+v (store=%q), want %q", tc.in, updated, store.data.HomePaymentBadgesMode, tc.want)
		}
	}

	// 2. Update footer fields only -> preserves home_payment_badges_mode.
	updatedFooter, err := svc.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
		FooterCopyright: map[string]string{
			"zh-CN": "  © {year}\r\nNeedToken.AI 版权所有  ",
			"en-US": "© {year}\tNeedToken.AI",
		},
		FooterLegalEntity: map[string]string{
			"en-US": "  Operated by NeedToken Tech Ltd  \r\n\r\n  Central, Hong Kong  ",
		},
	})
	if err != nil {
		t.Fatalf("UpdateDisplaySettings(footer only) failed: %v", err)
	}
	if updatedFooter.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeFiatCardsOnly {
		t.Fatalf("payment badges mode unexpectedly mutated: %+v", updatedFooter)
	}
	wantCopyright := map[string]string{
		"zh-CN": "© {year} NeedToken.AI 版权所有",
		"zh-TW": "",
		"en-US": "© {year} NeedToken.AI",
	}
	wantEntity := map[string]string{
		"zh-CN": "",
		"zh-TW": "",
		"en-US": "Operated by NeedToken Tech Ltd\nCentral, Hong Kong",
	}
	if !reflect.DeepEqual(updatedFooter.FooterCopyright, wantCopyright) {
		t.Fatalf("FooterCopyright = %#v, want %#v", updatedFooter.FooterCopyright, wantCopyright)
	}
	if !reflect.DeepEqual(updatedFooter.FooterLegalEntity, wantEntity) {
		t.Fatalf("FooterLegalEntity = %#v, want %#v", updatedFooter.FooterLegalEntity, wantEntity)
	}

	// 3. Update payment badges mode again -> preserves footer fields.
	updatedMode, err := svc.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
		HomePaymentBadgesMode: strPtr(opscontract.HomePaymentBadgesModeAll),
	})
	if err != nil {
		t.Fatalf("UpdateDisplaySettings(mode only) failed: %v", err)
	}
	if updatedMode.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeAll ||
		!reflect.DeepEqual(updatedMode.FooterCopyright, wantCopyright) ||
		!reflect.DeepEqual(updatedMode.FooterLegalEntity, wantEntity) {
		t.Fatalf("mode-only PATCH mutated footer fields: %+v", updatedMode)
	}

	// 4. Explicitly clear footer fields via empty map while preserving mode.
	cleared, err := svc.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
		FooterCopyright:   map[string]string{"zh-CN": "", "zh-TW": "", "en-US": ""},
		FooterLegalEntity: map[string]string{},
	})
	if err != nil {
		t.Fatalf("UpdateDisplaySettings(clear footer) failed: %v", err)
	}
	if cleared.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeAll ||
		!reflect.DeepEqual(cleared.FooterCopyright, emptyLocalized) ||
		!reflect.DeepEqual(cleared.FooterLegalEntity, emptyLocalized) {
		t.Fatalf("clear footer failed: %+v", cleared)
	}
}

package application_test

import (
	"errors"
	"testing"

	"github.com/dujiao-next/internal/modules/opsbridge/application"
	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
)

type fakeDisplaySettingsStore struct {
	mode string
	err  error
}

func (f *fakeDisplaySettingsStore) GetHomePaymentBadgesMode() (string, error) {
	if f.err != nil {
		return "", f.err
	}
	return f.mode, nil
}

func (f *fakeDisplaySettingsStore) UpdateHomePaymentBadgesMode(mode string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.mode = mode
	return f.mode, nil
}

func TestOpsBridgeDisplaySettingsValidationAndDefaults(t *testing.T) {
	unconfigured := application.New(nil, nil, nil)
	if _, err := unconfigured.DisplaySettings(); !errors.Is(err, opscontract.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured on read, got %v", err)
	}
	if _, err := unconfigured.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
		HomePaymentBadgesMode: opscontract.HomePaymentBadgesModeHidden,
	}); !errors.Is(err, opscontract.ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured on write, got %v", err)
	}

	store := &fakeDisplaySettingsStore{mode: "unknown_legacy_value"}
	svc := application.New(nil, nil, nil).WithDisplaySettings(store)

	got, err := svc.DisplaySettings()
	if err != nil {
		t.Fatalf("DisplaySettings failed: %v", err)
	}
	if got.Source != "storefront" || got.Freshness != "fresh" || got.HomePaymentBadgesMode != opscontract.HomePaymentBadgesModeFiatCardsOnly {
		t.Fatalf("unexpected default display settings: %+v", got)
	}

	for _, invalid := range []string{"", "   ", "crypto_only", "none"} {
		if _, err := svc.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
			HomePaymentBadgesMode: invalid,
		}); !errors.Is(err, opscontract.ErrInvalidInput) {
			t.Fatalf("UpdateDisplaySettings(%q): expected ErrInvalidInput, got %v", invalid, err)
		}
	}

	for _, tc := range []struct {
		in   string
		want string
	}{
		{in: "all", want: opscontract.HomePaymentBadgesModeAll},
		{in: " HIDDEN ", want: opscontract.HomePaymentBadgesModeHidden},
		{in: "fiat_cards_only", want: opscontract.HomePaymentBadgesModeFiatCardsOnly},
	} {
		updated, err := svc.UpdateDisplaySettings(opscontract.UpdateDisplaySettingsInput{
			HomePaymentBadgesMode: tc.in,
		})
		if err != nil {
			t.Fatalf("UpdateDisplaySettings(%q) failed: %v", tc.in, err)
		}
		if updated.HomePaymentBadgesMode != tc.want || store.mode != tc.want {
			t.Fatalf("UpdateDisplaySettings(%q) = %+v (store=%q), want %q", tc.in, updated, store.mode, tc.want)
		}
	}
}

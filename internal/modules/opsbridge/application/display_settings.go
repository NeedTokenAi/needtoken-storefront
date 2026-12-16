package application

import (
	"strings"
	"time"

	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
)

func isValidHomePaymentBadgesMode(mode string) bool {
	switch mode {
	case opscontract.HomePaymentBadgesModeFiatCardsOnly,
		opscontract.HomePaymentBadgesModeAll,
		opscontract.HomePaymentBadgesModeHidden:
		return true
	default:
		return false
	}
}

// WithDisplaySettings 挂载店面展示配置读写桥接端口。
func (s *Service) WithDisplaySettings(store opscontract.DisplaySettingsStore) *Service {
	s.displaySettings = store
	return s
}

func (s *Service) DisplaySettings() (*opscontract.DisplaySettings, error) {
	if s.displaySettings == nil {
		return nil, opscontract.ErrNotConfigured
	}
	mode, err := s.displaySettings.GetHomePaymentBadgesMode()
	if err != nil {
		return nil, err
	}
	normalized := strings.ToLower(strings.TrimSpace(mode))
	if !isValidHomePaymentBadgesMode(normalized) {
		normalized = opscontract.HomePaymentBadgesModeFiatCardsOnly
	}
	return &opscontract.DisplaySettings{
		Source:                "storefront",
		CollectedAt:           time.Now().UTC(),
		Freshness:             "fresh",
		HomePaymentBadgesMode: normalized,
	}, nil
}

func (s *Service) UpdateDisplaySettings(input opscontract.UpdateDisplaySettingsInput) (*opscontract.DisplaySettings, error) {
	if s.displaySettings == nil {
		return nil, opscontract.ErrNotConfigured
	}
	mode := strings.ToLower(strings.TrimSpace(input.HomePaymentBadgesMode))
	if !isValidHomePaymentBadgesMode(mode) {
		return nil, opscontract.ErrInvalidInput
	}
	updated, err := s.displaySettings.UpdateHomePaymentBadgesMode(mode)
	if err != nil {
		return nil, err
	}
	normalized := strings.ToLower(strings.TrimSpace(updated))
	if !isValidHomePaymentBadgesMode(normalized) {
		normalized = opscontract.HomePaymentBadgesModeFiatCardsOnly
	}
	return &opscontract.DisplaySettings{
		Source:                "storefront",
		CollectedAt:           time.Now().UTC(),
		Freshness:             "fresh",
		HomePaymentBadgesMode: normalized,
	}, nil
}

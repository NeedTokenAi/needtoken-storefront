package application

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/dujiao-next/internal/constants"
	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
)

var displaySupportedLocales = append([]string(nil), constants.SupportedLocales...)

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

func isSupportedDisplayLocale(locale string) bool {
	for _, supported := range displaySupportedLocales {
		if locale == supported {
			return true
		}
	}
	return false
}

func emptyDisplayLocalizedMap() map[string]string {
	out := make(map[string]string, len(displaySupportedLocales))
	for _, lang := range displaySupportedLocales {
		out[lang] = ""
	}
	return out
}

func sanitizeFooterCopyrightText(text string) (string, bool) {
	var builder strings.Builder
	builder.Grow(len(text))
	inFoldedWhitespace := false
	for _, r := range text {
		if r == '\r' || r == '\n' || r == '\t' {
			if !inFoldedWhitespace {
				builder.WriteByte(' ')
				inFoldedWhitespace = true
			}
			continue
		}
		if unicode.IsControl(r) {
			return "", false
		}
		inFoldedWhitespace = false
		builder.WriteRune(r)
	}
	cleaned := strings.TrimSpace(builder.String())
	if utf8.RuneCountInString(cleaned) > opscontract.FooterCopyrightMaxRunes {
		return "", false
	}
	return cleaned, true
}

func sanitizeFooterLegalEntityText(text string) (string, bool) {
	unified := strings.ReplaceAll(text, "\r\n", "\n")
	unified = strings.ReplaceAll(unified, "\r", "\n")
	for _, r := range unified {
		if unicode.IsControl(r) && r != '\n' {
			return "", false
		}
	}
	rawLines := strings.Split(unified, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, rawLine := range rawLines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) > opscontract.FooterLegalEntityMaxLines {
		return "", false
	}
	cleaned := strings.Join(lines, "\n")
	if utf8.RuneCountInString(cleaned) > opscontract.FooterLegalEntityMaxRunes {
		return "", false
	}
	return cleaned, true
}

func normalizeInputLocalizedMap(raw map[string]string, sanitize func(string) (string, bool)) (map[string]string, bool) {
	out := emptyDisplayLocalizedMap()
	for lang, text := range raw {
		if !isSupportedDisplayLocale(lang) {
			return nil, false
		}
		cleaned, ok := sanitize(text)
		if !ok {
			return nil, false
		}
		out[lang] = cleaned
	}
	return out, true
}

func projectDisplayLocalizedMap(raw map[string]string, sanitize func(string) (string, bool)) map[string]string {
	out := emptyDisplayLocalizedMap()
	for _, lang := range displaySupportedLocales {
		if raw == nil {
			continue
		}
		if cleaned, ok := sanitize(raw[lang]); ok {
			out[lang] = cleaned
		}
	}
	return out
}

func buildDisplaySettingsResponse(data opscontract.DisplaySettingsData) *opscontract.DisplaySettings {
	mode := strings.ToLower(strings.TrimSpace(data.HomePaymentBadgesMode))
	if !isValidHomePaymentBadgesMode(mode) {
		mode = opscontract.HomePaymentBadgesModeFiatCardsOnly
	}
	return &opscontract.DisplaySettings{
		Source:                "storefront",
		CollectedAt:           time.Now().UTC(),
		Freshness:             "fresh",
		HomePaymentBadgesMode: mode,
		FooterCopyright:       projectDisplayLocalizedMap(data.FooterCopyright, sanitizeFooterCopyrightText),
		FooterLegalEntity:     projectDisplayLocalizedMap(data.FooterLegalEntity, sanitizeFooterLegalEntityText),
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
	data, err := s.displaySettings.GetDisplaySettings()
	if err != nil {
		return nil, err
	}
	return buildDisplaySettingsResponse(data), nil
}

func (s *Service) UpdateDisplaySettings(input opscontract.UpdateDisplaySettingsInput) (*opscontract.DisplaySettings, error) {
	if s.displaySettings == nil {
		return nil, opscontract.ErrNotConfigured
	}
	if input.HomePaymentBadgesMode == nil && input.FooterCopyright == nil && input.FooterLegalEntity == nil {
		return nil, opscontract.ErrInvalidInput
	}

	sanitized := opscontract.UpdateDisplaySettingsInput{}
	if input.HomePaymentBadgesMode != nil {
		mode := strings.ToLower(strings.TrimSpace(*input.HomePaymentBadgesMode))
		if !isValidHomePaymentBadgesMode(mode) {
			return nil, opscontract.ErrInvalidInput
		}
		sanitized.HomePaymentBadgesMode = &mode
	}
	if input.FooterCopyright != nil {
		normalized, ok := normalizeInputLocalizedMap(input.FooterCopyright, sanitizeFooterCopyrightText)
		if !ok {
			return nil, opscontract.ErrInvalidInput
		}
		sanitized.FooterCopyright = normalized
	}
	if input.FooterLegalEntity != nil {
		normalized, ok := normalizeInputLocalizedMap(input.FooterLegalEntity, sanitizeFooterLegalEntityText)
		if !ok {
			return nil, opscontract.ErrInvalidInput
		}
		sanitized.FooterLegalEntity = normalized
	}

	updated, err := s.displaySettings.UpdateDisplaySettings(sanitized)
	if err != nil {
		return nil, err
	}
	return buildDisplaySettingsResponse(updated), nil
}

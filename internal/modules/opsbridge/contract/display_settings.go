package contract

import "time"

const (
	HomePaymentBadgesModeFiatCardsOnly = "fiat_cards_only"
	HomePaymentBadgesModeAll           = "all"
	HomePaymentBadgesModeHidden        = "hidden"

	FooterCopyrightMaxRunes   = 200
	FooterLegalEntityMaxRunes = 300
	FooterLegalEntityMaxLines = 2
)

// DisplaySettings 表示暴露给 OPS 的店面展示配置。
type DisplaySettings struct {
	Source                string            `json:"source"`
	CollectedAt           time.Time         `json:"collected_at"`
	Freshness             string            `json:"freshness"`
	HomePaymentBadgesMode string            `json:"home_payment_badges_mode"`
	FooterCopyright       map[string]string `json:"footer_copyright"`
	FooterLegalEntity     map[string]string `json:"footer_legal_entity"`
}

// DisplaySettingsData 表示持久化层读写的店面展示配置快照。
type DisplaySettingsData struct {
	HomePaymentBadgesMode string
	FooterCopyright       map[string]string
	FooterLegalEntity     map[string]string
}

// UpdateDisplaySettingsInput 表示 OPS 更新店面展示配置的 PATCH 入参（至少传 1 项，仅覆写非 nil 字段）。
type UpdateDisplaySettingsInput struct {
	HomePaymentBadgesMode *string           `json:"home_payment_badges_mode,omitempty"`
	FooterCopyright       map[string]string `json:"footer_copyright,omitempty"`
	FooterLegalEntity     map[string]string `json:"footer_legal_entity,omitempty"`
}

// DisplaySettingsStore 定义 opsbridge 读写店面展示配置的窄端口。
type DisplaySettingsStore interface {
	GetDisplaySettings() (DisplaySettingsData, error)
	UpdateDisplaySettings(input UpdateDisplaySettingsInput) (DisplaySettingsData, error)
}

// DisplaySettingsHandler 供 opsbridge HTTP Handler 调用的店面展示配置接口。
type DisplaySettingsHandler interface {
	DisplaySettings() (*DisplaySettings, error)
	UpdateDisplaySettings(input UpdateDisplaySettingsInput) (*DisplaySettings, error)
}

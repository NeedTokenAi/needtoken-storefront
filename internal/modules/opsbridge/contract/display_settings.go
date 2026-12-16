package contract

import "time"

const (
	HomePaymentBadgesModeFiatCardsOnly = "fiat_cards_only"
	HomePaymentBadgesModeAll           = "all"
	HomePaymentBadgesModeHidden        = "hidden"
)

// DisplaySettings 表示暴露给 OPS 的店面展示配置。
type DisplaySettings struct {
	Source                string    `json:"source"`
	CollectedAt           time.Time `json:"collected_at"`
	Freshness             string    `json:"freshness"`
	HomePaymentBadgesMode string    `json:"home_payment_badges_mode"`
}

// UpdateDisplaySettingsInput 表示 OPS 更新店面展示配置的请求入参。
type UpdateDisplaySettingsInput struct {
	HomePaymentBadgesMode string `json:"home_payment_badges_mode"`
}

// DisplaySettingsStore 定义 opsbridge 读写店面展示配置的窄端口。
type DisplaySettingsStore interface {
	GetHomePaymentBadgesMode() (string, error)
	UpdateHomePaymentBadgesMode(mode string) (string, error)
}

// DisplaySettingsHandler 供 opsbridge HTTP Handler 调用的店面展示配置接口。
type DisplaySettingsHandler interface {
	DisplaySettings() (*DisplaySettings, error)
	UpdateDisplaySettings(input UpdateDisplaySettingsInput) (*DisplaySettings, error)
}

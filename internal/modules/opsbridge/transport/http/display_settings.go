package http

import (
	"bytes"
	"encoding/json"
	"io"

	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

func decodeStrictStringJSON(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", false
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", false
	}
	return value, true
}

func decodeStrictLocalizedJSON(raw json.RawMessage) (map[string]string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, false
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &entries); err != nil || entries == nil {
		return nil, false
	}
	out := make(map[string]string, len(entries))
	for key, valRaw := range entries {
		text, ok := decodeStrictStringJSON(valRaw)
		if !ok {
			return nil, false
		}
		out[key] = text
	}
	return out, true
}

func decodeUpdateDisplaySettingsInput(body []byte) (opscontract.UpdateDisplaySettingsInput, bool) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return opscontract.UpdateDisplaySettingsInput{}, false
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &rawMap); err != nil || rawMap == nil {
		return opscontract.UpdateDisplaySettingsInput{}, false
	}

	var input opscontract.UpdateDisplaySettingsInput
	if rawMode, exists := rawMap["home_payment_badges_mode"]; exists {
		mode, ok := decodeStrictStringJSON(rawMode)
		if !ok {
			return opscontract.UpdateDisplaySettingsInput{}, false
		}
		input.HomePaymentBadgesMode = &mode
	}
	if rawCopyright, exists := rawMap["footer_copyright"]; exists {
		localized, ok := decodeStrictLocalizedJSON(rawCopyright)
		if !ok {
			return opscontract.UpdateDisplaySettingsInput{}, false
		}
		input.FooterCopyright = localized
	}
	if rawEntity, exists := rawMap["footer_legal_entity"]; exists {
		localized, ok := decodeStrictLocalizedJSON(rawEntity)
		if !ok {
			return opscontract.UpdateDisplaySettingsInput{}, false
		}
		input.FooterLegalEntity = localized
	}
	return input, true
}

func (h *Handler) DisplaySettings(c *gin.Context) {
	if h.displaySettings == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	res, err := h.displaySettings.DisplaySettings()
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

func (h *Handler) UpdateDisplaySettings(c *gin.Context) {
	if h.displaySettings == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		fail(c, opscontract.ErrInvalidInput)
		return
	}
	req, ok := decodeUpdateDisplaySettingsInput(body)
	if !ok {
		fail(c, opscontract.ErrInvalidInput)
		return
	}
	res, err := h.displaySettings.UpdateDisplaySettings(req)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

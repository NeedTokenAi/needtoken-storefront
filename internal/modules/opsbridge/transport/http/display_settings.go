package http

import (
	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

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
	var req opscontract.UpdateDisplaySettingsInput
	if err := c.ShouldBindJSON(&req); err != nil {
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

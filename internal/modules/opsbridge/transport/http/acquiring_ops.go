package http

import (
	"strconv"
	"strings"

	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

func (h *Handler) AcquiringPayments(c *gin.Context) {
	if h.acquiringOps == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	pageSize, _ := strconv.Atoi(c.Query("page_size"))
	res, err := h.acquiringOps.ListAcquiringPayments(opscontract.AcquiringPaymentsFilter{
		ProviderType:       strings.TrimSpace(c.Query("provider_type")),
		Status:             strings.TrimSpace(c.Query("status")),
		OrderNo:            strings.TrimSpace(c.Query("order_no")),
		ProviderRef:        strings.TrimSpace(c.Query("provider_ref")),
		PaymentEnvironment: strings.TrimSpace(c.Query("payment_environment")),
		Page:               page,
		PageSize:           pageSize,
	})
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

func (h *Handler) RefreshAcquiringPayment(c *gin.Context) {
	if h.acquiringOps == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		fail(c, opscontract.ErrInvalidInput)
		return
	}
	res, err := h.acquiringOps.RefreshAcquiringPayment(c.Request.Context(), uint(id))
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

func (h *Handler) AcquiringWebhookLogs(c *gin.Context) {
	if h.acquiringOps == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	pageSize, _ := strconv.Atoi(c.Query("page_size"))
	var channelID uint
	if raw := strings.TrimSpace(c.Query("channel_id")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			fail(c, opscontract.ErrInvalidInput)
			return
		}
		channelID = uint(parsed)
	}
	res, err := h.acquiringOps.ListAcquiringWebhookLogs(opscontract.AcquiringWebhookLogsFilter{
		ProviderType: strings.TrimSpace(c.Query("provider_type")),
		ChannelID:    channelID,
		OrderNo:      strings.TrimSpace(c.Query("order_no")),
		EventID:      strings.TrimSpace(c.Query("event_id")),
		VerifyStatus: strings.TrimSpace(c.Query("verify_status")),
		Page:         page,
		PageSize:     pageSize,
	})
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

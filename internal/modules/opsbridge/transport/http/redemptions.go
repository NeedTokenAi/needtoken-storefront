package http

import (
	"strconv"
	"strings"

	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

func (h *Handler) Redemptions(c *gin.Context) {
	if h.redemptions == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	pageSize, _ := strconv.Atoi(c.Query("page_size"))
	var productID, skuID uint
	if raw := strings.TrimSpace(c.Query("product_id")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			fail(c, opscontract.ErrInvalidInput)
			return
		}
		productID = uint(parsed)
	}
	if raw := strings.TrimSpace(c.Query("sku_id")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			fail(c, opscontract.ErrInvalidInput)
			return
		}
		skuID = uint(parsed)
	}
	res, err := h.redemptions.ListRedemptions(redemptioncontract.VoucherListFilter{
		Page:               page,
		PageSize:           pageSize,
		BatchNo:            strings.TrimSpace(c.Query("batch_no")),
		Status:             strings.TrimSpace(c.Query("status")),
		ProductID:          productID,
		SKUID:              skuID,
		ChannelTag:         strings.TrimSpace(c.Query("channel_tag")),
		PaymentEnvironment: strings.TrimSpace(c.Query("payment_environment")),
		Keyword:            strings.TrimSpace(c.Query("keyword")),
	})
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

func (h *Handler) RedemptionBatches(c *gin.Context) {
	if h.redemptions == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	pageSize, _ := strconv.Atoi(c.Query("page_size"))
	var productID, skuID uint
	if raw := strings.TrimSpace(c.Query("product_id")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			fail(c, opscontract.ErrInvalidInput)
			return
		}
		productID = uint(parsed)
	}
	if raw := strings.TrimSpace(c.Query("sku_id")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			fail(c, opscontract.ErrInvalidInput)
			return
		}
		skuID = uint(parsed)
	}
	res, err := h.redemptions.ListRedemptionBatches(redemptioncontract.BatchListFilter{
		Page:               page,
		PageSize:           pageSize,
		BatchNo:            strings.TrimSpace(c.Query("batch_no")),
		ProductID:          productID,
		SKUID:              skuID,
		ChannelTag:         strings.TrimSpace(c.Query("channel_tag")),
		PaymentEnvironment: strings.TrimSpace(c.Query("payment_environment")),
		Keyword:            strings.TrimSpace(c.Query("keyword")),
	})
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

func (h *Handler) GenerateRedemptions(c *gin.Context) {
	if h.redemptions == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	c.Header("Cache-Control", "no-store")
	var req redemptioncontract.GenerateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, opscontract.ErrInvalidInput)
		return
	}
	res, err := h.redemptions.GenerateRedemptions(req)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

func (h *Handler) VoidRedemption(c *gin.Context) {
	if h.redemptions == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		fail(c, opscontract.ErrInvalidInput)
		return
	}
	var req opscontract.VoidRedemptionInput
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, opscontract.ErrInvalidInput)
			return
		}
	}
	res, err := h.redemptions.VoidRedemption(uint(id), req.VoidReason)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

func (h *Handler) VoidRedemptionBatch(c *gin.Context) {
	if h.redemptions == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	batchNo := strings.TrimSpace(c.Param("batch_no"))
	if batchNo == "" {
		fail(c, opscontract.ErrInvalidInput)
		return
	}
	var req opscontract.VoidRedemptionInput
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, opscontract.ErrInvalidInput)
			return
		}
	}
	res, err := h.redemptions.VoidRedemptionBatch(batchNo, req.VoidReason)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

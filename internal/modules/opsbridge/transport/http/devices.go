package http

import (
	"strconv"

	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

type opsDeviceActionRequest struct {
	Reason string `json:"reason"`
}

func parseOpsUserID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		fail(c, opscontract.ErrInvalidInput)
		return 0, false
	}
	return uint(id), true
}

func (h *Handler) ListUserDevices(c *gin.Context) {
	if h.userDevices == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	uid, ok := parseOpsUserID(c)
	if !ok {
		return
	}
	res, err := h.userDevices.ListUserDevices(uid)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, res)
}

func (h *Handler) KickUserDevice(c *gin.Context) {
	if h.userDevices == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	uid, ok := parseOpsUserID(c)
	if !ok {
		return
	}
	var req opsDeviceActionRequest
	_ = c.ShouldBindJSON(&req)
	revoked, err := h.userDevices.KickUserDevice(uid, c.Param("device_id"), req.Reason)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, gin.H{"revoked_count": revoked})
}

func (h *Handler) KickAllUserDevices(c *gin.Context) {
	if h.userDevices == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	uid, ok := parseOpsUserID(c)
	if !ok {
		return
	}
	var req opsDeviceActionRequest
	_ = c.ShouldBindJSON(&req)
	revoked, err := h.userDevices.KickAllUserDevices(uid, req.Reason)
	if err != nil {
		fail(c, err)
		return
	}
	response.Success(c, gin.H{"revoked_count": revoked})
}

func (h *Handler) BlockUserDevice(c *gin.Context) {
	if h.userDevices == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	uid, ok := parseOpsUserID(c)
	if !ok {
		return
	}
	var req opsDeviceActionRequest
	_ = c.ShouldBindJSON(&req)
	if err := h.userDevices.BlockUserDevice(uid, c.Param("device_id"), req.Reason); err != nil {
		fail(c, err)
		return
	}
	response.Success(c, gin.H{"blocked": true})
}

func (h *Handler) UnblockUserDevice(c *gin.Context) {
	if h.userDevices == nil {
		fail(c, opscontract.ErrNotConfigured)
		return
	}
	uid, ok := parseOpsUserID(c)
	if !ok {
		return
	}
	if err := h.userDevices.UnblockUserDevice(uid, c.Param("device_id")); err != nil {
		fail(c, err)
		return
	}
	response.Success(c, gin.H{"blocked": false})
}

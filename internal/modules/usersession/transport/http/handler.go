package http

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/usersession/application"
	"github.com/dujiao-next/internal/modules/usersession/contract"
	"github.com/dujiao-next/internal/modules/usersession/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

const (
	DeviceIDCookieName   = "nt_did"
	DeviceIDCookieMaxAge = 365 * 24 * 3600
)

type Handler struct {
	service *application.Service
}

func NewHandler(service *application.Service) *Handler {
	return &Handler{service: service}
}

func RegisterUserRoutes(routes gin.IRoutes, h *Handler) {
	if routes == nil || h == nil {
		return
	}
	routes.GET("/me/devices", h.GetMyDevices)
	routes.POST("/me/devices/heartbeat", h.Heartbeat)
	routes.POST("/me/devices/kick-others", h.KickOtherDevices)
	routes.POST("/me/devices/:device_id/kick", h.KickDevice)
	routes.POST("/me/devices/:device_id/block", h.BlockDevice)
	routes.POST("/me/devices/:device_id/unblock", h.UnblockDevice)
	routes.POST("/me/login-notices/:notice_id/decide", h.DecideLoginNotice)
	routes.GET("/me/session-events", h.StreamSessionEvents)
}

func isSecureRequest(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	if c.Request.TLS != nil {
		return true
	}
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Forwarded-Proto")), "https") {
		return true
	}
	return strings.Contains(strings.ToLower(c.GetHeader("CF-Visitor")), `"https"`)
}

// EnsureDeviceCookie 读取或签发浏览器设备标识 Cookie（HttpOnly），返回原始 token。
func EnsureDeviceCookie(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if existing, err := c.Cookie(DeviceIDCookieName); err == nil && len(strings.TrimSpace(existing)) >= 16 {
		return strings.TrimSpace(existing)
	}
	tok, err := domain.GenerateOpaqueID("d")
	if err != nil {
		return ""
	}
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     DeviceIDCookieName,
		Value:    tok,
		Path:     "/",
		MaxAge:   DeviceIDCookieMaxAge,
		HttpOnly: true,
		Secure:   isSecureRequest(c),
		SameSite: http.SameSiteLaxMode,
	})
	return tok
}

func ResolveRequestLocation(c *gin.Context) string {
	if c == nil {
		return ""
	}
	return domain.FormatLocation(
		c.GetHeader("CF-IPCountry"),
		c.GetHeader("CF-IPCity"),
		c.ClientIP(),
	)
}

// CaptureAuthRequestMetaMiddleware 在认证与 2FA 路由上采集客户端设备 Cookie、IP、归属地与 UA。
func CaptureAuthRequestMetaMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		rawTok := EnsureDeviceCookie(c)
		meta := contract.AuthRequestMeta{
			RawDeviceToken: rawTok,
			ClientIP:       c.ClientIP(),
			Location:       ResolveRequestLocation(c),
			UserAgent:      c.GetHeader("User-Agent"),
		}
		c.Request = c.Request.WithContext(contract.WithAuthRequestMeta(c.Request.Context(), meta))
		c.Next()
	}
}

func currentSessionAndDevice(c *gin.Context, svc *application.Service, uid uint) (string, string) {
	sid := strings.TrimSpace(c.GetString("user_session_id"))
	did := strings.TrimSpace(c.GetString("user_device_id"))
	if did == "" && svc != nil {
		rawTok := EnsureDeviceCookie(c)
		did = svc.DeriveDeviceID(uid, rawTok, c.GetHeader("User-Agent"))
	}
	return sid, did
}

func (h *Handler) GetMyDevices(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	sid, did := currentSessionAndDevice(c, h.service, uid)
	overview, err := h.service.GetOverview(c.Request.Context(), uid, sid, did, c.ClientIP())
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, overview)
}

type heartbeatRequest struct {
	Event string `json:"event"`
}

func (h *Handler) Heartbeat(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	var req heartbeatRequest
	_ = c.ShouldBindJSON(&req)
	rawTok := EnsureDeviceCookie(c)
	sid := strings.TrimSpace(c.GetString("user_session_id"))
	notices, err := h.service.Heartbeat(
		c.Request.Context(),
		uid,
		sid,
		rawTok,
		c.ClientIP(),
		ResolveRequestLocation(c),
		c.GetHeader("User-Agent"),
		req.Event,
	)
	if err != nil {
		if errors.Is(err, domain.ErrDeviceBlocked) {
			ginutil.RespondError(c, response.CodeUnauthorized, "error.device_blocked", nil)
			return
		}
		if errors.Is(err, domain.ErrSessionNotFound) {
			ginutil.RespondError(c, response.CodeUnauthorized, "error.token_revoked", nil)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{
		"ok":              true,
		"pending_notices": notices,
	})
}

type decideNoticeRequest struct {
	Action          string `json:"action" binding:"required"`
	DurationMinutes int    `json:"duration_minutes"`
}

func (h *Handler) DecideLoginNotice(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	var req decideNoticeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	sid := strings.TrimSpace(c.GetString("user_session_id"))
	res, err := h.service.DecideLoginNotice(
		c.Request.Context(),
		uid,
		sid,
		c.Param("notice_id"),
		req.Action,
		req.DurationMinutes,
	)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrNoticeNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.session_not_found", nil)
		case errors.Is(err, domain.ErrInvalidDecision):
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		}
		return
	}
	response.Success(c, res)
}

func (h *Handler) KickDevice(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	sid, did := currentSessionAndDevice(c, h.service, uid)
	count, err := h.service.KickDevice(c.Request.Context(), uid, c.Param("device_id"), did, sid, "kicked_by_user", false)
	if err != nil {
		if errors.Is(err, domain.ErrCannotKickCurrentDevice) {
			ginutil.RespondError(c, response.CodeBadRequest, "error.cannot_kick_current_device", nil)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"revoked_count": count})
}

func (h *Handler) KickOtherDevices(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	sid, _ := currentSessionAndDevice(c, h.service, uid)
	count, err := h.service.KickOtherDevices(c.Request.Context(), uid, sid, "kicked_other_devices")
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"revoked_count": count})
}

type blockDeviceRequest struct {
	Reason string `json:"reason"`
}

func (h *Handler) BlockDevice(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	var req blockDeviceRequest
	_ = c.ShouldBindJSON(&req)
	sid, did := currentSessionAndDevice(c, h.service, uid)
	if err := h.service.BlockDevice(c.Request.Context(), uid, c.Param("device_id"), did, sid, req.Reason, false); err != nil {
		if errors.Is(err, domain.ErrCannotBlockCurrentDevice) {
			ginutil.RespondError(c, response.CodeBadRequest, "error.cannot_block_current_device", nil)
			return
		}
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"blocked": true})
}

func (h *Handler) UnblockDevice(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	if err := h.service.UnblockDevice(c.Request.Context(), uid, c.Param("device_id")); err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", err)
		return
	}
	response.Success(c, gin.H{"blocked": false})
}

func (h *Handler) StreamSessionEvents(c *gin.Context) {
	uid, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		ginutil.RespondError(c, response.CodeInternal, "error.internal_error", nil)
		return
	}
	sid := strings.TrimSpace(c.GetString("user_session_id"))

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache, no-store")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer.WriteHeader(http.StatusOK)
	_, _ = fmt.Fprintf(c.Writer, "event: ready\ndata: {\"ok\":true}\n\n")
	flusher.Flush()

	ch, unsub := h.service.Subscribe(uid, sid)
	defer unsub()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	ctx := c.Request.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_, _ = fmt.Fprintf(c.Writer, ": keepalive\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			payload, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", ev.Type, string(payload))
			flusher.Flush()
		}
	}
}

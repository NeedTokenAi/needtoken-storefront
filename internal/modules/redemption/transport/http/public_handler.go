package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/i18n"
	captcha "github.com/dujiao-next/internal/modules/captcha/contract"
	captchahttp "github.com/dujiao-next/internal/modules/captcha/transport/http"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

// PublicService 是公开 C 端核销接口依赖的窄服务端口。
type PublicService interface {
	Preview(rawCode string, viewerUserID uint) (*redemptioncontract.PreviewResult, error)
	Redeem(ctx context.Context, input redemptioncontract.RedeemInput) (*redemptioncontract.RedeemResult, error)
	Lookup(rawCodes []string) (*redemptioncontract.LookupResult, error)
}

// CaptchaVerifier 是核销接口所需的验证码端口。
type CaptchaVerifier interface {
	Verify(scene string, payload captchahttp.CaptchaPayloadRequest, clientIP string) error
}

// PublicHandler 处理公开 C 端卡密预检、核销与自助批量查卡请求。
type PublicHandler struct {
	service PublicService
	captcha CaptchaVerifier
}

// NewPublicHandler 构造公开核销 HTTP Handler。
func NewPublicHandler(service PublicService, captcha CaptchaVerifier) *PublicHandler {
	if service == nil {
		panic("redemption public handler: service is nil")
	}
	return &PublicHandler{
		service: service,
		captcha: captcha,
	}
}

type previewRequest struct {
	Code string `json:"code" binding:"required"`
}

type redeemRequest struct {
	Code           string                            `json:"code" binding:"required"`
	Email          string                            `json:"email"`
	GuestPassword  string                            `json:"guest_password"`
	IdempotencyKey string                            `json:"idempotency_key"`
	CaptchaPayload captchahttp.CaptchaPayloadRequest `json:"captcha_payload"`
}

type lookupRequest struct {
	Codes []string `json:"codes" binding:"required"`
}

// Preview 公开只读预检卡密状态与脱敏商品摘要。
func (h *PublicHandler) Preview(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req previewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	res, err := h.service.Preview(req.Code, optionalUserID(c))
	if err != nil {
		respondRedemptionError(c, err)
		return
	}
	response.Success(c, res)
}

// Redeem 公开卡密核销（支持可选登录态提取：登录归属用户，未登录校验游客邮箱并自动签发查询密码）。
func (h *PublicHandler) Redeem(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req redeemRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	if h.captcha != nil {
		if captchaErr := h.captcha.Verify(constants.CaptchaSceneRedemptionRedeem, req.CaptchaPayload, c.ClientIP()); captchaErr != nil {
			respondCaptchaError(c, captchaErr)
			return
		}
	}

	tenant := resellercontract.TenantOrMain(c.Request.Context())
	var resellerID *uint
	var resellerDomain string
	if tenant.IsReseller() && tenant.ResellerID != nil {
		rid := *tenant.ResellerID
		resellerID = &rid
		resellerDomain = tenant.PrimaryDomain
		if resellerDomain == "" {
			resellerDomain = tenant.Host
		}
	}

	res, err := h.service.Redeem(c.Request.Context(), redemptioncontract.RedeemInput{
		Code:              req.Code,
		UserID:            optionalUserID(c),
		Email:             req.Email,
		GuestPassword:     req.GuestPassword,
		Locale:            i18n.ResolveLocale(c),
		IdempotencyKey:    req.IdempotencyKey,
		ClientIP:          c.ClientIP(),
		UserAgent:         c.GetHeader("User-Agent"),
		ClientFingerprint: strings.TrimSpace(c.GetHeader("X-Client-Fingerprint")),
		ResellerID:        resellerID,
		ResellerDomain:    resellerDomain,
	})
	if err != nil {
		respondRedemptionError(c, err)
		return
	}
	response.Success(c, res)
}

// Lookup 公开自助批量查询卡密状态（单次上限 10 个，仅返回脱敏状态与脱敏订单号）。
func (h *PublicHandler) Lookup(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req lookupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	res, err := h.service.Lookup(req.Codes)
	if err != nil {
		respondRedemptionError(c, err)
		return
	}
	response.Success(c, res)
}

func optionalUserID(c *gin.Context) uint {
	if c == nil {
		return 0
	}
	raw, exists := c.Get("user_id")
	if !exists {
		return 0
	}
	switch v := raw.(type) {
	case uint:
		return v
	case int:
		if v > 0 {
			return uint(v)
		}
	case float64:
		if v > 0 {
			return uint(v)
		}
	}
	return 0
}

func respondCaptchaError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, captcha.ErrRequired):
		respondErrorWithCode(c, response.CodeBadRequest, "error.captcha_required", "captcha_required", nil)
	case errors.Is(err, captcha.ErrInvalid):
		respondErrorWithCode(c, response.CodeBadRequest, "error.captcha_invalid", "captcha_invalid", nil)
	case errors.Is(err, captcha.ErrConfigInvalid):
		respondErrorWithCode(c, response.CodeInternal, "error.captcha_config_invalid", "captcha_config_invalid", err)
	default:
		respondErrorWithCode(c, response.CodeInternal, "error.captcha_verify_failed", "captcha_verify_failed", err)
	}
}

func respondRedemptionError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, redemptioncontract.ErrCodeIsGiftCard):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_code_is_gift_card", "code_is_gift_card", nil)
	case errors.Is(err, redemptioncontract.ErrInvalidOrUnavailable):
		respondErrorWithCode(c, response.CodeNotFound, "error.redemption_invalid_or_unavailable", "redemption_invalid_or_unavailable", nil)
	case errors.Is(err, redemptioncontract.ErrAlreadyRedeemed):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_already_redeemed", "redemption_already_redeemed", nil)
	case errors.Is(err, redemptioncontract.ErrVoided):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_voided", "redemption_voided", nil)
	case errors.Is(err, redemptioncontract.ErrExpired):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_expired", "redemption_expired", nil)
	case errors.Is(err, redemptioncontract.ErrConflict):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_conflict", "redemption_conflict", nil)
	case errors.Is(err, redemptioncontract.ErrLoginRequired):
		respondErrorWithCode(c, response.CodeForbidden, "error.redemption_login_required", "redemption_login_required", nil)
	case errors.Is(err, redemptioncontract.ErrGuestEmailRequired):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_guest_email_required", "redemption_guest_email_required", nil)
	case errors.Is(err, redemptioncontract.ErrGuestEmailInvalid):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_guest_email_invalid", "redemption_guest_email_invalid", nil)
	case errors.Is(err, redemptioncontract.ErrGuestPasswordTooShort):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_guest_password_too_short", "redemption_guest_password_too_short", nil)
	case errors.Is(err, redemptioncontract.ErrProductUnavailable):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_product_unavailable", "redemption_product_unavailable", nil)
	case errors.Is(err, redemptioncontract.ErrStockInsufficient):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_stock_insufficient", "redemption_stock_insufficient", nil)
	case errors.Is(err, redemptioncontract.ErrLookupLimitExceeded):
		respondErrorWithCode(c, response.CodeBadRequest, "error.redemption_lookup_limit_exceeded", "redemption_lookup_limit_exceeded", nil)
	case errors.Is(err, redemptioncontract.ErrInvalidInput):
		respondErrorWithCode(c, response.CodeBadRequest, "error.bad_request", "invalid_input", nil)
	default:
		respondErrorWithCode(c, response.CodeInternal, "error.redemption_redeem_failed", "redemption_redeem_failed", err)
	}
}

func respondErrorWithCode(c *gin.Context, statusCode int, msgKey, errorCode string, cause error) {
	locale := i18n.ResolveLocale(c)
	msg := i18n.T(locale, msgKey)
	if cause != nil {
		ginutil.RequestLog(c).Errorw("redemption_handler_error",
			"code", statusCode,
			"error_code", errorCode,
			"error", cause,
		)
	}
	payload := gin.H{
		"error_code": errorCode,
	}
	if reqID, ok := c.Get("request_id"); ok {
		if id, ok := reqID.(string); ok && id != "" {
			payload["request_id"] = id
		}
	}
	c.Set("response_status_code", statusCode)
	c.JSON(http.StatusOK, response.Response{
		StatusCode: statusCode,
		Msg:        msg,
		Data:       payload,
	})
}

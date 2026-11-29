package userauthhttp

import (
	"errors"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	userpresenter "github.com/dujiao-next/internal/modules/identity/userauth/transport/presenter"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"

	"github.com/gin-gonic/gin"
)

var (
	ErrProfileEmpty    = errors.New("user profile empty")
	ErrNicknameInvalid = errors.New("user nickname invalid")
	ErrUsernameInvalid = errors.New("user username invalid")
	ErrUsernameExists  = errors.New("user username exists")
	ErrUserNotFound    = errors.New("user not found")
)

// UserProfileService 是用户资料端点所需的最小端口。
type UserProfileService interface {
	GetUserByID(id uint) (*userdomain.User, error)
	ResolveEmailChangeMode(user *userdomain.User) (string, error)
	ResolvePasswordChangeMode(user *userdomain.User) (string, error)
	UpdateProfile(userID uint, nickname, locale *string) (*userdomain.User, error)
}

// UserUsernameUpdater 是可选的独立登录账号名更新端口。
type UserUsernameUpdater interface {
	UpdateUsername(userID uint, username, currentPassword, totpCode string) (*userdomain.User, error)
}

// UserProfileHandler 处理当前用户资料 HTTP 请求。
type UserProfileHandler struct {
	service UserProfileService
}

func NewUserProfileHandler(service UserProfileService) *UserProfileHandler {
	if service == nil {
		panic("user profile handler: service is nil")
	}
	return &UserProfileHandler{service: service}
}

// UserProfileUpdateRequest 更新资料请求。
type UserProfileUpdateRequest struct {
	Nickname *string `json:"nickname"`
	Locale   *string `json:"locale"`
}

// GetCurrentUser 获取当前用户信息。
func (h *UserProfileHandler) GetCurrentUser(c *gin.Context) {
	id, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}

	user, err := h.service.GetUserByID(id)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.user_fetch_failed", err)
		return
	}
	if user == nil {
		ginutil.RespondError(c, response.CodeNotFound, "error.user_not_found", nil)
		return
	}

	profile, err := h.userProfileResponse(user)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.user_fetch_failed", err)
		return
	}
	response.Success(c, profile)
}

func (h *UserProfileHandler) userProfileResponse(user *userdomain.User) (userpresenter.UserProfileResp, error) {
	emailMode, err := h.service.ResolveEmailChangeMode(user)
	if err != nil {
		return userpresenter.UserProfileResp{}, err
	}
	passwordMode, err := h.service.ResolvePasswordChangeMode(user)
	if err != nil {
		return userpresenter.UserProfileResp{}, err
	}
	return userpresenter.NewUserProfileResp(user, emailMode, passwordMode), nil
}

// UpdateUserProfile 更新用户资料。
func (h *UserProfileHandler) UpdateUserProfile(c *gin.Context) {
	id, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}

	var req UserProfileUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}

	user, err := h.service.UpdateProfile(id, req.Nickname, req.Locale)
	if err != nil {
		switch {
		case errors.Is(err, ErrProfileEmpty):
			ginutil.RespondError(c, response.CodeBadRequest, "error.profile_empty", nil)
		case errors.Is(err, ErrNicknameInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.nickname_invalid", nil)
		case errors.Is(err, ErrUserNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.user_not_found", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.user_update_failed", err)
		}
		return
	}

	profile, err := h.userProfileResponse(user)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.user_update_failed", err)
		return
	}
	response.Success(c, profile)
}

// UserUsernameUpdateRequest 更新独立登录账号名请求。
type UserUsernameUpdateRequest struct {
	Username        string `json:"username" binding:"required"`
	CurrentPassword string `json:"current_password"`
	TOTPCode        string `json:"totp_code"`
}

// UpdateUsername 设置或更新当前用户的登录账号名。
func (h *UserProfileHandler) UpdateUsername(c *gin.Context) {
	id, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	updater, ok := h.service.(UserUsernameUpdater)
	if !ok {
		ginutil.RespondError(c, response.CodeInternal, "error.user_update_failed", nil)
		return
	}
	var req UserUsernameUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	user, err := updater.UpdateUsername(id, req.Username, req.CurrentPassword, req.TOTPCode)
	if err != nil {
		switch {
		case errors.Is(err, ErrUsernameInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.username_invalid", nil)
		case errors.Is(err, ErrUsernameExists):
			ginutil.RespondError(c, response.CodeBadRequest, "error.username_exists", nil)
		case errors.Is(err, ErrInvalidPassword):
			ginutil.RespondError(c, response.CodeBadRequest, "error.password_old_mismatch", nil)
		case errors.Is(err, ErrTOTPCodeInvalid):
			ginutil.RespondError(c, response.CodeBadRequest, "error.totp_code_invalid", nil)
		case errors.Is(err, ErrTOTPTooManyAttempts):
			ginutil.RespondError(c, response.CodeBadRequest, "error.totp_too_many_attempts", nil)
		case errors.Is(err, ErrUserNotFound):
			ginutil.RespondError(c, response.CodeNotFound, "error.user_not_found", nil)
		default:
			ginutil.RespondError(c, response.CodeInternal, "error.user_update_failed", err)
		}
		return
	}
	profile, err := h.userProfileResponse(user)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.user_update_failed", err)
		return
	}
	response.Success(c, profile)
}

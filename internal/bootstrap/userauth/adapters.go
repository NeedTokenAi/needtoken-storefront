package userauthwiring

import (
	"context"
	"errors"
	"fmt"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	"strings"
	"time"

	totpapplication "github.com/dujiao-next/internal/modules/identity/totp/application"
	"github.com/dujiao-next/internal/shared/passwordpolicy"

	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	settingsapp "github.com/dujiao-next/internal/modules/settings/application"

	"github.com/dujiao-next/internal/cache"
	auditlogapp "github.com/dujiao-next/internal/modules/auditlog/application"
	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	googleauthapp "github.com/dujiao-next/internal/modules/identity/googleauth/application"
	telegramauthapp "github.com/dujiao-next/internal/modules/identity/telegramauth/application"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	"github.com/dujiao-next/internal/modules/identity/userauth/challenge"
	usertotpapp "github.com/dujiao-next/internal/modules/identity/userauth/totp/application"
	userauthtransport "github.com/dujiao-next/internal/modules/identity/userauth/transport/http"
	notificationcontract "github.com/dujiao-next/internal/modules/notification/contract"
	usersessionapp "github.com/dujiao-next/internal/modules/usersession/application"
	usersessioncontract "github.com/dujiao-next/internal/modules/usersession/contract"
	usersessiondomain "github.com/dujiao-next/internal/modules/usersession/domain"
)

// userProfileTransportAdapter 将用户认证服务适配为用户资料 transport 端口。
type userProfileTransportAdapter struct {
	service *userauthapp.Service
}

func (a userProfileTransportAdapter) GetUserByID(id uint) (*userdomain.User, error) {
	user, err := a.service.GetUserByID(id)
	return user, mapUserAuthTransportError(err)
}

func (a userProfileTransportAdapter) ResolveEmailChangeMode(user *userdomain.User) (string, error) {
	mode, err := a.service.ResolveEmailChangeMode(user)
	return mode, mapUserAuthTransportError(err)
}

func (a userProfileTransportAdapter) ResolvePasswordChangeMode(user *userdomain.User) (string, error) {
	mode, err := a.service.ResolvePasswordChangeMode(user)
	return mode, mapUserAuthTransportError(err)
}

func (a userProfileTransportAdapter) UpdateProfile(userID uint, nickname, locale *string) (*userdomain.User, error) {
	user, err := a.service.UpdateProfile(userID, nickname, locale)
	return user, mapUserAuthTransportError(err)
}

func (a userProfileTransportAdapter) UpdateUsername(userID uint, username, currentPassword, totpCode string) (*userdomain.User, error) {
	user, err := a.service.UpdateUsername(userID, username, currentPassword, totpCode)
	return user, mapUserAuthTransportError(err)
}

// userEmailTransportAdapter 将用户认证服务适配为更换邮箱 transport 端口。
type userEmailTransportAdapter struct {
	service *userauthapp.Service
}

func (a userEmailTransportAdapter) SendChangeEmailCode(ctx context.Context, userID uint, kind, newEmail, locale string) error {
	return mapUserAuthTransportError(a.service.SendChangeEmailCode(ctx, userID, kind, newEmail, locale))
}

func (a userEmailTransportAdapter) ChangeEmail(userID uint, newEmail, oldCode, newCode string) (*userdomain.User, error) {
	user, err := a.service.ChangeEmail(userID, newEmail, oldCode, newCode)
	return user, mapUserAuthTransportError(err)
}

func (a userEmailTransportAdapter) ResolveEmailChangeMode(user *userdomain.User) (string, error) {
	mode, err := a.service.ResolveEmailChangeMode(user)
	return mode, mapUserAuthTransportError(err)
}

func (a userEmailTransportAdapter) ResolvePasswordChangeMode(user *userdomain.User) (string, error) {
	mode, err := a.service.ResolvePasswordChangeMode(user)
	return mode, mapUserAuthTransportError(err)
}

// userPasswordTransportAdapter 将用户认证/设置服务适配为密码 transport 端口。
type userPasswordTransportAdapter struct {
	auth     *userauthapp.Service
	settings *settingsapp.Service
	sessions *usersessionapp.Service
}

func (a userPasswordTransportAdapter) GetEmailVerificationEnabled(defaultValue bool) (bool, error) {
	return a.settings.GetEmailVerificationEnabled(defaultValue)
}

func (a userPasswordTransportAdapter) ResetPassword(email, code, newPassword string) error {
	if err := a.auth.ResetPassword(email, code, newPassword); err != nil {
		return mapUserAuthTransportError(err)
	}
	return nil
}

func (a userPasswordTransportAdapter) ChangePassword(userID uint, oldPassword, newPassword string) error {
	if err := a.auth.ChangePassword(userID, oldPassword, newPassword); err != nil {
		return mapUserAuthTransportError(err)
	}
	if a.sessions != nil {
		_, _ = a.sessions.KickOtherDevices(context.Background(), userID, "", "password_changed")
	}
	return nil
}

// userVerifyTransportAdapter 将用户认证/设置服务适配为验证码发送端口。
type userVerifyTransportAdapter struct {
	auth     *userauthapp.Service
	settings *settingsapp.Service
}

func (a userVerifyTransportAdapter) GetEmailVerificationEnabled(defaultValue bool) (bool, error) {
	return a.settings.GetEmailVerificationEnabled(defaultValue)
}

func (a userVerifyTransportAdapter) GetRegistrationEnabled(defaultValue bool) (bool, error) {
	return a.settings.GetRegistrationEnabled(defaultValue)
}

func (a userVerifyTransportAdapter) SendVerifyCode(ctx context.Context, email, purpose, locale, inviteCode string) error {
	return mapUserAuthTransportError(a.auth.SendVerifyCode(ctx, email, purpose, locale, inviteCode))
}

func (a userVerifyTransportAdapter) VerifyEmailAuth(ctx context.Context, email, code string) (*userauthtransport.EmailAuthFlowResult, error) {
	result, err := a.auth.VerifyEmailAuth(ctx, email, code)
	if err != nil || result == nil {
		return nil, mapUserAuthTransportError(err)
	}
	out := &userauthtransport.EmailAuthFlowResult{NextStep: result.NextStep, RegistrationCode: result.RegistrationCode}
	if !result.ExpiresAt.IsZero() {
		out.ExpiresAt = result.ExpiresAt.Format(time.RFC3339)
	}
	return out, nil
}

// userTelegramTransportAdapter 将用户认证服务适配为 Telegram widget/MiniApp transport 端口。
type userTelegramTransportAdapter struct {
	auth     *userauthapp.Service
	sessions *usersessionapp.Service
}

// userGoogleTransportAdapter adapts Google authentication application services
// to the user HTTP transport port.
type userGoogleTransportAdapter struct {
	auth     *userauthapp.Service
	sessions *usersessionapp.Service
}

func (a userGoogleTransportAdapter) LoginWithGoogle(ctx context.Context, credential string) (*userauthtransport.AuthLoginResult, error) {
	result, err := a.auth.LoginWithGoogle(userauthapp.LoginWithGoogleInput{
		Credential: credential,
		Context:    ctx,
	})
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, result, "google", "Google 快捷登录")
}

func (a userGoogleTransportAdapter) GetGoogleBinding(userID uint) (*userauthtransport.GoogleBindingResult, error) {
	result, err := a.auth.GetGoogleBinding(userID)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toGoogleTransportBindingResult(result), nil
}

func (a userGoogleTransportAdapter) BindGoogle(ctx context.Context, userID uint, credential string) (*userauthtransport.GoogleBindingResult, error) {
	result, err := a.auth.BindGoogle(userauthapp.BindGoogleInput{
		UserID:     userID,
		Credential: credential,
		Context:    ctx,
	})
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toGoogleTransportBindingResult(result), nil
}

func (a userGoogleTransportAdapter) UnbindGoogle(userID uint) error {
	return mapUserAuthTransportError(a.auth.UnbindGoogle(userID))
}

func (a userGoogleTransportAdapter) CreateGoogleRedirectIntent(
	ctx context.Context,
	flow string,
	userID uint,
	tenant userauthtransport.GoogleRedirectTenant,
) (string, error) {
	state, err := a.auth.CreateGoogleRedirectIntent(
		ctx,
		flow,
		userID,
		toGoogleRedirectApplicationTenant(tenant),
	)
	return state, mapUserAuthTransportError(err)
}

func (a userGoogleTransportAdapter) CompleteGoogleRedirect(
	ctx context.Context,
	state string,
	credential string,
	tenant userauthtransport.GoogleRedirectTenant,
) (*userauthtransport.GoogleRedirectCompletionResult, error) {
	result, err := a.auth.CompleteGoogleRedirect(
		ctx,
		state,
		credential,
		toGoogleRedirectApplicationTenant(tenant),
	)
	var transportResult *userauthtransport.GoogleRedirectCompletionResult
	if result == nil {
		return nil, mapUserAuthTransportError(err)
	}
	transportResult = &userauthtransport.GoogleRedirectCompletionResult{
		Flow:          result.Flow,
		HandoffHandle: result.HandoffHandle,
	}
	return transportResult, mapUserAuthTransportError(err)
}

func (a userGoogleTransportAdapter) ExchangeGoogleRedirectLogin(
	ctx context.Context,
	handle string,
	tenant userauthtransport.GoogleRedirectTenant,
) (*userauthtransport.AuthLoginResult, error) {
	result, err := a.auth.ExchangeGoogleRedirectLogin(
		ctx,
		handle,
		toGoogleRedirectApplicationTenant(tenant),
	)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, result, "google", "Google 重定向登录")
}

func (a userGoogleTransportAdapter) ExchangeGoogleRedirectBind(
	ctx context.Context,
	handle string,
	userID uint,
	tenant userauthtransport.GoogleRedirectTenant,
) (*userauthtransport.GoogleBindingResult, error) {
	result, err := a.auth.ExchangeGoogleRedirectBind(
		ctx,
		handle,
		userID,
		toGoogleRedirectApplicationTenant(tenant),
	)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toGoogleTransportBindingResult(result), nil
}

func toGoogleRedirectApplicationTenant(
	tenant userauthtransport.GoogleRedirectTenant,
) userauthapp.GoogleRedirectTenant {
	return userauthapp.GoogleRedirectTenant{
		Host:          tenant.Host,
		IsMain:        tenant.IsMain,
		HasResellerID: tenant.HasResellerID,
		ResellerID:    tenant.ResellerID,
	}
}

func toGoogleTransportBindingResult(result *userauthapp.GoogleBinding) *userauthtransport.GoogleBindingResult {
	if result == nil {
		return nil
	}
	return &userauthtransport.GoogleBindingResult{
		Identity:    result.Identity,
		Email:       result.Email,
		DisplayName: result.DisplayName,
		CanUnbind:   result.CanUnbind,
	}
}

// toUserAuthTransportLoginResult 转换登录结果，校验设备黑名单，建立服务端设备会话并绑定分销租户。
func toUserAuthTransportLoginResult(
	ctx context.Context,
	auth *userauthapp.Service,
	sessions *usersessionapp.Service,
	result *userauthapp.UserLoginResult,
	loginSource string,
	eventDesc string,
) (*userauthtransport.AuthLoginResult, error) {
	if result == nil {
		return nil, nil
	}
	resellerID := resellercontract.RequestResellerID(ctx)
	meta, _ := usersessioncontract.AuthRequestMetaFromContext(ctx)

	if sessions != nil && result.User != nil && result.User.ID > 0 {
		if result.Token == "" {
			if _, err := sessions.CheckDeviceAllowed(result.User.ID, meta.RawDeviceToken, meta.UserAgent); err != nil {
				return nil, mapUserAuthTransportError(err)
			}
		} else {
			opened, err := sessions.OpenSession(ctx, usersessioncontract.OpenSessionInput{
				UserID:         result.User.ID,
				RawDeviceToken: meta.RawDeviceToken,
				ClientIP:       meta.ClientIP,
				Location:       meta.Location,
				UserAgent:      meta.UserAgent,
				LoginSource:    loginSource,
				Event:          eventDesc,
				ExpiresAt:      result.ExpiresAt,
			})
			if err != nil {
				return nil, mapUserAuthTransportError(err)
			}
			token, signErr := auth.AttachSessionToUserJWT(result.Token, opened.SessionID, opened.DeviceID, resellerID, 24*30)
			if signErr != nil {
				return nil, signErr
			}
			return &userauthtransport.AuthLoginResult{
				RequiresTOTP:        result.RequiresTOTP,
				RequiresEmailVerify: result.RequiresEmailVerify,
				MaskedEmail:         result.MaskedEmail,
				TrustedDeviceToken:  result.TrustedDeviceToken,
				User:                result.User,
				Token:               token,
				ExpiresAt:           result.ExpiresAt,
				ChallengeToken:      result.ChallengeToken,
				ChallengeExpiresAt:  result.ChallengeExpiresAt,
				InviteRequired:      result.InviteRequired,
				InviteTicket:        result.InviteTicket,
			}, nil
		}
	}

	token, err := auth.BindUserTokenTenant(result.Token, resellerID)
	if err != nil {
		return nil, err
	}
	return &userauthtransport.AuthLoginResult{
		RequiresTOTP:        result.RequiresTOTP,
		RequiresEmailVerify: result.RequiresEmailVerify,
		MaskedEmail:         result.MaskedEmail,
		TrustedDeviceToken:  result.TrustedDeviceToken,
		User:                result.User,
		Token:               token,
		ExpiresAt:           result.ExpiresAt,
		ChallengeToken:      result.ChallengeToken,
		ChallengeExpiresAt:  result.ChallengeExpiresAt,
		InviteRequired:      result.InviteRequired,
		InviteTicket:        result.InviteTicket,
	}, nil
}

// userInviteTransportAdapter 将第三方登录补填邀请码用例适配为 transport 端口。
type userInviteTransportAdapter struct {
	auth     *userauthapp.Service
	sessions *usersessionapp.Service
}

func (a userInviteTransportAdapter) CompleteInviteRegistration(ctx context.Context, ticket, inviteCode string) (*userauthtransport.AuthLoginResult, error) {
	res, err := a.auth.CompleteInviteRegistration(ctx, ticket, inviteCode)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, res, "web", "邀请注册登录")
}

func (a userTelegramTransportAdapter) toServicePayload(payload userauthtransport.TelegramAuthPayload) telegramauthapp.LoginPayload {
	return telegramauthapp.LoginPayload{
		ID:        payload.ID,
		FirstName: payload.FirstName,
		LastName:  payload.LastName,
		Username:  payload.Username,
		PhotoURL:  payload.PhotoURL,
		AuthDate:  payload.AuthDate,
		Hash:      payload.Hash,
	}
}

func (a userTelegramTransportAdapter) LoginWithTelegram(ctx context.Context, payload userauthtransport.TelegramAuthPayload) (*userauthtransport.AuthLoginResult, error) {
	res, err := a.auth.LoginWithTelegram(userauthapp.LoginWithTelegramInput{
		Payload: a.toServicePayload(payload),
		Context: ctx,
	})
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, res, "telegram", "Telegram 快捷登录")
}

func (a userTelegramTransportAdapter) LoginWithTelegramMiniApp(ctx context.Context, initData string) (*userauthtransport.AuthLoginResult, error) {
	res, err := a.auth.LoginWithTelegramMiniApp(userauthapp.LoginWithTelegramMiniAppInput{
		InitData: initData,
		Context:  ctx,
	})
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, res, "telegram", "Telegram 小程序登录")
}

func (a userTelegramTransportAdapter) GetTelegramBinding(userID uint) (*userauthtransport.TelegramBindingResult, error) {
	binding, err := a.auth.GetTelegramBinding(userID)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	if binding == nil {
		return nil, nil
	}
	return &userauthtransport.TelegramBindingResult{
		Identity:  binding.Identity,
		CanUnbind: binding.CanUnbind,
	}, nil
}

func (a userTelegramTransportAdapter) BindTelegram(ctx context.Context, userID uint, payload userauthtransport.TelegramAuthPayload) (*externalidentitydomain.Identity, error) {
	identity, err := a.auth.BindTelegram(userauthapp.BindTelegramInput{
		UserID:  userID,
		Payload: a.toServicePayload(payload),
		Context: ctx,
	})
	return identity, mapUserAuthTransportError(err)
}

func (a userTelegramTransportAdapter) BindTelegramMiniApp(ctx context.Context, userID uint, initData string) (*externalidentitydomain.Identity, error) {
	identity, err := a.auth.BindTelegramMiniApp(userauthapp.BindTelegramMiniAppInput{
		UserID:   userID,
		InitData: initData,
		Context:  ctx,
	})
	return identity, mapUserAuthTransportError(err)
}

func (a userTelegramTransportAdapter) UnbindTelegram(userID uint) error {
	return mapUserAuthTransportError(a.auth.UnbindTelegram(userID))
}

// userTelegramOIDCTransportAdapter 将用户认证服务适配为 Telegram OIDC transport 端口。
type userTelegramOIDCTransportAdapter struct {
	auth     *userauthapp.Service
	sessions *usersessionapp.Service
}

func (a userTelegramOIDCTransportAdapter) StartTelegramOIDC(ctx context.Context, intent string, userID uint) (string, error) {
	authURL, err := a.auth.StartTelegramOIDC(userauthapp.StartTelegramOIDCInput{
		Intent:  intent,
		UserID:  userID,
		Context: ctx,
	})
	return authURL, mapUserAuthTransportError(err)
}

func (a userTelegramOIDCTransportAdapter) LoginWithTelegramOIDC(ctx context.Context, code, state string) (*userauthtransport.AuthLoginResult, error) {
	res, err := a.auth.LoginWithTelegramOIDC(userauthapp.LoginWithTelegramOIDCInput{
		Code:    code,
		State:   state,
		Context: ctx,
	})
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, res, "telegram", "Telegram OIDC 登录")
}

func (a userTelegramOIDCTransportAdapter) BindTelegramOIDC(ctx context.Context, userID uint, code, state string) (*externalidentitydomain.Identity, error) {
	identity, err := a.auth.BindTelegramOIDC(userauthapp.BindTelegramOIDCInput{
		UserID:  userID,
		Code:    code,
		State:   state,
		Context: ctx,
	})
	return identity, mapUserAuthTransportError(err)
}

// userLoginTransportAdapter 将设置/认证服务适配为注册登录 transport 端口。
type userLoginTransportAdapter struct {
	auth     *userauthapp.Service
	settings *settingsapp.Service
	sessions *usersessionapp.Service
}

func (a userLoginTransportAdapter) GetRegistrationEnabled(defaultValue bool) (bool, error) {
	return a.settings.GetRegistrationEnabled(defaultValue)
}

func (a userLoginTransportAdapter) GetEmailVerificationEnabled(defaultValue bool) (bool, error) {
	return a.settings.GetEmailVerificationEnabled(defaultValue)
}

func (a userLoginTransportAdapter) Register(ctx context.Context, email, password, code, inviteCode string, agreementAccepted, emailVerificationEnabled bool) (*userdomain.User, string, time.Time, error) {
	user, token, expiresAt, err := a.auth.Register(email, password, code, inviteCode, agreementAccepted, emailVerificationEnabled)
	if err != nil {
		return user, token, expiresAt, mapUserAuthTransportError(err)
	}
	resellerID := resellercontract.RequestResellerID(ctx)
	if a.sessions != nil && user != nil && user.ID > 0 && token != "" {
		meta, _ := usersessioncontract.AuthRequestMetaFromContext(ctx)
		if opened, oErr := a.sessions.OpenSession(ctx, usersessioncontract.OpenSessionInput{
			UserID:         user.ID,
			RawDeviceToken: meta.RawDeviceToken,
			ClientIP:       meta.ClientIP,
			Location:       meta.Location,
			UserAgent:      meta.UserAgent,
			LoginSource:    "web",
			Event:          "注册并自动登录",
			ExpiresAt:      expiresAt,
		}); oErr == nil {
			token, err = a.auth.AttachSessionToUserJWT(token, opened.SessionID, opened.DeviceID, resellerID, 24*30)
			return user, token, expiresAt, err
		}
	}
	token, err = a.auth.BindUserTokenTenant(token, resellerID)
	return user, token, expiresAt, err
}

func (a userLoginTransportAdapter) LoginStep1(ctx context.Context, email, password string, rememberMe bool) (*userauthtransport.AuthLoginResult, error) {
	res, err := a.auth.LoginStep1(email, password, rememberMe)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, res, "web", "账号密码登录")
}

func (a userLoginTransportAdapter) LoginStep1WithEnv(ctx context.Context, params userauthtransport.LoginContextParams) (*userauthtransport.AuthLoginResult, error) {
	meta := usersessioncontract.AuthRequestMeta{
		ClientIP:  params.ClientIP,
		UserAgent: params.UserAgent,
	}
	if existing, ok := usersessioncontract.AuthRequestMetaFromContext(ctx); ok {
		meta = existing
		if meta.ClientIP == "" {
			meta.ClientIP = params.ClientIP
		}
		if meta.UserAgent == "" {
			meta.UserAgent = params.UserAgent
		}
	}
	ctxWithMeta := usersessioncontract.WithAuthRequestMeta(ctx, meta)
	res, err := a.auth.LoginWithContext(ctxWithMeta, userauthapp.LoginContextInput{
		Email:              params.Email,
		Password:           params.Password,
		RememberMe:         params.RememberMe,
		ClientIP:           params.ClientIP,
		UserAgent:          params.UserAgent,
		Locale:             params.Locale,
		TrustedDeviceToken: params.TrustedDeviceToken,
	})
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctxWithMeta, a.auth, a.sessions, res, "web", "账号密码登录")
}

func (a userLoginTransportAdapter) VerifyLoginEmail(ctx context.Context, challengeToken, code, userAgent string) (*userauthtransport.AuthLoginResult, error) {
	res, err := a.auth.VerifyLoginEmailChallenge(ctx, challengeToken, code, userAgent)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, res, "web", "新环境邮箱验证登录")
}

func (a userLoginTransportAdapter) ResendLoginEmail(ctx context.Context, challengeToken, locale string) error {
	return mapUserAuthTransportError(a.auth.ResendLoginEmailChallenge(ctx, challengeToken, locale))
}

func (a userLoginTransportAdapter) IssueTrustedDeviceToken(user *userdomain.User, userAgent string) string {
	return a.auth.IssueTrustedDeviceToken(user, userAgent)
}

// userLoginHistoryAdapter 将审计日志服务适配为环境变更检测所需的最小查询端口。
type userLoginHistoryAdapter struct {
	logs *auditlogapp.UserLoginService
}

func (a userLoginHistoryAdapter) ListRecentUserLogins(userID uint, limit int) ([]userauthapp.LoginHistoryEntry, error) {
	if a.logs == nil || userID == 0 {
		return nil, nil
	}
	rows, _, err := a.logs.ListByUser(userID, 1, limit)
	if err != nil {
		return nil, err
	}
	out := make([]userauthapp.LoginHistoryEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, userauthapp.LoginHistoryEntry{
			Status:    row.Status,
			ClientIP:  row.ClientIP,
			UserAgent: row.UserAgent,
			CreatedAt: row.CreatedAt,
		})
	}
	return out, nil
}

// userLoginRecorderAdapter 将登录日志服务适配为 transport 记录端口。
type userLoginRecorderAdapter struct {
	logs *auditlogapp.UserLoginService
}

func (a userLoginRecorderAdapter) Record(email string, userID uint, status, failReason, source, clientIP, userAgent, requestID string) {
	if a.logs == nil {
		return
	}
	_ = a.logs.Record(auditlogapp.UserLoginRecord{
		UserID:      userID,
		Email:       email,
		Status:      status,
		FailReason:  failReason,
		ClientIP:    clientIP,
		UserAgent:   userAgent,
		LoginSource: source,
		RequestID:   strings.TrimSpace(requestID),
	})
}

// user2FATOTPTransportAdapter 将用户 TOTP 服务适配为 2FA transport 端口。
type user2FATOTPTransportAdapter struct {
	totp     *usertotpapp.Service
	sessions *usersessionapp.Service
}

func (a user2FATOTPTransportAdapter) GetStatus(userID uint) (*userauthtransport.UserTOTPStatus, error) {
	st, err := a.totp.GetStatus(userID)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	if st == nil {
		return nil, nil
	}
	return &userauthtransport.UserTOTPStatus{
		Enabled:                st.Enabled,
		EnabledAt:              st.EnabledAt,
		RecoveryCodesRemaining: st.RecoveryCodesRemaining,
		RecoveryCodesTotal:     st.RecoveryCodesTotal,
	}, nil
}

func (a user2FATOTPTransportAdapter) Setup(userID uint) (*userauthtransport.UserTOTPSetupResult, error) {
	res, err := a.totp.Setup(userID)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	if res == nil {
		return nil, nil
	}
	return &userauthtransport.UserTOTPSetupResult{
		Secret:     res.Secret,
		OtpauthURL: res.OtpauthURL,
		ExpiresAt:  res.ExpiresAt,
	}, nil
}

func (a user2FATOTPTransportAdapter) Enable(userID uint, code string) (*userauthtransport.UserTOTPEnableResult, error) {
	res, err := a.totp.Enable(userID, code)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	if res == nil {
		return nil, nil
	}
	if a.sessions != nil {
		_, _ = a.sessions.KickOtherDevices(context.Background(), userID, "", "2fa_enabled")
	}
	return &userauthtransport.UserTOTPEnableResult{
		EnabledAt:     res.EnabledAt,
		RecoveryCodes: res.RecoveryCodes,
		Token:         res.Token,
		ExpiresAt:     res.ExpiresAt,
	}, nil
}

func (a user2FATOTPTransportAdapter) Disable(userID uint, code string, isRecoveryCode bool) error {
	if err := a.totp.Disable(userID, code, isRecoveryCode); err != nil {
		return mapUserAuthTransportError(err)
	}
	if a.sessions != nil {
		_, _ = a.sessions.KickOtherDevices(context.Background(), userID, "", "2fa_disabled")
	}
	return nil
}

func (a user2FATOTPTransportAdapter) RegenerateRecoveryCodes(userID uint, code string) ([]string, error) {
	codes, err := a.totp.RegenerateRecoveryCodes(userID, code)
	return codes, mapUserAuthTransportError(err)
}

func (a user2FATOTPTransportAdapter) VerifyChallengeCode(userID uint, code string) error {
	return mapUserAuthTransportError(a.totp.VerifyChallengeCode(userID, code))
}

func (a user2FATOTPTransportAdapter) VerifyChallengeRecoveryCode(userID uint, code string) error {
	return mapUserAuthTransportError(a.totp.VerifyChallengeRecoveryCode(userID, code))
}

// user2FAAuthTransportAdapter 将用户认证/仓储适配为 2FA 登录完成端口。
type user2FAAuthTransportAdapter struct {
	auth     *userauthapp.Service
	users    usercontract.Store
	sessions *usersessionapp.Service
}

func (a user2FAAuthTransportAdapter) ParseUserChallengeToken(tokenString string) (*userauthtransport.UserChallengeClaims, error) {
	claims, err := a.auth.ParseUserChallengeToken(tokenString)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	if claims == nil {
		return nil, nil
	}
	return &userauthtransport.UserChallengeClaims{
		UserID:      claims.UserID,
		JTI:         claims.JTI,
		RememberMe:  claims.RememberMe,
		LoginSource: claims.LoginSource,
	}, nil
}

func (a user2FAAuthTransportAdapter) CompleteLoginAfter2FA(ctx context.Context, userID uint, rememberMe bool) (*userauthtransport.AuthLoginResult, error) {
	res, err := a.auth.CompleteLoginAfter2FA(userID, rememberMe)
	if err != nil {
		return nil, mapUserAuthTransportError(err)
	}
	return toUserAuthTransportLoginResult(ctx, a.auth, a.sessions, res, "2fa", "两步验证登录")
}

func (a user2FAAuthTransportAdapter) GetUserEmail(userID uint) (string, error) {
	user, err := a.users.GetByID(userID)
	if err != nil {
		return "", mapUserAuthTransportError(err)
	}
	if user == nil {
		return "", nil
	}
	return user.Email, nil
}

func (a user2FAAuthTransportAdapter) IssueTrustedDeviceToken(user *userdomain.User, userAgent string) string {
	return a.auth.IssueTrustedDeviceToken(user, userAgent)
}

// user2FAChallengeStoreAdapter 将 Redis 挑战状态适配为 transport 端口。
type user2FAChallengeStoreAdapter struct{}

func (user2FAChallengeStoreAdapter) IsRevoked(ctx context.Context, jti string) bool {
	rdb := cache.Client()
	if rdb == nil {
		return false
	}
	v, _ := rdb.Exists(ctx, challenge.RevocationKey(jti)).Result()
	return v == 1
}

func (user2FAChallengeStoreAdapter) BumpFails(ctx context.Context, jti string) int64 {
	rdb := cache.Client()
	if rdb == nil {
		return 0
	}
	cnt, err := rdb.Incr(ctx, challenge.FailureKey(jti)).Result()
	if err == nil && cnt == 1 {
		_ = rdb.Expire(ctx, challenge.FailureKey(jti), challenge.TTL).Err()
	}
	return cnt
}

func (user2FAChallengeStoreAdapter) Revoke(ctx context.Context, jti string) {
	rdb := cache.Client()
	if rdb == nil {
		return
	}
	_ = rdb.Set(ctx, challenge.RevocationKey(jti), "1", challenge.TTL).Err()
}

func mapUserAuthTransportError(err error) error {
	if err == nil {
		return nil
	}
	var lockedErr userauthapp.AccountLockedError
	if errors.As(err, &lockedErr) {
		return userauthtransport.AccountLockedError{RetryAfterSeconds: lockedErr.RetryAfterSeconds}
	}
	if errors.Is(err, passwordpolicy.ErrWeak) {
		type keyed interface {
			Key() string
			Args() []interface{}
		}
		var k keyed
		if errors.As(err, &k) {
			return userauthtransport.NewWeakPasswordError(k.Key(), k.Args()...)
		}
		if perr, ok := err.(keyed); ok {
			return userauthtransport.NewWeakPasswordError(perr.Key(), perr.Args()...)
		}
		return fmt.Errorf("%w: %v", userauthtransport.ErrWeakPassword, err)
	}
	for _, mapping := range []struct {
		source error
		target error
	}{
		{userauthapp.ErrProfileEmpty, userauthtransport.ErrProfileEmpty},
		{userauthapp.ErrNicknameInvalid, userauthtransport.ErrNicknameInvalid},
		{userauthapp.ErrUsernameInvalid, userauthtransport.ErrUsernameInvalid},
		{userauthapp.ErrUsernameExists, userauthtransport.ErrUsernameExists},
		{userauthapp.ErrDeviceBlocked, userauthtransport.ErrDeviceBlocked},
		{usersessiondomain.ErrDeviceBlocked, userauthtransport.ErrDeviceBlocked},
		{userauthapp.ErrNotFound, userauthtransport.ErrUserNotFound},
		{totpapplication.ErrSubjectNotFound, userauthtransport.ErrUserNotFound},
		{userauthapp.ErrInvalidEmail, userauthtransport.ErrInvalidEmail},
		{userauthapp.ErrEmailChangeInvalid, userauthtransport.ErrEmailChangeInvalid},
		{userauthapp.ErrEmailChangeExists, userauthtransport.ErrEmailChangeExists},
		{userauthapp.ErrVerifyCodeInvalid, userauthtransport.ErrVerifyCodeInvalid},
		{userauthapp.ErrVerifyCodeExpired, userauthtransport.ErrVerifyCodeExpired},
		{userauthapp.ErrVerifyCodeTooFrequent, userauthtransport.ErrVerifyCodeTooFrequent},
		{userauthapp.ErrVerifyCodeAttemptsExceeded, userauthtransport.ErrVerifyCodeAttemptsExceeded},
		{notificationcontract.ErrEmailServiceDisabled, userauthtransport.ErrEmailServiceDisabled},
		{userauthapp.ErrEmailServiceNotConfigured, userauthtransport.ErrEmailServiceNotConfigured},
		{notificationcontract.ErrEmailNotConfigured, userauthtransport.ErrEmailServiceNotConfigured},
		{notificationcontract.ErrEmailRecipientRejected, userauthtransport.ErrEmailRecipientRejected},
		{userauthapp.ErrInvalidPassword, userauthtransport.ErrInvalidPassword},
		{userauthapp.ErrInvalidVerifyPurpose, userauthtransport.ErrInvalidVerifyPurpose},
		{userauthapp.ErrEmailExists, userauthtransport.ErrEmailExists},
		{settingsapp.ErrEmailDomainNotAllowed, userauthtransport.ErrEmailDomainNotAllowed},
		{telegramauthapp.ErrTelegramAuthDisabled, userauthtransport.ErrTelegramAuthDisabled},
		{telegramauthapp.ErrTelegramAuthConfigInvalid, userauthtransport.ErrTelegramAuthConfigInvalid},
		{telegramauthapp.ErrTelegramOIDCStateInvalid, userauthtransport.ErrTelegramOIDCStateInvalid},
		{telegramauthapp.ErrTelegramOIDCTokenExchange, userauthtransport.ErrTelegramOIDCTokenExchange},
		{telegramauthapp.ErrTelegramOIDCIDTokenInvalid, userauthtransport.ErrTelegramOIDCIDTokenInvalid},
		{telegramauthapp.ErrTelegramAuthPayloadInvalid, userauthtransport.ErrTelegramAuthPayloadInvalid},
		{telegramauthapp.ErrTelegramAuthSignatureInvalid, userauthtransport.ErrTelegramAuthSignatureInvalid},
		{telegramauthapp.ErrTelegramAuthExpired, userauthtransport.ErrTelegramAuthExpired},
		{telegramauthapp.ErrTelegramAuthReplay, userauthtransport.ErrTelegramAuthReplay},
		{googleauthapp.ErrGoogleAuthDisabled, userauthtransport.ErrGoogleAuthDisabled},
		{googleauthapp.ErrGoogleAuthConfigInvalid, userauthtransport.ErrGoogleAuthConfigInvalid},
		{googleauthapp.ErrGoogleCredentialInvalid, userauthtransport.ErrGoogleCredentialInvalid},
		{googleauthapp.ErrGoogleCredentialExpired, userauthtransport.ErrGoogleCredentialExpired},
		{googleauthapp.ErrGoogleEmailUnverified, userauthtransport.ErrGoogleEmailUnverified},
		{googleauthapp.ErrGoogleJWKSUnavailable, userauthtransport.ErrGoogleJWKSUnavailable},
		{userauthapp.ErrUserOAuthIdentityExists, userauthtransport.ErrUserOAuthIdentityExists},
		{userauthapp.ErrUserOAuthAlreadyBound, userauthtransport.ErrUserOAuthAlreadyBound},
		{userauthapp.ErrUserOAuthNotBound, userauthtransport.ErrUserOAuthNotBound},
		{userauthapp.ErrTelegramUnbindRequiresEmail, userauthtransport.ErrTelegramUnbindRequiresEmail},
		{userauthapp.ErrGoogleAutoLinkForbidden, userauthtransport.ErrGoogleAutoLinkForbidden},
		{userauthapp.ErrGoogleUnbindLocked, userauthtransport.ErrGoogleUnbindLocked},
		{userauthapp.ErrGoogleRedirectUnavailable, userauthtransport.ErrGoogleRedirectUnavailable},
		{userauthapp.ErrGoogleRedirectSessionExpired, userauthtransport.ErrGoogleRedirectSessionExpired},
		{userauthapp.ErrGoogleRedirectTenantMismatch, userauthtransport.ErrGoogleRedirectTenantMismatch},
		{userauthapp.ErrGoogleRedirectUserMismatch, userauthtransport.ErrGoogleRedirectUserMismatch},
		{userauthapp.ErrGoogleRedirectFlowInvalid, userauthtransport.ErrGoogleRedirectFlowInvalid},
		{userauthapp.ErrUserDisabled, userauthtransport.ErrUserDisabled},
		{userauthapp.ErrRegistrationDisabled, userauthtransport.ErrRegistrationDisabled},
		{userauthapp.ErrInviteCodeRequired, userauthtransport.ErrInviteCodeRequired},
		{userauthapp.ErrInviteCodeInvalid, userauthtransport.ErrInviteCodeInvalid},
		{userauthapp.ErrInviteTicketInvalid, userauthtransport.ErrInviteTicketInvalid},
		{userauthapp.ErrLoginEmailChallengeInvalid, userauthtransport.ErrLoginEmailChallengeInvalid},
		{userauthapp.ErrAccountLocked, userauthtransport.ErrAccountLocked},
		{userauthapp.ErrAgreementRequired, userauthtransport.ErrAgreementRequired},
		{userauthapp.ErrInvalidCredentials, userauthtransport.ErrInvalidCredentials},
		{userauthapp.ErrEmailNotVerified, userauthtransport.ErrEmailNotVerified},
		{usertotpapp.ErrNotFound, userauthtransport.ErrUserNotFound},
		{totpapplication.ErrAlreadyEnabled, userauthtransport.ErrTOTPAlreadyEnabled},
		{totpapplication.ErrNotEnabled, userauthtransport.ErrTOTPNotEnabled},
		{totpapplication.ErrPendingExpired, userauthtransport.ErrTOTPPendingExpired},
		{totpapplication.ErrCodeInvalid, userauthtransport.ErrTOTPCodeInvalid},
		{totpapplication.ErrRecoveryCodeInvalid, userauthtransport.ErrTOTPRecoveryInvalid},
		{totpapplication.ErrTooManyAttempts, userauthtransport.ErrTOTPTooManyAttempts},
	} {
		if errors.Is(err, mapping.source) {
			return fmt.Errorf("%w: %v", mapping.target, err)
		}
	}
	return err
}

package userauthwiring

import (
	"github.com/dujiao-next/internal/app/container"
	captchahttp "github.com/dujiao-next/internal/modules/captcha/transport/http"
	userauthtransport "github.com/dujiao-next/internal/modules/identity/userauth/transport/http"
)

// Handlers contains the complete user authentication HTTP entrypoint set.
type Handlers struct {
	Profile      *userauthtransport.UserProfileHandler
	Email        *userauthtransport.UserEmailHandler
	Password     *userauthtransport.UserPasswordHandler
	Verify       *userauthtransport.UserVerifyHandler
	Login        *userauthtransport.UserLoginHandler
	TwoFA        *userauthtransport.User2FAHandler
	TelegramOIDC *userauthtransport.UserTelegramOIDCHandler
	Telegram     *userauthtransport.UserTelegramHandler
	Google       *userauthtransport.UserGoogleHandler
	Invite       *userauthtransport.UserInviteHandler
}

// New assembles user authentication transports at the application boundary.
func New(c *container.Container) Handlers {
	if c.UserAuthService != nil && c.UserLoginLogService != nil {
		c.UserAuthService.SetLoginHistoryReader(userLoginHistoryAdapter{logs: c.UserLoginLogService})
	}
	verify := userVerifyTransportAdapter{auth: c.UserAuthService, settings: c.SettingService}
	login := userLoginTransportAdapter{auth: c.UserAuthService, settings: c.SettingService, sessions: c.UserSessionService}
	recorder := userLoginRecorderAdapter{logs: c.UserLoginLogService}
	captcha := captchahttp.NewVerifier(c.CaptchaService)

	return Handlers{
		Profile: userauthtransport.NewUserProfileHandler(
			userProfileTransportAdapter{service: c.UserAuthService},
		),
		Email: userauthtransport.NewUserEmailHandler(
			userEmailTransportAdapter{service: c.UserAuthService},
		),
		Password: userauthtransport.NewUserPasswordHandler(userPasswordTransportAdapter{
			auth: c.UserAuthService, settings: c.SettingService, sessions: c.UserSessionService,
		}),
		Verify: userauthtransport.NewUserVerifyHandler(
			verify,
			captcha,
			verify,
		),
		Login: userauthtransport.NewUserLoginHandler(
			login,
			login,
			captcha,
			recorder,
		),
		TwoFA: userauthtransport.NewUser2FAHandler(
			user2FATOTPTransportAdapter{totp: c.UserTOTPService, sessions: c.UserSessionService},
			user2FAAuthTransportAdapter{auth: c.UserAuthService, users: c.UserStore, sessions: c.UserSessionService},
			user2FAChallengeStoreAdapter{},
			recorder,
		),
		TelegramOIDC: userauthtransport.NewUserTelegramOIDCHandler(
			userTelegramOIDCTransportAdapter{auth: c.UserAuthService, sessions: c.UserSessionService},
			recorder,
		),
		Telegram: userauthtransport.NewUserTelegramHandler(
			userTelegramTransportAdapter{auth: c.UserAuthService, sessions: c.UserSessionService},
			recorder,
		),
		Google: userauthtransport.NewUserGoogleHandler(
			userGoogleTransportAdapter{auth: c.UserAuthService, sessions: c.UserSessionService},
			recorder,
		),
		Invite: userauthtransport.NewUserInviteHandler(
			userInviteTransportAdapter{auth: c.UserAuthService, sessions: c.UserSessionService},
			recorder,
		),
	}
}

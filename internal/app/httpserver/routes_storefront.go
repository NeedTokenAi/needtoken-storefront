package httpserver

import (
	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/app/httpserver/middleware"
	accountlinkbootstrap "github.com/dujiao-next/internal/bootstrap/accountlink"
	affiliatebootstrap "github.com/dujiao-next/internal/bootstrap/affiliate"
	aftersalesbootstrap "github.com/dujiao-next/internal/bootstrap/aftersales"
	apipublicbootstrap "github.com/dujiao-next/internal/bootstrap/apipublic"
	assetclaimbootstrap "github.com/dujiao-next/internal/bootstrap/assetclaim"
	diagnosticsbootstrap "github.com/dujiao-next/internal/bootstrap/diagnostics"
	orderbootstrap "github.com/dujiao-next/internal/bootstrap/order"
	radarsubscriptionbootstrap "github.com/dujiao-next/internal/bootstrap/radarsubscription"
	usersessionbootstrap "github.com/dujiao-next/internal/bootstrap/usersession"
	"github.com/dujiao-next/internal/config"
	affiliatetransport "github.com/dujiao-next/internal/modules/affiliate/transport/http"
	apicredentialtransport "github.com/dujiao-next/internal/modules/apicredential/transport/http"
	apipublictransport "github.com/dujiao-next/internal/modules/apipublic/transport/http"
	auditlogtransport "github.com/dujiao-next/internal/modules/auditlog/transport/http"
	captchatransport "github.com/dujiao-next/internal/modules/captcha/transport/http"
	carttransport "github.com/dujiao-next/internal/modules/cart/transport/http"
	categoryhttp "github.com/dujiao-next/internal/modules/catalog/category/transport/http"
	producthttp "github.com/dujiao-next/internal/modules/catalog/product/transport/http"
	contenttransport "github.com/dujiao-next/internal/modules/content/transport/http"
	diagnosticstransport "github.com/dujiao-next/internal/modules/diagnostics/transport/http"
	giftcardtransport "github.com/dujiao-next/internal/modules/giftcard/transport/http"
	userauthtransport "github.com/dujiao-next/internal/modules/identity/userauth/transport/http"
	memberleveltransport "github.com/dujiao-next/internal/modules/memberlevel/transport/http"
	ordertransport "github.com/dujiao-next/internal/modules/order/transport/http"
	accountlinktransport "github.com/dujiao-next/internal/modules/order/transport/http/accountlink"
	aftersalestransport "github.com/dujiao-next/internal/modules/order/transport/http/aftersales"
	assetclaimtransport "github.com/dujiao-next/internal/modules/order/transport/http/assetclaim"
	authorizationtransport "github.com/dujiao-next/internal/modules/order/transport/http/subscriptionauthorization"
	paymenttransport "github.com/dujiao-next/internal/modules/payment/transport/http"
	paymentcallbacktransport "github.com/dujiao-next/internal/modules/payment/transport/http/callback"
	radarsubscriptiontransport "github.com/dujiao-next/internal/modules/radarsubscription/transport/http"
	redemptiontransport "github.com/dujiao-next/internal/modules/redemption/transport/http"
	resellertransport "github.com/dujiao-next/internal/modules/reseller/transport/http/user"
	publicconfigtransport "github.com/dujiao-next/internal/modules/settings/transport/http/public"
	usersessiontransport "github.com/dujiao-next/internal/modules/usersession/transport/http"
	wallettransport "github.com/dujiao-next/internal/modules/wallet/transport/http"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func registerStorefrontRoutes(
	apiV1 *gin.RouterGroup,
	cfg *config.Config,
	c *container.Container,
	publicContentHandler *contenttransport.PublicHandler,
	publicCatalogHandler *producthttp.PublicHandler,
	publicCategoryHandler *categoryhttp.PublicHandler,
	userResellerHandler *resellertransport.UserHandler,
	userResellerProductSettingHandler *resellertransport.UserProductSettingHandler,
	userResellerFinanceHandler *resellertransport.UserFinanceHandler,
	userResellerOrderHandler *resellertransport.UserOrderHandler,
	userApiCredentialHandler *apicredentialtransport.UserHandler,
	userAuditLogHandler *auditlogtransport.UserHandler,
	userGiftCardHandler *giftcardtransport.UserHandler,
	publicMemberLevelHandler *memberleveltransport.PublicHandler,
	userMemberLevelHandler *memberleveltransport.UserHandler,
	userProfileHandler *userauthtransport.UserProfileHandler,
	userEmailHandler *userauthtransport.UserEmailHandler,
	userPasswordHandler *userauthtransport.UserPasswordHandler,
	userVerifyHandler *userauthtransport.UserVerifyHandler,
	userTelegramOIDCHandler *userauthtransport.UserTelegramOIDCHandler,
	userTelegramHandler *userauthtransport.UserTelegramHandler,
	userGoogleHandler *userauthtransport.UserGoogleHandler,
	userLoginHandler *userauthtransport.UserLoginHandler,
	user2FAHandler *userauthtransport.User2FAHandler,
	userInviteHandler *userauthtransport.UserInviteHandler,
	publicConfigHandler *publicconfigtransport.Handler,
	userCartHandler *carttransport.UserHandler,
	userOrderHandler *ordertransport.UserHandler,
	guestOrderHandler *ordertransport.GuestHandler,
	orderPreviewHandler *ordertransport.PreviewHandler,
	orderCreateHandler *ordertransport.CreateHandler,
	paymentLatestHandler *paymenttransport.LatestHandler,
	paymentWriteHandler *paymenttransport.WriteHandler,
	userWalletHandler *wallettransport.UserHandler,
	redisClient *redis.Client,
	loginRule middleware.RateLimitRule,
	guestReadRule middleware.RateLimitRule,
	guestWriteRule middleware.RateLimitRule,
	giftCardRedeemRule middleware.RateLimitRule,
) {
	storefront := apiV1.Group("")
	storefront.Use(middleware.ResellerTenantMiddleware(c.ResellerDomainResolver))
	affiliateHandler := affiliatebootstrap.NewStorefrontHandler(c)
	authorizationHandler := orderbootstrap.NewSubscriptionAuthorizationHandler(c)
	assetClaimHandler := assetclaimbootstrap.NewHandler(c)
	afterSalesHandler := aftersalesbootstrap.NewHandler(c)
	consentRead := storefront.Group("", middleware.RateLimitMiddleware(redisClient, guestReadRule, middleware.KeyByIP))
	authorizationtransport.RegisterConsentRoute(consentRead, authorizationHandler)

	// 公开接口
	public := storefront.Group("/public")
	{
		publicconfigtransport.RegisterPublicRoutes(public, publicConfigHandler)
		producthttp.RegisterPublicRoutes(public, publicCatalogHandler)
		categoryhttp.RegisterPublicRoutes(public, publicCategoryHandler)
		contenttransport.RegisterPublicRoutes(public, publicContentHandler)
		captchaImageRateLimit := middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
			Prefix:        loginRule.Prefix + ":captcha_image",
			WindowSeconds: 60,
			MaxRequests:   60,
			BlockSeconds:  60,
			MessageKey:    "error.rate_limited",
		}, middleware.KeyByIP)
		captchatransport.RegisterPublicRoutes(public, captchatransport.NewPublicHandler(c.CaptchaService), captchaImageRateLimit)
		affiliatetransport.RegisterPublicRoutes(public, affiliateHandler)
		memberleveltransport.RegisterPublicRoutes(public, publicMemberLevelHandler)
		accountTools := public.Group("/tools")
		accountTools.Use(diagnosticstransport.NoStore(), middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
			Prefix: "public_account_diagnostic", WindowSeconds: 60, MaxRequests: 5, BlockSeconds: 60,
		}, middleware.KeyByIP))
		diagnosticstransport.RegisterPublicRoutes(accountTools, diagnosticsbootstrap.NewHandler())
		resetHandler := diagnosticsbootstrap.NewResetHandlerWithFeed(c.ResetFeed)
		resetTools := public.Group("/tools")
		resetTools.Use(diagnosticstransport.NoStore(), middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
			Prefix: "public_codex_resets", WindowSeconds: 60, MaxRequests: 30, BlockSeconds: 60,
		}, middleware.KeyByIP))
		diagnosticstransport.RegisterResetRoutes(resetTools, resetHandler)
		// 多渠道公开雷达支持 Cloudflare CDN 边缘缓存（不加 no-store），避免反复回源请求后端。
		channelResetTools := public.Group("/tools")
		channelResetTools.Use(middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
			Prefix: "public_radar_resets", WindowSeconds: 60, MaxRequests: 60, BlockSeconds: 30,
		}, middleware.KeyByIP))
		diagnosticstransport.RegisterChannelResetRoutes(channelResetTools, resetHandler)
		// 公开服务状态接口为纯内存缓存只读查询，使用独立且兼容 NAT/多标签页的限流额度，不与雷达/账号检测互抢配额。
		statusTools := public.Group("/tools")
		statusTools.Use(diagnosticstransport.NoStore(), middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
			Prefix: "public_service_status", WindowSeconds: 60, MaxRequests: 120, BlockSeconds: 30,
		}, middleware.KeyByIP))
		diagnosticstransport.RegisterServiceStatusRoutes(statusTools, diagnosticsbootstrap.NewServiceStatusHandler())
		apiPublic := public.Group("")
		apiPublic.Use(middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
			Prefix: "public_api_gateway_meta", WindowSeconds: 60, MaxRequests: 120, BlockSeconds: 30,
		}, middleware.KeyByIP))
		apipublictransport.RegisterPublicRoutes(apiPublic, apipublicbootstrap.NewHandler(c))
		if c.RedemptionService != nil {
			redemptionHandler := redemptiontransport.NewPublicHandler(
				c.RedemptionService,
				captchatransport.NewVerifier(c.CaptchaService),
			)
			redemptionOptionalAuth := middleware.OptionalUserJWTAuthMiddleware(
				cfg.UserJWT.SecretKey,
				c.UserStore,
				c.UserSessionService,
			)
			redemptionPreviewRL := middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
				Prefix:        loginRule.Prefix + ":redemption_preview",
				WindowSeconds: 60,
				MaxRequests:   10,
				BlockSeconds:  60,
				MessageKey:    "error.rate_limited",
			}, middleware.KeyByIP)
			redemptionRedeemRL := middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
				Prefix:        loginRule.Prefix + ":redemption_redeem",
				WindowSeconds: 60,
				MaxRequests:   5,
				BlockSeconds:  60,
				MessageKey:    "error.rate_limited",
			}, middleware.KeyByIP)
			redemptionLookupRL := middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
				Prefix:        loginRule.Prefix + ":redemption_lookup",
				WindowSeconds: 60,
				MaxRequests:   5,
				BlockSeconds:  60,
				MessageKey:    "error.rate_limited",
			}, middleware.KeyByIP)
			redemptiontransport.RegisterPublicRoutes(
				public,
				redemptionHandler,
				redemptionOptionalAuth,
				redemptionPreviewRL,
				redemptionRedeemRL,
				redemptionLookupRL,
			)
		}
	}

	// 游客接口
	guest := storefront.Group("/guest")
	guestRead := guest.Group("")
	guestRead.Use(middleware.RateLimitMiddleware(redisClient, guestReadRule, middleware.KeyByIP))
	{
		ordertransport.RegisterGuestPreviewRoute(guestRead, orderPreviewHandler)
		ordertransport.RegisterGuestReadRoutes(guestRead, guestOrderHandler)
		authorizationtransport.RegisterGuestReadRoutes(guestRead, authorizationHandler)
		assetclaimtransport.RegisterGuestReadRoutes(guestRead, assetClaimHandler)
		aftersalestransport.RegisterGuestReadRoutes(guestRead, afterSalesHandler)
		paymenttransport.RegisterGuestLatestRoute(guestRead, paymentLatestHandler)
	}
	guestWrite := guest.Group("")
	guestWrite.Use(middleware.RateLimitMiddleware(redisClient, guestWriteRule, middleware.KeyByIP))
	{
		ordertransport.RegisterGuestCreateRoute(guestWrite, orderCreateHandler)
		ordertransport.RegisterGuestManualFormRoute(guestWrite, guestOrderHandler)
		authorizationtransport.RegisterGuestWriteRoutes(guestWrite, authorizationHandler)
		assetclaimtransport.RegisterGuestWriteRoutes(guestWrite, assetClaimHandler)
		aftersalestransport.RegisterGuestWriteRoutes(guestWrite, afterSalesHandler)
		ordertransport.RegisterGuestCreateAndPayRoute(guestWrite, orderCreateHandler)
		paymenttransport.RegisterGuestWriteRoutes(guestWrite, paymentWriteHandler)
	}

	// 注册 / 忘记密码 / 发送验证码：按 IP 计数，共享出口 IP（NAT）下一次完整流程就要 2~4 次请求，
	// 不能照搬登录的 5 次/封 15 分钟，否则同网用户会被成批误封。
	authRule := middleware.RateLimitRule{
		Prefix:        loginRule.Prefix + ":auth",
		WindowSeconds: 300,
		MaxRequests:   20,
		BlockSeconds:  300,
		MessageKey:    "error.rate_limited",
	}
	authRateLimit := middleware.RateLimitMiddleware(redisClient, authRule, middleware.KeyByIP)

	// 用户认证接口：外层叠加纯 IP 总频控（防单 IP 换邮箱密码喷洒/批量枚举）
	authIPRule := middleware.RateLimitRule{
		Prefix:        loginRule.Prefix + ":auth_ip",
		WindowSeconds: 300,
		MaxRequests:   40,
		BlockSeconds:  300,
		MessageKey:    "error.rate_limited",
	}
	auth := storefront.Group("/auth")
	auth.Use(middleware.RateLimitMiddleware(redisClient, authIPRule, middleware.KeyByIP))
	auth.Use(usersessiontransport.CaptureAuthRequestMetaMiddleware())
	{
		userauthtransport.RegisterUserVerifyAuthRoutes(auth, userVerifyHandler, authRateLimit)
		userauthtransport.RegisterUserRegisterAuthRoutes(auth, userLoginHandler, authRateLimit)
		userauthtransport.RegisterUserLoginAuthRoutes(auth, userLoginHandler, middleware.RateLimitMiddleware(redisClient, loginRule, middleware.KeyByIPAndJSONField("email")))
		userauthtransport.RegisterUser2FAAuthRoutes(auth, user2FAHandler, middleware.RateLimitMiddleware(redisClient, loginRule, middleware.KeyByIP))
		userauthtransport.RegisterUserTelegramAuthRoutes(auth, userTelegramHandler, middleware.RateLimitMiddleware(redisClient, loginRule, middleware.KeyByIP))
		userauthtransport.RegisterUserTelegramOIDCAuthRoutes(auth, userTelegramOIDCHandler, middleware.RateLimitMiddleware(redisClient, loginRule, middleware.KeyByIP))
		userauthtransport.RegisterUserGoogleAuthRoutes(auth, userGoogleHandler, middleware.RateLimitMiddleware(redisClient, loginRule, middleware.KeyByIP))
		userauthtransport.RegisterUserInviteAuthRoutes(auth, userInviteHandler, middleware.RateLimitMiddleware(redisClient, loginRule, middleware.KeyByIP))
		userauthtransport.RegisterUserPasswordAuthRoutes(auth, userPasswordHandler, authRateLimit)
	}

	// 用户接口（需鉴权）
	user := storefront.Group("")
	user.Use(middleware.UserJWTAuthMiddleware(cfg.UserJWT.SecretKey, c.UserStore, c.UserSessionService))
	user.Use(usersessiontransport.CaptureAuthRequestMetaMiddleware())
	{
		userauthtransport.RegisterUserProfileRoutes(user, userProfileHandler)
		usersessiontransport.RegisterUserRoutes(user, usersessionbootstrap.NewHandler(c))
		auditlogtransport.RegisterUserRoutes(user, userAuditLogHandler)
		userauthtransport.RegisterUserPasswordRoutes(user, userPasswordHandler)
		userauthtransport.RegisterUserTelegramRoutes(user, userTelegramHandler)
		userauthtransport.RegisterUserTelegramOIDCRoutes(user, userTelegramOIDCHandler)
		userauthtransport.RegisterUserGoogleRoutes(
			user,
			userGoogleHandler,
			middleware.RateLimitMiddleware(redisClient, loginRule, middleware.KeyByUserIDAndIP),
		)
		userauthtransport.RegisterUserEmailRoutes(user, userEmailHandler)
		userauthtransport.RegisterUser2FARoutes(user, user2FAHandler)
		carttransport.RegisterUserRoutes(user, userCartHandler)
		ordertransport.RegisterUserCreateRoute(user, orderCreateHandler)
		ordertransport.RegisterUserCreateAndPayRoute(user, orderCreateHandler)
		ordertransport.RegisterUserPreviewRoute(user, orderPreviewHandler)
		ordertransport.RegisterUserPaymentChannelsRoute(user, userOrderHandler)
		ordertransport.RegisterUserReadRoutes(user, userOrderHandler)
		authorizationUser := user.Group("", middleware.RateLimitMiddleware(redisClient, guestWriteRule, middleware.KeyByUserIDAndIP))
		authorizationtransport.RegisterMemberRoutes(authorizationUser, authorizationHandler)
		accountLinkHandler := accountlinkbootstrap.NewHandler(c)
		accountlinktransport.RegisterMemberReadRoutes(user, accountLinkHandler)
		accountlinktransport.RegisterMemberWriteRoutes(authorizationUser, accountLinkHandler)
		assetclaimtransport.RegisterMemberReadRoutes(user, assetClaimHandler)
		assetclaimtransport.RegisterMemberWriteRoutes(authorizationUser, assetClaimHandler)
		aftersalestransport.RegisterMemberReadRoutes(user, afterSalesHandler)
		aftersalestransport.RegisterMemberWriteRoutes(authorizationUser, afterSalesHandler)
		ordertransport.RegisterUserCancelRoute(user, userOrderHandler)
		ordertransport.RegisterUserManualFormRoute(authorizationUser, userOrderHandler)
		paymenttransport.RegisterUserWriteRoutes(user, paymentWriteHandler)
		paymenttransport.RegisterUserLatestRoute(user, paymentLatestHandler)
		wallettransport.RegisterUserRoutes(user, userWalletHandler)
		memberleveltransport.RegisterUserRoutes(user, userMemberLevelHandler)
		giftCardRedeem := user.Group("", middleware.RateLimitMiddleware(redisClient, giftCardRedeemRule, middleware.KeyByUserIDAndIP))
		giftcardtransport.RegisterUserRoutes(giftCardRedeem, userGiftCardHandler)
		affiliatetransport.RegisterUserRoutes(user, affiliateHandler)
		if c.RadarSubscriptionService != nil {
			radarSubHandler := radarsubscriptionbootstrap.NewHandler(c)
			radarSubRoutes := user.Group("", middleware.RateLimitMiddleware(redisClient, middleware.RateLimitRule{
				Prefix:        "user_radar_subscription",
				WindowSeconds: 60,
				MaxRequests:   30,
				BlockSeconds:  60,
				MessageKey:    "error.rate_limited",
			}, middleware.KeyByUserIDAndIP))
			radarsubscriptiontransport.RegisterUserRoutes(radarSubRoutes, radarSubHandler)
		}

		resellerConsole := user.Group("/reseller")
		resellerConsole.Use(middleware.RequireMainTenantForResellerConsole())
		{
			resellertransport.RegisterUserConsoleRoutes(resellerConsole, userResellerHandler)
			resellertransport.RegisterUserProductSettingRoutes(resellerConsole, userResellerProductSettingHandler)
			resellertransport.RegisterUserFinanceRoutes(resellerConsole, userResellerFinanceHandler)
			resellertransport.RegisterUserOrderRoutes(resellerConsole, userResellerOrderHandler)
		}

		// API 对接权限（用户中心）
		apicredentialtransport.RegisterUserRoutes(user, userApiCredentialHandler)
	}
}

func registerPaymentCallbackRoutes(apiV1 *gin.RouterGroup, callbackHandler *paymentcallbacktransport.Handler, webhookHandler *paymenttransport.WebhookHandler, epayRedirectHandler *paymenttransport.EpayRedirectHandler, redisClient *redis.Client, callbackRule middleware.RateLimitRule) {
	callbacks := apiV1.Group("", middleware.RateLimitMiddleware(redisClient, callbackRule, middleware.KeyByIP))
	paymentcallbacktransport.RegisterRoutes(callbacks, callbackHandler)
	paymenttransport.RegisterWebhookRoutes(callbacks, webhookHandler)
	paymenttransport.RegisterEpayRedirectRoute(callbacks, epayRedirectHandler)
}

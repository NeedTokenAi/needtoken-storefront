package httpserver

import (
	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/app/httpserver/middleware"
	"github.com/dujiao-next/internal/bootstrap/opsbridge"
	affiliatetransport "github.com/dujiao-next/internal/modules/affiliate/transport/http"
	channeltransport "github.com/dujiao-next/internal/modules/channelapi/transport/http"
	giftcardtransport "github.com/dujiao-next/internal/modules/giftcard/transport/http"
	memberleveltransport "github.com/dujiao-next/internal/modules/memberlevel/transport/http"
	telegramtransport "github.com/dujiao-next/internal/modules/telegram/channelbot/transport/http"
	wallettransport "github.com/dujiao-next/internal/modules/wallet/transport/http"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

func registerChannelRoutes(
	apiV1 *gin.RouterGroup,
	c *container.Container,
	channelHandler *channeltransport.Handler,
	channelMemberLevelHandler *memberleveltransport.ChannelHandler,
	channelGiftCardHandler *giftcardtransport.ChannelHandler,
	channelAffiliateHandler *affiliatetransport.ChannelHandler,
	channelTelegramBotHandler *telegramtransport.ChannelBotHandler,
	channelWalletHandler *wallettransport.ChannelHandler,
	redisClient *redis.Client,
	channelAPIRule middleware.RateLimitRule,
) {
	// 渠道 API（Telegram Bot 等外部服务调用）
	channelAPI := apiV1.Group("/channel")
	channelAPI.Use(middleware.RateLimitMiddleware(redisClient, channelAPIRule, middleware.KeyByIPAndHeader("Dujiao-Next-Channel-Key")))
	channelAPI.Use(middleware.ChannelAPIAuthMiddleware(c))
	{
		opsHandler := opsbridge.NewHandler(c)
		channelAPI.GET("/needtoken-ops/overview", opsHandler.Overview)
		channelAPI.GET("/needtoken-ops/orders", opsHandler.Orders)
		channelAPI.GET("/needtoken-ops/catalog/categories", opsHandler.Categories)
		channelAPI.POST("/needtoken-ops/catalog/categories", opsHandler.CreateCategory)
		channelAPI.PUT("/needtoken-ops/catalog/categories/:id", opsHandler.UpdateCategory)
		channelAPI.PATCH("/needtoken-ops/catalog/categories/:id", opsHandler.UpdateCategory)
		channelAPI.DELETE("/needtoken-ops/catalog/categories/:id", opsHandler.DeleteCategory)
		channelAPI.GET("/needtoken-ops/catalog/products", opsHandler.Products)
		channelAPI.POST("/needtoken-ops/catalog/products", opsHandler.CreateProduct)
		channelAPI.PATCH("/needtoken-ops/catalog/products/:id", opsHandler.UpdateProduct)
		channelAPI.DELETE("/needtoken-ops/catalog/products/:id", opsHandler.DeleteProduct)
		channelAPI.POST("/needtoken-ops/catalog/products/batch-delete", opsHandler.BatchDeleteProducts)
		channelAPI.POST("/needtoken-ops/catalog/products/:id/bind-upstream", opsHandler.BindProductUpstream)
		channelAPI.POST("/needtoken-ops/catalog/products/:id/unbind-upstream", opsHandler.UnbindProductUpstream)
		channelAPI.POST("/needtoken-ops/catalog/products/:id/sync-upstream", opsHandler.SyncProductUpstream)
		channelAPI.POST("/needtoken-ops/catalog/products/:id/skus", opsHandler.CreateSKU)
		channelAPI.PATCH("/needtoken-ops/catalog/skus/:id", opsHandler.UpdateSKU)
		channelAPI.DELETE("/needtoken-ops/catalog/skus/:id", opsHandler.DeleteSKU)
		channelAPI.GET("/needtoken-ops/coupons", opsHandler.Coupons)
		channelAPI.POST("/needtoken-ops/coupons", opsHandler.CreateCoupon)
		channelAPI.PATCH("/needtoken-ops/coupons/:id/status", opsHandler.UpdateCouponStatus)
		channelAPI.GET("/needtoken-ops/gift-cards", opsHandler.GiftCards)
		channelAPI.POST("/needtoken-ops/gift-cards/generate", opsHandler.GenerateGiftCards)
		channelAPI.GET("/needtoken-ops/universal-gift-cards/claims/:claim_id", opsHandler.LookupUniversalGiftCardClaim)
		channelAPI.GET("/needtoken-ops/redemptions", opsHandler.Redemptions)
		channelAPI.GET("/needtoken-ops/redemptions/batches", opsHandler.RedemptionBatches)
		channelAPI.POST("/needtoken-ops/redemptions/generate", opsHandler.GenerateRedemptions)
		channelAPI.POST("/needtoken-ops/redemptions/:id/void", opsHandler.VoidRedemption)
		channelAPI.POST("/needtoken-ops/redemptions/batches/:batch_no/void", opsHandler.VoidRedemptionBatch)
		channelAPI.GET("/needtoken-ops/pricing", opsHandler.Pricing)
		channelAPI.PATCH("/needtoken-ops/pricing", opsHandler.UpdatePricing)
		channelAPI.GET("/needtoken-ops/display-settings", opsHandler.DisplaySettings)
		channelAPI.PATCH("/needtoken-ops/display-settings", opsHandler.UpdateDisplaySettings)
		channelAPI.GET("/needtoken-ops/acquiring/channels", opsHandler.AcquiringChannels)
		channelAPI.POST("/needtoken-ops/acquiring/channels/sync", opsHandler.UpsertAcquiringChannel)
		channelAPI.PATCH("/needtoken-ops/acquiring/channels/:id/status", opsHandler.UpdateAcquiringChannelStatus)
		channelAPI.GET("/needtoken-ops/acquiring/payments", opsHandler.AcquiringPayments)
		channelAPI.POST("/needtoken-ops/acquiring/payments/:id/refresh", opsHandler.RefreshAcquiringPayment)
		channelAPI.GET("/needtoken-ops/acquiring/webhook-logs", opsHandler.AcquiringWebhookLogs)
		channelAPI.GET("/needtoken-ops/mail/health", opsHandler.MailHealth)
		channelAPI.GET("/needtoken-ops/upstream/connections", opsHandler.UpstreamConnections)
		channelAPI.POST("/needtoken-ops/upstream/connections", opsHandler.SaveUpstreamConnection)
		channelAPI.PATCH("/needtoken-ops/upstream/connections/:id/status", opsHandler.UpdateUpstreamConnectionStatus)
		channelAPI.DELETE("/needtoken-ops/upstream/connections/:id", opsHandler.DeleteUpstreamConnection)
		channelAPI.GET("/needtoken-ops/upstream/connections/:id/catalog", opsHandler.UpstreamCatalog)
		channelAPI.POST("/needtoken-ops/upstream/connections/:id/import", opsHandler.ImportUpstreamProducts)
		channelAPI.POST("/needtoken-ops/orders/:order_no/refund", opsHandler.RefundOrder)
		channelAPI.POST("/needtoken-ops/slo/revoke-user", opsHandler.RevokeUserSLO)
		channelAPI.POST("/needtoken-ops/orders/:order_no/manual-confirm-payment", opsHandler.ManualConfirmPayment)
		channelAPI.POST("/needtoken-ops/orders/:order_no/manual-fulfill", opsHandler.ManualFulfillOrder)
		channelAPI.POST("/needtoken-ops/orders/:order_no/manual-form", opsHandler.SubmitOrderManualForm)
		channelAPI.PATCH("/needtoken-ops/orders/:order_no/status", opsHandler.UpdateOrderStatus)
		channelAPI.POST("/needtoken-ops/procurement/:id/retry", opsHandler.RetryProcurement)
		channelAPI.GET("/needtoken-ops/users", opsHandler.Users)
		channelAPI.POST("/needtoken-ops/users", opsHandler.CreateUser)
		channelAPI.PATCH("/needtoken-ops/users/:id", opsHandler.UpdateUser)
		channelAPI.DELETE("/needtoken-ops/users/:id", opsHandler.DeleteUser)
		channelAPI.POST("/needtoken-ops/users/:id/wallet-adjust", opsHandler.AdjustUserWallet)
		channelAPI.DELETE("/needtoken-ops/users/:id/totp", opsHandler.ClearUserTOTP)
		channelAPI.DELETE("/needtoken-ops/users/:id/oauth/:provider", opsHandler.UnbindUserOAuth)
		channelAPI.GET("/needtoken-ops/users/:id/devices", opsHandler.ListUserDevices)
		channelAPI.POST("/needtoken-ops/users/:id/devices/kick-all", opsHandler.KickAllUserDevices)
		channelAPI.POST("/needtoken-ops/users/:id/devices/:device_id/kick", opsHandler.KickUserDevice)
		channelAPI.POST("/needtoken-ops/users/:id/devices/:device_id/block", opsHandler.BlockUserDevice)
		channelAPI.POST("/needtoken-ops/users/:id/devices/:device_id/unblock", opsHandler.UnblockUserDevice)
		channelAPI.GET("/needtoken-ops/radar/subscribers", opsHandler.RadarSubscribers)
		channelAPI.GET("/needtoken-ops/radar/subscribers/:user_id/deliveries", opsHandler.RadarSubscriberDeliveries)
		channelAPI.PATCH("/needtoken-ops/radar/subscribers/:user_id/exclusion", opsHandler.SetRadarSubscriberExclusion)
		channelAPI.GET("/needtoken-ops/growth/summary", opsHandler.GrowthSummary)
		channelAPI.PATCH("/needtoken-ops/affiliate/settings", opsHandler.UpdateAffiliateSettings)
		channelAPI.GET("/needtoken-ops/affiliate/withdraws", opsHandler.ListAffiliateWithdraws)
		channelAPI.POST("/needtoken-ops/affiliate/withdraws/:id/pay", opsHandler.PayAffiliateWithdraw)
		channelAPI.POST("/needtoken-ops/affiliate/withdraws/:id/reject", opsHandler.RejectAffiliateWithdraw)
		channelAPI.PATCH("/needtoken-ops/wallet/recharge-bonus", opsHandler.UpdateRechargeBonus)
		channelAPI.GET("/needtoken-ops/resellers", opsHandler.ListResellerProfiles)
		channelAPI.POST("/needtoken-ops/resellers/:id/approve", opsHandler.ApproveResellerProfile)
		channelAPI.POST("/needtoken-ops/resellers/:id/reject", opsHandler.RejectResellerProfile)
		channelAPI.POST("/needtoken-ops/resellers/:id/status", opsHandler.UpdateResellerProfileStatus)
		channelAPI.GET("/needtoken-ops/resellers/withdraws", opsHandler.ListResellerWithdraws)
		channelAPI.POST("/needtoken-ops/resellers/withdraws/:id/pay", opsHandler.PayResellerWithdraw)
		channelAPI.POST("/needtoken-ops/resellers/withdraws/:id/reject", opsHandler.RejectResellerWithdraw)
		telegramtransport.RegisterChannelBotRoutes(channelAPI, channelTelegramBotHandler)
		channeltransport.RegisterRoutes(channelAPI, channelHandler)
		affiliatetransport.RegisterChannelRoutes(channelAPI, channelAffiliateHandler)

		// Catalog 端点（商品浏览）
		memberleveltransport.RegisterChannelRoutes(channelAPI, channelMemberLevelHandler)

		// Order / Payment 端点（购买流程）

		// Wallet 端点（钱包）
		wallettransport.RegisterChannelRoutes(channelAPI, channelWalletHandler)
		giftcardtransport.RegisterChannelRoutes(channelAPI, channelGiftCardHandler)
	}
}

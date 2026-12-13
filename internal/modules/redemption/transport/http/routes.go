package http

import "github.com/gin-gonic/gin"

// RegisterPublicRoutes 在 /api/v1/public 下注册公开核销接口，并分别挂载独立限流中间件。
func RegisterPublicRoutes(
	public *gin.RouterGroup,
	handler *PublicHandler,
	optionalAuth gin.HandlerFunc,
	previewRateLimit gin.HandlerFunc,
	redeemRateLimit gin.HandlerFunc,
	lookupRateLimit gin.HandlerFunc,
) {
	if public == nil || handler == nil {
		return
	}
	group := public.Group("/redemptions")
	if optionalAuth != nil {
		group.Use(optionalAuth)
	}
	registerWithMiddleware(group, "/preview", previewRateLimit, handler.Preview)
	registerWithMiddleware(group, "/redeem", redeemRateLimit, handler.Redeem)
	registerWithMiddleware(group, "/lookup", lookupRateLimit, handler.Lookup)
}

func registerWithMiddleware(group *gin.RouterGroup, path string, mw gin.HandlerFunc, handler gin.HandlerFunc) {
	if mw != nil {
		group.POST(path, mw, handler)
		return
	}
	group.POST(path, handler)
}

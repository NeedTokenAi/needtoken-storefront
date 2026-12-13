package contract

import "errors"

var (
	// ErrCodeIsGiftCard 输入的是余额礼品卡（NTGC-*），应引导用户前往余额礼品卡兑换入口。
	ErrCodeIsGiftCard = errors.New("code is balance gift card")
	// ErrInvalidOrUnavailable 卡密不存在或格式不合法（对外防枚举统一错误）。
	ErrInvalidOrUnavailable = errors.New("redemption voucher invalid or unavailable")
	// ErrAlreadyRedeemed 卡密已被核销。
	ErrAlreadyRedeemed = errors.New("redemption voucher already redeemed")
	// ErrVoided 卡密已作废。
	ErrVoided = errors.New("redemption voucher voided")
	// ErrExpired 卡密已过期。
	ErrExpired = errors.New("redemption voucher expired")
	// ErrConflict 并发抢锁或幂等键冲突。
	ErrConflict = errors.New("redemption conflict")
	// ErrLoginRequired 商品要求登录 NeedToken 账号后核销（如 API 套餐或会员专属商品）。
	ErrLoginRequired = errors.New("login required for redemption")
	// ErrGuestEmailRequired 游客核销缺少接收邮箱。
	ErrGuestEmailRequired = errors.New("guest email required")
	// ErrGuestEmailInvalid 游客邮箱格式不正确。
	ErrGuestEmailInvalid = errors.New("guest email invalid")
	// ErrGuestPasswordTooShort 游客订单查询密码过短。
	ErrGuestPasswordTooShort = errors.New("guest password too short")
	// ErrProductUnavailable 卡密绑定的商品或 SKU 不存在、已下架或未通过上游资格预检。
	ErrProductUnavailable = errors.New("redemption product unavailable")
	// ErrStockInsufficient 本地或上游库存不足。
	ErrStockInsufficient = errors.New("redemption stock insufficient")
	// ErrLookupLimitExceeded 批量查卡超出单次上限。
	ErrLookupLimitExceeded = errors.New("redemption lookup limit exceeded")
	// ErrInvalidInput 参数不合法（主要用于 OPS 管理接口）。
	ErrInvalidInput = errors.New("invalid redemption input")
	// ErrNotFound 卡密或批次不存在（主要用于 OPS 管理接口）。
	ErrNotFound = errors.New("redemption resource not found")
	// ErrNotVoidable 卡密当前状态不可作废（仅允许 unused 状态作废）。
	ErrNotVoidable = errors.New("redemption voucher not voidable")
	// ErrNotConfigured 依赖未装配。
	ErrNotConfigured = errors.New("redemption service not configured")
)

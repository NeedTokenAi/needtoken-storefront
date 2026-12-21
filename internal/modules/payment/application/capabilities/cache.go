// Package capabilities manages per-channel gateway payment-method capability discovery
// with TTL caching, stale-while-error fallback, and request coalescing (singleflight).
package capabilities

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	FreshTTL        = 5 * time.Minute
	StaleTTL        = 30 * time.Minute
	FailureCooldown = 30 * time.Second
)

type cacheEntry struct {
	channelID  uint
	methods    []paymentcontract.GatewayCapabilityMethod
	freshUntil time.Time
	staleUntil time.Time
	retryAfter time.Time
}

type flight struct {
	done    chan struct{}
	methods []paymentcontract.GatewayCapabilityMethod
}

// Cache 维护支付渠道能力发现的进程内 TTL 缓存与并发单飞状态。
type Cache struct {
	mu       sync.RWMutex
	entries  map[string]*cacheEntry
	inflight map[string]*flight
	now      func() time.Time
}

// New 创建能力发现缓存实例。
func New() *Cache {
	return &Cache{
		entries:  make(map[string]*cacheEntry),
		inflight: make(map[string]*flight),
		now:      time.Now,
	}
}

// SetClock 注入时钟函数（主要用于确定性测试）。
func (c *Cache) SetClock(now func() time.Time) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if now == nil {
		c.now = time.Now
		return
	}
	c.now = now
}

func (c *Cache) currentTime() time.Time {
	if c != nil && c.now != nil {
		return c.now()
	}
	return time.Now()
}

// InvalidateChannelCapabilityCache 清理指定支付渠道的能力发现缓存；
// channelID 为 0 时清空全部渠道缓存。后台保存渠道或 OPS 推送同步渠道后应主动调用。
func (c *Cache) InvalidateChannelCapabilityCache(channelID uint) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) == 0 {
		return
	}
	if channelID == 0 {
		clear(c.entries)
		return
	}
	for key, entry := range c.entries {
		if entry != nil && entry.channelID == channelID {
			delete(c.entries, key)
		}
	}
}

// EnrichAvailableChannel 为公开支付渠道列表附加非敏感能力元数据（仅限 moin.cash）。
// 严禁暴露 api_key、webhook_secret 或 config_json 原文。
func (c *Cache) EnrichAvailableChannel(
	ctx context.Context,
	registry paymentcontract.GatewayRegistry,
	channel paymentdomain.PaymentChannel,
	item map[string]interface{},
	pricingCurrency string,
) {
	if item == nil {
		return
	}
	if !strings.EqualFold(strings.TrimSpace(channel.ProviderType), constants.PaymentProviderMoinCash) {
		return
	}
	if env := channel.ResolvePaymentEnvironment(); env == "live" || env == "sandbox" {
		item["payment_environment"] = env
	}
	item["ui_mode"] = ResolveMoinCashPublicUIMode(channel.ConfigJSON)
	item["supported_methods"] = c.Discover(ctx, registry, channel, pricingCurrency)
}

// ResolveMoinCashPublicUIMode 提取公开只读 ui_mode（hosted / embedded / headless）。
func ResolveMoinCashPublicUIMode(cfg jsonmap.JSON) string {
	if cfg == nil {
		return "hosted"
	}
	raw, ok := cfg["ui_mode"]
	if !ok || raw == nil {
		return "hosted"
	}
	switch strings.ToLower(strings.TrimSpace(fmt.Sprint(raw))) {
	case "embedded":
		return "embedded"
	case "headless":
		return "headless"
	default:
		return "hosted"
	}
}

// Discover 带进程内 TTL 缓存、30 分钟陈旧容灾和并发单飞的能力发现入口。
func (c *Cache) Discover(
	ctx context.Context,
	registry paymentcontract.GatewayRegistry,
	channel paymentdomain.PaymentChannel,
	pricingCurrency string,
) []paymentcontract.GatewayCapabilityMethod {
	if registry == nil {
		return []paymentcontract.GatewayCapabilityMethod{}
	}
	provider, ok := registry.Lookup(channel.ProviderType, channel.ChannelType)
	if !ok {
		return []paymentcontract.GatewayCapabilityMethod{}
	}
	discoverer, ok := provider.(paymentcontract.GatewayCapabilityDiscoverer)
	if !ok {
		return []paymentcontract.GatewayCapabilityMethod{}
	}

	if c == nil {
		discovered, err := discoverer.DiscoverCapabilities(ctx, channel.ConfigJSON, pricingCurrency)
		if err != nil && (errors.Is(err, paymentcontract.ErrGatewayEnvMismatch) || errors.Is(err, paymentcontract.ErrGatewayConfigInvalid)) {
			return []paymentcontract.GatewayCapabilityMethod{}
		}
		return cloneMethods(discovered)
	}

	cacheKey := BuildCacheKey(channel, pricingCurrency)
	now := c.currentTime()

	if cached, hit := c.readFresh(cacheKey, now); hit {
		return cached
	}

	c.mu.Lock()
	if cached, hit := c.readFreshLocked(cacheKey, now); hit {
		c.mu.Unlock()
		return cached
	}
	if c.inflight == nil {
		c.inflight = make(map[string]*flight)
	}
	if active, running := c.inflight[cacheKey]; running {
		c.mu.Unlock()
		<-active.done
		return cloneMethods(active.methods)
	}
	active := &flight{done: make(chan struct{})}
	c.inflight[cacheKey] = active
	c.mu.Unlock()

	methods := c.refresh(ctx, discoverer, channel, pricingCurrency, cacheKey)

	c.mu.Lock()
	active.methods = cloneMethods(methods)
	delete(c.inflight, cacheKey)
	close(active.done)
	c.mu.Unlock()

	return methods
}

func (c *Cache) readFresh(cacheKey string, now time.Time) ([]paymentcontract.GatewayCapabilityMethod, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.readFreshLocked(cacheKey, now)
}

func (c *Cache) readFreshLocked(cacheKey string, now time.Time) ([]paymentcontract.GatewayCapabilityMethod, bool) {
	entry := c.entries[cacheKey]
	if entry == nil {
		return nil, false
	}
	if now.Before(entry.freshUntil) {
		return cloneMethods(entry.methods), true
	}
	if !entry.retryAfter.IsZero() && now.Before(entry.retryAfter) && now.Before(entry.staleUntil) {
		return cloneMethods(entry.methods), true
	}
	return nil, false
}

func (c *Cache) refresh(
	ctx context.Context,
	discoverer paymentcontract.GatewayCapabilityDiscoverer,
	channel paymentdomain.PaymentChannel,
	pricingCurrency string,
	cacheKey string,
) []paymentcontract.GatewayCapabilityMethod {
	discovered, err := discoverer.DiscoverCapabilities(ctx, channel.ConfigJSON, pricingCurrency)
	now := c.currentTime()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]*cacheEntry)
	}

	if err == nil {
		normalized := cloneMethods(discovered)
		c.entries[cacheKey] = &cacheEntry{
			channelID:  channel.ID,
			methods:    normalized,
			freshUntil: now.Add(FreshTTL),
			staleUntil: now.Add(StaleTTL),
		}
		return cloneMethods(normalized)
	}

	// 环境不匹配或渠道配置无效属于硬安全拦截：绝不采用陈旧缓存或静态降级。
	if errors.Is(err, paymentcontract.ErrGatewayEnvMismatch) || errors.Is(err, paymentcontract.ErrGatewayConfigInvalid) {
		logger.Warnw("payment_channel_capabilities_rejected",
			"channel_id", channel.ID,
			"provider_type", channel.ProviderType,
			"pricing_currency", strings.ToUpper(strings.TrimSpace(pricingCurrency)),
			"error", err,
		)
		c.entries[cacheKey] = &cacheEntry{
			channelID:  channel.ID,
			methods:    []paymentcontract.GatewayCapabilityMethod{},
			freshUntil: now.Add(FailureCooldown),
			staleUntil: now.Add(FailureCooldown),
		}
		return []paymentcontract.GatewayCapabilityMethod{}
	}

	// 上游短暂不可达：若存在 30 分钟容灾窗口内的陈旧缓存，优先返回陈旧缓存，绝不拖慢或打挂前台渠道列表。
	if existing := c.entries[cacheKey]; existing != nil && now.Before(existing.staleUntil) {
		existing.retryAfter = now.Add(FailureCooldown)
		logger.Warnw("payment_channel_capabilities_refresh_failed_using_stale",
			"channel_id", channel.ID,
			"provider_type", channel.ProviderType,
			"stale_method_count", len(existing.methods),
			"error", err,
		)
		return cloneMethods(existing.methods)
	}

	// 无陈旧缓存冷启动降级：采用适配器按 payment_method_filter.include 生成的静态映射列表（无则空切片）。
	fallback := cloneMethods(discovered)
	logger.Warnw("payment_channel_capabilities_cold_fallback",
		"channel_id", channel.ID,
		"provider_type", channel.ProviderType,
		"fallback_method_count", len(fallback),
		"error", err,
	)
	c.entries[cacheKey] = &cacheEntry{
		channelID:  channel.ID,
		methods:    fallback,
		freshUntil: now.Add(FailureCooldown),
		staleUntil: now.Add(FailureCooldown),
	}
	return cloneMethods(fallback)
}

// BuildCacheKey 生成覆盖 channelID、定价币种与核心渠道配置指纹的缓存键（绝不包含明文密钥）。
func BuildCacheKey(channel paymentdomain.PaymentChannel, pricingCurrency string) string {
	currency := strings.ToUpper(strings.TrimSpace(pricingCurrency))
	getConfigString := func(key string) string {
		if channel.ConfigJSON == nil {
			return ""
		}
		raw, ok := channel.ConfigJSON[key]
		if !ok || raw == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(raw))
	}

	apiKeyFingerprint := ""
	if rawKey := getConfigString("api_key"); rawKey != "" {
		effectiveKey := rawKey
		if resolved, _, err := paymentdomain.ResolveMoinCashSecret(rawKey); err == nil && resolved != "" {
			effectiveKey = resolved
		}
		sum := sha256.Sum256([]byte(effectiveKey))
		apiKeyFingerprint = hex.EncodeToString(sum[:])
	}

	filterEncoded := ""
	if channel.ConfigJSON != nil {
		if rawFilter, ok := channel.ConfigJSON["payment_method_filter"]; ok && rawFilter != nil {
			if encoded, err := json.Marshal(rawFilter); err == nil {
				filterEncoded = string(encoded)
			} else {
				filterEncoded = fmt.Sprint(rawFilter)
			}
		}
	}

	updatedAtNanos := ""
	if !channel.UpdatedAt.IsZero() {
		updatedAtNanos = strconv.FormatInt(channel.UpdatedAt.UTC().UnixNano(), 10)
	}

	h := sha256.New()
	for _, part := range []string{
		strings.TrimRight(getConfigString("api_url"), "/"),
		strings.ToLower(getConfigString("payment_environment")),
		channel.ResolvePaymentEnvironment(),
		strings.ToUpper(getConfigString("target_currency")),
		filterEncoded,
		apiKeyFingerprint,
		updatedAtNanos,
	} {
		_, _ = h.Write([]byte(part))
		_, _ = h.Write([]byte{0})
	}
	return fmt.Sprintf("ch:%d:cur:%s:fp:%s", channel.ID, currency, hex.EncodeToString(h.Sum(nil)))
}

func cloneMethods(src []paymentcontract.GatewayCapabilityMethod) []paymentcontract.GatewayCapabilityMethod {
	if len(src) == 0 {
		return []paymentcontract.GatewayCapabilityMethod{}
	}
	dst := make([]paymentcontract.GatewayCapabilityMethod, len(src))
	for i := range src {
		dst[i] = src[i]
		if len(src[i].Currencies) > 0 {
			dst[i].Currencies = append([]string(nil), src[i].Currencies...)
		}
	}
	return dst
}

// MatchesReusablePaymentMethod 校验同单同渠道待支付记录的预选方式是否与本次请求一致。
// 仅对 moin.cash 生效：空对空匹配，具体方式相同时匹配；一旦切换支付方式/网络则不复用，
// 交由外层走新建会话 + SupersedePendingByOrderID + S2S cancel 作废旧会话。
func MatchesReusablePaymentMethod(channel *paymentdomain.PaymentChannel, existing *paymentdomain.Payment, requestedMethod string) bool {
	if channel == nil || !strings.EqualFold(strings.TrimSpace(channel.ProviderType), constants.PaymentProviderMoinCash) {
		return true
	}
	existingMethod := ""
	if existing != nil && existing.ProviderPayload != nil {
		if raw, ok := existing.ProviderPayload[paymentcontract.GatewayPayloadSelectedMethod]; ok && raw != nil {
			if normalized, valid := paymentcontract.NormalizePaymentMethod(fmt.Sprint(raw)); valid {
				existingMethod = normalized
			}
		}
	}
	normalizedReq, valid := paymentcontract.NormalizePaymentMethod(requestedMethod)
	if !valid {
		return false
	}
	return existingMethod == normalizedReq
}

// ApplyProviderExpiresAt 将网关返回的会话过期时间持久化到 payment.ExpiredAt；
// 若订单本身也有过期时间，则取两者较早值，激活存储层的过期复用拦截。
// 使用 Local 时区与全仓 time.Now() 落库与 SQLite 比较口径保持一致，避免非 UTC 时区下 SQLite 字符串比较偏差。
func ApplyProviderExpiresAt(payment *paymentdomain.Payment, order *orderdomain.Order, gatewayExpiresAt *time.Time) {
	if payment == nil || gatewayExpiresAt == nil || gatewayExpiresAt.IsZero() {
		return
	}
	expiresAt := gatewayExpiresAt.Local()
	if order != nil && order.ExpiresAt != nil && !order.ExpiresAt.IsZero() && order.ExpiresAt.Before(expiresAt) {
		expiresAt = order.ExpiresAt.Local()
	}
	payment.ExpiredAt = &expiresAt
}

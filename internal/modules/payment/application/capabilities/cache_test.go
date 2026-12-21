package capabilities

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubDiscoverer struct {
	mu      sync.Mutex
	calls   atomic.Int32
	delay   time.Duration
	methods []paymentcontract.GatewayCapabilityMethod
	err     error
}

func (s *stubDiscoverer) Type() string { return constants.PaymentProviderMoinCash + ":" }
func (s *stubDiscoverer) ValidateConfig(jsonmap.JSON, string) error {
	return nil
}
func (s *stubDiscoverer) CreatePayment(context.Context, jsonmap.JSON, paymentcontract.GatewayCreateInput) (*paymentcontract.GatewayCreateResult, error) {
	return nil, errors.New("not implemented")
}
func (s *stubDiscoverer) DiscoverCapabilities(ctx context.Context, _ jsonmap.JSON, _ string) ([]paymentcontract.GatewayCapabilityMethod, error) {
	s.calls.Add(1)
	if s.delay > 0 {
		select {
		case <-time.After(s.delay):
		case <-ctx.Done():
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]paymentcontract.GatewayCapabilityMethod(nil), s.methods...), s.err
}

func (s *stubDiscoverer) setReply(methods []paymentcontract.GatewayCapabilityMethod, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.methods = methods
	s.err = err
}

func TestCache_FreshTTLStaleFallbackInvalidationAndSingleflight(t *testing.T) {
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	cache := New()
	cache.SetClock(func() time.Time { return now })

	disc := &stubDiscoverer{
		delay: 30 * time.Millisecond,
		methods: []paymentcontract.GatewayCapabilityMethod{
			{Method: "usdt-trc20", Category: "crypto", Symbol: "USDT", Network: "tron"},
		},
	}
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", disc)

	ch := paymentdomain.PaymentChannel{
		ID:           7,
		ProviderType: constants.PaymentProviderMoinCash,
		ChannelType:  "unified",
		ConfigJSON: jsonmap.JSON{
			"api_url":             "https://api.moin.cash",
			"api_key":             "ck_live_cache_test_key",
			"webhook_secret":      "whsec_cache_test_secret_123456",
			"payment_environment": "live",
			"ui_mode":             "embedded",
		},
	}

	// 1. 并发冷启动单飞：20 个并发调用仅触发 1 次上游发现
	var wg sync.WaitGroup
	results := make([][]paymentcontract.GatewayCapabilityMethod, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = cache.Discover(context.Background(), reg, ch, "USD")
		}(i)
	}
	wg.Wait()
	assert.Equal(t, int32(1), disc.calls.Load())
	for i := range results {
		require.Len(t, results[i], 1)
		assert.Equal(t, "usdt-trc20", results[i][0].Method)
	}

	// 2. 新鲜 TTL（5 分钟内）直接命中缓存
	disc.delay = 0
	now = now.Add(4*time.Minute + 59*time.Second)
	hit := cache.Discover(context.Background(), reg, ch, "USD")
	require.Len(t, hit, 1)
	assert.Equal(t, int32(1), disc.calls.Load())

	// 3. 超过 5 分钟刷新失败但在 30 分钟容灾窗口内：优先返回陈旧缓存
	now = now.Add(2 * time.Second) // t = 5m01s
	disc.setReply(
		[]paymentcontract.GatewayCapabilityMethod{{Method: "card", Category: "fiat"}}, // 静态降级不应盖过陈旧缓存
		paymentcontract.ErrGatewayRequestFailed,
	)
	stale := cache.Discover(context.Background(), reg, ch, "USD")
	assert.Equal(t, int32(2), disc.calls.Load())
	require.Len(t, stale, 1)
	assert.Equal(t, "usdt-trc20", stale[0].Method, "must prefer stale cache within 30m window")

	// 冷却期内不反复打上游
	now = now.Add(10 * time.Second)
	stale2 := cache.Discover(context.Background(), reg, ch, "USD")
	assert.Equal(t, int32(2), disc.calls.Load())
	require.Len(t, stale2, 1)
	assert.Equal(t, "usdt-trc20", stale2[0].Method)

	// 4. 超过 30 分钟陈旧容灾窗口后刷新仍失败：退化到冷启动降级结果
	now = now.Add(26 * time.Minute) // t > 30m
	coldFallback := cache.Discover(context.Background(), reg, ch, "USD")
	assert.Equal(t, int32(3), disc.calls.Load())
	require.Len(t, coldFallback, 1)
	assert.Equal(t, "card", coldFallback[0].Method)

	// 5. 主动失效缓存后立即穿透拉取新值
	disc.setReply([]paymentcontract.GatewayCapabilityMethod{
		{Method: "usdt-bep20", Category: "crypto", Symbol: "USDT", Network: "bsc"},
	}, nil)
	cache.InvalidateChannelCapabilityCache(ch.ID)
	fresh := cache.Discover(context.Background(), reg, ch, "USD")
	assert.Equal(t, int32(4), disc.calls.Load())
	require.Len(t, fresh, 1)
	assert.Equal(t, "usdt-bep20", fresh[0].Method)

	// 6. 上游返回 ErrGatewayEnvMismatch 时硬拦截：绝不返回旧缓存或静态降级
	now = now.Add(6 * time.Minute)
	disc.setReply(nil, paymentcontract.ErrGatewayEnvMismatch)
	rejected := cache.Discover(context.Background(), reg, ch, "USD")
	assert.Equal(t, int32(5), disc.calls.Load())
	assert.Empty(t, rejected)
}

func TestCache_BuildCacheKeyCoversConfigAndSecretWithoutLeakingPlaintext(t *testing.T) {
	base := paymentdomain.PaymentChannel{
		ID:           9,
		ProviderType: constants.PaymentProviderMoinCash,
		UpdatedAt:    time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
		ConfigJSON: jsonmap.JSON{
			"api_url":               "https://api.moin.cash",
			"api_key":               "ck_live_never_appear_in_key",
			"payment_environment":   "live",
			"target_currency":       "USD",
			"payment_method_filter": map[string]any{"include": []string{"usdt-trc20"}},
		},
	}

	k1 := BuildCacheKey(base, "CNY")
	assert.NotContains(t, k1, "ck_live_never_appear_in_key")

	// 改任意配置维度都会改变 cache key
	changedCurrency := BuildCacheKey(base, "USD")
	assert.NotEqual(t, k1, changedCurrency)

	chFilter := base
	chFilter.ConfigJSON = jsonmap.JSON{
		"api_url":               "https://api.moin.cash",
		"api_key":               "ck_live_never_appear_in_key",
		"payment_environment":   "live",
		"target_currency":       "USD",
		"payment_method_filter": map[string]any{"include": []string{"usdt-bep20"}},
	}
	assert.NotEqual(t, k1, BuildCacheKey(chFilter, "CNY"))

	chKey := base
	chKey.ConfigJSON = jsonmap.JSON{
		"api_url":               "https://api.moin.cash",
		"api_key":               "ck_live_rotated_key_value",
		"payment_environment":   "live",
		"target_currency":       "USD",
		"payment_method_filter": map[string]any{"include": []string{"usdt-trc20"}},
	}
	assert.NotEqual(t, k1, BuildCacheKey(chKey, "CNY"))
}

func TestEnrichAvailableChannel_ExposesOnlyPublicFields(t *testing.T) {
	cache := New()
	disc := &stubDiscoverer{
		methods: []paymentcontract.GatewayCapabilityMethod{
			{Method: "usdt-trc20", Category: "crypto", Symbol: "USDT", Network: "tron"},
		},
	}
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", disc)

	ch := paymentdomain.PaymentChannel{
		ID:           3,
		ProviderType: constants.PaymentProviderMoinCash,
		ChannelType:  "unified",
		ConfigJSON: jsonmap.JSON{
			"api_url":             "https://api.moin.cash",
			"api_key":             "ck_test_secret_key",
			"webhook_secret":      "whsec_secret_webhook_value",
			"payment_environment": "sandbox",
			"ui_mode":             "embedded",
		},
	}
	item := map[string]interface{}{"id": ch.ID}
	cache.EnrichAvailableChannel(context.Background(), reg, ch, item, "USD")

	assert.Equal(t, "sandbox", item["payment_environment"])
	assert.Equal(t, "embedded", item["ui_mode"])
	methods, ok := item["supported_methods"].([]paymentcontract.GatewayCapabilityMethod)
	require.True(t, ok)
	require.Len(t, methods, 1)
	assert.Equal(t, "usdt-trc20", methods[0].Method)
	assert.NotContains(t, item, "api_key")
	assert.NotContains(t, item, "webhook_secret")
	assert.NotContains(t, item, "config_json")

	// 非 moincash 渠道不附加这三个字段
	other := map[string]interface{}{"id": uint(4)}
	cache.EnrichAvailableChannel(context.Background(), reg, paymentdomain.PaymentChannel{
		ID:           4,
		ProviderType: constants.PaymentProviderOfficial,
		ChannelType:  constants.PaymentChannelTypeAlipay,
	}, other, "USD")
	assert.NotContains(t, other, "supported_methods")
	assert.NotContains(t, other, "ui_mode")
	assert.NotContains(t, other, "payment_environment")
}

func TestMatchesReusablePaymentMethodAndApplyProviderExpiresAt(t *testing.T) {
	moinCh := &paymentdomain.PaymentChannel{ProviderType: constants.PaymentProviderMoinCash}
	otherCh := &paymentdomain.PaymentChannel{ProviderType: constants.PaymentProviderOfficial}

	emptyPay := &paymentdomain.Payment{ProviderPayload: jsonmap.JSON{}}
	trcPay := &paymentdomain.Payment{ProviderPayload: jsonmap.JSON{paymentcontract.GatewayPayloadSelectedMethod: "usdt-trc20"}}

	assert.True(t, MatchesReusablePaymentMethod(otherCh, trcPay, "usdt-bep20"))
	assert.True(t, MatchesReusablePaymentMethod(moinCh, emptyPay, ""))
	assert.True(t, MatchesReusablePaymentMethod(moinCh, trcPay, " USDT-TRC20 "))
	assert.False(t, MatchesReusablePaymentMethod(moinCh, trcPay, "usdt-bep20"))
	assert.False(t, MatchesReusablePaymentMethod(moinCh, trcPay, ""))
	assert.False(t, MatchesReusablePaymentMethod(moinCh, emptyPay, "usdt-trc20"))

	tEarly := time.Date(2026, 12, 21, 10, 15, 0, 0, time.UTC)
	tLate := time.Date(2026, 12, 21, 10, 30, 0, 0, time.UTC)

	p1 := &paymentdomain.Payment{}
	ApplyProviderExpiresAt(p1, &orderdomain.Order{ExpiresAt: &tLate}, &tEarly)
	require.NotNil(t, p1.ExpiredAt)
	assert.True(t, p1.ExpiredAt.Equal(tEarly))

	p2 := &paymentdomain.Payment{}
	ApplyProviderExpiresAt(p2, &orderdomain.Order{ExpiresAt: &tEarly}, &tLate)
	require.NotNil(t, p2.ExpiredAt)
	assert.True(t, p2.ExpiredAt.Equal(tEarly))

	p3 := &paymentdomain.Payment{}
	ApplyProviderExpiresAt(p3, &orderdomain.Order{ExpiresAt: &tEarly}, nil)
	assert.Nil(t, p3.ExpiredAt, "nil gateway expiresAt leaves payment.ExpiredAt untouched")
}

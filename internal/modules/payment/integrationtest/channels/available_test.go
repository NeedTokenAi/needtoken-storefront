package channels_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	moincashadapter "github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/adapters/moincash"
	"github.com/dujiao-next/internal/modules/payment/infrastructure/gateway/provider"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/jsonslice"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func setupAvailableChannelService(t *testing.T) (*paymentapp.PaymentService, *settingsapp.Service, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:payment_available_channels_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&paymentdomain.PaymentChannel{}, &settingsstore.SettingRecord{}); err != nil {
		t.Fatalf("migrate payment channel failed: %v", err)
	}
	settingService := settingsapp.NewService(settingsstore.New(db))
	return paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		ChannelStore:   paymentgormstore.NewChannelStore(db),
		SettingService: settingService,
	}), settingService, db
}

func TestGetAvailableChannelsFilters(t *testing.T) {
	svc, settingService, db := setupAvailableChannelService(t)

	guestOrderInRange := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:               "guest-order-in-range",
		IsActive:           true,
		HideAmountOutRange: true,
		MinAmount:          money.FromDecimal(decimal.RequireFromString("10.00")),
		MaxAmount:          money.FromDecimal(decimal.RequireFromString("100.00")),
		PaymentRoles:       jsonslice.Strings{constants.PaymentRoleGuest},
		PaymentTypes:       jsonslice.Strings{constants.PaymentTypeOrder},
	})
	guestOrderOutOfRange := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:               "guest-order-out-range",
		IsActive:           true,
		HideAmountOutRange: true,
		MinAmount:          money.FromDecimal(decimal.RequireFromString("100.00")),
		MaxAmount:          money.FromDecimal(decimal.RequireFromString("200.00")),
		PaymentRoles:       jsonslice.Strings{constants.PaymentRoleGuest},
		PaymentTypes:       jsonslice.Strings{constants.PaymentTypeOrder},
	})
	memberLv2Wallet := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:         "member-lv2-wallet",
		Icon:         "https://cdn.example.com/icon.png",
		IsActive:     true,
		PaymentRoles: jsonslice.Strings{constants.PaymentRoleMember},
		MemberLevels: jsonslice.Uints{2},
		PaymentTypes: jsonslice.Strings{constants.PaymentTypeWallet},
	})
	memberLv3Wallet := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:         "member-lv3-wallet",
		IsActive:     true,
		PaymentRoles: jsonslice.Strings{constants.PaymentRoleMember},
		MemberLevels: jsonslice.Uints{3},
		PaymentTypes: jsonslice.Strings{constants.PaymentTypeWallet},
	})
	memberLevelOnlyLv2 := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:         "member-level-only-lv2",
		IsActive:     true,
		MemberLevels: jsonslice.Uints{2},
	})
	typeLimitedOrder := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:         "type-limited-order",
		IsActive:     true,
		PaymentTypes: jsonslice.Strings{constants.PaymentTypeOrder},
	})
	unrestricted := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:     "unrestricted",
		IsActive: true,
	})
	inactive := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:     "inactive",
		IsActive: true,
	})
	if err := db.Model(&paymentdomain.PaymentChannel{}).Where("id = ?", inactive.ID).Update("is_active", false).Error; err != nil {
		t.Fatalf("mark inactive channel failed: %v", err)
	}

	amount50 := money.FromDecimal(decimal.RequireFromString("50.00"))
	memberLv2 := &userdomain.User{MemberLevelID: 2}
	memberLv3 := &userdomain.User{MemberLevelID: 3}

	tests := []struct {
		name   string
		filter paymentapp.AvailablePaymentChannelFilter
		want   []uint
	}{
		{
			name: "guest order amount applies range role and payment type filters",
			filter: paymentapp.AvailablePaymentChannelFilter{
				TargetAmount: &amount50,
				PaymentType:  constants.PaymentTypeOrder,
			},
			want: []uint{guestOrderInRange.ID, typeLimitedOrder.ID, unrestricted.ID},
		},
		{
			name: "member lv2 wallet keeps member and level matched channels",
			filter: paymentapp.AvailablePaymentChannelFilter{
				TargetAmount: &amount50,
				User:         memberLv2,
				PaymentType:  constants.PaymentTypeWallet,
			},
			want: []uint{memberLv2Wallet.ID, memberLevelOnlyLv2.ID, unrestricted.ID},
		},
		{
			name: "member lv3 wallet excludes lv2-only channel",
			filter: paymentapp.AvailablePaymentChannelFilter{
				TargetAmount: &amount50,
				User:         memberLv3,
				PaymentType:  constants.PaymentTypeWallet,
			},
			want: []uint{memberLv3Wallet.ID, unrestricted.ID},
		},
		{
			name: "empty payment type keeps type-limited channels for backward compatibility",
			filter: paymentapp.AvailablePaymentChannelFilter{
				PaymentType: "",
			},
			want: []uint{guestOrderInRange.ID, guestOrderOutOfRange.ID, typeLimitedOrder.ID, unrestricted.ID},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotChannels, err := svc.GetAvailableChannels(tt.filter)
			if err != nil {
				t.Fatalf("GetAvailableChannels() error = %v", err)
			}
			gotIDs := collectAvailableChannelIDs(t, gotChannels)
			wantIDs := append([]uint(nil), tt.want...)
			sort.Slice(wantIDs, func(i, j int) bool { return wantIDs[i] < wantIDs[j] })
			if !reflect.DeepEqual(gotIDs, wantIDs) {
				t.Fatalf("channel ids mismatch, got=%v want=%v", gotIDs, wantIDs)
			}
		})
	}

	channels, err := svc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{
		TargetAmount: &amount50,
		User:         memberLv2,
		PaymentType:  constants.PaymentTypeWallet,
	})
	if err != nil {
		t.Fatalf("GetAvailableChannels() error = %v", err)
	}
	byID := indexAvailableChannelsByID(t, channels)
	if _, ok := byID[memberLv2Wallet.ID]["icon"]; !ok {
		t.Fatalf("expected icon field for channel %d", memberLv2Wallet.ID)
	}
	if _, ok := byID[unrestricted.ID]["icon"]; ok {
		t.Fatalf("did not expect icon field for channel %d", unrestricted.ID)
	}
	for _, channel := range byID {
		if _, ok := channel["fee_rate"]; ok {
			t.Fatal("storefront channel response must not expose merchant fee_rate")
		}
		if _, ok := channel["fixed_fee"]; ok {
			t.Fatal("storefront channel response must not expose merchant fixed_fee")
		}
	}

	if _, err := settingService.Update(constants.SettingKeyPaymentConfig, map[string]interface{}{
		constants.SettingFieldCustomerFeeEnabled: true,
	}); err != nil {
		t.Fatalf("enable customer fee compatibility mode: %v", err)
	}
	channels, err = svc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{
		TargetAmount: &amount50,
		User:         memberLv2,
		PaymentType:  constants.PaymentTypeWallet,
	})
	if err != nil {
		t.Fatalf("GetAvailableChannels() with customer fee compatibility mode error = %v", err)
	}
	for _, channel := range indexAvailableChannelsByID(t, channels) {
		if channel["fee_policy"] != constants.PaymentFeePolicyCustomerSurcharge {
			t.Fatalf("expected customer fee policy, got %#v", channel["fee_policy"])
		}
		if _, ok := channel["fee_rate"]; !ok {
			t.Fatal("customer fee compatibility mode must expose fee_rate")
		}
		if _, ok := channel["fixed_fee"]; !ok {
			t.Fatal("customer fee compatibility mode must expose fixed_fee")
		}
	}
}

func createAvailableChannelFixture(t *testing.T, db *gorm.DB, channel paymentdomain.PaymentChannel) paymentdomain.PaymentChannel {
	t.Helper()
	if channel.Name == "" {
		channel.Name = "test-channel"
	}
	if channel.ProviderType == "" {
		channel.ProviderType = constants.PaymentProviderOfficial
	}
	if channel.ChannelType == "" {
		channel.ChannelType = constants.PaymentChannelTypeWechat
	}
	if channel.InteractionMode == "" {
		channel.InteractionMode = constants.PaymentInteractionRedirect
	}
	if channel.FeeRate.Decimal.Equal(decimal.Zero) {
		channel.FeeRate = money.FromDecimal(decimal.Zero)
	}
	if channel.FixedFee.Decimal.Equal(decimal.Zero) {
		channel.FixedFee = money.FromDecimal(decimal.Zero)
	}
	if channel.MinAmount.Decimal.Equal(decimal.Zero) {
		channel.MinAmount = money.FromDecimal(decimal.Zero)
	}
	if channel.MaxAmount.Decimal.Equal(decimal.Zero) {
		channel.MaxAmount = money.FromDecimal(decimal.Zero)
	}
	if !channel.IsActive {
		// 显式传 false 用于测试时，保持原值。
	} else {
		channel.IsActive = true
	}
	if err := db.Create(&channel).Error; err != nil {
		t.Fatalf("create channel failed: %v", err)
	}
	return channel
}

func collectAvailableChannelIDs(t *testing.T, channels []map[string]interface{}) []uint {
	t.Helper()
	ids := make([]uint, 0, len(channels))
	for _, ch := range channels {
		id, ok := ch["id"].(uint)
		if !ok {
			t.Fatalf("channel id type mismatch: %T", ch["id"])
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func indexAvailableChannelsByID(t *testing.T, channels []map[string]interface{}) map[uint]map[string]interface{} {
	t.Helper()
	indexed := make(map[uint]map[string]interface{}, len(channels))
	for _, ch := range channels {
		id, ok := ch["id"].(uint)
		if !ok {
			t.Fatalf("channel id type mismatch: %T", ch["id"])
		}
		indexed[id] = ch
	}
	return indexed
}

func TestGetAvailableChannelsExposesMoinCashCapabilitiesWithCacheAndInvalidation(t *testing.T) {
	var hits atomic.Int32
	methodsVersion := atomic.Int32{}
	methodsVersion.Store(1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if methodsVersion.Load() == 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"environment": "sandbox",
				"methods": []map[string]any{
					{"method": "usdt-trc20", "category": "crypto", "displayName": "USDT (TRC20)", "symbol": "USDT", "network": "tron"},
					{"method": "usdt-bep20", "category": "crypto", "displayName": "USDT (BEP20)", "symbol": "USDT", "network": "bsc"},
					{"method": "card", "category": "fiat", "displayName": "Card"},
				},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"environment": "sandbox",
			"methods": []map[string]any{
				{"method": "usdt-bep20", "category": "crypto", "displayName": "USDT (BEP20)", "symbol": "USDT", "network": "bsc"},
			},
		})
	}))
	defer server.Close()

	dsn := fmt.Sprintf("file:payment_available_moin_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(&paymentdomain.PaymentChannel{}, &settingsstore.SettingRecord{}); err != nil {
		t.Fatalf("migrate failed: %v", err)
	}
	reg := provider.NewRegistry()
	reg.Register(constants.PaymentProviderMoinCash, "", moincashadapter.NewMoinCashAdapter())

	svc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		ChannelStore:            paymentgormstore.NewChannelStore(db),
		SettingService:          settingsapp.NewService(settingsstore.New(db)),
		PaymentProviderRegistry: reg,
	})

	ch := createAvailableChannelFixture(t, db, paymentdomain.PaymentChannel{
		Name:            "MoinCash Sandbox",
		ProviderType:    constants.PaymentProviderMoinCash,
		ChannelType:     "unified",
		InteractionMode: constants.PaymentInteractionRedirect,
		IsActive:        true,
		ConfigJSON: jsonmap.JSON{
			"api_url":               server.URL,
			"api_key":               "ck_test_avail_cap_key_1234",
			"webhook_secret":        "whsec_avail_cap_secret_123456",
			"payment_environment":   "sandbox",
			"ui_mode":               "embedded",
			"payment_method_filter": map[string]any{"exclude": []string{"card"}},
		},
	})

	// 首次请求拉取能力，并按 exclude 过滤掉 card，且绝不泄露敏感密钥
	list1, err := svc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{})
	if err != nil {
		t.Fatalf("GetAvailableChannels(1) error = %v", err)
	}
	byID := indexAvailableChannelsByID(t, list1)
	item := byID[ch.ID]
	if item["ui_mode"] != "embedded" {
		t.Fatalf("ui_mode = %v, want embedded", item["ui_mode"])
	}
	if item["payment_environment"] != "sandbox" {
		t.Fatalf("payment_environment = %v, want sandbox", item["payment_environment"])
	}
	methods1, ok := item["supported_methods"].([]paymentcontract.GatewayCapabilityMethod)
	if !ok || len(methods1) != 2 {
		t.Fatalf("supported_methods = %#v, want 2 methods", item["supported_methods"])
	}
	rawJSON, err := json.Marshal(item)
	if err != nil {
		t.Fatalf("marshal item: %v", err)
	}
	rawStr := string(rawJSON)
	for _, forbidden := range []string{"ck_test_avail_cap_key_1234", "whsec_avail_cap_secret_123456", "api_key", "webhook_secret", "config_json"} {
		if containsSubstr(rawStr, forbidden) {
			t.Fatalf("public channel leaked %q: %s", forbidden, rawStr)
		}
	}

	// 第二次请求命中 TTL 缓存，不增加上游调用次数
	if _, err := svc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{}); err != nil {
		t.Fatalf("GetAvailableChannels(2) error = %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("upstream hits = %d, want 1 (cache hit)", hits.Load())
	}

	// 主动失效后重新拉取新能力集合
	methodsVersion.Store(2)
	svc.InvalidateChannelCapabilityCache(ch.ID)
	list3, err := svc.GetAvailableChannels(paymentapp.AvailablePaymentChannelFilter{})
	if err != nil {
		t.Fatalf("GetAvailableChannels(3) error = %v", err)
	}
	methods3, _ := indexAvailableChannelsByID(t, list3)[ch.ID]["supported_methods"].([]paymentcontract.GatewayCapabilityMethod)
	if hits.Load() != 2 || len(methods3) != 1 || methods3[0].Method != "usdt-bep20" {
		t.Fatalf("after invalidation hits=%d methods=%#v, want hits=2 [usdt-bep20]", hits.Load(), methods3)
	}
}

func containsSubstr(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexString(s, sub) >= 0)
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

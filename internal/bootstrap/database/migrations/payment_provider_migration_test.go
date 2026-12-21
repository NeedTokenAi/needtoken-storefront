package migrations

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	orderstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	redemptiondomain "github.com/dujiao-next/internal/modules/redemption/domain"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func setupPaymentProviderRenameTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:payment_provider_rename_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	gormdb.DB = db
	if err := db.AutoMigrate(&paymentdomain.PaymentChannel{}, &paymentdomain.Payment{}, &settingsstore.SettingRecord{}); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	return db
}

func TestEnsurePaymentFeePolicyMigrationClassifiesHistoryAndIsIdempotent(t *testing.T) {
	db := setupPaymentProviderRenameTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	payments := []paymentdomain.Payment{
		{
			OrderID: 1, ProviderType: constants.PaymentProviderOfficial, ChannelType: constants.PaymentChannelTypeAlipay,
			InteractionMode: constants.PaymentInteractionRedirect, Amount: money.FromDecimal(decimal.NewFromInt(103)),
			FeeAmount: money.FromDecimal(decimal.NewFromInt(3)), Currency: "CNY", Status: constants.PaymentStatusSuccess,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			OrderID: 2, ProviderType: constants.PaymentProviderOfficial, ChannelType: constants.PaymentChannelTypeWechat,
			InteractionMode: constants.PaymentInteractionQR, Amount: money.FromDecimal(decimal.NewFromInt(100)),
			FeeAmount: money.FromDecimal(decimal.Zero), Currency: "CNY", Status: constants.PaymentStatusPending,
			CreatedAt: now, UpdatedAt: now,
		},
		{
			OrderID: 3, ProviderType: constants.PaymentProviderOfficial, ChannelType: constants.PaymentChannelTypeWechat,
			InteractionMode: constants.PaymentInteractionQR, Amount: money.FromDecimal(decimal.NewFromInt(100)),
			FeeAmount: money.FromDecimal(decimal.NewFromInt(3)), FeePolicy: constants.PaymentFeePolicyMerchantAbsorbed,
			Currency: "CNY", Status: constants.PaymentStatusPending, CreatedAt: now, UpdatedAt: now,
		},
	}
	if err := db.Create(&payments).Error; err != nil {
		t.Fatalf("seed historical payments failed: %v", err)
	}
	if err := ensurePaymentFeePolicyMigration(); err != nil {
		t.Fatalf("migrate payment fee policies failed: %v", err)
	}
	var migrated []paymentdomain.Payment
	if err := db.Order("id asc").Find(&migrated).Error; err != nil {
		t.Fatalf("load migrated payments failed: %v", err)
	}
	if migrated[0].FeePolicy != constants.PaymentFeePolicyLegacyCustomerSurcharge {
		t.Fatalf("fee-bearing history policy = %q", migrated[0].FeePolicy)
	}
	if migrated[1].FeePolicy != constants.PaymentFeePolicyNone {
		t.Fatalf("fee-free history policy = %q", migrated[1].FeePolicy)
	}
	if migrated[2].FeePolicy != constants.PaymentFeePolicyMerchantAbsorbed {
		t.Fatalf("explicit payment policy was overwritten = %q", migrated[2].FeePolicy)
	}

	migrated[0].FeePolicy = constants.PaymentFeePolicyMerchantAbsorbed
	if err := db.Save(&migrated[0]).Error; err != nil {
		t.Fatalf("update post-migration payment failed: %v", err)
	}
	if err := ensurePaymentFeePolicyMigration(); err != nil {
		t.Fatalf("second migration failed: %v", err)
	}
	var unchanged paymentdomain.Payment
	if err := db.First(&unchanged, migrated[0].ID).Error; err != nil {
		t.Fatalf("reload post-migration payment failed: %v", err)
	}
	if unchanged.FeePolicy != constants.PaymentFeePolicyMerchantAbsorbed {
		t.Fatalf("idempotency rewrote payment policy to %q", unchanged.FeePolicy)
	}
}

func TestEnsureOrderRefundPaymentFeeMigrationBackfillsManualRefundsOnce(t *testing.T) {
	dsn := fmt.Sprintf("file:order_refund_payment_fee_migration_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderRefundRecord{},
		&paymentdomain.Payment{},
		&settingsstore.SettingRecord{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db

	now := time.Now().UTC().Truncate(time.Second)
	order := &orderdomain.Order{
		OrderNo: "REFUND-FEE-MIGRATION-001", Status: constants.OrderStatusRefunded, Currency: "CNY",
		TotalAmount: money.FromDecimal(decimal.NewFromInt(100)), PaidAt: &now, CreatedAt: now, UpdatedAt: now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	if err := db.Create(&paymentdomain.Payment{
		OrderID: order.ID, ProviderType: constants.PaymentProviderOfficial,
		ChannelType: constants.PaymentChannelTypeAlipay, InteractionMode: constants.PaymentInteractionRedirect,
		Amount: money.FromDecimal(decimal.NewFromInt(100)), FeeAmount: money.FromDecimal(decimal.RequireFromString("3.00")), FeePolicy: constants.PaymentFeePolicyMerchantAbsorbed,
		Currency: "CNY", Status: constants.PaymentStatusSuccess, CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	manual := &orderdomain.OrderRefundRecord{
		OrderID: order.ID, Type: constants.OrderRefundTypeManual,
		Amount: money.FromDecimal(decimal.NewFromInt(50)), Currency: "CNY", CreatedAt: now, UpdatedAt: now,
	}
	wallet := &orderdomain.OrderRefundRecord{
		OrderID: order.ID, Type: constants.OrderRefundTypeWallet,
		Amount: money.FromDecimal(decimal.NewFromInt(50)), Currency: "CNY", CreatedAt: now.Add(time.Second), UpdatedAt: now.Add(time.Second),
	}
	if err := db.Create(manual).Error; err != nil {
		t.Fatalf("create manual refund failed: %v", err)
	}
	if err := db.Create(wallet).Error; err != nil {
		t.Fatalf("create wallet refund failed: %v", err)
	}

	if err := ensureOrderRefundPaymentFeeMigration(); err != nil {
		t.Fatalf("migrate refund payment fees failed: %v", err)
	}
	if err := db.First(manual, manual.ID).Error; err != nil {
		t.Fatalf("reload manual refund failed: %v", err)
	}
	if !manual.PaymentFeeRefunded || !manual.PaymentFeeRefundedAmount.Decimal.Equal(decimal.RequireFromString("1.50")) {
		t.Fatalf("manual refund was not backfilled: %+v", manual)
	}
	if err := db.First(wallet, wallet.ID).Error; err != nil {
		t.Fatalf("reload wallet refund failed: %v", err)
	}
	if wallet.PaymentFeeRefunded || !wallet.PaymentFeeRefundedAmount.Decimal.IsZero() {
		t.Fatalf("wallet refund should not be backfilled: %+v", wallet)
	}

	if err := db.Model(manual).Updates(map[string]interface{}{
		"payment_fee_refunded":        false,
		"payment_fee_refunded_amount": money.FromDecimal(decimal.Zero),
	}).Error; err != nil {
		t.Fatalf("correct migrated refund failed: %v", err)
	}
	if err := ensureOrderRefundPaymentFeeMigration(); err != nil {
		t.Fatalf("second migration failed: %v", err)
	}
	if err := db.First(manual, manual.ID).Error; err != nil {
		t.Fatalf("reload corrected refund failed: %v", err)
	}
	if manual.PaymentFeeRefunded || !manual.PaymentFeeRefundedAmount.Decimal.IsZero() {
		t.Fatalf("idempotent migration overwrote correction: %+v", manual)
	}
}

func TestEnsurePaymentProviderBepusdtRenameMigration_RenamesAndIsIdempotent(t *testing.T) {
	db := setupPaymentProviderRenameTestDB(t)

	// Seed: 两条 provider_type='epusdt'（旧 BEpusdt）+ 一条无关
	now := time.Now()
	if err := db.Create(&paymentdomain.PaymentChannel{
		Name: "old-bepusdt-1", ProviderType: "epusdt", ChannelType: "usdt-trc20",
		InteractionMode: "redirect", IsActive: true, ConfigJSON: jsonmap.JSON{},
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("seed channel 1 failed: %v", err)
	}
	if err := db.Create(&paymentdomain.PaymentChannel{
		Name: "old-bepusdt-2", ProviderType: "epusdt", ChannelType: "trx",
		InteractionMode: "redirect", IsActive: true, ConfigJSON: jsonmap.JSON{},
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("seed channel 2 failed: %v", err)
	}
	if err := db.Create(&paymentdomain.PaymentChannel{
		Name: "alipay", ProviderType: "official", ChannelType: "alipay",
		InteractionMode: "redirect", IsActive: true, ConfigJSON: jsonmap.JSON{},
		CreatedAt: now, UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("seed channel 3 failed: %v", err)
	}

	// First run: should rename
	if err := ensurePaymentProviderBepusdtRenameMigration(); err != nil {
		t.Fatalf("first migration failed: %v", err)
	}

	var renamed []paymentdomain.PaymentChannel
	if err := db.Where("provider_type = ?", "bepusdt").Find(&renamed).Error; err != nil {
		t.Fatalf("query bepusdt failed: %v", err)
	}
	if len(renamed) != 2 {
		t.Fatalf("expected 2 bepusdt channels after migration, got %d", len(renamed))
	}

	var stillEpusdt int64
	if err := db.Model(&paymentdomain.PaymentChannel{}).Where("provider_type = ?", "epusdt").Count(&stillEpusdt).Error; err != nil {
		t.Fatalf("count epusdt failed: %v", err)
	}
	if stillEpusdt != 0 {
		t.Fatalf("expected 0 epusdt channels after migration, got %d", stillEpusdt)
	}

	// Marker should be written
	var marker settingsstore.SettingRecord
	if err := db.First(&marker, "key = ?", "migration/payment_provider_bepusdt_rename_v1").Error; err != nil {
		t.Fatalf("expected marker after migration: %v", err)
	}
	if !migrationDone(marker.ValueJSON) {
		t.Fatalf("marker should have done=true, got %v", marker.ValueJSON)
	}

	// Now seed a NEW real epusdt channel (post-migration scenario)
	if err := db.Create(&paymentdomain.PaymentChannel{
		Name: "real-epusdt", ProviderType: "epusdt", ChannelType: "usdt-trc20",
		InteractionMode: "redirect", IsActive: true, ConfigJSON: jsonmap.JSON{},
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}).Error; err != nil {
		t.Fatalf("seed real epusdt failed: %v", err)
	}

	// Second run: marker hits, should be a no-op for the new real epusdt
	if err := ensurePaymentProviderBepusdtRenameMigration(); err != nil {
		t.Fatalf("second migration failed: %v", err)
	}

	var realEpusdtCount int64
	if err := db.Model(&paymentdomain.PaymentChannel{}).Where("name = ? AND provider_type = ?", "real-epusdt", "epusdt").Count(&realEpusdtCount).Error; err != nil {
		t.Fatalf("count real epusdt failed: %v", err)
	}
	if realEpusdtCount != 1 {
		t.Fatalf("idempotency broken: real epusdt should still be provider_type='epusdt', count=%d", realEpusdtCount)
	}

	// And bepusdt count should still be 2 (not 3, the new real epusdt didn't get migrated)
	var bepusdtCount int64
	if err := db.Model(&paymentdomain.PaymentChannel{}).Where("provider_type = ?", "bepusdt").Count(&bepusdtCount).Error; err != nil {
		t.Fatalf("count bepusdt failed: %v", err)
	}
	if bepusdtCount != 2 {
		t.Fatalf("idempotency broken: bepusdt count expected 2, got %d", bepusdtCount)
	}
}

func TestEnsurePaymentChannelBepusdtConfigMigration_NormalizesLegacyChannels(t *testing.T) {
	db := setupPaymentProviderRenameTestDB(t)
	tests := []struct {
		name        string
		channelType string
		tradeType   string
	}{
		{name: "legacy-usdt", channelType: "usdt", tradeType: "usdt.trc20"},
		{name: "legacy-usdt-trc20", channelType: "usdt-trc20", tradeType: "usdt.trc20"},
		{name: "legacy-usdc-trc20", channelType: "usdc-trc20", tradeType: "usdt.trc20"},
		{name: "legacy-trx", channelType: "trx", tradeType: "usdt.trc20"},
	}
	for _, tc := range tests {
		if err := db.Create(&paymentdomain.PaymentChannel{
			Name: tc.name, ProviderType: "bepusdt", ChannelType: tc.channelType,
			InteractionMode: "redirect", IsActive: true, ConfigJSON: jsonmap.JSON{"gateway_url": "https://bepusdt.example.com"},
		}).Error; err != nil {
			t.Fatalf("seed %s failed: %v", tc.name, err)
		}
	}
	if err := db.Create(&paymentdomain.PaymentChannel{
		Name: "explicit", ProviderType: "bepusdt", ChannelType: "usdt-trc20",
		InteractionMode: "redirect", IsActive: true, ConfigJSON: jsonmap.JSON{"trade_type": "usdt.arbitrum"},
	}).Error; err != nil {
		t.Fatalf("seed explicit failed: %v", err)
	}
	if err := db.Create(&paymentdomain.PaymentChannel{
		Name: "unknown", ProviderType: "bepusdt", ChannelType: "future-coin",
		InteractionMode: "redirect", IsActive: true, ConfigJSON: jsonmap.JSON{},
	}).Error; err != nil {
		t.Fatalf("seed unknown failed: %v", err)
	}

	if err := ensurePaymentChannelBepusdtConfigMigration(); err != nil {
		t.Fatalf("migration failed: %v", err)
	}
	for _, tc := range tests {
		var channel paymentdomain.PaymentChannel
		if err := db.First(&channel, "name = ?", tc.name).Error; err != nil {
			t.Fatalf("load %s failed: %v", tc.name, err)
		}
		if channel.ChannelType != "bepusdt" {
			t.Fatalf("%s channel_type = %q, want bepusdt", tc.name, channel.ChannelType)
		}
		if got := channel.ConfigJSON["trade_type"]; got != tc.tradeType {
			t.Fatalf("%s trade_type = %v, want %s", tc.name, got, tc.tradeType)
		}
		if got := channel.ConfigJSON["order_mode"]; got != "transaction" {
			t.Fatalf("%s order_mode = %v, want transaction", tc.name, got)
		}
	}

	var explicit paymentdomain.PaymentChannel
	if err := db.First(&explicit, "name = ?", "explicit").Error; err != nil {
		t.Fatalf("load explicit failed: %v", err)
	}
	if got := explicit.ConfigJSON["trade_type"]; got != "usdt.arbitrum" {
		t.Fatalf("explicit trade_type changed to %v", got)
	}
	if explicit.ChannelType != "bepusdt" {
		t.Fatalf("explicit channel_type = %q, want bepusdt", explicit.ChannelType)
	}
	if got := explicit.ConfigJSON["order_mode"]; got != "transaction" {
		t.Fatalf("explicit order_mode = %v, want transaction", got)
	}
	var unknown paymentdomain.PaymentChannel
	if err := db.First(&unknown, "name = ?", "unknown").Error; err != nil {
		t.Fatalf("load unknown failed: %v", err)
	}
	if unknown.ChannelType != "future-coin" || len(unknown.ConfigJSON) != 0 {
		t.Fatalf("unknown channel should stay unchanged: channel_type=%q config=%v", unknown.ChannelType, unknown.ConfigJSON)
	}

	if err := ensurePaymentChannelBepusdtConfigMigration(); err != nil {
		t.Fatalf("second migration should be idempotent: %v", err)
	}
	var marker settingsstore.SettingRecord
	if err := db.First(&marker, "key = ?", paymentChannelBepusdtConfigMigrationSettingKey).Error; err != nil {
		t.Fatalf("load marker failed: %v", err)
	}
	if !migrationDone(marker.ValueJSON) || marker.ValueJSON["migrated_count"] != float64(len(tests)+1) {
		t.Fatalf("unexpected marker: %v", marker.ValueJSON)
	}
}

// legacyOrderBeforeDeviceMeta 模拟升级前缺少 user_agent / client_fingerprint 列的旧版本 orders 表结构。
type legacyOrderBeforeDeviceMeta struct {
	ID          uint         `gorm:"primarykey"`
	OrderNo     string       `gorm:"uniqueIndex;not null"`
	UserID      uint         `gorm:"index;not null"`
	GuestEmail  string       `gorm:"index"`
	Status      string       `gorm:"index;not null"`
	Currency    string       `gorm:"not null"`
	TotalAmount money.Amount `gorm:"type:decimal(20,2);not null;default:0"`
	ClientIP    string       `gorm:"type:varchar(64)"`
	CreatedAt   time.Time    `gorm:"index"`
	UpdatedAt   time.Time    `gorm:"index"`
	DeletedAt   *time.Time   `gorm:"index"`
}

func (legacyOrderBeforeDeviceMeta) TableName() string { return "orders" }

func verifyOrderDeviceMetaFreshAndUpgrade(t *testing.T, driver string, openDB func(label string) *gorm.DB) {
	t.Helper()

	// 1. Fresh DB: full AutoMigrate twice for idempotency
	freshDB := openDB("fresh")
	gormdb.DB = freshDB
	if err := AutoMigrate(); err != nil {
		t.Fatalf("fresh AutoMigrate #1 failed: %v", err)
	}
	if err := AutoMigrate(); err != nil {
		t.Fatalf("fresh AutoMigrate #2 failed: %v", err)
	}
	if !freshDB.Migrator().HasColumn(&orderdomain.Order{}, "user_agent") ||
		!freshDB.Migrator().HasColumn(&orderdomain.Order{}, "client_fingerprint") {
		t.Fatalf("fresh DB missing user_agent or client_fingerprint columns")
	}
	now := time.Now().UTC().Truncate(time.Second)
	freshOrder := orderdomain.Order{
		OrderNo:           "DJ-FRESH-META-001",
		UserID:            1,
		Status:            constants.OrderStatusPendingPayment,
		Currency:          "CNY",
		TotalAmount:       money.FromDecimal(decimal.NewFromInt(88)),
		OnlinePaidAmount:  money.FromDecimal(decimal.NewFromInt(88)),
		ClientIP:          "203.0.113.10",
		UserAgent:         "Mozilla/5.0 TestBrowser/1.0",
		ClientFingerprint: "fp_0123456789abcdef0123456789abcdef",
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := freshDB.Create(&freshOrder).Error; err != nil {
		t.Fatalf("create fresh order failed: %v", err)
	}
	var reloaded orderdomain.Order
	if err := freshDB.First(&reloaded, "order_no = ?", freshOrder.OrderNo).Error; err != nil {
		t.Fatalf("reload fresh order failed: %v", err)
	}
	if reloaded.UserAgent != freshOrder.UserAgent || reloaded.ClientFingerprint != freshOrder.ClientFingerprint {
		t.Fatalf("fresh order device meta mismatch: got ua=%q fp=%q", reloaded.UserAgent, reloaded.ClientFingerprint)
	}
	// Verify cross-DB ListAdmin multi-dimensional filters execute cleanly on both SQLite and PostgreSQL
	oStore := orderstore.New(freshDB, driver)
	if rows, total, err := oStore.ListAdmin(ordercontract.ListFilter{
		Page:            1,
		PageSize:        20,
		Keyword:         "fp_0123456789",
		BuyerType:       "member",
		ClientIP:        "203.0.113",
		CategoryID:      0,
		FulfillmentType: "",
		PaymentChannel:  "",
		ExceptionOnly:   false,
	}); err != nil || total != 1 || len(rows) != 1 {
		t.Fatalf("ListAdmin keyword/member/clientIP filter failed on %s: total=%d rows=%d err=%v", driver, total, len(rows), err)
	}
	if _, _, err := oStore.ListAdmin(ordercontract.ListFilter{
		Page:            1,
		PageSize:        20,
		CategoryID:      999,
		FulfillmentType: constants.FulfillmentTypeManual,
		PaymentChannel:  "stripe",
		ExceptionOnly:   true,
	}); err != nil {
		t.Fatalf("ListAdmin exception/category/channel SQL failed on %s: %v", driver, err)
	}

	// 2. Upgrade from legacy schema without user_agent/client_fingerprint, preserving existing rows and uniqueness
	upgradeDB := openDB("upgrade")
	gormdb.DB = upgradeDB
	if err := upgradeDB.AutoMigrate(&legacyOrderBeforeDeviceMeta{}); err != nil {
		t.Fatalf("seed legacy orders table failed: %v", err)
	}
	if upgradeDB.Migrator().HasColumn(&orderdomain.Order{}, "user_agent") {
		t.Fatalf("legacy orders table unexpectedly already had user_agent")
	}
	legacy := legacyOrderBeforeDeviceMeta{
		OrderNo:     "DJ-LEGACY-001",
		UserID:      2,
		Status:      constants.OrderStatusPaid,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.NewFromInt(55)),
		ClientIP:    "198.51.100.22",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := upgradeDB.Create(&legacy).Error; err != nil {
		t.Fatalf("insert legacy order failed: %v", err)
	}
	if err := AutoMigrate(); err != nil {
		t.Fatalf("upgrade AutoMigrate #1 failed: %v", err)
	}
	if err := AutoMigrate(); err != nil {
		t.Fatalf("upgrade AutoMigrate #2 failed: %v", err)
	}
	var upgraded orderdomain.Order
	if err := upgradeDB.First(&upgraded, "order_no = ?", legacy.OrderNo).Error; err != nil {
		t.Fatalf("reload legacy order after upgrade failed: %v", err)
	}
	if upgraded.TotalAmount.String() != "55.00" || upgraded.ClientIP != "198.51.100.22" || upgraded.UserAgent != "" || upgraded.ClientFingerprint != "" {
		t.Fatalf("upgraded legacy order corrupted: %+v", upgraded)
	}
	// Unique index on order_no must stay enforced
	dup := orderdomain.Order{
		OrderNo:     legacy.OrderNo,
		UserID:      3,
		Status:      constants.OrderStatusPendingPayment,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.NewFromInt(10)),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := upgradeDB.Create(&dup).Error; err == nil {
		t.Fatalf("expected unique constraint error on duplicate order_no after upgrade")
	}
}

func TestOrderDeviceMetaMigrationSQLite(t *testing.T) {
	prev := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prev })
	verifyOrderDeviceMetaFreshAndUpgrade(t, "sqlite", func(label string) *gorm.DB {
		dsn := fmt.Sprintf("file:order_device_meta_%s_%d?mode=memory&cache=shared", label, time.Now().UnixNano())
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatalf("open sqlite %s: %v", label, err)
		}
		return db
	})
}

func TestOrderDeviceMetaMigrationPostgres(t *testing.T) {
	baseDSN := strings.TrimSpace(os.Getenv("NEEDTOKEN_STOREFRONT_TEST_POSTGRES_DSN"))
	if baseDSN == "" {
		baseDSN = strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN"))
	}
	if baseDSN == "" {
		t.Skip("NEEDTOKEN_STOREFRONT_TEST_POSTGRES_DSN / TEST_POSTGRES_DSN not set")
	}
	prev := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prev })
	verifyOrderDeviceMetaFreshAndUpgrade(t, "postgres", func(label string) *gorm.DB {
		schema := fmt.Sprintf("nt_order_meta_%s_%d", label, time.Now().UnixNano())
		adminDB, err := gorm.Open(postgres.Open(baseDSN), &gorm.Config{})
		if err != nil {
			t.Fatalf("open postgres admin: %v", err)
		}
		if err := adminDB.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatalf("create schema %s: %v", schema, err)
		}
		t.Cleanup(func() {
			_ = adminDB.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
		})
		sep := "?"
		if strings.Contains(baseDSN, "?") {
			sep = "&"
		}
		scopedDSN := baseDSN + sep + "search_path=" + schema
		db, err := gorm.Open(postgres.Open(scopedDSN), &gorm.Config{})
		if err != nil {
			t.Fatalf("open postgres schema %s: %v", schema, err)
		}
		return db
	})
}

// legacyProductMappingModel 模拟升级前的旧 schema：local_product_id 带全表无条件 uniqueIndex。
type legacyProductMappingModel struct {
	ID                      uint   `gorm:"primarykey"`
	ConnectionID            uint   `gorm:"index;not null"`
	LocalProductID          uint   `gorm:"uniqueIndex;not null"`
	UpstreamProductID       uint   `gorm:"not null"`
	UpstreamCategoryID      uint   `gorm:"not null;default:0"`
	UpstreamFulfillmentType string `gorm:"type:varchar(20);not null;default:'manual'"`
	UpstreamStatus          string `gorm:"type:varchar(16);not null;default:'active';index"`
	IsActive                bool   `gorm:"not null;default:true"`
	LastSyncedAt            *time.Time
	CreatedAt               time.Time  `gorm:"index"`
	UpdatedAt               time.Time  `gorm:"index"`
	DeletedAt               *time.Time `gorm:"index"`
}

func (legacyProductMappingModel) TableName() string {
	return "product_mappings"
}

func seedProductMappingMigrationParentRows(t *testing.T, db *gorm.DB, slug string) (connID uint, prodID uint) {
	t.Helper()
	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&siteconnectiondomain.Connection{},
	); err != nil {
		t.Fatalf("migrate parent tables: %v", err)
	}
	cat := &categorydomain.Category{
		Slug:     slug + "-cat",
		NameJSON: jsonmap.JSON{"zh-CN": "测试分类"},
		IsActive: true,
	}
	if err := db.Create(cat).Error; err != nil {
		t.Fatalf("seed category: %v", err)
	}
	prod := &productdomain.Product{
		CategoryID:      cat.ID,
		Slug:            slug + "-prod",
		TitleJSON:       jsonmap.JSON{"zh-CN": "测试商品"},
		PriceAmount:     money.FromDecimal(decimal.NewFromInt(10)),
		PurchaseType:    constants.ProductPurchaseMember,
		FulfillmentType: constants.FulfillmentTypeManual,
		IsActive:        true,
	}
	if err := db.Create(prod).Error; err != nil {
		t.Fatalf("seed product: %v", err)
	}
	conn := &siteconnectiondomain.Connection{
		Name:      slug + "-conn",
		BaseURL:   "https://glue.example.test",
		ApiKey:    "k",
		ApiSecret: "s",
		Protocol:  constants.ConnectionProtocolDujiaoNext,
		Status:    constants.ConnectionStatusActive,
	}
	if err := db.Create(conn).Error; err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	return conn.ID, prod.ID
}

func verifyProductMappingActiveUniqueIndexMigration(t *testing.T, dialect string, openDB func(label string) *gorm.DB) {
	t.Helper()

	t.Run(dialect+"_upgrade_from_legacy_unique_index", func(t *testing.T) {
		db := openDB("upgrade")
		connID, prodID := seedProductMappingMigrationParentRows(t, db, "upgrade")
		if err := db.AutoMigrate(&legacyProductMappingModel{}); err != nil {
			t.Fatalf("migrate legacy schema: %v", err)
		}
		deletedAt := time.Now().UTC()
		if err := db.Create(&legacyProductMappingModel{
			ConnectionID:      connID,
			LocalProductID:    prodID,
			UpstreamProductID: 1001,
			UpstreamStatus:    mappingdomain.UpstreamStatusActive,
			IsActive:          true,
			DeletedAt:         &deletedAt,
		}).Error; err != nil {
			t.Fatalf("seed soft-deleted legacy mapping: %v", err)
		}
		if err := db.Create(&mappingdomain.Mapping{
			ConnectionID:      connID,
			LocalProductID:    prodID,
			UpstreamProductID: 1002,
			UpstreamStatus:    mappingdomain.UpstreamStatusActive,
			IsActive:          true,
		}).Error; err == nil {
			t.Fatalf("expected legacy unique index to reject duplicate local_product_id before migration")
		}

		gormdb.DB = db
		if err := db.AutoMigrate(&mappingdomain.Mapping{}); err != nil {
			t.Fatalf("auto migrate new mapping model: %v", err)
		}
		if err := ensureProductMappingActiveUniqueIndex(); err != nil {
			t.Fatalf("ensureProductMappingActiveUniqueIndex first run: %v", err)
		}
		if err := ensureProductMappingActiveUniqueIndex(); err != nil {
			t.Fatalf("ensureProductMappingActiveUniqueIndex idempotent rerun: %v", err)
		}
		if db.Migrator().HasIndex(&mappingdomain.Mapping{}, legacyProductMappingLocalProductUniqueIndex) {
			t.Fatalf("legacy unique index %s must be removed", legacyProductMappingLocalProductUniqueIndex)
		}

		if err := db.Create(&mappingdomain.Mapping{
			ConnectionID:      connID,
			LocalProductID:    prodID,
			UpstreamProductID: 1002,
			UpstreamStatus:    mappingdomain.UpstreamStatusActive,
			IsActive:          true,
		}).Error; err != nil {
			t.Fatalf("expected insert after soft-delete to succeed post-migration: %v", err)
		}
		if err := db.Create(&mappingdomain.Mapping{
			ConnectionID:      connID,
			LocalProductID:    prodID,
			UpstreamProductID: 1003,
			UpstreamStatus:    mappingdomain.UpstreamStatusActive,
			IsActive:          true,
		}).Error; err == nil {
			t.Fatalf("expected active partial unique index to block second active row for same local_product_id")
		}
	})

	t.Run(dialect+"_fresh_install", func(t *testing.T) {
		db := openDB("fresh")
		connID, prodID := seedProductMappingMigrationParentRows(t, db, "fresh")
		gormdb.DB = db
		if err := db.AutoMigrate(&mappingdomain.Mapping{}); err != nil {
			t.Fatalf("fresh auto migrate: %v", err)
		}
		if err := ensureProductMappingActiveUniqueIndex(); err != nil {
			t.Fatalf("ensureProductMappingActiveUniqueIndex on fresh db: %v", err)
		}
		deletedAt := time.Now().UTC()
		if err := db.Create(&mappingdomain.Mapping{
			ConnectionID:      connID,
			LocalProductID:    prodID,
			UpstreamProductID: 2001,
			UpstreamStatus:    mappingdomain.UpstreamStatusActive,
			IsActive:          true,
			DeletedAt:         &deletedAt,
		}).Error; err != nil {
			t.Fatalf("seed soft-deleted mapping: %v", err)
		}
		if err := db.Create(&mappingdomain.Mapping{
			ConnectionID:      connID,
			LocalProductID:    prodID,
			UpstreamProductID: 2002,
			UpstreamStatus:    mappingdomain.UpstreamStatusActive,
			IsActive:          true,
		}).Error; err != nil {
			t.Fatalf("fresh install must allow re-creating mapping after soft delete: %v", err)
		}
		if err := db.Create(&mappingdomain.Mapping{
			ConnectionID:      connID,
			LocalProductID:    prodID,
			UpstreamProductID: 2003,
			UpstreamStatus:    mappingdomain.UpstreamStatusActive,
			IsActive:          true,
		}).Error; err == nil {
			t.Fatalf("fresh install must block duplicate active local_product_id")
		}
	})
}

func TestProductMappingActiveUniqueIndexMigrationSQLite(t *testing.T) {
	prev := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prev })
	verifyProductMappingActiveUniqueIndexMigration(t, "sqlite", func(label string) *gorm.DB {
		dsn := fmt.Sprintf("file:pm_unique_idx_%s_%d?mode=memory&cache=shared", label, time.Now().UnixNano())
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatalf("open sqlite %s: %v", label, err)
		}
		return db
	})
}

func TestProductMappingActiveUniqueIndexMigrationPostgres(t *testing.T) {
	baseDSN := strings.TrimSpace(os.Getenv("NEEDTOKEN_STOREFRONT_TEST_POSTGRES_DSN"))
	if baseDSN == "" {
		baseDSN = strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN"))
	}
	if baseDSN == "" {
		t.Skip("NEEDTOKEN_STOREFRONT_TEST_POSTGRES_DSN / TEST_POSTGRES_DSN not set")
	}
	prev := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prev })
	verifyProductMappingActiveUniqueIndexMigration(t, "postgres", func(label string) *gorm.DB {
		schema := fmt.Sprintf("nt_pm_idx_%s_%d", label, time.Now().UnixNano())
		adminDB, err := gorm.Open(postgres.Open(baseDSN), &gorm.Config{})
		if err != nil {
			t.Fatalf("open postgres admin: %v", err)
		}
		if err := adminDB.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatalf("create schema %s: %v", schema, err)
		}
		t.Cleanup(func() {
			_ = adminDB.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
		})
		sep := "?"
		if strings.Contains(baseDSN, "?") {
			sep = "&"
		}
		scopedDSN := baseDSN + sep + "search_path=" + schema
		db, err := gorm.Open(postgres.Open(scopedDSN), &gorm.Config{})
		if err != nil {
			t.Fatalf("open postgres schema %s: %v", schema, err)
		}
		return db
	})
}

func verifyRedemptionTablesMigration(t *testing.T, driver string, openDB func(label string) *gorm.DB) {
	t.Helper()

	verifyNullUniqueAndConstraints := func(t *testing.T, db *gorm.DB, prefix string) {
		t.Helper()
		if !db.Migrator().HasTable(&redemptiondomain.RedemptionBatch{}) || !db.Migrator().HasTable(&redemptiondomain.RedemptionVoucher{}) {
			t.Fatalf("%s: missing redemption_batches or redemption_vouchers table", driver)
		}
		now := time.Now().UTC().Truncate(time.Second)
		batch := &redemptiondomain.RedemptionBatch{
			BatchNo:            prefix + "-BATCH-001",
			Name:               "Migration Verify Batch",
			ProductID:          10,
			SKUID:              20,
			Quantity:           2,
			FaceValueSnapshot:  money.FromDecimal(decimal.RequireFromString("158.00")),
			Currency:           "CNY",
			PaymentEnvironment: "live",
			ChannelTag:         "xiaohongshu",
			CreatedBy:          "ops@test",
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := db.Create(batch).Error; err != nil {
			t.Fatalf("%s: insert redemption batch failed: %v", driver, err)
		}

		// SQLite & PostgreSQL 必须同时允许多个 redeem_idempotency_key=NULL 且 order_id=NULL 的未核销卡密共存
		v1 := &redemptiondomain.RedemptionVoucher{
			BatchID:            batch.ID,
			BatchNo:            batch.BatchNo,
			CodeHash:           redemptiondomain.HashCode("NTCD-2222-3333-4444"),
			CodeMasked:         "NTCD-2222-****-4444",
			ProductID:          10,
			SKUID:              20,
			PaymentEnvironment: "live",
			Status:             redemptiondomain.VoucherStatusUnused,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		v2 := &redemptiondomain.RedemptionVoucher{
			BatchID:            batch.ID,
			BatchNo:            batch.BatchNo,
			CodeHash:           redemptiondomain.HashCode("NTCD-5555-6666-7777"),
			CodeMasked:         "NTCD-5555-****-7777",
			ProductID:          10,
			SKUID:              20,
			PaymentEnvironment: "live",
			Status:             redemptiondomain.VoucherStatusUnused,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := db.Create(v1).Error; err != nil {
			t.Fatalf("%s: insert voucher 1 with NULL nullable unique columns failed: %v", driver, err)
		}
		if err := db.Create(v2).Error; err != nil {
			t.Fatalf("%s: insert voucher 2 with NULL nullable unique columns failed: %v", driver, err)
		}

		// 重复 code_hash 必须触发唯一约束错误
		dupHash := &redemptiondomain.RedemptionVoucher{
			BatchID:            batch.ID,
			BatchNo:            batch.BatchNo,
			CodeHash:           v1.CodeHash,
			CodeMasked:         v1.CodeMasked,
			ProductID:          10,
			SKUID:              20,
			PaymentEnvironment: "live",
			Status:             redemptiondomain.VoucherStatusUnused,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := db.Create(dupHash).Error; err == nil {
			t.Fatalf("%s: expected unique constraint error on duplicate code_hash", driver)
		}

		// 非空 redeem_idempotency_key 必须唯一
		idemKey := prefix + "-idem-1"
		orderID := uint(9001)
		if err := db.Model(&redemptiondomain.RedemptionVoucher{}).Where("id = ?", v1.ID).Updates(map[string]interface{}{
			"redeem_idempotency_key": idemKey,
			"order_id":               orderID,
			"order_no":               "DJ-MIG-001",
			"status":                 redemptiondomain.VoucherStatusRedeemed,
		}).Error; err != nil {
			t.Fatalf("%s: update v1 with idem key & order_id failed: %v", driver, err)
		}
		if err := db.Model(&redemptiondomain.RedemptionVoucher{}).Where("id = ?", v2.ID).Update("redeem_idempotency_key", idemKey).Error; err == nil {
			t.Fatalf("%s: expected unique constraint error on duplicate non-null redeem_idempotency_key", driver)
		}
		if err := db.Model(&redemptiondomain.RedemptionVoucher{}).Where("id = ?", v2.ID).Update("order_id", orderID).Error; err == nil {
			t.Fatalf("%s: expected unique constraint error on duplicate non-null order_id", driver)
		}
	}

	t.Run(driver+"_fresh_install", func(t *testing.T) {
		db := openDB("fresh")
		gormdb.DB = db
		if err := AutoMigrate(); err != nil {
			t.Fatalf("fresh AutoMigrate #1 failed: %v", err)
		}
		if err := AutoMigrate(); err != nil {
			t.Fatalf("fresh AutoMigrate #2 failed: %v", err)
		}
		verifyNullUniqueAndConstraints(t, db, "FRESH")
	})

	t.Run(driver+"_upgrade_from_pre_redemption_schema", func(t *testing.T) {
		db := openDB("upgrade")
		gormdb.DB = db
		// 模拟旧库：先迁移不含 redemption 两表的存量核心表并写入存量数据
		if err := db.AutoMigrate(
			&categorydomain.Category{},
			&productdomain.Product{},
			&productdomain.ProductSKU{},
			&orderdomain.Order{},
			&paymentdomain.Payment{},
			&settingsstore.SettingRecord{},
		); err != nil {
			t.Fatalf("seed pre-redemption schema failed: %v", err)
		}
		if db.Migrator().HasTable(&redemptiondomain.RedemptionBatch{}) || db.Migrator().HasTable(&redemptiondomain.RedemptionVoucher{}) {
			t.Fatalf("pre-redemption schema unexpectedly has redemption tables")
		}
		now := time.Now().UTC().Truncate(time.Second)
		existingOrder := &orderdomain.Order{
			OrderNo:     "DJ-PRE-REDEMPTION-001",
			UserID:      1,
			Status:      constants.OrderStatusPaid,
			Currency:    "CNY",
			TotalAmount: money.FromDecimal(decimal.NewFromInt(99)),
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := db.Create(existingOrder).Error; err != nil {
			t.Fatalf("seed existing order failed: %v", err)
		}

		// 连续执行两次全量 AutoMigrate，确保增量建表幂等且存量数据无损
		if err := AutoMigrate(); err != nil {
			t.Fatalf("upgrade AutoMigrate #1 failed: %v", err)
		}
		if err := AutoMigrate(); err != nil {
			t.Fatalf("upgrade AutoMigrate #2 failed: %v", err)
		}
		var reloadedOrder orderdomain.Order
		if err := db.First(&reloadedOrder, "order_no = ?", existingOrder.OrderNo).Error; err != nil {
			t.Fatalf("existing order lost after upgrade: %v", err)
		}
		verifyNullUniqueAndConstraints(t, db, "UPG")
	})
}

func TestRedemptionTablesMigrationSQLite(t *testing.T) {
	prev := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prev })
	verifyRedemptionTablesMigration(t, "sqlite", func(label string) *gorm.DB {
		dsn := fmt.Sprintf("file:redemption_tables_%s_%d?mode=memory&cache=shared", label, time.Now().UnixNano())
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatalf("open sqlite %s: %v", label, err)
		}
		return db
	})
}

func TestRedemptionTablesMigrationPostgres(t *testing.T) {
	baseDSN := strings.TrimSpace(os.Getenv("NEEDTOKEN_STOREFRONT_TEST_POSTGRES_DSN"))
	if baseDSN == "" {
		baseDSN = strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN"))
	}
	if baseDSN == "" {
		t.Skip("NEEDTOKEN_STOREFRONT_TEST_POSTGRES_DSN / TEST_POSTGRES_DSN not set")
	}
	prev := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prev })
	verifyRedemptionTablesMigration(t, "postgres", func(label string) *gorm.DB {
		schema := fmt.Sprintf("nt_redemption_%s_%d", label, time.Now().UnixNano())
		adminDB, err := gorm.Open(postgres.Open(baseDSN), &gorm.Config{})
		if err != nil {
			t.Fatalf("open postgres admin: %v", err)
		}
		if err := adminDB.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatalf("create schema %s: %v", schema, err)
		}
		t.Cleanup(func() {
			_ = adminDB.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
		})
		sep := "?"
		if strings.Contains(baseDSN, "?") {
			sep = "&"
		}
		scopedDSN := baseDSN + sep + "search_path=" + schema
		db, err := gorm.Open(postgres.Open(scopedDSN), &gorm.Config{})
		if err != nil {
			t.Fatalf("open postgres schema %s: %v", schema, err)
		}
		return db
	})
}

type legacyPreRegionDiscountProduct struct {
	ID              uint         `gorm:"primarykey"`
	CategoryID      uint         `gorm:"not null;index"`
	Slug            string       `gorm:"uniqueIndex;not null"`
	TitleJSON       jsonmap.JSON `gorm:"type:json;not null"`
	PriceAmount     money.Amount `gorm:"type:decimal(20,2);not null;default:0"`
	PurchaseType    string       `gorm:"type:varchar(20);not null;default:'member'"`
	FulfillmentType string       `gorm:"type:varchar(20);not null;default:'manual'"`
	IsActive        bool         `gorm:"default:false;index"`
	CreatedAt       time.Time    `gorm:"index"`
	UpdatedAt       time.Time
	DeletedAt       *time.Time `gorm:"index"`
}

func (legacyPreRegionDiscountProduct) TableName() string { return "products" }

type legacyPreRegionDiscountOrder struct {
	ID             uint         `gorm:"primarykey"`
	OrderNo        string       `gorm:"uniqueIndex;not null"`
	UserID         uint         `gorm:"index;not null"`
	Status         string       `gorm:"index;not null"`
	Currency       string       `gorm:"not null"`
	OriginalAmount money.Amount `gorm:"type:decimal(20,2);not null;default:0"`
	TotalAmount    money.Amount `gorm:"type:decimal(20,2);not null;default:0"`
	CreatedAt      time.Time    `gorm:"index"`
	UpdatedAt      time.Time
	DeletedAt      *time.Time `gorm:"index"`
}

func (legacyPreRegionDiscountOrder) TableName() string { return "orders" }

type legacyPreRegionDiscountOrderItem struct {
	ID              uint         `gorm:"primarykey"`
	OrderID         uint         `gorm:"index;not null"`
	ProductID       uint         `gorm:"index;not null"`
	SKUID           uint         `gorm:"column:sku_id;index;not null;default:0"`
	TitleJSON       jsonmap.JSON `gorm:"type:json;not null"`
	UnitPrice       money.Amount `gorm:"type:decimal(20,2);not null;default:0"`
	Quantity        int          `gorm:"not null"`
	TotalPrice      money.Amount `gorm:"type:decimal(20,2);not null;default:0"`
	FulfillmentType string       `gorm:"not null"`
	CreatedAt       time.Time    `gorm:"index"`
	UpdatedAt       time.Time    `gorm:"index"`
	DeletedAt       *time.Time   `gorm:"index"`
}

func (legacyPreRegionDiscountOrderItem) TableName() string { return "order_items" }

func verifyRegionDiscountsAdditiveMigration(t *testing.T, driver string, openDB func(label string) *gorm.DB) {
	t.Helper()

	verifyColumnsAndRoundTrip := func(t *testing.T, db *gorm.DB, prefix string) {
		t.Helper()
		if !db.Migrator().HasColumn(&productdomain.Product{}, "region_discounts_json") {
			t.Fatalf("%s: products.region_discounts_json column missing", driver)
		}
		if !db.Migrator().HasColumn(&orderdomain.Order{}, "region_discount_amount") {
			t.Fatalf("%s: orders.region_discount_amount column missing", driver)
		}
		if !db.Migrator().HasColumn(&orderdomain.OrderItem{}, "region_code") {
			t.Fatalf("%s: order_items.region_code column missing", driver)
		}
		if !db.Migrator().HasColumn(&orderdomain.OrderItem{}, "region_discount") {
			t.Fatalf("%s: order_items.region_discount column missing", driver)
		}

		now := time.Now().UTC().Truncate(time.Second)
		normalizedCfg, err := productdomain.NormalizeRegionDiscounts(jsonmap.JSON{
			"mode":               "optional",
			"default_region":     "CL",
			"allow_coupon_stack": false,
			"options": []interface{}{
				map[string]interface{}{
					"region_code":     "CL",
					"label":           map[string]interface{}{"zh-CN": "智利区", "zh-TW": "智利區", "en-US": "Chile"},
					"discount_type":   "fixed",
					"discount_amount": "50.00",
					"enabled":         true,
					"sort_order":      1,
				},
			},
		}, decimal.RequireFromString("150.00"))
		if err != nil {
			t.Fatalf("%s: NormalizeRegionDiscounts failed: %v", driver, err)
		}

		prod := &productdomain.Product{
			CategoryID:          1,
			Slug:                strings.ToLower(prefix) + "-region-prod",
			TitleJSON:           jsonmap.JSON{"zh-CN": "Gemini 代充"},
			PriceAmount:         money.FromDecimal(decimal.RequireFromString("150.00")),
			RegionDiscountsJSON: normalizedCfg,
			PurchaseType:        constants.ProductPurchaseMember,
			FulfillmentType:     constants.FulfillmentTypeManual,
			IsActive:            true,
			CreatedAt:           now,
			UpdatedAt:           now,
		}
		if err := db.Create(prod).Error; err != nil {
			t.Fatalf("%s: create product with region_discounts_json failed: %v", driver, err)
		}

		var reloadedProd productdomain.Product
		if err := db.First(&reloadedProd, prod.ID).Error; err != nil {
			t.Fatalf("%s: reload product failed: %v", driver, err)
		}
		parsedCfg, err := productdomain.ParseRegionDiscounts(reloadedProd.RegionDiscountsJSON)
		if err != nil || parsedCfg == nil || len(parsedCfg.Options) != 1 || parsedCfg.Options[0].RegionCode != "CL" || !parsedCfg.Options[0].DiscountAmount.Equal(decimal.RequireFromString("50.00")) {
			t.Fatalf("%s: reloaded region_discounts mismatch: cfg=%+v err=%v", driver, parsedCfg, err)
		}

		order := &orderdomain.Order{
			OrderNo:              prefix + "-REGION-ORD-001",
			UserID:               1,
			Status:               constants.OrderStatusPendingPayment,
			Currency:             "CNY",
			OriginalAmount:       money.FromDecimal(decimal.RequireFromString("150.00")),
			RegionDiscountAmount: money.FromDecimal(decimal.RequireFromString("50.00")),
			TotalAmount:          money.FromDecimal(decimal.RequireFromString("100.00")),
			CreatedAt:            now,
			UpdatedAt:            now,
		}
		if err := db.Create(order).Error; err != nil {
			t.Fatalf("%s: create order with region_discount_amount failed: %v", driver, err)
		}
		item := &orderdomain.OrderItem{
			OrderID:            order.ID,
			ProductID:          prod.ID,
			SKUID:              1,
			TitleJSON:          prod.TitleJSON,
			OriginalUnitPrice:  money.FromDecimal(decimal.RequireFromString("150.00")),
			UnitPrice:          money.FromDecimal(decimal.RequireFromString("100.00")),
			Quantity:           1,
			OriginalTotalPrice: money.FromDecimal(decimal.RequireFromString("150.00")),
			TotalPrice:         money.FromDecimal(decimal.RequireFromString("100.00")),
			RegionCode:         "CL",
			RegionDiscount:     money.FromDecimal(decimal.RequireFromString("50.00")),
			FulfillmentType:    constants.FulfillmentTypeManual,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := db.Create(item).Error; err != nil {
			t.Fatalf("%s: create order item with region columns failed: %v", driver, err)
		}

		var reloadedOrder orderdomain.Order
		if err := db.Preload("Items").First(&reloadedOrder, order.ID).Error; err != nil {
			t.Fatalf("%s: reload order failed: %v", driver, err)
		}
		if reloadedOrder.RegionDiscountAmount.String() != "50.00" || len(reloadedOrder.Items) != 1 || reloadedOrder.Items[0].RegionCode != "CL" || reloadedOrder.Items[0].RegionDiscount.String() != "50.00" {
			t.Fatalf("%s: reloaded order region columns mismatch: order=%+v", driver, reloadedOrder)
		}
	}

	t.Run(driver+"_fresh_install", func(t *testing.T) {
		db := openDB("fresh")
		gormdb.DB = db
		if err := AutoMigrate(); err != nil {
			t.Fatalf("fresh AutoMigrate #1 failed: %v", err)
		}
		if err := AutoMigrate(); err != nil {
			t.Fatalf("fresh AutoMigrate #2 failed: %v", err)
		}
		verifyColumnsAndRoundTrip(t, db, "FRESH")
	})

	t.Run(driver+"_upgrade_from_pre_region_discount_schema", func(t *testing.T) {
		db := openDB("upgrade")
		gormdb.DB = db
		if err := db.AutoMigrate(
			&legacyPreRegionDiscountProduct{},
			&legacyPreRegionDiscountOrder{},
			&legacyPreRegionDiscountOrderItem{},
		); err != nil {
			t.Fatalf("seed legacy pre-region schema failed: %v", err)
		}
		if db.Migrator().HasColumn(&productdomain.Product{}, "region_discounts_json") ||
			db.Migrator().HasColumn(&orderdomain.Order{}, "region_discount_amount") ||
			db.Migrator().HasColumn(&orderdomain.OrderItem{}, "region_code") ||
			db.Migrator().HasColumn(&orderdomain.OrderItem{}, "region_discount") {
			t.Fatalf("legacy schema unexpectedly contains new region discount columns")
		}

		now := time.Now().UTC().Truncate(time.Second)
		legacyProd := &legacyPreRegionDiscountProduct{
			CategoryID:      1,
			Slug:            "legacy-before-region-discount",
			TitleJSON:       jsonmap.JSON{"zh-CN": "旧商品"},
			PriceAmount:     money.FromDecimal(decimal.RequireFromString("99.00")),
			PurchaseType:    constants.ProductPurchaseMember,
			FulfillmentType: constants.FulfillmentTypeManual,
			IsActive:        true,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := db.Create(legacyProd).Error; err != nil {
			t.Fatalf("seed legacy product failed: %v", err)
		}
		legacyOrd := &legacyPreRegionDiscountOrder{
			OrderNo:        "DJ-LEGACY-REGION-001",
			UserID:         1,
			Status:         constants.OrderStatusPaid,
			Currency:       "CNY",
			OriginalAmount: money.FromDecimal(decimal.RequireFromString("99.00")),
			TotalAmount:    money.FromDecimal(decimal.RequireFromString("99.00")),
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		if err := db.Create(legacyOrd).Error; err != nil {
			t.Fatalf("seed legacy order failed: %v", err)
		}
		legacyItem := &legacyPreRegionDiscountOrderItem{
			OrderID:         legacyOrd.ID,
			ProductID:       legacyProd.ID,
			SKUID:           1,
			TitleJSON:       legacyProd.TitleJSON,
			UnitPrice:       money.FromDecimal(decimal.RequireFromString("99.00")),
			Quantity:        1,
			TotalPrice:      money.FromDecimal(decimal.RequireFromString("99.00")),
			FulfillmentType: constants.FulfillmentTypeManual,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err := db.Create(legacyItem).Error; err != nil {
			t.Fatalf("seed legacy order item failed: %v", err)
		}

		if err := AutoMigrate(); err != nil {
			t.Fatalf("upgrade AutoMigrate #1 failed: %v", err)
		}
		if err := AutoMigrate(); err != nil {
			t.Fatalf("upgrade AutoMigrate #2 failed: %v", err)
		}

		var gotProd productdomain.Product
		if err := db.First(&gotProd, legacyProd.ID).Error; err != nil {
			t.Fatalf("reload legacy product after upgrade: %v", err)
		}
		if len(gotProd.RegionDiscountsJSON) != 0 {
			t.Fatalf("legacy product region_discounts_json should be empty, got %#v", gotProd.RegionDiscountsJSON)
		}
		var gotOrder orderdomain.Order
		if err := db.Preload("Items").First(&gotOrder, legacyOrd.ID).Error; err != nil {
			t.Fatalf("reload legacy order after upgrade: %v", err)
		}
		if !gotOrder.RegionDiscountAmount.Decimal.IsZero() {
			t.Fatalf("legacy order region_discount_amount should default to 0, got %s", gotOrder.RegionDiscountAmount.String())
		}
		if len(gotOrder.Items) != 1 || gotOrder.Items[0].RegionCode != "" || !gotOrder.Items[0].RegionDiscount.Decimal.IsZero() {
			t.Fatalf("legacy order item region columns should default to empty/0, got %+v", gotOrder.Items)
		}

		verifyColumnsAndRoundTrip(t, db, "UPG")
	})
}

func TestRegionDiscountsAdditiveMigrationSQLite(t *testing.T) {
	prev := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prev })
	verifyRegionDiscountsAdditiveMigration(t, "sqlite", func(label string) *gorm.DB {
		dsn := fmt.Sprintf("file:region_discounts_mig_%s_%d?mode=memory&cache=shared", label, time.Now().UnixNano())
		db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
		if err != nil {
			t.Fatalf("open sqlite %s: %v", label, err)
		}
		return db
	})
}

func TestRegionDiscountsAdditiveMigrationPostgres(t *testing.T) {
	baseDSN := strings.TrimSpace(os.Getenv("NEEDTOKEN_STOREFRONT_TEST_POSTGRES_DSN"))
	if baseDSN == "" {
		baseDSN = strings.TrimSpace(os.Getenv("TEST_POSTGRES_DSN"))
	}
	if baseDSN == "" {
		t.Skip("NEEDTOKEN_STOREFRONT_TEST_POSTGRES_DSN / TEST_POSTGRES_DSN not set")
	}
	prev := gormdb.DB
	t.Cleanup(func() { gormdb.DB = prev })
	verifyRegionDiscountsAdditiveMigration(t, "postgres", func(label string) *gorm.DB {
		schema := fmt.Sprintf("nt_region_disc_%s_%d", label, time.Now().UnixNano())
		adminDB, err := gorm.Open(postgres.Open(baseDSN), &gorm.Config{})
		if err != nil {
			t.Fatalf("open postgres admin: %v", err)
		}
		if err := adminDB.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatalf("create schema %s: %v", schema, err)
		}
		t.Cleanup(func() {
			_ = adminDB.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
		})
		sep := "?"
		if strings.Contains(baseDSN, "?") {
			sep = "&"
		}
		scopedDSN := baseDSN + sep + "search_path=" + schema
		db, err := gorm.Open(postgres.Open(scopedDSN), &gorm.Config{})
		if err != nil {
			t.Fatalf("open postgres schema %s: %v", schema, err)
		}
		return db
	})
}

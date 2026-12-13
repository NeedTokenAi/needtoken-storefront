package orderwiring

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/constants"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	subscriptionauth "github.com/dujiao-next/internal/modules/order/application/subscriptionauthorization"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	orderstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAuthorizationDirectoryEnforcesRealOwnerGuestProofAndTenant(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:storefront_authorization_directory_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	sql, _ := db.DB()
	sql.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sql.Close() })
	if err = db.AutoMigrate(&orderdomain.Order{}, &orderdomain.OrderItem{}, &fulfillmentdomain.Fulfillment{}); err != nil {
		t.Fatal(err)
	}
	store := orderstore.New(db, "test-order-secret")
	now := time.Now().UTC()
	resellerID := uint(7)
	orders := []orderdomain.Order{
		{ID: 1, OrderNo: "member", UserID: 1, GuestEmail: "same@example.test", Status: "paid", Currency: "USD", PaidAt: &now},
		{ID: 2, OrderNo: "guest", GuestEmail: "same@example.test", GuestPassword: "private-proof", Status: "paid", Currency: "USD", PaidAt: &now},
		{ID: 3, OrderNo: "reseller", UserID: 1, ResellerID: &resellerID, Status: "paid", Currency: "USD", PaidAt: &now},
	}
	for index := range orders {
		if err = store.Create(&orders[index], []orderdomain.OrderItem{{Quantity: 1, TitleJSON: jsonmap.JSON{"en-US": "Subscription"}}}); err != nil {
			t.Fatal(err)
		}
	}
	directory := authorizationDirectory{&container.Container{OrderStore: store}}
	cases := []struct {
		name    string
		subject subscriptionauth.Subject
		want    bool
	}{
		{"real member", subscriptionauth.Subject{OrderNo: "member", UserID: 1}, true},
		{"other member", subscriptionauth.Subject{OrderNo: "member", UserID: 2}, false},
		{"same email does not claim guest", subscriptionauth.Subject{OrderNo: "guest", UserID: 1}, false},
		{"guest private proof", subscriptionauth.Subject{OrderNo: "guest", GuestEmail: "same@example.test", GuestPassword: "private-proof"}, true},
		{"wrong private proof", subscriptionauth.Subject{OrderNo: "guest", GuestEmail: "same@example.test", GuestPassword: "wrong"}, false},
		{"cross tenant", subscriptionauth.Subject{OrderNo: "reseller", UserID: 1}, false},
		{"same tenant", subscriptionauth.Subject{OrderNo: "reseller", UserID: 1, ResellerID: &resellerID}, true},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			snapshot, err := directory.Resolve(context.Background(), test.subject)
			if test.want {
				if err != nil || !snapshot.Paid || snapshot.PaymentEnvironment != "unknown" {
					t.Fatalf("snapshot=%#v err=%v", snapshot, err)
				}
			} else if err != ordercontract.ErrAuthorizationNotFound {
				t.Fatalf("accepted identity: %#v %v", snapshot, err)
			}
		})
	}

	if err = db.AutoMigrate(&paymentdomain.Payment{}); err != nil {
		t.Fatal(err)
	}
	payments := paymentstore.New(db, "test-order-secret")
	paidAt := now
	if err = payments.Create(&paymentdomain.Payment{
		OrderID:         1,
		ChannelID:       10,
		ProviderType:    "official",
		ChannelType:     "alipay",
		InteractionMode: "qr",
		Currency:        "USD",
		Status:          "success",
		PaidAt:          &paidAt,
		ProviderPayload: jsonmap.JSON{paymentcontract.GatewayPayloadPaymentEnvironment: "live"},
	}); err != nil {
		t.Fatal(err)
	}
	liveDirectory := authorizationDirectory{&container.Container{OrderStore: store, PaymentStore: payments}}
	liveSnapshot, err := liveDirectory.Resolve(context.Background(), subscriptionauth.Subject{OrderNo: "member", UserID: 1})
	if err != nil || liveSnapshot.PaymentEnvironment != "live" {
		t.Fatalf("expected frozen live payment_environment, got %#v err=%v", liveSnapshot, err)
	}
}

func TestAuthorizationDirectoryRedemptionVoucherPaymentEnvironmentIsolation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:storefront_auth_redemption_env_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger:                                   logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err = db.AutoMigrate(&orderdomain.Order{}, &orderdomain.OrderItem{}, &fulfillmentdomain.Fulfillment{}, &paymentdomain.Payment{}); err != nil {
		t.Fatal(err)
	}

	store := orderstore.New(db, "test-order-secret")
	payments := paymentstore.New(db, "test-order-secret")
	now := time.Now().UTC()

	cases := []struct {
		name         string
		orderNo      string
		providerType string
		channelType  string
		payload      jsonmap.JSON
		wantEnv      string
	}{
		{
			name:         "redemption voucher live",
			orderNo:      "DJ-CDK-LIVE",
			providerType: constants.PaymentProviderRedemptionVoucher,
			channelType:  constants.PaymentChannelTypeCDK,
			payload:      jsonmap.JSON{paymentcontract.GatewayPayloadPaymentEnvironment: "live", "voucher_id": 101},
			wantEnv:      "live",
		},
		{
			name:         "redemption voucher sandbox",
			orderNo:      "DJ-CDK-SANDBOX",
			providerType: constants.PaymentProviderRedemptionVoucher,
			channelType:  constants.PaymentChannelTypeCDK,
			payload:      jsonmap.JSON{paymentcontract.GatewayPayloadPaymentEnvironment: "sandbox", "voucher_id": 102},
			wantEnv:      "sandbox",
		},
		{
			name:         "redemption voucher missing env stays unknown",
			orderNo:      "DJ-CDK-MISSING",
			providerType: constants.PaymentProviderRedemptionVoucher,
			channelType:  constants.PaymentChannelTypeCDK,
			payload:      jsonmap.JSON{"voucher_id": 103},
			wantEnv:      "unknown",
		},
		{
			name:         "wallet payment remains blocked even with live payload",
			orderNo:      "DJ-WALLET-BLOCKED",
			providerType: constants.PaymentProviderWallet,
			channelType:  constants.PaymentChannelTypeBalance,
			payload:      jsonmap.JSON{paymentcontract.GatewayPayloadPaymentEnvironment: "live"},
			wantEnv:      "unknown",
		},
	}

	directory := authorizationDirectory{&container.Container{OrderStore: store, PaymentStore: payments}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ord := orderdomain.Order{
				OrderNo:  tc.orderNo,
				UserID:   1,
				Status:   constants.OrderStatusPaid,
				Currency: "CNY",
				PaidAt:   &now,
			}
			if err := store.Create(&ord, []orderdomain.OrderItem{{Quantity: 1, TitleJSON: jsonmap.JSON{"zh-CN": "Subscription"}}}); err != nil {
				t.Fatalf("create order: %v", err)
			}
			if err := payments.Create(&paymentdomain.Payment{
				OrderID:         ord.ID,
				ProviderType:    tc.providerType,
				ChannelType:     tc.channelType,
				InteractionMode: constants.PaymentInteractionCDK,
				Currency:        "CNY",
				Status:          constants.PaymentStatusSuccess,
				PaidAt:          &now,
				ProviderPayload: tc.payload,
			}); err != nil {
				t.Fatalf("create payment: %v", err)
			}
			snapshot, err := directory.Resolve(context.Background(), subscriptionauth.Subject{OrderNo: tc.orderNo, UserID: 1})
			if err != nil {
				t.Fatalf("resolve failed: %v", err)
			}
			if !snapshot.Paid || snapshot.PaymentEnvironment != tc.wantEnv {
				t.Fatalf("got payment_environment=%q paid=%v, want %q", snapshot.PaymentEnvironment, snapshot.Paid, tc.wantEnv)
			}
		})
	}
}

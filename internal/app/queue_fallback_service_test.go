package app

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type stubOrderCanceler struct {
	mu       sync.Mutex
	canceled []uint
	panicID  uint
}

func (s *stubOrderCanceler) CancelExpiredOrder(id uint) (*orderdomain.Order, error) {
	if s.panicID != 0 && id == s.panicID {
		panic("simulated order cancel panic")
	}
	s.mu.Lock()
	s.canceled = append(s.canceled, id)
	s.mu.Unlock()
	return &orderdomain.Order{ID: id, Status: constants.OrderStatusCanceled}, nil
}

type stubRechargeExpirer struct {
	mu      sync.Mutex
	expired []uint
}

func (s *stubRechargeExpirer) ExpireWalletRechargePayment(paymentID uint) (*paymentdomain.Payment, error) {
	s.mu.Lock()
	s.expired = append(s.expired, paymentID)
	s.mu.Unlock()
	return &paymentdomain.Payment{ID: paymentID, Status: constants.PaymentStatusExpired}, nil
}

type stubProcurementRunner struct {
	mu        sync.Mutex
	submitted []uint
	polled    []uint
}

func (s *stubProcurementRunner) SubmitToUpstream(id uint) error {
	s.mu.Lock()
	s.submitted = append(s.submitted, id)
	s.mu.Unlock()
	return nil
}

func (s *stubProcurementRunner) PollUpstreamStatus(id uint) error {
	s.mu.Lock()
	s.polled = append(s.polled, id)
	s.mu.Unlock()
	return nil
}

type stubStockSyncer struct {
	mu    sync.Mutex
	calls int
}

func (s *stubStockSyncer) SyncAllStock(settingsintegration.UpstreamSyncConfig) error {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	return nil
}

type stubAffiliateConfirmer struct {
	mu    sync.Mutex
	calls int
}

func (s *stubAffiliateConfirmer) ConfirmDueCommissions(time.Time) error {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	return nil
}

type stubResellerConfirmer struct {
	mu    sync.Mutex
	calls int
}

func (s *stubResellerConfirmer) ConfirmDueLedgerEntries(time.Time) (int64, error) {
	s.mu.Lock()
	s.calls++
	s.mu.Unlock()
	return 1, nil
}

func setupQueueFallbackTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:queue_fallback_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	raw, _ := db.DB()
	raw.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = raw.Close() })

	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&walletdomain.RechargeOrder{},
		&procurementdomain.Order{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	return db
}

func TestQueueFallbackServiceScansAndDispatchesAllTicks(t *testing.T) {
	db := setupQueueFallbackTestDB(t)
	now := time.Now().UTC().Truncate(time.Second)
	past := now.Add(-20 * time.Minute)
	future := now.Add(20 * time.Minute)
	amount := money.FromDecimal(decimal.NewFromInt(10))

	// 1. Orders: 1 expired parent (must cancel), 1 unexpired parent, 1 expired child (parent_id != nil), 1 paid parent.
	expiredParent := &orderdomain.Order{OrderNo: "EXP-PARENT", Status: constants.OrderStatusPendingPayment, Currency: "CNY", TotalAmount: amount, ExpiresAt: &past}
	unexpiredParent := &orderdomain.Order{OrderNo: "FUTURE-PARENT", Status: constants.OrderStatusPendingPayment, Currency: "CNY", TotalAmount: amount, ExpiresAt: &future}
	paidParent := &orderdomain.Order{OrderNo: "PAID-PARENT", Status: constants.OrderStatusPaid, Currency: "CNY", TotalAmount: amount, ExpiresAt: &past}
	for _, o := range []*orderdomain.Order{expiredParent, unexpiredParent, paidParent} {
		if err := db.Create(o).Error; err != nil {
			t.Fatal(err)
		}
	}
	expiredChild := &orderdomain.Order{OrderNo: "EXP-CHILD", ParentID: &expiredParent.ID, Status: constants.OrderStatusPendingPayment, Currency: "CNY", TotalAmount: amount, ExpiresAt: &past}
	if err := db.Create(expiredChild).Error; err != nil {
		t.Fatal(err)
	}

	// 2. Wallet recharges: 1 expired pending (must expire), 1 fresh pending, 1 paid.
	expiredRecharge := &walletdomain.RechargeOrder{RechargeNo: "WR-EXP", UserID: 1, PaymentID: 101, ChannelID: 1, ProviderType: "moincash", ChannelType: "card", InteractionMode: "redirect", Amount: amount, PayableAmount: amount, Currency: "CNY", Status: constants.WalletRechargeStatusPending, CreatedAt: past, UpdatedAt: past}
	freshRecharge := &walletdomain.RechargeOrder{RechargeNo: "WR-FRESH", UserID: 1, PaymentID: 102, ChannelID: 1, ProviderType: "moincash", ChannelType: "card", InteractionMode: "redirect", Amount: amount, PayableAmount: amount, Currency: "CNY", Status: constants.WalletRechargeStatusPending, CreatedAt: now.Add(-2 * time.Minute), UpdatedAt: now}
	paidRecharge := &walletdomain.RechargeOrder{RechargeNo: "WR-PAID", UserID: 1, PaymentID: 103, ChannelID: 1, ProviderType: "moincash", ChannelType: "card", InteractionMode: "redirect", Amount: amount, PayableAmount: amount, Currency: "CNY", Status: constants.WalletRechargeStatusSuccess, CreatedAt: past, UpdatedAt: past}
	for _, r := range []*walletdomain.RechargeOrder{expiredRecharge, freshRecharge, paidRecharge} {
		if err := db.Create(r).Error; err != nil {
			t.Fatal(err)
		}
	}

	// 3. Procurements:
	// - pending (must submit)
	// - failed with due next_retry_at (must submit)
	// - failed with future next_retry_at (must skip)
	// - rejected sandbox blocked (must skip!)
	// - failed with sandbox_payment_upstream_blocked prefix (extra guard: must skip!)
	// - accepted (must poll)
	procPending := &procurementdomain.Order{ConnectionID: 1, LocalOrderID: 1001, LocalOrderNo: "O-1", Status: constants.ProcurementStatusPending, Currency: "CNY", TraceID: "t1"}
	procFailedDue := &procurementdomain.Order{ConnectionID: 1, LocalOrderID: 1002, LocalOrderNo: "O-2", Status: constants.ProcurementStatusFailed, NextRetryAt: &past, Currency: "CNY", TraceID: "t2"}
	procFailedFuture := &procurementdomain.Order{ConnectionID: 1, LocalOrderID: 1003, LocalOrderNo: "O-3", Status: constants.ProcurementStatusFailed, NextRetryAt: &future, Currency: "CNY", TraceID: "t3"}
	procSandboxRejected := &procurementdomain.Order{ConnectionID: 1, LocalOrderID: 1004, LocalOrderNo: "O-4", Status: constants.ProcurementStatusRejected, ErrorMessage: "sandbox_payment_upstream_blocked: payment_environment=sandbox", Currency: "CNY", TraceID: "t4"}
	procSandboxFailedGuard := &procurementdomain.Order{ConnectionID: 1, LocalOrderID: 1005, LocalOrderNo: "O-5", Status: constants.ProcurementStatusFailed, ErrorMessage: "sandbox_payment_upstream_blocked: manual tamper", Currency: "CNY", TraceID: "t5"}
	procAccepted := &procurementdomain.Order{ConnectionID: 1, LocalOrderID: 1006, LocalOrderNo: "O-6", Status: constants.ProcurementStatusAccepted, UpstreamOrderID: 88, Currency: "CNY", TraceID: "t6"}
	for _, p := range []*procurementdomain.Order{procPending, procFailedDue, procFailedFuture, procSandboxRejected, procSandboxFailedGuard, procAccepted} {
		if err := db.Create(p).Error; err != nil {
			t.Fatal(err)
		}
	}

	canceler := &stubOrderCanceler{}
	expirer := &stubRechargeExpirer{}
	procRunner := &stubProcurementRunner{}
	stockSyncer := &stubStockSyncer{}
	affiliateConfirmer := &stubAffiliateConfirmer{}
	resellerConfirmer := &stubResellerConfirmer{}

	svc := newQueueFallbackServiceWithOptions(queueFallbackOptions{
		expiredOrders:        ordergormstore.New(db, "test-queue-fallback-secret-32-bytes"),
		orderCanceler:        canceler,
		expiredRecharges:     walletgormstore.New(db),
		rechargeExpirer:      expirer,
		procurements:         procurementgormstore.New(db),
		procurementRunner:    procRunner,
		stockSyncer:          stockSyncer,
		affiliateConfirmer:   affiliateConfirmer,
		resellerConfirmer:    resellerConfirmer,
		defaultExpireMinutes: 15,
		batchLimit:           50,
		now:                  func() time.Time { return now },
	})

	ctx := context.Background()
	svc.runMinuteTick(ctx)
	svc.runStockSyncTick(ctx)
	svc.runPeriodicPollTick(ctx)

	if len(canceler.canceled) != 1 || canceler.canceled[0] != expiredParent.ID {
		t.Fatalf("canceled orders = %v, want [%d]", canceler.canceled, expiredParent.ID)
	}
	if len(expirer.expired) != 1 || expirer.expired[0] != expiredRecharge.PaymentID {
		t.Fatalf("expired recharge payment IDs = %v, want [%d]", expirer.expired, expiredRecharge.PaymentID)
	}
	if len(procRunner.submitted) != 2 || procRunner.submitted[0] != procPending.ID || procRunner.submitted[1] != procFailedDue.ID {
		t.Fatalf("submitted procurements = %v, want [%d %d]", procRunner.submitted, procPending.ID, procFailedDue.ID)
	}
	if len(procRunner.polled) != 1 || procRunner.polled[0] != procAccepted.ID {
		t.Fatalf("polled procurements = %v, want [%d]", procRunner.polled, procAccepted.ID)
	}
	if stockSyncer.calls != 1 {
		t.Fatalf("stock sync calls = %d, want 1", stockSyncer.calls)
	}
	if affiliateConfirmer.calls != 1 || resellerConfirmer.calls != 1 {
		t.Fatalf("expected affiliate=1 reseller=1, got %d/%d", affiliateConfirmer.calls, resellerConfirmer.calls)
	}
}

func TestQueueFallbackServiceRecoversPanicAndStopsCleanly(t *testing.T) {
	db := setupQueueFallbackTestDB(t)
	now := time.Now().UTC()
	past := now.Add(-30 * time.Minute)
	expired := &orderdomain.Order{OrderNo: "PANIC-EXP", Status: constants.OrderStatusPendingPayment, Currency: "CNY", TotalAmount: money.FromDecimal(decimal.NewFromInt(10)), ExpiresAt: &past}
	if err := db.Create(expired).Error; err != nil {
		t.Fatal(err)
	}
	procPending := &procurementdomain.Order{ConnectionID: 1, LocalOrderID: 2001, LocalOrderNo: "P-1", Status: constants.ProcurementStatusPending, Currency: "CNY", TraceID: "tp"}
	if err := db.Create(procPending).Error; err != nil {
		t.Fatal(err)
	}

	canceler := &stubOrderCanceler{panicID: expired.ID}
	procRunner := &stubProcurementRunner{}
	svc := newQueueFallbackServiceWithOptions(queueFallbackOptions{
		expiredOrders:        ordergormstore.New(db, "test-queue-fallback-secret-32-bytes"),
		orderCanceler:        canceler,
		procurements:         procurementgormstore.New(db),
		procurementRunner:    procRunner,
		startupDelay:         5 * time.Millisecond,
		minuteInterval:       time.Hour,
		stockSyncInterval:    time.Hour,
		periodicPollInterval: time.Hour,
		now:                  func() time.Time { return now },
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- svc.Start(ctx)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for {
		procRunner.mu.Lock()
		n := len(procRunner.submitted)
		procRunner.mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("subsequent fallback task did not run after earlier task panicked")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Start returned error on cancel: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("queueFallbackService did not stop promptly on context cancel")
	}
}

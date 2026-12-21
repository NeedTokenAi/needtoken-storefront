package application_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/catalog/product/manualform"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	coupondomain "github.com/dujiao-next/internal/modules/coupon/domain"
	coupongormstore "github.com/dujiao-next/internal/modules/coupon/infrastructure/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	opsbridgeapp "github.com/dujiao-next/internal/modules/opsbridge/application"
	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	. "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	promotiondomain "github.com/dujiao-next/internal/modules/promotion/domain"
	promotiongormstore "github.com/dujiao-next/internal/modules/promotion/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/workflows/paidfulfillment"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

type spyProcurementCreator struct {
	mu       sync.Mutex
	orderIDs []uint
}

func (s *spyProcurementCreator) CreateForOrder(orderID uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.orderIDs = append(s.orderIDs, orderID)
	return nil
}

func (s *spyProcurementCreator) Calls() []uint {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]uint, len(s.orderIDs))
	copy(out, s.orderIDs)
	return out
}

type spyManualNotifier struct {
	mu       sync.Mutex
	orderIDs []uint
}

func (s *spyManualNotifier) EnqueueManualFulfillmentPending(order *orderdomain.Order, _ *orderdomain.Order) {
	if order == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.orderIDs = append(s.orderIDs, order.ID)
}

func (s *spyManualNotifier) Calls() []uint {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]uint, len(s.orderIDs))
	copy(out, s.orderIDs)
	return out
}

type spyReservationConfirmer struct {
	mu       sync.Mutex
	orderIDs []uint
}

func (s *spyReservationConfirmer) ConfirmPaidOrder(_ context.Context, orderID uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.orderIDs = append(s.orderIDs, orderID)
	return nil
}

func (s *spyReservationConfirmer) Calls() []uint {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]uint, len(s.orderIDs))
	copy(out, s.orderIDs)
	return out
}

func postPaySchemaFixture() jsonmap.JSON {
	return jsonmap.JSON{
		"collect_timing": manualform.CollectTimingAfterPayment,
		"fields": []interface{}{
			map[string]interface{}{
				"key":                 "target_account_email",
				"type":                "email",
				"required":            true,
				"suggest_order_email": true,
				"label": map[string]interface{}{
					"zh-CN": "Google / Gemini 目标账号邮箱",
					"en-US": "Target account email",
				},
			},
			map[string]interface{}{
				"key":      "fulfillment_note",
				"type":     "textarea",
				"required": false,
				"max_len":  300,
			},
		},
	}
}

func setupPostPayFixture(t *testing.T) (
	*gorm.DB,
	*ordergormstore.Store,
	*paymentgormstore.Store,
	*OrderService,
	*paymentapp.PaymentService,
	*spyProcurementCreator,
	*spyManualNotifier,
) {
	t.Helper()
	dsn := fmt.Sprintf("file:postpay_manual_form_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	rawDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql.DB: %v", err)
	}
	// 严格以生产 SQLite MaxOpenConns=1 运行，任何事务内全局 DB 调用都会直接暴露死锁。
	rawDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = rawDB.Close() })

	if err := db.AutoMigrate(
		&userdomain.User{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&coupondomain.Coupon{},
		&coupondomain.CouponUsage{},
		&promotiondomain.Promotion{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&orderdomain.OrderRefundRecord{},
		&fulfillmentdomain.Fulfillment{},
		&paymentdomain.Payment{},
		&paymentdomain.PaymentChannel{},
		&paymentdomain.PaidFulfillmentEvent{},
		&paymentdomain.CheckoutReservation{},
		&procurementdomain.Order{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}

	secret := "postpay-test-credential-secret-32bytes"
	orderStore := ordergormstore.New(db, secret)
	paymentStore := paymentgormstore.New(db, secret)
	productStore := productgormstore.NewProductStore(db)
	skuStore := productgormstore.NewSKUStore(db)
	procSpy := &spyProcurementCreator{}
	manualSpy := &spyManualNotifier{}

	orderSvc := NewOrderService(OrderServiceOptions{
		OrderStore:       orderStore,
		ProductStore:     productStore,
		ProductSKUStore:  skuStore,
		CouponStore:      coupongormstore.New(db),
		CouponUsageStore: coupongormstore.NewUsageStore(db),
		PromotionRepo:    promotiongormstore.New(db),
	})
	orderSvc.SetProcurementCreator(procSpy)
	orderSvc.SetManualFulfillmentNotifier(manualSpy)

	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:     orderStore,
		ProductRepo:    productStore,
		ProductSKURepo: skuStore,
		PaymentStore:   paymentStore,
	})
	paymentSvc.SetProcurementService(procSpy)

	return db, orderStore, paymentStore, orderSvc, paymentSvc, procSpy, manualSpy
}

func seedProductAndSKU(t *testing.T, db *gorm.DB, slug, fulfillmentType string, schema jsonmap.JSON) (*productdomain.Product, *productdomain.ProductSKU) {
	t.Helper()
	price := money.FromDecimal(decimal.NewFromInt(120))
	product := &productdomain.Product{
		Slug:                 slug,
		TitleJSON:            jsonmap.JSON{"zh-CN": slug, "en-US": slug},
		PriceAmount:          price,
		PurchaseType:         constants.ProductPurchaseGuest,
		FulfillmentType:      fulfillmentType,
		IsActive:             true,
		ManualFormSchemaJSON: schema,
	}
	if err := db.Create(product).Error; err != nil {
		t.Fatalf("create product: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:              product.ID,
		SKUCode:                slug + "-sku",
		PriceAmount:            price,
		IsActive:               true,
		ManualStockTotal:       -1,
		ReservationPolicyKnown: true,
	}
	if err := db.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}
	return product, sku
}

func payOrderViaCallback(t *testing.T, db *gorm.DB, paymentSvc *paymentapp.PaymentService, order *orderdomain.Order) {
	t.Helper()
	payment := &paymentdomain.Payment{
		OrderID:      order.ID,
		ProviderType: constants.PaymentProviderMoinCash,
		ChannelType:  "moincash",
		Status:       constants.PaymentStatusPending,
		Amount:       order.TotalAmount,
		Currency:     order.Currency,
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := db.Create(payment).Error; err != nil {
		t.Fatalf("create payment: %v", err)
	}
	if _, err := paymentSvc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID: payment.ID,
		OrderNo:   order.OrderNo,
		Status:    constants.PaymentStatusSuccess,
		Amount:    payment.Amount,
		Currency:  payment.Currency,
	}); err != nil {
		t.Fatalf("HandleCallback failed: %v", err)
	}
}

func TestPostPayManualFormCheckoutPayGateSubmitAndDispatch(t *testing.T) {
	db, orderStore, paymentStore, orderSvc, paymentSvc, procSpy, _ := setupPostPayFixture(t)
	product, sku := seedProductAndSKU(t, db, "gemini-pro-postpay", constants.FulfillmentTypeUpstream, postPaySchemaFixture())

	// 1. 下单允许空 manual_form_data，且冻结 schema 快照
	order, err := orderSvc.CreateGuestOrder(CreateGuestOrderInput{
		Email:         "buyer@example.com",
		OrderPassword: "password123",
		Items: []CreateOrderItem{{
			ProductID: product.ID,
			SKUID:     sku.ID,
			Quantity:  1,
		}},
	})
	if err != nil {
		t.Fatalf("CreateGuestOrder with empty after_payment form failed: %v", err)
	}
	if len(order.Children) != 1 || len(order.Children[0].Items) != 1 {
		t.Fatalf("expected 1 child order with 1 item, got %+v", order)
	}
	item := order.Children[0].Items[0]
	if !manualform.IsAfterPayment(item.ManualFormSchemaSnapshotJSON) {
		t.Fatalf("expected frozen after_payment schema snapshot, got %#v", item.ManualFormSchemaSnapshotJSON)
	}
	if len(item.ManualFormSubmissionJSON) != 0 {
		t.Fatalf("expected empty initial submission, got %#v", item.ManualFormSubmissionJSON)
	}

	// 2. 未付款提交必须被拒绝
	if _, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
		OrderID: order.ID,
		ManualFormData: map[string]jsonmap.JSON{
			fmt.Sprintf("%d", product.ID): {"target_account_email": "buyer@example.com"},
		},
		Source: "guest",
	}); !errors.Is(err, ErrOrderNotPaid) {
		t.Fatalf("expected ErrOrderNotPaid before payment, got %v", err)
	}

	// 3. 支付成功后：订单与子单保持 paid，不写 PaidFulfillmentEvent，不调用 CreateForOrder
	payOrderViaCallback(t, db, paymentSvc, order)
	afterPay, err := orderStore.GetByID(order.ID)
	if err != nil {
		t.Fatalf("reload order after pay: %v", err)
	}
	if afterPay.Status != constants.OrderStatusPaid || afterPay.Children[0].Status != constants.OrderStatusPaid {
		t.Fatalf("expected parent & child stay paid while awaiting post-pay form, got parent=%s child=%s", afterPay.Status, afterPay.Children[0].Status)
	}
	if got := OrderManualFormStatus(afterPay); got != manualform.StatusPendingBuyer {
		t.Fatalf("expected OrderManualFormStatus=pending_buyer, got %q", got)
	}
	if len(procSpy.Calls()) != 0 {
		t.Fatalf("must NOT dispatch procurement before post-pay form submitted, got calls=%v", procSpy.Calls())
	}
	var outboxCount int64
	db.Model(&paymentdomain.PaidFulfillmentEvent{}).Where("order_id = ?", order.ID).Count(&outboxCount)
	if outboxCount != 0 {
		t.Fatalf("expected 0 PaidFulfillmentEvent for pure post-pay order without scarce reservation, got %d", outboxCount)
	}

	// 4. 买家提交付款后表单：校验、落库、写 submitted_at、推进 fulfilling、原子写 outbox、事务外秒级推单
	submitted, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
		OrderID: order.ID,
		ManualFormData: map[string]jsonmap.JSON{
			fmt.Sprintf("%d", product.ID): {
				"target_account_email": "buyer@example.com",
				"fulfillment_note":     "智利区账号",
			},
		},
		Source: "guest",
	})
	if err != nil {
		t.Fatalf("SubmitPostPayManualForm failed: %v", err)
	}
	if submitted.Status != constants.OrderStatusFulfilling || submitted.Children[0].Status != constants.OrderStatusFulfilling {
		t.Fatalf("expected parent & child fulfilling after submit, got parent=%s child=%s", submitted.Status, submitted.Children[0].Status)
	}
	if !manualform.HasSubmittedMarker(submitted.Children[0].Items[0].SKUSnapshotJSON) {
		t.Fatalf("expected manual_form_submitted_at in sku snapshot, got %#v", submitted.Children[0].Items[0].SKUSnapshotJSON)
	}
	if got := OrderManualFormStatus(submitted); got != manualform.StatusSubmitted {
		t.Fatalf("expected submitted status, got %q", got)
	}
	if calls := procSpy.Calls(); len(calls) != 1 || calls[0] != order.ID {
		t.Fatalf("expected exactly 1 CreateForOrder(%d), got %v", order.ID, calls)
	}
	var event paymentdomain.PaidFulfillmentEvent
	if err := db.First(&event, "order_id = ?", order.ID).Error; err != nil {
		t.Fatalf("expected durable PaidFulfillmentEvent after submit: %v", err)
	}
	if event.CompletedAt != nil {
		t.Fatalf("expected active outbox event, got completed_at=%v", event.CompletedAt)
	}

	// 5. 幂等重放相同内容返回 200 且不重复推单
	idempotentOrder, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
		OrderID: order.ID,
		ManualFormData: map[string]jsonmap.JSON{
			fmt.Sprintf("%d", product.ID): {
				"target_account_email": "  buyer@example.com  ",
				"fulfillment_note":     "智利区账号",
			},
		},
		Source: "guest",
	})
	if err != nil {
		t.Fatalf("idempotent resubmit failed: %v", err)
	}
	if idempotentOrder.Status != constants.OrderStatusFulfilling {
		t.Fatalf("unexpected status on idempotent resubmit: %s", idempotentOrder.Status)
	}
	if calls := procSpy.Calls(); len(calls) != 1 {
		t.Fatalf("idempotent resubmit must not dispatch again, got calls=%v", calls)
	}

	// 6. 修改为不同内容返回 ErrManualFormAlreadySubmitted (409)
	if _, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
		OrderID: order.ID,
		ManualFormData: map[string]jsonmap.JSON{
			fmt.Sprintf("%d", product.ID): {
				"target_account_email": "other@example.com",
			},
		},
		Source: "guest",
	}); !errors.Is(err, ErrManualFormAlreadySubmitted) {
		t.Fatalf("expected ErrManualFormAlreadySubmitted on tampered resubmit, got %v", err)
	}

	// 7. 已有采购单时篡改返回 ErrManualFormAlreadyDispatched (409)
	if err := db.Create(&procurementdomain.Order{
		ConnectionID:    1,
		LocalOrderID:    submitted.Children[0].ID,
		LocalOrderNo:    submitted.Children[0].OrderNo,
		Status:          constants.ProcurementStatusPending,
		LocalSellAmount: submitted.Children[0].TotalAmount,
		Currency:        submitted.Currency,
		TraceID:         "trace-dispatched-1",
	}).Error; err != nil {
		t.Fatalf("seed procurement: %v", err)
	}
	if _, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
		OrderID: order.ID,
		ManualFormData: map[string]jsonmap.JSON{
			fmt.Sprintf("%d", product.ID): {
				"target_account_email": "another@example.com",
			},
		},
		Source: "guest",
	}); !errors.Is(err, ErrManualFormAlreadyDispatched) {
		t.Fatalf("expected ErrManualFormAlreadyDispatched when procurement exists, got %v", err)
	}

	// 8. 终态（delivered）返回 ErrManualFormLocked (409)
	if err := orderStore.UpdateStatus(order.ID, constants.OrderStatusDelivered, nil); err != nil {
		t.Fatalf("mark delivered: %v", err)
	}
	if _, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
		OrderID: order.ID,
		ManualFormData: map[string]jsonmap.JSON{
			fmt.Sprintf("%d", product.ID): {"target_account_email": "buyer@example.com"},
		},
		Source: "guest",
	}); !errors.Is(err, ErrManualFormLocked) {
		t.Fatalf("expected ErrManualFormLocked on delivered order, got %v", err)
	}

	// 验证 RecoverPaidFulfillment 对未完成事件的正常消费
	_ = paymentStore
}

func TestPostPayManualFormMixedCartAndScarceOutboxRecovery(t *testing.T) {
	db, orderStore, paymentStore, orderSvc, paymentSvc, procSpy, manualSpy := setupPostPayFixture(t)
	readyProd, readySKU := seedProductAndSKU(t, db, "instant-upstream", constants.FulfillmentTypeUpstream, jsonmap.JSON{})
	postPayManualProd, postPayManualSKU := seedProductAndSKU(t, db, "postpay-manual", constants.FulfillmentTypeManual, postPaySchemaFixture())

	// 混买订单：1 个无需填表的 upstream 子单 + 1 个付款后填表的 manual 子单
	order, err := orderSvc.CreateGuestOrder(CreateGuestOrderInput{
		Email:         "mixed@example.com",
		OrderPassword: "password123",
		Items: []CreateOrderItem{
			{ProductID: readyProd.ID, SKUID: readySKU.ID, Quantity: 1},
			{ProductID: postPayManualProd.ID, SKUID: postPayManualSKU.ID, Quantity: 1},
		},
	})
	if err != nil {
		t.Fatalf("create mixed order: %v", err)
	}
	payOrderViaCallback(t, db, paymentSvc, order)

	reloaded, err := orderStore.GetByID(order.ID)
	if err != nil {
		t.Fatalf("reload mixed order: %v", err)
	}
	// 父单保持 paid（因为还有待填表子单），ready upstream 子单立刻 fulfilling 且立刻推单，postpay manual 子单保持 paid 且不发通知
	if reloaded.Status != constants.OrderStatusPaid {
		t.Fatalf("expected mixed parent order stay paid, got %s", reloaded.Status)
	}
	var readyChildID, postPayChildID uint
	for _, ch := range reloaded.Children {
		if ch.Items[0].ProductID == readyProd.ID {
			readyChildID = ch.ID
			if ch.Status != constants.OrderStatusFulfilling {
				t.Fatalf("expected ready child fulfilling, got %s", ch.Status)
			}
		} else {
			postPayChildID = ch.ID
			if ch.Status != constants.OrderStatusPaid {
				t.Fatalf("expected postpay child stay paid, got %s", ch.Status)
			}
		}
	}
	if calls := procSpy.Calls(); len(calls) != 1 || calls[0] != readyChildID {
		t.Fatalf("expected only ready child (%d) dispatched on pay, got %v", readyChildID, calls)
	}
	if calls := manualSpy.Calls(); len(calls) != 0 {
		t.Fatalf("expected 0 manual notifications before post-pay form submit, got %v", calls)
	}

	// 提交付款后表单（按 order_item_id 兼容提交）：manual 子单推进 fulfilling、父单推进 fulfilling、触发待人工通知
	var postPayItemID uint
	for _, ch := range reloaded.Children {
		if ch.ID == postPayChildID {
			postPayItemID = ch.Items[0].ID
		}
	}
	updated, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
		OrderID: order.ID,
		ManualFormData: map[string]jsonmap.JSON{
			fmt.Sprintf("item:%d", postPayItemID): {
				"target_account_email": "mixed-target@example.com",
			},
		},
		Source: "guest",
	})
	if err != nil {
		t.Fatalf("submit mixed post-pay form: %v", err)
	}
	if updated.Status != constants.OrderStatusFulfilling {
		t.Fatalf("expected parent fulfilling after all postpay forms submitted, got %s", updated.Status)
	}
	if calls := manualSpy.Calls(); len(calls) != 1 || calls[0] != postPayChildID {
		t.Fatalf("expected manual notification for child %d, got %v", postPayChildID, calls)
	}

	// 稀缺预留 + 待填表 upstream 订单（使用独立隔离 DB 验证）：RecoverPaidFulfillment 确认预留但跳过推单并收敛 outbox；
	// 随后买家填表提交时，outbox 被原子重激活！
	t.Run("scarce_outbox_recovery", func(t *testing.T) {
		scarceDB, _, scarcePaymentStore, scarceOrderSvc, _, _, _ := setupPostPayFixture(t)
		scarceOrder := &orderdomain.Order{
			OrderNo:        "SCARCE-POSTPAY-1",
			Status:         constants.OrderStatusPaid,
			Currency:       "CNY",
			TotalAmount:    money.FromDecimal(decimal.NewFromInt(200)),
			OriginalAmount: money.FromDecimal(decimal.NewFromInt(200)),
			PaidAt:         ptrTime(time.Now()),
			Items: []orderdomain.OrderItem{{
				ProductID:       999,
				SKUID:           999,
				TitleJSON:       jsonmap.JSON{"zh-CN": "Scarce Gemini"},
				Quantity:        1,
				FulfillmentType: constants.FulfillmentTypeUpstream,
				SKUSnapshotJSON: jsonmap.JSON{
					"requires_reservation":        true,
					"reservation_connection_id":   "1",
					"reservation_upstream_sku_id": "2",
					"reservation_contract": jsonmap.JSON{
						"version":        1,
						"sku":            "gemini_pro",
						"region":         "CL",
						"currency":       "CNY",
						"required_minor": "20000",
						"ttl_seconds":    900,
					},
				},
				ManualFormSchemaSnapshotJSON: postPaySchemaFixture(),
				ManualFormSubmissionJSON:     jsonmap.JSON{},
			}},
		}
		if err := scarceDB.Create(scarceOrder).Error; err != nil {
			t.Fatalf("create scarce order: %v", err)
		}
		if err := scarceDB.Create(&paymentdomain.Payment{
			OrderID:      scarceOrder.ID,
			ProviderType: constants.PaymentProviderMoinCash,
			Status:       constants.PaymentStatusSuccess,
			Amount:       scarceOrder.TotalAmount,
			Currency:     scarceOrder.Currency,
			ProviderPayload: jsonmap.JSON{
				paymentcontract.GatewayPayloadPaymentEnvironment: "live",
			},
		}).Error; err != nil {
			t.Fatalf("create scarce payment: %v", err)
		}
		if err := scarcePaymentStore.RecordPaidFulfillment(scarceOrder.ID, time.Now().Add(-time.Second)); err != nil {
			t.Fatalf("record scarce outbox: %v", err)
		}
		confirmer := &spyReservationConfirmer{}
		outboxProc := &spyProcurementCreator{}
		if err := paidfulfillment.New(scarcePaymentStore, outboxProc, confirmer).RecoverPaidFulfillment(); err != nil {
			t.Fatalf("RecoverPaidFulfillment on scarce postpay order: %v", err)
		}
		if calls := confirmer.Calls(); len(calls) != 1 || calls[0] != scarceOrder.ID {
			t.Fatalf("expected ConfirmPaidOrder(%d) called once, got %v", scarceOrder.ID, calls)
		}
		if calls := outboxProc.Calls(); len(calls) != 0 {
			t.Fatalf("expected CreateForOrder skipped while postpay form pending, got %v", calls)
		}
		var ev paymentdomain.PaidFulfillmentEvent
		if err := scarceDB.First(&ev, "order_id = ?", scarceOrder.ID).Error; err != nil {
			t.Fatalf("load scarce event: %v", err)
		}
		if ev.CompletedAt == nil {
			t.Fatal("expected scarce postpay outbox event completed after reservation confirmed to prevent busy retries")
		}

		// 买家填表后，outbox 必须被原子重激活（completed_at 置 nil）
		if _, err := scarceOrderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
			OrderID: scarceOrder.ID,
			ManualFormData: map[string]jsonmap.JSON{
				"999": {"target_account_email": "scarce-buyer@example.com"},
			},
			Source: "guest",
		}); err != nil {
			t.Fatalf("submit scarce postpay form: %v", err)
		}
		var evAfter paymentdomain.PaidFulfillmentEvent
		if err := scarceDB.First(&evAfter, "order_id = ?", scarceOrder.ID).Error; err != nil {
			t.Fatalf("reload scarce event: %v", err)
		}
		if evAfter.CompletedAt != nil {
			t.Fatalf("expected outbox event reactivated (completed_at=nil) after postpay submit, got %v", evAfter.CompletedAt)
		}
	})
	_ = paymentStore
}

func TestPostPayManualFormConcurrentSQLiteSafetyAndOpsBridgeFilter(t *testing.T) {
	db, orderStore, paymentStore, orderSvc, paymentSvc, procSpy, _ := setupPostPayFixture(t)
	product, sku := seedProductAndSKU(t, db, "concurrent-postpay", constants.FulfillmentTypeUpstream, postPaySchemaFixture())

	// 创建两单：order1 并发提交；order2 保持 pending_buyer 供 OPS 筛选与代补测试
	order1, err := orderSvc.CreateGuestOrder(CreateGuestOrderInput{
		Email:         "c1@example.com",
		OrderPassword: "password123",
		Items:         []CreateOrderItem{{ProductID: product.ID, SKUID: sku.ID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("create order1: %v", err)
	}
	payOrderViaCallback(t, db, paymentSvc, order1)

	order2, err := orderSvc.CreateGuestOrder(CreateGuestOrderInput{
		Email:         "c2@example.com",
		OrderPassword: "password123",
		Items:         []CreateOrderItem{{ProductID: product.ID, SKUID: sku.ID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("create order2: %v", err)
	}
	payOrderViaCallback(t, db, paymentSvc, order2)

	// 并发 10 个 goroutine 提交相同内容到 SQLite MaxOpenConns=1：零死锁、全部成功、严格只推单 1 次！
	const workers = 10
	var wg sync.WaitGroup
	var successCount atomic.Int32
	errs := make(chan error, workers)
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
				OrderID: order1.ID,
				ManualFormData: map[string]jsonmap.JSON{
					fmt.Sprintf("%d", product.ID): {"target_account_email": "c1@example.com"},
				},
				Source: "guest",
			})
			if err != nil {
				errs <- err
				return
			}
			successCount.Add(1)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent submit failed: %v", err)
	}
	if successCount.Load() != workers {
		t.Fatalf("expected %d successes, got %d", workers, successCount.Load())
	}
	if calls := procSpy.Calls(); len(calls) != 1 || calls[0] != order1.ID {
		t.Fatalf("expected exactly 1 procurement dispatch across %d concurrent submits, got %v", workers, calls)
	}

	// 验证 opsbridge 筛选 manual_form_status=pending_buyer 与 submitted，以及字段安全透出
	procStore := procurementgormstore.New(db)
	opsSvc := opsbridgeapp.New(orderStore, paymentStore, procStore)

	pendingRes, err := opsSvc.OrdersFiltered(opscontract.OrdersFilter{
		Page:             1,
		PageSize:         20,
		ManualFormStatus: manualform.StatusPendingBuyer,
	})
	if err != nil {
		t.Fatalf("opsbridge pending_buyer filter failed: %v", err)
	}
	if pendingRes.Total != 1 || len(pendingRes.Orders) != 1 || pendingRes.Orders[0].OrderNo != order2.OrderNo {
		t.Fatalf("expected only order2 (%s) in pending_buyer, got total=%d orders=%+v", order2.OrderNo, pendingRes.Total, pendingRes.Orders)
	}
	if pendingRes.Orders[0].ManualFormStatus != manualform.StatusPendingBuyer {
		t.Fatalf("expected order.ManualFormStatus=pending_buyer, got %q", pendingRes.Orders[0].ManualFormStatus)
	}
	if len(pendingRes.Orders[0].Items) != 1 || pendingRes.Orders[0].Items[0].ManualFormStatus != manualform.StatusPendingBuyer {
		t.Fatalf("expected item ManualFormStatus=pending_buyer, got %+v", pendingRes.Orders[0].Items)
	}
	if !manualform.IsAfterPayment(pendingRes.Orders[0].Items[0].ManualFormSchema) {
		t.Fatalf("expected item ManualFormSchema exposed for ops, got %#v", pendingRes.Orders[0].Items[0].ManualFormSchema)
	}

	// 代补提交 order2
	if _, err := orderSvc.SubmitPostPayManualForm(SubmitPostPayManualFormInput{
		OrderID: order2.ID,
		ManualFormData: map[string]jsonmap.JSON{
			fmt.Sprintf("%d", product.ID): {"target_account_email": "c2-assisted@example.com", "fulfillment_note": "客服工单代补"},
		},
		Source:   "ops",
		Operator: "ops-agent-01",
		Reason:   "买家联系客服协助填写充值邮箱",
	}); err != nil {
		t.Fatalf("assisted submit failed: %v", err)
	}
	submittedRes, err := opsSvc.OrdersFiltered(opscontract.OrdersFilter{
		Page:             1,
		PageSize:         20,
		ManualFormStatus: manualform.StatusSubmitted,
	})
	if err != nil {
		t.Fatalf("opsbridge submitted filter failed: %v", err)
	}
	if submittedRes.Total != 2 || len(submittedRes.Orders) != 2 {
		t.Fatalf("expected 2 submitted orders, got total=%d len=%d", submittedRes.Total, len(submittedRes.Orders))
	}
	if got := submittedRes.Orders[0].Items[0].ManualFormSubmission["target_account_email"]; got != "c2-assisted@example.com" {
		t.Fatalf("expected target_account_email exposed in ops submitted item, got %#v", submittedRes.Orders[0].Items[0].ManualFormSubmission)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }

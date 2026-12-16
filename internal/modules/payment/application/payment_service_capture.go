package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/shared/jsonmap"

	orderapp "github.com/dujiao-next/internal/modules/order/application"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

// CapturePaymentInput 捕获支付输入。
type CapturePaymentInput struct {
	PaymentID uint
	Context   context.Context
}

func (s *PaymentService) CapturePayment(input CapturePaymentInput) (*paymentdomain.Payment, error) {
	if input.PaymentID == 0 {
		return nil, ErrPaymentInvalid
	}
	payment, err := s.paymentRepo.GetByID(input.PaymentID)
	if err != nil {
		return nil, ErrPaymentUpdateFailed
	}
	if payment == nil {
		return nil, ErrPaymentNotFound
	}
	if payment.Status == constants.PaymentStatusSuccess {
		return payment, nil
	}

	channel, err := s.channelRepo.GetByID(payment.ChannelID)
	if err != nil {
		return nil, ErrPaymentUpdateFailed
	}
	if channel == nil {
		return nil, ErrPaymentChannelNotFound
	}

	providerType := strings.ToLower(strings.TrimSpace(channel.ProviderType))
	if providerType != constants.PaymentProviderOfficial && providerType != constants.PaymentProviderMoinCash {
		return nil, ErrPaymentProviderNotSupported
	}
	if strings.TrimSpace(payment.ProviderRef) == "" {
		return nil, ErrPaymentInvalid
	}

	// 统一通过 Registry 路由。Registry.Lookup 会返回 channel 对应的 adapter,
	// 如果 adapter 不实现 Capturer,type assertion 失败,返回 ErrPaymentProviderNotSupported。
	// 因此无需在此显式检查 channel 是否支持 capture。
	return s.captureViaRegistry(input, payment, channel)
}

// captureViaRegistry 通过 PaymentProviderRegistry 路由调用 QueryPayment。
// stripe + paypal + wechat 实现了 paymentcontract.GatewayCapturer 接口,其它 channel
// (alipay / epay / epusdt / bepusdt / tokenpay / okpay) 仅实现 webhook 回调,
// type assertion 失败时返回 ErrPaymentProviderNotSupported。
func (s *PaymentService) captureViaRegistry(input CapturePaymentInput, payment *paymentdomain.Payment, channel *paymentdomain.PaymentChannel) (*paymentdomain.Payment, error) {
	logger.Infow("payment_capture_via_registry",
		"payment_id", payment.ID,
		"provider_type", channel.ProviderType,
		"channel_type", channel.ChannelType,
	)
	if s.paymentProviderRegistry == nil {
		return nil, ErrPaymentProviderNotSupported
	}
	p, ok := s.paymentProviderRegistry.Lookup(channel.ProviderType, channel.ChannelType)
	if !ok {
		return nil, ErrPaymentProviderNotSupported
	}
	capturer, ok := p.(paymentcontract.GatewayCapturer)
	if !ok {
		logger.Warnw("payment_provider_capture_not_implemented",
			"provider_type", channel.ProviderType,
			"channel_type", channel.ChannelType,
		)
		return nil, ErrPaymentProviderNotSupported
	}

	// official provider（stripe/wechat/paypal）ValidateConfig 第二参数为 interactionMode；
	// moincash 等非 official provider 的 ValidateConfig 第二参数为 channelType（与 ValidateChannel 保持一致）。
	validateParam := channel.InteractionMode
	if strings.EqualFold(strings.TrimSpace(channel.ProviderType), constants.PaymentProviderMoinCash) {
		validateParam = strings.ToLower(strings.TrimSpace(channel.ChannelType))
	}
	if err := capturer.ValidateConfig(channel.ConfigJSON, validateParam); err != nil {
		return nil, mapProviderErrorToService(err)
	}

	ctx, cancel := detachOutboundRequestContext(input.Context)
	defer cancel()

	queryResult, err := capturer.QueryPayment(ctx, channel.ConfigJSON, payment.ProviderRef)
	if err != nil {
		return nil, mapProviderErrorToService(err)
	}

	if strings.EqualFold(strings.TrimSpace(channel.ProviderType), constants.PaymentProviderMoinCash) {
		frozenEnv := payment.FrozenPaymentEnvironment()
		if frozenEnv == "live" || frozenEnv == "sandbox" {
			if channelEnv := channel.ResolvePaymentEnvironment(); channelEnv == "live" || channelEnv == "sandbox" {
				if channelEnv != frozenEnv {
					return nil, ErrPaymentWebhookEnvMismatch
				}
			}
			if queryResult.Payload != nil {
				if rawEnv, exists := queryResult.Payload["moincash_response_env"]; exists && rawEnv != nil {
					respEnv := strings.ToLower(strings.TrimSpace(fmt.Sprint(rawEnv)))
					if respEnv != "" && respEnv != frozenEnv {
						return nil, ErrPaymentWebhookEnvMismatch
					}
				}
			}
		}
	}

	payload := jsonmap.JSON{}
	if queryResult.Payload != nil {
		payload = queryResult.Payload
	}
	status := strings.TrimSpace(queryResult.Status)
	if status == "" {
		status = constants.PaymentStatusPending
	}

	callbackInput := PaymentCallbackInput{
		PaymentID:   payment.ID,
		ChannelID:   channel.ID,
		Status:      status,
		ProviderRef: pickFirstNonEmpty(queryResult.ProviderRef, payment.ProviderRef),
		Amount:      queryResult.Amount,
		Currency:    strings.ToUpper(strings.TrimSpace(queryResult.Currency)),
		PaidAt:      queryResult.PaidAt,
		Payload:     payload,
	}
	return s.HandleCallback(callbackInput)
}

// mapProviderErrorToService 把 provider.ErrXxx 转换为 service 层的 ErrPaymentXxx。
func mapProviderErrorToService(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, paymentcontract.ErrGatewayUnavailable):
		return fmt.Errorf("%w: %v", ErrPaymentGatewayUnavailable, err)
	case errors.Is(err, paymentcontract.ErrGatewayKYCRequired):
		return fmt.Errorf("%w: %v", ErrPaymentChannelConfigInvalid, err)
	case errors.Is(err, paymentcontract.ErrGatewayNoMatchingMethods):
		return fmt.Errorf("%w: %v", ErrPaymentChannelNoMethods, err)
	case errors.Is(err, paymentcontract.ErrGatewayEnvMismatch):
		return fmt.Errorf("%w: %v", ErrPaymentWebhookEnvMismatch, err)
	case errors.Is(err, paymentcontract.ErrGatewayConfigInvalid):
		return fmt.Errorf("%w: %v", ErrPaymentChannelConfigInvalid, err)
	case errors.Is(err, paymentcontract.ErrGatewayRequestFailed), errors.Is(err, paymentcontract.ErrGatewayAuthFailed):
		return fmt.Errorf("%w: %v", ErrPaymentGatewayRequestFailed, err)
	case errors.Is(err, paymentcontract.ErrGatewaySignatureInvalid):
		return fmt.Errorf("%w: %w", ErrPaymentWebhookSignatureInvalid, ErrPaymentGatewayResponseInvalid)
	case errors.Is(err, paymentcontract.ErrGatewayResponseInvalid):
		return fmt.Errorf("%w: %v", ErrPaymentGatewayResponseInvalid, err)
	case errors.Is(err, paymentcontract.ErrGatewayUnsupportedChannel), errors.Is(err, paymentcontract.ErrGatewayProviderNotFound):
		return ErrPaymentProviderNotSupported
	default:
		return fmt.Errorf("%w: %v", ErrPaymentGatewayRequestFailed, err)
	}
}

// ManualConfirmPaymentInput 后台人工确认支付输入。
type ManualConfirmPaymentInput struct {
	OrderID     uint
	PaymentID   uint // 必填：明确要确认的那一条支付记录
	AdminID     uint
	ProviderRef string // 第三方支付流水号 / 链上交易 Hash（可选）
	Remark      string
}

// ManualConfirmPayment 管理员在支付渠道侧核实到账后，手动把订单恢复为已支付并继续履约。
//
// 它复用支付回调的事务路径（金额/币种校验、库存消耗、分销利润入账），
// 提交后同样触发自动发货、邮件、通知、采购等后续流程，不是简单改订单状态。
// 订单已被超时取消时，会在同一事务内重开订单并重新占用自动发货卡密，库存不足则整体回滚。
func (s *PaymentService) ManualConfirmPayment(input ManualConfirmPaymentInput) (*paymentdomain.Payment, error) {
	if input.OrderID == 0 || input.AdminID == 0 || input.PaymentID == 0 {
		return nil, ErrPaymentInvalid
	}
	order, err := s.orderRepo.GetByID(input.OrderID)
	if err != nil {
		return nil, orderapp.ErrOrderFetchFailed
	}
	if order == nil {
		return nil, orderapp.ErrOrderNotFound
	}
	if order.ParentID != nil || order.PaidAt != nil ||
		(order.Status != constants.OrderStatusPendingPayment && order.Status != constants.OrderStatusCanceled) {
		return nil, orderapp.ErrOrderStatusInvalid
	}

	payment, err := s.loadManualConfirmPayment(order.ID, input.PaymentID)
	if err != nil {
		return nil, err
	}

	ref := strings.TrimSpace(input.ProviderRef)
	callbackRef := ""
	if strings.TrimSpace(payment.ProviderRef) == "" {
		callbackRef = ref
	}
	now := time.Now()
	return s.HandleCallback(PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: callbackRef,
		Amount:      payment.Amount,
		Currency:    payment.Currency,
		Payload: jsonmap.JSON{
			"manual_confirm": jsonmap.JSON{
				"admin_id":                input.AdminID,
				"remark":                  strings.TrimSpace(input.Remark),
				"provider_ref":            ref,
				"previous_order_status":   order.Status,
				"previous_payment_status": payment.Status,
				"confirmed_at":            now.Format(time.RFC3339),
			},
		},
		manualConfirm: true,
	})
}

// loadManualConfirmPayment 取出管理员明确指定要确认的支付记录：必须属于该订单。
// 异常码为 underpaid_payment_succeeded 的记录，款项已转入用户余额，不能再拿来履约，否则会重复给付。
func (s *PaymentService) loadManualConfirmPayment(orderID, paymentID uint) (*paymentdomain.Payment, error) {
	payment, err := s.paymentRepo.GetByID(paymentID)
	if err != nil {
		return nil, ErrPaymentUpdateFailed
	}
	if payment == nil {
		return nil, ErrPaymentNotFound
	}
	if payment.OrderID != orderID {
		return nil, ErrPaymentInvalid
	}
	if payment.ExceptionCode == constants.PaymentExceptionUnderpaidSucceeded {
		return nil, ErrPaymentUnderpaidCredited
	}
	return payment, nil
}

// GetWalletRechargeDetail 根据充值单 ID 查询充值单及其关联的支付记录。
// 充值单不存在时返回 ErrRechargeNotFound；关联支付查询失败时保留充值单并返回错误。
func (s *PaymentService) GetWalletRechargeDetail(id uint) (*walletdomain.RechargeOrder, *paymentdomain.Payment, error) {
	recharge, err := s.walletRepo.GetRechargeOrderByID(id)
	if err != nil {
		return nil, nil, ErrPaymentUpdateFailed
	}
	if recharge == nil {
		return nil, nil, walletcontract.ErrRechargeNotFound
	}
	payment, err := s.GetPayment(recharge.PaymentID)
	return recharge, payment, err
}

// ManualConfirmWalletRechargeInput 管理端人工确认充值支付的输入。
type ManualConfirmWalletRechargeInput struct {
	RechargeID  uint
	PaymentID   uint
	AdminID     uint
	ProviderRef string
	Remark      string
}

// ManualConfirmWalletRecharge 在管理员核实渠道到账后，人工确认充值支付并将充值金额计入用户钱包。
func (s *PaymentService) ManualConfirmWalletRecharge(input ManualConfirmWalletRechargeInput) (*paymentdomain.Payment, error) {
	if input.RechargeID == 0 || input.AdminID == 0 || input.PaymentID == 0 {
		return nil, ErrPaymentInvalid
	}
	recharge, payment, err := s.GetWalletRechargeDetail(input.RechargeID)
	if err != nil {
		return nil, err
	}
	if payment == nil || payment.OrderID != 0 || payment.ID != input.PaymentID {
		return nil, ErrPaymentInvalid
	}
	ref := strings.TrimSpace(input.ProviderRef)
	callbackRef := ""
	if strings.TrimSpace(payment.ProviderRef) == "" {
		callbackRef = ref
	}
	return s.HandleCallback(PaymentCallbackInput{
		PaymentID: payment.ID, ChannelID: payment.ChannelID, OrderNo: recharge.RechargeNo,
		ProviderRef: callbackRef, Status: constants.PaymentStatusSuccess, Amount: payment.Amount, Currency: payment.Currency,
		Payload:       jsonmap.JSON{"manual_confirm": jsonmap.JSON{"admin_id": input.AdminID, "remark": strings.TrimSpace(input.Remark), "provider_ref": ref, "confirmed_at": time.Now().Format(time.RFC3339)}},
		manualConfirm: true,
	})
}

// GetWalletRechargeRefundFeeSnapshot 查询充值退款可冲回的商家承担渠道手续费快照。
// 仅返回与充值单币种一致、无支付异常的成功在线支付；客户承担的手续费不属于商家成本。
func (s *PaymentService) GetWalletRechargeRefundFeeSnapshot(id uint) (walletcontract.RechargeRefundFeeSnapshot, error) {
	recharge, payment, err := s.GetWalletRechargeDetail(id)
	if err != nil {
		return walletcontract.RechargeRefundFeeSnapshot{}, err
	}
	if payment != nil && payment.Status == constants.PaymentStatusSuccess &&
		payment.ProviderType != constants.PaymentProviderWallet && payment.FeePolicy == constants.PaymentFeePolicyMerchantAbsorbed &&
		strings.TrimSpace(payment.ExceptionCode) == "" && strings.EqualFold(payment.Currency, recharge.Currency) {
		return walletcontract.RechargeRefundFeeSnapshot{PaymentAmount: payment.Amount, PaymentFee: payment.FeeAmount}, nil
	}
	return walletcontract.RechargeRefundFeeSnapshot{}, nil
}

// ReconcileUnifiedDebitOrder converges a NewAPI-confirmed debit operation against
// the target storefront order during background recovery.
func (s *PaymentService) ReconcileUnifiedDebitOrder(op *walletdomain.UnifiedOp) (bool, bool, error) {
	if s == nil || op == nil || op.OrderID == nil || *op.OrderID == 0 || s.paymentRepo == nil || s.walletSvc == nil {
		return false, false, nil
	}
	orderID := *op.OrderID
	debitedAmount := op.Amount.Decimal.Round(2)
	if debitedAmount.LessThanOrEqual(decimal.Zero) {
		return false, false, nil
	}

	planEvidence, planErr := s.planCheckouts.Ensure(orderID)
	guardErr := s.Guard.Ensure(context.Background(), orderID)

	var applied bool
	var shouldRollback bool
	var paidOrder *orderdomain.Order
	var paidPayment *paymentdomain.Payment
	var canceledOtherPayments []paymentdomain.Payment

	txErr := s.paymentRepo.WithinTransaction(func(tx paymentcontract.Transaction) error {
		currentOp, err := tx.Wallets().Wallets().GetUnifiedOpByOpID(op.OpID)
		if err != nil {
			return err
		}
		if currentOp == nil {
			return nil
		}
		switch currentOp.Status {
		case walletdomain.UnifiedOpStatusApplied:
			applied = true
			return nil
		case walletdomain.UnifiedOpStatusRollbackPending, walletdomain.UnifiedOpStatusRolledBack, walletdomain.UnifiedOpStatusCancelled:
			return nil
		}
		if currentOp.Status != walletdomain.UnifiedOpStatusDebited {
			return nil
		}

		preloaded, err := tx.Orders().GetByIDForUpdateWithChildren(orderID)
		if err != nil {
			return err
		}
		if preloaded == nil {
			shouldRollback = true
			return nil
		}
		lockedOrder := *preloaded
		now := time.Now()
		if lockedOrder.ParentID != nil ||
			lockedOrder.Status != constants.OrderStatusPendingPayment ||
			(lockedOrder.ExpiresAt != nil && !lockedOrder.ExpiresAt.After(now)) ||
			lockedOrder.WalletPaidAmount.Decimal.GreaterThan(decimal.Zero) {
			shouldRollback = true
			return nil
		}

		totalAmount := normalizeOrderAmount(lockedOrder.TotalAmount.Decimal)
		if debitedAmount.LessThan(totalAmount) {
			shouldRollback = true
			return nil
		}
		if planErr != nil || guardErr != nil || (planEvidence != nil && planEvidence.RequiresOnlinePayment) {
			shouldRollback = true
			return nil
		}
		if err := planEvidence.CheckLocked(&lockedOrder); err != nil {
			shouldRollback = true
			return nil
		}
		if err := s.Guard.Check(tx, &lockedOrder, now); err != nil {
			shouldRollback = true
			return nil
		}

		if _, err := orderapp.ApplyWalletBalance(s.walletSvc, tx, &lockedOrder, true, currentOp.Amount); err != nil {
			return err
		}
		if err := s.walletSvc.MarkUnifiedDebitAppliedInTx(tx.Wallets(), currentOp.OpID); err != nil {
			return err
		}

		walletPaidAmount := normalizeOrderAmount(lockedOrder.WalletPaidAmount.Decimal)
		createdPayment := &paymentdomain.Payment{
			OrderID:         lockedOrder.ID,
			ChannelID:       0,
			ProviderType:    constants.PaymentProviderWallet,
			ChannelType:     constants.PaymentChannelTypeBalance,
			InteractionMode: constants.PaymentInteractionBalance,
			Amount:          money.FromDecimal(walletPaidAmount),
			FeeRate:         money.FromDecimal(decimal.Zero),
			FixedFee:        money.FromDecimal(decimal.Zero),
			FeeAmount:       money.FromDecimal(decimal.Zero),
			FeePolicy:       constants.PaymentFeePolicyNone,
			Currency:        lockedOrder.Currency,
			Status:          constants.PaymentStatusSuccess,
			CreatedAt:       now,
			UpdatedAt:       now,
			PaidAt:          &now,
		}
		if err := tx.Payments().Create(createdPayment); err != nil {
			return err
		}
		orderPayments, listErr := tx.Payments().ListByOrderID(lockedOrder.ID)
		if listErr != nil {
			return listErr
		}
		if _, err := tx.Payments().SupersedePendingByOrderID(lockedOrder.ID, createdPayment.ID, now); err != nil {
			return err
		}
		canceledOtherPayments = collectCancelablePendingPayments(orderPayments, createdPayment.ID)
		if err := s.markOrderPaid(tx, &lockedOrder, now); err != nil {
			return err
		}
		if s.resellerAccounting != nil {
			if err := s.resellerAccounting.PostOrderProfit(tx.ResellerAccounting(), &lockedOrder, createdPayment); err != nil {
				return err
			}
		}

		applied = true
		paidOrder = &lockedOrder
		paidPayment = createdPayment
		return nil
	})
	if txErr != nil {
		return false, false, txErr
	}
	if applied && paidOrder != nil && paidPayment != nil {
		s.scheduleCancelSupersededPayments(canceledOtherPayments, paidOrder.OrderNo, "order_paid_by_wallet")
		log := paymentLogger("order_id", paidOrder.ID, "payment_id", paidPayment.ID, "op_id", op.OpID)
		log.Infow("unified_wallet_recovery_order_paid",
			"order_id", paidOrder.ID,
			"payment_id", paidPayment.ID,
			"wallet_paid_amount", paidOrder.WalletPaidAmount.String(),
		)
		s.enqueueOrderPaidAsync(paidOrder, paidPayment, log)
	}
	return applied, shouldRollback, nil
}

const gatewayCancelTimeout = 6 * time.Second

// GatewayCancelTarget 描述需要在 DB 事务外通知支付网关取消的单个待支付快照。
type GatewayCancelTarget struct {
	PaymentID         uint
	OrderID           uint
	OrderNo           string
	ChannelID         uint
	ProviderType      string
	ChannelType       string
	ProviderRef       string
	GatewayOrderNo    string
	FrozenEnvironment string
}

// CancelGatewayPayment 在 DB 事务外对单笔支持 GatewayCanceler 的支付单执行 S2S 关单。
// - 若网关未实现 GatewayCanceler，直接跳过返回 nil；
// - 若上游明确返回已支付冲突（ErrGatewayCancelAlreadyPaid），记录高优先级告警并原样返回，绝不静默吞掉；
// - 若网络超时或 5xx 等临时失败，记录结构化告警日志并返回错误，调用方在异步场景下不会阻塞本地事务。
func (s *PaymentService) CancelGatewayPayment(ctx context.Context, target GatewayCancelTarget, reason string) error {
	if s == nil || s.paymentProviderRegistry == nil || s.channelRepo == nil {
		return nil
	}
	providerRef := strings.TrimSpace(target.ProviderRef)
	if providerRef == "" || target.ChannelID == 0 {
		return nil
	}
	log := paymentLogger(
		"payment_id", target.PaymentID,
		"order_id", target.OrderID,
		"order_no", strings.TrimSpace(target.OrderNo),
		"channel_id", target.ChannelID,
		"provider_type", strings.TrimSpace(target.ProviderType),
		"channel_type", strings.TrimSpace(target.ChannelType),
		"provider_ref", providerRef,
		"cancel_reason", strings.TrimSpace(reason),
	)

	channel, err := s.channelRepo.GetByID(target.ChannelID)
	if err != nil {
		log.Warnw("payment_gateway_cancel_channel_fetch_failed", "error", err)
		return err
	}
	if channel == nil {
		log.Warnw("payment_gateway_cancel_channel_not_found")
		return nil
	}

	provider, ok := s.paymentProviderRegistry.Lookup(channel.ProviderType, channel.ChannelType)
	if !ok {
		return nil
	}
	canceler, ok := provider.(paymentcontract.GatewayCanceler)
	if !ok {
		return nil
	}

	frozenEnv := strings.ToLower(strings.TrimSpace(target.FrozenEnvironment))
	if frozenEnv == "live" || frozenEnv == "sandbox" {
		if channelEnv := channel.ResolvePaymentEnvironment(); (channelEnv == "live" || channelEnv == "sandbox") && channelEnv != frozenEnv {
			log.Warnw("payment_gateway_cancel_env_mismatch_skipped",
				"frozen_env", frozenEnv,
				"channel_env", channelEnv,
			)
			return paymentcontract.ErrGatewayEnvMismatch
		}
	}

	validateParam := channel.InteractionMode
	if !strings.EqualFold(strings.TrimSpace(channel.ProviderType), constants.PaymentProviderOfficial) {
		validateParam = strings.ToLower(strings.TrimSpace(channel.ChannelType))
	}
	if err := canceler.ValidateConfig(channel.ConfigJSON, validateParam); err != nil {
		log.Warnw("payment_gateway_cancel_config_invalid", "error", err)
		return err
	}

	if ctx == nil {
		ctx = context.Background()
	}
	cancelCtx, cancel := context.WithTimeout(ctx, gatewayCancelTimeout)
	defer cancel()

	idempotencyKey := "cancel:" + providerRef
	if target.PaymentID > 0 {
		idempotencyKey = fmt.Sprintf("cancel:%d:%s", target.PaymentID, providerRef)
	}
	cancelInput := paymentcontract.GatewayCancelInput{
		PaymentID:      target.PaymentID,
		OrderID:        target.OrderID,
		OrderNo:        pickFirstNonEmpty(target.GatewayOrderNo, target.OrderNo),
		ProviderRef:    providerRef,
		ChannelType:    channel.ChannelType,
		Reason:         strings.TrimSpace(reason),
		IdempotencyKey: idempotencyKey,
	}

	if err := canceler.CancelPayment(cancelCtx, channel.ConfigJSON, cancelInput); err != nil {
		if errors.Is(err, paymentcontract.ErrGatewayCancelAlreadyPaid) {
			log.Warnw("payment_gateway_cancel_already_paid_conflict", "error", err)
			return err
		}
		log.Warnw("payment_gateway_cancel_failed", "error", err)
		return err
	}
	log.Infow("payment_gateway_cancel_success")
	return nil
}

// CancelOrderGatewayPayments 实现订单模块的 GatewayPaymentCanceler 端口：
// 在订单取消/超时关单事务提交后，于事务外异步调度 S2S 关单，绝不阻塞本地关单。
func (s *PaymentService) CancelOrderGatewayPayments(payments []ordercontract.CanceledPaymentSnapshot, reason string) {
	if s == nil || len(payments) == 0 {
		return
	}
	targets := make([]GatewayCancelTarget, 0, len(payments))
	for _, p := range payments {
		if strings.TrimSpace(p.ProviderRef) == "" || p.ChannelID == 0 {
			continue
		}
		targets = append(targets, GatewayCancelTarget{
			PaymentID:         p.PaymentID,
			OrderID:           p.OrderID,
			OrderNo:           strings.TrimSpace(p.OrderNo),
			ChannelID:         p.ChannelID,
			ProviderType:      strings.TrimSpace(p.ProviderType),
			ChannelType:       strings.TrimSpace(p.ChannelType),
			ProviderRef:       strings.TrimSpace(p.ProviderRef),
			GatewayOrderNo:    strings.TrimSpace(p.GatewayOrderNo),
			FrozenEnvironment: strings.TrimSpace(p.FrozenEnvironment),
		})
	}
	s.scheduleCancelGatewayTargets(targets, reason)
}

// WaitGatewayCancelTasks 等待全部已提交的异步 S2S 关单任务完成（主要用于确定性测试）。
func (s *PaymentService) WaitGatewayCancelTasks() {
	if s == nil || s.gatewayCancelRunner == nil {
		return
	}
	s.gatewayCancelRunner.Wait()
}

func (s *PaymentService) scheduleCancelSupersededPayments(payments []paymentdomain.Payment, orderNo string, reason string) {
	if s == nil || len(payments) == 0 {
		return
	}
	targets := make([]GatewayCancelTarget, 0, len(payments))
	for _, p := range payments {
		ref := strings.TrimSpace(p.ProviderRef)
		if ref == "" || p.ChannelID == 0 {
			continue
		}
		targets = append(targets, GatewayCancelTarget{
			PaymentID:         p.ID,
			OrderID:           p.OrderID,
			OrderNo:           strings.TrimSpace(orderNo),
			ChannelID:         p.ChannelID,
			ProviderType:      strings.TrimSpace(p.ProviderType),
			ChannelType:       strings.TrimSpace(p.ChannelType),
			ProviderRef:       ref,
			GatewayOrderNo:    strings.TrimSpace(p.GatewayOrderNo),
			FrozenEnvironment: p.FrozenPaymentEnvironment(),
		})
	}
	s.scheduleCancelGatewayTargets(targets, reason)
}

func (s *PaymentService) scheduleCancelGatewayTargets(targets []GatewayCancelTarget, reason string) {
	if s == nil || s.paymentProviderRegistry == nil || s.channelRepo == nil || len(targets) == 0 {
		return
	}
	seen := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		ref := strings.TrimSpace(target.ProviderRef)
		if ref == "" || target.ChannelID == 0 {
			continue
		}
		// 快速过滤仅支持 GatewayCanceler 的 provider，避免为不支持关单的渠道投递无意义异步任务。
		if target.ProviderType != "" {
			p, ok := s.paymentProviderRegistry.Lookup(target.ProviderType, target.ChannelType)
			if !ok {
				continue
			}
			if _, ok := p.(paymentcontract.GatewayCanceler); !ok {
				continue
			}
		}
		dedupKey := fmt.Sprintf("%d:%s", target.ChannelID, ref)
		if _, exists := seen[dedupKey]; exists {
			continue
		}
		seen[dedupKey] = struct{}{}

		t := target
		taskName := fmt.Sprintf("gateway_cancel:%d:%s", t.PaymentID, ref)
		if s.gatewayCancelRunner != nil {
			s.gatewayCancelRunner.Submit(taskName, func(ctx context.Context) error {
				return s.CancelGatewayPayment(ctx, t, reason)
			})
		} else {
			_ = s.CancelGatewayPayment(context.Background(), t, reason)
		}
	}
}

func collectCancelablePendingPayments(payments []paymentdomain.Payment, excludePaymentID uint) []paymentdomain.Payment {
	if len(payments) == 0 {
		return nil
	}
	var out []paymentdomain.Payment
	for _, p := range payments {
		if p.ID == excludePaymentID {
			continue
		}
		if p.Status != constants.PaymentStatusInitiated && p.Status != constants.PaymentStatusPending {
			continue
		}
		if strings.TrimSpace(p.ProviderRef) == "" || p.ChannelID == 0 {
			continue
		}
		out = append(out, p)
	}
	return out
}

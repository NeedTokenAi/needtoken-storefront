package paymentguard

import (
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
)

// PaymentLister 仅读取订单关联支付记录的最小存储端口。
type PaymentLister interface {
	ListByOrderID(orderID uint) ([]paymentdomain.Payment, error)
}

// Guard 基于订单已成功支付单的冻结环境（live / sandbox / wallet）执行 fail-closed 校验，
// 防止沙箱支付单或未验证支付单触发真实上游采购。
type Guard struct {
	payments PaymentLister
}

var _ procurementcontract.PaymentEnvironmentGuard = (*Guard)(nil)

// New 创建上游采购支付环境守卫。
func New(payments PaymentLister) *Guard {
	return &Guard{payments: payments}
}

// AllowUpstreamProcurement 解析父订单（或单订单）全部支付记录并判定是否放行真实上游采购。
func (g *Guard) AllowUpstreamProcurement(orderID uint, parentOrderID *uint) (bool, string, error) {
	if g == nil || g.payments == nil {
		return false, paymentdomain.UpstreamProcurementBlockedCode + ": payment_store_unavailable", nil
	}
	payOrderID := orderID
	if parentOrderID != nil && *parentOrderID > 0 {
		payOrderID = *parentOrderID
	}
	if payOrderID == 0 {
		return false, paymentdomain.UpstreamProcurementBlockedCode + ": missing_order_id", nil
	}
	payments, err := g.payments.ListByOrderID(payOrderID)
	if err != nil {
		return false, "", err
	}
	allowed, reason := paymentdomain.EvaluateUpstreamProcurementEligibility(payments)
	return allowed, reason, nil
}

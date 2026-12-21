package paidfulfillment

import (
	"context"
	"errors"
	"time"

	"github.com/dujiao-next/internal/logger"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	"github.com/google/uuid"
)

type Creator interface{ CreateForOrder(orderID uint) error }
type ReservationConfirmer interface {
	ConfirmPaidOrder(context.Context, uint) error
}

// AutoFulfillOrderScanner 扫描已支付但尚未生成交付记录的本地 auto 订单 ID 列表。
type AutoFulfillOrderScanner interface {
	ListPendingAutoFulfillOrderIDs(limit int) ([]uint, error)
}

// AutoFulfiller 幂等执行本地 auto 卡密自动发货。
type AutoFulfiller interface {
	AutoFulfill(orderID uint) error
}

type Service struct {
	payments           paymentcontract.Store
	procurements       Creator
	reservations       ReservationConfirmer
	autoFulfillScanner AutoFulfillOrderScanner
	autoFulfiller      AutoFulfiller
}

func New(payments paymentcontract.Store, procurements Creator, confirmations ...ReservationConfirmer) *Service {
	s := &Service{payments: payments, procurements: procurements}
	if len(confirmations) > 0 {
		s.reservations = confirmations[0]
	}
	return s
}

// WithAutoFulfillFallback 为无队列/容器重启场景配置本地 auto 卡密自动发货兜底补偿。
func (s *Service) WithAutoFulfillFallback(scanner AutoFulfillOrderScanner, fulfiller AutoFulfiller) *Service {
	if s == nil {
		return nil
	}
	s.autoFulfillScanner = scanner
	s.autoFulfiller = fulfiller
	return s
}

// RecoverPaidFulfillment is independent of Redis. Acknowledge the durable paid
// event only after all required procurement rows exist. Leases and unique keys
// allow overlapping API/worker processes and recover interrupted dispatches.
func (s *Service) RecoverPaidFulfillment() error {
	if s == nil {
		return nil
	}
	var errs []error
	if s.payments != nil && s.procurements != nil {
		now := time.Now()
		if err := s.payments.BackfillPaidFulfillment(now, 200); err != nil {
			return err
		}
		events, err := s.payments.ListPendingPaidFulfillment(now, 200)
		if err != nil {
			return err
		}
		for _, event := range events {
			leaseID := uuid.NewString()
			claimed, err := s.payments.ClaimPaidFulfillment(event.OrderID, leaseID, time.Now())
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if !claimed {
				continue
			}

			orderPayments, payErr := s.payments.ListByOrderID(event.OrderID)
			if payErr != nil {
				errs = append(errs, payErr)
				if finishErr := s.payments.FinishPaidFulfillment(event.OrderID, leaseID, false, time.Now()); finishErr != nil {
					errs = append(errs, finishErr)
				}
				continue
			}

			allowed, blockReason := paymentdomain.EvaluateUpstreamProcurementEligibility(orderPayments)
			if !allowed {
				// 沙箱/未验证支付单绝不向真实上游确认稀缺预留或发起正式采购；
				// 仅安全触发本地 CreateForOrder 留存终态 rejected 审计单并收敛 outbox。
				logger.Warnw("sandbox_payment_upstream_blocked",
					"stage", "paid_fulfillment_outbox",
					"order_id", event.OrderID,
					"reason", blockReason,
				)
				err = s.procurements.CreateForOrder(event.OrderID)
			} else {
				var orderSnapshot *orderdomain.Order
				var reqCount int
				loadErr := s.payments.WithinTransaction(func(tx paymentcontract.Transaction) error {
					order, e := tx.Orders().GetByIDForUpdateWithChildren(event.OrderID)
					if e != nil {
						return e
					}
					orderSnapshot = order
					if order == nil {
						return nil
					}
					reqs, e := paymentcontract.CheckoutRequirements(order)
					if e != nil {
						return e
					}
					reqCount = len(reqs)
					return nil
				})
				if loadErr != nil {
					err = loadErr
				} else if s.reservations != nil {
					err = s.reservations.ConfirmPaidOrder(context.Background(), event.OrderID)
				} else if reqCount > 0 {
					// A missed integration must fail closed for an explicitly scarce
					// order rather than turn an absent confirmer into permission.
					err = paymentcontract.ErrReservationUnavailable
				}
				if err == nil {
					// 若全单所有 upstream 子单仍在等待买家付款后填表，则跳过推单并收敛本次 outbox，
					// 待买家提交表单时再原子重激活 outbox 并秒级推单，避免后台轮询空转。
					if orderSnapshot == nil || orderapp.HasReadyUpstreamItems(orderSnapshot) {
						err = s.procurements.CreateForOrder(event.OrderID)
					}
				}
			}

			completed := err == nil || errors.Is(err, procurementcontract.ErrExists)
			if !completed {
				errs = append(errs, err)
			}
			if err := s.payments.FinishPaidFulfillment(event.OrderID, leaseID, completed, time.Now()); err != nil {
				errs = append(errs, err)
			}
		}
	}

	if s.autoFulfillScanner != nil && s.autoFulfiller != nil {
		if err := s.recoverPendingAutoFulfillments(); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (s *Service) recoverPendingAutoFulfillments() error {
	orderIDs, err := s.autoFulfillScanner.ListPendingAutoFulfillOrderIDs(50)
	if err != nil {
		return err
	}
	var errs []error
	for _, orderID := range orderIDs {
		if orderID == 0 {
			continue
		}
		if err := s.autoFulfiller.AutoFulfill(orderID); err != nil {
			logger.Warnw("paid_fulfillment_auto_recover_failed",
				"order_id", orderID,
				"error", err,
			)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

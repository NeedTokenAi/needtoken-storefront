package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/modules/catalog/product/manualform"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	"github.com/dujiao-next/internal/shared/reservationterms"

	"github.com/google/uuid"
)

// CreateForOrder 为已支付订单创建采购单（上游交付类型）
func (s *Service) CreateForOrder(orderID uint) error {
	order, err := s.orderRepo.GetByID(orderID)
	if err != nil {
		return fmt.Errorf("load order: %w", err)
	}
	if order == nil {
		return procurementcontract.ErrOrderNotFound
	}

	// 父订单有子订单：遍历子订单。单个子订单失败不能挡住其余子订单的采购。
	if order.ParentID == nil && len(order.Children) > 0 {
		var errs []error
		for i := range order.Children {
			child := &order.Children[i]
			if !s.hasUpstreamItems(child) {
				continue
			}
			if err := s.createProcurementForSingleOrder(child); err != nil && !errors.Is(err, procurementcontract.ErrExists) {
				logger.Warnw("procurement_create_child_failed",
					"parent_order_id", orderID,
					"child_order_id", child.ID,
					"error", err,
				)
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}

	// 单订单
	if !s.hasUpstreamItems(order) {
		return nil
	}
	return s.createProcurementForSingleOrder(order)
}

// createProcurementForSingleOrder 为单个订单创建采购单
func (s *Service) createProcurementForSingleOrder(order *procurementdomain.LocalOrder) error {
	// 检查是否已存在
	existing, err := s.procRepo.GetByLocalOrderID(order.ID)
	if err != nil {
		return fmt.Errorf("check existing procurement: %w", err)
	}
	if existing != nil {
		return procurementcontract.ErrExists
	}

	if len(order.Items) == 0 {
		return fmt.Errorf("order %d has no items", order.ID)
	}
	item := order.Items[0]

	// 查找商品映射
	frozen, err := reservationterms.ParseFrozen(item.SKUSnapshot)
	if err != nil {
		return fmt.Errorf("invalid frozen checkout reservation: %w", err)
	}
	connectionID := frozen.ConnectionID
	_, planConnectionID, _, hasPlanTerms, planErr := procurementdomain.FrozenPlanProcurement(item.SKUSnapshot)
	if planErr != nil {
		return fmt.Errorf("invalid frozen API plan checkout: %w", planErr)
	}
	if frozen.Required {
		if item.Quantity != 1 {
			return fmt.Errorf("scarce quantity requires review")
		}
	} else if hasPlanTerms {
		if order.UserID == 0 || item.Quantity != 1 {
			return fmt.Errorf("API plan requires a member order with quantity 1")
		}
		connectionID = planConnectionID
	} else {
		var found bool
		connectionID, found, err = s.mappingRepo.FindConnectionID(item.ProductID)
		if err != nil {
			return fmt.Errorf("lookup product mapping: %w", err)
		}
		if !found {
			return fmt.Errorf("no product mapping for product %d", item.ProductID)
		}
	}

	blockedBySandbox := false
	blockReason := ""
	if s.paymentGuard != nil {
		allowed, reason, guardErr := s.paymentGuard.AllowUpstreamProcurement(order.ID, order.ParentID)
		if guardErr != nil {
			logger.Warnw("procurement_payment_environment_check_failed",
				"local_order_id", order.ID,
				"local_order_no", order.OrderNo,
				"error", guardErr,
			)
		} else if !allowed {
			blockedBySandbox = true
			blockReason = strings.TrimSpace(reason)
			if blockReason == "" {
				blockReason = "sandbox_payment_upstream_blocked: payment_environment_not_live"
			}
		}
	}

	procOrder := &procurementdomain.Order{
		ConnectionID:    connectionID,
		LocalOrderID:    order.ID,
		LocalOrderNo:    order.OrderNo,
		Status:          constants.ProcurementStatusPending,
		LocalSellAmount: order.TotalAmount,
		Currency:        order.Currency,
		TraceID:         uuid.NewString(),
	}
	if blockedBySandbox {
		procOrder.Status = constants.ProcurementStatusRejected
		procOrder.ErrorMessage = blockReason
	}

	if err := s.procRepo.Create(procOrder); err != nil {
		return fmt.Errorf("create procurement order: %w", err)
	}

	if blockedBySandbox {
		logger.Warnw("sandbox_payment_upstream_blocked",
			"stage", "procurement_create",
			"procurement_order_id", procOrder.ID,
			"local_order_id", order.ID,
			"local_order_no", order.OrderNo,
			"connection_id", connectionID,
			"reason", blockReason,
		)
		s.rollbackLocalOrderOnProcurementFailure(procOrder, blockReason)
		return nil
	}

	logger.Infow("procurement_order_created",
		"procurement_order_id", procOrder.ID,
		"local_order_id", order.ID,
		"connection_id", connectionID,
	)

	// 入队提交任务；无队列模式下降级为受控异步提交（DB 补偿循环兜底重试）
	if s.queue != nil {
		if err := s.queue.EnqueueSubmit(procOrder.ID, 0); err != nil {
			logger.Warnw("procurement_enqueue_submit_failed",
				"procurement_order_id", procOrder.ID,
				"error", err,
			)
			if errors.Is(err, procurementcontract.ErrQueueDisabled) && s.enableAsyncSubmitFallback && s.fallbackSubmitRunner != nil {
				procID := procOrder.ID
				s.fallbackSubmitRunner.Submit(fmt.Sprintf("procurement_submit:%d", procID), func(_ context.Context) error {
					return s.SubmitToUpstream(procID)
				})
			}
		}
	} else if s.enableAsyncSubmitFallback && s.fallbackSubmitRunner != nil {
		procID := procOrder.ID
		s.fallbackSubmitRunner.Submit(fmt.Sprintf("procurement_submit:%d", procID), func(_ context.Context) error {
			return s.SubmitToUpstream(procID)
		})
	}

	return nil
}

// hasUpstreamItems 检查订单是否包含已就绪（无需等待付款后填表）的上游交付类型商品
func (s *Service) hasUpstreamItems(order *procurementdomain.LocalOrder) bool {
	hasUpstream := false
	for _, item := range order.Items {
		if manualform.NeedsPostPaySubmission(item.ManualFormSchemaSnapshotJSON, item.ManualFormSubmissionJSON, item.SKUSnapshot) {
			return false
		}
		if strings.TrimSpace(item.FulfillmentType) == constants.FulfillmentTypeUpstream {
			hasUpstream = true
		}
	}
	return hasUpstream
}

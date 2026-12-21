package application

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/modules/catalog/product/manualform"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

// SyncParentStatus 汇总父订单状态并写入
func SyncParentStatus(orderStore ordercontract.Store, parentID uint, now time.Time) (string, error) {
	if parentID == 0 {
		return "", nil
	}
	parent, err := orderStore.GetByID(parentID)
	if err != nil {
		return "", err
	}
	if parent == nil || parent.ParentID != nil {
		return "", nil
	}
	if parent.Status == constants.OrderStatusCanceled {
		return parent.Status, nil
	}
	newStatus := CalcParentStatus(parent.Children, parent.Status)
	if newStatus == "" || newStatus == parent.Status {
		return parent.Status, nil
	}
	updates := map[string]interface{}{
		"updated_at": now,
	}
	if err := orderStore.UpdateStatus(parent.ID, newStatus, updates); err != nil {
		return "", err
	}
	return newStatus, nil
}

func CalcParentStatus(children []orderdomain.Order, currentStatus string) string {
	if len(children) == 0 {
		return currentStatus
	}
	var deliveredCount int
	var completedCount int
	var canceledCount int
	var refundedCount int
	var partiallyRefundedCount int
	var paidCount int
	var pendingCount int
	var fulfillingCount int
	for _, child := range children {
		switch strings.ToLower(strings.TrimSpace(child.Status)) {
		case constants.OrderStatusCanceled:
			canceledCount++
		case constants.OrderStatusRefunded:
			refundedCount++
		case constants.OrderStatusPartiallyRefunded:
			partiallyRefundedCount++
		case constants.OrderStatusCompleted:
			completedCount++
		case constants.OrderStatusDelivered:
			deliveredCount++
		case constants.OrderStatusPaid:
			paidCount++
		case constants.OrderStatusFulfilling:
			fulfillingCount++
		case constants.OrderStatusPendingPayment:
			pendingCount++
		}
	}
	if canceledCount == len(children) {
		return constants.OrderStatusCanceled
	}
	if refundedCount == len(children) {
		return constants.OrderStatusRefunded
	}
	if refundedCount > 0 || partiallyRefundedCount > 0 {
		return constants.OrderStatusPartiallyRefunded
	}
	if completedCount == len(children) {
		return constants.OrderStatusCompleted
	}
	if deliveredCount+completedCount == len(children) {
		return constants.OrderStatusDelivered
	}
	if deliveredCount+completedCount > 0 {
		return constants.OrderStatusPartiallyDelivered
	}
	if fulfillingCount > 0 {
		return constants.OrderStatusFulfilling
	}
	if paidCount > 0 {
		return constants.OrderStatusPaid
	}
	if pendingCount > 0 {
		return constants.OrderStatusPendingPayment
	}
	return currentStatus
}

// SubmitPostPayManualFormInput 付款后交付表单提交输入。
type SubmitPostPayManualFormInput struct {
	OrderID        uint
	ManualFormData map[string]jsonmap.JSON
	Source         string // member | guest | admin | ops
	Operator       string // 可选：客服/管理员标识（用于结构化审计日志）
	Reason         string // 可选：代补原因（用于结构化审计日志）
}

// HasPendingPostPayManualForm 判断订单（含父子拆单）是否存在尚未填写的付款后交付表单项。
func HasPendingPostPayManualForm(order *orderdomain.Order) bool {
	if order == nil {
		return false
	}
	if len(order.Children) > 0 {
		for i := range order.Children {
			if HasPendingPostPayManualForm(&order.Children[i]) {
				return true
			}
		}
		return false
	}
	for _, item := range order.Items {
		if manualform.NeedsPostPaySubmission(
			item.ManualFormSchemaSnapshotJSON,
			item.ManualFormSubmissionJSON,
			item.SKUSnapshotJSON,
		) {
			return true
		}
	}
	return false
}

// HasReadyUpstreamItems 判断订单（含父子拆单）是否存在已就绪（无需等待填表）的上游采购交付项。
func HasReadyUpstreamItems(order *orderdomain.Order) bool {
	if order == nil {
		return false
	}
	if len(order.Children) > 0 {
		for i := range order.Children {
			if HasReadyUpstreamItems(&order.Children[i]) {
				return true
			}
		}
		return false
	}
	if HasPendingPostPayManualForm(order) {
		return false
	}
	for _, item := range order.Items {
		if strings.TrimSpace(item.FulfillmentType) == constants.FulfillmentTypeUpstream {
			return true
		}
	}
	return false
}

// OrderManualFormStatus 计算订单级人工交付表单状态（not_required / pending_buyer / submitted）。
func OrderManualFormStatus(order *orderdomain.Order) string {
	if order == nil {
		return manualform.StatusNotRequired
	}
	statuses := make([]string, 0)
	if len(order.Children) > 0 {
		for _, child := range order.Children {
			for _, item := range child.Items {
				statuses = append(statuses, manualform.ItemManualFormStatus(
					item.ManualFormSchemaSnapshotJSON,
					item.ManualFormSubmissionJSON,
					item.SKUSnapshotJSON,
				))
			}
		}
	} else {
		for _, item := range order.Items {
			statuses = append(statuses, manualform.ItemManualFormStatus(
				item.ManualFormSchemaSnapshotJSON,
				item.ManualFormSubmissionJSON,
				item.SKUSnapshotJSON,
			))
		}
	}
	awaitingWindow := (order.PaidAt != nil || order.Status == constants.OrderStatusPaid || order.Status == constants.OrderStatusFulfilling) &&
		order.Status != constants.OrderStatusPendingPayment &&
		order.Status != constants.OrderStatusCanceled &&
		order.Status != constants.OrderStatusRefunded &&
		order.Status != constants.OrderStatusDelivered &&
		order.Status != constants.OrderStatusCompleted
	return manualform.ResolveOrderManualFormStatus(awaitingWindow, statuses)
}

type postPayTargetItem struct {
	ownerOrder *orderdomain.Order
	item       *orderdomain.OrderItem
}

type readyManualNotification struct {
	order  orderdomain.Order
	parent *orderdomain.Order
}

// SubmitPostPayManualForm 在单个行锁事务内校验并保存付款后交付表单，推进订单状态，
// 并原子写入 PaidFulfillmentEvent；事务提交后立即触发上游采购推单与待人工交付通知。
func (s *OrderService) SubmitPostPayManualForm(input SubmitPostPayManualFormInput) (*orderdomain.Order, error) {
	if input.OrderID == 0 {
		return nil, ErrOrderNotFound
	}
	now := time.Now()

	var (
		rootOrderID            uint
		rootOrderNo            string
		idempotentNoOp         bool
		needUpstreamDispatch   bool
		newlyReadyManualOrders []readyManualNotification
		updatedItemCount       int
	)

	err := s.orderStore.WithinTransaction(func(tx ordercontract.Transaction) error {
		orderRepo := tx.Orders()
		lockedOrder, err := orderRepo.GetByIDForUpdateWithChildren(input.OrderID)
		if err != nil {
			return ErrOrderFetchFailed
		}
		if lockedOrder == nil {
			return ErrOrderNotFound
		}
		if lockedOrder.ParentID != nil && *lockedOrder.ParentID > 0 {
			parent, err := orderRepo.GetByIDForUpdateWithChildren(*lockedOrder.ParentID)
			if err != nil {
				return ErrOrderFetchFailed
			}
			if parent == nil {
				return ErrOrderNotFound
			}
			lockedOrder = parent
		}
		rootOrderID = lockedOrder.ID
		rootOrderNo = lockedOrder.OrderNo

		if lockedOrder.PaidAt == nil || lockedOrder.Status == constants.OrderStatusPendingPayment {
			return ErrOrderNotPaid
		}
		if isPostPayLockedOrderStatus(lockedOrder.Status) {
			return ErrManualFormLocked
		}

		var targetOwners []*orderdomain.Order
		if len(lockedOrder.Children) > 0 {
			targetOwners = make([]*orderdomain.Order, 0, len(lockedOrder.Children))
			for i := range lockedOrder.Children {
				targetOwners = append(targetOwners, &lockedOrder.Children[i])
			}
		} else {
			targetOwners = []*orderdomain.Order{lockedOrder}
		}

		targets := make([]postPayTargetItem, 0)
		targetProductIDs := make(map[uint]struct{})
		targetOrderIDSet := make(map[uint]struct{})
		targetOrderIDs := make([]uint, 0)
		for _, owner := range targetOwners {
			for i := range owner.Items {
				item := &owner.Items[i]
				if !manualform.IsAfterPayment(item.ManualFormSchemaSnapshotJSON) ||
					!manualform.HasFields(item.ManualFormSchemaSnapshotJSON) {
					continue
				}
				if owner.Status != constants.OrderStatusPaid && owner.Status != constants.OrderStatusFulfilling {
					return ErrManualFormLocked
				}
				targets = append(targets, postPayTargetItem{
					ownerOrder: owner,
					item:       item,
				})
				targetProductIDs[item.ProductID] = struct{}{}
				if _, seen := targetOrderIDSet[owner.ID]; !seen {
					targetOrderIDSet[owner.ID] = struct{}{}
					targetOrderIDs = append(targetOrderIDs, owner.ID)
				}
			}
		}
		if len(targets) == 0 {
			return ErrManualFormNotRequired
		}

		normalizedSubs := make([]jsonmap.JSON, len(targets))
		allAlreadySubmitted := true
		allIdentical := true
		for i, target := range targets {
			rawSub := resolvePostPaySubmission(input.ManualFormData, target.item, targetProductIDs)
			_, normalizedSub, err := manualform.ValidateAndNormalize(target.item.ManualFormSchemaSnapshotJSON, rawSub)
			if err != nil {
				return err
			}
			normalizedSubs[i] = normalizedSub
			if manualform.HasSubmittedMarker(target.item.SKUSnapshotJSON) {
				if !manualFormSubmissionsEqual(target.item.ManualFormSubmissionJSON, normalizedSub) {
					allIdentical = false
				}
			} else {
				allAlreadySubmitted = false
				allIdentical = false
			}
		}

		if allAlreadySubmitted && allIdentical {
			idempotentNoOp = true
			return nil
		}

		hasFulfillment, err := tx.HasFulfillmentByOrderIDs(targetOrderIDs)
		if err != nil {
			return ErrOrderFetchFailed
		}
		if hasFulfillment {
			return ErrManualFormAlreadyDispatched
		}
		hasProcurement, err := tx.HasProcurementByOrderIDs(targetOrderIDs)
		if err != nil {
			return ErrOrderFetchFailed
		}
		if hasProcurement {
			return ErrManualFormAlreadyDispatched
		}

		for i, target := range targets {
			if manualform.HasSubmittedMarker(target.item.SKUSnapshotJSON) &&
				!manualFormSubmissionsEqual(target.item.ManualFormSubmissionJSON, normalizedSubs[i]) {
				return ErrManualFormAlreadySubmitted
			}
		}

		submittedAt := now.UTC().Format(time.RFC3339)
		touchedOwners := make(map[uint]*orderdomain.Order, len(targetOrderIDs))
		for i, target := range targets {
			if manualform.HasSubmittedMarker(target.item.SKUSnapshotJSON) {
				continue
			}
			skuSnapshot := cloneJSONMap(target.item.SKUSnapshotJSON)
			skuSnapshot[manualform.SKUSnapshotSubmittedAtKey] = submittedAt
			if err := orderRepo.UpdateOrderItemManualForm(target.item.ID, normalizedSubs[i], skuSnapshot, now); err != nil {
				return ErrOrderUpdateFailed
			}
			target.item.ManualFormSubmissionJSON = normalizedSubs[i]
			target.item.SKUSnapshotJSON = skuSnapshot
			touchedOwners[target.ownerOrder.ID] = target.ownerOrder
			updatedItemCount++
		}

		for _, owner := range targetOwners {
			if _, touched := touchedOwners[owner.ID]; !touched {
				continue
			}
			if HasPendingPostPayManualForm(owner) {
				continue
			}
			hasUpstream := false
			hasManual := false
			for _, item := range owner.Items {
				ft := strings.TrimSpace(item.FulfillmentType)
				if ft == constants.FulfillmentTypeUpstream {
					hasUpstream = true
				}
				if ft == "" || ft == constants.FulfillmentTypeManual {
					hasManual = true
				}
			}
			if owner.Status == constants.OrderStatusPaid && (hasUpstream || hasManual) {
				if err := orderRepo.UpdateStatus(owner.ID, constants.OrderStatusFulfilling, map[string]interface{}{
					"updated_at": now,
				}); err != nil {
					return ErrOrderUpdateFailed
				}
				owner.Status = constants.OrderStatusFulfilling
				owner.UpdatedAt = now
			}
			if hasUpstream {
				needUpstreamDispatch = true
			}
			if hasManual && owner.Status == constants.OrderStatusFulfilling {
				var parentCopy *orderdomain.Order
				if len(lockedOrder.Children) > 0 {
					copiedParent := *lockedOrder
					parentCopy = &copiedParent
				}
				newlyReadyManualOrders = append(newlyReadyManualOrders, readyManualNotification{
					order:  *owner,
					parent: parentCopy,
				})
			}
		}

		if len(lockedOrder.Children) > 0 {
			nextParentStatus := CalcParentStatus(lockedOrder.Children, lockedOrder.Status)
			if HasPendingPostPayManualForm(lockedOrder) && nextParentStatus == constants.OrderStatusFulfilling {
				nextParentStatus = constants.OrderStatusPaid
			}
			if nextParentStatus != "" && nextParentStatus != lockedOrder.Status {
				if err := orderRepo.UpdateStatus(lockedOrder.ID, nextParentStatus, map[string]interface{}{
					"updated_at": now,
				}); err != nil {
					return ErrOrderUpdateFailed
				}
				lockedOrder.Status = nextParentStatus
				lockedOrder.UpdatedAt = now
			}
		}

		if needUpstreamDispatch {
			if err := tx.RecordPaidFulfillment(lockedOrder.ID, now); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if !idempotentNoOp {
		logger.Infow("postpay_manual_form_submitted",
			"order_id", rootOrderID,
			"order_no", rootOrderNo,
			"source", strings.TrimSpace(input.Source),
			"operator", strings.TrimSpace(input.Operator),
			"reason", strings.TrimSpace(input.Reason),
			"updated_items", updatedItemCount,
			"upstream_dispatch", needUpstreamDispatch,
			"manual_notify_count", len(newlyReadyManualOrders),
		)
		if needUpstreamDispatch && s.procurementCreator != nil {
			if procErr := s.procurementCreator.CreateForOrder(rootOrderID); procErr != nil && !errors.Is(procErr, procurementcontract.ErrExists) {
				logger.Warnw("postpay_manual_form_procurement_dispatch_failed",
					"order_id", rootOrderID,
					"order_no", rootOrderNo,
					"error", procErr,
				)
			}
		}
		if s.manualFulfillmentNotifier != nil {
			for i := range newlyReadyManualOrders {
				item := newlyReadyManualOrders[i]
				s.manualFulfillmentNotifier.EnqueueManualFulfillmentPending(&item.order, item.parent)
			}
		}
	}

	refreshed, err := s.orderStore.GetByID(rootOrderID)
	if err != nil {
		return nil, ErrOrderFetchFailed
	}
	if refreshed == nil {
		return nil, ErrOrderNotFound
	}
	FillOrderItemsFromChildren(refreshed)
	return refreshed, nil
}

func isPostPayLockedOrderStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case constants.OrderStatusDelivered,
		constants.OrderStatusCompleted,
		constants.OrderStatusCanceled,
		constants.OrderStatusRefunded,
		constants.OrderStatusPartiallyRefunded:
		return true
	default:
		return false
	}
}

func resolvePostPaySubmission(manualFormData map[string]jsonmap.JSON, item *orderdomain.OrderItem, targetProductIDs map[uint]struct{}) jsonmap.JSON {
	if len(manualFormData) == 0 || item == nil {
		return jsonmap.JSON{}
	}
	if item.ProductID > 0 {
		itemKey := orderdomain.ItemKey(item.ProductID, item.SKUID)
		if sub, ok := manualFormData[itemKey]; ok {
			if sub == nil {
				return jsonmap.JSON{}
			}
			return sub
		}
		productKey := strconv.FormatUint(uint64(item.ProductID), 10)
		if sub, ok := manualFormData[productKey]; ok {
			if sub == nil {
				return jsonmap.JSON{}
			}
			return sub
		}
	}
	if item.ID > 0 {
		prefixedItemKey := "item:" + strconv.FormatUint(uint64(item.ID), 10)
		if sub, ok := manualFormData[prefixedItemKey]; ok {
			if sub == nil {
				return jsonmap.JSON{}
			}
			return sub
		}
		if _, collidesWithProduct := targetProductIDs[item.ID]; !collidesWithProduct {
			rawItemKey := strconv.FormatUint(uint64(item.ID), 10)
			if sub, ok := manualFormData[rawItemKey]; ok {
				if sub == nil {
					return jsonmap.JSON{}
				}
				return sub
			}
		}
	}
	return jsonmap.JSON{}
}

func cloneJSONMap(src jsonmap.JSON) jsonmap.JSON {
	out := make(jsonmap.JSON, len(src)+1)
	for k, v := range src {
		out[k] = v
	}
	return out
}

func manualFormSubmissionsEqual(existing jsonmap.JSON, incoming jsonmap.JSON) bool {
	return reflect.DeepEqual(canonicalizeJSONForCompare(existing), canonicalizeJSONForCompare(incoming))
}

func canonicalizeJSONForCompare(src jsonmap.JSON) interface{} {
	if len(src) == 0 {
		return map[string]interface{}{}
	}
	raw, err := json.Marshal(src)
	if err != nil {
		return src
	}
	var decoded interface{}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return src
	}
	if decoded == nil {
		return map[string]interface{}{}
	}
	return decoded
}

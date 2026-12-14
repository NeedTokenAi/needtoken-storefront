package application

import (
	"context"
	"strings"

	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
)

// WithAcquiringOps 挂载收款支付流水、主动刷新查单与回调日志桥接端口。
func (s *Service) WithAcquiringOps(store opscontract.AcquiringOpsStore) *Service {
	s.acquiringOps = store
	return s
}

func (s *Service) ListAcquiringPayments(filter opscontract.AcquiringPaymentsFilter) (*opscontract.AcquiringPaymentsResult, error) {
	if s.acquiringOps == nil {
		return nil, opscontract.ErrNotConfigured
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	if filter.PageSize > 200 {
		filter.PageSize = 200
	}
	filter.ProviderType = strings.ToLower(strings.TrimSpace(filter.ProviderType))
	filter.Status = strings.ToLower(strings.TrimSpace(filter.Status))
	filter.OrderNo = strings.TrimSpace(filter.OrderNo)
	filter.ProviderRef = strings.TrimSpace(filter.ProviderRef)
	filter.PaymentEnvironment = strings.ToLower(strings.TrimSpace(filter.PaymentEnvironment))
	return s.acquiringOps.ListAcquiringPayments(filter)
}

func (s *Service) RefreshAcquiringPayment(ctx context.Context, id uint) (*opscontract.AcquiringPayment, error) {
	if s.acquiringOps == nil {
		return nil, opscontract.ErrNotConfigured
	}
	if id == 0 {
		return nil, opscontract.ErrInvalidInput
	}
	return s.acquiringOps.RefreshAcquiringPayment(ctx, id)
}

func (s *Service) ListAcquiringWebhookLogs(filter opscontract.AcquiringWebhookLogsFilter) (*opscontract.AcquiringWebhookLogsResult, error) {
	if s.acquiringOps == nil {
		return nil, opscontract.ErrNotConfigured
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.PageSize <= 0 {
		filter.PageSize = 20
	}
	if filter.PageSize > 200 {
		filter.PageSize = 200
	}
	filter.ProviderType = strings.ToLower(strings.TrimSpace(filter.ProviderType))
	filter.OrderNo = strings.TrimSpace(filter.OrderNo)
	filter.EventID = strings.TrimSpace(filter.EventID)
	filter.VerifyStatus = strings.ToLower(strings.TrimSpace(filter.VerifyStatus))
	return s.acquiringOps.ListAcquiringWebhookLogs(filter)
}

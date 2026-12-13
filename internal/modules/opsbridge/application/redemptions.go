package application

import (
	"strings"

	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
)

// WithRedemptions 挂载核销卡密（CDK）OPS 管理桥接存储。
func (s *Service) WithRedemptions(store opscontract.RedemptionStore) *Service {
	s.redemptions = store
	return s
}

func (s *Service) ListRedemptions(filter redemptioncontract.VoucherListFilter) (*redemptioncontract.VoucherListResult, error) {
	if s.redemptions == nil {
		return nil, opscontract.ErrNotConfigured
	}
	return s.redemptions.ListRedemptions(filter)
}

func (s *Service) ListRedemptionBatches(filter redemptioncontract.BatchListFilter) (*redemptioncontract.BatchListResult, error) {
	if s.redemptions == nil {
		return nil, opscontract.ErrNotConfigured
	}
	return s.redemptions.ListRedemptionBatches(filter)
}

func (s *Service) GenerateRedemptions(input redemptioncontract.GenerateInput) (*redemptioncontract.GenerateResult, error) {
	if s.redemptions == nil {
		return nil, opscontract.ErrNotConfigured
	}
	if input.ProductID == 0 || input.SKUID == 0 || input.Quantity < 1 || input.Quantity > redemptioncontract.MaxGenerateQuantity {
		return nil, opscontract.ErrInvalidInput
	}
	env := strings.ToLower(strings.TrimSpace(input.PaymentEnvironment))
	if env != "live" && env != "sandbox" {
		return nil, opscontract.ErrInvalidInput
	}
	input.PaymentEnvironment = env
	return s.redemptions.GenerateRedemptions(input)
}

func (s *Service) VoidRedemption(id uint, reason string) (*redemptioncontract.VoucherSummary, error) {
	if s.redemptions == nil {
		return nil, opscontract.ErrNotConfigured
	}
	if id == 0 {
		return nil, opscontract.ErrInvalidInput
	}
	return s.redemptions.VoidRedemption(id, strings.TrimSpace(reason))
}

func (s *Service) VoidRedemptionBatch(batchNo, reason string) (*redemptioncontract.VoidBatchResult, error) {
	if s.redemptions == nil {
		return nil, opscontract.ErrNotConfigured
	}
	trimmed := strings.TrimSpace(batchNo)
	if trimmed == "" {
		return nil, opscontract.ErrInvalidInput
	}
	return s.redemptions.VoidRedemptionBatch(trimmed, strings.TrimSpace(reason))
}

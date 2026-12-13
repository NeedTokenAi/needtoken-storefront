package contract

import (
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
)

// VoidRedemptionInput OPS 单张或按批次作废核销卡密请求体。
type VoidRedemptionInput struct {
	VoidReason string `json:"void_reason"`
}

// RedemptionStore 定义 opsbridge 调用核销卡密管理用例的窄端口。
type RedemptionStore interface {
	ListRedemptions(filter redemptioncontract.VoucherListFilter) (*redemptioncontract.VoucherListResult, error)
	ListRedemptionBatches(filter redemptioncontract.BatchListFilter) (*redemptioncontract.BatchListResult, error)
	GenerateRedemptions(input redemptioncontract.GenerateInput) (*redemptioncontract.GenerateResult, error)
	VoidRedemption(id uint, reason string) (*redemptioncontract.VoucherSummary, error)
	VoidRedemptionBatch(batchNo, reason string) (*redemptioncontract.VoidBatchResult, error)
}

// RedemptionHandler 供 opsbridge HTTP Handler 调用的核销卡密管理接口。
type RedemptionHandler interface {
	ListRedemptions(filter redemptioncontract.VoucherListFilter) (*redemptioncontract.VoucherListResult, error)
	ListRedemptionBatches(filter redemptioncontract.BatchListFilter) (*redemptioncontract.BatchListResult, error)
	GenerateRedemptions(input redemptioncontract.GenerateInput) (*redemptioncontract.GenerateResult, error)
	VoidRedemption(id uint, reason string) (*redemptioncontract.VoucherSummary, error)
	VoidRedemptionBatch(batchNo, reason string) (*redemptioncontract.VoidBatchResult, error)
}

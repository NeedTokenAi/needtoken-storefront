package contract

import "errors"

var (
	ErrMappingNotFound           = errors.New("product mapping not found")
	ErrMappingAlreadyExists      = errors.New("product mapping already exists for this upstream product")
	ErrUpstreamProductNotFound   = errors.New("upstream product not found")
	ErrMappingInactive           = errors.New("product mapping is inactive")
	ErrMediaRecorderRequired     = errors.New("product mapping media recorder is required")
	ErrUpstreamStockInsufficient = errors.New("upstream stock insufficient")
	ErrBatchImportInProgress     = errors.New("batch import already running for this connection")
	ErrUpstreamProductNoCategory = errors.New("upstream product has no category, select a local category manually")
	// ErrUpstreamCategoryUnavailable 表示连接配置了分类加价，但上游分类树拿不到。
	// 这时不能退回默认加价改价，否则子分类商品会被按成本价卖出。
	ErrUpstreamCategoryUnavailable = errors.New("upstream category tree unavailable, prices not recalculated")
)

var (
	ErrPlanAccountLinkRequired    = errors.New("plan API account link required")
	ErrPlanAccountUnavailable     = errors.New("plan API account unavailable")
	ErrPlanUnavailable            = errors.New("API plan unavailable")
	ErrPlanChanged                = errors.New("API plan changed")
	ErrPlanPurchaseLimitReached   = errors.New("API plan purchase limit reached")
	ErrPlanTokenLimitReached      = errors.New("API account token limit reached")
	ErrPlanEligibilityUnavailable = errors.New("API plan eligibility unavailable")
)

var (
	ErrLocalProductNotFound = errors.New("local product not found")
	ErrBindInvalidInput     = errors.New("invalid upstream bind input")
	ErrBindConflict         = errors.New("upstream bind conflict")
	ErrConnectionNotActive  = errors.New("upstream site connection is not active")
)

// BindValidationError 表示原地绑定/解绑/同步的参数或前置规则不满足（对应 HTTP 400）。
type BindValidationError struct {
	Code    string
	Message string
	Details map[string]any
}

func (e *BindValidationError) Error() string {
	if e != nil && e.Message != "" {
		return e.Message
	}
	return ErrBindInvalidInput.Error()
}

func (e *BindValidationError) Unwrap() error {
	return ErrBindInvalidInput
}

// BindConflictError 表示原地绑定前置冲突（如原 auto 商品尚有未售卡密、或上游标品已被其它商品绑定，对应 HTTP 409）。
type BindConflictError struct {
	Code    string
	Message string
	Details map[string]any
}

func (e *BindConflictError) Error() string {
	if e != nil && e.Message != "" {
		return e.Message
	}
	return ErrBindConflict.Error()
}

func (e *BindConflictError) Unwrap() error {
	return ErrBindConflict
}

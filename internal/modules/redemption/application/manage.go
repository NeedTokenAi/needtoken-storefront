package application

import (
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptiondomain "github.com/dujiao-next/internal/modules/redemption/domain"
	"github.com/dujiao-next/internal/shared/money"
)

// Generate OPS 批量签发核销卡密。
// 遵循最高安全零明文存库原则：数据库仅保存 SHA-256 code_hash 与脱敏 code_masked，
// 完整明文 codes[] 仅在本接口响应中一次性返回，服务端日志绝不输出任何明文卡密。
func (s *Service) Generate(input redemptioncontract.GenerateInput) (*redemptioncontract.GenerateResult, error) {
	if s == nil || s.repo == nil || s.catalog == nil {
		return nil, redemptioncontract.ErrNotConfigured
	}
	if input.ProductID == 0 || input.SKUID == 0 {
		return nil, redemptioncontract.ErrInvalidInput
	}
	if input.Quantity < 1 || input.Quantity > redemptioncontract.MaxGenerateQuantity {
		return nil, redemptioncontract.ErrInvalidInput
	}
	env, envOK := redemptiondomain.NormalizePaymentEnvironment(input.PaymentEnvironment)
	if !envOK {
		return nil, redemptioncontract.ErrInvalidInput
	}

	now := s.now().UTC()
	var expiresAt *time.Time
	if input.ExpiresAt != nil && !input.ExpiresAt.IsZero() {
		exp := input.ExpiresAt.UTC()
		if !exp.After(now) {
			return nil, redemptioncontract.ErrInvalidInput
		}
		expiresAt = &exp
	}

	item, err := s.catalog.GetProductAndSKU(input.ProductID, input.SKUID)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, redemptioncontract.ErrNotFound
	}

	batchNo, err := s.allocateBatchNo(now)
	if err != nil {
		return nil, err
	}

	name := trimToRunes(input.Name, 120)
	if name == "" {
		name = batchNo
	}
	channelTag := trimToRunes(input.ChannelTag, 64)
	note := trimToRunes(input.Note, 255)
	createdBy := trimToRunes(input.CreatedBy, 64)

	currency := strings.ToUpper(strings.TrimSpace(s.catalog.GetSiteCurrency()))
	if currency == "" {
		currency = constants.SiteCurrencyDefault
	}

	codes := make([]string, 0, input.Quantity)
	vouchers := make([]redemptiondomain.RedemptionVoucher, 0, input.Quantity)
	seenHashes := make(map[string]struct{}, input.Quantity)
	for len(codes) < input.Quantity {
		plain, genErr := redemptiondomain.GenerateCode()
		if genErr != nil {
			return nil, genErr
		}
		hash := redemptiondomain.HashCode(plain)
		if _, dup := seenHashes[hash]; dup {
			continue
		}
		seenHashes[hash] = struct{}{}
		codes = append(codes, plain)
		vouchers = append(vouchers, redemptiondomain.RedemptionVoucher{
			BatchNo:            batchNo,
			CodeHash:           hash,
			CodeMasked:         redemptiondomain.MaskCode(plain),
			ProductID:          item.ProductID,
			SKUID:              item.SKUID,
			PaymentEnvironment: env,
			ChannelTag:         channelTag,
			Status:             redemptiondomain.VoucherStatusUnused,
			ExpiresAt:          expiresAt,
			CreatedAt:          now,
			UpdatedAt:          now,
		})
	}

	batch := &redemptiondomain.RedemptionBatch{
		BatchNo:            batchNo,
		Name:               name,
		Note:               note,
		ProductID:          item.ProductID,
		SKUID:              item.SKUID,
		Quantity:           len(vouchers),
		FaceValueSnapshot:  money.FromDecimal(item.SKUPriceAmount.Decimal.Round(2)),
		Currency:           currency,
		PaymentEnvironment: env,
		ChannelTag:         channelTag,
		ExpiresAt:          expiresAt,
		CreatedBy:          createdBy,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	if err := s.repo.CreateBatchWithVouchers(batch, vouchers); err != nil {
		return nil, err
	}

	logger.Infow("redemption_vouchers_generated",
		"batch_id", batch.ID,
		"batch_no", batch.BatchNo,
		"product_id", batch.ProductID,
		"sku_id", batch.SKUID,
		"quantity", batch.Quantity,
		"payment_environment", batch.PaymentEnvironment,
		"channel_tag", batch.ChannelTag,
		"created_by", batch.CreatedBy,
	)

	details := make([]redemptioncontract.GeneratedVoucherDetail, 0, len(vouchers))
	for _, v := range vouchers {
		details = append(details, redemptioncontract.GeneratedVoucherDetail{
			ID:                 v.ID,
			BatchID:            batch.ID,
			BatchNo:            batch.BatchNo,
			CodeMasked:         v.CodeMasked,
			Status:             v.Status,
			PaymentEnvironment: v.PaymentEnvironment,
			ChannelTag:         v.ChannelTag,
			ExpiresAt:          v.ExpiresAt,
			CreatedAt:          v.CreatedAt,
		})
	}

	return &redemptioncontract.GenerateResult{
		Batch: redemptioncontract.BatchSummary{
			ID:                 batch.ID,
			BatchNo:            batch.BatchNo,
			Name:               batch.Name,
			Note:               batch.Note,
			ProductID:          batch.ProductID,
			ProductSlug:        item.ProductSlug,
			ProductTitle:       cloneJSONMap(item.ProductTitle),
			SKUID:              batch.SKUID,
			SKUCode:            item.SKUCode,
			SKUTitle:           resolveSKUTitle(item),
			Quantity:           batch.Quantity,
			FaceValueSnapshot:  batch.FaceValueSnapshot,
			Currency:           batch.Currency,
			PaymentEnvironment: batch.PaymentEnvironment,
			ChannelTag:         batch.ChannelTag,
			ExpiresAt:          batch.ExpiresAt,
			CreatedBy:          batch.CreatedBy,
			CreatedAt:          batch.CreatedAt,
			UpdatedAt:          batch.UpdatedAt,
			UnusedCount:        int64(len(vouchers)),
		},
		Codes:    codes,
		Vouchers: details,
	}, nil
}

// ListVouchers OPS 分页查询核销卡密台账及汇总统计。
func (s *Service) ListVouchers(filter redemptioncontract.VoucherListFilter) (*redemptioncontract.VoucherListResult, error) {
	if s == nil || s.repo == nil || s.catalog == nil {
		return nil, redemptioncontract.ErrNotConfigured
	}
	if status := strings.ToLower(strings.TrimSpace(filter.Status)); status != "" {
		switch status {
		case redemptiondomain.VoucherStatusUnused,
			redemptiondomain.VoucherStatusLocked,
			redemptiondomain.VoucherStatusRedeemed,
			redemptiondomain.VoucherStatusVoided,
			redemptiondomain.VoucherStatusExpired:
			filter.Status = status
		default:
			return nil, redemptioncontract.ErrInvalidInput
		}
	}
	if env := strings.TrimSpace(filter.PaymentEnvironment); env != "" {
		normalized, ok := redemptiondomain.NormalizePaymentEnvironment(env)
		if !ok {
			return nil, redemptioncontract.ErrInvalidInput
		}
		filter.PaymentEnvironment = normalized
	}
	filter.Page, filter.PageSize = normalizePagination(filter.Page, filter.PageSize, 20, 100)

	now := s.now().UTC()
	rows, total, stats, err := s.repo.ListVouchers(filter, now)
	if err != nil {
		return nil, err
	}

	batchIDs := make([]uint, 0, len(rows))
	batchSeen := make(map[uint]struct{}, len(rows))
	pairs := make([]redemptioncontract.ProductSKUPair, 0, len(rows))
	pairSeen := make(map[redemptioncontract.ProductSKUPair]struct{}, len(rows))
	for _, r := range rows {
		if r.BatchID > 0 {
			if _, exists := batchSeen[r.BatchID]; !exists {
				batchSeen[r.BatchID] = struct{}{}
				batchIDs = append(batchIDs, r.BatchID)
			}
		}
		pair := redemptioncontract.ProductSKUPair{ProductID: r.ProductID, SKUID: r.SKUID}
		if _, exists := pairSeen[pair]; !exists {
			pairSeen[pair] = struct{}{}
			pairs = append(pairs, pair)
		}
	}

	batches, err := s.repo.GetBatchesByIDs(batchIDs)
	if err != nil {
		return nil, err
	}
	catalogMap, err := s.catalog.ListCatalogItems(pairs)
	if err != nil {
		return nil, err
	}

	items := make([]redemptioncontract.VoucherSummary, 0, len(rows))
	for _, r := range rows {
		var batchPtr *redemptiondomain.RedemptionBatch
		if b, ok := batches[r.BatchID]; ok {
			bCopy := b
			batchPtr = &bCopy
		}
		var catPtr *redemptioncontract.CatalogItem
		if cat, ok := catalogMap[redemptioncontract.ProductSKUPair{ProductID: r.ProductID, SKUID: r.SKUID}]; ok {
			catCopy := cat
			catPtr = &catCopy
		}
		items = append(items, mapVoucherSummary(r, batchPtr, catPtr, now))
	}

	return &redemptioncontract.VoucherListResult{
		Items:      items,
		Pagination: buildPagination(filter.Page, filter.PageSize, total),
		Summary:    stats,
	}, nil
}

// ListBatches OPS 分页查询制卡批次及各批次核销进度。
func (s *Service) ListBatches(filter redemptioncontract.BatchListFilter) (*redemptioncontract.BatchListResult, error) {
	if s == nil || s.repo == nil || s.catalog == nil {
		return nil, redemptioncontract.ErrNotConfigured
	}
	if env := strings.TrimSpace(filter.PaymentEnvironment); env != "" {
		normalized, ok := redemptiondomain.NormalizePaymentEnvironment(env)
		if !ok {
			return nil, redemptioncontract.ErrInvalidInput
		}
		filter.PaymentEnvironment = normalized
	}
	filter.Page, filter.PageSize = normalizePagination(filter.Page, filter.PageSize, 20, 100)

	now := s.now().UTC()
	batches, total, statsMap, err := s.repo.ListBatches(filter, now)
	if err != nil {
		return nil, err
	}

	pairs := make([]redemptioncontract.ProductSKUPair, 0, len(batches))
	pairSeen := make(map[redemptioncontract.ProductSKUPair]struct{}, len(batches))
	for _, b := range batches {
		pair := redemptioncontract.ProductSKUPair{ProductID: b.ProductID, SKUID: b.SKUID}
		if _, exists := pairSeen[pair]; !exists {
			pairSeen[pair] = struct{}{}
			pairs = append(pairs, pair)
		}
	}
	catalogMap, err := s.catalog.ListCatalogItems(pairs)
	if err != nil {
		return nil, err
	}

	items := make([]redemptioncontract.BatchSummary, 0, len(batches))
	for _, b := range batches {
		st := statsMap[b.ID]
		summary := redemptioncontract.BatchSummary{
			ID:                 b.ID,
			BatchNo:            b.BatchNo,
			Name:               b.Name,
			Note:               b.Note,
			ProductID:          b.ProductID,
			SKUID:              b.SKUID,
			Quantity:           b.Quantity,
			FaceValueSnapshot:  b.FaceValueSnapshot,
			Currency:           b.Currency,
			PaymentEnvironment: b.PaymentEnvironment,
			ChannelTag:         b.ChannelTag,
			ExpiresAt:          b.ExpiresAt,
			CreatedBy:          b.CreatedBy,
			CreatedAt:          b.CreatedAt,
			UpdatedAt:          b.UpdatedAt,
			UnusedCount:        st.UnusedCount,
			LockedCount:        st.LockedCount,
			RedeemedCount:      st.RedeemedCount,
			VoidedCount:        st.VoidedCount,
			ExpiredCount:       st.ExpiredCount,
		}
		if cat, ok := catalogMap[redemptioncontract.ProductSKUPair{ProductID: b.ProductID, SKUID: b.SKUID}]; ok {
			catCopy := cat
			summary.ProductSlug = cat.ProductSlug
			summary.ProductTitle = cloneJSONMap(cat.ProductTitle)
			summary.SKUCode = cat.SKUCode
			summary.SKUTitle = resolveSKUTitle(&catCopy)
		}
		items = append(items, summary)
	}

	return &redemptioncontract.BatchListResult{
		Items:      items,
		Pagination: buildPagination(filter.Page, filter.PageSize, total),
	}, nil
}

// VoidVoucher 单张作废卡密（仅允许 unused 状态）。
func (s *Service) VoidVoucher(id uint, reason string) (*redemptioncontract.VoucherSummary, error) {
	if s == nil || s.repo == nil || s.catalog == nil {
		return nil, redemptioncontract.ErrNotConfigured
	}
	if id == 0 {
		return nil, redemptioncontract.ErrInvalidInput
	}
	existing, err := s.repo.GetVoucherByID(id)
	if err != nil {
		return nil, err
	}
	if existing == nil {
		return nil, redemptioncontract.ErrNotFound
	}
	if existing.Status != redemptiondomain.VoucherStatusUnused {
		return nil, redemptioncontract.ErrNotVoidable
	}

	now := s.now().UTC()
	trimmedReason := trimToRunes(reason, 200)
	voided, err := s.repo.VoidVoucher(id, trimmedReason, now)
	if err != nil {
		return nil, err
	}
	if !voided {
		return nil, redemptioncontract.ErrNotVoidable
	}

	updated, err := s.repo.GetVoucherByID(id)
	if err != nil {
		return nil, err
	}
	if updated == nil {
		return nil, redemptioncontract.ErrNotFound
	}

	var batchPtr *redemptiondomain.RedemptionBatch
	if batches, batchErr := s.repo.GetBatchesByIDs([]uint{updated.BatchID}); batchErr == nil {
		if b, ok := batches[updated.BatchID]; ok {
			bCopy := b
			batchPtr = &bCopy
		}
	}
	cat, _ := s.catalog.GetProductAndSKU(updated.ProductID, updated.SKUID)
	summary := mapVoucherSummary(*updated, batchPtr, cat, now)

	logger.Infow("redemption_voucher_voided",
		"voucher_id", updated.ID,
		"batch_no", updated.BatchNo,
		"code_masked", updated.CodeMasked,
	)
	return &summary, nil
}

// VoidBatch 按批次批量作废该批次下全部剩余 unused 卡密。
func (s *Service) VoidBatch(batchNo, reason string) (*redemptioncontract.VoidBatchResult, error) {
	if s == nil || s.repo == nil {
		return nil, redemptioncontract.ErrNotConfigured
	}
	trimmedBatchNo := strings.TrimSpace(batchNo)
	if trimmedBatchNo == "" {
		return nil, redemptioncontract.ErrInvalidInput
	}
	batch, err := s.repo.GetBatchByNo(trimmedBatchNo)
	if err != nil {
		return nil, err
	}
	if batch == nil {
		return nil, redemptioncontract.ErrNotFound
	}

	now := s.now().UTC()
	voidedCount, err := s.repo.VoidBatch(batch.BatchNo, trimToRunes(reason, 200), now)
	if err != nil {
		return nil, err
	}

	logger.Infow("redemption_batch_voided",
		"batch_id", batch.ID,
		"batch_no", batch.BatchNo,
		"voided_count", voidedCount,
	)
	return &redemptioncontract.VoidBatchResult{
		BatchNo:     batch.BatchNo,
		VoidedCount: voidedCount,
	}, nil
}

func (s *Service) allocateBatchNo(now time.Time) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		candidate, err := redemptiondomain.GenerateBatchNo(now)
		if err != nil {
			return "", err
		}
		existing, err := s.repo.GetBatchByNo(candidate)
		if err != nil {
			return "", err
		}
		if existing == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("allocate unique redemption batch_no failed")
}

func mapVoucherSummary(
	v redemptiondomain.RedemptionVoucher,
	batch *redemptiondomain.RedemptionBatch,
	cat *redemptioncontract.CatalogItem,
	now time.Time,
) redemptioncontract.VoucherSummary {
	summary := redemptioncontract.VoucherSummary{
		ID:                 v.ID,
		BatchID:            v.BatchID,
		BatchNo:            v.BatchNo,
		CodeMasked:         v.CodeMasked,
		ProductID:          v.ProductID,
		SKUID:              v.SKUID,
		PaymentEnvironment: v.PaymentEnvironment,
		ChannelTag:         v.ChannelTag,
		Status:             v.Status,
		EffectiveStatus:    v.EffectiveStatus(now),
		OrderID:            v.OrderID,
		OrderNo:            v.OrderNo,
		RedeemedUserID:     v.RedeemedUserID,
		RedeemedGuestEmail: v.RedeemedGuestEmail,
		RedeemedAt:         v.RedeemedAt,
		LockedAt:           v.LockedAt,
		ExpiresAt:          v.ExpiresAt,
		VoidedAt:           v.VoidedAt,
		VoidReason:         v.VoidReason,
		CreatedAt:          v.CreatedAt,
		UpdatedAt:          v.UpdatedAt,
	}
	if batch != nil {
		summary.BatchName = batch.Name
		summary.FaceValueSnapshot = batch.FaceValueSnapshot.String()
		summary.Currency = batch.Currency
		summary.CreatedBy = batch.CreatedBy
	}
	if cat != nil {
		summary.ProductSlug = cat.ProductSlug
		summary.ProductTitle = cloneJSONMap(cat.ProductTitle)
		summary.SKUCode = cat.SKUCode
		summary.SKUTitle = resolveSKUTitle(cat)
	}
	return summary
}

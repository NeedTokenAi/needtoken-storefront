package application

import (
	"strings"

	"github.com/dujiao-next/internal/constants"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptiondomain "github.com/dujiao-next/internal/modules/redemption/domain"
)

// Preview 公开只读预检卡密状态与脱敏商品摘要（不消费卡密、不泄露他人订单邮箱或凭据）。
func (s *Service) Preview(rawCode string, viewerUserID uint) (*redemptioncontract.PreviewResult, error) {
	if s == nil || s.repo == nil || s.catalog == nil {
		return nil, redemptioncontract.ErrNotConfigured
	}
	canonical, isGiftCard, ok := redemptiondomain.NormalizeCode(rawCode)
	if isGiftCard {
		return nil, redemptioncontract.ErrCodeIsGiftCard
	}
	if !ok {
		return nil, redemptioncontract.ErrInvalidOrUnavailable
	}

	voucher, err := s.repo.GetVoucherByCodeHash(redemptiondomain.HashCode(canonical))
	if err != nil {
		return nil, err
	}
	if voucher == nil {
		return nil, redemptioncontract.ErrInvalidOrUnavailable
	}

	now := s.now().UTC()
	effectiveStatus := voucher.EffectiveStatus(now)

	item, err := s.catalog.GetProductAndSKU(voucher.ProductID, voucher.SKUID)
	if err != nil {
		return nil, err
	}

	currency := strings.TrimSpace(s.catalog.GetSiteCurrency())
	if currency == "" {
		currency = constants.SiteCurrencyDefault
	}
	if batches, batchErr := s.repo.GetBatchesByIDs([]uint{voucher.BatchID}); batchErr == nil {
		if batch, exists := batches[voucher.BatchID]; exists && strings.TrimSpace(batch.Currency) != "" {
			currency = strings.ToUpper(strings.TrimSpace(batch.Currency))
		}
	}

	cls := classifyCatalogItem(item)
	res := &redemptioncontract.PreviewResult{
		Status:                effectiveStatus,
		CodeMasked:            voucher.CodeMasked,
		RequiresLogin:         cls.requiresLogin,
		RequiresAuthorization: cls.requiresAuthorization,
		AuthorizationPlatform: cls.authorizationPlatform,
		ExpiresAt:             voucher.ExpiresAt,
		DeliverySummary:       cls.deliverySummary,
	}
	if item != nil {
		res.Product = &redemptioncontract.PreviewProductSummary{
			ID:              item.ProductID,
			Slug:            item.ProductSlug,
			Title:           cloneJSONMap(item.ProductTitle),
			CategorySlug:    item.CategorySlug,
			Icon:            firstImage(item.ProductImages),
			FulfillmentKind: cls.orderKind,
		}
		res.SKU = &redemptioncontract.PreviewSKUSummary{
			ID:          item.SKUID,
			SKUCode:     item.SKUCode,
			Title:       resolveSKUTitle(item),
			PriceAmount: item.SKUPriceAmount.String(),
			Currency:    currency,
		}
	}

	if effectiveStatus == redemptiondomain.VoucherStatusRedeemed && strings.TrimSpace(voucher.OrderNo) != "" {
		res.OrderNoMasked = redemptiondomain.MaskOrderNo(voucher.OrderNo)
		res.CanResumeOrder = true
		// 仅当前已登录用户正是核销本人时返回直达路径；游客或非本人绝不暴露完整订单号或邮箱。
		if viewerUserID > 0 && voucher.RedeemedUserID != nil && *voucher.RedeemedUserID == viewerUserID {
			res.ResumePath = "/me/orders/" + voucher.OrderNo
		}
	}

	return res, nil
}

// Lookup 公开自助批量查卡状态（单次上限 10 个，仅返回脱敏状态与脱敏订单号，绝不泄露邮箱或凭据）。
func (s *Service) Lookup(rawCodes []string) (*redemptioncontract.LookupResult, error) {
	if s == nil || s.repo == nil || s.catalog == nil {
		return nil, redemptioncontract.ErrNotConfigured
	}
	cleaned := make([]string, 0, len(rawCodes))
	for _, raw := range rawCodes {
		if trimmed := strings.TrimSpace(raw); trimmed != "" {
			cleaned = append(cleaned, trimmed)
		}
	}
	if len(cleaned) == 0 {
		return nil, redemptioncontract.ErrInvalidInput
	}
	if len(cleaned) > redemptioncontract.MaxLookupCodes {
		return nil, redemptioncontract.ErrLookupLimitExceeded
	}

	type parsedEntry struct {
		canonical  string
		hash       string
		masked     string
		isGiftCard bool
		valid      bool
	}
	entries := make([]parsedEntry, 0, len(cleaned))
	uniqueHashes := make([]string, 0, len(cleaned))
	hashSeen := make(map[string]struct{}, len(cleaned))
	for _, raw := range cleaned {
		canonical, isGiftCard, ok := redemptiondomain.NormalizeCode(raw)
		if isGiftCard {
			entries = append(entries, parsedEntry{
				masked:     redemptiondomain.MaskCode(strings.ToUpper(raw)),
				isGiftCard: true,
			})
			continue
		}
		if !ok {
			entries = append(entries, parsedEntry{
				masked: redemptiondomain.MaskCode(strings.ToUpper(raw)),
			})
			continue
		}
		hash := redemptiondomain.HashCode(canonical)
		entries = append(entries, parsedEntry{
			canonical: canonical,
			hash:      hash,
			masked:    redemptiondomain.MaskCode(canonical),
			valid:     true,
		})
		if _, exists := hashSeen[hash]; !exists {
			hashSeen[hash] = struct{}{}
			uniqueHashes = append(uniqueHashes, hash)
		}
	}

	vouchers, err := s.repo.GetVouchersByCodeHashes(uniqueHashes)
	if err != nil {
		return nil, err
	}
	byHash := make(map[string]redemptiondomain.RedemptionVoucher, len(vouchers))
	pairs := make([]redemptioncontract.ProductSKUPair, 0, len(vouchers))
	pairSeen := make(map[redemptioncontract.ProductSKUPair]struct{}, len(vouchers))
	for _, v := range vouchers {
		byHash[v.CodeHash] = v
		pair := redemptioncontract.ProductSKUPair{ProductID: v.ProductID, SKUID: v.SKUID}
		if _, exists := pairSeen[pair]; !exists {
			pairSeen[pair] = struct{}{}
			pairs = append(pairs, pair)
		}
	}
	catalogMap, err := s.catalog.ListCatalogItems(pairs)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	items := make([]redemptioncontract.LookupItem, 0, len(entries))
	summary := redemptioncontract.LookupSummary{Total: len(entries)}
	for _, entry := range entries {
		if entry.isGiftCard {
			summary.GiftCard++
			items = append(items, redemptioncontract.LookupItem{
				CodeMasked: entry.masked,
				Status:     "gift_card",
			})
			continue
		}
		if !entry.valid {
			summary.Invalid++
			items = append(items, redemptioncontract.LookupItem{
				CodeMasked: entry.masked,
				Status:     "invalid",
			})
			continue
		}
		voucher, exists := byHash[entry.hash]
		if !exists {
			summary.Invalid++
			items = append(items, redemptioncontract.LookupItem{
				CodeMasked: entry.masked,
				Status:     "invalid",
			})
			continue
		}
		status := voucher.EffectiveStatus(now)
		switch status {
		case redemptiondomain.VoucherStatusUnused:
			summary.Unused++
		case redemptiondomain.VoucherStatusRedeemed:
			summary.Redeemed++
		case redemptiondomain.VoucherStatusVoided:
			summary.Voided++
		case redemptiondomain.VoucherStatusExpired:
			summary.Expired++
		default:
			// locked 归入处理中，不误计入 unused
		}
		item := redemptioncontract.LookupItem{
			CodeMasked: voucher.CodeMasked,
			Status:     status,
			ExpiresAt:  voucher.ExpiresAt,
		}
		if status == redemptiondomain.VoucherStatusRedeemed {
			item.OrderNoMasked = redemptiondomain.MaskOrderNo(voucher.OrderNo)
			item.RedeemedAt = voucher.RedeemedAt
		}
		if cat, ok := catalogMap[redemptioncontract.ProductSKUPair{ProductID: voucher.ProductID, SKUID: voucher.SKUID}]; ok {
			item.ProductTitle = cloneJSONMap(cat.ProductTitle)
			item.SKUTitle = resolveSKUTitle(&cat)
		}
		items = append(items, item)
	}

	return &redemptioncontract.LookupResult{
		Items:   items,
		Summary: summary,
	}, nil
}

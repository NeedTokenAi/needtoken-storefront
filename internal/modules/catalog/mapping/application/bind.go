package application

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	"github.com/dujiao-next/internal/shared/fulfillmentterms"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"

	"github.com/shopspring/decimal"
)

// SKUBindingInput 指定原地绑定时的本地 SKU 与上游 SKU 对应关系。
type SKUBindingInput struct {
	LocalSKUID    uint
	UpstreamSKUID uint
}

// BindLocalProductInput 是纯本地商品原地绑定（或原地重绑）上游标品的入参。
type BindLocalProductInput struct {
	ConnectionID             uint
	UpstreamProductID        uint
	SKUBindings              []SKUBindingInput
	PreserveLocalPrice       *bool
	PreserveLocalContent     *bool
	SyncManualForm           *bool
	ForceIgnoreUnusedSecrets bool
}

// BindLocalProductResult 是原地绑定执行后的聚合回执。
type BindLocalProductResult struct {
	MappingID               uint
	ConnectionID            uint
	LocalProductID          uint
	UpstreamProductID       uint
	UpstreamStatus          string
	LocalSKUID              uint
	UpstreamSKUID           uint
	UpstreamSKUCode         string
	UpstreamStock           int
	EntitlementContractKind string
	EntitlementContractHash string
	Warnings                []string
}

// UnbindLocalProductInput 是本地商品原地无损解绑上游映射的入参。
type UnbindLocalProductInput struct {
	TargetFulfillmentType string // "manual"（默认）| "auto"
	KeepActive            *bool  // 默认 true：保持商品原上下架状态；false 时下架
	ManualStockTotal      *int   // nil 或 -1 表示保持原库存不变；>= 0 表示设置新的手动库存
}

// UnbindLocalProductResult 是原地解绑执行后的聚合回执。
type UnbindLocalProductResult struct {
	LocalProductID        uint
	Unbound               bool
	WasMapped             bool
	ClearedMappingID      uint
	ClearedSKUCount       int
	TargetFulfillmentType string
	Warnings              []string
}

// SyncLocalProductInput 是单个已绑定商品快速同步上游契约与库存的入参。
type SyncLocalProductInput struct {
	PreserveLocalPrice   *bool // 默认 true：锁定本地售价与成本价
	PreserveLocalContent *bool // 默认 true：锁定本地标题、描述、文案与规格展示
	SyncManualForm       *bool // 默认 true：同步上游人工表单 schema
	IncludeInactive      *bool // 默认 true：支持拉取未启用/草稿态上游标品
}

// SyncLocalProductResult 是单品同步执行后的聚合回执。
type SyncLocalProductResult struct {
	MappingID               uint
	ConnectionID            uint
	LocalProductID          uint
	UpstreamProductID       uint
	UpstreamStatus          string
	EntitlementContractKind string
	EntitlementContractHash string
	Warnings                []string
}

func boolOrDefault(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func extractEntitlementContractKind(contract jsonmap.ExactJSON) string {
	if len(contract) == 0 {
		return ""
	}
	kind, _ := contract["kind"].(string)
	return strings.TrimSpace(kind)
}

func computeEffectiveManualStockLocked(product *productdomain.Product, skus []productdomain.ProductSKU) int {
	locked := 0
	if product != nil && product.ManualStockLocked > 0 {
		locked = product.ManualStockLocked
	}
	skuLocked := 0
	for _, sku := range skus {
		if sku.ManualStockLocked > 0 {
			skuLocked += sku.ManualStockLocked
		}
	}
	if skuLocked > locked {
		locked = skuLocked
	}
	return locked
}

func (s *Service) withinBindTransaction(fn func(mappingcontract.BindRepositories) error) error {
	if uow, ok := s.transactions.(mappingcontract.BindUnitOfWork); ok && uow != nil {
		return uow.WithinBindTransaction(fn)
	}
	return fn(mappingcontract.BindRepositories{
		Products:    s.products,
		SKUs:        s.skus,
		Mappings:    s.mappings,
		SKUMappings: s.skuMappings,
	})
}

// BindLocalProduct 将现有本地商品原地无损绑定（或原地重绑）到指定上游标品。
// 不删除商品、不重建商品 ID，保留 slug / 标题 / 分类 / 售价与上下架状态，历史订单快照完全免疫。
func (s *Service) BindLocalProduct(localProductID uint, input BindLocalProductInput) (*BindLocalProductResult, error) {
	if s == nil || s.products == nil || s.skus == nil || s.mappings == nil || s.skuMappings == nil || s.connections == nil {
		return nil, &mappingcontract.BindValidationError{
			Code:    "mapping_service_not_ready",
			Message: "上游映射服务依赖未完整初始化",
		}
	}
	if localProductID == 0 || input.ConnectionID == 0 || input.UpstreamProductID == 0 {
		return nil, &mappingcontract.BindValidationError{
			Code:    "invalid_bind_params",
			Message: "商品 ID、上游连接 ID 与上游商品 ID 均必须为正整数",
		}
	}

	preserveLocalPrice := boolOrDefault(input.PreserveLocalPrice, true)
	preserveLocalContent := boolOrDefault(input.PreserveLocalContent, true)
	syncManualForm := boolOrDefault(input.SyncManualForm, true)

	// 1. 事务外前置读取与守卫校验（满足 SQLite MaxOpenConns=1 约束，禁止事务内读全局连接或发 HTTP）
	productIDStr := strconv.FormatUint(uint64(localProductID), 10)
	localProduct, err := s.products.GetByID(productIDStr)
	if err != nil {
		return nil, err
	}
	if localProduct == nil {
		return nil, mappingcontract.ErrLocalProductNotFound
	}

	localSKUs, err := s.skus.ListByProduct(localProductID, false)
	if err != nil {
		return nil, err
	}
	activeSKUs := make([]productdomain.ProductSKU, 0, len(localSKUs))
	for _, sku := range localSKUs {
		if sku.IsActive {
			activeSKUs = append(activeSKUs, sku)
		}
	}
	if len(activeSKUs) == 0 {
		return nil, &mappingcontract.BindValidationError{
			Code:    "no_active_sku",
			Message: "该商品没有可用的激活 SKU，请先启用 1 个主 SKU 后再绑定上游",
			Details: map[string]any{
				"product_id":       localProductID,
				"active_sku_count": 0,
			},
		}
	}
	if len(activeSKUs) > 1 {
		return nil, &mappingcontract.BindValidationError{
			Code: "multiple_active_skus",
			Message: fmt.Sprintf(
				"Glue 纳管商品暂仅支持 1 商品对应 1 个激活主 SKU（当前有 %d 个激活 SKU），请先拆分为独立商品或停用多余 SKU 后再绑定",
				len(activeSKUs),
			),
			Details: map[string]any{
				"product_id":       localProductID,
				"active_sku_count": len(activeSKUs),
			},
		}
	}
	targetLocalSKU := activeSKUs[0]

	// 校验可选 sku_bindings
	if len(input.SKUBindings) > 1 {
		return nil, &mappingcontract.BindValidationError{
			Code:    "multiple_sku_bindings_unsupported",
			Message: "Glue 纳管商品一期仅支持绑定 1 个主 SKU，请只传入 1 条 sku_bindings 或留空自动匹配",
			Details: map[string]any{
				"product_id":        localProductID,
				"sku_binding_count": len(input.SKUBindings),
			},
		}
	}
	var requestedUpstreamSKUID uint
	if len(input.SKUBindings) == 1 {
		binding := input.SKUBindings[0]
		if binding.LocalSKUID != 0 && binding.LocalSKUID != targetLocalSKU.ID {
			return nil, &mappingcontract.BindValidationError{
				Code: "local_sku_mismatch",
				Message: fmt.Sprintf(
					"指定的本地 SKU #%d 不是该商品唯一的激活主 SKU（#%d）",
					binding.LocalSKUID,
					targetLocalSKU.ID,
				),
				Details: map[string]any{
					"product_id":            localProductID,
					"requested_local_sku":   binding.LocalSKUID,
					"active_local_sku_id":   targetLocalSKU.ID,
					"active_local_sku_code": targetLocalSKU.SKUCode,
				},
			}
		}
		requestedUpstreamSKUID = binding.UpstreamSKUID
	}

	warnings := make([]string, 0)

	// 2. 切换守卫：原 auto 商品检查未售/未使用卡密
	if strings.TrimSpace(localProduct.FulfillmentType) == constants.FulfillmentTypeAuto && s.cardSecretStock != nil {
		total, available, used, countErr := s.cardSecretStock.CountByProduct(localProduct.ID, 0)
		if countErr != nil {
			return nil, countErr
		}
		unused := total - used
		if available > unused {
			unused = available
		}
		if unused > 0 {
			if !input.ForceIgnoreUnusedSecrets {
				return nil, &mappingcontract.BindConflictError{
					Code: "unused_card_secrets",
					Message: fmt.Sprintf(
						"商品当前仍有 %d 张未使用卡密，请先清理或导出卡密，或显式传 force_ignore_unused_secrets=true 后再绑定上游",
						unused,
					),
					Details: map[string]any{
						"product_id":          localProduct.ID,
						"unused_card_secrets": unused,
						"available_secrets":   available,
					},
				}
			}
			warnings = append(warnings, fmt.Sprintf("已强制忽略 %d 张本地未使用卡密，新订单将改为走上游履约，原卡密不再自动发放", unused))
		}
	}

	// 3. 切换守卫：在途待付款订单占用的手动库存不阻断，返回告警提示前端
	if locked := computeEffectiveManualStockLocked(localProduct, localSKUs); locked > 0 {
		warnings = append(warnings, fmt.Sprintf("当前存在 %d 件待付款订单占用的手动库存；在途订单快照已冻结，付款或取消将按原手动库存自动核销/释放，不影响新订单走上游履约", locked))
	}

	// 4. 校验连接状态与唯一性占用
	conn, err := s.connections.GetByID(input.ConnectionID)
	if err != nil {
		return nil, err
	}
	if conn == nil || conn.DeletedAt != nil {
		return nil, siteconnectioncontract.ErrNotFound
	}
	if strings.TrimSpace(conn.Status) != constants.ConnectionStatusActive {
		return nil, mappingcontract.ErrConnectionNotActive
	}

	if existingByUpstream, lookupErr := s.mappings.GetByConnectionAndUpstreamID(input.ConnectionID, input.UpstreamProductID); lookupErr != nil {
		return nil, lookupErr
	} else if existingByUpstream != nil && existingByUpstream.LocalProductID != localProductID {
		return nil, &mappingcontract.BindConflictError{
			Code: "upstream_product_already_mapped",
			Message: fmt.Sprintf(
				"上游商品 #%d 已被本地商品 #%d 绑定，不能重复绑定到当前商品",
				input.UpstreamProductID,
				existingByUpstream.LocalProductID,
			),
			Details: map[string]any{
				"connection_id":          input.ConnectionID,
				"upstream_product_id":    input.UpstreamProductID,
				"bound_local_product_id": existingByUpstream.LocalProductID,
				"existing_mapping_id":    existingByUpstream.ID,
			},
		}
	}

	adapter, err := s.connections.GetAdapter(conn)
	if err != nil {
		return nil, err
	}

	// 5. 事务外拉取权威上游商品（默认带 include_inactive=true 支持草稿/0 库存预绑定）
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	upProduct, err := upstream.GetProductWithOpts(ctx, adapter, input.UpstreamProductID, upstream.GetProductOpts{IncludeInactive: true})
	if err != nil {
		if errors.Is(err, upstream.ErrUpstreamProductDeleted) || errors.Is(err, upstream.ErrUpstreamProductUnavailable) {
			return nil, mappingcontract.ErrUpstreamProductNotFound
		}
		return nil, fmt.Errorf("fetch upstream product: %w", err)
	}
	if upProduct == nil {
		return nil, mappingcontract.ErrUpstreamProductNotFound
	}
	if err := validateReservationCatalog(upProduct, input.ConnectionID); err != nil {
		return nil, &mappingcontract.BindValidationError{
			Code:    "invalid_upstream_reservation_contract",
			Message: fmt.Sprintf("上游商品预留契约校验未通过: %v", err),
		}
	}
	if !upProduct.IsActive {
		warnings = append(warnings, "上游标品当前处于未启用状态，已建立预绑定映射，待上游启用后可正常履约下单")
	}

	// 6. 解析目标上游 SKU
	var targetUpstreamSKU *upstream.UpstreamSKU
	if len(upProduct.SKUs) > 0 {
		if requestedUpstreamSKUID > 0 {
			for i := range upProduct.SKUs {
				if upProduct.SKUs[i].ID == requestedUpstreamSKUID {
					copied := upProduct.SKUs[i]
					targetUpstreamSKU = &copied
					break
				}
			}
			if targetUpstreamSKU == nil {
				return nil, &mappingcontract.BindValidationError{
					Code: "upstream_sku_not_found",
					Message: fmt.Sprintf(
						"上游商品 #%d 中不存在指定的 upstream_sku_id #%d",
						upProduct.ID,
						requestedUpstreamSKUID,
					),
					Details: map[string]any{
						"upstream_product_id": upProduct.ID,
						"upstream_sku_id":     requestedUpstreamSKUID,
					},
				}
			}
		} else if len(upProduct.SKUs) == 1 {
			copied := upProduct.SKUs[0]
			targetUpstreamSKU = &copied
		} else {
			localCode := strings.ToLower(strings.TrimSpace(targetLocalSKU.SKUCode))
			for i := range upProduct.SKUs {
				if strings.ToLower(strings.TrimSpace(upProduct.SKUs[i].SKUCode)) == localCode {
					copied := upProduct.SKUs[i]
					targetUpstreamSKU = &copied
					break
				}
			}
			if targetUpstreamSKU == nil {
				return nil, &mappingcontract.BindValidationError{
					Code:    "upstream_sku_ambiguous",
					Message: "上游商品包含多个 SKU，请在 sku_bindings 中明确指定 upstream_sku_id",
					Details: map[string]any{
						"upstream_product_id": upProduct.ID,
						"upstream_sku_count":  len(upProduct.SKUs),
					},
				}
			}
		}
	} else if requestedUpstreamSKUID > 0 {
		return nil, &mappingcontract.BindValidationError{
			Code:    "upstream_sku_not_found",
			Message: fmt.Sprintf("上游商品 #%d 未声明 SKU，无法绑定 upstream_sku_id #%d", upProduct.ID, requestedUpstreamSKUID),
		}
	}

	// 7. 仅在显式关闭 preserve_local_price 时才在事务外准备加价参数
	var markupPercent decimal.Decimal
	priceCalcReady := false
	if !preserveLocalPrice {
		var categoryParents map[uint]uint
		if categoryMarkupsNeedParents(conn.CategoryMarkups, upProduct.CategoryID) {
			parents, ok := s.upstreamCategoryParents(ctx, adapter, conn)
			if !ok {
				warnings = append(warnings, "上游分类树不可用，已跳过自动改价并保留本地原售价")
			} else {
				categoryParents = parents
				priceCalcReady = true
			}
		} else {
			priceCalcReady = true
		}
		if priceCalcReady {
			markupPercent = ResolveCategoryMarkup(conn.PriceMarkupPercent, conn.CategoryMarkups, upProduct.CategoryID, categoryParents)
		}
	}

	// 8. 事务内原地写入：映射复活/更新 + SKU 映射重建 + 商品/SKU 契约写回
	now := time.Now()
	upstreamFulfillmentType := upProduct.FulfillmentType
	if upstreamFulfillmentType != constants.FulfillmentTypeAuto {
		upstreamFulfillmentType = constants.FulfillmentTypeManual
	}
	upstreamStatus := mappingdomain.UpstreamStatusActive
	if !upProduct.IsActive {
		upstreamStatus = mappingdomain.UpstreamStatusInactive
	}

	var resultMapping *mappingdomain.Mapping
	var boundUpstreamStock int
	var boundUpstreamSKUID uint
	var boundUpstreamSKUCode string

	if err := s.withinBindTransaction(func(repos mappingcontract.BindRepositories) error {
		txProduct, txErr := repos.Products.GetByID(productIDStr)
		if txErr != nil {
			return txErr
		}
		if txProduct == nil {
			return mappingcontract.ErrLocalProductNotFound
		}
		if conflict, txErr := repos.Mappings.GetByConnectionAndUpstreamID(input.ConnectionID, input.UpstreamProductID); txErr != nil {
			return txErr
		} else if conflict != nil && conflict.LocalProductID != localProductID {
			return &mappingcontract.BindConflictError{
				Code: "upstream_product_already_mapped",
				Message: fmt.Sprintf(
					"上游商品 #%d 已被本地商品 #%d 绑定，不能重复绑定到当前商品",
					input.UpstreamProductID,
					conflict.LocalProductID,
				),
				Details: map[string]any{
					"connection_id":          input.ConnectionID,
					"upstream_product_id":    input.UpstreamProductID,
					"bound_local_product_id": conflict.LocalProductID,
					"existing_mapping_id":    conflict.ID,
				},
			}
		}

		var prevUpstreamProductID uint
		activeMapping, txErr := repos.Mappings.GetByLocalProductID(localProductID)
		if txErr != nil {
			return txErr
		}
		if activeMapping != nil {
			prevUpstreamProductID = activeMapping.UpstreamProductID
			if err := repos.SKUMappings.DeleteByProductMapping(activeMapping.ID); err != nil {
				return err
			}
			activeMapping.ConnectionID = input.ConnectionID
			activeMapping.UpstreamProductID = upProduct.ID
			activeMapping.UpstreamCategoryID = upProduct.CategoryID
			activeMapping.UpstreamFulfillmentType = upstreamFulfillmentType
			activeMapping.UpstreamStatus = upstreamStatus
			activeMapping.IsActive = true
			activeMapping.LastSyncedAt = &now
			activeMapping.UpdatedAt = now
			if err := repos.Mappings.Update(activeMapping); err != nil {
				return err
			}
			resultMapping = activeMapping
		} else {
			// 双保险：查找是否存在同 local_product_id 的软删映射行，安全复活并清理旧 sku_mappings 残留
			unscopedMapping, txErr := repos.Mappings.GetByLocalProductIDUnscoped(localProductID)
			if txErr != nil {
				return txErr
			}
			if unscopedMapping != nil {
				if err := repos.SKUMappings.DeleteByProductMapping(unscopedMapping.ID); err != nil {
					return err
				}
				unscopedMapping.ConnectionID = input.ConnectionID
				unscopedMapping.LocalProductID = localProductID
				unscopedMapping.UpstreamProductID = upProduct.ID
				unscopedMapping.UpstreamCategoryID = upProduct.CategoryID
				unscopedMapping.UpstreamFulfillmentType = upstreamFulfillmentType
				unscopedMapping.UpstreamStatus = upstreamStatus
				unscopedMapping.IsActive = true
				unscopedMapping.LastSyncedAt = &now
				unscopedMapping.UpdatedAt = now
				unscopedMapping.DeletedAt = nil
				if err := repos.Mappings.RestoreAndUpdate(unscopedMapping); err != nil {
					return err
				}
				resultMapping = unscopedMapping
			} else {
				created := &mappingdomain.Mapping{
					ConnectionID:            input.ConnectionID,
					LocalProductID:          localProductID,
					UpstreamProductID:       upProduct.ID,
					UpstreamCategoryID:      upProduct.CategoryID,
					UpstreamFulfillmentType: upstreamFulfillmentType,
					UpstreamStatus:          upstreamStatus,
					IsActive:                true,
					LastSyncedAt:            &now,
				}
				if err := repos.Mappings.Create(created); err != nil {
					return err
				}
				resultMapping = created
			}
		}

		// 写入新 sku_mappings
		if targetUpstreamSKU != nil {
			upPrice, _ := decimal.NewFromString(targetUpstreamSKU.PriceAmount)
			skuUpstreamActive := resolveSyncedUpstreamSKUActive(upProduct, *targetUpstreamSKU)
			newSKUMapping := &mappingdomain.SKUMapping{
				ProductMappingID: resultMapping.ID,
				LocalSKUID:       targetLocalSKU.ID,
				UpstreamSKUID:    targetUpstreamSKU.ID,
				UpstreamPrice:    money.FromDecimal(upPrice.Round(2)),
				UpstreamStock:    targetUpstreamSKU.StockQuantity,
				UpstreamIsActive: skuUpstreamActive,
				StockSyncedAt:    &now,
			}
			if err := repos.SKUMappings.Create(newSKUMapping); err != nil {
				return err
			}
			boundUpstreamStock = targetUpstreamSKU.StockQuantity
			boundUpstreamSKUID = targetUpstreamSKU.ID
			boundUpstreamSKUCode = targetUpstreamSKU.SKUCode
		}

		// 原地更新 products：严守不改 id / slug / category_id / is_active；preserve_local_*=true 时严锁售价与文案
		txProduct.FulfillmentType = constants.FulfillmentTypeUpstream
		txProduct.IsMapped = true
		if fulfillmentterms.SingleUnitKind(upProduct.EntitlementContract) != "" {
			txProduct.MaxPurchaseQuantity = 1
		}
		if syncManualForm && upProduct.ManualFormSchema != nil {
			txProduct.ManualFormSchemaJSON = upProduct.ManualFormSchema
		}
		if !preserveLocalContent {
			if len(upProduct.Title) > 0 {
				txProduct.TitleJSON = upProduct.Title
			}
			if upProduct.Description != nil {
				txProduct.DescriptionJSON = upProduct.Description
			}
			if upProduct.Content != nil {
				txProduct.ContentJSON = upProduct.Content
			}
			if upProduct.SeoMeta != nil {
				txProduct.SeoMetaJSON = upProduct.SeoMeta
			}
		}

		// 原地更新 product_skus：主 SKU 写入契约与 reservation_*，未绑定的非激活 SKU 清空残留契约
		txSKUs, txErr := repos.SKUs.ListByProduct(localProductID, false)
		if txErr != nil {
			return txErr
		}
		var newProductPrice *money.Amount
		var newProductCost *money.Amount
		for i := range txSKUs {
			sku := &txSKUs[i]
			if sku.ID != targetLocalSKU.ID {
				clearSKUUpstreamTerms(sku)
				if err := repos.SKUs.Update(sku); err != nil {
					return err
				}
				continue
			}

			// 若操作者显式换绑到另一个上游标品，重置旧预留标记以免旧标品的 reservation 误阻断新标品赋值
			if prevUpstreamProductID > 0 && prevUpstreamProductID != upProduct.ID {
				sku.RequiresReservation = false
				sku.ReservationPolicyKnown = false
				sku.ReservationContractJSON = nil
				sku.ReservationConnectionID = 0
				sku.ReservationUpstreamSKUID = 0
			}

			sku.EntitlementContractJSON = upProduct.EntitlementContract
			sku.EntitlementContractHash = upProduct.EntitlementContractHash

			var refUpstreamSKU upstream.UpstreamSKU
			if targetUpstreamSKU != nil {
				refUpstreamSKU = *targetUpstreamSKU
			}
			if err := assignReservationMetadata(sku, upProduct, refUpstreamSKU, input.ConnectionID); err != nil {
				return fmt.Errorf("assign sku reservation metadata: %w", err)
			}
			if !preserveLocalContent && targetUpstreamSKU != nil && targetUpstreamSKU.SpecValues != nil {
				sku.SpecValuesJSON = targetUpstreamSKU.SpecValues
			}
			if !preserveLocalPrice && priceCalcReady {
				rawPrice := upProduct.PriceAmount
				if targetUpstreamSKU != nil && strings.TrimSpace(targetUpstreamSKU.PriceAmount) != "" {
					rawPrice = targetUpstreamSKU.PriceAmount
				}
				if upPrice, parseErr := decimal.NewFromString(strings.TrimSpace(rawPrice)); parseErr == nil {
					localPrice := money.FromDecimal(CalculateLocalPrice(upPrice, conn.ExchangeRate, markupPercent, conn.PriceRoundingMode).Round(2))
					localCost := money.FromDecimal(convertCurrency(upPrice, conn.ExchangeRate).Round(2))
					sku.PriceAmount = localPrice
					sku.CostPriceAmount = localCost
					newProductPrice = &localPrice
					newProductCost = &localCost
				}
			}
			sku.UpdatedAt = now
			if err := repos.SKUs.Update(sku); err != nil {
				return err
			}
		}

		if !preserveLocalPrice && newProductPrice != nil && newProductCost != nil {
			txProduct.PriceAmount = *newProductPrice
			txProduct.CostPriceAmount = *newProductCost
		}
		txProduct.UpdatedAt = now
		return repos.Products.Update(txProduct)
	}); err != nil {
		return nil, err
	}

	return &BindLocalProductResult{
		MappingID:               resultMapping.ID,
		ConnectionID:            resultMapping.ConnectionID,
		LocalProductID:          localProductID,
		UpstreamProductID:       resultMapping.UpstreamProductID,
		UpstreamStatus:          resultMapping.UpstreamStatus,
		LocalSKUID:              targetLocalSKU.ID,
		UpstreamSKUID:           boundUpstreamSKUID,
		UpstreamSKUCode:         boundUpstreamSKUCode,
		UpstreamStock:           boundUpstreamStock,
		EntitlementContractKind: extractEntitlementContractKind(upProduct.EntitlementContract),
		EntitlementContractHash: strings.TrimSpace(upProduct.EntitlementContractHash),
		Warnings:                warnings,
	}, nil
}

// UnbindLocalProduct 将已绑定的商品原地无损解绑为纯本地商品（manual 或 auto）。
// 事务内软删映射与 SKU 映射，并彻底清空 product_skus 上所有契约与 reservation_* 字段，
// 保留商品 ID / slug / 文案 / 售价与历史订单快照。
func (s *Service) UnbindLocalProduct(localProductID uint, input UnbindLocalProductInput) (*UnbindLocalProductResult, error) {
	if s == nil || s.products == nil || s.skus == nil || s.mappings == nil || s.skuMappings == nil {
		return nil, &mappingcontract.BindValidationError{
			Code:    "mapping_service_not_ready",
			Message: "上游映射服务依赖未完整初始化",
		}
	}
	if localProductID == 0 {
		return nil, &mappingcontract.BindValidationError{
			Code:    "invalid_product_id",
			Message: "商品 ID 必须为正整数",
		}
	}

	targetFulfillmentType := strings.ToLower(strings.TrimSpace(input.TargetFulfillmentType))
	if targetFulfillmentType == "" {
		targetFulfillmentType = constants.FulfillmentTypeManual
	}
	if targetFulfillmentType != constants.FulfillmentTypeManual && targetFulfillmentType != constants.FulfillmentTypeAuto {
		return nil, &mappingcontract.BindValidationError{
			Code:    "invalid_target_fulfillment_type",
			Message: "解绑后的目标交付方式仅支持 manual 或 auto",
		}
	}

	keepActive := boolOrDefault(input.KeepActive, true)
	updateManualStock := false
	newManualStock := 0
	if input.ManualStockTotal != nil {
		if *input.ManualStockTotal < -1 {
			return nil, &mappingcontract.BindValidationError{
				Code:    "invalid_manual_stock_total",
				Message: "manual_stock_total 必须为 -1（保持原值）或大于等于 0 的整数",
			}
		}
		if *input.ManualStockTotal >= 0 {
			updateManualStock = true
			newManualStock = *input.ManualStockTotal
		}
	}

	productIDStr := strconv.FormatUint(uint64(localProductID), 10)
	var wasMapped bool
	var clearedMappingID uint
	var clearedSKUCount int
	warnings := make([]string, 0)

	if err := s.withinBindTransaction(func(repos mappingcontract.BindRepositories) error {
		txProduct, err := repos.Products.GetByID(productIDStr)
		if err != nil {
			return err
		}
		if txProduct == nil {
			return mappingcontract.ErrLocalProductNotFound
		}

		activeMapping, err := repos.Mappings.GetByLocalProductID(localProductID)
		if err != nil {
			return err
		}
		if activeMapping != nil {
			wasMapped = true
			clearedMappingID = activeMapping.ID
			if err := repos.SKUMappings.DeleteByProductMapping(activeMapping.ID); err != nil {
				return err
			}
			if err := repos.Mappings.Delete(activeMapping.ID); err != nil {
				return err
			}
		} else if txProduct.IsMapped {
			wasMapped = true
		}

		txSKUs, err := repos.SKUs.ListByProduct(localProductID, false)
		if err != nil {
			return err
		}
		now := time.Now()
		for i := range txSKUs {
			sku := &txSKUs[i]
			clearSKUUpstreamTerms(sku)
			if updateManualStock && targetFulfillmentType == constants.FulfillmentTypeManual && sku.IsActive {
				sku.ManualStockTotal = newManualStock
			}
			sku.UpdatedAt = now
			if err := repos.SKUs.Update(sku); err != nil {
				return err
			}
			clearedSKUCount++
		}

		txProduct.IsMapped = false
		txProduct.FulfillmentType = targetFulfillmentType
		if !keepActive {
			txProduct.IsActive = false
		}
		if updateManualStock && targetFulfillmentType == constants.FulfillmentTypeManual {
			txProduct.ManualStockTotal = newManualStock
		}
		txProduct.UpdatedAt = now
		return repos.Products.Update(txProduct)
	}); err != nil {
		return nil, err
	}

	if !wasMapped {
		warnings = append(warnings, "该商品原本未处于上游绑定态，已幂等清理潜在契约残留并应用目标交付方式")
	}

	return &UnbindLocalProductResult{
		LocalProductID:        localProductID,
		Unbound:               true,
		WasMapped:             wasMapped,
		ClearedMappingID:      clearedMappingID,
		ClearedSKUCount:       clearedSKUCount,
		TargetFulfillmentType: targetFulfillmentType,
		Warnings:              warnings,
	}, nil
}

// SyncLocalProduct 针对单个已绑定商品实时拉取其 upstream_product_id（支持 include_inactive=true），
// 更新 sku_mappings.upstream_stock、entitlement_contract_json/hash 与 manual_form_schema_json。
// 默认 preserve_local_price=true、preserve_local_content=true 严锁本地售价与文案；
// 成品 IsActive=true && StockQuantity=0 时保持本地商品与 SKU 上架（展示售罄）而不强制下架。
func (s *Service) SyncLocalProduct(localProductID uint, input SyncLocalProductInput) (*SyncLocalProductResult, error) {
	if s == nil || s.products == nil || s.skus == nil || s.mappings == nil || s.skuMappings == nil || s.connections == nil {
		return nil, &mappingcontract.BindValidationError{
			Code:    "mapping_service_not_ready",
			Message: "上游映射服务依赖未完整初始化",
		}
	}
	if localProductID == 0 {
		return nil, &mappingcontract.BindValidationError{
			Code:    "invalid_product_id",
			Message: "商品 ID 必须为正整数",
		}
	}

	preserveLocalPrice := boolOrDefault(input.PreserveLocalPrice, true)
	preserveLocalContent := boolOrDefault(input.PreserveLocalContent, true)
	syncManualForm := boolOrDefault(input.SyncManualForm, true)
	includeInactive := boolOrDefault(input.IncludeInactive, true)

	productIDStr := strconv.FormatUint(uint64(localProductID), 10)
	localProduct, err := s.products.GetByID(productIDStr)
	if err != nil {
		return nil, err
	}
	if localProduct == nil {
		return nil, mappingcontract.ErrLocalProductNotFound
	}

	mapping, err := s.mappings.GetByLocalProductID(localProductID)
	if err != nil {
		return nil, err
	}
	if mapping == nil {
		return nil, mappingcontract.ErrMappingNotFound
	}

	conn, err := s.connections.GetByID(mapping.ConnectionID)
	if err != nil {
		return nil, err
	}
	if conn == nil || conn.DeletedAt != nil {
		return nil, siteconnectioncontract.ErrNotFound
	}
	adapter, err := s.connections.GetAdapter(conn)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	warnings := make([]string, 0)
	now := time.Now()
	upProduct, err := upstream.GetProductWithOpts(ctx, adapter, mapping.UpstreamProductID, upstream.GetProductOpts{IncludeInactive: includeInactive})
	if err != nil {
		if errors.Is(err, upstream.ErrUpstreamProductDeleted) {
			if txErr := s.markLocalMappingSyncStatusInTx(localProductID, mappingdomain.UpstreamStatusDeleted, true, now); txErr != nil {
				return nil, txErr
			}
			return &SyncLocalProductResult{
				MappingID:         mapping.ID,
				ConnectionID:      mapping.ConnectionID,
				LocalProductID:    localProductID,
				UpstreamProductID: mapping.UpstreamProductID,
				UpstreamStatus:    mappingdomain.UpstreamStatusDeleted,
				Warnings:          []string{"上游标品已被删除，已停用映射并将上游库存置零"},
			}, nil
		}
		if errors.Is(err, upstream.ErrUpstreamProductUnavailable) {
			if txErr := s.markLocalMappingSyncStatusInTx(localProductID, mappingdomain.UpstreamStatusInactive, false, now); txErr != nil {
				return nil, txErr
			}
			return &SyncLocalProductResult{
				MappingID:         mapping.ID,
				ConnectionID:      mapping.ConnectionID,
				LocalProductID:    localProductID,
				UpstreamProductID: mapping.UpstreamProductID,
				UpstreamStatus:    mappingdomain.UpstreamStatusInactive,
				Warnings:          []string{"上游标品当前不可用/未启用，已将上游库存置零"},
			}, nil
		}
		return nil, fmt.Errorf("fetch upstream product: %w", err)
	}
	if upProduct == nil {
		return nil, mappingcontract.ErrUpstreamProductNotFound
	}

	if err := validateReservationCatalog(upProduct, mapping.ConnectionID); err != nil {
		return nil, errors.Join(fmt.Errorf("validate upstream reservation metadata: %w", err), s.quarantineReservationCatalog(mapping))
	}

	var markupPercent decimal.Decimal
	priceCalcReady := false
	if !preserveLocalPrice && conn.AutoSyncPrice {
		var categoryParents map[uint]uint
		if categoryMarkupsNeedParents(conn.CategoryMarkups, upProduct.CategoryID) {
			parents, ok := s.upstreamCategoryParents(ctx, adapter, conn)
			if !ok {
				warnings = append(warnings, "上游分类树不可用，已跳过自动改价并保留本地原售价")
				logger.Warnw("sync_local_product_skip_price_category_tree_unavailable",
					"mapping_id", mapping.ID, "local_product_id", localProductID)
			} else {
				categoryParents = parents
				priceCalcReady = true
			}
		} else {
			priceCalcReady = true
		}
		if priceCalcReady {
			markupPercent = ResolveCategoryMarkup(conn.PriceMarkupPercent, conn.CategoryMarkups, upProduct.CategoryID, categoryParents)
		}
	}

	upstreamFulfillment := upProduct.FulfillmentType
	if upstreamFulfillment != constants.FulfillmentTypeAuto {
		upstreamFulfillment = constants.FulfillmentTypeManual
	}
	upstreamStatus := mappingdomain.UpstreamStatusActive
	if !upProduct.IsActive {
		upstreamStatus = mappingdomain.UpstreamStatusInactive
		warnings = append(warnings, "上游标品当前处于未启用状态，已同步最新契约并将可售状态标为不可售")
	}

	upstreamSKUMap := make(map[uint]upstream.UpstreamSKU, len(upProduct.SKUs))
	for _, us := range upProduct.SKUs {
		upstreamSKUMap[us.ID] = us
	}

	if err := s.withinBindTransaction(func(repos mappingcontract.BindRepositories) error {
		txProduct, txErr := repos.Products.GetByID(productIDStr)
		if txErr != nil {
			return txErr
		}
		if txProduct == nil {
			return mappingcontract.ErrLocalProductNotFound
		}
		txMapping, txErr := repos.Mappings.GetByLocalProductID(localProductID)
		if txErr != nil {
			return txErr
		}
		if txMapping == nil {
			return mappingcontract.ErrMappingNotFound
		}

		txSKUMappings, txErr := repos.SKUMappings.ListByProductMapping(txMapping.ID)
		if txErr != nil {
			return txErr
		}

		for i := range txSKUMappings {
			sm := &txSKUMappings[i]
			upSKU, ok := upstreamSKUMap[sm.UpstreamSKUID]
			if !ok {
				sm.UpstreamIsActive = false
				sm.UpstreamStock = 0
				sm.StockSyncedAt = &now
				if err := repos.SKUMappings.Update(sm); err != nil {
					return err
				}
				continue
			}

			skuActive := resolveSyncedUpstreamSKUActive(upProduct, upSKU)
			if !upProduct.IsActive {
				skuActive = false
			}
			upPrice, priceErr := decimal.NewFromString(strings.TrimSpace(upSKU.PriceAmount))
			if priceErr == nil {
				sm.UpstreamPrice = money.FromDecimal(upPrice.Round(2))
			}
			sm.UpstreamIsActive = skuActive
			sm.UpstreamStock = upSKU.StockQuantity
			sm.StockSyncedAt = &now
			if err := repos.SKUMappings.Update(sm); err != nil {
				return err
			}

			localSKU, skuErr := repos.SKUs.GetByID(sm.LocalSKUID)
			if skuErr != nil {
				return skuErr
			}
			if localSKU == nil {
				continue
			}
			localSKU.EntitlementContractJSON = upProduct.EntitlementContract
			localSKU.EntitlementContractHash = upProduct.EntitlementContractHash
			if err := assignReservationMetadata(localSKU, upProduct, upSKU, txMapping.ConnectionID); err != nil {
				return fmt.Errorf("sync sku reservation metadata: %w", err)
			}
			if upProduct.IsActive {
				// 成品 IsActive=true && StockQuantity=0 时 skuActive=true，绝不把本地 SKU 强行置 false
				localSKU.IsActive = skuActive
			}
			if !preserveLocalContent && upSKU.SpecValues != nil {
				localSKU.SpecValuesJSON = upSKU.SpecValues
			}
			if !preserveLocalPrice && conn.AutoSyncPrice && priceCalcReady && priceErr == nil {
				localSKU.PriceAmount = money.FromDecimal(CalculateLocalPrice(upPrice, conn.ExchangeRate, markupPercent, conn.PriceRoundingMode).Round(2))
				localSKU.CostPriceAmount = money.FromDecimal(convertCurrency(upPrice, conn.ExchangeRate).Round(2))
			}
			localSKU.UpdatedAt = now
			if err := repos.SKUs.Update(localSKU); err != nil {
				return err
			}
		}

		// 若无 SKU 映射且上游也无显式 SKU，兼容刷新 DEFAULT SKU 契约
		if len(txSKUMappings) == 0 && len(upProduct.SKUs) == 0 {
			txSKUs, listErr := repos.SKUs.ListByProduct(localProductID, false)
			if listErr != nil {
				return listErr
			}
			for i := range txSKUs {
				if txSKUs[i].SKUCode != productdomain.DefaultSKUCode {
					continue
				}
				txSKUs[i].EntitlementContractJSON = upProduct.EntitlementContract
				txSKUs[i].EntitlementContractHash = upProduct.EntitlementContractHash
				if err := assignReservationMetadata(&txSKUs[i], upProduct, upstream.UpstreamSKU{}, txMapping.ConnectionID); err != nil {
					return fmt.Errorf("sync default sku reservation metadata: %w", err)
				}
				txSKUs[i].UpdatedAt = now
				if err := repos.SKUs.Update(&txSKUs[i]); err != nil {
					return err
				}
			}
		}

		if fulfillmentterms.SingleUnitKind(upProduct.EntitlementContract) != "" {
			txProduct.MaxPurchaseQuantity = 1
		}
		if syncManualForm && upProduct.ManualFormSchema != nil {
			txProduct.ManualFormSchemaJSON = upProduct.ManualFormSchema
		}
		if !preserveLocalContent {
			if len(upProduct.Title) > 0 {
				txProduct.TitleJSON = upProduct.Title
			}
			if upProduct.Description != nil {
				txProduct.DescriptionJSON = upProduct.Description
			}
			if upProduct.Content != nil {
				txProduct.ContentJSON = upProduct.Content
			}
		}
		if !preserveLocalPrice && conn.AutoSyncPrice && priceCalcReady {
			txSKUs, listErr := repos.SKUs.ListByProduct(localProductID, false)
			if listErr == nil {
				minPrice := decimal.Zero
				minCost := decimal.Zero
				hasActive := false
				for _, item := range txSKUs {
					if !item.IsActive {
						continue
					}
					if !hasActive {
						minPrice = item.PriceAmount.Decimal
						minCost = item.CostPriceAmount.Decimal
						hasActive = true
						continue
					}
					if item.PriceAmount.Decimal.LessThan(minPrice) {
						minPrice = item.PriceAmount.Decimal
					}
					if item.CostPriceAmount.Decimal.LessThan(minCost) {
						minCost = item.CostPriceAmount.Decimal
					}
				}
				if hasActive {
					txProduct.PriceAmount = money.FromDecimal(minPrice.Round(2))
					txProduct.CostPriceAmount = money.FromDecimal(minCost.Round(2))
				}
			}
		}
		txProduct.UpdatedAt = now
		if err := repos.Products.Update(txProduct); err != nil {
			return err
		}

		txMapping.UpstreamCategoryID = upProduct.CategoryID
		txMapping.UpstreamFulfillmentType = upstreamFulfillment
		txMapping.UpstreamStatus = upstreamStatus
		txMapping.LastSyncedAt = &now
		txMapping.UpdatedAt = now
		return repos.Mappings.Update(txMapping)
	}); err != nil {
		return nil, err
	}

	return &SyncLocalProductResult{
		MappingID:               mapping.ID,
		ConnectionID:            mapping.ConnectionID,
		LocalProductID:          localProductID,
		UpstreamProductID:       mapping.UpstreamProductID,
		UpstreamStatus:          upstreamStatus,
		EntitlementContractKind: extractEntitlementContractKind(upProduct.EntitlementContract),
		EntitlementContractHash: strings.TrimSpace(upProduct.EntitlementContractHash),
		Warnings:                warnings,
	}, nil
}

func (s *Service) markLocalMappingSyncStatusInTx(localProductID uint, status string, disableMapping bool, now time.Time) error {
	return s.withinBindTransaction(func(repos mappingcontract.BindRepositories) error {
		txMapping, err := repos.Mappings.GetByLocalProductID(localProductID)
		if err != nil {
			return err
		}
		if txMapping == nil {
			return mappingcontract.ErrMappingNotFound
		}
		txSKUMappings, err := repos.SKUMappings.ListByProductMapping(txMapping.ID)
		if err != nil {
			return err
		}
		for i := range txSKUMappings {
			txSKUMappings[i].UpstreamIsActive = false
			txSKUMappings[i].UpstreamStock = 0
			txSKUMappings[i].StockSyncedAt = &now
			if err := repos.SKUMappings.Update(&txSKUMappings[i]); err != nil {
				return err
			}
		}
		txMapping.UpstreamStatus = status
		txMapping.LastSyncedAt = &now
		txMapping.UpdatedAt = now
		if disableMapping {
			txMapping.IsActive = false
		}
		return repos.Mappings.Update(txMapping)
	})
}

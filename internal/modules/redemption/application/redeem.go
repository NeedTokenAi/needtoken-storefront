package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	orderriskcontract "github.com/dujiao-next/internal/modules/orderrisk/contract"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptiondomain "github.com/dujiao-next/internal/modules/redemption/domain"
	"github.com/dujiao-next/internal/shared/fulfillmentterms"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/shared/serial"

	"github.com/shopspring/decimal"
)

const (
	guestPasswordMinRunes  = 6
	maxIdempotencyKeyBytes = 64
)

// Redeem 原子核销卡密并创建已支付订单与专属支付凭据。
// 严格遵守 SQLite 单连接事务红线：所有外部 HTTP 预检、配置读取均在事务外完成；
// 事务内仅执行极短纯 DB 原子 CAS + 建单 + 写支付凭据 + 写 Outbox；提交后异步触发履约。
func (s *Service) Redeem(ctx context.Context, input redemptioncontract.RedeemInput) (*redemptioncontract.RedeemResult, error) {
	if s == nil || s.repo == nil || s.uow == nil || s.catalog == nil {
		return nil, redemptioncontract.ErrNotConfigured
	}
	if ctx == nil {
		ctx = context.Background()
	}

	canonical, isGiftCard, ok := redemptiondomain.NormalizeCode(input.Code)
	if isGiftCard {
		return nil, redemptioncontract.ErrCodeIsGiftCard
	}
	if !ok {
		return nil, redemptioncontract.ErrInvalidOrUnavailable
	}
	codeHash := redemptiondomain.HashCode(canonical)

	idemKey := strings.TrimSpace(input.IdempotencyKey)
	if len(idemKey) > maxIdempotencyKeyBytes {
		return nil, redemptioncontract.ErrInvalidInput
	}
	var idemKeyPtr *string
	if idemKey != "" {
		k := idemKey
		idemKeyPtr = &k
	}

	// 1. 事务外幂等检查（携带 idempotency_key 时）
	if idemKey != "" {
		existing, err := s.repo.GetVoucherByIdempotencyKey(idemKey)
		if err != nil {
			return nil, err
		}
		if existing != nil {
			if existing.CodeHash != codeHash {
				return nil, redemptioncontract.ErrConflict
			}
			if existing.Status == redemptiondomain.VoucherStatusRedeemed && strings.TrimSpace(existing.OrderNo) != "" {
				return s.buildIdempotentRedeemResult(existing, input.UserID, input.Email)
			}
			return nil, redemptioncontract.ErrConflict
		}
	}

	// 2. 事务外只读加载卡密、商品/SKU 及站点配置
	voucher, err := s.repo.GetVoucherByCodeHash(codeHash)
	if err != nil {
		return nil, err
	}
	if voucher == nil {
		return nil, redemptioncontract.ErrInvalidOrUnavailable
	}

	now := s.now().UTC()
	switch voucher.Status {
	case redemptiondomain.VoucherStatusVoided:
		return nil, redemptioncontract.ErrVoided
	case redemptiondomain.VoucherStatusLocked:
		return nil, redemptioncontract.ErrConflict
	case redemptiondomain.VoucherStatusRedeemed:
		if input.UserID > 0 && voucher.RedeemedUserID != nil && *voucher.RedeemedUserID == input.UserID && strings.TrimSpace(voucher.OrderNo) != "" {
			return s.buildIdempotentRedeemResult(voucher, input.UserID, input.Email)
		}
		return nil, redemptioncontract.ErrAlreadyRedeemed
	case redemptiondomain.VoucherStatusUnused:
		if voucher.IsExpired(now) {
			return nil, redemptioncontract.ErrExpired
		}
	default:
		return nil, redemptioncontract.ErrInvalidOrUnavailable
	}

	item, err := s.catalog.GetProductAndSKU(voucher.ProductID, voucher.SKUID)
	if err != nil {
		return nil, err
	}
	if item == nil || !item.ProductIsActive || !item.SKUIsActive {
		return nil, redemptioncontract.ErrProductUnavailable
	}

	cls := classifyCatalogItem(item)
	if cls.requiresLogin && input.UserID == 0 {
		return nil, redemptioncontract.ErrLoginRequired
	}

	// 校验/生成游客邮箱与高强度随机查询密码
	var guestEmail string
	var plainGuestPassword string
	var userIDPtr *uint
	if input.UserID > 0 {
		uid := input.UserID
		userIDPtr = &uid
	} else {
		guestEmail, err = normalizeGuestEmail(input.Email)
		if err != nil {
			return nil, err
		}
		plainGuestPassword = strings.TrimSpace(input.GuestPassword)
		if plainGuestPassword == "" {
			plainGuestPassword, err = redemptiondomain.GenerateGuestPassword()
			if err != nil {
				return nil, err
			}
		} else if utf8.RuneCountInString(plainGuestPassword) < guestPasswordMinRunes {
			return nil, redemptioncontract.ErrGuestPasswordTooShort
		}
	}

	// 事务外读取站点币种（禁止在事务内触碰全局配置查询）
	currency := strings.ToUpper(strings.TrimSpace(s.catalog.GetSiteCurrency()))
	if currency == "" {
		currency = constants.SiteCurrencyDefault
	}
	if batches, batchErr := s.repo.GetBatchesByIDs([]uint{voucher.BatchID}); batchErr == nil {
		if batch, exists := batches[voucher.BatchID]; exists && strings.TrimSpace(batch.Currency) != "" {
			currency = strings.ToUpper(strings.TrimSpace(batch.Currency))
		}
	}

	// 3. 事务外本地库存 & 上游资格预检（所有 HTTP 均发生在开事务之前！）
	fulfillmentType := normalizeFulfillmentType(item.ProductFulfillmentType)
	var planRoute *redemptioncontract.PlanRoute
	var planRawContract []byte

	switch fulfillmentType {
	case constants.FulfillmentTypeManual:
		if item.EnforceManualSKUStock && item.ManualSKUAvailable < 1 {
			return nil, redemptioncontract.ErrStockInsufficient
		}
	case constants.FulfillmentTypeAuto:
		available, stockErr := s.catalog.CountAvailableCardSecrets(item.ProductID, item.SKUID)
		if stockErr != nil {
			return nil, stockErr
		}
		if available < 1 {
			return nil, redemptioncontract.ErrStockInsufficient
		}
	case constants.FulfillmentTypeUpstream:
		if cls.isAPIPlan {
			if len(item.EntitlementContractJSON) == 0 {
				return nil, redemptioncontract.ErrProductUnavailable
			}
			raw, marshalErr := json.Marshal(item.EntitlementContractJSON)
			if marshalErr != nil {
				return nil, redemptioncontract.ErrProductUnavailable
			}
			planRawContract = raw
			if s.prechecker != nil {
				route, planErr := s.prechecker.PreparePlanCheckout(item.SKUID, input.UserID, 1, raw, item.EntitlementContractHash)
				if planErr != nil || route.ConnectionID == 0 || route.UpstreamSKUID == 0 {
					return nil, redemptioncontract.ErrProductUnavailable
				}
				planRoute = &route
			}
		} else if kind := fulfillmentterms.SingleUnitKind(item.EntitlementContractJSON); kind != "" {
			// 卡密核销走受信任专属通道：执行上游资格预检，放行 requiresOnlinePayment 标记。
			if s.prechecker != nil {
				if _, checkErr := s.prechecker.CheckFulfillmentCheckout(item.SKUID, kind, item.EntitlementContractHash); checkErr != nil {
					return nil, redemptioncontract.ErrProductUnavailable
				}
			}
		} else if s.prechecker != nil {
			if stockErr := s.prechecker.EnsureUpstreamStock(item.SKUID, 1); stockErr != nil {
				return nil, redemptioncontract.ErrStockInsufficient
			}
		}
	default:
		return nil, redemptioncontract.ErrProductUnavailable
	}

	// 4. 构造订单、订单项快照与专属支付凭据
	orderNo := serial.Generate("DJ")
	skuPrice := item.SKUPriceAmount.Decimal.Round(2)
	if skuPrice.IsNegative() {
		skuPrice = decimal.Zero
	}
	orderItem := buildRedemptionOrderItem(voucher, item, skuPrice, fulfillmentType, planRoute, planRawContract, now)

	// 5. 区分常规直通短事务 vs 需外部稀缺预留的两阶段事务
	if fulfillmentType == constants.FulfillmentTypeUpstream && item.RequiresReservation {
		return s.redeemWithReservation(ctx, redeemExecutionContext{
			voucher:            voucher,
			item:               item,
			classification:     cls,
			input:              input,
			now:                now,
			currency:           currency,
			orderNo:            orderNo,
			skuPrice:           skuPrice,
			orderItem:          orderItem,
			fulfillmentType:    fulfillmentType,
			userIDPtr:          userIDPtr,
			guestEmail:         guestEmail,
			plainGuestPassword: plainGuestPassword,
			idemKeyPtr:         idemKeyPtr,
		})
	}

	return s.redeemDirect(redeemExecutionContext{
		voucher:            voucher,
		item:               item,
		classification:     cls,
		input:              input,
		now:                now,
		currency:           currency,
		orderNo:            orderNo,
		skuPrice:           skuPrice,
		orderItem:          orderItem,
		fulfillmentType:    fulfillmentType,
		userIDPtr:          userIDPtr,
		guestEmail:         guestEmail,
		plainGuestPassword: plainGuestPassword,
		idemKeyPtr:         idemKeyPtr,
	})
}

type redeemExecutionContext struct {
	voucher            *redemptiondomain.RedemptionVoucher
	item               *redemptioncontract.CatalogItem
	classification     itemClassification
	input              redemptioncontract.RedeemInput
	now                time.Time
	currency           string
	orderNo            string
	skuPrice           decimal.Decimal
	orderItem          orderdomain.OrderItem
	fulfillmentType    string
	userIDPtr          *uint
	guestEmail         string
	plainGuestPassword string
	idemKeyPtr         *string
}

func (s *Service) redeemDirect(exec redeemExecutionContext) (*redemptioncontract.RedeemResult, error) {
	paidAt := exec.now
	order := buildRedemptionOrder(exec, constants.OrderStatusPaid, &paidAt, nil)
	payment := buildRedemptionPayment(exec.voucher, exec.orderNo, exec.currency, exec.now)

	err := s.uow.WithinRedeemTransaction(func(tx redemptioncontract.RedeemTransaction) error {
		claimed, claimErr := tx.ClaimUnusedForRedeem(redemptioncontract.ClaimRedeemParams{
			CodeHash:       exec.voucher.CodeHash,
			Now:            exec.now,
			UserID:         exec.userIDPtr,
			GuestEmail:     exec.guestEmail,
			IdempotencyKey: exec.idemKeyPtr,
		})
		if claimErr != nil {
			return claimErr
		}
		if !claimed {
			return redemptioncontract.ErrConflict
		}

		items := []orderdomain.OrderItem{exec.orderItem}
		if err := tx.CreateOrder(order, items); err != nil {
			return err
		}

		switch exec.fulfillmentType {
		case constants.FulfillmentTypeAuto:
			if err := tx.ReserveAutoCardSecret(exec.item.ProductID, exec.item.SKUID, order.ID, exec.now); err != nil {
				return err
			}
		case constants.FulfillmentTypeManual:
			if err := tx.ReserveAndConsumeManualStock(exec.item.ProductID, exec.item.SKUID, exec.item.EnforceManualSKUStock); err != nil {
				return err
			}
		}

		payment.OrderID = order.ID
		if err := tx.CreatePayment(payment); err != nil {
			return err
		}

		if exec.fulfillmentType == constants.FulfillmentTypeUpstream {
			if err := tx.RecordPaidFulfillment(order.ID, exec.now); err != nil {
				return err
			}
		}

		return tx.AttachOrder(exec.voucher.ID, order.ID, order.OrderNo, exec.now)
	})
	if err != nil {
		return s.handleRedeemTransactionError(err, exec.voucher.CodeHash, exec.input.UserID, exec.input.Email, exec.idemKeyPtr)
	}

	s.logRedeemSuccess(exec.voucher, order, exec.classification.orderKind)
	s.dispatchPostRedeem(order.ID, exec.fulfillmentType, false)

	return &redemptioncontract.RedeemResult{
		OrderNo:               order.OrderNo,
		GuestEmail:            exec.guestEmail,
		GuestPassword:         exec.plainGuestPassword,
		OrderKind:             exec.classification.orderKind,
		RequiresAuthorization: exec.classification.requiresAuthorization,
		AuthorizationPlatform: exec.classification.authorizationPlatform,
		NextPath:              buildOrderNextPath(exec.input.UserID, order.OrderNo),
		Idempotent:            false,
	}, nil
}

func (s *Service) redeemWithReservation(ctx context.Context, exec redeemExecutionContext) (*redemptioncontract.RedeemResult, error) {
	if s.reservations == nil {
		return nil, redemptioncontract.ErrProductUnavailable
	}
	lockToken, err := redemptiondomain.GenerateLockToken()
	if err != nil {
		return nil, err
	}
	expiresAt := exec.now.Add(15 * time.Minute)
	order := buildRedemptionOrder(exec, constants.OrderStatusPendingPayment, nil, &expiresAt)

	// 短事务 1：CAS 抢锁卡密为 locked 并落 pending_payment 订单（供外部稀缺预留绑定）
	err = s.uow.WithinRedeemTransaction(func(tx redemptioncontract.RedeemTransaction) error {
		locked, lockErr := tx.LockUnused(redemptioncontract.LockVoucherParams{
			CodeHash:       exec.voucher.CodeHash,
			Now:            exec.now,
			LockToken:      lockToken,
			UserID:         exec.userIDPtr,
			GuestEmail:     exec.guestEmail,
			IdempotencyKey: exec.idemKeyPtr,
		})
		if lockErr != nil {
			return lockErr
		}
		if !locked {
			return redemptioncontract.ErrConflict
		}
		items := []orderdomain.OrderItem{exec.orderItem}
		if err := tx.CreateOrder(order, items); err != nil {
			return err
		}
		return tx.AttachOrder(exec.voucher.ID, order.ID, order.OrderNo, exec.now)
	})
	if err != nil {
		return s.handleRedeemTransactionError(err, exec.voucher.CodeHash, exec.input.UserID, exec.input.Email, exec.idemKeyPtr)
	}

	// 事务外执行稀缺库存外部锁号
	if resErr := s.reservations.EnsureBeforePayment(ctx, order.ID); resErr != nil {
		releaseNow := s.now().UTC()
		_ = s.uow.WithinRedeemTransaction(func(tx redemptioncontract.RedeemTransaction) error {
			_ = tx.UpdateOrderStatus(order.ID, constants.OrderStatusCanceled, map[string]interface{}{
				"canceled_at": releaseNow,
				"updated_at":  releaseNow,
			})
			_, _ = tx.ReleaseLocked(exec.voucher.ID, lockToken, releaseNow)
			return nil
		})
		return nil, redemptioncontract.ErrStockInsufficient
	}

	// 短事务 2：确认落盘为已支付 + 专属支付凭据 + Outbox + 卡密终态 redeemed
	finalNow := s.now().UTC()
	payment := buildRedemptionPayment(exec.voucher, order.OrderNo, exec.currency, finalNow)
	payment.OrderID = order.ID
	err = s.uow.WithinRedeemTransaction(func(tx redemptioncontract.RedeemTransaction) error {
		finalized, finErr := tx.FinalizeLocked(redemptioncontract.FinalizeLockedParams{
			VoucherID: exec.voucher.ID,
			LockToken: lockToken,
			OrderID:   order.ID,
			OrderNo:   order.OrderNo,
			Now:       finalNow,
		})
		if finErr != nil {
			return finErr
		}
		if !finalized {
			return redemptioncontract.ErrConflict
		}
		if err := tx.UpdateOrderStatus(order.ID, constants.OrderStatusPaid, map[string]interface{}{
			"paid_at":    finalNow,
			"updated_at": finalNow,
		}); err != nil {
			return err
		}
		if err := tx.CreatePayment(payment); err != nil {
			return err
		}
		return tx.RecordPaidFulfillment(order.ID, finalNow)
	})
	if err != nil {
		return nil, err
	}

	s.logRedeemSuccess(exec.voucher, order, exec.classification.orderKind)
	s.dispatchPostRedeem(order.ID, exec.fulfillmentType, true)

	return &redemptioncontract.RedeemResult{
		OrderNo:               order.OrderNo,
		GuestEmail:            exec.guestEmail,
		GuestPassword:         exec.plainGuestPassword,
		OrderKind:             exec.classification.orderKind,
		RequiresAuthorization: exec.classification.requiresAuthorization,
		AuthorizationPlatform: exec.classification.authorizationPlatform,
		NextPath:              buildOrderNextPath(exec.input.UserID, order.OrderNo),
		Idempotent:            false,
	}, nil
}

func (s *Service) handleRedeemTransactionError(err error, codeHash string, userID uint, email string, idemKeyPtr *string) (*redemptioncontract.RedeemResult, error) {
	if errors.Is(err, redemptioncontract.ErrStockInsufficient) {
		return nil, redemptioncontract.ErrStockInsufficient
	}
	// 并发场景下若被同一幂等键或同一登录用户抢先完成，安全回查并幂等返回；其余一律返回精确冲突错误。
	if idemKeyPtr != nil && strings.TrimSpace(*idemKeyPtr) != "" {
		if existing, lookupErr := s.repo.GetVoucherByIdempotencyKey(*idemKeyPtr); lookupErr == nil && existing != nil {
			if existing.CodeHash == codeHash && existing.Status == redemptiondomain.VoucherStatusRedeemed && strings.TrimSpace(existing.OrderNo) != "" {
				return s.buildIdempotentRedeemResult(existing, userID, email)
			}
			return nil, redemptioncontract.ErrConflict
		}
	}
	if errors.Is(err, redemptioncontract.ErrConflict) {
		if current, lookupErr := s.repo.GetVoucherByCodeHash(codeHash); lookupErr == nil && current != nil {
			now := s.now().UTC()
			switch current.Status {
			case redemptiondomain.VoucherStatusRedeemed:
				if userID > 0 && current.RedeemedUserID != nil && *current.RedeemedUserID == userID && strings.TrimSpace(current.OrderNo) != "" {
					return s.buildIdempotentRedeemResult(current, userID, email)
				}
				return nil, redemptioncontract.ErrAlreadyRedeemed
			case redemptiondomain.VoucherStatusVoided:
				return nil, redemptioncontract.ErrVoided
			case redemptiondomain.VoucherStatusUnused:
				if current.IsExpired(now) {
					return nil, redemptioncontract.ErrExpired
				}
			}
		}
		return nil, redemptioncontract.ErrConflict
	}
	return nil, err
}

func (s *Service) buildIdempotentRedeemResult(voucher *redemptiondomain.RedemptionVoucher, userID uint, rawEmail string) (*redemptioncontract.RedeemResult, error) {
	if voucher == nil || strings.TrimSpace(voucher.OrderNo) == "" {
		return nil, redemptioncontract.ErrConflict
	}
	if voucher.RedeemedUserID != nil && *voucher.RedeemedUserID > 0 {
		if userID != *voucher.RedeemedUserID {
			return nil, redemptioncontract.ErrConflict
		}
	} else {
		if userID != 0 {
			return nil, redemptioncontract.ErrConflict
		}
		normalizedEmail := strings.ToLower(strings.TrimSpace(rawEmail))
		if normalizedEmail == "" || !strings.EqualFold(normalizedEmail, strings.TrimSpace(voucher.RedeemedGuestEmail)) {
			return nil, redemptioncontract.ErrConflict
		}
	}

	item, _ := s.catalog.GetProductAndSKU(voucher.ProductID, voucher.SKUID)
	cls := classifyCatalogItem(item)
	return &redemptioncontract.RedeemResult{
		OrderNo:               voucher.OrderNo,
		GuestEmail:            voucher.RedeemedGuestEmail,
		OrderKind:             cls.orderKind,
		RequiresAuthorization: cls.requiresAuthorization,
		AuthorizationPlatform: cls.authorizationPlatform,
		NextPath:              buildOrderNextPath(userID, voucher.OrderNo),
		Idempotent:            true,
	}, nil
}

func (s *Service) dispatchPostRedeem(orderID uint, fulfillmentType string, hasReservation bool) {
	if s.dispatcher == nil || orderID == 0 {
		return
	}
	switch fulfillmentType {
	case constants.FulfillmentTypeUpstream:
		s.dispatcher.DispatchUpstreamProcurement(orderID, hasReservation)
	case constants.FulfillmentTypeAuto:
		s.dispatcher.DispatchAutoFulfillment(orderID)
	}
	s.dispatcher.DispatchOrderPaidEmail(orderID)
}

func (s *Service) logRedeemSuccess(voucher *redemptiondomain.RedemptionVoucher, order *orderdomain.Order, orderKind string) {
	if voucher == nil || order == nil {
		return
	}
	// 严格禁止记录卡密明文与游客密码明文，仅记录脱敏码与业务 ID。
	logger.Infow("redemption_voucher_redeemed",
		"voucher_id", voucher.ID,
		"batch_no", voucher.BatchNo,
		"code_masked", voucher.CodeMasked,
		"payment_environment", voucher.PaymentEnvironment,
		"order_id", order.ID,
		"order_no", order.OrderNo,
		"order_kind", orderKind,
		"user_id", order.UserID,
	)
}

func buildRedemptionOrder(exec redeemExecutionContext, status string, paidAt, expiresAt *time.Time) *orderdomain.Order {
	clientIP := strings.TrimSpace(exec.input.ClientIP)
	return &orderdomain.Order{
		OrderNo:                 exec.orderNo,
		UserID:                  exec.input.UserID,
		GuestEmail:              exec.guestEmail,
		GuestPassword:           exec.plainGuestPassword,
		GuestLocale:             strings.TrimSpace(exec.input.Locale),
		Status:                  status,
		Currency:                exec.currency,
		OriginalAmount:          money.FromDecimal(exec.skuPrice),
		DiscountAmount:          money.FromDecimal(exec.skuPrice),
		MemberDiscountAmount:    money.FromDecimal(decimal.Zero),
		PromotionDiscountAmount: money.FromDecimal(decimal.Zero),
		WholesaleDiscountAmount: money.FromDecimal(decimal.Zero),
		TotalAmount:             money.FromDecimal(decimal.Zero),
		WalletPaidAmount:        money.FromDecimal(decimal.Zero),
		OnlinePaidAmount:        money.FromDecimal(decimal.Zero),
		RefundedAmount:          money.FromDecimal(decimal.Zero),
		AffiliateProfileID:      nil,
		AffiliateCode:           "",
		ResellerID:              exec.input.ResellerID,
		ResellerDomain:          strings.TrimSpace(exec.input.ResellerDomain),
		ResellerProfitAmount:    money.FromDecimal(decimal.Zero),
		ClientIP:                clientIP,
		UserAgent:               trimToBytes(exec.input.UserAgent, 512),
		ClientFingerprint:       trimToBytes(exec.input.ClientFingerprint, 128),
		RiskIP:                  orderriskcontract.NormalizeRiskIP(clientIP),
		ExpiresAt:               expiresAt,
		PaidAt:                  paidAt,
		CreatedAt:               exec.now,
		UpdatedAt:               exec.now,
	}
}

func buildRedemptionOrderItem(
	voucher *redemptiondomain.RedemptionVoucher,
	item *redemptioncontract.CatalogItem,
	skuPrice decimal.Decimal,
	fulfillmentType string,
	planRoute *redemptioncontract.PlanRoute,
	planRawContract []byte,
	now time.Time,
) orderdomain.OrderItem {
	skuSnapshot := jsonmap.JSON{
		"sku_id":                      item.SKUID,
		"entitlement_contract":        item.EntitlementContractJSON,
		"entitlement_contract_hash":   item.EntitlementContractHash,
		"requires_reservation":        item.RequiresReservation,
		"reservation_policy_known":    item.ReservationPolicyKnown,
		"reservation_contract":        cloneJSONMap(item.ReservationContractJSON),
		"reservation_connection_id":   strconv.FormatUint(uint64(item.ReservationConnectionID), 10),
		"reservation_upstream_sku_id": strconv.FormatUint(uint64(item.ReservationUpstreamSKUID), 10),
		"sku_code":                    item.SKUCode,
		"spec_values":                 cloneJSONMap(item.SKUSpecValues),
		"image":                       firstImage(item.ProductImages),
		"redemption_voucher_id":       voucher.ID,
		"redemption_batch_no":         voucher.BatchNo,
	}
	if planRoute != nil {
		skuSnapshot["api_plan"] = true
		skuSnapshot["plan_checkout_connection_id"] = strconv.FormatUint(uint64(planRoute.ConnectionID), 10)
		skuSnapshot["plan_checkout_upstream_sku_id"] = strconv.FormatUint(uint64(planRoute.UpstreamSKUID), 10)
		skuSnapshot["plan_checkout_entitlement_raw"] = string(planRawContract)
	}
	return orderdomain.OrderItem{
		ProductID:                    item.ProductID,
		SKUID:                        item.SKUID,
		TitleJSON:                    cloneJSONMap(item.ProductTitle),
		SKUSnapshotJSON:              skuSnapshot,
		Tags:                         append(item.ProductTags[:0:0], item.ProductTags...),
		OriginalUnitPrice:            money.FromDecimal(skuPrice),
		UnitPrice:                    money.FromDecimal(skuPrice),
		CostPrice:                    item.SKUCostPriceAmount,
		Quantity:                     1,
		OriginalTotalPrice:           money.FromDecimal(skuPrice),
		TotalPrice:                   money.FromDecimal(skuPrice),
		CouponDiscount:               money.FromDecimal(skuPrice),
		MemberDiscount:               money.FromDecimal(decimal.Zero),
		PromotionDiscount:            money.FromDecimal(decimal.Zero),
		WholesaleDiscount:            money.FromDecimal(decimal.Zero),
		FulfillmentType:              fulfillmentType,
		ManualFormSchemaSnapshotJSON: jsonmap.JSON{},
		ManualFormSubmissionJSON:     jsonmap.JSON{},
		InstructionsJSON:             cloneJSONMap(item.ProductInstructions),
		CreatedAt:                    now,
		UpdatedAt:                    now,
	}
}

func buildRedemptionPayment(voucher *redemptiondomain.RedemptionVoucher, orderNo, currency string, now time.Time) *paymentdomain.Payment {
	paidAt := now
	callbackAt := now
	return &paymentdomain.Payment{
		ChannelID:       0,
		ProviderType:    constants.PaymentProviderRedemptionVoucher,
		ChannelType:     constants.PaymentChannelTypeCDK,
		InteractionMode: constants.PaymentInteractionCDK,
		Amount:          money.FromDecimal(decimal.Zero),
		FeeRate:         money.FromDecimal(decimal.Zero),
		FixedFee:        money.FromDecimal(decimal.Zero),
		FeeAmount:       money.FromDecimal(decimal.Zero),
		FeePolicy:       constants.PaymentFeePolicyNone,
		Currency:        currency,
		Status:          constants.PaymentStatusSuccess,
		ProviderRef:     fmt.Sprintf("cdk:%s:%d", voucher.BatchNo, voucher.ID),
		GatewayOrderNo:  orderNo,
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: voucher.PaymentEnvironment,
			"voucher_id": voucher.ID,
			"batch_no":   voucher.BatchNo,
		},
		CreatedAt:  now,
		UpdatedAt:  now,
		PaidAt:     &paidAt,
		CallbackAt: &callbackAt,
	}
}

func normalizeGuestEmail(raw string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(raw))
	if normalized == "" {
		return "", redemptioncontract.ErrGuestEmailRequired
	}
	parsed, err := mail.ParseAddress(normalized)
	if err != nil || !strings.EqualFold(strings.TrimSpace(parsed.Address), normalized) || !strings.Contains(normalized, "@") {
		return "", redemptioncontract.ErrGuestEmailInvalid
	}
	return normalized, nil
}

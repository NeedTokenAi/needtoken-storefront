package redemption

import (
	"errors"
	"strconv"
	"strings"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	cardsecretcontract "github.com/dujiao-next/internal/modules/cardsecret/contract"
	mappingapp "github.com/dujiao-next/internal/modules/catalog/mapping/application"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	fulfillmentapp "github.com/dujiao-next/internal/modules/fulfillment/application"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderqueue "github.com/dujiao-next/internal/modules/order/infrastructure/queueadapter"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	procurementapp "github.com/dujiao-next/internal/modules/procurement/application"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	redemptionapp "github.com/dujiao-next/internal/modules/redemption/application"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptiongormstore "github.com/dujiao-next/internal/modules/redemption/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/workflows/paidfulfillment"
	redemptionuow "github.com/dujiao-next/internal/workflows/redemptionredeem/infrastructure/gormuow"
)

// Dependencies 汇总装配核销卡密服务所需的全部跨模块依赖。
type Dependencies struct {
	RedemptionRepo        *redemptiongormstore.Store
	GuestCredentialSecret string
	Products              productcontract.Repository
	ProductSKUs           productcontract.SKURepository
	CardSecrets           cardsecretcontract.Repository
	Settings              *settingsapp.Service
	DefaultEmailConfig    config.EmailConfig
	ProductMappings       *mappingapp.Service
	OrderStore            ordercontract.Store
	PaymentStore          paymentcontract.Store
	PaymentService        *paymentapp.PaymentService
	ProcurementService    *procurementapp.Service
	FulfillmentService    *fulfillmentapp.Service
	QueueClient           *queue.Client
	OrderQueue            ordercontract.Queue
	Reservations          paymentcontract.CheckoutReservationGate
}

// NewService 构造完整装配后的核销卡密应用服务。
func NewService(deps Dependencies) *redemptionapp.Service {
	var uow redemptioncontract.RedeemTransactionRunner
	if deps.RedemptionRepo != nil && strings.TrimSpace(deps.GuestCredentialSecret) != "" {
		uow = redemptionuow.New(deps.RedemptionRepo, deps.GuestCredentialSecret)
	}
	var prechecker redemptioncontract.CheckoutPrechecker
	if deps.ProductMappings != nil {
		prechecker = &precheckerAdapter{mappings: deps.ProductMappings}
	}
	var reservations redemptioncontract.ReservationEnsurer
	if deps.Reservations != nil {
		reservations = deps.Reservations
	}
	return redemptionapp.NewService(redemptionapp.Options{
		Repo: deps.RedemptionRepo,
		UoW:  uow,
		Catalog: &catalogReaderAdapter{
			products:    deps.Products,
			skus:        deps.ProductSKUs,
			cardSecrets: deps.CardSecrets,
			settings:    deps.Settings,
		},
		Prechecker:   prechecker,
		Reservations: reservations,
		Dispatcher: &postRedeemDispatcherAdapter{
			orders:             deps.OrderStore,
			payments:           deps.PaymentStore,
			paymentService:     deps.PaymentService,
			procurements:       deps.ProcurementService,
			fulfillments:       deps.FulfillmentService,
			queueClient:        deps.QueueClient,
			orderQueue:         resolveOrderQueue(deps.OrderQueue, deps.QueueClient),
			settings:           deps.Settings,
			defaultEmailConfig: deps.DefaultEmailConfig,
		},
	})
}

type catalogReaderAdapter struct {
	products    productcontract.Repository
	skus        productcontract.SKURepository
	cardSecrets cardsecretcontract.Repository
	settings    *settingsapp.Service
}

func (a *catalogReaderAdapter) GetProductAndSKU(productID, skuID uint) (*redemptioncontract.CatalogItem, error) {
	if a.products == nil || a.skus == nil || productID == 0 || skuID == 0 {
		return nil, nil
	}
	product, err := a.products.GetByID(strconv.FormatUint(uint64(productID), 10))
	if err != nil {
		return nil, err
	}
	if product == nil {
		return nil, nil
	}
	sku, err := a.skus.GetByID(skuID)
	if err != nil {
		return nil, err
	}
	if sku == nil || sku.ProductID != product.ID {
		return nil, nil
	}
	return mapCatalogItem(product, sku), nil
}

func (a *catalogReaderAdapter) ListCatalogItems(pairs []redemptioncontract.ProductSKUPair) (map[redemptioncontract.ProductSKUPair]redemptioncontract.CatalogItem, error) {
	result := make(map[redemptioncontract.ProductSKUPair]redemptioncontract.CatalogItem, len(pairs))
	if a.products == nil || a.skus == nil || len(pairs) == 0 {
		return result, nil
	}
	productIDSet := make(map[uint]struct{}, len(pairs))
	skuIDSet := make(map[uint]struct{}, len(pairs))
	productIDs := make([]uint, 0, len(pairs))
	skuIDs := make([]uint, 0, len(pairs))
	for _, pair := range pairs {
		if pair.ProductID > 0 {
			if _, ok := productIDSet[pair.ProductID]; !ok {
				productIDSet[pair.ProductID] = struct{}{}
				productIDs = append(productIDs, pair.ProductID)
			}
		}
		if pair.SKUID > 0 {
			if _, ok := skuIDSet[pair.SKUID]; !ok {
				skuIDSet[pair.SKUID] = struct{}{}
				skuIDs = append(skuIDs, pair.SKUID)
			}
		}
	}
	products, err := a.products.ListByIDs(productIDs)
	if err != nil {
		return nil, err
	}
	skus, err := a.skus.ListByIDs(skuIDs)
	if err != nil {
		return nil, err
	}
	productByID := make(map[uint]productdomain.Product, len(products))
	for _, p := range products {
		productByID[p.ID] = p
	}
	skuByID := make(map[uint]productdomain.ProductSKU, len(skus))
	for _, s := range skus {
		skuByID[s.ID] = s
	}
	for _, pair := range pairs {
		p, okP := productByID[pair.ProductID]
		s, okS := skuByID[pair.SKUID]
		if !okP || !okS || s.ProductID != p.ID {
			continue
		}
		pCopy := p
		sCopy := s
		result[pair] = *mapCatalogItem(&pCopy, &sCopy)
	}
	return result, nil
}

func (a *catalogReaderAdapter) CountAvailableCardSecrets(productID, skuID uint) (int64, error) {
	if a.cardSecrets == nil {
		return 0, nil
	}
	_, available, _, err := a.cardSecrets.CountByProduct(productID, skuID)
	return available, err
}

func (a *catalogReaderAdapter) GetSiteCurrency() string {
	if a.settings == nil {
		return constants.SiteCurrencyDefault
	}
	cur, err := a.settings.GetSiteCurrency(constants.SiteCurrencyDefault)
	if err != nil || strings.TrimSpace(cur) == "" {
		return constants.SiteCurrencyDefault
	}
	return strings.ToUpper(strings.TrimSpace(cur))
}

func mapCatalogItem(product *productdomain.Product, sku *productdomain.ProductSKU) *redemptioncontract.CatalogItem {
	return &redemptioncontract.CatalogItem{
		ProductID:                product.ID,
		ProductSlug:              product.Slug,
		ProductTitle:             product.TitleJSON,
		CategorySlug:             strings.TrimSpace(product.Category.Slug),
		ProductImages:            product.Images,
		ProductTags:              product.Tags,
		ProductInstructions:      product.InstructionsJSON,
		ProductPurchaseType:      productdomain.EffectivePurchaseType(product),
		MemberOnlyByCategory:     product.MemberOnlyByCategory,
		ProductFulfillmentType:   product.FulfillmentType,
		ProductIsActive:          product.IsActive,
		ProductManualStockTotal:  product.ManualStockTotal,
		SKUID:                    sku.ID,
		SKUCode:                  sku.SKUCode,
		SKUSpecValues:            sku.SpecValuesJSON,
		SKUDisplayMeta:           productdomain.PublicSKUDisplayMeta(sku.DisplayMetaJSON),
		SKUPriceAmount:           sku.PriceAmount,
		SKUCostPriceAmount:       sku.CostPriceAmount,
		SKUManualStockTotal:      sku.ManualStockTotal,
		SKUManualStockLocked:     sku.ManualStockLocked,
		SKUIsActive:              sku.IsActive,
		EnforceManualSKUStock:    productdomain.ShouldEnforceManualSKUStock(product, sku),
		ManualSKUAvailable:       productdomain.ManualSKUAvailable(sku),
		EntitlementContractJSON:  sku.EntitlementContractJSON,
		EntitlementContractHash:  sku.EntitlementContractHash,
		RequiresReservation:      sku.RequiresReservation,
		ReservationPolicyKnown:   sku.ReservationPolicyKnown,
		ReservationContractJSON:  sku.ReservationContractJSON,
		ReservationConnectionID:  sku.ReservationConnectionID,
		ReservationUpstreamSKUID: sku.ReservationUpstreamSKUID,
	}
}

type precheckerAdapter struct {
	mappings *mappingapp.Service
}

func (p *precheckerAdapter) CheckFulfillmentCheckout(localSKUID uint, kind, hash string) (bool, error) {
	return p.mappings.CheckFulfillmentCheckout(localSKUID, kind, hash)
}

func (p *precheckerAdapter) PreparePlanCheckout(localSKUID, userID uint, quantity int, rawContract []byte, hash string) (redemptioncontract.PlanRoute, error) {
	route, err := p.mappings.PreparePlanCheckout(localSKUID, userID, quantity, rawContract, hash)
	if err != nil {
		return redemptioncontract.PlanRoute{}, err
	}
	return redemptioncontract.PlanRoute{
		ConnectionID:  route.ConnectionID,
		UpstreamSKUID: route.UpstreamSKUID,
	}, nil
}

func (p *precheckerAdapter) EnsureUpstreamStock(localSKUID uint, quantity int) error {
	return p.mappings.EnsureUpstreamStockForOrder(localSKUID, quantity)
}

type postRedeemDispatcherAdapter struct {
	orders             ordercontract.Store
	payments           paymentcontract.Store
	paymentService     *paymentapp.PaymentService
	procurements       *procurementapp.Service
	fulfillments       *fulfillmentapp.Service
	queueClient        *queue.Client
	orderQueue         ordercontract.Queue
	settings           *settingsapp.Service
	defaultEmailConfig config.EmailConfig
}

func (d *postRedeemDispatcherAdapter) DispatchUpstreamProcurement(orderID uint, hasReservation bool) {
	if orderID == 0 {
		return
	}
	if !hasReservation && d.procurements != nil {
		// 非稀缺上游单直接就地创建本地采购单并入队提交，使前端跳转订单页瞬间即可拉取授权上下文；
		// 若此处瞬态失败，已落盘的 paid_fulfillment_events Outbox 会自动兜底重试。
		if err := d.procurements.CreateForOrder(orderID); err != nil && !errors.Is(err, procurementcontract.ErrExists) {
			logger.Warnw("redemption_dispatch_procurement_failed", "order_id", orderID, "error", err)
		}
	}
	if d.payments != nil && d.procurements != nil {
		var confirmer paidfulfillment.ReservationConfirmer
		if d.paymentService != nil {
			confirmer = d.paymentService
		}
		recoverer := paidfulfillment.New(d.payments, d.procurements, confirmer)
		go func() {
			if err := recoverer.RecoverPaidFulfillment(); err != nil {
				logger.Warnw("redemption_recover_paid_fulfillment_failed", "order_id", orderID, "error", err)
			}
		}()
	}
}

func (d *postRedeemDispatcherAdapter) DispatchAutoFulfillment(orderID uint) {
	if orderID == 0 {
		return
	}
	if d.queueClient != nil && d.queueClient.Enabled() {
		if err := d.queueClient.EnqueueOrderAutoFulfill(queue.OrderAutoFulfillPayload{OrderID: orderID}); err == nil {
			return
		} else {
			logger.Warnw("redemption_enqueue_auto_fulfill_failed", "order_id", orderID, "error", err)
		}
	}
	if d.fulfillments != nil {
		if _, err := d.fulfillments.CreateAuto(orderID); err != nil {
			logger.Warnw("redemption_direct_auto_fulfill_failed", "order_id", orderID, "error", err)
		}
	}
}

func resolveOrderQueue(explicit ordercontract.Queue, client *queue.Client) ordercontract.Queue {
	if explicit != nil {
		return explicit
	}
	return orderqueue.New(client)
}

func (d *postRedeemDispatcherAdapter) DispatchOrderPaidEmail(orderID uint) {
	if orderID == 0 || d.orders == nil || d.orderQueue == nil {
		return
	}
	if _, err := orderapp.EnqueueStatusEmailTaskIfEligible(d.orders, d.orderQueue, d.settings, d.defaultEmailConfig, orderID, constants.OrderStatusPaid); err != nil {
		logger.Warnw("redemption_enqueue_paid_email_failed", "order_id", orderID, "error", err)
	}
}

var (
	_ redemptioncontract.CatalogReader        = (*catalogReaderAdapter)(nil)
	_ redemptioncontract.CheckoutPrechecker   = (*precheckerAdapter)(nil)
	_ redemptioncontract.PostRedeemDispatcher = (*postRedeemDispatcherAdapter)(nil)
)

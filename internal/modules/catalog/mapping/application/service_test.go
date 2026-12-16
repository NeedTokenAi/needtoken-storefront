package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	mappingcontract "github.com/dujiao-next/internal/modules/catalog/mapping/contract"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/upstream"
	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

type recordingMediaRecorder struct {
	ctx       context.Context
	localPath string
	scene     string
}

type planCheckoutAdapter struct {
	upstream.Adapter
	request upstream.PlanCheckoutEligibilityRequest
	reason  string
	calls   int
}

func (a *planCheckoutAdapter) CheckPlanCheckoutEligibility(_ context.Context, request upstream.PlanCheckoutEligibilityRequest) (*upstream.PlanCheckoutEligibilityResult, error) {
	a.calls++
	a.request = request
	return &upstream.PlanCheckoutEligibilityResult{OK: true, Ready: a.reason == "ready", ReasonCode: a.reason, SKUID: request.SKUID, EntitlementContractHash: request.EntitlementContractHash, CollectedAt: time.Now().UTC()}, nil
}

type planCheckoutConnections struct{ adapter upstream.Adapter }

func (c planCheckoutConnections) GetByID(id uint) (*siteconnectiondomain.Connection, error) {
	return &siteconnectiondomain.Connection{ID: id, Status: constants.ConnectionStatusActive}, nil
}
func (c planCheckoutConnections) GetAdapter(*siteconnectiondomain.Connection) (upstream.Adapter, error) {
	return c.adapter, nil
}

type planCheckoutSKUMappings struct {
	mappingcontract.SKUMappingRepository
	row *mappingdomain.SKUMapping
}

func (r planCheckoutSKUMappings) GetByLocalSKUID(uint) (*mappingdomain.SKUMapping, error) {
	return r.row, nil
}

func TestPlanCheckoutUsesActualMappingAndAuthenticatedMemberReference(t *testing.T) {
	adapter := &planCheckoutAdapter{reason: "ready"}
	mapping := &mappingdomain.Mapping{ID: 7, ConnectionID: 77, LocalProductID: 11, UpstreamProductID: 22, IsActive: true, UpstreamStatus: mappingdomain.UpstreamStatusActive}
	skuMap := &mappingdomain.SKUMapping{ProductMappingID: 7, LocalSKUID: 111, UpstreamSKUID: 901, UpstreamIsActive: true}
	svc := &Service{connections: planCheckoutConnections{adapter}, mappings: &reservationMappingRepo{row: mapping}, skuMappings: planCheckoutSKUMappings{row: skuMap}, skus: &reservationSKURepo{rows: map[uint]*productdomain.ProductSKU{111: {ID: 111, ProductID: 11, IsActive: true}}}}
	raw := json.RawMessage(`{"kind":"plan","issue_api_key":true,"plan":{"quota":9007199254740993},"future_field":{"preserve":true}}`)
	hash := strings.Repeat("a", 64)
	route, err := svc.PreparePlanCheckout(111, 19, 1, raw, hash)
	if err != nil || route.ConnectionID != 77 || route.UpstreamSKUID != 901 {
		t.Fatalf("actual route not frozen: %#v %v", route, err)
	}
	got := adapter.request
	if got.SKUID != 901 || string(got.EntitlementContract) != string(raw) || got.CustomerReference.MerchantCustomerID != "needtoken-storefront:user:19" || got.CustomerReference.Source != "needtoken-storefront" || got.CustomerReference.Verification != "merchant_session" {
		t.Fatalf("preflight changed immutable terms or identity: %#v", got)
	}
	for reason, want := range map[string]error{"account_link_required": mappingcontract.ErrPlanAccountLinkRequired, "account_unavailable": mappingcontract.ErrPlanAccountUnavailable, "plan_unavailable": mappingcontract.ErrPlanUnavailable, "plan_changed": mappingcontract.ErrPlanChanged, "purchase_limit_reached": mappingcontract.ErrPlanPurchaseLimitReached, "token_limit_reached": mappingcontract.ErrPlanTokenLimitReached, "unknown": mappingcontract.ErrPlanEligibilityUnavailable} {
		adapter.reason = reason
		if _, err := svc.PreparePlanCheckout(111, 19, 1, raw, hash); !errors.Is(err, want) {
			t.Fatalf("%s mapped to %v", reason, err)
		}
	}
	before := adapter.calls
	for _, request := range []mappingcontract.PlanCheckoutRequest{
		{Route: route, UserID: 0, Quantity: 1, EntitlementContract: raw, EntitlementContractHash: hash},
		{Route: route, UserID: 19, Quantity: 2, EntitlementContract: raw, EntitlementContractHash: hash},
		{Route: route, UserID: 19, Quantity: 1, EntitlementContract: json.RawMessage(`{"kind":"plan"}`), EntitlementContractHash: hash},
	} {
		if err := svc.CheckPlanCheckout(request); err == nil {
			t.Fatal("invalid plan checkout accepted")
		}
	}
	if adapter.calls != before {
		t.Fatal("invalid member/quantity/legacy terms reached upstream")
	}
	mapping.IsActive = false
	if _, err := svc.PreparePlanCheckout(111, 19, 1, raw, hash); !errors.Is(err, mappingcontract.ErrPlanUnavailable) {
		t.Fatal(err)
	}
	if adapter.calls != before {
		t.Fatal("inactive mapping reached upstream")
	}
}

func (r *recordingMediaRecorder) RecordLocalFile(ctx context.Context, localPath, scene string) {
	r.ctx = ctx
	r.localPath = localPath
	r.scene = scene
}

func TestNewServiceRejectsNilMediaRecorder(t *testing.T) {
	if _, err := NewService(Options{}); !errors.Is(err, mappingcontract.ErrMediaRecorderRequired) {
		t.Fatalf("error = %v, want mappingcontract.ErrMediaRecorderRequired", err)
	}
}

func TestRecordUpstreamMediaPropagatesCallerContext(t *testing.T) {
	type contextKey struct{}
	ctx := context.WithValue(context.Background(), contextKey{}, "mapping-request")
	recorder := &recordingMediaRecorder{}
	service := &Service{media: recorder}

	service.recordUpstreamMedia(ctx, "/uploads/upstream/image.png")

	if recorder.ctx.Value(contextKey{}) != "mapping-request" {
		t.Fatal("caller context was not propagated")
	}
	if recorder.localPath != "/uploads/upstream/image.png" || recorder.scene != "upstream" {
		t.Fatalf("recorded media = (%q, %q)", recorder.localPath, recorder.scene)
	}
}

type fulfillmentAdapter struct {
	upstream.Adapter
	product *upstream.UpstreamProduct
}

func (a fulfillmentAdapter) GetProduct(context.Context, uint) (*upstream.UpstreamProduct, error) {
	return a.product, nil
}
func (a fulfillmentAdapter) SubscriptionCredentialURL() (string, error) {
	return "https://glue.example.test/api/authorization/v1/credential", nil
}

func TestFulfillmentCheckoutRequiresAvailableSKUAndExecutableRoute(t *testing.T) {
	hash := strings.Repeat("b", 64)
	terms := map[string]any{"version": 1, "platform": "openai", "route": "web_card", "route_version": 1, "plan": "plus-monthly", "period": "month", "renewal_policy": "single_cycle", "budget_minor": "2500", "currency": "USD"}
	product := &upstream.UpstreamProduct{ID: 22, IsActive: true, EntitlementContractHash: hash, EntitlementContract: map[string]any{"kind": "recharge", "subscription_contract": terms}, SKUs: []upstream.UpstreamSKU{{ID: 901, IsActive: true, StockQuantity: -1}}}
	svc := &Service{connections: planCheckoutConnections{fulfillmentAdapter{product: product}}, mappings: &reservationMappingRepo{row: &mappingdomain.Mapping{ID: 7, ConnectionID: 77, LocalProductID: 11, UpstreamProductID: 22, IsActive: true, UpstreamStatus: mappingdomain.UpstreamStatusActive}}, skuMappings: planCheckoutSKUMappings{row: &mappingdomain.SKUMapping{ProductMappingID: 7, LocalSKUID: 111, UpstreamSKUID: 901, UpstreamIsActive: true}}}
	check := func(allowed, online bool) {
		t.Helper()
		got, err := svc.CheckFulfillmentCheckout(111, product.EntitlementContract["kind"].(string), hash)
		if (err == nil) != allowed || got != online {
			t.Fatalf("got online=%v err=%v, want allowed=%v online=%v", got, err, allowed, online)
		}
	}
	check(false, false)
	svc.SetOrderAuthorizationEnabled(true)
	check(true, true)
	terms["route"] = "policy_routed"
	check(false, false)
	requireAuth := true
	product.OrderAuthorizationRequired = &requireAuth
	check(true, true)
	terms["platform"] = "claude"
	check(false, false)
	requireAuth = false
	svc.SetOrderAuthorizationEnabled(false)
	check(true, false)
	terms["route"] = "third_party_topup"
	check(true, false)
	terms["route"] = "web_card"
	check(false, false)
	product.EntitlementContract = map[string]any{"kind": "asset"}
	product.SKUs[0].StockQuantity = 1
	check(true, false)
	product.SKUs[0].StockQuantity = 0
	check(false, false)
	product.SKUs[0].StockQuantity = 1
	product.SKUs[0].IsActive = false
	check(false, false)
	product.SKUs[0].IsActive = true
	product.EntitlementContractHash = strings.Repeat("c", 64)
	check(false, false)
}

func TestFulfillmentCheckoutAllowsNonOpenAIPlatformsAndPolicyRouted(t *testing.T) {
	hash := strings.Repeat("d", 64)
	requireFalse := false

	cases := []struct {
		name       string
		platform   string
		route      string
		plan       string
		authReq    *bool
		wantAllow  bool
		wantOnline bool
	}{
		{name: "gemini policy_routed no auth", platform: "gemini", route: "policy_routed", plan: "plus-monthly", authReq: &requireFalse, wantAllow: true, wantOnline: false},
		{name: "claude policy_routed no auth", platform: "claude", route: "policy_routed", plan: "pro-monthly", authReq: &requireFalse, wantAllow: true, wantOnline: false},
		{name: "xai policy_routed no auth", platform: "xai", route: "policy_routed", plan: "supergrok-monthly", authReq: &requireFalse, wantAllow: true, wantOnline: false},
		{name: "cursor policy_routed no auth", platform: "cursor", route: "policy_routed", plan: "pro-monthly", authReq: &requireFalse, wantAllow: true, wantOnline: false},
		{name: "gemini_web self-hosted route", platform: "gemini", route: "gemini_web", plan: "plus-monthly", authReq: nil, wantAllow: true, wantOnline: false},
		{name: "xai_web self-hosted route", platform: "xai", route: "xai_web", plan: "supergrok-monthly", authReq: nil, wantAllow: true, wantOnline: false},
		{name: "claude_web self-hosted route", platform: "claude", route: "claude_web", plan: "pro-monthly", authReq: nil, wantAllow: true, wantOnline: false},
		{name: "cursor_web self-hosted route", platform: "cursor", route: "cursor_web", plan: "pro-monthly", authReq: nil, wantAllow: true, wantOnline: false},
		{name: "third_party_topup external channel", platform: "gemini", route: "third_party_topup", plan: "plus-monthly", authReq: nil, wantAllow: true, wantOnline: false},
		{name: "unknown route still blocked", platform: "gemini", route: "apple_iap", plan: "plus-monthly", authReq: nil, wantAllow: false, wantOnline: false},
		{name: "policy_routed missing auth flag blocked", platform: "gemini", route: "policy_routed", plan: "plus-monthly", authReq: nil, wantAllow: false, wantOnline: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			terms := map[string]any{
				"version": 1, "platform": tc.platform, "route": tc.route, "route_version": 1,
				"plan": tc.plan, "period": "month", "renewal_policy": "single_cycle", "budget_minor": "2000", "currency": "USD",
			}
			product := &upstream.UpstreamProduct{
				ID:                         22,
				IsActive:                   true,
				OrderAuthorizationRequired: tc.authReq,
				EntitlementContractHash:    hash,
				EntitlementContract:        map[string]any{"kind": "recharge", "subscription_contract": terms},
				SKUs:                       []upstream.UpstreamSKU{{ID: 901, IsActive: true, StockQuantity: -1}},
			}
			svc := &Service{
				connections: planCheckoutConnections{fulfillmentAdapter{product: product}},
				mappings:    &reservationMappingRepo{row: &mappingdomain.Mapping{ID: 7, ConnectionID: 77, LocalProductID: 11, UpstreamProductID: 22, IsActive: true, UpstreamStatus: mappingdomain.UpstreamStatusActive}},
				skuMappings: planCheckoutSKUMappings{row: &mappingdomain.SKUMapping{ProductMappingID: 7, LocalSKUID: 111, UpstreamSKUID: 901, UpstreamIsActive: true}},
			}
			gotOnline, err := svc.CheckFulfillmentCheckout(111, "recharge", hash)
			if (err == nil) != tc.wantAllow || gotOnline != tc.wantOnline {
				t.Fatalf("got online=%v err=%v, want allow=%v online=%v", gotOnline, err, tc.wantAllow, tc.wantOnline)
			}
		})
	}
}

func TestFulfillmentCheckoutAllowsOpenAIExtendedAndGrokPlansWithOnlinePaymentProtection(t *testing.T) {
	hash := strings.Repeat("e", 64)
	requireTrue := true
	requireFalse := false

	cases := []struct {
		name        string
		platform    string
		route       string
		plan        string
		period      string
		authReq     *bool
		authEnabled bool
		wantAllow   bool
		wantOnline  bool
	}{
		{name: "openai go-monthly policy_routed auth required", platform: "openai", route: "policy_routed", plan: "go-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "openai pro-25x-monthly policy_routed auth required", platform: "openai", route: "policy_routed", plan: "pro-25x-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "openai team-monthly third_party_topup auth required", platform: "openai", route: "third_party_topup", plan: "team-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "openai go-monthly web_card", platform: "openai", route: "web_card", plan: "go-monthly", period: "month", authReq: nil, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "xai plus-monthly policy_routed auth required", platform: "xai", route: "policy_routed", plan: "plus-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "xai premium-monthly policy_routed auth required", platform: "xai", route: "policy_routed", plan: "premium-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "xai supergrok-monthly policy_routed auth required", platform: "xai", route: "policy_routed", plan: "supergrok-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "xai supergrok-heavy-monthly policy_routed auth required", platform: "xai", route: "policy_routed", plan: "supergrok-heavy-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "xai ultra-monthly third_party_topup auth required", platform: "xai", route: "third_party_topup", plan: "ultra-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "xai supergrok-yearly annual period", platform: "xai", route: "policy_routed", plan: "supergrok-yearly", period: "year", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "xai ultra-annual month period compat", platform: "xai", route: "policy_routed", plan: "ultra-annual", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "xai xai_web auth required", platform: "xai", route: "xai_web", plan: "supergrok-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "third_party_topup auth required blocked when service disabled", platform: "xai", route: "third_party_topup", plan: "supergrok-monthly", period: "month", authReq: &requireTrue, authEnabled: false, wantAllow: false, wantOnline: false},
		{name: "third_party_topup auth not required stays compatible", platform: "xai", route: "third_party_topup", plan: "supergrok-monthly", period: "month", authReq: &requireFalse, authEnabled: false, wantAllow: true, wantOnline: false},
		{name: "gemini plus-monthly policy_routed auth required", platform: "gemini", route: "policy_routed", plan: "plus-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "gemini pro-monthly policy_routed auth required", platform: "gemini", route: "policy_routed", plan: "pro-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "gemini ultra-monthly third_party_topup auth required", platform: "gemini", route: "third_party_topup", plan: "ultra-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "gemini ultra-5x-yearly policy_routed auth required", platform: "gemini", route: "policy_routed", plan: "ultra-5x-yearly", period: "year", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "gemini ultra-20x-annual gemini_web auth required", platform: "gemini", route: "gemini_web", plan: "ultra-20x-annual", period: "year", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "gemini upgrade-annual policy_routed auth required", platform: "gemini", route: "policy_routed", plan: "upgrade-annual", period: "year", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "gemini upgrade-ultra third_party_topup auth required", platform: "gemini", route: "third_party_topup", plan: "upgrade-ultra", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: true, wantOnline: true},
		{name: "gemini auth required blocked when service disabled", platform: "gemini", route: "policy_routed", plan: "pro-monthly", period: "month", authReq: &requireTrue, authEnabled: false, wantAllow: false, wantOnline: false},
		{name: "gemini auth not required stays compatible", platform: "gemini", route: "third_party_topup", plan: "pro-monthly", period: "month", authReq: &requireFalse, authEnabled: false, wantAllow: true, wantOnline: false},
		{name: "unsupported claude auth required remains blocked", platform: "claude", route: "policy_routed", plan: "pro-monthly", period: "month", authReq: &requireTrue, authEnabled: true, wantAllow: false, wantOnline: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			terms := map[string]any{
				"version": 1, "platform": tc.platform, "route": tc.route, "route_version": 1,
				"plan": tc.plan, "period": tc.period, "renewal_policy": "single_cycle", "budget_minor": "2000", "currency": "USD",
			}
			product := &upstream.UpstreamProduct{
				ID:                         22,
				IsActive:                   true,
				OrderAuthorizationRequired: tc.authReq,
				EntitlementContractHash:    hash,
				EntitlementContract:        map[string]any{"kind": "recharge", "subscription_contract": terms},
				SKUs:                       []upstream.UpstreamSKU{{ID: 901, IsActive: true, StockQuantity: -1}},
			}
			svc := &Service{
				connections: planCheckoutConnections{fulfillmentAdapter{product: product}},
				mappings:    &reservationMappingRepo{row: &mappingdomain.Mapping{ID: 7, ConnectionID: 77, LocalProductID: 11, UpstreamProductID: 22, IsActive: true, UpstreamStatus: mappingdomain.UpstreamStatusActive}},
				skuMappings: planCheckoutSKUMappings{row: &mappingdomain.SKUMapping{ProductMappingID: 7, LocalSKUID: 111, UpstreamSKUID: 901, UpstreamIsActive: true}},
			}
			svc.SetOrderAuthorizationEnabled(tc.authEnabled)
			gotOnline, err := svc.CheckFulfillmentCheckout(111, "recharge", hash)
			if (err == nil) != tc.wantAllow || gotOnline != tc.wantOnline {
				t.Fatalf("got online=%v err=%v, want allow=%v online=%v", gotOnline, err, tc.wantAllow, tc.wantOnline)
			}
		})
	}
}

type deleteTestMappingRepo struct {
	mappingcontract.MappingRepository
	row     *mappingdomain.Mapping
	deleted bool
}

func (r *deleteTestMappingRepo) GetByID(uint) (*mappingdomain.Mapping, error) { return r.row, nil }
func (r *deleteTestMappingRepo) Delete(uint) error                            { r.deleted = true; return nil }

type deleteTestSKUMappingRepo struct {
	mappingcontract.SKUMappingRepository
	deleted bool
}

func (r *deleteTestSKUMappingRepo) DeleteByProductMapping(uint) error { r.deleted = true; return nil }

func TestDeleteMappingClearsSKUEntitlementAndReservationTerms(t *testing.T) {
	sku := &productdomain.ProductSKU{
		ID:                       111,
		ProductID:                11,
		IsActive:                 true,
		EntitlementContractJSON:  map[string]any{"kind": "plan"},
		EntitlementContractHash:  strings.Repeat("f", 64),
		RequiresReservation:      true,
		ReservationPolicyKnown:   true,
		ReservationContractJSON:  reservationContract(),
		ReservationConnectionID:  77,
		ReservationUpstreamSKUID: 901,
	}
	prodRepo := &reservationProductRepo{row: &productdomain.Product{
		ID:              11,
		FulfillmentType: constants.FulfillmentTypeUpstream,
		IsMapped:        true,
		IsActive:        true,
	}}
	skuRepo := &reservationSKURepo{rows: map[uint]*productdomain.ProductSKU{111: sku}}
	mapRepo := &deleteTestMappingRepo{row: &mappingdomain.Mapping{ID: 7, LocalProductID: 11}}
	skuMapRepo := &deleteTestSKUMappingRepo{}
	svc := &Service{mappings: mapRepo, skuMappings: skuMapRepo, products: prodRepo, skus: skuRepo}

	if err := svc.Delete(7); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if !mapRepo.deleted || !skuMapRepo.deleted || prodRepo.row.IsMapped || prodRepo.row.FulfillmentType != constants.FulfillmentTypeManual || prodRepo.row.IsActive {
		t.Fatalf("unexpected post-delete mapping/product state: %+v", prodRepo.row)
	}
	got := skuRepo.rows[111]
	if got.EntitlementContractJSON != nil || got.EntitlementContractHash != "" ||
		got.RequiresReservation || got.ReservationPolicyKnown || got.ReservationContractJSON != nil ||
		got.ReservationConnectionID != 0 || got.ReservationUpstreamSKUID != 0 {
		t.Fatalf("Delete must clear all SKU entitlement and reservation fields, got %+v", got)
	}
}

type badCredentialURLFulfillmentAdapter struct {
	upstream.Adapter
	product *upstream.UpstreamProduct
}

func (a badCredentialURLFulfillmentAdapter) GetProduct(context.Context, uint) (*upstream.UpstreamProduct, error) {
	return a.product, nil
}
func (a badCredentialURLFulfillmentAdapter) SubscriptionCredentialURL() (string, error) {
	return "", errors.New("upstream base_url must not contain path prefix")
}

func TestCheckFulfillmentCheckoutEmitsStructuredRejectionLogs(t *testing.T) {
	hash := strings.Repeat("a", 64)
	requireTrue := true

	cases := []struct {
		name        string
		authEnabled bool
		adapter     func(p *upstream.UpstreamProduct) upstream.Adapter
		mutate      func(p *upstream.UpstreamProduct)
		wantReason  string
	}{
		{
			name:        "order auth disabled",
			authEnabled: false,
			adapter:     func(p *upstream.UpstreamProduct) upstream.Adapter { return fulfillmentAdapter{product: p} },
			wantReason:  "order_auth_disabled",
		},
		{
			name:        "contract hash mismatch",
			authEnabled: true,
			adapter:     func(p *upstream.UpstreamProduct) upstream.Adapter { return fulfillmentAdapter{product: p} },
			mutate:      func(p *upstream.UpstreamProduct) { p.EntitlementContractHash = strings.Repeat("z", 64) },
			wantReason:  "contract_hash_mismatch",
		},
		{
			name:        "upstream inactive",
			authEnabled: true,
			adapter:     func(p *upstream.UpstreamProduct) upstream.Adapter { return fulfillmentAdapter{product: p} },
			mutate:      func(p *upstream.UpstreamProduct) { p.IsActive = false },
			wantReason:  "upstream_inactive",
		},
		{
			name:        "subscription credential url invalid",
			authEnabled: true,
			adapter: func(p *upstream.UpstreamProduct) upstream.Adapter {
				return badCredentialURLFulfillmentAdapter{product: p}
			},
			wantReason: "subscription_credential_url_invalid",
		},
		{
			name:        "terms unsupported",
			authEnabled: true,
			adapter:     func(p *upstream.UpstreamProduct) upstream.Adapter { return fulfillmentAdapter{product: p} },
			mutate: func(p *upstream.UpstreamProduct) {
				sub := p.EntitlementContract["subscription_contract"].(map[string]any)
				sub["platform"] = "claude"
			},
			wantReason: "terms_unsupported",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			core, recorded := observer.New(zap.WarnLevel)
			prev := logger.L
			logger.L = zap.New(core)
			t.Cleanup(func() { logger.L = prev })

			terms := map[string]any{
				"version": 1, "platform": "openai", "route": "policy_routed", "route_version": 1,
				"plan": "go-monthly", "period": "month", "renewal_policy": "single_cycle", "budget_minor": "2000", "currency": "USD",
			}
			product := &upstream.UpstreamProduct{
				ID:                         22,
				IsActive:                   true,
				OrderAuthorizationRequired: &requireTrue,
				EntitlementContractHash:    hash,
				EntitlementContract:        map[string]any{"kind": "recharge", "subscription_contract": terms},
				SKUs:                       []upstream.UpstreamSKU{{ID: 901, IsActive: true, StockQuantity: -1}},
			}
			if tc.mutate != nil {
				tc.mutate(product)
			}
			svc := &Service{
				connections: planCheckoutConnections{tc.adapter(product)},
				mappings:    &reservationMappingRepo{row: &mappingdomain.Mapping{ID: 7, ConnectionID: 77, LocalProductID: 14, UpstreamProductID: 22, IsActive: true, UpstreamStatus: mappingdomain.UpstreamStatusActive}},
				skuMappings: planCheckoutSKUMappings{row: &mappingdomain.SKUMapping{ProductMappingID: 7, LocalSKUID: 42, UpstreamSKUID: 901, UpstreamIsActive: true}},
			}
			svc.SetOrderAuthorizationEnabled(tc.authEnabled)

			if _, err := svc.CheckFulfillmentCheckout(42, "recharge", hash); err == nil {
				t.Fatal("expected rejection error")
			}

			entries := recorded.FilterMessage("fulfillment_checkout_rejected").All()
			if len(entries) == 0 {
				t.Fatal("expected fulfillment_checkout_rejected log entry")
			}
			fields := entries[0].ContextMap()
			if fields["reason"] != tc.wantReason {
				t.Fatalf("reason = %v, want %q (fields=%+v)", fields["reason"], tc.wantReason, fields)
			}
			if fields["sku_id"] != uint64(42) || fields["product_id"] != uint64(14) {
				t.Fatalf("expected sku_id=42 product_id=14, got %+v", fields)
			}
		})
	}
}

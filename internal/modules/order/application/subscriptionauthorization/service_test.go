package subscriptionauthorization

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	"github.com/dujiao-next/internal/shared/fulfillmentterms"
)

type memoryStore struct {
	mu   sync.Mutex
	rows map[string]orderdomain.SubscriptionAuthorization
}

func (s *memoryStore) Get(_ context.Context, id string) (*orderdomain.SubscriptionAuthorization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rows[id]
	if !ok {
		return nil, ordercontract.ErrAuthorizationNotFound
	}
	return &r, nil
}
func (s *memoryStore) Create(_ context.Context, r *orderdomain.SubscriptionAuthorization, _ bool) (*orderdomain.SubscriptionAuthorization, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old, ok := s.rows[r.ID]; ok {
		if old.ContextHash != r.ContextHash || old.OrderID != r.OrderID {
			return nil, false, ordercontract.ErrAuthorizationConflict
		}
		return &old, false, nil
	}
	s.rows[r.ID] = *r
	copy := *r
	return &copy, true, nil
}
func (s *memoryStore) Update(_ context.Context, id string, fn func(*orderdomain.SubscriptionAuthorization) error) (*orderdomain.SubscriptionAuthorization, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rows[id]
	if !ok {
		return nil, ordercontract.ErrAuthorizationNotFound
	}
	if err := fn(&r); err != nil {
		return nil, err
	}
	s.rows[id] = r
	return &r, nil
}

type directory struct {
	snapshot        OrderSnapshot
	member          uint
	email, password string
}

func (d *directory) Resolve(_ context.Context, s Subject) (OrderSnapshot, error) {
	if s.OrderNo != d.snapshot.OrderNo || s.UserID != d.member || (s.UserID == 0 && (s.GuestEmail != d.email || s.GuestPassword != d.password)) {
		return OrderSnapshot{}, ordercontract.ErrAuthorizationNotFound
	}
	return d.snapshot, nil
}
func (d *directory) Current(_ context.Context, id uint) (OrderSnapshot, error) {
	if id != d.snapshot.ID {
		return OrderSnapshot{}, ordercontract.ErrAuthorizationNotFound
	}
	return d.snapshot, nil
}

type bridge struct {
	mu             sync.Mutex
	remote         Context
	assertions     []Assertion
	validSignature bool
	fail           bool
}

func (b *bridge) Context(context.Context, uint, uint) (Context, error) {
	if b.fail {
		return Context{}, ordercontract.ErrAuthorizationUnavailable
	}
	return b.remote, nil
}
func (b *bridge) Open(_ context.Context, _ uint, a Assertion) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.assertions = append(b.assertions, a)
	if b.fail {
		return ordercontract.ErrAuthorizationUnavailable
	}
	return nil
}
func (b *bridge) CredentialURL(context.Context, uint) (string, error) {
	return "https://integration.example.test/api/authorization/v1/credential", nil
}
func (b *bridge) Verify(context.Context, uint, Signature) bool { return b.validSignature }

type mailer struct {
	code, email string
	count       int
}

func (m *mailer) Send(_ context.Context, email, code, _ string) error {
	m.code = code
	m.email = email
	m.count++
	return nil
}

func fixture(t *testing.T, guest bool) (*Service, *directory, *bridge, *mailer, *memoryStore, *time.Time, Subject) {
	t.Helper()
	now := time.Date(2026, 11, 15, 8, 0, 0, 0, time.UTC)
	terms := fulfillmentterms.Terms{Version: 1, Platform: "openai", Route: "web_card", RouteVersion: 1, Plan: "plus-monthly", Period: "month", RenewalPolicy: "single_cycle", BudgetMinor: "2500", Currency: "USD"}
	raw, _ := json.Marshal(map[string]any{"kind": "recharge", "subscription_contract": terms})
	d := &directory{snapshot: OrderSnapshot{ID: 1, OrderNo: "ORDER-1", TenantRef: "main", BuyerRef: "needtoken-storefront:user:1", GuestEmail: "original@example.test", Paid: true, Leaf: true, ConnectionID: 3, UpstreamOrderID: 9, UpstreamOrderNo: "UP-9", SnapshotHash: strings.Repeat("a", 64), PaymentEnvironment: "unknown", Contract: raw}, member: 1}
	subject := Subject{OrderNo: "ORDER-1", UserID: 1}
	if guest {
		d.member = 0
		d.email = "original@example.test"
		d.password = "private-order-password"
		d.snapshot.BuyerRef = "needtoken-storefront:guest:1"
		subject = Subject{OrderNo: "ORDER-1", GuestEmail: d.email, GuestPassword: d.password}
	}
	b := &bridge{remote: Context{OrderID: 9, OrderNo: "UP-9", SnapshotHash: strings.Repeat("b", 64), Platform: "openai", Route: "web_card", Plan: "plus-monthly", Period: "month"}, validSignature: true}
	m := &mailer{}
	store := &memoryStore{rows: map[string]orderdomain.SubscriptionAuthorization{}}
	s := New(Config{Enabled: true, Key: []byte(strings.Repeat("k", 32)), Clock: func() time.Time { return now }}, store, d, b, m)
	return s, d, b, m, store, &now, subject
}

func TestMemberOpenIsOrderScopedInspectionOnlyAndReplayable(t *testing.T) {
	s, _, b, _, st, now, subject := fixture(t, false)
	ctx := context.Background()
	input := SessionRequest{OperationID: "auth_member_1", ConsentPurchase: true, ConsentCancelRenewal: true}
	v, err := s.Open(ctx, subject, input)
	if err != nil {
		t.Fatal(err)
	}
	if v.ExecutionScope != "inspection_only" || len(v.SessionToken) != 43 || len(b.assertions) != 1 || b.assertions[0].PaymentEnvironment != "unknown" {
		t.Fatalf("unexpected session %#v", v)
	}
	*now = now.Add(time.Minute)
	replay, err := s.Open(ctx, subject, input)
	if err != nil || replay.SessionToken != v.SessionToken || len(b.assertions) != 1 {
		t.Fatalf("replay changed session: %#v %v", replay, err)
	}
	stored, _ := st.Get(ctx, input.OperationID)
	raw, _ := json.Marshal(stored)
	if strings.Contains(string(raw), v.SessionToken) || stored.SessionTokenHash != digestToken(v.SessionToken) {
		t.Fatal("raw session token leaked or hash mismatch")
	}
	other := subject
	other.UserID = 2
	if _, err = s.Open(ctx, other, input); err != ordercontract.ErrAuthorizationNotFound {
		t.Fatalf("other owner accepted: %v", err)
	}
	input.ConsentCancelRenewal = false
	if _, err = s.Open(ctx, subject, input); err != ordercontract.ErrAuthorizationInvalid {
		t.Fatalf("missing cancellation consent accepted: %v", err)
	}
}

func TestGuestRequiresPrivateLookupAndSingleUseOrderMailboxProof(t *testing.T) {
	s, _, _, mail, st, _, subject := fixture(t, true)
	ctx := context.Background()
	id := "auth_guest_1"
	wrong := subject
	wrong.GuestEmail = "attacker@example.test"
	if _, err := s.Challenge(ctx, wrong, id, "en-US"); err != ordercontract.ErrAuthorizationNotFound {
		t.Fatalf("wrong guest accepted: %v", err)
	}
	if _, err := s.Challenge(ctx, subject, id, "en-US"); err != nil {
		t.Fatal(err)
	}
	if mail.email != "original@example.test" || len(mail.code) != 6 {
		t.Fatal("challenge did not use persisted order email")
	}
	if _, err := s.Challenge(ctx, subject, id, "en-US"); err != nil || mail.count != 1 {
		t.Fatal("replay resent challenge")
	}
	input := SessionRequest{OperationID: id, Code: mail.code, ConsentPurchase: true, ConsentCancelRenewal: true}
	v, err := s.Open(ctx, subject, input)
	if err != nil {
		t.Fatal(err)
	}
	row, _ := st.Get(ctx, id)
	if row.CodeHash != "" || row.VerifiedAt == nil || row.Attempts != 1 {
		t.Fatal("proof not consumed atomically")
	}
	replay, err := s.Open(ctx, subject, input)
	if err != nil || replay.SessionToken != v.SessionToken {
		t.Fatal("guest replay created another session")
	}
}

func TestGuestAttemptsPersistAndExpire(t *testing.T) {
	s, _, _, mail, st, now, subject := fixture(t, true)
	ctx := context.Background()
	id := "auth_guest_attempts"
	if _, err := s.Challenge(ctx, subject, id, "en-US"); err != nil {
		t.Fatal(err)
	}
	wrong := "111111"
	if mail.code == wrong {
		wrong = "222222"
	}
	input := SessionRequest{OperationID: id, Code: wrong, ConsentPurchase: true, ConsentCancelRenewal: true}
	for range 5 {
		if _, err := s.Open(ctx, subject, input); err != ordercontract.ErrAuthorizationInvalid {
			t.Fatalf("bad proof accepted: %v", err)
		}
	}
	row, _ := st.Get(ctx, id)
	if row.Attempts != 5 {
		t.Fatalf("failed attempts rolled back: %d", row.Attempts)
	}
	input.Code = mail.code
	if _, err := s.Open(ctx, subject, input); err != ordercontract.ErrAuthorizationInvalid {
		t.Fatal("exhausted proof accepted")
	}
	*now = now.Add(31 * time.Minute)
	if _, err := s.Open(ctx, subject, input); err != ordercontract.ErrAuthorizationConflict {
		t.Fatal("expired session accepted")
	}
}

func TestConsentChecksCurrentOrderContractAndSignature(t *testing.T) {
	s, d, b, _, _, _, subject := fixture(t, false)
	ctx := context.Background()
	input := SessionRequest{OperationID: "auth_consent_1", ConsentPurchase: true, ConsentCancelRenewal: true}
	if _, err := s.Open(ctx, subject, input); err != nil {
		t.Fatal(err)
	}
	d.snapshot.OrderStatus = "fulfilling"
	b.remote.FulfillmentProgress = &FulfillmentProgress{Stage: "queued", AuthorizationSubmitted: true, NextAction: "wait"}
	if _, err := s.Open(ctx, subject, input); err != ordercontract.ErrAuthorizationConflict {
		t.Fatal("already submitted order opened another authorization")
	}
	v, err := s.Consent(ctx, input.OperationID, Signature{})
	if err != nil || !v.Purchase || !v.CancelRenewal {
		t.Fatal("valid consent unavailable")
	}
	b.validSignature = false
	if _, err = s.Consent(ctx, input.OperationID, Signature{}); err != ordercontract.ErrAuthorizationNotFound {
		t.Fatal("invalid signature accepted")
	}
	b.validSignature = true
	d.snapshot.Paid = false
	if _, err = s.Consent(ctx, input.OperationID, Signature{}); err != ordercontract.ErrAuthorizationConflict {
		t.Fatal("cancelled order consent accepted")
	}
	d.snapshot.Paid = true
	d.snapshot.Contract = []byte(`{"kind":"recharge","subscription_contract":{"plan":"changed"}}`)
	if _, err = s.Consent(ctx, input.OperationID, Signature{}); err != ordercontract.ErrAuthorizationConflict {
		t.Fatal("changed contract accepted")
	}
}

func TestDisabledOrMismatchedUpstreamNeverOpensSession(t *testing.T) {
	s, d, b, _, _, _, subject := fixture(t, false)
	ctx := context.Background()
	s.cfg.Enabled = false
	v, err := s.Eligibility(ctx, subject)
	if err != nil || v.Eligible {
		t.Fatal("disabled service eligible")
	}
	s.cfg.Enabled = true
	b.remote.Route = "apple_iap"
	v, err = s.Eligibility(ctx, subject)
	if err != nil || v.Eligible {
		t.Fatal("mismatched upstream route eligible")
	}
	b.remote.Route = "web_card"
	d.snapshot.Paid = false
	v, err = s.Eligibility(ctx, subject)
	if err != nil || v.Eligible {
		t.Fatal("unpaid order eligible")
	}
	if len(b.assertions) > 0 {
		t.Fatal("eligibility caused external authorization mutation")
	}
}

func TestConcurrentOpensUseOneImmutableAuthorization(t *testing.T) {
	s, _, b, _, st, _, subject := fixture(t, false)
	ctx := context.Background()
	input := SessionRequest{OperationID: "auth_concurrent_1", ConsentPurchase: true, ConsentCancelRenewal: true}
	var wg sync.WaitGroup
	tokens := make(chan string, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := s.Open(ctx, subject, input)
			if err != nil {
				t.Errorf("open failed: %v", err)
				return
			}
			tokens <- v.SessionToken
		}()
	}
	wg.Wait()
	close(tokens)
	var token string
	for value := range tokens {
		if token != "" && value != token {
			t.Fatal("concurrent token changed")
		}
		token = value
	}
	if len(st.rows) != 1 {
		t.Fatal("multiple durable authorizations")
	}
	for _, assertion := range b.assertions {
		if assertion.OperationID != input.OperationID || assertion.SessionTokenHash != digestToken(token) {
			t.Fatal("different upstream authorization snapshot")
		}
	}
}

func TestEligibilityPreservesServerFulfillmentProgressAcrossRefreshAndTerminalStates(t *testing.T) {
	s, d, b, _, _, _, subject := fixture(t, false)
	ctx := context.Background()

	// 1. After authorization submitted -> backend returns queued, Eligibility returns Eligible=false + progress so refresh never regresses
	b.remote.FulfillmentProgress = &FulfillmentProgress{
		Stage: "queued", AuthorizationSubmitted: true, NextAction: "wait", UpdatedAt: "2026-11-27T12:00:00Z",
	}
	v, err := s.Eligibility(ctx, subject)
	if err != nil || v.Eligible || v.FulfillmentProgress == nil || v.FulfillmentProgress.Stage != "queued" || !v.FulfillmentProgress.AuthorizationSubmitted {
		t.Fatalf("expected queued non-eligible state with persistent progress, got %+v err=%v", v, err)
	}

	// 2. Credential expired allows resubmission cleanly
	b.remote.FulfillmentProgress = &FulfillmentProgress{
		Stage: "credential_expired", AuthorizationSubmitted: false, NextAction: "resubmit_authorization", UpdatedAt: "2026-11-27T12:35:00Z",
	}
	vExp, err := s.Eligibility(ctx, subject)
	if err != nil || !vExp.Eligible || vExp.FulfillmentProgress == nil || vExp.FulfillmentProgress.Stage != "credential_expired" {
		t.Fatalf("expected credential_expired to permit resubmission, got %+v err=%v", vExp, err)
	}

	// 3. Payment unknown keeps Eligible=false & non-terminal
	b.remote.FulfillmentProgress = &FulfillmentProgress{
		Stage: "payment_unknown", AuthorizationSubmitted: true, NextAction: "wait", Terminal: false,
	}
	vUnk, err := s.Eligibility(ctx, subject)
	if err != nil || vUnk.Eligible || vUnk.FulfillmentProgress == nil || vUnk.FulfillmentProgress.Stage != "payment_unknown" || vUnk.FulfillmentProgress.Terminal {
		t.Fatalf("expected payment_unknown preserved without faking success, got %+v err=%v", vUnk, err)
	}

	// 4. Delivered order (Paid=false in authorization snapshot) STILL returns completed progress without hiding panel!
	d.snapshot.Paid = false
	d.snapshot.OrderStatus = "delivered"
	b.remote.FulfillmentProgress = &FulfillmentProgress{
		Stage: "completed", AuthorizationSubmitted: true, NextAction: "none", Terminal: true, UpdatedAt: "2026-11-27T13:00:00Z",
	}
	vDone, err := s.Eligibility(ctx, subject)
	if err != nil || vDone.Eligible || vDone.FulfillmentProgress == nil || vDone.FulfillmentProgress.Stage != "completed" || !vDone.FulfillmentProgress.Terminal {
		t.Fatalf("expected delivered order to expose completed terminal progress, got %+v err=%v", vDone, err)
	}
}

func TestPolicyRoutedAuthorizationRequiresMatchingOpenAIContext(t *testing.T) {
	s, d, b, _, _, _, subject := fixture(t, false)
	ctx := context.Background()
	d.snapshot.Contract = []byte(strings.Replace(string(d.snapshot.Contract), "web_card", "policy_routed", 1))
	b.remote.Route = "policy_routed"
	if result, err := s.Eligibility(ctx, subject); err != nil || !result.Eligible || result.Route != "policy_routed" {
		t.Fatalf("valid policy denied: %+v %v", result, err)
	}
	d.snapshot.Contract = []byte(strings.Replace(string(d.snapshot.Contract), "openai", "claude", 1))
	b.remote.Platform = "claude"
	if result, err := s.Eligibility(ctx, subject); err != nil || result.Eligible {
		t.Fatalf("unsupported platform allowed: %+v %v", result, err)
	}
	d.snapshot.Contract = []byte(strings.Replace(string(d.snapshot.Contract), "claude", "openai", 1))
	b.remote.Platform, b.remote.Route, b.remote.Plan, b.remote.Period = "", "", "", ""
	b.remote.FulfillmentProgress = &FulfillmentProgress{Stage: "queued", NextAction: "wait"}
	for _, route := range []string{"policy_routed", "third_party_topup"} {
		d.snapshot.Contract = []byte(strings.Replace(string(d.snapshot.Contract), "policy_routed", route, 1))
		s.cfg.Enabled = route == "policy_routed"
		got, err := s.Eligibility(ctx, subject)
		if err != nil || got.Eligible || got.Platform != "" || got.FulfillmentProgress == nil || got.FulfillmentProgress.Stage != "queued" {
			t.Fatalf("external route should only expose progress: %+v %v", got, err)
		}
	}
	d.snapshot.Contract = []byte(`{"kind":"asset"}`)
	d.snapshot.OrderStatus = "delivered"
	if result, err := s.Eligibility(ctx, subject); err != nil || result.FulfillmentProgress != nil {
		t.Fatal("asset delivery should not show subscription progress")
	}
}

func TestExternalChannelAuthorizationFollowsAuthoritativeGluePlatformForOpenAIAndGrok(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name     string
		platform string
		route    string
		plan     string
		period   string
	}{
		{name: "openai policy_routed go-monthly", platform: "openai", route: "policy_routed", plan: "go-monthly", period: "month"},
		{name: "openai policy_routed pro-25x-monthly", platform: "openai", route: "policy_routed", plan: "pro-25x-monthly", period: "month"},
		{name: "openai third_party_topup team-monthly", platform: "openai", route: "third_party_topup", plan: "team-monthly", period: "month"},
		{name: "xai policy_routed supergrok-monthly", platform: "xai", route: "policy_routed", plan: "supergrok-monthly", period: "month"},
		{name: "xai policy_routed supergrok-heavy-monthly", platform: "xai", route: "policy_routed", plan: "supergrok-heavy-monthly", period: "month"},
		{name: "xai third_party_topup ultra-annual", platform: "xai", route: "third_party_topup", plan: "ultra-annual", period: "year"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, d, b, _, _, _, subject := fixture(t, false)
			terms := fulfillmentterms.Terms{
				Version: 1, Platform: tc.platform, Route: tc.route, RouteVersion: 1,
				Plan: tc.plan, Period: tc.period, RenewalPolicy: "single_cycle", BudgetMinor: "2500", Currency: "USD",
			}
			raw, _ := json.Marshal(map[string]any{"kind": "recharge", "subscription_contract": terms})
			d.snapshot.Contract = raw
			b.remote = Context{
				OrderID:      9,
				OrderNo:      "UP-9",
				SnapshotHash: strings.Repeat("b", 64),
				Platform:     tc.platform,
				Route:        tc.route,
				Plan:         tc.plan,
				Period:       tc.period,
				FulfillmentProgress: &FulfillmentProgress{
					Stage:                  "awaiting_authorization",
					AuthorizationSubmitted: false,
					NextAction:             "submit_authorization",
				},
			}

			got, err := s.Eligibility(ctx, subject)
			if err != nil || !got.Eligible || got.Platform != tc.platform || got.Route != tc.route || got.Plan != tc.plan || got.Period != tc.period {
				t.Fatalf("expected eligible authorization for %+v, got %+v err=%v", tc, got, err)
			}

			opID := "auth_ext_" + strings.ReplaceAll(tc.platform+"_"+tc.plan, "-", "_")
			sess, err := s.Open(ctx, subject, SessionRequest{
				OperationID:          opID,
				ConsentPurchase:      true,
				ConsentCancelRenewal: true,
			})
			if err != nil || sess.AuthorizationID != opID || len(b.assertions) != 1 || b.assertions[0].Platform != tc.platform {
				t.Fatalf("expected external channel authorization session open, got sess=%+v assertions=%+v err=%v", sess, b.assertions, err)
			}

			consent, err := s.Consent(ctx, opID, Signature{})
			if err != nil || consent.Platform != tc.platform || consent.Route != tc.route || consent.Plan != tc.plan {
				t.Fatalf("expected valid consent for %+v, got %+v err=%v", tc, consent, err)
			}
		})
	}
}

func TestExternalChannelEmptyPlatformStaysProgressOnlyAndCaptchaStagesBlockReopen(t *testing.T) {
	ctx := context.Background()
	s, d, b, _, _, _, subject := fixture(t, false)
	terms := fulfillmentterms.Terms{
		Version: 1, Platform: "xai", Route: "policy_routed", RouteVersion: 1,
		Plan: "supergrok-monthly", Period: "month", RenewalPolicy: "single_cycle", BudgetMinor: "3000", Currency: "USD",
	}
	raw, _ := json.Marshal(map[string]any{"kind": "recharge", "subscription_contract": terms})
	d.snapshot.Contract = raw

	// 1. Glue returns empty platform -> external channel without buyer session stays progress-only.
	b.remote = Context{
		OrderID:      9,
		OrderNo:      "UP-9",
		SnapshotHash: strings.Repeat("b", 64),
		Platform:     "",
		FulfillmentProgress: &FulfillmentProgress{
			Stage:                  "queued",
			AuthorizationSubmitted: false,
			NextAction:             "wait",
		},
	}
	got, err := s.Eligibility(ctx, subject)
	if err != nil || got.Eligible || got.Platform != "" || got.FulfillmentProgress == nil || got.FulfillmentProgress.Stage != "queued" {
		t.Fatalf("expected progress-only eligibility when Glue platform is empty, got %+v err=%v", got, err)
	}
	if _, err := s.Open(ctx, subject, SessionRequest{OperationID: "auth_no_platform", ConsentPurchase: true, ConsentCancelRenewal: true}); err != ordercontract.ErrAuthorizationConflict {
		t.Fatalf("expected Open rejected when Glue platform is empty, got %v", err)
	}

	// 2. Glue returns awaiting_captcha / captcha_submitted -> keep progress, keep Eligible=false, reject reopen.
	for _, stage := range []string{"awaiting_captcha", "captcha_submitted"} {
		b.remote = Context{
			OrderID:      9,
			OrderNo:      "UP-9",
			SnapshotHash: strings.Repeat("b", 64),
			Platform:     "xai",
			Route:        "policy_routed",
			Plan:         "supergrok-monthly",
			Period:       "month",
			FulfillmentProgress: &FulfillmentProgress{
				Stage:                  stage,
				AuthorizationSubmitted: true,
				NextAction:             "wait",
				Terminal:               false,
			},
		}
		got, err := s.Eligibility(ctx, subject)
		if err != nil || got.Eligible || got.Reason != stage || got.Platform != "xai" || got.FulfillmentProgress == nil || got.FulfillmentProgress.Stage != stage {
			t.Fatalf("expected %s non-eligible with progress preserved, got %+v err=%v", stage, got, err)
		}
		if _, err := s.Open(ctx, subject, SessionRequest{OperationID: "auth_" + stage, ConsentPurchase: true, ConsentCancelRenewal: true}); err != ordercontract.ErrAuthorizationConflict {
			t.Fatalf("expected Open rejected during %s, got %v", stage, err)
		}
	}
}

func TestGeminiGoogleSessionSlotEligibilityAndStageGuards(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name   string
		route  string
		plan   string
		period string
	}{
		{name: "plus-monthly policy_routed", route: "policy_routed", plan: "plus-monthly", period: "month"},
		{name: "pro-monthly policy_routed", route: "policy_routed", plan: "pro-monthly", period: "month"},
		{name: "ultra-monthly third_party_topup", route: "third_party_topup", plan: "ultra-monthly", period: "month"},
		{name: "ultra-5x-yearly gemini_web", route: "gemini_web", plan: "ultra-5x-yearly", period: "year"},
		{name: "ultra-20x-annual policy_routed", route: "policy_routed", plan: "ultra-20x-annual", period: "year"},
		{name: "upgrade-annual policy_routed", route: "policy_routed", plan: "upgrade-annual", period: "year"},
		{name: "upgrade-ultra third_party_topup", route: "third_party_topup", plan: "upgrade-ultra", period: "month"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, d, b, _, _, _, subject := fixture(t, false)
			terms := fulfillmentterms.Terms{
				Version: 1, Platform: "gemini", Route: tc.route, RouteVersion: 1,
				Plan: tc.plan, Period: tc.period, RenewalPolicy: "single_cycle", BudgetMinor: "2500", Currency: "USD",
			}
			raw, _ := json.Marshal(map[string]any{"kind": "recharge", "subscription_contract": terms})
			d.snapshot.Contract = raw
			b.remote = Context{
				OrderID:           9,
				OrderNo:           "UP-9",
				SnapshotHash:      strings.Repeat("b", 64),
				Platform:          "gemini",
				AuthorizationMode: "google_session_slot",
				Route:             tc.route,
				Plan:              tc.plan,
				Period:            tc.period,
				FulfillmentProgress: &FulfillmentProgress{
					Stage:                  "awaiting_google_session",
					AuthorizationSubmitted: false,
					NextAction:             "submit_google_session",
				},
			}

			got, err := s.Eligibility(ctx, subject)
			if err != nil || !got.Eligible || got.Platform != "gemini" || got.AuthorizationMode != "google_session_slot" ||
				got.FulfillmentProgress == nil || got.FulfillmentProgress.Stage != "awaiting_google_session" {
				t.Fatalf("expected gemini eligible in awaiting_google_session, got %+v err=%v", got, err)
			}

			opID := "auth_gemini_" + strings.ReplaceAll(tc.plan, "-", "_")
			sess, err := s.Open(ctx, subject, SessionRequest{
				OperationID:          opID,
				ConsentPurchase:      true,
				ConsentCancelRenewal: true,
			})
			if err != nil || sess.AuthorizationID != opID || len(b.assertions) != 1 || b.assertions[0].Platform != "gemini" {
				t.Fatalf("expected gemini Open succeeded, got sess=%+v assertions=%+v err=%v", sess, b.assertions, err)
			}

			consent, err := s.Consent(ctx, opID, Signature{})
			if err != nil || consent.Platform != "gemini" || consent.Plan != tc.plan {
				t.Fatalf("expected gemini Consent succeeded, got %+v err=%v", consent, err)
			}
		})
	}

	// Stage guards: resubmittable vs blocked stages & mismatched authorization_mode
	s, d, b, _, _, _, subject := fixture(t, false)
	terms := fulfillmentterms.Terms{
		Version: 1, Platform: "gemini", Route: "policy_routed", RouteVersion: 1,
		Plan: "pro-monthly", Period: "month", RenewalPolicy: "single_cycle", BudgetMinor: "2500", Currency: "USD",
	}
	raw, _ := json.Marshal(map[string]any{"kind": "recharge", "subscription_contract": terms})
	d.snapshot.Contract = raw

	for _, stage := range []string{"awaiting_google_session", "awaiting_authorization", "credential_expired", "google_session_expired"} {
		b.remote = Context{
			OrderID:           9,
			OrderNo:           "UP-9",
			SnapshotHash:      strings.Repeat("b", 64),
			Platform:          "gemini",
			AuthorizationMode: "google_session_slot",
			Route:             "policy_routed",
			Plan:              "pro-monthly",
			Period:            "month",
			FulfillmentProgress: &FulfillmentProgress{
				Stage:                  stage,
				AuthorizationSubmitted: false,
				NextAction:             "submit_google_session",
			},
		}
		got, err := s.Eligibility(ctx, subject)
		if err != nil || !got.Eligible || got.FulfillmentProgress == nil || got.FulfillmentProgress.Stage != stage {
			t.Fatalf("expected %s to remain eligible for slot application, got %+v err=%v", stage, got, err)
		}
	}

	for _, stage := range []string{"processing", "awaiting_3ds", "awaiting_region_confirm", "delivered"} {
		b.remote = Context{
			OrderID:           9,
			OrderNo:           "UP-9",
			SnapshotHash:      strings.Repeat("b", 64),
			Platform:          "gemini",
			AuthorizationMode: "google_session_slot",
			Route:             "policy_routed",
			Plan:              "pro-monthly",
			Period:            "month",
			FulfillmentProgress: &FulfillmentProgress{
				Stage:                  stage,
				AuthorizationSubmitted: true,
				NextAction:             "wait",
				Terminal:               stage == "delivered",
			},
		}
		got, err := s.Eligibility(ctx, subject)
		if err != nil || got.Eligible || got.Reason != stage || got.Platform != "gemini" ||
			got.AuthorizationMode != "google_session_slot" || got.FulfillmentProgress == nil || got.FulfillmentProgress.Stage != stage {
			t.Fatalf("expected %s non-eligible with progress preserved, got %+v err=%v", stage, got, err)
		}
		if _, err := s.Open(ctx, subject, SessionRequest{OperationID: "auth_block_" + stage, ConsentPurchase: true, ConsentCancelRenewal: true}); err != ordercontract.ErrAuthorizationConflict {
			t.Fatalf("expected Open blocked during %s, got %v", stage, err)
		}
	}

	// Mismatched authorization_mode must fail closed
	b.remote.FulfillmentProgress = &FulfillmentProgress{Stage: "awaiting_google_session", AuthorizationSubmitted: false}
	b.remote.AuthorizationMode = "unsupported_mode"
	gotBadMode, err := s.Eligibility(ctx, subject)
	if err != nil || gotBadMode.Eligible {
		t.Fatalf("expected unsupported gemini authorization_mode rejected, got %+v err=%v", gotBadMode, err)
	}

	// Non-gemini order declaring google_session_slot must fail closed
	sOpenAI, _, bOpenAI, _, _, _, subjectOpenAI := fixture(t, false)
	bOpenAI.remote.AuthorizationMode = "google_session_slot"
	gotCrossMode, err := sOpenAI.Eligibility(ctx, subjectOpenAI)
	if err != nil || gotCrossMode.Eligible {
		t.Fatalf("expected openai order with google_session_slot rejected, got %+v err=%v", gotCrossMode, err)
	}
}

func TestGeminiCloudLoginPassthroughStagesAndContextDigestStability(t *testing.T) {
	ctx := context.Background()
	s, d, b, _, _, _, subject := fixture(t, false)
	terms := fulfillmentterms.Terms{
		Version: 1, Platform: "gemini", Route: "policy_routed", RouteVersion: 1,
		Plan: "pro-monthly", Period: "month", RenewalPolicy: "single_cycle", BudgetMinor: "2500", Currency: "USD",
	}
	raw, _ := json.Marshal(map[string]any{"kind": "recharge", "subscription_contract": terms})
	d.snapshot.Contract = raw

	boolPtr := func(v bool) *bool { return &v }

	// 1. Passthrough cloud_login_available / preferred_auth_mode / cloud_login_timeout_sec
	b.remote = Context{
		OrderID:              9,
		OrderNo:              "UP-9",
		SnapshotHash:         strings.Repeat("b", 64),
		Platform:             "gemini",
		AuthorizationMode:    "google_session_slot",
		Route:                "policy_routed",
		Plan:                 "pro-monthly",
		Period:               "month",
		CloudLoginAvailable:  boolPtr(true),
		PreferredAuthMode:    "cloud_login",
		CloudLoginTimeoutSec: 180,
		FulfillmentProgress: &FulfillmentProgress{
			Stage:                  "awaiting_google_session",
			AuthorizationSubmitted: false,
			NextAction:             "submit_google_session",
		},
	}
	got, err := s.Eligibility(ctx, subject)
	if err != nil || !got.Eligible || got.CloudLoginAvailable == nil || !*got.CloudLoginAvailable ||
		got.PreferredAuthMode != "cloud_login" || got.CloudLoginTimeoutSec != 180 {
		t.Fatalf("expected cloud login fields passed through, got %+v err=%v", got, err)
	}

	// Open session while cloud_login is available
	opID := "auth_gemini_cloud_1"
	if _, err := s.Open(ctx, subject, SessionRequest{
		OperationID:          opID,
		ConsentPurchase:      true,
		ConsentCancelRenewal: true,
	}); err != nil {
		t.Fatalf("expected Open succeeded, got %v", err)
	}

	// 2. Runtime fluctuation of cloud_login hints must not invalidate already opened Consent digest
	b.remote.CloudLoginAvailable = boolPtr(false)
	b.remote.PreferredAuthMode = "extension"
	b.remote.CloudLoginTimeoutSec = 120
	if _, err := s.Consent(ctx, opID, Signature{}); err != nil {
		t.Fatalf("expected Consent stable across cloud login availability changes, got %v", err)
	}

	// 3. awaiting_cloud_login and cloud_login_timeout remain resubmittable when AuthorizationSubmitted=false
	for _, stage := range []string{"awaiting_cloud_login", "cloud_login_timeout"} {
		b.remote.FulfillmentProgress = &FulfillmentProgress{
			Stage:                  stage,
			AuthorizationSubmitted: false,
			NextAction:             "complete_cloud_login",
		}
		elig, err := s.Eligibility(ctx, subject)
		if err != nil || !elig.Eligible || elig.FulfillmentProgress == nil || elig.FulfillmentProgress.Stage != stage {
			t.Fatalf("expected %s resubmittable when not submitted, got %+v err=%v", stage, elig, err)
		}
		if _, err := s.Open(ctx, subject, SessionRequest{
			OperationID:          "auth_reopen_" + stage,
			ConsentPurchase:      true,
			ConsentCancelRenewal: true,
		}); err != nil {
			t.Fatalf("expected Open allowed in %s, got %v", stage, err)
		}

		// When AuthorizationSubmitted=true, reopen must stay blocked
		b.remote.FulfillmentProgress.AuthorizationSubmitted = true
		blocked, err := s.Eligibility(ctx, subject)
		if err != nil || blocked.Eligible || blocked.Reason != stage {
			t.Fatalf("expected %s blocked when AuthorizationSubmitted=true, got %+v err=%v", stage, blocked, err)
		}
	}

	// 4. Invalid preferred_auth_mode and negative timeout_sec normalize safely; nil CloudLoginAvailable omits field
	b.remote.FulfillmentProgress = &FulfillmentProgress{Stage: "awaiting_google_session", AuthorizationSubmitted: false}
	b.remote.CloudLoginAvailable = nil
	b.remote.PreferredAuthMode = "unknown_mode"
	b.remote.CloudLoginTimeoutSec = -10
	norm, err := s.Eligibility(ctx, subject)
	if err != nil || !norm.Eligible || norm.CloudLoginAvailable != nil || norm.PreferredAuthMode != "" || norm.CloudLoginTimeoutSec != 0 {
		t.Fatalf("expected invalid optional cloud login hints normalized, got %+v err=%v", norm, err)
	}
	encoded, err := json.Marshal(norm)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"cloud_login_available", "preferred_auth_mode", "cloud_login_timeout_sec"} {
		if strings.Contains(string(encoded), key) {
			t.Fatalf("expected %s omitted when unset, got %s", key, string(encoded))
		}
	}
}

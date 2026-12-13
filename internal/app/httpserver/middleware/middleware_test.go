package middleware

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/bootstrap/opsbridge"
	"github.com/dujiao-next/internal/constants"
	channelclientapp "github.com/dujiao-next/internal/modules/channelclient/application"
	channelclientdomain "github.com/dujiao-next/internal/modules/channelclient/domain"
	giftcardcontract "github.com/dujiao-next/internal/modules/giftcard/contract"
	giftcarddomain "github.com/dujiao-next/internal/modules/giftcard/domain"
	"github.com/dujiao-next/internal/modules/identity/jwttoken"
	usercontract "github.com/dujiao-next/internal/modules/identity/user/contract"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userauthapp "github.com/dujiao-next/internal/modules/identity/userauth/application"
	opsapp "github.com/dujiao-next/internal/modules/opsbridge/application"
	opscontract "github.com/dujiao-next/internal/modules/opsbridge/contract"
	opstransport "github.com/dujiao-next/internal/modules/opsbridge/transport/http"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

func TestResolveAllowedOrigin(t *testing.T) {
	got := resolveAllowedOrigin("https://example.com", []string{"*"}, false)
	if got != "*" {
		t.Fatalf("wildcard without credentials should return *, got %s", got)
	}

	got = resolveAllowedOrigin("https://example.com", []string{"*"}, true)
	if got != "https://example.com" {
		t.Fatalf("wildcard with credentials should echo origin, got %s", got)
	}

	got = resolveAllowedOrigin("https://a.example.com", []string{"https://a.example.com", "https://b.example.com"}, false)
	if got != "https://a.example.com" {
		t.Fatalf("allow-list should return matched origin, got %s", got)
	}

	got = resolveAllowedOrigin("https://x.example.com", []string{"https://a.example.com"}, false)
	if got != "" {
		t.Fatalf("unmatched origin should be empty, got %s", got)
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(RequestIDMiddleware())
	r.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"request_id": getRequestID(c)})
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set(requestIDHeader, "req-123")
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	if w.Header().Get(requestIDHeader) != "req-123" {
		t.Fatalf("response request id want req-123 got %s", w.Header().Get(requestIDHeader))
	}
	var resp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp["request_id"] != "req-123" {
		t.Fatalf("context request id want req-123 got %s", resp["request_id"])
	}

	w2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/ping", nil)
	r.ServeHTTP(w2, req2)
	generated := w2.Header().Get(requestIDHeader)
	if generated == "" {
		t.Fatalf("generated request id should not be empty")
	}
	if resp := strings.TrimSpace(generated); resp == "" {
		t.Fatalf("generated request id should not be blank")
	}
}

func TestJWTAuthMiddlewareMissingSecret(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	r.Use(JWTAuthMiddleware("", nil))
	r.GET("/admin/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/admin/ping", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status want 200 got %d", w.Code)
	}
	var resp struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response failed: %v", err)
	}
	if resp.StatusCode != 401 {
		t.Fatalf("status_code want 401 got %d", resp.StatusCode)
	}
}

func TestDedicatedOpsCredentialScope(t *testing.T) {
	for _, test := range []struct {
		kind, path string
		allowed    bool
	}{
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/overview", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/orders", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/gift-cards", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/gift-cards/generate", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/redemptions", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/redemptions/batches", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/redemptions/generate", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/redemptions/12/void", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/redemptions/batches/CDK20261214ABCD/void", true},
		{"needtoken_ops", "/api/v1/channel/needtoken-ops/slo/revoke-user", true},
		{"telegram", "/api/v1/channel/needtoken-ops/orders", false},
		{"telegram", "/api/v1/channel/needtoken-ops/slo/revoke-user", false},
		{"telegram", "/api/v1/channel/needtoken-ops/gift-cards/generate", false},
		{"telegram", "/api/v1/channel/needtoken-ops/redemptions/generate", false},
		{"telegram", "/api/v1/channel/needtoken-ops/redemptions", false},
		{"needtoken_ops", "/api/v1/channel/wallet/recharge", false},
		{"telegram", "/api/v1/channel/wallet/recharge", true},
		{"", "/api/v1/channel/needtoken-ops/orders", false},
	} {
		if got := channelTypeAllowsPath(test.kind, test.path); got != test.allowed {
			t.Errorf("%s %s: %v", test.kind, test.path, got)
		}
	}
}

type memChannelClientStore struct {
	mu    sync.Mutex
	items map[uint]*channelclientdomain.Client
	next  uint
}

func (s *memChannelClientStore) Create(client *channelclientdomain.Client) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.items == nil {
		s.items = map[uint]*channelclientdomain.Client{}
	}
	s.next++
	client.ID = s.next
	cp := *client
	s.items[client.ID] = &cp
	return nil
}
func (s *memChannelClientStore) FindByID(id uint) (*channelclientdomain.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.items[id]; ok {
		cp := *c
		return &cp, nil
	}
	return nil, nil
}
func (s *memChannelClientStore) FindByChannelKey(key string) (*channelclientdomain.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.items {
		if c.ChannelKey == key {
			cp := *c
			return &cp, nil
		}
	}
	return nil, nil
}
func (s *memChannelClientStore) FindActiveByChannelType(channelType string) (*channelclientdomain.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.items {
		if c.ChannelType == channelType && c.Status == 1 {
			cp := *c
			return &cp, nil
		}
	}
	return nil, nil
}
func (s *memChannelClientStore) FindAll() ([]channelclientdomain.Client, error)  { return nil, nil }
func (s *memChannelClientStore) Update(client *channelclientdomain.Client) error { return nil }
func (s *memChannelClientStore) Delete(uint, time.Time) error                    { return nil }
func (s *memChannelClientStore) UpdateLastUsed(id uint, usedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, ok := s.items[id]; ok {
		c.LastUsedAt = &usedAt
	}
	return nil
}

type memGiftCardRepo struct {
	giftcardcontract.Repository
	cards  []giftcarddomain.GiftCard
	nextID uint
}

func (m *memGiftCardRepo) WithinTransaction(fn func(repo giftcardcontract.Repository) error) error {
	return fn(m)
}
func (m *memGiftCardRepo) CreateBatch(batch *giftcarddomain.GiftCardBatch, cards []giftcarddomain.GiftCard) error {
	m.nextID++
	batch.ID = m.nextID
	bCopy := *batch
	for i := range cards {
		m.nextID++
		cards[i].ID = m.nextID
		cards[i].BatchID = &batch.ID
		cCopy := cards[i]
		cCopy.Batch = &bCopy
		m.cards = append(m.cards, cCopy)
	}
	return nil
}
func (m *memGiftCardRepo) List(filter giftcardcontract.ListFilter) ([]giftcarddomain.GiftCard, int64, error) {
	return m.cards, int64(len(m.cards)), nil
}

func TestOpsBridgeGiftCardsHMACAuthAndGeneration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_ = opsbridge.NewHandler // verify bootstrap symbol compiles

	clientStore := &memChannelClientStore{}
	clientSvc := channelclientapp.NewService(clientStore, "0123456789abcdef0123456789abcdef")
	opsCred, err := clientSvc.CreateChannelClient("NeedToken Ops", "needtoken_ops", "", "", "")
	if err != nil {
		t.Fatalf("create ops channel client: %v", err)
	}
	botCred, err := clientSvc.CreateChannelClient("Telegram Bot", "telegram", "", "", "")
	if err != nil {
		t.Fatalf("create telegram channel client: %v", err)
	}

	gcRepo := &memGiftCardRepo{}
	opsSvc := opsapp.New(nil, nil, nil).WithGiftCards(gcRepo)
	opsHandler := opstransport.New(opsSvc)

	c := &container.Container{ChannelClientService: clientSvc}
	router := gin.New()
	ch := router.Group("/api/v1/channel")
	ch.Use(ChannelAPIAuthMiddleware(c))
	ch.GET("/needtoken-ops/gift-cards", opsHandler.GiftCards)
	ch.POST("/needtoken-ops/gift-cards/generate", opsHandler.GenerateGiftCards)

	// 1. Unauthenticated call is rejected (401).
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/channel/needtoken-ops/gift-cards", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without channel headers, got %d", w.Code)
	}

	// 2. Non-ops (telegram) channel credential signed validly is rejected with 403 scope error.
	bodyBytes := []byte(`{"name":"VIP Card","quantity":2,"amount":"88.00"}`)
	nowTs := time.Now().Unix()
	path := "/api/v1/channel/needtoken-ops/gift-cards/generate"
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(channelHeaderKey, botCred.ChannelKey)
	req.Header.Set(channelHeaderTimestamp, strconv.FormatInt(nowTs, 10))
	req.Header.Set(channelHeaderSignature, upstream.Sign(botCred.ChannelSecret, http.MethodPost, path, nowTs, bodyBytes))
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-ops channel credential, got %d: %s", w.Code, w.Body.String())
	}

	// 3. Dedicated needtoken_ops credential passes scope guard and receives 410 Gone
	// because single-side storefront gift card generation is disabled in favor of Ops universal gift cards.
	req = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(channelHeaderKey, opsCred.ChannelKey)
	req.Header.Set(channelHeaderTimestamp, strconv.FormatInt(nowTs, 10))
	req.Header.Set(channelHeaderSignature, upstream.Sign(opsCred.ChannelSecret, http.MethodPost, path, nowTs, bodyBytes))
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusGone || !strings.Contains(w.Body.String(), "single_side_gift_card_generation_disabled") {
		t.Fatalf("expected 410 single_side_gift_card_generation_disabled, got %d: %s", w.Code, w.Body.String())
	}

	// 4. GET /needtoken-ops/gift-cards remains readable for historical single-side records.
	listPath := "/api/v1/channel/needtoken-ops/gift-cards"
	req = httptest.NewRequest(http.MethodGet, listPath+"?page=1&page_size=10", nil)
	req.Header.Set(channelHeaderKey, opsCred.ChannelKey)
	req.Header.Set(channelHeaderTimestamp, strconv.FormatInt(nowTs, 10))
	req.Header.Set(channelHeaderSignature, upstream.Sign(opsCred.ChannelSecret, http.MethodGet, listPath, nowTs, nil))
	w = httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 for ops gift card list, got %d: %s", w.Code, w.Body.String())
	}
	var listEnvelope struct {
		StatusCode int                         `json:"status_code"`
		Data       opscontract.GiftCardsResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &listEnvelope); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if listEnvelope.StatusCode != 0 {
		t.Fatalf("unexpected list payload: %+v", listEnvelope)
	}
}

type stubOptionalUserStore struct {
	usercontract.Store
	users map[uint]*userdomain.User
}

func (s *stubOptionalUserStore) GetByID(id uint) (*userdomain.User, error) {
	return s.users[id], nil
}

func TestOptionalUserJWTAuthMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	secret := "optional-user-jwt-secret-key-32bytes"
	store := &stubOptionalUserStore{
		users: map[uint]*userdomain.User{
			88: {ID: 88, Email: "member@example.com", Status: constants.UserStatusActive, TokenVersion: 2},
		},
	}

	r := gin.New()
	r.Use(OptionalUserJWTAuthMiddleware(secret, store))
	r.GET("/public", func(c *gin.Context) {
		uid, _ := c.Get("user_id")
		c.JSON(http.StatusOK, gin.H{"user_id": uid})
	})

	// 1. 无头游客直接放行
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/public", nil))
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "88") {
		t.Fatalf("expected guest passthrough, got status=%d body=%s", w.Code, w.Body.String())
	}

	// 2. 合法用户 JWT 正确注入 user_id
	now := time.Now()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, userauthapp.UserJWTClaims{
		UserID:       88,
		Email:        "member@example.com",
		TokenVersion: 2,
		Typ:          jwttoken.TypeAccess,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour)),
		},
	})
	signed, err := tok.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign jwt: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/public", nil)
	req.Header.Set("Authorization", "Bearer "+signed)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"user_id":88`) {
		t.Fatalf("expected injected user_id=88, got status=%d body=%s", w.Code, w.Body.String())
	}

	// 3. 无效或过期令牌降级为游客，绝不返回 401
	reqBad := httptest.NewRequest(http.MethodGet, "/public", nil)
	reqBad.Header.Set("Authorization", "Bearer invalid.jwt.token")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, reqBad)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "88") {
		t.Fatalf("invalid jwt must degrade to guest without 401, got status=%d body=%s", w.Code, w.Body.String())
	}
}

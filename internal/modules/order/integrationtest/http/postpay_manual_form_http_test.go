package orderhttp_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/app/container"
	"github.com/dujiao-next/internal/app/httpserver"
	"github.com/dujiao-next/internal/bootstrap/database/migrations"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/catalog/product/manualform"
	adminauthdomain "github.com/dujiao-next/internal/modules/identity/admin/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
)

func setupPostPayHTTPServer(t *testing.T) (*gin.Engine, *container.Container, *config.Config) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	originalDB, originalLog := gormdb.DB, logger.L
	t.Cleanup(func() { gormdb.DB, logger.L = originalDB, originalLog })
	logger.L = zap.NewNop()

	dsn := fmt.Sprintf("file:postpay_http_%d?mode=memory&cache=shared", time.Now().UnixNano())
	if err := gormdb.InitDB("sqlite", dsn, gormdb.DBPoolConfig{MaxOpenConns: 1, MaxIdleConns: 1}, "release"); err != nil {
		t.Fatalf("init db: %v", err)
	}
	sqlDB, err := gormdb.DB.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrations.AutoMigrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	cfg := &config.Config{}
	cfg.App.SecretKey = "postpay-http-test-secret-key-32-bytes!!"
	cfg.JWT.SecretKey = "admin-jwt-test-secret-key-32-bytes!!"
	cfg.UserJWT.SecretKey = "user-jwt-test-secret-key-32-bytes!!"
	cfg.Web.AdminPath = "/admin"

	c, err := container.NewContainer(cfg)
	if err != nil {
		t.Fatalf("container: %v", err)
	}
	engine := httpserver.SetupRouter(cfg, c)
	return engine, c, cfg
}

func makeUserJWT(t *testing.T, secret string, userID uint, email string) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id":       userID,
		"email":         email,
		"token_version": 0,
		"exp":           time.Now().Add(time.Hour).Unix(),
	})
	signed, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign user jwt: %v", err)
	}
	return signed
}

func makeAdminJWT(t *testing.T, secret string, adminID uint, username string, isSuper bool) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"admin_id": adminID,
		"username": username,
		"is_super": isSuper,
		"exp":      time.Now().Add(time.Hour).Unix(),
	})
	signed, err := token.SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("sign admin jwt: %v", err)
	}
	return signed
}

func makeGuestAuthHeader(email, password string) string {
	raw := strings.ToLower(strings.TrimSpace(email)) + "\n" + strings.TrimSpace(password)
	return "Guest " + base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func seedPostPayHTTPProduct(t *testing.T) (*productdomain.Product, *productdomain.ProductSKU) {
	t.Helper()
	price := money.FromDecimal(decimal.NewFromInt(88))
	prod := &productdomain.Product{
		Slug:            "http-gemini-postpay",
		TitleJSON:       jsonmap.JSON{"zh-CN": "Gemini Pro 代充", "en-US": "Gemini Pro Top-Up"},
		PriceAmount:     price,
		PurchaseType:    constants.ProductPurchaseGuest,
		FulfillmentType: constants.FulfillmentTypeManual,
		IsActive:        true,
		ManualFormSchemaJSON: jsonmap.JSON{
			"collect_timing": manualform.CollectTimingAfterPayment,
			"fields": []interface{}{
				map[string]interface{}{
					"key":                 "target_account_email",
					"type":                "email",
					"required":            true,
					"suggest_order_email": true,
				},
				map[string]interface{}{
					"key":      "fulfillment_note",
					"type":     "textarea",
					"required": false,
				},
			},
		},
	}
	if err := gormdb.DB.Create(prod).Error; err != nil {
		t.Fatalf("create product: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:              prod.ID,
		SKUCode:                "gemini-1m",
		PriceAmount:            price,
		IsActive:               true,
		ManualStockTotal:       -1,
		ReservationPolicyKnown: true,
	}
	if err := gormdb.DB.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}
	return prod, sku
}

func markOrderPaidForHTTPTest(t *testing.T, c *container.Container, order *orderdomain.Order) {
	t.Helper()
	p := &paymentdomain.Payment{
		OrderID:      order.ID,
		ProviderType: constants.PaymentProviderMoinCash,
		ChannelType:  "moincash",
		Status:       constants.PaymentStatusPending,
		Amount:       order.TotalAmount,
		Currency:     order.Currency,
		ProviderPayload: jsonmap.JSON{
			paymentcontract.GatewayPayloadPaymentEnvironment: "live",
		},
	}
	if err := gormdb.DB.Create(p).Error; err != nil {
		t.Fatalf("create payment: %v", err)
	}
	if _, err := c.PaymentService.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID: p.ID,
		OrderNo:   order.OrderNo,
		Status:    constants.PaymentStatusSuccess,
		Amount:    p.Amount,
		Currency:  p.Currency,
	}); err != nil {
		t.Fatalf("HandleCallback: %v", err)
	}
}

func TestPostPayManualFormHTTPRoutesMemberGuestAndAdmin(t *testing.T) {
	engine, c, cfg := setupPostPayHTTPServer(t)
	prod, sku := seedPostPayHTTPProduct(t)

	// 1. 会员订单：校验 buyer_email 透出、越权拦截 404、正常提交 200、幂等 200、篡改 409
	member1 := &userdomain.User{Email: "member1@example.com", DisplayName: "Member One", PasswordHash: "x", Status: constants.UserStatusActive}
	member2 := &userdomain.User{Email: "member2@example.com", DisplayName: "Member Two", PasswordHash: "x", Status: constants.UserStatusActive}
	if err := gormdb.DB.Create(member1).Error; err != nil {
		t.Fatalf("create member1: %v", err)
	}
	if err := gormdb.DB.Create(member2).Error; err != nil {
		t.Fatalf("create member2: %v", err)
	}
	memberOrder, err := c.OrderService.CreateOrder(orderapp.CreateOrderInput{
		UserID: member1.ID,
		Items:  []orderapp.CreateOrderItem{{ProductID: prod.ID, SKUID: sku.ID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("create member order: %v", err)
	}
	markOrderPaidForHTTPTest(t, c, memberOrder)

	member1Token := makeUserJWT(t, cfg.UserJWT.SecretKey, member1.ID, member1.Email)
	member2Token := makeUserJWT(t, cfg.UserJWT.SecretKey, member2.ID, member2.Email)

	// 详情接口透出 buyer_email 与 manual_form_key
	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/orders/"+memberOrder.OrderNo, nil)
	getReq.Header.Set("Authorization", "Bearer "+member1Token)
	getRec := httptest.NewRecorder()
	engine.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET member order status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var detailResp struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			BuyerEmail string `json:"buyer_email"`
			Status     string `json:"status"`
			Items      []struct {
				ManualFormKey string `json:"manual_form_key"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &detailResp); err != nil {
		t.Fatalf("decode member detail: %v", err)
	}
	if detailResp.Data.BuyerEmail != "member1@example.com" || detailResp.Data.Status != constants.OrderStatusPaid {
		t.Fatalf("unexpected member detail: %+v", detailResp.Data)
	}
	if len(detailResp.Data.Items) != 1 || detailResp.Data.Items[0].ManualFormKey != fmt.Sprintf("%d", prod.ID) {
		t.Fatalf("expected manual_form_key=%d, got %+v", prod.ID, detailResp.Data.Items)
	}

	// member2 越权提交必须 404
	payload := fmt.Sprintf(`{"manual_form_data":{"%d":{"target_account_email":"member1@example.com","fulfillment_note":"ok"}}}`, prod.ID)
	hijackReq := httptest.NewRequest(http.MethodPost, "/api/v1/orders/"+memberOrder.OrderNo+"/manual-form", strings.NewReader(payload))
	hijackReq.Header.Set("Content-Type", "application/json")
	hijackReq.Header.Set("Authorization", "Bearer "+member2Token)
	hijackRec := httptest.NewRecorder()
	engine.ServeHTTP(hijackRec, hijackReq)
	var hijackBody struct {
		StatusCode int `json:"status_code"`
	}
	_ = json.Unmarshal(hijackRec.Body.Bytes(), &hijackBody)
	if hijackBody.StatusCode != 404 {
		t.Fatalf("expected 404 for cross-user submit, got http=%d body=%s", hijackRec.Code, hijackRec.Body.String())
	}

	// member1 正常提交 200
	subReq := httptest.NewRequest(http.MethodPost, "/api/v1/orders/"+memberOrder.OrderNo+"/manual-form", strings.NewReader(payload))
	subReq.Header.Set("Content-Type", "application/json")
	subReq.Header.Set("Authorization", "Bearer "+member1Token)
	subRec := httptest.NewRecorder()
	engine.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK {
		t.Fatalf("member submit http=%d body=%s", subRec.Code, subRec.Body.String())
	}
	var subResp struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			BuyerEmail string `json:"buyer_email"`
			Status     string `json:"status"`
		} `json:"data"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &subResp)
	if subResp.StatusCode != 0 || subResp.Data.Status != constants.OrderStatusFulfilling || subResp.Data.BuyerEmail != "member1@example.com" {
		t.Fatalf("unexpected member submit resp: %+v", subResp)
	}

	// member1 篡改内容必须返回 409
	tamperPayload := fmt.Sprintf(`{"manual_form_data":{"%d":{"target_account_email":"evil@example.com"}}}`, prod.ID)
	tamperReq := httptest.NewRequest(http.MethodPost, "/api/v1/orders/"+memberOrder.OrderNo+"/manual-form", strings.NewReader(tamperPayload))
	tamperReq.Header.Set("Content-Type", "application/json")
	tamperReq.Header.Set("Authorization", "Bearer "+member1Token)
	tamperRec := httptest.NewRecorder()
	engine.ServeHTTP(tamperRec, tamperReq)
	if tamperRec.Code != http.StatusConflict {
		t.Fatalf("expected HTTP 409 on tampered submit, got http=%d body=%s", tamperRec.Code, tamperRec.Body.String())
	}

	// 2. 游客订单：校验 no-store / no-referrer 头、错误密码 404、合法提交 200
	guestOrder, err := c.OrderService.CreateGuestOrder(orderapp.CreateGuestOrderInput{
		Email:         "guest@example.com",
		OrderPassword: "guest-secret",
		Items:         []orderapp.CreateOrderItem{{ProductID: prod.ID, SKUID: sku.ID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("create guest order: %v", err)
	}
	markOrderPaidForHTTPTest(t, c, guestOrder)

	guestPayload := fmt.Sprintf(`{"manual_form_data":{"%d":{"target_account_email":"guest@example.com"}}}`, prod.ID)
	badGuestReq := httptest.NewRequest(http.MethodPost, "/api/v1/guest/orders/"+guestOrder.OrderNo+"/manual-form", strings.NewReader(guestPayload))
	badGuestReq.Header.Set("Content-Type", "application/json")
	badGuestReq.Header.Set("Authorization", makeGuestAuthHeader("guest@example.com", "wrong-pass"))
	badGuestRec := httptest.NewRecorder()
	engine.ServeHTTP(badGuestRec, badGuestReq)
	var badGuestBody struct {
		StatusCode int `json:"status_code"`
	}
	_ = json.Unmarshal(badGuestRec.Body.Bytes(), &badGuestBody)
	if badGuestBody.StatusCode != 404 {
		t.Fatalf("expected 404 for wrong guest password, got http=%d body=%s", badGuestRec.Code, badGuestRec.Body.String())
	}
	if badGuestRec.Header().Get("Cache-Control") != "no-store" || badGuestRec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing guest privacy headers: cache=%q referrer=%q", badGuestRec.Header().Get("Cache-Control"), badGuestRec.Header().Get("Referrer-Policy"))
	}

	okGuestReq := httptest.NewRequest(http.MethodPost, "/api/v1/guest/orders/"+guestOrder.OrderNo+"/manual-form", strings.NewReader(guestPayload))
	okGuestReq.Header.Set("Content-Type", "application/json")
	okGuestReq.Header.Set("Authorization", makeGuestAuthHeader("guest@example.com", "guest-secret"))
	okGuestRec := httptest.NewRecorder()
	engine.ServeHTTP(okGuestRec, okGuestReq)
	if okGuestRec.Code != http.StatusOK {
		t.Fatalf("guest submit http=%d body=%s", okGuestRec.Code, okGuestRec.Body.String())
	}
	if okGuestRec.Header().Get("Cache-Control") != "no-store" || okGuestRec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing guest privacy headers on success")
	}

	// 3. 后台管理员路由：support 角色可代补提交 200
	supportAdmin := &adminauthdomain.Admin{Username: "support_agent", PasswordHash: "x", IsSuper: false}
	if err := gormdb.DB.Create(supportAdmin).Error; err != nil {
		t.Fatalf("create support admin: %v", err)
	}
	if err := c.AuthzService.SetAdminRoles(supportAdmin.ID, []string{"support"}); err != nil {
		t.Fatalf("assign support role: %v", err)
	}
	adminOrder, err := c.OrderService.CreateGuestOrder(orderapp.CreateGuestOrderInput{
		Email:         "need-help@example.com",
		OrderPassword: "password123",
		Items:         []orderapp.CreateOrderItem{{ProductID: prod.ID, SKUID: sku.ID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("create admin test order: %v", err)
	}
	markOrderPaidForHTTPTest(t, c, adminOrder)

	adminToken := makeAdminJWT(t, cfg.JWT.SecretKey, supportAdmin.ID, supportAdmin.Username, false)
	adminBody := fmt.Sprintf(`{"manual_form_data":{"%d":{"target_account_email":"need-help@example.com"}},"reason":"客服协助代填"}`, prod.ID)
	adminReq := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/admin/orders/%d/manual-form", adminOrder.ID), strings.NewReader(adminBody))
	adminReq.Header.Set("Content-Type", "application/json")
	adminReq.Header.Set("Authorization", "Bearer "+adminToken)
	adminRec := httptest.NewRecorder()
	engine.ServeHTTP(adminRec, adminReq)
	if adminRec.Code != http.StatusOK {
		t.Fatalf("admin support submit http=%d body=%s", adminRec.Code, adminRec.Body.String())
	}
	var adminResp struct {
		StatusCode int `json:"status_code"`
		Data       struct {
			Status string `json:"status"`
		} `json:"data"`
	}
	_ = json.Unmarshal(adminRec.Body.Bytes(), &adminResp)
	if adminResp.StatusCode != 0 || adminResp.Data.Status != constants.OrderStatusFulfilling {
		t.Fatalf("unexpected admin submit resp: %+v", adminResp)
	}
}

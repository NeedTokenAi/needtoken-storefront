package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dujiao-next/internal/constants"
	captcha "github.com/dujiao-next/internal/modules/captcha/contract"
	captchahttp "github.com/dujiao-next/internal/modules/captcha/transport/http"
	redemptioncontract "github.com/dujiao-next/internal/modules/redemption/contract"
	redemptionhttp "github.com/dujiao-next/internal/modules/redemption/transport/http"

	"github.com/gin-gonic/gin"
)

type stubPublicService struct {
	previewFn func(rawCode string, viewerUserID uint) (*redemptioncontract.PreviewResult, error)
	redeemFn  func(ctx context.Context, input redemptioncontract.RedeemInput) (*redemptioncontract.RedeemResult, error)
	lookupFn  func(rawCodes []string) (*redemptioncontract.LookupResult, error)
}

func (s *stubPublicService) Preview(rawCode string, viewerUserID uint) (*redemptioncontract.PreviewResult, error) {
	return s.previewFn(rawCode, viewerUserID)
}

func (s *stubPublicService) Redeem(ctx context.Context, input redemptioncontract.RedeemInput) (*redemptioncontract.RedeemResult, error) {
	return s.redeemFn(ctx, input)
}

func (s *stubPublicService) Lookup(rawCodes []string) (*redemptioncontract.LookupResult, error) {
	return s.lookupFn(rawCodes)
}

type stubCaptcha struct {
	err       error
	lastScene string
}

func (s *stubCaptcha) Verify(scene string, _ captchahttp.CaptchaPayloadRequest, _ string) error {
	s.lastScene = scene
	return s.err
}

func TestPublicRedemptionHandlers(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var capturedUserID uint
	svc := &stubPublicService{
		previewFn: func(rawCode string, viewerUserID uint) (*redemptioncontract.PreviewResult, error) {
			capturedUserID = viewerUserID
			if rawCode == "NTGC-1111-2222-3333" {
				return nil, redemptioncontract.ErrCodeIsGiftCard
			}
			if rawCode == "UNKNOWN" {
				return nil, redemptioncontract.ErrInvalidOrUnavailable
			}
			return &redemptioncontract.PreviewResult{
				Status:     "unused",
				CodeMasked: "NTCD-8F2K-****-9Q4P",
			}, nil
		},
		redeemFn: func(_ context.Context, input redemptioncontract.RedeemInput) (*redemptioncontract.RedeemResult, error) {
			capturedUserID = input.UserID
			if input.Code == "LOGIN-ONLY" && input.UserID == 0 {
				return nil, redemptioncontract.ErrLoginRequired
			}
			return &redemptioncontract.RedeemResult{
				OrderNo:               "DJ20261214000001",
				OrderKind:             redemptioncontract.OrderKindRecharge,
				RequiresAuthorization: true,
				AuthorizationPlatform: "openai",
				NextPath:              "/guest/orders/DJ20261214000001",
			}, nil
		},
		lookupFn: func(rawCodes []string) (*redemptioncontract.LookupResult, error) {
			if len(rawCodes) > redemptioncontract.MaxLookupCodes {
				return nil, redemptioncontract.ErrLookupLimitExceeded
			}
			return &redemptioncontract.LookupResult{
				Items:   []redemptioncontract.LookupItem{{CodeMasked: "NTCD-8F2K-****-9Q4P", Status: "unused"}},
				Summary: redemptioncontract.LookupSummary{Total: 1, Unused: 1},
			}, nil
		},
	}
	capStub := &stubCaptcha{}
	handler := redemptionhttp.NewPublicHandler(svc, capStub)
	engine := gin.New()
	optionalAuth := func(c *gin.Context) {
		if c.GetHeader("X-Test-User") == "42" {
			c.Set("user_id", uint(42))
		}
		c.Next()
	}
	redemptionhttp.RegisterPublicRoutes(engine.Group("/api/v1/public"), handler, optionalAuth, nil, nil, nil)

	post := func(path string, body any, headers map[string]string) (int, map[string]any, http.Header) {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out, rec.Header()
	}

	// 1. Preview NTGC -> code_is_gift_card + no-store
	_, resp, hdr := post("/api/v1/public/redemptions/preview", map[string]any{"code": "NTGC-1111-2222-3333"}, nil)
	if hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control=no-store, got %q", hdr.Get("Cache-Control"))
	}
	dataMap, _ := resp["data"].(map[string]any)
	if dataMap["error_code"] != "code_is_gift_card" {
		t.Fatalf("expected code_is_gift_card, got %+v", resp)
	}

	// 2. Preview unknown -> redemption_invalid_or_unavailable
	_, resp, _ = post("/api/v1/public/redemptions/preview", map[string]any{"code": "UNKNOWN"}, nil)
	dataMap, _ = resp["data"].(map[string]any)
	if dataMap["error_code"] != "redemption_invalid_or_unavailable" {
		t.Fatalf("expected redemption_invalid_or_unavailable, got %+v", resp)
	}

	// 3. Preview with optional authenticated user
	_, resp, _ = post("/api/v1/public/redemptions/preview", map[string]any{"code": "NTCD-8F2K-7M3X-9Q4P"}, map[string]string{"X-Test-User": "42"})
	if resp["status_code"] != float64(0) || capturedUserID != 42 {
		t.Fatalf("expected authenticated preview userID=42, got resp=%+v userID=%d", resp, capturedUserID)
	}

	// 4. Redeem captcha enforcement with redemption_redeem scene
	capStub.err = captcha.ErrRequired
	_, resp, _ = post("/api/v1/public/redemptions/redeem", map[string]any{"code": "NTCD-8F2K-7M3X-9Q4P"}, nil)
	dataMap, _ = resp["data"].(map[string]any)
	if capStub.lastScene != constants.CaptchaSceneRedemptionRedeem || dataMap["error_code"] != "captcha_required" {
		t.Fatalf("expected captcha_required on scene redemption_redeem, got scene=%q resp=%+v", capStub.lastScene, resp)
	}

	// 5. Redeem login-only rejected with 403 (never 401)
	capStub.err = nil
	_, resp, _ = post("/api/v1/public/redemptions/redeem", map[string]any{"code": "LOGIN-ONLY"}, nil)
	dataMap, _ = resp["data"].(map[string]any)
	if resp["status_code"] != float64(403) || dataMap["error_code"] != "redemption_login_required" {
		t.Fatalf("expected 403 redemption_login_required, got %+v", resp)
	}

	// 6. Lookup success
	_, resp, _ = post("/api/v1/public/redemptions/lookup", map[string]any{"codes": []string{"NTCD-8F2K-7M3X-9Q4P"}}, nil)
	if resp["status_code"] != float64(0) {
		t.Fatalf("expected lookup success, got %+v", resp)
	}
}

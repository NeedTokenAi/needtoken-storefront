package fulfillmentterms

import "testing"

func baseTerms(platform, route, plan, period string) Terms {
	return Terms{
		Version:       1,
		Platform:      platform,
		Route:         route,
		RouteVersion:  1,
		Plan:          plan,
		Period:        period,
		RenewalPolicy: "single_cycle",
		BudgetMinor:   "2000",
		Currency:      "USD",
	}
}

func TestSupportsAuthorizationOpenAIPlansAndRoutes(t *testing.T) {
	plans := []string{
		"plus-monthly",
		"pro-monthly",
		"pro-5x-monthly",
		"pro-20x-monthly",
		"go-monthly",
		"pro-25x-monthly",
		"team-monthly",
	}
	for _, route := range []string{"web_card", "policy_routed", "third_party_topup"} {
		for _, plan := range plans {
			if !baseTerms("openai", route, plan, "month").SupportsAuthorization() {
				t.Fatalf("expected openai %s %s to support authorization", route, plan)
			}
		}
	}
	for _, bad := range []Terms{
		baseTerms("openai", "web_card", "go-monthly", "year"),
		baseTerms("openai", "xai_web", "plus-monthly", "month"),
		baseTerms("openai", "apple_iap", "plus-monthly", "month"),
		baseTerms("openai", "policy_routed", "enterprise-monthly", "month"),
		baseTerms("openai", "policy_routed", "plus-yearly", "year"),
	} {
		if bad.SupportsAuthorization() {
			t.Fatalf("expected invalid openai terms to be rejected: %+v", bad)
		}
	}
}

func TestSupportsAuthorizationGrokPlansAndAnnualVariants(t *testing.T) {
	tiers := []string{"plus", "premium", "supergrok", "supergrok-heavy", "ultra"}
	for _, route := range []string{"policy_routed", "third_party_topup", "xai_web"} {
		for _, tier := range tiers {
			if !baseTerms("xai", route, tier+"-monthly", "month").SupportsAuthorization() {
				t.Fatalf("expected xai %s %s-monthly to support authorization", route, tier)
			}
			for _, suffix := range []string{"-yearly", "-annual"} {
				for _, period := range []string{"year", "month"} {
					if !baseTerms("xai", route, tier+suffix, period).SupportsAuthorization() {
						t.Fatalf("expected xai %s %s%s (period=%s) to support authorization", route, tier, suffix, period)
					}
				}
			}
		}
	}
	for _, bad := range []Terms{
		baseTerms("xai", "web_card", "supergrok-monthly", "month"),
		baseTerms("xai", "policy_routed", "supergrok-monthly", "year"),
		baseTerms("xai", "policy_routed", "supergrok-yearly", "day"),
		baseTerms("xai", "policy_routed", "unknown-monthly", "month"),
		baseTerms("claude", "policy_routed", "pro-monthly", "month"),
		baseTerms("gemini", "policy_routed", "plus-monthly", "month"),
		baseTerms("cursor", "policy_routed", "pro-monthly", "month"),
	} {
		if bad.SupportsAuthorization() {
			t.Fatalf("expected unsupported terms to be rejected: %+v", bad)
		}
	}
}

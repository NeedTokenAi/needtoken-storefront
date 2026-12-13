// Package fulfillmentterms contains the Glue rules shared by catalog, checkout and payment.
package fulfillmentterms

import (
	"regexp"
	"strings"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

// SingleUnitKind handles both exact catalog JSON and persisted order snapshots.
func SingleUnitKind(contract any) string {
	var fields map[string]any
	switch value := contract.(type) {
	case jsonmap.ExactJSON:
		fields = value
	case jsonmap.JSON:
		fields = value
	case map[string]any:
		fields = value
	}
	kind, _ := fields["kind"].(string)
	switch kind {
	case "asset", "recharge":
		return kind
	}
	return ""
}

type Terms struct {
	Version       int    `json:"version"`
	Platform      string `json:"platform"`
	Route         string `json:"route"`
	RouteVersion  int    `json:"route_version"`
	Plan          string `json:"plan"`
	Period        string `json:"period"`
	RenewalPolicy string `json:"renewal_policy"`
	BudgetMinor   string `json:"budget_minor"`
	Currency      string `json:"currency"`
}

var positiveMinor = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

func isAllowedOpenAIPlan(plan, period string) bool {
	if period != "month" {
		return false
	}
	switch plan {
	case "plus-monthly", "pro-monthly", "pro-5x-monthly", "pro-20x-monthly",
		"go-monthly", "pro-25x-monthly", "team-monthly":
		return true
	default:
		return false
	}
}

func isAllowedGrokPlan(plan, period string) bool {
	var tier string
	switch {
	case strings.HasSuffix(plan, "-monthly"):
		if period != "month" {
			return false
		}
		tier = strings.TrimSuffix(plan, "-monthly")
	case strings.HasSuffix(plan, "-yearly"):
		if period != "year" && period != "month" {
			return false
		}
		tier = strings.TrimSuffix(plan, "-yearly")
	case strings.HasSuffix(plan, "-annual"):
		if period != "year" && period != "month" {
			return false
		}
		tier = strings.TrimSuffix(plan, "-annual")
	default:
		return false
	}
	switch tier {
	case "plus", "premium", "supergrok", "supergrok-heavy", "ultra":
		return true
	default:
		return false
	}
}

func isAllowedGeminiPlan(plan, period string) bool {
	switch plan {
	case "upgrade-annual", "upgrade-ultra":
		return period == "month" || period == "year"
	}
	var tier string
	switch {
	case strings.HasSuffix(plan, "-monthly"):
		if period != "month" {
			return false
		}
		tier = strings.TrimSuffix(plan, "-monthly")
	case strings.HasSuffix(plan, "-yearly"):
		if period != "year" && period != "month" {
			return false
		}
		tier = strings.TrimSuffix(plan, "-yearly")
	case strings.HasSuffix(plan, "-annual"):
		if period != "year" && period != "month" {
			return false
		}
		tier = strings.TrimSuffix(plan, "-annual")
	default:
		return false
	}
	switch tier {
	case "plus", "pro", "ultra", "ultra-5x", "ultra-20x":
		return true
	default:
		return false
	}
}

// SupportsAuthorization lists the subscription offers that may open the
// buyer-credential authorization flow when Glue declares an authoritative
// matching authorization platform.
func (t Terms) SupportsAuthorization() bool {
	if t.Version != 1 || t.RouteVersion != 1 || t.RenewalPolicy != "single_cycle" ||
		!positiveMinor.MatchString(t.BudgetMinor) || !currencyCode.MatchString(t.Currency) {
		return false
	}
	switch t.Platform {
	case "openai":
		switch t.Route {
		case "web_card", "policy_routed", "third_party_topup":
			return isAllowedOpenAIPlan(t.Plan, t.Period)
		default:
			return false
		}
	case "xai":
		switch t.Route {
		case "policy_routed", "third_party_topup", "xai_web":
			return isAllowedGrokPlan(t.Plan, t.Period)
		default:
			return false
		}
	case "gemini":
		switch t.Route {
		case "policy_routed", "third_party_topup", "gemini_web":
			return isAllowedGeminiPlan(t.Plan, t.Period)
		default:
			return false
		}
	default:
		return false
	}
}

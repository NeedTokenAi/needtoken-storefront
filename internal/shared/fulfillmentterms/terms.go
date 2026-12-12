// Package fulfillmentterms contains the Glue rules shared by catalog, checkout and payment.
package fulfillmentterms

import (
	"regexp"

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

func isAllowedSubscriptionPlan(plan string) bool {
	switch plan {
	case "plus-monthly", "pro-monthly", "pro-5x-monthly", "pro-20x-monthly":
		return true
	default:
		return false
	}
}

// SupportsAuthorization is deliberately narrower than the external top-up catalog.
func (t Terms) SupportsAuthorization() bool {
	return t.Version == 1 && t.Platform == "openai" && (t.Route == "web_card" || t.Route == "policy_routed") &&
		t.RouteVersion == 1 && isAllowedSubscriptionPlan(t.Plan) && t.Period == "month" &&
		t.RenewalPolicy == "single_cycle" && positiveMinor.MatchString(t.BudgetMinor) && currencyCode.MatchString(t.Currency)
}

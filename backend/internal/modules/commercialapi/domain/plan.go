// Package domain holds pure business rules for the Abastevo Commercial Data API.
package domain

import (
	"errors"
	"time"
)

const (
	PlanDeveloper = "developer"
	PlanStarter   = "starter"
	PlanBusiness  = "business"
	PlanScale     = "scale"

	ANPAttribution = "Fonte: ANP"
	BillingScope   = "commercial_api"
)

// Monthly calls that one 200 answer consumes (BR-API-007).
const (
	CostFree        int64 = 0
	CostQuery       int64 = 1
	CostCalculation int64 = 5
)

var (
	ErrUnknownPlan = errors.New("commercialapi: unknown plan")
)

// Plan defines immutable entitlement ceilings for one Abastevo API tier.
type Plan struct {
	Code               string `json:"code"`
	DisplayName        string `json:"display_name"`
	MonthlyCalls       int64  `json:"monthly_calls"`
	PriceCentavos      int64  `json:"price_centavos"`
	RateLimitPerMin    int    `json:"rate_limit_per_min"`
	Burst              int    `json:"burst"`
	HistoryMonths      *int   `json:"history_months"`
	HistoryWeeks       *int   `json:"history_weeks"`
	MaxActiveKeys      int    `json:"max_active_keys"`
	IPAllowlistEnabled bool   `json:"ip_allowlist_enabled"`
}

func intPtr(v int) *int { return &v }

var defaultPlans = []Plan{
	{
		Code: PlanDeveloper, DisplayName: "Desenvolvedor",
		MonthlyCalls: 1000, PriceCentavos: 0,
		RateLimitPerMin: 10, Burst: 5,
		HistoryWeeks: intPtr(4), MaxActiveKeys: 2, IPAllowlistEnabled: false,
	},
	{
		Code: PlanStarter, DisplayName: "Starter",
		MonthlyCalls: 25000, PriceCentavos: 9990,
		RateLimitPerMin: 60, Burst: 15,
		HistoryMonths: intPtr(6), MaxActiveKeys: 5, IPAllowlistEnabled: false,
	},
	{
		Code: PlanBusiness, DisplayName: "Business",
		MonthlyCalls: 150000, PriceCentavos: 29990,
		RateLimitPerMin: 300, Burst: 60,
		HistoryMonths: intPtr(24), MaxActiveKeys: 15, IPAllowlistEnabled: true,
	},
	{
		Code: PlanScale, DisplayName: "Scale",
		MonthlyCalls: 1000000, PriceCentavos: 99990,
		RateLimitPerMin: 1200, Burst: 200,
		MaxActiveKeys: 50, IPAllowlistEnabled: true,
	},
}

// Catalog returns a copy of the canonical four-plan Abastevo API catalog.
func Catalog() []Plan {
	out := make([]Plan, len(defaultPlans))
	for i, p := range defaultPlans {
		if p.HistoryMonths != nil {
			p.HistoryMonths = intPtr(*p.HistoryMonths)
		}
		if p.HistoryWeeks != nil {
			p.HistoryWeeks = intPtr(*p.HistoryWeeks)
		}
		out[i] = p
	}
	return out
}

// LookupPlan returns the plan definition by code.
func LookupPlan(code string) (Plan, error) {
	for _, p := range Catalog() {
		if p.Code == code {
			return p, nil
		}
	}
	return Plan{}, ErrUnknownPlan
}

// IsPaidPlan reports whether code corresponds to a Stripe-billed subscription tier.
func IsPaidPlan(code string) bool {
	return code == PlanStarter || code == PlanBusiness || code == PlanScale
}

// HistoryFloor returns the earliest YYYY-MM-DD survey date readable by the plan,
// or "" when the plan has full available history (Scale).
func (p Plan) HistoryFloor(now time.Time) string {
	utc := now.UTC()
	day := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	if p.HistoryWeeks != nil {
		return day.AddDate(0, 0, -7*(*p.HistoryWeeks)).Format("2006-01-02")
	}
	if p.HistoryMonths != nil {
		return day.AddDate(0, -(*p.HistoryMonths), 0).Format("2006-01-02")
	}
	return ""
}

// NextMonthTerm returns the canonical UTC monthly billing window starting at now's
// UTC month boundary (e.g., 2026-12-01T00:00:00Z .. 2027-01-01T00:00:00Z).
func NextMonthTerm(now time.Time) (time.Time, time.Time) {
	u := now.UTC()
	start := time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
	return start, start.AddDate(0, 1, 0)
}

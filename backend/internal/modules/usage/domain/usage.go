// Package domain holds the usage funnel rules (B-BR-USAGE-01…05): a fixed
// table of requests the API already answers, counted per Brasília day with
// nothing else from the request.
package domain

import (
	"net/http"
	"time"
)

// Step is one funnel step of the fixed table (B-BR-USAGE-02).
type Step string

const (
	PriceReads            Step = "price_reads"
	PremiumStatusChecks   Step = "premium_status_checks"
	PremiumCatalogReads   Step = "premium_catalog_reads"
	PurchaseVerifications Step = "purchase_verifications"
)

// Steps lists every step in report order.
var Steps = []Step{PriceReads, PremiumStatusChecks, PremiumCatalogReads, PurchaseVerifications}

// Valid reports whether step is in the fixed table.
func (s Step) Valid() bool {
	for _, step := range Steps {
		if s == step {
			return true
		}
	}
	return s.overview()
}

type request struct{ method, route string }

var table = map[request]Step{
	{http.MethodGet, "/v1/stations/nearby"}:                       PriceReads,
	{http.MethodGet, "/v1/stations/{station_id}"}:                 PriceReads,
	{http.MethodGet, "/v1/stations/{station_id}/prices"}:          PriceReads,
	{http.MethodGet, "/v1/stations/{station_id}/official-prices"}: PriceReads,
	{http.MethodGet, "/v1/prices/ranking"}:                        PriceReads,
	{http.MethodGet, "/v1/public/fuel-prices"}:                    PriceReads,
	{http.MethodPost, "/v1/premium/status"}:                       PremiumStatusChecks,
	{http.MethodGet, "/v1/premium/catalog"}:                       PremiumCatalogReads,
	{http.MethodPost, "/v1/premium/purchases/verify"}:             PurchaseVerifications,
}

// StepFor returns the step a served request counts toward: a listed method
// and chi route template with a 2xx answer.
func StepFor(method, route string, status int) (Step, bool) {
	if status < 200 || status > 299 {
		return "", false
	}
	step, ok := table[request{method, route}]
	return step, ok
}

// Brasilia is UTC−3; Brazil has had no daylight saving time since 2019.
var Brasilia = time.FixedZone("BRT", -3*60*60)

const (
	dayLayout = "2006-01-02"
	// RetentionDays bounds how long a daily row is kept (B-BR-USAGE-03).
	RetentionDays = 400
	// DefaultReportDays and MaxReportDays bound the admin report window.
	DefaultReportDays = 30
	MaxReportDays     = 400
)

// Day is the Brasília calendar day of t as YYYY-MM-DD.
func Day(t time.Time) string { return t.In(Brasilia).Format(dayLayout) }

// AddDays moves a YYYY-MM-DD day by n calendar days.
func AddDays(day string, n int) string {
	t, err := time.ParseInLocation(dayLayout, day, Brasilia)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, n).Format(dayLayout)
}

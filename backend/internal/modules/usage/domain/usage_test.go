package domain

import (
	"net/http"
	"testing"
	"time"
)

func TestStepForCountsOnlyTheListedSuccessfulRequests(t *testing.T) {
	cases := []struct {
		method, route string
		status        int
		want          Step
		ok            bool
	}{
		{http.MethodGet, "/v1/stations/nearby", 200, PriceReads, true},
		{http.MethodGet, "/v1/stations/{station_id}", 200, PriceReads, true},
		{http.MethodGet, "/v1/stations/{station_id}/prices", 204, PriceReads, true},
		{http.MethodGet, "/v1/stations/{station_id}/official-prices", 200, PriceReads, true},
		{http.MethodGet, "/v1/prices/ranking", 200, PriceReads, true},
		{http.MethodGet, "/v1/public/fuel-prices", 200, PriceReads, true},
		{http.MethodGet, "/v1/public/fuel-prices", 400, "", false},
		{http.MethodPost, "/v1/premium/status", 200, PremiumStatusChecks, true},
		{http.MethodGet, "/v1/premium/catalog", 200, PremiumCatalogReads, true},
		{http.MethodPost, "/v1/premium/purchases/verify", 200, PurchaseVerifications, true},
		{http.MethodGet, "/v1/premium/status", 200, "", false},
		{http.MethodPost, "/v1/stations/nearby", 200, "", false},
		{http.MethodGet, "/v1/stations/nearby", 304, "", false},
		{http.MethodGet, "/v1/stations/nearby", 400, "", false},
		{http.MethodPost, "/v1/premium/purchases/verify", 503, "", false},
		{http.MethodGet, "/v1/stations/{station_id}/profile", 200, "", false},
		{http.MethodGet, "unmatched", 200, "", false},
		{http.MethodGet, "", 200, "", false},
	}
	for _, c := range cases {
		got, ok := StepFor(c.method, c.route, c.status)
		if got != c.want || ok != c.ok {
			t.Errorf("StepFor(%s %s %d) = %q, %t; want %q, %t", c.method, c.route, c.status, got, ok, c.want, c.ok)
		}
	}
	if len(Steps) != 4 {
		t.Fatalf("steps = %v", Steps)
	}
	for _, step := range Steps {
		if !step.Valid() {
			t.Errorf("%q is not valid", step)
		}
	}
	if Step("app_opens").Valid() {
		t.Error("a step outside the table is valid")
	}
}

func TestDayIsTheBrasiliaCalendarDay(t *testing.T) {
	for at, want := range map[string]string{
		"2026-12-18T02:59:59Z": "2026-12-17",
		"2026-12-18T03:00:00Z": "2026-12-18",
		"2026-12-31T23:30:00Z": "2026-12-31",
		"2027-01-01T03:00:00Z": "2027-01-01",
	} {
		instant, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		if got := Day(instant); got != want {
			t.Errorf("Day(%s) = %s, want %s", at, got, want)
		}
	}
	if got := AddDays("2026-03-01", -1); got != "2026-02-28" {
		t.Errorf("AddDays = %s", got)
	}
}

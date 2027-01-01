package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
)

// A fleet is a calculation on aggregate inputs. Even an authorized chat
// receives neither an approval identifier nor a downloadable report.
func TestFleetBudgetNeedsOwnerReviewAndKeepsItsSurvey(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(1800000000, 0)
	owner := app.Proof{Owner: "owner", Family: "family", Expires: now.Unix() + 600}
	ledger := app.New(func() time.Time { return now }, func(_ context.Context, p app.Proof) bool { return p == owner })
	if !ledger.Open("page", owner) {
		t.Fatal("open")
	}
	var audit bytes.Buffer
	price := domain.Quote{State: "SP", Fuel: "DIESEL_S10", Start: "2026-01-04", End: "2026-01-10", Count: 2, Numerator: 10001, Denominator: 2}
	calls := 0
	s := server{ledger: ledger, Config: Config{Origin: "https://service.invalid", Audit: slog.New(slog.NewJSONHandler(&audit, nil)), Price: func(context.Context, domain.Query) (domain.Quote, error) { calls++; return price, nil }}}
	const tool = "prepare_fleet_budget"
	requestID := 0
	call := func(token string, args object) object {
		t.Helper()
		requestID++
		body, err := json.Marshal(object{"jsonrpc": "2.0", "id": requestID, "method": "tools/call", "params": object{"name": tool, "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Mcp-Protocol-Version", protocol)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.mcp(w, r)
		var reply object
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
			t.Fatal("bad MCP reply")
		}
		return reply
	}
	plan := object{"state": "SP", "fuel": "DIESEL_S10", "trip_km": 120, "trips_per_month": 900, "km_per_litre_tenths": 30}
	if reply, _ := call(connectForTools(t, ledger, owner, false), plan)["result"].(object); reply["isError"] != true || reply["structuredContent"] != nil {
		t.Fatal("read-only connection must receive a scope challenge")
	}
	token := connectForTools(t, ledger, owner, true)
	for k, v := range map[string]any{"trip_km": 0, "trips_per_month": 1.5, "km_per_litre_tenths": 1001, "litres": 1, "driver": "unknown", "organization_id": "unknown", "confirm": true} {
		previous, exists := plan[k]
		plan[k] = v
		if call(token, plan)["error"] == nil {
			t.Errorf("accepted %s", k)
		}
		if exists {
			plan[k] = previous
		} else {
			delete(plan, k)
		}
	}
	if calls != 0 {
		t.Fatal("invalid request reached survey")
	}
	price.State = "RJ"
	if failed, _ := call(token, plan)["result"].(object); failed["isError"] != true {
		t.Fatal("wrong survey")
	}
	price.State = "SP"
	result := call(token, plan)["result"].(object)
	content := result["structuredContent"].(object)
	fleet := content["fleet"].(object)
	if content["status"] != "pending_confirmation" || content["review_url"] != "https://service.invalid/conectar/#budgets" || content["csv"] != nil || content["id"] != nil || content["litres"] != nil || content["monthly_brl_cents"] != float64(18001800) || content["monthly_brl"] != "180018.00" || content["fuel_only"] != true || fleet["monthly_km"] != float64(108000) || fleet["monthly_litres"] != "36000.000" {
		t.Fatal("incomplete fuel preview")
	}
	var review string
	for _, c := range ledger.List(ctx, owner) {
		if c.Pending != nil {
			review = c.Pending.ID
		}
	}
	receipt := content["receipt"].(string)
	if review == "" || review == receipt {
		t.Fatal("receipt must not be an approval")
	}
	if _, ok := ledger.Resolve(ctx, owner, receipt, true); ok {
		t.Fatal("receipt approved a file")
	}
	other := owner
	other.Owner = "other"
	if _, ok := ledger.Resolve(ctx, other, review, true); ok {
		t.Fatal("wrong owner")
	}
	price.Numerator = 12000
	b, ok := ledger.Resolve(ctx, owner, review, true)
	if !ok || !strings.Contains(report(b), "ANP_WEEKLY;2026-01-04;2026-01-10;SP;DIESEL_S10;2;10001;2;36000;18001800;120;900;30;108000;36000;1\n") {
		t.Fatal("wrong frozen CSV")
	}
	if _, ok := ledger.Resolve(ctx, owner, review, true); ok {
		t.Fatal("second approval")
	}
	price.Numerator = 10001
	if duplicate, _ := call(token, plan)["result"].(object); duplicate["isError"] != true {
		t.Fatal("identical budget replay")
	}
	for _, private := range []string{token, receipt, review, "DIESEL_S10", "trips_per_month", "18001800"} {
		if strings.Contains(audit.String(), private) {
			t.Fatal("private audit data")
		}
	}
}

// The file must open right in a Portuguese spreadsheet, where a dot separates
// thousands, and a whole volume must also open right in an English one.
func TestFleetReportWritesTheVolumeForASpreadsheet(t *testing.T) {
	price := domain.Quote{State: "SP", Fuel: "DIESEL_S10", Start: "2026-01-04", End: "2026-01-10", Count: 2, Numerator: 10001, Denominator: 2}
	for _, tc := range []struct {
		plan        domain.FleetPlan
		tool, sheet string
	}{
		{domain.FleetPlan{TripKM: 120, TripsPerMonth: 900, KMPerLitreTenths: 30}, "36000.000", "36000"},
		{domain.FleetPlan{TripKM: 100, TripsPerMonth: 200, KMPerLitreTenths: 30}, "6666.667", "6666,667"},
		{domain.FleetPlan{TripKM: 1, TripsPerMonth: 1, KMPerLitreTenths: 999}, "0.010", "0,010"},
		{domain.FleetPlan{TripKM: 999, TripsPerMonth: 1, KMPerLitreTenths: 998}, "10.010", "10,010"},
		{domain.FleetPlan{TripKM: domain.MaxTripKM, TripsPerMonth: domain.MaxTripsPerMonth, KMPerLitreTenths: domain.MinEconomyTenths}, "20000000000.000", "20000000000"},
	} {
		b, err := price.FleetBudget(tc.plan)
		if err != nil || b.Fleet.MonthlyLitres != tc.tool {
			t.Fatalf("%+v: tool volume %q, %v", tc.plan, b.Fleet.MonthlyLitres, err)
		}
		if row := strings.Split(strings.Split(report(b), "\n")[1], ";"); len(row) != 16 || row[8] != tc.sheet {
			t.Errorf("%+v: file volume %q, want %q", tc.plan, row[8], tc.sheet)
		}
	}
	single, err := price.Budget(80)
	if err != nil {
		t.Fatal(err)
	}
	if row := strings.Split(strings.Split(report(single), "\n")[1], ";"); len(row) != 10 || row[8] != "80" {
		t.Errorf("single volume row %q", row)
	}
}

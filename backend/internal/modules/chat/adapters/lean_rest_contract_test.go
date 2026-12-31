package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/chat/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-CHAT-13: the estimate of a fleet and the volume in the file of the owner.
func TestLeanContractFleetBudget(t *testing.T) {
	type in struct {
		Num, Den, Count, Trip, Trips, Economy int64
		Week                                  bool
	}
	type out struct {
		KM        int64  `json:"km"`
		LitresNum int64  `json:"litresNum"`
		LitresDen int64  `json:"litresDen"`
		Sheet     string `json:"sheet"`
		Cents     int64  `json:"cents"`
	}
	leancontract.Replay(t, "rest/fleet-budget", func(c in) *out {
		end := "2026-01-10"
		if !c.Week {
			end = "2026-01-09"
		}
		q := domain.Quote{State: "SP", Fuel: "DIESEL_S10", Start: "2026-01-04", End: end, Count: c.Count, Numerator: c.Num, Denominator: c.Den}
		plan := domain.FleetPlan{TripKM: c.Trip, TripsPerMonth: c.Trips, KMPerLitreTenths: c.Economy}
		b, err := q.FleetBudget(plan)
		if err != nil {
			return nil
		}
		// The inputs, the survey and the total stay together.
		if b.Quote != q || b.Fleet.FleetPlan != plan || b.Litres != 0 {
			t.Fatalf("the budget changed what was asked: %+v", b)
		}
		row := strings.Split(strings.Split(report(b), "\n")[1], ";")
		return &out{b.Fleet.MonthlyKM, b.Fleet.LitresNumerator, b.Fleet.LitresDenominator, row[8], b.Cents}
	})
}

// B-BR-CHAT-15: the calls of one connection and what then waits for its owner.
func TestLeanContractChatScope(t *testing.T) {
	type in struct {
		Prepare bool
		Calls   [][2]any
	}
	type out struct {
		Replies []string `json:"replies"`
		Waiting bool     `json:"waiting"`
	}
	leancontract.Replay(t, "rest/chat-scope", func(c in) out {
		now := time.Unix(1800000000, 0)
		owner := app.Proof{Owner: "owner", Family: "family", Expires: now.Unix() + 600}
		ledger := app.New(func() time.Time { return now }, func(_ context.Context, p app.Proof) bool { return p == owner })
		if !ledger.Open("page", owner) {
			t.Fatal("open")
		}
		s := server{ledger: ledger, Config: Config{Origin: "https://service.invalid", Audit: slog.New(slog.DiscardHandler),
			Price: func(_ context.Context, q domain.Query) (domain.Quote, error) {
				return domain.Quote{State: q.State, Fuel: q.Fuel, Start: "2026-01-04", End: "2026-01-10", Count: 2, Numerator: 10001, Denominator: 2}, nil
			}}}
		token := connectForTools(t, ledger, owner, c.Prepare)
		id, receipt := 0, strings.Repeat("A", 26)
		rpc := func(method string, params object) object {
			id++
			body, err := json.Marshal(object{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("POST", "/mcp", bytes.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("Mcp-Protocol-Version", protocol)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.mcp(w, r)
			var reply struct{ Result object }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Result == nil {
				t.Fatalf("%s: %d %s", method, w.Code, w.Body)
			}
			return reply.Result
		}
		waiting := func() string {
			for _, connection := range ledger.List(t.Context(), owner) {
				if connection.Pending != nil {
					return connection.Pending.ID
				}
			}
			return ""
		}
		call := func(name string, args object) string {
			result := rpc("tools/call", object{"name": name, "arguments": args})
			if result["isError"] == true {
				if meta, ok := result["_meta"].(map[string]any); ok && strings.Contains(meta["mcp/www_authenticate"].([]any)[0].(string), "insufficient_scope") {
					return "insufficient_scope"
				}
				return "refused"
			}
			content := result["structuredContent"].(map[string]any)
			if got, ok := content["receipt"].(string); ok {
				receipt = got
			}
			if status, ok := content["status"].(string); ok {
				return status
			}
			return "price"
		}
		answer := out{Replies: []string{}}
		for _, one := range c.Calls {
			number, reply := one[1].(float64), ""
			switch one[0] {
			case "tools":
				var names []string
				for _, listed := range rpc("tools/list", object{})["tools"].([]any) {
					names = append(names, listed.(map[string]any)["name"].(string))
				}
				reply = strings.Join(names, ",")
			case "price":
				reply = call(readTool, object{"state": "SP", "fuel": "ETHANOL"})
			case "litres":
				reply = call(budgetTool, object{"state": "SP", "fuel": "ETHANOL", "litres": number})
			case "fleet":
				reply = call(fleetTool, object{"state": "SP", "fuel": "ETHANOL", "trip_km": number, "trips_per_month": 1, "km_per_litre_tenths": 30})
			case "status":
				reply = call(statusTool, object{"receipt": receipt})
			case "approve", "reject":
				if pending := waiting(); pending != "" {
					if _, ok := ledger.Resolve(t.Context(), owner, pending, one[0] == "approve"); !ok {
						t.Fatal("the owner could not decide")
					}
				}
			}
			answer.Replies = append(answer.Replies, reply)
		}
		answer.Waiting = waiting() != ""
		return answer
	})
}

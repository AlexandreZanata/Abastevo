package http

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-CRASH-02. The model is in contracts/lean/Abastevo/Rules/DefenseCrash.lean.
func TestLeanDefenseCrashSubmit(t *testing.T) {
	const good = `{"version":"3.1.96","android":35,"model":"Test-1","screen":"map","frames":["com.anpfuel.Map.open:11"]}`
	type in struct {
		Enabled, JSON, Query, Good, Stored bool
		Size                               int
		Budget                             string
	}
	type out struct {
		Status         int
		Asked, Counted bool
	}
	leancontract.Replay(t, "defense/crash-submit", func(c in) out {
		bodies := []string{good}
		if !c.Good {
			// Three ways to say more than a report may hold.
			bodies = []string{strings.Replace(good, "{", `{"message":"private",`, 1), strings.Replace(good, "map", "map/123", 1), good + "{}"}
		}
		var got out
		for i, body := range bodies {
			store := &fakeCrashes{}
			if !c.Stored {
				store.err = errors.New("synthetic store failure")
			}
			answer := out{}
			h := CrashHandler{Enabled: c.Enabled, Store: store, Spend: func(*http.Request) (time.Duration, error) {
				answer.Asked = true
				if len(store.saved) != 0 {
					t.Error("counted before the budget was asked")
				}
				switch c.Budget {
				case "spent":
					return time.Hour, nil
				case "broken":
					return 0, errors.New("synthetic budget failure")
				}
				return 0, nil
			}}
			target := "/v1/diagnostics/crashes"
			if c.Query {
				target += "?account=1"
			}
			r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, target,
				strings.NewReader(body+strings.Repeat(" ", c.Size-len(body))))
			r.Header.Set("Content-Type", map[bool]string{true: "application/json", false: "text/plain"}[c.JSON])
			w := httptest.NewRecorder()
			h.Submit(w, r)
			answer.Status, answer.Counted = w.Code, len(store.saved) == 1
			if w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%+v answers %q", c, w.Body)
			}
			if i > 0 && answer != got {
				t.Errorf("%+v: %+v and %+v for two bad reports", c, got, answer)
			}
			got = answer
		}
		return got
	})
}

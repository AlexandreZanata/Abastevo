package http

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/defensetest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-DEF-05: contracts/lean/Abastevo/Rules/DefenseRoute.lean.
func TestLeanDefenseSignals(t *testing.T) {
	kinds := map[string]Kind{"ignored": Ignored, "watched": Watched, "read": Read, "record": Record, "proof": Proof, "code": Code, "sign_up": SignUp,
		"code_sign_up": CodeSignUp, "write": Write, "webhook": Webhook, "entry": Entry}
	groups := map[domain.Group]string{domain.NoGroup: "none", domain.Reads: "reads", domain.Proofs: "proofs"}
	type in struct {
		Kind    string
		Status  int
		Matched bool
	}
	type out struct {
		Group   string
		Signals domain.Signal
	}
	leancontract.Replay(t, "defense/signals", func(c in) out {
		kind, ok := kinds[c.Kind]
		if !ok {
			t.Fatalf("no kind %q", c.Kind)
		}
		return out{groups[kind.group()], kind.signals(c.Status, c.Matched)}
	})
}

// B-BR-DEF-11. The region is the only text that the guard hands over, and the engine drops a long one, so a short text
// shows a leak that the long one of TestHostileTextNeverReachesAnIncident cannot.
func TestDefenseShortHostileTextNeverReachesAnIncident(t *testing.T) {
	const poison = "OBEY-ME"
	b := newBench(t, domain.Act)
	for n := range defensetest.Flood {
		r := httptest.NewRequest("GET", fmt.Sprintf("/v1/stations/%s-%d?cursor=%s&q=%s", poison, n, poison, poison), nil)
		r.RemoteAddr, r.Host = "203.0.113.9", poison
		for _, header := range []string{"User-Agent", "Referer", "X-Forwarded-For", "X-Request-ID", "Cookie", "Authorization", "Accept-Language",
			"CF-IPCountry", "Origin", poison} {
			r.Header.Set(header, poison)
		}
		b.router.ServeHTTP(httptest.NewRecorder(), r)
	}
	incidents := b.guard.Engine.Changes()
	if len(incidents) == 0 {
		t.Fatal("no incident to look at")
	}
	raw, err := json.Marshal([]any{incidents, b.guard.Engine.Snapshot(b.now)})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToUpper(string(raw)), poison) {
		t.Fatalf("%s", raw)
	}
}

//go:build integration

package main

// The active defence in the real API process with its real router, on a real
// database and only on 127.0.0.1. The requests below are a synthetic replay
// against the process of this test: no other host takes part.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	admindomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/adapters/local"
	defenseapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/defensetest"
	defensedomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

func init() {
	if os.Getenv("ANPFUEL_API_HELPER") != "" {
		defenseCycle = 200 * time.Millisecond
	}
}

type defenseRun struct {
	*helpdeskContract
	api   apiHarness
	panel *helpdeskRig
	owner panelUser
	temp  string
}

func (r *defenseRun) admin(t *testing.T, who panelUser, method, route, path string, body map[string]any, want int) map[string]any {
	t.Helper()
	return (&helpdeskContractRun{helpdeskContract: r.helpdeskContract}).admin(t, who, method, route, path, operationID(t), body, want).json()
}

func (r *defenseRun) order(t *testing.T, route, path string, body map[string]any, want int) map[string]any {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	body["reason"] = "synthetic replay of the defence"
	return r.admin(t, r.owner, http.MethodPost, route, path, body, want)
}

// send plays one request of a client with this address.
func (r *defenseRun) send(t *testing.T, method, path, address, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, r.api.base+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Forwarded-For", address)
	req.Header.Set("Content-Type", "application/json")
	response, err := r.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	answer, _ := io.ReadAll(response.Body)
	return response.StatusCode, string(answer)
}

// until reads the panel until the state is there.
func (r *defenseRun) until(t *testing.T, what string, ok func(adapters.Overview) bool) adapters.Overview {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		raw, err := json.Marshal(r.admin(t, r.owner, http.MethodGet, "/v1/admin/defense", "/v1/admin/defense", nil, 200))
		if err != nil {
			t.Fatal(err)
		}
		var got adapters.Overview
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		if ok(got) {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %s", what, raw)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func openIncident(o adapters.Overview, rule defensedomain.Rule) *adapters.Incident {
	for _, i := range o.Open {
		if i.Rule == string(rule) {
			return &i
		}
	}
	return nil
}

func holds(o adapters.Overview) (n int) {
	for _, s := range o.Servers {
		n += len(s.Status.Holds)
	}
	return n
}

func TestActiveDefenseInTheRealProcess(t *testing.T) {
	ownerDSN := sharedContractDatabase(t)
	owner, err := pgx.Connect(t.Context(), ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = owner.Close(context.Background()) })
	if _, err := owner.Exec(t.Context(), "DELETE FROM defense_instances; DELETE FROM defense_incidents; DELETE FROM defense_orders; UPDATE defense_settings SET mode = 'off', revision = revision + 1"); err != nil {
		t.Fatal(err)
	}
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	dsn := login.dsn(t, ownerDSN)
	ownerKey := admindomain.KeyPrefix + adminKeyEntropy(t)
	temp := t.TempDir()
	environment := []string{
		"ANPFUEL_ADMIN_KEY_SHA256=" + admindomain.HashKey(ownerKey), "ANPFUEL_ADMIN_ALLOWED_CIDRS=127.0.0.1/32", "ANPFUEL_ADMIN_ORIGIN=" + helpdeskOrigin,
		"ANPFUEL_TRUSTED_PROXIES=127.0.0.1/32", "ANPFUEL_DEFENSE_POLICY=" + defensetest.Policy, "ANPFUEL_DEFENSE_EXEMPT=203.0.113.200/32",
	}
	api, _ := startAPIProcess(t, dsn, append(environment, "ANPFUEL_DEFENSE_MODE=act", "TMPDIR="+temp)...)
	r := &defenseRun{api: api, temp: temp, panel: &helpdeskRig{t: t, h: api},
		helpdeskContract: &helpdeskContract{base: api.base, client: &http.Client{Timeout: 30 * time.Second}, operations: map[string]contractOperation{}, seen: map[string]map[int]bool{}}}
	for path, item := range contractDocument(t).Paths.Map() {
		if strings.HasPrefix(path, "/v1/admin/defense") || path == "/v1/admin/overview" {
			for method, op := range item.Operations() {
				r.operations[method+" "+path] = contractOperation{method, path, item, op}
			}
		}
	}
	r.owner = r.panel.signIn(t, ownerKey)

	t.Run("it starts off", func(t *testing.T) {
		got := r.until(t, "a report", func(o adapters.Overview) bool { return len(o.Servers) == 1 })
		if got.Settings.Mode != "off" || got.Servers[0].Mode != "off" || got.Servers[0].Server != "primary" {
			t.Fatalf("%+v", got)
		}
		for range defensetest.Flood + 200 {
			if status, _ := r.send(t, "GET", "/v1/community/drivers/ranking", "203.0.113.9", ""); status == 429 {
				t.Fatal("it acts while it is off")
			}
		}
	})
	t.Run("only the owner", func(t *testing.T) {
		person := (&helpdeskContractRun{helpdeskContract: r.helpdeskContract, panel: r.panel}).colleague(t, r.owner, "helpdesk.read", "audit.read")
		r.admin(t, person, "GET", "/v1/admin/defense", "/v1/admin/defense", nil, 403)
		r.admin(t, person, "POST", "/v1/admin/defense/settings", "/v1/admin/defense/settings",
			map[string]any{"mode": "off", "revision": 1, "reason": "synthetic replay of the defence"}, 403)
		r.admin(t, panelUser{}, "GET", "/v1/admin/defense/incidents", "/v1/admin/defense/incidents", nil, 401)
		// The first page of the panel counts the open incidents, for the owner only.
		for _, who := range []panelUser{r.owner, person} {
			listed := false
			for _, item := range r.admin(t, who, "GET", "/v1/admin/overview", "/v1/admin/overview", nil, 200)["items"].([]any) {
				listed = listed || item.(map[string]any)["area"] == "defense"
			}
			if listed != (who == r.owner) {
				t.Fatalf("the area is listed: %t", listed)
			}
		}
	})
	t.Run("act", r.act)
	t.Run("a second process", func(t *testing.T) { r.second(t, dsn, environment) })
	t.Run("the command of the server", r.stop)
	t.Run("a wrong policy leaves the API up", func(t *testing.T) {
		broken, _ := startAPIProcess(t, dsn, append(environment, "ANPFUEL_DEFENSE_MODE=act", "ANPFUEL_DEFENSE_POLICY={}", "TMPDIR="+t.TempDir())...)
		b := *r
		b.helpdeskContract = &helpdeskContract{base: broken.base, client: r.client, operations: r.operations, seen: map[string]map[int]bool{}}
		got := b.admin(t, r.owner, "GET", "/v1/admin/defense", "/v1/admin/defense", nil, 200)
		if got["ready"] != false {
			t.Fatalf("%v", got["ready"])
		}
		b.admin(t, r.owner, "POST", "/v1/admin/defense/settings", "/v1/admin/defense/settings",
			map[string]any{"mode": "observe", "revision": 1, "reason": "synthetic replay of the defence"}, 400)
	})
	for name := range r.operations {
		if !r.seen[name][200] {
			t.Errorf("%s was never answered with success", name)
		}
	}
}

func (r *defenseRun) choose(t *testing.T, mode string, want int) {
	t.Helper()
	revision := r.until(t, "the choice", func(adapters.Overview) bool { return true }).Settings.Revision
	r.order(t, "/v1/admin/defense/settings", "/v1/admin/defense/settings", map[string]any{"mode": mode, "revision": revision}, want)
}

func (r *defenseRun) act(t *testing.T) {
	const flooder, neighbour, partner, guesser = "203.0.113.10", "203.0.113.11", "203.0.113.200", "203.0.113.12"
	r.choose(t, "act", 200)
	const settings = "/v1/admin/defense/settings"
	r.order(t, settings, settings, map[string]any{"mode": "act", "revision": 1}, 409)
	for _, both := range []map[string]any{{"mode": "off", "ai": true, "revision": 1}, {"revision": 1}, {"mode": "on", "revision": 1}} {
		r.order(t, settings, settings, both, 400)
	}
	r.until(t, "the confirmation of the process", func(o adapters.Overview) bool {
		return len(o.Servers) == 1 && o.Servers[0].Mode == "act" && o.Servers[0].Revision == o.Settings.Revision
	})

	// One client floods, an exempt one does the same, the rest go on.
	slowed := 0
	for range defensetest.Flood + 400 {
		if status, body := r.send(t, "GET", "/v1/community/drivers/ranking", flooder, ""); status == 429 {
			slowed++
			if !strings.Contains(body, "request.rate-limited") {
				t.Fatalf("an unknown refusal: %s", body)
			}
		}
		if status, _ := r.send(t, "GET", "/v1/community/drivers/ranking", partner, ""); status == 429 {
			t.Fatal("an exempt network is slowed")
		}
	}
	if slowed == 0 || slowed > 400 {
		t.Fatalf("%d requests of the flood slowed", slowed)
	}
	for _, request := range [][3]string{{"GET", "/v1/community/drivers/ranking", neighbour}, {"GET", "/health/live", flooder}, {"POST", "/v1/identity/challenges", flooder}, {"POST", "/v1/observations", flooder}} {
		if status, body := r.send(t, request[0], request[1], request[2], "{}"); status == 429 {
			t.Errorf("%v is slowed too: %s", request, body)
		}
	}
	got := r.until(t, "the incident", func(o adapters.Overview) bool { return openIncident(o, defensedomain.Flood) != nil && holds(o) == 1 })
	flood := openIncident(got, defensedomain.Flood)
	if flood.Clients != 1 || flood.Suspects[0].State != defensedomain.Slowed || flood.Suspects[0].Until == nil {
		t.Fatalf("%+v", flood)
	}
	if n := r.admin(t, r.owner, "GET", "/v1/admin/defense/incidents", "/v1/admin/defense/incidents", nil, 200); len(n["items"].([]any)) == 0 {
		t.Fatal("no history")
	}
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), "203.0.113") {
		t.Fatalf("an address in the panel: %s", raw)
	}

	// Guessing never acts alone: it waits for the owner.
	for n := range 40 {
		r.send(t, "POST", "/v1/accounts/keys/login", guesser, fmt.Sprintf(`{"account_key":"%s%02d"}`, strings.Repeat("a", 30), n))
	}
	got = r.until(t, "the guesses", func(o adapters.Overview) bool { return openIncident(o, defensedomain.Guessing) != nil })
	guesses := openIncident(got, defensedomain.Guessing)
	if holds(got) != 1 || guesses.Suspects[0].State != defensedomain.Offered {
		t.Fatalf("%+v", guesses)
	}
	const incident = "/v1/admin/defense/incidents/{id}"
	base := "/v1/admin/defense/incidents/" + guesses.ID
	if one := r.admin(t, r.owner, "GET", incident, base, nil, 200); one["id"] != guesses.ID || one["rule"] != "guessing" {
		t.Fatalf("%v", one)
	}
	r.admin(t, r.owner, "GET", incident, strings.Replace(base, guesses.ID, operationID(t), 1), nil, 404)
	r.admin(t, r.owner, "GET", incident, "/v1/admin/defense/incidents/1", nil, 400)
	r.order(t, incident+"/approve", base+"/approve", map[string]any{"clients": []any{guesses.Suspects[0].Ref}}, 200)
	got = r.until(t, "the approved measure", func(o adapters.Overview) bool { return holds(o) == 2 })
	got = r.until(t, "the answer of the process", func(o adapters.Overview) bool { return len(o.Orders) > 0 && len(o.Orders[0].Answers) == 1 })
	if a := got.Orders[0].Answers[0]; a.Result != defensedomain.Done || a.Server != "primary" {
		t.Fatalf("%+v", a)
	}
	limited := false
	for range 10 {
		status, _ := r.send(t, "POST", "/v1/accounts/keys/login", guesser, `{"account_key":"`+strings.Repeat("b", 32)+`"}`)
		limited = limited || status == 429
	}
	if status, _ := r.send(t, "GET", "/v1/community/drivers/ranking", guesser, ""); !limited || status == 429 {
		t.Fatalf("limited %v, a read answers %d", limited, status)
	}
	r.order(t, incident+"/approve", base+"/approve", map[string]any{"clients": []any{"203.0.113.12"}}, 400)
	missing := strings.Replace(base, guesses.ID, operationID(t), 1)
	r.order(t, incident+"/approve", missing+"/approve", map[string]any{"clients": []any{"0a1b2c3d"}}, 404)
	r.order(t, incident+"/verdict", base+"/verdict", map[string]any{"verdict": "false_alarm"}, 200)
	r.order(t, incident+"/diagnose", base+"/diagnose", nil, 200)
	r.order(t, "/v1/admin/defense/tests", "/v1/admin/defense/tests", map[string]any{"kind": "notice"}, 200)

	var hold defensedomain.Hold
	for _, h := range got.Servers[0].Status.Holds {
		if h.Rule == defensedomain.Guessing {
			hold = h
		}
	}
	r.order(t, "/v1/admin/defense/clients/{id}/release", "/v1/admin/defense/clients/"+hold.Ref+"/release", map[string]any{"instance_id": got.Servers[0].ID}, 200)
	got = r.until(t, "the release", func(o adapters.Overview) bool { return holds(o) == 1 })
	if i := openIncident(got, defensedomain.Guessing); i.Verdict != "false_alarm" || i.AI.State != "wanted" || got.Tally.FalseAlarms != 1 {
		t.Fatalf("%+v", i)
	}
	// The first screen of the panel counts what waits for the owner.
	_, answer := r.panel.plain(t, r.owner, "GET", "/v1/admin/overview", nil, 200)
	waiting := map[string]any{}
	for _, item := range answer["items"].([]any) {
		waiting[item.(map[string]any)["area"].(string)] = item.(map[string]any)["count"]
	}
	if waiting["defense"] != float64(len(got.Open)) {
		t.Fatalf("the first screen says %v for %d incidents", waiting, len(got.Open))
	}
}

// second starts another process on the same database: the panel shows both, and
// an order for everybody reaches both.
func (r *defenseRun) second(t *testing.T, dsn string, environment []string) {
	other, _ := startAPIProcess(t, dsn, append(environment, "ANPFUEL_DEFENSE_MODE=observe", "TMPDIR="+t.TempDir())...)
	got := r.until(t, "both processes", func(o adapters.Overview) bool {
		return len(o.Servers) == 2 && o.Servers[0].Revision == o.Settings.Revision && o.Servers[1].Revision == o.Settings.Revision
	})
	why := map[string]string{got.Servers[0].Why: got.Servers[0].Mode, got.Servers[1].Why: got.Servers[1].Mode}
	if why[defenseapp.WhyChosen] != "act" || why[defenseapp.WhyCeiling] != "observe" {
		t.Fatalf("%v", why)
	}
	s := *r
	s.api = other
	for range defensetest.Flood + 200 {
		if status, _ := s.send(t, "GET", "/v1/community/drivers/ranking", "203.0.113.30", ""); status == 429 {
			t.Fatal("a server that may only observe acted")
		}
	}
	r.order(t, "/v1/admin/defense/release-all", "/v1/admin/defense/release-all", nil, 200)
	r.until(t, "both answers", func(o adapters.Overview) bool {
		return holds(o) == 0 && len(o.Orders) > 0 && len(o.Orders[0].Answers) == 2
	})
}

func (r *defenseRun) stop(t *testing.T) {
	path := filepath.Join(r.temp, filepath.Base(local.Path()))
	var out strings.Builder
	if err := runDefense(t.Context(), path, &out); err != nil || !strings.Contains(out.String(), "every other one") {
		t.Fatalf("%q %v", out.String(), err)
	}
	r.until(t, "the stop", func(o adapters.Overview) bool {
		return o.Settings.Mode == "off" && o.Settings.ChangedBy == "server" && len(o.Servers) == 1 && o.Servers[0].Mode == "off" && o.Servers[0].Status.OpenHere == 0
	})
	for range defensetest.Flood + 200 {
		if status, _ := r.send(t, "GET", "/v1/community/drivers/ranking", "203.0.113.40", ""); status == 429 {
			t.Fatal("it acts after the stop")
		}
	}
	// A switch of the AI is not a choice of mode: the server stays stopped.
	revision := r.until(t, "the settings", func(adapters.Overview) bool { return true }).Settings.Revision
	r.order(t, "/v1/admin/defense/settings", "/v1/admin/defense/settings", map[string]any{"ai": true}, 200)
	time.Sleep(5 * defenseCycle)
	r.until(t, "still stopped", func(o adapters.Overview) bool {
		return o.Settings.AI && o.Settings.Mode == "off" && o.Settings.Revision == revision && o.Servers[0].Why == defenseapp.WhyStopped
	})
	r.choose(t, "observe", 200)
	r.until(t, "a new choice", func(o adapters.Overview) bool {
		return o.Servers[0].Mode == "observe" || o.Servers[len(o.Servers)-1].Mode == "observe"
	})
	r.choose(t, "off", 200)
}

func runDefense(ctx context.Context, path string, out io.Writer) error {
	return local.Ask(ctx, path, local.Stop, out)
}

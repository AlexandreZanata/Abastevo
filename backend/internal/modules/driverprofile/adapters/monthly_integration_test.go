//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	coins "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

const (
	stationA = "11111111-0000-4000-8000-000000000001" // Cuiabá, MT
	stationB = "11111111-0000-4000-8000-000000000002" // Várzea Grande, MT
	stationC = "11111111-0000-4000-8000-000000000003" // São Paulo, SP
	day      = 24 * time.Hour
)

// monthlyEnv runs the reads on the production grants. The accounts a to f are
// those of the ranking tests: c is suspended, d deleted, e has a blocked
// contributor, and a has a confirmed public name.
type monthlyEnv struct {
	*testing.T
	admin, runtime *pgxpool.Pool
	http           chi.Router
	now            time.Time
	sent           int
}

func newMonthlyEnv(t *testing.T) *monthlyEnv {
	t.Helper()
	f := orgtest.New(t)
	exec(t, f.Admin, fixtures)
	exec(t, f.Admin, `DELETE FROM community_observation_decisions; DELETE FROM community_observations`)
	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 4)
	e := &monthlyEnv{T: t, admin: f.Admin, runtime: pool, http: chi.NewRouter(), now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
	// Each read counts anew; the Tally has its own tests.
	MonthlyHandler{Pool: pool, Now: func() time.Time { return e.now }, Count: CountMonth(pool), ShowsGuardian: coins.NewStore(pool, nil).ShowsGuardian}.RegisterRoutes(e.http)
	return e
}

func (e *monthlyEnv) exec(sql string, args ...any) {
	e.Helper()
	if _, err := e.admin.Exec(e.Context(), sql, args...); err != nil {
		e.Fatalf("%v: %s", err, sql)
	}
}

func account(author string) string { return "aaaaaaaa-0000-4000-8000-00000000000" + author }

// price stores one validated price of an author.
func (e *monthlyEnv) price(author, station, fuel string, at time.Time) (id string) {
	e.Helper()
	e.sent++
	if err := e.admin.QueryRow(e.Context(), `WITH o AS (INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
			VALUES(gen_random_uuid(),'synthetic-'||$1::text,$2,$3,$4,'L',5990,'STANDARD','',$5,'test') RETURNING id),
		d AS (INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) SELECT gen_random_uuid(),id,1,'VALIDATED','test' FROM o)
		SELECT id::text FROM o`, author, fmt.Sprint("monthly-", e.sent), station, fuel, at).Scan(&id); err != nil {
		e.Fatal(err)
	}
	return id
}

func (e *monthlyEnv) join(author string, show bool) {
	e.Helper()
	e.exec(`INSERT INTO coin_accounts(account_id,joined_at,terms_version,terms_accepted_at,show_guardian,updated_at) VALUES($1,$2,'t1',$2,$3,$2)`, account(author), e.now.Add(-40*day), show)
}

func (e *monthlyEnv) get(path string) (body map[string]any, raw string) {
	e.Helper()
	w := httptest.NewRecorder()
	e.http.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
		e.Fatalf("%s: %d %v %s", path, w.Code, w.Header(), w.Body)
	}
	raw = w.Body.String()
	for _, secret := range []string{"synthetic", "aaaaaaaa-0000", "11111111-0000", "5990", "balance"} {
		if strings.Contains(raw, secret) {
			e.Fatalf("%s shows %q: %s", path, secret, raw)
		}
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		e.Fatal(err)
	}
	return body, raw
}

// board renders "alias=visits" in the order of the answer.
func (e *monthlyEnv) board(query, want string) {
	e.Helper()
	body, _ := e.get("/v1/community/drivers/monthly" + query)
	var got []string
	for _, item := range body["items"].([]any) {
		driver := item.(map[string]any)
		got = append(got, fmt.Sprintf("%.4s=%v", driver["public_alias"], driver["visits"]))
	}
	if strings.Join(got, " ") != want {
		e.Errorf("%s: %v, want %s", query, got, want)
	}
}

func (e *monthlyEnv) guardian(station, want string) {
	e.Helper()
	body, raw := e.get("/v1/stations/" + station + "/guardian")
	got := ""
	if title, ok := body["guardian"].(map[string]any); ok {
		got = fmt.Sprintf("%.4s=%v", title["public_alias"], title["days"])
	} else if raw != `{"guardian":null}` {
		e.Errorf("an absent guardian explains itself: %s", raw)
	}
	if got != want {
		e.Errorf("guardian %q, want %q", got, want)
	}
}

func TestMonthlyRankingCountsVisits_COIN23(t *testing.T) {
	e := newMonthlyEnv(t)
	start := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // midnight in Brasília
	// One station and day is one visit, whatever the number of fuels.
	e.price("a", stationA, "ETHANOL", start)
	e.price("a", stationA, "DIESEL_S10", start.Add(time.Hour))
	e.price("a", stationA, "ETHANOL", start.Add(day-time.Second)) // 23:59:59 of the same day
	e.price("a", stationA, "ETHANOL", start.Add(day))             // the next day
	e.price("a", stationC, "ETHANOL", start.Add(day))             // another station
	// The last instant of November belongs to November, although it is
	// December in UTC.
	e.price("a", stationB, "ETHANOL", start.Add(-time.Second))
	// b and f tie: the alias decides.
	e.price("b", stationB, "ETHANOL", start.Add(2*day))
	e.price("f", stationA, "ETHANOL", start.Add(3*day))
	// Suspended, deleted and blocked people never appear.
	for _, author := range []string{"c", "d", "e"} {
		for n := range 5 {
			e.price(author, stationA, "ETHANOL", start.Add(time.Duration(n)*day))
		}
	}
	// A hidden, deleted or refused price is no visit.
	e.exec(`UPDATE community_observations SET hidden_at=now() WHERE id=$1`, e.price("b", stationA, "ETHANOL", start.Add(4*day)))
	e.exec(`UPDATE community_observations SET deleted_at=now() WHERE id=$1`, e.price("b", stationA, "ETHANOL", start.Add(5*day)))
	e.exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) VALUES(gen_random_uuid(),$1,2,'REJECTED','test')`, e.price("b", stationA, "ETHANOL", start.Add(6*day)))

	e.board("", "aaaa=3 bbbb=1 ffff=1")
	e.board("?month=2026-12&limit=2", "aaaa=3 bbbb=1")
	e.board("?month=2026-11", "aaaa=1")
	e.board("?month=2026-10", "")
	e.board("?state=MT", "aaaa=2 bbbb=1 ffff=1")
	e.board("?state=MT&municipality_code=5103403", "aaaa=2 ffff=1")
	e.board("?state=SP", "aaaa=1")
	body, _ := e.get("/v1/community/drivers/monthly")
	contract(t, "CommunityMonthlyRanking", body)
	if first := body["items"].([]any)[0].(map[string]any); body["month"] != "2026-12" || first["public_name"] != "Alice Teste" || first["has_photo"] != false {
		t.Fatalf("first %v", body)
	}
	// Two contributors of one account are one driver, and the same station and
	// day through both is still one visit.
	e.exec(`INSERT INTO identity_contributors(id,attribution_token) VALUES('cccccccc-0000-4000-8000-000000000001','synthetic-b2')`)
	e.exec(`INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,'cccccccc-0000-4000-8000-000000000001','fp-b2')`, account("b"))
	e.price("b2", stationB, "ETHANOL", start.Add(2*day))
	e.price("b2", stationB, "ETHANOL", start.Add(7*day))
	e.board("", "aaaa=3 bbbb=2 ffff=1")
	// The month turns at midnight in Brasília.
	e.now = time.Date(2027, 1, 1, 2, 59, 59, 0, time.UTC)
	e.board("", "aaaa=3 bbbb=2 ffff=1")
	e.now = e.now.Add(time.Second)
	e.board("", "")
	// A suspension takes the driver out of the next read.
	e.exec(`UPDATE accounts SET status='suspended' WHERE id=$1`, account("a"))
	e.board("?month=2026-12", "bbbb=2 ffff=1")
}

func TestStationGuardian_COIN24(t *testing.T) {
	e := newMonthlyEnv(t)
	visits := func(author, station string, days ...int) {
		for _, d := range days {
			e.price(author, station, "ETHANOL", e.now.Add(-time.Duration(d)*day))
		}
	}
	e.join("a", true)
	visits("a", stationA, 1, 2)
	e.price("a", stationA, "DIESEL_S10", e.now.Add(-day)) // the same day twice
	e.guardian(stationA, "")                              // two days are not enough
	visits("a", stationA, 31)
	e.guardian(stationA, "") // the third is too old
	visits("a", stationA, 29)
	e.guardian(stationA, "aaaa=3")
	title, _ := e.get("/v1/stations/" + stationA + "/guardian")
	contract(t, "StationGuardianView", title)
	e.guardian(stationB, "")
	e.guardian("11111111-0000-4000-8000-0000000000ff", "")

	// Turning the title off, or leaving, counts on the next read.
	e.exec(`UPDATE coin_accounts SET show_guardian=false WHERE account_id=$1`, account("a"))
	e.guardian(stationA, "")
	e.exec(`UPDATE coin_accounts SET show_guardian=true WHERE account_id=$1`, account("a"))
	e.guardian(stationA, "aaaa=3")

	// A leader without the public title hides the runner-up too.
	visits("b", stationA, 1, 2, 3, 4)
	e.guardian(stationA, "")
	e.join("b", false)
	e.guardian(stationA, "")
	e.exec(`UPDATE coin_accounts SET show_guardian=true WHERE account_id=$1`, account("b"))
	e.guardian(stationA, "bbbb=4")
	// A tie goes to the first alias.
	visits("a", stationA, 5)
	e.guardian(stationA, "aaaa=4")
	e.exec(`UPDATE coin_accounts SET left_at=$2,show_guardian=false WHERE account_id=$1`, account("a"), e.now)
	e.guardian(stationA, "")

	// A suspended account and a blocked contributor never lead.
	e.exec(`UPDATE accounts SET status='suspended' WHERE id=$1`, account("a"))
	visits("e", stationA, 1, 2, 3, 4, 5, 6)
	e.guardian(stationA, "bbbb=4")

	// A representative is never the guardian of their own station, also while
	// the representation is suspended, but may be one elsewhere.
	visits("b", stationB, 1, 2, 3)
	e.represent("b", stationA)
	for _, status := range []string{"active", "suspended"} {
		e.exec(`UPDATE representation_grants SET status=$1`, status)
		e.guardian(stationA, "")
	}
	e.guardian(stationB, "bbbb=3")
	e.exec(`UPDATE representation_grants SET status='revoked'`)
	e.guardian(stationA, "bbbb=4")
}

func (e *monthlyEnv) represent(author, station string) {
	e.Helper()
	const claim, decision = "dddddddd-0000-4000-8000-000000000001", "dddddddd-0000-4000-8000-000000000002"
	e.exec(`INSERT INTO profile_claims(id,account_id,station_id,operator_cnpj,operator_source,role,scopes,state) VALUES($1,$2,$3,'11222333000181','registry','administrator','','approved')`, claim, account(author), station)
	e.exec(`INSERT INTO claim_decisions(id,claim_id,decision,reason,reviewer,policy_version) VALUES($1,$2,'approved','synthetic reason','owner','v1')`, decision, claim)
	e.exec(`INSERT INTO representation_grants(id,account_id,station_id,operator_cnpj,role,claim_id,decision_id) VALUES(gen_random_uuid(),$1,$2,'11222333000181','administrator',$3,$4)`, account(author), station, claim, decision)
}

// When the program cannot say whether the title is public, nobody is named.
func TestGuardianFailsClosed_COIN24(t *testing.T) {
	e := newMonthlyEnv(t)
	e.join("a", true)
	for n := range 3 {
		e.price("a", stationA, "ETHANOL", e.now.Add(-time.Duration(n+1)*day))
	}
	r := chi.NewRouter()
	MonthlyHandler{Pool: e.admin, Now: func() time.Time { return e.now },
		ShowsGuardian: func(context.Context, string) (bool, error) { return true, errors.New("synthetic failure") }}.RegisterRoutes(r)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/stations/"+stationA+"/guardian", nil))
	if w.Code != 503 || strings.Contains(w.Body.String(), "aaaa") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}

// contract checks an answer against its closed shape in the OpenAPI document.
func contract(t *testing.T, schema string, body any) {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.Components.Schemas[schema].Value.VisitJSON(body); err != nil {
		t.Errorf("%s: %v", schema, err)
	}
}

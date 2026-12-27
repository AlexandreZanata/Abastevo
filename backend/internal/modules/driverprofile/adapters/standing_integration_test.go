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

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/driverprofile"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/driverprofile/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/querytest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/readlimit"
)

const (
	sessionFamily = "ffffffff-0000-4000-8000-000000000001"
	cuiaba        = `"state":"MT","municipality_code":"5103403"`
)

// newStandingEnv adds the own standing to the monthly environment. The access
// token of a test names the author of the account.
func newStandingEnv(t *testing.T) *monthlyEnv {
	t.Helper()
	e := newMonthlyEnv(t)
	StandingHandler{Pool: e.runtime, Now: func() time.Time { return e.now }, Count: CountMonth(e.runtime),
		Session: func(_ context.Context, family, access string) (string, error) {
			switch {
			case family != sessionFamily || access == "expired":
				return "", ErrUnauthorized
			case access == "outage":
				return "", errors.New("synthetic outage")
			}
			return account(access), nil
		},
		Reads: readlimit.NewAllowance[string](40, time.Hour, nil),
	}.RegisterRoutes(e.http)
	return e
}

func (e *monthlyEnv) ask(contentType, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/v1/community/drivers/standing", strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	w := httptest.NewRecorder()
	e.http.ServeHTTP(w, r)
	return w
}

// standing renders "city state brazil | titles", each area as
// place:visits:visits_above with a dash for null.
func (e *monthlyEnv) standing(author, city, want string) {
	e.Helper()
	w := e.ask("application/json", `{"family_id":"`+sessionFamily+`","access_token":"`+author+`",`+city+`}`)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" {
		e.Fatalf("%s: %d %v %s", author, w.Code, w.Header(), w.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		e.Fatal(err)
	}
	contract(e.T, "CommunityOwnStanding", body)
	// Nobody is named, not even the reader.
	for _, secret := range []string{"synthetic", "aaaaaaaa-0000", "alias", "Alice", "aaaa-2222", "bbbb-3333", "ffff-7777", "show_guardian"} {
		if strings.Contains(w.Body.String(), secret) {
			e.Errorf("the standing shows %q: %s", secret, w.Body)
		}
	}
	var parts []string
	for _, name := range []string{"city", "state", "brazil"} {
		area := body[name].(map[string]any)
		parts = append(parts, strings.ReplaceAll(fmt.Sprintf("%v:%v:%v", area["place"], area["visits"], area["visits_above"]), "<nil>", "-"))
	}
	parts = append(parts, "|")
	for _, item := range body["guardian_of"].([]any) {
		title := item.(map[string]any)
		parts = append(parts, fmt.Sprintf("%v=%v", title["station_name"], title["days"]))
	}
	if got := strings.Join(parts, " "); got != want {
		e.Errorf("%s: %q, want %q", author, got, want)
	}
}

func TestOwnStandingAgreesWithTheRanking_COIN25(t *testing.T) {
	e := newStandingEnv(t)
	start := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC) // midnight in Brasília
	e.standing("a", cuiaba, "-:0:- -:0:- -:0:- |")
	// a: 2 visits in Cuiabá, 1 in São Paulo. b: 3 in Várzea Grande. f: 2 in Cuiabá.
	e.price("a", stationA, "ETHANOL", start)
	e.price("a", stationA, "DIESEL_S10", start.Add(time.Hour))
	e.price("a", stationA, "ETHANOL", start.Add(day))
	e.price("a", stationC, "ETHANOL", start.Add(day))
	// November: no visit of this month, but the third day of a guardian.
	e.price("a", stationA, "ETHANOL", start.Add(-time.Second))
	for n := range 3 {
		e.price("b", stationB, "ETHANOL", start.Add(time.Duration(n)*day))
	}
	e.price("f", stationA, "ETHANOL", start.Add(2*day))
	e.price("f", stationA, "ETHANOL", start.Add(3*day))
	// Refused, hidden and deleted prices are no visits, and people outside the
	// ranking take no place.
	e.exec(`UPDATE community_observations SET hidden_at=now() WHERE id=$1`, e.price("f", stationA, "ETHANOL", start.Add(4*day)))
	e.exec(`UPDATE community_observations SET deleted_at=now() WHERE id=$1`, e.price("f", stationA, "ETHANOL", start.Add(5*day)))
	e.exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) VALUES(gen_random_uuid(),$1,2,'REJECTED','test')`, e.price("f", stationA, "ETHANOL", start.Add(6*day)))
	for n := range 5 {
		e.price("c", stationA, "ETHANOL", start.Add(time.Duration(n)*day))
		e.price("e", stationA, "ETHANOL", start.Add(time.Duration(n)*day))
	}
	e.board("", "aaaa=3 bbbb=3 ffff=2")
	e.board("?state=MT", "bbbb=3 aaaa=2 ffff=2")
	e.board("?state=MT&municipality_code=5103403", "aaaa=2 ffff=2")
	e.standing("a", cuiaba, "1:2:- 2:2:3 1:3:- | A=3")
	e.standing("b", cuiaba, "-:0:- 1:3:- 2:3:3 | B=3")
	e.standing("f", cuiaba, "2:2:2 3:2:2 3:2:3 |")
	// The city and the state are those of the request, not of the driver.
	e.standing("a", `"state":"SP","municipality_code":"3550308"`, "1:1:- 1:1:- 1:3:- | A=3")
	// A blocked contributor counts for its owner and has no place.
	e.standing("e", cuiaba, "-:5:- -:5:- -:5:- |")
	// A new month starts from zero.
	e.now = time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	e.standing("a", cuiaba, "-:0:- -:0:- -:0:- |")
}

func TestOwnGuardianTitles_COIN25(t *testing.T) {
	e := newStandingEnv(t)
	visits := func(author, station string, days ...int) {
		for _, d := range days {
			e.price(author, station, "ETHANOL", e.now.Add(-time.Duration(d)*day))
		}
	}
	titles := func(author, want string) {
		e.Helper()
		w := e.ask("application/json", `{"family_id":"`+sessionFamily+`","access_token":"`+author+`",`+cuiaba+`}`)
		var body struct {
			Of []guardianTitle `json:"guardian_of"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 200 {
			e.Fatalf("%d %v %s", w.Code, err, w.Body)
		}
		got := ""
		for _, title := range body.Of {
			got += fmt.Sprintf("%s=%d ", title.StationName, title.Days)
		}
		if strings.TrimSpace(got) != want {
			e.Errorf("%s leads %q, want %q", author, got, want)
		}
	}
	visits("a", stationA, 1, 2, 31) // the third is too old
	titles("a", "")
	visits("a", stationA, 3)
	visits("a", stationB, 1, 2, 3, 4)
	// Never joined and not public: only the owner sees the title.
	titles("a", "B=4 A=3")
	e.guardian(stationA, "")
	// Another driver with more days takes the station; a tie goes to the alias.
	visits("b", stationA, 1, 2, 3, 4)
	titles("a", "B=4")
	titles("b", "A=4")
	visits("a", stationA, 4)
	titles("a", "A=4 B=4")
	titles("b", "")
	// A representative does not lead the own station.
	e.represent("a", stationA)
	titles("a", "B=4")
	titles("b", "A=4")
	// Neither does a blocked contributor.
	visits("e", stationC, 1, 2, 3)
	titles("e", "")
}

func TestOwnStandingRefusals_COIN25(t *testing.T) {
	e := newStandingEnv(t)
	const session = `"family_id":"` + sessionFamily + `","access_token":"a"`
	for _, c := range []struct {
		name, contentType, body, code string
		status                        int
	}{
		{"no session", "application/json", `{` + cuiaba + `}`, "unauthorized", 401},
		{"expired", "application/json", `{"family_id":"` + sessionFamily + `","access_token":"expired",` + cuiaba + `}`, "unauthorized", 401},
		{"other family", "application/json", `{"family_id":"ffffffff-0000-4000-8000-000000000002","access_token":"a",` + cuiaba + `}`, "unauthorized", 401},
		{"outage", "application/json", `{"family_id":"` + sessionFamily + `","access_token":"outage",` + cuiaba + `}`, "unavailable", 503},
		{"no city", "application/json", `{` + session + `}`, "invalid", 400},
		{"state only", "application/json", `{` + session + `,"state":"MT"}`, "invalid", 400},
		{"city of another state", "application/json", `{` + session + `,"state":"SP","municipality_code":"5103403"}`, "invalid", 400},
		{"account in the body", "application/json", `{` + session + `,` + cuiaba + `,"account_id":"` + account("b") + `"}`, "invalid", 400},
		{"form", "text/plain", `{` + session + `,` + cuiaba + `}`, "invalid", 400},
		{"large", "application/json", `{` + session + `,` + cuiaba + `,"x":"` + strings.Repeat("x", 4096) + `"}`, "too-large", 413},
	} {
		if w := e.ask(c.contentType, c.body); w.Code != c.status || !strings.Contains(w.Body.String(), `"driver-profile.`+c.code+`"`) {
			t.Errorf("%s: %d %s", c.name, w.Code, w.Body)
		}
	}
	// One account cannot make the server count the month without end, and its
	// limit is not that of another account.
	var last *httptest.ResponseRecorder
	for range 41 {
		last = e.ask("application/json", `{`+session+`,`+cuiaba+`}`)
	}
	if last.Code != 429 || last.Header().Get("Retry-After") == "" {
		t.Errorf("limit: %d %s", last.Code, last.Body)
	}
	e.standing("b", cuiaba, "-:0:- -:0:- -:0:- |")
}

// With one count shared by everybody, the own visits, the names and the right
// to be listed are still those of now (B-BR-COIN-23, -25).
func TestSharedCountKeepsWhatIsOwnFresh_COIN25(t *testing.T) {
	e := newMonthlyEnv(t)
	e.now = time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	counts := 0
	tally := NewTally(func(ctx context.Context, month domain.Month) (*domain.MonthBoard, error) {
		counts++
		defer func() { e.now = e.now.Add(time.Second) }() // so it serves a minute
		return CountMonth(e.runtime)(ctx, month)
	}, func() time.Time { return e.now })
	r := chi.NewRouter()
	MonthlyHandler{Pool: e.runtime, Now: func() time.Time { return e.now }, Count: tally.Month}.RegisterRoutes(r)
	StandingHandler{Pool: e.runtime, Now: func() time.Time { return e.now }, Count: tally.Month,
		Session: func(_ context.Context, _, access string) (string, error) { return account(access), nil }}.RegisterRoutes(r)
	e.http = r

	start := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	for n := range 2 {
		e.price("a", stationA, "ETHANOL", start.Add(time.Duration(n)*day))
	}
	e.price("b", stationB, "ETHANOL", start)
	e.board("", "aaaa=2 bbbb=1")
	// Two more visits of b and the first one of f count for their owners at
	// once, although the shared count does not have them.
	e.price("b", stationB, "ETHANOL", start.Add(day))
	e.price("b", stationB, "ETHANOL", start.Add(2*day))
	e.price("f", stationA, "ETHANOL", start)
	e.standing("b", cuiaba, "-:0:- 1:3:- 1:3:- | B=3")
	e.standing("f", cuiaba, "2:1:2 3:1:1 3:1:1 |")
	e.standing("a", cuiaba, "1:2:- 1:2:- 1:2:- |")
	e.board("", "aaaa=2 bbbb=1")
	// A name that was taken away and a suspension show at once.
	e.exec(`UPDATE accounts SET display_name=NULL WHERE id=$1`, account("a"))
	if _, raw := e.get("/v1/community/drivers/monthly"); strings.Contains(raw, "Alice") {
		t.Errorf("an old name: %s", raw)
	}
	e.exec(`UPDATE accounts SET status='suspended' WHERE id=$1`, account("a"))
	e.board("", "bbbb=1")
	e.standing("a", cuiaba, "-:2:- -:2:- -:2:- |")
	if counts != 1 {
		t.Errorf("%d counts", counts)
	}
	e.now = e.now.Add(5 * time.Minute)
	e.board("", "bbbb=3 ffff=1")
	if counts != 2 {
		t.Errorf("%d counts after five minutes", counts)
	}
}

// An account binding names its contributor as text. The reads that start from an
// account must still find it by an index, however many installs are registered.
func TestAccountReadsDoNotScanEveryContributor_COIN25(t *testing.T) {
	e := newStandingEnv(t)
	e.exec(`INSERT INTO identity_contributors(id) SELECT gen_random_uuid() FROM generate_series(1,20000)`)
	e.exec(`ANALYZE identity_contributors`)
	pool, log := querytest.Watch(t, e.admin)
	q := db.New(pool)
	if _, err := q.PublicDriverPhoto(t.Context(), alice); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err := q.DriverStats(t.Context(), db.DriverStatsParams{PublicAlias: alice, MaxRows: 1}); err != nil {
		t.Fatal(err)
	}
	sent := log.Take()
	for _, name := range []string{"PublicDriverPhoto", "DriverStats"} {
		if plan := querytest.Plan(t, pool, sent, name); strings.Contains(plan, "Seq Scan on identity_contributors") {
			t.Errorf("%s reads every contributor:\n%s", name, plan)
		}
	}
}

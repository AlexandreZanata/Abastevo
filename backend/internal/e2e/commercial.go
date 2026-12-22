package e2e

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var allScopes = []string{"stations.read", "prices.read", "history.read", "regional.read", "roads.read", "usage.read"}

// console is a developer in the browser: the portal's origin and a session.
type console struct{ *Account }

func newConsole(t T, target *Target) console {
	t.Helper()
	c := console{NewAccount(t, target, "company_web")}
	c.Header.Set("Origin", target.Stack.PortalOrigin)
	return c
}

func (c console) call(operation string, more Body) Answer {
	c.t.Helper()
	return c.Post("/v1/developer/"+operation, c.Session().With(more))
}

func (c console) createWorkspace(name string) {
	c.t.Helper()
	terms := c.Get("/v1/developer/terms").Want(http.StatusOK)
	if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(terms.Text("text")))); sum != terms.Text("sha256") {
		c.t.Errorf("the published digest %s is not of the published terms (%s)", terms.Text("sha256"), sum)
	}
	workspace := Body{"name": name, "cnpj": "", "use_case": "fleet", "terms_version": terms.Text("version"), "terms_sha256": terms.Text("sha256")}
	c.call("workspace/create", workspace.With(Body{"terms_sha256": strings.Repeat("0", 64)})).Refused(http.StatusBadRequest, "developer.invalid_input")
	c.call("workspace/create", workspace).Want(http.StatusOK).Is("name", name, "plan_code", "developer", "state", "ACTIVE", "cnpj", nil)
	c.call("workspace/create", workspace).Refused(http.StatusConflict, "developer.conflict")
}

// issue returns the id and the bearer of a new key; the bearer is shown once.
func (c console) issue(scopes, allowlist []string) (id, bearer string) {
	c.t.Helper()
	answer := c.call("keys/issue", Body{"label": "e2e", "scopes": scopes, "ip_allowlist": allowlist, "expires_days": 30}).Want(http.StatusOK)
	id, bearer = answer.Text("key.id"), answer.Text("bearer")
	if list := c.call("keys/list", nil).Want(http.StatusOK); strings.Contains(string(list.Raw), bearer) {
		c.t.Errorf("the key list shows a bearer again")
	}
	return id, bearer
}

// buyer reads the paid data as a customer's server does, and compares every
// answer with the published contract.
type buyer struct {
	*Client
	units int64 // calls that the plan must have charged
}

func newBuyer(t T, target *Target, bearer string) *buyer {
	t.Helper()
	b := &buyer{Client: NewClient(t, target)}
	b.Header.Set("Authorization", "Bearer "+bearer)
	return b
}

func (b *buyer) read(path string) Answer {
	b.t.Helper()
	answer := b.Get(path)
	b.target.Contract.Check(b.t, http.MethodGet, path, answer)
	if answer.Status == http.StatusOK {
		if cost, err := strconv.ParseInt(answer.Header.Get("Abastevo-Call-Cost"), 10, 64); err == nil {
			b.units += cost
		} else if !strings.Contains(path, "/sandbox/") {
			b.t.Errorf("%s: no call cost", path)
		}
	}
	return answer
}

// walk follows the cursor to the end and returns one field of every item.
func (b *buyer) walk(path string, limit int, field string) []string {
	b.t.Helper()
	var out []string
	cursor := ""
	for range 60 {
		page := b.read(path + "&limit=" + strconv.Itoa(limit) + "&cursor=" + url.QueryEscape(cursor)).Want(http.StatusOK)
		size := page.Size("items")
		for i := range size {
			out = append(out, page.Text(fmt.Sprintf("items.%d.%s", i, field)))
		}
		cursor, _ = page.Value("next_cursor").(string)
		if cursor == "" {
			return out
		}
		if size != limit {
			b.t.Errorf("%s: a page of %d items of %d has a next page", path, size, limit)
		}
	}
	b.t.Fatalf("%s: the pages never end", path)
	return nil
}

func same(t T, what string, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

// commercialAPI is a developer who signs up, uses the free plan to its limit,
// buys a plan, reads every operation of the contract, and gets a refund.
func commercialAPI(t T, target *Target) {
	c := newConsole(t, target)
	c.Get("/v1/developer/billing/catalog").Want(http.StatusOK).Is("sales", true, "free_signup", true,
		"plans.0.code", "developer", "plans.0.price_centavos", 0, "plans.1.code", "starter", "plans.1.price_centavos", 9990,
		"plans.2.code", "business", "plans.2.price_centavos", 29990, "plans.3.code", "scale", "plans.3.price_centavos", 99990)
	c.Header.Set("Origin", "https://elsewhere.test.invalid")
	c.call("workspace/read", nil).Refused(http.StatusForbidden, "developer.origin_refused")
	c.Header.Set("Origin", target.Stack.PortalOrigin)
	c.call("workspace/read", nil).Refused(http.StatusNotFound, "developer.not_found")
	c.createWorkspace("Ensaio de API")

	freeKey, bearer := c.issue(allScopes, []string{})
	free := newBuyer(t, target, bearer)
	free.read("/v1/data/stations/"+stationOne+"/prices/history?fuel_product=GASOLINE_REGULAR").Want(http.StatusOK).
		Is("history_floor_date", utcDay(-28), "items.0.amount_milli_brl", 5790, "items.1.amount_milli_brl", 5690, "next_cursor", "")
	// Ten calls a minute with a burst of five: the sixth in a row waits.
	for range 4 {
		free.read("/v1/data/usage").Want(http.StatusOK).Is("plan", "developer", "calls_limit", 1000, "rate_limit_per_min", 10)
	}
	refused := free.read("/v1/data/usage")
	refused.Refused(http.StatusTooManyRequests, "api.rate_limited")
	if refused.Header.Get("Retry-After") == "" {
		t.Errorf("a refusal for speed does not say when to return")
	}

	_, narrow := c.issue([]string{"stations.read"}, []string{})
	stationsOnly := newBuyer(t, target, narrow)
	stationsOnly.read("/v1/data/stations/"+stationOne).Want(http.StatusOK).Is("station.display_name", "Posto Ensaio 1")
	stationsOnly.read("/v1/data/stations/"+stationOne+"/prices").Refused(http.StatusForbidden, "api.scope_denied")
	c.call("keys/issue", Body{"label": "third", "scopes": allScopes, "ip_allowlist": []string{}, "expires_days": 30}).Refused(http.StatusForbidden, "developer.forbidden")
	newBuyer(t, target, "abv_wrong").read("/v1/data/datasets").Refused(http.StatusUnauthorized, "api.unauthorized")
	c.call("billing/portal", nil).Refused(http.StatusConflict, "developer.conflict")

	business := target.Stack.Commercial["business"]
	c.call("billing/status", nil).Want(http.StatusOK).Is("plan", "developer", "state", "none", "active", false)
	sale := business.NewSale(t, c.call("billing/checkout", Body{"plan_code": "business"}).Want(http.StatusOK).Text("url"))
	sale.DeliverForged(c.Client, sale.Paid()[2])
	c.call("billing/status", nil).Want(http.StatusOK).Is("plan", "developer", "state", "pending", "active", false)
	sale.Deliver(c.Client, sale.Paid()...)
	c.call("billing/status", nil).Want(http.StatusOK).Is("plan", "business", "state", "active", "active", true, "can_manage", true)
	c.call("billing/portal", nil).Want(http.StatusOK).Is("url", "https://billing.stripe.com/p/login/test_api")

	paidKey, paidBearer := c.issue(allScopes, []string{})
	paid := newBuyer(t, target, paidBearer)
	readEveryOperation(t, target, paid)

	// The counter answers from the database shortly after the last call.
	Eventually(t, 10*time.Second, "the usage does not count the calls", func() bool {
		return c.call("usage/read", nil).Want(http.StatusOK).Is("plan", "business", "calls_limit", 150000).Number("calls_used") >= paid.units
	})
	paid.read("/v1/data/usage").Want(http.StatusOK).Is("plan", "business", "calls_used", paid.units, "rate_limit_per_min", 300)

	rotated := c.call("keys/rotate", rotation(paidKey)).Want(http.StatusOK)
	newBuyer(t, target, rotated.Text("bearer")).read("/v1/data/datasets").Want(http.StatusOK)
	paid.read("/v1/data/datasets").Want(http.StatusOK) // both keys work during the overlap

	_, fenced := c.issue([]string{"stations.read"}, []string{"203.0.113.0/24"})
	newBuyer(t, target, fenced).read("/v1/data/stations/"+stationOne).Refused(http.StatusForbidden, "api.ip_not_allowed")

	otherAccount(t, target, paidKey)

	sale.Deliver(c.Client, sale.Refunded())
	c.call("billing/status", nil).Want(http.StatusOK).Is("plan", "developer", "active", false)
	paid.read("/v1/data/stations/"+stationOne+"/prices/history").Want(http.StatusOK).Is("history_floor_date", utcDay(-28))
	for _, key := range []string{freeKey, paidKey, rotated.Text("key.id")} {
		c.call("keys/revoke", Body{"key_id": key}).Want(http.StatusNoContent)
	}
	paid.read("/v1/data/datasets").Refused(http.StatusUnauthorized, "api.unauthorized")
}

// otherAccount buys with the events in reverse order, and never reaches the
// keys of the first customer.
func otherAccount(t T, target *Target, foreignKey string) {
	c := newConsole(t, target)
	c.createWorkspace("Outro ensaio")
	c.call("keys/revoke", Body{"key_id": foreignKey}).Refused(http.StatusNotFound, "developer.not_found")
	c.call("keys/rotate", rotation(foreignKey)).Refused(http.StatusNotFound, "developer.not_found")
	c.call("keys/allowlist", Body{"key_id": foreignKey, "ip_allowlist": []string{}}).Refused(http.StatusConflict, "developer.conflict")
	c.call("keys/list", nil).Want(http.StatusOK).Is("keys", []any{})
	sale := target.Stack.Commercial["starter"].NewSale(t, c.call("billing/checkout", Body{"plan_code": "starter"}).Want(http.StatusOK).Text("url"))
	sale.Deliver(c.Client, Reversed(sale.Paid())...)
	c.call("billing/status", nil).Want(http.StatusOK).Is("plan", "starter", "state", "active", "active", true)
}

func rotation(key string) Body {
	return Body{"key_id": key, "label": "rotated", "scopes": allScopes, "ip_allowlist": []string{}, "overlap_hours": 1}
}

func utcDay(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format(time.DateOnly) }

// readEveryOperation calls each operation of the contract and compares the
// answers with the seeded directory.
func readEveryOperation(t T, target *Target, b *buyer) {
	t.Helper()
	b.read("/v1/data/datasets").Want(http.StatusOK).Is("items.0.key", "anp-stations-registry", "items.1.key", "anp-official-prices")
	same(t, "revisions", b.walk("/v1/data/revisions?", 2, "revision_id"),
		currentRevision, "c0000000-0000-4000-8000-000000000004", "c0000000-0000-4000-8000-000000000003", "c0000000-0000-4000-8000-000000000002", "c0000000-0000-4000-8000-000000000001")
	b.read("/v1/data/revisions?limit=1").Want(http.StatusOK).Is("items.0.survey_week_start", daysAgo(15), "items.0.survey_week_end", daysAgo(9),
		"items.0.station_count", 7, "items.0.source_url", "https://source.test.invalid/survey-5.xlsx")

	mt := make([]string, 0, 7)
	for n := 1; n <= 7; n++ {
		mt = append(mt, stationID(n))
	}
	same(t, "stations of MT", b.walk("/v1/data/stations?state=MT", 3, "station_id"), mt...)
	same(t, "stations by name", b.walk("/v1/data/stations?q=ensaio+8", 5, "station_id"), stationID(8))
	same(t, "changes", b.walk("/v1/data/stations/changes?state=MT&since="+utcDay(-10)+"T00:00:00Z", 3, "station_id"), mt...)
	same(t, "stations near", b.walk("/v1/data/stations/nearby?lat=-15.60&lon=-56.10&radius_m=1500", 1, "station_id"), stationID(1), stationID(2))
	b.read("/v1/data/stations/nearby?lat=-15.60&lon=-56.10&radius_m=1500").Want(http.StatusOK).Is("items.0.distance_m", 0)
	for _, path := range []string{"/v1/data/stations/" + stationOne, "/v1/data/stations/by-cnpj/11222333000181"} {
		b.read(path).Want(http.StatusOK).Is("station.station_id", stationOne, "station.cnpj_normalized", "11222333000181", "station.legal_name", "Ensaio Combustiveis Ltda",
			"station.municipality_code", cityCuiaba, "station.state", "MT", "station.coordinates.lat", -15.6, "station.coordinates.lon", -56.1)
	}
	b.read("/v1/data/stations/"+stationID(99)).Refused(http.StatusNotFound, "api.not_found")

	b.read("/v1/data/stations/"+stationOne+"/prices").Want(http.StatusOK).Is(
		"items.0.fuel_product", "ETHANOL", "items.0.official.amount_milli_brl", 4000,
		"items.1.fuel_product", "GASOLINE_REGULAR", "items.1.official.amount_milli_brl", 5790, "items.1.official.revision_id", currentRevision,
		"items.1.official.collected_on", daysAgo(11), "items.1.official.raw_price_text", "5,79")
	// The business plan reads 24 months: everything but the oldest survey.
	history := "/v1/data/stations/" + stationOne + "/prices/history?fuel_product=GASOLINE_REGULAR"
	same(t, "history", b.walk(history, 2, "collected_on"), daysAgo(11), daysAgo(18), daysAgo(102), daysAgo(402))
	b.read(history).Want(http.StatusOK).Is("items.2.amount_milli_brl", 5490, "items.3.amount_milli_brl", 5190)

	// 5.790 to 6.290 in Cuiabá is a mean of 6.040; Sorriso raises the state to
	// 42.830 / 7. Four stations are too few for ethanol.
	b.read("/v1/data/benchmarks/municipalities/"+cityCuiaba+"?fuel_product=GASOLINE_REGULAR").Want(http.StatusOK).Is("revision_id", currentRevision,
		"items.0.station_count", 6, "items.0.mean_milli_brl", 6040, "items.0.min_milli_brl", 5790, "items.0.max_milli_brl", 6290, "items.0.spread_milli_brl", 500)
	b.read("/v1/data/benchmarks/states/MT").Want(http.StatusOK).Is("items.0.fuel_product", "ETHANOL", "items.0.readiness", "INSUFFICIENT_SAMPLE", "items.0.mean_milli_brl", nil,
		"items.1.station_count", 7, "items.1.mean_milli_brl", 6119, "items.1.sum_milli_brl", 42830)
	b.read("/v1/data/benchmarks/ranking?fuel_product=GASOLINE_REGULAR&state=MT&limit=3").Want(http.StatusOK).Is("revision_id", currentRevision,
		"items.0.station_id", stationID(1), "items.0.amount_milli_brl", 5790, "items.1.station_id", stationID(2), "items.2.amount_milli_brl", 5990)

	readRoadOperations(t, b)

	b.read("/v1/data/sandbox/stations").Want(http.StatusOK).Is("sandbox", true)
	b.read("/v1/data/sandbox/stations/00000000-0000-4000-8000-000000000101/prices").Want(http.StatusOK).Is("sandbox", true, "items.1.official.amount_milli_brl", 5899)
	b.read("/v1/data/sandbox/benchmarks/states/MT").Want(http.StatusOK).Is("sandbox", true, "code", "MT")
	b.read("/v1/data/usage").Want(http.StatusOK).Is("plan", "business")
	if unused := target.Contract.Unused(); len(unused) > 0 {
		t.Errorf("operations of the contract without a right answer: %v", unused)
	}
}

func readRoadOperations(t T, b *buyer) {
	t.Helper()
	tolls := b.walk("/v1/data/tolls?state=MT", 10, "id")
	seen := map[string]bool{}
	for _, id := range tolls {
		if seen[id] {
			t.Errorf("toll %s came twice", id)
		}
		seen[id] = true
	}
	if len(tolls) < 11 {
		t.Fatalf("only %d tolls in MT", len(tolls))
	}
	b.read("/v1/data/tolls/"+tolls[0]).Want(http.StatusOK).Is("toll.id", tolls[0], "toll.uf", "MT")
	b.read("/v1/data/vehicles/consumption?limit=1").Want(http.StatusOK).Text("items.0.model")
	b.read("/v1/data/energy/tariffs").Want(http.StatusOK)

	// 10 km per litre at R$ 6.00, and the parts add up to the total.
	trip := b.read("/v1/data/trips/cost?from=" + cityCuiaba + "&to=5107925&vehicle=CAR&km_l_tenths=100&price_milli=6000").Want(http.StatusOK)
	meters := trip.Number("distance_m")
	if meters < 350_000 || meters > 450_000 {
		t.Errorf("Cuiabá to Sorriso is %d m", meters)
	}
	fuel := rounded(meters*6000, 100*1000)
	trip.Is("energy.volume_milli", rounded(meters*10, 100), "energy.cost", fuel, "total", fuel+trip.Number("toll.amount"), "toll.unknown", 0)

	// The floor of the quote is the published table applied to 1000 km.
	floor := b.read("/v1/data/freight/floor").Want(http.StatusOK).Is("tables.0.code", "A", "tables.0.rows.0.cargo", "SOLID_BULK")
	moving := rounded(1_000_000*floor.Number("tables.0.rows.0.axles.6.ccd_e4"), 100_000)
	loading := floor.Number("tables.0.rows.0.axles.6.cc")
	b.read("/v1/data/freight/quote?distance_km=1000&axles=6&cargo=SOLID_BULK&toll=1234").Want(http.StatusOK).
		Is("table", "A", "displacement", moving, "loading", loading, "floor", moving+loading, "toll", 1234, "total", moving+loading+1234)
	b.read("/v1/data/freight/quote?distance_km=1000&cargo=SOLID_BULK").Refused(http.StatusBadRequest, "api.invalid_parameter")
}

func rounded(value, by int64) int64 { return (value + by/2) / by }

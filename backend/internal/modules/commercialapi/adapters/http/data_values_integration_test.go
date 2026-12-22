//go:build integration

package http

import (
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
)

// rows decodes the items of an answer.
func rows(body map[string]any) []map[string]any {
	items := body["items"].([]any)
	out := make([]map[string]any, len(items))
	for i, item := range items {
		out[i] = item.(map[string]any)
	}
	return out
}

// has compares the named fields only, so that a failure names the field.
func has(t *testing.T, where string, got, want map[string]any) {
	t.Helper()
	for name, value := range want {
		if encoded(t, got[name]) != encoded(t, value) {
			t.Errorf("%s: %s = %v, want %v", where, name, got[name], value)
		}
	}
}

func (a *dataAPI) refused(path string, status int, code string) {
	a.Helper()
	got, body := a.get(path)
	if got != status || body["error"].(map[string]any)["code"] != code {
		a.Errorf("%s: %d %v, want %d %s", path, got, body, status, code)
	}
}

// run makes a's checks fail the subtest instead of its parent.
func (a *dataAPI) run(name string, check func(*testing.T)) {
	parent := a.T
	defer func() { a.T = parent }()
	parent.Run(name, func(t *testing.T) {
		a.T = t
		check(t)
	})
}

// Every data query answers the seeded values, inside the published contract.
func TestDataQueriesAnswerTheSeededValues(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	day := func(date string) time.Time {
		parsed, err := time.Parse(time.DateOnly, date)
		if err != nil {
			t.Fatal(err)
		}
		return parsed
	}
	created := a.now.AddDate(0, 0, -2).Add(123456 * time.Microsecond)
	sol := a.station(1, "POSTO SOL", "3550308", "SP", created)
	a.exec(`UPDATE directory_stations SET legal_name = 'SOL COMBUSTIVEIS LTDA', address_source = 'anp',
		address = '{"city": "São Paulo", "street": "Rua Um", "number": "10"}' WHERE id = $1`, sol)
	a.exec(`INSERT INTO directory_identifiers (id, station_id, kind, normalized_value) VALUES ($1, $2, 'CNPJ', '11222333000181')`, uid("cnpj", 1), sol)
	a.exec(`INSERT INTO directory_identifiers (id, station_id, kind, normalized_value, valid_to) VALUES ($1, $2, 'CNPJ', '99888777000166', now())`, uid("cnpj", 2), sol)
	a.locate(sol, -23.55, -46.63, "anp-reported")
	lua := a.station(2, "POSTO LUA", "3550308", "SP", created)
	a.locate(lua, -23.56, -46.63, "address-point")
	mar := a.station(3, "POSTO MAR", "3509502", "SP", created)
	a.locate(mar, -23.55, -46.64, "osm-mapped")
	rio := a.station(4, "POSTO RIO", "4106902", "PR", created)
	bare := a.station(5, "POSTO SEM PRECO", "4106902", "PR", created)

	older := a.week(1, day("2026-12-06"), "published", true, nil)
	first := a.week(2, day("2026-12-13"), "published", true, nil)
	a.price(older, sol, "GASOLINE_REGULAR", "L", 5700, day("2026-12-08"))
	a.price(first, sol, "GASOLINE_REGULAR", "L", 9999, day("2026-12-15"))
	latest := a.week(3, day("2026-12-13"), "published", true, &first)
	a.price(latest, sol, "GASOLINE_REGULAR", "L", 5990, day("2026-12-15"))
	a.price(latest, sol, "GASOLINE_REGULAR", "L", 5890, day("2026-12-17"))
	a.price(latest, sol, "CNG", "M3", 4555, day("2026-12-17"))
	a.price(latest, lua, "GASOLINE_REGULAR", "L", 5890, day("2026-12-16"))
	a.price(latest, mar, "GASOLINE_REGULAR", "L", 5790, day("2026-12-16"))
	a.price(latest, rio, "GASOLINE_REGULAR", "L", 6100, day("2026-12-16"))
	review := a.week(4, day("2026-12-20"), "needs-review", false, nil)
	a.price(review, sol, "GASOLINE_REGULAR", "L", 1, day("2026-12-21"))

	a.run("datasets", func(t *testing.T) {
		items := rows(a.ok("/v1/data/datasets"))
		if len(items) != 2 {
			t.Fatal(items)
		}
		has(t, "registry", items[0], map[string]any{"key": "anp-stations-registry", "rights_status": "RIGHTS_PENDING", "source_codes": []string{"S-ESP-01"}, "attribution": "Fonte: ANP"})
		has(t, "prices", items[1], map[string]any{"key": "anp-official-prices", "rights_status": "RIGHTS_PENDING", "source_codes": []string{"S-ESP-02"}})
	})

	a.run("revisions", func(t *testing.T) {
		items := rows(a.ok("/v1/data/revisions"))
		if len(items) != 2 {
			t.Fatal("only the revision in force of each week belongs here", items)
		}
		has(t, "newest", items[0], map[string]any{
			"revision_id": latest, "survey_week_start": "2026-12-13", "survey_week_end": "2026-12-19", "published_at": "2026-12-19T05:00:00Z",
			"source_url": "https://www.gov.br/anp/week-3.xlsx", "source_checksum": "sha256:0000000000000000000000000000000000000000000000000000000000000003",
			"parser_version": "v1", "station_count": 4,
		})
		has(t, "older", items[1], map[string]any{"revision_id": older, "station_count": 1})
	})

	full := map[string]any{
		"station_id": sol, "cnpj_normalized": "11222333000181", "display_name": "POSTO SOL", "legal_name": "SOL COMBUSTIVEIS LTDA",
		"address_source": "anp", "address": map[string]any{"city": "São Paulo", "street": "Rua Um", "number": "10"},
		"municipality_code": "3550308", "state": "SP", "status": "active", "location_quality": "anp-reported",
		"coordinates": map[string]any{"lat": -23.55, "lon": -46.63}, "created_at": created.Format(time.RFC3339), "attribution": "Fonte: ANP",
	}
	a.run("station", func(t *testing.T) {
		has(t, "by id", a.ok("/v1/data/stations/" + sol)["station"].(map[string]any), full)
		has(t, "by CNPJ", a.ok("/v1/data/stations/by-cnpj/11222333000181")["station"].(map[string]any), full)
		has(t, "bare", a.ok("/v1/data/stations/" + bare)["station"].(map[string]any), map[string]any{
			"cnpj_normalized": nil, "legal_name": nil, "address_source": nil, "address": map[string]any{}, "location_quality": "unknown", "coordinates": nil,
		})
		a.refused("/v1/data/stations/"+uid("station", 99), http.StatusNotFound, "api.not_found")
		a.refused("/v1/data/stations/not-an-id", http.StatusBadRequest, "api.invalid_parameter")
		a.refused("/v1/data/stations/by-cnpj/99888777000166", http.StatusNotFound, "api.not_found") // No longer valid.
		a.refused("/v1/data/stations/by-cnpj/123", http.StatusBadRequest, "api.invalid_parameter")
	})

	a.run("search", func(t *testing.T) {
		for path, want := range map[string][]string{
			"/v1/data/stations?state=PR":                  {rio, bare},
			"/v1/data/stations?municipality_code=3509502": {mar},
			"/v1/data/stations?q=sol":                     {sol},
			"/v1/data/stations?q=combustiveis&state=SP":   {sol},
			"/v1/data/stations?q=sol&state=PR":            {},
		} {
			got := map[any]bool{}
			for _, row := range rows(a.ok(path)) {
				got[row["station_id"]] = true
			}
			if len(got) != len(want) {
				t.Errorf("%s: %v", path, got)
			}
			for _, id := range want {
				if !got[id] {
					t.Errorf("%s: %s is missing", path, id)
				}
			}
		}
		has(t, "row", rows(a.ok("/v1/data/stations?q=sol"))[0], full)
		a.refused("/v1/data/stations?state=XX", http.StatusBadRequest, "api.invalid_parameter")
		a.refused("/v1/data/stations?q=s", http.StatusBadRequest, "api.invalid_parameter")
		a.refused("/v1/data/stations?limit=101", http.StatusBadRequest, "api.invalid_parameter")
	})

	a.run("nearby", func(t *testing.T) {
		items := rows(a.ok("/v1/data/stations/nearby?lat=-23.55&lon=-46.63&radius_m=1100"))
		if len(items) != 2 {
			t.Fatal(items)
		}
		has(t, "here", items[0], map[string]any{"station_id": sol, "distance_m": 0, "location_quality": "anp-reported", "cnpj_normalized": "11222333000181"})
		has(t, "west", items[1], map[string]any{"station_id": mar, "location_quality": "osm-mapped"})
		// 0.01 degree of longitude at 23.55 south on the WGS 84 ellipsoid.
		if meters := items[1]["distance_m"].(float64); math.Abs(meters-1021.1) > 1 {
			t.Error("distance", meters)
		}
		if wider := rows(a.ok("/v1/data/stations/nearby?lat=-23.55&lon=-46.63&radius_m=1200")); len(wider) != 3 || wider[2]["station_id"] != lua {
			t.Error("wider", wider)
		}
		a.refused("/v1/data/stations/nearby?lat=-23.55&lon=-46.63&radius_m=99", http.StatusBadRequest, "api.invalid_parameter")
		a.refused("/v1/data/stations/nearby?lat=NaN&lon=-46.63", http.StatusBadRequest, "api.invalid_parameter")
	})

	a.run("changes", func(t *testing.T) {
		body := a.ok("/v1/data/stations/changes?state=PR&since=2026-12-20T00:00:00Z")
		if items := rows(body); len(items) != 2 || items[0]["created_at"] != created.Format(time.RFC3339) || body["since"] != "2026-12-20T00:00:00Z" {
			t.Fatal(body)
		}
		if items := rows(a.ok("/v1/data/stations/changes?since=2026-12-21T00:00:00Z")); len(items) != 0 {
			t.Fatal(items)
		}
		a.refused("/v1/data/stations/changes?since=yesterday", http.StatusBadRequest, "api.invalid_parameter")
	})

	a.run("prices", func(t *testing.T) {
		items := rows(a.ok("/v1/data/stations/" + sol + "/prices"))
		if len(items) != 3 {
			t.Fatal(items)
		}
		has(t, "gas", items[0], map[string]any{"fuel_product": "CNG", "unit": "M3", "condition": map[string]any{"kind": "STANDARD", "qualifier_id": nil}})
		has(t, "newest", items[1]["official"].(map[string]any), map[string]any{
			"source": "ANP", "amount_milli_brl": 5890, "currency": "BRL", "collected_on": "2026-12-17", "raw_price_text": "5,890",
			"survey_week_start": "2026-12-13", "survey_week_end": "2026-12-19", "revision_id": latest,
			"source_url": "https://www.gov.br/anp/week-3.xlsx", "source_checksum": "sha256:0000000000000000000000000000000000000000000000000000000000000003",
		})
		has(t, "same week", items[2]["official"].(map[string]any), map[string]any{"amount_milli_brl": 5990, "collected_on": "2026-12-15"})
		if only := rows(a.ok("/v1/data/stations/" + sol + "/prices?fuel_product=CNG")); len(only) != 1 {
			t.Error(only)
		}
		if none := rows(a.ok("/v1/data/stations/" + bare + "/prices")); len(none) != 0 {
			t.Error(none)
		}
		a.refused("/v1/data/stations/"+sol+"/prices?fuel_product=WATER", http.StatusBadRequest, "api.invalid_parameter")
		a.refused("/v1/data/stations/"+uid("station", 99)+"/prices", http.StatusNotFound, "api.not_found")
	})

	a.run("history", func(t *testing.T) {
		path := "/v1/data/stations/" + sol + "/prices/history"
		body := a.ok(path + "?fuel_product=GASOLINE_REGULAR")
		items := rows(body)
		if len(items) != 4 || body["history_floor_date"] != nil {
			t.Fatal(body)
		}
		has(t, "newest", items[0], map[string]any{
			"revision_id": latest, "survey_week_start": "2026-12-13", "survey_week_end": "2026-12-19", "collected_on": "2026-12-17",
			"fuel_product": "GASOLINE_REGULAR", "unit": "L", "amount_milli_brl": 5890, "currency": "BRL", "raw_price_text": "5,890",
			"source_url": "https://www.gov.br/anp/week-3.xlsx", "source_checksum": "sha256:0000000000000000000000000000000000000000000000000000000000000003",
		})
		has(t, "oldest", items[3], map[string]any{"revision_id": older, "collected_on": "2026-12-08", "amount_milli_brl": 5700})
		// The corrected week keeps the replaced revision; current tells them apart.
		for _, item := range items {
			has(t, "revision", item, map[string]any{"current": item["revision_id"] != first})
			if replaced := item["amount_milli_brl"] == float64(9999); replaced != (item["revision_id"] == first) {
				t.Error("price of another revision", item)
			}
		}
		if part := rows(a.ok(path + "?from=2026-12-08&to=2026-12-15&fuel_product=GASOLINE_REGULAR")); len(part) != 3 {
			t.Error(part)
		}
		a.refused(path+"?from=08-12-2026", http.StatusBadRequest, "api.invalid_parameter")
		a.refused("/v1/data/stations/"+uid("station", 99)+"/prices/history", http.StatusNotFound, "api.not_found")
	})

	a.run("ranking", func(t *testing.T) {
		tied := []string{sol, lua}
		if sol > lua {
			tied = []string{lua, sol}
		}
		body := a.ok("/v1/data/benchmarks/ranking?fuel_product=GASOLINE_REGULAR")
		has(t, "envelope", body, map[string]any{"revision_id": latest, "survey_week_start": "2026-12-13", "survey_week_end": "2026-12-19",
			"source_url": "https://www.gov.br/anp/week-3.xlsx", "fuel_product": "GASOLINE_REGULAR"})
		items := rows(body)
		if len(items) != 4 {
			t.Fatal(items)
		}
		// Each station once, with its newest price: sol answers 5890, not 5990.
		for i, want := range []map[string]any{
			{"station_id": mar, "amount_milli_brl": 5790, "display_name": "POSTO MAR", "municipality_code": "3509502", "state": "SP", "currency": "BRL", "unit": "L", "collected_on": "2026-12-16"},
			{"station_id": tied[0], "amount_milli_brl": 5890}, {"station_id": tied[1], "amount_milli_brl": 5890},
			{"station_id": rio, "amount_milli_brl": 6100},
		} {
			has(t, "row", items[i], want)
		}
		if city := rows(a.ok("/v1/data/benchmarks/ranking?fuel_product=GASOLINE_REGULAR&state=SP&municipality_code=3550308&limit=1")); len(city) != 1 || city[0]["station_id"] != tied[0] {
			t.Error(city)
		}
		a.refused("/v1/data/benchmarks/ranking", http.StatusBadRequest, "api.invalid_parameter")
	})

	a.run("benchmark", func(t *testing.T) {
		items := rows(a.ok("/v1/data/benchmarks/states/SP?fuel_product=GASOLINE_REGULAR"))
		if len(items) != 1 {
			t.Fatal(items)
		}
		has(t, "state", items[0], map[string]any{"readiness": "INSUFFICIENT_SAMPLE", "station_count": 3, "observation_count": 4, "mean_milli_brl": nil})
		a.ok("/v1/data/benchmarks/municipalities/3550308")
	})

	a.run("usage", func(t *testing.T) {
		if used := a.ok("/v1/data/usage")["calls_used"].(float64); used < 20 {
			t.Error("calls", used)
		}
	})

	// Correcting an older week changes the series at once, cached or not.
	a.run("correction", func(t *testing.T) {
		path := "/v1/data/stations/" + sol + "/prices/history?to=2026-12-12"
		if items := rows(a.ok(path)); len(items) != 1 || items[0]["current"] != true {
			t.Fatal(items)
		}
		a.price(a.week(5, day("2026-12-06"), "published", true, &older), sol, "GASOLINE_REGULAR", "L", 5701, day("2026-12-08"))
		items := rows(a.ok(path))
		if len(items) != 2 {
			t.Fatal(items)
		}
		for _, item := range items {
			has(t, "corrected", item, map[string]any{"current": item["amount_milli_brl"] == float64(5701)})
		}
	})

	// A withdrawn source stops at once, also for answers already cached.
	a.run("withdrawn", func(t *testing.T) {
		a.ok("/v1/data/stations/" + sol)
		a.exec(`INSERT INTO enterprise_data_source_reviews (source_code, source_digest, revision, status, decision_ref)
			VALUES ('S-ESP-01', 'sha256:0000000000000000000000000000000000000000000000000000000000000000', 1, 'WITHDRAWN', 'TEST-OBJ-1')`)
		for _, path := range []string{"/v1/data/stations/" + sol, "/v1/data/stations?q=sol", "/v1/data/stations/by-cnpj/11222333000181",
			"/v1/data/stations/changes", "/v1/data/stations/nearby?lat=-23.55&lon=-46.63"} {
			a.refused(path, http.StatusServiceUnavailable, "api.source_withdrawn")
		}
		has(t, "registry", rows(a.ok("/v1/data/datasets"))[0], map[string]any{"rights_status": "WITHDRAWN"})
		a.ok("/v1/data/stations/" + sol + "/prices")
	})
}

// Official names of one-person companies often end with the owner's CPF,
// which no public surface shows (B-BR-017).
func TestDataAnswersNeverCarryAPersonalCPF(t *testing.T) {
	a := newDataAPI(t, domain.PlanScale)
	id := a.station(1, "MARIA EXEMPLO 00000000191", "3550308", "SP", a.now)
	a.exec(`UPDATE directory_stations SET legal_name = 'MARIA EXEMPLO 000.000.001-91' WHERE id = $1`, id)
	a.exec(`INSERT INTO directory_identifiers (id, station_id, kind, normalized_value) VALUES ($1, $2, 'CNPJ', '11222333000181')`, uid("cnpj", 1), id)
	a.locate(id, -23.55, -46.63, "reviewed")
	only := a.station(2, "00000000191", "3550308", "SP", a.now)
	a.price(a.week(1, firstWeek, "published", true, nil), id, "ETHANOL", "L", 4000, firstWeek)

	want := map[string]any{"display_name": "MARIA EXEMPLO", "legal_name": "MARIA EXEMPLO"}
	has(t, "by id", a.ok("/v1/data/stations/" + id)["station"].(map[string]any), want)
	has(t, "by CNPJ", a.ok("/v1/data/stations/by-cnpj/11222333000181")["station"].(map[string]any), want)
	has(t, "search", rows(a.ok("/v1/data/stations?q=maria"))[0], want)
	has(t, "nearby", rows(a.ok("/v1/data/stations/nearby?lat=-23.55&lon=-46.63"))[0], want)
	for _, row := range rows(a.ok("/v1/data/stations/changes")) {
		if row["station_id"] == id {
			has(t, "changes", row, want)
		}
	}
	has(t, "ranking", rows(a.ok("/v1/data/benchmarks/ranking?fuel_product=ETHANOL"))[0], map[string]any{"display_name": "MARIA EXEMPLO"})
	has(t, "nothing left", a.ok("/v1/data/stations/" + only)["station"].(map[string]any), map[string]any{"display_name": "Posto", "legal_name": nil})
}

//go:build integration

package main

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	roadcost "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/config"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

// healthWorld runs the check of the worker on the login of the release script. One
// server plays the sources: every request goes to it, whatever its address is.
type healthWorld struct {
	*testing.T
	admin, pool *pgxpool.Pool
	cfg         config.Config
	now         time.Time

	mu    sync.Mutex
	pages map[string]string // by address; a missing one is a 404
	asked []string
}

func newHealthWorld(t *testing.T, today string) *healthWorld {
	f := orgtest.New(t)
	role, secret := f.ProvisionScriptRole(t)
	now, err := time.Parse(time.DateOnly, today)
	if err != nil {
		t.Fatal(err)
	}
	w := &healthWorld{
		T: t, admin: f.Admin, pool: f.ScriptRuntimePool(t, role, secret, 3), now: now.Add(sourceCheckHour),
		cfg: config.Config{
			ANPDiscoveryEnabled: true, RoadCostsEnabled: true, ChargingReadsEnabled: true, QualityReadsEnabled: true,
			QualityImportsEnabled: true, QualityDiscoveryEnabled: true, QualitySanctionsDiscoveryEnabled: true,
			QualityEnforcementImportsEnabled: true, QualityEnforcementDiscoveryEnabled: true,
		},
		pages: map[string]string{},
	}
	for _, one := range sourcehealth.Sources() {
		if one.Ask != nil {
			w.pages[one.Ask.URL] = one.Ask.Marker + " and more"
		}
	}
	w.pages[address(sourcehealth.WeatherAlerts)] = `{"hoje":[],"futuro":[]}`
	w.pages[address(sourcehealth.Charging)] = commit(known().Revision, "2026-04-22T10:59:34Z")
	w.pages[source.ANPListingURL] = surveyPage("2026-12-13")
	return w
}

func address(id string) string {
	all := sourcehealth.Sources()
	return all[slices.IndexFunc(all, func(s sourcehealth.Source) bool { return s.ID == id })].Ask.URL
}

func known() sourcehealth.Edition {
	all := sourcehealth.Sources()
	return *all[slices.IndexFunc(all, func(s sourcehealth.Source) bool { return s.ID == sourcehealth.Charging })].Known
}

func commit(sha, at string) string {
	return fmt.Sprintf(`[{"sha":%q,"commit":{"committer":{"date":%q}}}]`, sha, at)
}

// surveyPage is the ANP page with the file of each week, given by its Sunday.
func surveyPage(sundays ...string) string {
	page := ""
	for _, sunday := range sundays {
		start, _ := time.Parse(time.DateOnly, sunday)
		page += "<p>" + start.Format("02/01/2006") + " a " + start.AddDate(0, 0, 6).Format("02/01/2006") + `</p><a href="` + weekFile(sunday) + `">Preços por posto</a>`
	}
	return page
}

func weekFile(sunday string) string {
	start, _ := time.Parse(time.DateOnly, sunday)
	return source.ANPFilesBase + start.Format("2006/") + "revendas_lpc_" + sunday + "_" + start.AddDate(0, 0, 6).Format(time.DateOnly) + ".xlsx"
}

func (w *healthWorld) RoundTrip(r *http.Request) (*http.Response, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, r.URL.String())
	answer := httptest.NewRecorder()
	if page, ok := w.pages[r.URL.String()]; ok {
		_, _ = io.WriteString(answer, page)
	} else {
		answer.WriteHeader(http.StatusNotFound)
	}
	return answer.Result(), nil
}

func (w *healthWorld) exec(query string, args ...any) {
	w.Helper()
	if _, err := w.admin.Exec(w.Context(), query, args...); err != nil {
		w.Fatal(err)
	}
}

// week publishes one survey week, given by its Sunday, with one mean price of S10.
func (w *healthWorld) week(sunday, sourceURL string, dieselMilli int) {
	w.Helper()
	w.exec(`WITH run AS (
			INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status, finished_at)
			VALUES (gen_random_uuid(), $2, 'sha256:' || md5($1), 'test', 'completed', now()) RETURNING id
		), revision AS (
			INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, published_at, status)
			SELECT gen_random_uuid(), id, $1::date, $1::date + 6, now(), 'published' FROM run RETURNING id, survey_start, survey_end
		), pointer AS (
			INSERT INTO official_current_revisions (survey_start, survey_end, revision_id) SELECT survey_start, survey_end, id FROM revision
		), origin AS (
			INSERT INTO official_city_week_sources (revision_id, source_checksum, unknown_city_rows, station_count)
			SELECT id, 'sha256:' || md5($1), 0, 3 FROM revision
		)
		INSERT INTO official_city_weeks (revision_id, municipality_code, fuel_product, unit, station_count, observation_count, sum_milli_brl, min_milli_brl, max_milli_brl)
		SELECT id, city, 'DIESEL_S10', 'L', stations, stations, stations * $3::bigint, $3, $3 FROM revision, (VALUES ('3550308', 2), ('5103403', 1)) AS c(city, stations)`,
		sunday, sourceURL, dieselMilli)
}

// hold leaves a week whose file was refused.
func (w *healthWorld) hold(sunday, checksum, code string) {
	w.Helper()
	w.exec(`WITH run AS (
			INSERT INTO official_import_runs (id, source_url, source_checksum, parser_version, status, finished_at, error_summary)
			VALUES (gen_random_uuid(), $2, $3, 'anp-v1', 'failed', now(),
				jsonb_build_object('findings', jsonb_build_array(jsonb_build_object('code', $4::text)))) RETURNING id
		)
		INSERT INTO official_revisions (id, import_run_id, survey_start, survey_end, status) SELECT gen_random_uuid(), id, $1::date, $1::date + 6, 'failed' FROM run`,
		sunday, weekFile(sunday), checksum, code)
}

// published leaves one current revision of a quality stream.
func (w *healthWorld) published(origin, stream, edition, day string) {
	w.Helper()
	w.exec(`WITH edition AS (
			INSERT INTO quality_editions (id, source, stream, edition) VALUES (gen_random_uuid(), $1, $2, $3) RETURNING id
		), revision AS (
			INSERT INTO quality_revisions (id, edition_id, status, published_at) SELECT gen_random_uuid(), id, 'published', $4::timestamptz FROM edition RETURNING id
		), origin AS (
			INSERT INTO quality_revision_provenance (revision_id, provenance_state, input, accepted, duplicates, quarantined, manifest_hash, publication_key)
			SELECT id, 'VERIFIED', 1, 1, 0, 0, repeat('a', 64), encode(sha256($1::bytea), 'hex') FROM revision
		)
		INSERT INTO quality_current_revisions (source, stream, edition, revision_id) SELECT $1, $2, $3, id FROM revision`, origin, stream, edition, day+"T06:00:00Z")
}

func freightReference(t *testing.T) int {
	t.Helper()
	editions, err := roadcost.ReadEditions(snapshot.Dated)
	if err != nil {
		t.Fatal(err)
	}
	return int(editions.DieselMilli)
}

// check runs the job of the day and returns the state of every source.
func (w *healthWorld) check() map[string]sourcehealth.Check {
	w.Helper()
	w.mu.Lock()
	w.asked = nil
	w.mu.Unlock()
	job := sourceHealth(w.cfg, w.pool)
	job.Asker.Client.Transport = w
	job.Now = func() time.Time { return w.now }
	if err := job.Handle(w.Context(), jobs.Job{}); err != nil {
		w.Fatal(err)
	}
	listed, err := sourcehealth.List(w.Context(), w.pool)
	if err != nil {
		w.Fatal(err)
	}
	out := map[string]sourcehealth.Check{}
	for _, one := range listed {
		out[one.Source.ID] = one.Check
	}
	return out
}

func (w *healthWorld) nextDay() map[string]sourcehealth.Check {
	w.Helper()
	w.now = w.now.AddDate(0, 0, 1)
	return w.check()
}

func (w *healthWorld) want(checks map[string]sourcehealth.Check, id string, state sourcehealth.State, reason string) {
	w.Helper()
	if got := checks[id]; got.State != state || got.Reason != reason {
		w.Errorf("%s on %s: %s %q (%s), want %s %q", id, w.now.Format(time.DateOnly), got.State, got.Reason, got.Detail, state, reason)
	}
}

func (w *healthWorld) count(query string) (n int) {
	w.Helper()
	if err := w.admin.QueryRow(w.Context(), query).Scan(&n); err != nil {
		w.Fatal(err)
	}
	return n
}

// The survey stops, and the page goes on showing the last week: nobody else notices.
func TestASurveyThatStopsIsLate(t *testing.T) {
	w := newHealthWorld(t, "2026-11-18")
	w.pages[source.ANPListingURL] = surveyPage("2026-11-08")
	w.want(w.check(), sourcehealth.Survey, sourcehealth.Late, sourcehealth.ReasonNever)
	w.week("2026-11-08", weekFile("2026-11-08"), 6000)
	w.now = w.now.AddDate(0, 0, 7)
	checks := w.check()
	w.want(checks, sourcehealth.Survey, sourcehealth.Healthy, "")
	if got := checks[sourcehealth.Survey]; got.Edition != "2026-11-14" || !got.EditionOn.Equal(time.Date(2026, 11, 14, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("newest week %q, counted from %s", got.Edition, got.EditionOn)
	}
	w.now = time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC) // thirty days later
	w.want(w.check(), sourcehealth.Survey, sourcehealth.Late, sourcehealth.ReasonOld)
	// A page without any week is a change, whatever the age is.
	w.pages[source.ANPListingURL] = "<p>Página em manutenção</p>"
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Changed, sourcehealth.ReasonNoWeeks)
}

// The import of the night has one night for a new week.
func TestAListedWeekHasOneNightToArrive(t *testing.T) {
	w := newHealthWorld(t, "2026-12-18")
	w.week("2026-12-06", weekFile("2026-12-06"), 6000)
	w.pages[source.ANPListingURL] = surveyPage("2026-12-13", "2026-12-06")
	w.want(w.check(), sourcehealth.Survey, sourcehealth.Healthy, "")
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Late, sourcehealth.ReasonNewer)
	w.week("2026-12-13", weekFile("2026-12-13"), 6000)
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Healthy, "")
	if n := w.count("SELECT count(*) FROM job_queue"); n != 0 {
		t.Errorf("the check queued %d jobs", n)
	}
}

// Somebody repairs the import and checks again on the same day. Nobody is asked twice,
// so the page of the morning says nothing about the week that came after it.
func TestASecondCheckSeesTheWeekThatArrived(t *testing.T) {
	w := newHealthWorld(t, "2026-12-18")
	w.week("2026-12-06", weekFile("2026-12-06"), 6000)
	w.pages[source.ANPListingURL] = surveyPage("2026-12-13", "2026-12-06")
	w.check()
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Late, sourcehealth.ReasonNewer)
	w.want(w.check(), sourcehealth.Survey, sourcehealth.Late, sourcehealth.ReasonNewer)
	w.week("2026-12-13", weekFile("2026-12-13"), 6000)
	for range 2 {
		w.want(w.check(), sourcehealth.Survey, sourcehealth.Healthy, "")
		if n := w.askedOf(source.ANPListingURL); n != 0 {
			t.Errorf("the page was asked %d times more", n)
		}
	}
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Healthy, "")
}

func TestAHeldWeekWaitsForAPerson(t *testing.T) {
	w := newHealthWorld(t, "2026-12-18")
	w.week("2026-12-06", weekFile("2026-12-06"), 6000)
	sheet := "sha256:" + strings.Repeat("ab", 32)
	w.hold("2026-12-13", sheet, "quarantine-share")
	checks := w.check()
	w.want(checks, sourcehealth.Survey, sourcehealth.Held, "quarantine-share")
	if got := checks[sourcehealth.Survey].Detail; got != "2026-12-13 quarantine-share" {
		t.Errorf("detail %q", got)
	}
	// An accepted week waits for its import, which has one night as any other.
	w.exec(`INSERT INTO source_acceptances (id, source, source_checksum, edition, reasons, note, operator_id)
		VALUES (gen_random_uuid(), 'anp-survey', $1, '2026-12-13', ARRAY['quarantine-share'], 'synthetic', 'ops-test')`, sheet)
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Late, sourcehealth.ReasonNewer)
	w.week("2026-12-13", weekFile("2026-12-13"), 6000)
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Healthy, "")
}

// The weeks after it do not decide for a person: the reminder lasts as long as the week
// is shown by "ops sources", also when discovery no longer looks for its file.
func TestAHeldWeekIsToldWhileItIsShown(t *testing.T) {
	w := newHealthWorld(t, "2026-12-23")
	for _, sunday := range []string{"2026-11-29", "2026-12-06", "2026-12-13"} {
		w.week(sunday, weekFile(sunday), 6000)
	}
	w.hold("2026-09-20", "sha256:"+strings.Repeat("cd", 32), "row-drop")
	w.want(w.check(), sourcehealth.Survey, sourcehealth.Healthy, "")
	w.hold("2026-09-27", "sha256:"+strings.Repeat("ab", 32), "price-jump")
	checks := w.nextDay()
	w.want(checks, sourcehealth.Survey, sourcehealth.Held, "price-jump")
	if got := checks[sourcehealth.Survey].Detail; got != "2026-09-27 price-jump" {
		t.Errorf("detail %q", got)
	}
}

// ANP kept the survey for two days in another known place: nobody is called, and the
// check follows it there and back with one request a day.
func TestTheSecondKnownAddressIsNoFault(t *testing.T) {
	w := newHealthWorld(t, "2026-12-16")
	w.week("2026-12-06", weekFile("2026-12-06"), 6000)
	second := source.SecondRoot()
	page := surveyPage("2026-12-06")
	delete(w.pages, source.ANPListingURL)
	w.pages[second.ListingURL] = strings.ReplaceAll(page, source.ANPPriceRoot, source.ANPSecondRoot)
	for range 5 {
		w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Healthy, "")
		if n := w.askedOf(source.ANPListingURL) + w.askedOf(second.ListingURL); n != 1 {
			t.Errorf("%d requests on one day", n)
		}
	}
	w.week("2026-12-13", strings.Replace(weekFile("2026-12-13"), source.ANPPriceRoot, source.ANPSecondRoot, 1), 6000)
	w.pages[second.ListingURL] = strings.ReplaceAll(surveyPage("2026-12-13"), source.ANPPriceRoot, source.ANPSecondRoot)
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Healthy, sourcehealth.ReasonSecond)
	// Both places are gone.
	delete(w.pages, second.ListingURL)
	w.nextDay()
	w.nextDay()
	w.want(w.nextDay(), sourcehealth.Survey, sourcehealth.Unreachable, sourcehealth.ReasonGone)
}

func (w *healthWorld) askedOf(address string) (n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, one := range w.asked {
		if one == address {
			n++
		}
	}
	return n
}

func TestTheRegistryAndTheNamesAgeFromTheirLoad(t *testing.T) {
	w := newHealthWorld(t, "2026-09-30")
	checks := w.check()
	for _, id := range []string{sourcehealth.Registry, sourcehealth.TradeNames, sourcehealth.Positions} {
		w.want(checks, id, sourcehealth.Late, sourcehealth.ReasonNever)
	}
	load := func(day, month string) {
		w.exec(`WITH run AS (
				INSERT INTO registry_source_runs (id, source, snapshot_identity, checksum, parser_version, state, finished_at)
				VALUES (gen_random_uuid(), 'station-prep', 'station-prep:' || $1 || ':registry-13col', md5($1), 'test', 'complete', $1::date + interval '6 hours') RETURNING id
			), assertion AS (
				INSERT INTO registry_assertions (id, run_id, source, source_key, checksum, display_name, trade_name_provenance)
				SELECT gen_random_uuid(), id, 'station-prep', 'synthetic', md5($1 || $2), 'Synthetic', jsonb_build_object('source', 'rfb', 'edition', 'opencnpj-' || $2 || '-sha256:' || md5($2)) FROM run RETURNING id
			)
			INSERT INTO registry_run_assertions (run_id, assertion_id) SELECT run.id, assertion.id FROM run, assertion`, day, month)
	}
	load("2026-10-01", "2026-09")
	load("2026-10-20", "2026-10") // the new month
	load("2026-12-01", "2026-10") // the same month again: the names are not new
	at := func(day string) map[string]sourcehealth.Check {
		w.Helper()
		now, err := time.Parse(time.DateOnly, day)
		if err != nil {
			t.Fatal(err)
		}
		w.now = now.Add(sourceCheckHour)
		return w.check()
	}
	checks = at("2026-12-03")
	w.want(checks, sourcehealth.TradeNames, sourcehealth.Healthy, "") // 44 days
	w.want(checks, sourcehealth.Registry, sourcehealth.Healthy, "")
	if got := checks[sourcehealth.TradeNames]; got.Edition != "2026-10" || got.EditionOn.Format(time.DateOnly) != "2026-10-20" {
		t.Errorf("names of %s, loaded on %s", got.Edition, got.EditionOn.Format(time.DateOnly))
	}
	w.want(at("2026-12-05"), sourcehealth.TradeNames, sourcehealth.Late, sourcehealth.ReasonOld) // 46 days
	w.want(at("2026-12-11"), sourcehealth.Registry, sourcehealth.Healthy, "")
	w.want(at("2026-12-12"), sourcehealth.Registry, sourcehealth.Late, sourcehealth.ReasonOld)
}

// The hand-made tables of this release, against the days that make them old.
func TestTheHandMadeTablesAge(t *testing.T) {
	editions, err := roadcost.ReadEditions(snapshot.Dated)
	if err != nil {
		t.Fatal(err)
	}
	month := editions.EnergyFlag
	w := newHealthWorld(t, "2026-12-26")
	tables := []string{sourcehealth.Tolls, sourcehealth.Freight, sourcehealth.EnergyFlag, sourcehealth.Vehicles, sourcehealth.Lubricants, sourcehealth.MapData}
	w.now = month.AddDate(0, 1, 3).Add(sourceCheckHour) // the 4th of the next month
	w.want(w.check(), sourcehealth.EnergyFlag, sourcehealth.Healthy, "")
	w.now = month.AddDate(0, 1, 5).Add(sourceCheckHour) // the 6th
	w.want(w.check(), sourcehealth.EnergyFlag, sourcehealth.Late, sourcehealth.ReasonOld)
	w.now = w.now.AddDate(3, 0, 0)
	checks := w.check()
	for _, id := range tables {
		w.want(checks, id, sourcehealth.Late, sourcehealth.ReasonOld)
	}
	// Off, nobody sees them, and nobody is asked.
	w.cfg.RoadCostsEnabled = false
	checks = w.nextDay()
	for _, id := range append(tables, sourcehealth.WeatherAlerts) {
		w.want(checks, id, sourcehealth.Off, sourcehealth.ReasonOff)
		if w.askedOf(address(id)) != 0 {
			t.Errorf("%s was asked while it is off", id)
		}
	}
}

// The act of the freight table names the price of S10 it was made with. Past 5% the
// law asks for a new table.
func TestDieselThatMovedMakesTheFreightTableOld(t *testing.T) {
	w := newHealthWorld(t, "2026-12-18")
	signal, err := sourceHealth(w.cfg, w.pool).Readers[sourcehealth.Freight].Signal(t.Context(), w.now)
	if err != nil || signal.Old != "" || signal.Detail != "" {
		t.Fatalf("without a week: %+v, %v", signal, err)
	}
	reference := freightReference(t)
	w.week("2026-12-06", weekFile("2026-12-06"), reference*104/100)
	w.want(w.check(), sourcehealth.Freight, sourcehealth.Healthy, "")
	w.week("2026-12-13", weekFile("2026-12-13"), reference*106/100)
	checks := w.nextDay()
	w.want(checks, sourcehealth.Freight, sourcehealth.Late, sourcehealth.ReasonDiesel)
	if got := checks[sourcehealth.Freight].Detail; got != "diesel S10 6.0% from the price of the table" {
		t.Errorf("detail %q", got)
	}
}

func TestANewerChargingEditionIsToldAndNotImported(t *testing.T) {
	w := newHealthWorld(t, "2026-12-16")
	w.want(w.check(), sourcehealth.Charging, sourcehealth.Late, sourcehealth.ReasonNever)
	w.exec(`INSERT INTO charging_batches (id, format, profile_id, source_revision, manifest_sha256, input_count, accepted_count)
		VALUES ('dddddddd-1111-4111-8111-000000000001', 'charging-prepared-v1', 'synthetic', 'synthetic', repeat('a', 64), 1, 1)`)
	w.exec(`INSERT INTO charging_catalog_generations (batch_id, rights_sha256, offer_sha256, uf_counts)
		VALUES ('dddddddd-1111-4111-8111-000000000001', repeat('a', 64), repeat('b', 64), '{"SP":1}')`)
	w.exec(`UPDATE charging_catalog_current SET batch_id = 'dddddddd-1111-4111-8111-000000000001'`)
	w.exec(`INSERT INTO charging_catalog_activations (batch_id, activated_at) VALUES ('dddddddd-1111-4111-8111-000000000001', '2026-11-04T12:00:00Z')`)
	w.want(w.nextDay(), sourcehealth.Charging, sourcehealth.Healthy, "")
	w.pages[address(sourcehealth.Charging)] = commit(strings.Repeat("ab", 20), "2026-12-15T08:00:00Z")
	w.want(w.nextDay(), sourcehealth.Charging, sourcehealth.Late, sourcehealth.ReasonNewer)
	w.pages[address(sourcehealth.Charging)] = `{"message":"API rate limit exceeded"}`
	w.want(w.nextDay(), sourcehealth.Charging, sourcehealth.Changed, sourcehealth.ReasonForm)
	if n := w.count("SELECT count(*) FROM job_queue") + w.count("SELECT count(*) FROM charging_batches") - 1; n != 0 {
		t.Errorf("the check started %d imports", n)
	}
	w.cfg.ChargingReadsEnabled = false
	w.want(w.nextDay(), sourcehealth.Charging, sourcehealth.Off, sourcehealth.ReasonOff)
}

// Whether these imports are on is a decision of the operator. On, their age is
// judged. Off with old data on the page is told as such. Off with nothing, or with
// nobody who sees it, is no problem of the source.
func TestTheQualityImportsOnAndOff(t *testing.T) {
	w := newHealthWorld(t, "2026-12-16")
	ids := []string{sourcehealth.Quality, sourcehealth.Fines, sourcehealth.Enforcement}
	checks := w.check()
	for _, id := range ids {
		w.want(checks, id, sourcehealth.Late, sourcehealth.ReasonNever)
	}
	on := w.cfg
	w.cfg.QualityDiscoveryEnabled, w.cfg.QualitySanctionsDiscoveryEnabled, w.cfg.QualityEnforcementDiscoveryEnabled = false, false, false
	checks = w.nextDay()
	for _, id := range ids {
		w.want(checks, id, sourcehealth.Off, sourcehealth.ReasonOff)
		if w.askedOf(address(id)) != 0 {
			t.Errorf("%s was asked while it is off", id)
		}
	}
	w.published("pmqc", "pmqc-assay-v1", "2026-09", "2026-10-01")
	w.published("sanctions", "sanction-v1", "2025", "2026-10-01")
	w.published("enforcement", "enforcement-v1", "2026-10", "2026-10-01")
	// A year typed wrong must not keep the source healthy for decades.
	w.exec(`INSERT INTO quality_assays (id, revision_id, sample_ref, assay_ref, source_cnpj, observed_on, fuel, result_text, unit, conformity, evidence_ref, fingerprint)
		SELECT gen_random_uuid(), revision_id, 's', 'a', '00000000000000', day::date, 'ETHANOL', 'synthetic', '', 'CONFORMING', 'synthetic', md5(day) || md5(day)
		FROM quality_current_revisions, (VALUES ('2026-08-30'), ('2026-09-28'), ('2062-09-28')) AS d(day) WHERE source = 'pmqc'`)
	w.exec(`INSERT INTO quality_native_fine_revisions (revision_id, report_year, extraction_month) SELECT revision_id, 2025, '2025-02' FROM quality_current_revisions WHERE source = 'sanctions'`)
	checks = w.nextDay()
	for id, day := range map[string]string{sourcehealth.Quality: "2026-09-28", sourcehealth.Fines: "2025-02-01", sourcehealth.Enforcement: "2026-10-01"} {
		w.want(checks, id, sourcehealth.Late, sourcehealth.ReasonImportOff)
		if got := checks[id].EditionOn.Format(time.DateOnly); got != day {
			t.Errorf("%s counts from %s, want %s", id, got, day)
		}
	}
	w.cfg.QualityReadsEnabled = false
	checks = w.nextDay()
	for _, id := range ids {
		w.want(checks, id, sourcehealth.Off, sourcehealth.ReasonOff)
	}
	w.cfg = on
	checks = w.nextDay()
	for _, id := range ids {
		w.want(checks, id, sourcehealth.Late, sourcehealth.ReasonOld)
	}
}

func TestEnforcementHealthNeedsAllImportSwitches(t *testing.T) {
	for _, tc := range []struct {
		name    string
		disable func(*config.Config)
	}{
		{"quality imports", func(c *config.Config) { c.QualityImportsEnabled = false }},
		{"enforcement imports", func(c *config.Config) { c.QualityEnforcementImportsEnabled = false }},
		{"enforcement discovery", func(c *config.Config) { c.QualityEnforcementDiscoveryEnabled = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newHealthWorld(t, "2026-12-16")
			on := w.cfg
			tc.disable(&w.cfg)
			const id = sourcehealth.Enforcement
			w.want(w.check(), id, sourcehealth.Off, sourcehealth.ReasonOff)
			if w.askedOf(address(id)) != 0 {
				t.Error("requested enforcement while disabled")
			}
			w.published("enforcement", "enforcement-v1", "2026-12", "2026-12-15")
			w.want(w.nextDay(), id, sourcehealth.Healthy, sourcehealth.ReasonImportOff)
			if w.askedOf(address(id)) != 0 {
				t.Error("serving a previous edition enabled an enforcement request")
			}
			w.cfg = on
			w.want(w.nextDay(), id, sourcehealth.Healthy, "")
			if w.askedOf(address(id)) != 1 {
				t.Error("expected one enforcement request after re-enabling imports")
			}
		})
	}
}

// Nothing reads the gazette and the news yet: they say so and ask nobody.
func TestWhatNothingReadsIsOff(t *testing.T) {
	w := newHealthWorld(t, "2026-12-16")
	checks := w.check()
	w.want(checks, sourcehealth.Gazette, sourcehealth.Off, sourcehealth.ReasonOff)
	w.want(checks, sourcehealth.ForumNews, sourcehealth.Off, sourcehealth.ReasonOff)
	w.want(checks, sourcehealth.Cities, sourcehealth.Healthy, "")
	hosts := map[string]bool{}
	for _, asked := range w.asked {
		parsed, err := url.Parse(asked)
		if err != nil {
			t.Fatal(err)
		}
		hosts[parsed.Host] = true
	}
	for _, host := range slices.Sorted(maps.Keys(hosts)) {
		if strings.Contains(host, "in.gov.br") || strings.Contains(host, "rss") {
			t.Errorf("%s was asked", host)
		}
	}
	// The alerts of INMET are read as the road costs read them.
	w.pages[address(sourcehealth.WeatherAlerts)] = `{"hoje":[{"id":"one"},{"id":"two"}],"futuro":[]}`
	w.want(w.nextDay(), sourcehealth.WeatherAlerts, sourcehealth.Changed, sourcehealth.ReasonAlerts)
}

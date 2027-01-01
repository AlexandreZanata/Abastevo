//go:build integration

package adapters_test

import (
	"bytes"
	"errors"
	syncapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
	"sync"
	"testing"
)

func TestAcceptedFuelingFreezesSeparatePriceReferences(t *testing.T) {
	x := payableHTTP(t)
	a := x.amends
	org := x.org
	station, run, revision := onboardingID(t), onboardingID(t), onboardingID(t)
	seed := func(query string, args ...any) {
		t.Helper()
		if _, err := x.f.Admin.Exec(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed(`INSERT INTO directory_stations(id,display_name,municipality_code,state) VALUES ($1,'synthetic','5103403','MT')`, station)
	seed(`INSERT INTO official_import_runs(id,source_url,source_checksum,parser_version,status)
 VALUES($1,'https://example.invalid/synthetic',repeat('b',64),'synthetic','completed')`, run)
	seed(`INSERT INTO official_revisions(id,import_run_id,survey_start,survey_end,published_at,status)
 VALUES($1,$2,current_date-7,current_date-1,now(),'published')`, revision, run)
	seed(`INSERT INTO official_current_revisions(survey_start,survey_end,revision_id) VALUES(current_date-7,current_date-1,$1)`, revision)
	seed(`INSERT INTO official_station_prices(id,revision_id,station_id,fuel_product,unit,amount_milli_brl,raw_price_text,collected_on,source_row)
 VALUES(gen_random_uuid(),$1,$2,'DIESEL_S10','L',6090,'synthetic',current_date-2,1)`, revision, station)
	seed(`INSERT INTO station_announced_prices(id,station_id,fuel_product,unit,price_milli_brl,conditions,valid_from,valid_until,author_account_id,state)
 VALUES(gen_random_uuid(),$1,'DIESEL_S10','L',5800,'CASH',now()-interval '1 day',now()+interval '1 day',gen_random_uuid(),'ACTIVE')`, station)
	id, _ := a.buy(t, "150000", "97350", "184190000", func(p map[string]any) {
		p["place"] = map[string]any{"kind": "CATALOG_STATION", "station_id": station, "price_condition": "STANDARD"}
	})
	check := func(rev int, amount int64) {
		t.Helper()
		var ok bool
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*)=4 AND count(DISTINCT reference_source)=4
 AND bool_and(methodology_version='price-comparison-v1' AND place_rule='SAME_STATION')
 AND count(*) FILTER(WHERE reference_source='OFFICIAL' AND status='COMPUTED' AND reference_unit_price_milli=6090
   AND difference_cents=$4 AND coverage_stations=1 AND source_revision_id=$5 AND station_id=$6)=1
 AND count(*) FILTER(WHERE reference_source='ANNOUNCED' AND status='INSUFFICIENT_DATA' AND insufficiency_reason='CONDITION_MISMATCH' AND difference_cents IS NULL)=1
 AND count(*) FILTER(WHERE reference_source IN ('COMMUNITY','NEGOTIATED') AND insufficiency_reason='NO_REFERENCE' AND difference_cents IS NULL)=2
 FROM org_price_comparisons WHERE org_id=$1 AND fueling_id=$2 AND fueling_revision=$3`, org, id, rev, amount, revision, station).Scan(&ok); err != nil || !ok {
			t.Fatal("reference capture", rev, err)
		}
	}
	check(1, 6000)
	seed(`DELETE FROM official_current_revisions WHERE revision_id=$1`, revision)
	check(1, 6000)
	dim := map[string]any{"dimension": "ORG"}
	if k := a.kpis(t, dim)["IND-016"]; k["display_value"] != "6000" {
		t.Fatal("price indicator", k)
	}
	a.decide(t, id, "APPROVE", 3, a.propose(t, id, 3, "150001", "97350", "PARTIAL", 200, ""), nil, 200, "")
	check(1, 6000)
	check(2, 5999)
	if k := a.kpis(t, dim)["IND-016"]; k["display_value"] != "5999" {
		t.Fatal("revised price indicator", k)
	}
}

// VAL-15/FT-006. A matching source raises one question. Changing the source
// to a condition mismatch withdraws the open question.
func TestPriceFindingUsesTheCapturedSourceOnce(t *testing.T) {
	x := payableHTTP(t)
	a := x.amends
	station := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO directory_stations(id,display_name,municipality_code,state) VALUES ($1,'synthetic','5103403','MT')`, station)
	plantRow(t, x.f, `INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,availability,anchor_received_at,expires_at,algorithm_version,policy_config_version)
 VALUES($1,'DIESEL_S10','L','STANDARD','STANDARD',6090,'AVAILABLE',now()-interval '1 hour',now()+interval '1 hour','synthetic','synthetic')`, station)
	plantRow(t, x.f, `INSERT INTO station_announced_prices(id,station_id,fuel_product,unit,price_milli_brl,conditions,valid_from,valid_until,author_account_id,state)
 VALUES(gen_random_uuid(),$1,'DIESEL_S10','L',5800,'CASH',now()-interval '1 day',now()+interval '1 day',gen_random_uuid(),'ACTIVE')`, station)
	plantRow(t, x.f, `INSERT INTO org_finding_settings(org_id,reference_source) VALUES($1,'COMMUNITY') ON CONFLICT(org_id) DO UPDATE SET reference_source='COMMUNITY'`, x.org)
	id, _ := a.buy(t, "150000", "97350", "184190000", func(p map[string]any) {
		p["place"] = map[string]any{"kind": "CATALOG_STATION", "station_id": station, "price_condition": "STANDARD"}
	})
	run := func(state string) {
		t.Helper()
		a.post(t, a.owner, "/intelligence/findings/decide", findingCommand(t, "REPROCESS", nil), 200, "")
		var valid bool
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*)=1 AND bool_and(state=$3 AND severity='LOW'
 AND evidence_json->>'reference_source'='COMMUNITY' AND evidence_json->>'difference_centavos'='6000'
 AND evidence_json->>'reference_unit_milli'='6090' AND evidence_json->>'price_threshold_percent'='5')
 FROM org_findings WHERE org_id=$1 AND finding_type='FT-006' AND subject_key=$2`, x.org, "fueling:"+id, state).Scan(&valid); err != nil || !valid {
			t.Fatal("price finding", state, err)
		}
	}
	run("OPEN")
	run("OPEN")
	plantRow(t, x.f, `UPDATE org_finding_settings SET reference_source='ANNOUNCED' WHERE org_id=$1`, x.org)
	run("SUPERSEDED")
}

func TestPriceCaptureIsAtomicAndConcurrentRetryDoesNotReprice(t *testing.T) {
	a := fuelingAmendsFixture(t)
	x := a.fuelingState
	ctx := t.Context()
	org := x.scope.OrgID().String()
	d := x.syncFixtureState
	op := x.op(t, d, x.declaredNow(t), nil)
	id := op.Snapshot().Entity.ID
	if _, err := x.f.Admin.Exec(ctx, `CREATE FUNCTION fail_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN RAISE EXCEPTION 'synthetic capture failure'; END $$;
 CREATE TRIGGER fail_snapshot BEFORE INSERT ON org_price_comparisons FOR EACH ROW WHEN (NEW.reference_source='NEGOTIATED') EXECUTE FUNCTION fail_snapshot()`); err != nil {
		t.Fatal(err)
	}
	if _, err := x.process(t, d, op); !errors.Is(err, syncapp.ErrUnavailable) {
		t.Fatal("capture failure accepted", err)
	}
	x.nothing(t, op)
	count := func(want int) {
		t.Helper()
		var n int
		if err := x.f.Admin.QueryRow(ctx, `SELECT count(*) FROM org_price_comparisons WHERE org_id=$1 AND fueling_id=$2`, org, id).Scan(&n); err != nil || n != want {
			t.Fatal("snapshot rows", n, err)
		}
	}
	count(0)
	if _, err := x.f.Admin.Exec(ctx, `DROP TRIGGER fail_snapshot ON org_price_comparisons`); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var acks [4]protocol.Acknowledgement
	var errs [4]error
	for i := range acks {
		wg.Go(func() { acks[i], errs[i] = x.process(t, d, op) })
	}
	wg.Wait()
	replay, err := x.process(t, d, op)
	x.accepted(t, op, replay, err, 0, 1)
	for i, ack := range acks {
		if errs[i] != nil && errors.Is(errs[i], syncapp.ErrUnavailable) && !errors.Is(errs[i], syncapp.ErrSourceDenied) {
			continue
		}
		if errs[i] != nil || !bytes.Equal(ack.CanonicalBytes(), replay.CanonicalBytes()) {
			t.Fatal("unstable acknowledgement", errs[i])
		}
	}
	count(4)
	if _, err := x.f.Admin.Exec(ctx, `UPDATE org_price_comparisons SET coverage_stations=100 WHERE org_id=$1 AND fueling_id=$2`, org, id); err == nil {
		t.Fatal("rewrote frozen reference")
	}
	if _, err := x.f.Admin.Exec(ctx, `DELETE FROM org_price_comparisons WHERE org_id=$1 AND fueling_id=$2`, org, id); err == nil {
		t.Fatal("removed frozen reference")
	}
	count(4)
}

// VAL-15: same-week municipal mean, justified question and unlike product.
// The second analysis uses a separate source. Never replace the first one.
func TestPriceMunicipalCaseAndJustificationSurviveReprocessing(t *testing.T) {
	x := payableHTTP(t)
	a := x.amends
	station, run, revision := onboardingID(t), onboardingID(t), onboardingID(t)
	seed := func(query string, args ...any) {
		t.Helper()
		if _, err := x.f.Admin.Exec(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	seed(`INSERT INTO directory_stations(id,display_name,municipality_code,state) VALUES ($1,'synthetic','5103403','MT')`, station)
	seed(`INSERT INTO official_import_runs(id,source_url,source_checksum,parser_version,status)
 VALUES($1,'https://example.invalid/synthetic',repeat('a',64),'synthetic','completed')`, run)
	seed(`INSERT INTO official_revisions(id,import_run_id,survey_start,survey_end,published_at,status)
 VALUES($1,$2,current_date-3,current_date+3,now(),'published')`, revision, run)
	seed(`INSERT INTO official_current_revisions(survey_start,survey_end,revision_id) VALUES(current_date-3,current_date+3,$1)`, revision)
	seed(`INSERT INTO official_city_week_sources(revision_id,source_checksum,unknown_city_rows,station_count) VALUES($1,repeat('a',64),0,3)`, revision)
	seed(`INSERT INTO official_city_weeks VALUES ($1,'5103403','DIESEL_S10','L',3,3,18270,6090,6090)`, revision)
	seed(`INSERT INTO community_current_prices(station_id,fuel_product,unit,condition_kind,qualifier_key,amount_milli_brl,availability,anchor_received_at,expires_at,algorithm_version,policy_config_version)
 VALUES($1,'DIESEL_S500','L','STANDARD','STANDARD',5550,'AVAILABLE',now()-interval '1 hour',now()+interval '1 hour','synthetic','synthetic')`, station)
	id, _ := a.buy(t, "150000", "97350", "184190000", func(p map[string]any) {
		p["place"] = map[string]any{"kind": "CATALOG_STATION", "station_id": station, "price_condition": "STANDARD"}
	})
	reprocess := func() {
		t.Helper()
		a.post(t, a.owner, "/intelligence/findings/decide", findingCommand(t, "REPROCESS", nil), 200, "")
	}
	reprocess()
	var finding string
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT d.id::text FROM org_findings d JOIN org_price_comparisons c
 ON d.org_id=c.org_id AND d.evidence_json->>'comparison_id'=c.id::text
 WHERE c.org_id=$1 AND c.fueling_id=$2 AND c.coverage_stations=3 AND c.place_rule='SAME_MUNICIPALITY'
 AND c.source_revision_id=$3 AND c.age_days=0 AND c.reference_source='OFFICIAL' AND c.reference_unit_price_milli=6090
 AND c.price_condition=c.reference_condition AND c.difference_cents=6000 AND c.rounding_rule='HALF_UP'
 AND c.minimum_coverage=3 AND c.maximum_age_days=14 AND c.methodology_version='price-comparison-v1'
 AND d.finding_type='FT-006' AND d.state='OPEN' AND d.severity='LOW' AND d.title LIKE '%referência%'`, x.org, id, revision).Scan(&finding); err != nil {
		t.Fatal("municipal comparison", err)
	}
	a.post(t, a.owner, "/intelligence/findings/decide", findingCommand(t, "EXPLAIN", map[string]any{"finding_id": finding, "revision": 1, "reason": "Synthetic fuel terms verified"}), 200, "")
	reprocess()
	plantRow(t, x.f, `INSERT INTO org_finding_settings(org_id,reference_source) VALUES($1,'COMMUNITY') ON CONFLICT(org_id) DO UPDATE SET reference_source='COMMUNITY'`, x.org)
	reprocess()
	var ok bool
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*)=1 AND bool_and(state='EXPLAINED') FROM org_findings
 WHERE org_id=$1 AND finding_type='FT-006'`, x.org).Scan(&ok); err != nil || !ok {
		t.Fatal("lost or duplicated decision", err)
	}
	if k := a.kpis(t, map[string]any{"dimension": "ORG"})["IND-016"]; k["status"] != "INSUFFICIENT_DATA" || k["insufficiency_reason"] != "NO_REFERENCE" || k["display_value"] != nil {
		t.Fatal("different product", k)
	}
}

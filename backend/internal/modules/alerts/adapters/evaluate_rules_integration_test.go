//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"maps"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/application"
	"github.com/jackc/pgx/v5/pgxpool"
)

type predicate = map[string]any

func threshold(source, condition string, milli int) predicate {
	return predicate{"kind": "threshold", "fuel": "ETHANOL", "unit": "L", "condition": condition, "source": source, "threshold_milli": milli}
}

func dropOf(source, condition string, milli, hours int) predicate {
	return predicate{"kind": "change", "fuel": "ETHANOL", "unit": "L", "condition": condition, "source": source, "drop_milli": milli, "baseline_hours": hours}
}

func alwaysPayload(t *testing.T, target map[string]any, predicates ...predicate) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"predicates": predicates, "operator": "OR", "target": target,
		"schedule": map[string]any{"days": []int{0, 1, 2, 3, 4, 5, 6}, "window_start": "00:00", "window_end": "00:00", "timezone": "UTC", "quiet_start": "00:00", "quiet_end": "00:00", "cooldown_hours": 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// evaluateFresh saves a rule over the station and evaluates it once.
func evaluateFresh(t *testing.T, store *Store, owner, station string, now time.Time, predicates ...predicate) int {
	t.Helper()
	ctx := context.Background()
	ruleID := newid(t)
	payload := alwaysPayload(t, map[string]any{"station_ids": []string{station}}, predicates...)
	if _, err := store.Apply(ctx, owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: ruleID, Payload: payload}}}); err != nil {
		t.Fatal(err)
	}
	got, err := store.Evaluate(ctx, owner, ruleID, "", 100, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.Apply(ctx, owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: ruleID, Delete: true}}}); err != nil {
		t.Fatal(err)
	}
	return got.Candidates
}

func execute(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func TestCommunityAlertsReadOnlyThePublicProjection(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	cheap := threshold("community", "STANDARD", 6200)
	for name, spoil := range map[string]func(station, observation string){
		"visible": nil,
		"hidden": func(_, o string) {
			execute(t, pool, "UPDATE community_observations SET hidden_at=$2 WHERE id=$1", o, now)
		},
		"deleted": func(_, o string) {
			execute(t, pool, "UPDATE community_observations SET deleted_at=$2 WHERE id=$1", o, now)
		},
		"rejected": func(_, o string) {
			execute(t, pool, "INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) VALUES($1,$2,2,'REJECTED','v1')", newid(t), o)
		},
		"disputed": func(s, _ string) {
			execute(t, pool, "UPDATE community_current_prices SET availability='DISPUTED' WHERE station_id=$1", s)
		},
		"expired": func(s, _ string) {
			execute(t, pool, "UPDATE community_current_prices SET expires_at=$2 WHERE station_id=$1", s, now)
		},
		"corrected by its author": func(s, o string) {
			correction := insertCommunityPrice(t, pool, s, "ETHANOL", "L", 7000, "STANDARD", now.Add(-time.Minute), false)
			execute(t, pool, "UPDATE community_observations SET supersedes_id=$2 WHERE id=$1", correction, o)
		},
		"replaced by a newer price": func(s, _ string) {
			insertCommunityPrice(t, pool, s, "ETHANOL", "L", 7000, "STANDARD", now.Add(-time.Minute), true)
		},
	} {
		t.Run(name, func(t *testing.T) {
			station := newStation(t, pool)
			observation := insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-time.Hour), true)
			want := 1
			if spoil != nil {
				spoil(station, observation)
				want = 0
			}
			if got := evaluateFresh(t, store, owner, station, now, cheap); got != want {
				t.Fatalf("candidates %d want %d", got, want)
			}
		})
	}
}

func TestCommunityDropUsesBaselineHoursAndCondition(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	at := func(hoursAgo int) time.Time { return now.Add(-time.Duration(hoursAgo) * time.Hour) }
	station := newStation(t, pool)
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6500, "STANDARD", at(31), true)
	insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", at(1), true)
	// The older price of this station was paid in cash, the current one was not.
	mixed := newStation(t, pool)
	insertCommunityPrice(t, pool, mixed, "ETHANOL", "L", 6500, "CASH", at(31), true)
	insertCommunityPrice(t, pool, mixed, "ETHANOL", "L", 6000, "STANDARD", at(1), true)
	for name, tc := range map[string]struct {
		station string
		p       predicate
		want    int
	}{
		"30 hours back":               {station, dropOf("community", "STANDARD", 200, 30), 1},
		"48 hours back has no price":  {station, dropOf("community", "STANDARD", 200, 48), 0},
		"cash is no standard history": {mixed, dropOf("community", "STANDARD", 200, 30), 0},
		"card price does not exist":   {station, threshold("community", "CREDIT", 9000), 0},
		"standard threshold is exact": {station, threshold("community", "STANDARD", 6000), 1},
	} {
		if got := evaluateFresh(t, store, owner, tc.station, now, tc.p); got != tc.want {
			t.Errorf("%s: candidates %d want %d", name, got, tc.want)
		}
	}
	// A hidden or superseded price is not a baseline.
	for name, spoil := range map[string]string{
		"hidden":  "UPDATE community_observations SET hidden_at=now() WHERE id=$1",
		"deleted": "UPDATE community_observations SET deleted_at=now() WHERE id=$1",
	} {
		other := newStation(t, pool)
		old := insertCommunityPrice(t, pool, other, "ETHANOL", "L", 6500, "STANDARD", at(31), true)
		insertCommunityPrice(t, pool, other, "ETHANOL", "L", 6000, "STANDARD", at(1), true)
		execute(t, pool, spoil, old)
		if got := evaluateFresh(t, store, owner, other, now, dropOf("community", "STANDARD", 200, 30)); got != 0 {
			t.Errorf("%s baseline: candidates %d", name, got)
		}
	}
}

// officialWeek stores one ANP price in its own revision. current moves the
// public pointer of that survey week to it.
func officialWeek(t *testing.T, pool *pgxpool.Pool, station string, collected time.Time, milli int64, status string, current bool) {
	t.Helper()
	run, revision := newid(t), newid(t)
	execute(t, pool, "INSERT INTO official_import_runs(id,source_url,source_checksum,parser_version) VALUES($1,'synthetic',$2,'v1')", run, run)
	execute(t, pool, "INSERT INTO official_revisions(id,import_run_id,survey_start,survey_end,status) VALUES($1,$2,$3,$3,$4)", revision, run, collected, status)
	execute(t, pool, "INSERT INTO official_station_prices(id,revision_id,station_id,fuel_product,unit,amount_milli_brl,raw_price_text,collected_on,source_row) VALUES($1,$2,$3,'ETHANOL','L',$4,'synthetic',$5,1)", newid(t), revision, station, milli, collected)
	if current {
		execute(t, pool, "INSERT INTO official_current_revisions(survey_start,survey_end,revision_id) VALUES($1,$1,$2) ON CONFLICT(survey_start,survey_end) DO UPDATE SET revision_id=EXCLUDED.revision_id", collected, revision)
	}
}

func TestOfficialAlertsReadOnlyCurrentPublishedRevisions(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	now := alertEvaluationTime()
	days := func(n int) time.Time { return pgDate(now.AddDate(0, 0, -n)).Time }
	cheap := threshold("official", "STANDARD", 6200)
	check := func(name, station string, p predicate, want int) {
		t.Helper()
		if got := evaluateFresh(t, store, owner, station, now, p); got != want {
			t.Errorf("%s: candidates %d want %d", name, got, want)
		}
	}
	for _, tc := range []struct {
		name, status string
		age          int
		current      bool
		want         int
	}{
		{"published current", "published", 9, true, 1},
		{"older than 14 days", "published", 15, true, 0},
		{"staging", "staging", 4, true, 0},
		{"needs review", "needs-review", 5, true, 0},
		{"never current", "published", 6, false, 0},
	} {
		station := newStation(t, pool)
		officialWeek(t, pool, station, days(tc.age), 6000, tc.status, tc.current)
		check(tc.name, station, cheap, tc.want)
	}
	// A replaced revision stops counting, whatever it said.
	replaced := newStation(t, pool)
	officialWeek(t, pool, replaced, days(7), 6000, "published", true)
	officialWeek(t, pool, replaced, days(7), 7000, "published", true)
	check("replaced revision", replaced, cheap, 0)
	check("standard price is no cash price", replaced, threshold("official", "CASH", 9000), 0)

	drop := newStation(t, pool)
	officialWeek(t, pool, drop, days(17), 6500, "published", true)
	officialWeek(t, pool, drop, days(10), 6400, "published", true)
	officialWeek(t, pool, drop, days(3), 6000, "published", true)
	check("against the week before", drop, dropOf("official", "STANDARD", 300, 24), 1)
	check("a week back is the same week before", drop, dropOf("official", "STANDARD", 450, 168), 0)
	recent := newStation(t, pool)
	officialWeek(t, pool, recent, days(5), 6500, "published", true)
	officialWeek(t, pool, recent, days(3), 6000, "published", true)
	check("two days back satisfies one day", recent, dropOf("official", "STANDARD", 300, 24), 1)
	check("two days back does not satisfy a week", recent, dropOf("official", "STANDARD", 300, 168), 0)
	first := newStation(t, pool)
	officialWeek(t, pool, first, days(3), 6000, "published", true)
	check("no earlier week", first, dropOf("official", "STANDARD", 100, 24), 0)
}

func TestCityRulesAreRefusedButOldOnesStayManageable(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	ctx := context.Background()
	payload := alwaysPayload(t, map[string]any{"city": "Sorriso"}, threshold("community", "STANDARD", 6200))
	if _, err := store.Apply(ctx, owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: newid(t), Payload: payload}}}); err != errInvalid() {
		t.Fatalf("city rule saved: %v", err)
	}
	stored := newid(t)
	execute(t, pool, "INSERT INTO alert_rules(account_id,rule_id,payload) VALUES($1,$2,$3)", owner, stored, []byte(payload))
	if got, err := store.Evaluate(ctx, owner, stored, "", 100, alertEvaluationTime()); err != nil || got.Candidates != 0 {
		t.Fatalf("city evaluated %+v %v", got, err)
	}
	rows, err := store.ListRules(ctx, owner)
	if err != nil || len(rows) != 1 {
		t.Fatalf("city listed %d %v", len(rows), err)
	}
	off := false
	if _, err = store.Apply(ctx, owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: stored, ExpectedRevision: 1, Enabled: &off}}}); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Apply(ctx, owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: stored, Delete: true}}}); err != nil {
		t.Fatal(err)
	}
}

func TestEvaluatePagesStationsAndRepeatsForANewRevision(t *testing.T) {
	pool := freshDB(t)
	owner := newAccount(t, pool)
	store := NewStore(pool)
	ctx := context.Background()
	now := alertEvaluationTime()
	stations := []string{newStation(t, pool), newStation(t, pool), newStation(t, pool)}
	for _, station := range stations {
		insertCommunityPrice(t, pool, station, "ETHANOL", "L", 6000, "STANDARD", now.Add(-time.Hour), true)
	}
	ruleID := newid(t)
	payload := alwaysPayload(t, map[string]any{"station_ids": stations}, threshold("community", "STANDARD", 6200))
	if _, err := store.Apply(ctx, owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: ruleID, Payload: payload}}}); err != nil {
		t.Fatal(err)
	}
	total, pages, cursor := 0, 0, ""
	for {
		got, err := store.Evaluate(ctx, owner, ruleID, cursor, 2, now)
		if err != nil {
			t.Fatal(err)
		}
		total, pages, cursor = total+got.Candidates, pages+1, got.NextCursor
		if cursor == "" {
			break
		}
	}
	if total != 3 || pages != 2 {
		t.Fatalf("paging total=%d pages=%d", total, pages)
	}
	if _, err := store.Apply(ctx, owner, application.Batch{Commands: []application.Command{{OperationID: newid(t), RuleID: ruleID, ExpectedRevision: 1, Payload: payload}}}); err != nil {
		t.Fatal(err)
	}
	again, err := store.Evaluate(ctx, owner, ruleID, "", 100, now)
	if err != nil || again.Candidates != 3 {
		t.Fatalf("edited rule %+v %v", again, err)
	}
}

// withSchedule replaces the given schedule fields of a rule payload.
func withSchedule(t *testing.T, raw json.RawMessage, fields map[string]any) json.RawMessage {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	maps.Copy(payload["schedule"].(map[string]any), fields)
	out, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

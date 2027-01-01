//go:build integration

package read

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	community "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/community"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

// The city goal and the missions count the same prices: validated, visible and
// inside their own window (B-BR-COIN-21, -22).
func TestGoalAndMissions_COIN21_COIN22(t *testing.T) {
	r, pool, _ := freshReader(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	weekStart, weekEnd := time.Date(2026, 12, 21, 3, 0, 0, 0, time.UTC), time.Date(2026, 12, 28, 3, 0, 0, 0, time.UTC)
	r.clock = func() time.Time { return now }
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%v: %s", err, sql)
		}
	}
	id := func(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-0000000003%02d", n) }
	// Station n stands n*100 m north of the reader, in the reverse order of its
	// name. 90 is closed, 91 has no pin, 92 is in another city.
	station := func(n int, name, status, city string, pin bool) {
		t.Helper()
		exec(`INSERT INTO directory_stations(id,display_name,state,municipality_code,status,address,current_point)
			VALUES($1,$2,'MT',$3,$4,'{"street":"Rua Sintética","cnpj":"11222333000181"}',
			CASE WHEN $5 THEN ST_Project(ST_SetSRID(ST_MakePoint(-56.1,-15.6),4326)::geography, $6::float8*100, 0) END)`, id(n), name, city, status, pin, n)
	}
	price := func(n int, at time.Time, state, extra string) {
		t.Helper()
		exec(`WITH o AS (INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version,hidden_at,deleted_at)
			VALUES(gen_random_uuid(),'token-private',gen_random_uuid()::text,$1,'GASOLINE_REGULAR','L',5990,'STANDARD','',$2,'v1',CASE WHEN $4='hidden' THEN $2::timestamptz END,CASE WHEN $4='deleted' THEN $2::timestamptz END) RETURNING id)
			INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version)
			SELECT gen_random_uuid(),id,s,CASE s WHEN 1 THEN 'VALIDATED' ELSE $3 END,'v1' FROM o, generate_series(1,2) s`, id(n), at, state, extra)
	}
	for n := 1; n <= 9; n++ {
		station(n, fmt.Sprintf("Posto %c", 'J'-rune(n)), "active", "5103403", true)
	}
	station(90, "Posto Fechado", "inactive", "5103403", true)
	station(91, "Posto Sem Pino", "active", "5103403", false)
	station(92, "Posto Vizinho", "active", "5108402", true)
	price(1, weekStart, "VALIDATED", "")                // first instant of the week; still fresh
	price(1, now, "VALIDATED", "")                      // a second fuel or day changes nothing
	price(2, weekStart.Add(-1), "VALIDATED", "")        // Sunday night: last week, but fresh for a mission
	price(3, now.Add(-7*24*time.Hour), "VALIDATED", "") // exactly seven days old: a mission again
	price(4, now, "REJECTED", "")
	price(5, now, "VALIDATED", "hidden")
	price(6, now, "VALIDATED", "deleted")
	price(7, time.Date(2026, 12, 1, 2, 59, 0, 0, time.UTC), "VALIDATED", "") // 30 November in Brasília
	price(92, now, "VALIDATED", "")

	city, err := application.ValidateCity("MT", "5103403")
	if err != nil {
		t.Fatal(err)
	}
	goal, err := r.CityGoal(ctx, city, weekStart, weekEnd)
	if err != nil || goal != (application.CityGoal{Stations: 10, Updated: 1}) || goal.Goal() != 5 {
		t.Fatalf("goal %+v %v", goal, err)
	}
	if empty, err := r.CityGoal(ctx, application.City{State: "MT", Municipality: "5100000"}, weekStart, weekEnd); err != nil || empty.Goal() != 0 {
		t.Fatalf("unknown city %+v %v", empty, err)
	}

	var byName, byDistance []Mission
	for key := ""; ; {
		f, err := application.ValidateCityMissions(city, 3, key)
		if err != nil {
			t.Fatal(err)
		}
		page, next, err := r.CityMissions(ctx, f)
		if err != nil || len(page) == 0 {
			t.Fatalf("city page %v %v", page, err)
		}
		if byName = append(byName, page...); next == "" {
			break
		}
		key = next
	}
	for key := ""; ; {
		f, err := application.ValidateNearbyMissions(-15.6, -56.1, 850, 2, key)
		if err != nil {
			t.Fatal(err)
		}
		page, next, err := r.NearbyMissions(ctx, f)
		if err != nil || len(page) == 0 {
			t.Fatalf("nearby page %v %v", page, err)
		}
		if byDistance = append(byDistance, page...); next == "" {
			break
		}
		key = next
	}
	ids := func(missions []Mission) (out []string) {
		for _, m := range missions {
			out = append(out, m.StationID)
		}
		return out
	}
	if want := []string{id(9), id(8), id(7), id(6), id(5), id(4), id(3), id(91)}; !slices.Equal(ids(byName), want) {
		t.Fatalf("by name %v, want %v", ids(byName), want)
	}
	if want := []string{id(3), id(4), id(5), id(6), id(7), id(8)}; !slices.Equal(ids(byDistance), want) {
		t.Fatalf("by distance %v, want %v", ids(byDistance), want)
	}
	if last := byName[7]; last.Coordinates != nil || last.DistanceM != nil || last.LastPriceDay != nil {
		t.Fatalf("station without a pin %+v", last)
	}
	if day := byName[2].LastPriceDay; day == nil || *day != "2026-11-30" {
		t.Fatalf("last price day %v", day)
	}
	// A refused, hidden or deleted price is not a last price.
	for _, m := range byName[3:6] {
		if m.LastPriceDay != nil {
			t.Errorf("%s shows %s", m.StationName, *m.LastPriceDay)
		}
	}
	first := byDistance[0]
	if first.DistanceM == nil || *first.DistanceM < 299 || *first.DistanceM > 301 || first.Coordinates == nil || len(first.Address) != 1 {
		t.Fatalf("nearest %+v", first)
	}
}

// Station selection stays on the indexes of the national catalog.
func TestMissionPlansUseIndexes_COIN22(t *testing.T) {
	_, pool, _ := freshReader(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		INSERT INTO directory_stations(id,display_name,state,municipality_code,current_point)
			SELECT gen_random_uuid(),'Posto '||n,'MT',(5100000+n%400)::text,ST_SetSRID(ST_MakePoint(-60+n%400*0.02,-15+n%97*0.01),4326)::geography FROM generate_series(1,12000) n;
		INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
			SELECT gen_random_uuid(),'token-'||n%500,n::text,s.id,'ETHANOL','L',3990,'STANDARD','',now()-n*interval '10 minutes','v1'
			FROM (SELECT id,row_number() OVER () n FROM directory_stations, generate_series(1,2)) s;
		INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) SELECT gen_random_uuid(),id,1,'VALIDATED','v1' FROM community_observations;
		ANALYZE directory_stations; ANALYZE community_observations; ANALYZE community_observation_decisions; ANALYZE community_mission_prices`); err != nil {
		t.Fatal(err)
	}
	plans := map[string]string{}
	for name, read := range map[string]func(*community.Queries) error{
		"goal": func(q *community.Queries) error {
			_, err := q.CityGoal(ctx, community.CityGoalParams{State: "MT", MunicipalityCode: "5100007", WeekStart: pgTime(time.Now().Add(-7 * 24 * time.Hour)), WeekEnd: pgTime(time.Now())})
			return err
		},
		"city": func(q *community.Queries) error {
			_, err := q.CityMissions(ctx, community.CityMissionsParams{State: "MT", MunicipalityCode: "5100007", Since: pgTime(time.Now().Add(-7 * 24 * time.Hour)), LimitPlusOne: 21})
			return err
		},
		"nearby": func(q *community.Queries) error {
			_, err := q.NearbyMissions(ctx, community.NearbyMissionsParams{Lat: -14.5, Lon: -57, RadiusM: 3000, Since: pgTime(time.Now().Add(-7 * 24 * time.Hour)), LimitPlusOne: 21})
			return err
		},
	} {
		explained := &explainer{Querier: pool}
		if err := read(community.New(database.PerValue{Querier: explained})); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		plans[name] = explained.plan
	}
	for name, plan := range plans {
		for _, line := range strings.Split(plan, "\n") {
			if strings.HasPrefix(line, "  Buffers:") || strings.HasPrefix(line, "Execution Time:") {
				t.Log(name, line)
			}
		}
		if strings.Contains(plan, "community_observation_decisions") {
			t.Errorf("%s replays decision history", name)
		}
		if !strings.Contains(plan, "Index") || strings.Contains(plan, "Seq Scan on community_observation") || strings.Contains(plan, "Seq Scan on directory_stations") {
			t.Errorf("%s reads a whole table:\n%s", name, plan)
		}
	}
}

// explainer keeps the plan of each read next to its rows.
type explainer struct {
	database.Querier
	plan string
}

func (e *explainer) explain(ctx context.Context, sql string, args []any) {
	rows, err := e.Querier.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF) "+sql, args...)
	if err != nil {
		e.plan = err.Error()
		return
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	e.plan = strings.Join(lines, "\n")
	if err != nil {
		e.plan = err.Error()
	}
}

func (e *explainer) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	e.explain(ctx, sql, args)
	return e.Querier.Query(ctx, sql, args...)
}

func (e *explainer) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	e.explain(ctx, sql, args)
	return e.Querier.QueryRow(ctx, sql, args...)
}

func TestMissionLatestPriceFollowsCorrectionsAndVisibility(t *testing.T) {
	_, pool, _ := freshReader(t)
	ctx := t.Context()
	exec := func(query string) {
		t.Helper()
		if _, err := pool.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO directory_stations(id,display_name,state,municipality_code) VALUES(gen_random_uuid(),'Station','MT','5103403');
 INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
 SELECT gen_random_uuid(),'synthetic',n::text,id,'ETHANOL','L',3990,'STANDARD','',now()-n*interval '1 day','v1'
 FROM directory_stations,generate_series(1,4)n WHERE state='MT';
 INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) SELECT gen_random_uuid(),id,1,'VALIDATED','v1' FROM community_observations;`)
	check := func() {
		t.Helper()
		var match bool
		err := pool.QueryRow(ctx, `SELECT (SELECT max(p.received_at) FROM community_mission_prices p WHERE p.visible AND p.validated)
    IS NOT DISTINCT FROM (SELECT max(o.received_at) FROM community_observations o
    WHERE o.hidden_at IS NULL AND o.deleted_at IS NULL
    AND (SELECT d.to_state FROM community_observation_decisions d WHERE d.observation_id=o.id ORDER BY sequence DESC LIMIT 1)='VALIDATED')`).Scan(&match)
		if err != nil || !match {
			t.Fatalf("latest eligible observation differs from history: %v", err)
		}
	}
	check()
	exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version)
 SELECT gen_random_uuid(),id,seq,CASE seq WHEN 2 THEN 'VALIDATED' ELSE 'REJECTED' END,'v1'
 FROM community_observations, (VALUES (3),(2)) s(seq) WHERE client_submission_id='1'`)
	check()
	exec(`UPDATE community_observations SET hidden_at=now() WHERE client_submission_id='2'`)
	check()
	exec(`UPDATE community_observations SET deleted_at=now() WHERE client_submission_id='3'`)
	check()
	exec(`BEGIN; UPDATE community_observations SET hidden_at=NULL; ROLLBACK`)
	check()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `UPDATE community_observations SET hidden_at=NULL WHERE client_submission_id='2'`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := pool.Exec(ctx, `INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version)
 SELECT gen_random_uuid(),id,2,'REJECTED','v1' FROM community_observations WHERE client_submission_id='2'`)
		done <- err
	}()
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	check()
	exec(`UPDATE community_observations SET deleted_at=now()`)
	check()
}

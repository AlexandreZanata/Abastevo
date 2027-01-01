//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

const correctionStationID = "00000000-0000-4000-8000-000000000001"

func correctionSetup(t *testing.T) (*pgxpool.Pool, application.CorrectionService) {
	t.Helper()
	pool, _, _ := freshRegistryDB(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations
		(id, display_name, address, municipality_code, state)
		VALUES ($1, 'Posto Teste', '{}'::jsonb, '3550308', 'SP')`, correctionStationID); err != nil {
		t.Fatalf("station: %v", err)
	}
	svc := application.CorrectionService{
		Store: CorrectionStore{Pool: pool, Repo: NewRepository(pool)},
		Clock: time.Now,
		NewID: NewUUIDv4,
	}
	return pool, svc
}

func correctionValue(t *testing.T, lat, lon float64) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]float64{"latitude": lat, "longitude": lon})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestCorrectionIntegrationIdempotencyAndOwnership(t *testing.T) {
	_, svc := correctionSetup(t)
	ctx := context.Background()
	owner := "11111111-1111-4111-8111-111111111111"
	foreign := "22222222-2222-4222-8222-222222222222"
	in := application.CorrectionInput{
		StationID: correctionStationID, Field: application.CorrectionFieldLocation,
		ProposedValue: correctionValue(t, -23.55, -46.63), ClientSubmissionID: "k1",
	}
	created, isNew, err := svc.Submit(ctx, owner, "k1", in)
	if err != nil || !isNew || created.Status != application.CorrectionPending {
		t.Fatalf("submit = %+v, new=%v, err=%v", created, isNew, err)
	}
	replay, isNew, err := svc.Submit(ctx, owner, "k1", in)
	if err != nil || isNew || replay.ID != created.ID {
		t.Fatalf("replay = %+v, new=%v, err=%v", replay, isNew, err)
	}
	changed := in
	changed.ProposedValue = correctionValue(t, -23.56, -46.64)
	if _, _, err := svc.Submit(ctx, owner, "k1", changed); !errors.Is(err, application.ErrCorrectionConflict) {
		t.Fatalf("changed body err = %v", err)
	}
	if _, _, err := svc.Submit(ctx, owner, "k2", in); !errors.Is(err, application.ErrCorrectionOpen) {
		t.Fatalf("second open err = %v", err)
	}
	if _, err := svc.Owned(ctx, foreign, created.ID); !errors.Is(err, application.ErrCorrectionNotFound) {
		t.Fatalf("foreign read err = %v", err)
	}
	if err := svc.Cancel(ctx, foreign, created.ID); !errors.Is(err, application.ErrCorrectionNotFound) {
		t.Fatalf("foreign cancel err = %v", err)
	}
	if err := svc.Cancel(ctx, owner, created.ID); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	owned, err := svc.Owned(ctx, owner, created.ID)
	if err != nil || owned.Status != application.CorrectionCancelled {
		t.Fatalf("cancelled = %+v, err=%v", owned, err)
	}
	// A cancelled row no longer blocks a fresh correction for the field.
	if _, _, err := svc.Submit(ctx, owner, "k3", in); err != nil {
		t.Fatalf("resubmit: %v", err)
	}
}

func TestCorrectionIntegrationAcceptedLocationProjectsReviewed(t *testing.T) {
	pool, svc := correctionSetup(t)
	ctx := context.Background()
	owner := "11111111-1111-4111-8111-111111111111"
	in := application.CorrectionInput{
		StationID: correctionStationID, Field: application.CorrectionFieldLocation,
		ProposedValue: correctionValue(t, -23.55, -46.63), ClientSubmissionID: "loc-1",
	}
	created, _, err := svc.Submit(ctx, owner, "loc-1", in)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if err := svc.Decide(ctx, created.ID, application.CorrectionAccepted, "verified against the photo", "staff", "op-1", []byte(`{"source":"test"}`)); err != nil {
		t.Fatalf("decide: %v", err)
	}
	var qual, point string
	if err := pool.QueryRow(ctx, `SELECT current_quality, ST_AsText(current_point) FROM directory_stations WHERE id=$1`, correctionStationID).Scan(&qual, &point); err != nil {
		t.Fatalf("station projection: %v", err)
	}
	if qual != "reviewed" || point == "" {
		t.Fatalf("projection = %q %q", qual, point)
	}
	var revQuality string
	if err := pool.QueryRow(ctx, `SELECT quality FROM directory_location_revisions WHERE station_id=$1 ORDER BY obtained_at DESC LIMIT 1`, correctionStationID).Scan(&revQuality); err != nil {
		t.Fatalf("revision: %v", err)
	}
	if revQuality != "reviewed" {
		t.Fatalf("revision quality = %q", revQuality)
	}
	var decision, reason, kind string
	if err := pool.QueryRow(ctx, `SELECT decision, reason, decider_kind FROM station_correction_decisions WHERE correction_id=$1`, created.ID).Scan(&decision, &reason, &kind); err != nil {
		t.Fatalf("decision audit: %v", err)
	}
	if decision != "accepted" || reason == "" || kind != "staff" {
		t.Fatalf("decision = %q %q %q", decision, reason, kind)
	}
	if err := svc.Decide(ctx, created.ID, application.CorrectionAccepted, "again", "staff", "op-1", nil); !errors.Is(err, application.ErrCorrectionClosed) {
		t.Fatalf("second decision err = %v", err)
	}
}

func TestCorrectionIntegrationConcurrentDecisionsConverge(t *testing.T) {
	_, svc := correctionSetup(t)
	ctx := context.Background()
	owner := "11111111-1111-4111-8111-111111111111"
	created, _, err := svc.Submit(ctx, owner, "race-1", application.CorrectionInput{
		StationID: correctionStationID, Field: application.CorrectionFieldDisplayName,
		ProposedValue: json.RawMessage(`{"value":"Posto Alfa"}`), ClientSubmissionID: "race-1",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results <- svc.Decide(ctx, created.ID, application.CorrectionAccepted, "reviewed", "staff", fmt.Sprintf("op-%d", i), nil)
		}(i)
	}
	wg.Wait()
	close(results)
	var ok, closed int
	for err := range results {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, application.ErrCorrectionClosed):
			closed++
		default:
			t.Fatalf("unexpected decision err: %v", err)
		}
	}
	if ok != 1 || closed != 1 {
		t.Fatalf("concurrent decisions ok=%d closed=%d", ok, closed)
	}
}

func TestCorrectionIntegrationConcurrentOpenFieldConverges(t *testing.T) {
	_, svc := correctionSetup(t)
	ctx := context.Background()
	owner := "11111111-1111-4111-8111-111111111111"
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			_, _, err := svc.Submit(ctx, owner, fmt.Sprintf("open-%d", i), application.CorrectionInput{
				StationID: correctionStationID, Field: application.CorrectionFieldBrand,
				ProposedValue: json.RawMessage(`{"value":"Ipiranga"}`), ClientSubmissionID: fmt.Sprintf("open-%d", i),
			})
			results <- err
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	var ok, open int
	for err := range results {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, application.ErrCorrectionOpen):
			open++
		default:
			t.Fatalf("unexpected submit err: %v", err)
		}
	}
	if ok != 1 || open != 1 {
		t.Fatalf("concurrent open ok=%d open=%d", ok, open)
	}
}

func TestCorrectionIntegrationQuota(t *testing.T) {
	pool, svc := correctionSetup(t)
	ctx := context.Background()
	owner := "11111111-1111-4111-8111-111111111111"
	for i := 0; i < application.MaxCorrectionsPerDay; i++ {
		if _, err := pool.Exec(ctx, `INSERT INTO station_corrections
			(id, station_id, account_id, field, proposed_value, client_submission_id, status, decided_at)
			VALUES ($1,$2,$3,'brand','{"value":"X"}'::jsonb,$4,'accepted',now())`,
			fmt.Sprintf("00000000-0000-4000-8000-%012d", i+10), correctionStationID, owner,
			fmt.Sprintf("quota-%d", i)); err != nil {
			t.Fatalf("seed quota: %v", err)
		}
	}
	_, _, err := svc.Submit(ctx, owner, "quota-over", application.CorrectionInput{
		StationID: correctionStationID, Field: application.CorrectionFieldDisplayName,
		ProposedValue: json.RawMessage(`{"value":"Posto Alfa"}`), ClientSubmissionID: "quota-over",
	})
	if !errors.Is(err, application.ErrCorrectionQuota) {
		t.Fatalf("quota err = %v", err)
	}
}

func TestCorrectionIntegrationQuotaHoldsUnderConcurrency(t *testing.T) {
	pool, svc := correctionSetup(t)
	ctx := context.Background()
	const callers = 8
	for round := range 5 {
		account, _ := NewUUIDv4()
		var stations []string
		for i := range application.MaxCorrectionsPerDay - 1 + callers {
			id, _ := NewUUIDv4()
			if _, err := pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name) VALUES ($1, 'Posto Teste')`, id); err != nil {
				t.Fatal(err)
			}
			stations = append(stations, id)
			if i < application.MaxCorrectionsPerDay-1 {
				if _, _, err := svc.Submit(ctx, account, fmt.Sprint("stored ", i), brandCorrection(id)); err != nil {
					t.Fatal(err)
				}
			}
		}
		refused := countErrors(t, together(callers, func(i int) error {
			_, _, err := svc.Submit(ctx, account, fmt.Sprint("together ", i), brandCorrection(stations[len(stations)-1-i]))
			return err
		}), application.ErrCorrectionQuota)
		var stored int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM station_corrections WHERE account_id = $1`, account).Scan(&stored); err != nil || stored != application.MaxCorrectionsPerDay || refused != callers-1 {
			t.Fatalf("round %d: %d stored, %d refused, %v", round, stored, refused, err)
		}
	}
}

func brandCorrection(stationID string) application.CorrectionInput {
	return application.CorrectionInput{StationID: stationID, Field: application.CorrectionFieldBrand, ProposedValue: json.RawMessage(`{"value":"Ipiranga"}`)}
}

// COR-06: an accepted correction closes the older open ones of its station and
// field, with their own audit rows. Newer ones and other fields stay open.
func TestCorrectionIntegrationAcceptedSupersedesOlder(t *testing.T) {
	pool, svc := correctionSetup(t)
	ctx := context.Background()
	const elsewhere = "00000000-0000-4000-8000-000000000002"
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations (id, display_name, address, municipality_code, state)
		VALUES ($1, 'Posto Vizinho', '{}'::jsonb, '3550308', 'SP')`, elsewhere); err != nil {
		t.Fatal(err)
	}
	people := 0
	send := func(station, field string, value json.RawMessage) string {
		t.Helper()
		people++
		account := fmt.Sprintf("11111111-1111-4111-8111-%012d", people)
		created, _, err := svc.Submit(ctx, account, "key", application.CorrectionInput{StationID: station, Field: field, ProposedValue: value, ClientSubmissionID: "key"})
		if err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	status := func(id string) string {
		t.Helper()
		var status string
		if err := pool.QueryRow(ctx, `SELECT status FROM station_corrections WHERE id=$1`, id).Scan(&status); err != nil {
			t.Fatal(err)
		}
		return status
	}
	brand := json.RawMessage(`{"value":"Alfa"}`)
	first := send(correctionStationID, application.CorrectionFieldBrand, brand)
	matched := send(correctionStationID, application.CorrectionFieldBrand, brand)
	otherField := send(correctionStationID, application.CorrectionFieldAddress, json.RawMessage(`{"street":"Rua A"}`))
	otherStation := send(elsewhere, application.CorrectionFieldBrand, brand)
	refused := send(correctionStationID, application.CorrectionFieldBrand, brand)
	accepted := send(correctionStationID, application.CorrectionFieldBrand, brand)
	newer := send(correctionStationID, application.CorrectionFieldBrand, brand)
	if _, err := pool.Exec(ctx, `UPDATE station_corrections SET status='auto_verified' WHERE id=$1`, matched); err != nil {
		t.Fatal(err)
	}
	if err := svc.Decide(ctx, refused, application.CorrectionRejected, "not this brand", "staff", "op-1", nil); err != nil {
		t.Fatal(err)
	}
	if status(first) != application.CorrectionPending {
		t.Fatal("a refusal closed another correction")
	}
	if err := svc.Decide(ctx, accepted, application.CorrectionAccepted, "seen in the photo", "staff", "op-1", nil); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		first: application.CorrectionSuperseded, matched: application.CorrectionSuperseded, refused: application.CorrectionRejected,
		accepted: application.CorrectionAccepted, newer: application.CorrectionPending,
		otherField: application.CorrectionPending, otherStation: application.CorrectionPending,
	} {
		if got := status(id); got != want {
			t.Errorf("status %q, want %q", got, want)
		}
	}
	var audited int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM station_correction_decisions WHERE correction_id = ANY($1::uuid[]) AND decision='superseded'
		AND decider_kind='system' AND reason<>'' AND evidence->>'accepted_correction_id'=$2`, []string{first, matched}, accepted).Scan(&audited); err != nil || audited != 2 {
		t.Fatalf("superseded rows audited=%d: %v", audited, err)
	}
	if err := svc.Decide(ctx, first, application.CorrectionAccepted, "late", "staff", "op-1", nil); !errors.Is(err, application.ErrCorrectionClosed) {
		t.Fatalf("a superseded correction was decided: %v", err)
	}
	// The person can send a new one for the field.
	if _, _, err := svc.Submit(ctx, "11111111-1111-4111-8111-000000000001", "again", application.CorrectionInput{
		StationID: correctionStationID, Field: application.CorrectionFieldBrand, ProposedValue: brand, ClientSubmissionID: "again"}); err != nil {
		t.Fatalf("a superseded correction still blocks its account: %v", err)
	}
}

// Every pending correction of one field is accepted at the same moment. None of
// the decisions may deadlock, and each row ends once.
func TestCorrectionIntegrationConcurrentAcceptancesConverge(t *testing.T) {
	pool, svc := correctionSetup(t)
	ctx := context.Background()
	const people = 8
	ids := make([]string, people)
	for i := range ids {
		created, _, err := svc.Submit(ctx, fmt.Sprintf("22222222-2222-4222-8222-%012d", i), "key", application.CorrectionInput{
			StationID: correctionStationID, Field: application.CorrectionFieldBrand, ProposedValue: json.RawMessage(`{"value":"Alfa"}`), ClientSubmissionID: "key"})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = created.ID
	}
	var wg sync.WaitGroup
	results := make([]error, people)
	for i, id := range ids {
		wg.Go(func() {
			results[i] = svc.Decide(ctx, id, application.CorrectionAccepted, "reviewed", "staff", "op", nil)
		})
	}
	wg.Wait()
	for i, err := range results {
		if err != nil && !errors.Is(err, application.ErrCorrectionClosed) {
			t.Errorf("decision %d: %v", i, err)
		}
	}
	var open, decisions, last int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status NOT IN ('accepted','superseded')),
		(SELECT count(*) FROM station_correction_decisions), count(*) FILTER (WHERE id=$1 AND status='accepted') FROM station_corrections`, ids[people-1]).Scan(&open, &decisions, &last); err != nil {
		t.Fatal(err)
	}
	if open != 0 || decisions != people || last != 1 {
		t.Fatalf("open=%d decisions=%d newest accepted=%d", open, decisions, last)
	}
}

// COR-01: a correction of any field, also accepted, adds rows only to its own
// tables and to the locations of its station: never a station, a price, a trust
// rating or a representation.
func TestCorrectionIntegrationCreatesNothingElse(t *testing.T) {
	pool, svc := correctionSetup(t)
	ctx := context.Background()
	rows := func() map[string]int {
		t.Helper()
		names, err := pool.Query(ctx, `SELECT c.oid::regclass::text FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
			WHERE n.nspname='public' AND c.relkind='r'`)
		if err != nil {
			t.Fatal(err)
		}
		tables, err := pgx.CollectRows(names, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]int{}
		for _, table := range tables {
			var n int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&n); err != nil {
				t.Fatal(err)
			}
			out[table] = n
		}
		return out
	}
	before := rows()
	for _, known := range []string{"directory_stations", "representation_grants", "station_profiles"} {
		if _, ok := before[known]; !ok {
			t.Fatalf("the table %s is not among the %d read", known, len(before))
		}
	}
	for _, station := range []string{"posto-alfa", "00000000-0000-4000-8000-0000000000ff"} {
		if _, _, err := svc.Submit(ctx, "11111111-1111-4111-8111-111111111111", station, application.CorrectionInput{
			StationID: station, Field: application.CorrectionFieldBrand, ProposedValue: json.RawMessage(`{"value":"Alfa"}`), ClientSubmissionID: station}); err == nil {
			t.Fatalf("a correction was taken for the station %q", station)
		}
	}
	for field, value := range map[string]string{
		application.CorrectionFieldLocation:        `{"latitude":-23.55,"longitude":-46.63}`,
		application.CorrectionFieldDisplayName:     `{"value":"Posto Alfa"}`,
		application.CorrectionFieldBrand:           `{"value":"Alfa"}`,
		application.CorrectionFieldAddress:         `{"street":"Rua A","municipality_code":"3550308","state":"SP"}`,
		application.CorrectionFieldOperatingStatus: `{"status":"permanently_closed"}`,
	} {
		created, _, err := svc.Submit(ctx, "11111111-1111-4111-8111-111111111111", field, application.CorrectionInput{
			StationID: correctionStationID, Field: field, ProposedValue: json.RawMessage(value), ClientSubmissionID: field})
		if err != nil {
			t.Fatalf("%s: %v", field, err)
		}
		if err := svc.Decide(ctx, created.ID, application.CorrectionAccepted, "seen in the photo", "staff", "op-1", nil); err != nil {
			t.Fatalf("%s: %v", field, err)
		}
	}
	added := map[string]int{}
	for table, n := range rows() {
		if n != before[table] {
			added[table] = n - before[table]
		}
	}
	want := map[string]int{"station_corrections": 5, "station_correction_decisions": 5, "directory_location_revisions": 1}
	if !maps.Equal(added, want) {
		t.Fatalf("five accepted corrections added %v, want %v", added, want)
	}
}

// COR-06: a cancellation leaves its decision, as every other move does, and it
// names nobody. A refused cancellation leaves none.
func TestCorrectionIntegrationCancelIsAudited(t *testing.T) {
	pool, svc := correctionSetup(t)
	ctx := t.Context()
	const owner, other = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	created, _, err := svc.Submit(ctx, owner, "cancel-1", application.CorrectionInput{
		StationID: correctionStationID, Field: application.CorrectionFieldBrand, ProposedValue: json.RawMessage(`{"value":"Alfa"}`), ClientSubmissionID: "cancel-1"})
	if err != nil {
		t.Fatal(err)
	}
	decisions := func() string {
		t.Helper()
		var out string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(string_agg(concat_ws('|',decision,reason,decider_kind,decider_id,evidence),';'),'') FROM station_correction_decisions WHERE correction_id=$1`, created.ID).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if err := svc.Cancel(ctx, other, created.ID); !errors.Is(err, application.ErrCorrectionNotFound) || decisions() != "" {
		t.Fatal("another account", err, decisions())
	}
	if err := svc.Cancel(ctx, owner, created.ID); err != nil {
		t.Fatal(err)
	}
	const want = "cancelled|cancelled by the person who sent it|owner||{}"
	if got := decisions(); got != want {
		t.Fatalf("decision %q, want %q", got, want)
	}
	if err := svc.Cancel(ctx, owner, created.ID); !errors.Is(err, application.ErrCorrectionClosed) || decisions() != want {
		t.Fatal("cancelled twice", err, decisions())
	}
	for _, values := range []string{`'accepted','owner',''`, `'cancelled','owner','an account'`, `'unknown','staff',''`} {
		if _, err := pool.Exec(ctx, `INSERT INTO station_correction_decisions(id,correction_id,reason,decision,decider_kind,decider_id) VALUES(gen_random_uuid(),$1,'synthetic',`+values+`)`, created.ID); err == nil {
			t.Error("a decision was taken:", values)
		}
	}
}

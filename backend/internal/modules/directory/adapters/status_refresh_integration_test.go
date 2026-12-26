//go:build integration

package adapters

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registry"
)

const statusCNPJ = "55881177000136"

// statusRegistry reads editions of one synthetic station into a database.
type statusRegistry struct {
	t     *testing.T
	pool  *pgxpool.Pool
	store *registry.PGStore
	canon RegistryCanonicalizer
}

func newStatusRegistry(t *testing.T) *statusRegistry {
	pool, store, canon := freshRegistryDB(t)
	return &statusRegistry{t: t, pool: pool, store: store, canon: canon}
}

// stage stores an edition in which the registry gives the station a situation.
func (r *statusRegistry) stage(edition, situation string) registry.Report {
	r.t.Helper()
	csv := "CNPJ;RAZAO_SOCIAL;COD_IBGE;UF;SITUACAO\n" + statusCNPJ + ";POSTO SINTETICO LTDA;3550308;SP;" + situation + "\n"
	report, err := registry.StageCSV(context.Background(), r.store, edition, strings.NewReader(csv), registry.Limits{MaxBytes: 1 << 20, MaxRows: 100, BatchSize: 10})
	if err != nil || report.State != "complete" {
		r.t.Fatalf("stage %s: %+v, %v", edition, report, err)
	}
	return report
}

func (r *statusRegistry) reconcile(edition string) {
	r.t.Helper()
	if report, err := registry.ReconcileRun(context.Background(), r.store, r.canon, registry.SourceCSV, edition); err != nil {
		r.t.Fatalf("reconcile %s: %+v, %v", edition, report, err)
	}
}

func (r *statusRegistry) refresh(edition, situation string) registry.Report {
	r.t.Helper()
	report := r.stage(edition, situation)
	r.reconcile(edition)
	return report
}

func (r *statusRegistry) text(sql string, args ...any) string {
	r.t.Helper()
	var out string
	if err := r.pool.QueryRow(context.Background(), sql, args...).Scan(&out); err != nil {
		r.t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func (r *statusRegistry) status() string {
	r.t.Helper()
	return r.text("SELECT status FROM directory_stations")
}

func (r *statusRegistry) list() {
	r.t.Helper()
	if _, err := r.pool.Exec(context.Background(), "UPDATE directory_stations SET status = 'active'"); err != nil {
		r.t.Fatal(err)
	}
}

// B-BR-D14: an edition that repeats an earlier row word for word says it again, so
// a listed station that the registry still does not authorise leaves the lists.
func TestAnUnchangedRowOfALaterEditionCounts(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "CANCELADA")
	if got := r.status(); got != "revoked" {
		t.Fatalf("status = %q", got)
	}
	r.list()
	facts := "SELECT xmin::text || facts_source_clock::text FROM directory_stations"
	if report := r.stage("day-2", "CANCELADA"); report.Accepted != 0 || report.Duplicates != 1 {
		t.Fatalf("the second edition is not the same row: %+v", report)
	}
	clock := r.text("SELECT facts_source_clock::text FROM directory_stations")
	r.reconcile("day-2")
	if got := r.status(); got != "revoked" {
		t.Errorf("status = %q after an edition that repeats the revocation", got)
	}
	// It repeats the status only: the facts came with the first edition.
	if got := r.text("SELECT facts_source_clock::text FROM directory_stations"); got != clock {
		t.Errorf("the clock of the facts moved from %s to %s", clock, got)
	}
	// And a third one changes nothing, so it writes nothing.
	before := r.text(facts)
	r.refresh("day-3", "CANCELADA")
	if got := r.text(facts); got != before {
		t.Error("an edition without news wrote the station")
	}
}

// The registry suspends, authorises and suspends again with the same words.
func TestARowThatComesBackCounts(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "SUSPENSA")
	r.refresh("day-2", "ATIVA")
	if got := r.status(); got != "suspended" {
		t.Fatalf("status = %q: an edition never lists a station again", got)
	}
	r.list()
	r.refresh("day-3", "ATIVA")
	if got := r.status(); got != "active" {
		t.Fatalf("status = %q", got)
	}
	r.refresh("day-4", "SUSPENSA")
	if got := r.status(); got != "suspended" {
		t.Errorf("status = %q after the row of the first edition came back", got)
	}
}

// A row that only an edition without an end brought belongs to the next one that
// has it, with the name and the address.
func TestARowOfAFailedEditionIsReadWithTheNext(t *testing.T) {
	r := newStatusRegistry(t)
	const two = "CNPJ;RAZAO_SOCIAL;COD_IBGE;UF;SITUACAO\n" + statusCNPJ + ";POSTO SINTETICO LTDA;3550308;SP;CANCELADA\n04218406000104;POSTO ALFA LTDA;3550308;SP;ATIVA\n"
	limits := registry.Limits{MaxBytes: 1 << 20, MaxRows: 1, BatchSize: 10}
	if report, err := registry.StageCSV(t.Context(), r.store, "day-1", strings.NewReader(two), limits); err != nil || report.State != "failed" || report.Accepted != 1 {
		t.Fatalf("stage: %+v, %v", report, err)
	}
	limits.MaxRows = 100
	if report, err := registry.StageCSV(t.Context(), r.store, "day-2", strings.NewReader(two), limits); err != nil || report.State != "complete" {
		t.Fatalf("stage: %+v, %v", report, err)
	}
	if report, err := registry.ReconcileRun(t.Context(), r.store, r.canon, registry.SourceCSV, "day-2"); err != nil || report.Reconciled != 2 {
		t.Errorf("reconcile: %+v, %v; want both rows", report, err)
	}
	if got := r.text("SELECT COALESCE(string_agg(status || ' ' || legal_name, ', ' ORDER BY legal_name), '') FROM directory_stations"); got != "active POSTO ALFA LTDA, revoked POSTO SINTETICO LTDA" {
		t.Errorf("stations: %s", got)
	}
}

// A published row that says nothing about the authorisation is not kept twice.
func TestARepeatedRowWithoutAWordLeavesNothing(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "")
	r.refresh("day-2", "")
	r.stage("day-3", "")
	if got := r.text("SELECT count(*) || ' ' || (SELECT count(*) FROM registry_run_assertions) FROM registry_assertions"); got != "1 0" {
		t.Errorf("rows and repetitions: %s, want one row and none", got)
	}
}

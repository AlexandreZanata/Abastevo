//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters/registry"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

const reactivationReason = "operator op-1: synthetic mistake"

// writeAudit stands in for the port of the admin module.
func writeAudit(ctx context.Context, tx pgx.Tx, record application.AuditRecord) error {
	_, err := tx.Exec(ctx, `INSERT INTO admin_audit_events (action, target_type, target_id, reason, before, after) VALUES ($1, $2, $3, $4, $5, $6)`,
		record.Action, record.TargetType, record.TargetID, record.Reason, record.Before, record.After)
	return err
}

func (r *statusRegistry) request(against string) ReactivationRequest {
	r.t.Helper()
	return ReactivationRequest{StationID: r.text("SELECT id::text FROM directory_stations"), Reason: reactivationReason, Against: against, Apply: true}
}

func (r *statusRegistry) reactivate(in ReactivationRequest) (application.Reactivation, error) {
	r.t.Helper()
	return r.canon.Repo.ReactivateStation(r.t.Context(), in, writeAudit)
}

func (r *statusRegistry) putBack(against string) {
	r.t.Helper()
	if _, err := r.reactivate(r.request(against)); err != nil {
		r.t.Fatalf("put back: %v", err)
	}
	if got := r.status(); got != "active" {
		r.t.Fatalf("status = %q after the station was put back", got)
	}
}

func (r *statusRegistry) audits() string {
	r.t.Helper()
	return r.text("SELECT count(*)::text FROM admin_audit_events WHERE action = 'admin.station.reactivate'")
}

// The first answer only shows, the second one writes the status and one audit
// record, and the third one has nothing left to do.
func TestReactivationShowsThenWritesOnce(t *testing.T) {
	r := newStatusRegistry(t)
	run := r.refresh("day-1", "CANCELADA")
	in := r.request("")
	in.Apply = false
	for name, request := range map[string]ReactivationRequest{"id": in, "CNPJ": {CNPJ: statusCNPJ, Reason: reactivationReason}} {
		got, err := r.reactivate(request)
		if err != nil || got.StationID != in.StationID || got.Name != "POSTO SINTETICO LTDA" || got.Status != "revoked" || got.Registry.Says != "revoked" ||
			got.Registry.Source != registry.SourceCSV || got.Registry.ReadAt.IsZero() {
			t.Fatalf("by %s: %+v, %v", name, got, err)
		}
	}
	for against, want := range map[string]error{"": application.ErrRegistryRefuses, "suspended": application.ErrRegistryDiffers} {
		if _, err := r.reactivate(r.request(against)); !errors.Is(err, want) {
			t.Errorf("applied against %q: %v, want %v", against, err, want)
		}
	}
	if r.status() != "revoked" || r.audits() != "0" {
		t.Fatalf("status %s and %s audit records before anything was applied", r.status(), r.audits())
	}

	r.putBack("revoked")
	until := r.text("SELECT to_json(finished_at AT TIME ZONE 'UTC')#>>'{}' || 'Z' FROM registry_source_runs WHERE id = $1", run.RunID)
	want := fmt.Sprintf(`station %s %s {"status": "revoked", "registry": {"says": "revoked", "source": "registry-csv", "read_at": "%s"}} {"status": "active", "registry_read_until": "%s"}`,
		in.StationID, reactivationReason, until, until)
	if got := r.text(`SELECT concat_ws(' ', target_type, target_id, reason, before, after) FROM admin_audit_events WHERE at IS NOT NULL`); got != want {
		t.Errorf("audit record\n%s, want\n%s", got, want)
	}

	for _, against := range []string{"revoked", ""} {
		got, err := r.reactivate(r.request(against))
		if !errors.Is(err, application.ErrStationListed) || got.LastReason != reactivationReason || got.LastAt.IsZero() {
			t.Errorf("a repeated command: %+v, %v", got, err)
		}
	}
	if got := r.audits(); got != "1" {
		t.Errorf("%s audit records, want 1", got)
	}
}

// The newest word counts, whichever source of the registry says it.
func TestReactivationReadsTheNewestWord(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "CANCELADA")
	r.refresh("day-2", "ATIVA")
	in := r.request("revoked")
	if got, err := r.reactivate(in); !errors.Is(err, application.ErrRegistryDiffers) || got.Registry.Says != "authorized" {
		t.Fatalf("against a word that the registry took back: %+v, %v", got, err)
	}
	// An edition without an end and a row without a word say nothing.
	r.stage("day-3", "")
	r.act("run-open", "revoked", false)
	in.Against, in.Apply = "", false
	if got, err := r.reactivate(in); err != nil || got.Registry.Says != "authorized" {
		t.Fatalf("%+v, %v", got, err)
	}
	r.act("run-act", "suspended", true)
	in.Apply = true
	got, err := r.reactivate(in)
	if !errors.Is(err, application.ErrRegistryRefuses) || got.Registry.Says != "suspended" || got.Registry.Source != "dou-acts" ||
		got.Registry.Effective.Format(time.DateOnly) != "2026-01-02" {
		t.Fatalf("an act of the official gazette: %+v, %v", got, err)
	}
	// The first edition says it again word for word.
	r.stage("day-4", "CANCELADA")
	if got, err := r.reactivate(in); !errors.Is(err, application.ErrRegistryRefuses) || got.Registry.Says != "revoked" || got.Registry.Source != registry.SourceCSV {
		t.Fatalf("a row that came back: %+v, %v", got, err)
	}
	r.stage("day-5", "ATIVA")
	r.putBack("")
}

// Two rows of one edition on the same station: the refresh delists it, so the
// operator reads the word that refuses. The ids of the rows are random, so one
// edition alone could give that answer by chance.
func TestReactivationReadsTheRefusalOfAnEditionWithBothWords(t *testing.T) {
	r := newStatusRegistry(t)
	for i := range 8 {
		edition, row := fmt.Sprintf("day-%d", i), fmt.Sprintf("%s;POSTO SINTETICO %d LTDA;3550308;SP;", statusCNPJ, i)
		csv := "CNPJ;RAZAO_SOCIAL;COD_IBGE;UF;SITUACAO\n" + row + "CANCELADA\n" + row + "ATIVA\n"
		if report, err := registry.StageCSV(t.Context(), r.store, edition, strings.NewReader(csv), registry.Limits{MaxBytes: 1 << 20, MaxRows: 10, BatchSize: 10}); err != nil || report.Accepted != 2 {
			t.Fatalf("stage: %+v, %v", report, err)
		}
		r.reconcile(edition)
		if got, err := r.reactivate(r.request("")); !errors.Is(err, application.ErrRegistryRefuses) || got.Registry.Says != "revoked" {
			t.Fatalf("%+v, %v", got, err)
		}
		r.putBack("revoked")
	}
}

// act stages one act of the official gazette on the station.
func (r *statusRegistry) act(snapshot, word string, complete bool) {
	r.t.Helper()
	id := newTestUUID(r.t)
	if _, _, err := r.store.CreateRun(r.t.Context(), id, "dou-acts", snapshot, snapshot); err != nil {
		r.t.Fatal(err)
	}
	if _, err := r.store.StageAssertion(r.t.Context(), registry.Assertion{
		Source: "dou-acts", SourceKey: statusCNPJ, Checksum: snapshot, DisplayName: "POSTO SINTETICO LTDA", AuthState: word,
		Address: map[string]string{}, Eligibility: "ineligible", LocationQuality: "unknown",
		EffectiveDate: pgtype.Date{Time: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), Valid: true},
	}.WithRun(id)); err != nil {
		r.t.Fatal(err)
	}
	if complete {
		if err := r.store.FinishRun(r.t.Context(), id, "complete", 1, 0, 0, ""); err != nil {
			r.t.Fatal(err)
		}
	}
}

func newTestUUID(t *testing.T) string {
	t.Helper()
	id, err := NewUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestReactivationRefusals(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "CANCELADA")
	station := r.request("").StationID
	refused := func(name string, in ReactivationRequest, want error) {
		t.Helper()
		in.Reason, in.Against, in.Apply = reactivationReason, "revoked", true
		if _, err := r.reactivate(in); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	refused("an unknown id", ReactivationRequest{StationID: newTestUUID(t)}, application.ErrUnknownStation)
	refused("an unknown CNPJ", ReactivationRequest{CNPJ: "04218406000104"}, application.ErrUnknownStation)

	// The CNPJ moved to another station: which of the two was delisted by mistake?
	if err := r.canon.Repo.RetireIdentifier(t.Context(), "CNPJ", statusCNPJ); err != nil {
		t.Fatal(err)
	}
	refused("a CNPJ that the station no longer has", ReactivationRequest{CNPJ: statusCNPJ}, application.ErrUnclearStation)
	other, err := r.canon.Repo.ResolveCNPJ(t.Context(), statusCNPJ, "POSTO SEGUINTE", nil)
	if err != nil || other.ID == station {
		t.Fatalf("%+v, %v", other, err)
	}
	refused("a CNPJ of two stations", ReactivationRequest{CNPJ: statusCNPJ}, application.ErrUnclearStation)
	refused("an active station", ReactivationRequest{StationID: other.ID}, application.ErrStationListed)
	if _, err := r.pool.Exec(t.Context(), "UPDATE directory_stations SET status = 'in review' WHERE id = $1", other.ID); err != nil {
		t.Fatal(err)
	}
	refused("a status that no rule names", ReactivationRequest{StationID: other.ID}, application.ErrStatusUnknown)
	if got := r.text("SELECT string_agg(status, ', ' ORDER BY status) FROM directory_stations"); got != "in review, revoked" || r.audits() != "0" {
		t.Errorf("stations %s and %s audit records after refusals", got, r.audits())
	}

	// No edition can name the station that lost its CNPJ, so nothing would take it
	// off the lists again. The first answer says it too.
	refused("a station without a CNPJ", ReactivationRequest{StationID: station}, application.ErrStationWithoutCNPJ)
	if _, err := r.reactivate(ReactivationRequest{StationID: station, Reason: reactivationReason}); !errors.Is(err, application.ErrStationWithoutCNPJ) {
		t.Errorf("the first answer on a station without a CNPJ: %v", err)
	}
	if got := r.text("SELECT status FROM directory_stations WHERE id = $1", station); got != "revoked" || r.audits() != "0" {
		t.Errorf("status %s and %s audit records of the station without a CNPJ", got, r.audits())
	}
}

// A registry that never said a word on the authorisation leaves nothing to settle.
func TestReactivationWithoutAWordOfTheRegistry(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "")
	if _, err := r.pool.Exec(t.Context(), "UPDATE directory_stations SET status = 'suspended'"); err != nil {
		t.Fatal(err)
	}
	if got, err := r.reactivate(r.request("")); err != nil || got.Registry.Says != "" {
		t.Errorf("%+v, %v", got, err)
	}
	if got := r.text("SELECT after::text FROM admin_audit_events"); got != `{"status": "active"}` {
		t.Errorf("audit record %s", got)
	}
}

// B-BR-D14: what the registry had said by then is settled, and what it says next counts.
func TestTheNextEditionAfterAReactivation(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "CANCELADA")
	r.stage("day-2", "CANCELADA") // complete, and its reconcile is still in the queue
	r.putBack("revoked")
	want := func(step, status string) {
		t.Helper()
		if got := r.status(); got != status {
			t.Fatalf("%s: status = %q, want %q", step, got, status)
		}
	}
	r.reconcile("day-2")
	want("the edition that the operator had read", "active")
	r.reconcile("day-1")
	want("a retry of an older one", "active")
	r.refresh("day-3", "")
	want("an edition without a word", "active")
	r.refresh("day-4", "ATIVA")
	want("an edition that authorises it", "active")
	r.refresh("day-5", "CANCELADA")
	want("an edition that repeats the revocation", "revoked")
	r.refresh("day-6", "ATIVA")
	want("the registry lists nobody again", "revoked")
	r.putBack("")
	r.refresh("day-7", "SUSPENSA")
	want("an edition with another word", "suspended")
	r.reconcile("day-5")
	want("an edition older than the last decision", "suspended")
	if got := r.audits(); got != "2" {
		t.Errorf("%s audit records, want 2", got)
	}
}

// A connection that ends during the commit leaves a doubt, not a refusal.
func TestReactivationWithoutAnAnswerToTheCommit(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "CANCELADA")
	_, err := r.canon.Repo.ReactivateStation(t.Context(), r.request("revoked"), func(ctx context.Context, tx pgx.Tx, record application.AuditRecord) error {
		if err := writeAudit(ctx, tx, record); err != nil {
			return err
		}
		return tx.Conn().PgConn().Conn().Close()
	})
	if !errors.Is(err, application.ErrNotConfirmed) {
		t.Errorf("%v, want %v", err, application.ErrNotConfirmed)
	}
}

func TestReactivationTwiceAtOnce(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "SUSPENSA")
	in := r.request("suspended")
	results := make(chan error, 4)
	for range cap(results) {
		go func() {
			_, err := r.canon.Repo.ReactivateStation(context.Background(), in, writeAudit)
			results <- err
		}()
	}
	written := 0
	for range cap(results) {
		switch err := <-results; {
		case err == nil:
			written++
		case !errors.Is(err, application.ErrStationListed):
			t.Errorf("%v", err)
		}
	}
	if written != 1 || r.audits() != "1" || r.status() != "active" {
		t.Errorf("%d commands wrote, %s audit records, status %s", written, r.audits(), r.status())
	}
}

// waiting returns when one more statement waits for the lock of a row.
func (r *statusRegistry) waiting() {
	r.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if r.text("SELECT count(*)::text FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") != "0" {
			return
		}
	}
	r.t.Fatal("nothing waits for the station")
}

// A refresh that meets the command keeps both decisions: it waits, and then only
// what the operator had not read delists the station.
func TestARefreshDuringAReactivation(t *testing.T) {
	for _, step := range []struct{ name, edition, status string }{
		{"the edition that the operator had read", "day-1", "active"},
		{"an edition that ended meanwhile", "day-2", "revoked"},
	} {
		t.Run(step.name, func(t *testing.T) {
			r := newStatusRegistry(t)
			r.refresh("day-1", "CANCELADA")
			decided, proceed, done := make(chan struct{}), make(chan struct{}), make(chan error, 2)
			release := sync.OnceFunc(func() { close(proceed) })
			defer release()
			in := r.request("revoked")
			go func() {
				_, err := r.canon.Repo.ReactivateStation(context.Background(), in, func(ctx context.Context, tx pgx.Tx, record application.AuditRecord) error {
					close(decided)
					<-proceed
					return writeAudit(ctx, tx, record)
				})
				done <- err
			}()
			select {
			case <-decided:
			case err := <-done:
				t.Fatalf("the command ended early: %v", err)
			}
			if step.edition != "day-1" {
				r.stage(step.edition, "CANCELADA")
			}
			go func() {
				_, err := registry.ReconcileRun(context.Background(), r.store, r.canon, registry.SourceCSV, step.edition)
				done <- err
			}()
			r.waiting()
			release()
			for range 2 {
				if err := <-done; err != nil {
					t.Fatal(err)
				}
			}
			if r.status() != step.status || r.audits() != "1" {
				t.Errorf("status %s with %s audit records, want %s", r.status(), r.audits(), step.status)
			}
		})
	}
}

// The command that waits for a refresh reads what the refresh brought.
func TestAReactivationDuringARefresh(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "CANCELADA")
	r.refresh("day-2", "ATIVA")
	in := r.request("")
	tx, err := r.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), "SELECT 1 FROM directory_stations FOR NO KEY UPDATE"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := r.canon.Repo.ReactivateStation(context.Background(), in, writeAudit)
		done <- err
	}()
	r.waiting()
	r.stage("day-3", "CANCELADA")
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, application.ErrRegistryRefuses) {
		t.Errorf("%v, want the new word of the registry", err)
	}
	if r.status() != "revoked" || r.audits() != "0" {
		t.Errorf("status %s, %s audit records", r.status(), r.audits())
	}
}

// The second server follows the primary database and cannot write: also the first
// answer comes from the primary, because the copy may be late.
func TestReactivationOnAReadOnlyCopy(t *testing.T) {
	r := newStatusRegistry(t)
	r.refresh("day-1", "CANCELADA")
	in := r.request("revoked")
	config := r.pool.Config()
	config.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(t.Context(), config)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	for _, request := range []ReactivationRequest{in, {StationID: in.StationID}, {CNPJ: "04218406000104"}} {
		if _, err := NewRepository(pool).ReactivateStation(t.Context(), request, writeAudit); !errors.Is(err, application.ErrReadOnlyCopy) {
			t.Errorf("%+v: %v", request, err)
		}
	}
	if r.status() != "revoked" {
		t.Error("the refused command changed the station")
	}
}

//go:build integration

package adapters

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

// A deleted account's suggestions and corrections close and stop leading to it.
// Notes, evidence references and what review did not accept go; the rows, their
// decisions and an accepted value stay, because station facts read them
// (B-BR-COR-07).
func TestEraseAccountStationIntake(t *testing.T) {
	pool, corrections := correctionSetup(t)
	ctx := context.Background()
	const owner, other = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
	query := directory.New(pool)
	suggest := application.IntakeService{Store: IntakeStore{Q: query, Pool: pool}, Clock: corrections.Clock, NewID: NewUUIDv4}
	list := func(sql string, args ...any) []string {
		t.Helper()
		rows, err := pool.Query(ctx, sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	for i, state := range []string{"pending", "approved", "rejected", "cancelled"} {
		input := intakeInput()
		input.EvidenceRef = "synthetic-evidence"
		row, _, err := suggest.Submit(ctx, owner, "suggestion-"+state, input)
		if err != nil {
			t.Fatal(err)
		}
		exec(`UPDATE station_suggestions SET state=$2,decided_at=CASE WHEN $2='pending' THEN NULL ELSE now() END WHERE id=$1`, row.ID, state)
		if state == "approved" || state == "rejected" {
			exec(`INSERT INTO suggestion_decisions(id,suggestion_id,decision,reason) VALUES($1,$2,$3,'synthetic reason')`, fmt.Sprintf("00000000-0000-4000-8000-%012d", i), row.ID, state)
		}
	}
	kept, _, err := suggest.Submit(ctx, other, "kept", intakeInput())
	if err != nil {
		t.Fatal(err)
	}

	correct := func(account, field, value, status string) string {
		t.Helper()
		row, _, err := corrections.Submit(ctx, account, field+status, application.CorrectionInput{StationID: correctionStationID, Field: field,
			ProposedValue: []byte(value), Note: "synthetic note", EvidenceRef: "synthetic-evidence", ProximityBucket: "within_50m", ClientSubmissionID: field + status})
		if err != nil {
			t.Fatal(err)
		}
		switch status {
		case "pending":
		case "auto_verified":
			exec(`UPDATE station_corrections SET status='auto_verified' WHERE id=$1`, row.ID)
		default:
			if err := corrections.Decide(ctx, row.ID, status, "synthetic reason", "staff", "operator", []byte(`{"source":"synthetic"}`)); err != nil {
				t.Fatal(err)
			}
		}
		return row.ID
	}
	correct(owner, application.CorrectionFieldDisplayName, `{"value":"Accepted name"}`, "accepted")
	correct(owner, application.CorrectionFieldBrand, `{"value":"Rejected brand"}`, "rejected")
	correct(owner, application.CorrectionFieldAddress, `{"street":"Synthetic street"}`, "auto_verified")
	correct(owner, application.CorrectionFieldLocation, `{"latitude":-23.55,"longitude":-46.63}`, "pending")
	keptCorrection := correct(other, application.CorrectionFieldBrand, `{"value":"Other brand"}`, "pending")
	decided := list(`SELECT decided_at::text FROM station_corrections WHERE status='accepted'`)

	for run, want := range []bool{false, false, true, true} {
		done, err := EraseAccountBatch(ctx, pool, owner, 2)
		if err != nil || done != want {
			t.Fatalf("run %d: done %v, want %v (%v)", run, done, want, err)
		}
	}
	for _, table := range []string{"station_suggestions", "station_corrections"} {
		if left := list(`SELECT to_jsonb(r)::text FROM `+table+` r WHERE strpos(to_jsonb(r)::text,$1)>0`, owner); len(left) != 0 {
			t.Errorf("%s still leads to the account: %v", table, left)
		}
	}
	got := list(`SELECT state||' '||evidence_ref||(proposal ? 'EvidenceRef')::text||' '||COALESCE(proposal->>'DisplayName','-') FROM station_suggestions
		WHERE account_id=id AND client_submission_id=id::text ORDER BY 1`)
	if want := []string{"approved false Posto Novo", "cancelled false -", "cancelled false -", "rejected false -"}; !slices.Equal(got, want) {
		t.Errorf("suggestions %q, want %q", got, want)
	}
	got = list(`SELECT field||' '||status||' '||note||evidence_ref||proximity_bucket||proposed_value::text||' '||(decided_at IS NOT NULL)::text FROM station_corrections
		WHERE account_id=id AND client_submission_id=id::text ORDER BY 1`)
	if want := []string{"address cancelled {} true", "brand rejected {} true", `display_name accepted {"value": "Accepted name"} true`, "location cancelled {} true"}; !slices.Equal(got, want) {
		t.Errorf("corrections %q, want %q", got, want)
	}
	if after := list(`SELECT decided_at::text FROM station_corrections WHERE status='accepted'`); !slices.Equal(after, decided) {
		t.Errorf("the decision moved from %v to %v", decided, after)
	}
	if n := list(`SELECT decision FROM suggestion_decisions UNION ALL SELECT decision FROM station_correction_decisions ORDER BY 1`); !slices.Equal(n, []string{"accepted", "approved", "cancelled", "cancelled", "rejected", "rejected"}) {
		t.Errorf("decisions %v", n)
	}
	if n := list(`SELECT c.field||' '||d.reason||' '||d.decider_kind||d.decider_id FROM station_correction_decisions d JOIN station_corrections c ON c.id=d.correction_id WHERE d.decision='cancelled' ORDER BY 1`); !slices.Equal(n, []string{"address the account was deleted owner", "location the account was deleted owner"}) {
		t.Errorf("cancelled corrections %v", n)
	}
	station, err := mustUUID(correctionStationID)
	if err != nil {
		t.Fatal(err)
	}
	if name, err := query.AcceptedStationName(ctx, station); err != nil || name != "Accepted name" {
		t.Errorf("accepted name %q %v", name, err)
	}

	// Nothing of the account waits for review; the other account's rows do.
	if rows, err := (IntakeStore{Q: query}).TakePending(ctx, 10); err != nil || len(rows) != 1 || rows[0].ID != kept.ID || rows[0].AccountID != other {
		t.Errorf("suggestions waiting %+v %v", rows, err)
	}
	if rows, err := (CorrectionStore{Pool: pool}).ListPending(ctx, 10); err != nil || len(rows) != 1 || rows[0].ID != keptCorrection || rows[0].Note != "synthetic note" {
		t.Errorf("corrections waiting %+v %v", rows, err)
	}
	closed := list(`SELECT id::text FROM station_corrections WHERE field='location'`)[0]
	if err := corrections.Decide(ctx, closed, application.CorrectionAccepted, "late", "staff", "operator", nil); !errors.Is(err, application.ErrCorrectionClosed) {
		t.Errorf("a closed correction was decided: %v", err)
	}
	if _, err := EraseAccountBatch(ctx, pool, "not-an-id", 2); err == nil {
		t.Error("an invalid account id must fail")
	}
}

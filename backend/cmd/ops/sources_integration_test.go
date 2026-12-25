//go:build integration

package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	officialjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
)

// The operator lists and accepts on the login that the release script makes. It
// can add an acceptance and never change one.
func TestHeldWeeksOnTheRuntimeScriptRole(t *testing.T) {
	f := orgtest.New(t)
	ctx := t.Context()
	week := officialjobs.WeekStart(time.Now().UTC()).AddDate(0, 0, -7)
	station, err := directory.NewRepository(f.Admin).ResolveCNPJ(ctx, "11222333000181", "Posto B", nil)
	if err != nil {
		t.Fatal(err)
	}
	owner := adapters.NewImporter(f.Admin)
	hold := func(start time.Time, checksum string, found ...domain.Finding) {
		t.Helper()
		begun, err := owner.BeginRun(ctx, domain.ImportKey{
			SourceURL: "https://example.test/" + start.Format(time.DateOnly), SourceChecksum: checksum, ParserVersion: officialjobs.ParserVersion,
		}, start, start.AddDate(0, 0, 6))
		if err != nil {
			t.Fatal(err)
		}
		tally := domain.QuarantineTally{Found: found}
		tally.Add("invalid-price", "11222333000181")
		if _, err := owner.StageBatch(ctx, begun.RevisionID, []domain.PriceRow{{
			StationID: station.ID, Product: "ETHANOL", Unit: "L", AmountMilli: 4000, RawText: "4,000", CollectedOn: start.AddDate(0, 0, 2), SourceRow: 9,
		}}, &tally); err != nil {
			t.Fatal(err)
		}
		if done, err := owner.FinishRun(ctx, begun.RunID, begun.RevisionID, &tally); err != nil || done.Published {
			t.Fatalf("finish = %+v, %v", done, err)
		}
	}
	doubtful, wrong := "sha256:"+strings.Repeat("a1", 32), "sha256:"+strings.Repeat("b2", 32)
	hold(week.AddDate(0, 0, -7), wrong, domain.Finding{Code: domain.HoldUnitMismatch, Detail: "30 of 100 rows"})
	hold(week, doubtful)

	role, secret := f.ProvisionScriptRole(t)
	pool := f.ScriptRuntimePool(t, role, secret, 2)
	runtime := adapters.NewImporter(pool)
	since := week.AddDate(0, 0, -70)
	var out bytes.Buffer
	if err := listSources(ctx, runtime, since, &out); err != nil {
		t.Fatal(err)
	}
	command := "ops sources accept --source anp-survey --checksum " + doubtful + ` --reasons quarantine-share --text "<why>"`
	for _, want := range []string{
		"anp-survey: 2 held", "quarantine-share: more than 1% of the rows could not be used (1 of 2 rows, most of them invalid-price (1))",
		command, "unit-mismatch: prices came in a unit that is not the one of the fuel (30 of 100 rows)", "cannot be accepted", "no prices yet",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the list does not say %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "11222333000181") {
		t.Error("the list shows a CNPJ")
	}

	decision := adapters.Acceptance{Checksum: doubtful, Reasons: []string{domain.HoldQuarantineShare}, Note: "one broken row", OperatorID: "op-7"}
	for _, want := range []string{"accepted: week " + week.Format(time.DateOnly) + ", by op-7", "already accepted: week"} {
		out.Reset()
		if err := acceptSource(ctx, runtime, decision, since, &out); err != nil || !strings.HasPrefix(out.String(), want) || !strings.Contains(out.String(), "(queued)") {
			t.Errorf("accept = %q, %v; want %q", out.String(), err, want)
		}
	}
	decision.Checksum = wrong
	decision.Reasons = []string{domain.HoldQuarantineShare, domain.HoldUnitMismatch}
	if err := acceptSource(ctx, runtime, decision, since, &out); err == nil || !strings.Contains(err.Error(), "never be accepted") {
		t.Errorf("a wrong unit: %v", err)
	}
	out.Reset()
	if err := listSources(ctx, runtime, since, &out); err != nil || !strings.Contains(out.String(), "accepted  by op-7") {
		t.Errorf("list after the acceptance = %v\n%s", err, out.String())
	}
	var queued int
	if err := f.Admin.QueryRow(ctx, "SELECT count(*) FROM job_queue WHERE kind = 'anp-import' AND payload->>'checksum' = $1", doubtful).Scan(&queued); err != nil || queued != 1 {
		t.Errorf("%d imports queued, %v", queued, err)
	}
	// The command shows the state of every source first, also where the database only
	// reads, as on the second server.
	if _, err := f.Admin.Exec(ctx, `INSERT INTO source_checks (source, checked_on, state, reason, since, edition, edition_on, detail, answer, failure, failed_days, checked_at)
		VALUES ('road-tolls', current_date, 'LATE', 'older-than-limit', current_date, '', '2026-01-02', '', 'ok', '', 0, now())`); err != nil {
		t.Fatal(err)
	}
	standby := pool.Config()
	standby.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	reader, err := pgxpool.NewWithConfig(ctx, standby)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	out.Reset()
	if err := showSources(ctx, reader, since, &out); err != nil {
		t.Fatal(err)
	}
	if health, held := strings.Index(out.String(), "older-than-limit: "), strings.Index(out.String(), "anp-survey: 2 held"); health < 0 || held < health {
		t.Errorf("the states and then the held weeks:\n%s", out.String())
	}
	for _, statement := range []string{"UPDATE source_acceptances SET note = 'rewritten'", "DELETE FROM source_acceptances"} {
		if _, err := pool.Exec(ctx, statement); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Errorf("%s: %v", statement, err)
		}
	}
}

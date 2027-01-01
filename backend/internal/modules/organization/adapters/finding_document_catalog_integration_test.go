//go:build integration

package adapters_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	intelligence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func findingRows(t *testing.T, x *detectionState, kind string, args ...any) []struct {
	Subject, Severity, Evidence string
} {
	t.Helper()
	rows, err := x.f.Admin.Query(t.Context(), `SELECT subject_key,severity,evidence_json::text FROM org_findings WHERE org_id=$1 AND finding_type=$2 ORDER BY subject_key,created_at`, append([]any{x.scope.OrgID().String(), kind}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []struct{ Subject, Severity, Evidence string }
	for rows.Next() {
		var row struct{ Subject, Severity, Evidence string }
		if err := rows.Scan(&row.Subject, &row.Severity, &row.Evidence); err != nil {
			t.Fatal(err)
		}
		out = append(out, row)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	return out
}

func evidenceOf(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// BR-FIND-003 / FT-001: two stored receipts with the same fiscal access key are
// a HIGH question even when the bytes, values and instants differ.
func TestFT001MatchesFiscalAccessKeyAcrossFiles(t *testing.T) {
	x := detectionFixture(t)
	first, second := x.record(t, "20000", "184190000"), x.record(t, "30000", "184200000")
	x.moved(t, first, "-40 hours")
	docA := x.receipt(t, "receipt A", "STORED", first)
	docB := x.receipt(t, "receipt B", "STORED", second)
	const key = "12345678901234567890123456789012345678901234"
	for _, doc := range []string{docA, docB} {
		plantRow(t, x.f, `INSERT INTO org_document_evidence(org_id,document_id,fiscal_access_key) VALUES($1,$2,$3)`, x.scope.OrgID().String(), doc, key)
	}
	// An unlinked key match elsewhere never joins this pair.
	x.detect(t)
	rows := findingRows(t, x, "FT-001")
	if len(rows) != 1 || rows[0].Severity != "HIGH" || rows[0].Subject != "fueling:"+first+":"+second {
		t.Fatalf("fiscal key pair: %+v", rows)
	}
	evidence := evidenceOf(t, rows[0].Evidence)
	docs, _ := evidence["document_ids"].([]any)
	if len(docs) != 2 {
		t.Fatal("fiscal key pair did not name both receipts", evidence)
	}
	// A second run asks nothing again.
	x.detect(t)
	if again := findingRows(t, x, "FT-001"); len(again) != 1 {
		t.Fatal("fiscal key question duplicated", again)
	}
}

// BR-FIND-003 / FT-002: the detector applies the company's configured
// max_speed_kmh to consecutive odometer readings, not only intake flags.
func TestFT002AppliesCompanyMaxSpeed(t *testing.T) {
	x := detectionFixture(t)
	first, second := x.buy(t, "20000", "184200000"), x.buy(t, "20001", "184320000")
	firstReading, secondReading := x.readingOf(t, first), x.readingOf(t, second)
	// 120 km in 45 minutes = 160 km/h, unflagged at intake.
	plantRow(t, x.f, `UPDATE org_meter_readings SET occurred_at=clock_timestamp()-interval '45 minutes' WHERE org_id=$1 AND id=$2`, x.scope.OrgID().String(), firstReading)
	plantRow(t, x.f, `UPDATE org_meter_readings SET occurred_at=clock_timestamp() WHERE org_id=$1 AND id=$2`, x.scope.OrgID().String(), secondReading)
	plantRow(t, x.f, `INSERT INTO org_finding_settings(org_id,max_speed_kmh,enabled_types_json) VALUES($1,100,'["FT-002"]')`, x.scope.OrgID().String())
	x.detect(t)
	rows := findingRows(t, x, "FT-002")
	if len(rows) != 1 || rows[0].Subject != "reading:"+secondReading || rows[0].Severity != "MEDIUM" {
		t.Fatalf("160 km/h over 100 limit: %+v", rows)
	}
	evidence := evidenceOf(t, rows[0].Evidence)
	if evidence["max_speed_kmh"] != float64(100) || evidence["limit_per_hour"] != float64(100000) || evidence["previous_reading_id"] != firstReading {
		t.Fatal("configured speed evidence", evidence)
	}
	// Raising the limit to 180 clears the same 160 km/h span.
	plantRow(t, x.f, `UPDATE org_finding_settings SET max_speed_kmh=180 WHERE org_id=$1`, x.scope.OrgID().String())
	plantRow(t, x.f, `DELETE FROM org_findings WHERE org_id=$1`, x.scope.OrgID().String())
	plantRow(t, x.f, `DELETE FROM org_finding_runs WHERE org_id=$1`, x.scope.OrgID().String())
	x.detect(t)
	if rows := findingRows(t, x, "FT-002"); len(rows) != 0 {
		t.Fatalf("160 km/h flagged under 180 limit: %+v", rows)
	}
}

// BR-FIND-003 / FT-005: document totals above 1 centavo diverge by 5% severity,
// issuer mismatch is HIGH, one-centavo noise stays silent and the queries stay
// inside one organization.
func TestFT005DocumentDivergenceSeveritiesAndIsolation(t *testing.T) {
	x := detectionFixture(t)
	f1 := x.record(t, "20000", "184190000")
	f2 := x.record(t, "20001", "184191000")
	f3 := x.record(t, "20002", "184192000")
	f4 := x.record(t, "20003", "184193000")
	d1, d2, d3, d4 := x.receipt(t, "doc one", "STORED", f1), x.receipt(t, "doc two", "STORED", f2), x.receipt(t, "doc three", "STORED", f3), x.receipt(t, "doc four", "STORED", f4)
	org := x.scope.OrgID().String()
	plantRow(t, x.f, `INSERT INTO org_document_evidence(org_id,document_id,document_total_centavos) VALUES($1,$2,20400)`, org, d1) // 2% -> MEDIUM
	plantRow(t, x.f, `INSERT INTO org_document_evidence(org_id,document_id,document_total_centavos) VALUES($1,$2,22000)`, org, d2) // 10% -> HIGH
	plantRow(t, x.f, `INSERT INTO org_document_evidence(org_id,document_id,document_total_centavos) VALUES($1,$2,20001)`, org, d3) // 1 centavo -> silent
	plantRow(t, x.f, `INSERT INTO org_document_evidence(org_id,document_id,issuer_mismatch) VALUES($1,$2,true)`, org, d4)          // issuer -> HIGH
	x.detect(t)
	rows := findingRows(t, x, "FT-005")
	want := map[string]struct {
		severity string
		target   string
	}{
		"document:" + d1 + ":" + f1: {"MEDIUM", f1},
		"document:" + d2 + ":" + f2: {"HIGH", f2},
		"document:" + d4 + ":" + f4: {"HIGH", f4},
	}
	if len(rows) != len(want) {
		t.Fatalf("FT-005 rows: %+v", rows)
	}
	for _, row := range rows {
		c, ok := want[row.Subject]
		if !ok || c.severity != row.Severity {
			t.Errorf("%s: got %s want %+v", row.Subject, row.Severity, c)
		}
		evidence := evidenceOf(t, row.Evidence)
		if evidence["target_id"] != c.target || evidence["document_id"] != strings.Split(row.Subject, ":")[1] {
			t.Errorf("%s evidence: %v", row.Subject, evidence)
		}
	}
	// Reading the comparison as another organization returns nothing.
	other := x.f.Organizations[1].Scope(t)
	var count int
	if err := database.WithOrgTx(t.Context(), x.f.Runtime, other, func(tx pgx.Tx) error {
		items, err := intelligence.New(tx).DocumentFuelingComparisons(context.Background(), intelligence.DocumentFuelingComparisonsParams{OrgID: other.OrgID().String(),
			StartsAt: pgtypeTimestamptz(time.Now().Add(-24 * time.Hour)), EndsAt: pgtypeTimestamptz(time.Now().Add(time.Hour)), RowLimit: 100})
		count = len(items)
		return err
	}); err != nil || count != 0 {
		t.Fatalf("cross-org document comparison: %d %v", count, err)
	}
}

func pgtypeTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

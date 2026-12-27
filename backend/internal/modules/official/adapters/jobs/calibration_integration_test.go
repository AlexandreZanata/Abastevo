//go:build integration

package jobs

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
)

// The operator runs infra/db/anp-survey-calibration.sql over the stored weeks
// before a limit is released. It has to say what the import would say, so both
// judge the same weeks here. An acceptance of every reason lets the wrong ones in.
func TestTheCalibrationSaysWhatTheReviewSays(t *testing.T) {
	report, err := os.ReadFile("../../../../../../infra/db/anp-survey-calibration.sql")
	if err != nil {
		t.Fatal(err)
	}
	pool := freshPool(t)
	s := newSurveySource(t, pool)
	var everything []string
	for code, hold := range odomain.Holds() {
		if hold.Acceptable {
			everything = append(everything, code)
		}
	}
	same := func(rows []nationalRow) []nationalRow { return rows }
	wide := func([]nationalRow) []nationalRow { return wideWeek(t) }
	// less leaves Amapá out, and natural gas with some prices.
	less := func(gas int) []nationalRow {
		return without(wideWeek(t), func(_ int, row nationalRow) bool {
			return row.state == "AMAPA" || row.product == "GNV" && row.seller > gas
		})
	}
	start := pastWeek
	for _, change := range []func([]nationalRow) []nationalRow{
		same,
		func(rows []nationalRow) []nationalRow { changePrices(rows, "ETANOL", 1.10); return rows },
		func(rows []nationalRow) []nationalRow { changePrices(rows, "ETANOL", 1.50); return rows },
		same,
		func(rows []nationalRow) []nationalRow {
			return without(rows, func(_ int, row nationalRow) bool { return row.product == "GNV" })
		},
		same,
		func(rows []nationalRow) []nationalRow {
			return without(rows, func(_ int, row nationalRow) bool { return row.state > "SAO PAULO" })
		},
		same,
		func(rows []nationalRow) []nationalRow {
			for i := 0; i < len(rows); i += 20 {
				rows[i].city = "NOVA " + rows[i].city + " DO TESTE"
			}
			return without(rows, func(_ int, row nationalRow) bool { return row.seller%2 == 0 })
		},
		wide,
		func([]nationalRow) []nationalRow { return less(20) },
		wide,
		func([]nationalRow) []nationalRow { return less(9) },
	} {
		body := nationalWorkbook(t, start, change(nationalWeek(t)))
		if _, err := pool.Exec(t.Context(), `INSERT INTO source_acceptances (id, source, source_checksum, edition, reasons, note, operator_id)
			VALUES (gen_random_uuid(), 'anp-survey', $1, $2, $3, 'for the report', 'op-7')`, checksumOf(body), start.Format(time.DateOnly), everything); err != nil {
			t.Fatal(err)
		}
		s.publish(start, body)
		start = start.AddDate(0, 0, 7)
	}
	// The reasons that the import kept for each week that it published.
	found := map[string][]string{}
	rows, err := pool.Query(t.Context(), `SELECT r.survey_start::text, coalesce((SELECT array_agg(f->>'code') FROM jsonb_array_elements(run.error_summary->'findings') AS f), '{}')
		FROM official_current_revisions c JOIN official_revisions r ON r.id = c.revision_id JOIN official_import_runs run ON run.id = r.import_run_id`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var week string
		var codes []string
		if err := rows.Scan(&week, &codes); err != nil {
			t.Fatal(err)
		}
		slices.Sort(codes)
		found[week] = codes
	}
	if rows.Err() != nil || len(found) != 13 {
		t.Fatalf("%d weeks were published, %v", len(found), rows.Err())
	}

	tx, err := pool.BeginTx(t.Context(), pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	answer, err := tx.Query(t.Context(), string(report))
	if err != nil {
		t.Fatal(err)
	}
	lines, held := 0, map[string]bool{}
	for answer.Next() {
		values, err := answer.Values()
		if err != nil {
			t.Fatal(err)
		}
		lines++
		week := values[0].(time.Time).Format(time.DateOnly)
		codes := strings.Fields(values[len(values)-1].(string))
		slices.Sort(codes)
		if !slices.Equal(codes, found[week]) {
			t.Errorf("week %s: the report says %v and the import %v\n%v", week, codes, found[week], values)
		}
		for _, code := range codes {
			held[code] = true
		}
	}
	if answer.Err() != nil || lines != 13 {
		t.Fatalf("%d lines, %v", lines, answer.Err())
	}
	if small := pastWeek.AddDate(0, 0, 7*10).Format(time.DateOnly); found[small] == nil || len(found[small]) != 0 {
		t.Errorf("the week without Amapá and with a fifth of the natural gas is held for %v", found[small])
	}
	for _, code := range []string{
		odomain.HoldPriceJump, odomain.HoldProductGone, odomain.HoldStatesMissing, odomain.HoldRowDrop, odomain.HoldCitiesUnknown,
	} {
		if !held[code] {
			t.Errorf("no week of this test is held for %s", code)
		}
	}
	for _, line := range strings.Split(string(report), "\n") {
		if strings.Contains(line, "INSERT ") || strings.Contains(line, "UPDATE ") || strings.Contains(line, "DELETE ") {
			t.Errorf("the report writes: %s", line)
		}
	}
	for _, column := range answer.FieldDescriptions() {
		if strings.Contains(column.Name, "station") {
			t.Errorf("the report shows %s", column.Name)
		}
	}
}

// The report repeats the possible prices of the contract.
func TestTheCalibrationHasThePossiblePrices(t *testing.T) {
	report, err := os.ReadFile("../../../../../../infra/db/anp-survey-calibration.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, fuel := range []string{"ETHANOL", "GASOLINE_REGULAR", "GASOLINE_ADDITIVED", "DIESEL_S500", "DIESEL_S10", "CNG", "LPG_P13"} {
		possible, ok := anpsource.PlausiblePrice(fuel)
		if want := fmt.Sprintf("('%s', %d, %d)", fuel, possible.Min, possible.Max); !ok || !strings.Contains(string(report), want) {
			t.Errorf("the report does not have %s", want)
		}
	}
}

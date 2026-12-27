package jobs

import (
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// WorkbookCheck is what the import would say about a file by itself, without the
// week before it. It holds counts and names of fuels, never a row or a CNPJ.
type WorkbookCheck struct {
	// Start is the first day of the week in the title, zero without one.
	Start          time.Time
	Rows           int            // rows that can be used
	Fuels          map[string]int // the same rows by fuel
	Aside          map[string]int64
	Admitted       map[string]int64
	NewFuels       map[string]int64
	UnknownColumns int
	UnknownCities  int // rows
	Findings       []odomain.Finding
}

// CheckWorkbook reads one station workbook as the import does, and changes nothing.
func CheckWorkbook(p anp.Parser, raw []byte) WorkbookCheck {
	week := readSheet(p, raw)
	var check WorkbookCheck
	if len(week.tally.Found) == 0 {
		if start, end, err := week.sheet.Period(); err == nil {
			check.Start = start
			week.keepWindow(start, end)
		}
	}
	check.Rows, check.Fuels = len(week.rows), map[string]int{}
	for _, row := range week.rows {
		check.Fuels[row.Row.Product]++
		if row.City == "" {
			check.UnknownCities++
		}
	}
	check.Aside, check.Admitted, check.NewFuels, check.UnknownColumns = week.tally.Counts, week.tally.Admitted, week.tally.NewFuels, week.tally.UnknownColumns
	facts := odomain.WeekFacts{
		Sheet: week.tally.Found, Staged: int64(check.Rows), Quarantined: week.tally.Counts,
		Cities: &odomain.Coverage{Rows: int64(check.Rows - check.UnknownCities), UnknownRows: int64(check.UnknownCities)},
	}
	for _, rows := range week.tally.NewFuels {
		facts.NewFuelRows += rows
	}
	check.Findings = odomain.ReviewWeek(facts).Findings
	return check
}

package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// Seller is what a sheet says about one seller. The municipality code and the
// state are empty when the sheet names no known city.
type Seller struct {
	CNPJ             string
	LegalName        string
	TradeName        string
	MunicipalityCode string
	State            string
}

// Describe gives the sellers of the survey week that starts on a day their name
// and city in the directory (B-BR-STATION-SURVEY-01 to 06). It must accept the
// same sheet twice, and an older one after a newer one.
type Describe func(ctx context.Context, surveyStart time.Time, sellers []Seller) error

// weekSheet is one station workbook with its valid rows and what was refused.
type weekSheet struct {
	sheet anp.Sheet
	rows  []normalizedRow
	tally odomain.QuarantineTally
}

// readSheet reads one workbook. A file whose form cannot be read gives no row and
// one finding, so it is refused like a file with a wrong content.
func readSheet(p anp.Parser, raw []byte) *weekSheet {
	week := &weekSheet{}
	type fact struct {
		cnpj, product string
		day           time.Time
		milli         int64
	}
	sheetOf := map[fact]int{}
	sheet, err := p.ParseSheet(raw, "", func(r anp.Row) error {
		row, ok := normalizeRow(r, &week.tally)
		if !ok {
			return nil
		}
		// A sheet may be a copy of another one, or of a part of it.
		said := fact{row.CNPJ, row.Row.Product, row.Row.CollectedOn, row.Row.AmountMilli}
		if at, seen := sheetOf[said]; !seen {
			sheetOf[said] = r.Sheet
		} else if at != r.Sheet {
			week.tally.Admit("repeated-in-another-sheet")
			return nil
		}
		week.rows = append(week.rows, row)
		return nil
	})
	if err != nil {
		return &weekSheet{tally: odomain.QuarantineTally{Found: []odomain.Finding{formFinding(err)}}}
	}
	week.sheet, week.tally.UnknownColumns = sheet, sheet.Unknown
	return week
}

func formFinding(err error) odomain.Finding {
	finding := odomain.Finding{Code: odomain.HoldUnreadableFormat, Detail: "damaged workbook"}
	var form *anp.FormError
	switch {
	case errors.As(err, &form):
		finding = odomain.Finding{Code: form.Code, Detail: form.Detail}
	case errors.Is(err, anp.ErrTooLarge):
		finding.Detail = "larger than the limits of the reader"
	case errors.Is(err, anp.ErrUnsafeEntry):
		finding.Detail = "archive with an unsafe name"
	}
	return finding
}

// keepWindow sets aside the rows collected outside the survey week, and compares
// the title of the sheet with the week that was asked for (B-BR-SOURCE-08).
func (w *weekSheet) keepWindow(start, end time.Time) {
	inside := func(day time.Time) bool { return !day.Before(start) && !day.After(end) }
	kept, outside := w.rows[:0], 0
	for _, row := range w.rows {
		switch {
		case inside(row.Row.CollectedOn):
			kept = append(kept, row)
		case inside(row.MonthFirst):
			w.tally.Add(odomain.RowDateOrder, row.CNPJ)
		default:
			outside++
			w.tally.Add(odomain.RowOutsideWeek, row.CNPJ)
		}
	}
	w.rows = kept
	first, last, titled := w.sheet.TitleDates()
	if !titled || first.Equal(start) && last.Equal(end) {
		return
	}
	found := odomain.Finding{Code: odomain.HoldOtherTitle, Detail: "title " + first.Format(brazilianDay) + " to " + last.Format(brazilianDay)}
	switch {
	case outside > len(kept):
		found.Code = odomain.HoldOtherWeek
	case !anp.IsSurveyWeek(first, last):
		found.Code = odomain.HoldPeriodChanged
	}
	w.tally.Found = append(w.tally.Found, found)
}

const brazilianDay = "02/01/2006"

// cnpjs lists each seller of the sheet once.
func (w *weekSheet) cnpjs() []string {
	seen := map[string]bool{}
	var out []string
	for _, row := range w.rows {
		if !seen[row.CNPJ] {
			seen[row.CNPJ] = true
			out = append(out, row.CNPJ)
		}
	}
	return out
}

// sellers lists each seller of the sheet once, with the city that the sheet names.
func (w *weekSheet) sellers() []Seller {
	at := map[string]int{}
	var out []Seller
	for _, row := range w.rows {
		i, seen := at[row.CNPJ]
		if !seen {
			i = len(out)
			at[row.CNPJ] = i
			out = append(out, Seller{CNPJ: row.CNPJ, LegalName: row.Legal, TradeName: row.Trade})
		}
		if row.City != "" {
			city, _ := municipalities.ByCode(row.City)
			out[i].MunicipalityCode, out[i].State = row.City, city.UF
		}
	}
	return out
}

// describe hands the sellers over when this sheet is the current one of its week:
// one that waits for review or was replaced describes nobody.
func (w *weekSheet) describe(ctx context.Context, importer *adapters.Importer, describe Describe, start, end time.Time, checksum string) error {
	if describe == nil {
		return nil
	}
	current, err := importer.IsCurrentSheet(ctx, start, end, checksum)
	if err != nil || !current {
		return err
	}
	return describe(ctx, start, w.sellers())
}

// place gives each row its station. missing answers for a CNPJ that known does
// not have; what it finds is added to known, and an empty answer leaves the row
// out.
func (w *weekSheet) place(known map[string]string, missing func(normalizedRow) string) []odomain.PriceRow {
	out := make([]odomain.PriceRow, 0, len(w.rows))
	for _, row := range w.rows {
		station := known[row.CNPJ]
		if station == "" {
			if station = missing(row); station == "" {
				continue
			}
			known[row.CNPJ] = station
		}
		row.Row.StationID = station
		out = append(out, row.Row)
	}
	return out
}

// cities averages every valid row of the sheet, also of sellers that are not in
// the directory (B-BR-HIST-04).
func (w *weekSheet) cities(checksum string, stations map[string]string) adapters.CitySnapshot {
	out := adapters.CitySnapshot{SourceChecksum: checksum, Sellers: len(w.cnpjs()), Stations: map[string]string{}}
	seen := make([]odomain.CityObservation, 0, len(w.rows))
	for _, row := range w.rows {
		if row.City == "" {
			out.UnknownRows++
			continue
		}
		seen = append(seen, odomain.CityObservation{
			MunicipalityCode: row.City, Station: row.CNPJ, Product: row.Row.Product, Unit: row.Row.Unit,
			AmountMilli: row.Row.AmountMilli, CollectedOn: row.Row.CollectedOn, SourceRow: row.Row.SourceRow,
		})
		if station := stations[row.CNPJ]; station != "" {
			out.Stations[station] = row.City
		}
	}
	out.Weeks, out.CitySellers = odomain.CityWeeks(seen), odomain.CitySellers(seen)
	return out
}

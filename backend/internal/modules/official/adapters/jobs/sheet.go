package jobs

import (
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/anp"
	odomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// weekSheet is one station workbook with its valid rows and what was refused.
type weekSheet struct {
	sheet anp.Sheet
	rows  []normalizedRow
	tally odomain.QuarantineTally
}

func readSheet(p anp.Parser, raw []byte) (*weekSheet, error) {
	week := &weekSheet{}
	var err error
	week.sheet, err = p.ParseSheet(raw, "", func(r anp.Row) error {
		if row, ok := normalizeRow(r, &week.tally); ok {
			week.rows = append(week.rows, row)
		}
		return nil
	})
	return week, err
}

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

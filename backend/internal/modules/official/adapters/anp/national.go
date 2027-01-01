package anp

import (
	"errors"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/anpsource"
)

// NationalRows finds the national breakdown by its country column. The other
// tabs in the same file describe regions, cities, states and capitals.
func (p Parser) NationalRows(data []byte) ([]Row, error) {
	book, err := p.workbook(data, "BRASIL")
	if err != nil {
		return nil, err
	}
	var table *stationSheet
	for _, ref := range book.sheets {
		raw, err := book.read(ref.Target)
		if err != nil {
			return nil, err
		}
		scanned := 0
		err = sheetCells(raw, book.shared, p.Limits.MaxHeaderScanRows+1, func(num int, cells []cell) error {
			scanned++
			if scanned > p.Limits.MaxHeaderScanRows {
				return errStopScan
			}
			columns := map[int]string{}
			seen := map[string]bool{}
			duplicate := false
			for _, c := range cells {
				key, ok := anpsource.ColumnKey(anpsource.Summary, c.text)
				if anpsource.Fold(c.text) == "BRASIL" {
					key, ok = "country", true
				}
				if !ok {
					continue
				}
				duplicate = duplicate || seen[key]
				seen[key] = true
				columns[c.col] = key
			}
			if !seen["country"] || !seen["product"] {
				return nil
			}
			if table != nil || duplicate || seen["state"] || seen["city"] || seen["region"] {
				return ErrMalformed
			}
			for _, key := range []string{"average", "stations", "unit", "first_day", "last_day"} {
				if !seen[key] {
					return ErrMissingColumns
				}
			}
			table = &stationSheet{Sheet: Sheet{Name: ref.Name, HeaderRow: num}, raw: raw, columns: columns}
			return errStopScan
		})
		if err != nil && !errors.Is(err, errStopScan) {
			return nil, err
		}
	}
	if table == nil {
		return nil, ErrMissingSheet
	}
	var rows []Row
	var count int
	err = table.stream(book.shared, book.date1904, p.Limits, &count, func(row Row) error {
		if count > 128 {
			return ErrTooLarge
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

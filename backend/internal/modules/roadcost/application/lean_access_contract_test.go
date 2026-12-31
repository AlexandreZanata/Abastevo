package application

import (
	"encoding/json"
	"fmt"
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// BR-API-015: contracts/lean/Abastevo/Rules/AccessApi.lean numbers the rows. The
// toll and vehicle lists page here; the lists of stations and prices page in SQL.
func TestLeanAccessAPIPage(t *testing.T) {
	name := func(row int) string {
		if row == 0 {
			return ""
		}
		return fmt.Sprintf("%03d", row)
	}
	type in struct {
		Rows         []int
		After, Limit int
	}
	type out struct {
		Page []int
		Next int
	}
	leancontract.Replay(t, "access/api-page", func(c in) out {
		var all []Record
		for _, row := range c.Rows {
			// A row that the filter leaves out sits behind each one.
			all = append(all, Record{ID: name(row), JSON: json.RawMessage(strconv.Itoa(row))}, Record{ID: name(row) + "-other"})
		}
		items, next := page(all, name(c.After), c.Limit, func(record Record) bool { return record.JSON != nil })
		got := out{Page: make([]int, len(items))}
		for i, item := range items {
			if err := json.Unmarshal(item, &got.Page[i]); err != nil {
				t.Fatal(err)
			}
		}
		if next != "" {
			number, err := strconv.Atoi(next)
			if err != nil {
				t.Fatal(err)
			}
			got.Next = number
		}
		return got
	})
}

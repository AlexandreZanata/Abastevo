package domain

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp8History.lean. Day 1 is 2000-01-01 and a clock is a minute of the day.
func emp8Moment(t *testing.T, day int, clock *int64) Moment {
	t.Helper()
	text := ""
	if clock != nil {
		text = fmt.Sprintf("%02d:%02d", *clock/60, *clock%60)
	}
	return moment(t, time.Date(2000, 1, day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly), text)
}

func TestLeanEmp8HistorySimilar(t *testing.T) {
	type supply struct {
		Asset, Quantity, Paid int64
		Product               ProductCode
		Day                   int
		Clock                 *int64
	}
	type in struct {
		Window int64
		A, B   supply
	}
	read := func(s supply) Supply {
		return Supply{AssetID: fmt.Sprint(s.Asset), Product: s.Product, At: emp8Moment(t, s.Day, s.Clock),
			Quantity: s.Quantity, Paid: s.Paid}
	}
	leancontract.Replay(t, "emp8/history-similar", func(c in) bool { return read(c.A).Similar(read(c.B), c.Window) })
}

func TestLeanEmp8HistoryReadings(t *testing.T) {
	type in struct{ Points [][3]json.RawMessage }
	leancontract.Replay(t, "emp8/history-readings", func(c in) []bool {
		points := make([]ReadingPoint, len(c.Points))
		for i, p := range c.Points {
			var day int
			var clock *int64
			for n, target := range []any{&day, &clock, &points[i].Value} {
				if err := json.Unmarshal(p[n], target); err != nil {
					t.Fatal(err)
				}
			}
			points[i].At = emp8Moment(t, day, clock)
		}
		return TrustedReadings(points)
	})
}

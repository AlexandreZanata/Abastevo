package application

import (
	"testing"
	"time"
)

func TestTyrePositionsAndDisjointUsage(t *testing.T) {
	ts := time.Unix(100, 0)
	history := TyreHistory{Serial: "TYRE 1"}
	step := func(action, asset, pos string, ok bool) {
		t.Helper()
		e := TyreEntry{Kind: action, AssetID: asset, Position: pos, At: ts, CostCents: 500}
		if got := history.Apply(e); (got == nil) != ok {
			t.Fatalf("%s %s %s: %v", action, asset, pos, got)
		}
		ts = ts.Add(time.Second)
	}
	step("INSTALL", "A", "1", true)
	step("INSTALL", "B", "1", false)
	step("ROTATE", "A", "2", true)
	step("TRANSFER", "B", "1", true)
	step("RETREAD", "B", "", false)
	step("REMOVE", "B", "", true)
	step("RETREAD", "B", "", true)
	step("INSTALL", "B", "2", true)
	step("REMOVE", "B", "", true)
	step("SCRAP", "B", "", true)
	step("INSTALL", "C", "2", false)
	spans := history.Spans(ts)
	if len(spans) != 3 || spans[0].Asset != "A" || spans[0].End != spans[1].Start || spans[1].Asset != "B" || !spans[2].Start.After(spans[1].End) || history.CostCents != 4000 {
		t.Fatalf("%+v", spans)
	}
}

package main

import (
	"encoding/json"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// B-BR-MPRO-04: the cities of a comparison and the key that the metering receives.
func TestLeanContractMarketComparison(t *testing.T) {
	lookup, err := loadFleet()
	if err != nil {
		t.Fatal(err)
	}
	leancontract.Replay(t, "rest/market-comparison", func(cities []string) *[]string {
		raw, err := json.Marshal(map[string][]string{"cities": cities})
		if err != nil {
			t.Fatal(err)
		}
		key, rows := marketComparison(raw, lookup)
		if key == nil {
			if rows != nil {
				t.Fatal("a refused comparison has rows")
			}
			return nil
		}
		var q struct {
			Cities []string `json:"cities"`
		}
		if json.Unmarshal(key, &q) != nil || len(rows) != len(q.Cities) {
			t.Fatalf("unexpected key %s with %d rows", key, len(rows))
		}
		for i, row := range rows {
			var place struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(row, &place) != nil || place.ID != q.Cities[i] {
				t.Fatalf("row %d is of %q, not of %q", i, place.ID, q.Cities[i])
			}
		}
		return &q.Cities
	})
}

// B-BR-MPRO-04: the figures of one area of the map.
func TestLeanContractMarketRow(t *testing.T) {
	type in struct {
		Total   int
		Delta   *int
		Segment string
		Types   []struct {
			Name     string
			Count    int
			Previous *int
		}
	}
	type out struct {
		Count    int  `json:"count"`
		Previous *int `json:"previous"`
	}
	leancontract.Replay(t, "rest/market-row", func(c in) *out {
		area := marketRegion{ID: "MT", Name: "Mato Grosso", Total: c.Total}
		if c.Delta != nil {
			area.Annual = &struct{ Delta int }{*c.Delta}
		}
		for _, one := range c.Types {
			area.Types = append(area.Types, segmentCount(one))
		}
		got, ok := area.row(c.Segment)
		if !ok {
			return nil
		}
		if got.ID != area.ID || got.Name != area.Name || got.Total != area.Total {
			t.Fatalf("the row is of another area: %+v", got)
		}
		return &out{got.Count, got.Previous}
	})
}

package application

import (
	"encoding/json"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/roadcost/snapshot"
	"testing"
	"time"
)

func TestReviewedFlagAtBrasiliaMidnight(t *testing.T) {
	s, err := New(snapshot.Files)
	if err != nil {
		t.Fatal(err)
	}
	edge := time.Date(2027, 1, 1, 3, 0, 0, 0, time.UTC)
	var beforeTag string
	for _, tc := range []struct {
		at    time.Time
		month string
	}{{edge.Add(-time.Nanosecond), "2026-12"}, {edge, "2027-01"}} {
		d := s.energyAt(tc.at)
		var e struct {
			Flag struct {
				Month, Name string
				Extra       *int `json:"surcharge_e4"`
			}
			Distributors []json.RawMessage
		}
		if json.Unmarshal(d.Body, &e) != nil || e.Flag.Month != tc.month || e.Flag.Name != "Verde" || e.Flag.Extra == nil || *e.Flag.Extra != 0 || len(e.Distributors) != 103 || d.ETag == beforeTag {
			t.Errorf("invalid energy edition for %s", tc.month)
		}
		beforeTag = d.ETag
	}
}

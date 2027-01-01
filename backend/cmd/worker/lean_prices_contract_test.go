package main

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/sourcehealth"
)

func TestLeanPricesSourceDiesel(t *testing.T) {
	type in struct {
		Mean      int64 `json:"mean"`
		Reference int64 `json:"reference"`
	}
	leancontract.Replay(t, "prices/source-diesel", func(c in) bool {
		old := withDiesel(sourcehealth.Signal{}, c.Mean, c.Reference).Old
		if old != "" && old != sourcehealth.ReasonDiesel {
			t.Errorf("reason %q", old)
		}
		return old != ""
	})
}

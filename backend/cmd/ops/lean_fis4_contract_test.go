package main

import (
	"context"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// Replays contracts/lean Fis4Operations.lean: which answers of fiscal_health() call a person.
func TestLeanFis4FiscalHealth(t *testing.T) {
	type in struct {
		Enabled bool
		Names   []string
		Cases   []int64
	}
	type out struct {
		Firing bool   `json:"firing"`
		Detail string `json:"detail"`
		Broken bool   `json:"broken"`
	}
	leancontract.Replay(t, "fis4/fiscal-health", func(c in) out {
		firing, detail, err := fiscalRule(c.Enabled, func(context.Context) ([]fiscalSignal, error) {
			found := make([]fiscalSignal, len(c.Names))
			for i, name := range c.Names {
				found[i] = fiscalSignal{Signal: name, Cases: c.Cases[i], OldestSeconds: 60}
			}
			return found, nil
		}).Check(t.Context())
		return out{Firing: firing, Detail: detail, Broken: err != nil}
	})
}

package domain

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/DefenseGrant.lean.

// B-BR-ENT-05.
func TestLeanDefenseTierCapabilities(t *testing.T) {
	type in struct {
		Tier    Tier
		Version int
	}
	type out struct {
		Known bool
		Caps  []string
	}
	leancontract.Replay(t, "defense/tier-capabilities", func(c in) out {
		caps, known := Capabilities(c.Tier, c.Version)
		if caps == nil {
			caps = []string{}
		}
		// The names that the catalogue gives are the names that a request may use.
		if c.Version == PolicyVersion && known != ValidTier(c.Tier) {
			t.Errorf("tier %q: in the catalogue %v, accepted %v", c.Tier, known, ValidTier(c.Tier))
		}
		return out{known, caps}
	})
}

// B-BR-ENT-04.
func TestLeanDefenseGrantEnd(t *testing.T) {
	type in struct {
		Now  int64
		Stop *int64
	}
	// Another time zone means the same moment.
	zone := time.FixedZone("UTC-3", -3*60*60)
	leancontract.Replay(t, "defense/grant-end", func(c in) bool {
		at := func(seconds int64) time.Time { return time.Unix(1_800_000_000+seconds, 0).UTC() }
		if c.Stop == nil {
			return ValidEndAt(at(c.Now), nil)
		}
		end := at(*c.Stop).In(zone)
		return ValidEndAt(at(c.Now), &end)
	})
}

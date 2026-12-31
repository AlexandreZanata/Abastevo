package domain_test

import (
	"testing"
	"time"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/AccessExpiry.lean: times are seconds.
func TestLeanAccessClosure(t *testing.T) {
	type in struct {
		NameTyped  bool
		Days       int
		Now, Later int64
	}
	type out struct {
		Deadline int64
		Due      bool
	}
	leancontract.Replay(t, "access/closure", func(c in) out {
		typed := "Frota Exemplo"
		if !c.NameTyped {
			typed = "frota exemplo"
		}
		deadline, err := d.ClosureDeadline("Frota Exemplo", typed, time.Unix(c.Now, 0), c.Days)
		if err != nil {
			return out{Due: d.ClosureDue(time.Unix(c.Later, 0), deadline)}
		}
		return out{Deadline: deadline.Unix(), Due: d.ClosureDue(time.Unix(c.Later, 0), deadline)}
	})
}

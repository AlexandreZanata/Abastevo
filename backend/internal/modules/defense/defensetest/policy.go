// Package defensetest has a policy for the tests of every package of the
// defence. Its numbers are small on purpose and are not the ones in use.
package defensetest

import (
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/defense/domain"
)

// Flood is how many reads in one minute make a flood in this policy.
const Flood = 600

// Policy is a valid policy.
const Policy = `{
	"flood": {"limit": 600, "minutes": 1}, "harvest": {"limit": 100, "minutes": 60}, "guessing": {"limit": 20, "minutes": 60},
	"write_abuse": {"limit": 20, "minutes": 60}, "probing": {"limit": 20, "minutes": 60}, "flood_spread": {"limit": 50000, "minutes": 1},
	"overload": {"limit": 50, "minutes": 1}, "guessing_spread": {"limit": 100, "minutes": 60, "clients": 5}, "signup_burst": {"limit": 50, "minutes": 60},
	"webhook_forgery": {"limit": 10, "minutes": 60}, "admin_attempt": {"limit": 3, "minutes": 60}, "failures": {"limit": 20, "minutes": 60},
	"alone": ["flood"], "reads": {"every_ms": 200, "burst": 100}, "proofs": {"every_ms": 10000, "burst": 5},
	"first_minutes": 5, "longest_minutes": 45, "clients_at_once": 12, "clients_per_hour": 25, "grace_minutes": 90}`

// Engine gives an engine with this policy, in the mode, with names in order.
func Engine(t testing.TB, now time.Time, mode domain.Mode) *domain.Engine {
	t.Helper()
	p, err := domain.ParsePolicy(Policy)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	name := func() string { n++; return fmt.Sprintf("name-%d", n) }
	e := domain.NewEngine(p, name, name)
	e.SetFresh(true)
	e.SetMode(now, mode)
	return e
}

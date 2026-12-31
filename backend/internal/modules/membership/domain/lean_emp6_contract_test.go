package domain_test

import (
	"errors"
	"fmt"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp6Fleet.lean. Day zero there is a day that does not exist.
type emp6Licence struct {
	Held []string
	Last *int
}

func emp6LocalDay(n int) string { return fmt.Sprintf("2027-01-%02d", n) }

func (l emp6Licence) licence() d.DriverLicence {
	v := d.DriverLicence{Categories: l.Held}
	if l.Last != nil {
		v.ExpiryDay = emp6LocalDay(*l.Last)
	}
	return v
}

func TestLeanEmp6DriverLicence(t *testing.T) {
	leancontract.Replay(t, "emp6/driver-licence", func(c emp6Licence) *emp6Licence {
		stated := c.licence()
		got, err := d.CanonicalDriverLicence(stated)
		if errors.Is(err, d.ErrInvalid) {
			return nil
		}
		if err != nil || got.ExpiryDay != stated.ExpiryDay {
			t.Errorf("the last day changed: %v", err)
		}
		return &emp6Licence{Held: got.Categories, Last: c.Last}
	})
}

func TestLeanEmp6DriverEligibility(t *testing.T) {
	leancontract.Replay(t, "emp6/driver-eligibility", func(c struct {
		Licence emp6Licence
		Today   int
	}) string {
		got, err := c.Licence.licence().Eligibility(emp6LocalDay(c.Today))
		if err != nil && got != "" {
			t.Errorf("a refused question has an answer: %s", got)
		}
		return string(got)
	})
}

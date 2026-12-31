package review

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanFis2ServiceFindings(t *testing.T) {
	type in struct {
		Facts struct{ Competence, Regime, Provider, Service, Code string }
		Day   string
	}
	leancontract.Replay(t, "fis2/service-findings", func(c in) []string {
		f := Facts{Competence: c.Facts.Competence, Regime: c.Facts.Regime, ProviderCity: c.Facts.Provider, ServiceCity: c.Facts.Service, ServiceCode: c.Facts.Code}
		got, err := f.Findings(c.Day)
		if (err != nil) != (got == nil) {
			t.Error("a refused review has findings")
		}
		return got
	})
}

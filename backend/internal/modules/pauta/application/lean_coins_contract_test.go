package application

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/pauta/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractPautaSurvey(t *testing.T) {
	type in struct {
		First, Last     int64 // days since 1970
		Stations        int
		Lowest, Highest int64
		Now             int64
	}
	date := func(day int64) string { return time.Unix(day*86400, 0).UTC().Format(time.DateOnly) }
	leancontract.Replay(t, "coins/pauta-survey", func(c in) bool {
		service := &Service{Now: func() time.Time { return time.Unix(c.Now, 0) }}
		city := domain.City{
			ID: "1234567", Name: "Cidade", UF: "UF", Revision: "1",
			URL:   "https://abastevo.com.br/precos/gasolina-comum/uf/cidade/",
			Start: date(c.First), End: date(c.Last), Count: c.Stations, Min: c.Lowest, Max: c.Highest,
		}
		return len(service.offered([]domain.City{city})) == 1
	})
}

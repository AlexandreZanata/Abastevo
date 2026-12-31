package application

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanFis2PreviewBinding(t *testing.T) {
	type in struct {
		Refs, Entity, Establishment, Sale, Draft, EntityRevision, EstablishmentRevision, Blocked, Clock bool
		Facts                                                                                           struct{ Competence, Regime, Provider, Service, Code string }
		Early, Amount                                                                                   int64
		Zone                                                                                            int
		Company, City, Day                                                                              string
	}
	type out struct {
		Error    string
		Gross    int64
		Provider string
		Early    int64
	}
	const other = "7b0e2a54-0000-4000-8000-0000000022ff"
	leancontract.Replay(t, "fis2/preview-binding", func(c in) out {
		ask, provider, row, at := previewFixture()
		row.Amount, row.Day, provider.CNPJ, provider.City = c.Amount, c.Day, c.Company, c.City
		// The clock shows 22:00 of the review day in Sorriso. A day that does not exist keeps the clock of the fixture.
		if day, err := time.Parse(time.DateOnly, c.Day); err == nil {
			at = day.Add(26 * time.Hour)
		}
		ask.Facts = review.Facts{Competence: c.Facts.Competence, Regime: c.Facts.Regime, ProviderCity: c.Facts.Provider, ServiceCity: c.Facts.Service, ServiceCode: c.Facts.Code}
		ask.IssuedAt = at.Add(-time.Duration(c.Early) * time.Second).In(time.FixedZone("", c.Zone*3600)).Format(time.RFC3339)
		for id, same := range map[*string]bool{&ask.EntityID: c.Entity, &ask.EstablishmentID: c.Establishment, &ask.SaleID: c.Sale, &ask.DraftID: c.Draft} {
			if !same {
				*id = other
			}
		}
		if !c.EntityRevision {
			ask.EntityRevision++
		}
		if !c.EstablishmentRevision {
			ask.EstablishmentRevision++
		}
		if !c.Refs {
			ask.EntityID = "x"
		}
		if !c.Blocked {
			row.Issuance = "OPEN"
		}
		clock := at
		if !c.Clock {
			clock = time.Time{}
		}
		s, err := ask.Snapshot(provider, row, clock)
		for code, want := range map[string]error{"INVALID": ErrInvalid, "MISSING": ErrMissing, "CONFLICT": ErrConflict, "UNAVAILABLE": ErrUnavailable} {
			if errors.Is(err, want) {
				if s.Valid() {
					t.Error("a refused preview has a document")
				}
				return out{Error: code}
			}
		}
		return out{Gross: s.GrossCentavos, Provider: s.ProviderCNPJ, Early: int64(at.Sub(s.IssuedAt) / time.Second)}
	})
}

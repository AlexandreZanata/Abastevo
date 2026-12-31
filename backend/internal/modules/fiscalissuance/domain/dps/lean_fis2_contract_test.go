package dps

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanService struct {
	Profile, Regime, IssueCity, ProviderCity, ServiceCity, ServiceCode string
	Competence, IssuedDay                                              string
	Series                                                             int
	Number, Gross                                                      int64
	Points                                                             *int
	NBS                                                                string
	RTC                                                                *[3]string
	Provider, Buyer, BuyerCity                                         string
}

// snapshot fills what the model leaves out with the synthetic sample.
func (c leanService) snapshot(t *testing.T) Snapshot {
	day, err := time.ParseInLocation(time.DateOnly, c.IssuedDay, time.FixedZone("local", -4*3600))
	if err != nil {
		t.Fatal("the model gave a day that does not exist")
	}
	s := sample()
	s.Profile, s.Facts.Regime, s.IssueCity, s.Facts.ProviderCity, s.Facts.ServiceCity = c.Profile, c.Regime, c.IssueCity, c.ProviderCity, c.ServiceCity
	s.Facts.ServiceCode, s.Facts.Competence, s.IssuedAt = c.ServiceCode, c.Competence, day.Add(23*time.Hour)
	s.Series, s.Number, s.GrossCentavos, s.SimplesBasisPoints, s.NBS = c.Series, c.Number, c.Gross, c.Points, c.NBS
	s.ProviderCNPJ, s.Buyer.CNPJ, s.Buyer.City = c.Provider, c.Buyer, c.BuyerCity
	if c.RTC != nil {
		s.RTC = &RTC{Operation: c.RTC[0], CST: c.RTC[1], Classification: c.RTC[2]}
	}
	return s
}

// The answer is the identifier, which is empty for a refused service.
func TestLeanFis2Service(t *testing.T) {
	leancontract.Replay(t, "fis2/dps-service", func(c leanService) string {
		s := c.snapshot(t)
		if s.Valid() != (s.ID() != "") {
			t.Error("a refused service has an identifier")
		}
		return s.ID()
	})
}

func TestLeanFis2Missing(t *testing.T) {
	leancontract.Replay(t, "fis2/dps-missing", func(c struct{ Competence, NBS, Operation, CST, Classification string }) []string {
		return append([]string{}, MissingRTC(c.Competence, c.NBS, c.Operation, c.CST, c.Classification)...)
	})
}

func TestLeanFis2Variant(t *testing.T) {
	type in struct {
		leanService
		Person   string
		Withheld int
		Discount int64
	}
	type out struct {
		ID   string
		Base int64
	}
	leancontract.Replay(t, "fis2/dps-variant", func(c in) out {
		v := Variant{Service: c.snapshot(t), BuyerCPF: c.Person, WithheldBasisPoints: c.Withheld, DiscountCentavos: c.Discount}
		if v.Service.Profile == DomesticSimplesV1 && v.Service.Valid() {
			t.Error("the signed type accepted the profile of a variant")
		}
		if !v.Valid() {
			return out{ID: v.ID()}
		}
		return out{ID: v.ID(), Base: v.BaseCentavos()}
	})
}

func TestLeanFis2Cancellation(t *testing.T) {
	type in struct {
		Key, Provider string
		At            int64
		Local         bool
		Reason        CancellationReason
		Text          string
	}
	leancontract.Replay(t, "fis2/nfse-cancellation", func(c in) bool {
		at := time.Unix(c.At, 0).In(time.FixedZone("local", -4*3600))
		if !c.Local {
			at = at.UTC()
		}
		return Cancellation{AccessKey: c.Key, ProviderCNPJ: c.Provider, At: at, Reason: c.Reason, Text: c.Text}.Valid()
	})
}

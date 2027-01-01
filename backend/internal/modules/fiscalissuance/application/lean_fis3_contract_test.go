package application

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/site"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractEstablishmentNames(t *testing.T) {
	type out struct {
		One, Sum, Lists []bool
	}
	name := func(n int64) string {
		if n > 0 {
			return fmt.Sprintf("7b0e2a54-0000-4000-8000-%012d", n)
		}
		return map[int64]string{0: "", -1: site.Company, -2: site.Default, -3: "malformed"}[n]
	}
	leancontract.Replay(t, "fis3/establishment-names", func(c struct {
		Names []int64
		Lists [][]int64
	}) (o out) {
		for _, n := range c.Names {
			o.One = append(o.One, ValidEstablishment(name(n), false))
			o.Sum = append(o.Sum, ValidEstablishment(name(n), true))
		}
		for _, list := range c.Lists {
			var ids []string
			for _, n := range list {
				ids = append(ids, name(n))
			}
			o.Lists = append(o.Lists, ValidEstablishments(ids))
		}
		return o
	})
}

func TestLeanContractNewBusiness(t *testing.T) {
	leancontract.Replay(t, "fis3/new-business", func(kind string) bool { return Input{Kind: ledger.Kind(kind)}.Opens() })
}

type leanAsk struct {
	Mine, Drafted, Declared, Edition, Listed bool
	SavedModel                               string `json:"saved_model"`
	Revisions                                [3]int64
	City, Document                           string
	Today, Clock                             int
	Sale                                     struct {
		Scenario, Model, Code, Name, Issuer, Registration string
		Day, Second, Nano, Offset, Series, Number         int
		Buyer, Person, SKU, Unit                          string
		Place                                             [4]string
		BuyerPlace                                        [4]string `json:"buyer_place"`
		Quantity, Amount                                  int64
		Description, Origin, NCM, CEST                    string
	}
}

func leanInstant(day, second, offset int) time.Time {
	return time.Date(day/10000, time.Month(day/100%100), day%100, 0, 0, second, 0, time.FixedZone("", offset))
}

// request gives the declared values and what the company has saved. With mine
// set to a number, that one of the five references names another record.
func (a leanAsk) request(other int) (GoodsPreviewRequest, Provider, Product) {
	id := func(n string) string { return "7b0e2a54-0000-4000-8000-0000000000" + n }
	s := a.Sale
	in := GoodsPreviewRequest{ConsumerDocument: a.Document, GoodsPreviewInput: GoodsPreviewInput{DraftID: id("21"), SaleID: id("22"),
		EntityID: id("23"), EstablishmentID: id("24"), ProductRevision: a.Revisions[0], EntityRevision: a.Revisions[1],
		EstablishmentRevision: a.Revisions[2], SKU: s.SKU, Model: s.Model, Scenario: s.Scenario,
		IssuedAt: leanInstant(s.Day, s.Second, s.Offset).Format(time.RFC3339), Series: s.Series, Number: s.Number, NumericCode: s.Code,
		IssuerIE: s.Registration, IssuerPostalCode: s.Place[0], IssuerStreet: s.Place[1], IssuerNumber: s.Place[2], IssuerDistrict: s.Place[3],
		BuyerCNPJ: s.Buyer, BuyerPostalCode: s.BuyerPlace[0], BuyerStreet: s.BuyerPlace[1], BuyerNumber: s.BuyerPlace[2], BuyerDistrict: s.BuyerPlace[3]}}
	p := Provider{EntityID: in.EntityID, EntityRevision: 1, EstablishmentID: in.EstablishmentID, EstablishmentRevision: 1,
		CNPJ: s.Issuer, Name: s.Name, City: a.City}
	v := Product{SKU: in.SKU, Unit: s.Unit, Revision: 1, Status: "UNDECLARED", Issuance: "BLOCKED",
		Profile:      &product.Profile{Description: s.Description, Origin: s.Origin, GTIN: "SEM GTIN", NCM: s.NCM, CEST: s.CEST},
		NCMReference: &product.NCMReference{Listed: a.Listed}}
	if a.Declared {
		v.Status = "DECLARED"
	}
	if a.Edition {
		v.NCMReference.Edition = "2026-12-10"
	}
	if a.Drafted {
		v.Draft = &GoodsDraft{DraftID: in.DraftID, SaleID: in.SaleID, Model: a.SavedModel, Quantity: s.Quantity, Amount: s.Amount}
	}
	if !a.Mine {
		*[]*string{&in.DraftID, &in.SaleID, &in.EntityID, &in.EstablishmentID, &p.EntityID, &p.EstablishmentID, &v.SKU}[other] = id("99")
	}
	return in, p, v
}

func TestLeanContractGoodsRequest(t *testing.T) {
	names := []struct {
		err  error
		code string
	}{{ErrScenarioPeriod, "SCENARIO_PERIOD"}, {ErrConsumerRequired, "CONSUMER_REQUIRED"}, {ErrConsumerDocument, "CONSUMER_DOCUMENT"},
		{ErrInvalid, "INVALID"}, {ErrMissing, "MISSING"}, {ErrConflict, "CONFLICT"}, {ErrUnavailable, "UNAVAILABLE"}}
	leancontract.Replay(t, "fis3/goods-request", func(a leanAsk) (answer [3]string) {
		others := 1
		if !a.Mine {
			others = 7
		}
		for other := range others {
			in, p, v := a.request(other)
			s, err := in.Snapshot(p, v, leanInstant(a.Today, a.Clock, -14400))
			got := [3]string{"", s.BuyerCPF, s.BuyerCNPJ}
			for _, n := range names {
				if errors.Is(err, n.err) {
					got = [3]string{n.code}
					break
				}
			}
			if err != nil && got[0] == "" {
				t.Fatal("unknown refusal", err)
			}
			if err == nil && (s.AmountCentavos != a.Sale.Amount || s.QuantityMilli != a.Sale.Quantity || s.IssuerCNPJ != p.CNPJ || s.IssuerName != p.Name) {
				t.Fatal("a value that is not of the records")
			}
			if other > 0 && got != answer {
				t.Fatal("two answers for a foreign record", got, answer)
			}
			answer = got
		}
		return answer
	})
}

// B-BR-FIS-250 and 255. The right of each step and how it passes the plan and the state of the company.
func TestLeanContractDocumentStep(t *testing.T) {
	type out struct {
		Permission, Effect string
		Fresh              bool
	}
	effects := map[access.Effect]string{access.Read: "READ", access.OperationalWrite: "OPERATIONAL_WRITE", access.ReduceAccess: "REDUCE_ACCESS"}
	leancontract.Replay(t, "fis3/document-step", func(step string) out {
		p := DocumentPolicy(step)
		if known := p != (access.Policy{}); known != (p.Validate() == nil) || known && p.Capability != "organizations" {
			t.Errorf("%q: %+v", step, p)
		}
		return out{string(p.Permission), effects[p.Effect], p.Fresh}
	})
}

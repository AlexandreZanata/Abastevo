package application

import (
	"errors"
	"fmt"
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/ledger"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/party"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanContractFis1Order(t *testing.T) {
	type in struct {
		Model, Number     string
		Discount, Freight int64
		Items             []struct {
			SKU, Unit        string
			Quantity, Amount int64
		}
		Payments []struct {
			Method string
			Amount int64
		}
	}
	type out struct {
		OK     bool      `json:"ok"`
		Shares [][]int64 `json:"shares"`
		Total  int64     `json:"total"`
	}
	leancontract.Replay(t, "fis1/order", func(c in) out {
		o := Order{Model: c.Model, ExternalNumber: c.Number, Discount: c.Discount, Freight: c.Freight}
		for _, i := range c.Items {
			o.Items = append(o.Items, OrderItem{SKU: i.SKU, Unit: i.Unit, Quantity: i.Quantity, Amount: i.Amount})
		}
		for _, p := range c.Payments {
			o.Payments = append(o.Payments, OrderPayment{Method: p.Method, Amount: p.Amount})
		}
		shares, total, err := o.Allocate()
		if err != nil && !errors.Is(err, ErrInvalid) {
			t.Errorf("unexpected refusal: %v", err)
		}
		if valid := (Input{Kind: Commercial, Document: &o}).Valid(); valid != (err == nil) {
			t.Errorf("the command answers %v for %+v", valid, c)
		}
		answer := out{OK: err == nil, Shares: [][]int64{}, Total: total}
		for _, s := range shares {
			answer.Shares = append(answer.Shares, []int64{s.Discount, s.Freight})
		}
		return answer
	})
}

func leanDay(d []int) string {
	if d == nil {
		return ""
	}
	return fmt.Sprintf("%04d-%02d-%02d", d[0], d[1], d[2])
}

func TestLeanContractFis1Entry(t *testing.T) {
	type in struct {
		Kind             string
		SKU              string
		Unit             string
		Quantity         *int64
		Amount           *int64
		Original         string
		Revision         *int64
		Category         string
		Corrects         string
		QuantityDelta    *int64 `json:"quantity_delta"`
		ValueDelta       *int64 `json:"value_delta"`
		Day              []int
		AcquiredQuantity *int64 `json:"acquired_quantity"`
		AcquiredValue    *int64 `json:"acquired_value"`
		Place            string
		Destination      string
	}
	ids := map[string]string{"": "", "first": "78d6ec4f-de16-43fa-bc17-413cfe83976e",
		"second": "0d5b7a52-9f0e-4a0c-8f43-6f1d7f0a2b11", "bad": "78D6EC4F"}
	items := map[string]string{"": "", "first": "ABC-1", "second": "ABC-2", "bad": "a@"}
	leancontract.Replay(t, "fis1/entry-shape", func(c in) bool {
		return Input{Kind: ledger.Kind(c.Kind), SKU: items[c.SKU], Unit: c.Unit, Quantity: c.Quantity, Amount: c.Amount,
			OriginalID: ids[c.Original], ExpectedRevision: c.Revision, ExpenseCategory: c.Category, CorrectsID: ids[c.Corrects],
			QuantityDelta: c.QuantityDelta, ValueDelta: c.ValueDelta, OccurredOn: leanDay(c.Day),
			AcquiredQuantity: c.AcquiredQuantity,
			AcquiredValue:    c.AcquiredValue, EstablishmentID: ids[c.Place], DestinationID: ids[c.Destination]}.Valid()
	})
}

func TestLeanContractFis1Reviewed(t *testing.T) {
	type in struct {
		AcquiredQuantity *int64 `json:"acquired_quantity"`
		AcquiredValue    *int64 `json:"acquired_value"`
		Quantity, Value  int64
	}
	leancontract.Replay(t, "fis1/entry-reviewed", func(c in) bool {
		return Input{AcquiredQuantity: c.AcquiredQuantity, AcquiredValue: c.AcquiredValue}.Reviewed(c.Quantity, c.Value)
	})
}

func TestLeanContractFis1Day(t *testing.T) {
	type in struct{ Day, Floor, Today []int }
	leancontract.Replay(t, "fis1/entry-day", func(c in) string {
		switch err := CheckOccurrence(leanDay(c.Day), leanDay(c.Floor), leanDay(c.Today)); err {
		case nil:
			return ""
		case ErrAfterToday:
			return "AFTER_TODAY"
		case ErrTooEarly:
			return "TOO_EARLY"
		default:
			return err.Error()
		}
	})
}

func TestLeanContractFis1Breakdown(t *testing.T) {
	type in struct {
		Rows []struct {
			Category string
			N        []int64
		}
		Expense int64
	}
	text := func(n int64) string { return strconv.FormatInt(n, 10) }
	leancontract.Replay(t, "fis1/entry-breakdown", func(c in) bool {
		r := Report{Expense: text(c.Expense)}
		if c.Rows != nil {
			r.ExpenseBreakdown = []ExpenseRow{}
		}
		for _, row := range c.Rows {
			r.ExpenseBreakdown = append(r.ExpenseBreakdown, ExpenseRow{row.Category, text(row.N[0]), text(row.N[1]),
				text(row.N[2])})
		}
		return r.ExpensesReconcile()
	})
}

func TestLeanContractFis1Agreement(t *testing.T) {
	type in struct {
		Model, Choice string
		Party         *party.Party
		Buyer         []string
	}
	leancontract.Replay(t, "fis1/party-agreement", func(c in) string {
		draft := DraftParty{}
		if c.Choice != "NONE" {
			draft.Frozen = &PartyView{State: PartyActive, Party: c.Party}
		}
		document, person, name, city := c.Buyer[0], c.Buyer[1], c.Buyer[2], c.Buyer[3]
		postal, street, number, district := c.Buyer[4], c.Buyer[5], c.Buyer[6], c.Buyer[7]
		var err error
		if c.Model == "NFSE" {
			in := DPSPreviewRequest{DPSPreviewInput: DPSPreviewInput{BuyerCNPJ: document, BuyerName: name, BuyerCity: city,
				BuyerPostalCode: postal, BuyerStreet: street, BuyerNumber: number, BuyerDistrict: district}}
			if person != "" {
				in.Variant = &DPSVariant{BuyerCPF: person}
			}
			err = draft.AgreesService(in)
		} else {
			in := GoodsPreviewRequest{GoodsPreviewInput: GoodsPreviewInput{Model: c.Model, BuyerPostalCode: postal,
				BuyerStreet: street,
				BuyerNumber: number, BuyerDistrict: district}}
			if c.Model == "65" {
				in.ConsumerDocument = document
			} else {
				in.BuyerCNPJ = document
			}
			err = draft.AgreesGoods(in)
		}
		switch {
		case err == nil:
			return ""
		case errors.Is(err, ErrPartyErased):
			return "ERASED"
		case errors.Is(err, ErrPartyDiffers):
			return "DIFFERS"
		default:
			return err.Error()
		}
	})
}

func TestLeanContractFis1CodeQuery(t *testing.T) {
	leancontract.Replay(t, "fis1/code-query", func(c []string) bool { return CodeQuery{Table: c[0], Query: c[1]}.Valid() })
}

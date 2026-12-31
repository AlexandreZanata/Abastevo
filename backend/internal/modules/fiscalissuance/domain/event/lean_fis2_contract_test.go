package event

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type leanKey struct {
	Issuer int
	Model  string
	Month  int // Inside the century.
	Number int
	Normal bool
}

// text composes the restricted key that these parts describe.
func (k *leanKey) text() string {
	if k == nil {
		return "no key"
	}
	emission := 9
	if k.Normal {
		emission = 1
	}
	issuers := []string{"ZZTEST00000101", "11222333000181"}
	body := fmt.Sprintf("51%02d%02d%s%s001%09d%d48261537", k.Month/12, k.Month%12+1, issuers[k.Issuer], k.Model, k.Number, emission)
	return body + string(digit(body))
}

type leanItem struct {
	SKU, NCM string
	Quantity int64
	Price    string
	Amount   int64
	InTotal  bool
}

type leanDocument struct {
	Key                  *leanKey
	Protocol             bool
	Issued, AuthorizedAt int64
	Authorized           Fact
	Substance            struct {
		Total, ICMS int64
		Recipient   string
		Items       []leanItem
	}
}

func (d leanDocument) original() Original {
	o := Original{AccessKey: d.Key.text(), IssuedAt: time.Unix(d.Issued, 0), AuthorizedAt: time.Unix(d.AuthorizedAt, 0), Authorized: d.Authorized,
		Substance: Substance{TotalCentavos: d.Substance.Total, ICMSCentavos: d.Substance.ICMS, Recipient: d.Substance.Recipient}}
	if d.Protocol {
		o.Protocol = "151260000000001"
	}
	for _, i := range d.Substance.Items {
		o.Substance.Items = append(o.Substance.Items, Item{SKU: i.SKU, GTIN: "SEM GTIN", Description: "Synthetic", NCM: i.NCM, CFOP: "5102", Unit: "UN",
			QuantityMilli: i.Quantity, UnitPrice: i.Price, AmountCentavos: i.Amount, InTotal: i.InTotal})
	}
	return o
}

type leanReview struct {
	Named                 bool
	Reviewed, From, Until int64
}

func (r leanReview) review() Review {
	v := Review{ReviewedAt: time.Unix(r.Reviewed, 0), From: time.Unix(r.From, 0), Until: time.Unix(r.Until, 0)}
	if r.Named {
		v.Reference = "Synthetic reviewed rule"
	}
	return v
}

func TestLeanFis2EventAdmit(t *testing.T) {
	type in struct {
		Document                                    leanDocument
		Circulated, Receivable, Blocked, Unanswered Fact
		Last                                        int
		Corrected                                   []string
		Kind                                        Kind
		Sequence                                    int
		At                                          int64
		Local                                       bool
		Reason                                      string
		Corrections                                 [][2]string
		Substitute                                  *leanDocument
		RuleKind                                    Kind
		RuleModel                                   string
		Window                                      int64
		MaxSequence                                 int
		Fields                                      []string
		Review                                      leanReview
		Now                                         int64
	}
	type out struct{ Refusal, Text string }
	leancontract.Replay(t, "fis2/event-admit", func(c in) out {
		o := c.Document.original()
		o.Circulated, o.Receivable, o.Blocked, o.Unanswered = c.Circulated, c.Receivable, c.Blocked, c.Unanswered
		o.LastSequence, o.Corrected = c.Last, c.Corrected
		r := Request{Kind: c.Kind, Sequence: c.Sequence, At: time.Unix(c.At, 0).In(mt), Reason: c.Reason}
		if !c.Local {
			r.At = r.At.UTC()
		}
		for _, x := range c.Corrections {
			r.Corrections = append(r.Corrections, Correction{Path: x[0], Text: x[1]})
		}
		if c.Substitute != nil {
			s := c.Substitute.original()
			r.Substitute = &s
		}
		e, err := Admit(o, r, Rule{Kind: c.RuleKind, Model: c.RuleModel, Window: time.Duration(c.Window) * time.Second,
			MaxSequence: c.MaxSequence, Fields: c.Fields, Review: c.Review.review()}, time.Unix(c.Now, 0))
		if err != nil {
			if e.Valid() {
				t.Error("a refused event is usable")
			}
			return out{Refusal: string(err.(Refusal))}
		}
		if e.Kind() != c.Kind || e.Sequence() != c.Sequence || e.Key().Text != o.AccessKey || !e.At().Equal(r.At) ||
			strings.HasPrefix(e.ID(), "ID"+string(c.Kind)+o.AccessKey) == false {
			t.Error("the admitted event is not the one that was asked")
		}
		return out{Text: e.Text()}
	})
}

func TestLeanFis2NumberDisposal(t *testing.T) {
	type in struct {
		Issuer              bool
		Model               string
		Series, First, Last int
		Broken              int64
		Unused              Fact
		Reason, RuleModel   string
		LastDay, MaxRange   int
		Review              leanReview
		Now                 int64
	}
	leancontract.Replay(t, "fis2/number-disposal", func(c in) string {
		g := Gap{Issuer: "ZZTEST00000101", Model: c.Model, Series: c.Series, First: c.First, Last: c.Last,
			BrokenAt: time.Unix(c.Broken, 0), Unused: c.Unused, Reason: c.Reason}
		if !c.Issuer {
			g.Issuer = "ZZTEST00000100"
		}
		d, err := Dispose(g, DisposalRule{Model: c.RuleModel, LastDay: c.LastDay, MaxRange: c.MaxRange, Review: c.Review.review()}, time.Unix(c.Now, 0))
		if d.Valid() != (err == nil) {
			t.Error("a refused disposal is usable")
		}
		if err != nil {
			return string(err.(Refusal))
		}
		return ""
	})
}

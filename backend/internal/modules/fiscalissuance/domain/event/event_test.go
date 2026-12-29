package event

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	issuer = "ZZTEST00000101"
	reason = "Operacao sintetica desfeita"
)

// syntheticKey composes a restricted key independently of ParseKey.
func syntheticKey(t *testing.T, yymm, model, number, emission string) string {
	t.Helper()
	body := "51" + yymm + issuer + model + "001" + number + emission + "48261537"
	if len(body) != 43 {
		t.Fatal("unexpected synthetic key size")
	}
	sum, weight := 0, 2
	for i := 42; i >= 0; i-- {
		sum += int(body[i]-'0') * weight
		if weight++; weight > 9 {
			weight = 2
		}
	}
	digit := 11 - sum%11
	if digit > 9 {
		digit = 0
	}
	return body + strconv.Itoa(digit)
}

func sample(t *testing.T, kind Kind, model string) (Original, Request, Rule, time.Time) {
	t.Helper()
	issued := time.Date(2026, 12, 22, 11, 0, 0, 0, mt)
	substance := Substance{TotalCentavos: 12345, Recipient: "NONE", Items: []Item{{SKU: "A1", GTIN: "SEM GTIN", Description: "Synthetic", NCM: "94033000", CFOP: "5102", Unit: "UN", QuantityMilli: 2500, UnitPrice: "49.3800000000", AmountCentavos: 12345, InTotal: true}}}
	o := Original{AccessKey: syntheticKey(t, "2612", model, "000000007", "1"), Protocol: "151260000000001", IssuedAt: issued, AuthorizedAt: issued.Add(time.Minute),
		Authorized: Yes, Circulated: No, Receivable: No, Blocked: No, Unanswered: Yes, Substance: substance}
	at := o.AuthorizedAt.Add(10 * time.Minute)
	r := Request{Kind: kind, Sequence: 1, At: at, Reason: reason}
	rule := Rule{Kind: kind, Model: model, Window: 20 * time.Minute, MaxSequence: 1, Review: Review{
		Reference: "Synthetic reviewed rule", ReviewedAt: issued.Add(-time.Hour), From: issued.Add(-time.Hour), Until: issued.AddDate(1, 0, 0)}}
	switch kind {
	case Correct:
		r.Reason = ""
		r.Corrections = []Correction{{Path: "transp/vol/nVol", Text: "Volume 7 corrigido"}}
		rule.MaxSequence, rule.Fields = 20, []string{"transp/vol/nVol", "infAdic/infCpl"}
	case Replace:
		s := o
		s.AccessKey, s.IssuedAt = syntheticKey(t, "2612", model, "000000008", "9"), issued.Add(5*time.Minute)
		s.AuthorizedAt, s.Substance.Items = issued.Add(9*time.Minute), slices.Clone(substance.Items)
		r.Substitute = &s
	}
	return o, r, rule, at.Add(time.Second)
}

func refused(t *testing.T, name string, err error, want Refusal) {
	t.Helper()
	if err != want {
		t.Errorf("%s: got %v, want %v", name, err, want)
	}
}

// B-BR-FIS-160 to 163.
func TestAdmit(t *testing.T) {
	for _, c := range []struct {
		kind  Kind
		model string
	}{{Cancel, "55"}, {Cancel, "65"}, {Correct, "55"}, {Replace, "65"}} {
		o, r, rule, now := sample(t, c.kind, c.model)
		e, err := Admit(o, r, rule, now)
		if err != nil || !e.Valid() || e.Kind() != c.kind || e.Key().Text != o.AccessKey || e.Protocol() != o.Protocol || e.Sequence() != 1 ||
			e.ID() != "ID"+string(c.kind)+o.AccessKey+"01" || !e.At().Equal(r.At) {
			t.Fatalf("%s/%s: %v", c.kind, c.model, err)
		}
		switch c.kind {
		case Correct:
			if e.Text() != "transp/vol/nVol: Volume 7 corrigido" || !slices.Equal(e.Fields(), []string{"transp/vol/nVol"}) {
				t.Fatal("unexpected letter")
			}
		case Replace:
			if e.Substitute() != r.Substitute.AccessKey {
				t.Fatal("missing substitute")
			}
		default:
			if e.Text() != reason || e.Substitute() != "" {
				t.Fatal("unexpected cancellation")
			}
		}
	}
	if (Event{}).Valid() || (Disposal{}).Valid() {
		t.Fatal("zero decision is usable")
	}
}

func TestAdmitUnsupportedOperation(t *testing.T) {
	for _, c := range []struct {
		kind  Kind
		model string
	}{{Correct, "65"}, {Replace, "55"}, {"110140", "55"}, {"", "55"}} {
		o, r, rule, now := sample(t, c.kind, c.model)
		_, err := Admit(o, r, rule, now)
		refused(t, string(c.kind)+c.model, err, Unreviewed)
	}
}

func TestAdmitRules(t *testing.T) {
	for name, change := range map[string]func(*Rule, time.Time){
		"zero":           func(r *Rule, _ time.Time) { *r = Rule{} },
		"other kind":     func(r *Rule, _ time.Time) { r.Kind = Correct },
		"other model":    func(r *Rule, _ time.Time) { r.Model = "65" },
		"no term":        func(r *Rule, _ time.Time) { r.Window = 0 },
		"extended term":  func(r *Rule, _ time.Time) { r.Window = 24*time.Hour + 1 },
		"no sequence":    func(r *Rule, _ time.Time) { r.MaxSequence = 0 },
		"extra sequence": func(r *Rule, _ time.Time) { r.MaxSequence = 2 },
		"no reference":   func(r *Rule, _ time.Time) { r.Reference = "  " },
		"no review":      func(r *Rule, _ time.Time) { r.ReviewedAt = time.Time{} },
		"future review":  func(r *Rule, now time.Time) { r.ReviewedAt = now.Add(time.Second) },
		"not effective":  func(r *Rule, now time.Time) { r.From = now.Add(time.Second) },
		"no start":       func(r *Rule, _ time.Time) { r.From = time.Time{} },
		"expired":        func(r *Rule, now time.Time) { r.Until = now },
		"no end":         func(r *Rule, _ time.Time) { r.Until = time.Time{} },
	} {
		o, r, rule, now := sample(t, Cancel, "55")
		change(&rule, now)
		_, err := Admit(o, r, rule, now)
		refused(t, name, err, Unreviewed)
	}
}

func TestAdmitTerm(t *testing.T) {
	for _, c := range []struct {
		kind    Kind
		model   string
		ceiling time.Duration
	}{{Cancel, "55", 24 * time.Hour}, {Cancel, "65", 30 * time.Minute}, {Replace, "65", 168 * time.Hour}, {Correct, "55", 720 * time.Hour}} {
		o, r, rule, _ := sample(t, c.kind, c.model)
		rule.Window = c.ceiling
		last := o.AuthorizedAt.Add(c.ceiling)
		if _, err := Admit(o, r, rule, last); err != nil {
			t.Errorf("%s/%s refused at the exact limit: %v", c.kind, c.model, err)
		}
		_, err := Admit(o, r, rule, last.Add(time.Nanosecond))
		refused(t, string(c.kind)+c.model, err, Late)
		rule.Window = c.ceiling + 1
		_, err = Admit(o, r, rule, r.At)
		refused(t, "extended "+string(c.kind)+c.model, err, Unreviewed)
	}
}

func TestAdmitFacts(t *testing.T) {
	for _, c := range []struct {
		name   string
		kind   Kind
		model  string
		want   Refusal
		change func(*Original, *Request)
	}{
		{"unknown state", Cancel, "55", BadState, func(o *Original, _ *Request) { o.Authorized = Unknown }},
		{"cancelled", Cancel, "55", BadState, func(o *Original, _ *Request) { o.Authorized = No }},
		{"unknown circulation", Cancel, "65", BadState, func(o *Original, _ *Request) { o.Circulated = Unknown }},
		{"circulated", Cancel, "55", BadState, func(o *Original, _ *Request) { o.Circulated = Yes }},
		{"unknown receivable", Cancel, "55", BadState, func(o *Original, _ *Request) { o.Receivable = Unknown }},
		{"receivable", Cancel, "55", BadState, func(o *Original, _ *Request) { o.Receivable = Yes }},
		{"unknown blocker", Cancel, "55", BadState, func(o *Original, _ *Request) { o.Blocked = Unknown }},
		{"invalid fact", Cancel, "55", BadState, func(o *Original, _ *Request) { o.Blocked = 9 }},
		{"answered before contingency", Replace, "65", BadState, func(o *Original, _ *Request) { o.Unanswered = No }},
		{"unknown answer", Replace, "65", BadState, func(o *Original, _ *Request) { o.Unanswered = Unknown }},
		{"protocol", Cancel, "55", BadState, func(o *Original, _ *Request) { o.Protocol = "15126000000001" }},
		{"key", Cancel, "55", BadKey, func(o *Original, _ *Request) { o.AccessKey = o.AccessKey[:43] + "x" }},
		{"key month", Cancel, "55", BadKey, func(o *Original, _ *Request) { o.IssuedAt = o.IssuedAt.AddDate(0, -1, 0) }},
		{"authorized before the clock tolerance", Cancel, "55", BadTime, func(o *Original, _ *Request) { o.AuthorizedAt = o.IssuedAt.Add(-5*time.Minute - time.Second) }},
		{"authorized early, event before issue", Cancel, "55", BadTime, func(o *Original, r *Request) {
			o.AuthorizedAt, r.At = o.IssuedAt.Add(-2*time.Second), o.IssuedAt.Add(-time.Second)
		}},
		{"no authorization time", Cancel, "55", BadTime, func(o *Original, _ *Request) { o.AuthorizedAt = time.Time{} }},
		{"before authorization", Cancel, "55", BadTime, func(o *Original, r *Request) { r.At = o.AuthorizedAt.Add(-time.Second) }},
		{"future", Cancel, "55", BadTime, func(_ *Original, r *Request) { r.At = r.At.Add(2 * time.Second) }},
		{"fraction", Cancel, "55", BadTime, func(_ *Original, r *Request) { r.At = r.At.Add(1) }},
		{"other zone", Cancel, "55", BadTime, func(_ *Original, r *Request) { r.At = r.At.UTC() }},
		{"sequence zero", Cancel, "55", BadSequence, func(_ *Original, r *Request) { r.Sequence = 0 }},
		{"sequence two", Cancel, "55", BadSequence, func(_ *Original, r *Request) { r.Sequence = 2 }},
		{"used sequence", Cancel, "55", BadSequence, func(o *Original, r *Request) { o.LastSequence, r.Sequence = 1, 2 }},
		{"repeated", Cancel, "55", BadSequence, func(o *Original, _ *Request) { o.LastSequence = 1 }},
		{"short reason", Cancel, "55", BadText, func(_ *Original, r *Request) { r.Reason = strings.Repeat("a", 14) }},
		{"long reason", Cancel, "55", BadText, func(_ *Original, r *Request) { r.Reason = strings.Repeat("a", 256) }},
		{"control", Cancel, "55", BadText, func(_ *Original, r *Request) { r.Reason = reason + "\nx" }},
		{"outside charset", Cancel, "55", BadText, func(_ *Original, r *Request) { r.Reason = reason + " \u20ac" }},
		{"padded", Cancel, "55", BadText, func(_ *Original, r *Request) { r.Reason = reason + " " }},
		{"extra correction", Cancel, "55", BadText, func(_ *Original, r *Request) { r.Corrections = []Correction{{"infAdic/infCpl", "x"}} }},
		{"extra substitute", Cancel, "65", BadText, func(o *Original, r *Request) { r.Substitute = o }},
		{"reason on letter", Correct, "55", BadText, func(_ *Original, r *Request) { r.Reason = reason }},
	} {
		o, r, rule, now := sample(t, c.kind, c.model)
		c.change(&o, &r)
		_, err := Admit(o, r, rule, now)
		refused(t, c.name, err, c.want)
	}
	// The authority clock may be up to five minutes behind the issuer clock.
	for _, early := range []time.Duration{time.Second, 5 * time.Minute} {
		o, r, rule, now := sample(t, Cancel, "55")
		if o.AuthorizedAt = o.IssuedAt.Add(-early); r.At.Before(o.IssuedAt) {
			t.Fatal("sample event precedes issue")
		}
		if _, err := Admit(o, r, rule, now); err != nil {
			t.Errorf("authorization %s before issue refused: %v", early, err)
		}
	}
	for _, size := range []int{15, 255} {
		o, r, rule, now := sample(t, Cancel, "55")
		r.Reason = strings.Repeat("\u00e7", size)
		if _, err := Admit(o, r, rule, now); err != nil {
			t.Errorf("reason of %d characters refused", size)
		}
	}
}

// B-BR-FIS-162.
func TestAdmitCorrection(t *testing.T) {
	for _, path := range []string{"emit", "emit/xNome", "dest/enderDest/xLgr", "ide", "ide/dhEmi", "ide/dhSaiEnt", "ide/nNF", "det", "det/prod",
		"det/prod/qCom", "det/prod/vUnCom", "det/prod/vProd", "det/prod/vDesc", "det/imposto/ICMS/ICMS00/pICMS", "total/ICMSTot/vNF",
		"cobr/dup/vDup", "pag/detPag/tPag", "exporta/UFSaidaPais", "det/prod/detExport/nDraw", "infNFe", "Signature"} {
		o, r, rule, now := sample(t, Correct, "55")
		r.Corrections[0].Path = path
		rule.Fields = append(rule.Fields, path) // A mistaken review cannot open it.
		_, err := Admit(o, r, rule, now)
		refused(t, path, err, ForbiddenField)
	}
	for name, c := range map[string]struct {
		want   Refusal
		change func(*Original, *Request, *Rule)
	}{
		"not reviewed":   {UnreviewedField, func(_ *Original, r *Request, _ *Rule) { r.Corrections[0].Path = "transp/vol/marca" }},
		"no list":        {UnreviewedField, func(_ *Original, _ *Request, u *Rule) { u.Fields = nil }},
		"malformed path": {ForbiddenField, func(_ *Original, r *Request, _ *Rule) { r.Corrections[0].Path = "transp//vol" }},
		"no letters":     {BadText, func(_ *Original, r *Request, _ *Rule) { r.Corrections = nil }},
		"empty text":     {BadText, func(_ *Original, r *Request, _ *Rule) { r.Corrections[0].Text = "" }},
		"duplicate path": {BadText, func(_ *Original, r *Request, _ *Rule) { r.Corrections = append(r.Corrections, r.Corrections[0]) }},
		"too long":       {BadText, func(_ *Original, r *Request, _ *Rule) { r.Corrections[0].Text = strings.Repeat("a", 1000) }},
		"lost earlier": {LostCorrection, func(o *Original, r *Request, _ *Rule) {
			o.LastSequence, r.Sequence, o.Corrected = 1, 2, []string{"infAdic/infCpl"}
		}},
		"missing history": {LostCorrection, func(o *Original, r *Request, _ *Rule) { o.LastSequence, r.Sequence = 1, 2 }},
		"stray history":   {LostCorrection, func(o *Original, _ *Request, _ *Rule) { o.Corrected = []string{"infAdic/infCpl"} }},
		"past limit":      {BadSequence, func(o *Original, r *Request, _ *Rule) { o.LastSequence, r.Sequence = 20, 21 }},
	} {
		o, r, rule, now := sample(t, Correct, "55")
		c.change(&o, &r, &rule)
		_, err := Admit(o, r, rule, now)
		refused(t, name, err, c.want)
	}
	o, r, rule, now := sample(t, Correct, "55")
	o.LastSequence, r.Sequence, o.Corrected = 19, 20, []string{"infAdic/infCpl"}
	r.Corrections = append(r.Corrections, Correction{"infAdic/infCpl", "Texto complementar"})
	e, err := Admit(o, r, rule, now)
	if err != nil || e.Text() != "transp/vol/nVol: Volume 7 corrigido; infAdic/infCpl: Texto complementar" || !strings.HasSuffix(e.ID(), "20") {
		t.Fatal("cumulative letter refused")
	}
	e.Fields()[0] = "changed"
	r.Corrections[0].Path = "changed"
	if e.Fields()[0] != "transp/vol/nVol" {
		t.Fatal("decision shares caller memory")
	}
}

// B-BR-FIS-163.
func TestAdmitSubstitution(t *testing.T) {
	for name, change := range map[string]func(*Original, *Original){
		"same key":        func(o, s *Original) { s.AccessKey = o.AccessKey },
		"normal issue":    func(_, s *Original) { s.AccessKey = syntheticKey(t, "2612", "65", "000000008", "1") },
		"other model":     func(_, s *Original) { s.AccessKey = syntheticKey(t, "2612", "55", "000000008", "9") },
		"not authorized":  func(_, s *Original) { s.Authorized = Unknown },
		"blocked":         func(_, s *Original) { s.Protocol = "1" },
		"later than 2 h":  func(o, s *Original) { s.IssuedAt = o.IssuedAt.Add(2*time.Hour + time.Second) },
		"authorized late": func(_, s *Original) { s.AuthorizedAt = s.AuthorizedAt.AddDate(0, 0, 1) },
		"total":           func(_, s *Original) { s.Substance.TotalCentavos++ },
		"icms":            func(_, s *Original) { s.Substance.ICMSCentavos++ },
		"recipient":       func(_, s *Original) { s.Substance.Recipient = "ZZBUYER0000140" },
		"unknown party":   func(o, s *Original) { o.Substance.Recipient, s.Substance.Recipient = "", "" },
		"item":            func(_, s *Original) { s.Substance.Items[0].Description = "Other" },
		"item count":      func(_, s *Original) { s.Substance.Items = append(s.Substance.Items, s.Substance.Items[0]) },
		"no items":        func(o, s *Original) { o.Substance.Items, s.Substance.Items = nil, nil },
		"original in contingency": func(o, _ *Original) {
			o.AccessKey = syntheticKey(t, "2612", "65", "000000007", "9")
		},
	} {
		o, r, rule, now := sample(t, Replace, "65")
		change(&o, r.Substitute)
		_, err := Admit(o, r, rule, now)
		refused(t, name, err, BadSubstitute)
	}
	o, r, rule, now := sample(t, Replace, "65")
	r.Substitute = nil
	_, err := Admit(o, r, rule, now)
	refused(t, "missing", err, BadSubstitute)

	// MOC P31-50 accepts the same month or the previous one, never a later one.
	for _, c := range []struct {
		original, substitute time.Time
		want                 error
	}{
		{time.Date(2027, 1, 1, 0, 30, 0, 0, mt), time.Date(2026, 12, 31, 23, 30, 0, 0, mt), nil},
		{time.Date(2026, 12, 31, 23, 30, 0, 0, mt), time.Date(2027, 1, 1, 0, 30, 0, 0, mt), BadSubstitute},
	} {
		o, r, rule, _ := sample(t, Replace, "65")
		o.IssuedAt, o.AuthorizedAt = c.original, c.original.Add(2*time.Hour)
		o.AccessKey = syntheticKey(t, c.original.Format("0601"), "65", "000000007", "1")
		r.Substitute.IssuedAt, r.Substitute.AuthorizedAt = c.substitute, c.substitute.Add(2*time.Hour)
		r.Substitute.AccessKey = syntheticKey(t, c.substitute.Format("0601"), "65", "000000008", "9")
		r.At = c.original.Add(2*time.Hour + 5*time.Minute)
		if _, err := Admit(o, r, rule, r.At); err != c.want {
			t.Errorf("month boundary: %v", err)
		}
	}
}

// B-BR-FIS-164.
func TestDispose(t *testing.T) {
	gap := func() (Gap, DisposalRule, time.Time) {
		broken := time.Date(2026, 12, 20, 9, 0, 0, 0, mt)
		return Gap{Issuer: issuer, Model: "55", Series: 1, First: 8, Last: 9, BrokenAt: broken, Unused: Yes, Reason: "Falha sintetica na sequencia"},
			DisposalRule{Model: "55", LastDay: 10, MaxRange: 10_000, Review: Review{Reference: "Synthetic reviewed rule", ReviewedAt: broken, From: broken, Until: broken.AddDate(1, 0, 0)}}, broken.Add(time.Hour)
	}
	g, rule, now := gap()
	d, err := Dispose(g, rule, now)
	if err != nil || !d.Valid() || d.ID() != "ID5126"+issuer+"55001000000008000000009" || len(d.ID()) != 43 || d.Year() != 26 || d.Gap().Reason != g.Reason {
		t.Fatal("valid gap refused", err)
	}
	last := time.Date(2027, 1, 11, 0, 0, 0, 0, mt)
	if _, err := Dispose(g, rule, last.Add(-1)); err != nil {
		t.Error("tenth day refused")
	}
	_, err = Dispose(g, rule, last)
	refused(t, "eleventh day", err, Late)
	g.First, g.Last = 1, 10_000
	if _, err := Dispose(g, rule, now); err != nil {
		t.Error("full range refused")
	}
	for name, c := range map[string]struct {
		want   Refusal
		change func(*Gap, *DisposalRule)
	}{
		"no rule":        {Unreviewed, func(_ *Gap, r *DisposalRule) { *r = DisposalRule{} }},
		"other model":    {Unreviewed, func(_ *Gap, r *DisposalRule) { r.Model = "65" }},
		"extended day":   {Unreviewed, func(_ *Gap, r *DisposalRule) { r.LastDay = 11 }},
		"extended range": {Unreviewed, func(_ *Gap, r *DisposalRule) { r.MaxRange = 10_001 }},
		"unknown use":    {BadState, func(g *Gap, _ *DisposalRule) { g.Unused = Unknown }},
		"used":           {BadState, func(g *Gap, _ *DisposalRule) { g.Unused = No }},
		"reversed":       {BadRange, func(g *Gap, _ *DisposalRule) { g.First = 10 }},
		"zero":           {BadRange, func(g *Gap, _ *DisposalRule) { g.First = 0 }},
		"too many":       {BadRange, func(g *Gap, _ *DisposalRule) { g.First, g.Last = 1, 10_001 }},
		"overflow":       {BadRange, func(g *Gap, _ *DisposalRule) { g.First, g.Last = 1_000_000_000, 1_000_000_000 }},
		"series zero":    {BadRange, func(g *Gap, _ *DisposalRule) { g.Series = 0 }},
		"person series":  {BadRange, func(g *Gap, _ *DisposalRule) { g.Series = 910 }},
		"issuer":         {BadKey, func(g *Gap, _ *DisposalRule) { g.Issuer = "ZZTEST00000102" }},
		"future gap":     {BadTime, func(g *Gap, _ *DisposalRule) { g.BrokenAt = now.Add(1) }},
		"no gap time":    {BadTime, func(g *Gap, _ *DisposalRule) { g.BrokenAt = time.Time{} }},
		"reason":         {BadText, func(g *Gap, _ *DisposalRule) { g.Reason = "curta" }},
	} {
		g, rule, now := gap()
		c.change(&g, &rule)
		_, err := Dispose(g, rule, now)
		refused(t, name, err, c.want)
	}
}

func TestParseKey(t *testing.T) {
	valid := syntheticKey(t, "2612", "65", "000000007", "9")
	k, err := ParseKey(valid)
	if err != nil || k.Text != valid || k.Issuer != issuer || k.Model != "65" || k.Series != "001" || k.Number != "000000007" || k.Emission != "9" || k.YearMonth != "2612" {
		t.Fatal("valid key refused")
	}
	for name, key := range map[string]string{
		"empty": "", "short": valid[:43], "state": "50" + valid[2:], "month": valid[:4] + "13" + valid[6:],
		"digit": valid[:43] + string('0'+(valid[43]-'0'+1)%10), "lower": strings.ToLower(valid),
		"number": syntheticKey(t, "2612", "65", "000000000", "9"), "emission": syntheticKey(t, "2612", "65", "000000007", "4"),
		"model": syntheticKey(t, "2612", "57", "000000007", "1"),
	} {
		_, err := ParseKey(key)
		refused(t, name, err, BadKey)
	}
}

// No key, company, reason or protocol reaches a log or a serialized value.
func TestDecisionsAreRedacted(t *testing.T) {
	o, r, rule, now := sample(t, Cancel, "55")
	e, err := Admit(o, r, rule, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{o, r, e, Gap{Issuer: issuer}, Disposal{gap: Gap{Issuer: issuer}}} {
		raw, err := json.Marshal(v)
		out := string(raw) + fmt.Sprintf("%v %+v %#v %s", v, v, v, v)
		if err != nil || strings.Contains(out, issuer) || strings.Contains(out, reason) || strings.Contains(out, o.Protocol) {
			t.Fatalf("private decision exposed by %T", v)
		}
	}
}

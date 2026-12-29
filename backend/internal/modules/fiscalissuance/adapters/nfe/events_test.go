package nfe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe/testdata/verifygoods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/event"
)

const eventReason = `Venda <sintética> & "desfeita"`

// eventKey changes the number and emission type of a synthetic key.
func eventKey(t *testing.T, model, number, emission string) string {
	t.Helper()
	s := syntheticGoods(model)
	key := s.AccessKey()
	body := key[:25] + number + emission + key[35:43]
	for d := range 10 {
		if k := fmt.Sprintf("%s%d", body, d); digitMatches(k) {
			return k
		}
	}
	t.Fatal("no check digit")
	return ""
}

func syntheticEvent(t *testing.T, kind event.Kind, model string, sequence int) event.Event {
	t.Helper()
	issued := syntheticGoods(model).IssuedAt
	o := event.Original{AccessKey: eventKey(t, model, "000000007", "1"), Protocol: protocol, IssuedAt: issued, AuthorizedAt: issued.Add(time.Minute),
		Authorized: event.Yes, Circulated: event.No, Receivable: event.No, Blocked: event.No, Unanswered: event.Yes, LastSequence: sequence - 1,
		Substance: event.Substance{TotalCentavos: 1, Recipient: "NONE", Items: []event.Item{{SKU: "A"}}}}
	at := issued.Add(10 * time.Minute)
	r := event.Request{Kind: kind, Sequence: sequence, At: at, Reason: eventReason}
	rule := event.Rule{Kind: kind, Model: model, Window: 15 * time.Minute, MaxSequence: sequence,
		Review: event.Review{Reference: "Synthetic reviewed rule", ReviewedAt: issued, From: issued, Until: issued.AddDate(1, 0, 0)}}
	if kind == event.Correct {
		r.Reason, rule.Fields = "", []string{"infAdic/infCpl"}
		r.Corrections = []event.Correction{{Path: "infAdic/infCpl", Text: "Observação <corrigida> & 'revista'"}}
		if sequence > 1 {
			o.Corrected = rule.Fields
		}
	}
	if kind == event.Replace {
		s := o
		s.AccessKey, s.IssuedAt = eventKey(t, model, "000000008", "9"), issued.Add(2*time.Minute)
		s.AuthorizedAt = issued.Add(3 * time.Minute)
		r.Substitute = &s
	}
	e, err := event.Admit(o, r, rule, at)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func syntheticDisposal(t *testing.T, model string) event.Disposal {
	t.Helper()
	at := syntheticGoods(model).IssuedAt
	d, err := event.Dispose(event.Gap{Issuer: "ZZTEST00000101", Model: model, Series: 1, First: 8, Last: 12, BrokenAt: at, Unused: event.Yes, Reason: eventReason},
		event.DisposalRule{Model: model, LastDay: 10, MaxRange: 100, Review: event.Review{Reference: "Synthetic reviewed rule", ReviewedAt: at, From: at, Until: at.AddDate(1, 0, 0)}}, at)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

var eventCases = []struct {
	kind     event.Kind
	model    string
	sequence int
}{{event.Cancel, "55", 1}, {event.Cancel, "65", 1}, {event.Replace, "65", 1}, {event.Correct, "55", 1}, {event.Correct, "55", 20}}

// placeholder signs nothing. It only occupies the position of a signature.
func placeholder(raw []byte, id string) []byte {
	s := strings.Replace(goodsPlaceholder("x"), "#NFex", "#"+id, 1)
	i := bytes.LastIndex(raw, []byte("</"))
	return []byte(string(raw[:i]) + s + string(raw[i:]))
}

func TestEventXML(t *testing.T) {
	for _, c := range eventCases {
		e := syntheticEvent(t, c.kind, c.model, c.sequence)
		raw, err := PrepareEvent(e)
		if err != nil {
			t.Fatal(err)
		}
		signed := placeholder(raw, e.ID())
		for i, doc := range [][]byte{raw, signed} {
			x, err := ReadEvent(doc)
			if err != nil || x.Signed != (i == 1) || x.Kind != c.kind || x.Sequence != c.sequence || x.AccessKey != e.Key().Text || x.Text != e.Text() ||
				x.Substitute != e.Substitute() || !x.OccurredAt.Equal(e.At()) || (x.Protocol == "") != (c.kind == event.Correct) {
				t.Fatalf("%s/%s: event not read back", c.kind, c.model)
			}
		}
		if CheckSignedEvent(e, signed) != nil || CheckSignedEvent(e, raw) != ErrInvalid || CheckSignedEvent(event.Event{}, signed) != ErrInvalid {
			t.Fatal("unexpected signed binding")
		}
		batch, err := PrepareEventBatch(e, 42, signed)
		if err != nil || !bytes.Contains(batch, signed) {
			t.Fatal("missing event batch")
		}
		for _, lot := range []uint64{0, maxLot + 1} {
			if _, err := PrepareEventBatch(e, lot, signed); err != ErrInvalid {
				t.Fatal("invalid lot accepted")
			}
		}
		if _, err := PrepareEventBatch(e, 42, raw); err != ErrInvalid {
			t.Fatal("unsigned event batched")
		}
		doc := string(raw)
		for name, change := range map[string][2]string{
			"production": {"<tpAmb>2", "<tpAmb>1"}, "state": {"<cOrgao>51", "<cOrgao>91"}, "author": {"<CNPJ>ZZTEST00000101", "<CNPJ>ZZBUYER0000140"},
			"id": {`Id="ID1`, `Id="ID2`}, "sequence": {"<nSeqEvento>", "<nSeqEvento>0"}, "version": {"<verEvento>1.00", "<verEvento>1.01"},
			"kind": {"<tpEvento>1101", "<tpEvento>1102"}, "time": {"-04:00</dhEvento>", "-03:00</dhEvento>"}, "literal": {"<descEvento>", "<descEvento>X"},
			"space": {"<infEvento ", " <infEvento "}, "extra": {"</detEvento>", "<x>1</x></detEvento>"}, "extension": {"</infEvento>", "<infPAA/></infEvento>"},
			"attribute order": {`<evento xmlns="` + nfeNS + `" versao="1.00">`, `<evento versao="1.00" xmlns="` + nfeNS + `">`}, "entity": {"&amp;", "&#38;"},
			"comment": {"<cOrgao>", "<!-- x --><cOrgao>"}, "declaration": {"<evento ", `<?xml version="1.0" encoding="UTF-8"?><evento `}, "trailing": {"</evento>", "</evento>\n"},
		} {
			changed := strings.Replace(doc, change[0], change[1], 1)
			if changed == doc {
				t.Fatalf("%s: ineffective edit", name)
			}
			if x, err := ReadEvent([]byte(changed)); err != ErrInvalid || !reflect.DeepEqual(x, EventXML{}) {
				t.Errorf("%s/%s: %s accepted", c.kind, c.model, name)
			}
		}
	}
	cancel := syntheticEvent(t, event.Cancel, "55", 1)
	raw, _ := PrepareEvent(syntheticEvent(t, event.Correct, "55", 1))
	if CheckSignedEvent(cancel, placeholder(raw, "x")) != ErrInvalid {
		t.Fatal("another decision accepted")
	}
	if _, err := PrepareEvent(event.Event{}); err != ErrInvalid {
		t.Fatal("zero decision rendered")
	}
}

func TestEventDisposalXML(t *testing.T) {
	for _, model := range []string{"55", "65"} {
		d := syntheticDisposal(t, model)
		raw, err := PrepareDisposal(d)
		if err != nil {
			t.Fatal(err)
		}
		signed := placeholder(raw, d.ID())
		for i, doc := range [][]byte{raw, signed} {
			x, err := ReadDisposal(doc)
			if err != nil || x != (DisposalXML{Issuer: "ZZTEST00000101", Model: model, Reason: eventReason, Year: 26, Series: 1, First: 8, Last: 12, Signed: i == 1}) {
				t.Fatal("disposal not read back")
			}
		}
		if CheckSignedDisposal(d, signed) != nil || CheckSignedDisposal(d, raw) != ErrInvalid || CheckSignedDisposal(event.Disposal{}, signed) != ErrInvalid {
			t.Fatal("unexpected signed binding")
		}
		for name, change := range map[string][2]string{
			"production": {"<tpAmb>2", "<tpAmb>1"}, "service": {"INUTILIZAR", "CONSULTAR"}, "id": {"000000008", "000000009"}, "range": {"<nNFFin>12", "<nNFFin>13"},
			"padding": {"<serie>1", "<serie>001"}, "year": {"<ano>26", "<ano>25"}, "issuer": {"<CNPJ>ZZTEST00000101", "<CNPJ>ZZTEST00000102"}, "version": {`versao="4.00"`, `versao="3.10"`},
		} {
			changed := strings.Replace(string(raw), change[0], change[1], 1)
			if _, err := ReadDisposal([]byte(changed)); changed == string(raw) || err != ErrInvalid {
				t.Errorf("%s accepted", name)
			}
		}
	}
	if _, err := PrepareDisposal(event.Disposal{}); err != ErrInvalid {
		t.Fatal("zero disposal rendered")
	}
}

// Official base types under a local composition. This is not the official
// event schema, which the pinned package does not contain.
func TestEventOfficialBaseTypes(t *testing.T) {
	if EventProfile() != ProfileUnsupported {
		t.Fatal("the event profile needs the official event schemas first")
	}
	schema := verifygoods.EventSchema(t)
	check := func(doc string, want int) { t.Helper(); verifygoods.CheckSchema(t, schema, doc, want) }
	for _, c := range eventCases {
		e := syntheticEvent(t, c.kind, c.model, c.sequence)
		raw, err := PrepareEvent(e)
		if err != nil {
			t.Fatal(err)
		}
		check(string(raw), 3)
		signed := placeholder(raw, e.ID())
		check(string(signed), 0)
		batch, err := PrepareEventBatch(e, 42, signed)
		if err != nil {
			t.Fatal(err)
		}
		check(string(batch), 0)
		check(strings.Replace(string(signed), "<tpAmb>2", "<tpAmb>3", 1), 3)
		check(strings.Replace(string(signed), "-04:00</dhEvento>", "Z</dhEvento>", 1), 3)
		check(strings.Replace(string(signed), `Id="ID`, `Id="IDX`, 1), 3)
	}
	for _, model := range []string{"55", "65"} {
		d := syntheticDisposal(t, model)
		raw, err := PrepareDisposal(d)
		if err != nil {
			t.Fatal(err)
		}
		signed := string(placeholder(raw, d.ID()))
		check(string(raw), 3)
		check(signed, 0)
		check(strings.Replace(signed, "<nNFIni>8", "<nNFIni>08", 1), 3)
		check(strings.Replace(signed, "<mod>"+model, "<mod>57", 1), 3)
	}
}

func eventReply(inner string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><env:Envelope xmlns:env="` + soapNS + `"><env:Body><nfeResultMsg xmlns="` + eventService + `"><retEnvEvento xmlns="` + nfeNS + `" versao="1.00">` +
		`<idLote>42</idLote><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cOrgao>51</cOrgao><cStat>128</cStat><xMotivo>Lote processado</xMotivo><retEvento versao="1.00">` + inner +
		`</retEvento></retEnvEvento></nfeResultMsg></env:Body></env:Envelope>`
}

func eventInfo(e event.Event, status, number string) string {
	attr, end := "", ""
	if number != "" {
		attr, end = ` Id="ID`+number+`"`, "<nProt>"+number+"</nProt>"
	}
	return `<infEvento` + attr + `><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cOrgao>51</cOrgao><cStat>` + status + `</cStat><xMotivo>Teste</xMotivo><chNFe>` + e.Key().Text +
		`</chNFe><tpEvento>` + string(e.Kind()) + `</tpEvento><xEvento>Evento</xEvento><nSeqEvento>` + fmt.Sprint(e.Sequence()) + `</nSeqEvento><dhRegEvento>2026-12-22T11:10:05-04:00</dhRegEvento>` + end + `</infEvento>`
}

const eventNumber = "151260000000099"

// B-BR-FIS-166.
func TestEventReply(t *testing.T) {
	for _, c := range eventCases {
		e := syntheticEvent(t, c.kind, c.model, c.sequence)
		late := EventOutcome("")
		if c.kind == event.Cancel && c.model == "55" {
			late = EventLate
		}
		for _, r := range []struct {
			status, number string
			want           EventOutcome
		}{{"135", eventNumber, EventRegistered}, {"135", eventNumber + "01", EventRegistered}, {"136", eventNumber, EventUnlinked}, {"155", eventNumber, late},
			{"573", "", EventDuplicate}, {"501", "", EventRefused}, {"135", "", ""}, {"501", eventNumber, ""}, {"573", eventNumber, ""}, {"999", "", ""},
			{"100", eventNumber, ""}, {"135", protocol, ""}, {"135", "1", ""}} {
			got, err := MatchEventReply(e, 42, []byte(eventReply(eventInfo(e, r.status, r.number))))
			if r.want == "" {
				if err != ErrUncertain || got != (EventReply{}) {
					t.Errorf("%s/%s: status %s with %q was resolved", c.kind, c.model, r.status, r.number)
				}
				continue
			}
			if err != nil || got.Outcome != r.want || got.Status != r.status || got.Protocol != r.number || got.Effective() != (r.want == EventRegistered) || got.RecordedAt.IsZero() {
				t.Errorf("%s/%s: status %s: %v %v", c.kind, c.model, r.status, got.Outcome, err)
			}
		}
	}
}

func TestEventReplyCorrelation(t *testing.T) {
	e := syntheticEvent(t, event.Cancel, "55", 1)
	good := eventReply(eventInfo(e, "135", eventNumber))
	for name, change := range map[string][2]string{
		"lot": {"<idLote>42", "<idLote>43"}, "outer environment": {"<tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cOrgao>51</cOrgao><cStat>128", "<tpAmb>1</tpAmb><verAplic>MTTEST</verAplic><cOrgao>51</cOrgao><cStat>128"},
		"outer state": {"<cOrgao>51</cOrgao><cStat>128", "<cOrgao>91</cOrgao><cStat>128"}, "batch status": {"<cStat>128", "<cStat>103"},
		"inner environment": {`"><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cOrgao>51</cOrgao><cStat>135`, `"><tpAmb>1</tpAmb><verAplic>MTTEST</verAplic><cOrgao>51</cOrgao><cStat>135`},
		"key":               {"<chNFe>" + e.Key().Text, "<chNFe>" + eventKey(t, "55", "000000009", "1")}, "kind": {"<tpEvento>110111", "<tpEvento>110110"},
		"missing kind": {"<tpEvento>110111</tpEvento>", ""}, "sequence": {"<nSeqEvento>1<", "<nSeqEvento>2<"}, "missing sequence": {"<nSeqEvento>1</nSeqEvento>", ""},
		"id": {`Id="ID` + eventNumber, `Id="ID1` + eventNumber[1:14] + "8"}, "early": {"T11:10:05", "T11:04:59"}, "no offset": {"-04:00</dhReg", "Z</dhReg"},
		"order": {"<cStat>135</cStat><xMotivo>Teste</xMotivo>", "<xMotivo>Teste</xMotivo><cStat>135</cStat>"}, "duplicate": {"<nProt>", "<nProt>" + eventNumber + "</nProt><nProt>"},
		"service": {eventService, disposalService}, "namespace": {`<retEnvEvento xmlns="` + nfeNS, `<retEnvEvento xmlns="urn:x`}, "version": {`<retEvento versao="1.00"`, `<retEvento versao="1.01"`},
		"signature": {"</infEvento>", `</infEvento><Signature xmlns="` + signatureNS55 + `"/>`}, "second result": {"</retEvento>", "</retEvento><retEvento/>"},
		"two recipients": {"<dhReg", "<CNPJDest>ZZBUYER0000140</CNPJDest><CPFDest>00000000191</CPFDest><dhReg"}, "blank": {"<xMotivo>Teste", "<xMotivo> "},
		"fault": {"nfeResultMsg", "Fault"}, "soap header": {"<env:Body>", "<env:Header/><env:Body>"}, "truncated": {"</env:Envelope>", ""},
	} {
		changed := strings.Replace(good, change[0], change[1], 1)
		if changed == good {
			t.Fatalf("%s: ineffective edit", name)
		}
		if r, err := MatchEventReply(e, 42, []byte(changed)); err != ErrUncertain || r != (EventReply{}) {
			t.Errorf("%s was resolved", name)
		}
	}
	// Registration inside the published tolerance and recipient data are valid.
	for name, change := range map[string][2]string{"tolerance": {"T11:10:05", "T11:05:00"}, "recipient": {"<dhReg", "<CNPJDest>ZZBUYER0000140</CNPJDest><emailDest>a@example.invalid</emailDest><dhReg"}} {
		if _, err := MatchEventReply(e, 42, []byte(strings.Replace(good, change[0], change[1], 1))); err != nil {
			t.Errorf("%s refused", name)
		}
	}
	if _, err := MatchEventReply(event.Event{}, 42, []byte(good)); err != ErrInvalid {
		t.Error("zero decision matched")
	}
	if _, err := MatchEventReply(e, 42, nil); err != ErrUncertain {
		t.Error("empty reply resolved")
	}
}

func TestEventDisposalReply(t *testing.T) {
	d := syntheticDisposal(t, "65")
	reply := func(status, echo, number string) string {
		if number != "" {
			number = "<nProt>" + number + "</nProt>"
		}
		return `<Envelope xmlns="` + soapNS + `"><Body><nfeResultMsg xmlns="` + disposalService + `"><retInutNFe xmlns="` + nfeNS + `" versao="4.00"><infInut><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cStat>` + status +
			`</cStat><xMotivo>Teste</xMotivo><cUF>51</cUF>` + echo + `<dhRecbto>2026-12-22T11:00:09-04:00</dhRecbto>` + number + `</infInut></retInutNFe></nfeResultMsg></Body></Envelope>`
	}
	const echo = "<ano>26</ano><CNPJ>ZZTEST00000101</CNPJ><mod>65</mod><serie>1</serie><nNFIni>8</nNFIni><nNFFin>12</nNFFin>"
	for _, c := range []struct {
		status, echo, number string
		want                 EventOutcome
	}{{"102", echo, eventNumber, EventRegistered}, {"563", echo, eventNumber, EventDuplicate}, {"256", "", "", EventDuplicate}, {"241", "", "", EventRefused},
		{"102", echo, "", ""}, {"102", "", eventNumber, ""}, {"102", strings.Replace(echo, ">12<", ">13<", 1), eventNumber, ""}, {"241", echo, eventNumber, ""},
		{"241", strings.Replace(echo, "ano>26", "ano>25", 1), "", ""}, {"999", "", "", ""}, {"135", echo, eventNumber, ""}} {
		got, err := MatchDisposalReply(d, []byte(reply(c.status, c.echo, c.number)))
		if c.want == "" && (err != ErrUncertain || got != (EventReply{})) || c.want != "" && (err != nil || got.Outcome != c.want) {
			t.Errorf("status %s: %v %v", c.status, got.Outcome, err)
		}
	}
	if _, err := MatchDisposalReply(event.Disposal{}, nil); err != ErrInvalid {
		t.Error("zero disposal matched")
	}
}

func TestEventValuesAreRedacted(t *testing.T) {
	e := syntheticEvent(t, event.Cancel, "55", 1)
	raw, _ := PrepareEvent(e)
	x, err := ReadEvent(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{x, DisposalXML{Issuer: "ZZTEST00000101", Reason: eventReason}, EventReply{Protocol: protocol}} {
		doc, err := json.Marshal(v)
		out := string(doc) + fmt.Sprintf("%v %+v %#v %s", v, v, v, v)
		if err != nil || strings.Contains(out, "ZZTEST") || strings.Contains(out, protocol) || strings.Contains(out, "sint") {
			t.Fatalf("private value exposed by %T", v)
		}
	}
}

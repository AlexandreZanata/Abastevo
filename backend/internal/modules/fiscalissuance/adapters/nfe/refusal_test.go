package nfe

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

const refusalMessage = "<cMsg>1</cMsg><xMsg>private authority text</xMsg>"

func (p *samplePolicy55) VerifyRefusal(_ context.Context, s Scope, lot uint64, code string, soap []byte) error {
	if p.denyReply || lot != 42 || s.AccessKey != p.sale.AccessKey() || s.CertificateDigest != [32]byte{} || !bytes.Contains(soap, []byte("<cStat>"+code+"</cStat>")) {
		return ErrInvalid
	}
	clear(soap)
	return nil
}

func refusal55(digest, code, extra string) string {
	if digest != "" {
		digest = "<digVal>" + digest + "</digVal>"
	}
	return `<retEnviNFe xmlns="` + nfeNS + `" versao="4.00"><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><cStat>104</cStat><xMotivo>Teste</xMotivo><cUF>51</cUF><dhRecbto>` + receiptTime + `</dhRecbto>` +
		`<protNFe versao="4.00"><infProt><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><chNFe>` + syntheticGoods("55").AccessKey() + `</chNFe><dhRecbto>` + receiptTime + `</dhRecbto>` +
		digest + `<cStat>` + code + `</cStat><xMotivo>Rejeicao: teste</xMotivo>` + extra + `</infProt></protNFe></retEnviNFe>`
}

// B-BR-FIS-121. The accepted forms follow TProtNFe in package 010i v1.02:
// nProt and digVal are optional and up to five messages may follow.
func TestRefused55ClosedList(t *testing.T) {
	b, p, d := newSample55(t)
	for _, code := range []string{"207", "209", "213", "228", "297", "298", "502", "503", "564", "703", "778"} {
		got, err := b.Refused(t.Context(), soap55(refusal55(d, code, "")))
		if err != nil || got.Code != code || got.ReceivedAt.Format("2006-01-02T15:04:05Z07:00") != receiptTime {
			t.Error("reviewed refusal lost", code, err)
		}
	}
	for name, raw := range map[string]string{
		"no digest": refusal55("", "297", ""), "messages": refusal55(d, "297", strings.Repeat(refusalMessage, 5)),
	} {
		if _, err := b.Refused(t.Context(), soap55(raw)); err != nil {
			t.Error("valid layout refused:", name)
		}
	}
	// Duplicates, denials, voided numbers, service states, schema failures,
	// authorizations and anything unknown leave the attempt uncertain.
	for _, code := range []string{"100", "110", "120", "150", "204", "205", "206", "215", "217", "218", "225", "301", "302", "539", "562", "613", "656", "999", "108", "0297", "1297", "297 1"} {
		if got, err := b.Refused(t.Context(), soap55(refusal55(d, code, ""))); err != ErrUncertain || got != (Refusal55{}) {
			t.Error("undecided code closed the attempt", code, err)
		}
	}
	good := refusal55(d, "297", "")
	key := syntheticGoods("55").AccessKey()
	for _, tc := range [][3]string{
		{"foreign key", key, key65},
		{"other digest", d, dg},
		{"protocol number", "<digVal>", "<nProt>" + protocol + "</nProt><digVal>"},
		{"protocol id", "<infProt>", `<infProt Id="ID` + protocol + `">`},
		{"batch status", "<cStat>104", "<cStat>103"},
		{"production", "<tpAmb>2", "<tpAmb>1"},
		{"nested production", "<infProt><tpAmb>2", "<infProt><tpAmb>1"},
		{"state", "<cUF>51", "<cUF>35"},
		{"lookup reply", "retEnviNFe", "retConsSitNFe"},
		{"service", batchService, nfeNS + "/wsdl/NFeConsultaProtocolo4"},
		{"namespace", `<retEnviNFe xmlns="` + nfeNS + `"`, `<retEnviNFe xmlns="urn:other"`},
		{"version", `versao="4.00"><tpAmb>`, `versao="3.10"><tpAmb>`},
		{"order", "<cStat>297</cStat><xMotivo>Rejeicao: teste</xMotivo>", "<xMotivo>Rejeicao: teste</xMotivo><cStat>297</cStat>"},
		{"second status", "<cStat>297</cStat>", "<cStat>297</cStat><cStat>297</cStat>"},
		{"six messages", "teste</xMotivo>", "teste</xMotivo>" + strings.Repeat(refusalMessage, 6)},
		{"half message", "teste</xMotivo>", "teste</xMotivo><cMsg>1</cMsg>"},
		{"empty reason", "Rejeicao: teste", ""},
		{"receipt", "<protNFe", "<infRec/><protNFe"},
		{"no document", good[strings.Index(good, "<protNFe"):strings.Index(good, "</retEnviNFe>")], ""},
		{"comment", "<cStat>297", "<!-- --><cStat>297"},
		{"mixed", "<infProt>", "<infProt>text"},
		{"header", "<s:Body>", "<s:Header/><s:Body>"},
		{"offset", receiptTime, "2026-12-22T15:01:00Z"},
		{"late document", "<infProt><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><chNFe>" + key + "</chNFe><dhRecbto>" + receiptTime,
			"<infProt><tpAmb>2</tpAmb><verAplic>MTTEST</verAplic><chNFe>" + key + "</chNFe><dhRecbto>2026-12-22T11:01:01-04:00"},
	} {
		raw := string(soap55(good))
		edited := strings.ReplaceAll(raw, tc[1], tc[2])
		if edited == raw {
			t.Fatal("control did not change the reply:", tc[0])
		}
		if _, err := b.Refused(t.Context(), []byte(edited)); err != ErrUncertain {
			t.Error("accepted", tc[0], err)
		}
	}
	raw := soap55(good)
	for _, bad := range [][]byte{nil, raw[:len(raw)-1], append(bytes.Clone(raw), raw...), make([]byte, maxReply+1)} {
		if _, err := b.Refused(t.Context(), bad); err != ErrUncertain {
			t.Error("accepted a damaged reply")
		}
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := b.Refused(stopped, raw); err == nil {
		t.Error("accepted after cancellation")
	}
	p.denyReply = true
	if _, err := b.Refused(t.Context(), raw); err != ErrUncertain {
		t.Error("policy ignored")
	}
	p.denyReply = false
	// A policy written before this rule has no opinion on refusals.
	silent := *b
	silent.policy = struct{ BatchPolicy }{p}
	if _, err := silent.Refused(t.Context(), raw); err != ErrUncertain {
		t.Error("silent policy closed the attempt")
	}
}

// B-BR-FIS-125. Correlation is not proof. Anything about another document,
// environment or operation is dropped.
func TestObserve55(t *testing.T) {
	key := syntheticGoods("55").AccessKey()
	_, _, d := newSample55(t)
	query := func(reply string) []byte {
		raw := strings.NewReplacer("retEnviNFe", "retConsSitNFe", batchService, nfeNS+"/wsdl/NFeConsultaProtocolo4", "<cStat>104", "<cStat>217").Replace(string(soap55(reply)))
		return []byte(strings.Replace(raw, receiptTime+"</dhRecbto>", receiptTime+"</dhRecbto><chNFe>"+key+"</chNFe>", 1))
	}
	batch := refusal55(d, "204", "")
	alone := batch[:strings.Index(batch, "<protNFe")] + "</retEnviNFe>"
	event := `<procEventoNFe versao="1.00"><evento><infEvento Id="ID1"><chNFe>` + key + `</chNFe><cStat>135</cStat></infEvento></evento></procEventoNFe>`
	for name, tc := range map[string]struct {
		raw    []byte
		lookup bool
		codes  []string
	}{
		"duplicate":            {soap55(batch), false, []string{"104", "204"}},
		"authorized unproven":  {soap55(sampleResponse55(dg)), false, []string{"104", "100"}},
		"batch refusal":        {soap55(strings.Replace(alone, "<cStat>104", "<cStat>225", 1)), false, []string{"225"}},
		"asynchronous receipt": {soap55(strings.Replace(alone, "<cStat>104", "<cStat>103", 1)), false, []string{"103"}},
		"unknown document":     {query(alone), true, []string{"217"}},
		"events":               {query(strings.Replace(batch, "</retEnviNFe>", event+"</retEnviNFe>", 1)), true, []string{"217", "204"}},
	} {
		got, ok := Observe55(tc.raw, key, tc.lookup)
		if !ok || !slices.Equal(got.Codes, tc.codes) || got.ReceivedAt.IsZero() {
			t.Error("lost reply:", name, ok, got.Codes)
		}
		if _, ok := Observe55(tc.raw, key, !tc.lookup); ok {
			t.Error("accepted for the other operation:", name)
		}
		if _, ok := Observe55(bytes.ReplaceAll(tc.raw, []byte("<tpAmb>2"), []byte("<tpAmb>1")), key, tc.lookup); ok {
			t.Error("production reply:", name)
		}
		if bytes.Contains(tc.raw, []byte("<chNFe>")) {
			if _, ok := Observe55(bytes.ReplaceAll(tc.raw, []byte(key), []byte(key55)), key, tc.lookup); ok {
				t.Error("another document:", name)
			}
		}
	}
	for _, bad := range [][]byte{nil, []byte("<html/>"), []byte("not xml"), query(""), make([]byte, maxReply+1),
		soap55(strings.Replace(batch, "<cStat>204", "<cStat>private", 1)), soap55(alone + alone),
		soap55(strings.Replace(alone, "<cStat>104</cStat>", "", 1))} {
		if _, ok := Observe55(bad, key, false); ok {
			t.Errorf("accepted %.40s", bad)
		}
	}
	if _, ok := Observe55(soap55(batch), "invalid", false); ok {
		t.Error("accepted an invalid key")
	}
}

// One authenticated exchange. An undecided reply comes back with its error,
// so the caller can seal it and still never see a match.
func TestInquire55KeepsUndecidedReplies(t *testing.T) {
	good := response("55", key55)
	missing := good[:strings.Index(good, "<protNFe")] + good[strings.Index(good, "</retConsSitNFe>"):]
	missing = strings.Replace(missing, "<cStat>100", "<cStat>217", 1)
	for name, tc := range map[string]struct {
		body string
		p    policy
		want error
		kept bool
	}{
		"match":             {good, policy{}, nil, true},
		"not found":         {missing, policy{}, ErrNotFound, true},
		"wrong digest":      {strings.Replace(good, dg, "BBBBBBBBBBBBBBBBBBBBBBBBBBA=", 1), policy{}, ErrUncertain, true},
		"validator refused": {good, policy{invalid: true}, ErrUncertain, true},
		"other key":         {strings.ReplaceAll(good, key55, key65), policy{}, ErrUncertain, false},
		"not soap":          {"<html/>", policy{}, ErrUncertain, false},
	} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			c := testClient(t, "55", tc.p, func(w http.ResponseWriter, r *http.Request) {
				calls++
				_, _ = io.WriteString(w, tc.body)
			})
			raw, pin, err := c.Inquire55(t.Context(), key55, dg)
			if err != tc.want || calls != 1 || tc.kept != (string(raw) == tc.body) || tc.kept != (pin == c.scope.CertificateDigest) || !tc.kept && raw != nil {
				t.Fatalf("unexpected result %v, %d bytes", err, len(raw))
			}
		})
	}
	c := testClient(t, "55", policy{}, func(http.ResponseWriter, *http.Request) { t.Error("invalid inquiry sent") })
	for _, key := range []string{"", key65, key55[:43] + "9"} {
		if raw, pin, err := c.Inquire55(t.Context(), key, dg); err != ErrInvalid || raw != nil || pin != [32]byte{} {
			t.Error("invalid key admitted")
		}
	}
	if _, _, err := (*Client)(nil).Inquire55(t.Context(), key55, dg); err != ErrInvalid {
		t.Error("missing client")
	}
}

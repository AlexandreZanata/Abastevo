package nfse

import (
	"encoding/xml"
	"strings"
	"testing"
)

// The test issuer, key and invoice come from the restricted DPS fixture.
// XMLDSig placeholders exercise element placement and URI binding only.
const (
	cancelCode      = "101101"
	cancelRequestID = "PRE" + fakeKey + cancelCode
	cancelEventID   = "EVT" + fakeKey + cancelCode + "001"
)

type cancellationPair struct{ request, event string }

func syntheticCancellation() cancellationPair {
	request := `<pedRegEvento` + fakeNS + `><infPedReg Id="` + cancelRequestID + `">` +
		`<tpAmb>2</tpAmb><verAplic>fixture</verAplic><dhEvento>2026-12-01T10:01:00-03:00</dhEvento>` +
		`<CNPJAutor>` + fakeIssuer + `</CNPJAutor><chNFSe>` + fakeKey + `</chNFSe>` +
		`<e101101><xDesc>Cancelamento de NFS-e</xDesc><cMotivo>2</cMotivo>` +
		`<xMotivo>Synthetic service test</xMotivo></e101101></infPedReg>` +
		placeholder(cancelRequestID) + `</pedRegEvento>`
	event := `<evento` + fakeNS + `><infEvento Id="` + cancelEventID + `">` +
		`<verAplic>fixture-event</verAplic><ambGer>2</ambGer><nSeqEvento>001</nSeqEvento>` +
		`<dhProc>2026-12-01T10:01:01-03:00</dhProc><nDFSe>2</nDFSe>` + request +
		`</infEvento>` + placeholder(cancelEventID) + `</evento>`
	return cancellationPair{request, event}
}

// Every mutation below is schema-valid. Some change both copies of the
// request to test the link to the source invoice independently of the echo.
func cancellationMismatches(p cancellationPair) map[string]cancellationPair {
	both := func(old, replacement string) cancellationPair {
		return cancellationPair{strings.ReplaceAll(p.request, old, replacement), strings.ReplaceAll(p.event, old, replacement)}
	}
	reply := func(old, replacement string) cancellationPair {
		return cancellationPair{p.request, strings.ReplaceAll(p.event, old, replacement)}
	}
	return map[string]cancellationPair{
		"production":        both("<tpAmb>2", "<tpAmb>1"),
		"issuer":            both("<CNPJAutor>"+fakeIssuer, "<CNPJAutor>ZZTEST00000001"),
		"different invoice": both(fakeKey, fakeKey[:len(fakeKey)-1]+"1"),
		"request code":      both(cancelRequestID, "PRE"+fakeKey+"101103"),
		"request target":    both("#"+cancelRequestID, "#other"),
		"unsigned request":  both(placeholder(cancelRequestID), ""),
		"changed reason":    reply("Synthetic service test", "Different service test"),
		"echo target":       reply("#"+cancelRequestID, "#other"),
		"generator":         reply("<ambGer>2", "<ambGer>3"),
		"sequence":          reply(">001</nSeqEvento>", ">002</nSeqEvento>"),
		"short sequence":    reply(">001</nSeqEvento>", ">1</nSeqEvento>"),
		"representation":    reply("</nDFSe>", "</nDFSe><emitRepres><indRepresentacao>2</indRepresentacao><CNPJ>"+fakeIssuer+"</CNPJ></emitRepres>"),
		"event ID":          reply(cancelEventID, "EVT"+fakeKey+cancelCode+"002"),
		"event target":      reply("#"+cancelEventID, "#other"),
	}
}

func TestCancellationBindings(t *testing.T) {
	if _, ok := inspect([]byte(fixtureNFSe()), fakeKey); !ok {
		t.Fatal("invalid source invoice fixture")
	}
	p := syntheticCancellation()
	if !p.bound() {
		t.Fatal("expected matching synthetic request and event")
	}
	for label, changed := range cancellationMismatches(p) {
		if changed.bound() {
			t.Errorf("accepted inconsistent cancellation: %s", label)
		}
	}
}

type fixtureSignature struct {
	References []struct {
		URI string `xml:"URI,attr"`
	} `xml:"SignedInfo>Reference"`
	Value string `xml:"SignatureValue"`
}

func (s fixtureSignature) references(id string) bool {
	return len(s.References) == 1 && s.References[0].URI == "#"+id && s.Value != ""
}

type fixtureRequest struct {
	XMLName xml.Name `xml:"http://www.sped.fazenda.gov.br/nfse pedRegEvento"`
	Version string   `xml:"versao,attr"`
	Body    string   `xml:",innerxml"`
	Info    struct {
		ID          string    `xml:"Id,attr"`
		Environment string    `xml:"tpAmb"`
		Issuer      string    `xml:"CNPJAutor"`
		Key         string    `xml:"chNFSe"`
		Direct      *struct{} `xml:"e101101"`
	} `xml:"infPedReg"`
	Signature fixtureSignature `xml:"http://www.w3.org/2000/09/xmldsig# Signature"`
}

// Compare the profile-specific facts that XSD cannot establish. Only the
// two fixed synthetic documents and their test mutations reach this method.
// Keep untrusted XML and signature verification outside this projection.
func (p cancellationPair) bound() bool {
	var request fixtureRequest
	var event struct {
		XMLName xml.Name `xml:"http://www.sped.fazenda.gov.br/nfse evento"`
		Version string   `xml:"versao,attr"`
		Info    struct {
			ID             string         `xml:"Id,attr"`
			Generator      string         `xml:"ambGer"`
			Sequence       string         `xml:"nSeqEvento"`
			Representative *struct{}      `xml:"emitRepres"`
			Echo           fixtureRequest `xml:"pedRegEvento"`
		} `xml:"infEvento"`
		Signature fixtureSignature `xml:"http://www.w3.org/2000/09/xmldsig# Signature"`
	}
	if xml.Unmarshal([]byte(p.request), &request) != nil || xml.Unmarshal([]byte(p.event), &event) != nil {
		return false
	}
	r, e := request.Info, event.Info
	return request.Version == "1.02" && r.Environment == "2" && r.Issuer == fakeIssuer && r.Key == fakeKey &&
		r.Direct != nil && r.ID == "PRE"+r.Key+cancelCode && request.Signature.references(r.ID) &&
		event.Version == request.Version && e.Generator == "2" && e.Sequence == "001" && e.Representative == nil &&
		e.ID == "EVT"+r.Key+cancelCode+e.Sequence && event.Signature.references(e.ID) &&
		e.Echo.Version == request.Version && e.Echo.Body == request.Body
}

func TestOfficialRestrictedCancellationXSD(t *testing.T) {
	dir := restrictedSchemas(t)
	p := syntheticCancellation()
	checkRestrictedXSD(t, dir, "pedRegEvento", p.request, true)
	checkRestrictedXSD(t, dir, "evento", p.event, true)
	for _, reason := range []string{strings.Repeat("x", 15), strings.Repeat("é", 255)} {
		checkRestrictedXSD(t, dir, "pedRegEvento", strings.Replace(p.request, "Synthetic service test", reason, 1), true)
	}
	for label, changed := range cancellationMismatches(p) {
		t.Run(label, func(t *testing.T) {
			if changed.request != p.request {
				checkRestrictedXSD(t, dir, "pedRegEvento", changed.request, true)
			}
			checkRestrictedXSD(t, dir, "evento", changed.event, true)
		})
	}
	type edit struct{ from, to string }
	reject := func(kind, fixture string, cases map[string]edit) {
		for label, change := range cases {
			t.Run(kind+"/"+label, func(t *testing.T) {
				checkRestrictedXSD(t, dir, kind, strings.Replace(fixture, change.from, change.to, 1), false)
			})
		}
	}
	reject("pedRegEvento", p.request, map[string]edit{
		"old layout":        {`versao="1.02"`, `versao="1.01"`},
		"sequence in PRE":   {cancelRequestID, cancelRequestID + "001"},
		"missing offset":    {"-03:00", "Z"},
		"two authors":       {"</CNPJAutor>", "</CNPJAutor><CPFAutor>00000000000</CPFAutor>"},
		"wrong description": {"Cancelamento de NFS-e", "Synthetic description"},
		"unknown code":      {">2</cMotivo>", ">3</cMotivo>"},
		"short reason":      {"Synthetic service test", strings.Repeat("x", 14)},
		"long reason":       {"Synthetic service test", strings.Repeat("x", 256)},
	})
	reject("evento", p.event, map[string]edit{
		"old layout":        {`versao="1.02"`, `versao="1.01"`},
		"missing sequence":  {cancelEventID, "EVT" + fakeKey + cancelCode},
		"long sequence":     {">001</nSeqEvento>", ">0001</nSeqEvento>"},
		"long number":       {">2</nDFSe>", ">12345678901234</nDFSe>"},
		"missing request":   {p.request, ""},
		"missing signature": {placeholder(cancelEventID), ""},
		"unexpected status": {"</infEvento>", "<cStat>100</cStat></infEvento>"},
	})
}

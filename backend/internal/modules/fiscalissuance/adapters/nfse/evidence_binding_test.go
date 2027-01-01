package nfse

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
)

// B-BR-FIS-035. A stored match must embed the original signed DPS with
// the original proof, even when another valid declaration has the same ID.
func TestValidEvidenceBindsSignedDPS(t *testing.T) {
	s := exampleDPS()
	key := localKey(t)
	der := signingDER(t, key, s.ProviderCNPJ, s.IssuedAt)
	sign := func() []byte {
		t.Helper()
		signed, err := SignDPS(t.Context(), s, key, der, func() time.Time { return s.IssuedAt }, permitExample)
		if err != nil {
			t.Fatal("synthetic signing failed")
		}
		return signed.Bytes()
	}
	signed := sign()
	access, xml := syntheticResponse(s, signed)
	if !ValidEvidence(signed, dispatch.Matched, []byte(xml)) {
		t.Fatal("rejected matching authority fixture")
	}
	s.Description = "Another synthetic service"
	other := sign()
	otherKey, otherXML := syntheticResponse(s, other)
	if access != otherKey || bytes.Equal(signed, other) || !ValidEvidence(other, dispatch.Matched, []byte(otherXML)) ||
		ValidEvidence(signed, dispatch.Matched, []byte(otherXML)) || ValidEvidence(other, dispatch.Matched, []byte(xml)) {
		t.Fatal("evidence was not bound to the exact signed input")
	}
	for name, change := range map[string][2]string{
		"amount":            {"<vServ>123.45</vServ>", "<vServ>123.46</vServ>"},
		"proof":             {"<SignatureValue>", "<SignatureValue>AA=="},
		"environment":       {"<ambGer>2", "<ambGer>1"},
		"issuer":            {"<emit><CNPJ>" + s.ProviderCNPJ, "<emit><CNPJ>" + fakeIssuer},
		"status":            {"<cStat>100", "<cStat>101"},
		"number":            {"<nNFSe>1", "<nNFSe>2"},
		"target":            {"#NFS" + access, "#NFS" + fakeKey},
		"missing reference": {placeholder("NFS" + access), ""},
		"namespace":         {"<infNFSe ", `<infNFSe xmlns="urn:other" `},
		"namespace alias":   {"<infNFSe Id=", `<infNFSe xmlns:x="urn:other" x:Id=`},
		"duplicate id":      {"<infNFSe ", `<infNFSe Id="NFS` + fakeKey + `" `},
		"ambiguous id":      {"<infNFSe ", `<infNFSe id="NFS` + fakeKey + `" `},
		"extra container":   {"<infNFSe ", `<other/><infNFSe `},
		"missing prefix":    {`<infNFSe Id="NFS`, `<infNFSe Id="`},
		"duplicate DPS":     {"</infNFSe>", string(signed) + "</infNFSe>"},
	} {
		edited := strings.Replace(xml, change[0], change[1], 1)
		if edited == xml || ValidEvidence(signed, dispatch.Matched, []byte(edited)) {
			t.Error("failed control", name)
		}
	}
	for _, bad := range []string{fakeKey, access[:49], access[:49] + "A", strings.ToLower(access)} {
		if ValidEvidence(signed, dispatch.Matched, []byte(strings.ReplaceAll(xml, access, bad))) {
			t.Fatal("accepted mismatched or malformed key")
		}
	}
	for _, bad := range [][]byte{nil, []byte("invalid"), append([]byte(" "), signed...), make([]byte, maxXML+1)} {
		if ValidEvidence(bad, dispatch.Matched, []byte(xml)) {
			t.Fatal("accepted invalid signed input")
		}
	}
}

// This is the minimum routing projection for a private workflow test.
// XSD and signature verification belong to the original exchange.
func TestValidEvidenceSyntheticRoutingProjection(t *testing.T) {
	raw := fmt.Sprintf(`<?xml version="1.0"?>
<NFSe%s>
<infNFSe Id="NFS%s"><nNFSe>1</nNFSe><ambGer>2</ambGer><tpEmis>1</tpEmis><cStat>100</cStat>`+
		`<emit><CNPJ>%s</CNPJ></emit>%s</infNFSe><Signature xmlns="%s"><SignedInfo>`+
		`<Reference URI="#NFS%s"/></SignedInfo><SignatureValue>AA==</SignatureValue></Signature></NFSe>`,
		fakeNS, fakeKey, fakeIssuer, fixtureDPS(), signatureNS, fakeKey)
	signed := []byte(fixtureDPS())
	explicit := strings.Replace(raw, "<infNFSe ", `<infNFSe xmlns="`+namespace+`" `, 1)
	if !ValidEvidence(signed, dispatch.Matched, []byte(raw)) || !ValidEvidence(signed, dispatch.Matched, []byte(explicit)) {
		t.Fatal("synthetic worker envelope rejected")
	}
	for _, bad := range []string{
		"<", "<NFSe" + fakeNS + ">", raw[:len(raw)-1],
		"<!DOCTYPE NFSe>" + fixtureNFSe(),
		strings.Replace(raw, "<?xml", "<?other", 1),
		strings.Replace(raw, "<NFSe ", "<Other ", 1),
		strings.Replace(raw, "<infNFSe ", "unexpected<infNFSe ", 1),
	} {
		if ValidEvidence(signed, dispatch.Matched, []byte(bad)) {
			t.Fatal("ambiguous or incomplete authority envelope")
		}
	}
}

func TestValidEvidenceCanonicalRejection(t *testing.T) {
	signed := []byte(fixtureDPS())
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.FixedZone("MT", -4*3600))
	valid := rejectionEvidence(&Rejection{Codes: []string{"E0714"}, ProcessedAt: at})
	if string(valid) != `{"codes":["E0714"],"processed_at":"2026-12-01T10:00:00-04:00"}` || !ValidEvidence(signed, dispatch.Rejected, valid) {
		t.Fatal("reviewed submission refusal rejected")
	}
	batch := rejectionEvidence(&Rejection{Codes: []string{"E0714", "E1235"}, ProcessedAt: at.UTC().Add(time.Millisecond)})
	if !ValidEvidence(signed, dispatch.Rejected, batch) {
		t.Fatal("multi-code refusal lost")
	}
	for _, raw := range []string{
		"", "null", "{}", "[]", string(valid) + " ", string(valid) + string(valid),
		`{"processed_at":"2026-12-01T10:00:00-04:00","codes":["E0714"]}`,
		strings.Replace(string(valid), `"codes"`, `"codes":["E0714"],"codes"`, 1),
		strings.Replace(string(valid), `"processed_at"`, `"detail":"test","processed_at"`, 1),
		strings.Replace(string(valid), "processed_at", "processedAt", 1),
		strings.Replace(string(valid), "E0714", "E0014", 1),
		strings.Replace(string(valid), "E0714", "E9999", 1),
		strings.Replace(string(valid), `["E0714"]`, "null", 1),
		strings.Replace(string(valid), "2026-12-01T10:00:00-04:00", "0001-01-01T00:00:00Z", 1),
	} {
		if ValidEvidence(signed, dispatch.Rejected, []byte(raw)) {
			t.Fatal("accepted noncanonical or unreviewed refusal")
		}
	}
	matched := []byte(fixtureNFSe())
	for _, state := range []dispatch.State{"", dispatch.Reserved, dispatch.Signing, dispatch.Signed, dispatch.Sending, dispatch.Checking, dispatch.Uncertain, dispatch.Review} {
		if ValidEvidence(signed, state, valid) || ValidEvidence(signed, state, matched) {
			t.Fatal("state without terminal evidence accepted")
		}
	}
	if ValidEvidence(signed, dispatch.Rejected, matched) || ValidEvidence(signed, dispatch.Matched, valid) ||
		ValidEvidence(nil, dispatch.Rejected, valid) || ValidEvidence(signed, dispatch.Matched, append(matched, bytes.Repeat([]byte(" "), maxXML)...)) ||
		ValidEvidence(signed, dispatch.Rejected, make([]byte, maxXML+1)) {
		t.Fatal("accepted missing, oversized or confused evidence")
	}
}

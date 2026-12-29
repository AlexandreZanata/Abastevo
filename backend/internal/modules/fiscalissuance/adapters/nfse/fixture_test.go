package nfse

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"testing"
)

// These identifiers deliberately do not identify taxpayers. The placeholder
// signatures exercise XSD structure only. No private or trusted keys involved.
const (
	fakeIssuer = "ZZTEST00000000"
	fakeID     = "DPS00000002" + fakeIssuer + "00001000000000000001"
	fakeKey    = "000000022" + fakeIssuer + "0000000000001261200001TEST0"
	fakeTime   = "2026-12-01T10:00:00-03:00"
	fakeNS     = ` xmlns="http://www.sped.fazenda.gov.br/nfse" versao="1.02"`
)

func placeholder(target string) string {
	return `<Signature xmlns="http://www.w3.org/2000/09/xmldsig#"><SignedInfo>` +
		`<CanonicalizationMethod Algorithm="urn:test"/><SignatureMethod Algorithm="urn:test"/>` +
		`<Reference URI="#` + target + `"><DigestMethod Algorithm="urn:test"/><DigestValue>AA==</DigestValue>` +
		`</Reference></SignedInfo><SignatureValue>AA==</SignatureValue></Signature>`
}

func fixtureDPS() string {
	return `<DPS` + fakeNS + `><infDPS Id="` + fakeID + `"><tpAmb>2</tpAmb><dhEmi>` + fakeTime + `</dhEmi>` +
		`<verAplic>fixture</verAplic><serie>1</serie><nDPS>1</nDPS><dCompet>2026-12-01</dCompet>` +
		`<tpEmit>1</tpEmit><finNFSe>0</finNFSe><cLocEmi>0000000</cLocEmi>` +
		`<prest><CNPJ>` + fakeIssuer + `</CNPJ><regTrib><opSimpNac>1</opSimpNac><regEspTrib>0</regEspTrib></regTrib></prest>` +
		`<indDest>0</indDest><serv><locPrest><cLocPrestacao>0000000</cLocPrestacao></locPrest>` +
		`<cServ><cTribNac>000000</cTribNac><xDescServ>Synthetic test</xDescServ></cServ></serv>` +
		`<valores><vServPrest><vServ>1.00</vServ></vServPrest></valores></infDPS>` + placeholder(fakeID) + `</DPS>`
}

func fixtureNFSe() string {
	return `<NFSe` + fakeNS + `><infNFSe Id="NFS` + fakeKey + `">` +
		`<xLocEmi>Test</xLocEmi><xLocPrestacao>Test</xLocPrestacao><nNFSe>1</nNFSe>` +
		`<xTribNac>Test</xTribNac><verAplic>fixture</verAplic><ambGer>2</ambGer><tpEmis>1</tpEmis>` +
		`<cStat>100</cStat><dhProc>` + fakeTime + `</dhProc><nDFSe>1</nDFSe>` +
		`<emit><CNPJ>` + fakeIssuer + `</CNPJ><xNome>Test</xNome><enderNac><xLgr>Test</xLgr>` +
		`<nro>0</nro><xBairro>Test</xBairro><cMun>0000000</cMun><UF>SP</UF><CEP>00000000</CEP>` +
		`</enderNac></emit><valores><vLiq>1.00</vLiq></valores>` + fixtureDPS() + `</infNFSe>` +
		placeholder("NFS"+fakeKey) + `</NFSe>`
}

func packed(t *testing.T, xml string) string {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := z.Write([]byte(xml)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func envelope(t *testing.T, fields map[string]any) string {
	t.Helper()
	fields["tipoAmbiente"] = 2
	fields["versaoAplicativo"] = "test"
	fields["dataHoraProcessamento"] = fakeTime
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func success(t *testing.T, post bool) string {
	t.Helper()
	fields := map[string]any{"chaveAcesso": fakeKey, "nfseXmlGZipB64": packed(t, fixtureNFSe())}
	if post {
		fields["idDps"] = fakeID
	}
	return envelope(t, fields)
}

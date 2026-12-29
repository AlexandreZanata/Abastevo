package nfe

import (
	"bytes"
	"encoding/xml"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

func syntheticGoods(model string) goods.Snapshot {
	s := goods.Snapshot{
		Scenario: "SIMPLES_RESALE_CASH_2026", Model: model, Series: 1, Number: 7, NumericCode: "48261537",
		IssuedAt:   time.Date(2026, 12, 22, 11, 0, 0, 0, time.FixedZone("MT", -4*3600)),
		IssuerName: "Teste & Cia", IssuerCNPJ: "ZZTEST00000101", IssuerIE: "000000001",
		IssuerAddress: goods.Address{Street: "Rua <A>", Number: "01", District: "Teste", PostalCode: "78890000"},
		SKU:           "MESA-01", Unit: "UN", QuantityMilli: 2500, AmountCentavos: 12345,
		Profile: product.Profile{Description: "Mesa <A> & sintética", NCM: "94033000", Origin: "0", GTIN: "SEM GTIN"},
	}
	if model == "55" {
		s.BuyerCNPJ = "ZZBUYER0000140"
		s.BuyerAddress = goods.Address{Street: "Rua B", Number: "02", District: "Teste B", PostalCode: "78890001"}
	}
	return s
}

func TestPrepareGoods(t *testing.T) {
	for _, tc := range []struct{ model, key, printType, description string }{
		{"55", "512612ZZTEST00000101550010000000071482615377", "1", "Mesa <A> & sintética"},
		{"65", "512612ZZTEST00000101650010000000071482615370", "4", "NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"},
	} {
		t.Run(tc.model, func(t *testing.T) {
			s := syntheticGoods(tc.model)
			raw, err := PrepareGoods(s)
			if err != nil || !bytes.HasPrefix(raw, []byte(`<NFe xmlns="http://www.portalfiscal.inf.br/nfe"><infNFe versao="4.00" Id="NFe`+tc.key+`">`)) {
				t.Fatal("unexpected restricted goods envelope")
			}
			second, err := PrepareGoods(s)
			if err != nil || !bytes.Equal(raw, second) {
				t.Fatal("the same snapshot must produce identical bytes")
			}
			var doc struct {
				Name         string   `xml:"infNFe>emit>xNome"`
				Street       string   `xml:"infNFe>emit>enderEmit>xLgr"`
				Descriptions []string `xml:"infNFe>det>prod>xProd"`
			}
			if xml.Unmarshal(raw, &doc) != nil || doc.Name != s.IssuerName || doc.Street != s.IssuerAddress.Street ||
				len(doc.Descriptions) != 1 || doc.Descriptions[0] != tc.description {
				t.Fatal("escaped issuer or model-specific item changed")
			}
			body := string(raw)
			for _, fragment := range []string{
				"<cUF>51</cUF><cNF>48261537</cNF>", "<mod>" + tc.model + "</mod><serie>1</serie><nNF>7</nNF>",
				"<dhEmi>2026-12-22T11:00:00-04:00</dhEmi><tpNF>1</tpNF><idDest>1</idDest><cMunFG>5107925</cMunFG>",
				"<tpImp>" + tc.printType + "</tpImp><tpEmis>1</tpEmis><cDV>" + tc.key[43:] + "</cDV><tpAmb>2</tpAmb>",
				"<finNFe>1</finNFe><indFinal>1</indFinal><indPres>1</indPres><indIntermed>0</indIntermed>",
				"<emit><CNPJ>ZZTEST00000101</CNPJ>", "<IE>000000001</IE><CRT>1</CRT>",
				`<det nItem="1"><prod><cProd>MESA-01</cProd><cEAN>SEM GTIN</cEAN>`,
				"<NCM>94033000</NCM><CFOP>5102</CFOP>",
				"<uCom>UN</uCom><qCom>2.500</qCom><vUnCom>49.3800000000</vUnCom><vProd>123.45</vProd>",
				"<cEANTrib>SEM GTIN</cEANTrib><uTrib>UN</uTrib><qTrib>2.500</qTrib><vUnTrib>49.3800000000</vUnTrib><indTot>1</indTot>",
				"<ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102>",
				"<PISOutr><CST>49</CST><vBC>0.00</vBC><pPIS>0.00</pPIS><vPIS>0.00</vPIS>",
				"<COFINSOutr><CST>49</CST><vBC>0.00</vBC><pCOFINS>0.00</pCOFINS><vCOFINS>0.00</vCOFINS>",
				"<vNF>123.45</vNF></ICMSTot>", "<transp><modFrete>9</modFrete></transp>",
				"<pag><detPag><indPag>0</indPag><tPag>01</tPag><vPag>123.45</vPag></detPag></pag></infNFe></NFe>",
			} {
				if strings.Count(body, fragment) != 1 {
					t.Fatalf("missing or repeated synthetic field %s", strings.Split(fragment, ">")[0])
				}
			}
			for _, forbidden := range []string{"Signature", "infNFeSupl", "qrCode", "urlChave", "cMunFGIBS", "IBSCBS", "CEST", "<card>", "<vTroco>"} {
				if strings.Contains(body, forbidden) {
					t.Errorf("unexpected %s in unsigned rehearsal", forbidden)
				}
			}
			if strings.Count(body, "<vProd>123.45</vProd>") != 2 || strings.Count(body, "<det ") != 1 {
				t.Fatal("expected a single item and matching total")
			}
			if tc.model == "55" {
				if !strings.Contains(body, "<dest><CNPJ>ZZBUYER0000140</CNPJ><xNome>NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL</xNome>") ||
					!strings.Contains(body, "<enderDest><xLgr>Rua B</xLgr><nro>02</nro><xBairro>Teste B</xBairro>") ||
					!strings.Contains(body, "</enderDest><indIEDest>9</indIEDest></dest>") {
					t.Fatal("model 55 requires identified non-taxpayer and address")
				}
			} else if strings.Contains(body, "<dest>") || strings.Contains(body, "Mesa") {
				t.Fatal("model 65 must omit the recipient and replace the first item label")
			}
		})
	}
}

func TestPrepareGoodsWithQR(t *testing.T) {
	s := syntheticGoods("65")
	for _, number := range []int{7, 8, 999999999} {
		s.Number = number
		plain, err := PrepareGoods(s)
		if err != nil {
			t.Fatal("base preview")
		}
		key := s.AccessKey()
		if !bytes.Contains(plain, []byte(` Id="NFe`+key+`"`)) {
			t.Fatal("wrong access key")
		}
		want := strings.TrimSuffix(string(plain), "</NFe>") +
			"<infNFeSupl><qrCode>https://example.invalid/qr?p=" + key +
			"|3|2</qrCode><urlChave>https://example.invalid/consulta</urlChave></infNFeSupl></NFe>"
		raw, err := PrepareGoodsWithQR(s)
		if err != nil || string(raw) != want {
			t.Fatal("unexpected restricted online supplement")
		}
	}
	s.NumericCode = "4826153&"
	for _, invalid := range []goods.Snapshot{syntheticGoods("55"), syntheticGoods("57"), s} {
		if raw, err := PrepareGoodsWithQR(invalid); err != ErrInvalid || raw != nil {
			t.Fatal("supplement issued for an invalid snapshot or model")
		}
	}
}

func TestPrepareGoodsPrecisionAndGTIN(t *testing.T) {
	s := syntheticGoods("55")
	s.QuantityMilli, s.AmountCentavos, s.Profile.GTIN = 3000, 100, "00203043"
	data, err := PrepareGoods(s)
	if err != nil || bytes.Count(data, []byte(">0.3333333333<")) != 2 ||
		bytes.Count(data, []byte(">3.000<")) != 2 || bytes.Count(data, []byte(">00203043<")) != 2 ||
		!bytes.Contains(data, []byte("<vNF>1.00</vNF>")) {
		t.Fatal("unit price, quantity, sales amount or GTIN changed")
	}
}

func TestPrepareGoodsRejectsInvalidSnapshots(t *testing.T) {
	for _, change := range []func(*goods.Snapshot){
		func(s *goods.Snapshot) { s.Scenario = "" },
		func(s *goods.Snapshot) { s.Model = "65" }, // carries a buyer
		func(s *goods.Snapshot) { s.Model = "57" },
		func(s *goods.Snapshot) { s.Profile.NCM = "00000000" },
		func(s *goods.Snapshot) { s.Profile.CEST = "0123456" },
		func(s *goods.Snapshot) { s.IssuerName = "bad\nname" },
		func(s *goods.Snapshot) { s.QuantityMilli = 0 },
		func(s *goods.Snapshot) { s.AmountCentavos = -1 },
		func(s *goods.Snapshot) { s.BuyerCNPJ = s.IssuerCNPJ },
		func(s *goods.Snapshot) { s.IssuedAt = s.IssuedAt.UTC() },
	} {
		s := syntheticGoods("55")
		change(&s)
		if raw, err := PrepareGoods(s); err != ErrInvalid || raw != nil {
			t.Fatal("invalid snapshot returned data or a non-generic error")
		}
	}
}

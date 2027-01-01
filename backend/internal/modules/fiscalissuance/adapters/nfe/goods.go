package nfe

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strconv"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
)

const testRecipient = "NF-E EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"

// PrepareGoods renders sensitive, unsigned 4.00 review bytes (B-BR-FIS-031).
// No protocol, signature, QR code, reservation or transmission is involved.
// The caller checks authority, source revisions, date and NCM membership.
func PrepareGoods(s goods.Snapshot) ([]byte, error) {
	return prepareGoods(s, false)
}

// PrepareGoodsWithQR adds the inert online v3 example to a restricted
// model 65 preview (B-BR-FIS-048). Neither address is configurable.
func PrepareGoodsWithQR(s goods.Snapshot) ([]byte, error) {
	if s.Model != "65" {
		return nil, ErrInvalid
	}
	return prepareGoods(s, true)
}

func prepareGoods(s goods.Snapshot, includeQR bool) ([]byte, error) {
	if !s.Valid() {
		return nil, ErrInvalid
	}
	key := s.AccessKey()
	if !keyPattern.MatchString(key) || !digitMatches(key) {
		return nil, ErrInvalid
	}
	amount := fmt.Sprintf("%d.%02d", s.AmountCentavos/100, s.AmountCentavos%100)
	var b goodsXML
	b.Grow(2700)
	b.head(s, key, "1")
	b.item(s, amount)
	b.totals(amount)
	b.close(key, includeQR)
	return b.Bytes(), nil
}

// goodsXML writes the parts shared by the document with one item, whose
// bytes are frozen, and by the later layouts.
type goodsXML struct{ bytes.Buffer }

// head writes the identification and both parties.
func (b *goodsXML) head(s goods.Snapshot, key, regime string) {
	b.WriteString(`<NFe xmlns="` + nfeNS + `"><infNFe versao="4.00" Id="NFe` + key + `">`)
	b.identification(s, key[43:])
	b.WriteString("<emit>")
	b.field("CNPJ", s.IssuerCNPJ)
	b.field("xNome", s.IssuerName)
	b.address("enderEmit", s.IssuerAddress)
	b.field("IE", s.IssuerIE)
	b.field("CRT", regime)
	b.WriteString("</emit>")
	if s.Model == "55" {
		b.WriteString("<dest>")
		b.field("CNPJ", s.BuyerCNPJ)
		b.field("xNome", testRecipient)
		b.address("enderDest", s.BuyerAddress)
		b.WriteString("<indIEDest>9</indIEDest></dest>")
	} else if s.BuyerCPF != "" || s.BuyerCNPJ != "" {
		// MT needs the document alone (B-BR-FIS-101). MOC E04-20 fixes the
		// name in homologation and E05-20 keeps the address for delivery.
		b.WriteString("<dest>")
		if s.BuyerCPF != "" {
			b.field("CPF", s.BuyerCPF)
		} else {
			b.field("CNPJ", s.BuyerCNPJ)
		}
		b.field("xNome", testRecipient)
		b.WriteString("<indIEDest>9</indIEDest></dest>")
	}
}

func (b *goodsXML) close(key string, includeQR bool) {
	b.WriteString("</infNFe>")
	if includeQR {
		// A sibling of the XMLDSig target. Bind both inert URLs to this
		// serializer and reuse only the validated key in the query.
		b.WriteString("<infNFeSupl>")
		b.field("qrCode", "https://example.invalid/qr?p="+key+"|3|2")
		b.field("urlChave", "https://example.invalid/consulta")
		b.WriteString("</infNFeSupl>")
	}
	b.WriteString("</NFe>")
}

// Tags are fixed by this adapter. Untrusted strings only enter text nodes.
func (b *goodsXML) field(tag, value string) {
	b.WriteString("<" + tag + ">")
	_ = xml.EscapeText(&b.Buffer, []byte(value)) // bytes.Buffer writes cannot fail.
	b.WriteString("</" + tag + ">")
}

func (b *goodsXML) identification(s goods.Snapshot, digit string) {
	printType := "1"
	if s.Model == "65" {
		printType = "4"
	}
	b.WriteString("<ide><cUF>51</cUF>")
	b.field("cNF", s.NumericCode)
	b.field("natOp", "VENDA DE MERCADORIA")
	b.field("mod", s.Model)
	b.field("serie", strconv.Itoa(s.Series))
	b.field("nNF", strconv.Itoa(s.Number))
	b.field("dhEmi", s.IssuedAt.Format(time.RFC3339))
	b.WriteString("<tpNF>1</tpNF><idDest>1</idDest><cMunFG>5107925</cMunFG>")
	b.field("tpImp", printType)
	b.field("tpEmis", "1")
	b.field("cDV", digit)
	b.WriteString("<tpAmb>2</tpAmb><finNFe>1</finNFe><indFinal>1</indFinal><indPres>1</indPres>" +
		"<indIntermed>0</indIntermed><procEmi>0</procEmi><verProc>AbastevoBeta1</verProc></ide>")
}

func (b *goodsXML) address(tag string, a goods.Address) {
	b.WriteString("<" + tag + ">")
	b.field("xLgr", a.Street)
	b.field("nro", a.Number)
	b.field("xBairro", a.District)
	b.WriteString("<cMun>5107925</cMun><xMun>SORRISO</xMun><UF>MT</UF>")
	b.field("CEP", a.PostalCode)
	b.WriteString("<cPais>1058</cPais><xPais>BRASIL</xPais></" + tag + ">")
}

func (b *goodsXML) item(s goods.Snapshot, amount string) {
	b.product(1, s, amount, "", "")
	b.simples()
	b.WriteString("</imposto></det>")
}

// product opens one item up to its tax group. An empty share omits the
// optional element, which cannot carry a zero.
func (b *goodsXML) product(n int, s goods.Snapshot, amount, freight, discount string) {
	description := s.Profile.Description
	if s.Model == "65" && n == 1 {
		description = "NOTA FISCAL EMITIDA EM AMBIENTE DE HOMOLOGACAO - SEM VALOR FISCAL"
	}
	quantity := fmt.Sprintf("%d.%03d", s.QuantityMilli/1000, s.QuantityMilli%1000)
	price := s.UnitPrice()
	b.WriteString(`<det nItem="` + strconv.Itoa(n) + `"><prod>`)
	b.field("cProd", s.SKU)
	b.field("cEAN", s.Profile.GTIN)
	b.field("xProd", description)
	b.field("NCM", s.Profile.NCM)
	b.field("CFOP", "5102")
	b.field("uCom", s.Unit)
	b.field("qCom", quantity)
	b.field("vUnCom", price)
	b.field("vProd", amount)
	b.field("cEANTrib", s.Profile.GTIN)
	b.field("uTrib", s.Unit)
	b.field("qTrib", quantity)
	b.field("vUnTrib", price)
	if freight != "" {
		b.field("vFrete", freight)
	}
	if discount != "" {
		b.field("vDesc", discount)
	}
	b.WriteString("<indTot>1</indTot></prod><imposto>")
}

// simples writes the reviewed Simples resale groups without any amount.
func (b *goodsXML) simples() {
	b.WriteString("<ICMS><ICMSSN102><orig>0</orig><CSOSN>102</CSOSN></ICMSSN102></ICMS>" +
		"<PIS><PISOutr><CST>49</CST><vBC>0.00</vBC><pPIS>0.00</pPIS><vPIS>0.00</vPIS></PISOutr></PIS>" +
		"<COFINS><COFINSOutr><CST>49</CST><vBC>0.00</vBC><pCOFINS>0.00</pCOFINS><vCOFINS>0.00</vCOFINS></COFINSOutr></COFINS>")
}

func (b *goodsXML) totals(amount string) {
	b.sums(amount, "0.00", "0.00", amount)
	b.WriteString("</total><transp><modFrete>9</modFrete></transp>" +
		"<pag><detPag><indPag>0</indPag><tPag>01</tPag>")
	b.field("vPag", amount)
	b.WriteString("</detPag></pag>")
}

// sums opens the totals. No layout here has legacy tax amounts.
func (b *goodsXML) sums(products, freight, discount, document string) {
	b.WriteString("<total><ICMSTot><vBC>0.00</vBC><vICMS>0.00</vICMS><vICMSDeson>0.00</vICMSDeson>" +
		"<vFCP>0.00</vFCP><vBCST>0.00</vBCST><vST>0.00</vST><vFCPST>0.00</vFCPST><vFCPSTRet>0.00</vFCPSTRet>")
	b.field("vProd", products)
	b.field("vFrete", freight)
	b.WriteString("<vSeg>0.00</vSeg>")
	b.field("vDesc", discount)
	b.WriteString("<vII>0.00</vII><vIPI>0.00</vIPI><vIPIDevol>0.00</vIPIDevol><vPIS>0.00</vPIS><vCOFINS>0.00</vCOFINS><vOutro>0.00</vOutro>")
	b.field("vNF", document)
	b.WriteString("</ICMSTot>")
}

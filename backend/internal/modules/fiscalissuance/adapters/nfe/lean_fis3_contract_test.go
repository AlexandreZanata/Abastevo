package nfe

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/xml"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/tax"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanWritten reads the groups back from the bytes.
type leanWritten struct {
	Regime string `xml:"infNFe>emit>CRT"`
	Items  []struct {
		CSOSN  string `xml:"ICMS>ICMSSN102>CSOSN"`
		ICMS   string `xml:"ICMS>ICMS40>CST"`
		PIS    string `xml:"PIS>PISOutr>CST"`
		VPIS   string `xml:"PIS>PISOutr>vPIS"`
		COFINS string `xml:"COFINS>COFINSOutr>CST"`
		VCOF   string `xml:"COFINS>COFINSOutr>vCOFINS"`
		PISNT  string `xml:"PIS>PISNT>CST"`
		COFNT  string `xml:"COFINS>COFINSNT>CST"`
		Taxes  *struct {
			CST   string `xml:"CST"`
			Class string `xml:"cClassTrib"`
			Base  string `xml:"gIBSCBS>vBC"`
			PUF   string `xml:"gIBSCBS>gIBSUF>pIBSUF"`
			VUF   string `xml:"gIBSCBS>gIBSUF>vIBSUF"`
			PMun  string `xml:"gIBSCBS>gIBSMun>pIBSMun"`
			VMun  string `xml:"gIBSCBS>gIBSMun>vIBSMun"`
			VIBS  string `xml:"gIBSCBS>vIBS"`
			PCBS  string `xml:"gIBSCBS>gCBS>pCBS"`
			VCBS  string `xml:"gIBSCBS>gCBS>vCBS"`
		} `xml:"IBSCBS"`
	} `xml:"infNFe>det>imposto"`
	Total string `xml:"infNFe>total>ICMSTot>vNF"`
	Taxes *struct {
		Base string `xml:"vBCIBSCBS"`
		VUF  string `xml:"gIBS>gIBSUF>vIBSUF"`
		VMun string `xml:"gIBS>gIBSMun>vIBSMun"`
		VIBS string `xml:"gIBS>vIBS"`
		VCBS string `xml:"gCBS>vCBS"`
	} `xml:"infNFe>total>IBSCBSTot"`
	Payments []struct {
		Method      string `xml:"tPag"`
		Integration string `xml:"card>tpIntegra"`
		Acquirer    string `xml:"card>CNPJ"`
		Brand       string `xml:"card>tBand"`
		Approval    string `xml:"card>cAut"`
	} `xml:"infNFe>pag>detPag"`
}

func leanRead(t *testing.T, d goods.Document) (w leanWritten) {
	t.Helper()
	raw, err := PrepareDocument(d)
	if err != nil || xml.Unmarshal(raw, &w) != nil {
		t.Fatal("document not written", err)
	}
	return w
}

func TestLeanContractPaymentGroups(t *testing.T) {
	leancontract.Replay(t, "fis3/payment-groups", func(methods []string) (list [][5]string) {
		d := syntheticDocument("55")
		d.Items, d.DiscountCentavos, d.FreightCentavos, d.Payments = d.Items[:1], 0, 0, nil
		d.Items[0].AmountCentavos = int64(len(methods)) * 100
		for _, m := range methods {
			d.Payments = append(d.Payments, goods.Payment{Method: goods.Method(m), AmountCentavos: 100})
		}
		for _, p := range leanRead(t, d).Payments {
			list = append(list, [5]string{p.Method, p.Integration, p.Acquirer, p.Brand, p.Approval})
		}
		return list
	})
}

func TestLeanContractTaxPercent(t *testing.T) {
	leancontract.Replay(t, "fis3/tax-percent", func(rates []int64) (list []string) {
		for _, r := range rates {
			text, exact := percent(tax.Rate(r))
			if !exact {
				text = ""
			}
			list = append(list, text)
		}
		return list
	})
}

func TestLeanContractTaxGroups(t *testing.T) {
	type out struct {
		Lines [][]string `json:"lines"`
		Total []string   `json:"total"`
	}
	leancontract.Replay(t, "fis3/tax-groups", func(c struct {
		Layout            string
		Amounts           []int64
		Discount, Freight int64
		CBS               int64
	}) out {
		s := syntheticGoods("55")
		s.SKU, s.Unit, s.QuantityMilli, s.AmountCentavos, s.Profile = "", "", 0, 0, product.Profile{}
		s.IssuedAt = time.Date(2026, 12, 31, 12, 0, 0, 0, s.IssuedAt.Location())
		d := goods.Document{Layout: goods.Layout(c.Layout), Head: s, DiscountCentavos: c.Discount, FreightCentavos: c.Freight}
		var classes []goods.Classification
		paid := c.Freight - c.Discount
		for _, v := range c.Amounts {
			d.Items = append(d.Items, goods.Item{SKU: "ITEM-0", Unit: "UN", QuantityMilli: 1000, AmountCentavos: v,
				Profile: product.Profile{Description: "Mesa", Origin: "0", GTIN: "SEM GTIN", NCM: "94033000"}})
			classes = append(classes, goods.Classification{CST: "000", Class: "000001"})
			paid += v
		}
		d.Payments = []goods.Payment{{Method: goods.Pix, AmountCentavos: paid}}
		if d.Layout == goods.ItemsAssessedV1 {
			e := tax.Evidence{Act: "Synthetic act 1", Synthetic: true}
			year := tax.Period{From: "2026-01-01", Until: "2026-12-31"}
			table, err := tax.NewRehearsalTable(tax.Rows{
				Rates: []tax.RateRow{{Tax: tax.CBS, Jurisdiction: "BR", Period: year, Rate: tax.Rate(c.CBS), Evidence: e},
					{Tax: tax.IBSState, Jurisdiction: "51", Period: year, Rate: 100_000, Evidence: e}},
				Windows: []tax.Window{{Period: year, Components: []tax.Tax{tax.CBS, tax.IBSState}, Collection: tax.Conditional, Contributions: true, Evidence: e}}})
			if err != nil {
				t.Fatal(err)
			}
			if d.Assessment, err = goods.Assess(d, table, classes, tax.DutiesMet, tax.HalfUp); err != nil {
				t.Fatal(err)
			}
		}
		answer := out{Lines: [][]string{}, Total: []string{}}
		if !d.Valid() {
			t.Fatal("the case is not a document")
		}
		if _, err := PrepareDocument(d); err != nil {
			return answer
		}
		w := leanRead(t, d)
		for _, i := range w.Items {
			if i.Taxes == nil {
				answer.Lines = append(answer.Lines, []string{w.Regime, i.CSOSN, i.PIS, i.VPIS, i.COFINS, i.VCOF})
				continue
			}
			x := i.Taxes
			answer.Lines = append(answer.Lines, []string{w.Regime, i.ICMS, i.PISNT, i.COFNT, x.CST, x.Class, x.Base, x.PUF, x.VUF, x.PMun,
				x.VMun, x.VIBS, x.PCBS, x.VCBS})
		}
		answer.Total = []string{w.Total}
		if x := w.Taxes; x != nil {
			answer.Total = append(answer.Total, x.Base, x.VUF, x.VMun, x.VIBS, x.VCBS)
		}
		return answer
	})
}

// leanOutcome is what a reader keeps of a reply, or the name of its refusal.
func leanOutcome(t *testing.T, p Protocol, raw []byte, err error, issued time.Time) any {
	t.Helper()
	if err != nil {
		if p.Number != "" || p.Status != "" || p.Messages != nil || p.XML != nil || !p.ReceivedAt.IsZero() {
			t.Fatal("a refused reply left evidence")
		}
		if err == ErrNotFound {
			return "NOT_FOUND"
		}
		if err != ErrUncertain {
			t.Fatal("unexpected refusal", err)
		}
		return "UNCERTAIN"
	}
	if !bytes.Equal(p.XML, raw) {
		t.Fatal("the original reply changed")
	}
	alerts := []any{}
	for _, m := range p.Messages {
		alerts = append(alerts, []any{m.Code, m.Text})
	}
	return map[string]any{"number": p.Number, "received": p.ReceivedAt.Sub(issued).Seconds(), "status": p.Status, "alerts": alerts}
}

func leanFields(fields [][2]string, key, digest string, at time.Time) string {
	var b strings.Builder
	for _, f := range fields {
		value := f[1]
		switch value {
		case "KEY":
			value = key
		case "DIGEST":
			value = digest
		case "TIME":
			value = at.Format("2006-01-02T15:04:05-07:00")
		}
		b.WriteString("<" + f[0] + ">")
		_ = xml.EscapeText(&b, []byte(value))
		b.WriteString("</" + f[0] + ">")
	}
	return b.String()
}

// The same reply goes through the reader and the archive of both models.
func TestLeanContractAuthorityReply(t *testing.T) {
	b55, p55, d55 := newSample55(t)
	b65, p65, d65 := newSample65(t)
	type in struct {
		Lookup    bool        `json:"lookup"`
		Top       [][2]string `json:"top"`
		Inner     [][2]string `json:"inner"`
		ID        string      `json:"id"`
		Processed int64       `json:"processed"`
		Received  int64       `json:"received"`
		Trusted   bool        `json:"trusted"`
	}
	type out struct {
		Read     any `json:"read"`
		Archived any `json:"archived"`
	}
	leancontract.Replay(t, "fis3/authority-reply", func(c in) out {
		var results []out
		for _, m := range []struct {
			b      *Batch55
			p      *samplePolicy55
			digest string
		}{{b55, p55, d55}, {b65, p65.samplePolicy55, d65}} {
			key, issued := m.p.sale.AccessKey(), m.p.sale.IssuedAt
			at := func(seconds int64) time.Time { return issued.Add(time.Duration(seconds) * time.Second) }
			root, ns := "retEnviNFe", authorizationNS
			if c.Lookup {
				root, ns = "retConsSitNFe", nfeNS+"/wsdl/NFeConsultaProtocolo4"
			}
			mark := ""
			if c.ID != "" {
				mark = ` Id="` + c.ID + `"`
			}
			protocol := `<protNFe versao="4.00"><infProt` + mark + ">" + leanFields(c.Inner, key, m.digest, at(c.Received)) + "</infProt></protNFe>"
			body := strings.ReplaceAll(leanFields(c.Top, key, m.digest, at(c.Processed)), "<protNFe></protNFe>", protocol)
			raw := []byte(`<s:Envelope xmlns:s="` + soapNS + `"><s:Body><nfeResultMsg xmlns="` + ns + `"><` + root + ` xmlns="` + nfeNS +
				`" versao="4.00">` + body + "</" + root + "></nfeResultMsg></s:Body></s:Envelope>")

			client := &Client{policy: policy{invalid: !c.Trusted}}
			scope := Scope{Issuer: m.p.sale.IssuerCNPJ, Municipality: "5107925", Model: m.p.sale.Model, AccessKey: key, Digest: m.digest}
			read, err := client.judge(t.Context(), binding{namespace: nfeNS + "/wsdl/NFeConsultaProtocolo4"}, scope, raw)
			r := out{Read: leanOutcome(t, read, raw, err, issued)}

			m.p.denyReply = !c.Trusted
			var kept Archive55
			if c.Lookup {
				kept, err = m.b.MatchLookup(t.Context(), raw, [32]byte{1})
			} else {
				kept, err = m.b.Match(t.Context(), raw)
			}
			r.Archived = leanOutcome(t, kept.Protocol, raw, err, issued)
			whole := `<nfeProc xmlns="` + nfeNS + `" versao="4.00">` + string(m.p.original) + protocol + "</nfeProc>"
			if err == nil && string(kept.Processed) != whole || err != nil && kept.Processed != nil {
				t.Fatal("the processed document is not the original with its protocol")
			}
			results = append(results, r)
		}
		if !reflect.DeepEqual(results[0], results[1]) {
			t.Fatal("the two models read the same reply in two ways")
		}
		return results[0]
	})
}

type leanBatchPolicy struct {
	digest string
	refuse bool
}

func (p *leanBatchPolicy) VerifyOriginal(context.Context, goods.Snapshot, uint64, []byte) (string, error) {
	if p.refuse {
		return "", ErrInvalid
	}
	return p.digest, nil
}

func (p *leanBatchPolicy) VerifyEvidence(context.Context, Scope, uint64, bool, []byte, []byte) error {
	return nil
}

// The policy also approves the supplement, so that only the model refuses a model 65 sale.
func (p *leanBatchPolicy) VerifySupplement(context.Context, goods.Snapshot, []byte) error { return nil }

func TestLeanContractBatchAdmission(t *testing.T) {
	_, own, digest := newSample55(t)
	_, retail, retailDigest := newSample65(t)
	type in struct {
		Model    string `json:"model"`
		Lot      uint64 `json:"lot"`
		Original string `json:"original"`
		Frozen   bool   `json:"frozen"`
		Leaf     bool   `json:"leaf"`
		Sale     bool   `json:"sale"`
		Policy   string `json:"policy"`
	}
	leancontract.Replay(t, "fis3/batch-admission", func(c in) bool {
		sale, signed, leaf, approved := own.sale, bytes.Clone(own.original), sha256.Sum256(own.pin), digest
		if c.Model == "65" {
			sale, signed, leaf, approved = retail.sale, bytes.Clone(retail.original), sha256.Sum256(retail.pin), retailDigest
		}
		if !c.Sale {
			sale.AmountCentavos++
		}
		switch c.Original {
		case "edited":
			signed = bytes.Replace(signed, []byte("<vNF>"), []byte("<vNF>1"), 1)
		case "empty":
			signed = nil
		case "over":
			signed = append(signed, bytes.Repeat([]byte(" "), maxSigned55)...)
		}
		frozen := sha256.Sum256(signed)
		if !c.Frozen {
			frozen[0] ^= 1
		}
		if !c.Leaf {
			leaf[0] ^= 1
		}
		policy := &leanBatchPolicy{digest: approved, refuse: c.Policy == "refuses"}
		if c.Policy == "other" {
			policy.digest = dg
		}
		if c.Policy == "absent" {
			policy = nil
		}
		b, err := NewBatch55(t.Context(), sale, c.Lot, signed, frozen, leaf, policy)
		if (b == nil) != (err == ErrInvalid) {
			t.Fatal("refusal without its error")
		}
		if b != nil {
			raw, err := b.Prepare(t.Context())
			head := `<enviNFe xmlns="` + nfeNS + `" versao="4.00"><idLote>` + strconv.FormatUint(c.Lot, 10) + "</idLote><indSinc>1</indSinc>"
			if err != nil || string(raw) != head+string(own.original)+"</enviNFe>" {
				t.Fatal("the lot does not carry the frozen original")
			}
		}
		return b != nil
	})
}

func TestLeanContractReplyTime(t *testing.T) {
	leancontract.Replay(t, "fis3/reply-time", func(texts []string) []*int64 {
		out := []*int64{}
		for _, text := range texts {
			at, ok := receiptInstant(text)
			if !ok {
				out = append(out, nil)
				continue
			}
			seconds := at.Unix()
			out = append(out, &seconds)
		}
		return out
	})
}

func TestLeanContractRestrictedClient(t *testing.T) {
	certificate, roots := cert(t, x509.ExtKeyUsageClientAuth)
	type in struct {
		Issuer string `json:"issuer"`
		City   string `json:"city"`
		Model  string `json:"model"`
		Key    string `json:"key"`
		Digest string `json:"digest"`
	}
	leancontract.Replay(t, "fis3/restricted-client", func(c in) bool {
		model := c.Model
		if model != "65" {
			model = "55"
		}
		client, err := NewRestricted(Config{Scope: Scope{Issuer: c.Issuer, Municipality: c.City, Model: c.Model, AccessKey: c.Key, Digest: c.Digest},
			Certificate: certificate, Roots: roots, Policy: policy{}, StatusWSDL: wsdl(model, false), QueryWSDL: wsdl(model, true)})
		if err == nil {
			client.Close()
		} else if err != ErrInvalid || client != nil {
			t.Fatal("unexpected refusal")
		}
		return err == nil
	})
}

func TestLeanContractAccessKey(t *testing.T) {
	type in struct {
		Issuer string      `json:"issuer"`
		Model  string      `json:"model"`
		Asks   [][2]string `json:"asks"`
	}
	leancontract.Replay(t, "fis3/access-key", func(c in) []bool {
		client := &Client{scope: Scope{Issuer: c.Issuer, Municipality: "5107925", Model: c.Model}}
		out := []bool{}
		for _, ask := range c.Asks {
			s, request, err := client.inquiry(ask[0], ask[1])
			if err == nil && (s.AccessKey != ask[0] || s.Digest != ask[1] || !strings.Contains(request, "<tpAmb>2</tpAmb><xServ>CONSULTAR</xServ><chNFe>"+ask[0]+"</chNFe>")) {
				t.Fatal("the question is not about the key")
			}
			out = append(out, err == nil)
		}
		return out
	})
}

func TestLeanContractServiceStatus(t *testing.T) {
	leancontract.Replay(t, "fis3/service-status", func(c [3]string) string {
		raw := response("55", "")
		if c[0] == "" {
			raw = strings.Replace(raw, "<tpAmb>2</tpAmb>", "", 1)
		}
		raw = strings.NewReplacer("<tpAmb>2<", "<tpAmb>"+c[0]+"<", "<cUF>51<", "<cUF>"+c[1]+"<", "<cStat>107<", "<cStat>"+c[2]+"<").Replace(raw)
		_, err := (&Client{policy: policy{}}).judge(t.Context(), binding{namespace: nfeNS + "/wsdl/NFeStatusServico4"}, Scope{Model: "55"}, []byte(raw))
		switch err {
		case nil:
			return "OPEN"
		case ErrUnavailable:
			return "UNAVAILABLE"
		case ErrUncertain:
			return "UNCERTAIN"
		}
		return "UNEXPECTED"
	})
}

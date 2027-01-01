package nfe

import (
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/tax"
)

// B-BR-FIS-260. These digests were taken before the serializer was shared
// with the later layouts. Sealed journal records depend on them.
func TestSingleItemBytesAreFrozen(t *testing.T) {
	for _, tc := range []struct {
		model, digest string
		prepare       func(goods.Snapshot) ([]byte, error)
	}{
		{"55", "3e68f1d70cc78ebf811b14dc1ba218e7c7c1a63eb886bc4dd40811d2940bb6a1", PrepareGoods},
		{"65", "89c5d35cd963af13d6f2fb7ef3de3674e75487f68876e8fd078f259d8056c7f1", PrepareGoods},
		{"65", "8ced892b9b97d2e289cae015b886942d3f3d931665de4f20e1acecedc8869199", PrepareGoodsWithQR},
	} {
		raw, err := tc.prepare(syntheticGoods(tc.model))
		sum := sha256.Sum256(raw)
		if err != nil || hex.EncodeToString(sum[:]) != tc.digest {
			t.Errorf("model %s changed its bytes", tc.model)
		}
	}
}

func syntheticDocument(model string) goods.Document {
	s := syntheticGoods(model)
	first, second := s.Profile, s.Profile
	second.Description, second.GTIN = "Cadeira 'B' \"sintética\"", "00203043"
	s.SKU, s.Unit, s.QuantityMilli, s.AmountCentavos, s.Profile = "", "", 0, 0, product.Profile{}
	d := goods.Document{Layout: goods.ItemsSimplesV1, Head: s, DiscountCentavos: 1001,
		Items: []goods.Item{
			{SKU: "MESA-01", Unit: "UN", QuantityMilli: 2500, AmountCentavos: 12345, Profile: first},
			{SKU: "CAD-02", Unit: "KG", QuantityMilli: 3000, AmountCentavos: 100, Profile: second},
			{SKU: "MESA-01", Unit: "UN", QuantityMilli: 1000, AmountCentavos: 7000, Profile: first}},
		Payments: []goods.Payment{{Method: goods.Cash, AmountCentavos: 444}, {Method: goods.Pix, AmountCentavos: 10_000},
			{Method: goods.Credit, AmountCentavos: 5000}, {Method: goods.Debit, AmountCentavos: 3000}}}
	if model == "55" {
		d.FreightCentavos = 777
		d.Payments[0].AmountCentavos += 777
	}
	return d
}

func assessedDocument(t *testing.T, model string) goods.Document {
	t.Helper()
	d := syntheticDocument(model)
	e := tax.Evidence{Act: "SYNTHETIC rehearsal rate", Synthetic: true}
	year := tax.Period{From: "2026-01-01", Until: "2026-12-31"}
	table, err := tax.NewRehearsalTable(tax.Rows{
		Rates: []tax.RateRow{{Tax: tax.CBS, Jurisdiction: "BR", Period: year, Rate: 900_000, Evidence: e},
			{Tax: tax.IBSState, Jurisdiction: "51", Period: year, Rate: 100_000, Evidence: e}},
		Windows: []tax.Window{{Period: year, Components: []tax.Tax{tax.CBS, tax.IBSState}, Collection: tax.Conditional, Contributions: true, Evidence: e}}})
	if err != nil {
		t.Fatal(err)
	}
	class := goods.Classification{CST: "000", Class: "000001"}
	d.Layout = goods.ItemsAssessedV1
	if d.Assessment, err = goods.Assess(d, table, []goods.Classification{class, class, class}, tax.DutiesMet, tax.HalfUp); err != nil {
		t.Fatal(err)
	}
	return d
}

type parsedDocument struct {
	Regime string `xml:"infNFe>emit>CRT"`
	Items  []struct {
		Number   string `xml:"nItem,attr"`
		Code     string `xml:"prod>cProd"`
		Name     string `xml:"prod>xProd"`
		Amount   string `xml:"prod>vProd"`
		Freight  string `xml:"prod>vFrete"`
		Discount string `xml:"prod>vDesc"`
		CSOSN    string `xml:"imposto>ICMS>ICMSSN102>CSOSN"`
		Base     string `xml:"imposto>IBSCBS>gIBSCBS>vBC"`
		State    string `xml:"imposto>IBSCBS>gIBSCBS>gIBSUF>vIBSUF"`
		IBS      string `xml:"imposto>IBSCBS>gIBSCBS>vIBS"`
		CBS      string `xml:"imposto>IBSCBS>gIBSCBS>gCBS>vCBS"`
	} `xml:"infNFe>det"`
	Products string `xml:"infNFe>total>ICMSTot>vProd"`
	Freight  string `xml:"infNFe>total>ICMSTot>vFrete"`
	Discount string `xml:"infNFe>total>ICMSTot>vDesc"`
	Total    string `xml:"infNFe>total>ICMSTot>vNF"`
	Base     string `xml:"infNFe>total>IBSCBSTot>vBCIBSCBS"`
	IBS      string `xml:"infNFe>total>IBSCBSTot>gIBS>vIBS"`
	CBS      string `xml:"infNFe>total>IBSCBSTot>gCBS>vCBS"`
	Carrier  string `xml:"infNFe>transp>modFrete"`
	Payments []struct {
		Method   string `xml:"tPag"`
		Amount   string `xml:"vPag"`
		Acquirer string `xml:"card>CNPJ"`
		Brand    string `xml:"card>tBand"`
		Approval string `xml:"card>cAut"`
	} `xml:"infNFe>pag>detPag"`
}

func cents(t *testing.T, values ...string) int64 {
	t.Helper()
	sum := new(big.Rat)
	for _, v := range values {
		if v == "" {
			continue
		}
		r, ok := new(big.Rat).SetString(v)
		if !ok {
			t.Fatal("not a decimal")
		}
		sum.Add(sum, r)
	}
	sum.Mul(sum, big.NewRat(100, 1))
	if !sum.IsInt() {
		t.Fatal("fraction of a centavo")
	}
	return sum.Num().Int64()
}

// B-BR-FIS-260 to 263. Totals are read back from the bytes, not from Go.
func TestPrepareDocument(t *testing.T) {
	for _, model := range []string{"55", "65"} {
		for _, d := range []goods.Document{syntheticDocument(model), assessedDocument(t, model)} {
			raw, err := PrepareDocument(d)
			again, _ := PrepareDocument(d)
			var doc parsedDocument
			if err != nil || !bytes.Equal(raw, again) || xml.Unmarshal(raw, &doc) != nil || len(doc.Items) != 3 || len(doc.Payments) != 4 {
				t.Fatal("document shape")
			}
			products, freight, discount, base, ibs, cbs := int64(0), int64(0), int64(0), int64(0), int64(0), int64(0)
			for i, item := range doc.Items {
				if item.Number != fmt.Sprint(i+1) || item.Code != d.Items[i].SKU || cents(t, item.Amount) != d.Items[i].AmountCentavos {
					t.Fatal("item changed")
				}
				if name := d.Items[i].Profile.Description; (item.Name == name) == (model == "65" && i == 0) {
					t.Fatal("only the first retail item has the test label")
				}
				products += cents(t, item.Amount)
				freight += cents(t, item.Freight)
				discount += cents(t, item.Discount)
				base += cents(t, item.Base)
				ibs += cents(t, item.IBS)
				cbs += cents(t, item.CBS)
				if d.Assessment != nil {
					net := cents(t, item.Amount) + cents(t, item.Freight) - cents(t, item.Discount)
					// Independent HALF_UP arithmetic for 0.1% and 0.9%.
					if cents(t, item.Base) != net || cents(t, item.State) != (net+500)/1000 || cents(t, item.CBS) != (net*9+500)/1000 {
						t.Fatal("assessed line")
					}
				}
			}
			paid := int64(0)
			for _, p := range doc.Payments {
				paid += cents(t, p.Amount)
				electronic := p.Method != "01"
				if (p.Acquirer == "ZZADQUIRENTE04") != electronic || strings.HasPrefix(p.Approval, "SIMULADO-") != electronic ||
					(p.Brand == "99") != (p.Method == "03" || p.Method == "04") {
					t.Fatal("acquirer data")
				}
			}
			total := products + freight - discount
			if products != cents(t, doc.Products) || freight != cents(t, doc.Freight) || discount != cents(t, doc.Discount) ||
				freight != d.FreightCentavos || discount != d.DiscountCentavos || total != cents(t, doc.Total) || paid != total {
				t.Fatal("totals differ from the input")
			}
			if (doc.Carrier == "0") != (freight > 0) || (doc.Regime == "3") != (d.Assessment != nil) || (doc.Items[0].CSOSN == "102") != (d.Assessment == nil) ||
				d.Assessment != nil && (base != total || base != cents(t, doc.Base) || ibs != cents(t, doc.IBS) || cbs != cents(t, doc.CBS)) ||
				d.Assessment == nil && bytes.Contains(raw, []byte("IBSCBS")) {
				t.Fatal("regime groups")
			}
			if bytes.Contains(raw, []byte("infNFeSupl")) != (model == "65") || bytes.Contains(raw, []byte("Signature")) {
				t.Fatal("envelope")
			}
		}
	}
	invalid := syntheticDocument("55")
	invalid.Payments[0].AmountCentavos++
	if raw, err := PrepareDocument(invalid); err != ErrInvalid || raw != nil {
		t.Fatal("unbalanced document rendered")
	}
}

func signedDocument(t *testing.T, d goods.Document) ([]byte, []byte) {
	t.Helper()
	raw, err := PrepareDocument(d)
	if err != nil {
		t.Fatal(err)
	}
	return signSynthetic(t, d.Head, func(der []byte) (string, string, string, [sha1.Size]byte, error) {
		return unsignedParts(d.Head, d.AccessKey(), raw, der)
	})
}

// B-BR-FIS-263. Another product at the same price never leaves with the taxes
// of the first one.
func TestChangedItemIsNotSerialized(t *testing.T) {
	for _, model := range []string{"55", "65"} {
		d := assessedDocument(t, model)
		if _, err := PrepareDocument(d); err != nil {
			t.Fatal(err)
		}
		for name, change := range map[string]func(*goods.Item){
			"sku":      func(i *goods.Item) { i.SKU = "CAD-03" },
			"ncm":      func(i *goods.Item) { i.Profile.NCM = "94036000" },
			"unit":     func(i *goods.Item) { i.Unit = "UN" },
			"quantity": func(i *goods.Item) { i.QuantityMilli++ },
		} {
			other := d
			other.Items = slices.Clone(d.Items)
			change(&other.Items[1])
			if raw, err := PrepareDocument(other); err != ErrInvalid || raw != nil {
				t.Errorf("model %s: a changed %s kept the old taxes", model, name)
			}
		}
	}
}

func TestOfficialDocumentXSD(t *testing.T) {
	schema := goodsSchema(t)
	for _, model := range []string{"55", "65"} {
		plain := syntheticDocument(model)
		single := plain
		single.Items, single.DiscountCentavos, single.FreightCentavos = plain.Items[:1], 0, 0
		single.Payments = []goods.Payment{{Method: goods.Pix, AmountCentavos: 12345}}
		full := plain
		full.Items, full.Payments = nil, []goods.Payment{{Method: goods.Debit, AmountCentavos: 100*goods.MaxItems - 1001 + full.FreightCentavos}}
		for range goods.MaxItems {
			full.Items = append(full.Items, plain.Items[1])
		}
		for _, d := range []goods.Document{plain, single, full, assessedDocument(t, model)} {
			raw, err := PrepareDocument(d)
			if err != nil {
				t.Fatal(err)
			}
			checkGoodsSchema(t, schema, string(raw), 3)
			doc := strings.TrimSuffix(string(raw), "</NFe>") + goodsPlaceholder(d.AccessKey()) + "</NFe>"
			checkGoodsSchema(t, schema, doc, 0)
		}
		_, signed := signedDocument(t, assessedDocument(t, model))
		checkGoodsSchema(t, schema, string(signed), 0)
		for _, pair := range [][2]string{{"<tpIntegra>1", "<tpIntegra>3"}, {"<CNPJ>ZZADQUIRENTE04", "<CNPJ>ZZADQUIRENTE"},
			{"<cClassTrib>000001", "<cClassTrib>1"}, {"<pCBS>0.9000", "<pCBS>0.90000"}, {"<modFrete>", "<modFrete>8"}, {"<vDesc>", "<vDesc>0.00</vDesc><vDesc>"}} {
			changed := strings.Replace(string(signed), pair[0], pair[1], 1)
			if changed == string(signed) {
				t.Fatal("ineffective mutation")
			}
			checkGoodsSchema(t, schema, changed, 3)
		}
	}
}

// The Java verifier recomputes the sums and the signature on its own.
func TestDocumentJava(t *testing.T) {
	requireJavaGoods(t)
	for _, model := range []string{"55", "65"} {
		for _, d := range []goods.Document{syntheticDocument(model), assessedDocument(t, model)} {
			der, doc := signedDocument(t, d)
			checkJavaGoods(t, der, doc, true, "--document")
			checkJavaGoods(t, der, doc, false) // The one-item profile refuses it.
			checkJavaGoods(t, der, []byte(strings.Replace(string(doc), "<vProd>70.00", "<vProd>70.01", 1)), false, "--document")
		}
		// Signed bytes whose sums do not match must fail for that reason.
		d := syntheticDocument(model)
		raw, err := PrepareDocument(d)
		if err != nil {
			t.Fatal(err)
		}
		for _, pair := range [][2]string{{"<vProd>70.00", "<vProd>70.01"}, {"<vPag>100.00", "<vPag>100.01"}, {"<vNF>", "<vNF>1"},
			{"<cAut>SIMULADO-2", "<cAut>482913"}, {`nItem="3"`, `nItem="4"`}} {
			changed := []byte(strings.Replace(string(raw), pair[0], pair[1], 1))
			if bytes.Equal(changed, raw) {
				t.Fatal("ineffective mutation")
			}
			der, doc := signSynthetic(t, d.Head, func(der []byte) (string, string, string, [sha1.Size]byte, error) {
				return unsignedParts(d.Head, d.AccessKey(), changed, der)
			})
			checkJavaGoods(t, der, doc, false, "--document")
		}
		plain, _ := signedSample(t, model)
		_, other := signedSample(t, model)
		checkJavaGoods(t, plain, other, false, "--document")
	}
}

package nfe

import (
	"fmt"
	"strconv"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/tax"
)

// The acquirer never exists and its approval code says so. The caller cannot
// replace either one (B-BR-FIS-262).
const (
	syntheticAcquirer = "ZZADQUIRENTE04"
	syntheticApproval = "SIMULADO-"
)

func centavos(v int64) string { return fmt.Sprintf("%d.%02d", v/100, v%100) }

func share(v int64) string {
	if v == 0 {
		return ""
	}
	return centavos(v)
}

// PrepareDocument renders unsigned 4.00 review bytes for several items
// (B-BR-FIS-260). Model 65 always carries the inert online supplement.
func PrepareDocument(d goods.Document) ([]byte, error) {
	key := d.AccessKey()
	shares, totals, ok := d.Allocate()
	if !ok || !keyPattern.MatchString(key) || !digitMatches(key) {
		return nil, ErrInvalid
	}
	var b goodsXML
	b.Grow(1500 + 1200*len(d.Items))
	regime := "1"
	if d.Layout == goods.ItemsAssessedV1 {
		regime = "3"
	}
	b.head(d.Head, key, regime)
	for i, item := range d.Items {
		line := goods.Snapshot{Model: d.Head.Model, SKU: item.SKU, Unit: item.Unit, QuantityMilli: item.QuantityMilli,
			AmountCentavos: item.AmountCentavos, Profile: item.Profile}
		b.product(i+1, line, centavos(item.AmountCentavos), share(shares[i].Freight), share(shares[i].Discount))
		if d.Assessment == nil {
			b.simples()
		} else if !b.assessed(d.Assessment.Line(i)) {
			return nil, ErrInvalid
		}
		b.WriteString("</imposto></det>")
	}
	b.sums(centavos(totals.Products), centavos(totals.Freight), centavos(totals.Discount), centavos(totals.Document))
	if d.Assessment != nil {
		b.assessedTotals(d.Assessment)
	}
	freight := "9"
	if totals.Freight > 0 {
		freight = "0" // Contracted by the sender.
	}
	b.WriteString("</total><transp>")
	b.field("modFrete", freight)
	b.WriteString("</transp><pag>")
	for i, p := range d.Payments {
		b.payment(i+1, p)
	}
	b.WriteString("</pag>")
	b.close(key, d.Head.Model == "65")
	return b.Bytes(), nil
}

func (b *goodsXML) payment(n int, p goods.Payment) {
	code := map[goods.Method]string{goods.Cash: "01", goods.Credit: "03", goods.Debit: "04", goods.Pix: "17"}[p.Method]
	b.WriteString("<detPag><indPag>0</indPag>")
	b.field("tPag", code)
	b.field("vPag", centavos(p.AmountCentavos))
	if p.Method.Electronic() {
		b.WriteString("<card><tpIntegra>1</tpIntegra>")
		b.field("CNPJ", syntheticAcquirer)
		if p.Method != goods.Pix {
			b.WriteString("<tBand>99</tBand>") // Other, so no real brand appears.
		}
		b.field("cAut", syntheticApproval+strconv.Itoa(n))
		b.WriteString("</card>")
	}
	b.WriteString("</detPag>")
}

// percent refuses a rate that the four decimals of the layout would change.
func percent(r tax.Rate) (string, bool) {
	return fmt.Sprintf("%d.%04d", r/tax.OnePercent, r%tax.OnePercent/100), r%100 == 0
}

// assessed writes CBS and IBS exactly as calculated. The legacy groups state
// an untaxed synthetic operation because the engine has no goods ICMS.
func (b *goodsXML) assessed(line tax.LineResult, class goods.Classification) bool {
	b.WriteString("<ICMS><ICMS40><orig>0</orig><CST>41</CST></ICMS40></ICMS><PIS><PISNT><CST>07</CST></PISNT></PIS>" +
		"<COFINS><COFINSNT><CST>07</CST></COFINSNT></COFINS><IBSCBS>")
	b.field("CST", class.CST)
	b.field("cClassTrib", class.Class)
	b.WriteString("<gIBSCBS>")
	b.field("vBC", centavos(int64(line.Base)))
	parts := map[tax.Tax]tax.Component{}
	for _, c := range line.Components {
		parts[c.Tax] = c
	}
	if _, city := parts[tax.IBSCity]; !city {
		// LC 214/2025, art. 343 has a state rate alone in 2026. The layout
		// still requires the municipal group.
		parts[tax.IBSCity] = tax.Component{Tax: tax.IBSCity, Base: line.Base}
	}
	if len(parts) != 3 {
		return false
	}
	group := func(tag, suffix string, t tax.Tax) bool {
		c, found := parts[t]
		rate, exact := percent(c.Nominal)
		if !found || !exact || c.Reduction != 0 || c.Unit != "" || c.Base != line.Base {
			return false
		}
		b.WriteString("<" + tag + ">")
		b.field("p"+suffix, rate)
		b.field("v"+suffix, centavos(int64(c.Displayed)))
		b.WriteString("</" + tag + ">")
		return true
	}
	if !group("gIBSUF", "IBSUF", tax.IBSState) || !group("gIBSMun", "IBSMun", tax.IBSCity) {
		return false
	}
	b.field("vIBS", centavos(int64(parts[tax.IBSState].Displayed+parts[tax.IBSCity].Displayed)))
	if !group("gCBS", "CBS", tax.CBS) {
		return false
	}
	b.WriteString("</gIBSCBS></IBSCBS>")
	return true
}

func (b *goodsXML) assessedTotals(a *goods.Assessment) {
	sums := map[tax.Tax]int64{}
	for _, t := range a.Totals() {
		sums[t.Tax] = int64(t.Displayed)
	}
	b.WriteString("<IBSCBSTot>")
	b.field("vBCIBSCBS", centavos(int64(a.Base())))
	b.WriteString("<gIBS><gIBSUF><vDif>0.00</vDif><vDevTrib>0.00</vDevTrib>")
	b.field("vIBSUF", centavos(sums[tax.IBSState]))
	b.WriteString("</gIBSUF><gIBSMun><vDif>0.00</vDif><vDevTrib>0.00</vDevTrib>")
	b.field("vIBSMun", centavos(sums[tax.IBSCity]))
	b.WriteString("</gIBSMun>")
	b.field("vIBS", centavos(sums[tax.IBSState]+sums[tax.IBSCity]))
	b.WriteString("<vCredPres>0.00</vCredPres><vCredPresCondSus>0.00</vCredPresCondSus></gIBS><gCBS><vDif>0.00</vDif><vDevTrib>0.00</vDevTrib>")
	b.field("vCBS", centavos(sums[tax.CBS]))
	b.WriteString("<vCredPres>0.00</vCredPres><vCredPresCondSus>0.00</vCredPresCondSus></gCBS></IBSCBSTot>")
}

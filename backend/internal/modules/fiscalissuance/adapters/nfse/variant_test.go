package nfse

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dps"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/tax"
)

// B-BR-FIS-264. The ordinary bytes predate the variants. Signed rehearsals
// and sealed journal records depend on them.
func TestOrdinaryDPSBytesAreFrozen(t *testing.T) {
	plain, rtc := exampleDPS(), exampleDPS()
	rtc.NBS, rtc.RTC = "120012000", &dps.RTC{Operation: "050101", CST: "000", Classification: "000001"}
	for _, tc := range []struct {
		snapshot dps.Snapshot
		digest   string
	}{
		{plain, "e792c8e3c59a75ebc4f03deeb072a046e25a749f00d194a814b6ae33ad70ad5f"},
		{rtc, "2e9734a1af83d199ffcc83cf1e0e52ae5c2fed88fc7f0caf0c25c91e60cc5f55"},
	} {
		raw, err := PrepareDPS(tc.snapshot)
		sum := sha256.Sum256(raw)
		if err != nil || hex.EncodeToString(sum[:]) != tc.digest {
			t.Errorf("the ordinary DPS changed its bytes")
		}
	}
}

const exampleCPF = "52998224725"

func exampleVariant(edit func(*dps.Variant)) dps.Variant {
	v := dps.Variant{Service: exampleDPS()}
	v.Service.Profile = dps.DomesticSimplesV1
	edit(&v)
	return v
}

func variants() map[string]dps.Variant {
	person := func(v *dps.Variant) { v.Service.Buyer.CNPJ, v.BuyerCPF = "", exampleCPF }
	return map[string]dps.Variant{
		"person":     exampleVariant(person),
		"other city": exampleVariant(func(v *dps.Variant) { v.Service.Buyer.City = "3550308" }),
		"withheld":   exampleVariant(func(v *dps.Variant) { v.WithheldBasisPoints = 201 }),
		"discount":   exampleVariant(func(v *dps.Variant) { v.DiscountCentavos = 345 }),
		"person away with discount and RTC": exampleVariant(func(v *dps.Variant) {
			person(v)
			v.Service.Buyer.City, v.DiscountCentavos = "3550308", 1
			v.Service.NBS, v.Service.RTC = "120012000", &dps.RTC{Operation: "050101", CST: "000", Classification: "000001"}
		}),
		"withheld after discount": exampleVariant(func(v *dps.Variant) { v.WithheldBasisPoints, v.DiscountCentavos = 500, 12344 }),
	}
}

type variantFields struct {
	CPF      string `xml:"infDPS>toma>CPF"`
	CNPJ     string `xml:"infDPS>toma>CNPJ"`
	City     string `xml:"infDPS>toma>end>endNac>cMun"`
	Service  string `xml:"infDPS>valores>vServPrest>vServ"`
	Discount string `xml:"infDPS>valores>vDescCondIncond>vDescIncond"`
	Party    string `xml:"infDPS>valores>trib>tribMun>tpRetISSQN"`
	Rate     string `xml:"infDPS>valores>trib>tribMun>pAliq"`
}

func TestVariantFields(t *testing.T) {
	want := map[string]variantFields{
		"person":                            {exampleCPF, "", "5107925", "123.45", "", "1", ""},
		"other city":                        {"", "ZZTEST00000292", "3550308", "123.45", "", "1", ""},
		"withheld":                          {"", "ZZTEST00000292", "5107925", "123.45", "", "2", "2.01"},
		"discount":                          {"", "ZZTEST00000292", "5107925", "123.45", "3.45", "1", ""},
		"person away with discount and RTC": {exampleCPF, "", "3550308", "123.45", "0.01", "1", ""},
		"withheld after discount":           {"", "ZZTEST00000292", "5107925", "123.45", "123.44", "2", "5.00"},
	}
	for name, v := range variants() {
		raw, err := PrepareVariant(v)
		var got variantFields
		if err != nil || xml.Unmarshal(raw, &got) != nil || got != want[name] {
			t.Errorf("%s: unexpected fields", name)
		}
		if bytes.Contains(raw, []byte("Signature")) || !bytes.Contains(raw, []byte(`<infDPS Id="`+v.ID()+`"><tpAmb>2</tpAmb>`)) {
			t.Errorf("%s: signed or outside the restricted environment", name)
		}
	}
	if len(want) != len(variants()) {
		t.Fatal("a variant has no expected fields")
	}
}

// B-BR-FIS-264. Neither serializer nor the signer accepts the other's input.
func TestVariantsNeverReachTheSigner(t *testing.T) {
	k := localKey(t)
	for name, v := range variants() {
		s := v.Service
		if raw, err := PrepareDPS(s); !errors.Is(err, ErrInvalid) || raw != nil {
			t.Errorf("%s: prepared as an ordinary DPS", name)
		}
		der := signingDER(t, k, s.ProviderCNPJ, s.IssuedAt)
		if _, err := SignDPS(t.Context(), s, k, der, s.IssuedAt.UTC, permitExample); err == nil {
			t.Errorf("%s: signed", name)
		}
	}
	if raw, err := PrepareVariant(dps.Variant{Service: exampleDPS()}); !errors.Is(err, ErrInvalid) || raw != nil {
		t.Fatal("the ordinary profile has two serializers")
	}
}

func TestOfficialVariantXSD(t *testing.T) {
	dir := restrictedSchemas(t)
	documents := map[string]string{}
	for name, v := range variants() {
		raw, err := PrepareVariant(v)
		if err != nil {
			t.Fatal(name)
		}
		documents[name] = string(raw)
		checkRestrictedXSD(t, dir, "DPS", string(raw), true)
	}
	for _, tc := range []struct{ name, before, after string }{
		{"person", "<CPF>" + exampleCPF, "<CPF>5299822472"},
		{"person", "</CPF>", "</CPF><CNPJ>ZZTEST00000292</CNPJ>"},
		{"other city", "<cMun>3550308", "<cMun>355030"},
		{"withheld", "<pAliq>2.01", "<pAliq>12.01"},
		{"withheld", "<tpRetISSQN>2", "<tpRetISSQN>4"},
		{"withheld", "<tpRetISSQN>2</tpRetISSQN><pAliq>2.01</pAliq>", "<pAliq>2.01</pAliq><tpRetISSQN>2</tpRetISSQN>"},
		{"discount", "<vDescIncond>3.45", "<vDescIncond>3.4"},
		{"discount", "<vDescIncond>3.45", "<vDescIncond>-3.45"},
	} {
		if strings.Count(documents[tc.name], tc.before) != 1 {
			t.Fatal("missing or ambiguous mutation target")
		}
		checkRestrictedXSD(t, dir, "DPS", strings.Replace(documents[tc.name], tc.before, tc.after, 1), false)
	}
}

// B-BR-FIS-268. Give the tax engine only what the bytes say. The calculation
// for the ordinary regime shares the ISS base and net value with this profile.
// The engine refuses Simples services, so this checks arithmetic, not a tax.
func TestVariantAgreesWithTheTaxEngine(t *testing.T) {
	for name, v := range variants() {
		raw, err := PrepareVariant(v)
		var doc variantFields
		if err != nil || xml.Unmarshal(raw, &doc) != nil {
			t.Fatal(name)
		}
		rate, party := "5", tax.Provider
		if doc.Party == "2" {
			rate, party = doc.Rate, tax.Customer
		}
		table := rehearsalTable(t, rate)
		for _, rounding := range []tax.Rounding{tax.HalfUp, tax.HalfEven} {
			facts := tax.Service{Date: "2026-11-01", Regime: tax.Ordinary, Incidence: "5107925", Code: "140101",
				Price: tax.Money(centavos(t, doc.Service)), UnconditionalDiscount: tax.Money(centavos(t, doc.Discount)),
				ISSParty: party, State: "51", City: "5107925", Duties: tax.DutiesMet, Rounding: rounding}
			got, err := table.CalculateService(facts)
			if err != nil {
				t.Fatal(name, err)
			}
			withheld := tax.Money(0)
			if party == tax.Customer {
				withheld = got.ISS
			}
			if !got.Rehearsal || int64(got.Base) != v.BaseCentavos() || got.Net+withheld != got.Base || got.WithheldTotal != withheld {
				t.Errorf("%s: the engine disagrees with the DPS", name)
			}
			facts.Regime = tax.Simples
			if _, err := table.CalculateService(facts); err == nil {
				t.Error("review this test: the engine now calculates Simples services")
			}
		}
	}
}

// A declared withheld rate must fit the ISS share that the Simples engine
// gives the same company. The table is synthetic.
func TestWithheldRateFitsTheSimplesShare(t *testing.T) {
	table := rehearsalTable(t, "5")
	for _, tc := range []struct {
		trailing tax.Money
		points   int
	}{{18_000_000, 201}, {18_000_001, 192}, {36_000_000, 275}, {360_000_000, 500}} {
		r, err := table.CalculateSimples(tax.SimplesFacts{Date: "2026-11-01", Annex: "III", Trailing: tc.trailing, Revenue: 100_000_000, Rounding: tax.HalfUp})
		if err != nil {
			t.Fatal(err)
		}
		share := int64(0)
		for _, s := range r.Shares {
			if s.Tax == tax.ISS {
				share = int64(s.Amount)
			}
		}
		if got := int((share + 5000) / 10_000); got != tc.points {
			t.Fatalf("ISS share is %d basis points", got)
		}
		if !exampleVariant(func(v *dps.Variant) { v.WithheldBasisPoints = tc.points }).Valid() {
			t.Fatal("the effective share is outside the accepted rates")
		}
	}
}

// The bands repeat the synthetic copy of LC 123/2006, annex III, in the shared
// tax vectors. The municipal, CBS and IBS rates are invented.
func rehearsalTable(t *testing.T, iss string) *tax.Table {
	t.Helper()
	rate := func(value string) tax.Rate {
		r, err := tax.ParseRate(value)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	e := tax.Evidence{Act: "SYNTHETIC rehearsal rate", Synthetic: true}
	year := tax.Period{From: "2026-01-01", Until: "2026-12-31"}
	band := func(above, upTo tax.Money, nominal string, deduct tax.Money, shares ...string) tax.Band {
		b := tax.Band{Annex: "III", Period: year, Above: above, UpTo: upTo, Rate: rate(nominal), Deduct: deduct, Evidence: e}
		for i, name := range []tax.Tax{tax.IRPJ, tax.CSLL, tax.COFINS, tax.PISPasep, tax.CPP, tax.ISS} {
			b.Shares = append(b.Shares, tax.Share{Tax: name, Rate: rate(shares[i])})
		}
		return b
	}
	top := band(180_000_000, 360_000_000, "21", 12_564_000, "4", "3.5", "12.82", "2.78", "43.4", "33.5")
	for i, value := range []string{"6.02", "5.26", "19.28", "4.18", "65.26"} {
		top.Excess = append(top.Excess, tax.Share{Tax: top.Shares[i].Tax, Rate: rate(value)})
	}
	table, err := tax.NewRehearsalTable(tax.Rows{
		Rates: []tax.RateRow{
			{Tax: tax.ISS, Jurisdiction: "5107925", Subject: "140101", Period: year, Rate: rate(iss), Transition: tax.Statutory, Withholding: true, Evidence: e},
			{Tax: tax.CBS, Jurisdiction: "BR", Period: year, Rate: rate("0.9"), Evidence: e},
			{Tax: tax.IBSState, Jurisdiction: "51", Period: year, Rate: rate("0.1"), Evidence: e}},
		Windows: []tax.Window{{Period: year, Components: []tax.Tax{tax.CBS, tax.IBSState}, Collection: tax.Conditional, Contributions: true, Evidence: e}},
		Bands: []tax.Band{
			band(0, 18_000_000, "6", 0, "4", "3.5", "12.82", "2.78", "43.4", "33.5"),
			band(18_000_000, 36_000_000, "11.2", 936_000, "4", "3.5", "14.05", "3.05", "43.4", "32"),
			top},
	})
	if err != nil {
		t.Fatal(err)
	}
	return table
}

func centavos(t *testing.T, value string) int64 {
	t.Helper()
	if value == "" {
		return 0
	}
	whole, cents, ok := strings.Cut(value, ".")
	n := int64(0)
	for _, r := range whole + cents {
		if r < '0' || r > '9' {
			t.Fatal("not a decimal")
		}
		n = n*10 + int64(r-'0')
	}
	if !ok || len(cents) != 2 {
		t.Fatal("two decimals expected")
	}
	return n
}

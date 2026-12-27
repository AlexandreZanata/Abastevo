package anpsource

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

const contracts = "../../../../contracts/testdata/anp-source/"

func TestTheEmbeddedTablesAreTheContract(t *testing.T) {
	for name, embedded := range map[string][]byte{
		"layout-survey-v1.json": layoutJSON, "vocabulary-v1.json": vocabularyJSON, "layout-registry-v1.json": registryJSON,
		"city-names-v1.json": citiesJSON,
	} {
		contract, err := os.ReadFile(contracts + name)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(contract, embedded) {
			t.Errorf("%s: copy the contract file over the one beside this test", name)
		}
	}
}

// Every table that decides how a file is read changes the edition.
func TestTheEditionIsOfTheTables(t *testing.T) {
	if Edition() != edition(layoutJSON, vocabularyJSON) || len(Edition()) != 8 {
		t.Errorf("edition = %q", Edition())
	}
	other := bytes.Replace(layoutJSON, []byte("PRECO DE VENDA"), []byte("PRECO DO POSTO"), 1)
	words := bytes.Replace(vocabularyJSON, []byte("GASOLINA C E30"), []byte("GASOLINA C E35"), 1)
	if edition(other, vocabularyJSON) == Edition() || edition(layoutJSON, words) == Edition() {
		t.Error("another name keeps the edition")
	}
}

// A name that is not in its folded form is never found, and one name for two
// things would depend on the order of a map.
func TestEveryNameIsFoldedAndHasOneMeaning(t *testing.T) {
	for _, kind := range []Kind{Station, Summary} {
		seen := map[string]string{}
		keys := 0
		for _, column := range Columns(kind) {
			for _, name := range column.Names {
				if Fold(name) != name || seen[name] != "" {
					t.Errorf("%s column %s: %q is not folded or is also %q", kind, column.Key, name, seen[name])
				}
				seen[name] = column.Key
				keys++
			}
		}
		if keys == 0 || len(load().keys[kind]) != keys {
			t.Errorf("%s: %d names, %d found", kind, keys, len(load().keys[kind]))
		}
		for label, product := range load().products[kind] {
			if Fold(label) != label || slices.Contains(load().unclear[kind], label) {
				t.Errorf("%s label %q of %s is not folded or is also ambiguous", kind, label, product)
			}
		}
		for _, label := range load().unclear[kind] {
			if Fold(label) != label {
				t.Errorf("%s label %q is not folded", kind, label)
			}
		}
	}
	var v vocabulary
	decode(t, vocabularyJSON, &v)
	for _, kind := range []Kind{Station, Summary} {
		labels := 0
		for _, spellings := range v.Kinds[kind].Products {
			labels += len(spellings)
		}
		if labels == 0 || labels != len(load().products[kind]) {
			t.Errorf("%s: %d labels, %d found", kind, labels, len(load().products[kind]))
		}
	}
	units := 0
	for unit, spellings := range v.Units {
		for _, spelling := range spellings {
			if got, ok := UnitOf(spelling); !ok || got != unit {
				t.Errorf("unit %q = %q, want %q", spelling, got, unit)
			}
			units++
		}
	}
	if units != len(load().units) {
		t.Errorf("%d units, %d found", units, len(load().units))
	}
}

// Every fuel of the survey has the unit of the kernel and a range inside the
// general bounds, and the labels that the kernel knows keep their meaning.
func TestTheContractAgreesWithTheKernel(t *testing.T) {
	for product, bounds := range load().prices {
		unit, err := kernel.Product(product).Unit()
		if err != nil || string(unit) != bounds.Unit || bounds.Min < kernel.MinMilliBRL || bounds.Max > kernel.MaxMilliBRL || bounds.Min >= bounds.Max {
			t.Errorf("%s: %+v, kernel unit %q, %v", product, bounds, unit, err)
		}
	}
	for _, kind := range []Kind{Station, Summary} {
		for label, product := range load().products[kind] {
			if _, ok := PlausiblePrice(product); !ok {
				t.Errorf("%s label %q: no price range for %q", kind, label, product)
			}
		}
	}
	for _, label := range []string{
		"ETANOL", "GASOLINA COMUM", "GASOLINA ADITIVADA", "ÓLEO DIESEL S500", "OLEO DIESEL S10", "DIESEL S500", "DIESEL S10", "GNV", "GLP P13", "GLP",
	} {
		want, err := kernel.ParseProduct(label)
		if got, known, _ := ProductOf(Station, label); err != nil || !known || got != string(want) {
			t.Errorf("%q = %q, kernel %q, %v", label, got, want, err)
		}
	}
}

func TestProductOf(t *testing.T) {
	for _, tc := range []struct {
		kind             Kind
		label, product   string
		known, ambiguous bool
	}{
		{Station, "Gasolina C  Comum", "GASOLINE_REGULAR", true, false},
		{Station, "GASOLINA C COMUM E30", "GASOLINE_REGULAR", true, false},
		{Station, "ETANOL HIDRATADO", "ETHANOL", true, false},
		{Station, "ÓLEO DIESEL B S10", "DIESEL_S10", true, false},
		{Station, "ÓLEO DIESEL B15 S10", "DIESEL_S10", true, false},
		{Station, "ÓLEO DIESEL B10", "", false, true},
		{Station, "ÓLEO DIESEL", "", false, true},
		{Station, "DIESEL", "", false, true},
		{Station, "GASOLINA", "", false, true},
		{Station, "GASOLINA PODIUM", "", false, false},
		{Summary, "ÓLEO DIESEL", "DIESEL_S500", true, false},
		{Summary, "ÓLEO DIESEL S10", "DIESEL_S10", true, false},
	} {
		product, known, ambiguous := ProductOf(tc.kind, tc.label)
		if product != tc.product || known != tc.known || ambiguous != tc.ambiguous {
			t.Errorf("%s %q = %q, %v, %v", tc.kind, tc.label, product, known, ambiguous)
		}
	}
}

func TestUnitOf(t *testing.T) {
	for text, want := range map[string]string{
		"R$ / litro": "L", "R$/l": "L", "R$ / m³": "M3", "R$ / m3": "M3", "R$ / 13 kg": "KG_13", "R$/13Kg": "KG_13",
		"R$ / kg": "", "KG": "", "R$ / 1000 litros": "", "R$ / 45 kg": "", "": "",
	} {
		if got, known := UnitOf(text); got != want || known != (want != "") {
			t.Errorf("UnitOf(%q) = %q, %v; want %q", text, got, known, want)
		}
	}
}

func decode(t *testing.T, raw []byte, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatal(err)
	}
}

// One name for two columns would hold every file, and a separator is one byte.
func TestTheRegistryLayoutIsClear(t *testing.T) {
	seen := map[string]string{}
	for _, column := range RegistryColumns() {
		if len(column.Names) == 0 || column.Names[0] != column.Key {
			t.Errorf("%s does not start with the name that ANP uses", column.Key)
		}
		for _, name := range column.Names {
			if Fold(name) != name || seen[name] != "" {
				t.Errorf("column %s: %q is not folded or is also %q", column.Key, name, seen[name])
			}
			seen[name] = column.Key
		}
	}
	if len(RegistryColumns()) != 13 || string(RegistrySeparators()) != ";,\t" {
		t.Errorf("%d columns, separators %q", len(RegistryColumns()), string(RegistrySeparators()))
	}
}

// A name in this table sends a station to a city, so it must be of one city only.
func TestEveryOtherNameOfACityIsCertain(t *testing.T) {
	listed := map[string]bool{}
	for _, city := range Cities() {
		entry, known := municipalities.ByCode(city.IBGE)
		if !known || entry.UF != city.UF || listed[city.IBGE] || len(city.Names) < 2 {
			t.Errorf("%s: unknown, repeated or without another name", city.IBGE)
		}
		listed[city.IBGE] = true
		current, names := false, map[string]bool{}
		for _, name := range city.Names {
			code, found := municipalities.Code(city.UF, name)
			if found && code != city.IBGE {
				t.Errorf("%s is the name of %s, not of %s", name, code, city.IBGE)
			}
			current = current || found
			if names[Fold(name)] {
				t.Errorf("%s: %s is there twice", city.IBGE, name)
			}
			names[Fold(name)] = true
		}
		if !current {
			t.Errorf("%s: the name of IBGE is not there", city.IBGE)
		}
	}
}

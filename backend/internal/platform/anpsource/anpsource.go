// Package anpsource holds the shared names of the ANP files: how each column,
// fuel and unit of the weekly survey is written in each kind of file, and the
// form of the station registry. The same tables are in
// contracts/testdata/anp-source, where the other readers take them from.
package anpsource

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"
)

//go:embed layout-survey-v1.json
var layoutJSON []byte

//go:embed vocabulary-v1.json
var vocabularyJSON []byte

// Kind says which file of the week is read: one word can mean one thing in the
// summary and nothing in the station file.
type Kind string

// The two files that ANP publishes for a week.
const (
	Station Kind = "station"
	Summary Kind = "summary"
)

// Keys of the station columns that the server reads.
const (
	CNPJ        = "cnpj"
	LegalName   = "legal_name"
	TradeName   = "trade_name"
	City        = "city"
	State       = "state"
	Product     = "product"
	Unit        = "unit"
	Price       = "price"
	CollectedOn = "collected_on"
)

// Column is one known column with its exact folded names.
type Column struct {
	Key      string   `json:"key"`
	Required bool     `json:"required"`
	Names    []string `json:"names"`
}

type layout struct {
	HeaderScanRows int               `json:"header_scan_rows"`
	Kinds          map[Kind][]Column `json:"kinds"`
}

type vocabulary struct {
	Kinds map[Kind]struct {
		Products  map[string][]string `json:"products"`
		Ambiguous []string            `json:"ambiguous"`
	} `json:"kinds"`
	Units  map[string][]string   `json:"units"`
	Prices map[string]PriceRange `json:"prices"`
}

// PriceRange bounds a plausible price of a fuel in thousandths of a real.
type PriceRange struct {
	Unit string `json:"unit"`
	Min  int64  `json:"min"`
	Max  int64  `json:"max"`
}

type tables struct {
	scanRows int
	columns  map[Kind][]Column
	keys     map[Kind]map[string]string // folded name to column key
	products map[Kind]map[string]string // folded label to product
	unclear  map[Kind][]string
	units    map[string]string // folded unit to unit
	prices   map[string]PriceRange
}

var load = sync.OnceValue(func() tables {
	var l layout
	var v vocabulary
	if err := json.Unmarshal(layoutJSON, &l); err != nil {
		panic("anpsource: " + err.Error())
	}
	if err := json.Unmarshal(vocabularyJSON, &v); err != nil {
		panic("anpsource: " + err.Error())
	}
	t := tables{
		scanRows: l.HeaderScanRows, columns: l.Kinds, prices: v.Prices, units: inverse(v.Units),
		keys: map[Kind]map[string]string{}, products: map[Kind]map[string]string{}, unclear: map[Kind][]string{},
	}
	for kind, columns := range l.Kinds {
		names := map[string][]string{}
		for _, column := range columns {
			names[column.Key] = column.Names
		}
		t.keys[kind] = inverse(names)
	}
	for kind, words := range v.Kinds {
		t.products[kind], t.unclear[kind] = inverse(words.Products), words.Ambiguous
	}
	return t
})

func inverse(names map[string][]string) map[string]string {
	out := map[string]string{}
	for key, spellings := range names {
		for _, spelling := range spellings {
			out[spelling] = key
		}
	}
	return out
}

// Edition changes with every change of the survey tables, so a release that only
// adds a name counts as another reader of the files.
func Edition() string { return edition(layoutJSON, vocabularyJSON) }

func edition(tables ...[]byte) string {
	hash := sha256.New()
	for _, table := range tables {
		sum := sha256.Sum256(table)
		hash.Write(sum[:])
	}
	return hex.EncodeToString(hash.Sum(nil)[:4])
}

// HeaderScanRows is how far from the top the header may be.
func HeaderScanRows() int { return load().scanRows }

// Columns lists the known columns of a kind of file. Callers must not change it.
func Columns(kind Kind) []Column { return load().columns[kind] }

// ColumnKey finds the column that a header cell names.
func ColumnKey(kind Kind, title string) (key string, known bool) {
	key, known = load().keys[kind][Fold(title)]
	return key, known
}

// ProductOf finds the fuel of a label. An ambiguous label names more than one
// fuel; a label that is neither known nor ambiguous is a new one.
func ProductOf(kind Kind, label string) (product string, known, ambiguous bool) {
	label = Fold(label)
	if product, known = load().products[kind][label]; known {
		return product, true, false
	}
	return "", false, slices.Contains(load().unclear[kind], label)
}

// UnitOf finds the unit of a price, such as "R$ / 13 kg".
func UnitOf(text string) (unit string, known bool) {
	unit, known = load().units[strings.ReplaceAll(strings.ReplaceAll(Fold(text), "³", "3"), " ", "")]
	return unit, known
}

// PlausiblePrice returns the bounds of a price of the fuel.
func PlausiblePrice(product string) (PriceRange, bool) {
	bounds, ok := load().prices[product]
	return bounds, ok
}

// Fold is the comparison form of a name: upper case, no accents and one space
// between words.
func Fold(text string) string {
	return strings.Join(strings.Fields(accents.Replace(strings.ToUpper(text))), " ")
}

var accents = strings.NewReplacer(
	"À", "A", "Á", "A", "Â", "A", "Ã", "A", "Ä", "A",
	"È", "E", "É", "E", "Ê", "E", "Ë", "E",
	"Ì", "I", "Í", "I", "Î", "I", "Ï", "I",
	"Ò", "O", "Ó", "O", "Ô", "O", "Õ", "O", "Ö", "O",
	"Ù", "U", "Ú", "U", "Û", "U", "Ü", "U",
	"Ç", "C", "Ñ", "N",
)

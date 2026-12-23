// Package municipalities holds the embedded IBGE municipality table and finds
// the IBGE code of a city from its state and name. It performs no I/O.
package municipalities

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
)

//go:embed ibge-municipalities.json
var raw []byte

// Entry is one municipality: its upper-case IBGE name and the state letters.
type Entry struct {
	Name string `json:"n"`
	UF   string `json:"u"`
}

type tables struct {
	byCode map[string]Entry
	byName map[string]string
	// joined holds the names with an apostrophe as ANP writes them, in one word:
	// "SANTANA DO LIVRAMENTO" for "SANT'ANA DO LIVRAMENTO".
	joined map[string]string
	states map[string]string
}

var load = sync.OnceValue(func() tables {
	t := tables{byCode: map[string]Entry{}, byName: map[string]string{}, joined: map[string]string{}, states: map[string]string{}}
	if err := json.Unmarshal(raw, &t.byCode); err != nil {
		panic("municipalities: embedded table is not JSON")
	}
	for code, entry := range t.byCode {
		t.states[entry.UF] = code[:2]
		t.byName[entry.UF+"/"+Fold(entry.Name)] = code
		if strings.Contains(entry.Name, "'") {
			t.joined[entry.UF+"/"+Fold(strings.ReplaceAll(entry.Name, "'", ""))] = code
		}
	}
	return t
})

// Raw returns the embedded table. Callers must not change it.
func Raw() []byte { return raw }

// ByCode returns the municipality of an IBGE code.
func ByCode(code string) (Entry, bool) {
	entry, ok := load().byCode[code]
	return entry, ok
}

// Code finds the seven-digit IBGE code of a city. The state may be its letters
// or its name. Case, accents, hyphens and apostrophes do not matter; an
// unknown city is reported, never guessed.
func Code(state, city string) (string, bool) {
	uf := Fold(state)
	if letters, ok := stateLetters[uf]; ok {
		uf = letters
	}
	key := uf + "/" + Fold(city)
	if code, ok := load().byName[key]; ok {
		return code, true
	}
	code, ok := load().joined[key]
	return code, ok
}

// StateCode returns the two digits that open every municipality code of a state.
func StateCode(uf string) (string, bool) {
	code, ok := load().states[uf]
	return code, ok
}

var foldLetters = strings.NewReplacer(
	"À", "A", "Á", "A", "Â", "A", "Ã", "A", "Ä", "A",
	"È", "E", "É", "E", "Ê", "E", "Ë", "E",
	"Ì", "I", "Í", "I", "Î", "I", "Ï", "I",
	"Ò", "O", "Ó", "O", "Ô", "O", "Õ", "O", "Ö", "O",
	"Ù", "U", "Ú", "U", "Û", "U", "Ü", "U",
	"Ç", "C", "-", " ", "'", " ", "’", " ", "`", " ",
)

// Fold is the comparison form of a place name.
func Fold(name string) string {
	return strings.Join(strings.Fields(foldLetters.Replace(strings.ToUpper(name))), " ")
}

var stateLetters = map[string]string{
	"ACRE": "AC", "ALAGOAS": "AL", "AMAPA": "AP", "AMAZONAS": "AM", "BAHIA": "BA",
	"CEARA": "CE", "DISTRITO FEDERAL": "DF", "ESPIRITO SANTO": "ES", "GOIAS": "GO",
	"MARANHAO": "MA", "MATO GROSSO": "MT", "MATO GROSSO DO SUL": "MS", "MINAS GERAIS": "MG",
	"PARA": "PA", "PARAIBA": "PB", "PARANA": "PR", "PERNAMBUCO": "PE", "PIAUI": "PI",
	"RIO DE JANEIRO": "RJ", "RIO GRANDE DO NORTE": "RN", "RIO GRANDE DO SUL": "RS",
	"RONDONIA": "RO", "RORAIMA": "RR", "SANTA CATARINA": "SC", "SAO PAULO": "SP",
	"SERGIPE": "SE", "TOCANTINS": "TO",
}

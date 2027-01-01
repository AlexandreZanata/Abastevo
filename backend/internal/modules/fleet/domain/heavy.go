package domain

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// heavyWords name a truck, a bus, a tractor or a trailer in the category that
// the company wrote, without accents and in one case.
var heavyWords = map[string]bool{
	"caminhao": true, "caminhoes": true, "carreta": true, "carretas": true, "bitrem": true, "rodotrem": true, "treminhao": true, "cavalo": true, "truck": true, "truque": true,
	"toco": true, "bitruck": true, "basculante": true, "cacamba": true, "onibus": true, "microonibus": true, "trator": true, "tratores": true, "reboque": true, "semirreboque": true,
}

// HeavyAsset answers whether height, weight or cargo limits may close a car
// route to the asset (BR-ROUTE-010): a machine, a vehicle whose policy asks for
// a licence C, D or E, or one whose category names a heavy vehicle.
func HeavyAsset(kind Kind, category, licence string) bool {
	if kind == Machine || licence == "C" || licence == "D" || licence == "E" {
		return true
	}
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(category))
	for _, word := range strings.FieldsFunc(plain, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if heavyWords[word] {
			return true
		}
	}
	return false
}

// Package ncm checks exact membership in a dated official publication.
// It does not determine the applicable classification or tax treatment.
package ncm

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"sort"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/product"
)

// MDIC, Resolução Gecex 272/2021, Annex I. Reproduce from the reviewed
// workbook with scripts/fiscal_ncm/verify.py --archive FILE --extract.
// Only the numerical codes are included. See docs/enterprise/fiscal/ncm.md.
//
//go:embed codes.txt
var codes string

const (
	count  = 10516
	width  = 9 // eight ASCII digits and LF
	digest = "e1636314fd02808cdfaee8944183bd6c507ba4965a547bb48b956bc3b1eab45a"
)

func verified(s string) bool {
	if len(s) != count*width {
		return false
	}
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:]) == digest
}

var ready = verified(codes)

func at(i int) string { return codes[i*width : i*width+width-1] }

// Lookup uses the fixed-width records in place. A failed integrity check
// is distinct from a valid publication in which a code is absent.
func Lookup(code string) (product.NCMReference, bool) {
	if !ready {
		return product.NCMReference{}, false
	}
	pos := sort.Search(count, func(i int) bool { return at(i) >= code })
	return product.NCMReference{Edition: "2026-12-10", Listed: pos < count && at(pos) == code}, true
}

package event

import (
	"regexp"
	"slices"
	"strings"
)

var pathPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*(/[A-Za-z][A-Za-z0-9]*){1,5}$`)

// Ajuste SINIEF 07/05 clause 14-A items I to V, extended to every field that
// identifies the document or a party. A path is refused with its parents and
// children, so a wider path cannot hide a forbidden one.
var forbiddenPaths = []string{
	"emit", "dest", "avulsa", "total", "cobr", "pag", "exporta", "det/imposto", "det/impostoDevol", "det/prod/detExport",
	"det/prod/qCom", "det/prod/vUnCom", "det/prod/vProd", "det/prod/qTrib", "det/prod/vUnTrib", "det/prod/vFrete", "det/prod/vSeg",
	"det/prod/vDesc", "det/prod/vOutro", "det/prod/indTot", "transp/retTransp",
	"ide/cUF", "ide/cNF", "ide/mod", "ide/serie", "ide/nNF", "ide/dhEmi", "ide/dhSaiEnt", "ide/tpNF", "ide/tpEmis", "ide/cDV", "ide/tpAmb", "ide/finNFe",
}

func forbidden(path string) bool {
	return !pathPattern.MatchString(path) || slices.ContainsFunc(forbiddenPaths, func(p string) bool {
		return p == path || strings.HasPrefix(path, p+"/") || strings.HasPrefix(p, path+"/")
	})
}

// letter builds the cumulative text of B-BR-FIS-162. The latest letter
// replaces the earlier ones, so it must repeat every corrected path.
func letter(o Original, r Request, rule Rule) (string, []string, error) {
	if r.Reason != "" || r.Substitute != nil || len(r.Corrections) == 0 {
		return "", nil, BadText
	}
	var parts, fields []string
	for _, c := range r.Corrections {
		if forbidden(c.Path) {
			return "", nil, ForbiddenField
		}
		if !slices.Contains(rule.Fields, c.Path) {
			return "", nil, UnreviewedField
		}
		if slices.Contains(fields, c.Path) || !Text(c.Text, 1, 1000) {
			return "", nil, BadText
		}
		fields = append(fields, c.Path)
		parts = append(parts, c.Path+": "+c.Text)
	}
	if (o.LastSequence == 0) != (len(o.Corrected) == 0) ||
		slices.ContainsFunc(o.Corrected, func(p string) bool { return !slices.Contains(fields, p) }) {
		return "", nil, LostCorrection
	}
	text := strings.Join(parts, "; ")
	if !Text(text, 15, 1000) {
		return "", nil, BadText
	}
	return text, fields, nil
}

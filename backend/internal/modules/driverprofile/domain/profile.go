package domain

import "regexp"

var alias = regexp.MustCompile("^[a-z0-9]{4}-[a-z0-9]{4}-[a-z0-9]{4}$")
var city = regexp.MustCompile("^[0-9]{7}$")

func ValidAlias(value string) bool { return alias.MatchString(value) }

// Municipality codes start with the two-digit IBGE state code. Never
// silently widen an invalid municipality or state request to a national one.
func ValidScope(state, municipality string) bool {
	if state == "" {
		return municipality == ""
	}
	prefix, ok := stateCodes[state]
	return ok && (municipality == "" || city.MatchString(municipality) && municipality[:2] == prefix)
}

var stateCodes = map[string]string{
	"RO": "11", "AC": "12", "AM": "13", "RR": "14", "PA": "15", "AP": "16", "TO": "17",
	"MA": "21", "PI": "22", "CE": "23", "RN": "24", "PB": "25", "PE": "26", "AL": "27", "SE": "28", "BA": "29",
	"MG": "31", "ES": "32", "RJ": "33", "SP": "35", "PR": "41", "SC": "42", "RS": "43",
	"MS": "50", "MT": "51", "GO": "52", "DF": "53",
}

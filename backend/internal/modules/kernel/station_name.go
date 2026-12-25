package kernel

import (
	"regexp"
	"strings"
)

// cpfShapedToken matches a standalone 11-digit, NNNNNNNNN-NN or NNN.NNN.NNN-NN
// token, the same shape the portal privacy check refuses.
var cpfShapedToken = regexp.MustCompile(`(^|[^0-9A-Za-z])([0-9]{9}-?[0-9]{2}|[0-9]{3}\.[0-9]{3}\.[0-9]{3}-[0-9]{2})([^0-9A-Za-z]|$)`)

// mayHoldCPF is the cheap first test: the token needs eleven digits, and almost
// no station name has that many. It never decides that a token is present.
func mayHoldCPF(text string) bool {
	digits := 0
	for i := range len(text) {
		if c := text[i]; '0' <= c && c <= '9' {
			digits++
		}
	}
	return digits >= 11
}

// HasCPFShapedToken reports whether text holds a standalone CPF-shaped
// token. Free text that cannot be minimized without changing its meaning
// (an editorial post body) is kept out of public exports instead.
func HasCPFShapedToken(text string) bool {
	return mayHoldCPF(text) && cpfShapedToken.MatchString(text)
}

// PublicStationName minimizes an official station name for every public
// surface (B-BR-017): MEI legal names often carry the owner's CPF, which is
// never public. A name left empty falls back to the establishment CNPJ.
func PublicStationName(name, cnpj string) string {
	original := strings.TrimSpace(name)
	for HasCPFShapedToken(name) {
		name = cpfShapedToken.ReplaceAllString(name, "$1$3")
	}
	name = strings.Join(strings.Fields(name), " ")
	if name == "" && original != "" {
		if cnpj != "" {
			return "Posto " + cnpj
		}
		return "Posto"
	}
	return name
}

// PublicStationLegalName keeps source formatting while removing personal CPF
// tokens. The private legal value is retained separately; no label is invented
// when minimization leaves no name.
func PublicStationLegalName(name string) string {
	for HasCPFShapedToken(name) {
		name = cpfShapedToken.ReplaceAllString(name, "$1$3")
	}
	if strings.TrimSpace(name) == "" {
		return ""
	}
	return name
}

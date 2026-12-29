package event

import (
	"regexp"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// Series 890 and above belong to other issuing processes and to persons.
var keyPattern = regexp.MustCompile(`^51([0-9]{2}(?:0[1-9]|1[0-2]))([0-9A-Z]{12}[0-9]{2})(55|65)([0-9]{3})([0-9]{9})([19])[0-9]{8}[0-9]$`)

// Key is a checked restricted access key. Its shape proves no authorization.
type Key struct {
	private
	Text, YearMonth, Issuer, Model, Series, Number, Emission string
}

// ParseKey accepts Mato Grosso keys of normal issue or offline contingency.
func ParseKey(text string) (Key, error) {
	m := keyPattern.FindStringSubmatch(text)
	if m == nil || !company(m[2]) || m[4] == "000" || m[4] > "889" || m[5] == "000000000" || digit(text[:43]) != text[43] {
		return Key{}, BadKey
	}
	return Key{Text: text, YearMonth: m[1], Issuer: m[2], Model: m[3], Series: m[4], Number: m[5], Emission: m[6]}, nil
}

func company(s string) bool {
	id, err := kernel.ParseCNPJ(s)
	return err == nil && id.Normalized() == s && s != "00000000000000"
}

// digit is modulo 11 over ASCII minus 48 with weights 2 to 9 from the right.
func digit(body string) byte {
	sum := 0
	for i := range len(body) {
		sum += int(body[len(body)-1-i]-'0') * (2 + i%8)
	}
	if dv := 11 - sum%11; dv < 10 {
		return byte('0' + dv)
	}
	return '0'
}

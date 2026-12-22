package jobs

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// safeErrorLimit bounds the error text of one log line, in bytes.
const safeErrorLimit = 300

// An error text can carry a signed URL, a host, an address, an account id or
// a coordinate from the payload or the SQL that failed. B-BR-011 keeps all of
// them out of the logs; the words that name the cause stay.
var unsafeErrorParts = []struct {
	pattern *regexp.Regexp
	mark    string
}{
	{regexp.MustCompile(`[A-Za-z][A-Za-z0-9+.-]*://\S+`), "[url]"},
	{regexp.MustCompile(`[^\s@"'<>]+@[^\s@"'<>]+`), "[email]"},
	{regexp.MustCompile(`(?i)\b(host|user|database|password|token|secret|key)=\S+`), "$1=[redacted]"},
	{regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`), "[id]"},
	{regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b(:\d+)?`), "[ip]"},
	{regexp.MustCompile(`\[?\b[0-9A-Fa-f]{0,4}(:[0-9A-Fa-f]{0,4}){3,7}\b\]?(:\d+)?`), "[ip]"},
	{regexp.MustCompile(`\b[A-Za-z0-9_-]{32,}={0,2}`), "[token]"},
}

var (
	longNumber = regexp.MustCompile(`-?\b(\d[\d./-]{6,}\d|\d+[.,]\d{3,})\b`)
	plainDate  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

// SafeError renders an error for the operator log: one bounded line without
// links, addresses, identifiers or long numbers.
func SafeError(err error) string {
	if err == nil {
		return ""
	}
	return safeText(err.Error())
}

func safeText(text string) string {
	// A hostile or accidental megabyte must not reach the expressions.
	if len(text) > 8*safeErrorLimit {
		text = text[:8*safeErrorLimit]
	}
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return ' '
		}
		return r
	}, text)
	for _, part := range unsafeErrorParts {
		text = part.pattern.ReplaceAllString(text, part.mark)
	}
	text = longNumber.ReplaceAllStringFunc(text, func(number string) string {
		if plainDate.MatchString(number) {
			return number
		}
		return "[number]"
	})
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > safeErrorLimit {
		cut := safeErrorLimit
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text = text[:cut]
	}
	return text
}

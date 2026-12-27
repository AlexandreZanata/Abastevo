package httpapi

import (
	"strings"
	"testing"
)

// A field may come once, under any spelling that the decoder takes for it.
func TestDecodeJSONRefusesOneFieldTwice(t *testing.T) {
	type body struct {
		Status string            `json:"status"`
		Marks  int               `json:"marks"`
		Notes  map[string]string `json:"notes"`
	}
	for name, raw := range map[string]string{
		"same name":            `{"status":"a","status":"b"}`,
		"other case":           `{"status":"a","STATUS":"b"}`,
		"long s":               `{"status":"a","\u017ftatus":"b"}`,
		"long s first":         `{"mark\u017f":1,"marks":2}`,
		"kelvin sign":          `{"marks":1,"mar\u212as":2}`,
		"inside an object":     `{"status":"a","notes":{"SITE":"a","\u017fite":"b"}}`,
		"greek sigma in a map": `{"notes":{"\u03c3":"a","\u03c2":"b"}}`,
	} {
		var got body
		if err := DecodeJSON([]byte(raw), &got); err == nil {
			t.Errorf("%s: decoded as %+v", name, got)
		}
	}
	var got body
	raw := `{"status":"ſtatus","marks":2,"notes":{"ação":"a","acao":"b","açaí":"c","rua ß":"d","rua ss":"e","k":"f","s":"g"}}`
	if err := DecodeJSON([]byte(raw), &got); err != nil || got.Status != "ſtatus" || len(got.Notes) != 7 {
		t.Fatalf("different names: %+v, %v", got, err)
	}
}

// The names that the apps, the panels and the integrations send are ASCII. For
// them the rule is the plain comparison without case.
func TestDecodeJSONComparesASCIINamesWithoutCase(t *testing.T) {
	for a := byte(' '); a < 0x7f; a++ {
		for b := byte(' '); b < 0x7f; b++ {
			if strings.ContainsRune("\"\\", rune(a)) || strings.ContainsRune("\"\\", rune(b)) {
				continue
			}
			got := map[string]int{}
			err := DecodeJSON([]byte(`{"`+string(rune(a))+`":1,"`+string(rune(b))+`":2}`), &got)
			if same := strings.EqualFold(string(rune(a)), string(rune(b))); (err != nil) != same {
				t.Errorf("%q and %q: %v", a, b, err)
			}
		}
	}
}

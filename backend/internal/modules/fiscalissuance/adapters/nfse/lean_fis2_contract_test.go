package nfse

import (
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func TestLeanFis2ServiceRefusal(t *testing.T) {
	type in struct {
		Codes    []string
		Document bool
		Alerts   int
	}
	leancontract.Replay(t, "fis2/service-refusal", func(c in) bool {
		r := reply{Alerts: make([]message, c.Alerts)}
		for _, code := range c.Codes {
			r.Errors = append(r.Errors, message{Code: code, Description: "synthetic text"})
		}
		if !c.Document {
			return r.definitive()
		}
		// Either trace of a document is enough.
		key, xml := r, r
		key.Key, xml.XML = fakeKey, "synthetic"
		if key.definitive() != xml.definitive() {
			t.Error("the key and the document answer differently")
		}
		return key.definitive()
	})
}

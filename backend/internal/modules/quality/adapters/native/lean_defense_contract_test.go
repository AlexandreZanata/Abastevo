package native

import (
	"html"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is in contracts/lean/Abastevo/Rules/DefenseFine.lean.

// B-BR-FINE-01.
func TestLeanDefenseFinePeriod(t *testing.T) {
	type out struct {
		Period  string
		Current bool
	}
	leancontract.Replay(t, "defense/fine-period", func(name string) *out {
		raw := "https://www.gov.br" + FineResourcePrefix + name
		period, err := FineResourcePeriod(raw)
		if (err == nil) != (ValidateFineResourceSelection(raw, period) == nil) {
			t.Errorf("%s: the import and the listing disagree", name)
		}
		if err != nil {
			return nil
		}
		return &out{period, CurrentFineProfile(period)}
	})
}

// B-BR-FINE-02.
func TestLeanDefenseFineListing(t *testing.T) {
	type out struct{ Read, Told []string }
	leancontract.Replay(t, "defense/fine-listing", func(links []string) out {
		body := "<h1>page</h1>"
		for i, link := range links {
			quote := []string{`"`, `'`}[i%2]
			body += "<a class=x href=" + quote + html.EscapeString(link) + quote + ">label</a>\n"
		}
		listing, err := ParseFineListingPage(FineListingPage, []byte(body))
		// Without a file to read the page is refused, and the unknown ones are still named.
		if (err != nil) != (len(listing.Refs) == 0) {
			t.Errorf("%d files to read and the error %v", len(listing.Refs), err)
		}
		got := out{Read: []string{}, Told: append([]string{}, listing.Unknown...)}
		for _, ref := range listing.Refs {
			got.Read = append(got.Read, ref.URL)
		}
		return got
	})
}

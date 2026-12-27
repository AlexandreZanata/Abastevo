package jobs

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/adapters/source"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// The daily check of the sources reads the page as discovery does.
func TestNewestListedWeek(t *testing.T) {
	now := time.Date(2026, 12, 24, 11, 0, 0, 0, time.UTC)
	first := source.ANPFilesBase + "2026/revendas_lpc_2026-12-06_2026-12-12.xlsx"
	newest := source.ANPFilesBase + "2026/revendas_lpc_2026-12-13_2026-12-19.xlsx"
	second := source.SecondRoot()
	for _, tc := range []struct {
		name, address, page string
		end, code           string
	}{
		{"the newest of two weeks", source.ANPListingURL,
			weekOnPage("13/12/2026 a 19/12/2026", newest) + weekOnPage("06/12/2026 a 12/12/2026", first), "2026-12-19", ""},
		{"Monday to Sunday above the same week", source.ANPListingURL, weekOnPage("14/12/2026 a 20/12/2026", newest), "2026-12-19", ""},
		{"a week in the next year is a typing error", source.ANPListingURL,
			weekOnPage("13/12/2027 a 19/12/2027", newest) + weekOnPage("06/12/2026 a 12/12/2026", first), "2026-12-12", ""},
		{"a week without its file yet", source.ANPListingURL,
			weekOnPage("13/12/2026 a 19/12/2026") + weekOnPage("06/12/2026 a 12/12/2026", first), "2026-12-12", ""},
		{"the second known place", second.ListingURL,
			weekOnPage("13/12/2026 a 19/12/2026", second.FilesBase+"2026/revendas_lpc_2026-12-13_2026-12-19.xlsx"), "2026-12-19", ""},
		{"no week", source.ANPListingURL, "<p>Página em manutenção</p>", "", domain.HoldNoWeekLinks},
		{"weeks without files", source.ANPListingURL, weekOnPage("13/12/2026 a 19/12/2026"), "", domain.HoldNoWeekLinks},
		{"nothing at all", source.ANPListingURL, "", "", domain.HoldNoWeekLinks},
		{"a file in another place", source.ANPListingURL,
			weekOnPage("13/12/2026 a 19/12/2026", "https://files.example.test/revendas_lpc_2026-12-13_2026-12-19.xlsx") +
				weekOnPage("06/12/2026 a 12/12/2026", first), "", domain.HoldUnknownAddress},
	} {
		end, code := NewestListed(tc.address, []byte(tc.page), now)
		got := ""
		if !end.IsZero() {
			got = end.Format(time.DateOnly)
		}
		if got != tc.end || code != tc.code {
			t.Errorf("%s: %q %q, want %q %q", tc.name, got, code, tc.end, tc.code)
		}
	}
}

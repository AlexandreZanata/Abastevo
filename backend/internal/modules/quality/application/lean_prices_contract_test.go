package application

import (
	"strconv"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

func leanPricesMonth(number int) string { return "2026-0" + strconv.Itoa(number) }

func leanPricesNumber(t *testing.T, month string) int {
	t.Helper()
	number, err := strconv.Atoi(month[len(month)-1:])
	if err != nil {
		t.Fatal(err)
	}
	return number
}

func leanPricesBytes(number int) string {
	if number == 0 {
		return ""
	}
	return strconv.Itoa(number)
}

func TestLeanPricesAnnualArchive(t *testing.T) {
	type in struct {
		Months   []int `json:"months"`
		Listed   []int `json:"listed"`
		Recorded []int `json:"recorded"`
	}
	leancontract.Replay(t, "prices/annual-archive", func(c in) []int {
		var entries []InventoryEntry
		for _, month := range c.Months {
			entries = append(entries, InventoryEntry{Label: leanPricesMonth(month), URL: "https://anp.test/2026.zip", SHA256: "ab", Member: leanPricesMonth(month) + ".csv"})
		}
		var listed []string
		for _, month := range c.Listed {
			listed = append(listed, leanPricesMonth(month))
		}
		var recorded []RecordedEdition
		for _, month := range c.Recorded {
			recorded = append(recorded, RecordedEdition{Label: leanPricesMonth(month)})
		}
		taken := []int{}
		for _, entry := range FromAnnualArchive(entries, listed, recorded) {
			taken = append(taken, leanPricesNumber(t, entry.Label))
		}
		return taken
	})
}

func TestLeanPricesQualityPlan(t *testing.T) {
	type in struct {
		Label    int  `json:"label"`
		Address  bool `json:"address"`
		Bytes    int  `json:"bytes"`
		Recorded []struct {
			Label int   `json:"label"`
			Bytes []int `json:"bytes"`
		} `json:"recorded"`
	}
	type out struct {
		Action  string `json:"action"`
		AliasOf *int   `json:"alias_of"`
	}
	leancontract.Replay(t, "prices/quality-plan", func(c in) out {
		entry := InventoryEntry{Label: leanPricesMonth(c.Label), SHA256: leanPricesBytes(c.Bytes)}
		if c.Address {
			entry.URL = "https://anp.test/" + entry.Label + ".zip"
		}
		var recorded []RecordedEdition
		for _, r := range c.Recorded {
			edition := RecordedEdition{Label: leanPricesMonth(r.Label)}
			for _, content := range r.Bytes {
				edition.ResourceHashes = append(edition.ResourceHashes, leanPricesBytes(content))
			}
			recorded = append(recorded, edition)
		}
		plans := PlanBackfill([]InventoryEntry{entry}, recorded)
		if len(plans) != 1 || plans[0].Label != entry.Label {
			t.Fatalf("plans = %+v", plans)
		}
		answer := out{Action: string(plans[0].Action)}
		if plans[0].AliasOf != "" {
			month := leanPricesNumber(t, plans[0].AliasOf)
			answer.AliasOf = &month
		}
		return answer
	})
}

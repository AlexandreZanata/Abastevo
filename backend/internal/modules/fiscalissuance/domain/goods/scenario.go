package goods

import "time"

const (
	Scenario       = "SIMPLES_RESALE_CASH_2026"
	ScenarioPreRTC = "SIMPLES_RESALE_CASH_2027_PRE_RTC"
)

// Reviewed periods by local civil date, both ends included (B-BR-FIS-100).
// Joint Act RFB/CGIBS 27/2026, art. 1 §1, starts the RTC group on 2027-03-01
// for Simples outside the regular CBS/IBS regime. Nothing covers that date
// yet: add a reviewed scenario, never extend the last one.
var scenarios = [...]struct{ id, from, until string }{
	{Scenario, "2026-01-01", "2026-12-31"},
	{ScenarioPreRTC, "2027-01-01", "2027-02-28"},
}

// ScenarioAt returns the only scenario that covers the civil date of local,
// or an empty string.
func ScenarioAt(local time.Time) string {
	day := local.Format(time.DateOnly)
	for _, s := range scenarios {
		if s.from <= day && day <= s.until {
			return s.id
		}
	}
	return ""
}

//go:build integration

package adapters_test

import "testing"

// BR-FUEL-019 (b): the day that two equal fuelings share is the reporting day
// of the unit that had the vehicle, not the day of the company.
func TestEqualFuelingsAreComparedOnTheReportingDayOfTheUnit(t *testing.T) {
	x := payableHTTP(t)
	unit := onboardingID(t)
	plantRow(t, x.f, `INSERT INTO org_units(org_id,id,name,code,time_zone,state,revision) VALUES($1,$2,'Synthetic western yard','W01','America/Rio_Branco','ACTIVE',1)`, x.org, unit)
	plantRow(t, x.f, `UPDATE organizations SET time_zone='America/Sao_Paulo' WHERE org_id=$1`, x.org)
	first, _ := x.fuel(t, "40000", "184190000", "PIX")
	second, _ := x.fuel(t, "41000", "184195000", "PIX")
	// The unit is two hours behind the company.
	at := func(fueling, instant, day string) {
		t.Helper()
		plantRow(t, x.f, `UPDATE org_fuelings SET occurred_at=$3,unit_id=$4,quantity=40000,paid_centavos=40000,gross_centavos=40000,expected_centavos=40000,difference_centavos=0 WHERE org_id=$1 AND id=$2`, x.org, fueling, instant, unit)
		if day == "" {
			plantRow(t, x.f, `DELETE FROM org_expenses WHERE org_id=$1 AND fueling_id=$2`, x.org, fueling)
			return
		}
		plantRow(t, x.f, `UPDATE org_expenses SET reporting_day=$3::date,reporting_zone='America/Rio_Branco',reporting_source='unit',unit_id=$4 WHERE org_id=$1 AND fueling_id=$2`, x.org, fueling, day, unit)
	}
	same := func(name string, want bool) {
		t.Helper()
		for fueling, other := range map[string]string{first: second, second: first} {
			view := x.ask(t, x.owner, "/fuelings/"+fueling+"/review/read", map[string]any{}, 200, "")
			pairs, _ := view["duplicates"].([]any)
			if view["suspected_duplicate"] != want || (len(pairs) == 1) != want || want && pairs[0].(map[string]any)["fueling_id"] != other {
				t.Errorf("%s: %v %v", name, view["suspected_duplicate"], pairs)
			}
		}
	}
	at(first, "2026-12-10T01:00:00Z", "2026-12-09")
	at(second, "2026-12-10T04:30:00Z", "2026-12-09")
	same("the evening of one day of the unit, two days of the company", true)
	at(first, "2026-12-10T04:20:00Z", "2026-12-09")
	at(second, "2026-12-10T05:10:00Z", "2026-12-10")
	same("two days of the unit, one day of the company", false)
	// A later change of the unit does not move the day of an old cost.
	plantRow(t, x.f, `UPDATE org_units SET time_zone='America/Sao_Paulo' WHERE org_id=$1 AND id=$2`, x.org, unit)
	same("the stored day", false)
	plantRow(t, x.f, `UPDATE org_units SET time_zone='America/Rio_Branco' WHERE org_id=$1 AND id=$2`, x.org, unit)
	// A fueling from before the costs has no stored day: its unit says it.
	at(first, "2026-12-10T04:20:00Z", "")
	at(second, "2026-12-10T05:10:00Z", "")
	same("two days of the unit, without a cost", false)
	at(second, "2026-12-10T01:00:00Z", "")
	same("one day of the unit, without a cost", true)
}

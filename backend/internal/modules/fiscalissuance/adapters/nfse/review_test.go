package nfse

import (
	"fmt"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/review"
)

// B-BR-FIS-024. Only fixed synthetic values reach this offline exercise.
// No general DPS builder, authentic signature or issuer data is involved.
func TestOfficialRestrictedReviewXSD(t *testing.T) {
	dir := restrictedSchemas(t)
	facts := review.Facts{
		Competence: "2026-11-01", Regime: "SIMPLES_ME_EPP",
		ProviderCity: "5107925", ServiceCity: "5107925", ServiceCode: "010101",
	}
	if !facts.Valid() || facts.Regime != "SIMPLES_ME_EPP" {
		t.Fatal("unexpected review fixture")
	}
	const grossCentavos = 12345
	gross := fmt.Sprintf("%d.%02d", grossCentavos/100, grossCentavos%100)
	if gross != "123.45" {
		t.Fatal("wrong service amount")
	}

	// The fixture has one of each selected element. Keep the synthetic
	// emission location and DPS ID independent of both declared cities.
	replace := func(doc, field, from, to string) string {
		t.Helper()
		element := func(value string) string { return "<" + field + ">" + value + "</" + field + ">" }
		if strings.Count(doc, element(from)) != 1 {
			t.Fatalf("unexpected %s fixture", field)
		}
		return strings.Replace(doc, element(from), element(to), 1)
	}
	dps := replace(fixtureDPS(), "dCompet", "2026-12-01", facts.Competence)
	dps = replace(dps, "opSimpNac", "1", "3") // TSOpSimpNac for ME/EPP only.
	dps = replace(dps, "cLocPrestacao", "0000000", facts.ServiceCity)
	dps = replace(dps, "cTribNac", "000000", facts.ServiceCode)
	dps = replace(dps, "vServ", "1.00", gross)
	if identity, ok := inspect([]byte(dps), ""); !ok || identity.id != fakeID || !strings.Contains(dps, "<cLocEmi>0000000</cLocEmi>") {
		t.Fatal("review changed the source identity or issuing municipality")
	}
	checkRestrictedXSD(t, dir, "DPS", dps, true)

	for _, tc := range []struct {
		day   string
		valid bool
	}{
		{"2000-01-01", true}, {"2000-02-29", true}, {"2099-12-31", true},
		{"1999-12-31", false}, {"2100-01-01", false}, {"2027-02-29", false}, {"2026-04-31", false},
	} {
		xml := replace(dps, "dCompet", facts.Competence, tc.day)
		t.Run(tc.day, func(t *testing.T) {
			sample := facts
			sample.Competence = tc.day
			checkRestrictedXSD(t, dir, "DPS", xml, tc.valid)
			if sample.Valid() != tc.valid {
				t.Error("unexpected review result")
			}
		})
	}
	for _, tc := range []struct{ field, from, to string }{
		{"opSimpNac", "3", "4"},
		{"cLocPrestacao", facts.ServiceCity, "510792"},
		{"cLocPrestacao", facts.ServiceCity, "510792X"},
		{"cTribNac", facts.ServiceCode, "10101"},
		{"cTribNac", facts.ServiceCode, "01010A"},
		{"vServ", gross, "123,45"},
		{"vServ", gross, "123.456"},
		{"vServ", gross, "-123.45"},
	} {
		xml := replace(dps, tc.field, tc.from, tc.to)
		t.Run(tc.field+"/"+tc.to, func(t *testing.T) {
			checkRestrictedXSD(t, dir, "DPS", xml, false)
		})
	}

	// Shape is insufficient for review. Both zero codes pass the XSD.
	// The pinned TSData pattern also includes a comma in a month class.
	for _, field := range []string{"cTribNac", "cLocPrestacao", "dCompet"} {
		sample, xml := facts, dps
		switch field {
		case "cTribNac":
			sample.ServiceCode = "000000"
			xml = replace(dps, field, facts.ServiceCode, sample.ServiceCode)
		case "cLocPrestacao":
			sample.ServiceCity = "0000000"
			xml = replace(dps, field, facts.ServiceCity, sample.ServiceCity)
		case "dCompet":
			sample.Competence = "2026-0,-29"
			xml = replace(dps, field, facts.Competence, sample.Competence)
		}
		t.Run("domain rejection/"+field, func(t *testing.T) {
			checkRestrictedXSD(t, dir, "DPS", xml, true)
			if sample.Valid() {
				t.Fatal("review accepted malformed facts")
			}
		})
	}
}

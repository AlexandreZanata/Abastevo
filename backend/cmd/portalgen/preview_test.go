package main

import (
	"os"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

func TestPinnedANPReview(t *testing.T) {
	// data/samples contains the ANP station workbook from the June survey.
	data, err := os.ReadFile("../../../data/samples/" + reviewWorkbook)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := reviewSnapshot(data[:len(data)-1], dir); err == nil {
		t.Fatal("accepted an incomplete workbook")
	}
	if err := reviewSnapshot(data, dir); err != nil {
		t.Fatal(err)
	}
	s, err := enterpriseexport.ReadSnapshot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Prices) != 19676 || len(s.Stations) != 7386 || len(s.Revisions) != 1 ||
		s.Revisions[0].SurveyStart != "2026-06-07" || s.Revisions[0].SurveyEnd != "2026-06-13" {
		t.Fatal("ANP review is incomplete")
	}
	cities := map[string]string{}
	for _, station := range s.Stations {
		if station.CNPJ != "" || kernel.HasCPFShapedToken(station.DisplayName) || station.Address != nil || station.Coordinates != nil {
			t.Fatal("review must omit IDs, precise addresses and personal tokens")
		}
		cities[station.StationID] = station.MunicipalityCode
	}
	count := 0
	for _, price := range s.Prices {
		if cities[price.StationID] == "5107925" {
			count++
		}
	}
	if count != 39 {
		t.Fatalf("Sorriso has %d observations", count)
	}
}

package portalgen

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
)

const (
	delistedInCity  = "00000000-0000-4000-8000-0000000000d1"
	delistedAlone   = "00000000-0000-4000-8000-0000000000d2"
	unknownStatus   = "00000000-0000-4000-8000-0000000000d3"
	delistedSite    = "https://portal.example"
	delistedAddress = "RUA DAS FLORES"
)

// statusPortal builds the fixture site with a suspended station that has the
// lowest price of its city, a revoked one that is alone in its city and one with
// a status that no rule describes, or the same sheet without the first two.
func statusPortal(t *testing.T, statuses map[string]string, omit ...string) string {
	t.Helper()
	snapshot := writeFixtureWith(t, func(stations *[]enterpriseexport.Station, prices *[]enterpriseexport.Price) {
		for i, row := range []enterpriseexport.Station{
			{StationID: delistedInCity, DisplayName: "Posto Zeta", CNPJ: "60701190000104", State: "SP", MunicipalityCode: "3550308"},
			{StationID: delistedAlone, DisplayName: "Posto Kapa", CNPJ: "33000167000101", State: "SP", MunicipalityCode: "3509502"},
			{StationID: unknownStatus, DisplayName: "Posto Lambda", CNPJ: "00000000000191", State: "SP", MunicipalityCode: "3550308"},
		} {
			if slices.Contains(omit, row.StationID) {
				continue
			}
			row.OperationStatus, row.LocationQuality = statuses[row.StationID], "unknown"
			row.Address = map[string]string{"street": delistedAddress, "number": "7", "municipio": municipalityLabel(row.MunicipalityCode, ""), "uf": "SP"}
			*stations = append(*stations, row)
			for _, week := range []struct{ revision, day string }{{r1, "2026-10-08"}, {r2, "2026-10-15"}} {
				*prices = append(*prices, enterpriseexport.Price{
					PriceID: week.revision + row.StationID, RevisionID: week.revision, StationID: row.StationID,
					FuelProduct: "GASOLINE_REGULAR", Unit: "L", AmountMilliBRL: 5000 + int64(i), Currency: "BRL", CollectedOn: week.day,
				})
			}
		}
	})
	out := filepath.Join(t.TempDir(), "portal")
	if _, err := Generate(Options{SnapshotDir: snapshot, OutputDir: out, SiteURL: delistedSite, Indexable: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: delistedSite}); err != nil {
		t.Fatal(err)
	}
	return out
}

func portalFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	if err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		files[rel], err = os.ReadFile(path)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return files
}

// A delisted station leaves every list, figure, search file, download and
// sitemap of the site (B-BR-D13): the site is the one of a sheet without it,
// except for its own pages, the page of a city that only it had and the count
// of the observations left out.
func TestDelistedStationsLeaveTheSite(t *testing.T) {
	t.Parallel()
	statuses := map[string]string{delistedInCity: "suspended", delistedAlone: "revoked", unknownStatus: "in review"}
	got := portalFiles(t, statusPortal(t, statuses))
	want := portalFiles(t, statusPortal(t, statuses, delistedInCity, delistedAlone))
	for path, body := range got {
		own := strings.Contains(path, delistedInCity) || strings.Contains(path, delistedAlone)
		city := strings.Contains(path, "campinas")
		if expected, ok := want[path]; !ok {
			if !own && !city {
				t.Errorf("%s exists only with the delisted stations", path)
			}
		} else if !bytes.Equal(body, expected) && path != "portal-manifest.json" &&
			!strings.Contains(path, "curiosidades") && !strings.Contains(path, "insights") {
			t.Errorf("%s changes with the delisted stations", path)
		}
		if !own && (bytes.Contains(body, []byte(delistedInCity)) || bytes.Contains(body, []byte(delistedAlone))) && path != "portal-manifest.json" {
			t.Errorf("%s shows a delisted station", path)
		}
	}
	for path := range want {
		if _, ok := got[path]; !ok {
			t.Errorf("%s is missing with the delisted stations", path)
		}
	}
	if note := string(got["curiosidades/index.html"]); !strings.Contains(note, "posto suspenso ou revogado pela ANP: 2") {
		t.Error("the count of the observations left out does not name the reason")
	}
	if !strings.Contains(string(got["dados/fixture/estacoes.csv"]), unknownStatus) {
		t.Error("a station with an unknown status left the list")
	}
}

// Its own page keeps the prices, the history and the status, in every language,
// and is no search result. The page of its city answers without it.
func TestDelistedStationKeepsItsSitePage(t *testing.T) {
	t.Parallel()
	out := statusPortal(t, map[string]string{delistedInCity: "suspended", delistedAlone: "revoked", unknownStatus: "in review"})
	for id, label := range map[string]string{delistedInCity: "Suspenso", delistedAlone: "Revogado"} {
		page := readPortal(t, out, "postos/"+id+"/index.html")
		for _, text := range []string{label + " (informado pela fonte)", "R$ 5,00", "04/10/2026 a 10/10/2026", "11/10/2026 a 17/10/2026", `content="noindex,follow"`} {
			if !strings.Contains(page, text) {
				t.Errorf("page of %s without %q", id, text)
			}
		}
		if translated, err := filepath.Glob(filepath.Join(out, "*", "*", id, "index.html")); err != nil || len(translated) < 2 {
			t.Errorf("translated pages of %s: %v %v", id, translated, err)
		}
	}
	if page := readPortal(t, out, "postos/"+unknownStatus+"/index.html"); !strings.Contains(page, `content="`+robotsIndexable+`"`) {
		t.Error("the page of a station with an unknown status is not indexable")
	}
	city := readPortal(t, out, "precos/sp/campinas/index.html")
	if !strings.Contains(city, "Sem preço na pesquisa ANP") || !strings.Contains(city, `content="noindex,follow"`) {
		t.Error("the page of a city whose only station is delisted does not say that it has no price")
	}
}

// The station returns to the site with its status.
func TestStationReturnsToTheSiteWithItsStatus(t *testing.T) {
	t.Parallel()
	out := statusPortal(t, map[string]string{delistedInCity: "active", delistedAlone: "active", unknownStatus: "active"})
	var shard searchShard
	if err := json.Unmarshal([]byte(readPortal(t, out, "dados/busca/"+fixtureSearchRelease(t, out)+"/SP.json")), &shard); err != nil {
		t.Fatal(err)
	}
	if shard.Count != 8 {
		t.Errorf("%d stations in the search of SP, want 8", shard.Count)
	}
	for path, id := range map[string]string{"precos/sp/sao-paulo/index.html": delistedInCity, "precos/sp/campinas/index.html": delistedAlone} {
		if !strings.Contains(readPortal(t, out, path), id) {
			t.Errorf("%s without the station", path)
		}
	}
}

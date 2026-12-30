package portalgen

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
)

func frequencyFixture() ([]surveyWeek, map[string]enterpriseexport.Station, map[string][]enterpriseexport.Price) {
	weeks := make([]surveyWeek, 5)
	stations := map[string]enterpriseexport.Station{}
	prices := map[string][]enterpriseexport.Price{}
	for i := range weeks {
		start := addDays("2026-10-11", -7*i)
		weeks[i].revision = enterpriseexport.Revision{RevisionID: ppID(900 + i), SurveyStart: start, SurveyEnd: addDays(start, 6), PublishedAt: addDays(start, 7) + "T12:00:00Z", SourceURL: "https://example.test/anp.xlsx", ParserVersion: "anp-v1", SourceChecksum: "sha256:example"}
		for j, p := range []int64{5940, 5800, 6000, 6001, 6100, 6200} {
			id := ppID(j + 1)
			stations[id] = enterpriseexport.Station{StationID: id, DisplayName: fmt.Sprintf("POSTO %d", j+1), State: "MT", MunicipalityCode: ppCuiaba, OperationStatus: "active", Address: map[string]string{"street": "Rua Central", "number": fmt.Sprint(j + 1), "uf": "MT"}}
			if j == 0 && i == 1 {
				p = 5941
			}
			prices[id] = append(prices[id], enterpriseexport.Price{StationID: id, RevisionID: weeks[i].revision.RevisionID, PriceID: fmt.Sprintf("price-%d-%d", i, j), Currency: "BRL", Unit: "L", FuelProduct: parityGasoline, CollectedOn: addDays(start, 2), AmountMilliBRL: p})
		}
	}
	return weeks, stations, prices
}

func TestGasolineFrequencyCountsWithExactMedians(t *testing.T) {
	weeks, stations, prices := frequencyFixture()
	got := gasolineFrequencies(weeks, stations, prices)
	if len(got) != 6 || got[ppID(1)].Count != 4 || got[ppID(2)].Count != 5 || got[ppID(6)].Count != 0 {
		t.Fatalf("unexpected frequency: %+v", got)
	}
	a := got[ppID(1)]
	if a.Weeks[0].MedianTwice != 12001 || a.Weeks[0].Stations != 6 || !a.Weeks[0].Low || a.Weeks[1].Low {
		t.Fatalf("rounded the median or the threshold: %+v", a)
	}
	// A station missing one week must still contribute to the other four.
	prices[ppID(6)] = prices[ppID(6)][1:]
	got = gasolineFrequencies(weeks, stations, prices)
	if len(got) != 5 || got[ppID(6)] != nil || got[ppID(1)].Count != 4 || got[ppID(1)].Weeks[0].MedianTwice != 12000 || got[ppID(1)].Weeks[1].Stations != 6 {
		t.Fatalf("partial histories or 1%% equality: %+v", got)
	}
}

func TestGasolineFrequencyRequiresConsecutiveCompleteSurveys(t *testing.T) {
	weeks, stations, prices := frequencyFixture()
	if len(gasolineFrequencies(weeks[:4], stations, prices)) != 0 {
		t.Fatal("only four weeks")
	}
	gap := slices.Clone(weeks)
	gap[2].revision.SurveyEnd = gap[2].revision.SurveyStart
	if len(gasolineFrequencies(gap, stations, prices)) != 0 {
		t.Fatal("accepted a short week")
	}
	gap[2] = gap[3]
	if len(gasolineFrequencies(gap, stations, prices)) != 0 {
		t.Fatal("accepted duplicate week")
	}
	for _, status := range []string{"suspended", "revoked"} {
		s := stations[ppID(5)]
		s.OperationStatus = status
		stations[s.StationID] = s
		if got := gasolineFrequencies(weeks, stations, prices); len(got) != 5 || got[s.StationID] != nil {
			t.Fatalf("delisted station: %v", got)
		}
	}
	other := stations[ppID(6)]
	other.MunicipalityCode = ppVarzeaGrande
	stations[other.StationID] = other
	if len(gasolineFrequencies(weeks, stations, prices)) != 0 {
		t.Fatal("mixed cities or counted a delisted station")
	}
}

func TestGasolineFrequencyLatestPriceAndInvalidInput(t *testing.T) {
	weeks, stations, prices := frequencyFixture()
	id := ppID(1)
	p := prices[id][0]
	p.AmountMilliBRL = 5990
	p.PriceID = "z"
	prices[id] = append(prices[id], p)
	p.PriceID = "a"
	p.AmountMilliBRL = 5400
	prices[id] = append(prices[id], p)
	if got := gasolineFrequencies(weeks, stations, prices)[id]; got == nil || got.Count != 3 || got.Weeks[0].Price != 5990 || got.Weeks[0].Stations != 6 {
		t.Fatalf("same-day tie: %+v", got)
	}
	p.CollectedOn = weeks[0].revision.SurveyEnd
	p.PriceID = "later"
	prices[id] = append(prices[id], p)
	if got := gasolineFrequencies(weeks, stations, prices)[id]; got == nil || got.Count != 4 {
		t.Fatalf("missed later price: %+v", got)
	}
	for _, change := range []func(*enterpriseexport.Price){
		func(p *enterpriseexport.Price) { p.Currency = "USD" }, func(p *enterpriseexport.Price) { p.Unit = "M3" },
		func(p *enterpriseexport.Price) { p.FuelProduct = "ETHANOL" }, func(p *enterpriseexport.Price) { p.RevisionID = "old" },
		func(p *enterpriseexport.Price) { p.CollectedOn = "2025-01-01" }, func(p *enterpriseexport.Price) { p.CollectedOn = "invalid" },
		func(p *enterpriseexport.Price) { p.AmountMilliBRL = 0 }, func(p *enterpriseexport.Price) { p.AmountMilliBRL = math.MaxInt64 },
	} {
		old := prices[id][2]
		change(&prices[id][2])
		if gasolineFrequencies(weeks, stations, prices)[id] != nil {
			t.Fatalf("invalid price: %+v", prices[id][2])
		}
		prices[id][2] = old
	}
}

func TestGasolineFrequencyPortal(t *testing.T) {
	weeks, stations, prices := frequencyFixture()
	var ss []enterpriseexport.Station
	var pp []enterpriseexport.Price
	var rr []enterpriseexport.Revision
	for _, w := range weeks {
		rr = append(rr, w.revision)
	}
	for _, id := range sortedKeys(stations) {
		ss = append(ss, stations[id])
		pp = append(pp, prices[id]...)
	}
	dir := t.TempDir()
	writeJSON(t, filepath.Join(dir, "manifest.json"), enterpriseexport.Manifest{SchemaVersion: enterpriseexport.SchemaVersion, ContentVersion: enterpriseexport.ContentVersion, PublicFieldPolicy: enterpriseexport.PublicFieldPolicy, BuiltAt: "2026-10-24T12:00:00Z", ContentSHA256: "sha256:frequency"})
	writeJSONL(t, filepath.Join(dir, "stations.jsonl"), ss)
	writeJSONL(t, filepath.Join(dir, "revisions.jsonl"), rr)
	writeJSONL(t, filepath.Join(dir, "prices.jsonl"), pp)
	projection, err := analytics.Compute(analytics.Input{ContentSHA256: "sha256:frequency", Stations: ss, Revisions: rr, Prices: pp}, analytics.Options{})
	if err != nil {
		t.Fatal(err)
	}
	writeJSON(t, filepath.Join(dir, "analytics-v1.json"), projection)
	out := filepath.Join(t.TempDir(), "portal")
	if _, err := Generate(Options{SnapshotDir: dir, OutputDir: out, Indexable: true, SiteURL: seoSite, LandingURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(out, VerifyOptions{SiteURL: seoSite}); err != nil {
		t.Fatal(err)
	}
	checkFrequencyIntegration(t, out)
	for _, tc := range []struct{ path, count, median, word string }{
		{"postos/", "4 de 5", "6,0005", "mediana"}, {"en/stations/", "4 of 5", "6.0005", "median"}, {"es/estaciones/", "4 de 5", "6,0005", "mediana"},
	} {
		body := readPortal(t, out, tc.path+ppID(1)+"/index.html")
		for _, s := range []string{tc.count, tc.median, tc.word, "1%", "<details>"} {
			if !strings.Contains(body, s) {
				t.Errorf("%s: missing %s", tc.path, s)
			}
		}
	}
}

func TestGasolineFrequencyUsesFiveNewestSurveysAndFullCity(t *testing.T) {
	weeks, stations, prices := frequencyFixture()
	first := ppID(1)
	for i := 7; i <= 205; i++ {
		id := ppID(i)
		s := stations[first]
		s.StationID = id
		stations[id] = s
		p := prices[first][0]
		p.StationID = id
		p.AmountMilliBRL = 7000
		prices[id] = []enterpriseexport.Price{p}
	}
	revised := weeks[0].revision
	revised.RevisionID = ppID(800)
	revisions := []enterpriseexport.Revision{revised, {RevisionID: ppID(799), SurveyStart: "2025-09-07", SurveyEnd: "2025-09-13"}}
	for _, w := range weeks {
		revisions = append(revisions, w.revision)
	}
	stale := prices[first][0]
	stale.RevisionID = revised.RevisionID
	stale.AmountMilliBRL = 9000
	prices[first] = append(prices[first], stale)
	got := gasolineFrequencies(surveyWeeks(revisions, analytics.Projection{}), stations, prices)[first]
	if got == nil || got.Weeks[0].Stations != 205 || got.Weeks[0].Price != 5940 || got.Weeks[0].MedianTwice != 14000 || got.Count != 4 {
		t.Fatalf("truncated sample or stale revision: %+v", got)
	}
}

func checkFrequencyIntegration(t *testing.T, out string) {
	t.Helper()
	for _, tc := range []struct{ city, station, count, zero string }{
		{"precos/mt/cuiaba", "postos", "4 de 5", "0 de 5"},
		{"en/fuel-prices/mt/cuiaba", "en/stations", "4 of 5", "0 of 5"},
		{"es/precios/mt/cuiaba", "es/estaciones", "4 de 5", "0 de 5"},
		{"precos/gasolina-comum/mt/cuiaba", "postos", "4 de 5", "0 de 5"},
	} {
		body := readPortal(t, out, tc.city+"/index.html")
		if !strings.Contains(body, tc.count) || !strings.Contains(body, tc.zero) ||
			!strings.Contains(body, "/"+tc.station+"/"+ppID(1)+"/#anp-history") {
			t.Errorf("missing frequency or target on %s", tc.city)
		}
		station := readPortal(t, out, tc.station+"/"+ppID(1)+"/index.html")
		if strings.Count(station, `id="anp-history"`) != 1 {
			t.Errorf("expected one history target on %s", tc.station)
		}
	}
	for _, path := range []string{"dados", "en/data", "es/datos"} {
		if !strings.Contains(readPortal(t, out, path+"/index.html"), "/dados/v2-frequency/gasolina-frequencia.csv") {
			t.Errorf("missing download on %s", path)
		}
	}
	var prices struct {
		Rows []struct {
			ID  string `json:"i"`
			Low *int   `json:"lowWeeks"`
		} `json:"rows"`
	}
	readIndexJSON(t, out, "precos/GASOLINE_REGULAR.json", &prices)
	want := map[string]int{ppID(1): 4, ppID(2): 5, ppID(6): 0}
	for _, row := range prices.Rows {
		if n, found := want[row.ID]; found {
			if row.Low == nil || *row.Low != n {
				t.Errorf("price search disagrees for %s", row.ID)
			}
			delete(want, row.ID)
		}
	}
	if len(want) != 0 {
		t.Fatal("missing price rows")
	}
	var manifest downloadManifest
	if err := json.Unmarshal([]byte(readPortal(t, out, "dados/v2-frequency/manifest.json")), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Schema != "abastevo-downloads-v2" || len(manifest.Files) != 4 ||
		manifest.Files[3].Name != "gasolina-frequencia.csv" || manifest.Files[3].Rows != 6 {
		t.Fatalf("missing versioned export: %s, %d files", manifest.Schema, len(manifest.Files))
	}
	body := readPortal(t, out, "dados/v2-frequency/gasolina-frequencia.csv")
	rows, err := csv.NewReader(strings.NewReader(body)).ReadAll()
	if err != nil || len(rows) != 7 {
		t.Fatalf("invalid frequency csv: %d rows, %v", len(rows), err)
	}
	first := []string{ppID(1), ppCuiaba, ppID(900), "2026-09-13", "2026-10-17", "5", "4", "https://example.test/anp.xlsx", "sha256:example"}
	if !slices.Equal(rows[1], first) || rows[2][6] != "5" || rows[6][6] != "0" {
		t.Errorf("export disagrees with the station page: %v %v %v", rows[1], rows[2], rows[6])
	}

	const base = "dados/v2-frequency/"
	files := map[string]FileDigest{base + "manifest.json": {}}
	for _, v := range manifest.Files {
		files[base+v.Name] = FileDigest{Bytes: v.Bytes, SHA256: v.SHA256}
	}
	if err := checkDownloadArtifacts(out, files); err != nil {
		t.Fatal(err)
	}
	checkEdgeKeepsDownloads(t, files)
	for name, change := range map[string]func(*downloadManifest){
		"schema":  func(m *downloadManifest) { m.Schema = DownloadsSchema },
		"missing": func(m *downloadManifest) { m.Files = m.Files[:3] },
		"hash":    func(m *downloadManifest) { m.Files[3].SHA256 = "incorrect" },
		"rows":    func(m *downloadManifest) { m.Files[3].Rows++ },
	} {
		t.Run(name, func(t *testing.T) {
			m := manifest
			m.Files = slices.Clone(manifest.Files)
			change(&m)
			writeJSON(t, filepath.Join(out, base+"manifest.json"), m)
			if err := checkDownloadArtifacts(out, files); err == nil {
				t.Fatal("invalid manifest accepted")
			}
		})
	}
	for _, bad := range []string{
		strings.Replace(body, "station_id,", "unknown,", 1),
		strings.Replace(body, ",5,4,", ",5,6,", 1),
		strings.Replace(body, ",5,4,", ",4,4,", 1),
	} {
		if err := os.WriteFile(filepath.Join(out, base+frequencyFile), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkDownloadCSV(out, base+frequencyFile, manifest.Files[3]); err == nil {
			t.Fatal("invalid count or header accepted")
		}
	}
}

// The web edge serves the downloads of the previous release to pages cached
// before a publication. A file it does not name there answers 404.
func checkEdgeKeepsDownloads(t *testing.T, files map[string]FileDigest) {
	t.Helper()
	edge, err := os.ReadFile("../../../../../infra/caddy/staging-web.Caddyfile")
	if err != nil {
		t.Fatal(err)
	}
	rule := regexp.MustCompile(`(?m)@earlierFile \{\s+path_regexp (\S+)$`).FindSubmatch(edge)
	if rule == nil {
		t.Fatal("the web edge has no rule for earlier downloads")
	}
	kept := regexp.MustCompile(string(rule[1]))
	slug := releaseSlug("sha256:" + strings.Repeat("a1", 32))
	for name := range files {
		route := "/" + strings.Replace(name, "frequency", slug, 1)
		if !kept.MatchString(route) {
			t.Errorf("the web edge drops %s after the next publication", route)
		}
	}
}

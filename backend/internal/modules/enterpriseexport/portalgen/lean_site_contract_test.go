package portalgen

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// leanSiteDay turns a day number of a model into a date.
func leanSiteDay(n int) string {
	return time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, n).Format("2006-01-02")
}

// leanSiteLocales are the languages and texts of the site.
func leanSiteLocales(t *testing.T) map[string]portalLocale {
	t.Helper()
	locales, err := loadPortalLocales(localizationAssets)
	if err != nil {
		t.Fatal(err)
	}
	return locales
}

func leanSiteDays(t *testing.T, day string) int {
	t.Helper()
	parsed, err := parseDay(day)
	if err != nil {
		t.Fatal(err)
	}
	return int(parsed.Sub(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)).Hours() / 24)
}

func TestLeanSitePageIndex(t *testing.T) {
	type in struct {
		Switch bool `json:"switch"`
		Facts  struct {
			Family    pageFamily `json:"family"`
			Language  string     `json:"language"`
			Data      bool       `json:"data"`
			Recent    bool       `json:"recent"`
			Address   bool       `json:"address"`
			Delisted  bool       `json:"delisted"`
			Published bool       `json:"published"`
			Weeks     int        `json:"weeks"`
		} `json:"facts"`
	}
	type out struct {
		Robots string  `json:"robots"`
		Group  *string `json:"group"`
	}
	leancontract.Replay(t, "site/page-index", func(c in) out {
		f := c.Facts
		facts := indexFacts{
			Family: f.Family, HasCurrentData: f.Data, RecentOfficialPrice: f.Recent, CompleteAddress: f.Address,
			Delisted: f.Delisted, PublishedEditorial: f.Published, ObservedWeeks: f.Weeks,
		}
		if f.Language != "" {
			locale := portalLocale{Enabled: f.Language != "off", Reviewers: []string{"team"}}
			locale.catalog = portalCatalog{TranslationStatus: "reviewed", ReviewedBy: "team", ReviewedAt: "2026-11-14"}
			if f.Language == "draft" {
				locale.catalog.TranslationStatus = "draft"
			}
			facts.Locale = &locale
		}
		answer := out{Robots: robotsValue(c.Switch, pageIndexable(facts))}
		if group, err := sitemapFamily(f.Family); err == nil {
			answer.Group = &group
		}
		return answer
	})
}

func TestLeanSiteStationGate(t *testing.T) {
	type in struct {
		Revisions []struct {
			ID    int `json:"id"`
			First int `json:"first"`
			Last  int `json:"last"`
		} `json:"revisions"`
		Prices []struct {
			Revision int  `json:"revision"`
			Reais    bool `json:"reais"`
			Unit     bool `json:"unit"`
			Day      int  `json:"day"`
		} `json:"prices"`
	}
	type out struct {
		Recent bool `json:"recent"`
		Last   *int `json:"last"`
	}
	station := enterpriseexport.Station{
		State: "MT", MunicipalityCode: ppCuiaba, OperationStatus: "active", Address: map[string]string{"street": "Rua A"},
	}
	leancontract.Replay(t, "site/station-gate", func(c in) out {
		revisions := map[string]enterpriseexport.Revision{}
		for _, r := range c.Revisions {
			id := strconv.Itoa(r.ID)
			revisions[id] = enterpriseexport.Revision{RevisionID: id, SurveyStart: leanSiteDay(r.First),
				SurveyEnd: leanSiteDay(r.Last)}
		}
		var prices []enterpriseexport.Price
		for _, p := range c.Prices {
			price := enterpriseexport.Price{
				RevisionID: strconv.Itoa(p.Revision), FuelProduct: parityGasoline, Currency: "BRL", Unit: "L",
				AmountMilliBRL: 6000, CollectedOn: leanSiteDay(p.Day),
			}
			if !p.Reais {
				price.Currency = "USD"
			}
			if !p.Unit {
				price.Unit = "M3"
			}
			prices = append(prices, price)
		}
		facts := stationIndexFacts(station, prices, revisions, recentSurveyRevisions(revisions, stationRecentSurveyWeeks))
		if !facts.CompleteAddress || facts.Delisted || pageIndexable(facts.index()) != facts.RecentOfficialPrice {
			t.Errorf("the page of a listed station with an address follows its price alone: %+v", facts)
		}
		answer := out{Recent: facts.RecentOfficialPrice}
		if facts.LastObserved != "" {
			day := leanSiteDays(t, facts.LastObserved)
			answer.Last = &day
		}
		return answer
	})
}

func TestLeanSiteSitemapFiles(t *testing.T) {
	type in struct {
		Limit int `json:"limit"`
		Pages []struct {
			Route    int    `json:"route"`
			Group    string `json:"group"`
			Language string `json:"language"`
			Changed  int    `json:"changed"`
		} `json:"pages"`
	}
	type file struct {
		File    string `json:"file"`
		Pages   []int  `json:"pages"`
		Changed int    `json:"changed"`
	}
	families := map[string]pageFamily{"hubs": familyHub, "precos": familyCity, "postos": familyStation,
		"forum": familyForumPost}
	leancontract.Replay(t, "site/sitemap-files", func(c in) []file {
		var entries []sitemapEntry
		for _, p := range c.Pages {
			entries = append(entries, sitemapEntry{
				Locale: p.Language, Route: fmt.Sprintf("/%03d/", p.Route), Family: families[p.Group],
				LastMod: leanSiteDay(p.Changed),
			})
		}
		files, body, err := buildSitemaps(seoSite, entries, c.Limit)
		if err != nil {
			t.Fatal(err)
		}
		var index sitemapIndexDoc
		if err := xml.Unmarshal(body, &index); err != nil || len(index.Sitemaps) != len(files) {
			t.Fatalf("index of %d files, %d entries: %v", len(files), len(index.Sitemaps), err)
		}
		answer := []file{}
		for i, f := range files {
			var set sitemapSet
			if err := xml.Unmarshal(f.Body, &set); err != nil {
				t.Fatal(err)
			}
			if index.Sitemaps[i].Loc != seoSite+"/"+f.Path {
				t.Errorf("the index names %s for %s", index.Sitemaps[i].Loc, f.Path)
			}
			one := file{File: f.Path, Changed: leanSiteDays(t, index.Sitemaps[i].LastMod)}
			for _, u := range set.URLs {
				route, err := strconv.Atoi(strings.Trim(strings.TrimPrefix(u.Loc, seoSite), "/"))
				if err != nil {
					t.Fatal(err)
				}
				one.Pages = append(one.Pages, route)
			}
			answer = append(answer, one)
		}
		return answer
	})
	if SitemapChunkURLs != 45_000 || MaxSitemapBytes != 50<<20 {
		t.Errorf("a file holds %d addresses and %d bytes", SitemapChunkURLs, MaxSitemapBytes)
	}
}

func TestLeanSiteSampleMean(t *testing.T) {
	type in struct {
		Sum      int64 `json:"sum"`
		Stations int   `json:"stations"`
	}
	leancontract.Replay(t, "site/sample-mean", func(c in) *int64 {
		if mean, ok := sampleMean(c.Sum, c.Stations); ok {
			return &mean
		}
		return nil
	})
}

// leanSiteMoney reads "aumentou R$ 0,100", "diminuiu R$ 0,100", "antes R$ 6,000" and "ficou igual".
func leanSiteMoney(t *testing.T, text string) *int64 {
	t.Helper()
	if text == "—" {
		return nil
	}
	var value int64
	if text != "ficou igual" {
		_, amount, ok := strings.Cut(text, "R$ ")
		number, err := strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(amount), 10, 64)
		if !ok || err != nil {
			t.Fatalf("no amount in %q", text)
		}
		value = number
	}
	if strings.HasPrefix(text, "diminuiu") {
		value = -value
	}
	return &value
}

func TestLeanSiteSurveyComparison(t *testing.T) {
	type sample struct {
		Who      int   `json:"who"`
		Stations int   `json:"stations"`
		Sum      int64 `json:"sum"`
		Low      int64 `json:"low"`
		High     int64 `json:"high"`
	}
	type in struct {
		Before *sample `json:"before"`
		Now    sample  `json:"now"`
	}
	type out struct {
		Moved bool   `json:"moved"`
		Low   *int64 `json:"low"`
		High  *int64 `json:"high"`
		Mean  *int64 `json:"mean"`
	}
	summary := func(revision string, s sample) analytics.Summary {
		return analytics.Summary{
			Metric: analytics.MetricSummary, RevisionID: revision, Fuel: parityGasoline, Unit: "L",
			Geography: analytics.Geography{Level: analytics.LevelState, Code: "MT"}, StationCount: s.Stations,
			StationSampleSHA256: fmt.Sprintf("sha256:%d", s.Who), SumMilliBRL: s.Sum, MinMilliBRL: s.Low, MaxMilliBRL: s.High,
		}
	}
	leancontract.Replay(t, "site/survey-comparison", func(c in) *out {
		g := generator{previous: &enterpriseexport.Revision{}, previousSummaries: map[summaryKey]analytics.Summary{}}
		if c.Before != nil {
			g.previousSummaries = indexSummaries([]analytics.Summary{summary("before", *c.Before)})
		}
		view := g.comparison([]analytics.Summary{summary("now", c.Now)}, analytics.LevelState, "MT", "")
		if view == nil {
			return nil
		}
		row := view.Rows[0]
		if len(view.Rows) != 1 || row.HasMeanDelta != (row.Comparable && row.Mean != "—") {
			t.Errorf("unexpected rows %+v", view.Rows)
		}
		return &out{Moved: row.Comparable, Low: leanSiteMoney(t, row.Min), High: leanSiteMoney(t, row.Max),
			Mean: leanSiteMoney(t, row.Mean)}
	})
}

func TestLeanSiteEthanolRatio(t *testing.T) {
	type in struct {
		Places []struct {
			EthanolStations  int   `json:"nE"`
			EthanolSum       int64 `json:"sumE"`
			GasolineStations int   `json:"nG"`
			GasolineSum      int64 `json:"sumG"`
		} `json:"places"`
	}
	type out struct {
		Tenths int64   `json:"tenths"`
		Side   string  `json:"side"`
		Handed []int64 `json:"handed"`
	}
	locales := leanSiteLocales(t)
	leancontract.Replay(t, "site/ethanol-ratio", func(c in) []*out {
		place := func(i int) (string, string) {
			if i == 0 {
				return analytics.LevelNational, "BR"
			}
			return analytics.LevelMunicipality, strconv.Itoa(i)
		}
		var summaries []analytics.Summary
		for i, p := range c.Places {
			level, code := place(i)
			for fuel, s := range map[string]analytics.Summary{
				parityEthanol:  {StationCount: p.EthanolStations, SumMilliBRL: p.EthanolSum},
				parityGasoline: {StationCount: p.GasolineStations, SumMilliBRL: p.GasolineSum},
			} {
				s.Fuel, s.Unit, s.Geography = fuel, "L", analytics.Geography{Level: level, Code: code}
				summaries = append(summaries, s)
			}
		}
		g := generator{siteURL: seoSite, locales: locales, opts: Options{LandingURL: seoSite},
			latest: &enterpriseexport.Revision{SurveyEnd: "2026-10-17"}}
		g.planParity(summaries)
		answer := []*out{}
		for i := range c.Places {
			level, code := place(i)
			line := g.parityLine(level, code)
			if line == nil {
				answer = append(answer, nil)
				continue
			}
			one := out{Side: g.parity[parityKey(level, code)].Position}
			digits, ok := strings.CutSuffix(line.Ratio, "%")
			tenths, err := strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(digits), 10, 64)
			if !ok || err != nil {
				t.Fatalf("ratio %q", line.Ratio)
			}
			one.Tenths = tenths
			if line.SampleFragment != "" {
				var ethanol, gasoline int64
				var day string
				if _, err := fmt.Sscanf(line.SampleFragment, "#medias=%d,%d,%s", &ethanol, &gasoline, &day); err != nil ||
					day != "2026-10-17" {
					t.Errorf("fragment %q: %v", line.SampleFragment, err)
				}
				one.Handed = []int64{ethanol, gasoline}
			}
			answer = append(answer, &one)
		}
		return answer
	})
}

func TestLeanSiteStationPair(t *testing.T) {
	type in struct {
		Rows []struct {
			Fuel   string `json:"fuel"`
			Litre  bool   `json:"litre"`
			Amount int64  `json:"amount"`
			Day    int    `json:"day"`
		} `json:"rows"`
	}
	locales := leanSiteLocales(t)
	leancontract.Replay(t, "site/station-pair", func(c in) []int64 {
		g := generator{siteURL: seoSite, locales: locales, opts: Options{LandingURL: seoSite},
			latest: &enterpriseexport.Revision{}}
		var rows []observationView
		for _, r := range c.Rows {
			row := observationView{FuelCode: r.Fuel, Unit: "L", Amount: r.Amount, CollectedISO: leanSiteDay(r.Day)}
			if !r.Litre {
				row.Unit = "M3"
			}
			rows = append(rows, row)
		}
		link := g.stationCalculator(rows)
		if link == nil {
			return nil
		}
		var ethanol, gasoline int64
		var day string
		if _, err := fmt.Sscanf(link.Href, "/ferramentas/etanol-ou-gasolina/#posto=%d,%d,%s", &ethanol, &gasoline,
			&day); err != nil {
			t.Fatalf("link %q: %v", link.Href, err)
		}
		return []int64{ethanol, gasoline, int64(leanSiteDays(t, day))}
	})
}

// leanSiteGasoline is one summary of regular gasoline.
func leanSiteGasoline(level, code string, stations int, sum int64) analytics.Summary {
	return analytics.Summary{
		Metric: analytics.MetricSummary, Fuel: parityGasoline, Unit: "L", StationCount: stations, SumMilliBRL: sum,
		Geography: analytics.Geography{Level: level, Code: code},
	}
}

func TestLeanSiteBulletin(t *testing.T) {
	type in struct {
		Stations int   `json:"stations"`
		Sum      int64 `json:"sum"`
		Cities   []struct {
			State    int   `json:"state"`
			Name     int   `json:"name"`
			Code     int   `json:"code"`
			Stations int   `json:"stations"`
			Sum      int64 `json:"sum"`
		} `json:"cities"`
	}
	type state struct {
		State    int    `json:"state"`
		Stations int    `json:"stations"`
		Mean     *int64 `json:"mean"`
		Ranked   int    `json:"ranked"`
		Low      *int   `json:"low"`
		High     *int   `json:"high"`
	}
	type out struct {
		Mean    int64   `json:"mean"`
		Lowest  []int   `json:"lowest"`
		Highest []int   `json:"highest"`
		States  []state `json:"states"`
	}
	ufs := []string{"AC", "AL", "AM"}
	code := func(city bulletinCity) int {
		number, err := strconv.Atoi(city.Code)
		if err != nil {
			t.Fatal(err)
		}
		return number
	}
	codes := func(cities []bulletinCity) []int {
		list := []int{}
		for i, city := range cities {
			if city.Position != i+1 {
				t.Errorf("place %d of %s", city.Position, city.Code)
			}
			list = append(list, code(city))
		}
		return list
	}
	leancontract.Replay(t, "site/bulletin", func(c in) *out {
		g := generator{cities: map[string]*cityInfo{},
			fuelHubs: map[string]fuelHubLink{parityGasoline: {Code: parityGasoline, Unit: "L"}}}
		summaries := []analytics.Summary{leanSiteGasoline(analytics.LevelNational, "BR", c.Stations, c.Sum)}
		states := map[string]analytics.Summary{}
		for _, city := range c.Cities {
			uf, id := ufs[city.State], fmt.Sprintf("%07d", city.Code)
			g.cities[id] = &cityInfo{Code: id, UF: uf, Name: fmt.Sprintf("Cidade %d", city.Name),
				Route: stateRoute(uf) + id + "/", HasData: true}
			summaries = append(summaries, leanSiteGasoline(analytics.LevelMunicipality, id, city.Stations, city.Sum))
			states[uf] = leanSiteGasoline(analytics.LevelState, uf, states[uf].StationCount+city.Stations,
				states[uf].SumMilliBRL+city.Sum)
		}
		for _, uf := range sortedKeys(states) {
			summaries = append(summaries, states[uf])
		}
		g.planFuelAreas(summaries)
		g.planBulletin(summaries)
		dated := g.bulletinOf(summaries, false)
		if (g.bulletin == nil) != (dated == nil) {
			t.Error("the dated page and the bulletin follow different rules")
		}
		if !g.hasBulletinPage() {
			return nil
		}
		page := g.bulletinContent(g.bulletin, pageBase{}, "")
		answer := &out{Mean: page.NationalMean, Lowest: codes(page.Lowest), Highest: codes(page.Highest), States: []state{}}
		if other := g.bulletinContent(dated, pageBase{}, ""); !slices.Equal(codes(other.Lowest), answer.Lowest) ||
			!slices.Equal(codes(other.Highest), answer.Highest) {
			t.Error("the dated page ranks other cities")
		}
		for i, row := range page.States {
			one := state{State: slices.Index(ufs, g.bulletin.states[i].Geography.Code), Stations: row.Stations,
				Ranked: row.Ranked}
			if row.HasMean {
				one.Mean = &row.Mean
			}
			if row.Lowest != nil && row.Highest != nil {
				low, high := code(*row.Lowest), code(*row.Highest)
				one.Low, one.High = &low, &high
			}
			answer.States = append(answer.States, one)
		}
		return answer
	})
}

func TestLeanSiteBulletinArchive(t *testing.T) {
	type in struct {
		Current bool `json:"current"`
		Weeks   []struct {
			Day      int `json:"day"`
			Stations int `json:"stations"`
			Cities   int `json:"cities"`
		} `json:"weeks"`
	}
	type out struct {
		Dates  []int   `json:"dates"`
		Latest []int   `json:"latest"`
		Links  [][]int `json:"links"`
	}
	leancontract.Replay(t, "site/bulletin-archive", func(c in) out {
		g := generator{cities: map[string]*cityInfo{}}
		if c.Current {
			g.bulletin = &bulletinPlan{}
		}
		for i := range 10 {
			g.cities[strconv.Itoa(i)] = &cityInfo{Code: strconv.Itoa(i), UF: "MT", Name: strconv.Itoa(i)}
		}
		for _, w := range c.Weeks {
			summaries := []analytics.Summary{leanSiteGasoline(analytics.LevelNational, "BR", w.Stations, int64(w.Stations)*6000)}
			// The other cities of the survey have a station too few.
			for i := range 10 {
				stations := minMunicipality
				if i >= w.Cities {
					stations--
				}
				summaries = append(summaries, leanSiteGasoline(analytics.LevelMunicipality, strconv.Itoa(i), stations, 30000))
			}
			g.weeks = append(g.weeks, surveyWeek{
				revision:  enterpriseexport.Revision{SurveyStart: leanSiteDay(w.Day - 6), SurveyEnd: leanSiteDay(w.Day)},
				summaries: indexSummaries(summaries),
			})
		}
		g.planBulletinArchive()
		links := func(self string) []int {
			days := []int{}
			for _, link := range g.archiveModule(self).Links {
				if link.Href == bulletinRoute && self != "" {
					continue
				}
				days = append(days, leanSiteDays(t, strings.TrimSuffix(strings.TrimPrefix(link.Href, bulletinRoute), "/")))
			}
			return days
		}
		answer := out{Dates: []int{}, Latest: links(""), Links: [][]int{}}
		for _, edition := range g.bulletinArchive {
			answer.Dates = append(answer.Dates, leanSiteDays(t, edition.date))
			answer.Links = append(answer.Links, links(edition.date))
		}
		return answer
	})
}

func TestLeanSiteReturningStations(t *testing.T) {
	type in struct {
		Old [][2]int64 `json:"old"`
		New [][2]int64 `json:"new"`
	}
	type verdict struct {
		Result     string `json:"result"`
		Before     int64  `json:"before"`
		After      int64  `json:"after"`
		Difference int64  `json:"difference"`
	}
	type out struct {
		Up      int      `json:"up"`
		Down    int      `json:"down"`
		Same    int      `json:"same"`
		Verdict *verdict `json:"verdict"`
	}
	leancontract.Replay(t, "site/returning-stations", func(c in) *out {
		prior, current := map[string]int64{}, []observation{}
		for _, p := range c.Old {
			prior[strconv.FormatInt(p[0], 10)] = p[1]
		}
		for _, p := range c.New {
			current = append(current, observation{price: enterpriseexport.Price{StationID: strconv.FormatInt(p[0], 10),
				AmountMilliBRL: p[1]}})
		}
		full := comparisonRow{Code: parityGasoline, CurrentStations: len(current)}
		view := &comparisonView{Rows: []comparisonRow{full}}
		view.matchGasoline(current, prior)
		if view.Rows[0] != full {
			t.Errorf("the comparison of the full samples changed: %+v", view.Rows[0])
		}
		m := view.Matched
		if m == nil {
			return nil
		}
		answer := &out{Up: m.Up, Down: m.Down, Same: m.Same}
		if m.Count != m.Up+m.Down+m.Same {
			t.Errorf("%d stations in %+v", m.Count, m)
		}
		if m.Result != "" {
			answer.Verdict = &verdict{Result: m.Result, Before: m.Before, After: m.After, Difference: m.Difference}
		} else if m.Before != 0 || m.After != 0 || m.Difference != 0 {
			t.Errorf("means without a direction: %+v", m)
		}
		return answer
	})
}

func TestLeanSiteLowWeeks(t *testing.T) {
	type in struct {
		Own      int `json:"own"`
		Stations []struct {
			City   int      `json:"city"`
			Listed bool     `json:"listed"`
			Prices []*int64 `json:"prices"`
		} `json:"stations"`
	}
	type week struct {
		Price    int64 `json:"price"`
		Stations int   `json:"stations"`
		Twice    int64 `json:"twice"`
		Low      bool  `json:"low"`
	}
	type out struct {
		Weeks   []week `json:"weeks"`
		Newest  *int   `json:"newest"`
		Another *int   `json:"another"`
	}
	leancontract.Replay(t, "site/low-weeks", func(c in) out {
		// A sixth survey is older than the five that count.
		weeks := make([]surveyWeek, frequencyWeeks+1)
		for i := range weeks {
			first := 100 - 7*i
			weeks[i].revision = enterpriseexport.Revision{RevisionID: strconv.Itoa(i), SurveyStart: leanSiteDay(first),
				SurveyEnd: leanSiteDay(first + 6)}
		}
		stations, prices := map[string]enterpriseexport.Station{}, map[string][]enterpriseexport.Price{}
		for n, s := range c.Stations {
			id := strconv.Itoa(n)
			station := enterpriseexport.Station{StationID: id, State: "MT", MunicipalityCode: strconv.Itoa(s.City),
				OperationStatus: "active"}
			if !s.Listed {
				station.OperationStatus = "revoked"
			}
			stations[id] = station
			for i, amount := range append(s.Prices, new(int64)) {
				if amount != nil {
					prices[id] = append(prices[id], enterpriseexport.Price{
						StationID: id, RevisionID: strconv.Itoa(i), PriceID: "b", FuelProduct: parityGasoline, Unit: "L", Currency: "BRL",
						CollectedOn: leanSiteDay(101 - 7*i), AmountMilliBRL: *amount,
					})
				}
			}
		}
		own := strconv.Itoa(c.Own)
		record := gasolineFrequencies(weeks, stations, prices)[own]
		answer := out{}
		if record != nil {
			for _, w := range record.Weeks {
				answer.Weeks = append(answer.Weeks, week{Price: w.Price, Stations: w.Stations, Twice: w.MedianTwice, Low: w.Low})
			}
		}
		newest := int64(0)
		if p := c.Stations[c.Own].Prices[0]; p != nil {
			newest = *p
		}
		if record.matches(newest) {
			answer.Newest = &record.Count
		}
		if record.matches(newest + 1) {
			answer.Another = &record.Count
		}
		return answer
	})
}

// Five complete surveys with a week missing between them give no count (B-BR-SEO-74).
func TestLeanSiteLowWeeksNeedConsecutiveSurveys(t *testing.T) {
	weeks, stations, prices := frequencyFixture()
	if len(gasolineFrequencies(weeks, stations, prices)) == 0 {
		t.Fatal("no count without a gap")
	}
	older := map[string]bool{}
	for i := 3; i < len(weeks); i++ {
		week := &weeks[i].revision
		older[week.RevisionID] = true
		week.SurveyStart, week.SurveyEnd = addDays(week.SurveyStart, -7), addDays(week.SurveyEnd, -7)
	}
	for _, own := range prices {
		for i := range own {
			if older[own[i].RevisionID] {
				own[i].CollectedOn = addDays(own[i].CollectedOn, -7)
			}
		}
	}
	if got := gasolineFrequencies(weeks, stations, prices); len(got) != 0 {
		t.Errorf("a count over a missing week: %v", got)
	}
}

// A station may sell two fuels at the same price, and only its gasoline carries the comparison (B-BR-SEO-75).
func TestLeanSiteComparisonIsOnlyOfGasoline(t *testing.T) {
	station := enterpriseexport.Station{StationID: ppID(1), DisplayName: "POSTO", State: "MT", MunicipalityCode: ppCuiaba}
	var observations []observation
	for _, fuel := range []string{"ETHANOL", parityGasoline} {
		observations = append(observations, observation{station: station, price: enterpriseexport.Price{
			StationID: station.StationID, FuelProduct: fuel, Unit: "L", Currency: "BRL", AmountMilliBRL: 5940}})
	}
	record := &gasolineFrequency{Count: 4}
	record.Weeks[0].Price = 5940
	files, _, err := buildSearchIndexes(enterpriseexport.Snapshot{Stations: []enterpriseexport.Station{station}},
		observations, nil, "release", map[string]*gasolineFrequency{station.StationID: record})
	if err != nil {
		t.Fatal(err)
	}
	marked := map[string]bool{}
	for _, file := range files {
		if strings.HasPrefix(file.Path, "precos/") {
			marked[file.Path] = strings.Contains(string(file.Data), `"lowWeeks":4`)
		}
	}
	if len(marked) != 2 || !marked["precos/"+parityGasoline+".json"] || marked["precos/ETHANOL.json"] {
		t.Errorf("files that carry the comparison: %v", marked)
	}
}

// Two surveys are read together only when the second one starts on the day after the first one (B-BR-SEO-71).
func TestLeanSiteConsecutiveSurveys(t *testing.T) {
	survey := func(first, last int) *enterpriseexport.Revision {
		return &enterpriseexport.Revision{SurveyStart: leanSiteDay(first), SurveyEnd: leanSiteDay(last)}
	}
	for first := 5; first <= 16; first++ {
		if got := adjacentSurveys(survey(3, 9), survey(first, 16)); got != (first == 10) {
			t.Errorf("a survey from day %d after one that ended on day 9: %v", first, got)
		}
	}
}

func TestLeanSiteFuelBudget(t *testing.T) {
	type reference struct {
		Price int64 `json:"price"`
		Cost  int64 `json:"cost"`
		Count int   `json:"count"`
	}
	type out struct {
		Mean  reference `json:"mean"`
		Limit reference `json:"limit"`
	}
	read := func(r budgetReference) reference {
		cents, err := strconv.ParseInt(strings.NewReplacer("R$ ", "", ".", "", ",", "").Replace(r.Cost), 10, 64)
		if err != nil {
			t.Fatalf("cost %q", r.Cost)
		}
		return reference{Price: r.Price, Cost: cents, Count: r.Count}
	}
	leancontract.Replay(t, "site/fuel-budget", func(c []int64) *out {
		var answer *out
		for i, fuel := range []string{parityGasoline, "GASOLINE_ADDITIVED", parityEthanol, "DIESEL_S10", "DIESEL_S500"} {
			row := summaryRow{Code: fuel, Unit: "L", Stations: len(c)}
			current, sum := []observation{}, int64(0)
			for n, v := range c {
				sum += v
				current = append(current, observation{price: enterpriseexport.Price{
					StationID: strconv.Itoa(n), FuelProduct: fuel, Unit: "L", Currency: "BRL", AmountMilliBRL: v,
				}})
			}
			if len(c) > 0 {
				row.Min, row.Max = slices.Min(c), slices.Max(c)
			}
			row.Mean, row.HasMean = sampleMean(sum, len(c))
			var one *out
			if b := cityFuelBudget(row, current); b != nil {
				one = &out{Mean: read(b.Mean), Limit: read(b.Limit)}
			}
			if i > 0 && (one == nil) != (answer == nil) || one != nil && answer != nil && *one != *answer {
				t.Errorf("%s has another budget: %+v", fuel, one)
			}
			answer = one
		}
		return answer
	})
}

func TestLeanSiteReadableText(t *testing.T) {
	type in struct {
		Name string `json:"name"`
	}
	leancontract.Replay(t, "site/readable-text", func(c in) string { return slugify(c.Name) })
}

func TestLeanSiteCityPage(t *testing.T) {
	type city struct {
		UF    string `json:"uf"`
		Code  string `json:"code"`
		Known string `json:"known"`
		Name  string `json:"name"`
	}
	leancontract.Replay(t, "site/city-page", func(cities []city) []string {
		keys := []cityKey{}
		for _, c := range cities {
			if got := ibgeCitySlug(c.Code); got != c.Known {
				t.Fatalf("the table of IBGE has %q for %s, the case %q", got, c.Code, c.Known)
			}
			keys = append(keys, cityKey{Code: c.Code, UF: c.UF, Name: c.Name})
		}
		routes := assignCityRoutes(keys)
		answer := []string{}
		for _, c := range cities {
			answer = append(answer, routes[c.Code])
		}
		return answer
	})
	// The proof needs a table without a name that ends in the code of a city.
	for code, entry := range ibgeTable() {
		if slug := slugify(entry.N); len(code) != 7 || slug == "" || strings.ContainsAny(slug, "0123456789") {
			t.Errorf("%s has the readable name %q", code, slug)
		}
	}
}

func TestLeanSitePostPage(t *testing.T) {
	type post struct {
		Category string `json:"category"`
		Title    string `json:"title"`
		ID       string `json:"id"`
	}
	leancontract.Replay(t, "site/post-page", func(posts []post) []string {
		planned := []*forumPost{}
		for _, p := range posts {
			if !isUUID(p.ID) {
				t.Fatalf("%s is no identifier", p.ID)
			}
			planned = append(planned, &forumPost{
				Row: enterpriseexport.ForumPost{PostID: p.ID, Title: p.Title}, ID8: p.ID[:8],
				Category: &forumCategory{Route: "/forum/" + p.Category + "/"},
			})
		}
		assignForumRoutes(planned)
		answer := []string{}
		for _, p := range planned {
			answer = append(answer, p.Route)
		}
		return answer
	})
}

// The feed of the forum has the 20 newest posts, newest first (B-BR-SEO-08).
func TestLeanSiteFeedHasTheTwentyNewestPosts(t *testing.T) {
	forum := &forumPlan{}
	want := []string{}
	for i := range 23 {
		day := time.Date(2026, 1, 31-i, 0, 0, 0, 0, time.UTC)
		post := &forumPost{Route: fmt.Sprintf("/forum/a/%d/", i), Category: &forumCategory{}, Published: day, Updated: day}
		forum.Posts = append(forum.Posts, post)
		if i < 20 {
			want = append(want, seoSite+post.Route)
		}
	}
	g := &generator{indexable: true, siteURL: seoSite, forum: forum, outDir: t.TempDir(), files: map[string]FileDigest{}}
	g.opts.MaxBytes = 1 << 20
	if err := g.writeForumFeed(); err != nil {
		t.Fatal(err)
	}
	var feed atomFeed
	if err := xml.Unmarshal([]byte(readPortal(t, g.outDir, forumFeedPath)), &feed); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, entry := range feed.Entries {
		got = append(got, entry.ID)
	}
	if !slices.Equal(got, want) {
		t.Errorf("posts of the feed: %v", got)
	}
}

func TestLeanSiteTitle(t *testing.T) {
	leancontract.Replay(t, "site/title", func(candidates []string) string { return fitTitle(candidates...) })
}

func TestLeanSiteDescription(t *testing.T) {
	leancontract.Replay(t, "site/description", func(parts []string) string { return composeDescription(parts...) })
}

func TestLeanSiteLanguageLinks(t *testing.T) {
	type page struct {
		Page      int               `json:"page"`
		Lang      string            `json:"lang"`
		Indexable bool              `json:"indexable"`
		Original  bool              `json:"original"`
		Canonical string            `json:"canonical"`
		Links     map[string]string `json:"links"`
	}
	locales := leanSiteLocales(t)
	// "2/en" is the address of the second page in English.
	route := func(address string) string {
		number, lang, ok := strings.Cut(address, "/")
		locale, known := locales[lang]
		if !ok || !known {
			t.Fatalf("address %q", address)
		}
		return locale.Prefix + "/p" + number + "/"
	}
	leancontract.Replay(t, "site/language-links", func(pages []page) bool {
		built := map[string]portalLanguagePage{}
		for _, p := range pages {
			own := route(strconv.Itoa(p.Page) + "/" + p.Lang)
			one := portalLanguagePage{
				route: own, identity: "/p" + strconv.Itoa(p.Page) + "/", locale: locales[p.Lang], indexable: p.Indexable,
				forumOriginal: p.Original, canonical: seoSite + route(p.Canonical),
			}
			if len(p.Links) > 0 {
				one.alternates = map[string]string{}
			}
			for tag, address := range p.Links {
				one.alternates[tag] = seoSite + route(address)
			}
			built[own] = one
		}
		return checkPortalLanguagePages(built, seoSite) == nil
	})
}

func TestLeanSiteOtherStations(t *testing.T) {
	type in struct {
		Self     int `json:"self"`
		Stations []struct {
			Name int  `json:"name"`
			Open bool `json:"open"`
		} `json:"stations"`
	}
	leancontract.Replay(t, "site/other-stations", func(c in) []int {
		city := &cityInfo{}
		var self *stationEntry
		for _, s := range c.Stations {
			entry := &stationEntry{indexable: s.Open, name: strconv.Itoa(s.Name)}
			entry.station.DisplayName, entry.station.StationID = fmt.Sprintf("%03d", s.Name), strconv.Itoa(s.Name)
			city.Stations = append(city.Stations, entry)
			if s.Name == c.Self {
				self = entry
			}
		}
		answer := []int{}
		for _, link := range siblingLinks(city, self) {
			name, err := strconv.Atoi(link.Label)
			if err != nil || link.Href != "/postos/"+link.Label+"/" {
				t.Fatalf("link %+v", link)
			}
			answer = append(answer, name)
		}
		return answer
	})
}

func TestLeanSiteNearbyCities(t *testing.T) {
	type city struct {
		Code int      `json:"code"`
		Data bool     `json:"data"`
		Lat  *float64 `json:"lat"`
	}
	type in struct {
		Self   city   `json:"self"`
		Others []city `json:"others"`
	}
	leancontract.Replay(t, "site/nearby-cities", func(c in) []int {
		g := generator{cities: map[string]*cityInfo{}}
		var self *cityInfo
		for _, one := range append(c.Others, c.Self) {
			info := &cityInfo{Code: fmt.Sprintf("%07d", one.Code), HasData: one.Data, HasCentroid: one.Lat != nil}
			if one.Lat != nil {
				info.Lat = *one.Lat - 25
			}
			g.cities[info.Code], self = info, info
		}
		answer := []int{}
		for _, near := range g.nearestDataCities(self, nearbyCities) {
			code, err := strconv.Atoi(near.Code)
			if err != nil {
				t.Fatal(err)
			}
			answer = append(answer, code)
		}
		return answer
	})
}

func TestLeanSiteFuelGuides(t *testing.T) {
	type in struct {
		Links []string `json:"links"`
		Fuels []string `json:"fuels"`
	}
	leancontract.Replay(t, "site/fuel-guides", func(c in) []string {
		links := []moduleLink{}
		for _, href := range c.Links {
			links = append(links, moduleLink{Href: href})
		}
		answer := []string{}
		for _, link := range guideLinks(links, c.Fuels) {
			if _, ok := landingGuideLabels[link.Href]; !ok || !isLandingRoute(link.Href) {
				t.Errorf("%s is no guide of the site", link.Href)
			}
			answer = append(answer, link.Href)
		}
		return answer
	})
}

func TestLeanSiteFuelPages(t *testing.T) {
	type in struct {
		Known     []int `json:"known"`
		Summaries []struct {
			Level    string `json:"level"`
			Fuel     int    `json:"fuel"`
			Place    int    `json:"place"`
			Own      bool   `json:"own"`
			Stations int    `json:"stations"`
		} `json:"summaries"`
	}
	type out struct {
		Fuel  int  `json:"fuel"`
		Place int  `json:"place"`
		State bool `json:"state"`
		City  bool `json:"city"`
	}
	fuels, ufs := []string{parityGasoline, "CNG"}, []string{"BR", "MT", "SP"}
	code := func(level string, place int) string {
		if level == analytics.LevelMunicipality {
			return fmt.Sprintf("%07d", place)
		}
		return ufs[place]
	}
	leancontract.Replay(t, "site/fuel-pages", func(c in) []out {
		var summaries []analytics.Summary
		for _, s := range c.Summaries {
			unit, err := productUnit(fuels[s.Fuel])
			if err != nil {
				t.Fatal(err)
			}
			if !s.Own {
				unit = "KG_13"
			}
			summaries = append(summaries, analytics.Summary{
				Metric: analytics.MetricSummary, Fuel: fuels[s.Fuel], Unit: unit, StationCount: s.Stations,
				Geography: analytics.Geography{Level: s.Level, Code: code(s.Level, s.Place)},
			})
		}
		g := generator{cities: map[string]*cityInfo{}, fuelHubs: planFuelHubs(summaries)}
		// A city without the survey has a page of its own and no page of a fuel.
		for place := 1; place <= 2; place++ {
			id := code(analytics.LevelMunicipality, place)
			g.cities[id] = &cityInfo{Code: id, Route: "/precos/mt/" + id + "/", HasData: slices.Contains(c.Known, place)}
		}
		g.planFuelAreas(summaries)
		answer := []out{}
		for f, fuel := range fuels {
			for place := 1; place <= 2; place++ {
				answer = append(answer, out{
					Fuel: f, Place: place, State: g.fuelStateHref(fuel, code(analytics.LevelState, place)) != "",
					City: g.fuelCityHref(fuel, code(analytics.LevelMunicipality, place)) != "",
				})
			}
		}
		return answer
	})
}

func TestLeanSiteFuelWeeks(t *testing.T) {
	key := summaryKey{analytics.LevelState, "MT", parityGasoline, "L"}
	leancontract.Replay(t, "site/fuel-weeks", func(weeks []*int64) []*int64 {
		g := generator{}
		periods := []string{}
		for i, sum := range weeks {
			week := surveyWeek{revision: enterpriseexport.Revision{SurveyStart: leanSiteDay(100 - 7*i),
				SurveyEnd: leanSiteDay(106 - 7*i)}}
			if sum != nil {
				week.summaries = map[summaryKey]analytics.Summary{key: {StationCount: 5, SumMilliBRL: *sum * 5, MinMilliBRL: *sum,
					MaxMilliBRL: *sum}}
			}
			g.weeks = append(g.weeks, week)
			periods = append(periods, periodLabel(week.revision.SurveyStart, week.revision.SurveyEnd))
		}
		answer := []*int64{}
		for i, row := range g.fuelHistory(key) {
			if row.Period != periods[i] || row.Missing != (row.Stations == 0) || row.Missing != !row.HasMean ||
				row.Mean != row.Min || row.Min != row.Max {
				t.Errorf("row %d: %+v", i, row)
			}
			if row.Missing {
				answer = append(answer, nil)
				continue
			}
			answer = append(answer, &row.Mean)
		}
		return answer
	})
}

func TestLeanSiteFuelStations(t *testing.T) {
	type out struct {
		Total int    `json:"total"`
		Shown int    `json:"shown"`
		Last  *int64 `json:"last"`
	}
	leancontract.Replay(t, "site/fuel-stations", func(runs [][2]int64) out {
		items := []observation{}
		for _, run := range runs {
			for range run[1] {
				id := fmt.Sprintf("%04d", len(items))
				items = append(items, observation{
					station: enterpriseexport.Station{StationID: id, DisplayName: id},
					price: enterpriseexport.Price{StationID: id, FuelProduct: parityGasoline, Unit: "L", Currency: "BRL",
						AmountMilliBRL: run[0]},
				})
			}
		}
		slices.Reverse(items)
		rows, total := fuelStationRows(items)
		answer := out{Total: total, Shown: len(rows)}
		for i, row := range rows {
			if i > 0 && row.Amount < rows[i-1].Amount {
				t.Errorf("row %d is cheaper than the one before", i)
			}
			answer.Last = &rows[i].Amount
		}
		return answer
	})
}

func TestLeanSiteWeekReading(t *testing.T) {
	type in struct {
		Period   string `json:"period"`
		Fuel     string `json:"fuel"`
		Place    string `json:"place"`
		States   int    `json:"states"`
		Stations int    `json:"stations"`
		Low      int64  `json:"low"`
		High     int64  `json:"high"`
		Mean     *int64 `json:"mean"`
		Common   bool   `json:"common"`
		Changes  []struct {
			Fuel string `json:"fuel"`
			Same bool   `json:"same"`
			Mean *int64 `json:"mean"`
		} `json:"changes"`
	}
	leancontract.Replay(t, "site/week-reading", func(c in) string {
		row := summaryRow{Code: c.Fuel, Stations: c.Stations, Min: c.Low, Max: c.High}
		if c.Mean != nil {
			row.Mean, row.HasMean = *c.Mean, true
		}
		comparison := &comparisonView{}
		if c.Common {
			comparison.Matched = &matchedGasoline{}
		}
		for _, change := range c.Changes {
			one := comparisonRow{Code: change.Fuel, Comparable: change.Same, HasMeanDelta: change.Mean != nil}
			if change.Mean != nil {
				one.MeanDelta = *change.Mean
			}
			comparison.Rows = append(comparison.Rows, one)
		}
		g := generator{period: c.Period}
		return g.weekSummary(fuelFacts{Code: c.Fuel, Place: c.Place, States: c.States, Row: row, Comparison: comparison})
	})
}

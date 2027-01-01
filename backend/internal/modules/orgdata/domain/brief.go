package domain

import (
	"fmt"
	"sort"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/enterpriseexport/analytics"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// Brief is an offline, aggregate-only view of one verified survey revision.
// There is no station list, ordering, history or cross-period change estimate.
type Brief struct {
	State, Revision, Method, Attribution, Basis, SampleNote string
	SourceURL, SourceDigest, RegistryDigest, Snapshot       string
	SurveyStart, SurveyEnd, PublishedAt                     string
	MinimumStations, StationsWithoutMunicipality            int
	MunicipalitiesWithoutObservations                       []string
	NationalCoverage                                        analytics.Coverage
	Rows                                                    []BriefRow
}

type BriefRow struct {
	Level, Code, Fuel, Unit, Status string
	Stations, Observations          int
	Prices                          *BriefPrices `json:",omitempty"`
}

type BriefPrices struct {
	Minimum, Maximum, Spread                      int64
	DisplayMinimum, DisplayMaximum, DisplaySpread string
}

func displayMilli(amount int64) string {
	return fmt.Sprintf("R$ %d,%03d", amount/1000, amount%1000)
}

func briefRow(s analytics.Summary, threshold int) BriefRow {
	row := BriefRow{Level: s.Geography.Level, Code: s.Geography.Code, Fuel: s.Fuel, Unit: s.Unit, Stations: s.StationCount, Observations: s.SourceObservations, Status: "INSUFFICIENT_SAMPLE"}
	if s.StationCount >= threshold {
		row.Status = "AVAILABLE"
		row.Prices = &BriefPrices{Minimum: s.MinMilliBRL, Maximum: s.MaxMilliBRL, Spread: s.SpreadMilliBRL,
			DisplayMinimum: displayMilli(s.MinMilliBRL), DisplayMaximum: displayMilli(s.MaxMilliBRL), DisplaySpread: displayMilli(s.SpreadMilliBRL)}
	}
	return row
}

// BuildBrief accepts the decoded snapshot from ReadVerifiedCore. Regional
// summaries deliberately use only directory members in the selected state:
// an identical or malformed municipality code elsewhere cannot add a station.
func BuildBrief(d Definition, reviews []Review, m enterpriseexport.Manifest, snapshot enterpriseexport.Snapshot) (Brief, error) {
	if err := d.CheckAdmission(reviews); err != nil {
		return Brief{}, err
	}
	rev, err := pinnedRevision(d, m, snapshot)
	if err != nil {
		return Brief{}, err
	}
	published, err := time.Parse(time.RFC3339, rev.PublishedAt)
	if err != nil {
		return Brief{}, ErrSourceBinding
	}
	b := Brief{State: d.MarketState, Revision: rev.RevisionID, Method: d.Method, Attribution: ANPAttribution,
		Basis: "Abastevo-derived from ANP station facts", SampleNote: "Single survey sample. Station coverage can change between revisions.",
		SourceURL: rev.SourceURL, SourceDigest: rev.SourceChecksum, RegistryDigest: d.Registry.Digest, Snapshot: d.Snapshot,
		SurveyStart: rev.SurveyStart, SurveyEnd: rev.SurveyEnd, PublishedAt: rev.PublishedAt, MinimumStations: d.MinimumStations,
		MunicipalitiesWithoutObservations: []string{}, Rows: []BriefRow{}}
	if err := (Series{SurveyStart: b.SurveyStart, SurveyEnd: b.SurveyEnd, PublishedAt: published, SourceURL: b.SourceURL}).Validate(d.MinimumStations); err != nil {
		return Brief{}, err
	}
	national := analytics.Input{ContentSHA256: d.Snapshot, Revisions: []enterpriseexport.Revision{rev}, Stations: snapshot.Stations}
	regional := analytics.Input{ContentSHA256: d.Snapshot, Revisions: national.Revisions}
	ids := make(map[string]bool)
	missing := make(map[string]bool)
	for _, s := range snapshot.Stations {
		if s.State != b.State {
			continue
		}
		regional.Stations = append(regional.Stations, s)
		ids[s.StationID] = true
		if !s.Listed() {
			continue
		}
		if s.MunicipalityCode == "" {
			b.StationsWithoutMunicipality++
		} else {
			missing[s.MunicipalityCode] = true
		}
	}
	for _, p := range snapshot.Prices {
		if p.RevisionID != rev.RevisionID {
			continue
		}
		if p.AmountMilliBRL < kernel.MinMilliBRL || p.AmountMilliBRL > kernel.MaxMilliBRL {
			return Brief{}, ErrSourceBinding
		}
		national.Prices = append(national.Prices, p)
		if ids[p.StationID] {
			regional.Prices = append(regional.Prices, p)
		}
	}
	all, err := analytics.Compute(national, analytics.Options{OmitStateRankings: true, OmitMunicipalitySummaries: true, MaxRankingRows: 1})
	if err != nil || len(all.Coverage) != 1 {
		return Brief{}, ErrSourceBinding
	}
	b.NationalCoverage = all.Coverage[0]
	for _, s := range all.Summaries {
		if s.Geography.Level == analytics.LevelNational {
			b.Rows = append(b.Rows, briefRow(s, d.MinimumStations))
		}
	}
	state, err := analytics.Compute(regional, analytics.Options{OmitStateRankings: true, MaxRankingRows: 1})
	if err != nil {
		return Brief{}, ErrSourceBinding
	}
	for _, s := range state.Summaries {
		if s.Geography.Level == analytics.LevelNational {
			continue
		}
		if s.Geography.Level == analytics.LevelMunicipality {
			delete(missing, s.Geography.Code)
		}
		b.Rows = append(b.Rows, briefRow(s, d.MinimumStations))
	}
	for code := range missing {
		b.MunicipalitiesWithoutObservations = append(b.MunicipalitiesWithoutObservations, code)
	}
	sort.Strings(b.MunicipalitiesWithoutObservations)
	return b, nil
}

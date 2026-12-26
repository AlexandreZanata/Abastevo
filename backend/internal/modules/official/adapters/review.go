package adapters

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/municipalities"
)

// evidence is what a finished run keeps for the operator. Samples may hold a CNPJ
// of the sheet, so they stay in the database and out of every message.
type evidence struct {
	Reasons  map[string]int64 `json:"reasons"`
	Samples  []string         `json:"samples"`
	Admitted map[string]int64 `json:"admitted,omitempty"`
	Unlisted map[string]int64 `json:"unlisted,omitempty"`
	// NewFuels names the labels in no list, when enough rows carry them.
	NewFuels       map[string]int64 `json:"new_fuels,omitempty"`
	UnknownColumns int              `json:"unknown_columns,omitempty"`
	// Refused is the first reason; the previous release reads only this one.
	Refused  string           `json:"refused,omitempty"`
	Findings []domain.Finding `json:"findings,omitempty"`
	Notices  []domain.Finding `json:"notices,omitempty"`
	// Base is the revision of the older week in the comparison.
	Base string `json:"base,omitempty"`
	// Past says that the price history read the week, not the weekly import.
	Past bool `json:"past,omitempty"`
	// Accepted is the acceptance that published the week in spite of the findings.
	Accepted string `json:"accepted,omitempty"`
}

// minLabelRows keeps a label out of the evidence until many rows carry it: a text
// that few rows have may be the name of a seller in a wrong column.
const minLabelRows = 20

func newEvidence(q *domain.QuarantineTally, verdict domain.Verdict, base, accepted pgtype.UUID, past bool) evidence {
	out := evidence{
		Reasons: q.Counts, Samples: q.Samples, Admitted: q.Admitted, Unlisted: q.Unlisted, UnknownColumns: q.UnknownColumns,
		Findings: verdict.Findings, Notices: verdict.Notices, Base: uuidString(base), Accepted: uuidString(accepted),
		Past: past,
	}
	if !verdict.Publish {
		out.Refused = verdict.Reason
	}
	for label, rows := range q.NewFuels {
		if rows >= minLabelRows {
			if out.NewFuels == nil {
				out.NewFuels = map[string]int64{}
			}
			out.NewFuels[label] = rows
		}
	}
	return out
}

func readEvidence(raw []byte) evidence {
	var out evidence
	_ = json.Unmarshal(raw, &out) // An older run says less.
	return out
}

// findings lists why the run was refused. Runs of older releases name one reason,
// or none.
func (e evidence) findings() []domain.Finding {
	if len(e.Findings) == 0 && e.Refused != "" {
		return []domain.Finding{{Code: e.Refused}}
	}
	return e.Findings
}

// past tells whether the run was of the price history. Older releases did not say
// it, but only the history leaves out the sellers of no station.
func (e evidence) past() bool { return e.Past || len(e.Unlisted) > 0 }

func rowsOf(counts map[string]int64) int64 {
	var rows int64
	for _, n := range counts {
		rows += n
	}
	return rows
}

// comparisonBase finds the week that a new one is compared with: the published
// sheet that it replaces, or else the last published week before it, whatever was
// published most recently. A past week takes only the one right before it. The
// zero answer means that there is none.
func comparisonBase(ctx context.Context, q *official.Queries, supersedes pgtype.UUID, start pgtype.Date, past bool) (pgtype.UUID, error) {
	if supersedes.Valid {
		old, err := q.GetRevision(ctx, supersedes)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && old.Status != domain.RevisionPublished {
			return pgtype.UUID{}, nil
		}
		return old.ID, err
	}
	before, err := q.GetLatestPublishedRevisionBeforeWindow(ctx, start)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && past && !before.SurveyEnd.Time.AddDate(0, 0, 1).Equal(start.Time) {
		return pgtype.UUID{}, nil
	}
	return before.ID, err
}

// compareWeeks fills in what the review needs to know about the older week, and
// about the cities of the new one.
func compareWeeks(ctx context.Context, q *official.Queries, facts *domain.WeekFacts, revision, base pgtype.UUID, unlisted map[string]int64, cities *CitySnapshot) error {
	if cities != nil {
		rows := map[string]int64{}
		for _, week := range cities.Weeks {
			rows[week.MunicipalityCode] += int64(week.Observations)
		}
		facts.Cities = coverage(rows)
		facts.Cities.UnknownRows = int64(cities.UnknownRows)
	}
	if !base.Valid {
		return nil
	}
	facts.HasBase = true
	fuels, err := q.CompareRevisionFuels(ctx, official.CompareRevisionFuelsParams{RevisionID: revision, BaseID: base})
	if err != nil {
		return err
	}
	for _, fuel := range fuels {
		facts.BaseRows += fuel.RowsBefore
		facts.Fuels = append(facts.Fuels, domain.FuelChange{
			Product: fuel.FuelProduct, Rows: fuel.RowsNow, BaseRows: fuel.RowsBefore, Unlisted: unlisted[fuel.FuelProduct],
			Median: fuel.Median, BaseMedian: fuel.MedianBefore, Pairs: fuel.Pairs, PairRatio: fuel.PairRatio,
		})
	}
	before, err := q.RevisionCityRows(ctx, base)
	if err != nil || len(before) == 0 {
		return err // A week without city averages says nothing about its cities.
	}
	rows := make(map[string]int64, len(before))
	for _, city := range before {
		rows[city.MunicipalityCode] = city.Observations
	}
	facts.BaseCities = coverage(rows)
	return nil
}

func coverage(rowsByCity map[string]int64) *domain.Coverage {
	out := &domain.Coverage{Cities: len(rowsByCity), States: map[string]int64{}}
	for code, rows := range rowsByCity {
		city, _ := municipalities.ByCode(code)
		out.Rows += rows
		out.States[city.UF] += rows
	}
	return out
}

// weeklyParsers opens every version of the survey readers. The command that
// publishes prepared prices has versions of its own and may bring only a part of
// a week, so its runs say nothing about a file.
const weeklyParsers = "anp-v"

// Attempt says what to do with the content of a file.
type Attempt struct {
	// Published content already gave this week its prices: nothing to import.
	Published bool
	// Refused content waits for a person or for another file.
	Refused  bool
	Findings []domain.Finding
	// ParserVersion identifies the import to begin.
	ParserVersion string
}

// NextAttempt decides whether the content of a file is read for a survey week.
// Published bytes are never published again, whatever version read them. Refused
// bytes are read again once by a newer reader, once for each acceptance of their
// reasons, and once for each older week that they are compared with. past says
// that the week arrives out of order (B-BR-SOURCE-11 and 12).
func (im *Importer) NextAttempt(ctx context.Context, key domain.ImportKey, surveyStart, surveyEnd time.Time, past bool) (Attempt, error) {
	q := official.New(im.pool)
	current, err := im.CurrentSheet(ctx, surveyStart, surveyEnd)
	if err != nil {
		return Attempt{}, err
	}
	runs, err := q.SheetRuns(ctx, official.SheetRunsParams{
		SourceChecksum: key.SourceChecksum, SurveyStart: pgDate(surveyStart), SurveyEnd: pgDate(surveyEnd),
	})
	if err != nil {
		return Attempt{}, err
	}
	var last *official.SheetRunsRow
	read := map[string]bool{}
	for i, run := range runs {
		if !strings.HasPrefix(run.ParserVersion, weeklyParsers) {
			continue
		}
		if run.Status == domain.RunCompleted && (run.SourceUrl == key.SourceURL || current.Checksum == key.SourceChecksum) {
			return Attempt{Published: true}, nil
		}
		read[run.ParserVersion] = true
		if last == nil && sameReader(run.ParserVersion, key.ParserVersion) {
			last = &runs[i]
		}
	}
	switch {
	case last == nil:
		return Attempt{ParserVersion: key.ParserVersion}, nil
	case last.Status != domain.RunFailed:
		return Attempt{ParserVersion: last.ParserVersion}, nil // A run that stopped goes on.
	}
	refusal := readEvidence(last.ErrorSummary)
	findings := refusal.findings()
	accepted, err := acceptanceOf(ctx, q, key.SourceChecksum, surveyStart, findings)
	if err != nil {
		return Attempt{}, err
	}
	if again := key.ParserVersion + ":accepted-" + shortID(accepted); accepted.Valid && !read[again] {
		return Attempt{ParserVersion: again}, nil
	}
	base, changed, err := newBase(ctx, q, refusal, surveyStart, surveyEnd, past)
	if err != nil {
		return Attempt{}, err
	}
	if again := key.ParserVersion + ":base-" + shortID(base); changed && !read[again] {
		return Attempt{ParserVersion: again}, nil
	}
	return Attempt{Refused: true, Findings: findings}, nil
}

// RefusedBefore tells whether only older readers read the content of a file for a
// survey week, and none of them published it.
func (im *Importer) RefusedBefore(ctx context.Context, key domain.ImportKey, surveyStart, surveyEnd time.Time) (bool, error) {
	runs, err := official.New(im.pool).SheetRuns(ctx, official.SheetRunsParams{
		SourceChecksum: key.SourceChecksum, SurveyStart: pgDate(surveyStart), SurveyEnd: pgDate(surveyEnd),
	})
	if err != nil {
		return false, err
	}
	refused := false
	for _, run := range runs {
		if !strings.HasPrefix(run.ParserVersion, weeklyParsers) {
			continue
		}
		if run.Status == domain.RunCompleted || sameReader(run.ParserVersion, key.ParserVersion) {
			return false, nil
		}
		refused = true
	}
	return refused, nil
}

// newBase tells whether a refusal was about an older week that is no longer the
// one to compare with.
func newBase(ctx context.Context, q *official.Queries, refusal evidence, surveyStart, surveyEnd time.Time, past bool) (pgtype.UUID, bool, error) {
	findings := refusal.findings()
	if !domain.DependsOnBase(findings) || domain.CheckAcceptance(findings, domain.Codes(findings)) != nil {
		return pgtype.UUID{}, false, nil
	}
	latest, err := q.GetLatestPublishedRevisionForWindow(ctx, official.GetLatestPublishedRevisionForWindowParams{
		SurveyStart: pgDate(surveyStart), SurveyEnd: pgDate(surveyEnd),
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return pgtype.UUID{}, false, err
	}
	base, err := comparisonBase(ctx, q, latest.ID, pgDate(surveyStart), past)
	return base, err == nil && base.Valid && uuidString(base) != refusal.Base, err
}

func shortID(id pgtype.UUID) string { return hex.EncodeToString(id.Bytes[:4]) }

// sameReader tells whether a run was made by this reader. A repeated reading of
// refused bytes adds its cause after a colon.
func sameReader(version, reader string) bool {
	return version == reader || strings.HasPrefix(version, reader+":")
}

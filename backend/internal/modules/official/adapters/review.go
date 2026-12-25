package adapters

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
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
}

// minLabelRows keeps a label out of the evidence until many rows carry it: a text
// that few rows have may be the name of a seller in a wrong column.
const minLabelRows = 20

func newEvidence(q *domain.QuarantineTally, verdict domain.Verdict) evidence {
	out := evidence{
		Reasons: q.Counts, Samples: q.Samples, Admitted: q.Admitted, Unlisted: q.Unlisted, UnknownColumns: q.UnknownColumns,
		Findings: verdict.Findings, Notices: verdict.Notices,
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

func rowsOf(counts map[string]int64) int64 {
	var rows int64
	for _, n := range counts {
		rows += n
	}
	return rows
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
// bytes are read again only by a newer reader (B-BR-SOURCE-11).
func (im *Importer) NextAttempt(ctx context.Context, key domain.ImportKey, surveyStart, surveyEnd time.Time) (Attempt, error) {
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
	for i, run := range runs {
		if !strings.HasPrefix(run.ParserVersion, weeklyParsers) {
			continue
		}
		if run.Status == domain.RunCompleted && (run.SourceUrl == key.SourceURL || current.Checksum == key.SourceChecksum) {
			return Attempt{Published: true}, nil
		}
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
	return Attempt{Refused: true, Findings: readEvidence(last.ErrorSummary).findings()}, nil
}

// sameReader tells whether a run was made by this reader. A repeated reading of
// refused bytes adds its cause after a colon.
func sameReader(version, reader string) bool {
	return version == reader || strings.HasPrefix(version, reader+":")
}

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/official/domain"
)

// ErrNotHeld marks an acceptance of content that no held week has.
var ErrNotHeld = errors.New("official: no held week has this content")

// Acceptance is the decision of an operator about one held week.
type Acceptance struct {
	Checksum   string
	Reasons    []string
	Note       string
	OperatorID string
}

// Accepted is what the database keeps of a decision.
type Accepted struct {
	ID         string
	Reasons    []string
	Note       string
	OperatorID string
	At         time.Time
	// Already says that the same decision was there before.
	Already bool
}

// WaitingWeeks is how far back a held week is shown and told, as long as nobody
// decides: the current prices of a station go twelve weeks back.
const WaitingWeeks = 12

// HeldWeek is a survey week whose last reading was refused.
type HeldWeek struct {
	Start, End          time.Time
	SourceURL, Checksum string
	Findings            []domain.Finding
	// Staged rows could be used, and Aside not.
	Staged, Aside int64
	ReadAt        time.Time
	// HasPrices says that the week has prices of another file.
	HasPrices bool
	// Past says that the price history read it, so the history has to read it again:
	// the weekly import would create a station for every unknown seller.
	Past bool
	// NewBase is the older week to compare with now, when the refusal was about
	// another one.
	NewBase string
	// Accepted is the decision that waits for the import, if any.
	Accepted *Accepted
}

// Acceptable tells whether a command may accept the week.
func (w HeldWeek) Acceptable() bool {
	return domain.CheckAcceptance(w.Findings, domain.Codes(w.Findings)) == nil
}

// HeldWeeks lists the weeks since a day whose last reading was refused, oldest
// first. It only reads, so it also works on the copy of the second server.
func (im *Importer) HeldWeeks(ctx context.Context, since time.Time) ([]HeldWeek, error) {
	return heldWeeks(ctx, official.New(im.pool), since)
}

func heldWeeks(ctx context.Context, q *official.Queries, since time.Time) ([]HeldWeek, error) {
	runs, err := q.LastSheetOfEachWeek(ctx, official.LastSheetOfEachWeekParams{Since: pgDate(since), Reader: weeklyParsers})
	if err != nil {
		return nil, err
	}
	var out []HeldWeek
	for _, run := range runs {
		if run.Status != domain.RunFailed {
			continue
		}
		refusal := readEvidence(run.ErrorSummary)
		week := HeldWeek{
			Start: run.SurveyStart.Time, End: run.SurveyEnd.Time, SourceURL: run.SourceUrl, Checksum: run.SourceChecksum,
			Findings: refusal.findings(), ReadAt: run.FinishedAt.Time, Past: refusal.past(),
		}
		var counts struct{ Staged, Quarantined int64 }
		_ = json.Unmarshal(run.RowCounts, &counts) // Only to be shown.
		week.Staged, week.Aside = counts.Staged, counts.Quarantined
		_, err := q.GetCurrentPointer(ctx, official.GetCurrentPointerParams{SurveyStart: run.SurveyStart, SurveyEnd: run.SurveyEnd})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		week.HasPrices = err == nil
		base, changed, err := newBase(ctx, q, refusal, week.Start, week.End, week.Past)
		if err != nil {
			return nil, err
		}
		if changed {
			week.NewBase = uuidString(base)
		}
		if week.Accepted, err = findAcceptance(ctx, q, week.Checksum, week.Start, func(reasons []string) bool {
			return domain.Covers(reasons, week.Findings)
		}); err != nil {
			return nil, err
		}
		out = append(out, week)
	}
	return out, nil
}

// Accept records that an operator read the reasons of a held week and wants its
// prices. It publishes nothing: then runs in the same transaction, and queues the
// import that does. It names exactly the reasons that were shown, and some can
// never be accepted (B-BR-SOURCE-12).
func (im *Importer) Accept(ctx context.Context, decision Acceptance, since time.Time, then func(context.Context, pgx.Tx, HeldWeek, Accepted) error) (HeldWeek, Accepted, error) {
	fail := func(err error) (HeldWeek, Accepted, error) { return HeldWeek{}, Accepted{}, err }
	tx, err := im.pool.Begin(ctx)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := official.New(tx)
	held, err := heldWeeks(ctx, q, since)
	if err != nil {
		return fail(err)
	}
	var week HeldWeek
	for _, candidate := range held {
		if candidate.Checksum == decision.Checksum && (week.Checksum == "" || !week.Acceptable()) {
			week = candidate
		}
	}
	if week.Checksum == "" {
		return fail(ErrNotHeld)
	}
	if err := domain.CheckAcceptance(week.Findings, decision.Reasons); err != nil {
		return week, Accepted{}, err
	}
	text, err := newUUIDv4()
	if err != nil {
		return fail(err)
	}
	id, err := mustUUID(text)
	if err != nil {
		return fail(err)
	}
	reasons := domain.Codes(week.Findings)
	written, err := q.AcceptSheet(ctx, official.AcceptSheetParams{
		ID: id, Source: domain.SourceSurvey, SourceChecksum: week.Checksum, Edition: dayText(week.Start), Reasons: reasons,
		Note: strings.TrimSpace(decision.Note), OperatorID: strings.TrimSpace(decision.OperatorID),
	})
	if err != nil {
		return fail(err)
	}
	stored, err := findAcceptance(ctx, q, week.Checksum, week.Start, func(have []string) bool {
		return strings.Join(have, ",") == strings.Join(reasons, ",")
	})
	if err != nil {
		return fail(err)
	}
	if stored == nil {
		return fail(errors.New("adapters: the acceptance was not stored"))
	}
	stored.Already = written == 0
	if err := then(ctx, tx, week, *stored); err != nil {
		return fail(err)
	}
	return week, *stored, tx.Commit(ctx)
}

func findAcceptance(ctx context.Context, q *official.Queries, checksum string, surveyStart time.Time, fits func(reasons []string) bool) (*Accepted, error) {
	rows, err := q.SheetAcceptances(ctx, official.SheetAcceptancesParams{
		Source: domain.SourceSurvey, SourceChecksum: checksum, Edition: dayText(surveyStart),
	})
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		if fits(row.Reasons) {
			return &Accepted{ID: uuidString(row.ID), Reasons: row.Reasons, Note: row.Note, OperatorID: row.OperatorID, At: row.AcceptedAt.Time}, nil
		}
	}
	return nil, nil
}

// acceptanceOf finds the decision that lets a refusal pass. The zero answer means
// that there is none.
func acceptanceOf(ctx context.Context, q *official.Queries, checksum string, surveyStart time.Time, findings []domain.Finding) (pgtype.UUID, error) {
	found, err := findAcceptance(ctx, q, checksum, surveyStart, func(reasons []string) bool { return domain.Covers(reasons, findings) })
	if err != nil || found == nil {
		return pgtype.UUID{}, err
	}
	return mustUUID(found.ID)
}

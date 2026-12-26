package sourcehealth

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	queries "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/sourcehealth"
)

// keptDays is how long the checks stay: a year to compare with, and a month more.
const keptDays = 400

// Listed is one source with its newest check. Checked is false when there is none.
type Listed struct {
	Source  Source
	Check   Check
	Checked bool
}

// List returns every source of the catalogue with its newest check.
func List(ctx context.Context, db queries.DBTX) ([]Listed, error) {
	rows, err := queries.New(db).NewestChecks(ctx)
	if err != nil {
		return nil, err
	}
	newest := map[string]Check{}
	for _, row := range rows {
		newest[row.Source] = Check{
			Source: row.Source, On: row.CheckedOn.Time, State: State(row.State), Reason: row.Reason, Since: row.Since.Time,
			Edition: row.Edition, EditionOn: row.EditionOn.Time, Detail: row.Detail, FailedDays: int(row.FailedDays), CheckedAt: row.CheckedAt.Time,
		}
	}
	var out []Listed
	for _, source := range Sources() {
		check, checked := newest[source.ID]
		out = append(out, Listed{Source: source, Check: check, Checked: checked})
	}
	return out, nil
}

// lastChecks returns the check of a day and the newest one before it. The zero Check
// means that there is none.
func lastChecks(ctx context.Context, db queries.DBTX, source string, day time.Time) (today, before Check, err error) {
	rows, err := queries.New(db).LastChecks(ctx, queries.LastChecksParams{Source: source, Day: dateOf(day)})
	if err != nil {
		return Check{}, Check{}, err
	}
	for _, row := range rows {
		check := Check{
			Source: row.Source, On: row.CheckedOn.Time, State: State(row.State), Reason: row.Reason, Since: row.Since.Time,
			Edition: row.Edition, EditionOn: row.EditionOn.Time, Detail: row.Detail,
			Answer: row.Answer, Failure: row.Failure, FailedDays: int(row.FailedDays), CheckedAt: row.CheckedAt.Time,
		}
		if check.On.Equal(day) {
			today = check
		} else if before.Source == "" {
			before = check
		}
	}
	return today, before, nil
}

func save(ctx context.Context, db queries.DBTX, check Check) error {
	return queries.New(db).SaveCheck(ctx, queries.SaveCheckParams{
		Source: check.Source, CheckedOn: dateOf(check.On), State: string(check.State), Reason: check.Reason, Since: dateOf(check.Since),
		Edition: plain(noName, check.Edition, 60), EditionOn: dateOf(check.EditionOn), Detail: plain(noDetail, check.Detail, maxDetailBytes),
		Answer: check.Answer, Failure: check.Failure, FailedDays: int32(check.FailedDays),
		CheckedAt: pgtype.Timestamptz{Time: check.CheckedAt, Valid: true},
	})
}

// report adds the last word of the program that loads a source outside of the worker.
func report(ctx context.Context, db queries.DBTX, source string, now time.Time, signal *Signal) error {
	row, err := queries.New(db).SourceReport(ctx, source)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return err
	case row.Outcome == "held":
		signal.Held = append(signal.Held, row.Reason)
		signal.Detail = "edition " + row.Edition
	case now.Sub(row.CheckedAt.Time) > reportPatience:
		signal.Old = ReasonNotChecked
	case row.Reason != "":
		signal.Note = row.Reason
	}
	return nil
}

// reportPatience lets one daily run fail: the next one repairs it.
const reportPatience = 48 * time.Hour

func dateOf(day time.Time) pgtype.Date { return pgtype.Date{Time: day, Valid: !day.IsZero()} }

// What the database refuses in the name of an edition and in a detail.
var (
	noName   = regexp.MustCompile(`[^0-9A-Za-z .:/_-]+`)
	noDetail = regexp.MustCompile(`[^0-9A-Za-z .,:;%+()/_-]+`)
)

// plain keeps what the database accepts: no line break and no word of a source.
func plain(refused *regexp.Regexp, text string, limit int) string {
	text = refused.ReplaceAllString(text, "-")
	return text[:min(len(text), limit)]
}

// Tell returns the newest check of every source as the alert evaluator may see it:
// state, reason, detail and when it was made.
func Tell(ctx context.Context, db queries.DBTX) ([]Check, error) {
	rows, err := queries.New(db).ChecksToTell(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Check, 0, len(rows))
	for _, row := range rows {
		out = append(out, Check{Source: row.Source, State: State(row.State), Reason: row.Reason, Detail: row.Detail, CheckedAt: row.CheckedAt.Time})
	}
	return out, nil
}

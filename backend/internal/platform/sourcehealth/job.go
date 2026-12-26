package sourcehealth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	queries "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/sourcehealth"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// JobKind is the daily check of every source.
const JobKind = "source-health"

// Reader says what is known here of one source.
type Reader struct {
	// Signal reads the database and the files of this release. It never writes.
	Signal func(ctx context.Context, now time.Time) (Signal, error)
	// Judge reads the answer; nil looks for the marker of the catalogue.
	Judge func(reply Reply) string
}

// Reply is the start of what one light request got.
type Reply struct {
	Source Source
	// URL is the address that was asked.
	URL  string
	Body []byte
	// Whole tells whether Body is all of the answer.
	Whole  bool
	Signal Signal
	Now    time.Time
}

// Marker looks for the marker of the catalogue.
func (r Reply) Marker() string { return r.Source.Ask.hasMarker(r.Body, r.Whole) }

// Job checks every source and writes one row for each (B-BR-HEALTH-07).
type Job struct {
	Pool    *pgxpool.Pool
	Readers map[string]Reader
	Asker   Asker
	Now     func() time.Time
	sources []Source // the catalogue, unless a test has its own
}

// Kind and Version identify the job.
func (Job) Kind() string { return JobKind }

// Version of the payload.
func (Job) Version() int { return 1 }

// Handle asks each source at most once a day: a second try on the same day keeps the
// answer of the first. A source that is away is a result. Only a fault on this side
// fails the job, after all the other sources were checked.
func (j Job) Handle(ctx context.Context, _ jobs.Job) error {
	now := time.Now().UTC()
	if j.Now != nil {
		now = j.Now().UTC()
	}
	sources := j.sources
	if sources == nil {
		sources = Sources()
	}
	var faults []error
	for _, source := range sources {
		if err := j.check(ctx, source, now); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			faults = append(faults, fmt.Errorf("%s: %w", source.ID, err))
		}
	}
	if _, err := queries.New(j.Pool).DeleteOldChecks(ctx, dateOf(now.Truncate(24*time.Hour).AddDate(0, 0, -keptDays))); err != nil {
		faults = append(faults, err)
	}
	return errors.Join(faults...)
}

func (j Job) check(ctx context.Context, source Source, now time.Time) error {
	reader := j.Readers[source.ID]
	if reader.Signal == nil {
		return errors.New("nothing here reads this source")
	}
	signal, err := reader.Signal(ctx, now)
	if err != nil {
		return err
	}
	if !signal.Off {
		if err := report(ctx, j.Pool, source.ID, now, &signal); err != nil {
			return err
		}
	}
	day := now.Truncate(24 * time.Hour)
	today, before, err := lastChecks(ctx, j.Pool, source.ID, day)
	if err != nil {
		return err
	}
	answer := today.Answer
	switch {
	case today.Failure != "":
		answer = today.Failure
	case answer == ReasonNewer && !signal.EditionOn.Equal(today.EditionOn):
		answer = Answered // what was newer in the morning has arrived since then
	}
	if answer == "" && source.Ask != nil && !signal.Off {
		address := *source.Ask
		if len(signal.At) > 0 {
			address.URL = signal.At[before.FailedDays%len(signal.At)]
		}
		judge := reader.Judge
		if judge == nil {
			judge = Reply.Marker
		}
		answer = j.Asker.Ask(ctx, address, func(body []byte, whole bool) string {
			return judge(Reply{Source: source, URL: address.URL, Body: body, Whole: whole, Signal: signal, Now: now})
		})
		if answer == "" {
			return errors.Join(ctx.Err(), errors.New("the request was given up"))
		}
	}
	check := Decide(source, day, signal, answer, before)
	check.CheckedAt = now
	return save(ctx, j.Pool, check)
}

package read

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/quality"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/quality/domain"
)

// SourceDay is the edition that people see of a stream and the day from which its age
// is counted.
type SourceDay struct {
	Published bool
	Edition   string
	On        time.Time
}

// SourceDay tells how new the published data of a stream is: the newest sample, the
// first day that a file of fines may be from, or, for what has no day of its own as the
// workbook of enforcement, the day on which its newest change was published here.
func (r *Reader) SourceDay(ctx context.Context, now time.Time, source, stream string) (SourceDay, error) {
	lease, revision, err := r.lease(ctx, source, stream, now)
	if errors.Is(err, ErrNoLease) {
		return SourceDay{}, nil
	}
	if err != nil {
		return SourceDay{}, err
	}
	day := SourceDay{Published: true, Edition: lease.Edition}
	switch stream {
	case domain.StreamPMQCAssay:
		sample, err := quality.New(r.pool).NewestSampleDay(ctx, quality.NewestSampleDayParams{
			RevisionID: revision, PublishedOn: pgtype.Date{Time: lease.PublishedAt.UTC(), Valid: true},
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return SourceDay{}, err
		}
		day.On = sample.Time
	case domain.StreamSanction:
		layout := time.DateOnly
		if lease.SourceClockPrecision == "MONTH" {
			layout = "2006-01"
		}
		day.On, _ = time.Parse(layout, lease.SourceClockValue)
	}
	if day.On.IsZero() {
		day.On = lease.PublishedAt.UTC().Truncate(24 * time.Hour)
	}
	return day, nil
}

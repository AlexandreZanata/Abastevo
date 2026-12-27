package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
)

// NewestWeek returns the published survey week that ended last and the address of its
// file. Zero means that no week was ever published.
func (im *Importer) NewestWeek(ctx context.Context) (end time.Time, sourceURL string, err error) {
	week, err := official.New(im.pool).LatestRankingRevision(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, "", nil
	}
	return week.SurveyEnd.Time, week.SourceUrl, err
}

// NationalMean returns the mean price of a fuel over all stations of the newest week
// since a day, in thousandths of a real. Zero means that there is none.
func (im *Importer) NationalMean(ctx context.Context, fuel, unit string, since time.Time) (int64, error) {
	mean, err := official.New(im.pool).NewestNationalMean(ctx, official.NewestNationalMeanParams{
		Since: pgDate(since), FuelProduct: fuel, Unit: unit,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return mean.MeanMilliBrl, err
}

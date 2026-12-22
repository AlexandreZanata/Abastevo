package read

import (
	"context"
	official "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/official"
	"github.com/jackc/pgx/v5"
	"time"
)

// CitySample contains only aggregates publishable on a fuel-by-city page.
type CitySample struct {
	IBGE, State, Revision string
	Start, End            time.Time
	Count                 int
	Low, High             int64
}

func GasolineSamples(ctx context.Context, tx pgx.Tx, filter string) ([]CitySample, error) {
	rows, err := official.New(tx).PautaCitySamples(ctx, filter)
	if err != nil {
		return nil, err
	}
	out := make([]CitySample, 0, len(rows))
	for _, r := range rows {
		out = append(out, CitySample{IBGE: r.City, State: r.Uf, Revision: r.Revision, Start: r.Starts.Time, End: r.Ends.Time, Count: int(r.Stations), Low: r.Lowest, High: r.Highest})
	}
	return out, nil
}

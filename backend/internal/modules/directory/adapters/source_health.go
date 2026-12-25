package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	directory "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/directory"
)

// SourceLoads tells when the sources of the stations were last loaded. A zero time
// means never.
type SourceLoads struct{ Pool *pgxpool.Pool }

// Registry returns when the newest changed edition of the ANP registry was loaded.
func (s SourceLoads) Registry(ctx context.Context) (time.Time, error) {
	return loadedAt(directory.New(s.Pool).NewestRegistryLoad(ctx))
}

// Positions returns when the newest national load of positions happened.
func (s SourceLoads) Positions(ctx context.Context) (time.Time, error) {
	return loadedAt(directory.New(s.Pool).NewestPositionLoad(ctx))
}

// TradeNames returns the newest month of the names of the Federal Revenue and when it
// was first loaded.
func (s SourceLoads) TradeNames(ctx context.Context) (month string, loaded time.Time, err error) {
	names, err := directory.New(s.Pool).NewestTradeNames(ctx)
	loaded, err = loadedAt(names.LoadedAt, err)
	return names.Month, loaded, err
}

func loadedAt(at pgtype.Timestamptz, err error) (time.Time, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return at.Time, err
}

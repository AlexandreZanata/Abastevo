package adapters

import (
	"context"
	"errors"
	"time"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// PurgeAfterRestore prevents a logical restore from serving a resurrected
// position before retention has run across the platform index. The ordinary
// boot path makes a single point read, including on read-only standbys.
func (s *RetentionPGStore) PurgeAfterRestore(ctx context.Context) error {
	return s.afterRestore(ctx, func(ctx context.Context, now time.Time) error {
		_, err := s.purge(ctx, nil, now, true)
		return err
	})
}

func (s *RetentionPGStore) afterRestore(ctx context.Context, purge func(context.Context, time.Time) error) error {
	if s == nil || s.Pool == nil || purge == nil {
		return app.ErrUnavailable
	}
	var confirmed bool
	err := s.Pool.QueryRow(ctx, `SELECT r.generation=g.generation FROM public.tracking_restore_receipt r
 CROSS JOIN public.tracking_restore_generation g WHERE r.singleton`).Scan(&confirmed)
	if err != nil {
		// A rolling upgrade can still read the previous schema. An incomplete
		// current restore, including an unpopulated view, always stays closed.
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "42P01" {
			var previous bool
			if e := s.Pool.QueryRow(ctx, `SELECT COALESCE(max(version)<'000790',false) FROM public.schema_migrations`).Scan(&previous); e == nil && previous {
				return nil
			}
		}
		return err
	}
	if confirmed {
		return nil
	}
	// This transaction keeps only the marker locked. Each tenant uses its
	// own ordinary scoped transaction. A failure never stamps the generation,
	// and committed purges are safe to repeat.
	if s.Pool.Config().MaxConns < 2 {
		return app.ErrUnavailable
	}
	return pgx.BeginTxFunc(ctx, s.Pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		var generation, receipt string
		var now time.Time
		if err := tx.QueryRow(ctx, `SELECT g.generation::text,r.generation::text,clock_timestamp()
 FROM public.tracking_restore_receipt r CROSS JOIN public.tracking_restore_generation g
 WHERE r.singleton FOR UPDATE OF r`).Scan(&generation, &receipt, &now); err != nil {
			return err
		}
		if generation == receipt {
			return nil
		}
		if err := purge(ctx, now.UTC()); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE public.tracking_restore_receipt SET generation=$1::uuid WHERE singleton AND generation=$2::uuid`, generation, receipt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return app.ErrUnavailable
		}
		return nil
	})
}

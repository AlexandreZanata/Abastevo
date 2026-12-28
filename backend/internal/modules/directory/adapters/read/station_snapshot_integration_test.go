//go:build integration

package read

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/directory/application"
)

func tracedReader(t testing.TB, pool *pgxpool.Pool, tracer pgx.QueryTracer) *Reader {
	t.Helper()
	cfg := pool.Config()
	cfg.ConnConfig.Tracer = tracer
	counted, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(counted.Close)
	return NewReader(counted)
}

func TestStationReadsUseOneStatement(t *testing.T) {
	pool := freshPool(t)
	stageHandoff(t, pool)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `INSERT INTO directory_stations(id,display_name) VALUES(gen_random_uuid(),'[DETAIL-TEST] Community')`); err != nil {
		t.Fatal(err)
	}
	items, _, err := NewReader(pool).Search(ctx, application.SearchFilter{Limit: 20})
	if err != nil || len(items) != 4 {
		t.Fatalf("fixture: %d rows, %v", len(items), err)
	}
	counter := &pageQueryCounter{}
	reader := tracedReader(t, pool, counter)
	for _, item := range items {
		for _, byCNPJ := range []bool{false, true} {
			if byCNPJ && item.CNPJNormalized == nil {
				continue
			}
			counter.count.Store(0)
			var got application.Station
			if byCNPJ {
				got, err = reader.ByCNPJ(ctx, *item.CNPJNormalized)
			} else {
				got, err = reader.Detail(ctx, item.ID)
			}
			if err != nil || !reflect.DeepEqual(got, item) {
				t.Fatalf("by CNPJ %t: station and list differ, %v", byCNPJ, err)
			}
			if queries := counter.count.Load(); queries != 1 {
				t.Errorf("by CNPJ %t: %d statements, want one", byCNPJ, queries)
			}
		}
	}
	counter.count.Store(0)
	if _, err := reader.ByCNPJ(ctx, "not-a-cnpj"); !errors.Is(err, application.ErrInvalidFilter) {
		t.Fatalf("invalid CNPJ: %v", err)
	}
	if _, err := reader.Detail(ctx, "not-a-uuid"); err == nil || counter.count.Load() != 0 {
		t.Fatal("invalid input reached database")
	}
}

// Let a second connection retire the CNPJ immediately after PostgreSQL has
// returned the first result. The reader must never mix two catalog versions.
type retireAfterRead struct {
	pageQueryCounter
	once   sync.Once
	retire func()
}

func (r *retireAfterRead) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {
	r.once.Do(r.retire)
}

func TestStationReadsKeepTheSameSnapshotAcrossRetirement(t *testing.T) {
	for _, byCNPJ := range []bool{false, true} {
		pool := freshPool(t)
		stageHandoff(t, pool)
		ctx := t.Context()
		const cnpj = "04218406000104"
		want, err := NewReader(pool).ByCNPJ(ctx, cnpj)
		if err != nil || want.Official == nil {
			t.Fatalf("fixture: %v", err)
		}
		trace := &retireAfterRead{retire: func() {
			tag, err := pool.Exec(ctx, `WITH retired AS (
                UPDATE directory_identifiers SET valid_to=now()
                WHERE normalized_value=$1 AND valid_to IS NULL RETURNING station_id)
                UPDATE directory_stations SET display_name='[DETAIL-TEST] Retired'
                WHERE id IN (SELECT station_id FROM retired)`, cnpj)
			if err != nil || tag.RowsAffected() != 1 {
				t.Errorf("concurrent retirement: %v", err)
			}
		}}
		reader := tracedReader(t, pool, trace)
		var got application.Station
		if byCNPJ {
			got, err = reader.ByCNPJ(ctx, cnpj)
		} else {
			got, err = reader.Detail(ctx, want.ID)
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("by CNPJ %t: statement lost its snapshot, %v", byCNPJ, err)
		}
		after, err := reader.Detail(ctx, want.ID)
		if err != nil || after.DisplayName != "[DETAIL-TEST] Retired" || after.CNPJNormalized != nil || after.Official != nil {
			t.Fatalf("next statement missed retirement: %v", err)
		}
		if _, err := reader.ByCNPJ(ctx, cnpj); !errors.Is(err, application.ErrUnknownStation) {
			t.Fatalf("retired CNPJ: %v", err)
		}
	}
}

func TestStationReadsFailClosedAndRecover(t *testing.T) {
	pool := freshPool(t)
	stageHandoff(t, pool)
	ctx := t.Context()
	const cnpj = "04218406000104"
	reader := NewReader(pool)
	want, err := reader.ByCNPJ(ctx, cnpj)
	if err != nil || want.Official == nil {
		t.Fatalf("fixture: %v", err)
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE registry_assertions RENAME TO missing_anchors"); err != nil {
		t.Fatal(err)
	}
	if got, err := reader.Detail(ctx, want.ID); err == nil || got.ID != "" {
		t.Fatal("partial station during outage")
	}
	if got, err := reader.ByCNPJ(ctx, cnpj); err == nil || got.ID != "" {
		t.Fatal("partial CNPJ result during outage")
	}
	if _, err := pool.Exec(ctx, "ALTER TABLE missing_anchors RENAME TO registry_assertions"); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		t.Run("parallel", func(t *testing.T) {
			t.Parallel()
			got, err := reader.ByCNPJ(t.Context(), cnpj)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("read after recovery: %v", err)
			}
		})
	}
}

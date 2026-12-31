package adapters

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	qadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/admin"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// loginTables answers the one read of the limit and keeps what a failure
// writes. The real tables are in store_integration_test.go.
type loginTables struct {
	known bool
	since time.Time
	ends  time.Time
}

func (l *loginTables) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.Contains(sql, "SET blocked_until") {
		l.ends = args[0].(pgtype.Timestamptz).Time
	}
	return pgconn.CommandTag{}, nil
}

func (l *loginTables) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, pgx.ErrNoRows
}

func (l *loginTables) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	if len(args) == 2 {
		l.since = args[0].(pgtype.Timestamptz).Time
	}
	return knownRow(l.known)
}

type knownRow bool

func (k knownRow) Scan(into ...any) error {
	if answer, ok := into[0].(*bool); ok {
		*answer = bool(k)
	}
	return nil
}

// ADM-04: contracts/lean/Abastevo/Rules/BackofficeLogin.lean. Times are milliseconds.
func TestLeanBackofficeLoginWait(t *testing.T) {
	type in struct {
		EndsIn *int64 `json:"block_ends_in"`
		Known  bool
		Held   int32
		Oldest int64 `json:"oldest_ago"`
	}
	type out struct {
		Waits bool
		Wait  int64
	}
	now := time.UnixMilli(1_000_000_000_000)
	ago := func(ms int64) pgtype.Timestamptz { return stamp(now.Add(-time.Duration(ms) * time.Millisecond)) }
	leancontract.Replay(t, "backoffice/login-wait", func(c in) out {
		var sentinel qadmin.LockLoginWindowRow
		if c.EndsIn != nil {
			sentinel.BlockedUntil = ago(-*c.EndsIn)
		}
		tables := &loginTables{known: c.Known}
		wait, waits, err := loginLimit(context.Background(), qadmin.New(tables), sentinel,
			qadmin.SumLoginFailuresRow{Failures: c.Held, Oldest: ago(c.Oldest)}, "client", now)
		if err != nil {
			t.Fatal(err)
		}
		if !tables.since.IsZero() && !tables.since.Equal(now.Add(-30*24*time.Hour)) {
			t.Errorf("a client is known since %v", tables.since)
		}
		return out{waits, wait.Milliseconds()}
	})
}

// The block that the model starts is the one that a failure writes, and the
// windows that the model counts are the ones of the queries.
func TestLeanBackofficeLoginBlock(t *testing.T) {
	now := time.UnixMilli(1_000_000_000_000).UTC()
	for _, starts := range []bool{true, false} {
		tables := &loginTables{}
		if err := recordFailure(context.Background(), qadmin.New(tables), starts, "client", "request", now); err != nil {
			t.Fatal(err)
		}
		if starts != tables.ends.Equal(now.Add(15*time.Minute)) || starts == tables.ends.IsZero() {
			t.Errorf("starts=%v: the block ends at %v", starts, tables.ends)
		}
	}
	if ipWindow != 15*time.Minute || globalWindow != time.Hour || ipFailureLimit != 5 || globalFailureLimit != 50 {
		t.Error("the limits are not those of the model")
	}
}

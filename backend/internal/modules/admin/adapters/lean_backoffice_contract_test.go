package adapters

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	qadmin "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/admin"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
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

// factorTables holds the second factor of one person, as the statements of
// second_factor.sql change it. The real tables are in
// second_factor_integration_test.go.
type factorTables struct {
	loginTables
	row      qadmin.LockSecondFactorRow
	recovery map[string]bool // unused ones by hash
}

func (f *factorTables) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	name, _, _ := strings.Cut(strings.TrimPrefix(sql, "-- name: "), " ")
	switch name {
	case "UseRecoveryCode":
		if hash := args[2].(string); f.recovery[hash] {
			delete(f.recovery, hash)
			return pgconn.NewCommandTag("UPDATE 1"), nil
		}
		return pgconn.NewCommandTag("UPDATE 0"), nil
	case "SetSecondFactorFailures":
		f.row.FailedAt = args[0].([]pgtype.Timestamptz)
	case "SetSecondFactorDisableFailures":
		f.row.DisableFailedAt = args[0].([]pgtype.Timestamptz)
	case "AcceptSecondFactorCode":
		f.row.LastUsedStep, f.row.FailedAt = args[0].(int64), nil
	case "InsertAudit", "InsertAuditOnce":
	default:
		return pgconn.CommandTag{}, errors.New("unexpected statement " + name)
	}
	return pgconn.NewCommandTag("UPDATE 1"), nil
}

func (f *factorTables) QueryRow(context.Context, string, ...any) pgx.Row { return factorRow{f.row} }

type factorRow struct{ qadmin.LockSecondFactorRow }

func (r factorRow) Scan(into ...any) error {
	*into[0].(*pgtype.UUID), *into[1].(*[]byte), *into[2].(*pgtype.Timestamptz) = r.ID, r.SealedSecret, r.ConfirmedAt
	*into[3].(*int64), *into[4].(*[]pgtype.Timestamptz), *into[5].(*[]pgtype.Timestamptz) = r.LastUsedStep, r.FailedAt, r.DisableFailedAt
	return nil
}

// B-BR-BO-65: contracts/lean/Abastevo/Rules/BackofficeFactor.lean. One case is
// a story: what one person sends, in order. Times are milliseconds. Which step
// a code belongs to is backoffice/totp-step, so each attempt sets the last one.
func TestLeanBackofficeCodeCount(t *testing.T) {
	type attempt struct {
		At        int64
		Typed     string
		Disabling bool
		Address   int
	}
	type out struct {
		Answers        []string
		Waits          []int64
		Login, Disable []int64
	}
	sealer, err := domain.NewSecretSealer(bytes.Repeat([]byte{1}, domain.SealingKeyBytes))
	if err != nil {
		t.Fatal(err)
	}
	secret := bytes.Repeat([]byte{7}, domain.TOTPSecretBytes)
	sealed, err := sealer.Seal(rand.Reader, "", secret)
	if err != nil {
		t.Fatal(err)
	}
	start := time.UnixMilli(1_000_000_000_000).UTC()
	ages := func(stored []pgtype.Timestamptz) []int64 {
		at := []int64{}
		for _, failed := range times(stored) {
			at = append(at, failed.Sub(start).Milliseconds())
		}
		return at
	}
	leancontract.Replay(t, "backoffice/code-count", func(story []attempt) out {
		tables := &factorTables{recovery: map[string]bool{}}
		tables.row = qadmin.LockSecondFactorRow{ID: uid("00000000-0000-4000-8000-000000000001"), SealedSecret: sealed, ConfirmedAt: stamp(start)}
		store := &Store{Sealer: sealer}
		got := out{Answers: []string{}, Waits: []int64{}}
		for i, a := range story {
			now := start.Add(time.Duration(a.At) * time.Millisecond)
			step := domain.TOTPStep(now)
			tables.row.LastUsedStep = step - 1
			recovery := domain.NewRecoveryCode(bytes.Repeat([]byte{byte(i)}, domain.RecoveryCodeBytes))
			code := map[string]string{"MISSING": "", "RIGHT": domain.TOTPCode(secret, step), "USED": domain.TOTPCode(secret, step),
				"RECOVERY": recovery, "OLD_RECOVERY": recovery}[a.Typed]
			switch a.Typed {
			case "USED":
				tables.row.LastUsedStep = step
			case "RECOVERY":
				normalized, _ := domain.NormalizeRecoveryCode(recovery)
				tables.recovery[domain.HashRecoveryCode(normalized)] = true
			case "WRONG":
				for n := 0; ; n++ {
					code = fmt.Sprintf("%06d", n)
					if _, right := domain.MatchTOTP(secret, code, now, 0); !right {
						break
					}
				}
			}
			asked, ok, err := store.checkSecondFactor(t.Context(), qadmin.New(tables), app.SecondFactorProof{Code: code, Disabling: a.Disabling, IPHash: fmt.Sprint("address ", a.Address)}, now)
			answer, wait := "REFUSED", int64(0)
			var limited *domain.RateLimitedError
			switch {
			case errors.Is(err, domain.ErrCodeRequired):
				answer = "ASKED"
			case errors.As(err, &limited):
				answer, wait = "WAIT", limited.RetryAfter.Milliseconds()
			case err != nil:
				t.Fatal(err)
			case ok:
				answer = "ACCEPTED"
			}
			if !asked || ok != (answer == "ACCEPTED") {
				t.Errorf("%+v: asked=%v ok=%v", a, asked, ok)
			}
			got.Answers, got.Waits = append(got.Answers, answer), append(got.Waits, wait)
		}
		got.Login, got.Disable = ages(tables.row.FailedAt), ages(tables.row.DisableFailedAt)
		return got
	})
}

//go:build integration

package adapters_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestFiscalMachineMandate(t *testing.T) { runFiscalBilling(t, "mandate") }

// B-BR-FIS-047. Only the in-flight request uses this pool. At the first
// account lock the key has already been read and the signature and scope
// checked. Hold that query while a separate connection commits the change.
type fiscalMandateGate struct {
	fiscalCallCounter
	change             func()
	paused, downstream atomic.Bool
}

func (g *fiscalMandateGate) TraceQueryStart(ctx context.Context, conn *pgx.Conn, q pgx.TraceQueryStartData) context.Context {
	ctx = g.fiscalCallCounter.TraceQueryStart(ctx, conn, q)
	switch {
	case strings.HasPrefix(q.SQL, "-- name: ShareLegalAccount "):
		if g.proof.Load() == 1 && g.confirmation.Load() == 0 && g.paused.CompareAndSwap(false, true) {
			g.change()
		}
	case strings.HasPrefix(q.SQL, "-- name: CheckoutAttempts "),
		strings.HasPrefix(q.SQL, "-- name: ReserveFiscalAttempt "),
		strings.HasPrefix(q.SQL, "-- name: RecordFiscalOutcome "):
		g.downstream.Store(true)
	}
	return ctx
}

func (x splitFixture) testFiscalMandate(t *testing.T) {
	t.Helper()
	const post = "entries/post"
	used := 0
	for _, change := range []string{"revoked", "expired", "reappointed"} {
		t.Run(change, func(t *testing.T) {
			// Prove the same client can post before the change, including
			// under the current paid term. The next command is a fresh write.
			c := x.integration(t, "ledger.write")
			used++
			c.check(t, c.sign(t, post, costPurchase(t), 0), 200, "", used)
			since := x.checkFiscalActivity(t, fiscalActivityCounts{used: used})
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			gate := &fiscalMandateGate{change: func() {
				switch change {
				case "revoked":
					x.revoke(t, c)
				case "expired":
					// Age only this synthetic grant, without sleeping or
					// changing the database clock or signed timestamp.
					tag, err := x.f.Admin.Exec(ctx, `UPDATE org_fiscal_clients
					 SET created_at=statement_timestamp()-interval '48 hours',
					     expires_at=statement_timestamp()-interval '1 hour'
					 WHERE org_id=$1 AND client_id=$2`, c.org, c.id)
					if err != nil || tag.RowsAffected() != 1 {
						t.Fatal("could not expire the in-flight grant")
					}
				case "reappointed":
					matrixAssign(t, x.deviceFixtureState, x.owner, "ADMIN", "ORG", "ACTIVE")
					matrixAssign(t, x.deviceFixtureState, x.owner, "OWNER", "ORG", "ACTIVE")
				}
			}}
			cfg := x.f.Runtime.Config()
			cfg.ConnConfig.Tracer = gate
			pool, err := pgxpool.NewWithConfig(ctx, cfg)
			if err != nil {
				t.Fatal("open mandate fixture")
			}
			defer pool.Close()
			pending := c
			pending.router, _ = checkoutRouter(t, x, pool, fiscalCheckoutConfig(false))
			body := costPurchase(t)
			status, code := 401, "UNAUTHORIZED"
			if change == "reappointed" {
				status, code = 403, "FORBIDDEN"
			}
			pending.check(t, pending.sign(t, post, body, 0).WithContext(ctx), status, code, 0)
			gate.requireAdmission(t)
			if ctx.Err() != nil || !gate.paused.Load() || gate.downstream.Load() || gate.ledger.Load() != 0 {
				t.Fatal("mandate confirmation did not stop the suspended request before billing and posting")
			}
			// Only the control may have a reservation, receipt and charge.
			var clean bool
			err = x.f.Admin.QueryRow(ctx, `SELECT
			 (SELECT count(*) FROM org_fiscal_attempts WHERE org_id=$1 AND client_id=$2)=1 AND
			 (SELECT count(*) FROM org_fiscal_requests WHERE org_id=$1 AND client_id=$2)=1 AND
			 NOT EXISTS(SELECT FROM org_fiscal_entries WHERE org_id=$1 AND operation_id=$3) AND
			 NOT EXISTS(SELECT FROM org_audit_events WHERE org_id=$1 AND operation_id=$3)`,
				c.org, c.id, body["operation_id"]).Scan(&clean)
			if err != nil || !clean || x.checkFiscalActivity(t, fiscalActivityCounts{used: used}) != since {
				t.Fatal("interrupted mandate changed proof, journal, audit or metering state")
			}
		})
	}
}

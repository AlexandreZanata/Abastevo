//go:build integration && fiscalrestore

package adapters_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// B-BR-FIS-042. Keep independent SIGNED and RESERVED sales in the same
// snapshot as the lost mTLS response, using the original issuer and series.
func nfeBeforeSnapshot(t *testing.T, x splitFixture, w, observer fiscal.NFeWorker, p app.Principal, first nfeCommand) (nfeCommand, nfeCommand) {
	t.Helper()
	reserve := func(number int, lot int64) nfeCommand {
		in := goodsAt(t, x, "55", first.in.EntityID, first.in.EstablishmentID)
		in["number"] = number
		c := nfeUnsignedApproval(t, x, in, lot)
		nfeReserve(t, w, p, c)
		return c
	}
	stale := reserve(8, 43)
	w.Submit = nil
	w.Sign = func(ctx context.Context, s goods.Snapshot, raw []byte) ([]byte, error) {
		if stale.signed != nil || s.AccessKey() != stale.key || !bytes.Equal(raw, stale.unsigned) {
			t.Fatal("unexpected second signature input")
		}
		nfeProgress(t, observer, p, stale.a.OperationID, dispatch.Signing)
		signed, err := nfeTestSign(ctx, s, raw)
		if err != nil {
			t.Fatal("second synthetic signature failed")
		}
		ref, err := nfe.VerifyCompact55(s, signed, w.LeafDER)
		if err != nil {
			t.Fatal("invalid second synthetic signature")
		}
		stale.signed, stale.ref = bytes.Clone(signed), ref
		return signed, nil
	}
	nfeProgress(t, w, p, stale.a.OperationID, dispatch.Signed)
	reserved := reserve(9, 44)
	nfeJournalCounts(t, x, [5]int{1, 1, 3, 8, 3})
	var active bool
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT FROM public.fiscal_journal_permits)`).Scan(&active); err != nil || !active {
		t.Fatal("snapshot must exclude a nonempty permit table")
	}
	return stale, reserved
}

// The local receiver consumes the second batch only after the copy. Losing
// the acknowledgment leaves the real source ahead of the restored history.
func nfeSendAfterSnapshot(t *testing.T, ctx context.Context, x splitFixture, w, observer fiscal.NFeWorker, p app.Principal, stale nfeCommand) {
	t.Helper()
	interrupted, stop := context.WithCancel(ctx)
	defer stop()
	sends := 0
	w.Submit = func(_ context.Context, body []byte) ([]byte, error) {
		sends++
		if sends != 1 || len(stale.signed) == 0 || !bytes.Equal(body, stale.batch()) {
			t.Fatal("wrong post-snapshot batch or duplicate submission")
		}
		nfeProgress(t, observer, p, stale.a.OperationID, dispatch.Sending)
		stop()
		return nil, context.Canceled
	}
	if _, err := w.Advance(interrupted, p, stale.a.OperationID); err == nil || sends != 1 {
		t.Fatal("missing post-snapshot submission")
	}
	nfeProgress(t, w, p, stale.a.OperationID, dispatch.Sending)
	nfeJournalCounts(t, x, [5]int{1, 1, 3, 9, 3})
}

func nfeRestoreClosed(t *testing.T, ctx context.Context, pool *pgxpool.Pool, p app.Principal) {
	t.Helper()
	var closed bool
	err := database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM org_fiscal_nfe_issuers)
 AND NOT EXISTS(SELECT FROM org_fiscal_nfe_series)
 AND NOT EXISTS(SELECT FROM org_fiscal_nfe_jobs)
 AND NOT EXISTS(SELECT FROM org_fiscal_nfe_steps)
 AND NOT has_table_privilege('org_fiscal_nfe_steps','INSERT')
 AND has_column_privilege('org_fiscal_nfe_steps','stage','INSERT')
 AND NOT has_column_privilege('org_fiscal_nfe_steps','recorded_at','INSERT')
 AND NOT has_any_column_privilege('org_fiscal_nfe_jobs','INSERT')
 AND NOT has_any_column_privilege('org_fiscal_nfe_issuers','INSERT')
 AND NOT has_any_column_privilege('org_fiscal_nfe_series','INSERT')`).Scan(&closed)
	})
	if err != nil || !closed {
		t.Fatal("unpermitted recovery login exposed journal data or excess writes")
	}
}

func nfeRestoreHistory(t *testing.T, ctx context.Context, pool *pgxpool.Pool, p app.Principal, id, stage string, revision int) {
	t.Helper()
	var scoped bool
	err := database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT (SELECT count(*)=1 AND bool_and(operation_id=$1) FROM org_fiscal_nfe_jobs)
 AND (SELECT count(*)=$3 AND bool_and(operation_id=$1)
      AND bool_or(revision=$3 AND stage=$2) FROM org_fiscal_nfe_steps)`, id, stage, revision).Scan(&scoped)
	})
	if err != nil || !scoped {
		t.Fatalf("expected only the permitted %s history", stage)
	}
}

// Check the entire restored journal as the fixture administrator. A narrow
// permit could otherwise hide an extra send, allocation or audit record.
func nfeRestoreCounts(t *testing.T, ctx context.Context, admin *pgxpool.Pool, org, stale, reserved string, steps int) {
	t.Helper()
	var intact bool
	err := admin.QueryRow(ctx, `SELECT
 (SELECT count(*)=3 AND count(DISTINCT draft_id)=3 AND bool_and(nfe_no BETWEEN 7 AND 9 AND lot_no=nfe_no+35)
  FROM org_fiscal_nfe_jobs WHERE org_id=$1)
 AND (SELECT count(*)=$4 AND count(*) FILTER (WHERE stage='SENDING')=1
      AND count(*) FILTER (WHERE operation_id=$2)=3 AND bool_or(operation_id=$2 AND stage='SIGNED')
      AND count(*) FILTER (WHERE operation_id=$3)=1 AND bool_or(operation_id=$3 AND stage='RESERVED')
      FROM org_fiscal_nfe_steps WHERE org_id=$1)
 AND (SELECT count(*)=3 FROM org_audit_events WHERE org_id=$1 AND action='fiscal.nfe.reserved')`,
		org, stale, reserved, steps).Scan(&intact)
	if err != nil || !intact {
		t.Fatal("restored journal must retain both pre-send jobs without new work")
	}
}

func nfeStaleRecovery(t *testing.T, ctx context.Context, admin *pgxpool.Pool, r fiscal.NFeWorker, p app.Principal, leaf []byte, stale, reserved nfeCommand) {
	t.Helper()
	pool, org := r.Store.Pool, p.Scope.OrgID().String()
	login := pool.Config().ConnConfig.User
	role := pgx.Identifier{login}.Sanitize()
	nfeRestoreClosed(t, ctx, pool, p)
	nfeRestoreCounts(t, ctx, admin, org, stale.a.OperationID, reserved.a.OperationID, 8)
	// Make all the ordinary prerequisites available on this copy. The
	// recovery permit alone must keep work from reaching either callback.
	r.Store.BetaWrites, r.LeafDER = true, leaf
	r.Sign = func(context.Context, goods.Snapshot, []byte) ([]byte, error) {
		t.Fatal("restored reservation reached the signer")
		return nil, app.ErrLegalDenied
	}
	r.Submit = func(context.Context, []byte) ([]byte, error) {
		t.Fatal("stale signature reached submission")
		return nil, app.ErrLegalDenied
	}
	check := func(c nfeCommand, from, to string, rev int) {
		t.Helper()
		id := c.a.OperationID
		journalPermit(t, admin, login, "NFE", org, id, p.Member)
		nfeRestoreHistory(t, ctx, pool, p, id, from, rev)
		if replay, err := r.Reserve(ctx, p, c.a, c.in); replay || !errors.Is(err, app.ErrLegalDenied) {
			t.Fatal("recovery login admitted a reservation replay")
		}
		if _, err := r.Advance(ctx, p, id); !errors.Is(err, app.ErrLegalDenied) {
			t.Fatalf("expected primary-only preflight at %s", from)
		}
		// Even an accidental table-level grant must fail on an otherwise
		// valid next edge. Do not rely on a duplicate or FK violation.
		if _, err := admin.Exec(ctx, "GRANT INSERT ON "+nfeRestoreTables+" TO "+role); err != nil {
			t.Fatal("inject excess journal grants")
		}
		err := database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO org_fiscal_nfe_steps
 (org_id,operation_id,revision,actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks)
 VALUES ($1,$2,$3::integer+1,$4,$5,0,$3,$6,0)`, org, id, rev, p.Member, to, from)
			return err
		})
		// Revoking table INSERT also revokes its column grants.
		if _, e := admin.Exec(ctx, "REVOKE INSERT ON "+nfeRestoreTables+" FROM "+role+"; "+nfeRestoreAppend+role); e != nil {
			t.Fatal("restore restricted column grants")
		}
		var denied *pgconn.PgError
		if !errors.As(err, &denied) || denied.Code != "42501" {
			t.Fatalf("database did not deny direct %s", to)
		}
		nfeRestoreHistory(t, ctx, pool, p, id, from, rev)
		journalRevoke(t, admin, login, "NFE")
		nfeRestoreClosed(t, ctx, pool, p)
	}
	check(reserved, "RESERVED", "SIGNING", 1)
	check(stale, "SIGNED", "SENDING", 3)
}

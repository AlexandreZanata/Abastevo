package database

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// ErrUnsafeOrgRole rejects runtime logins with RLS ownership or privileged roles.
var ErrUnsafeOrgRole = errors.New("database: unsafe organization runtime role")

var ErrInvalidOrgTx = errors.New("database: missing organization transaction")

// OrgDBTX borrows ordinary scoped query access without transaction lifecycle.
type OrgDBTX interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func ValidateOrgDBTX(ctx context.Context, queries OrgDBTX, scope kernel.OrgScope) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if queries == nil {
		return ErrInvalidOrgTx
	}
	value := reflect.ValueOf(queries)
	switch value.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.Chan, reflect.Map, reflect.Slice:
		if value.IsNil() {
			return ErrInvalidOrgTx
		}
	}
	if err := requireSafeOrgRole(ctx, queries); err != nil {
		return err
	}
	var installed, level string
	if err := queries.QueryRow(ctx, `SELECT COALESCE(current_setting('anpfuel.org_id',true),''),current_setting('transaction_isolation')`).Scan(&installed, &level); err != nil {
		return fmt.Errorf("database: check installed organization scope: %w", err)
	}
	if level != "read committed" {
		return ErrInvalidOrgTx
	}
	if installed != scope.OrgID().String() {
		return kernel.ErrInvalidOrgScope
	}
	return nil
}

// WithOrgTx executes private repository work in one transaction, with scope
// limited to that transaction. The caller resolves current authority first.
// Runtime logins must own no RLS tables and have no privileged role memberships.
// The callback uses tx for all database work and propagates failures to roll back.
// The level is pinned to READ COMMITTED whatever the session default: the
// last-owner and overlap guards serialize on the root lock and re-read current
// rows, which a REPEATABLE READ snapshot would not see (write skew).
func WithOrgTx(ctx context.Context, pool *pgxpool.Pool, scope kernel.OrgScope, work func(pgx.Tx) error) error {
	if err := scope.Validate(); err != nil {
		return err
	}
	if state, ok := recoveries.Load(pool); ok {
		release, admitted := state.(*recovery).enter(scope.OrgID())
		if !admitted {
			return errRecovering
		}
		if release != nil {
			defer release()
		}
	}
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		// One round trip: the scope lasts only for this transaction, and a
		// refused role rolls it back before any work runs.
		var setup pgx.Batch
		setup.Queue(unsafeOrgRoleSQL)
		setup.Queue(`SELECT pg_catalog.set_config('anpfuel.org_id', $1, true),pg_catalog.set_config('anpfuel.account_context','',true)`, scope.OrgID().String())
		results := tx.SendBatch(ctx, &setup)
		roleErr := safeOrgRole(results.QueryRow())
		if roleErr != nil {
			_ = results.Close()
			return roleErr
		}
		_, err := results.Exec()
		if err = errors.Join(err, results.Close()); err != nil {
			return fmt.Errorf("database: set organization scope: %w", err)
		}
		return work(tx)
	})
}

// ValidateOrgTx checks a caller-owned composition transaction without changing
// its scope or lifecycle. Explicit-Tx repositories cannot bypass the role guard.
func ValidateOrgTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope) error {
	return ValidateOrgDBTX(ctx, tx, scope)
}

// unsafeOrgRoleSQL finds owned tables through the ownership dependencies, which
// are indexed by role, instead of asking about every relation of the catalog.
// Only the bootstrap superuser has no such rows, and rolsuper refuses it.
const unsafeOrgRoleSQL = `
	SELECT current_user <> session_user OR EXISTS (
		SELECT 1 FROM pg_catalog.pg_roles r
		WHERE pg_catalog.pg_has_role(session_user, r.oid, 'MEMBER')
		AND (r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR EXISTS (
			SELECT 1 FROM pg_catalog.pg_shdepend d
			JOIN pg_catalog.pg_class c ON c.oid = d.objid
			WHERE d.refclassid = 'pg_catalog.pg_authid'::pg_catalog.regclass AND d.refobjid = r.oid
			AND d.classid = 'pg_catalog.pg_class'::pg_catalog.regclass AND d.deptype = 'o'
			AND d.dbid = (SELECT b.oid FROM pg_catalog.pg_database b WHERE b.datname = pg_catalog.current_database())
			AND c.relrowsecurity
		))
	)`

func requireSafeOrgRole(ctx context.Context, tx OrgDBTX) error {
	return safeOrgRole(tx.QueryRow(ctx, unsafeOrgRoleSQL))
}

func safeOrgRole(row pgx.Row) error {
	var unsafe bool
	if err := row.Scan(&unsafe); err != nil {
		return fmt.Errorf("database: check organization runtime role: %w", err)
	}
	if unsafe {
		return ErrUnsafeOrgRole
	}
	return nil
}

// WithOrgBootstrapTx admits a source-owned opaque-locator bootstrap before its
// organization is known. It installs no private scope. The resolver must set
// and validate the actual scope before invoking any private repository.
func WithOrgBootstrapTx(ctx context.Context, pool *pgxpool.Pool, work func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		if e := requireSafeOrgRole(ctx, tx); e != nil {
			return e
		}
		if _, e := tx.Exec(ctx, `SELECT set_config('anpfuel.org_id','',true),set_config('anpfuel.invitation_locator','',true),set_config('anpfuel.account_context','',true)`); e != nil {
			return e
		}
		return work(tx)
	})
}

//go:build integration

package adapters_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"testing"
	"time"

	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

// B-BR-FIS-039. Each operator uses its own temporary non-owner login. The
// grants flow from the serving role to the operator, never in reverse.
func nfeOperatorStore(t *testing.T, x splitFixture) fiscal.Store {
	t.Helper()
	ctx := t.Context()
	server := x.f.Runtime.Config().ConnConfig.User
	var entropy [32]byte
	rand.Read(entropy[:])
	login, password := "nfe_operator_"+hex.EncodeToString(entropy[:8]), hex.EncodeToString(entropy[8:])
	role := pgx.Identifier{login}.Sanitize()
	if _, err := x.f.Admin.Exec(ctx, "CREATE ROLE "+role+
		" LOGIN INHERIT NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD '"+password+"'"); err != nil {
		t.Fatal("create isolated NF-e operator")
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := x.f.Admin.Exec(cleanup, "DROP OWNED BY "+role+"; DROP ROLE "+role); err != nil {
			t.Error("remove isolated NF-e operator")
		}
	})
	const tables = `public.org_fiscal_nfe_issuers,public.org_fiscal_nfe_series,public.org_fiscal_nfe_jobs,public.org_fiscal_nfe_steps`
	if _, err := x.f.Admin.Exec(ctx, "GRANT "+pgx.Identifier{server}.Sanitize()+" TO "+role+
		"; GRANT SELECT,INSERT ON "+tables+" TO "+role+"; ALTER ROLE "+role+" SET lock_timeout='8s'"); err != nil {
		t.Fatal("grant append-only NF-e custody")
	}
	journalPermit(t, x.f.Admin, login, "NFE", "", "", "")
	const relations = ` FROM unnest(string_to_array($2::text, ',')::regclass[]) AS t(rel)`
	for _, name := range []string{x.f.RuntimeRole, server} {
		var isolated bool
		err := x.f.Admin.QueryRow(ctx, `SELECT bool_and(
			NOT has_table_privilege($1::name,rel,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
			AND NOT has_any_column_privilege($1::name,rel,'SELECT,INSERT,UPDATE,REFERENCES'))`+relations, name, tables).Scan(&isolated)
		if err != nil || !isolated {
			t.Fatal("runtime role can access the private NF-e journal")
		}
	}
	pool := x.f.ScriptRuntimePool(t, login, password, 3)
	var ordinary bool
	err := database.WithOrgTx(ctx, pool, x.scope, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT current_user=session_user AND current_user=$1::name
			AND NOT has_table_privilege('public.org_fiscal_dps_jobs','SELECT,INSERT')
			AND bool_and(row_security_active(rel) AND has_table_privilege(rel,'SELECT')
				AND has_table_privilege(rel,'INSERT') AND NOT has_table_privilege(rel,'UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER'))`+relations, login, tables).Scan(&ordinary)
	})
	if err != nil || !ordinary {
		t.Fatal("NF-e operator must use RLS and append-only permissions")
	}
	authority, _ := previewAuthority(x)
	catalog, err := audit.NewCatalog(fiscal.NFeDefinitions())
	if err != nil {
		t.Fatal("NF-e reservation audit catalog")
	}
	return fiscal.Store{Pool: pool, BetaWrites: true, Authority: authority, Audit: auditpg.NewStore(pool, catalog)}
}

// Use the disposable database owner only to age immutable events. Operator
// connections must never have UPDATE permission, including on expired leases.
func ageNFe(t *testing.T, x splitFixture, id string) {
	t.Helper()
	tag, err := x.f.Admin.Exec(t.Context(), `UPDATE org_fiscal_nfe_steps SET recorded_at=recorded_at-interval '10 minutes'
		WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), id)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatal("age disposable NF-e journal")
	}
}

func nfeJournalCounts(t *testing.T, x splitFixture, want [5]int) {
	t.Helper()
	var got [5]int
	err := x.f.Admin.QueryRow(t.Context(), `SELECT
		(SELECT count(*) FROM org_fiscal_nfe_issuers WHERE org_id=$1),
		(SELECT count(*) FROM org_fiscal_nfe_series WHERE org_id=$1),
		(SELECT count(*) FROM org_fiscal_nfe_jobs WHERE org_id=$1),
		(SELECT count(*) FROM org_fiscal_nfe_steps WHERE org_id=$1),
		(SELECT count(*) FROM org_audit_events WHERE org_id=$1 AND action='fiscal.nfe.reserved')`,
		x.scope.OrgID().String()).Scan(&got[0], &got[1], &got[2], &got[3], &got[4])
	if err != nil || got != want {
		t.Fatalf("NF-e issuer, series, job, step, audit counts %v, expected %v", got, want)
	}
}

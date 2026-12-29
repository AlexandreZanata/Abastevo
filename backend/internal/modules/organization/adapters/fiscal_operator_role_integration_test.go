//go:build integration

package adapters_test

import (
	"context"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgtest"
	"github.com/jackc/pgx/v5"
)

// B-BR-FIS-240. The script of the runbook prepares an ordinary login with a
// permit that ends, and refuses a restored copy.
func TestFiscalOperatorRoleScript(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	f := orgtest.New(t)
	ctx := t.Context()
	raw, err := os.ReadFile("../../../../../infra/db/fiscal-operator-synthetic.sql")
	if err != nil {
		t.Fatal(err)
	}
	script := strings.Replace(string(raw), `\set ON_ERROR_STOP on`, "", 1)
	server := f.Runtime.Config().ConnConfig.User
	login, secret := "fiscal_operator_"+strings.ToLower(rand.Text()), rand.Text()
	name := pgx.Identifier{login}.Sanitize()
	if _, err := f.Admin.Exec(ctx, "CREATE ROLE "+name+" LOGIN INHERIT PASSWORD '"+secret+"'"); err != nil {
		t.Fatal("create operator login")
	}
	t.Cleanup(func() {
		end, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := f.Admin.Exec(end, "DROP OWNED BY "+name+"; DROP ROLE "+name); err != nil {
			t.Error("remove operator login")
		}
	})
	apply := func(login, hours, synthetic string) error {
		conn, err := f.Admin.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Release()
		_, err = conn.Exec(ctx, strings.NewReplacer(`:'operator_login'`, "'"+login+"'", `:'runtime_role'`, "'"+server+"'",
			`:'permit_hours'`, "'"+hours+"'", `:'synthetic'`, "'"+synthetic+"'").Replace(script))
		if err != nil {
			_, _ = conn.Exec(ctx, "ROLLBACK")
		}
		return err
	}
	for name, bad := range map[string][3]string{
		"unconfirmed": {login, "8", "yes"}, "no limit": {login, "0", "confirmed"}, "too long": {login, "25", "confirmed"},
		"serving login": {server, "8", "confirmed"}, "unknown login": {login + "x", "8", "confirmed"},
	} {
		if apply(bad[0], bad[1], bad[2]) == nil {
			t.Error("script accepted", name)
		}
	}
	for range 2 {
		if err := apply(login, "8", "confirmed"); err != nil {
			t.Fatal("provision operator", err)
		}
	}
	operator := f.ScriptRuntimePool(t, login, secret, 2)
	var ordinary bool
	if err := operator.QueryRow(ctx, `SELECT (SELECT count(*)=2 AND bool_and(access_mode='PRIMARY' AND expires_at<clock_timestamp()+interval '8 hours')
	 FROM fiscal_journal_permits) AND NOT has_table_privilege('fiscal_journal_permits','INSERT,UPDATE,DELETE,TRUNCATE')
	 AND has_table_privilege('org_fiscal_documents','INSERT') AND NOT has_table_privilege('org_fiscal_documents','UPDATE,DELETE,TRUNCATE')
	 AND has_table_privilege('org_fiscal_document_states','SELECT') AND NOT has_table_privilege('org_fiscal_document_states','INSERT,UPDATE,DELETE,TRUNCATE')
	 AND bool_and(row_security_active(c.oid) AND has_table_privilege(c.oid,'SELECT') AND has_table_privilege(c.oid,'INSERT')
	  AND NOT has_table_privilege(c.oid,'UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER'))
	 FROM pg_class c WHERE c.relkind='r' AND (c.relname LIKE 'org\_fiscal\_nfe\_%' OR c.relname LIKE 'org\_fiscal\_dps\_%')`).Scan(&ordinary); err != nil || !ordinary {
		t.Fatal("operator login needs append-only journals and a permit that it cannot renew", err)
	}
	var isolated bool
	if err := f.Admin.QueryRow(ctx, `SELECT NOT has_table_privilege($1::name,'org_fiscal_nfe_steps','SELECT,INSERT')
	 AND NOT has_table_privilege($1::name,'fiscal_journal_permits','SELECT')`, server).Scan(&isolated); err != nil || !isolated {
		t.Fatal("the serving login received operator rights", err)
	}
	// A recovery permit of any login marks a restored copy.
	if _, err := f.Admin.Exec(ctx, `UPDATE fiscal_journal_permits SET access_mode='RECOVERY',org_id=gen_random_uuid(),
	 operation_id=gen_random_uuid(),member_id=gen_random_uuid() WHERE login_name=$1 AND family='DPS'`, login); err != nil {
		t.Fatal(err)
	}
	if apply(login, "8", "confirmed") == nil {
		t.Fatal("a restored copy received a primary permit")
	}
}

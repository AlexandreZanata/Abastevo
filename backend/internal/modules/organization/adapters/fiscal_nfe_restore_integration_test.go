//go:build integration && fiscalrestore

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/roles"
	fiscal "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/dpsvault"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// B-BR-FIS-039. Explicit opt-in only, with two isolated local PostGIS
// containers. The destination must be disposable and empty. Use a new
// operator, session and connection pool, retaining only the synthetic key.
func TestFiscalNFeJournalRestore(t *testing.T) {
	sourceID, targetID := os.Getenv("NFE_SOURCE_CONTAINER"), os.Getenv("NFE_RESTORE_CONTAINER")
	dsn := os.Getenv("NFE_RESTORE_DATABASE_URL")
	ids := regexp.MustCompile(`^[a-f0-9]{64}$`)
	if !ids.MatchString(sourceID) || !ids.MatchString(targetID) || sourceID == targetID || dsn == "" {
		t.Fatal("two distinct local container IDs and a disposable restore URL required")
	}
	target, err := pgxpool.ParseConfig(dsn)
	if err != nil || target.ConnConfig.Host != "127.0.0.1" || target.ConnConfig.User != "postgres" ||
		target.ConnConfig.Database != "nfj_restored" || len(target.ConnConfig.Fallbacks) != 0 {
		t.Fatal("isolated IPv4 restore database required")
	}
	x := expenseSplitFixture(t)
	source := x.f.Admin.Config().ConnConfig
	if source.Host != "127.0.0.1" || source.Port == target.ConnConfig.Port || source.User != "postgres" ||
		!regexp.MustCompile(`^emp_isolation_[0-9a-f]{16}$`).MatchString(source.Database) {
		t.Fatal("isolated orgtest database required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	admin, err := pgxpool.NewWithConfig(ctx, target)
	if err != nil {
		t.Fatal("opening restore database")
	}
	t.Cleanup(admin.Close)
	nfeClone := checkNFeRestoreTarget(t, ctx, x.f.Admin, admin, sourceID, targetID)

	in := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, _, p, key := nfeWorkers(t, x)
	c := nfeApproval(t, x, in, 42)
	id, org := c.a.OperationID, p.Scope.OrgID().String()
	nfeReserve(t, w, p, c)
	nfeProgress(t, w, p, id, dispatch.Signed)
	interrupted, stop := context.WithCancel(ctx)
	defer stop()
	sends, queries := 0, 0
	w.Submit = func(_ context.Context, body []byte) ([]byte, error) {
		sends++
		if !bytes.Equal(body, c.batch()) {
			t.Fatal("unexpected batch")
		}
		stop()
		return nil, context.Canceled
	}
	if _, err = w.Advance(interrupted, p, id); err == nil || sends != 1 {
		t.Fatal("missing interrupted intent")
	}
	nfeProgress(t, w, p, id, dispatch.Sending)
	ageNFe(t, x, id)
	nfeClone()
	restored := nfeRestoreOperator(t, ctx, admin, dsn)
	catalog, err := audit.NewCatalog(fiscal.NFeDefinitions())
	if err != nil {
		t.Fatal("operator catalog")
	}
	vault, err := dpsvault.NewGoods(1, map[uint32][]byte{1: key})
	if err != nil {
		t.Fatal("restore key")
	}
	r := fiscal.NFeWorker{Store: fiscal.Store{Pool: restored, Audit: auditpg.NewStore(restored, catalog), Authority: w.Store.Authority},
		Vault: vault, Authorize: nfePermit, Policy: nfeTestPolicy{}, Lookup: func(_ context.Context, k, d string) ([]byte, [32]byte, error) {
			queries++
			if k != c.key || d != c.ref {
				t.Fatal("original reference lost")
			}
			return nfeTestSOAP(k, d, true), nfeTestPeer, nil
		}}
	// The restored operator has neither signing nor submission ability.
	verify := func(pool *pgxpool.Pool, stage string) []byte {
		var sealed []byte
		var ok bool
		e := database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT j.source_box || s.evidence_box,
  (SELECT count(*)=1 FROM org_fiscal_nfe_steps WHERE stage='SENDING')
  AND (SELECT stage=$2 FROM org_fiscal_nfe_steps ORDER BY revision DESC LIMIT 1)
  AND (SELECT count(*)=1 FROM org_fiscal_nfe_jobs)
  AND (SELECT count(*)=1 FROM org_fiscal_nfe_series)
  AND (SELECT count(*)=1 FROM org_fiscal_nfe_issuers)
  AND (SELECT count(*)=1 FROM org_audit_events WHERE action='fiscal.nfe.reserved')
  AND (SELECT count(*)=2 AND sum(revenue)=2561 FROM org_fiscal_entries)
  AND (SELECT count(*)=1 FROM org_fiscal_drafts)
  AND NOT EXISTS (SELECT FROM org_fiscal_cash)
  FROM org_fiscal_nfe_jobs j JOIN org_fiscal_nfe_steps s USING(org_id,operation_id)
  WHERE j.operation_id=$1 AND s.stage='SIGNED'`, id, stage).Scan(&sealed, &ok)
		})
		if e != nil || !ok || len(sealed) == 0 {
			t.Fatal("unexpected restored journal, audit or ledger")
		}
		return sealed
	}
	original := verify(w.Store.Pool, "SENDING")
	if !bytes.Equal(original, verify(restored, "SENDING")) {
		t.Fatal("ciphertext drift")
	}
	progress := nfeProgress(t, r, p, id, dispatch.Matched)
	if progress.Checks != 1 || progress.Revision != 6 || nfeProgress(t, r, p, id, dispatch.Matched) != progress ||
		sends != 1 || queries != 1 || !bytes.Equal(original, verify(restored, "MATCHED")) ||
		!bytes.Equal(original, verify(w.Store.Pool, "SENDING")) {
		t.Fatal("repeated or missing work after recovery")
	}
	var box []byte
	if err = admin.QueryRow(ctx, `SELECT evidence_box FROM org_fiscal_nfe_steps WHERE org_id=$1 AND operation_id=$2 AND stage='MATCHED'`, org, id).Scan(&box); err != nil {
		t.Fatal("no recovered receipt")
	}
	receipt, err := vault.Open(org, id, "MATCHED", box)
	if err != nil || !bytes.Contains(receipt, c.processed()) {
		t.Fatal("wrong assembled document")
	}
	t.Log("Restored frozen bytes on independent cluster. Source SENDING, destination MATCHED. One lookup, zero resubmissions, one sale and one reservation.")
}

func checkNFeRestoreTarget(t *testing.T, ctx context.Context, source, target *pgxpool.Pool, srcID, dstID string) func() {
	t.Helper()
	config := t.TempDir()
	docker := func(container string, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "docker", append([]string{"exec", "-i", container}, args...)...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "DOCKER_HOST=unix:///var/run/docker.sock", "DOCKER_CONFIG=" + config}
		cmd.WaitDelay = 5 * time.Second
		return cmd
	}
	instance := func(pool *pgxpool.Pool, id string) string {
		db := pool.Config().ConnConfig.Database
		const query = `SELECT system_identifier::text FROM pg_catalog.pg_control_system()`
		var value string
		if err := pool.QueryRow(ctx, query).Scan(&value); err != nil || value == "" {
			t.Fatal("cannot verify cluster")
		}
		out, err := docker(id, "psql", "-XAtw", "-U", "postgres", "-d", db, "-c", query).Output()
		if err != nil || strings.TrimSpace(string(out)) != value {
			t.Fatal("database and container do not match")
		}
		return value
	}
	if instance(source, srcID) == instance(target, dstID) {
		t.Fatal("distinct clusters required")
	}
	return func() {
		var empty bool
		if err := target.QueryRow(ctx, `SELECT NOT EXISTS (
 SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
 WHERE n.nspname !~ '^pg_' AND n.nspname<>'information_schema'
 AND c.relkind IN ('r','p','f','m','S','v') AND NOT EXISTS(
 SELECT FROM pg_depend d WHERE d.classid='pg_class'::regclass AND d.objid=c.oid AND d.deptype='e'))`).Scan(&empty); err != nil || !empty {
			t.Fatal("refusing a nonempty restore database")
		}
		start := time.Now()
		// Match the transient table exclusions in infra/scripts/backup.sh.
		dump, err := docker(srcID, "pg_dump", "-U", "postgres", "-Fc", "--no-owner", "--no-acl",
			"--exclude-table-data=public.account_export_chunks", "--exclude-table-data=public.identity_challenges",
			"--exclude-table-data=public.identity_rate_windows", "--exclude-table-data=public.account_email_codes",
			"--exclude-table-data=public.helpdesk_web_codes", source.Config().ConnConfig.Database).Output()
		defer clear(dump)
		if err != nil || !bytes.HasPrefix(dump, []byte("PGDMP")) {
			t.Fatal("synthetic backup failed")
		}
		elapsed := time.Since(start)
		start = time.Now()
		restore := docker(dstID, "pg_restore", "-U", "postgres", "--no-owner", "--no-acl", "--exit-on-error", "--single-transaction", "-d", "nfj_restored")
		restore.Stdin = bytes.NewReader(dump)
		if restore.Run() != nil {
			t.Fatal("transactional restore failed")
		}
		t.Logf("NF-e synthetic backup: %d bytes in %s, restore in %s", len(dump), elapsed.Round(time.Millisecond), time.Since(start).Round(time.Millisecond))
	}
}

func nfeRestoreOperator(t *testing.T, ctx context.Context, admin *pgxpool.Pool, dsn string) *pgxpool.Pool {
	t.Helper()
	var entropy [32]byte
	rand.Read(entropy[:])
	login, secret := "nfe_restore_"+hex.EncodeToString(entropy[:8]), hex.EncodeToString(entropy[8:])
	role := pgx.Identifier{login}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE ROLE "+role+" LOGIN NOINHERIT NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOREPLICATION PASSWORD '"+secret+"'"); err != nil {
		t.Fatal("isolated restore role")
	}
	// Cleanup runs after the operator pool closes, before the admin closes.
	conn, err := admin.Acquire(ctx)
	if err != nil {
		t.Fatal("cannot reserve cleanup connection")
	}
	t.Cleanup(func() {
		defer conn.Release()
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		if _, err := conn.Exec(cleanup, "DROP OWNED BY "+role+"; DROP ROLE "+role); err != nil {
			t.Error("remove restore operator")
		}
	})
	if ok, err := migrate.GrantRuntime(ctx, dsn, roles.RuntimeGrants, login); err != nil || !ok {
		t.Fatal("restore runtime grants")
	}
	const tables = "public.org_fiscal_nfe_issuers,public.org_fiscal_nfe_series,public.org_fiscal_nfe_jobs,public.org_fiscal_nfe_steps"
	var excluded bool
	err = admin.QueryRow(ctx, `SELECT bool_and(NOT has_table_privilege($1::name,rel,'SELECT,INSERT,UPDATE,DELETE') AND NOT has_any_column_privilege($1::name,rel,'SELECT,INSERT,UPDATE'))
 FROM unnest(string_to_array($2::text, ',')::regclass[]) AS t(rel)`, login, tables).Scan(&excluded)
	if err != nil || !excluded {
		t.Fatal("restore exposed restricted relations")
	}
	if _, err = admin.Exec(ctx, "GRANT SELECT, INSERT ON "+tables+" TO "+role); err != nil {
		t.Fatal("grant private journal")
	}
	cfg := admin.Config()
	cfg.ConnConfig.User, cfg.ConnConfig.Password = login, secret
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal("restored operator pool")
	}
	t.Cleanup(pool.Close)
	var isolated bool
	err = pool.QueryRow(ctx, `SELECT bool_and(row_security_active(rel)) AND NOT EXISTS(SELECT FROM org_fiscal_nfe_jobs)
 FROM unnest(string_to_array($1::text, ',')::regclass[]) AS t(rel)`, tables).Scan(&isolated)
	if err != nil || !isolated {
		t.Fatal("restored journal requires scoped access")
	}
	return pool
}

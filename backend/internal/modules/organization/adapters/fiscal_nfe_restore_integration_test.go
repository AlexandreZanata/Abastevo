//go:build integration && fiscalrestore

package adapters_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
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
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/nfe/testdata/verifygoods"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/goods"
	auditpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/adapters"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// B-BR-FIS-039, B-BR-FIS-041 and B-BR-FIS-042. Explicit opt-in with two isolated local PostGIS
// containers. The destination must be disposable and empty. Use a new
// operator, session and connection pool, retaining only the synthetic key.
func TestFiscalNFeJournalRestore(t *testing.T) { fiscalNFeJournalRestore(t, "55") }

// The same scenario must hold for a consumer invoice (B-BR-FIS-210).
func TestFiscalNFCeJournalRestore(t *testing.T) { fiscalNFeJournalRestore(t, "65") }

func fiscalNFeJournalRestore(t *testing.T, model string) {
	t.Helper()
	if os.Getenv("NFE_XSD_ZIP") == "" || os.Getenv("NFE_JAVA_VERIFY") != "1" {
		t.Fatal("explicit NFE_XSD_ZIP and NFE_JAVA_VERIFY=1 required")
	}
	invoiceSchema, batchSchema := verifygoods.Schema(t), verifygoods.BatchSchema(t)
	x := expenseSplitFixture(t)
	ctx, admin, dsn, targetID, nfeClone := fiscalRestoreLab(t, x)

	in := goodsRequest(t, x, model)
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	w, observer, p, key := nfeWorkers(t, x)
	c := nfeUnsignedApproval(t, x, in, 42)
	id, org := c.a.OperationID, p.Scope.OrgID().String()
	leaf := bytes.Clone(w.LeafDER)
	signs := 0
	var sale goods.Snapshot
	w.Sign = func(ctx context.Context, s goods.Snapshot, raw []byte) ([]byte, error) {
		signs++
		if signs != 1 || s.AccessKey() != c.key || !bytes.Equal(raw, c.unsigned) {
			t.Fatal("signature input drift or duplicate")
		}
		nfeProgress(t, observer, p, id, dispatch.Signing)
		signed, e := nfeTestSign(ctx, s, raw)
		if e != nil {
			t.Fatal("synthetic signing failed")
		}
		ref, e := nfeTestVerify(s, signed, leaf)
		if e != nil {
			t.Fatal("invalid synthetic signature")
		}
		sale, c.signed, c.ref = s, bytes.Clone(signed), ref
		return signed, nil
	}
	nfeReserve(t, w, p, c)
	nfeProgress(t, w, p, id, dispatch.Signed)
	w.Sign = nil
	submit, lookup, pin, verifyWire := nfeLoopback(t, c)
	var transmitted []byte
	interrupted, stop := context.WithCancel(ctx)
	defer stop()
	sends, queries := 0, 0
	w.Submit = func(work context.Context, body []byte) ([]byte, error) {
		sends++
		if !bytes.Equal(body, c.batch()) {
			t.Fatal("unexpected batch")
		}
		transmitted = bytes.Clone(body)
		if raw, e := submit(work, body); e == nil || len(raw) != 0 {
			t.Fatal("expected lost reply")
		}
		stop()
		return nil, context.Canceled
	}
	if _, err := w.Advance(interrupted, p, id); err == nil || sends != 1 {
		t.Fatal("missing interrupted intent")
	}
	nfeProgress(t, w, p, id, dispatch.Sending)
	ageNFe(t, x, id)
	stale, reserved := nfeBeforeSnapshot(t, x, w, observer, p, c)
	nfeClone()
	nfeSendAfterSnapshot(t, ctx, x, w, observer, p, stale)
	for _, worker := range []fiscal.NFeWorker{w, observer} {
		journalRevoke(t, x.f.Admin, worker.Store.Pool.Config().ConnConfig.User, "NFE")
	}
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
		Vault: vault, Authorize: nfePermit, Policy: nfeTestPolicy{peer: pin}, Lookup: func(work context.Context, k, d string) ([]byte, [32]byte, error) {
			queries++
			if k != c.key || d != c.ref {
				t.Fatal("original reference lost")
			}
			return lookup(work, k, d)
		}}
	// Try the stale jobs with a deliberately misconfigured copy. The positive
	// recovery path still has neither a signing nor a submission callback.
	nfeStaleRecovery(t, ctx, admin, r, p, leaf, stale, reserved)
	login := restored.Config().ConnConfig.User
	// Both temporary permits were revoked by nfeStaleRecovery. Only the
	// administrator script may admit the original lost-response inquiry.
	fiscalRecoveryAdmission(t, ctx, x.f.Admin, admin, targetID, login, "NFE", org, id, p.Member, stale.a.OperationID)
	nfeRestoreHistory(t, ctx, restored, p, id, "SENDING", 4)
	verify := func(pool *pgxpool.Pool, stage string) []byte {
		var sealed []byte
		var ok bool
		read := func(q database.OrgDBTX) error {
			return q.QueryRow(ctx, `SELECT j.source_box || s.evidence_box,
  (SELECT count(*)=1 FROM org_fiscal_nfe_steps WHERE org_id=$3 AND operation_id=$1 AND stage='SENDING')
  AND (SELECT stage=$2 FROM org_fiscal_nfe_steps WHERE org_id=$3 AND operation_id=$1 ORDER BY revision DESC LIMIT 1)
  AND (SELECT count(*)=1 FROM org_fiscal_nfe_jobs WHERE org_id=$3 AND operation_id=$1)
  AND (SELECT count(*)=1 FROM org_fiscal_nfe_series WHERE org_id=$3)
  AND (SELECT count(*)=1 FROM org_fiscal_nfe_issuers WHERE org_id=$3)
  AND (SELECT count(*)=3 FROM org_audit_events WHERE org_id=$3 AND action='fiscal.nfe.reserved')
  AND (SELECT count(*)=6 AND sum(revenue)=7683 FROM org_fiscal_entries WHERE org_id=$3)
  AND (SELECT count(*)=3 AND count(DISTINCT sale_id)=3 FROM org_fiscal_drafts WHERE org_id=$3)
  AND NOT EXISTS (SELECT FROM org_fiscal_cash WHERE org_id=$3)
  FROM org_fiscal_nfe_jobs j JOIN org_fiscal_nfe_steps s USING(org_id,operation_id)
  WHERE j.org_id=$3 AND j.operation_id=$1 AND s.stage='SIGNED'`, id, stage, org).Scan(&sealed, &ok)
		}
		var e error
		if pool == x.f.Admin {
			e = read(pool) // Frozen source. Never reopen either operator.
		} else {
			e = database.WithOrgTx(ctx, pool, p.Scope, func(tx pgx.Tx) error { return read(tx) })
		}
		if e != nil || !ok || len(sealed) == 0 {
			t.Fatal("unexpected restored journal, audit or ledger")
		}
		return sealed
	}
	original := verify(x.f.Admin, "SENDING")
	if !bytes.Equal(original, verify(restored, "SENDING")) {
		t.Fatal("ciphertext drift")
	}
	progress := nfeProgress(t, r, p, id, dispatch.Matched)
	if progress.Checks != 1 || progress.Revision != 6 || nfeProgress(t, r, p, id, dispatch.Matched) != progress ||
		signs != 1 || sends != 1 || queries != 1 || !bytes.Equal(original, verify(restored, "MATCHED")) ||
		!bytes.Equal(original, verify(x.f.Admin, "SENDING")) {
		t.Fatal("repeated or missing work after recovery")
	}
	wire := verifyWire()
	nfeRestoreHistory(t, ctx, restored, p, id, "MATCHED", 6)
	nfeRestoreCounts(t, ctx, admin, org, stale.a.OperationID, reserved.a.OperationID, 10)
	nfeJournalCounts(t, x, [5]int{1, 1, 3, 9, 3})
	var signedBox, matchedBox []byte
	if err = database.WithOrgTx(ctx, restored, p.Scope, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT s.evidence_box,m.evidence_box
  FROM org_fiscal_nfe_steps s JOIN org_fiscal_nfe_steps m USING(org_id,operation_id)
  WHERE s.org_id=$1 AND s.operation_id=$2 AND s.stage='SIGNED' AND m.stage='MATCHED'`, org, id).Scan(&signedBox, &matchedBox)
	}); err != nil {
		t.Fatal("missing restored evidence")
	}
	journalRevoke(t, admin, login, "NFE")
	nfeRestoreClosed(t, ctx, restored, p)
	signed, err := vault.ForModel(model).Open(org, id, "SIGNED", signedBox)
	if err != nil || !bytes.Equal(signed, c.signed) {
		t.Fatal("original changed during recovery")
	}
	if d, e := nfeTestVerify(sale, signed, leaf); e != nil || d != c.ref {
		t.Fatal("restored signature mismatch")
	}
	receipt, err := vault.ForModel(model).Open(org, id, "MATCHED", matchedBox)
	soap := nfeTestSOAP(c.key, c.ref, true)
	const header = 1 + 32 + 4
	if err != nil || len(receipt) <= header+len(soap) || receipt[0] != 1 || !bytes.Equal(receipt[1:33], pin[:]) ||
		int(binary.BigEndian.Uint32(receipt[33:header])) != len(soap) || !bytes.Equal(receipt[header:header+len(soap)], soap) {
		t.Fatal("wrong receipt version, transport or SOAP bytes")
	}
	proc := receipt[header+len(soap):]
	if !bytes.Equal(proc, c.processed()) || !bytes.Contains(proc, signed) || !bytes.Contains(transmitted, signed) || !bytes.Contains(wire, transmitted) {
		t.Fatal("wrong assembled document")
	}
	// No database transaction or private key material is handed to the external validators.
	checkRestored55(t, invoiceSchema, batchSchema, leaf, signed, transmitted, proc)
	verifygoods.Java(t, leaf, wire, true, "--soap-batch")
	t.Logf("Restored signed=%d batch=%d request=%d soap=%d processed=%d bytes. First sale: one signing, one complete mTLS submission, one inquiry, zero resubmissions. Source SENDING, destination MATCHED. Second sale sent only on source after backup. Destination SIGNED and RESERVED jobs quarantined.", len(signed), len(transmitted), len(wire), len(soap), len(proc))
}

// fiscalRestoreLab opens the empty destination of one drill. It accepts two
// distinct loopback clusters only.
func fiscalRestoreLab(t *testing.T, x splitFixture) (context.Context, *pgxpool.Pool, string, string, func()) {
	t.Helper()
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
	source := x.f.Admin.Config().ConnConfig
	if source.Host != "127.0.0.1" || source.Port == target.ConnConfig.Port || source.User != "postgres" ||
		!regexp.MustCompile(`^emp_isolation_[0-9a-f]{16}$`).MatchString(source.Database) {
		t.Fatal("isolated orgtest database required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	t.Cleanup(cancel)
	admin, err := pgxpool.NewWithConfig(ctx, target)
	if err != nil {
		t.Fatal("opening restore database")
	}
	t.Cleanup(admin.Close)
	return ctx, admin, dsn, targetID, checkNFeRestoreTarget(t, ctx, x.f.Admin, admin, sourceID, targetID)
}

func checkRestored55(t *testing.T, invoiceSchema, batchSchema string, leaf, signed, batch, proc []byte) {
	t.Helper()
	verifygoods.CheckSchema(t, invoiceSchema, string(signed), 0)
	verifygoods.CheckSchema(t, batchSchema, string(batch), 0)
	verifygoods.CheckSchema(t, batchSchema, string(proc), 0)
	verifygoods.Java(t, leaf, signed, true)
	verifygoods.Java(t, leaf, proc, true, "--nfe-proc")
	for _, tc := range []struct {
		name, from, to string
		schemaExit     int
	}{
		{"signed-total", "<vNF>25.61", "<vNF>25.62", 0},
		{"protocol-status", "<cStat>100", "<cStat>204", 0},
		{"protocol-length", "<nProt>151260000000001", "<nProt>1", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if bytes.Count(proc, []byte(tc.from)) != 1 {
				t.Fatal("missing mutation target")
			}
			changed := bytes.Replace(proc, []byte(tc.from), []byte(tc.to), 1)
			verifygoods.CheckSchema(t, batchSchema, string(changed), tc.schemaExit)
			verifygoods.Java(t, leaf, changed, false, "--nfe-proc")
		})
	}
	t.Run("changed-signature", func(t *testing.T) {
		raw := bytes.Clone(signed)
		tag := []byte("<SignatureValue>")
		pos := bytes.Index(raw, tag)
		if pos < 0 {
			t.Fatal("missing signature")
		}
		i := pos + len(tag)
		if raw[i] == 'A' {
			raw[i] = 'B'
		} else {
			raw[i] = 'A'
		}
		verifygoods.CheckSchema(t, invoiceSchema, string(raw), 0)
		verifygoods.Java(t, leaf, raw, false)
	})
	t.Run("changed-pin", func(t *testing.T) {
		wrong := bytes.Clone(leaf)
		wrong[len(wrong)-1] ^= 1
		verifygoods.Java(t, wrong, signed, false)
	})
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
			"--exclude-table-data=public.fiscal_journal_permits",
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

const nfeRestoreTables = "public.org_fiscal_nfe_issuers,public.org_fiscal_nfe_series,public.org_fiscal_nfe_jobs,public.org_fiscal_nfe_steps"
const nfeRestoreAppend = "GRANT INSERT(org_id,operation_id,revision,actor_membership_id,stage,checks,prior_revision,prior_stage,prior_checks,evidence_box) ON public.org_fiscal_nfe_steps TO "

func nfeRestoreOperator(t *testing.T, ctx context.Context, admin *pgxpool.Pool, dsn string) *pgxpool.Pool {
	t.Helper()
	var empty bool
	if err := admin.QueryRow(ctx, `SELECT NOT EXISTS(SELECT FROM public.fiscal_journal_permits)`).Scan(&empty); err != nil || !empty {
		t.Fatal("backup restored an issuance permit")
	}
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
	if change, err := migrate.GrantRuntime(ctx, dsn, roles.RuntimeGrants, roles.ServedGrants, login); err != nil || !change.Applied {
		t.Fatal("restore runtime grants")
	}
	var excluded bool
	err = admin.QueryRow(ctx, `SELECT bool_and(NOT has_table_privilege($1::name,rel,'SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') AND NOT has_any_column_privilege($1::name,rel,'SELECT,INSERT,UPDATE,REFERENCES'))
 FROM unnest(string_to_array($2::text, ',')::regclass[]) AS t(rel)`, login, nfeRestoreTables+",public.fiscal_journal_permits").Scan(&excluded)
	if err != nil || !excluded {
		t.Fatal("restore exposed restricted relations")
	}
	if _, err = admin.Exec(ctx, "GRANT SELECT ON "+nfeRestoreTables+",public.fiscal_journal_permits TO "+role+"; "+nfeRestoreAppend+role); err != nil {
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
 AND current_user=session_user AND current_user=$2::name AND NOT EXISTS(SELECT FROM pg_auth_members WHERE member=current_user::regrole)
 FROM unnest(string_to_array($1::text, ',')::regclass[]) AS t(rel)`, nfeRestoreTables, login).Scan(&isolated)
	if err != nil || !isolated {
		t.Fatal("restored journal requires scoped access")
	}
	return pool
}

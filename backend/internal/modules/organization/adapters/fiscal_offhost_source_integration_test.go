//go:build integration

package adapters_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/domain/dispatch"
	"github.com/jackc/pgx/v5/pgxpool"
)

// What each party of the drill keeps by itself. The key files never share a
// directory with the backup; scripts/fiscal-restore-drill.py moves them.
type (
	// drillVault stands for the reviewed Secret of the journal keys.
	drillVault struct {
		NFe []byte `json:"nfe"`
		DPS []byte `json:"dps"`
	}
	drillClient struct {
		ID  string             `json:"id"`
		Org string             `json:"org"`
		Key ed25519.PrivateKey `json:"key"`
	}
	// drillIntegration is what an integration remembers on its own machine.
	drillIntegration struct {
		Kept    drillClient    `json:"kept"`
		Revoked drillClient    `json:"revoked"`
		Before  map[string]any `json:"before"`
		After   map[string]any `json:"after"`
	}
	drillManifest struct {
		Database string            `json:"database"`
		Tables   map[string]string `json:"tables"`
	}
)

func drillWrite(t *testing.T, name string, value any) {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(os.Getenv("FISCAL_DRILL_DIR"), name)
	if err = os.WriteFile(path+".part", raw, 0o600); err == nil {
		err = os.Rename(path+".part", path)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// drillTables digests every row of every table that a backup carries. The
// transient tables arrive empty, so they are listed as empty on both sides.
func drillTables(t *testing.T, ctx context.Context, pool *pgxpool.Pool, transient []string) map[string]string {
	t.Helper()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err = conn.Exec(ctx, "SET TimeZone='UTC'; SET bytea_output='hex'; SET DateStyle='ISO'"); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(ctx, "RESET ALL") }()
	var names []string
	if err = conn.QueryRow(ctx, `SELECT array_agg(c.relname::text ORDER BY c.relname) FROM pg_class c
		WHERE c.relnamespace='public'::regnamespace AND c.relkind='r' AND NOT c.relname=ANY($1::text[])
		AND NOT EXISTS(SELECT FROM pg_depend d WHERE d.classid='pg_class'::regclass AND d.objid=c.oid AND d.deptype='e')`, transient).Scan(&names); err != nil || len(names) < 100 {
		t.Fatal("list tables", len(names), err)
	}
	out := make(map[string]string, len(names))
	for _, name := range names {
		var digest string
		if err = conn.QueryRow(ctx, fmt.Sprintf(`SELECT count(*)::text||':'||encode(sha256(convert_to(coalesce(string_agg(v,E'\n' ORDER BY v),''),'UTF8')),'hex')
			FROM (SELECT r::text AS v FROM public.%q r) s`, name)).Scan(&digest); err != nil {
			t.Fatal(name, err)
		}
		out[name] = digest
	}
	return out
}

// testOffHostSource fills both journals and the signed ledger through the
// product, waits while the script takes the backup, and then keeps working,
// as a real server does until it is lost.
func (x splitFixture) testOffHostSource(t *testing.T) {
	t.Helper()
	dir := os.Getenv("FISCAL_DRILL_DIR")
	if dir == "" {
		t.Fatal("scripts/fiscal-restore-drill.py starts this test")
	}
	ctx := t.Context()
	kept, revoked := x.integration(t, "ledger.read", "ledger.write"), x.integration(t, "ledger.read")
	before := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 4100}
	after := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "kind": "SERVICE", "amount_centavos": 5200}
	kept.check(t, kept.sign(t, "entries/post", before, 0), 200, "", 1)

	goodsIn := goodsRequest(t, x, "55")
	goodsDeclaration(t, x, 0, "94033000", "Mesa & suporte")
	nfeWorker, _, p, nfeKey := nfeWorkers(t, x)
	command := nfeApproval(t, x, goodsIn, 42)
	nfeReserve(t, nfeWorker, p, command)
	nfeProgress(t, nfeWorker, p, command.a.OperationID, dispatch.Signed)

	serviceIn := previewInputAt(t, x, goodsIn["legal_entity_id"].(string), goodsIn["establishment_id"].(string))
	dpsWorker, dp, dpsKey := syntheticDPSWorker(t, x)
	approval, in := dpsApproval(t, x, serviceIn, dpsWorker.LeafDER)
	if replay, err := dpsWorker.Reserve(ctx, dp, approval, in); err != nil || replay {
		t.Fatal("reserve the service document", err)
	}
	dpsProgress(t, dpsWorker, dp, approval.OperationID, dispatch.Signed)

	var transient []string
	if json.Unmarshal([]byte(os.Getenv("FISCAL_DRILL_TRANSIENT")), &transient) != nil || len(transient) == 0 {
		t.Fatal("the transient tables of the backup are required")
	}
	drillWrite(t, "vault.json", drillVault{NFe: nfeKey, DPS: dpsKey})
	drillWrite(t, "manifest.json", drillManifest{Database: x.f.Admin.Config().ConnConfig.Database, Tables: drillTables(t, ctx, x.f.Admin, transient)})
	drillWrite(t, "ready", true)
	for deadline := time.Now().Add(3 * time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(filepath.Join(dir, "copied")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no backup was taken")
		}
	}

	kept.check(t, kept.sign(t, "entries/post", after, 0), 200, "", 2)
	x.revoke(t, revoked)
	revoked.check(t, revoked.sign(t, "operations/read", map[string]any{"operation_id": before["operation_id"]}, 0), 401, "UNAUTHORIZED", 0)
	var last float64
	if err := x.f.Admin.QueryRow(ctx, `SELECT extract(epoch FROM max(recorded_at))::float8 FROM org_audit_events`).Scan(&last); err != nil {
		t.Fatal(err)
	}
	drillWrite(t, "last-write", last)
	drillWrite(t, "integration.json", drillIntegration{Kept: drillClient{kept.id, kept.org, kept.key},
		Revoked: drillClient{revoked.id, revoked.org, revoked.key}, Before: before, After: after})
}

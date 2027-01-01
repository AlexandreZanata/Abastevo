//go:build integration

package migrate

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Seed two interrupted sends under the old schema, in a separate company
// so the original workspace upgrade fixture retains its exact balances.
// Opaque placeholders exercise storage constraints only. No keys or XML.
func seedFiscalJournalUpgrade(t *testing.T, ctx context.Context, conn *pgx.Conn, org, member string) {
	t.Helper()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	run := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	const entity = "00000000-0000-4000-8000-000000000201"
	const site = "00000000-0000-4000-8000-000000000202"
	const purchase = "00000000-0000-4000-8000-000000000203"
	const sale = "00000000-0000-4000-8000-000000000204"
	const service = "00000000-0000-4000-8000-000000000205"
	const goodsDraft = "00000000-0000-4000-8000-000000000206"
	const serviceDraft = "00000000-0000-4000-8000-000000000207"
	const nfe = "00000000-0000-4000-8000-000000000208"
	const dps = "00000000-0000-4000-8000-000000000209"
	run("SELECT set_config('anpfuel.org_id',$1,true)", org)
	run(`INSERT INTO organizations(org_id,has_snapshot,display_name,time_zone,kind_tags,state,suspension_reason)
		VALUES ($1,true,'Synthetic journal upgrade','UTC','{OTHER}','PENDING_SETUP','')`, org)
	run(`INSERT INTO org_employee_identities(org_id,id,state) VALUES ($1,$2,'ACTIVE')`, org, member)
	run(`INSERT INTO org_memberships(org_id,id,employee_id,access_model,state,account_id)
		VALUES ($1,$2,$2,'EXISTING_ACCOUNT','INVITED',$2)`, org, member)
	run(`INSERT INTO org_legal_entities(org_id,id,kind,legal_name,identifier,state)
		VALUES ($1,$2,'COMPANY','Synthetic journal upgrade','ZZTEST00','DECLARED')`, org, entity)
	run(`INSERT INTO org_establishments(org_id,id,legal_entity_id,cnpj,municipality_code)
		VALUES ($1,$2,$3,'ZZTEST00000101','5107925')`, org, site, entity)
	for _, id := range []string{purchase, sale, service, goodsDraft, serviceDraft, nfe, dps} {
		run(`INSERT INTO org_audit_events(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
			VALUES ($1,$2,$3,'fiscal.ledger','fiscal',$2,repeat('a',64))`, org, id, member)
	}
	run(`INSERT INTO org_fiscal_entries(org_id,actor_membership_id,operation_id,sku,unit,sequence_no,kind,
		quantity_before,value_before,quantity_after,value_after,revenue,cost,expense,adjustment,recorded_at,reporting_day,reporting_zone)
		VALUES ($1,$2,$3,'PART','UN',1,'PURCHASE',0,0,1000,500,0,0,0,0,'2026-12-22T11:00Z','2026-12-22','UTC'),
			($1,$2,$4,'PART','UN',2,'SALE',1000,500,0,0,750,500,0,0,'2026-12-22T11:01Z','2026-12-22','UTC'),
			($1,$2,$5,'','',1,'SERVICE',0,0,0,0,900,0,0,0,'2026-12-22T11:02Z','2026-12-22','UTC')`, org, member, purchase, sale, service)
	run(`INSERT INTO org_fiscal_drafts(org_id,actor_membership_id,operation_id,sale_id,model,recorded_at,reporting_day,reporting_zone)
		VALUES ($1,$2,$3,$4,'55','2026-12-22T11:03Z','2026-12-22','UTC'),
			($1,$2,$5,$6,'NFSE','2026-12-22T11:04Z','2026-12-22','UTC')`, org, member, goodsDraft, sale, serviceDraft, service)
	run(`INSERT INTO org_fiscal_dps_series(org_id,space_key,establishment_id,series,first_no)
		VALUES ($1,repeat('d',64),$2,1,8)`, org, site)
	run(`INSERT INTO org_fiscal_dps_jobs(org_id,operation_id,draft_id,actor_membership_id,space_key,dps_no,source_box)
		VALUES ($1,$2,$3,$4,repeat('d',64),8,decode(repeat('a1',36),'hex'))`, org, dps, serviceDraft, member)
	run(`INSERT INTO org_fiscal_nfe_issuers(org_id,issuer_key,establishment_id,first_lot)
		VALUES ($1,repeat('e',64),$2,42)`, org, site)
	run(`INSERT INTO org_fiscal_nfe_series(org_id,issuer_key,series,first_no)
		VALUES ($1,repeat('e',64),1,7)`, org)
	run(`INSERT INTO org_fiscal_nfe_jobs(org_id,operation_id,draft_id,actor_membership_id,issuer_key,series,nfe_no,lot_no,source_box)
		VALUES ($1,$2,$3,$4,repeat('e',64),1,7,42,decode(repeat('b2',36),'hex'))`, org, nfe, goodsDraft, member)
	for table, op := range map[string]string{"org_fiscal_dps_steps": dps, "org_fiscal_nfe_steps": nfe} {
		run("INSERT INTO "+pgx.Identifier{table}.Sanitize()+`(org_id,operation_id,actor_membership_id,
			revision,stage,checks,prior_revision,prior_stage,prior_checks,evidence_box)
			VALUES ($1,$2,$3,1,'RESERVED',0,NULL,NULL,NULL,NULL),
				($1,$2,$3,2,'SIGNING',0,1,'RESERVED',0,NULL),
				($1,$2,$3,3,'SIGNED',0,2,'SIGNING',0,decode(repeat('cc',36),'hex')),
				($1,$2,$3,4,'SENDING',0,3,'SIGNED',0,NULL)`, org, op, member)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

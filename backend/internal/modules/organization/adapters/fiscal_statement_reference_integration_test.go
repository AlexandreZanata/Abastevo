//go:build integration

package adapters_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"testing"
)

// These fixtures reproduce the digest and receipt formats used before
// B-BR-FIS-284. No clear reference crosses the storage boundary.
func legacyBankDigest(x splitFixture, reference string) string {
	h := sha256.Sum256([]byte("fiscal.statement.v1:" + x.scope.OrgID().String() + ":" + reference))
	return hex.EncodeToString(h[:])
}

func legacyBankAudit(t *testing.T, x splitFixture, id, target, action string, value any) {
	t.Helper()
	org := x.scope.OrgID().String()
	raw, err := json.Marshal([]any{1, org, x.owner.member, action, value})
	if err != nil {
		t.Fatal("legacy binding")
	}
	h := sha256.Sum256(raw)
	_, err = x.f.Admin.Exec(t.Context(), `INSERT INTO org_audit_events
	(org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
	VALUES($1,$2,$3,$4,'fiscal.cash',$5,$6)`, org, id, x.owner.account, action, target, hex.EncodeToString(h[:]))
	if err != nil {
		t.Fatal("could not seed legacy receipt")
	}
}

func legacyBankPayment(t *testing.T, x splitFixture, reference string) statementBody {
	t.Helper()
	entry := statementEntry(t, x, "SERVICE", 1000)
	id := onboardingID(t)
	digest := legacyBankDigest(x, reference)
	legacyBankAudit(t, x, id, id, "fiscal.cash.recorded", []any{entry, "", "SETTLE", "PIX", "", 1000, 1, digest})
	_, err := x.f.Admin.Exec(t.Context(), `INSERT INTO org_fiscal_cash
	(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,method,direction,amount_centavos,reference_digest,recorded_at,reporting_day,reporting_zone)
	SELECT org_id,$2,operation_id,$4,1,'SETTLE','PIX','IN',1000,$5,statement_timestamp(),(statement_timestamp() AT TIME ZONE reporting_zone)::date,reporting_zone
	FROM org_fiscal_entries WHERE org_id=$1 AND operation_id=$3`, x.scope.OrgID().String(), id, entry, x.owner.member, digest)
	if err != nil {
		t.Fatal("could not seed legacy payment")
	}
	return statementBody{"entry_id": entry, "original_id": id, "revision": 2, "reference": reference, "amount_centavos": 1000, "direction": "IN"}
}

// An old payment holds its reference across the key change. A reversal
// frees it and the next use keeps the sequence but stores a keyed digest.
func TestFiscalStatementReferenceUpgrade(t *testing.T) {
	x := expenseSplitFixture(t)
	const ref = "SYNTHETIC-2841"
	line := legacyBankPayment(t, x, ref)
	original := statementBody{"schema_version": 1, "operation_id": line["original_id"], "entry_id": line["entry_id"], "kind": "SETTLE", "amount_centavos": 1000, "revision": 1, "method": "PIX", "reference": ref}
	before := statementSnapshot(t, x)
	if x.call(t, x.owner, fiscalCashRecord, original, 200, "", "")["replayed"] != true {
		t.Fatal("old receipt lost")
	}
	x.call(t, x.owner, fiscalCashRecord, statementWith(original, "reference", "SYNTHETIC-OTHER"), 409, "OPERATION_ID_REUSED", "")
	if before != statementSnapshot(t, x) {
		t.Fatal("legacy replay changed the journal")
	}
	right := statementEntry(t, x, "SERVICE", 1000)
	fresh := maps.Clone(original)
	fresh["operation_id"], fresh["entry_id"] = onboardingID(t), right
	x.call(t, x.owner, fiscalCashRecord, fresh, 409, "BANK_REFERENCE_IN_USE", "")
	match := fiscalCommand(t, statementWith(line, "kind", "MATCH"))
	x.call(t, x.owner, fiscalCashRecord, match, 200, "", "")
	x.fiscalCash(t, 200, "", fiscalBody{"entry_id": line["entry_id"], "original_id": line["original_id"], "kind": "REVERSE", "revision": 3})
	x.call(t, x.owner, fiscalCashRecord, fresh, 200, "", "")
	var keyed bool
	err := x.f.Admin.QueryRow(t.Context(), `SELECT reference_use=2 AND reference_digest<>$3 AND length(reference_digest)=64
	FROM org_fiscal_cash WHERE org_id=$1 AND operation_id=$2`, x.scope.OrgID().String(), fresh["operation_id"], legacyBankDigest(x, ref)).Scan(&keyed)
	if err != nil || !keyed {
		t.Fatal("new payment reused a legacy digest or lost the reference sequence")
	}
	if x.call(t, x.owner, fiscalCashRecord, fresh, 200, "", "")["replayed"] != true {
		t.Fatal("new receipt lost")
	}
	statementSnapshot(t, x)
}

func TestFiscalStatementReferenceVersions(t *testing.T) {
	x := expenseSplitFixture(t)
	old := legacyBankPayment(t, x, "SYNTHETIC-2842")
	current := statementFlow(t, x, statementEntry(t, x, "SERVICE", 1200), "SETTLE", "IN", "SYNTHETIC-2843", 1200, 1)
	review := x.call(t, x.owner, fiscalCashCompare, statementReview(current, old), 200, "", "")
	checkStatementPrivacy(t, review)
	for i, line := range []statementBody{current, old} {
		item := review["items"].([]any)[i].(statementBody)
		if item["status"] != "READY" || item["event"].(statementBody)["operation_id"] != line["original_id"] {
			t.Fatal("wrong reference match", i)
		}
	}
	batch := statementBatch(t, current, old)
	statementReceipt(t, x, x.owner, batch, false)
	statementReceipt(t, x, x.owner, batch, true)
	changed := statementWith(batch, "lines", []statementBody{old, current})
	x.call(t, x.owner, fiscalCashReconcile, changed, 409, "OPERATION_ID_REUSED", "")
	statementSnapshot(t, x)
}

func TestFiscalStatementLegacyBatchReceipt(t *testing.T) {
	x := expenseSplitFixture(t)
	const ref = "SYNTHETIC-2844"
	line := legacyBankPayment(t, x, ref)
	batch := statementBatch(t, line)
	id := batch["operation_id"].(string)
	child := onboardingID(t)
	org := x.scope.OrgID().String()
	binding := []any{line["entry_id"], line["original_id"], 2, 1000, "IN", legacyBankDigest(x, ref)}
	legacyBankAudit(t, x, id, id, "fiscal.cash.reconciled", [][]any{binding})
	legacyBankAudit(t, x, child, id, "fiscal.cash.recorded", []any{"fiscal.statement.match.v1", org, x.owner.member, id, 0, binding, 2})
	_, err := x.f.Admin.Exec(t.Context(), `INSERT INTO org_fiscal_cash
	(org_id,operation_id,entry_id,actor_membership_id,source_revision,kind,original_id,method,direction,amount_centavos,reference_digest,recorded_at,reporting_day,reporting_zone)
	SELECT org_id,$2,entry_id,actor_membership_id,2,'MATCH',operation_id,method,direction,amount_centavos,'',statement_timestamp(),(statement_timestamp() AT TIME ZONE reporting_zone)::date,reporting_zone
	FROM org_fiscal_cash WHERE org_id=$1 AND operation_id=$3`, org, child, line["original_id"])
	if err != nil {
		t.Fatal("could not seed legacy matched payment")
	}
	before := statementSnapshot(t, x)
	statementReceipt(t, x, x.owner, batch, true)
	changed := statementWith(batch, "lines", []statementBody{statementWith(line, "reference", "SYNTHETIC-OTHER")})
	x.call(t, x.owner, fiscalCashReconcile, changed, 409, "OPERATION_ID_REUSED", "")
	if before != statementSnapshot(t, x) {
		t.Fatal("old match was repeated")
	}
}

//go:build integration

package adapters_test

import (
	"context"
	"testing"
	"time"

	trackingapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
)

func TestFieldGPSLeaseAndRevokedBufferedPoint(t *testing.T) {
	x := trackingFixture(t)
	d := x.syncFixtureState
	x.inForce(t)
	org := x.scope.OrgID().String()
	record := func(version int, approved bool) {
		tx, e := x.f.Admin.Begin(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if _, e = tx.Exec(t.Context(), "SELECT set_config('anpfuel.org_id',$1,true)", org); e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec(t.Context(), `INSERT INTO org_field_gps_decisions(org_id,revision,policy_revision,approval_ref,expires_at)
 VALUES ($1,$2,1,$3,CASE WHEN $4::boolean THEN clock_timestamp()+interval '1 hour' END)`, org, version, onboardingID(t), approved); e != nil {
			t.Fatal(e)
		}
		if e = tx.Commit(t.Context()); e != nil {
			t.Fatal(e)
		}
	}
	lease := func(want bool) {
		v, e := contextStore(x.legalFixtureState).ReadAccountContext(t.Context(), x.actor, x.scope, x.member)
		if e != nil || (v.FieldGPSUntil != "") != want {
			t.Fatalf("expected lease %t: %v", want, e)
		}
		if want {
			at, e := time.Parse(time.RFC3339, v.FieldGPSUntil)
			if e != nil || time.Until(at) <= 0 || time.Until(at) > 5*time.Minute {
				t.Fatal("invalid lease")
			}
		}
	}
	lease(false)
	beforeGrant := exactNow(t, x.legalFixtureState)
	record(1, true)
	lease(true)
	// A later approval cannot authorize a session opened before issuance.
	early := x.driverOp(t, d, trackingapp.StartOperationType, onboardingID(t), beforeGrant, "PRECISE", nil)
	ack, e := x.process(t, d, early)
	x.rejected(t, early, ack, e, "FORBIDDEN")

	// Use the database clock. Provisioning may take longer than a second.
	start := int(exactNow(t, x.legalFixtureState).Sub(x.at(0))/time.Second) + 1
	session := onboardingID(t)
	x.startTracking(t, d, session, start, "PRECISE", 2)
	first := x.batchOp(t, d, session, 1, []int{start + 1, start + 2}, nil)
	ack, e = x.process(t, d, first)
	x.accepted(t, first, ack, e, 1, trackingCounts{segments: 1})
	record(2, false)
	lease(false)
	x.replays(t, d, first, ack)
	pending := x.batchOp(t, d, session, 2, []int{start + 3, start + 4}, nil)
	ack, e = x.process(t, d, pending)
	x.rejected(t, pending, ack, e, "FORBIDDEN")
	record(3, true)
	lease(true)
	x.policy(t, "OFF", nil)
	lease(false)
}

func TestFieldGPSDecisionsRequireExternalGrantAndSerialize(t *testing.T) {
	t.Setenv("ANPFUEL_TEST_RUNTIME_GRANTS", "script")
	x := trackingFixture(t)
	x.inForce(t)
	org := x.scope.OrgID().String()
	const insert = `INSERT INTO org_field_gps_decisions(org_id,revision,policy_revision,approval_ref,expires_at)
 VALUES($1,1,1,$2,clock_timestamp()+interval '30 minutes')`
	if supplierAdminExec(t, x.f.Runtime, org, insert, org, onboardingID(t)) == nil {
		t.Fatal("API may not self-authorize field tracking")
	}
	completed := make(chan error, 2)
	for range 2 {
		ref := onboardingID(t)
		go func() { completed <- supplierAdminExec(t, x.f.Admin, org, insert, org, ref) }()
	}
	a, b := <-completed, <-completed
	if (a == nil) == (b == nil) {
		t.Fatal("expected one decision", a, b)
	}
	if supplierAdminExec(t, x.f.Admin, org, "UPDATE org_field_gps_decisions SET expires_at=NULL WHERE org_id=$1", org) == nil {
		t.Fatal("mutable decision")
	}
	if supplierAdminExec(t, x.f.Admin, org, "DELETE FROM org_field_gps_decisions WHERE org_id=$1", org) == nil {
		t.Fatal("lost decision")
	}
}

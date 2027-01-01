//go:build integration

package adapters_test

import (
	"sync"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/checklist"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/incident"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// BR-CHECK-009: one report for each new issue, and only an explicit reference
// to the same open issue of the same vehicle can reuse a report.
func TestChecklistDamagesAreAtomicAndKnownDefectsDoNotMultiply(t *testing.T) {
	x := runFixture(t)
	d := x.syncFixtureState
	template := x.template(t, checklist.Departure, organizationTarget())
	org := x.scope.OrgID().String()
	makeRun := func(prior string, two bool) protocol.Operation {
		at := x.declaredNow(t)
		brakes := answer("NOT_OK", "Synthetic noise")
		if prior != "" {
			brakes["known_run_id"] = prior
		}
		tyre := answer("OK", nil)
		if two {
			tyre = answer("NOT_OK", nil)
		}
		return x.runOp(t, d, x.runPayload(template.TemplateID, 1, 1, at.Add(-time.Minute), "BLOCKING", answer("OK", nil), brakes, tyre), at, nil)
	}
	check := func(want int) {
		t.Helper()
		var got int
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_incident_reports WHERE org_id=$1 AND asset_id=$2 AND report_type='DAMAGE' AND NOT blocks_use`, org, x.vehicle.AssetID).Scan(&got); err != nil || got != want {
			t.Fatal("damage count", got, want, err)
		}
	}
	report := func(op protocol.Operation, position int) string {
		t.Helper()
		var id string
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT i.id::text FROM org_checklist_run_answers a JOIN org_incident_reports i ON(i.org_id,i.id)=(a.org_id,a.damage_id)
   WHERE a.org_id=$1 AND a.run_id=$2 AND a.position=$3 AND i.asset_id=$4 AND i.report_type='DAMAGE'`, org, runOf(op), position, x.vehicle.AssetID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	first := makeRun("", true)
	ack, err := x.process(t, d, first)
	x.runAccepted(t, first, ack, err, 3)
	check(2)
	id := report(first, 2)
	if id == report(first, 3) {
		t.Fatal("distinct issues share a damage")
	}
	known := makeRun(runOf(first), false)
	ack, err = x.process(t, d, known)
	x.runAccepted(t, known, ack, err, 3)
	if report(known, 2) != id {
		t.Fatal("reported a known issue twice")
	}
	check(2)
	for _, prior := range []string{onboardingID(t), x.foreignRun(t), "invalid"} {
		bad := makeRun(prior, false)
		ack, err = x.process(t, d, bad)
		x.runMalformed(t, "unknown reference", bad, ack, err)
	}
	check(2)
	manager := x.handlerFor(t, "FLEET_MANAGER", "ORG", "")
	if _, _, err := x.decide(manager, id, 1, incident.Dismiss, text("Synthetic correction"), "", onboardingID(t)); err != nil {
		t.Fatal("handling generated damage", err)
	}
	// A stale offline choice cannot hide a defect reported after dismissal.
	again := makeRun(runOf(known), false)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = x.trips.Process(t.Context(), d.source, again, protocol.DefaultLimits(), x.run)
		}()
	}
	wg.Wait()
	ack, err = x.process(t, d, again)
	x.runAccepted(t, again, ack, err, 3)
	if report(again, 2) == id {
		t.Fatal("linked a closed damage")
	}
	check(3)
	ack, err = x.process(t, d, known)
	x.runAccepted(t, known, ack, err, 3)
	if report(known, 2) != id {
		t.Fatal("replay changed the original link")
	}
	check(3)
	// Foreign-organization damage check: another organization sees zero of these damages.
	var foreignCount int
	if err := x.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM org_incident_reports WHERE org_id<>$1 AND id=$2`, org, id).Scan(&foreignCount); err != nil || foreignCount != 0 {
		t.Fatal("damage leaked to another organization", foreignCount, err)
	}
}

//go:build integration

package adapters_test

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/enterprisesuite"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// BR-FLEET-013, B-BR-EMP-684: reaching the expected end of how an asset is held
// tells once who manages the fleet, and changes neither the asset nor its history.
func TestReachedExpectedEndIsToldOnceAndChangesNothing(t *testing.T) {
	x, router, owner := budgetHTTP(t)
	fx := x.deviceFixtureState
	person := func(role string) matrixPerson {
		p := matrixNewPerson(t, fx, router)
		matrixAssign(t, fx, p, role, "ORG", "ACTIVE")
		return p
	}
	manager, finance := person("FLEET_MANAGER"), person("FINANCE")
	org := fx.scope.OrgID().String()
	base := "/v1/orgs/" + org
	lessor := onboardingID(t)
	matrixCall(t, fx, router, owner, base+"/fleet/suppliers/create", map[string]any{"schema_version": 1, "operation_id": lessor, "kinds": []string{"LESSOR"}, "name": "Locadora Sul", "document": "", "contact": ""}, 201, "", "", nil)
	text := func(query string, args ...any) string {
		t.Helper()
		var out string
		if err := x.f.Admin.QueryRow(t.Context(), query, args...).Scan(&out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	zone, err := time.LoadLocation(text(`SELECT time_zone FROM organizations WHERE org_id=$1`, org))
	if err != nil {
		t.Fatal(err)
	}
	day := time.Now().In(zone).AddDate(0, 0, 10)
	end := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, zone)
	tenures, last := base+"/fleet/assets/"+x.vehicle.AssetID+"/tenures", ""
	hold := func(kind, expected string) {
		t.Helper()
		body := map[string]any{"schema_version": 1, "operation_id": onboardingID(t), "expected_tenure_id": last, "kind": kind}
		if kind != "OWNED" {
			body["supplier_id"], body["expected_end"] = lessor, expected
		}
		last = matrixCall(t, fx, router, manager, tenures+"/change", body, 201, "", "", nil)["tenure_id"].(string)
	}
	hold("RENTED", end.Format(time.DateOnly))

	handlers, err := enterprisesuite.TenureEndHandlers(enterprisesuite.Options{Enabled: true, Pool: x.f.Runtime})
	if err != nil || len(handlers) != 1 {
		t.Fatal("tenure end handler", err)
	}
	run := func(at time.Time, change ...func(*intelpg.TenureEndTeller)) error {
		w := handlers[0].(intelpg.TenureEndTeller)
		w.Now = func() time.Time { return at }
		for _, c := range change {
			c(&w)
		}
		return w.Handle(t.Context(), jobs.Job{Kind: intelpg.TenureEndKind, Payload: json.RawMessage(`{"version":1}`)})
	}
	must := func(at time.Time) {
		t.Helper()
		if err := run(at); err != nil {
			t.Fatal(err)
		}
	}
	told := func(p matrixPerson) string {
		t.Helper()
		return text(`SELECT COALESCE(string_agg(r.params->>'count',',' ORDER BY r.created_at,r.id),'')
			FROM org_notification_notices n JOIN org_notification_requests r ON (r.org_id,r.id)=(n.org_id,n.request_id)
			WHERE r.kind='fleet.tenure.ended' AND n.membership_id=$1`, p.member)
	}
	facts := func() string {
		t.Helper()
		return text(`SELECT to_jsonb(a)::text||(SELECT string_agg(to_jsonb(s)::text,'' ORDER BY s.sequence) FROM org_asset_tenures s WHERE (s.org_id,s.asset_id)=(a.org_id,a.id))
			FROM org_assets a WHERE a.org_id=$1 AND a.id=$2`, org, x.vehicle.AssetID)
	}
	before := facts()

	must(end.Add(-time.Second))
	if got := told(owner); got != "" {
		t.Fatalf("told before the day of the company: %q", got)
	}
	// A notice that fails and a company with nobody to tell leave it for later.
	if err := run(end, func(w *intelpg.TenureEndTeller) { w.Notices = failingNotices{} }); err == nil {
		t.Fatal("a failed notice was hidden")
	}
	if err := run(end, func(w *intelpg.TenureEndTeller) { w.Roles = []string{"SYNTHETIC_NOBODY"} }); err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	for range 4 {
		wait.Go(func() { must(end) })
	}
	wait.Wait()
	must(end.AddDate(0, 0, 30))
	for name, c := range map[string]struct {
		who  matrixPerson
		want string
	}{"owner": {owner, "1"}, "fleet manager": {manager, "1"}, "finance": {finance, ""}} {
		if got := told(c.who); got != c.want {
			t.Errorf("%s was told %q, want %q", name, got, c.want)
		}
	}
	if got := text(`SELECT count(*)::text FROM org_audit_events WHERE org_id=$1 AND action='fleet.tenure.end_notified'`, org); got != "1" {
		t.Fatal("audit events", got)
	}
	if after := facts(); after != before {
		t.Fatal("reaching the day changed the asset or how it is held", before, after)
	}

	// A period that another one replaced is over; the new one is told at its own end.
	hold("LEASED", end.Format(time.DateOnly))
	hold("RENTED", end.AddDate(0, 0, 60).Format(time.DateOnly))
	must(end.AddDate(0, 0, 59))
	if got := told(owner); got != "1" {
		t.Fatalf("a replaced period was told: %q", got)
	}
	must(end.AddDate(0, 0, 60))
	if got := told(owner); got != "1,1" {
		t.Fatalf("the next period: %q", got)
	}
	if _, err := x.f.Admin.Exec(t.Context(), `DELETE FROM org_asset_tenure_alerts`); err == nil {
		t.Fatal("what was told can be erased")
	}
	// An asset that left the fleet ends nothing anymore.
	hold("RENTED", end.AddDate(0, 0, 90).Format(time.DateOnly))
	plantRow(t, x.f, `UPDATE org_assets SET state='DISPOSED',disposal_kind='RETURN_TO_HOLDER',disposed_at=clock_timestamp(),disposal_reason='Synthetic return' WHERE id=$1`, x.vehicle.AssetID)
	must(end.AddDate(0, 0, 90))
	if got := told(owner); got != "1,1" {
		t.Fatalf("a returned asset was told: %q", got)
	}
}

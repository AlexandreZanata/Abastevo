//go:build integration && nativefixture

package adapters_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/adapters/storage"
	mediapg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgmedia/adapters"
)

// planInBrowser connects the signed native test to the actual company panel.
// The synthetic manager's credentials never reach the device or the command
// line. Only the fixture server's certificate is trusted on loopback.
func planInBrowser(t *testing.T, x tripState, port int, der []byte, field, correction bool) (string, string, func(string)) {
	t.Helper()
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(cert.RawSubjectPublicKeyInfo)
	key, err := x.accounts.CreateKeyAccount(t.Context(), "synpanel"+onboardingID(t)[:8])
	if err != nil {
		t.Fatal(err)
	}
	auth, err := x.accounts.LoginWithKey(t.Context(), key.Key)
	if err != nil {
		t.Fatal(err)
	}
	employee, member := teamDriver(t, x.legalFixtureState, auth.Account.ID)
	matrixAssign(t, x.deviceFixtureState, matrixPerson{member: member, employee: employee, account: auth.Account.ID}, "OWNER", "ORG", "ACTIVE")
	org := x.scope.OrgID().String()
	scenario := os.Getenv("EMP_TRIP021_BROWSER")
	run := func(phase string) {
		t.Helper()
		in, err := json.Marshal(map[string]any{"phase": phase, "field": field, "correction": correction, "fueling": scenario == "fueling", "incident": scenario == "incident" || scenario == "fueling", "linked": scenario == "linked" || scenario == "incident" || scenario == "fueling", "port": port, "pin": base64.StdEncoding.EncodeToString(hash[:]),
			"org": org, "asset": x.vehicle.AssetID, "employee": x.person.employee, "key": key.Key})
		if err != nil {
			t.Fatal("could not prepare synthetic manager")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "python3", "../../../../../business-web/tests/native_mission.py")
		for _, name := range []string{"PATH", "HOME", "TMPDIR", "PLAYWRIGHT_BROWSERS_PATH", "LANG"} {
			if value, ok := os.LookupEnv(name); ok {
				cmd.Env = append(cmd.Env, name+"="+value)
			}
		}
		cmd.Stdin = bytes.NewReader(in)
		// The helper emits only fixed stage labels, never request or Playwright traces.
		cmd.Stdout = os.Stdout
		if err := cmd.Run(); err != nil {
			t.Fatal("company browser phase failed", phase, err)
		}
	}
	run("plan")
	get := func(title string) string {
		t.Helper()
		var id string
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT id::text FROM org_trip_missions
			WHERE org_id=$1 AND title=$2 AND asset_id=$3 AND assignee_membership_id=$4
			AND state='ASSIGNED' AND revision=3 AND created_by_membership_id=$5`,
			org, title, x.vehicle.AssetID, x.person.member, member).Scan(&id); err != nil {
			t.Fatal("browser mission not persisted as assigned", err)
		}
		return id
	}
	return get("Entrega Norte"), get("Coleta Sul"), run
}

// Never direct the synthetic document flow at a real storage endpoint.
func missionDocuments(t *testing.T, enabled bool) *mediapg.StorageConfig {
	t.Helper()
	if !enabled {
		return nil
	}
	required := func(name string) string {
		t.Helper()
		value := os.Getenv("ANPFUEL_TEST_STORAGE_" + name)
		if value == "" {
			t.Fatal("missing disposable storage configuration", name)
		}
		return value
	}
	endpoint := required("ENDPOINT")
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" || u.User != nil || u.RawQuery != "" || u.Path != "" {
		t.Fatal("a loopback disposable storage endpoint is required")
	}
	return &mediapg.StorageConfig{Endpoint: endpoint, Bucket: required("BUCKET"), Region: required("REGION"), AllowLoopback: true,
		Credentials: storage.Credentials{AccessKeyID: required("ACCESS_KEY_ID"), SecretAccessKey: required("SECRET_ACCESS_KEY")}}
}

// verifyMissionFuelings checks that the corrected purchase keeps the original
// fact, costs once and that the repeated entry ended without a cost.
func verifyMissionFuelings(t *testing.T, x tripState) {
	t.Helper()
	var history string
	var expenses int
	err := x.f.Admin.QueryRow(t.Context(), `SELECT string_agg(h.line,' ' ORDER BY h.paid),
	  (SELECT count(*) FROM org_expenses c WHERE c.org_id=$1 AND c.origin_kind='FUELING')
	 FROM (SELECT f.paid_centavos AS paid, f.quantity||'/'||f.paid_centavos||'='||string_agg(e.kind||':'||e.revision||':'||COALESCE(e.corrected_quantity||'/'||e.corrected_paid_centavos,'-'),',' ORDER BY e.sequence) AS line
	  FROM org_fuelings f JOIN org_fueling_review_entries e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
	  WHERE f.org_id=$1 AND f.author_membership_id=$2 AND f.asset_id=$3 GROUP BY f.id,f.quantity,f.paid_centavos) h`,
		x.scope.OrgID().String(), x.person.member, x.vehicle.AssetID).Scan(&history, &expenses)
	if err != nil {
		t.Fatal(err)
	}
	want := "50000/32450=SUBMIT:1:-,OPEN:1:-,RETURN:1:-,RESUBMIT:2:48000/31152,OPEN:2:48000/31152,APPROVE:2:48000/31152 " +
		"50000/34250=SUBMIT:1:-,CANCEL:1:-"
	if history != want || expenses != 2 {
		t.Fatalf("fueling history %q with %d cost rows", history, expenses)
	}
	t.Log("verified one corrected fueling cost and one cancelled entry")
}

func verifyMissionCosts(t *testing.T, x tripState, other string, correction, incident bool) {
	t.Helper()
	company, rev := 1250, 1
	if correction {
		company, rev = 1000, 2
		var history string
		err := x.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(string_agg(
			e.kind || ':' || e.revision || ':' || e.company_centavos, ',' ORDER BY e.sequence), '')
			FROM org_expenses c JOIN org_expense_review_entries e ON (e.org_id,e.expense_id)=(c.org_id,c.id)
			WHERE c.org_id=$1 AND c.author_membership_id=$2 AND c.origin_kind='DIRECT'
			 AND c.asset_id=$3 AND c.paid_centavos=1250 AND c.company_centavos=1250 AND e.paid_centavos=1250`,
			x.scope.OrgID().String(), x.person.member, x.vehicle.AssetID).Scan(&history)
		if err != nil || history != "OPEN:1:1250,RETURN:1:1250,RESUBMIT:2:1000,OPEN:2:1000,APPROVE:2:1000" {
			t.Fatal("incorrect toll revision, amount, or number of entries")
		}
	}
	var associations, origins, outside int
	errLinks := x.f.Admin.QueryRow(t.Context(), `SELECT count(*), count(DISTINCT e.origin_kind),
  (SELECT count(*) FROM org_trip_cost_links WHERE org_id=$4)
  FROM org_trip_cost_links l JOIN org_expenses e USING(org_id,operation_id)
  JOIN org_trips t ON(t.org_id,t.id,t.asset_id,t.author_membership_id)=(l.org_id,l.trip_id,e.asset_id,e.author_membership_id)
  WHERE e.org_id=$1 AND e.author_membership_id=$2 AND e.asset_id=$3 AND t.state='COMPLETED'`,
		x.scope.OrgID().String(), x.person.member, x.vehicle.AssetID, other).Scan(&associations, &origins, &outside)
	wantLinks := 0
	if os.Getenv("EMP_TRIP021_BROWSER") == "linked" || incident {
		wantLinks = 2
	}
	if errLinks != nil || associations != wantLinks || origins != wantLinks || outside != 0 {
		t.Fatal("trip associations do not match the explicit choice")
	}
	t.Logf("verified %d cost origins for the trip", origins)
	var run, fuel, expense, stored, linked, foreign int
	err := x.f.Admin.QueryRow(t.Context(), `SELECT
	  (SELECT COUNT(*) FROM org_checklist_runs r JOIN org_trip_checklist_links l ON (r.org_id,r.id)=(l.org_id,l.run_id)
	   WHERE r.org_id=$1 AND r.author_membership_id=$2 AND r.asset_id=$3 AND r.context='DEPARTURE' AND r.outcome='COMPLETED_OK'),
	  (SELECT COUNT(*) FROM org_fuelings f JOIN org_fueling_review_entries e ON (e.org_id,e.fueling_id)=(f.org_id,f.id)
	   WHERE f.org_id=$1 AND f.author_membership_id=$2 AND f.asset_id=$3 AND f.product='DIESEL_S10' AND f.paid_centavos=32450 AND f.quantity=50000 AND e.state='APPROVED'),
	  (SELECT COUNT(*) FROM org_expenses c JOIN org_expense_review_entries e ON (e.org_id,e.expense_id)=(c.org_id,c.id)
	   WHERE c.org_id=$1 AND c.author_membership_id=$2 AND c.asset_id=$3 AND c.origin_kind='DIRECT' AND e.category='TOLL' AND e.paid_centavos=1250 AND e.company_centavos=$5 AND e.revision=$6 AND e.state='APPROVED'),
	  (SELECT COUNT(*) FROM org_documents WHERE org_id=$1 AND created_by=$2 AND storage_state='STORED' AND storage_revision=3),
	  (SELECT COUNT(DISTINCT target_kind) FROM org_document_links WHERE org_id=$1 AND target_kind IN ('FUELING','EXPENSE','INCIDENT')),
	  (SELECT COUNT(*) FROM org_documents WHERE org_id=$4) + (SELECT COUNT(*) FROM org_expenses WHERE org_id=$4)
	  + (SELECT COUNT(*) FROM org_fuelings WHERE org_id=$4) + (SELECT COUNT(*) FROM org_checklist_runs WHERE org_id=$4) + (SELECT COUNT(*) FROM org_incident_reports WHERE org_id=$4)`,
		x.scope.OrgID().String(), x.person.member, x.vehicle.AssetID, other, company, rev).Scan(&run, &fuel, &expense, &stored, &linked, &foreign)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("field counts checklist=%d fuel=%d toll=%d stored=%d linked=%d foreign=%d", run, fuel, expense, stored, linked, foreign)
	documents := 2
	if incident {
		documents++
		var actions string
		err := x.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(string_agg(e.action,',' ORDER BY e.revision),'')
    FROM org_incident_reports r
    JOIN org_incident_report_transitions e ON(e.org_id,e.report_id)=(r.org_id,r.id)
    JOIN org_trips t ON (t.org_id,t.id,t.asset_id,t.author_membership_id)=(r.org_id,r.trip_id,r.asset_id,r.reporter_membership_id)
    JOIN org_document_links d ON(d.org_id,d.incident_report_id)=(r.org_id,r.id)
    WHERE r.org_id=$1 AND r.reporter_membership_id=$2 AND r.asset_id=$3 AND r.report_type='DAMAGE'
      AND NOT r.blocks_use AND r.state='RESOLVED' AND r.revision=3 AND d.target_kind='INCIDENT'`,
			x.scope.OrgID().String(), x.person.member, x.vehicle.AssetID).Scan(&actions)
		if err != nil || actions != "ACKNOWLEDGE,RESOLVE" {
			t.Fatal("incident, photo or review history differs from driver report")
		}
	}
	if run != 1 || fuel != 1 || expense != 1 || stored != documents || linked != documents || foreign != 0 {
		t.Fatal("field evidence differs from signed submissions")
	}
}

//go:build integration && nativefixture

package adapters_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"
)

// planInBrowser connects the signed native test to the actual company panel.
// The synthetic manager's credentials never reach the device or the command
// line. Only the fixture server's certificate is trusted on loopback.
func planInBrowser(t *testing.T, x tripState, port int, der []byte) (string, string, func(string)) {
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
	run := func(phase string) {
		t.Helper()
		in, err := json.Marshal(map[string]any{"phase": phase, "port": port, "pin": base64.StdEncoding.EncodeToString(hash[:]),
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

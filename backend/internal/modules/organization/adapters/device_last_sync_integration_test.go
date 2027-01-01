//go:build integration

package adapters_test

import (
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// BR-IDN-039. The manager reads when the last record of a phone arrived: empty
// before the first one, never the enrolment, and only of that phone.
func TestManagerReadsTheLastRecordOfEachDevice(t *testing.T) {
	x := heldCostHTTP(t)
	base := "/v1/orgs/" + x.scope.OrgID().String() + "/memberships/"
	last := func(member string) any {
		t.Helper()
		v := matrixCall(t, x.deviceFixtureState, x.router, x.owner, base+member+"/devices/list", map[string]any{}, 200, "", "", nil)
		devices := v["devices"].([]any)
		if len(devices) != 1 {
			t.Fatal("devices", devices)
		}
		return devices[0].(map[string]any)["last_sync_at"]
	}
	other := x.driver(t)
	if last(x.source.MembershipID) != nil || last(other.source.MembershipID) != nil {
		t.Fatal("a phone that sent nothing has a last sync")
	}
	for range 2 {
		if ack := x.signed.dispatch(t, x.directOp(t, x.syncFixtureState, x.declaredNow(t), nil), 200); ack.Result() != protocol.Accepted {
			t.Fatal("fixture operation", ack.Result(), ack.Code())
		}
		var at time.Time
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT max(claimed_at) FROM org_sync_operations WHERE org_id=$1 AND enrollment_id=$2`, x.scope.OrgID().String(), x.source.EnrollmentID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		raw, _ := last(x.source.MembershipID).(string)
		if got, err := time.Parse(time.RFC3339Nano, raw); err != nil || !got.Equal(at) {
			t.Fatal("last sync", raw, at)
		}
	}
	if last(other.source.MembershipID) != nil {
		t.Fatal("another phone received the sync")
	}
}

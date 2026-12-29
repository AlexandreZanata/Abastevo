package enterprisesuite

import (
	"testing"
	"time"

	identity "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgquota"
)

func TestTrackingSyncBudgetIsIsolatedAndBounded(t *testing.T) {
	ordinary, err := identity.DefaultQuotaPolicy().Lookup(identity.OperationWrite)
	if err != nil || ordinary.Limit != 200 || ordinary.Window != time.Hour {
		t.Fatal("ordinary write budget changed")
	}
	gps := trackingBudgetDefinition()
	if gps.Class == "org.sync" || gps.Device.Limit != 1500 || gps.Device.Window != time.Hour || gps.Account != gps.Device ||
		gps.Organization.Window != time.Hour || gps.Organization.Limit != 1000*gps.Device.Limit {
		t.Fatal("unexpected GPS delivery budget")
	}
	a := intakeAdmission{budget: &orgquota.IntakeBudget{}, tracking: &orgquota.IntakeBudget{}}
	key := app.OperationKey{Type: "gps.track.batch", Schema: 1}
	if a.forOperation(key) != a.tracking {
		t.Fatal("moving GPS reports share the ordinary command ceiling")
	}
	for _, other := range []app.OperationKey{{}, {Type: "gps.session.start", Schema: 1}, {Type: key.Type, Schema: 2}, {Type: "trip.start", Schema: 1}} {
		if a.forOperation(other) != a.budget {
			t.Fatal("non-GPS operations received the GPS budget")
		}
	}
}

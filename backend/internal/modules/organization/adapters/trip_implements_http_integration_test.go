//go:build integration

package adapters_test

import (
	"slices"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	fa "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgsync/protocol"
)

// BR-FLEET-033: a trip lists the equipment attached when it started, also
// after the equipment is detached, and nothing attached later.
func TestTripReadListsTheImplementsAttachedAtTheStart(t *testing.T) {
	x := heldCostHTTP(t)
	trips := tripFixtureOn(t, x.selfIntakeState)
	trips.attachmentGrants(t)
	d, fx := x.syncFixtureState, x.legalFixtureState
	implement := func() string {
		id, _ := lifecycleAssetIn(t, fx, trips.assets, trips.unit, fleet.Active)
		return id
	}
	attached := []string{implement(), implement()}
	slices.Sort(attached)
	for _, id := range attached {
		if _, _, err := attach(t, fx, trips.assets, fa.AttachmentCreateInput{ImplementID: id, PoweredAssetID: trips.vehicle.AssetID}); err != nil {
			t.Fatal("attach", err)
		}
	}
	waitDBClock(t, fx, exactNow(t, fx).Add(time.Millisecond))
	started := trips.declaredNow(t)
	after := started.Truncate(time.Microsecond).Add(time.Hour)
	if _, _, err := attach(t, fx, trips.assets, fa.AttachmentCreateInput{ImplementID: implement(), PoweredAssetID: trips.vehicle.AssetID, Start: &after}); err != nil {
		t.Fatal("attach after the start", err)
	}
	op := trips.startOp(t, d, started, nil)
	if ack := x.signed.dispatch(t, op, 200); ack.Result() != protocol.Accepted {
		t.Fatal("start", ack.Result(), ack.Code())
	}
	reader := matrixNewPerson(t, x.deviceFixtureState, x.router)
	matrixAssign(t, x.deviceFixtureState, reader, "SUPERVISOR", "ORG", "ACTIVE")
	document, err := openapi3.NewLoader().LoadFromFile("../../../../../contracts/openapi/v1.yaml")
	if err != nil {
		t.Fatal(err)
	}
	listed := func() []string {
		t.Helper()
		view := matrixCall(t, x.deviceFixtureState, x.router, reader, "/v1/orgs/"+x.scope.OrgID().String()+"/trips/"+tripOf(op)+"/read", map[string]any{}, 200, "", "", nil)
		if err := document.Components.Schemas["EnterpriseTripView"].Value.VisitJSON(view); err != nil {
			t.Fatal("the trip violates its contract", err)
		}
		out := []string{}
		ids, _ := view["implement_ids"].([]any)
		for _, id := range ids {
			out = append(out, id.(string))
		}
		return out
	}
	if got := listed(); !slices.Equal(got, attached) {
		t.Fatal("equipment at the start", got, attached)
	}
	page, err := trips.assets.ListAttachments(t.Context(), x.scope, fleetActor(fx), fx.member, attached[0], fa.PeriodFilter{Limit: 10})
	if err != nil || len(page.Attachments) != 1 {
		t.Fatal(err)
	}
	if err := detach(t, fx, trips.assets, fa.AttachmentDetachInput{AssetID: attached[0], AttachmentID: page.Attachments[0].ID, Reason: "Synthetic detach on the road"}); err != nil {
		t.Fatal("detach", err)
	}
	if got := listed(); !slices.Equal(got, attached) {
		t.Fatal("a later detachment changed the start", got, attached)
	}
}

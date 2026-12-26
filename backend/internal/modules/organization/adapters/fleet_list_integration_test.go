//go:build integration

package adapters_test

import (
	"fmt"
	"reflect"
	"testing"

	fa "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/querytest"
)

// The vehicle list must cost the same number of queries for one vehicle and for
// a page of them, and show each one exactly as its own page does.
func TestFleetListSendsTheSameQueriesForAnyPage(t *testing.T) {
	fx, s, unit := lifecycleFixture(t)
	create := func(n, tanks int) {
		in := fleetCreateInput()
		in.Profile.Plate, in.Profile.FleetNumber = fmt.Sprintf("ABC1D%02d", n), fmt.Sprintf("LIST-%02d", n)
		in.UnitID = unit
		for i := range tanks {
			role, products := fleet.Main, []string{"DIESEL_S10", "DIESEL_S500"}
			if i > 0 {
				role, products = fleet.Auxiliary, []string{"DIESEL_S10"}
			}
			tank, err := fleet.NewTank(fuel.Catalog{}, role, fmt.Sprint(50000+n), products)
			if err != nil {
				t.Fatal(err)
			}
			in.Profile.Tanks = append(in.Profile.Tanks, tank)
		}
		if tanks > 0 {
			expected, err := fleet.NewExpectedConsumption(fuel.Catalog{}, "DIESEL_S10", in.Profile.UsageBasis, "8500", "Synthetic manual", "2026-01-02")
			if err != nil {
				t.Fatal(err)
			}
			in.Profile.Expected = append(in.Profile.Expected, expected)
		}
		created, _, err := fleetWrite(t, fx, s, fleetCommand(t, in))
		if err != nil {
			t.Fatal(err)
		}
		if n%2 == 0 {
			activate := fa.AssetWriteInput{Kind: fa.ActivateAsset, AssetID: created.AssetID, ExpectedRevision: created.Revision}
			if _, _, err := fleetWrite(t, fx, s, fleetCommand(t, activate)); err != nil {
				t.Fatal(err)
			}
		}
	}
	watched, log := querytest.Watch(t, s.Pool)
	list := func(want int) int {
		direct := s.Pool
		s.Pool = watched
		page, err := s.ListAssets(t.Context(), fx.scope, fleetActor(fx), fx.member, fa.AssetFilter{Limit: 100})
		s.Pool = direct
		sent := len(log.Take())
		if err != nil || page.Assets == nil || len(page.Assets) != want {
			t.Fatal("list", len(page.Assets), want, err)
		}
		for _, listed := range page.Assets {
			alone, err := s.ReadAsset(t.Context(), fx.scope, fleetActor(fx), fx.member, listed.Ref.ID().Value())
			if err != nil || !reflect.DeepEqual(alone, listed) {
				t.Fatalf("listed %+v, alone %+v, %v", listed, alone, err)
			}
		}
		return sent
	}
	list(0)
	create(1, 1)
	one := list(1)
	for n := 2; n <= 6; n++ {
		create(n, n%3)
	}
	if six := list(6); six != one {
		t.Errorf("%d queries for one vehicle, %d for six", one, six)
	}
}

package application_test

import (
	"testing"

	expense "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/expense/application"
	fuel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fueling/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/review/application"
	trip "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/trip/application"
)

func TestReturnPoliciesStayWithOwnReads(t *testing.T) {
	for kind, want := range map[string]access.Policy{
		app.FuelingApproval: fuel.Policy(fuel.ReadAction),
		app.ExpenseApproval: expense.ReviewPolicy(expense.OwnRead),
		app.TripRecord:      trip.HandoverPolicy(trip.OwnTripsAction),
	} {
		if got := app.ReturnPolicy(kind); got != want || got.Effect != access.Read || got.Validate() != nil {
			t.Fatal("wrong source authority", kind)
		}
		for _, limit := range []int{1, 100} {
			if !(app.ReturnFilter{Record: kind, Limit: limit, NoticeID: id(1)}).Valid() {
				t.Fatal("valid notice filter rejected")
			}
		}
	}
	for _, filter := range []app.ReturnFilter{
		{Record: "OTHER", Limit: 1}, {Record: app.TripRecord, Limit: 0}, {Record: app.TripRecord, Limit: 101},
		{Record: app.TripRecord, Limit: 1, NoticeID: id(1), AfterID: id(2)},
		{Record: app.TripRecord, Limit: 1, NoticeID: "bad"}, {Record: app.TripRecord, Limit: 1, AfterID: "bad"},
	} {
		if filter.Valid() {
			t.Fatal("invalid return filter admitted")
		}
	}
}

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	subscriptiondomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/domain"
	"github.com/jackc/pgx/v5"
)

func TestAlertSchedulesFollowTheSwitch(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		for _, schedule := range alertSchedules(enabled) {
			if schedule.Enabled != enabled || schedule.Interval != time.Minute || !schedule.Coalesce || (!enabled && schedule.Reason == "") {
				t.Errorf("switch %v: %+v", enabled, schedule)
			}
		}
	}
}

func TestAlertEntitlementTellsALapseFromAFailure(t *testing.T) {
	for cause, lapsed := range map[error]bool{
		nil: false, subscriptiondomain.ErrDenied: true, subscriptiondomain.ErrUnauthorized: true,
		subscriptiondomain.ErrUnavailable: false,
	} {
		err := alertEntitlement(func(context.Context, pgx.Tx, string, string) error { return cause })(context.Background(), nil, "owner")
		if errors.Is(err, alertsadapters.ErrNotEntitled) != lapsed || (cause == nil) != (err == nil) {
			t.Errorf("%v became %v", cause, err)
		}
	}
}

// Both alert jobs have a slot of their own, so a long dispatch never delays the
// general lane (B-BR-PR37).
func TestAlertJobsHaveTheirOwnSlots(t *testing.T) {
	for _, kind := range []string{"alerts-evaluate", "alerts-dispatch"} {
		if !validNativeKind(kind) {
			t.Errorf("%s has no serial slot", kind)
		}
	}
}

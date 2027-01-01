//go:build integration

package adapters_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	intelpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
)

// BR-MAINT-012: a vehicle that hardly moves announces no day. Before, one of
// them answered the year 10240 and the panel refused the plans of the company.
func TestAVehicleThatHardlyMovesAnnouncesNoDay(t *testing.T) {
	x := payableHTTP(t)
	w := serviceEvaluation(t, x)
	x.since(t, 90)
	x.reads(t, 184000000, ago(t, 30, 12))
	x.reads(t, 184001000, 0.001)
	announced := func(interval, lead int64) (string, any) {
		t.Helper()
		plan, occurrence, _ := x.plan(t, map[string]any{"baseline_day": daysAgo(30), "baseline_odometer_m": 184000000, "distance_interval_m": interval, "distance_lead_m": lead})
		return occurrence, x.listed(t, plan)["projected_due_day"]
	}
	// 1 km in 30 days: 1 km more takes 30 days, and 121 km more ten years less 20 days.
	for _, c := range []struct {
		interval, lead int64
		day            any
	}{{2000, 1, daysAgo(-30)}, {122000, 1, daysAgo(-3630)}, {123000, 1, nil}, {10000000, 1000000, nil}, {100000000, 1000000, nil}} {
		if _, day := announced(c.interval, c.lead); day != c.day {
			t.Errorf("a plan of %d m announced %v, want %v", c.interval, day, c.day)
		}
	}
	// A row that an earlier server stored is answered without its day, and the
	// next evaluation takes the day out.
	plan, occurrence, _ := x.plan(t, map[string]any{"baseline_day": daysAgo(30), "baseline_odometer_m": 184000000, "distance_interval_m": 100000000})
	stored := func() string {
		return x.value(t, `SELECT COALESCE(projected_due_day::text,'none') FROM org_maintenance_occurrences WHERE org_id=$1 AND id=$2`, occurrence)
	}
	if got := stored(); got != "none" {
		t.Fatal("stored day", got)
	}
	plantRow(t, x.f, `UPDATE org_maintenance_occurrences SET projected_due_day='10240-08-22' WHERE org_id=$1 AND id=$2`, x.org, occurrence)
	if got := x.listed(t, plan); got["projected_due_day"] != nil || got["remaining_m"] != float64(99999000) {
		t.Fatal("stored by an earlier server", got)
	}
	plantRow(t, x.f, `UPDATE org_maintenance_occurrences SET evaluated_day=evaluated_day-1 WHERE org_id=$1`, x.org)
	if got := x.listed(t, plan); got["projected_due_day"] != nil {
		t.Fatal("stored by an earlier server, on the next day", got)
	}
	w.run(t)
	if got := stored(); got != "none" {
		t.Fatal("the next evaluation kept the day", got)
	}
}

// countedMeters counts how many times a meter history is read.
type countedMeters struct {
	intelpg.MeterUsage
	reads atomic.Int64
}

func (c *countedMeters) MeterHistoryTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, asset string, kind meter.Kind) (fleet.MeterHistory, error) {
	c.reads.Add(1)
	return c.MeterUsage.MeterHistoryTx(ctx, tx, scope, asset, kind)
}

// BR-MAINT-005, BR-MAINT-007: another day moves only the calendar, so nobody
// reads the meters again. They are read when the stored use may be wrong.
func TestAnotherDayDoesNotReadTheMetersAgain(t *testing.T) {
	x := payableHTTP(t)
	w := serviceEvaluation(t, x)
	count := &countedMeters{MeterUsage: w.job.Store.Usage}
	w.job.Store.Usage = count
	x.since(t, 90)
	x.reads(t, 184000000, 60)
	x.reads(t, 187000000, ago(t, 20, 12))
	x.reads(t, 188000000, ago(t, 10, 12))
	plan, occurrence, state := x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 184000000, "time_interval_days": 90, "time_lead_days": 5})
	if state != "UPCOMING" {
		t.Fatal("first state", state)
	}
	stored := func() string {
		return x.value(t, `SELECT concat_ws(' ',state,deciding_trigger,used_m,remaining_m,days_to_due,projected_due_day-reading_day,(evaluated_day=($3::date))::text) FROM org_maintenance_occurrences WHERE org_id=$1 AND id=$2`, occurrence, daysAgo(0))
	}
	planted := func(change string) {
		t.Helper()
		plantRow(t, x.f, `UPDATE org_maintenance_occurrences SET `+change+` WHERE org_id=$1`, x.org)
		count.reads.Store(0)
		w.run(t)
	}
	if got := stored(); got != "UPCOMING NONE 4000000 6000000 30 60 true" {
		t.Fatal("first evaluation", got)
	}
	// The due day comes near and passes.
	planted("evaluated_day=evaluated_day-1,due_day=due_day-27")
	if got := stored(); got != "DUE TIME 4000000 6000000 3 60 true" || count.reads.Load() != 0 {
		t.Fatal("on the next day", got, "meters read", count.reads.Load())
	}
	planted("evaluated_day=evaluated_day-1,due_day=due_day-4")
	if got := stored() + "|" + w.told(t, "maint.service.overdue"); got != "OVERDUE TIME 4000000 6000000 -1 60 true|1" || count.reads.Load() != 0 {
		t.Fatal("after the due day", got, "meters read", count.reads.Load())
	}
	if got := x.listed(t, plan); seen(got) != "OVERDUE 6e+06 <nil>" || got["projected_due_day"] != daysAgo(-50) {
		t.Fatal("listed", got)
	}
	for name, change := range map[string]string{
		"an earlier server stored a remaining value of a request": "evaluated_day=evaluated_day-1,remaining_m=5,projected_due_day=NULL",
		"an earlier server stored the first state":                "evaluated_day=NULL",
		"the vehicle moved to another unit":                       "evaluated_day=evaluated_day-1,updated_at='2000-01-01'",
	} {
		planted(change)
		if got := stored(); got != "OVERDUE TIME 4000000 6000000 -1 60 true" || count.reads.Load() != 1 {
			t.Fatal(name+":", got, "meters read", count.reads.Load())
		}
	}
	x.reads(t, 190000000, 0.01)
	count.reads.Store(0)
	w.run(t)
	if got := stored(); got != "OVERDUE TIME 6000000 4000000 -1 27 true" || count.reads.Load() != 1 {
		t.Fatal("after a reading", got, "meters read", count.reads.Load())
	}
}

// A list whose meters have to be read does not stop the writes of the company.
func TestReadingTheMetersOfAListDoesNotLockTheCompany(t *testing.T) {
	x := payableHTTP(t)
	x.since(t, 90)
	x.reads(t, 184000000, 60)
	x.reads(t, 193100000, 2)
	plan, _, _ := x.plan(t, map[string]any{"baseline_day": daysAgo(60), "baseline_odometer_m": 184000000})
	plantRow(t, x.f, `UPDATE org_maintenance_occurrences SET evaluated_day=NULL,used_m=NULL,remaining_m=NULL,state='UPCOMING' WHERE org_id=$1`, x.org)
	// The list waits for a meter that a reading holds.
	held, err := x.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback(context.WithoutCancel(t.Context())) }()
	var holder int
	if err := held.QueryRow(t.Context(), `SELECT pg_backend_pid() FROM org_meters WHERE org_id=$1 AND asset_id=$2 AND kind='ODOMETER' FOR UPDATE`, x.org, x.vehicle.AssetID).Scan(&holder); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		status int
		body   map[string]any
	}
	listed := make(chan answer, 1)
	go func() {
		status, body := x.send(x.owner, "/maintenance/plans/list", map[string]any{})
		listed <- answer{status, body}
	}()
	for waiting, tries := false, 0; !waiting; tries++ {
		if err := x.f.Admin.QueryRow(t.Context(), `SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, holder).Scan(&waiting); err != nil || tries > 500 {
			t.Fatal("the list never asked for the meter", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := pgx.BeginFunc(t.Context(), x.f.Admin, func(tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), `SELECT 1 FROM organizations WHERE org_id=$1 FOR UPDATE NOWAIT`, x.org)
		return err
	}); err != nil {
		t.Error("a write of the company waits for the list:", err)
	}
	if err := held.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	got := <-listed
	if got.status != 200 {
		t.Fatal("list", got.status, got.body)
	}
	for _, raw := range got.body["plans"].([]any) {
		if p := raw.(map[string]any); p["id"] == plan && seen(p) != "DUE 900000 <nil>" {
			t.Fatal("state of the list", p)
		}
	}
}

//go:build integration

package adapters_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	memberpg "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

const licenceDay = 24 * time.Hour

// licencePeriod is one membership of the past. A period that never started is
// an invitation or an activation code that nobody used.
type licencePeriod struct {
	state, reason string
	started       bool
	ended         time.Duration
}

var (
	liveAccess     = licencePeriod{state: "ACTIVE", started: true}
	pausedAccess   = licencePeriod{state: "SUSPENDED", started: true}
	openInvitation = licencePeriod{state: "INVITED"}
)

func endedAccess(ago time.Duration) licencePeriod {
	return licencePeriod{"ENDED", "OFFBOARDED", true, ago}
}
func unusedInvitation(ago time.Duration) licencePeriod {
	return licencePeriod{"ENDED", "ADMISSION_ENDED", false, ago}
}

// licencePeople writes what no command can: employees, periods and licence
// rows of months ago.
type licencePeople struct {
	fx  deviceFixtureState
	org string
}

func (p licencePeople) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	tx, err := p.fx.f.Admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), `SELECT set_config('anpfuel.org_id',$1,true),set_config('session_replication_role','replica',true)`, p.org); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(sql, err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (p licencePeople) record(t *testing.T, mergedInto string, periods ...licencePeriod) string {
	t.Helper()
	id, state := onboardingID(t), "ACTIVE"
	if mergedInto != "" {
		state = "TERMINATED"
	}
	p.exec(t, `INSERT INTO org_employee_identities(org_id,id,state,merged_into) VALUES($1,$2,$3,NULLIF($4,'')::uuid)`, p.org, id, state, mergedInto)
	for _, one := range periods {
		p.access(t, id, one)
	}
	return id
}

func (p licencePeople) access(t *testing.T, employee string, one licencePeriod) string {
	t.Helper()
	var account, started, ended any
	now, id, origin := time.Now(), onboardingID(t), ""
	created := now.Add(-400 * licenceDay)
	if one.started {
		account, started = onboardingID(t), created
	}
	if one.state == "ENDED" {
		ended = now.Add(-one.ended)
	}
	if one.state == "SUSPENDED" {
		origin = "MANAGER"
	}
	p.exec(t, `INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state,suspension_origin,end_reason,created_at,started_at,ended_at)
 VALUES($1,$2,$3,$4,'EXISTING_ACCOUNT',$5,$6,$7,$8,$9,$10)`, p.org, id, employee, account, one.state, origin, one.reason, created, started, ended)
	return id
}

// licence registers the facts of an employee that long ago.
func (p licencePeople) licence(t *testing.T, employee string, ago time.Duration) string {
	t.Helper()
	p.exec(t, `INSERT INTO org_driver_profiles(org_id,employee_id,licence_categories,licence_expiry_day,revision,operation_id,created_at,updated_at)
 VALUES($1,$2,'{B}','2099-12-31',1,$3,$4,$4)`, p.org, employee, onboardingID(t), time.Now().Add(-ago))
	return employee
}

func (p licencePeople) hold(t *testing.T, target any, active bool) {
	t.Helper()
	p.exec(t, `INSERT INTO org_retention_and_holds(org_id,id,operation_id,record_kind,category,target_id,hold_active,state,reason)
 VALUES($1,$2,$3,'LEGAL_HOLD','EMPLOYEES',$4,$5,CASE WHEN $5 THEN 'HELD' ELSE 'RELEASED' END,'synthetic')`, p.org, onboardingID(t), onboardingID(t), target, active)
}

func (p licencePeople) expired(t *testing.T, employee string) (expired bool) {
	t.Helper()
	if err := database.WithOrgTx(t.Context(), p.fx.f.Runtime, p.fx.scope, func(tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), `SELECT org_driver_licence_expired(org_id,employee_id,created_at,clock_timestamp()) FROM org_driver_profiles WHERE org_id=$1 AND employee_id=$2`, p.org, employee).Scan(&expired)
	}); err != nil {
		t.Fatal(err)
	}
	return expired
}

func (p licencePeople) purge(t *testing.T) int64 {
	t.Helper()
	count, err := memberpg.PurgeDriverLicences(t.Context(), p.fx.f.RuntimePool(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	return count
}

func (p licencePeople) left(t *testing.T) (employees []string) {
	t.Helper()
	if err := p.fx.f.Admin.QueryRow(t.Context(), `SELECT COALESCE(array_agg(employee_id::text),'{}') FROM org_driver_profiles WHERE org_id=$1`, p.org).Scan(&employees); err != nil {
		t.Fatal(err)
	}
	return employees
}

func newLicencePeople(t *testing.T) licencePeople {
	t.Helper()
	x, _, _ := budgetHTTP(t)
	return licencePeople{x.deviceFixtureState, x.scope.OrgID().String()}
}

// BR-IDN-040, schedule 10.1. The period is of the person: an invitation that
// nobody used starts none, and the records that a merge joined (BR-IDN-035)
// count as one in both directions, for the access and for the hold.
func TestDriverLicenceFollowsThePersonBehindTheRecord(t *testing.T) {
	p := newLicencePeople(t)
	const long = 300 * licenceDay
	person := func(mergedInto string, periods ...licencePeriod) string {
		return p.licence(t, p.record(t, mergedInto, periods...), long)
	}
	held := func(employee string) string { p.hold(t, employee, true); return employee }
	survivorOfHeld := person("", endedAccess(100*licenceDay))
	held(p.record(t, survivorOfHeld))
	survivorOfHeldAccess := person("", endedAccess(100*licenceDay))
	p.hold(t, p.access(t, p.record(t, survivorOfHeldAccess), endedAccess(200*licenceDay)), true)
	released := person("", endedAccess(100*licenceDay))
	p.hold(t, released, true)
	p.hold(t, released, false)
	// Two records joined into a third one, and that one into the last.
	last := p.record(t, "", liveAccess)
	gone := p.record(t, "", endedAccess(200*licenceDay))
	recent := p.record(t, "", endedAccess(200*licenceDay))
	p.record(t, recent, endedAccess(10*licenceDay))

	cases := map[string]struct {
		employee string
		kept     bool
	}{
		"no access at all":                       {person(""), true},
		"invitation never used":                  {person("", unusedInvitation(91*licenceDay)), true},
		"two invitations never used":             {person("", unusedInvitation(200*licenceDay), unusedInvitation(91*licenceDay)), true},
		"access ended":                           {person("", endedAccess(91*licenceDay)), false},
		"two accesses ended":                     {person("", endedAccess(300*licenceDay), endedAccess(91*licenceDay)), false},
		"second access ended inside the period":  {person("", endedAccess(300*licenceDay), endedAccess(89*licenceDay)), true},
		"ended and suspended":                    {person("", endedAccess(200*licenceDay), pausedAccess), true},
		"ended and invited again":                {person("", endedAccess(200*licenceDay), openInvitation), true},
		"ended, then an invitation never used":   {person("", endedAccess(200*licenceDay), unusedInvitation(89*licenceDay)), true},
		"ended, and that invitation is old too":  {person("", endedAccess(200*licenceDay), unusedInvitation(91*licenceDay)), false},
		"merged into a live access":              {person(last, endedAccess(200*licenceDay)), true},
		"merged twice into a live access":        {person(p.record(t, last), endedAccess(200*licenceDay)), true},
		"merged, everybody ended":                {person(gone, endedAccess(100*licenceDay)), false},
		"merged, never had an access itself":     {person(gone), false},
		"merged, another duplicate ended lately": {person(recent, endedAccess(200*licenceDay)), true},
		"merged into a held record":              {person(held(p.record(t, "", endedAccess(200*licenceDay))), endedAccess(200*licenceDay)), true},
		"survivor of a held record":              {survivorOfHeld, true},
		"survivor of a held access":              {survivorOfHeldAccess, true},
		"hold released":                          {released, false},
	}
	due := int64(0)
	for name, one := range cases {
		if !one.kept {
			due++
		}
		if expired := p.expired(t, one.employee); expired == one.kept {
			t.Errorf("%s: expired %v", name, expired)
		} else if one.kept {
			unitSchemaCode(t, unitSchemaExec(t, p.fx.legalFixtureState, `DELETE FROM org_driver_profiles WHERE org_id=$1 AND employee_id=$2`, p.org, one.employee), "55000")
		}
	}
	if got := p.purge(t); got != due {
		t.Errorf("licences deleted: %d, want %d", got, due)
	}
	left := p.left(t)
	for name, one := range cases {
		if slices.Contains(left, one.employee) != one.kept {
			t.Errorf("%s: kept by the purge: %v", name, !one.kept)
		}
	}
}

// The period has 90 days of 24 hours whatever the zone of the session, also
// over a change of the clock, and ends at that very instant.
func TestDriverLicencePeriodEndsAtItsInstant(t *testing.T) {
	p := newLicencePeople(t)
	employee := p.record(t, "", endedAccess(0))
	p.exec(t, `UPDATE org_memberships SET ended_at='2026-10-20T02:30:00Z',created_at='2026-01-01Z',started_at='2026-01-01Z' WHERE org_id=$1 AND employee_id=$2`, p.org, employee)
	for _, zone := range []string{"UTC", "America/New_York", "America/Sao_Paulo"} {
		for at, want := range map[string]bool{"2027-01-18T02:29:59.999999Z": false, "2027-01-18T02:30:00Z": true} {
			for registered, moved := range map[string]bool{"2026-02-01T00:00:00Z": false, "2026-10-20T02:30:00.000001Z": true} {
				var got bool
				if err := database.WithOrgTx(t.Context(), p.fx.f.Runtime, p.fx.scope, func(tx pgx.Tx) error {
					if _, err := tx.Exec(t.Context(), `SELECT set_config('TimeZone',$1,true)`, zone); err != nil {
						return err
					}
					return tx.QueryRow(t.Context(), `SELECT org_driver_licence_expired($1::text::uuid,$2::text::uuid,$3::text::timestamptz,$4::text::timestamptz)`, p.org, employee, registered, at).Scan(&got)
				}); err != nil {
					t.Fatal(err)
				}
				if got != (want && !moved) {
					t.Errorf("%s, registered %s: expired at %s: %v", zone, registered, at, got)
				}
			}
		}
	}
}

// A company that is closed or suspended keeps the same period: nobody writes
// there any more, and the daily job still deletes what is due.
// The purge asks once for each person while it holds the company, so one answer
// must not read the accesses of all the others.
func TestDriverLicenceReadsOnlyThePerson(t *testing.T) {
	p := newLicencePeople(t)
	employee := p.record(t, "", endedAccess(200*24*time.Hour))
	p.exec(t, `INSERT INTO org_employee_identities(org_id,id,state) SELECT $1,md5('person'||i)::uuid,'ACTIVE' FROM generate_series(1,3000) i`, p.org)
	p.exec(t, `INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state,end_reason,created_at,started_at,ended_at)
 SELECT $1,md5('access'||i)::uuid,md5('person'||i)::uuid,md5('account'||i)::uuid,'EXISTING_ACCOUNT','ENDED','LEFT',now()-interval '300 days',now()-interval '300 days',now()-interval '200 days' FROM generate_series(1,3000) i`, p.org)
	if _, err := p.fx.f.Admin.Exec(t.Context(), `ANALYZE org_memberships`); err != nil {
		t.Fatal(err)
	}
	var expired bool
	var read int64
	if err := pgx.BeginFunc(t.Context(), p.fx.f.Admin, func(tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), `SELECT org_driver_licence_expired($1,$2,now()-interval '200 days',now())`, p.org, employee).Scan(&expired); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), `SELECT seq_tup_read+COALESCE(idx_tup_fetch,0) FROM pg_stat_xact_user_tables WHERE relid='org_memberships'::regclass`).Scan(&read)
	}); err != nil {
		t.Fatal(err)
	}
	if !expired || read > 10 {
		t.Errorf("expired %v with %d accesses read", expired, read)
	}
}

func TestDriverLicenceEndsInACompanyThatNoLongerWorks(t *testing.T) {
	p := newLicencePeople(t)
	for _, state := range []string{"SUSPENDED", "ARCHIVED", "CLOSED"} {
		p.exec(t, `UPDATE organizations SET state=$2,suspension_reason=CASE $2 WHEN 'SUSPENDED' THEN 'BILLING' ELSE '' END WHERE org_id=$1`, p.org, state)
		due := p.licence(t, p.record(t, "", licencePeriod{"ENDED", "ORGANIZATION_CLOSED", true, 91 * licenceDay}), 300*licenceDay)
		young := p.licence(t, p.record(t, "", licencePeriod{"ENDED", "ORGANIZATION_CLOSED", true, 89 * licenceDay}), 300*licenceDay)
		live := p.licence(t, p.record(t, "", liveAccess), 300*licenceDay)
		if got := p.purge(t); got != 1 {
			t.Errorf("%s: licences deleted: %d", state, got)
		}
		if left := p.left(t); slices.Contains(left, due) || !slices.Contains(left, young) || !slices.Contains(left, live) {
			t.Errorf("%s: wrong rows left", state)
		}
	}
}

// A hold, a new access or a merge that is being saved while the job runs is
// seen by the deletion, which waits for it.
func TestDriverLicencePurgeWaitsForWhatIsBeingSaved(t *testing.T) {
	p := newLicencePeople(t)
	live := p.record(t, "", liveAccess)
	for name, one := range map[string]struct {
		sql  string
		args func(employee string) []any
	}{
		"legal hold": {`INSERT INTO org_retention_and_holds(org_id,id,operation_id,record_kind,category,target_id,hold_active,state,reason) VALUES($1,$2,$3,'LEGAL_HOLD','EMPLOYEES',$4,true,'HELD','synthetic')`,
			func(employee string) []any { return []any{p.org, onboardingID(t), onboardingID(t), employee} }},
		"new access": {`INSERT INTO org_memberships(org_id,id,employee_id,access_model,state) VALUES($1,$2,$3,'EXISTING_ACCOUNT','INVITED')`,
			func(employee string) []any { return []any{p.org, onboardingID(t), employee} }},
		"merge": {`UPDATE org_employee_identities SET state='TERMINATED',merged_into=$3,revision=revision+1 WHERE org_id=$1 AND id=$2`,
			func(employee string) []any { return []any{p.org, employee, live} }},
	} {
		t.Run(name, func(t *testing.T) {
			employee := p.licence(t, p.record(t, "", endedAccess(91*licenceDay)), 300*licenceDay)
			pool := p.fx.f.RuntimePool(t, 2)
			purged, direct := make(chan error, 1), make(chan error, 1)
			if err := database.WithOrgTx(t.Context(), p.fx.f.Runtime, p.fx.scope, func(tx pgx.Tx) error {
				if _, err := tx.Exec(t.Context(), one.sql, one.args(employee)...); err != nil {
					return err
				}
				go func() {
					count, err := memberpg.PurgeDriverLicences(t.Context(), pool)
					if count != 0 {
						err = fmt.Errorf("deleted %d, %w", count, err)
					}
					purged <- err
				}()
				go func() {
					direct <- database.WithOrgTx(t.Context(), pool, p.fx.scope, func(tx pgx.Tx) error {
						_, err := tx.Exec(t.Context(), `DELETE FROM org_driver_profiles WHERE org_id=$1 AND employee_id=$2`, p.org, employee)
						return err
					})
				}()
				for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
					var waiting int
					if err := p.fx.f.Admin.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`).Scan(&waiting); err != nil || waiting == 2 {
						return err
					}
					if len(purged)+len(direct) > 0 || time.Now().After(deadline) {
						t.Errorf("only %d deletions wait for the command", waiting)
						return nil
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			if err := <-purged; err != nil {
				t.Error("the job:", err)
			}
			unitSchemaCode(t, <-direct, "55000")
			if !slices.Contains(p.left(t), employee) {
				t.Error("the licence data is gone")
			}
		})
	}
	// Where nothing is due the job waits for nobody.
	if err := database.WithOrgTx(t.Context(), p.fx.f.Runtime, p.fx.scope, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT 1 FROM organizations WHERE org_id=$1 FOR UPDATE`, p.org); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		count, err := memberpg.PurgeDriverLicences(ctx, p.fx.f.RuntimePool(t, 1))
		if count != 0 {
			t.Errorf("deleted %d", count)
		}
		return err
	}); err != nil {
		t.Error(err)
	}
}

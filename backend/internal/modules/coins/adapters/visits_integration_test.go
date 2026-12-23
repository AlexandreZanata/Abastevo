//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

func (w *world) represent(p app.Principal, station, status string) {
	w.Helper()
	claim, decision := newID(w), newID(w)
	w.exec(`INSERT INTO profile_claims(id,account_id,station_id,role,policy_version,state) VALUES($1,$2,$3,'administrator','profile-v1','approved')`, claim, p.AccountID, station)
	w.exec(`INSERT INTO claim_decisions(id,claim_id,reviewer,decision,policy_version) VALUES($1,$2,'op-1','approved','profile-v1')`, decision, claim)
	w.exec(`INSERT INTO representation_grants(id,account_id,station_id,operator_cnpj,role,claim_id,decision_id,status) VALUES($1,$2,$3,'04218406000104','administrator',$4,$5,$6)`,
		newID(w), p.AccountID, station, claim, decision, status)
}

func (w *world) setSuspension(c app.SuspensionChange) error {
	return pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error {
		return w.service.SetSuspension(context.Background(), tx, c)
	})
}

// B-BR-COIN-04..08, -10, BUC-COIN-03: the settlement reads the facts that the
// server owns, and a visit without coins says why.
func TestSettlementReadsTheServerFacts(t *testing.T) {
	w := newWorld(t)
	other, third := w.driver(), w.driver()
	loose := newID(t)
	w.contributor(loose)
	const base int64 = 5990
	earlier := func(who string, milli int64, ago time.Duration) func(string, app.Principal) {
		return func(station string, _ app.Principal) { w.typed(who, station, milli, noon.Add(-ago)) }
	}
	both := func(steps ...func(string, app.Principal)) func(string, app.Principal) {
		return func(station string, p app.Principal) {
			for _, step := range steps {
				step(station, p)
			}
		}
	}
	const photo int64 = 0x0123456789abcdef
	cases := []struct {
		name   string
		before func(station string, p app.Principal)
		shot   shot
		after  func(visit, station string, p app.Principal)
		want   string
	}{
		{name: "station without a price", want: "PENDING 20 - NONE {}"},
		{name: "price exactly seven days old", before: earlier(other.ContributorID, base, 7*day), want: "PENDING 20 - NONE {}"},
		{name: "price just under seven days old", before: earlier(other.ContributorID, base, 7*day-time.Second), want: "PENDING 10 - NONE {}"},
		{name: "price changed", before: earlier(other.ContributorID, base+10, time.Hour), want: "PENDING 10 - NONE {}"},
		{name: "another fuel is new", before: earlier(other.ContributorID, base, time.Hour), shot: shot{prices: map[string]int64{"ETHANOL": 3990, "GASOLINE_REGULAR": base}}, want: "PENDING 10 - NONE {}"},
		{name: "first confirmation", before: earlier(other.ContributorID, base, time.Hour), want: "PENDING 5 - NONE {}"},
		{name: "second confirmation", before: both(earlier(other.ContributorID, base, 2*time.Hour), earlier(third.ContributorID, base, time.Hour)), want: "CLOSED 0 recent-price NONE {}"},
		{name: "own recent price", before: func(station string, p app.Principal) { w.typed(p.ContributorID, station, base, noon.Add(-time.Hour)) }, want: "CLOSED 0 recent-price NONE {}"},
		{name: "recent price without an account", before: earlier(loose, base, time.Hour), want: "CLOSED 0 recent-price NONE {}"},
		{name: "hidden price does not count", before: func(station string, _ app.Principal) {
			w.exec(`UPDATE community_observations SET hidden_at=now() WHERE id=$1`, w.typed(other.ContributorID, station, base, noon.Add(-time.Hour)))
		}, want: "PENDING 20 - NONE {}"},
		{name: "rejected price does not count", before: func(station string, _ app.Principal) {
			w.decision(w.typed(other.ContributorID, station, base, noon.Add(-time.Hour)), "REJECTED", 2)
		}, want: "PENDING 20 - NONE {}"},
		{name: "far", shot: shot{presence: "FAR"}, want: "CLOSED 0 too-far NONE {}"},
		{name: "unknown", shot: shot{presence: "UNKNOWN"}, want: "CLOSED 0 no-location NONE {}"},
		{name: "no band", shot: shot{presence: "-"}, want: "CLOSED 0 no-location NONE {}"},
		{name: "no pin", shot: shot{presence: "NO_PIN"}, want: "PENDING 20 - WAITING {no-station-pin}"},
		{name: "system camera", shot: shot{external: true}, want: "PENDING 20 - WAITING {external-camera}"},
		{name: "photo within four bits", before: func(string, app.Principal) {
			w.store(shot{who: other, station: w.station(), photo: photo})
		}, shot: shot{photo: photo ^ 0b1111}, want: "PENDING 20 - WAITING {similar-photo}"},
		{name: "photo five bits away", before: func(string, app.Principal) {
			w.store(shot{who: other, station: w.station(), photo: ^photo & (1<<62 - 1)})
		}, shot: shot{photo: (^photo & (1<<62 - 1)) ^ 0b11111}, want: "PENDING 20 - NONE {}"},
		{name: "unusual price", after: func(visit, _ string, _ app.Principal) {
			w.exec(`INSERT INTO community_observation_signals(observation_id,proximity_band,recency_band,capture_flag,photo_signal,regional_band,policy_version)
				SELECT o.id,'X','X','X','X','DEVIANT','v1' FROM community_observations o JOIN coin_visits v ON v.capture_id=o.photo_capture_id WHERE v.id=$1`, visit)
		}, want: "PENDING 20 - WAITING {unusual-price}"},
		{name: "own station", before: func(station string, p app.Principal) { w.represent(p, station, "active") }, want: "CLOSED 0 own-station NONE {}"},
		{name: "own station, suspended grant", before: func(station string, p app.Principal) { w.represent(p, station, "suspended") }, want: "CLOSED 0 own-station NONE {}"},
		{name: "former representative", before: func(station string, p app.Principal) { w.represent(p, station, "revoked") }, want: "PENDING 20 - NONE {}"},
		{name: "blocked by community trust", before: func(_ string, p app.Principal) {
			w.exec(`INSERT INTO trust_current(contributor_ref,tier) VALUES($1,'BLOCKED')`, "token-"+p.ContributorID)
		}, want: "CLOSED 0 blocked NONE {}"},
		{name: "suspended by the team", after: func(_, _ string, p app.Principal) {
			if err := w.setSuspension(app.SuspensionChange{AccountID: p.AccountID, Days: 1}); err != nil {
				t.Fatal(err)
			}
		}, want: "CLOSED 0 suspended NONE {}"},
		{name: "every price removed", after: func(visit, _ string, _ app.Principal) {
			w.exec(`UPDATE community_observations SET hidden_at=now() WHERE photo_capture_id=(SELECT capture_id FROM coin_visits WHERE id=$1)`, visit)
		}, want: "CLOSED 0 price-removed NONE {}"},
	}
	visits := make([]string, len(cases))
	for i, c := range cases {
		p, station := w.trusted(), w.station()
		if c.before != nil {
			c.before(station, p)
		}
		c.shot.who, c.shot.station = p, station
		visits[i] = w.visit(c.shot)
		if c.after != nil {
			c.after(visits[i], station, p)
		}
	}
	newcomer := w.visit(shot{who: w.member(), station: w.station()})
	w.expect(newcomer, "OPEN 0 - NONE {}")
	if n, err := w.service.Settle(t.Context(), 100); err != nil || n != 0 {
		t.Fatalf("settled before the ten minutes: %d %v", n, err)
	}
	w.settle()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) { w := &world{T: t, pool: w.pool}; w.expect(visits[i], c.want) })
	}
	w.expect(newcomer, "PENDING 20 - WAITING {new-member}")

	// B-BR-COIN-10: the draw sends a visit that nothing flagged to review.
	w.service.Sampled = func() bool { return true }
	drawn := w.visit(shot{who: w.trusted(), station: w.station()})
	w.settle()
	w.expect(drawn, "PENDING 20 - WAITING {sample}")
	w.audit()
}

// B-BR-COIN-01, -19: which validated prices become a visit at all.
func TestOnlyReceiptsOfAJoinedPeriodBecomeVisits(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	p, station := w.member(), w.station()
	ignored := func(when, observation string) {
		t.Helper()
		if created, err := w.record(observation); err != nil || created {
			t.Fatalf("%s: %v %v", when, created, err)
		}
	}
	one := func(s shot) string { return w.store(s).prices["GASOLINE_REGULAR"] }

	ignored("price without a photo", w.typed(p.ContributorID, station, 5990, noon))
	ignored("driver who never joined", one(shot{who: w.driver(), station: station}))
	ignored("receipt issued before joining", one(shot{who: p, station: station, at: noon.Add(-time.Hour)}))
	ignored("development preview", one(shot{who: p, station: station, policy: "photo-capture-ui-test-v1"}))
	ignored("unknown observation", newID(t))
	w.service.Enabled = false
	ignored("program off", one(shot{who: p, station: station}))
	w.service.Enabled = true

	// Several fuels of one board are one visit, and a retry keeps it.
	board := w.store(shot{who: p, station: station, prices: map[string]int64{"GASOLINE_REGULAR": 5990, "ETHANOL": 3990, "DIESEL_S10": 6190}})
	created := 0
	for range 2 {
		for _, observation := range board.prices {
			made, err := w.record(observation)
			if err != nil {
				t.Fatal(err)
			}
			if made {
				created++
			}
		}
	}
	if n := read[int](w, `SELECT count(*) FROM coin_visits`); created != 1 || n != 1 {
		t.Fatalf("one board made %d visits, %d stored", created, n)
	}

	// Leaving stops earning at once; the time away never counts later.
	w.at(noon.Add(time.Hour))
	if _, err := w.service.Leave(ctx, p); err != nil {
		t.Fatal(err)
	}
	w.at(noon.Add(2 * time.Hour))
	away := one(shot{who: p, station: station})
	ignored("after leaving", away)
	w.at(noon.Add(3 * time.Hour))
	if _, err := w.service.Join(ctx, p, newID(t), terms); err != nil {
		t.Fatal(err)
	}
	ignored("receipt of the time away", away)

	// A coin failure stays in its savepoint and the caller's work survives.
	bad := one(shot{who: p, station: station, at: w.now().Add(5 * time.Minute)})
	used := read[string](w, `SELECT id::text FROM coin_visits`)
	w.service.NewID = func() (string, error) { return used, nil }
	err := pgx.BeginFunc(ctx, w.pool, func(tx pgx.Tx) error {
		if created, err := w.service.RecordValidated(ctx, tx, bad); created || !errors.Is(err, domain.ErrUnavailable) || !strings.Contains(err.Error(), "23505") {
			t.Errorf("colliding visit: %v %v", created, err)
		}
		_, err := tx.Exec(ctx, `UPDATE directory_stations SET display_name='Survivor' WHERE id=$1`, station)
		return err
	})
	if err != nil || read[string](w, `SELECT display_name FROM directory_stations WHERE id=$1`, station) != "Survivor" {
		t.Fatalf("caller transaction lost: %v", err)
	}
}

// B-BR-COIN-09 under contention: many workers settle many visits of the same
// accounts and no limit is ever crossed.
func TestConcurrentSettlementNeverCrossesALimit(t *testing.T) {
	w := newWorld(t)
	monday := noon
	busy, steady := w.trusted(), w.trusted()
	home := w.station()
	// busy: five boards in one day at five stations, and three at one station
	// over three days. steady: eighteen boards over six days worth 20 each.
	var today, repeat []string
	for range 5 {
		today = append(today, w.visit(shot{who: busy, station: w.station()}))
	}
	for d := range 6 {
		w.at(monday.Add(time.Duration(d) * day))
		for range 3 {
			w.visit(shot{who: steady, station: w.station()})
		}
		if d >= 1 && d <= 3 {
			repeat = append(repeat, w.visit(shot{who: busy, station: home, prices: map[string]int64{"GASOLINE_REGULAR": 5990 + int64(d)*10}}))
		}
	}
	w.at(monday.Add(5*day + time.Hour))
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 60 {
				if _, err := w.service.Settle(context.Background(), 100); err != nil {
					t.Error(err)
					return
				}
				if read[int](w, `SELECT count(*) FROM coin_visits WHERE state='OPEN'`) == 0 {
					return
				}
			}
		})
	}
	group.Wait()
	if n := read[int](w, `SELECT count(*) FROM coin_visits WHERE state='OPEN'`); n != 0 {
		t.Fatalf("%d visits never settled", n)
	}
	count := func(ids []string, state, reason string) int {
		return read[int](w, `SELECT count(*) FROM coin_visits WHERE id=ANY($1::uuid[]) AND state=$2 AND COALESCE(reason,'')=$3`, ids, state, reason)
	}
	if count(today, "PENDING", "") != 3 || count(today, "CLOSED", "daily-limit") != 2 {
		t.Fatal("daily limit crossed")
	}
	if count(repeat, "PENDING", "") != 2 || count(repeat, "CLOSED", "station-limit") != 1 {
		t.Fatal("station week limit crossed")
	}
	week := func(p app.Principal) int {
		return read[int](w, `SELECT sum(coins) FROM coin_visits WHERE account_id=$1 AND state='PENDING'`, p.AccountID)
	}
	if got := week(steady); got != domain.WeeklyCoins {
		t.Fatalf("steady earned %d in one week", got)
	}
	if n := read[int](w, `SELECT count(*) FROM coin_visits WHERE account_id=$1 AND reason='weekly-limit'`, steady.AccountID); n != 13 {
		t.Fatalf("%d visits over the weekly limit", n)
	}
	if got := week(busy); got > domain.WeeklyCoins {
		t.Fatalf("busy earned %d in one week", got)
	}
	wallet, err := w.service.Wallet(t.Context(), steady)
	if err != nil || wallet.Limits.WeekCoins != 100 || wallet.PendingCoins != 100 || wallet.Balance != 0 {
		t.Fatalf("wallet at the limit: %+v %v", wallet, err)
	}
}

// The visit that crosses the week is cut, and a second visit of the same day
// at one station earns nothing.
func TestLimitsCutAndResetWithTheWeek(t *testing.T) {
	w := newWorld(t)
	p, station := w.trusted(), w.station()
	for d := range 4 {
		w.oldVisit(p, noon.Add(-time.Duration(d+1)*time.Minute-time.Duration(d)*day), 0)
	}
	w.at(noon.Add(4 * day))
	for d := range 4 {
		w.oldVisit(p, noon.Add(time.Duration(d)*day), 20)
	}
	w.oldVisit(p, noon.Add(3*day+time.Hour), 15)
	last := w.visit(shot{who: p, station: station})
	w.settle()
	w.expect(last, "PENDING 5 - NONE {}")
	w.at(noon.Add(7 * day))
	fresh := w.visit(shot{who: p, station: w.station()})
	first := w.visit(shot{who: p, station: station, prices: map[string]int64{"GASOLINE_REGULAR": 6100}})
	w.settle()
	w.at(w.now().Add(time.Minute))
	second := w.visit(shot{who: p, station: station, prices: map[string]int64{"GASOLINE_REGULAR": 6200}})
	w.settle()
	w.expect(fresh, "PENDING 20 - NONE {}")
	w.expect(first, "PENDING 10 - NONE {}")
	w.expect(second, "CLOSED 0 station-limit NONE {}")
	w.audit()
}

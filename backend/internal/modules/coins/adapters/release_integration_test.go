//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

func (w *world) dispute(observation, reason string) string {
	w.Helper()
	w.exec(`INSERT INTO community_disputes(id,target_observation_id,contributor_ref,client_submission_id,reason,received_at,policy_version)
		VALUES($1::uuid,$2,'token-reporter',$1::text,$3,$4,'v1')`, newID(w), observation, reason, w.now())
	id := newID(w)
	w.exec(`INSERT INTO moderation_cases(id,target_type,target_id,priority,reason,policy_version) VALUES($1,'OBSERVATION',$2,'P2',$3,'v1')`, id, observation, reason)
	return id
}

func (w *world) closeCase(id string) {
	w.Helper()
	w.exec(`UPDATE moderation_cases SET status='REJECTED' WHERE id=$1`, id)
	w.exec(`INSERT INTO moderation_actions(id,case_id,actor_id,action,reason,occurred_at,policy_version) VALUES($1,$2,'owner','DISMISS','synthetic',$3,'v1')`, newID(w), id, w.now())
}

// B-BR-COIN-12: 48 hours, disputes and removed prices.
func TestReleaseWaitsForTimeAndDisputes(t *testing.T) {
	w := newWorld(t)
	board := func() (app.Principal, sent, string) {
		p := w.trusted()
		photo := w.store(shot{who: p, station: w.station()})
		if _, err := w.record(photo.prices["GASOLINE_REGULAR"]); err != nil {
			t.Fatal(err)
		}
		return p, photo, read[string](w, `SELECT id::text FROM coin_visits WHERE capture_id=$1`, photo.capture)
	}
	plain, _, quiet := board()
	_, disputed, held := board()
	_, changed, moved := board()
	_, removed, gone := board()
	paused, _, waiting := board()
	w.settle()
	caseID := w.dispute(disputed.prices["GASOLINE_REGULAR"], "WRONG_STATION")
	w.dispute(changed.prices["GASOLINE_REGULAR"], "PRICE_CHANGED")
	w.decision(removed.prices["GASOLINE_REGULAR"], "REJECTED", 2)
	w.at(noon.Add(30 * time.Hour))
	if err := w.setSuspension(app.SuspensionChange{AccountID: paused.AccountID, Days: 2}); err != nil {
		t.Fatal(err)
	}
	if result := w.release(); result != (app.ReleaseResult{Closed: 1}) {
		t.Fatalf("early release: %+v", result)
	}
	w.expect(gone, "CLOSED 0 price-removed NONE {}")
	w.at(noon.Add(48*time.Hour - time.Second))
	if result := w.release(); result != (app.ReleaseResult{}) {
		t.Fatalf("released before 48 hours: %+v", result)
	}
	w.at(noon.Add(48 * time.Hour))
	if result := w.release(); result != (app.ReleaseResult{Credited: 2}) {
		t.Fatalf("release at 48 hours: %+v", result)
	}
	w.expect(quiet, "CREDITED 20 - NONE {}")
	w.expect(moved, "CREDITED 20 - NONE {}")
	w.expect(held, "PENDING 20 - NONE {}")
	w.expect(waiting, "PENDING 20 - NONE {}")
	if again := w.release(); again != (app.ReleaseResult{}) || w.balance(plain) != 20 {
		t.Fatalf("second release: %+v, balance %d", again, w.balance(plain))
	}
	// The team closes the case and the suspension ends: both are paid.
	w.at(noon.Add(79 * time.Hour))
	w.closeCase(caseID)
	if result := w.release(); result != (app.ReleaseResult{Credited: 2}) {
		t.Fatalf("release after the decision: %+v", result)
	}
	// A later dispute never takes back what was credited.
	w.dispute(disputed.prices["GASOLINE_REGULAR"], "OTHER")
	w.release()
	w.expect(held, "CREDITED 20 - NONE {}")
	w.audit()
}

// B-BR-COIN-12, BUC-COIN-02: another joined driver near the station confirms early.
func TestIndependentPhotoReleasesEarly(t *testing.T) {
	w := newWorld(t)
	stationOf := map[string]string{}
	first := func() string {
		station := w.station()
		visit := w.visit(shot{who: w.trusted(), station: station})
		stationOf[visit] = station
		return visit
	}
	confirmed, self, other, far, copied := first(), first(), first(), first(), first()
	rejected, cheated, paused, barred, later := first(), first(), first(), first(), first()
	hidden, deleted, withdrawn, checked, swept := first(), first(), first(), first(), first()
	w.settle()
	w.at(noon.Add(2 * time.Hour))
	owner := read[string](w, `SELECT account_id::text FROM coin_visits WHERE id=$1`, self)
	own := app.Principal{AccountID: owner, ContributorID: read[string](w, `SELECT contributor_id FROM account_contributor_bindings WHERE account_id=$1`, owner)}
	own.KeyID = read[string](w, `SELECT id::text FROM identity_keys WHERE contributor_id=$1`, own.ContributorID)
	const photo int64 = 0x0f0f0f0f0f0f0f0f
	w.store(shot{who: w.driver(), station: w.station(), photo: photo})
	w.visit(shot{who: w.trusted(), station: stationOf[confirmed]})
	w.visit(shot{who: own, station: stationOf[self]})
	w.visit(shot{who: w.trusted(), station: stationOf[other], prices: map[string]int64{"GASOLINE_REGULAR": 6990}})
	w.visit(shot{who: w.trusted(), station: stationOf[far], presence: "FAR"})
	w.visit(shot{who: w.trusted(), station: stationOf[copied], photo: photo ^ 1})
	// confirming is one more photo of the same price at the station of a visit.
	confirming := func(visit string, change func(*shot)) (app.Principal, sent, string) {
		t.Helper()
		s := shot{who: w.trusted(), station: stationOf[visit]}
		if change != nil {
			change(&s)
		}
		board := w.store(s)
		if _, err := w.record(board.prices["GASOLINE_REGULAR"]); err != nil {
			t.Fatal(err)
		}
		return s.who, board, read[string](w, `SELECT id::text FROM coin_visits WHERE capture_id=$1`, board.capture)
	}
	flagged := func(s *shot) { s.external = true }
	_, _, refusal := confirming(rejected, flagged)
	cheater, _, fraud := confirming(cheated, flagged)
	confirming(swept, func(s *shot) { s.who = cheater }) // closed by the fraud of the other photo
	held, _, _ := confirming(paused, nil)
	stopped, _, _ := confirming(barred, nil)
	afterwards, _, _ := confirming(later, nil)
	_, unseen, _ := confirming(hidden, nil)
	_, gone, _ := confirming(deleted, nil)
	_, wrong, _ := confirming(withdrawn, nil)
	w.store(shot{who: w.driver(), station: w.station(), photo: ^photo & (1<<62 - 1)})
	_, _, alike := confirming(checked, func(s *shot) { s.photo = ^photo&(1<<62-1) ^ 1 })
	if err := w.setSuspension(app.SuspensionChange{AccountID: held.AccountID, Days: 1}); err != nil {
		t.Fatal(err)
	}
	w.block(stopped)
	if result := w.release(); result != (app.ReleaseResult{}) {
		t.Fatalf("an unsettled photo confirmed: %+v", result)
	}
	w.settle()
	w.block(afterwards)
	// A block that ended still leaves the photo sent during it out.
	w.exec(`UPDATE trust_current SET tier='NEW' WHERE contributor_ref=$1`, "token-"+stopped.ContributorID)
	for visit, action := range map[string]app.Action{refusal: app.Reject, fraud: app.Fraud} {
		if _, err := w.decide(app.Decision{VisitID: visit, Action: action}); err != nil {
			t.Fatal(err)
		}
	}
	w.exec(`UPDATE community_observations SET hidden_at=now() WHERE id=$1`, unseen.prices["GASOLINE_REGULAR"])
	w.exec(`UPDATE community_observations SET deleted_at=now() WHERE id=$1`, gone.prices["GASOLINE_REGULAR"])
	w.decision(wrong.prices["GASOLINE_REGULAR"], "REJECTED", 2)
	// The confirming visits without a price or of a blocked driver close too.
	if result := w.release(); result != (app.ReleaseResult{Credited: 1, Closed: 4}) {
		t.Fatalf("early confirmation: %+v", result)
	}
	w.expect(confirmed, "CREDITED 20 - NONE {}")
	if !read[bool](w, `SELECT confirmed_at IS NOT NULL FROM coin_visits WHERE id=$1`, confirmed) {
		t.Fatal("confirmation not recorded")
	}
	for name, visit := range map[string]string{
		"own photo": self, "another price": other, "far": far, "copied photo": copied, "rejected": rejected, "fraud": cheated,
		"another photo of the same fraud": swept,
		"suspended":                       paused, "blocked": barred, "blocked after the settlement": later, "hidden price": hidden, "deleted price": deleted,
		"price no longer valid": withdrawn, "similar photo without an approval": checked,
	} {
		if state := read[string](w, `SELECT state FROM coin_visits WHERE id=$1`, visit); state != "PENDING" {
			t.Errorf("%s released the coins: %s", name, state)
		}
	}
	if _, err := w.decide(app.Decision{VisitID: alike, Action: app.Approve}); err != nil {
		t.Fatal(err)
	}
	w.release()
	w.expect(checked, "CREDITED 20 - NONE {}")
	w.audit()
}

// B-BR-COIN-10, -11, -13, BUC-COIN-05: the review of a person and the end of
// the photo.
func TestReviewDecisions(t *testing.T) {
	w := newWorld(t)
	newcomer := func() (app.Principal, string) {
		p := w.member()
		return p, w.visit(shot{who: p, station: w.station()})
	}
	ana, approved := newcomer()
	_, rejected := newcomer()
	_, late := newcomer()
	pinless := w.visit(shot{who: w.trusted(), station: w.station(), presence: "NO_PIN"})
	if _, err := w.decide(app.Decision{VisitID: approved, Action: app.Approve}); !errors.Is(err, domain.ErrVisitClosed) {
		t.Fatalf("decided before the settlement: %v", err)
	}
	w.settle()
	if _, err := w.decide(app.Decision{VisitID: approved, Action: app.Approve, ReviewerAccountID: ana.AccountID}); !errors.Is(err, domain.ErrOwnVisit) {
		t.Fatalf("own visit: %v", err)
	}
	if _, err := w.decide(app.Decision{VisitID: newID(t), Action: app.Approve}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown visit: %v", err)
	}
	if _, err := w.decide(app.Decision{VisitID: approved, Action: "PAY"}); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("unknown action: %v", err)
	}
	if result, err := w.decide(app.Decision{VisitID: approved, Action: app.Approve}); err != nil || result.AccountID != ana.AccountID || result.ClosedVisits != 0 {
		t.Fatalf("approve: %+v %v", result, err)
	}
	if _, err := w.decide(app.Decision{VisitID: approved, Action: app.Approve}); !errors.Is(err, domain.ErrReviewNotReady) {
		t.Fatalf("approved twice: %v", err)
	}
	if result, err := w.decide(app.Decision{VisitID: rejected, Action: app.Reject}); err != nil || result.ClosedVisits != 1 || result.Suspended || result.ReversedCoins != 0 {
		t.Fatalf("reject: %+v %v", result, err)
	}
	w.expect(rejected, "CLOSED 0 rejected REJECTED {new-member}")
	if _, err := w.decide(app.Decision{VisitID: rejected, Action: app.Approve}); !errors.Is(err, domain.ErrVisitClosed) {
		t.Fatalf("a closed visit reopened: %v", err)
	}
	// The caller's rollback undoes the decision together with its audit.
	failure := errors.New("audit failed")
	err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		if _, err := w.service.Decide(t.Context(), tx, app.Decision{VisitID: late, Action: app.Reject, Reviewer: "owner"}); err != nil {
			t.Error(err)
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	w.expect(late, "PENDING 20 - WAITING {new-member}")

	// The photo leaves 22 hours after the upload: the pinless visit
	// closes, the newcomer's keeps waiting for its 48 hours.
	w.at(noon.Add(24 * time.Hour))
	if _, err := w.decide(app.Decision{VisitID: late, Action: app.Approve}); !errors.Is(err, domain.ErrReviewNotReady) {
		t.Fatalf("approved without a photo: %v", err)
	}
	if result := w.release(); result != (app.ReleaseResult{Closed: 1, ReviewsEnded: 2}) {
		t.Fatalf("after the photo: %+v", result)
	}
	w.expect(pinless, "CLOSED 0 review-expired EXPIRED {no-station-pin}")
	w.expect(late, "PENDING 20 - EXPIRED {new-member}")
	w.at(noon.Add(48 * time.Hour))
	if result := w.release(); result != (app.ReleaseResult{Credited: 2}) {
		t.Fatalf("release: %+v", result)
	}
	w.expect(approved, "CREDITED 20 - APPROVED {new-member}")
	if n := read[int](w, `SELECT count(*) FROM coin_visits v JOIN coin_visits l ON l.account_id=v.account_id WHERE l.id=$1 AND v.review_state='APPROVED'`, late); n != 0 {
		t.Fatal("an expired review counted as approved")
	}
	w.audit()
}

// B-BR-COIN-13: fraud closes everything that waits, takes the balance back
// and suspends; Premium that was already received stays.
func TestFraudClosesReversesAndSuspends(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	p := w.rich()
	w.oldVisit(p, noon.Add(-18*day), 20)
	done, err := w.service.Redeem(ctx, p, newID(t), domain.OfferWeek)
	if err != nil || done.Balance != 20 {
		t.Fatalf("exchange: %+v %v", done, err)
	}
	pending := w.visit(shot{who: p, station: w.station(), presence: "NO_PIN"})
	w.settle()
	second := w.visit(shot{who: p, station: w.station(), at: w.now()})
	result, err := w.decide(app.Decision{VisitID: pending, Action: app.Fraud, SuspendDays: 30, Reviewer: "member:synthetic"})
	until := w.now().Add(30 * day)
	if err != nil || result.ClosedVisits != 2 || result.ReversedCoins != 20 || !result.Suspended || !result.SuspendedUntil.Equal(until) {
		t.Fatalf("fraud: %+v %v", result, err)
	}
	w.expect(pending, "CLOSED 0 fraud FRAUD {no-station-pin}")
	w.expect(second, "CLOSED 0 fraud NONE {}")
	wallet, err := w.service.Wallet(ctx, p)
	if err != nil || wallet.Balance != 0 || !wallet.Membership.Suspended || !wallet.Membership.SuspendedTill.Equal(until) ||
		wallet.PremiumUntil == nil || !wallet.PremiumUntil.Equal(done.PremiumUntil) || wallet.Offers[0].Reason != domain.ExchangeSuspended {
		t.Fatalf("wallet after fraud: %+v %v", wallet, err)
	}
	if _, err := w.decide(app.Decision{VisitID: pending, Action: app.Fraud}); !errors.Is(err, domain.ErrVisitClosed) {
		t.Fatalf("marked twice: %v", err)
	}
	if _, err := w.service.Redeem(ctx, p, newID(t), domain.OfferWeek); !refusedWith(err, domain.ExchangeSuspended) {
		t.Fatalf("exchange while suspended: %v", err)
	}
	// Leaving and joining again does not lift it; the team does.
	if _, err := w.service.Leave(ctx, p); err != nil {
		t.Fatal(err)
	}
	if view, err := w.service.Join(ctx, p, newID(t), terms); err != nil || !view.Suspended {
		t.Fatalf("rejoin: %+v %v", view, err)
	}
	if err := w.setSuspension(app.SuspensionChange{AccountID: p.AccountID, ReviewerAccountID: p.AccountID, Lift: true}); !errors.Is(err, domain.ErrOwnVisit) {
		t.Fatalf("lifted their own suspension: %v", err)
	}
	if err := w.setSuspension(app.SuspensionChange{AccountID: w.driver().AccountID, Days: 1}); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("suspended an account outside the program: %v", err)
	}
	if err := w.setSuspension(app.SuspensionChange{AccountID: p.AccountID, Lift: true}); err != nil {
		t.Fatal(err)
	}
	if wallet, err := w.service.Wallet(ctx, p); err != nil || wallet.Membership.Suspended {
		t.Fatalf("lifted: %+v %v", wallet, err)
	}
	w.audit()
}

// Many workers release the same visits at once and each is paid once.
func TestConcurrentReleaseCreditsOnce(t *testing.T) {
	w := newWorld(t)
	p := w.trusted()
	for range 3 {
		w.visit(shot{who: p, station: w.station()})
	}
	w.settle()
	w.at(noon.Add(48 * time.Hour))
	var credited atomic.Int64
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for range 5 {
				result, err := w.service.Release(context.Background(), 100)
				if err != nil {
					t.Error(err)
				}
				credited.Add(int64(result.Credited))
			}
		})
	}
	group.Wait()
	credited.Add(int64(w.release().Credited))
	if credited.Load() != 3 || w.balance(p) != 60 || read[int](w, `SELECT count(*) FROM coin_ledger WHERE account_id=$1`, p.AccountID) != 3 {
		t.Fatalf("credited %d, balance %d", credited.Load(), w.balance(p))
	}
	w.audit()
}

// B-BR-COIN-20: 90 days later the visit forgets where it was made, and a
// visit that still waited closes with zero coins.
func TestForgetKeepsOnlyAmountsAndDays(t *testing.T) {
	w := newWorld(t)
	p := w.trusted()
	paid := w.visit(shot{who: p, station: w.station()})
	stuck := w.store(shot{who: p, station: w.station()})
	if _, err := w.record(stuck.prices["GASOLINE_REGULAR"]); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.dispute(stuck.prices["GASOLINE_REGULAR"], "OTHER")
	w.at(noon.Add(48 * time.Hour))
	w.release()
	w.at(noon.Add(90*day - time.Second))
	if n, err := w.service.Forget(t.Context(), 100); err != nil || n != 0 {
		t.Fatalf("forgot early: %d %v", n, err)
	}
	w.at(noon.Add(90 * day))
	if n, err := w.service.Forget(t.Context(), 100); err != nil || n != 2 {
		t.Fatalf("forget: %d %v", n, err)
	}
	w.expect(paid, "CREDITED 20 - NONE {}")
	if left := read[int](w, `SELECT count(*) FROM coin_visits WHERE station_id IS NOT NULL OR capture_id IS NOT NULL`); left != 0 {
		t.Fatalf("%d visits still name a station", left)
	}
	if n := read[int](w, `SELECT count(*) FROM coin_visits WHERE reason='expired'`); n != 1 {
		t.Fatalf("%d waiting visits closed", n)
	}
	visits, err := w.service.Visits(t.Context(), p, app.VisitCursor{}, 100)
	if err != nil || len(visits) != 7 || visits[0].StationID != "" || visits[0].StationName != "" {
		t.Fatalf("visits after forgetting: %+v %v", visits, err)
	}
	if w.balance(p) != 20 {
		t.Fatal("forgetting changed the balance")
	}
	w.audit()
}

// The registry of repeated photos ends (B-BR-C03): a visit that was paid, one
// that waits for its release and one that waits for a review do the same with
// the record of their photo as without it.
func TestVisitsDoNotNeedTheRecordOfThePhoto(t *testing.T) {
	for _, kept := range []bool{true, false} {
		w := newWorld(t)
		p, newcomer := w.trusted(), w.member()
		board := w.store(shot{who: p, station: w.station()})
		if created, err := w.record(board.prices["GASOLINE_REGULAR"]); err != nil || !created {
			t.Fatal(created, err)
		}
		paid := read[string](w, `SELECT id::text FROM coin_visits WHERE capture_id=$1`, board.capture)
		w.settle()
		w.at(noon.Add(48 * time.Hour))
		if result := w.release(); result != (app.ReleaseResult{Credited: 1}) {
			t.Fatalf("release: %+v", result)
		}
		later := w.now()
		pending := w.visit(shot{who: p, station: w.station()})
		reviewed := w.visit(shot{who: newcomer, station: w.station()})
		w.settle()
		for _, capture := range read[[]string](w, `SELECT array_agg(capture_id::text) FROM coin_visits WHERE capture_id IS NOT NULL`) {
			w.purge(capture)
		}
		if !kept {
			w.exec(`DELETE FROM evidence_objects`)
			w.exec(`DELETE FROM evidence_final_outputs`)
		}
		if created, err := w.record(board.prices["GASOLINE_REGULAR"]); err != nil || created {
			t.Errorf("record kept %v: the same price made a second visit: %v %v", kept, created, err)
		}
		if _, err := w.decide(app.Decision{VisitID: reviewed, Action: app.Approve}); !errors.Is(err, domain.ErrReviewNotReady) {
			t.Errorf("record kept %v: approved without a photo: %v", kept, err)
		}
		if result := w.release(); result != (app.ReleaseResult{}) || w.balance(p) != 20 {
			t.Errorf("record kept %v: %+v, balance %d", kept, result, w.balance(p))
		}
		w.at(later.Add(48 * time.Hour))
		w.release()
		w.release()
		w.expect(paid, "CREDITED 20 - NONE {}")
		w.expect(pending, "CREDITED 20 - NONE {}")
		w.expect(reviewed, "CREDITED 20 - EXPIRED {new-member}")
		if entries := read[int](w, `SELECT count(*) FROM coin_ledger`); entries != 3 || w.balance(p) != 40 || w.balance(newcomer) != 20 {
			t.Errorf("record kept %v: %d entries, balances %d and %d", kept, entries, w.balance(p), w.balance(newcomer))
		}
		w.audit()
	}
}

// A random history of every command keeps the ledger and the balance equal.
func TestLedgerEqualsBalanceAfterRandomHistory(t *testing.T) {
	w := newWorld(t)
	seed := uint64(time.Now().UnixNano())
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 7))
	drivers := []app.Principal{w.rich(), w.rich(), w.trusted(), w.member()}
	stations := []string{w.station(), w.station(), w.station(), w.station(), w.station()}
	for step := range 160 {
		w.at(w.now().Add(time.Duration(1+r.IntN(300)) * time.Minute))
		p := drivers[r.IntN(len(drivers))]
		var err error
		switch r.IntN(8) {
		case 0, 1, 2:
			w.visit(shot{who: p, station: stations[r.IntN(len(stations))], prices: map[string]int64{"GASOLINE_REGULAR": 5990 + int64(r.IntN(3))*10}})
		case 3:
			_, err = w.service.Settle(t.Context(), 100)
		case 4:
			_, err = w.service.Release(t.Context(), 100)
		case 5:
			_, err = w.service.Redeem(t.Context(), p, newID(t), domain.OfferWeek)
			var refusal *app.ExchangeRefusal
			if errors.As(err, &refusal) {
				err = nil
			}
		case 6:
			visit := read[string](w, `SELECT COALESCE((SELECT id::text FROM coin_visits WHERE review_state='WAITING' ORDER BY id LIMIT 1),'')`)
			if visit != "" {
				action := []app.Action{app.Approve, app.Approve, app.Approve, app.Reject, app.Fraud}[r.IntN(5)]
				days := 0
				if action == app.Fraud {
					days = 1
				}
				if _, err = w.decide(app.Decision{VisitID: visit, Action: action, SuspendDays: days}); errors.Is(err, domain.ErrReviewNotReady) {
					err = nil
				}
			}
		case 7:
			_, err = w.service.Forget(t.Context(), 100)
		}
		if err != nil {
			t.Fatalf("step %d: %v", step, err)
		}
		w.audit()
	}
	t.Logf("history: %s", read[string](w, `SELECT COALESCE(string_agg(kind||' '||n, ', '),'empty') FROM (SELECT kind,count(*) AS n FROM coin_ledger GROUP BY kind) k`))
	if over := read[int](w, `SELECT count(*) FROM (SELECT 1 FROM coin_visits WHERE state IN ('PENDING','CREDITED') GROUP BY account_id,coin_week HAVING sum(coins)>100) x`); over != 0 {
		t.Fatalf("%d weeks over the limit", over)
	}
}

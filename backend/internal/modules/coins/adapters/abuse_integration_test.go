//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
)

// board stores and records one photographed gasoline price.
func (w *world) board(s shot) (sent, string) {
	w.Helper()
	photo := w.store(s)
	for _, price := range photo.prices {
		if _, err := w.record(price); err != nil {
			w.Fatal(err)
		}
	}
	return photo, read[string](w, `SELECT id::text FROM coin_visits WHERE capture_id=$1`, photo.capture)
}

// B-BR-COIN-11: the review lasts as long as the stored photo, whatever the
// age of the receipt, and an approval needs the photo.
func TestReviewLastsAsLongAsThePhoto(t *testing.T) {
	if domain.PhotoCleanupMargin != evidence.CleanupMargin || domain.PhotoReviewWindow >= evidence.CopyRetention-evidence.CleanupMargin {
		t.Fatal("the coins do not know when the evidence module deletes a photo")
	}
	w := newWorld(t)
	w.at(noon.Add(-2 * day))
	patient := w.member()
	w.at(noon)
	// Asked for the receipt almost a day before: the photo is new all the same.
	oldReceipt, old := w.board(shot{who: patient, station: w.station(), issued: noon.Add(-23*time.Hour - 55*time.Minute)})
	_, usual := w.board(shot{who: w.member(), station: w.station()})
	early, removed := w.board(shot{who: w.member(), station: w.station(), presence: "NO_PIN"})
	for _, visit := range []string{old, usual, removed} {
		if got := read[time.Time](w, `SELECT review_deadline FROM coin_visits WHERE id=$1`, visit); !got.Equal(noon.Add(22 * time.Hour)) {
			t.Fatalf("review until %s, but the cleanup starts at %s", got, noon.Add(22*time.Hour))
		}
	}
	w.settle()
	w.expect(old, "PENDING 20 - WAITING {new-member}")
	if _, err := w.decide(app.Decision{VisitID: old, Action: app.Approve}); err != nil {
		t.Fatalf("a photo that exists cannot be approved: %v", err)
	}
	// The photo of a visit may leave before its time.
	w.purge(early.capture)
	if _, err := w.decide(app.Decision{VisitID: removed, Action: app.Approve}); !errors.Is(err, domain.ErrReviewNotReady) {
		t.Fatalf("approved without a photo: %v", err)
	}
	if _, err := w.decide(app.Decision{VisitID: removed, Action: app.Reject}); err != nil {
		t.Fatalf("a mistake can still be closed: %v", err)
	}
	w.at(noon.Add(22 * time.Hour))
	w.purge(oldReceipt.capture)
	if _, err := w.decide(app.Decision{VisitID: usual, Action: app.Approve}); !errors.Is(err, domain.ErrReviewNotReady) {
		t.Fatalf("approved while the cleanup runs: %v", err)
	}
	// The team had its time: the delay is not the driver's fault.
	if result := w.release(); result != (app.ReleaseResult{ReviewsEnded: 1}) {
		t.Fatalf("after the photo: %+v", result)
	}
	w.expect(usual, "PENDING 20 - EXPIRED {new-member}")
}

// B-BR-COIN-11: a driver who uploads first and sends the prices when the photo
// is almost gone does not escape the review.
func TestLateSubmissionNeverEscapesTheReview(t *testing.T) {
	w := newWorld(t)
	w.at(noon.Add(-2 * day))
	p := w.member()
	for i := range 5 {
		w.at(noon.Add(time.Duration(i) * day))
		w.visit(shot{who: p, station: w.station(), uploaded: w.now().Add(-21*time.Hour - 45*time.Minute), issued: w.now().Add(-23 * time.Hour)})
		w.settle()
		w.release()
	}
	w.at(noon.Add(7 * day))
	w.release()
	if n := read[int](w, `SELECT count(*) FROM coin_visits WHERE state='CLOSED' AND reason='review-expired' AND review_state='EXPIRED'`); n != 5 || w.balance(p) != 0 {
		t.Fatalf("%d visits closed, balance %d, and nobody could review one", n, w.balance(p))
	}
	if _, err := w.service.Redeem(t.Context(), p, newID(t), domain.OfferWeek); err == nil {
		t.Fatal("Premium without a single review")
	}
	w.audit()
}

// B-BR-COIN-07, -12, -15: a block after the settlement stops the coins that
// wait and the exchange, and takes nothing from the balance.
func TestBlockedDriverIsNotPaid(t *testing.T) {
	w := newWorld(t)
	p := w.rich()
	settled := w.visit(shot{who: w.trusted(), station: w.station()})
	waiting := w.visit(shot{who: p, station: w.station(), presence: "NO_PIN"})
	w.settle()
	owner := read[string](w, `SELECT account_id::text FROM coin_visits WHERE id=$1`, settled)
	w.block(app.Principal{ContributorID: read[string](w, `SELECT contributor_id FROM account_contributor_bindings WHERE account_id=$1`, owner)})
	w.block(p)
	if result := w.release(); result != (app.ReleaseResult{Closed: 2}) {
		t.Fatalf("release: %+v", result)
	}
	w.expect(settled, "CLOSED 0 blocked NONE {}")
	w.expect(waiting, "CLOSED 0 blocked EXPIRED {no-station-pin}")
	if _, err := w.service.Redeem(t.Context(), p, newID(t), domain.OfferWeek); !refusedWith(err, domain.ExchangeSuspended) {
		t.Fatalf("exchange of a blocked driver: %v", err)
	}
	w.exec(`UPDATE trust_current SET tier='NEW'`)
	if done, err := w.service.Redeem(t.Context(), p, newID(t), domain.OfferWeek); err != nil || done.Balance != 0 {
		t.Fatalf("exchange after the block: %+v %v", done, err)
	}
	w.audit()
}

// B-BR-COIN-01: leaving stops earning at once. What was already recorded
// finishes; joining again does not bring the old receipt back.
func TestLeavingStopsNewVisits(t *testing.T) {
	w := newWorld(t)
	p := w.trusted()
	recorded := w.visit(shot{who: p, station: w.station()})
	left := noon.Add(time.Hour)
	receipt := w.store(shot{who: p, station: w.station(), issued: noon, at: noon.Add(3 * time.Hour)})
	w.at(left)
	if _, err := w.service.Leave(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	w.at(noon.Add(3 * time.Hour))
	for range 2 {
		if created, err := w.record(receipt.prices["GASOLINE_REGULAR"]); err != nil || created {
			t.Fatalf("a price after leaving made a visit: %v %v", created, err)
		}
		if _, err := w.service.Join(t.Context(), p, newID(t), terms); err != nil {
			t.Fatal(err)
		}
	}
	w.settle()
	w.at(noon.Add(48 * time.Hour))
	w.release()
	w.expect(recorded, "CREDITED 20 - NONE {}")
}

// B-BR-COIN-08: a wrong price typed before the photo does not turn a repeated
// price into a change.
func TestTypedPriceMakesNoChange(t *testing.T) {
	w := newWorld(t)
	p, other, friend := w.trusted(), w.driver(), w.driver()
	visits := map[string]string{}
	for _, planter := range []string{"nobody", "own", "friend"} {
		station := w.station()
		w.typed(other.ContributorID, station, 5990, noon.Add(-3*time.Hour))
		w.typed(w.driver().ContributorID, station, 5990, noon.Add(-2*time.Hour))
		switch planter {
		case "own":
			w.typed(p.ContributorID, station, 6090, noon.Add(-5*time.Minute))
		case "friend":
			w.typed(friend.ContributorID, station, 6090, noon.Add(-5*time.Minute))
		}
		visits[planter] = w.visit(shot{who: p, station: station})
	}
	w.settle()
	for planter, visit := range visits {
		if got := read[string](w, `SELECT concat_ws(' ',state,coins,reason) FROM coin_visits WHERE id=$1`, visit); got != "CLOSED 0 recent-price" {
			t.Errorf("wrong price of %s: %s", planter, got)
		}
	}
	// The photo of an earlier visit is a real earlier price of the same driver.
	station := w.station()
	w.store(shot{who: p, station: station, at: noon.Add(-day)})
	changed := w.visit(shot{who: p, station: station, prices: map[string]int64{"GASOLINE_REGULAR": 6190}})
	w.settle()
	w.expect(changed, "PENDING 10 - NONE {}")
}

// waitingLock waits until another connection of the test database waits for a
// row lock.
func (w *world) waitingLock() {
	w.Helper()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if read[int](w, `SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'`) > 0 {
			return
		}
	}
	w.Fatal("nobody waited for the lock")
}

// B-BR-COIN-13, -15: a command that waited behind the suspension obeys it,
// although its clock was read before.
func TestSuspensionBeatsAnEarlierClock(t *testing.T) {
	w := newWorld(t)
	p, driver := w.rich(), w.trusted()
	visit := w.visit(shot{who: driver, station: w.station()})
	w.settle()
	due := noon.Add(48 * time.Hour)
	w.at(due)
	done := make(chan error, 1)
	err := pgx.BeginFunc(t.Context(), w.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), `SELECT 1 FROM accounts WHERE id=$1 FOR UPDATE`, p.AccountID); err != nil {
			return err
		}
		go func() {
			_, err := w.service.Redeem(context.Background(), p, "11111111-1111-4111-8111-111111111111", domain.OfferWeek)
			done <- err
		}()
		w.waitingLock()
		w.at(due.Add(300 * time.Millisecond))
		return w.service.SetSuspension(t.Context(), tx, app.SuspensionChange{AccountID: p.AccountID, Days: 1})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; !refusedWith(err, domain.ExchangeSuspended) || w.balance(p) != 100 {
		t.Fatalf("exchange on a suspended account: %v, balance %d", err, w.balance(p))
	}
	// A pass of the worker reads its clock once for all its visits.
	if err := w.setSuspension(app.SuspensionChange{AccountID: driver.AccountID}); err != nil {
		t.Fatal(err)
	}
	w.at(due)
	if result := w.release(); result != (app.ReleaseResult{}) {
		t.Fatalf("release on a suspended account: %+v", result)
	}
	w.expect(visit, "PENDING 20 - NONE {}")
	w.audit()
}

// B-BR-COIN-07, -13: a suspension covers what was made during it, also after
// the team ended or replaced it.
func TestSuspensionCoversWhatWasMadeDuringIt(t *testing.T) {
	w := newWorld(t)
	suspend := func(p app.Principal, c app.SuspensionChange) {
		t.Helper()
		c.AccountID = p.AccountID
		if err := w.setSuspension(c); err != nil {
			t.Fatal(err)
		}
	}
	lifted, replaced, ended, same := w.trusted(), w.trusted(), w.trusted(), w.trusted()
	before := w.visit(shot{who: lifted, station: w.station(), at: noon.Add(-time.Second)})
	for _, p := range []app.Principal{lifted, replaced, same} {
		suspend(p, app.SuspensionChange{Days: 7})
	}
	suspend(same, app.SuspensionChange{Lift: true}) // in the same instant
	suspend(ended, app.SuspensionChange{Days: 1})
	w.at(noon.Add(time.Minute))
	during := w.visit(shot{who: lifted, station: w.station()})
	across := w.visit(shot{who: replaced, station: w.station()})
	free := w.visit(shot{who: same, station: w.station()})
	w.at(noon.Add(2 * time.Minute))
	suspend(replaced, app.SuspensionChange{Days: 1})
	w.at(noon.Add(3 * time.Minute))
	for range 2 { // repeating it changes nothing
		suspend(lifted, app.SuspensionChange{Lift: true})
		suspend(replaced, app.SuspensionChange{Lift: true})
	}
	w.at(noon.Add(4 * time.Minute))
	after := w.visit(shot{who: lifted, station: w.station()})
	w.at(noon.Add(day - time.Minute))
	atTheEnd := w.visit(shot{who: ended, station: w.station()})
	w.settle()
	w.expect(before, "PENDING 20 - NONE {}")
	w.expect(during, "CLOSED 0 suspended NONE {}")
	w.expect(across, "CLOSED 0 suspended NONE {}")
	w.expect(free, "PENDING 20 - NONE {}")
	w.expect(after, "PENDING 20 - NONE {}")
	w.expect(atTheEnd, "CLOSED 0 suspended NONE {}")
	if n := read[int](w, `SELECT count(*) FROM coin_accounts WHERE account_id=$1 AND suspended_at=$2 AND suspended_until=$3`, lifted.AccountID, noon, noon.Add(3*time.Minute)); n != 1 {
		t.Fatal("the end of the suspension was not recorded")
	}
	if view, err := w.service.Leave(t.Context(), lifted); err != nil || view.Suspended {
		t.Fatalf("lifted: %+v %v", view, err)
	}
}

// B-BR-COIN-13: marking fraud never shortens a suspension in force.
func TestFraudKeepsTheLongerSuspension(t *testing.T) {
	w := newWorld(t)
	for _, tc := range []struct{ now, fraud, want int }{{0, 1, 0}, {30, 1, 30}, {1, 30, 30}, {30, 0, 0}} {
		p := w.trusted()
		visit := w.visit(shot{who: p, station: w.station(), presence: "NO_PIN"})
		w.settle()
		if err := w.setSuspension(app.SuspensionChange{AccountID: p.AccountID, Days: tc.now}); err != nil {
			t.Fatal(err)
		}
		result, err := w.decide(app.Decision{VisitID: visit, Action: app.Fraud, SuspendDays: tc.fraud})
		if err != nil || !result.Suspended {
			t.Fatalf("%+v: %+v %v", tc, result, err)
		}
		if tc.want == 0 && result.SuspendedUntil != nil || tc.want > 0 && (result.SuspendedUntil == nil || !result.SuspendedUntil.Equal(w.now().Add(time.Duration(tc.want)*day))) {
			t.Errorf("%+v: until %v", tc, result.SuspendedUntil)
		}
	}
}

// B-BR-COIN-10, -11: reviews that nobody made never end the first reviews.
func TestExpiredReviewsDoNotCountAsApproved(t *testing.T) {
	w := newWorld(t)
	p := w.member()
	for i := range domain.ReviewedVisits {
		w.oldVisit(p, noon.Add(-time.Duration(20+i)*day), 0)
	}
	w.exec(`UPDATE coin_visits SET review_state='EXPIRED', decided_at=NULL, decided_by=NULL WHERE account_id=$1`, p.AccountID)
	next := w.visit(shot{who: p, station: w.station()})
	w.settle()
	w.expect(next, "PENDING 20 - WAITING {new-member}")
}

// B-BR-COIN-12: a report made after an older case was closed holds the coins.
func TestNewDisputeHoldsAfterAClosedCase(t *testing.T) {
	w := newWorld(t)
	photo, visit := w.board(shot{who: w.trusted(), station: w.station()})
	w.settle()
	price := photo.prices["GASOLINE_REGULAR"]
	w.closeCase(w.dispute(price, "WRONG_STATION"))
	w.at(noon.Add(time.Hour))
	w.exec(`INSERT INTO community_disputes(id,target_observation_id,contributor_ref,client_submission_id,reason,received_at,policy_version)
		VALUES($1::uuid,$2,'token-second',$1::text,'WRONG_PRODUCT',$3,'v1')`, newID(t), price, w.now())
	w.at(noon.Add(48 * time.Hour))
	if result := w.release(); result != (app.ReleaseResult{}) {
		t.Fatalf("released with an open report: %+v", result)
	}
	w.expect(visit, "PENDING 20 - NONE {}")
}

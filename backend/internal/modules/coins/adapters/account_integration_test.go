//go:build integration

package adapters_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
)

// B-BR-COIN-01, -03: only the contributor of a joined, active account gets a
// presence band, and leaving stops it at once.
func TestJoinedContributor(t *testing.T) {
	w := newWorld(t)
	joined := func(contributor string) bool {
		t.Helper()
		ok, err := w.service.Store.Joined(context.Background(), contributor)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	member, outsider, gone := w.member(), w.driver(), w.member()
	anonymous := newID(w)
	w.contributor(anonymous)
	if !joined(member.ContributorID) || joined(outsider.ContributorID) || joined(anonymous) || joined(newID(w)) {
		t.Fatal("wrong members")
	}
	if _, err := w.service.Leave(context.Background(), member); err != nil {
		t.Fatal(err)
	}
	w.exec(`UPDATE accounts SET status='suspended' WHERE id=$1`, gone.AccountID)
	if joined(member.ContributorID) || joined(gone.ContributorID) {
		t.Fatal("an account that left or is suspended still sends its place")
	}
}

// B-BR-COIN-20: the export holds everything kept about the account, only of
// that account, and neither digests nor review flags.
func TestAccountDataExport(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	p, other := w.rich(), w.rich()
	station := w.station()
	w.visit(shot{who: p, station: station, external: true})
	if _, err := w.service.Redeem(ctx, p, newID(w), domain.OfferWeek); err != nil {
		t.Fatal(err)
	}
	data, err := w.service.AccountData(ctx, p.ContributorID)
	if err != nil || data == nil {
		t.Fatal(data, err)
	}
	if data.Balance != 0 || len(data.Ledger) != 6 || len(data.Visits) != 6 || len(data.Installations) != 1 || data.Truncated ||
		!data.Membership.Joined || data.TermsAcceptedAt.IsZero() || data.LeftAt != nil {
		t.Fatalf("export: %+v", data)
	}
	if newest := data.Visits[0]; newest.StationID != station || newest.Presence != domain.Near || !newest.ExternalCamera {
		t.Fatalf("newest visit: %+v", newest)
	}
	sum := 0
	for _, entry := range data.Ledger {
		sum += entry.Coins
	}
	if sum != data.Balance {
		t.Fatalf("the exported entries give %d", sum)
	}
	raw, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	digest := read[string](w, `SELECT installation_digest FROM coin_installations WHERE account_id=$1`, p.AccountID)
	for _, hidden := range []string{digest, "flags", "new-member", other.AccountID, p.AccountID} {
		if strings.Contains(string(raw), hidden) {
			t.Fatalf("the export shows %q", hidden)
		}
	}

	outsider := w.driver()
	if data, err := w.service.AccountData(ctx, outsider.ContributorID); err != nil || data != nil {
		t.Fatalf("an account without the program: %+v %v", data, err)
	}
	// Leaving keeps the balance, so the export keeps the data, also while the
	// program is off.
	if _, err := w.service.Leave(ctx, other); err != nil {
		t.Fatal(err)
	}
	w.service.Enabled = false
	if data, err := w.service.AccountData(ctx, other.ContributorID); err != nil || data == nil || data.LeftAt == nil || data.Balance != 100 {
		t.Fatalf("after leaving: %+v %v", data, err)
	}
	w.exec(`UPDATE accounts SET status='deleted' WHERE id=$1`, other.AccountID)
	if data, err := w.service.AccountData(ctx, other.ContributorID); err != nil || data != nil {
		t.Fatalf("after deletion: %+v %v", data, err)
	}
}

// B-BR-COIN-20: a long history is cut and says so, so the archive never fails
// for its size.
func TestAccountDataIsBounded(t *testing.T) {
	w := newWorld(t)
	p := w.member()
	w.exec(`INSERT INTO coin_visits(id,account_id,received_at,coin_day,coin_week,presence,external_camera,state,reason,
			review_deadline,settle_after,settled_at,release_at,closed_at)
		SELECT gen_random_uuid(),$1,$2::timestamptz-n*interval '1 minute','2026-12-21','2026-12-21','FAR',false,'CLOSED','too-far',
			$2,$2,$2,$2::timestamptz+interval '48 hours',$2 FROM generate_series(1,1001) n`, p.AccountID, noon)
	data, err := w.service.AccountData(context.Background(), p.ContributorID)
	if err != nil || !data.Truncated || len(data.Visits) != 1000 || !data.Visits[0].ReceivedAt.Equal(noon.Add(-time.Minute)) {
		t.Fatalf("bounded export: %v", err)
	}
}

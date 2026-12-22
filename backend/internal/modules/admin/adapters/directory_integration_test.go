//go:build integration

package adapters

import (
	"errors"
	"testing"
	"time"

	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/admin/domain"
)

// B-BR-ADM-13 and BUC-ADM-13.
func TestDirectoryStatusAccessSearchAndTies(t *testing.T) {
	store, service, session, owner := grantService(t)
	ctx := t.Context()
	suspended, deleted, expired, paid := newUUIDForTest(t), newUUIDForTest(t), newUUIDForTest(t), newUUIDForTest(t)
	if _, err := store.Pool.Exec(ctx, `INSERT INTO accounts (id, alias, display_name, status) VALUES
		($1,'test-suspended',NULL,'suspended'),($2,'test-deleted',NULL,'deleted'),
		($3,'test-lapsed',NULL,'active'),($4,'test-paid','Synthetic Display','active')`, suspended, deleted, expired, paid); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, "UPDATE accounts SET created_at = statement_timestamp()"); err != nil {
		t.Fatal(err)
	}
	address := "synthetic" + "@example.invalid"
	if _, err := store.Pool.Exec(ctx, "INSERT INTO account_addresses(address_hash,account_id) VALUES($1,$2)", accountdomain.AddressHash(address), owner); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Pool.Exec(ctx, `INSERT INTO entitlement_grants
		(id,account_id,tier,policy_version,state,start_at,end_at,reason)
		VALUES ($1,$2,'PRO',1,'ACTIVE',statement_timestamp()-interval '2 days',statement_timestamp()-interval '1 day','synthetic expired grant')`, newUUIDForTest(t), expired); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateGrant(ctx, session, grantInput(owner, "CONTRIBUTOR", "synthetic contributor grant", newUUIDForTest(t))); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	addStorePurchase(t, store, paid, "b", "test", now.Add(time.Hour), now.Add(-time.Minute))
	addStorePurchase(t, store, owner, "a", "test", now.Add(time.Hour), now.Add(-time.Minute))
	addStorePurchase(t, store, expired, "c", "test", now.Add(time.Hour), now.Add(-16*time.Minute))
	page := app.AccountFilter{Limit: 2}
	seen := make(map[string]bool)
	for {
		rows, err := service.ListAccounts(ctx, page)
		if err != nil || len(rows) > 2 {
			t.Fatalf("pagination len=%d err=%v", len(rows), err)
		}
		for _, row := range rows {
			if seen[row.ID] || row.Granted != (row.ID == owner) || row.Paid != (row.ID == owner || row.ID == paid) {
				t.Fatalf("duplicate or incorrect access for account %s", row.ID)
			}
			seen[row.ID] = true
			page.BeforeID, page.BeforeCreated = row.ID, row.CreatedAt
		}
		if len(rows) < 2 {
			break
		}
	}
	if len(seen) != 5 {
		t.Fatalf("got %d accounts", len(seen))
	}
	for _, tc := range []struct {
		q, status, access string
		want              int
	}{
		{"", "", "none", 3}, {"", "active", "none", 1}, {"", "", "granted", 1}, {"", "", "paid", 2},
		{"", "deleted", "", 1}, {"", "suspended", "", 1}, {"test-", "active", "", 2},
		{owner, "", "granted", 1}, {address, "", "", 1}, {"synthetic dis", "", "paid", 1},
		{"te%", "", "", 0}, {"te_", "", "", 0}, {"' OR 1=1 --", "", "", 0},
	} {
		rows, err := service.ListAccounts(ctx, app.AccountFilter{Query: tc.q, Status: tc.status, Access: tc.access, Limit: 20})
		if err != nil || len(rows) != tc.want {
			t.Fatalf("filter=%+v got=%d err=%v", tc, len(rows), err)
		}
	}
}

// B-BR-ADM-14 and BUC-ADM-14.
func TestTimedGrantConcurrentReplaceAndRevokedSession(t *testing.T) {
	store, service, session, owner := grantService(t)
	ctx := t.Context()
	in := grantInput(owner, "PRO", "synthetic initial grant", newUUIDForTest(t))
	days := 30
	in.Days = &days
	first, err := service.CreateGrant(ctx, session, in)
	if err != nil || first.Grant.EndAt == nil || first.Grant.EndAt.Sub(first.Grant.StartAt) != 30*24*time.Hour {
		t.Fatalf("duration err=%v", err)
	}
	now := service.Clock()
	service.Clock = func() time.Time { return now.Add(time.Second) }
	retry, err := service.CreateGrant(ctx, session, in)
	if err != nil || !retry.Replayed || !retry.Grant.EndAt.Equal(*first.Grant.EndAt) || retry.Grant.ID != first.Grant.ID {
		t.Fatalf("replay err=%v", err)
	}

	// Distinct authorized sessions and keys must still agree on the previous
	// grant. Exactly one replacement can commit even under a double submit.
	login, err := store.Login(ctx, acceptedStoreInput(syntheticKey('v'), now, "198.51.100.81"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Authenticate(ctx, login.Token, now)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 2)
	for _, operator := range []app.Session{session, second} {
		replace := grantInput(owner, "PRO", "synthetic replacement grant", newUUIDForTest(t))
		replace.Replace, replace.ReplaceID, replace.Days = true, first.Grant.ID, &days
		go func() {
			created, err := service.CreateGrant(ctx, operator, replace)
			results <- result{created.Grant.ID, err}
		}()
	}
	var current string
	var conflicts int
	for range 2 {
		got := <-results
		switch {
		case errors.Is(got.err, domain.ErrConflict):
			conflicts++
		case got.err == nil:
			current = got.id
		default:
			t.Fatalf("replace err=%v", got.err)
		}
	}
	if current == "" || current == first.Grant.ID || conflicts != 1 {
		t.Fatal("double replacement committed")
	}
	var events int
	if err := store.Pool.QueryRow(ctx, "SELECT count(*) FROM admin_audit_events WHERE action IN ('admin.grant.create','admin.grant.revoke')").Scan(&events); err != nil || events != 3 {
		t.Fatalf("events=%d err=%v", events, err)
	}
	if _, err := store.Pool.Exec(ctx, "UPDATE admin_sessions SET revoked_at = statement_timestamp() WHERE id=$1", session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateGrant(ctx, session, in); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("revoked replay err=%v", err)
	}
	revoke := app.RevokeGrantInput{GrantID: current, Reason: "synthetic revoke reason", Key: newUUIDForTest(t), RequestHash: in.RequestHash}
	if _, _, err := service.RevokeGrant(ctx, session, revoke); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("revoked session write err=%v", err)
	}
	if _, _, err := service.RevokeGrant(ctx, second, revoke); err != nil {
		t.Fatal(err)
	}
	if rows, err := service.ListAccounts(ctx, app.AccountFilter{Access: "none", Limit: 20}); err != nil || len(rows) != 1 {
		t.Fatalf("revoked result=%d err=%v", len(rows), err)
	}
}

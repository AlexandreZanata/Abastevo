//go:build integration

package adapters

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
)

func retentionStore(t *testing.T) (*PGStore, func(sql string, args ...any), func(sql string, args ...any) []string) {
	t.Helper()
	svc, _, _ := freshService(t)
	store := svc.Store.(*PGStore)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := store.pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	list := func(sql string, args ...any) []string {
		t.Helper()
		rows, err := store.pool.Query(context.Background(), sql, args...)
		if err != nil {
			t.Fatal(err)
		}
		out, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	return store, exec, list
}

// Expired session families leave oldest first in batches of 500, with their
// refresh history. A revoked one and one that a cloud device still names stay
// and stop nothing.
func TestPurgeExpiredFamilies(t *testing.T) {
	store, exec, list := retentionStore(t)
	ctx := t.Context()
	now := time.Now()
	before := now.AddDate(0, 0, -37).Unix()
	family := `INSERT INTO account_session_families(id,account_id,refresh_salt,refresh_hash,access_salt,access_hash,access_expires,issued_at) `
	exec(`INSERT INTO accounts(id,alias,status) VALUES($1,'retention','active')`, testUUID(1))
	exec(family+`SELECT gen_random_uuid(),$1,'s','h','s','h',now(),now()-interval '40 days' FROM generate_series(1,600)`, testUUID(1))
	exec(`INSERT INTO account_session_refresh_history(family_id,refresh_salt,refresh_hash) SELECT id,'s','h' FROM account_session_families`)
	exec(family+`VALUES($2,$1,'s','h','s','h',now(),now()-interval '50 days'),($3,$1,'s','h','s','h',now(),now()-interval '36 days')`, testUUID(1), testUUID(2), testUUID(3))
	exec(family+`VALUES($2,$1,'s','h','s','h',now(),now()-interval '60 days')`, testUUID(1), testUUID(6))
	exec(`UPDATE account_session_families SET revoked_at=now()-interval '55 days' WHERE id=$1`, testUUID(6))
	exec(`INSERT INTO identity_contributors(id) VALUES($1)`, testUUID(4))
	exec(`INSERT INTO identity_keys(id,contributor_id,algorithm,public_jwk,fingerprint) VALUES($1,$2,'ecdsa-p256-sha512','{}','synthetic')`, testUUID(5), testUUID(4))
	exec(`INSERT INTO cloud_devices(id,account_id,family_id,contributor_id,key_id,origin) VALUES(gen_random_uuid(),$1,$2,$3,$4,'https://origin.invalid')`,
		testUUID(1), testUUID(2), testUUID(4), testUUID(5))

	oldest, err := store.OldestExpiredFamily(ctx, before)
	if err != nil || now.Sub(oldest).Round(24*time.Hour) != 40*24*time.Hour {
		t.Fatal("oldest family to remove", oldest, err)
	}
	for _, want := range []int{500, 100, 0} {
		if n, err := store.PurgeExpiredFamilies(ctx, before); err != nil || n != want {
			t.Fatalf("purged %d (%v), want %d", n, err, want)
		}
	}
	if left := list(`SELECT id::text FROM account_session_families ORDER BY id`); !slices.Equal(left, []string{testUUID(2), testUUID(3), testUUID(6)}) {
		t.Fatal("families left", left)
	}
	if left := list(`SELECT family_id::text FROM account_session_refresh_history`); len(left) != 0 {
		t.Fatal("refresh history of removed families", len(left))
	}
	if oldest, err := store.OldestExpiredFamily(ctx, before); err != nil || !oldest.IsZero() {
		t.Fatal("a family that stays is reported overdue", oldest, err)
	}
}

// Consumed nonces leave a week after their use, and one still kept goes on
// refusing a second use.
func TestPurgeConsumedNonces(t *testing.T) {
	store, exec, list := retentionStore(t)
	ctx := t.Context()
	nonces := NewPGNonces(store.pool)
	exec(`INSERT INTO account_oidc_nonces(nonce,consumed_at) SELECT 'old-'||n,now()-interval '8 days'-n*interval '1 hour' FROM generate_series(1,3) n`)
	exec(`INSERT INTO account_oidc_nonces(nonce,consumed_at) VALUES('recent',now()-interval '6 days')`)
	before := time.Now().AddDate(0, 0, -7)
	n, oldest, err := nonces.Purge(ctx, before, 2)
	if err != nil || n != 2 || time.Since(oldest) < 8*24*time.Hour+2*time.Hour {
		t.Fatal(n, oldest, err)
	}
	if left := list(`SELECT nonce FROM account_oidc_nonces ORDER BY nonce`); !slices.Equal(left, []string{"old-1", "recent"}) {
		t.Fatal("the oldest leave first", left)
	}
	if n, _, err := nonces.Purge(ctx, before, 2); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if n, oldest, err := nonces.Purge(ctx, before, 2); err != nil || n != 0 || !oldest.IsZero() {
		t.Fatal(n, oldest, err)
	}
	if ok, err := nonces.TryConsume(ctx, "recent", time.Now().Unix()); err != nil || ok {
		t.Fatal("a kept nonce was accepted again", ok, err)
	}
}

// The history of an erased identity leaves whole. One that a deletion still
// needs keeps all of it, and so does every identity not asked for.
func TestForgetErasedIdentities(t *testing.T) {
	store, exec, list := retentionStore(t)
	ctx := t.Context()
	before := time.Now().AddDate(0, 0, -35)
	exec(`INSERT INTO accounts(id,alias,status) VALUES($1,'first','deleted'),($2,'second','deleted')`, testUUID(1), testUUID(2))
	for _, identity := range []string{"erased", "open", "since", "in-use"} {
		exec(`INSERT INTO account_binding_audit(id,account_id,contributor_id,action,occurred_at)
			SELECT gen_random_uuid(),CASE WHEN n%2=0 THEN $1::uuid ELSE $2::uuid END,$3,'bind',now()-interval '300 days' FROM generate_series(1,7) n`,
			testUUID(1), testUUID(2), identity)
		exec(`INSERT INTO account_erasure_intents(account_id,contributor_id,completed_at) VALUES($1,$2,now()-interval '40 days')`, testUUID(1), identity)
	}
	exec(`INSERT INTO account_erasure_intents(account_id,contributor_id,completed_at) VALUES($1,'erased',now()-interval '36 days'),($1,'open',NULL),($1,'since',now()-interval '34 days')`, testUUID(2))

	if _, _, err := store.ForgetErasedIdentities(ctx, []string{"erased"}, before, 0); err == nil {
		t.Fatal("an empty batch never ends")
	}
	settled, removed, err := store.ForgetErasedIdentities(ctx, []string{"erased", "open", "since", "unknown"}, before, 3)
	slices.Sort(settled)
	if err != nil || removed != 9 || !slices.Equal(settled, []string{"erased", "unknown"}) {
		t.Fatal(settled, removed, err)
	}
	want := []string{"in-use 7", "open 7", "since 7"}
	if left := list(`SELECT contributor_id||' '||count(*) FROM account_binding_audit GROUP BY contributor_id ORDER BY 1`); !slices.Equal(left, want) {
		t.Fatal("history left", left)
	}
	want = []string{"in-use 1", "open 2", "since 2"}
	if left := list(`SELECT contributor_id||' '||count(*) FROM account_erasure_intents GROUP BY contributor_id ORDER BY 1`); !slices.Equal(left, want) {
		t.Fatal("intents left", left)
	}
	if settled, removed, err := store.ForgetErasedIdentities(ctx, []string{"erased"}, before, 3); err != nil || removed != 0 || len(settled) != 1 {
		t.Fatal("a repeated run must settle the identity again", settled, removed, err)
	}
}

// A cloud device names the account and the identity that synced, so it leaves
// with the history of the identity, whoever held it. That also frees the expired
// session it kept. The devices of every other identity stay.
func TestForgetErasedIdentitiesRemovesTheirCloudDevices(t *testing.T) {
	store, exec, list := retentionStore(t)
	ctx := t.Context()
	deleted, holder, erased, open, inUse := testUUID(1), testUUID(2), testUUID(3), testUUID(4), testUUID(5)
	exec(`INSERT INTO accounts(id,alias,status) VALUES($1,'first','deleted'),($2,'second','active')`, deleted, holder)
	exec(`INSERT INTO account_session_families(id,account_id,refresh_salt,refresh_hash,access_salt,access_hash,access_expires,issued_at,revoked_at)
		VALUES($1,$1,'s','h','s','h',now(),now()-interval '40 days',now()),($2,$2,'s','h','s','h',now(),now()-interval '40 days',NULL)`, deleted, holder)
	for _, identity := range []string{erased, open, inUse} {
		exec(`INSERT INTO identity_contributors(id) VALUES($1)`, identity)
		exec(`INSERT INTO identity_keys(id,contributor_id,algorithm,public_jwk,fingerprint) VALUES($1::uuid,$1::uuid,'ecdsa-p256-sha512','{}','synthetic-'||$1::text)`, identity)
	}
	device := `INSERT INTO cloud_devices(id,account_id,family_id,contributor_id,key_id,origin,revoked_at) SELECT gen_random_uuid(),$1,$1,$2,$2,'test.invalid',now() FROM generate_series(1,$3::int)`
	exec(device, deleted, erased, 4)
	exec(device, holder, erased, 3)
	exec(device, deleted, open, 1)
	exec(device, deleted, inUse, 1)
	exec(`INSERT INTO account_erasure_intents(account_id,contributor_id,completed_at) VALUES($1,$2,now()-interval '40 days'),($1,$3,NULL)`, deleted, erased, open)

	settled, removed, err := store.ForgetErasedIdentities(ctx, []string{erased, open}, time.Now().AddDate(0, 0, -35), 3)
	if err != nil || removed != 8 || !slices.Equal(settled, []string{erased}) {
		t.Fatal(settled, removed, err)
	}
	if left := list(`SELECT contributor_id::text FROM cloud_devices ORDER BY 1`); !slices.Equal(left, []string{open, inUse}) {
		t.Fatal("devices left", left)
	}
	if n, err := store.PurgeExpiredFamilies(ctx, time.Now().AddDate(0, 0, -37).Unix()); err != nil || n != 1 {
		t.Fatal("expired sessions that no device names any more", n, err)
	}
}

// A finished deletion leaves 35 days after it ended, once no identity of it is
// left to forget. An open one, a recent one and one older than the rule stay.
func TestPurgeErasureRequests(t *testing.T) {
	store, exec, list := retentionStore(t)
	ctx := t.Context()
	for i, ended := range []string{"now()-interval '50 days'", "now()-interval '40 days'", "now()-interval '30 days'", "NULL", "now()-interval '70 days'", "now()-interval '45 days'"} {
		exec(`INSERT INTO accounts(id,alias,status) VALUES($1::uuid,'account-'||$1,'deleted')`, testUUID(i))
		exec(`INSERT INTO account_erasure_requests(account_id,requested_at,next_attempt_at,completed_at) VALUES($1,now()-interval '80 days',now(),`+ended+`)`, testUUID(i))
	}
	exec(`INSERT INTO account_erasure_intents(account_id,contributor_id,completed_at) VALUES($1,'waiting',now()-interval '45 days')`, testUUID(5))
	since, before := time.Now().AddDate(0, 0, -60), time.Now().AddDate(0, 0, -35)
	for _, want := range []struct {
		n    int64
		days time.Duration
	}{{1, 50}, {1, 40}, {0, 0}} {
		n, oldest, err := store.PurgeErasureRequests(ctx, since, before, 1)
		if err != nil || n != want.n || (n > 0 && time.Since(oldest).Round(24*time.Hour) != want.days*24*time.Hour) {
			t.Fatal(n, oldest, err, want)
		}
	}
	if left := list(`SELECT account_id::text FROM account_erasure_requests ORDER BY 1`); !slices.Equal(left, []string{testUUID(2), testUUID(3), testUUID(4), testUUID(5)}) {
		t.Fatal("requests left", left)
	}
	if erased, err := store.ErasedAccounts(ctx, "", 10); err != nil || !slices.Contains(erased, testUUID(0)) || slices.Contains(erased, testUUID(3)) {
		t.Fatal("a removed request must not reopen its deletion", erased, err)
	}
}

// An app that comes back after its session was removed gets the answer it got
// before: an expired session starts again with the account key saved on the
// phone, while a revoked one and one of a deleted account say so for good.
func TestRemovedSessionsAnswerAsBefore(t *testing.T) {
	svc, clock, _ := freshService(t)
	clock.now = time.Now().Unix()
	store := svc.Store.(*PGStore)
	ctx := t.Context()
	open := func(name string) (domain.Account, application.Session) {
		t.Helper()
		created, err := svc.CreateKeyAccount(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		login, err := svc.LoginWithKey(ctx, created.Key)
		if err != nil {
			t.Fatal(err)
		}
		return created.Account, login.Session
	}
	_, expired := open("expired")
	_, revoked := open("revoked")
	erased, deleted := open("deleted")
	if err := store.RevokeFamily(ctx, revoked.FamilyID, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DeleteAccount(ctx, erased.ID, time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := store.pool.Exec(ctx, `UPDATE account_session_families SET issued_at=now()-interval '40 days',access_expires=now()-interval '39 days'`); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		for _, c := range []struct {
			session application.Session
			want    error
		}{{expired, domain.ErrSessionExpired}, {revoked, domain.ErrSessionRevoked}, {deleted, domain.ErrAccountDeleted}} {
			if _, err := svc.Refresh(ctx, c.session.FamilyID, c.session.RefreshToken); !errors.Is(err, c.want) {
				t.Errorf("%s, refresh: %v, want %v", when, err, c.want)
			}
			if _, err := svc.ValidateAccess(ctx, c.session.FamilyID, c.session.AccessToken); !errors.Is(err, c.want) {
				t.Errorf("%s, access: %v, want %v", when, err, c.want)
			}
			if _, err := svc.Profile(ctx, c.session.FamilyID, c.session.AccessToken); !errors.Is(err, c.want) {
				t.Errorf("%s, profile: %v, want %v", when, err, c.want)
			}
		}
	}
	check("before")
	if n, err := store.PurgeExpiredFamilies(ctx, time.Now().AddDate(0, 0, -37).Unix()); err != nil || n != 1 {
		t.Errorf("removed %d sessions (%v), want the expired one", n, err)
	}
	check("after")
}

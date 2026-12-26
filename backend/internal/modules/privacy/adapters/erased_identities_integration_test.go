//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// forgetErased runs the daily purge as the worker composes it.
func forgetErased(t *testing.T, pool *pgxpool.Pool, now time.Time) int64 {
	t.Helper()
	store, accounts := NewStore(pool), accountadapters.NewPGStore(pool)
	since := now.AddDate(-3, 0, 0)
	report, err := application.ForgetErasedIdentities(context.Background(), application.ErasedIdentityPorts{
		RuleSince: since, List: store.ErasedIdentities, Unlink: store.UnlinkDeletionRequests,
		Forget: func(ctx context.Context, ids []string, before time.Time) ([]string, int64, error) {
			return accounts.ForgetErasedIdentities(ctx, ids, before, application.RetentionBatch)
		},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := accounts.PurgeErasureRequests(context.Background(), since, now.Add(-application.LedgerHorizon), application.RetentionBatch); err != nil {
		t.Fatal(err)
	}
	return report.Purged
}

// historyOf counts, table by table, the rows that name an account or identity.
func historyOf(t *testing.T, pool *pgxpool.Pool, id string) map[string]int {
	t.Helper()
	left := map[string]int{}
	for _, table := range []string{"account_binding_audit", "account_erasure_intents", "account_erasure_requests", "cloud_devices", "privacy_requests"} {
		var n int
		if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table+` r WHERE strpos(to_jsonb(r)::text,$1)>0`, id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			left[table] = n
		}
	}
	return left
}

func exportedBinding(t *testing.T, raw []byte, contributorID string) map[string]any {
	t.Helper()
	var document struct {
		Sections map[string]map[string][]map[string]any `json:"sections"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	for _, binding := range document.Sections["contributor_links"]["bindings"] {
		if binding["contributor_id"] == contributorID {
			return binding
		}
	}
	t.Fatal("the binding is not in the document")
	return nil
}

// The history of an identity in use has no age limit, also when the earlier
// holder deleted the account long ago: it is what keeps that person's prices
// out of the document of the account that holds the identity now (B-BR-EXP-08).
func TestIdentityInUseKeepsItsHistoryWhateverItsAge(t *testing.T) {
	_, pool := freshStore(t)
	ctx := context.Background()
	first, second := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
	identity := exportID(1, 2)
	if _, err := pool.Exec(ctx, strings.NewReplacer("{A}", first, "{B}", second, "{C}", identity, "{S}", exportID(1, 5),
		"{U}", exportID(3, 1), "{V}", exportID(3, 2), "{W}", exportID(3, 3), "{E}", exportID(4, 2), "{R}", exportID(4, 3)).Replace(`
UPDATE community_observations SET received_at = now() - interval '400 days' WHERE contributor_ref = 'mine-1-ref';
UPDATE account_binding_audit SET occurred_at = now() - interval '401 days' WHERE account_id = '{A}';
DELETE FROM account_contributor_bindings WHERE account_id = '{A}';
INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES
 ('{U}', '{A}', '{C}', 'unbind', now() - interval '300 days'), ('{V}', '{B}', '{C}', 'bind', now() - interval '299 days');
INSERT INTO account_contributor_bindings (account_id, contributor_id, key_fingerprint) VALUES ('{B}', '{C}', 'SECRET-fingerprint-1');
UPDATE accounts SET status = 'deleted' WHERE id = '{A}';
INSERT INTO account_erasure_requests (account_id, requested_at, next_attempt_at, completed_at) VALUES ('{A}', now() - interval '200 days', now(), now() - interval '200 days');
INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit, amount_milli_brl, condition_kind, qualifier_key, policy_version)
 VALUES ('{W}', 'mine-1-ref', 'SECRET-later', '{S}', 'GASOLINE_REGULAR', 'L', 6000, 'REGULAR', '', 'p');
INSERT INTO privacy_requests (id, contributor_id, contributor_ref, client_submission_id, type, status, requested_at, ready_at, completed_at, policy_version)
 VALUES ('{R}', '{E}', 'another', 'another', 'DELETION', 'READY', now() - interval '200 days', now() - interval '200 days', now() - interval '200 days', 'p');`),
		pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	if purged := forgetErased(t, pool, time.Now()); purged != 1 {
		t.Fatalf("purged %d, want the receipt of the other identity", purged)
	}
	if left := historyOf(t, pool, identity); !maps.Equal(left, map[string]int{"account_binding_audit": 3, "cloud_devices": 1}) {
		t.Errorf("history of the identity in use: %v", left)
	}
	_, raw := buildExport(t, exportPorts(pool), second)
	if strings.Contains(string(raw), exportID(1, 8)) {
		t.Error("the document of the holder has a price of the earlier holder")
	}
	if !strings.Contains(string(raw), exportID(3, 3)) {
		t.Error("the holder's own price is missing")
	}
}

// 35 days after an identity is erased nothing tells any more which account used
// it, also when another account took it over before the erasure ran. That
// account's document stays silent about the time before it, and its own
// deletion later starts and ends the same way.
func TestErasedIdentityLeavesNoHistory(t *testing.T) {
	store, pool := freshStore(t)
	ctx := context.Background()
	first, second := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
	identity := exportID(1, 2)
	now := time.Now().Truncate(time.Second)
	erased := now.AddDate(0, 0, -36)
	accounts := accountadapters.NewPGStore(pool)
	if _, err := pool.Exec(ctx, strings.NewReplacer("{A}", first, "{C}", identity, "{T}", erased.Format(time.RFC3339)).Replace(`
UPDATE identity_contributors SET created_at = '{T}'::timestamptz - interval '100 days' WHERE id = '{C}';
UPDATE community_observations SET received_at = '{T}'::timestamptz - interval '99 days' WHERE contributor_ref = 'mine-1-ref';
UPDATE account_binding_audit SET occurred_at = '{T}'::timestamptz - interval '100 days' WHERE account_id = '{A}';`), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	erase := func(account string, at time.Time) {
		t.Helper()
		if claim, found, err := accounts.ClaimErasure(ctx, exportID(9, 1), at.Unix()); err != nil || !found || claim.ContributorID != identity {
			t.Fatal(claim, found, err)
		} else {
			ports := erasePorts(t, &eraseHarness{privacy: store, clockTime: at}, store, pool)
			ports.NewID, ports.Attribution = jobs.NewUUIDv4, identityadapters.NewRegistrar(pool).AttributionToken
			if _, err := application.Erase(ctx, ports, identity, application.EraseDTO{ClientSubmissionID: "account-erasure:" + account + ":" + identity, Reason: "account-deletion"}); err != nil {
				t.Fatal(err)
			}
			if err := accounts.FinishErasure(ctx, claim, true, at.Unix()); err != nil {
				t.Fatal(err)
			}
		}
	}

	if _, err := accounts.DeleteAccount(ctx, first, erased.Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO account_contributor_bindings (account_id, contributor_id, key_fingerprint) VALUES ($1, $2, 'SECRET-fingerprint-1')`, second, identity); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES ($1, $2, $3, 'bind', $4)`, exportID(3, 1), second, identity, erased); err != nil {
		t.Fatal(err)
	}
	erase(first, erased)

	forgetErased(t, pool, erased.AddDate(0, 0, 35))
	whole := map[string]int{"account_binding_audit": 3, "account_erasure_intents": 1, "cloud_devices": 1, "privacy_requests": 1}
	if left := historyOf(t, pool, identity); !maps.Equal(left, whole) {
		t.Fatalf("35 days are not over: %v", left)
	}
	forgetErased(t, pool, now)
	for _, id := range []string{first, identity} {
		if left := historyOf(t, pool, id); len(left) != 0 {
			t.Errorf("after the purge %s is still in %v", id, left)
		}
	}
	var receipts int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM privacy_requests WHERE type = 'DELETION' AND status = 'READY' AND completed_at = $1`, erased).Scan(&receipts); err != nil || receipts != 1 {
		t.Error("receipts", receipts, err)
	}
	_, raw := buildExport(t, exportPorts(pool), second)
	if strings.Contains(string(raw), exportID(1, 8)) {
		t.Error("the document has a price of the earlier holder")
	}
	if binding := exportedBinding(t, raw, identity); binding["created_at"] != nil || binding["trust_tier"] != nil {
		t.Errorf("the document tells about the time before the account: %v", binding)
	}

	if _, err := pool.Exec(ctx, `DELETE FROM account_contributor_bindings WHERE contributor_id = $1`, exportID(2, 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := accounts.DeleteAccount(ctx, second, now.Unix()); err != nil {
		t.Fatal(err)
	}
	erase(second, now)
	forgetErased(t, pool, now)
	if left := historyOf(t, pool, identity); left["account_erasure_intents"] != 1 || left["privacy_requests"] != 1 {
		t.Errorf("the second deletion has its own 35 days: %v", left)
	}
	forgetErased(t, pool, now.AddDate(0, 0, 36))
	for _, id := range []string{second, identity} {
		if left := historyOf(t, pool, id); left["account_erasure_intents"]+left["account_erasure_requests"]+left["privacy_requests"] != 0 {
			t.Errorf("after the second purge %s is still in %v", id, left)
		}
	}
}

// Only an identity whose every deletion ended inside the window is erased. An
// export request is not a deletion, and an unlinked receipt names nobody.
func TestErasedIdentitiesAreThoseWhoseDeletionsAllEnded(t *testing.T) {
	store, pool := freshStore(t)
	ctx := context.Background()
	add := func(n int, identity, kind, status string, days int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO privacy_requests (id, contributor_id, contributor_ref, client_submission_id, type, status, completed_at, policy_version)
			VALUES ($1, $2, 'ref', $3, $4, $5, CASE WHEN $6::int >= 0 THEN now() - make_interval(days => $6::int) END, 'p')`,
			exportID(1, n), identity, fmt.Sprint(n), kind, status, days); err != nil {
			t.Fatal(err)
		}
	}
	add(1, "a-ended", "DELETION", "READY", 50)
	add(2, "a-ended", "DELETION", "READY", 40)
	add(3, "b-recent", "DELETION", "READY", 34)
	add(4, "c-second-is-recent", "DELETION", "READY", 50)
	add(5, "c-second-is-recent", "DELETION", "READY", 10)
	add(6, "d-failed", "DELETION", "READY", 50)
	add(7, "d-failed", "DELETION", "FAILED", 49)
	add(8, "e-open", "DELETION", "READY", 50)
	add(9, "e-open", "DELETION", "REQUESTED", -1)
	add(10, "f-before-the-rule", "DELETION", "READY", 70)
	add(11, "g-one-before-the-rule", "DELETION", "READY", 70)
	add(12, "g-one-before-the-rule", "DELETION", "READY", 40)
	add(13, "h-export", "EXPORT", "READY", 40)
	add(14, "i-ended", "DELETION", "READY", 36)
	add(15, "i-ended", "EXPORT", "FAILED", 1)
	since, before := time.Now().AddDate(0, 0, -60), time.Now().AddDate(0, 0, -35)

	var found []string
	for after := ""; ; {
		page, err := store.ErasedIdentities(ctx, since, before, after, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		after = page[0].ContributorID
		found = append(found, fmt.Sprintf("%s %.0f", after, time.Since(page[0].ErasedAt).Hours()/24))
	}
	if want := []string{"a-ended 40", "i-ended 36"}; !slices.Equal(found, want) {
		t.Fatalf("erased identities %v, want %v", found, want)
	}
	if n, err := store.UnlinkDeletionRequests(ctx, []string{"a-ended", "b-recent", "h-export", "i-ended"}, before); err != nil || n != 3 {
		t.Fatal("unlinked", n, err)
	}
	if page, err := store.ErasedIdentities(ctx, since, before, "", 10); err != nil || len(page) != 0 {
		t.Fatal("an unlinked receipt came back", page, err)
	}
	var linked []string
	if err := pool.QueryRow(ctx, `SELECT array_agg(client_submission_id ORDER BY id) FROM privacy_requests WHERE contributor_ref = 'ref'`).Scan(&linked); err != nil ||
		!slices.Equal(linked, []string{"3", "4", "5", "6", "7", "8", "9", "10", "11", "12", "13", "15"}) {
		t.Fatal("receipts that keep their identity", linked, err)
	}
}

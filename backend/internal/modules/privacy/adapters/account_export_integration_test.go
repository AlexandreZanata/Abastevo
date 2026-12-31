//go:build integration

package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	accountdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/domain"
	alertsadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/alerts/adapters"
	cloudadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/adapters"
	cloudapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/cloudsync/application"
	feedbackadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/feedback/adapters"
	ledgeradapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/ledger/adapters"
	application "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/application"
	domain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/privacy/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// exportID is a synthetic identifier that carries the number of its owner.
func exportID(owner, kind int) string {
	return fmt.Sprintf("%08d-0000-4000-8000-%012d", owner, kind)
}

// seedExportOwner gives one account a row in every list. Every free text holds
// "mine-N" and every value that must never leave holds "SECRET".
func seedExportOwner(t *testing.T, pool *pgxpool.Pool, n int) string {
	t.Helper()
	hex := strings.Repeat(fmt.Sprint(n), 64)
	sql := strings.NewReplacer(
		"{A}", exportID(n, 1), "{C}", exportID(n, 2), "{K}", exportID(n, 3), "{F}", exportID(n, 4), "{S}", exportID(n, 5),
		"{P}", exportID(n, 6), "{M}", exportID(n, 7), "{O}", exportID(n, 8), "{X}", exportID(n, 9), "{H}", hex,
		"{N}", fmt.Sprint(n), "{mine}", fmt.Sprintf("mine-%d", n),
	).Replace(`
INSERT INTO accounts (id, alias, status, display_name) VALUES ('{A}', '{mine}-alias', 'active', '{mine} Name');
INSERT INTO account_addresses (address_hash, account_id, email_hint) VALUES ('SECRET-address-{N}', '{A}', '{mine}@e***');
INSERT INTO account_provider_links (account_id, provider, issuer, subject, email) VALUES ('{A}', 'google', 'https://issuer.invalid', '{mine}-subject', '{mine}@example.invalid');
INSERT INTO account_key_credentials (account_id, username_hash, key_lookup, key_salt, key_hash, created_at) VALUES ('{A}', 'SECRET-user-{N}', 'SECRET-lookup-{N}', 'SECRET-salt', 'SECRET-hash', 1700000000);
INSERT INTO account_session_families (id, account_id, refresh_salt, refresh_hash, access_salt, access_hash, access_expires, issued_at) VALUES ('{F}', '{A}', 'SECRET-rs', 'SECRET-rh', 'SECRET-as', 'SECRET-ah', now(), now());
INSERT INTO account_recovery_audit (id, account_id, action, occurred_at) VALUES ('{X}', '{A}', 'recovery', now());
INSERT INTO identity_contributors (id, attribution_token) VALUES ('{C}', '{mine}-ref');
INSERT INTO identity_keys (id, contributor_id, algorithm, public_jwk, fingerprint) VALUES ('{K}', '{C}', 'ecdsa-p256-sha512', 'SECRET-jwk', 'SECRET-fingerprint-{N}');
INSERT INTO account_contributor_bindings (account_id, contributor_id, key_fingerprint) VALUES ('{A}', '{C}', 'SECRET-fingerprint-{N}');
INSERT INTO account_binding_audit (id, account_id, contributor_id, action) VALUES ('{X}', '{A}', '{C}', 'bind');
INSERT INTO trust_current (contributor_ref, tier) VALUES ('{mine}-ref', 'ESTABLISHED');
INSERT INTO directory_stations (id, display_name) VALUES ('{S}', 'Posto {N}');
INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit, amount_milli_brl, condition_kind, qualifier_key, policy_version)
 VALUES ('{O}', '{mine}-ref', 'SECRET-submission', '{S}', 'GASOLINE_REGULAR', 'L', 500{N}, 'REGULAR', '', 'p');
INSERT INTO forum_posts (id, kind, category, title, body_text, author_account_id, public_alias) VALUES ('{P}', 'TOPIC', 'FUELS', '{mine} title', '{mine} body', '{A}', '{mine} signature');
INSERT INTO forum_comments (id, post_id, author_account_id, sequence, body_text, create_operation_id) VALUES ('{M}', '{P}', '{A}', 1, '{mine} comment', '{X}');
INSERT INTO forum_post_reactions (post_id, account_id, value) VALUES ('{P}', '{A}', 1);
INSERT INTO forum_comment_reactions (comment_id, post_id, account_id, value) VALUES ('{M}', '{P}', '{A}', 1);
INSERT INTO forum_reports (id, account_id, target_type, target_id, reason, detail) VALUES ('{X}', '{A}', 'FORUM_POST', '{P}', 'SPAM', '{mine} report');
INSERT INTO ledger_consent (account_id, mask) VALUES ('{A}', 1);
INSERT INTO ledger_records (account_id, dataset, id, vehicle_id, occurred_at, payload) VALUES ('{A}', 'refuel', '{X}', '{S}', now(), '{"note":"{mine} refuel"}');
INSERT INTO ledger_segments (account_id, vehicle_id, segment_no, reason) VALUES ('{A}', '{S}', 2, 'reset');
INSERT INTO ledger_gaps (account_id, gap_id, vehicle_id, note) VALUES ('{A}', '{X}', '{S}', '{mine} gap');
INSERT INTO ledger_reports (account_id, year, month, timezone, totals) VALUES ('{A}', 2026, 12, 'UTC', '{"by":"{mine}"}');
INSERT INTO cloud_state (account_id, consent_mask) VALUES ('{A}', 1);
INSERT INTO cloud_records (account_id, dataset, id, payload) VALUES ('{A}', 'vehicles', '{X}', '{"name":"{mine} car"}');
INSERT INTO cloud_devices (id, account_id, family_id, contributor_id, key_id, origin) VALUES ('{X}', '{A}', '{F}', '{C}', '{K}', 'https://origin.invalid');
INSERT INTO cloud_snapshots (account_id, snapshot_id, revision, epoch, consent_revision, byte_size, checksum, status, object_key) VALUES ('{A}', '{X}', 0, 1, 0, 1, '{H}', 'READY', 'snapshots/SECRET-object');
INSERT INTO subscription_purchases (token_digest, account_id, environment, package_name, product_id, base_plan_id, state, verified_at, token_cipher)
 VALUES ('{H}', '{A}', 'test', 'pkg', '{mine}-product', 'monthly', 'ACTIVE', now(), 'SECRET-cipher');
INSERT INTO entitlement_grants (id, account_id, tier, policy_version, state, start_at, reason) VALUES ('{X}', '{A}', 'PRO', 1, 'ACTIVE', now(), 'SECRET operator note');
INSERT INTO premium_ad_balances (account_id, valid_until, updated_at) VALUES ('{A}', now(), now());
INSERT INTO coin_accounts (account_id, joined_at, terms_version, terms_accepted_at, balance, updated_at) VALUES ('{A}', now(), '{mine}', now(), 1, now());
INSERT INTO coin_installations (installation_digest, account_id, first_seen_at) VALUES ('{H}', '{A}', now());
INSERT INTO coin_visits (id, account_id, capture_id, station_id, received_at, coin_day, coin_week, presence, external_camera, state, coins, flags, review_state, review_deadline, decided_by, decided_at, settle_after, settled_at, release_at, closed_at)
 VALUES ('{X}', '{A}', '{X}', '{S}', now(), '2026-12-21', '2026-12-21', 'NEAR', false, 'CREDITED', 1, ARRAY['sample'], 'APPROVED', now(), 'SECRET-reviewer', now(), now(), now(), now() + interval '1 hour', now());
INSERT INTO coin_ledger (account_id, sequence, kind, coins, balance_after, visit_id, created_at) VALUES ('{A}', 1, 'EARN', 1, 1, '{X}', now());
INSERT INTO premium_coin_balances (account_id, valid_until, updated_at) VALUES ('{A}', now(), now());
INSERT INTO alert_rules (account_id, rule_id, payload) VALUES ('{A}', '{X}', '{"title":"{mine} rule"}');
INSERT INTO alert_inbox (account_id, inbox_id, rule_id, payload) VALUES ('{A}', '{X}', '{X}', '{"title":"{mine} alert"}');
INSERT INTO alert_operations (account_id, operation_id, payload_hash, receipt) VALUES ('{A}', '{X}', '{H}', '{"SECRET":1}');
INSERT INTO alert_push_tokens (account_id, token) VALUES ('{A}', 'SECRET-push-{N}');
INSERT INTO helpdesk_reports (id, account_id, client_token, request_sha256, category, subject, status, created_at, status_changed_at, last_message_at)
 VALUES ('{X}', '{A}', '{X}', decode('{H}', 'hex'), 'MAP', '{mine} subject', 'WAITING_SUPPORT', now(), now(), now());
INSERT INTO helpdesk_messages (id, report_id, account_id, author, support_subject, client_token, request_sha256, body, created_at)
 VALUES ('{X}', '{X}', '{A}', 'SUPPORT', 'SECRET-support', '{X}', decode('{H}', 'hex'), '{mine} answer', now());
`)
	if _, err := pool.Exec(context.Background(), sql, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatalf("seed owner %d: %v", n, err)
	}
	return exportID(n, 1)
}

func exportPorts(pool *pgxpool.Pool) application.AccountExportPorts {
	return application.AccountExportPorts{
		NewID: jobs.NewUUIDv4, Store: AccountExportStore{Pool: pool}, Source: AccountSource{Pool: pool},
		Enqueue: func(ctx context.Context, tx pgx.Tx, id string) error {
			_, err := jobs.Enqueue(ctx, tx, "account-export-build", []byte(`{"version":1}`), "account-export:"+id, 5, time.Time{})
			return err
		},
	}
}

func buildExport(t *testing.T, p application.AccountExportPorts, account string) (domain.AccountExport, []byte) {
	t.Helper()
	ctx := context.Background()
	r, _, err := application.RequestAccountExport(ctx, p, account)
	if err != nil {
		t.Fatal(err)
	}
	if err := application.BuildAccountExport(ctx, p, r.ID); err != nil {
		t.Fatal(err)
	}
	ready, err := application.OpenAccountExport(ctx, p, account, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	var out []byte
	for seq := 0; seq < ready.Chunks; seq++ {
		part, err := p.Store.Chunk(ctx, ready, seq)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, part...)
	}
	if int64(len(out)) != ready.SizeBytes || ArchiveSHA256(out) != ready.SHA256 {
		t.Fatal("stored parts differ from the recorded size and hash")
	}
	return ready, out
}

func storedParts(t *testing.T, pool *pgxpool.Pool, account string) (requests, parts int) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT count(DISTINCT r.id), count(c.seq) FROM account_export_requests r
		LEFT JOIN account_export_chunks c ON c.request_id = r.id WHERE r.account_id = $1`, account).Scan(&requests, &parts); err != nil {
		t.Fatal(err)
	}
	return requests, parts
}

func TestAccountExportCarriesOnlyTheOwnerInEveryList(t *testing.T) {
	_, pool := freshStore(t)
	mine, other := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
	p := exportPorts(pool)
	for _, owner := range []struct {
		account, marker, foreign string
		n, foreignN              int
	}{{mine, "mine-1", "mine-2", 1, 2}, {other, "mine-2", "mine-1", 2, 1}} {
		ready, raw := buildExport(t, p, owner.account)
		var document struct {
			Sections map[string]map[string][]map[string]any `json:"sections"`
			Capped   []string                               `json:"capped"`
		}
		if err := json.Unmarshal(raw, &document); err != nil {
			t.Fatal(err)
		}
		if len(document.Sections) != 10 || len(document.Capped) != 0 {
			t.Fatalf("sections %d capped %v", len(document.Sections), document.Capped)
		}
		for _, section := range p.Source.Sections() {
			for _, list := range section.Lists {
				rows := document.Sections[section.Name][list]
				if len(rows) != 1 {
					t.Errorf("owner %d %s.%s: %d rows, want the owner's one", owner.n, section.Name, list, len(rows))
				}
				text, _ := json.Marshal(rows)
				if strings.Contains(string(text), owner.foreign) || strings.Contains(string(text), fmt.Sprintf("%08d-0000-4000", owner.foreignN)) {
					t.Errorf("owner %d %s.%s holds foreign data: %s", owner.n, section.Name, list, text)
				}
			}
		}
		for _, forbidden := range []string{"SECRET", owner.foreign, owner.marker + "-ref", strings.Repeat(fmt.Sprint(owner.n), 64), "latitude", "longitude", "installation_digest", "sample", "flags", "decided_by"} {
			if strings.Contains(string(raw), forbidden) {
				t.Errorf("owner %d document holds %q", owner.n, forbidden)
			}
		}
		// Foreign identifiers answer like missing ones.
		intruder := mine
		if owner.account == mine {
			intruder = other
		}
		if _, _, err := application.AccountExportStatus(context.Background(), p, intruder, ready.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatal("foreign status", err)
		}
		if _, err := application.OpenAccountExport(context.Background(), p, intruder, ready.ID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatal("foreign download", err)
		}
		foreign := ready
		foreign.AccountID = intruder
		if _, err := p.Store.Chunk(context.Background(), foreign, 0); !errors.Is(err, domain.ErrExpired) {
			t.Fatal("foreign part", err)
		}
	}
}

func TestAccountExportOpenLimitReplacementAndRetention(t *testing.T) {
	_, pool := freshStore(t)
	account := seedExportOwner(t, pool, 1)
	now := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	p := exportPorts(pool)
	p.Clock = func() time.Time { return now }
	ctx := context.Background()

	// Concurrent requests converge on one open export with one job.
	ids := make([]string, 8)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			r, _, err := application.RequestAccountExport(ctx, p, account)
			if err != nil {
				t.Error(err)
			}
			ids[i] = r.ID
		})
	}
	wg.Wait()
	var queued int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_queue WHERE kind = 'account-export-build'`).Scan(&queued); err != nil || queued != 1 {
		t.Fatal("jobs", queued, err)
	}
	for _, id := range ids {
		if id != ids[0] {
			t.Fatal("more than one open export", ids)
		}
	}
	// Concurrent deliveries publish one document; a later one does nothing.
	for range 4 {
		wg.Go(func() {
			if err := application.BuildAccountExport(ctx, p, ids[0]); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	first, err := application.OpenAccountExport(ctx, p, account, ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, parts := storedParts(t, pool, account); parts != first.Chunks {
		t.Fatal("losing deliveries left parts", parts, first.Chunks)
	}
	if err := application.BuildAccountExport(ctx, p, ids[0]); err != nil {
		t.Fatal(err)
	}

	// A newer export removes the older bytes.
	second, _ := buildExport(t, p, account)
	if _, err := application.OpenAccountExport(ctx, p, account, first.ID); !errors.Is(err, domain.ErrExpired) {
		t.Fatal("replaced export", err)
	}
	if _, parts := storedParts(t, pool, account); parts != second.Chunks {
		t.Fatal("older bytes stored", parts)
	}

	// An abandoned build stops blocking after an hour, and costs nothing.
	third, _, err := application.RequestAccountExport(ctx, p, account)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(domain.AccountExportStale)
	store := AccountExportStore{Pool: pool}
	if _, _, err := store.PurgeAccountExports(ctx, now, 1); err != nil {
		t.Fatal(err)
	}
	if r, err := store.Load(ctx, third.ID); err != nil || r.Status != domain.StatusFailed {
		t.Fatal("abandoned build", r.Status, err)
	}
	latest, _ := buildExport(t, p, account)
	var limit domain.ExportLimitError
	if _, _, err := application.RequestAccountExport(ctx, p, account); !errors.As(err, &limit) || limit.RetryAfter != 23*time.Hour {
		t.Fatal("daily limit", err)
	}

	// Expiry refuses first and the retention run removes bytes, then rows.
	now = latest.ExpiresAt
	if _, err := application.OpenAccountExport(ctx, p, account, latest.ID); !errors.Is(err, domain.ErrExpired) {
		t.Fatal("expired", err)
	}
	if _, expired, err := application.AccountExportStatus(ctx, p, account, latest.ID); err != nil || !expired {
		t.Fatal("expired status", expired, err)
	}
	purged, oldest, err := store.PurgeAccountExports(ctx, now, 1)
	if err != nil || purged != 1 || !oldest.Equal(latest.ExpiresAt) {
		t.Fatal("purge", purged, oldest, err)
	}
	if requests, parts := storedParts(t, pool, account); requests != 4 || parts != 0 {
		t.Fatal("after expiry", requests, parts)
	}
	if _, _, err := store.PurgeAccountExports(ctx, now.Add(domain.AccountExportRowTTL), 1); err != nil {
		t.Fatal(err)
	}
	if requests, _ := storedParts(t, pool, account); requests != 0 {
		t.Fatal("old rows kept", requests)
	}
}

// eraseAfterFirstPart deletes the account while its export is being built.
type eraseAfterFirstPart struct {
	application.AccountExportStore
	erase func()
}

func (s *eraseAfterFirstPart) Append(ctx context.Context, r domain.AccountExport, attempt string, seq int, body []byte) error {
	err := s.AccountExportStore.Append(ctx, r, attempt, seq, body)
	if seq == 0 {
		s.erase()
	}
	return err
}

// seedLargeLedger adds enough records to pass the row bound.
func seedLargeLedger(t *testing.T, pool *pgxpool.Pool, account string, rows int) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), `INSERT INTO ledger_records (account_id, dataset, id, vehicle_id, occurred_at, payload)
		SELECT $1, 'expense', gen_random_uuid(), gen_random_uuid(), now(), jsonb_build_object('note', repeat('x', 1000))
		FROM generate_series(1, $2)`, account, rows); err != nil {
		t.Fatal(err)
	}
}

func TestAccountExportLeavesNothingWhenTheAccountIsDeleted(t *testing.T) {
	_, pool := freshStore(t)
	built, building := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
	seedLargeLedger(t, pool, building, 1000)
	p := exportPorts(pool)
	ctx := context.Background()
	accounts := accountadapters.NewPGStore(pool)
	remove := func(account string) {
		if _, err := accounts.DeleteAccount(ctx, account, time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	buildExport(t, p, built)
	remove(built)
	if requests, parts := storedParts(t, pool, built); requests+parts != 0 {
		t.Fatal("export survived the deletion", requests, parts)
	}

	r, _, err := application.RequestAccountExport(ctx, p, building)
	if err != nil {
		t.Fatal(err)
	}
	during := p
	during.Store = &eraseAfterFirstPart{AccountExportStore: p.Store, erase: func() { remove(building) }}
	if err := application.BuildAccountExport(ctx, during, r.ID); err != nil {
		t.Fatal("a build of a deleted account must end", err)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM account_export_chunks`).Scan(&left); err != nil || left != 0 {
		t.Fatal("bytes written after deletion", left, err)
	}
	if _, _, err := application.RequestAccountExport(ctx, p, building); !errors.Is(err, domain.ErrExportGone) {
		t.Fatal("request for a deleted account", err)
	}
}

func TestAccountExportOfALargeAccountStaysInBoundedMemory(t *testing.T) {
	_, pool := freshStore(t)
	account := seedExportOwner(t, pool, 1)
	seedLargeLedger(t, pool, account, domain.AccountExportMaxRows+500)
	// The widest rows an owner can write: forum posts of 16 000 bytes.
	if _, err := pool.Exec(context.Background(), `INSERT INTO forum_posts (id, kind, category, title, body_text, author_account_id, public_alias)
		SELECT gen_random_uuid(), 'TOPIC', 'FUELS', 'wide', repeat(U&'\+01D11E', 4000), $1, 'alias' FROM generate_series(1, 1200)`, account); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `ANALYZE ledger_records, forum_posts`); err != nil {
		t.Fatal(err)
	}
	p := exportPorts(pool)
	runtime.GC()
	var base, sample runtime.MemStats
	runtime.ReadMemStats(&base)
	stop, done := make(chan struct{}), make(chan uint64)
	go func() {
		var peak uint64
		for {
			runtime.ReadMemStats(&sample)
			peak = max(peak, sample.HeapAlloc)
			select {
			case <-stop:
				done <- peak
				return
			case <-time.After(5 * time.Millisecond):
			}
		}
	}()
	r, _, err := application.RequestAccountExport(context.Background(), p, account)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	err = application.BuildAccountExport(context.Background(), p, r.ID)
	close(stop)
	peak := <-done
	if err != nil {
		t.Fatal(err)
	}
	ready, err := application.OpenAccountExport(context.Background(), p, account, r.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes in %d parts, %s, heap grew %d KiB", ready.SizeBytes, ready.Chunks, time.Since(started), (peak-min(peak, base.HeapAlloc))>>10)
	if ready.SizeBytes < 20<<20 || ready.SizeBytes > domain.AccountExportMaxBytes {
		t.Fatal("size", ready.SizeBytes)
	}
	if peak > base.HeapAlloc+16<<20 {
		t.Fatal("heap grew with the account", (peak-base.HeapAlloc)>>20, "MiB")
	}

	// Each page of the large list is read by index, in order.
	list := accountLists[0]
	for _, l := range accountLists {
		if l.section == "ledger" && l.name == "records" {
			list = l
		}
	}
	rows, err := pool.Query(context.Background(), "EXPLAIN (ANALYZE, BUFFERS) "+list.query(true), account, domain.AccountExportPageSize, "expense", exportID(5, 5))
	if err != nil {
		t.Fatal(err)
	}
	var plan []string
	var line string
	if _, err := pgx.ForEachRow(rows, []any{&line}, func() error { plan = append(plan, line); return nil }); err != nil {
		t.Fatal(err)
	}
	t.Log(strings.Join(plan, "\n"))
	if text := strings.Join(plan, "\n"); !strings.Contains(text, "Index Scan using ledger_records") || strings.Contains(text, "Sort") {
		t.Fatal("page is not an ordered index read")
	}
}

// Another person replying to, reacting to and reporting the owner's content,
// and a contributor identity the owner gave up, stay out of the export.
func TestAccountExportLeavesOutWhatOthersDidOnTheOwnersContent(t *testing.T) {
	_, pool := freshStore(t)
	mine := seedExportOwner(t, pool, 1)
	other := seedExportOwner(t, pool, 2)
	if _, err := pool.Exec(context.Background(), strings.NewReplacer(
		"{B}", other, "{P}", exportID(1, 6), "{M}", exportID(1, 7), "{R}", exportID(3, 1), "{T}", exportID(3, 2),
	).Replace(`
INSERT INTO forum_comments (id, post_id, parent_id, depth, author_account_id, sequence, body_text, create_operation_id)
 VALUES ('{R}', '{P}', '{M}', 1, '{B}', 2, 'mine-2 reply', '{R}');
INSERT INTO forum_post_reactions (post_id, account_id, value) VALUES ('{P}', '{B}', -1);
INSERT INTO forum_comment_reactions (comment_id, post_id, account_id, value) VALUES ('{M}', '{P}', '{B}', -1);
INSERT INTO forum_reports (id, account_id, target_type, target_id, reason, detail) VALUES ('{T}', '{B}', 'FORUM_POST', '{P}', 'SPAM', 'mine-2 complaint');
DELETE FROM account_contributor_bindings WHERE account_id = '{B}';`), pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	p := exportPorts(pool)
	_, raw := buildExport(t, p, mine)
	for _, foreign := range []string{"mine-2", other, exportID(3, 1), exportID(3, 2)} {
		if strings.Contains(string(raw), foreign) {
			t.Errorf("the owner's document holds %q", foreign)
		}
	}
	_, raw = buildExport(t, p, other)
	var document struct {
		Sections map[string]map[string][]map[string]any `json:"sections"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	links := document.Sections["contributor_links"]
	if len(links["bindings"]) != 0 || len(links["observations"]) != 0 || len(links["binding_events"]) != 1 {
		t.Fatal("observations of an identity no longer bound", links)
	}
	if strings.Contains(string(raw), "mine-1") {
		t.Error("the replier's document holds the post it replied to")
	}
}

// Deletion that runs at the same time as the build neither deadlocks nor
// leaves bytes, whichever commits first.
func TestAccountExportRacesAccountDeletion(t *testing.T) {
	_, pool := freshStore(t)
	p := exportPorts(pool)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	accounts := accountadapters.NewPGStore(pool)
	for n := 1; n <= 6; n++ {
		account := seedExportOwner(t, pool, n)
		seedLargeLedger(t, pool, account, 1500)
		r, _, err := application.RequestAccountExport(ctx, p, account)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := application.BuildAccountExport(ctx, p, r.ID); err != nil {
				t.Error("build", err)
			}
		})
		wg.Go(func() {
			time.Sleep(time.Duration(n-1) * 10 * time.Millisecond)
			if _, err := accounts.DeleteAccount(ctx, account, time.Now().Unix()); err != nil {
				t.Error("delete", err)
			}
		})
		wg.Wait()
		if requests, parts := storedParts(t, pool, account); requests+parts != 0 {
			t.Fatal("round", n, "left", requests, parts)
		}
	}
	var orphans int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM account_export_chunks`).Scan(&orphans); err != nil || orphans != 0 {
		t.Fatal("parts without a request", orphans, err)
	}
}

// Every list reaches its owner's rows through an index condition on the owner:
// with sequential scans priced out, a list without one would read a whole
// table or a whole index and filter.
func TestAccountExportListsHaveAnOwnerIndex(t *testing.T) {
	_, pool := freshStore(t)
	account := seedExportOwner(t, pool, 1)
	ctx := context.Background()
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SET enable_seqscan = off`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = conn.Exec(ctx, `RESET enable_seqscan`) }()
	for _, list := range accountLists {
		rows, err := conn.Query(ctx, "EXPLAIN "+list.query(false), account, domain.AccountExportPageSize)
		if err != nil {
			t.Fatal(list.section, list.name, err)
		}
		var line, plan string
		if _, err := pgx.ForEachRow(rows, []any{&line}, func() error { plan += line + "\n"; return nil }); err != nil {
			t.Fatal(err)
		}
		ownerCondition := false
		for _, line := range strings.Split(plan, "\n") {
			ownerCondition = ownerCondition || strings.Contains(line, "Index Cond") && strings.Contains(line, account)
		}
		if strings.Contains(plan, "Seq Scan") || !ownerCondition {
			t.Errorf("%s.%s does not reach the owner by index:\n%s", list.section, list.name, plan)
		}
		if list.name == "observations" && !strings.Contains(plan, "account_binding_audit_contributor_idx") {
			t.Errorf("earlier holders are not looked up by contributor:\n%s", plan)
		}
	}
}

// A contributor identity that changed hands gives its new account only what was
// sent since it took it over, whether the earlier account unbound it or was
// deleted (B-BR-EXP-08, B-BR-A04).
func TestAccountExportOfAReboundContributorLeavesOutTheEarlierOwner(t *testing.T) {
	for name, release := range map[string]string{
		"unbound": `DELETE FROM account_contributor_bindings WHERE account_id = '{A}';
INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES ('{U}', '{A}', '{C}', 'unbind', now() - interval '1 hour');`,
		"removed without an unbind": `DELETE FROM account_contributor_bindings WHERE account_id = '{A}';`,
	} {
		t.Run(name, func(t *testing.T) {
			_, pool := freshStore(t)
			first, second := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
			exec := func(script string) {
				t.Helper()
				if _, err := pool.Exec(context.Background(), strings.NewReplacer(
					"{A}", first, "{B}", second, "{C}", exportID(1, 2), "{U}", exportID(3, 1),
					"{V}", exportID(3, 2), "{W}", exportID(3, 3), "{S}", exportID(1, 5),
				).Replace(script), pgx.QueryExecModeSimpleProtocol); err != nil {
					t.Fatal(err)
				}
			}
			exec(`UPDATE community_observations SET received_at = now() - interval '2 hours' WHERE contributor_ref = 'mine-1-ref';
UPDATE account_binding_audit SET occurred_at = now() - interval '3 hours' WHERE account_id = '{A}';`)
			exec(release)
			exec(`INSERT INTO account_contributor_bindings (account_id, contributor_id, key_fingerprint, bound_at) VALUES ('{B}', '{C}', 'SECRET-fingerprint-1', now() - interval '30 minutes');
INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES ('{V}', '{B}', '{C}', 'bind', now() - interval '30 minutes');
INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit, amount_milli_brl, condition_kind, qualifier_key, policy_version)
 VALUES ('{W}', 'mine-1-ref', 'SECRET-later', '{S}', 'GASOLINE_REGULAR', 'L', 6000, 'REGULAR', '', 'p');`)
			_, raw := buildExport(t, exportPorts(pool), second)
			if strings.Contains(string(raw), exportID(1, 8)) {
				t.Error("the new account holds a price sent by the earlier one")
			}
			for _, own := range []string{exportID(2, 8), exportID(3, 3)} {
				if !strings.Contains(string(raw), own) {
					t.Errorf("own observation %s is missing", own)
				}
			}
		})
	}
}

// The audit holds whole seconds, so a bind in the second of the earlier
// holder's last entry is a takeover, counted from the next second on: what the
// shared second holds may be the earlier holder's (B-BR-EXP-08).
func TestAccountExportOfAContributorReboundInTheSameSecond(t *testing.T) {
	_, pool := freshStore(t)
	first, second := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
	if _, err := pool.Exec(context.Background(), strings.NewReplacer(
		"{A}", first, "{B}", second, "{C}", exportID(1, 2), "{U}", exportID(3, 1),
		"{V}", exportID(3, 2), "{W}", exportID(3, 3), "{S}", exportID(1, 5),
		"{T}", "(date_trunc('second', now()) - interval '1 hour')",
	).Replace(`
UPDATE community_observations SET received_at = {T} + interval '500 milliseconds' WHERE contributor_ref = 'mine-1-ref';
UPDATE account_binding_audit SET occurred_at = {T} - interval '1 hour' WHERE account_id = '{A}';
DELETE FROM account_contributor_bindings WHERE account_id = '{A}';
INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES ('{U}', '{A}', '{C}', 'unbind', {T});
INSERT INTO account_contributor_bindings (account_id, contributor_id, key_fingerprint, bound_at) VALUES ('{B}', '{C}', 'SECRET-fingerprint-1', {T});
INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES ('{V}', '{B}', '{C}', 'bind', {T});
INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit, amount_milli_brl, condition_kind, qualifier_key, policy_version, received_at)
 VALUES ('{W}', 'mine-1-ref', 'SECRET-later', '{S}', 'GASOLINE_REGULAR', 'L', 6000, 'REGULAR', '', 'p', {T} + interval '1 second');`),
		pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	_, raw := buildExport(t, exportPorts(pool), second)
	if !strings.Contains(string(raw), exportID(3, 3)) {
		t.Error("an own observation is missing after a takeover in the same second")
	}
	if strings.Contains(string(raw), exportID(1, 8)) {
		t.Error("the new account holds a price of the shared second")
	}
}

// One contributor identity goes from the first account to the second. Times are
// seconds after a base ten hours ago; the observation {X} is the one that must
// stay out of the second account's document and {Y} the one it must hold.
func TestAccountExportKeepsOutWhatAPreviousHolderSent(t *testing.T) {
	bind := func(audit, account, action string, at int) string {
		return fmt.Sprintf(`INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at)
 VALUES ('{%s}', '{%s}', '{C}', '%s', {T} + interval '%d seconds');`, audit, account, action, at)
	}
	observe := func(id string, at float64) string {
		return fmt.Sprintf(`INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit, amount_milli_brl, condition_kind, qualifier_key, policy_version, received_at)
 VALUES ('{%s}', 'mine-1-ref', 'SECRET-%s', '{S}', 'GASOLINE_REGULAR', 'L', 6000, 'REGULAR', '', 'p', {T} + %f * interval '1 second');`, id, id, at)
	}
	holds := func(account string, at int) string {
		return fmt.Sprintf(`DELETE FROM account_contributor_bindings WHERE contributor_id = '{C}';
INSERT INTO account_contributor_bindings (account_id, contributor_id, key_fingerprint, bound_at)
 VALUES ('{%s}', '{C}', 'SECRET-fingerprint-1', {T} + interval '%d seconds');`, account, at)
	}
	type step struct {
		sql      string
		deleteAt int // the first account is deleted through the real store
	}
	for name, steps := range map[string][]step{
		// B held it, then A, who is deleted: B's binds and A's share a second.
		"rebound, unbound and taken in one second, then deleted": {
			{sql: bind("U1", "B", "bind", 0) + bind("U2", "B", "unbind", 0) + holds("A", 0) + observe("X", 100)},
			{deleteAt: 200},
			{sql: holds("B", 300) + bind("U3", "B", "bind", 300) + observe("Y", 400)},
		},
		"deleted and bound again in the same second": {
			{sql: observe("X", 200.2)},
			{deleteAt: 200},
			{sql: holds("B", 200) + bind("U1", "B", "bind", 200) + observe("Y", 201)},
		},
		// Between the deletion and the new bind nobody held the identity.
		"held before, deleted holder in between": {
			{sql: bind("U1", "B", "bind", -200) + bind("U2", "B", "unbind", -100) + holds("A", 0) + observe("Z", 100)},
			{deleteAt: 200},
			{sql: observe("X", 250) + holds("B", 300) + bind("U3", "B", "bind", 300) + observe("Y", 400)},
		},
		"bound again after the takeover": {
			{sql: holds("A", 0) + observe("X", 100)},
			{deleteAt: 200},
			{sql: holds("B", 300) + bind("U1", "B", "bind", 300) + observe("Y", 400) + bind("U2", "B", "bind", 500) + holds("B", 500)},
		},
		// Accounts deleted before the deletion wrote an audit row left the
		// time of the release in their erasure intent.
		"older deletion with an erasure intent": {
			{sql: `DELETE FROM account_contributor_bindings WHERE contributor_id = '{C}';
INSERT INTO account_erasure_intents (account_id, contributor_id, created_at) VALUES ('{A}', '{C}', {T} + interval '200 seconds');` +
				bind("U1", "B", "bind", -200) + bind("U2", "B", "unbind", -100) + observe("X", 150) +
				holds("B", 300) + bind("U3", "B", "bind", 300) + observe("Y", 400) + bind("U4", "B", "bind", 500)},
		},
		// With no record of the release only the latest bind is certain.
		"release without any record": {
			{sql: bind("U1", "B", "bind", -200) + bind("U2", "B", "unbind", -100) + `DELETE FROM account_contributor_bindings WHERE contributor_id = '{C}';` +
				observe("X", 350) + holds("B", 500) + bind("U3", "B", "bind", 300) + bind("U4", "B", "bind", 500) + observe("Y", 600)},
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, pool := freshStore(t)
			first, second := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
			ctx := context.Background()
			base := time.Now().Add(-10 * time.Hour).Unix()
			replacer := strings.NewReplacer("{A}", first, "{B}", second, "{C}", exportID(1, 2), "{S}", exportID(1, 5),
				"{U1}", exportID(3, 1), "{U2}", exportID(3, 2), "{U3}", exportID(3, 5), "{U4}", exportID(3, 6),
				"{X}", exportID(3, 3), "{Y}", exportID(3, 4), "{Z}", exportID(3, 7),
				"{T}", fmt.Sprintf("to_timestamp(%d)", base))
			exec := func(script string) {
				t.Helper()
				if _, err := pool.Exec(ctx, replacer.Replace(script), pgx.QueryExecModeSimpleProtocol); err != nil {
					t.Fatal(err)
				}
			}
			// The first account took the identity an hour before the base.
			exec(`UPDATE account_binding_audit SET occurred_at = {T} - interval '1 hour' WHERE account_id = '{A}';
UPDATE community_observations SET received_at = {T} - interval '30 minutes' WHERE contributor_ref = 'mine-1-ref';`)
			for _, s := range steps {
				if s.sql != "" {
					exec(s.sql)
					continue
				}
				if _, err := accountadapters.NewPGStore(pool).DeleteAccount(ctx, first, base+int64(s.deleteAt)); err != nil {
					t.Fatal(err)
				}
			}
			_, raw := buildExport(t, exportPorts(pool), second)
			if !strings.Contains(string(raw), exportID(3, 4)) {
				t.Error("an own observation is missing")
			}
			for _, other := range []string{exportID(1, 8), exportID(3, 3), exportID(3, 7)} {
				if strings.Contains(string(raw), other) {
					t.Errorf("the document holds %s, sent while another held the identity", other)
				}
			}
		})
	}
}

// A build that never finished reads as failed after one hour, is not built any
// more and does not use up the daily limit (B-BR-EXP-02, EXP-03).
func TestAccountExportAbandonedRequestsFailAndCostNothing(t *testing.T) {
	_, pool := freshStore(t)
	account := seedExportOwner(t, pool, 1)
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	p := exportPorts(pool)
	p.Clock = func() time.Time { return now }
	for range domain.AccountExportDailyLimit + 1 {
		r, replayed, err := application.RequestAccountExport(ctx, p, account)
		if err != nil || replayed {
			t.Fatal("request after an abandoned one", replayed, err)
		}
		now = now.Add(domain.AccountExportStale - time.Second)
		if got, _, err := application.AccountExportStatus(ctx, p, account, r.ID); err != nil || got.Status != domain.StatusRequested {
			t.Fatal("status before the hour", got.Status, err)
		}
		now = now.Add(time.Second)
		if got, _, err := application.AccountExportStatus(ctx, p, account, r.ID); err != nil || got.Status != "FAILED" {
			t.Fatal("status after the hour", got.Status, err)
		}
		// A late delivery of its job does not bring it back.
		if err := application.BuildAccountExport(ctx, p, r.ID); err != nil {
			t.Fatal(err)
		}
		if _, parts := storedParts(t, pool, account); parts != 0 {
			t.Fatal("an abandoned request was built", parts)
		}
	}
}

// B-BR-EXP-09/10. Keep this classification narrow. Adding payload to the
// receipt or copying a result identifier into a download requires review.
func TestAccountExportOfflineFeedbackReceiptsStayTechnical(t *testing.T) {
	_, pool := freshStore(t)
	ctx := context.Background()
	var columns []string
	if err := pool.QueryRow(ctx, `SELECT array_agg(column_name::text ORDER BY column_name)
        FROM information_schema.columns
        WHERE table_schema='public' AND table_name='feedback_offline_receipts'`).Scan(&columns); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(columns, []string{"account_id", "created_comment_id", "intent_digest", "key_digest"}) {
		t.Fatalf("review offline receipt classification for columns %v", columns)
	}
	owner, other := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
	key, intent, comment := strings.Repeat("a", 64), strings.Repeat("b", 64), exportID(1, 91)
	if _, err := pool.Exec(ctx, `INSERT INTO feedback_offline_receipts
        (account_id,key_digest,intent_digest,created_comment_id) VALUES
        ($1,$2,$3,$4),($5,repeat('c',64),repeat('d',64),NULL)`, owner, key, intent, comment, other); err != nil {
		t.Fatal(err)
	}
	// Cross the 32-receipt boundary and leave one receipt to a new worker.
	if _, err := pool.Exec(ctx, `INSERT INTO feedback_offline_receipts (account_id,key_digest,intent_digest)
        SELECT $1,lpad(to_hex(n),64,'0'),repeat('e',64) FROM generate_series(1,32) AS n`, owner); err != nil {
		t.Fatal(err)
	}
	_, raw := buildExport(t, exportPorts(pool), owner)
	for _, value := range []string{key, intent, comment, "feedback_offline_receipts"} {
		if strings.Contains(string(raw), value) {
			t.Fatal("technical feedback receipt in account document")
		}
	}
	var document struct {
		Missing []string `json:"not_included"`
	}
	if err := json.Unmarshal(raw, &document); err != nil || !slices.Contains(document.Missing, "station_ratings_and_comments") {
		t.Fatal("station feedback must still be disclosed as a separate data group", err)
	}
	now := time.Now().Unix()
	if _, err := accountadapters.NewPGStore(pool).DeleteAccount(ctx, owner, now); err != nil {
		t.Fatal(err)
	}
	for pass, want := range []int{1, 0, 0} {
		done, err := feedbackadapters.NewPGStore(pool).EraseAccountBatch(ctx, owner, now)
		if err != nil || done != (want == 0) {
			t.Fatal("receipt erasure", pass, done, err)
		}
		var left, unrelated int
		err = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE account_id=$1),
            count(*) FILTER (WHERE account_id=$2) FROM feedback_offline_receipts`, owner, other).Scan(&left, &unrelated)
		if err != nil || left != want || unrelated != 1 {
			t.Fatal("unexpected owner receipt counts", pass, left, unrelated, err)
		}
	}
}

func TestAccountExportKeepsMercadoBillingAndQueryDigestsPrivate(t *testing.T) {
	_, pool := freshStore(t)
	owner := seedExportOwner(t, pool, 1)
	digest := strings.Repeat("bd", 32)
	if _, err := pool.Exec(t.Context(), `INSERT INTO market_pro_usage
		(account_id,renews_at,queries,burst_minute,burst_count)
		VALUES ($1,now()+interval '1 day',ARRAY[decode($2,'hex')],1,1)`, owner, digest); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO market_pro_orders
		(account_id,live,price,session_digest,customer_id,subscription_digest,invoice_digest)
		VALUES ($1,false,'private-market-price',decode($2,'hex'),'private-market-customer',
		decode($2,'hex'),decode($2,'hex'))`, owner, digest); err != nil {
		t.Fatal(err)
	}
	_, raw := buildExport(t, exportPorts(pool), owner)
	var document struct {
		Missing []string `json:"not_included"`
	}
	if err := json.Unmarshal(raw, &document); err != nil || !slices.Contains(document.Missing, "payments_and_product_billing") {
		t.Fatal("missing product billing exclusion", err)
	}
	for _, value := range []string{"private-market-price", "private-market-customer", digest, "market_pro_usage", "market_pro_orders"} {
		if strings.Contains(string(raw), value) {
			t.Fatal("private Mercado record in account export")
		}
	}
}

// Every table that points at an account or a contributor is carried by the
// document, named as not included, or listed here as holding no data a person
// wrote or did (B-BR-EXP-10). A new table has to be placed in one of the three.
func TestAccountExportAccountsForEveryOwnerTable(t *testing.T) {
	_, pool := freshStore(t)
	account := seedExportOwner(t, pool, 1)
	_, raw := buildExport(t, exportPorts(pool), account)
	var document struct {
		Missing []string `json:"not_included"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	exported := map[string]bool{}
	for _, list := range accountLists {
		fields := strings.Fields(list.from)
		for i, word := range fields {
			if i == 0 || fields[i-1] == "JOIN" {
				exported[word] = true
			}
		}
	}
	rows, err := pool.Query(context.Background(), `SELECT DISTINCT table_name::text FROM information_schema.columns c
		JOIN information_schema.tables t USING (table_schema, table_name)
		WHERE t.table_type = 'BASE TABLE' AND table_schema = 'public' AND column_name ~ 'account|contributor' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(tables) == 0 {
		t.Fatal(err)
	}
	for _, table := range tables {
		group, named := notIncludedGroup(table)
		switch {
		case exported[table] || technicalOwnerTables[table] != "":
		case !named:
			t.Errorf("%s: neither exported, named as not included nor classed as technical", table)
		case !slices.Contains(document.Missing, group):
			t.Errorf("%s: not_included does not name %q", table, group)
		}
	}
}

// technicalOwnerTables hold credentials, which never leave, or bookkeeping of
// the server about records that are exported or named.
var technicalOwnerTables = map[string]string{
	"account_erasure_intents": "erasure queue", "account_erasure_requests": "erasure queue",
	"account_export_requests": "the export itself", "account_provider_grants": "provider secrets",
	"feedback_offline_receipts": "idempotency receipts",
	"alert_operations":          "idempotency receipts", "ledger_operations": "idempotency receipts",
	"cloud_changes": "sync log", "cloud_device_revocations": "sync log", "cloud_erased_ids": "sync tombstones",
	"cloud_operations": "idempotency receipts", "cloud_restores": "sync bookkeeping",
	"forum_changes": "change feed", "identity_idempotency": "idempotency receipts", "identity_keys": "device keys",
	"subscription_operations": "idempotency receipts", "subscription_retired_tokens": "token digests",
	"subscription_verification_slots": "rate window",
	"helpdesk_web_codes":              "computer access credentials", "helpdesk_web_sessions": "computer access credentials",
}

var notIncludedTables = map[string]string{
	"account_notifications": "notifications",
	"backoffice_members":    "staff_records", "staff_assignments": "staff_records",
	"charging_helpfulness_votes": "charging_contributions", "charging_observation_commands": "charging_contributions",
	"charging_observation_reports": "charging_contributions", "charging_observations": "charging_contributions",
	"commercial_api_checkouts": "commercial_api_workspaces", "commercial_api_terms_acceptances": "commercial_api_workspaces",
	"commercial_api_workspaces": "commercial_api_workspaces",
	"community_confirmations":   "price_report_votes", "community_disputes": "price_report_votes",
	"community_helpfulness_votes":     "price_report_votes",
	"helpdesk_files":                  "help_report_attachments",
	"community_driver_aliases":        "public_contributor_and_driver_profiles",
	"community_driver_photo_removals": "public_contributor_and_driver_profiles",
	"community_driver_photos":         "public_contributor_and_driver_profiles",
	"contributor_claims":              "public_contributor_and_driver_profiles",
	"contributor_github_links":        "public_contributor_and_driver_profiles",
	"contributor_links":               "public_contributor_and_driver_profiles",
	"contributor_profile_edits":       "public_contributor_and_driver_profiles",
	"contributor_profiles":            "public_contributor_and_driver_profiles",
	"community_driver_photo_reports":  "safety_blocks_and_reports",
	"community_user_blocks":           "safety_blocks_and_reports", "community_user_reports": "safety_blocks_and_reports",
	"community_photo_captures": "evidence_photos", "evidence_sessions": "evidence_photos",
	"company_web_sessions": "organization_records",
	"feedback_comments":    "station_ratings_and_comments", "feedback_ratings": "station_ratings_and_comments",
	"feedback_votes":    "station_ratings_and_comments",
	"market_pro_orders": "payments_and_product_billing", "market_pro_usage": "payments_and_product_billing",
	"pauta_checkouts": "payments_and_product_billing", "pauta_selections": "payments_and_product_billing",
	"premium_ad_tickets":      "payments_and_product_billing",
	"privacy_deletion_ledger": "contributor_privacy_requests", "privacy_requests": "contributor_privacy_requests",
	"profile_claims": "station_claims_and_representations", "representation_grants": "station_claims_and_representations",
	"station_announced_prices": "station_claims_and_representations", "station_promotions": "station_claims_and_representations",
	"quality_report_commands": "quality_reports", "quality_reports": "quality_reports",
	"revendas_brands": "revendas_publications", "revendas_checkouts": "payments_and_product_billing",
	"revendas_proposals":  "revendas_publications",
	"station_corrections": "station_corrections_and_suggestions",
	"station_suggestions": "station_corrections_and_suggestions",
	"trust_decisions":     "trust_history",
}

func notIncludedGroup(table string) (string, bool) {
	if group, ok := notIncludedTables[table]; ok {
		return group, true
	}
	for prefix, group := range map[string]string{
		"driver_": "driver_private_records", "org_": "organization_records", "payment_": "payments_and_product_billing",
		"privacy_training_": "training_consent",
	} {
		if strings.HasPrefix(table, prefix) {
			return group, true
		}
	}
	return "", false
}

// Binding the same identity again is not a new takeover: what this account sent
// since it took the identity over stays in its document (B-BR-EXP-08).
func TestAccountExportKeepsOwnObservationsAfterBindingAgain(t *testing.T) {
	_, pool := freshStore(t)
	first, second := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
	if _, err := pool.Exec(context.Background(), strings.NewReplacer(
		"{A}", first, "{B}", second, "{C}", exportID(1, 2), "{U}", exportID(3, 1),
		"{V}", exportID(3, 2), "{W}", exportID(3, 3), "{R}", exportID(3, 4), "{S}", exportID(1, 5),
	).Replace(`
UPDATE community_observations SET received_at = now() - interval '5 hours' WHERE contributor_ref = 'mine-1-ref';
UPDATE account_binding_audit SET occurred_at = now() - interval '6 hours' WHERE account_id = '{A}';
DELETE FROM account_contributor_bindings WHERE account_id = '{A}';
INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES ('{U}', '{A}', '{C}', 'unbind', now() - interval '4 hours');
INSERT INTO account_contributor_bindings (account_id, contributor_id, key_fingerprint, bound_at) VALUES ('{B}', '{C}', 'SECRET-fingerprint-1', now());
INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES ('{V}', '{B}', '{C}', 'bind', now() - interval '3 hours');
INSERT INTO account_binding_audit (id, account_id, contributor_id, action, occurred_at) VALUES ('{R}', '{B}', '{C}', 'bind', now());
INSERT INTO community_observations (id, contributor_ref, client_submission_id, station_id, fuel_product, unit, amount_milli_brl, condition_kind, qualifier_key, policy_version, received_at)
 VALUES ('{W}', 'mine-1-ref', 'SECRET-later', '{S}', 'GASOLINE_REGULAR', 'L', 6000, 'REGULAR', '', 'p', now() - interval '2 hours');`),
		pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatal(err)
	}
	_, raw := buildExport(t, exportPorts(pool), second)
	if !strings.Contains(string(raw), exportID(3, 3)) {
		t.Error("an own observation is missing after binding again")
	}
	if strings.Contains(string(raw), exportID(1, 8)) {
		t.Error("the new account holds a price sent by the earlier one")
	}
}

// The ledger keeps internal keys beside the totals of a report; neither a key
// with an underscore nor the hash leaves in the document (B-BR-EXP-09).
func TestAccountExportLeavesOutInternalReportKeys(t *testing.T) {
	_, pool := freshStore(t)
	account := seedExportOwner(t, pool, 1)
	ledger := ledgeradapters.NewStore(pool)
	if _, err := ledger.BuildReport(context.Background(), account, 2026, 11, "UTC"); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := pool.QueryRow(context.Background(), `SELECT totals::text FROM ledger_reports WHERE account_id = $1 AND month = 11`, account).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stored, "_source_fingerprint") {
		t.Fatal("the report no longer stores the internal key:", stored)
	}
	_, raw := buildExport(t, exportPorts(pool), account)
	if strings.Contains(string(raw), `"_`) {
		t.Error("the document holds an internal key")
	}
}

// eraseCloud is the owner's signed erasure of a whole cloud dataset or of all.
func eraseCloud(dataset string) func(context.Context, *pgxpool.Pool, string) error {
	return func(ctx context.Context, pool *pgxpool.Pool, account string) error {
		if _, err := pool.Exec(ctx, `UPDATE account_session_families SET access_expires = now() + interval '1 hour' WHERE account_id = $1`, account); err != nil {
			return err
		}
		store := cloudadapters.NewStore(pool)
		store.DiscardExports = DiscardAccountExports
		_, err := store.Erase(ctx, cloudapp.Principal{AccountID: account, FamilyID: exportID(1, 4),
			ContributorID: exportID(1, 2), KeyID: exportID(1, 3)}, dataset, "")
		return err
	}
}

// The owner's own erasures leave no copy of what they removed: a ready export
// answers 410, an open one fails and still counts for the daily limit, and
// another account's export stays (B-BR-EXP-06).
func TestAccountExportIsDiscardedByTheOwnersErasures(t *testing.T) {
	for name, erase := range map[string]func(context.Context, *pgxpool.Pool, string) error{
		"ledger": func(ctx context.Context, pool *pgxpool.Pool, account string) error {
			store := ledgeradapters.NewStore(pool)
			store.DiscardExports = DiscardAccountExports
			return store.EraseAll(ctx, account)
		},
		"alerts": func(ctx context.Context, pool *pgxpool.Pool, account string) error {
			store := alertsadapters.NewStore(pool)
			store.DiscardExports = DiscardAccountExports
			return store.EraseAll(ctx, account)
		},
		"cloud all":     eraseCloud("all"),
		"cloud dataset": eraseCloud("vehicles"),
		"contributor": func(ctx context.Context, pool *pgxpool.Pool, _ string) error {
			id, err := jobs.NewUUIDv4()
			if err != nil {
				return err
			}
			_, _, err = NewStore(pool).RequestDeletion(ctx, domain.Request{
				ID: id, ContributorID: exportID(1, 2), ContributorRef: "mine-1-ref", ClientSubmissionID: id,
				Type: domain.TypeDeletion, Status: domain.StatusRequested, RequestedAt: time.Now(), PolicyVersion: "p",
			}, "test", func(context.Context, pgx.Tx, string, []byte, string) error { return nil })
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, pool := freshStore(t)
			ctx := context.Background()
			mine, other := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
			p := exportPorts(pool)
			ready, _ := buildExport(t, p, mine)
			theirs, _ := buildExport(t, p, other)
			open, _, err := application.RequestAccountExport(ctx, p, mine)
			if err != nil {
				t.Fatal(err)
			}
			if err := erase(ctx, pool, mine); err != nil {
				t.Fatal(err)
			}
			if _, err := application.OpenAccountExport(ctx, p, mine, ready.ID); !errors.Is(err, domain.ErrExpired) {
				t.Error("the ready export is still downloadable:", err)
			}
			if got, _, err := application.AccountExportStatus(ctx, p, mine, open.ID); err != nil || got.Status != "FAILED" {
				t.Error("the open export goes on:", got.Status, err)
			}
			if err := application.BuildAccountExport(ctx, p, open.ID); err != nil {
				t.Error("the job of a cancelled export fails:", err)
			}
			if _, parts := storedParts(t, pool, mine); parts != 0 {
				t.Error("parts are left:", parts)
			}
			if _, err := application.OpenAccountExport(ctx, p, other, theirs.ID); err != nil {
				t.Error("the export of another account was touched:", err)
			}
			if _, _, err := application.RequestAccountExport(ctx, p, mine); err != nil {
				t.Fatal(err)
			}
			if err := erase(ctx, pool, mine); err != nil {
				t.Fatal(err)
			}
			// Also when the erasure finds nothing left to remove.
			if _, parts := storedParts(t, pool, mine); parts != 0 {
				t.Error("parts are left after the second erasure:", parts)
			}
			if got, _, err := application.AccountExportStatus(ctx, p, mine, ""); err != nil || got.Status != "FAILED" {
				t.Error("the second erasure left an export open:", got.Status, err)
			}
			var limit domain.ExportLimitError
			if _, _, err := application.RequestAccountExport(ctx, p, mine); !errors.As(err, &limit) {
				t.Error("cancelled exports do not count:", err)
			}
		})
	}
}

// The erasure of a contributor identity ends after the request for it, so a
// document made in between goes too, and so does the one of an account that
// unbound the identity before (B-BR-EXP-06).
func TestAccountExportDoesNotOutliveTheErasureOfAnIdentity(t *testing.T) {
	request := func(ctx context.Context, store *Store) error {
		id, err := jobs.NewUUIDv4()
		if err != nil {
			return err
		}
		_, _, err = store.RequestDeletion(ctx, domain.Request{
			ID: id, ContributorID: exportID(1, 2), ContributorRef: "mine-1-ref", ClientSubmissionID: id,
			Type: domain.TypeDeletion, Status: domain.StatusRequested, RequestedAt: time.Now(), PolicyVersion: "p",
		}, "test", func(context.Context, pgx.Tx, string, []byte, string) error { return nil })
		return err
	}
	for name, unbound := range map[string]bool{"built after the request": false, "unbound before the request": true} {
		t.Run(name, func(t *testing.T) {
			_, pool := freshStore(t)
			ctx, store, p := context.Background(), NewStore(pool), exportPorts(pool)
			mine, other := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
			theirs, _ := buildExport(t, p, other)
			var ready domain.AccountExport
			if unbound {
				ready, _ = buildExport(t, p, mine)
				if err := accountadapters.NewPGStore(pool).UnbindContributor(ctx, mine, exportID(1, 2), exportID(3, 1), time.Now().Unix()); err != nil {
					t.Fatal(err)
				}
			}
			if err := request(ctx, store); err != nil {
				t.Fatal(err)
			}
			if !unbound {
				ready, _ = buildExport(t, p, mine)
			}
			if _, err := store.PurgeOwnerArchives(ctx, exportID(1, 2)); err != nil {
				t.Fatal(err)
			}
			if _, err := application.OpenAccountExport(ctx, p, mine, ready.ID); !errors.Is(err, domain.ErrExpired) {
				t.Error("the document outlives the erasure:", err)
			}
			if _, parts := storedParts(t, pool, mine); parts != 0 {
				t.Error("parts are left:", parts)
			}
			if _, err := application.OpenAccountExport(ctx, p, other, theirs.ID); err != nil {
				t.Error("the export of another account was touched:", err)
			}
		})
	}
}

// A document asked for after the account let the identity go has nothing of it,
// so the erasure by a later holder neither removes it nor spends the daily
// limit of the earlier one (B-BR-EXP-03, B-BR-EXP-06).
func TestErasureOfAnIdentitySparesTheLaterExportsOfAnEarlierHolder(t *testing.T) {
	_, pool := freshStore(t)
	ctx, store, p := context.Background(), NewStore(pool), exportPorts(pool)
	mine := seedExportOwner(t, pool, 1)
	if _, err := pool.Exec(ctx, `UPDATE account_binding_audit SET occurred_at = now() - interval '2 hours' WHERE account_id = $1`, mine); err != nil {
		t.Fatal(err)
	}
	if err := accountadapters.NewPGStore(pool).UnbindContributor(ctx, mine, exportID(1, 2), exportID(3, 1), time.Now().Add(-time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	ready, _ := buildExport(t, p, mine)
	if _, err := store.PurgeOwnerArchives(ctx, exportID(1, 2)); err != nil {
		t.Fatal(err)
	}
	if _, err := application.OpenAccountExport(ctx, p, mine, ready.ID); err != nil {
		t.Error("the later document of the earlier holder is gone:", err)
	}
}

// The first day and the trust of an identity that another account also held
// tell about that account, so they stay out (B-BR-EXP-08, B-BR-EXP-09).
func TestAccountExportOfATakenIdentityTellsNothingAboutTheEarlierHolder(t *testing.T) {
	_, pool := freshStore(t)
	first, second := seedExportOwner(t, pool, 1), seedExportOwner(t, pool, 2)
	ctx, store := context.Background(), accountadapters.NewPGStore(pool)
	type link struct {
		Contributor string  `json:"contributor_id"`
		CreatedAt   *string `json:"created_at"`
		Trust       *string `json:"trust_tier"`
	}
	links := func(account string) map[string]link {
		t.Helper()
		_, raw := buildExport(t, exportPorts(pool), account)
		var document struct {
			Sections struct {
				Links struct {
					Bindings []link `json:"bindings"`
				} `json:"contributor_links"`
			} `json:"sections"`
		}
		if err := json.Unmarshal(raw, &document); err != nil {
			t.Fatal(err)
		}
		out := map[string]link{}
		for _, l := range document.Sections.Links.Bindings {
			out[l.Contributor] = l
		}
		return out
	}
	if own := links(first)[exportID(1, 2)]; own.CreatedAt == nil || own.Trust == nil || *own.Trust != "ESTABLISHED" {
		t.Fatalf("the only holder misses its own facts: %+v", own)
	}
	now := time.Now().Unix()
	if err := store.UnbindContributor(ctx, first, exportID(1, 2), exportID(3, 1), now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.BindContributor(ctx, accountdomain.ContributorBinding{
		AccountID: second, ContributorID: exportID(1, 2), KeyFingerprint: "SECRET-fingerprint-1", BoundAt: now,
	}, exportID(3, 2)); err != nil {
		t.Fatal(err)
	}
	taken := links(second)
	if got, ok := taken[exportID(1, 2)]; !ok || got.CreatedAt != nil || got.Trust != nil {
		t.Errorf("the taken identity: listed %v, %+v", ok, got)
	}
	if own := taken[exportID(2, 2)]; own.CreatedAt == nil || own.Trust == nil {
		t.Errorf("the own identity misses its facts: %+v", own)
	}
}

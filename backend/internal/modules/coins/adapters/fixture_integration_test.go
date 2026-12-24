//go:build integration

package adapters_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	dbmigrations "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/migrations"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	subscription "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/migrate/migratetest"
)

const (
	terms = "coins-terms-v1"
	day   = 24 * time.Hour
)

// noon is a Monday, 12:00 in Brasília, so a test can move over the week.
var noon = time.Date(2026, 12, 21, 15, 0, 0, 0, time.UTC)

// world is one migrated database with the program on, real Premium storage
// and a clock that the test moves.
type world struct {
	*testing.T
	pool    *pgxpool.Pool
	service *app.Service
	clock   atomic.Pointer[time.Time]
}

func newID(t testing.TB) string {
	t.Helper()
	id, err := jobs.NewUUIDv4()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dsn := os.Getenv("ANPFUEL_TEST_DATABASE_URL")
	location, err := url.Parse(dsn)
	if err != nil || location.Hostname() != "127.0.0.1" {
		t.Fatal("explicit disposable loopback PostGIS DSN required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal("disposable database unavailable")
	}
	name := pgx.Identifier{fmt.Sprintf("coins_test_%d", time.Now().UnixNano())}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		defer admin.Close(ctx)
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	location.Path = "/" + name[0]
	if _, err := migratetest.Apply(ctx, location.String(), dbmigrations.Files); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, location.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	w := &world{T: t, pool: pool}
	w.at(noon)
	w.service = &app.Service{
		Store: adapters.NewStore(pool, subscription.NewStore(pool)), Enabled: true, TermsVersion: terms,
		Clock: func() time.Time { return *w.clock.Load() }, NewID: jobs.NewUUIDv4, Sampled: func() bool { return false },
	}
	return w
}

func (w *world) at(now time.Time) { w.clock.Store(&now) }
func (w *world) now() time.Time   { return *w.clock.Load() }

func (w *world) exec(sql string, args ...any) {
	w.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.Fatalf("%v: %s", err, sql)
	}
}

func read[T any](w *world, sql string, args ...any) T {
	w.Helper()
	var value T
	if err := w.pool.QueryRow(context.Background(), sql, args...).Scan(&value); err != nil {
		w.Fatalf("%v: %s", err, sql)
	}
	return value
}

// driver is a signed account of 30 days with one device key.
func (w *world) driver() app.Principal {
	w.Helper()
	p := app.Principal{AccountID: newID(w), FamilyID: newID(w), ContributorID: newID(w), KeyID: newID(w)}
	w.exec(`INSERT INTO accounts(id,alias,status,created_at) VALUES($1::uuid,'synthetic-'||$1::text,'active',$2)`, p.AccountID, noon.Add(-30*day))
	w.exec(`INSERT INTO account_session_families(id,account_id,refresh_salt,refresh_hash,access_salt,access_hash,access_expires,issued_at)
		VALUES($1,$2,'s','h','s','h',clock_timestamp()+interval '1 hour',clock_timestamp())`, p.FamilyID, p.AccountID)
	w.contributor(p.ContributorID)
	w.exec(`INSERT INTO identity_keys(id,contributor_id,algorithm,public_jwk,fingerprint) VALUES($1::uuid,$2,'ecdsa-p256-sha512','{}','synthetic-'||$1::text)`, p.KeyID, p.ContributorID)
	w.bind(p.AccountID, p.ContributorID)
	return p
}

func (w *world) contributor(id string) {
	w.exec(`INSERT INTO identity_contributors(id,attribution_token) VALUES($1::uuid,'token-'||$1::text)`, id)
}

func (w *world) bind(account, contributor string) {
	w.exec(`INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,'synthetic')`, account, contributor)
}

// unbind ends the binding of a contributor now, as an unbind and the deletion
// of an account both do.
func (w *world) unbind(account, contributor string) {
	w.exec(`DELETE FROM account_contributor_bindings WHERE account_id=$1 AND contributor_id=$2`, account, contributor)
	w.exec(`INSERT INTO account_binding_audit(id,account_id,contributor_id,action,occurred_at) VALUES($1,$2,$3,'unbind',$4)`, newID(w), account, contributor, w.now())
}

// member is a driver who joined an hour before the clock.
func (w *world) member() app.Principal {
	w.Helper()
	p, now := w.driver(), w.now()
	w.at(now.Add(-time.Hour))
	if _, err := w.service.Join(context.Background(), p, newID(w), terms); err != nil {
		w.Fatal(err)
	}
	w.at(now)
	return p
}

// trusted is a member whose first five visits were approved long ago, so the
// next one needs no review.
func (w *world) trusted() app.Principal {
	w.Helper()
	p := w.member()
	for i := range domain.ReviewedVisits {
		w.oldVisit(p, noon.Add(-time.Duration(20+i%3)*day), 0)
	}
	return p
}

// oldVisit stores a forgotten, approved visit; coins > 0 credits it with its
// ledger entry.
func (w *world) oldVisit(p app.Principal, at time.Time, coins int) {
	w.Helper()
	coinDay, _ := domain.CoinDay(at)
	week, _ := domain.CoinWeek(at)
	id := newID(w)
	w.exec(`INSERT INTO coin_visits(id,account_id,received_at,coin_day,coin_week,presence,external_camera,state,coins,reason,flags,
			review_state,review_deadline,decided_by,decided_at,settle_after,settled_at,release_at,closed_at)
		VALUES($1,$2,$3,$4,$5,'NEAR',false,CASE WHEN $6::int>0 THEN 'CREDITED' ELSE 'CLOSED' END,$6,CASE WHEN $6::int=0 THEN 'price-removed' END,
			'{new-member}','APPROVED',$3,'owner',$3,$3,$3,$3::timestamptz+interval '48 hours',$3)`, id, p.AccountID, at, coinDay, week, coins)
	if coins > 0 {
		w.exec(`UPDATE coin_accounts SET balance=balance+$2 WHERE account_id=$1`, p.AccountID, coins)
		w.exec(`INSERT INTO coin_ledger(account_id,sequence,kind,coins,balance_after,visit_id,created_at)
			SELECT $1,COALESCE((SELECT max(sequence) FROM coin_ledger WHERE account_id=$1),0)+1,'EARN',$2,balance,$3,$4 FROM coin_accounts WHERE account_id=$1`, p.AccountID, coins, id, at)
	}
}

// rich is a member who may exchange: 100 coins from five visits on five days.
func (w *world) rich() app.Principal {
	w.Helper()
	p := w.member()
	for i := range 5 {
		w.oldVisit(p, noon.Add(-time.Duration(20+i)*day), 20)
	}
	return p
}

func (w *world) station() string {
	w.Helper()
	id := newID(w)
	w.exec(`INSERT INTO directory_stations(id,display_name) VALUES($1,'Posto Sintético')`, id)
	return id
}

// shot is one photographed board. The zero values are the usual case: near
// the station, in-app camera, an unrelated photo, gasoline at 5.990.
type shot struct {
	who      app.Principal
	station  string
	at       time.Time
	presence string // "-" stores no band
	external bool
	policy   string
	photo    int64
	prices   map[string]int64
	// The usual driver asks for the receipt, uploads and sends within a minute.
	issued   time.Time // when the server gave the receipt
	uploaded time.Time // when the upload began, so the life of the photo too
}

type sent struct {
	capture string
	prices  map[string]string // fuel -> observation ID
}

// store writes the receipt, the photo and the validated prices the way the
// community and evidence modules do, without telling the coins module.
func (w *world) store(s shot) sent {
	w.Helper()
	if s.presence == "" {
		s.presence = "NEAR"
	}
	if s.policy == "" {
		s.policy = "photo-capture-community-v2"
	}
	if s.photo == 0 {
		s.photo = rand.Int64()
	}
	if s.prices == nil {
		s.prices = map[string]int64{"GASOLINE_REGULAR": 5990}
	}
	if s.at.IsZero() {
		s.at = w.now()
	}
	if s.issued.IsZero() {
		s.issued = s.at.Add(-time.Minute)
	}
	if s.uploaded.IsZero() {
		s.uploaded = s.at
	}
	issued, window := s.issued, 2*time.Minute
	if s.external {
		window = 10 * time.Minute
	}
	out := sent{capture: newID(w), prices: map[string]string{}}
	session, photo, ref := newID(w), newID(w), "token-"+s.who.ContributorID
	w.exec(`INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,expires_at,policy_version)
		VALUES($1::uuid,$2,$1::text,'image/jpeg',1,'x','q/'||$1::text,'READY',$3,'v1')`, session, ref, issued.Add(day))
	w.exec(`INSERT INTO evidence_objects(id,session_id,final_key,source_sha256,sanitized_sha256,width,height,dhash,bound_capture_id,created_at)
		VALUES($1::uuid,$2,'f/'||$1::text,'x','x',1,1,$3,$4,$5)`, photo, session, s.photo, out.capture, s.uploaded)
	w.exec(`INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at) VALUES('f/'||$1::text,$2,'x','READY',$3)`, photo, session, s.uploaded.Add(day))
	w.exec(`INSERT INTO community_photo_captures(id,contributor_ref,key_id,client_capture_id,station_id,issued_at,camera_expires_at,expires_at,policy_version,presence_band)
		VALUES($1::uuid,$2,$3,$1::text,$4,$5,$6,$7,$8,NULLIF($9,'-'))`, out.capture, ref, s.who.KeyID, s.station, issued, issued.Add(window), issued.Add(day), s.policy, s.presence)
	for fuel, milli := range s.prices {
		id := newID(w)
		w.exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,
				qualifier_key,evidence_id,received_at,claimed_captured_at,policy_version,photo_capture_id)
			VALUES($1::uuid,$2,$1::text,$3,$4,'LITRE',$5,'STANDARD','',$6,$7,$7,'v1',$8)`, id, ref, s.station, fuel, milli, photo, s.at, out.capture)
		w.decision(id, "VALIDATED", 1)
		out.prices[fuel] = id
	}
	return out
}

func (w *world) decision(observation, state string, sequence int) {
	w.exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) VALUES($1,$2,$3,$4,'v1')`, newID(w), observation, sequence, state)
}

// purge deletes the stored photo of a receipt the way the evidence cleanup does.
func (w *world) purge(capture string) {
	w.exec(`UPDATE evidence_final_outputs f SET state='PURGED', purged_at=$2 FROM evidence_objects o WHERE o.final_key=f.final_key AND o.bound_capture_id=$1`, capture, w.now())
	w.exec(`UPDATE evidence_objects SET final_deleted_at=$2 WHERE bound_capture_id=$1`, capture, w.now())
}

// block is the community decision of a moderator about a driver.
func (w *world) block(p app.Principal) {
	w.exec(`INSERT INTO trust_current(contributor_ref,tier) VALUES($1,'BLOCKED')`, "token-"+p.ContributorID)
}

// typed stores a validated price without a photo.
func (w *world) typed(contributor, station string, milli int64, at time.Time) string {
	w.Helper()
	id := newID(w)
	w.exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,qualifier_key,received_at,policy_version)
		VALUES($1::uuid,$2,$1::text,$3,'GASOLINE_REGULAR','LITRE',$4,'STANDARD','',$5,'v1')`, id, "token-"+contributor, station, milli, at)
	w.decision(id, "VALIDATED", 1)
	return id
}

// record tells the coins module about a validated price inside a transaction,
// like the validation worker.
func (w *world) record(observation string) (created bool, err error) {
	w.Helper()
	err = pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) (err error) {
		created, err = w.service.RecordValidated(context.Background(), tx, observation)
		return err
	})
	return created, err
}

// visit stores and records one board and moves the clock to its settlement.
func (w *world) visit(s shot) string {
	w.Helper()
	board := w.store(s)
	for _, observation := range board.prices {
		if _, err := w.record(observation); err != nil {
			w.Fatal(err)
		}
	}
	return read[string](w, `SELECT id::text FROM coin_visits WHERE capture_id=$1`, board.capture)
}

func (w *world) settle() {
	w.Helper()
	w.at(w.now().Add(domain.SettleDelay))
	if _, err := w.service.Settle(context.Background(), 100); err != nil {
		w.Fatal(err)
	}
}

func (w *world) release() app.ReleaseResult {
	w.Helper()
	result, err := w.service.Release(context.Background(), 100)
	if err != nil {
		w.Fatal(err)
	}
	return result
}

func (w *world) decide(d app.Decision) (result app.DecisionResult, err error) {
	if d.Reviewer == "" {
		d.Reviewer = "owner"
	}
	err = pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) (err error) {
		result, err = w.service.Decide(context.Background(), tx, d)
		return err
	})
	return result, err
}

// expect compares "STATE coins reason review {flags}" of one visit.
func (w *world) expect(visit, want string) {
	w.Helper()
	got := read[string](w, `SELECT concat_ws(' ',state,coins,COALESCE(reason,'-'),review_state,flags::text) FROM coin_visits WHERE id=$1`, visit)
	if got != want {
		w.Fatalf("visit: got %q want %q", got, want)
	}
}

func (w *world) balance(p app.Principal) int {
	w.Helper()
	return read[int](w, `SELECT balance FROM coin_accounts WHERE account_id=$1`, p.AccountID)
}

// audit proves B-BR-COIN-14 for every account: the sum of the entries is the
// balance, each entry carries the running balance, and each credited visit has
// exactly its own coins in the ledger.
func (w *world) audit() {
	w.Helper()
	if broken := read[int](w, `SELECT count(*) FROM coin_accounts m
		WHERE m.balance <> COALESCE((SELECT sum(coins) FROM coin_ledger l WHERE l.account_id=m.account_id),0)`); broken != 0 {
		w.Fatalf("%d balances differ from their ledger", broken)
	}
	if broken := read[int](w, `SELECT count(*) FROM (SELECT balance_after, sum(coins) OVER (PARTITION BY account_id ORDER BY sequence) AS running,
		sequence, row_number() OVER (PARTITION BY account_id ORDER BY sequence) AS place FROM coin_ledger) l
		WHERE running <> balance_after OR sequence <> place`); broken != 0 {
		w.Fatalf("%d ledger entries break the running balance", broken)
	}
	if broken := read[int](w, `SELECT count(*) FROM coin_visits v FULL JOIN (SELECT * FROM coin_ledger WHERE kind='EARN') l ON l.visit_id=v.id
		WHERE (v.state='CREDITED') IS DISTINCT FROM (l.visit_id IS NOT NULL) OR (l.visit_id IS NOT NULL AND l.coins<>v.coins)`); broken != 0 {
		w.Fatalf("%d visits and credits disagree", broken)
	}
}

func refusedWith(err error, reason domain.ExchangeReason) bool {
	var refusal *app.ExchangeRefusal
	return errors.As(err, &refusal) && refusal.Reason == reason
}

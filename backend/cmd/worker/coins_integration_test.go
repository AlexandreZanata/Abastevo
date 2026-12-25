//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	accountadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/account/adapters"
	coinsjobs "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/adapters/jobs"
	coinsapp "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/application"
	coinsdomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/coins/domain"
	communityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/adapters"
	communitydomain "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/community/domain"
	identityadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/identity/adapters"
	subscriptionadapters "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/subscription/adapters"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// coinsWorker is the composition of main.go around the decision hook: the real
// community store, coins, notifications and queue on one migrated database.
type coinsWorker struct {
	*testing.T
	pool       *pgxpool.Pool
	coins      *coinsapp.Service
	store      *communityadapters.Store
	dispatcher *jobs.Dispatcher
	log        *bytes.Buffer
}

func newCoinsWorker(t *testing.T, enabled bool) *coinsWorker {
	t.Helper()
	return coinsWorkerOn(t, freshNativeWorkerDB(t), enabled)
}

func coinsWorkerOn(t *testing.T, pool *pgxpool.Pool, enabled bool) *coinsWorker {
	t.Helper()
	logger, out := testLogger(t)
	w := &coinsWorker{T: t, pool: pool, log: out, coins: newCoins(pool, subscriptionadapters.NewStore(pool), enabled), store: communityadapters.NewStore(pool)}
	w.store.Decided = decided(coinsVisits(w.coins, enqueueCoinsVisit, logger),
		contributionNotices(contributionProducers(pool, identityadapters.NewRegistrar(pool), accountadapters.NewPGStore(pool))))
	w.dispatcher = &jobs.Dispatcher{
		Queue: jobs.NewQueue(pool), WorkerID: "coins-test", LeaseTTL: time.Minute, RetryDelay: time.Millisecond, Log: logger,
		Handlers: map[string]jobs.Handler{
			coinsjobs.SweepKind: coinsSweepHandler(w.coins, logger), coinsjobs.VisitKind: coinsVisitHandler(w.coins, pool, logger),
		},
	}
	return w
}

func (w *coinsWorker) id() string {
	w.Helper()
	id, err := jobs.NewUUIDv4()
	if err != nil {
		w.Fatal(err)
	}
	return id
}

func (w *coinsWorker) exec(sql string, args ...any) {
	w.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.Fatalf("%v: %s", err, sql)
	}
}

func (w *coinsWorker) count(sql string, args ...any) (n int) {
	w.Helper()
	if err := w.pool.QueryRow(context.Background(), `SELECT count(*) FROM `+sql, args...).Scan(&n); err != nil {
		w.Fatalf("%v: %s", err, sql)
	}
	return n
}

// driver is an account with one contributor that joined an hour ago.
func (w *coinsWorker) driver() (account, contributor string) {
	w.Helper()
	account, contributor = w.id(), w.id()
	w.exec(`INSERT INTO accounts(id,alias,status) VALUES($1::uuid,'synthetic-'||$1::text,'active')`, account)
	w.exec(`INSERT INTO identity_contributors(id,attribution_token) VALUES($1::uuid,'token-'||$1::text)`, contributor)
	w.exec(`INSERT INTO account_contributor_bindings(account_id,contributor_id,key_fingerprint) VALUES($1,$2,'synthetic')`, account, contributor)
	w.exec(`INSERT INTO coin_accounts(account_id,joined_at,terms_version,terms_accepted_at,updated_at)
		SELECT $1,at,$2,at,at FROM (SELECT now()-interval '1 hour' AS at) t`, account, coinsdomain.CurrentTermsVersion)
	return account, contributor
}

// board stores one near receipt with prices that wait for their decision.
func (w *coinsWorker) board(contributor string, fuels ...string) (capture string, observations []string) {
	w.Helper()
	station, ref := w.id(), "token-"+contributor
	capture = w.id()
	session, photo := w.id(), w.id()
	w.exec(`INSERT INTO directory_stations(id,display_name) VALUES($1,'Posto Sintético')`, station)
	w.exec(`INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,expires_at,policy_version)
		VALUES($1::uuid,$2,$1::text,'image/jpeg',1,'x','q/'||$1::text,'READY',now()+interval '1 day','v1')`, session, ref)
	w.exec(`INSERT INTO evidence_objects(id,session_id,final_key,source_sha256,sanitized_sha256,width,height,dhash,bound_capture_id)
		VALUES($1::uuid,$2,'f/'||$1::text,'x','x',1,1,1,$3)`, photo, session, capture)
	w.exec(`INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at) VALUES('f/'||$1::text,$2,'x','READY',now()+interval '20 hours')`, photo, session)
	w.exec(`INSERT INTO community_photo_captures(id,contributor_ref,key_id,client_capture_id,station_id,issued_at,camera_expires_at,expires_at,policy_version,presence_band)
		SELECT $1::uuid,$2,'key',$1::text,$3,at,at+interval '2 minutes',at+interval '1 day','photo-capture-community-v2','NEAR' FROM (SELECT now()-interval '1 minute' AS at) t`, capture, ref, station)
	for i, fuel := range fuels {
		id := w.id()
		w.exec(`INSERT INTO community_observations(id,contributor_ref,client_submission_id,station_id,fuel_product,unit,amount_milli_brl,condition_kind,
				qualifier_key,evidence_id,received_at,claimed_captured_at,policy_version,photo_capture_id)
			VALUES($1::uuid,$2,$1::text,$3,$4,'LITRE',$5,'STANDARD','',$6,now(),now(),'v1',$7)`, id, ref, station, fuel, 5000+i, photo, capture)
		w.exec(`INSERT INTO community_observation_decisions(id,observation_id,sequence,to_state,policy_version) VALUES($1,$2,1,'VALIDATING','v1')`, w.id(), id)
		observations = append(observations, id)
	}
	return capture, observations
}

// admit is the decision that the validation job records.
func (w *coinsWorker) admit(observation string) error {
	decision, err := communitydomain.Admit(communitydomain.Observation{ID: observation, PolicyVersion: "v1"},
		communitydomain.StateValidating, communitydomain.ActorWorker, time.Now(), 2)
	if err != nil {
		return err
	}
	return w.store.RecordDecision(context.Background(), decision)
}

func (w *coinsWorker) run() {
	w.Helper()
	if found, err := w.dispatcher.RunOnce(context.Background()); err != nil || !found {
		w.Fatalf("no job ran: %v %v", found, err)
	}
}

// logged checks the line of an ended job, which names nobody.
func (w *coinsWorker) logged(created bool, secrets ...string) {
	w.Helper()
	out := w.log.String()
	if !strings.Contains(out, fmt.Sprintf(`"created":%t`, created)) {
		w.Fatalf("log: %s", out)
	}
	for _, secret := range secrets {
		if strings.Contains(out, secret) {
			w.Fatalf("the log names %s: %s", secret, out)
		}
	}
}

const validated = `community_observation_decisions WHERE observation_id=$1 AND to_state='VALIDATED'`

// B-BR-COIN-08, -19: a validated price creates its visit in the same
// transaction as its notice; a rejected price and the program off do not.
func TestCoinsVisitOfAValidatedPrice(t *testing.T) {
	w := newCoinsWorker(t, true)
	account, contributor := w.driver()
	capture, prices := w.board(contributor, "GASOLINE_REGULAR", "ETHANOL")
	for _, price := range prices {
		if err := w.admit(price); err != nil {
			t.Fatal(err)
		}
	}
	if visits, notices := w.count(`coin_visits WHERE capture_id=$1 AND account_id=$2 AND state='OPEN'`, capture, account),
		w.count(`account_notifications WHERE account_id=$1`, account); visits != 1 || notices != 2 {
		t.Fatalf("visits %d, notices %d", visits, notices)
	}
	_, refused := w.board(contributor, "GASOLINE_REGULAR")
	decision, err := communitydomain.Reject(communitydomain.Observation{ID: refused[0], PolicyVersion: "v1"},
		communitydomain.StateValidating, communitydomain.ActorWorker, []string{"synthetic"}, time.Now(), 2)
	if err != nil || w.store.RecordDecision(context.Background(), decision) != nil {
		t.Fatal(err)
	}
	w.coins.Enabled = false
	_, off := w.board(contributor, "GASOLINE_REGULAR")
	if err := w.admit(off[0]); err != nil {
		t.Fatal(err)
	}
	if visits, queued := w.count(`coin_visits`), w.count(`job_queue`); visits != 1 || queued != 0 {
		t.Fatalf("visits %d, jobs %d", visits, queued)
	}
}

// A failure inside the coins tables keeps the price and its notice, and the
// visit is created later by a job of the same transaction, also when the
// program was switched off meanwhile (B-BR-COIN-19).
func TestCoinsFailureNeverLosesAPriceOrItsVisit(t *testing.T) {
	for name, enabled := range map[string]bool{"program on": true, "switched off meanwhile": false} {
		t.Run(name, func(t *testing.T) {
			w := newCoinsWorker(t, true)
			account, contributor := w.driver()
			capture, prices := w.board(contributor, "GASOLINE_REGULAR")
			w.exec(`CREATE FUNCTION break_visits() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'synthetic failure'; END $$`)
			w.exec(`CREATE TRIGGER break_visits BEFORE INSERT ON coin_visits FOR EACH ROW EXECUTE FUNCTION break_visits()`)
			if err := w.admit(prices[0]); err != nil {
				t.Fatalf("the price was refused: %v", err)
			}
			if decided, notices, queued := w.count(validated, prices[0]), w.count(`account_notifications WHERE account_id=$1`, account),
				w.count(`job_queue WHERE kind='coins-visit' AND status='queued'`); decided != 1 || notices != 1 || queued != 1 {
				t.Fatalf("decisions %d, notices %d, jobs %d", decided, notices, queued)
			}
			w.coins.Enabled = enabled
			// Five tries were the whole life of this job once, and they ended
			// within minutes. The receipt lives for a day.
			for attempt := range 5 {
				w.run()
				if waits := w.count(`job_queue WHERE kind='coins-visit' AND status='queued' AND attempts=$1
					AND not_before > now() + interval '50 seconds'`, attempt+1); waits != 1 {
					t.Fatalf("failed attempt %d does not wait for the next one", attempt+1)
				}
				w.exec(`UPDATE job_queue SET not_before=now() WHERE kind='coins-visit'`)
			}
			w.exec(`DROP TRIGGER break_visits ON coin_visits`)
			w.run()
			if visits, waiting := w.count(`coin_visits WHERE capture_id=$1`, capture), w.count(`job_queue WHERE kind='coins-visit' AND status<>'done'`); visits != 1 || waiting != 0 {
				t.Fatalf("visits %d, unfinished jobs %d", visits, waiting)
			}
			w.logged(true, prices[0], capture, account)
		})
	}
}

// B-BR-COIN-01: a driver who left while the visit waited gets none, and the
// log says so.
func TestAPostponedVisitOfADriverWhoLeft(t *testing.T) {
	w := newCoinsWorker(t, true)
	account, contributor := w.driver()
	_, prices := w.board(contributor, "GASOLINE_REGULAR")
	payload, dedupe, err := coinsjobs.VisitJob(prices[0])
	if err != nil {
		t.Fatal(err)
	}
	w.exec(`UPDATE coin_accounts SET left_at=now() WHERE account_id=$1`, account)
	if err := pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error {
		return enqueueCoinsVisit(context.Background(), tx, coinsjobs.VisitKind, payload, dedupe)
	}); err != nil {
		t.Fatal(err)
	}
	w.run()
	if visits, waiting := w.count(`coin_visits`), w.count(`job_queue WHERE status<>'done'`); visits != 0 || waiting != 0 {
		t.Fatalf("visits %d, unfinished jobs %d", visits, waiting)
	}
	w.logged(false, prices[0], account)
}

// When not even the job can be stored nothing commits, so the validation job
// retries the whole decision.
func TestCoinsJobAndPriceCommitTogether(t *testing.T) {
	w := newCoinsWorker(t, true)
	_, contributor := w.driver()
	_, prices := w.board(contributor, "GASOLINE_REGULAR")
	logger, _ := testLogger(t)
	broken := errors.New("synthetic queue failure")
	w.store.Decided = coinsVisits(&fakeRecorder{on: true, err: coinsdomain.ErrUnavailable},
		func(context.Context, pgx.Tx, string, []byte, string) error { return broken }, logger)
	if err := w.admit(prices[0]); !errors.Is(err, broken) || w.count(validated, prices[0]) != 0 {
		t.Fatalf("half a decision: %v", err)
	}
}

// Boards of one driver decided at the same time neither deadlock nor lose a
// price or a visit.
func TestConcurrentDecisionsOfOneDriver(t *testing.T) {
	w := newCoinsWorker(t, true)
	account, contributor := w.driver()
	var prices []string
	for range 4 {
		_, board := w.board(contributor, "GASOLINE_REGULAR", "ETHANOL", "DIESEL_S10")
		prices = append(prices, board...)
	}
	var group sync.WaitGroup
	for _, price := range prices {
		group.Go(func() {
			if err := w.admit(price); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if visits, notices, queued := w.count(`coin_visits WHERE account_id=$1`, account), w.count(`account_notifications WHERE account_id=$1`, account),
		w.count(`job_queue`); visits != 4 || notices != 12 || queued != 0 {
		t.Fatalf("visits %d, notices %d, postponed %d", visits, notices, queued)
	}
}

// B-BR-COIN-19: the scheduled sweep finishes visits after the program went
// off, and a waiting pass is not queued twice.
func TestCoinsSweepRunsWithTheProgramOff(t *testing.T) {
	w := newCoinsWorker(t, true)
	_, contributor := w.driver()
	_, prices := w.board(contributor, "GASOLINE_REGULAR")
	if err := w.admit(prices[0]); err != nil {
		t.Fatal(err)
	}
	w.coins.Enabled = false
	w.exec(`UPDATE coin_visits SET settle_after=now()-interval '1 second'`)
	scheduler := jobs.NewScheduler(w.pool, []jobs.Schedule{coinsjobs.SweepSchedule()})
	for range 2 {
		if handled, err := scheduler.Tick(context.Background()); err != nil || handled != 1 {
			t.Fatal(handled, err)
		}
	}
	if queued := w.count(`job_queue WHERE kind='coins-sweep'`); queued != 1 {
		t.Fatalf("queued passes: %d", queued)
	}
	w.run()
	if settled := w.count(`coin_visits WHERE state='PENDING' AND coins=20 AND review_state='WAITING'`); settled != 1 {
		t.Fatal("the visit did not settle")
	}
}

// B-BR-COIN-20: the export section belongs to the contributor's own account
// and is absent without the program.
func TestCoinsExportSection(t *testing.T) {
	w := newCoinsWorker(t, false)
	account, contributor := w.driver()
	section, err := coinsExport(context.Background(), w.coins, contributor, "token-"+contributor)
	if err != nil || section == nil || section.OwnerRef != "token-"+contributor || !json.Valid(section.Data) ||
		!strings.Contains(string(section.Data), `"terms_version":"coins-terms-v1"`) || strings.Contains(string(section.Data), account) {
		t.Fatalf("section: %+v %v", section, err)
	}
	stranger := w.id()
	w.exec(`INSERT INTO identity_contributors(id,attribution_token) VALUES($1::uuid,'token-'||$1::text)`, stranger)
	if section, err := coinsExport(context.Background(), w.coins, stranger, "token-"+stranger); err != nil || section != nil {
		t.Fatalf("a contributor without the program: %+v %v", section, err)
	}
}

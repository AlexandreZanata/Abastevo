//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/e2e"
)

// seam is the joined product: the real API and the real worker processes with
// the runtime role, a private object store and the synthetic stations.
type seam struct {
	coinsAPI
	t      *testing.T
	target *e2e.Target
}

// change may give the API and the worker other settings than the stack does.
func newSeam(t *testing.T, change ...func(env []string) []string) seam {
	t.Helper()
	ownerDSN, owner := migratedDatabase(t, "api_seam")
	login := newRuntimeLogin(t, owner)
	applyRuntimeScript(t, owner, login)
	pool, err := pgxpool.New(t.Context(), ownerDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	operator := e2e.Operator{Pool: pool}
	if err := operator.Seed(t.Context()); err != nil {
		t.Fatal(err)
	}
	setting := func(name string) string { return os.Getenv("ANPFUEL_TEST_STORAGE_" + name) }
	if setting("ENDPOINT") == "" {
		t.Fatal("ANPFUEL_TEST_STORAGE_ENDPOINT must name a disposable object store")
	}
	stack, err := e2e.NewStack(t.Context(), t.TempDir(), e2e.StackOptions{
		ProviderOptions: e2e.ProviderOptions{Storage: setting("ENDPOINT"), Bucket: setting("BUCKET")},
		StorageRegion:   setting("REGION"), StorageAccess: setting("ACCESS_KEY_ID"), StorageSecret: setting("SECRET_ACCESS_KEY"),
	})
	if err != nil {
		t.Fatal(err)
	}
	target := &e2e.Target{Stack: stack, Operator: operator}
	settings := stack.Env()
	for _, apply := range change {
		settings = apply(settings)
	}
	api, env := startAPIProcess(t, login.dsn(t, ownerDSN), settings...)
	startWorkerProcess(t, env, pool)
	target.API = api.base
	s := seam{coinsAPI: coinsAPI{owner: pool, stack: stack}, t: t, target: target}
	s.until("a healthy evidence sweep", "EXISTS (SELECT 1 FROM evidence_sweep_observation WHERE healthy AND finished_at IS NOT NULL)")
	return s
}

func (s seam) count(query string, args ...any) (n int) {
	s.t.Helper()
	if err := s.owner.QueryRow(context.Background(), "SELECT count(*) FROM "+query, args...).Scan(&n); err != nil {
		s.t.Fatalf("%v: %s", err, query)
	}
	return n
}

// until waits for a condition; the failure shows the unfinished jobs.
func (s seam) until(what, condition string, args ...any) {
	s.t.Helper()
	for deadline := time.Now().Add(40 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		var holds bool
		if err := s.owner.QueryRow(context.Background(), "SELECT "+condition, args...).Scan(&holds); err != nil {
			s.t.Fatalf("%s: %v", what, err)
		}
		if holds {
			return
		}
		if time.Now().After(deadline) {
			var jobs []string
			_ = s.owner.QueryRow(context.Background(), `SELECT array_agg(kind||' '||status||' '||attempts||' '||last_error) FROM job_queue WHERE status<>'done'`).Scan(&jobs)
			s.t.Fatalf("%s did not happen; unfinished jobs: %v", what, jobs)
		}
	}
}

// drained waits until no job of these kinds is left to run, and none is dead.
func (s seam) drained(kinds ...string) {
	s.t.Helper()
	s.until("the end of the jobs "+kinds[0], `NOT EXISTS (SELECT 1 FROM job_queue WHERE kind = ANY($1) AND status<>'done' AND not_before <= now() + interval '1 hour')`, kinds)
}

// hold makes every write of this kind wait until the returned function runs.
func (s seam) hold(key int, event, table, when string) (release func()) {
	s.t.Helper()
	name := "seam_hold_" + strconv.Itoa(key)
	s.exec(s.t, `CREATE OR REPLACE FUNCTION `+name+`() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN
		PERFORM pg_advisory_xact_lock_shared(`+strconv.Itoa(key)+`); RETURN COALESCE(NEW, OLD); END'`)
	s.exec(s.t, `CREATE TRIGGER `+name+` BEFORE `+event+` ON `+table+` FOR EACH ROW `+when+` EXECUTE FUNCTION `+name+`()`)
	conn, err := s.owner.Acquire(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	if _, err := conn.Exec(s.t.Context(), "SELECT pg_advisory_lock($1)", key); err != nil {
		s.t.Fatal(err)
	}
	done := false
	release = func() {
		if done {
			return
		}
		done = true
		if _, err := conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", key); err != nil {
			s.t.Error(err)
		}
		conn.Release()
		s.exec(s.t, `DROP TRIGGER `+name+` ON `+table)
	}
	s.t.Cleanup(release)
	return release
}

func (s seam) waiting(key int) {
	s.t.Helper()
	s.until("the held write "+strconv.Itoa(key), "EXISTS (SELECT 1 FROM pg_locks WHERE locktype='advisory' AND objid=$1 AND NOT granted)", key)
}

// failOnce makes the next insert into the table fail, and no later one.
func (s seam) failOnce(table string) {
	s.t.Helper()
	name := "seam_once_" + table
	s.exec(s.t, `CREATE SEQUENCE `+name)
	s.exec(s.t, `GRANT USAGE ON SEQUENCE `+name+` TO PUBLIC`)
	s.exec(s.t, `CREATE FUNCTION `+name+`() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN
		IF nextval(''`+name+`'') = 1 THEN RAISE EXCEPTION ''synthetic failure''; END IF; RETURN NEW; END'`)
	s.exec(s.t, `CREATE TRIGGER `+name+` BEFORE INSERT ON `+table+` FOR EACH ROW EXECUTE FUNCTION `+name+`()`)
}

func seamBoard(t *testing.T) []byte {
	t.Helper()
	var noise [64]uint8
	for i := range noise {
		noise[i] = uint8(rand.IntN(256))
	}
	picture := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			picture.Set(x, y, color.Gray{Y: noise[y/8*8+x/8]})
		}
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, picture, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// shot is one receipt with its completed upload, waiting for the worker's check.
type shot struct {
	m                                 *e2e.Member
	capture, upload, station, takenAt string
}

func keyed(m *e2e.Member, path, key string, body e2e.Body) e2e.Answer {
	request := m.Device.Signed(http.MethodPost, path, body)
	request.Header.Set("Idempotency-Key", key)
	return m.Send(request)
}

// send photographs station n (1 to 6) like the app, up to the completed upload.
func (s seam) send(m *e2e.Member, n int, photo []byte) shot {
	s.t.Helper()
	out := shot{m: m, station: coinsStation(n)}
	out.capture = capture(s.t, m, e2e.NewID(s.t), out.station, location(-15.6005+float64(n-1)*0.01, -56.10, nil)).Want(http.StatusCreated).Text("capture_id")
	out.takenAt = time.Now().UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano)
	sum := sha256.Sum256(photo)
	upload := m.Device.SignedPost("/v1/uploads", e2e.Body{"client_submission_id": e2e.NewID(s.t), "content_type": "image/jpeg",
		"size_bytes": len(photo), "sha256": hex.EncodeToString(sum[:]), "photo_capture_id": out.capture, "station_id": out.station,
		"captured_at": out.takenAt}).Want(http.StatusCreated)
	target, err := url.Parse(upload.Text("url"))
	if err != nil {
		s.t.Fatal(err)
	}
	put := m.Request(http.MethodPut, target.RequestURI(), photo)
	put.Header.Set("Content-Type", "image/jpeg")
	m.Send(put).Want(http.StatusNoContent)
	out.upload = upload.Text("upload_id")
	m.Device.SignedPost("/v1/uploads/"+out.upload+"/complete", e2e.Body{}).Want(http.StatusAccepted)
	return out
}

// price sends one price of a checked photo and returns the observation.
func (s seam) price(p shot, product string, milli int) string {
	s.t.Helper()
	s.until("the photo check", "EXISTS (SELECT 1 FROM evidence_sessions WHERE id=$1 AND status='READY')", p.upload)
	ready := p.m.Send(p.m.Device.Signed(http.MethodGet, "/v1/uploads/"+p.upload, nil)).Want(http.StatusOK)
	key := e2e.NewID(s.t)
	keyed(p.m, "/v1/observations", key, e2e.Body{"client_submission_id": key, "station_id": p.station, "fuel_product": product,
		"price": e2e.Body{"amount_milli_brl": milli, "currency": "BRL", "unit": "L"}, "condition": e2e.Body{"kind": "STANDARD"},
		"evidence_id": ready.Text("evidence_id"), "photo_capture_id": p.capture, "claimed_captured_at": p.takenAt,
	}).Want(http.StatusCreated)
	var observation string
	if err := s.owner.QueryRow(s.t.Context(), "SELECT id FROM community_observations WHERE client_submission_id=$1", key).Scan(&observation); err != nil {
		s.t.Fatal(err)
	}
	s.until("the validation", "EXISTS (SELECT 1 FROM community_observation_decisions WHERE observation_id=$1 AND to_state='VALIDATED')", observation)
	return observation
}

func (s seam) join() *e2e.Member {
	s.t.Helper()
	m := e2e.NewMember(s.t, s.target)
	m.Signed("/v1/coins/join", e2e.Body{"installation_id": e2e.NewID(s.t), "terms_version": "coins-terms-v1"}).Want(http.StatusOK)
	return m
}

// A photo checked in the serial photo slot gives one coin visit: with a failed
// check, a failed first write of the visit, replayed jobs, refused photos and a
// coins pass that runs while the check is still in progress.
func TestSeamPhotoCheckGivesOneCoinVisit(t *testing.T) {
	s := newSeam(t)
	m := s.join()
	visits := func(capture string) int {
		return s.count("coin_visits WHERE capture_id=$1 AND account_id=$2", capture, m.ID)
	}

	// One board with two fuels: one visit, checked by the photo slot.
	photo := seamBoard(t)
	first := s.send(m, 5, photo)
	s.price(first, "GASOLINE_REGULAR", 6190)
	s.price(first, "ETHANOL", 4190)
	if n := visits(first.capture); n != 1 {
		t.Fatalf("visits of the first board: %d", n)
	}
	if n := s.count("job_queue WHERE kind='verify-evidence' AND worker_id='worker-1-verify-evidence' AND status='done'"); n != 1 {
		t.Fatalf("checks in the photo slot: %d", n)
	}

	// The check stops in the middle. The coins pass of the general lane settles
	// the earlier visit meanwhile.
	release := s.hold(7001, "INSERT", "evidence_objects", "")
	second := s.send(m, 4, seamBoard(t))
	s.waiting(7001)
	s.exec(t, "UPDATE coin_visits SET settle_after=now() WHERE capture_id=$1", first.capture)
	if err := s.target.Operator.RunJob(t.Context(), "coins-sweep"); err != nil {
		t.Fatal(err)
	}
	s.until("the coins pass during the check", "EXISTS (SELECT 1 FROM coin_visits WHERE capture_id=$1 AND state='PENDING')", first.capture)
	if n := s.count("evidence_sessions WHERE id=$1 AND status='VERIFYING'", second.upload); n != 1 {
		t.Fatal("the check ended before the pass: nothing ran at the same moment")
	}
	release()
	s.price(second, "GASOLINE_REGULAR", 6090)

	// The check fails once and the first write of the visit fails once.
	s.failOnce("evidence_objects")
	third := s.send(m, 3, seamBoard(t))
	s.until("the failed check", "EXISTS (SELECT 1 FROM job_queue WHERE kind='verify-evidence' AND payload->>'upload_id'=$1 AND attempts=1 AND status<>'done' AND last_error<>'')", third.upload)
	// The retry is due one minute later: by then the lease of the failed write
	// ended and the sweep removed the copy it may have left.
	s.exec(t, "UPDATE evidence_final_outputs SET lease_until=now() WHERE session_id=$1", third.upload)
	if err := s.target.Operator.RunJob(t.Context(), "evidence-sweep"); err != nil {
		t.Fatal(err)
	}
	s.until("the removal of the unfinished copy", "EXISTS (SELECT 1 FROM evidence_final_outputs WHERE session_id=$1 AND state='PENDING')", third.upload)
	s.exec(t, "UPDATE job_queue SET not_before=now() WHERE kind='verify-evidence' AND payload->>'upload_id'=$1", third.upload)
	s.failOnce("coin_visits")
	s.price(third, "GASOLINE_REGULAR", 5990)
	s.until("the postponed visit", "EXISTS (SELECT 1 FROM coin_visits WHERE capture_id=$1)", third.capture)
	if n := s.count("job_queue WHERE kind='coins-visit' AND status='done'"); n != 1 {
		t.Fatalf("postponed visit jobs: %d", n)
	}

	// Every job of these photos runs again.
	s.drained("verify-evidence", "validate-observation", "coins-visit")
	s.exec(t, `INSERT INTO job_queue(id,kind,payload,dedupe_key) SELECT gen_random_uuid(),kind,payload,'replay:'||id
		FROM job_queue WHERE kind IN ('verify-evidence','validate-observation','coins-visit')`)
	s.drained("verify-evidence", "validate-observation", "coins-visit")

	// The same photo again, and bytes that are no photo, are refused.
	for name, refused := range map[string][]byte{"the same photo": photo, "no photo": bytes.Repeat([]byte("x"), 2048)} {
		p := s.send(m, 2, refused)
		s.until("the refusal of "+name, "EXISTS (SELECT 1 FROM evidence_sessions WHERE id=$1 AND status='REJECTED')", p.upload)
		key := e2e.NewID(t)
		answer := keyed(m, "/v1/observations", key, e2e.Body{"client_submission_id": key, "station_id": p.station, "fuel_product": "GASOLINE_REGULAR",
			"price": e2e.Body{"amount_milli_brl": 5890, "currency": "BRL", "unit": "L"}, "condition": e2e.Body{"kind": "STANDARD"},
			"photo_capture_id": p.capture, "claimed_captured_at": p.takenAt})
		if got := s.count("community_observations WHERE photo_capture_id=$1", p.capture); got != 0 {
			t.Fatalf("%s: a price was stored (%s)", name, answer.Raw)
		}
		if n := visits(p.capture); n != 0 {
			t.Fatalf("%s: visits %d", name, n)
		}
	}

	for name, p := range map[string]shot{"first": first, "second": second, "third": third} {
		if n := visits(p.capture); n != 1 {
			t.Errorf("visits of the %s board: %d", name, n)
		}
	}
	if total, dead := s.count("coin_visits WHERE account_id=$1", m.ID), s.count("job_queue WHERE status='dead'"); total != 3 || dead != 0 {
		t.Errorf("visits %d, dead jobs %d", total, dead)
	}
}

// A year later the record of a photo is gone (B-BR-C03). The same bytes are then
// a new photo with a visit of its own, and the coins of the first visit are
// neither paid again nor taken back.
func TestSeamTheSamePhotoAYearLater(t *testing.T) {
	s := newSeam(t)
	m, photo := s.join(), seamBoard(t)
	run := func(kind string) {
		t.Helper()
		if err := s.target.Operator.RunJob(t.Context(), kind); err != nil {
			t.Fatal(err)
		}
		s.drained(kind)
	}
	refused := func(when string) {
		t.Helper()
		p := s.send(m, 4, photo)
		s.until("the refusal "+when, "EXISTS (SELECT 1 FROM evidence_sessions WHERE id=$1 AND status='REJECTED' AND 'duplicate-photo'=ANY(status_reason))", p.upload)
	}
	first := s.send(m, 5, photo)
	s.price(first, "GASOLINE_REGULAR", 6190)
	refused("on the same day")

	// The visit is paid as it would be two days later.
	var visit string
	if err := s.owner.QueryRow(t.Context(), "SELECT id FROM coin_visits WHERE capture_id=$1", first.capture).Scan(&visit); err != nil {
		t.Fatal(err)
	}
	s.exec(t, "UPDATE coin_visits SET settle_after=now() WHERE id=$1", visit)
	run("coins-sweep")
	s.exec(t, `UPDATE coin_visits SET received_at=received_at-interval '3 days', review_deadline=review_deadline-interval '3 days', release_at=release_at-interval '3 days' WHERE id=$1`, visit)
	run("coins-sweep")
	coins := func() (text string) {
		t.Helper()
		if err := s.owner.QueryRow(t.Context(), `SELECT v.state||' '||v.coins||' balance '||m.balance||' entries '||
			(SELECT count(*)||' sum '||sum(coins) FROM coin_ledger WHERE account_id=m.account_id)
			FROM coin_visits v JOIN coin_accounts m USING(account_id) WHERE v.id=$1`, visit).Scan(&text); err != nil {
			t.Fatal(err)
		}
		return text
	}
	const paid = "CREDITED 20 balance 20 entries 1 sum 20"
	if got := coins(); got != paid {
		t.Fatalf("the first visit: %s", got)
	}

	pass := func(months int) {
		t.Helper()
		for table, columns := range map[string][]string{
			"evidence_sessions":        {"created_at", "updated_at", "expires_at"},
			"evidence_objects":         {"created_at", "received_at"},
			"evidence_final_outputs":   {"created_at", "deadline_at"},
			"community_photo_captures": {"issued_at", "captured_at", "camera_expires_at", "expires_at"},
			"coin_visits":              {"received_at", "review_deadline", "settle_after", "settled_at", "release_at", "closed_at"},
		} {
			for i, column := range columns {
				columns[i] = column + "=" + column + "-interval '" + strconv.Itoa(months) + " months'"
			}
			s.exec(t, "UPDATE "+table+" SET "+strings.Join(columns, ","))
		}
		run("evidence-sweep")
		run("coins-sweep")
		run("privacy-retention")
		s.until("a healthy evidence sweep", "EXISTS (SELECT 1 FROM evidence_sweep_observation WHERE healthy AND finished_at IS NOT NULL)")
	}
	pass(11)
	if n := s.count("evidence_objects") + s.count("community_photo_captures") + s.count("coin_visits WHERE capture_id IS NOT NULL"); n != 0 {
		t.Fatalf("%d rows still name the first photo", n)
	}
	if got := coins(); got != paid {
		t.Fatalf("eleven months later: %s", got)
	}
	refused("eleven months later")
	pass(2)
	if n := s.count("evidence_final_outputs"); n != 0 {
		t.Fatalf("%d records after thirteen months", n)
	}

	again := s.send(m, 4, photo)
	s.price(again, "GASOLINE_REGULAR", 6090)
	// Every job of the first photo runs again without its record.
	s.exec(t, `INSERT INTO job_queue(id,kind,payload,dedupe_key) SELECT gen_random_uuid(),kind,payload,'replay:'||id
		FROM job_queue WHERE kind IN ('verify-evidence','validate-observation','coins-visit')`)
	s.drained("verify-evidence", "validate-observation", "coins-visit")
	run("coins-sweep")
	if got := coins(); got != paid {
		t.Errorf("the first visit after its record left: %s", got)
	}
	if n, dead := s.count("coin_visits WHERE account_id=$1 AND capture_id=$2", m.ID, again.capture), s.count("job_queue WHERE status='dead'"); n != 1 || dead != 0 || s.count("coin_visits") != 2 {
		t.Errorf("visits of the new photo %d of %d, dead jobs %d", n, s.count("coin_visits"), dead)
	}
	if n := s.count("evidence_final_outputs WHERE session_id=$1 AND state='READY'", again.upload); n != 1 {
		t.Errorf("records of the new photo: %d", n)
	}
}

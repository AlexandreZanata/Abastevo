//go:build integration

package adapters

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	evidence "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/evidence"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
)

// registryNow is the clock of the purge; the records are dated around it.
var registryNow = time.Date(2028, time.February, 29, 10, 0, 0, 0, time.UTC)

func registryExec(t *testing.T, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%v: %s", err, sql)
	}
}

func registryKeys(t *testing.T, pool *pgxpool.Pool) (keys []string) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT COALESCE(array_agg(final_key ORDER BY final_key),'{}') FROM evidence_final_outputs`).Scan(&keys); err != nil {
		t.Fatal(err)
	}
	return keys
}

// oldRecords adds n confirmed deletions of thirteen months ago, one second apart.
func oldRecords(t *testing.T, pool *pgxpool.Pool, session string, n int) {
	t.Helper()
	registryExec(t, pool, `INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at,created_at,purged_at)
		SELECT 'f/old-'||lpad(i::text,5,'0'),$1,'','PURGED',at+interval '24 hours',at,at+interval '22 hours'
		FROM generate_series(1,$2::int) i, LATERAL (SELECT $3::timestamptz-interval '13 months'+i*interval '1 second' AS at) born`, session, n, registryNow)
}

// B-BR-C03: a record leaves twelve months after the first submission, and only
// when its copy is confirmed gone and no hash row still names it.
func TestPhotoRegistryEndsOnlyFinishedRecords(t *testing.T) {
	s, pool := freshStore(t)
	sess, _ := finalVerifyingFixture(t, s)
	cutoff := time.Date(2027, time.February, 28, 10, 0, 0, 0, time.UTC)
	const lease = `gen_random_uuid(),now()+interval '30 seconds'`
	record := func(key, state, lease string, created time.Time, purged any) {
		t.Helper()
		registryExec(t, pool, `INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,lease_nonce,lease_until,deadline_at,created_at,purged_at)
			VALUES($1,$2,'',$3,`+lease+`,$4::timestamptz+interval '24 hours',$4,$5)`, key, sess.ID, state, created, purged)
	}
	object := func(key string, deleted any) {
		t.Helper()
		registryExec(t, pool, `INSERT INTO evidence_objects(id,session_id,final_key,source_sha256,sanitized_sha256,width,height,dhash,created_at,final_deleted_at)
			VALUES(gen_random_uuid(),$1,$2,'','',1,1,0,$3,$4)`, sess.ID, key, cutoff.AddDate(-1, 0, 0), deleted)
	}
	old, due := cutoff.AddDate(-1, 0, 0), cutoff.Add(-time.Microsecond)
	record("f/due", "PURGED", "NULL,NULL", due, due)
	record("f/due-oldest", "PURGED", "NULL,NULL", old, old)
	// The copy left late: the period still counts from the first submission.
	record("f/due-purged-late", "PURGED", "NULL,NULL", due, registryNow)
	record("f/keep-equal", "PURGED", "NULL,NULL", cutoff, cutoff)
	record("f/keep-recent", "PURGED", "NULL,NULL", registryNow.AddDate(0, -11, 0), registryNow)
	record("f/keep-unconfirmed", "PURGED", "NULL,NULL", old, nil)
	// Only the state says that the copy is gone, not a date left from before.
	record("f/keep-pending", "PENDING", "NULL,NULL", old, old)
	record("f/keep-writing", "WRITING", lease, old, old)
	record("f/keep-ready", "READY", "NULL,NULL", old, old)
	record("f/keep-purging", "PURGING", lease, old, old)
	record("f/keep-hash-row", "PURGED", "NULL,NULL", old, old)
	object("f/keep-hash-row", old)
	record("f/keep-live-row", "PURGED", "NULL,NULL", old, old)
	object("f/keep-live-row", nil)

	n, oldest, err := s.PurgePhotoRegistry(t.Context(), registryNow, 100)
	if err != nil || n != 3 || !oldest.Equal(old) {
		t.Errorf("purged %d, oldest %s, %v", n, oldest, err)
	}
	kept := []string{"f/keep-equal", "f/keep-hash-row", "f/keep-live-row", "f/keep-pending", "f/keep-purging", "f/keep-ready", "f/keep-recent", "f/keep-unconfirmed", "f/keep-writing"}
	if got := registryKeys(t, pool); !slices.Equal(got, kept) {
		t.Errorf("records left %v", got)
	}
	if n, oldest, err := s.PurgePhotoRegistry(t.Context(), registryNow, 100); err != nil || n != 0 || !oldest.IsZero() {
		t.Errorf("second run: %d %s %v", n, oldest, err)
	}

	// The hash row leaves at 90 days with the help of the record, and the record after it.
	if n, err := s.PurgeObjectsBefore(t.Context(), registryNow.Add(-application.HashRetention)); err != nil || n != 1 {
		t.Fatal("the hash row of a kept record did not leave", n, err)
	}
	if n, _, err := s.PurgePhotoRegistry(t.Context(), registryNow, 100); err != nil || n != 1 || slices.Contains(registryKeys(t, pool), "f/keep-hash-row") {
		t.Errorf("after the hash row: %d %v, left %v", n, err, registryKeys(t, pool))
	}
	for name, bad := range map[string]func() error{
		"no clock": func() error { _, _, err := s.PurgePhotoRegistry(t.Context(), time.Time{}, 100); return err },
		"no batch": func() error { _, _, err := s.PurgePhotoRegistry(t.Context(), registryNow, 0); return err },
	} {
		if bad() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// B-BR-C03: until the record leaves, the same bytes are a repeated photo; after
// it, they are a new photo with its own copy, deadline and record.
func TestTheSameBytesAreANewPhotoAfterTheRegistry(t *testing.T) {
	s, pool := freshStore(t)
	ctx := t.Context()
	first, obj := finalVerifyingFixture(t, s)
	authority, err := s.BeginVerificationWrite(ctx, first.ID, obj.FinalKey, obj.SanitizedSHA256, newUUIDv4must(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecordVerifiedGuarded(ctx, first.ID, obj, authority); err != nil {
		t.Fatal(err)
	}
	if deleted, err := s.DeleteFinalCopy(ctx, obj.ID, obj.FinalKey, first.CreatedAt.Add(application.CopyRetention), func(context.Context, string) error { return nil }); err != nil || !deleted {
		t.Fatal(deleted, err)
	}
	registryExec(t, pool, `UPDATE evidence_objects SET created_at=created_at-interval '91 days'`)
	if n, err := s.PurgeObjectsBefore(ctx, time.Now().Add(-application.HashRetention)); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	ends := first.CreatedAt.UTC().AddDate(0, application.PhotoRegistryMonths, 0)
	try := func() (domain.Session, ObjectData, application.FinalWrite) {
		t.Helper()
		sess, data := finalVerifyingFixture(t, s)
		got, err := s.BeginVerificationWrite(ctx, sess.ID, data.FinalKey, data.SanitizedSHA256, newUUIDv4must(t))
		if err != nil {
			t.Fatal(err)
		}
		return sess, data, got
	}
	if n, _, err := s.PurgePhotoRegistry(ctx, ends.Add(-time.Hour), 100); err != nil || n != 0 {
		t.Fatal("the record left before twelve months", n, err)
	}
	if _, _, got := try(); !got.Reused {
		t.Fatal("repeated bytes accepted while the record lives")
	}
	if n, _, err := s.PurgePhotoRegistry(ctx, ends.Add(48*time.Hour), 100); err != nil || n != 1 {
		t.Fatal("the record outlived twelve months", n, err)
	}
	second, data, got := try()
	if got.Reused || got.Nonce == "" {
		t.Fatalf("the same bytes after the record: %+v", got)
	}
	if id, err := s.RecordVerifiedGuarded(ctx, second.ID, data, got); err != nil || id != data.ID {
		t.Fatal(id, err)
	}
	row, err := evidence.New(pool).GetFinalOutputForUpdate(ctx, data.FinalKey)
	if err != nil || uuidString(row.SessionID) != second.ID || row.State != "READY" || !row.CreatedAt.Time.Equal(second.CreatedAt) || !row.DeadlineAt.Time.Equal(second.CreatedAt.Add(application.CopyRetention)) {
		t.Fatal("the new photo did not get a record of its own", row, err)
	}
	// Its first session stays finished: the old submission gets no second copy.
	if again, err := s.BeginVerificationWrite(ctx, first.ID, obj.FinalKey, obj.SanitizedSHA256, newUUIDv4must(t)); !errors.Is(err, domain.ErrBadTransition) {
		t.Errorf("first session again: %+v %v", again, err)
	}
	if _, _, got := try(); !got.Reused {
		t.Error("the new record does not refuse the next repetition")
	}
}

// Batches are bounded and oldest first, a failed one removes nothing, a restart
// goes on, and workers at the same time share the records without a repetition.
func TestPhotoRegistryPurgeIsBoundedAndSafeWithTwoWorkers(t *testing.T) {
	s, pool := freshStore(t)
	ctx := t.Context()
	sess, _ := finalVerifyingFixture(t, s)
	oldRecords(t, pool, sess.ID, 205)
	left := func() int { return len(registryKeys(t, pool)) }

	registryExec(t, pool, `CREATE FUNCTION fail_registry_purge() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
		IF OLD.final_key='f/old-00003' THEN RAISE EXCEPTION 'synthetic purge fault'; END IF; RETURN OLD; END $$;
		CREATE TRIGGER fail_registry_purge BEFORE DELETE ON evidence_final_outputs FOR EACH ROW EXECUTE FUNCTION fail_registry_purge()`)
	if n, _, err := s.PurgePhotoRegistry(ctx, registryNow, 100); err == nil || n != 0 || left() != 205 {
		t.Errorf("failed purge: %d %v, left %d", n, err, left())
	}
	registryExec(t, pool, `DROP TRIGGER fail_registry_purge ON evidence_final_outputs`)

	readOnly, err := pgxpool.ParseConfig(pool.Config().ConnString())
	if err != nil {
		t.Fatal(err)
	}
	readOnly.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	replica, err := pgxpool.NewWithConfig(ctx, readOnly)
	if err != nil {
		t.Fatal(err)
	}
	defer replica.Close()
	if n, _, err := NewStore(replica).PurgePhotoRegistry(ctx, registryNow, 100); err == nil || n != 0 || left() != 205 {
		t.Errorf("read-only database: %d %v, left %d", n, err, left())
	}

	for _, want := range []int64{100, 100, 5, 0} {
		if n, _, err := NewStore(pool).PurgePhotoRegistry(ctx, registryNow, 100); err != nil || n != want {
			t.Fatal(n, err, "want", want)
		}
		if keys := registryKeys(t, pool); want == 100 && len(keys) == 105 && keys[0] != "f/old-00101" {
			t.Error("a younger record left first:", keys[0])
		}
	}

	oldRecords(t, pool, sess.ID, 205)
	other, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback(context.Background()) }()
	if _, err := other.Exec(ctx, `SELECT 1 FROM evidence_final_outputs WHERE final_key<='f/old-00100' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	limited, stop := context.WithTimeout(ctx, 10*time.Second)
	n, _, err := s.PurgePhotoRegistry(limited, registryNow, 100)
	stop()
	if keys := registryKeys(t, pool); err != nil || n != 100 || len(keys) != 105 || keys[100] != "f/old-00201" {
		t.Errorf("beside a worker that holds a batch: %d %v, left %d", n, err, len(keys))
	}
	if err := other.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	counts := make(chan int64, 12)
	var workers sync.WaitGroup
	for range 12 {
		workers.Go(func() {
			n, _, err := NewStore(pool).PurgePhotoRegistry(ctx, registryNow, 20)
			if err != nil || n > 20 {
				t.Error(n, err)
			}
			counts <- n
		})
	}
	workers.Wait()
	close(counts)
	var total int64
	for n := range counts {
		total += n
	}
	if total != 105 || left() != 0 {
		t.Errorf("twelve workers removed %d records, left %d", total, left())
	}
}

// A record leaves while the same bytes arrive: the submission is told that the
// photo is repeated or gets a photo of its own, and never fails.
func TestPhotoRegistryPurgeMeetsTheSameBytes(t *testing.T) {
	s, pool := freshStore(t)
	ctx := t.Context()
	keeper, data := finalVerifyingFixture(t, s)
	record := func() {
		t.Helper()
		registryExec(t, pool, `DELETE FROM evidence_final_outputs`)
		registryExec(t, pool, `INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at,created_at,purged_at)
			VALUES($1,$2,'','PURGED',$3,$3,$3)`, data.FinalKey, keeper.ID, registryNow.AddDate(-2, 0, 0))
	}
	begin := func(session string) (application.FinalWrite, error) {
		return s.BeginVerificationWrite(ctx, session, data.FinalKey, data.SanitizedSHA256, newUUIDv4must(t))
	}

	// The submission came first and holds the key: the purge leaves that record
	// for the next run, takes the others and waits for nobody.
	record()
	oldRecords(t, pool, keeper.ID, 3)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := evidence.New(tx).LockFinalOutputKey(ctx, data.FinalKey); err != nil {
		t.Fatal(err)
	}
	limited, stop := context.WithTimeout(ctx, 10*time.Second)
	n, _, err := s.PurgePhotoRegistry(limited, registryNow, 100)
	stop()
	if err != nil || n != 3 || !slices.Equal(registryKeys(t, pool), []string{data.FinalKey}) {
		t.Errorf("beside a submission: %d %v, left %v", n, err, registryKeys(t, pool))
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _, err := s.PurgePhotoRegistry(ctx, registryNow, 100); err != nil || n != 1 {
		t.Errorf("next run: %d %v", n, err)
	}

	// The purge came first and did not commit yet: the submission waits for it.
	record()
	registryExec(t, pool, `CREATE FUNCTION slow_registry_purge() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN PERFORM pg_sleep(0.7); RETURN OLD; END $$;
		CREATE TRIGGER slow_registry_purge BEFORE DELETE ON evidence_final_outputs FOR EACH ROW EXECUTE FUNCTION slow_registry_purge()`)
	purged := make(chan error, 1)
	go func() {
		n, _, err := s.PurgePhotoRegistry(ctx, registryNow, 100)
		if err == nil && n != 1 {
			err = errors.New("the purge took no record")
		}
		purged <- err
	}()
	time.Sleep(200 * time.Millisecond)
	next, _ := finalVerifyingFixture(t, s)
	if got, err := begin(next.ID); err != nil || got.Reused || got.Nonce == "" {
		t.Errorf("a submission during the purge: %+v %v", got, err)
	}
	if err := <-purged; err != nil {
		t.Error(err)
	}
	registryExec(t, pool, `DROP TRIGGER slow_registry_purge ON evidence_final_outputs`)

	// Many meetings without an order.
	for round := range 60 {
		record()
		next, _ := finalVerifyingFixture(t, s)
		var pair sync.WaitGroup
		var got application.FinalWrite
		var beginErr, purgeErr error
		pair.Go(func() { got, beginErr = begin(next.ID) })
		pair.Go(func() { _, _, purgeErr = s.PurgePhotoRegistry(ctx, registryNow, 100) })
		pair.Wait()
		if beginErr != nil || purgeErr != nil || got.Reused == (got.Nonce != "") {
			t.Fatalf("round %d: %+v, submission %v, purge %v", round, got, beginErr, purgeErr)
		}
	}
}

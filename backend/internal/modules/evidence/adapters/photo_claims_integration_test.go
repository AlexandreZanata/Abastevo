//go:build integration

package adapters

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/evidence/domain"
)

// claimsLeft names the sessions, by client id, that still keep the SHA-256.
func claimsLeft(t *testing.T, pool *pgxpool.Pool) (names []string) {
	t.Helper()
	if err := pool.QueryRow(context.Background(), `SELECT COALESCE(array_agg(client_session_id ORDER BY client_session_id),'{}') FROM evidence_sessions WHERE claimed_sha256<>''`).Scan(&names); err != nil {
		t.Fatal(err)
	}
	return names
}

func claimSession(t *testing.T, pool *pgxpool.Pool, name, claim, status string, created time.Time, originalGone any) (id string) {
	t.Helper()
	id = newUUIDv4must(t)
	registryExec(t, pool, `INSERT INTO evidence_sessions(id,contributor_ref,client_session_id,mime,declared_bytes,claimed_sha256,quarantine_key,status,created_at,expires_at,quarantine_deleted_at,policy_version)
		VALUES($1,'synthetic',$2,'image/jpeg',1,$3,'q/'||$2,$4,$5,$5,$6,'v1')`, id, name, claim, status, created, originalGone)
	return id
}

// B-BR-C03: the upload record loses the SHA-256 of its photo twelve months after
// it was made, once the upload is over. The record stays.
func TestPhotoClaimsEndOnlyInFinishedSessions(t *testing.T) {
	s, pool := freshStore(t)
	cutoff := time.Date(2027, time.February, 28, 10, 0, 0, 0, time.UTC)
	claim, old, due := strings.Repeat("a", 64), cutoff.AddDate(-1, 0, 0), cutoff.Add(-time.Microsecond)
	claimSession(t, pool, "due-expired", claim, "EXPIRED", due, due)
	claimSession(t, pool, "due-ready", claim, "READY", old, old)
	claimSession(t, pool, "due-rejected", claim, "REJECTED", due, registryNow)
	claimSession(t, pool, "keep-equal", claim, "READY", cutoff, cutoff)
	claimSession(t, pool, "keep-issued", claim, "ISSUED", old, nil)
	claimSession(t, pool, "due-original-waits", claim, "REJECTED", due, nil)
	claimSession(t, pool, "keep-recent", claim, "READY", registryNow.AddDate(0, -11, 0), registryNow)
	claimSession(t, pool, "keep-verifying", claim, "VERIFYING", old, nil)

	n, oldest, err := s.ClearPhotoClaims(t.Context(), registryNow, 2)
	if err != nil || n != 2 || !oldest.Equal(old) {
		t.Errorf("first batch: %d, oldest %s, %v", n, oldest, err)
	}
	if n, oldest, err := s.ClearPhotoClaims(t.Context(), registryNow, 2); err != nil || n != 2 || !oldest.Equal(due) {
		t.Errorf("second batch: %d, oldest %s, %v", n, oldest, err)
	}
	if n, oldest, err := s.ClearPhotoClaims(t.Context(), registryNow, 2); err != nil || n != 0 || !oldest.IsZero() {
		t.Errorf("nothing due: %d, oldest %s, %v", n, oldest, err)
	}
	if got := claimsLeft(t, pool); !slices.Equal(got, []string{"keep-equal", "keep-issued", "keep-recent", "keep-verifying"}) {
		t.Errorf("codes left %v", got)
	}
	var sessions int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM evidence_sessions`).Scan(&sessions); err != nil || sessions != 8 {
		t.Errorf("%d upload records left, %v", sessions, err)
	}
	for name, bad := range map[string]func() error{
		"no clock": func() error { _, _, err := s.ClearPhotoClaims(t.Context(), time.Time{}, 100); return err },
		"no batch": func() error { _, _, err := s.ClearPhotoClaims(t.Context(), registryNow, 0); return err },
	} {
		if bad() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

// B-BR-C03: the period counts from the first submission, so the record of a
// photo takes with it the code in every finished upload of the same bytes,
// however recent. One that still has to be checked keeps its own.
func TestTheRegistryRecordTakesTheCodeOfItsRepetitions(t *testing.T) {
	s, pool := freshStore(t)
	claim, other := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	first := registryNow.AddDate(-1, 0, -2)
	recent := registryNow.AddDate(0, 0, -3)
	session := claimSession(t, pool, "first", claim, "READY", first, first)
	claimSession(t, pool, "again", claim, "REJECTED", recent, recent)
	claimSession(t, pool, "again-capitals", strings.ToUpper(claim), "REJECTED", recent, recent)
	claimSession(t, pool, "again-original", claim, "REJECTED", recent, nil)
	claimSession(t, pool, "again-issued", claim, "ISSUED", recent, nil)
	claimSession(t, pool, "again-verifying", claim, "VERIFYING", recent, nil)
	claimSession(t, pool, "other-photo", other, "READY", recent, recent)
	registryExec(t, pool, `INSERT INTO evidence_final_outputs(final_key,session_id,sanitized_sha256,state,deadline_at,created_at,purged_at)
		VALUES('f/'||$1::text,$2,'','PURGED',$3,$3,$3)`, claim, session, first)

	if n, _, err := s.PurgePhotoRegistry(t.Context(), registryNow, 100); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if got := claimsLeft(t, pool); !slices.Equal(got, []string{"again-issued", "again-verifying", "other-photo"}) {
		t.Errorf("codes left %v", got)
	}
}

// The same request a year later finds an upload record without its code: it is
// refused as another one, never taken for the first, and nothing changes.
func TestAReplayAfterTheCodeLeftIsRefused(t *testing.T) {
	s, pool := freshStore(t)
	ctx := t.Context()
	sess, _ := finalVerifyingFixture(t, s)
	if stored, replayed, err := s.ReserveSession(ctx, sess, openBudget()); err != nil || !replayed || stored.ID != sess.ID {
		t.Fatal("the replay before the end", stored.ID, replayed, err)
	}
	registryExec(t, pool, `UPDATE evidence_sessions SET status='EXPIRED', quarantine_deleted_at=now()`)
	if n, _, err := s.ClearPhotoClaims(ctx, sess.CreatedAt.AddDate(0, application.PhotoRegistryMonths, 2), 100); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, replayed, err := s.ReserveSession(ctx, sess, openBudget()); !errors.Is(err, domain.ErrConflict) || replayed {
		t.Errorf("replay without the code: %v %v", replayed, err)
	}
	if got, err := s.Session(ctx, sess.ID); err != nil || got.ClaimedSHA256 != "" || got.Status != domain.StateExpired {
		t.Errorf("the upload record: %+v %v", got, err)
	}
}

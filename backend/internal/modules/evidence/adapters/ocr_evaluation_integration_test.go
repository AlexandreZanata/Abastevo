//go:build integration

package adapters

import (
	"database/sql"
	"testing"
	"time"
)

func TestOCREvaluationReservationReplayCanWithdrawButCannotAddSelection(t *testing.T) {
	store, pool := freshStore(t)
	ctx := t.Context()
	for _, firstRevision := range []int64{0, 7} {
		first := testSession(newUUIDv4must(t), newUUIDv4must(t))
		first.PhotoCaptureID = newUUIDv4must(t)
		first.OCREvaluationConsentRevision = firstRevision
		saved, replay, err := store.ReserveSession(ctx, first, openBudget())
		if err != nil || replay || saved.ID != first.ID {
			t.Fatalf("initial reservation: %s, %v, %v", saved.ID, replay, err)
		}
		check := func(want int64) {
			t.Helper()
			var stored sql.NullInt64
			err := pool.QueryRow(ctx, `SELECT ocr_evaluation_consent_revision FROM evidence_sessions WHERE id = $1`, first.ID).Scan(&stored)
			if err != nil || stored.Valid != (want != 0) || stored.Int64 != want {
				t.Fatalf("selection = %+v, want %d, err = %v", stored, want, err)
			}
		}
		check(firstRevision)
		for _, revision := range []int64{8, 0, 9} {
			retry := first
			retry.ID = newUUIDv4must(t)
			retry.OCREvaluationConsentRevision = revision
			saved, replay, err := store.ReserveSession(ctx, retry, openBudget())
			if err != nil || !replay || saved.ID != first.ID || !saved.ExpiresAt.Equal(first.ExpiresAt.Truncate(time.Microsecond)) {
				t.Fatalf("retried reservation: %s, %v, %v", saved.ID, replay, err)
			}
			if revision == 0 {
				firstRevision = 0
			}
			check(firstRevision)
		}
	}
}

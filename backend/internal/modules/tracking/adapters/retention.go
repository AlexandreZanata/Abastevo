package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// RetentionPGStore enforces raw track and live position retention (EMP-GPS-011)
// across organizations using purge receipts and preserving derived summaries.
type RetentionPGStore struct {
	Pool *pgxpool.Pool
}

var _ app.RetentionStore = (*RetentionPGStore)(nil)

// heldTrip keeps a trip under a legal hold: one on its category, on the trip
// or on its vehicle, until that same hold is released (B-BR-EMP-650).
const heldTrip = `EXISTS(SELECT 1 FROM org_retention_and_holds h
  WHERE h.org_id=s.org_id AND h.record_kind='LEGAL_HOLD' AND h.hold_active
   AND (h.target_id IS NULL AND h.category IN ('TRIPS','TRACKING','LOCATION') OR h.target_id=s.trip_id
    OR h.target_id=(SELECT t.asset_id FROM org_trips t WHERE t.org_id=s.org_id AND t.id=s.trip_id))
   AND NOT EXISTS(SELECT 1 FROM org_retention_and_holds r WHERE r.org_id=h.org_id AND r.record_kind='LEGAL_HOLD'
    AND r.category=h.category AND r.target_id IS NOT DISTINCT FROM h.target_id AND NOT r.hold_active AND (r.created_at,r.id)>(h.created_at,h.id)))`

const expiredTrackingSessions = ` FROM org_tracking_sessions s
 JOIN LATERAL(SELECT COALESCE(
  (SELECT f.occurred_at FROM org_trip_finishes f WHERE f.org_id=s.org_id AND f.trip_id=s.trip_id),
  (SELECT tr.occurred_at FROM org_trip_transitions tr WHERE tr.org_id=s.org_id AND tr.trip_id=s.trip_id AND tr.command='CANCEL' LIMIT 1)
 ) AS ended_at) end_ref ON end_ref.ended_at IS NOT NULL
 WHERE s.org_id=$1 AND end_ref.ended_at<=$2 AND NOT ` + heldTrip + `
  AND EXISTS(SELECT 1 FROM org_tracking_segments g WHERE g.org_id=s.org_id AND g.session_id=s.id)
`

func (s *RetentionPGStore) PurgeExpired(ctx context.Context, orgID *kernel.OrgID, now time.Time) (app.RetentionResult, error) {
	return s.purge(ctx, orgID, now, false)
}

func (s *RetentionPGStore) purge(ctx context.Context, orgID *kernel.OrgID, now time.Time, restoring bool) (app.RetentionResult, error) {
	if s == nil || s.Pool == nil {
		return app.RetentionResult{}, app.ErrUnavailable
	}
	var orgs []kernel.OrgID
	if orgID != nil {
		orgs = []kernel.OrgID{*orgID}
	} else {
		// organizations is hidden from an unscoped serving role: reading it
		// here returned nothing and expired positions were never deleted.
		rows, err := s.Pool.Query(ctx, `SELECT org_id::text FROM org_platform_index ORDER BY org_id`)
		if err != nil {
			return app.RetentionResult{}, err
		}
		for rows.Next() {
			var raw string
			if err := rows.Scan(&raw); err != nil {
				rows.Close()
				return app.RetentionResult{}, err
			}
			parsed, err := kernel.ParseOrgID(raw)
			if err == nil {
				orgs = append(orgs, parsed)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return app.RetentionResult{}, err
		}
		rows.Close()
	}

	// One company's failure never holds back the others (B-BR-EMP-649). The run
	// still reports it, and the retry finds nothing left in the ones that ended.
	var total app.RetentionResult
	var failed error
	for _, id := range orgs {
		if err := ctx.Err(); err != nil {
			return total, errors.Join(failed, err)
		}
		done, err := s.purgeCompany(ctx, id, now.UTC(), restoring)
		if err != nil {
			failed = errors.Join(failed, storeError(err))
			continue
		}
		total.ExpiredLivePositions += done.ExpiredLivePositions
		total.PurgedSessions += done.PurgedSessions
		total.DeletedSegments += done.DeletedSegments
		total.TrimmedSegments += done.TrimmedSegments
	}
	return total, failed
}

// purgeCompany discards what expired in one company, all of it or nothing.
func (s *RetentionPGStore) purgeCompany(ctx context.Context, id kernel.OrgID, refNow time.Time, restoring bool) (app.RetentionResult, error) {
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		return app.RetentionResult{}, err
	}
	var result app.RetentionResult
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		org := id.String()
		tag, err := tx.Exec(ctx, `DELETE FROM org_tracking_live_positions WHERE org_id=$1 AND expires_at IS NOT NULL AND expires_at<=$2`, org, refNow)
		if err != nil {
			return err
		}
		result.ExpiredLivePositions += int(tag.RowsAffected())

		retentionDays := domain.DefaultRawRetentionDays
		if err := tx.QueryRow(ctx, `SELECT COALESCE((SELECT raw_retention_days FROM org_tracking_settings WHERE org_id=$1),$2)`,
			org, domain.DefaultRawRetentionDays).Scan(&retentionDays); err != nil {
			return err
		}

		// Find ended/completed trips whose raw retention window expired AND either
		// have a summary or had zero segments to preserve summary invariant.
		type sessionTarget struct {
			tripID, sessionID string
			endedAt           time.Time
			segCount          int
		}
		cutoff := refNow.Add(-time.Duration(retentionDays) * 24 * time.Hour)
		rows, err := tx.Query(ctx, `SELECT s.trip_id::text,s.id::text,end_ref.ended_at,(SELECT count(*) FROM org_tracking_segments g WHERE g.org_id=s.org_id AND g.session_id=s.id)
`+expiredTrackingSessions+`  AND (EXISTS(SELECT 1 FROM org_tracking_summaries sm WHERE sm.org_id=s.org_id AND sm.session_id=s.id)
   OR NOT EXISTS(SELECT 1 FROM org_tracking_transitions tr WHERE tr.org_id=s.org_id AND tr.session_id=s.id AND tr.state='ENDED'))`,
			org, cutoff)
		if err != nil {
			return err
		}
		var expiredSessions []sessionTarget
		for rows.Next() {
			var st sessionTarget
			if err := rows.Scan(&st.tripID, &st.sessionID, &st.endedAt, &st.segCount); err != nil {
				rows.Close()
				return err
			}
			expiredSessions = append(expiredSessions, st)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()

		for _, st := range expiredSessions {
			receiptID, idErr := jobs.NewUUIDv4()
			if idErr != nil {
				return app.ErrUnavailable
			}
			if _, err := tx.Exec(ctx, `INSERT INTO org_tracking_purge_receipts(org_id,id,trip_id,session_id,reason,deleted_segments,cutoff_at)
 VALUES($1,$2,$3,$4,'RETENTION_EXPIRED',$5,$6)`,
				org, receiptID, st.tripID, st.sessionID, st.segCount, cutoff); err != nil {
				return err
			}
			dtag, err := tx.Exec(ctx, `DELETE FROM org_tracking_segments WHERE org_id=$1 AND session_id=$2`, org, st.sessionID)
			if err != nil {
				return err
			}
			result.PurgedSessions++
			result.DeletedSegments += int(dtag.RowsAffected())
		}

		if restoring {
			// A backup may contain an ended session whose summary has
			// not been built. Keep its raw data for processing, but refuse
			// to acknowledge the restore while expired segments remain.
			var pending bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1`+expiredTrackingSessions+`)`, org, cutoff).Scan(&pending); err != nil {
				return err
			}
			if pending {
				return app.ErrUnavailable
			}
		}

		// Trim whole segments collected strictly after an effective trip end
		// when summarized so no post-end fixes persist unnecessarily.
		trows, err := tx.Query(ctx, `SELECT s.trip_id::text,s.id::text,end_ref.ended_at,
 (SELECT count(*) FROM org_tracking_segments g WHERE g.org_id=s.org_id AND g.session_id=s.id AND g.first_at>end_ref.ended_at)
 FROM org_tracking_sessions s
 JOIN LATERAL(SELECT COALESCE(
  (SELECT f.occurred_at FROM org_trip_finishes f WHERE f.org_id=s.org_id AND f.trip_id=s.trip_id),
  (SELECT tr.occurred_at FROM org_trip_transitions tr WHERE tr.org_id=s.org_id AND tr.trip_id=s.trip_id AND tr.command='CANCEL' LIMIT 1)
 ) AS ended_at) end_ref ON end_ref.ended_at IS NOT NULL
 WHERE s.org_id=$1 AND NOT `+heldTrip+`
  AND EXISTS(SELECT 1 FROM org_tracking_summaries sm WHERE sm.org_id=s.org_id AND sm.session_id=s.id)
  AND EXISTS(SELECT 1 FROM org_tracking_segments g WHERE g.org_id=s.org_id AND g.session_id=s.id AND g.first_at>end_ref.ended_at)`, org)
		if err != nil {
			return err
		}
		var trimTargets []sessionTarget
		for trows.Next() {
			var st sessionTarget
			if err := trows.Scan(&st.tripID, &st.sessionID, &st.endedAt, &st.segCount); err != nil {
				trows.Close()
				return err
			}
			trimTargets = append(trimTargets, st)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return err
		}
		trows.Close()

		for _, st := range trimTargets {
			receiptID, idErr := jobs.NewUUIDv4()
			if idErr != nil {
				return app.ErrUnavailable
			}
			if _, err := tx.Exec(ctx, `INSERT INTO org_tracking_purge_receipts(org_id,id,trip_id,session_id,reason,deleted_segments,cutoff_at)
 VALUES($1,$2,$3,$4,'TRIMMED_AFTER_END',$5,$6)`,
				org, receiptID, st.tripID, st.sessionID, st.segCount, st.endedAt.UTC()); err != nil {
				return err
			}
			dtag, err := tx.Exec(ctx, `DELETE FROM org_tracking_segments WHERE org_id=$1 AND session_id=$2 AND first_at>$3`, org, st.sessionID, st.endedAt.UTC())
			if err != nil {
				return err
			}
			result.TrimmedSegments += int(dtag.RowsAffected())
		}
		return nil
	})
	if err != nil {
		return app.RetentionResult{}, err
	}
	return result, nil
}

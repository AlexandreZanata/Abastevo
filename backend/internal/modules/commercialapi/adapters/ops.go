package adapters

import (
	"context"
	"encoding/json"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/commercialapi/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

func jsonUnmarshal(raw []byte, dst any) error {
	return json.Unmarshal(raw, dst)
}

// AlertEvent is one idempotent customer notification emitted by EvaluateAlerts.
type AlertEvent struct {
	WorkspaceID  string
	AccountID    string
	Kind         string
	ReferenceKey string
}

// EvaluateAlerts records the quota notices (80% and 100%) of the plan and
// period in force and the notices of expiring keys (14d/3d/1d), each once, and
// returns the new ones. Nothing schedules it yet.
func (s *Store) EvaluateAlerts(ctx context.Context) ([]AlertEvent, error) {
	if s.Pool == nil {
		return nil, ErrUnavailable
	}
	utc := s.now()
	rows, err := s.Pool.Query(ctx, `
		SELECT id, account_id, term_start, term_end, pilot_plan_code, pilot_until
		FROM commercial_api_workspaces
		WHERE state = 'ACTIVE'
	`)
	if err != nil {
		return nil, ErrUnavailable
	}
	type workspace struct {
		ID, Account pgtype.UUID
		Start, End  time.Time
		PilotCode   pgtype.Text
		PilotUntil  pgtype.Timestamptz
	}
	workspaces, err := pgx.CollectRows(rows, pgx.RowToStructByPos[workspace])
	if err != nil {
		return nil, ErrUnavailable
	}

	var emitted []AlertEvent
	type candidate struct {
		wsID, accID pgtype.UUID
		termStart   time.Time
		kind, ref   string
	}
	var cands []candidate
	for _, w := range workspaces {
		// The quota itself reads the plan and its period the same way.
		plan, termStart, _, err := s.resolveEffectivePlan(ctx, s.Pool, w.ID.String(), w.Start, w.End, w.PilotCode, w.PilotUntil)
		if err != nil {
			return nil, err
		}
		var used int64
		if err := s.Pool.QueryRow(ctx, `
			SELECT COALESCE(sum(calls), 0)::bigint
			FROM commercial_api_usage_buckets
			WHERE workspace_id = $1 AND term_start = $2
		`, w.ID, termStart).Scan(&used); err != nil {
			return nil, ErrUnavailable
		}
		if used*100 >= plan.MonthlyCalls*80 {
			cands = append(cands, candidate{wsID: w.ID, accID: w.Account, termStart: termStart, kind: "quota_80", ref: termStart.Format("2006-01")})
		}
		if used >= plan.MonthlyCalls {
			cands = append(cands, candidate{wsID: w.ID, accID: w.Account, termStart: termStart, kind: "quota_100", ref: termStart.Format("2006-01")})
		}
	}

	kRows, err := s.Pool.Query(ctx, `
		SELECT k.id, k.workspace_id, w.account_id, w.term_start, k.expires_at
		FROM commercial_api_keys k
		JOIN commercial_api_workspaces w ON w.id = k.workspace_id
		WHERE w.state = 'ACTIVE' AND k.state = 'ACTIVE' AND k.expires_at > $1 AND k.expires_at <= $2
	`, utc, utc.AddDate(0, 0, 14))
	if err == nil {
		defer kRows.Close()
		for kRows.Next() {
			var kID, wsID, accID pgtype.UUID
			var termStart, expiresAt time.Time
			if err := kRows.Scan(&kID, &wsID, &accID, &termStart, &expiresAt); err != nil {
				break
			}
			rem := expiresAt.Sub(utc)
			kind := "key_expiring_14d"
			if rem <= 24*time.Hour {
				kind = "key_expiring_1d"
			} else if rem <= 3*24*time.Hour {
				kind = "key_expiring_3d"
			}
			cands = append(cands, candidate{wsID: wsID, accID: accID, termStart: termStart, kind: kind, ref: kID.String()})
		}
	}

	for _, c := range cands {
		tag, err := s.Pool.Exec(ctx, `
			INSERT INTO commercial_api_alerts (workspace_id, term_start, kind, reference_key)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (workspace_id, term_start, kind, reference_key) DO NOTHING
		`, c.wsID, c.termStart, c.kind, c.ref)
		if err != nil {
			continue
		}
		if tag.RowsAffected() == 1 {
			emitted = append(emitted, AlertEvent{
				WorkspaceID:  c.wsID.String(),
				AccountID:    c.accID.String(),
				Kind:         c.kind,
				ReferenceKey: c.ref,
			})
		}
	}
	return emitted, nil
}

// HealthReport summarizes aggregate commercial API status without PII.
type HealthReport struct {
	WorkspacesActive    int64 `json:"workspaces_active"`
	WorkspacesSuspended int64 `json:"workspaces_suspended"`
	ActiveKeys          int64 `json:"active_keys"`
	LinkExceptions      int64 `json:"link_exceptions"`
	MonthlyCalls        int64 `json:"monthly_calls"`
	Plans               int   `json:"plans"`
}

func OpsHealth(ctx context.Context, pool *pgxpool.Pool) (HealthReport, error) {
	if pool == nil {
		return HealthReport{}, ErrUnavailable
	}
	var r HealthReport
	r.Plans = len(domain.Catalog())
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM commercial_api_workspaces WHERE state = 'ACTIVE'`).Scan(&r.WorkspacesActive)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM commercial_api_workspaces WHERE state = 'SUSPENDED'`).Scan(&r.WorkspacesSuspended)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM commercial_api_keys WHERE state = 'ACTIVE'`).Scan(&r.ActiveKeys)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM commercial_api_link_exceptions`).Scan(&r.LinkExceptions)
	start, _ := domain.NextMonthTerm(time.Now().UTC())
	_ = pool.QueryRow(ctx, `SELECT COALESCE(sum(calls), 0)::bigint FROM commercial_api_usage_buckets WHERE term_start = $1`, start).Scan(&r.MonthlyCalls)
	return r, nil
}

// OpsGrantPilot grants a bounded complimentary tier to a Beta design partner.
func OpsGrantPilot(ctx context.Context, pool *pgxpool.Pool, workspaceID, planCode string, until time.Time) error {
	if _, err := domain.LookupPlan(planCode); err != nil {
		return err
	}
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return err
	}
	tag, err := pool.Exec(ctx, `
		UPDATE commercial_api_workspaces
		SET pilot_plan_code = $2, pilot_until = $3, updated_at = clock_timestamp()
		WHERE id = $1 AND state <> 'CLOSED'
	`, wsID, planCode, until.UTC())
	if err != nil {
		return ErrUnavailable
	}
	if tag.RowsAffected() != 1 {
		return ErrWorkspaceNotFound
	}
	return nil
}

// OpsSetWorkspaceState suspends or restores a workspace.
func OpsSetWorkspaceState(ctx context.Context, pool *pgxpool.Pool, workspaceID, state string) error {
	if state != "ACTIVE" && state != "SUSPENDED" {
		return ErrBadInput
	}
	wsID, err := parseUUID(workspaceID)
	if err != nil {
		return err
	}
	tag, err := pool.Exec(ctx, `
		UPDATE commercial_api_workspaces
		SET state = $2, updated_at = clock_timestamp()
		WHERE id = $1 AND state <> 'CLOSED'
	`, wsID, state)
	if err != nil {
		return ErrUnavailable
	}
	if tag.RowsAffected() != 1 {
		return ErrWorkspaceNotFound
	}
	return nil
}

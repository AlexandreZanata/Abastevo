// Package adapters implements F6 PostgreSQL persistence, KPI calculations,
// findings detection, audit viewing, and PDF/ZIP/accounting export formats.
package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	fleet "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fleet/domain/meter"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	auditing "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrMeterRequired   = errors.New("intelligence: meter required")
	ErrReadingRequired = errors.New("intelligence: meter reading required")
	ErrQuoteRequired   = errors.New("intelligence: quote required")
	ErrControlDisabled = errors.New("intelligence: control is disabled")
	ErrExportTooLarge  = errors.New("intelligence: export exceeds limit")
)

type Authority interface {
	ActivationPermissionsTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, member string) (app.ActivationPermissions, error)
	CheckManagementTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, member string, target string, policy access.Policy, ownTarget bool) error
}

type Store struct {
	ServiceMeter ServiceMeter
	Usage        MeterUsage
	Pool         *pgxpool.Pool
	Authority    Authority
	Audit        auditing.TransactionRunner
	NewID        func() (string, error)
	// Reports moves the damage or the incident that an order treats when its
	// service starts (BR-MAINT-015).
	Reports LinkedReports
}

// MeterUsage is the history of the meters, owned by the fleet.
type MeterUsage interface {
	TyreUsage
	MeterHistoryTx(context.Context, pgx.Tx, kernel.OrgScope, string, meter.Kind) (fleet.MeterHistory, error)
}

// LinkedReports is the maintenance owner of the reports.
type LinkedReports interface {
	TreatReportTx(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, account, member, report, operation, note string) error
}

var _ app.ManagementRepository = (*Store)(nil)

func AuditDefinitions() []audit.Definition {
	actions := []struct {
		action, target string
	}{
		{"stock.tank.saved", "tank"},
		{"stock.movement.recorded", "tank"},
		{"maint.plan.saved", "maintenanceplan"},
		{"maint.occurrence.updated", "maintenanceplan"},
		{"maint.workorder.updated", "workorder"},
		{"maint.workorder.reviewed", "workorder"},
		{"maint.compliance.updated", "complianceitem"},
		{"fleet.asset.document.saved", "asset"},
		{"find.finding.decided", "finding"},
		{"find.settings.updated", "organization"},
		{"find.run.completed", "findingrun"},
		{findingRunAudit, "findingrun"},
		{findingEscalationAudit, "organization"},
		{tenureEndAudit, "organization"},
		{serviceOverdueAudit, "organization"},
		{missingReadingAudit, "organization"},
		{scheduleSavedAudit, scheduleTarget},
		{reportPausedAudit, scheduleTarget},
		{reportSkippedAudit, scheduleTarget},
		{reportDeliveredAudit, "export"},
		{"org.group.grant.updated", "organization"},
		{"f6.governance.updated", "organization"},
	}
	out := make([]audit.Definition, len(actions))
	for i, a := range actions {
		out[i] = audit.Definition{Action: a.action, TargetType: a.target}
	}
	return out
}

func (s *Store) ready(write bool) bool {
	return s != nil && s.Pool != nil && s.Authority != nil && s.NewID != nil && (!write || s.Audit != nil)
}

func validUUID(raw string) bool {
	id, err := kernel.ParseOrgID(raw)
	return err == nil && id.String() == raw
}

// localDay is the day of a record and the month that holds it: the calendar day
// of its instant in the time zone of its unit, or of the company when it has no
// unit (BR-TIME-004).
func localDay(ctx context.Context, tx pgx.Tx, org, unit string, at time.Time) (day, month string, err error) {
	err = tx.QueryRow(ctx, `SELECT d.day::text, to_char(d.day,'YYYY-MM') FROM (
		SELECT ($3::timestamptz AT TIME ZONE COALESCE((SELECT u.time_zone FROM org_units u WHERE u.org_id=o.org_id AND u.id=$2::uuid),o.time_zone,'America/Sao_Paulo'))::date AS day
		FROM organizations o WHERE o.org_id=$1::uuid) d`, org, optText(unit), at).Scan(&day, &month)
	return day, month, mapPGErr(err)
}

// requireOpenMonth refuses a cost in a month that the company locked.
func requireOpenMonth(ctx context.Context, tx pgx.Tx, org, month string) error {
	locked, err := exists(ctx, tx, `SELECT 1 FROM org_finance_periods WHERE org_id=$1::uuid AND period_month=$2::date AND state='LOCKED'`, org, month+"-01")
	if err == nil && locked {
		return orgapi.PeriodLocked
	}
	return err
}

// assetPlace is the unit and the cost centre that an asset had at an instant.
func assetPlace(ctx context.Context, tx pgx.Tx, org, asset string, at time.Time) (unit, centre string, err error) {
	err = tx.QueryRow(ctx, `SELECT COALESCE((SELECT unit_id::text FROM org_asset_unit_periods WHERE org_id=$1::uuid AND asset_id=$2::uuid AND valid_from<=$3 AND(valid_to IS NULL OR $3<valid_to) LIMIT 1),''),
		COALESCE((SELECT cost_centre_id::text FROM org_asset_cost_centre_periods WHERE org_id=$1::uuid AND asset_id=$2::uuid AND valid_from<=$3 AND(valid_to IS NULL OR $3<valid_to) LIMIT 1),'')`, org, asset, at).Scan(&unit, &centre)
	return unit, centre, mapPGErr(err)
}

func optText(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func (s *Store) appendAudit(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, _ string, action, targetType, targetID, reason string) error {
	_, err := s.recordAudit(ctx, tx, scope, actor, action, targetType, targetID, reason)
	return err
}

// recordAudit also answers the operation of the event.
func (s *Store) recordAudit(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, actor app.Actor, action, targetType, targetID, reason string) (string, error) {
	opID, err := s.NewID()
	if err != nil {
		return "", app.ErrUnavailable
	}
	sum := sha256.Sum256([]byte(action + ":" + targetType + ":" + targetID + ":" + reason))
	ev := audit.Event{
		OperationID: opID,
		ActorID:     actor.AccountID,
		Action:      action,
		TargetType:  targetType,
		TargetID:    targetID,
		RequestHash: hex.EncodeToString(sum[:]),
	}
	_, err = s.Audit.RecordChangeTx(ctx, tx, scope, ev, func(context.Context, pgx.Tx) error { return nil })
	return opID, err
}

// commandCheck checks idempotency in org_f6_commands; returns (cachedResult, replayed, error).
func commandCheck(ctx context.Context, tx pgx.Tx, org, scopeKind, opID, reqHash string) (json.RawMessage, bool, error) {
	if !validUUID(opID) {
		return nil, false, app.ErrInvalid
	}
	var existingHash string
	var result json.RawMessage
	err := tx.QueryRow(ctx, `SELECT request_hash, result_json FROM org_f6_commands WHERE org_id=$1::uuid AND scope_kind=$2 AND operation_id=$3::uuid`, org, scopeKind, opID).Scan(&existingHash, &result)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, app.ErrUnavailable
	}
	if existingHash != reqHash {
		return nil, false, app.ErrOperationReused
	}
	return result, true, nil
}

func commandSave(ctx context.Context, tx pgx.Tx, org, scopeKind, opID, entityID, reqHash string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return app.ErrUnavailable
	}
	_, err = tx.Exec(ctx, `INSERT INTO org_f6_commands(org_id,scope_kind,operation_id,entity_id,request_hash,result_json) VALUES($1::uuid,$2,$3::uuid,$4::uuid,$5,$6::jsonb)`,
		org, scopeKind, opID, entityID, reqHash, raw)
	if err != nil {
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return app.ErrOperationReused
		}
		return app.ErrUnavailable
	}
	return nil
}

func mapPGErr(err error) error {
	if err == nil {
		return nil
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "23503":
			return app.ErrNotFound
		case "23505", "55000":
			return app.ErrConflict
		case "23514":
			if containsAny(pe.Message, "conflict", "revision") {
				return app.ErrConflict
			}
			return app.ErrInvalid
		}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return app.ErrNotFound
	}
	return err
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
	}
	return false
}

func withOrgReadTx[T any](ctx context.Context, s *Store, scope kernel.OrgScope, actor app.Actor, member, target string, policy access.Policy, ownTarget bool, fn func(pgx.Tx) (T, error)) (T, error) {
	var zero T
	if !s.ready(false) {
		return zero, app.ErrUnavailable
	}
	var out T
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, target, policy, ownTarget); err != nil {
			return err
		}
		var e error
		out, e = fn(tx)
		return mapPGErr(e)
	})
	return out, err
}

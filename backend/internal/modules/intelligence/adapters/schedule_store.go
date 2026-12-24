package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	permissions "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
)

const (
	scheduleSavedAudit = "rpt.schedule.saved"
	scheduleTarget     = "reportschedule"
	scheduleCommands   = "rpt.schedule"

	pausedByOwner  = "OWNER_PAUSED"
	pausedNoRights = "OWNER_RIGHTS_LOST"
	pausedBadKind  = "REPORT_KIND_UNSUPPORTED"

	// maxListed bounds the list; the cap of running schedules is far below.
	maxListed     = 100
	maxCandidates = 100
)

// ScheduleGrant is what one role contributes for the whole company: the right
// to export and the report kinds whose data it reads.
type ScheduleGrant struct {
	Export bool
	Kinds  []string
}

// ScheduleStore serves the schedule routes (B-BR-EMP-858). Grants maps each
// role to what it contributes; Admins are the roles that see every schedule.
type ScheduleStore struct {
	*Store
	Exports app.ReportExports
	// Enabled is the unattended-work switch with private storage.
	Enabled bool
	Grants  map[string]ScheduleGrant
	Admins  []string
	Now     func() time.Time
}

var _ app.ScheduleRepository = (*ScheduleStore)(nil)

func (s *ScheduleStore) composed(write bool) bool {
	return s != nil && s.Store.ready(write) && s.Exports != nil && s.Now != nil && len(s.Admins) > 0
}

const scheduleColumns = `id::text,owner_membership_id::text,report_kind,cadence,recipient_membership_ids_json,state,pause_reason,revision,next_due_at,last_run_at`

func scanSchedule(row pgx.Row) (app.ScheduleView, error) {
	var v app.ScheduleView
	var recipients []byte
	var next, last pgtype.Timestamptz
	if err := row.Scan(&v.ID, &v.OwnerID, &v.ReportKind, &v.Cadence, &recipients, &v.State, &v.PauseReason, &v.Revision, &next, &last); err != nil {
		return app.ScheduleView{}, err
	}
	if json.Unmarshal(recipients, &v.RecipientIDs) != nil {
		return app.ScheduleView{}, app.ErrUnavailable
	}
	v.NextDueAt, v.LastRunAt = stamp(next), stamp(last)
	return v, nil
}

func stamp(v pgtype.Timestamptz) string {
	if !v.Valid {
		return ""
	}
	return v.Time.UTC().Format(time.RFC3339)
}

func administers(ctx context.Context, tx pgx.Tx, org, member string, roles []string) (bool, error) {
	people, err := intelligence.New(tx).FindingResponsibles(ctx, intelligence.FindingResponsiblesParams{OrgID: org, Roles: roles})
	if err != nil {
		return false, app.ErrUnavailable
	}
	return slices.ContainsFunc(people, func(p intelligence.FindingResponsiblesRow) bool { return p.MembershipID == member }), nil
}

func (s *ScheduleStore) ListSchedules(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string) (app.ScheduleList, error) {
	if !s.composed(false) {
		return app.ScheduleList{}, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	return withOrgReadTx(ctx, s.Store, scope, actor, member, org, app.ReportSchedulePolicy(false), false, func(tx pgx.Tx) (app.ScheduleList, error) {
		out := app.ScheduleList{Enabled: s.Enabled, Schedules: []app.ScheduleView{}, Candidates: []app.ScheduleCandidate{}}
		all, err := administers(ctx, tx, org, member, s.Admins)
		if err != nil {
			return out, err
		}
		rows, err := tx.Query(ctx, `SELECT `+scheduleColumns+` FROM org_report_schedules
			WHERE org_id=$1::uuid AND ($2 OR owner_membership_id=$3::uuid)
			ORDER BY state='ENDED',created_at DESC,id LIMIT $4`, org, all, member, maxListed)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanSchedule(rows)
			if err != nil {
				return out, err
			}
			out.Schedules = append(out.Schedules, v)
		}
		if err := rows.Err(); err != nil {
			return out, err
		}
		out.Candidates, err = s.candidates(ctx, tx, org)
		return out, err
	})
}

// candidates are the active members whose own company-wide roles together
// cover the export right and a schedulable report. A save checks each chosen
// one again.
func (s *ScheduleStore) candidates(ctx context.Context, tx pgx.Tx, org string) ([]app.ScheduleCandidate, error) {
	// The roles that give each half are filtered before the limit, so members
	// who only read never take the place of one who may receive (B-BR-EMP-861).
	exporting, reading := []string{}, []string{}
	for role, grant := range s.Grants {
		if grant.Export {
			exporting = append(exporting, role)
		}
		if len(grant.Kinds) > 0 {
			reading = append(reading, role)
		}
	}
	rows, err := tx.Query(ctx, `
		SELECT m.id::text,COALESCE(p.display_name,''),array_agg(r.role)
		FROM org_memberships m
		JOIN accounts a ON a.id=m.account_id AND a.status='active'
		JOIN org_role_assignments r ON (r.org_id,r.membership_id)=(m.org_id,m.id) AND r.scope_type='ORG' AND r.scope_target=r.org_id
		 AND r.ended_at IS NULL AND r.valid_from<=statement_timestamp() AND (r.valid_to IS NULL OR r.valid_to>statement_timestamp())
		LEFT JOIN org_employee_profiles p ON (p.org_id,p.employee_id)=(m.org_id,m.employee_id)
		WHERE m.org_id=$1::uuid AND m.state='ACTIVE' AND r.role=ANY($2::text[])
		GROUP BY m.id,p.display_name
		HAVING bool_or(r.role=ANY($3::text[])) AND bool_or(r.role=ANY($4::text[]))
		ORDER BY p.display_name,m.id LIMIT $5`, org, slices.Collect(maps.Keys(s.Grants)), exporting, reading, maxCandidates)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []app.ScheduleCandidate{}
	for rows.Next() {
		var c app.ScheduleCandidate
		var roles []string
		if err := rows.Scan(&c.MembershipID, &c.Name, &roles); err != nil {
			return nil, err
		}
		for _, report := range intel.Reports() {
			if slices.ContainsFunc(roles, func(role string) bool { return slices.Contains(s.Grants[role].Kinds, report.Kind) }) {
				c.ReportKinds = append(c.ReportKinds, report.Kind)
			}
		}
		if len(c.ReportKinds) > 0 {
			out = append(out, c)
		}
	}
	return out, rows.Err()
}

// lockAccounts shares the accounts of the memberships in one order, before the
// company root, as every other writer of authority does.
func lockAccounts(ctx context.Context, tx pgx.Tx, org string, members []string, exclusive bool) error {
	strength := ` FOR SHARE`
	if exclusive {
		// A write of the actor locks their own account for update next;
		// taking it that way at once avoids an upgrade deadlock.
		strength = ` FOR UPDATE`
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM accounts WHERE id IN
		(SELECT account_id FROM org_memberships WHERE org_id=$1::uuid AND id=ANY($2::uuid[])) ORDER BY id`+strength, org, members)
	if err != nil {
		return app.ErrUnavailable
	}
	return nil
}

// activeMember resolves the account of an active membership; false when it is
// not one.
func activeMember(ctx context.Context, tx pgx.Tx, org, membership string) (app.ReportMember, bool, error) {
	m := app.ReportMember{MembershipID: membership}
	err := tx.QueryRow(ctx, `SELECT account_id::text FROM org_memberships WHERE org_id=$1::uuid AND id=$2::uuid AND state='ACTIVE'`, org, membership).Scan(&m.AccountID)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, false, nil
	}
	if err != nil {
		return m, false, app.ErrUnavailable
	}
	return m, true, nil
}

// entitled checks that an active member holds the rights of the report now.
func entitled(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, exports app.ReportExports, membership string, report intel.Report) (app.ReportMember, error) {
	m, ok, err := activeMember(ctx, tx, scope.OrgID().String(), membership)
	if err != nil {
		return m, err
	}
	if !ok {
		return m, app.ErrReportRights
	}
	return m, exports.CheckRightsTx(ctx, tx, scope, m, report)
}

func companyZone(name string) *time.Location {
	if zone, err := time.LoadLocation(name); err == nil && name != "" {
		return zone
	}
	if zone, err := time.LoadLocation("America/Sao_Paulo"); err == nil {
		return zone
	}
	return time.UTC
}

func (s *ScheduleStore) SaveSchedule(ctx context.Context, scope kernel.OrgScope, actor app.Actor, member string, in app.ScheduleInput) (app.ScheduleView, bool, error) {
	var out app.ScheduleView
	if !s.composed(true) {
		return out, false, app.ErrUnavailable
	}
	if err := in.Validate(); err != nil {
		return out, false, err
	}
	hash, err := app.HashRequest(in)
	if err != nil {
		return out, false, err
	}
	org := scope.OrgID().String()
	replayed := false
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		// Accounts are locked before the company root, also those of the
		// recipients a resume will check.
		accounts := append(slices.Clone(in.RecipientIDs), member)
		if in.Action == app.ScheduleResume {
			stored, err := storedRecipients(ctx, tx, org, in.ScheduleID)
			if err != nil {
				return err
			}
			accounts = append(accounts, stored...)
		}
		if err := lockAccounts(ctx, tx, org, accounts, true); err != nil {
			return err
		}
		policy := app.ReportSchedulePolicy(true)
		if in.Action == app.SchedulePause || in.Action == app.ScheduleEnd {
			policy = app.ReportScheduleStopPolicy()
		}
		if err := s.Authority.CheckManagementTx(ctx, tx, scope, actor, member, org, policy, false); err != nil {
			return err
		}
		if raw, hit, err := commandCheck(ctx, tx, org, scheduleCommands, in.OperationID, hash); err != nil {
			return err
		} else if hit {
			replayed = true
			return json.Unmarshal(raw, &out)
		}
		var zone string
		if err := tx.QueryRow(ctx, `SELECT COALESCE(time_zone,'') FROM organizations WHERE org_id=$1::uuid FOR UPDATE`, org).Scan(&zone); err != nil {
			return app.ErrUnavailable
		}
		var err error
		if in.Action == app.ScheduleCreate {
			out, err = s.create(ctx, tx, scope, member, in, companyZone(zone))
		} else {
			out, err = s.change(ctx, tx, scope, member, in, companyZone(zone))
		}
		if err != nil {
			return err
		}
		if err := commandSave(ctx, tx, org, scheduleCommands, in.OperationID, out.ID, hash, out); err != nil {
			return err
		}
		return s.appendAudit(ctx, tx, scope, actor, member, scheduleSavedAudit, scheduleTarget, out.ID, in.Action)
	})
	if err != nil {
		return app.ScheduleView{}, false, err
	}
	return out, replayed, nil
}

// storedRecipients reads the recipients of a schedule of the company; none when there is no such schedule.
func storedRecipients(ctx context.Context, tx pgx.Tx, org, id string) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT v FROM org_report_schedules s, jsonb_array_elements_text(s.recipient_membership_ids_json) v
		WHERE s.org_id=$1::uuid AND s.id=$2::uuid LIMIT $3`, org, id, intel.MaxReportRecipients)
	if err != nil {
		return nil, app.ErrUnavailable
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, app.ErrUnavailable
	}
	return out, nil
}

// membershipOf says whether the ID names a membership of the company, whatever
// its state: the run ledger accepts no other.
func membershipOf(ctx context.Context, tx pgx.Tx, org, id string) (bool, error) {
	var found bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM org_memberships WHERE org_id=$1::uuid AND id=$2::uuid)`, org, id).Scan(&found); err != nil {
		return false, app.ErrUnavailable
	}
	return found, nil
}

// author proves that the caller holds the rights of the report it schedules.
func (s *ScheduleStore) author(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member string, report intel.Report) error {
	_, err := entitled(ctx, tx, scope, s.Exports, member, report)
	if errors.Is(err, app.ErrReportRights) {
		return permissions.ErrPermissionDenied
	}
	return err
}

func (s *ScheduleStore) create(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member string, in app.ScheduleInput, zone *time.Location) (app.ScheduleView, error) {
	var none app.ScheduleView
	if !s.Enabled {
		return none, app.ErrUnavailable
	}
	org := scope.OrgID().String()
	report, _ := intel.ReportKind(in.ReportKind)
	if err := s.author(ctx, tx, scope, member, report); err != nil {
		return none, err
	}
	for _, recipient := range in.RecipientIDs {
		if _, err := entitled(ctx, tx, scope, s.Exports, recipient, report); errors.Is(err, app.ErrReportRights) {
			return none, app.ErrInvalid
		} else if err != nil {
			return none, err
		}
	}
	// The company lock makes the cap exact.
	var open int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM org_report_schedules WHERE org_id=$1::uuid AND state<>'ENDED'`, org).Scan(&open); err != nil {
		return none, app.ErrUnavailable
	}
	if open >= intel.MaxReportSchedules {
		return none, app.ErrConflict
	}
	id, err := s.NewID()
	if err != nil {
		return none, app.ErrUnavailable
	}
	recipients, err := json.Marshal(in.RecipientIDs)
	if err != nil {
		return none, app.ErrUnavailable
	}
	return scanSchedule(tx.QueryRow(ctx, `INSERT INTO org_report_schedules(org_id,id,operation_id,owner_membership_id,report_kind,cadence,recipient_membership_ids_json,state,next_due_at)
		VALUES($1::uuid,$2::uuid,$3::uuid,$4::uuid,$5,$6,$7::jsonb,'ACTIVE',$8) RETURNING `+scheduleColumns,
		org, id, in.OperationID, member, in.ReportKind, in.Cadence, recipients, intel.NextReportDue(in.Cadence, s.Now(), zone)))
}

func (s *ScheduleStore) change(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, member string, in app.ScheduleInput, zone *time.Location) (app.ScheduleView, error) {
	var none app.ScheduleView
	org := scope.OrgID().String()
	current, err := scanSchedule(tx.QueryRow(ctx, `SELECT `+scheduleColumns+` FROM org_report_schedules WHERE org_id=$1::uuid AND id=$2::uuid FOR UPDATE`, org, in.ScheduleID))
	if err != nil {
		return none, mapPGErr(err)
	}
	mine := current.OwnerID == member
	if !mine {
		admin, err := administers(ctx, tx, org, member, s.Admins)
		if err != nil {
			return none, err
		}
		// Another member's schedule does not exist for the rest.
		if !admin {
			return none, app.ErrNotFound
		}
	}
	if current.Revision != *in.Revision || current.State == "ENDED" {
		return none, app.ErrConflict
	}
	state, reason := "ENDED", ""
	var next *time.Time
	switch in.Action {
	case app.SchedulePause:
		if current.State != "ACTIVE" {
			return none, app.ErrConflict
		}
		state, reason = "PAUSED", pausedByOwner
	case app.ScheduleResume:
		if !s.Enabled {
			return none, app.ErrUnavailable
		}
		if !mine {
			return none, permissions.ErrPermissionDenied
		}
		// A stored ACTIVE schedule without a due instant is confirmed here.
		if current.State == "ACTIVE" && current.NextDueAt != "" {
			return none, app.ErrConflict
		}
		report, ok := intel.ReportKind(current.ReportKind)
		if !ok || !intel.ReportCadence(current.Cadence) || len(current.RecipientIDs) == 0 || len(current.RecipientIDs) > intel.MaxReportRecipients {
			return none, app.ErrInvalid
		}
		if err := s.author(ctx, tx, scope, member, report); err != nil {
			return none, err
		}
		for _, recipient := range current.RecipientIDs {
			if ok, err := membershipOf(ctx, tx, org, recipient); err != nil {
				return none, err
			} else if !ok {
				return none, app.ErrInvalid
			}
		}
		// Stored rows were never counted: the running ones stay capped.
		var running int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM org_report_schedules WHERE org_id=$1::uuid AND id<>$2::uuid AND state<>'ENDED' AND next_due_at IS NOT NULL`, org, in.ScheduleID).Scan(&running); err != nil {
			return none, app.ErrUnavailable
		}
		if running >= intel.MaxReportSchedules {
			return none, app.ErrConflict
		}
		due := intel.NextReportDue(current.Cadence, s.Now(), zone)
		state, next = "ACTIVE", &due
	}
	return scanSchedule(tx.QueryRow(ctx, `UPDATE org_report_schedules SET state=$3,pause_reason=$4,next_due_at=$5,queue_full_since=NULL,queue_refused_at=NULL,revision=revision+1,updated_at=clock_timestamp()
		WHERE org_id=$1::uuid AND id=$2::uuid RETURNING `+scheduleColumns, org, in.ScheduleID, state, reason, next))
}

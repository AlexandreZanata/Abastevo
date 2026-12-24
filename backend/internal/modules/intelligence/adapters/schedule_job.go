package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	intel "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// ReportScheduleKind is the recurring job that runs the report schedules
// (B-BR-EMP-859, EDR-453).
const ReportScheduleKind = "org-report-schedule"

const (
	reportReadyNotice    = "rpt.report.ready"
	reportPausedNotice   = "rpt.schedule.paused"
	reportSkippedNotice  = "rpt.schedule.skipped"
	reportDeliveredAudit = "rpt.schedule.delivered"
	reportPausedAudit    = "rpt.schedule.paused"
	reportSkippedAudit   = "rpt.schedule.skipped"

	// schedulesPerCompany and filesPerPass bound one pass (B-BR-EMP-859).
	schedulesPerCompany = 5
	filesPerPass        = 100
	waitingPerCompany   = 100
	// queueRetry is how long a full export queue is waited for.
	queueRetry = 24 * time.Hour

	skipInactive  = "RECIPIENT_INACTIVE"
	skipNoRights  = "RIGHTS_LOST"
	skipQueueFull = "EXPORT_QUEUE_FULL"
	failExpired   = "EXPORT_EXPIRED"
)

// ReportNoticeKinds are the notices of report schedules. Their parameters are a
// report code or a number, never a name.
func ReportNoticeKinds() []notice.Kind {
	codes := []string{}
	for _, r := range intel.Reports() {
		codes = append(codes, r.Code)
	}
	permission := string(app.ReportSchedulePolicy(false).Permission)
	report := map[string]notice.Param{"report": {Type: notice.ParamCode, Codes: codes}}
	return []notice.Kind{
		{Name: reportReadyNotice, Templates: []string{reportReadyNotice}, Permission: permission, Params: report},
		// No permission: it also reaches the owner who just lost the right to
		// export, and it carries only a report code.
		{Name: reportPausedNotice, Templates: []string{reportPausedNotice}, Params: report},
		{Name: reportSkippedNotice, Templates: []string{reportSkippedNotice}, Permission: permission,
			Params: map[string]notice.Param{"count": {Type: notice.ParamCount}}},
	}
}

// ReportScheduler runs the due schedules of every active company and tells each
// recipient when their file is ready. Admins hear of a paused schedule.
type ReportScheduler struct {
	Pool    *pgxpool.Pool
	Audit   findingAudit
	Notices findingNotices
	Exports app.ReportExports
	Admins  []string
	NewID   func() (string, error)
	Now     func() time.Time
}

var _ jobs.Handler = ReportScheduler{}

func (ReportScheduler) Kind() string { return ReportScheduleKind }
func (ReportScheduler) Version() int { return 1 }

func (w ReportScheduler) Handle(ctx context.Context, job jobs.Job) error {
	var payload struct {
		Version int `json:"version"`
	}
	if w.Pool == nil || w.Audit == nil || w.Notices == nil || w.Exports == nil || w.NewID == nil || w.Now == nil || len(w.Admins) == 0 {
		return app.ErrUnavailable
	}
	if httpapi.DecodeJSON(job.Payload, &payload) != nil || payload.Version != 1 {
		return app.ErrInvalid
	}
	budget := filesPerPass
	return eachActiveCompany(ctx, w.Pool, func(ctx context.Context, scope kernel.OrgScope) error {
		return errors.Join(w.settle(ctx, scope), w.run(ctx, scope, &budget))
	})
}

type waitingRun struct {
	schedule, start, recipient, export, kind, owner string
}

// settle closes the runs whose file is finished. Each one commits alone.
func (w ReportScheduler) settle(ctx context.Context, scope kernel.OrgScope) error {
	org := scope.OrgID().String()
	var finished []waitingRun
	err := database.WithOrgTx(ctx, w.Pool, scope, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT r.schedule_id::text,r.period_start::text,r.recipient_membership_id::text,r.export_job_id::text,s.report_kind,s.owner_membership_id::text
			FROM org_report_schedule_runs r JOIN org_report_schedules s ON (s.org_id,s.id)=(r.org_id,r.schedule_id)
			WHERE r.org_id=$1::uuid AND r.state='REQUESTED' ORDER BY r.created_at LIMIT $2`, org, waitingPerCompany)
		if err != nil {
			return app.ErrUnavailable
		}
		waiting, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (waitingRun, error) {
			var r waitingRun
			return r, row.Scan(&r.schedule, &r.start, &r.recipient, &r.export, &r.kind, &r.owner)
		})
		if err != nil {
			return app.ErrUnavailable
		}
		for _, r := range waiting {
			file, err := w.Exports.StateTx(ctx, tx, scope, r.recipient, r.export)
			if err != nil {
				return err
			}
			if file.Ready || file.Expired || file.Failure != "" {
				finished = append(finished, r)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// The runs of one schedule commit together, so that the owner hears once of
	// all the files of this pass that did not arrive.
	bySchedule := map[string][]waitingRun{}
	order := []string{}
	for _, r := range finished {
		if _, seen := bySchedule[r.schedule]; !seen {
			order = append(order, r.schedule)
		}
		bySchedule[r.schedule] = append(bySchedule[r.schedule], r)
	}
	var failed error
	for _, schedule := range order {
		failed = errors.Join(failed, w.deliver(ctx, scope, bySchedule[schedule]))
	}
	return failed
}

// lockCompany shares the accounts, then holds the company root; false when the
// company is not ACTIVE.
func lockCompany(ctx context.Context, tx pgx.Tx, org string, members []string) (bool, *time.Location, error) {
	if err := lockAccounts(ctx, tx, org, members, false); err != nil {
		return false, nil, err
	}
	var state, zone string
	if err := tx.QueryRow(ctx, `SELECT state,COALESCE(time_zone,'') FROM organizations WHERE org_id=$1::uuid FOR UPDATE`, org).Scan(&state, &zone); err != nil {
		return false, nil, app.ErrUnavailable
	}
	return state == "ACTIVE", companyZone(zone), nil
}

// deliver closes the finished runs of one schedule.
func (w ReportScheduler) deliver(ctx context.Context, scope kernel.OrgScope, runs []waitingRun) error {
	org := scope.OrgID().String()
	schedule, owner := runs[0].schedule, runs[0].owner
	members := []string{owner}
	for _, r := range runs {
		members = append(members, r.recipient)
	}
	return database.WithOrgTx(ctx, w.Pool, scope, func(tx pgx.Tx) error {
		active, _, err := lockCompany(ctx, tx, org, members)
		if err != nil || !active {
			return err
		}
		missing := 0
		for _, r := range runs {
			left, err := w.close(ctx, tx, scope, r)
			if err != nil {
				return err
			}
			if left {
				missing++
			}
		}
		if missing == 0 {
			return nil
		}
		return w.skipped(ctx, tx, scope, schedule, owner, missing)
	})
}

// close tells the recipient that the file is ready, after checking their rights
// once more (B-BR-EMP-860). It reports a recipient left without the file.
func (w ReportScheduler) close(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, r waitingRun) (bool, error) {
	org := scope.OrgID().String()
	report, ok := intel.ReportKind(r.kind)
	if !ok {
		return false, app.ErrUnavailable
	}
	var job string
	err := tx.QueryRow(ctx, `SELECT export_job_id::text FROM org_report_schedule_runs
		WHERE org_id=$1::uuid AND schedule_id=$2::uuid AND period_start=$3::date AND recipient_membership_id=$4::uuid AND state='REQUESTED'
		FOR UPDATE SKIP LOCKED`, org, r.schedule, r.start, r.recipient).Scan(&job)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil // Another runner has it.
	}
	if err != nil {
		return false, app.ErrUnavailable
	}
	file, err := w.Exports.StateTx(ctx, tx, scope, r.recipient, job)
	if err != nil {
		return false, err
	}
	state, reason := "NOTIFIED", ""
	var recipient app.ReportMember
	switch {
	case file.RightsLost:
		state, reason = "SKIPPED", skipNoRights
	case file.Failure != "":
		state, reason = "FAILED", file.Failure
	case file.Expired:
		state, reason = "FAILED", failExpired
	case !file.Ready:
		return false, nil
	default:
		recipient, err = entitled(ctx, tx, scope, w.Exports, r.recipient, report)
		if errors.Is(err, app.ErrReportRights) {
			state, reason = "SKIPPED", skipNoRights
		} else if err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE org_report_schedule_runs SET state=$5,reason_code=$6,updated_at=clock_timestamp()
		WHERE org_id=$1::uuid AND schedule_id=$2::uuid AND period_start=$3::date AND recipient_membership_id=$4::uuid`,
		org, r.schedule, r.start, r.recipient, state, reason); err != nil {
		return false, app.ErrUnavailable
	}
	if state != "NOTIFIED" {
		return true, nil
	}
	return false, w.tell(ctx, tx, scope, announcementOf{actor: recipient.AccountID, name: reportReadyNotice, action: reportDeliveredAudit,
		targetType: "export", targetID: job, params: map[string]string{"report": report.Code}, members: []string{r.recipient}})
}

// run takes the due schedules of one company, each in its own transaction.
func (w ReportScheduler) run(ctx context.Context, scope kernel.OrgScope, budget *int) error {
	org := scope.OrgID().String()
	now := w.Now().UTC()
	var due []string
	err := database.WithOrgTx(ctx, w.Pool, scope, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text FROM org_report_schedules
			WHERE org_id=$1::uuid AND state='ACTIVE' AND next_due_at IS NOT NULL AND next_due_at<=$2
			ORDER BY COALESCE(queue_refused_at,next_due_at),id LIMIT $3`, org, now, schedulesPerCompany)
		if err != nil {
			return app.ErrUnavailable
		}
		due, err = pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return app.ErrUnavailable
		}
		return nil
	})
	if err != nil {
		return err
	}
	var failed error
	for _, id := range due {
		if *budget <= 0 {
			break
		}
		used := 0
		err := database.WithOrgTx(ctx, w.Pool, scope, func(tx pgx.Tx) error {
			var err error
			used, err = w.one(ctx, tx, scope, id, now, *budget)
			return err
		})
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		*budget -= used
	}
	return failed
}

// one runs a due schedule: it checks the owner, asks for one file per
// recipient who may still receive it and moves the schedule to its next due
// instant. It returns the number of files asked for.
func (w ReportScheduler) one(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, id string, now time.Time, budget int) (int, error) {
	org := scope.OrgID().String()
	before, err := scanSchedule(tx.QueryRow(ctx, `SELECT `+scheduleColumns+` FROM org_report_schedules WHERE org_id=$1::uuid AND id=$2::uuid`, org, id))
	if err != nil {
		return 0, app.ErrUnavailable
	}
	members := append(slices.Clone(before.RecipientIDs), before.OwnerID)
	if err := lockAccounts(ctx, tx, org, members, false); err != nil {
		return 0, err
	}
	// Without the capability or the plan an interactive export is refused too.
	// The schedule stays due: nothing is asked for and nothing is caught up.
	if err := w.Exports.CheckCompanyTx(ctx, tx, scope); errors.Is(err, app.ErrReportCompanyOff) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	active, zone, err := lockCompany(ctx, tx, org, members)
	if err != nil || !active {
		return 0, err
	}
	var since, refused pgtype.Timestamptz
	err = tx.QueryRow(ctx, `SELECT queue_full_since,queue_refused_at FROM org_report_schedules
		WHERE org_id=$1::uuid AND id=$2::uuid AND state='ACTIVE' AND next_due_at<=$3 FOR UPDATE SKIP LOCKED`, org, id, now).Scan(&since, &refused)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil // Run, paused or ended meanwhile.
	}
	if err != nil {
		return 0, app.ErrUnavailable
	}
	report, ok := intel.ReportKind(before.ReportKind)
	if !ok || !intel.ReportCadence(before.Cadence) || len(before.RecipientIDs) > intel.MaxReportRecipients {
		return 0, w.pause(ctx, tx, scope, before, pausedBadKind, report)
	}
	if _, err := entitled(ctx, tx, scope, w.Exports, before.OwnerID, report); errors.Is(err, app.ErrReportRights) {
		return 0, w.pause(ctx, tx, scope, before, pausedNoRights, report)
	} else if err != nil {
		return 0, err
	}
	start, end := intel.ReportPeriod(before.Cadence, now, zone)
	// The wait for room starts at the first refusal. A stop longer than the
	// wait itself starts it again: nothing was tried meanwhile.
	waiting := now
	if since.Valid && refused.Valid && now.Sub(refused.Time) <= queueRetry {
		waiting = since.Time
	}
	used, skipped, unknown, deferred, full := 0, 0, 0, false, false
	for _, recipient := range before.RecipientIDs {
		var done bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM org_report_schedule_runs
			WHERE org_id=$1::uuid AND schedule_id=$2::uuid AND period_start=$3::date AND recipient_membership_id=$4::uuid)`, org, id, start, recipient).Scan(&done); err != nil {
			return 0, app.ErrUnavailable
		}
		if done {
			continue
		}
		state, reason, export := "REQUESTED", "", ""
		member, ok, err := activeMember(ctx, tx, org, recipient)
		switch {
		case err != nil:
			return 0, err
		case !ok:
			known, err := membershipOf(ctx, tx, org, recipient)
			if err != nil {
				return 0, err
			}
			// Stored data may name nobody of the company. The ledger cannot
			// hold it, and it must never fail the pass.
			if !known {
				unknown++
				continue
			}
			state, reason = "SKIPPED", skipInactive
		case used >= budget:
			deferred = true
			continue
		default:
			export, err = w.Exports.QueueTx(ctx, tx, scope, member, report, report.Parameters(start, end))
			switch {
			case errors.Is(err, app.ErrReportRights):
				state, reason = "SKIPPED", skipNoRights
			case errors.Is(err, app.ErrReportQueueFull):
				if now.Before(waiting.Add(queueRetry)) {
					deferred, full = true, true
					continue
				}
				state, reason = "SKIPPED", skipQueueFull
			case err != nil:
				return 0, err
			default:
				used++
			}
		}
		if state == "SKIPPED" {
			skipped++
		}
		// The primary key is what forbids a second file for a period.
		if _, err := tx.Exec(ctx, `INSERT INTO org_report_schedule_runs(org_id,schedule_id,period_start,period_end,recipient_membership_id,state,reason_code,export_job_id)
			VALUES($1::uuid,$2::uuid,$3::date,$4::date,$5::uuid,$6,$7,NULLIF($8,'')::uuid)`, org, id, start, end, recipient, state, reason, export); err != nil {
			return 0, app.ErrUnavailable
		}
	}
	// Without a ledger row they are counted once, when the period is closed.
	if !deferred {
		skipped += unknown
	}
	if skipped > 0 {
		if err := w.skipped(ctx, tx, scope, id, before.OwnerID, skipped); err != nil {
			return 0, err
		}
	}
	if deferred {
		if full {
			if _, err := tx.Exec(ctx, `UPDATE org_report_schedules SET queue_full_since=$3,queue_refused_at=$4
				WHERE org_id=$1::uuid AND id=$2::uuid`, org, id, waiting, now); err != nil {
				return 0, app.ErrUnavailable
			}
		}
		return used, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE org_report_schedules SET next_due_at=$3,last_run_at=$4,queue_full_since=NULL,queue_refused_at=NULL,updated_at=clock_timestamp()
		WHERE org_id=$1::uuid AND id=$2::uuid`, org, id, intel.NextReportDue(before.Cadence, now, zone), now); err != nil {
		return 0, app.ErrUnavailable
	}
	return used, nil
}

// pause stops a schedule that may no longer run and tells its owner and the
// administrators.
func (w ReportScheduler) pause(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, s app.ScheduleView, reason string, report intel.Report) error {
	org := scope.OrgID().String()
	if _, err := tx.Exec(ctx, `UPDATE org_report_schedules SET state='PAUSED',pause_reason=$3,next_due_at=NULL,queue_full_since=NULL,queue_refused_at=NULL,revision=revision+1,updated_at=clock_timestamp()
		WHERE org_id=$1::uuid AND id=$2::uuid`, org, s.ID, reason); err != nil {
		return app.ErrUnavailable
	}
	// A kind outside the list has no code to name; the schedule still stops.
	if report.Code == "" {
		return nil
	}
	admins, err := intelligence.New(tx).FindingResponsibles(ctx, intelligence.FindingResponsiblesParams{OrgID: org, Roles: w.Admins})
	if err != nil {
		return app.ErrUnavailable
	}
	members := []string{s.OwnerID}
	for _, a := range admins {
		if a.MembershipID != s.OwnerID {
			members = append(members, a.MembershipID)
		}
	}
	actor, err := membershipAccount(ctx, tx, org, s.OwnerID)
	if err != nil {
		return err
	}
	return w.tell(ctx, tx, scope, announcementOf{actor: actor, name: reportPausedNotice, action: reportPausedAudit,
		targetType: scheduleTarget, targetID: s.ID, params: map[string]string{"report": report.Code}, members: members})
}

func (w ReportScheduler) skipped(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, schedule, owner string, count int) error {
	actor, err := membershipAccount(ctx, tx, scope.OrgID().String(), owner)
	if err != nil {
		return err
	}
	return w.tell(ctx, tx, scope, announcementOf{actor: actor, name: reportSkippedNotice, action: reportSkippedAudit,
		targetType: scheduleTarget, targetID: schedule, params: map[string]string{"count": strconv.Itoa(count)}, members: []string{owner}})
}

// membershipAccount is the account an audit event names, whatever the state of
// the membership (EDR-193: the audit log has no system actor).
func membershipAccount(ctx context.Context, tx pgx.Tx, org, membership string) (string, error) {
	var account string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(account_id,account_tombstone)::text FROM org_memberships WHERE org_id=$1::uuid AND id=$2::uuid`, org, membership).Scan(&account); err != nil {
		return "", app.ErrUnavailable
	}
	return account, nil
}

type announcementOf struct {
	actor, name, action, targetType, targetID string
	params                                    map[string]string
	members                                   []string
}

// tell writes one audit event and its notices in the caller's transaction.
func (w ReportScheduler) tell(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, a announcementOf) error {
	batch, err := w.NewID()
	if err != nil {
		return app.ErrUnavailable
	}
	raw, err := json.Marshal([]any{"intelligence.report-schedule.v1", scope.OrgID().String(), a.action, a.targetID, batch, a.params})
	if err != nil {
		return app.ErrUnavailable
	}
	sum := sha256.Sum256(raw)
	record := audit.Event{OperationID: batch, ActorID: a.actor, Action: a.action, TargetType: a.targetType, TargetID: a.targetID, RequestHash: hex.EncodeToString(sum[:])}
	source := event.Event{ID: batch, Name: a.name, TargetType: a.targetType, TargetID: a.targetID, Revision: 1}
	_, err = w.Audit.RecordChangeTx(ctx, tx, scope, record, func(ctx context.Context, tx pgx.Tx) error {
		var requests []notice.Request
		for members := range slices.Chunk(a.members, notice.MaxRecipients) {
			requests = append(requests, notice.Request{Key: "report:" + batch + ":" + strconv.Itoa(len(requests)), Kind: a.name, Template: a.name, Params: a.params, Recipients: members})
		}
		if _, err := w.Notices.RequestTx(ctx, tx, scope, source, requests); err != nil {
			return err
		}
		return w.Notices.Dispatch(ctx, scope, tx, source)
	})
	return err
}

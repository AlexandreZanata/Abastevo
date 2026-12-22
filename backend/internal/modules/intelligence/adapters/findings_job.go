package adapters

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	event "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgevent/domain"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// FindingDetectionKind is the hourly job that raises findings
// (B-BR-EMP-661).
const FindingDetectionKind = "org-finding-detection"

const (
	findingsNotice  = "find.finding.raised"
	findingRunAudit = "find.run.scheduled"
	recentDays      = 35
	// overlap reads again what may have been committed while the last run read.
	overlap = 5 * time.Minute
)

// FindingNoticeKind tells the people who decide findings how many new ones
// wait for them (BR-FIND-005).
func FindingNoticeKind() notice.Kind {
	return notice.Kind{Name: findingsNotice, Templates: []string{findingsNotice}, Permission: string(app.FindingResolvePolicy(false).Permission),
		Params: map[string]notice.Param{"count": {Type: notice.ParamCount}}}
}

type findingNotices interface {
	RequestTx(context.Context, pgx.Tx, kernel.OrgScope, event.Event, []notice.Request) ([]notice.Registered, error)
	Dispatch(context.Context, kernel.OrgScope, pgx.Tx, event.Event) error
}

type findingAudit interface {
	RecordChangeTx(context.Context, pgx.Tx, kernel.OrgScope, audit.Event, func(context.Context, pgx.Tx) error) (bool, error)
}

// FindingDetector runs the detectors for every active company whose records
// changed since its last run. Roles are the ones that decide findings.
type FindingDetector struct {
	Pool    *pgxpool.Pool
	Audit   findingAudit
	Notices findingNotices
	Roles   []string
	NewID   func() (string, error)
	Now     func() time.Time
}

var _ jobs.Handler = FindingDetector{}

func (FindingDetector) Kind() string { return FindingDetectionKind }
func (FindingDetector) Version() int { return 1 }

func (w FindingDetector) Handle(ctx context.Context, job jobs.Job) error {
	var payload struct {
		Version int `json:"version"`
	}
	if w.Pool == nil || w.Audit == nil || w.Notices == nil || w.NewID == nil || w.Now == nil || len(w.Roles) == 0 {
		return app.ErrUnavailable
	}
	if httpapi.DecodeJSON(job.Payload, &payload) != nil || payload.Version != 1 {
		return app.ErrInvalid
	}
	// organizations is hidden from an unscoped role; the index is not.
	rows, err := w.Pool.Query(ctx, `SELECT org_id::text FROM org_platform_index WHERE state='ACTIVE' ORDER BY org_id`)
	if err != nil {
		return app.ErrUnavailable
	}
	companies, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return app.ErrUnavailable
	}
	var failed error
	for _, raw := range companies {
		// One company's failure never holds back the others; the retry finds
		// nothing new in the ones that finished.
		if err := w.company(ctx, raw); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func (w FindingDetector) company(ctx context.Context, raw string) error {
	id, err := kernel.ParseOrgID(raw)
	if err != nil {
		return app.ErrInvalid
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		return app.ErrInvalid
	}
	return database.WithOrgTx(ctx, w.Pool, scope, func(tx pgx.Tx) error {
		q, now := intelligence.New(tx), w.Now().UTC()
		last, err := q.LastFindingRun(ctx, raw)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return app.ErrUnavailable
		}
		since := now.Add(-maxDetectionWindow)
		if err == nil {
			since = last.Time.Add(-overlap)
		}
		changed, err := q.FindingSourcesChanged(ctx, intelligence.FindingSourcesChangedParams{OrgID: raw, Since: at(since)})
		if err != nil {
			return app.ErrUnavailable
		}
		if !changed {
			return nil
		}
		from, err := q.FindingWindowStart(ctx, intelligence.FindingWindowStartParams{OrgID: raw, Since: at(since), Floor: at(now.Add(-maxDetectionWindow)), Recent: at(now.AddDate(0, 0, -recentDays))})
		if err != nil {
			return app.ErrUnavailable
		}
		run, err := w.NewID()
		if err != nil {
			return app.ErrUnavailable
		}
		raised, _, err := detectTx(ctx, tx, w.NewID, detection{org: raw, run: run, operation: run, from: from.Time.UTC(), to: now})
		if err != nil {
			return mapPGErr(err)
		}
		if raised == 0 {
			return nil
		}
		return w.tell(ctx, tx, scope, run, raised)
	})
}

// tell writes one audit event for the run and asks for one notice per person
// who decides findings. The audit log has no system actor (EDR-193): the event
// carries the first of those people and an action that only this job uses.
func (w FindingDetector) tell(ctx context.Context, tx pgx.Tx, scope kernel.OrgScope, run string, raised int) error {
	people, err := intelligence.New(tx).FindingResponsibles(ctx, intelligence.FindingResponsiblesParams{OrgID: scope.OrgID().String(), Roles: w.Roles})
	if err != nil {
		return app.ErrUnavailable
	}
	if len(people) == 0 {
		return nil
	}
	members := make([]string, len(people))
	for i, p := range people {
		members[i] = p.MembershipID
	}
	sum := sha256.Sum256([]byte("intelligence.finding-run.v1:" + scope.OrgID().String() + ":" + run + ":" + strconv.Itoa(raised)))
	record := audit.Event{OperationID: run, ActorID: people[0].AccountID, Action: findingRunAudit, TargetType: "findingrun", TargetID: run, RequestHash: hex.EncodeToString(sum[:])}
	source := event.Event{ID: run, Name: findingsNotice, TargetType: "findingrun", TargetID: run, Revision: 1}
	_, err = w.Audit.RecordChangeTx(ctx, tx, scope, record, func(ctx context.Context, tx pgx.Tx) error {
		var requests []notice.Request
		for recipients := range slices.Chunk(members, notice.MaxRecipients) {
			requests = append(requests, notice.Request{Key: "findings:" + run + ":" + strconv.Itoa(len(requests)), Kind: findingsNotice, Template: findingsNotice,
				Params: map[string]string{"count": strconv.Itoa(raised)}, Recipients: recipients})
		}
		if _, err := w.Notices.RequestTx(ctx, tx, scope, source, requests); err != nil {
			return err
		}
		return w.Notices.Dispatch(ctx, scope, tx, source)
	})
	return err
}

package adapters

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// FindingEscalationKind is the daily job that tells the administrators about
// findings that nobody took (BR-FIND-005, B-BR-EMP-851).
const FindingEscalationKind = "org-finding-escalation"

const (
	findingsOverdueNotice  = "find.finding.overdue"
	findingEscalationAudit = "find.escalation.notified"
	// escalationAge is the default of BR-FIND-005.
	escalationAge = 15 * 24 * time.Hour
	// maxEscalated bounds what one run of one company marks and counts.
	maxEscalated = 500
)

// FindingOverdueNoticeKind tells how many findings wait without a responsible
// member (B-BR-EMP-852).
func FindingOverdueNoticeKind() notice.Kind {
	return notice.Kind{Name: findingsOverdueNotice, Templates: []string{findingsOverdueNotice}, Permission: string(app.FindingResolvePolicy(false).Permission),
		Params: map[string]notice.Param{"count": {Type: notice.ParamCount}}}
}

// FindingEscalator marks, per active company, the overdue findings and tells
// one batch to the people who hold one of Roles for the whole company.
type FindingEscalator struct {
	Pool    *pgxpool.Pool
	Audit   findingAudit
	Notices findingNotices
	Roles   []string
	NewID   func() (string, error)
	Now     func() time.Time
}

var _ jobs.Handler = FindingEscalator{}

func (FindingEscalator) Kind() string { return FindingEscalationKind }
func (FindingEscalator) Version() int { return 1 }

func (w FindingEscalator) Handle(ctx context.Context, job jobs.Job) error {
	var payload struct {
		Version int `json:"version"`
	}
	if w.Pool == nil || w.Audit == nil || w.Notices == nil || w.NewID == nil || w.Now == nil || len(w.Roles) == 0 {
		return app.ErrUnavailable
	}
	if httpapi.DecodeJSON(job.Payload, &payload) != nil || payload.Version != 1 {
		return app.ErrInvalid
	}
	return eachActiveCompany(ctx, w.Pool, w.company)
}

// company marks and tells in one transaction: a failed notice leaves nothing
// marked, and without anyone to tell nothing is marked either.
func (w FindingEscalator) company(ctx context.Context, scope kernel.OrgScope) error {
	org := scope.OrgID().String()
	return database.WithOrgTx(ctx, w.Pool, scope, func(tx pgx.Tx) error {
		q, before := intelligence.New(tx), at(w.Now().UTC().Add(-escalationAge))
		due, err := q.HasOverdueFinding(ctx, intelligence.HasOverdueFindingParams{OrgID: org, RaisedBefore: before})
		if err != nil {
			return app.ErrUnavailable
		}
		if !due {
			return nil
		}
		if _, err := q.LockFindingCompany(ctx, org); err != nil {
			return app.ErrUnavailable
		}
		people, err := q.FindingResponsibles(ctx, intelligence.FindingResponsiblesParams{OrgID: org, Roles: w.Roles})
		if err != nil {
			return app.ErrUnavailable
		}
		if len(people) == 0 {
			return nil
		}
		marked, err := q.MarkOverdueFindings(ctx, intelligence.MarkOverdueFindingsParams{OrgID: org, RaisedBefore: before, RowLimit: maxEscalated})
		if err != nil {
			return mapPGErr(err)
		}
		// Another run marked them while this one waited for the company.
		if marked == 0 {
			return nil
		}
		batch, err := w.NewID()
		if err != nil {
			return app.ErrUnavailable
		}
		return announcement{batch: batch, count: int(marked), name: findingsOverdueNotice, action: findingEscalationAudit, targetType: "organization", targetID: org,
			key: "overdue", digest: "intelligence.finding-escalation.v1"}.send(ctx, tx, scope, w.Audit, w.Notices, people)
	})
}

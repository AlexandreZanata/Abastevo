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

// TenureEndKind is the daily job that tells who manages the fleet that the
// expected end of how an asset is held was reached (BR-FLEET-013).
const TenureEndKind = "org-asset-tenure-end"

const (
	tenureEndNotice = "fleet.tenure.ended"
	tenureEndAudit  = "fleet.tenure.end_notified"
	// maxTenureEnds bounds what one run of one company marks and counts.
	maxTenureEnds = 500
)

// TenureEndNoticeKind tells how many assets reached the expected end
// (B-BR-EMP-684).
func TenureEndNoticeKind() notice.Kind {
	return notice.Kind{Name: tenureEndNotice, Templates: []string{tenureEndNotice}, Permission: "fleet.asset.manage",
		Params: map[string]notice.Param{"count": {Type: notice.ParamCount}}}
}

// TenureEndTeller marks, per active company, the current periods whose
// expected end was reached and tells one batch to the people who hold one of
// Roles for the whole company. It writes nothing about the asset.
type TenureEndTeller struct {
	Pool    *pgxpool.Pool
	Audit   findingAudit
	Notices findingNotices
	Roles   []string
	NewID   func() (string, error)
	Now     func() time.Time
}

var _ jobs.Handler = TenureEndTeller{}

func (TenureEndTeller) Kind() string { return TenureEndKind }
func (TenureEndTeller) Version() int { return 1 }

func (w TenureEndTeller) Handle(ctx context.Context, job jobs.Job) error {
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
func (w TenureEndTeller) company(ctx context.Context, scope kernel.OrgScope) error {
	org := scope.OrgID().String()
	return database.WithOrgTx(ctx, w.Pool, scope, func(tx pgx.Tx) error {
		q, now := intelligence.New(tx), at(w.Now().UTC())
		due, err := q.HasTenureEndToTell(ctx, intelligence.HasTenureEndToTellParams{OrgID: org, At: now})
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
		marked, err := q.MarkTenureEndsTold(ctx, intelligence.MarkTenureEndsToldParams{OrgID: org, At: now, RowLimit: maxTenureEnds})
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
		return announcement{batch: batch, count: int(marked), name: tenureEndNotice, action: tenureEndAudit, targetType: "organization", targetID: org,
			key: "tenure-end", digest: "fleet.tenure-end.v1"}.send(ctx, tx, scope, w.Audit, w.Notices, people)
	})
}

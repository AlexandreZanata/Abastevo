package adapters

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/intelligence"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/intelligence/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/maintenance/domain/plan"
	notice "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgnotify/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/httpapi"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/jobs"
)

// ServiceEvaluationKind is the job of UC-MAINT-02 and UC-MAINT-07: it stores
// the state of every open service whose readings or local day changed.
const ServiceEvaluationKind = "org-maintenance-evaluation"

const (
	serviceOverdueNotice = "maint.service.overdue"
	missingReadingNotice = "maint.reading.missing"
	serviceOverdueAudit  = "maint.overdue.notified"
	missingReadingAudit  = "maint.missing_reading.notified"
)

// ServiceNoticeKinds are the alerts of BR-MAINT-013 and BR-MAINT-009. Each one
// carries how many services began to need attention since the last check.
func ServiceNoticeKinds() []notice.Kind {
	kinds := make([]notice.Kind, 0, 2)
	for _, name := range []string{serviceOverdueNotice, missingReadingNotice} {
		kinds = append(kinds, notice.Kind{Name: name, Templates: []string{name}, Permission: string(app.PlanPolicy(false).Permission),
			Params: map[string]notice.Param{"count": {Type: notice.ParamCount}}})
	}
	return kinds
}

// ServiceEvaluator recomputes the stale services of every active company and
// tells the people who hold one of Roles for the whole company.
type ServiceEvaluator struct {
	Store   *Store
	Audit   findingAudit
	Notices findingNotices
	Roles   []string
}

var _ jobs.Handler = ServiceEvaluator{}

func (ServiceEvaluator) Kind() string { return ServiceEvaluationKind }
func (ServiceEvaluator) Version() int { return 1 }

func (w ServiceEvaluator) Handle(ctx context.Context, job jobs.Job) error {
	var payload struct {
		Version int `json:"version"`
	}
	if w.Store == nil || w.Store.Pool == nil || w.Store.Usage == nil || w.Store.NewID == nil || w.Audit == nil || w.Notices == nil || len(w.Roles) == 0 {
		return app.ErrUnavailable
	}
	if httpapi.DecodeJSON(job.Payload, &payload) != nil || payload.Version != 1 {
		return app.ErrInvalid
	}
	return eachActiveCompany(ctx, w.Store.Pool, w.company)
}

// company stores each service in its own transaction, so a reading never waits
// for the whole fleet, and tells what became overdue in the last one.
func (w ServiceEvaluator) company(ctx context.Context, scope kernel.OrgScope) error {
	org := scope.OrgID().String()
	var stale []intelligence.OpenServicesRow
	err := database.WithOrgTx(ctx, w.Store.Pool, scope, func(tx pgx.Tx) error {
		var err error
		stale, err = intelligence.New(tx).OpenServices(ctx, intelligence.OpenServicesParams{OrgID: org, StaleOnly: true, RowLimit: maxStaleServices})
		return err
	})
	if err != nil {
		return app.ErrUnavailable
	}
	var failed error
	for _, o := range stale {
		failed = errors.Join(failed, database.WithOrgTx(ctx, w.Store.Pool, scope, func(tx pgx.Tx) error {
			_, err := w.Store.refreshService(ctx, tx, scope, o.PlanID, serviceRead)
			return err
		}))
	}
	return errors.Join(failed, w.tell(ctx, scope))
}

// tell marks and announces in one transaction: a failed notice leaves nothing
// marked, and without anyone to tell nothing is marked either.
func (w ServiceEvaluator) tell(ctx context.Context, scope kernel.OrgScope) error {
	org := scope.OrgID().String()
	return database.WithOrgTx(ctx, w.Store.Pool, scope, func(tx pgx.Tx) error {
		q := intelligence.New(tx)
		chosen, err := q.MissingReadingDays(ctx, org)
		if err != nil {
			return app.ErrUnavailable
		}
		days := int32(plan.SilentLimit(int(chosen)))
		due, err := q.HasServiceAlert(ctx, intelligence.HasServiceAlertParams{OrgID: org, SilentDays: days})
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
		overdue, err := q.MarkOverdueServices(ctx, org)
		if err != nil {
			return mapPGErr(err)
		}
		silent, err := q.MarkSilentServices(ctx, intelligence.MarkSilentServicesParams{OrgID: org, SilentDays: days})
		if err != nil {
			return mapPGErr(err)
		}
		for _, a := range []announcement{
			{count: int(overdue), name: serviceOverdueNotice, action: serviceOverdueAudit, key: "overdue-service", digest: "intelligence.service-overdue.v1"},
			{count: int(silent), name: missingReadingNotice, action: missingReadingAudit, key: "missing-reading", digest: "intelligence.missing-reading.v1"},
		} {
			if a.count == 0 {
				continue
			}
			if a.batch, err = w.Store.NewID(); err != nil {
				return app.ErrUnavailable
			}
			a.targetType, a.targetID = "organization", org
			if err := a.send(ctx, tx, scope, w.Audit, w.Notices, people); err != nil {
				return err
			}
		}
		return nil
	})
}

// ServiceEvaluationEvery is how often the readings of the companies are compared
// with the stored states.
const ServiceEvaluationEvery = 10 * time.Minute

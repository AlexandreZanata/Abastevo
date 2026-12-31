package adapters

import (
	"context"
	"errors"

	trackingq "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/tracking"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/tracking/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
)

const caseAction = "tracking.alert.decided"
const caseTarget = "tracking_alert"

func (s *GeofenceStore) ReadCases(ctx context.Context, scope kernel.OrgScope, actor app.GeofenceActor, decision access.Decision, query app.CaseQuery) (app.CaseView, error) {
	return s.alertCases(ctx, scope, actor, decision, query, nil)
}
func (s *GeofenceStore) ChangeCase(ctx context.Context, scope kernel.OrgScope, actor app.GeofenceActor, decision access.Decision, cmd app.CaseCommand) (app.CaseView, error) {
	return s.alertCases(ctx, scope, actor, decision, app.CaseQuery{AlertID: cmd.AlertID}, &cmd)
}

func (s *GeofenceStore) alertCases(ctx context.Context, scope kernel.OrgScope, actor app.GeofenceActor, decision access.Decision, query app.CaseQuery, cmd *app.CaseCommand) (app.CaseView, error) {
	if s == nil || s.Pool == nil || absent(s.Authority) || absent(s.Audit) {
		return app.CaseView{}, app.ErrUnavailable
	}
	if query.Validate() != nil || cmd != nil && cmd.Validate() != nil {
		return app.CaseView{}, app.ErrMalformed
	}
	org := scope.OrgID().String()
	if actor.Validate() != nil || decision.Check(ctx, scope, actor.AccountID, app.GeofencePermission, org) != nil {
		return app.CaseView{}, app.ErrUnavailable
	}
	member := decision.Subject().MembershipID()
	var out app.CaseView
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckGeofenceTx(ctx, tx, scope, actor, member, org, cmd != nil); err != nil {
			return err
		}
		q := trackingq.New(tx)
		if query.AlertID == "" {
			after := query.After
			if after == "" {
				after = "00000000-0000-0000-0000-000000000000"
			}
			rows, err := q.CaseQueue(ctx, trackingq.CaseQueueParams{OrgID: org, AfterID: after, Closed: query.Closed})
			if err != nil {
				return err
			}
			if len(rows) > 20 {
				out.NextID = rows[19].Alert
				rows = rows[:20]
			}
			for _, r := range rows {
				out.Entries = append(out.Entries, app.CaseEntry{AlertID: r.Alert, TripID: r.Trip, Kind: r.Kind, State: domain.AlertCase{Revision: r.Revision, Status: r.Status, Owner: r.Owner, Due: r.DueAt.Time.UTC()}})
			}
			return nil
		}
		key := trackingq.CurrentAlertCaseParams{OrgID: org, Alert: query.AlertID}
		row, err := q.CurrentAlertCase(ctx, key)
		if errors.Is(err, pgx.ErrNoRows) {
			return app.ErrNotFound
		}
		if err != nil {
			return err
		}
		current := domain.AlertCase{Revision: row.Revision, Status: row.Status, Owner: row.Owner, Due: row.DueAt.Time.UTC()}
		if cmd != nil {
			event := audit.Event{OperationID: cmd.OperationID, ActorID: actor.AccountID, Action: caseAction, TargetType: caseTarget, TargetID: cmd.AlertID, RequestHash: cmd.Hash()}
			replayed, err := s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
				next, err := current.Apply(member, cmd.Command, row.Observed.Time)
				if err != nil {
					return err
				}
				n, err := trackingq.New(tx).RecordCaseDecision(ctx, trackingq.RecordCaseDecisionParams{OrgID: org, Alert: cmd.AlertID, Revision: next.Revision,
					Operation: cmd.OperationID, Actor: member, Owner: next.Owner, Action: cmd.Command.Action, Status: next.Status, Note: cmd.Command.Note, DueAt: timestamp(next.Due)})
				if err != nil {
					return err
				}
				if n != 1 {
					return domain.ErrCaseConflict
				}
				return nil
			})
			if err != nil {
				return err
			}
			out.Replayed = replayed
		}
		rows, err := q.CaseHistory(ctx, trackingq.CaseHistoryParams{OrgID: org, Alert: query.AlertID, Before: query.Before})
		if err != nil {
			return err
		}
		out.Current = current
		for i, r := range rows {
			state := domain.AlertCase{Revision: r.Revision, Status: r.Status, Owner: r.Owner, Due: r.DueAt.Time.UTC()}
			if i == 0 && query.Before == 0 {
				out.Current = state
			}
			out.Entries = append(out.Entries, app.CaseEntry{AlertID: query.AlertID, Actor: r.Actor, Action: r.Action, Note: r.Note, RecordedAt: r.RecordedAt.Time.UTC(), State: state})
			if i == 19 && r.Revision > 2 {
				out.NextBefore = r.Revision
			}
		}
		return nil
	})
	if err != nil {
		return app.CaseView{}, err
	}
	return out, nil
}

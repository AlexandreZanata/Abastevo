package adapters

import (
	"context"
	"errors"
	"fmt"

	db "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/orgconnector"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	organization "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgconnector/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	trackerSaved  = "integ.tracker.saved"
	trackerTarget = "integration.tracker"
)

func (s Store) ListTrackers(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, filter app.TrackerFilter) (app.TrackerPage, error) {
	if s.Pool == nil || s.Authority == nil {
		return app.TrackerPage{}, app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) ||
		filter.Limit < 1 || filter.Limit > 100 || filter.After != "" && !audit.ValidID(filter.After) || filter.AssetID != "" && !audit.ValidID(filter.AssetID) {
		return app.TrackerPage{}, domain.ErrInvalid
	}
	page := app.TrackerPage{Trackers: make([]domain.Tracker, 0, filter.Limit)}
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckConnectionTx(ctx, tx, scope, actor, member, app.ListTrackers); err != nil {
			return err
		}
		rows, err := db.New(tx).ListVehicleTrackers(ctx, db.ListVehicleTrackersParams{
			OrgID: scope.OrgID().String(), AssetID: filter.AssetID, AfterID: filter.After, RowLimit: int32(filter.Limit + 1),
		})
		if err != nil {
			return err
		}
		if len(rows) > filter.Limit {
			rows = rows[:filter.Limit]
			page.After = rows[len(rows)-1].ID
		}
		for _, row := range rows {
			page.Trackers = append(page.Trackers, trackerRecord(row))
		}
		return nil
	})
	if err != nil {
		return app.TrackerPage{}, err
	}
	return page, nil
}

// Bind the exact review and hardware version without exposing credential
// references or approval identities. Authority is independently rechecked.
func trackerToken(id string, revision int64, approval string, version int64) string {
	return app.Digest([]byte(fmt.Sprintf("tracker:%s:%d:%s:%d", id, revision, approval, version)))
}

func trackerRecord(row db.ListVehicleTrackersRow) domain.Tracker {
	item := domain.Tracker{ID: row.ID, AssetLabel: row.AssetLabel, Revision: row.Revision, ChangedAt: row.ChangedAt.Time.UTC(),
		TrackerSettings: domain.TrackerSettings{AssetID: row.AssetID, Label: row.Label, Provider: row.ProviderCode, DeviceCode: row.DeviceCode, ExpectedSeconds: row.ExpectedSeconds}}
	if row.ConnectionID != "" {
		item.Connection = &domain.Connection{ID: row.ConnectionID, Label: row.ConnectionLabel, Kind: domain.Telematics, Provider: row.ProviderCode,
			Revision: row.ConnectionRevision, State: domain.State(row.ConnectionState), ApprovalCurrent: row.ApprovalCurrent, ChangedAt: row.ConnectionChanged.Time.UTC()}
	}
	if !row.ApprovalCurrent && row.CandidateID != "" {
		item.BindingToken = trackerToken(row.ID, row.Revision, row.CandidateID, row.CandidateRevision)
	}
	if row.LastReceivedAt.Valid {
		at := row.LastReceivedAt.Time.UTC()
		item.LastReceivedAt = &at
	}
	return item
}

func readTracker(ctx context.Context, q *db.Queries, org, id string) (domain.Tracker, error) {
	rows, err := q.ListVehicleTrackers(ctx, db.ListVehicleTrackersParams{OrgID: org, TrackerID: id, RowLimit: 1})
	if err != nil {
		return domain.Tracker{}, err
	}
	if len(rows) != 1 {
		return domain.Tracker{}, domain.ErrDenied
	}
	return trackerRecord(rows[0]), nil
}

// Company writes retain the root lock through the audit, binding and projection.
// A replay can return current metadata but cannot pick up a new approval.
func (s Store) SaveTracker(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, change app.TrackerChange) (app.TrackerResult, error) {
	if s.Pool == nil || s.Authority == nil || s.Audit == nil {
		return app.TrackerResult{}, app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) || change.Validate() != nil {
		return app.TrackerResult{}, domain.ErrInvalid
	}
	org, id := scope.OrgID().String(), change.TrackerID
	if id == "" || change.ReplaceConnectionRevision > 0 {
		id = change.OperationID
	}
	event := audit.Event{OperationID: change.OperationID, ActorID: actor.AccountID, Action: trackerSaved,
		TargetType: trackerTarget, TargetID: id, RequestHash: change.Digest(scope)}
	var out app.TrackerResult
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckConnectionTx(ctx, tx, scope, actor, member, app.SaveTracker); err != nil {
			return err
		}
		var err error
		out.Replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			return applyTracker(ctx, db.New(tx), org, id, change)
		})
		if err != nil {
			return err
		}
		out.Tracker, err = readTracker(ctx, db.New(tx), org, id)
		if out.Replayed && errors.Is(err, domain.ErrDenied) {
			// A later replacement already retired this registration.
			return domain.ErrConflict
		}
		return err
	})
	if err != nil {
		return app.TrackerResult{}, err
	}
	return out, nil
}

func applyTracker(ctx context.Context, q *db.Queries, org, id string, change app.TrackerChange) error {
	s := change.Settings
	var previous *domain.Connection
	if change.TrackerID != "" {
		current, err := readTracker(ctx, q, org, change.TrackerID)
		if err != nil {
			return err
		}
		if current.Revision != change.Revision {
			return domain.ErrConflict
		}
		previous = current.Connection
		if change.BindingToken != "" && (current.BindingToken != change.BindingToken || current.CheckChange(s, true) != nil) {
			return domain.ErrConflict
		}
		if change.ReplaceConnectionRevision > 0 {
			if err := current.CheckReplacement(s, change.ReplaceConnectionRevision); err != nil {
				return err
			}
		} else if err := current.CheckChange(s, previous != nil); err != nil {
			return err
		}
	}
	if _, err := q.LockTrackerVehicle(ctx, db.LockTrackerVehicleParams{OrgID: org, AssetID: s.AssetID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.ErrDenied
		}
		return err
	}
	now, err := q.ReadConnectionClock(ctx)
	if err != nil || !now.Valid {
		return app.ErrUnavailable
	}
	connectionID, err := trackerBinding(ctx, q, org, change, previous, now)
	if err != nil {
		return err
	}
	if change.ReplaceConnectionRevision > 0 {
		err = requireOne(q.RetireVehicleTracker(ctx, db.RetireVehicleTrackerParams{
			OrgID: org, ID: change.TrackerID, ReplacementID: id, ExpectedRevision: change.Revision, ChangedAt: now}))
		if err != nil {
			return err
		}
	}
	if change.TrackerID == "" || change.ReplaceConnectionRevision > 0 {
		return requireOne(q.CreateVehicleTracker(ctx, db.CreateVehicleTrackerParams{
			OrgID: org, ID: id, AssetID: s.AssetID, ConnectionID: connectionID, ProviderCode: s.Provider,
			DeviceCode: s.DeviceCode, Label: s.Label, ExpectedSeconds: s.ExpectedSeconds, ChangedAt: now}))
	}
	count, err := q.EditVehicleTracker(ctx, db.EditVehicleTrackerParams{OrgID: org, ID: id, ExpectedRevision: change.Revision,
		AssetID: s.AssetID, ConnectionID: connectionID, ProviderCode: s.Provider, DeviceCode: s.DeviceCode,
		Label: s.Label, ExpectedSeconds: s.ExpectedSeconds, ChangedAt: now})
	var constraint *pgconn.PgError
	if errors.As(err, &constraint) && constraint.Code == "23505" {
		return domain.ErrConflict
	}
	return requireOne(count, err)
}

// The panel cannot create an approval, select a credential or implicitly enable
// delivery. Only a unique current and ready review may supply the connection.
func trackerBinding(ctx context.Context, q *db.Queries, org string, change app.TrackerChange, previous *domain.Connection, now pgtype.Timestamptz) (string, error) {
	if previous != nil && previous.ApprovalCurrent {
		if change.ReplaceConnectionRevision > 0 {
			row, err := q.GetConnection(ctx, db.GetConnectionParams{OrgID: org, ID: previous.ID})
			if err != nil {
				return "", err
			}
			review, err := currentApproval(ctx, q, org, row.ApprovalID)
			if err != nil {
				return "", err
			}
			if review.Revision != row.ApprovalRevision || review.Provider != change.Settings.Provider ||
				review.Check(domain.Telematics, change.Settings.AssetID, now.Time, true) != nil {
				return "", domain.ErrConflict
			}
		}
		return previous.ID, nil
	}
	s := change.Settings
	rows, err := q.TrackerCandidates(ctx, db.TrackerCandidatesParams{OrgID: org, AssetID: s.AssetID, ProviderCode: s.Provider, AsOf: now})
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		if change.BindingToken != "" {
			return "", domain.ErrConflict
		}
		if previous != nil {
			return previous.ID, nil
		}
		return "", nil
	}
	if len(rows) != 1 {
		return "", domain.ErrConflict
	}
	match := rows[0]
	if change.TrackerID != "" {
		if change.BindingToken == "" {
			// A metadata edit does not confirm a newly available approval.
			if previous != nil {
				return previous.ID, nil
			}
			return "", nil
		}
		if change.BindingToken != trackerToken(change.TrackerID, change.Revision, match.ApprovalID, match.Revision) {
			return "", domain.ErrConflict
		}
	}
	review, err := currentApproval(ctx, q, org, match.ApprovalID)
	if err != nil {
		return "", err
	}
	if review.Revision != match.Revision || review.Provider != s.Provider || review.Check(domain.Telematics, s.AssetID, now.Time, true) != nil {
		return "", domain.ErrConflict
	}
	if match.ConnectionID != "" {
		return match.ConnectionID, nil
	}
	err = apply(ctx, q, org, change.OperationID, app.Change{Action: app.Configure, OperationID: change.OperationID, Label: s.Label,
		ApprovalID: review.ID, ApprovalRevision: review.Revision}, now)
	return change.OperationID, err
}

// SignalQuality uses the same two permissions and transaction lock as the
// registry. No employee, GPS coordinate or approval credential is returned.
func (s Store) SignalQuality(ctx context.Context, scope kernel.OrgScope, actor organization.CompanyActor, member string, f app.SignalFilter) ([]app.SignalRow, error) {
	if s.Pool == nil || s.Authority == nil {
		return nil, app.ErrUnavailable
	}
	if scope.Validate() != nil || actor.Validate() != nil || !audit.ValidID(member) || !f.Valid() {
		return nil, domain.ErrInvalid
	}
	out := make([]app.SignalRow, 0)
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckConnectionTx(ctx, tx, scope, actor, member, app.ListTrackers); err != nil {
			return err
		}
		rows, err := db.New(tx).SignalQuality(ctx, db.SignalQualityParams{OrgID: scope.OrgID().String(), Assets: f.AssetIDs, StartsAt: pgtype.Timestamptz{Time: f.StartsAt, Valid: true}, EndsAt: pgtype.Timestamptz{Time: f.EndsAt, Valid: true}})
		if err != nil {
			return err
		}
		for _, r := range rows {
			signal, err := domain.NewSignal(r.Slots, r.Filled)
			if err != nil {
				return app.ErrUnavailable
			}
			item := app.SignalRow{TrackerID: r.Tracker, AssetID: r.Asset, Label: r.Name, Provider: r.ProviderCode, Samples: r.Samples, Signal: signal}
			if signal.Sufficient {
				item.Ratio = &signal.CoveragePermille
			}
			if r.Samples > 0 {
				item.MeanDelay = &r.DelayMs
				item.PeakDelay = &r.PeakMs
			}
			out = append(out, item)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

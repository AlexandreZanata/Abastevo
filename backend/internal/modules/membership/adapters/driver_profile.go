package adapters

import (
	"context"

	q "github.com/AlexandreZanata/brazil-fuel-prices/backend/db/queries/membership"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	audit "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaudit/domain"
	orgtime "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgtime/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/database"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

var _ app.DriverProfileRepository = (*EmployeeStore)(nil)

const driverProfileChangedAction, driverProfileRemovedAction = "idn.driver_profile.changed", "idn.driver_profile.removed"

// The two actions say who changed or removed the facts and when. Neither
// carries a category or a day.
func driverProfileAuditDefinitions() []audit.Definition {
	return []audit.Definition{{Action: driverProfileChangedAction, TargetType: "employee"}, {Action: driverProfileRemovedAction, TargetType: "employee"}}
}

// evaluateDriver answers for the local calendar day of the server's clock in
// the zone of the employee's home unit, or of the organization without one
// (BR-TIME-004).
func evaluateDriver(row q.GetDriverProfileRow, licence d.DriverLicence) (app.DriverEvaluation, error) {
	if !row.ReadAt.Valid || row.ReadAt.InfinityModifier != pgtype.Finite {
		return app.DriverEvaluation{}, app.ErrRegisterUnavailable
	}
	zones := orgtime.ReportingZones{Organization: row.OrganizationZone}
	if row.HasUnit {
		zones.Unit = &row.UnitZone
	}
	local, err := orgtime.AttributeReportingDay(row.ReadAt.Time, zones)
	if err != nil {
		return app.DriverEvaluation{}, app.ErrRegisterUnavailable
	}
	eligibility, err := licence.Eligibility(local.Day)
	if err != nil {
		return app.DriverEvaluation{}, app.ErrRegisterUnavailable
	}
	return app.DriverEvaluation{Eligibility: eligibility, Day: local.Day, TimeZone: local.Zone}, nil
}

func (s *EmployeeStore) ChangeDriverProfile(ctx context.Context, scope kernel.OrgScope, a app.EmployeeActor, member string, c app.DriverProfileChange) (app.DriverProfileResult, bool, error) {
	if err := employeeCall(scope, a, member); err != nil {
		return app.DriverProfileResult{}, false, err
	}
	v, err := c.Snapshot()
	if err != nil {
		return app.DriverProfileResult{}, false, err
	}
	digest := c.Digest(scope)
	if !s.ready() || digest == "" {
		return app.DriverProfileResult{}, false, app.ErrRegisterUnavailable
	}
	org, action := scope.OrgID().String(), driverProfileChangedAction
	if !v.Licence.Informed() {
		action = driverProfileRemovedAction
	}
	result, replayed := app.DriverProfileResult{EmployeeID: v.EmployeeID}, false
	err = database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckEmployeeTx(ctx, tx, scope, a, member, v.EmployeeID, app.EmployeeManage); err != nil {
			return err
		}
		queries := q.New(tx)
		// An expired row no longer exists for the reader; it leaves now, so the
		// revision zero that the reader saw is the stored truth.
		if _, err := queries.DeleteExpiredDriverProfiles(ctx, q.DeleteExpiredDriverProfilesParams{OrgID: org, EmployeeID: v.EmployeeID}); err != nil {
			return err
		}
		row, err := queries.GetDriverProfile(ctx, q.GetDriverProfileParams{OrgID: org, EmployeeID: v.EmployeeID})
		if err != nil {
			return err
		}
		event := audit.Event{OperationID: v.OperationID, ActorID: a.AccountID, Action: action, TargetType: "employee", TargetID: v.EmployeeID, RequestHash: digest}
		replayed, err = s.Audit.RecordChangeTx(ctx, tx, scope, event, func(ctx context.Context, tx pgx.Tx) error {
			if row.Revision != v.ExpectedRevision {
				return d.ErrConflict
			}
			if v.Licence.Informed() {
				if row.Merged {
					return d.ErrMerged
				}
				if d.EmployeeState(row.EmployeeState) == d.EmployeeTerminated {
					return d.ErrTransition
				}
				if !row.ControlEnabled {
					return app.ErrLicenceControlOff
				}
			}
			queries := q.New(tx)
			if row.Revision == 0 {
				return queries.InsertDriverProfile(ctx, q.InsertDriverProfileParams{OrgID: org, EmployeeID: v.EmployeeID, LicenceCategories: v.Licence.Categories, LicenceExpiryDay: v.Licence.ExpiryDay, OperationID: v.OperationID})
			}
			changed, err := queries.ChangeDriverProfile(ctx, q.ChangeDriverProfileParams{OrgID: org, EmployeeID: v.EmployeeID, LicenceCategories: v.Licence.Categories, LicenceExpiryDay: v.Licence.ExpiryDay, OperationID: v.OperationID, ExpectedRevision: v.ExpectedRevision})
			if err != nil {
				return err
			}
			if changed != 1 {
				return d.ErrConflict
			}
			return nil
		})
		if err != nil {
			return err
		}
		if result.DriverEvaluation, err = evaluateDriver(row, v.Licence); err != nil {
			return err
		}
		// The write may have waited after the entry proof, as in WriteEmployee.
		return s.Authority.CheckEmployeeTx(ctx, tx, scope, a, member, v.EmployeeID, app.EmployeeManage)
	})
	if err != nil {
		return app.DriverProfileResult{}, false, employeeRegisterError(ctx, err)
	}
	return result, replayed, nil
}

func (s *EmployeeStore) ReadDriverProfile(ctx context.Context, scope kernel.OrgScope, a app.EmployeeActor, member, employeeID string) (app.DriverProfileView, error) {
	if err := employeeCall(scope, a, member); err != nil {
		return app.DriverProfileView{}, err
	}
	if _, err := id(scope, employeeID); err != nil {
		return app.DriverProfileView{}, err
	}
	if !s.ready() {
		return app.DriverProfileView{}, app.ErrRegisterUnavailable
	}
	var view app.DriverProfileView
	err := database.WithOrgTx(ctx, s.Pool, scope, func(tx pgx.Tx) error {
		if err := s.Authority.CheckEmployeeTx(ctx, tx, scope, a, member, employeeID, app.EmployeeRead); err != nil {
			return err
		}
		row, err := q.New(tx).GetDriverProfile(ctx, q.GetDriverProfileParams{OrgID: scope.OrgID().String(), EmployeeID: employeeID})
		if err != nil {
			return err
		}
		stored := d.DriverLicence{Categories: row.LicenceCategories, ExpiryDay: row.LicenceExpiryDay}
		view = app.DriverProfileView{EmployeeID: employeeID, ControlEnabled: row.ControlEnabled, Recorded: stored.Informed(), Revision: row.Revision}
		if row.ControlEnabled {
			view.Licence = stored
		}
		view.DriverEvaluation, err = evaluateDriver(row, view.Licence)
		return err
	})
	if err != nil {
		return app.DriverProfileView{}, employeeRegisterError(ctx, err)
	}
	return view, nil
}

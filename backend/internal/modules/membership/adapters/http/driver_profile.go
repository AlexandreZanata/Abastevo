package http

import (
	"context"

	company "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/companysession/adapters/http"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	guarded "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters/http"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	orgweb "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/adapters/http"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/orgapi"
	"github.com/go-chi/chi/v5"
)

const DriverProfileReadPath = EmployeePrefix + "/{employee_id}/driver-profile/read"
const DriverProfileChangePath = EmployeePrefix + "/{employee_id}/driver-profile/change"

// driverProfileRequest must state both facts, empty when unknown, and the
// revision the person saw, zero when there was none: leaving one out never
// removes stored data.
type driverProfileRequest struct {
	companyRequest
	SchemaVersion int       `json:"schema_version"`
	OperationID   string    `json:"operation_id"`
	Categories    *[]string `json:"licence_categories"`
	ExpiryDay     *string   `json:"licence_expiry_day"`
	Expected      *int64    `json:"expected_revision"`
}

func (v driverProfileRequest) CommandFields() orgapi.Command {
	return orgapi.Command{SchemaVersion: v.SchemaVersion, OperationID: v.OperationID}
}
func (v *driverProfileRequest) UnmarshalJSON(raw []byte) error {
	type plain driverProfileRequest
	var input plain
	if err := decode(raw, &input); err != nil {
		return err
	}
	*v = driverProfileRequest(input)
	return nil
}

func driverProfileView(v app.DriverProfileView) map[string]any {
	categories := v.Licence.Categories
	if categories == nil {
		categories = []string{}
	}
	return map[string]any{"employee_id": v.EmployeeID, "control_enabled": v.ControlEnabled, "recorded": v.Recorded, "revision": v.Revision,
		"licence_categories": categories, "licence_expiry_day": v.Licence.ExpiryDay,
		"eligibility": v.Eligibility, "evaluated_day": v.Day, "time_zone": v.TimeZone, "data_mode": "SYNTHETIC"}
}

// RegisterDriverProfiles exposes the EMP-IDN-014 command and read beside the
// employee record, under the same permissions.
func RegisterDriverProfiles(router chi.Router, service app.DriverProfileService, cookies company.Handler, gateway orgapi.Gateway, authorization access.Authorization, lookup app.EmployeeLookup) error {
	if !service.Enabled {
		return nil
	}
	if service.Repository == nil || lookup == nil {
		return app.ErrRegisterUnavailable
	}
	owned, gateway, err := orgweb.CompanyEntry(router, cookies, gateway)
	if err != nil {
		return err
	}
	resource := employeeResource{lookup}
	if err := guarded.Register(owned, DriverProfileChangePath, gateway, employeeRule(app.EmployeeManage, false, 200), authorization, app.EmployeePolicy(app.EmployeeManage), resource, func(ctx context.Context, p orgapi.Principal, decision access.Decision, input driverProfileRequest) (any, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, err
		}
		id, err := pathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		if input.Categories == nil || input.ExpiryDay == nil || input.Expected == nil {
			return nil, orgapi.ValidationFailed
		}
		command, err := app.NewDriverProfileChange(app.DriverProfileInput{OperationID: input.OperationID, EmployeeID: id, ExpectedRevision: *input.Expected,
			Licence: d.DriverLicence{Categories: *input.Categories, ExpiryDay: *input.ExpiryDay}})
		if err != nil {
			return nil, mapped(err)
		}
		result, replayed, err := service.Change(ctx, p.Scope, a, decision, command)
		if err != nil {
			return nil, mapped(err)
		}
		return map[string]any{"employee_id": result.EmployeeID, "eligibility": result.Eligibility, "evaluated_day": result.Day, "time_zone": result.TimeZone, "replayed": replayed, "data_mode": "SYNTHETIC"}, nil
	}); err != nil {
		return err
	}
	return guarded.Register(owned, DriverProfileReadPath, gateway, employeeRule(app.EmployeeRead, false, 200), authorization, app.EmployeePolicy(app.EmployeeRead), resource, func(ctx context.Context, p orgapi.Principal, decision access.Decision, _ readRequest) (any, error) {
		a, err := actor(ctx)
		if err != nil {
			return nil, err
		}
		id, err := pathID(ctx)
		if err != nil {
			return nil, orgapi.NotFound
		}
		v, err := service.Read(ctx, p.Scope, a, decision, id)
		if err != nil {
			return nil, mapped(err)
		}
		return driverProfileView(v), nil
	})
}

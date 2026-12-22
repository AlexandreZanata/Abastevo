package application

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
)

// ErrLicenceControlOff refuses licence facts while the organization has not
// turned on the control that needs them (BR-PRIV-005, BR-MAINT-040).
var ErrLicenceControlOff = errors.New("membership: licence control is off")

// DriverProfileInput states the licence facts of one employee (UC-IDN-15). No
// fact at all removes the stored ones. ExpectedRevision is the profile the
// person saw, zero when there was none.
type DriverProfileInput struct {
	privateRegister
	OperationID, EmployeeID string
	ExpectedRevision        int64
	Licence                 d.DriverLicence
}
type DriverProfileChange struct {
	privateRegister
	value DriverProfileInput
}

func NewDriverProfileChange(v DriverProfileInput) (DriverProfileChange, error) {
	licence, err := d.CanonicalDriverLicence(v.Licence)
	if err != nil || !canonicalEmployeeID(v.OperationID) || !canonicalEmployeeID(v.EmployeeID) || v.ExpectedRevision < 0 || v.ExpectedRevision == math.MaxInt64 || v.ExpectedRevision == 0 && !licence.Informed() {
		return DriverProfileChange{}, d.ErrInvalid
	}
	v.Licence = licence
	return DriverProfileChange{value: v}, nil
}
func (c DriverProfileChange) Snapshot() (DriverProfileInput, error) {
	v, err := NewDriverProfileChange(c.value)
	return v.value, err
}
func (c DriverProfileChange) Digest(scope kernel.OrgScope) string {
	v, err := c.Snapshot()
	if err != nil || scope.Validate() != nil {
		return ""
	}
	raw, _ := json.Marshal([]any{1, "idn.driver_profile.change", scope.OrgID().String(), v.OperationID, v.EmployeeID, v.ExpectedRevision, v.Licence.Categories, v.Licence.ExpiryDay})
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

// DriverEvaluation names the local day that decided an answer and the zone of
// that day: the employee's home unit, or the organization without one.
type DriverEvaluation struct {
	Eligibility   d.DriverEligibility
	Day, TimeZone string
}

func (v DriverEvaluation) check(licence d.DriverLicence) error {
	want, err := licence.Eligibility(v.Day)
	if err != nil || want != v.Eligibility || v.TimeZone == "" {
		return ErrRegisterUnavailable
	}
	return nil
}

// DriverProfileView withholds the facts while the control is off: Recorded
// still says that there is something to remove.
type DriverProfileView struct {
	privateRegister
	EmployeeID               string
	ControlEnabled, Recorded bool
	Revision                 int64
	Licence                  d.DriverLicence
	DriverEvaluation
}

// DriverProfileResult answers a change with the eligibility of its own facts,
// so a day that has already passed is saved and visible at once.
type DriverProfileResult struct {
	EmployeeID string
	DriverEvaluation
}

type DriverProfileRepository interface {
	ChangeDriverProfile(context.Context, kernel.OrgScope, EmployeeActor, string, DriverProfileChange) (DriverProfileResult, bool, error)
	ReadDriverProfile(context.Context, kernel.OrgScope, EmployeeActor, string, string) (DriverProfileView, error)
}

// DriverProfileService runs UC-IDN-15 with the permissions of the employee
// register: fresh idn.employee.manage to change, idn.employee.read to read.
type DriverProfileService struct {
	Enabled    bool
	Repository DriverProfileRepository
}

func (s DriverProfileService) Change(ctx context.Context, scope kernel.OrgScope, a EmployeeActor, decision access.Decision, c DriverProfileChange) (DriverProfileResult, bool, error) {
	v, err := c.Snapshot()
	if err != nil {
		return DriverProfileResult{}, false, err
	}
	if err := employeeCheck(ctx, s.Enabled, s.Repository != nil, scope, a, decision, v.EmployeeID, EmployeeManage); err != nil {
		return DriverProfileResult{}, false, err
	}
	result, replayed, err := s.Repository.ChangeDriverProfile(ctx, scope, a, decision.Subject().MembershipID(), c)
	if err != nil {
		return DriverProfileResult{}, false, err
	}
	if result.EmployeeID != v.EmployeeID || result.check(v.Licence) != nil {
		return DriverProfileResult{}, false, ErrRegisterUnavailable
	}
	return result, replayed, nil
}

func (s DriverProfileService) Read(ctx context.Context, scope kernel.OrgScope, a EmployeeActor, decision access.Decision, employee string) (DriverProfileView, error) {
	if !canonicalEmployeeID(employee) {
		return DriverProfileView{}, d.ErrInvalid
	}
	if err := employeeCheck(ctx, s.Enabled, s.Repository != nil, scope, a, decision, employee, EmployeeRead); err != nil {
		return DriverProfileView{}, err
	}
	v, err := s.Repository.ReadDriverProfile(ctx, scope, a, decision.Subject().MembershipID(), employee)
	if err != nil {
		return DriverProfileView{}, err
	}
	if v.EmployeeID != employee || v.Revision < 0 || v.Recorded && v.Revision == 0 || v.check(v.Licence) != nil || v.Licence.Informed() != (v.Recorded && v.ControlEnabled) {
		return DriverProfileView{}, ErrRegisterUnavailable
	}
	return v, nil
}

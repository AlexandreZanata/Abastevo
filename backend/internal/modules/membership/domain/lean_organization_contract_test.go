package domain_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

type organizationProfile struct{ Name, Registration, Email, Phone, Job, Unit string }

// The model is contracts/lean/Abastevo/Rules/OrganizationIdentity.lean.
func TestLeanOrganizationEmployeeProfile(t *testing.T) {
	leancontract.Replay(t, "organization/employee-profile", func(c organizationProfile) *organizationProfile {
		stored, err := d.CanonicalEmployeeProfile(d.EmployeeProfile{DisplayName: c.Name, RegistrationNumber: c.Registration,
			WorkEmail: c.Email, WorkPhone: c.Phone, JobTitle: c.Job, HomeUnitID: c.Unit})
		if err != nil {
			if !errors.Is(err, d.ErrInvalid) || stored != (d.EmployeeProfile{}) {
				t.Fatal("a refusal with another reason or with data", err)
			}
			return nil
		}
		return &organizationProfile{stored.DisplayName, stored.RegistrationNumber, stored.WorkEmail, stored.WorkPhone,
			stored.JobTitle, stored.HomeUnitID}
	})
}

// BR-IDN-006: a new personal field needs its purpose in docs/enterprise/modules/identity.md first. The licence is in
// the driver profile, which has a control of its own.
func TestLeanOrganizationEmployeeProfileHasOnlyTheWrittenFields(t *testing.T) {
	written := []string{"DisplayName", "HomeUnitID", "JobTitle", "RegistrationNumber", "WorkEmail", "WorkPhone"}
	var stored []string
	for _, field := range reflect.VisibleFields(reflect.TypeFor[d.EmployeeProfile]()) {
		if !field.Anonymous {
			stored = append(stored, field.Name)
		}
	}
	slices.Sort(stored)
	if !slices.Equal(stored, written) {
		t.Fatalf("the record of an employee has the fields %v, the rule names %v", stored, written)
	}
}

// BR-IDN-035. The model is contracts/lean/Abastevo/Rules/OrganizationIdentity.lean: two living accesses are never
// joined, and no access of the record that goes away is left behind.
func TestLeanOrganizationJoin(t *testing.T) {
	scope := leanEmp0Scope(t, 1)
	state := map[bool]string{false: string(d.EmployeeActive), true: string(d.EmployeeTerminated)}
	type in struct {
		Same, SourceMerged, SurvivorMerged bool
		SourceLive, SurvivorLive           int64
	}
	leancontract.Replay(t, "organization/join", func(c in) struct{ Joined bool } {
		survivor := 6
		if c.Same {
			survivor = 5
		}
		next, err := d.PlanEmployeeMerge(scope, leanEmployee(t, scope, 5, state[c.SourceMerged], 4, c.SourceMerged),
			leanEmployee(t, scope, survivor, state[c.SurvivorMerged], 4, c.SurvivorMerged), 4, 4, c.SourceLive,
			c.SurvivorLive, 0, leanReason(true))
		if err != nil {
			if !errors.Is(err, d.ErrMergeConflict) {
				t.Fatal("a refusal with another reason", err)
			}
			return struct{ Joined bool }{}
		}
		v, err := next.Snapshot(scope)
		if err != nil {
			t.Fatal(err)
		}
		return struct{ Joined bool }{v.State == d.EmployeeTerminated && v.MergedInto == leanID(survivor)}
	})
}

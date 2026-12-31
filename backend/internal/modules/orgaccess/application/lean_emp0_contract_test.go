package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/adapters"
	a "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/domain"
	cap "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgcapability/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/Emp0Access.lean.
func TestLeanEmp0CapabilityGate(t *testing.T) {
	type in struct {
		Module, Known, Read, Enabled bool
		Revision                     int64
		Plan, Effect                 string
	}
	effects := map[string]a.Effect{"READ": a.Read, "OPERATIONAL_WRITE": a.OperationalWrite,
		"CONFIGURATION_WRITE": a.ConfigurationWrite,
		"REDUCE_ACCESS":       a.ReduceAccess, "REGULARIZE_PLAN": a.RegularizePlan,
		"RESTORE_ORGANIZATION": a.RestoreOrganization, "RETAINED_EXPORT": a.RetainedExport}
	f := setup(t)
	ctx, finish := a.BeginRequest(t.Context())
	defer finish()
	pending, err := f.service.Prepare(ctx, f.scope, a.Actor{AccountID: account, Channel: "android",
		ContributorID: member, DeviceKeyID: employee}, f.policy, f.resource)
	if err != nil {
		t.Fatal(err)
	}
	broken := errors.New("synthetic failure")
	leancontract.Replay(t, "emp0/capability-gate", func(c in) string {
		effect, known := effects[c.Effect]
		if !known {
			t.Fatal("unknown effect", c.Effect)
		}
		policy := a.Policy{Permission: "org.structure.manage", Capability: "organizations", Effect: effect}
		if effect == a.RetainedExport {
			policy.Permission, policy.Fresh = "rpt.export.run", true
		}
		code := policy.Capability
		if !c.Known {
			code = "another"
		}
		catalog, err := cap.NewCatalog([]string{code})
		if err != nil {
			t.Fatal(err)
		}
		held := &states{state: cap.State{Enabled: c.Enabled, Revision: c.Revision}}
		if !c.Read {
			held.err = broken
		}
		gate := adapters.PilotEntitlements{Enabled: c.Module, Catalog: catalog, States: held}
		if c.Plan != "ABSENT" {
			gate.Plans = planCapabilitySource(func(_ context.Context, org kernel.OrgScope, asked string) (bool, bool, error) {
				if org != f.scope || asked != policy.Capability {
					t.Error("the plan of another company or capability was read")
				}
				if c.Plan == "BROKEN" {
					return false, false, broken
				}
				return c.Plan != "SILENT", c.Plan == "GIVES", nil
			})
		}
		switch err := gate.Check(ctx, f.scope, pending.Subject(), policy); {
		case err == nil:
			return ""
		case errors.Is(err, a.ErrUnavailable):
			return "unavailable"
		case errors.Is(err, a.ErrEntitlementRequired):
			return "entitlement"
		default:
			t.Fatal(err)
			return ""
		}
	})
}

// The only role of the person has a period; times are seconds.
func TestLeanEmp0RoleMoment(t *testing.T) {
	type in struct {
		Since, Now, Revision int64
		Until, Ended         *int64
		Target               string
	}
	second := func(at *int64) time.Time {
		if at == nil {
			return time.Time{}
		}
		return time.Unix(*at, 0).UTC()
	}
	leancontract.Replay(t, "emp0/role-moment", func(c in) string {
		f := setup(t)
		role, err := d.RehydrateAssignment(f.scope, d.AssignmentSnapshot{OrgID: f.scope.OrgID(), ID: target,
			MembershipID: member, AssignedBy: member, Role: d.Owner, Scope: d.OrgScope,
			TargetID: f.scope.OrgID().String(), ValidFrom: second(&c.Since), ValidTo: second(c.Until),
			EndedAt: second(c.Ended), Reason: "synthetic authority", Revision: c.Revision})
		if err != nil {
			t.Fatal(err)
		}
		f.source.value.Assignments = []d.Assignment{role}
		f.service.Now = func() time.Time { return second(&c.Now) }
		switch c.Target {
		case "MISSING":
			f.resource.err = a.ErrNotFound
		case "FOREIGN":
			f.resource.value.OrgID, _ = kernel.ParseOrgID(member)
		}
		ctx, finish := a.BeginRequest(t.Context())
		defer finish()
		pending, err := f.service.Prepare(ctx, f.scope, a.Actor{AccountID: account, Channel: "android",
			ContributorID: member, DeviceKeyID: employee}, f.policy, f.resource)
		if err == nil {
			_, err = f.service.Complete(ctx, pending, f.proof)
		}
		switch {
		case err == nil:
			return "ALLOWED"
		case errors.Is(err, d.ErrPermissionDenied):
			return "FORBIDDEN"
		case errors.Is(err, d.ErrResourceNotFound):
			return "RECORD_NOT_FOUND"
		default:
			t.Fatal(err)
			return ""
		}
	})
}

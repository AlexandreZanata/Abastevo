package application_test

import (
	"testing"

	members "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/membership/application"
	access "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/orgaccess/application"
	app "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/application"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/OrganizationLife.lean. The effect of a policy decides what the command
// may do in a company that is suspended or archived.
func TestLeanOrganizationCommandEffect(t *testing.T) {
	policies := map[string]access.Policy{
		"EMPLOYEE_READ":     members.EmployeePolicy(members.EmployeeRead),
		"EMPLOYEE_REVIEW":   members.EmployeePolicy(members.EmployeeReview),
		"EMPLOYEE_WRITE":    members.EmployeePolicy(members.EmployeeManage),
		"MERGE_READ":        members.EmployeeMergePolicy(false),
		"MERGE":             members.EmployeeMergePolicy(true),
		"REHIRE":            members.RehirePolicy(),
		"INVITATION_READ":   members.InvitationPolicy(members.InvitationRead),
		"INVITATION_ISSUE":  members.InvitationPolicy(members.InvitationIssue),
		"INVITATION_RESEND": members.InvitationPolicy(members.InvitationResend),
		"INVITATION_REVOKE": members.InvitationPolicy(members.InvitationRevoke),
		"ACCESS_READ":       members.MembershipAccessPolicy(members.MembershipAccessRead),
		"ACCESS_SUSPEND":    members.MembershipAccessPolicy(members.MembershipSuspend),
		"ACCESS_REACTIVATE": members.MembershipAccessPolicy(members.MembershipReactivate),
		"HANDOVER_READ":     members.OffboardingPolicy(false),
		"ACCESS_END":        members.OffboardingPolicy(true),
		"DEVICE_READ":       members.DevicePolicy(false),
		"DEVICE_REVOKE":     members.DevicePolicy(true),
		"SETTINGS_READ":     app.SettingsPolicy(false),
		"SETTINGS_MEMBERS":  app.SettingsMembersPolicy(),
		"SETTINGS_WRITE":    app.SettingsPolicy(true),
		"STRUCTURE_READ":    app.StructurePolicy(false),
		"STRUCTURE_WRITE":   app.StructurePolicy(true),
		"LEGAL_READ":        app.LegalPolicy(false, false),
		"LEGAL_WRITE":       app.LegalPolicy(true, true),
		"TRANSFER_READ":     app.OwnershipTransferReadPolicy(),
		"TRANSFER_PROPOSE":  app.OwnershipTransferProposePolicy(),
		"TRANSFER_ACCEPT":   app.OwnershipTransferAcceptPolicy(),
		"TRANSFER_STOP":     app.OwnershipTransferCancelPolicy(),
		"LIFECYCLE_READ":    app.LifecyclePolicy(false),
		"LIFECYCLE_MOVE":    app.LifecyclePolicy(true),
	}
	effects := map[access.Effect]string{access.Read: "READ", access.OperationalWrite: "OPERATIONAL_WRITE",
		access.ConfigurationWrite: "CONFIGURATION_WRITE", access.ReduceAccess: "REDUCE_ACCESS",
		access.RegularizePlan: "REGULARIZE_PLAN", access.RestoreOrganization: "RESTORE_ORGANIZATION",
		access.RetainedExport: "RETAINED_EXPORT"}
	type out struct{ Effect, Right string }
	leancontract.Replay(t, "organization/command-effect", func(c struct{ Command string }) out {
		policy, known := policies[c.Command]
		if !known {
			t.Fatal(c.Command)
		}
		return out{effects[policy.Effect], string(policy.Permission)}
	})
}

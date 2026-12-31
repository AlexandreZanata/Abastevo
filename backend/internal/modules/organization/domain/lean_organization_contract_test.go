package domain_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

// The model is contracts/lean/Abastevo/Rules/OrganizationStructure.lean.
func TestLeanOrganizationUnitZone(t *testing.T) {
	type out struct{ Zone, Place string }
	leancontract.Replay(t, "organization/unit-zone", func(c struct{ Company, Zone, Place string }) *out {
		stored, err := d.CanonicalUnitProfile(d.UnitProfile{Name: "Unit A", Code: "A1", TimeZone: c.Zone,
			EstablishmentID: c.Place}, c.Company)
		if err != nil {
			if !errors.Is(err, d.ErrInvalid) || stored != (d.UnitProfile{}) {
				t.Fatal("a refusal with another reason or with data", err)
			}
			return nil
		}
		return &out{stored.TimeZone, stored.EstablishmentID}
	})
}

// The model is contracts/lean/Abastevo/Rules/OrganizationLife.lean.
func TestLeanOrganizationSettingsDefaults(t *testing.T) {
	type out struct {
		ReviewTrips, ReviewFuelings, ReviewExpenses, LitresPer100km, ConfirmInvitations bool
		Levels, ClosureDays, IntakeDays                                                 int
		SkewSeconds                                                                     int64
		DelegationDays, InvitationDays, ActivationHours                                 int
		Slots                                                                           []*int
	}
	people := map[string]int{leanOrg: 1, leanOther: 2}
	leancontract.Replay(t, "organization/settings-defaults", func(c struct{ Creator int }) out {
		creator := map[int]string{1: leanOrg, 2: leanOther}[c.Creator]
		v, err := d.DefaultSettingsValues("America/Cuiaba", creator)
		if err != nil || v.TimeZone != "America/Cuiaba" {
			t.Fatal("the first settings are refused", err)
		}
		slot := func(id string) *int {
			if id == "" {
				return nil
			}
			person := people[id]
			return &person
		}
		r, p := v.Responsibilities, v.Policies
		var slots []*int
		for _, pair := range []d.ResponsibilityPair{r.ReviewFallback, r.PlatformNotices, r.DataProtection, r.Billing} {
			slots = append(slots, slot(pair.PrimaryID), slot(pair.SubstituteID))
		}
		return out{v.ReviewRequired.Trips, v.ReviewRequired.Fuelings, v.ReviewRequired.Expenses,
			v.ConsumptionDisplay == d.ConsumptionLPer100KM, p.RequireInvitationConfirmation, v.ApprovalLevelsDefault,
			v.ClosurePeriodDays, p.IntakeWindowDays, p.ClockSkewLimitSeconds, p.DelegationMaximumDays,
			p.InvitationValidityDays, p.ActivationValidityHours, slots}
	})
}

// BR-ORG-034. The model is contracts/lean/Abastevo/Rules/OrganizationLife.lean: a transfer names two people, and an
// answer counts once and inside the seven days.
func TestLeanOrganizationTransfer(t *testing.T) {
	scope := leanScope(t, leanOrg)
	type in struct {
		SameMember   bool
		State        string
		Expires, Now int64
		Accepted     *int64
	}
	type out struct {
		Valid    bool
		Answered *bool
	}
	instant := func(seconds int64) time.Time { return time.Unix(seconds, 0).UTC() }
	leancontract.Replay(t, "organization/transfer", func(c in) out {
		transfer := d.OwnershipTransfer{TransferID: leanCommand, OrgID: leanOrg, InitiatorMembershipID: leanPart,
			TargetMembershipID: leanMember, State: d.OwnershipTransferState(c.State), CreatedAt: instant(1000),
			ExpiresAt: instant(c.Expires), OperationID: leanAccount}
		if c.SameMember {
			transfer.TargetMembershipID = leanPart
		}
		if c.Accepted != nil {
			at := instant(*c.Accepted)
			transfer.AcceptedAt = &at
		}
		got := out{Valid: transfer.Validate(scope) == nil}
		if now := instant(c.Now); got.Valid && transfer.IsPendingAt(now) {
			transfer.State, transfer.AcceptedAt = d.OwnershipTransferAccepted, &now
			answered := transfer.Validate(scope) == nil && !transfer.IsPendingAt(now)
			got.Answered = &answered
		}
		return got
	})
}

// BR-ORG-004: the kind of a customer is a label. Every command answers a company of any kind as it answers a company
// without a kind, and the only difference in what is stored is the label.
func TestLeanOrganizationKindIsOnlyALabel(t *testing.T) {
	scope := leanScope(t, leanOrg)
	states := []d.State{d.PendingSetup, d.Active, d.Suspended, d.Archived, d.Closed}
	reasons := []d.Reason{"", d.Billing, d.Terms}
	full := d.Conditions{ActiveUnits: 1, ActiveOwners: 1, TermsRecorded: true, NoOperationalRecords: true,
		SuspensionReason: d.Billing, SuspensionResolved: true, ArchiveClear: true, Closure: d.ClosureElapsed}
	kept := full
	kept.Closure = d.ClosureCancelled
	kept.ActiveUnits = 0
	type answer struct {
		value d.Snapshot
		fails string
	}
	run := func(kinds []d.Kind) []answer {
		var all []answer
		for _, state := range states {
			for _, held := range reasons {
				company, err := d.Rehydrate(scope, d.Snapshot{ID: scope.OrgID(), State: state, Revision: 3,
					SuspensionReason: held, Profile: d.Profile{Name: "Company A", TimeZone: "America/Cuiaba", Kinds: kinds}})
				note := func(next d.Organization, err error) {
					one := answer{}
					if err != nil {
						one.fails = err.Error()
					} else if one.value, err = next.Snapshot(scope); err != nil {
						t.Fatal(err)
					}
					if err == nil && len(one.value.Profile.Kinds) != len(kinds) {
						t.Fatalf("the label %v became %v", kinds, one.value.Profile.Kinds)
					}
					one.value.Profile.Kinds = nil
					all = append(all, one)
				}
				note(company, err)
				if err != nil {
					continue
				}
				for _, to := range states {
					for _, facts := range []d.Conditions{full, kept, {}} {
						note(company.Transition(scope, 3, to, facts))
					}
				}
				note(company.SetSuspension(scope, 3, d.Terms))
				note(company.ResolveSuspension(scope, 3, d.Billing))
			}
		}
		return all
	}
	plain := run(nil)
	moved := 0
	for _, one := range plain {
		if one.fails == "" {
			moved++
		}
	}
	if moved < 10 || moved == len(plain) {
		t.Fatalf("the comparison has %d accepted answers of %d and says nothing", moved, len(plain))
	}
	for _, kind := range []d.Kind{d.Delivery, d.Carrier, d.Services, d.Farm, d.Other} {
		if got := run([]d.Kind{kind}); !reflect.DeepEqual(got, plain) {
			t.Errorf("a company of the kind %s is answered in another way", kind)
		}
	}
}

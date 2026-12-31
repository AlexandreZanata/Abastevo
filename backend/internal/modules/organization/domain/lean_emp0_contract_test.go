package domain_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/kernel"
	d "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/organization/domain"
	"github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/platform/leancontract"
)

const (
	leanOrg   = "7b0e2a54-0000-4000-8000-000000000001"
	leanOther = "7b0e2a54-0000-4000-8000-000000000002"
)

func leanScope(t *testing.T, raw string) kernel.OrgScope {
	t.Helper()
	id, err := kernel.ParseOrgID(raw)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := kernel.NewOrgScope(id)
	if err != nil {
		t.Fatal(err)
	}
	return scope
}

// The model is contracts/lean/Abastevo/Rules/Emp0Organization.lean.
func TestLeanEmp0CompanyLife(t *testing.T) {
	scope, other := leanScope(t, leanOrg), leanScope(t, leanOther)
	type in struct {
		State, Held, Act, To, Cause, Closure      string
		Revision, Expected, Units, Owners         int64
		Named, Zoned, Own, Terms, Empty, Resolved bool
		Clear                                     bool
	}
	type out struct {
		Refusal, State, Held string
		Revision             int64
	}
	refusals := []struct {
		err  error
		name string
	}{{d.ErrScope, "scope"}, {d.ErrClosed, "closed"}, {d.ErrConflict, "conflict"}, {d.ErrRevision, "revision"},
		{d.ErrInvalid, "invalid"}, {d.ErrTransition, "transition"}, {d.ErrConditions, "conditions"}}
	leancontract.Replay(t, "emp0/company-life", func(c in) out {
		profile := d.Profile{}
		if c.Named {
			profile.Name = "Frota Exemplo"
		}
		if c.Zoned {
			profile.TimeZone = "America/Sao_Paulo"
		}
		company, err := d.Rehydrate(scope, d.Snapshot{ID: scope.OrgID(), Profile: profile, State: d.State(c.State),
			Revision: c.Revision, SuspensionReason: d.Reason(c.Held)})
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		used := scope
		if !c.Own {
			used = other
		}
		var next d.Organization
		switch c.Act {
		case "move":
			next, err = company.Transition(used, c.Expected, d.State(c.To), d.Conditions{ActiveUnits: c.Units,
				ActiveOwners: c.Owners, TermsRecorded: c.Terms, NoOperationalRecords: c.Empty,
				SuspensionReason: d.Reason(c.Cause), SuspensionResolved: c.Resolved, ArchiveClear: c.Clear,
				Closure: d.ClosureDisposition(c.Closure)})
		case "suspend":
			next, err = company.SetSuspension(used, c.Expected, d.Reason(c.Cause))
		case "resolve":
			next, err = company.ResolveSuspension(used, c.Expected, d.Reason(c.Cause))
		default:
			t.Fatal(c.Act)
		}
		if err != nil {
			// A refused command must leave the company of before as it was.
			if kept, e := company.Snapshot(scope); e != nil || string(kept.State) != c.State || kept.Revision != c.Revision {
				t.Errorf("%+v: the refusal changed the company", c)
			}
			var setup *d.SetupError
			if errors.As(err, &setup) {
				names := []string{"setup"}
				for _, one := range setup.Missing() {
					names = append(names, string(one))
				}
				return out{Refusal: strings.Join(names, " ")}
			}
			for _, known := range refusals {
				if errors.Is(err, known.err) {
					return out{Refusal: known.name}
				}
			}
			t.Fatalf("%+v: %v", c, err)
		}
		value, err := next.Snapshot(scope)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := d.Rehydrate(scope, value); err != nil {
			t.Errorf("%+v: the change left a company that cannot be stored: %v", c, err)
		}
		return out{State: string(value.State), Held: string(value.SuspensionReason), Revision: value.Revision}
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp0Organization.lean: times are seconds.
func TestLeanEmp0SuspensionIntake(t *testing.T) {
	type period struct {
		Start int64
		Stop  *int64
	}
	type in struct {
		State              string
		Periods            []period
		Declared, Received int64
		Opened             *int64
	}
	at := func(seconds *int64) time.Time {
		if seconds == nil {
			return time.Time{}
		}
		return time.Unix(*seconds, 0).UTC()
	}
	leancontract.Replay(t, "emp0/suspension-intake", func(c in) string {
		var periods []d.SuspensionPeriod
		for _, p := range c.Periods {
			periods = append(periods, d.SuspensionPeriod{StartedAt: at(&p.Start), EndedAt: at(p.Stop)})
		}
		got, err := d.AssessSuspension(d.State(c.State), periods,
			d.SuspensionIntakeFacts{DeclaredAt: at(&c.Declared), ReceivedAt: at(&c.Received), ServerOpenedAt: at(c.Opened)})
		switch {
		case errors.Is(err, d.ErrInvalid):
			return "invalid"
		case errors.Is(err, d.ErrConditions):
			return "conditions"
		case err != nil:
			t.Fatal(err)
		}
		switch got.Disposition {
		case d.SuspensionRefuse:
			return "REFUSE " + got.Code
		case d.SuspensionReview:
			if got.Code != "ORG_SUSPENDED_GRACE" {
				t.Errorf("%+v: a look without its code: %q", c, got.Code)
			}
		case d.SuspensionAllow:
			if got.Code != "" {
				t.Errorf("%+v: a pass with a code: %q", c, got.Code)
			}
		}
		return string(got.Disposition)
	})
}

const (
	leanPart    = "7b0e2a54-0000-4000-8000-000000000011"
	leanMember  = "7b0e2a54-0000-4000-8000-000000000012"
	leanAccount = "7b0e2a54-0000-4000-8000-000000000013"
	leanCommand = "7b0e2a54-0000-4000-8000-000000000014"
)

// leanRefusal gives the name that the models use for a refusal.
func leanRefusal(t *testing.T, err error) string {
	t.Helper()
	for _, known := range []struct {
		err  error
		name string
	}{{d.ErrScope, "scope"}, {d.ErrConflict, "conflict"}, {d.ErrRevision, "revision"}, {d.ErrLastUnit, "last-unit"},
		{d.ErrStructureInUse, "in-use"}, {d.ErrInvalidCNPJ, "cnpj"}, {d.ErrInvalidCPF, "cpf"},
		{d.ErrTransition, "transition"}, {d.ErrConditions, "conditions"}, {d.ErrInvalid, "invalid"}} {
		if errors.Is(err, known.err) {
			return known.name
		}
	}
	t.Fatalf("a refusal without a name: %v", err)
	return ""
}

// The model is contracts/lean/Abastevo/Rules/Emp0Structure.lean.
func TestLeanEmp0Structure(t *testing.T) {
	scope, other := leanScope(t, leanOrg), leanScope(t, leanOther)
	type in struct {
		Kind, Act                                                         string
		Active, Own, OfCompany, Employed                                  bool
		Revision, Expected, Units, Assets, Employees, Budgets, Operations int64
	}
	type out struct {
		Refusal  string
		Active   bool
		Revision int64
	}
	state := func(active bool) string {
		if active {
			return "ACTIVE"
		}
		return "ARCHIVED"
	}
	leancontract.Replay(t, "emp0/structure", func(c in) out {
		used := scope
		if !c.Own {
			used = other
		}
		usage := d.StructureUsage{Assets: c.Assets, Employees: c.Employees, Budgets: c.Budgets, Operations: c.Operations}
		answer := func(next string, revision int64, err error) out {
			if err != nil {
				return out{Refusal: leanRefusal(t, err)}
			}
			return out{Active: next == "ACTIVE", Revision: revision}
		}
		switch c.Kind {
		case "UNIT":
			profile := d.UnitProfile{Name: "Base", Code: "B1", TimeZone: "America/Cuiaba"}
			part, err := d.RehydrateUnit(scope, d.UnitSnapshot{OrgID: scope.OrgID(), ID: leanPart, UnitProfile: profile,
				State: d.UnitState(state(c.Active)), Revision: c.Revision})
			if err != nil {
				t.Fatal(err)
			}
			var next d.Unit
			switch c.Act {
			case "archive":
				next, err = part.Archive(used, c.Expected, d.UnitArchiveFacts{ActiveUnits: c.Units, Usage: usage})
			case "restore":
				next, err = part.Restore(used, c.Expected)
			case "change":
				next, err = part.Change(used, c.Expected, profile, "America/Cuiaba")
			default:
				t.Fatal(c.Act)
			}
			if err != nil {
				return answer("", 0, err)
			}
			v, err := next.Snapshot(scope)
			if v.ID != leanPart || v.OrgID != scope.OrgID() {
				t.Errorf("%+v: the unit lost its identity", c)
			}
			return answer(string(v.State), v.Revision, err)
		case "COST_CENTRE":
			profile := d.CostCentreProfile{Name: "Base", Code: "B1"}
			part, err := d.RehydrateCostCentre(scope, d.CostCentreSnapshot{OrgID: scope.OrgID(), ID: leanPart,
				CostCentreProfile: profile, State: d.CostCentreState(state(c.Active)), Revision: c.Revision})
			if err != nil {
				t.Fatal(err)
			}
			var next d.CostCentre
			switch c.Act {
			case "archive":
				next, err = part.Archive(used, c.Expected, usage)
			case "restore":
				next, err = part.Restore(used, c.Expected)
			case "change":
				next, err = part.Change(used, c.Expected, profile)
			default:
				t.Fatal(c.Act)
			}
			if err != nil {
				return answer("", 0, err)
			}
			v, err := next.Snapshot(scope)
			if v.ID != leanPart || v.OrgID != scope.OrgID() {
				t.Errorf("%+v: the cost centre lost its identity", c)
			}
			return answer(string(v.State), v.Revision, err)
		case "TEAM":
			profile := d.TeamProfile{Name: "Turno A"}
			part, err := d.RehydrateTeam(scope, d.TeamSnapshot{OrgID: scope.OrgID(), ID: leanPart, TeamProfile: profile,
				State: d.TeamState(state(c.Active)), Revision: c.Revision})
			if err != nil {
				t.Fatal(err)
			}
			employee := d.TeamEmployee{OrgID: scope.OrgID(), ID: leanMember, Active: c.Employed}
			if !c.OfCompany {
				employee.OrgID = other.OrgID()
			}
			var next d.Team
			switch c.Act {
			case "archive":
				next, err = part.Archive(used, c.Expected, usage)
			case "restore":
				next, err = part.Restore(used, c.Expected)
			case "change":
				next, err = part.Change(used, c.Expected, profile)
			case "add":
				next, err = part.MemberChange(used, c.Expected, employee, true)
			case "remove":
				next, err = part.MemberChange(used, c.Expected, employee, false)
			default:
				t.Fatal(c.Act)
			}
			if err != nil {
				return answer("", 0, err)
			}
			v, err := next.Snapshot(scope)
			if v.ID != leanPart || v.OrgID != scope.OrgID() {
				t.Errorf("%+v: the team lost its identity", c)
			}
			return answer(string(v.State), v.Revision, err)
		}
		t.Fatal(c.Kind)
		return out{}
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp0Structure.lean: times are seconds.
func TestLeanEmp0TeamLink(t *testing.T) {
	scope := leanScope(t, leanOrg)
	type in struct {
		Start, At  int64
		Stop       *int64
		Why, Leave string
	}
	type out struct {
		Refusal string
		Start   int64
		Stop    *int64
		Why     string
	}
	leancontract.Replay(t, "emp0/team-link", func(c in) out {
		held := d.TeamLinkSnapshot{OrgID: scope.OrgID(), ID: leanPart, TeamID: leanCommand, EmployeeID: leanMember,
			StartedAt: time.Unix(c.Start, 0).UTC(), EndReason: d.TeamLinkEndReason(c.Why)}
		if c.Stop != nil {
			held.EndedAt = time.Unix(*c.Stop, 0).UTC()
		}
		link, err := d.RehydrateTeamLink(scope, held)
		if err != nil {
			t.Fatal(err)
		}
		next, err := link.End(scope, time.Unix(c.At, 0), d.TeamLinkEndReason(c.Leave))
		if err != nil {
			return out{Refusal: leanRefusal(t, err)}
		}
		v, err := next.Snapshot(scope)
		if err != nil {
			t.Fatal(err)
		}
		stop := v.EndedAt.Unix()
		return out{Start: v.StartedAt.Unix(), Stop: &stop, Why: string(v.EndReason)}
	})
}

// leanCNPJ gives the made-up number of a case, "company 1/2": the letters say that no such company exists.
func leanCNPJ(t *testing.T, typed string) string {
	t.Helper()
	name, found := strings.CutPrefix(typed, "company ")
	if !found {
		return map[string]string{"person": leanCPF, "wrong": "EXEMPL01000199", "": ""}[typed]
	}
	root, order, _ := strings.Cut(name, "/")
	base := "EXEMPL0" + root + "000" + order
	for last := range 100 {
		number := fmt.Sprintf("%s%02d", base, last)
		if _, err := kernel.ParseCNPJ(number); err == nil {
			return number
		}
	}
	t.Fatal("no check digits for ", base)
	return ""
}

// leanCPF is the smallest number with valid check digits; no person is meant.
const leanCPF = "00000000191"

// The model is contracts/lean/Abastevo/Rules/Emp0Party.lean.
func TestLeanEmp0CPF(t *testing.T) {
	type in struct{ Raw string }
	type out struct{ Stored, Masked string }
	leancontract.Replay(t, "emp0/cpf", func(c in) out {
		value, err := d.ParseCPF(c.Raw)
		if err != nil {
			return out{}
		}
		return out{Stored: value.ForStorage(), Masked: value.Masked()}
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp0Party.lean.
func TestLeanEmp0Declaration(t *testing.T) {
	type in struct {
		Kind, Number, Establishment, Role string
		Purpose                           bool
	}
	type out struct{ Refusal, Place, Role string }
	scope := leanScope(t, leanOrg)
	leancontract.Replay(t, "emp0/declaration", func(c in) out {
		input := d.LegalDeclarationInput{Kind: d.LegalKind(c.Kind), LegalName: "Empresa Exemplo",
			Identifier:    leanCNPJ(t, c.Number),
			Establishment: d.EstablishmentInput{CNPJ: leanCNPJ(t, c.Establishment), Role: d.EstablishmentRole(c.Role)}}
		if c.Purpose {
			input.Purpose = d.VerificationAndAgreements
		}
		declared, err := d.NewLegalDeclaration(leanCommand, input)
		if err != nil {
			return out{Refusal: leanRefusal(t, err)}
		}
		place := ""
		if input.Kind == d.Company {
			place = leanPart
		}
		party, establishment, err := declared.Create(scope, leanMember, place)
		if err != nil {
			t.Fatalf("%+v: %v", c, err)
		}
		// A new declaration is only declared: nothing here says that anybody verified it.
		if v, err := party.Snapshot(scope); err != nil || v.State != d.LegalDeclared || v.VerificationHistory ||
			v.Revision != 1 {
			t.Errorf("%+v: a new party is %+v: %v", c, v.State, err)
		}
		if place == "" {
			return out{}
		}
		v, err := establishment.Snapshot(scope)
		if err != nil {
			t.Fatal(err)
		}
		stored := out{Role: string(v.Role), Place: v.CNPJ}
		for _, known := range []string{"company 1/1", "company 1/2", "company 2/1"} {
			if leanCNPJ(t, known) == v.CNPJ {
				stored.Place = known
			}
		}
		return stored
	})
}

func leanParty(t *testing.T, scope kernel.OrgScope, kind, state string, revision int64, history bool) d.LegalEntity {
	t.Helper()
	held := d.LegalEntitySnapshot{OrgID: scope.OrgID(), ID: leanMember, Kind: d.LegalKind(kind),
		LegalName:  "Empresa Exemplo",
		Identifier: "EXEMPL01", State: d.LegalState(state), Revision: revision, VerificationHistory: history}
	if held.Kind == d.NaturalPerson {
		held.Identifier, held.Purpose = leanCPF, d.VerificationAndAgreements
	}
	party, err := d.RehydrateLegalEntity(scope, held)
	if err != nil {
		t.Fatal(err)
	}
	return party
}

// The model is contracts/lean/Abastevo/Rules/Emp0Party.lean.
func TestLeanEmp0Establishment(t *testing.T) {
	scope := leanScope(t, leanOrg)
	type in struct{ Kind, State, Place, Role string }
	type out struct{ Refusal, Role string }
	leancontract.Replay(t, "emp0/establishment", func(c in) out {
		added, err := d.NewEstablishment(scope, leanPart, leanParty(t, scope, c.Kind, c.State, 4, false),
			d.EstablishmentInput{CNPJ: leanCNPJ(t, c.Place), Role: d.EstablishmentRole(c.Role)})
		if err != nil {
			return out{Refusal: leanRefusal(t, err)}
		}
		v, err := added.Snapshot(scope)
		if err != nil || v.EntityID != leanMember || v.CNPJ != leanCNPJ(t, c.Place) {
			t.Errorf("%+v: stored as %v of %s: %v", c, v.Role, v.EntityID, err)
		}
		return out{Role: string(v.Role)}
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp0Party.lean.
func TestLeanEmp0Withdraw(t *testing.T) {
	scope, other := leanScope(t, leanOrg), leanScope(t, leanOther)
	type in struct {
		State                          string
		Revision, Expected, References int64
		History, Own, Verified         bool
	}
	type out struct {
		Refusal, State string
		Removed        bool
		Revision       int64
	}
	leancontract.Replay(t, "emp0/withdraw", func(c in) out {
		used := scope
		if !c.Own {
			used = other
		}
		done, err := leanParty(t, scope, "COMPANY", c.State, c.Revision, c.History).Withdraw(used, c.Expected,
			d.LegalReferences{Current: c.References, VerificationHistory: c.Verified})
		if err != nil {
			return out{Refusal: leanRefusal(t, err)}
		}
		if done.Remove {
			return out{Removed: true}
		}
		v, err := done.Entity.Snapshot(scope)
		if err != nil || v.Identifier != "EXEMPL01" || v.VerificationHistory != c.History {
			t.Errorf("%+v: the withdrawal changed more than the state: %v", c, err)
		}
		return out{State: string(v.State), Revision: v.Revision}
	})
}

type leanSettings struct {
	Levels, ClosureDays, IntakeDays, DelegationDays, InvitationDays, ActivationHours int
	SkewSeconds                                                                      int64
	Slots                                                                            []*int
}

// leanPerson gives the member behind the number of a case.
func leanPerson(n int) string { return fmt.Sprintf("7b0e2a54-0000-4000-8000-0000000001%02d", n) }

func (c leanSettings) values() d.SettingsValues {
	slot := func(at int) string {
		if at < len(c.Slots) && c.Slots[at] != nil {
			return leanPerson(*c.Slots[at])
		}
		return ""
	}
	pair := func(at int) d.ResponsibilityPair {
		return d.ResponsibilityPair{PrimaryID: slot(at), SubstituteID: slot(at + 1)}
	}
	return d.SettingsValues{TimeZone: "America/Cuiaba", ConsumptionDisplay: d.ConsumptionKMPerL,
		ReviewRequired:        d.ReviewRequired{Trips: true, Fuelings: true, Expenses: true},
		ApprovalLevelsDefault: c.Levels, ClosurePeriodDays: c.ClosureDays,
		Policies: d.SourcePolicies{IntakeWindowDays: c.IntakeDays, ClockSkewLimitSeconds: c.SkewSeconds,
			DelegationMaximumDays: c.DelegationDays, InvitationValidityDays: c.InvitationDays,
			ActivationValidityHours: c.ActivationHours},
		Responsibilities: d.Responsibilities{ReviewFallback: pair(0), PlatformNotices: pair(2),
			DataProtection: pair(4), Billing: pair(6)}}
}

func leanSlots(v d.Responsibilities) []*int {
	var slots []*int
	for _, pair := range []d.ResponsibilityPair{v.ReviewFallback, v.PlatformNotices, v.DataProtection, v.Billing} {
		for _, id := range []string{pair.PrimaryID, pair.SubstituteID} {
			var slot *int
			for n := range 10 {
				if id == leanPerson(n) {
					slot = &n
				}
			}
			slots = append(slots, slot)
		}
	}
	return slots
}

// The model is contracts/lean/Abastevo/Rules/Emp0Settings.lean.
func TestLeanEmp0SettingsValues(t *testing.T) {
	leancontract.Replay(t, "emp0/settings-values", func(c leanSettings) string {
		err := c.values().Validate()
		if err != nil && d.SettingsField(err) == "" {
			t.Errorf("%+v: a refusal that names no field: %v", c, err)
		}
		return d.SettingsField(err)
	})
}

type leanVersion struct {
	Refusal         string
	Revision, Since int64
	Count           int
	Slots           []*int
}

func leanVersionOf(t *testing.T, scope kernel.OrgScope, s d.Settings, count int) leanVersion {
	t.Helper()
	v, err := s.Snapshot(scope)
	if err != nil {
		t.Fatal(err)
	}
	return leanVersion{Revision: v.Revision, Since: v.EffectiveAt.Unix(), Count: count,
		Slots: leanSlots(v.Values.Responsibilities)}
}

func leanStored(t *testing.T, scope kernel.OrgScope, revision, since int64, values d.SettingsValues) d.Settings {
	t.Helper()
	stored, err := d.RehydrateSettings(scope, d.SettingsSnapshot{OrgID: scope.OrgID(), Revision: revision,
		EffectiveAt: time.Unix(since, 0).UTC(), Values: values, Source: d.SettingsCommand,
		Author: d.SettingsAuthor{AccountID: leanAccount,
			MembershipID: leanMember}, Reason: "Regra nova", OperationID: leanCommand})
	if err != nil {
		t.Fatal(err)
	}
	return stored
}

var leanPlain = leanSettings{Levels: 1, ClosureDays: 30, IntakeDays: 15, SkewSeconds: 300, DelegationDays: 90,
	InvitationDays: 7, ActivationHours: 48}

// The model is contracts/lean/Abastevo/Rules/Emp0Settings.lean: times are seconds.
func TestLeanEmp0SettingsChange(t *testing.T) {
	scope, other := leanScope(t, leanOrg), leanScope(t, leanOther)
	type in struct {
		leanSettings
		Revision, Since, Expected, At int64
		Own, Reason                   bool
	}
	leancontract.Replay(t, "emp0/settings-change", func(c in) leanVersion {
		used, reason := scope, "Regra nova"
		if !c.Own {
			used = other
		}
		if !c.Reason {
			reason = "  "
		}
		before := leanStored(t, scope, c.Revision, c.Since, leanPlain.values())
		next, err := before.Change(used, c.Expected, c.values(), d.SettingsAuthor{AccountID: leanAccount,
			MembershipID: leanMember},
			reason, leanCommand, time.Unix(c.At, 0))
		// The version of before is what it was, also after a change that was accepted.
		if kept := leanVersionOf(t, scope, before, 0); kept.Revision != c.Revision || kept.Since != c.Since {
			t.Errorf("%+v: the older version changed", c)
		}
		if err != nil {
			return leanVersion{Refusal: leanRefusal(t, err), Slots: make([]*int, 8)}
		}
		return leanVersionOf(t, scope, next, 0)
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp0Settings.lean: times are seconds.
func TestLeanEmp0SettingsLeave(t *testing.T) {
	scope, other := leanScope(t, leanOrg), leanScope(t, leanOther)
	type in struct {
		Revision, Since, MemberRevision, At int64
		Who                                 int
		Own                                 bool
		Slots                               []*int
	}
	leancontract.Replay(t, "emp0/settings-leave", func(c in) leanVersion {
		used, values := scope, leanPlain
		if !c.Own {
			used = other
		}
		values.Slots = c.Slots
		next, count, err := leanStored(t, scope, c.Revision, c.Since, values.values()).ClearMember(used,
			leanPerson(c.Who), c.MemberRevision, time.Unix(c.At, 0))
		if err != nil {
			return leanVersion{Refusal: leanRefusal(t, err), Slots: make([]*int, 8)}
		}
		return leanVersionOf(t, scope, next, count)
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp0Settings.lean.
func TestLeanEmp0TransferProposal(t *testing.T) {
	type in struct{ SameMember, Active, Employed, Managed, Owner bool }
	names := map[error]string{nil: "", d.ErrSelfTransferForbidden: "self", d.ErrTargetNotActive: "not-active",
		d.ErrTargetEmployeeNotActive: "employee-not-active", d.ErrOwnerRequiresPersonalAccount: "managed",
		d.ErrTargetAlreadyOwner: "already-owner"}
	leancontract.Replay(t, "emp0/transfer-proposal", func(c in) string {
		target := leanMember
		if c.SameMember {
			target = leanPart
		}
		name, known := names[d.ValidateTransferProposal(leanPart, target, c.Owner, c.Managed, c.Active, c.Employed)]
		if !known {
			t.Fatalf("%+v: a refusal without a name", c)
		}
		return name
	})
}

// The model is contracts/lean/Abastevo/Rules/Emp0Settings.lean: times are seconds.
func TestLeanEmp0Transfer(t *testing.T) {
	scope := leanScope(t, leanOrg)
	type in struct {
		State                         string
		Created, Expires, Now         int64
		Accepted, Cancelled, Declined *int64
	}
	type out struct{ Valid, Open bool }
	at := func(seconds *int64) *time.Time {
		if seconds == nil {
			return nil
		}
		value := time.Unix(*seconds, 0).UTC()
		return &value
	}
	leancontract.Replay(t, "emp0/transfer", func(c in) out {
		transfer := d.OwnershipTransfer{TransferID: leanCommand, OrgID: leanOrg, InitiatorMembershipID: leanPart,
			TargetMembershipID: leanMember,
			State:              d.OwnershipTransferState(c.State), CreatedAt: time.Unix(c.Created,
				0).UTC(), ExpiresAt: time.Unix(c.Expires, 0).UTC(),
			AcceptedAt: at(c.Accepted), CancelledAt: at(c.Cancelled), DeclinedAt: at(c.Declined), OperationID: leanAccount}
		return out{Valid: transfer.Validate(scope) == nil, Open: transfer.IsPendingAt(time.Unix(c.Now, 0))}
	})
}

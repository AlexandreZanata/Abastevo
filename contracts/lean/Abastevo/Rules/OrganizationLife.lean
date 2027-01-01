import Abastevo.Rules.AccessGate
import Abastevo.Rules.Emp0Organization
import Abastevo.Rules.Emp0Settings

/-! The life of a company, its settings and its owner (`docs/enterprise/modules/organizations.md`).

The states, the late work, the settings and the transfer are the models of `Emp0Organization` and `Emp0Settings`, and
a request is the one of `AccessGate`; their cases are replayed there. What each command asks for and what a new company
starts with are modelled here. -/

namespace Abastevo.OrganizationLife

open Lean AccessGate

/-! ### What each command asks for (BR-ORG-030 and 033) -/

/-- The commands about the company and its people, its exports and its plan. -/
inductive Command
  | readEmployees | reviewEmployees | writeEmployees | readMerge | merge | rehire
  | readInvitation | issueInvitation | resendInvitation | revokeInvitation
  | readAccess | suspendAccess | reactivateAccess | readHandover | endAccess
  | readDevices | revokeDevice
  | readSettings | listResponsible | writeSettings | readStructure | writeStructure | readLegal | writeLegal
  | readTransfer | proposeTransfer | acceptTransfer | stopTransfer
  | readLifecycle | moveLifecycle
  /-- A legal hold, or a request of a person about their data; `openGovernance` is the route that both share with the
  grants between companies. -/
  | protect | openGovernance
  | readGrants | manageGrants | requestExport | readExport | readPlan | chooseVehicles
  deriving DecidableEq, Repr

namespace Command
def all : List Command := [readEmployees, reviewEmployees, writeEmployees, readMerge, merge, rehire, readInvitation,
  issueInvitation, resendInvitation, revokeInvitation, readAccess, suspendAccess, reactivateAccess, readHandover,
  endAccess, readDevices, revokeDevice, readSettings, listResponsible, writeSettings, readStructure, writeStructure,
  readLegal, writeLegal, readTransfer, proposeTransfer, acceptTransfer, stopTransfer, readLifecycle, moveLifecycle,
  protect, openGovernance, readGrants, manageGrants, requestExport, readExport, readPlan, chooseVehicles]

def code : Command → String
  | readEmployees => "EMPLOYEE_READ" | reviewEmployees => "EMPLOYEE_REVIEW" | writeEmployees => "EMPLOYEE_WRITE"
  | readMerge => "MERGE_READ" | merge => "MERGE" | rehire => "REHIRE" | readInvitation => "INVITATION_READ"
  | issueInvitation => "INVITATION_ISSUE" | resendInvitation => "INVITATION_RESEND"
  | revokeInvitation => "INVITATION_REVOKE" | readAccess => "ACCESS_READ" | suspendAccess => "ACCESS_SUSPEND"
  | reactivateAccess => "ACCESS_REACTIVATE" | readHandover => "HANDOVER_READ" | endAccess => "ACCESS_END"
  | readDevices => "DEVICE_READ" | revokeDevice => "DEVICE_REVOKE" | readSettings => "SETTINGS_READ"
  | listResponsible => "SETTINGS_MEMBERS" | writeSettings => "SETTINGS_WRITE" | readStructure => "STRUCTURE_READ"
  | writeStructure => "STRUCTURE_WRITE" | readLegal => "LEGAL_READ" | writeLegal => "LEGAL_WRITE"
  | readTransfer => "TRANSFER_READ" | proposeTransfer => "TRANSFER_PROPOSE" | acceptTransfer => "TRANSFER_ACCEPT"
  | stopTransfer => "TRANSFER_STOP" | readLifecycle => "LIFECYCLE_READ" | moveLifecycle => "LIFECYCLE_MOVE"
  | protect => "PROTECT" | openGovernance => "GOVERNANCE_ROUTE" | readGrants => "GRANTS_READ"
  | manageGrants => "GRANTS_WRITE" | requestExport => "EXPORT_REQUEST" | readExport => "EXPORT_READ"
  | readPlan => "PLAN_READ" | chooseVehicles => "PLAN_VEHICLES"

/-- The effect in the policy of each command, and the right that it needs. -/
def effect : Command → Effect
  | writeEmployees | merge | rehire | issueInvitation | resendInvitation | reactivateAccess | writeSettings
  | writeStructure | writeLegal | proposeTransfer | acceptTransfer | manageGrants | chooseVehicles =>
    .configurationWrite
  | revokeInvitation | suspendAccess | endAccess | revokeDevice | stopTransfer | moveLifecycle | protect
  | openGovernance => .reduceAccess
  | requestExport => .retainedExport
  | _ => .read

def right : Command → String
  | readEmployees => "idn.employee.read"
  | reviewEmployees | writeEmployees | readMerge | merge => "idn.employee.manage"
  | readInvitation | issueInvitation | resendInvitation | revokeInvitation => "idn.invitation.manage"
  | rehire | readAccess | suspendAccess | reactivateAccess | readHandover | endAccess => "idn.membership.manage"
  | readDevices | revokeDevice => "idn.credential.manage"
  | readSettings => "org.settings.read"
  | listResponsible | writeSettings | protect => "org.settings.manage"
  | readStructure | writeStructure => "org.structure.manage"
  | readLegal | writeLegal => "org.legal_entity.manage"
  | proposeTransfer => "org.ownership.transfer"
  | readTransfer | acceptTransfer | stopTransfer => "org.ownership.respond"
  | readLifecycle | moveLifecycle => "org.lifecycle.manage"
  | openGovernance | readGrants | manageGrants => "org.group.manage"
  | requestExport | readExport => "rpt.export.run"
  | readPlan => "subs.plan.read"
  | chooseVehicles => "subs.plan.manage"

/-- The commands that bring somebody in, give something back or change a record. -/
def writes : Command → Bool
  | writeEmployees | merge | rehire | issueInvitation | resendInvitation | reactivateAccess | writeSettings
  | writeStructure | writeLegal | proposeTransfer | acceptTransfer | manageGrants | chooseVehicles => true
  | _ => false
end Command

/-- Taking an access away, holding a record and answering a person about their data work in a suspended and in an
archived company as in one in use, and so does reading the plan. BR-ORG-032 also names putting the plan in order: the
one command about the plan, the choice of the vehicles that stay, is new configuration and is refused there, so this
carries no rule. -/
theorem less_access_is_always_possible (q : Request) (c : Command)
    (kind : c = .suspendAccess ∨ c = .endAccess ∨ c = .revokeDevice ∨ c = .revokeInvitation ∨ c = .stopTransfer ∨
      c = .protect ∨ c = .openGovernance ∨ c = .readPlan)
    (company : Company) (in_ : company = .suspended ∨ company = .archived) :
    gate { q with company, effect := c.effect } = gate { q with company := .active, effect := c.effect } := by
  rcases kind with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> rcases in_ with rfl | rfl <;> rfl

/-- In a suspended company no command brings anybody in or changes a record, whoever asks; every other one, the export
of what the company has included, answers exactly as in a company in use. -/
@[rule "BR-ORG-030"]
theorem a_suspended_company_is_read_and_exported (q : Request) (c : Command) :
    (c.writes = true → gate { q with company := .suspended, effect := c.effect } ≠ .allowed) ∧
      (c.writes = false → gate { q with company := .suspended, effect := c.effect }
        = gate { q with company := .active, effect := c.effect }) := by
  refine ⟨fun kind => ?_, fun kind => ?_⟩
  · have work : c.effect = .configurationWrite := by cases c <;> first | rfl | cases kind
    exact (a_suspended_company_takes_no_new_work q c.effect (.inr work)).1
  · cases c <;> first | rfl | cases kind

/-- In an archived company no command brings anybody in or changes a record, whoever asks. Reading, exporting and the
way back answer exactly as in a company in use. -/
@[rule "BR-ORG-033"]
theorem an_archived_company_is_only_read (q : Request) :
    (∀ c : Command, c.writes = true → gate { q with company := .archived, effect := c.effect } ≠ .allowed) ∧
      gate { q with company := .archived, effect := .operationalWrite } ≠ .allowed ∧
      (∀ c : Command, c.writes = false → gate { q with company := .archived, effect := c.effect }
        = gate { q with company := .active, effect := c.effect }) ∧
      ∀ e : Effect, e = .read ∨ e = .retainedExport ∨ e = .restore →
        gate { q with company := .archived, effect := e } = gate { q with company := .active, effect := e } := by
  refine ⟨fun c kind yes => ?_, fun yes => ?_, fun c kind => ?_, fun e kind => ?_⟩
  · have := ((allowed_exactly_when_the_four_conditions_hold _).mp yes).2.2.2.1.1
    cases c <;> simp_all [Command.writes, Command.effect, companyGate]
  · have := ((allowed_exactly_when_the_four_conditions_hold _).mp yes).2.2.2.1.1
    simp [companyGate] at this
  · cases c <;> first | rfl | cases kind
  · rcases kind with rfl | rfl | rfl <;> rfl

/-! ### From the first day to the last one (BR-ORG-027, 031 and 037) -/

/-- A company opens for work only with its name, its zone, a unit, an owner and the terms; until then the commands
that prepare it are answered as usual and the work of the field is refused. -/
@[rule "BR-ORG-027"]
theorem work_starts_only_after_the_whole_list (c : Emp0Organization.Company) (f : Emp0Organization.Facts)
    (setup : c.state = .setup) (q : Request) :
    ((∃ cause, Emp0Organization.edge c .active f = .ok cause) ↔
      c.named = true ∧ c.zoned = true ∧ 0 < f.units ∧ 0 < f.owners ∧ f.terms = true) ∧
      gate { q with company := .pendingSetup, effect := .configurationWrite }
        = gate { q with company := .active, effect := .configurationWrite } ∧
      gate { q with company := .pendingSetup, effect := .operationalWrite } ≠ .allowed := by
  refine ⟨Emp0Organization.a_company_opens_only_when_complete c f setup, rfl, fun yes => ?_⟩
  have := ((allowed_exactly_when_the_four_conditions_hold _).mp yes).2.2.2.1.1
  simp [companyGate] at this

/-- Whatever is done with a company, while it is suspended a cause is written, and only the same cause is resolved.
A company in use has none. BR-ORG-029 also asks for a notice to the owners, which nothing delivers, so this carries no
rule. -/
theorem a_suspended_company_always_has_its_cause (commands : List (Bool × Nat × Emp0Organization.Act))
    (c : Emp0Organization.Company) (h : c.sound) :
    let last := commands.foldl Emp0Organization.store c
    (last.state = .suspended → ∃ cause, last.cause = some cause) ∧ (last.state = .active → last.cause = none) ∧
      ∀ next own expected cause, Emp0Organization.step last own expected (.resolve cause) = .ok next →
        last.cause = cause ∧ next.cause = none := by
  have sound := Emp0Organization.every_change_leaves_a_sound_company commands c h
  refine ⟨fun s => Option.isSome_iff_exists.mp (sound.1 s), fun s => sound.2.1 (Or.inr s), ?_⟩
  intro next own expected cause ok
  have := Emp0Organization.the_same_cause_is_resolved_and_an_archive_stays _ next own expected cause ok
  exact ⟨this.1, this.2.1⟩

/-- Work that the server knew before the suspension, or that was declared before it and arrived in the seven days, is
looked at by a person: it is never refused and never enters by itself. -/
@[rule "BR-ORG-031"]
theorem work_from_before_a_suspension_waits_for_a_look (start : Nat) (w : Emp0Organization.Work)
    (arrived : start ≤ w.received) (known : ∀ opened, w.opened = some opened → opened ≤ w.received)
    (before : (∃ opened, w.opened = some opened ∧ opened < start) ∨
      (w.declared < start ∧ w.received ≤ start + 7 * 86400)) :
    Emp0Organization.assess .suspended [⟨start, none⟩] w = .review := by
  have later : Emp0Organization.openedLater w = false := by
    unfold Emp0Organization.openedLater
    cases o : w.opened with
    | none => rfl
    | some opened => have := known opened o; simp only [decide_eq_false_iff_not]; omega
  have look : Emp0Organization.reviewable w ⟨start, none⟩ = true := by
    unfold Emp0Organization.reviewable Emp0Organization.grace
    rcases before with ⟨opened, o, early⟩ | ⟨early, inside⟩
    · simp [o, early]
    · simp only [Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]
      exact Or.inl (Or.inr ⟨early, by omega⟩)
  simp [Emp0Organization.assess, later, Emp0Organization.ordered, arrived, Emp0Organization.running,
    Emp0Organization.judge, Emp0Organization.over, look]

/-- Closed is the end: no later command opens or changes the company, and every request of everybody hears that there
is nothing there. -/
@[rule "BR-ORG-037"]
theorem closed_is_the_end (commands : List (Bool × Nat × Emp0Organization.Act)) (c : Emp0Organization.Company)
    (h : c.state = .closed) (q : Request) (signedIn : q.signedIn = true) (member : membershipGate q = .allowed) :
    commands.foldl Emp0Organization.store c = c ∧ gate { q with company := .closed } = .notFound := by
  refine ⟨Emp0Organization.a_closed_company_stays_as_it_is commands c h, ?_⟩
  have member : membershipGate { q with company := .closed } = .allowed := member
  unfold gate
  rw [member]
  simp [signedIn, companyGate, Answer.then_]

/-! ### The owner (BR-ORG-034) -/

/-- The record of a transfer: the model of `Emp0Settings` and whether it names the same member twice. -/
structure Handover where
  sameMember : Bool := false
  transfer : Emp0Settings.Transfer := {}
  deriving DecidableEq, Repr

/-- `OwnershipTransfer.Validate`; the server applies it to every record that it reads or writes. -/
def Handover.valid (h : Handover) : Bool := !h.sameMember && h.transfer.valid

/-- `accept` at an instant: the record of the answer, when the proposal still waits for one. -/
def Handover.accept (h : Handover) (now : Nat) : Option Handover :=
  if h.transfer.open_ now then some { h with transfer := { h.transfer with state := .accepted, accepted := some now } }
  else none

/-- The company passes only to another member, only by an answer inside the seven days, and only once: what an answer
leaves is a valid record of two people that no later answer changes. -/
@[rule "BR-ORG-034"]
theorem a_company_passes_only_by_an_answer_in_time (h next : Handover) (now : Nat) (valid : h.valid = true)
    (after : h.transfer.created ≤ now) (answer : h.accept now = some next) :
    next.sameMember = false ∧ next.valid = true ∧ now < h.transfer.created + 7 * 86400 ∧
      ∀ later, next.accept later = none := by
  unfold Handover.accept at answer
  split at answer
  case isFalse => cases answer
  case isTrue is =>
    simp only [Option.some.injEq] at answer
    simp only [Handover.valid, Bool.and_eq_true, Bool.not_eq_true'] at valid
    have waiting : h.transfer.state = .pending := by
      simp only [Emp0Settings.Transfer.open_, Bool.and_eq_true, beq_iff_eq] at is
      exact is.1
    have written := Emp0Settings.the_two_checks_of_an_acceptance_agree h.transfer now valid.2 waiting after
    have inside : now < h.transfer.created + 7 * 86400 := by
      apply Decidable.byContradiction
      intro late
      have := Emp0Settings.a_late_or_second_answer_changes_nothing h.transfer now valid.2 (Or.inr (by omega))
      rw [is] at this; cases this
    subst answer
    refine ⟨valid.1, by simp [Handover.valid, valid.1, written, is], inside, fun later => ?_⟩
    simp [Handover.accept, Emp0Settings.Transfer.open_]

/-! ### Settings (BR-ORG-038 and 040) -/

/-- Every accepted change is one more version with a reason and a time that is not before the last one; the older
versions stay as they were. -/
@[rule "BR-ORG-038"]
theorem every_change_is_one_more_version (v next : Emp0Settings.Version) (older : List Emp0Settings.Version)
    (c : Emp0Settings.Change) (h : Emp0Settings.change v c = .ok next) :
    next.revision = v.revision + 1 ∧ v.since ≤ next.since ∧ next.values = c.values ∧ c.reason = true ∧
      c.expected = v.revision ∧ Emp0Settings.record (v :: older) c = next :: v :: older := by
  obtain ⟨same, after, _, reason, is⟩ := Emp0Settings.change_ok h
  refine ⟨by rw [is], by rw [is]; exact after, by rw [is], reason, same, ?_⟩
  simp only [Emp0Settings.record, h]

/-- What a new company starts with. -/
structure Start where
  reviewTrips : Bool
  reviewFuelings : Bool
  reviewExpenses : Bool
  litresPer100km : Bool
  confirmInvitations : Bool
  values : Emp0Settings.Values
  deriving DecidableEq, Repr

/-- `DefaultSettingsValues`. The values are a constant, so there is nothing to prove about them (BR-ORG-040): the cases
fix each one. The person who creates the company answers for it, and nobody is named for the reviews. -/
def start (creator : Nat) : Start where
  reviewTrips := true
  reviewFuelings := true
  reviewExpenses := true
  litresPer100km := false
  confirmInvitations := false
  values := { duties := { notices := ⟨some creator, none⟩, privacy := ⟨some creator, none⟩,
                          billing := ⟨some creator, none⟩ } }

/-! ### Cases for the code -/

def commandCases : Array Json := (Command.all.map fun c => vector (Json.mkObj [("command", c.code)])
  (Json.mkObj [("effect", c.effect.code), ("right", c.right)])).toArray

def optional (value : Option Nat) : Json := match value with | none => .null | some n => toJson n

def startCases : Array Json := ([1, 2].map fun creator =>
  let s := start creator
  vector (Json.mkObj [("creator", (creator : Nat))]) (Json.mkObj [("reviewTrips", s.reviewTrips),
    ("reviewFuelings", s.reviewFuelings), ("reviewExpenses", s.reviewExpenses), ("litresPer100km", s.litresPer100km),
    ("confirmInvitations", s.confirmInvitations), ("levels", toJson s.values.levels),
    ("closureDays", toJson s.values.closureDays), ("intakeDays", toJson s.values.intakeDays),
    ("skewSeconds", toJson s.values.skewSeconds), ("delegationDays", toJson s.values.delegationDays),
    ("invitationDays", toJson s.values.invitationDays), ("activationHours", toJson s.values.activationHours),
    ("slots", Json.arr (s.values.duties.slots.map optional).toArray)])).toArray

/-- One and the same member, and each state and edge of the seven days, answered at the second `now`. -/
def transferCases : Array Json := Id.run do
  let last := 1000 + Emp0Settings.validity
  let mut out := #[]
  for sameMember in [false, true] do
    for (state, accepted) in [(Emp0Settings.State.pending, none), (.accepted, some 1000), (.expired, none)] do
      for expires in [last - 1, last, last + 1] do
        for now in [1000, last - 1, last, last + 1] do
          let h : Handover := { sameMember, transfer := { state, accepted, expires } }
          let answered := if h.valid then (h.accept now).map Handover.valid else none
          out := out.push (vector (Json.mkObj [("sameMember", sameMember), ("state", state.code), ("expires", expires),
            ("accepted", optional accepted), ("now", now)]) (Json.mkObj [("valid", h.valid),
            ("answered", match answered with | some v => toJson v | none => .null)]))
  return out

def vectors : List Vectors := [
  ⟨"organization/command-effect", ["BR-ORG-030", "BR-ORG-033"], commandCases⟩,
  ⟨"organization/settings-defaults", ["BR-ORG-040"], startCases⟩,
  ⟨"organization/transfer", ["BR-ORG-034"], transferCases⟩]

end Abastevo.OrganizationLife

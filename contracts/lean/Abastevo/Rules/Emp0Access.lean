import Abastevo.Rules.AccessGate
import Abastevo.Rules.Access

/-! Who may act in a company (`docs/enterprise/contract.md`, B-BR-EMP-01 to 03, 13, 45 to 52 and 71).
The requests, roles and records are the ones of `AccessGate`, `AccessCatalog` and `Access`. -/

namespace Abastevo.Emp0Access

open Lean AccessCatalog

/-! ### Leaving a company -/

/-- Once every role of a person has stopped, no record of the company opens again, whatever time goes by. The record
is the same one as before: only the access went away. -/
@[rule "B-BR-EMP-01" "B-BR-EMP-49"]
theorem after_the_roles_stop_nothing_opens_again (row : Row) (member stopped later : Nat) (r : Access.Record)
    (grants : List Access.Grant) (after : stopped ≤ later)
    (ended : ∀ g ∈ grants, g.member = member → g.since ≤ stopped ∧ g.live stopped = false) :
    ¬ Access.allows row member later r grants := by
  intro h
  obtain ⟨g, mem, mine, live, _⟩ := Access.allowed_only_by_a_live_assignment_of_the_person row member later r grants h
  obtain ⟨started, over⟩ := ended g mem mine
  rw [Access.a_stopped_assignment_never_works_again g stopped later started over after] at live
  exact absurd live (by decide)

/-- Every record is of one company, and only roles in that company open it. -/
@[rule "B-BR-EMP-01" "B-BR-EMP-02"]
theorem a_record_opens_only_by_a_role_in_its_company (row : Row) (member now : Nat) (r : Access.Record)
    (grants : List Access.Grant) (h : Access.allows row member now r grants) :
    ∃ g ∈ grants, g.company = r.company ∧ g.member = member ∧ g.live now = true
      ∧ (g.cell row).coverage ≠ .denied := by
  obtain ⟨home, here, _⟩ := (Access.allows_iff row member now r grants).mp h
  obtain ⟨g, mem, mine, live, right, _⟩ :=
    Access.allowed_only_by_a_live_assignment_of_the_person row member now r grants h
  exact ⟨g, mem, by rw [here g mem, home], mine, live, right⟩

/-! ### One request -/

open AccessGate in
/-- Whatever a plan says, a request is served only to a current member who holds the right on that record. -/
@[rule "B-BR-EMP-02" "B-BR-EMP-13" "B-BR-EMP-50" "B-BR-EMP-51"]
theorem only_a_current_member_with_the_right_is_served (q : Request) (h : gate q = .allowed) :
    q.signedIn = true ∧ q.membership = .active ∧ q.right = true ∧ q.target = .covered ∧ q.proof = .allowed
      ∧ q.plan = .allowed ∧ q.record = .allowed := by
  obtain ⟨a, b, c, d, e, f⟩ := (allowed_exactly_when_the_four_conditions_hold q).mp h
  exact ⟨a, b.1, c.1, c.2, e, d.2, f⟩

open AccessGate in
/-- Somebody without a membership hears the same words for every company, state, record and right. -/
@[rule "B-BR-EMP-03" "B-BR-EMP-49"]
theorem a_stranger_always_hears_not_found (q : Request) (signedIn : q.signedIn = true) (h : q.outsider) :
    gate q = .notFound := by
  unfold gate
  rcases h with h | h | h <;> simp [signedIn, membershipGate, h, Answer.then_]

open AccessGate in
/-- A member who asks for a record of another company hears what he hears for a record that does not exist. -/
@[rule "B-BR-EMP-03"]
theorem a_foreign_record_is_no_record (q : Request) :
    gate { q with target := .foreign } = gate { q with target := .missing } :=
  another_companys_record_looks_like_no_record q

open AccessGate in
/-- A company that is not in use takes no work, and a closed one answers nobody. -/
@[rule "B-BR-EMP-50"]
theorem no_work_in_a_company_that_is_not_in_use (q : Request) (h : gate q = .allowed) :
    q.company ≠ .closed ∧ (q.effect = .operationalWrite → q.company = .active)
      ∧ (q.effect = .configurationWrite → q.company = .active ∨ q.company = .pendingSetup) := by
  have ok := ((allowed_exactly_when_the_four_conditions_hold q).mp h).2.2.2.1.1
  cases c : q.company <;> cases e : q.effect <;> simp_all [companyGate]

open AccessGate in
/-- The refusals of a request come in one order: who, the company, the right, the record, the sign-in, the plan. A
missing right is said before anything about the sign-in, the plan or the rules of the record is asked. -/
@[rule "B-BR-EMP-50"]
theorem a_missing_right_is_said_first (q : Request) (proof plan record : Answer) (target : Target)
    (h : q.right = false) : gate { q with target, proof, plan, record } = gate q :=
  a_refusal_does_not_depend_on_the_record q h target proof plan record

/-! ### The catalog -/

/-- A right with no cell in the matrix, or a right that nobody registered, is given by no role at all. -/
@[rule "B-BR-EMP-45"]
theorem a_right_outside_the_matrix_is_given_by_no_role (permission : String) (member now : Nat) (r : Access.Record)
    (grants : List Access.Grant)
    (h : ∀ row ∈ table, row.permission = permission → ∀ role, (row.cell role).coverage = .denied) :
    ¬ Access.allows (Access.rowOf permission) member now r grants := by
  intro ok
  obtain ⟨g, _, _, _, right, _⟩ := Access.allowed_only_by_a_live_assignment_of_the_person _ member now r grants ok
  have nothing : ∀ role, ((Access.rowOf permission).cell role).coverage = .denied := by
    intro role
    unfold Access.rowOf
    cases found : table.find? (·.permission == permission) with
    | none => cases role <;> rfl
    | some row => exact h row (List.mem_of_find?_eq_some found) (by simpa using List.find?_some found) role
  apply right
  unfold Access.Grant.cell
  split
  · unfold Access.delegatedCell
    simp [nothing]
  · exact nothing g.role

/-- The rights that the matrix keeps without any role. -/
def unassigned : List String := ["appr.policy.manage", "auth.role.read", "budg.budget.read", "doc.document.allocate",
  "doc.document.read", "exp.category.manage", "fin.payable.read", "notif.rule.manage", "stock.reconcile"]

/-- No role, the owner included, opens anything through a right that has no cell yet. -/
@[rule "B-BR-EMP-45"]
theorem a_registered_right_without_a_cell_stays_unassigned (permission : String) (h : permission ∈ unassigned)
    (member now : Nat) (r : Access.Record) (grants : List Access.Grant) :
    ¬ Access.allows (Access.rowOf permission) member now r grants := by
  apply a_right_outside_the_matrix_is_given_by_no_role
  have checked : table.all (fun row => !unassigned.contains row.permission ||
      Role.all.all fun role => (row.cell role).coverage == .denied) = true := by decide +kernel
  intro row known same role
  have here := List.all_eq_true.mp checked row known
  simp only [Bool.or_eq_true, Bool.not_eq_true', List.contains_eq_mem, decide_eq_false_iff_not] at here
  rcases here with no | all
  · exact absurd (same ▸ h) no
  · simpa using List.all_eq_true.mp all role role.mem_all

/-- A driver reads the position and the track of the trips that he drives, and of no other one. -/
@[rule "B-BR-EMP-46"]
theorem a_driver_follows_only_his_own_trip (permission : String)
    (h : permission = "gps.track.read" ∨ permission = "gps.location.read_live") (member now : Nat)
    (r : Access.Record) (grants : List Access.Grant) (drivers : ∀ g ∈ grants, g.role = .driver)
    (ok : Access.allows (Access.rowOf permission) member now r grants) :
    r.driver = member ∧ (r.author = member ∨ r.assignee = member) := by
  obtain ⟨_, _, g, mem, opens⟩ := (Access.allows_iff _ member now r grants).mp ok
  have cell : g.cell (Access.rowOf permission) = ⟨.own, [.ownTrip]⟩
      ∨ (g.cell (Access.rowOf permission)).coverage = .denied := by
    unfold Access.Grant.cell
    rw [drivers g mem]
    rcases h with rfl | rfl
    · split
      · right; simp [Access.delegatedCell, Access.delegableRoles]
      · left; decide +kernel
    · split
      · right; simp [Access.delegatedCell, Access.delegableRoles]
      · left; decide +kernel
  unfold Access.Grant.opens at opens
  rcases cell with e | e
  · simp only [e, Bool.and_eq_true, List.all_cons, List.all_nil, Access.Need.met, Access.Record.own, bne_self_eq_false,
      Bool.false_or, Bool.or_eq_true, beq_iff_eq, Bool.and_true] at opens
    exact ⟨opens.2, opens.1.2⟩
  · simp [e] at opens

/-- An owner has no way around a cell: what the matrix gives him for his own records stays his own records. -/
@[rule "B-BR-EMP-46"]
theorem an_owner_records_a_fueling_only_in_his_own_name (member now : Nat) (r : Access.Record)
    (grants : List Access.Grant) (owners : ∀ g ∈ grants, g.role = .owner ∧ g.source = none)
    (ok : Access.allows (Access.rowOf "fuel.fueling.record") member now r grants) :
    r.author = member ∨ r.assignee = member := by
  apply Access.own_records_only _ member now r grants ok
  intro g mem
  right
  have cell : (Access.rowOf "fuel.fueling.record").cell .owner = ⟨.own, []⟩ := by decide +kernel
  simp [Access.Grant.cell, owners g mem, cell]

/-! ### The period of a role -/

/-- One assignment. Times are seconds; `until_` and `ended` are open without a value. -/
structure Tenure where
  since : Nat := 100
  until_ : Option Nat := none
  ended : Option Nat := none
  revision : Nat := 1
  deriving DecidableEq, Repr

def Tenure.live (t : Tenure) (now : Nat) : Bool :=
  decide (t.since ≤ now) && Access.before now t.until_ && Access.before now t.ended

/-- `Assignment.End`. -/
def Tenure.stop (t : Tenure) (expected at_ : Nat) : Except String Tenure :=
  if t.ended.isSome then .error "ended"
  else if expected ≠ t.revision then .error "conflict"
  else .ok { t with ended := some at_, revision := t.revision + 1 }

/-- Stopping a role gives no instant that it did not have, and nothing from the stop on. -/
@[rule "B-BR-EMP-47"]
theorem a_stopped_role_only_loses_time (t next : Tenure) (expected at_ now : Nat)
    (h : t.stop expected at_ = .ok next) :
    (next.live now = true ↔ t.live now = true ∧ now < at_) ∧ next.since = t.since ∧ next.until_ = t.until_ := by
  unfold Tenure.stop at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i open_ _
    simp only [Except.ok.injEq] at h
    have none_ : t.ended = none := by simpa using open_
    subst h
    simp [Tenure.live, Access.before, none_, and_assoc]

/-- A role that is cancelled before it starts never works for an instant. -/
@[rule "B-BR-EMP-47"]
theorem a_role_cancelled_before_it_starts_never_works (t next : Tenure) (expected at_ now : Nat)
    (h : t.stop expected at_ = .ok next) (early : at_ ≤ t.since) : next.live now = false := by
  have facts := a_stopped_role_only_loses_time t next expected at_ now h
  by_cases live : next.live now = true
  · have := facts.1.mp live
    simp only [Tenure.live, Bool.and_eq_true, decide_eq_true_eq] at this
    omega
  · simpa using live

/-- A role stops once: every later command is refused and the first end stays. -/
@[rule "B-BR-EMP-47"]
theorem the_first_end_of_a_role_stays (commands : List (Nat × Nat)) (t : Tenure) (h : t.ended.isSome = true) :
    commands.foldl (fun t c => match t.stop c.1 c.2 with | .ok next => next | .error _ => t) t = t := by
  induction commands with
  | nil => rfl
  | cons c rest ih =>
    rw [List.foldl_cons]
    simp only [Tenure.stop, h, ↓reduceIte]
    exact ih

/-- `Authorization.Prepare` and `Authorization.Complete` for somebody whose only role is this one. -/
def Tenure.ask (t : Tenure) (now : Nat) (q : AccessGate.Request) : AccessGate.Answer :=
  AccessGate.gate { q with right := t.live now }

/-- From the instant when a role stops, the next request is refused, and the refusal is the same for every record,
the ones that do not exist included. -/
@[rule "B-BR-EMP-49"]
theorem a_stopped_role_is_refused_at_the_next_request (t next : Tenure) (expected at_ now : Nat)
    (q : AccessGate.Request) (h : t.stop expected at_ = .ok next) (later : at_ ≤ now) (target : AccessGate.Target) :
    next.ask now q ≠ .allowed ∧ next.ask now { q with target } = next.ask now q := by
  have over : next.live now = false := by
    cases live : next.live now with
    | false => rfl
    | true => have := ((a_stopped_role_only_loses_time t next expected at_ now h).1.mp live).2; omega
  constructor
  · intro ok
    have right := ((AccessGate.allowed_exactly_when_the_four_conditions_hold _).mp ok).2.2.1.1
    simp [over] at right
  · simp only [Tenure.ask, over]
    exact AccessGate.a_refusal_does_not_depend_on_the_record { q with right := false } rfl target q.proof q.plan
      q.record

/-! ### Giving roles -/

/-- Whoever gives a role passes rights that he has, over company records only if he has them over company records; an
administrator cannot name an owner; and nobody raises himself. -/
@[rule "B-BR-EMP-71"]
theorem nobody_raises_himself_or_somebody_above_himself (giver : List Role) (role : Role) (scope : Access.Scope)
    (me : Nat) (h : Access.canAssign table giver role scope = true) :
    (∀ row ∈ table, (row.cell role).coverage ≠ .denied → ∃ held ∈ giver, (row.cell held).coverage ≠ .denied)
      ∧ (role = .owner → .owner ∈ giver) ∧ Access.canModify me me giver false = false := by
  refine ⟨fun row known right => Access.nobody_gives_what_they_do_not_have table giver role scope h row known right,
    fun is => Access.only_an_owner_names_an_owner table giver scope (is ▸ h), by simp [Access.canModify]⟩

/-! ### The switch of a module -/

/-- What the plan of the company says about a capability. -/
inductive Plan | absent | silent | gives | refuses | broken
  deriving DecidableEq, Repr

namespace Plan
def all : List Plan := [.absent, .silent, .gives, .refuses, .broken]
def code : Plan → String
  | absent => "ABSENT" | silent => "SILENT" | gives => "GIVES" | refuses => "REFUSES" | broken => "BROKEN"
end Plan

structure Switch where
  /-- The module is on for everybody. -/
  module_ : Bool := true
  known : Bool := true
  /-- The switch of the company was read. -/
  read : Bool := true
  revision : Int := 0
  enabled : Bool := false
  plan : Plan := .absent
  deriving DecidableEq, Repr

inductive Outcome | allowed | unavailable | refused
  deriving DecidableEq, Repr

def Outcome.code : Outcome → String | allowed => "" | unavailable => "unavailable" | refused => "entitlement"

/-- What stays possible with the switch off, also when the plan refuses. -/
def keeps : AccessGate.Effect → Bool
  | .read | .retainedExport | .reduceAccess | .regularizePlan | .restore => true
  | _ => false

/-- `PilotEntitlements.Check`. -/
def Switch.check (s : Switch) (effect : AccessGate.Effect) : Outcome :=
  if s.known = false then .unavailable
  else if s.module_ = false then .refused
  else if s.read = false ∨ s.revision < 0 ∨ (s.enabled = true ∧ s.revision = 0) then .unavailable
  else if keeps effect then .allowed
  else match s.plan with
    | .broken => .unavailable
    | .gives => if 0 < s.revision ∧ s.enabled = false then .refused else .allowed
    | .refuses => .refused
    | .absent | .silent => if s.enabled then .allowed else .refused

/-- A switch that cannot be read, or that does not make sense, opens nothing. -/
@[rule "B-BR-EMP-52"]
theorem a_switch_that_cannot_be_read_opens_nothing (s : Switch) (effect : AccessGate.Effect)
    (h : s.known = false ∨ s.read = false ∨ s.revision < 0 ∨ (s.enabled = true ∧ s.revision = 0)) :
    s.check effect ≠ .allowed := by
  unfold Switch.check
  rcases h with h | h | h | h <;> (repeat' split) <;> simp_all

/-- Work begins only with the module on and with a yes of the company or of its plan, and a no of the operator wins
over the plan. -/
@[rule "B-BR-EMP-52"]
theorem new_work_needs_a_yes_and_no_operator_refusal (s : Switch) (effect : AccessGate.Effect)
    (work : effect = .operationalWrite ∨ effect = .configurationWrite) (h : s.check effect = .allowed) :
    s.module_ = true ∧ (s.enabled = true ∨ s.plan = .gives) ∧ ¬(0 < s.revision ∧ s.enabled = false) := by
  have off : keeps effect = false := by rcases work with rfl | rfl <;> rfl
  unfold Switch.check at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i _ on _
    refine ⟨by simpa using on, ?_⟩
    cases plan : s.plan <;> cases yes : s.enabled <;> simp_all

/-- The switch of the company off, or never made, and whatever its plan says: what it already has is still read and
exported, and an access is still taken away. The switch has to be one that can be read. -/
@[rule "B-BR-EMP-13" "B-BR-EMP-51"]
theorem a_switch_that_is_off_keeps_reads_and_exports (s : Switch) (effect : AccessGate.Effect)
    (kept : effect = .read ∨ effect = .retainedExport ∨ effect = .reduceAccess ∨ effect = .regularizePlan ∨
      effect = .restore)
    (on : s.module_ = true) (known : s.known = true) (read : s.read = true) (off : s.enabled = false)
    (sound : 0 ≤ s.revision) : s.check effect = .allowed := by
  have keep : keeps effect = true := by rcases kept with rfl | rfl | rfl | rfl | rfl <;> rfl
  have a : ¬ s.revision < 0 := by omega
  simp [Switch.check, on, known, read, off, keep, a]

/-- The same switch refuses all new work, and says that the capability is missing: always when the operator turned it
off, and without a switch unless the plan of the company gives the capability. -/
@[rule "B-BR-EMP-13" "B-BR-EMP-51"]
theorem a_switch_that_is_off_refuses_new_work (s : Switch) (effect : AccessGate.Effect)
    (work : effect = .operationalWrite ∨ effect = .configurationWrite) (known : s.known = true)
    (read : s.read = true) (off : s.enabled = false) (sound : 0 ≤ s.revision) (plan : s.plan ≠ .broken)
    (no : 0 < s.revision ∨ s.plan ≠ .gives) : s.check effect = .refused := by
  have keep : keeps effect = false := by rcases work with rfl | rfl <;> rfl
  have a : ¬ s.revision < 0 := by omega
  cases on : s.module_ <;> cases p : s.plan <;> simp_all [Switch.check]

/-- With the module off for everybody nothing is open to anybody, reading included, whatever the company and its plan
say. -/
@[rule "B-BR-EMP-13"]
theorem with_the_module_off_nothing_is_open (s : Switch) (effect : AccessGate.Effect) (off : s.module_ = false) :
    s.check effect ≠ .allowed := by
  unfold Switch.check
  rw [off]
  split <;> simp

/-- Off and on again: what was possible before is possible again, and reading never stopped. -/
@[rule "B-BR-EMP-52"]
theorem switching_off_and_on_loses_nothing (s : Switch) (effect : AccessGate.Effect) (first second : Int)
    (later : 0 < first ∧ first < second) (on : s.enabled = true) (h : s.check effect = .allowed) :
    ({ s with enabled := true, revision := second } : Switch).check effect = .allowed
      ∧ ({ s with enabled := false, revision := first } : Switch).check .read = .allowed := by
  obtain ⟨module_, known, read, revision, enabled, plan⟩ := s
  simp only at on
  subst on
  have a : ¬ second < 0 := by omega
  have b : second ≠ 0 := by omega
  have c : ¬ first < 0 := by omega
  by_cases good : revision < 0 ∨ revision = 0
  · cases module_ <;> cases known <;> cases read <;> simp_all [Switch.check]
  · cases module_ <;> cases known <;> cases read <;> cases plan <;> cases effect <;>
      simp_all [Switch.check, keeps]
    all_goals (split at h <;> simp_all)

/-! ### Cases -/

def optional (value : Option Nat) : Json := match value with | none => .null | some n => toJson n

def tenureCases : Array Json := Id.run do
  let mut out := #[]
  let add (t : Tenure) (expected at_ now : Nat) : Json :=
    vector (Json.mkObj [("since", t.since), ("until", optional t.until_), ("ended", optional t.ended),
      ("revision", t.revision), ("expected", expected), ("at", at_), ("now", now)])
      (match t.stop expected at_ with
        | .ok next => Json.mkObj [("refusal", ""), ("before", t.live now), ("after", next.live now),
            ("ended", optional next.ended), ("revision", next.revision)]
        | .error e => Json.mkObj [("refusal", e), ("before", t.live now), ("after", t.live now),
            ("ended", optional t.ended), ("revision", t.revision)])
  for t in [({} : Tenure), { until_ := some 200 }, { until_ := some 101 }] do
    for at_ in [50, 100, 150, 250] do
      for now in [99, 100, 101, 149, 150, 199, 200] do
        out := out.push (add t 1 at_ now)
  for t in [({ ended := some 120, revision := 2 } : Tenure), { ended := some 50, revision := 2 },
      { until_ := some 200, ended := some 150, revision := 2 }] do
    for expected in [1, 2, 3] do
      for now in [100, 119, 120, 149, 150] do
        out := out.push (add t expected 300 now)
  for expected in [2, 3] do
    out := out.push (add {} expected 150 120)
  return out

def momentCases : Array Json := Id.run do
  let mut out := #[]
  for t in [({} : Tenure), { until_ := some 200 }, { ended := some 150, revision := 2 }] do
    for now in ([99, 100, 149, 150, 199, 200] : List Nat) do
      for target in [AccessGate.Target.covered, .missing, .foreign] do
        out := out.push (vector (Json.mkObj [("since", t.since), ("until", optional t.until_),
          ("ended", optional t.ended), ("revision", t.revision), ("now", now), ("target", target.code)])
          (t.ask now { target }).code)
  return out

def switchCases : Array Json := Id.run do
  let mut out := #[]
  let add (s : Switch) (effect : AccessGate.Effect) : Json :=
    vector (Json.mkObj [("module", s.module_), ("known", s.known), ("read", s.read), ("revision", toJson s.revision),
      ("enabled", s.enabled), ("plan", s.plan.code), ("effect", effect.code)]) (s.check effect).code
  for effect in AccessGate.Effect.all do
    for plan in Plan.all do
      for (revision, enabled) in ([(0, false), (0, true), (2, false), (3, true)] : List (Int × Bool)) do
        out := out.push (add { revision, enabled, plan } effect)
    for s in [({ module_ := false, revision := 1, enabled := true } : Switch), { known := false }, { read := false },
        { revision := -1 }, { module_ := false, known := false },
        { module_ := false, read := false, plan := .gives }] do
      out := out.push (add s effect)
  return out

def vectors : List Vectors :=
  [⟨"emp0/role-period", ["B-BR-EMP-47"], tenureCases⟩,
   ⟨"emp0/role-moment", ["B-BR-EMP-49"], momentCases⟩,
   ⟨"emp0/capability-gate", ["B-BR-EMP-13", "B-BR-EMP-51", "B-BR-EMP-52"], switchCases⟩]

end Abastevo.Emp0Access

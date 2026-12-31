import Abastevo.Kernel.Contract

/-! Units, cost centres, teams and the people of a team (`docs/enterprise/contract.md`, B-BR-EMP-59 to 66). -/

namespace Abastevo.Emp0Structure

open Lean

inductive Kind | unit | centre | team
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [.unit, .centre, .team]
def code : Kind → String | unit => "UNIT" | centre => "COST_CENTRE" | team => "TEAM"
end Kind

/-- One stored part of the company. -/
structure Part where
  active : Bool := true
  revision : Nat := 4
  deriving DecidableEq, Repr

/-- What the transaction counted. -/
structure Usage where
  assets : Int := 0
  employees : Int := 0
  budgets : Int := 0
  operations : Int := 0
  deriving DecidableEq, Repr

inductive Act
  | archive (activeUnits : Int) (usage : Usage)
  | restore
  | change
  /-- Only a team has these two. -/
  | addMember (ofCompany employed : Bool)
  | removeMember (ofCompany employed : Bool)
  deriving Repr

inductive Refusal | scope | conflict | exhausted | transition | conditions | lastUnit | inUse
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | scope => "scope" | conflict => "conflict" | exhausted => "revision" | transition => "transition"
  | conditions => "conditions" | lastUnit => "last-unit" | inUse => "in-use"

def lastRevision : Nat := 2 ^ 63 - 1

def Usage.counted (u : Usage) : Bool :=
  decide (0 ≤ u.assets) && decide (0 ≤ u.employees) && decide (0 ≤ u.budgets) && decide (0 ≤ u.operations)

def Usage.busy (u : Usage) : Bool :=
  decide (0 < u.assets) || decide (0 < u.employees) || decide (0 < u.budgets) || decide (0 < u.operations)

/-- Whether the part is active after the act. -/
def after (kind : Kind) (p : Part) : Act → Except Refusal Bool
  | .archive activeUnits usage =>
    if p.active = false then .error .transition
    else if (kind = .unit ∧ activeUnits < 1) ∨ usage.counted = false then .error .conditions
    else if kind = .unit ∧ activeUnits < 2 then .error .lastUnit
    else if usage.busy then .error .inUse
    else .ok false
  | .restore => if p.active then .error .transition else .ok true
  | .change => .ok p.active
  | .addMember ofCompany employed =>
    if ofCompany = false then .error .scope
    else if p.active = false then .error .transition
    else if employed = false then .error .conditions
    else .ok p.active
  | .removeMember ofCompany _ => if ofCompany = false then .error .scope else .ok p.active

/-- `Archive`, `Restore`, `Change` and `MemberChange` of a unit, a cost centre or a team. -/
def step (kind : Kind) (p : Part) (own : Bool) (expected : Nat) (a : Act) : Except Refusal Part :=
  if own = false then .error .scope
  else if expected < 1 ∨ expected ≠ p.revision then .error .conflict
  else if p.revision = lastRevision then .error .exhausted
  else (after kind p a).map fun active => { active, revision := p.revision + 1 }

def store (kind : Kind) (p : Part) (own : Bool) (expected : Nat) (a : Act) : Part :=
  match step kind p own expected a with | .ok next => next | .error _ => p

theorem step_ok {kind : Kind} {p next : Part} {own : Bool} {expected : Nat} {a : Act}
    (h : step kind p own expected a = .ok next) :
    own = true ∧ expected = p.revision ∧ next.revision = p.revision + 1 ∧ after kind p a = .ok next.active := by
  unfold step at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i own_ same _
    cases e : after kind p a with
    | error r => simp [e, Except.map] at h
    | ok active =>
      simp only [e, Except.map, Except.ok.injEq] at h
      subst h
      exact ⟨by simpa using own_, by omega, rfl, rfl⟩

/-- A command that arrives twice works once, for every kind of structure. -/
@[rule "B-BR-EMP-59" "B-BR-EMP-62" "B-BR-EMP-66"]
theorem a_repeated_command_changes_nothing (kind : Kind) (p next : Part) (own : Bool) (expected : Nat) (a : Act)
    (h : step kind p own expected a = .ok next) : store kind next own expected a = next := by
  have first := step_ok h
  unfold store
  split
  · rename_i again ok
    have second := (step_ok ok).2.1
    omega
  · rfl

/-- What is archived has no active asset, no active person, no open budget and no work in progress. -/
@[rule "B-BR-EMP-60" "B-BR-EMP-62" "B-BR-EMP-66"]
theorem only_what_nobody_uses_is_archived (kind : Kind) (p next : Part) (own : Bool) (expected : Nat) (units : Int)
    (u : Usage) (h : step kind p own expected (.archive units u) = .ok next) :
    u = ⟨0, 0, 0, 0⟩ ∧ next.active = false := by
  have done := (step_ok h).2.2.2
  obtain ⟨a, e, b, o⟩ := u
  simp only [after] at done
  split at done
  · simp at done
  split at done
  · simp at done
  split at done
  · simp at done
  split at done
  · simp at done
  · rename_i _ counted _ free
    simp only [Usage.counted, not_or, Bool.not_eq_false, Bool.and_eq_true, decide_eq_true_eq] at counted
    simp only [Usage.busy, Bool.or_eq_true, decide_eq_true_eq, not_or] at free
    simp only [Except.ok.injEq] at done
    exact ⟨by rw [Usage.mk.injEq]; omega, done.symm⟩

/-- A count that the server could not make refuses the archive, also when every other count is zero. -/
@[rule "B-BR-EMP-60" "B-BR-EMP-62"]
theorem an_unknown_count_refuses (kind : Kind) (p : Part) (units : Int) (u : Usage) (h : u.counted = false) :
    ∀ active, after kind p (.archive units u) ≠ .ok active := by
  intro active
  simp only [after, h, or_true, ↓reduceIte]
  split <;> simp

/-! ### The units of one company -/

def activeCount (units : List Part) : Int := (units.countP (·.active) : Nat)

/-- One command about the unit at `at_`; the count is what the transaction reads under the lock of the company. -/
structure Command where
  at_ : Nat
  own : Bool
  expected : Nat
  act : Act
  deriving Repr

def Act.withCount (count : Int) : Act → Act
  | .archive _ usage => .archive count usage
  | other => other

def apply (units : List Part) (c : Command) : List Part :=
  match units[c.at_]? with
  | none => units
  | some p => units.set c.at_ (store .unit p c.own c.expected (c.act.withCount (activeCount units)))

theorem set_count (units : List Part) (at_ : Nat) (p next : Part) (here : units[at_]? = some p) :
    (units.set at_ next).countP (·.active) + (if p.active then 1 else 0) =
      units.countP (·.active) + (if next.active then 1 else 0) := by
  induction units generalizing at_ with
  | nil => simp at here
  | cons q rest ih => cases at_ with
    | zero =>
      simp only [List.getElem?_cons_zero, Option.some.injEq] at here
      subst here
      simp only [List.set_cons_zero, List.countP_cons]
      omega
    | succ n =>
      simp only [List.getElem?_cons_succ] at here
      simp only [List.set_cons_succ, List.countP_cons]
      have := ih n here
      omega

/-- Only the archive stops a unit, and it asks for a second active one. -/
theorem a_unit_stops_only_beside_another {p next : Part} {own : Bool} {expected : Nat} {a : Act} {count : Int}
    (h : step .unit p own expected (a.withCount count) = .ok next) (was : p.active = true)
    (stopped : next.active = false) : 2 ≤ count := by
  have done := (step_ok h).2.2.2
  rw [stopped] at done
  cases a with
  | archive units usage =>
    simp only [Act.withCount, after] at done
    split at done
    · simp at done
    split at done
    · simp at done
    split at done
    · simp at done
    · rename_i another
      simp only [true_and, Int.not_lt] at another
      exact another
  | restore => simp [Act.withCount, after, was] at done
  | change => simp [Act.withCount, after, was] at done
  | addMember c e => cases c <;> cases e <;> simp [Act.withCount, after, was] at done
  | removeMember c e => cases c <;> simp [Act.withCount, after, was] at done

/-- Archive, restore and change units in any order: the company always keeps an active one. -/
@[rule "B-BR-EMP-60"]
theorem a_company_always_keeps_an_active_unit (commands : List Command) (units : List Part)
    (h : 1 ≤ activeCount units) : 1 ≤ activeCount (commands.foldl apply units) := by
  induction commands generalizing units with
  | nil => exact h
  | cons c rest ih =>
    apply ih
    unfold apply
    split
    · exact h
    · rename_i p here
      have counts := set_count units c.at_ p (store .unit p c.own c.expected (c.act.withCount (activeCount units))) here
      unfold store at counts ⊢
      split at counts
      · rename_i next ok
        by_cases stopped : p.active = true ∧ next.active = false
        · have another := a_unit_stops_only_beside_another ok stopped.1 stopped.2
          simp only [stopped.1, stopped.2, Bool.false_eq_true, ↓reduceIte, activeCount] at counts another ⊢
          omega
        · simp only [activeCount] at h ⊢
          cases was : p.active <;> cases is : next.active <;> simp_all <;> omega
      · simp only [activeCount] at h ⊢
        omega

/-! ### The people of a team -/

/-- Only an active person of the same company enters, and only an active team takes people. -/
@[rule "B-BR-EMP-65" "B-BR-EMP-66"]
theorem an_archived_team_takes_nobody (p next : Part) (own ofCompany employed : Bool) (expected : Nat)
    (h : step .team p own expected (.addMember ofCompany employed) = .ok next) :
    p.active = true ∧ ofCompany = true ∧ employed = true ∧ next.active = true := by
  have done := (step_ok h).2.2.2
  simp only [after] at done
  cases ofCompany <;> cases e : p.active <;> cases employed <;> simp_all

/-- Somebody leaves a team whatever the state of the team and of the person: less access is never refused. -/
@[rule "B-BR-EMP-66"]
theorem leaving_a_team_is_always_possible (p : Part) (employed : Bool) (h : 1 ≤ p.revision)
    (room : p.revision ≠ lastRevision) :
    step .team p true p.revision (.removeMember true employed) = .ok { p with revision := p.revision + 1 } := by
  have positive : ¬ p.revision < 1 := by omega
  simp [step, after, Except.map, room, positive]

/-- The reasons that end the time of a person in a team. -/
inductive Leave | removed | employeeInactive | employeeTerminated | membershipSuspended | membershipEnded | unknown
  deriving DecidableEq, Repr

namespace Leave
def all : List Leave :=
  [.removed, .employeeInactive, .employeeTerminated, .membershipSuspended, .membershipEnded, .unknown]
def code : Leave → String
  | removed => "REMOVED" | employeeInactive => "EMPLOYEE_INACTIVE" | employeeTerminated => "EMPLOYEE_TERMINATED"
  | membershipSuspended => "MEMBERSHIP_SUSPENDED" | membershipEnded => "MEMBERSHIP_ENDED" | unknown => ""
end Leave

/-- The time of a person in a team. Times are seconds. -/
structure Link where
  start : Nat := 1000
  stop : Option (Nat × Leave) := none
  deriving DecidableEq, Repr

inductive LinkRefusal | transition | invalid
  deriving DecidableEq, Repr

/-- `TeamLink.End`. -/
def finish (l : Link) (at_ : Nat) (why : Leave) : Except LinkRefusal Link :=
  if l.stop.isSome then .error .transition
  else if at_ < l.start ∨ why = .unknown then .error .invalid
  else .ok { l with stop := some (at_, why) }

def endAll (l : Link) (ends : List (Nat × Leave)) : Link :=
  ends.foldl (fun l e => match finish l e.1 e.2 with | .ok next => next | .error _ => l) l

/-- A time in a team that ended stays as it was: no later command opens it, moves its end or changes its reason. -/
@[rule "B-BR-EMP-66"]
theorem an_ended_time_in_a_team_is_final (l : Link) (h : l.stop.isSome = true) (ends : List (Nat × Leave)) :
    endAll l ends = l := by
  induction ends with
  | nil => rfl
  | cons e rest ih =>
    simp only [endAll, List.foldl_cons, finish, h, ↓reduceIte] at ih ⊢
    exact ih

/-- The end is never before the start and always has a reason. -/
@[rule "B-BR-EMP-66"]
theorem an_end_has_a_reason_and_comes_after_the_start (l next : Link) (at_ : Nat) (why : Leave)
    (h : finish l at_ why = .ok next) :
    next.start = l.start ∧ l.start ≤ at_ ∧ why ≠ .unknown ∧ next.stop = some (at_, why) := by
  unfold finish at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i _ good
    simp only [not_or, Nat.not_lt] at good
    simp only [Except.ok.injEq] at h
    subst h
    exact ⟨rfl, good.1, good.2, rfl⟩

/-! ### Cases -/

def partCase (kind : Kind) (p : Part) (own : Bool) (expected : Nat) (a : Act) : Json :=
  let (name, units, u, ofCompany, employed) : String × Int × Usage × Bool × Bool := match a with
    | .archive units u => ("archive", units, u, true, true)
    | .restore => ("restore", 0, {}, true, true)
    | .change => ("change", 0, {}, true, true)
    | .addMember ofCompany employed => ("add", 0, {}, ofCompany, employed)
    | .removeMember ofCompany employed => ("remove", 0, {}, ofCompany, employed)
  vector (Json.mkObj [("kind", kind.code), ("active", p.active), ("revision", p.revision), ("own", own),
      ("expected", expected), ("act", name), ("units", toJson units), ("assets", toJson u.assets),
      ("employees", toJson u.employees), ("budgets", toJson u.budgets), ("operations", toJson u.operations),
      ("ofCompany", ofCompany), ("employed", employed)])
    (match step kind p own expected a with
      | .ok next => Json.mkObj [("refusal", ""), ("active", next.active), ("revision", next.revision)]
      | .error e => Json.mkObj [("refusal", e.code), ("active", false), ("revision", 0)])

def partCases : Array Json := Id.run do
  let mut out := #[]
  let usages : List Usage := [{}, { assets := 1 }, { employees := 1 }, { budgets := 1 }, { operations := 1 },
    { assets := -1 }, { employees := -1 }, { budgets := -1 }, { operations := -1 }, { assets := -1, employees := 1 }]
  for kind in Kind.all do
    for active in [true, false] do
      let p : Part := { active }
      for u in usages do
        out := out.push (partCase kind p true 4 (.archive 2 u))
      for units in [-1, 0, 1, 2, 3] do
        out := out.push (partCase kind p true 4 (.archive units {}))
        out := out.push (partCase kind p true 4 (.archive units { assets := 1 }))
      for a in [Act.archive 2 {}, .restore, .change] do
        out := out.push (partCase kind p true 4 a)
        out := out.push (partCase kind p false 4 a)
        out := out.push (partCase kind p true 3 a)
        out := out.push (partCase kind p true 5 a)
        out := out.push (partCase kind p true 0 a)
        out := out.push (partCase kind { p with revision := lastRevision } true lastRevision a)
      if kind = .team then
        for ofCompany in [true, false] do
          for employed in [true, false] do
            out := out.push (partCase kind p true 4 (.addMember ofCompany employed))
            out := out.push (partCase kind p true 4 (.removeMember ofCompany employed))
            out := out.push (partCase kind p true 3 (.removeMember ofCompany employed))
  return out

def linkCases : Array Json := Id.run do
  let mut out := #[]
  let stop (l : Option (Nat × Leave)) : Json × Json := match l with
    | none => (.null, "")
    | some (at_, why) => (toJson at_, why.code)
  for l in [({} : Link), { stop := some (1500, .removed) }, { stop := some (1000, .membershipEnded) }] do
    for at_ in ([999, 1000, 1001, 1500, 2000] : List Nat) do
      for why in Leave.all do
        out := out.push (vector (Json.mkObj [("start", l.start), ("stop", (stop l.stop).1), ("why", (stop l.stop).2),
            ("at", at_), ("leave", why.code)])
          (match finish l at_ why with
            | .ok next => Json.mkObj [("refusal", ""), ("start", next.start), ("stop", (stop next.stop).1),
                ("why", (stop next.stop).2)]
            | .error e => Json.mkObj [("refusal", if e = .transition then "transition" else "invalid"), ("start", 0),
                ("stop", Json.null), ("why", "")]))
  return out

def vectors : List Vectors :=
  [⟨"emp0/structure", ["B-BR-EMP-59", "B-BR-EMP-60", "B-BR-EMP-62", "B-BR-EMP-65", "B-BR-EMP-66"], partCases⟩,
   ⟨"emp0/team-link", ["B-BR-EMP-66"], linkCases⟩]

end Abastevo.Emp0Structure

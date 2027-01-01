import Abastevo.Kernel.Contract

/-! Access: the life of a membership, and the owner that a company never loses (`docs/enterprise/permissions.md`).

No theorem here carries BR-AUTH-006: whether another owner stays is decided by the database under the lock of the
company (`org_membership_access_policy`), and the server passes `true` to `Transition` after it. The cases hold only
that `Transition` would refuse as well. -/

namespace Abastevo.AccessMembership

open Lean

inductive State | invited | active | suspended | ended
  deriving DecidableEq, Repr

namespace State
def all : List State := [invited, active, suspended, ended]
def code : State → String
  | invited => "INVITED" | active => "ACTIVE" | suspended => "SUSPENDED" | ended => "ENDED"
end State

/-- Who suspended: a manager, or the register of the employee. -/
inductive Pause | manager | inactivity | unknown
  deriving DecidableEq, Repr

namespace Pause
def all : List Pause := [manager, inactivity, unknown]
def code : Pause → String | manager => "MANAGER" | inactivity => "EMPLOYEE_INACTIVE" | unknown => ""
end Pause

inductive End | offboarded | left | accountDeleted | organizationClosed | admissionEnded | unknown
  deriving DecidableEq, Repr

namespace End
def all : List End := [offboarded, left, accountDeleted, organizationClosed, admissionEnded, unknown]
def code : End → String
  | offboarded => "OFFBOARDED" | left => "LEFT" | accountDeleted => "ACCOUNT_DELETED"
  | organizationClosed => "ORGANIZATION_CLOSED" | admissionEnded => "ADMISSION_ENDED" | unknown => ""
end End

inductive Employee | active | inactive | terminated
  deriving DecidableEq, Repr

namespace Employee
def all : List Employee := [active, inactive, terminated]
def code : Employee → String | active => "ACTIVE" | inactive => "INACTIVE" | terminated => "TERMINATED"
end Employee

/-- What the command found in its transaction. -/
structure Facts where
  employee : Employee := .active
  /-- The company keeps another owner, now and later. -/
  protected_ : Bool := true
  reviewed : Bool := true
  reason : Bool := true
  pause : Pause := .manager
  why : End := .offboarded
  admitted : Bool := true
  confirmed : Bool := true
  roles : Nat := 1
  /-- The move comes from the register of the employee, not from a manager. -/
  fromRegister : Bool := false
  deriving Repr

inductive Refusal | ended | conditions | transition
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String | ended => "ended" | conditions => "conditions" | transition => "transition"

/-- `Membership.Transition`; `held` is who suspended it before. The answer is nothing when the move is done. -/
def refusal (s to : State) (held : Pause) (f : Facts) : Option Refusal :=
  let given (ok : Bool) : Option Refusal := if ok then none else some .conditions
  match s, to with
  | .ended, _ => some .ended
  | .invited, .active =>
    given (f.employee = .active ∧ f.admitted = true ∧ f.confirmed = true ∧ 1 ≤ f.roles)
  | .suspended, .active => given (f.employee = .active ∧ (f.fromRegister = false ∨ held = .inactivity))
  | .active, .suspended => given (f.protected_ = true ∧ f.reason = true ∧ f.pause ≠ .unknown
      ∧ (f.pause = .inactivity → f.employee = .inactive))
  | .invited, .ended => given (f.why ≠ .unknown)
  | .active, .ended | .suspended, .ended => given (f.protected_ = true ∧ f.reviewed = true
      ∧ f.why ≠ .unknown ∧ f.why ≠ .admissionEnded)
  | _, _ => some .transition

/-! ### The company never loses its last owner (BR-AUTH-006) -/

structure Person where
  owner : Bool
  state : State
  deriving DecidableEq, Repr

def Person.rules (p : Person) : Bool := p.owner && p.state == .active

/-- One command about the person at `at`. -/
structure Command where
  at_ : Nat
  to : State
  held : Pause
  facts : Facts
  deriving Repr

/-- Whether somebody else is an active owner: what the transaction reads under the lock of the company. -/
def anotherOwner (company : List Person) (at_ : Nat) : Bool := (company.eraseIdx at_).any Person.rules

def apply (company : List Person) (c : Command) : List Person :=
  match company[c.at_]? with
  | none => company
  | some p => if refusal p.state c.to c.held { c.facts with protected_ := anotherOwner company c.at_ } = none
      then company.set c.at_ { p with state := c.to } else company

/-- An active person only leaves that state with the owner of the company protected. -/
theorem leaving_active_needs_protection (to : State) (held : Pause) (f : Facts)
    (h : refusal .active to held f = none) : f.protected_ = true ∧ to ≠ .active := by
  cases to <;> simp_all [refusal]

theorem others_survive (company : List Person) (at_ : Nat) (next : Person)
    (h : (company.eraseIdx at_).any Person.rules = true) : (company.set at_ next).any Person.rules = true := by
  induction company generalizing at_ with
  | nil => simp at h
  | cons p rest ih => cases at_ with
    | zero => simp only [List.eraseIdx_zero, List.tail_cons] at h; simp [h]
    | succ n =>
      simp only [List.eraseIdx_cons_succ, List.any_cons, Bool.or_eq_true] at h
      simp only [List.set_cons_succ, List.any_cons, Bool.or_eq_true]
      exact h.imp id (ih n)

theorem somebody_else_or_this_one (company : List Person) (at_ : Nat) (p : Person) (here : company[at_]? = some p)
    (h : company.any Person.rules = true) : p.rules = true ∨ (company.eraseIdx at_).any Person.rules = true := by
  induction company generalizing at_ with
  | nil => simp at h
  | cons q rest ih => cases at_ with
    | zero =>
      simp only [List.getElem?_cons_zero, Option.some.injEq] at here
      subst here
      simpa using h
    | succ n =>
      simp only [List.getElem?_cons_succ] at here
      simp only [List.any_cons, Bool.or_eq_true] at h
      simp only [List.eraseIdx_cons_succ, List.any_cons, Bool.or_eq_true]
      rcases h with h | h
      · exact Or.inr (Or.inl h)
      · rcases ih n here h with h | h
        · exact Or.inl h
        · exact Or.inr (Or.inr h)

/-- Suspend, reactivate and end memberships in any order: the company keeps an active owner. -/
theorem a_company_always_keeps_an_active_owner (commands : List Command) (company : List Person)
    (h : company.any Person.rules = true) : (commands.foldl apply company).any Person.rules = true := by
  induction commands generalizing company with
  | nil => exact h
  | cons c rest ih =>
    apply ih
    unfold apply
    split
    · exact h
    · rename_i p here
      split
      · rename_i done
        apply others_survive
        rcases somebody_else_or_this_one company c.at_ p here h with this | others
        · simp only [Person.rules, Bool.and_eq_true, beq_iff_eq] at this
          rw [this.2] at done
          exact (leaving_active_needs_protection _ _ _ done).1
        · exact others
      · exact h

/-- The last owner is neither suspended nor offboarded, whoever asks and for whatever reason. -/
theorem the_last_owner_cannot_be_moved_away (to : State) (held : Pause) (f : Facts) (alone : f.protected_ = false) :
    refusal .active to held f ≠ none := by
  intro h
  have := (leaving_active_needs_protection to held f h).1
  simp [alone] at this

/-! ### Cases -/

def moveCases : Array Json := Id.run do
  let mut out := #[]
  let add (s to : State) (held : Pause) (f : Facts) : Json :=
    vector (Json.mkObj [("from", s.code), ("to", to.code), ("held", held.code), ("employee", f.employee.code),
      ("protected", f.protected_), ("reviewed", f.reviewed), ("reason", f.reason), ("pause", f.pause.code),
      ("why", f.why.code), ("admitted", f.admitted), ("confirmed", f.confirmed), ("roles", f.roles),
      ("fromRegister", f.fromRegister)]) (toJson ((refusal s to held f).map Refusal.code |>.getD ""))
  for s in State.all do
    for to in State.all do
      for f in ([{}, { protected_ := false }, { reviewed := false }, { reason := false }, { admitted := false },
          { confirmed := false }, { roles := 0 }, { fromRegister := true }, { employee := .inactive },
          { employee := .terminated }] : List Facts) do
        out := out.push (add s to .manager f)
  for employee in Employee.all do
    for pause in Pause.all do
      for protected_ in [true, false] do
        out := out.push (add .active .suspended .manager { employee, pause, protected_ })
    for held in [Pause.manager, .inactivity] do
      for fromRegister in [true, false] do
        out := out.push (add .suspended .active held { employee, fromRegister })
  for s in [State.invited, .active, .suspended] do
    for why in End.all do
      for protected_ in [true, false] do
        out := out.push (add s .ended .manager { why, protected_ })
  return out

def vectors : List Vectors := [⟨"access/membership-move", [], moveCases⟩]

end Abastevo.AccessMembership

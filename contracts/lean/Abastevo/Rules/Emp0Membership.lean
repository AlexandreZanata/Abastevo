import Abastevo.Rules.AccessMembership

/-! People, their accesses and their devices (`docs/enterprise/contract.md`, B-BR-EMP-40 to 42 and 74 to 88). -/

namespace Abastevo.Emp0Membership

open Lean AccessMembership

def lastRevision : Nat := 2 ^ 63 - 1

/-! ### The person in the register -/

structure Worker where
  state : Employee := .active
  /-- The record that this one was joined to. -/
  merged : Bool := false
  revision : Nat := 4
  deriving DecidableEq, Repr

structure Checks where
  owner : Bool := true
  reviewed : Bool := true
  reason : Bool := true
  deriving Repr

inductive Refusal | conflict | exhausted | transition | conditions | merged | invalid | self | ended | mergeConflict
  | open_
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | conflict => "conflict" | exhausted => "revision" | transition => "transition" | conditions => "conditions"
  | merged => "merged" | invalid => "invalid" | self => "self" | ended => "ended" | mergeConflict => "merge-conflict"
  | open_ => "open"

/-- `Employee.Transition`. -/
def Worker.move (w : Worker) (expected : Nat) (to : Employee) (c : Checks) : Except Refusal Worker :=
  let given (ok : Bool) : Except Refusal Worker :=
    if ok then .ok { w with state := to, revision := w.revision + 1 } else .error .conditions
  if expected ≠ w.revision then .error .conflict
  else if w.revision = lastRevision then .error .exhausted
  else match w.state, to with
    | .active, .inactive => given (c.owner && c.reason)
    | .active, .terminated | .inactive, .terminated => given (c.owner && c.reviewed)
    | .inactive, .active => given true
    | .terminated, .active => if w.merged then .error .merged else given true
    | _, _ => .error .transition

/-- `PlanRehire`; `live` counts the accesses that did not end. -/
def Worker.rehire (w : Worker) (expected : Nat) (live : Int) (reason : Bool) : Except Refusal Worker :=
  if reason = false then .error .invalid
  else if w.merged then .error .merged
  else if w.state ≠ .terminated then .error .transition
  else if live < 0 then .error .invalid
  else if 0 < live then .error .conflict
  else w.move expected .active {}

/-- A record that was joined to another one is never worked with again, whatever is asked of it. -/
@[rule "B-BR-EMP-41" "B-BR-EMP-82" "B-BR-EMP-83"]
theorem a_merged_person_never_comes_back (moves : List (Nat × Employee × Checks)) (w : Worker)
    (gone : w.merged = true) (out : w.state = .terminated) :
    moves.foldl (fun w m => match w.move m.1 m.2.1 m.2.2 with | .ok next => next | .error _ => w) w = w := by
  induction moves with
  | nil => rfl
  | cons m rest ih =>
    have refused : ∀ next, w.move m.1 m.2.1 m.2.2 ≠ .ok next := by
      intro next h
      unfold Worker.move at h
      simp only [out, gone] at h
      split at h
      · simp at h
      split at h
      · simp at h
      · cases to : m.2.1 <;> simp [to] at h
    rw [List.foldl_cons]
    split
    · rename_i next ok; exact absurd ok (refused next)
    · exact ih

/-- Somebody comes back only from a dismissal, with no access left, and only the state of the person changes. -/
@[rule "B-BR-EMP-82"]
theorem a_rehire_opens_the_person_and_no_access (w next : Worker) (expected : Nat) (live : Int) (reason : Bool)
    (h : w.rehire expected live reason = .ok next) :
    w.state = .terminated ∧ w.merged = false ∧ live = 0 ∧ expected = w.revision
      ∧ next = { state := .active, merged := false, revision := w.revision + 1 } := by
  unfold Worker.rehire at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i _ whole out _ _
    simp only [Decidable.not_not, Bool.not_eq_true] at out whole
    unfold Worker.move at h
    simp only [out, whole] at h
    split at h
    · simp at h
    split at h
    · simp at h
    · rename_i same _
      simp only [↓reduceIte, Bool.false_eq_true, Except.ok.injEq] at h
      refine ⟨out, whole, by omega, by omega, ?_⟩
      rw [← h]

/-! ### Two records of one person -/

structure Join where
  same : Bool := false
  source : Worker := {}
  survivor : Worker := {}
  expectedSource : Nat := 4
  expectedSurvivor : Nat := 4
  sourceLive : Int := 0
  survivorLive : Int := 1
  teams : Int := 0
  reason : Bool := true
  deriving Repr

/-- `PlanEmployeeMerge`: the record that is joined to the survivor. -/
def join (j : Join) : Except Refusal Worker :=
  if j.reason = false then .error .invalid
  else if j.same = true ∨ j.source.merged = true ∨ j.survivor.merged = true ∨ j.sourceLive ≠ 0
      ∨ j.survivorLive < 0 ∨ 1 < j.survivorLive ∨ j.teams < 0 ∨ 500 < j.teams
      ∨ (0 < j.teams ∧ j.survivor.state ≠ .active) then .error .mergeConflict
  else if j.source.revision ≠ j.expectedSource ∨ j.survivor.revision ≠ j.expectedSurvivor then .error .conflict
  else if j.source.revision = lastRevision then .error .exhausted
  else .ok { state := .terminated, merged := true, revision := j.source.revision + 1 }

theorem join_ok {j : Join} {next : Worker} (h : join j = .ok next) :
    j.same = false ∧ j.source.merged = false ∧ j.survivor.merged = false ∧ j.sourceLive = 0
      ∧ 0 ≤ j.survivorLive ∧ j.survivorLive ≤ 1 ∧ 0 ≤ j.teams ∧ j.teams ≤ 500
      ∧ (0 < j.teams → j.survivor.state = .active) ∧ next.merged = true := by
  unfold join at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i _ good _ _
    simp only [not_or, Bool.not_eq_true, Decidable.not_not, Int.not_lt, not_and] at good
    simp only [Except.ok.injEq] at h
    obtain ⟨a, b, c, d, e, f, g, i, k⟩ := good
    exact ⟨a, b, c, d, e, f, g, i, k, by rw [← h]⟩

/-- Joining two records ends no access: the one that goes away had none. The other keeps at most one. -/
@[rule "B-BR-EMP-83" "B-BR-EMP-84"]
theorem a_join_never_ends_an_access (j : Join) (next : Worker) (h : join j = .ok next) :
    j.sourceLive = 0 ∧ j.survivorLive ≤ 1 ∧ j.teams ≤ 500 ∧ (0 < j.teams → j.survivor.state = .active) := by
  have := join_ok h
  exact ⟨this.2.2.2.1, this.2.2.2.2.2.1, this.2.2.2.2.2.2.2.1, this.2.2.2.2.2.2.2.2.1⟩

/-- The register: to which record each one points. -/
abbrev Register := Nat → Option Nat

/-- One command about two records; what is asked is checked with the pointers of the register. -/
def Register.join (r : Register) (source survivor : Nat) (j : Join) : Register :=
  match Emp0Membership.join { j with
      same := source == survivor
      source := { j.source with merged := (r source).isSome }
      survivor := { j.survivor with merged := (r survivor).isSome } } with
  | .ok _ => fun i => if i = source then some survivor else r i
  | .error _ => r

/-- Following the pointers from a record ends at a record that points nowhere. -/
inductive Leads (r : Register) : Nat → Nat → Prop
  | here {i} : r i = none → Leads r i i
  | next {i j k} : r i = some j → Leads r j k → Leads r i k

theorem one_join (r : Register) (source survivor : Nat) (j : Join) :
    r.join source survivor j = r ∨ (source ≠ survivor ∧ r source = none ∧ r survivor = none ∧
      r.join source survivor j = fun i => if i = source then some survivor else r i) := by
  unfold Register.join
  split
  · rename_i ok
    have := join_ok ok
    simp only [beq_eq_false_iff_ne, Option.isSome_eq_false_iff, Option.isNone_iff_eq_none] at this
    exact Or.inr ⟨this.1, this.2.1, this.2.2.1, rfl⟩
  · exact Or.inl rfl

/-- After any number of joins every old record still leads to one living record: there is never a circle. -/
@[rule "B-BR-EMP-83"]
theorem every_old_record_leads_to_a_survivor (joins : List (Nat × Nat × Join)) (r : Register)
    (h : ∀ i, ∃ k, Leads r i k) :
    ∀ i, ∃ k, Leads (joins.foldl (fun r j => r.join j.1 j.2.1 j.2.2) r) i k := by
  induction joins generalizing r with
  | nil => exact h
  | cons c rest ih =>
    apply ih
    obtain ⟨source, survivor, j⟩ := c
    simp only
    rcases one_join r source survivor j with same | ⟨different, free, alive, e⟩
    · rw [same]; exact h
    · rw [e]
      intro i
      obtain ⟨k, leads⟩ := h i
      have last : Leads (fun i => if i = source then some survivor else r i) survivor survivor :=
        .here (by simp [Ne.symm different, alive])
      induction leads with
      | @here i none_ =>
        by_cases s : i = source
        · exact ⟨survivor, .next (by simp [s]) last⟩
        · exact ⟨i, .here (by simp [s, none_])⟩
      | @next i j k points _ found =>
        obtain ⟨k', onward⟩ := found
        have s : i ≠ source := by intro s; rw [s, free] at points; simp at points
        exact ⟨k', .next (by simp [s, points]) onward⟩

/-- A pointer that was written is never written again. -/
@[rule "B-BR-EMP-83"]
theorem an_old_pointer_is_never_rewritten (r : Register) (source survivor i j : Nat) (c : Join) (h : r i = some j) :
    r.join source survivor c i = some j := by
  rcases one_join r source survivor c with same | ⟨_, free, _, e⟩
  · rw [same, h]
  · rw [e]
    have : i ≠ source := by intro s; rw [s, free] at h; simp at h
    simp [this, h]

/-! ### Live accesses -/

/-- One access of the company; the account is `none` before somebody accepts. -/
structure Period where
  person : Nat
  account : Option Nat
  state : State
  deriving DecidableEq, Repr

def Period.live (p : Period) : Bool := p.state != .ended

def Period.clashes (p q : Period) : Bool :=
  p.live && q.live && (p.person == q.person || (p.account.isSome && p.account == q.account))

/-- `ValidateLiveMemberships`: false is a conflict. -/
def liveOk : List Period → Bool
  | [] => true
  | p :: rest => rest.all (fun q => !p.clashes q) && liveOk rest

/-- The check passes exactly when no two live accesses share a person or an account; ended ones never count. -/
@[rule "B-BR-EMP-41"]
theorem a_person_and_an_account_have_one_live_access (periods : List Period) :
    liveOk periods = true ↔ periods.Pairwise fun p q => p.state ≠ .ended → q.state ≠ .ended →
      p.person ≠ q.person ∧ ∀ a, p.account = some a → q.account ≠ some a := by
  induction periods with
  | nil => simp [liveOk]
  | cons p rest ih =>
    simp only [liveOk, Bool.and_eq_true, List.all_eq_true, List.pairwise_cons, ih]
    refine and_congr_left fun _ => forall_congr' fun q => imp_congr_right fun _ => ?_
    cases a : p.account <;> cases b : q.account <;> by_cases x : p.state = .ended <;> by_cases y : q.state = .ended <;>
      simp_all [Period.clashes, Period.live]
    all_goals exact fun _ => not_congr eq_comm

/-! ### A manager suspends and reactivates -/

structure Order where
  suspend : Bool := true
  self : Bool := false
  state : State := .active
  held : Pause := .manager
  same : Bool := true
  reason : Bool := true
  employee : Employee := .active
  /-- The original roles that are valid now. -/
  live : Int := 1
  /-- The owner of the company stays protected, also for the time that is left. -/
  owner : Bool := true
  deriving Repr

def ofMove : AccessMembership.Refusal → Refusal
  | .ended => .ended | .conditions => .conditions | .transition => .transition

/-- `PlanManagerAccessChange`; no refusal means that the access is suspended, or active again. -/
def order (o : Order) : Option Refusal :=
  let move (to : State) (f : Facts) : Option Refusal :=
    if o.same = false then some .conflict else (refusal o.state to o.held f).map ofMove
  if o.reason = false then some .invalid
  else if o.suspend then
    if o.self then some .self else move .suspended { employee := o.employee, protected_ := o.owner, pause := .manager }
  else if ¬(1 ≤ o.live ∧ o.owner = true) then some .conditions
  else move .active { employee := o.employee, admitted := false, confirmed := false, roles := o.live.toNat }

/-- Nobody suspends himself, and nobody suspends the last owner. -/
@[rule "B-BR-EMP-78"]
theorem a_suspension_is_of_somebody_else_and_keeps_an_owner (o : Order) (h : order o = none) (kind : o.suspend = true) :
    o.self = false ∧ o.owner = true ∧ o.state = .active ∧ o.reason = true ∧ o.same = true := by
  obtain ⟨suspend, self, state, held, same, reason, employee, live, owner⟩ := o
  simp only at kind
  subst kind
  cases reason <;> cases self <;> cases same <;> cases state <;> cases owner <;> simp_all [order, refusal]

/-- An access comes back only from a suspension, for an active person who still has a valid original role. -/
@[rule "B-BR-EMP-79"]
theorem an_access_returns_only_with_a_role_that_still_counts (o : Order) (h : order o = none)
    (kind : o.suspend = false) :
    o.state = .suspended ∧ o.employee = .active ∧ 1 ≤ o.live ∧ o.owner = true ∧ o.reason = true := by
  obtain ⟨suspend, self, state, held, same, reason, employee, live, owner⟩ := o
  simp only at kind
  subst kind
  by_cases covered : 1 ≤ live ∧ owner = true
  · obtain ⟨enough, rfl⟩ := covered
    cases reason <;> cases same <;> cases state <;> cases employee <;> simp_all [order, refusal]
  · cases reason
    · simp [order] at h
    · simp only [order, covered, not_false_eq_true, Bool.true_eq_false, Bool.false_eq_true, ↓reduceIte,
        reduceCtorEq] at h

/-! ### Leaving, with the work that stays -/

/-- What the server lists before an access ends, and the versions that the reader saw. -/
structure Seen where
  revision : Nat := 4
  state : State := .active
  employeeRevision : Nat := 7
  employee : Employee := .active
  /-- The teams of the person, each one with its version. -/
  items : List (Nat × Nat) := []
  deriving DecidableEq, Repr

structure Exit where
  /-- The account belongs to the organization. -/
  managed : Bool := false
  terminate : Bool := false
  self : Bool := false
  expected : Nat := 4
  seen : Seen := {}
  now : Seen := {}
  flags : List Nat := []
  owner : Bool := true
  deriving Repr

def ascending : List (Nat × Nat) → Bool
  | a :: b :: rest => decide (a.1 < b.1) && ascending (b :: rest)
  | _ => true

/-- `PlanOffboarding`, with the digest of `HandoverDigest` as what it stands for: the list that was read. -/
def exit_ (e : Exit) : Except Refusal End :=
  if e.managed = true ∨ (e.terminate = true ∧ e.self = true) then .error .conditions
  else if 500 < e.now.items.length then .error .open_
  else if ascending e.now.items = false ∨ e.now.items.any (·.2 == 0) = true then .error .invalid
  else if e.seen ≠ e.now ∨ e.flags ≠ e.now.items.map (·.1) then .error .open_
  else if e.expected ≠ e.now.revision then .error .conflict
  else
    let why : End := if e.self then .left else .offboarded
    match refusal e.now.state .ended .manager { protected_ := e.owner, why } with
    | none => .ok why
    | some r => .error (ofMove r)

/-- Nothing ends on an old list: every item that exists now was read, and each one was confirmed by its name. -/
@[rule "B-BR-EMP-80" "B-BR-EMP-81"]
theorem an_access_ends_only_with_every_item_confirmed (e : Exit) (why : End) (h : exit_ e = .ok why) :
    e.seen = e.now ∧ e.flags = e.now.items.map (·.1) ∧ e.now.items.length ≤ 500 ∧ e.managed = false := by
  unfold exit_ at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i kind few _ read
    simp only [not_or, Decidable.not_not, Bool.not_eq_true] at read kind
    exact ⟨read.1, read.2, by omega, kind.1⟩

/-- Who leaves by himself never dismisses the person, and the company keeps an owner in every case. -/
@[rule "B-BR-EMP-80" "B-BR-EMP-81"]
theorem leaving_dismisses_nobody_and_keeps_an_owner (e : Exit) (why : End) (h : exit_ e = .ok why) :
    (e.self = true → e.terminate = false ∧ why = .left) ∧ (e.self = false → why = .offboarded)
      ∧ e.now.state ≠ .ended ∧ (e.now.state ≠ .invited → e.owner = true) := by
  unfold exit_ at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i kind _ _ _ _
    simp only [not_or, not_and, Bool.not_eq_true] at kind
    simp only at h
    split at h
    · rename_i moved
      simp only [Except.ok.injEq] at h
      subst h
      refine ⟨fun s => ⟨?_, by simp [s]⟩, fun s => by simp [s], ?_, ?_⟩
      · cases t : e.terminate
        · rfl
        · have := kind.2 t; simp [s] at this
      · intro s; simp [s, refusal] at moved
      · intro s
        cases st : e.now.state <;> cases o : e.owner <;> simp_all [refusal]
    · simp at h

/-! ### Invitations -/

inductive Invitation | pending | expired | revoked | superseded | accepted | declined
  deriving DecidableEq, Repr

namespace Invitation
def all : List Invitation := [.pending, .expired, .revoked, .superseded, .accepted, .declined]
def code : Invitation → String
  | pending => "PENDING" | expired => "EXPIRED" | revoked => "REVOKED" | superseded => "SUPERSEDED"
  | accepted => "ACCEPTED" | declined => "DECLINED"
end Invitation

def day : Nat := 24 * 60 * 60

/-- `RehydrateInvitation` and `UsableAt`. Times are seconds; `created` is the time of the server. -/
def usable (state : Invitation) (created : Nat) (days attempts : Int) (now : Nat) : Bool :=
  decide (0 ≤ attempts ∧ attempts ≤ 5) && decide (1 ≤ days ∧ days ≤ 30) && state == .pending
    && decide (created ≤ now) && decide (now < created + days.toNat * day)

/-- A code works only while it waits, never after its last day and never after thirty days. -/
@[rule "B-BR-EMP-74" "B-BR-EMP-76"]
theorem a_code_never_works_after_its_time (state : Invitation) (created : Nat) (days attempts : Int) (now : Nat)
    (h : usable state created days attempts now = true) :
    state = .pending ∧ created ≤ now ∧ now < created + days.toNat * 86400 ∧ now < created + 30 * 86400 := by
  simp only [usable, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at h
  obtain ⟨⟨⟨⟨_, days_⟩, waits⟩, after⟩, before⟩ := h
  have seconds : day = 86400 := by decide
  rw [seconds] at before
  have most : days.toNat ≤ 30 := by omega
  refine ⟨waits, after, before, ?_⟩
  exact Nat.lt_of_lt_of_le before (Nat.add_le_add_left (Nat.mul_le_mul_right _ most) _)

inductive Waiting | waiting | active | rejected | expired | cancelled
  deriving DecidableEq, Repr

namespace Waiting
def all : List Waiting := [.waiting, .active, .rejected, .expired, .cancelled]
def code : Waiting → String
  | waiting => "WAITING" | active => "ACTIVE" | rejected => "REJECTED" | expired => "EXPIRED" | cancelled => "ENDED"
end Waiting

/-- `CanConfirmAt`. -/
def confirmable (state : Waiting) (accepted now : Nat) : Bool :=
  state == .waiting && decide (accepted ≤ now) && decide (now < accepted + 7 * day)

/-- After seven days, to the second, a manager confirms nobody. -/
@[rule "B-BR-EMP-77"]
theorem nobody_is_confirmed_after_seven_days (state : Waiting) (accepted now : Nat)
    (h : confirmable state accepted now = true) : state = .waiting ∧ accepted ≤ now ∧ now < accepted + 604800 := by
  simp only [confirmable, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at h
  have before := h.2
  unfold day at before
  exact ⟨h.1.1, h.1.2, by omega⟩

/-- The roles that an invitation can bring. The last two are not for an invitation. -/
def invited : List String :=
  ["OWNER", "ADMIN", "FLEET_MANAGER", "SUPERVISOR", "FINANCE", "APPROVER", "DRIVER", "OPERATIONS_STAFF", "AUDITOR",
   "DATA_MANAGER"]

structure Given where
  role : String
  scope : String
  deriving DecidableEq, Repr

def Given.good (g : Given) : Bool :=
  (g.scope == "ORG" || g.scope == "SELF") && invited.contains g.role && (g.role != "OWNER" || g.scope == "ORG")

def Given.plain (g : Given) : Bool := g.role == "DRIVER" || g.role == "OPERATIONS_STAFF"

/-- `InvitationNeedsConfirmation`; nothing is a refusal. -/
def needsManager (grants : List Given) (company : Bool) : Option Bool :=
  if grants.length < 1 ∨ 10 < grants.length ∨ grants.all Given.good = false ∨ ¬ grants.Nodup then none
  else some (company || grants.any fun g => !g.plain)

/-- Who comes in with any other role than driver or operations waits for a manager, whatever else is in the list,
and the switch of the company only asks for more. -/
@[rule "B-BR-EMP-77"]
theorem any_other_role_waits_for_a_manager (grants : List Given) (company : Bool) (g : Given) (given : g ∈ grants)
    (other : g.role ≠ "DRIVER" ∧ g.role ≠ "OPERATIONS_STAFF") : needsManager grants company ≠ some false := by
  unfold needsManager
  split
  · simp
  · have : grants.any (fun g => !g.plain) = true :=
      List.any_eq_true.mpr ⟨g, given, by simp [Given.plain, other.1, other.2]⟩
    simp [this]

/-- Nobody comes in without a manager when the company asks for one. -/
@[rule "B-BR-EMP-77"]
theorem the_company_can_ask_for_a_manager_always (grants : List Given) : needsManager grants true ≠ some false := by
  unfold needsManager; split <;> simp

/-! ### Devices -/

structure Slot where
  member : State := .active
  proof : Bool := true
  managed : Bool := false
  limit : Int := 3
  deriving Repr

/-- `EnrollDevice`. -/
def enrols (s : Slot) (count : Int) : Bool :=
  s.member == .active && s.proof && decide (0 ≤ count) && decide (1 ≤ s.limit) && decide (s.limit ≤ 5)
    && decide (count < s.limit) && (!s.managed || s.limit == 1)

inductive DeviceAct | enrol (s : Slot) | revoke
  deriving Repr

def devices (count : Nat) : DeviceAct → Nat
  | .enrol s => if enrols s count then count + 1 else count
  | .revoke => count - 1

/-- Enrol and revoke in any order: a member never has more than five devices. -/
@[rule "B-BR-EMP-87"]
theorem a_member_never_has_more_than_five_devices (acts : List DeviceAct) (count : Nat) (h : count ≤ 5) :
    acts.foldl devices count ≤ 5 := by
  induction acts generalizing count with
  | nil => exact h
  | cons a rest ih =>
    apply ih
    cases a with
    | revoke => simp only [devices]; omega
    | enrol s =>
      simp only [devices]
      split
      · rename_i ok
        simp only [enrols, Bool.and_eq_true, decide_eq_true_eq] at ok
        omega
      · exact h

/-- Only an active member who proved the key gets a device, and an access of the organization has one device. -/
@[rule "B-BR-EMP-42" "B-BR-EMP-87"]
theorem a_device_needs_an_active_member_and_a_proof (s : Slot) (count : Int) (h : enrols s count = true) :
    s.member = .active ∧ s.proof = true ∧ count < s.limit ∧ (s.managed = true → count = 0) := by
  simp only [enrols, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq, Bool.or_eq_true, Bool.not_eq_true'] at h
  obtain ⟨⟨⟨⟨⟨⟨a, b⟩, c⟩, _⟩, _⟩, d⟩, e⟩ := h
  refine ⟨a, b, d, fun m => ?_⟩
  rcases e with e | e
  · simp [m] at e
  · omega

inductive Class | lost | accessEnded | unknown
  deriving DecidableEq, Repr

namespace Class
def all : List Class := [.lost, .accessEnded, .unknown]
def code : Class → String | lost => "LOST_OR_COMPROMISED" | accessEnded => "ACCESS_ENDED" | unknown => ""
end Class

structure Device where
  /-- Why it was revoked; nothing while it works. -/
  revoked : Option Class := none
  revision : Nat := 4
  deriving DecidableEq, Repr

/-- `DeviceEnrollment.Transition`; `enrolled` asks for a device that works. -/
def Device.move (d : Device) (expected : Nat) (enrolled : Bool) (why : Class) : Except String Device :=
  if expected ≠ d.revision then .error "conflict"
  else if d.revision = lastRevision then .error "revision"
  else if d.revoked.isSome then .error "revoked"
  else if enrolled then .error "transition"
  else if why = .unknown then .error "conditions"
  else .ok ⟨some why, d.revision + 1⟩

/-- A revoked device never works again, and why it was revoked is never changed. -/
@[rule "B-BR-EMP-42" "B-BR-EMP-88"]
theorem a_revoked_device_never_works_again (d : Device) (h : d.revoked.isSome = true)
    (moves : List (Nat × Bool × Class)) :
    moves.foldl (fun d m => match d.move m.1 m.2.1 m.2.2 with | .ok next => next | .error _ => d) d = d := by
  induction moves with
  | nil => rfl
  | cons m rest ih =>
    have refused : ∀ next, d.move m.1 m.2.1 m.2.2 ≠ .ok next := by
      intro next
      unfold Device.move
      simp only [h, ↓reduceIte]
      split <;> (try split) <;> simp
    rw [List.foldl_cons]
    split
    · rename_i next ok; exact absurd ok (refused next)
    · exact ih

/-! ### References to accounts -/

inductive Proof | accountKey | emailCode | linkedProvider | deviceKey | unknown
  deriving DecidableEq, Repr

namespace Proof
def all : List Proof := [.accountKey, .emailCode, .linkedProvider, .deviceKey, .unknown]
def code : Proof → String
  | accountKey => "ACCOUNT_KEY" | emailCode => "EMAIL_CODE" | linkedProvider => "LINKED_PROVIDER"
  | deviceKey => "ENROLLED_DEVICE_KEY" | unknown => "PASSWORD"
end Proof

/-- `Credential`: why a reference is refused, or nothing. `home` is the company that a managed account belongs to. -/
def credential (managed home : Bool) (kind : Proof) : String :=
  if managed ∧ home = false then "scope"
  else if kind = .unknown then "invalid"
  else if managed ∧ kind ≠ .deviceKey then "invalid"
  else ""

/-- An account of an organization is a reference only there and only by its device; a personal one works everywhere. -/
@[rule "B-BR-EMP-40" "B-BR-EMP-42"]
theorem a_managed_account_stays_in_its_company (managed home : Bool) (kind : Proof) :
    credential managed home kind = "" ↔
      kind ≠ .unknown ∧ (managed = true → home = true ∧ kind = .deviceKey) := by
  cases managed <;> cases home <;> cases kind <;> simp [credential]

/-! ### Cases -/

def workerJson (w : Except Refusal Worker) : Json := match w with
  | .ok w => Json.mkObj [("refusal", ""), ("state", w.state.code), ("merged", w.merged), ("revision", w.revision)]
  | .error e => Json.mkObj [("refusal", e.code), ("state", ""), ("merged", false), ("revision", 0)]

def workers : List Worker :=
  [{}, { state := .inactive }, { state := .terminated }, { state := .terminated, merged := true }]

def employeeCases : Array Json := Id.run do
  let mut out := #[]
  let add (w : Worker) (expected : Nat) (to : Employee) (c : Checks) : Json :=
    vector (Json.mkObj [("state", w.state.code), ("merged", w.merged), ("revision", w.revision),
      ("expected", expected), ("to", to.code), ("owner", c.owner), ("reviewed", c.reviewed), ("reason", c.reason)])
      (workerJson (w.move expected to c))
  for w in workers do
    for to in Employee.all do
      for c in [({} : Checks), { owner := false }, { reviewed := false }, { reason := false }] do
        out := out.push (add w 4 to c)
      out := out.push (add w 3 to {})
      out := out.push (add w 5 to {})
      out := out.push (add { w with revision := lastRevision } lastRevision to {})
  return out

def rehireCases : Array Json := Id.run do
  let mut out := #[]
  for w in workers do
    for expected in ([3, 4, 5] : List Nat) do
      for live in ([-1, 0, 1, 2] : List Int) do
        for reason in [true, false] do
          out := out.push (vector (Json.mkObj [("state", w.state.code), ("merged", w.merged), ("revision", w.revision),
            ("expected", expected), ("live", toJson live), ("reason", reason)])
            (workerJson (w.rehire expected live reason)))
  return out

def joinCases : Array Json := Id.run do
  let mut out := #[]
  let add (j : Join) : Json :=
    vector (Json.mkObj [("same", j.same), ("source", j.source.state.code), ("sourceMerged", j.source.merged),
      ("sourceRevision", j.source.revision), ("survivor", j.survivor.state.code),
      ("survivorMerged", j.survivor.merged), ("survivorRevision", j.survivor.revision),
      ("expectedSource", j.expectedSource), ("expectedSurvivor", j.expectedSurvivor),
      ("sourceLive", toJson j.sourceLive), ("survivorLive", toJson j.survivorLive), ("teams", toJson j.teams),
      ("reason", j.reason)]) (workerJson (join j))
  for source in workers do
    for survivor in workers do
      for teams in ([0, 1] : List Int) do
        out := out.push (add { source, survivor, teams })
  for teams in ([-1, 499, 500, 501] : List Int) do
    out := out.push (add { teams })
  for live in ([-1, 0, 1, 2] : List Int) do
    out := out.push (add { sourceLive := live })
    out := out.push (add { survivorLive := live })
  for revision in [3, 5] do
    out := out.push (add { expectedSource := revision })
    out := out.push (add { expectedSurvivor := revision })
  out := out.push (add { reason := false })
  out := out.push (add { same := true })
  out := out.push (add { source := { revision := lastRevision }, expectedSource := lastRevision })
  return out

def optional (value : Option Nat) : Json := match value with | none => .null | some n => toJson n

def liveCases : Array Json := Id.run do
  let mut out := #[]
  let add (periods : List Period) : Json :=
    vector (Json.arr (periods.map fun p => Json.mkObj [("person", p.person), ("account", optional p.account),
      ("state", p.state.code)]).toArray) (toJson (liveOk periods))
  out := out.push (add [])
  for a in State.all do
    for b in State.all do
      for (person, account) in [(1, some 1), (1, some 2), (2, some 1), (2, some 2)] do
        out := out.push (add [⟨1, some 1, a⟩, ⟨person, account, b⟩])
  out := out.push (add [⟨1, none, .invited⟩, ⟨2, none, .invited⟩])
  out := out.push (add [⟨1, none, .invited⟩, ⟨1, some 1, .active⟩])
  out := out.push (add [⟨1, some 1, .ended⟩, ⟨1, some 1, .ended⟩, ⟨1, some 1, .active⟩])
  out := out.push (add [⟨1, some 1, .active⟩, ⟨2, some 2, .active⟩, ⟨3, some 1, .suspended⟩])
  return out

def orderCases : Array Json := Id.run do
  let mut out := #[]
  let add (o : Order) : Json :=
    vector (Json.mkObj [("suspend", o.suspend), ("self", o.self), ("state", o.state.code), ("held", o.held.code),
      ("same", o.same), ("reason", o.reason), ("employee", o.employee.code), ("live", toJson o.live),
      ("owner", o.owner)]) (toJson ((order o).map Refusal.code |>.getD ""))
  for suspend in [true, false] do
    for state in State.all do
      for employee in Employee.all do
        for owner in [true, false] do
          out := out.push (add { suspend, state, employee, owner })
      for o in [({ suspend, state, self := true } : Order), { suspend, state, reason := false },
          { suspend, state, same := false }, { suspend, state, held := .inactivity },
          { suspend, state, held := .inactivity, employee := .inactive }] do
        out := out.push (add o)
      for live in ([-1, 0, 1, 2] : List Int) do
        out := out.push (add { suspend, state, live })
  return out

def Seen.json (s : Seen) : Json :=
  Json.mkObj [("revision", s.revision), ("state", s.state.code), ("employeeRevision", s.employeeRevision),
    ("employee", s.employee.code), ("items", Json.arr (s.items.map fun (n, r) => Json.arr #[n, r]).toArray)]

def exitCases : Array Json := Id.run do
  let mut out := #[]
  let add (e : Exit) : Json :=
    vector (Json.mkObj [("managed", e.managed), ("terminate", e.terminate), ("self", e.self), ("expected", e.expected),
      ("seen", e.seen.json), ("now", e.now.json), ("flags", Json.arr (e.flags.map (toJson ·)).toArray),
      ("owner", e.owner)])
      (Json.str (match exit_ e with | .ok why => why.code | .error r => r.code))
  for state in State.all do
    for terminate in [true, false] do
      for self in [true, false] do
        for owner in [true, false] do
          let now : Seen := { state, items := [(1, 3)] }
          out := out.push (add { terminate, self, owner, seen := now, now, flags := [1] })
  let now : Seen := { items := [(1, 3), (2, 5)] }
  let base : Exit := { seen := now, now, flags := [1, 2] }
  for e in [base, { base with flags := [] }, { base with flags := [1] }, { base with flags := [2, 1] },
      { base with flags := [1, 2, 3] }, { base with flags := [1, 1] }, { base with managed := true },
      { base with expected := 3 }, { base with seen := { now with revision := 3 } },
      { base with seen := { now with employeeRevision := 6 } }, { base with seen := { now with state := .suspended } },
      { base with seen := { now with employee := .inactive } }, { base with seen := { now with items := [(1, 3)] } },
      { base with seen := { now with items := [(1, 3), (2, 4)] } }, ({} : Exit), { flags := [1] }] do
    out := out.push (add e)
  let many (n : Nat) : Exit :=
    let now : Seen := { items := (List.range n).map fun i => (i + 1, 1) }
    { seen := now, now, flags := now.items.map (·.1) }
  return (out.push (add (many 500))).push (add (many 501))

def invitationCases : Array Json := Id.run do
  let mut out := #[]
  let add (state : Invitation) (days attempts : Int) (now : Nat) : Json :=
    vector (Json.mkObj [("state", state.code), ("created", 1000), ("days", toJson days), ("attempts", toJson attempts),
      ("now", now)]) (toJson (usable state 1000 days attempts now))
  for state in Invitation.all do
    for now in [999, 1000, 1000 + 7 * day - 1, 1000 + 7 * day] do
      out := out.push (add state 7 0 now)
  for days in ([1, 30] : List Int) do
    for now in [1000 + days.toNat * day - 1, 1000 + days.toNat * day, 1000 + days.toNat * day + 1] do
      out := out.push (add .pending days 0 now)
  for days in ([-1, 0, 31] : List Int) do
    out := out.push (add .pending days 0 1000)
  for attempts in ([-1, 4, 5, 6] : List Int) do
    out := out.push (add .pending 7 attempts 1000)
  return out

def confirmCases : Array Json := Id.run do
  let mut out := #[]
  for state in Waiting.all do
    for now in [999, 1000, 1000 + 7 * day - 1, 1000 + 7 * day, 1000 + 7 * day + 1] do
      out := out.push (vector (Json.mkObj [("state", state.code), ("accepted", 1000), ("now", now)])
        (toJson (confirmable state 1000 now)))
  return out

def grantCases : Array Json := Id.run do
  let mut out := #[]
  let add (grants : List Given) (company : Bool) : Json :=
    vector (Json.mkObj [("grants", Json.arr (grants.map fun g =>
      Json.mkObj [("role", g.role), ("scope", g.scope)]).toArray), ("company", company)])
      (match needsManager grants company with | none => "refused" | some true => "manager" | some false => "alone")
  for role in invited ++ ["STATION_ADMIN", ""] do
    for scope in ["ORG", "SELF", "UNIT"] do
      out := out.push (add [⟨role, scope⟩] false)
    out := out.push (add [⟨"DRIVER", "SELF"⟩, ⟨role, "ORG"⟩] false)
  for company in [true, false] do
    out := out.push (add [] company)
    out := out.push (add [⟨"DRIVER", "SELF"⟩] company)
    out := out.push (add [⟨"DRIVER", "SELF"⟩, ⟨"OPERATIONS_STAFF", "ORG"⟩] company)
    out := out.push (add [⟨"DRIVER", "SELF"⟩, ⟨"DRIVER", "SELF"⟩] company)
    out := out.push (add ((invited.take 10).map (⟨·, "ORG"⟩)) company)
    out := out.push (add ((invited.take 10).map (⟨·, "ORG"⟩) ++ [⟨"DRIVER", "SELF"⟩]) company)
  return out

def enrolCases : Array Json := Id.run do
  let mut out := #[]
  let add (s : Slot) (count : Int) : Json :=
    vector (Json.mkObj [("member", s.member.code), ("proof", s.proof), ("managed", s.managed),
      ("limit", toJson s.limit), ("count", toJson count)]) (toJson (enrols s count))
  for managed in [true, false] do
    for limit in ([0, 1, 3, 5, 6] : List Int) do
      for count in ([-1, 0, 1, 2, 3, 4, 5] : List Int) do
        out := out.push (add { managed, limit } count)
    for member in State.all do
      for proof in [true, false] do
        out := out.push (add { member, proof, managed, limit := 1 } 0)
  return out

def deviceCases : Array Json := Id.run do
  let mut out := #[]
  let add (d : Device) (expected : Nat) (enrolled : Bool) (why : Class) : Json :=
    vector (Json.mkObj [("revoked", ((d.revoked.map Class.code).getD "")), ("revision", d.revision),
      ("expected", expected), ("enrolled", enrolled), ("why", why.code)])
      (match d.move expected enrolled why with
        | .ok next => Json.mkObj [("refusal", ""), ("revoked", ((next.revoked.map Class.code).getD "")),
            ("revision", next.revision)]
        | .error e => Json.mkObj [("refusal", e), ("revoked", ""), ("revision", 0)])
  for revoked in [none, some Class.lost, some .accessEnded] do
    for why in Class.all do
      for enrolled in [true, false] do
        for expected in ([3, 4, 5] : List Nat) do
          out := out.push (add { revoked } expected enrolled why)
    out := out.push (add { revoked, revision := lastRevision } lastRevision false .lost)
  return out

def credentialCases : Array Json := Id.run do
  let mut out := #[]
  for managed in [true, false] do
    for home in [true, false] do
      for kind in Proof.all do
        out := out.push (vector (Json.mkObj [("managed", managed), ("home", home), ("kind", kind.code)])
          (credential managed home kind))
  return out

def vectors : List Vectors :=
  [⟨"emp0/employee", ["B-BR-EMP-41"], employeeCases⟩, ⟨"emp0/rehire", ["B-BR-EMP-82"], rehireCases⟩,
   ⟨"emp0/join", ["B-BR-EMP-83", "B-BR-EMP-84"], joinCases⟩, ⟨"emp0/live-memberships", ["B-BR-EMP-41"], liveCases⟩,
   ⟨"emp0/manager-order", ["B-BR-EMP-78", "B-BR-EMP-79"], orderCases⟩,
   ⟨"emp0/exit", ["B-BR-EMP-80", "B-BR-EMP-81"], exitCases⟩,
   ⟨"emp0/invitation-time", ["B-BR-EMP-74", "B-BR-EMP-76"], invitationCases⟩,
   ⟨"emp0/confirmation-time", ["B-BR-EMP-77"], confirmCases⟩, ⟨"emp0/invitation-roles", ["B-BR-EMP-77"], grantCases⟩,
   ⟨"emp0/device-enrol", ["B-BR-EMP-42", "B-BR-EMP-87"], enrolCases⟩,
   ⟨"emp0/device-revoke", ["B-BR-EMP-42", "B-BR-EMP-88"], deviceCases⟩,
   ⟨"emp0/credential", ["B-BR-EMP-40", "B-BR-EMP-42"], credentialCases⟩]

end Abastevo.Emp0Membership

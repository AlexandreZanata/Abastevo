import Abastevo.Rules.CoreNames
import Abastevo.Rules.Emp3Logbook

/-! The missions of a company (`docs/enterprise/contract.md`, B-BR-EMP-353 to 356, 381, 382 and 387). The table is the
one that B-BR-EMP-413 gave to the product later: every refused move is `INVALID_TRANSITION`, where B-BR-EMP-353 and 381
still write `UNSUPPORTED_COMMAND` for the moves of the linked trip. -/

namespace Abastevo.Emp3Mission

open Lean Emp3Trip
open Emp3Logbook (validText)

/-! ### The table -/

inductive State | draft | planned | assigned | accepted | declined | inProgress | completed | cancelled
  deriving DecidableEq

def State.code : State → String
  | draft => "DRAFT" | planned => "PLANNED" | assigned => "ASSIGNED" | accepted => "ACCEPTED" | declined => "DECLINED"
  | inProgress => "IN_PROGRESS" | completed => "COMPLETED" | cancelled => "CANCELLED"

def State.terminal : State → Bool | completed | cancelled => true | _ => false

inductive Command | plan | assign | accept | decline | start | complete | cancel
  deriving DecidableEq

def Command.code : Command → String
  | plan => "PLAN" | assign => "ASSIGN" | accept => "ACCEPT" | decline => "DECLINE" | start => "START"
  | complete => "COMPLETE" | cancel => "CANCEL"

inductive Refusal | scope | invalid | forbidden | conflict | transition | unsupported
  deriving DecidableEq

def Refusal.code : Refusal → String
  | scope => "SCOPE" | invalid => "INVALID" | forbidden => "FORBIDDEN" | conflict => "CONFLICT"
  | transition => "INVALID_TRANSITION" | unsupported => "UNSUPPORTED_COMMAND"

/-- `trip.MissionTransition`; every refusal is `INVALID_TRANSITION`. -/
def table : State → Command → Option State
  | .completed, _ | .cancelled, _ => none
  | .inProgress, .complete => some .completed
  | .inProgress, .cancel => some .cancelled
  | .inProgress, _ => none
  | .accepted, .start => some .inProgress
  | _, .start | _, .complete | .accepted, .plan => none
  | _, .plan => some .planned
  | .assigned, .accept => some .accepted
  | .assigned, .decline => some .declined
  | _, .accept | _, .decline => none
  | _, .assign => some .assigned
  | _, .cancel => some .cancelled

/-! ### The orders of the planner and of the assignee -/

inductive Kind | plan | assign | respond | cancel | vehicle
  deriving DecidableEq

def Kind.code : Kind → String
  | plan => "PLAN" | assign => "ASSIGN" | respond => "RESPOND" | cancel => "CANCEL" | vehicle => "VEHICLE"

structure Order where
  kind : Kind
  organization : Nat := 1
  /-- The membership that is named by an assignment or that answers. -/
  member : Member := ⟨1, 1⟩
  employee : Member := ⟨1, 1⟩
  vehicle : Member := ⟨1, 1⟩
  response : String := ""
  /-- The reason; for a plan, its whole content. -/
  reason : Text := .good
  expected : Int
  deriving DecidableEq

structure Answer where
  accepted : Bool
  member : Nat
  deriving DecidableEq

structure Mission where
  organization : Nat
  unit : Nat
  /-- 0 when it names none. -/
  vehicle : Nat
  state : State
  revision : Nat
  /-- The membership and the employee. -/
  assignee : Option (Nat × Nat)
  answer : Option Answer
  deriving DecidableEq

def Member.fault (m : Member) (organization : Nat) : Option Refusal :=
  if m.id = 0 then some .invalid else if m.organization ≠ organization then some .scope else none

/-- What is wrong with the order itself, before the mission is looked at. -/
def Order.fault (o : Order) (organization : Nat) : Option Refusal := match o.kind with
  | .plan | .cancel => if o.reason = .good then none else some .invalid
  | .assign => (Member.fault o.employee organization).or (Member.fault o.member organization)
  | .vehicle => (Member.fault o.vehicle organization).or (if o.reason = .good then none else some .invalid)
  | .respond => (Member.fault o.member organization).or
      (if (o.response = "ACCEPT" ∧ o.reason = .absent) ∨ (o.response = "DECLINE" ∧ o.reason = .good) then none
        else some .invalid)

/-- Where the order leads, or why the state does not admit it. -/
def moved (s : State) (o : Order) : Except Refusal State :=
  let of (c : Command) : Except Refusal State := match table s c with | some t => .ok t | none => .error .transition
  match o.kind with
  | .plan => of .plan
  | .assign => of .assign
  | .cancel => of .cancel
  | .respond => of (if o.response = "DECLINE" then .decline else .accept)
  | .vehicle => if s.terminal = true ∨ s = .draft then .error .transition
      else if s = .inProgress then .error .unsupported else .ok s

/-- The order names what the mission already has. -/
def again (m : Mission) (o : Order) : Bool := match o.kind with
  | .assign => (m.state = .assigned || m.state = .accepted) && m.assignee.any (fun a => a.1 = o.member.id)
  | .vehicle => m.vehicle = o.vehicle.id
  | _ => false

/-- `Mission.Plan`, `Assign`, `Respond`, `Cancel` and `ChangeVehicle`: the first check that fails. -/
def refuse (m : Mission) (o : Order) : Option Refusal :=
  if o.organization ≠ m.organization then some .scope
  else match o.fault m.organization with
    | some fault => some fault
    | none =>
      if o.expected < 1 then some .invalid
      else if o.kind = .respond ∧ m.assignee.map (·.1) ≠ some o.member.id then some .forbidden
      else if o.expected ≠ m.revision then some .conflict
      else match moved m.state o with
        | .error e => some e
        | .ok _ => if again m o = true then some .transition else none

def written (m : Mission) (o : Order) : Mission :=
  let n := { m with state := match moved m.state o with | .ok s => s | .error _ => m.state,
                    revision := m.revision + 1 }
  match o.kind with
  | .plan => { n with assignee := none, answer := none }
  | .assign => { n with assignee := some (o.member.id, o.employee.id), answer := none }
  | .respond => { n with answer := some ⟨o.response = "ACCEPT", o.member.id⟩ }
  | .cancel => n
  | .vehicle => { n with vehicle := o.vehicle.id }

def apply (m : Mission) (o : Order) : Except Refusal Mission := match refuse m o with
  | some r => .error r
  | none => .ok (written m o)

def step (m : Mission) (o : Order) : Mission := match apply m o with | .ok n => n | .error _ => m
def run (m : Mission) (orders : List Order) : Mission := orders.foldl step m

/-- A mission as it is created. -/
def created (organization unit vehicle : Nat) : Mission := ⟨organization, unit, vehicle, .draft, 1, none, none⟩

/-! ### What an accepted order needed and what it did -/

theorem accepted (m n : Mission) (o : Order) (h : apply m o = .ok n) :
    n = written m o ∧ o.organization = m.organization ∧ o.fault m.organization = none ∧ o.expected = m.revision ∧
      (o.kind = .respond → m.assignee.map (·.1) = some o.member.id) ∧ moved m.state o = .ok n.state ∧
      again m o = false := by
  unfold apply at h
  split at h
  · simp at h
  · rename_i free
    simp only [Except.ok.injEq] at h
    unfold refuse at free
    split at free
    · simp at free
    split at free
    · simp at free
    split at free
    · simp at free
    split at free
    · simp at free
    split at free
    · simp at free
    split at free
    · simp at free
    rename_i a _ b _ c d _ s moves
    split at free
    · simp at free
    rename_i e
    refine ⟨h.symm, Decidable.not_not.mp a, b, Decidable.not_not.mp d, fun k => ?_, ?_, by simpa using e⟩
    · simp only [not_and, k, true_implies, Decidable.not_not, ne_eq] at c; exact c
    · rw [← h, moves]; unfold written; cases o.kind <;> simp [moves]

/-- What every stored mission is: only a new one is a draft, and the state says whether somebody was named and what
that member answered. The restore of a stored mission demands the same. -/
def Sound (m : Mission) : Prop :=
  (m.state = .draft ↔ m.revision = 1) ∧
  (∀ a, m.answer = some a → m.assignee.map (·.1) = some a.member) ∧
  (m.state = .draft ∨ m.state = .planned → m.assignee = none ∧ m.answer = none) ∧
  (m.state = .assigned → m.assignee ≠ none ∧ m.answer = none) ∧
  (m.state = .accepted ∨ m.state = .inProgress ∨ m.state = .completed → ∃ a, m.answer = some a ∧ a.accepted = true) ∧
  (m.state = .declined → ∃ a, m.answer = some a ∧ a.accepted = false) ∧ 1 ≤ m.revision

theorem moved_state (s t : State) (o : Order) (h : moved s o = .ok t) :
    s.terminal = false ∧ (match o.kind with
      | .plan => t = .planned ∧ s ≠ .accepted ∧ s ≠ .inProgress
      | .assign => t = .assigned ∧ s ≠ .inProgress
      | .cancel => t = .cancelled
      | .respond => s = .assigned ∧ t = (if o.response = "DECLINE" then .declined else .accepted)
      | .vehicle => t = s ∧ s ≠ .draft ∧ s ≠ .inProgress) := by
  unfold moved at h
  cases k : o.kind <;> simp only [k] at h ⊢
  case respond =>
    by_cases d : o.response = "DECLINE" <;> simp only [d, ite_true, ite_false] at h ⊢ <;>
      cases s <;> simp_all [table, State.terminal]
  all_goals cases s <;> simp_all [table, State.terminal] <;> subst h <;> simp

theorem step_sound (m : Mission) (o : Order) (sound : Sound m) : Sound (step m o) := by
  unfold step
  split
  · rename_i n ok
    obtain ⟨new, _, fault, _, mine, moves, _⟩ := accepted m n o ok
    have to_ := moved_state m.state n.state o moves
    obtain ⟨s1, s2, s3, s4, s5, s6, s7⟩ := sound
    have revision : n.revision = m.revision + 1 := by rw [new]; unfold written; cases o.kind <;> rfl
    have later : ¬n.revision = 1 := by omega
    cases k : o.kind with
    | plan =>
      simp only [k] at to_
      have a : n.assignee = none ∧ n.answer = none := by rw [new]; simp [written, k]
      refine ⟨by simp [to_.2.1, later], ?_, ?_, ?_, ?_, ?_, by omega⟩ <;> simp [to_.2.1, a.1, a.2]
    | assign =>
      simp only [k] at to_
      have a : n.assignee ≠ none ∧ n.answer = none := by rw [new]; simp [written, k]
      refine ⟨by simp [to_.2.1, later], ?_, ?_, ?_, ?_, ?_, by omega⟩ <;> simp [to_.2.1, a.1, a.2]
    | cancel =>
      simp only [k] at to_
      have a : n.assignee = m.assignee ∧ n.answer = m.answer := by rw [new]; simp [written, k]
      refine ⟨by simp [to_.2, later], by rw [a.1, a.2]; exact s2, ?_, ?_, ?_, ?_, by omega⟩ <;> simp [to_.2]
    | respond =>
      simp only [k] at to_
      have a : n.assignee = m.assignee ∧ n.answer = some ⟨o.response = "ACCEPT", o.member.id⟩ := by
        rw [new]; simp [written, k]
      have shape : o.response = "ACCEPT" ∨ o.response = "DECLINE" := by
        simp only [Order.fault, k, Option.or_eq_none_iff] at fault
        have := fault.2; split at this
        · rename_i x; rcases x with x | x
          · exact .inl x.1
          · exact .inr x.1
        · simp at this
      rcases shape with r | r
      · have st : n.state = .accepted := by rw [to_.2.2, r]; simp
        refine ⟨by simp [st, later], ?_, ?_, ?_, ?_, ?_, by omega⟩ <;> simp [st, a.1, a.2, r, mine k]
      · have st : n.state = .declined := by rw [to_.2.2, r]; simp
        refine ⟨by simp [st, later], ?_, ?_, ?_, ?_, ?_, by omega⟩ <;> simp [st, a.1, a.2, r, mine k]
    | vehicle =>
      simp only [k] at to_
      have a : n.assignee = m.assignee ∧ n.answer = m.answer := by rw [new]; simp [written, k]
      refine ⟨by simp [to_.2.1, to_.2.2.1, later], ?_, ?_, ?_, ?_, ?_, by omega⟩ <;>
        simp only [a.1, a.2, to_.2.1] <;> assumption
  · exact sound

/-- Whatever is ordered, the mission stays one that the product can store: the state, the assignee and the answer agree,
and only a new mission is a draft. -/
@[rule "B-BR-EMP-353" "B-BR-EMP-354"]
theorem a_mission_never_contradicts_itself (organization unit vehicle : Nat) (orders : List Order) :
    Sound (run (created organization unit vehicle) orders) := by
  have start : Sound (created organization unit vehicle) := by
    refine ⟨?_, ?_, ?_, ?_, ?_, ?_, ?_⟩ <;> simp [created]
  unfold run
  generalize created organization unit vehicle = m at start
  induction orders generalizing m with
  | nil => exact start
  | cons o rest ih => exact ih (step m o) (step_sound m o start)

/-- An order that is accepted saw the revision that the mission has, and makes it exactly one more. -/
@[rule "B-BR-EMP-353" "B-BR-EMP-381" "B-BR-EMP-387"]
theorem an_accepted_order_is_the_next_revision (m n : Mission) (o : Order) (h : apply m o = .ok n) :
    o.expected = m.revision ∧ n.revision = m.revision + 1 ∧ m.state.terminal = false := by
  obtain ⟨new, _, _, seen, _, moves, _⟩ := accepted m n o h
  refine ⟨seen, by rw [new]; unfold written; cases o.kind <;> rfl, (moved_state _ _ _ moves).1⟩

/-- Of the orders that saw one revision at most one applies, in whatever order they come. -/
@[rule "B-BR-EMP-353"]
theorem of_the_orders_that_saw_one_revision_at_most_one_applies (m : Mission) (orders : List Order)
    (all : ∀ o ∈ orders, o.expected = m.revision) :
    run m orders = m ∨ ∃ o ∈ orders, apply m o = .ok (run m orders) := by
  have stale (n : Mission) (list : List Order) (later : m.revision < n.revision)
      (each : ∀ o ∈ list, o.expected = m.revision) : run n list = n := by
    induction list with
    | nil => rfl
    | cons o rest ih =>
      have : step n o = n := by
        cases r : apply n o with
        | error _ => simp [step, r]
        | ok u =>
          have := (an_accepted_order_is_the_next_revision n u o r).1
          have := each o (by simp)
          omega
      show run (step n o) rest = n
      rw [this]; exact ih fun x inside => each x (List.mem_cons_of_mem _ inside)
  induction orders with
  | nil => exact .inl rfl
  | cons o rest ih =>
    have one : run m (o :: rest) = run (step m o) rest := rfl
    rw [one]
    cases r : apply m o with
    | error _ =>
      have : step m o = m := by simp [step, r]
      rw [this]
      rcases ih fun x inside => all x (List.mem_cons_of_mem _ inside) with same | ⟨x, inside, ok⟩
      · exact .inl same
      · exact .inr ⟨x, List.mem_cons_of_mem _ inside, ok⟩
    | ok n =>
      have : step m o = n := by simp [step, r]
      have next_ := (an_accepted_order_is_the_next_revision m n o r).2.1
      rw [this, stale n rest (by omega) fun x inside => all x (List.mem_cons_of_mem _ inside)]
      exact .inr ⟨o, by simp, r⟩

/-- Neither the planner nor the assignee starts or completes a mission: only its trip does. And what is over stays
over. -/
@[rule "B-BR-EMP-353"]
theorem no_order_starts_a_mission (m : Mission) (orders : List Order) :
    (m.state ≠ .inProgress → m.state ≠ .completed →
      (run m orders).state ≠ .inProgress ∧ (run m orders).state ≠ .completed) ∧
    (m.state.terminal = true → run m orders = m) := by
  constructor
  · intro a b
    unfold run
    induction orders generalizing m with
    | nil => exact ⟨a, b⟩
    | cons o rest ih =>
      have : (step m o).state ≠ .inProgress ∧ (step m o).state ≠ .completed := by
        unfold step; split
        · rename_i n ok
          have to_ := moved_state _ _ _ (accepted m n o ok).2.2.2.2.2.1
          cases k : o.kind <;> simp only [k] at to_
          case plan => simp [to_.2.1]
          case assign => simp [to_.2.1]
          case cancel => simp [to_.2]
          case respond => rw [to_.2.2]; split <;> simp
          case vehicle => rw [to_.2.1]; exact ⟨a, b⟩
        · exact ⟨a, b⟩
      exact ih (step m o) this.1 this.2
  · intro over
    induction orders with
    | nil => rfl
    | cons o rest ih =>
      have : step m o = m := by
        cases r : apply m o with
        | error _ => simp [step, r]
        | ok n => have := (an_accepted_order_is_the_next_revision m n o r).2.2; simp [over] at this
      show run (step m o) rest = m
      rw [this]; exact ih

/-! ### Assignment, answer, plan and vehicle -/

/-- An assignment names one member and waits for the answer of that member; what was answered before does not count for
the new one. While somebody has the mission it must be somebody else. -/
@[rule "B-BR-EMP-355"]
theorem an_assignment_waits_for_the_new_member (m n : Mission) (o : Order) (kind : o.kind = .assign)
    (h : apply m o = .ok n) :
    n.state = .assigned ∧ n.assignee = some (o.member.id, o.employee.id) ∧ n.answer = none ∧
      (m.state = .assigned ∨ m.state = .accepted → m.assignee.map (·.1) ≠ some o.member.id) ∧
      n.vehicle = m.vehicle := by
  obtain ⟨new, _, _, _, _, moves, other⟩ := accepted m n o h
  have to_ := moved_state _ _ _ moves
  simp only [kind] at to_
  refine ⟨to_.2.1, by rw [new]; simp [written, kind], by rw [new]; simp [written, kind], fun held same => ?_,
    by rw [new]; simp [written, kind]⟩
  have : (decide (m.state = .assigned) || decide (m.state = .accepted)) = true := by simpa using held
  simp only [again, kind, this, Bool.true_and, Option.any_eq_false, decide_eq_false_iff_not] at other
  rw [Option.map_eq_some_iff] at same
  obtain ⟨a, is, eq⟩ := same
  exact other a is eq

/-- The one who declined may be named again. -/
@[rule "B-BR-EMP-355"]
theorem who_declined_may_be_named_again (m : Mission) (o : Order) (kind : o.kind = .assign)
    (state : m.state = .draft ∨ m.state = .planned ∨ m.state = .declined) (own : o.organization = m.organization)
    (shape : o.fault m.organization = none) (seen : o.expected = m.revision) (positive : 1 ≤ m.revision) :
    refuse m o = none := by
  unfold refuse
  rw [ite_eq_right (by simp [own]), shape]
  have moves : moved m.state o = .ok .assigned := by
    rcases state with s | s | s <;> simp [moved, kind, s, table]
  have free : again m o = false := by rcases state with s | s | s <;> simp [again, kind, s]
  simp [kind, seen, moves, free]; omega

/-- Only the current assignee answers, and nobody else learns whether the mission was already answered, reassigned or
cancelled: the refusal is the same whatever its state and its revision. -/
@[rule "B-BR-EMP-356"]
theorem only_the_assignee_answers (m n : Mission) (o : Order) (kind : o.kind = .respond)
    (a : m.assignee.map (·.1) ≠ some o.member.id) (b : n.assignee.map (·.1) ≠ some o.member.id)
    (same : m.organization = n.organization) : refuse m o = refuse n o ∧ refuse m o ≠ none := by
  constructor
  · unfold refuse; rw [same]; simp only [kind, a, b, true_and, ne_eq, not_false_eq_true, ite_true]
  · unfold refuse; simp only [kind, a, true_and, ne_eq, not_false_eq_true, ite_true]
    repeat' split
    all_goals simp

/-- An answer counts once: accepted without a reason, declined with one, only while it is awaited. The mission keeps the
assignee and the vehicle. -/
@[rule "B-BR-EMP-356"]
theorem an_answer_counts_once (m n : Mission) (o : Order) (kind : o.kind = .respond) (h : apply m o = .ok n) :
    m.state = .assigned ∧ n.assignee = m.assignee ∧ n.vehicle = m.vehicle ∧
      ((o.response = "ACCEPT" ∧ o.reason = .absent ∧ n.state = .accepted) ∨
        (o.response = "DECLINE" ∧ o.reason = .good ∧ n.state = .declined)) ∧
      ∀ later : Order, later.kind = .respond → apply n later ≠ .ok (written n later) := by
  obtain ⟨new, _, fault, _, _, moves, _⟩ := accepted m n o h
  have to_ := moved_state _ _ _ moves
  simp only [kind] at to_
  simp only [Order.fault, kind, Option.or_eq_none_iff] at fault
  have shape := fault.2
  split at shape
  · rename_i x
    refine ⟨to_.2.1, by rw [new]; simp [written, kind], by rw [new]; simp [written, kind], ?_, ?_⟩
    · rcases x with x | x
      · exact .inl ⟨x.1, x.2, by rw [to_.2.2, x.1]; simp⟩
      · exact .inr ⟨x.1, x.2, by rw [to_.2.2, x.1]; simp⟩
    · intro later k ok
      have := moved_state _ _ _ (accepted n _ later ok).2.2.2.2.2.1
      simp only [k] at this
      have waiting := this.2.1
      rw [to_.2.2] at waiting; split at waiting <;> simp at waiting
  · simp at shape

/-- A new plan withdraws the assignment and the answer, and nothing else; an accepted plan is never rewritten. An
answer that was already on its way finds nobody assigned and is refused. -/
@[rule "B-BR-EMP-381"]
theorem a_new_plan_withdraws_the_assignment (m n : Mission) (o : Order) (kind : o.kind = .plan)
    (h : apply m o = .ok n) :
    n = { m with state := .planned, revision := m.revision + 1, assignee := none, answer := none } ∧
      (m.state = .draft ∨ m.state = .planned ∨ m.state = .assigned ∨ m.state = .declined) ∧
      ∀ late : Order, late.kind = .respond → late.organization = m.organization →
        late.fault m.organization = none → 1 ≤ late.expected → refuse n late = some .forbidden := by
  obtain ⟨new, _, _, _, _, moves, _⟩ := accepted m n o h
  have to_ := moved_state _ _ _ moves
  simp only [kind] at to_
  have eq : n = { m with state := .planned, revision := m.revision + 1, assignee := none, answer := none } := by
    rw [new] at to_ ⊢; have := to_.2.1; simp only [written, kind] at this ⊢; rw [this]
  refine ⟨eq, ?_, fun late k own shape positive => ?_⟩
  · cases s : m.state <;> simp_all [State.terminal]
  · rw [eq]
    unfold refuse
    simp only [own, shape, k, ne_eq, not_true_eq_false, ite_false]
    rw [ite_eq_right (by omega)]; simp

/-- A change of vehicle changes the vehicle and the revision, and only of a mission that was planned and is not on the
road or over. It is another vehicle, and an answer to the earlier revision is stale. -/
@[rule "B-BR-EMP-387"]
theorem a_vehicle_change_changes_only_the_vehicle (m n : Mission) (o : Order) (kind : o.kind = .vehicle)
    (h : apply m o = .ok n) :
    n = { m with vehicle := o.vehicle.id, revision := m.revision + 1 } ∧ o.vehicle.id ≠ m.vehicle ∧ o.reason = .good ∧
      (m.state = .planned ∨ m.state = .assigned ∨ m.state = .accepted ∨ m.state = .declined) ∧
      ∀ late : Order, late.expected = m.revision → apply n late ≠ .ok (written n late) := by
  obtain ⟨new, _, fault, seen, _, moves, other⟩ := accepted m n o h
  have to_ := moved_state _ _ _ moves
  simp only [kind] at to_
  have eq : n = { m with vehicle := o.vehicle.id, revision := m.revision + 1 } := by
    rw [new] at to_ ⊢; have := to_.2.1; simp only [written, kind] at this ⊢; rw [this]
  refine ⟨eq, ?_, ?_, ?_, fun late old ok => ?_⟩
  · simp only [again, kind, decide_eq_false_iff_not] at other; exact fun e => other e.symm
  · simp only [Order.fault, kind, Option.or_eq_none_iff] at fault
    have := fault.2; split at this
    · assumption
    · simp at this
  · cases s : m.state <;> simp_all [State.terminal]
  · have := (an_accepted_order_is_the_next_revision n _ late ok).1
    rw [eq] at this; simp only at this; omega

/-- The unit never changes and the vehicle only by its own order. -/
@[rule "B-BR-EMP-354"]
theorem the_unit_never_changes (m : Mission) (orders : List Order) :
    (run m orders).organization = m.organization ∧ (run m orders).unit = m.unit ∧
      ((∀ o ∈ orders, o.kind ≠ .vehicle) → (run m orders).vehicle = m.vehicle) := by
  have one (n : Mission) (o : Order) : (step n o).organization = n.organization ∧ (step n o).unit = n.unit ∧
      (o.kind ≠ .vehicle → (step n o).vehicle = n.vehicle) := by
    unfold step apply
    split
    · rename_i u ok
      split at ok
      · simp at ok
      · simp only [Except.ok.injEq] at ok; subst ok
        unfold written; cases k : o.kind <;> simp
    · exact ⟨rfl, rfl, fun _ => rfl⟩
  unfold run
  induction orders generalizing m with
  | nil => exact ⟨rfl, rfl, fun _ => rfl⟩
  | cons o rest ih =>
    have a := one m o
    have b := ih (step m o)
    exact ⟨b.1.trans a.1, b.2.1.trans a.2.1, fun none_ =>
      (b.2.2 fun x inside => none_ x (List.mem_cons_of_mem _ inside)).trans (a.2.2 (none_ o (by simp)))⟩

/-! ### The content of a plan (B-BR-EMP-382) -/

structure Plan where
  place : Option String := none
  unit : Option Member := none
  reason : String := "Delivery"
  centre : Option Member := none
  load : String := "NONE"
  cargo : Option String := none
  passengers : Option Int := none

/-- `trip.ValidPlanText`: the common profile, and no number with the shape of a CPF. -/
def planText (text : String) : Bool := validText text && !CoreNames.hasToken true text.toList

def loadFits (p : Plan) : Bool :=
  if p.load = "NONE" then p.cargo.isNone && p.passengers.isNone
  else if p.load = "CARGO" then p.cargo.any planText && p.passengers.isNone
  else if p.load = "PASSENGERS" then
    p.cargo.isNone && p.passengers.any fun n => decide (1 ≤ n) && decide (n ≤ 999)
  else false

/-- `trip.NewPlan` in the organization 1. -/
def refusePlan (p : Plan) : Option Refusal :=
  if p.place.isSome = p.unit.isSome then some .invalid
  else match p.unit.bind (Member.fault · 1) with
    | some fault => some fault
    | none =>
      if (p.place.all planText && planText p.reason) = false then some .invalid
      else match p.centre.bind (Member.fault · 1) with
        | some fault => some fault
        | none => if loadFits p then none else some .invalid

/-- An accepted plan has one destination, a reason, and only what its load admits: no text of it holds a number with the
shape of a CPF, a cargo has a description, and passengers are a count from 1 to 999 and nothing else. -/
@[rule "B-BR-EMP-382"]
theorem a_plan_holds_no_personal_data (p : Plan) (h : refusePlan p = none) :
    p.place.isSome ≠ p.unit.isSome ∧
    (∀ text, p.place = some text ∨ text = p.reason ∨ p.cargo = some text →
      validText text = true ∧ CoreNames.hasToken true text.toList = false) ∧
    (∀ u, p.unit = some u ∨ p.centre = some u → u.id ≠ 0 ∧ u.organization = 1) ∧
    ((p.load = "NONE" ∧ p.cargo = none ∧ p.passengers = none) ∨
      (p.load = "CARGO" ∧ p.cargo ≠ none ∧ p.passengers = none) ∨
      (p.load = "PASSENGERS" ∧ p.cargo = none ∧ ∃ n, p.passengers = some n ∧ 1 ≤ n ∧ n ≤ 999)) := by
  unfold refusePlan at h
  split at h
  · simp at h
  rename_i one
  split at h
  · simp at h
  rename_i unit_
  split at h
  · simp at h
  rename_i texts
  split at h
  · simp at h
  rename_i centre_
  split at h
  case isFalse => simp at h
  rename_i load
  simp only [Bool.not_eq_false, Bool.and_eq_true] at texts
  have clear (text : String) (ok : planText text = true) :
      validText text = true ∧ CoreNames.hasToken true text.toList = false := by simpa [planText] using ok
  have own (u : Member) (ok : Member.fault u 1 = none) : u.id ≠ 0 ∧ u.organization = 1 := by
    unfold Member.fault at ok; split at ok
    · simp at ok
    · split at ok
      · simp at ok
      · exact ⟨by assumption, by simp_all⟩
  unfold loadFits at load
  refine ⟨one, fun text which => ?_, fun u which => ?_, ?_⟩
  · rcases which with is | is | is
    · exact clear text (by simpa [is] using texts.1)
    · exact clear text (by rw [is]; exact texts.2)
    · refine clear text ?_
      split at load
      · simp [is] at load
      · split at load
        · simp only [is, Option.any_some, Bool.and_eq_true] at load; exact load.1
        · split at load <;> simp [is] at load
  · rcases which with is | is
    · exact own u (by simpa [is] using unit_)
    · exact own u (by simpa [is] using centre_)
  · split at load
    · rename_i l; simp only [Bool.and_eq_true, Option.isNone_iff_eq_none] at load; exact .inl ⟨l, load.1, load.2⟩
    · split at load
      · rename_i l; simp only [Bool.and_eq_true, Option.isNone_iff_eq_none] at load
        exact .inr (.inl ⟨l, fun e => by simp [e] at load, load.2⟩)
      · split at load
        · rename_i l
          simp only [Bool.and_eq_true, Option.isNone_iff_eq_none, Option.any_eq_true, decide_eq_true_eq] at load
          obtain ⟨c, n, is, a, b⟩ := load
          exact .inr (.inr ⟨l, c, n, is, a, b⟩)
        · simp at load

/-! ### The content of a new mission (B-BR-EMP-354) -/

structure Draft where
  organization : Nat := 1
  reference : Member := ⟨1, 1⟩
  unit : Member := ⟨1, 1⟩
  vehicle : Option Member := none
  title : String := "Delivery"
  /-- Nanoseconds from the instant of the cases. -/
  starts : Int := 0
  ends : Int := 3600000000000

/-- `trip.NewMission`. -/
def refuseDraft (d : Draft) : Option Refusal :=
  ((Member.fault d.reference d.organization).or (Member.fault d.unit d.organization)).or
    ((d.vehicle.bind (Member.fault · d.organization)).or
      (if validText d.title = true ∧ d.starts % 1000 = 0 ∧ d.ends % 1000 = 0 ∧ d.starts < d.ends then none
        else some .invalid))

/-- A new mission names a unit and a vehicle of its own organization, has a title that can be read and a window of whole
microseconds with a duration. -/
@[rule "B-BR-EMP-354"]
theorem a_new_mission_is_of_its_organization_and_has_a_duration (d : Draft) (h : refuseDraft d = none) :
    d.unit.organization = d.organization ∧ d.unit.id ≠ 0 ∧
      (∀ v, d.vehicle = some v → v.organization = d.organization ∧ v.id ≠ 0) ∧ validText d.title = true ∧
      d.starts + 1000 ≤ d.ends := by
  have own (u : Member) (ok : Member.fault u d.organization = none) :
      u.organization = d.organization ∧ u.id ≠ 0 := by
    unfold Member.fault at ok; split at ok
    · simp at ok
    · split at ok
      · simp at ok
      · exact ⟨by simp_all, by assumption⟩
  simp only [refuseDraft, Option.or_eq_none_iff] at h
  obtain ⟨⟨_, u⟩, v, rest⟩ := h
  split at rest
  · rename_i ok
    refine ⟨(own _ u).1, (own _ u).2, fun x is => own x (by simpa [is] using v), ok.1, by omega⟩
  · simp at rest

/-! ### Cases for the code -/

def State.all : List State := [.draft, .planned, .assigned, .accepted, .declined, .inProgress, .completed, .cancelled]

def tableCases : Array Json :=
  (State.all.flatMap fun s => [Command.plan, .assign, .accept, .decline, .start, .complete, .cancel].map fun c =>
    vector (Json.mkObj [("from", s.code), ("command", c.code)])
      (match table s c with
        | some t => Json.mkObj [("to", t.code), ("refusal", "")]
        | none => Json.mkObj [("to", ""), ("refusal", "INVALID_TRANSITION")])).toArray

def Order.json (o : Order) : Json := Json.mkObj [("kind", o.kind.code), ("organization", o.organization),
  ("member", o.member.json), ("employee", o.employee.json), ("vehicle", o.vehicle.json), ("response", o.response),
  ("reason", o.reason.code), ("expected", toJson o.expected)]

def Mission.json (m : Mission) : Json := Json.mkObj [("unit", m.unit), ("vehicle", m.vehicle),
  ("state", m.state.code), ("revision", m.revision),
  ("assignee", ((m.assignee.map fun a => Json.mkObj [("member", a.1), ("employee", a.2)]).getD Json.null)),
  ("answer", ((m.answer.map fun a => Json.mkObj [("accepted", a.accepted), ("member", a.member)]).getD Json.null))]

def orderCase (m : Mission) (o : Order) : Json :=
  vector (Json.mkObj [("mission", m.json), ("order", o.json)]) (match apply m o with
    | .ok n => Json.mkObj [("refusal", ""), ("mission", n.json)]
    | .error r => Json.mkObj [("refusal", r.code), ("mission", Json.null)])

def orderCases : Array Json := Id.run do
  let mut out := #[]
  let base : Mission := ⟨1, 1, 1, .draft, 1, none, none⟩
  let yes : Option Answer := some ⟨true, 2⟩
  let no : Option Answer := some ⟨false, 2⟩
  let held : Mission := { base with revision := 3, assignee := some (2, 2) }
  let stored : List Mission := [base, { base with state := .planned, revision := 2 }, { held with state := .assigned },
    { held with state := .accepted, answer := yes }, { held with state := .declined, answer := no },
    { held with state := .inProgress, answer := yes }, { held with state := .completed, answer := yes },
    { held with state := .cancelled, answer := no }, { base with state := .cancelled, revision := 2 }]
  let orders (r : Int) : List Order := [{ kind := .plan, expected := r },
    { kind := .assign, member := ⟨1, 3⟩, employee := ⟨1, 3⟩, expected := r },
    { kind := .assign, member := ⟨1, 2⟩, employee := ⟨1, 2⟩, expected := r },
    { kind := .respond, member := ⟨1, 2⟩, response := "ACCEPT", reason := .absent, expected := r },
    { kind := .respond, member := ⟨1, 2⟩, response := "DECLINE", expected := r },
    { kind := .respond, member := ⟨1, 3⟩, response := "ACCEPT", reason := .absent, expected := r },
    { kind := .cancel, expected := r }, { kind := .vehicle, vehicle := ⟨1, 5⟩, expected := r },
    { kind := .vehicle, vehicle := ⟨1, 1⟩, expected := r }]
  for m in stored do
    for o in orders m.revision do
      out := out.push (orderCase m o)
      if m.state = .assigned then
        for x in [{ o with organization := 2 }, { o with expected := 0 }, { o with expected := -1 },
            { o with expected := o.expected + 1 }, { o with expected := o.expected - 1 }, { o with reason := .bad },
            { o with member := ⟨1, 0⟩ }, { o with member := ⟨2, 2⟩ }, { o with vehicle := ⟨1, 0⟩ },
            { o with vehicle := ⟨2, 5⟩ }, { o with employee := ⟨1, 0⟩ }, { o with employee := ⟨2, 2⟩ },
            { o with reason := .absent }] do
          out := out.push (orderCase m x)
  let assigned : Mission := { held with state := .assigned }
  let answer : Order :=
    { kind := .respond, member := ⟨1, 2⟩, response := "ACCEPT", reason := .absent, expected := 3 }
  for x in [{ answer with response := "accept" }, { answer with response := "" }, { answer with reason := .good },
      { answer with member := ⟨1, 3⟩, expected := 9 }, { answer with member := ⟨1, 3⟩, response := "MAYBE" }] do
    out := out.push (orderCase assigned x)
  out := out.push (orderCase { base with state := .planned, revision := 2, vehicle := 0 }
    { kind := .vehicle, vehicle := ⟨1, 5⟩, expected := 2 })
  return out

def optionalText (text : Option String) : Json := match text with | none => Json.null | some s => s
def optionalMember (m : Option Member) : Json := match m with | none => Json.null | some x => x.json

def planCase (p : Plan) : Json :=
  vector (Json.mkObj [("place", optionalText p.place), ("unit", optionalMember p.unit), ("reason", p.reason),
      ("centre", optionalMember p.centre), ("load", p.load), ("cargo", optionalText p.cargo),
      ("passengers", MoneyFleetUse.optional p.passengers)])
    (((refusePlan p).map Refusal.code).getD "")

/-- Texts around the CPF shape, whose digits belong to nobody. -/
def texts : List String := ["Warehouse", "", " ", "a\nb", Emp3Logbook.times "a" 280, Emp3Logbook.times "a" 281,
  "12345678909", "Call 12345678909 today", "CPF 123.456.789-09.", "123456789-09", "(12345678909)", "1234567890",
  "123456789012", "A12345678909", "12345678909B", "123.456.78909", "123 456 789 09"]

def planCases : Array Json := Id.run do
  let mut out := #[]
  let place : Plan := { place := some "Warehouse" }
  for t in texts do
    out := out.push (planCase { place with place := some t })
    out := out.push (planCase { place with reason := t })
    out := out.push (planCase { place with load := "CARGO", cargo := some t })
  for m in [⟨1, 2⟩, ⟨1, 0⟩, (⟨2, 2⟩ : Member)] do
    out := out.push (planCase { unit := some m })
    out := out.push (planCase { unit := some m, reason := "" })
    out := out.push (planCase { place with unit := some m })
    out := out.push (planCase { place with centre := some m })
    out := out.push (planCase { place with centre := some m, load := "X" })
  out := out.push (planCase {})
  for load in ["NONE", "CARGO", "PASSENGERS", "none", "", "OTHER"] do
    for cargo in [none, some "Spare parts"] do
      for passengers in [none, some (-1), some 0, some 1, some 999, some 1000] do
        out := out.push (planCase { place with load, cargo, passengers })
  return out

def draftCases : Array Json :=
  let list : List Draft := [{}, { vehicle := some ⟨1, 3⟩ }, { reference := ⟨1, 0⟩ }, { reference := ⟨2, 1⟩ },
      { unit := ⟨1, 0⟩ }, { unit := ⟨2, 1⟩ }, { vehicle := some ⟨1, 0⟩ }, { vehicle := some ⟨2, 3⟩ }, { title := "" },
      { title := " " }, { title := "a\nb" }, { title := Emp3Logbook.times "a" 280 },
      { title := Emp3Logbook.times "a" 281 }, { ends := 0 }, { ends := 1000 }, { ends := 999 }, { ends := 1 },
      { starts := 1000, ends := 1000 }, { starts := 2000, ends := 1000 }, { starts := 1, ends := 5000 },
      { starts := -1000, ends := 0 }, { organization := 2 }, { unit := ⟨2, 1⟩, title := "" }]
  (list.map fun d => vector (Json.mkObj [("organization", d.organization), ("reference", d.reference.json),
      ("unit", d.unit.json), ("vehicle", optionalMember d.vehicle), ("title", d.title), ("starts", toJson d.starts),
      ("ends", toJson d.ends)])
    (match refuseDraft d with
      | some r => Json.mkObj [("refusal", r.code), ("state", ""), ("revision", (0 : Nat))]
      | none => Json.mkObj [("refusal", ""), ("state", State.draft.code), ("revision", (1 : Nat))])).toArray

def vectors : List Vectors :=
  [⟨"emp3/mission-table", ["B-BR-EMP-353", "B-BR-EMP-381"], tableCases⟩,
   ⟨"emp3/mission-orders", ["B-BR-EMP-353", "B-BR-EMP-354", "B-BR-EMP-355", "B-BR-EMP-356", "B-BR-EMP-381",
      "B-BR-EMP-387"], orderCases⟩,
   ⟨"emp3/mission-plan", ["B-BR-EMP-382"], planCases⟩,
   ⟨"emp3/mission-draft", ["B-BR-EMP-354"], draftCases⟩]

end Abastevo.Emp3Mission

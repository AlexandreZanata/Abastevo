import Abastevo.Kernel.Contract

/-! Who may use an asset, and when: periods, reservations and the decision of a start
(`docs/enterprise/modules/fleet.md` §4,
  §6.2 to §6.4). Any unit of time is right for the proofs; the cases count minutes. -/

namespace Abastevo.MoneyFleetUse

open Lean

/-- A half-open period; without an end it is open. -/
structure Period where
  start : Int
  stop : Option Int
  deriving DecidableEq

def Period.holds (p : Period) (at_ : Int) : Bool := decide (p.start ≤ at_) && p.stop.all fun e => decide (at_ < e)

/-! ### Allocations (BR-FLEET-015) -/

/-- `fleet.ValidAllocationPage`: `whole` for the units, which leave no gap. -/
def page (whole : Bool) : List Period → Bool
  | [] => true
  | [p] => p.stop.all fun e => decide (p.start < e)
  | p :: q :: rest =>
    (p.stop.any fun e => decide (p.start < e) && decide (e ≤ q.start) && (!whole || decide (q.start = e))) &&
      page whole (q :: rest)

theorem page_starts (whole : Bool) (p : Period) (rest : List Period) (h : page whole (p :: rest) = true) :
    ∀ q ∈ rest, ∃ e, p.stop = some e ∧ e ≤ q.start := by
  induction rest generalizing p with
  | nil => simp
  | cons r rest ih =>
    simp only [page, Bool.and_eq_true, Option.any_eq_true] at h
    obtain ⟨⟨e, he, ok⟩, tail⟩ := h
    simp only [decide_eq_true_eq] at ok
    intro q m
    cases List.mem_cons.mp m with
    | inl same => subst same; exact ⟨e, he, ok.1.2⟩
    | inr inside =>
      obtain ⟨f, hf, le⟩ := ih r tail q inside
      have : r.start < f := by
        cases rest with
        | nil => simp at inside
        | cons x y =>
          simp only [page, Bool.and_eq_true, Option.any_eq_true] at tail
          obtain ⟨⟨g, hg, ok2⟩, _⟩ := tail
          simp only [decide_eq_true_eq] at ok2
          rw [hf] at hg; simp only [Option.some.injEq] at hg; omega
      exact ⟨e, he, by omega⟩

/-- At any instant an asset is in at most one unit and in at most one cost centre. -/
@[rule "BR-FLEET-015"]
theorem two_allocations_never_hold_at_once (whole : Bool) (list : List Period) (h : page whole list = true) :
    list.Pairwise fun p q => ∀ at_, ¬(p.holds at_ = true ∧ q.holds at_ = true) := by
  induction list with
  | nil => exact .nil
  | cons p rest ih =>
    refine List.pairwise_cons.mpr ⟨fun q m at_ both => ?_, ih ?_⟩
    · obtain ⟨e, he, le⟩ := page_starts whole p rest h q m
      simp only [Period.holds, he, Bool.and_eq_true, decide_eq_true_eq, Option.all_some] at both
      omega
    · cases rest with
      | nil => rfl
      | cons q rest => simp only [page, Bool.and_eq_true] at h; exact h.2

/-- An asset always has a unit from its first allocation on, until the history ends. -/
@[rule "BR-FLEET-015"]
theorem a_unit_history_has_no_gap (list : List Period) (h : page true list = true) (at_ : Int)
    (first : ∀ p, list.head? = some p → p.start ≤ at_)
    (before : ∃ p ∈ list, p.stop.all (fun e => decide (at_ < e)) = true) : ∃ p ∈ list, p.holds at_ = true := by
  induction list with
  | nil => simp at before
  | cons p rest ih =>
    have low := first p rfl
    by_cases inside : p.stop.all (fun e => decide (at_ < e)) = true
    · exact ⟨p, by simp, by simp [Period.holds, low, inside]⟩
    · cases rest with
      | nil =>
        obtain ⟨q, m, late⟩ := before
        simp only [List.mem_singleton] at m; subst m; exact absurd late inside
      | cons q rest =>
        simp only [page, Bool.and_eq_true, Option.any_eq_true] at h
        obtain ⟨⟨e, he, ok⟩, tail⟩ := h
        simp only [decide_eq_true_eq, Bool.not_true, Bool.false_or] at ok
        have reached : q.start ≤ at_ := by
          simp only [he, Option.all_some, decide_eq_true_eq] at inside; omega
        obtain ⟨r, m, holds⟩ := ih tail (by simp [reached]) (by
          obtain ⟨r, m, late⟩ := before
          cases List.mem_cons.mp m with
          | inl same => rw [same] at late; exact absurd late inside
          | inr there => exact ⟨r, there, late⟩)
        exact ⟨r, List.mem_cons_of_mem _ m, holds⟩

/-! ### Assignments (BR-FLEET-018, 019, 020) -/

inductive Role | primary | additional | temporary
  deriving DecidableEq, Repr

def Role.code : Role → String
  | primary => "PRIMARY" | additional => "ADDITIONAL" | temporary => "TEMPORARY"

inductive Phase | scheduled | active | ended
  deriving DecidableEq, Repr

def Phase.code : Phase → String
  | scheduled => "SCHEDULED" | active => "ACTIVE" | ended => "ENDED"

/-- `AssignmentPeriod.StateAt`. A period that ended before its start never began. -/
def Period.phase (p : Period) (at_ : Int) : Phase :=
  if p.stop = some p.start ∨ p.stop.any (fun e => decide (e ≤ at_)) = true then .ended
  else if at_ < p.start then .scheduled else .active

/-- `AssignmentPeriod.EndAt`. -/
def Period.endAt (p : Period) (at_ : Int) : Option Period :=
  if p.phase at_ = .ended then none else some ⟨p.start, some (max at_ p.start)⟩

/-- `fleet.ValidNewAssignment`. -/
def canAssign (role : Role) (p : Period) (now : Int) : Bool :=
  decide (now ≤ p.start) && p.stop.all (fun e => decide (p.start < e)) && (role ≠ .temporary || p.stop.isSome)

/-- `fleet.ValidAssignees`. -/
def canName (role : Role) (employees : List String) : Bool :=
  decide (0 < employees.length) && decide (employees.length ≤ 100) && (role ≠ .primary || employees.length == 1) &&
    decide employees.Nodup

/-- Active is exactly inside the period: from the start, included, to the end, excluded. -/
@[rule "BR-FLEET-019"]
theorem an_assignment_is_active_only_inside_its_period (p : Period) (at_ : Int) :
    p.phase at_ = .active ↔ p.holds at_ = true := by
  cases h : p.stop with
  | none => simp only [Period.phase, Period.holds, h]; by_cases at_ < p.start <;> simp_all <;> omega
  | some e =>
    simp only [Period.phase, Period.holds, h, Option.some.injEq, Option.any_some, decide_eq_true_eq, Option.all_some,
      Bool.and_eq_true]
    by_cases a : e = p.start ∨ e ≤ at_
    · simp only [a, ite_true, reduceCtorEq, false_iff]; omega
    · simp only [a, ite_false]; by_cases b : at_ < p.start <;>
        simp only [b, ite_true, ite_false, reduceCtorEq, false_iff, true_iff] <;> omega

/-- Nothing brings back an assignment that ended. -/
@[rule "BR-FLEET-019"]
theorem an_ended_assignment_stays_ended (p : Period) (at_ later : Int) (le : at_ ≤ later)
    (h : p.phase at_ = .ended) : p.phase later = .ended ∧ p.endAt later = none := by
  have : p.phase later = .ended := by
    cases s : p.stop with
    | none => simp only [Period.phase, s] at h; split at h <;> simp_all; split at h <;> simp at h
    | some e =>
      simp only [Period.phase, s, Option.some.injEq, Option.any_some, decide_eq_true_eq] at h ⊢
      split at h
      · rw [ite_eq_left (by omega)]
      · split at h <;> simp at h
  exact ⟨this, by simp [Period.endAt, this]⟩

@[rule "BR-FLEET-018" "BR-FLEET-019"]
theorem a_substitute_has_an_end_and_nothing_starts_in_the_past (role : Role) (p : Period) (now : Int)
    (h : canAssign role p now = true) :
    now ≤ p.start ∧ (∀ e, p.stop = some e → p.start < e) ∧ (role = .temporary → p.stop.isSome = true) := by
  simp only [canAssign, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, ne_eq] at h
  refine ⟨h.1.1, fun e he => by have := h.1.2; simp only [he, Option.all_some, decide_eq_true_eq] at this; exact this,
    ?_⟩
  intro t; cases h.2 with
  | inl n => exact absurd t n
  | inr s => exact s

/-- One person answers for the asset. The other kinds name each employee once. -/
@[rule "BR-FLEET-018"]
theorem a_primary_names_one_employee (role : Role) (employees : List String) (h : canName role employees = true) :
    employees ≠ [] ∧ employees.Nodup ∧ (role = .primary → employees.length = 1) := by
  simp only [canName, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, ne_eq, beq_iff_eq] at h
  refine ⟨fun e => by simp [e] at h, h.2, fun p => ?_⟩
  cases h.1.2 with
  | inl n => exact absurd p n
  | inr s => exact s

/-! They do not carry BR-FLEET-020: the replacement of a primary is written by the database, not by
`EndAt` (see its row). -/

/-! ### Reservations (BR-FLEET-029, 030, 031) -/

inductive Booking | requested | confirmed | fulfilled | cancelled | noShow | expired
  deriving DecidableEq, Repr

def Booking.code : Booking → String
  | requested => "REQUESTED" | confirmed => "CONFIRMED" | fulfilled => "FULFILLED"
  | cancelled => "CANCELLED" | noShow => "NO_SHOW" | expired => "EXPIRED"

structure Reservation where
  id : Nat
  /-- 0 when it names nobody. -/
  employee : Nat
  /-- 0 when it is not of a mission. -/
  mission : Nat
  state : Booking
  start : Int
  stop : Int
  tolerance : Int
  /-- Whether it was ever confirmed. -/
  confirmed : Bool
  cancelledAt : Option Int

/-- The start plus the tolerance, and never after the end. -/
def Reservation.deadline (r : Reservation) : Int :=
  if r.stop < r.start + r.tolerance then r.stop else r.start + r.tolerance

/-- `Reservation.StateAt`. -/
def Reservation.stateAt (r : Reservation) (now : Int) : Booking :=
  match r.state with
  | .requested => if r.start ≤ now then .expired else .requested
  | .confirmed => if r.deadline ≤ now then .noShow else .confirmed
  | s => s

/-- `Reservation.HoldEnd`: until when it held the asset, as known now. -/
def Reservation.holdEnd (r : Reservation) (now : Int) : Option Int :=
  if r.confirmed then
    let stop := match r.stateAt now with
      | .confirmed | .fulfilled => some r.stop
      | .noShow => some r.deadline
      | .cancelled => r.cancelledAt.map (min r.stop)
      | _ => none
    stop.filter fun e => decide (r.start < e)
  else none

def Reservation.holds (r : Reservation) (at_ now : Int) : Bool :=
  decide (r.start ≤ at_) && (r.holdEnd now).any fun e => decide (at_ < e)

/-! They do not carry BR-FLEET-030: no trip fulfils the reservation of an employee (see its row). -/

/-- The clock decides, also when no job has run: a request that nobody confirmed ends at its
start, and a confirmed one ends without a trip at the deadline. The other states stay. -/
theorem the_clock_ends_a_reservation (r : Reservation) (now : Int) :
    (r.state = .requested → (r.stateAt now = .expired ↔ r.start ≤ now)) ∧
    (r.state = .confirmed → (r.stateAt now = .noShow ↔ r.deadline ≤ now)) ∧
    (r.state ≠ .requested → r.state ≠ .confirmed → r.stateAt now = r.state) := by
  refine ⟨fun s => ?_, fun s => ?_, fun a b => ?_⟩
  · simp only [Reservation.stateAt, s]; split <;> simp_all
  · simp only [Reservation.stateAt, s]; split <;> simp_all
  · cases t : r.state <;> simp_all [Reservation.stateAt]

/-- What the clock ended does not come back later. -/
theorem an_outcome_of_the_clock_is_final (r : Reservation) (now later : Int) (le : now ≤ later)
    (h : r.stateAt now = .expired ∨ r.stateAt now = .noShow) : r.stateAt later = r.stateAt now := by
  simp only [Reservation.stateAt] at *
  split at h <;> try rfl
  · split at h
    · rw [ite_eq_left (by omega), ite_eq_left (by assumption)]
    · simp at h
  · split at h
    · rw [ite_eq_left (by omega), ite_eq_left (by assumption)]
    · simp at h

inductive Step | confirm | cancel | expire | miss | fulfil
  deriving DecidableEq, Repr

def Step.code : Step → String
  | confirm => "CONFIRM" | cancel => "CANCEL" | expire => "EXPIRE" | miss => "MISS" | fulfil => "FULFIL"

/-- `fleet.ReservationTransition`. -/
def Booking.after : Booking → Step → Option Booking
  | .requested, .confirm => some .confirmed
  | .requested, .cancel | .confirmed, .cancel => some .cancelled
  | .requested, .expire => some .expired
  | .confirmed, .miss => some .noShow
  | .confirmed, .fulfil => some .fulfilled
  | _, _ => none

/-- Without a confirmation there is no trip of the reservation and no missed one, whatever
the commands and their order. -/
theorem only_a_confirmed_reservation_is_fulfilled_or_missed (from_ : Booking) (steps : List Step) (to_ : Booking)
    (h : steps.foldl (fun s step => s.bind (·.after step)) (some from_) = some to_) (new : from_ = .requested)
    (outcome : to_ = .fulfilled ∨ to_ = .noShow) : .confirm ∈ steps := by
  subst new
  cases steps with
  | nil => simp only [List.foldl_nil, Option.some.injEq] at h; subst h; simp at outcome
  | cons first rest =>
    have stuck : ∀ (l : List Step) (s : Option Booking), (s = none ∨ s = some .cancelled ∨ s = some .expired) →
        l.foldl (fun s step => s.bind (·.after step)) s = some to_ → False := by
      intro l
      induction l with
      | nil =>
        intro s ended e
        rw [List.foldl_nil] at e
        rcases ended with x | x | x <;> rw [x] at e
        · simp at e
        all_goals simp only [Option.some.injEq] at e; rw [← e] at outcome; simp at outcome
      | cons a l ih =>
        intro s ended e
        rw [List.foldl_cons] at e
        refine ih _ (.inl ?_) e
        rcases ended with x | x | x <;> rw [x] <;> cases a <;> rfl
    rw [List.foldl_cons] at h
    cases first with
    | confirm => simp
    | cancel => exact absurd h (stuck rest _ (.inr (.inl rfl)))
    | expire => exact absurd h (stuck rest _ (.inr (.inr rfl)))
    | miss => exact absurd h (stuck rest _ (.inl rfl))
    | fulfil => exact absurd h (stuck rest _ (.inl rfl))

/-- Only a confirmed reservation holds an asset, and only inside its window. -/
@[rule "BR-FLEET-031"]
theorem only_a_confirmed_window_holds_the_asset (r : Reservation) (at_ now : Int) (h : r.holds at_ now = true) :
    r.confirmed = true ∧ r.start ≤ at_ ∧ at_ < r.stop ∧ (r.stateAt now = .noShow → at_ < r.deadline) := by
  simp only [Reservation.holds, Bool.and_eq_true, decide_eq_true_eq, Option.any_eq_true] at h
  obtain ⟨low, e, he, high⟩ := h
  simp only [Reservation.holdEnd] at he
  split at he
  · rename_i ever
    rw [Option.filter_eq_some_iff] at he
    have inside := he.1
    have short : r.deadline ≤ r.stop := by simp only [Reservation.deadline]; split <;> omega
    refine ⟨ever, low, ?_, fun s => ?_⟩
    · split at inside
      · simp only [Option.some.injEq] at inside; omega
      · simp only [Option.some.injEq] at inside; omega
      · simp only [Option.some.injEq] at inside; omega
      · cases c : r.cancelledAt with
        | none => simp [c] at inside
        | some x => simp only [c, Option.map_some, Option.some.injEq] at inside; omega
      · simp at inside
    · simp only [s, Option.some.injEq] at inside; omega
  · simp at he

/-! ### The decision of a start (BR-FLEET-024, 025, 026, 027, 031, 032) -/

inductive Life | draft | active | inactive | disposed | archived
  deriving DecidableEq, Repr

def Life.code : Life → String
  | draft => "DRAFT" | active => "ACTIVE" | inactive => "INACTIVE" | disposed => "DISPOSED" | archived => "ARCHIVED"

structure Fact where
  id : Nat
  period : Period

structure Facts where
  life : Life
  uses : List Fact
  holds : List Fact
  blocks : List Fact
  checklists : List Fact
  reservations : List Reservation

inductive Status | available | reserved | inUse | inMaintenance | blocked | unavailable
  deriving DecidableEq, Repr

def Status.code : Status → String
  | available => "AVAILABLE" | reserved => "RESERVED" | inUse => "IN_USE"
  | inMaintenance => "IN_MAINTENANCE" | blocked => "BLOCKED" | unavailable => "UNAVAILABLE"

def applying (facts : List Fact) (at_ : Int) : List Fact := facts.filter (·.period.holds at_)

def reserving (f : Facts) (at_ now : Int) : List Reservation := f.reservations.filter (·.holds at_ now)

/-- `fleet.Assess`: the first row of §6.2 that applies. -/
def status (f : Facts) (at_ now : Int) : Status :=
  if f.life ≠ .active then .unavailable
  else if f.uses ≠ [] then .inUse
  else if applying f.holds at_ ≠ [] then .inMaintenance
  else if applying f.blocks at_ ≠ [] then .blocked
  else if applying f.checklists at_ ≠ [] then .blocked
  else if reserving f at_ now ≠ [] then .reserved
  else .available

/-- Who starts: the employee and the mission are 0 when they are not known. -/
structure Starter where
  employee : Nat
  assigned : Bool
  mission : Nat

def Reservation.names (r : Reservation) (s : Starter) : Bool :=
  (s.mission != 0 && r.mission == s.mission) || (s.employee != 0 && r.employee == s.employee)

inductive Decision | admitted | busy | unavailable
  deriving DecidableEq, Repr

def Decision.code : Decision → String
  | admitted => "" | busy => "ASSET_BUSY" | unavailable => "ASSET_UNAVAILABLE"

/-- `fleet.DecideStart`. -/
def decide_ (f : Facts) (s : Starter) (at_ now : Int) : Decision :=
  match status f at_ now with
  | .inUse => .busy
  | .unavailable | .inMaintenance | .blocked => .unavailable
  | .reserved => if (reserving f at_ now).all (·.names s) then .admitted else .unavailable
  | .available => if s.assigned then .admitted else .unavailable

theorem status_cases (f : Facts) (at_ now : Int) :
    (status f at_ now = .available ∨ status f at_ now = .reserved →
      f.life = .active ∧ f.uses = [] ∧ applying f.holds at_ = [] ∧ applying f.blocks at_ = [] ∧
      applying f.checklists at_ = []) ∧
    (status f at_ now = .available → reserving f at_ now = []) ∧
    (status f at_ now = .reserved → reserving f at_ now ≠ []) ∧
    (status f at_ now = .inUse ↔ f.life = .active ∧ f.uses ≠ []) := by
  simp only [status]
  repeat' split
  all_goals simp_all

theorem none_applies (list : List Fact) (at_ : Int) (h : applying list at_ = []) : ∀ x ∈ list,
  x.period.holds at_ = false := by
  intro x m
  have := List.filter_eq_nil_iff.mp h x m
  simpa using this

/-- The order of the table of §6.2. -/
def Status.row : Status → Nat
  | unavailable => 1 | inUse => 2 | inMaintenance => 3 | blocked => 4 | reserved => 5 | available => 6

theorem more_facts_apply (few many : List Fact) (at_ : Int) (h : ∀ x ∈ few, x ∈ many)
    (some_ : applying many at_ = []) : applying few at_ = [] := by
  refine List.filter_eq_nil_iff.mpr fun x m => ?_
  exact List.filter_eq_nil_iff.mp some_ x (h x m)

/-- Every fact counts at once, whatever is stored: a further trip, maintenance, block, checklist or
reservation never moves an asset to a freer row of the table. -/
@[rule "BR-FLEET-025"]
theorem one_more_fact_never_frees_an_asset (f g : Facts) (at_ now : Int) (life : f.life = g.life)
    (uses : ∀ x ∈ f.uses, x ∈ g.uses) (holds : ∀ x ∈ f.holds, x ∈ g.holds) (blocks : ∀ x ∈ f.blocks, x ∈ g.blocks)
    (checklists : ∀ x ∈ f.checklists, x ∈ g.checklists) (reservations : ∀ x ∈ f.reservations, x ∈ g.reservations) :
    (status g at_ now).row ≤ (status f at_ now).row := by
  have u : g.uses = [] → f.uses = [] := fun e =>
    List.eq_nil_iff_forall_not_mem.mpr fun x m => by have := uses x m; simp [e] at this
  have h := more_facts_apply f.holds g.holds at_ holds
  have b := more_facts_apply f.blocks g.blocks at_ blocks
  have c := more_facts_apply f.checklists g.checklists at_ checklists
  have r : reserving g at_ now = [] → reserving f at_ now = [] := fun e =>
    List.filter_eq_nil_iff.mpr fun x m => List.filter_eq_nil_iff.mp e x (reservations x m)
  simp only [status, life]
  repeat' split
  all_goals first
    | decide
    | simp_all

/-- An asset is free exactly when it is active and no fact of any kind holds it at that instant. -/
@[rule "BR-FLEET-025"]
theorem free_means_no_fact_at_that_instant (f : Facts) (at_ now : Int) :
    status f at_ now = .available ↔ f.life = .active ∧ f.uses = [] ∧ (∀ x ∈ f.holds, x.period.holds at_ = false) ∧
      (∀ x ∈ f.blocks, x.period.holds at_ = false) ∧ (∀ x ∈ f.checklists, x.period.holds at_ = false) ∧
      ∀ r ∈ f.reservations, r.holds at_ now = false := by
  have each : ∀ list : List Fact, applying list at_ = [] ↔ ∀ x ∈ list, x.period.holds at_ = false := fun list => by
    simp [applying, List.filter_eq_nil_iff]
  have booked : reserving f at_ now = [] ↔ ∀ r ∈ f.reservations, r.holds at_ now = false := by
    simp [reserving, List.filter_eq_nil_iff]
  rw [← each, ← each, ← each, ← booked]
  clear each booked
  simp only [status]
  repeat' split
  all_goals simp_all

/-- An admitted start is of a free asset: active, with no other trip, and with no maintenance,
block or checklist at that instant. The one who starts is named by every reservation that
holds the asset, or is assigned to it when none does. -/
@[rule "BR-FLEET-027" "BR-FLEET-031" "BR-FLEET-032" "BR-FLEET-024"]
theorem an_admitted_start_has_nothing_against_it (f : Facts) (s : Starter) (at_ now : Int)
    (h : decide_ f s at_ now = .admitted) :
    f.life = .active ∧ f.uses = [] ∧ (∀ x ∈ f.holds, x.period.holds at_ = false) ∧
    (∀ x ∈ f.blocks, x.period.holds at_ = false) ∧ (∀ x ∈ f.checklists, x.period.holds at_ = false) ∧
    (∀ r ∈ f.reservations, r.holds at_ now = true → r.names s = true) ∧
    (s.assigned = true ∨ ∃ r ∈ f.reservations, r.holds at_ now = true ∧ r.names s = true) := by
  have rows := status_cases f at_ now
  simp only [decide_] at h
  split at h
  · simp at h
  · simp at h
  · simp at h
  · simp at h
  · rename_i st
    split at h
    · rename_i all
      have ok := rows.1 (.inr st)
      have some_ := rows.2.2.1 st
      have named := List.all_eq_true.mp all
      refine ⟨ok.1, ok.2.1, none_applies _ _ ok.2.2.1, none_applies _ _ ok.2.2.2.1, none_applies _ _ ok.2.2.2.2,
        fun r m holds => named r (List.mem_filter.mpr ⟨m, holds⟩), .inr ?_⟩
      obtain ⟨r, m⟩ := List.exists_mem_of_ne_nil _ some_
      have inside := List.mem_filter.mp m
      exact ⟨r, inside.1, inside.2, named r m⟩
    · simp at h
  · rename_i st
    split at h
    · rename_i mine
      have ok := rows.1 (.inl st)
      refine ⟨ok.1, ok.2.1, none_applies _ _ ok.2.2.1, none_applies _ _ ok.2.2.2.1, none_applies _ _ ok.2.2.2.2,
        fun r m holds => ?_, .inl mine⟩
      have : r ∈ reserving f at_ now := List.mem_filter.mpr ⟨m, holds⟩
      rw [rows.2.1 st] at this; simp at this
    · simp at h

/-- Another trip gives `ASSET_BUSY` and nothing else does. The start is held in both cases. -/
@[rule "BR-FLEET-027"]
theorem busy_means_another_trip_of_an_active_asset (f : Facts) (s : Starter) (at_ now : Int) :
    decide_ f s at_ now = .busy ↔ f.life = .active ∧ f.uses ≠ [] := by
  rw [← (status_cases f at_ now).2.2.2]
  simp only [decide_]
  split <;> rename_i st <;> rw [st]
  · simp
  · simp
  · simp
  · simp
  · split <;> simp
  · split <;> simp

/-- The reserved employee starts normally, without an assignment, when nothing else is in the way. -/
@[rule "BR-FLEET-031"]
theorem a_reservation_admits_the_one_it_names (f : Facts) (s : Starter) (at_ now : Int)
    (free : status f at_ now = .reserved) :
    decide_ f s at_ now = .admitted ↔ ∀ r ∈ f.reservations, r.holds at_ now = true → r.names s = true := by
  have each : (reserving f at_ now).all (·.names s) = true ↔
      ∀ r ∈ f.reservations, r.holds at_ now = true → r.names s = true := by
    simp only [reserving, List.all_eq_true, List.mem_filter, and_imp]
  simp only [decide_, free]
  rw [← each]; split <;> simp_all

/-- The assignment gives the right to a free asset. When it ended, the next start is held. -/
@[rule "BR-FLEET-024"]
theorem a_free_asset_needs_an_assignment (f : Facts) (s : Starter) (at_ now : Int)
    (free : status f at_ now = .available) : decide_ f s at_ now = .admitted ↔ s.assigned = true := by
  simp only [decide_, free]; split <;> simp_all

/-! ### Cases for the code -/

def optional (value : Option Int) : Json := match value with
  | some n => toJson n
  | none => Json.null

def Period.json (p : Period) : Json := Json.mkObj [("from", toJson p.start), ("to", optional p.stop)]

def pageCases : Array Json :=
  let lists : List (List Period) := [
    [], [⟨0, none⟩], [⟨0, some 10⟩], [⟨0, some 0⟩], [⟨5, some 4⟩],
    [⟨0, some 10⟩, ⟨10, none⟩], [⟨0, some 10⟩, ⟨11, none⟩], [⟨0, some 10⟩, ⟨9, none⟩], [⟨0, none⟩, ⟨10, none⟩],
    [⟨0, some 10⟩, ⟨10, some 20⟩, ⟨20, some 30⟩], [⟨0, some 10⟩, ⟨10, some 20⟩, ⟨25, none⟩],
    [⟨0, some 10⟩, ⟨10, some 10⟩, ⟨10, none⟩], [⟨0, some 10⟩, ⟨10, none⟩, ⟨20, none⟩], [⟨10, some 20⟩, ⟨0, some 10⟩] ]
  (lists.flatMap fun list => ([true, false] : List Bool).map fun whole =>
    vector (Json.mkObj [("whole", Json.bool whole), ("periods", Json.arr (list.map (·.json)).toArray)])
      (Json.bool (page whole list))).toArray

def Role.all : List Role := [.primary, .additional, .temporary]

def assignmentCases : Array Json :=
  (Role.all.flatMap fun role => ([none, some 5, some 10, some 11, some 20] : List (Option Int)).flatMap fun stop =>
    ([9, 10, 11, 19, 20, 21] : List Int).map fun now =>
      let p : Period := ⟨10, stop⟩
      vector (Json.mkObj [("role", role.code), ("period", p.json), ("now", toJson now)])
        (Json.mkObj [("allowed", canAssign role p now), ("phase", (p.phase now).code),
          ("ended", optional ((p.endAt now).bind (·.stop)))])).toArray

def assigneeCases : Array Json :=
  let some_ (n : Nat) := (List.range n).map fun i => s!"e{i}"
  (Role.all.flatMap fun role => [[], ["a"], ["a", "b"], ["a", "a"], ["a", "b", "a"], some_ 100,
    some_ 101].map fun names =>
    vector (Json.mkObj [("role", role.code), ("employees", toJson names)]) (canName role names)).toArray

def Reservation.json (r : Reservation) : Json :=
  Json.mkObj [("id", r.id), ("employee", r.employee), ("mission", r.mission), ("state", r.state.code), ("from",
    toJson r.start),
    ("to", toJson r.stop), ("tolerance", toJson r.tolerance), ("confirmed", r.confirmed), ("ended",
      optional r.cancelledAt)]

/-- A window of three hours with an hour of tolerance, or a shorter one than its tolerance. -/
def window (state : Booking) (confirmed : Bool) (cancelledAt : Option Int := none) (short : Bool :=
  false) : Reservation :=
  { id := 1, employee := 1, mission := 0, state, start := 100, stop := if short then 130 else 280, tolerance := 60,
    confirmed,
    cancelledAt }

def reservationCases : Array Json :=
  let list : List Reservation := [window .requested false, window .confirmed true, window .confirmed true none true,
    window .noShow true, window .noShow true none true, window .fulfilled true, window .expired false,
    window .cancelled false (some 50), window .cancelled false (some 150),
    window .cancelled true (some 50), window .cancelled true (some 100),
    window .cancelled true (some 101), window .cancelled true (some 150), window .cancelled true (some 300)]
  let times : List (Int × Int) := [(99, 99), (100, 100), (100, 99), (129, 129), (130, 130), (129, 131), (149, 149),
    (150, 150),
    (159, 159), (159, 160), (160, 160), (160, 159), (279, 100), (280, 100), (279, 300), (101, 300)]
  (list.flatMap fun r => times.map fun (at_, now) =>
    vector (Json.mkObj [("reservation", r.json), ("at", toJson at_), ("now", toJson now)])
      (Json.mkObj [("state", (r.stateAt now).code), ("holds", r.holds at_ now)])).toArray

def stepCases : Array Json :=
  let states : List Booking := [.requested, .confirmed, .fulfilled, .cancelled, .noShow, .expired]
  (states.flatMap fun s => [Step.confirm, .cancel, .expire, .miss, .fulfil].map fun step =>
    vector (Json.mkObj [("state", s.code), ("command", step.code)]) (((s.after step).map Booking.code).getD "")).toArray

def Fact.json (f : Fact) : Json := Json.mkObj [("id", f.id), ("from", toJson f.period.start), ("to",
  optional f.period.stop)]

def startCase (f : Facts) (s : Starter) (at_ now : Int) : Json :=
  let facts (list : List Fact) := Json.arr (list.map (·.json)).toArray
  vector (Json.mkObj [("life", f.life.code), ("uses", facts f.uses), ("holds", facts f.holds), ("blocks",
    facts f.blocks),
      ("checklists", facts f.checklists), ("reservations", Json.arr (f.reservations.map (·.json)).toArray),
      ("starter", Json.mkObj [("employee", s.employee), ("assigned", s.assigned), ("mission", s.mission)]),
      ("at", toJson at_), ("now", toJson now)])
    (Json.mkObj [("status", (status f at_ now).code), ("code", (decide_ f s at_ now).code)])

def startCases : Array Json :=
  let free : Facts := ⟨.active, [], [], [], [], []⟩
  let past (id : Nat) : Fact := ⟨id, ⟨0, none⟩⟩
  let around (id : Nat) : Fact := ⟨id, ⟨100, some 280⟩⟩
  let mine : Starter := ⟨1, true, 0⟩
  let other : Starter := ⟨2, true, 0⟩
  let guest : Starter := ⟨1, false, 0⟩
  let nobody : Starter := ⟨0, true, 0⟩
  let onMission : Starter := ⟨2, false, 7⟩
  let booked := window .confirmed true
  let ofMission : Reservation := { booked with id := 2, employee := 0, mission := 7 }
  let everyone := [mine, other, guest, nobody, onMission, ⟨0, false, 0⟩, ⟨0, false, 7⟩]
  let inside : List Int := [99, 100, 279, 280]
  -- Each row of the table alone, and against every kind of starter.
  ([Life.draft, .active, .inactive, .disposed, .archived].flatMap fun life => everyone.map fun s =>
      startCase { free with life } s 120 120) ++
  (everyone.map fun s => startCase { free with uses := [past 1] } s 120 120) ++
  (inside.flatMap fun at_ => [
      startCase { free with holds := [around 1] } mine at_ at_, startCase { free with blocks :=
        [around 1] } mine at_ at_,
      startCase { free with checklists := [around 1] } mine at_ at_,
      startCase { free with holds := [past 1] } mine at_ at_, startCase { free with blocks :=
        [past 1] } guest at_ at_]) ++
  (inside.flatMap fun at_ => everyone.map fun s => startCase { free with reservations := [booked] } s at_ 100) ++
  (everyone.map fun s => startCase { free with reservations := [ofMission] } s 120 120) ++
  (everyone.map fun s => startCase { free with reservations := [booked, ofMission] } s 120 120) ++
  ([window .requested false, window .noShow true, window .cancelled true (some 110), window .fulfilled true,
      window .confirmed true none true].flatMap fun r => [119, 120, 131, 170].map fun at_ =>
      startCase { free with reservations := [r] } other at_ at_) ++
  -- A start that arrives later is judged by the instant that it declares.
  (([(90, 120), (120, 300), (279, 300), (290, 120)] : List (Int × Int)).flatMap fun (at_, now) => [
      startCase { free with holds := [around 1] } mine at_ now,
      startCase { free with blocks := [around 1] } mine at_ now,
      startCase { free with checklists := [around 1] } mine at_ now,
      startCase { free with reservations := [booked] } other at_ now]) ++
  -- Two rows at once: the first of the table answers.
  [ startCase { free with life := .inactive, uses := [past 1] } mine 120 120,
    startCase { free with uses := [past 1], blocks := [past 2] } mine 120 120,
    startCase { free with uses := [past 1], holds := [past 2] } mine 120 120,
    startCase { free with uses := [past 1], checklists := [past 2] } mine 120 120,
    startCase { free with uses := [past 1], reservations := [booked] } mine 120 120,
    startCase { free with holds := [past 1], checklists := [past 2] } mine 120 120,
    startCase { free with life := .inactive, holds := [past 1] } mine 120 120,
    startCase { free with life := .inactive, reservations := [booked] } mine 120 120,
    startCase { free with holds := [past 1], blocks := [past 2] } mine 120 120,
    startCase { free with blocks := [past 1], reservations := [booked] } mine 120 120,
    startCase { free with checklists := [past 1], reservations := [booked] } mine 120 120,
    startCase { free with holds := [past 1], reservations := [booked] } other 120 120 ] |>.toArray

def vectors : List Vectors :=
  [ ⟨"money/fleet-page", ["BR-FLEET-015"], pageCases⟩,
    ⟨"money/fleet-assignment", ["BR-FLEET-018", "BR-FLEET-019"], assignmentCases⟩,
    ⟨"money/fleet-assignees", ["BR-FLEET-018"], assigneeCases⟩,
    ⟨"money/fleet-reservation", ["BR-FLEET-030", "BR-FLEET-031"], reservationCases⟩,
    ⟨"money/fleet-reservation-step", ["BR-FLEET-030"], stepCases⟩,
    ⟨"money/fleet-start", ["BR-FLEET-024", "BR-FLEET-025", "BR-FLEET-027", "BR-FLEET-031", "BR-FLEET-032"],
      startCases⟩ ]

end Abastevo.MoneyFleetUse

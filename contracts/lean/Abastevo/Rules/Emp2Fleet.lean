import Abastevo.Rules.MoneyFleetLife
import Abastevo.Rules.MoneyFleetUse

/-! EMP-FLEET-003, 005, 006 and 007: the life of an asset, its allocations, its assignments and its
reservations (`docs/enterprise/contract.md`). The functions are those of `MoneyFleetLife` and
`MoneyFleetUse`; here is what these rules say about them, and the parts that those files do not model. -/

namespace Abastevo.Emp2Fleet

open Lean (Json toJson)
open Abastevo.MoneyFleetUse (Period Reservation Booking Step Phase Facts Fact Status page)

/-! ### Lifecycle commands (B-BR-EMP-202, 203) -/

namespace Lifecycle
open Abastevo.MoneyFleetLife
open Abastevo.MoneyFleetUse (Life)

theorem without_a_disposal_nothing_leaves (openWork : Bool) (list : List Command) (s : Life)
    (here : s = .draft ∨ s = .active ∨ s = .inactive) (never : .dispose ∉ list) :
    run openWork s list = .draft ∨ run openWork s list = .active ∨ run openWork s list = .inactive := by
  induction list generalizing s with
  | nil => exact here
  | cons c rest ih =>
    simp only [List.mem_cons, not_or] at never
    refine ih (step openWork s c) ?_ never.2
    rcases here with rfl | rfl | rfl <;> cases c <;> cases openWork <;> simp_all [step, after, Command.checksWork]

/-- An asset is out of the books only after a disposal, and archived only by the command that says so. -/
@[rule "B-BR-EMP-202"]
theorem an_asset_is_archived_only_after_a_disposal (openWork : Bool) (list : List Command) (s : Life)
    (here : s = .draft ∨ s = .active ∨ s = .inactive) (h : run openWork s list = .archived) :
    .dispose ∈ list ∧ .archive ∈ list := by
  constructor
  · apply Decidable.byContradiction; intro never
    rcases without_a_disposal_nothing_leaves openWork list s here never with x | x | x <;> simp [x] at h
  · apply Decidable.byContradiction; intro never
    have stays : ∀ (l : List Command) (s : Life), .archive ∉ l → s ≠ .archived → run openWork s l ≠ .archived := by
      intro l
      induction l with
      | nil => exact fun s _ out => out
      | cons c rest ih =>
        intro s none_ out
        simp only [List.mem_cons, not_or] at none_
        refine ih (step openWork s c) none_.2 ?_
        cases s <;> cases c <;> cases openWork <;> simp_all [step, after, Command.checksWork]
    exact stays list s never (by rcases here with x | x | x <;> simp [x]) h

/-- Writing the date of the acquisition never moves the asset; every other command moves it or is refused. -/
@[rule "B-BR-EMP-202"]
theorem only_the_acquisition_leaves_the_state (s t : Life) (c : Command) (h : after s c = some t) :
    s = t ↔ c = .acquire := by
  cases s <;> cases c <;> simp_all [after] <;> subst h <;> simp

/-- For each command there is one form that is accepted: nothing may be left out, and nothing may be added. -/
@[rule "B-BR-EMP-203"]
theorem each_command_is_said_in_exactly_one_way (c : Command) :
    ∃ said : Text × Disposal × Bool, accepts c said.1 said.2.1 said.2.2 = true ∧
      ∀ reason disposal instant, accepts c reason disposal instant = true → (reason, disposal, instant) = said := by
  refine ⟨(if c.needsReason then .given else .absent, if c = .dispose then .known else .absent,
    decide (c = .dispose ∨ c = .acquire)), ?_, ?_⟩
  · cases c <;> decide
  · intro reason disposal instant
    cases c <;> cases reason <;> cases disposal <;> cases instant <;> decide
end Lifecycle

/-- `fleet.ValidReason`: the free text of a reason, a purpose or a note. -/
def isControl (c : Char) : Bool := c.toNat < 32 || (127 ≤ c.toNat && c.toNat < 160)
/-- The white space of Unicode, the same set as `unicode.IsSpace`. -/
def isBlank (c : Char) : Bool :=
  c.toNat ∈ [9, 10, 11, 12, 13, 32, 0x85, 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000] ||
    (0x2000 ≤ c.toNat && c.toNat ≤ 0x200A)
def said (text : List Char) : Bool := decide (text.length ≤ 280) && !text.any isControl && !text.all isBlank

/-- A reason always says something that a person can read, and white space around it never makes it one. -/
@[rule "B-BR-EMP-203"]
theorem a_reason_says_something (text : List Char) (h : said text = true) :
    (∃ c ∈ text, isBlank c = false ∧ isControl c = false) ∧ 0 < text.length ∧ text.length ≤ 280 := by
  simp only [said, Bool.and_eq_true, decide_eq_true_eq, Bool.not_eq_true', List.any_eq_false, List.all_eq_false] at h
  obtain ⟨⟨short, plain⟩, c, mem, seen⟩ := h
  refine ⟨⟨c, mem, by simpa using seen, by simpa using plain c mem⟩, ?_, short⟩
  exact List.length_pos_of_mem mem

/-! ### Allocations (B-BR-EMP-223, 224, 226) -/

/-- Two neighbours of a history: the instant of the change is of the new period and not of the old one. -/
@[rule "B-BR-EMP-223"]
theorem the_instant_of_a_change_belongs_to_the_new_period (whole : Bool) (p q : Period) (rest : List Period)
    (h : page whole (p :: q :: rest) = true) : p.holds q.start = false ∧ q.holds q.start = true := by
  simp only [page, Bool.and_eq_true, Option.any_eq_true] at h
  obtain ⟨⟨e, he, ok⟩, tail⟩ := h
  simp only [decide_eq_true_eq] at ok
  constructor
  · simp only [Period.holds, he, Option.all_some, Bool.and_eq_false_iff, decide_eq_false_iff_not]; omega
  · cases rest with
    | nil =>
      simp only [page] at tail
      simp only [Period.holds, tail, Int.le_refl, decide_true, Bool.and_self]
    | cons r rest =>
      simp only [page, Bool.and_eq_true, Option.any_eq_true] at tail
      obtain ⟨⟨f, hf, ok2⟩, _⟩ := tail
      simp only [decide_eq_true_eq] at ok2
      simp [Period.holds, hf, ok2.1.1]

/-- A unit, or a cost centre, for a period. -/
abbrev History := List (Nat × Period)

def History.at_ (h : History) (instant : Int) : Option Nat := (h.find? (·.2.holds instant)).map (·.1)

/-- What one change writes: the open period closes, and the next one starts at the same instant. -/
def History.moved (before : History) (now next : Nat) (start change : Int) : History :=
  before ++ [(now, ⟨start, some change⟩), (next, ⟨change, none⟩)]

/-- Moving an asset never rewrites where it was, and from the change on it is only in the new place. -/
@[rule "B-BR-EMP-223" "B-BR-EMP-226"]
theorem a_change_keeps_every_earlier_answer (before : History) (now next : Nat) (start change instant : Int)
    (past : ∀ p ∈ before, p.2.holds instant = true → instant < change) :
    (instant < change → History.at_ (before.moved now next start change) instant =
        History.at_ (before ++ [(now, ⟨start, none⟩)]) instant) ∧
      (change ≤ instant → History.at_ (before.moved now next start change) instant = some next) := by
  constructor
  · intro early
    simp only [History.at_, History.moved, List.find?_append]
    have old : (⟨start, some change⟩ : Period).holds instant = (⟨start, none⟩ : Period).holds instant := by
      simp [Period.holds, early]
    have new : (⟨change, none⟩ : Period).holds instant = false := by simp [Period.holds, Int.not_le.mpr early]
    simp only [List.find?_cons, List.find?_nil, old, new]
    cases (⟨start, none⟩ : Period).holds instant <;> cases before.find? (·.2.holds instant) <;> rfl
  · intro late
    have none_ : before.find? (·.2.holds instant) = none := by
      rw [List.find?_eq_none]
      intro p mem holds
      have := past p mem holds
      omega
    have old : (⟨start, some change⟩ : Period).holds instant = false := by
      simp [Period.holds, Int.not_lt.mpr late]
    have new : (⟨change, none⟩ : Period).holds instant = true := by simp [Period.holds, late]
    simp [History.at_, History.moved, List.find?_append, none_, old, new]

/-- The history stays without gaps after the change. -/
@[rule "B-BR-EMP-224"]
theorem a_change_leaves_no_gap (before : List Period) (start change : Int) (later : start < change)
    (h : page true (before ++ [⟨start, none⟩]) = true) :
    page true (before ++ [⟨start, some change⟩, ⟨change, none⟩]) = true := by
  induction before with
  | nil => simp [page, later]
  | cons p rest ih =>
    cases rest with
    | nil =>
      simp only [List.cons_append, List.nil_append, page, Option.all_none, Bool.and_true, Option.any_some,
        later, decide_true, Int.le_refl, Bool.not_true, Bool.false_or] at h ⊢
      exact h
    | cons q rest =>
      simp only [List.cons_append, page, Bool.and_eq_true] at h ih ⊢
      exact ⟨h.1, ih h.2⟩

theorem one_of_a_kind {α : Type} (R : α → Prop) (list : List α) (h : list.Pairwise fun p q => ¬(R p ∧ R q)) :
    ∀ p ∈ list, ∀ q ∈ list, R p → R q → p = q := by
  induction list with
  | nil => simp
  | cons x rest ih =>
    obtain ⟨apart, others⟩ := List.pairwise_cons.mp h
    intro p mp q mq hp hq
    rcases List.mem_cons.mp mp with one | one <;> rcases List.mem_cons.mp mq with two | two
    · rw [one, two]
    · subst one; exact absurd ⟨hp, hq⟩ (apart q two)
    · subst two; exact absurd ⟨hq, hp⟩ (apart p one)
    · exact ih others p one q two hp hq

/-- An asset that was activated is in exactly one unit at every instant from then on, however far ahead. -/
@[rule "B-BR-EMP-224"]
theorem exactly_one_unit_at_every_instant (before : List Period) (start instant : Int)
    (h : page true (before ++ [⟨start, none⟩]) = true)
    (activated : ∀ p, (before ++ [(⟨start, none⟩ : Period)]).head? = some p → p.start ≤ instant) :
    ∃ p ∈ before ++ [(⟨start, none⟩ : Period)], p.holds instant = true ∧
      ∀ q ∈ before ++ [(⟨start, none⟩ : Period)], q.holds instant = true → q = p := by
  have late : ∃ p ∈ before ++ [(⟨start, none⟩ : Period)], p.stop.all (fun e => decide (instant < e)) = true :=
    ⟨⟨start, none⟩, by simp, rfl⟩
  obtain ⟨p, mem, holds⟩ := MoneyFleetUse.a_unit_history_has_no_gap _ h instant activated late
  have apart := (MoneyFleetUse.two_allocations_never_hold_at_once true _ h).imp fun f => f instant
  exact ⟨p, mem, holds, fun q mq hq => one_of_a_kind (·.holds instant = true) _ apart q mq p mem hq holds⟩

/-- Before the activation it is in no unit, and none is guessed. -/
@[rule "B-BR-EMP-224" "B-BR-EMP-226"]
theorem before_the_activation_there_is_no_unit (first : Period) (rest : List Period) (instant : Int)
    (h : page true (first :: rest) = true) (early : instant < first.start) :
    ∀ p ∈ first :: rest, p.holds instant = false := by
  have shut (p : Period) (from_ : instant < p.start) : p.holds instant = false := by
    simp [Period.holds, Int.not_le.mpr from_]
  intro p mem
  rcases List.mem_cons.mp mem with rfl | later
  · exact shut _ early
  · obtain ⟨e, he, le⟩ := MoneyFleetUse.page_starts true first rest h p later
    refine shut p ?_
    cases rest with
    | nil => simp at later
    | cons q rest =>
      simp only [page, Bool.and_eq_true, Option.any_eq_true] at h
      obtain ⟨⟨f, hf, ok⟩, _⟩ := h
      simp only [decide_eq_true_eq] at ok
      rw [he] at hf; simp only [Option.some.injEq] at hf
      omega

/-- The bounds in nanoseconds of a period that is stored in microseconds. -/
def Period.nanos (p : Period) : Period := ⟨1000 * p.start, p.stop.map (1000 * ·)⟩
/-- `fleet.AllocationInstant`, in nanoseconds. -/
def floor (instant : Int) : Int := 1000 * (instant / 1000)

/-- The database counts microseconds. Dropping the nanoseconds of the question never changes the answer. -/
@[rule "B-BR-EMP-226"]
theorem the_rounded_instant_has_the_same_answer (p : Period) (instant : Int) :
    (Period.nanos p).holds (floor instant) = (Period.nanos p).holds instant := by
  have low : decide (1000 * p.start ≤ floor instant) = decide (1000 * p.start ≤ instant) := by
    rw [decide_eq_decide, floor]; omega
  have high (e : Int) : decide (floor instant < 1000 * e) = decide (instant < 1000 * e) := by
    rw [decide_eq_decide, floor]; omega
  obtain ⟨start, stop⟩ := p
  cases stop with
  | none =>
    show (decide _ && true) = (decide _ && true)
    exact congr (congrArg and low) rfl
  | some e =>
    show (decide _ && decide _) = (decide _ && decide _)
    exact congr (congrArg and low) (high e)

/-! ### Assignments and blocks (B-BR-EMP-243, 244, 245, 298) -/

/-- Ending an assignment, or removing a block, changes nothing of what was, ends all that comes, and is done once. -/
@[rule "B-BR-EMP-243" "B-BR-EMP-244" "B-BR-EMP-298"]
theorem ending_keeps_the_past_and_happens_once (p ended : Period) (now : Int) (h : p.endAt now = some ended) :
    (∀ t, t < now → ended.holds t = p.holds t) ∧ (∀ t, now ≤ t → ended.holds t = false) ∧
      (∀ t, ended.holds t = true → p.holds t = true) ∧ ∀ later, now ≤ later → ended.endAt later = none := by
  simp only [Period.endAt] at h
  split at h
  · simp at h
  · rename_i open_
    simp only [Option.some.injEq] at h; subst h
    have stop : ∀ e, p.stop = some e → now < e := by
      intro e he
      simp only [Period.phase, he, Option.some.injEq, Option.any_some, decide_eq_true_eq] at open_
      split at open_ <;> simp_all <;> omega
    refine ⟨fun t early => ?_, fun t late => ?_, fun t holds => ?_, fun later le => ?_⟩
    · simp only [Period.holds, Option.all_some]
      cases he : p.stop with
      | none => simp only [Option.all_none]; by_cases p.start ≤ t <;> simp_all <;> omega
      | some e =>
        have := stop e he
        simp only [Option.all_some]
        by_cases s : p.start ≤ t
        · simp only [s, decide_true, Bool.true_and, decide_eq_decide]; omega
        · simp [s]
    · simp only [Period.holds, Option.all_some, Bool.and_eq_false_iff, decide_eq_false_iff_not]; omega
    · simp only [Period.holds, Option.all_some, Bool.and_eq_true, decide_eq_true_eq] at holds ⊢
      refine ⟨holds.1, ?_⟩
      cases he : p.stop with
      | none => rfl
      | some e => have := stop e he; simp only [Option.all_some, decide_eq_true_eq]; omega
    · have over : (⟨p.start, some (max now p.start)⟩ : Period).phase later = .ended := by
        simp only [Period.phase, Option.some.injEq, Option.any_some, decide_eq_true_eq]
        rw [ite_eq_left (by omega)]
      simp [Period.endAt, over]

/-- A new primary that replaces another: at every instant one of the two answers for the asset, and never both. -/
@[rule "B-BR-EMP-244"]
theorem replacing_leaves_no_gap_and_no_overlap (old ended : Period) (start t : Int)
    (h : old.endAt start = some ended) :
    ¬(ended.holds t = true ∧ (⟨start, none⟩ : Period).holds t = true) ∧
      (old.holds t = true → ended.holds t = true ∨ (⟨start, none⟩ : Period).holds t = true) := by
  obtain ⟨past, future, _, _⟩ := ending_keeps_the_past_and_happens_once old ended start h
  constructor
  · intro ⟨a, b⟩
    simp only [Period.holds, Option.all_none, Bool.and_true, decide_eq_true_eq] at b
    simp [future t b] at a
  · intro held
    by_cases early : t < start
    · exact .inl (by rw [past t early]; exact held)
    · exact .inr (by simp [Period.holds, Int.not_lt.mp early])

/-- `fleet.ValidNewBlock`; an unknown reason kind is not one of the list. -/
def canBlock (known : Bool) (p : Period) (now : Int) : Bool :=
  known && decide (now ≤ p.start) && p.stop.all fun e => decide (p.start < e)

/-- A block never reaches back in time: nothing that was done before it was written becomes wrong. -/
@[rule "B-BR-EMP-298"]
theorem a_block_never_covers_the_past (known : Bool) (p : Period) (now t : Int) (h : canBlock known p now = true)
    (before : t < now) : known = true ∧ p.holds t = false := by
  simp only [canBlock, Bool.and_eq_true, decide_eq_true_eq] at h
  refine ⟨h.1.1, ?_⟩
  simp only [Period.holds, Bool.and_eq_false_iff, decide_eq_false_iff_not]
  exact .inl (by omega)

/-! ### Reservations (B-BR-EMP-294, 296, 297) -/

/-- `fleet.ValidNewReservation`, in minutes. -/
def canReserve (start stop tolerance now : Int) : Bool :=
  decide (now < start) && decide (start < stop) && decide (15 ≤ tolerance) && decide (tolerance ≤ 240)

theorem deadline_bounds (r : Reservation) : (r.deadline = r.stop ∨ r.deadline = r.start + r.tolerance) ∧
    r.deadline ≤ r.stop ∧ r.deadline ≤ r.start + r.tolerance := by
  simp only [Reservation.deadline]; split <;> omega

/-- A reservation is not born expired or missed, and it holds nothing at the instant of the request. -/
@[rule "B-BR-EMP-294"]
theorem a_new_reservation_is_alive_and_only_ahead (r : Reservation) (now : Int)
    (new : r.state = .requested ∨ r.state = .confirmed) (h : canReserve r.start r.stop r.tolerance now = true) :
    r.stateAt now = r.state ∧ ∀ t, t ≤ now → r.holds t now = false := by
  simp only [canReserve, Bool.and_eq_true, decide_eq_true_eq] at h
  constructor
  · rcases new with s | s
    · simp only [Reservation.stateAt, s]; rw [ite_eq_right (by omega)]
    · have := deadline_bounds r
      simp only [Reservation.stateAt, s]; rw [ite_eq_right (by omega)]
  · intro t past
    simp only [Reservation.holds, Bool.and_eq_false_iff, decide_eq_false_iff_not]
    exact .inl (by omega)

/-- What the job stores, when it runs at that instant. -/
def settled (r : Reservation) (now : Int) : Reservation := { r with state := r.stateAt now }

/-- The job may run late, twice or never: who reads the reservation or the asset gets the same answer. -/
@[rule "B-BR-EMP-296"]
theorem a_stopped_job_changes_no_answer (r : Reservation) (ran now at_ : Int) (le : ran ≤ now) :
    (settled r ran).stateAt now = r.stateAt now ∧ (settled r ran).holds at_ now = r.holds at_ now ∧
      settled (settled r ran) ran = settled r ran := by
  have same : ∀ later, ran ≤ later → (settled r ran).stateAt later = r.stateAt later := by
    intro later le
    have line (b : Booking) : ({ r with state := b } : Reservation).deadline = r.deadline := rfl
    cases s : r.state <;> simp only [settled, Reservation.stateAt, s, line]
    · by_cases d : r.start ≤ ran
      · simp only [d, ite_true]; rw [ite_eq_left (by omega)]
      · simp only [d, ite_false]
    · by_cases d : r.deadline ≤ ran
      · simp only [d, ite_true]; rw [ite_eq_left (by omega)]
      · simp only [d, ite_false]
  refine ⟨same now le, ?_, ?_⟩
  · have := same now le
    simp only [Reservation.holds, Reservation.holdEnd, this]
    rfl
  · have := same ran (Int.le_refl _)
    simp only [settled] at this ⊢
    simp only [this]

/-- The server judges a command by the state at its own instant, also when no job has stored it. -/
def command (r : Reservation) (now : Int) (step : Step) : Option Booking := (r.stateAt now).after step

/-- When the time is over, or somebody cancelled, no command brings the reservation back, now or later. -/
@[rule "B-BR-EMP-297"]
theorem what_ended_is_not_confirmed_or_cancelled (r : Reservation) (now later : Int) (le : now ≤ later)
    (over : r.stateAt now ≠ .requested) (over2 : r.stateAt now ≠ .confirmed) :
    command r later .confirm = none ∧ command r later .cancel = none := by
  have same : r.stateAt later = r.stateAt now := by
    cases s : r.state
    case requested =>
      simp only [Reservation.stateAt, s] at over ⊢
      split at over
      · rw [ite_eq_left (by omega), ite_eq_left (by assumption)]
      · simp at over
    case confirmed =>
      simp only [Reservation.stateAt, s] at over2 ⊢
      split at over2
      · rw [ite_eq_left (by omega), ite_eq_left (by assumption)]
      · simp at over2
    all_goals simp only [Reservation.stateAt, s]
  simp only [command, same]
  cases e : r.stateAt now <;> simp_all [Booking.after]

theorem cancelled_hold_end (r : Reservation) (cancelled now : Int) (ever : r.confirmed = true) :
    ({ r with state := .cancelled, cancelledAt := some cancelled } : Reservation).holdEnd now =
      if r.start < min r.stop cancelled then some (min r.stop cancelled) else none := by
  simp only [Reservation.holdEnd, Reservation.stateAt, ever, ite_true, Option.map_some, Option.filter_some,
    decide_eq_true_eq]

/-- From the cancellation on the asset is free of the reservation. What it held before stays true. -/
@[rule "B-BR-EMP-297"]
theorem a_cancellation_releases_the_rest_of_the_window (r : Reservation) (cancelled t : Int)
    (was : r.stateAt cancelled = .confirmed) (ever : r.confirmed = true) :
    let after := { r with state := .cancelled, cancelledAt := some cancelled }
    (cancelled ≤ t → after.holds t t = false) ∧ (t < cancelled → after.holds t cancelled = r.holds t cancelled) := by
  have inside : cancelled < r.stop := by
    have := deadline_bounds r
    cases s : r.state <;> simp only [Reservation.stateAt, s] at was
    · split at was <;> simp at was
    · split at was
      · simp at was
      · omega
    all_goals simp at was
  constructor
  · intro late
    simp only [Reservation.holds, cancelled_hold_end r cancelled _ ever]
    split
    · simp only [Option.any_some, Bool.and_eq_false_iff, decide_eq_false_iff_not]; omega
    · simp
  · intro early
    simp only [Reservation.holds, cancelled_hold_end r cancelled _ ever]
    by_cases s : r.start ≤ t
    · have one : r.start < min r.stop cancelled := by omega
      have two : r.start < r.stop := by omega
      have three : t < r.stop := by omega
      have four : t < min r.stop cancelled := by omega
      simp only [one, four, Reservation.holdEnd, ever, was, Option.filter_some, two, three, ite_true, decide_true,
        Option.any_some]
    · simp [s]

/-! ### Availability (B-BR-EMP-299) -/

/-- The kind of a cause, in the order of the table of §6.2. -/
inductive Source | lifecycle | use | maintenance | block | checklist | reservation
  deriving DecidableEq, Repr

def Source.status : Source → Status
  | lifecycle => .unavailable | use => .inUse | maintenance => .inMaintenance
  | block => .blocked | checklist => .blocked | reservation => .reserved

/-- One line of the answer: where it comes from, its number and its period. It names no person and no purpose. -/
structure Cause where
  source : Source
  id : Nat
  period : Option Period
  deriving DecidableEq

def Cause.before (a b : Cause) : Bool :=
  let start (c : Cause) : Int := (c.period.map (·.start)).getD 0
  decide (start a < start b) || (decide (start a = start b) && decide (a.id ≤ b.id))

def lines (source : Source) (facts : List Fact) : List Cause :=
  (facts.map fun f => ⟨source, f.id, some f.period⟩).mergeSort Cause.before

def bookings (f : Facts) (at_ now : Int) : List Cause :=
  ((MoneyFleetUse.reserving f at_ now).map fun r => ⟨.reservation, r.id, some ⟨r.start, r.holdEnd now⟩⟩).mergeSort
    Cause.before

/-- `Assessment.Causes`. -/
def causes (f : Facts) (at_ now : Int) : List Cause :=
  (if f.life = .active then [] else [⟨.lifecycle, 0, none⟩]) ++
    lines .use (f.uses.map fun u => ⟨u.id, ⟨u.period.start, none⟩⟩) ++
    lines .maintenance (MoneyFleetUse.applying f.holds at_) ++ lines .block (MoneyFleetUse.applying f.blocks at_) ++
    lines .checklist (MoneyFleetUse.applying f.checklists at_) ++ bookings f at_ now

theorem mem_lines (source : Source) (facts : List Fact) (c : Cause) :
    c ∈ lines source facts ↔ ∃ f ∈ facts, c = ⟨source, f.id, some f.period⟩ := by
  simp only [lines, List.mem_mergeSort, List.mem_map, eq_comm]

/-- A vehicle out of service, every trip, and every maintenance, block, checklist and reservation that is in the
way at that instant is in the answer, and none that is not. -/
@[rule "B-BR-EMP-299"]
theorem the_answer_lists_exactly_what_applies (f : Facts) (at_ now : Int) :
    (f.life ≠ .active → ⟨.lifecycle, 0, none⟩ ∈ causes f at_ now) ∧
      (∀ u ∈ f.uses, ⟨.use, u.id, some ⟨u.period.start, none⟩⟩ ∈ causes f at_ now) ∧
      (∀ x ∈ f.checklists, ⟨.checklist, x.id, some x.period⟩ ∈ causes f at_ now ∨ x.period.holds at_ = false) ∧
      (∀ x ∈ f.holds, ⟨.maintenance, x.id, some x.period⟩ ∈ causes f at_ now ∨ x.period.holds at_ = false) ∧
      (∀ x ∈ f.blocks, ⟨.block, x.id, some x.period⟩ ∈ causes f at_ now ∨ x.period.holds at_ = false) ∧
      (∀ r ∈ f.reservations, r.holds at_ now = true →
        ⟨.reservation, r.id, some ⟨r.start, r.holdEnd now⟩⟩ ∈ causes f at_ now) ∧
      (∀ c ∈ causes f at_ now, c.source = .lifecycle → f.life ≠ .active) ∧
      ∀ c ∈ causes f at_ now, c.source ≠ .lifecycle → c.source ≠ .use →
        ∃ p, c.period = some p ∧ p.holds at_ = true := by
  refine ⟨fun out => ?_, fun u mem => ?_, fun x mem => ?_, fun x mem => ?_, fun x mem => ?_, fun r mem holds => ?_,
    fun c mem life => ?_, fun c mem notLife notUse => ?_⟩
  · simp only [causes, List.mem_append]
    exact .inl (.inl (.inl (.inl (.inl (by simp [out])))))
  · simp only [causes, List.mem_append, mem_lines]
    exact .inl (.inl (.inl (.inl (.inr ⟨_, List.mem_map.mpr ⟨u, mem, rfl⟩, rfl⟩))))
  · cases h : x.period.holds at_ with
    | false => exact .inr rfl
    | true =>
      refine .inl ?_
      simp only [causes, List.mem_append, mem_lines]
      exact .inl (.inr ⟨x, List.mem_filter.mpr ⟨mem, h⟩, rfl⟩)
  · cases h : x.period.holds at_ with
    | false => exact .inr rfl
    | true =>
      refine .inl ?_
      simp only [causes, List.mem_append, mem_lines]
      exact .inl (.inl (.inl (.inr ⟨x, List.mem_filter.mpr ⟨mem, h⟩, rfl⟩)))
  · cases h : x.period.holds at_ with
    | false => exact .inr rfl
    | true =>
      refine .inl ?_
      simp only [causes, List.mem_append, mem_lines]
      exact .inl (.inl (.inr ⟨x, List.mem_filter.mpr ⟨mem, h⟩, rfl⟩))
  · simp only [causes, List.mem_append]
    refine .inr ?_
    simp only [bookings, List.mem_mergeSort, List.mem_map]
    exact ⟨r, List.mem_filter.mpr ⟨mem, holds⟩, rfl⟩
  · simp only [causes, List.mem_append, mem_lines] at mem
    rcases mem with ((((m | m) | m) | m) | m) | m
    · intro active; simp [active] at m
    · obtain ⟨x, _, rfl⟩ := m; simp at life
    · obtain ⟨x, _, rfl⟩ := m; simp at life
    · obtain ⟨x, _, rfl⟩ := m; simp at life
    · obtain ⟨x, _, rfl⟩ := m; simp at life
    · simp only [bookings, List.mem_mergeSort, List.mem_map] at m
      obtain ⟨r, _, rfl⟩ := m; simp at life
  · simp only [causes, List.mem_append, mem_lines] at mem
    rcases mem with ((((m | m) | m) | m) | m) | m
    · split at m
      · simp at m
      · simp only [List.mem_singleton] at m; subst m; exact absurd rfl notLife
    · obtain ⟨x, _, rfl⟩ := m; exact absurd rfl notUse
    · obtain ⟨x, m, rfl⟩ := m; exact ⟨_, rfl, (List.mem_filter.mp m).2⟩
    · obtain ⟨x, m, rfl⟩ := m; exact ⟨_, rfl, (List.mem_filter.mp m).2⟩
    · obtain ⟨x, m, rfl⟩ := m; exact ⟨_, rfl, (List.mem_filter.mp m).2⟩
    · simp only [bookings, List.mem_mergeSort, List.mem_map] at m
      obtain ⟨r, m, rfl⟩ := m
      have holds := (List.mem_filter.mp m).2
      refine ⟨_, rfl, ?_⟩
      simp only [Reservation.holds, Bool.and_eq_true, decide_eq_true_eq, Option.any_eq_true] at holds
      obtain ⟨low, e, he, high⟩ := holds
      simp [Period.holds, he, low, high]

theorem lines_head (source : Source) (facts : List Fact) (rest : List Cause) :
    ((lines source facts ++ rest).head?.map (·.source.status)) =
      if facts = [] then rest.head?.map (·.source.status) else some source.status := by
  cases facts with
  | nil => simp [lines]
  | cons x l =>
    have full : lines source (x :: l) ≠ [] := by
      intro e
      have : (⟨source, x.id, some x.period⟩ : Cause) ∈ lines source (x :: l) := (mem_lines ..).mpr ⟨x, by simp, rfl⟩
      simp [e] at this
    obtain ⟨c, l2, e⟩ := List.exists_cons_of_ne_nil full
    have : c ∈ lines source (x :: l) := by simp [e]
    obtain ⟨y, _, rfl⟩ := (mem_lines ..).mp this
    simp [e]

/-- The word that people see is the one of the first cause; without any cause the asset is available. -/
@[rule "B-BR-EMP-299"]
theorem the_state_is_the_one_of_the_first_cause (f : Facts) (at_ now : Int) :
    MoneyFleetUse.status f at_ now = ((causes f at_ now).head?.map (·.source.status)).getD .available := by
  have last : (bookings f at_ now).head?.map (·.source.status) =
      if MoneyFleetUse.reserving f at_ now = [] then none else some .reserved := by
    cases r : MoneyFleetUse.reserving f at_ now with
    | nil => simp [bookings, r]
    | cons x l =>
      cases b : bookings f at_ now with
      | nil =>
        have : (⟨.reservation, x.id, some ⟨x.start, x.holdEnd now⟩⟩ : Cause) ∈ bookings f at_ now := by
          simp only [bookings, List.mem_mergeSort, List.mem_map]
          exact ⟨x, by simp [r], rfl⟩
        simp [b] at this
      | cons c l2 =>
        have : c ∈ bookings f at_ now := by simp [b]
        simp only [bookings, List.mem_mergeSort, List.mem_map] at this
        obtain ⟨y, _, rfl⟩ := this
        rfl
  simp only [causes, MoneyFleetUse.status, List.append_assoc]
  by_cases life : f.life = .active
  · simp only [life, ite_true, List.nil_append, lines_head, last, ne_eq, not_true_eq_false, ite_false,
      List.map_eq_nil_iff]
    repeat' split
    all_goals simp_all [Source.status]
  · simp [life, Source.status]

/-! ### Cases -/

def reasonCases : Array Json :=
  let long (n : Nat) (c : Char) := String.ofList (List.replicate n c)
  (["", " ", "Sold", " Sold ", "\t", "Sold\n", "a\u0000b", "a\u007fb", "a\u0085b", "\u00a0", "\u3000\u2003",
      "\u1680\u2000\u200a", "\u2028\u2029\u202f\u205f", "\u200b", "é",
      long 280 'a', long 281 'a', long 280 'é', long 281 'é', long 280 '😀', long 281 '😀',
      long 280 ' ', long 279 ' ' ++ "a", long 280 ' ' ++ "a"].map fun (text : String) =>
    vector (Json.str text) (said text.toList)).toArray

def instantCases : Array Json :=
  let periods : List Period := [⟨0, none⟩, ⟨0, some 3⟩, ⟨-2, some 1⟩, ⟨3, some 4⟩]
  (periods.flatMap fun p => [-2001, -2000, -1999, -1, 0, 1, 999, 1000, 2999, 3000, 3001, 3999, 4000].map fun t =>
    vector (Json.mkObj [("from", toJson p.start), ("to", MoneyFleetUse.optional p.stop), ("nanos", toJson (t : Int))])
      (Json.mkObj [("floor", toJson (floor t)), ("holds", (Period.nanos p).holds t)])).toArray

def blockCases : Array Json :=
  let kinds := [("ADMINISTRATIVE", true), ("SAFETY", true), ("DOCUMENT", true), ("INVESTIGATION", true),
    ("LENT_OUT", true), ("", false), ("safety", false), ("OTHER", false)]
  let periods : List Period := [⟨10, none⟩, ⟨10, some 20⟩, ⟨10, some 11⟩, ⟨10, some 10⟩, ⟨10, some 9⟩]
  let one (kind : String × Bool) (p : Period) (now : Int) :=
    vector (Json.mkObj [("kind", kind.1), ("period", p.json), ("now", toJson now)])
      (Json.mkObj [("allowed", canBlock kind.2 p now),
        ("removed", MoneyFleetUse.optional (if p.stop.any (· < p.start) then none else (p.endAt now).bind (·.stop)))])
  ((kinds.map fun k => one k ⟨10, some 20⟩ 10) ++
    periods.flatMap fun p => [9, 10, 11, 19, 20, 21].map fun now => one ("SAFETY", true) p now).toArray

def newCases : Array Json :=
  (([(10, 40, 60), (10, 11, 60), (10, 10, 60), (10, 9, 60), (10, 400, 14), (10, 400, 15), (10, 400, 240),
      (10, 400, 241)] : List (Int × Int × Int)).flatMap fun (start, stop, tolerance) =>
    ([8, 9, 10, 11] : List Int).map fun now =>
      vector (Json.mkObj [("from", toJson start), ("to", toJson stop), ("tolerance", toJson tolerance),
          ("now", toJson now)])
        (canReserve start stop tolerance now)).toArray

/-- A command given at `now`, with what the job had stored at `ran` when it ran at all. -/
def settledCases : Array Json :=
  let list : List Reservation := [MoneyFleetUse.window .requested false, MoneyFleetUse.window .confirmed true,
    MoneyFleetUse.window .confirmed true none true, MoneyFleetUse.window .cancelled true (some 150),
    MoneyFleetUse.window .cancelled true (some 100), MoneyFleetUse.window .cancelled true (some 119),
    MoneyFleetUse.window .cancelled true (some 120), MoneyFleetUse.window .cancelled true (some 121),
    MoneyFleetUse.window .noShow true, MoneyFleetUse.window .fulfilled true, MoneyFleetUse.window .expired false]
  (list.flatMap fun r => ([(99, 99), (99, 100), (100, 100), (100, 159), (129, 130), (130, 170), (159, 160), (160, 160),
      (150, 300)] : List (Int × Int)).map fun (ran, now) =>
    vector (Json.mkObj [("reservation", r.json), ("ran", toJson ran), ("now", toJson now)])
      (Json.mkObj [("stored", (settled r ran).state.code), ("state", (r.stateAt now).code), ("holds", r.holds 120 now),
        ("confirm", ((command r now .confirm).map Booking.code).getD ""),
        ("cancel", ((command r now .cancel).map Booking.code).getD "")])).toArray

def Source.code : Source → String
  | lifecycle => "LIFECYCLE" | use => "ACTIVE_USE" | maintenance => "MAINTENANCE_HOLD" | block => "BLOCK"
  | checklist => "CHECKLIST_RUN" | reservation => "RESERVATION"

def Cause.json (c : Cause) : Json :=
  Json.mkObj [("status", c.source.status.code), ("source", c.source.code), ("id", c.id),
    ("from", MoneyFleetUse.optional (c.period.map (·.start))), ("to", MoneyFleetUse.optional (c.period.bind (·.stop)))]

def availabilityCase (f : Facts) (at_ now : Int) : Json :=
  let facts (list : List Fact) := Json.arr (list.map (·.json)).toArray
  vector (Json.mkObj [("life", f.life.code), ("uses", facts f.uses), ("holds", facts f.holds),
      ("blocks", facts f.blocks), ("checklists", facts f.checklists),
      ("reservations", Json.arr (f.reservations.map (·.json)).toArray),
      ("at", toJson at_), ("now", toJson now)])
    (Json.mkObj [("status", (MoneyFleetUse.status f at_ now).code),
      ("causes", Json.arr ((causes f at_ now).map (·.json)).toArray)])

def availabilityCases : Array Json :=
  let free : Facts := ⟨.active, [], [], [], [], []⟩
  let fact (id : Nat) (start : Int) (stop : Option Int) : Fact := ⟨id, ⟨start, stop⟩⟩
  let booked := MoneyFleetUse.window .confirmed true
  let full : Facts := ⟨.inactive, [fact 2 90 none, fact 1 90 none, fact 3 80 none],
    [fact 1 110 (some 200), fact 2 100 none, fact 3 130 none],
    [fact 2 100 (some 280), fact 1 100 (some 281), fact 4 0 (some 100)], [fact 1 50 none],
    [{ booked with id := 2 }, booked, MoneyFleetUse.window .requested false]⟩
  let times : List Int := [79, 99, 100, 109, 110, 129, 130, 159, 160, 199, 200, 279, 280, 281]
  ((times.map fun t => availabilityCase full t t) ++
    (times.map fun t => availabilityCase { full with life := .active, uses := [] } t 100) ++
    (times.map fun t => availabilityCase { full with life := .active, uses := [], holds := [] } t t) ++
    (times.map fun t => availabilityCase { free with reservations := full.reservations } t t) ++
    ([.draft, .active, .inactive, .disposed, .archived].map fun life => availabilityCase { free with life } 120 120) ++
    [availabilityCase { free with checklists := [fact 1 100 (some 120)] } 119 119,
      availabilityCase { free with checklists := [fact 1 100 (some 120)] } 120 120,
      availabilityCase { free with uses := [fact 1 100 none] } 120 120]).toArray

def vectors : List Vectors :=
  [ ⟨"emp2/fleet-text", ["B-BR-EMP-203"], reasonCases⟩,
    ⟨"emp2/allocation-instant", ["B-BR-EMP-226"], instantCases⟩,
    ⟨"emp2/fleet-block", ["B-BR-EMP-298"], blockCases⟩,
    ⟨"emp2/reservation-new", ["B-BR-EMP-294"], newCases⟩,
    ⟨"emp2/reservation-settled", ["B-BR-EMP-296", "B-BR-EMP-297"], settledCases⟩,
    ⟨"emp2/availability", ["B-BR-EMP-299"], availabilityCases⟩ ]

end Abastevo.Emp2Fleet

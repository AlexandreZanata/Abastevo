import Abastevo.Rules.AccessApi
import Abastevo.Rules.FuelingsMaintenance

/-! Maintenance (`docs/enterprise/contract.md`, B-BR-EMP-574 to 577 and 579, and BR-MAINT-003, 005, 010, 012, 035 and 038 of
`docs/enterprise/modules/maintenance.md`): the next service and the scale of its meter, the day that the kilometres
announce, who approves a repair, the time that a vehicle was stopped and the state of an expiry. The triggers, the quote
and the states of a work order are the ones of `FuelingsMaintenance`. -/

namespace Abastevo.Emp5Maintenance

open Lean
open AccessApi (Day daysIn)
open FuelingsMaintenance (Quote decideQuote WO follows undecided Line total)

/-! ### The next service (B-BR-EMP-574, BR-MAINT-010). Metres or seconds of use. -/

/-- `RebaseNextMeter`. -/
def next (scheduled : Bool) (due done interval : Int) : Int := if scheduled then due + interval else done + interval

/-- The due value after each service of a list, given by the meter at which it was done. -/
def dues (scheduled : Bool) (interval : Int) (due : Int) (services : List Int) : Int :=
  services.foldl (fun due done => next scheduled due done interval) due

/-- A fixed schedule never drifts: after any number of services, early or late, the next one is at the first due value
plus one interval for each. -/
@[rule "B-BR-EMP-574" "BR-MAINT-010"]
theorem a_fixed_schedule_never_drifts (interval due : Int) (services : List Int) :
    dues true interval due services = due + services.length * interval := by
  induction services generalizing due with
  | nil => simp [dues]
  | cons s rest ih =>
    have : dues true interval due (s :: rest) = dues true interval (due + interval) rest := by simp [dues, next]
    rw [this, ih]
    simp only [List.length_cons, Int.natCast_add, Int.natCast_one, Int.add_mul]
    omega

/-- Counted from the real service, only the last one matters: the vehicle always has a whole interval ahead. -/
@[rule "B-BR-EMP-574" "BR-MAINT-010"]
theorem the_real_service_starts_a_whole_interval (interval due last : Int) (services : List Int) :
    dues false interval due (services ++ [last]) = last + interval := by simp [dues, next]

/-! A meter that was replaced or reset goes on from another value, so the same use has two scales. -/

/-- `Carried`: a due value of the meter of the last service on the scale of the meter of now. That one showed `start` at
the last service and `moved` is the use since then; `last` is what the meter shows now. `none` after a gap. -/
def carried (due start : Int) (moved : Option Int) (last : Int) : Option Int := moved.map fun m => due - (start + m - last)

/-- A replaced meter leaves the same use until the service, and the same meter leaves the same due value. -/
@[rule "BR-MAINT-003" "BR-MAINT-010"]
theorem a_replaced_meter_leaves_the_same_use (due start moved last d : Int) (h : carried due start (some moved) last = some d) :
    d - last = due - (start + moved) ∧ (last = start + moved → d = due) := by
  simp only [carried, Option.map_some, Option.some.injEq] at h
  omega

/-- A fixed schedule goes on across a replaced meter: what is left grows by exactly one interval. -/
@[rule "BR-MAINT-003" "BR-MAINT-010"]
theorem a_fixed_schedule_goes_on_after_a_replaced_meter (due start moved last done interval d : Int)
    (h : carried due start (some moved) last = some d) :
    next true d done interval - last = due - (start + moved) + interval := by
  have := (a_replaced_meter_leaves_the_same_use _ _ _ _ _ h).1
  simp only [next, ite_true]
  omega

/-- How far a value is from a range. -/
def apart (v low high : Int) : Int := max (max (low - v) (v - high)) 0

/-- `Scale`: what a value of the end of the day of a service needs to be on the scale on which the service was read.
`before` and `after` are the last readings before the day and up to its end, and `moved` is the use between them. -/
def scale (before after : Int) (moved : Option Int) (service : Int) : Option Int :=
  match moved with
  | none => if apart service after after ≤ apart service before before then some 0 else none
  | some m =>
    if apart service before (before + m) < apart service (after - m) after then some (before + m - after) else some 0

/-- A meter that nobody replaced has one scale, whatever the value of the service. -/
@[rule "BR-MAINT-003"]
theorem one_meter_has_one_scale (before moved service : Int) : scale before (before + moved) (some moved) service = some 0 := by
  simp only [scale]
  split
  · simp only [Option.some.injEq]; omega
  · rfl

/-- A service read on the meter that left that day keeps the scale of that meter, and the use after it is then counted
from a value of that meter. -/
@[rule "BR-MAINT-003"]
theorem a_service_before_the_replacement_keeps_its_meter (before after moved service : Int)
    (old : before ≤ service ∧ service ≤ before + moved) (new : service < after - moved ∨ after < service) :
    ∃ d, scale before after (some moved) service = some d ∧ after + d = before + moved := by
  refine ⟨before + moved - after, ?_, by omega⟩
  simp only [scale]
  split
  · rfl
  · rename_i far; unfold apart at far; omega

/-- A service read on the meter that entered that day needs no other scale. -/
@[rule "BR-MAINT-003"]
theorem a_service_after_the_replacement_uses_the_new_meter (before after moved service : Int)
    (new : after - moved ≤ service ∧ service ≤ after) : scale before after (some moved) service = some 0 := by
  simp only [scale]
  split
  · rename_i near; unfold apart at near; omega
  · rfl

/-- After a gap on that day the use is unknown unless the service was read near the meter that stayed. -/
@[rule "BR-MAINT-003" "BR-MAINT-009"]
theorem a_gap_on_the_day_of_the_service_is_not_zero (before after service : Int) :
    scale before after none service = none ↔ apart service before before < apart service after after := by
  simp only [scale]
  split <;> simp <;> omega

/-- The days until the kilometres that are left are used, at the pace of the window: `none` without a pace, and with
readings less than 7 or more than 30 days apart. -/
def projected (left days used : Int) : Option Int :=
  if 0 < left ∧ (7 ≤ days ∧ days ≤ 30) ∧ 0 < used then some ((left * days + (used - 1)) / used) else none

/-- No day is announced from readings that are too close or too old, nor without use, nor after the limit. -/
@[rule "BR-MAINT-012" "B-BR-EMP-574"]
theorem a_day_needs_a_week_of_use_inside_the_last_month (left days used : Int) :
    (projected left days used).isSome = true ↔ 0 < left ∧ 7 ≤ days ∧ days ≤ 30 ∧ 0 < used := by
  unfold projected
  split
  · rename_i yes; simp only [Option.isSome_some, true_iff]; exact ⟨yes.1, yes.2.1.1, yes.2.1.2, yes.2.2⟩
  · rename_i no
    simp only [Option.isSome_none, Bool.false_eq_true, false_iff]
    exact fun yes => no ⟨yes.1, ⟨yes.2.1, yes.2.2.1⟩, yes.2.2.2⟩

/-- The announced day is the first one on which the pace of the window has used all that is left. -/
@[rule "BR-MAINT-012" "B-BR-EMP-574"]
theorem the_projected_day_is_the_first_that_uses_what_is_left (left days used d : Int)
    (h : projected left days used = some d) : left * days ≤ d * used ∧ (d - 1) * used < left * days ∧ 1 ≤ d := by
  unfold projected at h
  split at h
  · rename_i pos
    obtain ⟨l, p, u⟩ := pos
    have most := Int.mul_pos l (show 0 < days by omega)
    simp only [Option.some.injEq] at h
    have e := Int.mul_ediv_add_emod (left * days + (used - 1)) used
    have r := Int.emod_nonneg (left * days + (used - 1)) (show used ≠ 0 by omega)
    have t := Int.emod_lt_of_pos (left * days + (used - 1)) u
    rw [h] at e
    rw [Int.sub_mul, Int.mul_comm d used]
    refine ⟨by omega, by omega, ?_⟩
    by_cases one : 1 ≤ d
    · exact one
    · have : used * d ≤ used * 0 := Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
      omega
  · simp at h

/-- A corrected reading that shows more use never moves the announced day later. -/
@[rule "BR-MAINT-012"]
theorem more_use_never_delays_the_day (left days used more a b : Int) (up : 0 ≤ more) (_ : more < left)
    (h : projected left days used = some a) (k : projected (left - more) days (used + more) = some b) : b ≤ a := by
  have pos : 0 < days ∧ 0 < used := by
    have := (a_day_needs_a_week_of_use_inside_the_last_month left days used).mp (by simp [h]); omega
  have x := the_projected_day_is_the_first_that_uses_what_is_left _ _ _ _ h
  have y := the_projected_day_is_the_first_that_uses_what_is_left _ _ _ _ k
  by_cases le : b ≤ a
  · exact le
  · have u : a * (used + more) ≤ (b - 1) * (used + more) := Int.mul_le_mul_of_nonneg_right (by omega) (by omega)
    have v : a * used ≤ a * (used + more) := Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
    have w : (left - more) * days ≤ left * days := Int.mul_le_mul_of_nonneg_right (by omega) (by omega)
    omega

/-- `AnnouncedDay`: an estimate of more than ten years, the longest interval by time, announces nothing. -/
def announced (left days used : Int) : Option Int := (projected left days used).filter (· ≤ 3650)

/-- A vehicle that hardly moves announces no day, and every other estimate is shown as it is. -/
@[rule "BR-MAINT-012"]
theorem no_day_is_announced_beyond_ten_years (left days used d : Int) :
    announced left days used = some d ↔ projected left days used = some d ∧ d ≤ 3650 := by
  simp only [announced, Option.filter_eq_some_iff, decide_eq_true_eq]

/-! ### The day of the next service (BR-MAINT-005) -/

def Real (d : Day) : Prop := 1 ≤ d.month ∧ d.month ≤ 12 ∧ 1 ≤ d.day ∧ d.day ≤ daysIn d.year d.month

/-- The order of the calendar. -/
def notAfter (a b : Day) : Prop := a.index < b.index ∨ (a.index = b.index ∧ a.day ≤ b.day)

/-- Months keep the day of the month, or stop at the last day of a shorter one. -/
def addMonths (d : Day) (n : Nat) : Day :=
  let i := d.index + n
  ⟨i / 12, i % 12 + 1, min d.day (daysIn (i / 12) (i % 12 + 1))⟩

def tomorrow (d : Day) : Day :=
  if d.day < daysIn d.year d.month then { d with day := d.day + 1 }
  else if d.month = 12 then ⟨d.year + 1, 1, 1⟩ else ⟨d.year, d.month + 1, 1⟩

def addDays (d : Day) : Nat → Day | 0 => d | n + 1 => tomorrow (addDays d n)

/-- `AddIntervalDay`: the months first, then the days. -/
def addInterval (d : Day) (months days : Nat) : Day := addDays (if months = 0 then d else addMonths d months) days

theorem days_in_a_month (y m : Nat) : 28 ≤ daysIn y m ∧ daysIn y m ≤ 31 := by
  unfold daysIn; split <;> split <;> omega

theorem index_of (i day : Nat) : (⟨i / 12, i % 12 + 1, day⟩ : Day).index = i := by simp only [Day.index]; omega

/-- A service each month never falls into the month after: the due day is in the month that is asked for, on the same
day of the month, or on its last day when that month is shorter. -/
@[rule "BR-MAINT-005"]
theorem months_never_spill_into_the_next_one (d : Day) (n : Nat) (real : Real d) :
    let due := addMonths d n
    Real due ∧ due.index = d.index + n ∧ due.day ≤ d.day
      ∧ (d.day ≤ daysIn due.year due.month → due.day = d.day)
      ∧ (daysIn due.year due.month < d.day → due.day = daysIn due.year due.month) := by
  have size := days_in_a_month ((d.index + n) / 12) ((d.index + n) % 12 + 1)
  obtain ⟨_, _, low, _⟩ := real
  refine ⟨⟨?_, ?_, ?_, ?_⟩, index_of _ _, ?_, ?_, ?_⟩ <;> simp only [addMonths] <;> omega

/-- Who does the service later is never asked for the next one earlier. -/
@[rule "BR-MAINT-005"]
theorem a_later_service_is_never_due_earlier (a b : Day) (n : Nat) (order : notAfter a b) :
    notAfter (addMonths a n) (addMonths b n) := by
  simp only [notAfter] at order ⊢
  rw [show (addMonths a n).index = a.index + n from index_of _ _,
    show (addMonths b n).index = b.index + n from index_of _ _]
  rcases order with less | ⟨same, le⟩
  · exact Or.inl (by omega)
  · exact Or.inr ⟨by omega, by simp only [addMonths, same]; omega⟩

/-- Each day of an interval in days is the next real day of the calendar, across months and leap years. -/
@[rule "BR-MAINT-005"]
theorem an_interval_in_days_walks_the_calendar (d : Day) (n : Nat) (real : Real d) :
    Real (addDays d n) ∧ notAfter (addDays d n) (addDays d (n + 1)) ∧ addDays d n ≠ addDays d (n + 1) := by
  have step : ∀ e : Day, Real e → Real (tomorrow e) ∧ notAfter e (tomorrow e) ∧ e ≠ tomorrow e := by
    intro e ⟨a, b, c, f⟩
    unfold tomorrow
    split
    · refine ⟨⟨a, b, by simp only; omega, by simp only; omega⟩, Or.inr ⟨rfl, by simp only; omega⟩, fun same => ?_⟩
      have := congrArg Day.day same
      simp only at this; omega
    · split
      · rename_i last
        refine ⟨⟨by simp, by simp, by simp, by have := days_in_a_month (e.year + 1) 1; simp only; omega⟩,
          Or.inl (by simp only [Day.index]; omega), fun same => ?_⟩
        have := congrArg Day.year same
        simp only at this; omega
      · have size := days_in_a_month e.year (e.month + 1)
        refine ⟨⟨by simp, by simp only; omega, by simp, by simp only; omega⟩,
          Or.inl (by simp only [Day.index]; omega), fun same => ?_⟩
        have := congrArg Day.month same
        simp only at this; omega
  have all : Real (addDays d n) := by
    induction n with
    | zero => exact real
    | succ n ih => exact (step _ ih).1
  exact ⟨all, (step _ all).2⟩

/-! ### An expiry (B-BR-EMP-577, BR-MAINT-038) -/

inductive State | upcoming | due | overdue | done | skipped
  deriving DecidableEq, Repr

def State.code : State → String
  | upcoming => "UPCOMING" | due => "DUE" | overdue => "OVERDUE" | done => "DONE" | skipped => "SKIPPED"

def State.all : List State := [.upcoming, .due, .overdue, .done, .skipped]

/-- `EvaluateCompliance`. -/
def onDay (expiry today lead : Int) : State :=
  if expiry - today < 0 then .overdue else if expiry - today ≤ lead then .due else .upcoming

/-- `expiryState`: what is stored counts only when it ended the item; `renewed`, a later expiry of the same kind. -/
def expiryState (stored : State) (renewed : Bool) (expiry today lead : Int) : State :=
  if stored = .skipped ∨ stored = .done then stored else if renewed then .done else onDay expiry today lead

def State.step : State → Nat | upcoming => 0 | due => 1 | overdue => 2 | _ => 3

/-- Until it is renewed, an expiry is due from the first day of its warning to its own day and late from the next one,
whatever state was stored when it was recorded, and time never takes it back. -/
@[rule "B-BR-EMP-577"]
theorem an_expiry_follows_the_calendar (stored : State) (expiry today later lead : Int)
    (alive : stored ≠ .skipped ∧ stored ≠ .done) (window : 0 ≤ lead) (order : today ≤ later) :
    (expiryState stored false expiry today lead = .overdue ↔ expiry < today)
      ∧ (expiryState stored false expiry today lead = .due ↔ expiry - lead ≤ today ∧ today ≤ expiry)
      ∧ (expiryState stored false expiry today lead).step ≤ (expiryState stored false expiry later lead).step := by
  have open_ : ¬(stored = .skipped ∨ stored = .done) := fun h => h.elim alive.1 alive.2
  simp only [expiryState, open_, ite_false, Bool.false_eq_true, onDay]
  refine ⟨?_, ?_, ?_⟩
  · split
    · simp; omega
    · split <;> simp <;> omega
  · split
    · simp; omega
    · split <;> simp <;> omega
  · split <;> split <;> (try split) <;> (try split) <;> simp only [State.step] <;> omega

/-- A renewal ends the old item, and an item that stopped applying never comes back because of the calendar. -/
@[rule "B-BR-EMP-577"]
theorem a_renewed_or_skipped_item_asks_for_nothing (stored : State) (expiry today lead : Int) (renewed : Bool)
    (over : stored = .skipped ∨ stored = .done ∨ renewed = true) :
    let s := expiryState stored renewed expiry today lead
    s ≠ .due ∧ s ≠ .overdue ∧ s ≠ .upcoming ∧ (stored = .skipped → s = .skipped) := by
  cases stored <;> cases renewed <;> simp [expiryState] at over ⊢

/-! ### Who approves a repair (B-BR-EMP-575) -/

/-- No repair starts without an approval, and an approval is of another person than the one who asked and than the one
who chose the quote, for the exact amount of a quote that is still valid. -/
@[rule "B-BR-EMP-575"]
theorem a_repair_starts_only_after_another_person_approved (q : Quote) (before after : List WO) (s : WO)
    (new : undecided s = true) (h : follows s (before ++ .inExecution :: after) = true) :
    WO.approved ∈ before ∧ (decideQuote q = .next .approved → q.reviewer ≠ q.requester ∧ q.reviewer ≠ q.selector ∧
      ∃ amount, q.selected = some amount ∧ (q.approved = none ∨ q.approved = some amount) ∧
        ∀ day, q.validUntil = some day → q.today ≤ day) := by
  refine ⟨FuelingsMaintenance.no_execution_without_approval before after s new h, fun a => ?_⟩
  obtain ⟨x, y, _⟩ := FuelingsMaintenance.the_reviewer_is_another_person q _ a
  obtain ⟨_, _, _, amount, e, _, same, valid⟩ := FuelingsMaintenance.an_approval_is_of_the_selected_quote q a
  exact ⟨x, y, amount, e, same, valid⟩

/-- An invoice above the approved total by more than the tolerance is always seen, whatever the lines and the discount
say, and one inside it never is. -/
@[rule "B-BR-EMP-575"]
theorem an_overrun_never_hides (lines : List Line) (approved tolerance discount paid : Int)
    (t : FuelingsMaintenance.Total)
    (h : total lines approved tolerance discount paid = some t) :
    (t.overrun = true ↔ approved * tolerance < (paid - approved) * 100) ∧ (paid ≤ approved → t.overrun = false) := by
  have exact_ := FuelingsMaintenance.an_overrun_is_more_than_the_tolerance lines approved tolerance discount paid t h
  refine ⟨exact_, fun le => ?_⟩
  have valid : 0 ≤ approved ∧ 0 ≤ tolerance := by
    simp only [total] at h
    split at h
    · simp at h
    · omega
  have := Int.mul_nonneg valid.1 valid.2
  cases o : t.overrun
  · rfl
  · have := exact_.mp o; omega

/-! ### The time that a vehicle was stopped (B-BR-EMP-576). Seconds. -/

abbrev Hold := Nat × Nat

def covers (h : Hold) (t : Nat) : Bool := decide (h.1 ≤ t) && decide (t < h.2)

def insert (h : Hold) : List Hold → List Hold
  | [] => [h]
  | k :: rest => if k.1 < h.1 then k :: insert h rest else h :: k :: rest

def sorted (l : List Hold) : List Hold := l.foldr insert []

def merge (current : Hold) : List Hold → Nat
  | [] => current.2 - current.1
  | next :: rest =>
    if next.1 ≤ current.2 then merge (current.1, max current.2 next.2) rest
    else (current.2 - current.1) + merge next rest

def clip (from_ to_ : Nat) (h : Hold) : Option Hold :=
  if max h.1 from_ < min h.2 to_ then some (max h.1 from_, min h.2 to_) else none

/-- `UnavailableSeconds`. -/
def stopped (holds : List Hold) (from_ to_ : Nat) : Nat :=
  if to_ ≤ from_ then 0
  else match sorted (holds.filterMap (clip from_ to_)) with
    | [] => 0
    | first :: rest => merge first rest

/-- How many of the first `n` seconds satisfy `p`. -/
def count (n : Nat) (p : Nat → Bool) : Nat := ((List.range n).filter p).length

theorem count_succ (n : Nat) (p : Nat → Bool) : count (n + 1) p = count n p + if p n then 1 else 0 := by
  unfold count
  rw [List.range_succ, List.filter_append, List.length_append]
  cases h : p n <;> simp [h]

theorem count_congr (n : Nat) (p q : Nat → Bool) (h : ∀ t < n, p t = q t) : count n p = count n q := by
  unfold count
  congr 1
  exact List.filter_congr fun t ht => h t (List.mem_range.mp ht)

theorem count_none (n : Nat) : count n (fun _ => false) = 0 := by
  unfold count
  rw [List.filter_eq_nil_iff.mpr (by simp)]; rfl

theorem count_or (n : Nat) (p q : Nat → Bool) (apart : ∀ t < n, ¬(p t = true ∧ q t = true)) :
    count n (fun t => p t || q t) = count n p + count n q := by
  induction n with
  | zero => rfl
  | succ n ih =>
    rw [count_succ, count_succ, count_succ, ih fun t h => apart t (by omega)]
    have := apart n (by omega)
    cases a : p n <;> cases b : q n <;> simp [a, b] at this ⊢ <;> omega

theorem count_hold (n a b : Nat) (le : a ≤ b) (inside : b ≤ n) : count n (covers (a, b)) = b - a := by
  have all : ∀ m, count m (covers (a, b)) = min m b - min m a := by
    intro m
    induction m with
    | zero => simp [count]
    | succ m ih =>
      rw [count_succ, ih]
      by_cases x : a ≤ m <;> by_cases y : m < b <;> simp [covers, x, y] <;> omega
  rw [all n]; omega

theorem mem_insert (h k : Hold) (l : List Hold) : k ∈ insert h l ↔ k = h ∨ k ∈ l := by
  induction l with
  | nil => simp [insert]
  | cons x rest ih =>
    unfold insert
    split
    · simp only [List.mem_cons, ih]
      constructor
      · rintro (a | a | a)
        · exact .inr (.inl a)
        · exact .inl a
        · exact .inr (.inr a)
      · rintro (a | a | a)
        · exact .inr (.inl a)
        · exact .inl a
        · exact .inr (.inr a)
    · simp

theorem insert_sorted (h : Hold) (l : List Hold) (s : l.Pairwise (·.1 ≤ ·.1)) :
    (insert h l).Pairwise (·.1 ≤ ·.1) := by
  induction l with
  | nil => simp [insert]
  | cons x rest ih =>
    obtain ⟨top, more⟩ := List.pairwise_cons.mp s
    unfold insert
    split
    · rename_i lt
      refine List.pairwise_cons.mpr ⟨fun y m => ?_, ih more⟩
      rcases (mem_insert h y rest).mp m with rfl | m
      · omega
      · exact top y m
    · rename_i ge
      refine List.pairwise_cons.mpr ⟨fun y m => ?_, s⟩
      rcases List.mem_cons.mp m with rfl | m
      · omega
      · have := top y m; omega

theorem mem_sorted (k : Hold) (l : List Hold) : k ∈ sorted l ↔ k ∈ l := by
  induction l with
  | nil => simp [sorted]
  | cons x rest ih =>
    show k ∈ insert x (sorted rest) ↔ _
    rw [mem_insert, ih]; simp

theorem sorted_sorted (l : List Hold) : (sorted l).Pairwise (·.1 ≤ ·.1) := by
  induction l with
  | nil => simp [sorted]
  | cons x rest ih => exact insert_sorted x _ ih

/-- Merging a sorted list of holds counts each second under any of them exactly once. -/
theorem merge_counts (n : Nat) (rest : List Hold) (current : Hold) (order : (current :: rest).Pairwise (·.1 ≤ ·.1))
    (real : ∀ h ∈ current :: rest, h.1 ≤ h.2 ∧ h.2 ≤ n) :
    merge current rest = count n (fun t => (current :: rest).any (covers · t)) := by
  induction rest generalizing current with
  | nil =>
    have := real current (by simp)
    simp only [merge, List.any_cons, List.any_nil, Bool.or_false]
    exact (count_hold n current.1 current.2 this.1 this.2).symm
  | cons next more ih =>
    obtain ⟨top, tail⟩ := List.pairwise_cons.mp order
    have first := top next (by simp)
    have a := real current (by simp)
    have b := real next (by simp)
    unfold merge
    split
    · rename_i touch
      rw [ih (current.1, max current.2 next.2)
        (List.pairwise_cons.mpr ⟨fun y m => top y (List.mem_cons_of_mem _ m), (List.pairwise_cons.mp tail).2⟩)
        (by
          intro h m
          rcases List.mem_cons.mp m with rfl | m
          · simp only; omega
          · exact real h (by simp [m]))]
      apply count_congr
      intro t _
      simp only [List.any_cons, ← Bool.or_assoc]
      congr 1
      simp only [covers]
      by_cases p : current.1 ≤ t <;> by_cases q : t < current.2 <;> by_cases r : next.1 ≤ t <;>
        by_cases s : t < next.2 <;> simp [p, q, r, s] <;> omega
    · rename_i gap
      rw [ih next tail fun h m => real h (List.mem_cons_of_mem _ m)]
      have split_ : count n (fun t => (current :: next :: more).any (covers · t)) =
          count n (covers (current.1, current.2)) + count n (fun t => (next :: more).any (covers · t)) := by
        rw [← count_or]
        · apply count_congr; intro t _; simp [List.any_cons]
        · rintro t _ ⟨x, y⟩
          obtain ⟨h, m, z⟩ := List.any_eq_true.mp y
          have later : next.1 ≤ h.1 := by
            rcases List.mem_cons.mp m with rfl | m
            · exact Nat.le_refl _
            · exact (List.pairwise_cons.mp tail).1 h m
          simp only [covers, Bool.and_eq_true, decide_eq_true_eq] at x z
          omega
      rw [split_, count_hold n _ _ a.1 a.2]

/-- The stopped time is the number of seconds of the period under at least one hold: two repairs at the same time
count once, a hold outside the period counts nothing, and the order of the holds does not matter. -/
@[rule "B-BR-EMP-576"]
theorem each_stopped_second_counts_once (holds : List Hold) (from_ to_ : Nat) :
    stopped holds from_ to_ = count to_ (fun t => decide (from_ ≤ t) && holds.any (covers · t)) := by
  have same : ∀ t < to_, (sorted (holds.filterMap (clip from_ to_))).any (covers · t) =
      (decide (from_ ≤ t) && holds.any (covers · t)) := by
    intro t lt
    rw [Bool.eq_iff_iff]
    simp only [List.any_eq_true, mem_sorted, List.mem_filterMap, Bool.and_eq_true, decide_eq_true_eq]
    constructor
    · rintro ⟨k, ⟨h, m, c⟩, z⟩
      unfold clip at c
      split at c
      · simp only [Option.some.injEq] at c
        subst c
        simp only [covers, Bool.and_eq_true, decide_eq_true_eq] at z
        exact ⟨by omega, h, m, by simp only [covers, Bool.and_eq_true, decide_eq_true_eq]; omega⟩
      · simp at c
    · rintro ⟨ge, h, m, z⟩
      simp only [covers, Bool.and_eq_true, decide_eq_true_eq] at z
      have live : max h.1 from_ < min h.2 to_ := by omega
      exact ⟨(max h.1 from_, min h.2 to_), ⟨h, m, by simp [clip, live]⟩, by
        simp only [covers, Bool.and_eq_true, decide_eq_true_eq]; omega⟩
  rw [← count_congr to_ _ _ same]
  unfold stopped
  split
  · rename_i none_
    have empty : ∀ h : Hold, clip from_ to_ h = none := by
      intro h; have : ¬ max h.1 from_ < min h.2 to_ := by omega
      simp [clip, this]
    rw [List.filterMap_eq_nil_iff.mpr fun h _ => empty h]
    exact (count_none to_).symm
  · have real : ∀ h ∈ sorted (holds.filterMap (clip from_ to_)), h.1 ≤ h.2 ∧ h.2 ≤ to_ := by
      intro h m
      rw [mem_sorted, List.mem_filterMap] at m
      obtain ⟨k, _, c⟩ := m
      unfold clip at c
      split at c
      · simp only [Option.some.injEq] at c; subst c; simp only; omega
      · simp at c
    have order := sorted_sorted (holds.filterMap (clip from_ to_))
    generalize sorted (holds.filterMap (clip from_ to_)) = l at real order
    cases l with
    | nil => exact (count_none to_).symm
    | cons first rest => exact merge_counts to_ rest first order real

/-- `InServiceSeconds`: how long one vehicle was in service in the period, and for how long of it something kept it
stopped. -/
def inService (service stops : List Hold) (from_ to_ : Nat) : Nat × Nat :=
  (stopped service from_ to_,
    stopped (service.flatMap fun s => stops.map fun h => (max s.1 h.1, min s.2 h.2)) from_ to_)

theorem count_le (n : Nat) (p q : Nat → Bool) (h : ∀ t < n, p t = true → q t = true) : count n p ≤ count n q := by
  induction n with
  | zero => simp [count]
  | succ n ih =>
    rw [count_succ, count_succ]
    have := ih fun t lt => h t (by omega)
    have := h n (by omega)
    cases a : p n <;> cases b : q n <;> simp_all <;> omega

/-- A stop counts only while the vehicle was in service, and each second once, whatever the order and the overlaps of
the orders and blocks; so the stopped time never passes the time in service. -/
@[rule "BR-MAINT-035" "B-BR-EMP-579"]
theorem a_stop_counts_once_and_only_in_service (service stops : List Hold) (from_ to_ : Nat) :
    let time := inService service stops from_ to_
    time.1 = count to_ (fun t => decide (from_ ≤ t) && service.any (covers · t))
      ∧ time.2 = count to_ (fun t => decide (from_ ≤ t) && (service.any (covers · t) && stops.any (covers · t)))
      ∧ time.2 ≤ time.1 := by
  have second : (inService service stops from_ to_).2
      = count to_ (fun t => decide (from_ ≤ t) && (service.any (covers · t) && stops.any (covers · t))) := by
    simp only [inService]
    rw [each_stopped_second_counts_once]
    apply count_congr
    intro t _
    congr 1
    rw [Bool.eq_iff_iff]
    simp only [List.any_eq_true, List.mem_flatMap, List.mem_map, Bool.and_eq_true]
    constructor
    · rintro ⟨_, ⟨s, hs, h, hh, rfl⟩, c⟩
      simp only [covers, Bool.and_eq_true, decide_eq_true_eq] at c
      exact ⟨⟨s, hs, by simp only [covers, Bool.and_eq_true, decide_eq_true_eq]; omega⟩,
        ⟨h, hh, by simp only [covers, Bool.and_eq_true, decide_eq_true_eq]; omega⟩⟩
    · rintro ⟨⟨s, hs, a⟩, ⟨h, hh, b⟩⟩
      simp only [covers, Bool.and_eq_true, decide_eq_true_eq] at a b
      exact ⟨_, ⟨s, hs, h, hh, rfl⟩, by simp only [covers, Bool.and_eq_true, decide_eq_true_eq]; omega⟩
  refine ⟨each_stopped_second_counts_once service from_ to_, second, ?_⟩
  rw [second, show (inService service stops from_ to_).1 = _ from each_stopped_second_counts_once service from_ to_]
  apply count_le
  intro t _ h
  simp only [Bool.and_eq_true] at h ⊢
  exact ⟨h.1, h.2.1⟩

/-! ### Cases for the code -/

def rebaseCases : Array Json := Id.run do
  let mut out := #[]
  for scheduled in [true, false] do
    for services in ([[], [10000], [9500], [11000], [9500, 21000], [11000, 11001, 40000], [0, 0]] : List (List Int)) do
      for interval in ([1, 10000] : List Int) do
        out := out.push (vector (Json.mkObj [("scheduled", scheduled), ("interval", toJson interval),
          ("due", toJson (10000 : Int)), ("services",
              toJson services)]) (toJson (dues scheduled interval 10000 services)))
  return out

/-- A vehicle on day 100 that used `used` metres in the last `days` days and has `left` metres until its service. -/
def projectionCases : Array Json := Id.run do
  let mut out := #[]
  for left in ([-1, 0, 1, 299, 300, 301] : List Int) do
    for days in ([-1, 0, 1, 6, 7, 8, 29, 30, 31] : List Int) do
      for used in ([-5, 0, 1, 7, 100, 1000] : List Int) do
        out := out.push (vector (Json.mkObj [("left", toJson left), ("days", toJson days), ("used", toJson used)])
          (match projected left days used with | none => .null | some d => toJson d))
  return out

def optional : Option Int → Json | none => .null | some d => toJson d

/-- Estimates around ten years, and a vehicle that moved one kilometre in a month. -/
def announcedCases : Array Json := Id.run do
  let mut out := #[]
  for (left, days, used) in ([(300, 30, 100), (365, 10, 1), (366, 10, 1), (521, 7, 1), (522, 7, 1), (1042, 7, 2), (1043, 7, 2),
      (121000, 30, 1000), (122000, 30, 1000), (9999000, 30, 1000), (99999000, 30, 1000), (1000000000000, 30, 1),
      (0, 30, 1000), (121000, 6, 1000), (121000, 30, 0)] : List (Int × Int × Int)) do
    out := out.push (vector (Json.mkObj [("left", toJson left), ("days", toJson days), ("used", toJson used)])
      (optional (announced left days used)))
  return out

/-- A due value of 20 000 after use on the same meter, on one that was replaced, on one that was reset and after a gap. -/
def carriedCases : Array Json := Id.run do
  let mut out := #[]
  for due in ([20000, 0] : List Int) do
    for (start, moved, last) in ([(10000, some 9000, 19000), (10000, some 9000, 600), (10000, some 9000, 0), (10000, some 0, 10000),
        (10000, some 0, 0), (9000, some 12000, 400), (10000, none, 600)] : List (Int × Option Int × Int)) do
      out := out.push (vector (Json.mkObj [("due", toJson due), ("start", toJson start), ("moved", optional moved),
        ("last", toJson last)]) (optional (carried due start moved last)))
  return out

/-- A day with one meter, with a new one that starts at zero, with one whose values overlap and with a gap. -/
def scaleCases : Array Json := Id.run do
  let mut out := #[]
  for (before, after, moved) in ([(10000, 10300, some 300), (10000, 100, some 300), (10000, 0, some 300), (10000, 10000, some 0),
      (100, 9000, some 300), (1000, 1100, some 300), (10000, 100, none), (100, 9000, none), (10000, 10000, none)]
      : List (Int × Int × Option Int)) do
    for service in ([0, 50, 100, 150, 1000, 1200, 5049, 5050, 5051, 9000, 9999, 10000, 10200, 10300, 10301] : List Int) do
      out := out.push (vector (Json.mkObj [("before", toJson before), ("after", toJson after), ("moved", optional moved),
        ("service", toJson service)]) (optional (scale before after moved service)))
  return out

def holdCases : Array Json := Id.run do
  let mut out := #[]
  let lists : List (List Hold) := [[], [(10, 20)], [(10, 20), (10, 20)], [(10, 20), (20, 30)], [(10, 20), (21, 30)],
    [(21, 30), (10, 20)], [(10, 40), (15, 20), (35, 50)], [(35, 50), (15, 20), (10, 40)], [(20, 10)], [(15, 15)],
    [(0, 5)], [(60, 70)], [(0, 100)], [(5, 15), (45, 90)], [(12, 13), (14, 15), (12, 15)], [(10, 50), (0, 1)],
    [(49, 51), (9, 11)]]
  for holds in lists do
    for (from_, to_) in ([(10, 50), (0, 100), (50, 10), (20, 20), (12, 14)] : List (Nat × Nat)) do
      out := out.push (vector (Json.mkObj [("holds", toJson (holds.map fun h => [h.1, h.2])), ("from", from_),
          ("to", to_)])
        (stopped holds from_ to_))
  return out

def intervalCases : Array Json := Id.run do
  let mut out := #[]
  let bases : List Day := [⟨2026, 1, 31⟩, ⟨2026, 1, 28⟩, ⟨2027, 12, 31⟩, ⟨2028, 2, 29⟩, ⟨2026, 11, 30⟩, ⟨2026, 8, 31⟩,
    ⟨2026, 6, 15⟩, ⟨2027, 2, 28⟩]
  for d in bases do
    for months in [0, 1, 2, 6, 12, 13, 24] do
      for days in [0, 1, 29, 100] do
        let due := addInterval d months days
        out := out.push (vector (Json.mkObj [("base", toJson [d.year, d.month, d.day]), ("months", months),
          ("days", days)]) (toJson [due.year, due.month, due.day]))
  return out

/-- Today is day 100. -/
def expiryCases : Array Json := Id.run do
  let mut out := #[]
  for stored in State.all do
    for renewed in [false, true] do
      for lead in ([1, 30, 180] : List Int) do
        for left in ([-40, -1, 0, 1, lead - 1, lead, lead + 1, lead + 90] : List Int) do
          out := out.push (vector (Json.mkObj [("stored", stored.code), ("renewed", renewed), ("lead", toJson lead),
            ("left", toJson left)]) (expiryState stored renewed (100 + left) 100 lead).code)
  return out

def holdsJson (holds : List Hold) : Json := toJson (holds.map fun h => [h.1, h.2])

def serviceCases : Array Json := Id.run do
  let mut out := #[]
  let services : List (List Hold) := [[], [(0, 100)], [(20, 30)], [(0, 30), (60, 100)], [(60, 100), (0, 30)],
    [(10, 40), (30, 60)], [(70, 60)]]
  let stops : List (List Hold) := [[], [(0, 100)], [(25, 65)], [(20, 30), (25, 35)], [(25, 35), (20, 30)], [(40, 50)],
    [(30, 20)], [(0, 5), (95, 200)]]
  for service in services do
    for stop in stops do
      for (from_, to_) in ([(0, 100), (22, 64), (50, 50)] : List (Nat × Nat)) do
        let time := inService service stop from_ to_
        out := out.push (vector (Json.mkObj [("service", holdsJson service), ("stops", holdsJson stop), ("from", from_),
          ("to", to_)]) (Json.mkObj [("active", time.1), ("stopped", time.2)]))
  return out

def vectors : List Vectors :=
  [⟨"emp5/service-rebase", ["B-BR-EMP-574", "BR-MAINT-010"], rebaseCases⟩,
    ⟨"emp5/service-day", ["B-BR-EMP-574", "BR-MAINT-012"], projectionCases⟩,
    ⟨"emp5/service-announced", ["BR-MAINT-012"], announcedCases⟩,
    ⟨"emp5/service-carried", ["BR-MAINT-003", "BR-MAINT-010"], carriedCases⟩,
    ⟨"emp5/service-scale", ["BR-MAINT-003", "BR-MAINT-009"], scaleCases⟩,
    ⟨"emp5/service-interval", ["BR-MAINT-005"], intervalCases⟩,
    ⟨"emp5/expiry-state", ["B-BR-EMP-577", "BR-MAINT-038"], expiryCases⟩,
    ⟨"emp5/stopped-time", ["B-BR-EMP-576"], holdCases⟩,
    ⟨"emp5/service-time", ["BR-MAINT-035", "B-BR-EMP-579"], serviceCases⟩]

end Abastevo.Emp5Maintenance

import Abastevo.Kernel.Contract

/-! Acceptance scenarios of the company module that have a pure function behind them (`docs/enterprise/testing.md`):
the live position (VAL-16), the two distances of a trip (VAL-27), the fence (VAL-30) and the internal tank (VAL-32).
The price against a reference (VAL-15) is here too, but it carries no rule: no comparison is stored yet. The routes,
roles and transactions of the same scenarios are in the tests that their rows name. -/

namespace Abastevo.CoreFleet

open Lean

/-- `n / d` to the nearest whole number, half up. -/
def halfUp (n d : Nat) : Nat := (n + d / 2) / d

theorem halfUp_near (n d : Nat) (pos : 0 < d) :
    2 * (halfUp n d * d) ≤ 2 * n + d ∧ 2 * n < 2 * (halfUp n d * d) + d + 1 := by
  have h := Nat.div_add_mod (n + d / 2) d
  have r := Nat.mod_lt (n + d / 2) pos
  have c : d * ((n + d / 2) / d) = halfUp n d * d := Nat.mul_comm _ _
  omega

/-! ### The internal tank (VAL-32). Millilitres and centavos. -/

structure Tank where
  quantity : Int
  value : Nat
  /-- The company lets the tank go below zero until it is measured. -/
  overdraft : Bool
  deriving DecidableEq

inductive Move | buy (quantity paid : Nat) | fill (quantity : Nat)

def maxQuantity : Int := 1000000000
def maxValue : Nat := 1000000000000

/-- `ProportionalCost`: the part of the value that leaves with `out` of `quantity`. -/
def slice (quantity value out : Nat) : Nat :=
  if out = quantity then value else min value (halfUp (out * value) quantity)

/-- `Pool.Receive` and `Pool.Dispense`: the tank after the move and the cost that a vehicle took, or `none` when it
is refused. -/
def move (t : Tank) : Move → Option (Tank × Nat)
  | .buy quantity paid =>
    if quantity = 0 ∨ maxQuantity < quantity ∨ maxValue < paid ∨ t.quantity < 0 then none
    else if maxQuantity < t.quantity + quantity ∨ maxValue < t.value + paid then none
    else some ({ t with quantity := t.quantity + quantity, value := t.value + paid }, 0)
  | .fill quantity =>
    if quantity = 0 ∨ maxQuantity < quantity then none
    else if (t.overdraft = false ∧ t.quantity < quantity) ∨ t.quantity ≤ 0 then none
    else
      let cost := if quantity ≤ t.quantity then slice t.quantity.toNat t.value quantity else t.value
      some ({ t with quantity := t.quantity - quantity, value := t.value - cost }, cost)

structure Books where
  tank : Tank
  /-- What was paid to suppliers for the moves that were accepted. -/
  bought : Nat
  /-- The fuel cost of the vehicles. -/
  consumed : Nat

def book (b : Books) (m : Move) : Books :=
  match move b.tank m with
  | none => b
  | some (t, cost) => ⟨t, b.bought + (match m with | .buy _ paid => paid | .fill _ => 0), b.consumed + cost⟩

theorem slice_le (quantity value out : Nat) : slice quantity value out ≤ value := by
  unfold slice; split
  · exact Nat.le_refl _
  · exact Nat.min_le_left _ _

theorem fill_keeps (t t' : Tank) (q cost : Nat) (h : move t (.fill q) = some (t', cost)) :
    t'.value + cost = t.value := by
  have := slice_le t.quantity.toNat t.value q
  unfold move at h
  simp only at h
  repeat' split at h
  all_goals simp at h
  all_goals obtain ⟨rfl, rfl⟩ := h
  all_goals simp only
  all_goals omega

/-- After any purchases and fillings, each centavo paid is either still in the tank or the cost of one vehicle: a
purchase is never a cost by itself, and nothing is counted twice. -/
@[rule "VAL-32"]
theorem every_centavo_is_counted_once (moves : List Move) (b : Books) :
    (moves.foldl book b).tank.value + (moves.foldl book b).consumed + b.bought =
      b.tank.value + b.consumed + (moves.foldl book b).bought := by
  induction moves generalizing b with
  | nil => simp only [List.foldl_nil]
  | cons m rest ih =>
    rw [List.foldl_cons]
    have step : (book b m).tank.value + (book b m).consumed + b.bought =
        b.tank.value + b.consumed + (book b m).bought := by
      unfold book
      split
      · rfl
      · rename_i t cost done
        cases m with
        | buy q paid =>
          unfold move at done
          simp only at done
          repeat' split at done
          all_goals simp at done
          obtain ⟨rfl, rfl⟩ := done
          simp only; omega
        | fill q =>
          have := fill_keeps _ _ _ _ done
          simp only; omega
    have := ih (book b m)
    omega

/-- A vehicle pays the moving average of the tank, to the nearest centavo. -/
@[rule "VAL-32"]
theorem a_vehicle_pays_the_moving_average (t t' : Tank) (q cost : Nat) (h : move t (.fill q) = some (t', cost))
    (inside : (q : Int) ≤ t.quantity) :
    2 * (cost * t.quantity.toNat) ≤ 2 * (q * t.value) + t.quantity.toNat ∧
      2 * (q * t.value) ≤ 2 * (cost * t.quantity.toNat) + t.quantity.toNat := by
  have some : 0 < q ∧ cost = slice t.quantity.toNat t.value q := by
    unfold move at h
    simp only at h
    repeat' split at h
    all_goals simp at h
    all_goals obtain ⟨_, rfl⟩ := h
    all_goals simp_all
    all_goals omega
  obtain ⟨pos, rfl⟩ := some
  generalize size : t.quantity.toNat = n
  have most : q ≤ n := by omega
  have near := halfUp_near (q * t.value) n (by omega)
  unfold slice
  split
  · rename_i all; subst all; rw [Nat.mul_comm q]; omega
  · rename_i part
    have capped : halfUp (q * t.value) n ≤ t.value := by
      unfold halfUp
      apply Nat.le_of_lt_succ
      rw [Nat.div_lt_iff_lt_mul (by omega), Nat.succ_mul]
      have : q * t.value ≤ n * t.value := Nat.mul_le_mul_right _ most
      rw [Nat.mul_comm n] at this
      omega
    rw [Nat.min_eq_right capped]
    omega

/-! ### The live position (VAL-16). Seconds. -/

structure Fix where
  collected : Nat
  received : Nat
  deriving DecidableEq

structure Live where
  fix : Option Nat
  contact : Option Nat
  revision : Nat
  deriving DecidableEq

/-- `AdvanceLivePosition`. -/
def advance (l : Live) (f : Fix) : Live where
  fix := match l.fix with | some c => if c < f.collected then some f.collected else some c | none => some f.collected
  contact := match l.contact with
    | some c => if f.received < c then some c else some f.received
    | none => some f.received
  revision := l.revision + 1

def follow (fixes : List Fix) : Live := fixes.foldl advance ⟨none, none, 0⟩

inductive Freshness | current | stale | noSignal
  deriving DecidableEq

def Freshness.code : Freshness → String
  | current => "CURRENT" | stale => "STALE" | noSignal => "NO_SIGNAL"

/-- `FreshnessLimits.Validate`. -/
def limitsOk (fresh old : Nat) : Bool :=
  decide (180 ≤ fresh ∧ fresh ≤ 600 ∧ 300 ≤ old ∧ old ≤ 3600 ∧ fresh < old)

/-- `EvaluateFreshness`. -/
def freshness (l : Live) (now fresh old : Nat) : Option Freshness :=
  if !limitsOk fresh old then none
  else match l.fix with
    | none => some .noSignal
    | some c => some (if now - c ≤ fresh then .current else if now - c ≤ old then .stale else .noSignal)

theorem follow_last (fixes : List Fix) (l : Live) :
    (∀ c, l.fix = some c → ∃ d, (fixes.foldl advance l).fix = some d ∧ c ≤ d) ∧
      (∀ f ∈ fixes, ∃ d, (fixes.foldl advance l).fix = some d ∧ f.collected ≤ d) ∧
      (∀ d, (fixes.foldl advance l).fix = some d → l.fix = some d ∨ ∃ f ∈ fixes, f.collected = d) := by
  induction fixes generalizing l with
  | nil => exact ⟨fun c h => ⟨c, h, Nat.le_refl c⟩, by simp, fun d h => Or.inl h⟩
  | cons f rest ih =>
    obtain ⟨keep, all, from'⟩ := ih (advance l f)
    have reached : ∃ c, (advance l f).fix = some c ∧ f.collected ≤ c ∧ (∀ b, l.fix = some b → b ≤ c) ∧
        (l.fix = some c ∨ f.collected = c) := by
      cases was : l.fix with
      | none => exact ⟨f.collected, by simp [advance, was], Nat.le_refl _, by simp, Or.inr rfl⟩
      | some b =>
        by_cases later : b < f.collected
        · exact ⟨f.collected, by simp [advance, was, later], Nat.le_refl _, by simp; omega, Or.inr rfl⟩
        · exact ⟨b, by simp [advance, was, later], by omega, by simp, Or.inl rfl⟩
    obtain ⟨c, is, mine, before, origin⟩ := reached
    obtain ⟨d, last, le⟩ := keep c is
    rw [List.foldl_cons]
    refine ⟨fun b hb => ⟨d, last, by have := before b hb; omega⟩, fun g hg => ?_, fun e he => ?_⟩
    · rcases List.mem_cons.1 hg with rfl | hg
      · exact ⟨d, last, by omega⟩
      · exact all g hg
    · rcases from' e he with now | ⟨g, hg, eq⟩
      · rw [is, Option.some.injEq] at now
        subst now
        rcases origin with o | o
        · exact Or.inl o
        · exact Or.inr ⟨f, by simp, o⟩
      · exact Or.inr ⟨g, by simp [hg], eq⟩

/-- A position is called current only when the vehicle was really there within the limit, in whatever order the
fixes arrived. -/
@[rule "VAL-16"]
theorem a_current_position_is_recent (fixes : List Fix) (now fresh old : Nat)
    (h : freshness (follow fixes) now fresh old = some .current) : ∃ f ∈ fixes, now ≤ f.collected + fresh := by
  unfold freshness at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i c is
      have near : now - c ≤ fresh := by
        by_cases near : now - c ≤ fresh
        · exact near
        · simp only [near, ite_false] at h
          split at h <;> simp at h
      rcases (follow_last fixes ⟨none, none, 0⟩).2.2 c is with no | ⟨f, inside, rfl⟩
      · simp at no
      · exact ⟨f, inside, by omega⟩

/-- A fix that arrives late never takes the vehicle back to an older place. -/
@[rule "VAL-16"]
theorem the_position_is_the_newest_fix (fixes : List Fix) (f : Fix) (inside : f ∈ fixes) :
    ∃ g ∈ fixes, (follow fixes).fix = some g.collected ∧ f.collected ≤ g.collected := by
  obtain ⟨_, all, from'⟩ := follow_last fixes ⟨none, none, 0⟩
  obtain ⟨d, is, le⟩ := all f inside
  rcases from' d is with no | ⟨g, hg, rfl⟩
  · simp at no
  · exact ⟨g, hg, is, le⟩

/-! ### The two distances of a trip (VAL-27). Metres. -/

inductive Gps | precise (metres : Nat) | approximate (metres : Nat) | absent | withheld
  deriving DecidableEq

structure Trip where
  /-- `none` when a reading is missing. -/
  odometer : Option Nat
  gps : Gps

inductive Signal | raised (difference : Nat) | quiet (difference : Nat) | unknown (reason : String)
  deriving DecidableEq

/-- The part of `EvaluateDistances` that decides: the travelled distance with its source, and the signal. -/
def travelled (t : Trip) : Option (String × Nat) :=
  match t.odometer, t.gps with
  | some m, _ => some ("ODOMETER", m)
  | none, .precise m => some ("GPS", m)
  | none, _ => none

def apart (a b : Nat) : Nat := (a - b) + (b - a)

def signal (t : Trip) (metres percent : Nat) : Signal :=
  match t.odometer, t.gps with
  | none, _ => .unknown "NO_ODOMETER_DISTANCE"
  | some _, .withheld => .unknown "GPS_WITHHELD"
  | some _, .absent => .unknown "NO_GPS_DISTANCE"
  | some _, .approximate _ => .unknown "GPS_NOT_PRECISE"
  | some o, .precise g =>
    if metres < apart g o ∧ percent * o < apart g o * 100 then .raised (apart g o) else .quiet (apart g o)

/-- A review is asked only when both distances are measured and they differ by more than both limits. -/
@[rule "VAL-27"]
theorem a_signal_compares_two_measured_distances (t : Trip) (metres percent d : Nat) :
    signal t metres percent = .raised d ↔
      ∃ o g, t.odometer = some o ∧ t.gps = .precise g ∧ (g + d = o ∨ o + d = g) ∧ metres < d ∧
        percent * o < 100 * d := by
  obtain ⟨odometer, gps⟩ := t
  cases odometer with
  | none => simp [signal]
  | some o =>
    cases gps with
    | precise g =>
      simp only [signal]
      constructor
      · intro h
        split at h
        · rename_i both
          simp only [Signal.raised.injEq] at h
          refine ⟨o, g, rfl, rfl, ?_, ?_, ?_⟩ <;> subst h <;> unfold apart at * <;> omega
        · simp at h
      · rintro ⟨o', g', e, e', dist, far, share⟩
        simp only [Option.some.injEq, Gps.precise.injEq] at e e'
        subst e; subst e'
        have : apart g o = d := by unfold apart; omega
        simp only [this, far, true_and]; rw [ite_eq_left (by omega)]
    | _ => simp [signal]

/-- A trip without a measured distance has no figure, never zero. An approximate track does not give one. -/
@[rule "VAL-27"]
theorem a_missing_distance_is_never_a_number (t : Trip) :
    travelled t = none ↔ t.odometer = none ∧ ∀ m, t.gps ≠ .precise m := by
  obtain ⟨odometer, gps⟩ := t
  cases odometer <;> cases gps <;> simp [travelled]

/-! ### The price against a reference: the calculation of VAL-15, which no job calls yet -/

structure Comparison where
  /-- Millilitres, and centavos paid. -/
  quantity : Nat
  paid : Nat
  /-- Thousandths of a real for one litre, or `none` without a reference. -/
  reference : Option Nat
  sameProduct : Bool
  sameUnit : Bool
  place : Bool
  /-- The reference is of the city and not of the station. -/
  city : Bool
  age : Nat
  maxAge : Nat
  stations : Nat
  minStations : Nat
  condition : String
  referenceCondition : String

def conditions : List String := ["STANDARD", "CASH", "DEBIT", "CREDIT", "APP", "LOYALTY", "OTHER"]

/-- `EvaluatePriceComparison`: the centavos of the reference and the difference, or the reason why there is none. -/
def compare (c : Comparison) : Except String (Nat × Int) :=
  match c.reference with
  | none => .error "NO_REFERENCE"
  | some price =>
    if price = 0 ∨ c.sameProduct = false ∨ c.sameUnit = false then .error "NO_REFERENCE"
    else if c.place = false then .error "PLACE_UNKNOWN"
    else if c.maxAge < c.age then .error "REFERENCE_STALE"
    else if c.city = true ∧ c.stations < c.minStations then .error "LOW_COVERAGE"
    else if c.condition ∉ conditions ∨ c.referenceCondition ∉ conditions then .error "CONDITION_UNKNOWN"
    else if c.condition ≠ c.referenceCondition then .error "CONDITION_MISMATCH"
    else
      let expected := halfUp (c.quantity * price) 10000
      .ok (expected, (c.paid : Int) - expected)

/-- An amount is shown only against a price of the same product, unit and payment, recent and from enough stations. -/
theorem a_difference_needs_a_fair_reference (c : Comparison) (r : Nat × Int) (h : compare c = .ok r) :
    (∃ p, c.reference = some p ∧ 0 < p) ∧ c.sameProduct = true ∧ c.sameUnit = true ∧ c.place = true ∧
      c.age ≤ c.maxAge ∧ (c.city = true → c.minStations ≤ c.stations) ∧ c.condition = c.referenceCondition := by
  unfold compare at h
  split at h
  · simp at h
  · rename_i price is
    repeat' split at h
    all_goals simp_all
    omega

/-- The difference is what was paid less the volume at the reference price, to half a centavo. -/
theorem the_difference_is_paid_less_reference (c : Comparison) (price expected : Nat) (difference : Int)
    (named : c.reference = some price) (h : compare c = .ok (expected, difference)) :
    difference + expected = c.paid ∧ 2 * (expected * 10000) ≤ 2 * (c.quantity * price) + 10000 ∧
      2 * (c.quantity * price) ≤ 2 * (expected * 10000) + 10000 := by
  have near := halfUp_near (c.quantity * price) 10000 (by omega)
  unfold compare at h
  rw [named] at h
  simp only at h
  repeat' split at h
  all_goals simp at h
  obtain ⟨rfl, rfl⟩ := h
  omega

/-! ### The fence (VAL-30). Metres and seconds. -/

structure Fence where
  radius : Nat
  onEnter : Bool
  onExit : Bool
  /-- Zero when no stay is watched. -/
  dwell : Nat

structure Seen where
  time : Nat
  distance : Nat
  accuracy : Nat
  coarse : Bool
  deriving DecidableEq

inductive Crossing | enter | exit | dwell
  deriving DecidableEq

def Crossing.code : Crossing → String
  | enter => "ENTER" | exit => "EXIT" | dwell => "DWELL"

structure Event where
  kind : Crossing
  time : Nat
  /-- Too old for an alert; the event is kept. -/
  late : Bool
  deriving DecidableEq

structure Side where
  known : Bool
  inside : Bool
  dwelt : Bool
  entered : Nat

def maxAccuracy : Nat := 50

def Seen.precise (f : Seen) : Bool := !f.coarse && decide (f.accuracy ≤ maxAccuracy)

/-- One fix of `EvaluateGeofence`. -/
def cross (g : Fence) (now : Nat) (s : Side) (f : Seen) : List Event × Side :=
  if !f.precise then ([], s)
  else
    let inside := decide (f.distance ≤ g.radius)
    let event (k : Crossing) : Event := ⟨k, f.time, decide (f.time + 1800 < now)⟩
    if !s.known then ([], { s with known := true, inside, entered := if inside then f.time else s.entered })
    else if !s.inside && inside then
      (if g.onEnter then [event .enter] else [], { s with inside := true, entered := f.time, dwelt := false })
    else if s.inside && !inside then
      (if g.onExit then [event .exit] else [], { s with inside := false, dwelt := false })
    else if s.inside && decide (60 ≤ g.dwell) && !s.dwelt && decide (s.entered + g.dwell ≤ f.time) then
      ([event .dwell], { s with dwelt := true })
    else ([], s)

def watch (g : Fence) (now : Nat) (s : Side) : List Seen → List Event
  | [] => []
  | f :: rest => (cross g now s f).1 ++ watch g now (cross g now s f).2 rest

def unseen : Side := ⟨false, false, false, 0⟩

/-- Entries and exits take turns, starting with an entry when the vehicle is outside. -/
def takeTurns : Bool → List Crossing → Prop
  | _, [] => True
  | inside, .dwell :: rest => takeTurns inside rest
  | false, .enter :: rest => takeTurns true rest
  | true, .exit :: rest => takeTurns false rest
  | _, _ => False

/-- One entry for one entry and one exit for one exit: no fix, in any number, repeats a crossing. -/
@[rule "VAL-30"]
theorem crossings_take_turns (g : Fence) (now : Nat) (s : Side) (both : g.onEnter = true ∧ g.onExit = true)
    (fixes : List Seen) (known : s.known = true) :
    takeTurns s.inside ((watch g now s fixes).map (·.kind)) := by
  induction fixes generalizing s with
  | nil => simp [watch, takeTurns]
  | cons f rest ih =>
    obtain ⟨k, i, d, e⟩ := s
    simp only at known
    subst known
    unfold watch cross
    by_cases p : f.precise = true
    · by_cases near : f.distance ≤ g.radius
      · cases i
        · simp only [p, near, both.1, decide_true, Bool.not_true, Bool.false_eq_true, ite_false, Bool.not_false,
            Bool.and_self, ite_true, List.cons_append, List.nil_append, List.map_cons, takeTurns]
          exact ih ⟨true, _, _, _⟩ rfl
        · simp only [p, near, decide_true, Bool.not_true, Bool.false_eq_true, ite_false, Bool.false_and,
            Bool.and_false, Bool.true_and]
          split
          · simp only [List.cons_append, List.nil_append, List.map_cons, takeTurns]
            exact ih ⟨true, _, _, _⟩ rfl
          · simp only [List.nil_append]
            exact ih ⟨true, _, _, _⟩ rfl
      · cases i
        · simp only [p, near, decide_false, Bool.not_true, Bool.false_eq_true, ite_false, Bool.not_false,
            Bool.and_false, Bool.false_and, List.nil_append]
          exact ih ⟨true, _, _, _⟩ rfl
        · simp only [p, near, both.2, decide_false, Bool.not_true, Bool.false_eq_true, ite_false, Bool.not_false,
            Bool.and_self, ite_true, List.cons_append, List.nil_append, List.map_cons, takeTurns]
          exact ih ⟨true, _, _, _⟩ rfl
    · have p' : f.precise = false := by simpa using p
      simp only [p', Bool.not_false, ite_true, List.nil_append]
      exact ih ⟨true, _, _, _⟩ rfl

/-- Each event has the time of a precise fix that was received, never a time or a place that was guessed. -/
@[rule "VAL-30"]
theorem an_event_has_the_time_of_a_precise_fix (g : Fence) (now : Nat) (s : Side) (fixes : List Seen) (e : Event)
    (h : e ∈ watch g now s fixes) : ∃ f ∈ fixes, f.precise = true ∧ f.time = e.time := by
  induction fixes generalizing s with
  | nil => simp [watch] at h
  | cons f rest ih =>
    unfold watch at h
    rcases List.mem_append.1 h with here | later
    · refine ⟨f, by simp, ?_⟩
      unfold cross at here
      simp only at here
      repeat' split at here
      all_goals simp_all
    · obtain ⟨g', inside, ok⟩ := ih _ later
      exact ⟨g', by simp [inside], ok⟩

/-- The changes of side of a list of fixes, each with the time of the fix that shows it. -/
def turns (radius : Nat) : Bool → List Seen → List (Crossing × Nat)
  | _, [] => []
  | inside, f :: rest =>
    if decide (f.distance ≤ radius) = inside then turns radius inside rest
    else (if inside then .exit else .enter, f.time) :: turns radius (!inside) rest

/-- Nothing is lost and nothing is added: the crossings are the changes of side of the precise fixes. -/
@[rule "VAL-30"]
theorem every_change_of_side_is_told_once (g : Fence) (now : Nat) (s : Side)
    (both : g.onEnter = true ∧ g.onExit = true) (fixes : List Seen) (known : s.known = true) :
    ((watch g now s fixes).filter fun e => !decide (e.kind = .dwell)).map (fun e => (e.kind, e.time)) =
      turns g.radius s.inside (fixes.filter (·.precise)) := by
  induction fixes generalizing s with
  | nil => simp [watch, turns]
  | cons f rest ih =>
    obtain ⟨k, i, d, e⟩ := s
    simp only at known
    subst known
    unfold watch cross
    by_cases p : f.precise = true
    · by_cases near : f.distance ≤ g.radius
      · cases i
        · simp [p, near, both.1, turns, ih ⟨true, true, false, f.time⟩ rfl]
        · by_cases stay : (decide (60 ≤ g.dwell) && !d && decide (e + g.dwell ≤ f.time)) = true
          · simp [p, near, turns, stay, ih ⟨true, true, true, e⟩ rfl]
          · simp [p, near, turns, stay, ih ⟨true, true, d, e⟩ rfl]
      · cases i
        · simp [p, near, turns, ih ⟨true, false, d, e⟩ rfl]
        · simp [p, near, both.2, turns, ih ⟨true, false, false, e⟩ rfl]
    · simp [p, ih ⟨true, i, d, e⟩ rfl]

/-- The scenario of the text: fixes at 350, 150, 120 and 260 metres of a circle of 200 give one ENTER and one EXIT. -/
@[rule "VAL-30"]
theorem the_visit_of_the_scenario (now a b c d : Nat) :
    (watch ⟨200, true, true, 0⟩ now unseen [⟨a, 350, 10, false⟩, ⟨b, 150, 10, false⟩, ⟨c, 120, 10, false⟩,
      ⟨d, 260, 10, false⟩]).map (fun e => (e.kind, e.time)) = [(.enter, b), (.exit, d)] := by
  simp [watch, cross, unseen, Seen.precise, maxAccuracy]

/-! ### Cases for the code -/

def bools : List Bool := [false, true]

def optional {α : Type} [ToJson α] (key : String) : Option α → List (String × Json)
  | some a => [(key, toJson a)]
  | none => []

def Tank.json (t : Tank) : Json := Json.mkObj [("quantity", t.quantity), ("value", t.value)]

def Move.json : Move → Json
  | .buy q paid => Json.mkObj [("kind", "buy"), ("quantity", q), ("paid", paid)]
  | .fill q => Json.mkObj [("kind", "fill"), ("quantity", q)]

def stockCase (t : Tank) (moves : List Move) : Json :=
  let b := moves.foldl book ⟨t, 0, 0⟩
  vector (Json.mkObj [("tank", t.json), ("overdraft", t.overdraft), ("moves", Json.arr (moves.map (·.json)).toArray)])
    (Json.mkObj [("tank", b.tank.json), ("bought", b.bought), ("consumed", b.consumed)])

def stockCases : Array Json :=
  let house : Tank := ⟨1000000, 500000, false⟩
  let singles := bools.flatMap fun overdraft =>
    ([(3, 10), (3, 11), (4, 2), (7, 0), (1000, 1), (0, 0), (0, 5)] : List (Int × Nat)).flatMap fun (q, v) =>
      [0, 1, 2, 3, 4, 7].map fun out => stockCase ⟨q, v, overdraft⟩ [.fill out]
  let buys := [Move.buy 0 5, .buy 1 0, .buy 1000000000 1, .buy 1000000001 1, .buy 1 1000000000000,
    .buy 1 1000000000001].flatMap fun m => [⟨0, 0, false⟩, ⟨1, 1, false⟩, ⟨-1, 0, true⟩].map fun t => stockCase t [m]
  let days := [ stockCase house [.buy 1000000 600000, .fill 100000],
    stockCase house [.fill 100000, .buy 1000000 600000],
    stockCase house [.fill 333333, .fill 333333, .fill 333334, .fill 1],
    stockCase ⟨3, 10, false⟩ [.fill 1, .fill 1, .fill 1], stockCase ⟨3, 10, true⟩ [.fill 2, .fill 2, .fill 1, .buy 5 9],
    stockCase ⟨0, 0, false⟩ [.buy 7 100, .fill 2, .buy 3 50, .fill 4, .fill 5, .fill 4] ]
  (singles ++ buys ++ days).toArray

def liveCases : Array Json :=
  let start := 100000
  let ask (fixes : List Fix) (now fresh old : Nat) :=
    let l := follow fixes
    vector (Json.mkObj [("fixes", Json.arr (fixes.map fun f => toJson [f.collected, f.received]).toArray), ("now", now),
        ("fresh", fresh), ("old", old)])
      (Json.mkObj <| optional "fix" l.fix ++ optional "contact" l.contact ++ [("revision", toJson l.revision)] ++
        optional "freshness" ((freshness l now fresh old).map (·.code)))
  let ages := [0, 90, 179, 180, 181, 899, 900, 901].map fun age => ask [⟨start, start + 5⟩] (start + age) 180 900
  let limits := [(60, 900), (179, 900), (180, 900), (600, 900), (601, 900), (180, 299), (180, 300), (180, 3600), (180, 3601),
    (300, 300), (299, 300)].map fun (fresh, old) => ask [⟨start, start⟩] (start + 200) fresh old
  let orders := [ [], [⟨start, start + 1⟩, ⟨start - 60, start + 90⟩], [⟨start - 60, start + 90⟩, ⟨start, start + 1⟩],
    [⟨start, start + 50⟩, ⟨start, start + 20⟩], [⟨start + 30, start⟩, ⟨start + 10, start + 9⟩, ⟨start + 31, start + 2⟩]
    ].flatMap fun l => [0, 181, 1000].map fun after => ask l (start + after) 180 900
  (ages ++ limits ++ orders).toArray

def Gps.json : Gps → Json
  | .precise m => Json.mkObj [("quality", "PRECISE"), ("metres", m)]
  | .approximate m => Json.mkObj [("quality", "APPROXIMATE"), ("metres", m)]
  | .absent => Json.mkObj [("quality", "")]
  | .withheld => Json.mkObj [("quality", "WITHHELD")]

def distanceCase (t : Trip) (metres percent : Nat) : Json :=
  let (status, more) : String × List (String × Json) := match signal t metres percent with
    | .raised d => ("RAISED", [("difference", toJson d)])
    | .quiet d => ("NOT_RAISED", [("difference", toJson d)])
    | .unknown reason => ("NOT_EVALUATED", [("reason", Json.str reason)])
  vector (Json.mkObj <| optional "odometer" t.odometer ++
      [("gps", t.gps.json), ("metres", toJson metres), ("percent", toJson percent)])
    (Json.mkObj <| [("signal", Json.str status)] ++ more ++ match travelled t with
      | some (basis, m) => [("basis", Json.str basis), ("travelled", toJson m)]
      | none => [])

def distanceCases : Array Json :=
  let tracks (m : Nat) : List Gps := [.precise m, .approximate m, .absent, .withheld]
  let kinds := [none, some 0, some 290000].flatMap fun odometer => (tracks 262000 ++ [Gps.precise 0]).map fun gps =>
    distanceCase ⟨odometer, gps⟩ 2000 5
  let limits := [(290000, 262000, 2000, 5), (290000, 284000, 2000, 5), (20000, 18000, 2000, 5),
    (20000, 17999, 2000, 5),
    (20000, 22000, 2000, 5), (20000, 22001, 2000, 5), (40000, 38000, 500, 5), (40000, 37999, 500, 5),
    (40000, 42000, 500, 5), (40000, 42001, 500, 5), (40000, 36000, 500, 10), (40000, 35999, 500, 10),
    (0, 500, 500, 30), (0, 501, 500, 30)].map fun (o, g, m, p) => distanceCase ⟨some o, .precise g⟩ m p
  (kinds ++ limits).toArray

def comparisonCase (c : Comparison) : Json :=
  vector (Json.mkObj <| [("quantity", toJson c.quantity), ("paid", toJson c.paid),
      ("sameProduct", toJson c.sameProduct), ("sameUnit", toJson c.sameUnit), ("place", toJson c.place),
      ("city", toJson c.city), ("age", toJson c.age), ("maxAge", toJson c.maxAge),
      ("stations", toJson c.stations), ("minStations", toJson c.minStations),
      ("condition", Json.str c.condition), ("referenceCondition", Json.str c.referenceCondition)] ++
      optional "reference" c.reference)
    (match compare c with
      | .ok (expected, difference) => Json.mkObj [("expected", expected), ("difference", difference)]
      | .error reason => Json.mkObj [("reason", reason)])

def comparisonCases : Array Json :=
  let good : Comparison :=
    { quantity := 150000, paid := 97350, reference := some 6090, sameProduct := true, sameUnit := true, place := true,
      city := true, age := 7, maxAge := 7, stations := 3, minStations := 3, condition := "STANDARD",
      referenceCondition := "STANDARD" }
  let faults := [good, { good with reference := none }, { good with reference := some 0 },
    { good with sameProduct := false }, { good with sameUnit := false }, { good with place := false },
    { good with age := 8 }, { good with age := 0 }, { good with stations := 2 },
    { good with stations := 2, city := false }, { good with condition := "PIX" },
    { good with referenceCondition := "" }, { good with place := false, age := 8 },
    { good with age := 8, stations := 2 }, { good with stations := 2, condition := "PIX" },
    { good with sameProduct := false, place := false }]
  let payments := conditions.flatMap fun a => ["STANDARD", "CASH", "OTHER"].map fun b =>
    { good with condition := a, referenceCondition := b }
  let amounts := [(1, 0, 4999), (1, 0, 5000), (1, 1, 5001), (1000, 650, 6494), (1000, 650, 6495), (1000, 649, 6495),
    (10000, 1, 1), (0, 5, 6090), (150000, 91350, 6090), (150000, 80000, 6090)].map fun (quantity, paid, price) =>
      { good with quantity, paid, reference := some price }
  ((faults ++ payments ++ amounts).map comparisonCase).toArray

def fenceCase (g : Fence) (now : Nat) (fixes : List Seen) : Json :=
  vector (Json.mkObj [("radius", g.radius), ("onEnter", g.onEnter), ("onExit", g.onExit), ("dwell", g.dwell),
      ("now", now), ("fixes", Json.arr (fixes.map fun f =>
        Json.mkObj [("time", f.time), ("distance", f.distance), ("accuracy", f.accuracy),
          ("coarse", f.coarse)]).toArray)])
    (Json.arr ((watch g now unseen fixes).map fun e =>
      Json.mkObj [("kind", e.kind.code), ("time", e.time), ("late", e.late)]).toArray)

def fenceCases : Array Json :=
  let path (step : Nat) (distances : List Nat) : List Seen :=
    distances.zipIdx.map fun (d, i) => ⟨1000 + i * step, d, 10, false⟩
  let kinds := bools.flatMap fun onEnter => bools.flatMap fun onExit => [0, 60].filterMap fun dwell =>
    if onEnter || onExit || dwell != 0 then some (Fence.mk 200 onEnter onExit dwell) else none
  let paths := [[350, 150, 120, 260], [150, 120, 260, 150], [350, 260], [201, 199, 201, 199], [100, 100, 100, 100],
    [350, 100, 100, 300, 100, 100]]
  let steps := kinds.flatMap fun g => paths.flatMap fun p => [30, 60].map fun step => fenceCase g 2000 (path step p)
  let all : Fence := ⟨200, true, true, 60⟩
  let quality := [(50, false), (51, false), (0, false), (10, true)].map fun (accuracy, coarse) =>
    fenceCase all 2000
      [⟨1000, 350, 10, false⟩, ⟨1010, 150, accuracy, coarse⟩, ⟨1080, 150, 10, false⟩, ⟨1100, 300, 10, false⟩]
  let late := [2829, 2830, 2831, 2890, 2891].map fun now => fenceCase all now (path 30 [350, 150, 150, 260])
  let stay := [59, 60, 61].map fun t =>
    fenceCase all 2000 [⟨1000, 350, 1, false⟩, ⟨1010, 1, 1, false⟩, ⟨1010 + t, 1, 1, false⟩]
  (steps ++ quality ++ late ++ stay ++ [fenceCase all 2000 []]).toArray

def vectors : List Vectors :=
  [ ⟨"core/price-difference", ["VAL-15"], comparisonCases⟩,
    ⟨"core/live-position", ["VAL-16"], liveCases⟩,
    ⟨"core/trip-distances", ["VAL-27"], distanceCases⟩,
    ⟨"core/fence", ["VAL-30"], fenceCases⟩,
    ⟨"core/stock", ["VAL-32"], stockCases⟩ ]

end Abastevo.CoreFleet

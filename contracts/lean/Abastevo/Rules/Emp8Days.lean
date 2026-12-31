import Abastevo.Kernel.Contract
import Abastevo.Rules.FuelingsSpans

/-! Imported history in the consumption (`docs/enterprise/contract.md`, B-BR-EMP-839). `FuelingsSpans` has the
intervals; here are the days whose imported lines have no time, before the intervals are read. -/

namespace Abastevo.Emp8Days

open Lean

/-- `domain.FuelMeasurement`, as far as the order of a day needs it. Segment 0 is no meter. -/
structure Fueling where
  id : Nat
  imported : Bool := true
  timed : Bool := false
  valid : Bool := true
  segment : Nat := 1
  reading : Nat
  deriving DecidableEq, Repr

/-- What the order of a day cannot be told without. -/
def needsReadings (day : List Fueling) : Bool := decide (2 ≤ day.length) && day.any fun m => m.imported && !m.timed

/-- All of them are statements of the company with a usable reading of one meter. -/
def comparable (day : List Fueling) : Bool := match day with
  | [] => true
  | first :: _ => day.all fun m => m.imported && m.valid && decide (m.segment ≠ 0 ∧ m.segment = first.segment)

def place (m : Fueling) : List Fueling → List Fueling
  | [] => [m]
  | x :: rest => if m.reading ≤ x.reading then m :: x :: rest else x :: place m rest

def byReading (day : List Fueling) : List Fueling := day.foldr place []

def climbs (day : List Fueling) : Bool := decide (day.Pairwise fun a b => a.reading < b.reading)

/-- `OrderImportedDays` for one vehicle and day: the fuelings in their order, and whether that order is known. -/
def order (day : List Fueling) : List Fueling × Bool :=
  if needsReadings day = false then (day, true)
  else if comparable day = false then (day, false)
  else (byReading day, climbs (byReading day))

theorem place_keeps (m : Fueling) (l : List Fueling) : (place m l).Perm (m :: l) := by
  induction l with
  | nil => exact .refl _
  | cons x rest ih =>
    unfold place
    split
    · exact .refl _
    · exact (ih.cons x).trans (.swap m x rest)

theorem sorting_keeps (l : List Fueling) : (byReading l).Perm l := by
  induction l with
  | nil => exact .refl _
  | cons m rest ih => exact (place_keeps m _).trans (ih.cons m)

/-- Ordering a day neither loses nor invents a fueling. -/
@[rule "B-BR-EMP-839"]
theorem a_day_keeps_its_fuelings (day : List Fueling) : (order day).1.Perm day := by
  unfold order
  split
  · exact .refl _
  · split
    · exact .refl _
    · exact sorting_keeps day

/-- A day that has an imported line without a time has an order only when every fueling of it is imported, with a
usable reading of one meter, and no two readings are the same: they follow the readings. -/
@[rule "B-BR-EMP-839"]
theorem without_a_time_the_day_follows_its_readings (day : List Fueling) (some_ : 2 ≤ day.length)
    (m : Fueling) (there : m ∈ day) (said : m.imported = true) (untimed : m.timed = false)
        (known : (order day).2 = true) :
    ((order day).1.Pairwise fun a b => a.reading < b.reading) ∧
      ∀ x ∈ day, x.imported = true ∧ x.valid = true ∧ x.segment ≠ 0 ∧ x.segment = m.segment := by
  have needs : needsReadings day = true := by
    simp only [needsReadings, some_, decide_true, Bool.true_and, List.any_eq_true]
    exact ⟨m, there, by simp [said, untimed]⟩
  unfold order at known ⊢
  simp only [needs, Bool.true_eq_false, ite_false] at known ⊢
  split at known
  · simp at known
  · rename_i same
    simp only [same]
    refine ⟨of_decide_eq_true known, ?_⟩
    cases day with
    | nil => simp at there
    | cons first rest =>
      simp only [comparable, Bool.not_eq_false, List.all_eq_true, Bool.and_eq_true, decide_eq_true_eq] at same
      intro x hx
      have a := same x hx
      have b := same m there
      exact ⟨a.1.1, a.1.2, a.2.1, by rw [a.2.2, b.2.2]⟩

/-- A recorded fueling, a missing reading or a repeated one leaves the order of such a day unknown. -/
@[rule "B-BR-EMP-839"]
theorem what_cannot_be_compared_has_no_order (day : List Fueling) (some_ : 2 ≤ day.length)
    (m : Fueling) (there : m ∈ day) (said : m.imported = true) (untimed : m.timed = false)
    (x : Fueling) (hx : x ∈ day) (bad : x.imported = false ∨ x.valid = false ∨ x.segment = 0) :
        (order day).2 = false := by
  cases k : (order day).2 with
  | false => rfl
  | true =>
    have := (without_a_time_the_day_follows_its_readings day some_ m there said untimed k).2 x hx
    rcases bad with b | b | b <;> simp [b] at this

/-- An interval with a figure has one kind of evidence: all of its fuelings are imported, or all are recorded. -/
@[rule "B-BR-EMP-839"]
theorem an_interval_with_a_figure_never_mixes (hours : Bool) (events : List FuelingsSpans.Fuel) (s : FuelingsSpans.Span)
    (h : s ∈ (FuelingsSpans.run hours events).spans) (figure : s.reason = none) :
    ∃ before opening inside after, events = before ++ opening :: (inside ++ after) ∧ opening.id = s.openedBy ∧
      inside.length = s.fuelings ∧ ∀ m ∈ inside, m.imported = opening.imported ∧ m.unordered = false := by
  obtain ⟨before, opening, middle, closing, after, e, _, _, _, _, opened, _, count, clean, _⟩ :=
    FuelingsSpans.every_span_is_proven_from_full_to_full hours events s h
  refine ⟨before, opening, middle ++ [closing], after, by simp [e], opened.symm, by simp [count], fun m hm => ?_⟩
  obtain ⟨evidence, _, _, kind⟩ := (clean figure).1 m hm
  refine ⟨kind, ?_⟩
  cases u : m.unordered with
  | false => rfl
  | true => simp [FuelingsSpans.problem, u] at evidence

/-! ### Cases for the code -/

def list (l : List Json) : Json := Json.arr l.toArray

def fuelingJson (m : Fueling) : Json := Json.mkObj [("id", m.id), ("imported", m.imported), ("timed", m.timed),
    ("valid", m.valid),
  ("segment", m.segment), ("reading", m.reading)]

/-- Each is a list of days that follow one another. -/
def situations : List (List (List Fueling)) :=
  let marks : List Fueling := [{ id := 2, reading := 10 }, { id := 2, reading := 9 }, { id := 2, reading := 11 },
      { id := 2, reading := 11, timed := true },
    { id := 2, reading := 9, timed := true }, { id := 2, reading := 11, imported := false, timed := true },
        { id := 2, reading := 9, imported := false, timed := true },
    { id := 2, reading := 11, valid := false }, { id := 2, reading := 0, valid := false, segment := 0 },
        { id := 2, reading := 11, segment := 2 },
    { id := 2, reading := 11, segment := 0 }, { id := 2, reading := 11, imported := false }]
  let firsts : List Fueling := [{ id := 1, reading := 10 }, { id := 1, reading := 10, timed := true },
      { id := 1, reading := 10, imported := false, timed := true },
    { id := 1, reading := 10, segment := 0 }, { id := 1, reading := 10, imported := false }]
  (firsts.flatMap fun a => marks.map fun b => [[a, b]]) ++ (marks.map fun m => [[m]]) ++
  [[3, 2, 1], [1, 2, 3], [2, 3, 1], [2, 1, 2], [5, 5, 5], [4, 3, 2, 1]].map (fun (readings : List Nat) =>
    [(List.range readings.length).zipWith (fun i r => ({ id := i + 1, reading := r } : Fueling)) readings]) ++
  [ -- one day never touches another
    [[{ id := 1, reading := 1 }], [{ id := 2, reading := 20 }, { id := 3, reading := 10 }],
        [{ id := 4, reading := 30 }]],
    [[{ id := 1, reading := 10 }, { id := 2, reading := 10 }], [{ id := 3, reading := 9 }, { id := 4, reading := 8 }]],
    [[{ id := 1, reading := 20 }], [{ id := 2, reading := 10 }]],
    [[{ id := 1, reading := 3 }, { id := 2, reading := 2, timed := true }, { id := 3, reading := 1, timed := true }]],
    [[{ id := 1, reading := 3, timed := true }, { id := 2, reading := 2, timed := true }], [{ id := 3, reading := 1 },
        { id := 4, reading := 0 }]] ]

def dayCases : Array Json :=
  (situations.map fun days => vector (Json.mkObj [("days", list (days.map fun d => list (d.map fuelingJson)))])
    (list (days.flatMap fun d => (order d).1.map fun m => list [(m.id : Json), ((order d).2 : Json)]))).toArray

def vectors : List Vectors := [⟨"emp8/imported-days", ["B-BR-EMP-839"], dayCases⟩]

end Abastevo.Emp8Days

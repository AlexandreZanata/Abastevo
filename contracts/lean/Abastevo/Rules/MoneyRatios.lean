import Abastevo.Kernel.Contract

/-! Ratios come from sums, and units that differ are never added
(`docs/enterprise/business-rules.md` §4, BR-MONEY-008 and 009). -/

namespace Abastevo.MoneyRatios

open Lean

def maxInt : Int := 9223372036854775807

/-- One closed interval: a product, how much was used (metres or seconds), how
much went in (thousandths of a unit) and what it cost (centavos). -/
structure Interval where
  product : String
  usage : Int
  quantity : Int
  cost : Int

structure Sums where
  usage : Int
  quantity : Int
  cost : Int
  count : Nat
  deriving DecidableEq

def Interval.counts (i : Interval) : Bool := decide (0 < i.usage) && decide (0 < i.quantity)

def Sums.fits (s : Sums) (i : Interval) : Bool :=
  decide (0 ≤ i.cost) && decide (s.usage + i.usage ≤ maxInt) && decide (s.quantity + i.quantity ≤ maxInt) &&
    decide (s.cost + i.cost ≤ maxInt)

def Sums.plus (s : Sums) (i : Interval) : Sums :=
  ⟨s.usage + i.usage, s.quantity + i.quantity, s.cost + i.cost, s.count + 1⟩

/-- Adds the intervals that count. A negative cost or a sum that is too large ends it without an answer. -/
def gather : List Interval → Sums → Option Sums
  | [], s => some s
  | i :: rest, s =>
    if i.counts = false then gather rest s
    else if s.fits i = false then none
    else gather rest (s.plus i)

inductive Outcome
  | insufficient (reason : String)
  | sums (s : Sums)
  deriving DecidableEq

def zero : Sums := ⟨0, 0, 0, 0⟩

def oneProduct (list : List Interval) : Bool :=
  match list.filter (·.counts) with
  | [] => true
  | i :: rest => rest.all fun j => j.product == i.product

/-- By distance gas is refused wherever it is; by hours, when it counts. -/
def hasGas (hours : Bool) (list : List Interval) : Bool :=
  (if hours then list.filter (·.counts) else list).any (·.product == "CNG")

def nothing (hours : Bool) : String := if hours then "NO_HOUR_BASIS" else "NO_CLOSED_INTERVAL"

/-- The totals behind `ComputeDistanceConsumption` and `ComputeHourConsumption`. -/
def totals (hours : Bool) (list : List Interval) : Outcome :=
  if hasGas hours list = true then .insufficient "METHOD_UNSUPPORTED"
  else if oneProduct list = false then .insufficient "METHOD_UNSUPPORTED"
  else match gather list zero with
    | none => .insufficient "METHOD_UNSUPPORTED"
    | some s => if s.usage ≤ 0 ∨ s.quantity ≤ 0 then .insufficient (nothing hours) else .sums s

/-- Half up. -/
def rounded (num den : Nat) : Nat := (2 * num + den) / (2 * den)

/-- An exact fraction in lowest terms. -/
def reduced (num den : Nat) : Nat × Nat := (num / Nat.gcd num den, den / Nat.gcd num den)

/-- The sum of a column over the intervals that count. -/
def column (f : Interval → Int) (list : List Interval) : Int := ((list.filter (·.counts)).map f).sum

theorem gathered_is_the_sum (list : List Interval) (s t : Sums) (h : gather list s = some t) :
    t.usage = s.usage + column (·.usage) list ∧ t.quantity = s.quantity + column (·.quantity) list ∧
    t.cost = s.cost + column (·.cost) list ∧ t.count = s.count + (list.filter (·.counts)).length := by
  induction list generalizing s with
  | nil => simp only [gather, Option.some.injEq] at h; subst h; simp [column]
  | cons i rest ih =>
    simp only [gather] at h
    split at h
    · rename_i skip
      have := ih s h
      simpa [column, List.filter_cons, skip] using this
    · rename_i use
      split at h
      · simp at h
      · have := ih (s.plus i) h
        simp only [Bool.not_eq_false] at use
        simp only [column, List.filter_cons, use, ite_true, List.map_cons, List.sum_cons, List.length_cons,
          Sums.plus] at this ⊢
        omega

/-- The figures behind a ratio are the sums of the intervals that count, and nothing else.
No ratio of one record takes part in them. -/
@[rule "BR-MONEY-008"]
theorem a_ratio_divides_the_sums (hours : Bool) (list : List Interval) (s : Sums) (h : totals hours list = .sums s) :
    s.usage = column (·.usage) list ∧ s.quantity = column (·.quantity) list ∧ s.cost = column (·.cost) list ∧
    0 < s.usage ∧ 0 < s.quantity := by
  simp only [totals] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i t g
        split at h
        · simp at h
        · rename_i pos
          simp only [Outcome.sums.injEq] at h
          subst h
          have := gathered_is_the_sum list zero t g
          simp only [zero] at this
          omega

/-- One record or the same record in two parts: the figure is the same. An average of ratios would change. -/
@[rule "BR-MONEY-008"]
theorem two_parts_of_a_record_give_the_same_totals (a b : Interval) (rest : List Interval) (s t : Sums)
    (ha : a.counts = true) (hb : b.counts = true)
    (split_ : totals false (a :: b :: rest) = .sums s)
    (whole : totals false
      (⟨a.product, a.usage + b.usage, a.quantity + b.quantity, a.cost + b.cost⟩ :: rest) = .sums t) :
    s.usage = t.usage ∧ s.quantity = t.quantity ∧ s.cost = t.cost := by
  have one := a_ratio_divides_the_sums _ _ _ split_
  have two := a_ratio_divides_the_sums _ _ _ whole
  have both : Interval.counts ⟨a.product, a.usage + b.usage, a.quantity + b.quantity, a.cost + b.cost⟩ = true := by
    simp only [Interval.counts, Bool.and_eq_true, decide_eq_true_eq] at ha hb ⊢; omega
  simp only [column, List.filter_cons, ha, hb, both, ite_true, List.map_cons, List.sum_cons] at one two
  omega

/-- The exact fraction that is kept beside the shown number loses nothing. -/
@[rule "BR-MONEY-008"]
theorem the_exact_fraction_loses_nothing (num den : Nat) :
    (reduced num den).1 * den = num * (reduced num den).2 := by
  simp only [reduced]
  have a := Nat.div_mul_cancel (Nat.gcd_dvd_left num den)
  have b := Nat.div_mul_cancel (Nat.gcd_dvd_right num den)
  generalize Nat.gcd num den = g at a b ⊢
  generalize num / g = x at a ⊢
  generalize den / g = y at b ⊢
  rw [← a, ← b]; ac_rfl

/-- The shown number is the nearest one, and a half goes up. -/
@[rule "BR-MONEY-008"]
theorem shown_numbers_round_half_up (num den : Nat) (pos : 0 < den) :
    2 * (rounded num den * den) ≤ 2 * num + den ∧ 2 * num < 2 * (rounded num den * den) + den := by
  have low := Nat.div_mul_le_self (2 * num + den) (2 * den)
  have high := Nat.lt_div_mul_add (a := 2 * num + den) (b := 2 * den) (by omega)
  have same : (2 * num + den) / (2 * den) * (2 * den) = 2 * (rounded num den * den) := by
    simp only [rounded]; ac_rfl
  omega

/-- Two products never share one efficiency figure. -/
@[rule "BR-MONEY-009"]
theorem two_products_give_no_figure (hours : Bool) (list : List Interval) (a b : Interval) (ha : a ∈ list)
    (hb : b ∈ list) (ca : a.counts = true) (cb : b.counts = true) (differ : a.product ≠ b.product) :
    ∃ reason, totals hours list = .insufficient reason := by
  have mixed : oneProduct list = false := by
    simp only [oneProduct]
    have ma : a ∈ list.filter (·.counts) := List.mem_filter.mpr ⟨ha, ca⟩
    have mb : b ∈ list.filter (·.counts) := List.mem_filter.mpr ⟨hb, cb⟩
    split
    · rename_i none_; rw [none_] at ma; simp at ma
    · rename_i i rest all
      rw [all] at ma mb
      apply Bool.eq_false_iff.mpr
      intro same
      have same := List.all_eq_true.mp same
      have pa : a.product = i.product := by
        cases List.mem_cons.mp ma with
        | inl e => rw [e]
        | inr m => exact eq_of_beq (same a m)
      have pb : b.product = i.product := by
        cases List.mem_cons.mp mb with
        | inl e => rw [e]
        | inr m => exact eq_of_beq (same b m)
      exact differ (pa.trans pb.symm)
  refine ⟨"METHOD_UNSUPPORTED", ?_⟩
  simp only [totals, mixed, ite_true, ite_self]

/-! ### Cases for the code -/

def fraction (f : Nat × Nat) : String := if f.2 = 1 then toString f.1 else s!"{f.1}/{f.2}"

/-- Hundredths, with two digits after the point. -/
def decimal (hundredths : Nat) : String :=
  s!"{hundredths / 100}." ++ (if hundredths % 100 < 10 then "0" else "") ++ toString (hundredths % 100)

def refused (reason : String) : Json :=
  Json.mkObj [("reason", reason), ("usage", (0 : Nat)), ("quantity", (0 : Nat)), ("cost", (0 : Nat)), ("exact", ""),
    ("shown", ""), ("perHundred", ""), ("centavos", (0 : Nat)), ("count", (0 : Nat)), ("small", false)]

def ratioCase (hours : Bool) (list : List Interval) : Json :=
  let given := list.map fun i => Json.mkObj
    [("product", i.product), ("usage", toJson i.usage), ("quantity", toJson i.quantity), ("cost", toJson i.cost)]
  vector (Json.mkObj [("hours", hours), ("intervals", Json.arr given.toArray)]) <|
    match totals hours list with
    | .insufficient reason => refused reason
    | .sums s =>
      let (usage, quantity, cost) := (s.usage.toNat, s.quantity.toNat, s.cost.toNat)
      let (num, den) := if hours then (quantity * 3600, usage * 1000) else (usage, quantity)
      let centavos := rounded (cost * if hours then 3600 else 1000) usage
      if maxInt < centavos then refused "METHOD_UNSUPPORTED"
      else Json.mkObj [("reason", ""), ("usage", usage), ("quantity", quantity), ("cost", cost),
        ("exact", fraction (reduced num den)), ("shown", decimal (rounded (num * 100) den)),
        ("perHundred", if hours then "" else decimal (rounded (quantity * 10000) usage)),
        ("centavos", centavos), ("count", s.count), ("small", decide (s.count < 3))]

def diesel (usage quantity cost : Int) : Interval := ⟨"DIESEL_S10", usage, quantity, cost⟩

def ratioCases : Array Json :=
  let lists : List (List Interval) := [
    [], [diesel 0 1000 100], [diesel 1000 0 100], [diesel (-5) 1000 100], [diesel 1000 (-5) 100],
    -- The worked shape: two records whose average of ratios is not the ratio of the sums.
    [diesel 100000 10000 6000, diesel 300000 60000 36000],
    [diesel 400000 70000 42000],
    [diesel 300000 60000 36000, diesel 100000 10000 6000],
    [diesel 100000 10000 6000, diesel 0 5000 1, diesel 300000 60000 36000],
    [diesel 612000 180000 116820, diesel 500000 150000 97350, diesel 1 1 0],
    -- Halves of the shown digit.
    [diesel 8005 1000 1], [diesel 8004 1000 1], [diesel 8015 1000 1], [diesel 1 200 1],
    [diesel 1 201 1], [diesel 1 199 1],
    [diesel 2000 1000 1], [diesel 2001 1000 1], [diesel 1999 1000 1], [diesel 7200 1000 1], [diesel 7201 1000 1],
    [diesel 3 7 11], [diesel 1 1 0], [diesel 1 3 1],
    -- Products that never share a figure.
    [diesel 1000 1000 1, ⟨"ETHANOL", 1000, 1000, 1⟩], [⟨"ETHANOL", 0, 1000, 1⟩, diesel 1000 1000 1],
    [diesel 1000 1000 1, ⟨"DIESEL_S500", 1000, 1000, 1⟩],
    [⟨"CNG", 1000, 1000, 1⟩], [diesel 1000 1000 1, ⟨"CNG", 0, 0, 0⟩], [⟨"CNG", 0, 0, 0⟩],
    [diesel 1 1 1, ⟨"CNG", 1, 1, 1⟩],
    [⟨"ELECTRICITY", 5000, 1000, 100⟩, ⟨"ELECTRICITY", 7000, 1100, 90⟩],
    -- Costs and sums that do not fit.
    [diesel 1000 1000 (-1)], [diesel 0 1000 (-1), diesel 10 10 10],
    [diesel maxInt 1000 1], [diesel maxInt 1000 1, diesel 1 1000 1], [diesel 1000 maxInt 1, diesel 1 1 1],
    [diesel 1000 1000 maxInt, diesel 1 1 1], [diesel 1000 1000 maxInt], [diesel 1 1000 maxInt],
    [diesel 1 1 9223372036854775] ]
  ([false, true].flatMap fun hours => lists.map (ratioCase hours)).toArray

def vectors : List Vectors :=
  [ ⟨"money/ratio", ["BR-MONEY-008", "BR-MONEY-009"], ratioCases⟩ ]

end Abastevo.MoneyRatios

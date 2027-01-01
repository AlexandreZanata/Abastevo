import Abastevo.Rules.CoinsVehicle

/-! The measured consumption of a driver (`docs/product/driver-suite/README.md`, B-BR-DRV-11). The function is the one
of `CoinsVehicle.lean`; here is what the rule of the driver adds to it. -/

namespace Abastevo.VehiclesConsumption

open Lean CoinsVehicle

/-- Natural gas has no accepted method: whatever the fills, the road and the anchors are, no number comes out, neither
from a start with gas nor from a fill of gas on the way. -/
@[rule "B-BR-DRV-11"]
theorem gas_never_gets_a_consumption (i : Interval) (h : i.first.fuel = .cng ∨ ∃ f ∈ i.fills, f.fuel = .cng) :
    ∀ a, compute i ≠ .ok a := by
  intro a k
  have all := a_measure_needs_two_full_tanks_of_one_liquid i a k
  rcases h with h | ⟨f, member, h⟩
  · exact all.2.2.2.1 h
  · exact all.2.2.2.1 ((all.2.2.1 f member).1 ▸ h)

/-- A gap, a new count of the odometer or a missing reading gives no number, whatever the rest is. -/
@[rule "B-BR-DRV-11"]
theorem a_broken_road_never_gets_a_consumption (i : Interval) (h : i.gap = true ∨ i.reset = true ∨ i.missing = true) :
    ∀ a, compute i ≠ .ok a := by
  intro a k
  have all := a_measure_needs_two_full_tanks_of_one_liquid i a k
  rcases h with h | h | h <;> simp_all

theorem last_of_parts (l : List Fill) (a b c : Fill) (rest : List Fill) (h : b.full = c.full) :
    (l ++ a :: b :: rest).getLast?.any Fill.full = (l ++ c :: rest).getLast?.any Fill.full := by
  rw [List.getLast?_append, List.getLast?_append]
  cases rest with
  | nil => simp [h]
  | cons x xs => simp [List.getLast?_cons_cons]

/-- A tank that was filled in two visits counts the same as one visit with the sum: a partial fill is never lost and
never counted twice. -/
@[rule "B-BR-DRV-11"]
theorem two_partial_fills_count_as_their_sum (i : Interval) (before rest : List Fill) (m n c d : Int) (full : Bool)
    (f : Fuel) (cubic : Bool) (one : (Fill.mk m c false f cubic).bad = false)
    (two : (Fill.mk n d full f cubic).bad = false) (sum : (Fill.mk (m + n) (c + d) full f cubic).bad = false) :
    compute { i with fills := before ++ ⟨m, c, false, f, cubic⟩ :: ⟨n, d, full, f, cubic⟩ :: rest } =
      compute { i with fills := before ++ ⟨m + n, c + d, full, f, cubic⟩ :: rest } := by
  have litres : milliOf (before ++ ⟨m, c, false, f, cubic⟩ :: ⟨n, d, full, f, cubic⟩ :: rest) =
      milliOf (before ++ ⟨m + n, c + d, full, f, cubic⟩ :: rest) := by
    simp only [milliOf, List.map_append, List.map_cons, List.sum_append, List.sum_cons]; omega
  have cents : costOf (before ++ ⟨m, c, false, f, cubic⟩ :: ⟨n, d, full, f, cubic⟩ :: rest) =
      costOf (before ++ ⟨m + n, c + d, full, f, cubic⟩ :: rest) := by
    simp only [costOf, List.map_append, List.map_cons, List.sum_append, List.sum_cons]; omega
  have last := last_of_parts before
    ⟨m, c, false, f, cubic⟩ ⟨n, d, full, f, cubic⟩ ⟨m + n, c + d, full, f, cubic⟩ rest rfl
  unfold compute
  simp only [litres, cents, last, List.any_append, List.any_cons, one, two, sum, Bool.false_or, Bool.or_self_left]

/-! ### Cases -/

/-- A chain of fills, and the same chain with each fill cut in two parts. -/
def cut (l : List Fill) (at_ : Int) : List Fill := l.flatMap fun f =>
  if at_ < f.milli ∧ at_ < f.cost then [{ f with milli := at_, cost := at_, full := false },
    { f with milli := f.milli - at_, cost := f.cost - at_ }] else [f]

def intervals : List Interval :=
  let full : Fill := ⟨50000, 30000, true, .s10, false⟩
  let chain : List Fill := [⟨20000, 12000, false, .s10, false⟩, ⟨31500, 19876, false, .s10, false⟩,
    ⟨8750, 5423, true, .s10, false⟩]
  let base : Interval := ⟨full, chain, 512300, false, false, false⟩
  let gas : Fill := ⟨12000, 5400, true, .cng, true⟩
  let parts := [0, 1, 5000, 8749, 12000].map fun n => { base with fills := cut chain n }
  let gases := [{ base with first := gas }, { base with first := gas, fills := [gas] },
    { base with fills := chain ++ [gas] }, { base with fills := gas :: chain },
    { base with fills := chain ++ [{ gas with cubic := false }] }]
  let broken := [{ base with gap := true }, { base with reset := true }, { base with missing := true }]
  base :: parts ++ gases ++ broken

def partCases : Array Json := (intervals.map fun i => vector (intervalJson i) (answerJson (compute i))).toArray

def vectors : List Vectors := [⟨"vehicles/partial-fills", ["B-BR-DRV-11"], partCases⟩]

end Abastevo.VehiclesConsumption

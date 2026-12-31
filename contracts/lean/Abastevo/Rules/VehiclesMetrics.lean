import Abastevo.Kernel.Contract

/-! What the electric energy of one car says (`docs/product/ev/README.md`, B-BR-EV-17 and -18). Energy is Wh, money
is centavos and distance is metres.

The two functions of B-BR-EV-18 do what the theorems say, but the monthly reports of this tree call the second one with
the sum of the amounts that are known: a charge without an amount is left out and the cost still looks complete.
`monthly` is the corrected report (`charge-cost-missing`). It has no cases, and the theorems of B-BR-EV-18 carry no
rule, until that correction is in the tree. -/

namespace Abastevo.VehiclesMetrics

open Lean

def maxEnergy : Int := 1000000000000
def maxMoney : Int := 1000000000000
def maxDistance : Int := 1000000000000

def fits (limit v : Int) : Bool := decide (0 ≤ v ∧ v ≤ limit)

structure Interval where
  wh : Int := 45000
  cents : Int := 6000
  metres : Int := 300000
  hasEnergy : Bool := true
  complete : Bool := true
  gap : Bool := false
  segment : Bool := false
  noOdometer : Bool := false
  socWrong : Bool := false
  /-- The car also burned fuel in the same distance. -/
  mixed : Bool := false
  deriving Repr

inductive Energy
  | unknown (reason : String)
  /-- Wh and centavos per km, as exact fractions of the distance. -/
  | perKm (wh cents : Int × Int)
  deriving DecidableEq, Repr

/-- `EnergyInterval.Compute`. -/
def Interval.compute (i : Interval) : Energy :=
  if !(fits maxEnergy i.wh && fits maxMoney i.cents && fits maxDistance i.metres) then .unknown "input-out-of-bounds"
  else if i.noOdometer then .unknown "odometer-missing"
  else if i.gap then .unknown "declared-fill-gap"
  else if i.segment then .unknown "odometer-segment-boundary"
  else if i.socWrong then .unknown "soc-inconsistent"
  else if i.mixed then .unknown "phev-shared-distance"
  else if i.metres ≤ 0 then .unknown "distance-nonpositive"
  else if !i.hasEnergy then .unknown "energy-unmeasured"
  else if !i.complete then .unknown "partial-measurement"
  else .perKm (i.wh * 1000, i.metres) (i.cents * 1000, i.metres)

/-- A value per km needs measured energy in every session and one whole, positive distance of that car alone. In any
other case there is a reason instead of a number. -/
@[rule "B-BR-EV-17"]
theorem a_value_needs_a_complete_matched_window (i : Interval) (wh cents : Int × Int)
    (h : i.compute = .perKm wh cents) :
    i.noOdometer = false ∧ i.gap = false ∧ i.segment = false ∧ i.socWrong = false ∧ 0 < i.metres ∧
      i.hasEnergy = true ∧ i.complete = true ∧ wh = (i.wh * 1000, i.metres) ∧ cents = (i.cents * 1000, i.metres) := by
  unfold Interval.compute at h
  repeat (split at h; · contradiction)
  simp_all

/-- A car that burned fuel and charged in the same distance gets no value for one of them: no kilometre is given to
the battery or to the tank without evidence. -/
theorem a_shared_distance_is_not_split (i : Interval) (h : i.mixed = true) (wh cents : Int × Int) :
    i.compute ≠ .perKm wh cents := by
  unfold Interval.compute
  repeat (split; · simp)
  simp_all

inductive Cost | unknown (reason : String) | known (total metres : Int)
  deriving DecidableEq, Repr

/-- `CombinedCostPerKm`. -/
def combined (fuel charge metres : Int) : Cost :=
  if !(fits maxMoney fuel && fits maxMoney charge) then .unknown "input-out-of-bounds"
  else if !fits maxDistance metres then .unknown "input-out-of-bounds"
  else if metres ≤ 0 then .unknown "distance-nonpositive"
  else .known (fuel + charge) metres

/-- The cost of the car is the fuel and the charging together, each once, over the one distance that both share. -/
theorem fuel_and_charging_count_once_over_one_distance (fuel charge metres total over : Int)
    (h : combined fuel charge metres = .known total over) : total = fuel + charge ∧ over = metres ∧ 0 < metres := by
  unfold combined at h
  repeat (split at h; · contradiction)
  simp only [Cost.known.injEq] at h; omega

/-- Without fuel, or without charging, the cost of the car is the one of the other alone. -/
theorem one_source_alone_is_the_whole_cost (paid metres : Int) : combined paid 0 metres = combined 0 paid metres := by
  have zero : fits maxMoney 0 = true := by decide
  unfold combined; simp [zero]

/-- The cost of a month in the corrected reports: each fuel purchase has its amount, a charge may have none. -/
def monthly (fuels : List Nat) (charges : List (Option Nat)) (metres : Int) : Cost :=
  if charges.any (·.isNone) then .unknown "charge-cost-missing"
  else combined fuels.sum (charges.filterMap id).sum metres

theorem sum_of_known : (charges : List (Option Nat)) → (∀ c ∈ charges, c ≠ none) →
    ∃ all : List Nat, charges = all.map some ∧ (charges.filterMap id).sum = all.sum
  | [], _ => ⟨[], rfl, rfl⟩
  | none :: _, h => absurd rfl (h none (by simp))
  | some n :: rest, h => by
    obtain ⟨all, same, sum⟩ := sum_of_known rest fun c m => h c (List.mem_cons_of_mem _ m)
    exact ⟨n :: all, by simp [same], by simp [sum]⟩

/-- A cost per km exists only when every charge of the month says what it cost, and then it holds all of them: the
known part is never shown as if it were the whole. -/
theorem a_month_is_whole_or_unknown (fuels : List Nat) (charges : List (Option Nat)) (metres total over : Int)
    (h : monthly fuels charges metres = .known total over) :
    ∃ all : List Nat, charges = all.map some ∧ total = fuels.sum + all.sum ∧ over = metres ∧ 0 < metres := by
  unfold monthly at h
  split at h
  · contradiction
  · rename_i whole
    have each : ∀ c ∈ charges, c ≠ none := by
      rintro _ m rfl
      exact whole (List.any_eq_true.mpr ⟨none, m, rfl⟩)
    obtain ⟨all, same, sum⟩ := sum_of_known charges each
    obtain ⟨a, b, c⟩ := fuel_and_charging_count_once_over_one_distance _ _ _ _ _ h
    exact ⟨all, same, by rw [a, sum], b, c⟩

/-- One charge without an amount hides the number, whatever the others say. -/
theorem one_silent_charge_leaves_the_month_unknown (fuels : List Nat) (before after : List (Option Nat))
    (metres : Int) :
    monthly fuels (before ++ none :: after) metres = .unknown "charge-cost-missing" := by simp [monthly]

/-! ### Cases for the code -/

def fraction (n d : Int) : Json :=
  let g : Int := Nat.gcd n.natAbs d.natAbs
  if d / g = 1 then toString (n / g) else s!"{n / g}/{d / g}"

def intervalCases : Array Json :=
  let one (i : Interval) := vector (Json.mkObj
      [("wh", i.wh), ("cents", i.cents), ("metres", i.metres), ("has_energy", i.hasEnergy), ("complete", i.complete),
       ("gap", i.gap), ("segment", i.segment), ("no_odometer", i.noOdometer), ("soc_wrong", i.socWrong),
       ("mixed", i.mixed)])
    (match i.compute with
      | .unknown r => Json.mkObj [("unknown", r), ("wh_per_km", ""), ("cents_per_km", "")]
      | .perKm w c => Json.mkObj
          [("unknown", ""), ("wh_per_km", fraction w.1 w.2), ("cents_per_km", fraction c.1 c.2)])
  let flags : List Bool := [false, true]
  let numbers : List Interval :=
    [ {}, { wh := 0 }, { wh := -1 }, { wh := 1000000000000 }, { wh := 1000000000001 }, { cents := 0 }, { cents := -1 },
      { cents := 1000000000000 }, { cents := 1000000000001 }, { metres := 0 }, { metres := -1 }, { metres := 1 },
      { metres := 1000000000000 }, { metres := 1000000000001 }, { wh := 7, cents := 11, metres := 13000 } ]
  ((numbers.map one) ++ flags.flatMap fun a => flags.flatMap fun b => flags.flatMap fun c =>
    flags.flatMap fun d => flags.flatMap fun e => flags.flatMap fun f => flags.map fun g =>
      one { noOdometer := a, gap := b, segment := c, socWrong := d, mixed := e, hasEnergy := !f,
            complete := !g }).toArray

def costCases : Array Json :=
  let one (fuel charge metres : Int) := vector (Json.mkObj [("fuel", fuel), ("charge", charge), ("metres", metres)])
    (match combined fuel charge metres with
      | .unknown r => Json.mkObj [("unknown", r), ("total", (0 : Int)), ("per_km", "")]
      | .known t m => Json.mkObj [("unknown", ""), ("total", t), ("per_km", fraction (t * 1000) m)])
  let money : List Int := [-1, 0, 12345, 1000000000000, 1000000000001]
  let ways : List Int := [-1, 0, 1, 300000, 1000000000000, 1000000000001]
  (money.flatMap fun a => money.flatMap fun b => ways.map fun m => one a b m).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/energy-per-km", ["B-BR-EV-17", "B-BR-EV-18"], intervalCases⟩,
    ⟨"vehicles/combined-cost", ["B-BR-EV-18"], costCases⟩ ]

end Abastevo.VehiclesMetrics

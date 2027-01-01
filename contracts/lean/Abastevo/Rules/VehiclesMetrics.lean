import Abastevo.Kernel.Contract

/-! What the electric energy of one car says (`docs/product/ev/README.md`, B-BR-EV-17 and -18). Energy is Wh, money
is centavos and distance is metres. -/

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
@[rule "B-BR-EV-18"]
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
@[rule "B-BR-EV-18"]
theorem fuel_and_charging_count_once_over_one_distance (fuel charge metres total over : Int)
    (h : combined fuel charge metres = .known total over) : total = fuel + charge ∧ over = metres ∧ 0 < metres := by
  unfold combined at h
  repeat (split at h; · contradiction)
  simp only [Cost.known.injEq] at h; omega

/-- Without fuel, or without charging, the cost of the car is the one of the other alone. -/
theorem one_source_alone_is_the_whole_cost (paid metres : Int) : combined paid 0 metres = combined 0 paid metres := by
  have zero : fits maxMoney 0 = true := by decide
  unfold combined; simp [zero]

/-- What the diary of one car holds in a month. -/
structure Month where
  /-- What each fuel purchase cost. -/
  fuels : List Nat := []
  /-- What each charge cost, or nothing when the driver did not say. -/
  charges : List (Option Nat) := []
  /-- Shown apart: whether the amount of a charge holds them is not known. -/
  fees : Nat := 0
  expenses : Nat := 0
  metres : Int := 300000
  noOdometer : Bool := false
  gap : Bool := false
  segment : Bool := false

/-- `Store.BuildReport`, the cost of the car for each km. -/
def Month.cost (m : Month) : Cost :=
  if m.noOdometer then .unknown "odometer-missing"
  else if m.gap then .unknown "declared-fill-gap"
  else if m.segment then .unknown "odometer-segment-boundary"
  else if m.charges.any (·.isNone) then .unknown "charge-cost-missing"
  else combined m.fuels.sum (m.charges.filterMap id).sum m.metres

/-- `Store.BuildReport`, the consumption of each source: one distance for both has no value for either. -/
def Month.shared (m : Month) : Bool := !m.fuels.isEmpty && !m.charges.isEmpty

theorem sum_of_known : (charges : List (Option Nat)) → (∀ c ∈ charges, c ≠ none) →
    ∃ all : List Nat, charges = all.map some ∧ (charges.filterMap id).sum = all.sum
  | [], _ => ⟨[], rfl, rfl⟩
  | none :: _, h => absurd rfl (h none (by simp))
  | some n :: rest, h => by
    obtain ⟨all, same, sum⟩ := sum_of_known rest fun c m => h c (List.mem_cons_of_mem _ m)
    exact ⟨n :: all, by simp [same], by simp [sum]⟩

/-- A cost per km exists only when every charge of the month says what it cost, and then it holds all of them: the
known part is never shown as if it were the whole. Fees and other expenses are not in it. -/
@[rule "B-BR-EV-18"]
theorem a_month_is_whole_or_unknown (m : Month) (total over : Int) (h : m.cost = .known total over) :
    ∃ all : List Nat, m.charges = all.map some ∧ total = m.fuels.sum + all.sum ∧ over = m.metres ∧ 0 < m.metres ∧
      m.noOdometer = false ∧ m.gap = false ∧ m.segment = false := by
  unfold Month.cost at h
  split at h; · contradiction
  rename_i odometer
  split at h; · contradiction
  rename_i gap
  split at h; · contradiction
  rename_i segment
  split at h; · contradiction
  rename_i whole
  have each : ∀ c ∈ m.charges, c ≠ none := by
    rintro _ i rfl
    exact whole (List.any_eq_true.mpr ⟨none, i, rfl⟩)
  obtain ⟨all, same, sum⟩ := sum_of_known m.charges each
  obtain ⟨a, b, c⟩ := fuel_and_charging_count_once_over_one_distance _ _ _ _ _ h
  exact ⟨all, same, by rw [a, sum], b, c, by simpa using odometer, by simpa using gap, by simpa using segment⟩

/-- One charge without an amount hides the number, whatever the others say. -/
@[rule "B-BR-EV-18"]
theorem one_silent_charge_leaves_the_month_unknown (m : Month) (before after : List (Option Nat))
    (silent : m.charges = before ++ none :: after) (total over : Int) : m.cost ≠ .known total over := by
  intro h
  obtain ⟨all, same, _⟩ := a_month_is_whole_or_unknown m total over h
  have : (none : Option Nat) ∈ all.map some := same ▸ silent ▸ by simp
  simp at this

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

def monthCases : Array Json :=
  let one (m : Month) := vector (Json.mkObj
      [("fuels", toJson m.fuels),
       ("charges", Json.arr (m.charges.map fun | some n => toJson n | none => Json.null).toArray),
       ("fees", m.fees), ("expenses", m.expenses), ("metres", m.metres), ("no_odometer", m.noOdometer), ("gap", m.gap),
       ("segment", m.segment)])
    (Json.mkObj [("cost", match m.cost with | .unknown r => r | .known t over => fraction (t * 1000) over),
      ("shared", m.shared)])
  let diaries : List Month :=
    [ { fuels := [20000, 15000] }, { charges := [some 6000, some 4500] }, { charges := [some 0, some 0] },
      { fuels := [20000], charges := [some 6000] }, { charges := [some 6000, none] }, { charges := [none, some 6000] },
      { charges := [none, none] }, { fuels := [20000], charges := [none] },
      { fuels := [20000, 15000], charges := [some 6000, none, some 1] },
      { fuels := [20000], charges := [some 6000], fees := 700, expenses := 9900 },
      { charges := [some 6000, none], fees := 700 } ]
  let flags : List Bool := [false, true]
  (diaries.flatMap fun d => ([-5, 0, 1, 7000, 300000] : List Int).map (fun metres => one { d with metres }) ++
    flags.flatMap fun a => flags.flatMap fun b => flags.map fun c =>
      one { d with noOdometer := a, gap := b, segment := c }).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/month-cost", ["B-BR-EV-18"], monthCases⟩,
    ⟨"vehicles/energy-per-km", ["B-BR-EV-17", "B-BR-EV-18"], intervalCases⟩,
    ⟨"vehicles/combined-cost", ["B-BR-EV-18"], costCases⟩ ]

end Abastevo.VehiclesMetrics

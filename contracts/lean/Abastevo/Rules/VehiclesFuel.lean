import Abastevo.Kernel.Contract

/-! What a car uses and what energy costs at home (`docs/product/road-costs.md`, B-BR-ROAD-07, -10 and -11). -/

namespace Abastevo.VehiclesFuel

open Lean

/-! ### Ethanol or gasoline for one car (B-BR-ROAD-07) -/

/-- `part / whole` in tenths of a percent, half up. Both have the same number of decimals. -/
def tenths (part whole : Nat) : Nat := (2000 * part + whole) / (2 * whole)

/-- Rounding keeps the order of two ratios: `a / b ≤ c / d` gives the same order of what the screen shows. -/
theorem tenths_mono (a b c d : Nat) (hb : 0 < b) (hd : 0 < d) (h : a * d ≤ c * b) : tenths a b ≤ tenths c d := by
  unfold tenths
  rw [Nat.le_div_iff_mul_le (by omega)]
  have q := Nat.div_mul_le_self (2000 * a + b) (2 * b)
  generalize (2000 * a + b) / (2 * b) = n at q ⊢
  apply Nat.le_of_mul_le_mul_left _ hb
  calc b * (n * (2 * d)) = n * (2 * b) * d := by simp only [Nat.mul_comm, Nat.mul_left_comm]
    _ ≤ (2000 * a + b) * d := Nat.mul_le_mul_right d q
    _ = 2000 * (a * d) + b * d := by rw [Nat.add_mul, Nat.mul_assoc]
    _ ≤ 2000 * (c * b) + b * d := by omega
    _ = b * (2000 * c + d) := by rw [Nat.mul_add, Nat.mul_comm c b, Nat.mul_left_comm]

inductive Verdict | ethanol | even | gasoline
  deriving DecidableEq, Repr

def Verdict.code : Verdict → String
  | ethanol => "ETHANOL" | even => "EVEN" | gasoline => "GASOLINE"

def verdict (ratio threshold : Nat) : Verdict :=
  if ratio < threshold then .ethanol else if threshold < ratio then .gasoline else .even

/-- Consumption of one fuel in tenths of a km for each litre. -/
structure Efficiency where
  city : Option Nat
  highway : Option Nat
  deriving Repr

structure Leg where
  threshold : Nat
  verdict : Verdict
  deriving DecidableEq, Repr

def leg (ratio : Nat) : Option Nat → Option Nat → Option Leg
  | some e, some g => some ⟨tenths e g, verdict ratio (tenths e g)⟩
  | _, _ => none

structure Parity where
  ratio : Nat
  city : Option Leg
  highway : Option Leg
  deriving Repr

/-- `OwnCarParityRule.evaluate`; prices are thousandths of a real. -/
def evaluate (ethanol gasoline : Nat) (e g : Option Efficiency) : Option Parity :=
  match e, g with
  | some e, some g =>
    if ethanol = 0 ∨ gasoline = 0 then none
    else
      let ratio := tenths ethanol gasoline
      match leg ratio e.city g.city, leg ratio e.highway g.highway with
      | none, none => none
      | city, highway => some ⟨ratio, city, highway⟩
  | _, _ => none

/-- One answer for the car, only when the city and the highway do not disagree. -/
def Parity.verdict (p : Parity) : Option Verdict :=
  match p.city, p.highway with
  | some a, some b => if a.verdict = b.verdict then some a.verdict else none
  | some a, none => some a.verdict
  | none, some b => some b.verdict
  | none, none => none

/-- The app says ethanol only when a kilometre with it is truly cheaper, and gasoline only when that one is: rounding
to what the screen shows never turns the answer around. -/
@[rule "B-BR-ROAD-07"]
theorem the_named_fuel_is_the_cheaper_one (ethanol gasoline e g : Nat) (he : 0 < g) (hg : 0 < gasoline) :
    (verdict (tenths ethanol gasoline) (tenths e g) = .ethanol → ethanol * g < e * gasoline) ∧
    (verdict (tenths ethanol gasoline) (tenths e g) = .gasoline → e * gasoline < ethanol * g) := by
  constructor <;> intro h <;> apply Nat.lt_of_not_le <;> intro wrong
  · have := tenths_mono e g ethanol gasoline he hg wrong
    unfold verdict at h; split at h
    · omega
    · split at h <;> contradiction
  · have := tenths_mono ethanol gasoline e g hg he wrong
    unfold verdict at h; split at h
    · contradiction
    · split at h
      · omega
      · contradiction

/-- A car without the two values of one kind of road keeps the general reference; no missing value is guessed. -/
@[rule "B-BR-ROAD-07"]
theorem without_both_values_there_is_no_own_answer (ethanol gasoline : Nat) (e g : Option Efficiency) (p : Parity)
    (h : evaluate ethanol gasoline e g = some p) :
    ∃ a b, e = some a ∧ g = some b ∧ 0 < ethanol ∧ 0 < gasoline ∧
      (p.city.isSome = (a.city.isSome && b.city.isSome)) ∧ (p.highway.isSome = (a.highway.isSome && b.highway.isSome)) ∧
      (p.city.isSome || p.highway.isSome) = true := by
  cases e with
  | none => simp [evaluate] at h
  | some a =>
    cases g with
    | none => simp [evaluate] at h
    | some b =>
      refine ⟨a, b, rfl, rfl, ?_⟩
      unfold evaluate at h; simp only at h; split at h
      · contradiction
      · rename_i positive
        obtain ⟨ac, ah⟩ := a; obtain ⟨bc, bh⟩ := b
        cases ac <;> cases bc <;> cases ah <;> cases bh <;> simp [leg] at h <;> subst h <;> simp <;> omega

/-- When the city and the highway point to different fuels the car gets no single answer. -/
@[rule "B-BR-ROAD-07"]
theorem a_single_answer_holds_on_every_known_road (p : Parity) (v : Verdict) (h : p.verdict = some v) :
    (∀ l, p.city = some l → l.verdict = v) ∧ (∀ l, p.highway = some l → l.verdict = v) := by
  obtain ⟨r, c, w⟩ := p
  cases c <;> cases w <;> simp_all [Parity.verdict]

/-! ### Charging at home (B-BR-ROAD-10). A price is ten-thousandths of a real for each kWh. -/

structure Reference where
  distributors : List (String × Nat)
  surcharge : Nat
  deriving Repr

inductive Price | bill (e4 : Nat) | reference (e4 : Nat)
  deriving DecidableEq, Repr

/-- `HomeChargingRule.price`. -/
def price (bill : Option Nat) (picked : Option String) (reference : Option Reference) : Option Price :=
  match bill, reference, picked with
  | some b, _, _ => some (.bill b)
  | none, some r, some id => (r.distributors.find? (·.1 == id)).map fun d => .reference (d.2 + r.surcharge)
  | none, _, _ => none

/-- The value of the person's own bill wins, and neither the tariff nor the flag is added to it. -/
@[rule "B-BR-ROAD-10" "B-BR-EV-19"]
theorem the_bill_wins_over_every_reference (b : Nat) (picked : Option String) (r : Option Reference) :
    price (some b) picked r = some (.bill b) := by simp [price]

/-- Without a bill the price is the tariff of the picked distributor plus the flag, and never one that the person did
not pick or that left the table. -/
@[rule "B-BR-ROAD-10" "B-BR-EV-19"]
theorem a_reference_is_of_the_picked_distributor (picked : Option String) (r : Option Reference) (p : Price)
    (h : price none picked r = some p) :
    ∃ t id kwh, r = some t ∧ picked = some id ∧ (id, kwh) ∈ t.distributors ∧ p = .reference (kwh + t.surcharge) := by
  cases r with
  | none => simp [price] at h
  | some t =>
    cases picked with
    | none => simp [price] at h
    | some id =>
      simp only [price, Option.map_eq_some_iff] at h
      obtain ⟨d, found, rfl⟩ := h
      have name : d.1 = id := by simpa using List.find?_some found
      exact ⟨t, id, d.2, rfl, rfl, by rw [← name]; exact List.mem_of_find?_eq_some found, rfl⟩

/-- `HomeChargingRule.isLate`: months are counted from one origin, the day is 1 to 31. -/
def late (flagMonth month day : Nat) : Bool := decide (flagMonth < if 5 ≤ day then month else month - 1)

/-- The flag of this month and an announced one are never late. The one of the month before is late from the fifth day
on and not one day earlier; an older one always is. -/
@[rule "B-BR-ROAD-10"]
theorem a_flag_is_late_from_the_fifth_day (flagMonth month day : Nat) :
    late flagMonth month day = true ↔ flagMonth < month ∧ (5 ≤ day ∨ flagMonth + 1 < month) := by
  unfold late; split <;> simp <;> omega

/-- `HomeChargingRule.costCentavos`: Wh times ten-thousandths, half up to the centavo. -/
def homeCost (wh e4 : Nat) : Nat := (wh * e4 + 50000) / 100000

/-- More energy or a dearer kWh never costs less, and energy that costs half a centavo or more is never free. -/
@[rule "B-BR-ROAD-10"]
theorem the_home_cost_never_hides_energy (wh more e4 dearer : Nat) (h : wh ≤ more) (k : e4 ≤ dearer) :
    homeCost wh e4 ≤ homeCost more dearer ∧ (homeCost wh e4 = 0 ↔ wh * e4 < 50000) := by
  have : wh * e4 ≤ more * dearer := Nat.mul_le_mul h k
  unfold homeCost
  exact ⟨Nat.div_le_div_right (by omega), by omega⟩

/-! ### Motor oil (B-BR-ROAD-11) -/

/-- `MotorOilRule.nonconformingTenths`: tenths of a percent. -/
def oilRate (samples bad : Nat) : Option Nat :=
  if samples < 5 then none else some ((bad * 1000 + samples / 2) / samples)

/-- Under five samples there is no rate at all, however bad they were; from five on there is one and it is never above
100%. -/
@[rule "B-BR-ROAD-11"]
theorem a_rate_needs_five_samples (samples bad : Nat) (h : bad ≤ samples) :
    (oilRate samples bad = none ↔ samples < 5) ∧ ∀ r, oilRate samples bad = some r → r ≤ 1000 := by
  unfold oilRate; split
  · simp_all
  · rename_i enough
    refine ⟨by simp; omega, fun r hr => ?_⟩
    simp only [Option.some.injEq] at hr; subst hr
    apply Nat.le_of_lt_succ
    rw [Nat.div_lt_iff_lt_mul (by omega)]
    omega

/-! ### Cases for the code -/

def optJson : Option Nat → Json
  | none => Json.null
  | some n => n

def parityCases : Array Json :=
  let legJson : Option Leg → Json
    | none => Json.null
    | some l => Json.mkObj [("threshold", l.threshold), ("verdict", l.verdict.code)]
  let efficiency : Option Efficiency → Json
    | none => Json.null
    | some e => Json.mkObj [("city", optJson e.city), ("highway", optJson e.highway)]
  let one (ethanol gasoline : Nat) (e g : Option Efficiency) := vector
    (Json.mkObj [("ethanol_price", ethanol), ("gasoline_price", gasoline), ("ethanol", efficiency e),
      ("gasoline", efficiency g)])
    (match evaluate ethanol gasoline e g with
      | none => Json.null
      | some p => Json.mkObj [("ratio", p.ratio), ("city", legJson p.city), ("highway", legJson p.highway),
          ("verdict", match p.verdict with | none => Json.null | some v => v.code)])
  let prices : List (Nat × Nat) :=
    [(4090, 6340), (4800, 6000), (4320, 6000), (4200, 6000), (4197, 6000), (4196, 6000), (4203, 6000), (4204, 6000),
     (0, 6000), (4000, 0), (1, 1), (6000, 4000), (4999, 6999)]
  let cars : List (Option Efficiency × Option Efficiency) :=
    [ (some ⟨some 99, some 107⟩, some ⟨some 133, some 154⟩), (some ⟨some 70, some 84⟩, some ⟨some 100, some 120⟩),
      (some ⟨some 70, none⟩, some ⟨some 100, some 120⟩), (some ⟨some 70, none⟩, some ⟨none, some 120⟩),
      (some ⟨none, some 71⟩, some ⟨none, some 101⟩), (none, some ⟨some 100, some 120⟩),
      (some ⟨some 70, some 84⟩, none), (none, none), (some ⟨some 5, some 1500⟩, some ⟨some 1500, some 5⟩) ]
  (cars.flatMap fun (e, g) => prices.map fun (a, b) => one a b e g).toArray

def priceCases : Array Json :=
  let table : Reference := ⟨[("east", 8906), ("west", 7000), ("zero", 0)], 189⟩
  let green : Reference := ⟨[("east", 8906)], 0⟩
  let refJson : Option Reference → Json
    | none => Json.null
    | some r => Json.mkObj [("surcharge", r.surcharge),
        ("distributors", Json.arr (r.distributors.map fun d => Json.mkObj [("id", d.1), ("kwh", d.2)]).toArray)]
  let idJson : Option String → Json
    | none => Json.null
    | some s => s
  let one (bill : Option Nat) (picked : Option String) (r : Option Reference) := vector
    (Json.mkObj [("bill", optJson bill), ("picked", idJson picked), ("reference", refJson r)])
    (match price bill picked r with
      | none => Json.null
      | some (.bill n) => Json.mkObj [("kind", "BILL"), ("e4", n)]
      | some (.reference n) => Json.mkObj [("kind", "REFERENCE"), ("e4", n)])
  let bills : List (Option Nat) := [none, some 1, some 10250]
  let ids : List (Option String) := [none, some "east", some "west", some "zero", some "gone"]
  let tables : List (Option Reference) := [none, some table, some green]
  (bills.flatMap fun b => ids.flatMap fun i => tables.map fun r => one b i r).toArray

/-- The day before the flag month, its days and the days of the two months after it: 2027-01 is month 24324. -/
def lateCases : Array Json :=
  let year (m : Nat) : Nat := (m - 1) / 12
  let ofYear (m : Nat) : Nat := (m - 1) % 12 + 1
  let one (flag month day : Nat) := vector
    (Json.mkObj [("flag_year", year flag), ("flag_month", ofYear flag), ("year", year month),
      ("month", ofYear month), ("day", day)]) (late flag month day)
  let days : List Nat := [1, 3, 4, 5, 6, 28, 30]
  let months : List Nat := [24323, 24324, 24325, 24328]
  ([24324, 24325].flatMap fun f => months.flatMap fun m => days.map fun d => one f m d).toArray

def costCases : Array Json :=
  let one (wh e4 : Nat) := vector (Json.mkObj [("wh", wh), ("e4", e4)]) (homeCost wh e4)
  let prices : List Nat := [1, 9095, 10000, 99999, 100000]
  ([0, 1, 4, 5, 38000, 11400, 1000000000].flatMap fun wh => prices.map fun e => one wh e).toArray

def oilCases : Array Json :=
  let one (samples bad : Nat) := vector
    (Json.mkObj [("samples", samples), ("bad", bad)]) (optJson (oilRate samples bad))
  ([(0, 0), (1, 1), (4, 0), (4, 4), (5, 0), (5, 1), (5, 5), (6, 1), (6, 5), (9, 9), (380, 42), (2000, 1), (2001, 1),
    (3, 2), (7, 3)].map fun (s, b) => one s b).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/own-car-parity", ["B-BR-ROAD-07"], parityCases⟩,
    ⟨"vehicles/home-price", ["B-BR-ROAD-10", "B-BR-EV-19"], priceCases⟩,
    ⟨"vehicles/flag-late", ["B-BR-ROAD-10"], lateCases⟩,
    ⟨"vehicles/home-cost", ["B-BR-ROAD-10"], costCases⟩,
    ⟨"vehicles/oil-rate", ["B-BR-ROAD-11"], oilCases⟩ ]

end Abastevo.VehiclesFuel

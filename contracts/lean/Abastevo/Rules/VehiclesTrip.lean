import Abastevo.Kernel.Contract

/-! Trip cost and the freight floor (`docs/product/road-costs.md`, B-BR-ROAD-05 and -06). Distance is metres, money
is centavos, energy is millionths or thousandths of a litre (or kWh) and consumption is tenths of a km per unit. -/

namespace Abastevo.VehiclesTrip

open Lean

/-- Half up, for values that are never negative: `divRound` and `roundedDivision`. -/
def rounded (value by_ : Nat) : Nat := (value + by_ / 2) / by_

theorem rounded_near (v d : Nat) (h : 0 < d) :
    2 * v ≤ 2 * (d * rounded v d) + d ∧ 2 * (d * rounded v d) ≤ 2 * v + d := by
  have a := Nat.div_add_mod (v + d / 2) d
  have b := Nat.mod_lt (v + d / 2) h
  unfold rounded; omega

theorem rounded_mono {a b : Nat} (d : Nat) (h : a ≤ b) : rounded a d ≤ rounded b d :=
  Nat.div_le_div_right (by omega)

/-! ### The trip on the phone (B-BR-ROAD-05) -/

structure Trip where
  distance : Nat
  back : Nat := 0
  /-- Percent of the way inside cities. -/
  share : Nat := 0
  city : Nat
  highway : Nat
  price : Nat
  margin : Nat := 0
  /-- What the tolls add up to; nothing when nobody looked them up. -/
  tolls : Option Nat := none
  parking : Nat := 0
  food : Nat := 0
  lodging : Nat := 0
  other : Nat := 0
  people : Nat := 1
  tank : Option Nat := none
  deriving Repr

def Trip.way (t : Trip) : Nat := t.distance + t.back
def Trip.cityWay (t : Trip) : Nat := rounded (t.way * t.share) 100

/-- Energy before the margin, in millionths. -/
def Trip.plain (t : Trip) : Nat :=
  rounded (t.cityWay * 10000) t.city + rounded ((t.way - t.cityWay) * 10000) t.highway

def Trip.micro (t : Trip) : Nat := rounded (t.plain * (100 + t.margin)) 100
def Trip.energy (t : Trip) : Nat := rounded t.micro 1000
def Trip.energyCost (t : Trip) : Nat := rounded (t.micro * t.price) 10000000
def Trip.extras (t : Trip) : Nat := t.parking + t.food + t.lodging + t.other

/-- `TripCostCalculator.calculate`. -/
def Trip.total (t : Trip) : Nat := t.energyCost + t.tolls.getD 0 + t.extras

/-- Stops after leaving with a full tank. -/
def Trip.stops (t : Trip) : Option Nat := t.tank.map fun tank => (t.energy + tank - 1) / tank - 1

def Trip.perKm (t : Trip) : Nat := rounded (t.total * 1000) t.way
def Trip.perPerson (t : Trip) : Nat := rounded t.total t.people

/-- The city and the highway part make the whole way: no metre is lost or driven twice. -/
@[rule "B-BR-ROAD-05"]
theorem the_two_parts_are_the_whole_way (t : Trip) (h : t.share ≤ 100) :
    t.cityWay + (t.way - t.cityWay) = t.way := by
  have a : t.way * t.share ≤ t.way * 100 := Nat.mul_le_mul_left _ h
  have b := (rounded_near (t.way * t.share) 100 (by omega)).2
  unfold Trip.cityWay; omega

/-- With no margin the app adds nothing of its own, and a margin that the person chose never lowers the cost. -/
@[rule "B-BR-ROAD-05"]
theorem no_correction_is_invented (t : Trip) :
    ({ t with margin := 0 } : Trip).micro = t.plain ∧
    ({ t with margin := 0 } : Trip).energyCost ≤ t.energyCost := by
  have zero : ({ t with margin := 0 } : Trip).micro = t.plain := by
    show rounded (t.plain * (100 + 0)) 100 = t.plain
    unfold rounded; omega
  refine ⟨zero, ?_⟩
  have up : t.plain ≤ t.micro := by
    have a : t.plain * 100 ≤ t.plain * (100 + t.margin) := Nat.mul_le_mul_left _ (by omega)
    have b := rounded_mono 100 a
    have c : rounded (t.plain * 100) 100 = t.plain := by unfold rounded; omega
    unfold Trip.micro; omega
  show rounded (({ t with margin := 0 } : Trip).micro * t.price) 10000000 ≤ rounded (t.micro * t.price) 10000000
  rw [zero]; exact rounded_mono _ (Nat.mul_le_mul_right _ up)

/-- One more centavo of toll or of a typed cost is one more centavo of total, and none of them is counted twice. -/
@[rule "B-BR-ROAD-05"]
theorem each_cost_enters_the_total_once (t : Trip) (toll a b c d : Nat) :
    ({ t with tolls := some toll, parking := a, food := b, lodging := c, other := d } : Trip).total =
      ({ t with tolls := none, parking := 0, food := 0, lodging := 0, other := 0 } : Trip).total +
        toll + a + b + c + d := by
  show _ + toll + (a + b + c + d) = _ + 0 + (0 + 0 + 0 + 0) + toll + a + b + c + d
  have : ({ t with tolls := some toll, parking := a, food := b, lodging := c, other := d } : Trip).energyCost =
    ({ t with tolls := none, parking := 0, food := 0, lodging := 0, other := 0 } : Trip).energyCost := rfl
  omega

/-- The shares of the people add up to the total, to half a centavo for each person. -/
@[rule "B-BR-ROAD-05"]
theorem the_people_together_pay_the_trip (t : Trip) (h : 0 < t.people) :
    2 * t.total ≤ 2 * (t.people * t.perPerson) + t.people ∧ 2 * (t.people * t.perPerson) ≤ 2 * t.total + t.people :=
  rounded_near t.total t.people h

/-- The stops are enough for the whole way, and one stop less would not be. -/
@[rule "B-BR-ROAD-05"]
theorem the_stops_are_enough_and_none_is_spare (t : Trip) (tank : Nat) (h : t.tank = some tank) (k : 0 < tank) :
    ∃ stops, t.stops = some stops ∧ t.energy ≤ tank * (stops + 1) ∧ (stops = 0 ∨ tank * stops < t.energy) := by
  refine ⟨(t.energy + tank - 1) / tank - 1, by simp [Trip.stops, h], ?_⟩
  have a := Nat.div_add_mod (t.energy + tank - 1) tank
  have b := Nat.mod_lt (t.energy + tank - 1) k
  cases q : (t.energy + tank - 1) / tank with
  | zero => rw [q] at a; simp at a ⊢; omega
  | succ n =>
    rw [q] at a
    simp only [Nat.add_sub_cancel, Nat.mul_add, Nat.mul_one] at a ⊢
    omega

/-! ### Energy of a trip on the server (B-BR-ROAD-05) -/

/-- `TripCostRequest.Energy`: litres in thousandths and centavos. -/
def serverEnergy (distance tenths price : Int) : Option (Nat × Nat) :=
  if distance < 0 ∨ 24000000 < distance ∨ tenths < 1 ∨ 1000 < tenths ∨ price < 1 ∨ 100000 < price then none
  else some (rounded (distance.toNat * 10) tenths.toNat, rounded (distance.toNat * price.toNat) (tenths.toNat * 1000))

/-- The cost comes from the exact distance, consumption and price, rounded once: it is never more than half a centavo
from the true value, and not made from a volume that was already rounded. -/
@[rule "B-BR-ROAD-05"]
theorem the_server_rounds_the_cost_once (distance tenths price volume cost : Nat)
    (h : serverEnergy distance tenths price = some (volume, cost)) :
    2 * (distance * price) ≤ 2 * (tenths * 1000 * cost) + tenths * 1000 ∧
    2 * (tenths * 1000 * cost) ≤ 2 * (distance * price) + tenths * 1000 := by
  unfold serverEnergy at h; split at h
  · contradiction
  · rename_i bounds
    simp only [Int.toNat_natCast, Option.some.injEq, Prod.mk.injEq] at h
    rw [← h.2]; exact rounded_near _ _ (by omega)

/-! ### The freight floor (B-BR-ROAD-06) -/

/-- One column of the act: axles, displacement in ten-thousandths of a real for each km, loading in centavos. -/
structure Column where
  axles : Nat
  ccd : Nat
  cc : Nat
  deriving DecidableEq, Repr

/-- `axleColumn`: the same number of axles, else the next lower column, else the next higher one. -/
def pick (columns : List Column) (axles : Nat) : Option Nat :=
  let has := columns.map Column.axles
  if axles ∈ has then some axles
  else (has.filter (· < axles)).max?.or (has.filter (axles < ·)).min?

/-- The act always gives a column when it has one, and never the higher one while a lower one exists. -/
@[rule "B-BR-ROAD-06"]
theorem the_column_is_the_next_lower_then_the_next_higher (columns : List Column) (axles used : Nat)
    (h : pick columns axles = some used) :
    used ∈ columns.map Column.axles ∧
    (used ≤ axles → ∀ c ∈ columns, c.axles ≤ axles → c.axles ≤ used) ∧
    (axles < used → (∀ c ∈ columns, axles < c.axles) ∧ ∀ c ∈ columns, used ≤ c.axles) := by
  unfold pick at h; simp only at h; split at h
  · rename_i here
    simp only [Option.some.injEq] at h; subst h
    exact ⟨here, fun _ c _ k => k, fun k => absurd k (by omega)⟩
  · rename_i absent
    have other (c : Column) (hc : c ∈ columns) : c.axles ≠ axles := fun e => absent (e ▸ List.mem_map_of_mem hc)
    cases low : ((columns.map Column.axles).filter (· < axles)).max? with
    | some m =>
      rw [low] at h; simp only [Option.some_or, Option.some.injEq] at h; subst h
      have := List.max?_eq_some_iff.1 low
      simp only [List.mem_filter, decide_eq_true_eq] at this
      refine ⟨this.1.1, fun _ c hc k => ?_, fun k => absurd this.1.2 (by omega)⟩
      have := other c hc
      exact (List.max?_eq_some_iff.1 low).2 c.axles
        (by simp only [List.mem_filter, decide_eq_true_eq]; exact ⟨List.mem_map_of_mem hc, by omega⟩)
    | none =>
      rw [low] at h; simp only [Option.none_or] at h
      have none_lower (c : Column) (hc : c ∈ columns) : axles < c.axles := by
        have e := List.max?_eq_none_iff.1 low
        have := List.filter_eq_nil_iff.1 e c.axles (List.mem_map_of_mem hc)
        have := other c hc
        simp only [decide_eq_true_eq] at *; omega
      have least := List.min?_eq_some_iff.1 h
      simp only [List.mem_filter, decide_eq_true_eq] at least
      refine ⟨least.1.1, fun k => absurd least.1.2 (by omega), fun _ => ⟨none_lower, fun c hc => ?_⟩⟩
      exact least.2 c.axles ⟨List.mem_map_of_mem hc, none_lower c hc⟩

structure Quote where
  axles : Nat
  displacement : Nat
  loading : Nat
  emptyReturn : Nat
  deriving DecidableEq, Repr

def Quote.floor (q : Quote) : Nat := q.displacement + q.loading + q.emptyReturn

def longest : Int := 12000000

/-- `FreightFloor.Rate` and `FreightRate.Quote`. -/
def quote (columns : List Column) (axles distance back : Int) : Option Quote :=
  if axles < 2 ∨ 9 < axles then none
  else match pick columns axles.toNat with
    | none => none
    | some used => match columns.find? (·.axles == used) with
      | none => none
      | some c =>
        if distance ≤ 0 ∨ longest < distance ∨ back < 0 ∨ longest < back then none
        else some ⟨used, rounded (distance.toNat * c.ccd) 100000, c.cc, rounded (back.toNat * c.ccd * 92) 10000000⟩

/-- The empty return is 92% of the displacement of its own way, to half a centavo, and leaves the outbound
displacement and the loading as they were. A one-way trip pays none. -/
@[rule "B-BR-ROAD-06"]
theorem the_empty_return_is_92_percent_and_changes_nothing_else (columns : List Column) (axles distance back : Int)
    (q : Quote) (h : quote columns axles distance back = some q) :
    (∃ one, quote columns axles distance 0 = some one ∧ one.emptyReturn = 0 ∧ q.displacement = one.displacement ∧
      q.loading = one.loading ∧ q.floor = one.floor + q.emptyReturn) ∧
    ∃ c ∈ columns, c.axles = q.axles ∧
      2 * (back.toNat * c.ccd * 92) ≤ 2 * (10000000 * q.emptyReturn) + 10000000 ∧
      2 * (10000000 * q.emptyReturn) ≤ 2 * (back.toNat * c.ccd * 92) + 10000000 := by
  unfold quote at h ⊢
  split at h; · contradiction
  rename_i range
  rw [ite_eq_right range]
  cases p : pick columns axles.toNat with
  | none => simp [p] at h
  | some used =>
    simp only [p] at h ⊢
    cases f : columns.find? (·.axles == used) with
    | none => simp [f] at h
    | some c =>
      simp only [f] at h ⊢
      split at h; · contradiction
      rename_i bounds
      simp only [Option.some.injEq] at h; subst h
      have near := rounded_near (back.toNat * c.ccd * 92) 10000000 (by omega)
      have mine := List.find?_some f
      refine ⟨⟨⟨used, rounded (distance.toNat * c.ccd) 100000, c.cc, 0⟩, ?_, rfl, rfl, rfl, ?_⟩,
        c, List.mem_of_find?_eq_some f, by simpa using mine, near.1, near.2⟩
      · rw [ite_eq_right (by unfold longest at *; omega)]; simp [rounded]
      · simp only [Quote.floor]; omega

/-- A longer way never has a lower floor. -/
@[rule "B-BR-ROAD-06"]
theorem a_longer_way_never_costs_less (columns : List Column) (axles near far back : Int) (a b : Quote)
    (h : quote columns axles near back = some a) (k : quote columns axles far back = some b) (l : near ≤ far) :
    a.floor ≤ b.floor := by
  unfold quote at h k
  split at h; · contradiction
  rename_i range
  rw [ite_eq_right range] at k
  cases p : pick columns axles.toNat with
  | none => simp [p] at h
  | some used =>
    simp only [p] at h k
    cases f : columns.find? (·.axles == used) with
    | none => simp [f] at h
    | some c =>
      simp only [f] at h k
      split at h; · contradiction
      split at k; · contradiction
      simp only [Option.some.injEq] at h k; subst h; subst k
      have : near.toNat * c.ccd ≤ far.toNat * c.ccd := Nat.mul_le_mul_right _ (by omega)
      have := rounded_mono 100000 this
      simp only [Quote.floor]; omega

/-! ### Cases for the code -/

def optJson : Option Nat → Json
  | none => Json.null
  | some n => n

def trips : List Trip :=
  let base : Trip := { distance := 420000, city := 100, highway := 140, price := 6000 }
  [ base, { base with back := 434000 }, { base with share := 50 }, { base with share := 100 }, { base with share := 1 },
    { base with share := 33, distance := 1234567 }, { base with margin := 1 }, { base with margin := 100, share := 37 },
    { base with margin := 15, people := 3, tolls := some 4711, parking := 1, food := 2, lodging := 3, other := 5 },
    { base with tolls := some 0 }, { base with tolls := some 1, people := 2 }, { base with people := 100, food := 49 },
    { base with tank := some 30000 }, { base with tank := some 29999 }, { base with tank := some 30001 },
    { base with tank := some 10000 }, { base with tank := some 9999 }, { base with tank := some 1 },
    { base with city := 80, highway := 60, price := 950 },
    { distance := 1, city := 2000, highway := 2000, price := 1 },
    { distance := 1, city := 1, highway := 1, price := 100000, tank := some 1 },
    { distance := 20000000, back := 20000000, city := 1, highway := 1, price := 100000, margin := 100 },
    { distance := 999, back := 1, share := 50, city := 7, highway := 9, price := 6799, other := 100000000 },
    { distance := 15000, city := 91, highway := 137, price := 6199, share := 50, margin := 7, people := 7 } ]

def Trip.json (t : Trip) : Json := Json.mkObj
  [("distance", t.distance), ("back", t.back), ("share", t.share), ("city", t.city), ("highway", t.highway),
   ("price", t.price), ("margin", t.margin), ("tolls", optJson t.tolls), ("parking", t.parking), ("food", t.food),
   ("lodging", t.lodging), ("other", t.other), ("people", t.people), ("tank", optJson t.tank)]

def tripCases : Array Json :=
  (trips.map fun t => vector t.json (Json.mkObj
    [("energy", t.energy), ("energyCost", t.energyCost), ("total", t.total), ("perKm", t.perKm),
     ("perPerson", t.perPerson), ("stops", optJson t.stops)])).toArray

def energyCases : Array Json :=
  let one (distance tenths price : Int) := vector
    (Json.mkObj [("distance", distance), ("tenths", tenths), ("price", price)])
    (match serverEnergy distance tenths price with
      | none => Json.null
      | some (v, c) => Json.mkObj [("volume", v), ("cost", c)])
  let distances : List Int := [-1, 0, 1, 408000, 24000000, 24000001]
  let tenths : List Int := [0, 1, 3, 120, 1000, 1001]
  let prices : List Int := [0, 1, 6199, 100000, 100001]
  (distances.flatMap fun d => tenths.flatMap fun k => prices.map fun p => one d k p).toArray

def acts : List (List Column) :=
  [ [⟨5, 68284, 65756⟩, ⟨6, 75347, 67193⟩, ⟨9, 94114, 106706⟩], [⟨2, 38003, 44232⟩, ⟨3, 48105, 50001⟩],
    [⟨7, 1, 0⟩], [] ]

def quoteCases : Array Json :=
  (acts.flatMap fun act =>
    let one (axles distance back : Int) := vector
      (Json.mkObj [("columns", Json.arr (act.map fun c => Json.mkObj
          [("axles", c.axles), ("ccd", c.ccd), ("cc", c.cc)]).toArray),
        ("axles", axles), ("distance", distance), ("back", back)])
      (match quote act axles distance back with
        | none => Json.null
        | some q => Json.mkObj [("axles", q.axles), ("displacement", q.displacement), ("loading", q.loading),
            ("empty_return", q.emptyReturn), ("floor", q.floor)])
    ([1, 2, 3, 4, 5, 6, 7, 8, 9, 10].map fun (a : Int) => one a 408000 0) ++
    ([(0, 0), (-1, 0), (1, 0), (1, 1), (732, 795), (408000, 408000), (408000, 410000), (12000000, 12000000),
      (12000001, 0), (1000, 12000001), (1000, -1)].map fun (d, b) => one 5 d b)).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/trip-cost", ["B-BR-ROAD-05"], tripCases⟩,
    ⟨"vehicles/trip-energy", ["B-BR-ROAD-05"], energyCases⟩,
    ⟨"vehicles/freight-floor", ["B-BR-ROAD-06"], quoteCases⟩ ]

end Abastevo.VehiclesTrip

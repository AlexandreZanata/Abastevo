import Abastevo.Kernel.Contract

/-! Tolls: what a vehicle pays, what a list of tolls adds up to and which tolls a road goes through
(`docs/product/road-costs.md`, B-BR-ROAD-02 to -04). Money is centavos, distance is metres. -/

namespace Abastevo.VehiclesToll

open Lean

/-! ### The charge of one pass (B-BR-ROAD-04) -/

inductive Base | moto | car | axle
  deriving DecidableEq, Repr

/-- `trailer3` and `trailer4` are a car with a trailer; `truck n` has `n` axles. -/
inductive Class | motorcycle | car | trailer3 | trailer4 | truck (axles : Nat)
  deriving DecidableEq, Repr

namespace Class
def base : Class → Base
  | motorcycle => .moto
  | truck _ => .axle
  | _ => .car
/-- The multiplier in halves of the base. -/
def halves : Class → Nat
  | trailer3 => 3
  | trailer4 => 4
  | truck n => n * 2
  | _ => 2
def code : Class → String
  | motorcycle => "MOTORCYCLE" | car => "CAR" | trailer3 => "CAR_TRAILER_3_AXLES"
  | trailer4 => "CAR_TRAILER_4_AXLES" | truck n => s!"COMMERCIAL_{n}"
def all : List Class :=
  [motorcycle, car, trailer3, trailer4] ++ [2, 3, 4, 5, 6, 7, 8, 9].map truck
end Class

structure Prices where
  car : Option Nat := none
  moto : Option Nat := none
  axle : Option Nat := none
  deriving Repr

def Prices.of (p : Prices) : Base → Option Nat
  | .moto => p.moto
  | .car => p.car
  | .axle => p.axle

inductive Status | official | community | unconfirmed | unknown
  deriving DecidableEq, Repr

def Status.code : Status → String
  | official => "OFFICIAL" | community => "COMMUNITY" | unconfirmed => "UNCONFIRMED" | unknown => "UNKNOWN"

structure Toll where
  regular : Prices := {}
  weekend : Prices := {}
  status : Status
  byDistance : Bool := false
  deriving Repr

/-- The price that applies: the weekend one on a weekend when it was published, else the regular one. -/
def basePrice (c : Class) (t : Toll) (weekend : Bool) : Option Nat :=
  if weekend then (t.weekend.of c.base).or (t.regular.of c.base) else t.regular.of c.base

/-- `VehicleClass.Charge` and `TollChargeRule.charge`. -/
def charge (c : Class) (t : Toll) (weekend : Bool) : Option Nat :=
  (basePrice c t weekend).map fun price => (price * c.halves + 1) / 2

/-- A truck pays the axle price once for each axle, with no rounding. -/
@[rule "B-BR-ROAD-04"]
theorem a_truck_pays_each_axle_once (n price : Nat) (t : Toll) (w : Bool) (h : basePrice (.truck n) t w = some price) :
    charge (.truck n) t w = some (n * price) := by
  simp only [charge, h, Option.map_some, Class.halves, Option.some.injEq]
  have : price * (n * 2) = 2 * (n * price) := by rw [← Nat.mul_assoc, Nat.mul_comm, Nat.mul_comm price n]
  omega

/-- A trailer adds one half of the car price for each axle, and only a half centavo is ever rounded, upwards. -/
@[rule "B-BR-ROAD-04"]
theorem a_trailer_pays_half_a_car_more_for_each_axle (price : Nat) (t : Toll) (w : Bool)
    (h : t.regular.car = some price) (k : t.weekend.car = none) :
    charge .car t w = some price ∧ charge .trailer4 t w = some (2 * price) ∧
    ∃ three, charge .trailer3 t w = some three ∧ 2 * three = 3 * price + price % 2 := by
  have b (c : Class) (hc : c.base = .car) : basePrice c t w = some price := by
    cases w <;> simp [basePrice, hc, Prices.of, h, k]
  refine ⟨?_, ?_, (price * 3 + 1) / 2, ?_, by omega⟩
  · simp only [charge, b .car rfl, Option.map_some, Class.halves, Option.some.injEq]; omega
  · simp only [charge, b .trailer4 rfl, Option.map_some, Class.halves, Option.some.injEq]; omega
  · simp [charge, b .trailer3 rfl, Class.halves]

/-- Without the price of its own base the toll is unknown for the class, whatever the other vehicles pay. A published
zero is a price. -/
@[rule "B-BR-ROAD-04" "B-BR-ROAD-02"]
theorem a_missing_base_is_unknown_and_never_zero (c : Class) (t : Toll) (w : Bool) :
    (charge c t w = none ↔ t.regular.of c.base = none ∧ (w = true → t.weekend.of c.base = none)) ∧
    (basePrice c t w = some 0 → charge c t w = some 0) := by
  constructor
  · cases w <;> cases r : t.regular.of c.base <;> cases s : t.weekend.of c.base <;> simp [charge, basePrice, r, s]
  · intro h; simp [charge, h]

/-- A weekend price changes nothing on a weekday, and on a weekend it is the one that counts. -/
@[rule "B-BR-ROAD-02"]
theorem a_weekend_price_counts_on_the_weekend_only (c : Class) (t : Toll) (special : Nat)
    (h : t.weekend.of c.base = some special) :
    basePrice c t false = basePrice c { t with weekend := {} } false ∧ basePrice c t true = some special := by
  simp [basePrice, h]

/-! ### The total of a list (B-BR-ROAD-02) -/

structure Totals where
  amount : Nat := 0
  priced : Nat := 0
  unknown : Nat := 0
  unconfirmed : Nat := 0
  byDistance : Nat := 0
  deriving DecidableEq, Repr

def add (c : Class) (w : Bool) (totals : Totals) (t : Toll) : Totals :=
  if t.byDistance then { totals with byDistance := totals.byDistance + 1 }
  else match charge c t w with
    | none => { totals with unknown := totals.unknown + 1 }
    | some n => { totals with
        amount := totals.amount + n, priced := totals.priced + 1,
        unconfirmed := totals.unconfirmed + if t.status = .unconfirmed then 1 else 0 }

/-- `SumTolls` and `RouteTollSummary.of`. -/
def sum (c : Class) (w : Bool) (tolls : List Toll) : Totals := tolls.foldl (add c w) {}

/-- `TollTotals.Plus`. -/
def plus (a b : Totals) : Totals :=
  ⟨a.amount + b.amount, a.priced + b.priced, a.unknown + b.unknown, a.unconfirmed + b.unconfirmed,
    a.byDistance + b.byDistance⟩

theorem add_from (c : Class) (w : Bool) (t : Toll) (s : Totals) : add c w s t = plus s (add c w {} t) := by
  unfold add plus; split
  · simp
  · cases charge c t w <;> simp

theorem plus_assoc (a b c : Totals) : plus (plus a b) c = plus a (plus b c) := by simp [plus, Nat.add_assoc]

theorem sum_from (c : Class) (w : Bool) (tolls : List Toll) (s : Totals) :
    tolls.foldl (add c w) s = plus s (sum c w tolls) := by
  induction tolls generalizing s with
  | nil => simp [sum, plus]
  | cons t rest ih =>
    show rest.foldl (add c w) (add c w s t) = plus s (rest.foldl (add c w) (add c w {} t))
    rw [ih, ih (add c w {} t), add_from c w t s, plus_assoc]

theorem sum_cons (c : Class) (w : Bool) (t : Toll) (rest : List Toll) :
    sum c w (t :: rest) = plus (add c w {} t) (sum c w rest) := sum_from c w rest (add c w {} t)

/-- No toll is hidden: each one is priced, without a price or charged by distance, and nothing is counted twice. What
is not confirmed is part of what has a price. -/
@[rule "B-BR-ROAD-02"]
theorem every_toll_is_accounted_for_once (c : Class) (w : Bool) (tolls : List Toll) :
    (sum c w tolls).priced + (sum c w tolls).unknown + (sum c w tolls).byDistance = tolls.length ∧
    (sum c w tolls).unconfirmed ≤ (sum c w tolls).priced := by
  induction tolls with
  | nil => simp [sum]
  | cons t rest ih =>
    rw [sum_cons]
    have one : (add c w {} t).priced + (add c w {} t).unknown + (add c w {} t).byDistance = 1 ∧
        (add c w {} t).unconfirmed ≤ (add c w {} t).priced := by
      unfold add; split
      · simp
      · cases charge c t w <;> simp <;> split <;> simp
    simp only [plus, List.length_cons]
    omega

/-- A toll charged by distance and a toll without a price never change the amount: it is the amount of the others
alone, and the reader is told how many were left out. -/
@[rule "B-BR-ROAD-02"]
theorem the_amount_is_only_of_tolls_with_a_price (c : Class) (w : Bool) (tolls : List Toll) :
    (sum c w tolls).amount =
      ((tolls.filter fun t => !t.byDistance).filterMap fun t => charge c t w).sum := by
  induction tolls with
  | nil => simp [sum]
  | cons t rest ih =>
    rw [sum_cons]
    cases d : t.byDistance
    · cases p : charge c t w <;> simp [plus, add, d, p, ih]
    · simp [plus, add, d, ih]

/-- A round trip is two routes: its total is the one way plus the way back, and no charge appears or disappears. -/
@[rule "B-BR-ROAD-03"]
theorem a_round_trip_is_the_sum_of_its_two_ways (c : Class) (w : Bool) (out back : List Toll) :
    sum c w (out ++ back) = plus (sum c w out) (sum c w back) := by
  simp only [sum, List.foldl_append]
  exact sum_from c w back _

/-! ### The tolls of a road (B-BR-ROAD-03)

The road is straight and is driven from metre 0 on, so what is proved is the decision and not the geometry. -/

/-- One charging point: metres from the start, metres beside the road and the bearing in which it charges. -/
structure Point where
  along : Nat
  beside : Nat
  bearing : Option Nat
  deriving Repr

/-- The smaller angle between two bearings. -/
def angle (a b : Nat) : Nat := min ((a + 360 - b % 360) % 360) (360 - (a + 360 - b % 360) % 360)

def charges (heading : Nat) (p : Point) : Bool :=
  decide (p.beside ≤ 60) && match p.bearing with
    | none => true
    | some b => decide (angle heading b ≤ 60)

/-- Starts of the passes among the hits of one toll, in travel order. -/
def passesFrom (last : Option Nat) : List Nat → List Nat
  | [] => []
  | hit :: rest =>
    match last with
    | some before => if 3000 < hit - before then hit :: passesFrom (some hit) rest else passesFrom (some hit) rest
    | none => hit :: passesFrom (some hit) rest

/-- `TollRouteMatcher.match` for one toll whose points come in travel order. -/
def passes (heading : Nat) (points : List Point) : List Nat :=
  passesFrom none ((points.filter (charges heading)).map Point.along)

/-- A charge of one direction is never made on the way back: no bearing matches a road and its reverse. -/
@[rule "B-BR-ROAD-03" "B-BR-ROAD-01"]
theorem a_one_way_charge_is_not_doubled_by_the_return (p : Point) (heading bearing : Nat) (h : heading < 360)
    (b : p.bearing = some bearing) (there : charges heading p = true) :
    charges ((heading + 180) % 360) p = false := by
  simp only [charges, b, angle, Bool.and_eq_true, decide_eq_true_eq, Bool.and_eq_false_iff, decide_eq_false_iff_not]
    at there ⊢
  right
  have near := of_decide_eq_true there.2
  apply decide_eq_false
  omega

/-- A point without a bearing charges both directions. -/
@[rule "B-BR-ROAD-03"]
theorem a_point_without_bearing_charges_both_ways (p : Point) (a b : Nat) (h : p.bearing = none) :
    charges a p = charges b p := by simp [charges, h]

theorem passesFrom_length (hits : List Nat) (last : Option Nat) : (passesFrom last hits).length ≤ hits.length := by
  induction hits generalizing last with
  | nil => simp [passesFrom]
  | cons hit rest ih =>
    have := ih (some hit)
    unfold passesFrom; repeat' split
    all_goals simp only [List.length_cons]; omega

/-- Booths of one toll at most 3 km apart are one pass, however many there are. -/
@[rule "B-BR-ROAD-03"]
theorem near_booths_of_a_toll_are_one_pass (first : Nat) (rest : List Nat)
    (h : ∀ i x y : Nat, (first :: rest)[i]? = some x → rest[i]? = some y → y - x ≤ 3000) :
    passesFrom none (first :: rest) = [first] := by
  have quiet : ∀ (rest : List Nat) (first : Nat),
      (∀ i x y : Nat, (first :: rest)[i]? = some x → rest[i]? = some y → y - x ≤ 3000) →
        passesFrom (some first) rest = [] := by
    intro rest
    induction rest with
    | nil => intros; rfl
    | cons next more ih =>
      intro first h
      have near := h 0 first next (by simp) (by simp)
      have after := ih next fun i x y hx hy => h (i + 1) x y (by simpa using hx) (by simpa using hy)
      have : ¬ 3000 < next - first := by omega
      simp [passesFrom, this, after]
  simp [passesFrom, quiet rest first h]

/-- A toll that the road does not pass within 60 m, or only against its bearing, is not on the road at all. -/
@[rule "B-BR-ROAD-03"]
theorem no_charge_without_a_point_on_the_road (heading : Nat) (points : List Point) :
    passes heading points ≠ [] ↔ ∃ p ∈ points, charges heading p = true := by
  have some_hit : ∀ hits : List Nat, passesFrom none hits ≠ [] ↔ hits ≠ [] := by
    intro hits; cases hits <;> simp [passesFrom]
  rw [passes, some_hit]
  simp [List.filter_eq_nil_iff]

/-! ### Cases for the code -/

def optJson : Option Nat → Json
  | none => Json.null
  | some n => n

def Toll.json (t : Toll) : Json := Json.mkObj
  [("car", optJson t.regular.car), ("moto", optJson t.regular.moto), ("axle", optJson t.regular.axle),
   ("car_weekend", optJson t.weekend.car), ("moto_weekend", optJson t.weekend.moto),
   ("axle_weekend", optJson t.weekend.axle), ("price_status", t.status.code), ("by_distance", t.byDistance)]

def tolls : List Toll :=
  [ { regular := ⟨some 1045, some 0, some 1100⟩, weekend := ⟨some 1501, none, none⟩, status := .official },
    { regular := ⟨some 0, some 1, some 1⟩, status := .community },
    { regular := ⟨some 1, some 3, none⟩, weekend := ⟨none, some 5, some 7⟩, status := .unconfirmed },
    { regular := ⟨none, some 20, some 40⟩, status := .official },
    { status := .unknown } ]

def chargeCases : Array Json :=
  (Class.all.flatMap fun c => tolls.flatMap fun t => [false, true].map fun (w : Bool) =>
    vector (Json.mkObj [("class", c.code), ("toll", t.json), ("weekend", w)]) (optJson (charge c t w))).toArray

def Totals.json (t : Totals) : Json := Json.mkObj
  [("amount", t.amount), ("priced", t.priced), ("unknown", t.unknown), ("unconfirmed", t.unconfirmed),
   ("bydistance", t.byDistance)]

def lists : List (List Toll) :=
  let far : Toll := { status := .unknown, byDistance := true }
  let farPriced : Toll := { regular := ⟨some 900, some 450, some 900⟩, status := .official, byDistance := true }
  [[], tolls, [far, farPriced], tolls ++ [far, farPriced] ++ tolls] ++ tolls.map (fun t => [t, farPriced, t])

def totalCases : Array Json :=
  ([Class.motorcycle, .car, .trailer3, .truck 2, .truck 9].flatMap fun c => lists.flatMap fun l =>
    [false, true].map fun (w : Bool) =>
    vector (Json.mkObj [("class", c.code), ("tolls", Json.arr (l.map Toll.json).toArray), ("weekend", w)])
      (sum c w l).json).toArray

def roads : List (List Point) :=
  let bearings := [none, some 0, some 59, some 60, some 61, some 119, some 120, some 121, some 180, some 239, some 240,
    some 241, some 299, some 300, some 301, some 359]
  bearings.map (fun b => [⟨5000, 5, b⟩]) ++
  [ [⟨5000, 0, none⟩], [⟨5000, 59, none⟩], [⟨5000, 61, none⟩], [⟨5000, 59, some 10⟩, ⟨5200, 61, some 190⟩], [],
    [⟨5000, 5, none⟩, ⟨7990, 5, none⟩], [⟨5000, 5, none⟩, ⟨8010, 5, none⟩],
    [⟨5000, 5, none⟩, ⟨7500, 5, none⟩, ⟨10000, 5, none⟩], [⟨5000, 5, some 0⟩, ⟨7500, 5, some 90⟩, ⟨10000, 5, some 0⟩],
    [⟨5000, 5, some 0⟩, ⟨5030, 20, some 180⟩, ⟨12000, 5, some 0⟩, ⟨12020, 5, some 180⟩] ]

/-- The same road driven the other way, from metre 20000 back to 0. -/
def back (points : List Point) : List Nat :=
  passesFrom none ((points.filter (charges 180)).map fun p => 20000 - p.along).reverse

def passCases : Array Json :=
  (roads.map fun points =>
    vector (Json.mkObj [("points", Json.arr (points.map fun p => Json.mkObj
        [("along", p.along), ("beside", p.beside), ("bearing", optJson p.bearing)]).toArray)])
      (Json.mkObj [("north", (passes 0 points).length),
        ("south", (back points).length)])).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/toll-charge", ["B-BR-ROAD-04", "B-BR-ROAD-02"], chargeCases⟩,
    ⟨"vehicles/toll-totals", ["B-BR-ROAD-02", "B-BR-ROAD-03"], totalCases⟩,
    ⟨"vehicles/toll-passes", ["B-BR-ROAD-03", "B-BR-ROAD-01"], passCases⟩ ]

end Abastevo.VehiclesToll

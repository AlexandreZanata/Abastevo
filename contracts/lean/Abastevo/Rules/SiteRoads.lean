import Abastevo.Rules.VehiclesToll
import Abastevo.Rules.VehiclesTrip

/-! The pages of road costs (B-BR-LH12 of `docs/product/landing/content.md`): how a price of the toll list reads, the
sum of a trip, the freight floor of a typed distance and the rate of a motor oil. -/

namespace Abastevo.SiteRoads

open Lean (Json toJson)
open Abastevo.VehiclesToll (Class Toll Status charge sum)
open Abastevo.VehiclesTrip (Column Quote pick quote rounded)

/-! ### A price of the list -/

inductive Cell | apart | unpublished | free | money (cents : Nat)
  deriving DecidableEq, Repr

def cell : Option Nat → Cell
  | none => .unpublished
  | some 0 => .free
  | some n => .money n

def group : List Char → List Char
  | a :: b :: c :: d :: t => a :: b :: c :: '.' :: group (d :: t)
  | s => s

/-- What the visitor reads; the two words are "Não publicado" and "Não paga". -/
def Cell.text : Cell → String
  | apart => "—" | unpublished => "none" | free => "free"
  | money n => "R$ " ++ String.ofList (group (Nat.toDigits 10 (n / 100)).reverse).reverse ++ "," ++
      String.ofList [(n / 10 % 10).digitChar, (n % 10).digitChar]

structure Row where
  car : Option Nat
  moto : Option Nat
  axle : Option Nat
  status : Status
  byDistance : Bool := false
  deriving Repr

/-- `tollCells`: the three prices and who published them. -/
def cells (r : Row) : List Cell × String :=
  if r.byDistance then ([.apart, .apart, .apart], "BY_DISTANCE")
  else ([cell r.car, cell r.moto, cell r.axle], r.status.code)

/-- Free is a published zero and nothing else, and a value that nobody published is never read as zero nor
as a price. -/
@[rule "B-BR-LH12-02"]
theorem zero_and_unknown_never_read_alike (v : Option Nat) :
    ((cell v).text = Cell.free.text ↔ v = some 0) ∧ ((cell v).text = Cell.unpublished.text ↔ v = none) ∧
      (cell v).text ≠ Cell.apart.text := by
  match v with
  | none => decide
  | some 0 => decide
  | some (n + 1) =>
    have first (s : String) (h : s.toList.head? ≠ some 'R') : (Cell.money (n + 1)).text ≠ s := fun e => by
      rw [← e] at h; exact h (by simp [Cell.text, String.toList_append])
    exact ⟨⟨fun e => absurd e (first _ (by decide)), nofun⟩, ⟨fun e => absurd e (first _ (by decide)), nofun⟩,
      first _ (by decide)⟩

/-- A charge by distance shows no price at all, even when the base has one, and only it is marked so. Any other row says
who published it. -/
@[rule "B-BR-LH12-02"]
theorem a_charge_by_distance_stays_apart (r : Row) :
    (r.byDistance = true → (cells r).1 = [.apart, .apart, .apart]) ∧
        ((cells r).2 = "BY_DISTANCE" ↔ r.byDistance = true) ∧
    (r.byDistance = false → .apart ∉ (cells r).1 ∧ (cells r).2 = r.status.code) := by
  have own (v : Option Nat) : cell v ≠ .apart := by match v with | none | some 0 | some (n + 1) => simp [cell]
  cases d : r.byDistance <;> simp only [cells, d]
  · refine ⟨nofun, ⟨fun e => ?_, nofun⟩, fun _ => ⟨by simp [(own _).symm], rfl⟩⟩
    cases s : r.status <;> simp [s, Status.code] at e
  · simp

/-! ### The tolls of a trip -/

/-- `summarizeTolls`: the total of a weekday and the one of a weekend. -/
structure Summary where
  total : Nat
  weekend : Nat
  priced : Nat
  unknown : Nat
  unconfirmed : Nat
  byDistance : Nat
  deriving DecidableEq, Repr

/-- The charge of a weekend of a toll that has one on a weekday. -/
def weekendOf (c : Class) (t : Toll) : Option Nat := (charge c t false).map fun day => (charge c t true).getD day

def summary (c : Class) (tolls : List Toll) : Summary :=
  let day := sum c false tolls
  ⟨day.amount, ((tolls.filter fun t => !t.byDistance).filterMap (weekendOf c)).sum, day.priced, day.unknown,
    day.unconfirmed, day.byDistance⟩

/-- No toll of the way is hidden: each one has a price in the total, or is counted as unknown or as charged by distance,
and the total is exactly the prices of the first ones. -/
@[rule "B-BR-LH12-03" "B-BR-LH12-02"]
theorem a_trip_hides_no_toll (c : Class) (tolls : List Toll) :
    let s := summary c tolls
    s.priced + s.unknown + s.byDistance = tolls.length ∧ s.unconfirmed ≤ s.priced ∧
      s.total = ((tolls.filter fun t => !t.byDistance).filterMap fun t => charge c t false).sum :=
  ⟨(VehiclesToll.every_toll_is_accounted_for_once c false tolls).1,
    (VehiclesToll.every_toll_is_accounted_for_once c false tolls).2,
    VehiclesToll.the_amount_is_only_of_tolls_with_a_price c false tolls⟩

/-- The total of the weekend is of the same tolls as the one of a weekday, so the two can be compared, and it is the one
of the service whenever no toll has a price only for the weekend. -/
@[rule "B-BR-LH12-02"]
theorem the_weekend_total_is_of_the_same_tolls (c : Class) (tolls : List Toll) :
    (∀ t, (weekendOf c t).isSome = (charge c t false).isSome) ∧
    ((∀ t ∈ tolls, charge c t false = none → charge c t true = none) →
      (summary c tolls).weekend = (sum c true tolls).amount) := by
  constructor
  · intro t; simp [weekendOf]
  · intro h
    rw [VehiclesToll.the_amount_is_only_of_tolls_with_a_price]
    have same (t : Toll) (h : charge c t false = none → charge c t true = none) : weekendOf c t = charge c t true := by
      unfold weekendOf
      cases d : charge c t false with
      | none => rw [h d]; rfl
      | some day =>
        have : (charge c t true).isSome := by
          simp only [charge, VehiclesToll.basePrice, Bool.false_eq_true, ite_false, ite_true,
              Option.map_eq_some_iff] at d ⊢
          obtain ⟨p, e, _⟩ := d
          cases k : t.weekend.of c.base <;> simp [e]
        obtain ⟨w, e⟩ := Option.isSome_iff_exists.1 this
        simp [e]
    show ((tolls.filter fun t => !t.byDistance).filterMap (weekendOf c)).sum = _
    have h : ∀ t ∈ tolls.filter (fun t => !t.byDistance), weekendOf c t = charge c t true :=
      fun t m => same t (h t (List.mem_filter.1 m).1)
    generalize tolls.filter (fun t => !t.byDistance) = l at h ⊢
    induction l with
    | nil => rfl
    | cons t rest ih =>
      rw [List.filterMap_cons, List.filterMap_cons, h t (.head _)]
      have ih := ih fun t m => h t (.tail _ m)
      cases charge c t true with
      | none => exact ih
      | some n => simp only [List.sum_cons, ih]

/-! ### The freight floor of a typed distance -/

/-- The table of the act. -/
def table (combination highPerformance : Bool) : String :=
  match combination, highPerformance with
  | true, true => "C" | true, false => "A" | false, true => "D" | false, false => "B"

/-- `freightFloor`, in metres. -/
def typed (columns : List Column) (axles metres : Nat) (back : Bool) : Option Quote :=
  match pick columns axles with
  | none => none
  | some used => match columns.find? (·.axles == used) with
    | none => none
    | some c =>
      let m := max 1 metres
      some ⟨used, rounded (m * c.ccd) 100000, c.cc, if back then rounded (m * c.ccd * 92) 10000000 else 0⟩

/-- A typed distance works alone: the browser gives the floor that the service gives for the same distance, and the same
silence when the act has no column. -/
@[rule "B-BR-LH12-03"]
theorem a_typed_distance_gives_the_floor_of_the_service (columns : List Column) (axles metres : Nat) (back : Bool)
    (a : 2 ≤ axles ∧ axles ≤ 9) (m : 0 < metres ∧ metres ≤ 12000000) :
    typed columns axles metres back = quote columns axles metres (if back then metres else 0) := by
  have least : max 1 metres = metres := by omega
  unfold typed quote
  rw [ite_eq_right (by omega), Int.toNat_natCast]
  cases pick columns axles with
  | none => rfl
  | some used =>
    simp only
    cases columns.find? (·.axles == used) with
    | none => rfl
    | some c =>
      have far : VehiclesTrip.longest = 12000000 := rfl
      simp only [least, Int.toNat_natCast]
      cases back
      · simp only [Bool.false_eq_true, ite_false]
        rw [ite_eq_right (by rw [far]; omega)]; simp [rounded]
      · simp only [ite_true, Int.toNat_natCast]
        rw [ite_eq_right (by rw [far]; omega)]

/-! ### The rate of a motor oil -/

/-- `oilCells`: tenths of one percent. -/
def rate (samples bad : Nat) : Option Nat := if 5 ≤ samples then some ((2000 * bad + samples) / (2 * samples)) else none

/-- With fewer than five samples there is no rate, whatever the result was. From five on it is the part of the samples
that failed, to half a tenth of one percent, and never more than all of them. -/
@[rule "B-BR-LH12-04"]
theorem a_rate_needs_five_samples (samples bad : Nat) :
    (samples < 5 → rate samples bad = none) ∧ (5 ≤ samples → ∃ r, rate samples bad = some r ∧
      2 * (r * samples) ≤ 2000 * bad + samples ∧ 2000 * bad < 2 * (r * samples) + samples ∧
          (bad ≤ samples → r ≤ 1000)) := by
  unfold rate
  refine ⟨fun h => ite_eq_right (by omega), fun h => ⟨_, ite_eq_left h, ?_⟩⟩
  generalize hr : (2000 * bad + samples) / (2 * samples) = r
  have low : r * (2 * samples) ≤ 2000 * bad + samples := hr ▸ Nat.div_mul_le_self _ _
  have high : 2000 * bad + samples < (r + 1) * (2 * samples) := by
    have := Nat.lt_mul_div_succ (2000 * bad + samples) (show 0 < 2 * samples by omega)
    rwa [hr, Nat.mul_comm (2 * samples)] at this
  have e : r * (2 * samples) = 2 * (r * samples) := Nat.mul_left_comm _ _ _
  rw [Nat.add_mul, Nat.one_mul, e] at high
  rw [e] at low
  refine ⟨by omega, by omega, fun k => ?_⟩
  refine Decidable.byContradiction fun big => ?_
  have : 1001 * samples ≤ r * samples := Nat.mul_le_mul_right _ (by omega)
  omega

/-! ### Cases for the code -/

def rowCases : Array Json :=
  let one (r : Row) : Json := vector (Json.mkObj [("car", toJson r.car), ("moto", toJson r.moto),
      ("axle", toJson r.axle),
      ("status", r.status.code), ("byDistance", r.byDistance)])
    (toJson ((cells r).1.map Cell.text ++ [(cells r).2]))
  let values : List (Option Nat) := [none, some 0, some 1, some 99, some 100, some 1840, some 99999, some 100000,
    some 123456789]
  ((values.map fun v => one ⟨v, some 0, none, .official, false⟩) ++
      (values.map fun v => one ⟨none, v, v, .community, false⟩) ++
    ([Status.official, .community, .unconfirmed, .unknown].flatMap fun s =>
      [one ⟨some 500, none, some 0, s, true⟩, one ⟨none, none, none, s, false⟩])).toArray

def tollSumCases : Array Json :=
  let toll (car : Option Nat) (status : Status := .official) (weekend : Option Nat := none) (byDistance : Bool := false)
      (axle : Option Nat := some 900) (moto : Option Nat := some 215) : Toll :=
    { regular := ⟨car, moto, axle⟩, weekend := ⟨weekend, none, none⟩, status, byDistance }
  let lists : List (List Toll) := [[], [toll (some 1000)], [toll (some 0)], [toll none],
      [toll (some 700) (byDistance := true)],
    [toll (some 1000) (weekend := some 1200), toll (some 0), toll none, toll (some 430) .unconfirmed,
        toll (some 7) (byDistance := true)],
    [toll (some 435) .community (some 0), toll (some 435) .unconfirmed (some 437)], [toll none .unknown (some 500)],
    [toll (some 100) (axle := none) (moto := none), toll none (axle := some 0) (moto := some 0)]]
  let prices (p : VehiclesToll.Prices) : Json :=
      Json.mkObj [("car", toJson p.car), ("moto", toJson p.moto), ("axle", toJson p.axle)]
  (lists.flatMap fun l => ([.motorcycle, .car, .trailer3, .trailer4, .truck 2, .truck 9] : List Class).map fun c =>
    let s := summary c l
    vector (Json.mkObj [("vehicle", c.code),
        ("tolls", Json.arr (l.map fun t => Json.mkObj [("regular", prices t.regular),
        ("weekend", prices t.weekend), ("status", t.status.code), ("byDistance", t.byDistance)]).toArray)])
      (Json.mkObj [("total", s.total), ("weekend", s.weekend), ("priced", s.priced), ("unknown", s.unknown),
        ("unconfirmed", s.unconfirmed), ("byDistance", s.byDistance)])).toArray

def freightCases : Array Json :=
  let acts : List (List Column) := [[⟨5, 68284, 65756⟩, ⟨6, 75347, 67193⟩, ⟨9, 94114, 106706⟩],
    [⟨2, 38003, 44232⟩, ⟨3, 48105, 50001⟩], [⟨7, 1, 0⟩], []]
  let one (act : List Column) (combination high : Bool) (axles metres : Nat) (back : Bool) : Json :=
    vector (Json.mkObj [("columns", Json.arr (act.map fun c => Json.mkObj
          [("axles", c.axles), ("ccd", c.ccd), ("cc", c.cc)]).toArray), ("combination", combination),
              ("highPerformance", high),
        ("axles", axles), ("metres", metres), ("back", back)])
      (match typed act axles metres back with
        | none => Json.null
        | some q => Json.mkObj [("table", table combination high), ("axles", q.axles), ("displacement", q.displacement),
            ("loading", q.loading), ("emptyReturn", q.emptyReturn), ("floor", q.floor)])
  (acts.flatMap fun act => ([2, 3, 4, 5, 6, 7, 8, 9].map fun a => one act true false a 408000 (a % 2 = 0)) ++
    [one act false false 5 120500 false, one act false true 5 0 true, one act true true 5 1 true,
      one act true true 5 732 true, one act true true 5 12000000 true]).toArray

def oilCases : Array Json :=
  let pairs : List (Nat × Nat) := [(0, 0), (1, 0), (1, 1), (4, 0), (4, 4), (5, 0), (5, 1), (5, 5), (6, 1), (7, 2),
      (20, 1),
    (300, 7), (1000, 1), (3000, 1), (999, 998)]
  (pairs.map fun (n, bad) => vector (Json.mkObj [("samples", n), ("nonconforming", bad)]) (toJson (rate n bad))).toArray

def vectors : List Vectors :=
  [ ⟨"site/toll-row", ["B-BR-LH12-02"], rowCases⟩,
    ⟨"site/toll-sum", ["B-BR-LH12-02", "B-BR-LH12-03"], tollSumCases⟩,
    ⟨"site/typed-freight", ["B-BR-LH12-03"], freightCases⟩,
    ⟨"site/oil-rate", ["B-BR-LH12-04"], oilCases⟩ ]

end Abastevo.SiteRoads

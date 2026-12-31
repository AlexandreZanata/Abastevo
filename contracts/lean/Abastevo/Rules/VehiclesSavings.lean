import Abastevo.Kernel.Contract

/-! What another station saves (`docs/product/official-prices.md`, B-BR-HOME-SAVINGS-01 to -03). Money is centavos;
what a person types has up to three decimals and is written in thousandths. -/

namespace Abastevo.VehiclesSavings

open Lean

def halfUp (n d : Nat) : Nat := (2 * n + d) / (2 * d)

theorem halfUp_mono {a b : Nat} (d : Nat) (h : a ≤ b) : halfUp a d ≤ halfUp b d := Nat.div_le_div_right (by omega)

/-! ### The difference of the city (B-BR-HOME-SAVINGS-01) -/

inductive Fuel | gasoline | ethanol | dieselS10 | dieselS500 | cng | lpg
  deriving DecidableEq, Repr

/-- The survey of one fuel in the city and week on the screen. -/
structure Survey where
  fuel : Fuel
  stations : Option Nat := some 5
  lowest : Option Nat
  average : Option Nat
  deriving Repr

/-- Fifty litres at the average less fifty litres at the lowest price. -/
def Survey.saving (s : Survey) : Option Nat :=
  if s.stations.getD 0 < 5 then none
  else match s.lowest, s.average with
    | some l, some a => if l = 0 ∨ a ≤ l then none else some ((a - l) * 50)
    | _, _ => none

def leading : List Fuel := [.gasoline, .ethanol, .dieselS10, .dieselS500]

/-- `CitySavingsRule.saving`. -/
def citySaving (surveys : List Survey) : Option (Fuel × Nat) :=
  leading.findSome? fun f => (surveys.find? (·.fuel == f)).bind fun s => s.saving.map fun v => (f, v)

/-- A difference is shown only for a liquid fuel of that city with five stations or more, a positive lowest price and
an average above it; and it is exactly 50 litres of it. -/
@[rule "B-BR-HOME-SAVINGS-01"]
theorem a_city_difference_has_five_stations_and_a_lower_price (surveys : List Survey) (f : Fuel) (v : Nat)
    (h : citySaving surveys = some (f, v)) :
    f ≠ .cng ∧ f ≠ .lpg ∧ ∃ s ∈ surveys, s.fuel = f ∧ 5 ≤ s.stations.getD 0 ∧
      ∃ l a, s.lowest = some l ∧ s.average = some a ∧ 0 < l ∧ l < a ∧ v = 50 * (a - l) := by
  unfold citySaving at h
  obtain ⟨g, hg, e⟩ := List.exists_of_findSome?_eq_some h
  simp only [Option.bind_eq_some_iff, Option.map_eq_some_iff] at e
  obtain ⟨s, found, w, saved, same⟩ := e
  simp only [Prod.mk.injEq] at same; obtain ⟨rfl, rfl⟩ := same
  have fuel : s.fuel = g := by simpa using List.find?_some found
  refine ⟨?_, ?_, s, List.mem_of_find?_eq_some found, fuel, ?_⟩
  · intro e; subst e; simp [leading] at hg
  · intro e; subst e; simp [leading] at hg
  · unfold Survey.saving at saved; split at saved; · contradiction
    refine ⟨by omega, ?_⟩
    cases hl : s.lowest <;> cases ha : s.average <;> simp only [hl, ha] at saved <;> try contradiction
    rename_i l a
    split at saved; · contradiction
    simp only [Option.some.injEq] at saved
    exact ⟨l, a, rfl, rfl, by omega, by omega, by omega⟩

/-- Gasoline is the first choice: another fuel stands in only when gasoline has no usable sample. -/
@[rule "B-BR-HOME-SAVINGS-01"]
theorem gasoline_comes_first (surveys : List Survey) (s : Survey) (v : Nat)
    (h : surveys.find? (·.fuel == .gasoline) = some s) (k : s.saving = some v) :
    citySaving surveys = some (.gasoline, v) := by simp [citySaving, leading, h, k]

/-- `CitySavingsRule.ethanolParity`: tenths of a percent, and where they are against the 70% reference. -/
def parity (surveys : List Survey) : Option (Nat × String) :=
  let sampled (f : Fuel) := (surveys.find? (·.fuel == f)).bind fun s =>
    if s.stations.getD 0 < 5 then none else s.average.filter fun a => decide (0 < a)
  match sampled .ethanol, sampled .gasoline with
  | some e, some g =>
    let r := halfUp (e * 1000) g
    some (r, if r < 700 then "BELOW" else if 700 < r then "ABOVE" else "EVEN")
  | _, _ => none

/-! ### A detour (B-BR-HOME-SAVINGS-02) -/

structure Detour where
  near : Nat
  other : Nat
  litres : Nat
  kmPerLitre : Nat
  extra : Nat
  deriving Repr

structure Outcome where
  gross : Int
  fuel : Int
  net : Int
  deriving DecidableEq, Repr

/-- A fill in centavos: thousandths of a real times thousandths of a litre. -/
def fill (price litres : Nat) : Nat := halfUp (price * litres) 10000

/-- `DetourSavings.compare`. -/
def Detour.compare (d : Detour) : Option Outcome :=
  if d.near = 0 ∨ d.other = 0 ∨ d.litres = 0 ∨ d.kmPerLitre = 0 then none
  else
    let gross : Int := (fill d.near d.litres : Int) - fill d.other d.litres
    let fuel : Int := halfUp (d.other * d.extra) (10 * d.kmPerLitre)
    some ⟨gross, fuel, gross - fuel⟩

/-- A station that is not cheaper is never a saving, and the road to any station only makes it worse. -/
@[rule "B-BR-HOME-SAVINGS-02"]
theorem a_dearer_station_never_saves (d : Detour) (o : Outcome) (h : d.compare = some o) :
    0 ≤ o.fuel ∧ o.net ≤ o.gross ∧ (d.near ≤ d.other → o.net ≤ 0) := by
  unfold Detour.compare at h; split at h; · contradiction
  simp only [Option.some.injEq] at h; subst h
  refine ⟨by simp, by simp; omega, fun dear => ?_⟩
  have : fill d.near d.litres ≤ fill d.other d.litres := halfUp_mono _ (Nat.mul_le_mul_right _ dear)
  simp only; omega

/-- More extra road never gives a better answer. -/
@[rule "B-BR-HOME-SAVINGS-02"]
theorem more_road_never_saves_more (d : Detour) (more : Nat) (a b : Outcome) (l : d.extra ≤ more)
    (h : d.compare = some a) (k : ({ d with extra := more } : Detour).compare = some b) :
    b.net ≤ a.net ∧ b.gross = a.gross := by
  unfold Detour.compare at h k
  split at h; · contradiction
  rename_i bounds
  simp only at k; rw [ite_eq_right bounds] at k
  simp only [Option.some.injEq] at h k; subst h; subst k
  have : halfUp (d.other * d.extra) (10 * d.kmPerLitre) ≤ halfUp (d.other * more) (10 * d.kmPerLitre) :=
    halfUp_mono _ (Nat.mul_le_mul_left _ l)
  refine ⟨?_, rfl⟩
  simp only; omega

/-! ### A person's own discounts (B-BR-HOME-SAVINGS-03) -/

structure Quote where
  id : String
  brand : Option String := none
  cents : Nat
  /-- The day of the survey; a quote without one can be read but never wins. -/
  day : Option Nat := some 10
  deriving DecidableEq, Repr

structure Offer where
  target : String
  byBrand : Bool := false
  fuel : String := "GASOLINE_REGULAR"
  payment : String := "PIX"
  lastDay : Nat := 10
  amount : Nat
  percent : Bool := false
  deriving Repr

def plain (s : String) : String := s.trimAscii.toString.toLower

/-- The two labels of ANP for sellers without a brand, with any capitals and any number of spaces. -/
def independent (label : String) : Bool :=
  let words := ((plain label).splitOn " ").filter (· != "")
  words == ["branca"] || words == ["bandeira", "branca"]

def Quote.brandName (q : Quote) : Option String := (q.brand.filter fun b => plain b != "" && !independent b).map plain

def Offer.matches (o : Offer) (q : Quote) : Bool :=
  plain o.target != "" && if o.byBrand then q.brandName == some (plain o.target) else o.target == q.id

/-- `PersonalDiscount.applyTo`. -/
def Offer.applyTo (o : Offer) (q : Quote) : Option Nat :=
  if !o.matches q ∨ o.amount = 0 ∨ q.cents = 0 ∨ 99999999 < q.cents then none
  else if o.percent = true ∧ 10000 ≤ o.amount then none
  else (some (if o.percent then (q.cents * (10000 - o.amount) + 5000) / 10000 else q.cents - o.amount)).filter
    fun p => decide (1 ≤ p ∧ p < q.cents)

def Offer.counts (o : Offer) (fuel payment : String) (today : Nat) : Bool :=
  o.fuel == fuel && o.payment == payment && decide (today ≤ o.lastDay)

/-- The best single offer: they are never added up. -/
def personal (offers : List Offer) (fuel payment : String) (today : Nat) (q : Quote) : Option Nat :=
  ((offers.filter (·.counts fuel payment today)).filterMap (·.applyTo q)).min?

/-- A personal price is a real one: positive, below the posted price and made by one offer of the person that is for
this station or its brand, this fuel and this payment and that has not expired. -/
@[rule "B-BR-HOME-SAVINGS-03"]
theorem a_personal_price_comes_from_one_valid_offer (offers : List Offer) (fuel payment : String) (today : Nat)
    (q : Quote) (p : Nat) (h : personal offers fuel payment today q = some p) :
    1 ≤ p ∧ p < q.cents ∧ ∃ o ∈ offers, o.fuel = fuel ∧ o.payment = payment ∧ today ≤ o.lastDay ∧
      o.matches q = true ∧ o.applyTo q = some p := by
  have m := List.min?_mem h
  obtain ⟨o, ho, e⟩ := List.mem_filterMap.1 m
  obtain ⟨inside, counts⟩ := List.mem_filter.1 ho
  simp only [Offer.counts, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at counts
  have whole := e
  unfold Offer.applyTo at e
  split at e; · contradiction
  rename_i ok
  split at e; · contradiction
  simp only [Option.filter_eq_some_iff, decide_eq_true_eq] at e
  simp only [not_or, Bool.not_eq_true'] at ok
  exact ⟨e.2.1, e.2.2, o, inside, counts.1.1, counts.1.2, counts.2, by simpa using ok.1, whole⟩

/-- An offer of a brand never applies to an independent station, whatever way the label of ANP is written. -/
@[rule "B-BR-HOME-SAVINGS-03"]
theorem a_brand_offer_never_reaches_an_independent_station (o : Offer) (q : Quote) (label : String)
    (h : o.byBrand = true) (k : q.brand = some label) (l : independent label = true) : o.applyTo q = none := by
  have none_ : q.brandName = none := by simp [Quote.brandName, k, l]
  have : o.matches q = false := by simp [Offer.matches, h, none_]
  simp [Offer.applyTo, this]

structure Row where
  quote : Quote
  personal : Option Nat
  net : Option Int
  deriving DecidableEq, Repr

/-- One line of the list: the net saving exists only with a typed distance and a dated survey. -/
def row (offers : List Offer) (fuel payment : String) (today near litres km : Nat) (extra : String → Option Nat)
    (q : Quote) : Row :=
  let mine := personal offers fuel payment today q
  let net := match extra q.id, q.day with
    | some e, some d => if d ≤ today then
        (Detour.compare ⟨near, 10 * mine.getD q.cents, litres, km, e⟩).map (·.net) else none
    | _, _ => none
  ⟨q, mine, net⟩

/-- What decides the place in the list, from the most to the least important. -/
def Row.key (today : Nat) (r : Row) : List Int :=
  [ if r.net.isNone then 1 else 0, -(r.net.getD 0),
    if r.net.isNone && (match r.quote.day with | none => true | some d => decide (today < d)) then 1 else 0,
    if r.net.isNone then ((r.personal.getD r.quote.cents : Nat) : Int) else 0,
    if r.quote.day.isNone then 1 else 0, -((r.quote.day.getD 0 : Nat) : Int) ] ++
  r.quote.id.toList.map fun c => (c.toNat : Int)

/-- `DiscountComparison.rank`. -/
def rank (rows : List Row) (today : Nat) : List Row :=
  rows.mergeSort fun a b => decide (a.key today ≤ b.key today)

/-- No station leaves the list. The ones that can be compared come first, from the highest to the lowest net saving,
and losses stay there with their sign. -/
@[rule "B-BR-HOME-SAVINGS-03"]
theorem the_best_net_saving_comes_first (rows : List Row) (today : Nat) :
    (rank rows today).Perm rows ∧
    (rank rows today).Pairwise fun a b =>
      (a.net = none → b.net = none) ∧ ∀ x y, a.net = some x → b.net = some y → y ≤ x := by
  refine ⟨List.mergeSort_perm _ _, ?_⟩
  have sorted := List.pairwise_mergeSort (le := fun a b : Row => decide (a.key today ≤ b.key today))
    (fun a b c h k => by simp only [decide_eq_true_eq] at *; exact List.le_trans h k)
    (fun a b => by simp only [Bool.or_eq_true, decide_eq_true_eq]; exact List.le_total _ _) rows
  refine sorted.imp fun {a b} h => ?_
  simp only [decide_eq_true_eq, Row.key, List.cons_append, List.cons_le_cons_iff] at h
  cases ha : a.net <;> cases hb : b.net <;> simp [ha, hb] at h ⊢ <;> omega

/-! ### Cases for the code -/

def Fuel.code : Fuel → String
  | gasoline => "GASOLINE_REGULAR" | ethanol => "ETHANOL" | dieselS10 => "DIESEL_S10" | dieselS500 => "DIESEL_S500"
  | cng => "CNG" | lpg => "LPG_P13"

def optNat : Option Nat → Json
  | none => Json.null
  | some n => n
def optInt : Option Int → Json
  | none => Json.null
  | some n => n

def cityCases : Array Json :=
  let one (surveys : List Survey) := vector (Json.mkObj [("surveys", Json.arr (surveys.map fun s => Json.mkObj
      [("fuel", s.fuel.code), ("stations", optNat s.stations), ("lowest", optNat s.lowest),
       ("average", optNat s.average)]).toArray)])
    (Json.mkObj [("fuel", match citySaving surveys with | none => Json.null | some s => s.1.code),
      ("saving", optNat ((citySaving surveys).map (·.2))), ("parity", optNat ((parity surveys).map (·.1))),
      ("side", match parity surveys with | none => Json.null | some p => p.2)])
  let gas : Survey := { fuel := .gasoline, lowest := some 579, average := some 613 }
  let eth : Survey := { fuel := .ethanol, lowest := some 399, average := some 429 }
  let s10 : Survey := { fuel := .dieselS10, lowest := some 589, average := some 621 }
  let s500 : Survey := { fuel := .dieselS500, lowest := some 579, average := some 580 }
  ([ [], [gas], [gas, eth, s10], [eth, gas], [{ gas with stations := some 4 }, eth],
     [{ gas with stations := none }, s10],
     [{ gas with lowest := some 613 }, s500], [{ gas with lowest := some 614 }], [{ gas with lowest := some 612 }],
     [{ gas with lowest := some 0 }], [{ gas with lowest := none }, eth], [{ gas with average := none }, eth],
     [{ gas with stations := some 6 }], [{ fuel := .cng, lowest := some 400, average := some 500 }],
     [{ fuel := .lpg, lowest := some 9000, average := some 11000 }], [s500, s10],
     [{ gas with average := some 600 }, { eth with average := some 420 }],
     [{ gas with average := some 1000 }, { eth with average := some 699 }],
     [{ gas with average := some 1000 }, { eth with average := some 701 }],
     [{ gas with average := some 999 }, { eth with average := some 699 }],
     [gas, { eth with stations := some 4 }], [{ gas with stations := some 4 }, eth],
     [{ gas with average := some 0 }, eth], [gas, { eth with average := some 0 }] ].map one).toArray

def detourCases : Array Json :=
  let one (d : Detour) := vector (Json.mkObj
      [("near", d.near), ("other", d.other), ("litres", d.litres), ("km_per_litre", d.kmPerLitre), ("extra", d.extra)])
    (match d.compare with
      | none => Json.null
      | some o => Json.mkObj [("gross", o.gross), ("fuel", o.fuel), ("net", o.net)])
  let base : Detour := ⟨5990, 5790, 50000, 12000, 8000⟩
  ([ base, { base with extra := 0 }, { base with other := 5990 }, { base with other := 6490 }, { base with near := 0 },
     { base with other := 0 }, { base with litres := 0 }, { base with kmPerLitre := 0 }, { base with litres := 1 },
     { base with near := 1001, other := 1000, litres := 5000 },
     { base with near := 1001, other := 1000, litres := 4999 },
     { base with extra := 999999999 }, { base with near := 999999999, other := 1, litres := 999999999, extra := 0 },
     { base with kmPerLitre := 1 }, ⟨5990, 5979, 41370, 9700, 1300⟩, ⟨5000, 5000, 40000, 10000, 100⟩,
     ⟨5000, 5000, 40000, 10000, 9⟩, ⟨5000, 5000, 40000, 10000, 10⟩, ⟨5000, 5000, 40000, 10000, 29⟩,
     ⟨5000, 5000, 40000, 10000, 30⟩ ].map one).toArray

def rankCases : Array Json :=
  let one (offers : List Offer) (quotes : List Quote) (extra : List (String × Nat)) (today near litres km : Nat) :=
    vector (Json.mkObj
      [ ("offers", Json.arr (offers.map fun o => Json.mkObj
          [("target", o.target), ("by_brand", o.byBrand), ("fuel", o.fuel), ("payment", o.payment),
           ("last_day", o.lastDay), ("amount", o.amount), ("percent", o.percent)]).toArray),
        ("quotes", Json.arr (quotes.map fun q => Json.mkObj
          [("id", q.id), ("brand", match q.brand with | none => Json.null | some b => b), ("cents", q.cents),
           ("day", optNat q.day)]).toArray),
        ("extra", Json.mkObj (extra.map fun e => (e.1, (e.2 : Json)))),
        ("today", today), ("near", near), ("litres", litres), ("km_per_litre", km) ])
      (Json.arr ((rank (quotes.map (row offers "GASOLINE_REGULAR" "PIX" today near litres km fun i =>
          (extra.find? (·.1 == i)).map (·.2))) today).map fun r => Json.mkObj
        [("id", r.quote.id), ("personal", optNat r.personal), ("net", optInt r.net)]).toArray)
  let a : Quote := { id := "a", brand := some "Alfa", cents := 599 }
  let b : Quote := { id := "b", brand := some " BANDEIRA  BRANCA ", cents := 589 }
  let w : Quote := { id := "w", brand := some "Bandeira Branca", cents := 589 }
  let c : Quote := { id := "c", cents := 579, day := some 9 }
  let undated : Quote := { id := "d", brand := some "Alfa", cents := 1, day := none }
  let later : Quote := { id := "e", cents := 2, day := some 11 }
  let ten : Offer := { target := "a", amount := 10 }
  let all := [a, w, c, undated, later]
  let near := [("a", 0), ("w", 2000), ("c", 40000), ("d", 0), ("e", 0)]
  ([ ([], all, near), ([ten], all, near), ([ten], all, []), ([ten], all, [("w", 2000)]),
     ([{ ten with lastDay := 9 }], [a], near), ([{ ten with payment := "CASH" }], [a], near),
     ([{ ten with fuel := "ETHANOL" }], [a], near), ([{ ten with target := "z" }], [a], near),
     ([{ ten with target := " alfa ", byBrand := true }], all, near),
     ([{ ten with target := "ALFA", byBrand := true }], [a], []),
     ([{ ten with target := "BANDEIRA  BRANCA", byBrand := true }], [b], near),
     ([{ ten with target := "Bandeira Branca", byBrand := true }], [w, a], near),
     ([{ ten with target := "BRANCA", byBrand := true }], [{ w with brand := some "branca" }], near),
     ([{ ten with target := "w" }], [w], near),
     ([{ ten with target := "", byBrand := true }], [{ a with brand := some "" }], []),
     ([ten, { ten with amount := 30 }, { ten with amount := 20 }], [a], near), ([{ ten with amount := 598 }], [a], []),
     ([{ ten with amount := 599 }], [a], []), ([{ ten with amount := 600 }], [a], []),
     ([{ ten with amount := 0 }], [a], []), ([{ ten with amount := 500, percent := true }], [a], near),
     ([{ ten with amount := 9999, percent := true }], [a], []),
     ([{ ten with amount := 10000, percent := true }], [a], []), ([{ ten with amount := 1, percent := true }], [a], []),
     ([{ ten with amount := 9, percent := true }], [a], []), ([{ ten with amount := 8, percent := true }], [a], []),
     ([ten, { ten with amount := 200, percent := true }], [a], near),
     ([], [{ a with id := "z" }, a, { a with id := "ab" }, { a with id := "B" }], []),
     ([], [{ a with id := "z", day := some 9 }, a, { a with id := "y", day := some 10 }],
       [("a", 0), ("y", 0), ("z", 0)]),
     ([ten], [b, a], []), ([], [{ a with cents := 0 }, { a with id := "b", cents := 99999999 }], []) ].map
    fun (o, q, e) => one o q e 10 5990 50000 12000).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/city-saving", ["B-BR-HOME-SAVINGS-01"], cityCases⟩,
    ⟨"vehicles/detour", ["B-BR-HOME-SAVINGS-02"], detourCases⟩,
    ⟨"vehicles/discount-rank", ["B-BR-HOME-SAVINGS-03"], rankCases⟩ ]

end Abastevo.VehiclesSavings

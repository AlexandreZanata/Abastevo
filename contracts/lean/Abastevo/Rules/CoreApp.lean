import Abastevo.Kernel.Contract

/-! The rules of the driver's app over the ANP survey on the phone (`docs/product/glossary.md`): the week that is
shown (BR-006, BR-019), the first screen (BR-018, BR-020), the price of a vehicle and its alert (BR-022, BR-023,
BR-025), the nearest cheap station (BR-028), the pace of the address service (BR-021) and the garage (BR-027).
The functions are in Kotlin, module `:domain`. -/

namespace Abastevo.CoreApp

open Lean

/-! ### The first of the best, as `minByOrNull`, `maxByOrNull` and `minWithOrNull` choose it -/

def best {α : Type} (wins : α → α → Bool) : List α → Option α
  | [] => none
  | a :: rest => some (rest.foldl (fun kept x => if wins x kept then x else kept) a)

theorem best_spec {α : Type} (wins : α → α → Bool) (once : ∀ a b, wins a b = true → wins b a = false)
    (chain : ∀ a b c, wins b a = false → wins c b = false → wins c a = false) (l : List α) (r : α)
    (h : best wins l = some r) : r ∈ l ∧ ∀ x ∈ l, wins x r = false := by
  have self : ∀ a, wins a a = false := fun a => by
    cases w : wins a a with
    | false => rfl
    | true => exact absurd (once a a w) (by simp [w])
  match l with
  | [] => simp [best] at h
  | a :: rest =>
    simp only [best, Option.some.injEq] at h
    induction rest generalizing a with
    | nil => simp only [List.foldl_nil] at h; subst h; simp [self]
    | cons x xs ih =>
      rw [List.foldl_cons] at h
      obtain ⟨inside, most⟩ := ih _ h
      by_cases w : wins x a = true
      · simp only [w, ite_true] at inside most
        have hx := most x (by simp)
        refine ⟨List.mem_cons_of_mem a inside, fun y hy => ?_⟩
        rcases List.mem_cons.1 hy with rfl | hy
        · exact chain r x y hx (once x y w)
        · exact most y hy
      · have w' : wins x a = false := by simpa using w
        simp only [w', Bool.false_eq_true, ite_false] at inside most
        have ha := most a (by simp)
        refine ⟨?_, fun y hy => ?_⟩
        · rcases List.mem_cons.1 inside with e | i
          · simp [e]
          · simp [i]
        · rcases List.mem_cons.1 hy with rfl | hy
          · exact ha
          · rcases List.mem_cons.1 hy with rfl | hy
            · exact chain r a y ha w'
            · exact most y (by simp [hy])

theorem best_none {α : Type} (wins : α → α → Bool) (l : List α) : best wins l = none ↔ l = [] := by
  cases l <;> simp [best]

/-! ### The week that is shown. Weeks are counted from any first week. -/

structure Survey where
  week : Nat
  averages : Bool
  stations : Bool
  deriving DecidableEq

def newer (a b : Survey) : Bool := decide (b.week < a.week)

theorem best_newer (l : List Survey) (r : Survey) (h : best newer l = some r) :
    r ∈ l ∧ ∀ x ∈ l, x.week ≤ r.week := by
  obtain ⟨inside, most⟩ := best_spec newer (by simp [newer]; omega) (by simp [newer]; omega) l r h
  exact ⟨inside, fun x hx => by simpa [newer] using most x hx⟩

/-- `DefaultSurveyWeekRule.selectDefault`. -/
def defaultWeek (l : List Survey) : Option Nat := (best newer (l.filter (·.averages))).map (·.week)

/-- `ActiveSurveyWeekRule.resolveDisplayWeek`: the week of the averages. -/
def averagesWeek (active : Option Nat) (l : List Survey) : Option Nat :=
  match active with
  | some w => if l.any (fun s => s.week == w && s.averages) then some w else defaultWeek l
  | none => defaultWeek l

/-- `ActiveSurveyWeekRule.resolveStationWeek`: the week of the stations. -/
def stationsWeek (active : Option Nat) (l : List Survey) : Option Nat :=
  let otherwise := match best newer (l.filter (·.stations)) with
    | some s => some s.week
    | none => averagesWeek active l
  match active.bind fun w => l.find? (·.week == w) with
  | some s => if s.stations || some s != best newer l then some s.week else otherwise
  | none => otherwise

/-- Without a choice of the driver, the week shown is the last of those whose averages are on the phone: never a
week that failed or that came without them. -/
@[rule "BR-006"]
theorem the_default_is_the_last_imported_week (l : List Survey) (w : Nat) (h : averagesWeek none l = some w) :
    (∃ s ∈ l, s.week = w ∧ s.averages = true) ∧ ∀ s ∈ l, s.averages = true → s.week ≤ w := by
  simp only [averagesWeek, defaultWeek, Option.map_eq_some_iff] at h
  obtain ⟨s, found, rfl⟩ := h
  obtain ⟨inside, last⟩ := best_newer _ s found
  rw [List.mem_filter] at inside
  exact ⟨⟨s, inside.1, rfl, inside.2⟩, fun t ht ok => last t (List.mem_filter.2 ⟨ht, ok⟩)⟩

/-- Some imported week is always enough to show one. -/
@[rule "BR-006"]
theorem an_imported_week_is_always_shown (active : Option Nat) (l : List Survey) (s : Survey) (inside : s ∈ l)
    (ok : s.averages = true) : (averagesWeek active l).isSome = true := by
  have some : (defaultWeek l).isSome = true := by
    unfold defaultWeek
    cases h : best newer (l.filter (·.averages)) with
    | some _ => rfl
    | none =>
      have := (best_none _ _).1 h
      have : s ∈ l.filter (·.averages) := List.mem_filter.2 ⟨inside, ok⟩
      simp_all
  unfold averagesWeek
  split
  · split
    · rfl
    · exact some
  · exact some

/-- The chosen week stays on the screen of the averages and of the stations while its file is on the phone, whatever
other weeks arrive. -/
@[rule "BR-019"]
theorem the_chosen_week_stays (w : Nat) (before after : List Survey) (s : Survey) (chosen : s.week = w)
    (once : ∀ t ∈ before ++ after, t.week ≠ w) :
    (s.averages = true → averagesWeek (some w) (before ++ s :: after) = some w) ∧
      (s.stations = true → stationsWeek (some w) (before ++ s :: after) = some w) := by
  constructor
  · intro ok
    have : (before ++ s :: after).any (fun s => s.week == w && s.averages) = true := by simp [chosen, ok]
    simp only [averagesWeek, this, ite_true]
  · intro ok
    have first : (before ++ s :: after).find? (·.week == w) = some s := by
      rw [List.find?_append, List.find?_eq_none.2 fun t ht => by simpa using once t (by simp [ht])]
      simp [chosen]
    simp only [stationsWeek, Option.bind_some, first, ok, Bool.true_or, ite_true, chosen]

/-! ### The first screen (BR-018, BR-020) -/

inductive Screen | onboarding | picker | home
  deriving DecidableEq

def Screen.code : Screen → String
  | onboarding => "ONBOARDING" | picker => "WEEK_PICKER" | home => "HOME"

/-- `AutoDownloadLatestWeekRule.requiresManualWeekSelection`. -/
def asksForAWeek (active : Option Nat) (automatic : Bool) : Bool := !automatic && active.isNone

/-- `AppStartDestinationRule.resolve`. -/
def start (ready : Bool) (active : Option Nat) (l : List Survey) (automatic : Bool) : Screen :=
  if !ready then .onboarding
  else if automatic then .home
  else if asksForAWeek active automatic then .picker
  else if l.any (fun s => some s.week == active && (s.averages || s.stations)) && l.any (·.averages) then .home
  else .picker

/-- With the automatic update off, the app opens on the prices only when the driver chose a week and a file of that
week is on the phone. -/
@[rule "BR-018"]
theorem without_the_automatic_update_the_driver_chose (ready : Bool) (active : Option Nat) (l : List Survey)
    (h : start ready active l false = .home) :
    ∃ w, active = some w ∧ ∃ s ∈ l, s.week = w ∧ (s.averages = true ∨ s.stations = true) := by
  simp only [start, Bool.false_eq_true, ite_false] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · rename_i found
        simp only [Bool.and_eq_true, List.any_eq_true, beq_iff_eq, Bool.or_eq_true] at found
        obtain ⟨⟨s, inside, week, file⟩, _⟩ := found
        exact ⟨s.week, week.symm, s, inside, rfl, file⟩
      · simp at h

/-- With the automatic update on, no driver is ever sent to choose a week. -/
@[rule "BR-020"]
theorem the_automatic_update_never_asks (ready : Bool) (active : Option Nat) (l : List Survey) :
    start ready active l true ≠ .picker ∧ asksForAWeek active true = false := by
  cases ready <;> simp [start, asksForAWeek]

/-! ### The price of a vehicle (BR-022, BR-023). Prices are cents. -/

structure Station where
  id : Nat
  fuel : Nat
  price : Nat
  deriving DecidableEq

structure Vehicle where
  /-- An electric car has none. -/
  fuel : Option Nat
  /-- The station that the driver chose, or none for the cheapest. -/
  chosen : Option Nat

/-- What one week has for the city: its stations, and the lowest price of the averages. -/
structure Week where
  stations : List Station
  lowest : Option Nat

inductive Source | chosen | cheapest | averages
  deriving DecidableEq

def Source.code : Source → String
  | chosen => "SPECIFIC_STATION" | cheapest => "CHEAPEST_STATION" | averages => "AVERAGE_MINIMUM"

def cheaper (a b : Station) : Bool := decide (a.price < b.price)

theorem best_cheaper (l : List Station) (r : Station) (h : best cheaper l = some r) :
    r ∈ l ∧ ∀ x ∈ l, r.price ≤ x.price := by
  obtain ⟨inside, most⟩ := best_spec cheaper (by simp [cheaper]; omega) (by simp [cheaper]; omega) l r h
  exact ⟨inside, fun x hx => by simpa [cheaper] using most x hx⟩

def cheapestOr (mine : List Station) (lowest : Option Nat) : Option (Nat × Source) :=
  match best cheaper mine with
  | some s => some (s.price, .cheapest)
  | none => lowest.map (·, .averages)

/-- `TankFillCostRule.resolveUnitPrice` and `PriceDropDetectionRule.resolvePrice`. -/
def unitPrice (v : Vehicle) (w : Week) : Option (Nat × Source) :=
  match v.fuel with
  | none => none
  | some fuel =>
    let mine := w.stations.filter (·.fuel == fuel)
    match v.chosen with
    | none => cheapestOr mine w.lowest
    | some id => match mine.find? (·.id == id) with
      | some s => some (s.price, .chosen)
      | none => cheapestOr mine w.lowest

/-- Cents for a tank in hundredths of a litre, half a cent up. -/
def total (price tank : Nat) : Nat := (price * tank + 50) / 100

/-- A price of another fuel changes nothing. -/
@[rule "BR-022"]
theorem only_its_own_fuel_counts (v : Vehicle) (lowest : Option Nat) (a b : List Station) (s : Station)
    (other : v.fuel ≠ some s.fuel) : unitPrice v ⟨a ++ s :: b, lowest⟩ = unitPrice v ⟨a ++ b, lowest⟩ := by
  unfold unitPrice
  cases fuel : v.fuel with
  | none => rfl
  | some f =>
    have : (s.fuel == f) = false := by simp; intro e; exact other (by rw [fuel, e])
    simp [List.filter_append, this]

/-- Without a chosen station the price is one that a station of the city asks for this fuel, and none asks less. -/
@[rule "BR-023"]
theorem the_cheapest_station_is_used (fuel : Nat) (w : Week) (s : Station) (inside : s ∈ w.stations)
    (same : s.fuel = fuel) :
    ∃ t ∈ w.stations, t.fuel = fuel ∧ unitPrice ⟨some fuel, none⟩ w = some (t.price, .cheapest) ∧
      ∀ x ∈ w.stations, x.fuel = fuel → t.price ≤ x.price := by
  simp only [unitPrice, cheapestOr]
  cases h : best cheaper (w.stations.filter (·.fuel == fuel)) with
  | none =>
    have := (best_none _ _).1 h
    have : s ∈ w.stations.filter (·.fuel == fuel) := List.mem_filter.2 ⟨inside, by simp [same]⟩
    simp_all
  | some t =>
    obtain ⟨member, least⟩ := best_cheaper _ t h
    rw [List.mem_filter] at member
    exact ⟨t, member.1, by simpa using member.2, rfl,
      fun x hx fx => least x (List.mem_filter.2 ⟨hx, by simp [fx]⟩)⟩

/-- The averages are used only when no station of the city has the fuel, also for a chosen station. -/
@[rule "BR-023"]
theorem the_averages_are_the_last_resort (v : Vehicle) (w : Week) (p : Nat)
    (h : unitPrice v w = some (p, .averages)) :
    w.lowest = some p ∧ ∀ s ∈ w.stations, v.fuel ≠ some s.fuel := by
  have only : ∀ mine : List Station, cheapestOr mine w.lowest = some (p, .averages) →
      w.lowest = some p ∧ mine = [] := by
    intro mine h
    unfold cheapestOr at h
    split at h
    · simp at h
    · rename_i none
      exact ⟨by simpa using h, (best_none _ _).1 none⟩
  unfold unitPrice at h
  split at h
  · simp at h
  · rename_i fuel is
    have done : cheapestOr (w.stations.filter (·.fuel == fuel)) w.lowest = some (p, .averages) := by
      simp only at h
      split at h
      · exact h
      · split at h
        · simp at h
        · exact h
    obtain ⟨low, empty⟩ := only _ done
    refine ⟨low, fun s hs same => ?_⟩
    rw [is, Option.some.injEq] at same
    exact absurd (List.filter_eq_nil_iff.1 empty s hs) (by simp [same])

/-- The chosen station decides alone while it has a price for the fuel. -/
@[rule "BR-023"]
theorem the_chosen_station_decides (fuel id : Nat) (w : Week) (s : Station) (inside : s ∈ w.stations)
    (same : s.fuel = fuel) (named : s.id = id) :
    ∃ t ∈ w.stations, t.id = id ∧ t.fuel = fuel ∧ unitPrice ⟨some fuel, some id⟩ w = some (t.price, .chosen) := by
  simp only [unitPrice]
  cases h : (w.stations.filter (·.fuel == fuel)).find? (·.id == id) with
  | none =>
    have := List.find?_eq_none.1 h s (List.mem_filter.2 ⟨inside, by simp [same]⟩)
    simp [named] at this
  | some t =>
    have member := List.mem_filter.1 (List.mem_of_find?_eq_some h)
    exact ⟨t, member.1, by simpa using List.find?_some h, by simpa using member.2, rfl⟩

/-! ### The alert of a lower price (BR-025) -/

/-- `PriceDropDetectionRule.shouldNotify` over the two prices of `resolveComparisonPrices`. -/
def alert (v : Vehicle) (now before : Week) : Bool :=
  match unitPrice v now, unitPrice v before with
  | some (c, _), some (p, _) => decide (c < p)
  | _, _ => false

/-- For the cheapest station, an alert means a price below that of every station of the week before. -/
@[rule "BR-025"]
theorem an_alert_beats_the_whole_week_before (fuel : Nat) (now before : Week)
    (told : alert ⟨some fuel, none⟩ now before = true) (s : Station) (inside : s ∈ before.stations)
    (same : s.fuel = fuel) : ∃ c, (unitPrice ⟨some fuel, none⟩ now).map (·.1) = some c ∧ c < s.price := by
  obtain ⟨t, _, _, old, least⟩ := the_cheapest_station_is_used fuel before s inside same
  unfold alert at told
  rw [old] at told
  split at told
  · rename_i c _ p _ here same'
    simp only [Option.some.injEq, Prod.mk.injEq] at same'
    exact ⟨c, by simp [here], by have := of_decide_eq_true told; have := least s inside same; omega⟩
  · simp at told

/-- The same prices never alert, and a drop never alerts in both directions. -/
@[rule "BR-025"]
theorem an_alert_has_one_direction (v : Vehicle) (now before : Week) (told : alert v now before = true) :
    alert v before now = false ∧ alert v now now = false := by
  unfold alert at told ⊢
  split at told
  · rename_i here there
    simp only [here, there]
    have := of_decide_eq_true told
    constructor <;> simp <;> omega
  · simp at told

/-! ### The nearest cheap station (BR-028). Distances are steps on one meridian. -/

structure Offer where
  id : Nat
  price : Nat
  distance : Nat
  /-- The address service found the place. -/
  found : Bool
  deriving DecidableEq

def maxCandidates : Nat := 8

def offerLe (a b : Offer) : Bool := decide (a.price < b.price) || (a.price == b.price && decide (a.id ≤ b.id))

/-- `selectCandidates`. -/
def candidates (all : List Offer) : List Offer := (all.mergeSort offerLe).take maxCandidates

/-- The code rounds 2% above the cheapest to a whole cent, half a cent up. -/
def band (cheapest : Nat) : Nat := (cheapest * 102 + 50) / 100

def lowerOffer (a b : Offer) : Bool := decide (a.price < b.price)

def nearer (a b : Offer) : Bool :=
  decide (a.distance < b.distance) || (a.distance == b.distance && decide (a.price < b.price))

/-- `select`. -/
def select (resolved : List Offer) (radius : Nat) : Option Offer :=
  match best lowerOffer resolved with
  | none => none
  | some low =>
    best nearer ((resolved.filter fun o => decide (o.price ≤ band low.price)).filter fun o =>
      decide (o.distance ≤ radius))

/-- What the driver gets. -/
def recommend (all : List Offer) (radius : Nat) : Option Offer := select ((candidates all).filter (·.found)) radius

/-- At most eight addresses are asked, and no station left out is cheaper than one of them. -/
theorem only_the_eight_cheapest_are_asked (all : List Offer) :
    (candidates all).length ≤ maxCandidates ∧
      ∀ o ∈ all, o ∉ candidates all → ∀ c ∈ candidates all, c.price ≤ o.price := by
  refine ⟨by simp [candidates]; omega, fun o ho out c hc => ?_⟩
  have sorted := List.pairwise_mergeSort (le := offerLe) (by simp [offerLe]; omega) (by simp [offerLe]; omega) all
  have o' : o ∈ all.mergeSort offerLe := List.mem_mergeSort.2 ho
  rw [← List.take_append_drop maxCandidates (all.mergeSort offerLe)] at sorted o'
  rcases List.mem_append.1 o' with o' | o'
  · exact absurd o' out
  · have := (List.pairwise_append.1 sorted).2.2 c hc o o'
    simp [offerLe] at this
    omega

/-- The recommended station was asked and found, is inside the radius and at most 2% above the cheapest that was found,
with the half cent of the rounding. Of the others in the same limits, none is nearer, and none at the same distance is
cheaper. -/
theorem the_recommended_station (all : List Offer) (radius : Nat) (r : Offer) (h : recommend all radius = some r) :
    r ∈ candidates all ∧ r.found = true ∧ r.distance ≤ radius ∧
      ∀ o ∈ candidates all, o.found = true →
        100 * r.price ≤ 102 * o.price + 50 ∧
          (o.distance ≤ radius → (∀ x ∈ candidates all, x.found = true → 100 * o.price ≤ 102 * x.price) →
            r.distance < o.distance ∨ (r.distance = o.distance ∧ r.price ≤ o.price)) := by
  unfold recommend select at h
  split at h
  · simp at h
  · rename_i low is
    obtain ⟨lowIn, lowest⟩ := best_spec lowerOffer (by simp [lowerOffer]; omega) (by simp [lowerOffer]; omega) _ low is
    obtain ⟨inside, most⟩ := best_spec nearer (by simp [nearer]; omega) (by simp [nearer]; omega) _ r h
    simp only [List.mem_filter, decide_eq_true_eq] at inside
    obtain ⟨⟨⟨asked, found⟩, cheap⟩, near⟩ := inside
    refine ⟨asked, found, near, fun o ho fo => ⟨?_, fun close fair => ?_⟩⟩
    · have := lowest o (List.mem_filter.2 ⟨ho, fo⟩)
      simp [lowerOffer] at this
      unfold band at cheap
      omega
    · have low' := List.mem_filter.1 lowIn
      have cheapEnough : o.price ≤ band low.price := by have := fair low low'.1 low'.2; unfold band; omega
      have := most o (by simp only [List.mem_filter, decide_eq_true_eq]; exact ⟨⟨⟨ho, fo⟩, cheapEnough⟩, close⟩)
      simp [nearer] at this
      omega

/-- The rounding lets a price above 2% in: R$ 6.01 is 2.04% above R$ 5.89. The written limit is 2%. -/
theorem the_rounding_passes_the_written_limit :
    select [⟨1, 589, 9, true⟩, ⟨2, 601, 1, true⟩] 10 = some ⟨2, 601, 1, true⟩ ∧ 102 * 589 < 100 * 601 := by
  decide

/-! ### The pace of the address service (BR-021). Times are milliseconds. -/

def interval : Int := 1000

/-- `NominatimRateLimitRule.canRequest`. -/
def canRequest (now : Int) : Option Int → Bool
  | none => true
  | some last => decide (interval ≤ now - last)

/-- The attempts that reach the service, when each one that passes is noted. -/
def sent : Option Int → List Int → List Int
  | _, [] => []
  | last, t :: rest => if canRequest t last then t :: sent (some t) rest else sent last rest

/-- Any two requests are at least one second apart, for any attempts, also when the clock goes back. -/
@[rule "BR-021"]
theorem requests_are_a_second_apart (attempts : List Int) :
    (sent none attempts).Pairwise fun a b => a + interval ≤ b := by
  have after : ∀ (l : List Int) (last : Int), ∀ t ∈ sent (some last) l, last + interval ≤ t := by
    intro l
    induction l with
    | nil => simp [sent]
    | cons x xs ih =>
      intro last t ht
      unfold sent at ht
      split at ht
      · rename_i ok
        have gap : interval ≤ x - last := by simpa [canRequest] using ok
        have : 0 ≤ interval := by decide
        rcases List.mem_cons.1 ht with rfl | ht
        · omega
        · have := ih x t ht; omega
      · exact ih last t ht
  have apart : ∀ (l : List Int) (last : Option Int), (sent last l).Pairwise fun a b => a + interval ≤ b := by
    intro l
    induction l with
    | nil => intro last; simp [sent]
    | cons x xs ih =>
      intro last
      unfold sent
      split
      · exact List.pairwise_cons.2 ⟨after xs x, ih _⟩
      · exact ih last
  exact apart attempts none

/-! ### The garage (BR-027) -/

def maxVehicles : Nat := 3

/-- The answer of `VehicleAdmissionRule.decide` to a driver who may have more than one vehicle. -/
def canRegister (count : Nat) : Bool := decide (count < maxVehicles)

/-- `true` adds a vehicle, `false` removes one. -/
def garage (count : Nat) (asks : List Bool) : Nat :=
  asks.foldl (fun n add => if add then (if canRegister n then n + 1 else n) else n - 1) count

/-- No sequence of additions and removals reaches a fourth vehicle. -/
@[rule "BR-027"]
theorem never_a_fourth_vehicle (asks : List Bool) (count : Nat) (start : count ≤ maxVehicles) :
    garage count asks ≤ maxVehicles := by
  induction asks generalizing count with
  | nil => exact start
  | cons add rest ih =>
    apply ih
    cases add
    · simp; omega
    · by_cases room : count < maxVehicles <;> simp [canRegister, room] <;> omega

/-! ### Cases for the code -/

def bools : List Bool := [false, true]

def optional {α : Type} [ToJson α] (key : String) : Option α → List (String × Json)
  | some a => [(key, toJson a)]
  | none => []

def Survey.json (s : Survey) : Json :=
  Json.mkObj [("week", s.week), ("averages", s.averages), ("stations", s.stations)]

/-- Lists of up to three different weeks, in more than one order. -/
def phones : List (List Survey) :=
  let kinds := [(false, false), (true, false), (false, true), (true, true)]
  let one := kinds.map fun (a, s) => [⟨2, a, s⟩]
  let two := kinds.flatMap fun (a, s) => kinds.map fun (b, t) => [⟨1, a, s⟩, ⟨3, b, t⟩]
  let three := kinds.flatMap fun (a, s) => kinds.map fun (b, t) => [⟨3, a, s⟩, ⟨1, b, t⟩, ⟨2, true, false⟩]
  [[]] ++ one ++ two ++ three

def weekCases : Array Json :=
  (phones.flatMap fun l => [none, some 1, some 2, some 3].map fun active =>
    vector (Json.mkObj <| [("surveys", Json.arr (l.map (·.json)).toArray)] ++ optional "active" active)
      (Json.mkObj <| optional "averages" (averagesWeek active l) ++
        optional "stations" (stationsWeek active l))).toArray

def startCases : Array Json :=
  let few : List (List Survey) :=
    [[], [⟨2, false, false⟩], [⟨2, true, false⟩], [⟨2, false, true⟩], [⟨1, true, false⟩],
      [⟨1, true, false⟩, ⟨2, false, true⟩], [⟨1, true, false⟩, ⟨2, false, false⟩],
      [⟨1, false, true⟩, ⟨2, false, true⟩]]
  (few.flatMap fun l => [none, some 2].flatMap fun active => bools.flatMap fun ready => bools.map fun automatic =>
    vector (Json.mkObj <| [("surveys", Json.arr (l.map (·.json)).toArray), ("ready", toJson ready),
        ("automatic", toJson automatic)] ++ optional "active" active)
      (Json.mkObj [("screen", (start ready active l automatic).code),
        ("asks", asksForAWeek active automatic)])).toArray

def Station.json (s : Station) : Json := Json.mkObj [("id", s.id), ("fuel", s.fuel), ("price", s.price)]

def Week.json (w : Week) : Json :=
  Json.mkObj <| [("stations", Json.arr (w.stations.map (·.json)).toArray)] ++ optional "lowest" w.lowest

def weeks : List Week :=
  let stations : List (List Station) :=
    [ [], [⟨1, 1, 589⟩], [⟨1, 1, 589⟩, ⟨2, 1, 579⟩], [⟨2, 1, 579⟩, ⟨1, 1, 579⟩], [⟨1, 0, 399⟩, ⟨2, 1, 601⟩],
      [⟨1, 0, 399⟩], [⟨3, 1, 588⟩, ⟨1, 1, 590⟩, ⟨1, 0, 100⟩] ]
  stations.flatMap fun s => [⟨s, none⟩, ⟨s, some 580⟩]

def vehicles : List Vehicle := [⟨some 1, none⟩, ⟨some 1, some 1⟩, ⟨some 1, some 9⟩, ⟨some 0, none⟩]

def Vehicle.fields (v : Vehicle) : List (String × Json) := optional "fuel" v.fuel ++ optional "chosen" v.chosen

def fillCases : Array Json :=
  let ask (v : Vehicle) (w : Week) (tank : Nat) :=
    vector (Json.mkObj <| v.fields ++ [("week", w.json), ("tank", toJson tank)])
      (match unitPrice v w with
        | some (p, source) => Json.mkObj [("price", p), ("source", source.code), ("total", total p tank)]
        | none => Json.null)
  ((⟨none, none⟩ :: vehicles).flatMap (fun v => weeks.map fun w => ask v w 5000) ++
    [1, 50, 99, 4933, 4999, 5001, 20000].flatMap fun tank =>
      [589, 1, 100, 550].map fun p => ask ⟨some 1, none⟩ ⟨[⟨1, 1, p⟩], none⟩ tank).toArray

def alertCases : Array Json :=
  (vehicles.flatMap fun v => weeks.flatMap fun now => (weeks.take 6).map fun before =>
    vector (Json.mkObj <| v.fields ++ [("now", now.json), ("before", before.json)]) (alert v now before)).toArray

def Offer.json (o : Offer) : Json :=
  Json.mkObj [("id", o.id), ("price", o.price), ("distance", o.distance), ("found", o.found)]

def nearestCases : Array Json :=
  let ask (all : List Offer) (radius : Nat) :=
    vector (Json.mkObj [("offers", Json.arr (all.map (·.json)).toArray), ("radius", radius)])
      (Json.mkObj <| [("asked", toJson ((candidates all).map (·.id)))] ++
        optional "best" ((recommend all radius).map (·.id)))
  let row (n : Nat) (price : Nat → Nat) (distance : Nat → Nat) : List Offer :=
    (List.range n).map fun i => ⟨i + 1, price i, distance i, true⟩
  let pairs := [588, 589, 590, 600, 601, 602, 612].flatMap fun p => [1, 9, 10, 11].map fun d =>
    ask [⟨1, 589, 9, true⟩, ⟨2, p, d, true⟩] 10
  let lost := bools.flatMap fun a => bools.flatMap fun b => bools.map fun c =>
    ask [⟨3, 500, 4, a⟩, ⟨2, 505, 2, b⟩, ⟨1, 512, 1, c⟩] 5
  let crowds := [7, 8, 9, 12].flatMap fun n =>
    [ ask (row n (fun _ => 550) (fun i => 20 - i)) 30, ask (row n (fun i => 560 - i) (fun i => i + 1)) 30,
      ask (row n (fun i => 540 + i) (fun i => 20 - i)) 13 ]
  let ties := [ ask [⟨2, 600, 3, true⟩, ⟨1, 595, 3, true⟩] 3, ask [⟨2, 600, 3, true⟩, ⟨1, 600, 3, true⟩] 3,
    ask [⟨2, 600, 3, true⟩, ⟨1, 600, 3, true⟩] 2, ask [] 10, ask [⟨1, 0, 3, true⟩, ⟨2, 1, 1, true⟩] 10,
    ask [⟨1, 25, 3, true⟩, ⟨2, 26, 1, true⟩] 10, ask [⟨1, 24, 3, true⟩, ⟨2, 25, 1, true⟩] 10 ]
  (pairs ++ lost ++ crowds ++ ties).toArray

def paceCases : Array Json :=
  let lists : List (List Int) :=
    [ [], [0], [0, 999], [0, 1000], [0, 1001], [0, 500, 999, 1000, 1999, 2000], [5000, 4000, 5999, 6000],
      [0, 1, 2, 3, 1000, 1001, 2001, 3000], [1000, 0, 1999, 2000, 2500, 3000] ]
  (lists.map fun l => vector (Json.mkObj [("attempts", toJson l)]) (toJson (sent none l))).toArray

def garageCases : Array Json :=
  let lists := [ [], [true], [true, true, true], [true, true, true, true], [true, true, true, false, true, true],
    [false, true], [true, true, true, true, false, false, true, true, true] ]
  ((List.range 6).map (fun (n : Nat) => vector (Json.mkObj [("count", toJson n), ("asks", toJson ([] : List Bool))])
      (Json.mkObj [("room", toJson (canRegister n)), ("count", toJson n)])) ++
    lists.map fun l => vector (Json.mkObj [("count", 0), ("asks", toJson l)])
      (Json.mkObj [("room", canRegister (garage 0 l)), ("count", garage 0 l)])).toArray

def vectors : List Vectors :=
  [ ⟨"core/survey-week", ["BR-006", "BR-019"], weekCases⟩,
    ⟨"core/start-screen", ["BR-018", "BR-020"], startCases⟩,
    ⟨"core/tank-fill", ["BR-022", "BR-023"], fillCases⟩,
    ⟨"core/price-drop", ["BR-025"], alertCases⟩,
    ⟨"core/nearest-station", ["BR-028"], nearestCases⟩,
    ⟨"core/geocode-pace", ["BR-021"], paceCases⟩,
    ⟨"core/garage", ["BR-027"], garageCases⟩ ]

end Abastevo.CoreApp

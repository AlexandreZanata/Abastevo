import Abastevo.Kernel.Contract

/-! The rules of the driver's app over the ANP survey on the phone (`docs/product/glossary.md`): the week that is
shown (BR-006, BR-019), the first screen (BR-018, BR-020), the price of a vehicle and its alert (BR-022, BR-023,
BR-025), the search for a city (BR-017), the nearest cheap station (BR-028), the pace of the address service (BR-021)
and the garage (BR-027).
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

/-! ### The search for a city (BR-017) -/

/-- Each letter with accent in Brazilian names of cities: small, capital and without accent. -/
def accents : List (Char × Char × Char) :=
  [ ('á', 'Á', 'A'), ('à', 'À', 'A'), ('â', 'Â', 'A'), ('ã', 'Ã', 'A'), ('é', 'É', 'E'), ('ê', 'Ê', 'E'),
    ('í', 'Í', 'I'), ('ó', 'Ó', 'O'), ('ô', 'Ô', 'O'), ('õ', 'Õ', 'O'), ('ú', 'Ú', 'U'), ('ü', 'Ü', 'U'),
    ('ç', 'Ç', 'C') ]

def upper (c : Char) : Char :=
  match accents.find? (·.1 == c) with
  | some (_, capital, _) => capital
  | none => c.toUpper

def bare (c : Char) : Char :=
  match accents.find? (·.2.1 == upper c) with
  | some (_, _, letter) => letter
  | none => upper c

/-- The parts between spaces, the empty ones too. -/
def parts : List Char → List (List Char)
  | [] => [[]]
  | c :: rest => match parts rest with
    | [] => [[c]]
    | word :: more => if c = ' ' then [] :: word :: more else (c :: word) :: more

/-- The words of a name without case, accents, hyphens and apostrophes. -/
def words (text : String) : List (List Char) :=
  (parts (text.toList.filterMap fun c =>
    if c = '\'' then none else some (if c = '-' then ' ' else bare c))).filter (· ≠ [])

/-- `MunicipalitySearchTextNormalizer.normalize`. -/
def key (text : String) : List Char := [' '].intercalate (words text)

def trimmed (text : String) : List Char :=
  ((text.toList.dropWhile (· = ' ')).reverse.dropWhile (· = ' ')).reverse

def holds (part : List Char) : List Char → Bool
  | [] => part.isPrefixOf []
  | c :: rest => part.isPrefixOf (c :: rest) || holds part rest

/-- The same word, or one letter changed, missing or in excess. -/
def close : List Char → List Char → Bool
  | [], [] => true
  | [], [_] => true
  | [_], [] => true
  | x :: a, y :: b => if x = y then close a b else a == b || a == y :: b || x :: a == b
  | _, _ => false

/-- One letter changed, missing or in excess, in any place. -/
def OneSlip (a b : List Char) : Prop :=
  ∃ start rest x y, (a = start ++ x :: rest ∧ b = start ++ y :: rest) ∨
    (a = start ++ x :: rest ∧ b = start ++ rest) ∨ (a = start ++ rest ∧ b = start ++ y :: rest)

theorem close_same (a : List Char) : close a a = true := by
  induction a with
  | nil => rfl
  | cons x a ih => simp [close, ih]

theorem close_excess (x : Char) (rest : List Char) :
    close (x :: rest) rest = true ∧ close rest (x :: rest) = true := by
  induction rest generalizing x with
  | nil => exact ⟨rfl, rfl⟩
  | cons z rest ih =>
    constructor <;> simp only [close] <;> split <;> first | exact (ih _).1 | exact (ih _).2 | simp

theorem close_slip (start rest : List Char) (x y : Char) :
    close (start ++ x :: rest) (start ++ y :: rest) = true ∧
      close (start ++ x :: rest) (start ++ rest) = true ∧ close (start ++ rest) (start ++ y :: rest) = true := by
  induction start with
  | cons z start ih => simpa [close] using ih
  | nil =>
    refine ⟨?_, (close_excess x rest).1, (close_excess y rest).2⟩
    simp only [List.nil_append, close]
    split
    · exact close_same rest
    · simp

theorem close_iff (a b : List Char) : close a b = true ↔ a = b ∨ OneSlip a b := by
  constructor
  · intro h
    induction a generalizing b with
    | nil =>
      match b with
      | [] => exact .inl rfl
      | [y] => exact .inr ⟨[], [], y, y, .inr (.inr ⟨rfl, rfl⟩)⟩
      | _ :: _ :: _ => simp [close] at h
    | cons x a ih =>
      match b with
      | [] =>
        match a with
        | [] => exact .inr ⟨[], [], x, x, .inr (.inl ⟨rfl, rfl⟩)⟩
        | _ :: _ => simp [close] at h
      | y :: b =>
        simp only [close] at h
        split at h
        · rename_i e
          subst e
          rcases ih b h with same | ⟨start, rest, p, q, slip⟩
          · exact .inl (by rw [same])
          · exact .inr ⟨x :: start, rest, p, q, by simpa using slip⟩
        · simp only [Bool.or_eq_true, beq_iff_eq] at h
          rcases h with (h | h) | h
          · exact .inr ⟨[], a, x, y, .inl ⟨rfl, by rw [h]; rfl⟩⟩
          · exact .inr ⟨[], a, x, y, .inr (.inl ⟨rfl, by rw [h]; rfl⟩)⟩
          · exact .inr ⟨[], b, x, y, .inr (.inr ⟨h, rfl⟩)⟩
  · rintro (same | ⟨start, rest, x, y, ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩⟩)
    · rw [same]; exact close_same b
    · exact (close_slip start rest x y).1
    · exact (close_slip start rest x y).2.1
    · exact (close_slip start rest x y).2.2

inductive Kind | exact | accent | typo | inside
  deriving DecidableEq

def Kind.rank : Kind → Nat
  | exact => 0 | accent => 1 | typo => 2 | inside => 3

def Kind.code : Kind → String
  | exact => "EXACT_PREFIX" | accent => "ACCENT_NORMALIZED" | typo => "TYPO_TOLERANT" | inside => "SUBSTRING"

/-- The name starts with the text; it does without accents; each typed word is one slip away at most from the word in
the same place; or the text is somewhere in the name. -/
def Kind.fits (query name : String) : Kind → Bool
  | exact => ((trimmed query).map upper).isPrefixOf ((trimmed name).map upper)
  | accent => (key query).isPrefixOf (key name)
  | typo => words query ≠ [] && decide ((words query).length ≤ (words name).length) &&
      ((words query).zip (words name)).all fun p => close p.1 p.2
  | inside => holds (key query) (key name)

/-- `classifyMatch`. -/
def kindOf (query name : String) : Option Kind :=
  if (trimmed query).length < 2 then none
  else [Kind.exact, .accent, .typo, .inside].find? (Kind.fits query name)

/-- A city is found by the best kind of match that it has, and only a text of fewer than two characters, or no kind of
match, leaves it out. -/
@[rule "BR-017"]
theorem a_city_counts_by_its_best_match (query name : String) :
    (∀ k, kindOf query name = some k → k.fits query name = true ∧ ∀ j : Kind, j.fits query name = true →
      k.rank ≤ j.rank) ∧
      (kindOf query name = none ↔ (trimmed query).length < 2 ∨ ∀ j : Kind, j.fits query name = false) := by
  unfold kindOf
  split
  · rename_i short
    simp [short]
  · rename_i long
    refine ⟨fun k h => ?_, ?_⟩
    · simp only [List.find?] at h
      cases e : Kind.fits query name .exact <;> cases a : Kind.fits query name .accent <;>
        cases t : Kind.fits query name .typo <;> cases i : Kind.fits query name .inside <;>
        simp [e, a, t, i] at h <;> subst h <;>
        refine ⟨by assumption, fun j fits => ?_⟩ <;> cases j <;> simp_all [Kind.rank]
    · simp only [List.find?_eq_none, long, false_or]
      constructor
      · intro none_ j
        have := none_ j (by cases j <;> simp)
        simpa using this
      · intro none_ j _
        simp [none_ j]

/-- A typed word with one letter changed, missing or in excess still finds the word in the same place. -/
@[rule "BR-017"]
theorem one_slip_in_each_typed_word_is_forgiven (query name : String) :
    Kind.typo.fits query name = true ↔ words query ≠ [] ∧ (words query).length ≤ (words name).length ∧
      ∀ p ∈ (words query).zip (words name), p.1 = p.2 ∨ OneSlip p.1 p.2 := by
  simp only [Kind.fits, Bool.and_eq_true, decide_eq_true_eq, List.all_eq_true, close_iff, and_assoc]

structure City where
  state : String
  name : String
  deriving DecidableEq

structure Found where
  city : City
  kind : Kind

/-- The difference between the number of words of the city and of the text. -/
def Found.far (query : String) (f : Found) : Nat :=
  let typed := (words query).length
  let has := (words f.city.name).length
  if has ≤ typed then typed - has else has - typed

def Found.length (f : Found) : Nat := (words f.city.name).length

def Found.spelling (f : Found) : String := String.ofList (key f.city.name)

/-- The first order decides; the second decides what the first leaves tied. -/
def tied {α : Type} (first second : α → α → Bool) (a b : α) : Bool := first a b && (!first b a || second a b)

def Total {α : Type} (le : α → α → Bool) : Prop :=
  (∀ a b c, le a b = true → le b c = true → le a c = true) ∧ ∀ a b, (le a b || le b a) = true

theorem tied_total {α : Type} {first second : α → α → Bool} (f : Total first) (s : Total second) :
    Total (tied first second) := by
  refine ⟨fun a b c ab bc => ?_, fun a b => ?_⟩
  · simp only [tied, Bool.and_eq_true, Bool.or_eq_true, Bool.not_eq_true'] at ab bc ⊢
    refine ⟨f.1 a b c ab.1 bc.1, ?_⟩
    cases ca : first c a with
    | false => exact .inl rfl
    | true =>
      have ba := f.1 b c a bc.1 ca
      have cb := f.1 c a b ca ab.1
      exact .inr (s.1 a b c (by simpa [ba] using ab.2) (by simpa [cb] using bc.2))
  · have := f.2 a b
    have := s.2 a b
    simp only [tied]
    cases h : first a b <;> cases h' : first b a <;> simp_all

def byNumber (of : Found → Nat) (a b : Found) : Bool := decide (of a ≤ of b)

def byText (of : Found → String) (a b : Found) : Bool := decide (of a ≤ of b)

theorem byNumber_total (of : Found → Nat) : Total (byNumber of) :=
  ⟨by simp [byNumber]; omega, by simp [byNumber]; omega⟩

theorem byText_total (of : Found → String) : Total (byText of) :=
  ⟨fun a b c => by simp only [byText, decide_eq_true_eq]; exact Std.le_trans,
    fun a b => by simp only [byText, Bool.or_eq_true, decide_eq_true_eq]; exact Std.le_total⟩

/-- `comparator`. -/
def before (query : String) : Found → Found → Bool :=
  tied (byNumber (·.kind.rank)) <| tied (byNumber (·.far query)) <| tied (byNumber (·.length)) <|
    tied (byText (·.city.state)) (byText (·.spelling))

theorem before_total (query : String) : Total (before query) :=
  tied_total (byNumber_total _) <| tied_total (byNumber_total _) <| tied_total (byNumber_total _) <|
    tied_total (byText_total _) (byText_total _)

/-- `rank`. -/
def search (query : String) (cities : List City) : List Found :=
  (cities.filterMap fun c => (kindOf query c.name).map (⟨c, ·⟩)).mergeSort (before query)

/-- A better kind of match comes first; then the number of words closest to the text, fewer words, the state and the
name, each only for what the ones before leave tied. -/
@[rule "BR-017"]
theorem the_order_of_the_answer (query : String) (cities : List City) :
    (search query cities).Pairwise fun a b =>
      a.kind.rank ≤ b.kind.rank ∧ (a.kind.rank = b.kind.rank → a.far query ≤ b.far query ∧
        (a.far query = b.far query → a.length ≤ b.length ∧
          (a.length = b.length → a.city.state ≤ b.city.state ∧
            (a.city.state = b.city.state → a.spelling ≤ b.spelling)))) := by
  have sorted := List.pairwise_mergeSort (le := before query) (before_total query).1 (before_total query).2
    (cities.filterMap fun c => (kindOf query c.name).map (⟨c, ·⟩))
  refine sorted.imp fun {a b} h => ?_
  simp only [before, tied, byNumber, byText, Bool.and_eq_true, Bool.or_eq_true, Bool.not_eq_true', decide_eq_true_eq,
    decide_eq_false_iff_not] at h
  obtain ⟨kind, h⟩ := h
  refine ⟨kind, fun same => ?_⟩
  obtain ⟨far, h⟩ := h.resolve_left (by omega)
  refine ⟨far, fun same => ?_⟩
  obtain ⟨length, h⟩ := h.resolve_left (by omega)
  refine ⟨length, fun same => ?_⟩
  obtain ⟨state, h⟩ := h.resolve_left (by omega)
  exact ⟨state, fun same => h.resolve_left (fun no => no (by rw [same]; exact Std.le_refl _))⟩

/-- Each city that has a kind of match is in the answer once, and no other city is. -/
@[rule "BR-017"]
theorem every_match_is_answered_once (query : String) (cities : List City) :
    ((search query cities).map (·.city)).Perm (cities.filter fun c => (kindOf query c.name).isSome) := by
  refine ((List.mergeSort_perm _ _).map _).trans ?_
  induction cities with
  | nil => simp
  | cons c rest ih =>
    cases k : kindOf query c.name <;> simp [k, ih]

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

/-- At most 2% above the cheapest, without rounding. -/
def fair (cheapest price : Nat) : Bool := decide (100 * price ≤ 102 * cheapest)

def lowerOffer (a b : Offer) : Bool := decide (a.price < b.price)

def nearer (a b : Offer) : Bool :=
  decide (a.distance < b.distance) || (a.distance == b.distance && decide (a.price < b.price))

/-- `select`. -/
def select (resolved : List Offer) (radius : Nat) : Option Offer :=
  match best lowerOffer resolved with
  | none => none
  | some low =>
    best nearer ((resolved.filter fun o => fair low.price o.price).filter fun o =>
      decide (o.distance ≤ radius))

/-- What the driver gets. -/
def recommend (all : List Offer) (radius : Nat) : Option Offer := select ((candidates all).filter (·.found)) radius

/-- At most eight addresses are asked, and no station left out is cheaper than one of them. -/
@[rule "BR-028"]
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

/-- A station that may be recommended: asked, found, inside the radius and at most 2% above every other that was
found. -/
def Fit (all : List Offer) (radius : Nat) (o : Offer) : Prop :=
  o ∈ candidates all ∧ o.found = true ∧ o.distance ≤ radius ∧
    ∀ x ∈ candidates all, x.found = true → 100 * o.price ≤ 102 * x.price

/-- `select` keeps exactly the stations that fit. -/
theorem kept_iff (all : List Offer) (radius : Nat) (low : Offer)
    (is : best lowerOffer ((candidates all).filter (·.found)) = some low) (o : Offer) :
    o ∈ (((candidates all).filter (·.found)).filter fun o => fair low.price o.price).filter
        (fun o => decide (o.distance ≤ radius)) ↔ Fit all radius o := by
  obtain ⟨lowIn, lowest⟩ := best_spec lowerOffer (by simp [lowerOffer]; omega) (by simp [lowerOffer]; omega) _ low is
  have low' := List.mem_filter.1 lowIn
  simp only [List.mem_filter, fair, decide_eq_true_eq, Fit]
  constructor
  · rintro ⟨⟨⟨asked, found⟩, cheap⟩, near⟩
    refine ⟨asked, found, near, fun x hx fx => ?_⟩
    have := lowest x (List.mem_filter.2 ⟨hx, fx⟩)
    simp [lowerOffer] at this
    omega
  · rintro ⟨asked, found, near, cheap⟩
    exact ⟨⟨⟨asked, found⟩, cheap low low'.1 low'.2⟩, near⟩

/-- The recommended station fits. Of the others that fit, none is nearer, and none at the same distance is cheaper. -/
@[rule "BR-028"]
theorem the_nearest_station_of_the_cheap_ones_is_recommended (all : List Offer) (radius : Nat) (r : Offer)
    (h : recommend all radius = some r) :
    Fit all radius r ∧ ∀ o, Fit all radius o →
      r.distance < o.distance ∨ (r.distance = o.distance ∧ r.price ≤ o.price) := by
  unfold recommend select at h
  split at h
  · simp at h
  · rename_i low is
    obtain ⟨inside, most⟩ := best_spec nearer (by simp [nearer]; omega) (by simp [nearer]; omega) _ r h
    refine ⟨(kept_iff all radius low is r).1 inside, fun o fits => ?_⟩
    have := most o ((kept_iff all radius low is o).2 fits)
    simp [nearer] at this
    omega

/-- No answer means that no station fits, and a station that fits always gives an answer. -/
@[rule "BR-028"]
theorem without_a_station_that_fits_nothing_is_recommended (all : List Offer) (radius : Nat) :
    recommend all radius = none ↔ ∀ o, ¬ Fit all radius o := by
  unfold recommend select
  split
  · rename_i none_
    have empty := (best_none lowerOffer _).1 none_
    refine ⟨fun _ o fits => ?_, fun _ => rfl⟩
    have : o ∈ (candidates all).filter (·.found) := List.mem_filter.2 ⟨fits.1, fits.2.1⟩
    simp [empty] at this
  · rename_i low is
    rw [best_none]
    constructor
    · intro empty o fits
      have := (kept_iff all radius low is o).2 fits
      rw [empty] at this
      simp at this
    · intro nobody
      exact List.eq_nil_iff_forall_not_mem.2 fun o ho => nobody o ((kept_iff all radius low is o).1 ho)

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

def Found.json (f : Found) : Json := Json.arr #[f.city.state, f.city.name, f.kind.code]

def searchCases : Array Json :=
  let cities : List City :=
    [ ⟨"SP", "São Paulo"⟩, ⟨"RN", "São Paulo do Potengi"⟩, ⟨"AM", "São Paulo de Olivença"⟩, ⟨"SP", "São Pedro"⟩,
      ⟨"BA", "Paulo Afonso"⟩, ⟨"PE", "Paulista"⟩, ⟨"PB", "Paulista"⟩, ⟨"PR", "Palotina"⟩, ⟨"RJ", "NITEROI"⟩,
      ⟨"RJ", "Niterói"⟩, ⟨"RS", "Bom Jesus"⟩, ⟨"SC", "Bom Jesus"⟩, ⟨"PI", "Bom Jesus"⟩, ⟨"BA", "Bom Jesus da Lapa"⟩,
      ⟨"RJ", "Bom Jesus do Itabapoana"⟩, ⟨"SC", "Bom Jesus do Oeste"⟩, ⟨"MG", "Bom Jesus do Galho"⟩,
      ⟨"RO", "Ji-Paraná"⟩, ⟨"RN", "Paraná"⟩, ⟨"PB", "Olho d'Água"⟩, ⟨"RN", "Olho-d'Água do Borges"⟩,
      ⟨"SP", "Santa Bárbara d'Oeste"⟩, ⟨"MG", "Conceição das Alagoas"⟩, ⟨"AC", "Acrelândia"⟩, ⟨"SP", "Assis"⟩ ]
  let texts := [ "sao paulo", "SÃO PAULO", "são", "sa", " sao ", "a", "  a ", "as", "bom jesus", "bom jezus",
    "bon jesu", "bom jesus do", "bomjesus", "jesus", "ji parana", "ji-paraná", "ji", "parana", "paranaa", "prana",
    "olho dagua", "olho d'agua", "OLHO-D'ÁGUA", "san paolo", "sao paulo do potengy", "paulo", "paul", "oeste",
    "d'oeste", "niteroi", "niterói", "teroi", "conceicao", "conceiçao", "çao", "xx", "" ]
  let rows := texts.flatMap fun text => [cities, cities.reverse].map fun list => (text, list)
  (rows.map fun (text, list) =>
    vector (Json.mkObj
        [("query", text), ("cities", Json.arr (list.map fun c => Json.arr #[c.state, c.name]).toArray)])
      (Json.arr ((search text list).map (·.json)).toArray)).toArray

def Offer.json (o : Offer) : Json :=
  Json.mkObj [("id", o.id), ("price", o.price), ("distance", o.distance), ("found", o.found)]

def nearestCases : Array Json :=
  let ask (all : List Offer) (radius : Nat) :=
    vector (Json.mkObj [("offers", Json.arr (all.map (·.json)).toArray), ("radius", radius)])
      (Json.mkObj <| [("asked", toJson ((candidates all).map (·.id)))] ++
        optional "best" ((recommend all radius).map (·.id)))
  let row (n : Nat) (price : Nat → Nat) (distance : Nat → Nat) : List Offer :=
    (List.range n).map fun i => ⟨i + 1, price i, distance i, true⟩
  let pairs := ([588, 589, 590, 600, 601, 602, 612].flatMap fun p => [1, 9, 10, 11].map fun d =>
      ask [⟨1, 589, 9, true⟩, ⟨2, p, d, true⟩] 10) ++
    -- The limit of R$ 5.00 is exactly R$ 5.10; the one of R$ 5.89 is R$ 6.0078.
    [500, 509, 510, 511].flatMap fun p => [1, 5].map fun d => ask [⟨1, 500, 4, true⟩, ⟨2, p, d, true⟩] 5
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
    ⟨"core/city-search", ["BR-017"], searchCases⟩,
    ⟨"core/nearest-station", ["BR-028"], nearestCases⟩,
    ⟨"core/geocode-pace", ["BR-021"], paceCases⟩,
    ⟨"core/garage", ["BR-027"], garageCases⟩ ]

end Abastevo.CoreApp

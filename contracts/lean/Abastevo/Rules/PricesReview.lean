import Abastevo.Kernel.Contract

/-! The review of a survey week and the acceptance of a held one (`docs/backend/anp-ingestion.md`, B-BR-SOURCE-06 to
12 and B-BR-HIST-03). Shares are exact here, in hundredths, and floats in the code: the cases stand on each limit. -/

namespace Abastevo.PricesReview

open Lean (Json toJson)

/-- Every reason of `domain.Holds`, and one that no list has. -/
inductive Hold
  | unknownAddress | unreadableFormat | noWeekLinks | periodChanged | twoStationFiles | fileMissing | notImported
  | surveyLate | sourceGone | missingColumn | ambiguousColumn | sheetsDiffer | summaryFile | otherWeek | otherTitle
  | dateOrder | unitMismatch | ambiguousProduct | priceRange | empty | quarantineShare | rowDrop | productGone
  | priceJump | statesMissing | citiesDrop | citiesUnknown | unlisted
  deriving DecidableEq, Repr

namespace Hold
def all : List Hold :=
  [unknownAddress, unreadableFormat, noWeekLinks, periodChanged, twoStationFiles, fileMissing, notImported, surveyLate,
   sourceGone, missingColumn, ambiguousColumn, sheetsDiffer, summaryFile, otherWeek, otherTitle, dateOrder,
   unitMismatch, ambiguousProduct, priceRange, empty, quarantineShare, rowDrop, productGone, priceJump, statesMissing,
   citiesDrop, citiesUnknown, unlisted]

def code : Hold → String
  | unknownAddress => "unknown-address" | unreadableFormat => "unreadable-format" | noWeekLinks => "no-week-links"
  | periodChanged => "period-changed" | twoStationFiles => "two-station-files" | fileMissing => "file-missing"
  | notImported => "listed-not-imported" | surveyLate => "survey-late" | sourceGone => "source-gone"
  | missingColumn => "missing-column" | ambiguousColumn => "ambiguous-column" | sheetsDiffer => "sheets-differ"
  | summaryFile => "summary-instead-of-stations" | otherWeek => "other-week" | otherTitle => "title-other-week"
  | dateOrder => "date-order" | unitMismatch => "unit-mismatch" | ambiguousProduct => "ambiguous-product"
  | priceRange => "price-range" | empty => "empty" | quarantineShare => "quarantine-share" | rowDrop => "row-drop"
  | productGone => "product-gone" | priceJump => "price-jump" | statesMissing => "states-missing"
  | citiesDrop => "cities-drop" | citiesUnknown => "cities-unknown" | unlisted => "a-reason-in-no-list"

/-- What a person may accept: the file is of the week and its meaning is certain. -/
def acceptable : Hold → Bool
  | periodChanged | otherTitle | ambiguousProduct | priceRange | quarantineShare | rowDrop | productGone | priceJump
  | statesMissing | citiesDrop | citiesUnknown => true
  | _ => false
end Hold

/-! ### The content of a week -/

/-- Strictly more than so many hundredths: a limit that is met exactly passes. -/
def over (part whole share : Nat) : Bool := decide (whole * share < part * 100)

def under (part whole share : Nat) : Bool := decide (part * 100 < whole * share)

structure Fuel where
  rows : Nat
  baseRows : Nat
  unlisted : Nat := 0
  median : Nat := 6000
  baseMedian : Nat := 6000
  /-- Stations of both weeks, and the median of new over old in thousandths. -/
  pairs : Nat := 0
  ratio : Nat := 1000
  deriving DecidableEq, Repr

def Fuel.size (f : Fuel) : Nat := f.rows + f.unlisted

/-- The price moved more than a quarter, up or down. -/
def Fuel.moved (f : Fuel) : Bool :=
  if 100 ≤ f.pairs ∧ 0 < f.ratio then decide (1250 < f.ratio ∨ f.ratio < 750)
  else if 100 ≤ f.rows ∧ 100 ≤ f.baseRows ∧ 0 < f.baseMedian then
    decide (5 * f.baseMedian < 4 * f.median ∨ 4 * f.median < 3 * f.baseMedian)
  else false

def Fuel.shrank (f : Fuel) : Bool := decide (100 ≤ f.baseRows) && under f.size f.baseRows 40

/-- Under 5% of the older week, as natural gas, and at least a tenth of it is left. -/
def Fuel.smallAndLeft (f : Fuel) (week : Nat) : Bool := under f.baseRows week 5 && !under f.size f.baseRows 10

structure Coverage where
  rows : Nat
  unknown : Nat := 0
  cities : Nat
  states : List (String × Nat) := []
  deriving DecidableEq, Repr

/-- The rows that a state has in a week; a state that is not there has none. -/
def Coverage.of (c : Coverage) (state : String) : Nat := ((c.states.find? (·.1 = state)).map (·.2)).getD 0

/-- Rows set aside, by what is wrong with them. -/
structure Aside where
  outside : Nat := 0
  dateOrder : Nat := 0
  unit : Nat := 0
  ambiguous : Nat := 0
  implausible : Nat := 0
  overRange : Nat := 0
  others : Nat := 0
  deriving DecidableEq, Repr

structure Facts where
  sheet : List Hold := []
  staged : Nat
  unlisted : Nat := 0
  aside : Aside := {}
  newFuel : Nat := 0
  hasBase : Bool := true
  baseRows : Nat
  fuels : List Fuel := []
  cities : Option Coverage := none
  baseCities : Option Coverage := none
  deriving DecidableEq, Repr

namespace Facts

/-- `fuelsKeepTheirSize`: a new label can only be a new fuel. -/
def fuelsKeep (f : Facts) : Bool :=
  f.hasBase && f.fuels.any (fun x => decide (100 ≤ x.baseRows)) &&
    f.fuels.all fun x => decide (x.baseRows < 100) || !under x.size x.baseRows 80

/-- The rows with a label in no list, when they count against the file. -/
def strange (f : Facts) : Nat := if f.fuelsKeep then 0 else f.newFuel

def Aside.sum (a : Aside) : Nat := a.outside + a.dateOrder + a.unit + a.ambiguous + a.implausible + a.overRange +
    a.others

def total (f : Facts) : Nat := f.staged + f.unlisted + Aside.sum f.aside + f.strange

/-- A group with a reason of its own leaves the general count. -/
def left (rows whole share : Nat) : Nat := if over rows whole share then 0 else rows

def rest (f : Facts) : Nat :=
  left f.aside.outside f.total 50 + left f.aside.dateOrder f.total 1 + left f.aside.unit f.total 1 +
    left f.aside.ambiguous f.total 1 + left (f.aside.implausible + f.aside.overRange) f.total 1 + f.aside.others +
    f.strange

/-- The states with ten prices or more in the older week and none now. -/
def missing (new old : Coverage) : List (String × Nat) := old.states.filter fun s => decide
    (10 ≤ s.2) && new.of s.1 == 0

def lost (new old : Coverage) : Nat := ((missing new old).map (·.2)).sum

def statesGone (f : Facts) : Bool :=
  match f.cities, f.baseCities with
  | some new, some old => over (lost new old) old.rows 1
  | _, _ => false

def citiesGone (f : Facts) : Bool :=
  match f.cities, f.baseCities with
  | some new, some old => decide (50 ≤ old.cities) && over (old.cities - new.cities) old.cities 30
  | _, _ => false

def citiesUnknown (f : Facts) : Bool :=
  match f.cities with
  | some new => decide (100 ≤ new.rows + new.unknown) && over new.unknown (new.rows + new.unknown) 2
  | none => false

def fuelGone (f : Facts) : Bool := f.fuels.any fun x => x.shrank && !x.smallAndLeft f.baseRows

/-- The checks of the values, and then of the content, in the order in which they are told. -/
def checks (f : Facts) : List (Hold × Bool) :=
  [(.otherWeek, over f.aside.outside f.total 50), (.dateOrder, over f.aside.dateOrder f.total 1),
   (.unitMismatch, over f.aside.unit f.total 1), (.ambiguousProduct, over f.aside.ambiguous f.total 1),
   (.priceRange, over (f.aside.implausible + f.aside.overRange) f.total 1), (.quarantineShare,
     over f.rest f.total 1)] ++
  if f.staged = 0 then [] else
    [(.rowDrop, f.hasBase && over (f.baseRows - f.staged) f.baseRows 20), (.productGone, f.fuelGone),
     (.priceJump, f.fuels.any Fuel.moved), (.citiesUnknown, f.citiesUnknown), (.statesMissing, f.statesGone),
     (.citiesDrop, f.citiesGone)]

def add (seen : List Hold) (c : Hold) : List Hold := if c ∈ seen then seen else seen ++ [c]

def seen (f : Facts) : List Hold := ((f.checks.filter (·.2)).map (·.1)).foldl add f.sheet

/-- `ReviewWeek`: every reason against the week. An empty week is told unless its reason is already there. -/
def findings (f : Facts) : List Hold :=
  if f.staged = 0 ∧ f.seen.all Hold.acceptable then add f.seen .empty else f.seen

def publish (f : Facts) : Bool := f.findings.isEmpty

def lessCoverage (f : Facts) : Bool :=
  (f.fuels.any fun x => x.shrank && x.smallAndLeft f.baseRows) ||
    match f.cities, f.baseCities with
    | some new, some old => decide (0 < lost new old)
    | _, _ => false

def notices (f : Facts) : List String :=
  (if 0 < f.newFuel ∧ f.fuelsKeep then ["new-product"] else []) ++
    if f.publish ∧ f.lessCoverage then ["less-coverage"] else []

end Facts

open Facts

theorem mem_add (l : List Hold) (c x : Hold) : x ∈ add l c ↔ x ∈ l ∨ x = c := by
  unfold add; split
  · next h => exact ⟨.inl, fun | .inl m => m | .inr e => e ▸ h⟩
  · simp

theorem mem_adds (new l : List Hold) (x : Hold) : x ∈ new.foldl add l ↔ x ∈ l ∨ x ∈ new := by
  induction new generalizing l with
  | nil => simp
  | cons c rest ih => simp only [List.foldl_cons, ih, mem_add, List.mem_cons, or_assoc]

theorem mem_seen (f : Facts) (x : Hold) : x ∈ f.seen ↔ x ∈ f.sheet ∨ (x, true) ∈ f.checks := by
  simp only [seen, mem_adds, List.mem_map, List.mem_filter]
  constructor
  · rintro (h | ⟨⟨a, b⟩, ⟨m, t⟩, e⟩)
    · exact .inl h
    · simp only at t e; subst e; subst t; exact .inr m
  · rintro (h | h)
    · exact .inl h
    · exact .inr ⟨(x, true), ⟨h, rfl⟩, rfl⟩

theorem seen_is_found (f : Facts) (x : Hold) (h : x ∈ f.seen) : x ∈ f.findings := by
  unfold findings; split
  · exact (mem_add _ _ _).2 (.inl h)
  · exact h

theorem a_reason_holds (f : Facts) (x : Hold) (h : x ∈ f.findings) : f.publish = false := by
  unfold publish
  cases e : f.findings with
  | nil => rw [e] at h; cases h
  | cons a l => rfl

theorem check_holds (f : Facts) (x : Hold) (h : (x, true) ∈ f.checks) : x ∈ f.findings ∧ f.publish = false :=
  have m := seen_is_found f x ((mem_seen f x).2 (.inr h))
  ⟨m, a_reason_holds f x m⟩

/-- What the file itself showed against it always holds the week. -/
@[rule "B-BR-SOURCE-06"]
theorem what_the_file_showed_holds_it (f : Facts) (x : Hold) (h : x ∈ f.sheet) :
    x ∈ f.findings ∧ f.publish = false :=
  have m := seen_is_found f x ((mem_seen f x).2 (.inl h))
  ⟨m, a_reason_holds f x m⟩

/-- A week without one usable row is never published, whatever else is true of it. -/
@[rule "B-BR-SOURCE-06"]
theorem an_empty_week_is_never_published (f : Facts) (h : f.staged = 0) : f.publish = false := by
  by_cases a : f.seen.all Hold.acceptable
  · refine a_reason_holds f .empty ?_
    simp only [findings, h, a, and_self, ite_true]; exact (mem_add _ _ _).2 (.inr rfl)
  · have n : f.seen ≠ [] := by intro e; simp [e] at a
    obtain ⟨x, l, e⟩ := List.exists_cons_of_ne_nil n
    exact a_reason_holds f x (seen_is_found f x (e ▸ List.mem_cons_self))

/-- Over 20% fewer rows than the published sheet holds the week. -/
@[rule "B-BR-SOURCE-06"]
theorem a_fifth_fewer_rows_is_the_limit (f : Facts) (b : f.hasBase = true) (s : 0 < f.staged)
    (h : f.staged * 100 < f.baseRows * 80) : .rowDrop ∈ f.findings ∧ f.publish = false := by
  refine check_holds f .rowDrop ?_
  have : f.staged ≠ 0 := by omega
  have o : over (f.baseRows - f.staged) f.baseRows 20 = true := by simp only [over, decide_eq_true_eq]; omega
  simp [checks, this, b, o]

/-- At exactly 20% fewer rows, or more rows, that check says nothing. -/
@[rule "B-BR-SOURCE-06"]
theorem a_drop_of_a_fifth_is_not_told (f : Facts) (n : Hold.rowDrop ∉ f.sheet) (h : f.baseRows * 80 ≤ f.staged * 100) :
    .rowDrop ∉ f.findings := by
  have o : over (f.baseRows - f.staged) f.baseRows 20 = false := by simp only [over, decide_eq_false_iff_not]; omega
  have m : Hold.rowDrop ∉ f.seen := by
    rw [mem_seen]; rintro (h | h)
    · exact n h
    · by_cases s : f.staged = 0 <;> simp [checks, s, o] at h
  unfold findings; split
  · rw [mem_add]; rintro (h | h)
    · exact m h
    · cases h
  · exact m

theorem over_or_left (rows whole share : Nat) : over rows whole share = true ∨ left rows whole share = rows := by
  unfold left; cases over rows whole share <;> simp

/-- When more than 1% of the rows are unusable the week is held, whatever the mix of reasons is. Rows of another week
have their own limit, so here there are none. -/
@[rule "B-BR-SOURCE-06" "B-BR-SOURCE-09"]
theorem more_than_one_percent_of_unusable_rows_holds_the_week (f : Facts) (o : f.aside.outside = 0)
    (h : f.total < (Aside.sum f.aside + f.strange) * 100) : f.publish = false := by
  rcases over_or_left f.aside.dateOrder f.total 1 with a | a
  · exact (check_holds f .dateOrder (by simp [checks, a])).2
  rcases over_or_left f.aside.unit f.total 1 with b | b
  · exact (check_holds f .unitMismatch (by simp [checks, b])).2
  rcases over_or_left f.aside.ambiguous f.total 1 with c | c
  · exact (check_holds f .ambiguousProduct (by simp [checks, c])).2
  rcases over_or_left (f.aside.implausible + f.aside.overRange) f.total 1 with d | d
  · exact (check_holds f .priceRange (by simp [checks, d])).2
  have z : left f.aside.outside f.total 50 = 0 := by simp [left, o]
  have r : over f.rest f.total 1 = true := by
    simp only [over, decide_eq_true_eq, rest, z, a, b, c, d]
    simp only [Aside.sum, o] at h; omega
  exact (check_holds f .quarantineShare (by simp [checks, r])).2

/-- Each kind of mistake is told by its own name. -/
@[rule "B-BR-SOURCE-09"]
theorem each_mistake_has_its_name (f : Facts) :
    (f.total < f.aside.ambiguous * 100 → .ambiguousProduct ∈ f.findings) ∧
    (f.total < f.aside.unit * 100 → .unitMismatch ∈ f.findings) ∧
    (f.total < (f.aside.implausible + f.aside.overRange) * 100 → .priceRange ∈ f.findings) := by
  refine ⟨fun h => (check_holds f _ ?_).1, fun h => (check_holds f _ ?_).1, fun h => (check_holds f _ ?_).1⟩ <;>
    · have : over _ f.total 1 = true := decide_eq_true (by rw [Nat.mul_one]; exact h)
      simp [checks, this]

/-- A label in no list is left out of the count, and told, while every known fuel keeps 80% of its rows. -/
@[rule "B-BR-SOURCE-09"]
theorem a_new_fuel_is_told_and_does_not_count (f : Facts) (n : 0 < f.newFuel) (k : f.fuelsKeep = true) :
    "new-product" ∈ f.notices ∧ f.strange = 0 := by simp [notices, strange, n, k]

/-- When one known fuel kept under 80% of its rows, the strange label counts as unusable. -/
@[rule "B-BR-SOURCE-09"]
theorem a_label_beside_a_fuel_that_shrank_counts (f : Facts) (x : Fuel) (m : x ∈ f.fuels) (b : 100 ≤ x.baseRows)
    (s : x.size * 100 < x.baseRows * 80) : f.strange = f.newFuel ∧ "new-product" ∉ f.notices := by
  have k : f.fuelsKeep = false := by
    simp only [fuelsKeep, Bool.and_eq_false_iff]; right
    refine List.all_eq_false.2 ⟨x, m, ?_⟩
    have : ¬ x.baseRows < 100 := by omega
    simp [under, this, s]
  refine ⟨by simp [strange, k], ?_⟩
  by_cases p : f.publish = true ∧ f.lessCoverage = true <;> simp [notices, k, p]

/-- Without an older week nothing says that the label is a new fuel. -/
@[rule "B-BR-SOURCE-09"]
theorem without_an_older_week_a_strange_label_counts (f : Facts) (h : f.hasBase = false) : f.strange = f.newFuel := by
  simp [strange, fuelsKeep, h]

/-- More than half of all rows are of another day: the file is of another week. -/
@[rule "B-BR-SOURCE-08"]
theorem a_file_mostly_of_other_days_is_of_another_week (f : Facts) (h : f.total < f.aside.outside * 2) :
    .otherWeek ∈ f.findings ∧ f.publish = false := by
  refine check_holds f .otherWeek ?_
  have : over f.aside.outside f.total 50 = true := decide_eq_true (by omega)
  simp [checks, this]

/-- Dates that fit only with the month first are told as that. -/
@[rule "B-BR-SOURCE-08"]
theorem dates_with_the_month_first_hold_the_week (f : Facts) (h : f.total < f.aside.dateOrder * 100) :
    .dateOrder ∈ f.findings ∧ f.publish = false := by
  refine check_holds f .dateOrder ?_
  have : over f.aside.dateOrder f.total 1 = true := decide_eq_true (by omega)
  simp [checks, this]

/-- A fuel with 100 rows that keeps under 40% of them holds the week, unless it is a small one. -/
@[rule "B-BR-SOURCE-10"]
theorem a_fuel_that_lost_most_of_its_rows_holds_the_week (f : Facts) (s : f.staged ≠ 0) (x : Fuel) (m : x ∈ f.fuels)
    (b : 100 ≤ x.baseRows) (h : x.size * 100 < x.baseRows * 40) (big : f.baseRows * 5 ≤ x.baseRows * 100) :
    .productGone ∈ f.findings ∧ f.publish = false := by
  refine check_holds f .productGone ?_
  have g : f.fuelGone = true := List.any_eq_true.2 ⟨x, m, by
    have : ¬ x.baseRows * 100 < f.baseRows * 5 := by omega
    simp [Fuel.shrank, Fuel.smallAndLeft, under, b, h, this]⟩
  simp [checks, s, g]

/-- A small fuel too, when under 10% of its rows are left. -/
@[rule "B-BR-SOURCE-10"]
theorem a_small_fuel_that_is_nearly_gone_holds_the_week (f : Facts) (s : f.staged ≠ 0) (x : Fuel) (m : x ∈ f.fuels)
    (b : 100 ≤ x.baseRows) (h : x.size * 100 < x.baseRows * 10) :
    .productGone ∈ f.findings ∧ f.publish = false := by
  refine check_holds f .productGone ?_
  have g : f.fuelGone = true := List.any_eq_true.2 ⟨x, m, by
    have : x.size * 100 < x.baseRows * 40 := by omega
    simp [Fuel.shrank, Fuel.smallAndLeft, under, b, h, this]⟩
  simp [checks, s, g]

/-- In the stations of both weeks the median change may be a quarter, not more. -/
@[rule "B-BR-SOURCE-10"]
theorem a_price_that_moved_more_than_a_quarter_holds_the_week (f : Facts) (s : f.staged ≠ 0) (x : Fuel)
    (m : x ∈ f.fuels)
    (p : 100 ≤ x.pairs) (z : 0 < x.ratio) (h : 1250 < x.ratio ∨ x.ratio < 750) :
    .priceJump ∈ f.findings ∧ f.publish = false := by
  refine check_holds f .priceJump ?_
  have g : f.fuels.any Fuel.moved = true := List.any_eq_true.2 ⟨x, m, by simp [Fuel.moved, p, z, h]⟩
  simp [checks, s, g]

/-- With fewer than 100 rows on the older side a fuel is not compared. -/
@[rule "B-BR-SOURCE-10"]
theorem a_small_older_week_says_nothing_of_a_fuel (x : Fuel) (b : x.baseRows < 100) (p : x.pairs < 100) :
    x.shrank = false ∧ x.moved = false := by
  have h₁ : ¬ 100 ≤ x.baseRows := by omega
  have h₂ : ¬ 100 ≤ x.pairs := by omega
  simp [Fuel.shrank, Fuel.moved, h₁, h₂]

/-- States with over 1% of the older prices and none now hold the week; so do 30% fewer cities and 2% unknown ones. -/
@[rule "B-BR-SOURCE-10"]
theorem places_that_are_gone_hold_the_week (f : Facts) (s : f.staged ≠ 0) (new old : Coverage) (c : f.cities = some new)
    (b : f.baseCities = some old) :
    (old.rows < lost new old * 100 → .statesMissing ∈ f.findings) ∧
    (50 ≤ old.cities → new.cities * 100 < old.cities * 70 → .citiesDrop ∈ f.findings) ∧
    (100 ≤ new.rows + new.unknown → (new.rows + new.unknown) * 2 < new.unknown * 100 → .citiesUnknown ∈ f.findings) :=
      by
  refine ⟨fun h => (check_holds f _ ?_).1, fun n h => (check_holds f _ ?_).1, fun n h => (check_holds f _ ?_).1⟩
  · have : f.statesGone = true := by simp only [statesGone, c, b, over, decide_eq_true_eq]; omega
    simp [checks, s, this]
  · have : f.citiesGone = true := by
      simp only [citiesGone, c, b, over, n, decide_true, Bool.true_and, decide_eq_true_eq]; omega
    simp [checks, s, this]
  · have : f.citiesUnknown = true := by simp [Facts.citiesUnknown, c, over, n, h]
    simp [checks, s, this]

/-- The whole decision: a week is published only when no check speaks and one row can be used. -/
@[rule "B-BR-SOURCE-10"]
theorem published_exactly_when_nothing_speaks_against_it (f : Facts) :
    f.publish = true ↔ f.sheet = [] ∧ 0 < f.staged ∧ ∀ c ∈ f.checks, c.2 = false := by
  constructor
  · intro h
    refine ⟨?_, ?_, ?_⟩
    · cases e : f.sheet with
      | nil => rfl
      | cons x l => have := (what_the_file_showed_holds_it f x (by simp [e])).2; simp [h] at this
    · by_cases s : f.staged = 0
      · simp [an_empty_week_is_never_published f s] at h
      · omega
    · rintro ⟨x, b⟩ m
      cases b with
      | false => rfl
      | true => have := (check_holds f x m).2; simp [h] at this
  · rintro ⟨e, s, n⟩
    have none : f.seen = [] := by
      refine List.eq_nil_iff_forall_not_mem.2 fun x m => ?_
      rcases (mem_seen f x).1 m with h | h
      · simp [e] at h
      · simpa using n _ h
    have : f.staged ≠ 0 := by omega
    simp [publish, findings, none, this]

/-- Few rows of a small fuel, or a small state without prices, only name what is missing. -/
@[rule "B-BR-SOURCE-10"]
theorem a_published_week_names_what_it_lacks (f : Facts) (p : f.publish = true) (h : f.lessCoverage = true) :
    "less-coverage" ∈ f.notices := by simp [notices, p, h]

/-- Rows of sellers out of the directory never make a file unusable: more of them only widen the whole. -/
@[rule "B-BR-HIST-03"]
theorem unlisted_rows_never_count_as_unusable (f : Facts) (n : Nat) (rows share : Nat) (h : over rows f.total share =
    false) :
    over rows ({ f with unlisted := f.unlisted + n } : Facts).total share = false := by
  have k : ({ f with unlisted := f.unlisted + n } : Facts).strange = f.strange := rfl
  have e : ({ f with unlisted := f.unlisted + n } : Facts).total = f.total + n := by simp only [total, k]; omega
  simp only [over, decide_eq_false_iff_not, e] at *
  have := Nat.mul_le_mul_right share (Nat.le_add_right f.total n); omega

/-- And they are never enough to publish a week. -/
@[rule "B-BR-HIST-03"]
theorem unlisted_rows_alone_publish_nothing (f : Facts) (h : f.staged = 0) (n : Nat) :
    ({ f with unlisted := n } : Facts).publish = false := an_empty_week_is_never_published _ h

/-! ### The acceptance of a held week -/

inductive Answer | accepted | never | others
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | accepted => "accepted" | never => "never" | others => "others"

/-- `CheckAcceptance`: the reasons of the refusal against the named ones, in any order and any number of times. -/
def check (found named : List Hold) : Answer :=
  if found = [] then .others
  else if found.any (fun c => !c.acceptable) then .never
  else if found.all (· ∈ named) && named.all (· ∈ found) then .accepted
  else .others

/-- `Covers`: the accepted reasons let the same bytes pass. -/
def covers (accepted found : List Hold) : Bool := !found.isEmpty && found.all fun c => c.acceptable && decide
    (c ∈ accepted)

/-- An acceptance names every reason that was shown, no other one, and none that can never be accepted. -/
@[rule "B-BR-SOURCE-12"]
theorem accepted_means_every_shown_reason_and_no_other (found named : List Hold) :
    check found named = .accepted ↔
      found ≠ [] ∧ (∀ c ∈ found, c.acceptable = true) ∧ ∀ c, c ∈ found ↔ c ∈ named := by
  unfold check
  by_cases e : found = []
  · simp [e]
  by_cases a : found.any (fun c => !c.acceptable) = true
  · obtain ⟨x, m, n⟩ := List.any_eq_true.1 a
    rw [ite_eq_right e, ite_eq_left a]
    refine ⟨fun h => (by cases h), fun ⟨_, all, _⟩ => ?_⟩
    simp [all x m] at n
  · have all : ∀ c ∈ found, c.acceptable = true := fun c m => by
      cases h : c.acceptable with
      | true => rfl
      | false => exact absurd (List.any_eq_true.2 ⟨c, m, by simp [h]⟩) a
    rw [ite_eq_right e, ite_eq_right a]
    have same : (found.all (· ∈ named) && named.all (· ∈ found)) = true ↔ ∀ c, c ∈ found ↔ c ∈ named := by
      simp only [Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq]
      exact ⟨fun s c => ⟨s.1 c, s.2 c⟩, fun s => ⟨fun c m => (s c).1 m, fun c m => (s c).2 m⟩⟩
    by_cases s : (found.all (· ∈ named) && named.all (· ∈ found)) = true
    · rw [ite_eq_left s]; exact ⟨fun _ => ⟨e, all, same.1 s⟩, fun _ => rfl⟩
    · rw [ite_eq_right s]; exact ⟨fun h => (by cases h), fun h => absurd (same.2 h.2.2) s⟩

/-- A file whose meaning is not certain can never be accepted, whatever is named with it. -/
@[rule "B-BR-SOURCE-12"]
theorem an_uncertain_file_is_never_accepted (c : Hold) (found named : List Hold) (m : c ∈ found)
    (h : c ∈ [Hold.unreadableFormat, .missingColumn, .ambiguousColumn, .sheetsDiffer, .summaryFile, .otherWeek,
      .dateOrder, .unitMismatch, .empty]) : check found named = .never ∧ covers named found = false := by
  have n : c.acceptable = false := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at h
    rcases h with h | h | h | h | h | h | h | h | h <;> subst h <;> rfl
  have e : found ≠ [] := List.ne_nil_of_mem m
  have a : found.any (fun c => !c.acceptable) = true := List.any_eq_true.2 ⟨c, m, by simp [n]⟩
  refine ⟨by simp [check, e, a], ?_⟩
  simp only [covers, Bool.and_eq_false_iff]; right
  exact List.all_eq_false.2 ⟨c, m, by simp [n]⟩

/-- A reason that nobody saw holds the week again. -/
@[rule "B-BR-SOURCE-12"]
theorem a_reason_nobody_saw_holds_again (accepted found : List Hold) (c : Hold) (m : c ∈ found) (h : c ∉ accepted) :
    covers accepted found = false := by
  simp only [covers, Bool.and_eq_false_iff]; right
  exact List.all_eq_false.2 ⟨c, m, by simp [h]⟩

/-- What was accepted lets the same bytes in. -/
@[rule "B-BR-SOURCE-12"]
theorem the_accepted_file_enters (found named : List Hold) (h : check found named = .accepted) :
    covers named found = true := by
  obtain ⟨e, a, s⟩ := (accepted_means_every_shown_reason_and_no_other found named).1 h
  simp only [covers, Bool.and_eq_true, List.all_eq_true, decide_eq_true_eq]
  refine ⟨by cases found with | nil => exact absurd rfl e | cons => rfl, fun c m => ⟨a c m, (s c).1 m⟩⟩

/-! ### Cases for the code -/

def codes (l : List Hold) : Json := toJson (l.map Hold.code)

def coverageJson (c : Coverage) : Json :=
  Json.mkObj [("rows", c.rows), ("unknown", c.unknown), ("cities", c.cities),
    ("states", Json.mkObj (c.states.map fun s => (s.1, toJson s.2)))]

def factsJson (f : Facts) : Json :=
  let a := f.aside
  Json.mkObj [("sheet", codes f.sheet), ("staged", f.staged), ("unlisted", f.unlisted),
    ("aside", Json.mkObj [("outside-window", a.outside), ("date-order", a.dateOrder), ("unit-mismatch", a.unit),
      ("ambiguous-product", a.ambiguous), ("implausible-price", a.implausible), ("over-range", a.overRange),
      ("bad-cnpj", a.others)]),
    ("new_fuel", f.newFuel), ("has_base", f.hasBase), ("base_rows", f.baseRows),
    ("fuels", toJson (f.fuels.map fun x => [x.rows, x.baseRows, x.unlisted, x.median, x.baseMedian, x.pairs, x.ratio])),
    ("cities", (f.cities.map coverageJson).getD Json.null),
    ("base_cities", (f.baseCities.map coverageJson).getD Json.null)]

def weekCase (f : Facts) : Json :=
  vector (factsJson f) (Json.mkObj [("publish", f.publish), ("codes", codes f.findings), ("notices", toJson f.notices)])

/-- An ordinary week: two large fuels and one small one, compared with the week before. -/
def plain : Facts :=
  { staged := 9900, baseRows := 10000,
    fuels := [⟨5000, 5000, 0, 6000, 6000, 4000, 1000⟩, ⟨4500, 4600, 0, 6000, 6000, 90, 1000⟩, ⟨400, 400, 0, 5000,
      5000, 0, 0⟩],
    cities := some ⟨9900, 0, 100, [("SP", 5000), ("RJ", 4800), ("AC", 100)]⟩,
    baseCities := some ⟨10000, 0, 100, [("SP", 5000), ("RJ", 4891), ("AC", 100), ("AP", 9)]⟩ }

def asides (staged : Nat) : List Facts :=
  let whole (a : Aside) := { plain with staged := staged, aside := a, baseRows := staged }
  [whole {}] ++ [1, 9, 10, 11, 20].flatMap (fun n =>
    [whole { dateOrder := n }, whole { unit := n }, whole { ambiguous := n }, whole { implausible := n },
     whole { overRange := n }, whole { others := n }, whole { outside := n }]) ++
  [whole { implausible := 6, overRange := 5 }, whole { implausible := 5, overRange := 5 },
   whole { dateOrder := 6, unit := 5 }, whole { dateOrder := 11, unit := 5, others := 6 },
   whole { dateOrder := 11, unit := 11, ambiguous := 11, implausible := 11, others := 11, outside := 11 },
   whole { outside := staged - 1 }, whole { outside := staged }, whole { outside := staged + 1 },
   whole { outside := staged + 1, others := 1 }, whole { outside := staged + 1, dateOrder := staged }]

def newFuels : List Facts :=
  [0, 1, 10, 11, 500].flatMap fun n =>
    [{ plain with newFuel := n }, { plain with newFuel := n, hasBase := false },
     { plain with newFuel := n, fuels := [] },
     { plain with newFuel := n, fuels := [⟨80, 100, 0, 6000, 6000, 0, 0⟩] },
     { plain with newFuel := n, fuels := [⟨79, 100, 0, 6000, 6000, 0, 0⟩] },
     { plain with newFuel := n, fuels := [⟨79, 100, 1, 6000, 6000, 0, 0⟩] },
     { plain with newFuel := n, fuels := [⟨1, 99, 0, 6000, 6000, 0, 0⟩] },
     { plain with newFuel := n, fuels := [⟨1, 99, 0, 6000, 6000, 0, 0⟩, ⟨80, 100, 0, 6000, 6000, 0, 0⟩] },
     { plain with newFuel := n, staged := 989, baseRows := 989, fuels := [⟨79, 100, 0, 6000, 6000, 0, 0⟩] }]

def sizes : List Facts :=
  ([7999, 8000, 8001, 12000].map fun n => { plain with staged := n }) ++
  [{ plain with staged := 1, hasBase := false }, { plain with staged := 1, baseRows := 0, hasBase := false }] ++
  ([39, 40, 41, 100].flatMap fun n => [{ plain with fuels := [⟨n, 100, 0, 6000, 6000, 0, 0⟩] },
    { plain with fuels := [⟨n - 5, 100, 5, 6000, 6000, 0, 0⟩] },
    { plain with fuels := [⟨n, 100, 0, 6000, 6000, 0, 0⟩], baseRows := 2000, staged := 2000 },
    { plain with fuels := [⟨n, 100, 0, 6000, 6000, 0, 0⟩], baseRows := 2001, staged := 2001 }]) ++
  ([0, 9, 10, 11].map fun n => { plain with fuels := [⟨n, 100, 0, 6000, 6000, 0, 0⟩] }) ++
  [{ plain with fuels := [⟨0, 99, 0, 6000, 6000, 0, 0⟩] }, { plain with fuels := [⟨0, 600, 0, 6000, 6000, 0, 0⟩, ⟨0,
   100, 0, 1, 1, 0, 0⟩] }]

def prices : List Facts :=
  ([749, 750, 751, 1249, 1250, 1251, 0].flatMap fun r => [99, 100, 101].map fun p =>
    { plain with fuels := [⟨5000, 5000, 0, 6000, 6000, p, r⟩] }) ++
  ([4499, 4500, 7500, 7501].flatMap fun m => [(100, 100), (99, 100), (100, 99), (300, 300)].map fun (n, b) =>
    { plain with fuels := [⟨n, b, 0, m, 6000, 0, 1000⟩] }) ++
  [{ plain with fuels := [⟨300, 300, 0, 9000, 0, 0, 1000⟩] }, { plain with fuels := [⟨300, 300, 0, 9000, 6000, 100,
   1000⟩] },
   { plain with fuels := [⟨10, 100, 0, 9000, 6000, 100, 1300⟩] }]

def places : List Facts :=
  let old : Coverage := ⟨1000, 0, 100, [("SP", 900), ("AC", 10), ("AP", 11), ("RR", 9)]⟩
  let both (new : Coverage) (o : Coverage) := { plain with cities := some new, baseCities := some o }
  ([⟨900, 0, 100, [("SP", 900), ("AP", 5)]⟩, ⟨900, 0, 100, [("SP", 900), ("AC", 5)]⟩, ⟨900, 0, 100, [("SP", 900)]⟩,
    ⟨900, 0, 100, [("SP", 900), ("AC", 1), ("AP", 1)]⟩, ⟨900, 0, 100, []⟩, ⟨900, 0, 70, [("SP", 900), ("AC", 1),
      ("AP", 1)]⟩,
    ⟨900, 0, 69, [("SP", 900), ("AC", 1), ("AP", 1)]⟩, ⟨900, 0, 170, [("SP", 900), ("AC", 1), ("AP", 1)]⟩,
    ⟨98, 2, 100, [("SP", 98), ("AC", 1), ("AP", 1)]⟩, ⟨97, 3, 100, [("SP", 98), ("AC", 1), ("AP", 1)]⟩,
    ⟨96, 3, 100, [("SP", 98), ("AC", 1), ("AP", 1)]⟩] : List Coverage).flatMap (fun new =>
      [both new old, { both new old with baseCities := none },
        { both new old with cities := none, baseCities := none }]) ++
  [both ⟨900, 0, 34, [("SP", 1)]⟩ ⟨900, 0, 49, [("SP", 1)]⟩, both ⟨900, 0, 35, [("SP", 1)]⟩ ⟨900, 0, 50, [("SP", 1)]⟩,
   both ⟨900, 0, 34, [("SP", 1)]⟩ ⟨900, 0, 50, [("SP", 1)]⟩]

def emptyWeeks : List Facts :=
  let none_ : Facts := { plain with staged := 0, aside := {} }
  [none_, { none_ with unlisted := 500 }, { none_ with aside := { outside := 9 } }, { none_ with aside := { others :=
    9 } },
   { none_ with aside := { unit := 9 } }, { none_ with sheet := [.missingColumn] },
     { none_ with sheet := [.otherTitle] },
   { none_ with sheet := [.empty] }, { none_ with sheet := [.unlisted] }, { none_ with newFuel := 9 }]

def files : List Facts := Hold.all.map (fun h => { plain with sheet := [h] }) ++
  [{ plain with sheet := [.otherTitle, .rowDrop], staged := 100 }, { plain with sheet := [.periodChanged,
   .ambiguousColumn] },
   { plain with unlisted := 5000, aside := { others := 140 } }, { plain with unlisted := 0, aside := { others := 140 }
     }]

def weekCases : Array Json :=
  ((asides 990 ++ newFuels ++ sizes ++ prices ++ places ++ emptyWeeks ++ files).map weekCase).toArray

def acceptCases : Array Json :=
  let one := Hold.all.flatMap fun h => [([h], [h]), ([h, .rowDrop], [.rowDrop, h]), ([h], [])]
  let more : List (List Hold × List Hold) :=
    [([], []), ([], [.rowDrop]), ([.rowDrop, .priceJump], [.rowDrop]), ([.rowDrop], [.rowDrop, .priceJump]),
     ([.rowDrop, .priceJump], [.priceJump, .rowDrop]), ([.rowDrop, .rowDrop], [.rowDrop]), ([.rowDrop], [.rowDrop,
       .rowDrop]),
     ([.rowDrop], [.priceJump]), ([.rowDrop, .empty], [.rowDrop]), ([.priceRange, .citiesDrop, .statesMissing],
       [.statesMissing, .priceRange, .citiesDrop]), ([.rowDrop], [.unlisted]), ([.rowDrop], [.rowDrop, .unlisted])]
  ((one ++ more).map fun (found, named) =>
    vector (Json.mkObj [("found", codes found), ("named", codes named)])
      (Json.mkObj [("answer", (check found named).code), ("covers", covers named found)])).toArray

def vectors : List Vectors :=
  [⟨"prices/week-review", ["B-BR-SOURCE-06", "B-BR-SOURCE-08", "B-BR-SOURCE-09", "B-BR-SOURCE-10", "B-BR-HIST-03"],
   weekCases⟩,
   ⟨"prices/week-acceptance", ["B-BR-SOURCE-12"], acceptCases⟩]

end Abastevo.PricesReview

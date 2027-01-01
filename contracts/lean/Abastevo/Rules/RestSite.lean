import Abastevo.Kernel.Contract

/-! The price portal: the first paragraph of a place, the summary file with a stable address
(`docs/enterprise/portal-routes.md`) and the links with the fleet pages (`docs/product/market-portal.md`).
Money is in thousandths of a real. -/

namespace Abastevo.RestSite

open Lean (Json toJson)

/-! ### The dated answer at the top (B-BR-SEO-81) -/

/-- The fuels in the order in which drivers look for them (`fuelOrder`). -/
inductive Fuel | regular | ethanol | additived | s10 | s500 | cng | lpg
  deriving DecidableEq, Repr

namespace Fuel
def all : List Fuel := [regular, ethanol, additived, s10, s500, cng, lpg]
def code : Fuel → String
  | regular => "GASOLINE_REGULAR" | ethanol => "ETHANOL" | additived => "GASOLINE_ADDITIVED" | s10 => "DIESEL_S10"
  | s500 => "DIESEL_S500" | cng => "CNG" | lpg => "LPG_P13"
end Fuel

/-- One row of the summary table of the page. -/
structure Row where
  fuel : Fuel
  stations : Nat
  sum : Nat
  low : Nat
  high : Nat
  deriving DecidableEq, Repr

/-- `sampleMean`, modelled with its rule in `SiteMean`. -/
def Row.mean (r : Row) : Option Nat :=
  if r.stations < 5 ∨ r.sum = 0 then none else some ((2 * r.sum + r.stations) / (2 * r.stations))

/-- `byFuelRank`: stable, so rows of one fuel keep their order. -/
def ranked (rows : List Row) : List Row := Fuel.all.flatMap fun f => rows.filter fun r => r.fuel = f

/-- `openingFuels`. -/
def opening (rows : List Row) : List Row :=
  let kept := (ranked rows).filter fun r => r.fuel = .regular || r.fuel = .ethanol
  if kept = [] then (ranked rows).take 1 else kept

/-- What the paragraph says: its prices and its station counts in the order of the text, whether it says that a mean
needs five stations, and whether the source names a mean of Abastevo. -/
structure Text where
  prices : List Nat
  counts : List Nat
  explains : Bool
  mean : Bool
  deriving DecidableEq, Repr

def Row.range (r : Row) : List Nat := if r.low = r.high then [r.low] else [r.low, r.high]

/-- `generator.openingAnswer`; `few` says that a city has fewer than five stations, `total` of them. -/
def paragraph (survey : Bool) (rows : List Row) (total : Nat) (few : Bool) : Option Text :=
  if survey = false ∨ rows = [] then none
  else if few then some ⟨[], [total], true, false⟩
  else
    let means := (opening rows).filter fun r => r.mean.isSome
    let others := (opening rows).filter fun r => r.mean.isNone
    some {
      prices := (means.flatMap fun r => r.mean.toList ++ r.range) ++ others.flatMap Row.range
      counts := (means ++ others).map (·.stations)
      explains := !others.isEmpty
      mean := !means.isEmpty }

theorem mem_ranked (rows : List Row) (r : Row) : r ∈ ranked rows ↔ r ∈ rows := by
  simp only [ranked, List.mem_flatMap, List.mem_filter, decide_eq_true_eq]
  exact ⟨fun ⟨_, _, h, _⟩ => h, fun h => ⟨r.fuel, by cases r.fuel <;> simp [Fuel.all], h, rfl⟩⟩

theorem kept_eq (rows : List Row) :
    ((ranked rows).filter fun r => r.fuel = .regular || r.fuel = .ethanol) =
      rows.filter (·.fuel = .regular) ++ rows.filter (·.fuel = .ethanol) := by
  have same (f : Fuel) (h : f = .regular ∨ f = .ethanol) :
      (rows.filter fun r => r.fuel = f).filter (fun r => r.fuel = .regular || r.fuel = .ethanol) =
        rows.filter fun r => r.fuel = f := by
    rw [List.filter_eq_self]; intro a m
    have := (List.mem_filter.mp m).2
    rcases h with rfl | rfl <;> simp_all
  have gone (f : Fuel) (a : f ≠ .regular) (b : f ≠ .ethanol) :
      (rows.filter fun r => r.fuel = f).filter (fun r => r.fuel = .regular || r.fuel = .ethanol) = [] := by
    rw [List.filter_eq_nil_iff]; intro x m
    have := (List.mem_filter.mp m).2
    simp_all
  simp only [ranked, Fuel.all, List.flatMap_cons, List.flatMap_nil, List.filter_append, List.append_nil]
  rw [same .regular (.inl rfl), same .ethanol (.inr rfl), gone .additived (by decide) (by decide),
    gone .s10 (by decide) (by decide), gone .s500 (by decide) (by decide), gone .cng (by decide) (by decide),
    gone .lpg (by decide) (by decide)]
  simp

/-- With regular gasoline or ethanol on the page the paragraph reads those two, gasoline first, and nothing else. -/
@[rule "B-BR-SEO-81"]
theorem gasoline_then_ethanol (rows : List Row) (h : ∃ r ∈ rows, r.fuel = .regular ∨ r.fuel = .ethanol) :
    opening rows = rows.filter (·.fuel = .regular) ++ rows.filter (·.fuel = .ethanol) := by
  unfold opening; simp only [kept_eq]
  rw [ite_eq_right]
  intro e
  obtain ⟨r, m, f⟩ := h
  rw [List.append_eq_nil_iff, List.filter_eq_nil_iff, List.filter_eq_nil_iff] at e
  rcases f with f | f
  · exact e.1 r m (by simp [f])
  · exact e.2 r m (by simp [f])

def Fuel.rank : Fuel → Nat | regular => 0 | ethanol => 1 | additived => 2 | s10 => 3 | s500 => 4 | cng => 5 | lpg => 6

theorem ranked_sorted (rows : List Row) : (ranked rows).Pairwise fun a b => a.fuel.rank ≤ b.fuel.rank := by
  have one (f : Fuel) : (rows.filter fun r => r.fuel = f).Pairwise fun a b => a.fuel.rank ≤ b.fuel.rank := by
    rw [List.pairwise_iff_forall_sublist]; intro a b s
    have x := (List.mem_filter.mp (s.subset (by simp : a ∈ [a, b]))).2
    have y := (List.mem_filter.mp (s.subset (by simp : b ∈ [a, b]))).2
    simp only [decide_eq_true_eq] at x y; rw [x, y]; exact Nat.le_refl _
  unfold ranked
  rw [List.pairwise_flatMap]
  refine ⟨fun f _ => one f, ?_⟩
  simp only [Fuel.all, List.pairwise_cons, List.mem_cons, List.not_mem_nil, or_false, List.mem_filter,
    decide_eq_true_eq]
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_, ?_, .nil⟩ <;> intro g hg a ha b hb <;> rw [ha.2, hb.2] <;>
    (first
      | (rcases hg with rfl | rfl | rfl | rfl | rfl | rfl <;> decide)
      | (rcases hg with rfl | rfl | rfl | rfl | rfl <;> decide)
      | (rcases hg with rfl | rfl | rfl | rfl <;> decide)
      | (rcases hg with rfl | rfl | rfl <;> decide)
      | (rcases hg with rfl | rfl <;> decide)
      | (rcases hg with rfl; decide)
      | exact hg.elim)

/-- With neither of the two, the paragraph reads one fuel of the page, the first in the written order. -/
@[rule "B-BR-SEO-81"]
theorem without_both_the_first_fuel_of_the_order (rows : List Row) (some_ : rows ≠ [])
    (none_ : ∀ r ∈ rows, r.fuel ≠ .regular ∧ r.fuel ≠ .ethanol) :
    ∃ r ∈ rows, opening rows = [r] ∧ ∀ s ∈ rows, r.fuel.rank ≤ s.fuel.rank := by
  have e : rows.filter (·.fuel = .regular) ++ rows.filter (·.fuel = .ethanol) = [] := by
    rw [List.append_eq_nil_iff, List.filter_eq_nil_iff, List.filter_eq_nil_iff]
    exact ⟨fun r m => by simp [(none_ r m).1], fun r m => by simp [(none_ r m).2]⟩
  unfold opening; simp only [kept_eq, e, ite_true]
  have sorted := ranked_sorted rows
  cases l : ranked rows with
  | nil =>
    obtain ⟨r, m⟩ := List.exists_mem_of_ne_nil _ some_
    have := (mem_ranked rows r).mpr m; rw [l] at this; cases this
  | cons r t =>
    rw [l] at sorted
    refine ⟨r, (mem_ranked rows r).mp (by rw [l]; exact .head _), rfl, fun s m => ?_⟩
    have := (mem_ranked rows s).mpr m; rw [l] at this
    rcases List.mem_cons.mp this with rfl | this
    · exact Nat.le_refl _
    · exact (List.pairwise_cons.mp sorted).1 s this

theorem opening_subset (rows : List Row) : ∀ r ∈ opening rows, r ∈ rows := by
  intro r m; unfold opening at m; simp only at m; split at m
  · exact (mem_ranked rows r).mp (List.mem_of_mem_take m)
  · exact (mem_ranked rows r).mp (List.mem_filter.mp m).1

theorem opening_some (rows : List Row) (h : rows ≠ []) : opening rows ≠ [] := by
  unfold opening; simp only; split
  · obtain ⟨r, m⟩ := List.exists_mem_of_ne_nil _ h
    have := (mem_ranked rows r).mpr m
    cases l : ranked rows with
    | nil => rw [l] at this; cases this
    | cons => simp
  · next k => exact k

/-- Every number of the paragraph is one of a row of the table, and a mean is there only for five stations or more: a
smaller sample gives its range, and then the text explains that a mean needs five stations. -/
@[rule "B-BR-SEO-81"]
theorem the_paragraph_repeats_the_table (rows : List Row) (total : Nat) (t : Text)
    (h : paragraph true rows total false = some t) :
    (∀ p ∈ t.prices, ∃ r ∈ rows, p = r.low ∨ p = r.high ∨ (r.mean = some p ∧ 5 ≤ r.stations)) ∧
      (t.mean = true ↔ ∃ r ∈ opening rows, r.mean ≠ none) ∧
      (t.explains = true ↔ ∃ r ∈ opening rows, r.mean = none) := by
  unfold paragraph at h
  split at h; · cases h
  simp only [Bool.false_eq_true, ite_false, Option.some.injEq] at h
  subst h
  refine ⟨fun p m => ?_, ?_, ?_⟩
  · have ranges (r : Row) (q : p ∈ r.range) : p = r.low ∨ p = r.high := by
      unfold Row.range at q; split at q <;> simp at q
      · exact .inl q
      · exact q
    simp only [List.mem_append, List.mem_flatMap, List.mem_filter] at m
    rcases m with ⟨r, ⟨a, _⟩, q⟩ | ⟨r, ⟨a, _⟩, q⟩
    · refine ⟨r, opening_subset rows r a, ?_⟩
      rcases q with q | q
      · have v : r.mean = some p := Option.mem_toList.mp q
        refine .inr (.inr ⟨v, ?_⟩)
        unfold Row.mean at v; split at v
        · cases v
        · next c => omega
      · rcases ranges r q with x | x
        · exact .inl x
        · exact .inr (.inl x)
    · refine ⟨r, opening_subset rows r a, ?_⟩
      rcases ranges r q with x | x
      · exact .inl x
      · exact .inr (.inl x)
  · simp [Option.isSome_iff_ne_none]
  · simp

/-- A paragraph is missing exactly without a survey or without a price. It names no price only for a city below five
stations, and then it gives their number and says that a mean needs five. -/
@[rule "B-BR-SEO-81"]
theorem small_places_get_less_text (survey few : Bool) (rows : List Row) (total : Nat) :
    (paragraph survey rows total few = none ↔ survey = false ∨ rows = []) ∧
      ∀ t, paragraph survey rows total few = some t →
        (t.prices = [] ↔ few = true) ∧ (few = true → t = ⟨[], [total], true, false⟩) := by
  unfold paragraph
  split
  · next h => exact ⟨by simp [h], fun t e => by cases e⟩
  · next h =>
    split
    · next f => exact ⟨by simp [h], fun t e => by cases e; simp [f]⟩
    · next f =>
      refine ⟨by simp [h], fun t e => ⟨⟨fun p => ?_, fun x => absurd x f⟩, fun x => absurd x f⟩⟩
      cases e
      obtain ⟨r, m⟩ := List.exists_mem_of_ne_nil _ (opening_some rows fun x => h (.inr x))
      have ranged : r.range ≠ [] := by unfold Row.range; split <;> simp
      simp only [List.append_eq_nil_iff, List.flatMap_eq_nil_iff, List.mem_filter] at p
      cases v : r.mean with
      | none => exact absurd (p.2 r ⟨m, by simp [v]⟩) ranged
      | some _ => exact absurd (p.1 r ⟨m, by simp [v]⟩).2 ranged

/-! ### The summary file with a stable address (B-BR-SEO-84) -/

/-- One line of the file: its sample and whether its page is empty, published or missing in this build. -/
inductive Address | empty | published | missing
  deriving DecidableEq, Repr
def Address.code : Address → String | empty => "" | published => "/precos/mt/" | missing => "/precos/sp/"

structure Line where
  stations : Nat
  low : Nat
  high : Nat
  mean : Option Nat
  page : Address
  deriving Repr

def Line.good (l : Line) : Bool :=
  decide (1 ≤ l.stations) && (l.mean.isSome == decide (5 ≤ l.stations)) && decide (l.page ≠ .missing)

/-- `checkStableSummary`: the number of lines of a file that may be published. -/
def check (lines : List Line) : Option Nat := if lines.all Line.good then some lines.length else none

/-- A file goes out only when every line has a mean exactly from five stations on, and names no page that this build
does not have. -/
@[rule "B-BR-SEO-84"]
theorem a_published_file_has_means_from_five_stations_and_real_pages (lines : List Line) (n : Nat)
    (h : check lines = some n) :
    n = lines.length ∧ ∀ l ∈ lines, (l.mean = none ↔ l.stations < 5) ∧ 1 ≤ l.stations ∧ l.page ≠ .missing := by
  unfold check at h; split at h
  · next ok =>
    refine ⟨(Option.some.inj h).symm, fun l m => ?_⟩
    have g := List.all_eq_true.mp ok l m
    simp only [Line.good, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at g
    refine ⟨?_, g.1.1, g.2⟩
    cases x : l.mean with
    | none => rw [x] at g; simp at g; simp; omega
    | some v => rw [x] at g; simp at g; simp; omega
  · cases h

/-- `summaryPlace`: the first of the candidates, from the most to the least specific, that has an address and that this
build wrote; an empty text when there is none. -/
def place (built : String → Bool) (candidates : List String) : String :=
  (candidates.find? fun c => decide (c ≠ "") && built c).getD ""

/-- The address is of a page that this build wrote, and every more specific one is missing. It is empty only when no
candidate was written. -/
@[rule "B-BR-SEO-84"]
theorem the_address_is_the_most_specific_page (built : String → Bool) (candidates : List String) :
    (place built candidates = "" ↔ ∀ c ∈ candidates, c = "" ∨ built c = false) ∧
      ∀ route, route ≠ "" → (place built candidates = route ↔ built route = true ∧
        ∃ before after, candidates = before ++ route :: after ∧ ∀ c ∈ before, c = "" ∨ built c = false) := by
  unfold place
  cases f : candidates.find? fun c => decide (c ≠ "") && built c with
  | none =>
    have none_ : ∀ c ∈ candidates, c = "" ∨ built c = false := by
      simpa [List.find?_eq_none, Decidable.or_iff_not_imp_left] using f
    refine ⟨⟨fun _ => none_, fun _ => rfl⟩, fun route some_ => ⟨fun e => absurd e.symm some_, ?_⟩⟩
    rintro ⟨written, before, after, e, _⟩
    have := none_ route (by rw [e]; simp)
    simp [some_, written] at this
  | some found =>
    have ⟨good, before, after, e, missing⟩ := List.find?_eq_some_iff_append.mp f
    have good : found ≠ "" ∧ built found = true := by simpa using good
    have missing : ∀ c ∈ before, c = "" ∨ built c = false := by
      simpa [Decidable.or_iff_not_imp_left] using missing
    refine ⟨⟨fun x => absurd x good.1, fun h => ?_⟩, fun route some_ => ⟨?_, ?_⟩⟩
    · have := h found (by rw [e]; simp)
      simp [good.1, good.2] at this
    · rintro rfl; exact ⟨good.2, before, after, e, missing⟩
    · rintro ⟨written, before', after', e', missing'⟩
      have : candidates.find? (fun c => decide (c ≠ "") && built c) = some route :=
        List.find?_eq_some_iff_append.mpr ⟨by simp [some_, written], before', after', e', by
          simpa [Decidable.or_iff_not_imp_left] using missing'⟩
      rw [f] at this; exact Option.some.inj this

/-! ### The links between prices and fleets (B-BR-MARKET-PORTAL-01) -/

/-- An address of one of the two products; `place` is what follows the product, like `mt/sorriso/`. -/
structure Route where
  fleet : Bool
  place : String
  deriving DecidableEq, Repr

def Route.text (r : Route) : String := (if r.fleet then "/mercado/" else "/precos/") ++ r.place

/-- `generator.exchangeRoutes`: the entry of the price index and the link to the fleet page. `known` gives the place
of a code, `landing` the addresses that the landing certifies. -/
def exchange (known : String → Option String) (landing : String → Option Route) (code : String) (page : Route)
    (sampled : Bool) : Option Route × Option Route :=
  match known code with
  | none => (none, none)
  | some place =>
    if page = ⟨false, place⟩ then
      (if sampled then some page else none, if landing code = some ⟨true, place⟩ then some ⟨true, place⟩ else none)
    else (none, none)

/-- A price page enters the index only with a sample of the week and with the address of its own IBGE place. -/
@[rule "B-BR-MARKET-PORTAL-01"]
theorem only_a_sampled_page_of_the_place_is_indexed (known : String → Option String)
    (landing : String → Option Route) (code : String) (page entry : Route) (sampled : Bool)
    (h : (exchange known landing code page sampled).1 = some entry) :
    sampled = true ∧ entry = page ∧ page.fleet = false ∧ known code = some page.place := by
  unfold exchange at h
  cases k : known code with
  | none => rw [k] at h; cases h
  | some place =>
    rw [k] at h; simp only at h
    split at h
    · next e => split at h
                · next s => subst e; exact ⟨s, (Option.some.inj h).symm, rfl, rfl⟩
                · cases h
    · cases h

/-- A link to the fleet exists only when the landing certified it, for the same place as the page. -/
@[rule "B-BR-MARKET-PORTAL-01"]
theorem a_link_is_certified_for_the_same_place (known : String → Option String) (landing : String → Option Route)
    (code : String) (page link : Route) (sampled : Bool)
    (h : (exchange known landing code page sampled).2 = some link) :
    landing code = some link ∧ link.fleet = true ∧ known code = some link.place ∧ link.place = page.place := by
  unfold exchange at h
  cases k : known code with
  | none => rw [k] at h; cases h
  | some place =>
    rw [k] at h; simp only at h
    split at h
    · next e =>
      simp only at h; split at h
      · next s => have l := Option.some.inj h; subst l; subst e; exact ⟨s, rfl, rfl, rfl⟩
      · cases h
    · cases h

/-- Without an index of the landing there is no link, and the price index stays the same. -/
@[rule "B-BR-MARKET-PORTAL-01"]
theorem without_an_index_the_portal_stays_as_it_was (known : String → Option String) (landing : String → Option Route)
    (code : String) (page : Route) (sampled : Bool) :
    (exchange known (fun _ => none) code page sampled).2 = none ∧
      (exchange known (fun _ => none) code page sampled).1 = (exchange known landing code page sampled).1 := by
  unfold exchange
  cases known code with
  | none => exact ⟨rfl, rfl⟩
  | some place => simp only; split <;> simp

/-- `marketDestinations`: an index of the landing is taken as a whole or not at all. -/
def index (known : String → Option String) (entries : List (String × Route)) : Bool :=
  entries.all fun e => decide (known e.1 = some e.2.place) && e.2.fleet

/-- One wrong entry stops the generation, and an address that is right for one place is wrong for every other. -/
@[rule "B-BR-MARKET-PORTAL-01"]
theorem an_accepted_index_gives_each_place_its_own_address (known : String → Option String)
    (entries : List (String × Route)) (h : index known entries = true) :
    ∀ e ∈ entries, e.2.fleet = true ∧ known e.1 = some e.2.place ∧
      ∀ other, known other ≠ known e.1 → index known [(other, e.2)] = false := by
  intro e m
  have g := List.all_eq_true.mp h e m
  simp only [Bool.and_eq_true, decide_eq_true_eq] at g
  refine ⟨g.2, g.1, fun other d => ?_⟩
  simp only [index, List.all_cons, List.all_nil, Bool.and_true, Bool.and_eq_false_iff, decide_eq_false_iff_not]
  exact .inl fun x => d (by rw [x, g.1])

/-! ### Cases -/

def five (f : Fuel) (base : Nat) : Row := ⟨f, 5, 5 * base + 12, base, base + 9⟩
def two (f : Fuel) (base : Nat) : Row := ⟨f, 2, 2 * base + 3, base, base + 3⟩

def tables : List (List Row) := [
  [], [five .regular 6000], [five .ethanol 4000], [five .ethanol 4000, five .regular 6000],
  [five .regular 6000, five .ethanol 4000, five .s10 7000], [two .regular 6000, five .ethanol 4000],
  [five .regular 6000, two .ethanol 4000], [two .regular 6000, two .ethanol 4000], [two .regular 6000],
  [five .lpg 120000, five .cng 4500, five .s500 6900, five .s10 7000, five .additived 6200],
  [five .lpg 120000, five .cng 4500, five .s500 6900, two .s10 7000], [two .lpg 120000, five .cng 4500,
    five .s500 6900],
  [five .lpg 120000, five .cng 4500], [two .lpg 120000], [five .lpg 120000],
  [⟨.regular, 5, 30000, 6000, 6000⟩], [⟨.regular, 1, 6000, 6000, 6000⟩], [⟨.regular, 4, 24001, 6000, 6001⟩],
  [⟨.regular, 5, 30002, 6000, 6001⟩], [⟨.regular, 5, 30003, 6000, 6001⟩], [⟨.regular, 6, 36003, 6000, 6001⟩],
  [five .s10 7000, five .additived 6200, two .ethanol 4000]]

def paragraphs : Vectors where
  name := "rest/opening-answer"
  rules := ["B-BR-SEO-81"]
  cases := (tables.flatMap fun rows => [(true, false, 5), (true, true, 4), (true, true, 1), (false, false, 5)].map
    fun (survey, few, total) =>
      vector (Json.mkObj [("survey", toJson survey), ("few", toJson few), ("total", toJson total),
          ("rows", toJson (rows.map fun r => Json.mkObj [("fuel", toJson r.fuel.code), ("stations", toJson r.stations),
            ("sum", toJson r.sum), ("low", toJson r.low), ("high", toJson r.high)]))])
        (match paragraph survey rows total few with
          | none => Json.null
          | some t => Json.mkObj [("prices", toJson t.prices), ("counts", toJson t.counts), ("explains",
            toJson t.explains),
              ("mean", toJson t.mean)])).toArray

def lines : List Line :=
  [0, 1, 4, 5, 6].flatMap fun n => [none, some 6250].flatMap fun mean => [Address.empty, .published, .missing].map
    fun page => ⟨n, 6000, 6500, mean, page⟩

def files : List (List Line) :=
  [] :: (lines.map fun l => [l]) ++ lines.map (fun l => [⟨5, 1, 1000, some 999, .published⟩, l]) ++
    [[⟨4, 5, 10, none, .empty⟩, ⟨5, 5, 10, some 7, .empty⟩, ⟨100, 99999, 100001, some 100000, .published⟩]]

def stable : Vectors where
  name := "rest/stable-summary"
  rules := ["B-BR-SEO-84"]
  cases := (files.map fun f =>
    vector (toJson (f.map fun l => Json.mkObj [("stations", toJson l.stations), ("low", toJson l.low), ("high",
      toJson l.high),
      ("mean", toJson l.mean), ("page", toJson l.page.code)])) (toJson (check f))).toArray

def pages : Vectors where
  name := "rest/summary-page"
  rules := ["B-BR-SEO-84"]
  cases := (["national", "state", "municipality"].flatMap fun level => [false, true].flatMap fun link =>
    [false, true].flatMap fun a => [false, true].map fun b =>
      vector (Json.mkObj [("level", toJson level), ("fuelLink", toJson link), ("fuelPage", toJson a),
          ("placePage", toJson b)])
        -- The home page is always written: a fuel without an address must not lead there.
        (toJson (place (fun c => c = "" || (c = "fuel" && a) || (c = "place" && b))
          [if link then "fuel" else "", "place"]))).toArray

def geography : List (String × String) := [("BR", ""), ("MT", "mt/"), ("SP", "sp/"), ("5107925", "mt/sorriso/"),
  ("5103403", "mt/cuiaba/"), ("3550308", "sp/sao-paulo/")]

def known (code : String) : Option String := List.lookup code geography

def codes : List String := geography.map (·.1) ++ ["ZZ", "0000000", "mt", ""]

def exchanges : Vectors where
  name := "rest/market-exchange"
  rules := ["B-BR-MARKET-PORTAL-01"]
  cases := (codes.flatMap fun code => ["", "mt/", "mt/sorriso/", "sp/sorriso/", "mt/cuiaba/"].flatMap fun place =>
    ([(none, true), (none, false), (some ⟨true, (known code).getD ""⟩, true), (some ⟨true, (known code).getD ""⟩,
      false),
      (some ⟨true, "mt/cuiaba/"⟩, true)] : List (Option Route × Bool)).map fun (landing, sampled) =>
        let out := exchange known (fun _ => landing) code ⟨false, place⟩ sampled
        vector (Json.mkObj [("code", toJson code), ("page", toJson (Route.text ⟨false, place⟩)), ("sampled",
          toJson sampled),
          ("landing", toJson (landing.map Route.text))])
          (Json.mkObj [("index", toJson (out.1.map Route.text)), ("link", toJson (out.2.map Route.text))])).toArray

def landings : List (List (String × Route)) :=
  let right : List (String × Route) := geography.map fun (c, p) => (c, ⟨true, p⟩)
  let single := codes.flatMap fun code =>
    ["", "mt/", "mt/sorriso/", "sp/sorriso/", "mt/cuiaba/", "sp/"].flatMap fun place =>
      [true, false].map fun fleet => [(code, (⟨fleet, place⟩ : Route))]
  [] :: single ++ [right, right ++ [("ZZ", ⟨true, "zz/"⟩)], ("MT", ⟨false, "mt/"⟩) :: right.take 1]

def indexes : Vectors where
  name := "rest/market-index"
  rules := ["B-BR-MARKET-PORTAL-01"]
  cases := (landings.map fun entries =>
    vector (toJson (entries.map fun e => [e.1, e.2.text])) (toJson (index known entries))).toArray

def vectors : List Vectors := [paragraphs, stable, pages, exchanges, indexes]

end Abastevo.RestSite

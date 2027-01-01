import Abastevo.Rules.SiteMean

/-! The pages of one fuel in a state or a city (B-BR-SEO-11 of `docs/enterprise/portal-routes.md`): when they exist,
their weeks and their table of stations. -/

namespace Abastevo.SiteAreas

open Lean (Json toJson)
open Abastevo.SiteMean (mean)

/-! ### Which pages a build has -/

inductive Level | brazil | state | city
  deriving DecidableEq, Repr
def Level.code : Level → String | brazil => "national" | state => "state" | city => "municipality"

/-- The figures of one fuel in one place; `own` says that they are in the unit of the fuel. -/
structure Summary where
  level : Level
  fuel : Nat
  place : Nat
  own : Bool
  stations : Nat
  deriving DecidableEq, Repr

def has (ss : List Summary) (level : Level) (fuel place least : Nat) : Bool :=
  ss.any fun s => s.own && decide (s.level = level ∧ s.fuel = fuel ∧ s.place = place ∧ least ≤ s.stations)

/-- `planFuelHubs`: Brazil has the fuel. The place of Brazil is 0. -/
def hub (ss : List Summary) (fuel : Nat) : Bool := has ss .brazil fuel 0 0

/-- `planFuelAreas`. -/
def statePage (ss : List Summary) (fuel state : Nat) : Bool := hub ss fuel && has ss .state fuel state 0
def cityPage (ss : List Summary) (known : List Nat) (fuel city : Nat) : Bool :=
  hub ss fuel && decide (city ∈ known) && has ss .city fuel city 5

/-- A page of one fuel in a city always has a mean to show, because its sample has the five stations of a mean, and the
page of the fuel that links it exists. A smaller sample never has a page. -/
@[rule "B-BR-SEO-11"]
theorem a_page_of_a_city_always_has_a_mean (ss : List Summary) (known : List Nat) (fuel city : Nat)
    (h : cityPage ss known fuel city = true) : hub ss fuel = true ∧ city ∈ known ∧ ∃ s ∈ ss, s.level = .city ∧
      s.fuel = fuel ∧ s.place = city ∧ s.own = true ∧ ∀ sum, 0 < sum → (mean sum s.stations).isSome := by
  simp only [cityPage, Bool.and_eq_true, decide_eq_true_eq, has, List.any_eq_true] at h
  obtain ⟨⟨a, b⟩, s, m, o, l, f, p, n⟩ := h
  refine ⟨a, b, s, m, l, f, p, o, fun sum pos => ?_⟩
  unfold mean
  split
  · omega
  · rfl

/-- Figures in another unit give no page to anybody: they are never put beside the figures of the fuel. -/
@[rule "B-BR-SEO-11"]
theorem another_unit_gives_no_page (ss : List Summary) (known : List Nat) (s : Summary) (other : s.own = false)
    (fuel place : Nat) : statePage (s :: ss) fuel place = statePage ss fuel place ∧
      cityPage (s :: ss) known fuel place = cityPage ss known fuel place := by
  simp [statePage, cityPage, hub, has, other]

/-! ### The weeks of a fuel in a place -/

/-- `fuelHistory`: from the newest survey to the first that has the fuel; `none` is a week without an observation. -/
def history : List (Option Nat) → List (Option Nat)
  | [] => []
  | w :: older => match history older with
    | [] => if w = none then [] else [w]
    | rest => w :: rest

/-- Each row is the week of its place: no week moves, none is left out, and one without an observation stays a gap. The
table ends at the first observation, and no observation of the export is missing. -/
@[rule "B-BR-SEO-11"]
theorem every_week_since_the_first_observation_has_its_row (weeks : List (Option Nat)) :
    ∃ older, weeks = history weeks ++ older ∧ (∀ w ∈ older, w = none) ∧ (history weeks).getLast? ≠ some none := by
  induction weeks with
  | nil => exact ⟨[], rfl, by simp, by simp [history]⟩
  | cons w t ih =>
    obtain ⟨older, e, none_, last⟩ := ih
    unfold history
    cases h : history t with
    | nil =>
      rw [h, List.nil_append] at e
      cases w with
      | none => exact ⟨none :: t, rfl, by rw [e]; simpa using none_, by simp⟩
      | some v => exact ⟨older, by rw [e]; rfl, none_, by simp⟩
    | cons a b =>
      rw [h] at e last
      exact ⟨older, by rw [e]; rfl, none_, by simpa [List.getLast?_cons_cons] using last⟩

/-! ### The table of stations -/

/-- The rows that share a price with the last one of the table. -/
def cut (n : Nat) (prices : List Nat) : List Nat :=
  if prices.length ≤ n then prices
  else prices.take n ++ (prices.drop n).takeWhile fun p => decide (some p = (prices.take n).getLast?)

/-- A station that is not on the table is dearer than every one that is: a tie at the end is never cut in two. -/
@[rule "B-BR-SEO-11"]
theorem a_station_left_out_is_dearer_than_all_shown (n : Nat) (prices : List Nat) (pos : 0 < n)
    (rises : prices.Pairwise (· ≤ ·)) : ∃ out, prices = cut n prices ++ out ∧
      min n prices.length ≤ (cut n prices).length ∧ ∀ a ∈ cut n prices, ∀ b ∈ out, a < b := by
  unfold cut
  split
  · next h => exact ⟨[], by simp, by omega, by simp⟩
  · next h =>
    let last := (prices.take n).getLast?
    let same : Nat → Bool := fun p => decide (some p = last)
    refine ⟨(prices.drop n).dropWhile same, ?_, by simp, fun a ma b mb => ?_⟩
    · rw [List.append_assoc, List.takeWhile_append_dropWhile, List.take_append_drop]
    · obtain ⟨x, hx⟩ : ∃ x, last = some x := by
        have : prices.take n ≠ [] := by
          intro e; have := congrArg List.length e; simp only [List.length_take, List.length_nil] at this; omega
        exact ⟨_, List.getLast?_eq_some_getLast this⟩
      have parts := List.take_append_drop n prices
      rw [← parts] at rises
      have ⟨front, back, across⟩ := List.pairwise_append.1 rises
      have mx : x ∈ prices.take n := List.mem_of_getLast? hx
      have top : a ≤ x := by
        rcases List.mem_append.1 ma with m | m
        · obtain ⟨init, e⟩ := List.getLast?_eq_some_iff.1 hx
          rw [e] at m front
          rcases List.mem_append.1 m with m | m
          · exact (List.pairwise_append.1 front).2.2 a m x (by simp)
          · rw [List.mem_singleton.1 m]; exact Nat.le_refl _
        · have := List.all_eq_true.1 (List.all_takeWhile (p := same) (l := prices.drop n)) a m
          simp only [same, hx, decide_eq_true_eq, Option.some.injEq] at this
          omega
      have next_ : x < b := by
        cases hd : (prices.drop n).dropWhile same with
        | nil => rw [hd] at mb; cases mb
        | cons c t =>
          have not_ := List.head?_dropWhile_not same (prices.drop n)
          rw [hd] at not_
          have not_ : c ≠ x := by simpa [same, hx] using not_
          have mc : c ∈ prices.drop n := (List.dropWhile_sublist same).subset (by rw [hd]; simp)
          have := across x mx c mc
          have tail := back.sublist (List.dropWhile_sublist same)
          rw [hd] at tail mb
          rcases List.mem_cons.1 mb with rfl | mb
          · omega
          · have := (List.pairwise_cons.1 tail).1 b mb; omega
      omega

/-! ### Cases for the code -/

def pageCases : Array Json :=
  let one (known : List Nat) (ss : List Summary) : Json :=
    vector (Json.mkObj [("known", toJson known), ("summaries", Json.arr (ss.map fun s => Json.mkObj [
        ("level", s.level.code), ("fuel", s.fuel), ("place", s.place), ("own", s.own),
            ("stations", s.stations)]).toArray)])
      (Json.arr (([0, 1].flatMap fun (f : Nat) => [1, 2].map fun (p : Nat) =>
        Json.mkObj [("fuel", f), ("place", p), ("state", statePage ss f p), ("city", cityPage ss known f p)])).toArray)
  let brazil (f : Nat) (own : Bool := true) : Summary := ⟨.brazil, f, 0, own, 100⟩
  let state (f p n : Nat) (own : Bool := true) : Summary := ⟨.state, f, p, own, n⟩
  let city (f p n : Nat) (own : Bool := true) : Summary := ⟨.city, f, p, own, n⟩
  #[one [1, 2] [], one [1, 2] [brazil 0], one [1, 2] [brazil 0, state 0 1 1], one [1, 2] [state 0 1 9, city 0 1 9],
    one [1, 2] [brazil 0, city 0 1 5, city 0 2 4], one [1, 2] [brazil 0, city 0 1 6, city 0 2 1, state 0 1 7],
    one [2] [brazil 0, city 0 1 5, city 0 2 5], one [] [brazil 0, city 0 1 50],
    one [1, 2] [brazil 0, city 0 1 50 false, city 0 1 4, state 0 1 50 false],
    one [1, 2] [brazil 0 false, city 0 1 50, state 0 1 50],
        one [1, 2] [brazil 1, city 0 1 50, state 0 2 50, city 1 2 5],
    one [1, 2] [brazil 0, brazil 1, state 0 1 5, state 1 2 5, city 0 2 5, city 1 1 5, city 1 2 4]]

def historyCases : Array Json :=
  let lists : List (List (Option Nat)) := [[], [none], [some 6000], [none, none, none], [some 6000, none, none],
    [none, some 6000], [none, none, some 6000, none], [some 6100, none, some 6000],
        [some 6100, none, none, some 6000, none],
    [some 6200, some 6100, some 6000, some 5900], [none, some 6100, none, some 5900, none, none]]
  (lists.map fun l => vector (toJson l) (toJson (history l))).toArray

def cutCases : Array Json :=
  -- Runs of equal prices: the price and how many stations have it.
  let one (runs : List (Nat × Nat)) : Json :=
    let prices := runs.flatMap fun r => List.replicate r.2 r.1
    let shown := cut 200 prices
    vector (toJson (runs.map fun r => [r.1, r.2]))
      (Json.mkObj [("total", prices.length), ("shown", shown.length), ("last", toJson shown.getLast?)])
  #[one [], one [(6000, 1)], one [(6000, 199)], one [(6000, 200)], one [(6000, 199), (6100, 1), (6200, 1)],
    one [(6000, 199), (6100, 2), (6200, 1)], one [(6000, 200), (6100, 3)], one [(6000, 198), (6100, 5), (6200, 4)],
    one [(6000, 210)], one [(5900, 100), (6000, 150), (6100, 1)], one [(5900, 150), (6000, 50), (6001, 1)]]

def vectors : List Vectors :=
  [ ⟨"site/fuel-pages", ["B-BR-SEO-11"], pageCases⟩,
    ⟨"site/fuel-weeks", ["B-BR-SEO-11"], historyCases⟩,
    ⟨"site/fuel-stations", ["B-BR-SEO-11"], cutCases⟩ ]

end Abastevo.SiteAreas

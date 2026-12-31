import Abastevo.Rules.SiteMean

/-! The fuel budget in a city (B-BR-SEO-72 of `docs/enterprise/portal-routes.md`): what a volume costs at two prices
of the sample, and how many sampled prices fit an amount. Prices are in thousandths of a real for each litre. -/

namespace Abastevo.SiteBudget

open Lean (Json toJson)
open Abastevo.SiteMean (mean mean_some the_mean_is_between_the_lowest_and_the_highest)

def rising (a b : Nat) : Bool := decide (a ≤ b)

/-- `budgetForLitres`: the highest price that an amount in cents pays for a volume, and how many prices of the sorted
sample are not above it. -/
def fits (sorted : List Nat) (litres cents : Nat) : Nat × Nat :=
  let limit := cents * 10 / litres
  (limit, (sorted.takeWhile fun p => decide (p ≤ limit)).length)

/-- Whole cents that pay a volume at a price. -/
def cost (price litres : Nat) : Nat := (price * litres + 9) / 10

structure Reference where
  price : Nat
  /-- The cost of the static example of 40 litres, in cents. -/
  cost : Nat
  count : Nat
  deriving DecidableEq, Repr

structure Budget where
  mean : Reference
  limit : Reference
  deriving DecidableEq, Repr

/-- `cityFuelBudget`, for the prices of different stations of one city and fuel. -/
def budget (prices : List Nat) : Option Budget :=
  if prices.length < 10 ∨ prices.any (· = 0) then none
  else (mean prices.sum prices.length).bind fun m =>
    let sorted := prices.mergeSort rising
    let limit := sorted.getD (prices.length - 1 - prices.length / 10) 0
    let reference (p : Nat) : Reference := ⟨p, 4 * p, (sorted.filter fun x => decide (x ≤ p)).length⟩
    some ⟨reference m, reference limit⟩

theorem sorted_rises (l : List Nat) : (l.mergeSort rising).Pairwise (· ≤ ·) :=
  (List.pairwise_mergeSort (by simp only [rising, decide_eq_true_eq]; omega)
    (by simp only [rising, Bool.or_eq_true, decide_eq_true_eq]; omega) _).imp (by simp [rising])

theorem takeWhile_is_filter (limit : Nat) : ∀ l : List Nat, l.Pairwise (· ≤ ·) →
    l.takeWhile (fun p => decide (p ≤ limit)) = l.filter fun p => decide (p ≤ limit)
  | [], _ => rfl
  | a :: t, h => by
    have ⟨x, y⟩ := List.pairwise_cons.1 h
    by_cases c : a ≤ limit
    · simp [c, takeWhile_is_filter limit t y]
    · have : t.filter (fun p => decide (p ≤ limit)) = [] :=
        List.filter_eq_nil_iff.2 fun b m => by have := x b m; simp; omega
      simp [c, this]

/-- The count is of every sampled price whose exact cost for the volume fits the amount, ties included: rounding the
price down to a thousandth loses none and adds none. -/
@[rule "B-BR-SEO-72"]
theorem the_count_is_of_the_prices_whose_exact_cost_fits (sorted : List Nat) (litres cents : Nat) (h : 0 < litres)
    (s : sorted.Pairwise (· ≤ ·)) :
    (fits sorted litres cents).2 = (sorted.filter fun p => decide (p * litres ≤ cents * 10)).length := by
  simp only [fits, takeWhile_is_filter _ sorted s]
  congr 2
  funext p
  simp only [decide_eq_decide]
  exact Nat.le_div_iff_mul_le h

/-- The amount shown for a reference pays its volume, and one cent less would not. -/
@[rule "B-BR-SEO-72"]
theorem the_shown_cost_is_the_first_cent_that_pays (price litres : Nat) (h : 0 < price * litres) :
    price * litres ≤ cost price litres * 10 ∧ (cost price litres - 1) * 10 < price * litres := by
  simp only [cost]; omega

/-- So the price of a reference always fits the cost that the page shows for it. -/
@[rule "B-BR-SEO-72"]
theorem a_reference_fits_its_own_cost (sorted : List Nat) (price litres : Nat) (h : 0 < litres)
    (s : sorted.Pairwise (· ≤ ·)) :
    (sorted.filter fun p => decide (p ≤ price)).length ≤ (fits sorted litres (cost price litres)).2 := by
  rw [the_count_is_of_the_prices_whose_exact_cost_fits _ _ _ h s]
  rw [← List.countP_eq_length_filter, ← List.countP_eq_length_filter]
  refine List.countP_mono_left fun p _ e => ?_
  simp only [decide_eq_true_eq] at e ⊢
  have : p * litres ≤ price * litres := Nat.mul_le_mul_right _ e
  simp only [cost]; omega

/-- More money never pays fewer prices, and the same money never pays more of them for a larger volume. -/
@[rule "B-BR-SEO-72"]
theorem more_money_never_pays_less (sorted : List Nat) (l₁ l₂ c₁ c₂ : Nat) (p : 0 < l₁) (l : l₁ ≤ l₂) (c : c₂ ≤ c₁)
    (s : sorted.Pairwise (· ≤ ·)) : (fits sorted l₂ c₂).2 ≤ (fits sorted l₁ c₁).2 := by
  rw [the_count_is_of_the_prices_whose_exact_cost_fits _ _ _ p s,
    the_count_is_of_the_prices_whose_exact_cost_fits _ _ _ (by omega) s]
  rw [← List.countP_eq_length_filter, ← List.countP_eq_length_filter]
  refine List.countP_mono_left fun x _ e => ?_
  simp only [decide_eq_true_eq] at e ⊢
  have : x * l₁ ≤ x * l₂ := Nat.mul_le_mul_left _ l
  omega

/-- A budget needs ten stations. Its second price is one of the sample and leaves at most one tenth of the sample
above it. -/
@[rule "B-BR-SEO-72"]
theorem the_second_price_leaves_at_most_a_tenth_above (prices : List Nat) (b : Budget) (h : budget prices = some b) :
    10 ≤ prices.length ∧ b.limit.price ∈ prices ∧ prices.length - prices.length / 10 ≤ b.limit.count ∧
      b.limit.count = (prices.filter fun p => decide (p ≤ b.limit.price)).length := by
  unfold budget at h
  split at h
  · cases h
  · next c =>
    obtain ⟨m, _, e⟩ := Option.bind_eq_some_iff.1 h
    obtain rfl := Option.some.inj e
    have ten : 10 ≤ prices.length := by omega
    have len := List.length_mergeSort (le := rising) prices
    have k : prices.length - 1 - prices.length / 10 < (prices.mergeSort rising).length := by rw [len]; omega
    simp only [List.getD_eq_getElem?_getD, List.getElem?_eq_getElem k, Option.getD_some]
    refine ⟨ten, List.mem_mergeSort.1 (List.getElem_mem k), ?_, ((List.mergeSort_perm _ _).filter _).length_eq⟩
    generalize hs : prices.mergeSort rising = sorted at *
    have rises : sorted.Pairwise (· ≤ ·) := hs ▸ sorted_rises prices
    have front : ∀ p ∈ sorted.take (prices.length - prices.length / 10),
        decide (p ≤ sorted[prices.length - 1 - prices.length / 10]) = true := by
      intro p mp
      obtain ⟨i, hi, rfl⟩ := List.mem_take_iff_getElem.1 mp
      simp only [decide_eq_true_eq]
      rcases Nat.lt_or_ge i (prices.length - 1 - prices.length / 10) with x | x
      · exact List.pairwise_iff_getElem.1 rises _ _ _ k x
      · have : i = prices.length - 1 - prices.length / 10 := by omega
        simp only [this]; exact Nat.le_refl _
    have all := List.filter_eq_self.2 front
    have sub := (List.take_sublist (prices.length - prices.length / 10) sorted).filter
      fun p => decide (p ≤ sorted[prices.length - 1 - prices.length / 10])
    have := sub.length_le
    rw [all, List.length_take, len] at this
    omega

/-! ### Cases for the code -/

def budgetCases : Array Json :=
  let reference (r : Reference) : Json := Json.mkObj [("price", r.price), ("cost", r.cost), ("count", r.count)]
  let one (prices : List Nat) : Json :=
    vector (toJson prices) (match budget prices with
      | none => Json.null
      | some b => Json.mkObj [("mean", reference b.mean), ("limit", reference b.limit)])
  let line (n : Nat) : List Nat := (List.range n).map fun i => 6000 + 10 * ((i * 7) % n)
  ([9, 10, 11, 19, 20, 21, 29, 30].map fun n => one (line n)).toArray ++ #[one (List.replicate 10 6000),
    one (List.replicate 9 6000 ++ [6900]), one (List.replicate 9 6900 ++ [6000]),
    one (List.replicate 18 6100 ++ [6900, 6900]),
    one (6001 :: List.replicate 10 6000), one (0 :: line 10), one [], one ([6005, 6004] ++ List.replicate 8 6000),
    one ([6004, 6001] ++ List.replicate 8 6000)]

def fitCases : Array Json :=
  let one (prices : List Nat) (litres cents : Nat) : Json :=
    vector (Json.mkObj [("prices", toJson prices), ("litres", litres), ("cents", cents)])
      (let f := fits prices litres cents; Json.mkObj [("limit", f.1), ("count", f.2)])
  let sample := [6000, 6250, 6250, 6330, 6333, 6333, 6334, 6500, 6900, 7100]
  let volumes := [1, 3, 7, 40, 999, 1000]
  (volumes.flatMap fun l => ([6000, 6250, 6333, 7100].flatMap fun p =>
    [cost p l - 1, cost p l, cost p l + 1].map fun c => one sample l c) ++ [one sample l 1]).toArray

def vectors : List Vectors :=
  [ ⟨"site/fuel-budget", ["B-BR-SEO-72"], budgetCases⟩,
    ⟨"site/budget-fit", ["B-BR-SEO-72"], fitCases⟩ ]

end Abastevo.SiteBudget

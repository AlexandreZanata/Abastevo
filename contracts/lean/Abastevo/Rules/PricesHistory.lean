import Abastevo.Kernel.Contract

/-! The price of a station beside its city, and the averages of a city (`docs/backend/anp-ingestion.md`, B-BR-HIST-04
to 06, and `docs/enterprise/portal-routes.md`, B-BR-HIST-14 and 15). Prices are thousandths of a real. -/

namespace Abastevo.PricesHistory

open Lean (Json toJson)

/-! ### A station beside its city -/

/-- At least half a percent of the price: 5 in 1000. -/
def notable (difference base : Int) : Bool := decide (base * 5 ≤ difference.natAbs * 1000)

inductive Position | below | equal | above
  deriving DecidableEq, Repr

/-- `domain.PositionOf`. -/
def positionOf (deviation base : Int) : Position :=
  if notable deviation base = false then .equal else if deviation < 0 then .below else .above

def Position.code : Position → String
  | below => "BELOW" | equal => "EQUAL" | above => "ABOVE"

/-- `domain.DirectionOf` has the same limit, with its own words. -/
def Position.direction : Position → String
  | below => "FALLING" | equal => "STEADY" | above => "RISING"

/-- Under half a percent of the price it is the same price. -/
@[rule "B-BR-HIST-06"]
theorem equal_means_under_half_a_percent (d b : Int) : positionOf d b = .equal ↔ d.natAbs * 200 < b := by
  unfold positionOf notable
  by_cases h : b * 5 ≤ d.natAbs * 1000
  · simp only [h, decide_true, Bool.true_eq_false, ite_false]
    constructor
    · intro e; split at e <;> cases e
    · intro; omega
  · simp only [h, decide_false, ite_true, true_iff]; omega

/-- Otherwise the side is the one of the difference, and it is never lost. -/
@[rule "B-BR-HIST-06"]
theorem the_side_is_the_one_of_the_difference (d b : Int) (p : 0 < b) :
    (positionOf d b = .below → d < 0) ∧ (positionOf d b = .above → 0 < d) := by
  unfold positionOf notable
  refine ⟨fun h => ?_, fun h => ?_⟩
  · split at h
    · cases h
    · split at h
      · assumption
      · cases h
  · split at h
    · cases h
    · next n =>
      split at h
      · cases h
      · have : b * 5 ≤ d.natAbs * 1000 := by simpa using n
        omega

/-- A period of the comparison and the weeks that it needs. -/
structure Period where
  weeks : Nat
  need : Nat
  deriving DecidableEq, Repr

def periods : List Period := [⟨4, 2⟩, ⟨12, 6⟩, ⟨52, 13⟩]

/-- One period of `CompareStations`: a figure, or `INSUFFICIENT_SAMPLE`. -/
def window (p : Period) (observed : Nat) (deviation : Option Int) (last : Int) : Option (Int × Position) :=
  match deviation with
  | some d => if p.need ≤ observed then some (d, positionOf d last) else none
  | none => none

/-- How the average of the city moved; both averages are needed. -/
def trend (mean earlier : Option Int) : Option (Int × Position) :=
  match mean, earlier with
  | some m, some e => some (m - e, positionOf (m - e) e)
  | _, _ => none

/-- The three periods need 2, 6 and 13 observed weeks: under them there is no figure at all. -/
@[rule "B-BR-HIST-05"]
theorem under_the_needed_weeks_there_is_no_figure (n : Nat) (d : Option Int) (last : Int) :
    (n < 2 → window ⟨4, 2⟩ n d last = none) ∧ (n < 6 → window ⟨12, 6⟩ n d last = none) ∧
      (n < 13 → window ⟨52, 13⟩ n d last = none) := by
  cases d with
  | none => simp [window]
  | some d =>
    refine ⟨fun h => ?_, fun h => ?_, fun h => ?_⟩ <;>
      · simp only [window]; split
        · omega
        · rfl

/-- With them the figure is the stored one, and it always has its position. -/
@[rule "B-BR-HIST-05"]
theorem with_enough_weeks_the_stored_figure_is_told (p : Period) (n : Nat) (d last : Int) (h : p.need ≤ n) :
    window p n (some d) last = some (d, positionOf d last) := by simp [window, h]

/-- A week that is not there gives no trend: neither side is ever taken for zero. -/
@[rule "B-BR-HIST-05"]
theorem no_trend_without_both_averages (m e : Option Int) (h : m = none ∨ e = none) : trend m e = none := by
  rcases h with rfl | rfl
  · rfl
  · cases m <;> rfl

/-! ### The average of a city -/

structure Row where
  city : Nat
  product : Nat
  unit : Nat
  seller : Nat
  price : Nat
  day : Nat
  row : Nat
  deriving DecidableEq, Repr

/-- One seller of one city with one fuel in one unit. -/
def Row.key (r : Row) : Nat × Nat × Nat × Nat := (r.city, r.product, r.unit, r.seller)

/-- A newer collection, or an earlier row of the same day. -/
def Row.wins (a b : Row) : Bool := decide (b.day < a.day ∨ a.day = b.day ∧ a.row < b.row)

/-- One more row of the sheet: it takes the place of the one that it wins over. -/
def put (kept : List Row) (r : Row) : List Row :=
  if kept.any (·.key = r.key) then kept.map fun k => if k.key = r.key ∧ r.wins k then r else k else kept ++ [r]

def newest (rows : List Row) : List Row := rows.foldl put []

theorem put_keys (kept : List Row) (r : Row) :
    (put kept r).map Row.key = if r.key ∈ kept.map Row.key then kept.map Row.key else kept.map Row.key ++ [r.key] := by
  have same : (kept.any (·.key = r.key)) = true ↔ r.key ∈ kept.map Row.key := by simp [List.any_eq_true]
  unfold put
  by_cases h : r.key ∈ kept.map Row.key
  · simp only [same.2 h, h, ite_true, List.map_map]
    refine List.map_congr_left fun k _ => ?_
    simp only [Function.comp]; split
    · next e => exact e.1.symm
    · rfl
  · have n : ¬ (kept.any (·.key = r.key)) = true := fun e => h (same.1 e)
    simp [n, h]

theorem put_nodup (kept : List Row) (r : Row) (h : (kept.map Row.key).Nodup) : ((put kept r).map Row.key).Nodup := by
  rw [put_keys]; split
  · exact h
  · next n =>
    refine List.nodup_append.2 ⟨h, by simp, fun a m b e => ?_⟩
    simp only [List.mem_singleton] at e
    exact fun q => n (e ▸ q ▸ m)

theorem folded_nodup (rows kept : List Row) (h : (kept.map Row.key).Nodup) :
    ((rows.foldl put kept).map Row.key).Nodup := by
  induction rows generalizing kept with
  | nil => exact h
  | cons r rest ih => exact ih _ (put_nodup kept r h)

/-- A seller counts once for one fuel of one city, however many rows it has. -/
@[rule "B-BR-HIST-04"]
theorem each_seller_counts_once (rows : List Row) : ((newest rows).map Row.key).Nodup :=
  folded_nodup rows [] List.nodup_nil

/-- What `put` keeps: every key stays, and nothing that was seen wins over what is kept. -/
def Best (seen kept : List Row) : Prop :=
  (∀ k ∈ kept, k ∈ seen) ∧ ∀ r ∈ seen, ∃ k ∈ kept, k.key = r.key ∧ r.wins k = false

theorem wins_irrefl (r : Row) : r.wins r = false := by simp [Row.wins]

theorem not_wins_trans (a b c : Row) (h₁ : a.wins b = false) (h₂ : b.wins c = false) : a.wins c = false := by
  simp only [Row.wins, decide_eq_false_iff_not] at *; omega

theorem wins_asymm (a b : Row) (h : a.wins b = true) : b.wins a = false := by
  simp only [Row.wins, decide_eq_true_eq, decide_eq_false_iff_not] at *; omega

theorem put_best (seen kept : List Row) (r : Row) (h : Best seen kept) : Best (seen ++ [r]) (put kept r) := by
  obtain ⟨from_, all⟩ := h
  unfold put
  split
  · next e =>
    refine ⟨fun k m => ?_, fun x m => ?_⟩
    · obtain ⟨k₀, m₀, e₀⟩ := List.mem_map.1 m
      split at e₀
      · simp [← e₀]
      · exact List.mem_append_left _ (e₀ ▸ from_ k₀ m₀)
    · have old : ∀ y k : Row, k ∈ kept → k.key = y.key → y.wins k = false →
          ∃ q ∈ kept.map (fun k => if k.key = r.key ∧ r.wins k then r else k), q.key = y.key ∧ y.wins q = false := by
        intro y k mk ek wk
        refine ⟨_, List.mem_map.2 ⟨k, mk, rfl⟩, ?_⟩
        by_cases c : k.key = r.key ∧ r.wins k = true
        · rw [ite_eq_left c]
          exact ⟨c.1 ▸ ek, not_wins_trans y k r wk (wins_asymm r k c.2)⟩
        · rw [ite_eq_right c]; exact ⟨ek, wk⟩
      rcases List.mem_append.1 m with s | s
      · obtain ⟨k, mk, ek, wk⟩ := all x s
        exact old x k mk ek wk
      · obtain rfl : x = r := by simpa using s
        obtain ⟨k, mk, ek⟩ := List.any_eq_true.1 e
        have ek : k.key = x.key := by simpa using ek
        by_cases w : x.wins k = true
        · exact ⟨_, List.mem_map.2 ⟨k, mk, rfl⟩, by rw [ite_eq_left ⟨ek, w⟩]; exact ⟨rfl, wins_irrefl x⟩⟩
        · exact old x k mk ek (by simpa using w)
  · refine ⟨fun k m => ?_, fun x m => ?_⟩
    · rcases List.mem_append.1 m with s | s
      · exact List.mem_append_left _ (from_ k s)
      · exact List.mem_append_right _ s
    · rcases List.mem_append.1 m with s | s
      · obtain ⟨k, mk, ek⟩ := all x s
        exact ⟨k, List.mem_append_left _ mk, ek⟩
      · obtain rfl : x = r := by simpa using s
        exact ⟨x, by simp, rfl, wins_irrefl x⟩

theorem folded_best (rows seen kept : List Row) (h : Best seen kept) : Best (seen ++ rows) (rows.foldl put kept) := by
  induction rows generalizing seen kept with
  | nil => simpa using h
  | cons r rest ih => have := ih _ _ (put_best seen kept r h); simpa using this

theorem newest_best (rows : List Row) : Best rows (newest rows) := by
  have := folded_best rows [] [] ⟨fun _ m => (by cases m), fun _ m => (by cases m)⟩
  rwa [List.nil_append] at this

theorem same_key {l : List Row} (n : (l.map Row.key).Nodup) {a b : Row} (ma : a ∈ l) (mb : b ∈ l)
    (e : a.key = b.key) : a = b := by
  induction l with
  | nil => cases ma
  | cons x l ih =>
    simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at n
    rcases List.mem_cons.1 ma with p | p <;> rcases List.mem_cons.1 mb with q | q
    · rw [p, q]
    · exact absurd (p ▸ e.symm) (n.1 b q)
    · exact absurd (q ▸ e) (n.1 a p)
    · exact ih n.2 p q

/-- The row that counts is the newest collection of the seller and, on the same day, its first row. -/
@[rule "B-BR-HIST-04"]
theorem the_newest_row_of_the_seller_counts (rows : List Row) (k r : Row) (m : k ∈ newest rows) (s : r ∈ rows)
    (e : r.key = k.key) : k ∈ rows ∧ (r.day < k.day ∨ r.day = k.day ∧ k.row ≤ r.row) := by
  obtain ⟨q, mq, eq, wq⟩ := (newest_best rows).2 r s
  have : q = k := same_key (each_seller_counts_once rows) mq m (eq.trans e)
  subst this
  refine ⟨(newest_best rows).1 q mq, ?_⟩
  simp only [Row.wins, decide_eq_false_iff_not] at wq; omega

/-- No seller is lost, also one that sells more than one fuel. -/
@[rule "B-BR-HIST-04"]
theorem no_seller_is_lost (rows : List Row) (r : Row) (h : r ∈ rows) : r.key ∈ (newest rows).map Row.key := by
  obtain ⟨k, m, e, _⟩ := (newest_best rows).2 r h
  exact List.mem_map.2 ⟨k, m, e⟩

structure Average where
  sellers : Nat
  observations : Nat
  sum : Nat
  low : Nat
  high : Nat
  deriving DecidableEq, Repr

def Row.group (r : Row) : Nat × Nat × Nat := (r.city, r.product, r.unit)

/-- One line of `CityWeeks`. -/
def average (rows : List Row) (g : Nat × Nat × Nat) : Average :=
  let own := ((newest rows).filter (·.group = g)).map Row.price
  ⟨own.length, (rows.filter (·.group = g)).length, own.sum, own.min?.getD 0, own.max?.getD 0⟩

/-- A repeated price of one seller changes the number of observations, and never the average. -/
@[rule "B-BR-HIST-04"]
theorem the_average_counts_sellers_and_not_rows (rows : List Row) (g : Nat × Nat × Nat) :
    (average rows g).sellers = (((newest rows).filter (·.group = g)).map Row.key).eraseDups.length := by
  have n : (((newest rows).filter (·.group = g)).map Row.key).Nodup :=
    (each_seller_counts_once rows).sublist (List.filter_sublist.map _)
  have same : ∀ l : List (Nat × Nat × Nat × Nat), l.Nodup → l.eraseDups = l := by
    intro l h
    induction l with
    | nil => simp
    | cons a l ih =>
      rw [List.eraseDups_cons]
      have p := List.nodup_cons.1 h
      have : l.filter (fun b => !b == a) = l := by
        refine List.filter_eq_self.2 fun b m => ?_
        have : b ≠ a := fun e => p.1 (e ▸ m)
        simp [this]
      rw [this, ih p.2]
  rw [same _ n]; simp [average]

/-! ### The mean of a place -/

/-- `domain.SeriesMean`. -/
def seriesMean (sellers sum : Nat) : Option Nat := if sellers < 5 then none else some ((sum + sellers / 2) / sellers)

/-- With fewer than five sellers the week is a gap: never zero. -/
@[rule "B-BR-HIST-15"]
theorem a_mean_needs_five_sellers (n sum : Nat) : (seriesMean n sum).isSome = true ↔ 5 ≤ n := by
  unfold seriesMean; split
  · simp; omega
  · simp; omega

/-- The mean is the summed price over the sellers, rounded half up. -/
@[rule "B-BR-HIST-14"]
theorem the_mean_is_rounded_half_up (n sum m : Nat) (h : seriesMean n sum = some m) :
    2 * (m * n) ≤ 2 * sum + n ∧ 2 * sum + n < 2 * (m * n) + 2 * n := by
  unfold seriesMean at h; split at h
  · cases h
  · injection h with h
    have p : 0 < n := by omega
    have a := Nat.div_mul_le_self (sum + n / 2) n
    have b := Nat.lt_div_mul_add (a := sum + n / 2) p
    rw [h] at a b; omega

/-- The mean of a place from its cities, each one with the prices of its sellers: sellers and sums are added. -/
def placeMean (cities : List (List Nat)) : Option Nat :=
  seriesMean (cities.map List.length).sum (cities.map List.sum).sum

/-- Each seller weighs the same: how the sellers are divided among the cities changes nothing, as it would in a mean
of the city means. -/
@[rule "B-BR-HIST-14"]
theorem the_division_into_cities_changes_nothing (a b : List (List Nat)) (h : a.flatten.Perm b.flatten) :
    placeMean a = placeMean b := by
  have total : ∀ l : List (List Nat), l.flatten.sum = (l.map List.sum).sum := by
    intro l; induction l with
    | nil => rfl
    | cons c l ih => simp [List.flatten_cons, ih]
  have same : ∀ {x y : List Nat}, x.Perm y → x.sum = y.sum := by
    intro x y p; induction p with
    | nil => rfl
    | cons _ _ ih => simp [ih]
    | swap => simp only [List.sum_cons]; omega
    | trans _ _ i j => exact i.trans j
  unfold placeMean
  rw [← total, ← total, same h, ← List.length_flatten, ← List.length_flatten, h.length_eq]

/-- The mean is never below the lowest price nor above the highest one. -/
@[rule "B-BR-HIST-14"]
theorem the_mean_is_between_the_lowest_and_the_highest (n sum low high m : Nat) (h : seriesMean n sum = some m)
    (a : low * n ≤ sum) (b : sum ≤ high * n) : low ≤ m ∧ m ≤ high := by
  unfold seriesMean at h; split at h
  · cases h
  · injection h with h
    have p : 0 < n := by omega
    subst h
    exact ⟨(Nat.le_div_iff_mul_le p).2 (by omega), Nat.lt_succ_iff.1 ((Nat.div_lt_iff_lt_mul p).2 (by
      rw [Nat.succ_mul]; omega))⟩

/-! ### Cases for the code -/

def optionJson (o : Option Int) : Json := (o.map toJson).getD Json.null

def figure (o : Option (Int × Position)) (word : Position → String) : Json :=
  match o with
  | none => Json.mkObj [("sample", "INSUFFICIENT_SAMPLE"), ("milli", Json.null), ("word", "")]
  | some (d, p) => Json.mkObj [("sample", "AVAILABLE"), ("milli", d), ("word", word p)]

def comparisonCase (weeks : List Nat) (deviation earlier : Option Int) (mean : Option Int) (last : Int) : Json :=
  vector (Json.mkObj [("weeks", toJson weeks), ("deviation", optionJson deviation), ("earlier", optionJson earlier),
      ("mean", optionJson mean), ("last", last)])
    (Json.mkObj [("windows", Json.arr ((periods.zip weeks).map fun (p, n) =>
        figure (window p n deviation last) Position.code).toArray),
      ("trend", figure (trend mean earlier) Position.direction),
      ("city", if mean.isSome then "AVAILABLE" else "INSUFFICIENT_SAMPLE")])

def comparisonCases : Array Json :=
  let limits := [-31, -30, -29, -1, 0, 1, 29, 30, 31, 700].map fun d =>
    comparisonCase [4, 12, 52] (some d) none none 6000
  let samples := [[0, 0, 0], [1, 5, 12], [2, 6, 13], [3, 7, 14], [4, 5, 13], [2, 2, 2], [6, 6, 6], [1, 13, 13]].flatMap
    fun w => [comparisonCase w (some 100) none (some 6000) 6100, comparisonCase w none none none 6100]
  let trends := [none, some 5969, some 5970, some 5971, some 6000, some 6029, some 6030, some 6031, some 6500].flatMap
    fun e => [comparisonCase [4, 12, 52] none e (some 6000) 6000, comparisonCase [4, 12, 52] (some (-50)) e none 6000]
  (limits ++ samples ++ trends).toArray

def before (a b : Nat × Nat × Nat) : Bool :=
  decide (a.1 < b.1 ∨ a.1 = b.1 ∧ (a.2.1 < b.2.1 ∨ a.2.1 = b.2.1 ∧ a.2.2 ≤ b.2.2))

def sheetCase (rows : List Row) : Json :=
  let groups := ((rows.map Row.group).eraseDups).mergeSort before
  let cities := (rows.map Row.city).eraseDups.mergeSort
  vector (Json.mkObj [("rows", toJson (rows.map fun r =>
    [r.city, r.product, r.unit, r.seller, r.price, r.day, r.row]))])
    (Json.mkObj [("averages", toJson (groups.map fun g =>
        let a := average rows g
        [g.1, g.2.1, g.2.2, a.sellers, a.observations, a.sum, a.low, a.high])),
      ("sellers", toJson (cities.map fun c =>
        [c, ((rows.filter (·.city = c)).map Row.seller).eraseDups.length]))])

def sheetCases : Array Json :=
  let a : Row := ⟨1, 1, 1, 7, 6000, 3, 10⟩
  let sheets : List (List Row) :=
    [[], [a], [a, { a with day := 4, row := 11, price := 6100 }], [a, { a with day := 2, row := 11, price := 6100 }],
     [a, { a with row := 11, price := 6100 }], [{ a with row := 11, price := 6100 }, a],
     [a, { a with seller := 8, row := 11, price := 5900 }], [a, { a with city := 2, row := 11, price := 5900 }],
     [a, { a with product := 2, row := 11, price := 5900 }], [a, { a with unit := 2, row := 11, price := 5900 }],
     [{ a with city := 3 }, { a with city := 2, product := 2, row := 11 }, { a with city := 2, row := 12 }, a],
     [a, { a with day := 5, row := 20, price := 1 }, { a with day := 5, row := 19, price := 2 },
      { a with day := 5, row := 21, price := 3 }, { a with day := 1, row := 1, price := 4 }]]
  let many := (List.range 12).map fun i => (List.range (3 + i)).map fun j =>
    { city := 1 + (i * j) % 2, product := 1 + (j * j) % 3, unit := 1, seller := 1 + (i + 2 * j) % 4,
      price := 5000 + 7 * j * (i + 1), day := 1 + (3 * j + i) % 5, row := 100 - j }
  ((sheets ++ many ++ many.map List.reverse).map sheetCase).toArray

def meanCases : Array Json :=
  ([0, 1, 4, 5, 6, 7, 50].flatMap fun (n : Nat) => [0, 1, 2, 3, 4].map fun (k : Nat) =>
    let sum := n * 6000 + n / 2 + k - 1
    vector (Json.mkObj [("sellers", n), ("sum", sum)]) (toJson (seriesMean n sum))).toArray

def vectors : List Vectors :=
  [⟨"prices/comparison", ["B-BR-HIST-05", "B-BR-HIST-06"], comparisonCases⟩,
   ⟨"prices/city-average", ["B-BR-HIST-04"], sheetCases⟩,
   ⟨"prices/series-mean", ["B-BR-HIST-14", "B-BR-HIST-15"], meanCases⟩]

end Abastevo.PricesHistory

import Abastevo.Rules.SiteMean

/-! What a page of regular gasoline says about the same stations in two surveys, and about one station in five
(`docs/enterprise/portal-routes.md`). Prices are in thousandths of a real for each litre. -/

namespace Abastevo.SiteGasoline

open Lean (Json toJson)
open Abastevo.SiteMean (mean mean_some)

/-! ### The stations present in both surveys -/

inductive Band | rise | fall | flat
  deriving DecidableEq, Repr
def Band.code : Band → String | rise => "Alta" | fall => "Queda" | flat => "Variação abaixo de 0,5%"

/-- `gasolineBand`: half a percent of the sum before, rounded up to a whole thousandth. -/
def band (before after : Nat) : Band :=
  if before + (before + 199) / 200 ≤ after then .rise
  else if after + (before + 199) / 200 ≤ before then .fall else .flat

/-- The band is the exact half percent: no rounding decides it. -/
@[rule "B-BR-SEO-71"]
theorem a_direction_is_half_a_percent_of_the_exact_mean (before after : Nat) (h : 0 < before) :
    (band before after = .rise ↔ 201 * before ≤ 200 * after) ∧
      (band before after = .fall ↔ 200 * after ≤ 199 * before) := by
  unfold band
  constructor <;> constructor <;> intro x <;> (repeat' split at x) <;> (repeat' split) <;> simp_all <;> omega

abbrev Pair := Nat × Nat

def before (l : List Pair) : Nat := (l.map Prod.fst).sum
def after (l : List Pair) : Nat := (l.map Prod.snd).sum

structure Reading where
  up : Nat
  down : Nat
  same : Nat
  /-- The two means and their difference, shown with the direction only. -/
  verdict : Option (Band × Nat × Nat × Nat)
  deriving DecidableEq, Repr

/-- `readGasolineGroup`. -/
def read (l : List Pair) : Option Reading :=
  if l.length < 5 ∨ l.any (fun p => decide (p.1 = 0 ∨ p.2 = 0)) = true then none
  else
    let b := band (before l) (after l)
    let x := (mean (before l) l.length).getD 0
    let y := (mean (after l) l.length).getD 0
    some ⟨l.countP fun p => decide (p.1 < p.2), l.countP fun p => decide (p.2 < p.1),
      l.countP fun p => decide (p.1 = p.2),
      if l.all fun p => decide (band (before l - p.1) (after l - p.2) = b) then
        some (b, x, y, match b with | .rise => y - x | .fall => x - y | .flat => 0)
      else none⟩

/-- `matchGasoline`: the stations of today that the survey before has too. -/
def common (old new : List (Nat × Nat)) : List Pair :=
  new.filterMap fun (s, p) => (old.lookup s).map (·, p)

/-- Every station of the group is counted once, as dearer, cheaper or equal, and the group has five at least. -/
@[rule "B-BR-SEO-71"]
theorem every_common_station_is_counted_once (l : List Pair) (r : Reading) (h : read l = some r) :
    5 ≤ l.length ∧ r.up + r.down + r.same = l.length := by
  unfold read at h
  split at h
  · cases h
  · next c =>
    obtain rfl := Option.some.inj h
    refine ⟨by omega, ?_⟩
    simp only
    clear c h
    induction l with
    | nil => rfl
    | cons p t ih =>
      simp only [List.countP_cons, List.length_cons, decide_eq_true_eq]
      (repeat' split) <;> omega

theorem sum_without (a b : List Pair) (p : Pair) :
    before (a ++ p :: b) = p.1 + before (a ++ b) ∧ after (a ++ p :: b) = p.2 + after (a ++ b) := by
  simp only [before, after, List.map_append, List.map_cons, List.sum_append, List.sum_cons]; omega

/-- A direction on the page survives without any one of its stations. -/
@[rule "B-BR-SEO-71"]
theorem a_direction_survives_without_each_station (a b : List Pair) (p : Pair) (r : Reading) (d : Band)
    (x : Nat × Nat × Nat) (h : read (a ++ p :: b) = some r) (v : r.verdict = some (d, x)) :
    band (before (a ++ p :: b)) (after (a ++ p :: b)) = d ∧ band (before (a ++ b)) (after (a ++ b)) = d := by
  unfold read at h
  split at h
  · cases h
  · obtain rfl := Option.some.inj h
    simp only at v
    split at v
    · next all =>
      have e := congrArg Prod.fst (Option.some.inj v)
      simp only at e
      have q := List.all_eq_true.1 all p (by simp)
      have ⟨s, t⟩ := sum_without a b p
      rw [decide_eq_true_eq] at q
      refine ⟨e, ?_⟩
      rw [← e, ← q, s, t]; simp
    · cases v

/-- One station alone never makes a rise or a fall: when all the others kept their price, no direction is shown. -/
@[rule "B-BR-SEO-71"]
theorem one_station_alone_makes_no_direction (a b : List Pair) (p : Pair) (r : Reading) (d : Band)
    (x : Nat × Nat × Nat) (still : ∀ q ∈ a ++ b, q.1 = q.2) (h : read (a ++ p :: b) = some r)
    (v : r.verdict = some (d, x)) : d = .flat := by
  have ⟨_, e⟩ := a_direction_survives_without_each_station a b p r d x h v
  have big : 0 < before (a ++ b) := by
    unfold read at h
    split at h
    · cases h
    · next c =>
      have few : 4 ≤ (a ++ b).length := by simp only [List.length_append, List.length_cons] at c ⊢; omega
      have pos : ∀ q ∈ a ++ b, 0 < q.1 := fun q m => by
        have n : ¬ (a ++ p :: b).any (fun p => decide (p.1 = 0 ∨ p.2 = 0)) = true := fun x => c (.inr x)
        rw [List.any_eq_true] at n
        have m' : q ∈ a ++ p :: b := by
          rcases List.mem_append.1 m with m | m
          · exact List.mem_append_left _ m
          · exact List.mem_append_right _ (.tail _ m)
        apply Nat.pos_of_ne_zero; intro z
        exact n ⟨q, m', by simp [z]⟩
      cases w : a ++ b with
      | nil => rw [w] at few; simp at few
      | cons q t =>
        have := pos q (w ▸ .head _)
        simp only [before, List.map_cons, List.sum_cons]; omega
  have same : after (a ++ b) = before (a ++ b) := by
    unfold after before
    rw [List.map_congr_left fun q m => (still q m).symm]
  rw [same] at e
  rw [← e]
  unfold band
  split
  · omega
  · rfl

theorem filterMap_same {α β} {f g : α → Option β} : ∀ l : List α, (∀ x ∈ l, f x = g x) →
    l.filterMap f = l.filterMap g
  | [], _ => rfl
  | a :: t, h => by simp only [List.filterMap_cons, h a (.head _), filterMap_same t fun x m => h x (.tail _ m)]

/-- A station that only the survey before had changes nothing: nobody is compared with a price that is not there. -/
@[rule "B-BR-SEO-71"]
theorem a_station_of_one_survey_changes_nothing (old new : List (Nat × Nat)) (s p : Nat) (h : ∀ q ∈ new, q.1 ≠ s) :
    common ((s, p) :: old) new = common old new := by
  refine filterMap_same _ fun q m => ?_
  have n : (q.1 == s) = false := by simp [h q m]
  simp only [List.lookup_cons, n]

/-! ### One station in five surveys -/

/-- A station with its latest valid price in each survey, the newest first. -/
structure Station where
  city : Nat
  listed : Bool
  prices : List (Option Nat)
  deriving DecidableEq, Repr

structure Week where
  price : Nat
  stations : Nat
  /-- Twice the median, so that half a thousandth is not lost. -/
  twice : Nat
  low : Bool
  deriving DecidableEq, Repr

def rising (a b : Nat) : Bool := decide (a ≤ b)

/-- The sample of a city in one survey, from the lowest price. -/
def sample (ss : List Station) (city i : Nat) : List Nat :=
  ((ss.filter fun s => s.listed && decide (s.city = city)).filterMap fun s => (s.prices[i]?).join).mergeSort rising

def twiceMedian (v : List Nat) : Nat := v.getD ((v.length - 1) / 2) 0 + v.getD (v.length / 2) 0

/-- "At least 1% below the median", as the code computes it. -/
def isLow (price twice : Nat) : Bool := decide (2 * price + 1 + (twice - 1) / 100 ≤ twice)

def week (ss : List Station) (city i : Nat) (p : Option Nat) : Option Week :=
  let v := sample ss city i
  p.bind fun p => if v.length < 5 then none else some ⟨p, v.length, twiceMedian v, isLow p (twiceMedian v)⟩

/-- `gasolineFrequencies` for one station: five weeks, or nothing. -/
def frequency (ss : List Station) (s : Station) : Option (List Week) :=
  if s.listed ∧ s.prices.length = 5 then (List.range 5).mapM fun i => week ss s.city i (s.prices[i]?).join else none

def lows (ws : List Week) : Nat := ws.countP Week.low

/-- What a list shows beside a price: the count, only when the price is the one of the newest survey. -/
def beside (ws : Option (List Week)) (price : Nat) : Option Nat :=
  ws.bind fun ws => if (ws.head?).map Week.price = some price then some (lows ws) else none

/-- A week counts when the price is at most 99% of the exact median, equality included. -/
@[rule "B-BR-SEO-74"]
theorem a_week_counts_at_one_percent_below_the_exact_median (price twice : Nat) (h : 0 < twice) :
    isLow price twice = true ↔ 100 * (2 * price) ≤ 99 * twice := by
  simp only [isLow, decide_eq_true_eq]; omega

theorem sample_rises (ss : List Station) (c i : Nat) : (sample ss c i).Pairwise (· ≤ ·) :=
  (List.pairwise_mergeSort (by simp only [rising, decide_eq_true_eq]; omega)
    (by simp only [rising, Bool.or_eq_true, decide_eq_true_eq]; omega) _).imp (by simp [rising])

/-- In one survey at most half of the stations of a city can count: the comparison is with their own middle. -/
@[rule "B-BR-SEO-74"]
theorem at_most_half_of_a_city_counts (v : List Nat) (h : v.Pairwise (· ≤ ·)) (n : v ≠ []) :
    v.countP (fun p => isLow p (twiceMedian v)) ≤ v.length / 2 := by
  have len : v.length / 2 < v.length := Nat.div_lt_self (List.length_pos_iff.2 n) (by omega)
  have lenA : (v.length - 1) / 2 < v.length := by omega
  have le : v[(v.length - 1) / 2] ≤ v[v.length / 2] := by
    rcases Nat.lt_or_ge ((v.length - 1) / 2) (v.length / 2) with x | x
    · exact List.pairwise_iff_getElem.1 h _ _ lenA len x
    · have : (v.length - 1) / 2 = v.length / 2 := by omega
      simp only [this]; exact Nat.le_refl _
  have mid : twiceMedian v ≤ 2 * v[v.length / 2] := by
    simp only [twiceMedian, List.getD_eq_getElem?_getD, List.getElem?_eq_getElem len, List.getElem?_eq_getElem lenA,
      Option.getD_some]
    omega
  have late : ∀ p ∈ v.drop (v.length / 2), isLow p (twiceMedian v) = false := by
    intro p m
    obtain ⟨i, hi, rfl⟩ := List.mem_drop_iff_getElem.1 m
    have : v[v.length / 2] ≤ v[v.length / 2 + i] := by
      rcases Nat.eq_zero_or_pos i with z | z
      · simp only [z, Nat.add_zero]; exact Nat.le_refl _
      · exact List.pairwise_iff_getElem.1 h _ _ len _ (by omega)
    simp only [isLow, decide_eq_false_iff_not]; omega
  have none_ : (v.drop (v.length / 2)).countP (fun p => isLow p (twiceMedian v)) = 0 :=
    List.countP_eq_zero.2 fun p m => by simp [late p m]
  calc v.countP (fun p => isLow p (twiceMedian v))
      = (v.take (v.length / 2) ++ v.drop (v.length / 2)).countP _ := by rw [List.take_append_drop]
    _ = (v.take (v.length / 2)).countP _ + 0 := by
        rw [List.countP_append, none_]
    _ ≤ v.length / 2 := Nat.le_trans List.countP_le_length (List.length_take_le _ _)

theorem mapM_some {α β} (f : α → Option β) : ∀ (l : List α) (r : List β), l.mapM f = some r →
    r.length = l.length ∧ ∀ y ∈ r, ∃ x ∈ l, f x = some y
  | [], r, h => by simp at h; subst h; simp
  | a :: t, r, h => by
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def] at h
    obtain ⟨y, hy, q, hq, e⟩ := h
    obtain rfl := Option.some.inj e
    have ⟨x, z⟩ := mapM_some f t q hq
    refine ⟨by simp [x], fun w m => ?_⟩
    cases m with
    | head => exact ⟨a, .head _, hy⟩
    | tail _ m => have ⟨u, mu, eu⟩ := z w m; exact ⟨u, .tail _ mu, eu⟩

/-- The comparison appears only for a listed station with a price in all of the five surveys, each with five
stations of its city, so the count is out of five. A gap hides it; it is never a week that did not count. -/
@[rule "B-BR-SEO-74"]
theorem the_comparison_needs_five_full_weeks (ss : List Station) (s : Station) (ws : List Week)
    (h : frequency ss s = some ws) : s.listed = true ∧ ws.length = 5 ∧ lows ws ≤ 5 ∧
      ∀ w ∈ ws, 5 ≤ w.stations ∧
        ∃ i < 5, (s.prices[i]?).join = some w.price ∧ w.stations = (sample ss s.city i).length := by
  unfold frequency at h
  split at h
  · next c =>
    have ⟨n, all⟩ := mapM_some _ _ _ h
    simp only [List.length_range] at n
    refine ⟨c.1, n, n ▸ List.countP_le_length, fun w m => ?_⟩
    obtain ⟨i, mi, e⟩ := all w m
    simp only [week, Option.bind_eq_some_iff] at e
    obtain ⟨p, hp, e⟩ := e
    split at e
    · cases e
    · obtain rfl := Option.some.inj e
      exact ⟨by simp only; omega, i, List.mem_range.1 mi, hp, rfl⟩
  · cases h

/-- A list shows the count of a station only beside its newest surveyed price: another price never takes it, and a
station without a full history shows nothing instead of zero. -/
@[rule "B-BR-SEO-75"]
theorem only_the_newest_price_shows_the_count (ss : List Station) (s : Station) (price n : Nat)
    (h : beside (frequency ss s) price = some n) :
    ∃ ws w, frequency ss s = some ws ∧ ws.head? = some w ∧ w.price = price ∧ n = lows ws ∧ n ≤ 5 := by
  obtain ⟨ws, f, e⟩ := Option.bind_eq_some_iff.1 h
  split at e
  · next c =>
    obtain ⟨w, hw, p⟩ := Option.map_eq_some_iff.1 c
    exact ⟨ws, w, f, hw, p, (Option.some.inj e).symm,
      (Option.some.inj e) ▸ (the_comparison_needs_five_full_weeks ss s ws f).2.2.1⟩
  · cases e

/-! ### Cases for the code -/

def bandText (r : Reading) : Json := match r.verdict with
  | none => Json.null
  | some (b, x, y, d) => Json.mkObj [("result", b.code), ("before", x), ("after", y), ("difference", d)]

def returningCases : Array Json :=
  let one (old new : List (Nat × Nat)) : Json :=
    let list (l : List (Nat × Nat)) : Json := toJson (l.map fun p => [p.1, p.2])
    vector (Json.mkObj [("old", list old), ("new", list new)])
      (match read (common old new) with
        | none => Json.null
        | some r => Json.mkObj [("up", r.up), ("down", r.down), ("same", r.same), ("verdict", bandText r)])
  let numbered (l : List Nat) : List (Nat × Nat) := l.zipIdx.map fun (p, i) => (i + 1, p)
  let flat (n p : Nat) : List (Nat × Nat) := numbered (List.replicate n p)
  let moves : List (List Nat) := [[6030, 6030, 6030, 6030, 6030], [6029, 6030, 6030, 6030, 6030],
    [6030, 6030, 6030, 6030, 6031], [5970, 5970, 5970, 5970, 5970], [5971, 5970, 5970, 5970, 5970],
    [6000, 6000, 6000, 6000, 6000], [6001, 5999, 6000, 6002, 6000], [6200, 6000, 6000, 6000, 6000],
    [6000, 6000, 5850, 6000, 6000], [6300, 6300, 6300, 6300, 5700], [6100, 6200, 6050, 6090, 6400, 6001],
    [6029, 6029, 6029, 6029, 6029], [5969, 5969, 5969, 5969, 5969, 5969], [1, 1, 1, 1, 1],
    [0, 6000, 6000, 6000, 6000]]
  let same := moves.map fun m => one (flat m.length 6000) (numbered m)
  let partly := [one (flat 4 6000) (flat 4 6100), one (flat 6 6000) ((flat 8 6100).drop 1),
    one (flat 5 6000) ((flat 9 6100).drop 1), one [] (flat 5 6000), one (flat 5 6000) [],
    one (numbered [6200, 6000, 6000, 6000, 6000, 6000]) (flat 6 6000),
    one (numbered [0, 6000, 6000, 6000, 6000, 6000]) (flat 6 6000),
    one (numbered [199, 200, 201, 200, 200]) (flat 5 201),
    one (numbered [6005, 6001, 6003, 6002, 6004, 6001]) (numbered [6105, 6101, 6103, 6102, 6104, 6102])]
  (same ++ partly).toArray

def frequencyCases : Array Json :=
  let one (ss : List Station) : List Json := ss.zipIdx.map fun (s, i) =>
    let f := frequency ss s
    let price := ((s.prices[0]?).join).getD 0
    let station (s : Station) : Json :=
      Json.mkObj [("city", s.city), ("listed", s.listed), ("prices", toJson s.prices)]
    vector (Json.mkObj [("own", i), ("stations", Json.arr (ss.map station).toArray)])
      (match f with
        | none => Json.mkObj [("weeks", Json.null), ("newest", Json.null), ("another", Json.null)]
        | some ws => Json.mkObj [
          ("weeks", Json.arr (ws.map fun w => Json.mkObj [("price", w.price), ("stations", w.stations),
            ("twice", w.twice), ("low", w.low)]).toArray),
          ("newest", toJson (beside f price)), ("another", toJson (beside f (price + 1)))])
  let steady (p : Nat) : Station := ⟨1, true, List.replicate 5 (some p)⟩
  let six : List Station := [⟨1, true, [some 5940, some 5941, some 5940, some 5940, some 5940]⟩, steady 5800,
    steady 6000, steady 6001, steady 6100, steady 6200]
  let five : List Station := [steady 5940, steady 5941, steady 6000, steady 6100, steady 6200]
  let gap : Station := ⟨1, true, [some 5000, none, some 5000, some 5000, some 5000]⟩
  (one six ++ one five ++ one (five.take 4) ++ one (gap :: five) ++ one (gap :: five.take 4) ++
    one ({ steady 5000 with listed := false } :: five) ++ one ({ steady 5000 with city := 2 } :: five) ++
    one [steady 6000, steady 6000, steady 6000, steady 6000, steady 6000]).toArray

def vectors : List Vectors :=
  [ ⟨"site/returning-stations", ["B-BR-SEO-71"], returningCases⟩,
    ⟨"site/low-weeks", ["B-BR-SEO-74", "B-BR-SEO-75"], frequencyCases⟩ ]

end Abastevo.SiteGasoline

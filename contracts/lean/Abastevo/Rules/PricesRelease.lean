import Abastevo.Kernel.Contract

/-! The public pages of the price history (`docs/enterprise/portal-routes.md`, B-BR-HIST-18 to 20) and the releases of
the portal that stay on the disk (`docs/operations/portal-releases.md`, B-BR-ESP-REL-01). -/

namespace Abastevo.PricesRelease

open Lean (Json toJson)

/-! ### Releases on the disk (B-BR-ESP-REL-01) -/

/-- One entry of `state.json`, oldest first. `pin` is its official identity, 0 without one. -/
structure Release where
  id : Nat
  withdrawn : Bool := false
  pin : Nat := 0
  deriving DecidableEq, Repr

structure State where
  current : Nat
  previous : Option Nat
  releases : List Release
  /-- The official identities withdrawn as invalid. -/
  revoked : List Nat
  deriving DecidableEq, Repr

def eligible (current : Nat) (r : Release) : Bool := decide (r.id ≠ current) && !r.withdrawn && decide (r.pin = 0)

/-- `WithdrawalFallback`. -/
def fallback (s : State) : Option Nat := (s.releases.reverse.find? (eligible s.current)).map Release.id

/-- A release that nothing may serve again: `Promote` and `Rollback` refuse it. -/
def tombstone (s : State) (r : Release) : Bool := r.withdrawn || (decide (r.pin ≠ 0) && decide (r.pin ∈ s.revoked))

/-- The previous release, while a rollback to it is not refused. -/
def target (s : State) : Option Nat :=
  s.previous.filter fun p => !(s.releases.find? fun r => decide (r.id = p)).any (tombstone s)

/-- `releasesToKeep`. -/
def kept (s : State) : List Nat := s.current :: ((target s).toList ++ (fallback s).toList)

/-- The folders that `planPrune` removes. -/
def removed (s : State) (folders : List Nat) : List Nat := folders.filter fun f => !decide (f ∈ kept s)

/-- The state after it. -/
def after (s : State) : State :=
    { s with releases := s.releases.filter fun r => decide (r.id ∈ kept s) || tombstone s r }

/-- A folder stays as the current release, as the target of a rollback or as the fallback, and for no other reason. -/
@[rule "B-BR-ESP-REL-01"]
theorem a_folder_stays_for_one_of_three_reasons (s : State) (folders : List Nat) (f : Nat) (m : f ∈ folders) :
    f ∉ removed s folders ↔ f = s.current ∨ target s = some f ∨ fallback s = some f := by
  simp only [removed, List.mem_filter, m, true_and, Bool.not_eq_true', decide_eq_false_iff_not, Decidable.not_not,
    kept, List.mem_cons, List.mem_append, Option.mem_toList]

/-- The fallback is never withdrawn nor official, and every newer release is one of those or the current one. -/
@[rule "B-BR-ESP-REL-01"]
theorem the_fallback_is_the_newest_plain_release (s : State) (f : Nat) (h : fallback s = some f) :
    ∃ old r new, s.releases = old ++ r :: new ∧ r.id = f ∧ f ≠ s.current ∧ r.withdrawn = false ∧ r.pin = 0 ∧
      ∀ x ∈ new, x.id = s.current ∨ x.withdrawn = true ∨ x.pin ≠ 0 := by
  obtain ⟨r, e, rfl⟩ := Option.map_eq_some_iff.1 h
  obtain ⟨p, a, b, q, n⟩ := List.find?_eq_some_iff_append.1 e
  simp only [eligible, Bool.and_eq_true, decide_eq_true_eq, Bool.not_eq_true'] at p
  refine ⟨b.reverse, r, a.reverse, ?_, rfl, p.1.1, p.1.2, p.2, fun x m => ?_⟩
  · have := congrArg List.reverse q; simpa using this
  · have := n x (List.mem_reverse.1 m)
    simp only [eligible, Bool.not_eq_true', Bool.and_eq_false_iff, decide_eq_false_iff_not, Bool.not_eq_false',
      Decidable.not_not] at this
    rcases this with (c | c) | c
    · exact .inl c
    · exact .inr (.inl c)
    · exact .inr (.inr c)

theorem same_release {l : List Release} (one : (l.map Release.id).Nodup) {a b : Release} (ma : a ∈ l) (mb : b ∈ l)
    (e : a.id = b.id) : a = b := by
  induction l with
  | nil => cases ma
  | cons c l ih =>
    simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at one
    rcases List.mem_cons.1 ma with rfl | ta <;> rcases List.mem_cons.1 mb with rfl | tb
    · rfl
    · exact absurd e.symm (one.1 b tb)
    · exact absurd e (one.1 a ta)
    · exact ih one.2 ta tb

/-- The folder of a withdrawn release or of a revoked official identity goes, also while the state still calls that
release the previous one: only the release that is being served keeps its folder whatever its marks say. -/
@[rule "B-BR-ESP-REL-01"]
theorem a_release_that_is_refused_loses_its_folder (s : State) (one : (s.releases.map Release.id).Nodup)
    (folders : List Nat) (r : Release) (m : r ∈ s.releases) (there : r.id ∈ folders) (other : r.id ≠ s.current)
    (h : r.withdrawn = true ∨ r.pin ≠ 0 ∧ r.pin ∈ s.revoked) : r.id ∈ removed s folders := by
  have refused : tombstone s r = true := by rcases h with h | h <;> simp [tombstone, h]
  refine Decidable.byContradiction fun stays => ?_
  rcases (a_folder_stays_for_one_of_three_reasons s folders r.id there).1 stays with c | t | f
  · exact other c
  · have free := (Option.filter_eq_some_iff.1 t).2
    cases e : s.releases.find? fun x => decide (x.id = r.id) with
    | none => exact absurd (List.find?_eq_none.1 e r m) (by simp)
    | some x =>
      have same : x = r := same_release one (List.mem_of_find?_eq_some e) m (by simpa using List.find?_some e)
      simp [e, same, refused] at free
  · obtain ⟨old, x, new, all, id, _, a, b, _⟩ := the_fallback_is_the_newest_plain_release s r.id f
    have same : x = r := same_release one (by rw [all]; simp) m id
    subst same
    rcases h with h | h
    · rw [a] at h; cases h
    · exact h.1 b

/-- The previous release of a state that did not withdraw it keeps its folder, so a rollback finds it. -/
@[rule "B-BR-ESP-REL-01"]
theorem a_rollback_finds_its_folder (s : State) (folders : List Nat) (r : Release) (p : s.previous = some r.id)
    (found : s.releases.find? (fun x => decide (x.id = r.id)) = some r)
    (h : r.withdrawn = false ∧ (r.pin = 0 ∨ r.pin ∉ s.revoked)) : r.id ∉ removed s folders := by
  have free : tombstone s r = false := by
    rcases h with ⟨a, b | b⟩ <;> simp [tombstone, a, b]
  have t : target s = some r.id := by simp [target, p, found, free]
  simp [removed, kept, t]

/-- A withdrawn release and a revoked official identity stay in the state, so they are refused for ever. -/
@[rule "B-BR-ESP-REL-01"]
theorem a_withdrawal_is_never_forgotten (s : State) (r : Release) (m : r ∈ s.releases)
    (h : r.withdrawn = true ∨ r.pin ≠ 0 ∧ r.pin ∈ s.revoked) :
    r ∈ (after s).releases ∧ (after s).revoked = s.revoked := by
  refine ⟨List.mem_filter.2 ⟨m, ?_⟩, rfl⟩
  rcases h with h | h <;> simp [tombstone, h]

theorem find_filter {α} (p q : α → Bool) (l : List α) (h : ∀ a, l.find? q = some a → p a = true) :
    (l.filter p).find? q = l.find? q := by
  induction l with
  | nil => rfl
  | cons a l ih =>
    cases c : q a with
    | true =>
      have := h a (by simp [c])
      simp [this, c]
    | false =>
      have := ih fun x e => h x (by simp [c, e])
      cases d : p a <;> simp [c, d, this]

/-- A second cleanup finds nothing to do. -/
@[rule "B-BR-ESP-REL-01"]
theorem a_second_cleanup_removes_nothing (s : State) (folders : List Nat) :
    removed (after s) (folders.filter fun f => decide (f ∈ kept s)) = [] := by
  have e : fallback (after s) = fallback s := by
    simp only [fallback, after, ← List.filter_reverse]
    rw [find_filter]
    intro r m
    have : fallback s = some r.id := by simp only [fallback, m, Option.map_some]
    simp [kept, this]
  have t : target (after s) = target s := by
    cases p : s.previous with
    | none => simp [target, after, p]
    | some i =>
      have same : (after s).releases.find? (fun r => decide (r.id = i)) =
        s.releases.find? fun r => decide (r.id = i) := by
        refine find_filter _ _ _ fun r m => ?_
        have is : r.id = i := by simpa using List.find?_some m
        cases refused : tombstone s r with
        | true => simp
        | false => simp [kept, target, p, m, refused, is]
      have still : (after s).previous = some i := p
      have marks : tombstone (after s) = tombstone s := rfl
      simp only [target, still, p, Option.filter_some, same, marks]
  have k : kept (after s) = kept s := by simp only [kept, e, t]; rfl
  refine List.filter_eq_nil_iff.2 fun f m => ?_
  have := (List.mem_filter.1 m).2
  rw [k]; simpa using this

/-! ### The chart and the pages of the history -/

/-- The weeks of the chart: the calendar has `weeks` weeks, and week 51 of the chart is the newest one. -/
def chart (weeks : Nat) (points : List Nat) : List Nat :=
  let own := points.filter fun i => decide (weeks - 1 - i < 52)
  if own.length < 2 then [] else own.map fun i => 51 - (weeks - 1 - i)

/-- The weeks of the monthly tables, 0 without a table. -/
def table (city : Bool) (points : List Nat) : Nat :=
  if points.length < (if city then 26 else 2) then 0 else points.length

/-- `pageIndexable`, for a history page. -/
def indexable (shown : Nat) : Bool := decide (26 ≤ shown)

/-- Every week of the chart is a shown week of the newest 52, at its own place. -/
@[rule "B-BR-HIST-18"]
theorem the_chart_has_only_the_newest_52_weeks (weeks : Nat) (points : List Nat) (s : Nat)
    (h : s ∈ chart weeks points) :
    ∃ i ∈ points, weeks - 1 - i < 52 ∧ s + (weeks - 1 - i) = 51 := by
  simp only [chart] at h
  split at h
  · cases h
  · obtain ⟨i, m, rfl⟩ := List.mem_map.1 h
    obtain ⟨a, b⟩ := List.mem_filter.1 m
    simp only [decide_eq_true_eq] at b
    exact ⟨i, a, b, by omega⟩

/-- A place has a chart from two shown weeks of the window on. -/
@[rule "B-BR-HIST-18"]
theorem a_chart_needs_two_weeks_of_the_year (weeks : Nat) (points : List Nat) :
    chart weeks points = [] ↔ (points.filter fun i => decide (weeks - 1 - i < 52)).length < 2 := by
  simp only [chart]
  split
  · next h => simp [h]
  · next h =>
    refine ⟨fun e => ?_, fun e => absurd e h⟩
    have := congrArg List.length e
    rw [List.length_map, List.length_nil] at this; omega

/-- One more week before the runs that follow: it joins the first one only when no week is missing between them. -/
def join (a : Nat) : List (List Nat) → List (List Nat)
  | (b :: r) :: rs => if b = a + 1 then (a :: b :: r) :: rs else [a] :: (b :: r) :: rs
  | rs => [a] :: rs

/-- The runs of a line, as `trendPaths` draws them. -/
def runs (l : List Nat) : List (List Nat) := l.foldr join []

theorem join_run (a : Nat) (rs : List (List Nat)) (h : ∀ r ∈ rs, ∃ a, r = List.range' a r.length) (r : List Nat)
    (m : r ∈ join a rs) : ∃ a, r = List.range' a r.length := by
  unfold join at m
  split at m
  · next b x xs =>
    split at m
    · next q =>
      rcases List.mem_cons.1 m with rfl | m
      · obtain ⟨y, w⟩ := h (b :: x) (List.mem_cons_self ..)
        refine ⟨a, ?_⟩
        simp only [List.length_cons, List.range'_succ, List.cons.injEq] at w ⊢
        exact ⟨trivial, q, by rw [← q, w.1]; exact w.2⟩
      · exact h r (List.mem_cons_of_mem _ m)
    · rcases List.mem_cons.1 m with rfl | m
      · exact ⟨a, rfl⟩
      · exact h r m
  · rcases List.mem_cons.1 m with rfl | m
    · exact ⟨a, rfl⟩
    · exact h r m

/-- A line of the chart never crosses a week without figures. -/
@[rule "B-BR-HIST-18"]
theorem a_line_never_crosses_a_gap (l r : List Nat) (h : r ∈ runs l) : ∃ a, r = List.range' a r.length := by
  induction l generalizing r with
  | nil => cases h
  | cons a l ih => exact join_run a (runs l) ih r h

/-- And every shown week is in it. -/
@[rule "B-BR-HIST-18"]
theorem every_week_is_drawn (l : List Nat) : (runs l).flatten = l := by
  induction l with
  | nil => rfl
  | cons a l ih =>
    have j : ∀ rs, (join a rs).flatten = a :: rs.flatten := by
      intro rs; unfold join; split
      · split <;> simp
      · simp
    have : runs (a :: l) = join a (runs l) := rfl
    rw [this, j, ih]

/-- The page of a city has the table of months from 26 weeks on, and never one of fewer. -/
@[rule "B-BR-HIST-20"]
theorem a_city_has_the_table_from_26_weeks_on (points : List Nat) :
    (table true points = 0 ↔ points.length < 26) ∧ (table true points ≠ 0 → table true points = points.length) := by
  simp only [table, ite_true]; split <;> constructor <;> omega

/-- A history page exists from two shown weeks on, and a search engine may list it only from 26 on. -/
@[rule "B-BR-HIST-19"]
theorem a_short_history_is_not_listed (points : List Nat) :
    (table false points = 0 ↔ points.length < 2) ∧
      (indexable (table false points) = true ↔ 26 ≤ points.length) := by
  simp only [table, indexable, Bool.false_eq_true, ite_false, decide_eq_true_eq]; split <;> constructor <;> omega

/-! ### Months and changes -/

/-- One shown week: its month and start day, its sellers and their prices in thousandths. -/
structure Point where
  month : Nat := 0
  day : Nat := 1
  sellers : Nat
  total : Nat
  low : Nat
  high : Nat
  deriving DecidableEq, Repr

def mean (sellers total : Nat) : Nat := (total + sellers / 2) / sellers

structure Row where
  weeks : Nat
  low : Nat
  mean : Nat
  high : Nat
  deriving DecidableEq, Repr

def ofMonth (m : Nat) (l : List Point) : List Point := l.filter fun p => decide (p.month = m)

def sellersOf (l : List Point) : Nat := (l.map Point.sellers).sum
def totalOf (l : List Point) : Nat := (l.map Point.total).sum

def row (m : Nat) (l : List Point) : Option Row :=
  let own := ofMonth m l
  match (own.map Point.low).min?, (own.map Point.high).max? with
  | some low, some high => some ⟨own.length, low, mean (sellersOf own) (totalOf own), high⟩
  | _, _ => none

/-- `historyYears`, without the grouping by year: from the newest month back to the month of the first week. -/
def months (newest first : Nat) (l : List Point) : List (Nat × Option Row) :=
  (List.range (newest + 1 - first)).map fun k => (newest - k, row (newest - k) l)

/-- A month without a shown week is a gap, and only such a month is one. -/
@[rule "B-BR-HIST-19"]
theorem a_month_without_a_week_is_a_gap (m : Nat) (l : List Point) : row m l = none ↔ ∀ p ∈ l, p.month ≠ m := by
  cases e : ofMonth m l with
  | nil =>
    simp only [row, e, List.map_nil, List.min?_nil, true_iff]
    intro p q r
    have : p ∈ ofMonth m l := List.mem_filter.2 ⟨q, by simp [r]⟩
    rw [e] at this; cases this
  | cons p t =>
    have q := List.mem_filter.1 (show p ∈ ofMonth m l by rw [e]; exact List.mem_cons_self ..)
    simp only [decide_eq_true_eq] at q
    simp only [row, e, List.map_cons, List.min?_cons, List.max?_cons, reduceCtorEq, false_iff]
    exact fun h => h p q.1 q.2

/-- The mean of a month is the money of all its sellers divided by all of them, to the nearest thousandth: a week with
more sellers weighs more. Its extremes are the ones of its weeks. -/
@[rule "B-BR-HIST-19"]
theorem a_month_is_weighed_by_its_sellers (m : Nat) (l : List Point) (r : Row) (h : row m l = some r)
    (s : 0 < sellersOf (ofMonth m l)) :
    r.mean * sellersOf (ofMonth m l) ≤ totalOf (ofMonth m l) + sellersOf (ofMonth m l) / 2 ∧
      totalOf (ofMonth m l) + sellersOf (ofMonth m l) / 2 < (r.mean + 1) * sellersOf (ofMonth m l) ∧
      ∀ p ∈ l, p.month = m → r.low ≤ p.low ∧ p.high ≤ r.high := by
  simp only [row] at h
  split at h
  · next low high a b =>
    simp only [Option.some.injEq] at h; subst h
    refine ⟨Nat.div_mul_le_self _ _, ?_, fun p q e => ?_⟩
    · have := Nat.lt_mul_div_succ (totalOf (ofMonth m l) + sellersOf (ofMonth m l) / 2) s
      rw [Nat.mul_comm]; exact this
    · have i : p ∈ ofMonth m l := List.mem_filter.2 ⟨q, by simp [e]⟩
      exact ⟨(List.min?_eq_some_iff.1 a).2 _ (List.mem_map.2 ⟨p, i, rfl⟩),
        (List.max?_eq_some_iff.1 b).2 _ (List.mem_map.2 ⟨p, i, rfl⟩)⟩
  · cases h

theorem sum_of_zeros : ∀ l : List Nat, (∀ x ∈ l, x = 0) → l.sum = 0
  | [], _ => rfl
  | a :: l, h => by
    rw [List.sum_cons, h a (List.mem_cons_self ..), sum_of_zeros l fun x m => h x (List.mem_cons_of_mem _ m)]

theorem one_place (newest m : Nat) : ∀ n, n ≤ newest + 1 → m ≤ newest → newest - m < n →
    ((List.range n).map fun k => if m = newest - k then 1 else 0).sum = 1
  | 0, _, _, h => by omega
  | n + 1, u, a, h => by
    rw [List.range_succ, List.map_append, List.sum_append]
    simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero]
    by_cases c : newest - m < n
    · rw [one_place newest m n (by omega) a c, ite_eq_right (by omega)]
    · have z : ((List.range n).map fun k => if m = newest - k then 1 else 0).sum = 0 := by
        refine sum_of_zeros _ fun x hx => ?_
        obtain ⟨k, hk, rfl⟩ := List.mem_map.1 hx
        have := List.mem_range.1 hk
        rw [ite_eq_right (by omega)]
      have d : m = newest - n := by omega
      rw [z, ← d]; simp

/-- Every shown week counts in one month, the one in which its survey starts. -/
@[rule "B-BR-HIST-19"]
theorem every_week_counts_in_one_month (newest first : Nat) (l : List Point)
    (h : ∀ p ∈ l, first ≤ p.month ∧ p.month ≤ newest) :
    ((List.range (newest + 1 - first)).map fun k => (ofMonth (newest - k) l).length).sum = l.length := by
  induction l with
  | nil =>
    refine sum_of_zeros _ fun x hx => ?_
    obtain ⟨k, _, rfl⟩ := List.mem_map.1 hx; rfl
  | cons p l ih =>
    have t := ih fun q m => h q (List.mem_cons_of_mem _ m)
    have b := h p (List.mem_cons_self ..)
    have o := one_place newest p.month (newest + 1 - first) (by omega) b.2 (by omega)
    have e : ∀ n, ((List.range n).map fun k => (ofMonth (newest - k) (p :: l)).length).sum =
        ((List.range n).map fun k => if p.month = newest - k then 1 else 0).sum +
          ((List.range n).map fun k => (ofMonth (newest - k) l).length).sum := by
      intro n
      induction n with
      | zero => rfl
      | succ n i =>
        simp only [List.range_succ, List.map_append, List.sum_append, i, List.map_cons, List.map_nil, List.sum_cons,
          List.sum_nil, Nat.add_zero]
        have : (ofMonth (newest - n) (p :: l)).length =
            (if p.month = newest - n then 1 else 0) + (ofMonth (newest - n) l).length := by
          simp only [ofMonth, List.filter_cons]
          by_cases c : p.month = newest - n <;> simp [c] <;> omega
        omega
    rw [e, o, t, List.length_cons]; omega

/-- Weeks between two starts. Two surveys rarely start on other days of the week. -/
def weeksBetween (a b : Nat) : Nat := (b - a + 3) / 7

/-- One line of `historyChanges`: the mean of that week, the difference until the newest one and its tenths of 1%. -/
def change (last : Point) (l : List Point) (back : Nat) : Option (Nat × Int × Nat) :=
  (l.reverse.find? fun p => decide (weeksBetween p.day last.day = back)).map fun p =>
    let earlier := mean p.sellers p.total
    let delta : Int := (mean last.sellers last.total : Int) - earlier
    (earlier, delta, (delta.natAbs * 2000 + earlier) / (2 * earlier))

/-- A change is counted from the survey of the asked week and never from a neighbour of it. -/
@[rule "B-BR-HIST-19"]
theorem a_change_never_takes_a_neighbour (last : Point) (l : List Point) (back m t : Nat) (d : Int)
    (h : change last l back = some (m, d, t)) :
    ∃ p ∈ l, m = mean p.sellers p.total ∧ d = (mean last.sellers last.total : Int) - m ∧
      7 * back ≤ last.day - p.day + 3 ∧ last.day - p.day ≤ 7 * back + 3 := by
  obtain ⟨p, e, q⟩ := Option.map_eq_some_iff.1 h
  have w : weeksBetween p.day last.day = back := by simpa using List.find?_some e
  simp only [weeksBetween] at w
  simp only [Prod.mk.injEq] at q
  exact ⟨p, List.mem_reverse.1 (List.mem_of_find?_eq_some e), q.1.symm, by rw [← q.1]; exact q.2.1.symm, by omega,
    by omega⟩

/-- A week without figures is told as such. -/
@[rule "B-BR-HIST-19"]
theorem a_missing_week_has_no_change (last : Point) (l : List Point) (back : Nat) :
    change last l back = none ↔ ∀ p ∈ l, weeksBetween p.day last.day ≠ back := by
  simp only [change, Option.map_eq_none_iff, List.find?_eq_none, List.mem_reverse, decide_eq_true_eq, ne_eq]

/-! ### Cases for the code -/

def optionJson (o : Option Nat) : Json := (o.map toJson).getD Json.null

def reason (s : State) (f : Nat) : String :=
  match s.releases.find? fun r => decide (r.id = f) with
  | none => "untracked"
  | some r => if tombstone s r then "withdrawn" else "superseded"

def keepCase (s : State) (folders : List Nat) : Json :=
  vector (Json.mkObj [("current", s.current), ("previous", optionJson s.previous), ("revoked", toJson s.revoked),
      ("folders", toJson folders), ("releases", Json.arr (s.releases.map fun (r : Release) => Json.mkObj [("id", r.id),
        ("withdrawn", r.withdrawn), ("pin", r.pin)]).toArray)])
    (Json.mkObj [("fallback", optionJson (fallback s)),
      ("removed", Json.arr ((removed s folders).map fun (f : Nat) =>
        Json.mkObj [("id", f), ("reason", reason s f)]).toArray),
      ("entries", toJson ((after s).releases.map Release.id))])

def keepCases : Array Json :=
  let r (id : Nat) : Release := { id := id }
  let w (id : Nat) : Release := { id := id, withdrawn := true }
  let o (id pin : Nat) : Release := { id := id, pin := pin }
  let sets : List (List Release) :=
    [[r 1], [r 1, r 2], [r 1, r 2, r 3, r 4], [r 1, w 2, r 3, r 4], [w 1, w 2, r 3, r 4],
    [r 1, r 2, o 3 7, o 4 8], [o 1 5, o 2 6, o 3 7, o 4 8], [r 1, o 2 6, w 3, o 4 8], [r 2, r 1, o 3 7, r 4],
    [r 1, r 2, { id := 3, withdrawn := true, pin := 7 }, r 4]]
  (sets.flatMap fun (l : List Release) =>
    let current := (l.getLast?.map (·.id)).getD 0
    [none, some 1, some 3].flatMap fun (p : Option Nat) => [[], [7]].map fun (revoked : List Nat) =>
      keepCase ⟨current, if p = some current then none else p, l, revoked⟩ [1, 2, 3, 4, 9]).toArray ++
  -- A withdrawal went back to an older release: the state calls the withdrawn one the previous release.
  #[keepCase ⟨1, some 2, [r 1, w 2], []⟩ [1, 2], keepCase ⟨1, some 2, [r 1, r 2], []⟩ [1, 2],
    keepCase ⟨1, some 3, [r 1, r 2, w 3], []⟩ [1, 2, 3], keepCase ⟨3, some 2, [r 1, w 2, r 3], []⟩ [1, 2, 3],
    -- The same for an official identity: revoked with the mark, revoked without it, another one revoked, only paused.
    keepCase ⟨1, some 2, [r 1, { id := 2, withdrawn := true, pin := 7 }], [7]⟩ [1, 2],
    keepCase ⟨1, some 2, [r 1, o 2 7], [7]⟩ [1, 2], keepCase ⟨1, some 2, [r 1, o 2 7], [8]⟩ [1, 2],
    keepCase ⟨1, some 2, [r 1, { id := 2, withdrawn := true, pin := 7 }], []⟩ [1, 2],
    -- The release that is served stays, and one that the state does not list is not a withdrawn one.
    keepCase ⟨2, some 1, [w 1, o 2 7], [7]⟩ [1, 2], keepCase ⟨2, some 5, [r 1, r 2], []⟩ [1, 2, 5]]

def weeksCase (weeks : Nat) (points : List Nat) : Json :=
  vector (Json.mkObj [("weeks", weeks), ("points", toJson points)])
    (Json.mkObj [("chart", toJson (chart weeks points)), ("place", table false points), ("city", table true points),
      ("listed", indexable (table false points)), ("runs", toJson ((runs (chart weeks points)).map List.length))])

def weeksCases : Array Json :=
  let upTo (n : Nat) : List Nat := List.range n
  #[weeksCase 1 [0], weeksCase 2 [0, 1], weeksCase 3 [0, 2], weeksCase 10 [0, 1, 2, 3, 6, 8, 9], weeksCase 25 (upTo 25),
    weeksCase 26 (upTo 26), weeksCase 27 (upTo 26), weeksCase 52 (upTo 52), weeksCase 53 (upTo 53), weeksCase 53 [0, 1],
    weeksCase 53 [0, 52], weeksCase 54 [1, 2], weeksCase 54 [0, 1, 2], weeksCase 60 (upTo 9), weeksCase 60 (upTo 10),
    weeksCase 104 (upTo 104), weeksCase 104 (upTo 52), weeksCase 104 (upTo 53), weeksCase 104 (upTo 54),
    weeksCase 104 ((upTo 104).filter (· % 4 == 3)), weeksCase 104 ((upTo 104).filter (· % 5 != 0)), weeksCase 5 [4],
    weeksCase 104 ((upTo 26).map (· + 78)), weeksCase 104 ((upTo 25).map (· + 79))]

def pointJson (p : Point) : Json := Json.mkObj [("month", p.month), ("day", p.day), ("sellers", p.sellers),
  ("total", p.total), ("low", p.low), ("high", p.high)]

def monthsCase (newest : Nat) (l : List Point) : Json :=
  vector (Json.mkObj [("newest", newest), ("points", Json.arr (l.map pointJson).toArray)])
    (Json.arr ((months newest ((l.head?.map Point.month).getD 0) l).map fun (m : Nat × Option Row) =>
      Json.mkObj [("month", m.1), ("row", match m.2 with
        | none => Json.null
        | some r => Json.mkObj [("weeks", r.weeks), ("low", r.low), ("mean", r.mean), ("high", r.high)])]).toArray)

def monthsCases : Array Json :=
  let p (month day sellers price low high : Nat) : Point := ⟨month, day, sellers, sellers * price, low, high⟩
  let long := (List.range 24).filterMap fun (i : Nat) =>
    if i % 7 = 3 then none else
      some (p (i / 2) (1 + 14 * (i % 2)) (5 + i % 4) (5000 + 13 * i) (4900 - i) (5100 + 3 * i))
  #[monthsCase 3 [p 3 1 5 5000 4900 5100], monthsCase 5 [p 3 1 5 5000 4900 5100],
    monthsCase 3 [p 3 1 5 5000 4900 5100, p 3 8 95 6000 4950 6100],
      monthsCase 3 [p 3 1 5 5000 4950 5000, p 3 8 5 6000 4900 5900],
    monthsCase 3 [p 1 1 5 5000 4900 5100, p 3 8 5 6000 5900 6100],
      monthsCase 13 [p 11 28 7 5001 4900 5100, p 12 4 6 5000 4800 5300],
    monthsCase 0 [⟨0, 1, 6, 30003, 5000, 5001⟩], monthsCase 0 [⟨0, 1, 6, 30002, 5000, 5001⟩],
    monthsCase 0 [⟨0, 1, 5, 25002, 5000, 5001⟩, ⟨0, 8, 5, 25003, 5000, 5001⟩], monthsCase 11 long, monthsCase 12 long]

def changesCase (l : List Point) : Json :=
  let last := (l.getLast?).getD ⟨0, 0, 5, 0, 0, 0⟩
  vector (Json.arr (l.map pointJson).toArray)
    (Json.arr (([4, 12, 52].map fun (b : Nat) => match change last l b with
      | none => Json.null
      | some (m, d, t) => Json.mkObj [("mean", m), ("delta", toJson d), ("tenths", t)])).toArray)

def changesCases : Array Json :=
  let p (day price : Nat) : Point := ⟨0, day, 10, 10 * price, price, price⟩
  let last := p 400 5000
  let one := [21, 24, 25, 28, 31, 32, 35, 80, 81, 84, 87, 88, 360, 361, 364, 367, 368, 371].map fun (d : Nat) =>
    [p (400 - d) 4900, last]
  let prices := [2500, 4997, 4998, 4999, 5000, 5001, 5002, 5003, 5500, 10000].map fun (q : Nat) => [p 372 q, last]
  let more := [[last], [p 36 4000, p 316 4500, p 372 4800, last], [p 370 4700, p 372 4800, last],
    [p 365 4700, p 379 4800, last], [⟨0, 372, 7, 35004, 5000, 5001⟩, ⟨0, 400, 6, 30003, 5000, 5001⟩]]
  ((one ++ prices ++ more).map changesCase).toArray

def vectors : List Vectors :=
  [⟨"prices/release-keep", ["B-BR-ESP-REL-01"], keepCases⟩,
   ⟨"prices/history-weeks", ["B-BR-HIST-18", "B-BR-HIST-19", "B-BR-HIST-20"], weeksCases⟩,
   ⟨"prices/history-months", ["B-BR-HIST-19"], monthsCases⟩,
   ⟨"prices/history-changes", ["B-BR-HIST-19"], changesCases⟩]

end Abastevo.PricesRelease

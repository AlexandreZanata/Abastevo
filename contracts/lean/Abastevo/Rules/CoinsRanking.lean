import Abastevo.Kernel.Contract

/-! The price ranking of one survey: exact averages, stable ties and honest coverage
(`docs/product/vehicles-and-occurrences.md`, B-BR-MEX-09). Prices are thousandths of a real. -/

namespace Abastevo.CoinsRanking

open Lean

/-! ### Stations by observed price -/

/-- One latest observation of a station. The number stands for its UUID. -/
structure Station where
  id : Nat
  price : Int
  deriving DecidableEq, Repr

/-- `a` comes before `b` on the page: the price decides, and the station when the prices are equal. -/
def before (descending : Bool) (a b : Station) : Prop :=
  (if descending then b.price < a.price else a.price < b.price) ∨ (a.price = b.price ∧ a.id < b.id)

instance (d : Bool) (a b : Station) : Decidable (before d a b) := by unfold before; infer_instance

def insert (d : Bool) (x : Station) : List Station → List Station
  | [] => [x]
  | y :: rest => if before d x y then x :: y :: rest else y :: insert d x rest

def ordered (d : Bool) (l : List Station) : List Station := l.foldr (insert d) []

/-- The next page starts after this position. -/
def afterCursor (d : Bool) (cursor : Option Station) (l : List Station) : List Station :=
  match cursor with
  | none => l
  | some c => l.filter fun s => before d c s

/-- `BuildRanking` for `OBSERVATION_PRICE`: the page and the position that the next one starts after. -/
def page (d : Bool) (limit : Nat) (cursor : Option Station) (l : List Station) : List Station × Option Station :=
  let rest := afterCursor d cursor (ordered d l)
  (rest.take limit, if limit < rest.length then (rest.take limit).getLast? else none)

theorem before_trans (d : Bool) (a b c : Station) (h : before d a b) (k : before d b c) : before d a c := by
  unfold before at *; cases d <;> simp only [Bool.false_eq_true, ite_true, ite_false] at * <;> omega

/-- Two stations never share a place: the order says which one comes first, always the same way. -/
@[rule "B-BR-MEX-09"]
theorem ties_have_one_order (d : Bool) (a b : Station) (n : a.id ≠ b.id) :
    (before d a b ∨ before d b a) ∧ ¬ (before d a b ∧ before d b a) := by
  unfold before; cases d <;> simp only [Bool.false_eq_true, ite_true, ite_false] <;> omega

/-- The stations stand in the order of the page. -/
def Sorted (d : Bool) (l : List Station) : Prop := l.Pairwise (before d)

theorem mem_insert (d : Bool) (x y : Station) (l : List Station) : y ∈ insert d x l ↔ y = x ∨ y ∈ l := by
  induction l with
  | nil => simp [insert]
  | cons z rest ih =>
    unfold insert; split
    · simp
    · simp only [List.mem_cons, ih]
      constructor
      · rintro (h | h | h) <;> simp [h]
      · rintro (h | h | h) <;> simp [h]

theorem insert_sorted (d : Bool) (x : Station) (l : List Station) (s : Sorted d l) (n : ∀ y ∈ l, y.id ≠ x.id) :
    Sorted d (insert d x l) := by
  induction l with
  | nil => simp [insert, Sorted]
  | cons z rest ih =>
    unfold Sorted at *
    rw [List.pairwise_cons] at s
    unfold insert
    split
    · rename_i h
      rw [List.pairwise_cons, List.pairwise_cons]
      refine ⟨fun y m => ?_, s⟩
      rcases List.mem_cons.mp m with e | m
      · exact e ▸ h
      · exact before_trans d _ _ _ h (s.1 y m)
    · rename_i h
      have o := (ties_have_one_order d z x (n z (by simp))).1.resolve_right h
      rw [List.pairwise_cons]
      refine ⟨fun y m => ?_, ih s.2 fun y m => n y (by simp [m])⟩
      rcases (mem_insert d x y rest).mp m with e | m
      · exact e ▸ o
      · exact s.1 y m

theorem mem_ordered (d : Bool) (l : List Station) (y : Station) : y ∈ ordered d l ↔ y ∈ l := by
  induction l with
  | nil => simp [ordered]
  | cons x rest ih =>
    have e : ordered d (x :: rest) = insert d x (ordered d rest) := rfl
    rw [e, mem_insert, ih]; simp

theorem ordered_sorted (d : Bool) (l : List Station) (n : l.Pairwise fun a b => a.id ≠ b.id) :
    Sorted d (ordered d l) := by
  induction l with
  | nil => simp [ordered, Sorted]
  | cons x rest ih =>
    rw [List.pairwise_cons] at n
    exact insert_sorted d x _ (ih n.2) fun y m => Ne.symm (n.1 y ((mem_ordered d rest y).mp m))

/-- The first station of the ranking has the highest observed price, or the lowest one in the other order: nobody can
buy the first place, and nothing but the survey decides it. -/
@[rule "B-BR-MEX-09"]
theorem the_first_place_is_the_extreme_price (d : Bool) (l : List Station)
    (n : l.Pairwise fun a b => a.id ≠ b.id) (first : Station) (rest : List Station)
    (h : ordered d l = first :: rest) :
    ∀ s ∈ l, if d then s.price ≤ first.price else first.price ≤ s.price := by
  intro s m
  have k : s ∈ first :: rest := h ▸ (mem_ordered d l s).mpr m
  have o := ordered_sorted d l n
  rw [h] at o
  rcases List.mem_cons.mp k with e | k
  · subst e; split <;> omega
  · have b := (List.pairwise_cons.mp o).1 s k
    unfold before at b
    cases d <;> simp only [Bool.false_eq_true, ite_true, ite_false] at * <;> omega

/-- The page after the last station of a page begins exactly with the station that comes next: no station is left out
between two pages and none is shown twice. -/
@[rule "B-BR-MEX-09"]
theorem the_next_page_continues (d : Bool) (whole front back : List Station) (last : Station)
    (s : Sorted d whole) (e : whole = front ++ [last] ++ back) :
    afterCursor d (some last) whole = back := by
  subst e
  unfold Sorted at s
  rw [List.append_assoc, List.pairwise_append] at s
  obtain ⟨_, tail, cross⟩ := s
  rw [List.singleton_append, List.pairwise_cons] at tail
  have irr : ∀ x, ¬ before d x x := by
    intro x; unfold before; cases d <;> simp
  have a : front.filter (fun x => decide (before d last x)) = [] := by
    rw [List.filter_eq_nil_iff]
    intro x m
    have b := cross x m last (by simp)
    simp only [decide_eq_true_eq]
    exact fun c => irr _ (before_trans d _ _ _ b c)
  have b : back.filter (fun x => decide (before d last x)) = back := by
    rw [List.filter_eq_self]
    intro x m; simpa using tail.1 x m
  simp [afterCursor, List.filter_append, a, b, irr last]

/-! ### Averages of places -/

/-- What one city adds: the sum of one latest observation for each station, and how many there are. -/
structure City where
  state : Nat
  code : Nat
  sum : Nat
  count : Nat
  low : Nat
  high : Nat
  deriving DecidableEq, Repr

/-- An average keeps its denominator; the fraction is in its lowest terms. -/
structure Mean where
  state : Nat
  code : Nat
  top : Nat
  bottom : Nat
  low : Nat
  high : Nat
  observations : Nat
  deriving DecidableEq, Repr

/-- `newAreaAggregate`. A place without an observation has no average. -/
def mean (c : City) : Option Mean :=
  if c.count = 0 ∨ c.high < c.low then none
  else
    let g := Nat.gcd c.sum c.count
    some ⟨c.state, c.code, c.sum / g, c.count / g, c.low, c.high, c.count⟩

/-- `buildAreaAggregates` by state: the cities of one state join their sums and their counts. -/
def join (cities : List City) (state : Nat) : City :=
  (cities.filter (·.state = state)).foldl
    (fun a c => ⟨state, 0, a.sum + c.sum, a.count + c.count, min a.low c.low, max a.high c.high⟩)
    (match (cities.filter (·.state = state)).head? with
      | some c => ⟨state, 0, 0, 0, c.low, c.high⟩
      | none => ⟨state, 0, 0, 0, 0, 0⟩)

/-- The average is the exact sum over the exact number of observations, never a rounded number. -/
@[rule "B-BR-MEX-09"]
theorem an_average_is_exact_and_keeps_its_denominator (c : City) (m : Mean) (h : mean c = some m) :
    m.top * c.count = c.sum * m.bottom ∧ 0 < m.bottom ∧ m.observations = c.count := by
  unfold mean at h
  split at h
  · contradiction
  · rename_i k
    simp only [not_or] at k
    injection h with h; subst h
    have g : 0 < Nat.gcd c.sum c.count := Nat.gcd_pos_of_pos_right _ (by omega)
    obtain ⟨x, hx⟩ := Nat.gcd_dvd_left c.sum c.count
    obtain ⟨y, hy⟩ := Nat.gcd_dvd_right c.sum c.count
    have tx : c.sum / Nat.gcd c.sum c.count = x := by
      rw [Nat.div_eq_iff_eq_mul_right g ⟨x, hx⟩]; exact hx
    have ty : c.count / Nat.gcd c.sum c.count = y := by
      rw [Nat.div_eq_iff_eq_mul_right g ⟨y, hy⟩]; exact hy
    simp only [tx, ty]
    refine ⟨?_, ?_, trivial⟩
    · calc x * c.count = x * (Nat.gcd c.sum c.count * y) := by rw [← hy]
        _ = (Nat.gcd c.sum c.count * x) * y := by rw [Nat.mul_left_comm, Nat.mul_assoc]
        _ = c.sum * y := by rw [← hx]
    · rcases Nat.eq_zero_or_pos y with z | z
      · rw [z, Nat.mul_zero] at hy; omega
      · exact z

theorem join_adds (l : List City) (s : Nat) (a : City) :
    (l.foldl (fun a c => (⟨s, 0, a.sum + c.sum, a.count + c.count, min a.low c.low, max a.high c.high⟩ : City)) a).sum
      = a.sum + (l.map City.sum).sum ∧
    (l.foldl (fun a c => (⟨s, 0, a.sum + c.sum, a.count + c.count, min a.low c.low, max a.high c.high⟩ : City)) a).count
      = a.count + (l.map City.count).sum := by
  induction l generalizing a with
  | nil => simp
  | cons c rest ih =>
    have := ih ⟨s, 0, a.sum + c.sum, a.count + c.count, min a.low c.low, max a.high c.high⟩
    simp only [List.foldl_cons, List.map_cons, List.sum_cons]
    exact ⟨by rw [this.1]; simp only; omega, by rw [this.2]; simp only; omega⟩

/-- The average of a state weighs every observation the same: it is made of the sums and the counts of its cities,
never of their averages. -/
@[rule "B-BR-MEX-09"]
theorem a_state_weighs_each_observation_once (cities : List City) (state : Nat) :
    (join cities state).sum = ((cities.filter (·.state = state)).map City.sum).sum ∧
    (join cities state).count = ((cities.filter (·.state = state)).map City.count).sum := by
  unfold join
  have := fun a => join_adds (cities.filter (·.state = state)) state a
  constructor
  · rw [(this _).1]; split <;> simp
  · rw [(this _).2]; split <;> simp

/-- Why it matters: two cities can average 6.00 and 5.00 while the state averages 5.10, not 5.50. -/
theorem the_average_of_averages_is_another_number :
    mean (join [⟨1, 1, 6000, 1, 6000, 6000⟩, ⟨1, 2, 45000, 9, 5000, 5000⟩] 1) =
      some ⟨1, 0, 5100, 1, 5000, 6000, 10⟩ := by decide

/-! ### Cases for the code -/

def stationJson (s : Station) : Json := toJson [(s.id : Int), s.price]

def pageCase (d : Bool) (limit : Nat) (cursor : Option Station) (l : List Station) : Json :=
  let p := page d limit cursor l
  vector (Json.mkObj [("descending", d), ("limit", limit), ("after", (cursor.map stationJson).getD Json.null),
      ("stations", Json.arr (l.map stationJson).toArray)])
    (Json.mkObj [("stations", Json.arr (p.1.map stationJson).toArray),
      ("next", (p.2.map stationJson).getD Json.null)])

def pageCases : Array Json :=
  let l : List Station := [⟨5, 5990⟩, ⟨2, 6190⟩, ⟨9, 5990⟩, ⟨1, 6190⟩, ⟨7, 5490⟩, ⟨3, 5990⟩]
  let lists := [[], [⟨4, 1⟩], l, l.reverse, [⟨8, 5990⟩, ⟨6, 5990⟩, ⟨4, 5990⟩]]
  let whole := [true, false].flatMap fun d => lists.flatMap fun x => [1, 2, 3, 5, 6, 7, 100].map fun n =>
    pageCase d n none x
  let next := [true, false].flatMap fun d => ([⟨5, 5990⟩, ⟨9, 5990⟩, ⟨4, 5990⟩, ⟨1, 6190⟩, ⟨7, 5490⟩, ⟨0, 0⟩,
    ⟨0, 9999⟩, ⟨6, 5991⟩] : List Station).flatMap fun c => [1, 2, 100].map fun n => pageCase d n (some c) l
  (whole ++ next).toArray

/-- `mean a ≤ mean b` without a division. -/
def meanBefore (d : Bool) (a b : Mean) : Bool :=
  let x := a.top * b.bottom; let y := b.top * a.bottom
  if x = y then decide (a.state < b.state ∨ (a.state = b.state ∧ a.code < b.code))
  else if d then decide (y < x) else decide (x < y)

def insertMean (d : Bool) (x : Mean) : List Mean → List Mean
  | [] => [x]
  | y :: rest => if meanBefore d x y then x :: y :: rest else y :: insertMean d x rest

/-- The areas of one query, or nothing when a city cannot have an average: the code refuses the whole answer. -/
def areas (d byState : Bool) (cities : List City) : Option (List Mean) :=
  let places := if byState then (cities.map City.state).eraseDups.map (join cities) else cities
  (places.mapM mean).map fun l => l.foldr (insertMean d) []

def areaCase (d byState : Bool) (cities : List City) : Json :=
  vector (Json.mkObj [("descending", d), ("by_state", byState), ("cities", toJson (cities.map fun c =>
      [c.state, c.code, c.sum, c.count, c.low, c.high]))])
    (match areas d byState cities with
      | none => Json.null
      | some l => toJson (l.map fun m => [m.state, m.code, m.top, m.bottom, m.low, m.high, m.observations]))

def areaCases : Array Json :=
  let a : City := ⟨1, 10, 6000, 1, 6000, 6000⟩
  let b : City := ⟨1, 11, 45000, 9, 4900, 5100⟩
  let c : City := ⟨2, 20, 11000, 2, 5400, 5600⟩
  let e : City := ⟨2, 21, 16501, 3, 5490, 5510⟩
  let f : City := ⟨3, 30, 5500, 1, 5500, 5500⟩
  let lists := [[], [a], [a, b], [b, a], [a, b, c], [c, f], [f, c], [a, b, c, e, f], [f, e, c, b, a], [c, a, e, b],
    [{ a with count := 0 }], [a, { b with high := 4000 }], [{ a with sum := 0, low := 0 }], [e], [c, e]]
  ([true, false].flatMap fun d => [true, false].flatMap fun s => lists.map (areaCase d s)).toArray

def vectors : List Vectors :=
  [⟨"coins/ranking-page", ["B-BR-MEX-09"], pageCases⟩, ⟨"coins/ranking-mean", ["B-BR-MEX-09"], areaCases⟩]

end Abastevo.CoinsRanking

import Abastevo.Kernel.Contract

/-! Community reads of Abastevo Coins: city goal, monthly ranking and own standing
(`docs/product/community/coins.md`, B-BR-COIN-21, -23, -25). -/

namespace Abastevo.CoinsCommunity

open Lean

/-! ### The goal of a city (B-BR-COIN-21) -/

/-- `domain.WeeklyGoal`. -/
def goal (stations : Nat) : Nat := min stations (max 5 ((stations + 3) / 4))

/-- A city can always reach its goal, also a city with less than five stations. -/
@[rule "B-BR-COIN-21"]
theorem the_goal_is_never_more_than_the_city (n : Nat) : goal n ≤ n ∧ (5 ≤ n → 5 ≤ goal n) := by
  unfold goal; omega

/-- From 20 stations on, the goal is the smallest number that is a quarter of them. -/
@[rule "B-BR-COIN-21"]
theorem the_goal_is_a_quarter_rounded_up (n : Nat) (h : 20 ≤ n) : n ≤ 4 * goal n ∧ 4 * (goal n - 1) < n := by
  unfold goal; omega

/-- A city that grows never gets an easier goal. -/
@[rule "B-BR-COIN-21"]
theorem more_stations_never_lower_the_goal (a b : Nat) (h : a ≤ b) : goal a ≤ goal b := by
  unfold goal; omega

/-! ### The months of the ranking (B-BR-COIN-23). A month is its year and its number, in Brasília. -/

abbrev Month := Nat × Nat

def index (m : Month) : Nat := 12 * m.1 + m.2 - 1
def ofIndex (i : Nat) : Month := (i / 12, i % 12 + 1)
def valid (m : Month) : Bool := decide (1 ≤ m.2) && decide (m.2 ≤ 12)

/-- `domain.ParseMonth`: the month and the one where it ends, or a refusal. -/
def parse (now : Month) (value : Option Month) : Option (Month × Month) :=
  let start := value.getD now
  if valid start = false then none
  else if index now < index start ∨ index start + 11 < index now then none
  else some (start, ofIndex (index start + 1))

theorem index_ofIndex (i : Nat) : index (ofIndex i) = i := by simp only [index, ofIndex]; omega

theorem valid_ofIndex (i : Nat) : valid (ofIndex i) = true := by
  simp only [valid, Bool.and_eq_true, decide_eq_true_eq]
  simp only [ofIndex]; omega

/-- The ranking answers the current month and the eleven before it, over any turn of the year. -/
@[rule "B-BR-COIN-23"]
theorem twelve_months_are_answered (now : Month) (k : Nat) (h : k ≤ index now) :
    (parse now (some (ofIndex (index now - k)))).isSome = true ↔ k ≤ 11 := by
  have v := valid_ofIndex (index now - k)
  simp only [parse, Option.getD_some, v, index_ofIndex]
  by_cases c : index now < index now - k ∨ index now - k + 11 < index now
  · simp only [c, ite_true, Bool.true_eq_false, ite_false, Option.isSome_none]; constructor
    · intro x; contradiction
    · omega
  · simp only [c, Bool.true_eq_false, ite_false, Option.isSome_some, true_iff]; omega

/-- An answered month is one of the last twelve and never a future one, and it ends where the next one starts, so no
day belongs to two of them. -/
@[rule "B-BR-COIN-23"]
theorem a_month_ends_where_the_next_one_starts (now m : Month) (value : Option Month) (stop : Month)
    (h : parse now value = some (m, stop)) :
    index m ≤ index now ∧ index now ≤ index m + 11 ∧ index stop = index m + 1 ∧ valid stop = true := by
  unfold parse at h
  simp only at h
  split at h
  · contradiction
  · split at h
    · contradiction
    · simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨a, b⟩ := h; subst a; subst b
      exact ⟨by omega, by omega, index_ofIndex _, valid_ofIndex _⟩

/-! ### Places (B-BR-COIN-23, -25). A driver is the order of the public alias. -/

structure Line where
  driver : Nat
  visits : Nat
  deriving DecidableEq, Repr

/-- More visits first, and on a tie the alias. -/
def ahead (a b : Line) : Bool :=
  decide (b.visits < a.visits) || (decide (a.visits = b.visits) && decide (a.driver < b.driver))

/-- The others of the board that are ahead: the own line may be older than the own count. -/
def others (board : List Line) (me : Line) : List Line :=
  board.filter fun o => decide (o.driver ≠ me.driver) && ahead o me

/-- `MonthBoard.Place`: the place and the visits of the place above, zero for the first. -/
def place (board : List Line) (me : Line) : Nat := (others board me).length + 1
def above (board : List Line) (me : Line) : Nat := (((others board me).map Line.visits).min?).getD 0

theorem ahead_trans (a b c : Line) (h : ahead a b = true) (k : ahead b c = true) : ahead a c = true := by
  simp only [ahead, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq] at *; omega

theorem not_ahead_of_itself (a : Line) : ahead a a = false := by simp [ahead]

/-- One of two different drivers is ahead, so the order has no ties. -/
theorem ahead_total (a b : Line) (h : a.driver ≠ b.driver) : ahead a b = true ∨ ahead b a = true := by
  simp only [ahead, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]; omega

theorem filter_shorter (l : List Line) (p q : Line → Bool) (h : ∀ x ∈ l, p x = true → q x = true) (x : Line)
    (m : x ∈ l) (n : p x = false) (y : q x = true) : (l.filter p).length < (l.filter q).length := by
  induction l with
  | nil => simp at m
  | cons a rest ih =>
    have le : (rest.filter p).length ≤ (rest.filter q).length := by
      rw [← List.countP_eq_length_filter, ← List.countP_eq_length_filter]
      exact List.countP_mono_left fun z hz => h z (List.mem_cons_of_mem _ hz)
    by_cases e : a = x
    · subst e; simp [n, y]; omega
    · have m' : x ∈ rest := by rcases List.mem_cons.mp m with k | k
                               · exact absurd k.symm e
                               · exact k
      have i := ih (fun z hz => h z (List.mem_cons_of_mem _ hz)) m'
      by_cases pa : p a = true
      · simp [pa, h a (by simp) pa]; exact i
      · by_cases qa : q a = true
        · simp [pa, qa]; omega
        · simp [pa, qa]; exact i

/-- Two drivers of a board never share a place: the one that is ahead has the smaller number. -/
@[rule "B-BR-COIN-23"]
theorem the_one_ahead_has_the_better_place (board : List Line) (a b : Line) (ha : a ∈ board)
    (one : ∀ x ∈ board, ∀ y ∈ board, x.driver = y.driver → x = y) (hb : b ∈ board) (h : ahead a b = true) :
    place board a < place board b := by
  have d : a.driver ≠ b.driver := by
    intro e; have := one a ha b hb e; subst this; rw [not_ahead_of_itself] at h; contradiction
  unfold place others
  have := filter_shorter board (fun o => decide (o.driver ≠ a.driver) && ahead o a)
    (fun o => decide (o.driver ≠ b.driver) && ahead o b) (fun x hx hp => by
      simp only [Bool.and_eq_true, decide_eq_true_eq] at hp ⊢
      have t := ahead_trans x a b hp.2 h
      refine ⟨fun e => ?_, t⟩
      have := one x hx b hb e; subst this; rw [not_ahead_of_itself] at t; contradiction)
    a ha (by simp) (by simp [d, h])
  omega

/-- The own place, which leaves the own line out, is the place that the public list shows. -/
@[rule "B-BR-COIN-25"]
theorem the_own_place_is_the_one_of_the_list (board : List Line) (me : Line) (hm : me ∈ board)
    (one : ∀ x ∈ board, ∀ y ∈ board, x.driver = y.driver → x = y) :
    place board me = (board.filter fun o => ahead o me).length + 1 := by
  unfold place others
  congr 2
  apply List.filter_congr
  intro x hx
  by_cases e : x.driver = me.driver
  · have := one x hx me hm e; subst this; simp [not_ahead_of_itself]
  · simp [e]

/-- One more visit never costs a place, also when the count of the others is older. -/
@[rule "B-BR-COIN-25"]
theorem a_new_visit_never_costs_a_place (board : List Line) (driver v w : Nat) (h : v ≤ w) :
    place board ⟨driver, w⟩ ≤ place board ⟨driver, v⟩ := by
  unfold place others
  rw [← List.countP_eq_length_filter, ← List.countP_eq_length_filter]
  apply Nat.succ_le_succ
  apply List.countP_mono_left
  intro x _ hx
  simp only [ahead, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at hx ⊢
  omega

/-- The place above has at least as many visits, and the first place has nobody above. -/
@[rule "B-BR-COIN-25"]
theorem the_place_above_has_no_fewer_visits (board : List Line) (me : Line) :
    (place board me = 1 → above board me = 0) ∧ (1 < place board me → me.visits ≤ above board me) := by
  unfold place above
  constructor
  · intro h
    have : others board me = [] := List.length_eq_zero_iff.mp (by omega)
    simp [this]
  · intro h
    cases k : ((others board me).map Line.visits).min? with
    | none =>
      have : others board me = [] := by simpa using List.min?_eq_none_iff.mp k
      simp [this] at h
    | some m =>
      have mem := List.min?_mem k
      obtain ⟨o, ho, e⟩ := List.mem_map.mp mem
      simp only [others, List.mem_filter, ahead, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at ho
      simp only [Option.getD_some]; omega

/-! ### Cases for the code -/

def goalCases : Array Json :=
  ([0, 1, 2, 4, 5, 6, 19, 20, 21, 24, 25, 99, 100, 101, 2000].map fun (n : Nat) =>
    vector (toJson n) (toJson (goal n))).toArray

def monthCases : Array Json :=
  let nows : List (List Nat) := [[2026, 12, 31, 23, 59, 59], [2027, 1, 1, 0, 0, 0], [2027, 1, 31, 23, 59, 59],
    [2027, 2, 1, 0, 0, 0], [2027, 7, 15, 12, 0, 0]]
  (nows.flatMap fun n =>
    let now : Month := (n.getD 0 0, n.getD 1 0)
    let i := index now
    let values := none :: some (2027, 0) :: some (2026, 13) ::
      ([i + 12, i + 1, i, i - 1, i - 10, i - 11, i - 12, i - 13].map fun k => some (ofIndex k))
    values.map fun v => vector (Json.mkObj [("now", toJson n), ("month", toJson v)]) (toJson (parse now v))).toArray

/-- A row of the count: driver, state, city and visits. Zero is an unknown place. -/
abbrev Row := Nat × Nat × Nat × Nat

def inArea (area : Nat × Nat) (r : Row) : Bool :=
  (decide (area.1 = 0) || decide (r.2.1 = area.1)) && (decide (area.2 = 0) || decide (r.2.2.1 = area.2))

/-- The lines of one area, one for each driver that has a visit there. -/
def lines (rows : List Row) (area : Nat × Nat) : List Line :=
  let here := rows.filter (inArea area)
  (here.map fun r => r.1).eraseDups.map fun d =>
    ⟨d, ((here.filter fun r => decide (r.1 = d)).map fun r => r.2.2.2).sum⟩

def boards : List (List Row) :=
  [[], [(1, 1, 11, 3), (0, 2, 21, 1), (2, 1, 12, 2), (0, 1, 12, 2), (3, 0, 0, 1)],
    [(4, 1, 11, 5), (3, 1, 11, 5), (2, 1, 12, 5), (1, 1, 0, 5), (1, 2, 21, 1)]]

def placeCases : Array Json :=
  (boards.flatMap fun rows => [(0, 0), (1, 0), (1, 11), (1, 12), (2, 21), (3, 0)].flatMap fun area =>
    let board := lines rows area
    let top := board.mergeSort fun a b => ahead a b || decide (a = b)
    [(0, 1), (0, 3), (1, 3), (1, 5), (2, 2), (4, 6)].map fun (me : Nat × Nat) =>
      vector (Json.mkObj [("rows", toJson (rows.map fun r => [r.1, r.2.1, r.2.2.1, r.2.2.2])),
          ("area", toJson area), ("driver", toJson me.1), ("visits", toJson me.2)])
        (Json.mkObj [("top", toJson (top.map fun l => (l.driver, l.visits))),
          ("place", toJson (place board ⟨me.1, me.2⟩)), ("above", toJson (above board ⟨me.1, me.2⟩))])).toArray

def vectors : List Vectors :=
  [ ⟨"coins/city-goal", ["B-BR-COIN-21"], goalCases⟩,
    ⟨"coins/ranking-month", ["B-BR-COIN-23"], monthCases⟩,
    ⟨"coins/ranking-place", ["B-BR-COIN-23", "B-BR-COIN-25"], placeCases⟩ ]

end Abastevo.CoinsCommunity

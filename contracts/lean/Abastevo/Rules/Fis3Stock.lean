import Abastevo.Rules.Fis1Ledger

/-! B-BR-FIS-142, 205, 206, 275 and 276: returns by quantity, transfers between places and opening accounts
(`docs/enterprise/fiscal/corrections.md`, `establishments.md`; `internal/modules/fiscalissuance/domain/ledger`). The
functions are the ones of `Fis1Ledger`; this file proves what these rules say of them. -/

namespace Abastevo.Fis3Stock

open Lean Fis1Ledger

/-! ### Returns by quantity (B-BR-FIS-275, 276) -/

theorem share_zero (b : Balance) : b.share 0 = 0 := by simp [Balance.share]

/-- The share of a number of units: `round_half_up(value × units / quantity)`. -/
theorem share_is_rounded_half_up (b : Balance) (x : Int) (hq : 0 < b.q) (h0 : 0 < x) (hx : x ≤ b.q) :
    2 * (b.q * b.share x) ≤ 2 * (b.v * x) + b.q ∧ 2 * (b.v * x) + b.q < 2 * (b.q * b.share x) + 2 * b.q := by
  rw [show b.share x = b.issueCost x by
    rw [Balance.share, ite_eq_right (by omega), Int.min_eq_left hx]]
  exact cost_is_rounded_half_up b x hq

/-- What every accepted return says, before the two kinds are told apart. -/
theorem part_ok {before base remaining : Balance} {source p : Posting} {n : Int}
    (h : returnPart before source base remaining n = .ok p) :
    0 < base.q ∧ 0 < n ∧ n ≤ remaining.q ∧ remaining.q ≤ base.q ∧
      remaining.v = base.v - base.share (base.q - remaining.q) ∧ p.before = before ∧
      p.acquiredAfter = ⟨remaining.q - n, base.v - base.share (base.q - remaining.q + n)⟩ ∧
      (source.kind = .sale → base.q = -source.dq ∧ base.v = source.revenue ∧ p.kind = .customerReturn ∧ p.dq = n ∧
        p.revenue = -(base.share (base.q - remaining.q + n) - base.share (base.q - remaining.q)) ∧
        p.dv = Balance.share ⟨base.q, source.cost⟩ (base.q - remaining.q + n) -
          Balance.share ⟨base.q, source.cost⟩ (base.q - remaining.q) ∧ p.cost = -p.dv ∧ p.expense = 0 ∧
        p.adjustment = 0) ∧
      (source.kind = .purchase → p.kind = .supplierReturn ∧ p.dq = -n ∧ n ≤ before.q ∧ p.dv = -before.issueCost n ∧
        p.adjustment = (base.share (base.q - remaining.q + n) - base.share (base.q - remaining.q)) + p.dv ∧
        p.revenue = 0 ∧ p.cost = 0 ∧ p.expense = 0) := by
  unfold returnPart at h
  split at h
  · cases h
  rename_i shape
  split at h
  · cases h
  rename_i own
  simp only at h
  split at h
  · cases h
  rename_i rest
  split at h
  · cases h
  rename_i few
  have valid : base.valid = true := by cases t : base.valid <;> simp_all
  have bq := (valid_iff _).1 valid
  simp only [not_or] at shape
  have r : remaining.v = base.v - base.share (base.q - remaining.q) := Decidable.not_not.mp rest
  split at h
  · rename_i k
    obtain ⟨e, _⟩ := close_ok h
    subst e
    have own' : base.q = -source.dq ∧ base.v = source.revenue := by
      by_cases x : base.q = -source.dq <;> by_cases y : base.v = source.revenue <;> simp_all
    exact ⟨by omega, by omega, by omega, by omega, r, rfl, rfl,
      fun _ => ⟨own'.1, own'.2, rfl, rfl, by simp only; omega, rfl, rfl, rfl, rfl⟩, fun t => by rw [k] at t; cases t⟩
  · rename_i k
    split at h
    · cases h
    rename_i enough
    obtain ⟨e, _⟩ := close_ok h
    subst e
    exact ⟨by omega, by omega, by omega, by omega, r, rfl, rfl, fun t => absurd t k,
      fun _ => ⟨rfl, rfl, by omega, rfl, by simp only; omega, rfl, rfl, rfl⟩⟩

/-- Several returns of one original. Each names the balance of the pool at its own moment, so sales and purchases may
happen between them. -/
def series (source : Posting) (base : Balance) : Balance → List (Balance × Int) → Except Refusal (List Posting)
  | _, [] => .ok []
  | remaining, (before, n) :: rest =>
    match returnPart before source base remaining n with
    | .error e => .error e
    | .ok p => match series source base p.acquiredAfter rest with
      | .error e => .error e
      | .ok more => .ok (p :: more)

def units (parts : List (Balance × Int)) : Int := (parts.map (·.2)).sum

/-- The parts of a series are the difference of two cumulative shares, whatever their number and size. -/
theorem series_telescopes {source : Posting} {base : Balance} (sale : source.kind = .sale) :
    ∀ {parts : List (Balance × Int)} {remaining : Balance} {l : List Posting},
      series source base remaining parts = .ok l → remaining.q ≤ base.q →
      (l.map (·.dq)).sum = units parts ∧
      (l.map (·.revenue)).sum = -(base.share (base.q - remaining.q + units parts) - base.share (base.q - remaining.q)) ∧
      (l.map (·.cost)).sum = -(Balance.share ⟨base.q, source.cost⟩ (base.q - remaining.q + units parts) -
        Balance.share ⟨base.q, source.cost⟩ (base.q - remaining.q)) := by
  intro parts
  induction parts with
  | nil =>
    intro remaining l h _
    cases h
    exact ⟨rfl, by simp [units], by simp [units]⟩
  | cons x rest ih =>
    obtain ⟨before, n⟩ := x
    intro remaining l h le
    simp only [series] at h
    split at h
    · cases h
    rename_i p e
    split at h
    · cases h
    rename_i more m
    cases h
    obtain ⟨_, pos, few, _, _, _, after, s, _⟩ := part_ok e
    obtain ⟨_, _, _, dq, revenue, dv, cost, _⟩ := s sale
    have aq : p.acquiredAfter.q = remaining.q - n := by rw [after]
    obtain ⟨b, c, d⟩ := ih m (by omega)
    have one : base.q - p.acquiredAfter.q = base.q - remaining.q + n := by omega
    have two : base.q - remaining.q + n + units rest = base.q - remaining.q + units ((before, n) :: rest) := by
      simp only [units, List.map_cons, List.sum_cons]; omega
    rw [one, two] at c d
    have u : units ((before, n) :: rest) = n + units rest := by simp [units]
    simp only [List.map_cons, List.sum_cons]
    omega

/-- However a sale comes back, in one part or in many and whatever happened to the stock between them, the returns of
all its units undo exactly its revenue and exactly its cost. The rounding of the parts neither gains nor loses a
centavo. -/
@[rule "B-BR-FIS-275"]
theorem the_returns_of_a_whole_sale_undo_it_exactly {source : Posting} {base : Balance} (sale : source.kind = .sale)
    {parts : List (Balance × Int)} {l : List Posting} (h : series source base base parts = .ok l)
    (some_ : parts ≠ []) (all : units parts = base.q) :
    (l.map (·.revenue)).sum = -source.revenue ∧ (l.map (·.cost)).sum = -source.cost ∧
      (l.map (·.dq)).sum = -source.dq := by
  obtain ⟨q, r, c⟩ := series_telescopes sale h (Int.le_refl _)
  have first : ∃ before n p, returnPart before source base base n = .ok p := by
    match parts, some_ with
    | (before, n) :: rest, _ =>
      simp only [series] at h
      split at h
      · cases h
      · rename_i p e; exact ⟨before, n, p, e⟩
  obtain ⟨_, _, _, e⟩ := first
  obtain ⟨pos, _, _, _, _, _, _, s, _⟩ := part_ok e
  obtain ⟨bq, bv, _⟩ := s sale
  rw [Int.sub_self, Int.zero_add, all, share_zero, share_all base pos] at r
  rw [Int.sub_self, Int.zero_add, all, share_zero, share_all ⟨base.q, source.cost⟩ pos] at c
  simp only at c
  exact ⟨by omega, by omega, by omega⟩

/-- One return of a sale: revenue and cost go down by their own rounded shares, the units come back to the stock with
their original cost, whatever the current average is, and nobody returns more than what remains. -/
@[rule "B-BR-FIS-275"]
theorem a_customer_return_restores_units_and_original_cost {before base remaining : Balance} {source p : Posting}
    {n : Int}
    (sale : source.kind = .sale) (h : returnPart before source base remaining n = .ok p) :
    0 < n ∧ n ≤ remaining.q ∧ base = ⟨-source.dq, source.revenue⟩ ∧ p.dq = n ∧ p.cost = -p.dv ∧
      p.dv = Balance.share ⟨base.q, source.cost⟩ (base.q - remaining.q + n) -
        Balance.share ⟨base.q, source.cost⟩ (base.q - remaining.q) ∧
      p.revenue = -(base.share (base.q - remaining.q + n) - base.share (base.q - remaining.q)) ∧
      p.expense = 0 ∧ p.adjustment = 0 := by
  obtain ⟨_, pos, few, _, _, _, _, s, _⟩ := part_ok h
  obtain ⟨bq, bv, _, dq, rev, dv, cost, ex, adj⟩ := s sale
  refine ⟨pos, few, ?_, dq, cost, dv, rev, ex, adj⟩
  cases base; simp only at bq bv; rw [bq, bv]

/-- One return to a supplier: the account goes down by the share of the purchase in force, the stock by the current
average cost, and the difference is an adjustment of its own. Revenue, cost of sales and expenses do not change. -/
@[rule "B-BR-FIS-276"]
theorem a_supplier_return_keeps_the_difference_apart {before base remaining : Balance} {source p : Posting} {n : Int}
    (purchase : source.kind = .purchase) (h : returnPart before source base remaining n = .ok p) :
    n ≤ before.q ∧ n ≤ remaining.q ∧ p.dq = -n ∧ p.dv = -before.issueCost n ∧
      p.adjustment = (remaining.v - p.acquiredAfter.v) - before.issueCost n ∧
      remaining.v - p.acquiredAfter.v = base.share (base.q - remaining.q + n) - base.share (base.q - remaining.q) ∧
      p.revenue = 0 ∧ p.cost = 0 ∧ p.expense = 0 := by
  obtain ⟨_, _, few, _, rest, _, after, _, s⟩ := part_ok h
  obtain ⟨_, dq, enough, dv, adj, rev, cost, ex⟩ := s purchase
  have : p.acquiredAfter.v = base.v - base.share (base.q - remaining.q + n) := by rw [after]
  exact ⟨enough, few, dq, dv, by omega, by omega, rev, cost, ex⟩

/-- More units than the pool has, or more than what remains of the purchase, are never returned. -/
@[rule "B-BR-FIS-276"]
theorem a_return_never_takes_what_is_not_there (before base remaining : Balance) (source : Posting) (n : Int)
    (purchase : source.kind = .purchase) (gone : before.q < n ∨ remaining.q < n) :
    ∀ p, returnPart before source base remaining n ≠ .ok p := by
  intro p h
  have := a_supplier_return_keeps_the_difference_apart purchase h
  omega

/-! ### Transfers (B-BR-FIS-205, 206) -/

theorem move_ok {a b : Balance} {n : Int} {o i : Posting} (h : move a b n = .ok (o, i)) :
    a.valid = true ∧ b.valid = true ∧ 0 < n ∧ n ≤ maxQuantity ∧ n ≤ a.q ∧ o = moved a (-n) (-a.issueCost n) ∧
      i = moved b n (a.issueCost n) ∧ o.after.valid = true ∧ i.after.valid = true := by
  unfold move at h
  split at h
  · cases h
  rename_i shape
  split at h
  · cases h
  simp only at h
  split at h
  · cases h
  rename_i ok
  cases h
  simp only [not_or, Bool.not_eq_false] at shape ok
  exact ⟨shape.1, shape.2.1, by omega, by omega, by omega, rfl, rfl, ok.1, ok.2⟩

/-- A transfer takes units and centavos from one place and puts the same units and the same centavos in the other. The
company keeps its quantity and its value, and no result of either place changes. -/
@[rule "B-BR-FIS-205"]
theorem a_transfer_creates_and_loses_nothing {a b : Balance} {n : Int} {o i : Posting} (h : move a b n = .ok (o, i)) :
    o.after.q + i.after.q = a.q + b.q ∧ o.after.v + i.after.v = a.v + b.v ∧ i.dq = n ∧ o.dq = -n ∧ o.dv = -i.dv ∧
      (∀ p ∈ [o, i], p.revenue = 0 ∧ p.cost = 0 ∧ p.expense = 0 ∧ p.adjustment = 0 ∧ p.opening = 0) := by
  obtain ⟨_, _, _, _, _, rfl, rfl, _, _⟩ := move_ok h
  refine ⟨by simp only [moved]; omega, by simp only [moved]; omega, rfl, rfl, by simp only [moved], fun p m => ?_⟩
  simp only [List.mem_cons, List.not_mem_nil, or_false] at m
  rcases m with rfl | rfl <;> exact ⟨rfl, rfl, rfl, rfl, rfl⟩

/-- The value is the average cost of the origin, rounded half up, and a place that is emptied gives everything it has.
-/
@[rule "B-BR-FIS-205"]
theorem a_transfer_leaves_at_the_cost_of_the_origin {a b : Balance} {n : Int} {o i : Posting}
    (h : move a b n = .ok (o, i)) :
    2 * (a.q * i.dv) ≤ 2 * (a.v * n) + a.q ∧ 2 * (a.v * n) + a.q < 2 * (a.q * i.dv) + 2 * a.q ∧
      (n = a.q → o.after = empty) := by
  obtain ⟨_, _, pos, _, few, rfl, rfl, _, _⟩ := move_ok h
  have round := cost_is_rounded_half_up a n (by omega)
  refine ⟨round.1, round.2, fun e => ?_⟩
  have := last_issue_drains a (by omega)
  simp only [moved, empty, Balance.mk.injEq]
  rw [e, this]; omega

/-- The origin never gives more than it has, and neither place ends outside the limits of the ledger. -/
@[rule "B-BR-FIS-205"]
theorem a_transfer_never_exceeds_the_stock {a b : Balance} {n : Int} {o i : Posting} (h : move a b n = .ok (o, i)) :
    0 < n ∧ n ≤ a.q ∧ 0 ≤ o.after.q ∧ i.after.q ≤ maxQuantity ∧ i.after.v ≤ maxValue := by
  obtain ⟨_, _, pos, _, few, _, _, vo, vi⟩ := move_ok h
  have vo := (valid_iff _).1 vo
  have vi := (valid_iff _).1 vi
  exact ⟨pos, few, vo.1, vi.2.1, vi.2.2.2.1⟩

theorem out_is_consistent {a b : Balance} {n : Int} {o i : Posting} (h : move a b n = .ok (o, i)) : consistent o =
    true := by
  obtain ⟨va, _, pos, top, few, eo, _, vo, _⟩ := move_ok h
  have av := (valid_iff _).1 va
  have inside := cost_within_value a n (by omega) av.2.2.1 (by omega) few
  have again : move a empty n = .ok (moved a (-n) (-a.issueCost n), moved empty n (a.issueCost n)) := by
    unfold move
    rw [ite_eq_right (by simp [va, show empty.valid = true by decide]; omega), ite_eq_right (by omega)]
    simp only
    rw [ite_eq_right]
    rw [← eo]
    simp only [vo, not_or, Bool.not_eq_false, true_and, reduceCtorEq, not_false_eq_true]
    exact (valid_iff _).2 ⟨by simp only [moved, empty]; omega, by simp only [moved, empty]; omega,
      by simp only [moved, empty]; omega, by simp only [moved, empty]; omega, by simp only [moved, empty]; omega⟩
  subst eo
  simp only [consistent, show (moved a (-n) (-a.issueCost n)).before = a from rfl, va, vo, Bool.true_and,
    show (moved a (-n) (-a.issueCost n)).kind = .transfer from rfl, ite_true, consistentMove]
  rw [ite_eq_left (by simp only [moved]; omega)]
  have : -((moved a (-n) (-a.issueCost n)).after.q - a.q) = n := by simp only [moved]; omega
  rw [this, again]; simp

theorem in_is_consistent {a b : Balance} {n : Int} {o i : Posting} (h : move a b n = .ok (o, i)) : consistent i =
    true := by
  obtain ⟨va, vb, pos, _, few, _, ei, _, vi⟩ := move_ok h
  have av := (valid_iff _).1 va
  have inside := cost_within_value a n (by omega) av.2.2.1 (by omega) few
  subst ei
  have q : (moved b n (a.issueCost n)).after.q - b.q = n := by simp only [moved]; omega
  have v : (moved b n (a.issueCost n)).after.v - b.v = a.issueCost n := by simp only [moved]; omega
  simp only [consistent, show (moved b n (a.issueCost n)).before = b from rfl, vb, vi, Bool.true_and,
    show (moved b n (a.issueCost n)).kind = .transfer from rfl, ite_true, consistentMove, q, v]
  rw [ite_eq_right (by omega)]
  simp only [Bool.and_eq_true, decide_eq_true_eq, beq_self_eq_true, and_true]
  omega

/-- The row that compensates another one, before its closing balance. -/
def compensation (p : Posting) : Posting :=
  { kind := .reversal, before := p.after, acquiredBefore := p.acquiredAfter, acquiredAfter := p.acquiredBefore,
    dq := -p.dq, dv := -p.dv, revenue := -p.revenue, cost := -p.cost, expense := -p.expense,
    adjustment := -p.adjustment, opening := -p.opening }

/-- A side that nobody moved since: the reversal gives back what the pool was. -/
theorem undo_of_a_side {p : Posting} {w : Balance} {dq dv : Int} (e : p = moved w dq dv) (vw : w.valid = true)
    (va : p.after.valid = true) (c : consistent p = true) :
    ∃ r, apply p.after { kind := .reversal, original := some p } = .ok r ∧ r.after = w ∧ r.dq = -dq ∧ r.dv = -dv := by
  have shape : refusedShape p.after { kind := .reversal, original := some p } = false := by
    simp [refusedShape, va, maxQuantity, maxValue]
  have u : undo p.after { kind := .reversal, original := some p } p = .ok (compensation p) := by
    subst e
    unfold undo
    rw [ite_eq_right (by simp), ite_eq_right (by simp [c]), ite_eq_right (by simp), ite_eq_right (by simp [moved])]
    rfl
  have back : (⟨p.after.q + -p.dq, p.after.v + -p.dv⟩ : Balance) = w := by
    subst e; cases w; simp only [moved, Balance.mk.injEq]; omega
  have close_ : close (compensation p) = .ok { compensation p with after := w } := by
    simp only [close, compensation, back, vw, ite_true]
  refine ⟨{ compensation p with after := w }, ?_, rfl, by subst e; rfl, by subst e; rfl⟩
  simp only [apply, shape, Bool.false_eq_true, ite_false, u, Except.bind, close_]

/-- Undoing a transfer that nobody moved since gives each place exactly what it had, at the original value. -/
@[rule "B-BR-FIS-206"]
theorem undoing_a_transfer_restores_both_places {a b : Balance} {n : Int} {o i : Posting}
    (h : move a b n = .ok (o, i)) :
    ∃ r s, apply o.after { kind := .reversal, original := some o } = .ok r ∧
      apply i.after { kind := .reversal, original := some i } = .ok s ∧ r.after = a ∧ s.after = b ∧
        r.dv + s.dv = 0 := by
  obtain ⟨va, vb, _, _, _, eo, ei, vo, vi⟩ := move_ok h
  obtain ⟨r, r1, r2, _, r4⟩ := undo_of_a_side eo va vo (out_is_consistent h)
  obtain ⟨s, s1, s2, _, s4⟩ := undo_of_a_side ei vb vi (in_is_consistent h)
  exact ⟨r, s, r1, s1, r2, s2, by omega⟩

/-- When a pool is not what the transfer left there, that side is not undone, whatever the other one is. -/
@[rule "B-BR-FIS-206"]
theorem a_moved_pool_refuses_the_undo {a b now : Balance} {n : Int} {o i : Posting} (h : move a b n = .ok (o, i)) :
    (now ≠ o.after → ∀ r, apply now { kind := .reversal, original := some o } ≠ .ok r) ∧
      (now ≠ i.after → ∀ r, apply now { kind := .reversal, original := some i } ≠ .ok r) := by
  obtain ⟨_, _, _, _, _, eo, ei, _, _⟩ := move_ok h
  have key (p : Posting) (k : p.kind = .transfer) (ne : now ≠ p.after) (r : Posting) :
      apply now { kind := .reversal, original := some p } ≠ .ok r := by
    intro e
    simp only [apply] at e
    split at e
    · cases e
    obtain ⟨d, hd, _⟩ := bind_ok e
    unfold undo at hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    · rename_i x; exact x ⟨rfl, by rw [k]; rfl, ne⟩
  exact ⟨fun ne r => key o (by rw [eo]; rfl) ne r, fun ne r => key i (by rw [ei]; rfl) ne r⟩

/-! ### Opening accounts (B-BR-FIS-142) -/

/-- Money that a customer already owed and a debt that already existed take only a positive amount. They are not a sale,
a cost, an expense or an adjustment, and they do not touch the stock. -/
@[rule "B-BR-FIS-142"]
theorem an_opening_account_changes_no_result {b : Balance} {c : Fis1Ledger.Command} {p : Posting}
    (k : c.kind = .openingReceivable ∨ c.kind = .openingPayable) (h : apply b c = .ok p) :
    c.q = 0 ∧ 0 < c.amount ∧ p.opening = c.amount ∧ p.revenue = 0 ∧ p.cost = 0 ∧ p.expense = 0 ∧ p.adjustment = 0 ∧
      p.after = b := by
  have rec_ : apply b c = record b c := by rcases k with k | k <;> simp [apply, k]
  rw [rec_] at h
  obtain ⟨shape, d, hd, e, _⟩ := record_ok h
  have sign : 0 ≤ c.amount := by
    by_cases x : 0 ≤ c.amount
    · exact x
    · rcases k with k | k <;> simp [refusedShape, k, show c.amount < 0 by omega] at shape
  rcases k with k | k <;> simp only [fact, k] at hd <;> split at hd <;> first | (cases hd; done) | skip
  all_goals
    rename_i ok
    cases hd; subst e
    refine ⟨by omega, by omega, rfl, rfl, rfl, rfl, rfl, ?_⟩
    simp

/-- An opening is not a sale: no return ever accepts it. -/
@[rule "B-BR-FIS-142"]
theorem an_opening_account_has_no_return (b : Balance) (o p : Posting)
    (k : o.kind = .openingReceivable ∨ o.kind = .openingPayable) (before base remaining : Balance) (n : Int) :
    apply b { kind := .giveBack, original := some o } ≠ .ok p ∧ returnPart before o base remaining n ≠ .ok p := by
  constructor
  · intro h
    simp only [apply] at h
    split at h
    · cases h
    obtain ⟨d, hd, _⟩ := bind_ok h
    unfold undo at hd
    rw [ite_eq_right (by simp), ite_eq_left (by rcases k with k | k <;> simp [k])] at hd
    cases hd
  · intro h
    unfold returnPart at h
    rw [ite_eq_left (by rcases k with k | k <;> simp [k])] at h
    cases h

/-! ### Cases for the code -/

def transferCases : List Json :=
  let pairs : List (Balance × Balance) := [(⟨3, 100⟩, empty), (⟨3, 100⟩, ⟨7, 50⟩), (⟨1000, 1⟩, ⟨1, 1⟩),
    (⟨8, 100⟩, ⟨8, 0⟩),
    (empty, ⟨3, 100⟩), (⟨5, 0⟩, empty), (⟨maxQuantity, maxValue⟩, empty), (⟨maxQuantity, maxValue⟩, ⟨1, 1⟩),
    (⟨5, 10⟩, ⟨maxQuantity - 1, 0⟩), (⟨5, 10⟩, ⟨1, maxValue - 4⟩), (⟨0, 1⟩, empty), (⟨3, 100⟩, ⟨-1, 0⟩)]
  pairs.flatMap fun (a, b) => ([-1, 0, 1, 2, 3, 4, 500, maxQuantity - 1, maxQuantity,
    maxQuantity + 1] : List Int).map fun (n : Int) =>
    let undone (p : Posting) (now : Balance) : Json := answer (apply now { kind := .reversal, original := some p })
    vector (Json.mkObj [("from", toJson (balanceJson a)), ("to", toJson (balanceJson b)), ("quantity", n)])
      (match move a b n with
        | .error e => Json.mkObj [("refused", e.code)]
        | .ok (o, i) => Json.mkObj [("refused", ""), ("out", postingJson o), ("in", postingJson i),
            ("undone_out", undone o o.after), ("undone_in", undone i i.after),
            ("late_out", undone o ⟨o.after.q + 1, o.after.v⟩), ("late_in", undone i ⟨i.after.q, i.after.v + 1⟩)])

/-- Three equal parts, uneven ones, all at once, one too many, and other movements between them. -/
def seriesCases : List Json :=
  let sale := stored ⟨3, 41⟩ { kind := .sale, q := 3, amount := 100 }
  let cheap := stored ⟨1000, 1⟩ { kind := .sale, q := 7, amount := 2 }
  let purchase := stored empty { kind := .purchase, q := 6, amount := 300 }
  let big := stored ⟨maxQuantity, maxValue⟩ { kind := .sale, q := maxQuantity, amount := maxValue }
  let list : List (Posting × Balance × List (Balance × Int)) :=
    [(sale, ⟨3, 100⟩, [(empty, 1), (⟨1, 14⟩, 1), (⟨2, 27⟩, 1)]), (sale, ⟨3, 100⟩, [(empty, 3)]),
      (sale, ⟨3, 100⟩, [(empty, 2), (⟨9, 900⟩, 1)]), (sale, ⟨3, 100⟩, [(empty, 2), (⟨9, 900⟩, 2)]),
      (sale, ⟨3, 100⟩, [(empty, 3), (⟨3, 41⟩, 1)]), (cheap, ⟨7, 2⟩, List.replicate 7 (⟨993, 1⟩, 1)),
      (cheap, ⟨7, 2⟩, [(⟨993, 1⟩, 4), (⟨993, 1⟩, 3)]),
      (big, ⟨maxQuantity, maxValue⟩, [(empty, 1), (⟨1, 1000⟩, maxQuantity - 1)]),
      (purchase, ⟨6, 300⟩, [(⟨6, 360⟩, 1), (⟨5, 300⟩, 5)]), (purchase, ⟨6, 300⟩, [(⟨6, 60⟩, 4), (⟨1, 10⟩, 2)]),
      (purchase, ⟨5, 250⟩, [(⟨5, 300⟩, 1), (⟨4, 240⟩, 1), (⟨3, 180⟩, 3)]), (purchase, ⟨6, 300⟩, [(⟨2, 9⟩, 2)])]
  list.map fun (s, base, parts) =>
    vector (Json.mkObj [("source", postingJson s), ("base", toJson (balanceJson base)), ("parts", Json.arr (parts.map
        fun (b, n) => Json.mkObj [("before", toJson (balanceJson b)), ("quantity", n)]).toArray)])
      (match series s base base parts with
        | .error e => Json.mkObj [("refused", e.code)]
        | .ok l => Json.mkObj [("refused", ""), ("postings", Json.arr (l.map postingJson).toArray)])

def openingCases : List Json :=
  ([.openingReceivable, .openingPayable, .openingCash] : List Kind).flatMap fun k =>
    ([empty, ⟨3, 100⟩] : List Balance).flatMap fun b =>
      (([(0, 1), (0, 50), (0, 0), (0, -1), (1, 50), (0, maxValue), (0, maxValue + 1)] : List (Int × Int)).map fun (q,
        a) =>
        case b { kind := k, q := q, amount := a }) ++
      (match record b { kind := k, amount := 50 } with
        | .error _ => []
        | .ok o => [case b { kind := .giveBack, original := some o }, case b { kind := .reversal, original := some o },
            case ⟨9, 9⟩ { kind := .reversal, original := some o },
            case b { kind := .reversal, original := some { o with revenue := 1 } }])

def vectors : List Vectors :=
  [⟨"fis3/transfer", ["B-BR-FIS-205", "B-BR-FIS-206"], transferCases.toArray⟩,
    ⟨"fis3/return-series", ["B-BR-FIS-275", "B-BR-FIS-276"], seriesCases.toArray⟩,
    ⟨"fis3/opening-account", ["B-BR-FIS-142"], openingCases.toArray⟩]

end Abastevo.Fis3Stock

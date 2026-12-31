import Abastevo.Kernel.Contract

/-! Fiscal: the merchandise ledger (`docs/enterprise/fiscal/ledger.md`, `corrections.md`;
`internal/modules/fiscalissuance/domain/ledger`). Quantities are thousandths and amounts are centavos.
A caller locks the pool and resolves the original; this model starts after both. -/

namespace Abastevo.Fis1Ledger

open Lean

def maxQuantity : Int := 1000000000
def maxValue : Int := 1000000000000

inductive Kind
  | purchase | sale | service | withdrawal | count | expense | giveBack | reversal | correction | transfer
  | opening | openingReceivable | openingPayable | openingCash | customerReturn | supplierReturn
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [.purchase, .sale, .service, .withdrawal, .count, .expense, .giveBack, .reversal, .correction,
  .transfer, .opening, .openingReceivable, .openingPayable, .openingCash, .customerReturn, .supplierReturn]
def code : Kind → String
  | purchase => "PURCHASE" | sale => "SALE" | service => "SERVICE" | withdrawal => "WITHDRAWAL" | count => "COUNT"
  | expense => "EXPENSE" | giveBack => "RETURN" | reversal => "REVERSAL" | correction => "CORRECTION"
  | transfer => "TRANSFER" | opening => "OPENING" | openingReceivable => "OPENING_RECEIVABLE"
  | openingPayable => "OPENING_PAYABLE" | openingCash => "OPENING_CASH" | customerReturn => "CUSTOMER_RETURN"
  | supplierReturn => "SUPPLIER_RETURN"
/-- An amount without merchandise. -/
def direct : Kind → Bool
  | expense | service | openingReceivable | openingPayable | openingCash => true
  | _ => false
end Kind

structure Balance where
  q : Int
  v : Int
  deriving DecidableEq, Repr

def empty : Balance := ⟨0, 0⟩

def Balance.valid (b : Balance) : Bool :=
  decide (0 ≤ b.q) && decide (b.q ≤ maxQuantity) && decide (0 ≤ b.v) && decide (b.v ≤ maxValue) &&
    (decide (0 < b.q) || decide (b.v = 0))

theorem valid_iff (b : Balance) :
    b.valid = true ↔ 0 ≤ b.q ∧ b.q ≤ maxQuantity ∧ 0 ≤ b.v ∧ b.v ≤ maxValue ∧ (0 < b.q ∨ b.v = 0) := by
  simp [Balance.valid, and_assoc]

/-- The cost of `x` units, rounded half up, without a product larger than 10^18. -/
def Balance.issueCost (b : Balance) (x : Int) : Int := b.v / b.q * x + (b.v % b.q * x + b.q / 2) / b.q

/-- The part of a purchase that can still be in the pool. -/
def Balance.share (b : Balance) (pool : Int) : Int :=
  if pool = 0 ∨ b.q = 0 then 0 else b.issueCost (min pool b.q)

structure Posting where
  kind : Kind
  before : Balance
  after : Balance := empty
  dq : Int := 0
  dv : Int := 0
  revenue : Int := 0
  cost : Int := 0
  expense : Int := 0
  adjustment : Int := 0
  opening : Int := 0
  acquiredBefore : Balance := empty
  acquiredAfter : Balance := empty
  deriving DecidableEq, Repr

structure Command where
  kind : Kind
  q : Int := 0
  amount : Int := 0
  original : Option Posting := none
  acquired : Option Balance := none
  deriving DecidableEq, Repr

inductive Refusal | invalid | insufficient | stale
  deriving DecidableEq, Repr

namespace Refusal
def code : Refusal → String | invalid => "invalid" | insufficient => "insufficient" | stale => "stale"
end Refusal

/-- What is refused before the kind is read. -/
def refusedShape (before : Balance) (c : Command) : Bool :=
  !before.valid || decide (c.q < -maxQuantity) || decide (maxQuantity < c.q) ||
  decide (c.amount < -maxValue) || decide (maxValue < c.amount) ||
  ((decide (c.q < 0) || decide (c.amount < 0)) && c.kind != .correction) ||
  (c.acquired.isSome && c.kind != .correction && c.kind != .reversal) ||
  (c.original.isSome != (c.kind == .giveBack || c.kind == .reversal))

/-- The closing balance follows from the differences; a balance out of its limits refuses the posting. -/
def close (p : Posting) : Except Refusal Posting :=
  let after : Balance := ⟨p.before.q + p.dq, p.before.v + p.dv⟩
  if after.valid then .ok { p with after := after } else .error .invalid

/-- What the item takes of a correction; an item left at zero gives up its whole value. -/
def stockChange (before acquired next : Balance) (left : Int) : Int :=
  if left = 0 then -before.v else max (-before.v) (next.share left - acquired.share before.q)

/-- One purchase changes by the signed `q` and `v` (B-BR-FIS-130). -/
def correct (before : Balance) (acquired : Option Balance) (q v : Int) : Except Refusal Posting :=
  match acquired with
  | none => .error .invalid
  | some a =>
    if a.valid = false ∨ (q = 0 ∧ v = 0) then .error .invalid
    else if a = empty then .error .stale
    else
      let next : Balance := ⟨a.q + q, a.v + v⟩
      let left := before.q + q
      if next.valid = false ∨ (decide (next.q = 0) != decide (next.v = 0)) = true ∨ maxQuantity < left then
          .error .invalid
      else if left < 0 then .error .insufficient
      else
        let stock := stockChange before a next left
        if maxValue < stock - v ∨ stock - v < -maxValue then .error .invalid
        else .ok { kind := .correction, before := before, acquiredBefore := a, acquiredAfter := next, dq := q,
                   dv := stock, adjustment := stock - v }

/-- The posting of a new fact, before its closing balance. -/
def fact (before : Balance) (c : Command) : Except Refusal Posting :=
  let p : Posting := { kind := c.kind, before := before }
  match c.kind with
  | .correction => correct before c.acquired c.q c.amount
  | .purchase => if c.q = 0 ∨ c.amount = 0 then .error .invalid else .ok { p with dq := c.q, dv := c.amount }
  | .opening =>
    if c.q = 0 ∨ c.amount = 0 ∨ before ≠ empty then .error .invalid else .ok { p with dq := c.q, dv := c.amount }
  | .sale =>
    if c.q = 0 ∨ c.amount ≤ 0 then .error .invalid
    else if before.q < c.q then .error .insufficient
    else .ok { p with dq := -c.q, dv := -before.issueCost c.q, revenue := c.amount, cost := before.issueCost c.q }
  | .withdrawal =>
    if c.q = 0 ∨ 0 < c.amount then .error .invalid
    else if before.q < c.q then .error .insufficient
    else .ok { p with dq := -c.q, dv := -before.issueCost c.q, expense := before.issueCost c.q }
  | .count =>
    let delta := c.q - before.q
    if (decide (0 < delta) != decide (0 < c.amount)) = true then .error .invalid
    else
      let amount := if delta < 0 then -before.issueCost (-delta) else c.amount
      .ok { p with dq := delta, dv := amount, adjustment := amount }
  | .service => if c.q ≠ 0 ∨ c.amount = 0 then .error .invalid else .ok { p with revenue := c.amount }
  | .expense => if c.q ≠ 0 ∨ c.amount = 0 then .error .invalid else .ok { p with expense := c.amount }
  | .openingReceivable | .openingPayable | .openingCash =>
    if c.q ≠ 0 ∨ c.amount = 0 then .error .invalid else .ok { p with opening := c.amount }
  | _ => .error .invalid

/-- `ledger.Apply` for a new fact. -/
def record (before : Balance) (c : Command) : Except Refusal Posting :=
  if refusedShape before c then .error .invalid else (fact before c).bind close

/-- One side of a transfer between two places. -/
def moved (before : Balance) (q v : Int) : Posting :=
  { kind := .transfer, before := before, dq := q, dv := v, after := ⟨before.q + q, before.v + v⟩ }

/-- `ledger.Move`. -/
def move (from_ to_ : Balance) (q : Int) : Except Refusal (Posting × Posting) :=
  if from_.valid = false ∨ to_.valid = false ∨ q < 1 ∨ maxQuantity < q then .error .invalid
  else if from_.q < q then .error .insufficient
  else
    let out := moved from_ (-q) (-from_.issueCost q)
    let into := moved to_ q (from_.issueCost q)
    if out.after.valid = false ∨ into.after.valid = false then .error .invalid else .ok (out, into)

def consistentMove (p : Posting) : Bool :=
  let q := p.after.q - p.before.q
  if q < 0 then (match move p.before empty (-q) with | .ok (out, _) => out == p | .error _ => false)
  else
    let v := p.after.v - p.before.v
    decide (0 < q) && decide (0 ≤ v) && moved p.before q v == p

/-- The command that a stored posting must come from. -/
def commandOf (p : Posting) : Option Command :=
  match p.kind with
  | .purchase | .opening => some { kind := p.kind, q := p.after.q - p.before.q, amount := p.after.v - p.before.v }
  | .sale | .withdrawal => some { kind := p.kind, q := p.before.q - p.after.q, amount := p.revenue }
  | .correction => some { kind := p.kind, q := p.dq, acquired := some p.acquiredBefore, amount := p.dv - p.adjustment }
  | .count => some { kind := p.kind, q := p.after.q, amount := max 0 (p.after.v - p.before.v) }
  | .expense => some { kind := p.kind, amount := p.expense }
  | .service => some { kind := p.kind, amount := p.revenue }
  | .openingReceivable | .openingPayable | .openingCash => some { kind := p.kind, amount := p.opening }
  | _ => none

def gives : Except Refusal Posting → Posting → Bool
  | .ok made, p => decide (made = p)
  | .error _, _ => false

theorem gives_iff (e : Except Refusal Posting) (p : Posting) : gives e p = true ↔ e = .ok p := by
  cases e <;> simp [gives]

/-- `Posting.consistentOriginal`: a stored row is trusted only when the rules give the same row again. -/
def consistent (p : Posting) : Bool :=
  p.before.valid && p.after.valid &&
    if p.kind = .transfer then consistentMove p
    else match commandOf p with
      | none => false
      | some c => gives (record p.before c) p

/-- The compensation of one stored original, before its closing balance. -/
def undo (before : Balance) (c : Command) (o : Posting) : Except Refusal Posting :=
  if c.q ≠ 0 ∨ c.amount ≠ 0 then .error .invalid
  else if (c.kind = .giveBack ∧ o.kind ≠ .sale ∧ o.kind ≠ .service) ∨ consistent o = false then .error .invalid
  else if c.kind = .reversal ∧ o.kind.direct = false ∧ before ≠ o.after then .error .stale
  else if (decide (o.kind = .correction) != c.acquired.isSome) = true ∨
      (c.acquired.isSome = true ∧ c.acquired ≠ some o.acquiredAfter) then .error .stale
  else .ok { kind := c.kind, before := before, acquiredBefore := o.acquiredAfter, acquiredAfter := o.acquiredBefore,
             dq := -o.dq, dv := -o.dv, revenue := -o.revenue, cost := -o.cost, expense := -o.expense,
             adjustment := -o.adjustment, opening := -o.opening }

/-- `ledger.Apply`. -/
def apply (before : Balance) (c : Command) : Except Refusal Posting :=
  match c.kind, c.original with
  | .giveBack, some o | .reversal, some o =>
    if refusedShape before c then .error .invalid else (undo before c o).bind close
  | _, _ => record before c

/-! ### Rounding -/

/-- Nearest centavo, with the half going up: |v·x/q − cost| ≤ ½, and never below by exactly ½. -/
theorem cost_is_rounded_half_up (b : Balance) (x : Int) (hq : 0 < b.q) :
    2 * (b.q * b.issueCost x) ≤ 2 * (b.v * x) + b.q ∧ 2 * (b.v * x) + b.q < 2 * (b.q * b.issueCost x) + 2 * b.q := by
  have split : b.v * x = b.q * (b.v / b.q * x) + b.v % b.q * x := by
    conv => lhs; rw [← Int.mul_ediv_add_emod b.v b.q]
    rw [Int.add_mul, Int.mul_assoc]
  have whole := Int.mul_ediv_add_emod (b.v % b.q * x + b.q / 2) b.q
  have low := Int.emod_nonneg (b.v % b.q * x + b.q / 2) (Int.ne_of_gt hq)
  have high := Int.emod_lt_of_pos (b.v % b.q * x + b.q / 2) hq
  simp only [Balance.issueCost, Int.mul_add]
  omega

theorem cost_within_value (b : Balance) (x : Int) (hq : 0 < b.q) (hv : 0 ≤ b.v) (h0 : 0 ≤ x) (hx : x ≤ b.q) :
    0 ≤ b.issueCost x ∧ b.issueCost x ≤ b.v := by
  have ⟨low, high⟩ := cost_is_rounded_half_up b x hq
  constructor
  · by_cases h : 0 ≤ b.issueCost x
    · exact h
    · have : b.q * b.issueCost x ≤ b.q * (-1) := Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
      have : 0 ≤ b.v * x := Int.mul_nonneg hv h0
      omega
  · by_cases h : b.issueCost x ≤ b.v
    · exact h
    · have a : b.q * (b.v + 1) ≤ b.q * b.issueCost x := Int.mul_le_mul_of_nonneg_left (by omega) (by omega)
      have c : b.v * x ≤ b.v * b.q := Int.mul_le_mul_of_nonneg_left hx hv
      rw [Int.mul_add, Int.mul_comm b.q b.v] at a
      omega

/-- The last issue takes the whole remaining value: no centavo stays on an empty item. -/
theorem last_issue_drains (b : Balance) (hq : 0 < b.q) : b.issueCost b.q = b.v := by
  have : (b.v % b.q * b.q + b.q / 2) / b.q = b.v % b.q := by
    rw [Int.add_comm, Int.add_mul_ediv_right _ _ (Int.ne_of_gt hq), Int.ediv_eq_zero_of_lt (by omega) (by omega)]
    omega
  rw [Balance.issueCost, this, Int.mul_comm]
  exact Int.mul_ediv_add_emod b.v b.q

/-- Every product of the calculation fits a signed 64-bit integer. -/
@[rule "B-BR-FIS-LED-001"]
theorem cost_never_overflows (b : Balance) (x : Int) (h : b.valid = true) (h0 : 0 < x) (hx : x ≤ b.q) :
    0 ≤ b.v / b.q * x ∧ b.v / b.q * x ≤ maxValue ∧
      0 ≤ b.v % b.q * x + b.q / 2 ∧ b.v % b.q * x + b.q / 2 < 2 ^ 63 := by
  have ⟨_, hq, hv, hm, _⟩ := (valid_iff b).1 h
  have pos : 0 < b.q := by omega
  have r0 := Int.emod_nonneg b.v (Int.ne_of_gt pos)
  have r1 := Int.emod_lt_of_pos b.v pos
  have d0 : 0 ≤ b.v / b.q := Int.ediv_nonneg hv (by omega)
  have a : b.v / b.q * x ≤ b.v / b.q * b.q := Int.mul_le_mul_of_nonneg_left hx d0
  have e := Int.mul_ediv_add_emod b.v b.q
  rw [Int.mul_comm] at e
  have c : b.v % b.q * x ≤ maxQuantity * maxQuantity := Int.mul_le_mul (by omega) (by omega) (by omega) (by decide)
  have := Int.mul_nonneg d0 (Int.le_of_lt h0)
  have := Int.mul_nonneg r0 (Int.le_of_lt h0)
  simp only [maxQuantity, maxValue] at *
  omega

/-! ### What every accepted posting keeps -/

theorem close_ok {p r : Posting} (h : close p = .ok r) :
    r = { p with after := ⟨p.before.q + p.dq, p.before.v + p.dv⟩ } ∧ r.after.valid = true := by
  simp only [close] at h
  split at h
  · rename_i ok; injection h with h; subst h; exact ⟨rfl, ok⟩
  · cases h

theorem bind_ok {α β : Type} {e : Except Refusal α} {f : α → Except Refusal β} {r : β} (h : e.bind f = .ok r) :
    ∃ a, e = .ok a ∧ f a = .ok r := by
  cases e with
  | error _ => simp [Except.bind] at h
  | ok a => exact ⟨a, rfl, by simpa [Except.bind] using h⟩

theorem fact_before {b : Balance} {c : Command} {p : Posting} (h : fact b c = .ok p) :
    p.before = b ∧ p.kind = c.kind := by
  unfold fact at h
  split at h
  case h_1 k =>
    unfold correct at h
    split at h
    · cases h
    · simp only at h
      repeat' split at h
      all_goals first | (cases h; done) | (injection h with h; subst h; simp [k])
  all_goals
    simp only at h
    repeat' split at h
    all_goals first | (cases h; done) | (injection h with h; subst h; simp_all)

theorem record_ok {b : Balance} {c : Command} {p : Posting} (h : record b c = .ok p) :
    refusedShape b c = false ∧ ∃ d, fact b c = .ok d ∧
      p = { d with after := ⟨b.q + d.dq, b.v + d.dv⟩ } ∧ p.after.valid = true := by
  unfold record at h
  split at h
  · cases h
  · rename_i shape
    obtain ⟨d, hd, hc⟩ := bind_ok h
    have ⟨e, v⟩ := close_ok hc
    exact ⟨by simpa using shape, d, hd, by rw [e, (fact_before hd).1], v⟩

/-- No accepted posting leaves a negative balance, a balance above the limit or value without merchandise, and the
closing balance is the opening one plus the recorded difference. -/
@[rule "B-BR-FIS-LED-001"]
theorem every_balance_is_exact_and_valid (b : Balance) (c : Command) (p : Posting) (h : apply b c = .ok p) :
    p.before = b ∧ p.after.q = b.q + p.dq ∧ p.after.v = b.v + p.dv ∧
      0 ≤ p.after.q ∧ p.after.q ≤ maxQuantity ∧ 0 ≤ p.after.v ∧ p.after.v ≤ maxValue ∧
      (p.after.q = 0 → p.after.v = 0) := by
  have key : p.before = b ∧ p.after.q = b.q + p.dq ∧ p.after.v = b.v + p.dv ∧ p.after.valid = true := by
    have undone : ∀ o, (if refusedShape b c = true then .error .invalid else (undo b c o).bind close) = .ok p →
        p.before = b ∧ p.after.q = b.q + p.dq ∧ p.after.v = b.v + p.dv ∧ p.after.valid = true := by
      intro o h
      split at h
      · cases h
      · obtain ⟨d, hd, hc⟩ := bind_ok h
        have ⟨e, v⟩ := close_ok hc
        have hb : d.before = b := by
          unfold undo at hd
          repeat' split at hd
          all_goals first | (cases hd; done) | (injection hd with hd; subst hd; rfl)
        subst e; exact ⟨hb, by simp [hb], by simp [hb], v⟩
    unfold apply at h
    split at h
    · exact undone _ h
    · exact undone _ h
    · obtain ⟨_, d, hd, e, v⟩ := record_ok h
      subst e; exact ⟨(fact_before hd).1, rfl, rfl, v⟩
  obtain ⟨e, hq, hv, valid⟩ := key
  have ok := (valid_iff _).1 valid
  exact ⟨e, hq, hv, ok.1, ok.2.1, ok.2.2.1, ok.2.2.2.1, by omega⟩

/-! ### One fact, one effect (B-BR-FIS-LED-002, 003 and 005) -/

/-- What a stock movement takes out is recognised once and exactly: the difference of the carrying value is the
acquired total less the cost of the sale, less the consumption, plus the variance of a count. -/
@[rule "B-BR-FIS-LED-002"]
theorem value_is_recognised_once (b : Balance) (c : Command) (p : Posting) (h : record b c = .ok p)
    (k : c.kind = .purchase ∨ c.kind = .sale ∨ c.kind = .withdrawal ∨ c.kind = .count) :
    p.dv = (if c.kind = .purchase then c.amount else 0) - p.cost - p.expense + p.adjustment ∧
      p.revenue = (if c.kind = .sale then c.amount else 0) ∧ p.opening = 0 := by
  obtain ⟨_, d, hd, e, _⟩ := record_ok h
  subst e
  rcases k with k | k | k | k <;> simp only [fact, k] at hd <;> repeat' split at hd
  all_goals first | (cases hd; done) | (injection hd with hd; subst hd; simp_all; try omega)

/-- A direct expense or a service never touches the stock and has a single effect. -/
@[rule "B-BR-FIS-LED-002" "B-BR-FIS-LED-005"]
theorem direct_facts_have_one_effect (b : Balance) (c : Command) (p : Posting) (h : record b c = .ok p)
    (k : c.kind = .expense ∨ c.kind = .service) :
    p.after = b ∧ p.dq = 0 ∧ p.dv = 0 ∧ p.cost = 0 ∧ p.adjustment = 0 ∧ 0 < c.amount ∧
      p.revenue = (if c.kind = .service then c.amount else 0) ∧
      p.expense = (if c.kind = .expense then c.amount else 0) := by
  obtain ⟨shape, d, hd, e, _⟩ := record_ok h
  subst e
  rcases k with k | k <;> simp only [fact, k] at hd <;> split at hd
  all_goals first
    | (cases hd; done)
    | (injection hd with hd; subst hd; simp [refusedShape, k] at shape; simp_all; omega)

/-- A sale and a withdrawal take the units at the moving average, never more than the item has. -/
@[rule "B-BR-FIS-LED-001" "B-BR-FIS-LED-002"]
theorem issue_takes_the_average_cost (b : Balance) (c : Command) (p : Posting) (h : record b c = .ok p)
    (k : c.kind = .sale ∨ c.kind = .withdrawal) :
    0 < c.q ∧ c.q ≤ b.q ∧ p.dq = -c.q ∧ p.cost + p.expense = b.issueCost c.q ∧
      (c.q = b.q → p.after = empty) := by
  obtain ⟨shape, d, hd, e, _⟩ := record_ok h
  have notNeg : 0 ≤ c.q := by
    rcases k with k | k <;> (simp [refusedShape, k] at shape; omega)
  subst e
  have drain := last_issue_drains b
  rcases k with k | k <;> simp only [fact, k] at hd <;> repeat' split at hd
  all_goals first
    | (cases hd; done)
    | (injection hd with hd; subst hd
       refine ⟨by omega, by omega, rfl, by simp, fun full => ?_⟩
       have := drain (by omega)
       simp [empty, full, this]
       omega)

/-- A count sets the measured quantity. Its variance is separate: no revenue, cost or expense. A shortage takes the
average value and accepts no amount; a surplus needs its own value; the same quantity changes nothing. -/
@[rule "B-BR-FIS-LED-003"]
theorem count_only_adjusts (b : Balance) (c : Command) (p : Posting) (h : record b c = .ok p) (k : c.kind = .count) :
    p.after.q = c.q ∧ p.adjustment = p.dv ∧ p.revenue = 0 ∧ p.cost = 0 ∧ p.expense = 0 ∧
      (b.q < c.q → 0 < c.amount ∧ p.dv = c.amount) ∧ (c.q < b.q → c.amount ≤ 0 ∧ p.dv = -b.issueCost (b.q - c.q)) ∧
      (c.q = b.q → p.after = b) ∧ (c.q = 0 → p.after = empty) := by
  obtain ⟨shape, d, hd, e, v⟩ := record_ok h
  have notNeg : 0 ≤ c.amount := by simp [refusedShape, k] at shape; omega
  subst e
  simp only [fact, k] at hd
  split at hd
  · cases hd
  · rename_i same
    injection hd with hd
    subst hd
    have same : (0 < c.q - b.q ↔ 0 < c.amount) := by
      simp only [bne_iff_ne, ne_eq, decide_eq_decide, Classical.not_not] at same; exact same
    have ⟨_, _, _, _, last⟩ := (valid_iff _).1 v
    refine ⟨by simp; omega, rfl, rfl, rfl, rfl, fun up => ?_, fun down => ?_, fun equal => ?_, fun zero => ?_⟩
    · have : ¬ c.q - b.q < 0 := by omega
      simp [this]; omega
    · have : c.q - b.q < 0 := by omega
      simp only [this, ite_true]
      exact ⟨by omega, by congr 1; congr 1; omega⟩
    · have : ¬ c.q - b.q < 0 := by omega
      simp only [this, ite_false]
      cases b; simp_all; omega
    · simp only [empty, Balance.mk.injEq] at last ⊢
      omega

/-! ### Openings (B-BR-FIS-141) -/

/-- An opening starts an empty item, keeps the declared value and never changes the result. -/
@[rule "B-BR-FIS-141"]
theorem opening_never_changes_the_result (b : Balance) (c : Command) (p : Posting) (h : record b c = .ok p)
    (k : c.kind = .opening ∨ c.kind = .openingReceivable ∨ c.kind = .openingPayable ∨ c.kind = .openingCash) :
    p.revenue = 0 ∧ p.cost = 0 ∧ p.expense = 0 ∧ p.adjustment = 0 ∧ 0 < c.amount ∧
      (c.kind = .opening → b = empty ∧ 0 < c.q ∧ p.after = ⟨c.q, c.amount⟩ ∧ p.opening = 0) ∧
      (c.kind ≠ .opening → p.after = b ∧ p.opening = c.amount) := by
  obtain ⟨shape, d, hd, e, _⟩ := record_ok h
  subst e
  rcases k with k | k | k | k <;> simp only [fact, k] at hd <;> split at hd
  all_goals first
    | (cases hd; done)
    | (injection hd with hd; subst hd; simp [refusedShape, k] at shape; simp_all [empty]; try omega)

/-! ### A stored row is trusted only when the rules give it again (B-BR-FIS-033) -/

/-- Every row that the ledger writes for a new fact passes the check of the stock card and of a later correction. -/
@[rule "B-BR-FIS-033" "B-BR-FIS-LED-004"]
theorem recorded_facts_are_consistent (b : Balance) (c : Command) (p : Posting) (h : record b c = .ok p) :
    consistent p = true := by
  obtain ⟨shape, d, hd, e, v⟩ := record_ok h
  have valid : b.valid = true := by simp [refusedShape] at shape; exact shape.1.1.1.1.1.1.1
  have ⟨hb, hk⟩ := fact_before hd
  have pb : p.before = b := by rw [e]; exact hb
  have pk : p.kind = c.kind := by rw [e]; exact hk
  have noOriginal : c.kind ≠ .giveBack → c.kind ≠ .reversal → c.original = none := by
    intro x y; simp [refusedShape] at shape; have := shape.2; cases ho : c.original <;> simp_all
  have noAcquired : c.kind ≠ .correction → c.kind ≠ .reversal → c.acquired = none := by
    intro x y; simp [refusedShape, x, y] at shape; simp_all
  have same : commandOf p = some c := by
    obtain ⟨kind, q, amount, original, acquired⟩ := c
    cases kind <;> simp only [fact] at hd
    case correction =>
      have := noOriginal (by simp) (by simp)
      unfold correct at hd
      split at hd
      · cases hd
      · simp only at hd
        repeat' split at hd
        all_goals first
          | (cases hd; done)
          | (injection hd with hd; subst hd; subst e; simp_all [commandOf]; omega)
    case count =>
      have := noOriginal (by simp) (by simp)
      have := noAcquired (by simp) (by simp)
      split at hd
      · cases hd
      · rename_i agree
        injection hd with hd; subst hd; subst e
        have ok := (valid_iff b).1 valid
        simp [refusedShape] at shape
        have within : q - b.q < 0 → 0 ≤ b.issueCost (-(q - b.q)) := fun less =>
          (cost_within_value b _ (by omega) ok.2.2.1 (by omega) (by omega)).1
        simp only [bne_iff_ne, ne_eq, decide_eq_decide, Classical.not_not] at agree
        by_cases less : q - b.q < 0
        · have := within less
          simp_all [commandOf]; omega
        · simp_all [commandOf]; omega
    all_goals
      repeat' split at hd
      all_goals first
        | (cases hd; done)
        | (have := noOriginal (by simp) (by simp); have := noAcquired (by simp) (by simp)
           injection hd with hd; subst hd; subst e
           simp [refusedShape] at shape
           simp_all [commandOf]
           try omega)
  have notTransfer : p.kind ≠ .transfer := by
    rw [pk]; intro t; simp [fact, t] at hd
  simp [consistent, pb, valid, v, notTransfer, same, gives_iff, h]

/-- A row with another cost, revenue or variance for the same balances is refused. -/
@[rule "B-BR-FIS-033"]
theorem altered_sale_is_refused (p r : Posting) (hp : consistent p = true) (hr : consistent r = true)
    (kp : p.kind = .sale) (kr : r.kind = .sale) (b : p.before = r.before) (a : p.after = r.after)
    (v : p.revenue = r.revenue) : p = r := by
  simp only [consistent, kp, kr, commandOf, Bool.and_eq_true, reduceCtorEq, ite_false, gives_iff] at hp hr
  have x := hp.2
  rw [b, a, v] at x
  have := hr.2.symm.trans x
  injection this with this
  exact this.symm

/-- A stored row that is trusted, also one side of a transfer, closes at its opening balance plus its own difference,
and both balances are possible ones. -/
@[rule "B-BR-FIS-033" "B-BR-FIS-LED-001"]
theorem a_trusted_row_adds_up (p : Posting) (h : consistent p = true) :
    p.after = ⟨p.before.q + p.dq, p.before.v + p.dv⟩ ∧ p.before.valid = true ∧ p.after.valid = true := by
  simp only [consistent, Bool.and_eq_true] at h
  obtain ⟨⟨before, after⟩, row⟩ := h
  refine ⟨?_, before, after⟩
  split at row
  · simp only [consistentMove] at row
    split at row
    · split at row
      · rename_i made
        simp only [move] at made
        repeat' split at made
        all_goals first
          | (cases made; done)
          | (injection made with made; injection made with made _; rw [eq_of_beq row] at made; rw [← made]; rfl)
      · cases row
    · simp only [Bool.and_eq_true] at row
      have made := eq_of_beq row.2
      rw [← made]; rfl
  · split at row
    · cases row
    · obtain ⟨_, d, hd, e, _⟩ := record_ok ((gives_iff _ _).1 row)
      rw [e, (fact_before hd).1]

/-! ### Corrections (B-BR-FIS-LED-004) -/

theorem undo_ok {b : Balance} {c : Command} {o p : Posting}
    (h : (if refusedShape b c = true then .error .invalid else (undo b c o).bind close) = .ok p) :
    c.q = 0 ∧ c.amount = 0 ∧ consistent o = true ∧ (c.kind = .giveBack → o.kind = .sale ∨ o.kind = .service) ∧
      (c.kind = .reversal → o.kind.direct = true ∨ b = o.after) ∧ p.after = ⟨b.q - o.dq, b.v - o.dv⟩ ∧
      p.dq = -o.dq ∧ p.dv = -o.dv ∧ p.revenue = -o.revenue ∧ p.cost = -o.cost ∧ p.expense = -o.expense ∧
      p.adjustment = -o.adjustment ∧ p.opening = -o.opening := by
  split at h
  · cases h
  · obtain ⟨d, hd, hc⟩ := bind_ok h
    have ⟨e, _⟩ := close_ok hc
    unfold undo at hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    rename_i a b' c' _
    injection hd with hd
    subst hd; subst e
    refine ⟨by omega, by omega, ?_, ?_, ?_, ?_, rfl, rfl, rfl, rfl, rfl, rfl, rfl⟩
    · cases hc : consistent o <;> simp_all
    · intro k; by_cases s : o.kind = .sale
      · exact .inl s
      · by_cases t : o.kind = .service
        · exact .inr t
        · exact absurd (Or.inl ⟨k, s, t⟩) b'
    · intro k; by_cases s : o.kind.direct = true
      · exact .inl s
      · by_cases t : b = o.after
        · exact .inr t
        · exact absurd ⟨k, by simpa using s, t⟩ c'
    · simp; omega

/-- The full return of a sale or service brings back exactly its units, cost and revenue, whatever happened to the
average since then. It takes no quantity and no amount from the caller. -/
@[rule "B-BR-FIS-LED-004" "B-BR-FIS-LED-005" "B-BR-FIS-003"]
theorem return_cancels_the_sale (b : Balance) (c : Command) (o p : Posting) (k : c.kind = .giveBack)
    (ho : c.original = some o) (h : apply b c = .ok p) :
    c.q = 0 ∧ c.amount = 0 ∧ (o.kind = .sale ∨ o.kind = .service) ∧
      p.dq + o.dq = 0 ∧ p.dv + o.dv = 0 ∧ p.revenue + o.revenue = 0 ∧ p.cost + o.cost = 0 := by
  simp only [apply, k, ho] at h
  have := undo_ok h
  exact ⟨this.1, this.2.1, this.2.2.2.1 k, by omega, by omega, by omega, by omega⟩

/-- A reversal of a movement needs its exact closing balance and gives back its opening balance. -/
@[rule "B-BR-FIS-LED-004"]
theorem reversal_restores_the_opening_balance (b : Balance) (c : Command) (o p : Posting) (k : c.kind = .reversal)
    (ho : c.original = some o) (stock : o.kind.direct = false) (h : apply b c = .ok p) :
    b = o.after ∧ p.after = o.before := by
  simp only [apply, k, ho] at h
  have u := undo_ok h
  have e : b = o.after := by rcases u.2.2.2.2.1 k with x | x; · simp [stock] at x
                             · exact x
  refine ⟨e, ?_⟩
  rw [u.2.2.2.2.2.1, e, (a_trusted_row_adds_up o u.2.2.1).1]
  cases hb : o.before; simp

/-- A return, a reversal or a return by quantity is never an original: no correction undoes another one. -/
@[rule "B-BR-FIS-LED-004"]
theorem a_correction_never_undoes_another (b : Balance) (c : Command) (o p : Posting)
    (ho : c.original = some o) (h : apply b c = .ok p) :
    o.kind ≠ .giveBack ∧ o.kind ≠ .reversal ∧ o.kind ≠ .customerReturn ∧ o.kind ≠ .supplierReturn := by
  have good : consistent o = true := by
    unfold apply at h
    split at h
    · rename_i a; rw [ho] at a; injection a with a; subst a; exact (undo_ok h).2.2.1
    · rename_i a; rw [ho] at a; injection a with a; subst a; exact (undo_ok h).2.2.1
    · rename_i x y
      obtain ⟨shape, _⟩ := record_ok h
      obtain ⟨kind, q, amount, original, acquired⟩ := c
      simp only at ho; subst ho
      cases kind <;> first
        | (simp [refusedShape] at shape; done)
        | (exact absurd rfl (x o rfl)) | (exact absurd rfl (y o rfl))
        | (simp_all)
  refine ⟨?_, ?_, ?_, ?_⟩ <;> (intro k; simp [consistent, k, commandOf] at good)

/-! ### Correction of a purchase (B-BR-FIS-130) -/

theorem share_of_all (a : Balance) (pool : Int) (ha : 0 < a.q) (h : a.q ≤ pool) : a.share pool = a.v := by
  have : ¬ (pool = 0 ∨ a.q = 0) := by omega
  rw [Balance.share, ite_eq_right this, Int.min_eq_right h, last_issue_drains a ha]

/-- The difference is split without loss: what the stock does not take is the variance. The purchase keeps a positive
quantity and value, or neither. The stock never goes below zero, and an item left at zero keeps no value. -/
@[rule "B-BR-FIS-130"]
theorem correction_loses_nothing (b : Balance) (c : Command) (p : Posting) (k : c.kind = .correction)
    (h : record b c = .ok p) :
    ∃ a, c.acquired = some a ∧ a ≠ empty ∧ p.acquiredBefore = a ∧
      p.acquiredAfter = ⟨a.q + c.q, a.v + c.amount⟩ ∧ p.dv = c.amount + p.adjustment ∧ p.after.q = b.q + c.q ∧
      (p.acquiredAfter.q = 0 ↔ p.acquiredAfter.v = 0) ∧ ¬(c.q = 0 ∧ c.amount = 0) ∧
      0 ≤ p.after.q ∧ 0 ≤ p.after.v ∧ (p.after.q = 0 → p.after.v = 0) ∧
      p.revenue = 0 ∧ p.cost = 0 ∧ p.expense = 0 := by
  obtain ⟨_, d, hd, e, v⟩ := record_ok h
  have := (valid_iff _).1 v
  subst e
  simp only [fact, k] at hd
  unfold correct at hd
  split at hd
  · cases hd
  · rename_i a ha
    simp only at hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    split at hd
    · cases hd
    rename_i x y z _ _
    injection hd with hd
    subst hd
    refine ⟨a, ha, y, rfl, rfl, by simp; omega, rfl, ?_, ?_, by omega, by omega, by omega, rfl, rfl, rfl⟩
    · have : (decide (a.q + c.q = 0) != decide (a.v + c.amount = 0)) = false := by
        cases t : (decide (a.q + c.q = 0) != decide (a.v + c.amount = 0)) <;> simp_all
      simpa using this
    · intro zero; exact x (.inr zero)

/-- While every unit of the purchase can still be in the item, the whole difference goes to the stock. -/
@[rule "B-BR-FIS-130"]
theorem untouched_purchase_has_no_variance (b a : Balance) (c : Command) (p : Posting) (k : c.kind = .correction)
    (ha : c.acquired = some a) (h : record b c = .ok p) (held : 0 < a.q ∧ a.q ≤ b.q) (left : 0 < a.q + c.q)
    (room : 0 ≤ b.v + c.amount) : p.adjustment = 0 ∧ p.dv = c.amount := by
  obtain ⟨_, d, hd, e, _⟩ := record_ok h
  subst e
  simp only [fact, k, ha] at hd
  unfold correct at hd
  simp only at hd
  split at hd
  · cases hd
  split at hd
  · cases hd
  split at hd
  · cases hd
  split at hd
  · cases hd
  have one := share_of_all ⟨a.q + c.q, a.v + c.amount⟩ (b.q + c.q) (by simpa using left) (by simp; omega)
  have two := share_of_all a b.q held.1 held.2
  have zero : ¬ b.q + c.q = 0 := by omega
  have whole : stockChange b a ⟨a.q + c.q, a.v + c.amount⟩ (b.q + c.q) = c.amount := by
    simp only [stockChange, one, two, zero, ite_false]; omega
  rw [whole] at hd
  split at hd
  · cases hd
  injection hd with hd
  subst hd
  simp

/-- A purchase that never happened accepts no other correction, and units that already left cannot be uncounted. -/
@[rule "B-BR-FIS-130"]
theorem correction_refuses_what_is_gone (b : Balance) (c : Command) (k : c.kind = .correction)
    (h : c.acquired = some empty ∨ b.q + c.q < 0) : ∀ p, record b c ≠ .ok p := by
  intro p ok
  obtain ⟨a, ha, ne, _, _, _, after, _, _, low, _⟩ := correction_loses_nothing b c p k ok
  rcases h with h | h
  · rw [ha] at h; injection h with h; exact ne h
  · omega

/-! ### Returns by quantity (B-BR-FIS-275 to 277) -/

/-- `ledger.ReturnByQuantity`. `base` is frozen by the first return and `remaining` is what is left of it. -/
def returnPart (before : Balance) (source : Posting) (base remaining : Balance) (n : Int) : Except Refusal Posting :=
  if before.valid = false ∨ base.valid = false ∨ remaining.valid = false ∨ base.q = 0 ∨ base.v = 0 ∨ n < 1 ∨
      maxQuantity < n ∨ base.q < remaining.q ∨ (source.kind ≠ .sale ∧ source.kind ≠ .purchase) ∨
      consistent source = false then .error .invalid
  else if source.kind = .sale ∧ (base.q ≠ -source.dq ∨ base.v ≠ source.revenue) then .error .invalid
  else
    let returned := base.q - remaining.q
    if remaining.v ≠ base.v - base.share returned then .error .invalid
    else if remaining.q < n then .error .stale
    else
      let after : Balance := ⟨remaining.q - n, base.v - base.share (returned + n)⟩
      let credit := remaining.v - after.v
      let p : Posting := { kind := .customerReturn, before := before, acquiredBefore := remaining,
                           acquiredAfter := after }
      if source.kind = .sale then
        let cost : Balance := ⟨base.q, source.cost⟩
        let restore := cost.share (returned + n) - cost.share returned
        close { p with dq := n, dv := restore, revenue := -credit, cost := -restore }
      else if before.q < n then .error .insufficient
      else
        let removed := before.issueCost n
        close { p with kind := .supplierReturn, dq := -n, dv := -removed, adjustment := credit - removed }

theorem share_all (b : Balance) (h : 0 < b.q) : b.share b.q = b.v := share_of_all b b.q h (Int.le_refl _)

/-- One accepted return: the remainder falls by the returned units and by exactly the credit of this return. The last
return leaves nothing, so the parts add up to the original total and no more. -/
@[rule "B-BR-FIS-277"]
theorem parts_never_exceed_the_original (before base remaining : Balance) (source p : Posting) (n : Int)
    (h : returnPart before source base remaining n = .ok p) :
    0 < n ∧ n ≤ remaining.q ∧ p.acquiredBefore = remaining ∧ p.acquiredAfter.q = remaining.q - n ∧
      p.acquiredAfter.v = base.v - base.share (base.q - p.acquiredAfter.q) ∧
      (source.kind = .sale → p.kind = .customerReturn ∧ p.revenue = p.acquiredAfter.v - remaining.v ∧ p.dv = -p.cost) ∧
      (source.kind = .purchase → p.kind = .supplierReturn ∧ p.revenue = 0 ∧ p.cost = 0 ∧ p.expense = 0 ∧
        p.adjustment = (remaining.v - p.acquiredAfter.v) + p.dv) ∧
      (n = remaining.q → p.acquiredAfter = empty) := by
  unfold returnPart at h
  split at h
  · cases h
  split at h
  · cases h
  simp only at h
  split at h
  · cases h
  split at h
  · cases h
  rename_i shape _ _ _
  have bq : 0 < base.q := by
    have : base.valid = true := by cases t : base.valid <;> simp_all
    have := (valid_iff _).1 this
    omega
  have kinds : source.kind = .sale ∨ source.kind = .purchase := by
    by_cases s : source.kind = .sale
    · exact .inl s
    · by_cases t : source.kind = .purchase
      · exact .inr t
      · exact absurd (by simp [s, t]) shape
  have rest : ∀ m : Int, base.q - (remaining.q - m) = base.q - remaining.q + m := by intro m; omega
  have final : n = remaining.q → base.v - base.share (base.q - remaining.q + n) = 0 := by
    intro e; rw [show base.q - remaining.q + n = base.q by omega, share_all base bq]; omega
  split at h
  · rename_i k
    obtain ⟨e, _⟩ := close_ok h
    subst e
    refine ⟨by omega, by omega, rfl, rfl, by simp [rest], fun _ => ⟨rfl, by simp; omega, by simp⟩, ?_, ?_⟩
    · intro t; simp [k] at t
    · intro t; have := final t; simp [empty, this]; omega
  · rename_i k
    split at h
    · cases h
    obtain ⟨e, _⟩ := close_ok h
    subst e
    refine ⟨by omega, by omega, rfl, rfl, by simp [rest], ?_, fun _ => ⟨rfl, rfl, rfl, rfl, by simp; omega⟩, ?_⟩
    · intro t; exact absurd t k
    · intro t; have := final t; simp [empty, this]; omega

/-! ### Cases for the code -/

def balanceJson (b : Balance) : List Int := [b.q, b.v]

def postingJson (p : Posting) : Json := Json.mkObj [("kind", p.kind.code), ("n", toJson
  (balanceJson p.before ++ balanceJson p.after ++ [p.dq, p.dv, p.revenue, p.cost, p.expense, p.adjustment, p.opening] ++
    balanceJson p.acquiredBefore ++ balanceJson p.acquiredAfter))]

def answer : Except Refusal Posting → Json
  | .ok p => Json.mkObj [("refused", ""), ("posting", postingJson p)]
  | .error e => Json.mkObj [("refused", e.code), ("posting", Json.mkObj [("kind", ""), ("n", toJson ([] : List Int))])]

def case (b : Balance) (c : Command) : Json :=
  vector (Json.mkObj [("before", toJson (balanceJson b)), ("kind", c.kind.code), ("quantity", c.q), ("amount",
      c.amount),
    ("original", c.original.elim Json.null postingJson),
    ("acquired", c.acquired.elim Json.null fun a => toJson (balanceJson a))]) (answer (apply b c))

/-- A stored row for the cases; the model itself writes it. -/
def stored (b : Balance) (c : Command) : Posting :=
  match record b c with | .ok p => p | .error _ => { kind := c.kind, before := b }

def pools : List Balance := [empty, ⟨3, 100⟩, ⟨1000, 1⟩, ⟨maxQuantity, maxValue⟩]

def factCases : List Json :=
  (Kind.all.filter (fun k => k != .giveBack && k != .reversal && k != .correction)).flatMap fun k =>
    pools.flatMap fun b => ([(0, 0), (0, 50), (1, 0), (1, 50), (3, 0), (4, 50)] : List (Int × Int)).map fun (q, a) =>
      case b { kind := k, q := q, amount := a }

def edgeCases : List Json :=
  [ case ⟨10, 0⟩ { kind := .sale, q := 5, amount := 1 },
    case ⟨0, 5⟩ { kind := .purchase, q := 1, amount := 1 }, case ⟨-1, 0⟩ { kind := .purchase, q := 1, amount := 1 },
    case ⟨3, 100⟩ { kind := .sale, q := 2, amount := 90 }, case ⟨8, 100⟩ { kind := .withdrawal, q := 1 },
    case ⟨1000, 1⟩ { kind := .withdrawal, q := 500 }, case ⟨1000, 1⟩ { kind := .withdrawal, q := 499 },
    case ⟨1000, 0⟩ { kind := .withdrawal, q := 1000 },
    case ⟨150000, 93000⟩ { kind := .sale, q := 30000, amount := 25000 },
    case ⟨maxQuantity, maxValue⟩ { kind := .sale, q := maxQuantity - 1, amount := maxValue },
    case ⟨maxQuantity, maxValue - 1⟩ { kind := .withdrawal, q := maxQuantity - 1 },
    case ⟨maxQuantity - 1, 0⟩ { kind := .purchase, q := 1, amount := maxValue },
    case ⟨maxQuantity - 1, 0⟩ { kind := .purchase, q := 2, amount := 1 },
    case ⟨1, maxValue - 1⟩ { kind := .purchase, q := 1, amount := 2 },
    case empty { kind := .purchase, q := maxQuantity + 1, amount := 1 },
    case empty { kind := .purchase, q := 1, amount := maxValue + 1 },
    case empty { kind := .expense, amount := maxValue }, case empty { kind := .expense, amount := maxValue + 1 },
    case empty { kind := .expense, amount := -1 }, case ⟨5, 5⟩ { kind := .purchase, q := -1, amount := 1 },
    case ⟨5, 5⟩ { kind := .purchase, q := 1, amount := 1, acquired := some ⟨1, 1⟩ },
    case ⟨5, 5⟩ { kind := .sale, q := 1, amount := 1, original := some (stored empty { kind := .purchase, q := 5,
                                                                                       amount := 5 }) },
    case ⟨5, 50⟩ { kind := .count, q := 0 }, case ⟨5, 50⟩ { kind := .count, q := 5 },
        case ⟨5, 50⟩ { kind := .count, q := 5, amount := 1 },
    case ⟨5, 50⟩ { kind := .count, q := 4 }, case ⟨5, 50⟩ { kind := .count, q := 6, amount := 12 },
        case empty { kind := .count, q := 0 } ]

def originals : List Posting :=
  [ stored empty { kind := .purchase, q := 3, amount := 100 }, stored ⟨3, 100⟩ { kind := .sale, q := 1, amount := 90 },
    stored ⟨3, 100⟩ { kind := .withdrawal, q := 1 }, stored ⟨3, 100⟩ { kind := .count, q := 2 },
    stored ⟨3, 100⟩ { kind := .count, q := 4, amount := 7 }, stored ⟨3, 100⟩ { kind := .service, amount := 80 },
    stored ⟨3, 100⟩ { kind := .expense, amount := 60 }, stored empty { kind := .opening, q := 2, amount := 40 },
    stored empty { kind := .openingReceivable, amount := 40 }, stored empty { kind := .openingCash, amount := 41 },
    stored ⟨5, 160⟩ { kind := .correction, q := -1, amount := -30, acquired := some ⟨3, 100⟩ },
    moved ⟨3, 100⟩ (-1) (-33), moved empty 1 33 ]

/-- The same row with one number changed. -/
def altered (p : Posting) : List Posting :=
  [{ p with cost := p.cost + 1 }, { p with revenue := p.revenue + 1 }, { p with adjustment := p.adjustment + 1 },
   { p with after := ⟨p.after.q, p.after.v + 1⟩ }]

def undoCases : List Json :=
  originals.flatMap fun o =>
    let now := if o.kind = .correction then some o.acquiredAfter else none
    ([.giveBack, .reversal] : List Kind).flatMap (fun k =>
      [case o.after { kind := k, original := some o, acquired := now },
       case ⟨o.after.q + 2, o.after.v + 50⟩ { kind := k, original := some o, acquired := now }]) ++
    [case ⟨o.after.q, o.after.v + 1⟩ { kind := .reversal, original := some o, acquired := now },
     case o.after { kind := .reversal, original := some o, acquired := some ⟨2, 71⟩ },
     case o.after { kind := .reversal, original := some o },
     case o.after { kind := .reversal, original := some o, acquired := now, q := 1 }] ++
    (altered o).map fun bad => case o.after { kind := .reversal, original := some bad, acquired := now }

def again : List Json :=
  let sale := stored ⟨3, 100⟩ { kind := .sale, q := 1, amount := 90 }
  match apply sale.after { kind := .giveBack, original := some sale } with
  | .ok back => [case back.after { kind := .reversal, original := some back },
      case back.after { kind := .giveBack, original := some back },
      case back.after { kind := .giveBack }, case back.after { kind := .reversal }]
  | .error _ => []

def correctionCases : List Json :=
  ([(⟨3, 100⟩, ⟨3, 100⟩), (⟨2, 67⟩, ⟨3, 100⟩), (⟨5, 200⟩, ⟨3, 100⟩), (⟨0, 0⟩, ⟨3, 100⟩), (⟨3, 100⟩, ⟨0, 0⟩), (⟨3, 0⟩,
      ⟨3, 100⟩),
    (⟨3, 100⟩, ⟨0, 5⟩), (⟨3, 100⟩, ⟨5, 40⟩)] : List (Balance × Balance)).flatMap fun (b, a) =>
    ([(0, 0), (0, 10), (0, -10), (0, -100), (1, 0), (-1, 0), (-1, -40), (-3, -100), (-3, 0), (2, 33), (-2, -99)]
      : List (Int × Int)).map fun (q, v) => case b { kind := .correction, q := q, amount := v, acquired := some a }

def correctionEdges : List Json :=
  [ -- The example of the document: 100 units of 10,000 should cost 1,000 and 40 of them were sold.
    case ⟨60, 6000⟩ { kind := .correction, amount := -9000, acquired := some ⟨100, 10000⟩ },
    case ⟨3, 100⟩ { kind := .correction, amount := 5 },
    case ⟨maxQuantity, 5⟩ { kind := .correction, q := 1, amount := 1, acquired := some ⟨3, 5⟩ },
    case ⟨1, 1⟩ { kind := .correction, amount := maxValue, acquired := some ⟨1, 1⟩ },
    case ⟨1, 1⟩ { kind := .correction, amount := maxValue - 1, acquired := some ⟨1, 1⟩ },
    case empty { kind := .correction, amount := maxValue - 1, acquired := some ⟨1, 1⟩ },
    case ⟨1, 5⟩ { kind := .correction, amount := -(maxValue - 1), acquired := some ⟨1, maxValue⟩ } ]

def partCase (b : Balance) (s : Posting) (base left : Balance) (n : Int) : Json :=
  vector (Json.mkObj [("before", toJson (balanceJson b)), ("source", postingJson s), ("base",
      toJson (balanceJson base)),
    ("remaining", toJson (balanceJson left)), ("quantity", n)]) (answer (returnPart b s base left n))

def partCases : List Json :=
  let sale := stored ⟨10, 137⟩ { kind := .sale, q := 3, amount := 100 }
  let purchase := stored empty { kind := .purchase, q := 3, amount := 100 }
  let lefts : List Balance := [⟨3, 100⟩, ⟨2, 67⟩, ⟨1, 33⟩, ⟨0, 0⟩, ⟨2, 66⟩, ⟨4, 100⟩]
  (lefts.flatMap fun left => ([0, 1, 2, 3, 4] : List Int).flatMap fun n =>
    [partCase ⟨7, 96⟩ sale ⟨3, 100⟩ left n, partCase ⟨2, 200⟩ purchase ⟨3, 100⟩ left n]) ++
  [ partCase ⟨7, 96⟩ sale ⟨3, 99⟩ ⟨3, 99⟩ 1, partCase ⟨7, 96⟩ sale ⟨4, 100⟩ ⟨4, 100⟩ 1,
    partCase ⟨7, 96⟩ (stored empty { kind := .service, amount := 9 }) ⟨3, 9⟩ ⟨3, 9⟩ 1,
    partCase ⟨7, 96⟩ { sale with cost := sale.cost + 1 } ⟨3, 100⟩ ⟨3, 100⟩ 1,
    partCase ⟨9, 600⟩ purchase ⟨5, 50⟩ ⟨5, 50⟩ 5, partCase ⟨9, 600⟩ purchase ⟨5, 0⟩ ⟨5, 0⟩ 5,
    partCase ⟨maxQuantity, 5⟩ sale ⟨3, 100⟩ ⟨3, 100⟩ 1, partCase ⟨7, 96⟩ sale ⟨3, 100⟩ ⟨3, 100⟩ (maxQuantity + 1) ]

/-- What the stock card accepts as a stored row, with and without its original. -/
def movementCases : List Json :=
  let check (p : Posting) (o : Option Posting) : Json :=
    let now := o.bind fun o => if o.kind = .correction then some o.acquiredAfter else none
    let ok : Bool := match p.kind with
      | .purchase | .sale | .withdrawal | .count | .correction | .opening | .transfer => o.isNone && consistent p
      | .reversal | .giveBack => match o with
        | none => false
        | some o => !o.kind.direct && gives (apply p.before { kind := p.kind, original := some o, acquired := now }) p
      | _ => false
    vector (Json.mkObj [("posting", postingJson p), ("original", o.elim Json.null postingJson)]) ok
  originals.flatMap fun o =>
    let now := if o.kind = .correction then some o.acquiredAfter else none
    let undone := match apply o.after { kind := .reversal, original := some o, acquired := now } with
      | .ok p => p
      | .error _ => o
    [check o none, check o (some o), check undone (some o), check undone none] ++ (altered o).map (check · none) ++
      (altered undone).map (check · (some o))

def vectors : List Vectors :=
  [ ⟨"fis1/ledger-post", ["B-BR-FIS-LED-001", "B-BR-FIS-LED-002", "B-BR-FIS-LED-003", "B-BR-FIS-LED-005",
      "B-BR-FIS-141"],
      (factCases ++ edgeCases).toArray⟩,
    ⟨"fis1/ledger-undo", ["B-BR-FIS-LED-004", "B-BR-FIS-LED-005", "B-BR-FIS-003"], (undoCases ++ again).toArray⟩,
    ⟨"fis1/ledger-correction", ["B-BR-FIS-130"], (correctionCases ++ correctionEdges).toArray⟩,
    ⟨"fis1/ledger-return", ["B-BR-FIS-277"], partCases.toArray⟩,
    ⟨"fis1/ledger-movement", ["B-BR-FIS-033"], movementCases.toArray⟩ ]

end Abastevo.Fis1Ledger

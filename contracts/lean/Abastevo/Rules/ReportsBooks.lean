import Abastevo.Rules.Emp5Stock
import Abastevo.Rules.Emp1Payable
import Abastevo.Rules.Emp4Expense
import Abastevo.Rules.Emp8Payable

/-! The books of a company: the fuel of its tanks, its one cost for each origin and what it owes
(`docs/enterprise/modules/fuel-stock.md`, BR-STOCK, and `expenses-finance.md`, BR-EXP and BR-FIN). The tanks are the
ones of `Emp5Stock`, the costs of `Emp1Expense` and `Emp4Expense`, the obligations of `Emp1Payable` and the supplier
bills that a company pays of `Emp8Payable`; their cases are replayed against the real functions. -/

namespace Abastevo.ReportsBooks

/-! ### Stock: every litre and every product (BR-STOCK-001, 003 and 004) -/

section Stock

open Emp5Stock

/-- The litres that an accepted command brings in or takes out. A transfer stays inside the yard. -/
def litres : Command → Int
  | .receive _ _ quantity _ => quantity
  | .dispense _ _ quantity => -quantity
  | .transfer .. => 0
  | .adjust _ delta _ => delta

/-- The commands that were accepted, one after the other. -/
def accepted (y : Yard) : List Command → List Command
  | [] => []
  | c :: rest => if (send y c).refusals = y.refusals then c :: accepted (send y c) rest else accepted (send y c) rest

theorem refused (y : Yard) (r : Refusal) : (y.refuse r).refusals ≠ y.refusals := by
  intro h
  have := congrArg List.length h
  simp [Yard.refuse] at this

/-- What one command does to the litres of the yard and to what each tank holds. -/
theorem send_litres (y : Yard) (c : Command) :
    (send y c).a.quantity + (send y c).b.quantity = y.a.quantity + y.b.quantity
        + (if (send y c).refusals = y.refusals then litres c else 0)
      ∧ (send y c).a.product = y.a.product ∧ (send y c).a.unit = y.a.unit
      ∧ (send y c).b.product = y.b.product ∧ (send y c).b.unit = y.b.unit := by
  cases c with
  | receive second product quantity paid =>
    cases ok : receive (y.tank second) product quantity paid with
    | error r =>
      have e : send y (.receive second product quantity paid) = y.refuse r := by simp only [send, ok]
      rw [e, ite_eq_right (refused y r)]; simp [Yard.refuse]
    | ok t =>
      obtain ⟨_, _, _, rfl⟩ := receive_ok _ _ _ _ _ ok
      simp only [send, ok]
      cases second <;> simp [Yard.put, Yard.tank, litres] <;> omega
  | dispense second product quantity =>
    cases ok : dispense (y.tank second) product quantity with
    | error r =>
      have e : send y (.dispense second product quantity) = y.refuse r := by simp only [send, ok]
      rw [e, ite_eq_right (refused y r)]; simp [Yard.refuse]
    | ok u =>
      obtain ⟨_, _, _, _, _, _, tank⟩ := dispense_ok _ u.1 _ u.2 _ ok
      simp only [send, ok]
      cases second <;> simp [Yard.put, Yard.tank, tank, litres] <;> omega
  | transfer back product quantity =>
    cases ok : transfer (y.tank back) (y.tank !back) product quantity with
    | error r =>
      have e : send y (.transfer back product quantity) = y.refuse r := by simp only [send, ok]
      rw [e, ite_eq_right (refused y r)]; simp [Yard.refuse]
    | ok u =>
      obtain ⟨_, _, _, _, _, _, _, _, one, two⟩ := transfer_ok _ _ u.1 u.2.1 _ u.2.2 _ ok
      simp only [send, ok]
      cases back <;> simp [Yard.put, Yard.tank, one, two, litres] <;> omega
  | adjust second delta reasoned =>
    cases ok : adjust (y.tank second) delta reasoned with
    | error r =>
      have e : send y (.adjust second delta reasoned) = y.refuse r := by simp only [send, ok]
      rw [e, ite_eq_right (refused y r)]; simp [Yard.refuse]
    | ok u =>
      obtain ⟨_, _, _, _, _, tank⟩ := adjust_ok _ u.1 u.2 _ _ ok
      simp only [send, ok]
      cases second <;> simp [Yard.put, Yard.tank, tank, litres] <;> omega

/-- After any commands, the litres of the two tanks are the ones that they had, plus the accepted purchases and
corrections, minus the accepted fills: none is made, lost or rounded. -/
@[rule "BR-STOCK-001"]
theorem no_litre_is_made_or_lost (commands : List Command) (y : Yard) :
    (commands.foldl send y).a.quantity + (commands.foldl send y).b.quantity =
      y.a.quantity + y.b.quantity + ((accepted y commands).map litres).sum := by
  induction commands generalizing y with
  | nil => simp [accepted]
  | cons c rest ih =>
    rw [List.foldl_cons, ih (send y c), (send_litres y c).1, accepted]
    split
    · simp only [List.map_cons, List.sum_cons]; omega
    · omega

/-- A tank keeps its product and its unit for life: no purchase, fill, transfer or correction mixes two of them. -/
@[rule "BR-STOCK-001"]
theorem a_tank_keeps_its_product_and_unit (commands : List Command) (y : Yard) (second : Bool) :
    ((commands.foldl send y).tank second).product = (y.tank second).product
      ∧ ((commands.foldl send y).tank second).unit = (y.tank second).unit := by
  induction commands generalizing y with
  | nil => exact ⟨rfl, rfl⟩
  | cons c rest ih =>
    obtain ⟨_, a, b, d, e⟩ := send_litres y c
    rw [List.foldl_cons]
    obtain ⟨p, u⟩ := ih (send y c)
    rw [p, u]
    cases second
    · exact ⟨a, b⟩
    · exact ⟨d, e⟩

/-- The purchases of fuel alone never cost anything, however many they are, and what the vehicles cost is never more
than what was paid for the fuel: a litre that is bought and then filled is one cost and not two. -/
@[rule "BR-STOCK-003"]
theorem the_fuel_costs_once_what_was_paid_for_it (commands : List Command) (y : Yard)
    (new : y.a.value = 0 ∧ y.b.value = 0 ∧ y.paid = 0 ∧ y.consumed = 0 ∧ y.writtenOff = 0) :
    (commands.foldl send y).consumed ≤ (commands.foldl send y).paid
      ∧ ((∀ c ∈ commands, ∀ s p q, c ≠ .dispense s p q) → (commands.foldl send y).consumed = 0) := by
  constructor
  · have h := every_centavo_of_the_yard_is_in_one_place commands y
    simp only at h
    omega
  · obtain ⟨_, _, _, none_, _⟩ := new
    have still : ∀ (l : List Command) (y : Yard), y.consumed = 0 → (∀ c ∈ l, ∀ s p q, c ≠ .dispense s p q) →
        (l.foldl send y).consumed = 0 := by
      intro l
      induction l with
      | nil => intro y zero _; exact zero
      | cons c rest ih =>
        intro y zero buys
        rw [List.foldl_cons]
        refine ih (send y c) ?_ fun d m => buys d (List.mem_cons_of_mem _ m)
        rw [only_a_fill_is_a_cost y c (buys c (List.mem_cons_self ..)), zero]
    exact still commands y none_

/-- Every correction that a tank accepted, over any commands, was sent with its reason. -/
@[rule "BR-STOCK-004"]
theorem every_accepted_correction_has_a_reason (commands : List Command) (y : Yard) (second : Bool) (delta : Int)
    (reasoned : Bool) (h : .adjust second delta reasoned ∈ accepted y commands) : reasoned = true := by
  induction commands generalizing y with
  | nil => exact absurd h (List.not_mem_nil)
  | cons c rest ih =>
    rw [accepted] at h
    split at h
    · rename_i taken
      rcases List.mem_cons.mp h with e | m
      · subst e
        cases reasoned with
        | true => rfl
        | false =>
          obtain ⟨r, same, _⟩ := a_wrong_product_or_a_silent_correction_changes_nothing y (.adjust second delta false)
            rfl
          rw [same] at taken
          exact absurd taken (refused y r)
      · exact ih _ m
    · exact ih _ h

/-- A purchase of fuel is not an origin of a cost either, whatever record it points to. -/
@[rule "BR-STOCK-003"]
theorem a_purchase_for_the_tank_is_no_expense (org : Nat) (source : Option Emp1Expense.Ref) :
    Emp1Expense.origin org "STOCK_PURCHASE" source = .error .notCostOrigin :=
  Emp1Expense.a_settlement_is_never_a_cost org _ source (by decide)

end Stock

/-! ### One origin, one cost (BR-EXP-001) -/

section Expense

open Emp1Expense (Entry Scope Totals totals)

/-- A total that is accepted has each fueling and each work order once at the most, so sending the cost of one again,
under any number, never adds to it. -/
@[rule "BR-EXP-001"]
theorem one_origin_is_one_cost (s : Scope) (entries : List Entry) (t : Totals) (h : totals s entries = .ok t)
    (origin : Emp1Expense.Kind × Nat) : (entries.filter fun e => e.key = origin).length ≤ 1 := by
  have apart := (Emp1Expense.no_cost_is_counted_twice s entries t h).filter fun e => decide (e.key = origin)
  have all : ∀ e ∈ entries.filter fun e => decide (e.key = origin), e.key = origin := fun e m => by
    simpa using (List.mem_filter.mp m).2
  revert apart all
  generalize (entries.filter fun e => decide (e.key = origin)) = l
  intro apart all
  match l with
  | [] => simp
  | [_] => simp
  | a :: b :: rest =>
    have two := (List.pairwise_cons.mp apart).1 b (List.mem_cons_self ..)
    exact absurd ((all a (List.mem_cons_self ..)).trans (all b (by simp)).symm) two.2

/-- A document, a reimbursement, a card statement or a payment is refused as the origin of a cost, whatever it
names. -/
@[rule "BR-EXP-001" "BR-DOC-003"]
theorem no_paper_and_no_payment_is_a_cost (org : Nat) (source : Option Emp1Expense.Ref) (raw : String)
    (h : raw ∈ ["DOCUMENT", "REIMBURSEMENT", "CARD_STATEMENT", "PAYMENT", "ADVANCE"]) :
    Emp1Expense.origin org raw source = .error .notCostOrigin :=
  Emp1Expense.a_settlement_is_never_a_cost org raw source (by
    revert h
    simp only [List.mem_cons, List.not_mem_nil, or_false]
    rintro (rfl | rfl | rfl | rfl | rfl) <;> decide)

/-- And the server keeps one expense for a fueling however many times it is projected again. -/
@[rule "BR-EXP-001"]
theorem a_fueling_projected_again_is_the_same_expense (f : Emp4Expense.Fueling) (zoned : Bool)
    (first : Emp4Expense.Record) (again : List Emp4Expense.Record)
    (own : ∀ r ∈ first :: again, ∃ expense, Emp4Expense.project expense f zoned = some r) :
    (first :: again).foldl Emp4Expense.serve none = some first ∧ first.paid = f.paid :=
  let h := Emp4Expense.a_fueling_costs_its_paid_total_once f zoned first again own
  ⟨h.1, h.2.1⟩

end Expense

/-! ### Settlement is distinct (BR-FIN-001) -/

section Finance

open Emp1Expense (Entry Scope)
open Emp1Payable

/-- The cost of a period is the same whatever is owed and paid, and what is owed and paid is the same whatever else
was spent: neither view is computed from the other. -/
@[rule "B-BR-EMP-197"]
theorem what_is_owed_and_what_was_spent_are_two_views (s : Scope) (costs costs' : List Entry)
    (owed owed' : List Payable) (v same_cost same_debt : Views) (h : views s costs owed = .ok v)
    (c : views s costs owed' = .ok same_cost) (d : views s costs' owed = .ok same_debt) :
    same_cost.cost = v.cost ∧ same_debt.obligation = v.obligation ∧ same_debt.settled = v.settled
      ∧ same_debt.remaining = v.remaining := by
  have a := (no_payable_changes_a_cost s costs owed v h).1
  have b := (no_payable_changes_a_cost s costs owed' same_cost c).1
  rw [a] at b
  have debt : ∀ (costs : List Entry) (w : Views), views s costs owed = .ok w →
      w.obligation = ((owed.filter fun p => !p.cancelled).map (·.obligation)).sum
        ∧ w.settled = (owed.map (·.settled)).sum ∧ w.remaining = (owed.map (·.remaining)).sum := by
    intro costs w ok
    unfold views at ok
    split at ok
    · simp at ok
    · split at ok
      · simp at ok
      · split at ok
        · simp at ok
        · cases ok; exact ⟨rfl, rfl, rfl⟩
  obtain ⟨p, q, r⟩ := debt costs v h
  obtain ⟨p', q', r'⟩ := debt costs' same_debt d
  exact ⟨(Except.ok.inj b).symm, p'.trans p.symm, q'.trans q.symm, r'.trans r.symm⟩

/-- The amounts are exact: after any payments, what was paid and what is left give what is owed, to the centavo, and
nobody is paid more than the approved costs give. -/
@[rule "B-BR-EMP-195"]
theorem what_was_paid_and_what_is_left_give_what_is_owed (org : Nat) (i : Input) (p : Payable)
    (h : recognize org i = .ok p) (acts : List Act) (live : (run acts p).cancelled = false) :
    (run acts p).settled + (run acts p).remaining = p.obligation
      ∧ (run acts p).settled ≤ Emp1Expense.amountOf (· == .approved) (i.lines.map (·.cost)) := by
  have sound := run_keeps acts p (new_is_sound h)
  have same : (run acts p).obligation = p.obligation := by unfold Payable.obligation; rw [sound.2.1]
  have fits := sound.1.fits
  have most := (an_obligation_never_passes_its_costs org i p h).2.1
  constructor
  · unfold Payable.remaining
    rw [live]
    simp only [Bool.false_eq_true, ↓reduceIte]
    omega
  · omega

end Finance

/-! The bills that the requests of a company record and pay: `PayableFacts.Admit` decides each of them. -/

section Bills

open Emp8Payable

theorem standing_is_no_debt (b : Book) (p : Entry → Prop) [DecidablePred p] :
    0 ≤ (b.map fun e => if p e then (e.amount : Int) else 0).sum := by
  induction b with
  | nil => simp
  | cons e rest ih => simp only [List.map_cons, List.sum_cons]; split <;> omega

/-- One command keeps what was paid inside what is owed, while the costs stay the same. -/
theorem step_fits (b : Book) (w : Now × Command) (fits : paid b ≤ owed b w.1.cost) :
    paid (step b w) ≤ owed (step b w) w.1.cost := by
  obtain ⟨n, c⟩ := w
  cases ok : admit b n c with
  | error e => simpa only [step, ok] using fits
  | ok a =>
    have after : step b (n, c) = b ++ [⟨b.length + 2, c.kind, a, c.undoes⟩] := by simp only [step, ok]
    have live := (seen_now ok).2.1
    cases k : c.kind with
    | payment =>
      have most := (a_payment_never_passes_what_remains b n c a k ok).2.1
      have same : owed (step b (n, c)) n.cost = owed b n.cost := by
        rw [after]; simp [owed, cancelled, k]
      rw [same]; exact most
    | reversal =>
      rw [after]
      simp only [owed, cancelled] at fits ⊢
      simp only [paid, List.map_append, List.sum_append, List.any_append, List.map_cons, List.map_nil, k,
        List.sum_cons, List.sum_nil, List.any_cons, List.any_nil] at fits ⊢
      simp only [cancelled] at live
      simp [live] at fits ⊢
      omega
    | cancellation =>
      have none_ := (cancelled_now k ok).1
      rw [after]
      simp only [paid] at none_
      simp [owed, cancelled, paid, k, none_]
    | other => exact absurd k (never_other ok)

/-- After any payments, reversals and cancellations of a bill, what was paid is the payments that stand, whole, and it
is never less than nothing nor more than what the costs of the bill say: so a bill that nobody corrected is never
overpaid. -/
@[rule "BR-FIN-001"]
theorem what_was_paid_never_passes_what_the_costs_say (cost : Nat) (work : List (Now × Command))
    (same : ∀ w ∈ work, w.1.cost = cost) :
    paid (life work) = standing (life work) ∧ 0 ≤ paid (life work) ∧ paid (life work) ≤ owed (life work) cost
      ∧ stateOf (owed (life work) cost) (paid (life work)) (cancelled (life work)) ≠ .overpaid := by
  have exact_ := what_is_paid_is_what_stands work
  have fits : ∀ (l : List (Now × Command)) (b : Book), (∀ w ∈ l, w.1.cost = cost) → paid b ≤ owed b cost →
      paid (l.foldl step b) ≤ owed (l.foldl step b) cost := by
    intro l
    induction l with
    | nil => intro b _ h; exact h
    | cons w rest ih =>
      intro b all h
      have one := all w (List.mem_cons_self ..)
      refine ih (step b w) (fun v m => all v (List.mem_cons_of_mem _ m)) ?_
      rw [← one] at h ⊢
      exact step_fits b w h
  have most := fits work [] same (by simp [paid, owed, cancelled])
  refine ⟨exact_, by rw [exact_]; exact standing_is_no_debt _ _, most, ?_⟩
  unfold stateOf
  split
  · decide
  · split
    · rename_i less; have : paid (life work) ≤ owed (life work) cost := most; omega
    · split
      · decide
      · split <;> decide

end Bills

def vectors : List Vectors := []

end Abastevo.ReportsBooks

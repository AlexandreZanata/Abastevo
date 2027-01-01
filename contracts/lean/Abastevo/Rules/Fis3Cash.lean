import Abastevo.Rules.Fis1Cash
import Abastevo.Rules.Fis1Schedule

/-! B-BR-FIS-131, 139 and 142: the account of a corrected purchase, the check of a divided bank transaction and the
opening accounts (`docs/enterprise/fiscal/corrections.md`; `internal/modules/fiscalissuance/domain/cash` and
`domain/schedule`). The functions are the ones of `Fis1Cash` and `Fis1Schedule`; this file proves what these rules say
of them. -/

namespace Abastevo.Fis3Cash

open Lean (Json toJson)
open Fis1Cash

/-! ### Adjusted payable (B-BR-FIS-131) -/

/-- A correction changes what is owed and nothing that was paid: the same account, one revision later. -/
def corrected (a : Account) (value : Int) : Account :=
  { a with adjustments := a.adjustments + 1, revision := a.revision + 1, current := value }

/-- After a correction the amount due is the corrected value, or zero for a purchase that never happened. The face and
the payments stay, and the state follows the new difference. -/
@[rule "B-BR-FIS-131"]
theorem a_corrected_purchase_owes_the_corrected_value (a : Account) (value : Int) (p : Position)
    (counted : 0 ≤ a.adjustments) (own : a.corrected = false) (h : position (corrected a value) = .ok p) :
    p.due = value ∧ (corrected a value).face = a.face ∧ (corrected a value).paid = a.paid ∧
      p.balance = (if value < a.paid then a.paid - value else value - a.paid) ∧ (p.state = .overpaid ↔ value < a.paid) ∧
      (value = 0 ∧ a.paid = 0 → p.state = .cancelled) := by
  have due : (corrected a value).due = value := by
    simp only [Account.due, corrected, own, Bool.false_eq_true, ite_false]; rw [ite_eq_left (by omega)]
  obtain ⟨one, _, bal, over, _⟩ := balance_is_the_difference _ p h
  rw [due] at one bal over
  refine ⟨one, rfl, rfl, bal, over, fun ⟨z, q⟩ => ?_⟩
  obtain ⟨d, _, _, e⟩ := position_ok h
  subst e
  unfold place
  rw [due, show (corrected a value).paid = a.paid from rfl]
  simp [z, q]

/-- A higher amount opens a settled account again, for exactly the difference. -/
@[rule "B-BR-FIS-131"]
theorem a_higher_amount_reopens_a_settled_account (a : Account) (value : Int) (before after : Position)
    (counted : 0 ≤ a.adjustments) (own : a.corrected = false) (settled : position a = .ok before)
    (state : before.state = .settled) (more : a.due < value) (h : position (corrected a value) = .ok after) :
    after.state = .part ∧ after.balance = value - a.paid ∧ 0 < after.balance ∧ after.direction = before.direction := by
  obtain ⟨d, hd, r, e⟩ := position_ok settled
  subst e
  have full : a.paid = a.due ∧ 0 < a.paid ∧ (place a d).direction = d := by
    have := r.2.1
    unfold place at state ⊢
    repeat' split at state
    all_goals first | (cases state; done) | skip
    rename_i x y z w
    rw [ite_eq_right x, ite_eq_right y, ite_eq_right z, ite_eq_left w]
    exact ⟨w, by omega, rfl⟩
  obtain ⟨d', hd', _, e'⟩ := position_ok h
  have same : d' = d := by
    have : (corrected a value).kind = a.kind := rfl
    rw [this, hd] at hd'; exact (Option.some.inj hd').symm
  have due : (corrected a value).due = value := by
    simp only [Account.due, corrected, own, Bool.false_eq_true, ite_false]; rw [ite_eq_left (by omega)]
  subst e' same
  rw [full.2.2]
  unfold place
  rw [due, show (corrected a value).paid = a.paid from rfl, ite_eq_right (by omega), ite_eq_right (by omega),
    ite_eq_right (by omega), ite_eq_right (by omega)]
  exact ⟨rfl, rfl, by simp only; omega, rfl⟩

/-- A refund is accepted only while the payments exceed the amount due, for at most the difference, and a payment only
while they do not. -/
@[rule "B-BR-FIS-131"]
theorem only_an_overpaid_account_takes_a_refund (a : Account) (c : Command) (e : Event) (h : apply a c = .ok e) :
    (c.kind = .refund → a.due < a.paid ∧ e.amount ≤ a.paid - a.due ∧ e.direction = a.kind.direction.map Dir.flip) ∧
      (c.kind = .settle → ¬a.due < a.paid ∧ e.amount ≤ a.due - a.paid) := by
  refine ⟨fun k => ?_, fun k => ?_⟩
  · have r := refund_returns_only_the_excess a c e k h
    exact ⟨by omega, by omega, r.2.2⟩
  · have r := payment_never_exceeds_the_debt a c e k h
    exact ⟨by omega, by omega⟩

/-- What `consume` leaves is the face without the sum of the lines. -/
theorem consume_sum : ∀ {lines : List Fis1Schedule.Line} {left : Int} {after : Nat} {rest : Int},
    Fis1Schedule.consume left after lines = some rest → rest = left - (lines.map (·.amount)).sum := by
  intro lines
  induction lines with
  | nil => intro left after rest h; cases h; simp
  | cons l tail ih =>
    intro left after rest h
    simp only [Fis1Schedule.consume] at h
    split at h
    · cases h
    · have := ih h
      simp only [List.map_cons, List.sum_cons]; omega

/-- A plan is accepted only when its total is the amount due, so the plan of one amount never fits another one. -/
@[rule "B-BR-FIS-131"]
theorem a_plan_holds_only_for_the_amount_due (due other : Int) (lines : List Fis1Schedule.Line) (some_ : lines ≠ [])
    (h : Fis1Schedule.validate due (some lines) = true) :
    (lines.map (·.amount)).sum = due ∧ (other ≠ due → Fis1Schedule.validate other (some lines) = false) := by
  have total (n : Int) (h : Fis1Schedule.validate n (some lines) = true) : (lines.map (·.amount)).sum = n := by
    simp only [Fis1Schedule.validate] at h
    split at h
    · cases h
    split at h
    · cases h
    rename_i rest e
    have empty_ : lines.isEmpty = false := by cases lines with | nil => exact absurd rfl some_ | cons _ _ => rfl
    simp only [empty_, Bool.false_or, decide_eq_true_eq] at h
    have := consume_sum e
    omega
  refine ⟨total due h, fun ne => ?_⟩
  cases v : Fis1Schedule.validate other (some lines) with
  | false => rfl
  | true => exact absurd ((total other v).symm.trans (total due h)) ne

/-! ### Check a divided transaction (B-BR-FIS-139) -/

/-- The evidence of one part is the total of the transaction, never the part, and the check says only the amount of
that part. -/
@[rule "B-BR-FIS-139"]
theorem a_part_is_checked_with_the_total_of_the_transaction (a : Account) (c : Command) (e o : Event)
    (k : c.kind = .match_) (part : c.original = some o) (divided : o.total ≠ 0) (h : apply a c = .ok e) :
    c.amount = o.total ∧ e.amount = o.amount ∧ (o.amount ≠ o.total → c.amount ≠ e.amount) := by
  obtain ⟨o', ho', two, _, _, amount, _⟩ := match_needs_the_exact_evidence a c e k h
  rw [part] at ho'; cases ho'
  have whole : o.whole = o.total := by simp [Event.whole, divided]
  rw [whole] at amount
  have pay : o.kind ≠ .writeOff := by rcases two with t | t <;> rw [t] <;> simp
  have l := linked (.inl k) h
  have same : e.amount = o.amount := by
    unfold link at l
    rw [part] at l
    simp only [pay, ite_false] at l
    obtain ⟨_, l⟩ := passed l
    obtain ⟨_, l⟩ := passed l
    split at l
    · iterate 6 (obtain ⟨_, l⟩ := passed l)
      rw [ite_eq_left k] at l
      cases l; rfl
    · cases l
  exact ⟨amount, same, fun ne => by omega⟩

/-- The amount of the part alone is refused as evidence. -/
@[rule "B-BR-FIS-139"]
theorem the_amount_of_the_part_is_not_evidence (a : Account) (c : Command) (o : Event) (k : c.kind = .match_)
    (part : c.original = some o) (divided : o.total ≠ 0) (less : o.amount ≠ o.total) (typed : c.amount = o.amount) :
    ∀ e, apply a c ≠ .ok e := by
  intro e h
  have := (a_part_is_checked_with_the_total_of_the_transaction a c e o k part divided h).1
  omega

/-! ### Opening accounts (B-BR-FIS-142) -/

/-- The account that the ledger already knew with the same direction and no merchandise. -/
def ordinary : Source → Source
  | .openingReceivable => .service
  | .openingPayable => .expense
  | k => k

theorem ordinary_same (a : Account) (k : a.kind = .openingReceivable ∨ a.kind = .openingPayable) :
    position a = position { a with kind := ordinary a.kind } := by
  cases a
  simp only at k
  rcases k with k | k <;> subst k <;>
    simp [position, ordinary, Source.direction, Account.readable, Account.adjustmentsOk, Account.ceiling, Account.due,
      Account.events, place]

theorem ordinary_link (a : Account) (c : Command) (k : a.kind = .openingReceivable ∨ a.kind = .openingPayable) :
    link a c = link { a with kind := ordinary a.kind } c := by
  cases a
  simp only at k
  rcases k with k | k <;> subst k <;> simp [link, undoWriteOff, ordinary, Source.direction, Account.ceiling]

/-- An opening receivable is the account of a service and an opening payable the account of an expense: every payment,
refund, match and reversal gets the same answer. -/
@[rule "B-BR-FIS-142"]
theorem an_opening_account_behaves_as_any_other (a : Account) (c : Command)
    (k : a.kind = .openingReceivable ∨ a.kind = .openingPayable) :
    position a = position { a with kind := ordinary a.kind } ∧
      apply a c = apply { a with kind := ordinary a.kind } c := by
  refine ⟨ordinary_same a k, ?_⟩
  unfold apply
  rw [← ordinary_same a k, ← ordinary_link a c k]

/-! ### Cases for the code -/

/-- The accounts that a correction finds: unpaid, paid in part or in full, and paid above the face after an earlier
rise. -/
def foundAccounts : List Account :=
  ([.purchase, .expense] : List Source).flatMap (fun k =>
    ([0, 40, 100] : List Int).map fun paid =>
      if paid = 0 then { kind := k, face := 100 }
        else { kind := k, face := 100, paid := paid, revision := 2, unmatched := 1 }) ++
  ([101, 150, 250] : List Int).map fun paid =>
    { kind := .purchase, face := 100, paid := paid, revision := 3, unmatched := 1, adjustments := 1, current := 250 }

/-- A purchase of 100, what was paid of it, and the value after one correction. -/
def adjustedCases : List Json :=
  foundAccounts.flatMap fun before => ([0, 39, 40, 41, 99, 100, 101, 250, maxValue, maxValue + 1, -1] : List Int).map
    fun value =>
      let paid := before.paid
      let a := corrected before value
      let c (kind : EventKind) (n : Int) : Command :=
        { kind := kind, method := "PIX", digest := 7, amount := n, revision := a.revision }
      let left := if a.due < paid then paid - a.due else a.due - paid
      vector (Json.mkObj [("account", accountJson a), ("amounts", toJson [1, left, left + 1])])
        (Json.mkObj [("position", (match position a with
            | .ok p => Json.arr #[p.state.code, p.direction.code, s!"{p.due}", s!"{p.balance}"]
            | .error r => Json.arr #[r.code])),
          ("settle", Json.arr (([1, left, left + 1] : List Int).map fun n => answer (apply a (c .settle n))).toArray),
          ("refund", Json.arr (([1, left, left + 1] : List Int).map fun n => answer (apply a (c .refund n))).toArray)])

/-- Checks of the parts of one transaction of 100, with the total and with every other amount. -/
def dividedCases : List Json :=
  let a : Account := { kind := .purchase, face := 100, paid := 40, revision := 2, unmatched := 1 }
  let part (total : Int) : Event :=
    { kind := .settle, direction := some .out, digest := 7, amount := 40, total := total }
  ([0, 40, 41, 100] : List Int).flatMap fun total => ([39, 40, 41, 100, 60] : List Int).flatMap fun typed =>
    ([.in_, .out] : List Dir).map fun d =>
      let original := some (part total)
      applyCase a
        { kind := .match_, direction := some d, digest := 7, amount := typed, revision := 2, original := original }

def openingCases : List Json :=
  let accounts : List Account := [.openingReceivable, .openingPayable].flatMap fun k =>
    [{ kind := k, face := 100 }, { kind := k, face := 100, paid := 40, revision := 2, unmatched := 1 },
      { kind := k, face := 100, paid := 100, revision := 2, unmatched := 1 },
      { kind := k, face := 100, corrected := true, revision := 2 },
      { kind := k, face := 100, paid := 40, revision := 3, unmatched := 1, corrected := true }]
  accounts.flatMap fun a => ([.settle, .refund] : List EventKind).flatMap fun kind =>
    ([1, 40, 60, 100, 101] : List Int).map fun n =>
    applyCase a { kind := kind, method := "PIX", digest := 7, amount := n, revision := a.revision }

def vectors : List Vectors :=
  [⟨"fis3/adjusted-account", ["B-BR-FIS-131"], adjustedCases.toArray⟩,
    ⟨"fis3/divided-check", ["B-BR-FIS-139"], dividedCases.toArray⟩,
    ⟨"fis3/opening-cash-account", ["B-BR-FIS-142"], openingCases.toArray⟩]

end Abastevo.Fis3Cash

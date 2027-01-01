import Abastevo.Kernel.Contract

/-! Access: station agreements and single-use fuel vouchers (`docs/enterprise/modules/station-commerce.md`). -/

namespace Abastevo.AccessAgreement

open Lean

/-! ### The agreement between a company and a station. Times are seconds. -/

inductive State | proposed | active | suspended | ended | declined
  deriving DecidableEq, Repr

namespace State
def all : List State := [.proposed, .active, .suspended, .ended, .declined]
def code : State → String
  | proposed => "PROPOSED" | active => "ACTIVE" | suspended => "SUSPENDED" | ended => "ENDED" | declined => "DECLINED"
end State

/-- `Agreement.move`. -/
def canMove : State → State → Bool
  | .proposed, .active | .proposed, .declined | .proposed, .ended => true
  | .active, .suspended | .active, .ended => true
  | .suspended, .ended => true
  | _, _ => false

/-- The states after any number of accepted moves. -/
def after (s : State) (moves : List State) : State := moves.foldl (fun s to_ => if canMove s to_ then to_ else s) s

/-- `Agreement.Usable`. -/
def usable (s : State) (from_ until_ now : Nat) : Bool := s == .active && decide (from_ ≤ now) && decide (now ≤ until_)

/-- An agreement that stopped never lets a new voucher or redemption through again. -/
@[rule "BR-AGREE-002"]
theorem a_stopped_agreement_never_works_again (s : State) (stopped : s = .suspended ∨ s = .ended ∨ s = .declined)
    (moves : List State) (from_ until_ now : Nat) : usable (after s moves) from_ until_ now = false := by
  have inactive : after s moves = .suspended ∨ after s moves = .ended ∨ after s moves = .declined := by
    induction moves generalizing s with
    | nil => exact stopped
    | cons to_ rest ih =>
      apply ih
      rcases stopped with h | h | h <;> subst h <;> cases to_ <;> simp [canMove]
  rcases inactive with h | h | h <;> simp [usable, h]

/-- Only the acceptance of the station makes a proposal work. -/
@[rule "BR-AGREE-002"]
theorem only_a_proposal_becomes_active (s : State) (h : canMove s .active = true) : s = .proposed := by
  cases s <;> simp_all [canMove]

/-! ### The voucher. A product here is a product with its unit: 3 is the diesel of 1 in cubic metres. -/

inductive Status | issued | redeemed | cancelled | locked
  deriving DecidableEq, Repr

namespace Status
def all : List Status := [.issued, .redeemed, .cancelled, .locked]
def code : Status → String
  | issued => "ISSUED" | redeemed => "REDEEMED" | cancelled => "CANCELLED" | locked => "LOCKED"
end Status

structure Voucher where
  status : Status := .issued
  product : Nat := 1
  maxQuantity : Nat
  maxTotal : Nat
  validUntil : Nat
  attempts : Nat := 0
  deriving DecidableEq, Repr

inductive Answer | ok | locked | expired | refused | product | quantity | total
  deriving DecidableEq, Repr

namespace Answer
def code : Answer → String
  | ok => "" | locked => "AUTHORIZATION_LOCKED" | expired => "AUTHORIZATION_EXPIRED"
  | refused => "AUTHORIZATION_TRANSITION_REFUSED" | product => "AUTHORIZATION_PRODUCT_MISMATCH"
  | quantity => "AUTHORIZATION_QUANTITY_EXCEEDED" | total => "AUTHORIZATION_TOTAL_EXCEEDED"
end Answer

/-- `Voucher.Consume`. -/
def consume (v : Voucher) (product quantity total now : Nat) : Answer :=
  match v.status with
  | .locked => .locked
  | .cancelled | .redeemed => .refused
  | .issued =>
    if v.validUntil < now then .expired
    else if product ≠ v.product then .product
    else if quantity < 1 ∨ v.maxQuantity < quantity then .quantity
    else if total < 1 ∨ v.maxTotal < total then .total
    else .ok

/-- A refused confirmation counts, and the fifth closes the voucher. It is SQL, `recordFailedAttempt`: the cases do
not compare it, and here it only shows that nothing else opens or pays a voucher. -/
def attempt (v : Voucher) : Option Voucher :=
  if v.status ≠ .issued then none
  else if 5 ≤ v.attempts + 1 then some { v with status := .locked, attempts := v.attempts + 1 }
  else some { v with attempts := v.attempts + 1 }

/-- The company cancels, `CancelAuthorization`. It is SQL too. -/
def cancel (v : Voucher) : Option Voucher := if v.status ≠ .issued then none else some { v with status := .cancelled }

/-- What may reach one voucher, in any order and any number of times. -/
inductive Event | redeem (product quantity total now : Nat) | refusedAttempt | cancel
  deriving Repr

/-- The voucher and the amounts that it paid. An accepted redemption is stored as REDEEMED. -/
def step (s : Voucher × List Nat) : Event → Voucher × List Nat
  | .redeem p q t now => if consume s.1 p q t now = .ok then ({ s.1 with status := .redeemed }, t :: s.2) else s
  | .refusedAttempt => ((attempt s.1).getD s.1, s.2)
  | .cancel => ((AccessAgreement.cancel s.1).getD s.1, s.2)

def run (events : List Event) (s : Voucher × List Nat) : Voucher × List Nat := events.foldl step s

theorem final_stays (events : List Event) (s : Voucher × List Nat) (h : s.1.status ≠ .issued) : run events s = s := by
  induction events with
  | nil => rfl
  | cons e rest ih =>
    have same : step s e = s := by
      cases e with
      | redeem p q t now =>
        have : consume s.1 p q t now ≠ .ok := by
          unfold consume; cases k : s.1.status <;> simp_all
        simp [step, this]
      | refusedAttempt => simp [step, attempt, h]
      | cancel => simp [step, AccessAgreement.cancel, h]
    simp only [run, List.foldl_cons, same] at ih ⊢; exact ih

/-- A voucher that was used, cancelled or locked stays so, whatever arrives later. -/
@[rule "BR-AGREE-002"]
theorem a_finished_voucher_never_changes (events : List Event) (v : Voucher) (paid : List Nat)
    (h : v.status ≠ .issued) : run events (v, paid) = (v, paid) := final_stays events (v, paid) h

/-- However many times the station confirms, the voucher pays once and never more than its limit. -/
@[rule "BR-AGREE-002"]
theorem a_voucher_pays_once_and_within_its_limit (events : List Event) (v : Voucher) :
    (run events (v, [])).2.length ≤ 1 ∧ ∀ paid ∈ (run events (v, [])).2, 1 ≤ paid ∧ paid ≤ v.maxTotal := by
  induction events generalizing v with
  | nil => simp [run]
  | cons e rest ih =>
    cases e with
    | redeem p q t now =>
      by_cases ok : consume v p q t now = .ok
      · have limits : 1 ≤ t ∧ t ≤ v.maxTotal := by
          unfold consume at ok
          cases k : v.status <;> simp only [k, reduceCtorEq] at ok
          repeat (split at ok; · simp at ok)
          omega
        have done : run rest ({ v with status := .redeemed }, [t]) = ({ v with status := .redeemed }, [t]) :=
          final_stays rest _ (by simp)
        have first : run (.redeem p q t now :: rest) (v, []) = ({ v with status := .redeemed }, [t]) := by
          simp only [run, List.foldl_cons, step, ok, ↓reduceIte] at done ⊢; exact done
        rw [first]; simpa using limits
      · have same : run (.redeem p q t now :: rest) (v, []) = run rest (v, []) := by
          simp [run, step, ok]
        rw [same]; exact ih v
    | refusedAttempt =>
      have keeps : ((attempt v).getD v).maxTotal = v.maxTotal := by
        unfold attempt; split
        · rfl
        · split <;> rfl
      have := ih ((attempt v).getD v)
      rw [keeps] at this; exact this
    | cancel =>
      have keeps : ((AccessAgreement.cancel v).getD v).maxTotal = v.maxTotal := by
        unfold AccessAgreement.cancel; split <;> rfl
      have := ih ((AccessAgreement.cancel v).getD v)
      rw [keeps] at this; exact this

/-- Nothing is paid after the last moment of the voucher. -/
@[rule "BR-AGREE-002"]
theorem an_expired_voucher_pays_nothing (v : Voucher) (p q t now : Nat) (late : v.validUntil < now) :
    consume v p q t now ≠ .ok := by
  unfold consume; cases v.status <;> simp [late]

/-! ### Cases -/

def moveCases : Array Json := (State.all.flatMap fun a => State.all.filterMap fun b =>
  if b = .proposed then none else some (vector (Json.mkObj [("from", a.code), ("to", b.code)]) (canMove a b))).toArray

def usableCases : Array Json := (State.all.flatMap fun s => [99, 100, 101, 199, 200, 201].map fun now =>
  vector (Json.mkObj [("state", s.code), ("from", 100), ("until", 200), ("now", (now : Nat))])
    (toJson (usable s 100 200 now))).toArray

def Voucher.json (v : Voucher) : Json := Json.mkObj [("status", v.status.code), ("product", v.product),
  ("maxQuantity", v.maxQuantity), ("maxTotal", v.maxTotal), ("validUntil", v.validUntil), ("attempts", v.attempts)]

def consumeCases : Array Json := Id.run do
  let mut out := #[]
  for status in Status.all do
    let v : Voucher := { status, maxQuantity := 50, maxTotal := 300, validUntil := 200 }
    for now in [199, 200, 201] do
      for (product, quantity, total) in [(1, 50, 300), (2, 50, 300), (3, 50, 300), (1, 0, 300), (1, 1, 1), (1, 51, 300),
          (1, 50, 0), (1, 50, 301), (2, 51, 301), (1, 51, 301)] do
        out := out.push (vector (Json.mkObj [("voucher", v.json), ("product", (product : Nat)),
          ("quantity", (quantity : Nat)), ("total", (total : Nat)), ("now", (now : Nat))])
          (consume v product quantity total now).code)
  return out

def vectors : List Vectors := [
  ⟨"access/agreement-move", ["BR-AGREE-002"], moveCases⟩,
  ⟨"access/agreement-usable", ["BR-AGREE-002"], usableCases⟩,
  ⟨"access/voucher-consume", ["BR-AGREE-002"], consumeCases⟩]

end Abastevo.AccessAgreement

import Abastevo.Rules.AccessAgreement

/-! An agreement with a station and the voucher that pays one fueling (`docs/enterprise/contract.md`, B-BR-EMP-598 and
599). The states, the voucher and its events are the ones of `AccessAgreement`; here are the proposal, the amount and
the whole life of a voucher. Times are seconds, prices thousandths of a real, amounts centavos. -/

namespace Abastevo.Emp5Agreement

open Lean
open AccessAgreement (Voucher Status Answer Event consume attempt run step final_stays)

/-! ### The proposal and its private prices (B-BR-EMP-598) -/

structure Term where
  /-- A product with its unit; 0 is none that the product knows. -/
  product : Nat
  price : Int
  deriving DecidableEq, Repr

/-- `Term.Validate` and `Propose`: `none` when the proposal opens. -/
def refusal (from_ until_ : Nat) (terms : List Term) : Option String :=
  if until_ ≤ from_ then some "WINDOW" else if terms = [] then some "TERMS" else scan terms []
where
  scan : List Term → List Nat → Option String
    | [], _ => none
    | t :: rest, seen =>
      if t.product = 0 then some "PRODUCT" else if t.price < 1 ∨ 1000000 < t.price then some "PRICE"
      else if t.product ∈ seen then some "DUPLICATE" else scan rest (t.product :: seen)

/-- The price of a product: the one of its term. -/
def priceOf (terms : List Term) (product : Nat) : Option Int := (terms.find? (·.product = product)).map (·.price)

/-- An agreement that opens has a window with an end, at least one price, only prices inside the limits, and one price
for each product: which price a fueling pays never depends on the order of the terms. -/
@[rule "B-BR-EMP-598"]
theorem an_open_agreement_has_one_price_for_each_product (from_ until_ : Nat) (terms : List Term)
    (h : refusal from_ until_ terms = none) : from_ < until_ ∧ terms ≠ [] ∧
      (∀ t ∈ terms, t.product ≠ 0 ∧ 1 ≤ t.price ∧ t.price ≤ 1000000 ∧ priceOf terms t.product = some t.price) := by
  have all : ∀ (l : List Term) (seen : List Nat), refusal.scan l seen = none →
      (∀ t ∈ l, t.product ≠ 0 ∧ 1 ≤ t.price ∧ t.price ≤ 1000000 ∧ t.product ∉ seen ∧
        priceOf l t.product = some t.price) := by
    intro l
    induction l with
    | nil => simp
    | cons a rest ih =>
      intro seen h t m
      unfold refusal.scan at h
      split at h
      · simp at h
      · split at h
        · simp at h
        · split at h
          · simp at h
          · rename_i p q r
            rcases List.mem_cons.mp m with rfl | m
            · exact ⟨p, by omega, by omega, r, by simp [priceOf]⟩
            · obtain ⟨x, y, z, w, v⟩ := ih (a.product :: seen) h t m
              simp only [List.mem_cons, not_or] at w
              refine ⟨x, y, z, w.2, ?_⟩
              have : a.product ≠ t.product := fun e => w.1 e.symm
              simpa [priceOf, List.find?_cons, this] using v
  unfold refusal at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i a b
      exact ⟨by omega, b, fun t m => by obtain ⟨x, y, z, _, v⟩ := all terms [] h t m; exact ⟨x, y, z, v⟩⟩

/-! ### The amount -/

/-- `TotalCentavos`. -/
def amount (quantity price : Nat) : Nat := (quantity * price + 5000) / 10000

/-- The amount is the litres at the agreed price, to the nearest centavo, and more litres never cost less. -/
@[rule "B-BR-EMP-598"]
theorem the_amount_is_the_agreed_price (quantity more price : Nat) :
    2 * (amount quantity price * 10000) ≤ 2 * (quantity * price) + 10000 ∧
      2 * (quantity * price) < 2 * (amount quantity price * 10000) + 10000 + 1 ∧
      amount quantity price ≤ amount (quantity + more) price := by
  have : quantity * price ≤ (quantity + more) * price := Nat.mul_le_mul_right _ (by omega)
  unfold amount
  omega

/-! ### A voucher from its issue to its end -/

/-- `Issue`: only a voucher with limits and a future end opens, without attempts. -/
def issue (product maxQuantity maxTotal validUntil now : Nat) : Option Voucher :=
  if product = 0 ∨ maxQuantity < 1 ∨ maxTotal < 1 ∨ validUntil ≤ now then none
  else some { product, maxQuantity, maxTotal, validUntil }

def refusals (events : List Event) : Nat :=
  (events.filter fun e => match e with | .refusedAttempt => true | _ => false).length

/-- A voucher that is still open had fewer than five invalid attempts, all of them counted: the fifth closes it, so a
station that guesses never gets a sixth try, whatever comes between the attempts. -/
@[rule "B-BR-EMP-598" "B-BR-EMP-599"]
theorem the_fifth_invalid_attempt_closes_the_voucher (events : List Event) (v : Voucher) (new : v.attempts = 0)
    (still : (run events (v, [])).1.status = .issued) :
    refusals events ≤ 4 ∧ (run events (v, [])).1.attempts = refusals events := by
  have all : ∀ (events : List Event) (s : Voucher × List Nat), s.1.attempts ≤ 4 → (run events s).1.status = .issued →
      s.1.attempts + refusals events ≤ 4 ∧ (run events s).1.attempts = s.1.attempts + refusals events := by
    intro events
    induction events with
    | nil => intro s low _; exact ⟨by simpa [refusals] using low, by simp [run, refusals]⟩
    | cons e rest ih =>
      intro s low h
      have open_ : s.1.status = .issued := by
        by_cases o : s.1.status = .issued
        · exact o
        · rw [final_stays _ s o] at h; exact h
      have next : (step s e).1.status = .issued := by
        by_cases o : (step s e).1.status = .issued
        · exact o
        · have : run (e :: rest) s = run rest (step s e) := rfl
          rw [this, final_stays _ _ o] at h; exact h
      have more : run (e :: rest) s = run rest (step s e) := rfl
      rw [more] at h ⊢
      cases e with
      | redeem p q t now =>
        have same : step s (.redeem p q t now) = s := by
          unfold step at next ⊢; simp only at next ⊢; split
          · rename_i ok; simp [ok] at next
          · rfl
        rw [same] at h ⊢
        simpa [refusals] using ih s low h
      | cancel =>
        have : (step s .cancel).1.status = .cancelled := by simp [step, AccessAgreement.cancel, open_]
        rw [this] at next; simp at next
      | refusedAttempt =>
        by_cases fifth : 5 ≤ s.1.attempts + 1
        · have : (step s .refusedAttempt).1.status = .locked := by simp [step, attempt, open_, fifth]
          rw [this] at next; simp at next
        · have eq : (step s .refusedAttempt) = ({ s.1 with attempts := s.1.attempts + 1 }, s.2) := by
            simp [step, attempt, open_, fifth]
          rw [eq] at h ⊢
          have := ih ({ s.1 with attempts := s.1.attempts + 1 }, s.2) (by simp only; omega) h
          simp only at this
          simp only [refusals, List.filter_cons, ite_true, List.length_cons] at this ⊢
          omega
  simpa [new] using all events (v, []) (by simp [new]) still

/-- A cancellation and a confirmation of one voucher have one winner: money was paid exactly when the voucher ended as
redeemed, so what was cancelled, locked or is still open paid nothing. -/
@[rule "B-BR-EMP-599"]
theorem a_voucher_is_paid_exactly_when_it_was_redeemed (events : List Event) (v : Voucher)
    (isOpen : v.status = .issued) :
    (run events (v, [])).2 ≠ [] ↔ (run events (v, [])).1.status = .redeemed := by
  have all : ∀ (events : List Event) (s : Voucher × List Nat), (s.2 ≠ [] ↔ s.1.status = .redeemed) →
      ((run events s).2 ≠ [] ↔ (run events s).1.status = .redeemed) := by
    intro events
    induction events with
    | nil => intro s h; exact h
    | cons e rest ih =>
      intro s h
      refine ih (step s e) ?_
      cases e with
      | redeem p q t now => simp only [step]; split <;> simp_all
      | refusedAttempt =>
        by_cases o : s.1.status = .issued
        · have none_ : s.2 = [] := by simpa [o] using h
          by_cases fifth : 5 ≤ s.1.attempts + 1
          · simp [step, attempt, o, fifth, none_]
          · simp [step, attempt, o, fifth, none_]
        · simpa [step, attempt, o] using h
      | cancel =>
        by_cases o : s.1.status = .issued
        · have none_ : s.2 = [] := by simpa [o] using h
          simp [step, AccessAgreement.cancel, o, none_]
        · simpa [step, AccessAgreement.cancel, o] using h
  exact all events (v, []) (by simp [isOpen])

/-! ### Cases for the code -/

def proposalCases : Array Json := Id.run do
  let mut out := #[]
  for terms in ([[], [⟨1, 5000⟩], [⟨1, 0⟩], [⟨1, 1⟩], [⟨1, 1000000⟩], [⟨1, 1000001⟩], [⟨0, 5000⟩],
      [⟨1, 5000⟩, ⟨2, 4000⟩],
      [⟨1, 5000⟩, ⟨1, 5000⟩], [⟨1, 5000⟩, ⟨2, 0⟩, ⟨1, 5000⟩], [⟨2, 1⟩, ⟨3, 2⟩, ⟨1, 3⟩,
          ⟨3, 2⟩], [⟨1, -1⟩]] : List (List Term)) do
    for (from_, until_) in ([(100, 200), (100, 100), (100, 101), (200, 100)] : List (Nat × Nat)) do
      out := out.push (vector (Json.mkObj [("from", from_), ("until", until_),
        ("terms", Json.arr (terms.map fun t => Json.mkObj [("product", t.product),
            ("price", toJson t.price)]).toArray)])
        ((refusal from_ until_ terms).getD ""))
  return out

def Voucher.json (v : Voucher) : Json := Json.mkObj [("status", v.status.code), ("product", v.product),
  ("maxQuantity", v.maxQuantity), ("maxTotal", v.maxTotal), ("validUntil", v.validUntil), ("attempts", v.attempts)]

/-- A redemption in the cases names the litres and the price; the amount is the one of `amount`. -/
structure Redemption where
  product : Nat
  quantity : Nat
  price : Nat
  now : Nat

inductive Act | redeem (r : Redemption) | refused | cancel

def Act.event : Act → Event
  | .redeem r => .redeem r.product r.quantity (amount r.quantity r.price) r.now
  | .refused => .refusedAttempt
  | .cancel => .cancel

def Act.json : Act → Json
  | .redeem r => Json.mkObj [("kind", "REDEEM"), ("product", r.product), ("quantity", r.quantity), ("price", r.price),
      ("now", r.now)]
  | .refused => Json.mkObj [("kind", "REFUSED")]
  | .cancel => Json.mkObj [("kind", "CANCEL")]

def lifeCases : Array Json := Id.run do
  let mut out := #[]
  let good : Redemption := ⟨1, 40000, 5990, 100⟩
  let acts : List Act := [.redeem good, .refused, .cancel, .redeem { good with quantity := 50001 }]
  let mut lives : List (List Act) := [[]]
  for a in acts do
    lives := lives ++ [[a]]
    for b in acts do
      lives := lives ++ [[a, b]]
      for c in acts do lives := lives ++ [[a, b, c]]
  let four : List Act := List.replicate 4 .refused
  lives := lives ++ [four, four ++ [.redeem good], four ++ [.refused], four ++ [.refused, .redeem good],
    four ++ [.refused, .cancel], four ++ [.refused, .refused], four ++ [.cancel,
        .refused], .redeem good :: four ++ [.refused],
    [.refused, .refused, .redeem good, .refused, .refused, .refused, .redeem good]]
  -- Each limit of a voucher of 50 litres and R$ 250, valid until the second 200. The third and the fourth line pay one
  -- centavo too much, the fourth only because half a centavo counts as a whole one.
  for (p, q, r, n) in ([(1, 50000, 5000, 200), (1, 50000, 5000, 201), (1, 50000, 5001, 200), (1, 50001, 1, 200),
      (1, 10000, 25000, 200), (1, 10000, 25001, 200), (1, 5000, 50001, 200),
      (1, 0, 5000, 200),
      (1, 1, 4999, 200), (1, 1, 5000, 200), (2, 50000, 5000, 200), (3, 50000, 5000, 200), (1, 33333, 5555, 1)] :
      List (Nat × Nat × Nat × Nat)) do
    lives := lives ++ [[.redeem ⟨p, q, r, n⟩, .redeem ⟨p, q, r, n⟩]]
  for life in lives do
    match issue 1 50000 25000 200 100 with
    | none => pure ()
    | some v =>
      let (last, paid) := run (life.map Act.event) (v, [])
      out := out.push (vector (Json.mkObj [("voucher", Voucher.json v), ("acts", Json.arr (life.map Act.json).toArray)])
        (Json.mkObj [("voucher", Voucher.json last), ("paid", toJson paid)]))
  return out

def issueCases : Array Json := Id.run do
  let mut out := #[]
  for product in ([0, 1, 2] : List Nat) do
    for (q, t) in ([(1, 1), (0, 1), (1, 0), (50000, 25000)] : List (Nat × Nat)) do
      for (until_, now) in ([(100, 100), (101, 100), (99, 100)] : List (Nat × Nat)) do
        let answer := match issue product q t until_ now with | none => Json.null | some v => Voucher.json v
        out := out.push (vector (Json.mkObj [("product", product), ("maxQuantity", q), ("maxTotal", t),
            ("until", until_),
          ("now", now)]) answer)
  return out

def vectors : List Vectors :=
  [⟨"emp5/agreement-proposal", ["B-BR-EMP-598"], proposalCases⟩, ⟨"emp5/voucher-issue", ["B-BR-EMP-598"], issueCases⟩,
    ⟨"emp5/voucher-life", ["B-BR-EMP-598", "B-BR-EMP-599"], lifeCases⟩]

end Abastevo.Emp5Agreement

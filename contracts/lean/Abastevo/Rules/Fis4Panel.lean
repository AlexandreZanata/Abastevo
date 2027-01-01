import Abastevo.Kernel.Contract

/-!
What the Fiscal panel of a company may send: a corrected purchase, the other
model of a draft, a new unit, a part of a bank transaction and a checkout.
The text of the fields and the server are outside this model.
-/

namespace Abastevo.Fis4Panel

open Lean

/-! ## A corrected purchase -/

/-- Thousandths of the item and centavos. -/
structure Amount where
  quantity : Nat
  value : Nat
  deriving DecidableEq

structure Correction where
  quantity : Int
  value : Int
  revision : Nat
  seen : Amount

/-- `now` is the state in force, `target` what the person typed. A purchase that was undone or returned is not
`offered`. -/
def correct (offered : Bool) (now target : Amount) (stock revision : Nat) : Except String Correction :=
  let quantity := (target.quantity : Int) - now.quantity
  let value := (target.value : Int) - now.value
  if offered = false ∨ now.quantity = 0 ∨ ¬(target.quantity = 0 ↔ target.value = 0) ∨ (quantity = 0 ∧ value = 0) then
    .error "invalid"
  else if (stock : Int) + quantity < 0 then .error "STOCK_INSUFFICIENT"
  else .ok ⟨quantity, value, revision, now⟩

theorem correct_ok {offered : Bool} {now target : Amount} {stock revision : Nat} {c : Correction}
    (h : correct offered now target stock revision = .ok c) :
    offered = true ∧ now.quantity ≠ 0 ∧ (target.quantity = 0 ↔ target.value = 0) ∧
      ¬((target.quantity : Int) - now.quantity = 0 ∧ (target.value : Int) - now.value = 0) ∧
      0 ≤ (stock : Int) + c.quantity ∧
      c = ⟨(target.quantity : Int) - now.quantity, (target.value : Int) - now.value, revision, now⟩ := by
  simp only [correct] at h
  split at h
  · contradiction
  · next refused =>
    split at h
    · contradiction
    · next low =>
      injection h with h
      subst h
      simp only [not_or, Bool.not_eq_false, Decidable.not_not] at refused
      exact ⟨refused.1, refused.2.1, refused.2.2.1, refused.2.2.2, by simpa using low, rfl⟩

@[rule "B-BR-FIS-132"]
theorem the_sent_differences_lead_exactly_to_the_typed_state {offered : Bool} {now target : Amount}
    {stock revision : Nat} {c : Correction} (h : correct offered now target stock revision = .ok c) :
    (now.quantity : Int) + c.quantity = target.quantity ∧ (now.value : Int) + c.value = target.value := by
  obtain ⟨-, -, -, -, -, rfl⟩ := correct_ok h
  constructor <;> simp only <;> omega

@[rule "B-BR-FIS-132"]
theorem a_correction_carries_the_revision_and_the_state_that_were_reviewed {offered : Bool} {now target : Amount}
    {stock revision : Nat} {c : Correction} (h : correct offered now target stock revision = .ok c) :
    c.revision = revision ∧ c.seen = now := by
  obtain ⟨-, -, -, -, -, rfl⟩ := correct_ok h
  exact ⟨rfl, rfl⟩

@[rule "B-BR-FIS-132"]
theorem only_a_purchase_with_units_and_a_real_change_is_corrected {offered : Bool} {now target : Amount}
    {stock revision : Nat} {c : Correction} (h : correct offered now target stock revision = .ok c) :
    offered = true ∧ 0 < now.quantity ∧ target ≠ now ∧ 0 ≤ (stock : Int) + c.quantity := by
  obtain ⟨open', units, -, change, enough, -⟩ := correct_ok h
  refine ⟨open', by omega, ?_, enough⟩
  rintro rfl
  exact change ⟨by omega, by omega⟩

/-! ## The other model of a draft -/

def models : List String := ["55", "65", "NFSE"]

def otherModel : String → Option String
  | "55" => some "65"
  | "65" => some "55"
  | _ => none

@[rule "B-BR-FIS-134"]
theorem only_the_two_goods_models_change_into_each_other :
    otherModel "55" = some "65" ∧ otherModel "65" = some "55" ∧ otherModel "NFSE" = none := by decide

@[rule "B-BR-FIS-134"]
theorem changing_twice_gives_the_first_model_back {a b : String} (h : otherModel a = some b) :
    otherModel b = some a ∧ a ≠ b := by
  unfold otherModel at h
  split at h <;> first | contradiction | (injection h with h; subst h; exact ⟨rfl, by decide⟩)

/-! ## What an entry may say about its item -/

inductive Kind | purchase | sale | withdrawal | count | opening | transfer | direct
  deriving DecidableEq

def Kind.name : Kind → String
  | .purchase => "PURCHASE" | .sale => "SALE" | .withdrawal => "WITHDRAWAL" | .count => "COUNT"
  | .opening => "OPENING" | .transfer => "TRANSFER" | .direct => "EXPENSE"

/-- The last balance of an item that the person saw. -/
structure Item where
  unit : String
  quantity : Nat
  value : Nat
  revision : Nat

/-- A purchase or an opening may start again in another unit, only from nothing. -/
def unitOpen (i : Item) (k : Kind) : Bool :=
  (k == .purchase || k == .opening) && i.quantity == 0 && i.value == 0

/-- The revision that the command carries, if any. An amount of zero is refused before this decision. -/
def entry (k : Kind) (seen : Option Item) (unit : String) (quantity : Nat) (amount : Bool) (first : Bool) :
    Except String (Option Nat) :=
  if first = true ∧ k ≠ .count then .error "invalid" else
  match k, seen with
  | .direct, _ => if amount then .ok none else .error "invalid"
  | .transfer, none => .error "invalid"
  | .transfer, some i =>
    if i.unit ≠ unit ∨ quantity = 0 ∨ amount = true then .error "invalid"
    else if i.quantity < quantity then .error "STOCK_INSUFFICIENT" else .ok (some i.revision)
  | .count, none => if first = false ∨ (0 < quantity) ≠ (amount = true) then .error "invalid" else .ok (some 0)
  | .count, some i =>
    if i.unit ≠ unit ∨ first = true ∨ (i.quantity < quantity) ≠ (amount = true) then .error "invalid"
    else .ok (some i.revision)
  | k, none => if quantity = 0 ∨ (k = .withdrawal) = (amount = true) then .error "invalid" else .ok none
  | k, some i =>
    if (i.unit ≠ unit ∨ k = .opening) ∧ unitOpen i k = false then .error "invalid"
    else if quantity = 0 ∨ (k = .withdrawal) = (amount = true) then .error "invalid" else .ok none

@[rule "B-BR-FIS-136"]
theorem another_unit_needs_a_purchase_or_opening_of_an_empty_item {k : Kind} {i : Item} {unit : String}
    {quantity : Nat} {amount first : Bool} {sent : Option Nat} (direct : k ≠ .direct)
    (other : i.unit ≠ unit) (h : entry k (some i) unit quantity amount first = .ok sent) :
    (k = .purchase ∨ k = .opening) ∧ i.quantity = 0 ∧ i.value = 0 := by
  cases k <;> simp [entry, unitOpen, other] at h direct ⊢ <;> grind

@[rule "B-BR-FIS-136"]
theorem a_count_or_a_balance_locks_the_unit {i : Item} {k : Kind} (h : k = .count ∨ 0 < i.quantity ∨ 0 < i.value) :
    unitOpen i k = false := by
  rcases h with rfl | h | h
  · simp [unitOpen]
  · simp [unitOpen, Nat.ne_of_gt h]
  · simp [unitOpen, Nat.ne_of_gt h]

/-- A count carries exactly the revision that was seen, and zero only when the person declares the first count. -/
@[rule "B-BR-FIS-WEB-007"]
theorem a_count_carries_the_revision_seen_or_zero_for_a_declared_first_count {seen : Option Item} {unit : String}
    {quantity : Nat} {amount first : Bool} {sent : Option Nat}
    (h : entry .count seen unit quantity amount first = .ok sent) :
    (∃ i, seen = some i ∧ first = false ∧ sent = some i.revision) ∨ (seen = none ∧ first = true ∧ sent = some 0) := by
  cases seen <;> simp [entry] at h ⊢ <;> grind

/-- In the form of an entry only a count and a transfer (B-BR-FIS-205) carry it. A purchase correction and a return by
quantity have their own forms, which carry it too. -/
@[rule "B-BR-FIS-WEB-007"]
theorem only_a_count_and_a_transfer_carry_a_revision {k : Kind} {seen : Option Item} {unit : String}
    {quantity revision : Nat} {amount first : Bool}
    (h : entry k seen unit quantity amount first = .ok (some revision)) : k = .count ∨ k = .transfer := by
  cases k <;> cases seen <;> simp [entry] at h ⊢ <;> grind

/-! ## A part of a bank transaction -/

/-- The amount of the part and, when the person gave a larger one, the total of the transaction. -/
def pay (balance amount : Nat) (whole : Option Nat) : Option (Nat × Option Nat) :=
  let total := whole.getD amount
  if amount = 0 ∨ balance < amount ∨ total < amount then none
  else some (amount, if amount < total then some total else none)

/-- The statement shows whole transactions. -/
def matchesStatement (part whole statement : Nat) : Bool := part ≤ whole && 0 < statement && statement == whole

@[rule "B-BR-FIS-140"]
theorem the_total_goes_only_when_the_transaction_paid_more_than_this_part {balance amount : Nat} {whole : Option Nat}
    {sent : Nat × Option Nat} (h : pay balance amount whole = some sent) :
    sent.1 = amount ∧ amount ≤ balance ∧ (sent.2 = none ↔ whole.getD amount = amount) ∧
      ∀ total, sent.2 = some total → whole = some total ∧ amount < total := by
  simp only [pay] at h
  split at h
  · contradiction
  · injection h with h
    subst h
    cases whole <;> simp <;> grind

@[rule "B-BR-FIS-140"]
theorem the_statement_is_compared_with_the_total_and_not_with_the_part {part whole statement : Nat}
    (h : matchesStatement part whole statement = true) (divided : part ≠ whole) :
    statement = whole ∧ statement ≠ part := by
  simp [matchesStatement] at h
  omega

/-! ## Checkout -/

inductive Billing | disabled | unpaid | active | grace | review | ended
  deriving DecidableEq

def Billing.name : Billing → String
  | .disabled => "DISABLED" | .unpaid => "UNPAID" | .active => "ACTIVE" | .grace => "GRACE" | .review => "REVIEW"
  | .ended => "ENDED"

structure Answer where
  state : Billing
  sales : Bool
  canWrite : Bool
  /-- The answer names a plan and an earlier operation. -/
  plan : Bool
  pending : Bool

structure Offer where
  checkout : Bool
  resume : Bool

def Billing.closed (s : Billing) : Bool := s == .unpaid || s == .ended

/-- `payer` is a person with `subs.plan.manage` in the whole company. -/
def offer (payer : Bool) (a : Answer) : Option Offer :=
  if a.pending && !(a.plan && !a.sales && !a.canWrite && a.state.closed) then none
  else some ⟨payer && a.sales && a.state.closed, payer && a.pending⟩

@[rule "B-BR-FIS-WEB-004"]
theorem a_checkout_needs_the_payer_open_sales_and_no_running_subscription (payer : Bool) (a : Answer) (o : Offer)
    (h : offer payer a = some o) (c : o.checkout = true) :
    payer = true ∧ a.sales = true ∧ (a.state = .unpaid ∨ a.state = .ended) := by
  rcases a with ⟨state, sales, canWrite, plan, pending⟩
  rcases o with ⟨checkout, resume⟩
  cases c
  revert h
  cases payer <;> cases sales <;> cases state <;> simp [offer, Billing.closed]

@[rule "B-BR-FIS-WEB-004"]
theorem a_pending_reservation_is_resumed_and_never_bought_again (payer : Bool) (a : Answer) (o : Offer)
    (h : offer payer a = some o) (r : a.pending = true) :
    o.checkout = false ∧ a.plan = true ∧ (o.resume = true ↔ payer = true) := by
  rcases a with ⟨state, sales, canWrite, plan, pending⟩
  rcases o with ⟨checkout, resume⟩
  cases r
  revert h
  cases payer <;> cases sales <;> cases canWrite <;> cases plan <;> cases state <;>
    cases checkout <;> cases resume <;> simp [offer, Billing.closed]

/-! ## Cases -/

def correctionCases : Array Json := Id.run do
  let mut out := #[]
  let states : List (Nat × Nat) := [(0, 0), (1, 1), (1000, 0), (100000, 10000), (80000, 9000), (120000, 10000)]
  let targets : List (Nat × Nat) :=
    [(0, 0), (1, 0), (0, 1), (1, 1), (1000, 0), (100000, 10000), (100000, 9999), (99999, 10000), (120000, 12345)]
  for offered in [true, false] do
    for (q, v) in states do
      for (tq, tv) in targets do
        for stock in ([0, 1, 99999, 100000] : List Nat) do
          if offered || stock == 100000 then
            let answer := match correct offered ⟨q, v⟩ ⟨tq, tv⟩ stock 7 with
              | .error e => Json.str e
              | .ok c => toJson [c.quantity, c.value, (c.revision : Int), (c.seen.quantity : Int), (c.seen.value : Int)]
            out := out.push <| vector (Json.mkObj [("offered", offered), ("now", toJson [q, v]),
              ("target", toJson [tq, tv]), ("stock", stock), ("revision", (7 : Nat))]) answer
  return out

def modelCases : Array Json :=
  (models.map fun (m : String) => vector (Json.mkObj [("model", m)]) (toJson (otherModel m))).toArray

def itemJson : Option Item → Json
  | none => .null
  | some i => Json.mkObj [("unit", i.unit), ("quantity", i.quantity), ("value", i.value), ("revision", i.revision)]

def entryCases : Array Json := Id.run do
  let mut out := #[]
  let seen : List (Option Item) :=
    [none, some ⟨"L", 0, 0, 5⟩, some ⟨"L", 2000, 900, 9⟩, some ⟨"L", 1, 0, 1⟩]
  for k in [Kind.purchase, .sale, .withdrawal, .count, .opening, .transfer] do
    for i in seen do
      for unit in ["L", "UN"] do
        for quantity in ([0, 1, 2000, 2001] : List Nat) do
          for amount in [true, false] do
            for first in [false, true] do
              if (!first || k == .count) && (unit == "L" || quantity == 1 || quantity == 2001) then
                let answer := match entry k i unit quantity amount first with
                  | .error e => Json.str e
                  | .ok r => Json.mkObj [("revision", toJson r)]
                out := out.push <| vector (Json.mkObj [("kind", k.name), ("item", itemJson i), ("unit", unit),
                  ("quantity", quantity), ("amount", amount), ("first", first)]) answer
  for amount in [true, false] do
    for first in [true, false] do
      let answer := match entry .direct none "" 0 amount first with
        | .error e => Json.str e
        | .ok r => Json.mkObj [("revision", toJson r)]
      out := out.push <| vector (Json.mkObj [("kind", Kind.direct.name), ("item", .null), ("unit", ""),
        ("quantity", (0 : Nat)), ("amount", amount), ("first", first)]) answer
  return out

def partCases : Array Json := Id.run do
  let mut out := #[]
  for amount in ([0, 1, 4999, 5000, 5001] : List Nat) do
    for whole in ([none, some 0, some 1, some 4999, some 5000, some 5001, some 90000] : List (Option Nat)) do
      let answer := match pay 5000 amount whole with
        | none => Json.str "invalid"
        | some (part, total) => Json.mkObj [("part", part), ("total", toJson total)]
      out := out.push <| vector (Json.mkObj [("balance", (5000 : Nat)), ("amount", amount),
          ("whole", toJson whole)]) answer
  return out

def statementCases : Array Json := Id.run do
  let mut out := #[]
  for (part, whole) in ([(4000, 4000), (4000, 9000), (1, 2)] : List (Nat × Nat)) do
    for statement in ([0, 1, 2, 3999, 4000, 4001, 5000, 9000, 9001] : List Nat) do
      out := out.push <| vector (Json.mkObj [("part", part), ("whole", whole), ("statement", statement)])
        (matchesStatement part whole statement)
  return out

def offerCases : Array Json := Id.run do
  let mut out := #[]
  for state in [Billing.disabled, .unpaid, .active, .grace, .review, .ended] do
    for payer in [true, false] do
      for sales in [true, false] do
        for canWrite in [true, false] do
          for plan in [true, false] do
            for pending in [true, false] do
              let answer := match offer payer ⟨state, sales, canWrite, plan, pending⟩ with
                | none => Json.str "unavailable"
                | some o => Json.mkObj [("checkout", o.checkout), ("resume", o.resume)]
              out := out.push <| vector (Json.mkObj [("state", state.name), ("payer", payer), ("sales", sales),
                ("canWrite", canWrite), ("plan", plan), ("pending", pending)]) answer
  return out

def vectors : List Vectors := [
  ⟨"fis4/purchase-correction", ["B-BR-FIS-132"], correctionCases⟩,
  ⟨"fis4/draft-model", ["B-BR-FIS-134"], modelCases⟩,
  ⟨"fis4/entry-item", ["B-BR-FIS-136", "B-BR-FIS-WEB-007"], entryCases⟩,
  ⟨"fis4/divided-payment", ["B-BR-FIS-140"], partCases⟩,
  ⟨"fis4/divided-statement", ["B-BR-FIS-140"], statementCases⟩,
  ⟨"fis4/checkout-offer", ["B-BR-FIS-WEB-004"], offerCases⟩]

end Abastevo.Fis4Panel

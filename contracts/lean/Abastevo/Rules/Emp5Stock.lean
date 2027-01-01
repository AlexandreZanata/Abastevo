import Abastevo.Rules.CoreFleet

/-! Two internal tanks of one company under every command that changes them (`docs/enterprise/contract.md`,
B-BR-EMP-572 and 573). `CoreFleet` has the purchase and the fill of one tank; here are also the transfer, the correction
and the wrong product. Millilitres and centavos. -/

namespace Abastevo.Emp5Stock

open Lean
open CoreFleet (slice slice_le maxQuantity maxValue)

structure Tank where
  product : Nat := 1
  unit : Nat := 1
  quantity : Int
  value : Nat
  /-- The company lets this tank go below zero until it is measured. -/
  overdraft : Bool := false
  deriving DecidableEq, Repr

inductive Refusal | input | quantity | insufficient | product
  deriving DecidableEq, Repr

/-- `Pool.Receive`. -/
def receive (t : Tank) (product : Nat) (quantity paid : Int) : Except Refusal Tank :=
  if product = 0 ∨ product ≠ t.product then .error .product
  else if quantity ≤ 0 ∨ maxQuantity < quantity ∨ paid < 0 ∨ (maxValue : Int) < paid ∨ t.quantity < 0 then .error .input
  else if maxQuantity < t.quantity + quantity ∨ maxValue < t.value + paid.toNat then .error .input
  else .ok { t with quantity := t.quantity + quantity, value := t.value + paid.toNat }

/-- `Pool.Dispense`: the tank after it and the cost of the vehicle. -/
def dispense (t : Tank) (product : Nat) (quantity : Int) : Except Refusal (Tank × Nat) :=
  if product = 0 ∨ product ≠ t.product then .error .product
  else if quantity ≤ 0 ∨ maxQuantity < quantity then .error .quantity
  else if (t.overdraft = false ∧ t.quantity < quantity) ∨ t.quantity ≤ 0 then .error .insufficient
  else
    let cost := if quantity ≤ t.quantity then slice t.quantity.toNat t.value quantity.toNat else t.value
    .ok ({ t with quantity := t.quantity - quantity, value := t.value - cost }, cost)

/-- `Transfer`: both tanks after it and the value that moved. -/
def transfer (a b : Tank) (product : Nat) (quantity : Int) : Except Refusal (Tank × Tank × Nat) :=
  if a.product ≠ b.product ∨ a.unit ≠ b.unit ∨ product ≠ a.product then .error .product
  else if quantity ≤ 0 ∨ a.quantity ≤ 0 ∨ a.quantity < quantity then .error .insufficient
  else if b.quantity < 0 then .error .input
  else
    let moved := slice a.quantity.toNat a.value quantity.toNat
    if maxQuantity < b.quantity + quantity ∨ maxValue < b.value + moved then .error .input
    else .ok ({ a with quantity := a.quantity - quantity, value := a.value - moved },
      { b with quantity := b.quantity + quantity, value := b.value + moved }, moved)

/-- `Pool.Adjust`: the tank after it and the value that the correction takes out. -/
def adjust (t : Tank) (delta : Int) (reasoned : Bool) : Except Refusal (Tank × Nat) :=
  if delta = 0 ∨ reasoned = false then .error .input
  else if t.overdraft = false ∧ t.quantity + delta < 0 then .error .insufficient
  else
    let lost := if delta < 0 ∧ 0 < t.quantity ∧ 0 < t.value then
      slice t.quantity.toNat t.value (min (-delta) t.quantity).toNat else 0
    .ok ({ t with quantity := t.quantity + delta, value := t.value - lost }, lost)

inductive Command
  | receive (second : Bool) (product : Nat) (quantity paid : Int)
  | dispense (second : Bool) (product : Nat) (quantity : Int)
  | transfer (back : Bool) (product : Nat) (quantity : Int)
  | adjust (second : Bool) (delta : Int) (reasoned : Bool)

/-- The two tanks with what the company paid for the fuel, what its vehicles cost and what corrections wrote off. -/
structure Yard where
  a : Tank
  b : Tank
  paid : Nat := 0
  consumed : Nat := 0
  writtenOff : Nat := 0
  refusals : List Refusal := []
  deriving DecidableEq

def Yard.refuse (y : Yard) (r : Refusal) : Yard := { y with refusals := y.refusals ++ [r] }
def Yard.tank (y : Yard) (second : Bool) : Tank := if second then y.b else y.a
def Yard.put (y : Yard) (second : Bool) (t : Tank) : Yard := if second then { y with b := t } else { y with a := t }

/-- The company sends one command. A refused one changes no tank and no amount. -/
def send (y : Yard) : Command → Yard
  | .receive second product quantity paid =>
    match receive (y.tank second) product quantity paid with
    | .error r => y.refuse r
    | .ok t => { y.put second t with paid := y.paid + paid.toNat }
  | .dispense second product quantity =>
    match dispense (y.tank second) product quantity with
    | .error r => y.refuse r
    | .ok (t, cost) => { y.put second t with consumed := y.consumed + cost }
  | .transfer back product quantity =>
    match transfer (y.tank back) (y.tank !back) product quantity with
    | .error r => y.refuse r
    | .ok (from_, to_, _) => (y.put back from_).put (!back) to_
  | .adjust second delta reasoned =>
    match adjust (y.tank second) delta reasoned with
    | .error r => y.refuse r
    | .ok (t, lost) => { y.put second t with writtenOff := y.writtenOff + lost }

/-! ### What each command does to one tank -/

theorem receive_ok (t u : Tank) (p : Nat) (q paid : Int) (h : receive t p q paid = .ok u) :
    p = t.product ∧ 0 < q ∧ 0 ≤ t.quantity ∧ u =
        { t with quantity := t.quantity + q, value := t.value + paid.toNat } := by
  unfold receive at h
  repeat' split at h
  all_goals simp at h
  subst h
  exact ⟨by omega, by omega, by omega, rfl⟩

theorem dispense_ok (t u : Tank) (p cost : Nat) (q : Int) (h : dispense t p q = .ok (u, cost)) :
    p = t.product ∧ 0 < q ∧ 0 < t.quantity ∧ cost ≤ t.value ∧ (t.overdraft = false → q ≤ t.quantity) ∧
      (t.quantity ≤ q → cost = t.value) ∧
      u = { t with quantity := t.quantity - q, value := t.value - cost } := by
  unfold dispense at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i p' q' enough
        simp only [Except.ok.injEq, Prod.mk.injEq] at h
        obtain ⟨eq, is⟩ := h
        rw [is] at eq
        subst eq
        refine ⟨by omega, by omega, by omega, ?_, ?_, ?_, rfl⟩
        · rw [← is]; split
          · exact slice_le _ _ _
          · exact Nat.le_refl _
        · intro o; simp only [o, true_and, not_or] at enough; omega
        · intro all
          rw [← is]; split
          · have : q = t.quantity := by omega
            subst this; simp [slice]
          · rfl

theorem transfer_ok (a b a' b' : Tank) (p moved : Nat) (q : Int) (h : transfer a b p q = .ok (a', b', moved)) :
    p = a.product ∧ a.product = b.product ∧ a.unit = b.unit ∧ 0 < q ∧ q ≤ a.quantity ∧ 0 ≤ b.quantity ∧
      moved ≤ a.value ∧
      (a.quantity = q → moved = a.value) ∧
      a' = { a with quantity := a.quantity - q, value := a.value - moved } ∧
      b' = { b with quantity := b.quantity + q, value := b.value + moved } := by
  unfold transfer at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  dsimp only at h
  split at h
  · simp at h
  rename_i same enough owes _
  simp only [Except.ok.injEq, Prod.mk.injEq] at h
  obtain ⟨e, f, is⟩ := h
  rw [is] at e f
  refine ⟨by omega, by omega, by omega, by omega, by omega, by omega, ?_, ?_, e.symm, f.symm⟩
  · rw [← is]; exact slice_le _ _ _
  · intro all; rw [← is, all]; simp [slice]

theorem adjust_ok (t u : Tank) (lost : Nat) (d : Int) (r : Bool) (h : adjust t d r = .ok (u, lost)) :
    r = true ∧ d ≠ 0 ∧ lost ≤ t.value ∧ (t.overdraft = false → 0 ≤ t.quantity + d) ∧
      (0 < t.quantity → t.quantity + d ≤ 0 → lost = t.value) ∧
      u = { t with quantity := t.quantity + d, value := t.value - lost } := by
  unfold adjust at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i asked enough
      simp only [Except.ok.injEq, Prod.mk.injEq] at h
      obtain ⟨e, is⟩ := h
      rw [is] at e
      subst e
      refine ⟨by simp_all, by omega, ?_, ?_, ?_, rfl⟩
      · rw [← is]; split
        · exact slice_le _ _ _
        · exact Nat.zero_le _
      · intro o; simp only [o, true_and] at enough; omega
      · intro pos all
        rw [← is]
        by_cases v : 0 < t.value
        · have cond : d < 0 ∧ 0 < t.quantity ∧ 0 < t.value := ⟨by omega, pos, v⟩
          have least : min (-d) t.quantity = t.quantity := by omega
          simp [cond, least, slice]
        · have cond : ¬(d < 0 ∧ 0 < t.quantity ∧ 0 < t.value) := by omega
          simp only [cond, ite_false]; omega

/-- What one command does to the whole yard. -/
theorem send_keeps (y : Yard) (c : Command) :
    (send y c).a.value + (send y c).b.value + (send y c).consumed + (send y c).writtenOff + y.paid =
      y.a.value + y.b.value + y.consumed + y.writtenOff + (send y c).paid := by
  cases c with
  | receive s p q paid =>
    simp only [send]
    cases h : receive (y.tank s) p q paid with
    | error r => simp [Yard.refuse]
    | ok t =>
      obtain ⟨_, _, _, rfl⟩ := receive_ok _ _ _ _ _ h
      cases s <;> simp [Yard.put, Yard.tank] <;> omega
  | dispense s p q =>
    simp only [send]
    cases h : dispense (y.tank s) p q with
    | error r => simp [Yard.refuse]
    | ok out =>
      obtain ⟨t, cost⟩ := out
      obtain ⟨_, _, _, le, _, _, rfl⟩ := dispense_ok _ _ _ _ _ h
      cases s <;> simp [Yard.put, Yard.tank] at le ⊢ <;> omega
  | transfer s p q =>
    simp only [send]
    cases h : transfer (y.tank s) (y.tank !s) p q with
    | error r => simp [Yard.refuse]
    | ok out =>
      obtain ⟨t, u, moved⟩ := out
      obtain ⟨_, _, _, _, _, _, le, _, rfl, rfl⟩ := transfer_ok _ _ _ _ _ _ _ h
      cases s <;> simp [Yard.put, Yard.tank] at le ⊢ <;> omega
  | adjust s d r =>
    simp only [send]
    cases h : adjust (y.tank s) d r with
    | error e => simp [Yard.refuse]
    | ok out =>
      obtain ⟨t, lost⟩ := out
      obtain ⟨_, _, le, _, _, rfl⟩ := adjust_ok _ _ _ _ _ h
      cases s <;> simp [Yard.put, Yard.tank] at le ⊢ <;> omega

/-- After any commands, in any order, every centavo paid for fuel is still in a tank, is the cost of a vehicle, or was
written off by a correction. A transfer moves value and creates none. -/
@[rule "B-BR-EMP-572", rule "B-BR-EMP-573"]
theorem every_centavo_of_the_yard_is_in_one_place (commands : List Command) (y : Yard) :
    let end_ := commands.foldl send y
    end_.a.value + end_.b.value + end_.consumed + end_.writtenOff + y.paid =
      y.a.value + y.b.value + y.consumed + y.writtenOff + end_.paid := by
  induction commands generalizing y with
  | nil => simp
  | cons c rest ih =>
    simp only [List.foldl_cons]
    have one := send_keeps y c
    have more := ih (send y c)
    simp only at more
    omega

/-- Only a fill makes a vehicle cost anything: buying, moving and correcting fuel never touch the fuel cost. -/
@[rule "B-BR-EMP-573"]
theorem only_a_fill_is_a_cost (y : Yard) (c : Command) (h : ∀ s p q, c ≠ .dispense s p q) :
    (send y c).consumed = y.consumed := by
  cases c with
  | dispense s p q => exact absurd rfl (h s p q)
  | receive s p q paid => simp only [send]; split <;> cases s <;> simp [Yard.refuse, Yard.put]
  | transfer s p q => simp only [send]; split <;> cases s <;> simp [Yard.refuse, Yard.put]
  | adjust s d r => simp only [send]; split <;> cases s <;> simp [Yard.refuse, Yard.put]

/-- Only a tank that may be overdrawn is ever below zero, and neither an empty nor an overdrawn one holds a centavo. -/
def Sound (t : Tank) : Prop := (t.overdraft = false → 0 ≤ t.quantity) ∧ (t.quantity ≤ 0 → t.value = 0)

theorem send_sound (y : Yard) (c : Command) (ha : Sound y.a) (hb : Sound y.b) :
    Sound (send y c).a ∧ Sound (send y c).b := by
  have tank : ∀ s, Sound (y.tank s) := by intro s; cases s <;> simpa [Yard.tank]
  have put : ∀ s t, Sound t → Sound (y.put s t).a ∧ Sound (y.put s t).b := by
    intro s t h; cases s <;> simp [Yard.put, ha, hb, h]
  cases c with
  | receive s p q paid =>
    simp only [send]
    cases h : receive (y.tank s) p q paid with
    | error r => exact ⟨ha, hb⟩
    | ok t =>
      obtain ⟨_, pos, _, rfl⟩ := receive_ok _ _ _ _ _ h
      exact put s _ ⟨fun _ => by simp only; omega, by simp only; omega⟩
  | dispense s p q =>
    simp only [send]
    cases h : dispense (y.tank s) p q with
    | error r => exact ⟨ha, hb⟩
    | ok out =>
      obtain ⟨t, cost⟩ := out
      obtain ⟨_, _, _, _, enough, all, rfl⟩ := dispense_ok _ _ _ _ _ h
      exact put s _ ⟨fun o => by have := enough o; simp only; omega,
        by simp only; intro z; have := all (by omega); omega⟩
  | transfer s p q =>
    simp only [send]
    cases h : transfer (y.tank s) (y.tank !s) p q with
    | error r => exact ⟨ha, hb⟩
    | ok out =>
      obtain ⟨t, u, moved⟩ := out
      obtain ⟨_, _, _, pos, enough, low, _, all, rfl, rfl⟩ := transfer_ok _ _ _ _ _ _ _ h
      have x : Sound { y.tank s with quantity := (y.tank s).quantity - q, value := (y.tank s).value - moved } :=
        ⟨fun _ => by simp only; omega, by simp only; intro z; have := all (by omega); omega⟩
      have z : Sound { y.tank (!s) with
          quantity := (y.tank !s).quantity + q, value := (y.tank !s).value + moved } :=
        ⟨fun _ => by simp only; omega, by simp only; omega⟩
      cases s <;> exact ⟨by assumption, by assumption⟩
  | adjust s d r =>
    simp only [send]
    cases h : adjust (y.tank s) d r with
    | error e => exact ⟨ha, hb⟩
    | ok out =>
      obtain ⟨t, lost⟩ := out
      obtain ⟨_, _, _, enough, all, rfl⟩ := adjust_ok _ _ _ _ _ h
      obtain ⟨_, zero⟩ := tank s
      refine put s _ ⟨fun o => by have := enough o; simp only; omega, ?_⟩
      simp only; intro z
      by_cases pos : 0 < (y.tank s).quantity
      · have := all pos (by omega); omega
      · have := zero (by omega); omega

/-- A tank without permission to be overdrawn is never below zero, and no tank keeps a centavo once it is empty: the
last litre takes the exact rest, whatever the roundings before it, and an overdrawn tank is measured before fuel
enters it. -/
@[rule "B-BR-EMP-572"]
theorem an_empty_tank_keeps_no_centavo (commands : List Command) (y : Yard) (ha : Sound y.a) (hb : Sound y.b) :
    Sound (commands.foldl send y).a ∧ Sound (commands.foldl send y).b := by
  induction commands generalizing y with
  | nil => exact ⟨ha, hb⟩
  | cons c rest ih => obtain ⟨x, z⟩ := send_sound y c ha hb; exact ih _ x z

/-- An overdrawn tank takes fuel neither from another tank nor from a purchase: with five litres missing, five litres
worth thirty reais would leave it empty and still worth thirty reais. A correction with a reason comes first. -/
theorem an_overdrawn_tank_is_measured_before_fuel_enters :
    let y : Yard :=
      { a := { quantity := 10000, value := 6000 }, b := { quantity := -5000, value := 0, overdraft := true } }
    send y (.transfer false 1 5000) = y.refuse .input ∧ send y (.receive true 1 5000 3000) = y.refuse .input ∧
      ((send (send y (.adjust true 5000 true)) (.transfer false 1 5000)).b.quantity,
        (send (send y (.adjust true 5000 true)) (.transfer false 1 5000)).b.value) = (5000, 3000) := by decide +kernel

/-- Fuel of another product never enters or leaves a tank, and a correction without a reason is refused. -/
@[rule "B-BR-EMP-572"]
theorem a_wrong_product_or_a_silent_correction_changes_nothing (y : Yard) (c : Command) :
    (match c with
      | .receive s p _ _ | .dispense s p _ => p ≠ (y.tank s).product
      | .transfer s p _ => p ≠ (y.tank s).product ∨ (y.tank s).product ≠ (y.tank !s).product ∨
          (y.tank s).unit ≠ (y.tank !s).unit
      | .adjust _ _ reasoned => reasoned = false) →
    ∃ r, send y c = y.refuse r ∧ (r = .product ∨ ∃ s d, c = .adjust s d false) := by
  cases c with
  | receive s p q paid => intro h; exact ⟨.product, by simp [send, receive, h], .inl rfl⟩
  | dispense s p q => intro h; exact ⟨.product, by simp [send, dispense, h], .inl rfl⟩
  | transfer s p q =>
    intro h
    refine ⟨.product, ?_, .inl rfl⟩
    have : (y.tank s).product ≠ (y.tank !s).product ∨ (y.tank s).unit ≠ (y.tank !s).unit ∨ p ≠ (y.tank s).product := by
      omega
    simp only [send, transfer, this, ite_true]
  | adjust s d r => intro h; simp only at h; subst h; exact ⟨.input, by simp [send, adjust], .inr ⟨s, d, rfl⟩⟩

/-! ### The average, and a number that the request does not bring (BR-STOCK-002) -/

/-- A vehicle pays the moving average of the tank (EDR-029), to the nearest centavo. -/
@[rule "BR-STOCK-002"]
theorem a_fill_pays_the_average_of_the_tank (t u : Tank) (p q cost : Nat) (h : dispense t p q = .ok (u, cost))
    (inside : (q : Int) ≤ t.quantity) :
    2 * (cost * t.quantity.toNat) ≤ 2 * (q * t.value) + t.quantity.toNat ∧
      2 * (q * t.value) ≤ 2 * (cost * t.quantity.toNat) + t.quantity.toNat := by
  refine CoreFleet.a_vehicle_pays_the_moving_average
    { quantity := t.quantity, value := t.value, overdraft := t.overdraft }
    { quantity := t.quantity - q, value := t.value - cost, overdraft := t.overdraft } q cost ?_ inside
  unfold dispense at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i some_ enough
        simp only [Except.ok.injEq, Prod.mk.injEq, Int.toNat_natCast] at h
        have size : ¬(q = 0 ∨ CoreFleet.maxQuantity < (q : Int)) := by omega
        simp only [CoreFleet.move, size, enough, inside, ite_true, ite_false, h.2]

inductive Paper | receipt | reconcile | dispense
  deriving DecidableEq

/-- `movementRecordRequest.basis`: the amount and the measurement of a request. `none` in the answer is a refusal. -/
def basis (paper : Paper) (amount measured : Option Int) : Option (Int × Int) :=
  if (paper = .receipt ∧ amount = none) ∨ (paper = .reconcile ∧ measured = none) then none
  else some (amount.getD 0, measured.getD 0)

/-- A purchase as it arrives: the amount can be missing. -/
def purchase (t : Tank) (product : Nat) (quantity : Int) (amount : Option Int) : Option Tank :=
  (basis .receipt amount none).bind fun b => (receive t product quantity b.1).toOption

/-- A measurement that corrects the tank, as `RecordMovement` applies it. -/
def measure (t : Tank) (measured : Option Int) (reasoned : Bool) : Option Tank :=
  (basis .reconcile none measured).bind fun b =>
    if b.2 = t.quantity then some t else (adjust t (b.2 - t.quantity) reasoned).toOption.map (·.1)

/-- Fuel enters the average with the amount that somebody said. Without one there is no purchase: it is never free fuel
that lowers the average of the tank. -/
@[rule "BR-STOCK-002"]
theorem a_purchase_enters_with_the_amount_that_was_said (t u : Tank) (p : Nat) (q : Int) (amount : Option Int)
    (h : purchase t p q amount = some u) :
    ∃ paid, amount = some paid ∧ 0 < q ∧ u.quantity = t.quantity + q ∧ u.value = t.value + paid.toNat := by
  cases amount with
  | none => simp [purchase, basis] at h
  | some paid =>
    simp only [purchase, basis, reduceCtorEq, and_false, false_and, or_false, ite_false, Option.bind_some,
      Option.getD_some] at h
    cases r : receive t p q paid with
    | error _ => simp [r, Except.toOption] at h
    | ok v =>
      simp only [r, Except.toOption, Option.some.injEq] at h
      subst h
      obtain ⟨_, pos, _, rfl⟩ := receive_ok t v p q paid r
      exact ⟨paid, rfl, pos, rfl, rfl⟩

/-- A tank becomes what the ruler said. A measurement without its number never empties it. -/
@[rule "BR-STOCK-002"]
theorem a_measurement_without_a_number_changes_nothing (t u : Tank) (measured : Option Int) (reasoned : Bool)
    (h : measure t measured reasoned = some u) : measured = some u.quantity := by
  cases measured with
  | none => simp [measure, basis] at h
  | some m =>
    simp only [measure, basis, reduceCtorEq, and_false, false_and, or_false, ite_false, Option.bind_some,
      Option.getD_some] at h
    split at h
    · simp only [Option.some.injEq] at h; subst h; simp_all
    · cases r : adjust t (m - t.quantity) reasoned with
      | error _ => simp [r, Except.toOption] at h
      | ok v =>
        simp only [r, Except.toOption, Option.map_some, Option.some.injEq] at h
        obtain ⟨_, _, _, _, _, is⟩ := adjust_ok t v.1 v.2 (m - t.quantity) reasoned r
        subst h; rw [is]; simp only [Option.some.injEq]; omega

/-! ### Cases for the code -/

def Paper.code : Paper → String | receipt => "RECEIPT" | reconcile => "RECONCILE" | dispense => "DISPENSE"

/-- How a request carries a number: the field is absent, it is null, or it has a value. -/
inductive Field | absent | null | value (n : Int)

def Field.read : Field → Option Int | value n => some n | _ => none
def Field.json (name : String) : Field → List (String × Json)
  | absent => [] | null => [(name, .null)] | value n => [(name, toJson n)]

def basisCases : Array Json :=
  let fields : List Field := [.absent, .null, .value 0, .value 1, .value (-1), .value 60000]
  ([Paper.receipt, .reconcile, .dispense].flatMap fun paper => fields.flatMap fun a => fields.map fun m =>
    vector (Json.mkObj ([("kind", (paper.code : Json))] ++ a.json "amount_centavos" ++ m.json "measured_milli"))
      (match basis paper a.read m.read with
        | none => .null
        | some b => Json.mkObj [("amount", toJson b.1), ("measured", toJson b.2)])).toArray

def Refusal.code : Refusal → String
  | input => "INVALID" | quantity => "QUANTITY" | insufficient => "INSUFFICIENT" | product => "PRODUCT"

def Tank.json (t : Tank) : Json := Json.mkObj [("product", t.product), ("unit", t.unit),
  ("quantity", toJson t.quantity), ("value", t.value), ("overdraft", t.overdraft)]

def Command.json : Command → Json
  | .receive s p q paid => Json.mkObj [("kind", "RECEIPT"), ("second", s), ("product", p), ("quantity", toJson q),
      ("paid", toJson paid)]
  | .dispense s p q => Json.mkObj [("kind", "DISPENSE"), ("second", s), ("product", p), ("quantity", toJson q)]
  | .transfer s p q => Json.mkObj [("kind", "TRANSFER"), ("second", s), ("product", p), ("quantity", toJson q)]
  | .adjust s d r => Json.mkObj [("kind", "ADJUST"), ("second", s), ("quantity", toJson d), ("reasoned", r)]

def yardCase (a b : Tank) (commands : List Command) : Json :=
  let y := commands.foldl send { a, b }
  vector (Json.mkObj [("a", a.json), ("b", b.json), ("commands", Json.arr (commands.map Command.json).toArray)])
    (Json.mkObj [("a", y.a.json), ("b", y.b.json), ("paid", y.paid), ("consumed", y.consumed),
      ("writtenOff", y.writtenOff), ("refusals", toJson (y.refusals.map Refusal.code))])

def yardCases : Array Json :=
  let full : Tank := { quantity := 100000, value := 60000 }
  let odd : Tank := { quantity := 3, value := 100 }
  let half : Tank := { quantity := 4, value := 101 }
  let empty : Tank := { quantity := 0, value := 0 }
  let loose : Tank := { quantity := 5, value := 7, overdraft := true }
  let owing : Tank := { quantity := -5, value := 0, overdraft := true }
  let singles (t : Tank) : List Command :=
    (([-1, 0, 1, 2, 3, 4, 40000, 99999, 100000, 100001, 1000000000, 1000000001] : List Int).flatMap fun q =>
      [.dispense false 1 q, .transfer false 1 q, .adjust false (-q) true, .adjust false q true]) ++
    (([(0, 5), (1, -1), (1, 0), (1, 5), (1000000000 - t.quantity, 5), (1000000001 - t.quantity, 5),
      (1, 1000000000000 - t.value), (1, 1000000000001 - t.value), (1,
          1000000000001)] : List (Int × Int)).map fun (q, p) =>
        .receive false 1 q p) ++
    [.receive false 0 1 1, .receive false 2 1 1, .dispense false 2 1, .dispense false 0 1, .transfer false 2 1,
      .adjust false 1 false, .adjust false (-1) false, .transfer true 1 1]
  let days : List (Tank × Tank × List Command) :=
    [(empty, empty, [.receive false 1 100000 60000, .receive false 2 1000 100, .dispense false 1 100001,
        .dispense false 1 40000, .transfer false 1 20000, .dispense true 1 20000, .adjust false (-1) true,
        .dispense false 1 39999]),
      (odd, odd, [.dispense false 1 1, .dispense false 1 1, .dispense false 1 1, .transfer true 1 1, .transfer true 1 1,
        .transfer true 1 1, .dispense false 1 3]),
      (loose, empty, [.dispense false 1 8, .dispense false 1 1, .receive false 1 10 10, .adjust false 3 true,
        .receive false 1 10 10, .dispense false 1 10]),
      -- Half of an odd value: the half centavo leaves with the fuel. One step each, because the next would even it out.
      (half, empty, [.dispense false 1 2]), (half, empty, [.transfer false 1 2]),
      (half, empty, [.adjust false (-2) true]),
      (odd, { empty with product := 2 }, [.transfer false 1 1, .transfer false 2 1]),
      (odd, { empty with unit := 2 }, [.transfer false 1 1]),
      (full, owing, [.transfer false 1 5, .receive true 1 5 7, .adjust true 5 true, .transfer false 1 5]),
      (full, { owing with product := 2 }, [.transfer false 1 5]),
      (odd, { quantity := 999999999, value := 0 }, [.transfer false 1 2, .transfer false 1 1]),
      (odd, { quantity := 1, value := 999999999999 }, [.transfer false 1 1])]
  (((singles full).map fun c => yardCase full empty [c]) ++ ((singles odd).map fun c => yardCase odd empty [c]) ++
    ((singles loose).map fun c => yardCase loose empty [c]) ++ ((singles owing).map fun c => yardCase owing full [c]) ++
    days.map fun (a, b, c) => yardCase a b c).toArray

def vectors : List Vectors :=
  [ ⟨"emp5/stock-yard", ["B-BR-EMP-572", "B-BR-EMP-573"], yardCases⟩,
    ⟨"emp5/stock-basis", ["BR-STOCK-002", "B-BR-EMP-572"], basisCases⟩ ]

end Abastevo.Emp5Stock

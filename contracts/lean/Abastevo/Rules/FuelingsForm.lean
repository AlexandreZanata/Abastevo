import Abastevo.Kernel.Contract

/-! Fuelings: what a record needs to be sent (`docs/enterprise/modules/fuelings.md`, BR-FUEL-002, BR-FUEL-012). -/

namespace Abastevo.FuelingsForm

open Lean

/-- One field of the form as it arrived. -/
inductive Sent | absent | empty | good | bad
  deriving DecidableEq, Repr

def Sent.code : Sent → String | absent => "ABSENT" | empty => "EMPTY" | good => "GOOD" | bad => "BAD"

inductive Required | asset | responsible | product | unit | quantity | paid | fill | payer | payment
  deriving DecidableEq, Repr

namespace Required
def all : List Required := [asset, responsible, product, unit, quantity, paid, fill, payer, payment]
def key : Required → String
  | asset => "asset_id" | responsible => "responsible_employee_id" | product => "product" | unit => "unit"
  | quantity => "quantity" | paid => "paid_total" | fill => "fill" | payer => "payer" | payment => "payment_method"
end Required

/-- Where it happened. A public station, a supplier and an own tank are known kinds that the intake keeps for later. -/
inductive Place | absent | none | named | blank | station | supplier | ownTank | unknown
  deriving DecidableEq, Repr

namespace Place
def all : List Place := [absent, none, named, blank, station, supplier, ownTank, unknown]
def code : Place → String
  | absent => "ABSENT" | none => "EMPTY" | named => "NOT_FOUND" | blank => "BLANK" | station => "CATALOG_STATION"
  | supplier => "ORG_SUPPLIER" | ownTank => "INTERNAL_TANK" | unknown => "GARAGE"
def later : Place → Bool | station | supplier | ownTank => true | _ => false
def wrong : Place → Bool | absent | blank | unknown => true | _ => false
end Place

structure Form where
  required : Required → Sent := fun _ => .good
  discount : Sent := .empty
  price : Sent := .empty
  /-- The price as it was typed. It has no meaning without the price. -/
  priceText : Sent := .empty
  reading : Sent := .good
  /-- Why there is no reading. -/
  reason : Sent := .empty
  place : Place := .none
  trip : Sent := .empty
  supplier : Sent := .empty

inductive Answer | malformed | kept | accepted
  deriving DecidableEq, Repr

def Answer.code : Answer → String | malformed => "MALFORMED" | kept => "UNAVAILABLE" | accepted => "ACCEPTED"

/-- An optional field is nothing or a value that can be read. -/
def Sent.fits : Sent → Bool | empty | good => true | _ => false

/-- `application.ParseOperation`: every fault is final, and only then a known form of the future is kept. -/
def answer (f : Form) : Answer :=
  if Required.all.any fun r => decide (f.required r ≠ .good) then .malformed
  else if !(f.discount.fits && f.price.fits && f.priceText.fits && f.trip.fits && f.supplier.fits) then .malformed
  else if f.priceText = .good ∧ f.price ≠ .good then .malformed
  else if !(f.reading.fits && f.reason.fits) ∨ f.reading = f.reason then .malformed
  else if f.place.wrong then .malformed
  else if f.trip = .good ∨ f.supplier = .good ∨ f.place.later then .kept
  else .accepted

/-- What a form that was not refused went through. -/
theorem not_refused (f : Form) (h : answer f ≠ .malformed) :
    (∀ r, f.required r = .good) ∧
      (f.discount.fits && f.price.fits && f.priceText.fits && f.trip.fits && f.supplier.fits) = true ∧
      (f.priceText = .good → f.price = .good) ∧ (f.reading.fits && f.reason.fits) = true ∧ f.reading ≠ f.reason ∧
      f.place.wrong = false := by
  unfold answer at h
  repeat' split at h
  all_goals first | (exact absurd rfl h) | skip
  all_goals
    rename_i a b c d e _
    refine ⟨fun r => ?_, by simpa using b, ?_, ?_, ?_, by simpa using e⟩
    · have known : r ∈ Required.all := by cases r <;> decide
      simp only [List.any_eq_true, decide_eq_true_eq, not_exists, not_and, Decidable.not_not] at a
      exact a r known
    · intro t; exact Decidable.byContradiction fun n => c ⟨t, n⟩
    · exact Decidable.byContradiction fun n => d (.inl (by rw [Bool.eq_false_iff.mpr n]; rfl))
    · exact fun same => d (.inr same)

/-- A fueling is sent with everything that the rule asks for, and with a reading or the reason why there is none:
never both, never neither. One missing field is enough to refuse it, whatever else was filled in. -/
@[rule "BR-FUEL-002"]
theorem an_accepted_form_has_everything_required (f : Form) (h : answer f ≠ .malformed) :
    (∀ r, f.required r = .good) ∧
      ((f.reading = .good ∧ f.reason = .empty) ∨ (f.reading = .empty ∧ f.reason = .good)) := by
  obtain ⟨all, _, _, fits, other, _⟩ := not_refused f h
  refine ⟨all, ?_⟩
  revert fits other
  cases f.reading <;> cases f.reason <;> simp [Sent.fits]

inductive Optional | discount | price | priceText | place | trip | supplier
  deriving DecidableEq, Repr

/-- The same form without one optional field. The typed price goes with the price. -/
def without : Optional → Form → Form
  | .discount, f => { f with discount := .empty }
  | .price, f => { f with price := .empty, priceText := .empty }
  | .priceText, f => { f with priceText := .empty }
  | .place, f => { f with place := .none }
  | .trip, f => { f with trip := .empty }
  | .supplier, f => { f with supplier := .empty }

/-- Leaving out something optional never turns a good record into a refused one. -/
@[rule "BR-FUEL-002"]
theorem nothing_optional_is_needed (k : Optional) (f : Form) (h : answer f = .accepted) :
    answer (without k f) = .accepted := by
  obtain ⟨all, fits, text, seen, other, place⟩ := not_refused f (by simp [h])
  have req : Required.all.any (fun r => decide (f.required r ≠ .good)) = false := by simp [all]
  have later : ¬ (f.trip = .good ∨ f.supplier = .good ∨ f.place.later = true) := by
    intro l
    unfold answer at h
    repeat' split at h
    all_goals simp_all
  simp only [Bool.and_eq_true] at fits seen
  simp only [not_or] at later
  cases k <;> simp_all [answer, without, Sent.fits, Place.wrong, Place.later]

/-- A fueling is complete without a place, and no public station ever enters through this form. -/
@[rule "BR-FUEL-012"]
theorem a_fueling_is_complete_without_a_station (f : Form) (h : answer f = .accepted) :
    answer { f with place := .none } = .accepted ∧ (f.place = .none ∨ f.place = .named) := by
  refine ⟨nothing_optional_is_needed .place f h, ?_⟩
  unfold answer at h
  repeat' split at h
  all_goals first | (simp at h; done) | skip
  rename_i wrong later
  revert wrong later
  cases f.place <;> simp [Place.wrong, Place.later]

/-- A typed name is as good as no place: the choice never decides whether the record is accepted. -/
@[rule "BR-FUEL-012"]
theorem a_typed_name_changes_no_answer (f : Form) :
    answer { f with place := .named } = answer { f with place := .none } := by
  simp [answer, Place.wrong, Place.later]

/-! ### Cases for the code -/

def forms : List Form :=
  let sent := [Sent.absent, .empty, .good, .bad]
  let faults := [Sent.absent, .empty, .bad]
  let one (r : Required) (s : Sent) : Form := { required := fun x => if x = r then s else .good }
  [({} : Form)] ++
  (Required.all.flatMap fun r => faults.flatMap fun s => [one r s, { one r s with place := .station }]) ++
  (sent.flatMap fun price => sent.flatMap fun priceText => sent.map fun discount =>
    ({ price, priceText, discount } : Form)) ++
  (sent.flatMap fun reading => sent.map fun reason => ({ reading, reason } : Form)) ++
  (Place.all.flatMap fun place => sent.flatMap fun trip => sent.map fun supplier =>
    ({ place, trip, supplier } : Form))

def formJson (f : Form) : Json :=
  Json.mkObj [("required", Json.mkObj (Required.all.map fun r => (r.key, Json.str (f.required r).code))),
    ("optional", Json.mkObj [("discount", f.discount.code), ("unit_price", f.price.code),
      ("unit_price_text", f.priceText.code), ("reading", f.reading.code), ("missing_reading_reason", f.reason.code),
      ("trip_id", f.trip.code), ("contracted_supplier_id", f.supplier.code)]),
    ("place", f.place.code)]

def vectors : List Vectors :=
  [ ⟨"fuelings/submit-form", ["BR-FUEL-002", "BR-FUEL-012"],
      (forms.map fun f => vector (formJson f) (answer f).code).toArray⟩ ]

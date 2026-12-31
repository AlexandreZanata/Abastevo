import Abastevo.Kernel.Contract

/-! The prices and the promotions that a station announces by itself
(`docs/enterprise/modules/station-commerce.md` §2, BR-STN-001, and BR-TRUTH-006). -/

namespace Abastevo.ReportsStation

open Lean (Json toJson)

def products : List String :=
  ["ETHANOL", "GASOLINE_REGULAR", "GASOLINE_ADDITIVED", "DIESEL_S500", "DIESEL_S10", "CNG", "LPG_P13"]
def units : List String := ["L", "M3", "KG_13"]

/-- When something is valid; an instant that was not given is `none`. -/
structure Window where
  from_ : Option Int
  until_ : Option Int
  deriving DecidableEq, Repr

def Window.ok (w : Window) : Bool := match w.from_, w.until_ with
  | some a, some b => decide (a < b)
  | _, _ => false

structure Price where
  product : String := "DIESEL_S10"
  unit : String := "L"
  /-- Thousandths of a real. -/
  price : Int := 6490
  /-- How many characters the conditions have. -/
  conditions : Nat := 0
  window : Window := ⟨some 100, some 200⟩
  deriving Repr

/-- `AnnouncedPrice.Validate`: the first problem, or none. -/
def Price.problem (p : Price) : String :=
  if (products.contains p.product && units.contains p.unit) = false then "ANNOUNCED_PRODUCT_INVALID"
  else if p.price < 1 ∨ 1000000 < p.price then "ANNOUNCED_PRICE_INVALID"
  else if p.window.ok = false then "ANNOUNCED_WINDOW_INVALID"
  else if 120 < p.conditions then "ANNOUNCED_CONDITIONS_INVALID"
  else ""

structure Promotion where
  label : Nat := 1
  description : Nat := 1
  product : String := ""
  window : Window := ⟨some 100, some 200⟩
  deriving Repr

/-- `Promotion.Validate`. -/
def Promotion.problem (p : Promotion) : String :=
  if p.label < 1 ∨ 60 < p.label ∨ p.description < 1 ∨ 280 < p.description then "PROMOTION_TEXT_INVALID"
  else if p.product ≠ "" ∧ products.contains p.product = false then "ANNOUNCED_PRODUCT_INVALID"
  else if p.window.ok = false then "PROMOTION_WINDOW_INVALID"
  else ""

inductive Stored | standing | withdrawn | superseded
  deriving DecidableEq, Repr
inductive Shown | waiting | current | over | withdrawn | superseded
  deriving DecidableEq, Repr

/-- `AnnouncedDisplayState` and `PromotionDisplayState`: what is shown at a moment. -/
def shown (s : Stored) (now from_ until_ : Int) : Shown := match s with
  | .withdrawn => .withdrawn
  | .superseded => .superseded
  | .standing => if now < from_ then .waiting else if until_ < now then .over else .current

/-- What is announced says everything that the reader needs: a known product and unit, a price above zero, and a time
that begins and ends. A promotion says what it is about too. -/
@[rule "BR-STN-001"]
theorem an_announced_price_is_complete (p : Price) (ok : p.problem = "") :
    p.product ∈ products ∧ p.unit ∈ units ∧ 0 < p.price ∧
      ∃ from_ until_, p.window = ⟨some from_, some until_⟩ ∧ from_ < until_ := by
  unfold Price.problem at ok
  split at ok
  · exact absurd ok (by decide)
  split at ok
  · exact absurd ok (by decide)
  split at ok
  · exact absurd ok (by decide)
  rename_i known price window
  simp only [Bool.not_eq_false, Bool.and_eq_true, List.contains_iff_mem] at known
  simp only [Bool.not_eq_false] at window
  refine ⟨known.1, known.2, by omega, ?_⟩
  generalize p.window = w at window
  obtain ⟨from_, until_⟩ := w
  cases from_ with
  | none => simp [Window.ok] at window
  | some a => cases until_ with
    | none => simp [Window.ok] at window
    | some b => exact ⟨a, b, rfl, by simpa [Window.ok] using window⟩

/-- An announcement is current only while it stands and inside its own time. Once it is over, or was withdrawn or
replaced, no later moment makes it current again: an old announcement never passes for a price of now. -/
@[rule "BR-STN-001" "BR-TRUTH-006"]
theorem an_old_announcement_is_never_current (s : Stored) (now later from_ until_ : Int) (after : now ≤ later) :
    (shown s now from_ until_ = .current → s = .standing ∧ from_ ≤ now ∧ now ≤ until_) ∧
      (shown s now from_ until_ ∈ [Shown.over, .withdrawn, .superseded] →
        from_ < until_ → shown s later from_ until_ = shown s now from_ until_) := by
  cases s with
  | withdrawn => simp [shown]
  | superseded => simp [shown]
  | standing =>
    simp only [shown]
    by_cases a : now < from_
    · simp [a]
    · by_cases b : until_ < now
      · have c : ¬ later < from_ := by omega
        have d : until_ < later := by omega
        simp [a, b, c, d]
      · simp [a, b]; omega

/-! ### Cases -/

def Window.json (w : Window) : List (String × Json) := [("from", toJson w.from_), ("until", toJson w.until_)]

def Price.case (p : Price) : Json :=
  vector (Json.mkObj ([("product", toJson p.product), ("unit", toJson p.unit), ("price", toJson p.price),
    ("conditions", toJson p.conditions)] ++ p.window.json)) (toJson p.problem)

def windows : List Window :=
  [⟨some 100, some 200⟩, ⟨some 100, some 101⟩, ⟨some 100, some 100⟩, ⟨some 100, some 99⟩, ⟨none, some 200⟩,
   ⟨some 100, none⟩, ⟨none, none⟩]

def priceCases : Array Json := Id.run do
  let mut out := #[]
  for product in products ++ ["", "GASOLINE", "diesel_s10", "GASOLINE_PREMIUM_GRADE", "ARLA_32"] do
    for unit in units ++ ["", "l", "KG"] do
      out := out.push { product, unit : Price }.case
  for price in ([-1, 0, 1, 2, 999999, 1000000, 1000001] : List Int) do
    out := out.push { price : Price }.case
  for window in windows do
    out := out.push { window : Price }.case
    out := out.push { window, price := 0 : Price }.case
    out := out.push { window, conditions := 121 : Price }.case
  for conditions in [0, 1, 119, 120, 121, 400] do
    out := out.push { conditions : Price }.case
  return out.push { product := "", price := 0, conditions := 121, window := ⟨none, none⟩ : Price }.case

def Promotion.case (p : Promotion) : Json :=
  vector (Json.mkObj ([("label", toJson p.label), ("description", toJson p.description),
    ("product", toJson p.product)] ++ p.window.json)) (toJson p.problem)

def promotionCases : Array Json := Id.run do
  let mut out := #[]
  for label in [0, 1, 59, 60, 61] do
    for description in [0, 1, 279, 280, 281] do
      out := out.push { label, description : Promotion }.case
  for product in "" :: "GASOLINE" :: products do
    for window in windows do
      out := out.push { product, window : Promotion }.case
  return out.push { label := 0, product := "GASOLINE", window := ⟨none, none⟩ : Promotion }.case

def Stored.code : Stored → String
  | .standing => "STANDING" | .withdrawn => "WITHDRAWN" | .superseded => "SUPERSEDED"
def Shown.code : Shown → String
  | .waiting => "WAITING" | .current => "CURRENT" | .over => "OVER" | .withdrawn => "WITHDRAWN"
  | .superseded => "SUPERSEDED"

def shownCases : Array Json := Id.run do
  let mut out := #[]
  for s in [Stored.standing, .withdrawn, .superseded] do
    for now in ([0, 99, 100, 101, 150, 199, 200, 201, 5000] : List Int) do
      out := out.push (vector (Json.mkObj [("state", s.code), ("now", toJson now), ("from", toJson (100 : Int)),
        ("until", toJson (200 : Int))]) (toJson (shown s now 100 200).code))
  return out

def vectors : List Vectors :=
  [ ⟨"reports/announced-price", ["BR-STN-001"], priceCases⟩,
    ⟨"reports/promotion", ["BR-STN-001"], promotionCases⟩,
    ⟨"reports/announced-now", ["BR-STN-001", "BR-TRUTH-006"], shownCases⟩ ]

end Abastevo.ReportsStation

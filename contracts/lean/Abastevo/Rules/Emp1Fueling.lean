import Abastevo.Rules.FuelingsValues
import Abastevo.Rules.Money
import Abastevo.Rules.Emp1Review

/-! One fueling before the server knows it: the products, the amounts, the declared instant and who and what it belongs
to (`docs/enterprise/contract.md`, B-BR-EMP-137 to 143). -/

namespace Abastevo.Emp1Fueling

open Lean
open FuelingsValues (Product Item amounts byProduct together quantity Read)
open Emp1Review (Text Runs text runsJson)

inductive Error | invalid | scope | unit
  deriving DecidableEq, Repr

def Error.code : Error → String | invalid => "INVALID" | scope => "SCOPE" | unit => "PRODUCT_UNIT_MISMATCH"

/-! ### The catalog (B-BR-EMP-137) -/

def storage (p : Product) : String := match p.unit with | "M3" => "MILLI_M3" | "KWH" => "WH" | _ => "ML"

def family : Product → String
  | .ethanol => "ETHANOL" | .gasolineRegular | .gasolineAdditived | .gasolinePremium => "GASOLINE"
  | .dieselS10 | .dieselS500 => "DIESEL" | .cng => "NATURAL_GAS" | .electricity => "ELECTRIC" | .arla32 => "NONE"

/-- `Lookup`: the very letters of a code. -/
def lookup (raw : String) : Option Product := Product.all.find? (·.code = raw)

/-- A code is exactly one product, and what is not one of the nine codes is none of them: not the cooking gas, not
another way to write a fuel. -/
@[rule "B-BR-EMP-137"]
theorem a_code_is_exactly_one_product (raw : String) (p : Product) :
    (lookup raw = some p ↔ raw = p.code) ∧ Product.all.length = 9 ∧ lookup "LPG_P13" = none := by
  refine ⟨⟨fun h => ?_, fun h => ?_⟩, rfl, by decide⟩
  · have := List.find?_some h; exact (by simpa using this : p.code = raw).symm
  · rw [h]; exact FuelingsValues.product_of_its_code p

/-- Two products of one family are always measured and stored alike; only the additive has no fuel family. -/
@[rule "B-BR-EMP-137"]
theorem a_family_is_measured_in_one_way (p q : Product) (h : family p = family q) :
    p.unit = q.unit ∧ storage p = storage q ∧ p.category = q.category
      ∧ (family p = "NONE" ↔ p.category = "ADDITIVE") := by
  revert h
  cases p <;> cases q <;> decide

/-! ### Recorded amounts (B-BR-EMP-139) -/

structure Written where
  paid : String
  discount : Option String := none
  price : Option String := none
  priceText : Option Text := none
  deriving Repr

structure Recorded where
  paid : Nat
  discount : Option Nat
  price : Option Nat
  priceText : Option Text
  deriving DecidableEq, Repr

/-- An amount that may be missing: nothing, a number, or a text that is refused. -/
def maybe (low high : Nat) : Option String → Option (Option Nat)
  | none => some none
  | some t => (Money.parse low high t.toList).map some

/-- `NewAmounts`. -/
def record (w : Written) : Option Recorded :=
  match Money.parse 0 Money.maxTotal w.paid.toList, maybe 0 Money.maxTotal w.discount,
    maybe 1 Money.maxPrice w.price with
  | some paid, some discount, some price =>
    if w.priceText.any (·.contains .broken) then none else some ⟨paid, discount, price, w.priceText⟩
  | _, _, _ => none

/-- What was paid is what was typed: neither a discount nor a price, however wrong, changes it. The text of the price is
kept letter by letter and never read as a number. -/
@[rule "B-BR-EMP-139"]
theorem the_paid_total_is_what_was_typed (w : Written) (r : Recorded) (h : record w = some r) :
    Money.parse 0 Money.maxTotal w.paid.toList = some r.paid ∧ r.priceText = w.priceText ∧ r.paid ≤ Money.maxTotal
      ∧ ∀ other, record { w with priceText := other } = none ∨ record { w with priceText := other } = some { r with
          priceText := other } := by
  unfold record at h
  split at h
  · rename_i paid discount price a b c
    split at h
    · simp at h
    · cases h
      refine ⟨a, rfl, (Money.an_accepted_value_is_inside_its_bounds _ _ _ _ a).2, fun other => ?_⟩
      simp only [record, a, b, c]
      split <;> simp
  · simp at h

/-- A discount or a price that is missing stays missing; it never becomes a zero. -/
@[rule "B-BR-EMP-139"]
theorem a_missing_amount_stays_missing (w : Written) (r : Recorded) (h : record w = some r) :
    (r.discount = none ↔ w.discount = none) ∧ (r.price = none ↔ w.price = none) ∧ ∀ p, r.price = some p → 1 ≤ p := by
  have key : ∀ low high t v, maybe low high t = some v → (v = none ↔ t = none) ∧ ∀ n, v = some n → low ≤ n := by
    intro low high t v e
    cases t with
    | none => simp [maybe] at e; subst e; simp
    | some t =>
      simp only [maybe, Option.map_eq_some_iff] at e
      obtain ⟨n, p, rfl⟩ := e
      exact ⟨by simp, fun m e => by cases e; exact (Money.an_accepted_value_is_inside_its_bounds _ _ _ _ p).1⟩
  unfold record at h
  split at h
  · rename_i a b c
    split at h
    · simp at h
    · cases h
      exact ⟨(key _ _ _ _ b).1, (key _ _ _ _ c).1, (key _ _ _ _ c).2⟩
  · simp at h

/-- A quantity in another unit than the one of its product is refused by name, and never converted. -/
@[rule "B-BR-EMP-139"]
theorem a_quantity_is_never_converted (p : Product) (unit : String) (n : Int) :
    (unit ≠ p.unit → quantity p.code unit n = .otherUnit)
      ∧ ∀ q stored, quantity p.code unit n = .quantity q stored → stored = n ∧ unit = q.unit :=
  ⟨fun h => FuelingsValues.another_unit_is_refused p unit n h, fun _ _ h =>
    have r := FuelingsValues.an_accepted_quantity_is_unchanged _ _ _ _ _ h
    ⟨r.1, r.2.1⟩⟩

/-! ### The declared instant (B-BR-EMP-140) -/

/-- What a phone declares. The offset may disagree with the zone: both are kept. -/
structure Declaration where
  at_ : Int
  zoneKnown : Bool := true
  offset : Int := 0
  deriving DecidableEq, Repr

def inTime (at_ : Int) : Bool := decide (-62135596800 ≤ at_) && decide (at_ < 253402300800)

/-- `ValidateDeclaration`: no receipt is asked for and none is made. -/
def declare (d : Declaration) : Option Declaration :=
  if inTime d.at_ && decide (-64800 ≤ d.offset) && decide (d.offset ≤ 64800) && d.zoneKnown then some d else none

/-- `Capture`: the same, with the receipt of the server and the zone of the organization. -/
def capture (d : Declaration) (received : Int) (organizationZone : Bool) : Option (Declaration × Int) :=
  match declare d with
  | none => none
  | some d => if inTime received && received != -62135596800 && organizationZone then some (d, received) else none

/-- The phone and the server ask the same of a declaration: what passes offline is what the server takes with a receipt
of its own. Neither changes the instant, the zone or the offset. -/
@[rule "B-BR-EMP-140"]
theorem offline_and_server_accept_the_same_declarations (d : Declaration) :
    ((∃ e, declare d = some e) ↔ ∃ r z x, capture d r z = some x)
      ∧ (∀ e, declare d = some e → e = d) ∧ ∀ r z x, capture d r z = some x → x = (d, r) := by
  have same : ∀ e, declare d = some e → e = d := by
    intro e h; unfold declare at h; split at h
    · cases h; rfl
    · simp at h
  refine ⟨⟨fun ⟨e, h⟩ => ⟨0, true, (e, 0), by simp [capture, h, inTime]⟩, fun ⟨r, z, x, h⟩ => ?_⟩, same,
    fun r z x h => ?_⟩
  · unfold capture at h
    split at h
    · simp at h
    · rename_i e ok; exact ⟨e, ok⟩
  · unfold capture at h
    split at h
    · simp at h
    · rename_i e ok
      split at h
      · cases h; rw [same e ok]
      · simp at h

/-! ### The candidate (B-BR-EMP-138, 141, 142) -/

/-- A reference of an organization; `known` is false for one that nobody filled in. -/
structure Ref where
  org : Nat := 1
  id : Nat := 1
  known : Bool := true
  deriving DecidableEq, Repr

inductive Observation | reading (asset : Ref) | missing | nothing
  deriving DecidableEq, Repr

inductive Place | station (known : Bool) | supplier (r : Ref) | ownTank (r : Ref) | named (name : Text)
  deriving DecidableEq, Repr

structure Draft where
  reference : Ref := {}
  responsible : Ref := {}
  author : Ref := {}
  asset : Ref := {}
  declared : Option Declaration := some { at_ := 0 }
  quantity : Bool := true
  amounts : Bool := true
  fill : String := "FULL"
  payer : String := "COMPANY"
  payment : String := "PIX"
  origin : Option String := none
  observation : Observation := .missing
  /-- The asset of a tank and of a tank group. -/
  tank : Option Ref := none
  group : Option Ref := none
  trip : Option Ref := none
  supplier : Option Ref := none
  place : Option Place := none
  deriving Repr

def payments : List String := ["CASH", "PIX", "DEBIT_CARD", "CREDIT_CARD", "FUEL_CARD", "SUPPLIER_ACCOUNT",
  "AGREEMENT_VOUCHER", "INTERNAL_STOCK", "OTHER"]
def origins : List String := ["APP", "PANEL", "IMPORT", "AGREEMENT", "INTERNAL_TANK"]

def check (org : Nat) (r : Ref) : Option Error :=
  if !r.known then some .invalid else if r.org ≠ org then some .scope else none

def sameAsset (asset : Ref) (r : Ref) : Option Error :=
  if !r.known then some .invalid else if r ≠ asset then some .scope else none

/-- `label`: a name to read, of any length, without control characters. -/
def label (t : Text) : Bool := t.clean && t.says

def checkPlace (org : Nat) : Place → Option Error
  | .station known => if known then none else some .invalid
  | .supplier r | .ownTank r => check org r
  | .named name => if label name then none else some .invalid

def needs (ok : Bool) : Option Error := if ok then none else some .invalid

def checkObservation (asset : Ref) : Observation → Option Error
  | .reading a => sameAsset asset a | .missing => none | .nothing => some .invalid

def fills : List String := ["FULL", "PARTIAL", "UNKNOWN"]
def payers : List String := ["COMPANY", "EMPLOYEE"]

/-- `NewCandidate`: the questions in their order. -/
def questions (org : Nat) (d : Draft) : List (Option Error) :=
  [ check org d.reference, check org d.responsible, check org d.author, check org d.asset,
    needs (d.declared.any fun x => (declare x).isSome), needs d.quantity, needs d.amounts,
      needs (fills.contains d.fill),
    needs (payers.contains d.payer), needs (payments.contains d.payment), needs (d.origin.all origins.contains),
    checkObservation d.asset d.observation, needs !(d.tank.isSome && d.group.isSome), d.tank.bind (sameAsset d.asset),
    d.group.bind (sameAsset d.asset), d.trip.bind (check org), d.supplier.bind (check org),
    d.place.bind (checkPlace org) ]

/-- The first question that fails gives the answer. -/
def ready (org : Nat) (d : Draft) : Option Error := (questions org d).findSome? id

theorem ready_iff (org : Nat) (d : Draft) : ready org d = none ↔ ∀ q ∈ questions org d, q = none := by
  simp [ready]

theorem check_ok {org : Nat} {r : Ref} (h : check org r = none) : r.org = org ∧ r.known = true := by
  unfold check at h
  repeat (split at h; · simp at h)
  rename_i a b
  exact ⟨by simpa using b, by simpa using a⟩

theorem same_ok {asset r : Ref} (h : sameAsset asset r = none) : r = asset := by
  unfold sameAsset at h
  repeat (split at h; · simp at h)
  rename_i b
  simpa using b

theorem needs_ok {ok : Bool} (h : needs ok = none) : ok = true := by cases ok <;> simp_all [needs]

/-- A fueling that is ready to send belongs, with everything in it, to one organization. A reading, a tank and a group
of tanks are of the very vehicle of the fueling. -/
@[rule "B-BR-EMP-138"]
theorem a_ready_fueling_is_of_one_organization (org : Nat) (d : Draft) (h : ready org d = none) :
    d.reference.org = org ∧ d.responsible.org = org ∧ d.author.org = org ∧ d.asset.org = org
      ∧ (∀ a, d.observation = .reading a → a = d.asset) ∧ (∀ a, d.tank = some a → a = d.asset)
      ∧ (∀ a, d.group = some a → a = d.asset) ∧ (∀ r, d.trip = some r → r.org = org)
      ∧ (∀ r, d.supplier = some r → r.org = org)
      ∧ ∀ r, d.place = some (.supplier r) ∨ d.place = some (.ownTank r) → r.org = org := by
  simp only [ready_iff, questions, List.forall_mem_cons] at h
  obtain ⟨a, b, c, e, _, _, _, _, _, _, _, o, _, t, g, r, s, p, _⟩ := h
  refine ⟨(check_ok a).1, (check_ok b).1, (check_ok c).1, (check_ok e).1, fun x e => ?_, fun x e => ?_, fun x e => ?_,
    fun x e => ?_, fun x e => ?_, fun x e => ?_⟩
  · rw [e] at o; exact same_ok o
  · rw [e] at t; exact same_ok t
  · rw [e] at g; exact same_ok g
  · rw [e] at r; exact (check_ok r).1
  · rw [e] at s; exact (check_ok s).1
  · rcases e with e | e <;> rw [e] at p <;> exact (check_ok p).1

/-- Nothing that the rule requires is guessed: the instant, the quantity, the amount, the fill, the payer, the way of
payment and a reading or the reason for none are all there. -/
@[rule "B-BR-EMP-138" "B-BR-EMP-141"]
theorem a_ready_fueling_has_everything_required (org : Nat) (d : Draft) (h : ready org d = none) :
    (∃ x, d.declared = some x ∧ declare x = some x) ∧ d.quantity = true ∧ d.amounts = true
      ∧ d.fill ∈ fills ∧ d.payer ∈ payers ∧ d.payment ∈ payments
      ∧ d.observation ≠ .nothing ∧ ¬ (d.tank.isSome = true ∧ d.group.isSome = true) := by
  simp only [ready_iff, questions, List.forall_mem_cons] at h
  obtain ⟨_, _, _, _, time, q, a, f, p, m, _, o, both, _⟩ := h
  refine ⟨?_, needs_ok q, needs_ok a, by simpa using needs_ok f, by simpa using needs_ok p, by simpa using needs_ok m,
    fun e => by rw [e] at o; simp [checkObservation] at o, fun e => ?_⟩
  · have time := needs_ok time
    cases x : d.declared with
    | none => simp [x] at time
    | some y =>
      simp only [x, Option.any_some, Option.isSome_iff_exists] at time
      obtain ⟨z, e⟩ := time
      exact ⟨y, rfl, by rw [e, (offline_and_server_accept_the_same_declarations y).2.1 z e]⟩
  · have := needs_ok both
    simp [e] at this

/-- `Effective`: what an unknown fill counts as. -/
def effective (fill : String) : String := if fill = "UNKNOWN" then "PARTIAL" else fill

/-- Only a tank that somebody declared full is full. An unknown fill stays written as unknown and counts as partial. -/
@[rule "B-BR-EMP-141"]
theorem only_a_declared_full_tank_is_full (org : Nat) (d : Draft) (h : ready org d = none) :
    (effective d.fill = "FULL" ↔ d.fill = "FULL") ∧ (d.fill = "UNKNOWN" → effective d.fill = "PARTIAL")
      ∧ (effective d.fill = "FULL" ∨ effective d.fill = "PARTIAL") := by
  have f := (a_ready_fueling_has_everything_required org d h).2.2.2.1
  simp only [fills, List.mem_cons, List.not_mem_nil, or_false] at f
  rcases f with e | e | e <;> rw [e] <;> decide

/-- Where it was, who has the contract and what the reading says are three answers that never fill in for each other:
each one may be missing, and taking one away leaves a fueling that is just as ready. -/
@[rule "B-BR-EMP-142"]
theorem no_role_needs_or_changes_another (org : Nat) (d e : Draft) (hd : ready org d = none) (he : ready org e = none) :
    ready org { d with place := e.place } = none ∧ ready org { d with supplier := e.supplier } = none
      ∧ ready org { d with place := none } = none ∧ ready org { d with supplier := none } = none
      ∧ ready org { d with place := none, supplier := none, trip := none } = none := by
  simp only [ready_iff, questions, List.forall_mem_cons] at hd he ⊢
  simp_all

/-- `NewIssuerProjection`: who issued a document, read from the document. -/
def issuer (org : Nat) (document : Ref) (revision : Int) (name : Text) : Option Error :=
  (check org document).or (needs (decide (1 ≤ revision) && label name))

/-- The issuer is only what one revision of one document of the same organization says; without a name there is none. -/
@[rule "B-BR-EMP-142"]
theorem an_issuer_is_read_from_a_document_of_the_organization (org : Nat) (document : Ref) (revision : Int)
    (name : Text) (h : issuer org document revision name = none) :
    document.org = org ∧ 1 ≤ revision ∧ name.says = true ∧ name.clean = true := by
  simp only [issuer, Option.or_eq_none_iff] at h
  have n := needs_ok h.2
  simp only [label, Bool.and_eq_true, decide_eq_true_eq] at n
  exact ⟨(check_ok h.1).1, n.1, n.2.2, n.2.1⟩

/-! ### Purchased totals (B-BR-EMP-143) -/

/-- A total never mixes two categories or two units: litres of an additive and litres of diesel have no sum, although
both are litres. -/
@[rule "B-BR-EMP-143"]
theorem a_total_never_mixes_what_does_not_add_up (l : List Item) (c u : String) (n : Int)
    (h : together l = some (c, u, n)) :
    n = amounts l ∧ (∀ i ∈ l, i.1.category = c ∧ i.1.unit = u)
      ∧ ∀ a ∈ l, ∀ f ∈ l, a.1 = .arla32 → f.1 = .arla32 := by
  have t := FuelingsValues.a_total_is_of_one_category_and_unit l c u n h
  refine ⟨t.1, t.2, fun a ha f hf additive => Decidable.byContradiction fun fuel => ?_⟩
  rw [FuelingsValues.an_additive_never_adds_to_a_fuel l a f ha hf additive fuel] at h
  simp at h

/-- The order in which the fuelings are listed changes no total. -/
@[rule "B-BR-EMP-143"]
theorem the_order_of_the_list_changes_no_total (l m : List Item) (same : l.Perm m) :
    together l = together m ∧ byProduct l = byProduct m := by
  have sums : ∀ {a b : List Item}, a.Perm b → amounts a = amounts b := by
    intro a b p
    simp only [amounts]
    induction p with
    | nil => rfl
    | cons _ _ ih => simp only [List.map_cons, List.sum_cons, ih]
    | swap _ _ _ => simp only [List.map_cons, List.sum_cons]; omega
    | trans _ _ x y => exact x.trans y
  constructor
  · have one : ∀ {l m : List Item}, l.Perm m → ∀ c u n, together l = some (c, u, n) → together m = some (c, u, n) := by
      intro l m same c u n h
      have t := FuelingsValues.a_total_is_of_one_category_and_unit l c u n h
      cases m with
      | nil => have := same.eq_nil; subst this; simp [together] at h
      | cons first rest =>
        have f := t.2 first (same.mem_iff.mpr List.mem_cons_self)
        have all : (first :: rest).all (fun i => decide (i.1.category = c ∧ i.1.unit = u)) = true :=
          List.all_eq_true.mpr fun i hi => by simpa using t.2 i (same.mem_iff.mpr hi)
        simp only [together, f, all, ↓reduceIte, t.1, sums same]
    cases a : together l with
    | some x => obtain ⟨c, u, n⟩ := x; exact (one same c u n a).symm
    | none => cases b : together m with
      | none => rfl
      | some x => obtain ⟨c, u, n⟩ := x; rw [one same.symm c u n b] at a; simp at a
  · unfold byProduct
    congr 1
    funext p
    have f := same.filter fun i => decide (i.1 = p)
    have empty : (l.filter fun i => decide (i.1 = p)) = [] ↔ (m.filter fun i => decide (i.1 = p)) = [] :=
      ⟨fun e => by rw [e] at f; exact f.symm.eq_nil, fun e => by rw [e] at f; exact f.eq_nil⟩
    simp only [empty, sums f]

/-! ### Cases for the code -/

def orNull {α : Type} (f : α → Json) : Option α → Json
  | none => Json.null
  | some a => f a

def catalogCases : Array Json :=
  let codes := Product.all.map Product.code ++ ["", "LPG_P13", "diesel_s10", "DIESEL_S10 ", " CNG", "GASOLINE",
    "GASOLINE_PREMIUM",
    "GLP", "ARLA32", "ARLA-32"]
  (codes.map fun (code : String) => vector (Json.mkObj [("code", code)]) (match lookup code with
    | none => "UNKNOWN"
    | some p => Json.str s!"{p.code} {p.category} {p.unit} {storage p} {family p}")).toArray

def amountCase (w : Written) (priceRuns : Option Runs := none) : Json :=
  let w := { w with priceText := priceRuns.map text }
  vector (Json.mkObj [("paid", w.paid), ("discount", orNull Json.str w.discount), ("price", orNull Json.str w.price),
      ("priceText", orNull runsJson priceRuns)])
    (match record w with
      | none => Json.mkObj [("answer", "INVALID")]
      | some r => Json.mkObj [("answer", "OK"), ("paid", r.paid), ("discount", toJson r.discount), ("price",
        toJson r.price)])

def amountCases : Array Json :=
  let wrong := ["", "-1", "+1", "01", "1.0", "1,00", " 1", "1 ", "1e3", "R$ 10", "1000000000001"]
  ((["0", "1", "97350", "1000000000000"] ++ wrong).map (fun paid => amountCase { paid })
    ++ (["0", "1", "1000000000000"] ++ wrong).map (fun d => amountCase { paid := "97350", discount := some d })
    ++ (["0", "1", "6490", "1000000",
      "1000001"] ++ wrong).map (fun p => amountCase { paid := "97350", price := some p })
    -- A price that does not agree with the paid total changes nothing.
    ++ [amountCase { paid := "97350", discount := some "97351", price := some "1" }]
    ++ ([[], [(.space, 2)], [(.letter, 2)], [(.letter, 900)], [(.control, 1)], [(.broken, 1)]] : List Runs).map
      (fun t => amountCase { paid := "97350" } (some t))).toArray

def Declaration.json (d : Declaration) : Json :=
  Json.mkObj [("at", toJson d.at_), ("zoneKnown", d.zoneKnown), ("offset", toJson d.offset)]

def timeCases : Array Json :=
  let base : Declaration := { at_ := 1796000000, offset := -14400 }
  let all : List Declaration := [base, { base with zoneKnown := false }]
    ++ ([-62135596801, -62135596800, 0, 253402300799, 253402300800] : List Int).map ({ base with at_ := · })
    ++ ([-64801, -64800, 0, 50400, 64800, 64801] : List Int).map ({ base with offset := · })
  (all.flatMap fun d => ([(1796000100, true), (0, true), (-62135596800, true), (-62135596801, true), (253402300800,
    true),
      (1796000100, false)] : List (Int × Bool)).map fun r =>
    vector (Json.mkObj [("declared", d.json), ("received", toJson r.1), ("organizationZone", r.2)])
      (Json.mkObj [("offline", (declare d).isSome), ("server", (capture d r.1 r.2).isSome)])).toArray

def Ref.json (r : Ref) : Json := Json.mkObj [("org", r.org), ("id", r.id), ("known", r.known)]

def Draft.json (d : Draft) (name : Runs) : Json :=
  let (observed, reading) := match d.observation with
    | .reading a => ("READING", a.json) | .missing => ("MISSING", Json.null) | .nothing => ("NOTHING", Json.null)
  let (place, there) := match d.place with
    | none => ("", Json.null) | some (.station k) => ("CATALOG_STATION", ({ known := k } : Ref).json)
    | some (.supplier r) => ("ORG_SUPPLIER", r.json) | some (.ownTank r) => ("INTERNAL_TANK", r.json)
    | some (.named _) => ("NOT_FOUND", Json.null)
  Json.mkObj [("reference", d.reference.json), ("responsible", d.responsible.json), ("author", d.author.json),
    ("asset", d.asset.json), ("declared", orNull Declaration.json d.declared), ("quantity", d.quantity),
    ("amounts", d.amounts), ("fill", d.fill), ("payer", d.payer), ("payment", d.payment),
    ("origin", orNull Json.str d.origin), ("observed", observed), ("reading", reading), ("tank",
      orNull Ref.json d.tank),
    ("group", orNull Ref.json d.group), ("trip", orNull Ref.json d.trip), ("supplier", orNull Ref.json d.supplier),
    ("place", place), ("placeRef", there), ("placeName", runsJson name)]

def draftCase (d : Draft) (name : Runs := []) : Json :=
  let d := if d.place = some (.named []) then { d with place := some (.named (text name)) } else d
  vector (d.json name) (match ready 1 d with | none => Json.str s!"OK {effective d.fill}" | some e => Json.str e.code)

def draftCases : Array Json :=
  let refs : List Ref := [⟨1, 1, true⟩, ⟨1, 2, true⟩, ⟨2, 1, true⟩, ⟨1, 1, false⟩]
  let full : Draft := { trip := some {}, supplier := some ⟨1, 5, true⟩, place := some (.supplier ⟨1, 5, true⟩),
                        tank := some {}, observation := .reading {}, origin := some "APP" }
  (refs.flatMap (fun r => [draftCase { reference := r }, draftCase { responsible := r }, draftCase { author := r },
      draftCase { asset := r }, draftCase { observation := .reading r }, draftCase { tank := some r },
      draftCase { group := some r }, draftCase { trip := some r }, draftCase { supplier := some r },
      draftCase { place := some (.supplier r) }, draftCase { place := some (.ownTank r) },
      draftCase { supplier := some r, place := some (.supplier ⟨1, 9, true⟩) }])
    ++ [ draftCase full, draftCase { full with place := none }, draftCase { full with supplier := none },
      draftCase { full with place := some (.supplier ⟨1, 6, true⟩) }, draftCase { full with trip := none },
      draftCase { full with group := some {} }, draftCase { place := some (.station true) },
      draftCase { place := some (.station false) }, draftCase { declared := none }, draftCase { quantity := false },
      draftCase { amounts := false }, draftCase { observation := .nothing },
      draftCase { declared := some { at_ := 0, zoneKnown := false } },
      draftCase { declared := some { at_ := 0, offset := 64801 } } ]
    ++ ["FULL", "PARTIAL", "UNKNOWN", "", "full", "EMPTY"].map (fun fill => draftCase { fill })
    ++ ["COMPANY", "EMPLOYEE", "", "DRIVER", "company"].map (fun payer => draftCase { payer })
    ++ (payments ++ ["", "pix", "CHEQUE"]).map (fun payment => draftCase { payment })
    ++ (origins ++ ["", "app", "WEB"]).map (fun o => draftCase { origin := some o })
    ++ ([[(.letter, 3)], [], [(.space, 3)], [(.letter, 2000)], [(.letter, 1), (.control, 1)], [(.letter, 1), (.broken,
      1)],
        [(.wide, 1)]] : List Runs).map (fun n => draftCase { place := some (.named []) } n)).toArray

def issuerCases : Array Json :=
  let one (r : Ref) (revision : Int) (name : Runs) : Json :=
    vector (Json.mkObj [("document", r.json), ("revision", toJson revision), ("name", runsJson name)])
      (match issuer 1 r revision (text name) with | none => "OK" | some e => Json.str e.code)
  let good : Runs := [(.letter, 4)]
  (([-1, 0, 1, 2] : List Int).map (fun n => one {} n good)
    ++ [one { org := 2 } 1 good, one { known := false } 1 good, one { org := 2 } 0 [], one {} 1 [], one {} 1 [(.space,
      1)],
      one {} 1 [(.letter, 900)], one {} 1 [(.letter, 1), (.control, 1)], one {} 1 [(.broken, 1)]]).toArray

def totalCases : Array Json :=
  let most := FuelingsValues.maxQuantity
  let lists : List (List Item) := [[], [(.dieselS10, 40000), (.arla32, 9000)], [(.arla32, 9000), (.dieselS10, 40000)],
    [(.dieselS10, 40000), (.dieselS500, 250), (.dieselS10, 7)], [(.dieselS10, 7), (.dieselS10, 40000), (.dieselS500,
      250)],
    [(.cng, 5), (.electricity, 6)], [(.cng, 5), (.cng, 6)], [(.ethanol, 5), (.cng, 6), (.arla32, 7)],
    [(.arla32, 1), (.arla32, 2)], List.replicate 12 (.gasolineRegular, most)]
    ++ Product.all.map fun p => [(p, 40000), (.ethanol, 1)]
  (lists.map fun l => vector
    (Json.arr (l.map fun i => Json.mkObj [("product", i.1.code), ("amount", toJson i.2)]).toArray)
    (Json.mkObj [("products", toJson ((byProduct l).map fun i => s!"{i.1.code} {i.2}")),
      ("total", match together l with | none => "NONE" | some (c, u, n) => Json.str s!"{c} {u} {n}")])).toArray

def vectors : List Vectors :=
  [ ⟨"emp1/fueling-catalog", ["B-BR-EMP-137"], catalogCases⟩, ⟨"emp1/fueling-amounts", ["B-BR-EMP-139"], amountCases⟩,
    ⟨"emp1/fueling-time", ["B-BR-EMP-140"], timeCases⟩,
    ⟨"emp1/fueling-candidate", ["B-BR-EMP-138", "B-BR-EMP-141", "B-BR-EMP-142"], draftCases⟩,
    ⟨"emp1/fueling-issuer", ["B-BR-EMP-142"], issuerCases⟩, ⟨"emp1/fueling-total", ["B-BR-EMP-143"], totalCases⟩ ]

end Abastevo.Emp1Fueling

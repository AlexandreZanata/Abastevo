import Abastevo.Kernel.Contract

/-! Fiscal: the shape of a posting, the day of a fact and the expense breakdown (`docs/enterprise/fiscal/ledger.md`,
`corrections.md`, `workspace.md`; `internal/modules/fiscalissuance/application/{service,expenses}.go`). The company, the
record that a command points to and the balance come later, under the lock. A commercial document has its own model. -/

namespace Abastevo.Fis1Entry

open Lean

def maxQuantity : Int := 1000000000
def maxValue : Int := 1000000000000
def maxRevision : Int := 2 ^ 53 - 1

/-- A text field: not sent, well formed (two different values are enough) or malformed. -/
inductive Text | none | first | second | bad
  deriving DecidableEq, Repr

namespace Text
def code : Text → String | none => "" | first => "first" | second => "second" | bad => "bad"
abbrev good (t : Text) : Prop := t = first ∨ t = second
end Text

structure Day where
  y : Nat
  m : Nat
  d : Nat
  deriving DecidableEq, Repr

namespace Day
def leap (y : Nat) : Bool := (y % 4 == 0 && y % 100 != 0) || y % 400 == 0
def last (y m : Nat) : Nat :=
  if m = 2 then (if leap y then 29 else 28) else if m = 4 ∨ m = 6 ∨ m = 9 ∨ m = 11 then 30 else 31
abbrev real (a : Day) : Prop := 1 ≤ a.m ∧ a.m ≤ 12 ∧ 1 ≤ a.d ∧ a.d ≤ last a.y a.m
/-- The order of the text YYYY-MM-DD. -/
def key (a : Day) : Nat := a.y * 10000 + a.m * 100 + a.d
end Day

inductive Kind
  | purchase | sale | service | withdrawal | count | expense | giveBack | reversal | correction | transfer
  | opening | openingReceivable | openingPayable | openingCash | customerReturn | supplierReturn | unknown
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [.purchase, .sale, .service, .withdrawal, .count, .expense, .giveBack, .reversal, .correction,
  .transfer, .opening, .openingReceivable, .openingPayable, .openingCash, .customerReturn, .supplierReturn, .unknown]
def code : Kind → String
  | purchase => "PURCHASE" | sale => "SALE" | service => "SERVICE" | withdrawal => "WITHDRAWAL" | count => "COUNT"
  | expense => "EXPENSE" | giveBack => "RETURN" | reversal => "REVERSAL" | correction => "CORRECTION"
  | transfer => "TRANSFER" | opening => "OPENING" | openingReceivable => "OPENING_RECEIVABLE"
  | openingPayable => "OPENING_PAYABLE" | openingCash => "OPENING_CASH" | customerReturn => "CUSTOMER_RETURN"
  | supplierReturn => "SUPPLIER_RETURN" | unknown => "ISSUE"
end Kind

def categories : List String :=
  ["RENT", "UTILITIES", "PAYROLL", "TAXES", "SERVICES", "MAINTENANCE", "TRANSPORT", "OTHER"]

/-- Every field of a posting; `none` is a field that was not sent, which differs from zero. -/
structure Input where
  kind : Kind
  sku : Text := .none
  unit : String := ""
  quantity : Option Int := none
  amount : Option Int := none
  original : Text := .none
  revision : Option Int := none
  category : String := ""
  corrects : Text := .none
  quantityDelta : Option Int := none
  valueDelta : Option Int := none
  day : Option Day := none
  acquiredQuantity : Option Int := none
  acquiredValue : Option Int := none
  place : Text := .none
  destination : Text := .none
  deriving DecidableEq, Repr

abbrev within (n : Option Int) (low high : Int) : Prop := ∃ x ∈ n, low ≤ x ∧ x ≤ high

/-- The fields that only a correction or a return by quantity uses. -/
abbrev Input.plain (i : Input) : Prop :=
  i.corrects = .none ∧ i.quantityDelta = none ∧ i.valueDelta = none ∧ i.acquiredQuantity = none ∧ i.acquiredValue = none

abbrev Input.reviewOk (i : Input) : Prop :=
  (i.acquiredQuantity = none ∧ i.acquiredValue = none) ∨
    (within i.acquiredQuantity 1 maxQuantity ∧ within i.acquiredValue 1 maxValue)

abbrev Input.correctionOk (i : Input) : Prop :=
  i.reviewOk ∧ i.kind = .correction ∧ i.corrects.good ∧ i.quantityDelta ≠ none ∧ i.valueDelta ≠ none ∧
    within i.revision 1 maxRevision ∧ i.sku = .none ∧ i.unit = "" ∧ i.quantity = none ∧ i.amount = none ∧
    i.original = .none ∧ i.category = ""

abbrev Input.transferOk (i : Input) : Prop :=
  i.kind = .transfer ∧ i.place ≠ .none ∧ i.destination ≠ .none ∧ i.destination ≠ i.place ∧ i.sku.good ∧
    within i.quantity 1 maxQuantity ∧ within i.revision 1 maxRevision ∧ i.unit = "" ∧ i.amount = none ∧
    i.original = .none ∧ i.category = "" ∧ i.plain

abbrev Input.returnOk (i : Input) : Prop :=
  i.corrects.good ∧ within i.quantity 1 maxQuantity ∧ within i.revision 1 maxRevision ∧ i.unit = "" ∧ i.sku = .none ∧
    i.original = .none ∧ i.amount = none ∧ i.category = "" ∧ i.quantityDelta = none ∧ i.valueDelta = none ∧
    i.acquiredQuantity = none ∧ i.acquiredValue = none

abbrev Input.stock (i : Input) : Prop :=
  i.sku.good ∧ ["UN", "KG", "L", "M"].contains i.unit = true ∧ i.quantity ≠ none ∧ i.original = .none

abbrev Input.bare (i : Input) : Prop := i.sku = .none ∧ i.unit = "" ∧ i.quantity = none

/-- What each ordinary kind needs, and what it does not accept. -/
def Input.kindOk (i : Input) : Prop :=
  match i.kind with
  | .purchase | .sale | .opening => i.stock ∧ i.amount ≠ none
  | .withdrawal => i.stock ∧ i.amount = none
  | .count => i.stock ∧ within i.revision 0 maxRevision
  | .reversal | .giveBack => i.bare ∧ i.amount = none ∧ i.original.good
  | .expense | .service | .openingReceivable | .openingPayable | .openingCash =>
    i.bare ∧ i.amount ≠ none ∧ i.original = .none
  | _ => False

instance (i : Input) : Decidable i.kindOk := by unfold Input.kindOk; split <;> infer_instance

abbrev Input.dayOk (i : Input) : Prop := ∀ d ∈ i.day, d.real

/-- `Input.Valid`, without a commercial document. -/
def Input.valid (i : Input) : Bool :=
  if ¬i.dayOk ∨ i.place = .bad ∨ i.destination = .bad then false
  else if i.kind = .transfer ∨ i.destination ≠ .none then decide i.transferOk
  else if i.kind = .customerReturn ∨ i.kind = .supplierReturn then decide i.returnOk
  else if i.kind = .correction ∨ ¬i.plain then decide i.correctionOk
  else if i.category ≠ "" ∧ (i.kind ≠ .expense ∨ categories.contains i.category = false) then false
  else if i.kind ≠ .count ∧ i.revision ≠ none then false
  else decide i.kindOk

/-- `Input.Reviewed`: is the purchase still what the operator saw? -/
def Input.reviewed (i : Input) (quantity value : Int) : Bool :=
  decide (i.acquiredQuantity = none) || decide (i.acquiredValue = none) ||
    (decide (i.acquiredQuantity = some quantity) && decide (i.acquiredValue = some value))

inductive When | ok | afterToday | tooEarly
  deriving DecidableEq, Repr

/-- `CheckOccurrence`; without a record to depend on there is no floor. -/
def occurrence (day : Day) (floor : Option Day) (today : Day) : When :=
  if today.key < day.key then .afterToday
  else if day.key < max ((floor.map Day.key).getD 0) 20000101 then .tooEarly else .ok

/-! ### What each kind accepts -/

theorem valid_of (i : Input) (h : i.valid = true) :
    i.dayOk ∧ i.place ≠ .bad ∧
      ((i.kind = .transfer ∧ i.transferOk) ∨ ((i.kind = .customerReturn ∨ i.kind = .supplierReturn) ∧ i.returnOk) ∨
        i.correctionOk ∨ (i.kind ≠ .correction ∧ i.plain ∧ i.destination = .none ∧ i.kindOk ∧
          (i.category ≠ "" → i.kind = .expense ∧ i.category ∈ categories) ∧
              (i.revision ≠ none → i.kind = .count))) := by
  unfold Input.valid at h
  split at h
  · cases h
  · rename_i x
    simp only [not_or, Classical.not_not] at x
    refine ⟨x.1, x.2.1, ?_⟩
    split at h
    · have t := of_decide_eq_true h; exact .inl ⟨t.1, t⟩
    · rename_i a
      split at h
      · rename_i k; exact .inr (.inl ⟨k, of_decide_eq_true h⟩)
      · split at h
        · exact .inr (.inr (.inl (of_decide_eq_true h)))
        · rename_i b
          split at h
          · cases h
          · rename_i c
            split at h
            · cases h
            · rename_i d
              refine .inr (.inr (.inr ⟨fun k => b (.inl k), ?_, ?_, of_decide_eq_true h, fun k => ?_, fun k => ?_⟩))
              · exact Classical.not_not.1 fun k => b (.inr k)
              · exact Classical.not_not.1 fun k => a (.inr k)
              · refine ⟨Classical.not_not.1 fun e => c ⟨k, .inl e⟩, ?_⟩
                have : categories.contains i.category = true := by
                  cases e : categories.contains i.category
                  · exact absurd ⟨k, .inr e⟩ c
                  · rfl
                simpa using this
              · exact Classical.not_not.1 fun e => d ⟨e, k⟩

/-- A full return and a reversal name one original entry and carry nothing else: no item, quantity or amount can be
sent with them, so only the stored values are used. -/
@[rule "B-BR-FIS-003" "B-BR-FIS-LED-004"]
theorem a_compensation_sends_no_value (i : Input) (h : i.valid = true) (k : i.kind = .reversal ∨ i.kind = .giveBack) :
    i.original.good ∧ i.amount = none ∧ i.quantity = none ∧ i.sku = .none ∧ i.unit = "" ∧ i.corrects = .none ∧
      i.quantityDelta = none ∧ i.valueDelta = none := by
  obtain ⟨_, _, c | c | c | c⟩ := valid_of i h
  · rcases k with k | k <;> simp [k] at c
  · rcases k with k | k <;> simp [k] at c
  · rcases k with k | k <;> (have := c.2.1; simp [k] at this)
  · obtain ⟨_, plain, _, ok, _⟩ := c
    rcases k with k | k <;> (simp only [Input.kindOk, k] at ok; exact ⟨ok.2.2, ok.2.1, ok.1.2.2, ok.1.1, ok.1.2.1,
        plain.1, plain.2.1, plain.2.2.1⟩)

/-- A count without a measured quantity, or without the revision that was measured,
    is refused; zero is a measurement. -/
@[rule "B-BR-FIS-LED-003"]
theorem a_count_needs_its_measurement (i : Input) (h : i.valid = true) (k : i.kind = .count) :
    i.quantity ≠ none ∧ (∃ r ∈ i.revision, 0 ≤ r ∧ r ≤ maxRevision) ∧ i.sku.good := by
  obtain ⟨_, _, c | c | c | c⟩ := valid_of i h
  · simp [k] at c
  · simp [k] at c
  · have := c.2.1; simp [k] at this
  · obtain ⟨_, _, _, ok, _⟩ := c
    simp only [Input.kindOk, k] at ok
    exact ⟨ok.1.2.2.1, ok.2, ok.1.1⟩

/-- A service and an expense carry one amount and no merchandise. -/
@[rule "B-BR-FIS-LED-005"]
theorem a_service_has_no_merchandise (i : Input) (h : i.valid = true) (k : i.kind = .service ∨ i.kind = .expense) :
    i.sku = .none ∧ i.unit = "" ∧ i.quantity = none ∧ i.amount ≠ none ∧ i.original = .none := by
  obtain ⟨_, _, c | c | c | c⟩ := valid_of i h
  · rcases k with k | k <;> simp [k] at c
  · rcases k with k | k <;> simp [k] at c
  · rcases k with k | k <;> (have := c.2.1; simp [k] at this)
  · obtain ⟨_, _, _, ok, _⟩ := c
    rcases k with k | k <;> (simp only [Input.kindOk, k] at ok; exact ⟨ok.1.1, ok.1.2.1, ok.1.2.2, ok.2.1, ok.2.2⟩)

/-- A purchase correction names the purchase, both signed differences and the reviewed stock revision. The reviewed
state of the purchase comes whole or not at all, and both parts of it are positive. -/
@[rule "B-BR-FIS-130"]
theorem a_correction_says_what_was_reviewed (i : Input) (h : i.valid = true) (k : i.kind = .correction) :
    i.corrects.good ∧ i.quantityDelta ≠ none ∧ i.valueDelta ≠ none ∧ (∃ r ∈ i.revision, 1 ≤ r ∧ r ≤ maxRevision) ∧
      (i.acquiredQuantity = none ↔ i.acquiredValue = none) ∧ (∀ q ∈ i.acquiredQuantity, 0 < q) ∧
      (∀ v ∈ i.acquiredValue, 0 < v) := by
  obtain ⟨_, _, c | c | c | c⟩ := valid_of i h
  · simp [k] at c
  · simp [k] at c
  · obtain ⟨review, _, named, dq, dv, revision, _⟩ := c
    refine ⟨named, dq, dv, revision, ?_⟩
    rcases review with ⟨a, b⟩ | ⟨⟨q, hq, a, _⟩, ⟨v, hv, b, _⟩⟩
    · simp [a, b]
    · simp only [Option.mem_def] at hq hv
      rw [hq, hv]
      refine ⟨by simp, ?_, ?_⟩ <;> (intro x hx; simp only [Option.mem_def, Option.some.injEq] at hx; omega)
  · exact absurd k c.1

/-- When the operator sent the state of the purchase, any other state in force refuses the correction. -/
@[rule "B-BR-FIS-130"]
theorem a_changed_purchase_is_noticed (i : Input) (q v quantity value : Int) (hq : i.acquiredQuantity = some q)
    (hv : i.acquiredValue = some v) : i.reviewed quantity value = true ↔ q = quantity ∧ v = value := by
  simp [Input.reviewed, hq, hv]

/-- An opening carries its own amount; the opening of an item also names the item, its unit and the quantity held. -/
@[rule "B-BR-FIS-141"]
theorem an_opening_says_what_was_held (i : Input) (h : i.valid = true) (k : i.kind = .opening) :
    i.sku.good ∧ i.unit ∈ ["UN", "KG", "L", "M"] ∧ i.quantity ≠ none ∧ i.amount ≠ none ∧ i.original = .none := by
  obtain ⟨_, _, c | c | c | c⟩ := valid_of i h
  · simp [k] at c
  · simp [k] at c
  · have := c.2.1; simp [k] at this
  · obtain ⟨_, _, _, ok, _⟩ := c
    simp only [Input.kindOk, k] at ok
    exact ⟨ok.1.1, by simpa using ok.1.2.1, ok.1.2.2.1, ok.2, ok.1.2.2.2⟩

/-! ### Day of the fact (B-BR-FIS-145) -/

/-- A declared day is a real calendar day. -/
@[rule "B-BR-FIS-145"]
theorem a_declared_day_exists (i : Input) (h : i.valid = true) (d : Day) (k : i.day = some d) : d.real :=
  (valid_of i h).1 d (by simp [k])

/-- The day goes from the first day of 2000, or from the day of the record it depends on, to today in the company. -/
@[rule "B-BR-FIS-145"]
theorem a_fact_stays_between_its_record_and_today (day : Day) (floor : Option Day) (today : Day) :
    (occurrence day floor today = .ok ↔
      day.key ≤ today.key ∧ 20000101 ≤ day.key ∧ ∀ f ∈ floor, f.key ≤ day.key) ∧
      (occurrence day floor today = .afterToday ↔ today.key < day.key) := by
  unfold occurrence
  cases floor with
  | none => simp only [Option.map_none, Option.getD_none]; repeat' split
            all_goals simp; try omega
  | some f => simp only [Option.map_some, Option.getD_some]; repeat' split
              all_goals simp; try omega

/-! ### Expense categories (B-BR-FIS-045) -/

/-- Only an expense has a category, and only one of the eight that a person can choose. -/
@[rule "B-BR-FIS-045"]
theorem only_an_expense_has_a_category (i : Input) (h : i.valid = true) (k : i.category ≠ "") :
    i.kind = .expense ∧ i.category ∈ categories := by
  obtain ⟨_, _, c | c | c | c⟩ := valid_of i h
  · exact absurd c.2.2.2.2.2.2.2.2.2.2.2.1 k
  · exact absurd c.2.2.2.2.2.2.2.2.1 k
  · exact absurd c.2.2.2.2.2.2.2.2.2.2.2 k
  · exact c.2.2.2.2.1 k

structure Row where
  category : String
  charges : Int
  reversed : Int
  net : Int
  deriving DecidableEq, Repr

/-- The categories of a report: the eight of a person and the two that are derived. -/
def reported : List String := categories ++ ["STOCK_CONSUMPTION", "UNCLASSIFIED"]

def rowsOk (after : String) (sum : Int) : List Row → Option Int
  | [] => some sum
  | r :: rest =>
    if ¬after < r.category ∨ reported.contains r.category = false ∨ r.charges < 0 ∨ r.reversed < 0 ∨
        r.charges - r.reversed ≠ r.net then none
    else rowsOk r.category (sum + r.net) rest

/-- `Report.ExpensesReconcile`; `none` is a report without the breakdown. -/
def reconciles (rows : Option (List Row)) (expense : Int) : Bool :=
  match rows with
  | none => false
  | some rows => decide (rowsOk "" 0 rows = some expense)

theorem rowsOk_ok {rows : List Row} : ∀ {after : String} {sum total : Int}, rowsOk after sum rows = some total →
    total = sum + (rows.map (·.net)).sum ∧
      ∀ r ∈ rows, r.category ∈ reported ∧ 0 ≤ r.charges ∧ 0 ≤ r.reversed ∧ r.net = r.charges - r.reversed := by
  induction rows with
  | nil => intro after sum total h; simp only [rowsOk, Option.some.injEq] at h; simp [h]
  | cons r rest ih =>
    intro after sum total h
    simp only [rowsOk] at h
    split at h
    · cases h
    · rename_i x
      simp only [not_or, Bool.not_eq_false, List.contains_eq_mem, decide_eq_true_eq] at x
      obtain ⟨a, b⟩ := ih h
      refine ⟨by simp only [List.map_cons, List.sum_cons]; omega, fun one m => ?_⟩
      rcases List.mem_cons.1 m with e | m
      · subst e; exact ⟨x.2.1, by omega, by omega, by omega⟩
      · exact b one m

/-- A breakdown is shown only when it explains the month whole: the nets of its categories add up to the expense of
the report, and each net is what was charged less what was undone. -/
@[rule "B-BR-FIS-045"]
theorem the_breakdown_explains_the_whole_expense (rows : Option (List Row)) (expense : Int)
    (h : reconciles rows expense = true) :
    ∃ list, rows = some list ∧ (list.map (·.net)).sum = expense ∧
      ∀ r ∈ list, r.category ∈ reported ∧ r.net = r.charges - r.reversed := by
  unfold reconciles at h
  split at h
  · cases h
  · rename_i list
    obtain ⟨a, b⟩ := rowsOk_ok (of_decide_eq_true h)
    exact ⟨list, rfl, by omega, fun r m => ⟨(b r m).1, (b r m).2.2.2⟩⟩

/-! ### Cases for the code -/

def number (n : Option Int) : Json := n.elim Json.null fun n => toJson n
def dayJson (d : Option Day) : Json := d.elim Json.null fun d => toJson [d.y, d.m, d.d]

def inputJson (i : Input) : Json := Json.mkObj [("kind", i.kind.code), ("sku", i.sku.code), ("unit", i.unit),
  ("quantity", number i.quantity), ("amount", number i.amount), ("original", i.original.code),
  ("revision", number i.revision), ("category", i.category), ("corrects", i.corrects.code),
  ("quantity_delta", number i.quantityDelta), ("value_delta", number i.valueDelta), ("day", dayJson i.day),
  ("acquired_quantity", number i.acquiredQuantity), ("acquired_value", number i.acquiredValue),
  ("place", i.place.code), ("destination", i.destination.code)]

/-- One accepted command of each kind. -/
def sample (k : Kind) : Input :=
  match k with
  | .purchase | .sale | .opening => { kind := k, sku := .first, unit := "UN", quantity := some 5, amount := some 9 }
  | .withdrawal => { kind := k, sku := .first, unit := "KG", quantity := some 5 }
  | .count => { kind := k, sku := .first, unit := "L", quantity := some 0, revision := some 0 }
  | .reversal | .giveBack => { kind := k, original := .first }
  | .correction => { kind := k, corrects := .first, quantityDelta := some 0, valueDelta := some (-3),
                     revision := some 2 }
  | .customerReturn | .supplierReturn => { kind := k, corrects := .first, quantity := some 5, revision := some 2 }
  | .transfer => { kind := k, sku := .first, quantity := some 5, revision := some 2, place := .first,
                   destination := .second }
  | _ => { kind := k, amount := some 9 }

/-- The same command with one field more, less or out of its limits. -/
def changed (i : Input) : List Input :=
  [ i, { i with sku := .none }, { i with sku := .second }, { i with sku := .bad }, { i with unit := "" },
      { i with unit := "M" },
    { i with quantity := none }, { i with quantity := some 0 }, { i with amount := none }, { i with amount := some 0 },
    { i with original := .none }, { i with original := .second }, { i with revision := none },
        { i with revision := some 0 },
    { i with revision := some 1 }, { i with corrects := .none }, { i with corrects := .second },
        { i with quantityDelta := some 1 },
    { i with valueDelta := none }, { i with category := "RENT" }, { i with place := .second },
        { i with destination := .first },
    { i with destination := .none } ]

def shapeCases : List Json :=
  let one (i : Input) : Json := vector (inputJson i) i.valid
  let c := sample .correction
  let e := sample .expense
  let r := sample .customerReturn
  let t := sample .transfer
  Kind.all.flatMap (fun k => (changed (sample k)).map one) ++
  (categories ++ ["rent", "STOCK_CONSUMPTION", "UNCLASSIFIED", "FUEL"]).map (fun s => one { e with category := s }) ++
  ([ { c with acquiredQuantity := some 1, acquiredValue := some 1 }, { c with acquiredQuantity := some 1 },
      { c with acquiredValue := some 1 },
     { c with acquiredQuantity := some 0, acquiredValue := some 1 },
         { c with acquiredQuantity := some 1, acquiredValue := some 0 },
     { c with acquiredQuantity := some maxQuantity, acquiredValue := some maxValue },
     { c with acquiredQuantity := some (maxQuantity + 1), acquiredValue := some 1 },
     { c with acquiredQuantity := some 1, acquiredValue := some (maxValue + 1) }, { c with corrects := .bad },
     { c with revision := some maxRevision }, { c with revision := some (maxRevision + 1) },
         { c with revision := some (-1) },
     { r with quantity := some maxQuantity }, { r with quantity := some (maxQuantity + 1) },
         { r with revision := some (maxRevision + 1) },
     { t with quantity := some (maxQuantity + 1) }, { t with place := .none }, { t with destination := .first },
         { t with place := .bad },
     { t with destination := .bad }, { e with place := .bad }, { sample .reversal with original := .bad },
     { sample .count with revision := some (-1) }, { sample .count with revision := some maxRevision },
     { sample .count with revision := some (maxRevision + 1) }, { sample .purchase with unit := "UNK" },
     { sample .purchase with acquiredQuantity := some 1, acquiredValue := some 1 } ] : List Input).map one ++
  ([⟨2026, 2, 28⟩, ⟨2026, 2, 29⟩, ⟨2028, 2, 29⟩, ⟨2026, 13, 1⟩, ⟨2026, 0, 1⟩, ⟨2026, 4, 31⟩, ⟨2026, 1, 0⟩,
      ⟨1999, 12, 31⟩] : List Day).map
    fun d => one { e with day := some d }

def reviewedCases : List Json :=
  ([(none, none), (some 5, some 9), (some 5, some 8), (some 4, some 9), (some 5, none),
      (none, some 9)] : List (Option Int × Option Int)).map
    fun ((q, v) : Option Int × Option Int) =>
      vector (Json.mkObj [("acquired_quantity", number q), ("acquired_value", number v), ("quantity", 5), ("value", 9)])
        ({ sample .correction with acquiredQuantity := q, acquiredValue := v }.reviewed 5 9)

def occurrenceCases : List Json :=
  let today : Day := ⟨2026, 3, 1⟩
  let one (day : Day) (floor : Option Day) (today : Day) : Json :=
    vector (Json.mkObj [("day", dayJson (some day)), ("floor", dayJson floor), ("today", dayJson (some today))])
      (match occurrence day floor today with | .ok => "" | .afterToday => "AFTER_TODAY" | .tooEarly => "TOO_EARLY")
  ([⟨2026, 3, 2⟩, ⟨2026, 3, 1⟩, ⟨2026, 2, 28⟩, ⟨2026, 2, 10⟩, ⟨2026, 2, 9⟩, ⟨2000, 1, 1⟩, ⟨1999, 12, 31⟩,
      ⟨2027, 1, 1⟩] : List Day).flatMap
    (fun d => [one d none today, one d (some ⟨2026, 2, 10⟩) today, one d (some ⟨1998, 5, 5⟩) today]) ++
  [one ⟨1999, 12, 31⟩ none ⟨1999, 12, 31⟩, one ⟨2026, 3, 1⟩ (some ⟨2026, 3, 2⟩) today,
      one ⟨2026, 3, 2⟩ (some ⟨2026, 3, 3⟩) today]

def breakdownCases : List Json :=
  let rent : Row := ⟨"RENT", 50, 20, 30⟩
  let stock : Row := ⟨"STOCK_CONSUMPTION", 5, 0, 5⟩
  let runs : List (Option (List Row) × Int) :=
    [ (none, 0), (some [], 0), (some [], 1), (some [rent], 30), (some [rent], 29), (some [rent, stock], 35),
        (some [stock, rent], 35),
      (some [rent, rent], 60), (some [rent, stock], 30), (some [⟨"OTHER", 1, 4, -3⟩, rent], 27),
          (some [⟨"FUEL", 1, 0, 1⟩], 1),
      (some [⟨"", 1, 0, 1⟩], 1), (some [⟨"RENT", 50, 20, 31⟩], 31), (some [⟨"RENT", -5, 0, -5⟩], -5),
          (some [⟨"RENT", 0, -5, 5⟩], 5),
      (some [⟨"UNCLASSIFIED", 7, 7, 0⟩], 0), (some [rent, stock, ⟨"UNCLASSIFIED", 7, 0, 7⟩], 42) ]
  runs.map fun ((rows, expense) : Option (List Row) × Int) =>
    vector (Json.mkObj [("rows", rows.elim Json.null fun rows => toJson (rows.map fun r =>
      Json.mkObj [("category", r.category), ("n", toJson [r.charges, r.reversed, r.net])])), ("expense", expense)])
      (reconciles rows expense)

def vectors : List Vectors :=
  [ ⟨"fis1/entry-shape", ["B-BR-FIS-003", "B-BR-FIS-009", "B-BR-FIS-045", "B-BR-FIS-130", "B-BR-FIS-141",
      "B-BR-FIS-145",
      "B-BR-FIS-LED-003", "B-BR-FIS-LED-005"], shapeCases.toArray⟩,
    ⟨"fis1/entry-reviewed", ["B-BR-FIS-130"], reviewedCases.toArray⟩,
    ⟨"fis1/entry-day", ["B-BR-FIS-145"], occurrenceCases.toArray⟩,
    ⟨"fis1/entry-breakdown", ["B-BR-FIS-045"], breakdownCases.toArray⟩ ]

end Abastevo.Fis1Entry

import Abastevo.Rules.Fis3Allocate

/-! Fiscal: one commercial sale with several items and its payments (`docs/enterprise/fiscal/commercial.md`;
`Order.Allocate` in `internal/modules/fiscalissuance/application/order.go`). The division of the discount and of the
freight is the one of B-BR-FIS-158. -/

namespace Abastevo.Fis1Order

open Lean

def maxValue : Int := 1000000000000
def maxQuantity : Int := 1000000000

structure Item where
  sku : String := "FILTER"
  unit : String := "UN"
  quantity : Int := 1000
  amount : Int
  deriving DecidableEq, Repr

structure Payment where
  method : String
  amount : Int
  deriving DecidableEq, Repr

structure Order where
  model : String := "55"
  number : String := "1"
  discount : Int := 0
  freight : Int := 0
  items : List Item
  payments : List Payment
  deriving DecidableEq, Repr

/-- 1 to 9 digits, and the first is not zero. -/
def numberOk (s : String) : Bool :=
  s.toList.all (·.isDigit) && s.toList.head? != some '0' && decide (1 ≤ s.length) && decide (s.length ≤ 9)

def skuChar (c : Char) : Bool := c.isDigit || c.isUpper || c == '_' || c == '.' || c == '-'

def skuOk (s : String) : Bool :=
  s.toList.all skuChar && (s.toList.head?.any fun c => c.isDigit || c.isUpper) && decide (s.length ≤ 40)

def Item.ok (i : Item) : Bool :=
  skuOk i.sku && ["UN", "L", "KG",
      "M"].contains i.unit && decide (1 ≤ i.quantity) && decide (i.quantity ≤ maxQuantity) &&
    decide (1 ≤ i.amount) && decide (i.amount ≤ maxValue)

/-- What the payments leave of a total; a payment is positive and never above what is left. -/
def settle (left : Int) : List Payment → Option Int
  | [] => some left
  | p :: rest =>
    if ["CASH", "PIX", "CREDIT_CARD", "DEBIT_CARD"].contains p.method = false ∨ p.amount < 1 ∨ left < p.amount then none
    else settle (left - p.amount) rest

/-- One line: its gross amount, its share of the discount and its share of the freight. -/
structure Net where
  gross : Int
  discount : Int
  freight : Int
  deriving DecidableEq, Repr

def Net.value (n : Net) : Int := n.gross - n.discount + n.freight

def nets : List Int → List Int → List Int → List Net
  | g :: gs, d :: ds, f :: fs => ⟨g, d, f⟩ :: nets gs ds fs
  | _, _, _ => []

/-- `Order.Allocate`: the lines and the total of the document. -/
def allocate (o : Order) : Option (List Net × Int) :=
  let gross := o.items.map (·.amount)
  let total := gross.sum - o.discount + o.freight
  if numberOk o.number = false ∨ (o.model ≠ "55" ∧ o.model ≠ "65") ∨ (o.model = "65" ∧ o.freight ≠ 0) ∨ o.items = [] ∨
      20 < o.items.length ∨ o.payments = [] ∨ 4 < o.payments.length ∨ o.items.all Item.ok = false ∨
      gross.sum ≤ o.discount ∨ gross.sum < o.freight ∨ maxValue < o.discount ∨ maxValue < o.freight ∨ maxValue < total ∨
      (o.model = "65" ∧ 1000000 ≤ total) then none
  else match Fis3Allocate.allocate o.discount gross, Fis3Allocate.allocate o.freight gross with
    | .ok discounts, .ok freights =>
      let lines := nets gross discounts freights
      if lines.all (fun n => decide (1 ≤ n.value)) = false ∨ settle total o.payments ≠ some 0 then none
      else some (lines, total)
    | _, _ => none

/-! ### Lines (B-BR-FIS-278) -/

theorem divide_length (source : Nat) (lines : List (Nat × Nat)) :
    (Money.divide source lines).length = lines.length := by
  simp only [Money.divide, List.length_mergeSort, Money.give, List.length_append, List.length_map, List.length_take,
    List.length_drop, Money.shares]
  omega

theorem share_for_each_line {amount : Int} {values shares : List Int}
    (h : Fis3Allocate.allocate amount values = .ok shares) : shares.length = values.length := by
  obtain ⟨_, _, _, z | z⟩ := Fis3Allocate.allocate_ok h
  · simp [z.2]
  · simp [z.2, Fis3Allocate.split, divide_length, Fis3Allocate.numbered]

theorem nets_add (g d f : List Int) (one : d.length = g.length) (two : f.length = g.length) :
    ((nets g d f).map Net.value).sum = g.sum - d.sum + f.sum ∧ (nets g d f).length = g.length ∧
      (nets g d f).map (·.gross) = g := by
  induction g generalizing d f with
  | nil => cases d <;> cases f <;> simp_all [nets]
  | cons g gs ih =>
    cases d with
    | nil => simp at one
    | cons d ds =>
      cases f with
      | nil => simp at two
      | cons f fs =>
        simp only [List.length_cons, Nat.add_right_cancel_iff] at one two
        obtain ⟨a, b, c⟩ := ih ds fs one two
        simp only [nets, List.map_cons, List.sum_cons, List.length_cons, a, b, c, Net.value, and_true]
        omega

theorem allocate_ok {o : Order} {lines : List Net} {total : Int} (h : allocate o = some (lines, total)) :
    total = (o.items.map (·.amount)).sum - o.discount + o.freight ∧
      (∃ d f, Fis3Allocate.allocate o.discount (o.items.map (·.amount)) = .ok d ∧
        Fis3Allocate.allocate o.freight (o.items.map (·.amount)) = .ok f ∧ lines = nets (o.items.map (·.amount)) d f) ∧
      (∀ n ∈ lines, 1 ≤ n.value) ∧ settle total o.payments = some 0 ∧ (o.model = "55" ∨ o.model = "65") ∧
      (o.model = "65" → o.freight = 0 ∧ total < 1000000) ∧ o.items ≠ [] ∧ o.items.length ≤ 20 ∧ o.payments ≠ [] ∧
      o.payments.length ≤ 4 ∧ numberOk o.number = true := by
  unfold allocate at h
  dsimp only at h
  split at h
  · cases h
  · rename_i x
    simp only [not_or, Bool.not_eq_false, not_and] at x
    split at h
    · rename_i d f hd hf
      split at h
      · cases h
      · rename_i y
        simp only [not_or, Bool.not_eq_false, ne_eq, Classical.not_not, List.all_eq_true, decide_eq_true_eq] at y
        injection h with h
        injection h with a b
        subst a; subst b
        refine ⟨rfl, ⟨d, f, hd, hf, rfl⟩, y.1, y.2, ?_, fun k => ⟨?_, ?_⟩, x.2.2.2.1, by omega, x.2.2.2.2.2.1,
            by omega, x.1⟩
        · by_cases k : o.model = "55"
          · exact .inl k
          · exact .inr (Classical.not_not.1 (x.2.1 k))
        · exact Classical.not_not.1 (x.2.2.1 k)
        · have := x.2.2.2.2.2.2.2.2.2.2.2.2.2 k; omega
    · cases h

/-- An accepted document has 1 to 20 lines, each a positive sale of its own gross amount, and the lines add up to the
whole document: the discount and the freight leave no centavo over. Model 65 has no freight and stays below the limit
that asks for a buyer. -/
@[rule "B-BR-FIS-278"]
theorem lines_add_up_to_the_document (o : Order) (lines : List Net) (total : Int)
    (h : allocate o = some (lines, total)) :
    lines.length = o.items.length ∧ 1 ≤ lines.length ∧ lines.length ≤ 20 ∧ (∀ n ∈ lines, 1 ≤ n.value) ∧
      (lines.map Net.value).sum = total ∧ lines.map (·.gross) = o.items.map (·.amount) ∧
      total = (o.items.map (·.amount)).sum - o.discount + o.freight ∧ (o.model = "55" ∨ o.model = "65") ∧
      (o.model = "65" → o.freight = 0 ∧ total < 1000000) := by
  obtain ⟨sum, ⟨d, f, hd, hf, e⟩, each, _, model, retail, some_, few, _⟩ := allocate_ok h
  obtain ⟨a, b, c⟩ := nets_add (o.items.map (·.amount)) d f (share_for_each_line hd) (share_for_each_line hf)
  have ds := Fis3Allocate.the_shares_add_to_the_discount hd
  have fs := Fis3Allocate.the_shares_add_to_the_discount hf
  subst e
  have size : (nets (o.items.map (·.amount)) d f).length = o.items.length := by rw [b, List.length_map]
  have : o.items.length ≠ 0 := fun t => some_ (List.length_eq_zero_iff.1 t)
  exact ⟨size, by omega, by omega, each, by rw [a, ds, fs, sum], c, sum, model, retail⟩

/-! ### Payments (B-BR-FIS-279) -/

theorem settle_ok {payments : List Payment} : ∀ {left rest : Int}, settle left payments = some rest →
    left = (payments.map (·.amount)).sum + rest ∧
      ∀ p ∈ payments, 1 ≤ p.amount ∧ p.method ∈ ["CASH", "PIX", "CREDIT_CARD", "DEBIT_CARD"] := by
  induction payments with
  | nil => intro left rest h; simp only [settle, Option.some.injEq] at h; simp [h]
  | cons p ps ih =>
    intro left rest h
    simp only [settle] at h
    split at h
    · cases h
    · rename_i x
      simp only [not_or, Bool.not_eq_false, List.contains_eq_mem, decide_eq_true_eq] at x
      obtain ⟨sum, each⟩ := ih h
      refine ⟨by simp only [List.map_cons, List.sum_cons]; omega, fun q m => ?_⟩
      rcases List.mem_cons.1 m with e | m
      · subst e; exact ⟨by omega, x.1⟩
      · exact each q m

/-- One to four positive payments by a known method, and together exactly the document: any difference refuses it. -/
@[rule "B-BR-FIS-279"]
theorem payments_equal_the_document (o : Order) (lines : List Net) (total : Int)
    (h : allocate o = some (lines, total)) :
    (o.payments.map (·.amount)).sum = total ∧ 1 ≤ o.payments.length ∧ o.payments.length ≤ 4 ∧
      ∀ p ∈ o.payments, 1 ≤ p.amount ∧ p.method ∈ ["CASH", "PIX", "CREDIT_CARD", "DEBIT_CARD"] := by
  obtain ⟨_, _, _, paid, _, _, _, _, some_, few, _⟩ := allocate_ok h
  obtain ⟨sum, each⟩ := settle_ok paid
  have : o.payments.length ≠ 0 := fun t => some_ (List.length_eq_zero_iff.1 t)
  exact ⟨by omega, by omega, few, each⟩

/-! ### Cases for the code -/

def orderJson (o : Order) : Json := Json.mkObj [("model", o.model), ("number", o.number), ("discount", o.discount),
  ("freight", o.freight),
  ("items", toJson (o.items.map fun i => Json.mkObj [("sku", i.sku), ("unit", i.unit), ("quantity", i.quantity),
    ("amount", i.amount)])),
  ("payments", toJson (o.payments.map fun p => Json.mkObj [("method", p.method), ("amount", p.amount)]))]

def case (o : Order) : Json := vector (orderJson o) (match allocate o with
  | none => Json.mkObj [("ok", false), ("shares", toJson ([] : List (List Int))), ("total", 0)]
  | some (lines, total) => Json.mkObj [("ok", true), ("shares", toJson (lines.map fun n => [n.discount, n.freight])),
      ("total", total)])

/-- The example of the document: 100 and 200, a discount of 10 and a freight of 5, paid by Pix and in cash. -/
def example_ : Order := { discount := 10, freight := 5, items := [{ amount := 100 },
    { sku := "OIL.5-W_30", unit := "L", amount := 200 }],
                          payments := [⟨"PIX", 200⟩, ⟨"CASH", 95⟩] }

/-- `n` equal lines of three centavos, paid at once. -/
def equal (n : Nat) (discount : Int) : Order :=
  { discount := discount, items := List.replicate n { amount := 3 }, payments := [⟨"CASH", 3 * n - discount⟩] }

def cases_ : List Json :=
  let o := example_
  let one : Item := { amount := 100 }
  let single : Order := { items := [one], payments := [⟨"CASH", 100⟩] }
  ([ o, single, { o with model := "65" }, { single with model := "65" }, { single with model := "NFSE" },
      { single with model := "" },
     { single with number := "" }, { single with number := "0" }, { single with number := "012" },
         { single with number := "123456789" },
     { single with number := "1234567890" }, { single with number := "12a" }, { single with number := "1 2" },
     { o with discount := -1 }, { o with freight := -1 }, { o with payments := [⟨"PIX", 200⟩, ⟨"CASH", 94⟩] },
     { o with payments := [⟨"PIX", 200⟩, ⟨"CASH", 96⟩] }, { o with payments := [⟨"PIX", 296⟩] },
         { o with payments := [⟨"PIX", 295⟩, ⟨"CASH", 0⟩] },
     { o with payments := [⟨"PIX", 296⟩, ⟨"CASH", -1⟩] }, { o with payments := [⟨"CARD", 295⟩] },
         { o with payments := [] },
     { o with payments := [⟨"CREDIT_CARD", 100⟩, ⟨"DEBIT_CARD", 100⟩, ⟨"PIX", 90⟩, ⟨"CASH", 5⟩] },
     { o with payments := [⟨"PIX", 100⟩, ⟨"PIX", 100⟩, ⟨"PIX", 90⟩, ⟨"PIX", 4⟩, ⟨"CASH", 1⟩] },
     -- Three amounts that come back to the total only when 64 bits wrap around.
     { o with payments := [⟨"PIX", 2 ^ 63 - 1⟩, ⟨"CREDIT_CARD", 2 ^ 63 - 1⟩, ⟨"CASH", 297⟩] },
     { single with items := [] }, { single with items := [{ one with sku := "" }] },
         { single with items := [{ one with sku := "-A" }] },
     { single with items := [{ one with sku := "filter" }] }, { single with items := [{ one with sku := "A B" }] },
     { single with items := [{ one with sku := String.ofList (List.replicate 40 'A') }] },
     { single with items := [{ one with sku := String.ofList (List.replicate 41 'A') }] },
     { single with items := [{ one with unit := "KG" }] }, { single with items := [{ one with unit := "M" }] },
     { single with items := [{ one with unit := "un" }] }, { single with items := [{ one with quantity := 0 }] },
     { single with items := [{ one with quantity := maxQuantity }] },
         { single with items := [{ one with quantity := maxQuantity + 1 }] },
     { single with items := [{ one with amount := 0 }] }, { single with items := [{ one with amount := -100 }] },
     { single with discount := 99, payments := [⟨"PIX", 1⟩] }, { single with discount := 100, payments := [⟨"PIX",
         1⟩] },
     { single with freight := 100, payments := [⟨"PIX", 200⟩] }, { single with freight := 101, payments := [⟨"PIX",
         201⟩] },
     { items := [{ amount := 1 }, { amount := 2 }], discount := 1, payments := [⟨"PIX", 2⟩] },
     { items := [{ amount := 1 }, { amount := 1 }], discount := 1, payments := [⟨"PIX", 1⟩] },
     { model := "65", items := [{ amount := 999999 }], payments := [⟨"PIX", 999999⟩] },
     { model := "65", items := [{ amount := 1000000 }], payments := [⟨"PIX", 1000000⟩] },
     { items := [{ amount := maxValue }], payments := [⟨"PIX", maxValue⟩] },
     { items := [{ amount := maxValue + 1 }], payments := [⟨"PIX", maxValue + 1⟩] },
     { items := [{ amount := maxValue }, { amount := 1 }], payments := [⟨"PIX", maxValue + 1⟩] },
     { items := [{ amount := maxValue }], freight := 1, payments := [⟨"PIX",
         maxValue + 1⟩] } ] : List Order).map case ++
  ([(2, 1), (3, 1), (3, 2), (7, 5), (19, 1), (20, 0), (20, 19), (20, 40), (20, 41), (21, 0)] : List (Nat × Int)).map
    fun ((n, d) : Nat × Int) => case (equal n d)

def vectors : List Vectors := [⟨"fis1/order", ["B-BR-FIS-278", "B-BR-FIS-279"], cases_.toArray⟩]

end Abastevo.Fis1Order

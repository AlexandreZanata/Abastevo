import Abastevo.Rules.Fis3Goods
import Abastevo.Rules.Fis3Allocate
import Abastevo.Rules.Fis3Operation

/-! B-BR-FIS-260 to 263: the rehearsal of a document with several items (`docs/enterprise/fiscal/goods-document.md`,
`internal/modules/fiscalissuance/domain/goods/document.go` and `adapters/nfe/document.go`). The header is the one of
`Fis3Goods`, the shares are those of `Fis3Allocate` and the taxes those of `Fis3Operation`. An item is its product,
unit, quantity, amount and NCM; the description and the other product fields are compared too and have a Go test. -/

namespace Abastevo.Fis3Document

open Lean (Json toJson)
open Fis3Goods (Snap Place)

structure Item where
  sku : String := "ITEM-0"
  unit : String := "UN"
  quantity : Int := 1000
  amount : Int
  ncm : String := "94033000"
  deriving DecidableEq, Repr

structure Payment where
  method : String
  amount : Int
  deriving DecidableEq, Repr

/-- The head of a document: a sale without its own line. -/
def bareHead : Snap :=
  { sku := "", unit := "", quantity := 0, amount := 0, description := "", origin := "", ncm := "", cest := "" }

structure Doc where
  layout : String := "SIMPLES_RESALE_ITEMS_V1"
  head : Snap := bareHead
  items : List Item
  discount : Int := 0
  freight : Int := 0
  payments : List Payment

structure Totals where
  products : Int
  discount : Int
  freight : Int
  document : Int
  deriving DecidableEq, Repr

deriving instance DecidableEq for Fis3Operation.Line

/-! ### The shares -/

def Doc.values (d : Doc) : List Int := d.items.map (·.amount)

/-- `Document.Allocate`: the discount and the freight of each item, and the totals. -/
def Doc.allocate (d : Doc) : Option (List (Int × Int) × Totals) :=
  if d.items = [] ∨ 20 < d.items.length ∨ d.values.any (fun v => decide (v ≤ 0) || decide (Fis3Goods.maxValue < v)) =
    true then
    none
  else if d.discount < 0 ∨ d.values.sum ≤ d.discount ∨ d.freight < 0 ∨ d.values.sum < d.freight then none
  else match Fis3Allocate.allocate d.discount d.values, Fis3Allocate.allocate d.freight d.values with
    | .ok discounts, .ok freights =>
      let document := d.values.sum - d.discount + d.freight
      if Fis3Goods.maxValue < document then none
      else some (discounts.zip freights, ⟨d.values.sum, d.discount, d.freight, document⟩)
    | _, _ => none

/-- The orders of a division are the numbers of the lines, from the first one to the last. -/
theorem split_orders (source : Nat) (values : List Int) :
    (Money.divide source (Fis3Allocate.numbered values)).map (·.1) = List.range values.length := by
  have given : ∀ (extra : Nat) (queue : List Money.Share),
      (Money.give extra queue).map (·.1) = queue.map (·.order) := by
    intro extra queue
    simp only [Money.give, List.map_append, List.map_map]
    show (queue.take extra).map (fun s => s.order) ++ (queue.drop extra).map (fun s => s.order) = queue.map (·.order)
    rw [← List.map_append, List.take_append_drop]
  have orders : (Money.shares source (Money.total ((Fis3Allocate.numbered values).map (·.2)))
      (Fis3Allocate.numbered values)).map (·.order) = List.range values.length := by
    simp only [Money.shares, Fis3Allocate.numbered, List.map_map]
    show values.zipIdx.map (fun x => x.2) = _
    rw [List.zipIdx_map_snd, List.range_eq_range']
  apply List.Perm.eq_of_pairwise (le := (· ≤ ·)) (fun a b _ _ x y => Nat.le_antisymm x y)
  · have sorted := List.pairwise_mergeSort (le := fun (a b : Nat × Nat) => decide (a.1 ≤ b.1))
      (by intro a b c x y; simp only [decide_eq_true_eq] at *; omega)
      (by intro a b; simp only [Bool.or_eq_true, decide_eq_true_eq]; omega)
      (Money.give (Money.leftover source (Money.shares source (Money.total ((Fis3Allocate.numbered values).map (·.2)))
        (Fis3Allocate.numbered values))) ((Money.shares source (Money.total ((Fis3Allocate.numbered values).map (·.2)))
        (Fis3Allocate.numbered values)).mergeSort Money.ahead))
    exact List.pairwise_map.mpr (sorted.imp fun h => of_decide_eq_true h)
  · exact List.pairwise_le_range
  · refine ((List.mergeSort_perm _ _).map _).trans ?_
    rw [given, ← orders]
    exact (List.mergeSort_perm _ _).map _

/-- One share for each line, in the order of the lines, and none above the value of its own line. -/
theorem shares_fit {source : Int} {values shares : List Int} (h : Fis3Allocate.allocate source values = .ok shares) :
    shares.length = values.length ∧ ∀ (i : Nat) (v s : Int), values[i]? = some v → shares[i]? = some s → 0 ≤ s ∧
      s ≤ v := by
  obtain ⟨_, _, pos, z | z⟩ := Fis3Allocate.allocate_ok h
  · obtain ⟨_, e⟩ := z
    subst e
    refine ⟨by simp, fun i v s hv hs => ?_⟩
    rw [List.getElem?_map, hv] at hs
    simp only [Option.map_some, Option.some.injEq] at hs
    exact ⟨by omega, by have := pos v (List.mem_of_getElem? hv); omega⟩
  · obtain ⟨n, _⟩ := z
    obtain ⟨e, fits⟩ := Fis3Allocate.no_line_gives_more_than_its_value n h
    have orders := split_orders source.toNat values
    have size := congrArg List.length orders
    simp only [List.length_map, List.length_range] at size
    refine ⟨by rw [e, List.length_map]; exact size, fun i v s hv hs => ?_⟩
    rw [e, List.getElem?_map] at hs
    obtain ⟨part, hp, rfl⟩ := Option.map_eq_some_iff.mp hs
    obtain ⟨v', hv', le⟩ := fits part (List.mem_of_getElem? hp)
    have at_ : part.1 = i := by
      have := congrArg (·[i]?) orders
      simp only [Fis3Allocate.split] at hp
      simp only [List.getElem?_map, hp, Option.map_some] at this
      have small : i < values.length := by
        have := List.getElem?_eq_some_iff.mp hv; exact this.1
      rw [List.getElem?_range small] at this
      exact Option.some.inj this
    rw [at_, hv] at hv'
    cases hv'
    exact ⟨by omega, le⟩

theorem allocate_ok {d : Doc} {shares : List (Int × Int)} {t : Totals} (h : d.allocate = some (shares, t)) :
    ∃ a b, Fis3Allocate.allocate d.discount d.values = .ok a ∧ Fis3Allocate.allocate d.freight d.values = .ok b ∧
      shares = a.zip b ∧ t = ⟨d.values.sum, d.discount, d.freight, d.values.sum - d.discount + d.freight⟩ ∧
      1 ≤ d.items.length ∧ d.items.length ≤ 20 ∧ 0 ≤ d.discount ∧ d.discount < d.values.sum ∧ 0 ≤ d.freight ∧
      d.freight ≤ d.values.sum := by
  simp only [Doc.allocate] at h
  split at h
  · cases h
  split at h
  · cases h
  rename_i many bounds
  split at h
  · rename_i a b ha hb
    split at h
    · cases h
    simp only [Option.some.injEq, Prod.mk.injEq] at h
    simp only [not_or] at many bounds
    have some_ : 0 < d.items.length := List.length_pos_iff.mpr many.1
    exact ⟨a, b, ha, hb, h.1.symm, h.2.symm, by omega, by omega, by omega, by omega, by omega, by omega⟩
  · cases h

theorem zip_parts {a b : List Int} (same : a.length = b.length) :
    (a.zip b).map (·.1) = a ∧ (a.zip b).map (·.2) = b := by
  refine ⟨List.map_fst_zip (Nat.le_of_eq same), List.map_snd_zip (Nat.le_of_eq same.symm)⟩

/-- A document has 1 to 20 items. The discount and the freight are given out to the centavo, one share to each item in
its order, and the total comes only from these sums. -/
@[rule "B-BR-FIS-261"]
theorem the_totals_are_the_sums_of_the_items (d : Doc) (shares : List (Int × Int)) (t : Totals)
    (h : d.allocate = some (shares, t)) : 1 ≤ d.items.length ∧ d.items.length ≤ 20 ∧ shares.length = d.items.length ∧
      (shares.map (·.1)).sum = d.discount ∧ (shares.map (·.2)).sum = d.freight ∧
        t.products = (d.items.map (·.amount)).sum ∧
      t.document = t.products - (shares.map (·.1)).sum + (shares.map (·.2)).sum := by
  obtain ⟨a, b, ha, hb, rfl, rfl, one, twenty, _⟩ := allocate_ok h
  have la := (shares_fit ha).1
  have lb := (shares_fit hb).1
  have parts := zip_parts (la.trans lb.symm)
  rw [parts.1, parts.2, Fis3Allocate.the_shares_add_to_the_discount ha, Fis3Allocate.the_shares_add_to_the_discount hb]
  have size : d.values.length = d.items.length := by simp [Doc.values]
  exact ⟨one, twenty, by rw [List.length_zip]; omega, rfl, rfl, rfl, rfl⟩

/-- The discount stays below the products and the freight is at most equal to them, so neither share exceeds its item.
-/
@[rule "B-BR-FIS-261"]
theorem no_share_exceeds_its_item (d : Doc) (shares : List (Int × Int)) (t : Totals)
    (h : d.allocate = some (shares, t)) :
    d.discount < t.products ∧ d.freight ≤ t.products ∧ ∀ (i : Nat) (item : Item) (s : Int × Int),
      d.items[i]? = some item →
      shares[i]? = some s → 0 ≤ s.1 ∧ s.1 ≤ item.amount ∧ 0 ≤ s.2 ∧ s.2 ≤ item.amount := by
  obtain ⟨a, b, ha, hb, rfl, rfl, _, _, _, less, _, most⟩ := allocate_ok h
  refine ⟨less, most, fun i item s hi hs => ?_⟩
  have hv : d.values[i]? = some item.amount := by simp [Doc.values, hi]
  obtain ⟨x, y⟩ := s
  obtain ⟨hx, hy⟩ := List.getElem?_zip_eq_some.mp hs
  obtain ⟨p, q⟩ := (shares_fit ha).2 i _ _ hv hx
  obtain ⟨r, u⟩ := (shares_fit hb).2 i _ _ hv hy
  exact ⟨p, q, r, u⟩

/-! ### The payments -/

def methods : List String := ["CASH", "PIX", "CREDIT_CARD", "DEBIT_CARD"]

/-- What is left to pay after the payments in their order. -/
def pay : Int → List Payment → Option Int
  | rest, [] => some rest
  | rest, p :: more =>
    if methods.contains p.method = false ∨ p.amount ≤ 0 ∨ rest < p.amount then none else pay (rest - p.amount) more

def Doc.paid (d : Doc) (total : Int) : Bool :=
  decide (d.payments ≠ []) && decide (d.payments.length ≤ 4) && pay total d.payments == some 0

theorem pay_iff (payments : List Payment) : ∀ total : Int, pay total payments = some 0 ↔
    (∀ p ∈ payments, methods.contains p.method = true ∧ 0 < p.amount) ∧ (payments.map (·.amount)).sum = total := by
  induction payments with
  | nil => intro total; simp [pay, eq_comm]
  | cons p more ih =>
    intro total
    simp only [pay, List.mem_cons, forall_eq_or_imp, List.map_cons, List.sum_cons]
    split
    · rename_i bad
      constructor
      · intro h; cases h
      · rintro ⟨⟨⟨known, pos⟩, rest⟩, sum⟩
        have never : 0 ≤ (more.map (·.amount)).sum := by
          clear ih sum bad
          induction more with
          | nil => simp
          | cons q l step =>
            have a := rest q List.mem_cons_self
            have b := step fun x m => rest x (List.mem_cons_of_mem _ m)
            simp only [List.map_cons, List.sum_cons]; omega
        rcases bad with b | b | b
        · rw [known] at b; cases b
        · omega
        · omega
    · rename_i good
      simp only [not_or, Bool.not_eq_false] at good
      rw [ih]
      constructor
      · rintro ⟨rest, sum⟩; exact ⟨⟨⟨good.1, by omega⟩, rest⟩, by omega⟩
      · rintro ⟨⟨_, rest⟩, sum⟩; exact ⟨rest, by omega⟩

/-- One to four payments in the four immediate methods, each above zero, that add up to the document exactly: more,
less, change, a credit sale and any other method are refused, and nothing else is. The order does not matter. -/
@[rule "B-BR-FIS-262"]
theorem the_payments_add_up_to_the_document (d : Doc) (total : Int) : d.paid total = true ↔
    1 ≤ d.payments.length ∧ d.payments.length ≤ 4 ∧
      (∀ p ∈ d.payments, (p.method = "CASH" ∨ p.method = "PIX" ∨ p.method = "CREDIT_CARD" ∨ p.method = "DEBIT_CARD") ∧
        0 < p.amount) ∧ (d.payments.map (·.amount)).sum = total := by
  simp only [Doc.paid, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq, pay_iff, methods, List.contains_cons,
    Bool.or_eq_true, List.contains_nil, Bool.false_eq_true, or_false, ne_eq, ← List.length_pos_iff]
  constructor
  · rintro ⟨⟨a, b⟩, c, e⟩; exact ⟨a, b, c, e⟩
  · rintro ⟨a, b, c, e⟩; exact ⟨⟨a, b⟩, c, e⟩

/-- What the document writes for one payment: the code, and for a payment that is not cash the group of the acquirer. -/
structure Card where
  integration : String
  acquirer : String
  brand : String
  approval : String
  deriving DecidableEq, Repr

def code (method : String) : String :=
  if method = "CASH" then "01" else if method = "CREDIT_CARD" then "03" else if method = "DEBIT_CARD" then "04" else
    if method = "PIX" then "17" else ""

def card (position : Nat) (method : String) : Option Card :=
  if method = "CASH" then none
  else some ⟨"1", "ZZADQUIRENTE04", if method = "PIX" then "" else "99", "SIMULADO-" ++ toString position⟩

/-- Cards and Pix always carry the group of an integrated payment with invented values, cash never does, and the four
codes are different. Nothing in the group comes from the request except its place and its method. -/
@[rule "B-BR-FIS-262"]
theorem an_electronic_payment_carries_invented_data (n : Nat) (m : String) (known : methods.contains m = true) :
    (card n m = none ↔ m = "CASH") ∧ (∀ c, card n m = some c → c.integration = "1" ∧ c.acquirer = "ZZADQUIRENTE04" ∧
      c.approval = "SIMULADO-" ++ toString n ∧ (c.brand = "99" ↔ m ≠ "PIX")) ∧
      code m ≠ "" ∧ ∀ o, methods.contains o = true → code o = code m → o = m := by
  have four : ∀ x, methods.contains x = true → x = "CASH" ∨ x = "PIX" ∨ x = "CREDIT_CARD" ∨ x = "DEBIT_CARD" := by
    intro x h; simpa [methods] using h
  refine ⟨?_, ?_, ?_, ?_⟩
  · rcases four m known with rfl | rfl | rfl | rfl <;> simp [card]
  · intro c h
    rcases four m known with rfl | rfl | rfl | rfl <;> simp [card] at h <;> subst h <;> simp
  · rcases four m known with rfl | rfl | rfl | rfl <;> decide
  · intro o ho same
    rcases four m known with rfl | rfl | rfl | rfl <;> rcases four o ho with rfl | rfl | rfl | rfl <;>
      first | rfl | exact absurd same (by decide)

/-! ### The taxes of the items -/

structure Assessment where
  items : List Item
  date : Nat
  lines : List Fis3Operation.Line
  classes : List (String × String)
  result : Fis3Operation.Result

def linesOf (items : List Item) (shares : List (Int × Int)) : List Fis3Operation.Line :=
  (items.zip shares).map fun x => { price := x.1.amount, additions := x.2.2, discount := x.2.1 }

def fullTaxation : String × String := ("000", "000001")

def operation (d : Doc) (shares : List (Int × Int)) (duties rounding : String) : Fis3Operation.Operation :=
  ⟨d.head.day, "51", "5107925", "ORDINARY", duties, rounding, linesOf d.items shares⟩

/-- `goods.Assess`. -/
def assess (d : Doc) (table : Fis3Operation.Table) (classes : List (String × String)) (duties rounding : String) :
    Fis3Number.Answer Assessment :=
  match d.allocate with
  | none => Fis3Number.refuse "INVALID_INPUT" "document"
  | some (shares, _) => do
    Fis3Number.stop (classes.length ≠ d.items.length) "INVALID_INPUT" "document"
    Fis3Number.stop (classes.any (· != fullTaxation) = true) "UNSUPPORTED_TREATMENT" "classification"
    let result ← Fis3Operation.calculate table (operation d shares duties rounding)
    Fis3Number.stop (20261231 < d.head.day ∨ result.document ≠ result.net) "UNSUPPORTED_DATE" "window"
    .ok ⟨d.items, d.head.day, linesOf d.items shares, classes, result⟩

def Assessment.fits (a : Assessment) (d : Doc) (shares : List (Int × Int)) : Bool :=
  a.items == d.items && a.date == d.head.day && a.lines == linesOf d.items shares

def Item.snap (i : Item) : Snap :=
  { sku := i.sku, unit := i.unit, quantity := i.quantity, amount := i.amount, ncm := i.ncm }

def Doc.bare (d : Doc) : Bool :=
  let h := d.head
  h.sku == "" && h.unit == "" && h.quantity == 0 && h.amount == 0 && h.description == "" && h.origin == "" &&
    h.ncm == "" && h.cest == ""

/-- `Document.Valid`. -/
def Doc.valid (d : Doc) (assessed : Option Assessment) : Bool :=
  match d.allocate with
  | none => false
  | some (shares, t) => d.bare && d.head.header && d.head.parties t.document &&
    !(d.head.model == "65" && t.freight != 0) &&
      d.items.all (·.snap.line) && d.paid t.document &&
      (if d.layout = "SIMPLES_RESALE_ITEMS_V1" then assessed.isNone
        else if d.layout = "ORDINARY_ASSESSED_ITEMS_V1" then assessed.any (·.fits d shares) else false)

theorem valid_ok {d : Doc} {assessed : Option Assessment} (h : d.valid assessed = true) : ∃ shares t,
    d.allocate = some (shares, t) ∧ d.head.header = true ∧ d.head.parties t.document = true ∧
      ¬(d.head.model = "65" ∧ t.freight ≠ 0) ∧ (∀ i ∈ d.items, i.snap.line = true) ∧ d.paid t.document = true ∧
      ((d.layout = "SIMPLES_RESALE_ITEMS_V1" ∧ assessed = none) ∨
        (d.layout = "ORDINARY_ASSESSED_ITEMS_V1" ∧ ∃ a, assessed = some a ∧ a.fits d shares = true)) := by
  simp only [Doc.valid] at h
  split at h
  · cases h
  rename_i shares t found
  simp only [Bool.and_eq_true] at h
  obtain ⟨⟨⟨⟨⟨⟨_, header⟩, party⟩, freight⟩, lines⟩, paid⟩, layout⟩ := h
  refine ⟨shares, t, found, header, party, ?_, by simpa using lines, paid, ?_⟩
  · rintro ⟨m, f⟩; simp [m, f] at freight
  · split at layout
    · exact .inl ⟨‹_›, by simpa using layout⟩
    split at layout
    · exact .inr ⟨‹_›, by simpa [Option.any_eq_true] using layout⟩
    · cases layout

/-- A document has one of the two names. The Simples one carries no tax of the engine and the assessed one always does,
so an unknown name, or the name of the other kind, is refused. -/
@[rule "B-BR-FIS-260"]
theorem a_document_has_one_of_two_layouts (d : Doc) (assessed : Option Assessment) (h : d.valid assessed = true) :
    (d.layout = "SIMPLES_RESALE_ITEMS_V1" ∧ assessed = none) ∨ (d.layout = "ORDINARY_ASSESSED_ITEMS_V1" ∧
      assessed ≠ none) := by
  obtain ⟨_, _, _, _, _, _, _, _, a | ⟨l, a, e, _⟩⟩ := valid_ok h
  · exact .inl a
  · exact .inr ⟨l, by simp [e]⟩

/-- A document for a consumer has no freight, and both consumer limits look at the final value, after the discount. -/
@[rule "B-BR-FIS-261"]
theorem a_retail_document_has_no_freight_and_its_limits_use_the_final_value (d : Doc) (assessed : Option Assessment)
    (retail : d.head.model = "65") (h : d.valid assessed = true) : d.freight = 0 ∧ ∃ shares t,
      d.allocate = some (shares, t) ∧
      t.document = t.products - d.discount ∧ t.document < 1000000 ∧
      (100000 ≤ t.document → Fis3Goods.isPerson d.head.person = true ∨
        (Fis3Goods.isCompany d.head.buyer = true ∧ d.head.buyer ≠ d.head.issuer)) := by
  obtain ⟨shares, t, found, _, party, freight, _⟩ := valid_ok h
  obtain ⟨_, _, _, _, _, ht, _⟩ := allocate_ok found
  have none_ : d.freight = 0 := by
    apply Decidable.byContradiction; intro f; exact freight ⟨retail, by rw [ht]; exact f⟩
  obtain ⟨below, _, who⟩ := Fis3Goods.from_one_thousand_on_the_consumer_is_identified d.head t.document retail party
  exact ⟨none_, shares, t, found, by rw [ht]; simp only; omega, below, who⟩

theorem assess_ok {d : Doc} {table : Fis3Operation.Table} {classes : List (String × String)} {duties rounding : String}
    {a : Assessment} (h : assess d table classes duties rounding = .ok a) : ∃ shares t, d.allocate = some (shares, t) ∧
      classes.length = d.items.length ∧ (∀ c ∈ classes, c = fullTaxation) ∧
      Fis3Operation.calculate table (operation d shares duties rounding) = .ok a.result ∧ d.head.day ≤ 20261231 ∧
      a.result.document = a.result.net ∧ a.date = d.head.day ∧ a.lines = linesOf d.items shares ∧
        a.classes = classes ∧ a.items = d.items := by
  simp only [assess] at h
  split at h
  · cases h
  rename_i shares t found
  simp only [Fis3Number.bind_ok, Fis3Number.passed, Fis3Number.stop_ok, Except.ok.injEq] at h
  obtain ⟨count, full, result, worked, window, rfl⟩ := h
  refine ⟨shares, t, found, by simpa using count, by simpa using full, worked, by omega,
    Decidable.byContradiction fun n => window (.inr n), rfl, rfl, rfl, rfl⟩

/-- Only full taxation and only a day of 2026 whose taxes stay outside the total are accepted. -/
@[rule "B-BR-FIS-263"]
theorem only_full_taxation_of_2026_is_assessed (d : Doc) (table : Fis3Operation.Table)
    (classes : List (String × String))
    (duties rounding : String) (a : Assessment) (h : assess d table classes duties rounding = .ok a) :
    (∀ c ∈ a.classes, c = ("000", "000001")) ∧ a.classes.length = d.items.length ∧ d.head.day ≤ 20261231 ∧
      a.result.document = a.result.net := by
  obtain ⟨_, _, _, count, full, _, day, total, _, _, e, _⟩ := assess_ok h
  rw [e]; exact ⟨full, count, day, total⟩

theorem each_sum {α β : Type} {f : α → Fis3Number.Answer β} {g : β → Int} {k : α → Int} : ∀ {l : List α} {r : List β},
    Fis3Number.each f l = .ok r → (∀ a ∈ l, ∀ b, f a = .ok b → g b = k a) → (r.map g).sum = (l.map k).sum := by
  intro l
  induction l with
  | nil => intro r h _; simp only [Fis3Number.each, Except.ok.injEq] at h; subst h; rfl
  | cons a rest ih =>
    intro r h same
    simp only [Fis3Number.each, Fis3Number.bind_ok, Except.ok.injEq] at h
    obtain ⟨x, hx, more, hm, rfl⟩ := h
    simp only [List.map_cons, List.sum_cons]
    rw [same a List.mem_cons_self x hx, ih hm fun b m => same b (List.mem_cons_of_mem _ m)]

theorem lines_sum : ∀ (items : List Item) (shares : List (Int × Int)), shares.length = items.length →
    ((linesOf items shares).map fun l => l.price + l.additions - l.discount).sum =
      (items.map (·.amount)).sum + (shares.map (·.2)).sum - (shares.map (·.1)).sum := by
  intro items
  induction items with
  | nil => intro shares h; cases shares <;> simp_all [linesOf]
  | cons i rest ih =>
    intro shares h
    cases shares with
    | nil => simp at h
    | cons s more =>
      have := ih more (by simpa using h)
      simp only [linesOf] at this
      simp only [linesOf, List.zip_cons_cons, List.map_cons, List.sum_cons, this]
      omega

/-- The engine gets the items themselves: the taxed value of the whole document is its total to the centavo, and no tax
is added to it. -/
@[rule "B-BR-FIS-263"]
theorem the_taxed_value_is_the_total_of_the_document (d : Doc) (table : Fis3Operation.Table)
    (classes : List (String × String))
    (duties rounding : String) (a : Assessment) (h : assess d table classes duties rounding = .ok a) :
    ∃ shares t, d.allocate = some (shares, t) ∧ (a.result.lines.map (·.base)).sum = t.document ∧
      a.result.document = t.document := by
  obtain ⟨shares, t, found, _, _, worked, _, total, _⟩ := assess_ok h
  refine ⟨shares, t, found, ?_⟩
  obtain ⟨_, _, _, w, due, hw, _, each_, _⟩ := Fis3Operation.calculate_ok worked
  have plain : ∀ l ∈ linesOf d.items shares, l.adjustment = 0 ∧ l.icms = 0 ∧ l.iss = 0 ∧ l.pis = 0 ∧ l.cofins = 0 := by
    intro l m
    obtain ⟨x, _, rfl⟩ := List.mem_map.mp m
    exact ⟨rfl, rfl, rfl, rfl, rfl⟩
  have both : ∀ l ∈ linesOf d.items shares, ∀ x,
    Fis3Operation.lineOf table (operation d shares duties rounding) w due l = .ok x →
      x.base = l.price + l.additions - l.discount ∧ x.net = l.price + l.additions - l.discount := by
    intro l m x e
    obtain ⟨_, n, b, _⟩ := Fis3Operation.line_ok e
    obtain ⟨p, q, r, s, u⟩ := plain l m
    exact ⟨by omega, n⟩
  have sizes := the_totals_are_the_sums_of_the_items d shares t found
  have sum := lines_sum d.items shares sizes.2.2.1
  have base := each_sum (g := (·.base)) each_ fun l m x e => (both l m x e).1
  have net := each_sum (g := (·.net)) each_ fun l m x e => (both l m x e).2
  have whole := (Fis3Operation.the_totals_add_the_rounded_lines worked hw).1
  simp only [operation] at base net
  obtain ⟨_, _, _, _, _, products, document⟩ := sizes
  exact ⟨by omega, by omega⟩

theorem lines_inj : ∀ (i j : List Item) (s u : List (Int × Int)), s.length = i.length → u.length = j.length →
    linesOf i s = linesOf j u → i.map (·.amount) = j.map (·.amount) ∧ s = u := by
  intro i
  induction i with
  | nil =>
    intro j s u hs hu e
    have : s = [] := List.length_eq_zero_iff.mp hs
    subst this
    cases j with
    | nil => exact ⟨rfl, (List.length_eq_zero_iff.mp hu).symm⟩
    | cons b l => cases u <;> simp [linesOf] at hu e
  | cons a rest ih =>
    intro j s u hs hu e
    cases s with
    | nil => simp at hs
    | cons x s =>
      cases j with
      | nil => simp [linesOf] at e
      | cons b l =>
        cases u with
        | nil => simp at hu
        | cons y u =>
          simp only [linesOf, List.zip_cons_cons, List.map_cons, List.cons.injEq, Fis3Operation.Line.mk.injEq] at e
          obtain ⟨⟨_, _, p, q, r, _⟩, more⟩ := e
          have := ih l s u (by simpa using hs) (by simpa using hu) more
          simp only [List.map_cons, p, this.1, this.2, List.cons.injEq, true_and, and_true]
          exact Prod.ext r q

/-- The taxes stay bound to the document that they were calculated from. A document with another item, share or day is
refused with them, also when another product, NCM, unit or quantity leaves every amount as it was. -/
@[rule "B-BR-FIS-263"]
theorem the_taxes_belong_to_one_document (d e : Doc) (table : Fis3Operation.Table) (classes : List (String × String))
    (duties rounding : String) (a : Assessment) (h : assess d table classes duties rounding = .ok a)
    (used : e.valid (some a) = true) : e.layout = "ORDINARY_ASSESSED_ITEMS_V1" ∧ e.head.day = d.head.day ∧
      e.items = d.items ∧ e.discount = d.discount ∧ e.freight = d.freight ∧ e.allocate = d.allocate := by
  obtain ⟨shares, t, found, _, _, _, _, _, date, lines, _, items⟩ := assess_ok h
  obtain ⟨others, u, other, _, _, _, _, _, layout⟩ := valid_ok used
  rcases layout with ⟨_, no⟩ | ⟨name, a', e', fits⟩
  · cases no
  cases e'
  simp only [Assessment.fits, Bool.and_eq_true, beq_iff_eq] at fits
  obtain ⟨⟨whole, day⟩, same⟩ := fits
  have x := the_totals_are_the_sums_of_the_items d shares t found
  have y := the_totals_are_the_sums_of_the_items e others u other
  obtain ⟨amounts, equal⟩ := lines_inj e.items d.items others shares y.2.2.1 x.2.2.1 (by rw [← same, ← lines])
  subst equal
  have dis : e.discount = d.discount := by rw [← y.2.2.2.1, ← x.2.2.2.1]
  have fre : e.freight = d.freight := by rw [← y.2.2.2.2.1, ← x.2.2.2.2.1]
  refine ⟨name, by rw [← day, date], by rw [← whole, items], dis, fre, ?_⟩
  obtain ⟨_, _, _, _, _, ht, _⟩ := allocate_ok found
  obtain ⟨_, _, _, _, _, hu, _⟩ := allocate_ok other
  rw [found, other, ht, hu]
  simp only [Doc.values, amounts, dis, fre]

/-- The rate as the document writes it, with four decimals. -/
def percent (rate : Int) : Option String :=
  if rate % 100 = 0 then
    some (toString (rate / 1000000) ++ "." ++ Fis3Goods.padded 4 (rate % 1000000 / 100).toNat)
  else none

/-- What the four decimals say, in the units of the engine. -/
def percentValue (rate : Int) : Int := (rate / 1000000 * 10000 + rate % 1000000 / 100) * 100

/-- A rate is written only when its four decimals say the whole of it. -/
@[rule "B-BR-FIS-263"]
theorem a_rate_with_more_decimals_is_refused (rate : Int) : (percent rate).isSome = true ↔
    percentValue rate = rate := by
  simp only [percent, percentValue]
  split <;> simp <;> omega

/-! ### Cases for the code -/

/-- Invented rates for 2026 or for two years. None of them is a rate of the law. -/
def rates (inTotal : Bool) (last : Nat) (cbs : Int := 900000) : Fis3Operation.Table :=
  let row (tax place : String) (rate : Int) : Fis3Table.Row :=
    { tax := tax, jurisdiction := place, subject := "", since := 20260101, until_ := last, rate := rate,
      evidence := Fis3Table.rehearsed }
  { rates := [row "CBS" "BR" cbs, row "IBS_STATE" "51" 100000], reductions := [],
    windows := [⟨20260101, last, ["CBS", "IBS_STATE"], "CONDITIONAL", inTotal, true⟩] }

/-- What a case asks: a document, and the document whose taxes it carries. -/
structure Ask where
  doc : Doc
  source : Option Doc := none
  inTotal : Bool := false
  last : Nat := 20261231
  classes : List (String × String) := []
  duties : String := "MET"
  rounding : String := "HALF_UP"

def Doc.json (d : Doc) : Json := Json.mkObj [("layout", d.layout), ("head", d.head.json),
  ("items", Json.arr (d.items.map fun i => Json.mkObj [("sku", i.sku), ("unit", i.unit), ("quantity", i.quantity),
    ("amount", i.amount), ("ncm", i.ncm)]).toArray), ("discount", d.discount), ("freight", d.freight),
  ("payments", Json.arr (d.payments.map fun p => Json.mkObj [("method", p.method), ("amount", p.amount)]).toArray)]

def Ask.json (a : Ask) : Json := Json.mkObj [("document", a.doc.json),
  ("source", (a.source.map Doc.json).getD Json.null),
  ("in_total", a.inTotal), ("last", a.last), ("classes", Json.arr (a.classes.map fun c => toJson [c.1, c.2]).toArray),
  ("duties", a.duties), ("rounding", a.rounding)]

def Ask.answer (a : Ask) : Json :=
  let taxes := a.source.map fun d => assess d (rates a.inTotal a.last) a.classes a.duties a.rounding
  let (refusal, held) : String × Option Assessment := match taxes with
    | none => ("", none)
    | some (.ok t) => ("", some t)
    | some (.error e) => (e.code ++ " " ++ e.field, none)
  let (shares, totals, required) : List (List Int) × List Int × Bool := match a.doc.allocate with
    | none => ([], [], false)
    | some (s, t) => (s.map fun (x : Int × Int) => [x.1, x.2], [t.products, t.discount, t.freight, t.document],
        a.doc.head.required t.document)
  Json.mkObj [("shares", toJson shares), ("totals", toJson totals), ("required", required), ("valid", a.doc.valid held),
    ("refusal", refusal), ("taxed", toJson ((held.map fun (t : Assessment) => [(t.result.lines.map (·.base)).sum] ++
      t.result.totals.map (·.displayed)).getD ([] : List Int)))]

def head55 : Snap := { bareHead with day := 20261231 }
def head65 : Snap := { bareHead with model := "65", buyer := "", buyerPlace := .none }

/-- A document of these values, paid by one Pix of its total. -/
def plain (amounts : List Int) (discount freight : Int := 0) (head : Snap := head55) : Doc :=
  { head := head, items := amounts.zipIdx.map fun x =>
    { sku := "ITEM-" ++ toString x.2, amount := x.1 }, discount := discount,
    freight := freight, payments := [⟨"PIX", amounts.sum - discount + freight⟩] }

def asks : List Ask :=
  let two := plain [1000, 2000]
  let pays (l : List (String × Int)) : Ask := { doc := { two with payments := l.map fun x => ⟨x.1, x.2⟩ } }
  let taxed (d : Doc) : Doc := { d with layout := "ORDINARY_ASSESSED_ITEMS_V1" }
  let base := taxed (plain [1000, 2000] 300 50)
  let full := [fullTaxation, fullTaxation]
  let own (d : Doc) : Ask := { doc := d, source := some base, classes := full }
  -- The shares and the limits of the values.
  ([plain [], plain [1], plain [1, 1, 1] 2 1, plain [1, 1, 1] 1 3, plain [1, 2, 3, 4] 5 5, plain [7, 7, 7] 10 11,
    plain [100, 1, 1] 2 2,
      plain [1000, 2000] 2999, plain [1000, 2000] 3000, plain [1000, 2000] (-1), plain [1000, 2000] 0 3000,
      plain [1000, 2000] 0 3001,
      plain [1000, 2000] 0 (-1), plain [1000, 0], plain [1000, -1], plain [1000000000000], plain [1000000000001],
      plain [1000000000000, 1], plain [999999999999, 1] 0 1, plain [999999999998, 1] 0 1,
      plain (List.replicate 20 7) 13 17,
      plain (List.replicate 21 7), plain [12345, 100, 7000] 1001 777] : List Doc).map (fun d => { doc := d }) ++
  -- The layouts, with taxes and without them.
  ["SIMPLES_RESALE_ITEMS_V1", "SIMPLES_RESALE_ITEMS_V2", "ORDINARY_ASSESSED_ITEMS_V1", ""].flatMap (fun l =>
    [{ doc := { two with layout := l } }, own { base with layout := l }]) ++
  -- The payments.
  [pays [], pays [("CASH", 3000)], pays [("PIX", 3000)], pays [("CREDIT_CARD", 3000)], pays [("DEBIT_CARD", 3000)],
    pays [("BOLETO", 3000)], pays [("", 3000)], pays [("PIX", 2999)], pays [("PIX", 3001)],
    pays [("PIX", 3000), ("CASH", 1)],
    pays [("CASH", 3001), ("PIX", -1)], pays [("CASH", 1), ("PIX", 2999)], pays [("PIX", 2999), ("CASH", 1)],
    pays [("PIX", 3000), ("CASH", 0)],
    pays [("CASH", 1), ("CASH", 2), ("PIX", 3), ("CREDIT_CARD", 2994)],
    pays [("CASH", 1), ("CASH", 2), ("PIX", 3), ("CREDIT_CARD", 4), ("DEBIT_CARD", 2990)]] ++
  -- The head and the lines.
  ([{ two with head := { head55 with sku := "ITEM-0" } }, { two with head := { head55 with unit := "UN" } },
      { two with head := { head55 with quantity := 1 } }, { two with head := { head55 with amount := 1 } },
      { two with head := { head55 with ncm := "94033000" } },
      { two with head := { head55 with scenario := "SIMPLES_RESALE_CASH_2027_PRE_RTC" } },
      { two with head := { head55 with buyer := "" } }, { two with items := [{ amount := 3000, ncm := "27101259" }] },
      { two with items := [{ amount := 3000, unit := "X" }] },
      { two with items := [{ amount := 1000 }, { amount := 2000, quantity := 0 }] },
      { two with items := [{ amount := 1000, sku := "a" }, { amount := 2000 }] }] : List Doc).map (fun d =>
        { doc := d }) ++
  -- The consumer, by the final value.
  ([plain [60000, 40000] 0 0 head65, plain [60000, 40000] 1 0 head65, plain [60000, 39999] 0 0 head65,
    plain [60000, 39999] 0 1 head65,
      plain [60000, 40000] 0 0 { head65 with person := "52998224725" },
      plain [600000, 400000] 0 0 { head65 with person := "52998224725" },
      plain [600000, 400000] 1 0 { head65 with person := "52998224725" },
      plain [60000, 40000] 0 0 { head65 with buyer := "ZZTEST00000101" },
      plain [1000, 1000] 0 1 head65, plain [60000, 40000] 0 0, plain [1000, 1000] 0 1] : List Doc).map (fun d =>
        { doc := d }) ++
  -- The taxes: their own document, and another one.
  [own base, own (taxed (plain [1000, 2000] 301 50)), own (taxed (plain [1000, 2000] 300 51)),
   own (taxed (plain [1001, 2000] 300 50)),
    own (taxed (plain [1000, 2000, 1] 300 50)), own (taxed (plain [2000, 1000] 300 50)),
    own { base with head := { head55 with day := 20261230 } },
    own { base with payments := [⟨"CASH", 1⟩, ⟨"PIX", 2749⟩] }, { own base with inTotal := true },
    { own base with classes := [fullTaxation] },
    { own base with classes := [fullTaxation, ("200", "200001")] },
    { own base with classes := [("000", "000002"), fullTaxation] },
    { own base with classes := full ++ [fullTaxation] }, { own base with duties := "" },
    { own base with duties := "NOT_MET" },
    { own base with rounding := "" }, { own base with rounding := "DOWN" }, { own base with rounding := "EXACT" },
    { own base with last := 20271231 }] ++
  -- Another item at the same price: refused with the old taxes and accepted with its own.
  ([fun i => { i with sku := "ITEM-9" }, fun i => { i with ncm := "94036000" }, fun i => { i with unit := "KG" },
    fun i => { i with quantity := 999 }, fun i => { i with quantity := 1001 }, id] : List (Item → Item)).flatMap
      (fun change => [0, 1].flatMap fun place =>
        let d := { base with items := base.items.zipIdx.map fun x => if x.2 = place then change x.1 else x.1 }
        [own d, { doc := d, source := some d, classes := full }]) ++
  [20260101, 20251231, 20270101].map (fun day =>
    let d := { base with head := { head55 with day := day, scenario := Fis3Goods.scenarioAt day } }
    { doc := d, source := some d, classes := full, last := 20271231 })

def documentCases : Array Json := (asks.map fun a => vector a.json a.answer).toArray

/-- What the bytes of a document say about its payments, one line for each. -/
def paymentCases : Array Json :=
  let lists := methods.map (fun m => [m]) ++ [methods, methods.reverse, ["PIX", "PIX"], ["CASH", "CASH", "DEBIT_CARD"]]
  (lists.map fun l => vector (toJson l) (toJson (l.zipIdx.map fun x => [code x.1] ++ match card (x.2 + 1) x.1 with
    | none => ["", "", "", ""]
    | some c => [c.integration, c.acquirer, c.brand, c.approval]))).toArray

def centavos (v : Int) : String := toString (v / 100) ++ "." ++ Fis3Goods.padded 2 (v % 100).toNat

/-- The tax groups of each item and of the document, for the two layouts. -/
def groups (d : Doc) (cbs : Int) : Option (List (List String) × List String) := do
  let (_, t) ← d.allocate
  if d.layout = "SIMPLES_RESALE_ITEMS_V1" then
    some (d.items.map fun _ => ["1", "102", "49", "0.00", "49", "0.00"], [centavos t.document])
  else do
    let a ← match assess d (rates false 20261231 cbs) (d.items.map fun _ => fullTaxation) "MET" "HALF_UP" with
      | .ok a => some a
      | .error _ => none
    let state ← percent 100000
    let federal ← percent cbs
    let of (l : Fis3Operation.LineResult) (tax : String) : Int := Fis3Operation.added [l] tax (·.displayed)
    let all (tax : String) : Int := Fis3Operation.added a.result.lines tax (·.displayed)
    some (a.result.lines.map fun l => ["3", "41", "07", "07", "000", "000001", centavos l.base, state,
      centavos (of l "IBS_STATE"),
        "0.0000", "0.00", centavos (of l "IBS_STATE"), federal, centavos (of l "CBS")],
      [centavos t.document, centavos (a.result.lines.map (·.base)).sum, centavos (all "IBS_STATE"), "0.00",
        centavos (all "IBS_STATE"), centavos (all "CBS")])

def groupCases : Array Json :=
  let docs := [plain [1000, 2000] 300 50, plain [12345, 100, 7000] 1001 777, plain [1], plain [499], plain [500, 55]]
  let list := docs.flatMap fun d => [(d, (900000 : Int)), ({ d with layout := "ORDINARY_ASSESSED_ITEMS_V1" }, 900000)]
  let odd := ([900100, 900050, 900001, 1000000, 12345600] : List Int).map fun r =>
    ({ plain [100000] with layout := "ORDINARY_ASSESSED_ITEMS_V1" }, r)
  ((list ++ odd).map fun x => vector (Json.mkObj [("layout", x.1.layout), ("amounts", toJson x.1.values),
    ("discount", x.1.discount), ("freight", x.1.freight), ("cbs", x.2)]) (match groups x.1 x.2 with
    | some (lines, total) => Json.mkObj [("lines", toJson lines), ("total", toJson total)]
    | none => Json.mkObj [("lines", toJson ([] : List String)), ("total", toJson ([] : List String))])).toArray

def percentCases : Array Json :=
  let list : List Int := [0, 1, 50, 99, 100, 101, 150, 9900, 10000, 99900, 100000, 100001, 900000, 999900, 999999,
    1000000, 1000100,
    12345600, 12345678, 99999900, 100000000]
  #[vector (toJson list) (toJson (list.map fun r => (percent r).getD ""))]

def vectors : List Vectors :=
  [⟨"fis3/goods-document", ["B-BR-FIS-260", "B-BR-FIS-261", "B-BR-FIS-262", "B-BR-FIS-263"], documentCases⟩,
    ⟨"fis3/payment-groups", ["B-BR-FIS-262"], paymentCases⟩, ⟨"fis3/tax-groups", ["B-BR-FIS-263"], groupCases⟩,
    ⟨"fis3/tax-percent", ["B-BR-FIS-263"], percentCases⟩]

end Abastevo.Fis3Document

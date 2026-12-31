import Abastevo.Kernel.Contract

/-! Fuelings: products, units, totals and amounts (`docs/enterprise/modules/fuelings.md`, BR-FUEL-003, 005, 008). -/

namespace Abastevo.FuelingsValues

open Lean

inductive Product
  | arla32 | cng | dieselS10 | dieselS500 | electricity | ethanol | gasolineAdditived | gasolinePremium
  | gasolineRegular
  deriving DecidableEq, Repr

namespace Product
/-- In the order of their codes. -/
def all : List Product :=
  [arla32, cng, dieselS10, dieselS500, electricity, ethanol, gasolineAdditived, gasolinePremium, gasolineRegular]
def code : Product → String
  | arla32 => "ARLA_32" | cng => "CNG" | dieselS10 => "DIESEL_S10" | dieselS500 => "DIESEL_S500"
  | electricity => "ELECTRICITY" | ethanol => "ETHANOL" | gasolineAdditived => "GASOLINE_ADDITIVED"
  | gasolinePremium => "GASOLINE_PREMIUM_GRADE" | gasolineRegular => "GASOLINE_REGULAR"
def unit : Product → String | cng => "M3" | electricity => "KWH" | _ => "L"
def category : Product → String
  | cng => "GAS_FUEL" | electricity => "ELECTRICITY" | arla32 => "ADDITIVE" | _ => "LIQUID_FUEL"
end Product

/-! ### A quantity has the unit of its product (BR-FUEL-003) -/

/-- One million litres, in millilitres. -/
def maxQuantity : Int := 1000000000

inductive Read | unknownProduct | otherUnit | outOfRange | quantity (p : Product) (amount : Int)
  deriving DecidableEq

/-- `domain.NewQuantity`. -/
def quantity (code unit : String) (amount : Int) : Read :=
  match Product.all.find? (·.code = code) with
  | none => .unknownProduct
  | some p =>
    if unit ≠ p.unit then .otherUnit else if amount < 1 ∨ maxQuantity < amount then .outOfRange else .quantity p amount

theorem product_of_its_code (p : Product) : Product.all.find? (·.code = p.code) = some p := by cases p <;> decide

/-- Another unit is refused by name, also when the number would fit, so no quantity is converted in silence. -/
@[rule "BR-FUEL-003"]
theorem another_unit_is_refused (p : Product) (unit : String) (amount : Int) (h : unit ≠ p.unit) :
    quantity p.code unit amount = .otherUnit := by simp [quantity, product_of_its_code, h]

/-- What is stored is the number that was sent, for a known product in its only unit. -/
@[rule "BR-FUEL-003"]
theorem an_accepted_quantity_is_unchanged (code unit : String) (n : Int) (p : Product) (stored : Int)
    (h : quantity code unit n = .quantity p stored) : stored = n ∧ unit = p.unit ∧ code = p.code ∧ 0 < stored := by
  unfold quantity at h
  split at h
  · simp at h
  · rename_i q found
    repeat' split at h
    all_goals simp at h
    obtain ⟨e, n'⟩ := h
    subst e; subst n'
    have := List.find?_some found
    simp_all
    omega

/-! ### What may be added (BR-FUEL-005)

BR-FUEL-004 is not proved here: the volumes and intervals of the product leave the additive out in SQL. -/

abbrev Item := Product × Int

def amounts (l : List Item) : Int := (l.map (·.2)).sum

/-- `domain.SumByProduct`: one line for each product that was bought. -/
def byProduct (l : List Item) : List Item :=
  Product.all.filterMap fun p =>
    if (l.filter fun i => decide (i.1 = p)) = [] then none else some (p, amounts (l.filter fun i => decide (i.1 = p)))

/-- `domain.SumCompatible`: category, unit and sum, or nothing. -/
def together (l : List Item) : Option (String × String × Int) :=
  match l with
  | [] => none
  | first :: _ =>
    if l.all fun i => decide (i.1.category = first.1.category ∧ i.1.unit = first.1.unit) then
      some (first.1.category, first.1.unit, amounts l)
    else none

/-- A total across products is of one category and one unit. -/
@[rule "BR-FUEL-005"]
theorem a_total_is_of_one_category_and_unit (l : List Item) (c u : String) (n : Int) (h : together l = some (c, u, n)) :
    n = amounts l ∧ ∀ i ∈ l, i.1.category = c ∧ i.1.unit = u := by
  unfold together at h
  split at h
  · simp at h
  · split at h
    · rename_i same
      simp at h
      obtain ⟨a, b, e⟩ := h
      subst a; subst b
      exact ⟨e.symm, fun i hi => by simpa using List.all_eq_true.mp same i hi⟩
    · simp at h

/-- An additive bought with a fuel has no total with it, although both are litres. -/
@[rule "BR-FUEL-005"]
theorem an_additive_never_adds_to_a_fuel (l : List Item) (a f : Item) (ha : a ∈ l) (hf : f ∈ l)
    (additive : a.1 = .arla32) (fuel : f.1 ≠ .arla32) : together l = none := by
  cases t : together l with
  | none => rfl
  | some x =>
    obtain ⟨c, u, n⟩ := x
    have one := (a_total_is_of_one_category_and_unit l c u n t).2
    have x := (one a ha).1
    have y := (one f hf).1
    rw [additive] at x
    rw [← x] at y
    revert fuel y
    cases f.1 <;> simp [Product.category]

/-- Every product keeps its own line, and the line is the sum of its fuelings only. -/
@[rule "BR-FUEL-005"]
theorem each_product_has_its_own_total (l : List Item) (p : Product) (n : Int) :
    (p, n) ∈ byProduct l ↔ (∃ i ∈ l, i.1 = p) ∧ n = amounts (l.filter fun i => decide (i.1 = p)) := by
  have known : p ∈ Product.all := by cases p <;> decide
  simp only [byProduct, List.mem_filterMap]
  constructor
  · rintro ⟨q, _, h⟩
    split at h
    · simp at h
    · rename_i some_
      simp at h
      obtain ⟨e, s⟩ := h
      subst e
      refine ⟨?_, s.symm⟩
      simpa [List.filter_eq_nil_iff] using some_
  · rintro ⟨⟨i, hi, e⟩, s⟩
    refine ⟨p, known, ?_⟩
    have some_ : ¬ (l.filter fun i => decide (i.1 = p)) = [] := by
      intro none
      have := List.filter_eq_nil_iff.mp none i hi
      simp [e] at this
    simp [some_, s]

/-! ### Amounts (BR-FUEL-008) -/

structure Amounts where
  quantity : Int
  paid : Int
  discount : Option Int
  price : Option Int

def gross (a : Amounts) : Int := a.paid + a.discount.getD 0

/-- What quantity and price say, to the nearest centavo. -/
def expected (a : Amounts) (price : Int) : Int := (a.quantity * price + 5000) / 10000

def difference (a : Amounts) (price : Int) : Int := ((gross a - expected a price).natAbs : Int)

/-- `domain.Reconcile`: only a price can contradict the paid total. -/
def warns (a : Amounts) : Bool := a.price.any fun price => decide (1 < difference a price)

/-- The warning means a real difference of a centavo and a half or more, and its absence one of no more. The exact
product decides, not a rounded one. -/
@[rule "BR-FUEL-008"]
theorem the_warning_is_about_a_real_difference (a : Amounts) (price : Int) (h : a.price = some price) :
    (warns a = true → 15000 ≤ (10000 * gross a - a.quantity * price).natAbs) ∧
      (warns a = false → (10000 * gross a - a.quantity * price).natAbs ≤ 15000) := by
  have answer : warns a = decide (1 < difference a price) := by simp [warns, h]
  rw [answer]
  have near : ∀ x g : Int, (1 < ((g - (x + 5000) / 10000).natAbs : Int) → 15000 ≤ (10000 * g - x).natAbs) ∧
      (¬ 1 < ((g - (x + 5000) / 10000).natAbs : Int) → (10000 * g - x).natAbs ≤ 15000) := by
    intro x g; constructor <;> intro w <;> omega
  constructor <;> intro w
  · exact (near _ _).1 (of_decide_eq_true w)
  · exact (near _ _).2 (of_decide_eq_false w)

/-- A discount written apart, or already inside the paid total, gives the same answer. -/
@[rule "BR-FUEL-008"]
theorem a_discount_is_part_of_what_was_charged (a b : Amounts) (q : a.quantity = b.quantity) (p : a.price = b.price)
    (g : gross a = gross b) : warns a = warns b := by
  have same : ∀ price, difference a price = difference b price := by intro price; simp [difference, expected, q, g]
  simp [warns, p, same]

/-! ### Cases for the code -/

def quantityCases : Array Json :=
  let codes := Product.all.map Product.code ++ ["GASOLINE_PREMIUM", "diesel_s10", ""]
  let answer (code unit : String) (n : Int) := vector (Json.mkObj [("product", code), ("unit", unit),
      ("amount", toJson n)])
    (match quantity code unit n with
      | .unknownProduct => "UNKNOWN" | .otherUnit => "UNIT" | .outOfRange => "RANGE" | .quantity _ v =>
        Json.str (toString v))
  ((codes.flatMap fun code => ["L", "M3", "KWH", "KG", "l", ""].map fun unit => answer code unit 40000) ++
    (Product.all.flatMap fun p => [-1, 0, 1, maxQuantity, maxQuantity + 1].map fun n => answer p.code p.unit n)).toArray

def totalCases : Array Json :=
  let pairs := Product.all.flatMap fun p => Product.all.map fun q => [(p, 40000), (q, 250)]
  let lists : List (List Item) := [[], [(.arla32, 9000)], [(.dieselS10, 1), (.dieselS10, 2), (.dieselS500, 5)],
    [(.gasolineRegular, 1), (.ethanol, 2), (.gasolinePremium, 3), (.gasolineAdditived, 4), (.gasolineRegular, 5)],
    [(.dieselS10, 40000), (.arla32, 9000), (.dieselS10, 30000)],
      [(.dieselS10, maxQuantity), (.dieselS500, maxQuantity)]] ++ pairs
  (lists.map fun l => vector
    (Json.arr (l.map fun i => Json.mkObj [("product", i.1.code), ("amount", toJson i.2)]).toArray)
    (Json.mkObj <| [("products", Json.mkObj ((byProduct l).map fun i => (i.1.code, toJson i.2)))] ++
      (match together l with
        | none => []
        | some (c, u, n) => [("category", Json.str c), ("unit", Json.str u), ("total", toJson n)]))).toArray

def amountCases : Array Json :=
  -- 150 L at 6.490 are 973.50; the paid totals walk over one, one and a half and two centavos.
  let near := [97347, 97348, 97349, 97350, 97351, 97352, 97353, 0, 96850].flatMap fun (paid : Int) =>
    [none, some 0, some 1, some 500].map fun discount => (⟨150000, paid, discount, some 6490⟩ : Amounts)
  let halves := [(1, 5000), (1, 4999), (1, 15000), (3, 4999), (37415, 5899), (333, 5899),
      (1000000000, 1000)].flatMap fun (q, p) =>
    [0, 1, 2, 3, 22071, 100000000].map fun (paid : Int) => (⟨q, paid, none, some p⟩ : Amounts)
  let bare := [none, some 500].map fun discount => (⟨150000, 97350, discount, none⟩ : Amounts)
  ((near ++ halves ++ bare).map fun a => vector
    (Json.mkObj <| [("quantity", toJson a.quantity), ("paid", toJson a.paid)] ++
      (a.discount.map fun d => ("discount", toJson d)).toList ++ (a.price.map fun p => ("price", toJson p)).toList)
    (Json.mkObj <| [("gross", toJson (gross a)), ("warns", Json.bool (warns a))] ++ (match a.price with
      | none => []
      | some p => [("expected", toJson (expected a p)), ("difference", toJson (difference a p))]))).toArray

def vectors : List Vectors :=
  [ ⟨"fuelings/quantity-unit", ["BR-FUEL-003"], quantityCases⟩,
    ⟨"fuelings/purchased-total", ["BR-FUEL-005"], totalCases⟩,
    ⟨"fuelings/amounts", ["BR-FUEL-008"], amountCases⟩ ]

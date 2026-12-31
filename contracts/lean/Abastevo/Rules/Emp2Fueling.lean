import Abastevo.Rules.FuelingsValues

/-! EMP-FUEL-002: the arithmetic of an accepted fueling (`docs/enterprise/contract.md`,
`internal/modules/fueling/domain/arithmetic.go`). The rounding itself is the model of BR-FUEL-008. -/

namespace Abastevo.Emp2Fueling

open Lean FuelingsValues

/-- The exact price in thousandths of a real, in its lowest terms. -/
def derived (paid quantity : Nat) : Nat × Nat :=
  let common := Nat.gcd (paid * 10000) quantity
  (paid * 10000 / common, quantity / common)

/-- What the server keeps beside the numbers that were entered. -/
structure Kept where
  gross : Int
  /-- With a price: what it says, and how far the total is from it. -/
  priced : Option (Int × Int)
  /-- Without a price: the exact one that follows from the total. -/
  exact : Option (Nat × Nat)
  warning : Bool
  deriving DecidableEq, Repr

def reconcile (paid quantity : Nat) (discount price : Option Nat) : Kept :=
  let a : Amounts := ⟨quantity, paid, discount.map Int.ofNat, price.map Int.ofNat⟩
  match price with
  | some p => ⟨gross a, some (expected a p, difference a p), none, warns a⟩
  | none => ⟨gross a, none, some (derived paid quantity), false⟩

/-- With a price, the kept value is the one nearest to quantity times price, a half going up, and the warning is there
exactly when what was paid, with the discount, is more than one centavo away from it. -/
@[rule "B-BR-EMP-264"]
theorem more_than_one_centavo_away_is_a_warning (paid quantity price : Nat) (discount : Option Nat) :
    ∃ e d : Int, (reconcile paid quantity discount (some price)).priced = some (e, d) ∧
      10000 * e ≤ quantity * price + 5000 ∧ (quantity * price : Int) + 5000 < 10000 * (e + 1) ∧
      ((reconcile paid quantity discount (some price)).warning = true ↔
        (paid + discount.getD 0 : Int) < e - 1 ∨ e + 1 < (paid + discount.getD 0 : Int)) := by
  refine ⟨_, _, rfl, ?_, ?_, ?_⟩
  · simp only [expected]; omega
  · simp only [expected]; omega
  · have same : (discount.map Int.ofNat).getD 0 = ((discount.getD 0 : Nat) : Int) := by cases discount <;> rfl
    simp only [reconcile, warns, Option.map_some, Option.any_some, decide_eq_true_eq, difference, gross, expected, same,
      Int.ofNat_eq_natCast]
    omega

/-- A total that is exactly quantity times price, before the discount, never warns. -/
@[rule "B-BR-EMP-264"]
theorem an_exact_total_never_warns (paid quantity price : Nat) (discount : Option Nat)
    (h : quantity * price = 10000 * (paid + discount.getD 0)) :
    (reconcile paid quantity discount (some price)).warning = false := by
  obtain ⟨e, d, _, low, high, iff⟩ := more_than_one_centavo_away_is_a_warning paid quantity price discount
  have same : ((quantity * price : Nat) : Int) = ((10000 * (paid + discount.getD 0) : Nat) : Int) := congrArg _ h
  rw [Int.natCast_mul] at same
  rw [← Bool.not_eq_true, iff]
  omega

/-- Without a price nothing is compared and nothing warns: only the exact quotient of what was paid is kept, with no
rounding and in its lowest terms. The discount does not enter it. -/
@[rule "B-BR-EMP-264"]
theorem the_derived_price_is_exact (paid quantity : Nat) (discount : Option Nat) (some_ : 0 < quantity) :
    ∃ n d : Nat, reconcile paid quantity discount none =
        ⟨paid + (discount.getD 0 : Nat), none, some (n, d), false⟩ ∧
      n * quantity = 10000 * paid * d ∧ 0 < d ∧ Nat.gcd n d = 1 := by
  have pos : 0 < Nat.gcd (paid * 10000) quantity := Nat.gcd_pos_of_pos_right _ some_
  refine ⟨paid * 10000 / Nat.gcd (paid * 10000) quantity, quantity / Nat.gcd (paid * 10000) quantity, ?_, ?_, ?_, ?_⟩
  · cases discount <;> rfl
  · obtain ⟨a, ha⟩ := Nat.gcd_dvd_left (paid * 10000) quantity
    obtain ⟨b, hb⟩ := Nat.gcd_dvd_right (paid * 10000) quantity
    have left : paid * 10000 / Nat.gcd (paid * 10000) quantity = a := Nat.div_eq_of_eq_mul_right pos ha
    have right : quantity / Nat.gcd (paid * 10000) quantity = b := Nat.div_eq_of_eq_mul_right pos hb
    rw [left, right, Nat.mul_comm 10000 paid]
    generalize Nat.gcd (paid * 10000) quantity = g at ha hb
    calc a * quantity = a * (g * b) := by rw [← hb]
      _ = g * a * b := by rw [← Nat.mul_assoc, Nat.mul_comm a g]
      _ = paid * 10000 * b := by rw [← ha]
  · exact Nat.div_pos (Nat.gcd_le_right _ some_) pos
  · exact Nat.gcd_div_gcd_div_gcd_of_pos_right some_

/-! ### Cases -/

def Kept.json (k : Kept) : Json :=
  let amount (n : Int) := toJson n
  Json.mkObj <| [("gross", amount k.gross), ("warning", if k.warning then "ARITHMETIC_MISMATCH" else ""),
      ("derived", (k.exact.map fun (n, d) => if d = 1 then toString n else s!"{n}/{d}").getD "")] ++
    (k.priced.map fun (e, d) => [("expected", amount e), ("difference", amount d)]).getD []

def arithmeticCases : Array Json := Id.run do
  let mut out := #[]
  let one (product : Product) (quantity paid : Nat) (discount price : Option Nat) : Json :=
    let given_ := (discount.map fun d => ("discount", toJson d)).toList ++
      (price.map fun p => ("price", toJson p)).toList
    vector (Json.mkObj <| [("product", Json.str product.code), ("unit", Json.str product.unit),
      ("quantity", toJson quantity), ("paid", toJson paid)] ++ given_) (reconcile paid quantity discount price).json
  -- Every product, so also energy and gas; 40 units at 6.000 are 240.00.
  for product in Product.all do
    for paid in [23998, 23999, 24000, 24001, 24002] do
      out := out.push (one product 40000 paid none (some 6000))
    out := out.push (one product 40000 24000 none none)
  -- The half of a centavo on both sides.
  for (quantity, price) in [(1, 4999), (1, 5000), (1, 14999), (1, 15000), (3, 1667), (3, 1666)] do
    for paid in [0, 1, 2, 3, 4] do
      out := out.push (one .dieselS10 quantity paid none (some price))
  for discount in [none, some 0, some 1, some 2, some 500] do
    for paid in [23500, 23998, 24000] do
      out := out.push (one .ethanol 40000 paid discount (some 6000))
      out := out.push (one .ethanol 40000 paid discount none)
  for (quantity, paid) in [(1, 0), (3, 1), (7, 1), (30000, 1), (30001, 24000), (10000, 3), (999, 333),
      (1000000000, 1)] do
    out := out.push (one .dieselS10 quantity paid none none)
  return out

def vectors : List Vectors := [⟨"emp2/fueling-arithmetic", ["B-BR-EMP-264"], arithmeticCases⟩]

end Abastevo.Emp2Fueling

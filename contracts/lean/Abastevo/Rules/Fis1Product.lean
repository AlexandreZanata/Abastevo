import Abastevo.Kernel.Contract

/-! The declared product of a stock item (B-BR-FIS-029, `docs/enterprise/fiscal/products.md`;
`domain/product/profile.go`). A right shape says nothing about the classification or the tax of the item. -/

namespace Abastevo.Fis1Product

open Lean

abbrev digit (c : Char) : Prop := 48 ≤ c.toNat ∧ c.toNat ≤ 57
abbrev printable (c : Char) : Prop := (32 ≤ c.toNat ∧ c.toNat ≤ 126) ∨ (161 ≤ c.toNat ∧ c.toNat ≤ 255 ∧ c.toNat ≠ 173)

/-- Only digits, and not every one of them zero. -/
abbrev number (s : List Char) : Prop := (∀ c ∈ s, digit c) ∧ ∃ c ∈ s, c ≠ '0'

def value (c : Char) : Nat := c.toNat - 48

/-- The sum from the right: the check digit counts once, the next one three times, and so on. -/
def weighted : Nat → List Char → Nat
  | _, [] => 0
  | w, c :: rest => value c * w + weighted (4 - w) rest

def gtin (s : List Char) : Bool :=
  decide (s.length ∈ [8, 12, 13, 14]) && decide (number s) && decide (weighted 1 s.reverse % 10 = 0)

structure Profile where
  description : List Char
  ncm : List Char
  origin : List Char
  gtin : List Char
  cest : List Char
  deriving DecidableEq, Repr

/-- `Profile.Valid`. -/
def Profile.valid (p : Profile) : Bool :=
  decide (p.description ≠ [] ∧ p.description.length ≤ 120 ∧ p.description.head? ≠ some ' ' ∧
    p.description.getLast? ≠ some ' ' ∧ ∀ c ∈ p.description, printable c) &&
  decide (p.origin ∈ ["0", "1", "2", "3", "4", "5", "6", "7", "8"].map (·.toList)) &&
  decide (p.ncm.length = 8 ∧ number p.ncm) && decide (p.cest = [] ∨ (p.cest.length = 7 ∧ number p.cest)) &&
  (decide (p.gtin = "SEM GTIN".toList) || Fis1Product.gtin p.gtin)

/-- A declaration never has an empty classification: the eight digits, the origin and the code (or the written statement
that there is none) all have to be there. Only the CEST can be left out. -/
@[rule "B-BR-FIS-029"]
theorem a_declaration_leaves_nothing_implicit (p : Profile) (h : p.valid = true) :
    p.description ≠ [] ∧ (p.ncm.length = 8 ∧ number p.ncm) ∧ p.origin ≠ [] ∧
      (p.gtin = "SEM GTIN".toList ∨ gtin p.gtin = true) ∧ (p.cest = [] ∨ (p.cest.length = 7 ∧ number p.cest)) := by
  simp only [Profile.valid, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at h
  obtain ⟨⟨⟨⟨a, b⟩, c⟩, d⟩, e⟩ := h
  refine ⟨a.1, c, ?_, e, d⟩
  intro o; rw [o] at b; exact absurd b (by decide)

theorem weighted_mod (w : Nat) (before after : List Char) (c d : Char) (hw : w = 1 ∨ w = 3) :
    ∃ k, (k = 1 ∨ k = 3) ∧ ∃ rest, weighted w (before ++ c :: after) = rest + value c * k ∧
      weighted w (before ++ d :: after) = rest + value d * k := by
  induction before generalizing w with
  | nil => exact ⟨w, hw, weighted (4 - w) after, by simp [weighted, Nat.add_comm], by simp [weighted, Nat.add_comm]⟩
  | cons x rest ih =>
    obtain ⟨k, hk, r, a, b⟩ := ih (4 - w) (by omega)
    exact ⟨k, hk, value x * w + r, by simp only [List.cons_append, weighted, a]; omega,
      by simp only [List.cons_append, weighted, b]; omega⟩

/-- One digit typed wrong is always noticed: two valid codes never differ in a single place. -/
@[rule "B-BR-FIS-029"]
theorem one_wrong_digit_is_noticed (before after : List Char) (c d : Char) (hc : gtin (before ++ c :: after) = true)
    (hd : gtin (before ++ d :: after) = true) : value c = value d := by
  simp only [gtin, Bool.and_eq_true, decide_eq_true_eq] at hc hd
  have range : ∀ (l : List Char), number l → ∀ x ∈ l, value x < 10 := by
    intro l h x m; have := h.1 x m; unfold value; omega
  have lc := range _ hc.1.2 c (by simp)
  have ld := range _ hd.1.2 d (by simp)
  have sc := hc.2; have sd := hd.2
  simp only [List.reverse_append, List.reverse_cons, List.append_assoc, List.singleton_append] at sc sd
  obtain ⟨k, hk, r, a, b⟩ := weighted_mod 1 after.reverse before.reverse c d (.inl rfl)
  rw [a] at sc; rw [b] at sd
  rcases hk with rfl | rfl <;> omega

/-! ### Cases for the code -/

def str (s : List Char) : String := String.ofList s

def cases_ : List Json :=
  let one (p : Profile) : Json := vector (Json.mkObj [("description", str p.description), ("ncm", str p.ncm),
    ("origin", str p.origin), ("gtin", str p.gtin), ("cest", str p.cest)]) p.valid
  let good : Profile := ⟨"Oil filter".toList, "84212300".toList, ['0'], "SEM GTIN".toList, []⟩
  let whole := "7891000315507".toList
  let texts : List (List Char) := [[], ['x'], List.replicate 120 'x', List.replicate 121 'x',
    List.replicate 120 (Char.ofNat 231), List.replicate 121 (Char.ofNat 231), " x".toList, "x ".toList, "a b".toList,
    ['a', Char.ofNat 9, 'b'], ['a', Char.ofNat 127], ['a', Char.ofNat 160], ['a', Char.ofNat 161],
    ['a', Char.ofNat 173], ['a', Char.ofNat 255], ['a', Char.ofNat 256]]
  let gtins := ["", "SEM GTIN", "sem gtin", "SEM  GTIN", "96385074", "036000291452", "7891000315507", "17891000315504",
    "00000000", "0000000000000", "9638507", "963850741", "03600029145", "178910003155041", "7891000A15507", "00000017",
    "10000007", "00000000000017", "7891000315507 "]
  let turned (i : Nat) : List Char :=
    whole.set i (if whole.getD i '0' = '9' then '0' else Char.ofNat ((whole.getD i '0').toNat + 1))
  [one good] ++ texts.map (fun t => one { good with description := t }) ++
  ["", "84212300", "00000000", "8421230", "842123000", "8421230A", "00000001", "8421 300"].map
    (fun t : String => one { good with ncm := t.toList }) ++
  ["", "0", "1", "2", "3", "4", "5", "6", "7", "8", "9", "00", "A"].map
    (fun t : String => one { good with origin := t.toList }) ++
  ["", "0100100", "0000000", "010010", "01001000", "010010A"].map
    (fun t : String => one { good with cest := t.toList }) ++
  gtins.map (fun t : String => one { good with gtin := t.toList }) ++
  (List.range 13).map (fun i => one { good with gtin := turned i }) ++
  (List.range 12).map (fun i =>
    one { good with gtin := (whole.set i (whole.getD (i + 1) '0')).set (i + 1) (whole.getD i '0') })

def vectors : List Vectors := [⟨"fis1/product-profile", ["B-BR-FIS-029"], cases_.toArray⟩]

end Abastevo.Fis1Product

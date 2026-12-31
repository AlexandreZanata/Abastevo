import Abastevo.Kernel.Contract

/-! Exact values: canonical integers, the consistency check and the division of
an amount (`docs/enterprise/business-rules.md` §4). -/

namespace Abastevo.Money

open Lean

/-! ### Canonical text (BR-MONEY-001, 002, 003, 010) -/

def maxTotal : Nat := 1000000000000
def maxQuantity : Nat := 1000000000
def maxPrice : Nat := 1000000

def digit (c : Char) : Nat := c.toNat - 48

/-- The number that reversed digits write: the units come first. -/
def units : List Char → Nat
  | [] => 0
  | c :: rest => digit c + 10 * units rest

/-- `orgvalue.parse`: digits only, no sign, no point, no leading zero. -/
def parse (low high : Nat) (text : List Char) : Option Nat :=
  if text = [] ∨ 19 < text.length ∨ (1 < text.length ∧ text.head? = some '0') ∨ text.any (!·.isDigit) = true then none
  else if low ≤ units text.reverse ∧ units text.reverse ≤ high then some (units text.reverse) else none

@[rule "BR-MONEY-010"]
theorem an_accepted_value_is_inside_its_bounds (low high n : Nat) (text : List Char)
    (h : parse low high text = some n) : low ≤ n ∧ n ≤ high := by
  simp only [parse] at h
  split at h
  · simp at h
  · split at h <;> simp_all

/-- A decimal text is refused. It is never cut or rounded to fit. -/
@[rule "BR-MONEY-001" "BR-MONEY-002" "BR-MONEY-003" "BR-MONEY-010"]
theorem anything_but_digits_is_refused (low high : Nat) (text : List Char) (c : Char)
    (inside : c ∈ text) (other : c.isDigit = false) : parse low high text = none := by
  have : text.any (!·.isDigit) = true := List.any_eq_true.mpr ⟨c, inside, by simp [other]⟩
  simp [parse, this]

theorem digit_value (c : Char) (h : c.isDigit = true) : digit c ≤ 9 ∧ (digit c = 0 → c = '0') := by
  simp only [Char.isDigit, Bool.and_eq_true, decide_eq_true_eq, ge_iff_le, UInt32.le_iff_toNat_le] at h
  have low : 48 ≤ c.toNat := h.1
  have high : c.toNat ≤ 57 := h.2
  refine ⟨by simp only [digit]; omega, fun z => ?_⟩
  have : c.toNat = '0'.toNat := by simp only [digit] at z; show c.toNat = 48; omega
  exact Char.ext (UInt32.toNat_inj.mp this)

theorem digit_injective (a b : Char) (ha : a.isDigit = true) (hb : b.isDigit = true) (h : digit a = digit b) :
    a = b := by
  simp only [Char.isDigit, Bool.and_eq_true, decide_eq_true_eq, ge_iff_le, UInt32.le_iff_toNat_le] at ha hb
  have la : 48 ≤ a.toNat := ha.1
  have lb : 48 ≤ b.toNat := hb.1
  have : a.toNat = b.toNat := by simp only [digit] at h; omega
  exact Char.ext (UInt32.toNat_inj.mp this)

/-- Reversed digits whose highest one is not zero write more than zero. -/
theorem units_positive (text : List Char) (some_ : text ≠ []) (all : ∀ c ∈ text, c.isDigit = true)
    (top : text.getLast? ≠ some '0') : 0 < units text := by
  induction text with
  | nil => exact absurd rfl some_
  | cons c rest ih =>
    simp only [units]
    by_cases r : rest = []
    · subst r
      have := digit_value c (all c (by simp))
      have : digit c ≠ 0 := fun z => top (by simp [this.2 z])
      omega
    · have := ih r (fun d hd => all d (by simp [hd])) (by rwa [List.getLast?_cons_of_ne_nil r] at top)
      omega

theorem units_injective (a b : List Char) (da : ∀ c ∈ a, c.isDigit = true) (db : ∀ c ∈ b, c.isDigit = true)
    (ta : a.getLast? ≠ some '0') (tb : b.getLast? ≠ some '0') (h : units a = units b) : a = b := by
  induction a generalizing b with
  | nil =>
    by_cases e : b = []
    · exact e.symm
    · have := units_positive b e db tb; simp only [units] at h; omega
  | cons c rest ih =>
    cases b with
    | nil => have := units_positive (c :: rest) (by simp) da ta; simp only [units] at h this; omega
    | cons d other =>
      have hc := digit_value c (da c (by simp))
      have hd := digit_value d (db d (by simp))
      simp only [units] at h
      have same : digit c = digit d := by omega
      have tail : units rest = units other := by omega
      have cd := digit_injective c d (da c (by simp)) (db d (by simp)) same
      subst cd
      congr 1
      apply ih other (fun x hx => da x (by simp [hx])) (fun x hx => db x (by simp [hx])) _ _ tail
      · by_cases r : rest = []
        · simp [r]
        · rwa [List.getLast?_cons_of_ne_nil r] at ta
      · by_cases r : other = []
        · simp [r]
        · rwa [List.getLast?_cons_of_ne_nil r] at tb

theorem parse_shape (low high n : Nat) (text : List Char) (h : parse low high text = some n) :
    text ≠ [] ∧ (∀ c ∈ text, c.isDigit = true) ∧ (text.length ≤ 1 ∨ text.head? ≠ some '0') ∧
    units text.reverse = n := by
  simp only [parse] at h
  split at h
  · simp at h
  · rename_i shape
    simp only [not_or, not_and, List.any_eq_true, Bool.not_eq_true', not_exists] at shape
    refine ⟨shape.1, fun c hc => ?_, ?_, ?_⟩
    · have := shape.2.2.2 c hc; simpa using this
    · by_cases one : text.length ≤ 1
      · exact .inl one
      · exact .inr (shape.2.2.1 (by omega))
    · split at h <;> simp_all

/-- One value has one spelling: `007`, `7.0` and `+7` are not other ways to write `7`. -/
@[rule "BR-MONEY-010"]
theorem one_value_has_one_spelling (low high n : Nat) (a b : List Char) (ha : parse low high a = some n)
    (hb : parse low high b = some n) : a = b := by
  obtain ⟨na, da, za, va⟩ := parse_shape _ _ _ _ ha
  obtain ⟨nb, db, zb, vb⟩ := parse_shape _ _ _ _ hb
  have zero : ∀ t : List Char, t ≠ [] → (t.length ≤ 1 ∨ t.head? ≠ some '0') → (∀ c ∈ t, c.isDigit = true) →
      t = ['0'] ∨ (t.reverse.getLast? ≠ some '0') := by
    intro t nt zt _
    rw [List.getLast?_reverse]
    cases zt with
    | inr h => exact .inr h
    | inl h =>
      match t, nt, h with
      | [c], _, _ => by_cases e : c = '0'
                     · exact .inl (by rw [e])
                     · exact .inr (by simp [e])
  have rev : ∀ t : List Char, (∀ c ∈ t, c.isDigit = true) → ∀ c ∈ t.reverse, c.isDigit = true :=
    fun t h c hc => h c (List.mem_reverse.mp hc)
  cases zero a na za da with
  | inl ea =>
    cases zero b nb zb db with
    | inl eb => rw [ea, eb]
    | inr tb =>
      have := units_positive b.reverse (by simpa using nb) (rev b db) tb
      subst ea; simp [units, digit] at va; omega
  | inr ta =>
    cases zero b nb zb db with
    | inl eb =>
      have := units_positive a.reverse (by simpa using na) (rev a da) ta
      subst eb; simp [units, digit] at vb; omega
    | inr tb =>
      exact List.reverse_inj.mp (units_injective _ _ (rev a da) (rev b db) ta tb (by rw [va, vb]))

/-! ### The consistency check (BR-MONEY-004, 005, 006) -/

/-- The facts of one record. An absent fact stays absent; it is not zero. -/
structure Record where
  paid : Option Int
  quantity : Option Int
  price : Option Int
  discount : Option Int
  /-- The unit is one of the financial profile: `L` or `M3`. -/
  unit : String

structure Answer where
  paid : Option Int
  gross : Option Int
  expected : Option Int
  difference : Option Int
  /-- The price that paid and quantity imply, as an exact fraction. -/
  derived : Option (Nat × Nat)
  warning : Bool
  unknown : String

def within (value : Option Int) (low high : Nat) : Bool :=
  match value with
  | none => true
  | some n => decide ((low : Int) ≤ n) && decide (n ≤ (high : Int))

/-- Half up, from thousandths of a unit and of a real to centavos. -/
def expected (quantity price : Int) : Int := (quantity * price + 5000) / 10000

def derive (paid quantity : Nat) : Nat × Nat :=
  let common := Nat.gcd (paid * 10000) quantity
  (paid * 10000 / common, quantity / common)

/-- `orgvalue.Reconcile`. -/
def reconcile (r : Record) : Option Answer :=
  if within r.paid 0 maxTotal && within r.discount 0 maxTotal && within r.quantity 1 maxQuantity &&
      within r.price 1 maxPrice && (r.unit == "L" || r.unit == "M3") then
    let gross := match r.paid, r.discount with
      | some p, some d => some (p + d)
      | _, _ => none
    let wanted := match r.quantity, r.price with
      | some q, some p => some (expected q p)
      | _, _ => none
    let difference := match gross, wanted with
      | some g, some e => some ((g - e).natAbs : Int)
      | _, _ => none
    some {
      paid := r.paid, gross, expected := wanted, difference
      derived := match r.price, r.paid, r.quantity with
        | none, some p, some q => some (derive p.toNat q.toNat)
        | _, _, _ => none
      warning := match difference with
        | some d => decide (1 < d)
        | none => false
      unknown :=
        if r.paid.isNone then "paid-total-missing"
        else if r.quantity.isNone then "quantity-missing"
        else if r.discount.isNone then "discount-missing"
        else if r.price.isNone then "unit-price-missing"
        else "" }
  else none

/-- The expected total is the nearest centavo, and half a centavo goes up. -/
@[rule "BR-MONEY-005"]
theorem expected_is_the_nearest_centavo_half_up (quantity price : Int) :
    2 * (expected quantity price * 10000 - quantity * price) ≤ 10000 ∧
    2 * (quantity * price - expected quantity price * 10000) < 10000 := by
  simp only [expected]; omega

/-- The warning says exactly that paid plus discount is more than one centavo away. -/
@[rule "BR-MONEY-005"]
theorem warned_exactly_beyond_one_centavo (r : Record) (a : Answer) (p q u d : Int) (h : reconcile r = some a)
    (hp : r.paid = some p) (hq : r.quantity = some q) (hu : r.price = some u) (hd : r.discount = some d) :
    a.warning = true ↔ expected q u + 1 < p + d ∨ p + d + 1 < expected q u := by
  simp only [reconcile] at h
  split at h
  · simp only [Option.some.injEq] at h
    subst h
    simp only [hp, hq, hu, hd, decide_eq_true_eq]
    omega
  · simp at h

/-- A wrong sum never refuses a record and never touches what was paid. -/
@[rule "BR-MONEY-004" "BR-MONEY-005"]
theorem a_mismatch_is_accepted_with_the_paid_total (p q u d : Int) (hp : 0 ≤ p ∧ p ≤ maxTotal)
    (hd : 0 ≤ d ∧ d ≤ maxTotal) (hq : 1 ≤ q ∧ q ≤ maxQuantity) (hu : 1 ≤ u ∧ u ≤ maxPrice) :
    ∃ a, reconcile ⟨some p, some q, some u, some d, "L"⟩ = some a ∧ a.paid = some p ∧ a.gross = some (p + d) := by
  simp [reconcile, within, hp, hd, hq, hu]

/-- A record without a price gets a derived one, and only then. It carries no expected total. -/
@[rule "BR-MONEY-006"]
theorem a_price_is_derived_only_when_none_was_given (r : Record) (a : Answer) (h : reconcile r = some a)
    (some_ : a.derived.isSome = true) : r.price = none ∧ a.expected = none ∧ a.warning = false := by
  simp only [reconcile] at h
  split at h
  · simp only [Option.some.injEq] at h
    subst h
    cases hp : r.price with
    | some u => simp [hp] at some_
    | none => cases hq : r.quantity <;> cases hd : r.discount <;> cases ht : r.paid <;> simp
  · simp at h

/-- The derived price is exact: times the quantity it is the paid total again. -/
@[rule "BR-MONEY-006"]
theorem the_derived_price_gives_the_paid_total_back (paid quantity : Nat) :
    (derive paid quantity).1 * quantity = paid * 10000 * (derive paid quantity).2 := by
  simp only [derive]
  have a := Nat.div_mul_cancel (Nat.gcd_dvd_left (paid * 10000) quantity)
  have b := Nat.div_mul_cancel (Nat.gcd_dvd_right (paid * 10000) quantity)
  generalize Nat.gcd (paid * 10000) quantity = g at a b ⊢
  generalize paid * 10000 / g = x at a ⊢
  generalize quantity / g = y at b ⊢
  rw [← a, ← b]; ac_rfl

/-- Without the paid total or the quantity the record says what is missing and gives no figure. -/
@[rule "BR-MONEY-006"]
theorem a_missing_paid_total_or_quantity_is_named (r : Record) (a : Answer) (h : reconcile r = some a)
    (missing : r.paid = none ∨ r.quantity = none) :
    (a.unknown = "paid-total-missing" ∨ a.unknown = "quantity-missing") ∧ a.difference = none ∧ a.derived = none := by
  simp only [reconcile] at h
  split at h
  · simp only [Option.some.injEq] at h
    subst h
    cases hp : r.paid <;> cases hq : r.quantity <;> cases hd : r.discount <;> cases hu : r.price <;> simp_all
  · simp at h

/-! ### Division of an amount (BR-MONEY-007) -/

structure Share where
  order : Nat
  floor : Nat
  rem : Nat

def total (weights : List Nat) : Nat := weights.sum

def shares (source all : Nat) (lines : List (Nat × Nat)) : List Share :=
  lines.map fun l => ⟨l.1, source * l.2 / all, source * l.2 % all⟩

/-- The larger remainder comes first; equal remainders follow the line order. -/
def ahead (a b : Share) : Bool :=
  decide (b.rem < a.rem) || (decide (a.rem = b.rem) && decide (a.order ≤ b.order))

/-- One centavo more for the first `extra` shares of the queue. -/
def give (extra : Nat) (queue : List Share) : List (Nat × Nat) :=
  (queue.take extra).map (fun s => (s.order, s.floor + 1)) ++ (queue.drop extra).map (fun s => (s.order, s.floor))

def leftover (source : Nat) (list : List Share) : Nat := source - (list.map (·.floor)).sum

def divide (source : Nat) (lines : List (Nat × Nat)) : List (Nat × Nat) :=
  let list := shares source (total (lines.map (·.2))) lines
  (give (leftover source list) (list.mergeSort ahead)).mergeSort fun a b => decide (a.1 ≤ b.1)

inductive Division
  | refused
  | unknown (why : String)
  | parts (list : List (Nat × Nat))

/-- `orgvalue.Allocate`. An unknown weight is `none`. -/
def allocate (source : Option Int) (lines : List (Int × Option Int)) : Division :=
  if within source 0 maxTotal = false ∨ 1000 < lines.length ∨ ¬(lines.map (·.1)).Nodup ∨
      lines.any (fun l => decide (l.1 < 0) || decide (l.2.getD 0 < 0)) = true then .refused
  else match source with
    | none => .unknown "source-amount-missing"
    | some amount =>
      if lines.any (·.2.isNone) = true ∨ total (lines.map fun l => (l.2.getD 0).toNat) = 0 then
        .unknown "allocation-basis-missing"
      else .parts (divide amount.toNat (lines.map fun l => (l.1.toNat, (l.2.getD 0).toNat)))

theorem floors_and_remainders (source all : Nat) (lines : List (Nat × Nat)) :
    source * total (lines.map (·.2)) =
      all * ((shares source all lines).map (·.floor)).sum + ((shares source all lines).map (·.rem)).sum := by
  induction lines with
  | nil => simp [shares, total]
  | cons l rest ih =>
    simp only [shares, total, List.map_cons, List.sum_cons, Nat.mul_add] at ih ⊢
    have := Nat.div_add_mod (source * l.2) all
    omega

theorem remainders_are_small (source all : Nat) (pos : 0 < all) (lines : List (Nat × Nat)) (some_ : lines ≠ []) :
    ((shares source all lines).map (·.rem)).sum < lines.length * all := by
  induction lines with
  | nil => exact absurd rfl some_
  | cons l rest ih =>
    have small := Nat.mod_lt (source * l.2) pos
    simp only [shares, List.map_cons, List.sum_cons, List.length_cons, Nat.add_mul, Nat.one_mul] at ih ⊢
    by_cases r : rest = []
    · subst r; simpa using small
    · have := ih r; omega

/-- There are always enough lines for the centavos that remain. -/
theorem leftover_fits (source : Nat) (lines : List (Nat × Nat)) (pos : 0 < total (lines.map (·.2))) :
    ((shares source (total (lines.map (·.2))) lines).map (·.floor)).sum ≤ source ∧
    leftover source (shares source (total (lines.map (·.2))) lines) < lines.length := by
  have some_ : lines ≠ [] := by intro e; subst e; simp [total] at pos
  have split := floors_and_remainders source (total (lines.map (·.2))) lines
  have small := remainders_are_small source (total (lines.map (·.2))) pos lines some_
  simp only [leftover]
  generalize ((shares source (total (lines.map (·.2))) lines).map (·.floor)).sum = f at *
  generalize ((shares source (total (lines.map (·.2))) lines).map (·.rem)).sum = r at *
  generalize total (lines.map (·.2)) = t at *
  have le : f ≤ source := by
    apply Nat.le_of_mul_le_mul_left _ pos
    rw [Nat.mul_comm t source]; omega
  refine ⟨le, ?_⟩
  apply Nat.lt_of_mul_lt_mul_left (a := t)
  rw [Nat.mul_sub, Nat.mul_comm t source, Nat.mul_comm t lines.length]; omega

theorem give_adds (extra : Nat) (queue : List Share) (fits : extra ≤ queue.length) :
    ((give extra queue).map (·.2)).sum = (queue.map (·.floor)).sum + extra := by
  have plus : ∀ l : List Share, (l.map fun s => s.floor + 1).sum = (l.map (·.floor)).sum + l.length := by
    intro l
    induction l with
    | nil => rfl
    | cons s rest ih => simp only [List.map_cons, List.sum_cons, List.length_cons, ih]; omega
  have parts : (queue.map (·.floor)).sum =
      ((queue.take extra).map (·.floor)).sum + ((queue.drop extra).map (·.floor)).sum := by
    rw [← List.sum_append, ← List.map_append, List.take_append_drop]
  simp only [give, List.map_append, List.map_map, List.sum_append, Function.comp_def, plus, List.length_take]
  omega

/-- No centavo is created and none is lost. -/
@[rule "BR-MONEY-007"]
theorem the_parts_sum_exactly_to_the_amount (source : Nat) (lines : List (Nat × Nat))
    (basis : 0 < total (lines.map (·.2))) : ((divide source lines).map (·.2)).sum = source := by
  have fits := leftover_fits source lines basis
  simp only [divide]
  rw [((List.mergeSort_perm _ _).map _).sum_nat, give_adds, ((List.mergeSort_perm _ _).map _).sum_nat]
  · simp only [leftover]; omega
  · rw [List.length_mergeSort]; simp only [shares, List.length_map] at fits ⊢; omega

/-- Every line gets its floor or one centavo more, never less and never two. -/
@[rule "BR-MONEY-007"]
theorem a_part_is_its_floor_or_one_centavo_more (source : Nat) (lines : List (Nat × Nat)) (part : Nat × Nat)
    (h : part ∈ divide source lines) : ∃ l ∈ lines, part.1 = l.1 ∧
      (part.2 = source * l.2 / total (lines.map (·.2)) ∨ part.2 = source * l.2 / total (lines.map (·.2)) + 1) := by
  simp only [divide, List.mem_mergeSort, give, List.mem_append, List.mem_map] at h
  rcases h with ⟨s, hs, e⟩ | ⟨s, hs, e⟩
  all_goals
    first
    | have m := List.mem_of_mem_take hs
    | have m := List.mem_of_mem_drop hs
    simp only [List.mem_mergeSort, shares, List.mem_map] at m
    obtain ⟨l, hl, r⟩ := m
    subst r; subst e
    exact ⟨l, hl, rfl, by simp⟩

/-- Who gets a centavo has a remainder at least as large as who does not; a tie goes to the lower line. -/
@[rule "BR-MONEY-007"]
theorem the_largest_remainder_is_served_first (list : List Share) (extra : Nat) (got not : Share)
    (hg : got ∈ (list.mergeSort ahead).take extra) (hn : not ∈ (list.mergeSort ahead).drop extra) :
    not.rem < got.rem ∨ (got.rem = not.rem ∧ got.order ≤ not.order) := by
  have sorted := List.pairwise_mergeSort (le := ahead)
    (by intro a b c; simp only [ahead, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]; omega)
    (by intro a b; simp only [ahead, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]; omega) list
  rw [← List.take_append_drop extra (list.mergeSort ahead), List.pairwise_append] at sorted
  have := sorted.2.2 got hg not hn
  simpa only [ahead, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq] using this

/-- An amount or a weight that is not known is never divided as if it were zero. -/
@[rule "BR-MONEY-007"]
theorem nothing_unknown_is_divided (lines : List (Int × Option Int)) (order : Int) (h : (order, none) ∈ lines)
    (source : Option Int) (parts : List (Nat × Nat)) : allocate source lines ≠ .parts parts := by
  have : lines.any (·.2.isNone) = true := List.any_eq_true.mpr ⟨_, h, rfl⟩
  simp only [allocate]
  split
  · simp
  · cases source <;> simp [this]

/-! ### Cases for the code -/

def number (value : Option Int) : Json := match value with
  | some n => toJson n
  | none => Json.null

def textCases : Array Json :=
  ([("TOTAL", 0, maxTotal), ("QUANTITY", 1, maxQuantity), ("PRICE", 1, maxPrice)].flatMap fun (kind, low, high) =>
    ["", "0", "1", "7", "10", "007", "00", "01", "-1", "+1", "1.0", "1,0", "6.495", " 1", "1 ", "1e3", "R$1",
      "12a", "é", "1000000", "1000001", "999999999", "1000000000", "1000000001", "999999999999",
      "1000000000000", "1000000000001", "9223372036854775807", "9223372036854775808", "9999999999999999999",
      "10000000000000000000"].map fun (t : String) => vector (Json.mkObj [("kind", (kind : String)), ("text", t)])
        (match parse low high t.toList with | some n => toJson n | none => Json.null)).toArray

def ratio (f : Nat × Nat) : String := if f.2 = 1 then toString f.1 else s!"{f.1}/{f.2}"

def recordCase (paid quantity price discount : Option Int) (unit : String := "L") : Json :=
  vector
    (Json.mkObj [("paid", number paid), ("quantity", number quantity), ("price", number price),
      ("discount", number discount), ("unit", unit)])
    (match reconcile ⟨paid, quantity, price, discount, unit⟩ with
      | none => Json.null
      | some a => Json.mkObj [("paid", number a.paid), ("gross", number a.gross), ("expected", number a.expected),
          ("difference", number a.difference), ("derived", (a.derived.map ratio).getD ""), ("warning", a.warning),
          ("unknown", a.unknown)])

def recordCases : Array Json :=
  -- The worked example of the rule, and one and two centavos on each side of it.
  ([97348, 97349, 97350, 97351, 97352, 97000, 96850].flatMap fun paid => [0, 500].map fun discount =>
      recordCase (some paid) (some 150000) (some 6490) (some discount)) ++
  -- Halves of a centavo.
  ([4999, 5000, 5001, 14999, 15000, 15001].map fun q => recordCase (some 1) (some q) (some 1) (some 0)) ++
  -- Limits.
  ([-1, 0, 1000000000000, 1000000000001].flatMap fun n =>
      [recordCase (some n) (some 1000) (some 1000) (some 0), recordCase (some 5) (some 1000) (some 1000) (some n)]) ++
  ([0, 1, 1000000000, 1000000001].map fun q => recordCase (some 100) (some q) (some 1000) (some 0)) ++
  ([0, 1, 1000000, 1000001].map fun u => recordCase (some 100) (some 1000) (some u) (some 0)) ++
  -- Every combination of absent facts.
  ([none, some 23600].flatMap fun p => [none, some 40000].flatMap fun q => [none, some 5900].flatMap fun u =>
      [none, some 0].map fun d => recordCase p q u d) ++
  -- Derived prices, some that do not end.
  (([(1, 3), (0, 1000), (12345, 678), (10000, 10000), (99999, 7)] : List (Int × Int)).map fun (p, q) =>
      recordCase (some p) (some q) none (some 0)) ++
  (["L", "M3", "KWH", "", "l"].map fun u => recordCase (some 650) (some 1000) (some 6495) none u) |>.toArray

def divideCase (source : Option Int) (lines : List (Int × Option Int)) : Json :=
  let (answer, parts) := match allocate source lines with
    | .refused => ("refused", [])
    | .unknown why => (why, [])
    | .parts list => ("parts", list)
  vector
    (Json.mkObj [("source", number source), ("orders", toJson (lines.map (·.1))),
      ("weights", Json.arr (lines.map fun l => number l.2).toArray)])
    (Json.mkObj [("answer", answer), ("orders", toJson (parts.map (·.1))), ("centavos", toJson (parts.map (·.2)))])

def even (count : Nat) : List (Int × Option Int) := (List.range count).map fun (i : Nat) => (Int.ofNat i, some 1)

def weighted (weights : List Int) : List (Int × Option Int) :=
  (List.range weights.length).zipWith (fun (i : Nat) w => (Int.ofNat i, some w)) weights

def divideCases : Array Json :=
  ([1, 2, 3, 7].flatMap fun n =>
      [0, 1, 2, 3, 100, 9999, 10000, 1000000000000].map fun s => divideCase (some s) (even n)) ++
  ([[1, 2, 3], [3, 2, 1], [1, 0, 1], [5, 5, 7, 11], [1, 1000000], [33, 33, 34], [2, 1, 1, 2]].flatMap fun w =>
      [1, 10, 101, 9999].map fun s => divideCase (some s) (weighted w)) ++
  [ divideCase (some 10000) [(9, some 1), (3, some 1), (5, some 1)],
    divideCase (some 10001) [(2, some 1), (1, some 1)],
    divideCase (some 100) [(1, some 1), (1, some 1)],
    divideCase (some 100) [(-1, some 1)],
    divideCase (some 100) [(0, some (-1)), (1, some 2)],
    divideCase (some (-1)) (even 2), divideCase (some 1000000000001) (even 2),
    divideCase none (even 2), divideCase none [], divideCase (some 100) [],
    divideCase (some 100) (weighted [0, 0]), divideCase (some 100) [(0, some 1), (1, none)] ] |>.toArray

def vectors : List Vectors :=
  [ ⟨"money/amount-text", ["BR-MONEY-001", "BR-MONEY-002", "BR-MONEY-003", "BR-MONEY-010"], textCases⟩,
    ⟨"money/reconcile", ["BR-MONEY-004", "BR-MONEY-005", "BR-MONEY-006"], recordCases⟩,
    ⟨"money/allocate", ["BR-MONEY-007"], divideCases⟩ ]

end Abastevo.Money

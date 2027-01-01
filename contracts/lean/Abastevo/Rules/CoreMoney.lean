import Abastevo.Kernel.Contract

/-! Prices that enter the system (`docs/backend/domain-model.md`): the exact
amount of a text (B-BR-002) and the noise of an ANP workbook (B-BR-002a). -/

namespace Abastevo.CoreMoney

open Lean

inductive Refusal
  | unknownProduct | unitMismatch | empty | invalid | overPrecision | overRange | negative | zero
  deriving DecidableEq, Repr

/-- `kernel.QuarantineCode`. -/
def Refusal.code : Refusal → String
  | unknownProduct => "unknown-fuel-label" | unitMismatch => "unit-mismatch" | empty => "missing-price"
  | invalid => "invalid-price" | overPrecision => "over-precision" | overRange => "over-range"
  | negative => "negative-price" | zero => "zero-price"

def maxMilli : Nat := 1000000

def unitOf : String → Option String
  | "ETHANOL" | "GASOLINE_REGULAR" | "GASOLINE_ADDITIVED" | "GASOLINE_PREMIUM_GRADE" | "DIESEL_S500"
  | "DIESEL_S10" => some "L"
  | "CNG" => some "M3"
  | "LPG_P13" => some "KG_13"
  | _ => none

def isDigit (c : Char) : Bool := decide ('0' ≤ c) && decide (c ≤ '9')
def digit (c : Char) : Nat := c.toNat - '0'.toNat

/-- The number that a run of digits writes. -/
def value (s : List Char) : Nat := s.foldl (fun n c => n * 10 + digit c) 0

def trim (s : List Char) : List Char := ((s.dropWhile (· == ' ')).reverse.dropWhile (· == ' ')).reverse

/-- `kernel.ParsePrice` on an unsigned text: the whole part and the text after the comma, if there is one. -/
def amount (negative : Bool) (whole : List Char) (fraction : Option (List Char)) : Except Refusal Nat :=
  let part := fraction.getD []
  if whole = [] ∨ fraction = some [] then .error .invalid
  else if whole.all isDigit = false ∨ part.all isDigit = false then .error .invalid
  else if (part.drop 3).all (· == '0') = false then .error .overPrecision
  else if maxMilli < value whole then .error .overRange
  else
    let kept := part.take 3
    let milli := value whole * 1000 + value kept * 10 ^ (3 - kept.length)
    if negative then .error .negative
    else if milli = 0 then .error .zero
    else if maxMilli < milli then .error .overRange
    else .ok milli

def split (s : List Char) : List Char × Option (List Char) :=
  match s.dropWhile (· != ',') with
  | [] => (s, none)
  | _ :: rest => (s.takeWhile (· != ','), some rest)

def parseText (text : List Char) : Except Refusal Nat :=
  let t := trim text
  if t = [] then .error .empty
  else
    let negative := t.head? = some '-'
    let u := if negative then trim (t.drop 1) else t
    if u.head? = some '+' then .error .invalid
    else amount negative (split u).1 (split u).2

/-- `kernel.ParsePrice`. -/
def parsePrice (product unit : String) (text : List Char) : Except Refusal Nat :=
  match unitOf product with
  | none => .error .unknownProduct
  | some wanted => if unit ≠ wanted then .error .unitMismatch else parseText text

/-! ### The amount of a text -/

theorem value_append (a b : List Char) : value (a ++ b) = value a * 10 ^ b.length + value b := by
  have step : ∀ (l : List Char) (n : Nat),
      l.foldl (fun n c => n * 10 + digit c) n = n * 10 ^ l.length + l.foldl (fun n c => n * 10 + digit c) 0 := by
    intro l
    induction l with
    | nil => intro n; simp
    | cons c rest ih =>
      intro n
      simp only [List.foldl_cons, List.length_cons]
      rw [ih (n * 10 + digit c), ih (0 * 10 + digit c), Nat.pow_succ]
      simp only [Nat.zero_mul, Nat.zero_add, Nat.add_mul, Nat.mul_assoc, Nat.mul_comm 10, Nat.add_assoc]
  simp only [value, List.foldl_append]
  rw [step b]

theorem value_zeros (s : List Char) (h : s.all (· == '0') = true) : value s = 0 := by
  induction s with
  | nil => rfl
  | cons c rest ih =>
    simp only [List.all_cons, Bool.and_eq_true, beq_iff_eq] at h
    have : value (c :: rest) = value ([c] ++ rest) := rfl
    rw [this, value_append, ih h.2, h.1]; simp [value, digit]

theorem amount_ok {neg : Bool} {whole : List Char} {fraction : Option (List Char)} {m : Nat}
    (h : amount neg whole fraction = .ok m) :
    whole ≠ [] ∧ whole.all isDigit = true ∧ (fraction.getD []).all isDigit = true ∧ neg = false ∧
    1 ≤ m ∧ m ≤ maxMilli ∧
    m * 10 ^ (fraction.getD []).length = 1000 * value (whole ++ fraction.getD []) := by
  unfold amount at h
  generalize fraction.getD [] = part at h ⊢
  simp only at h
  split at h; · simp at h
  rename_i whole_ok
  split at h; · simp at h
  rename_i digits
  split at h; · simp at h
  rename_i precise
  split at h; · simp at h
  split at h; · simp at h
  rename_i positive
  split at h; · simp at h
  rename_i nonzero
  split at h; · simp at h
  rename_i small
  simp only [Except.ok.injEq] at h
  simp only [not_or, Bool.not_eq_false] at whole_ok digits precise
  refine ⟨whole_ok.1, digits.1, digits.2, by simpa using positive, by omega, by omega, ?_⟩
  have cut : value part = value (part.take 3) * 10 ^ (part.drop 3).length := by
    have := value_append (part.take 3) (part.drop 3)
    rw [List.take_append_drop, value_zeros _ precise] at this
    simpa using this
  have scale : 10 ^ (3 - (part.take 3).length) * 10 ^ part.length = 1000 * 10 ^ (part.drop 3).length := by
    rw [← Nat.pow_add, show (1000 : Nat) = 10 ^ 3 from rfl, ← Nat.pow_add]
    congr 1
    simp only [List.length_take, List.length_drop]; omega
  rw [← h, value_append, cut, Nat.add_mul, Nat.mul_add]
  congr 1
  · simp only [Nat.mul_comm, Nat.mul_left_comm]
  · rw [Nat.mul_assoc, scale]; simp only [Nat.mul_comm, Nat.mul_left_comm, Nat.mul_assoc]

theorem split_text (s : List Char) :
    s = (split s).1 ++ (match (split s).2 with | none => [] | some rest => ',' :: rest) := by
  unfold split
  have whole := List.takeWhile_append_dropWhile (p := (· != ',')) (l := s)
  split
  · rename_i none_left; simp
  · rename_i c rest found
    have : c = ',' := by
      have := List.head?_dropWhile_not (· != ',') s
      rw [found] at this; simpa using this
    subst this
    simp only
    rw [found] at whole; exact whole.symm

theorem parseText_ok {text : List Char} {m : Nat} (h : parseText text = .ok m) :
    amount false (split (trim text)).1 (split (trim text)).2 = .ok m := by
  unfold parseText at h
  by_cases blank : trim text = []
  · simp [blank] at h
  · by_cases minus : (trim text).head? = some '-'
    · simp only [blank, minus, ite_true, ite_false, decide_true] at h
      split at h
      · simp at h
      · have := (amount_ok h).2.2.2.1; simp at this
    · simp only [blank, minus, ite_false, decide_false] at h
      split at h
      · simp at h
      · simpa using h

/-- What an accepted text is, after its spaces: digits and at most one comma. The amount times the
power of ten of the text is exactly the text: nothing is rounded and nothing is cut. -/
@[rule "B-BR-002"]
theorem accepted_price_is_exactly_its_text (text : List Char) (m : Nat) (h : parseText text = .ok m) :
    ∃ whole fraction, whole ≠ [] ∧ whole.all isDigit = true ∧ fraction.all isDigit = true ∧
      (trim text = whole ∧ fraction = [] ∨ trim text = whole ++ ',' :: fraction) ∧
      m * 10 ^ fraction.length = 1000 * value (whole ++ fraction) := by
  have facts := amount_ok (parseText_ok h)
  have shape := split_text (trim text)
  refine ⟨(split (trim text)).1, (split (trim text)).2.getD [], facts.1, facts.2.1, facts.2.2.1, ?_, facts.2.2.2.2.2.2⟩
  cases found : (split (trim text)).2 with
  | none => left; rw [found] at shape; simpa using shape
  | some rest => right; rw [found] at shape; simpa using shape

@[rule "B-BR-002"]
theorem accepted_price_is_in_range (product unit : String) (text : List Char) (m : Nat)
    (h : parsePrice product unit text = .ok m) : unitOf product = some unit ∧ 1 ≤ m ∧ m ≤ maxMilli := by
  unfold parsePrice at h
  split at h; · simp at h
  rename_i wanted known
  split at h; · simp at h
  rename_i same
  refine ⟨by rw [known]; simpa using (Eq.symm (Decidable.of_not_not same)), ?_⟩
  have facts := amount_ok (parseText_ok h)
  exact ⟨facts.2.2.2.2.1, facts.2.2.2.2.2.1⟩

/-- A decimal point is refused: `5.99` never becomes 599 reais or 5 reais. -/
@[rule "B-BR-002"]
theorem a_text_with_a_point_is_refused (text : List Char) (h : '.' ∈ trim text) (m : Nat) :
    parseText text ≠ .ok m := by
  intro ok
  obtain ⟨whole, fraction, _, digits, more, shape, _⟩ := accepted_price_is_exactly_its_text text m ok
  have no_point : ∀ s : List Char, s.all isDigit = true → '.' ∉ s := by
    intro s all_digits inside
    have := List.all_eq_true.mp all_digits _ inside
    simp [isDigit] at this
  rcases shape with ⟨same, _⟩ | same
  · rw [same] at h; exact no_point whole digits h
  · rw [same] at h
    rcases List.mem_append.mp h with inside | inside
    · exact no_point whole digits inside
    · rcases List.mem_cons.mp inside with point | inside
      · simp at point
      · exact no_point fraction more inside

theorem digit_is_plain {c : Char} (h : isDigit c = true) : c ≠ ' ' ∧ c ≠ '-' ∧ c ≠ '+' ∧ c ≠ ',' := by
  refine ⟨?_, ?_, ?_, ?_⟩ <;> rintro rfl <;> simp [isDigit] at h

theorem trim_plain (s : List Char) (first : s.head? ≠ some ' ') (last : s.getLast? ≠ some ' ') : trim s = s := by
  have front : ∀ l : List Char, l.head? ≠ some ' ' → l.dropWhile (· == ' ') = l := by
    intro l no; cases l with
    | nil => rfl
    | cons c rest => rw [List.dropWhile_cons_of_neg]; simpa using no
  unfold trim
  rw [front s first, front s.reverse (by rwa [List.head?_reverse]), List.reverse_reverse]

/-- The other side: a price with up to three decimals inside the limits always enters, with its exact amount. -/
@[rule "B-BR-002"]
theorem an_exact_price_is_never_refused (whole fraction : List Char) (m : Nat) (some_digit : whole ≠ [])
    (digits : whole.all isDigit = true) (more : fraction.all isDigit = true) (short : fraction.length ≤ 3)
    (exact : m * 10 ^ fraction.length = 1000 * value (whole ++ fraction)) (range : 1 ≤ m ∧ m ≤ maxMilli) :
    parseText (if fraction = [] then whole else whole ++ ',' :: fraction) = .ok m := by
  have plain : ∀ s : List Char, s.all isDigit = true → ∀ c ∈ s, c ≠ ' ' ∧ c ≠ '-' ∧ c ≠ '+' ∧ c ≠ ',' :=
    fun s all c inside => digit_is_plain (List.all_eq_true.1 all c inside)
  obtain ⟨c, tail, rfl⟩ := List.exists_cons_of_ne_nil some_digit
  have start := plain _ digits c (by simp)
  have amount_is : ∀ kept : Option (List Char), kept ≠ some [] → kept.getD [] = fraction →
      amount false (c :: tail) kept = .ok m := by
    intro kept solid same
    unfold amount
    rw [same]
    have cut : fraction.take 3 = fraction := List.take_of_length_le short
    have rest : fraction.drop 3 = [] := List.drop_of_length_le short
    have milli : value (c :: tail) * 1000 + value fraction * 10 ^ (3 - fraction.length) = m := by
      have scale : 10 ^ (3 - fraction.length) * 10 ^ fraction.length = 1000 := by
        rw [← Nat.pow_add, Nat.sub_add_cancel short]
      have positive : 0 < 10 ^ fraction.length := Nat.pow_pos (by decide)
      apply Nat.eq_of_mul_eq_mul_right positive
      rw [exact, value_append, Nat.add_mul, Nat.mul_assoc (value fraction), scale, Nat.mul_add]
      simp only [Nat.mul_comm, Nat.mul_left_comm]
    have small : ¬ maxMilli < value (c :: tail) := by unfold maxMilli at *; omega
    simp only [reduceCtorEq, solid, or_self, ite_false, digits, more, Bool.true_eq_false, rest, List.all_nil, cut,
      milli, small, Bool.false_eq_true]
    rw [ite_eq_right (by omega), ite_eq_right (by omega)]
  have no_comma : ∀ x ∈ c :: tail, (x != ',') = true := fun x inside => by simpa using (plain _ digits x inside).2.2.2
  by_cases empty : fraction = []
  · subst empty
    simp only [ite_true]
    have last : (c :: tail).getLast? ≠ some ' ' := fun bad =>
      (plain _ digits ' ' (List.mem_of_getLast? bad)).1 rfl
    have cut : split (c :: tail) = (c :: tail, none) := by
      have all_taken : ∀ l : List Char, (∀ x ∈ l, (x != ',') = true) → l.dropWhile (· != ',') = [] := by
        intro l; induction l with
        | nil => simp
        | cons x rest ih =>
          intro ok; rw [List.dropWhile_cons, ite_eq_left (ok x (by simp))]
          exact ih fun y inside => ok y (by simp [inside])
      unfold split; rw [all_taken _ no_comma]
    unfold parseText
    rw [trim_plain _ (by simpa using start.1) last]
    simp only [reduceCtorEq, ite_false, List.head?_cons, Option.some.injEq, start.2.1, start.2.2.1, decide_false,
      cut]
    exact amount_is none (by simp) rfl
  · simp only [empty, ite_false]
    have last : (c :: tail ++ ',' :: fraction).getLast? ≠ some ' ' := by
      intro bad
      rcases List.mem_append.1 (List.mem_of_getLast? bad) with inside | inside
      · exact (plain _ digits ' ' inside).1 rfl
      · rcases List.mem_cons.1 inside with comma | inside
        · simp at comma
        · exact (plain _ more ' ' inside).1 rfl
    have cut : split (c :: tail ++ ',' :: fraction) = (c :: tail, some fraction) := by
      unfold split
      rw [List.dropWhile_append_of_pos no_comma, List.takeWhile_append_of_pos no_comma]
      simp
    unfold parseText
    rw [trim_plain _ (by simpa using start.1) last]
    simp only [List.cons_append, reduceCtorEq, ite_false, List.head?_cons, Option.some.injEq, start.2.1, start.2.2.1,
      decide_false]
    rw [← List.cons_append, cut]
    exact amount_is (some fraction) (by simpa using empty) rfl

/-! ### Workbook noise (B-BR-002a). A double is `mantissa / 2 ^ shift`. -/

structure Double where
  mantissa : Nat
  shift : Nat

/-- The nearest integer of `a / b`, a tie to the even one. -/
def nearestEven (a b : Nat) : Nat :=
  let q := a / b
  let r := a % b
  if 2 * r < b ∨ (2 * r = b ∧ q % 2 = 0) then q else q + 1

/-- The least shift that gives the quotient its 53 bits. -/
def shiftOf (n d : Nat) : Nat → Nat → Nat
  | 0, k => k
  | fuel + 1, k => if 2 ^ 52 * d ≤ n * 2 ^ k then k else shiftOf n d fuel (k + 1)

/-- The double nearest to `n / d`: what Go reads from a text, and what it gives for `m / 1000`. -/
def double (n d : Nat) : Double :=
  let k := shiftOf n d 1200 0
  ⟨nearestEven (n * 2 ^ k) d, k⟩

/-- `jobs.admitFloatNoise`, for the digits before and after the comma. -/
def admitNoise (whole fraction : List Char) : Option Nat :=
  let digits := whole ++ fraction
  let n := value digits
  let d := 10 ^ fraction.length
  if whole = [] ∨ fraction.length ≤ 3 ∨ digits.all isDigit = false then none
  else if 17 < (digits.dropWhile (· == '0')).length then none
  else
    let v := double n d
    if n = 0 ∨ 1000 * 2 ^ v.shift < v.mantissa then none
    else
      let product := double (v.mantissa * 1000) (2 ^ v.shift)
      let m := (2 * product.mantissa + 2 ^ product.shift) / (2 * 2 ^ product.shift)
      let back := double m 1000
      if m = 0 ∨ back.mantissa * 2 ^ v.shift ≠ v.mantissa * 2 ^ back.shift then none
      -- A double with fewer than 53 bits is far below any price.
      else if v.mantissa < 2 ^ 52 ∨ back.mantissa < 2 ^ 52 then none
      else some m

theorem nearestEven_near (a b : Nat) (h : 0 < b) :
    2 * (nearestEven a b * b) ≤ 2 * a + b ∧ 2 * a ≤ 2 * (nearestEven a b * b) + b := by
  have whole := Nat.div_add_mod a b
  have small := Nat.mod_lt a h
  have flip : b * (a / b) = a / b * b := Nat.mul_comm _ _
  unfold nearestEven
  simp only
  split
  · constructor <;> omega
  · rename_i far
    rw [Nat.add_mul, Nat.one_mul]
    constructor
    · omega
    · omega

/-- The two sides of an admission: the text and the stored price are the same double, so they are
closer than 1 / 2^42 of a real, less than a trillionth. -/
theorem same_double_is_near {n d m q k q' k' : Nat}
    (text_up : 2 * (n * 2 ^ k) ≤ 2 * (q * d) + d) (text_down : 2 * (q * d) ≤ 2 * (n * 2 ^ k) + d)
    (price_up : 2 * (m * 2 ^ k') ≤ 2 * (q' * 1000) + 1000) (price_down : 2 * (q' * 1000) ≤ 2 * (m * 2 ^ k') + 1000)
    (same : q' * 2 ^ k = q * 2 ^ k') (fine : 2 ^ 42 ≤ 2 ^ k) (fine' : 2 ^ 42 ≤ 2 ^ k') :
    2 ^ 42 * (1000 * n) ≤ 2 ^ 42 * (m * d) + 1000 * d ∧ 2 ^ 42 * (m * d) ≤ 2 ^ 42 * (1000 * n) + 1000 * d := by
  have p_pos : 0 < 2 ^ 42 := by decide
  generalize 2 ^ k = a at *
  generalize 2 ^ k' = b at *
  generalize (2 : Nat) ^ 42 = p at *
  have up : 2000 * (n * (a * b)) ≤ 2000 * (q * (d * b)) + 1000 * (d * b) := by
    have := Nat.mul_le_mul_right (1000 * b) text_up; grind
  have down : 2000 * (q * (d * b)) ≤ 2000 * (n * (a * b)) + 1000 * (d * b) := by
    have := Nat.mul_le_mul_right (1000 * b) text_down; grind
  have up' : 2 * (m * (d * (a * b))) ≤ 2000 * (q * (d * b)) + 1000 * (d * a) := by
    have := Nat.mul_le_mul_right (d * a) price_up; have := congrArg (· * (2000 * d)) same; grind
  have down' : 2000 * (q * (d * b)) ≤ 2 * (m * (d * (a * b))) + 1000 * (d * a) := by
    have := Nat.mul_le_mul_right (d * a) price_down; have := congrArg (· * (2000 * d)) same; grind
  have near := Nat.mul_le_mul_left p (show 2000 * (n * (a * b)) ≤
    2 * (m * (d * (a * b))) + (1000 * (d * a) + 1000 * (d * b)) by omega)
  have near' := Nat.mul_le_mul_left p (show 2 * (m * (d * (a * b))) ≤
    2000 * (n * (a * b)) + (1000 * (d * a) + 1000 * (d * b)) by omega)
  have cost : p * (1000 * (d * a) + 1000 * (d * b)) ≤ 2000 * (d * (a * b)) := by
    have first := Nat.mul_le_mul_right (1000 * (d * b)) fine
    have second := Nat.mul_le_mul_right (1000 * (d * a)) fine'
    have : a * (1000 * (d * b)) = 1000 * (d * (a * b)) := by grind
    have : b * (1000 * (d * a)) = 1000 * (d * (a * b)) := by grind
    rw [Nat.mul_add]; omega
  rw [Nat.mul_add] at near near'
  have room : 0 < 2 * (a * b) := by
    have := Nat.mul_pos (Nat.lt_of_lt_of_le p_pos fine) (Nat.lt_of_lt_of_le p_pos fine'); omega
  have text : p * (1000 * n) * (2 * (a * b)) = p * (2000 * (n * (a * b))) := by grind
  have price : p * (m * d) * (2 * (a * b)) = p * (2 * (m * (d * (a * b)))) := by grind
  have unit : 1000 * d * (2 * (a * b)) = 2000 * (d * (a * b)) := by grind
  constructor
  · apply Nat.le_of_mul_le_mul_right (c := 2 * (a * b)) _ room
    rw [Nat.add_mul, text, price, unit]; omega
  · apply Nat.le_of_mul_le_mul_right (c := 2 * (a * b)) _ room
    rw [Nat.add_mul, text, price, unit]; omega

theorem admitted {whole fraction : List Char} {m : Nat} (h : admitNoise whole fraction = some m) :
    ∃ v back : Double, v = double (value (whole ++ fraction)) (10 ^ fraction.length) ∧ back = double m 1000 ∧
      1 ≤ m ∧ v.mantissa ≤ 1000 * 2 ^ v.shift ∧ back.mantissa * 2 ^ v.shift = v.mantissa * 2 ^ back.shift ∧
      2 ^ 52 ≤ v.mantissa ∧ 2 ^ 52 ≤ back.mantissa := by
  unfold admitNoise at h
  simp only at h
  split at h; · simp at h
  split at h; · simp at h
  split at h; · simp at h
  rename_i in_range
  split at h; · simp at h
  rename_i same
  split at h; · simp at h
  rename_i bits
  simp only [Option.some.injEq] at h
  rw [h] at same bits
  simp only [not_or, Decidable.not_not, Nat.not_lt] at in_range same bits
  exact ⟨_, _, rfl, rfl, by omega, in_range.2, same.2, bits.1, bits.2⟩

/-- An admitted cell becomes the price that it already was: the two differ by less than a trillionth of a
real (1 / 2^42), so a real fourth decimal is never rounded away. -/
@[rule "B-BR-002a"]
theorem admitted_noise_is_not_a_rounding (whole fraction : List Char) (m : Nat)
    (h : admitNoise whole fraction = some m) :
    let scale := 10 ^ fraction.length
    2 ^ 42 * (1000 * value (whole ++ fraction)) ≤ 2 ^ 42 * (m * scale) + 1000 * scale ∧
    2 ^ 42 * (m * scale) ≤ 2 ^ 42 * (1000 * value (whole ++ fraction)) + 1000 * scale := by
  obtain ⟨v, back, v_is, back_is, _, small, same, bits, bits'⟩ := admitted h
  have text := nearestEven_near (value (whole ++ fraction) * 2 ^ v.shift) (10 ^ fraction.length)
    (Nat.pow_pos (by decide))
  have price := nearestEven_near (m * 2 ^ back.shift) 1000 (by decide)
  have mantissa : nearestEven (value (whole ++ fraction) * 2 ^ v.shift) (10 ^ fraction.length) = v.mantissa := by
    rw [v_is]; rfl
  have mantissa' : nearestEven (m * 2 ^ back.shift) 1000 = back.mantissa := by rw [back_is]; rfl
  rw [mantissa] at text; rw [mantissa'] at price
  have fine : 2 ^ 42 ≤ 2 ^ v.shift := by omega
  have small' : back.mantissa ≤ 1000 * 2 ^ back.shift := by
    apply Nat.le_of_mul_le_mul_right (c := 2 ^ v.shift) _ (Nat.pow_pos (by decide))
    rw [same, Nat.mul_right_comm]; exact Nat.mul_le_mul_right _ small
  have fine' : 2 ^ 42 ≤ 2 ^ back.shift := by omega
  exact same_double_is_near text.2 text.1 price.2 price.1 same fine fine'

@[rule "B-BR-002a"]
theorem admitted_noise_is_in_range (whole fraction : List Char) (m : Nat)
    (h : admitNoise whole fraction = some m) : 1 ≤ m ∧ m ≤ maxMilli := by
  obtain ⟨v, back, _, back_is, positive, small, same, bits, bits'⟩ := admitted h
  have price := nearestEven_near (m * 2 ^ back.shift) 1000 (by decide)
  have mantissa' : nearestEven (m * 2 ^ back.shift) 1000 = back.mantissa := by rw [back_is]; rfl
  rw [mantissa'] at price
  have small' : back.mantissa ≤ 1000 * 2 ^ back.shift := by
    apply Nat.le_of_mul_le_mul_right (c := 2 ^ v.shift) _ (Nat.pow_pos (by decide))
    rw [same, Nat.mul_right_comm]; exact Nat.mul_le_mul_right _ small
  have fine' : 2 ^ 42 ≤ 2 ^ back.shift := by omega
  refine ⟨positive, ?_⟩
  unfold maxMilli
  by_cases big : 1000001 ≤ m
  · have := Nat.mul_le_mul_right (2 ^ back.shift) big
    omega
  · omega

/-! ### Cases for the code -/

def answer (key : String) : Except Refusal Nat → Json
  | .ok m => Json.mkObj [(key, m)]
  | .error e => Json.mkObj [("refused", e.code)]

def products : List String :=
  ["ETHANOL", "GASOLINE_REGULAR", "GASOLINE_ADDITIVED", "GASOLINE_PREMIUM_GRADE", "DIESEL_S500", "DIESEL_S10",
   "CNG", "LPG_P13", "KEROSENE", ""]

def priceCase (product unit text : String) : Json :=
  vector (Json.mkObj [("product", product), ("unit", unit), ("text", text)])
    (answer "milli" (parsePrice product unit text.toList))

def priceTexts : List String :=
  ["", " ", "0", "0,000", "0,001", "0,0010", "0,0005", "0,0009", "1", " 5,99 ", "5,9", "5,99", "5,999", "5,9990",
   "5,9991", "5,99900000", "5,99900001", "5,5999", "4,0199999999999996", "5.99", "5.999,00", "1.234", "1,234", "5,",
   ",5", ",", "5,,9", "5,9,9", "-5,99", "- 5,99", "-0", "-0,0001", "-", "--5", "+5,99", "-+5", "999,999", "1000",
   "1000,000", "1000,001", "1000,0001", "1001", "999999", "1000000", "1000001", "00005,99", "0000001000,000",
   "12345678901234567890123", "5 99", "5,9 9", "R$ 5,99", "5,99a", "abc", "٥,٩٩", "1e3", "5٫99"]

def priceCases : Array Json :=
  (products.flatMap (fun p => ["L", "M3", "KG_13", "l", ""].map fun u => priceCase p u "5,99") ++
    priceTexts.map (priceCase "DIESEL_S10" "L") ++ ["4,59", "1000", "5.99"].map (priceCase "CNG" "M3") ++
    ["110,00", "1000,001", "-1"].map (priceCase "LPG_P13" "KG_13")).toArray

def noiseTexts : List (String × String) :=
  [("4", "0199999999999996"), ("5", "1100000000000003"), ("5", "5999"), ("5", "9999"), ("5", "999"), ("5", "9990"),
   ("5", "99900000"), ("6", "4900000000000002"), ("6", "4899999999999998"), ("6", "4899999999999995"),
   ("6", "489999999999999"), ("6", "48999999999999"), ("6", "4900000000000007"), ("6", "490000000000001"),
   ("0", "0010000000000000000"), ("0", "001000000000000001"), ("0", "00100000000000000002"), ("0", "0000"),
   ("0", "00000000000000000000000001"), ("0", "0004"), ("0", "0005"), ("999", "9990000000000"),
   ("999", "99900000000001"), ("1000", "0000"), ("1000", "0000000000001"), ("1000", "00000000001"),
   ("1000", "00100000000"), ("1001", "0000"), ("", "0199999999999996"), ("4", ""), ("4", "01x9999999999996"),
   ("4a", "0199999999999996"), ("4", "01999999999999960"), ("4", "019999999999999600"), ("04", "0199999999999996"),
   ("5", "10999999999999943"), ("5", "1099999999999994"), ("5", "1099999999999999"), ("7", "2990000000000004"),
   ("7", "2989999999999995"), ("7", "2990000000000013"), ("3", "4500000000000002"), ("3", "450000000000001"),
   ("5", "5995"), ("5", "59950000000000"), ("5", "5994999999999999"), ("120", "00000000000001"),
   ("119", "99999999999999"), ("119", "9899999999999949"), ("89", "900000000000006"), ("89", "90000000000001")]

def noiseCases : Array Json :=
  (noiseTexts.map fun (whole, fraction) =>
    vector (Json.mkObj [("text", whole ++ "," ++ fraction)])
      (match admitNoise whole.toList fraction.toList with
        | some m => Json.mkObj [("milli", m)]
        | none => Json.mkObj [("refused", "over-precision")])).toArray

def vectors : List Vectors :=
  [ ⟨"core/parse-price", ["B-BR-002"], priceCases⟩,
    ⟨"core/float-noise", ["B-BR-002a"], noiseCases⟩ ]

end Abastevo.CoreMoney

import Abastevo.Kernel.Contract

/-! EMP-DOC-006: the structure of an access key and of the QR code of a consumer invoice (`docs/enterprise/contract.md`,
`internal/modules/document/domain/fiscal/{key,qr,result}.go`). The XML reader has no model. -/

namespace Abastevo.Emp2Fiscal

open Lean

/-! ### Access key (B-BR-EMP-232) -/

def value (c : Char) : Nat := c.toNat - 48

/-- Weights 2 to 9, and again from 2. -/
def weighted : Nat → List Char → Nat
  | _, [] => 0
  | i, c :: rest => value c * (2 + i % 8) + weighted (i + 1) rest

/-- The digit that closes the first 43 characters; they are counted from the right. -/
def checkDigit (body : List Char) : Nat :=
  let r := weighted 0 body.reverse % 11
  if 1 < r then 11 - r else 0

def states : List String := ["11", "12", "13", "14", "15", "16", "17", "21", "22", "23", "24", "25", "26", "27", "28",
  "29", "31", "32", "33", "35", "41", "42", "43", "50", "51", "52", "53"]

def months : List String := ["01", "02", "03", "04", "05", "06", "07", "08", "09", "10", "11", "12"]

def part (s : List Char) (from_ to_ : Nat) : String := String.ofList ((s.take to_).drop from_)

/-- The checks that ran, in their order, and the reason of the last one when it refuses. -/
structure Ran where
  checks : List String
  reason : Option String
  deriving DecidableEq, Repr

def key (s : List Char) : Ran :=
  if !s.all (fun c => c.isDigit || c.isUpper) then ⟨["KEY_FORMAT"], some "KEY_CHARACTER"⟩
  else if s.length ≠ 44 then ⟨["KEY_FORMAT"], some "KEY_LENGTH"⟩
  else if !((s.take 6).all (·.isDigit) && (s.drop 18).all (·.isDigit)) then ⟨["KEY_FORMAT"], some "KEY_CHARACTER"⟩
  else if checkDigit (s.take 43) ≠ value (s.getD 43 '0') then
    ⟨["KEY_FORMAT", "KEY_CHECK_DIGIT"], some "KEY_CHECK_DIGIT"⟩
  else if !states.contains (part s 0 2) then ⟨["KEY_FORMAT", "KEY_CHECK_DIGIT", "KEY_FIELDS"], some "KEY_STATE"⟩
  else if !months.contains (part s 4 6) then ⟨["KEY_FORMAT", "KEY_CHECK_DIGIT", "KEY_FIELDS"], some "KEY_MONTH"⟩
  else if part s 20 22 ≠ "55" ∧ part s 20 22 ≠ "65" then
    ⟨["KEY_FORMAT", "KEY_CHECK_DIGIT", "KEY_FIELDS"], some "KEY_MODEL_UNSUPPORTED"⟩
  else ⟨["KEY_FORMAT", "KEY_CHECK_DIGIT", "KEY_FIELDS"], none⟩

theorem gate {p : Prop} [Decidable p] {checks : List String} {reason : String} {rest : Ran} :
    (if p then ⟨checks, some reason⟩ else rest).reason = none ↔ ¬p ∧ rest.reason = none := by split <;> simp_all

theorem key_ok (s : List Char) : (key s).reason = none ↔
    (∀ c ∈ s, c.isDigit = true ∨ c.isUpper = true) ∧ s.length = 44 ∧ (∀ c ∈ s.take 6, c.isDigit = true) ∧
      (∀ c ∈ s.drop 18, c.isDigit = true) ∧ checkDigit (s.take 43) = value (s.getD 43 '0') ∧
      part s 0 2 ∈ states ∧ part s 4 6 ∈ months ∧ (part s 20 22 = "55" ∨ part s 20 22 = "65") := by
  simp only [key, gate, ne_eq, Decidable.not_not, Bool.not_eq_true', Bool.not_eq_false, List.all_eq_true,
    Bool.or_eq_true, Bool.and_eq_true, List.contains_iff_mem, and_true, and_assoc, Decidable.not_and_iff_or_not]

theorem weighted_append (i : Nat) (l m : List Char) :
    weighted i (l ++ m) = weighted i l + weighted (i + l.length) m := by
  induction l generalizing i with
  | nil => simp [weighted]
  | cons c l ih => simp only [List.cons_append, weighted, ih, List.length_cons, Nat.add_assoc, Nat.add_comm 1]

/-- A key with one wrong digit is refused, wherever the digit is, unless the check digit is zero: only there two sums
share one digit. -/
@[rule "B-BR-EMP-232"]
theorem a_key_with_one_wrong_digit_is_refused (before after : List Char) (a b : Char) (ha : a.isDigit = true)
    (hb : b.isDigit = true) (differ : value a ≠ value b) (place : before.length < 43)
    (right : (key (before ++ a :: after)).reason = none) (wrong : (key (before ++ b :: after)).reason = none) :
    value ((before ++ a :: after).getD 43 '0') = 0 := by
  obtain ⟨_, _, _, _, x, _⟩ := (key_ok _).mp right
  obtain ⟨_, _, _, _, y, _⟩ := (key_ok _).mp wrong
  have cut (c : Char) : (before ++ c :: after).take 43 = before ++ c :: after.take (42 - before.length) := by
    rw [List.take_append, List.take_of_length_le (by omega)]
    rw [show 43 - before.length = (42 - before.length) + 1 by omega, List.take_succ_cons]
  have same : (before ++ b :: after).getD 43 '0' = (before ++ a :: after).getD 43 '0' := by
    simp only [List.getD_eq_getElem?_getD]
    rw [List.getElem?_append_right (by omega), List.getElem?_append_right (by omega)]
    rw [show 43 - before.length = (42 - before.length) + 1 by omega, List.getElem?_cons_succ, List.getElem?_cons_succ]
  rw [cut] at x y
  rw [same] at y
  have sum (c : Char) : weighted 0 (before ++ c :: after.take (42 - before.length)).reverse =
      weighted 0 (after.take (42 - before.length)).reverse +
        (value c * (2 + (after.take (42 - before.length)).reverse.length % 8) +
          weighted ((after.take (42 - before.length)).reverse.length + 1) before.reverse) := by
    rw [List.reverse_append, List.reverse_cons, List.append_assoc, weighted_append, List.singleton_append, weighted]
    simp
  simp only [checkDigit, sum] at x y
  have small (c : Char) (h : c.isDigit = true) : value c ≤ 9 := by
    simp only [Char.isDigit, Bool.and_eq_true, decide_eq_true_eq] at h
    have : c.toNat ≤ 57 := h.2
    simp only [value]; omega
  have sa := small a ha
  have sb := small b hb
  generalize value ((before ++ a :: after).getD 43 '0') = last at x y ⊢
  generalize weighted 0 (after.take (42 - before.length)).reverse = p at x y
  generalize weighted ((after.take (42 - before.length)).reverse.length + 1) before.reverse = q at x y
  generalize value a = u at *
  generalize value b = v at *
  have eight : (after.take (42 - before.length)).reverse.length % 8 < 8 := Nat.mod_lt _ (by decide)
  generalize (after.take (42 - before.length)).reverse.length % 8 = w at x y eight
  have : w = 0 ∨ w = 1 ∨ w = 2 ∨ w = 3 ∨ w = 4 ∨ w = 5 ∨ w = 6 ∨ w = 7 := by omega
  rcases this with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> (split at x <;> split at y <;> omega)

/-- What an accepted key says: 44 characters and nothing around them, a state, a month and one of the two models. Only
the place of the issuer may have letters. -/
@[rule "B-BR-EMP-232"]
theorem an_accepted_key_has_the_whole_profile (s : List Char) (h : (key s).reason = none) :
    s.length = 44 ∧ part s 0 2 ∈ states ∧ part s 4 6 ∈ months ∧ (part s 20 22 = "55" ∨ part s 20 22 = "65") ∧
      ∀ (i : Nat) (c : Char), s[i]? = some c → c.isDigit = true ∨ (6 ≤ i ∧ i < 18 ∧ c.isUpper = true) := by
  obtain ⟨all, length, head, tail, _, state, month, model⟩ := (key_ok s).mp h
  refine ⟨length, state, month, model, fun i c at_ => ?_⟩
  by_cases low : i < 6
  · exact .inl (head c (List.mem_of_getElem? (i := i) (by rw [List.getElem?_take, ite_eq_left low]; exact at_)))
  · by_cases high : 18 ≤ i
    · exact .inl (tail c (List.mem_of_getElem? (i := i - 18) (by
        rw [List.getElem?_drop, show 18 + (i - 18) = i by omega]; exact at_)))
    · rcases all c (List.mem_of_getElem? at_) with d | u
      · exact .inl d
      · exact .inr ⟨by omega, by omega, u⟩

/-! ### The total of a contingency code (B-BR-EMP-233, 234) -/

def number (l : List Char) : Nat := l.foldl (fun n c => 10 * n + value c) 0

def digits (l : List Char) : Bool := !l.isEmpty && l.all (·.isDigit)

/-- The text before and after the first mark, and whether the mark is there. -/
def cut (mark : Char) (l : List Char) : List Char × Option (List Char) :=
  (l.takeWhile (· ≠ mark), match l.dropWhile (· ≠ mark) with | [] => none | _ :: rest => some rest)

/-- `parseAmount`: the exact centavos, when they are not above the greatest amount of the company values. -/
def amount (l : List Char) : Option (Option Nat) :=
  let whole := (cut '.' l).1
  if (cut '.' l).2.any fun f => f.length ≠ 2 || !digits f then none
  else if !digits whole || decide (13 < whole.length) then none
  else if whole.head? = some '0' ∧ 1 < whole.length then none
  else
    let cents := number (whole ++ (cut '.' l).2.getD ['0', '0'])
    some (if cents ≤ 1000000000000 then some cents else none)

theorem number_append (l : List Char) (a b : Char) :
    number (l ++ [a, b]) = 100 * number l + 10 * value a + value b := by
  simp only [number, List.foldl_append, List.foldl_cons, List.foldl_nil]; omega

/-- The centavos are the number that is written, never rounded: without a fraction they are the reals times one
hundred, with one it has exactly two digits. -/
@[rule "B-BR-EMP-233"]
theorem a_total_is_exact (l : List Char) (cents : Nat) (h : amount l = some (some cents)) :
    (∃ whole, l = whole ∧ '.' ∉ whole ∧ cents = 100 * number whole) ∨
      ∃ whole a b, l = whole ++ ['.', a, b] ∧ '.' ∉ whole ∧ cents = 100 * number whole + 10 * value a + value b := by
  have no : '.' ∉ l.takeWhile (· ≠ '.') := by
    intro m
    have := List.all_eq_true.mp (List.all_takeWhile (l := l) (p := fun c : Char => decide (c ≠ '.'))) _ m
    simp at this
  have whole := List.takeWhile_append_dropWhile (p := fun c : Char => decide (c ≠ '.')) (l := l)
  have parts : cut '.' l = (l.takeWhile (· ≠ '.'),
      match l.dropWhile (· ≠ '.') with | [] => none | _ :: rest => some rest) := rfl
  unfold amount at h
  cases d : l.dropWhile (· ≠ '.') with
  | nil =>
    rw [d, List.append_nil] at whole
    rw [d, whole] at parts
    rw [parts] at h
    simp only [Option.any_none, Bool.false_eq_true, ite_false, Option.getD_none, number_append] at h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · left
      refine ⟨l, rfl, by rw [whole] at no; exact no, ?_⟩
      have : value '0' = 0 := by decide
      simp only [Option.some.injEq] at h
      omega
    · cases h
  | cons mark rest =>
    have first : mark = '.' := by
      have := List.head?_dropWhile_not (fun c : Char => decide (c ≠ '.')) l
      rw [d] at this; simpa using this
    rw [d] at parts whole
    rw [parts] at h
    simp only [Option.any_some, Option.getD_some] at h
    split at h
    · cases h
    rename_i shape
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · right
      simp only [Bool.or_eq_true, decide_eq_true_eq, not_or, Decidable.not_not] at shape
      match rest, shape.1 with
      | [a, b], _ =>
        refine ⟨l.takeWhile (· ≠ '.'), a, b, ?_, no, ?_⟩
        · rw [first] at whole; exact whole.symm
        · simp only [Option.some.injEq, number_append] at h; exact h.symm
    · cases h

/-! ### The QR code (B-BR-EMP-233) -/

def lower (l : List Char) : List Char := l.map (·.toLower)

def scheme (l : List Char) : Option (List Char) :=
  if lower (l.take 8) = "https://".toList then some (l.drop 8)
  else if lower (l.take 7) = "http://".toList then some (l.drop 7)
  else none

def splitAt_ (mark : Char) : List Char → List (List Char)
  | [] => [[]]
  | c :: rest => if c = mark then [] :: splitAt_ mark rest else match splitAt_ mark rest with
    | first :: others => (c :: first) :: others
    | [] => [[c]]

def suffix : List Char := ".gov.br".toList

def label (l : List Char) : Bool :=
  !l.isEmpty && decide (l.length ≤ 63) && l.head? != some '-' && l.getLast? != some '-' &&
    l.all fun c => c.isDigit || c.isLower || c == '-'

def governmentHost (raw : List Char) : Bool :=
  decide (raw.length ≤ 253) && (lower raw).drop (raw.length - 7) == suffix && (splitAt_ '.' (lower raw)).all label

def hex (c : Char) : Option Nat :=
  if c.isDigit then some (c.toNat - 48)
  else if 'a' ≤ c ∧ c ≤ 'f' then some (c.toNat - 87)
  else if 'A' ≤ c ∧ c ≤ 'F' then some (c.toNat - 55)
  else none

/-- Every escape, decoded. No answer for a character that is not visible, a fragment or a broken escape. -/
def decode : List Char → Option (List Char)
  | [] => some []
  | '%' :: a :: b :: rest => do
    let code := 16 * (← hex a) + (← hex b)
    if 33 ≤ code ∧ code ≤ 126 then (← decode rest) |> (Char.ofNat code :: ·) |> some else none
  | c :: rest => if 33 ≤ c.toNat ∧ c.toNat ≤ 126 ∧ c ≠ '#' ∧ c ≠ '%' then (decode rest).map (c :: ·) else none

def hexadecimal (l : List Char) (least most : Nat) : Bool :=
  decide (least ≤ l.length ∧ l.length ≤ most) && l.all fun c => (hex c).isSome

def csc (l : List Char) : Bool := digits l && decide (l.length ≤ 6)

structure Ref where
  key : List Char
  version : String
  environment : String
  layout : String
  total : Option (List Char)
  deriving DecidableEq, Repr

/-- `qrFields`: which layout the fields are, when they are one. -/
def layout : List (List Char) → Option Ref
  | [k, ['2'], e, id, hash] => if (e = ['1'] ∨ e = ['2']) ∧ csc id ∧ hexadecimal hash 40 40 then
      some ⟨k, "2", if e = ['1'] then "PRODUCTION" else "HOMOLOGATION", "ONLINE", none⟩ else none
  | [k, ['2'], e, day, total, digest, id, hash] =>
    if (e = ['1'] ∨ e = ['2']) ∧ (amount total).isSome ∧
        (day.length = 2 ∧ digits day ∧ 1 ≤ number day ∧ number day ≤ 31) ∧
        hexadecimal digest 1 128 ∧ csc id ∧ hexadecimal hash 40 40 then
      some ⟨k, "2", if e = ['1'] then "PRODUCTION" else "HOMOLOGATION", "OFFLINE", some total⟩ else none
  | [k, ['3'], e] => if e = ['1'] ∨ e = ['2'] then
      some ⟨k, "3", if e = ['1'] then "PRODUCTION" else "HOMOLOGATION", "ONLINE", none⟩ else none
  | _ => none

def host (rest : List Char) : List Char := rest.takeWhile fun c => c ≠ '/' && c ≠ '?'
def query (rest : List Char) : List Char :=
  (((rest.dropWhile fun c => c ≠ '/' && c ≠ '?').dropWhile (· ≠ '?')).drop 1)

def before : List String := ["QR_SIZE", "QR_URL", "QR_PARAMETERS", "QR_VERSION", "QR_FIELDS"]

/-- `CheckQRCode`: what ran, and the reference when all of it passed. -/
def qr (text : String) : Ran × Option Ref :=
  let fail (n : Nat) (reason : String) : Ran × Option Ref := (⟨before.take n, some reason⟩, none)
  if 2953 < text.utf8ByteSize then fail 1 "QR_TOO_LARGE"
  else match scheme text.toList with
    | none => fail 2 "QR_NOT_URL"
    | some rest =>
      if !governmentHost (host rest) then fail 2 "QR_HOST_UNSUPPORTED"
      else if (decode text.toList).isNone then fail 2 "QR_MALFORMED"
      else
        let parts := splitAt_ '&' (query rest)
        if !parts.any fun p => (cut '=' p).1 = ['p'] then fail 3 "QR_FORMAT_UNSUPPORTED"
        else if parts.length ≠ 1 then fail 3 "QR_UNEXPECTED_PARAMETER"
        else
          let fields := splitAt_ '|' ((decode ((cut '=' (parts.headD [])).2.getD [])).getD [])
          if fields.length < 2 ∨ (fields[1]? ≠ some ['2'] ∧ fields[1]? ≠ some ['3']) then
            fail 4 "QR_VERSION_UNSUPPORTED"
          else if fields[1]? = some ['3'] ∧ fields.length ≠ 3 then fail 4 "QR_VARIANT_UNSUPPORTED"
          else match layout fields with
            | none => fail 5 "QR_FIELDS"
            | some r =>
              let k := key r.key
              if k.reason.isSome then (⟨before ++ k.checks, k.reason⟩, none)
              else if part r.key 20 22 ≠ "65" then
                (⟨before ++ k.checks ++ ["QR_MODEL"], some "QR_MODEL_UNSUPPORTED"⟩, none)
              else (⟨before ++ k.checks ++ ["QR_MODEL"], none⟩, some r)

theorem qr_ok (text : String) (r : Ref) (h : (qr text).2 = some r) :
    text.utf8ByteSize ≤ 2953 ∧ (∃ rest, scheme text.toList = some rest ∧ governmentHost (host rest) = true ∧
      (splitAt_ '&' (query rest)).length = 1 ∧ ∃ fields, layout fields = some r) ∧ (key r.key).reason = none ∧
      part r.key 20 22 = "65" ∧ (qr text).1.reason = none := by
  unfold qr at h ⊢
  simp only at h ⊢
  split at h
  · cases h
  rename_i size
  split at h
  · cases h
  rename_i rest eq
  split at h
  · cases h
  rename_i gov
  split at h
  · cases h
  rename_i visible
  split at h
  · cases h
  rename_i named
  split at h
  · cases h
  rename_i one
  split at h
  · cases h
  rename_i version
  split at h
  · cases h
  rename_i variant
  split at h
  · cases h
  rename_i r' shape
  split at h
  · cases h
  rename_i sound
  split at h
  · cases h
  rename_i model
  simp only [Option.some.injEq] at h
  subst h
  refine ⟨by omega, ⟨rest, eq, by simpa using gov, by simpa using one, _, shape⟩, by simpa using sound,
    by simpa using model, ?_⟩
  simp only [size, gov, visible, named, one, version, variant, sound, model, ite_false, Bool.false_eq_true]

theorem lower_length (l : List Char) : (lower l).length = l.length := by simp [lower]

theorem label_ok (l : List Char) (h : label l = true) :
    l ≠ [] ∧ ∀ c ∈ l, c.isDigit = true ∨ c.isLower = true ∨ c = '-' := by
  simp only [label, Bool.and_eq_true, List.all_eq_true, Bool.or_eq_true, beq_iff_eq, or_assoc] at h
  exact ⟨by simpa using h.1.1.1.1, h.2⟩

theorem split_members (mark : Char) (l : List Char) (c : Char) (mem : c ∈ l) (other : c ≠ mark) :
    ∃ p ∈ splitAt_ mark l, c ∈ p := by
  induction l with
  | nil => cases mem
  | cons x l ih =>
    simp only [splitAt_]
    split
    · rename_i is
      rcases List.mem_cons.mp mem with rfl | rest
      · exact absurd is other
      · obtain ⟨p, hp, cp⟩ := ih rest; exact ⟨p, List.mem_cons_of_mem _ hp, cp⟩
    · split
      · rename_i first others eq
        rcases List.mem_cons.mp mem with rfl | rest
        · exact ⟨_, List.mem_cons_self, by simp⟩
        · obtain ⟨p, hp, cp⟩ := ih rest
          rw [eq] at hp
          rcases List.mem_cons.mp hp with rfl | hp
          · exact ⟨_, List.mem_cons_self, List.mem_cons_of_mem _ cp⟩
          · exact ⟨p, List.mem_cons_of_mem _ hp, cp⟩
      · rename_i eq
        rcases List.mem_cons.mp mem with rfl | rest
        · exact ⟨_, List.mem_cons_self, by simp⟩
        · obtain ⟨p, hp, _⟩ := ih rest; rw [eq] at hp; cases hp

/-- An accepted code points to a host of the government and to nothing else: between the scheme and the first slash or
question mark there is a name that ends in `.gov.br`, with only letters, digits, hyphens and dots, so no user, no port
and no other host before it. -/
@[rule "B-BR-EMP-233"]
theorem an_accepted_code_is_of_a_government_host (text : String) (r : Ref) (h : (qr text).2 = some r) :
    ∃ rest, scheme text.toList = some rest ∧
      (∃ name, name ≠ [] ∧ lower (host rest) = name ++ suffix) ∧
      ∀ c ∈ lower (host rest), c.isDigit = true ∨ c.isLower = true ∨ c = '-' ∨ c = '.' := by
  obtain ⟨_, ⟨rest, eq, gov, _⟩, _⟩ := qr_ok text r h
  refine ⟨rest, eq, ?_, ?_⟩
  · simp only [governmentHost, Bool.and_eq_true, beq_iff_eq] at gov
    obtain ⟨⟨_, ends⟩, labels⟩ := gov
    refine ⟨(lower (host rest)).take ((host rest).length - 7), ?_, by rw [← ends, List.take_append_drop]⟩
    intro empty
    have whole := List.take_append_drop ((host rest).length - 7) (lower (host rest))
    rw [empty, List.nil_append, ends] at whole
    rw [← whole] at labels
    exact absurd labels (by decide)
  · intro c mem
    by_cases dot : c = '.'
    · exact .inr (.inr (.inr dot))
    · obtain ⟨p, hp, cp⟩ := split_members '.' _ c mem dot
      simp only [governmentHost, Bool.and_eq_true, List.all_eq_true] at gov
      rcases (label_ok p (gov.2 p hp)).2 c cp with a | a | a
      · exact .inl a
      · exact .inr (.inl a)
      · exact .inr (.inr (.inl a))

/-- An accepted code has a sound key of a consumer invoice, and only the contingency layout has a total. -/
@[rule "B-BR-EMP-233"]
theorem an_accepted_code_has_a_key_of_a_consumer_invoice (text : String) (r : Ref) (h : (qr text).2 = some r) :
    (key r.key).reason = none ∧ part r.key 20 22 = "65" ∧ text.utf8ByteSize ≤ 2953 ∧
      (r.version = "2" ∨ r.version = "3") ∧ (r.environment = "PRODUCTION" ∨ r.environment = "HOMOLOGATION") ∧
      (r.layout = "OFFLINE" ↔ r.total ≠ none) ∧ (r.version = "3" → r.layout = "ONLINE") ∧
      ∀ t ∈ r.total, (amount t).isSome = true := by
  obtain ⟨size, ⟨rest, _, _, _, fields, shape⟩, sound, model, _⟩ := qr_ok text r h
  refine ⟨sound, model, size, ?_⟩
  unfold layout at shape
  split at shape
  · split at shape
    · cases shape; refine ⟨.inl rfl, ?_, by simp, by simp, by simp⟩; simp only []; split <;> simp
    · cases shape
  · split at shape
    · rename_i whole
      cases shape
      refine ⟨.inl rfl, ?_, by simp, by simp, by simpa using whole.2.1⟩; simp only []; split <;> simp
    · cases shape
  · split at shape
    · cases shape; refine ⟨.inr rfl, ?_, by simp, by simp, by simp⟩; simp only []; split <;> simp
    · cases shape
  · cases shape

/-! ### The answer (B-BR-EMP-231) -/

/-- The check that each reason belongs to, and whether the reason says only that the input is not handled here. -/
def reasons : List (String × String × Bool) := [
  ("KEY_CHARACTER", "KEY_FORMAT", false), ("KEY_LENGTH", "KEY_FORMAT", false),
  ("KEY_CHECK_DIGIT", "KEY_CHECK_DIGIT", false), ("KEY_STATE", "KEY_FIELDS", false), ("KEY_MONTH", "KEY_FIELDS", false),
  ("KEY_MODEL_UNSUPPORTED", "KEY_FIELDS", true), ("QR_TOO_LARGE", "QR_SIZE", false), ("QR_NOT_URL", "QR_URL", true),
  ("QR_HOST_UNSUPPORTED", "QR_URL", true), ("QR_MALFORMED", "QR_URL", false),
  ("QR_FORMAT_UNSUPPORTED", "QR_PARAMETERS", true), ("QR_UNEXPECTED_PARAMETER", "QR_PARAMETERS", false),
  ("QR_VERSION_UNSUPPORTED", "QR_VERSION", true), ("QR_VARIANT_UNSUPPORTED", "QR_VERSION", true),
  ("QR_FIELDS", "QR_FIELDS", false), ("QR_MODEL_UNSUPPORTED", "QR_MODEL", true)]

def outcome : Option String → String
  | none => "STRUCTURE_OK"
  | some r => match reasons.find? (·.1 == r) with
    | some (_, _, true) => "UNSUPPORTED"
    | some (_, _, false) => "STRUCTURE_INVALID"
    | none => ""

/-- The last check that ran is the one that decided, and its reason is one of the closed list. -/
def Decided (r : Ran) : Prop := ∀ x, r.reason = some x → ∃ check, r.checks.getLast? = some check ∧
  (reasons.any fun (name, of_, _) => name == x && of_ == check) = true

theorem key_decided (s : List Char) : Decided (key s) := by
  unfold key Decided
  intro x
  repeat' split
  all_goals (intro h; cases h)
  all_goals exact ⟨_, rfl, by decide⟩

/-- The four ways in which a code is answered. -/
def Way (x : Ran × Option Ref) : Prop :=
  (∃ n reason, x = (⟨before.take n, some reason⟩, none) ∧ Decided ⟨before.take n, some reason⟩) ∨
    (∃ r : Ref, (key r.key).reason.isSome = true ∧ x = (⟨before ++ (key r.key).checks, (key r.key).reason⟩, none)) ∨
    (∃ checks, x = (⟨checks ++ ["QR_MODEL"], some "QR_MODEL_UNSUPPORTED"⟩, none)) ∨
    ∃ checks r, x = (⟨checks, none⟩, some r)

theorem qr_ways (text : String) : Way (qr text) := by
  have early (n : Nat) (reason : String) (known : ∃ check, (before.take n).getLast? = some check ∧
      (reasons.any fun (name, of_, _) => name == reason && of_ == check) = true) :
      Decided ⟨before.take n, some reason⟩ := by intro x h; cases h; exact known
  unfold qr
  dsimp only
  split
  · exact .inl ⟨1, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · exact .inl ⟨2, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · exact .inl ⟨2, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · exact .inl ⟨2, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · exact .inl ⟨3, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · exact .inl ⟨3, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · exact .inl ⟨4, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · exact .inl ⟨4, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · exact .inl ⟨5, _, rfl, early _ _ ⟨_, rfl, by decide⟩⟩
  split
  · rename_i bad; exact .inr (.inl ⟨_, bad, rfl⟩)
  split
  · exact .inr (.inr (.inl ⟨_, rfl⟩))
  · exact .inr (.inr (.inr ⟨_, _, rfl⟩))

/-- A refused code or key says why with one reason of the closed list, the last check that ran is the one of that
reason, and nothing of what was read comes out. -/
@[rule "B-BR-EMP-231"]
theorem the_last_check_decides_and_a_refusal_shows_nothing (text : String) :
    Decided (key text.toList) ∧ Decided (qr text).1 ∧ ((qr text).1.reason ≠ none ↔ (qr text).2 = none) := by
  refine ⟨key_decided _, ?_⟩
  rcases qr_ways text with ⟨n, reason, eq, known⟩ | ⟨r, bad, eq⟩ | ⟨checks, eq⟩ | ⟨checks, r, eq⟩ <;> rw [eq]
  · exact ⟨known, by simp⟩
  · refine ⟨fun x h => ?_, ⟨fun _ => rfl, fun _ => Option.isSome_iff_ne_none.mp bad⟩⟩
    obtain ⟨check, last, known⟩ := key_decided r.key x h
    exact ⟨check, by rw [List.getLast?_append, last]; rfl, known⟩
  · refine ⟨fun x h => ?_, by simp⟩
    cases h
    exact ⟨"QR_MODEL", by rw [List.getLast?_append]; rfl, by decide⟩
  · exact ⟨fun x h => (by cases h), by simp⟩

/-- Two keys are compared only when both are sound, and then the answer is whether they are the same. -/
def compare (a b : List Char) : Option Bool :=
  if (key a).reason = none ∧ (key b).reason = none then some (a = b) else none

/-! ### Cases -/

def command (r : Ran) : String := match outcome r.reason with | "UNSUPPORTED" => "" | o => o

def Ran.json (r : Ran) : List (String × Json) := [("outcome", outcome r.reason), ("reason", r.reason.getD ""),
  ("checks", toJson r.checks), ("command", command r)]

def keyFields (s : List Char) : List (String × Json) := [("state", part s 0 2), ("yearMonth", part s 2 6),
  ("issuer", part s 6 20), ("model", part s 20 22), ("series", part s 22 25), ("number", part s 25 34),
  ("emission", part s 34 35), ("code", part s 35 43), ("digit", part s 43 44)]

def keyCase (s : String) : Json :=
  let r := key s.toList
  vector (Json.mkObj [("text", s)]) (Json.mkObj (r.json ++ if r.reason = none then keyFields s.toList else []))

/-- A key with the digit that closes it. -/
def close (body : String) : String := body ++ toString (checkDigit body.toList)

def body (state : String := "35") (month : String := "2611") (issuer : String := "11222333000181")
    (model : String := "65") (code : String := "10000001") : String :=
  state ++ month ++ issuer ++ model ++ "001" ++ "000000123" ++ "1" ++ code

def put (s : String) (i : Nat) (c : Char) : String := String.ofList (s.toList.set i c)

def keyCases : Array Json := Id.run do
  let mut out := #[]
  let good := close body
  let texts := [good, close (body (model := "55")), close (body (issuer := "12ABC34501DE35")), "", good ++ "0",
    String.ofList (good.toList.take 43), " " ++ good, good ++ " ", good.toLower, "NFe" ++ good, "3526 1111"]
  out := out ++ (texts.map keyCase).toArray
  for state in ["11", "10", "18", "34", "53", "54", "99", "00"] do
    out := out.push (keyCase (close (body (state := state))))
  for month in ["2600", "2601", "2612", "2613", "9912"] do out := out.push (keyCase (close (body (month := month))))
  for model in ["57", "59", "67", "00"] do out := out.push (keyCase (close (body (model := model))))
  -- Every digit that a key can end with, and each of them with every other last digit.
  for n in List.range 24 do
    let text := close (body (code := toString (10000000 + n)))
    out := out.push (keyCase text)
    out := out.push (keyCase (put text 43 (Char.ofNat (48 + (n % 10)))))
  -- One wrong character in each place, with a check digit that is zero and with one that is not.
  let zero := close (body (code := "10000006"))
  for i in List.range 44 do
    for text in [good, zero] do
      let c := text.toList.getD i '0'
      out := out.push (keyCase (put text i (Char.ofNat (48 + (c.toNat - 48 + 1) % 10))))
    out := out.push (keyCase (put good i 'A'))
  for c in ['a', 'é', '/', ':', '@', '['] do out := out.push (keyCase (put good 10 c))
  return out

def qrCase (text : String) : Json :=
  let (ran, r) := qr text
  vector (Json.mkObj [("text", text)]) (Json.mkObj (ran.json ++ match r with
    | none => []
    | some r => [("key", Json.str (String.ofList r.key)), ("version", r.version), ("environment", r.environment),
        ("layout", r.layout)] ++ match r.total with
      | none => []
      | some t => [("total", Json.str (String.ofList t))] ++ match amount t with
        | some (some n) => [("centavos", toJson n)]
        | _ => []))

def qrCases : Array Json := Id.run do
  let mut out := #[]
  let hash := "".pushn 'a' 20 ++ "".pushn '9' 20
  let good := close body
  let url (host : String) (value : String) := "https://" ++ host ++ "/qrcode?p=" ++ value
  let plain := "www.fazenda.sp.gov.br"
  let online := good ++ "|2|1|1|" ++ hash
  let offline (day total : String) := good ++ "|2|2|" ++ day ++ "|" ++ total ++ "|" ++ hash ++ "|000001|" ++ hash
  -- Schemes and hosts.
  for text in [url plain online, "HTTP://" ++ plain ++ "/?p=" ++ online, "ftp://" ++ plain ++ "/?p=" ++ online, online,
      "", "https:/" ++ plain, "https://", "https://" ++ plain ++ "?p=" ++ online,
      "https://" ++ plain ++ "/a/b?p=" ++ online] do
    out := out.push (qrCase text)
  for host in ["WWW.Fazenda.SP.GOV.BR", "sp.gov.br", "gov.br", ".gov.br", "x..gov.br", "sp.gov.br.", "sp.gov.br:443",
      "sp.gov.br@example.com", "user@sp.gov.br", "example.com", "example.com#.gov.br", "sp-gov.br", "xgov.br",
      "-a.gov.br", "a-.gov.br", "a-b.gov.br", "a_b.gov.br", "10.0.0.1", "gov.br.example.com", "é.gov.br",
      "sp.gov.br.example.com", "sp.gov.br%2eexample.com",
      "".pushn 'a' 63 ++ ".gov.br", "".pushn 'a' 64 ++ ".gov.br"] do
    out := out.push (qrCase (url host online))
  -- What a URL may contain.
  for value in [online.replace "|" "%7C", online.replace "|" "%7c", online.replace "|" "%7", online ++ "%",
      online ++ "%2", online ++ "%zz", online ++ "%20", online ++ "%00", online ++ " ", online ++ "#x", online ++ "é",
      online.replace "3" "%33"] do
    out := out.push (qrCase (url plain value))
  for query in ["", "p", "p=", "P=" ++ online, "chNFe=" ++ good, "p=" ++ online ++ "&p=" ++ online,
      "p=" ++ online ++ "&x=1", "x=1&p=" ++ online, "p=" ++ online ++ "&", "p=" ++ online ++ "=", "x=1"] do
    out := out.push (qrCase ("https://" ++ plain ++ "/qrcode?" ++ query))
  -- Versions and layouts.
  for value in [good, good ++ "|", good ++ "|1|1|1|" ++ hash, good ++ "|3|1", good ++ "|3|2", good ++ "|3|3",
      good ++ "|3|", good ++ "|3|1|1", good ++ "|3", good ++ "|2", good ++ "|2|1|1", good ++ "|2|3|1|" ++ hash,
      good ++ "|2|1||" ++ hash, good ++ "|2|1|1234567|" ++ hash, good ++ "|2|1|123456|" ++ hash,
      good ++ "|2|1|1a|" ++ hash, online ++ "0",
      online ++ "|", good ++ "|2|1|1|" ++ hash.replace "a" "g", good ++ "|2|1|1|" ++ hash.replace "a" "F", "|3|1",
      close (body (model := "55")) ++ "|3|1", close (body (model := "57")) ++ "|3|1", put good 43 '1' ++ "|3|1",
      put good 43 '2' ++ "|3|1"] do
    out := out.push (qrCase (url plain value))
  for day in ["01", "31", "00", "32", "1", "001", "1a", "0:", ""] do
    out := out.push (qrCase (url plain (offline day "10.00")))
  for total in ["0", "0.00", "0.01", "10", "10.5", "10.50", "10.505", "010.50", "00.50", ".50", "10.", "-1.00", "1,00",
      "", "9999999999999.99", "99999999999999", "10000000000.00", "10000000000.01", "1.2.3", "1.a0"] do
    out := out.push (qrCase (url plain (offline "14" total)))
  -- The size of the largest symbol.
  let short := "https://" ++ plain ++ "/?p=" ++ good ++ "|3|1"
  for size in [2953, 2954] do
    let path := "".pushn 'a' (size - short.length)
    out := out.push (qrCase ("https://" ++ plain ++ "/" ++ path ++ "?p=" ++ good ++ "|3|1"))
  return out

def compareCases : Array Json :=
  let texts := [close body, close (body (model := "55")), close (body (code := "10000002")), "123",
    close (body (model := "57"))]
  (texts.flatMap fun (a : String) => texts.map fun (b : String) => vector (Json.mkObj [("left", a), ("right", b)])
    (match compare a.toList b.toList with
      | none => Json.str "NOT_COMPARABLE" | some true => "STRUCTURE_OK" | some false => "KEY_MISMATCH")).toArray

def vectors : List Vectors :=
  [⟨"emp2/fiscal-key", ["B-BR-EMP-231", "B-BR-EMP-232"], keyCases⟩,
   ⟨"emp2/fiscal-qr", ["B-BR-EMP-231", "B-BR-EMP-233"], qrCases⟩,
   ⟨"emp2/fiscal-compare", ["B-BR-EMP-231"], compareCases⟩]

end Abastevo.Emp2Fiscal

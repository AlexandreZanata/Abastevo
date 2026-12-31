import Abastevo.Rules.MoneyMeter

/-! A reading that a driver records apart from a trip: what the phone accepts as typed, and when it warns that the
value is lower than the last one (`docs/enterprise/contract.md`, B-BR-EMP-643). -/

namespace Abastevo.Emp6Reading

open Lean
open MoneyMeter (Kind entry)

/-! ### The value as typed -/

/-- The spaces around a text say nothing. -/
def trim (text : List Char) : List Char :=
  ((text.dropWhile (· == ' ')).reverse.dropWhile (· == ' ')).reverse

/-- A comma and a dot both separate the decimals. -/
def dot (c : Char) : Char := if c = ',' then '.' else c

/-- `MeterValues.typed`: kilometres for an odometer, hours for an hour meter; the answer is metres or seconds. -/
def typed (kind : Kind) (raw : List Char) (modulus : Option Nat) : Option Nat :=
  entry kind (match kind with | .odometer => .km | .hours => .decimal) ((trim raw).map dot) [] modulus

/-- A value that does not fit the meter saves nothing. -/
@[rule "B-BR-EMP-643"]
theorem what_is_kept_fits_the_meter (kind : Kind) (raw : List Char) (modulus : Option Nat) (v : Nat)
    (h : typed kind raw modulus = some v) : v ≤ kind.bound ∧ ∀ m ∈ modulus, v < m :=
  MoneyMeter.no_entry_passes_the_ceiling _ _ _ _ _ _ h

theorem dot_space (c : Char) : (dot c == ' ') = (c == ' ') := by
  unfold dot
  split
  · rename_i e; subst e; decide
  · rfl

theorem trim_map (text : List Char) : trim (text.map dot) = (trim text).map dot := by
  have drop (l : List Char) : (l.map dot).dropWhile (· == ' ') = (l.dropWhile (· == ' ')).map dot := by
    induction l with
    | nil => rfl
    | cons c rest ih => simp only [List.map_cons, List.dropWhile_cons, dot_space, ih]; split <;> simp
  simp only [trim, drop, ← List.map_reverse]

/-- Who types a comma and who types a dot record the same reading. -/
@[rule "B-BR-EMP-643"]
theorem a_comma_and_a_dot_are_the_same (kind : Kind) (raw : List Char) (modulus : Option Nat) :
    typed kind (raw.map dot) modulus = typed kind raw modulus := by
  have twice : dot ∘ dot = dot := by
    funext c
    simp only [Function.comp, dot]
    split <;> simp_all
  simp only [typed, trim_map, List.map_map, twice]

theorem one_dot (kind : Kind) (scale digits : Nat) (modulus : Option Nat) (text : List Char) (v : Nat)
    (h : MoneyMeter.decimal kind scale digits modulus text = some v) : text.count '.' ≤ 1 := by
  have front : (text.takeWhile (· != '.')).count '.' = 0 := by
    rw [List.count_eq_zero]
    intro m
    have := List.all_takeWhile (p := (· != '.')) (l := text)
    simp only [List.all_eq_true] at this
    exact absurd (this _ m) (by decide)
  have parts := List.takeWhile_append_dropWhile (p := (· != '.')) (l := text)
  rw [← parts, List.count_append, front, Nat.zero_add]
  simp only [MoneyMeter.decimal] at h
  split at h
  · simp at h
  · rename_i e; rw [e]; simp
  · rename_i c part _ e
    split at h
    · simp at h
    · rename_i shape
      have digits : ∀ d ∈ part, d.isDigit = true := by
        intro d m
        cases value : d.isDigit with
        | true => rfl
        | false => exact absurd (Or.inr (Or.inr (List.any_eq_true.mpr ⟨d, m, by simp [value]⟩))) shape
      have none_left : part.count '.' = 0 := by
        rw [List.count_eq_zero]
        intro m
        exact absurd (digits _ m) (by decide)
      rw [e, List.count_cons, none_left]
      split <;> omega

/-- `123.456,7` is not read as anything: a reading has one separator at most, so no digit moves by three places. -/
@[rule "B-BR-EMP-643"]
theorem a_thousands_separator_is_refused (kind : Kind) (raw : List Char) (modulus : Option Nat)
    (two : 1 < (trim raw).count ',' + (trim raw).count '.') : typed kind raw modulus = none := by
  have count (l : List Char) : (l.map dot).count '.' = l.count ',' + l.count '.' := by
    induction l with
    | nil => rfl
    | cons c rest ih =>
      simp only [List.map_cons, List.count_cons, ih, dot]
      by_cases a : c = ','
      · subst a; simp; omega
      · by_cases b : c = '.' <;> simp [a, b] <;> omega
  cases value : typed kind raw modulus with
  | none => rfl
  | some v =>
    have : ((trim raw).map dot).count '.' ≤ 1 := by
      cases kind <;> exact one_dot _ _ _ _ _ _ value
    rw [count] at this
    omega

/-! ### The hint -/

inductive Sync | saved | sending | sent | accepted | review | refused
  deriving DecidableEq, Repr

def Sync.code : Sync → String
  | saved => "SAVED_ON_DEVICE" | sending => "SENDING" | sent => "SENT" | accepted => "ACCEPTED"
  | review => "NEEDS_REVIEW" | refused => "REJECTED"

def Sync.all : List Sync := [saved, sending, sent, accepted, review, refused]

/-- A reading that this phone keeps, newest first. -/
structure Kept where
  meter : Nat
  segment : Nat
  sync : Sync
  kind : Kind
  units : Nat

/-- The last reading that can still count: the server did not refuse it, and it is of this meter as installed. -/
def last (kept : List Kept) (meter segment : Nat) : Option Kept :=
  kept.find? fun r => decide (r.sync ≠ .refused ∧ r.meter = meter ∧ r.segment = segment)

/-- `MeterReadingHints.belowLast`. -/
def belowLast (kept : List Kept) (meter segment : Nat) (kind : Kind) (raw : List Char) : Bool :=
  match last kept meter segment, typed kind raw none with
  | some r, some v => decide (r.kind = kind ∧ v < r.units)
  | _, _ => false

/-- The warning is a hint: it appears only beside a value that the phone reads, so it never stands for a refusal, and
the value is below a reading of the same meter that the server did not refuse. -/
@[rule "B-BR-EMP-643"]
theorem a_lower_value_is_a_hint_and_never_a_refusal (kept : List Kept) (meter segment : Nat) (kind : Kind)
    (raw : List Char) (h : belowLast kept meter segment kind raw = true) :
    ∃ v, typed kind raw none = some v ∧
      ∃ r ∈ kept, r.meter = meter ∧ r.segment = segment ∧ r.sync ≠ .refused ∧ r.kind = kind ∧ v < r.units := by
  simp only [belowLast] at h
  split at h
  · rename_i r v found value
    simp only [decide_eq_true_eq] at h
    have right := List.find?_some found
    simp only [decide_eq_true_eq] at right
    exact ⟨v, value, r, List.mem_of_find?_eq_some found, right.2.1, right.2.2, right.1, h.1, h.2⟩
  · simp at h

/-- A refused reading, and the reading of another meter or of one that was replaced, neither warn nor hide a warning. -/
@[rule "B-BR-EMP-643"]
theorem a_refused_or_foreign_reading_changes_no_hint (r : Kept) (kept : List Kept) (meter segment : Nat) (kind : Kind)
    (raw : List Char) (other : r.sync = .refused ∨ r.meter ≠ meter ∨ r.segment ≠ segment) :
    belowLast (r :: kept) meter segment kind raw = belowLast kept meter segment kind raw := by
  have skip : last (r :: kept) meter segment = last kept meter segment := by
    simp only [last, List.find?_cons]
    have : ¬(r.sync ≠ .refused ∧ r.meter = meter ∧ r.segment = segment) := by
      rintro ⟨a, b, c⟩
      rcases other with x | x | x <;> contradiction
    simp [this]
  simp only [belowLast, skip]

/-! ### Cases for the code -/

def typedCase (kind : Kind) (raw : String) (modulus : Option Nat := none) : Json :=
  vector (Json.mkObj [("kind", kind.code), ("text", raw), ("modulus", toJson modulus)])
    (toJson (typed kind raw.toList modulus))

def texts : List String :=
  ["", " ", "0", "0,0", "0.1", "00", "01", "123456,7", " 123456,7 ", "123456.7", "123.456,7", "123,456.7", "1,2,3",
    "1251.75", "12,345", "12,3456", ",5", "5,", ".", "-1", "+1", "1 000", "1e3", "12km", "1000000", "1000000,01",
    "1000000,001", "1000000001", "1000000000", "1000000000,001", "99999999999999999999"]

def typedCases : Array Json :=
  ((texts.flatMap fun t => [typedCase .odometer t, typedCase .hours t])
    ++ [999999, 1000000, 1000001].map (fun m => typedCase .odometer "1000" (some m))
    ++ [3599, 3600, 3601].map (fun m => typedCase .hours "1,0" (some m))).toArray

def Kept.json (r : Kept) : Json := Json.mkObj [("meter", r.meter), ("segment", r.segment), ("sync", r.sync.code),
  ("kind", r.kind.code), ("units", r.units)]

/-- The person types a value of meter 1, installed as segment 1. -/
def hintCase (kept : List Kept) (kind : Kind) (raw : String) : Json :=
  vector (Json.mkObj [("kind", kind.code), ("text", raw), ("meter", (1 : Nat)), ("segment", (1 : Nat)),
      ("kept", Json.arr (kept.map Kept.json).toArray)])
    (Json.bool (belowLast kept 1 1 kind raw.toList))

def hintCases : Array Json :=
  let at_ (units : Nat) (sync : Sync := .saved) (meter segment : Nat := 1) (kind : Kind := .odometer) : Kept :=
    ⟨meter, segment, sync, kind, units⟩
  ([hintCase [] .odometer "1"]
    ++ ["99,9", "99.999", "100", "100,001", "abc", "", "1.000,0"].map (hintCase [at_ 100000] .odometer)
    ++ Sync.all.flatMap (fun s => [hintCase [at_ 100000 s] .odometer "99",
        hintCase [at_ 100000 s, at_ 50000] .odometer "99",
        hintCase [at_ 100000 s, at_ 50000] .odometer "49"])
    ++ [ hintCase [at_ 100000 .saved 2 1] .odometer "99", hintCase [at_ 100000 .saved 1 2] .odometer "99",
      hintCase [at_ 100000 .saved 2 1, at_ 98000] .odometer "99",
      hintCase [at_ 100000 .saved 1 2, at_ 99500] .odometer "99",
      hintCase [at_ 50000, at_ 100000] .odometer "99", hintCase [at_ 100000, at_ 50000] .odometer "99",
      hintCase [at_ 100000 .saved 1 1 .hours] .odometer "99", hintCase [at_ 3600 .saved 1 1 .hours] .hours "0,99",
      hintCase [at_ 3600 .saved 1 1 .hours] .hours "1", hintCase [at_ 3600 .saved 1 1 .hours] .hours "1,01" ]).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/meter-typed", ["B-BR-EMP-643"], typedCases⟩, ⟨"emp6/meter-hint", ["B-BR-EMP-643"], hintCases⟩ ]

end Abastevo.Emp6Reading

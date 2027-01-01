import Abastevo.Rules.Emp4Expense
import Abastevo.Rules.Emp1Queue

/-! An expense that a driver writes on the phone (`docs/enterprise/contract.md`, B-BR-EMP-517, 519 and 521): the text of
an amount, the operation that the phone builds from it and what the screen may say. What the server reads is the model
of `Emp4Expense`, which runs on the server's own code. -/

namespace Abastevo.Emp5Expense

open Lean (Json toJson)
open Emp4Expense (Submission Payer Answer direct ceiling)

/-! ### The text of an amount (B-BR-EMP-519) -/

def digit (c : Char) : Option Nat := if '0' ≤ c ∧ c ≤ '9' then some (c.toNat - '0'.toNat) else none

/-- The value of a list of digits, or nothing when another character is among them. -/
def value : Nat → List Char → Option Nat
  | n, [] => some n
  | n, c :: rest => (digit c).bind fun d => value (n * 10 + d) rest

def isSeparator (c : Char) : Bool := c == ',' || c == '.'

/-- `FuelingEntry.money` on a text without spaces around it: reais with a comma or a point, in centavos. -/
def centavos (text : List Char) : Option Nat :=
  if text = [] ∨ 24 < text.length then none
  else
    let whole := text.takeWhile (!isSeparator ·)
    match text.dropWhile (!isSeparator ·) with
    | [] => value 0 (whole ++ ['0', '0'])
    | [_] => none
    | [_, a] => value 0 (whole ++ [a, '0'])
    | [_, a, b] => value 0 (whole ++ [a, b])
    | _ => none

/-- The ten characters of the digits. -/
def shown (n : Nat) : Char := Char.ofNat ('0'.toNat + n)

theorem digit_shown : ∀ n, n < 10 → digit (shown n) = some n ∧ isSeparator (shown n) = false := by decide +kernel

/-- The number that a list of digits writes. -/
def number (l : List Nat) : Nat := l.foldl (fun n d => n * 10 + d) 0

theorem value_append (l : List Nat) (small : ∀ d ∈ l, d < 10) (rest : List Char) (n : Nat) :
    value n (l.map shown ++ rest) = value (l.foldl (fun n d => n * 10 + d) n) rest := by
  induction l generalizing n with
  | nil => rfl
  | cons d more ih =>
    simp only [List.map_cons, List.cons_append, value, (digit_shown d (small d (by simp))).1, Option.bind_some,
      List.foldl_cons]
    exact ih (fun x m => small x (by simp [m])) _

theorem split_at (l : List Nat) (small : ∀ d ∈ l, d < 10) (c : Char) (sep : isSeparator c = true) (rest : List Char) :
    (l.map shown ++ c :: rest).takeWhile (!isSeparator ·) = l.map shown ∧
      (l.map shown ++ c :: rest).dropWhile (!isSeparator ·) = c :: rest := by
  have all : ∀ x ∈ l.map shown, (!isSeparator x) = true := by
    intro x m; obtain ⟨d, i, rfl⟩ := List.mem_map.mp m; simp [(digit_shown d (small d i)).2]
  constructor
  · rw [List.takeWhile_append_of_pos all]; simp [sep]
  · rw [List.dropWhile_append_of_pos all]; simp [sep]

/-- What the driver types is what is saved: reais with two decimals, with a comma or a point, become exactly that many
centavos, for every amount; nothing is rounded. -/
@[rule "B-BR-EMP-519"]
theorem the_typed_amount_is_the_saved_one (reais : List Nat) (a b : Nat) (c : Char) (small : ∀ d ∈ reais, d < 10)
    (ha : a < 10) (hb : b < 10) (sep : c = ',' ∨ c = '.') (short : reais.length ≤ 21) :
    centavos (reais.map shown ++ [c, shown a, shown b]) = some (number reais * 100 + a * 10 + b) ∧
      centavos (reais.map shown ++ [c, shown a]) = some (number reais * 100 + a * 10) := by
  have is : isSeparator c = true := by rcases sep with rfl | rfl <;> rfl
  constructor
  · have n : ¬(reais.map shown ++ [c, shown a, shown b] = [] ∨ 24 < (reais.map shown ++ [c, shown a,
      shown b]).length) := by
      simp; omega
    obtain ⟨t, d⟩ := split_at reais small c is [shown a, shown b]
    simp only [centavos, n, ite_false, t, d]
    rw [value_append reais small]
    simp only [value, (digit_shown a ha).1, (digit_shown b hb).1, Option.bind_some, Option.some.injEq, number]
    omega
  · have n : ¬(reais.map shown ++ [c, shown a] = [] ∨ 24 < (reais.map shown ++ [c, shown a]).length) := by simp; omega
    obtain ⟨t, d⟩ := split_at reais small c is [shown a]
    simp only [centavos, n, ite_false, t, d]
    rw [value_append reais small]
    simp only [value, (digit_shown a ha).1, (digit_shown 0 (by decide)).1, Option.bind_some, Option.some.injEq, number,
      show '0' = shown 0 from rfl]
    omega

theorem value_digits (l : List Char) (n m : Nat) (h : value n l = some m) : ∀ c ∈ l, (digit c).isSome = true := by
  induction l generalizing n with
  | nil => simp
  | cons c rest ih =>
    simp only [value] at h
    cases d : digit c with
    | none => simp [d] at h
    | some x =>
      simp only [d, Option.bind_some] at h
      intro y m
      rcases List.mem_cons.mp m with rfl | m
      · simp [d]
      · exact ih _ h y m

/-- Anything else is refused, never guessed: an amount that is read has only digits and at most one separator, with one
or two digits after it. A third decimal, a grouping point, a sign or a currency never becomes money. -/
@[rule "B-BR-EMP-519"]
theorem only_plain_reais_are_read (text : List Char) (n : Nat) (h : centavos text = some n) :
    (∀ c ∈ text, (digit c).isSome = true) ∨ ∃ whole fraction c, text = whole ++ c :: fraction ∧ isSeparator c = true ∧
      (fraction.length = 1 ∨ fraction.length = 2) ∧ ∀ x ∈ whole ++ fraction, (digit x).isSome = true := by
  unfold centavos at h
  split at h
  · simp at h
  · have whole := List.takeWhile_append_dropWhile (p := (!isSeparator ·)) (l := text)
    have sep : ∀ c rest, text.dropWhile (!isSeparator ·) = c :: rest → isSeparator c = true := by
      intro c rest e
      have := List.head?_dropWhile_not (!isSeparator ·) text
      rw [e] at this; simpa using this
    simp only at h
    split at h
    · rename_i e
      left; rw [e, List.append_nil] at whole; rw [← whole]
      exact fun c m => value_digits _ _ _ h c (List.mem_append.mpr (.inl m))
    · simp at h
    · rename_i c a e
      right
      refine ⟨_, [a], c, by rw [← e]; exact whole.symm, sep _ _ e, .inl rfl, fun x m => value_digits _ _ _ h x ?_⟩
      rcases List.mem_append.mp m with m | m
      · exact List.mem_append.mpr (.inl m)
      · exact List.mem_append.mpr (.inr (by simp at m; simp [m]))
    · rename_i c a b e
      right
      exact ⟨_, [a, b], c, by rw [← e]; exact whole.symm, sep _ _ e, .inr rfl, value_digits _ _ _ h⟩
    · simp at h

/-! ### The operation (B-BR-EMP-517) -/

/-- What the driver chose; `linked` is the trip that he named, which only the envelope carries. -/
structure Entry where
  paid : List Char
  company : List Char
  category : String
  payer : Payer := .employee
  linked : Bool := false

/-- The operation that `ExpenseOperations.submit` writes: no other field can be filled. -/
def Entry.operation (e : Entry) (paid company : Nat) : Submission :=
  { category := e.category, paid := some paid, company := some company, payer := e.payer,
    soft := if e.linked then .valid else .absent, withTrips := true }

/-- `EnterpriseExpenseService.record` up to the queue: the operation that is saved, or nothing. -/
def Entry.saved (e : Entry) : Option Submission :=
  match centavos e.paid, centavos e.company with
  | some p, some c =>
    let s := e.operation p c
    if ¬direct.contains e.category ∨ s.read ≠ .accepted then none else some s
  | _, _ => none

/-- Every expense that the phone saves is one that the server takes, with the amounts that were typed, a direct category
and no more for the company than was paid; it never claims a trip in the field that the server refuses. -/
@[rule "B-BR-EMP-517"]
theorem the_server_reads_every_expense_that_the_phone_saves (e : Entry) (s : Submission) (h : e.saved = some s) :
    s.read = .accepted ∧ s.category = e.category ∧ e.category ∈ direct ∧ s.trip = .absent ∧
      ∃ p c, centavos e.paid = some p ∧ centavos e.company = some c ∧ s.paid = some (p : Int) ∧
        s.company = some (c : Int) ∧ c ≤ p ∧ (p : Int) ≤ ceiling := by
  unfold Entry.saved at h
  cases p : centavos e.paid with
  | none => simp [p] at h
  | some p' =>
    cases c : centavos e.company with
    | none => simp [p, c] at h
    | some c' =>
      simp only [p, c] at h
      split at h
      · simp at h
      · rename_i ok
        simp only [not_or, Decidable.not_not, ne_eq] at ok
        simp only [Option.some.injEq] at h; subst h
        obtain ⟨_, _, _, _, _, _, _, paid, company, x, y, _, less, top⟩ :=
          Emp4Expense.an_accepted_submission_is_a_direct_expense _ ok.2
        simp only [Entry.operation, Option.some.injEq] at x y
        exact ⟨ok.2, rfl, by simpa using ok.1, rfl, p', c', rfl, rfl, rfl, rfl, by omega, by omega⟩

/-- Nothing is saved when the company would pay more than was paid, or for a cost of fuel. -/
@[rule "B-BR-EMP-517" "B-BR-EMP-519"]
theorem a_larger_company_part_is_never_saved (e : Entry) (p c : Nat) (paid : centavos e.paid = some p)
    (company : centavos e.company = some c) (wrong : p < c ∨ e.category = "FUEL") : e.saved = none := by
  cases s : e.saved with
  | none => rfl
  | some x =>
    obtain ⟨_, _, inside, _, p', c', a, b, _, _, le, _⟩ := the_server_reads_every_expense_that_the_phone_saves e x s
    rw [paid, Option.some.injEq] at a; rw [company, Option.some.injEq] at b
    rcases wrong with w | w
    · omega
    · rw [w] at inside; exact absurd inside (by decide)

/-! ### What the screen says (B-BR-EMP-521) -/

inductive Line | notSent | awaitingApproval | needsReview | refused
  deriving DecidableEq

/-- `ExpensePresentation.view`. -/
def line (i : Emp1Queue.Item) : Line := match i.status with
  | .accepted => .awaitingApproval | .needsReview => .needsReview | .rejected => .refused | _ => .notSent

/-- "Waiting for approval" is only said after the company took the expense: with its receipt, or with its decision of a
review. The phone has no word for an approval. -/
@[rule "B-BR-EMP-521"]
theorem waiting_for_approval_needs_the_company (i : Emp1Queue.Item) :
    (line i = .awaitingApproval ↔ i.answer = some .accepted ∨ (i.answer = some .review ∧ i.decision = some true)) ∧
      (line i = .notSent ↔ i.answer = none) := by
  obtain ⟨answer, _, decision, _, _, _⟩ := i
  cases answer with
  | none => simp [line, Emp1Queue.Item.status]
  | some a =>
    cases a <;> cases decision with
      | none => simp [line, Emp1Queue.Item.status]
      | some d => cases d <;> simp [line, Emp1Queue.Item.status]

/-! ### Cases for the code -/

def moneyCases : Array Json :=
  let list : List String := ["", "0", "00", "12", "12,5", "12,50", "12.50", "12,505", "12,", ",5", ".05", ",", ".",
      "1.234,56",
    "1,234.56", "1234567,89", "R$ 12", "R$12", "-1", "+1", "12,-5", "1 2", "12,5a", "a", "0,01", "0,009",
        "10000000000,00",
    "10000000000,01", "999999999999999999999999", "9999999999999999999999999", "123456789012345678901,23",
        "1234567890123456789012,23",
    "١٢", "12,٥", "007,10", "1,,2", "1..2", "1,.2"]
  (list.map fun (t : String) => vector (Json.mkObj [("text", t)]) (match centavos (t : String).toList with
    | none => .null | some n => toString n)).toArray

def entryCases : Array Json := Id.run do
  let mut all : List Entry := []
  let good : Entry := { paid := "12,50".toList, company := "12,50".toList, category := "TOLL" }
  for category in direct ++ ["FUEL", "MEALS", "toll", ""] do
    for linked in [false, true] do all := all ++ [{ good with category, linked }]
  for payer in [Payer.company, .employee] do all := all ++ [{ good with payer }]
  for paid in ["12,50", "0", "10000000000,00", "10000000000,01", "12,505", ""] do
    for company in ["12,50", "12,51", "0", "0,00", "10000000000", "x"] do
      all := all ++ [{ good with paid := paid.toList, company := company.toList }]
  return (all.map fun e => vector (Json.mkObj [("paid", String.ofList e.paid), ("company", String.ofList e.company),
      ("category", e.category), ("payer", e.payer.code), ("linked", e.linked)]) (match e.saved with
    | none => .null
    | some s => Json.mkObj [("paid", toJson s.paid), ("company", toJson s.company), ("category", s.category),
        ("payer", s.payer.code), ("linked", decide (s.soft = .valid))])).toArray

/-- The same forms that the server is asked to read, here for the phone: only the intake with trips exists there. -/
def readCases : Array Json := Id.run do
  let good : Submission := { withTrips := true }
  let mut all : List Submission := []
  for category in direct ++ ["FUEL", "MEALS", "toll", ""] do
    all := all ++ [{ good with category }, { good with category, attachments := true }]
  for paid in ([none, some 0, some 1250, some ceiling, some (ceiling + 1)] : List (Option Int)) do
    for company in ([none, some 0, some 1250, some 1251, some ceiling] : List (Option Int)) do
      all := all ++ [{ good with paid, company }]
  for payer in [Payer.company, .employee, .other] do all := all ++ [{ good with payer }]
  for trip in [Emp4Expense.Reference.absent, .valid, .wrong] do
    for soft in [Emp4Expense.Reference.absent, .valid, .wrong] do all := all ++ [{ good with trip, soft }]
  all := all ++ [{ good with entity := false }, { good with keys := .missing }, { good with keys := .extra },
    { good with asset := false }, { good with depends := true }, { good with depends := true, category := "FUEL" }]
  return (all.map fun s => vector s.json (Json.str s.read.code)).toArray

def Line.code : Line → String
  | notSent => "NOT_SENT"
  | awaitingApproval => "AWAITING_APPROVAL" | needsReview => "NEEDS_REVIEW" | refused => "REFUSED"

def lineCases : Array Json :=
  let list : List (Option Emp1Queue.Answer × Option Bool) := [(none, none), (some .accepted, none),
      (some .rejected, none),
    (some .review, none), (some .review, some true), (some .review, some false)]
  let code : Emp1Queue.Answer → String
    | .accepted => "ACCEPTED" | .review => "ACCEPTED_FOR_REVIEW" | .rejected => "REJECTED"
  (list.map fun (answer, decision) => vector (Json.mkObj [("answer",
      match answer with | none => .null | some a => code a),
      ("decision", match decision with | none => .null | some d => toJson d)]) (line { answer, decision }).code).toArray

def vectors : List Vectors :=
  [⟨"emp5/expense-amount", ["B-BR-EMP-519"], moneyCases⟩, ⟨"emp5/expense-entry", ["B-BR-EMP-517", "B-BR-EMP-519"],
      entryCases⟩,
    ⟨"emp5/expense-read", ["B-BR-EMP-517"], readCases⟩, ⟨"emp5/expense-line", ["B-BR-EMP-521"], lineCases⟩]

end Abastevo.Emp5Expense

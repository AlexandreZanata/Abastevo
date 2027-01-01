import Abastevo.Kernel.Contract

/-! B-BR-FIS-150 and 159: the exact numbers and the trace of the tax engine
(`docs/enterprise/fiscal/tax-calculation.md`, `internal/modules/fiscalissuance/domain/tax/{number,trace}.go`).
Every other Fiscal model rounds with `divide` of this file. -/

namespace Abastevo.Fis3Number

open Lean

/-- A refusal is a stable code and a field, never an amount. -/
structure Refusal where
  code : String
  field : String
  deriving DecidableEq, Repr

abbrev Answer (α : Type) := Except Refusal α

def refuse {α : Type} (code field : String) : Answer α := .error ⟨code, field⟩

/-- A check that stops the calculation. -/
def stop (when_ : Prop) [Decidable when_] (code field : String) : Answer Unit :=
  if when_ then refuse code field else .ok ()

/-- The same work for each item of a list; the first refusal stops it. -/
def each {α β : Type} (f : α → Answer β) : List α → Answer (List β)
  | [] => .ok []
  | a :: rest => f a >>= fun b => each f rest >>= fun more => .ok (b :: more)

theorem bind_ok {α β : Type} {x : Answer α} {f : α → Answer β} {v : β} :
    (x >>= f) = .ok v ↔ ∃ a, x = .ok a ∧ f a = .ok v := by
  cases x <;> simp [bind, Except.bind]

/-- A check gives no value: only that it passed matters. -/
theorem passed {p : Unit → Prop} : (∃ u, p u) ↔ p () := ⟨fun ⟨_, h⟩ => h, fun h => ⟨(), h⟩⟩

theorem stop_ok {when_ : Prop} [Decidable when_] {code field : String} {u : Unit} :
    stop when_ code field = .ok u ↔ ¬when_ := by
  simp only [stop, refuse]; split <;> simp_all

theorem each_mem {α β : Type} {f : α → Answer β} : ∀ {l : List α} {r : List β}, each f l = .ok r →
    ∀ b ∈ r, ∃ a ∈ l, f a = .ok b := by
  intro l
  induction l with
  | nil => intro r h b m; simp only [each, Except.ok.injEq] at h; subst h; cases m
  | cons a rest ih =>
    intro r h b m
    simp only [each, bind_ok, Except.ok.injEq] at h
    obtain ⟨x, hx, more, hm, rfl⟩ := h
    rcases List.mem_cons.mp m with rfl | m
    · exact ⟨a, List.mem_cons_self, hx⟩
    · obtain ⟨y, my, e⟩ := ih hm b m; exact ⟨y, List.mem_cons_of_mem _ my, e⟩

theorem each_length {α β : Type} {f : α → Answer β} : ∀ {l : List α} {r : List β}, each f l = .ok r →
    r.length = l.length := by
  intro l
  induction l with
  | nil => intro r h; simp only [each, Except.ok.injEq] at h; subst h; rfl
  | cons a rest ih =>
    intro r h
    simp only [each, bind_ok, Except.ok.injEq] at h
    obtain ⟨x, hx, more, hm, rfl⟩ := h
    simp [ih hm]

def maxMoney : Int := 1000000000000

/-- One hundred percent: a percentage has six decimals. -/
def whole : Int := 100000000

def int64 : Int := 9223372036854775807

/-! ### Rounding (B-BR-FIS-150) -/

inductive Mode
  | halfUp | halfEven | down
  /-- Refuses a remainder. A caller cannot name it. -/
  | exact
  | unknown
  deriving DecidableEq, Repr

/-- The rounding that a caller may name. There is no default. -/
def named : String → Mode
  | "HALF_UP" => .halfUp
  | "HALF_EVEN" => .halfEven
  | "DOWN" => .down
  | "EXACT" => .exact
  | _ => .unknown

def allowed (m : Mode) : Bool := decide (m = .halfUp) || decide (m = .halfEven) || decide (m = .down)

/-- Whether the quotient goes one up, or the refusal of the mode. -/
def up (m : Mode) (q r d : Int) : Answer Bool := match m with
  | .halfUp => .ok (decide (d ≤ 2 * r))
  | .halfEven => .ok (decide (d < 2 * r) || (decide (2 * r = d) && decide (q % 2 = 1)))
  | .down => .ok false
  | .exact => if r = 0 then .ok false else refuse "PRECISION_LOSS" "fraction"
  | .unknown => refuse "INVALID_INPUT" "rounding"

def divide (n d : Int) (m : Mode) : Answer Int :=
  if n < 0 ∨ d ≤ 0 then refuse "INVALID_INPUT" "fraction"
  else match up m (n / d) (n % d) d with
    | .error e => .error e
    | .ok more =>
      let v := if more then n / d + 1 else n / d
      if int64 < v then refuse "OUT_OF_RANGE" "fraction" else .ok v

/-- What an answer of `divide` says, before the modes are told apart. -/
theorem divide_ok {n d v : Int} {m : Mode} (h : divide n d m = .ok v) :
    0 ≤ n ∧ 0 < d ∧ v ≤ int64 ∧ ∃ more, up m (n / d) (n % d) d = .ok more ∧
      v = if more then n / d + 1 else n / d := by
  simp only [divide, refuse] at h
  split at h
  · cases h
  split at h
  · cases h
  · rename_i more e
    by_cases big : int64 < (if more = true then n / d + 1 else n / d)
    · simp only [big, ite_true] at h; cases h
    · simp only [big, ite_false] at h; cases h; exact ⟨by omega, by omega, by omega, more, e, rfl⟩

theorem parts {n d : Int} (pos : 0 < d) : d * (n / d) + n % d = n ∧ 0 ≤ n % d ∧ n % d < d :=
  ⟨Int.mul_ediv_add_emod n d, Int.emod_nonneg n (by omega), Int.emod_lt_of_pos n pos⟩

/-- Half up: the answer is the nearest integer, and exactly half a unit goes up. -/
@[rule "B-BR-FIS-150"]
theorem half_up_is_the_nearest_and_a_half_goes_up {n d v : Int} (h : divide n d .halfUp = .ok v) :
    2 * n < 2 * (d * v) + d ∧ 2 * (d * v) ≤ 2 * n + d := by
  obtain ⟨_, pos, _, more, e, rfl⟩ := divide_ok h
  obtain ⟨a, b, c⟩ := parts (n := n) pos
  simp only [up, Except.ok.injEq] at e
  subst e
  split <;> simp_all only [decide_eq_true_eq, Int.mul_add] <;> omega

/-- Half even: the answer is never more than half a unit away, and at exactly half it is even. -/
@[rule "B-BR-FIS-150"]
theorem half_even_is_the_nearest_and_a_half_goes_to_the_even {n d v : Int} (h : divide n d .halfEven = .ok v) :
    2 * n ≤ 2 * (d * v) + d ∧ 2 * (d * v) ≤ 2 * n + d ∧
      (2 * n = 2 * (d * v) + d ∨ 2 * (d * v) = 2 * n + d → v % 2 = 0) := by
  obtain ⟨_, pos, _, more, e, rfl⟩ := divide_ok h
  obtain ⟨a, b, c⟩ := parts (n := n) pos
  simp only [up, Except.ok.injEq] at e
  subst e
  split <;> simp_all only [Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq, Int.mul_add] <;> omega

/-- Down: the answer is never above the exact value, and never a whole unit below it. -/
@[rule "B-BR-FIS-150"]
theorem down_is_never_above_the_exact_value {n d v : Int} (h : divide n d .down = .ok v) :
    d * v ≤ n ∧ n < d * v + d := by
  obtain ⟨_, pos, _, more, e, rfl⟩ := divide_ok h
  obtain ⟨a, b, c⟩ := parts (n := n) pos
  simp only [up, Except.ok.injEq] at e
  subst e
  simp only [Bool.false_eq_true, ite_false]; omega

/-- The mode of the intermediate values loses nothing: it answers only when the division has no remainder. -/
@[rule "B-BR-FIS-150"]
theorem an_exact_division_loses_nothing {n d v : Int} (h : divide n d .exact = .ok v) : d * v = n := by
  obtain ⟨_, pos, _, more, e, rfl⟩ := divide_ok h
  obtain ⟨a, b, c⟩ := parts (n := n) pos
  simp only [up, refuse] at e
  split at e
  · cases e; simp only [Bool.false_eq_true, ite_false]; omega
  · cases e

/-- Whoever does not name one of the three modes gets no number. -/
@[rule "B-BR-FIS-150"]
theorem there_is_no_default_rounding (n d v : Int) (text : String) (no : text ≠ "HALF_UP" ∧ text ≠ "HALF_EVEN" ∧
    text ≠ "DOWN") : allowed (named text) = false ∧ (text ≠ "EXACT" → divide n d (named text) ≠ .ok v) := by
  have say : named text = .exact ∧ text = "EXACT" ∨ named text = .unknown := by
    unfold named; split <;> simp_all
  refine ⟨by rcases say with ⟨e, _⟩ | e <;> rw [e] <;> decide, fun other h => ?_⟩
  rcases say with ⟨_, t⟩ | e
  · exact other t
  · rw [e] at h
    obtain ⟨_, _, _, more, u, _⟩ := divide_ok h
    simp [up, refuse] at u

theorem divide_nonneg {n d v : Int} {m : Mode} (h : divide n d m = .ok v) : 0 ≤ v := by
  obtain ⟨a, pos, _, more, _, rfl⟩ := divide_ok h
  have := Int.ediv_nonneg a (Int.le_of_lt pos)
  split <;> omega

/-- A division of the field, with the limit of the field. -/
def number_ (field : String) (limit : Int) (a : Answer Int) : Answer Int := match a with
  | .error e => .error ⟨e.code, field⟩
  | .ok v => if limit < v then refuse "OUT_OF_RANGE" field else .ok v

theorem number_ok {field : String} {limit v : Int} {a : Answer Int} (h : number_ field limit a = .ok v) :
    a = .ok v ∧ v ≤ limit := by
  cases a with
  | error e => cases h
  | ok w =>
    simp only [number_, refuse] at h
    split at h
    · cases h
    · cases h; exact ⟨rfl, by omega⟩

/-- A sum of the field, from zero to the greatest amount. -/
def bounded (v : Int) (negative field : String) : Answer Int :=
  if v < 0 then refuse negative field else if maxMoney < v then refuse "OUT_OF_RANGE" field else .ok v

theorem bounded_ok {v w : Int} {negative field : String} (h : bounded v negative field = .ok w) :
    w = v ∧ 0 ≤ v ∧ v ≤ maxMoney := by
  simp only [bounded, refuse] at h
  split at h
  · cases h
  split at h
  · cases h
  · cases h; exact ⟨rfl, by omega, by omega⟩

/-! ### Text (B-BR-FIS-150) -/

def value (c : Char) : Nat := c.toNat - 48

def number (l : List Char) : Nat := l.foldl (fun n c => 10 * n + value c) 0

/-- The text before the first point, and the text after it when there is one. -/
def cut (l : List Char) : List Char × Option (List Char) :=
  (l.takeWhile (· ≠ '.'), match l.dropWhile (· ≠ '.') with | [] => none | _ :: rest => some rest)

def parse (text : List Char) (decimals limit : Nat) : Answer Nat :=
  let whole := (cut text).1
  let fraction := (cut text).2.getD []
  if whole = [] ∨ (cut text).2 = some [] ∨ (1 < whole.length ∧ whole.head? = some '0') then
    refuse "INVALID_INPUT" "number"
  else if !(whole ++ fraction).all (·.isDigit) then refuse "INVALID_INPUT" "number"
  else if decimals < fraction.length then refuse "PRECISION_LOSS" "number"
  else if 12 < whole.length then refuse "OUT_OF_RANGE" "number"
  else
    let v := number (whole ++ fraction) * 10 ^ (decimals - fraction.length)
    if limit < v then refuse "OUT_OF_RANGE" "number" else .ok v

/-- An accepted text is digits with at most one point between them, and the number is what is written: nothing was
rounded, cut or guessed, and it is inside the limit. -/
@[rule "B-BR-FIS-150"]
theorem a_text_is_read_exactly_or_refused {text : List Char} {decimals limit v : Nat}
    (h : parse text decimals limit = .ok v) :
    ∃ whole fraction, (text = whole ∧ fraction = [] ∨ text = whole ++ '.' :: fraction ∧ fraction ≠ []) ∧ whole ≠ [] ∧
      (∀ c ∈ whole ++ fraction, c.isDigit = true) ∧ fraction.length ≤ decimals ∧ v ≤ limit ∧
      v * 10 ^ fraction.length = number (whole ++ fraction) * 10 ^ decimals := by
  simp only [parse, refuse] at h
  split at h
  · cases h
  rename_i shape
  split at h
  · cases h
  rename_i digits
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  rename_i few _ _
  cases h
  simp only [not_or] at shape
  have power : 10 ^ (decimals - ((cut text).2.getD []).length) * 10 ^ ((cut text).2.getD []).length =
    10 ^ decimals := by
    rw [← Nat.pow_add]; congr 1; omega
  refine ⟨(cut text).1, (cut text).2.getD [], ?_, shape.1, ?_, by omega, by omega, by rw [Nat.mul_assoc, power]⟩
  · have join := List.takeWhile_append_dropWhile (p := fun c : Char => decide (c ≠ '.')) (l := text)
    have two := shape.2.1
    simp only [cut] at two ⊢
    split
    · rename_i d; rw [d, List.append_nil] at join; exact .inl ⟨join.symm, rfl⟩
    · rename_i mark rest d
      rw [d] at join two
      have first : mark = '.' := by
        have := List.head?_dropWhile_not (fun c : Char => decide (c ≠ '.')) text
        rw [d] at this; simpa using this
      subst first
      exact .inr ⟨join.symm, by simpa using two⟩
  · intro c m
    have all := List.all_eq_true.mp (by simpa using digits : ((cut text).1 ++ (cut text).2.getD []).all (·.isDigit) =
      true)
    exact all c m

/-! ### Civil dates -/

/-- A date is the number `yyyymmdd`, which keeps the order of the text. -/
def leap (y : Nat) : Bool := y % 4 == 0 && (y % 100 != 0 || y % 400 == 0)

def monthDays (y m : Nat) : Nat := match m with
  | 1 | 3 | 5 | 7 | 8 | 10 | 12 => 31
  | 4 | 6 | 9 | 11 => 30
  | 2 => if leap y then 29 else 28
  | _ => 0

def validDate (n : Nat) : Bool := decide (1 ≤ n % 100) && decide (n % 100 ≤ monthDays (n / 10000) (n / 100 % 100))

def checkDate (n : Nat) : Answer Unit :=
  if !validDate n then refuse "INVALID_INPUT" "date"
  else if n < 20260101 ∨ 20301231 < n then refuse "UNSUPPORTED_DATE" "date" else .ok ()

/-! ### The trace (B-BR-FIS-159) -/

structure Step where
  field : String
  sum : Bool
  terms : List Int
  divisors : List Int
  mode : Mode
  result : Int
  deriving DecidableEq, Repr

def product (l : List Int) : Int := l.foldl (· * ·) 1

/-- The step again, from its recorded terms alone. -/
def Step.replay (s : Step) : Answer Int :=
  if s.sum then
    let total := s.terms.sum
    if total < -int64 - 1 ∨ int64 < total then refuse "OUT_OF_RANGE" s.field else .ok total
  else divide (product s.terms) (product s.divisors) s.mode

structure Trace where
  steps : List Step
  error : Option Refusal
  deriving DecidableEq, Repr

/-- One number: the step, its limit and the code of a negative result. The first refusal stays. -/
def Trace.run (t : Trace) (s : Step) (limit : Int) (negative : String) : Trace × Int :=
  if t.error.isSome then (t, 0)
  else match s.replay with
    | .error e => ({ t with error := some ⟨e.code, s.field⟩ }, 0)
    | .ok v =>
      if v < 0 then ({ t with error := some ⟨negative, s.field⟩ }, 0)
      else if limit < v then ({ t with error := some ⟨"OUT_OF_RANGE", s.field⟩ }, 0)
      else ({ t with steps := t.steps ++ [{ s with result := v }] }, v)

def Trace.all (t : Trace) (work : List (Step × Int × String)) : Trace :=
  work.foldl (fun t w => (t.run w.1 w.2.1 w.2.2).1) t

theorem replay_ignores_the_result (s : Step) (v : Int) : ({ s with result := v } : Step).replay = s.replay := rfl

theorem run_keeps (t : Trace) (s : Step) (limit : Int) (negative : String)
    (good : ∀ s ∈ t.steps, s.replay = .ok s.result ∧ 0 ≤ s.result) :
    ∀ x ∈ (t.run s limit negative).1.steps, x.replay = .ok x.result ∧ 0 ≤ x.result := by
  intro x hx
  simp only [Trace.run] at hx
  split at hx
  · exact good x hx
  split at hx
  · exact good x hx
  · rename_i v e
    split at hx
    · exact good x hx
    split at hx
    · exact good x hx
    · simp only [List.mem_append, List.mem_singleton] at hx
      rcases hx with old | new
      · exact good x old
      · subst new; exact ⟨by rw [replay_ignores_the_result]; exact e, by simp only; omega⟩

/-- Every number of the trace comes again, the same integer, from the terms of its own step. -/
@[rule "B-BR-FIS-159"]
theorem replaying_a_step_returns_the_same_integer (work : List (Step × Int × String)) :
    ∀ s ∈ (Trace.all ⟨[], none⟩ work).steps, s.replay = .ok s.result ∧ 0 ≤ s.result := by
  suffices ∀ t : Trace, (∀ s ∈ t.steps, s.replay = .ok s.result ∧ 0 ≤ s.result) →
      ∀ s ∈ (t.all work).steps, s.replay = .ok s.result ∧ 0 ≤ s.result from this ⟨[], none⟩ (by simp)
  induction work with
  | nil => exact fun t good => good
  | cons w rest ih => exact fun t good => ih _ (run_keeps t w.1 w.2.1 w.2.2 good)

/-- A number is what its step records, inside its limit, or it is a refusal: it never passes without a step. -/
@[rule "B-BR-FIS-159"]
theorem a_number_without_a_step_is_a_refusal (t : Trace) (s : Step) (limit : Int) (negative : String) :
    (t.run s limit negative).1.error.isSome = true ∨
      ∃ v, 0 ≤ v ∧ v ≤ limit ∧ (t.run s limit negative) = (⟨t.steps ++ [{ s with result := v }], none⟩, v) := by
  simp only [Trace.run]
  split
  · exact .inl ‹_›
  rename_i none_
  split
  · exact .inl rfl
  · split
    · exact .inl rfl
    split
    · exact .inl rfl
    · rename_i v _ _ _
      refine .inr ⟨v, by omega, by omega, ?_⟩
      cases h : t.error with
      | none => rfl
      | some e => rw [h] at none_; exact absurd rfl none_

/-- The first refusal stops the calculation: no later number and no later refusal takes its place. -/
@[rule "B-BR-FIS-159"]
theorem the_first_refusal_stays (t : Trace) (e : Refusal) (h : t.error = some e) (work : List (Step × Int × String)) :
    t.all work = t := by
  induction work with
  | nil => rfl
  | cons w rest ih => simpa only [Trace.all, List.foldl_cons, Trace.run, h, Option.isSome_some, ite_true] using ih

/-! ### Cases for the code -/

def answer {α : Type} [ToJson α] (zero : α) (a : Answer α) : Json := match a with
  | .ok v => Json.mkObj [("value", toJson v), ("refusal", "")]
  | .error e => Json.mkObj [("value", toJson zero), ("refusal", e.code ++ " " ++ e.field)]

def Mode.text : Mode → String
  | .halfUp => "HALF_UP" | .halfEven => "HALF_EVEN" | .down => "DOWN" | .exact => "EXACT" | .unknown => ""

def divideCases : Array Json :=
  let pairs : List (Int × Int) := [(-1, 1), (0, 1), (1, 0), (1, -1), (0, 7), (1, 2), (3, 2), (5, 2), (7, 2), (1, 3),
    (2, 3),
    (4, 3), (49, 100), (50, 100), (51, 100), (149, 100), (150, 100), (151, 100), (250, 100), (100, 100), (200, 100),
    (int64, 1), (int64 + 1, 1), (2 * int64 + 1, 2), (2 * int64, 2), (2 * int64 - 1, 2), (maxMoney * whole, whole),
    (maxMoney * whole * 10 ^ 12, 7 * 10 ^ 20)]
  (pairs.flatMap fun (n, d) => ["HALF_UP", "HALF_EVEN", "DOWN", "EXACT", "", "half_up"].map fun (text : String) =>
    vector (Json.mkObj [("n", n), ("d", d), ("mode", text)]) (answer 0 (divide n d (named text)))).toArray

def parseCases : Array Json :=
  ([("RATE", 6, 100000000), ("QUANTITY", 4, 100000000000), ("UNIT_RATE", 6, 1000000000000)].flatMap
    fun ((kind, decimals, limit) : String × Nat × Nat) =>
    ["", "0", "1", "10.4", "10.40", "0.1", ".1", "1.", "1.2.3", "01", "00", "0.0", "-1", "+1", "1e3", " 1", "1 ", "1,5",
      "१", "0.0001", "0.00001", "0.000001", "0.0000001", "0.0000000", "99.999999", "100", "100.000000", "100.000001",
      "101", "9999999.9999", "10000000", "10000000.0001", "999999.999999", "1000000", "1000000.000001", "999999999999",
      "1000000000000", "0000000000000", "9999999999999", "."].map fun (text : String) =>
      vector (Json.mkObj [("kind", kind), ("text", text)]) (answer 0 (parse text.toList decimals limit))).toArray

def dateCases : Array Json :=
  ([20251231, 20260101, 20260228, 20260229, 20260230, 20280229, 20280230, 20260431, 20260430, 20260631, 20260931,
    20261131, 20261031, 20260001, 20261301, 20260100, 20260132, 20270715, 20301231, 20310101, 21000229, 20000229].map
    fun (n : Nat) => vector (Json.mkObj [("date", n)]) (Json.str (match checkDate n with
      | .ok _ => ""
      | .error e => e.code ++ " " ++ e.field))).toArray

def stepJson (s : Step) : List (String × Json) :=
  [("field", s.field), ("sum", s.sum), ("terms", toJson s.terms), ("divisors", toJson s.divisors),
   ("mode", s.mode.text)]

def traceCase (work : List (Step × Int × String)) : Json :=
  let t := Trace.all ⟨[], none⟩ work
  vector (Json.mkObj [("work", Json.arr (work.map fun (s, limit, negative) =>
      Json.mkObj (stepJson s ++ [("limit", toJson limit), ("negative", Json.str negative)])).toArray)])
    (Json.mkObj [("results", toJson (t.steps.map (·.result))), ("fields", toJson (t.steps.map (·.field))),
      ("refusal", (t.error.map fun e => e.code ++ " " ++ e.field).getD "")])

def traceCases : Array Json :=
  let add (field : String) (terms : List Int) (limit : Int := maxMoney) (negative := "NEGATIVE_BASE") :
      Step × Int × String := (⟨field, true, terms, [], .unknown, 0⟩, limit, negative)
  let times (field : String) (terms divisors : List Int) (mode : Mode) (limit : Int := maxMoney) :
      Step × Int × String := (⟨field, false, terms, divisors, mode, 0⟩, limit, "INVALID_INPUT")
  #[traceCase [], traceCase [add "net" [100, 5, -3]], traceCase [add "net" []],
    traceCase [add "net" [3, -4]], traceCase [add "net" [3, -3]], traceCase [add "net" [3, -4] maxMoney "NEGATIVE_NET"],
    traceCase [add "net" [maxMoney]], traceCase [add "net" [maxMoney, 1]],
    traceCase [add "net" [int64, 1]], traceCase [add "net" [-int64, -1]], traceCase [add "net" [-int64, -2]],
    traceCase [add "a" [1], add "b" [-1], add "c" [2]], traceCase [add "a" [-1], times "b" [1] [0] .down],
    traceCase [times "x" [105, 50000000] [100000000] .halfUp],
    traceCase [times "x" [105, 50000000] [100000000] .halfEven],
    traceCase [times "x" [105, 50000000] [100000000] .down], traceCase [times "x" [105, 50000000] [100000000] .exact],
    traceCase [times "x" [106, 50000000] [100000000] .exact], traceCase [times "x" [106, 5] [10, 2, 5] .halfUp],
    traceCase [times "x" [106, 5] [] .halfUp], traceCase [times "x" [] [] .halfUp],
    traceCase [times "x" [-1, 5] [2] .down],
    traceCase [times "x" [1, 5] [2] .unknown], traceCase [times "x" [101] [1] .down 100],
    traceCase [times "x" [100] [1] .down 100], traceCase [times "x" [201] [2] .halfUp 100],
    traceCase [times "x" [201] [2] .halfEven 100],
    traceCase [add "a" [10], times "b" [10, 3] [4] .halfUp, add "c" [10, -8], times "d" [1, 1] [3] .exact, add "e" [1]]]

def vectors : List Vectors := [⟨"fis3/divide", ["B-BR-FIS-150"], divideCases⟩,
  ⟨"fis3/number", ["B-BR-FIS-150"], parseCases⟩, ⟨"fis3/date", ["B-BR-FIS-150"], dateCases⟩,
  ⟨"fis3/trace", ["B-BR-FIS-159"], traceCases⟩]

end Abastevo.Fis3Number

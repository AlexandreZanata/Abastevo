import Abastevo.Kernel.Contract

/-! Fiscal: payment terms and how a payment covers them (`docs/enterprise/fiscal/schedules.md`;
`internal/modules/fiscalissuance/domain/schedule`). A day is year, month and day here; the replay writes it as
YYYY-MM-DD, so other spellings of a date are outside the model. -/

namespace Abastevo.Fis1Schedule

open Lean

def maxValue : Int := 1000000000000

structure Day where
  y : Nat
  m : Nat
  d : Nat
  deriving DecidableEq, Repr

namespace Day
def leap (y : Nat) : Bool := (y % 4 == 0 && y % 100 != 0) || y % 400 == 0
def last (y m : Nat) : Nat :=
  if m = 2 then (if leap y then 29 else 28) else if m = 4 ∨ m = 6 ∨ m = 9 ∨ m = 11 then 30 else 31
/-- The order of the text YYYY-MM-DD. -/
def key (a : Day) : Nat := a.y * 10000 + a.m * 100 + a.d
abbrev ok (a : Day) : Prop := 2000 ≤ a.y ∧ a.y ≤ 2099 ∧ 1 ≤ a.m ∧ a.m ≤ 12 ∧ 1 ≤ a.d ∧ a.d ≤ last a.y a.m
end Day

structure Line where
  due : Day
  amount : Int
  deriving DecidableEq, Repr

/-- The loop of `Validate`: what is left of the face, or nothing when a line is refused. -/
def consume (left : Int) (after : Nat) : List Line → Option Int
  | [] => some left
  | l :: rest =>
    if l.amount < 1 ∨ left < l.amount ∨ ¬l.due.ok ∨ l.due.key ≤ after then none
    else consume (left - l.amount) l.due.key rest

/-- `schedule.Validate`; `none` is a missing list, and an empty list asks to clear the plan. -/
def validate (face : Int) : Option (List Line) → Bool
  | none => false
  | some lines =>
    if face < 1 ∨ maxValue < face ∨ 60 < lines.length then false
    else match consume face 0 lines with
      | none => false
      | some left => lines.isEmpty || decide (left = 0)

inductive State | paid | overdue | today | upcoming | cancelled
  deriving DecidableEq, Repr

namespace State
def code : State → String
  | paid => "PAID" | overdue => "OVERDUE" | today => "TODAY" | upcoming => "UPCOMING" | cancelled => "CANCELLED"
end State

structure Installment where
  due : Day
  amount : Int
  paid : Int
  balance : Int
  state : State
  deriving DecidableEq, Repr

def stateOf (balance : Int) (due today : Day) : State :=
  if balance = 0 then .paid else if due.key < today.key then .overdue else if due.key = today.key then
      .today else .upcoming

def cover (paid : Int) (corrected : Bool) (today : Day) : List Line → List Installment
  | [] => []
  | l :: rest =>
    if corrected then ⟨l.due, l.amount, 0, 0, .cancelled⟩ :: cover paid corrected today rest
    else
      let part := min paid l.amount
      ⟨l.due, l.amount, part, l.amount - part, stateOf (l.amount - part) l.due today⟩ ::
        cover (paid - part) corrected today rest

/-- `schedule.Allocate`. -/
def allocate (face paid : Int) (corrected : Bool) (today : Day) (lines : Option (List Line)) :
    Option (List Installment) :=
  let plan := lines.getD []
  if paid < 0 ∨ face < paid ∨ ¬today.ok ∨ validate face (some plan) = false then none
  else some (cover paid corrected today plan)

def total (lines : List Line) : Int := (lines.map (·.amount)).sum

/-! ### B-BR-FIS-020 -/

theorem consume_ok {lines : List Line} : ∀ {left : Int} {after : Nat} {rest : Int},
    consume left after lines = some rest →
    left = total lines + rest ∧ (∀ l ∈ lines, 1 ≤ l.amount ∧ l.due.ok ∧ after < l.due.key) ∧
      lines.Pairwise (fun a b => a.due.key < b.due.key) := by
  induction lines with
  | nil => intro left after rest h; simp only [consume, Option.some.injEq] at h; simp [total, h]
  | cons l lines ih =>
    intro left after rest h
    simp only [consume] at h
    split at h
    · cases h
    · rename_i x
      obtain ⟨sum, each, order⟩ := ih h
      have ok : l.due.ok := by
        by_cases t : l.due.ok
        · exact t
        · exact absurd (.inr (.inr (.inl t))) x
      refine ⟨by simp only [total, List.map_cons, List.sum_cons] at sum ⊢; omega, ?_, ?_⟩
      · intro one mem
        rcases List.mem_cons.1 mem with e | mem
        · subst e; exact ⟨by omega, ok, by omega⟩
        · have := each one mem; exact ⟨this.1, this.2.1, by omega⟩
      · exact List.pairwise_cons.2 ⟨fun one mem => (each one mem).2.2, order⟩

/-- An accepted plan has at most 60 lines of at least one centavo, on real days from 2000 to 2099 that strictly
increase, and it adds up to exactly the amount due. Only an empty list, which clears the plan, adds up to nothing. -/
@[rule "B-BR-FIS-020"]
theorem plan_adds_up_to_the_amount_due (face : Int) (lines : List Line) (h : validate face (some lines) = true) :
    lines.length ≤ 60 ∧ (lines ≠ [] → total lines = face) ∧
      (∀ l ∈ lines, 1 ≤ l.amount ∧ l.due.ok) ∧ lines.Pairwise (fun a b => a.due.key < b.due.key) := by
  simp only [validate] at h
  split at h
  · cases h
  · rename_i x
    split at h
    · cases h
    · rename_i left ok
      obtain ⟨sum, each, order⟩ := consume_ok ok
      refine ⟨by omega, fun some_ => ?_, fun l m => ⟨(each l m).1, (each l m).2.1⟩, order⟩
      have : left = 0 := by
        cases lines with
        | nil => exact absurd rfl some_
        | cons _ _ => simpa using h
      omega

/-- A missing list is not a request to clear, and no plan is accepted for an account without an amount due. -/
@[rule "B-BR-FIS-020"]
theorem missing_list_never_clears (face : Int) :
    validate face none = false ∧ (validate face (some []) = true ↔ 1 ≤ face ∧ face ≤ maxValue) := by
  refine ⟨rfl, ?_⟩
  simp only [validate, consume, List.length_nil, List.isEmpty_nil, Bool.true_or]
  split
  · simp; omega
  · simp; omega

/-! ### B-BR-FIS-021 -/

/-- What was planned before a line. -/
def before (lines : List Line) (i : Nat) : Int := total (lines.take i)

/-- Every line gets what is left of the payments after all earlier lines, up to its own amount. So a partial payment
reduces the earliest open line, and taking a payment back reopens the last covered line first. -/
@[rule "B-BR-FIS-021"]
theorem earliest_lines_are_covered_first (today : Day) (lines : List Line) : ∀ (paid : Int),
    0 ≤ paid → (∀ l ∈ lines, 1 ≤ l.amount) → ∀ i (hi : i < lines.length),
      ∃ one, (cover paid false today lines)[i]? = some one ∧ one.due = lines[i].due ∧ one.amount = lines[i].amount ∧
        one.paid = max 0 (min (paid - before lines i) lines[i].amount) ∧ one.balance = one.amount - one.paid ∧
        0 ≤ one.balance ∧ one.state = stateOf one.balance one.due today := by
  induction lines with
  | nil => intro _ _ _ i hi; simp at hi
  | cons l lines ih =>
    intro paid nonneg pos i hi
    have first := pos l (List.mem_cons_self ..)
    cases i with
    | zero =>
      refine ⟨_, rfl, rfl, rfl, ?_, rfl, ?_, rfl⟩
      · simp [before, total]; omega
      · simp only; omega
    | succ i =>
      have hi : i < lines.length := by simpa using hi
      obtain ⟨one, at_, due, amount, part, rest⟩ :=
        ih (paid - min paid l.amount) (by omega) (fun x m => pos x (List.mem_cons_of_mem _ m)) i hi
      refine ⟨one, by simpa [cover] using at_, by simpa using due, by simpa using amount, ?_, rest⟩
      have low : 0 ≤ before lines i := by
        have : ∀ xs : List Line, (∀ x ∈ xs, 1 ≤ x.amount) → 0 ≤ total xs := by
          intro xs; induction xs with
          | nil => intro _; simp [total]
          | cons x xs ih =>
            intro p
            have a := p x (List.mem_cons_self ..)
            have b := ih fun y m => p y (List.mem_cons_of_mem _ m)
            simp only [total, List.map_cons, List.sum_cons] at b ⊢; omega
        exact this _ fun x m => pos x (List.mem_cons_of_mem _ (List.mem_of_mem_take m))
      have step : before (l :: lines) (i + 1) = l.amount + before lines i := by
        simp [before, total, List.take_succ_cons]
      have posAt := pos lines[i] (List.mem_cons_of_mem _ (List.getElem_mem hi))
      simp only [List.getElem_cons_succ]
      rw [part, step]
      omega

/-- Together the lines hold exactly the net payment: none of it is lost, and none is counted twice. -/
@[rule "B-BR-FIS-021"]
theorem lines_hold_the_whole_payment (today : Day) (lines : List Line) : ∀ (paid : Int), 0 ≤ paid →
    (∀ l ∈ lines, 1 ≤ l.amount) → paid ≤ total lines → ((cover paid false today lines).map (·.paid)).sum = paid := by
  induction lines with
  | nil => intro paid a _ b; simp [total] at b; simp [cover]; omega
  | cons l lines ih =>
    intro paid nonneg pos le
    have first := pos l (List.mem_cons_self ..)
    simp only [total, List.map_cons, List.sum_cons] at le
    have := ih (paid - min paid l.amount) (by omega) (fun x m => pos x (List.mem_cons_of_mem _ m))
      (by simp only [total]; have : 0 ≤ (lines.map (·.amount)).sum := by
            clear ih le
            induction lines with
            | nil => simp
            | cons x xs ih =>
              have a := pos x (by simp)
              have b := ih fun y m => pos y (by
                rcases List.mem_cons.1 m with e | m
                · simp [e]
                · simp [m])
              simp only [List.map_cons, List.sum_cons]; omega
          omega)
    simp only [cover, Bool.false_eq_true, ite_false, List.map_cons, List.sum_cons, this]
    omega

/-- When the source is returned or reversed every line is cancelled, with nothing paid and nothing due; its date and
its amount stay. -/
@[rule "B-BR-FIS-021"]
theorem correction_cancels_every_line (paid : Int) (today : Day) (lines : List Line) :
    cover paid true today lines = lines.map fun l => ⟨l.due, l.amount, 0, 0, .cancelled⟩ := by
  induction lines with
  | nil => rfl
  | cons l lines ih => simp [cover, ih]

/-- A covered line is paid. An open one is late before today, due today, or still to come. -/
@[rule "B-BR-FIS-021"]
theorem state_follows_the_local_day (balance : Int) (due today : Day) :
    (stateOf balance due today = .paid ↔ balance = 0) ∧
      (stateOf balance due today = .overdue ↔ balance ≠ 0 ∧ due.key < today.key) ∧
      (stateOf balance due today = .today ↔ balance ≠ 0 ∧ due.key = today.key) ∧
      (stateOf balance due today = .upcoming ↔ balance ≠ 0 ∧ today.key < due.key) := by
  unfold stateOf
  by_cases a : balance = 0
  · simp [a]
  · by_cases b : due.key < today.key
    · simp [a, b]; omega
    · by_cases c : due.key = today.key
      · simp [a, c]
      · simp [a, b, c]; omega

/-! ### Cases for the code -/

def dayJson (a : Day) : Json := toJson [a.y, a.m, a.d]
def lineJson (l : Line) : Json := Json.mkObj [("day", dayJson l.due), ("amount", l.amount)]
def linesJson (l : Option (List Line)) : Json := l.elim Json.null fun l => toJson (l.map lineJson)

def plan100 : List Line := [⟨⟨2026, 1, 31⟩, 30⟩, ⟨⟨2026, 2, 28⟩, 1⟩, ⟨⟨2026, 3, 1⟩, 69⟩]

/-- `n` lines of one centavo on days that follow each other. -/
def many (n : Nat) : List Line := (List.range n).map fun i => ⟨⟨2026, 1 + i / 28, 1 + i % 28⟩, 1⟩

def validateCases : List Json :=
  let day (y m d : Nat) (n : Int) : Line := ⟨⟨y, m, d⟩, n⟩
  let runs : List (Int × Option (List Line)) :=
    [ (100, none), (100, some []), (0, some []), (-1, some []), (1, some []), (maxValue, some []),
        (maxValue + 1, some []),
      (100, some plan100), (99, some plan100), (101, some plan100), (60, some (many 60)), (61, some (many 61)),
      (maxValue, some [day 2026 1 1 maxValue]), (5, some [day 2026 1 1 0, day 2026 1 2 5]),
          (5, some [day 2026 1 1 (-1), day 2026 1 2 6]),
      (5, some [day 2026 1 2 2, day 2026 1 1 3]), (5, some [day 2026 1 1 2, day 2026 1 1 3]),
          (5, some [day 2026 12 31 2, day 2027 1 1 3]) ] ++
    ([(1999, 12, 31), (2000, 1, 1), (2099, 12, 31), (2100, 1, 1), (2026, 2, 29), (2028, 2, 29), (2000, 2, 29),
        (2026, 4, 31), (2026, 4, 30),
      (2026, 0, 1), (2026, 13, 1), (2026, 1, 0), (2026, 1, 32), (2026, 12, 31)] : List (Nat × Nat × Nat)).map fun (y,
          m, d) =>
      ((7 : Int), some [day y m d 7])
  runs.map fun (face, lines) => vector (Json.mkObj [("face", face), ("lines", linesJson lines)]) (validate face lines)

def installmentJson (i : Installment) : Json :=
  Json.mkObj [("day", dayJson i.due), ("n", toJson [i.amount, i.paid, i.balance]), ("state", i.state.code)]

def allocateCases : List Json :=
  let one (face paid : Int) (corrected : Bool) (today : Day) (lines : Option (List Line)) : Json :=
    vector (Json.mkObj [("face", face), ("paid", paid), ("corrected", corrected), ("today", dayJson today),
        ("lines", linesJson lines)])
      (match allocate face paid corrected today lines with
        | none => Json.null
        | some out => toJson (out.map installmentJson))
  (([-1, 0, 1, 29, 30, 31, 32, 99, 100, 101] : List Int).flatMap fun paid =>
    [one 100 paid false ⟨2026, 2, 28⟩ (some plan100), one 100 paid true ⟨2026, 2, 28⟩ (some plan100)]) ++
  ([⟨2026, 1, 30⟩, ⟨2026, 1, 31⟩, ⟨2026, 2, 1⟩, ⟨2026, 3, 1⟩, ⟨2026, 3, 2⟩, ⟨2026, 2, 29⟩,
      ⟨1999, 12, 31⟩] : List Day).map
    (fun today => one 100 30 false today (some plan100)) ++
  [ one 100 5 false ⟨2026, 1, 1⟩ none, one 100 5 false ⟨2026, 1, 1⟩ (some []), one 0 0 false ⟨2026, 1, 1⟩ (some []),
    one 99 5 false ⟨2026, 1, 1⟩ (some plan100) ]

def vectors : List Vectors :=
  [ ⟨"fis1/schedule-plan", ["B-BR-FIS-020"], validateCases.toArray⟩,
    ⟨"fis1/schedule-cover", ["B-BR-FIS-021"], allocateCases.toArray⟩ ]

end Abastevo.Fis1Schedule

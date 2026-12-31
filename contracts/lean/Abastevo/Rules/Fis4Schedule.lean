import Abastevo.Kernel.Contract

/-!
The plan of an account: the monthly proposal, what each installment has
received and what may replace the plan. Dates are civil days, never instants.
-/

namespace Abastevo.Fis4Schedule

open Lean

structure Day where
  year : Nat
  month : Nat
  day : Nat
  deriving DecidableEq

def Day.before (a b : Day) : Prop :=
  a.year < b.year ∨ a.year = b.year ∧ (a.month < b.month ∨ a.month = b.month ∧ a.day < b.day)

instance (a b : Day) : Decidable (a.before b) := by unfold Day.before; infer_instance

def leap (year : Nat) : Bool := year % 4 == 0 && (year % 100 != 0 || year % 400 == 0)

def lastDay (year month : Nat) : Nat :=
  if month = 2 then (if leap year then 29 else 28) else if month = 4 ∨ month = 6 ∨ month = 9 ∨
      month = 11 then 30 else 31

def Day.valid (d : Day) : Bool :=
  2000 ≤ d.year && d.year ≤ 2099 && 1 ≤ d.month && d.month ≤ 12 && 1 ≤ d.day && d.day ≤ lastDay d.year d.month

theorem every_month_has_days (year month : Nat) : 28 ≤ lastDay year month := by
  unfold lastDay; split <;> (try split) <;> omega

/-! ## The monthly proposal -/

/-- The day of installment `i`, counted from zero. The anchor is always the day of the first date. -/
def dueDay (first : Day) (i : Nat) : Day :=
  let months := first.month - 1 + i
  let year := first.year + months / 12
  let month := months % 12 + 1
  ⟨year, month, min first.day (lastDay year month)⟩

/-- The first installments take one extra centavo each until none is left. -/
def share (face count i : Nat) : Nat := face / count + if i < face % count then 1 else 0

def limit : Nat := 1000000000000

def propose (face : Nat) (first : Day) (count : Nat) : Option (List (Day × Nat)) :=
  if 0 < face ∧ face ≤ limit ∧ first.valid = true ∧ 1 ≤ count ∧ count ≤ 60 ∧ count ≤ face ∧
      (dueDay first (count - 1)).year ≤ 2099 then
    some ((List.range count).map fun i => (dueDay first i, share face count i))
  else none

theorem extras_add_up (base extra n : Nat) :
    ((List.range n).map fun i => base + if i < extra then 1 else 0).sum = n * base + min n extra := by
  induction n with
  | zero => simp
  | succ n ih =>
    rw [List.range_succ, List.map_append, List.sum_append, ih, Nat.succ_mul]
    simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil]
    split <;> omega

@[rule "B-BR-FIS-WEB-011"]
theorem the_installments_add_up_to_the_face_amount {face count : Nat} {first : Day} {plan : List (Day × Nat)}
    (h : propose face first count = some plan) : (plan.map (·.2)).sum = face := by
  unfold propose at h
  split at h
  · next ok =>
    injection h with h; subst h
    have positive : 0 < count := by omega
    rw [List.map_map]
    show ((List.range count).map fun i => face / count + if i < face % count then 1 else 0).sum = face
    rw [extras_add_up, Nat.min_eq_right (Nat.le_of_lt (Nat.mod_lt _ positive))]
    exact Nat.div_add_mod face count
  · contradiction

@[rule "B-BR-FIS-WEB-011"]
theorem a_plan_has_one_to_sixty_positive_amounts {face count : Nat} {first : Day} {plan : List (Day × Nat)}
    (h : propose face first count = some plan) :
    plan.length = count ∧ 1 ≤ count ∧ count ≤ 60 ∧ ∀ row ∈ plan, 0 < row.2 := by
  unfold propose at h
  split at h
  · next ok =>
    injection h with h; subst h
    refine ⟨by simp, by omega, by omega, ?_⟩
    simp only [List.mem_map, List.mem_range]
    rintro row ⟨i, -, rfl⟩
    have : 0 < face / count := Nat.div_pos (by omega) (by omega)
    simp only [share]; omega
  · contradiction

@[rule "B-BR-FIS-WEB-011"]
theorem the_extra_centavo_goes_to_the_first_installments (face count : Nat) {i j : Nat} (h : i ≤ j) :
    share face count j ≤ share face count i ∧ share face count i ≤ share face count j + 1 := by
  unfold share; split <;> split <;> omega

/-- Every proposed date is a real day in 2000 to 2099. It has the day of the first date in each month that has that day,
and else the last day of its month: a short month never moves the next ones. -/
@[rule "B-BR-FIS-WEB-011"]
theorem every_date_is_real_and_keeps_the_day_of_the_first {face count : Nat} {first : Day} {plan : List (Day × Nat)}
    (h : propose face first count = some plan) : ∀ row ∈ plan, row.1.valid = true ∧
      (first.day ≤ lastDay row.1.year row.1.month → row.1.day = first.day) ∧
      (lastDay row.1.year row.1.month < first.day → row.1.day = lastDay row.1.year row.1.month) := by
  unfold propose at h
  split at h
  · next ok =>
    injection h with h; subst h
    simp only [List.mem_map, List.mem_range]
    rintro row ⟨i, small, rfl⟩
    obtain ⟨-, -, real, -, -, -, late⟩ := ok
    have days := every_month_has_days (dueDay first i).year (dueDay first i).month
    simp only [Day.valid, Bool.and_eq_true, decide_eq_true_eq] at real ⊢
    simp only [dueDay] at days late ⊢
    omega
  · contradiction

@[rule "B-BR-FIS-WEB-011"]
theorem the_dates_strictly_increase (first : Day) {i j : Nat} (h : i < j) :
    (dueDay first i).before (dueDay first j) := by
  simp only [Day.before, dueDay]
  omega

@[rule "B-BR-FIS-WEB-011"]
theorem the_example_of_the_rule : propose 10000 ⟨2027, 1, 31⟩ 3 =
    some [(⟨2027, 1, 31⟩, 3334), (⟨2027, 2, 28⟩, 3333), (⟨2027, 3, 31⟩, 3333)] := by decide

/-! ## What each installment has received -/

/-- The payments of the account fill the installments from the earliest one. -/
def fill : Nat → List Nat → List Nat
  | _, [] => []
  | paid, amount :: rest => min amount paid :: fill (paid - amount) rest

@[rule "B-BR-FIS-WEB-011"]
theorem no_payment_is_lost_or_counted_twice (paid : Nat) (amounts : List Nat) :
    (fill paid amounts).sum = min paid amounts.sum := by
  induction amounts generalizing paid with
  | nil => simp [fill]
  | cons amount rest ih => simp only [fill, List.sum_cons, ih]; omega

@[rule "B-BR-FIS-WEB-011"]
theorem a_later_installment_receives_only_when_the_earlier_is_full (paid amount : Nat) (rest : List Nat)
    (h : (fill (paid - amount) rest).sum ≠ 0) : (fill paid (amount :: rest)).head? = some amount := by
  rw [no_payment_is_lost_or_counted_twice] at h
  simp only [fill, List.head?_cons, Option.some.injEq]
  omega

inductive State | paid | overdue | today | upcoming
  deriving DecidableEq

def State.name : State → String
  | .paid => "PAID" | .overdue => "OVERDUE" | .today => "TODAY" | .upcoming => "UPCOMING"

/-- `today` is the calendar day of the organization, which the server sends. -/
def stateOf (today due : Day) (balance : Nat) : State :=
  if balance = 0 then .paid else if due.before today then .overdue else if due = today then .today else .upcoming

def terms (today : Day) (paid : Nat) (plan : List (Day × Nat)) : List (Nat × Nat × State) :=
  (plan.zip (fill paid (plan.map (·.2)))).map fun ((due, amount), got) =>
    (got, amount - got, stateOf today due (amount - got))

/-! ## A new plan -/

def increasing : List Day → Bool
  | a :: b :: rest => decide (a.before b) && increasing (b :: rest)
  | _ => true

/-- A new plan covers the whole amount due and differs from the one in force. -/
def replace (due : Nat) (current next : List (Day × Nat)) : Bool :=
  1 ≤ next.length && next.length ≤ 60 && next.all (fun row => row.1.valid && 0 < row.2) &&
    increasing (next.map (·.1)) && (next.map (·.2)).sum == due && next != current

theorem increasing_pairs {days : List Day} (h : increasing days = true) (i : Nat) (hi : i + 1 < days.length) :
    days[i].before days[i + 1] := by
  induction days generalizing i with
  | nil => simp at hi
  | cons a rest ih =>
    cases rest with
    | nil => simp at hi
    | cons b rest =>
      simp only [increasing, Bool.and_eq_true, decide_eq_true_eq] at h
      cases i with
      | zero => exact h.1
      | succ i => exact ih h.2 i (by simpa using hi)

@[rule "B-BR-FIS-WEB-011"]
theorem an_edited_plan_keeps_every_limit {due : Nat} {current next : List (Day × Nat)}
    (h : replace due current next = true) :
    1 ≤ next.length ∧ next.length ≤ 60 ∧ (next.map (·.2)).sum = due ∧
      (∀ row ∈ next, row.1.valid = true ∧ 0 < row.2) ∧
      ∀ i (hi : i + 1 < (next.map Prod.fst).length), (next.map Prod.fst)[i].before (next.map Prod.fst)[i + 1] := by
  simp only [replace, Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq, bne_iff_ne, List.all_eq_true] at h
  obtain ⟨⟨⟨⟨⟨some', few⟩, rows⟩, order⟩, sum⟩, -⟩ := h
  exact ⟨some', few, sum, rows, fun i hi => increasing_pairs order i hi⟩

/-! ## Cases -/

def pad (width n : Nat) : String :=
  let digits := toString n
  String.ofList (List.replicate (width - digits.length) '0') ++ digits

def Day.text (d : Day) : String := pad 4 d.year ++ "-" ++ pad 2 d.month ++ "-" ++ pad 2 d.day

def planJson (plan : List (Day × Nat)) : Json :=
  Json.arr (plan.map fun (d, a) => Json.arr #[toJson d.text, toJson a]).toArray

def proposalCases : Array Json := Id.run do
  let days : List Day := [⟨2027, 1, 31⟩, ⟨2027, 1, 30⟩, ⟨2028, 1, 31⟩, ⟨2027, 11, 15⟩, ⟨2027, 12, 1⟩, ⟨2000, 1, 1⟩,
    ⟨2099, 1, 31⟩, ⟨2099, 12, 31⟩, ⟨1999, 12, 31⟩, ⟨2100, 1, 1⟩, ⟨2027, 2, 29⟩, ⟨2028, 2, 29⟩, ⟨2000, 2, 29⟩,
        ⟨2027, 4, 31⟩]
  let faces : List (Nat × Nat) := [(10000, 3), (5, 3), (1, 1), (1, 2), (0, 1), (12, 12), (100, 13), (59, 60), (60, 60),
    (limit, 7), (limit + 1, 7), (1000, 61), (1000, 0)]
  let mut out := #[]
  for day in days do
    for (face, count) in faces do
      let answer := match propose face day count with
        | none => Json.str "invalid"
        | some plan => planJson plan
      out := out.push <| vector (Json.mkObj [("face", face), ("first", day.text), ("count", count)]) answer
  return out

def plans : List (List (Day × Nat)) := [
  [(⟨2027, 1, 31⟩, 3334), (⟨2027, 2, 28⟩, 3333), (⟨2027, 3, 31⟩, 3333)],
  [(⟨2027, 2, 27⟩, 1), (⟨2027, 2, 28⟩, 9998), (⟨2027, 3, 1⟩, 1)],
  [(⟨2027, 2, 28⟩, 10000)], [(⟨2026, 12, 31⟩, 5000), (⟨2028, 1, 1⟩, 5000)]]

def termCases : Array Json := Id.run do
  let mut out := #[]
  for plan in plans do
    for today in [Day.mk 2027 2 28, ⟨2027, 3, 1⟩, ⟨2027, 1, 31⟩] do
      for paid in ([0, 1, 3333, 3334, 3335, 6667, 9999, 10000] : List Nat) do
        let answer := Json.arr ((terms today paid plan).map fun (got, left, state) =>
          Json.arr #[toJson got, toJson left, toJson state.name]).toArray
        out := out.push <| vector (Json.mkObj [("today", today.text), ("paid", paid), ("plan", planJson plan)]) answer
  return out

def replacementCases : Array Json := Id.run do
  let more : List (List (Day × Nat)) := [[], [(⟨2027, 2, 28⟩, 9999)], [(⟨2027, 2, 28⟩, 10001)],
    [(⟨2027, 2, 28⟩, 5000), (⟨2027, 2, 28⟩, 5000)], [(⟨2027, 3, 1⟩, 5000), (⟨2027, 2, 28⟩, 5000)],
    [(⟨2027, 2, 29⟩, 10000)], [(⟨1999, 12, 31⟩, 10000)], [(⟨2099, 12, 31⟩, 10000)], [(⟨2100, 1, 1⟩, 10000)],
    [(⟨2027, 2, 28⟩, 0), (⟨2027, 3, 1⟩, 10000)],
    (List.range 60).map fun i => (dueDay ⟨2027, 1, 31⟩ i, if i = 0 then 9941 else 1),
    (List.range 61).map fun i => (dueDay ⟨2027, 1, 31⟩ i, if i = 0 then 9940 else 1)]
  let mut out := #[]
  for current in [[]] ++ plans do
    for next in plans ++ more do
      out := out.push <| vector (Json.mkObj [("due", (10000 : Nat)), ("current", planJson current),
        ("next", planJson next)]) (replace 10000 current next)
  return out

def vectors : List Vectors := [
  ⟨"fis4/monthly-proposal", ["B-BR-FIS-WEB-011"], proposalCases⟩,
  ⟨"fis4/plan-payments", ["B-BR-FIS-WEB-011"], termCases⟩,
  ⟨"fis4/plan-replacement", ["B-BR-FIS-WEB-011"], replacementCases⟩]

end Abastevo.Fis4Schedule

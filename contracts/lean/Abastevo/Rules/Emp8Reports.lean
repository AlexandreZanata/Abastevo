import Abastevo.Kernel.Contract

/-! When a scheduled report is due and what it covers (`docs/enterprise/contract.md`, B-BR-EMP-857). Days are numbers
and day 1 is 2000-01-01, a Saturday. An instant is a minute in the time zone of the company. The calendar goes up to
2099. -/

namespace Abastevo.Emp8Reports

open Lean

inductive Cadence | weekly | monthly
  deriving DecidableEq, Repr

def Cadence.code : Cadence → String | weekly => "WEEKLY" | monthly => "MONTHLY"

/-! ### The calendar -/

/-- Day 3 is 2000-01-03, a Monday. -/
def isMonday (day : Nat) : Prop := day % 7 = 3
instance (day : Nat) : Decidable (isMonday day) := inferInstanceAs (Decidable (_ = _))

/-- Month 0 is January 2000. -/
def monthDays (m : Nat) : Nat := match m % 12 with
  | 1 => if m / 12 % 4 = 0 then 29 else 28
  | 3 | 5 | 8 | 10 => 30
  | _ => 31

def monthStart : Nat → Nat
  | 0 => 1
  | m + 1 => monthStart m + monthDays m

def isFirstOfMonth (day : Nat) : Prop := ∃ m, monthStart m = day

def monthFrom : Nat → Nat → Nat → Nat
  | 0, m, _ => m
  | fuel + 1, m, day => if monthStart (m + 1) ≤ day then monthFrom fuel (m + 1) day else m

def monthOf (day : Nat) : Nat := monthFrom day 0 day

theorem a_month_has_days (m : Nat) : 28 ≤ monthDays m := by
  unfold monthDays
  repeat' split
  all_goals omega

theorem months_go_on (m : Nat) : monthStart m + 28 ≤ monthStart (m + 1) := by
  have := a_month_has_days m
  simp only [monthStart]
  omega

theorem months_in_order {a b : Nat} (h : a ≤ b) : monthStart a ≤ monthStart b := by
  induction h with
  | refl => exact Nat.le_refl _
  | @step k _ ih => exact Nat.le_trans ih (by have := months_go_on k; show monthStart k ≤ monthStart (k + 1); omega)

theorem month_found (fuel m day : Nat) (from_ : monthStart m ≤ day) (enough : day < monthStart m + 28 * fuel + 28) :
    monthStart (monthFrom fuel m day) ≤ day ∧ day < monthStart (monthFrom fuel m day + 1) := by
  induction fuel generalizing m with
  | zero => have := months_go_on m; simp only [monthFrom]; omega
  | succ fuel ih =>
    unfold monthFrom
    split
    · rename_i later
      have := months_go_on m
      exact ih (m + 1) later (by omega)
    · omega

theorem the_month_of_a_day (day : Nat) (h : 1 ≤ day) :
    monthStart (monthOf day) ≤ day ∧ day < monthStart (monthOf day + 1) :=
  month_found day 0 day (by simpa [monthStart] using h) (by simp only [monthStart]; omega)

/-! ### `NextReportDue` and `ReportPeriod` -/

/-- The days a report is due. -/
def IsDueDay : Cadence → Nat → Prop
  | .weekly, day => isMonday day
  | .monthly, day => isFirstOfMonth day

/-- The Monday or the first of the month that began the period of this day. -/
def began : Cadence → Nat → Nat
  | .weekly, day => day - (day + 4) % 7
  | .monthly, day => monthStart (monthOf day)

def following : Cadence → Nat → Nat
  | .weekly, day => began .weekly day + 7
  | .monthly, day => monthStart (monthOf day + 1)

def previous : Cadence → Nat → Nat
  | .weekly, day => began .weekly day - 7
  | .monthly, day => monthStart (monthOf day - 1)

/-- 06:00 of a day. -/
def six (day : Nat) : Nat := day * 1440 + 360

/-- The next instant that a report is due, in minutes. -/
def next (c : Cadence) (now : Nat) : Nat :=
  if now < six (began c (now / 1440)) then six (began c (now / 1440)) else six (following c (now / 1440))

/-- The first and the last day that a period summary covers. -/
def period (c : Cadence) (now : Nat) : Nat × Nat := (previous c (now / 1440), began c (now / 1440) - 1)

theorem began_is_the_last_start (c : Cadence) (day : Nat) (h : 3 ≤ day) :
    IsDueDay c (began c day) ∧ began c day ≤ day ∧ IsDueDay c (following c day) ∧ day < following c day ∧
      ∀ x, IsDueDay c x → x ≤ began c day ∨ following c day ≤ x := by
  cases c with
  | weekly => simp only [IsDueDay, isMonday, began, following]; exact ⟨by omega, by omega, by omega, by omega,
      fun x hx => by omega⟩
  | monthly =>
    obtain ⟨a, b⟩ := the_month_of_a_day day (by omega)
    refine ⟨⟨_, rfl⟩, a, ⟨_, rfl⟩, b, ?_⟩
    rintro x ⟨m, rfl⟩
    by_cases k : m ≤ monthOf day
    · exact .inl (months_in_order k)
    · exact .inr (months_in_order (by omega))

/-- A schedule is due at 06:00 of a Monday or of a day 1, and of all such instants after now it is the first: nothing
that was missed is caught up, and none is passed over. -/
@[rule "B-BR-EMP-857"]
theorem a_report_is_due_at_the_first_six_o_clock (c : Cadence) (now : Nat) (h : 3 ≤ now / 1440) :
    now < next c now ∧ (∃ day, IsDueDay c day ∧ next c now = six day) ∧
      ∀ day, IsDueDay c day → now < six day → next c now ≤ six day := by
  obtain ⟨start, at_, after, later, none_⟩ := began_is_the_last_start c (now / 1440) h
  unfold next
  split
  · rename_i early
    refine ⟨early, ⟨_, start, rfl⟩, fun day due ahead => ?_⟩
    rcases none_ day due with x | x <;> simp only [six] at * <;> omega
  · rename_i late
    refine ⟨by simp only [six]; omega, ⟨_, after, rfl⟩, fun day due ahead => ?_⟩
    rcases none_ day due with x | x <;> simp only [six] at * <;> omega

/-- The summary covers one whole week, from Monday to Sunday, or one whole calendar month: the last one that is
complete. It ended before today, and the next one has not. -/
@[rule "B-BR-EMP-857"]
theorem a_summary_covers_the_last_complete_period (c : Cadence) (now : Nat) (h : 32 ≤ now / 1440) :
    IsDueDay c (period c now).1 ∧ IsDueDay c ((period c now).2 + 1) ∧ (period c now).1 ≤ (period c now).2 ∧
      (period c now).2 < now / 1440 ∧ now / 1440 ≤ following c (now / 1440) - 1 ∧
      ∀ x, IsDueDay c x → x ≤ (period c now).1 ∨ (period c now).2 < x := by
  simp only [period]
  generalize now / 1440 = day at h
  obtain ⟨start, at_, _, later, _⟩ := began_is_the_last_start c day (by omega)
  cases c with
  | weekly =>
    simp only [IsDueDay, isMonday, began, previous, following] at *
    exact ⟨by omega, by omega, by omega, by omega, by omega, fun x hx => by omega⟩
  | monthly =>
    have first : 1 ≤ monthOf day := by
      obtain ⟨_, b⟩ := the_month_of_a_day day (by omega)
      refine Nat.pos_of_ne_zero fun z => ?_
      have : monthStart 1 = 32 := by decide
      rw [z, Nat.zero_add, this] at b
      omega
    obtain ⟨n, e⟩ : ∃ n, monthOf day = n + 1 := ⟨monthOf day - 1, by omega⟩
    simp only [IsDueDay, began, previous, following, e, Nat.add_sub_cancel] at *
    have step := months_go_on n
    refine ⟨⟨n, rfl⟩, ⟨n + 1, by omega⟩, by omega, by omega, by omega, ?_⟩
    rintro x ⟨m, rfl⟩
    by_cases k : m ≤ n
    · exact .inl (months_in_order k)
    · have := months_in_order (show n + 1 ≤ m by omega); exact .inr (by omega)

/-- Two runs that follow each other cover periods without a gap and without a day in both. -/
@[rule "B-BR-EMP-857"]
theorem the_next_summary_starts_where_this_one_ended (c : Cadence) (now : Nat) (h : 32 ≤ now / 1440)
    (due : IsDueDay c (now / 1440))
    (later : 360 ≤ now % 1440) : (period c (next c now)).1 = (period c now).2 + 1 := by
  have today : began c (now / 1440) = now / 1440 := by
    obtain ⟨_, a, _, b, none_⟩ := began_is_the_last_start c (now / 1440) (by omega)
    rcases none_ _ due with x | x <;> omega
  have then_ : next c now = six (following c (now / 1440)) := by
    unfold next
    have : ¬ now < six (now / 1440) := by simp only [six]; omega
    rw [today, ite_eq_right this]
  have day : next c now / 1440 = following c (now / 1440) := by rw [then_]; simp only [six]; omega
  simp only [period, day]
  generalize now / 1440 = d at *
  cases c with
  | weekly => simp only [began, following, previous] at *; omega
  | monthly =>
    have month : ∀ m, monthOf (monthStart m) = m := by
      intro m
      have one : 1 ≤ monthStart m := by have := months_in_order (Nat.zero_le m); simpa [monthStart] using this
      obtain ⟨a, b⟩ := the_month_of_a_day _ one
      by_cases x : monthOf (monthStart m) < m
      · have := months_in_order (show monthOf (monthStart m) + 1 ≤ m by omega); omega
      · by_cases y : m < monthOf (monthStart m)
        · have := months_in_order (show m + 1 ≤ monthOf (monthStart m) by omega)
          have := months_go_on m
          omega
        · omega
    simp only [following, previous, began, month, Nat.add_sub_cancel] at *
    omega

/-! ### Cases for the code -/

/-- The zones of Brazil, in hours behind UTC. The test gives the instant to the code in UTC. -/
def zones : List (String × Nat) := [("America/Sao_Paulo", 3), ("America/Manaus", 4), ("America/Rio_Branco", 5),
    ("America/Noronha", 2)]

/-- Days around the turn of a week, of months of every length, of a leap February and of a year. -/
def days : List Nat :=
  let around (m : Nat) : List Nat := [monthStart m - 1, monthStart m, monthStart m + 1]
  around 312 ++ around 313 ++ around 314 ++ around 315 ++ around 324 ++ around 338 ++ around 339 ++ around 1199 ++
      (List.range 8).map (9860 + ·)

def instants : List Nat :=
  days.flatMap fun d => [d * 1440, d * 1440 + 359, d * 1440 + 360, d * 1440 + 361, d * 1440 + 1439]

def dueCases (c : Cadence) : List Json :=
  let zoned : List (Nat × String × Nat) :=
    instants.zip ((List.range instants.length).map fun (i : Nat) => zones[i % 4]?.getD ("UTC", 0))
  zoned.map fun ((now, zone, behind) : Nat × String × Nat) =>
    vector (Json.mkObj [("cadence", c.code), ("zone", zone), ("behind", behind), ("minute", now)])
      (Json.mkObj [("day", (next c now / 1440 : Nat)), ("minute", (next c now % 1440 : Nat)),
          ("first", (period c now).1), ("last", (period c now).2)])

def vectors : List Vectors := [⟨"emp8/report-due", ["B-BR-EMP-857"], (dueCases .weekly ++ dueCases .monthly).toArray⟩]

end Abastevo.Emp8Reports

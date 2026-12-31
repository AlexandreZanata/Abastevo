import Abastevo.Rules.Emp2Fleet

/-! EMP-APPR-006: the months of a company, how they are closed and reopened, and what a record sees of them
(`docs/enterprise/contract.md`, `internal/modules/review/domain/period`). -/

namespace Abastevo.Emp2Period

open Lean (Json toJson)

/-! ### Months (B-BR-EMP-211) -/

structure Month where
  year : Nat
  month : Nat
  deriving Repr, DecidableEq

def digit (c : Char) : Option Nat := if 48 ≤ c.toNat ∧ c.toNat ≤ 57 then some (c.toNat - 48) else none

theorem one_character_for_a_digit {a b : Char} {n : Nat} (ha : digit a = some n) (hb : digit b = some n) : a = b := by
  simp only [digit, Option.ite_none_right_eq_some, Option.some.injEq] at ha hb
  have same : a.toNat = b.toNat := by omega
  exact Char.ext (UInt32.toNat_inj.mp same)

theorem digit_le {c : Char} {n : Nat} (h : digit c = some n) : n ≤ 9 := by
  simp only [digit, Option.ite_none_right_eq_some, Option.some.injEq] at h; omega

/-- `ParseMonth`: `YYYY-MM` and nothing else. -/
def parse : List Char → Option Month
  | [a, b, c, d, '-', e, f] => do
    let year := (← digit a) * 1000 + (← digit b) * 100 + (← digit c) * 10 + (← digit d)
    let month := (← digit e) * 10 + (← digit f)
    if 1 ≤ year ∧ 1 ≤ month ∧ month ≤ 12 then some ⟨year, month⟩ else none
  | _ => none

theorem parsed {text : List Char} {m : Month} (h : parse text = some m) :
    ∃ a b c d e f, text = [a, b, c, d, '-', e, f] ∧ ∃ i j k l p q, digit a = some i ∧ digit b = some j ∧
      digit c = some k ∧ digit d = some l ∧ digit e = some p ∧ digit f = some q ∧
      m = ⟨i * 1000 + j * 100 + k * 10 + l, p * 10 + q⟩ ∧ 1 ≤ m.year ∧ 1 ≤ m.month ∧ m.month ≤ 12 := by
  unfold parse at h
  split at h
  · rename_i a b c d e f
    refine ⟨a, b, c, d, e, f, rfl, ?_⟩
    simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.ite_none_right_eq_some, Option.some.injEq] at h
    obtain ⟨i, hi, j, hj, k, hk, l, hl, p, hp, q, hq, ok, rfl⟩ := h
    exact ⟨i, j, k, l, p, q, hi, hj, hk, hl, hp, hq, rfl, ok⟩
  · cases h

/-- A month has one way to be written, so one month is never locked under one name and open under another. -/
@[rule "B-BR-EMP-211"]
theorem a_month_has_one_name (one other : List Char) (m : Month) (h1 : parse one = some m) (h2 : parse other = some m) :
    one = other := by
  obtain ⟨a, b, c, d, e, f, rfl, i, j, k, l, p, q, ha, hb, hc, hd, he, hf, rfl, _⟩ := parsed h1
  obtain ⟨a', b', c', d', e', f', rfl, i', j', k', l', p', q', ha', hb', hc', hd', he', hf', same, _⟩ := parsed h2
  have := digit_le ha; have := digit_le hb; have := digit_le hc; have := digit_le hd
  have := digit_le he; have := digit_le hf; have := digit_le ha'; have := digit_le hb'
  have := digit_le hc'; have := digit_le hd'; have := digit_le he'; have := digit_le hf'
  simp only [Month.mk.injEq] at same
  have equal : i = i' ∧ j = j' ∧ k = k' ∧ l = l' ∧ p = p' ∧ q = q' := by omega
  obtain ⟨rfl, rfl, rfl, rfl, rfl, rfl⟩ := equal
  rw [one_character_for_a_digit ha ha', one_character_for_a_digit hb hb', one_character_for_a_digit hc hc',
    one_character_for_a_digit hd hd', one_character_for_a_digit he he', one_character_for_a_digit hf hf']

structure Day where
  year : Nat
  month : Nat
  day : Nat
  deriving Repr, DecidableEq

def Day.valid (d : Day) : Prop := 1 ≤ d.month ∧ d.month ≤ 12 ∧ 1 ≤ d.day ∧ d.day ≤ 31

/-- The order of the calendar, which is also the order of the written days. -/
def Day.number (d : Day) : Nat := (d.year * 12 + d.month) * 32 + d.day

def Month.first (m : Month) : Day := ⟨m.year, m.month, 1⟩
def Month.after (m : Month) : Day := if m.month = 12 then ⟨m.year + 1, 1, 1⟩ else ⟨m.year, m.month + 1, 1⟩
def Month.holds (m : Month) (d : Day) : Bool := m.year == d.year && m.month == d.month

/-- The month covers the days from its first one up to, and without, the first day of the next month. -/
@[rule "B-BR-EMP-211"]
theorem a_month_covers_its_half_open_range (m : Month) (real : 1 ≤ m.month ∧ m.month ≤ 12) (d : Day) (day : d.valid) :
    m.holds d = true ↔ m.first.number ≤ d.number ∧ d.number < m.after.number := by
  obtain ⟨y, k⟩ := m
  obtain ⟨y', k', n⟩ := d
  simp only [Day.valid] at day
  simp only [Month.holds, Bool.and_eq_true, beq_iff_eq, Month.first, Month.after, Day.number] at real ⊢
  split <;> simp only [] <;> omega

/-- Two months never share a day. -/
@[rule "B-BR-EMP-211"]
theorem a_day_is_in_one_month (m n : Month) (d : Day) (h : m.holds d = true) (k : n.holds d = true) : m = n := by
  cases m; cases n
  simp only [Month.holds, Bool.and_eq_true, beq_iff_eq] at h k
  simp [h.1, h.2, k.1, k.2]

/-! ### Closing and reopening (B-BR-EMP-212) -/

inductive State | opened | locked | reopened
  deriving Repr, DecidableEq

inductive Kind | lock | reopen | relock
  deriving Repr, DecidableEq

inductive Action | close | reopen | unknown
  deriving Repr, DecidableEq

inductive Refusal | invalid | conflict | transition | reasonRequired | reasonInvalid
  deriving Repr, DecidableEq

structure Head where
  state : State
  revision : Nat
  deriving Repr, DecidableEq

def initial : Head := ⟨.opened, 1⟩

def Head.valid (h : Head) : Bool :=
  match h.state with
  | .opened => h.revision == 1
  | .locked => decide (2 ≤ h.revision) && h.revision % 2 == 0
  | .reopened => decide (3 ≤ h.revision) && h.revision % 2 == 1

structure Command where
  action : Action
  expected : Int
  reason : List Char

structure Transition where
  kind : Kind
  source : State
  target : State
  revision : Nat
  /-- The permission that allowed it: to reopen, and not only to close. -/
  reopener : Bool
  reason : List Char
  deriving DecidableEq

def Transition.after (t : Transition) : Head := ⟨t.target, t.revision⟩

/-- `CheckReason`. -/
def checkReason (text : List Char) : Option Refusal :=
  if text.all Emp2Fleet.isBlank then some .reasonRequired
  else if 280 < text.length || text.any Emp2Fleet.isControl then some .reasonInvalid
  else none

/-- `Decide`. -/
def decide_ (h : Head) (c : Command) : Except Refusal Transition :=
  if !h.valid || c.expected < 1 || c.action == .unknown || (c.action == .close && c.reason ≠ []) then .error .invalid
  else if c.expected ≠ h.revision then .error .conflict
  else match c.action, h.state with
    | .close, .opened => .ok ⟨.lock, .opened, .locked, h.revision + 1, false, []⟩
    | .close, .reopened => .ok ⟨.relock, .reopened, .locked, h.revision + 1, false, []⟩
    | .reopen, .locked =>
      match checkReason c.reason with
      | some refusal => .error refusal
      | none => .ok ⟨.reopen, .locked, .reopened, h.revision + 1, true, c.reason⟩
    | _, _ => .error .transition

/-- What the store keeps: the transitions of a month, oldest first. A refused command leaves it as it was. -/
def head (history : List Transition) : Head := (history.getLast?.map (·.after)).getD initial

def write (history : List Transition) (c : Command) : List Transition :=
  match decide_ (head history) c with
  | .ok t => history ++ [t]
  | .error _ => history

def run (history : List Transition) (commands : List Command) : List Transition := commands.foldl write history

theorem accepted {h : Head} {c : Command} {t : Transition} (ok : decide_ h c = .ok t) :
    h.valid = true ∧ c.expected = h.revision ∧ t.source = h.state ∧ t.revision = h.revision + 1 ∧
      t.after.valid = true ∧ t.target ≠ .opened ∧ (t.reopener = true ↔ h.state = .locked) ∧
      (h.state = .locked → c.action = .reopen ∧ t.reason = c.reason ∧ checkReason c.reason = none) ∧
      (h.state ≠ .locked → c.action = .close) := by
  obtain ⟨state, revision⟩ := h
  obtain ⟨action, expected, reason⟩ := c
  unfold decide_ at ok
  split at ok
  · cases ok
  · rename_i good
    simp only [Bool.or_eq_true, not_or, Bool.not_eq_true, Bool.not_eq_false', decide_eq_false_iff_not] at good
    split at ok
    · cases ok
    · rename_i seen
      have valid := good.1.1.1
      cases action <;> cases state <;> simp only [reduceCtorEq] at ok
      · cases ok
        simp only [Head.valid, beq_iff_eq] at valid
        subst valid
        simpa [Transition.after, Head.valid] using seen
      · cases ok
        simp only [Head.valid, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at valid
        refine ⟨by simp [Head.valid, valid], by simpa using seen, rfl, rfl, ?_, by simp, by simp, by simp, by simp⟩
        simp [Transition.after, Head.valid]; omega
      · split at ok
        · cases ok
        · rename_i fine
          cases ok
          simp only [Head.valid, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at valid
          refine ⟨by simp [Head.valid, valid], by simpa using seen, rfl, rfl, ?_, by simp, by simp, by simp [fine],
            by simp⟩
          simp [Transition.after, Head.valid]; omega

theorem head_append (history : List Transition) (t : Transition) : head (history ++ [t]) = t.after := by
  simp [head]

/-- Nothing that was recorded about a month goes away: neither a lock by its reopening, nor that by the next lock. -/
@[rule "B-BR-EMP-212"]
theorem every_command_keeps_the_whole_history (history : List Transition) (commands : List Command) :
    history <+: run history commands := by
  induction commands generalizing history with
  | nil => exact List.prefix_rfl
  | cons c rest ih =>
    refine List.IsPrefix.trans ?_ (ih (write history c))
    unfold write
    split
    · exact List.prefix_append _ _
    · exact List.prefix_rfl

/-- The revision counts what was recorded: one transition for each accepted command and none for a refused one. -/
@[rule "B-BR-EMP-212"]
theorem the_revision_counts_the_transitions (commands : List Command) :
    (head (run [] commands)).revision = (run [] commands).length + 1 := by
  suffices ∀ history : List Transition, (head history).revision = history.length + 1 →
      (head (run history commands)).revision = (run history commands).length + 1 from this [] rfl
  induction commands with
  | nil => exact fun _ h => h
  | cons c rest ih =>
    intro history counted
    refine ih (write history c) ?_
    unfold write
    split
    · rename_i t ok
      rw [head_append, List.length_append, List.length_singleton, ← counted]
      exact (accepted ok).2.2.2.1
    · exact counted

/-- Two people who saw the same revision never both change the month: the second one gets a conflict. -/
@[rule "B-BR-EMP-212"]
theorem only_one_of_two_commands_for_a_revision_is_accepted (history : List Transition) (first second : Command)
    (t : Transition) (seen : second.expected = first.expected) (ok : decide_ (head history) first = .ok t) :
    write (write history first) second = write history first := by
  have after : head (write history first) = t.after := by
    have done : write history first = history ++ [t] := by simp only [write, ok]
    rw [done, head_append]
  have refused : ∀ u, decide_ (head (write history first)) second ≠ .ok u := by
    intro u again
    rw [after] at again
    have a := (accepted ok)
    have b := (accepted again).2.1
    simp only [Transition.after] at b
    omega
  unfold write at refused ⊢
  split
  · rename_i u again; exact absurd again (refused u)
  · rfl

/-- A locked month opens again only by the right to reopen, with a reason that says something and is kept as written. -/
@[rule "B-BR-EMP-212"]
theorem a_locked_month_opens_only_with_the_right_and_a_reason (h : Head) (c : Command) (t : Transition)
    (locked : h.state = .locked) (ok : decide_ h c = .ok t) :
    t.reopener = true ∧ t.reason = c.reason ∧ c.reason.length ≤ 280 ∧
      ∃ letter ∈ c.reason, Emp2Fleet.isBlank letter = false := by
  obtain ⟨_, _, _, _, _, _, right, reason, _⟩ := accepted ok
  obtain ⟨_, kept, fine⟩ := reason locked
  refine ⟨right.mpr locked, kept, ?_⟩
  unfold checkReason at fine
  split at fine
  · cases fine
  · rename_i says
    split at fine
    · cases fine
    · rename_i short
      simp only [Bool.or_eq_true, decide_eq_true_eq, not_or, Nat.not_lt] at short
      refine ⟨short.1, ?_⟩
      simpa using says

/-- Lock and reopening alternate: no month is locked twice, and none goes back to the state without history. -/
@[rule "B-BR-EMP-212"]
theorem lock_and_reopening_alternate (h : Head) (c : Command) (t : Transition) (ok : decide_ h c = .ok t) :
    t.target ≠ .opened ∧ (t.target = .locked ↔ h.state ≠ .locked) := by
  obtain ⟨_, _, _, _, valid, never, right, _, _⟩ := accepted ok
  refine ⟨never, ?_⟩
  unfold decide_ at ok
  split at ok
  · cases ok
  · split at ok
    · cases ok
    · split at ok
      · cases ok; simp_all
      · cases ok; simp_all
      · split at ok
        · cases ok
        · cases ok; simp_all
      · cases ok

/-! ### Cases -/

def State.code : State → String | .opened => "OPEN" | .locked => "LOCKED" | .reopened => "REOPENED"
def Kind.code : Kind → String | .lock => "LOCK" | .reopen => "REOPEN" | .relock => "RELOCK"
def Action.code : Action → String | .close => "CLOSE" | .reopen => "REOPEN" | .unknown => "LOCK"
def Refusal.code : Refusal → String
  | .invalid => "INVALID" | .conflict => "CONFLICT" | .transition => "TRANSITION"
  | .reasonRequired => "REASON_REQUIRED" | .reasonInvalid => "REASON_INVALID"

def answer (h : Head) (c : Command) : Json :=
  match decide_ h c with
  | .error e => Json.mkObj [("error", e.code)]
  | .ok t => Json.mkObj [("error", ""), ("kind", t.kind.code), ("from", t.source.code), ("to", t.target.code),
      ("revision", t.revision), ("authority", if t.reopener then "fin.period.reopen" else "fin.period.close"),
      ("reason", String.ofList t.reason)]

def commandCases : Array Json := Id.run do
  let mut out := #[]
  let one (h : Head) (action : Action) (expected : Int) (reason : String) :=
    vector (Json.mkObj [("state", h.state.code), ("revision", h.revision), ("action", action.code),
      ("expected", toJson expected), ("reason", reason)]) (answer h ⟨action, expected, reason.toList⟩)
  for state in [State.opened, .locked, .reopened] do
    for revision in List.range 6 do
      for action in [Action.close, .reopen, .unknown] do
        for shift in [(-1 : Int), 0, 1] do
          for reason in ["", "Late invoice"] do
            out := out.push (one ⟨state, revision⟩ action (revision + shift) reason)
  let long (n : Nat) (c : Char) := String.ofList (List.replicate n c)
  for reason in [" ", " Late ", "\t", "\n\t ", "Late\n", "a\u0000b", "a\u0085b", "\u00a0", "é", long 280 'a',
      long 281 'a', long 280 'é', long 281 'é', long 280 '😀', long 281 '😀', long 281 ' ', long 280 ' ' ++ "a"] do
    out := out.push (one ⟨.locked, 2⟩ .reopen 2 reason)
  return out

def monthCases : Array Json :=
  let days : List (String × Day) := [("2025-12-31", ⟨2025, 12, 31⟩), ("2026-01-01", ⟨2026, 1, 1⟩),
    ("2026-01-31", ⟨2026, 1, 31⟩), ("2026-02-01", ⟨2026, 2, 1⟩), ("2026-02-28", ⟨2026, 2, 28⟩),
    ("2026-11-30", ⟨2026, 11, 30⟩), ("2026-12-01", ⟨2026, 12, 1⟩), ("2026-12-31", ⟨2026, 12, 31⟩),
    ("2027-01-01", ⟨2027, 1, 1⟩),
    ("0001-01-01", ⟨1, 1, 1⟩), ("9999-12-31", ⟨9999, 12, 31⟩)]
  (["2026-01", "2026-02", "2026-11", "2026-12", "0001-01", "9999-12", "0000-12", "0000-01", "2026-00", "2026-13",
    "2026-1", "26-01", "2026-01-01", "2026/01", "2026-0a", "202b-01", " 2026-01", "2026-01 ",
    "+026-01", "", "２026-01"].map
    fun (text : String) =>
      let m := parse text.toList
      vector (Json.mkObj [("month", text), ("days", Json.arr (days.map fun d => Json.str d.1).toArray)])
        (Json.mkObj [("month", m.isSome),
          ("holds", Json.arr (days.map fun d => Json.bool (m.any (·.holds d.2))).toArray),
          ("inside", Json.arr (days.map fun d => Json.bool (m.any fun m =>
            decide (m.first.number ≤ d.2.number ∧ d.2.number < m.after.number))).toArray)])).toArray

def vectors : List Vectors :=
  [ ⟨"emp2/period-month", ["B-BR-EMP-211"], monthCases⟩,
    ⟨"emp2/period-command", ["B-BR-EMP-212"], commandCases⟩ ]

end Abastevo.Emp2Period

import Abastevo.Kernel.Contract

/-! The change of the tracking policy of an organization (`docs/enterprise/contract.md`, B-BR-EMP-468). -/

namespace Abastevo.Emp4Policy

open Lean (Json toJson)

/-- The instant from which the notice for the employees is in force, as it is sent. -/
inductive Instant | absent | valid | outOfCalendar
  deriving DecidableEq

def Instant.code : Instant → String | absent => "ABSENT" | valid => "VALID" | outOfCalendar => "OUT_OF_CALENDAR"

structure Change where
  /-- The identity of the operation is canonical. -/
  operation : Bool := true
  revision : Int := 0
  policy : String := "OFF"
  notice : Option String := none
  since : Instant := .absent
  deriving DecidableEq

inductive Answer
  | accepted | malformed | policy | noticeWhenOff | instantWhenOff | noVersion | versionFormat | noInstant
  deriving DecidableEq

/-- The field and the code that the answer names. -/
def Answer.code : Answer → String
  | accepted => "ACCEPTED" | malformed => "MALFORMED" | policy => "policy OFF_OPTIONAL_OR_EXPECTED"
  | noticeWhenOff => "notice_version ABSENT_WHEN_OFF" | instantWhenOff => "notice_in_force_at ABSENT_WHEN_OFF"
  | noVersion => "notice_version REQUIRED_WHEN_ENABLED" | versionFormat => "notice_version NOTICE_VERSION_FORMAT"
  | noInstant => "notice_in_force_at REQUIRED_WHEN_ENABLED"

def plain (c : Char) : Bool :=
  (decide ('a'.toNat ≤ c.toNat) && decide (c.toNat ≤ 'z'.toNat)) ||
    (decide ('0'.toNat ≤ c.toNat) && decide (c.toNat ≤ '9'.toNat))

/-- `^[a-z0-9][a-z0-9._-]{0,63}$`. -/
def isVersion (text : String) : Bool := match text.toList with
  | [] => false
  | first :: rest => plain first && decide (rest.length ≤ 63) &&
      rest.all fun c => plain c || c == '.' || c == '_' || c == '-'

/-- `NewPolicyCommand`. -/
def Change.check (c : Change) : Answer :=
  if c.operation = false ∨ c.revision < 0 ∨ 2 ^ 53 < c.revision then .malformed
  else if c.policy ≠ "OFF" ∧ c.policy ≠ "OPTIONAL" ∧ c.policy ≠ "EXPECTED" then .policy
  else if c.since = .outOfCalendar then .malformed
  else if c.policy = "OFF" then
    if c.notice.isSome then .noticeWhenOff else if c.since ≠ .absent then .instantWhenOff else .accepted
  else match c.notice with
    | none => .noVersion
    | some text => if isVersion text = false then .versionFormat
        else if c.since = .absent then .noInstant else .accepted

/-- Tracking is turned on only with a notice for the employees: its version, of 1 to 64 plain characters, and the
instant from which it is in force. Without tracking there is no notice at all. -/
@[rule "B-BR-EMP-468"]
theorem tracking_is_turned_on_only_with_a_notice (c : Change) (h : c.check = .accepted) :
    (c.policy = "OFF" ∧ c.notice = none ∧ c.since = .absent) ∨
      ((c.policy = "OPTIONAL" ∨ c.policy = "EXPECTED") ∧ c.since = .valid ∧
        ∃ text, c.notice = some text ∧ isVersion text = true ∧ 1 ≤ text.length ∧ text.length ≤ 64) := by
  unfold Change.check at h
  split at h
  · simp at h
  split at h
  · simp at h
  rename_i known
  split at h
  · simp at h
  rename_i calendar
  split at h
  · rename_i off
    split at h
    · simp at h
    rename_i empty
    split at h
    · simp at h
    rename_i absent
    exact .inl ⟨off, by simpa using empty, Decidable.not_not.mp absent⟩
  · rename_i on
    split at h
    · simp at h
    rename_i text is
    split at h
    · simp at h
    rename_i version
    split at h
    · simp at h
    rename_i given
    have version : isVersion text = true := by simpa using version
    refine .inr ⟨?_, ?_, text, is, version, ?_⟩
    · by_cases a : c.policy = "OPTIONAL"
      · exact .inl a
      · exact .inr (Decidable.byContradiction fun b => known ⟨on, a, b⟩)
    · cases s : c.since <;> simp_all
    · rw [← String.length_toList]
      unfold isVersion at version
      split at version
      · simp at version
      · rename_i first rest list
        simp only [Bool.and_eq_true, decide_eq_true_eq] at version
        rw [list, List.length_cons]; omega

/-- A refusal names the field that is wrong: with everything else in place, a notice that is missing, a version of
another form and an instant that is missing each have their own answer, and so has each part of a notice that is sent
with `OFF`. -/
@[rule "B-BR-EMP-468"]
theorem a_refusal_names_the_field (c : Change) (o : c.operation = true) (low : 0 ≤ c.revision)
    (high : c.revision ≤ 2 ^ 53) (since : c.since ≠ .outOfCalendar) :
    ((c.policy = "OPTIONAL" ∨ c.policy = "EXPECTED") →
      (c.notice = none → c.check = .noVersion) ∧
      (∀ text, c.notice = some text → isVersion text = false → c.check = .versionFormat) ∧
      (∀ text, c.notice = some text → isVersion text = true → c.since = .absent → c.check = .noInstant)) ∧
    (c.policy = "OFF" → (c.notice ≠ none → c.check = .noticeWhenOff) ∧
      (c.notice = none → c.since ≠ .absent → c.check = .instantWhenOff)) := by
  have shape : ¬(c.operation = false ∨ c.revision < 0 ∨ 2 ^ 53 < c.revision) := by
    rw [o]; simp only [Bool.true_eq_false, false_or]; omega
  constructor
  · intro on
    have known : ¬(c.policy ≠ "OFF" ∧ c.policy ≠ "OPTIONAL" ∧ c.policy ≠ "EXPECTED") := by
      rintro ⟨_, a, b⟩; exact on.elim a b
    have not_off : c.policy ≠ "OFF" := by rcases on with p | p <;> rw [p] <;> decide
    refine ⟨fun n => ?_, fun text n bad => ?_, fun text n good s => ?_⟩ <;>
      simp only [Change.check, ite_eq_right shape, ite_eq_right known, ite_eq_right since, ite_eq_right not_off, n]
    · rw [ite_eq_left bad]
    · rw [ite_eq_right (by rw [good]; decide), ite_eq_left s]
  · intro off
    have known : ¬(c.policy ≠ "OFF" ∧ c.policy ≠ "OPTIONAL" ∧ c.policy ≠ "EXPECTED") := fun x => x.1 off
    refine ⟨fun n => ?_, fun n s => ?_⟩ <;>
      simp only [Change.check, ite_eq_right shape, ite_eq_right known, ite_eq_right since, ite_eq_left off]
    · rw [ite_eq_left (Option.isSome_iff_ne_none.mpr n)]
    · rw [n]; simp [s]

/-! ### Cases for the code -/

def changeCases : Array Json := Id.run do
  let times (n : Nat) : String := String.join (List.replicate n "a")
  let mut all : List Change := []
  for policy in ["OFF", "OPTIONAL", "EXPECTED", "off", "", "REQUIRED"] do
    for notice in [none, some "2026-12", some "", some "A"] do
      for since in [Instant.absent, .valid, .outOfCalendar] do all := all ++ [({ policy, notice, since } : Change)]
  let good : Change := { policy := "EXPECTED", notice := some "2026-12", since := .valid }
  for revision in ([-1, 0, 1, 2 ^ 53, 2 ^ 53 + 1] : List Int) do
    all := all ++ [{ good with revision }, { revision }, { good with revision, policy := "x" }]
  all := all ++ [{ good with operation := false }, { good with operation := false, notice := none }]
  for text in ["a", "z", "0", "9", "a.b_c-d", ".a", "_a", "-a", "a b", "aB", "a\n", "a/b", "a{", "a`", "a:", "é", " a",
      times 63, times 64, times 65] do
    all := all ++ [{ good with notice := some text }]
  return (all.map fun c => vector (Json.mkObj [("operation", c.operation), ("revision", toJson c.revision),
    ("policy", c.policy), ("notice", toJson c.notice), ("since", c.since.code)]) (Json.str c.check.code)).toArray

def vectors : List Vectors := [⟨"emp4/policy-change", ["B-BR-EMP-468"], changeCases⟩]

end Abastevo.Emp4Policy

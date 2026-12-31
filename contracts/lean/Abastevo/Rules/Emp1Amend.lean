import Abastevo.Rules.AccessAmend
import Abastevo.Rules.Emp1Review

/-! Corrections of an approved company record, with the text of the reason and the days
(`docs/enterprise/contract.md`, B-BR-EMP-190 to 193). The state machine is the one of `AccessAmend`. -/

namespace Abastevo.Emp1Amend

open Lean AccessAmend
open Emp1Review (Mark Text Runs text runsJson longest)

/-- `checkReason`: a text of spaces says nothing; a broken or a long text, or one with a control character, is wrong.
`tooLong` stands for every text that is there and is not accepted. -/
def classify (t : Text) : Reason :=
  if t = [] then .absent
  else if t.contains .broken then .tooLong
  else if t.all (· == .space) then .blank
  else if decide (longest < t.length) || t.contains .control then .tooLong
  else .given

/-- One request as it arrives. Days are numbers; the posting day counts only for an adjustment. -/
structure Ask where
  request : Request
  text : Text := List.replicate 9 .letter
  day : Nat := 20
  postingDay : Nat := 40
  deriving Repr

def Ask.asked (a : Ask) : Request := { a.request with reason := classify a.text }

/-- `Decide`, with the text and the days. -/
def decide (f : Facts) (a : Ask) : Except Error Decision :=
  if a.request.intent = .adjust ∧ a.postingDay ≤ a.day then .error .invalid else decide_ f a.asked

theorem asked_ok {f : Facts} {a : Ask} {d : Decision} (h : decide f a = .ok d) :
    decide_ f a.asked = .ok d ∧ (a.request.intent = .adjust → a.day < a.postingDay) := by
  unfold decide at h
  split at h
  · simp at h
  · rename_i days
    exact ⟨h, fun k => by simp only [k, true_and, Nat.not_le] at days; exact days⟩

theorem plan_ok {f : Facts} {r : Request} (h : planError f r = none) :
    ((r.intent = .edit ∨ r.intent = .amend) ∧ r.revision = f.latest + 1 ∨
      (r.intent = .void ∨ r.intent = .adjust) ∧ r.revision = 0)
      ∧ r.base = if r.intent = .edit then f.latest else f.effective := by
  unfold planError at h
  cases k : r.intent <;> simp only [k] at h <;> repeat (split at h; · simp at h)
  all_goals simp_all

/-- An accepted correction was made by who saw the newest revision. It adds exactly the next number, or none, and is
linked to a kept revision: no revision is written over. -/
@[rule "B-BR-EMP-190"]
theorem a_correction_adds_the_next_revision_or_none (f : Facts) (a : Ask) (d : Decision) (h : decide f a = .ok d) :
    a.request.expected = f.latest ∧ (∀ kept, 1 ≤ kept → kept ≤ f.latest → d.revision ≠ kept)
      ∧ d.base = if a.request.intent = .edit then f.latest else f.effective := by
  obtain ⟨_, _, expected, _, _, plan, _, _, _, rev, base, _⟩ := accepted (asked_ok h).1
  have p := plan_ok plan
  refine ⟨expected, fun kept low high eq => ?_, base.trans p.2⟩
  rcases p.1 with q | q <;> have := q.2 <;> omega

/-- A record that was approved is never edited in place: only the draft or the returned text of its amendment is. -/
@[rule "B-BR-EMP-190"]
theorem an_approved_record_is_never_edited (f : Facts) (a : Ask) (d : Decision) (h : decide f a = .ok d)
    (k : a.request.intent = .edit) : f.state = .draft ∨ f.state = .returned := by
  obtain ⟨_, _, _, _, state, _⟩ := accepted (asked_ok h).1
  simp only [Ask.asked, stateError, k] at state
  split at state
  · assumption
  · split at state <;> simp at state

/-- While an amendment waits, nobody starts another one, voids the record or adjusts it: the only way is to change the
text of that amendment. -/
@[rule "B-BR-EMP-191"]
theorem one_amendment_at_a_time (f : Facts) (a : Ask) (d : Decision) (h : decide f a = .ok d) (p : f.pending = true) :
    a.request.intent = .edit ∧ d.effective = f.effective := by
  obtain ⟨_, _, _, _, state, _, _, _, _, _, _, effective, _⟩ := accepted (asked_ok h).1
  refine ⟨?_, effective⟩
  cases k : a.request.intent
  case edit => rfl
  all_goals
    simp only [Ask.asked, stateError, k, p, ↓reduceIte] at state
    split at state <;> simp at state

/-- A result is of the revision that waits. Only an approval changes the revision in effect, only a return leaves the
amendment open, and the revision that was in effect is named, not lost. -/
@[rule "B-BR-EMP-191"]
theorem what_a_review_result_does (f : Facts) (revision : Nat) (result : Result) (d : Resolution)
    (h : resolve f revision result = .ok d) :
    revision = f.latest ∧ f.pending = true
      ∧ (result = .approved → d.effective = f.latest ∧ d.superseded = f.effective)
      ∧ (result ≠ .approved → d.effective = f.effective ∧ d.recalculate = none)
      ∧ ({ f with state := result.state, effective := d.effective } : Facts).pending = (result == .returned) := by
  simp only [resolve] at h
  repeat (split at h; · simp at h)
  rename_i _ rev _ _ waits
  have waits : f.pending = true := by simpa using waits
  have above : 0 < f.effective ∧ f.effective < f.latest := by
    simp only [Facts.pending, Bool.and_eq_true, decide_eq_true_eq] at waits
    exact ⟨waits.1.2, waits.2⟩
  cases result <;> simp only at h
  · split at h
    · simp at h
    · simp only [Except.ok.injEq] at h
      subst h
      simp_all [Result.state, Facts.pending]
  all_goals
    simp only [Except.ok.injEq] at h
    subst h
    simp_all [Result.state, Facts.pending] <;> rfl

/-- A result that arrives late, for another revision or with nothing waiting, changes nothing. -/
@[rule "B-BR-EMP-191"]
theorem a_late_result_changes_nothing (x : Record) (revision : Nat) (result : Result)
    (late : revision ≠ x.facts.latest ∨ x.facts.pending = false) : step x (.review revision result) = x := by
  simp only [step]
  split
  · rfl
  · rename_i d ok
    have r := what_a_review_result_does _ _ _ _ ok
    rcases late with l | l
    · exact absurd r.1 l
    · rw [r.2.1] at l; simp at l

/-- After a void no request and no review result is accepted, from anybody. -/
@[rule "B-BR-EMP-192"]
theorem a_voided_record_accepts_nothing (f : Facts) (v : f.state = .voided) :
    (∀ a d, decide f a ≠ .ok d) ∧ ∀ revision result d, resolve f revision result ≠ .ok d := by
  constructor
  · intro a d h
    exact (accepted (asked_ok h).1).2.2.2.1 v
  · intro revision result d h
    have := (what_a_review_result_does _ _ _ _ h).2.1
    simp [Facts.pending, v] at this

/-- What a closed month allows: no amendment, no void and no approval, unless an authorized reopening gave its reason.
An adjustment is for a locked month only, on a later day whose month is open. -/
@[rule "B-BR-EMP-192"]
theorem a_locked_month_keeps_its_records (f : Facts) (a : Ask) (d : Decision) (h : decide f a = .ok d) :
    (a.request.intent = .amend ∨ a.request.intent = .void → f.period = .open_ ∨ f.period = .reopened true .given)
      ∧ (a.request.intent = .adjust → f.period = .locked ∧ a.day < a.postingDay
          ∧ ∃ p, a.request.posting = some p ∧ (p = .open_ ∨ p = .reopened true .given)) := by
  have free : ∀ p : Period, p.closed = none → p = .open_ ∨ p = .reopened true .given := by
    intro p c
    cases p with
    | open_ => exact Or.inl rfl
    | locked => simp [Period.closed] at c
    | reopened authorized reason => cases authorized <;> cases reason <;> simp_all [Period.closed]
  obtain ⟨ok, days⟩ := asked_ok h
  refine ⟨fun k => a_locked_month_accepts_no_amendment_and_no_void f a.asked d ok k, fun k => ?_⟩
  obtain ⟨locked, ⟨p, posting, open_⟩, _⟩ := an_adjustment_goes_from_a_locked_month_to_an_open_one f a.asked d ok k
  exact ⟨locked, days k, p, posting, free p open_⟩

@[rule "B-BR-EMP-192"]
theorem an_amendment_is_not_approved_in_a_locked_month (f : Facts) (revision : Nat) (d : Resolution)
    (h : resolve f revision .approved = .ok d) : f.period ≠ .locked ∧ ∀ r, f.period ≠ .reopened false r := by
  have c := (an_approval_takes_effect_only_in_an_open_month f revision d h).1
  constructor
  · intro e; simp [e, Period.closed] at c
  · intro r e; simp [e, Period.closed] at c

/-- An amendment, a void and an adjustment say why: at most 280 characters, some of them visible, none of control. -/
@[rule "B-BR-EMP-193"]
theorem a_correction_of_an_approved_record_says_why (f : Facts) (a : Ask) (d : Decision) (h : decide f a = .ok d)
    (k : a.request.intent ≠ .edit) :
    a.text.length ≤ longest ∧ a.text.all (· == .space) = false ∧ Mark.control ∉ a.text ∧ Mark.broken ∉ a.text := by
  obtain ⟨_, _, _, _, _, _, reason, _⟩ := accepted (asked_ok h).1
  have given : classify a.text = .given := by
    have r : (a.request.intent != Intent.edit) = true := by simpa using k
    simp only [Ask.asked, r] at reason
    cases c : classify a.text <;> simp [c, reasonError] at reason ⊢
  unfold classify at given
  repeat (split at given; · simp at given)
  simp_all

/-- Each correction needs its own right: to edit for a record that was never approved, to amend for an approved one and
for an adjustment, to void for a void. One of them never replaces another. -/
@[rule "B-BR-EMP-193"]
theorem each_correction_needs_its_own_right (f : Facts) (a : Ask) (d : Decision) (h : decide f a = .ok d) :
    (a.request.intent = .edit → f.effective = 0 → a.request.mayEdit = true)
      ∧ (a.request.intent = .edit → f.effective ≠ 0 → a.request.mayAmend = true)
      ∧ (a.request.intent = .amend ∨ a.request.intent = .adjust → a.request.mayAmend = true)
      ∧ (a.request.intent = .void → a.request.mayVoid = true) := by
  obtain ⟨_, _, _, _, _, _, _, right, _⟩ := accepted (asked_ok h).1
  simp only [Ask.asked, authorized] at right
  cases k : a.request.intent <;> simp only [k] at right <;> by_cases z : f.effective = 0 <;> simp_all

/-- Derived numbers are ordered again exactly when what they read changed, and they are told a revision that is in
effect after the decision. -/
@[rule "B-BR-EMP-193"]
theorem the_marker_names_the_revision_in_effect (f : Facts) :
    (∀ a d, decide f a = .ok d →
      (d.recalculate.isSome = (a.request.intent == .void || a.request.intent == .adjust))
        ∧ ∀ m, d.recalculate = some m → m.revision = f.effective)
    ∧ ∀ revision result d, resolve f revision result = .ok d →
      d.recalculate.isSome = (result == .approved) ∧ ∀ m, d.recalculate = some m → m.revision = d.effective := by
  constructor
  · intro a d h
    have h := (asked_ok h).1
    unfold decide_ at h
    split at h
    · simp at h
    · simp only [Except.ok.injEq] at h
      subst h
      cases k : a.request.intent <;> simp [Ask.asked, k]
  · intro revision result d h
    simp only [resolve] at h
    repeat (split at h; · simp at h)
    cases result <;> simp only at h
    · split at h
      · simp at h
      · simp only [Except.ok.injEq] at h
        subst h
        simp
    all_goals
      simp only [Except.ok.injEq] at h
      subst h
      simp

/-! ### Cases for the code -/

structure Sample where
  facts : Facts
  request : Request
  runs : Runs := [(.letter, 9)]
  postingDay : Nat := 40

def Sample.json (s : Sample) : Json :=
  let a : Ask := { request := s.request, text := text s.runs, postingDay := s.postingDay }
  vector (Json.mkObj [("facts", s.facts.json), ("request", s.request.json), ("text", runsJson s.runs),
      ("postingDay", s.postingDay)])
    (match decide s.facts a with
      | .error e => Json.mkObj [("error", e.code), ("revision", 0), ("base", 0), ("effective", 0), ("voided", false),
          ("recalculate", "")]
      | .ok d => Json.mkObj [("error", ""), ("revision", d.revision), ("base", d.base), ("effective", d.effective),
          ("voided", d.voided), ("recalculate", marker d.recalculate)])

def approved : Facts := { state := .approved, effective := 2, latest := 2 }
def locked : Facts := { approved with period := .locked }
def fresh : Facts := { state := .draft, effective := 0, latest := 1 }
def waiting : Facts := { state := .returned, effective := 1, latest := 2 }

def samples : List Sample :=
  let good : List (Facts × Request) := [(fresh, plan fresh .edit), (waiting, plan waiting .edit),
    (approved, plan approved .amend), (approved, plan approved .void), (locked, plan locked .adjust)]
  let reasons : List Runs := [[], [(.space, 3)], [(.letter, 1)], [(.letter, 280)], [(.letter, 281)], [(.wide, 280)],
    [(.wide, 281)], [(.space, 281)], [(.letter, 1), (.control, 1)], [(.letter, 1), (.broken, 1)],
    [(.space, 279), (.letter, 1)], [(.space, 280), (.letter, 1)]]
  let rights : List (Bool × Bool × Bool) :=
    [(true, false, false), (false, true, false), (false, false, true), (false, false, false)]
  good.flatMap (fun g =>
      reasons.map (fun runs => ⟨g.1, g.2, runs, 40⟩)
      ++ rights.map (fun r =>
        ⟨g.1, { g.2 with mayEdit := r.1, mayAmend := r.2.1, mayVoid := r.2.2 }, [(.letter, 9)], 40⟩)
      ++ [0, g.1.latest - 1, g.1.latest + 1].map (fun expected => ⟨g.1, { g.2 with expected }, [(.letter, 9)], 40⟩)
      ++ [g.1.latest, g.1.latest + 2].map (fun revision => ⟨g.1, { g.2 with revision }, [(.letter, 9)], 40⟩)
      ++ [0, g.1.latest + 1].map (fun base => ⟨g.1, { g.2 with base }, [(.letter, 9)], 40⟩))
    -- The posting day is strictly later than the day of the record.
    ++ [19, 20, 21].flatMap (fun postingDay =>
        [locked, approved].map fun f => ⟨f, plan f .adjust, [(.letter, 9)], postingDay⟩)
    -- What a waiting amendment, a void and a lock stop.
    ++ [State.draft, .submitted, .inReview, .returned, .voided, .rejected, .cancelled].flatMap (fun state =>
        Intent.all.flatMap fun intent => [Period.open_, .locked].map fun period =>
          let f : Facts := { state, effective := 1, latest := if state = .voided then 1 else 2, period }
          ⟨f, plan f intent, [(.letter, 9)], 40⟩)
    ++ Intent.all.map (fun intent => ⟨approved, plan approved intent, [(.letter, 9)], 40⟩)
    ++ Intent.all.map (fun intent => ⟨locked, plan locked intent, [(.letter, 9)], 40⟩)

def vectors : List Vectors :=
  [⟨"emp1/amend", ["B-BR-EMP-190", "B-BR-EMP-191", "B-BR-EMP-192", "B-BR-EMP-193"], (samples.map Sample.json).toArray⟩]

end Abastevo.Emp1Amend

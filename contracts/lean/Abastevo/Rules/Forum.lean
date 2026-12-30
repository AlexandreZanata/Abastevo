import Abastevo.Kernel.Contract

/-! Forum: publication states and the agenda (`docs/product/forum/contract.md`). -/

namespace Abastevo.Forum

open Lean

inductive State | draft | pendingReview | published | rejected | removed
  deriving DecidableEq, Repr

namespace State
def all : List State := [.draft, .pendingReview, .published, .rejected, .removed]
def code : State → String
  | draft => "DRAFT" | pendingReview => "PENDING_REVIEW" | published => "PUBLISHED"
  | rejected => "REJECTED" | removed => "REMOVED"
end State

/-- `domain.CanTransition`. -/
def canTransition : State → State → Bool
  | .draft, .pendingReview | .draft, .published | .draft, .rejected | .draft, .removed => true
  | .pendingReview, .published | .pendingReview, .rejected | .pendingReview, .draft | .pendingReview, .removed => true
  | .published, .removed => true
  | .rejected, .draft | .rejected, .removed => true
  | _, _ => false

/-- A removed post is final. -/
@[rule "B-BR-FOR-08"]
theorem removed_is_final (s : State) : canTransition .removed s = false := by cases s <;> rfl

/-- What is public never becomes a draft or a rejected text again: it can only be removed. -/
@[rule "B-BR-FOR-08"]
theorem published_only_leaves_by_removal (s : State) (h : canTransition .published s = true) : s = .removed := by
  cases s <;> simp_all [canTransition]

/-- Every path to the public goes through a draft or a review. -/
@[rule "B-BR-FOR-08"]
theorem public_comes_from_review (s : State) (h : canTransition s .published = true) :
    s = .draft ∨ s = .pendingReview := by cases s <;> simp_all [canTransition]

/-! ### Agenda (B-BR-FOR-20). Times are seconds. -/

def yearAhead : Nat := 365 * 24 * 3600

/-- `domain.PostSchedule.Validate`. -/
def validDate (knownFormat : Bool) (now at_ : Nat) : Bool :=
  knownFormat && decide (now < at_) && decide (at_ ≤ now + yearAhead)

@[rule "B-BR-FOR-20"]
theorem accepted_date_is_ahead_and_within_a_year (f : Bool) (now at_ : Nat) (h : validDate f now at_ = true) :
    f = true ∧ now < at_ ∧ at_ ≤ now + yearAhead := by
  simp [validDate] at h; exact ⟨h.1.1, h.1.2, h.2⟩

inductive Agenda | waiting | published | failed
  deriving DecidableEq, Repr

/-- One post on the agenda: its text, what was approved and what happened. -/
structure Entry where
  post : State
  revision : Nat
  approved : Nat
  rights : Bool
  date : Nat
  agenda : Agenda
  /-- How many times the text became public. -/
  times : Nat

/-- One worker, one minute: `ScheduledPublisher.publish`. -/
def run (now : Nat) (e : Entry) : Entry :=
  if e.agenda ≠ .waiting ∨ now < e.date then e
  else if e.revision = e.approved ∧ canTransition e.post .published = true ∧ e.rights = true then
    { e with post := .published, revision := e.revision + 1, agenda := .published, times := e.times + 1 }
  else { e with agenda := .failed }

/-- Any number of workers, restarts and repeated minutes. -/
def runs (nows : List Nat) (e : Entry) : Entry := nows.foldl (fun e now => run now e) e

theorem run_done (now : Nat) (e : Entry) (h : e.agenda ≠ .waiting) : run now e = e := by simp [run, h]

theorem runs_done (nows : List Nat) (e : Entry) (h : e.agenda ≠ .waiting) : runs nows e = e := by
  induction nows with
  | nil => rfl
  | cons n rest ih => simp only [runs, List.foldl_cons, run_done n e h]; exact ih

/-- A post goes out once, also with two workers or after a restart. -/
@[rule "B-BR-FOR-20"]
theorem published_at_most_once (nows : List Nat) (e : Entry) : (runs nows e).times ≤ e.times + 1 := by
  induction nows generalizing e with
  | nil => simp [runs]
  | cons n rest ih =>
    by_cases w : e.agenda = .waiting
    · by_cases d : n < e.date
      · have : run n e = e := by simp [run, d]
        simp only [runs, List.foldl_cons, this]; exact ih e
      · have settled : (run n e).agenda ≠ .waiting := by
          by_cases ok : e.revision = e.approved ∧ canTransition e.post .published = true ∧ e.rights = true
          · simp [run, w, d, ok]
          · simp [run, w, d, ok]
        have once : (run n e).times ≤ e.times + 1 := by
          by_cases ok : e.revision = e.approved ∧ canTransition e.post .published = true ∧ e.rights = true
          · simp [run, w, d, ok]
          · simp [run, w, d, ok]
        show (runs rest (run n e)).times ≤ e.times + 1
        rw [runs_done rest _ settled]; exact once
    · rw [runs_done _ e w]; omega

/-- Nothing goes out before its date. -/
@[rule "B-BR-FOR-20"]
theorem never_before_its_date (now : Nat) (e : Entry) (h : now < e.date) : run now e = e := by simp [run, h]

/-- A text that changed after the approval never goes out by itself. -/
@[rule "B-BR-FOR-20"]
theorem changed_text_never_goes_out (now : Nat) (e : Entry) (h : e.revision ≠ e.approved) :
    (run now e).times = e.times := by
  simp only [run]; split <;> simp [h]

/-- A due and approved post goes out in the first run that sees it, however late. -/
@[rule "B-BR-FOR-20"]
theorem due_and_approved_goes_out (now : Nat) (e : Entry) (w : e.agenda = .waiting) (d : e.date ≤ now)
    (r : e.revision = e.approved) (t : canTransition e.post .published = true) (s : e.rights = true) :
    (run now e).agenda = .published ∧ (run now e).times = e.times + 1 := by
  have : ¬ now < e.date := by omega
  simp [run, w, this, r, t, s]

/-! ### Cases for the code -/

def transitionCases : Array Json :=
  (State.all.flatMap fun a => State.all.map fun b =>
    vector (Json.mkObj [("from", a.code), ("to", b.code)]) (canTransition a b)).toArray

def dateCases : Array Json :=
  let now := 1000000000
  (["NEWS", "REPORT", "ARTICLE", "GUIDE", ""].flatMap fun (f : String) =>
    [now - 1, now, now + 1, now + 60, now + yearAhead - 1, now + yearAhead, now + yearAhead + 1].map fun (at_ : Nat) =>
      vector (Json.mkObj [("format", f), ("now", now), ("at", at_)])
        (validDate (["NEWS", "REPORT", "ARTICLE"].contains f) now at_)).toArray

def vectors : List Vectors :=
  [ ⟨"forum/transition", ["B-BR-FOR-08"], transitionCases⟩,
    ⟨"forum/schedule-date", ["B-BR-FOR-20"], dateCases⟩ ]

end Abastevo.Forum

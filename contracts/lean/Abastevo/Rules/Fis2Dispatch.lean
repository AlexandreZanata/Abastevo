import Abastevo.Kernel.Contract

/-! Fiscal journals: the life of one attempt, from the reserved number to its end
(`docs/enterprise/fiscal/dps-recovery.md`, `nfe-recovery.md`, `event-journal.md`, `journal-outcomes.md`).
Model of `dispatch.CanAppend` and `dispatch.Next`. -/

namespace Abastevo.Fis2Dispatch

open Lean

inductive Stage
  | reserved | signing | signed | sending | checking | uncertain | matched | rejected | review | abandoned
  deriving DecidableEq, Repr

namespace Stage
def all : List Stage :=
  [.reserved, .signing, .signed, .sending, .checking, .uncertain, .matched, .rejected, .review, .abandoned]
def code : Stage → String
  | reserved => "RESERVED" | signing => "SIGNING" | signed => "SIGNED" | sending => "SENDING"
  | checking => "CHECKING" | uncertain => "UNCERTAIN" | matched => "MATCHED" | rejected => "REJECTED"
  | review => "REVIEW" | abandoned => "ABANDONED"
/-- `State.Closed`. -/
def closed : Stage → Bool
  | matched | rejected | abandoned => true
  | _ => false
/-- `State.Sent`: the single submission was committed. -/
def sent : Stage → Bool
  | reserved | signing | signed | abandoned => false
  | _ => true
end Stage

/-- The worker looks up three times alone, and an operator can add three. -/
abbrev alone : Int := 3
abbrev total : Int := 6

/-- `valid`: which lookup counts a stage can have. -/
def consistent (s : Stage) (checks : Int) : Bool :=
  decide (0 ≤ checks) && decide (checks ≤ total) &&
    match s with
    | .reserved | .signing | .signed | .sending | .rejected | .abandoned => decide (checks = 0)
    | .checking => decide (0 < checks)
    | .matched | .uncertain => true
    | .review => decide (alone ≤ checks)

/-- `CanAppend`: the steps that may follow a stage. -/
def canAppend (s t : Stage) (checks : Int) : Bool :=
  consistent s checks &&
    match s, t with
    | .reserved, .signing | .reserved, .abandoned => true
    | .signing, .signing | .signing, .signed | .signing, .abandoned => true
    | .signed, .sending | .signed, .abandoned => true
    | .sending, .matched | .sending, .rejected | .sending, .uncertain | .sending, .checking => true
    | .checking, .matched | .checking, .uncertain => true
    | .checking, .checking | .uncertain, .checking => decide (checks < alone)
    | .checking, .review | .uncertain, .review => decide (alone ≤ checks)
    | .review, .checking => decide (checks < total)
    | _, _ => false

/-! ### Whole histories -/

/-- One attempt and what happened to it so far. -/
structure Attempt where
  stage : Stage
  checks : Int
  /-- Committed intents to submit. Each one can reach the authority once. -/
  sends : Nat
  /-- Lookups that an operator added after a review. -/
  reopened : Int

def fresh : Attempt := ⟨.reserved, 0, 0, 0⟩

/-- One appended step. A refused step leaves nothing behind. -/
def step (a : Attempt) (t : Stage) : Option Attempt :=
  if canAppend a.stage t a.checks then
    some { stage := t
           checks := if t = .checking then a.checks + 1 else a.checks
           sends := if t = .sending then a.sends + 1 else a.sends
           reopened := if a.stage = .review then a.reopened + 1 else a.reopened }
  else none

/-- Any number of workers, crashes, restarts and operators: some list of steps. -/
def history : List Stage → Attempt → Option Attempt
  | [], a => some a
  | t :: rest, a => (step a t).bind (history rest)

/-- What stays true of every attempt. -/
structure Sound (a : Attempt) : Prop where
  once : a.sends = if a.stage.sent then 1 else 0
  low : 0 ≤ a.checks
  high : a.checks ≤ total
  added : 0 ≤ a.reopened
  counted : a.checks ≤ alone + a.reopened
  after : 0 < a.reopened → alone + a.reopened ≤ a.checks

theorem step_sound (a b : Attempt) (t : Stage) (h : Sound a) (s : step a t = some b) : Sound b := by
  obtain ⟨stage, checks, sends, reopened⟩ := a
  obtain ⟨once, low, high, added, counted, after⟩ := h
  unfold step at s
  split at s
  · rename_i c
    injection s with s
    subst s
    simp only [alone, total] at *
    cases stage <;> cases t <;> simp only [canAppend, Bool.and_false, Bool.false_eq_true] at c <;>
      simp only [consistent, alone, total, Bool.and_eq_true, decide_eq_true_eq, Bool.and_true] at c <;>
      simp only [Stage.sent, Bool.false_eq_true, ite_true, ite_false] at once <;>
      (constructor <;> simp only [Stage.sent, alone, total, reduceCtorEq, Bool.false_eq_true, ite_true,
        ite_false] <;> omega)
  · exact absurd s (by simp)

theorem history_sound (steps : List Stage) (a b : Attempt) (h : Sound a) (s : history steps a = some b) :
    Sound b := by
  induction steps generalizing a with
  | nil => simp [history] at s; exact s ▸ h
  | cons t rest ih =>
    simp only [history, Option.bind_eq_some_iff] at s
    obtain ⟨c, first, more⟩ := s
    exact ih c (step_sound a c t h first) more

theorem fresh_sound : Sound fresh := by constructor <;> simp [fresh, Stage.sent, alone, total]

/-- Whatever happens, a document is submitted at most once. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039" "B-BR-FIS-219"]
theorem submitted_at_most_once (steps : List Stage) (a : Attempt) (h : history steps fresh = some a) :
    a.sends ≤ 1 := by
  have s := (history_sound steps fresh a fresh_sound h).once
  rw [s]; split <;> omega

/-- After the submission nothing leads back to a signature or to another submission. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039" "B-BR-FIS-122" "B-BR-FIS-219"]
theorem sent_stays_sent (steps : List Stage) (a b : Attempt) (sent : a.stage.sent = true)
    (h : history steps a = some b) : b.stage.sent = true ∧ b.sends = a.sends := by
  induction steps generalizing a with
  | nil => simp [history] at h; exact h ▸ ⟨sent, rfl⟩
  | cons t rest ih =>
    simp only [history, Option.bind_eq_some_iff] at h
    obtain ⟨c, first, more⟩ := h
    have kept : c.stage.sent = true ∧ c.sends = a.sends := by
      unfold step at first
      split at first
      · rename_i ok
        injection first with first
        subst first
        obtain ⟨stage, checks, sends, reopened⟩ := a
        cases stage <;> cases t <;> simp_all [canAppend, Stage.sent]
      · exact absurd first (by simp)
    have := ih c kept.1 more
    exact ⟨this.1, by rw [this.2, kept.2]⟩

/-- An abandoned attempt never left the host. -/
@[rule "B-BR-FIS-120"]
theorem abandoned_was_never_sent (steps : List Stage) (a : Attempt) (h : history steps fresh = some a)
    (end_ : a.stage = .abandoned) : a.sends = 0 := by
  have s := (history_sound steps fresh a fresh_sound h).once
  simpa [end_, Stage.sent] using s

/-- Only an attempt that was not sent can be abandoned, from its three first stages. -/
@[rule "B-BR-FIS-120"]
theorem only_unsent_can_be_abandoned (s : Stage) (checks : Int) (h : canAppend s .abandoned checks = true) :
    s = .reserved ∨ s = .signing ∨ s = .signed := by
  cases s <;> simp_all [canAppend]

/-- The worker alone looks up three times. An operator can add three more, and nobody a seventh. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039" "B-BR-FIS-122" "B-BR-FIS-219"]
theorem lookups_are_bounded (steps : List Stage) (a : Attempt) (h : history steps fresh = some a) :
    a.reopened ≤ 3 ∧ a.checks ≤ 3 + a.reopened := by
  have s := history_sound steps fresh a fresh_sound h
  have := s.high; have := s.counted; have := s.after
  simp only [alone, total] at *
  omega

/-- A reviewed attempt leaves the review for one more lookup and for nothing else. -/
@[rule "B-BR-FIS-122"]
theorem review_leads_only_to_a_lookup (t : Stage) (checks : Int) (h : canAppend .review t checks = true) :
    t = .checking ∧ checks < 6 := by
  cases t <;> simp only [canAppend, total, Bool.and_false, Bool.false_eq_true, Bool.and_eq_true, decide_eq_true_eq] at h
  exact ⟨rfl, h.2⟩

/-- A refusal comes only from the answer to the submission, never from a lookup. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-121" "B-BR-FIS-219"]
theorem lookup_never_rejects (s : Stage) (checks : Int) (h : canAppend s .rejected checks = true) :
    s = .sending ∧ checks = 0 := by
  cases s <;> simp_all [canAppend, consistent]

/-- Nothing leaves a final stage. -/
@[rule "B-BR-FIS-039" "B-BR-FIS-120"]
theorem final_stage_is_final (s t : Stage) (checks : Int) (h : s.closed = true) : canAppend s t checks = false := by
  cases s <;> cases t <;> simp_all [canAppend, Stage.closed]

/-! ### The next action of the worker. Times are seconds. -/

inductive Action | sign | submit | lookup | escalate | stop | wait
  deriving DecidableEq, Repr

def Action.code : Action → String
  | sign => "SIGN" | submit => "SUBMIT" | lookup => "LOOKUP" | escalate => "ESCALATE" | stop => "STOP" | wait => "WAIT"

/-- `Delay`: one, two, four and then eight minutes. -/
def delay (checks : Int) : Int := 60 * 2 ^ (min checks alone).toNat

/-- `Next`. No answer means that the row, the count or the clock is impossible. -/
def next (s : Stage) (checks at_ now : Int) : Option Action :=
  if ¬ consistent s checks ∨ at_ ≤ 0 ∨ now < at_ then none
  else match s with
    | .reserved => some .sign
    | .signed => some .submit
    | .matched | .rejected | .review | .abandoned => some .stop
    | .signing => some (if now - at_ < delay checks then .wait else .sign)
    | .sending | .checking | .uncertain =>
      some (if now - at_ < delay checks then .wait else if alone ≤ checks then .escalate else .lookup)

/-- The step that the worker commits before it acts. -/
def intent : Action → Option Stage
  | .sign => some .signing | .submit => some .sending | .lookup => some .checking | .escalate => some .review
  | .stop | .wait => none

/-- The worker never chooses a step that the journal refuses. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039"]
theorem chosen_step_is_allowed (s t : Stage) (checks at_ now : Int) (a : Action)
    (h : next s checks at_ now = some a) (i : intent a = some t) : canAppend s t checks = true := by
  unfold next at h
  split at h
  · exact absurd h (by simp)
  · rename_i ok
    simp only [not_or, Decidable.not_not] at ok
    cases s <;> simp only [Option.some.injEq] at h <;> (try split at h) <;> (try split at h) <;> subst h <;>
      simp only [intent, Option.some.injEq, reduceCtorEq] at i <;> subst i <;>
      simp only [canAppend, consistent, alone, total, Bool.and_true, Bool.and_eq_true, decide_eq_true_eq] at * <;> omega

/-- Only a signed document that was not sent is submitted. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039" "B-BR-FIS-219"]
theorem submits_only_the_signed (s : Stage) (checks at_ now : Int) (h : next s checks at_ now = some .submit) :
    s = .signed := by
  unfold next at h
  split at h
  · exact absurd h (by simp)
  · cases s <;> simp_all <;> (split at h <;> (try split at h) <;> simp_all)

/-- A lookup waits one, two and four minutes, and the review comes eight minutes after the third. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039"]
theorem waits_before_a_lookup (s : Stage) (checks at_ now : Int) (a : Action) (h : next s checks at_ now = some a)
    (o : a = .lookup ∨ a = .escalate) :
    (checks = 0 ∧ at_ + 60 ≤ now ∨ checks = 1 ∧ at_ + 120 ≤ now ∨ checks = 2 ∧ at_ + 240 ≤ now) ∧ a = .lookup ∨
      3 ≤ checks ∧ at_ + 480 ≤ now ∧ a = .escalate := by
  unfold next at h
  split at h
  · exact absurd h (by simp)
  · rename_i ok
    simp only [not_or, Decidable.not_not] at ok
    have low : 0 ≤ checks := by
      have := ok.1; simp [consistent] at this; exact this.1.1
    have cases_ : checks = 0 ∨ checks = 1 ∨ checks = 2 ∨ 3 ≤ checks := by omega
    have long : 3 ≤ checks → delay checks = 480 := by
      intro l; have : min checks alone = 3 := by simp only [alone]; omega
      simp [delay, this]
    have three : alone = 3 := rfl
    rcases o with rfl | rfl <;> simp only [reduceCtorEq, and_true, and_false, or_false, false_or] <;>
      cases s <;> simp only [Option.some.injEq, reduceCtorEq] at h <;> split at h <;>
      (try simp only [reduceCtorEq] at h) <;> split at h <;> (try simp only [reduceCtorEq] at h) <;>
      rcases cases_ with c | c | c | c <;>
      (first
        | (subst c; have : delay 0 = 60 := rfl; omega)
        | (subst c; have : delay 1 = 120 := rfl; omega)
        | (subst c; have : delay 2 = 240 := rfl; omega)
        | (have := long c; omega))

/-- A clock that ran backwards stops the worker. -/
@[rule "B-BR-FIS-039"]
theorem clock_regression_stops (s : Stage) (checks at_ now : Int) (h : now < at_) : next s checks at_ now = none := by
  simp [next, h]

/-! ### Cases for the code -/

def counts : List Int := [-1, 0, 1, 2, 3, 4, 5, 6, 7]

def stepCases : Array Json :=
  (Stage.all.flatMap fun s => counts.map fun (c : Int) =>
    vector (Json.mkObj [("from", s.code), ("checks", c)])
      (Json.mkObj [("to", Json.arr ((Stage.all.filter fun t => canAppend s t c).map fun t => Json.str t.code).toArray),
        ("closed", s.closed), ("sent", s.sent)])).toArray

def nextCases : Array Json :=
  let at_ : Int := 1000000000
  let answer (s : Stage) (c at_ now : Int) : Json :=
    vector (Json.mkObj [("stage", s.code), ("checks", c), ("at", at_), ("now", now)])
      (match next s c at_ now with | some a => a.code | none => "")
  ((Stage.all.flatMap fun s => [0, 1, 2, 3, 4, 6].flatMap fun (c : Int) =>
      [at_ - 1, at_, at_ + delay c - 1, at_ + delay c].map (answer s c at_)) ++
    [answer .reserved 0 0 5, answer .reserved 0 1 1, answer .reserved (-1) at_ at_, answer .matched 7 at_ at_,
     answer .checking 7 at_ (at_ + 1000)]).toArray

def vectors : List Vectors :=
  [ ⟨"fis2/journal-step",
      ["B-BR-FIS-035", "B-BR-FIS-039", "B-BR-FIS-120", "B-BR-FIS-121", "B-BR-FIS-122", "B-BR-FIS-219"], stepCases⟩,
    ⟨"fis2/journal-next", ["B-BR-FIS-035", "B-BR-FIS-039", "B-BR-FIS-219"], nextCases⟩ ]

end Abastevo.Fis2Dispatch

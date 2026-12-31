import Abastevo.Rules.MoneyFleetUse

/-! Implements attached to a powered asset (`docs/enterprise/contract.md`, B-BR-EMP-325, 326 and 328). Any unit of time
is right for the proofs; the cases count minutes. That an implement is never on two powered assets at once, the main
sentence of B-BR-EMP-325, is an exclusion constraint of the database: no theorem here carries that rule. -/

namespace Abastevo.Emp3Attachment

open Lean MoneyFleetUse

inductive Kind | vehicle | machine | implement | unknown
  deriving DecidableEq, Repr

def Kind.code : Kind → String
  | vehicle => "VEHICLE" | machine => "MACHINE" | implement => "IMPLEMENT" | unknown => "TRAILER"

def Kind.all : List Kind := [.vehicle, .machine, .implement, .unknown]

/-- `fleet.ValidAttachmentKinds`. -/
def fits (attached powered : Kind) : Bool :=
  !(decide (attached ≠ .implement) || (decide (powered ≠ .vehicle) && decide (powered ≠ .machine)))

/-- `fleet.MainAssetAllowed`. -/
def mainAsset : Kind → String
  | .vehicle | .machine => "" | .implement => "IMPLEMENT_MAIN_ASSET" | .unknown => "INVALID"

/-- Whatever can be attached can never drive a trip, and whatever carries it can. -/
@[rule "B-BR-EMP-328"]
theorem the_attached_asset_never_is_the_main_one (attached powered : Kind) (h : fits attached powered = true) :
    mainAsset attached = "IMPLEMENT_MAIN_ASSET" ∧ mainAsset powered = "" ∧ fits powered attached = false := by
  cases attached <;> cases powered <;> simp_all [fits, mainAsset]

/-- `fleet.ValidNewAttachment`, the part of B-BR-EMP-325 that is a function. -/
def canAttach (p : Period) (now : Int) : Bool :=
  !(!(p.stop.all fun e => decide (p.start ≤ e)) || p.stop == some p.start || decide (p.start < now))

theorem an_attachment_starts_now_or_later_and_has_a_duration (p : Period) (now : Int) (h : canAttach p now = true) :
    now ≤ p.start ∧ ∀ e, p.stop = some e → p.start < e := by
  cases s : p.stop with
  | none => simp [canAttach, s] at h; simp [h]
  | some e =>
    simp only [canAttach, s, Option.all_some, Bool.not_or, Bool.not_not, Bool.and_eq_true, decide_eq_true_eq,
      Bool.not_eq_true', beq_eq_false_iff_ne, ne_eq, Option.some.injEq, decide_eq_false_iff_not, Int.not_lt] at h
    refine ⟨h.2, fun x same => ?_⟩
    simp only [Option.some.injEq] at same
    omega

inductive Answer | ended | invalid | detached (p : Period)
  deriving DecidableEq

/-- `fleet.DetachAt`: `stated` is the end that the command names, if any. -/
def detach (p : Period) (stated : Option Int) (now : Int) : Answer :=
  if p.stop.any (fun e => decide (e < p.start)) = true then .invalid
  else if p.phase now = .ended then .ended
  else match stated with
    | none => match p.endAt now with | some q => .detached q | none => .ended
    | some e => if e < p.start ∨ e < now ∨ p.stop.any (fun planned => decide (planned < e)) = true then .invalid
      else .detached ⟨p.start, some e⟩

/-- A detach keeps the start. The end is never before the start, never in the past and never after a planned end; a
stated end is taken as it is, and without one it is this instant, or the start of what has not begun. -/
@[rule "B-BR-EMP-326"]
theorem a_detach_ends_the_period_never_before_it_began (p q : Period) (stated : Option Int) (now : Int)
    (h : detach p stated now = .detached q) :
    ∃ e, q = ⟨p.start, some e⟩ ∧ p.start ≤ e ∧ now ≤ e ∧ (∀ planned, p.stop = some planned → e ≤ planned) ∧
      (∀ s, stated = some s → e = s) ∧ (stated = none → e = max now p.start) := by
  unfold detach at h
  split at h
  · simp at h
  rename_i straight
  split at h
  · simp at h
  rename_i going
  cases stated with
  | none =>
    simp only [Period.endAt, going, ite_false, Answer.detached.injEq] at h
    refine ⟨max now p.start, h.symm, by omega, by omega, fun planned is => ?_, by simp, fun _ => rfl⟩
    simp only [Period.phase, is, Option.some.injEq, Option.any_some, decide_eq_true_eq] at going
    split at going
    · simp at going
    · simp only [is, Option.any_some, decide_eq_true_eq] at straight; omega
  | some e =>
    simp only at h
    split at h
    · simp at h
    · rename_i fine
      simp only [not_or, Int.not_lt, Bool.not_eq_true, Option.any_eq_false, decide_eq_false_iff_not] at fine
      simp only [Answer.detached.injEq] at h
      exact ⟨e, h.symm, fine.1, fine.2.1, fun planned is => by have := fine.2.2 planned is; omega,
        fun s is => by simpa using is, by simp⟩

/-- What was attached until then stays attached until then; from the end on, nothing is. -/
@[rule "B-BR-EMP-326"]
theorem a_detach_never_rewrites_what_was (p q : Period) (stated : Option Int) (now at_ : Int)
    (h : detach p stated now = .detached q) :
    (at_ < now → q.holds at_ = p.holds at_) ∧ (q.holds at_ = true → p.holds at_ = true) := by
  obtain ⟨e, is, after, later, planned, _⟩ := a_detach_ends_the_period_never_before_it_began p q stated now h
  subst is
  cases s : p.stop with
  | none =>
    simp only [Period.holds, s, Option.all_some, Option.all_none, Bool.and_true]
    refine ⟨fun lt => ?_, fun both => ?_⟩
    · have : decide (at_ < e) = true := by simp; omega
      rw [this, Bool.and_true]
    · simp only [Bool.and_eq_true] at both; exact both.1
  | some f =>
    have := planned f s
    simp only [Period.holds, s, Option.all_some]
    refine ⟨fun lt => ?_, fun both => ?_⟩
    · have a : decide (at_ < e) = true := by simp; omega
      have b : decide (at_ < f) = true := by simp; omega
      rw [a, b]
    · simp only [Bool.and_eq_true, decide_eq_true_eq] at both ⊢; omega

/-- An attachment that is over stays as it is, and a wrong stated end changes nothing. -/
@[rule "B-BR-EMP-326"]
theorem an_ended_attachment_and_a_wrong_end_are_refused (p : Period) (stated : Option Int) (now : Int)
    (order : ∀ e, p.stop = some e → p.start ≤ e) :
    (detach p stated now = .ended ↔ p.phase now = .ended) ∧
    (detach p stated now = .invalid ↔ p.phase now ≠ .ended ∧ ∃ e, stated = some e ∧
      (e < p.start ∨ e < now ∨ ∃ planned, p.stop = some planned ∧ planned < e)) := by
  have straight : ¬p.stop.any (fun e => decide (e < p.start)) = true := by
    simp only [Option.any_eq_true, decide_eq_true_eq, not_exists, not_and]
    intro e is; have := order e is; omega
  unfold detach
  rw [ite_eq_right straight]
  by_cases over : p.phase now = .ended
  · simp [over]
  · rw [ite_eq_right over]
    cases stated with
    | none => simp [Period.endAt, over]
    | some e =>
      simp only [over, iff_false, ne_eq, not_false_eq_true, true_and, Option.some.injEq, exists_eq_left']
      constructor
      · split <;> simp
      · simp only [Option.any_eq_true, decide_eq_true_eq]
        split
        · rename_i bad; simpa using bad
        · rename_i fine; simpa using fine

/-! ### Cases for the code -/

def answerJson : Answer → Json
  | .ended => Json.mkObj [("answer", "ENDED"), ("period", Json.null)]
  | .invalid => Json.mkObj [("answer", "INVALID"), ("period", Json.null)]
  | .detached p => Json.mkObj [("answer", ""), ("period", p.json)]

def kindCases : Array Json := (Kind.all.flatMap fun a => Kind.all.map fun b =>
  vector (Json.mkObj [("implement", a.code), ("powered", b.code)])
    (Json.mkObj [("fits", fits a b), ("main", mainAsset a)])).toArray

def periods : List Period := [⟨-30, none⟩, ⟨-30, some 40⟩, ⟨-30, some (-10)⟩, ⟨-30, some 0⟩, ⟨-30, some 1⟩, ⟨0, none⟩,
  ⟨0, some 90⟩, ⟨30, none⟩, ⟨30, some 90⟩, ⟨30, some 30⟩, ⟨-30, some (-30)⟩, ⟨1, none⟩, ⟨-1, some 5⟩, ⟨30, some 29⟩]

def attachCases : Array Json := (periods.map fun p =>
  vector (Json.mkObj [("period", p.json), ("now", toJson (0 : Int))]) (canAttach p 0)).toArray

def detachCases : Array Json := (periods.flatMap fun p =>
  [none, some (-31), some (-1), some 0, some 1, some 29, some 30, some 31, some 40, some 41, some 90, some 91].map
    fun stated => vector (Json.mkObj [("period", p.json), ("stated", optional stated), ("now", toJson (0 : Int))])
      (answerJson (detach p stated 0))).toArray

def vectors : List Vectors :=
  [⟨"emp3/attachment-kinds", ["B-BR-EMP-325", "B-BR-EMP-328"], kindCases⟩,
   ⟨"emp3/attachment-start", ["B-BR-EMP-325"], attachCases⟩,
   ⟨"emp3/attachment-detach", ["B-BR-EMP-326"], detachCases⟩]

end Abastevo.Emp3Attachment

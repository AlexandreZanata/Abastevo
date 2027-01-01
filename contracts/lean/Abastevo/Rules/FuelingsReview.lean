import Abastevo.Kernel.Contract

/-! Fuelings: warnings, suspected duplicates, decisions and history (`docs/enterprise/modules/fuelings.md`). -/

namespace Abastevo.FuelingsReview

open Lean

/-- The review states, and what the amendment rules add after an approval. -/
inductive State | draft | submitted | inReview | approved | returned | rejected | cancelled | voided
  deriving DecidableEq, Repr

namespace State
def all : List State := [draft, submitted, inReview, approved, returned, rejected, cancelled, voided]
def code : State → String
  | draft => "DRAFT" | submitted => "SUBMITTED" | inReview => "IN_REVIEW" | approved => "APPROVED"
  | returned => "RETURNED" | rejected => "REJECTED" | cancelled => "CANCELLED" | voided => "VOIDED"
end State

inductive Kind | submit | cancel | resubmit | «open» | approve | «return» | reject | amend | void
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [submit, cancel, resubmit, «open», approve, «return», reject, amend, void]
def code : Kind → String
  | submit => "SUBMIT" | cancel => "CANCEL" | resubmit => "RESUBMIT" | «open» => "OPEN" | approve => "APPROVE"
  | «return» => "RETURN" | reject => "REJECT" | amend => "AMEND" | void => "VOID"
/-- The commands of a reviewer. -/
def ofReviewer : Kind → Bool | «open» | approve | «return» | reject => true | _ => false
end Kind

/-- `review.transitions`: decisions exist only while the review is open. -/
def next : State → Kind → Option State
  | .draft, .submit => some .submitted
  | .draft, .cancel | .submitted, .cancel | .returned, .cancel => some .cancelled
  | .submitted, .«open» => some .inReview
  | .inReview, .approve => some .approved
  | .inReview, .«return» => some .returned
  | .inReview, .reject => some .rejected
  | .returned, .resubmit => some .submitted
  | _, _ => none

/-- A written text: nothing, only spaces, words, or more than the limit. -/
inductive Text | empty | blank | said | long
  deriving DecidableEq, Repr

def Text.text : Text → String
  | empty => "" | blank => "  " | said => "Receipt checked" | long => "".pushn 'a' 281

/-- Every warning has its own note and there is no other: `checkNotes`. -/
def noted (warnings : List String) (notes : List (String × Text)) : Bool :=
  decide (notes.length = warnings.length) && warnings.all fun w => decide (notes.lookup w = some .said)

inductive Who | someoneElse | author | responsible
  deriving DecidableEq, Repr

def Who.code : Who → String | someoneElse => "OTHER" | author => "AUTHOR" | responsible => "RESPONSIBLE"

/-- One decision over the record on screen: what `ApplyReview` receives. -/
structure Decision where
  state : State := .inReview
  /-- An approved proposal was the last entry. -/
  amended : Bool := false
  /-- The reviewer read the last version. -/
  current : Bool := true
  kind : Kind := .approve
  reason : Text := .empty
  who : Who := .someoneElse
  permitted : Bool := true
  warnings : List String := []
  notes : List (String × Text) := []
  suspected : Bool := false
  tankGiven : Bool := false
  deriving DecidableEq

inductive Answer | invalid | unavailable | conflict | reasonRequired | forbidden | self | transition | duplicate | notes
  | done (s : State)
  deriving DecidableEq, Repr

/-- What is wrong with the reason of a reviewer's command. -/
def reasonProblem (k : Kind) (r : Text) : Option Answer :=
  match k with
  | .«return» | .reject => match r with | .long => some .invalid | .said => none | _ => some .reasonRequired
  | .approve => match r with | .empty | .said => none | _ => some .invalid
  | _ => match r with | .empty => none | _ => some .invalid

/-- `application.ApplyReview`. -/
def decision (d : Decision) : Answer :=
  if d.kind.ofReviewer = false ∨ decide (d.kind = .reject) ≠ d.tankGiven ∨
      (d.kind ≠ .approve ∧ d.notes ≠ []) then .invalid
  else if d.state = .draft then .unavailable
  else if d.state = .voided ∨ d.amended = true then .conflict
  else if d.current = false then .conflict
  else match reasonProblem d.kind d.reason with
    | some problem => problem
    | none =>
      if d.permitted = false then .forbidden
      else if d.who ≠ .someoneElse then .self
      else match next d.state d.kind with
        | none => .transition
        | some s =>
          if d.kind = .approve ∧ d.suspected = true then .duplicate
          else if d.kind = .approve ∧ noted d.warnings d.notes = false then .notes
          else .done s

theorem a_reason_problem_is_no_decision (k : Kind) (r : Text) (s : State) : reasonProblem k r ≠ some (.done s) := by
  cases k <;> cases r <;> simp [reasonProblem]

/-- Everything that an accepted decision went through. -/
theorem accepted (d : Decision) (s : State) (h : decision d = .done s) :
    d.kind.ofReviewer = true ∧ d.current = true ∧ d.permitted = true ∧ d.who = .someoneElse ∧
      next d.state d.kind = some s ∧ (d.kind = .approve → d.suspected = false ∧ noted d.warnings d.notes = true) := by
  unfold decision at h
  split at h
  · simp at h
  · rename_i command
    split at h
    · simp at h
    · split at h
      · simp at h
      · split at h
        · simp at h
        · rename_i current
          split at h
          · rename_i problem said
            exact absurd (h ▸ said) (a_reason_problem_is_no_decision _ _ _)
          · split at h
            · simp at h
            · rename_i permitted
              split at h
              · simp at h
              · rename_i who
                split at h
                · simp at h
                · rename_i step
                  split at h
                  · simp at h
                  · rename_i suspected
                    split at h
                    · simp at h
                    · rename_i answered
                      simp at h; subst h
                      refine ⟨by simp_all, by simp_all, by simp_all, by simp_all, step, fun k =>
                        ⟨by simp_all, by simp_all⟩⟩

theorem only_an_approval_approves (d : Decision) (h : decision d = .done .approved) : d.kind = .approve := by
  have step := (accepted d _ h).2.2.2.2.1
  revert step
  cases d.state <;> cases d.kind <;> simp [next]

/-- Whoever wrote or drove the fueling decides nothing about it, and neither does a member without the right or
one who saw an older version. -/
@[rule "BR-FUEL-021"]
theorem the_reviewer_is_another_person (d : Decision) (s : State) (h : decision d = .done s) :
    d.who = .someoneElse ∧ d.permitted = true ∧ d.current = true :=
  have a := accepted d s h
  ⟨a.2.2.2.1, a.2.2.1, a.2.1⟩

/-- A decision takes an open review to its end, or opens one that was sent. Nothing leaves a terminal state. -/
@[rule "BR-FUEL-021"]
theorem only_an_open_review_is_decided (d : Decision) (s : State) (h : decision d = .done s) :
    (d.state = .submitted ∧ s = .inReview) ∨
      (d.state = .inReview ∧ (s = .approved ∨ s = .returned ∨ s = .rejected)) := by
  obtain ⟨command, _, _, _, step, _⟩ := accepted d s h
  revert command step
  cases d.state <;> cases d.kind <;> simp [next, Kind.ofReviewer] <;> intro e <;> simp [← e]

/-- An approval answers every warning, each with its own note that says something. -/
@[rule "BR-FUEL-017"]
theorem an_approval_answers_every_warning (d : Decision) (h : decision d = .done .approved) :
    d.notes.length = d.warnings.length ∧ ∀ w ∈ d.warnings, d.notes.lookup w = some .said := by
  have answered := ((accepted d _ h).2.2.2.2.2 (only_an_approval_approves d h)).2
  simpa [noted] using answered

/-- A warning stops an approval only: the record is opened, returned and refused as without it. -/
@[rule "BR-FUEL-017"]
theorem a_warning_stops_nothing_but_an_approval (d : Decision) (warnings : List String) (h : d.kind ≠ .approve) :
    decision { d with warnings } = decision d := by simp [decision, h]

/-- While a suspicion waits, the fueling cannot be approved, whatever the reviewer writes. -/
@[rule "BR-FUEL-020"]
theorem a_suspected_fueling_is_not_approved (d : Decision) (h : d.suspected = true) : decision d ≠ .done .approved := by
  intro a
  have clear := ((accepted d _ a).2.2.2.2.2 (only_an_approval_approves d a)).1
  simp [h] at clear

/-- The same reviewer may still return or refuse it. -/
@[rule "BR-FUEL-020"]
theorem a_suspicion_stops_nothing_but_an_approval (d : Decision) (suspected : Bool) (h : d.kind ≠ .approve) :
    decision { d with suspected } = decision d := by simp [decision, h]

/-! ### Both are valid (BR-FUEL-020) -/

/-- Another fueling that looks alike, at the version that the reviewer compared. -/
structure Pair where
  other : String
  revision : Nat
  decided : Bool

structure KeepBoth where
  current : Bool := true
  other : String := "other"
  otherRevision : Nat := 1
  reason : Text := .said
  opened : Who := .someoneElse
  compared : Who := .someoneElse
  permitted : Bool := true
  pairs : List Pair

/-- `application.CheckKeepBoth`. `this` is the record on screen; `none` accepts. -/
def keepBoth (k : KeepBoth) : Option Answer :=
  if k.otherRevision = 0 ∨ k.other = "" ∨ k.other = "this" then some .invalid
  else if k.reason ≠ .said then some .reasonRequired
  else if k.permitted = false then some .forbidden
  else if k.opened ≠ .someoneElse ∨ k.compared ≠ .someoneElse then some .self
  else if k.current = false then some .conflict
  else if k.pairs.any fun p => decide (p.other = k.other ∧ p.revision = k.otherRevision ∧ p.decided = false) then none
  else some .conflict

/-- Only a person apart from both records keeps them, with a reason, and only for the versions compared. -/
@[rule "BR-FUEL-020"]
theorem keeping_both_needs_a_reason_and_another_person (k : KeepBoth) (h : keepBoth k = none) :
    k.reason = .said ∧ k.opened = .someoneElse ∧ k.compared = .someoneElse ∧ k.other ≠ "this" ∧
      ∃ p ∈ k.pairs, p.other = k.other ∧ p.revision = k.otherRevision ∧ p.decided = false := by
  unfold keepBoth at h
  repeat' split at h
  all_goals simp_all

/-! ### History of an approved fueling (BR-FUEL-023) -/

structure Entry where
  kind : Kind
  revision : Nat
  state : State
  deriving DecidableEq

structure Standing where
  revision : Nat := 1
  state : State := .draft
  /-- The review ended and only the amendment rules follow. -/
  after : Bool := false
  deriving DecidableEq

/-- One stored entry: `review.Replay`, and then what `Standing` accepts after an approval. -/
def read (s : Standing) (e : Entry) : Option Standing :=
  match e.kind with
  | .void => if s.state = .approved then some { s with state := .voided, after := true } else none
  | .amend =>
    if s.state = .approved ∧ e.revision = s.revision + 1 ∧ e.state = .approved then
      some { s with revision := s.revision + 1, after := true }
    else none
  | k =>
    if s.after then none else
      let revision := if k = .resubmit then s.revision + 1 else s.revision
      match next s.state k with
      | some t => if e.state = t ∧ e.revision = revision then some { s with revision, state := t } else none
      | none => none

/-- `application.Standing`: the version in force of a stored history, or none when it cannot be true. -/
def standing (history : List Entry) : Option Standing :=
  if history = [] then none else history.foldlM read {}

theorem standing_append (history : List Entry) (e : Entry) (s : Standing) (h : standing history = some s) :
    standing (history ++ [e]) = read s e := by
  unfold standing at *
  split at h
  · simp at h
  · simp [List.foldlM_append, h]

/-- After the approval a change is an amendment, which is a new approved version, and a removal is a void. -/
@[rule "BR-FUEL-023"]
theorem an_approved_fueling_changes_by_amendment_or_void (history : List Entry) (e : Entry) (s t : Standing)
    (h : standing history = some s) (a : s.state = .approved) (k : standing (history ++ [e]) = some t) :
    (e.kind = .amend ∧ t.state = .approved ∧ t.revision = s.revision + 1) ∨
      (e.kind = .void ∧ t.state = .voided ∧ t.revision = s.revision) := by
  rw [standing_append history e s h] at k
  unfold read at k
  split at k
  · rename_i v
    simp [a] at k; subst k; exact .inr ⟨v, rfl, rfl⟩
  · rename_i v
    split at k
    · simp at k; subst k; exact .inl ⟨v, a, rfl⟩
    · simp at k
  · rename_i kind _ _
    split at k
    · simp at k
    · simp only [a] at k
      cases kind <;> simp [next] at k

/-- A voided fueling, and a refused or cancelled one, takes no other entry. -/
@[rule "BR-FUEL-023"]
theorem an_ended_fueling_takes_no_other_entry (history : List Entry) (e : Entry) (s : Standing)
    (h : standing history = some s) (a : s.state = .voided ∨ s.state = .rejected ∨ s.state = .cancelled) :
    standing (history ++ [e]) = none := by
  rw [standing_append history e s h]
  obtain ⟨kind, revision, state⟩ := e
  rcases a with a | a | a <;> cases kind <;> simp [read, a, next]

/-- The revision never goes back, so an earlier version is never put in the place of a later one. -/
@[rule "BR-FUEL-023"]
theorem a_revision_never_goes_back (history : List Entry) (e : Entry) (s t : Standing)
    (h : standing history = some s) (k : standing (history ++ [e]) = some t) : s.revision ≤ t.revision := by
  rw [standing_append history e s h] at k
  obtain ⟨kind, revision, state⟩ := e
  cases kind <;> simp only [read, reduceCtorEq, ite_true, ite_false] at k
  all_goals repeat' split at k
  all_goals first | (simp at k; done) | skip
  all_goals simp only [Option.some.injEq] at k
  all_goals subst k
  all_goals simp

/-! ### Cases for the code -/

def Answer.json : Answer → Json
  | invalid => "INVALID" | unavailable => "UNAVAILABLE" | conflict => "CONFLICT" | reasonRequired => "REASON_REQUIRED"
  | forbidden => "FORBIDDEN" | self => "SELF_APPROVAL" | transition => "TRANSITION" | duplicate => "DUPLICATE"
  | notes => "NOTES" | done s => s.code

def decisionCases : Array Json :=
  let two := ["OVER_CAPACITY", "LATE_ENTRY"]
  let good : List (String × Text) := [("OVER_CAPACITY", .said), ("LATE_ENTRY", .said)]
  let given (k : Kind) : Decision :=
    { kind := k, tankGiven := decide (k = .reject), reason := if k = .reject ∨ k = .«return» then .said else .empty }
  let list : List Decision :=
    (State.all.flatMap fun state => Kind.all.flatMap fun k =>
      [{ given k with state }, { given k with state, suspected := true }]) ++
    (Kind.all.map fun k => { given k with state := .approved, amended := true }) ++
    (Kind.all.flatMap fun k => [{ given k with current := false }, { given k with permitted := false },
      { given k with who := .author }, { given k with who := .responsible }, { given k with warnings := two },
      { given k with tankGiven := true }, { given k with tankGiven := false }, { given k with notes := good }]) ++
    ([Kind.«open», .approve, .«return», .reject].flatMap fun k => [Text.empty, .blank, .said, .long].map fun reason =>
      { given k with reason, state := if k = .«open» then .submitted else .inReview }) ++
    (([(two, good), (two, []), (two, good.take 1), (two, [("OVER_CAPACITY", .said), ("LATE_ENTRY", .blank)]),
      (two, [("OVER_CAPACITY", .said), ("LATE_ENTRY", .long)]), (two, [("OVER_CAPACITY", .said), ("OTHER", .said)]),
      (two.take 1, good.take 1), (two.take 1, good), ([], good.take 1), ([], []), (two, good.reverse),
      (two ++ ["PRODUCT_NOT_ACCEPTED"], good)] : List (List String × List (String × Text))).flatMap
        fun (warnings, notes) =>
        [({ warnings, notes } : Decision), { warnings, notes, suspected := true }])
  (list.eraseDups.map fun d => vector
    (Json.mkObj [("state", d.state.code), ("amended", d.amended), ("current", d.current), ("kind", d.kind.code),
      ("reason", d.reason.text), ("who", d.who.code), ("permitted", d.permitted), ("suspected", d.suspected),
      ("tankGiven", d.tankGiven), ("warnings", Json.arr (d.warnings.map Json.str).toArray),
      ("notes", Json.mkObj (d.notes.map fun n => (n.1, Json.str n.2.text)))])
    (decision d).json).toArray

def keepCases : Array Json :=
  let pairs : List Pair := [⟨"other", 1, false⟩, ⟨"decided", 1, true⟩, ⟨"later", 2, false⟩]
  let list : List KeepBoth :=
    (["other", "decided", "later", "stranger", "this", ""].flatMap fun other =>
      [0, 1, 2].map fun (otherRevision : Nat) =>
      { other, otherRevision, pairs }) ++
    ([Text.empty, .blank, .said, .long].map fun reason => { reason, pairs }) ++
    ([Who.someoneElse, .author, .responsible].flatMap fun opened =>
      [Who.someoneElse, .author, .responsible].map fun compared =>
      { opened, compared, pairs }) ++
    [{ current := false, pairs }, { permitted := false, pairs }, { pairs := [] }]
  (list.map fun k => vector
    (Json.mkObj [("current", k.current), ("other", k.other), ("otherRevision", k.otherRevision),
      ("reason", k.reason.text),
      ("opened", k.opened.code), ("compared", k.compared.code), ("permitted", k.permitted),
      ("pairs", Json.arr (k.pairs.map fun p => Json.mkObj [("other", p.other), ("revision", p.revision),
        ("decided", p.decided)]).toArray)])
    (match keepBoth k with | none => Json.str "KEPT" | some a => a.json)).toArray

/-- Stored histories: the ones that the product writes, and each of them with one more entry. -/
def histories : List (List Entry) :=
  let e (kind : Kind) (revision : Nat) (state : State) : Entry := ⟨kind, revision, state⟩
  let sent := [e .submit 1 .submitted]
  let opened := sent ++ [e .«open» 1 .inReview]
  let returned := opened ++ [e .«return» 1 .returned]
  let again := returned ++ [e .resubmit 2 .submitted, e .«open» 2 .inReview, e .approve 2 .approved]
  let approved := opened ++ [e .approve 1 .approved]
  let amended := approved ++ [e .amend 2 .approved]
  let bases := [[], sent, opened, returned, again, approved, amended, amended ++ [e .amend 3 .approved],
    approved ++ [e .void 1 .voided], amended ++ [e .void 2 .voided], opened ++ [e .reject 1 .rejected], sent ++
      [e .cancel 1 .cancelled]]
  let more := [e .submit 1 .submitted, e .«open» 1 .inReview, e .«open» 2 .inReview, e .approve 1 .approved,
    e .approve 2 .approved, e .approve 1 .rejected, e .«return» 1 .returned,
    e .reject 1 .rejected, e .resubmit 2 .submitted,
      e .resubmit 1 .submitted,
    e .cancel 1 .cancelled, e .amend 1 .approved, e .amend 2 .approved, e .amend 3 .approved, e .amend 4 .approved,
    e .amend 2 .submitted, e .void 1 .voided, e .void 2 .voided]
  bases ++ bases.flatMap fun b => more.map fun x => b ++ [x]

def historyCases : Array Json :=
  (histories.map fun h => vector
    (Json.arr (h.map fun e => Json.mkObj [("kind", e.kind.code), ("revision", e.revision),
      ("state", e.state.code)]).toArray)
    (match standing h with
      | none => Json.mkObj [("broken", true)]
      | some s => Json.mkObj [("revision", s.revision), ("state", s.state.code)])).toArray

def vectors : List Vectors :=
  [ ⟨"fuelings/review-decision", ["BR-FUEL-017", "BR-FUEL-020", "BR-FUEL-021"], decisionCases⟩,
    ⟨"fuelings/keep-both", ["BR-FUEL-020"], keepCases⟩,
    ⟨"fuelings/history", ["BR-FUEL-023"], historyCases⟩ ]

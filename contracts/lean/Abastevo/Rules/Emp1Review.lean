import Abastevo.Kernel.Contract

/-! The review of one company record: states, revisions, people and reasons
(`docs/enterprise/contract.md`, B-BR-EMP-175 to 179). -/

namespace Abastevo.Emp1Review

open Lean

inductive State | draft | submitted | inReview | approved | returned | rejected | cancelled
  deriving DecidableEq, Repr

namespace State
def all : List State := [.draft, .submitted, .inReview, .approved, .returned, .rejected, .cancelled]
def code : State → String
  | draft => "DRAFT" | submitted => "SUBMITTED" | inReview => "IN_REVIEW" | approved => "APPROVED"
  | returned => "RETURNED" | rejected => "REJECTED" | cancelled => "CANCELLED"
def final : State → Bool | approved | rejected | cancelled => true | _ => false
end State

inductive Kind | submit | cancel | resubmit | openCase | approve | sendBack | reject
  deriving DecidableEq, Repr

/-- Whether a command carries a reason. -/
inductive Policy | none | optional | required
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [.submit, .cancel, .resubmit, .openCase, .approve, .sendBack, .reject]
def code : Kind → String
  | submit => "SUBMIT" | cancel => "CANCEL" | resubmit => "RESUBMIT" | openCase => "OPEN" | approve => "APPROVE"
  | sendBack => "RETURN" | reject => "REJECT"
/-- The commands of the author; the others are of a reviewer. -/
def ofAuthor : Kind → Bool | submit | cancel | resubmit => true | _ => false
def policy : Kind → Policy
  | sendBack | reject => .required | cancel | approve => .optional | _ => .none
end Kind

/-- What matters of one character of a reason. -/
inductive Mark | letter | wide | space | control | broken
  deriving DecidableEq, Repr

def Mark.code : Mark → String
  | letter => "LETTER" | wide => "WIDE" | space => "SPACE" | control => "CONTROL" | broken => "BROKEN"

abbrev Text := List Mark

namespace Text
def clean (t : Text) : Bool := !t.any fun m => m == .control || m == .broken
def says (t : Text) : Bool := t.any fun m => m == .letter || m == .wide
end Text

def longest : Nat := 280

inductive Error | invalid | reasonRequired | forbidden | selfApproval | conflict | invalidTransition
  deriving DecidableEq, Repr

def Error.code : Error → String
  | invalid => "INVALID" | reasonRequired => "REASON_REQUIRED" | forbidden => "FORBIDDEN"
  | selfApproval => "SELF_APPROVAL" | conflict => "CONFLICT" | invalidTransition => "INVALID_TRANSITION"

/-- `checkReason`. -/
def reasonError (policy : Policy) (t : Text) : Option Error :=
  if !t.clean || decide (longest < t.length) then some .invalid
  else match policy with
    | .required => if t.says then none else some .reasonRequired
    | .optional => if t = [] || t.says then none else some .invalid
    | .none => if t = [] then none else some .invalid

/-- A person is every identifier that the company knows of them. Zero stands for an identifier that is none. -/
structure Person where
  accounts : List Nat := []
  memberships : List Nat := []
  employees : List Nat := []
  deriving Repr

namespace Person
def ids (p : Person) : List Nat := p.accounts ++ p.memberships ++ p.employees
def valid (p : Person) : Bool := !p.ids.isEmpty && !p.ids.contains 0
/-- Whatever the kind of the two identifiers. -/
def same (a b : Person) : Bool := a.ids.any b.ids.contains
end Person

structure Facts where
  actor : Person
  author : Person
  beneficiary : Option Person := none
  permitted : Bool := true
  deriving Repr

namespace Facts
def valid (f : Facts) : Bool :=
  f.actor.valid && f.author.valid && (match f.beneficiary with | none => true | some b => b.valid)
/-- The person who acts wrote the record, or is paid by it. -/
def partOf (f : Facts) : Bool :=
  f.actor.same f.author || (match f.beneficiary with | none => false | some b => f.actor.same b)
end Facts

structure Command where
  kind : Kind
  revision : Nat
  reason : Text := []
  deriving Repr

structure Entry where
  kind : Kind
  revision : Nat
  state : State
  reason : Text := []
  deriving DecidableEq, Repr

structure Case where
  state : State := .draft
  revision : Nat := 1
  history : List Entry := []
  deriving DecidableEq, Repr

/-- The diagram for one level. -/
def next : State → Kind → Option State
  | .draft, .submit | .returned, .resubmit => some .submitted
  | .draft, .cancel | .submitted, .cancel | .returned, .cancel => some .cancelled
  | .submitted, .openCase => some .inReview
  | .inReview, .approve => some .approved
  | .inReview, .sendBack => some .returned
  | .inReview, .reject => some .rejected
  | _, _ => none

def after (kind : Kind) (revision : Nat) : Nat := if kind = .resubmit then revision + 1 else revision

def Case.push (c : Case) (kind : Kind) (state : State) (reason : Text) : Case :=
  ⟨state, after kind c.revision, c.history ++ [⟨kind, after kind c.revision, state, reason⟩]⟩

/-- `Case.Apply`. -/
def apply (c : Case) (cmd : Command) (f : Facts) : Except Error Case :=
  if decide (cmd.revision < 1) || !f.valid then .error .invalid
  else match reasonError cmd.kind.policy cmd.reason with
    | some e => .error e
    | none =>
      if !f.permitted then .error .forbidden
      else if cmd.kind.ofAuthor && !f.actor.same f.author then .error .forbidden
      else if !cmd.kind.ofAuthor && f.partOf then .error .selfApproval
      else if cmd.revision ≠ c.revision then .error .conflict
      else match next c.state cmd.kind with
        | none => .error .invalidTransition
        | some state => .ok (c.push cmd.kind state cmd.reason)

/-- Any requests, from anybody: the refused ones leave the case as it is. -/
def run (requests : List (Command × Facts)) (c : Case) : Case :=
  requests.foldl (fun c r => match apply c r.1 r.2 with | .ok c' => c' | .error _ => c) c

/-- `Replay`: a kept history is believed only if every step could have happened. -/
def replayFrom (c : Case) : List Entry → Option Case
  | [] => some c
  | e :: rest =>
    if reasonError e.kind.policy e.reason ≠ none then none
    else match next c.state e.kind with
      | none => none
      | some state =>
        if state = e.state ∧ after e.kind c.revision = e.revision then replayFrom (c.push e.kind state e.reason) rest
        else none

def replay (history : List Entry) : Option Case := replayFrom {} history

/-! ### What an accepted command says -/

theorem accepted {c c' : Case} {cmd : Command} {f : Facts} (h : apply c cmd f = .ok c') :
    reasonError cmd.kind.policy cmd.reason = none ∧ f.permitted = true
      ∧ (cmd.kind.ofAuthor = true → f.actor.same f.author = true) ∧ (cmd.kind.ofAuthor = false → f.partOf = false)
      ∧ cmd.revision = c.revision
      ∧ ∃ state, next c.state cmd.kind = some state ∧ c' = c.push cmd.kind state cmd.reason := by
  unfold apply at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i reason
      split at h
      · simp at h
      · rename_i permitted
        split at h
        · simp at h
        · rename_i author
          split at h
          · simp at h
          · rename_i reviewer
            split at h
            · simp at h
            · rename_i revision
              split at h
              · simp at h
              · rename_i state move
                refine ⟨reason, by simpa using permitted, fun a => ?_, fun a => ?_, by simpa using revision, state,
                  move, ?_⟩
                · simpa [a] using author
                · simpa [a] using reviewer
                · simpa using h.symm

/-- Every case that requests can make from a new one. -/
inductive Reached : Case → Prop
  | new : Reached {}
  | step {c c' : Case} {cmd : Command} {f : Facts} : Reached c → apply c cmd f = .ok c' → Reached c'

theorem run_reached (requests : List (Command × Facts)) (c : Case) (h : Reached c) : Reached (run requests c) := by
  induction requests generalizing c with
  | nil => exact h
  | cons r rest ih =>
    simp only [run, List.foldl_cons] at ih ⊢
    split
    · rename_i c' ok; exact ih c' (.step h ok)
    · exact ih c h

theorem final_has_no_next (s : State) (k : Kind) (h : s.final = true) : next s k = none := by
  cases s <;> simp [State.final] at h <;> cases k <;> rfl

/-- Nothing leaves an approved, a rejected or a cancelled record, whoever asks and however often. -/
@[rule "B-BR-EMP-175"]
theorem a_final_case_never_changes (requests : List (Command × Facts)) (c : Case) (h : c.state.final = true) :
    run requests c = c := by
  induction requests with
  | nil => rfl
  | cons r rest ih =>
    simp only [run, List.foldl_cons] at ih ⊢
    split
    · rename_i c' ok
      obtain ⟨_, _, _, _, _, s, move, _⟩ := accepted ok
      simp [final_has_no_next c.state r.1.kind h] at move
    · exact ih

theorem replayFrom_append (c : Case) (a b : List Entry) :
    replayFrom c (a ++ b) = (replayFrom c a).bind fun c' => replayFrom c' b := by
  induction a generalizing c with
  | nil => rfl
  | cons e rest ih =>
    simp only [List.cons_append, replayFrom]
    split
    · rfl
    · split
      · rfl
      · split
        · exact ih _
        · rfl

/-- A case is the fold of its history: reading it back gives the same state, the same revision and the same entries. -/
@[rule "B-BR-EMP-175" "B-BR-EMP-176"]
theorem the_history_gives_the_case_back (c : Case) (h : Reached c) : replay c.history = some c := by
  induction h with
  | new => rfl
  | step _ ok ih =>
    obtain ⟨reason, _, _, _, _, state, move, eq⟩ := accepted ok
    subst eq
    unfold replay at ih ⊢
    simp [Case.push, replayFrom_append, ih, replayFrom, reason, move]

/-- The step before an approval is the opening of the same revision by a reviewer. -/
def openedBeforeApproval (c : Case) : Prop :=
  (c.state = .inReview → ∃ old r, c.history = old ++ [⟨.openCase, c.revision, .inReview, r⟩])
    ∧ (c.state = .approved → ∃ old r r', c.history =
        old ++ [⟨.openCase, c.revision, .inReview, r⟩, ⟨.approve, c.revision, .approved, r'⟩])

theorem push_keeps_opened (c : Case) (kind : Kind) (state : State) (reason : Text)
    (move : next c.state kind = some state) (h : openedBeforeApproval c) :
    openedBeforeApproval (c.push kind state reason) := by
  constructor
  · intro s
    simp only [Case.push] at s ⊢
    subst s
    have k : kind = .openCase := by
      revert move; cases c.state <;> cases kind <;> simp [next]
    subst k
    exact ⟨c.history, reason, rfl⟩
  · intro s
    simp only [Case.push] at s ⊢
    subst s
    have k : kind = .approve ∧ c.state = .inReview := by
      revert move; cases c.state <;> cases kind <;> simp [next]
    obtain ⟨rfl, before⟩ := k
    obtain ⟨old, r, eq⟩ := h.1 before
    exact ⟨old, r, reason, by simp [eq, after]⟩

/-- No record is approved without its server path: the entry before the approval opens the same revision. -/
@[rule "B-BR-EMP-175" "B-BR-EMP-176"]
theorem an_approval_follows_the_opening_of_the_same_revision (history : List Entry) (c : Case)
    (h : replay history = some c) (approved : c.state = .approved) :
    ∃ old r r', history = old ++ [⟨.openCase, c.revision, .inReview, r⟩, ⟨.approve, c.revision, .approved, r'⟩] := by
  have general : ∀ (rest : List Entry) (a b : Case), openedBeforeApproval a → replayFrom a rest = some b →
      openedBeforeApproval b ∧ b.history = a.history ++ rest := by
    intro rest
    induction rest with
    | nil => intro a b s eq; simp [replayFrom] at eq; subst eq; exact ⟨s, by simp⟩
    | cons e rest ih =>
      intro a b s eq
      simp only [replayFrom] at eq
      split at eq
      · simp at eq
      · split at eq
        · simp at eq
        · rename_i state move
          split at eq
          · rename_i same
            have r := ih _ b (push_keeps_opened a e.kind state e.reason move s) eq
            refine ⟨r.1, ?_⟩
            rw [r.2]
            simp [Case.push, same.1, same.2]
          · simp at eq
  have r := general history {} c ⟨by simp, by simp⟩ h
  obtain ⟨old, a, b, eq⟩ := r.1.2 approved
  exact ⟨old, a, b, by simpa [r.2] using eq⟩

/-! ### Revisions -/

/-- A command on a revision that is not the current one changes nothing, whatever else it says. -/
@[rule "B-BR-EMP-176"]
theorem a_stale_command_changes_nothing (c : Case) (cmd : Command) (f : Facts) (h : cmd.revision ≠ c.revision) :
    run [(cmd, f)] c = c := by
  simp only [run, List.foldl_cons, List.foldl_nil]
  split
  · rename_i c' ok; exact absurd (accepted ok).2.2.2.2.1 h
  · rfl

/-- What was written stays: later requests only add entries after it. -/
@[rule "B-BR-EMP-176"]
theorem no_entry_is_changed_or_removed (requests : List (Command × Facts)) (c : Case) :
    c.history <+: (run requests c).history := by
  induction requests generalizing c with
  | nil => exact List.prefix_rfl
  | cons r rest ih =>
    simp only [run, List.foldl_cons] at ih ⊢
    split
    · rename_i c' ok
      obtain ⟨_, _, _, _, _, s, _, eq⟩ := accepted ok
      exact List.IsPrefix.trans (by rw [eq]; exact List.prefix_append _ _) (ih c')
    · exact ih c

/-- The revision counts the resubmissions and nothing else. -/
@[rule "B-BR-EMP-176"]
theorem only_a_resubmission_makes_a_revision (c : Case) (h : Reached c) :
    c.revision = 1 + (c.history.filter fun e => e.kind = .resubmit).length := by
  induction h with
  | new => rfl
  | step _ ok ih =>
    obtain ⟨_, _, _, _, _, s, _, eq⟩ := accepted ok
    subst eq
    simp only [Case.push, after, List.filter_append, List.length_append]
    split <;> rename_i k <;> simp [k, ih] <;> omega

/-- The same command sent again, by anybody, is refused: a repeated answer of the network decides nothing twice. -/
@[rule "B-BR-EMP-176"]
theorem a_repeated_command_changes_nothing (c c' : Case) (cmd : Command) (f f' : Facts)
    (h : apply c cmd f = .ok c') : run [(cmd, f')] c' = c' := by
  obtain ⟨_, _, _, _, rev, s, move, eq⟩ := accepted h
  simp only [run, List.foldl_cons, List.foldl_nil]
  split
  · rename_i c'' ok
    obtain ⟨_, _, _, _, rev', s', move', _⟩ := accepted ok
    subst eq
    simp only [Case.push] at rev' move'
    revert move move' rev'
    cases c.state <;> cases cmd.kind <;> simp [next, after] <;> intro e <;> subst e <;> simp <;> omega
  · rfl

/-! ### People -/

theorem same_of_shared {a b : Person} {id : Nat} (x : id ∈ a.ids) (y : id ∈ b.ids) : a.same b = true := by
  simp only [Person.same, List.any_eq_true]
  exact ⟨id, x, by simpa using y⟩

/-- Who shares one identifier with the author or with the person who is paid never opens, approves, returns or
rejects the record: no permission of theirs changes that. -/
@[rule "B-BR-EMP-177"]
theorem nobody_decides_their_own_record (c c' : Case) (cmd : Command) (f : Facts) (reviewer : cmd.kind.ofAuthor = false)
    (h : apply c cmd f = .ok c') (id : Nat) (mine : id ∈ f.actor.ids) :
    id ∉ f.author.ids ∧ ∀ b, f.beneficiary = some b → id ∉ b.ids := by
  have apart := (accepted h).2.2.2.1 reviewer
  simp only [Facts.partOf, Bool.or_eq_false_iff] at apart
  constructor
  · intro x
    rw [same_of_shared mine x] at apart
    exact absurd apart.1 (by simp)
  · intro b eq x
    have := apart.2
    rw [eq] at this
    simp [same_of_shared mine x] at this

/-- Without the permission nothing is accepted, and nobody submits or cancels the record of somebody else. -/
@[rule "B-BR-EMP-177"]
theorem every_accepted_command_had_its_right (c c' : Case) (cmd : Command) (f : Facts) (h : apply c cmd f = .ok c') :
    f.permitted = true ∧ (cmd.kind.ofAuthor = true → ∃ id, id ∈ f.actor.ids ∧ id ∈ f.author.ids) := by
  obtain ⟨_, permitted, author, _⟩ := accepted h
  refine ⟨permitted, fun a => ?_⟩
  have := author a
  simp only [Person.same, List.any_eq_true] at this
  obtain ⟨id, x, y⟩ := this
  exact ⟨id, x, by simpa using y⟩

/-! ### Reasons -/

theorem reason_ok {p : Policy} {t : Text} (h : reasonError p t = none) :
    t.clean = true ∧ t.length ≤ longest ∧ (p = .required → t.says = true) ∧ (p = .none → t = [])
      ∧ (p = .optional → t ≠ [] → t.says = true) := by
  unfold reasonError at h
  split at h
  · simp at h
  · rename_i ok
    simp only [Bool.or_eq_true, Bool.not_eq_eq_eq_not, Bool.not_true, decide_eq_true_eq, not_or, Bool.not_eq_false,
      Nat.not_lt] at ok
    refine ⟨ok.1, ok.2, ?_, ?_, ?_⟩ <;> intro e <;> subst e <;> simpa using h

/-- Every record that was sent back or rejected says why: the last entry has a text of at most 280 characters, with
no control character, exactly as it was written. -/
@[rule "B-BR-EMP-178"]
theorem a_refused_record_says_why (c : Case) (h : Reached c) (e : Entry) (mem : e ∈ c.history)
    (refused : e.kind = .sendBack ∨ e.kind = .reject) :
    e.reason.says = true ∧ e.reason.clean = true ∧ e.reason.length ≤ longest := by
  induction h with
  | new => simp at mem
  | step _ ok ih =>
    obtain ⟨reason, _, _, _, _, s, _, eq⟩ := accepted ok
    subst eq
    simp only [Case.push, List.mem_append, List.mem_singleton] at mem
    rcases mem with old | new
    · exact ih old
    · subst new
      have r := reason_ok reason
      refine ⟨r.2.2.1 ?_, r.1, r.2.1⟩
      rcases refused with k | k <;> simp only at k <;> rw [k] <;> rfl

/-- Sending, sending again and opening never carry a text that nobody would see. -/
@[rule "B-BR-EMP-178"]
theorem a_step_without_a_decision_has_no_reason (c c' : Case) (cmd : Command) (f : Facts) (h : apply c cmd f = .ok c')
    (k : cmd.kind = .submit ∨ cmd.kind = .resubmit ∨ cmd.kind = .openCase) : cmd.reason = [] := by
  refine (reason_ok (accepted h).1).2.2.2.1 ?_
  rcases k with k | k | k <;> rw [k] <;> rfl

/-! ### What a phone shows -/

inductive Basis | counted | pending | excluded
  deriving DecidableEq, Repr

def Basis.code : Basis → String | counted => "COUNTED" | pending => "PENDING" | excluded => "EXCLUDED"

/-- `State.Basis`. -/
def basis : State → Basis
  | .approved => .counted | .submitted | .inReview => .pending | _ => .excluded

structure Shown where
  state : State
  confirmed : Bool
  ready : Bool
  deriving DecidableEq, Repr

/-- `Present`: the last state that the server confirmed, and the command that waits on the phone. -/
def present (server : Option State) (waiting : Option Kind) : Option Shown :=
  match waiting with
  | some k => if !k.ofAuthor then none else match server with
    | some s => some ⟨s, true, true⟩
    | none => if k = .submit then some ⟨.draft, false, true⟩ else none
  | none => match server with
    | some s => some ⟨s, true, false⟩
    | none => some ⟨.draft, false, false⟩

/-- A phone never shows by itself that a record was sent, opened or approved. -/
@[rule "B-BR-EMP-179"]
theorem the_shown_state_is_the_servers (server : Option State) (waiting : Option Kind) (shown : Shown)
    (h : present server waiting = some shown) :
    (shown.confirmed = true ↔ server = some shown.state) ∧ (shown.confirmed = false → shown.state = .draft)
      ∧ (shown.ready = true → ∃ k, waiting = some k ∧ k.ofAuthor = true) := by
  cases waiting with
  | none => cases server <;> simp_all [present] <;> subst h <;> simp
  | some k =>
    cases server <;> cases k <;> simp_all [present, Kind.ofAuthor] <;> subst h <;> simp

/-- A cost counts only when a reviewer opened and approved the revision that stands. -/
@[rule "B-BR-EMP-179"]
theorem what_counts_was_approved (history : List Entry) (c : Case) (h : replay history = some c)
    (counts : basis c.state = .counted) :
    ∃ old r r', history = old ++ [⟨.openCase, c.revision, .inReview, r⟩, ⟨.approve, c.revision, .approved, r'⟩] := by
  refine an_approval_follows_the_opening_of_the_same_revision history c h ?_
  revert counts; cases c.state <;> simp [basis]

/-! ### Cases for the code -/

/-- A reason in runs, such as 280 letters: `[["LETTER", 280]]`. -/
abbrev Runs := List (Mark × Nat)

def text (runs : Runs) : Text := runs.flatMap fun r => List.replicate r.2 r.1

def runsJson (runs : Runs) : Json := toJson (runs.map fun r => Json.arr #[r.1.code, r.2])

def personJson (p : Person) : Json := Json.mkObj
  [("accounts", toJson p.accounts), ("memberships", toJson p.memberships), ("employees", toJson p.employees)]

def why : Kind → Runs | .sendBack | .reject => [(.letter, 3)] | _ => []

def author : Person := { accounts := [1], memberships := [2], employees := [3] }
def reviewer : Person := { accounts := [11], memberships := [12] }

def right (kind : Kind) : Facts := { actor := if kind.ofAuthor then author else reviewer, author }

/-- Commands that bring a new case to this state, in the first or in the second revision. -/
def path : State → Bool → List Kind
  | .draft, _ => []
  | state, false => rest state
  | state, true => [.submit, .openCase, .sendBack, .resubmit] ++ (rest state).drop 1
where rest : State → List Kind
  | .draft => [] | .submitted => [.submit] | .inReview => [.submit, .openCase]
  | .approved => [.submit, .openCase, .approve] | .returned => [.submit, .openCase, .sendBack]
  | .rejected => [.submit, .openCase, .reject] | .cancelled => [.submit, .cancel]

def walk (kinds : List Kind) : Case :=
  kinds.foldl (fun c k => match apply c ⟨k, c.revision, text (why k)⟩ (right k) with | .ok c' => c' | .error _ => c) {}

def entryJson (e : Entry) : Json := s!"{e.kind.code} {e.revision} {e.state.code} {e.reason.length}"

def reviewCase (kinds : List Kind) (kind : Kind) (revision : Nat) (reason : Runs) (f : Facts) : Json :=
  vector (Json.mkObj [("path", toJson (kinds.map Kind.code)), ("kind", kind.code), ("revision", revision),
      ("reason", runsJson reason), ("actor", personJson f.actor), ("author", personJson f.author),
      ("beneficiary", match f.beneficiary with | none => Json.null | some b => personJson b),
      ("permitted", f.permitted)])
    (match apply (walk kinds) ⟨kind, revision, text reason⟩ f with
      | .error e => Json.mkObj [("error", e.code), ("state", ""), ("revision", 0), ("history", Json.arr #[])]
      | .ok c => Json.mkObj [("error", ""), ("state", c.state.code), ("revision", c.revision),
          ("history", toJson (c.history.map entryJson))])

def ready : Kind → List Kind
  | .submit | .cancel => [] | .resubmit => path .returned false | .openCase => path .submitted false
  | _ => path .inReview false

def reviewCases : Array Json := Id.run do
  let mut out := #[]
  for state in State.all do
    for second in [false, true] do
      unless state = .draft ∧ second do
        for kind in Kind.all do
          let revision := if second then 2 else 1
          out := out.push (reviewCase (path state second) kind revision (why kind) (right kind))
          if second then out := out.push (reviewCase (path state second) kind 1 (why kind) (right kind))
  for kind in Kind.all do
    let f := right kind
    for revision in [0, 2] do
      out := out.push (reviewCase (ready kind) kind revision (why kind) f)
    out := out.push (reviewCase (ready kind) kind 1 (why kind) { f with permitted := false })
    for reason in ([[], [(.space, 2)], [(.letter, 1)], [(.space, 1), (.wide, 1), (.space, 1)], [(.letter, 280)],
        [(.wide, 280)], [(.wide, 281)], [(.letter, 281)], [(.letter, 1), (.control, 1)], [(.letter, 1), (.broken, 1)],
        [(.space, 279), (.letter, 1)], [(.space, 281)]] : List Runs) do
      out := out.push (reviewCase (ready kind) kind 1 reason f)
    for actor in ([author, { accounts := [1] }, { memberships := [2] }, { employees := [3] }, { accounts := [3] },
        reviewer, { accounts := [11], employees := [3] }, { accounts := [21] }, { employees := [21] },
        {}, { accounts := [0] }, { accounts := [11, 0] }] : List Person) do
      for beneficiary in ([none, some { employees := [21] }] : List (Option Person)) do
        out := out.push (reviewCase (ready kind) kind 1 (why kind) { f with actor, beneficiary })
    out := out.push (reviewCase (ready kind) kind 1 (why kind) { f with beneficiary := some {} })
    out := out.push (reviewCase (ready kind) kind 1 (why kind) { f with author := {} })
  return out

def replayCase (history : List (Kind × Nat × State × Runs)) : Json :=
  vector (Json.mkObj [("history", toJson (history.map fun e =>
      Json.mkObj [("kind", e.1.code), ("revision", e.2.1), ("state", e.2.2.1.code), ("reason", runsJson e.2.2.2)]))])
    (match replay (history.map fun e => ⟨e.1, e.2.1, e.2.2.1, text e.2.2.2⟩) with
      | none => Json.mkObj [("valid", false), ("state", ""), ("revision", 0)]
      | some c => Json.mkObj [("valid", true), ("state", c.state.code), ("revision", c.revision)])

def replayCases : Array Json :=
  let s := (Kind.submit, 1, State.submitted, ([] : Runs))
  let o := (Kind.openCase, 1, State.inReview, ([] : Runs))
  let b := (Kind.sendBack, 1, State.returned, ([(.letter, 3)] : Runs))
  let r := (Kind.resubmit, 2, State.submitted, ([] : Runs))
  let o2 := (Kind.openCase, 2, State.inReview, ([] : Runs))
  let a (n : Nat) := (Kind.approve, n, State.approved, ([] : Runs))
  (([[], [s], [s, o], [s, o, a 1], [s, o, b], [s, o, b, r], [s, o, b, r, o2, a 2],
    -- Forged: no opening, no sending, a wrong number, a wrong label, no reason, something after the end.
    [s, a 1], [a 1], [o, a 1], [s, o, a 2], [s, o, b, r, o2, a 1], [s, o, b, r, a 2],
    [s, o, b, (.resubmit, 1, .submitted, [])],
    [s, o, b, (.resubmit, 3, .submitted, [])], [(.submit, 1, .approved, [])], [(.submit, 2, .submitted, [])],
    [(.submit, 0, .submitted, [])], [s, o, (.reject, 1, .rejected, [])], [s, o, (.reject, 1, .rejected, [(.space, 3)])],
    [s, o, (.reject, 1, .rejected, [(.letter, 281)])], [s, o, (.reject, 1, .rejected, [(.letter, 280)])],
    [s, o, (.sendBack, 1, .returned, [(.control, 1), (.letter, 1)])], [(.submit, 1, .submitted, [(.letter, 1)])],
    [s, o, (.approve, 1, .rejected, [])], [s, o, a 1, (.cancel, 1, .cancelled, [])], [s, o, a 1, a 1], [s, s],
    [(.cancel, 1, .cancelled, [])], [(.cancel, 1, .cancelled, []), s]] : List (List (Kind × Nat × State × Runs))).map
      replayCase).toArray

def presentCases : Array Json :=
  let states := none :: State.all.map some
  let kinds := none :: Kind.all.map some
  (states.flatMap fun s => kinds.map fun k =>
    vector (Json.mkObj [("server", (s.map State.code).getD ""), ("waiting", (k.map Kind.code).getD "")])
      (match present s k with
        | none => Json.mkObj [("valid", false), ("state", ""), ("confirmed", false), ("ready", false), ("basis", "")]
        | some p => Json.mkObj [("valid", true), ("state", p.state.code), ("confirmed", p.confirmed),
            ("ready", p.ready), ("basis", (basis p.state).code)])).toArray

def vectors : List Vectors :=
  [ ⟨"emp1/review", ["B-BR-EMP-175", "B-BR-EMP-176", "B-BR-EMP-177", "B-BR-EMP-178"], reviewCases⟩,
    ⟨"emp1/review-replay", ["B-BR-EMP-175", "B-BR-EMP-176"], replayCases⟩,
    ⟨"emp1/review-shown", ["B-BR-EMP-179"], presentCases⟩ ]

end Abastevo.Emp1Review

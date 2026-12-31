import Abastevo.Kernel.Contract

/-! Access: who approves a cost, and which version (`docs/enterprise/modules/expenses-finance.md`, BR-APPR-001). -/

namespace Abastevo.AccessReview

open Lean

inductive State | draft | submitted | inReview | approved | returned | rejected | cancelled
  deriving DecidableEq, Repr

namespace State
def all : List State := [.draft, .submitted, .inReview, .approved, .returned, .rejected, .cancelled]
def code : State → String
  | draft => "DRAFT" | submitted => "SUBMITTED" | inReview => "IN_REVIEW" | approved => "APPROVED"
  | returned => "RETURNED" | rejected => "REJECTED" | cancelled => "CANCELLED"
end State

inductive Kind | submit | cancel | resubmit | openCase | approve | sendBack | reject
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind := [.submit, .cancel, .resubmit, .openCase, .approve, .sendBack, .reject]
def code : Kind → String
  | submit => "SUBMIT" | cancel => "CANCEL" | resubmit => "RESUBMIT" | openCase => "OPEN" | approve => "APPROVE"
  | sendBack => "RETURN" | reject => "REJECT"
/-- The commands of the author; the others are of a reviewer. -/
def ofAuthor : Kind → Bool | submit | cancel | resubmit => true | _ => false
end Kind

def next : State → Kind → Option State
  | .draft, .submit | .returned, .resubmit => some .submitted
  | .draft, .cancel | .submitted, .cancel | .returned, .cancel => some .cancelled
  | .submitted, .openCase => some .inReview
  | .inReview, .approve => some .approved
  | .inReview, .sendBack => some .returned
  | .inReview, .reject => some .rejected
  | _, _ => none

/-- A person is every identifier that the company knows of them: accounts, memberships, employee records. -/
abbrev Person := List Nat

def same (a b : Person) : Bool := a.any b.contains

structure Command where
  kind : Kind
  revision : Nat
  actor : Person
  permitted : Bool := true
  deriving Repr

inductive Error | invalid | forbidden | selfApproval | conflict | invalidTransition
  deriving DecidableEq, Repr

def Error.code : Error → String
  | invalid => "INVALID" | forbidden => "FORBIDDEN" | selfApproval => "SELF_APPROVAL" | conflict => "CONFLICT"
  | invalidTransition => "INVALID_TRANSITION"

/-- One cost: its people never change, its text has a revision. -/
structure Case where
  author : Person
  beneficiary : Option Person := none
  state : State := .draft
  revision : Nat := 1
  /-- Who approved, and which revision they read. -/
  approvals : List (Person × Nat) := []
  deriving Repr

def Case.partOf (c : Case) (actor : Person) : Bool :=
  same actor c.author || (match c.beneficiary with | none => false | some b => same actor b)

/-- `Case.Apply`. -/
def apply (c : Case) (cmd : Command) : Except Error Case :=
  if cmd.revision < 1 then .error .invalid
  else if !cmd.permitted then .error .forbidden
  else if cmd.kind.ofAuthor && !same cmd.actor c.author then .error .forbidden
  else if !cmd.kind.ofAuthor && c.partOf cmd.actor then .error .selfApproval
  else if cmd.revision ≠ c.revision then .error .conflict
  else match next c.state cmd.kind with
    | none => .error .invalidTransition
    | some state => .ok { c with
        state
        revision := if cmd.kind = .resubmit then c.revision + 1 else c.revision
        approvals := if cmd.kind = .approve then (cmd.actor, cmd.revision) :: c.approvals else c.approvals }

def run (commands : List Command) (c : Case) : Case :=
  commands.foldl (fun c cmd => match apply c cmd with | .ok c' => c' | .error _ => c) c

/-- What holds of a case after any history: an approval is by somebody else, and of the revision that stands. -/
def Sound (c : Case) : Prop :=
  (c.approvals ≠ [] → c.state = .approved) ∧ ∀ a ∈ c.approvals, a.2 = c.revision ∧ c.partOf a.1 = false

theorem approved_is_final (kind : Kind) : next .approved kind = none := by cases kind <;> rfl

/-- What an accepted command says. -/
theorem accepted {c c' : Case} {cmd : Command} (h : apply c cmd = .ok c') :
    (cmd.kind.ofAuthor = false → c.partOf cmd.actor = false) ∧ cmd.revision = c.revision
      ∧ ∃ state, next c.state cmd.kind = some state ∧ c' = { c with
          state
          revision := if cmd.kind = .resubmit then c.revision + 1 else c.revision
          approvals := if cmd.kind = .approve then (cmd.actor, cmd.revision) :: c.approvals else c.approvals } := by
  unfold apply at h
  iterate 5 (split at h; · simp at h)
  split at h
  · simp at h
  · rename_i _ _ _ apart revision _ state move
    simp only [Except.ok.injEq] at h
    exact ⟨fun reviewer => by simpa [reviewer] using apart, by simpa using revision, state, move, h.symm⟩

theorem apply_keeps_sound (c c' : Case) (cmd : Command) (h : apply c cmd = .ok c') (sound : Sound c) : Sound c' := by
  obtain ⟨apart, revision, state, move, eq⟩ := accepted h
  have none_ : c.approvals = [] := by
    cases a : c.approvals with
    | nil => rfl
    | cons x rest =>
      have := sound.1 (by simp [a])
      rw [this, approved_is_final] at move
      simp at move
  subst eq
  by_cases approve : cmd.kind = .approve
  · have done : state = .approved := by
      rw [approve] at move
      revert move
      cases c.state <;> simp [next] <;> intro e <;> exact e.symm
    have free := apart (by rw [approve]; rfl)
    refine ⟨fun _ => done, ?_⟩
    intro a mem
    simp only [approve, ↓reduceIte, none_, List.mem_singleton] at mem
    subst mem
    exact ⟨by simp [approve, revision], free⟩
  · simp [Sound, approve, none_]

theorem run_keeps_sound (commands : List Command) (c : Case) (h : Sound c) : Sound (run commands c) := by
  induction commands generalizing c with
  | nil => exact h
  | cons cmd rest ih =>
    simp only [run, List.foldl_cons] at ih ⊢
    split
    · rename_i c' ok; exact ih c' (apply_keeps_sound c c' cmd ok h)
    · exact ih c h

theorem run_keeps_people (commands : List Command) (c : Case) :
    (run commands c).author = c.author ∧ (run commands c).beneficiary = c.beneficiary := by
  induction commands generalizing c with
  | nil => exact ⟨rfl, rfl⟩
  | cons cmd rest ih =>
    simp only [run, List.foldl_cons] at ih ⊢
    split
    · rename_i c' ok
      obtain ⟨_, _, _, _, eq⟩ := accepted ok
      have := ih c'
      rw [eq] at this ⊢
      exact this
    · exact ih c

/-- However the case went, its author and its beneficiary never approved it, under any of their identifiers. -/
@[rule "BR-APPR-001"]
theorem the_author_and_the_beneficiary_never_approve (commands : List Command) (author : Person)
    (beneficiary : Option Person) :
    let c := run commands { author, beneficiary }
    ∀ a ∈ c.approvals, same a.1 author = false ∧ ∀ b, beneficiary = some b → same a.1 b = false := by
  intro c a mem
  have free := (run_keeps_sound commands { author, beneficiary } (by simp [Sound])).2 a mem
  have who := run_keeps_people commands { author, beneficiary }
  simp only [Case.partOf, who.1, who.2, Bool.or_eq_false_iff] at free
  refine ⟨free.2.1, fun b eq => ?_⟩
  simpa [eq] using free.2.2

/-- Every approval that a case keeps is of the revision that is in force: a changed cost loses none and keeps none. -/
@[rule "BR-APPR-001"]
theorem every_approval_is_of_the_current_revision (commands : List Command) (author : Person)
    (beneficiary : Option Person) :
    let c := run commands { author, beneficiary }
    ∀ a ∈ c.approvals, a.2 = c.revision ∧ c.state = .approved := by
  intro c a mem
  have s := run_keeps_sound commands { author, beneficiary } (by simp [Sound])
  exact ⟨(s.2 a mem).1, s.1 (List.ne_nil_of_mem mem)⟩

/-! ### Cases -/

/-- Commands that bring a new case to this state and revision; people are always the right ones. -/
def path : State → Nat → List Kind
  | .draft, _ => []
  | state, 1 => rest state
  | state, _ => [.submit, .openCase, .sendBack, .resubmit] ++ (rest state).drop 1
where rest : State → List Kind
  | .draft => [] | .submitted => [.submit] | .inReview => [.submit, .openCase]
  | .approved => [.submit, .openCase, .approve] | .returned => [.submit, .openCase, .sendBack]
  | .rejected => [.submit, .openCase, .reject] | .cancelled => [.submit, .cancel]

def reviewCase (state : State) (revision : Nat) (beneficiary : Option Person) (cmd : Command) : Json :=
  let c : Case := { author := [1, 2], beneficiary, state, revision }
  vector (Json.mkObj [("path", toJson ((path state revision).map Kind.code)), ("kind", cmd.kind.code),
    ("revision", cmd.revision), ("actor", toJson cmd.actor), ("author", toJson c.author),
    ("beneficiary", toJson (beneficiary.getD [])), ("permitted", cmd.permitted)])
    (match apply c cmd with
      | .error e => Json.mkObj [("error", e.code), ("state", ""), ("revision", 0)]
      | .ok c' => Json.mkObj [("error", ""), ("state", c'.state.code), ("revision", c'.revision)])

def reviewCases : Array Json := Id.run do
  let mut out := #[]
  for state in State.all do
    for revision in [1, 2] do
      unless state = .draft ∧ revision = 2 do
        for kind in Kind.all do
          let actor := if kind.ofAuthor then [1] else [9]
          out := out.push (reviewCase state revision none { kind, revision, actor })
          if revision = 2 then
            out := out.push (reviewCase state revision none { kind, revision := 1, actor })
  for kind in Kind.all do
    let state : State := match kind with
      | .submit | .cancel => .draft | .resubmit => .returned | .openCase => .submitted | _ => .inReview
    for beneficiary in [none, some [5, 6]] do
      for actor in [[1], [2], [8, 2], [9], [9, 8], [5], [9, 6]] do
        for permitted in [true, false] do
          out := out.push (reviewCase state 1 beneficiary { kind, revision := 1, actor, permitted })
    for revision in [0, 2] do
      out := out.push (reviewCase state 1 none { kind, revision, actor := if kind.ofAuthor then [1] else [9] })
  return out

def vectors : List Vectors := [⟨"access/review", ["BR-APPR-001"], reviewCases⟩]

end Abastevo.AccessReview

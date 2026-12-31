import Abastevo.Kernel.Contract

/-! Access: corrections of company records (`docs/enterprise/business-rules.md`, BR-AMD-001..006). -/

namespace Abastevo.AccessAmend

open Lean

inductive State | draft | submitted | inReview | returned | approved | rejected | cancelled | voided
  deriving DecidableEq, Repr

namespace State
def all : List State := [.draft, .submitted, .inReview, .returned, .approved, .rejected, .cancelled, .voided]
def code : State → String
  | draft => "DRAFT" | submitted => "SUBMITTED" | inReview => "IN_REVIEW" | returned => "RETURNED"
  | approved => "APPROVED" | rejected => "REJECTED" | cancelled => "CANCELLED" | voided => "VOIDED"
end State

/-- The text that explains a correction. -/
inductive Reason | given | absent | blank | tooLong
  deriving DecidableEq, Repr

def Reason.code : Reason → String
  | given => "GIVEN" | absent => "ABSENT" | blank => "BLANK" | tooLong => "TOO_LONG"

/-- The month that holds the day of the record. A reopening counts with its authority and its reason. -/
inductive Period | open_ | locked | reopened (authorized : Bool) (reason : Reason)
  deriving DecidableEq, Repr

inductive Intent | edit | amend | void | adjust
  deriving DecidableEq, Repr

namespace Intent
def all : List Intent := [.edit, .amend, .void, .adjust]
def code : Intent → String | edit => "EDIT" | amend => "AMEND" | void => "VOID" | adjust => "ADJUST"
end Intent

inductive Error
  | invalid | conflict | alreadyVoided | notEditable | immutable | notApproved | pending | lostOriginal
  | reasonRequired | reasonInvalid | unauthorized | reopenUnauthorized | locked | notLocked
  deriving DecidableEq, Repr

def Error.code : Error → String
  | invalid => "INVALID" | conflict => "CONFLICT" | alreadyVoided => "ALREADY_VOIDED" | notEditable => "NOT_EDITABLE"
  | immutable => "APPROVED_IMMUTABLE" | notApproved => "NOT_APPROVED" | pending => "AMENDMENT_PENDING"
  | lostOriginal => "LOST_ORIGINAL" | reasonRequired => "REASON_REQUIRED" | reasonInvalid => "REASON_INVALID"
  | unauthorized => "UNAUTHORIZED" | reopenUnauthorized => "REOPEN_UNAUTHORIZED" | locked => "PERIOD_LOCKED"
  | notLocked => "PERIOD_NOT_LOCKED"

/-- The record now. `effective` is the approved revision in effect; zero means that none was approved. -/
structure Facts where
  state : State
  effective : Nat
  latest : Nat
  period : Period := .open_
  deriving DecidableEq, Repr

structure Request where
  intent : Intent
  /-- The newest revision that the person saw. -/
  expected : Nat
  /-- The number of the new revision; zero for a void or an adjustment. -/
  revision : Nat
  /-- The kept revision that the new one is linked to. -/
  base : Nat
  reason : Reason := .given
  mayEdit : Bool := true
  mayAmend : Bool := true
  mayVoid : Bool := true
  /-- The month that receives an adjustment. -/
  posting : Option Period := none
  deriving Repr

/-- What derived numbers must now read. -/
structure Recalculate where
  revision : Nat
  cause : String
  deriving DecidableEq, Repr

structure Decision where
  revision : Nat
  base : Nat
  effective : Nat
  voided : Bool
  recalculate : Option Recalculate
  deriving DecidableEq, Repr

/-- `validFacts`. -/
def Facts.valid (f : Facts) : Bool :=
  let approved := f.state == .approved || f.state == .voided
  decide (1 ≤ f.latest) && decide (f.effective ≤ f.latest)
    && !(f.effective == 0 && approved) && !(decide (0 < f.effective) && f.effective == f.latest && !approved)
    && !(decide (0 < f.effective) && decide (f.effective < f.latest) && f.state == .approved)

/-- An amendment under way above the revision in effect. -/
def Facts.pending (f : Facts) : Bool :=
  (f.state == .draft || f.state == .submitted || f.state == .inReview || f.state == .returned)
    && decide (0 < f.effective) && decide (f.effective < f.latest)

/-- `writable`: nothing means yes. -/
def Period.closed : Period → Option Error
  | .open_ => none
  | .locked => some .locked
  | .reopened false _ => some .reopenUnauthorized
  | .reopened true .given => none
  | .reopened true .tooLong => some .reasonInvalid
  | .reopened true _ => some .reasonRequired

def reasonError (reason : Reason) (required : Bool) : Option Error :=
  match reason with
  | .given => none
  | .absent => if required then some .reasonRequired else none
  | .blank => some (if required then .reasonRequired else .reasonInvalid)
  | .tooLong => some .reasonInvalid

def stateError (f : Facts) : Intent → Option Error
  | .edit =>
    if f.state = .draft ∨ f.state = .returned then none
    else if f.state = .submitted ∨ f.state = .inReview ∨ f.effective = 0 then some .notEditable
    else some .immutable
  | _ => if f.effective = 0 then some .notApproved else if f.pending then some .pending else none

def planError (f : Facts) (r : Request) : Option Error :=
  match r.intent with
  | .edit =>
    if r.revision ≤ f.latest then some .lostOriginal else if r.revision ≠ f.latest + 1 then some .invalid
    else if r.base ≠ f.latest then some .lostOriginal else none
  | .amend =>
    if r.revision ≤ f.latest then some .lostOriginal else if r.revision ≠ f.latest + 1 then some .invalid
    else if r.base ≠ f.effective then some .lostOriginal else none
  | _ => if r.revision ≠ 0 then some .invalid else if r.base ≠ f.effective then some .lostOriginal else none

def authorized (f : Facts) (r : Request) : Bool :=
  match r.intent with
  | .edit => if f.effective = 0 then r.mayEdit else r.mayAmend
  | .void => r.mayVoid
  | _ => r.mayAmend

def periodError (f : Facts) (r : Request) : Option Error :=
  match r.intent with
  | .edit => none
  | .amend | .void => f.period.closed
  | .adjust => match f.period.closed with
    | none => some .notLocked
    | some .locked => (r.posting.getD .locked).closed
    | some e => some e

def requestError (r : Request) : Option Error :=
  if r.expected = 0 ∨ (r.intent = .adjust ∧ r.posting = none) ∨ (r.intent ≠ .adjust ∧ r.posting ≠ none) then
    some .invalid else none

/-- The first refusal of a list of questions. -/
def first : List (Option Error) → Option Error
  | [] => none
  | some e :: _ => some e
  | none :: rest => first rest

def refusal (f : Facts) (r : Request) : Option Error := first [
  if f.valid then none else some .invalid, requestError r, if r.expected = f.latest then none else some .conflict,
  if f.state = .voided then some .alreadyVoided else none, stateError f r.intent, planError f r,
  reasonError r.reason (r.intent != .edit), if authorized f r then none else some .unauthorized, periodError f r]

/-- `Decide`. -/
def decide_ (f : Facts) (r : Request) : Except Error Decision :=
  match refusal f r with
  | some e => .error e
  | none => .ok {
      revision := r.revision, base := r.base, effective := f.effective, voided := r.intent == .void
      recalculate := match r.intent with
        | .void => some ⟨f.effective, "VOIDED"⟩
        | .adjust => some ⟨f.effective, "ADJUSTED"⟩
        | _ => none }

theorem first_none {l : List (Option Error)} : first l = none ↔ ∀ e ∈ l, e = none := by
  induction l with
  | nil => simp [first]
  | cons a rest ih => cases a <;> simp [first, ih]

/-- What an accepted request says about the record. -/
theorem accepted {f : Facts} {r : Request} {d : Decision} (h : decide_ f r = .ok d) :
    f.valid = true ∧ requestError r = none ∧ r.expected = f.latest ∧ f.state ≠ .voided ∧ stateError f r.intent = none
      ∧ planError f r = none ∧ reasonError r.reason (r.intent != .edit) = none ∧ authorized f r = true
      ∧ periodError f r = none ∧ d.revision = r.revision ∧ d.base = r.base ∧ d.effective = f.effective
      ∧ d.voided = (r.intent == .void) := by
  unfold decide_ at h
  split at h
  · simp at h
  · rename_i free
    simp only [refusal, first_none, List.mem_cons, List.not_mem_nil, or_false, forall_eq_or_imp, forall_eq,
      ite_eq_left_iff, ite_eq_right_iff, reduceCtorEq, imp_false, Bool.not_eq_true, Bool.not_eq_false,
      Decidable.not_not] at free
    simp only [Except.ok.injEq] at h
    subst h
    exact ⟨free.1, free.2.1, free.2.2.1, free.2.2.2.1, free.2.2.2.2.1, free.2.2.2.2.2.1, free.2.2.2.2.2.2.1,
      free.2.2.2.2.2.2.2.1, free.2.2.2.2.2.2.2.2, rfl, rfl, rfl, rfl⟩

/-- An approved record is never edited: its change is the next revision, linked to the approved one, which is kept. -/
@[rule "BR-AMD-001"]
theorem an_approved_record_never_changes_in_place (f : Facts) (r : Request) (d : Decision) (h : decide_ f r = .ok d)
    (approved : f.state = .approved) :
    r.intent ≠ .edit ∧ d.effective = f.effective ∧ d.base = f.effective ∧ (d.revision = 0 ∨ f.latest < d.revision) := by
  obtain ⟨valid, _, _, _, state, plan, _, _, _, rev, base, eff, _⟩ := accepted h
  cases kind : r.intent
  · simp only [stateError, kind, approved, reduceCtorEq, or_self, ↓reduceIte, false_or] at state
    split at state <;> simp at state
  all_goals
    simp only [planError, kind] at plan
    repeat (split at plan; · simp at plan)
    simp_all <;> omega

/-! ### Reviews and the whole life of a record -/

inductive Result | approved | returned | rejected | cancelled
  deriving DecidableEq, Repr

namespace Result
def all : List Result := [.approved, .returned, .rejected, .cancelled]
def state : Result → State
  | approved => .approved | returned => .returned | rejected => .rejected | cancelled => .cancelled
end Result

structure Resolution where
  effective : Nat
  superseded : Nat
  pending : Bool
  recalculate : Option Recalculate
  deriving DecidableEq, Repr

/-- `Resolve`: a review result on the amendment under way. -/
def resolve (f : Facts) (revision : Nat) (result : Result) : Except Error Resolution :=
  if !f.valid || revision == 0 then .error .invalid
  else if revision ≠ f.latest then .error .conflict
  else if f.state = .voided then .error .alreadyVoided
  else if f.effective = 0 then .error .notApproved
  else if !f.pending then .error .conflict
  else match result with
    | .approved => match f.period.closed with
      | some e => .error e
      | none => .ok ⟨f.latest, f.effective, false, some ⟨f.latest, "AMENDED"⟩⟩
    | .returned => .ok ⟨f.effective, 0, true, none⟩
    | _ => .ok ⟨f.effective, 0, false, none⟩

/-- The record with every revision that was ever written, newest first. -/
structure Record where
  facts : Facts
  revisions : List Nat
  deriving Repr

inductive Event
  | ask (r : Request)
  | send
  | review (revision : Nat) (result : Result)
  | period (p : Period)
  deriving Repr

/-- What the owner of the record writes after each decision. -/
def step (x : Record) : Event → Record
  | .ask r => match decide_ x.facts r with
    | .error _ => x
    | .ok d =>
      if d.voided then { x with facts := { x.facts with state := .voided } }
      else if d.revision = 0 then x
      else { facts := { x.facts with state := .draft, latest := d.revision }, revisions := d.revision :: x.revisions }
  | .send => if x.facts.state = .draft ∨ x.facts.state = .returned then
      { x with facts := { x.facts with state := .submitted } } else x
  | .review revision result => match resolve x.facts revision result with
    | .error _ => x
    | .ok d => { x with facts := { x.facts with state := result.state, effective := d.effective } }
  | .period p => { x with facts := { x.facts with period := p } }

def run (events : List Event) (x : Record) : Record := events.foldl step x

/-- A request that writes a revision takes a number that no earlier one has. -/
theorem an_accepted_revision_is_newer {f : Facts} {r : Request} {d : Decision} (h : decide_ f r = .ok d)
    (writes : d.revision ≠ 0) : f.latest < d.revision := by
  obtain ⟨_, _, _, _, _, plan, _, _, _, rev, _⟩ := accepted h
  rw [rev] at writes ⊢
  cases kind : r.intent
  all_goals
    simp only [planError, kind] at plan
    split at plan
    · simp_all
    · omega

/-- No event removes a revision or uses its number again, so nothing that was approved is ever written over. -/
@[rule "BR-AMD-001" "BR-AMD-003"]
theorem no_revision_is_ever_written_over (events : List Event) (x : Record)
    (ordered : x.revisions.Pairwise (· > ·)) (top : ∀ r ∈ x.revisions, r ≤ x.facts.latest) :
    (run events x).revisions.Pairwise (· > ·) ∧ x.revisions <:+ (run events x).revisions := by
  induction events generalizing x with
  | nil => exact ⟨ordered, List.suffix_refl _⟩
  | cons e rest ih =>
    have one : (step x e).revisions.Pairwise (· > ·) ∧ (∀ r ∈ (step x e).revisions, r ≤ (step x e).facts.latest)
        ∧ x.revisions <:+ (step x e).revisions := by
      have same : ∀ y : Record, y.revisions = x.revisions → y.facts.latest = x.facts.latest →
          y.revisions.Pairwise (· > ·) ∧ (∀ r ∈ y.revisions, r ≤ y.facts.latest) ∧ x.revisions <:+ y.revisions := by
        intro y a b; rw [a, b]; exact ⟨ordered, top, List.suffix_refl _⟩
      cases e with
      | ask r =>
        simp only [step]
        split
        · exact same _ rfl rfl
        · rename_i d ok
          split
          · exact same _ rfl rfl
          · split
            · exact same _ rfl rfl
            · rename_i fresh
              have newer := an_accepted_revision_is_newer ok fresh
              refine ⟨List.pairwise_cons.mpr ⟨fun r mem => ?_, ordered⟩, fun r mem => ?_, List.suffix_cons _ _⟩
              · have := top r mem; omega
              · rcases List.mem_cons.mp mem with a | a
                · subst a; exact Nat.le_refl _
                · have := top r a; simp only; omega
      | send => simp only [step]; split <;> exact same _ rfl rfl
      | review revision result => simp only [step]; split <;> exact same _ rfl rfl
      | period p => exact same _ rfl rfl
    obtain ⟨a, b⟩ := ih (step x e) one.1 one.2.1
    exact ⟨a, one.2.2.trans b⟩

/-- Every revision stays in the list. No mark: `step` only adds, so the numbers above are what says something. -/
theorem no_revision_is_ever_lost (events : List Event) (x : Record) :
    ∃ new, (run events x).revisions = new ++ x.revisions := by
  induction events generalizing x with
  | nil => exact ⟨[], rfl⟩
  | cons e rest ih =>
    obtain ⟨later, eq⟩ := ih (step x e)
    have one : ∃ new, (step x e).revisions = new ++ x.revisions := by
      cases e with
      | ask r =>
        simp only [step]
        split
        · exact ⟨[], rfl⟩
        · split
          · exact ⟨[], rfl⟩
          · split
            · exact ⟨[], rfl⟩
            · exact ⟨[_], rfl⟩
      | send => simp only [step]; split <;> exact ⟨[], rfl⟩
      | review revision result => simp only [step]; split <;> exact ⟨[], rfl⟩
      | period p => exact ⟨[], rfl⟩
    obtain ⟨new, eq'⟩ := one
    exact ⟨later ++ new, by rw [run, List.foldl_cons]; rw [run] at eq; rw [eq, eq', List.append_assoc]⟩

def Event.approves : Event → Bool | .review _ .approved => true | _ => false

/-- Until somebody approves the amendment, the revision that was approved before stays in effect. -/
@[rule "BR-AMD-002"]
theorem only_an_approval_changes_what_is_in_effect (events : List Event) (x : Record)
    (unapproved : ∀ e ∈ events, e.approves = false) : (run events x).facts.effective = x.facts.effective := by
  induction events generalizing x with
  | nil => rfl
  | cons e rest ih =>
    have later := ih (step x e) (fun e' mem => unapproved e' (List.mem_cons_of_mem _ mem))
    rw [run, List.foldl_cons]; rw [run] at later; rw [later]
    have here := unapproved e List.mem_cons_self
    cases e with
    | ask r =>
      simp only [step]
      split
      · rfl
      · split
        · rfl
        · split <;> rfl
    | send => simp only [step]; split <;> rfl
    | period p => rfl
    | review revision result =>
      simp only [step]
      split
      · rfl
      · rename_i d ok
        simp only [resolve] at ok
        repeat (split at ok; · simp at ok)
        cases result <;> simp_all [Event.approves] <;> subst ok <;> rfl

/-- An approval puts the reviewed revision in effect, and only with the month open. -/
@[rule "BR-AMD-002" "BR-AMD-004"]
theorem an_approval_takes_effect_only_in_an_open_month (f : Facts) (revision : Nat) (d : Resolution)
    (h : resolve f revision .approved = .ok d) :
    f.period.closed = none ∧ d.effective = f.latest ∧ revision = f.latest ∧ d.superseded = f.effective := by
  simp only [resolve] at h
  repeat (split at h; · simp at h)
  simp only [Except.ok.injEq] at h
  subst h
  simp_all

/-- A void needs an approved record, the right to void and a reason. -/
@[rule "BR-AMD-003"]
theorem a_void_needs_a_role_and_a_reason (f : Facts) (r : Request) (d : Decision) (h : decide_ f r = .ok d)
    (void : r.intent = .void) : 0 < f.effective ∧ r.mayVoid = true ∧ r.reason = .given ∧ d.revision = 0 := by
  obtain ⟨_, _, _, _, state, plan, reason, right, _, rev, _⟩ := accepted h
  simp only [void, stateError, planError, authorized] at state plan right
  refine ⟨?_, right, ?_, ?_⟩
  · split at state
    · simp at state
    · omega
  · rw [void] at reason
    cases k : r.reason <;> simp_all [reasonError]
  · split at plan
    · simp at plan
    · simp_all

/-- A voided record never comes back: no correction and no review changes it. -/
@[rule "BR-AMD-003"]
theorem a_voided_record_stays_voided (events : List Event) (x : Record) (h : x.facts.state = .voided) :
    (run events x).facts.state = .voided ∧ (run events x).facts.effective = x.facts.effective := by
  induction events generalizing x with
  | nil => exact ⟨h, rfl⟩
  | cons e rest ih =>
    have same : (step x e).facts.state = .voided ∧ (step x e).facts.effective = x.facts.effective := by
      cases e with
      | ask r =>
        have : ∀ d, decide_ x.facts r ≠ .ok d := fun d ok => (accepted ok).2.2.2.1 h
        simp only [step]
        split
        · exact ⟨h, rfl⟩
        · rename_i d ok; exact absurd ok (this d)
      | send => simp [step, h]
      | period p => exact ⟨h, rfl⟩
      | review revision result =>
        have : ∀ d, resolve x.facts revision result ≠ .ok d := by
          intro d ok
          simp only [resolve, h, ↓reduceIte] at ok
          repeat (split at ok; · simp at ok)
          simp at ok
        simp only [step]
        split
        · exact ⟨h, rfl⟩
        · rename_i d ok; exact absurd ok (this d)
    obtain ⟨a, b⟩ := ih _ same.1
    exact ⟨a, b.trans same.2⟩

/-- With the month locked nobody amends or voids: only an authorized reopening with a reason opens the way. -/
@[rule "BR-AMD-004"]
theorem a_locked_month_accepts_no_amendment_and_no_void (f : Facts) (r : Request) (d : Decision)
    (h : decide_ f r = .ok d) (kind : r.intent = .amend ∨ r.intent = .void) :
    f.period = .open_ ∨ f.period = .reopened true .given := by
  obtain ⟨_, _, _, _, _, _, _, _, period, _⟩ := accepted h
  have closed : f.period.closed = none := by rcases kind with k | k <;> simpa [periodError, k] using period
  cases p : f.period with
  | open_ => exact Or.inl rfl
  | locked => simp [p, Period.closed] at closed
  | reopened authorized reason => cases authorized <;> cases reason <;> simp_all [Period.closed]

/-- An adjustment is only for a locked month, and it goes to an open one, linked to the original. -/
@[rule "BR-AMD-004"]
theorem an_adjustment_goes_from_a_locked_month_to_an_open_one (f : Facts) (r : Request) (d : Decision)
    (h : decide_ f r = .ok d) (kind : r.intent = .adjust) :
    f.period = .locked ∧ (∃ p, r.posting = some p ∧ p.closed = none) ∧ d.base = f.effective := by
  obtain ⟨_, _, _, _, _, plan, _, _, period, _, base, _⟩ := accepted h
  simp only [periodError, kind] at period
  simp only [planError, kind] at plan
  refine ⟨?_, ?_, ?_⟩
  · cases p : f.period with
    | open_ => simp [p, Period.closed] at period
    | locked => rfl
    | reopened authorized reason => cases authorized <;> cases reason <;> simp [p, Period.closed] at period
  · split at period <;> try simp at period
    cases p : r.posting with
    | none => simp [p, Period.closed] at period
    | some q => exact ⟨q, rfl, by simpa [p] using period⟩
  · repeat (split at plan; · simp at plan)
    rw [base]; simp_all

/-- Whatever changes the numbers in effect orders a recalculation that names the revision to read. It carries
no rule: no caller reads the order. The readers of the product take the revision in effect with SQL (BR-AMD-005). -/
theorem every_change_of_numbers_orders_a_recalculation (f : Facts) :
    (∀ r d, decide_ f r = .ok d → d.voided = true ∨ r.intent = .adjust →
      ∃ c, d.recalculate = some ⟨f.effective, c⟩) ∧
    (∀ revision result d, resolve f revision result = .ok d → d.effective ≠ f.effective →
      ∃ c, d.recalculate = some ⟨d.effective, c⟩) := by
  constructor
  · intro r d h kind
    unfold decide_ at h
    split at h
    · simp at h
    · simp only [Except.ok.injEq] at h
      subst h
      cases k : r.intent <;> simp_all
  · intro revision result d h changed
    simp only [resolve] at h
    repeat (split at h; · simp at h)
    cases result
    · simp only at h
      split at h
      · simp at h
      · simp only [Except.ok.injEq] at h
        subst h
        exact ⟨_, rfl⟩
    all_goals
      simp only [Except.ok.injEq] at h
      subst h
      exact absurd rfl changed

/-- A record that was never approved only takes edits, and only as a draft or after it was returned. -/
@[rule "BR-AMD-006"]
theorem before_an_approval_a_change_is_an_edit (f : Facts) (r : Request) (d : Decision) (h : decide_ f r = .ok d)
    (never : f.effective = 0) :
    r.intent = .edit ∧ (f.state = .draft ∨ f.state = .returned) ∧ d.revision = f.latest + 1 ∧ d.base = f.latest := by
  obtain ⟨_, _, _, _, state, plan, _, _, _, rev, base, _⟩ := accepted h
  cases kind : r.intent
  case edit =>
    simp only [stateError, kind] at state
    simp only [planError, kind] at plan
    refine ⟨rfl, ?_, ?_, ?_⟩
    · split at state
      · assumption
      · split at state <;> simp at state
    · repeat (split at plan; · simp at plan)
      simp_all
    · repeat (split at plan; · simp at plan)
      simp_all
  all_goals simp [stateError, kind, never] at state

/-! ### Cases -/

def Period.json : Period → Json
  | .open_ => "OPEN" | .locked => "LOCKED"
  | .reopened authorized reason => s!"REOPENED {if authorized then "PROVEN" else "UNPROVEN"} {reason.code}"

def Facts.json (f : Facts) : Json := Json.mkObj
  [("state", f.state.code), ("effective", f.effective), ("latest", f.latest), ("period", f.period.json)]

def Request.json (r : Request) : Json := Json.mkObj [("intent", r.intent.code), ("expected", r.expected),
  ("revision", r.revision), ("base", r.base), ("reason", r.reason.code), ("mayEdit", r.mayEdit),
  ("mayAmend", r.mayAmend), ("mayVoid", r.mayVoid), ("posting", match r.posting with | none => "" | some p => p.json)]

def marker : Option Recalculate → Json
  | none => "" | some m => s!"{m.cause} {m.revision}"

def decideCase (f : Facts) (r : Request) : Json :=
  vector (Json.mkObj [("facts", f.json), ("request", r.json)]) (match decide_ f r with
    | .error e => Json.mkObj [("error", e.code), ("revision", 0), ("base", 0), ("effective", 0), ("voided", false),
        ("recalculate", "")]
    | .ok d => Json.mkObj [("error", ""), ("revision", d.revision), ("base", d.base), ("effective", d.effective),
        ("voided", d.voided), ("recalculate", marker d.recalculate)])

/-- The plan that the owner of a record sends for this intent. -/
def plan (f : Facts) (intent : Intent) : Request :=
  { intent, expected := f.latest
    revision := if intent = .edit ∨ intent = .amend then f.latest + 1 else 0
    base := if intent = .edit then f.latest else f.effective
    posting := if intent = .adjust then some .open_ else none }

def numbers : List (Nat × Nat) := [(0, 1), (1, 1), (1, 2), (2, 2)]

def periods : List Period := [.open_, .locked, .reopened true .given, .reopened false .given, .reopened true .absent,
  .reopened true .blank, .reopened true .tooLong]

def decideCases : Array Json := Id.run do
  let mut out := #[]
  for state in State.all do
    for (effective, latest) in numbers do
      for intent in Intent.all do
        let f : Facts := { state, effective, latest }
        out := out.push (decideCase f (plan f intent))
        if state = .approved ∧ effective = latest ∨ state = .returned ∧ effective < latest then
          let locked := { f with period := .locked }
          out := out.push (decideCase locked (plan locked intent))
  for (state, effective, latest) in [(State.draft, 0, 1), (.approved, 1, 1), (.returned, 1, 2)] do
    let f : Facts := { state, effective, latest, period := .locked }
    let open_ := { f with period := .open_ }
    for intent in Intent.all do
      for reason in [Reason.absent, .blank, .tooLong] do
        out := out.push (decideCase open_ { plan f intent with reason })
      let r := plan f intent
      for bad in [{ r with expected := 0 }, { r with expected := latest + 1 }, { r with revision := latest },
          { r with revision := latest + 2 }, { r with base := latest + 1 }, { r with mayEdit := false },
          { r with mayAmend := false }, { r with mayVoid := false }] do
        out := out.push (decideCase (if intent = .adjust then f else open_) bad)
      out := out.push (decideCase open_ { r with posting := if intent = .adjust then none else some .open_ })
  let f : Facts := { state := .approved, effective := 2, latest := 2 }
  for period in periods do
    for intent in [Intent.amend, .void, .adjust] do
      out := out.push (decideCase { f with period } (plan f intent))
    for posting in periods do
      if period = .locked then
        out := out.push (decideCase { f with period } { plan f .adjust with posting := some posting })
  return out

def resolveCases : Array Json := Id.run do
  let mut out := #[]
  let add (f : Facts) (revision : Nat) (result : Result) : Json :=
    vector (Json.mkObj [("facts", f.json), ("revision", revision), ("result", result.state.code)])
      (match resolve f revision result with
        | .error e => Json.mkObj [("error", e.code), ("effective", 0), ("superseded", 0), ("pending", false),
            ("recalculate", "")]
        | .ok d => Json.mkObj [("error", ""), ("effective", d.effective), ("superseded", d.superseded),
            ("pending", d.pending), ("recalculate", marker d.recalculate)])
  for state in State.all do
    for (effective, latest) in numbers do
      for result in Result.all do
        out := out.push (add { state, effective, latest } latest result)
  for period in periods do
    for result in Result.all do
      out := out.push (add { state := .inReview, effective := 1, latest := 2, period } 2 result)
  for revision in [0, 1, 3] do
    out := out.push (add { state := .inReview, effective := 1, latest := 2 } revision .approved)
  return out

def vectors : List Vectors := [
  ⟨"access/amend", ["BR-AMD-001", "BR-AMD-003", "BR-AMD-004", "BR-AMD-006"], decideCases⟩,
  ⟨"access/amend-review", ["BR-AMD-002", "BR-AMD-004"], resolveCases⟩]

end Abastevo.AccessAmend

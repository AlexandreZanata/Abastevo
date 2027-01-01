import Abastevo.Rules.Emp3Checklist

/-! The reports of a damage or an incident and their handling (`docs/enterprise/contract.md`, B-BR-EMP-369 and 373).
A person is the list of the identities of the account, the membership and the employee record; 0 is not a real one. -/

namespace Abastevo.Emp3Incident

open Lean
open Emp3Checklist (textFits times)

/-! ### What a report may say (B-BR-EMP-369) -/

inductive Type_ | damage | incident | unknown
  deriving DecidableEq

def Type_.code : Type_ → String | damage => "DAMAGE" | incident => "INCIDENT" | unknown => "INJURY"

def kinds : List String := ["BREAKDOWN", "ACCIDENT", "THEFT", "FINE_NOTICE", "OTHER"]

structure Draft where
  type : Type_ := .damage
  kind : String := ""
  description : String := "Broken mirror"
  location : Option String := none

/-- `incident.NewReport`: whether the report is taken. -/
def takes (d : Draft) : Bool :=
  (match d.type with
    | .incident => kinds.contains d.kind
    | .damage => d.kind == ""
    | .unknown => false) &&
  textFits 1000 true d.description && d.location.all (textFits 140 true)

/-- An incident says which of the five kinds it is and a damage says none; the description always says something in at
most 1000 characters, and so does the place, in 140, when there is one. -/
@[rule "B-BR-EMP-369"]
theorem a_report_has_a_kind_exactly_when_it_is_an_incident (d : Draft) (h : takes d = true) :
    (d.type = .incident ∧ d.kind ∈ kinds ∨ d.type = .damage ∧ d.kind ∉ kinds) ∧
      1 ≤ d.description.length ∧ d.description.length ≤ 1000 ∧
      (∀ place, d.location = some place → 1 ≤ place.length ∧ place.length ≤ 140) := by
  have size (n : Nat) (s : String) (fits : textFits n true s = true) : 1 ≤ s.length ∧ s.length ≤ n := by
    simp only [textFits, Bool.and_eq_true, decide_eq_true_eq, Bool.not_true, Bool.false_and, Bool.or_false,
      List.any_eq_true] at fits
    obtain ⟨⟨most, _⟩, c, m, _⟩ := fits
    have : 0 < s.toList.length := List.length_pos_of_mem m
    rw [String.length_toList] at this; exact ⟨this, most⟩
  simp only [takes, Bool.and_eq_true] at h
  obtain ⟨⟨type, description⟩, location⟩ := h
  refine ⟨?_, (size _ _ description).1, (size _ _ description).2, fun place is => ?_⟩
  · cases t : d.type <;> simp only [t] at type
    · exact .inr ⟨rfl, by rw [beq_iff_eq] at type; rw [type]; decide⟩
    · exact .inl ⟨rfl, by simpa using type⟩
    · simp at type
  · rw [is] at location; exact size _ _ (by simpa using location)

/-! ### The handling (B-BR-EMP-373) -/

inductive State | reported | acknowledged | inTreatment | resolved | dismissed | unknown
  deriving DecidableEq

def State.code : State → String
  | reported => "REPORTED" | acknowledged => "ACKNOWLEDGED" | inTreatment => "IN_TREATMENT" | resolved => "RESOLVED"
  | dismissed => "DISMISSED" | unknown => "OPEN"

inductive Action | acknowledge | treat | resolve | dismiss | unknown
  deriving DecidableEq

def Action.code : Action → String
  | acknowledge => "ACKNOWLEDGE" | treat => "TREAT" | resolve => "RESOLVE" | dismiss => "DISMISS" | unknown => "REOPEN"

def Action.target : Action → State
  | acknowledge => .acknowledged | treat => .inTreatment | resolve => .resolved | dismiss => .dismissed
  | unknown => .unknown

/-- `incident.Allowed`. -/
def allowed (s : State) : Action → Bool
  | .acknowledge => s = .reported
  | .treat => s = .reported || s = .acknowledged
  | .resolve | .dismiss => s = .reported || s = .acknowledged || s = .inTreatment
  | .unknown => false

structure Current where
  state : State
  revision : Int
  blocks : Bool := false
  report : Nat := 1
  reporter : List Nat := [11, 12, 13]
  deriving DecidableEq

structure Command where
  action : Action
  expected : Int
  note : Option String := none
  duplicate : Option Nat := none
  handler : List Nat := [21, 22, 23]
  deriving DecidableEq

inductive Refusal | invalid | conflict | transition | selfApproval
  deriving DecidableEq

def Refusal.code : Refusal → String
  | invalid => "INVALID" | conflict => "CONFLICT" | transition => "TRANSITION" | selfApproval => "SELF_APPROVAL"

def person (keys : List Nat) : Bool := decide (keys ≠ []) && decide (0 ∉ keys)

def Current.fits (c : Current) : Bool :=
  decide (c.state ≠ .unknown) && decide (1 ≤ c.revision) && decide (c.revision ≤ 4) &&
    decide (c.state = .reported ↔ c.revision = 1) && decide (c.report ≠ 0) && person c.reporter

/-- The shape of a command: a note exactly when the step is not an acknowledgement, and another report as the duplicate
only when the report is dismissed. -/
def Command.fits (o : Command) (c : Current) : Bool :=
  decide (o.action ≠ .unknown) && decide (1 ≤ o.expected) && person o.handler &&
    (match o.note with | none => o.action = .acknowledge | some n => o.action ≠ .acknowledge && textFits 500 true n) &&
    o.duplicate.all fun d => o.action = .dismiss && d ≠ 0 && d ≠ c.report

def shares (a b : List Nat) : Bool := a.any fun k => b.contains k

/-- `incident.Decide`: the report after the step, or the first reason that refuses it. -/
def decide_ (c : Current) (o : Command) : Except Refusal Current :=
  if c.fits = false ∨ o.fits c = false then .error .invalid
  else if o.expected ≠ c.revision then .error .conflict
  else if allowed c.state o.action = false then .error .transition
  else if c.blocks = true ∧ (o.action = .resolve ∨ o.action = .dismiss) ∧ shares o.handler c.reporter = true then
    .error .selfApproval
  else .ok { c with state := o.action.target, revision := c.revision + 1 }

theorem decide_ok (c n : Current) (o : Command) (h : decide_ c o = .ok n) :
    c.fits = true ∧ o.fits c = true ∧ o.expected = c.revision ∧ allowed c.state o.action = true ∧
      ¬(c.blocks = true ∧ (o.action = .resolve ∨ o.action = .dismiss) ∧ shares o.handler c.reporter = true) ∧
      n = { c with state := o.action.target, revision := c.revision + 1 } := by
  unfold decide_ at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  rename_i a b d e
  simp only [Except.ok.injEq] at h
  simp only [not_or, Bool.not_eq_false] at a
  exact ⟨a.1, a.2, Decidable.not_not.mp b, by simpa using d, e, h.symm⟩

/-- Every step is one of the written ones and only goes forward: an acknowledgement of a new report, a treatment before
or after it, and an end of any open report. What the report says, who sent it and whether it stops the vehicle stay. -/
@[rule "B-BR-EMP-373"]
theorem a_step_only_goes_forward (c n : Current) (o : Command) (h : decide_ c o = .ok n) :
    ((n.state = .acknowledged ∧ c.state = .reported) ∨
      (n.state = .inTreatment ∧ (c.state = .reported ∨ c.state = .acknowledged)) ∨
      ((n.state = .resolved ∨ n.state = .dismissed) ∧
        (c.state = .reported ∨ c.state = .acknowledged ∨ c.state = .inTreatment))) ∧
    n.revision = c.revision + 1 ∧ n.report = c.report ∧ n.reporter = c.reporter ∧ n.blocks = c.blocks := by
  obtain ⟨_, _, _, may, _, rfl⟩ := decide_ok c n o h
  refine ⟨?_, rfl, rfl, rfl, rfl⟩
  cases a : o.action <;> simp only [a, allowed, Bool.or_eq_true, decide_eq_true_eq, Action.target] at may ⊢
  · simpa using may
  · simpa using may
  · simpa [or_assoc] using may
  · simpa [or_assoc] using may
  · simp at may

/-- Whoever shares the account, the membership or the employee record with the reporter never ends a report that stops
the vehicle. -/
@[rule "B-BR-EMP-373"]
theorem the_reporter_never_ends_a_blocking_report (c n : Current) (o : Command) (key : Nat) (h : decide_ c o = .ok n)
    (blocks : c.blocks = true) (mine : key ∈ o.handler) (reporter : key ∈ c.reporter) :
    n.state ≠ .resolved ∧ n.state ≠ .dismissed := by
  obtain ⟨_, _, _, _, free, rfl⟩ := decide_ok c n o h
  have same : shares o.handler c.reporter = true := by
    simp only [shares, List.any_eq_true, List.contains_iff_mem]; exact ⟨key, mine, reporter⟩
  constructor <;> intro is <;> apply free <;> refine ⟨blocks, ?_, same⟩ <;> revert is <;>
    cases o.action <;> simp [Action.target]

/-- Of two steps that saw the same revision only one is stored: the second is answered with a conflict. -/
@[rule "B-BR-EMP-373"]
theorem two_handlers_of_one_revision_leave_one_step (c n : Current) (first second : Command)
    (h : decide_ c first = .ok n) (saw : second.expected = first.expected) :
    decide_ n second = .error .conflict ∨ decide_ n second = .error .invalid := by
  obtain ⟨_, _, now, _, _, rfl⟩ := decide_ok c n first h
  unfold decide_
  split
  · exact .inr rfl
  · rw [ite_eq_left (by dsimp only; omega)]; exact .inl rfl

/-- The steps that were accepted, one after the other. -/
def handle (c : Current) : List Command → Current
  | [] => c
  | o :: rest => match decide_ c o with
    | .ok n => handle n rest
    | .error _ => handle c rest

/-- An ended report stays as it is, whatever is asked for later: it is never opened again and nothing is lost. -/
@[rule "B-BR-EMP-373"]
theorem an_ended_report_stays (c : Current) (orders : List Command)
    (ended : c.state = .resolved ∨ c.state = .dismissed) :
    handle c orders = c := by
  induction orders with
  | nil => rfl
  | cons o rest ih =>
    simp only [handle]
    split
    · rename_i n h
      have := (a_step_only_goes_forward c n o h).1
      rcases ended with e | e <;> simp [e] at this
    · exact ih

/-! ### Cases for the code -/

def draftCases : Array Json :=
  let texts (n : Nat) := ["", " ", "a", "a\nb", "a\u0085", "\u2003", times "é" n, times "é" (n + 1)]
  let list : List Draft := ([Type_.damage, .incident, .unknown].flatMap fun t =>
      (["", "INJURY", "breakdown"] ++ kinds).map fun k => ({ type := t, kind := k } : Draft)) ++
    (texts 1000).map (fun d => ({ description := d } : Draft)) ++
    (texts 140).map (fun place => ({ type := .incident, kind := "THEFT", location := some place } : Draft))
  (list.map fun d => vector (Json.mkObj [("type", d.type.code), ("kind", d.kind), ("description", d.description),
      ("location", match d.location with | none => Json.null | some p => Json.str p)]) (takes d)).toArray

def decideCase (c : Current) (o : Command) : Json :=
  vector (Json.mkObj [("state", c.state.code), ("revision", toJson c.revision), ("blocks", c.blocks),
      ("report", c.report), ("reporter", toJson c.reporter), ("action", o.action.code),
      ("expected", toJson o.expected), ("note", match o.note with | none => Json.null | some n => Json.str n),
      ("duplicate", match o.duplicate with | none => Json.null | some d => toJson d), ("handler", toJson o.handler)])
    (match decide_ c o with
      | .error e => Json.mkObj [("refusal", e.code), ("state", ""), ("revision", (0 : Nat))]
      | .ok n => Json.mkObj [("refusal", ""), ("state", n.state.code), ("revision", toJson n.revision)])

def Action.note : Action → Option String | .acknowledge => none | _ => some "Seen in the workshop"

def decideCases : Array Json := Id.run do
  let mut out := #[]
  let actions := [Action.acknowledge, .treat, .resolve, .dismiss, .unknown]
  let stored : List (State × Int) := [(.reported, 1), (.acknowledged, 2), (.inTreatment, 2), (.inTreatment, 3),
    (.resolved, 4), (.dismissed, 2), (.unknown, 2)]
  for (state, revision) in stored do
    for action in actions do
      for blocks in [true, false] do
        for handler in [[21, 22, 23], [21, 12, 23]] do
          let order : Command := { action, expected := revision, note := action.note, handler := handler }
          out := out.push (decideCase { state, revision, blocks } order)
      for expected in [revision - 1, revision + 1] do
        out := out.push (decideCase { state, revision } { action, expected, note := action.note })
  -- The shapes that a stored report and a command cannot have.
  let new : Current := { state := .reported, revision := 1 }
  for c in [{ new with revision := 2 }, { new with revision := 0 }, { new with report := 0 },
      { new with reporter := [] }, { new with reporter := [11, 0] }, { state := .acknowledged, revision := 1 },
      { state := .resolved, revision := 5 }] do
    out := out.push (decideCase c { action := .dismiss, expected := c.revision, note := some "Seen" })
  for action in actions do
    for note in [none, some "", some " ", some "a", some "a\nb", some (times "é" 500), some (times "é" 501)] do
      out := out.push (decideCase new { action, expected := 1, note })
    for duplicate in [some 0, some 1, some 2] do
      out := out.push (decideCase new { action, expected := 1, note := action.note, duplicate })
  for handler in [[], [0], [21, 0], [11], [13, 21]] do
    for blocks in [true, false] do
      let order : Command := { action := .resolve, expected := 1, note := some "Seen", handler := handler }
      out := out.push (decideCase { new with blocks := blocks } order)
  return out

def vectors : List Vectors :=
  [⟨"emp3/incident-report", ["B-BR-EMP-369"], draftCases⟩,
   ⟨"emp3/incident-handling", ["B-BR-EMP-373"], decideCases⟩]

end Abastevo.Emp3Incident

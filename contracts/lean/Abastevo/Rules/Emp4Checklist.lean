import Abastevo.Rules.Emp3Checklist

/-! A completed checklist when it arrives at the server (`docs/enterprise/contract.md`, B-BR-EMP-439, 440 and 441). The
answers, the outcome and the policy at an instant are those of `Emp3Checklist`. Instants are minutes. -/

namespace Abastevo.Emp4Checklist

open Lean (Json toJson)
open Emp3Checklist (Context Kind Item Mode Revision Answer Reply Refusal Outcome Result textFits target policyAt
  evaluate)

/-! ### The signed operation (B-BR-EMP-439) -/

/-- One answer as it is sent; no note is `none`. -/
structure Sent where
  answer : Answer := .ok
  note : Option String := none
  photo : Bool := false
  deriving DecidableEq

inductive Keys | exact | missing | extra
  deriving DecidableEq

def Keys.code : Keys → String | exact => "EXACT" | missing => "MISSING" | extra => "EXTRA"

structure Operation where
  /-- Type, entity without a revision and identity are those of a run. -/
  entity : Bool := true
  depends : Bool := false
  attachments : Bool := false
  soft : Bool := false
  keys : Keys := .exact
  /-- The asset and the template are canonical identities. -/
  ids : Bool := true
  context : Context := .departure
  version : Int := 1
  policy : Int := 1
  started : Int := 0
  completed : Int := 10
  answers : List Sent := [{}]
  outcome : Option Outcome := some .completedOk
  acknowledged : Bool := false
  deriving DecidableEq

def isCounter (n : Int) : Bool := decide (1 ≤ n) && decide (n ≤ 2147483647)

/-- One of the three answers, a note that says something, and a photo only for what is not right. -/
def Sent.fits (s : Sent) : Bool :=
  (decide (s.answer = .ok) || decide (s.answer = .notOk) || decide (s.answer = .notApplicable)) &&
    s.note.all (textFits 140 true) && (!s.photo || decide (s.answer = .notOk))

def Operation.fits (o : Operation) : Bool :=
  o.entity && !o.depends && decide (o.keys = .exact) && o.ids && decide (o.context ≠ .unknown) && isCounter o.version &&
    isCounter o.policy && decide (1 ≤ o.answers.length) && decide (o.answers.length ≤ 40) && o.answers.all Sent.fits &&
    o.outcome.isSome && (!o.acknowledged || decide (o.outcome = some .withIssues)) && decide (o.started ≤ o.completed)

inductive Reading | accepted | malformed | unsupported
  deriving DecidableEq

def Reading.code : Reading → String
  | accepted => "ACCEPTED" | malformed => "MALFORMED" | unsupported => "UNSUPPORTED"

/-- `ParseRun`. -/
def Operation.read (o : Operation) : Reading :=
  if o.fits = false then .malformed
  else if o.answers.any (·.photo) || o.attachments || o.soft then .unsupported
  else .accepted

/-- An accepted run has 1 to 40 answers, each one of the three, notes that say something in at most 140 characters, no
photo, an end that is not before its start, and an acknowledgement only for issues. -/
@[rule "B-BR-EMP-439"]
theorem an_accepted_run_is_complete_and_bounded (o : Operation) (h : o.read = .accepted) :
    1 ≤ o.answers.length ∧ o.answers.length ≤ 40 ∧ o.started ≤ o.completed ∧ 1 ≤ o.version ∧ 1 ≤ o.policy ∧
      o.keys = .exact ∧ o.depends = false ∧ o.soft = false ∧ o.attachments = false ∧
      (o.acknowledged = true → o.outcome = some .withIssues) ∧
      ∀ s ∈ o.answers, (s.answer = .ok ∨ s.answer = .notOk ∨ s.answer = .notApplicable) ∧ s.photo = false ∧
        ∀ note, s.note = some note → note.length ≤ 140 ∧ note ≠ "" := by
  unfold Operation.read at h
  split at h
  · simp at h
  rename_i right
  split at h
  · simp at h
  rename_i now
  simp only [Operation.fits, isCounter, Bool.not_eq_false, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq,
    List.all_eq_true, Bool.or_eq_true] at right
  simp only [Bool.or_eq_true, not_or, Bool.not_eq_true, List.any_eq_false] at now
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨_, depends⟩, keys⟩, _⟩, _⟩, version⟩, policy⟩, low⟩, high⟩, each⟩, _⟩, ack⟩, time⟩ := right
  refine ⟨low, high, time, version.1, policy.1, keys, depends, now.2, now.1.2, fun a => ?_, fun s m => ?_⟩
  · rcases ack with n | n
    · rw [a] at n; simp at n
    · exact n
  · have fit := each s m
    simp only [Sent.fits, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at fit
    refine ⟨by rcases fit.1.1 with (x | x) | x <;> simp [x], by simpa using now.1.1 s m, fun note is => ?_⟩
    have text := fit.1.2
    simp only [is, Option.all_some, textFits, Bool.and_eq_true, decide_eq_true_eq, Bool.not_true, Bool.false_and,
      Bool.or_false] at text
    refine ⟨text.1.1, fun e => ?_⟩
    rw [e] at text; simp at text

/-- A photo is never taken as sent without its bytes: a run that names one waits, also when everything else is right;
and a run that is wrong is refused for good, it never waits. -/
@[rule "B-BR-EMP-439"]
theorem a_photo_waits_and_a_wrong_run_does_not (o : Operation) :
    (o.read = .unsupported ↔ o.fits = true ∧ (o.answers.any (·.photo) = true ∨ o.attachments = true ∨ o.soft = true)) ∧
      ((∃ s ∈ o.answers, s.photo = true) → o.read ≠ .accepted) := by
  constructor
  · unfold Operation.read
    split
    · rename_i f; simp [f]
    · rename_i f
      split
      · rename_i w; simp only [Bool.or_eq_true, or_assoc] at w; simp only [true_iff]; exact ⟨by simpa using f, w⟩
      · rename_i w; simp only [Bool.or_eq_true, or_assoc] at w; simp only [reduceCtorEq, false_iff]
        exact fun x => w x.2
  · rintro ⟨s, m, p⟩ h
    have := ((an_accepted_run_is_complete_and_bounded o h).2.2.2.2.2.2.2.2.2.2 s m).2.1
    rw [p] at this; simp at this

/-! ### The recheck (B-BR-EMP-440 and 441) -/

/-- What the server has about the template that a run names. -/
structure Facts where
  context : Context := .departure
  /-- The version that the run names, counted from 1. -/
  version : Int := 1
  kind : Kind := .organization
  ids : List Nat := []
  items : List Item := [{ optional := true }, { critical := true }, {}]
  /-- When each version was published. -/
  published : List Int := [0]
  archived : Option Int := none
  policies : List Revision := [{ number := 1, effective := 0 }]

structure Claim where
  context : Context := .departure
  asset : Nat := 1
  category : Nat := 5
  version : Int := 1
  policy : Int := 1
  started : Int := 0
  completed : Int := 10
  replies : List Reply := [⟨.ok, "", false⟩, ⟨.ok, "", false⟩, ⟨.ok, "", false⟩]
  /-- `none` is an outcome that the contract does not know. -/
  outcome : Option Outcome := some .completedOk
  acknowledged : Bool := false

def covers (kind : Kind) (ids : List Nat) (asset category : Nat) : Bool := match kind with
  | .organization => true
  | .assets => ids.contains asset
  | _ => ids.contains category

def rising : List Int → Bool
  | a :: b :: rest => decide (a ≤ b) && rising (b :: rest)
  | _ => true

structure Recheck where
  result : Result
  policy : Int
  device : Outcome
  superseded : Bool
  differs : Bool
  deriving DecidableEq

/-- The policy that decides: the one in force at the end of the run, or the first one before any was. -/
def governing (policies : List Revision) (completed : Int) : Option Revision := match policyAt policies completed with
  | none => none
  | some (some r) => some r
  | some none => policies.head?

def Facts.takes (f : Facts) (c : Claim) : Bool :=
  decide (c.context ≠ .unknown) && decide (c.context = f.context) && decide (c.asset ≠ 0) && decide (c.category ≠ 0) &&
    decide (1 ≤ f.version) && decide (f.version ≤ f.published.length) && decide (c.version = f.version) &&
    rising f.published && (target f.kind f.ids).any (fun ids => covers f.kind ids c.asset c.category) &&
    decide (1 ≤ c.policy) && decide (c.policy ≤ f.policies.length) && decide (c.started ≤ c.completed)

/-- `RecheckRun`. -/
def recheck (f : Facts) (c : Claim) : Except Refusal Recheck :=
  if f.takes c = false then .error .invalid
  else match governing f.policies c.completed, c.outcome with
    | some policy, some device =>
      if c.acknowledged = true ∧ device ≠ .withIssues then .error .invalid
      else match evaluate f.items policy.mode policy.validity c.replies with
        | .error e => .error e
        | .ok result => .ok {
            result, policy := policy.number, device, differs := decide (device ≠ result.outcome)
            superseded := f.archived.any (fun at_ => decide (at_ ≤ c.completed)) ||
              (f.published.drop f.version.toNat).any fun at_ => decide (at_ ≤ c.completed) }
    | _, _ => .error .invalid

theorem recheck_parts {f : Facts} {c : Claim} {r : Recheck} (h : recheck f c = .ok r) :
    f.takes c = true ∧ ∃ policy device, governing f.policies c.completed = some policy ∧ c.outcome = some device ∧
      (c.acknowledged = true → device = .withIssues) ∧
      evaluate f.items policy.mode policy.validity c.replies = .ok r.result ∧ r.policy = policy.number ∧
      r.device = device ∧ r.differs = decide (device ≠ r.result.outcome) ∧
      r.superseded = (f.archived.any (fun at_ => decide (at_ ≤ c.completed)) ||
        (f.published.drop f.version.toNat).any fun at_ => decide (at_ ≤ c.completed)) := by
  unfold recheck at h
  split at h
  · simp at h
  rename_i takes
  split at h
  · rename_i policy device g d
    split at h
    · simp at h
    rename_i ack
    split at h
    · simp at h
    · rename_i result e
      simp only [Except.ok.injEq] at h; subst h
      exact ⟨by simpa using takes, policy, device, g, d, fun a => Decidable.byContradiction fun n => ack ⟨a, n⟩, e, rfl,
        rfl, rfl, rfl⟩
  · simp at h

/-- What the device says about the outcome never decides: a critical question that is not right, under a policy that
blocks, is stored as blocking, whatever was declared; and the outcome is all right only when no answer is wrong. -/
@[rule "B-BR-EMP-440"]
theorem the_outcome_of_the_server_governs (f : Facts) (c : Claim) (r : Recheck) (h : recheck f c = .ok r) :
    ∃ policy, governing f.policies c.completed = some policy ∧ r.policy = policy.number ∧
      (r.result.outcome = .blocking ↔
        (∃ row ∈ f.items.zip c.replies, row.2.answer = .notOk ∧ row.1.critical = true) ∧ policy.mode = .block) ∧
      (r.result.outcome = .completedOk ↔ ¬∃ row ∈ f.items.zip c.replies, row.2.answer = .notOk) := by
  obtain ⟨_, policy, _, g, _, _, e, p, _⟩ := recheck_parts h
  have facts := Emp3Checklist.the_outcome_follows_from_the_answers _ _ _ _ _ e
  exact ⟨policy, g, p, facts.2.1, facts.1⟩

/-- The policy that decides is the last one that had started when the run ended, not the one that the device names; the
first one when the run ended before all of them. -/
@[rule "B-BR-EMP-440"]
theorem the_policy_is_the_one_at_the_end_of_the_run (f : Facts) (c : Claim) (r : Recheck) (h : recheck f c = .ok r) :
    ∃ policy ∈ f.policies, r.policy = policy.number ∧
      (policy.effective ≤ c.completed ∧ (∀ x ∈ f.policies, x.effective ≤ c.completed → x.number ≤ policy.number) ∨
        (∀ x ∈ f.policies, c.completed < x.effective) ∧ f.policies.head? = some policy) := by
  obtain ⟨_, policy, _, g, _, _, _, p, _⟩ := recheck_parts h
  unfold governing at g
  split at g
  · simp at g
  · rename_i x is
    simp only [Option.some.injEq] at g; subst g
    obtain ⟨a, b, c'⟩ := (Emp3Checklist.the_last_started_policy_is_in_force _ _ _ is).2.2 _ rfl
    exact ⟨x, a, p, .inl ⟨b, fun y m s => (c' y m s).1⟩⟩
  · rename_i is
    have none_ := (Emp3Checklist.the_last_started_policy_is_in_force _ _ _ is).2.1.mp rfl
    exact ⟨policy, List.mem_of_head? g, p, .inr ⟨none_, g⟩⟩

/-- A run is taken only for a stored version, in its context, for a vehicle that the version covers, with a stored
policy, an end that is not before its start and one answer for each question. -/
@[rule "B-BR-EMP-440"]
theorem a_run_of_something_else_is_refused (f : Facts) (c : Claim) (r : Recheck) (h : recheck f c = .ok r) :
    c.context = f.context ∧ c.version = f.version ∧ 1 ≤ f.version ∧ f.version ≤ f.published.length ∧
      (∃ ids, target f.kind f.ids = some ids ∧ covers f.kind ids c.asset c.category = true) ∧ 1 ≤ c.policy ∧
      c.policy ≤ f.policies.length ∧ c.started ≤ c.completed ∧ c.replies.length = f.items.length := by
  obtain ⟨takes, _, _, _, _, _, e, _⟩ := recheck_parts h
  simp only [Facts.takes, Bool.and_eq_true, decide_eq_true_eq] at takes
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨⟨_, context⟩, _⟩, _⟩, low⟩, high⟩, version⟩, _⟩, cover⟩, one⟩, known⟩, time⟩ := takes
  cases t : target f.kind f.ids with
  | none => simp [t] at cover
  | some ids =>
    exact ⟨context, version, low, high, ⟨ids, rfl, by simpa [t] using cover⟩, one, known, time,
      (Emp3Checklist.a_completed_checklist_leaves_no_question_open _ _ _ _ _ e).1⟩

/-- A run is marked as made on an old template exactly when the template was archived, or a later version published, at
or before its end. -/
@[rule "B-BR-EMP-440"]
theorem an_old_template_is_marked (f : Facts) (c : Claim) (r : Recheck) (h : recheck f c = .ok r) :
    r.superseded = true ↔ (∃ at_, f.archived = some at_ ∧ at_ ≤ c.completed) ∨
      ∃ at_ ∈ f.published.drop f.version.toNat, at_ ≤ c.completed := by
  obtain ⟨_, _, _, _, _, _, _, _, _, _, s⟩ := recheck_parts h
  rw [s]
  cases f.archived <;> simp

/-- A disagreement about the outcome is marked and never refuses the run: with any other outcome that the device could
declare, the same run is taken with the same result of the server, and what the device said is kept. -/
@[rule "B-BR-EMP-441"]
theorem a_disagreement_is_marked_and_keeps_the_run (f : Facts) (c : Claim) (r : Recheck) (h : recheck f c = .ok r)
    (said : Outcome) : ∃ other, recheck f { c with outcome := some said, acknowledged := false } = .ok other ∧
      other.result = r.result ∧ other.policy = r.policy ∧ other.superseded = r.superseded ∧ other.device = said ∧
      (other.differs = true ↔ said ≠ r.result.outcome) := by
  obtain ⟨takes, policy, _, g, _, _, e, p, _, _, s⟩ := recheck_parts h
  have same : f.takes { c with outcome := some said, acknowledged := false } = true := takes
  refine ⟨{ r with device := said, differs := decide (said ≠ r.result.outcome) }, ?_, rfl, rfl, rfl, rfl, by simp⟩
  unfold recheck
  rw [ite_eq_right (by rw [same]; simp)]
  dsimp only
  rw [g]
  dsimp only
  rw [ite_eq_right (by simp), e]
  dsimp only
  rw [← p, ← s]

/-! ### Cases for the code -/

def Sent.json (s : Sent) : Json := Json.mkObj [("answer", s.answer.code), ("note", match s.note with
  | some n => Json.str n | none => Json.null), ("photo", s.photo)]

def outcomeCode (o : Option Outcome) : String := (o.map Outcome.code).getD "PENDING"

def operationCases : Array Json := Id.run do
  let good : Operation := {}
  let text (n : Nat) : String := Emp3Checklist.times "a" n
  let mut all : List Operation := [good, { good with entity := false }, { good with depends := true },
    { good with attachments := true }, { good with soft := true }, { good with keys := .missing },
    { good with keys := .extra }, { good with ids := false }, { good with ids := false, soft := true },
    { good with depends := true, attachments := true }, { good with outcome := none }]
  for context in [Context.departure, .return_, .adHoc, .unknown] do all := all ++ [{ good with context }]
  for n in ([-1, 0, 1, 2, 2147483647, 2147483648] : List Int) do
    all := all ++ [{ good with version := n }, { good with policy := n }]
  for started in ([-5, 9, 10, 11] : List Int) do all := all ++ [{ good with started }]
  for n in [0, 1, 39, 40, 41] do all := all ++ [{ good with answers := List.replicate n {} }]
  for answer in [Answer.none_, .ok, .notOk, .notApplicable, .unknown] do
    for photo in [false, true] do
      all := all ++ [{ good with answers := [{ answer, photo }] }, { good with answers := [{}, { answer, photo }, {}] }]
  for note in ["", " ", "a", text 140, text 141, "a\nb", "\t", " a "] do
    all := all ++ [{ good with answers := [{ note := some note }] },
      { good with answers := [{ answer := .notOk, note := some note, photo := true }] }]
  for outcome in [some Outcome.completedOk, some .withIssues, some .blocking, none] do
    for acknowledged in [false, true] do
      all := all ++ [{ good with outcome, acknowledged }, { good with outcome, acknowledged, soft := true }]
  return (all.map fun o => vector (Json.mkObj [("entity", o.entity), ("depends", o.depends),
    ("attachments", o.attachments), ("soft", o.soft), ("keys", o.keys.code), ("ids", o.ids),
    ("context", o.context.code), ("version", toJson o.version), ("policy", toJson o.policy),
    ("started", toJson o.started),
    ("completed", toJson o.completed), ("answers", Json.arr (o.answers.map Sent.json).toArray),
    ("outcome", outcomeCode o.outcome), ("acknowledged", o.acknowledged)]) (Json.str o.read.code)).toArray

def recheckCase (f : Facts) (c : Claim) : Json :=
  vector (Json.mkObj [("context", f.context.code), ("version", toJson f.version), ("kind", f.kind.code),
      ("ids", toJson f.ids), ("items", Json.arr (f.items.map (·.json)).toArray), ("published", toJson f.published),
      ("archived", toJson f.archived), ("policies", Json.arr (f.policies.map fun r => Json.mkObj
        [("number", toJson r.number), ("mode", r.mode.code), ("validity", toJson r.validity),
          ("effective", toJson r.effective)]).toArray),
      ("claim", Json.mkObj [("context", c.context.code), ("asset", c.asset), ("category", c.category),
        ("version", toJson c.version), ("policy", toJson c.policy), ("started", toJson c.started),
        ("completed", toJson c.completed), ("answers", toJson (c.replies.map (·.answer.code))),
        ("outcome", outcomeCode c.outcome), ("acknowledged", c.acknowledged)])])
    (match recheck f c with
      | .error e => Json.mkObj [("refusal", e.code)]
      | .ok r => Json.mkObj [("refusal", ""), ("outcome", r.result.outcome.code), ("issues", toJson r.result.issues),
          ("critical", toJson r.result.critical), ("policy", toJson r.policy), ("device", r.device.code),
          ("superseded", r.superseded), ("differs", r.differs)])

def recheckCases : Array Json := Id.run do
  let answers (a b c : Answer) : List Reply := [⟨a, "", false⟩, ⟨b, "", false⟩, ⟨c, "", false⟩]
  let history : List Revision := [{ number := 1, effective := 0 }, { number := 2, mode := .warn, effective := 20 },
    { number := 3, effective := 40 }]
  let facts : Facts := { policies := history, published := [0, 60] }
  let mut all : Array Json := #[]
  -- Every declared outcome against every mix of answers, under each policy.
  for completed in ([-1, 19, 20, 39, 40] : List Int) do
    for replies in [answers .ok .ok .ok, answers .notOk .ok .ok, answers .ok .notOk .ok,
        answers .notApplicable .notOk .notOk] do
      for outcome in [Outcome.completedOk, .withIssues, .blocking] do
        all := all.push (recheckCase facts { completed, started := -5, replies, outcome := some outcome, policy := 2 })
  for outcome in [some Outcome.completedOk, some .withIssues, some .blocking, none] do
    all := all.push (recheckCase facts
      { outcome, acknowledged := true, completed := 25, replies := answers .ok .notOk .ok })
  -- The version and its followers.
  for completed in ([59, 60, 61] : List Int) do
    for archived in ([none, some 59, some 60, some 61] : List (Option Int)) do
      all := all.push (recheckCase { facts with archived } { completed })
      all := all.push (recheckCase { facts with archived, version := 2 } { completed, version := 2 })
  for version in ([-1, 0, 1, 2, 3] : List Int) do
    all := all.push (recheckCase { facts with version } { version })
    all := all.push (recheckCase facts { version })
  for published in ([[], [0], [0, 0], [5, 4], [0, 5, 4]] : List (List Int)) do
    all := all.push (recheckCase { facts with published } {})
  for policy in ([-1, 0, 1, 3, 4] : List Int) do all := all.push (recheckCase facts { policy })
  for policies in ([[], [{ number := 2, effective := 0 }], [{ number := 1, effective := 11 }],
      [{ number := 1, effective := 9 }, { number := 2, effective := 8 }],
      [{ number := 1, mode := .unknown, effective := 0 }]] : List (List Revision)) do
    all := all.push (recheckCase { facts with policies } {})
  for (started, completed) in ([(9, 10), (10, 10), (11, 10)] : List (Int × Int)) do
    all := all.push (recheckCase facts { started, completed })
  -- The target and the context.
  for (kind, ids) in ([(.organization, []), (.organization, [1]), (.assets, [1]), (.assets, [2, 1]), (.assets, [2]),
      (.assets, [5]), (.assets, []), (.categories, [5]), (.categories, [1]), (.categories, [4, 5]), (.unknown, [1])] :
      List (Kind × List Nat)) do
    all := all.push (recheckCase { facts with kind, ids } {})
  for context in [Context.departure, .return_, .adHoc, .unknown] do
    all := all.push (recheckCase facts { context })
    all := all.push (recheckCase { facts with context } { context })
  for c in ([{ asset := 0 }, { category := 0 }, { replies := [] }, { replies := (answers .ok .ok .ok).take 2 },
      { replies := answers .ok .notApplicable .ok }, { replies := answers .ok .ok .none_ },
      { replies := answers .unknown .ok .ok }] : List Claim) do
    all := all.push (recheckCase facts c)
  return all

def vectors : List Vectors :=
  [⟨"emp4/run-operation", ["B-BR-EMP-439"], operationCases⟩,
   ⟨"emp4/run-recheck", ["B-BR-EMP-440", "B-BR-EMP-441"], recheckCases⟩]

end Abastevo.Emp4Checklist

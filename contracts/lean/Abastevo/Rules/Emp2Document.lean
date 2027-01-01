import Abastevo.Kernel.Contract

/-! EMP-DOC-002 and EMP-DOC-014: the statuses of a private document and the check that decides if its content is ever
served (`docs/enterprise/contract.md`, `internal/modules/document`). -/

namespace Abastevo.Emp2Document

open Lean (Json toJson)

/-! ### The six statuses (B-BR-EMP-219) -/

inductive Dimension | storage | extraction | structure | conference | reconciliation | fiscal
  deriving DecidableEq, Repr

namespace Dimension
def all : List Dimension := [storage, extraction, «structure», conference, reconciliation, fiscal]
def code : Dimension → String
  | storage => "STORAGE" | extraction => "EXTRACTION" | «structure» => "STRUCTURE" | conference => "CONFERENCE"
  | reconciliation => "RECONCILIATION" | fiscal => "FISCAL"
/-- The closed tokens; the first one is the state of a new document. -/
def states : Dimension → List String
  | storage => ["UPLOADING", "RECEIVED", "STORED", "QUARANTINED", "FAILED", "REPLACED", "DELETED"]
  | extraction => ["NONE", "PENDING", "DONE", "FAILED"]
  | «structure» => ["NOT_APPLICABLE", "UNCHECKED", "STRUCTURE_OK", "STRUCTURE_INVALID"]
  | conference => ["UNCONFERRED", "CONFERRED_OK", "DIVERGENT", "ILLEGIBLE"]
  | reconciliation => ["UNALLOCATED", "PARTIALLY_ALLOCATED", "RECONCILED", "OVER_ALLOCATED"]
  | fiscal => ["NOT_CONSULTED", "AUTHORIZED_AS_OF", "CANCELLED_AS_OF", "UNAVAILABLE"]
def next : Dimension → String → List String
  | storage, "UPLOADING" => ["FAILED", "RECEIVED"]
  | storage, "RECEIVED" => ["FAILED", "QUARANTINED", "STORED"]
  | storage, "STORED" | storage, "QUARANTINED" | storage, "REPLACED" => ["DELETED"]
  | extraction, "NONE" | extraction, "FAILED" => ["PENDING"]
  | extraction, "PENDING" => ["DONE", "FAILED"]
  | «structure», "NOT_APPLICABLE" | «structure», "STRUCTURE_INVALID" => ["UNCHECKED"]
  | «structure», "UNCHECKED" => ["STRUCTURE_INVALID", "STRUCTURE_OK"]
  | conference, "UNCONFERRED" => ["CONFERRED_OK", "DIVERGENT", "ILLEGIBLE"]
  | conference, "CONFERRED_OK" => ["DIVERGENT", "ILLEGIBLE", "UNCONFERRED"]
  | conference, "DIVERGENT" => ["CONFERRED_OK", "ILLEGIBLE", "UNCONFERRED"]
  | conference, "ILLEGIBLE" => ["CONFERRED_OK", "DIVERGENT", "UNCONFERRED"]
  | fiscal, "NOT_CONSULTED" | fiscal, "AUTHORIZED_AS_OF" | fiscal, "CANCELLED_AS_OF" | fiscal, "UNAVAILABLE" =>
    ["AUTHORIZED_AS_OF", "CANCELLED_AS_OF", "UNAVAILABLE"]
  | _, _ => []
end Dimension

structure Document where
  status : Dimension → String
  consulted : Option Nat

def new : Document := ⟨fun d => d.states.headD "", none⟩

inductive Refusal | invalid | derived | conflict | transition
  deriving DecidableEq, Repr

structure Command where
  dimension : Dimension
  source : String
  target : String
  consulted : Option Nat

/-- `Document.Apply`. -/
def apply (d : Document) (c : Command) : Except Refusal Document :=
  if !c.dimension.states.contains c.source || !c.dimension.states.contains c.target then .error .invalid
  else if c.dimension = .reconciliation then .error .derived
  else if (c.dimension == .fiscal) != c.consulted.isSome then .error .invalid
  else if d.status c.dimension ≠ c.source then .error .conflict
  else if !(c.dimension.next c.source).contains c.target then .error .transition
  else if c.dimension = .fiscal ∧ d.consulted.any (fun last => c.consulted.getD 0 ≤ last) = true then .error .conflict
  else .ok ⟨fun other => if other = c.dimension then c.target else d.status other,
    if c.dimension = .fiscal then c.consulted else d.consulted⟩

theorem applied {d e : Document} {c : Command} (h : apply d c = .ok e) :
    d.status c.dimension = c.source ∧ c.target ∈ c.dimension.next c.source ∧ c.dimension ≠ .reconciliation ∧
      (c.dimension = .fiscal → ∀ last ∈ d.consulted, last < c.consulted.getD 0) ∧
      e = ⟨fun other => if other = c.dimension then c.target else d.status other,
        if c.dimension = .fiscal then c.consulted else d.consulted⟩ := by
  unfold apply at h
  split at h
  · cases h
  split at h
  · cases h
  rename_i derived
  split at h
  · cases h
  split at h
  · cases h
  rename_i seen
  split at h
  · cases h
  rename_i step
  split at h
  · cases h
  rename_i later
  cases h
  have seen : d.status c.dimension = c.source := Decidable.not_not.mp seen
  simp only [Bool.not_eq_true, Bool.not_eq_false', List.contains_iff_mem] at step
  refine ⟨seen, step, derived, ?_, rfl⟩
  intro fiscal last mem
  simp only [fiscal, true_and, Option.any_eq_true, decide_eq_true_eq, not_exists, not_and, Nat.not_le] at later
  exact later last mem

/-- One command changes one status. What a receipt says about the money, the reading or the tax office never comes
from another status, and the sum of the allocations is never a command. -/
@[rule "B-BR-EMP-219"]
theorem a_command_changes_one_status (d e : Document) (c : Command) (h : apply d c = .ok e) :
    c.dimension ≠ .reconciliation ∧ e.status c.dimension = c.target ∧
      ∀ other, other ≠ c.dimension → e.status other = d.status other := by
  obtain ⟨_, _, derived, _, rfl⟩ := applied h
  exact ⟨derived, by simp, fun other ne => by simp [ne]⟩

theorem only_received_becomes_stored (source : String) (h : "STORED" ∈ Dimension.storage.next source) :
    source = "RECEIVED" := by
  unfold Dimension.next at h
  split at h <;> simp_all

def run (d : Document) : List Command → List Document
  | [] => [d]
  | c :: rest => match apply d c with
    | .ok e => d :: run e rest
    | .error _ => run d rest

/-- Whatever the commands and their order, a document is ready only if it was received before: nothing goes from the
upload straight to stored. -/
@[rule "B-BR-EMP-219"]
theorem a_stored_document_was_received_before (commands : List Command) (d : Document)
    (start : d.status .storage ≠ "STORED")
    (ready : ∃ e ∈ run d commands, e.status .storage = "STORED") :
    ∃ e ∈ run d commands, e.status .storage = "RECEIVED" := by
  induction commands generalizing d with
  | nil => simp only [run, List.mem_singleton, exists_eq_left] at ready; exact absurd ready start
  | cons c rest ih =>
    simp only [run] at ready ⊢
    cases h : apply d c with
    | error r => simp only [h] at ready ⊢; exact ih d start ready
    | ok e =>
      simp only [h, List.mem_cons, exists_eq_or_imp] at ready ⊢
      rcases ready with now | later
      · exact absurd now start
      · by_cases now : e.status .storage = "STORED"
        · left
          obtain ⟨seen, step, _, _, rfl⟩ := applied h
          by_cases storage : c.dimension = .storage
          · simp only [storage, ite_true] at now
            rw [storage] at seen step
            rw [now] at step
            exact seen.trans (only_received_becomes_stored _ step)
          · simp only [Ne.symm storage, ite_false] at now; exact absurd now start
        · exact .inr (ih e now later)

/-- A document that failed or was deleted stays so: no command of any kind moves its storage again. -/
@[rule "B-BR-EMP-219" "B-BR-EMP-252"]
theorem a_failed_or_deleted_document_never_comes_back (d e : Document) (c : Command)
    (over : d.status .storage = "FAILED" ∨ d.status .storage = "DELETED") (h : apply d c = .ok e) :
    e.status .storage = d.status .storage := by
  obtain ⟨seen, step, _, _, rfl⟩ := applied h
  by_cases storage : c.dimension = .storage
  · rw [storage] at seen step
    rcases over with over | over <;> rw [← seen, over] at step <;> simp [Dimension.next] at step
  · simp [Ne.symm storage]

/-! ### Reasons and the check (B-BR-EMP-251, 252, 253, 254) -/

inductive Storage | uploading | received | stored | quarantined | failed | replaced | deleted
  deriving DecidableEq, Repr

inductive Reason | none_ | unsafe_ | unsupported | integrity | exhausted | abandoned
  deriving DecidableEq, Repr

/-- `Reason.Transition`; no reason is the check that passed. -/
def Reason.step : Reason → Storage × Storage
  | .none_ => (.received, .stored)
  | .unsafe_ => (.received, .quarantined)
  | .unsupported | .integrity | .exhausted => (.received, .failed)
  | .abandoned => (.uploading, .failed)

structure Row where
  state : Storage
  reason : Reason
  revision : Nat
  deriving DecidableEq, Repr

/-- What the store answers for the object, and what the inspection says of its bytes. -/
inductive Fetch | same | differs | tooLarge | integrity | outage
  deriving DecidableEq, Repr

inductive Inspection | same | otherType | unsafe_ | unsupported | tooLarge | integrity | outage | edited
  deriving DecidableEq, Repr

/-- `Checker.verdict`; nothing when the check could not be completed. -/
def verdict (f : Fetch) (i : Inspection) : Option Reason :=
  match f with
  | .outage => none
  | .tooLarge | .integrity | .differs => some .integrity
  | .same => match i with
    | .unsafe_ => some .unsafe_
    | .unsupported | .otherType => some .unsupported
    | .tooLarge | .integrity | .edited => some .integrity
    | .outage => none
    | .same => some .none_

inductive Failure | retry | notDue
  deriving DecidableEq, Repr

structure World where
  /-- The row as it is, and as this check read it: another check may have settled it in between. -/
  row : Row
  seen : Row
  /-- The upload session is past its close and its grace. -/
  abandoned : Bool
  fetch : Fetch
  inspection : Inspection
  /-- The database takes the settlement, and the store removes an object. -/
  writes : Bool
  removes : Bool

/-- `Settle`: it writes only on the row that the check read. -/
def settleRow (row seen : Row) (reason : Reason) : Row :=
  if row.state = reason.step.1 ∧ row.revision = seen.revision then ⟨reason.step.2, reason, row.revision + 1⟩ else row

structure Result where
  row : Row
  /-- The state that the caller is told. -/
  told : Row
  error : Option Failure
  removed : Bool
  deriving Repr

def settle (w : World) (reason : Reason) : Result :=
  if w.writes then
    let row := settleRow w.row w.seen reason
    ⟨row, row, if row.state = .failed ∧ w.removes = false then some .retry else none,
      row.state = .failed ∧ w.removes = true⟩
  else ⟨w.row, w.seen, some .retry, false⟩

/-- `Checker.Converge`. -/
def converge (w : World) (final : Bool) : Result :=
  match w.seen.state with
  | .received => match verdict w.fetch w.inspection with
    | some reason => settle w reason
    | none => if final then settle w .exhausted else ⟨w.row, w.seen, some .retry, false⟩
  | .uploading => if w.abandoned then settle w .abandoned else ⟨w.row, w.seen, some .notDue, false⟩
  | .failed => ⟨w.row, w.seen, if w.removes then none else some .retry, w.removes⟩
  | _ => ⟨w.row, w.seen, none, false⟩

theorem settled_row (w : World) (reason : Reason) : (settle w reason).row = w.row ∨
    ((settle w reason).row = ⟨reason.step.2, reason, w.row.revision + 1⟩ ∧ w.row.state = reason.step.1 ∧
      w.row.revision = w.seen.revision ∧ w.writes = true) := by
  unfold settle
  by_cases ok : w.writes = true
  · simp only [ok, ite_true, settleRow]
    split
    · rename_i h; exact .inr ⟨rfl, h.1, h.2, trivial⟩
    · exact .inl rfl
  · simp [ok]

/-- One check either leaves the row as it is or makes exactly one step from the row that it read. -/
theorem one_step (w : World) (final : Bool) : (converge w final).row = w.row ∨
    ∃ reason : Reason, (converge w final).row = ⟨reason.step.2, reason, w.row.revision + 1⟩ ∧
      w.row.state = reason.step.1 ∧ w.row.revision = w.seen.revision ∧ w.seen.state = reason.step.1 ∧
      (reason = .abandoned → w.abandoned = true) ∧
      (reason ≠ .abandoned → reason ≠ .exhausted → verdict w.fetch w.inspection = some reason) ∧
      (reason = .exhausted → final = true ∧ verdict w.fetch w.inspection = none) := by
  have go (reason : Reason) (seen : w.seen.state = reason.step.1) (a : reason = .abandoned → w.abandoned = true)
      (b : reason ≠ .abandoned → reason ≠ .exhausted → verdict w.fetch w.inspection = some reason)
      (c : reason = .exhausted → final = true ∧ verdict w.fetch w.inspection = none) :
      (settle w reason).row = w.row ∨ ∃ why : Reason, (settle w reason).row = ⟨why.step.2, why, w.row.revision + 1⟩ ∧
        w.row.state = why.step.1 ∧ w.row.revision = w.seen.revision ∧ w.seen.state = why.step.1 ∧
        (why = .abandoned → w.abandoned = true) ∧
        (why ≠ .abandoned → why ≠ .exhausted → verdict w.fetch w.inspection = some why) ∧
        (why = .exhausted → final = true ∧ verdict w.fetch w.inspection = none) := by
    rcases settled_row w reason with same | ⟨row, state, revision, _⟩
    · exact .inl same
    · exact .inr ⟨reason, row, state, revision, seen, a, b, c⟩
  unfold converge
  cases seen : w.seen.state <;> simp only [] <;> try exact .inl trivial
  · by_cases due : w.abandoned = true
    · simp only [due, ite_true]
      have := go .abandoned seen (fun _ => due) (by simp) (by simp)
      simpa only [seen, due] using this
    · simp [due]
  · cases v : verdict w.fetch w.inspection with
    | some reason =>
      simp only []
      have closed : reason.step.1 = .received ∧ reason ≠ .abandoned ∧ reason ≠ .exhausted := by
        unfold verdict at v
        cases f : w.fetch <;> simp only [f] at v <;> first | (cases v; done) | (cases v; decide) | skip
        cases i : w.inspection <;> simp only [i] at v <;> cases v <;> decide
      have := go reason (by rw [seen, closed.1]) (fun h => absurd h closed.2.1) (fun _ _ => v)
        (fun h => absurd h closed.2.2)
      simpa only [seen, v] using this
    | none =>
      cases final
      · exact .inl rfl
      · simp only [ite_true]
        have := go .exhausted seen (by simp) (by simp) (fun _ => ⟨rfl, v⟩)
        simpa only [seen, v] using this

/-- A document becomes ready only from the state received, and only when the store gave back the very bytes that were
declared and the inspection found a clean file of the declared type. Everything else ends in another state. -/
@[rule "B-BR-EMP-251" "B-BR-EMP-253"]
theorem only_checked_bytes_become_ready (w : World) (final : Bool) (before : w.row.state ≠ .stored)
    (ready : (converge w final).row.state = .stored) :
    w.row.state = .received ∧ w.fetch = .same ∧ w.inspection = .same := by
  rcases one_step w final with same | ⟨reason, row, state, _, _, _, judged, exhausted⟩
  · rw [same] at ready; exact absurd ready before
  · rw [row] at ready
    cases reason <;> simp only [Reason.step, reduceCtorEq] at ready
    have v := judged (by simp) (by simp)
    refine ⟨state, ?_⟩
    unfold verdict at v
    cases f : w.fetch <;> simp only [f, Option.some.injEq, reduceCtorEq] at v
    cases i : w.inspection <;> simp_all

/-- Each document ends in one state with the reason of that step: a dangerous file is isolated, any other refusal
fails, and a file that passed has no reason. -/
@[rule "B-BR-EMP-252"]
theorem a_refusal_keeps_its_true_reason (w : World) (final : Bool) (changed : (converge w final).row ≠ w.row) :
    let row := (converge w final).row
    (row.state = .quarantined ↔ row.reason = .unsafe_) ∧ (row.state = .stored ↔ row.reason = .none_) ∧
      (row.reason = .unsafe_ → w.inspection = .unsafe_ ∧ w.fetch = .same) ∧
      (row.state = .failed ∨ row.state = .quarantined ∨ row.state = .stored) := by
  rcases one_step w final with same | ⟨reason, row, _, _, _, _, judged, _⟩
  · exact absurd same changed
  · simp only [row]
    refine ⟨by cases reason <;> simp [Reason.step], by cases reason <;> simp [Reason.step], ?_,
      by cases reason <;> simp [Reason.step]⟩
    intro is
    subst is
    have v := judged (by simp) (by simp)
    unfold verdict at v
    cases f : w.fetch <;> simp only [f, Option.some.injEq, reduceCtorEq] at v
    cases i : w.inspection <;> simp_all

/-- What ended stays: a document that is ready, isolated, failed, replaced or deleted is never changed by a check. -/
@[rule "B-BR-EMP-252" "B-BR-EMP-253"]
theorem a_check_never_changes_what_ended (w : World) (final : Bool)
    (over : w.row.state ≠ .received ∧ w.row.state ≠ .uploading) : (converge w final).row = w.row := by
  rcases one_step w final with same | ⟨reason, _, state, _⟩
  · exact same
  · cases reason <;> simp only [Reason.step] at state <;> simp_all

/-- Two checks that read the same row settle it once: the second one finds another revision and only tells it. -/
@[rule "B-BR-EMP-253"]
theorem two_checks_of_one_row_settle_it_once (first second : World) (a b : Bool)
    (row : second.row = (converge first a).row)
    (seen : second.seen = first.seen) (same : first.row = first.seen) (settled : (converge first a).row ≠ first.row) :
    (converge second b).row = (converge first a).row := by
  rcases one_step first a with none_ | ⟨_, one, _⟩
  · exact absurd none_ settled
  · rcases one_step second b with none_ | ⟨_, _, _, revision, _⟩
    · rw [none_, row]
    · rw [row, one, seen, ← same] at revision
      simp only [] at revision; omega

/-- A store or an inspection that does not answer writes nothing and asks for another try; only the last try closes. -/
@[rule "B-BR-EMP-253"]
theorem an_outage_writes_nothing_before_the_last_try (w : World) (received : w.seen.state = .received)
    (outage : verdict w.fetch w.inspection = none) :
    (converge w false).row = w.row ∧ (converge w false).error = some .retry ∧
      (w.row = w.seen → w.writes = true → (converge w true).row = ⟨.failed, .exhausted, w.row.revision + 1⟩) := by
  refine ⟨by simp [converge, received, outage], by simp [converge, received, outage], ?_⟩
  intro same writes
  simp [converge, received, outage, settle, writes, settleRow, Reason.step, same]

/-- The object of a failed document goes, and the object of any other one stays. -/
@[rule "B-BR-EMP-252"]
theorem only_the_object_of_a_failed_document_is_removed (w : World) (final : Bool) (current : w.row = w.seen)
    (gone : (converge w final).removed = true) : (converge w final).row.state = .failed := by
  unfold converge at gone ⊢
  cases seen : w.seen.state <;> simp only [seen] at gone ⊢ <;> try (cases gone; done)
  · by_cases due : w.abandoned = true
    · simp only [due, ite_true] at gone ⊢
      unfold settle at gone ⊢
      split at gone <;> simp_all
    · simp [due] at gone
  · cases v : verdict w.fetch w.inspection <;> simp only [v] at gone ⊢
    · cases final <;> simp only [ite_true, Bool.false_eq_true, ite_false] at gone ⊢
      unfold settle at gone ⊢
      split at gone <;> simp_all
    · unfold settle at gone ⊢
      split at gone <;> simp_all
  · rw [current, seen]

/-- An upload that is still open is never closed, and one that nobody finished is closed as abandoned. -/
@[rule "B-BR-EMP-254"]
theorem an_upload_is_closed_only_after_its_time (w : World) (final : Bool) (waiting : w.seen.state = .uploading) :
    (w.abandoned = false → (converge w final).row = w.row ∧ (converge w final).error = some .notDue) ∧
      (w.abandoned = true → w.row = w.seen → w.writes = true →
        (converge w final).row = ⟨.failed, .abandoned, w.row.revision + 1⟩) := by
  constructor
  · intro open_; simp [converge, waiting, open_]
  · intro due same writes; simp [converge, waiting, due, settle, writes, settleRow, Reason.step, same]

/-! ### The permission to upload (B-BR-EMP-254) -/

def window : Int := 86400
def permission : Int := 300

/-- `Service.Create`: a document that waits for its bytes gets a permission of five minutes, if the 24 hours of the
declaration do not end before. All in seconds. -/
def upload (declared now : Int) (waiting : Bool) : Option Int :=
  if waiting = true ∧ now + permission ≤ declared + window then some (now + permission) else none

@[rule "B-BR-EMP-254"]
theorem a_permission_never_outlives_the_upload (declared now until_ : Int) (waiting : Bool)
    (h : upload declared now waiting = some until_) :
    waiting = true ∧ until_ ≤ declared + 86400 ∧ until_ = now + 300 := by
  unfold upload permission window at h
  split at h
  · rename_i ok
    cases h
    exact ⟨ok.1, ok.2, rfl⟩
  · cases h

/-! ### Cases -/

def Refusal.code : Refusal → String
  | .invalid => "INVALID" | .derived => "DERIVED" | .conflict => "CONFLICT" | .transition => "TRANSITION"

def statusCases : Array Json := Id.run do
  let mut out := #[]
  let one (dimension : Dimension) (path : List String) (source target : String) (last asked : Option Nat) : Json :=
    let current := path.getLastD (dimension.states.headD "")
    let d : Document := ⟨fun other => if other = dimension then current else other.states.headD "", last⟩
    let at_ (t : Option Nat) : Json := (t.map toJson).getD Json.null
    vector (Json.mkObj [("dimension", dimension.code), ("path", toJson path), ("last", at_ last), ("from", source),
        ("to", target), ("consulted", at_ asked)])
      (match apply d ⟨dimension, source, target, asked⟩ with
        | .error e => Json.mkObj [("error", e.code)]
        | .ok e => Json.mkObj [("error", ""),
            ("statuses", Json.arr
              ((Dimension.all.filter (· ≠ .reconciliation)).map fun d => Json.str (e.status d)).toArray)])
  -- A way of commands to every state; a replaced document has its own command and is not reached here.
  let ways : List (Dimension × List (List String)) := [
    (.storage, [[], ["RECEIVED"], ["RECEIVED", "STORED"], ["RECEIVED", "QUARANTINED"], ["FAILED"],
      ["RECEIVED", "STORED", "DELETED"]]),
    (.extraction, [[], ["PENDING"], ["PENDING", "DONE"], ["PENDING", "FAILED"]]),
    (.structure, [[], ["UNCHECKED"], ["UNCHECKED", "STRUCTURE_OK"], ["UNCHECKED", "STRUCTURE_INVALID"]]),
    (.conference, [[], ["CONFERRED_OK"], ["DIVERGENT"], ["ILLEGIBLE"]])]
  for (dimension, paths) in ways do
    for path in paths do
      let current := path.getLastD (dimension.states.headD "")
      for target in dimension.states do
        out := out.push (one dimension path current target none none)
    let first := dimension.states.headD ""
    let second := (dimension.states.drop 1).headD ""
    out := out.push (one dimension [] second first none none)
    out := out.push (one dimension [] first "VALIDATED" none none)
    out := out.push (one dimension [] first "" none none)
    out := out.push (one dimension [] first second none (some 50))
  for target in Dimension.reconciliation.states do
    out := out.push (one .reconciliation [] "UNALLOCATED" target none none)
  for target in Dimension.fiscal.states do
    out := out.push (one .fiscal [] "NOT_CONSULTED" target none (some 50))
    out := out.push (one .fiscal [] "NOT_CONSULTED" target none none)
    for source in ["AUTHORIZED_AS_OF", "CANCELLED_AS_OF", "UNAVAILABLE"] do
      for asked in [49, 50, 51] do
        out := out.push (one .fiscal [source] source target (some 50) (some asked))
  return out

def Storage.code : Storage → String
  | .uploading => "UPLOADING" | .received => "RECEIVED" | .stored => "STORED" | .quarantined => "QUARANTINED"
  | .failed => "FAILED" | .replaced => "REPLACED" | .deleted => "DELETED"
def Reason.code : Reason → String
  | .none_ => "" | .unsafe_ => "UNSAFE_CONTENT" | .unsupported => "UNSUPPORTED_CONTENT"
  | .integrity => "INTEGRITY_MISMATCH" | .exhausted => "CHECK_ATTEMPTS_EXHAUSTED" | .abandoned => "UPLOAD_ABANDONED"
def Fetch.code : Fetch → String
  | .same => "same" | .differs => "differs" | .tooLarge => "too-large" | .integrity => "integrity" | .outage => "outage"
def Inspection.code : Inspection → String
  | .same => "same" | .otherType => "other-type" | .unsafe_ => "unsafe" | .unsupported => "unsupported"
  | .tooLarge => "too-large" | .integrity => "integrity" | .outage => "outage" | .edited => "edited"

def Row.json (r : Row) : Json :=
  Json.mkObj [("state", r.state.code), ("reason", r.reason.code), ("revision", (r.revision : Nat))]

def checkCases : Array Json := Id.run do
  let mut out := #[]
  let one (w : World) (final : Bool) : Json :=
    let r := converge w final
    vector (Json.mkObj [("row", w.row.json), ("seen", w.seen.json), ("abandoned", w.abandoned),
        ("fetch", w.fetch.code), ("inspection", w.inspection.code), ("writes", w.writes), ("removes", w.removes),
        ("final", final)])
      (Json.mkObj [("row", r.row.json), ("state", r.told.state.code), ("reason", r.told.reason.code),
        ("error", match r.error with | none => "" | some .retry => "RETRY" | some .notDue => "NOT_DUE"),
        ("removed", r.removed)])
  let received : Row := ⟨.received, .none_, 2⟩
  let base : World := ⟨received, received, false, .same, .same, true, true⟩
  for final in [false, true] do
    for removes in [true, false] do
      for fetch in [Fetch.same, .differs, .tooLarge, .integrity, .outage] do
        out := out.push (one { base with fetch, removes } final)
      for inspection in [Inspection.otherType, .unsafe_, .unsupported, .tooLarge, .integrity, .outage, .edited] do
        out := out.push (one { base with inspection, removes } final)
        out := out.push (one { base with inspection, removes, writes := false } final)
      -- Other bytes than the declared ones: the content is not judged, whatever the inspection would say.
      for inspection in [Inspection.unsafe_, .unsupported, .outage] do
        out := out.push (one { base with fetch := .differs, inspection, removes } final)
      let ended : List Row := [⟨.stored, .none_, 3⟩, ⟨.quarantined, .unsafe_, 3⟩, ⟨.failed, .integrity, 3⟩,
        ⟨.failed, .abandoned, 2⟩, ⟨.replaced, .none_, 4⟩, ⟨.deleted, .none_, 4⟩]
      for row in ended do
        out := out.push (one { base with row, seen := row, removes } final)
        -- Another check settled the row between the reading and the writing of this one.
        out := out.push (one { base with row, removes } final)
        out := out.push (one { base with row, removes, inspection := .unsupported } final)
      for abandoned in [false, true] do
        let waiting : Row := ⟨.uploading, .none_, 1⟩
        out := out.push (one { base with row := waiting, seen := waiting, abandoned, removes } final)
        out := out.push (one { base with row := received, seen := waiting, abandoned, removes } final)
      out := out.push (one { base with row := ⟨.received, .none_, 3⟩, removes } final)
  return out

def permissionCases : Array Json := Id.run do
  let mut out := #[]
  for storage in [Storage.uploading, .received, .stored, .failed] do
    for now in [0, 1, 86099, 86100, 86101, 86399, 86400, 86401] do
      let until_ := upload 0 now (storage == .uploading)
      out := out.push (vector (Json.mkObj [("storage", storage.code), ("now", toJson (now : Int))])
        (Json.mkObj [("granted", until_.isSome), ("until", toJson (until_.getD 0))]))
  return out

def vectors : List Vectors :=
  [ ⟨"emp2/document-status", ["B-BR-EMP-219"], statusCases⟩,
    ⟨"emp2/document-check", ["B-BR-EMP-251", "B-BR-EMP-252", "B-BR-EMP-253", "B-BR-EMP-254"], checkCases⟩,
    ⟨"emp2/upload-permission", ["B-BR-EMP-254"], permissionCases⟩ ]

end Abastevo.Emp2Document

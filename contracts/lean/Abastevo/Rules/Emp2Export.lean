import Abastevo.Kernel.Contract

/-! EMP-RPT-001 and EMP-RPT-002: the files that a company takes out of the product
(`docs/enterprise/contract.md`, `internal/modules/orgexport`). -/

namespace Abastevo.Emp2Export

open Lean (Json toJson)

/-! ### The life of a job (B-BR-EMP-228, 230) -/

inductive State | queued | running | ready | expired | failed
  deriving DecidableEq, Repr

namespace State
def all : List State := [queued, running, ready, expired, failed]
def next : State → List State
  | queued => [running, failed]
  | running => [queued, ready, failed]
  | ready => [expired]
  | expired | failed => []
end State

/-- Every state that a job can have after another one, in any number of steps. -/
inductive Later : State → State → Prop
  | here (s : State) : Later s s
  | step {a b c : State} : b ∈ a.next → Later b c → Later a c

/-- A file that expired or failed is never offered again. -/
@[rule "B-BR-EMP-230"]
theorem an_expired_or_failed_file_never_comes_back (s : State) (over : s = .expired ∨ s = .failed) (later : State)
    (h : Later s later) : later = s := by
  cases h with
  | here => rfl
  | step edge _ => rcases over with rfl | rfl <;> simp [State.next] at edge

/-- A job is ready only after somebody worked on it: it never goes there from the queue. -/
@[rule "B-BR-EMP-229"]
theorem only_a_running_job_becomes_ready (s : State) (h : .ready ∈ s.next) : s = .running := by
  cases s <;> simp_all [State.next]

/-! ### One attempt of the worker (B-BR-EMP-228, 229) -/

inductive Failure | none_ | tooLarge | rightsLost | formatUnavailable | exhausted
  deriving DecidableEq, Repr

inductive Rights | held | lost | outage
  deriving DecidableEq, Repr

inductive Made | file | tooLarge | rightsLost | error
  deriving DecidableEq, Repr

inductive Previous | none_ | same | other
  deriving DecidableEq, Repr

inductive Put | verified | mismatch | error
  deriving DecidableEq, Repr

structure Attempt where
  /-- Which attempt it is, from 1. -/
  number : Nat
  registered : Bool := true
  rights : Rights := .held
  made : Made := .file
  previous : Previous := .none_
  deletes : Bool := true
  /-- This worker still holds the job. -/
  lease : Bool := true
  put : Put := .verified
  publishes : Bool := true
  deriving Repr

inductive Answer | done | retry | busy
  deriving DecidableEq, Repr

structure After where
  state : State
  failure : Failure
  answer : Answer
  /-- The objects that are in the store: the one of an earlier attempt and the one of this attempt. -/
  old : Bool
  new : Bool
  deriving DecidableEq, Repr

def attempts : Nat := 3

def Attempt.hadOld (a : Attempt) : Bool := a.previous == .other
def Attempt.hadNew (a : Attempt) : Bool := a.previous == .same

/-- Every write is fenced: without the lease the job stays as its new holder has it. -/
def Attempt.fail (a : Attempt) (why : Failure) (old new : Bool) : After :=
  if a.lease then ⟨.failed, why, .done, old, new⟩ else ⟨.running, .none_, .busy, old, new⟩

/-- `Worker.retry`: the last attempt has no other after it. -/
def Attempt.retry (a : Attempt) (old new : Bool) : After :=
  if attempts ≤ a.number then a.fail .exhausted old new
  else if a.lease then ⟨.queued, .none_, .retry, old, new⟩ else ⟨.running, .none_, .busy, old, new⟩

/-- `Worker.Build`, from the claim of the job on. -/
def build (a : Attempt) : After :=
  let old := a.hadOld
  let new := a.hadNew
  if !a.registered then a.fail .formatUnavailable old new
  else match a.rights with
    | .lost => a.fail .rightsLost old new
    | .outage => a.retry old new
    | .held => match a.made with
      | .tooLarge => a.fail .tooLarge old new
      | .rightsLost => a.fail .rightsLost old new
      | .error => a.retry old new
      | .file =>
        if old && !a.deletes then a.retry old new
        else if !a.lease then ⟨.running, .none_, .busy, false, new⟩
        else match a.put with
          | .mismatch => a.retry false (new && !a.deletes)
          | .error => a.retry false new
          | .verified => if a.publishes then ⟨.ready, .none_, .done, false, true⟩ else a.retry false true

/-- The four ways in which an attempt ends. -/
theorem ways (a : Attempt) :
    (∃ why old new, build a = a.fail why old new ∧ why ≠ .exhausted) ∨ (∃ old new, build a = a.retry old new) ∨
      (a.lease = false ∧ ∃ new, build a = ⟨.running, .none_, .busy, false, new⟩) ∨
      (build a = ⟨.ready, .none_, .done, false, true⟩ ∧ a.registered = true ∧ a.rights = .held ∧ a.made = .file ∧
        a.put = .verified ∧ a.lease = true) := by
  unfold build
  simp only []
  split
  · exact .inl ⟨_, _, _, rfl, by simp⟩
  rename_i registered
  split
  · exact .inl ⟨_, _, _, rfl, by simp⟩
  · exact .inr (.inl ⟨_, _, rfl⟩)
  rename_i held
  split
  · exact .inl ⟨_, _, _, rfl, by simp⟩
  · exact .inl ⟨_, _, _, rfl, by simp⟩
  · exact .inr (.inl ⟨_, _, rfl⟩)
  rename_i made
  split
  · exact .inr (.inl ⟨_, _, rfl⟩)
  split
  · rename_i lease; exact .inr (.inr (.inl ⟨by simpa using lease, _, rfl⟩))
  rename_i lease
  split
  · exact .inr (.inl ⟨_, _, rfl⟩)
  · exact .inr (.inl ⟨_, _, rfl⟩)
  rename_i verified
  split
  · exact .inr (.inr (.inr ⟨rfl, by simpa using registered, held, made, verified, by simpa using lease⟩))
  · exact .inr (.inl ⟨_, _, rfl⟩)

theorem fail_held (a : Attempt) (h : a.lease = true) (why : Failure) (old new : Bool) :
    a.fail why old new = ⟨.failed, why, .done, old, new⟩ := by simp [Attempt.fail, h]
theorem fail_lost (a : Attempt) (h : a.lease = false) (why : Failure) (old new : Bool) :
    a.fail why old new = ⟨.running, .none_, .busy, old, new⟩ := by simp [Attempt.fail, h]
theorem retry_lost (a : Attempt) (h : a.lease = false) (old new : Bool) :
    a.retry old new = ⟨.running, .none_, .busy, old, new⟩ := by simp [Attempt.retry, fail_lost, h]
theorem retry_last (a : Attempt) (h : a.lease = true) (last : 3 ≤ a.number) (old new : Bool) :
    a.retry old new = ⟨.failed, .exhausted, .done, old, new⟩ := by simp [Attempt.retry, attempts, fail_held, h, last]
theorem retry_early (a : Attempt) (h : a.lease = true) (early : a.number < 3) (old new : Bool) :
    a.retry old new = ⟨.queued, .none_, .retry, old, new⟩ := by
  simp [Attempt.retry, attempts, h, show ¬ 3 ≤ a.number by omega]

/-- A job is ready only when all of it went well: the format exists, the person still had the rights before and while
the rows were read, the whole file fitted, the stored copy is the same and this worker still held the job. An object
of an earlier attempt is gone then, so a job never has two files. -/
@[rule "B-BR-EMP-228" "B-BR-EMP-229" "B-BR-EMP-258"]
theorem a_job_is_ready_only_when_everything_went_well (a : Attempt) (h : (build a).state = .ready) :
    a.registered = true ∧ a.rights = .held ∧ a.made = .file ∧ a.put = .verified ∧ a.lease = true ∧
      (build a).new = true ∧ (build a).old = false := by
  rcases ways a with ⟨why, old, new, is, _⟩ | ⟨old, new, is⟩ | ⟨_, new, is⟩ | ⟨is, all⟩
  · rw [is] at h
    cases lease : a.lease
    · rw [fail_lost a lease] at h; cases h
    · rw [fail_held a lease] at h; cases h
  · rw [is] at h
    cases lease : a.lease
    · rw [retry_lost a lease] at h; cases h
    · by_cases last : 3 ≤ a.number
      · rw [retry_last a lease last] at h; cases h
      · rw [retry_early a lease (by omega)] at h; cases h
  · rw [is] at h; cases h
  · rw [is]; exact ⟨all.1, all.2.1, all.2.2.1, all.2.2.2.1, all.2.2.2.2, rfl, rfl⟩

/-- Whoever lost a right gets no file, however far the work was: the job ends, says why, and this attempt has stored
nothing. -/
@[rule "B-BR-EMP-228" "B-BR-EMP-249"]
theorem lost_rights_end_the_job_without_a_file (a : Attempt) (known : a.registered = true) (held : a.lease = true)
    (lost : a.rights = .lost ∨ (a.rights = .held ∧ a.made = .rightsLost)) :
    (build a).state = .failed ∧ (build a).failure = .rightsLost ∧ (build a).new = a.hadNew := by
  rcases lost with lost | ⟨had, lost⟩ <;> simp [build, Attempt.fail, *]

/-- A file above a ceiling is a failure with its own name. It is never cut and never tried again. -/
@[rule "B-BR-EMP-228" "B-BR-EMP-258"]
theorem a_file_above_the_ceiling_is_never_cut (a : Attempt) (known : a.registered = true) (held : a.lease = true)
    (had : a.rights = .held) (large : a.made = .tooLarge) :
    (build a).state = .failed ∧ (build a).failure = .tooLarge ∧ (build a).answer = .done := by
  simp [build, Attempt.fail, *]

/-- The third attempt settles the job, and before it a passing problem only puts the job back in the queue. -/
@[rule "B-BR-EMP-228"]
theorem the_third_attempt_settles_the_job (a : Attempt) (held : a.lease = true) :
    (3 ≤ a.number → (build a).state = .ready ∨ (build a).state = .failed) ∧
      (a.number < 3 → (build a).failure ≠ .exhausted) := by
  rcases ways a with ⟨why, old, new, is, named⟩ | ⟨old, new, is⟩ | ⟨lost, _⟩ | ⟨is, _⟩
  · rw [is, fail_held a held]; exact ⟨fun _ => .inr rfl, fun _ => named⟩
  · rw [is]
    refine ⟨fun last => ?_, fun early => ?_⟩
    · rw [retry_last a held last]; exact .inr rfl
    · rw [retry_early a held early]; simp
  · rw [held] at lost; cases lost
  · rw [is]; exact ⟨fun _ => .inl rfl, fun _ => by decide⟩

/-- A worker that lost the job changes nothing of it: the other one that holds it decides. -/
@[rule "B-BR-EMP-228" "B-BR-EMP-229"]
theorem a_worker_without_the_job_settles_nothing (a : Attempt) (lost : a.lease = false) :
    (build a).state = .running ∧ (build a).failure = .none_ ∧ (build a).answer = .busy := by
  rcases ways a with ⟨why, old, new, is, _⟩ | ⟨old, new, is⟩ | ⟨_, new, is⟩ | ⟨_, _, _, _, _, held⟩
  · rw [is, fail_lost a lost]; exact ⟨rfl, rfl, rfl⟩
  · rw [is, retry_lost a lost]; exact ⟨rfl, rfl, rfl⟩
  · rw [is]; exact ⟨rfl, rfl, rfl⟩
  · rw [lost] at held; cases held

/-! ### The file while it is written (B-BR-EMP-227, 228, 258) -/

inductive Op
  | write (bytes : Nat)
  | row (bytes : Nat)
  | count
  deriving Repr

def Op.bytes : Op → Nat | .write n => n | .row n => n | .count => 0
def Op.rows : Op → Nat | .write _ => 0 | .row _ => 1 | .count => 1

structure Limits where
  rows : Nat
  bytes : Nat
  deriving Repr

/-- `Sink`; `none` after the first refusal, whatever comes later. -/
def put (l : Limits) (s : Option (Nat × Nat)) (op : Op) : Option (Nat × Nat) :=
  s.bind fun (rows, bytes) =>
    if bytes + op.bytes ≤ l.bytes ∧ (op.rows = 1 → rows < l.rows) then some (rows + op.rows, bytes + op.bytes) else none

def result (l : Limits) (ops : List Op) : Option (Nat × Nat) :=
  (ops.foldl (put l) (some (0, 0))).filter fun f => decide (0 < f.2)

def total (f : Op → Nat) (ops : List Op) : Nat := (ops.map f).sum

theorem after_a_refusal (l : Limits) (ops : List Op) : ops.foldl (put l) none = none := by
  induction ops with
  | nil => rfl
  | cons op rest ih => simpa [List.foldl_cons, put] using ih

theorem all_or_nothing (l : Limits) (ops : List Op) (rows bytes : Nat) (f : Nat × Nat)
    (h : ops.foldl (put l) (some (rows, bytes)) = some f) (r : rows ≤ l.rows) (b : bytes ≤ l.bytes) :
    f = (rows + total Op.rows ops, bytes + total Op.bytes ops) ∧ f.1 ≤ l.rows ∧ f.2 ≤ l.bytes := by
  induction ops generalizing rows bytes with
  | nil => cases h; exact ⟨rfl, r, b⟩
  | cons op rest ih =>
    simp only [List.foldl_cons, put, Option.bind_some] at h
    split at h
    · rename_i fits
      have small : rows + op.rows ≤ l.rows := by
        cases op <;> simp only [Op.rows] at fits ⊢ <;> first | omega | exact fits.2 trivial
      have := ih _ _ h small fits.1
      refine ⟨?_, this.2⟩
      rw [this.1]
      simp only [total, List.map_cons, List.sum_cons, Prod.mk.injEq]; omega
    · rw [after_a_refusal] at h; cases h

/-- A file that exists holds every row and every byte that was written, and is inside its two ceilings. One write
above a ceiling leaves no file, so nobody receives a part that looks like the whole. -/
@[rule "B-BR-EMP-227" "B-BR-EMP-228" "B-BR-EMP-258"]
theorem a_file_holds_everything_or_does_not_exist (l : Limits) (ops : List Op) (f : Nat × Nat)
    (h : result l ops = some f) :
    f = (total Op.rows ops, total Op.bytes ops) ∧ f.1 ≤ l.rows ∧ f.2 ≤ l.bytes := by
  simp only [result, Option.filter_eq_some_iff] at h
  have := all_or_nothing l ops 0 0 f h.1 (Nat.zero_le _) (Nat.zero_le _)
  simpa using this

/-- `Limits.Validate`: a format may lower a ceiling and never raise it. The time is in milliseconds. -/
def limitsOk (rows bytes milliseconds : Int) : Bool :=
  decide (1 ≤ rows ∧ rows ≤ 500000 ∧ 1 ≤ bytes ∧ bytes ≤ 16777216 ∧ 1000 ≤ milliseconds ∧ milliseconds ≤ 120000)

/-- No export is larger or longer than the common ceilings, whatever its format says. -/
@[rule "B-BR-EMP-227"]
theorem no_format_raises_the_ceilings (rows bytes milliseconds : Nat) (ops : List Op) (f : Nat × Nat)
    (ok : limitsOk rows bytes milliseconds = true) (h : result ⟨rows, bytes⟩ ops = some f) :
    f.1 ≤ 500000 ∧ f.2 ≤ 16 * 1024 * 1024 ∧ milliseconds ≤ 120000 := by
  simp only [limitsOk, decide_eq_true_eq] at ok
  have := a_file_holds_everything_or_does_not_exist _ _ _ h
  simp only at this
  omega

/-! ### A text cell of the table (B-BR-EMP-256) -/

def starts : List Char := ['=', '+', '-', '@', '\t', '\r', '\n', '\'']

/-- `InertText` and `RecoverText`. -/
def inert : List Char → List Char
  | [] => []
  | c :: rest => if starts.contains c then '\'' :: c :: rest else c :: rest
def recover : List Char → List Char
  | [] => []
  | c :: rest => if c = '\'' then rest else c :: rest

/-- No text of a person or a station can start a formula in the program that opens the table. -/
@[rule "B-BR-EMP-256"]
theorem a_text_cell_never_starts_a_formula (text : List Char) :
    ∀ c ∈ (inert text).head?, c ∉ ['=', '+', '-', '@', '\t', '\r', '\n'] := by
  intro c first
  cases text with
  | nil => simp [inert] at first
  | cons a rest =>
    rw [show inert (a :: rest) = if starts.contains a then '\'' :: a :: rest else a :: rest from rfl] at first
    split at first
    · simp only [List.head?_cons, Option.mem_def, Option.some.injEq] at first; subst first; decide
    · rename_i plain
      simp only [List.head?_cons, Option.mem_def, Option.some.injEq] at first; subst first
      simp only [starts, List.contains_iff_mem, List.mem_cons, not_or] at plain
      simp only [List.mem_cons, List.not_mem_nil, or_false, not_or]
      exact ⟨plain.1, plain.2.1, plain.2.2.1, plain.2.2.2.1, plain.2.2.2.2.1, plain.2.2.2.2.2.1, plain.2.2.2.2.2.2.1⟩

/-- Nothing is lost by it: the reader gets back the very text that was stored. -/
@[rule "B-BR-EMP-256"]
theorem the_stored_text_comes_back (text : List Char) : recover (inert text) = text := by
  cases text with
  | nil => rfl
  | cons a rest =>
    rw [show inert (a :: rest) = if starts.contains a then '\'' :: a :: rest else a :: rest from rfl]
    split
    · simp [recover]
    · rename_i plain
      have : a ≠ '\'' := by intro h; subst h; exact plain (by decide)
      simp [recover, this]

/-! ### The delivery (B-BR-EMP-230) -/

inductive Check | same | otherFile | notReady | expired | notFound
  deriving DecidableEq, Repr

structure Delivery where
  /-- The link is asked for, or the link is used. -/
  opens : Bool
  first : Check
  /-- The link is of this person and file and is still valid, at the start and at the end. -/
  link : Bool
  linkAfter : Bool
  /-- The stored bytes are the ones of the record. -/
  stored : Bool
  recorded : Bool
  again : Check

inductive Told | served | notReady | expired | notFound | unavailable
  deriving DecidableEq, Repr

def Check.refusal : Check → Told
  | .notReady => .notReady | .expired => .expired | .otherFile | .notFound | .same => .notFound

/-- `Service.Access` and `Service.Open`: the answer and the lines written in the trail. -/
def deliver (d : Delivery) : Told × Nat :=
  if d.first ≠ .same then (d.first.refusal, 0)
  else if d.opens && !d.link then (.notFound, 0)
  else if d.opens && !d.stored then (.unavailable, 0)
  else if !d.recorded then (.unavailable, 0)
  else if d.again ≠ .same then (d.again.refusal, 1)
  else if d.opens && !d.linkAfter then (.notFound, 1)
  else (.served, 1)

/-- Nothing leaves without its line in the trail, and it leaves only while the person, the state of the job and the
file are still the ones that were checked, before and after the line. -/
@[rule "B-BR-EMP-230" "B-BR-EMP-249"]
theorem nothing_leaves_without_a_line_and_two_checks (d : Delivery) (h : (deliver d).1 = .served) :
    (deliver d).2 = 1 ∧ d.recorded = true ∧ d.first = .same ∧ d.again = .same ∧
      (d.opens = true → d.link = true ∧ d.linkAfter = true ∧ d.stored = true) := by
  obtain ⟨opens, first, link, linkAfter, stored, recorded, again⟩ := d
  cases first <;> cases again <;> cases opens <;> cases link <;> cases linkAfter <;> cases stored <;> cases recorded <;>
    simp_all [deliver, Check.refusal]

/-- When the trail cannot be written nothing leaves, whatever else is right. -/
@[rule "B-BR-EMP-230"]
theorem without_the_trail_nothing_leaves (d : Delivery) (h : d.recorded = false) :
    (deliver d).1 ≠ .served ∧ (deliver d).2 = 0 := by
  obtain ⟨opens, first, link, linkAfter, stored, recorded, again⟩ := d
  cases first <;> cases opens <;> cases link <;> cases stored <;> simp_all [deliver, Check.refusal]

/-! ### Cases -/

def State.code : State → String
  | .queued => "QUEUED" | .running => "RUNNING" | .ready => "READY" | .expired => "EXPIRED" | .failed => "FAILED"
def Failure.code : Failure → String
  | .none_ => "" | .tooLarge => "EXPORT_TOO_LARGE" | .rightsLost => "EXPORT_RIGHTS_LOST"
  | .formatUnavailable => "EXPORT_FORMAT_UNAVAILABLE" | .exhausted => "EXPORT_ATTEMPTS_EXHAUSTED"

def stateCases : Array Json :=
  (State.all.flatMap fun a => (State.all.map fun b =>
      vector (Json.mkObj [("from", a.code), ("to", b.code)]) (a.next.contains b)) ++
    [vector (Json.mkObj [("from", a.code), ("to", "CANCELLED")]) false,
     vector (Json.mkObj [("from", "CANCELLED"), ("to", a.code)]) false]).toArray

def attemptCase (a : Attempt) : Json :=
  let r := build a
  vector (Json.mkObj [("number", a.number), ("registered", a.registered),
      ("rights", match a.rights with | .held => "held" | .lost => "lost" | .outage => "outage"),
      ("made", match a.made with
        | .file => "file" | .tooLarge => "too-large" | .rightsLost => "rights-lost" | .error => "error"),
      ("previous", match a.previous with | .none_ => "" | .same => "same" | .other => "other"),
      ("deletes", a.deletes), ("lease", a.lease),
      ("put", match a.put with | .verified => "verified" | .mismatch => "mismatch" | .error => "error"),
      ("publishes", a.publishes)])
    (Json.mkObj [("state", r.state.code), ("failure", r.failure.code),
      ("answer", match r.answer with | .done => "" | .retry => "retry" | .busy => "busy"),
      ("old", r.old), ("new", r.new)])

def buildCases : Array Json := Id.run do
  let mut out := #[]
  for number in [1, 2, 3] do
    for lease in [true, false] do
      out := out.push (attemptCase { number, lease, registered := false })
      for rights in [Rights.lost, .outage] do
        out := out.push (attemptCase { number, lease, rights })
      for made in [Made.tooLarge, .rightsLost, .error] do
        for previous in [Previous.none_, .other] do
          out := out.push (attemptCase { number, lease, made, previous })
      for previous in [Previous.none_, .same, .other] do
        for deletes in [true, false] do
          for put in [Put.verified, .mismatch, .error] do
            out := out.push (attemptCase { number, lease, previous, deletes, put })
          out := out.push (attemptCase { number, lease, previous, deletes, publishes := false })
  return out

def Op.json : Op → Json
  | .write n => Json.mkObj [("op", "write"), ("bytes", (n : Nat))]
  | .row n => Json.mkObj [("op", "row"), ("bytes", (n : Nat))]
  | .count => Json.mkObj [("op", "count"), ("bytes", (0 : Nat))]

def sinkCases : Array Json := Id.run do
  let mut out := #[]
  let steps : List (List Op) := [[], [.write 0], [.write 5], [.write 6], [.row 5], [.row 6], [.count], [.row 0],
    [.write 2, .row 1, .row 2], [.write 2, .row 1, .row 3], [.write 2, .row 1, .row 3, .write 1],
    [.row 1, .row 1, .row 1],
    [.row 1, .row 1, .count], [.count, .count, .write 1], [.count, .count, .count, .write 1],
    [.row 1, .row 1, .row 1, .write 1],
    [.write 1, .write 2, .write 2], [.write 1, .write 2, .write 2, .write 0], [.write 1, .write 2, .write 2, .write 1],
    [.row 9, .write 1], [.row 9, .row 1, .count]]
  for (rows, bytes) in [(2, 5), (3, 5), (1, 9), (2, 100)] do
    for ops in steps do
      let r := result ⟨rows, bytes⟩ ops
      out := out.push (vector (Json.mkObj [("rows", (rows : Nat)), ("bytes", (bytes : Nat)),
          ("ops", Json.arr (ops.map (·.json)).toArray)])
        (Json.mkObj [("ok", r.isSome), ("rows", (r.map (·.1)).getD 0), ("bytes", (r.map (·.2)).getD 0)]))
  return out

def limitCases : Array Json :=
  let one (rows bytes milliseconds : Int) := vector
    (Json.mkObj [("rows", toJson rows), ("bytes", toJson bytes), ("milliseconds", toJson milliseconds)])
    (limitsOk rows bytes milliseconds)
  (([-1, 0, 1, 499999, 500000, 500001].map fun rows => one rows 1 1000) ++
    ([-1, 0, 1, 16777215, 16777216, 16777217].map fun bytes => one 1 bytes 1000) ++
    ([0, 999, 1000, 119999, 120000, 120001].map fun t => one 1 1 t)).toArray

def cellCases : Array Json :=
  (["", "a", "=1+1", "+55", "-1", "@name", "\tname", "\rname", "\nname", "'quoted", "''", "'", "a=1", " =1", "é", "=",
      "\u00a0=1", "\"=1\"", ",=1", "0", "＝1", "a\n=1"].map fun (text : String) =>
    vector text (Json.mkObj [("written", String.ofList (inert text.toList)),
      ("read", String.ofList (recover text.toList))])).toArray

def deliveryCases : Array Json := Id.run do
  let mut out := #[]
  let name : Check → String
    | .same => "same" | .otherFile => "other-file" | .notReady => "not-ready" | .expired => "expired"
    | .notFound => "not-found"
  for opens in [false, true] do
    for first in [Check.same, .notReady, .expired, .notFound] do
      for again in [Check.same, .otherFile, .expired, .notFound] do
        for recorded in [true, false] do
          for (link, linkAfter, stored) in
              if opens then [(true, true, true), (false, true, true), (true, false, true), (true, true, false)]
              else [(true, true, true)] do
            let r := deliver ⟨opens, first, link, linkAfter, stored, recorded, again⟩
            out := out.push (vector (Json.mkObj [("opens", opens), ("first", name first), ("link", link),
                ("linkAfter", linkAfter), ("stored", stored), ("recorded", recorded), ("again", name again)])
              (Json.mkObj [("told", match r.1 with
                | .served => "served" | .notReady => "not-ready" | .expired => "expired" | .notFound => "not-found"
                | .unavailable => "unavailable"), ("lines", r.2)]))
  return out

def vectors : List Vectors :=
  [ ⟨"emp2/export-state", ["B-BR-EMP-229", "B-BR-EMP-230"], stateCases⟩,
    ⟨"emp2/export-build", ["B-BR-EMP-228", "B-BR-EMP-229", "B-BR-EMP-249", "B-BR-EMP-258"], buildCases⟩,
    ⟨"emp2/export-sink", ["B-BR-EMP-227", "B-BR-EMP-228", "B-BR-EMP-258"], sinkCases⟩,
    ⟨"emp2/export-limits", ["B-BR-EMP-227"], limitCases⟩,
    ⟨"emp2/export-cell", ["B-BR-EMP-256"], cellCases⟩,
    ⟨"emp2/export-delivery", ["B-BR-EMP-230", "B-BR-EMP-249"], deliveryCases⟩ ]

end Abastevo.Emp2Export

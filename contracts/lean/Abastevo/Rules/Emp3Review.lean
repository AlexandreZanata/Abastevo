import Abastevo.Rules.AccessReview

/-! The review of a trip: what the author sends, what an independent person decides, and the corrections of an approved
trip (`docs/enterprise/contract.md`, B-BR-EMP-343, 344, 345, 347, 359, 361, 363, 365 and 366). A person is the list of
the identities of the account, the memberships and the employee records. -/

namespace Abastevo.Emp3Review

open Lean
open AccessReview (State Person same next)

/-- The people of one trip. The others are who closed it and every party of a handover. -/
structure People where
  author : Person
  driver : Person
  others : List Person := []

/-- The standing of the review of a trip: the segment of the field record, or of the last correction. -/
structure Review where
  state : State := .draft
  latest : Nat := 1
  /-- The approved revision that counts; 0 when none was approved. -/
  effective : Nat := 0
  /-- Who wrote the correction of the current segment, and the first revision of it. -/
  amender : Option Person := none
  from_ : Nat := 1
  deriving DecidableEq

/-- `Revisions.FieldOpen`: what the driver writes still belongs to the revision that is being prepared. -/
def Review.fieldOpen (r : Review) : Bool :=
  r.amender = none && r.effective = 0 && (r.state = .draft || r.state = .returned)

inductive Verdict | approve | sendBack | reject
  deriving DecidableEq

def Verdict.kind : Verdict → AccessReview.Kind | approve => .approve | sendBack => .sendBack | reject => .reject

def Verdict.state : Verdict → State | approve => .approved | sendBack => .returned | reject => .rejected

inductive Order
  /-- The signed `trip.submit`; `completed` says whether the trip ended. -/
  | submit (completed : Bool) (expected : Nat)
  | decide_ (verdict : Verdict) (expected : Nat) (reason : Bool) (locked : Bool)
  | amend (expected : Nat) (reason : Bool) (locked : Bool)
  deriving DecidableEq

inductive Refusal
  | pending | stale | forbidden | reasonRequired | selfApproval | conflict | invalidTransition | periodLocked
  | notApproved | amendmentPending
  deriving DecidableEq

def Refusal.code : Refusal → String
  | pending => "SUBMIT_PENDING" | stale => "STALE_REVISION" | forbidden => "FORBIDDEN"
  | reasonRequired => "REASON_REQUIRED" | selfApproval => "SELF_APPROVAL" | conflict => "CONFLICT"
  | invalidTransition => "INVALID_TRANSITION" | periodLocked => "PERIOD_LOCKED" | notApproved => "NOT_APPROVED"
  | amendmentPending => "AMENDMENT_PENDING"

/-- Everybody who took part in what is judged. -/
def Review.parties (p : People) (r : Review) : List Person := [p.author, p.driver] ++ r.amender.toList ++ p.others

/-- `SubmitKind` and `SubmitEntry`. -/
def submit (p : People) (r : Review) (actor : Person) (completed : Bool) (expected : Nat) : Except Refusal Review :=
  if completed = false then .error .pending
  else if r.fieldOpen = false ∨ r.latest ≠ expected then .error .stale
  else if same actor p.author = false then .error .forbidden
  else .ok { r with state := .submitted, latest := if r.state = .draft then r.latest else r.latest + 1 }

/-- `NewDecisionCommand`, `DecideRevision`, `DecisionPeriod` and `ResolveAmendment`, in the order of the store. -/
def decide_ (p : People) (r : Review) (actor : Person) (v : Verdict) (expected : Nat) (reason locked : Bool) :
    Except Refusal Review :=
  if reason = false ∧ v ≠ .approve then .error .reasonRequired
  else if (r.parties p).any (same actor) = true then .error .selfApproval
  else if expected ≠ r.latest then .error .conflict
  else match next (if r.state = .submitted then .inReview else r.state) v.kind with
    | none => .error .invalidTransition
    | some state =>
      if locked = true then .error .periodLocked
      else .ok { r with state, effective := if v = .approve then r.latest else r.effective }

/-- `NewAmendmentCommand` and `ProposeAmendment`: a new correction, or a new text for one that was sent back. -/
def amend (r : Review) (actor : Person) (expected : Nat) (reason locked : Bool) : Except Refusal Review :=
  let edits := r.amender ≠ none ∧ r.state = .returned
  if reason = false then .error .reasonRequired
  else if edits ∧ locked = true then .error .periodLocked
  else if expected ≠ r.latest then .error .conflict
  else if r.effective = 0 then .error .notApproved
  else if ¬edits ∧ r.state ≠ .approved ∧ r.state ≠ .rejected then .error .amendmentPending
  else if locked = true then .error .periodLocked
  else .ok { r with
    state := .submitted, latest := r.latest + 1, amender := some actor, from_ := r.latest + 1 }

def apply (p : People) (r : Review) (actor : Person) : Order → Except Refusal Review
  | .submit completed expected => submit p r actor completed expected
  | .decide_ v expected reason locked => decide_ p r actor v expected reason locked
  | .amend expected reason locked => amend r actor expected reason locked

abbrev Act := Person × Order

def step (p : People) (r : Review) (a : Act) : Review := match apply p r a.1 a.2 with | .ok n => n | .error _ => r

def run (p : People) (r : Review) (acts : List Act) : Review := acts.foldl (step p) r

/-! ### What an accepted order says -/

theorem submit_ok {p : People} {r n : Review} {actor : Person} {completed : Bool} {expected : Nat}
    (h : submit p r actor completed expected = .ok n) :
    completed = true ∧ r.fieldOpen = true ∧ expected = r.latest ∧ same actor p.author = true ∧
      n = { r with state := .submitted, latest := if r.state = .draft then r.latest else r.latest + 1 } := by
  unfold submit at h
  split at h
  · simp at h
  rename_i a
  split at h
  · simp at h
  rename_i b
  split at h
  · simp at h
  rename_i c
  simp only [Except.ok.injEq] at h
  simp only [not_or, Bool.not_eq_false, Decidable.not_not] at a b c
  exact ⟨a, b.1, b.2.symm, c, h.symm⟩

theorem decide_ok {p : People} {r n : Review} {actor : Person} {v : Verdict} {expected : Nat} {reason locked : Bool}
    (h : decide_ p r actor v expected reason locked = .ok n) :
    (reason = false → v = .approve) ∧ (∀ who ∈ r.parties p, same actor who = false) ∧ expected = r.latest ∧
      (r.state = .submitted ∨ r.state = .inReview) ∧ locked = false ∧ n.latest = r.latest ∧
      n.amender = r.amender ∧ n.from_ = r.from_ ∧
      n.state = v.state ∧
      n.effective = if v = .approve then r.latest else r.effective := by
  unfold decide_ at h
  split at h
  · simp at h
  rename_i a
  split at h
  · simp at h
  rename_i b
  split at h
  · simp at h
  rename_i c
  split at h
  · simp at h
  rename_i state moves
  split at h
  · simp at h
  rename_i d
  simp only [Except.ok.injEq] at h; subst h
  simp only [Bool.not_eq_true, List.any_eq_false] at b
  have where_ : (r.state = .submitted ∨ r.state = .inReview) ∧
      state = v.state := by
    cases s : r.state <;> cases v <;> simp [s, next, Verdict.kind, Verdict.state] at moves ⊢ <;> exact moves.symm
  refine ⟨fun x => ?_, b, by simpa using c, where_.1, by simpa using d, rfl, rfl, rfl, where_.2, rfl⟩
  exact Decidable.not_not.mp fun y => a ⟨x, y⟩

theorem amend_ok {r n : Review} {actor : Person} {expected : Nat} {reason locked : Bool}
    (h : amend r actor expected reason locked = .ok n) :
    reason = true ∧ expected = r.latest ∧ r.effective ≠ 0 ∧ locked = false ∧
      (r.state = .approved ∨ r.state = .rejected ∨ (r.amender ≠ none ∧ r.state = .returned)) ∧
      n = { r with state := .submitted, latest := r.latest + 1, amender := some actor, from_ := r.latest + 1 } := by
  unfold amend at h
  dsimp only at h
  split at h
  · simp at h
  rename_i a
  split at h
  · simp at h
  split at h
  · simp at h
  rename_i b
  split at h
  · simp at h
  rename_i c
  split at h
  · simp at h
  rename_i d
  split at h
  · simp at h
  rename_i e
  simp only [Except.ok.injEq] at h
  refine ⟨by simpa using a, by simpa using b, c, by simpa using e, ?_, h.symm⟩
  by_cases x : r.amender ≠ none ∧ r.state = .returned
  · exact .inr (.inr x)
  · simp only [not_and, Decidable.not_not] at d
    by_cases y : r.state = .approved
    · exact .inl y
    · exact .inr (.inl (d (by simpa using x) y))

/-! ### What the rules say -/

/-- Only a finished trip is sent, only by its author, only as the revision that is being prepared: the first one, or the
one after a return. The trip keeps its approved revision, which is none. -/
@[rule "B-BR-EMP-343" "B-BR-EMP-363"]
theorem only_the_author_sends_a_finished_trip (p : People) (r n : Review) (actor : Person) (completed : Bool)
    (expected : Nat) (h : apply p r actor (.submit completed expected) = .ok n) :
    completed = true ∧ same actor p.author = true ∧ expected = r.latest ∧ r.effective = 0 ∧ n.effective = 0 ∧
      n.state = .submitted ∧
      ((r.state = .draft ∧ n.latest = r.latest) ∨ (r.state = .returned ∧ n.latest = r.latest + 1)) := by
  obtain ⟨a, b, c, d, e⟩ := submit_ok h
  simp only [Review.fieldOpen, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at b
  subst e
  rcases b.2 with s | s <;> simp [a, c, d, s, b.1.2]

/-- Nobody who took part decides: not the author, not the driver, not who closed or handed over the trip, and not who
wrote the correction that is judged, whatever other identity that person also has. -/
@[rule "B-BR-EMP-345" "B-BR-EMP-366"]
theorem nobody_who_took_part_decides (p : People) (r n : Review) (actor who : Person) (key : Nat) (v : Verdict)
    (expected : Nat) (reason locked : Bool) (h : apply p r actor (.decide_ v expected reason locked) = .ok n)
    (part : who ∈ r.parties p) (mine : key ∈ actor) : key ∉ who := by
  have := (decide_ok h).2.1 who part
  intro theirs
  simp only [same, List.any_eq_false, List.contains_iff_mem] at this
  exact this key mine theirs

/-- A decision is of a sent revision that nobody decided, with a reason when it is not an approval; it changes neither
the number of the revision nor who wrote it. -/
@[rule "B-BR-EMP-344" "B-BR-EMP-347"]
theorem a_decision_judges_the_current_sent_revision (p : People) (r n : Review) (actor : Person) (v : Verdict)
    (expected : Nat) (reason locked : Bool) (h : apply p r actor (.decide_ v expected reason locked) = .ok n) :
    expected = r.latest ∧ (r.state = .submitted ∨ r.state = .inReview) ∧ (v ≠ .approve → reason = true) ∧
      n.latest = r.latest ∧ n.amender = r.amender ∧
      (n.state = .approved ↔ v = .approve) ∧ (n.state = .returned ↔ v = .sendBack) := by
  obtain ⟨a, _, c, d, _, f, g, _, i, _⟩ := decide_ok h
  refine ⟨c, d, fun x => ?_, f, g, ?_, ?_⟩
  · cases reason <;> simp_all
  · rw [i]; cases v <;> simp [Verdict.state]
  · rw [i]; cases v <;> simp [Verdict.state]

/-- A revision that was already decided, or that was left behind. -/
def past (v : Nat) (r : Review) : Prop :=
  v < r.latest ∨ (v = r.latest ∧ r.state ≠ .submitted ∧ r.state ≠ .inReview ∧ r.state ≠ .draft)

theorem past_stays (p : People) (r : Review) (a : Act) (v : Nat) (h : past v r) : past v (step p r a) := by
  unfold step
  split
  case h_2 => exact h
  rename_i n ok
  obtain ⟨actor, order⟩ := a
  cases order with
  | submit completed expected =>
    obtain ⟨_, _, _, e⟩ := submit_ok ok
    rw [e.2]
    rcases h with x | x
    · left; dsimp only; split <;> omega
    · left; simp [x.2.2.2, x.1]
  | decide_ w expected reason locked =>
    obtain ⟨_, _, _, d, _, f, _⟩ := decide_ok ok
    rcases h with x | x
    · left; omega
    · rcases d with d | d
      · exact absurd d x.2.1
      · exact absurd d x.2.2.1
  | amend expected reason locked =>
    obtain ⟨_, _, _, _, _, e⟩ := amend_ok ok
    subst e; left; dsimp only; rcases h with x | x <;> omega

/-- One revision has one decision: after it, and after whatever happens later, no decision of the same revision is taken
again, by anybody. -/
@[rule "B-BR-EMP-344" "B-BR-EMP-345"]
theorem one_revision_has_one_decision (p : People) (r n : Review) (first second : Person) (v w : Verdict)
    (expected : Nat) (one two lockedOne lockedTwo : Bool) (later : List Act)
    (h : apply p r first (.decide_ v expected one lockedOne) = .ok n) :
    ∀ m, apply p (run p n later) second (.decide_ w expected two lockedTwo) ≠ .ok m := by
  have start : past expected n := by
    obtain ⟨_, _, c, _, _, f, _, _, i, _⟩ := decide_ok h
    right; refine ⟨by omega, ?_⟩; rw [i]; cases v <;> simp [Verdict.state]
  have all : ∀ (acts : List Act) (x : Review), past expected x → past expected (run p x acts) := by
    intro acts
    induction acts with
    | nil => exact fun x h => h
    | cons a rest ih => exact fun x h => ih _ (past_stays p x a expected h)
  intro m again
  obtain ⟨_, _, c, d, _⟩ := decide_ok again
  rcases all later n start with x | x
  · omega
  · rcases d with d | d
    · exact x.2.1 d
    · exact x.2.2.1 d

/-- The field record of an approved or a rejected trip is closed. -/
def closed (r : Review) : Prop := r.effective ≠ 0 ∨ (r.amender = none ∧ r.state = .rejected)

theorem closed_stays (p : People) (r : Review) (a : Act) (h : closed r) (sound : r.latest ≠ 0) :
    closed (step p r a) ∧ (step p r a).latest ≠ 0 := by
  unfold step
  split
  case h_2 => exact ⟨h, sound⟩
  rename_i n ok
  obtain ⟨actor, order⟩ := a
  cases order with
  | submit completed expected =>
    obtain ⟨_, b, _⟩ := submit_ok ok
    simp only [Review.fieldOpen, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at b
    rcases h with x | x
    · exact absurd b.1.2 x
    · rcases b.2 with y | y <;> simp [x.2] at y
  | decide_ w expected reason locked =>
    obtain ⟨_, _, _, d, _, f, _, _, _, k⟩ := decide_ok ok
    refine ⟨?_, by omega⟩
    rcases h with x | x
    · left; rw [k]; split <;> assumption
    · rcases d with d | d <;> simp [x.2] at d
  | amend expected reason locked =>
    obtain ⟨_, _, c, _, _, e⟩ := amend_ok ok
    subst e; exact ⟨.inl c, by dsimp only; omega⟩

/-- An approved or a rejected trip is never sent again as a field record, whatever happens later. -/
@[rule "B-BR-EMP-363" "B-BR-EMP-347"]
theorem a_final_decision_closes_the_field_record (p : People) (r n : Review) (actor author : Person) (v : Verdict)
    (expected again : Nat) (reason locked completed : Bool) (later : List Act) (real : r.latest ≠ 0)
    (field : r.amender = none) (final : v ≠ .sendBack)
    (h : apply p r actor (.decide_ v expected reason locked) = .ok n) :
    ∀ m, apply p (run p n later) author (.submit completed again) ≠ .ok m := by
  have start : closed n ∧ n.latest ≠ 0 := by
    obtain ⟨_, _, _, _, _, f, g, _, i, k⟩ := decide_ok h
    refine ⟨?_, by omega⟩
    cases v with
    | approve => left; rw [k]; simpa using real
    | reject => right; exact ⟨by rw [g, field], i⟩
    | sendBack => exact absurd rfl final
  have all : ∀ (acts : List Act) (x : Review), closed x ∧ x.latest ≠ 0 → closed (run p x acts) := by
    intro acts
    induction acts with
    | nil => exact fun x h => h.1
    | cons a rest ih => exact fun x h => ih _ (closed_stays p x a h.1 h.2)
  intro m ok
  obtain ⟨_, b, _⟩ := submit_ok ok
  simp only [Review.fieldOpen, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at b
  rcases all later n start with x | x
  · exact x b.1.2
  · rcases b.2 with y | y <;> simp [x.2] at y

/-- What counts changes only by the approval of the newest revision: a correction that waits, that is sent back or that
is rejected leaves the approved one as it was, and no approved revision is ever lost. -/
@[rule "B-BR-EMP-365" "B-BR-EMP-366"]
theorem only_an_approval_changes_what_counts (p : People) (r : Review) (a : Act) :
    (step p r a).effective = r.effective ∨
      ((step p r a).effective = r.latest ∧ (step p r a).state = .approved ∧
        ∃ expected reason, a.2 = .decide_ .approve expected reason false) := by
  unfold step
  split
  case h_2 => exact .inl rfl
  rename_i n ok
  obtain ⟨actor, order⟩ := a
  cases order with
  | submit completed expected => obtain ⟨_, _, _, _, e⟩ := submit_ok ok; subst e; exact .inl rfl
  | amend expected reason locked => obtain ⟨_, _, _, _, _, e⟩ := amend_ok ok; subst e; exact .inl rfl
  | decide_ v expected reason locked =>
    obtain ⟨_, _, _, _, e, _, _, _, i, k⟩ := decide_ok ok
    cases v with
    | approve => right; exact ⟨by simpa using k, i, expected, reason, by rw [e]⟩
    | sendBack | reject => left; simpa using k

/-- A correction needs an approved trip, a reason and the newest revision; it is a new revision that waits for a
decision, and never a second one beside one that waits. -/
@[rule "B-BR-EMP-365"]
theorem a_correction_is_a_new_revision_of_an_approved_trip (p : People) (r n : Review) (actor : Person)
    (expected : Nat) (reason locked : Bool) (h : apply p r actor (.amend expected reason locked) = .ok n) :
    reason = true ∧ expected = r.latest ∧ r.effective ≠ 0 ∧ r.state ≠ .submitted ∧ r.state ≠ .inReview ∧
      n.latest = r.latest + 1 ∧ n.state = .submitted ∧ n.effective = r.effective ∧ n.amender = some actor := by
  obtain ⟨a, b, c, _, e, f⟩ := amend_ok h
  subst f
  rcases e with e | e | e <;> simp [a, b, c, e]

/-- In a locked month no decision and no correction is taken; opened again, the same order is decided as before. -/
@[rule "B-BR-EMP-359" "B-BR-EMP-361"]
theorem a_locked_month_takes_no_decision (p : People) (r : Review) (actor : Person) (v : Verdict) (expected : Nat)
    (reason : Bool) :
    (∀ n, apply p r actor (.decide_ v expected reason true) ≠ .ok n) ∧
      (∀ n, apply p r actor (.amend expected reason true) ≠ .ok n) ∧
      (apply p r actor (.decide_ v expected reason true) = .error .periodLocked ↔
        ∃ n, apply p r actor (.decide_ v expected reason false) = .ok n) := by
  refine ⟨fun n h => by simpa using (decide_ok h).2.2.2.2.1, fun n h => by simpa using (amend_ok h).2.2.2.1, ?_⟩
  simp only [apply, decide_]
  split
  · simp
  split
  · simp
  split
  · simp
  split <;> simp

/-- Every other refusal of a decision is told first: the lock is the answer only when nothing else is wrong. -/
@[rule "B-BR-EMP-359"]
theorem the_lock_is_told_last (p : People) (r : Review) (actor : Person) (v : Verdict) (expected : Nat) (reason : Bool)
    (e : Refusal) (h : apply p r actor (.decide_ v expected reason false) = .error e) :
    apply p r actor (.decide_ v expected reason true) = .error e := by
  simp only [apply, decide_] at h ⊢
  split at h
  · rename_i x; rw [ite_eq_left x]; exact h
  rename_i x; rw [ite_eq_right x]
  split at h
  · rename_i y; rw [ite_eq_left y]; exact h
  rename_i y; rw [ite_eq_right y]
  split at h
  · rename_i z; rw [ite_eq_left z]; exact h
  rename_i z; rw [ite_eq_right z]
  split at h
  · rename_i w; first | exact h | (rw [w]; exact h)
  · simp at h

/-! ### Cases for the code -/

/-- Accounts are 1xx, memberships 2xx and employee records 3xx. -/
def author : Person := [101, 201, 301]
def driver : Person := [302]
def closer : Person := [103, 203, 303]
def writer : Person := [104, 204, 304]
def reviewer : Person := [105, 205, 305]

def Order.json (actor : Person) : Order → Json
  | .submit completed expected => Json.mkObj [("kind", "SUBMIT"), ("actor", toJson actor), ("expected", expected),
      ("completed", completed), ("reason", false), ("locked", false)]
  | .decide_ v expected reason locked => Json.mkObj [("kind", v.kind.code), ("actor", toJson actor),
      ("expected", expected), ("completed", true), ("reason", reason), ("locked", locked)]
  | .amend expected reason locked => Json.mkObj [("kind", "AMEND"), ("actor", toJson actor), ("expected", expected),
      ("completed", true), ("reason", reason), ("locked", locked)]

def answers (p : People) (r : Review) : List Act → List String
  | [] => []
  | (actor, order) :: rest => (match apply p r actor order with | .ok _ => "" | .error e => e.code) ::
      answers p (step p r (actor, order)) rest

def reviewCase (acts : List Act) : Json :=
  let p : People := { author, driver, others := [closer] }
  let r := run p {} acts
  vector (Json.mkObj [("author", toJson author), ("driver", toJson driver),
      ("others", toJson [closer]), ("orders", Json.arr (acts.map fun a => a.2.json a.1).toArray)])
    (Json.mkObj [("answers", toJson (answers p {} acts)), ("state", r.state.code), ("latest", r.latest),
      ("effective", r.effective), ("open", r.fieldOpen)])

/-- Every standing that a trip can have, with what may come next. -/
def reviewCases : Array Json := Id.run do
  let send (n : Nat) : Act := (author, .submit true n)
  let say (v : Verdict) (n : Nat) : Act := (reviewer, .decide_ v n true false)
  let correct (n : Nat) : Act := (writer, .amend n true false)
  let approved := [send 1, say .approve 1]
  let histories : List (List Act) := [[], [send 1], [send 1, say .sendBack 1], [send 1, say .reject 1],
    [send 1, say .sendBack 1, send 1, send 2], approved, approved ++ [correct 1],
    approved ++ [correct 1, say .sendBack 2], approved ++ [correct 1, say .reject 2],
    approved ++ [correct 1, say .approve 2], approved ++ [correct 1, say .sendBack 2, correct 2]]
  let mut out := #[]
  for h in histories do
    let latest := (run { author, driver, others := [closer] } {} h).latest
    let mut nexts : List Act := [(author, .submit false latest), (reviewer, .submit true latest),
      ([301], .submit true latest), (writer, .amend latest false false), (writer, .amend latest true true),
      (reviewer, .decide_ .approve latest false false), (reviewer, .decide_ .sendBack latest false false),
      (reviewer, .decide_ .reject latest false false), (reviewer, .decide_ .reject latest true false),
      (reviewer, .decide_ .sendBack latest true false), (reviewer, .decide_ .approve latest true true),
      (reviewer, .decide_ .approve (latest + 1) true true)]
    for n in [latest - 1, latest, latest + 1] do
      if 1 ≤ n then nexts := nexts ++ [send n, say .approve n, correct n]
    for who in [author, [301, 306], [101], [302, 105], closer, [303], writer, [204]] do
      nexts := nexts ++ [(who, .decide_ .approve latest true false)]
    for x in nexts do out := out.push (reviewCase (h ++ [x]))
  -- Whole stories: two decisions of one revision, and a correction of a correction.
  out := out.push (reviewCase [send 1, say .approve 1, say .reject 1, correct 1, say .approve 1, say .approve 2,
    correct 2, say .sendBack 3, send 3, correct 3, say .approve 4, correct 4])
  out := out.push (reviewCase [send 1, say .sendBack 1, say .approve 1, send 1, send 2, say .reject 2, send 2, send 3])
  return out

def vectors : List Vectors :=
  [⟨"emp3/trip-review", ["B-BR-EMP-343", "B-BR-EMP-344", "B-BR-EMP-345", "B-BR-EMP-347", "B-BR-EMP-359", "B-BR-EMP-361",
    "B-BR-EMP-363", "B-BR-EMP-365", "B-BR-EMP-366"], reviewCases⟩]

end Abastevo.Emp3Review

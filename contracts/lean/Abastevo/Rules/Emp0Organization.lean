import Abastevo.Kernel.Contract

/-! The life of a company and its suspension (`docs/enterprise/contract.md`, B-BR-EMP-36, 37, 69 and 70). -/

namespace Abastevo.Emp0Organization

open Lean

inductive State | setup | active | suspended | archived | closed
  deriving DecidableEq, Repr

namespace State
def all : List State := [.setup, .active, .suspended, .archived, .closed]
def code : State → String
  | setup => "PENDING_SETUP" | active => "ACTIVE" | suspended => "SUSPENDED" | archived => "ARCHIVED"
  | closed => "CLOSED"
end State

/-- The registered causes of a suspension. -/
inductive Cause | billing | terms | security | legal | ownerRequest
  deriving DecidableEq, Repr

namespace Cause
def all : List Cause := [.billing, .terms, .security, .legal, .ownerRequest]
def code : Cause → String
  | billing => "BILLING" | terms => "TERMS" | security => "SECURITY" | legal => "LEGAL"
  | ownerRequest => "OWNER_REQUEST"
end Cause

inductive Closure | unknown | none | pending | elapsed | cancelled
  deriving DecidableEq, Repr

namespace Closure
def all : List Closure := [.unknown, .none, .pending, .elapsed, .cancelled]
def code : Closure → String
  | unknown => "UNKNOWN" | none => "NONE" | pending => "PENDING" | elapsed => "ELAPSED" | cancelled => "CANCELLED"
end Closure

structure Company where
  state : State := .setup
  cause : Option Cause := none
  revision : Nat := 4
  named : Bool := true
  zoned : Bool := true
  deriving DecidableEq, Repr

/-- What the server found. What it did not look at stays unknown. -/
structure Facts where
  units : Int := 0
  owners : Int := 0
  terms : Bool := false
  empty : Bool := false
  cause : Option Cause := none
  resolved : Bool := false
  clear : Bool := false
  closure : Closure := .unknown
  deriving Repr

inductive Act | move (to : State) (f : Facts) | suspend (cause : Option Cause) | resolve (cause : Option Cause)
  deriving Repr

inductive Refusal | scope | closed | conflict | exhausted | invalid | transition | conditions
  | setup (missing : List String)
  deriving DecidableEq, Repr

def lastRevision : Nat := 2 ^ 63 - 1

/-- `setupMissing`. -/
def missing (c : Company) (f : Facts) : List String :=
  (if c.named then [] else ["NAME"]) ++ (if c.zoned then [] else ["TIME_ZONE"])
    ++ (if f.units = 0 then ["ACTIVE_UNIT"] else []) ++ (if f.owners = 0 then ["ACTIVE_OWNER"] else [])
    ++ (if f.terms then [] else ["TERMS_ACCEPTANCE"])

/-- The cause that stays after a move, or why there is no move. -/
def edge (c : Company) (to : State) (f : Facts) : Except Refusal (Option Cause) :=
  match c.state, to with
  | .setup, .active =>
    if f.units < 0 ∨ f.owners < 0 then .error .invalid
    else if missing c f = [] then .ok c.cause else .error (.setup (missing c f))
  | .setup, .closed => if f.empty then .ok c.cause else .error .conditions
  | .active, .suspended => if f.cause.isSome then .ok f.cause else .error .conditions
  | .suspended, .active => if f.resolved then .ok none else .error .conditions
  | .active, .archived | .suspended, .archived => if f.clear then .ok c.cause else .error .conditions
  | .archived, .active =>
    if (f.closure = .none ∨ f.closure = .cancelled) ∧ f.resolved = true then .ok none else .error .conditions
  | .archived, .suspended =>
    if (f.closure = .none ∨ f.closure = .cancelled) ∧ f.resolved = false ∧ f.cause.isSome then .ok f.cause
    else .error .conditions
  | .archived, .closed => if f.closure = .elapsed then .ok c.cause else .error .conditions
  | _, _ => .error .transition

/-- The state and the cause after an accepted act. -/
def decide_ (c : Company) : Act → Except Refusal (State × Option Cause)
  | .move to f => (edge c to f).map (to, ·)
  | .suspend none => .error .invalid
  | .suspend (some cause) =>
    if c.cause.isSome then .error .transition
    else if c.state = .active then .ok (.suspended, some cause)
    else if c.state = .archived then .ok (.archived, some cause)
    else .error .transition
  | .resolve none => .error .invalid
  | .resolve (some cause) =>
    if c.cause ≠ some cause then .error .conflict
    else if c.state = .suspended then .ok (.active, none)
    else if c.state = .archived then .ok (.archived, none)
    else .error .transition

/-- `Organization.Transition`, `SetSuspension` and `ResolveSuspension`; `own` is the scope of this company. -/
def step (c : Company) (own : Bool) (expected : Nat) (a : Act) : Except Refusal Company :=
  if own = false then .error .scope
  else if c.state = .closed then .error .closed
  else if expected ≠ c.revision then .error .conflict
  else if c.revision = lastRevision then .error .exhausted
  else (decide_ c a).map fun (state, cause) => { c with state, cause, revision := c.revision + 1 }

/-- One command on the stored company: a refusal leaves what is stored. -/
def store (c : Company) (command : Bool × Nat × Act) : Company :=
  match step c command.1 command.2.1 command.2.2 with
  | .ok next => next
  | .error _ => c

theorem step_ok {c next : Company} {own : Bool} {expected : Nat} {a : Act} (h : step c own expected a = .ok next) :
    own = true ∧ c.state ≠ .closed ∧ expected = c.revision ∧ next.revision = c.revision + 1
      ∧ next.named = c.named ∧ next.zoned = c.zoned ∧ decide_ c a = .ok (next.state, next.cause) := by
  unfold step at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i own_ open_ same _
    cases d : decide_ c a with
    | error e => simp [d, Except.map] at h
    | ok pair =>
      simp only [d, Except.map, Except.ok.injEq] at h
      subst h
      exact ⟨by simpa using own_, open_, by simpa using same, rfl, rfl, rfl, rfl⟩

/-- The arrows of the state model; no other move exists. -/
def arrows : List (State × State) :=
  [(.setup, .active), (.setup, .closed), (.active, .suspended), (.active, .archived), (.suspended, .active),
   (.suspended, .archived), (.archived, .active), (.archived, .suspended), (.archived, .closed)]

theorem edge_ok {c : Company} {to : State} {f : Facts} {cause : Option Cause} (h : edge c to f = .ok cause) :
    (c.state, to) ∈ arrows ∧ (to = .suspended → cause.isSome = true)
      ∧ (to = .active → cause = none ∨ (c.state = .setup ∧ cause = c.cause))
      ∧ (c.state = .setup → to = .active → c.named = true ∧ c.zoned = true) := by
  obtain ⟨state, held, revision, n, z⟩ := c
  unfold edge at h
  cases state <;> cases to <;> simp only [reduceCtorEq] at h <;> (repeat' split at h) <;>
    simp_all [arrows, missing] <;> (first | done | (subst h; simp_all))

theorem moved {c next : Company} {to : State} {f : Facts}
    (h : decide_ c (.move to f) = .ok (next.state, next.cause)) : next.state = to ∧ edge c to f = .ok next.cause := by
  unfold decide_ at h
  cases e : edge c to f with
  | error r => simp [e, Except.map] at h
  | ok cause => simp only [e, Except.map, Except.ok.injEq, Prod.mk.injEq] at h; simp [h.1, h.2]

theorem suspended {c : Company} {cause held : Option Cause} {state : State}
    (h : decide_ c (.suspend cause) = .ok (state, held)) : c.cause = none ∧ held = cause ∧ cause.isSome = true
      ∧ ((c.state = .active ∧ state = .suspended) ∨ (c.state = .archived ∧ state = .archived)) := by
  cases cause with
  | none => simp [decide_] at h
  | some cause =>
    simp only [decide_] at h
    split at h
    · simp at h
    · rename_i free
      cases s : c.state <;> simp_all <;> (obtain ⟨_, rfl⟩ := h; rfl)

theorem resolved {c : Company} {cause held : Option Cause} {state : State}
    (h : decide_ c (.resolve cause) = .ok (state, held)) : c.cause = cause ∧ held = none
      ∧ ((c.state = .suspended ∧ state = .active) ∨ (c.state = .archived ∧ state = .archived)) := by
  cases cause with
  | none => simp [decide_] at h
  | some cause =>
    simp only [decide_] at h
    split at h
    · simp at h
    · cases s : c.state <;> simp_all

theorem nothing_missing (c : Company) (f : Facts) : missing c f = [] ↔
    c.named = true ∧ c.zoned = true ∧ f.units ≠ 0 ∧ f.owners ≠ 0 ∧ f.terms = true := by
  simp only [missing, List.append_eq_nil_iff]
  cases c.named <;> cases c.zoned <;> cases f.terms <;> by_cases u : f.units = 0 <;> by_cases o : f.owners = 0 <;>
    simp [u, o]

/-- Nothing that is sent later, in any number and order, opens a closed company again or changes it. -/
@[rule "B-BR-EMP-37"]
theorem a_closed_company_stays_as_it_is (commands : List (Bool × Nat × Act)) (c : Company) (h : c.state = .closed) :
    commands.foldl store c = c := by
  induction commands with
  | nil => rfl
  | cons command rest ih =>
    have same : store c command = c := by
      unfold store
      split
      · rename_i next ok; exact absurd h (step_ok ok).2.1
      · rfl
    rw [List.foldl_cons, same, ih]

/-- A command that arrives twice works once: the second one brings an old revision. -/
@[rule "B-BR-EMP-37"]
theorem a_repeated_command_changes_nothing (c next : Company) (own : Bool) (expected : Nat) (a : Act)
    (h : step c own expected a = .ok next) : store next (own, expected, a) = next := by
  have first := step_ok h
  unfold store
  split
  · rename_i again ok
    have second : expected = next.revision := (step_ok ok).2.2.1
    omega
  · rfl

/-- With the scope of another company nothing is read or changed. -/
@[rule "B-BR-EMP-37"]
theorem another_companys_scope_changes_nothing (c : Company) (expected : Nat) (a : Act) :
    step c false expected a = .error .scope := by simp [step]

/-- What is stored is always readable: a cause while suspended, none while in use, a name and a zone once opened. -/
def Company.sound (c : Company) : Prop :=
  (c.state = .suspended → c.cause.isSome = true) ∧ (c.state = .setup ∨ c.state = .active → c.cause = none)
    ∧ (c.state ≠ .setup → c.state ≠ .closed → c.named = true ∧ c.zoned = true)

@[rule "B-BR-EMP-36" "B-BR-EMP-37"]
theorem every_change_leaves_a_sound_company (commands : List (Bool × Nat × Act)) (c : Company) (h : c.sound) :
    (commands.foldl store c).sound := by
  induction commands generalizing c with
  | nil => exact h
  | cons command rest ih =>
    apply ih
    unfold store
    split
    · rename_i next ok
      obtain ⟨_, _, _, _, named, zoned, done⟩ := step_ok ok
      obtain ⟨own, expected, a⟩ := command
      simp only [Company.sound, named, zoned] at h ⊢
      simp only at done
      cases a with
      | move to f =>
        obtain ⟨reached, held⟩ := moved done
        obtain ⟨arrow, cause, none_, complete⟩ := edge_ok held
        rw [reached]
        cases s : c.state <;> cases to <;> simp_all [arrows]
      | suspend cause => rcases suspended done with ⟨_, held, some_, ⟨from_, to⟩ | ⟨from_, to⟩⟩ <;> simp_all
      | resolve cause => rcases resolved done with ⟨_, held, ⟨from_, to⟩ | ⟨from_, to⟩⟩ <;> simp_all
    · exact h

/-- A company opens for work with all five items and never with one less; the refusal names what is missing. -/
@[rule "B-BR-EMP-36"]
theorem a_company_opens_only_when_complete (c : Company) (f : Facts) (h : c.state = .setup) :
    (∃ cause, edge c .active f = .ok cause) ↔
      c.named = true ∧ c.zoned = true ∧ 0 < f.units ∧ 0 < f.owners ∧ f.terms = true := by
  simp only [edge, h]
  split
  · rename_i negative
    simp only [reduceCtorEq, exists_false, false_iff, not_and]
    omega
  · rename_i counted
    simp only [not_or, Int.not_lt] at counted
    split
    · rename_i full
      have := (nothing_missing c f).mp full
      simp only [Except.ok.injEq, exists_eq', true_iff]
      exact ⟨this.1, this.2.1, by omega, by omega, this.2.2.2.2⟩
    · rename_i lacks
      simp only [reduceCtorEq, exists_false, false_iff]
      intro ⟨a, b, u, o, t⟩
      exact lacks ((nothing_missing c f).mpr ⟨a, b, by omega, by omega, t⟩)

/-- With nothing confirmed by the server no company moves at all. -/
@[rule "B-BR-EMP-37"]
theorem without_evidence_nothing_moves (c : Company) (to : State) (cause : Option Cause) :
    edge c to {} ≠ .ok cause := by
  unfold edge
  cases c.state <;> cases to <;> simp [missing]

/-- No move exists outside the arrows; a cause of an archived company changes no state. -/
@[rule "B-BR-EMP-37"]
theorem only_the_documented_moves_exist (c next : Company) (own : Bool) (expected : Nat) (a : Act)
    (h : step c own expected a = .ok next) :
    (next.state = c.state ∧ c.state = .archived) ∨ (c.state, next.state) ∈ arrows := by
  obtain ⟨_, _, _, _, _, _, done⟩ := step_ok h
  cases a with
  | move to f =>
    obtain ⟨reached, held⟩ := moved done
    rw [reached]
    exact Or.inr (edge_ok held).1
  | suspend cause => rcases suspended done with ⟨_, _, _, ⟨from_, to⟩ | ⟨from_, to⟩⟩ <;> simp [from_, to, arrows]
  | resolve cause => rcases resolved done with ⟨_, _, ⟨from_, to⟩ | ⟨from_, to⟩⟩ <;> simp [from_, to, arrows]

/-- A company that waits for its closure does not come back, and it closes only after the whole period. -/
@[rule "B-BR-EMP-37"]
theorem an_archived_company_waits_for_the_closure (c : Company) (f : Facts) (to : State) (cause : Option Cause)
    (h : c.state = .archived) (done : edge c to f = .ok cause) :
    (to = .closed ∧ f.closure = .elapsed) ∨ (to ≠ .closed ∧ (f.closure = .none ∨ f.closure = .cancelled)) := by
  unfold edge at done
  cases to <;> simp only [h] at done <;> (try split at done) <;> simp_all

/-- A suspension reaches only a company in use or an archived one, and never covers an older cause. -/
@[rule "B-BR-EMP-69"]
theorem only_a_company_in_use_or_archived_is_suspended (c next : Company) (own : Bool) (expected : Nat)
    (cause : Option Cause) (h : step c own expected (.suspend cause) = .ok next) :
    c.cause = none ∧ next.cause = cause ∧ cause.isSome = true
      ∧ ((c.state = .active ∧ next.state = .suspended) ∨ (c.state = .archived ∧ next.state = .archived)) := by
  exact suspended (step_ok h).2.2.2.2.2.2

/-- Only the cause that suspended is resolved, and an archived company stays archived. -/
@[rule "B-BR-EMP-69"]
theorem the_same_cause_is_resolved_and_an_archive_stays (c next : Company) (own : Bool) (expected : Nat)
    (cause : Option Cause) (h : step c own expected (.resolve cause) = .ok next) :
    c.cause = cause ∧ next.cause = none
      ∧ ((c.state = .suspended ∧ next.state = .active) ∨ (c.state = .archived ∧ next.state = .archived)) := by
  exact resolved (step_ok h).2.2.2.2.2.2

/-! ### Work of the field that arrives around a suspension (B-BR-EMP-70). Times are seconds. -/

structure Period where
  start : Nat
  /-- No end is a cause that is still open. -/
  stop : Option Nat
  deriving Repr

/-- When the work happened, when it arrived and when the server first knew the trip or the record. -/
structure Work where
  declared : Nat
  received : Nat
  opened : Option Nat := none
  deriving Repr

inductive Intake | allow | review | refuse (code : String) | invalid | conditions
  deriving DecidableEq, Repr

def grace : Nat := 7 * 24 * 60 * 60

/-- The history is in order and nothing in it is later than the arrival. -/
def ordered (received : Nat) : Nat → List Period → Bool
  | _, [] => true
  | after, p :: rest => decide (after ≤ p.start) && decide (p.start ≤ received) && match p.stop with
    | none => rest.isEmpty
    | some stop => decide (p.start ≤ stop) && decide (stop ≤ received) && ordered received stop rest

/-- The suspension was over before the work and before the record was opened. -/
def over (w : Work) (p : Period) : Bool :=
  match p.stop with
  | none => false
  | some stop => decide (stop ≤ w.declared) && (match w.opened with | none => true | some o => decide (stop ≤ o))

/-- One of the three reasons to look at the work: known before, declared before, or done while it was closed. -/
def reviewable (w : Work) (p : Period) : Bool :=
  (match w.opened with | none => false | some o => decide (o < p.start))
    || (decide (w.declared < p.start) && decide (w.received ≤ p.start + grace))
    || (match p.stop with | none => false | some stop => decide (p.start ≤ w.declared) && decide (w.declared < stop))

def judge (w : Work) : Intake → List Period → Intake
  | found, [] => found
  | found, p :: rest =>
    if over w p then judge w found rest
    else if reviewable w p then judge w .review rest
    else .refuse "ORG_SUSPENDED"

/-- A record cannot have been opened after its own arrival. -/
def openedLater (w : Work) : Bool := match w.opened with | none => false | some o => decide (w.received < o)

/-- A cause without an end. -/
def running (periods : List Period) : Bool := periods.any (·.stop.isNone)

/-- `AssessSuspension`. -/
def assess (state : State) (periods : List Period) (w : Work) : Intake :=
  if openedLater w = true ∨ 100 < periods.length then .invalid
  else if ordered w.received 0 periods = false then .conditions
  else if (state = .suspended ∧ running periods = false) ∨ (state = .active ∧ running periods = true) then .conditions
  else match state with
    | .closed => .refuse "NOT_FOUND"
    | .setup => .refuse "ORG_SETUP_INCOMPLETE"
    | .archived => .refuse "ORG_ARCHIVED"
    | _ => judge w .allow periods

theorem judge_allow (w : Work) (periods : List Period) (found : Intake) (h : judge w found periods = .allow) :
    found = .allow ∧ ∀ p ∈ periods, over w p = true := by
  induction periods generalizing found with
  | nil => exact ⟨h, by simp⟩
  | cons p rest ih =>
    simp only [judge] at h
    split at h
    · rename_i past
      have := ih found h
      exact ⟨this.1, by simpa [past] using this.2⟩
    · split at h
      · exact absurd (ih .review h).1 (by simp)
      · simp at h

theorem judge_review (w : Work) (periods : List Period) (found : Intake) (h : judge w found periods = .review) :
    ∀ p ∈ periods, over w p = true ∨ reviewable w p = true := by
  induction periods generalizing found with
  | nil => simp
  | cons p rest ih =>
    simp only [judge] at h
    split at h
    · rename_i past; have := ih found h; simpa [past] using this
    · split at h
      · rename_i look; have := ih .review h; simpa [look] using this
      · simp at h

theorem assess_judged (state : State) (periods : List Period) (w : Work)
    (h : assess state periods w = .allow ∨ assess state periods w = .review) :
    assess state periods w = judge w .allow periods ∧
      (state = .suspended → ∃ p ∈ periods, p.stop = none) := by
  unfold assess at h ⊢
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i a b c
    rw [ite_eq_right a, ite_eq_right b, ite_eq_right c]
    cases state with
    | suspended =>
      refine ⟨rfl, fun _ => ?_⟩
      cases e : running periods with
      | false => exact absurd (Or.inl ⟨rfl, e⟩) c
      | true => simpa [running] using e
    | active => exact ⟨rfl, by simp⟩
    | _ => simp at h

/-- Work passes without a look only when every suspension was over before it and before its record was opened. -/
@[rule "B-BR-EMP-70"]
theorem work_passes_alone_only_outside_every_suspension (state : State) (periods : List Period) (w : Work)
    (h : assess state periods w = .allow) (p : Period) (known : p ∈ periods) :
    ∃ stop, p.stop = some stop ∧ stop ≤ w.declared ∧ ∀ opened, w.opened = some opened → stop ≤ opened := by
  have judged := (assess_judged state periods w (Or.inl h)).1
  have past := (judge_allow w periods .allow (judged ▸ h)).2 p known
  unfold over at past
  cases e : p.stop with
  | none => simp [e] at past
  | some stop => cases o : w.opened <;> simp_all

/-- While a company is suspended nothing enters without a look. -/
@[rule "B-BR-EMP-70"]
theorem nothing_passes_alone_while_suspended (periods : List Period) (w : Work) :
    assess .suspended periods w ≠ .allow := by
  intro h
  obtain ⟨p, known, still⟩ := (assess_judged .suspended periods w (Or.inl h)).2 rfl
  obtain ⟨stop, ended, _⟩ := work_passes_alone_only_outside_every_suspension _ _ _ h p known
  simp [still] at ended

/-- New work of a suspended company is refused: a record that the server did not know is only looked at when it was
declared before the cause and arrived in the seven days, the last second included. -/
@[rule "B-BR-EMP-70"]
theorem new_work_needs_an_earlier_time_and_the_seven_days (periods : List Period) (w : Work) (p : Period)
    (known : p ∈ periods) (still : p.stop = none) (new : w.opened = none) (state : State)
    (h : assess state periods w = .allow ∨ assess state periods w = .review) :
    w.declared < p.start ∧ w.received ≤ p.start + 604800 := by
  have judged := (assess_judged state periods w h).1
  rcases h with h | h
  · obtain ⟨stop, ended, _⟩ := work_passes_alone_only_outside_every_suspension _ _ _ h p known
    simp [still] at ended
  · have := judge_review w periods .allow (judged ▸ h) p known
    simp only [over, reviewable, still, new, Bool.false_eq_true, Bool.false_or, Bool.or_false, false_or,
      Bool.and_eq_true, decide_eq_true_eq] at this
    unfold grace at this
    omega

/-- The end of the suspension does not turn what happened inside it into ordinary work. -/
@[rule "B-BR-EMP-70"]
theorem work_done_while_suspended_never_passes_alone_later (state : State) (periods : List Period) (w : Work)
    (p : Period) (stop : Nat) (known : p ∈ periods) (ended : p.stop = some stop) (inside : w.declared < stop) :
    assess state periods w ≠ .allow := by
  intro h
  obtain ⟨other, same, before, _⟩ := work_passes_alone_only_outside_every_suspension _ _ _ h p known
  rw [ended] at same
  simp only [Option.some.injEq] at same
  omega

/-! ### Cases -/

def optional (value : Option Nat) : Json := match value with | none => .null | some n => toJson n
def causeCode (cause : Option Cause) : Json := (cause.map Cause.code).getD ""

def Refusal.json : Refusal → Json
  | .scope => "scope" | .closed => "closed" | .conflict => "conflict" | .exhausted => "revision"
  | .invalid => "invalid" | .transition => "transition" | .conditions => "conditions"
  | .setup missing => String.intercalate " " ("setup" :: missing)

def lifeCase (c : Company) (own : Bool) (expected : Nat) (a : Act) : Json :=
  let (name, to, f) : String × String × Facts := match a with
    | .move to f => ("move", to.code, f)
    | .suspend cause => ("suspend", "", { cause })
    | .resolve cause => ("resolve", "", { cause })
  vector (Json.mkObj [("state", c.state.code), ("held", causeCode c.cause), ("revision", c.revision),
      ("named", c.named), ("zoned", c.zoned), ("own", own), ("expected", expected), ("act", name), ("to", to),
      ("units", toJson f.units), ("owners", toJson f.owners), ("terms", f.terms), ("empty", f.empty),
      ("cause", causeCode f.cause), ("resolved", f.resolved), ("clear", f.clear), ("closure", f.closure.code)])
    (match step c own expected a with
      | .ok next => Json.mkObj [("refusal", ""), ("state", next.state.code), ("held", causeCode next.cause),
          ("revision", next.revision)]
      | .error e => Json.mkObj [("refusal", e.json), ("state", ""), ("held", ""), ("revision", 0)])

/-- One company of each state that can be stored. -/
def stored : List Company :=
  [{}, { state := .active }, { state := .suspended, cause := some .billing }, { state := .archived },
   { state := .archived, cause := some .legal }, { state := .closed }]

def ready : Facts := { units := 1, owners := 1, terms := true }
def all_ : Facts := { ready with empty := true, resolved := true, clear := true, closure := .none }

def lifeCases : Array Json := Id.run do
  let mut out := #[]
  for c in stored do
    for to in State.all do
      for f in [({} : Facts), all_, { all_ with resolved := false, cause := some .security },
          { all_ with closure := .elapsed }] do
        out := out.push (lifeCase c true 4 (.move to f))
    for cause in [none, some Cause.billing, some .legal] do
      out := out.push (lifeCase c true 4 (.suspend cause))
      out := out.push (lifeCase c true 4 (.resolve cause))
    out := out.push (lifeCase c false 4 (.move .active all_))
    out := out.push (lifeCase c true 3 (.move .archived all_))
    out := out.push (lifeCase c true 5 (.suspend (some .terms)))
    out := out.push (lifeCase { c with revision := lastRevision } true lastRevision (.move .archived all_))
  for named in [true, false] do
    for zoned in [true, false] do
      for f in [ready, { ready with units := 0 }, { ready with owners := 0 }, { ready with terms := false },
          { ready with units := -1 }, { ready with owners := -1 }, {}] do
        out := out.push (lifeCase { named, zoned } true 4 (.move .active f))
  for closure in Closure.all do
    for to in [State.active, .suspended, .closed] do
      for resolved in [true, false] do
        let f : Facts := { closure, resolved, cause := some .terms }
        out := out.push (lifeCase { state := .archived } true 4 (.move to f))
    out := out.push (lifeCase { state := .archived } true 4 (.move .suspended { closure }))
  for cause in Cause.all do
    out := out.push (lifeCase { state := .active } true 4 (.suspend (some cause)))
    out := out.push (lifeCase { state := .active } true 4 (.move .suspended { cause := some cause }))
    out := out.push (lifeCase { state := .suspended, cause := some cause } true 4 (.resolve (some cause)))
    out := out.push (lifeCase { state := .archived, cause := some cause } true 4 (.resolve (some cause)))
  return out

def Intake.json : Intake → Json
  | .allow => "ALLOW" | .review => "REVIEW" | .refuse code => s!"REFUSE {code}" | .invalid => "invalid"
  | .conditions => "conditions"

def intakeCase (state : State) (periods : List Period) (w : Work) : Json :=
  vector (Json.mkObj [("state", state.code), ("periods", Json.arr (periods.map fun p =>
      Json.mkObj [("start", p.start), ("stop", optional p.stop)]).toArray),
      ("declared", w.declared), ("received", w.received), ("opened", optional w.opened)])
    (assess state periods w).json

def intakeCases : Array Json := Id.run do
  let mut out := #[]
  let start := 100000
  let last := start + grace
  for declared in [start - 1, start, start + 1] do
    for received in [start, last - 1, last, last + 1] do
      for opened in [none, some (start - 1), some start] do
        out := out.push (intakeCase .suspended [⟨start, none⟩] { declared, received, opened })
  for declared in [start - 1, start, start + 499, start + 500] do
    for opened in [none, some (start - 1), some start, some (start + 499), some (start + 500)] do
      for received in [start + 500, last + 1] do
        out := out.push (intakeCase .active [⟨start, some (start + 500)⟩] { declared, received, opened })
  for state in State.all do
    out := out.push (intakeCase state [] { declared := 5, received := 9 })
    out := out.push (intakeCase state [⟨start, none⟩] { declared := start - 5, received := start + 9 })
    out := out.push (intakeCase state [⟨start, some (start + 5)⟩] { declared := start - 5, received := start + 9 })
    -- The device cannot have opened a record after it arrived.
    out := out.push (intakeCase state [] { declared := 5, received := 9, opened := some 10 })
  -- A second cause after the first; a history that is out of order or in the future decides nothing.
  for periods in [[(⟨start, some (start + 5)⟩ : Period), ⟨start + 5, none⟩],
      [⟨start, some (start + 5)⟩, ⟨start + 4, none⟩],
      [⟨start, none⟩, ⟨start + 9, none⟩], [⟨start + 9, some start⟩, ⟨start + 20, none⟩], [⟨start + 101, none⟩]] do
    for declared in [start - 1, start + 4, start + 5, start + 30] do
      out := out.push (intakeCase .suspended periods { declared, received := start + 100 })
  let many (n : Nat) : List Period := (List.range n).map fun i => ⟨1000 + i, some (1000 + i)⟩
  out := out.push (intakeCase .active (many 100) { declared := 2000, received := 3000 })
  out := out.push (intakeCase .active (many 101) { declared := 2000, received := 3000 })
  return out

def vectors : List Vectors :=
  [⟨"emp0/company-life", ["B-BR-EMP-36", "B-BR-EMP-37", "B-BR-EMP-69"], lifeCases⟩,
   ⟨"emp0/suspension-intake", ["B-BR-EMP-70"], intakeCases⟩]

end Abastevo.Emp0Organization

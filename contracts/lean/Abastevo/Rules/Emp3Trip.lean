import Abastevo.Rules.MoneyTrip

/-! One trip with its pauses, its handovers and its closure (`docs/enterprise/contract.md`, B-BR-EMP-390, 391, 394 to
397 and 399). The table of the states is the one of `MoneyTrip`; here is who may give each command, with every check in
the order of the code. Times are minutes; an identity is 0 when it is absent. -/

namespace Abastevo.Emp3Trip

open Lean
open MoneyTrip (State Refusal next)
open MoneyFleetUse (optional)

/-- A text or a declaration that is absent, that has the wrong shape, or that is right. -/
inductive Text | absent | bad | good
  deriving DecidableEq

inductive Time | absent | bad | at_ (minute : Int)
  deriving DecidableEq

inductive Kind | pause | resume | cancel | finish | handover | close
  deriving DecidableEq

def Kind.code : Kind → String
  | pause => "PAUSE" | resume => "RESUME" | cancel => "CANCEL" | finish => "FINISH" | handover => "HANDOVER"
  | close => "CLOSE"

/-- A member or an employee, of its organization. -/
structure Member where
  organization : Nat
  id : Nat
  deriving DecidableEq

structure Order where
  kind : Kind
  /-- The organization of the session. -/
  organization : Nat := 1
  /-- Who gives the command: the driver, the recorder of a handover or the one who closes. -/
  author : Member
  /-- The new responsible member; only a handover has one. -/
  receiver : Member := ⟨1, 1⟩
  /-- The employee of the receiver, or of the one who closes. -/
  employee : Member := ⟨1, 1⟩
  expected : Int
  /-- The reason, or the final evidence of a finish. -/
  reason : Text := .good
  time : Time

structure Handover where
  revision : Nat
  giver : Nat
  receiver : Nat
  recorder : Nat
  minute : Int
  deriving DecidableEq

/-- An accepted command that is not a handover. -/
structure Fact where
  kind : Kind
  revision : Nat
  author : Nat
  deriving DecidableEq

structure Trip where
  organization : Nat
  author : Nat
  driver : Nat
  startedAt : Int
  state : State
  revision : Nat
  /-- The instant of the finish or of the cancellation. A closure has none. -/
  endedAt : Option Int
  handovers : List Handover
  facts : List Fact
  deriving DecidableEq

/-- `Trip.Responsible`: who received the trip last, or who started it. -/
def Trip.responsible (t : Trip) : Nat := (t.handovers.getLast?.map (·.receiver)).getD t.author

/-- `Trip.ResponsibleAt`. -/
def Trip.responsibleAt (t : Trip) (minute : Int) : Nat :=
  t.handovers.foldl (fun found h => if h.minute ≤ minute then h.receiver else found) t.author

/-- Why a command is refused, with the parts that are missing. -/
structure Stop where
  refusal : Refusal
  missing : List String := []
  deriving DecidableEq

def moved (s : State) : Kind → Except Refusal State
  | .pause => next s .pause | .resume => next s .resume | .cancel => next s .cancel | .finish => next s .finish
  | .close => next s .close | .handover => if s.terminal then .error .transition else .ok s

def Time.before (minute : Int) : Time → Bool | .at_ m => decide (m < minute) | _ => false

def missing (o : Order) : List String :=
  (if o.kind = .finish ∧ o.reason = .absent then ["FINAL_EVIDENCE"]
    else if (o.kind = .cancel ∨ o.kind = .handover) ∧ o.reason = .absent then ["REASON"] else []) ++
  (if o.kind ≠ .handover ∧ o.time = .absent then ["DECLARATION"] else [])

/-- `Trip.Pause`, `Resume`, `Cancel` and `Finish`: the first check that fails. -/
def refuseCommand (t : Trip) (o : Order) : Option Stop :=
  if o.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.author.id = 0 then some ⟨.invalid, []⟩
  else if o.author.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.reason = .bad ∨ o.time = .bad ∨ (o.kind ≠ .finish ∧ o.expected < 1) then some ⟨.invalid, []⟩
  else if missing o ≠ [] then some ⟨.incomplete, missing o⟩
  else if o.author.id ≠ t.responsible then some ⟨.forbidden, []⟩
  else if t.state.terminal = true then some ⟨.transition, []⟩
  else if o.kind ≠ .finish ∧ o.expected ≠ t.revision then some ⟨.conflict, []⟩
  else match moved t.state o.kind with
    | .error e => some ⟨e, []⟩
    | .ok _ => if o.time.before t.startedAt = true then
        some ⟨if o.kind = .finish then .finishBeforeStart else .beforeStart, []⟩ else none

/-- `Trip.Handover`. -/
def refuseHandover (t : Trip) (o : Order) : Option Stop :=
  if o.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.author.id = 0 then some ⟨.invalid, []⟩
  else if o.author.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.receiver.id = 0 then some ⟨.invalid, []⟩
  else if o.receiver.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.employee.id = 0 then some ⟨.invalid, []⟩
  else if o.employee.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.reason = .bad ∨ o.time = .bad ∨ o.time = .absent ∨ o.expected < 1 then some ⟨.invalid, []⟩
  else if missing o ≠ [] then some ⟨.incomplete, missing o⟩
  else if t.state.terminal = true then some ⟨.transition, []⟩
  else if o.expected ≠ t.revision then some ⟨.conflict, []⟩
  else if o.author.id = t.responsible ∨ o.author.id = o.receiver.id then some ⟨.forbidden, []⟩
  else if o.receiver.id = t.responsible then some ⟨.invalid, []⟩
  else if t.handovers.getLast?.any (fun h => o.time.before h.minute) = true then some ⟨.invalid, []⟩
  else none

/-- `Trip.Close`. -/
def refuseClosure (t : Trip) (o : Order) : Option Stop :=
  if o.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.author.id = 0 then some ⟨.invalid, []⟩
  else if o.author.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.employee.id = 0 then some ⟨.invalid, []⟩
  else if o.employee.organization ≠ t.organization then some ⟨.scope, []⟩
  else if o.reason ≠ .good then some ⟨.invalid, []⟩
  else if o.author.id = t.author ∨ o.author.id = t.responsible ∨ o.employee.id = t.driver then some ⟨.self, []⟩
  else match moved t.state .close with
    | .error e => some ⟨e, []⟩
    | .ok _ => none

def refuse (t : Trip) (o : Order) : Option Stop := match o.kind with
  | .handover => refuseHandover t o
  | .close => refuseClosure t o
  | _ => refuseCommand t o

def minuteOf : Time → Int | .at_ m => m | _ => 0

/-- What an accepted command writes. -/
def written (t : Trip) (o : Order) : Trip :=
  let u := { t with state := match moved t.state o.kind with | .ok s => s | .error _ => t.state,
                    revision := t.revision + 1 }
  match o.kind with
  | .handover => { u with handovers :=
      t.handovers ++ [⟨t.revision + 1, t.responsible, o.receiver.id, o.author.id, minuteOf o.time⟩] }
  | .cancel | .finish =>
    { u with endedAt := some (minuteOf o.time), facts := t.facts ++ [⟨o.kind, t.revision + 1, o.author.id⟩] }
  | _ => { u with facts := t.facts ++ [⟨o.kind, t.revision + 1, o.author.id⟩] }

def apply (t : Trip) (o : Order) : Except Stop Trip := match refuse t o with
  | some stop => .error stop
  | none => .ok (written t o)

/-- What is refused changes nothing. -/
def step (t : Trip) (o : Order) : Trip := match apply t o with | .ok u => u | .error _ => t
def run (t : Trip) (orders : List Order) : Trip := orders.foldl step t

/-- One check of a list: the list passes when this one does and the rest does. -/
theorem gate {p : Prop} [Decidable p] {x : Stop} {rest : Option Stop} :
    (if p then some x else rest) = none ↔ ¬p ∧ rest = none := by split <;> simp_all

theorem apply_ok (t u : Trip) (o : Order) : apply t o = .ok u ↔ refuse t o = none ∧ u = written t o := by
  unfold apply
  split <;> rename_i h
  · simp [h]
  · simp only [Except.ok.injEq, h, true_and]; exact eq_comm

/-! ### Pause, resume, cancel and finish (B-BR-EMP-390) -/

/-- The commands of the responsible member. -/
def Kind.own : Kind → Bool | .handover | .close => false | _ => true

theorem refuse_own (t : Trip) (o : Order) (own : o.kind.own = true) : refuse t o = refuseCommand t o := by
  unfold refuse; cases k : o.kind <;> simp_all [Kind.own]

theorem refuseCommand_none (t : Trip) (o : Order) : refuseCommand t o = none ↔
    o.organization = t.organization ∧ o.author.id ≠ 0 ∧ o.author.organization = t.organization ∧
      ¬(o.reason = .bad ∨ o.time = .bad ∨ (o.kind ≠ .finish ∧ o.expected < 1)) ∧ missing o = [] ∧
      o.author.id = t.responsible ∧ t.state.terminal = false ∧ (o.kind ≠ .finish → o.expected = t.revision) ∧
      (∃ s, moved t.state o.kind = .ok s) ∧ o.time.before t.startedAt = false := by
  unfold refuseCommand
  repeat' split
  all_goals simp_all

/-- A command is accepted exactly when it is complete and comes from the responsible member, at the revision that the
trip has, on an open trip whose state admits it, and not before the start. -/
@[rule "B-BR-EMP-390"]
theorem a_command_needs_the_responsible_member_and_the_current_revision (t : Trip) (o : Order)
    (own : o.kind.own = true) (h : refuse t o = none) :
    o.author = ⟨t.organization, t.responsible⟩ ∧ t.state.terminal = false ∧
      (o.kind ≠ .finish → o.expected = t.revision) ∧ (o.kind = .cancel → o.reason = .good) ∧
      (∃ minute, o.time = .at_ minute ∧ t.startedAt ≤ minute) ∧
      moved t.state o.kind = .ok (written t o).state := by
  rw [refuse_own t o own, refuseCommand_none] at h
  obtain ⟨_, _, org, shape, parts, mine, open_, seen, ⟨s, moves⟩, late⟩ := h
  simp only [not_or] at shape
  refine ⟨?_, open_, seen, fun c => ?_, ?_, ?_⟩
  · cases a : o.author with | mk x y => simp only [a] at org mine; rw [org, mine]
  · simp only [missing, c] at parts
    cases r : o.reason <;> simp_all
  · cases time : o.time with
    | absent =>
      have : o.kind ≠ .handover := fun e => by simp [e, Kind.own] at own
      simp [missing, this, time] at parts
    | bad => exact absurd time shape.2.1
    | at_ m => exact ⟨m, rfl, by simp only [time, Time.before, decide_eq_false_iff_not] at late; omega⟩
  · unfold written
    cases k : o.kind <;> simp [k] at moves ⊢ <;> simp [moves]

/-- A member who does not answer for the trip gets the same refusal whatever its state, its revision and its times: the
answer tells nothing about the trip. -/
@[rule "B-BR-EMP-390" "B-BR-EMP-395"]
theorem another_member_learns_nothing (t u : Trip) (o : Order) (own : o.kind.own = true)
    (same : t.organization = u.organization) (a : o.author.id ≠ t.responsible) (b : o.author.id ≠ u.responsible) :
    refuse t o = refuse u o ∧ refuse t o ≠ none := by
  rw [refuse_own t o own, refuse_own u o own]
  constructor
  · unfold refuseCommand; rw [same]; simp only [a, b, ne_eq, not_false_eq_true, ite_true]
  · intro h; exact a ((refuseCommand_none t o).mp h).2.2.2.2.2.1

/-- The absent parts are named, the reason before the declaration, and only when nothing has a wrong shape. -/
@[rule "B-BR-EMP-390"]
theorem the_missing_parts_are_named (t : Trip) (o : Order) (kind : o.kind = .cancel) (parts : List String)
    (h : refuse t o = some ⟨.incomplete, parts⟩) :
    parts = (if o.reason = .absent then ["REASON"] else []) ++ (if o.time = .absent then ["DECLARATION"] else []) := by
  rw [refuse_own t o (by simp [kind, Kind.own])] at h
  unfold refuseCommand at h
  have moves : ∀ e, moved t.state o.kind = .error e → e ≠ .incomplete := by
    intro e is; rw [kind] at is
    cases state : t.state <;> simp [state, moved, next, State.terminal] at is <;> simp [← is]
  repeat' split at h
  all_goals simp_all [missing]

theorem open_after_error (s : State) (k : Kind) (closed : s.terminal = true) : moved s k = .error .transition := by
  cases k <;> simp [moved, next, closed]

/-- Nothing changes a trip that is over. -/
@[rule "B-BR-EMP-390" "B-BR-EMP-394"]
theorem a_finished_trip_takes_nothing (t : Trip) (orders : List Order) (over : t.state.terminal = true) :
    run t orders = t := by
  induction orders with
  | nil => rfl
  | cons o rest ih =>
    have refused : ∃ r, refuse t o = some r := by
      cases h : refuse t o with
      | some r => exact ⟨r, rfl⟩
      | none =>
        exfalso
        unfold refuse at h
        split at h
        · unfold refuseHandover at h; repeat' split at h
          all_goals simp_all
        · unfold refuseClosure at h; rw [open_after_error _ _ over] at h; repeat' split at h
          all_goals simp_all
        · simp [refuseCommand_none, over] at h
    obtain ⟨r, no⟩ := refused
    show run (step t o) rest = t
    have : step t o = t := by simp [step, apply, no]
    rw [this]; exact ih

theorem written_grows (t : Trip) (o : Order) :
    ((written t o).organization = t.organization ∧ (written t o).author = t.author ∧ (written t o).driver = t.driver ∧
      (written t o).startedAt = t.startedAt ∧ (written t o).revision = t.revision + 1) ∧
    ∃ hs fs, (written t o).handovers = t.handovers ++ hs ∧ (written t o).facts = t.facts ++ fs ∧
      hs.length + fs.length = 1 := by
  unfold written
  cases k : o.kind
  case handover => exact ⟨⟨rfl, rfl, rfl, rfl, rfl⟩, [_], [], rfl, by simp, rfl⟩
  all_goals exact ⟨⟨rfl, rfl, rfl, rfl, rfl⟩, [], [_], by simp, rfl, rfl⟩

/-- The commands keep the organization, who started the trip, its driver and its start. Every accepted one is one more
revision and one more fact, and no earlier fact changes. -/
@[rule "B-BR-EMP-390" "B-BR-EMP-395" "B-BR-EMP-396"]
theorem history_only_grows (t : Trip) (orders : List Order) :
    (run t orders).organization = t.organization ∧ (run t orders).author = t.author ∧
      (run t orders).driver = t.driver ∧ (run t orders).startedAt = t.startedAt ∧
      ∃ handovers facts, (run t orders).handovers = t.handovers ++ handovers ∧
        (run t orders).facts = t.facts ++ facts ∧
        (run t orders).revision = t.revision + handovers.length + facts.length := by
  induction orders generalizing t with
  | nil => exact ⟨rfl, rfl, rfl, rfl, [], [], by simp [run], by simp [run], by simp [run]⟩
  | cons o rest ih =>
    have one : run t (o :: rest) = run (step t o) rest := rfl
    rw [one]
    cases free : refuse t o with
    | some stop =>
      have : step t o = t := by simp [step, apply, free]
      rw [this]; exact ih t
    | none =>
      have : step t o = written t o := by simp [step, apply, free]
      rw [this]
      obtain ⟨a, b, c, d, hs, fs, e, f, g⟩ := ih (written t o)
      obtain ⟨⟨a', b', c', d', r⟩, hs', fs', e', f', l⟩ := written_grows t o
      refine ⟨a.trans a', b.trans b', c.trans c', d.trans d', hs' ++ hs, fs' ++ fs, by rw [e, e', List.append_assoc],
        by rw [f, f', List.append_assoc], ?_⟩
      rw [g, r]; simp only [List.length_append]; omega

/-! ### Handovers (B-BR-EMP-394 to 397) -/

theorem refuseHandover_none (t : Trip) (o : Order) : refuseHandover t o = none ↔
    (o.organization = t.organization ∧ o.author.id ≠ 0 ∧ o.author.organization = t.organization ∧ o.receiver.id ≠ 0 ∧
      o.receiver.organization = t.organization ∧ o.employee.id ≠ 0 ∧ o.employee.organization = t.organization) ∧
    ¬(o.reason = .bad ∨ o.time = .bad ∨ o.time = .absent ∨ o.expected < 1) ∧ missing o = [] ∧
    t.state.terminal = false ∧ o.expected = t.revision ∧
    ¬(o.author.id = t.responsible ∨ o.author.id = o.receiver.id) ∧ o.receiver.id ≠ t.responsible ∧
    t.handovers.getLast?.any (fun h => o.time.before h.minute) = false := by
  simp only [refuseHandover, gate, ne_eq, Decidable.not_not, and_true, and_assoc, Bool.not_eq_true]

/-- A handover is accepted exactly when it is complete and of the organization, the trip is open and at the revision
that the supervisor saw, the supervisor is neither the giver nor the receiver, the receiver does not have the trip
already, and it is not before the previous handover. -/
@[rule "B-BR-EMP-394" "B-BR-EMP-397"]
theorem a_handover_is_of_an_open_trip_by_a_third_person (t : Trip) (o : Order) (kind : o.kind = .handover)
    (h : refuse t o = none) :
    t.state.terminal = false ∧ o.expected = t.revision ∧ o.reason = .good ∧ o.author.id ≠ t.responsible ∧
      o.author.id ≠ o.receiver.id ∧ o.receiver.id ≠ t.responsible ∧
      o.author.organization = t.organization ∧ o.receiver.organization = t.organization ∧
      o.employee.organization = t.organization ∧
      ∃ minute, o.time = .at_ minute ∧ ∀ last, t.handovers.getLast? = some last → last.minute ≤ minute := by
  simp only [refuse, kind, refuseHandover_none, not_or] at h
  obtain ⟨⟨_, _, a, _, b, _, c⟩, shape, parts, open_, seen, third, already, last⟩ := h
  refine ⟨open_, seen, ?_, third.1, third.2, already, a, b, c, ?_⟩
  · simp only [missing, kind] at parts; cases r : o.reason <;> simp_all
  · cases time : o.time with
    | absent => exact absurd time shape.2.2.1
    | bad => exact absurd time shape.2.1
    | at_ m =>
      refine ⟨m, rfl, fun x is => ?_⟩
      simp only [is, time, Option.any_some, Time.before, decide_eq_false_iff_not] at last; omega

/-- From its instant on the receiver answers for the trip. Before it, who answered still answers: what the giver wrote
down offline is still the giver's. Nothing else of the trip changes. -/
@[rule "B-BR-EMP-394" "B-BR-EMP-395"]
theorem a_handover_moves_only_the_future (t u : Trip) (o : Order) (minute : Int) (kind : o.kind = .handover)
    (time : o.time = .at_ minute) (h : apply t o = .ok u) :
    u.responsible = o.receiver.id ∧ (∀ m, minute ≤ m → u.responsibleAt m = o.receiver.id) ∧
      (∀ m, m < minute → u.responsibleAt m = t.responsibleAt m) ∧
      u.facts = t.facts ∧ u.state = t.state ∧ u.author = t.author ∧ u.driver = t.driver ∧ u.endedAt = t.endedAt := by
  obtain ⟨free, new⟩ := (apply_ok t u o).mp h
  have open_ := (a_handover_is_of_an_open_trip_by_a_third_person t o kind free).1
  subst new
  have state : (written t o).state = t.state := by simp [written, kind, moved, open_]
  refine ⟨?_, fun m le => ?_, fun m lt => ?_, ?_, state, ?_, ?_, ?_⟩
  · simp [written, kind, Trip.responsible]
  · simp [written, kind, Trip.responsibleAt, List.foldl_append, time, minuteOf, le]
  · simp only [written, kind, Trip.responsibleAt, List.foldl_append, time, minuteOf, List.foldl_cons, List.foldl_nil]
    rw [ite_eq_right (by omega)]
  all_goals simp [written, kind]

/-- Who gave the trip away gives no command for it any more. -/
@[rule "B-BR-EMP-395"]
theorem the_giver_no_longer_commands (t u : Trip) (o p : Order) (minute : Int) (kind : o.kind = .handover)
    (time : o.time = .at_ minute) (h : apply t o = .ok u) (own : p.kind.own = true)
    (giver : p.author.id = t.responsible) : refuse u p ≠ none := by
  have next_ := (a_handover_moves_only_the_future t u o minute kind time h).1
  have other := (a_handover_is_of_an_open_trip_by_a_third_person t o kind ((apply_ok t u o).mp h).1).2.2.2.2.2.1
  exact (another_member_learns_nothing u u p own rfl (by rw [giver, next_]; exact fun e => other e.symm)
    (by rw [giver, next_]; exact fun e => other e.symm)).2

/-- The commands that name the revision that their author saw. -/
def Kind.sees : Kind → Bool | .finish | .close => false | _ => true

theorem sees_expected (t : Trip) (o : Order) (sees : o.kind.sees = true) (h : refuse t o = none) :
    o.expected = t.revision := by
  cases k : o.kind with
  | handover => exact (a_handover_is_of_an_open_trip_by_a_third_person t o k h).2.1
  | finish => simp [k, Kind.sees] at sees
  | close => simp [k, Kind.sees] at sees
  | _ =>
    exact (a_command_needs_the_responsible_member_and_the_current_revision t o (by simp [k, Kind.own]) h).2.2.1
      (by simp [k])

/-- However many commands saw the same revision, and in whatever order they come, at most one applies. -/
@[rule "B-BR-EMP-396"]
theorem of_the_commands_that_saw_one_revision_at_most_one_applies (t : Trip) (orders : List Order)
    (all : ∀ o ∈ orders, o.kind.sees = true ∧ o.expected = t.revision) :
    run t orders = t ∨ ∃ o ∈ orders, apply t o = .ok (run t orders) := by
  have stale (u : Trip) (list : List Order) (later : t.revision < u.revision)
      (each : ∀ o ∈ list, o.kind.sees = true ∧ o.expected = t.revision) : run u list = u := by
    induction list with
    | nil => rfl
    | cons o rest ih =>
      have no : refuse u o ≠ none := fun free => by
        have := sees_expected u o (each o (by simp)).1 free
        have := (each o (by simp)).2
        omega
      have : step u o = u := by
        cases r : refuse u o with
        | none => exact absurd r no
        | some stop => simp [step, apply, r]
      show run (step u o) rest = u
      rw [this]; exact ih fun x m => each x (List.mem_cons_of_mem _ m)
  induction orders with
  | nil => exact .inl rfl
  | cons o rest ih =>
    cases r : apply t o with
    | error stop =>
      have : run t (o :: rest) = run t rest := by show run (step t o) rest = _; simp [step, r]
      rw [this]
      rcases ih fun x m => all x (List.mem_cons_of_mem _ m) with same | ⟨x, m, ok⟩
      · exact .inl same
      · exact .inr ⟨x, List.mem_cons_of_mem _ m, ok⟩
    | ok u =>
      have : run t (o :: rest) = run u rest := by show run (step t o) rest = _; simp [step, r]
      rw [this]
      have more : t.revision < u.revision := by
        rw [((apply_ok t u o).mp r).2]; unfold written; cases o.kind <;> simp
      rw [stale u rest more fun x m => all x (List.mem_cons_of_mem _ m)]
      exact .inr ⟨o, by simp, r⟩

/-! ### The closure by a supervisor (B-BR-EMP-397 and 399) -/

/-- A supervisor closes only an open trip of somebody else: not one that the membership started or answers for now, nor
one that its employee drives. The store compares the accounts and the merged employee records too (B-BR-EMP-401). -/
@[rule "B-BR-EMP-397" "B-BR-EMP-399"]
theorem nobody_closes_the_own_trip (t : Trip) (o : Order) (kind : o.kind = .close) : refuse t o = none ↔
    o.organization = t.organization ∧ o.author.id ≠ 0 ∧ o.author.organization = t.organization ∧ o.employee.id ≠ 0 ∧
      o.employee.organization = t.organization ∧ o.reason = .good ∧ o.author.id ≠ t.author ∧
      o.author.id ≠ t.responsible ∧ o.employee.id ≠ t.driver ∧ (t.state = .inProgress ∨ t.state = .paused) := by
  have open_ : (∃ s, moved t.state .close = .ok s) ↔ t.state = .inProgress ∨ t.state = .paused := by
    cases t.state <;> simp [moved, next, State.terminal]
  have last : (match moved t.state .close with
      | .error e => some (⟨e, []⟩ : Stop) | .ok _ => none) = none ↔ ∃ s, moved t.state .close = .ok s := by
    cases moved t.state .close <;> simp
  rw [← open_, ← last]
  simp only [refuse, kind, refuseClosure, gate, ne_eq, Decidable.not_not, not_or, and_assoc]

/-- The closure completes the trip at the next revision. It writes no instant of an end and changes no earlier fact. -/
@[rule "B-BR-EMP-399"]
theorem a_closure_completes_the_trip_and_invents_nothing (t u : Trip) (o : Order) (kind : o.kind = .close)
    (h : apply t o = .ok u) :
    u.state = .completed ∧ u.revision = t.revision + 1 ∧ u.endedAt = t.endedAt ∧ u.handovers = t.handovers ∧
      u.responsible = t.responsible ∧ u.facts = t.facts ++ [⟨.close, t.revision + 1, o.author.id⟩] := by
  obtain ⟨free, new⟩ := (apply_ok t u o).mp h
  have open_ := ((nobody_closes_the_own_trip t o kind).mp free).2.2.2.2.2.2.2.2.2
  subst new
  refine ⟨?_, by simp [written, kind], by simp [written, kind], by simp [written, kind], by
    simp [written, kind, Trip.responsible], by simp [written, kind]⟩
  rcases open_ with s | s <;> simp [written, kind, moved, next, State.terminal, s]

/-! ### What the server answers to a signed command (B-BR-EMP-391) -/

inductive Receipt | accepted (revision : Nat) | held (code : String) | malformed | forbidden
  deriving DecidableEq

/-- `transitionHold` and `transitionRefusal` of the intake. -/
def receive (t : Trip) (o : Order) : Receipt := match refuse t o with
  | none => .accepted (written t o).revision
  | some ⟨.transition, _⟩ => if t.state.terminal then .held "TRIP_ALREADY_CLOSED" else .held "STALE_REVISION"
  | some ⟨.conflict, _⟩ => .held "STALE_REVISION"
  | some ⟨.forbidden, _⟩ => .forbidden
  | some _ => .malformed

/-- The parts of a command have the right shape and none is missing. -/
def Order.complete (o : Order) (organization : Nat) : Prop :=
  o.organization = organization ∧ o.author.id ≠ 0 ∧ o.author.organization = organization ∧
    ¬(o.reason = .bad ∨ o.time = .bad ∨ (o.kind ≠ .finish ∧ o.expected < 1)) ∧ missing o = []

/-- Each answer has one cause. Another member is refused before anything else of the trip is looked at; what the trip
can no longer take is kept for a person and never thrown away; only a wrong shape or an instant before the start is
final. -/
@[rule "B-BR-EMP-391"]
theorem each_answer_has_one_cause (t : Trip) (o : Order)
    (kind : o.kind = .pause ∨ o.kind = .resume ∨ o.kind = .cancel) (complete : o.complete t.organization)
    (real : t.state = .inProgress ∨ t.state = .paused ∨ t.state = .completed ∨ t.state = .cancelled) :
    (receive t o = .forbidden ↔ o.author.id ≠ t.responsible) ∧
    (receive t o = .held "TRIP_ALREADY_CLOSED" ↔ o.author.id = t.responsible ∧ t.state.terminal = true) ∧
    (receive t o = .held "STALE_REVISION" ↔ o.author.id = t.responsible ∧ t.state.terminal = false ∧
      (o.expected ≠ t.revision ∨ ∃ e, moved t.state o.kind = .error e)) ∧
    (receive t o = .malformed ↔ o.author.id = t.responsible ∧ t.state.terminal = false ∧ o.expected = t.revision ∧
      (∃ s, moved t.state o.kind = .ok s) ∧ o.time.before t.startedAt = true) := by
  obtain ⟨a, b, c, d, e⟩ := complete
  have own : o.kind.own = true := by rcases kind with k | k | k <;> simp [k, Kind.own]
  have notFinish : o.kind ≠ .finish := by rcases kind with k | k | k <;> simp [k]
  have refused : ∀ x, moved t.state o.kind = .error x → x = .transition := by
    intro x is
    rcases real with s | s | s | s <;> rcases kind with k | k | k <;>
      simp [s, k, moved, next, State.terminal] at is <;> exact is.symm
  have same : refuse t o = if o.author.id ≠ t.responsible then some ⟨.forbidden, []⟩
      else if t.state.terminal = true then some ⟨.transition, []⟩
      else if o.expected ≠ t.revision then some ⟨.conflict, []⟩
      else match moved t.state o.kind with
        | .error e => some ⟨e, []⟩
        | .ok _ => if o.time.before t.startedAt = true then some ⟨.beforeStart, []⟩ else none := by
    rw [refuse_own t o own, refuseCommand, ite_eq_right (by simp [a]), ite_eq_right b, ite_eq_right (by simp [c]),
      ite_eq_right d, ite_eq_right (by simp [e])]
    simp [notFinish]
  simp only [receive, same]
  by_cases mine : o.author.id = t.responsible
  · by_cases over : t.state.terminal = true
    · simp [mine, over]
    · by_cases seen : o.expected = t.revision
      · cases moves : moved t.state o.kind with
        | error x => have := refused x moves; subst this; simp [mine, over, seen]
        | ok s => by_cases late : o.time.before t.startedAt = true <;> simp [mine, over, seen, late]
      · simp [mine, over, seen]
  · simp [mine]

/-! ### Cases for the code -/

def Text.code : Text → String | absent => "" | bad => "BAD" | good => "GOOD"

def Time.json : Time → Json | absent => Json.null | bad => "BAD" | at_ m => toString m

def Member.json (m : Member) : Json := Json.mkObj [("organization", m.organization), ("id", m.id)]

def Order.json (o : Order) : Json := Json.mkObj [("kind", o.kind.code), ("organization", o.organization),
  ("author", o.author.json), ("receiver", o.receiver.json), ("employee", o.employee.json),
  ("expected", toJson o.expected), ("reason", o.reason.code), ("time", o.time.json)]

/-- The trip of the cases: started by member 1, employee 1, at minute 100. -/
def begun : Trip := ⟨1, 1, 1, 100, .inProgress, 1, none, [], []⟩

def answers (t : Trip) : List Order → List Json
  | [] => []
  | o :: rest => (match apply t o with
      | .ok _ => Json.mkObj [("refusal", ""), ("missing", toJson ([] : List String))]
      | .error s => Json.mkObj [("refusal", s.refusal.code), ("missing", toJson s.missing)]) :: answers (step t o) rest

def tripCase (orders : List Order) : Json :=
  let t := run begun orders
  vector (Json.mkObj [("startedAt", toJson begun.startedAt), ("orders", Json.arr (orders.map (·.json)).toArray)])
    (Json.mkObj [("answers", Json.arr (answers begun orders).toArray), ("state", t.state.code),
      ("revision", t.revision),
      ("responsible", t.responsible), ("endedAt", optional t.endedAt),
      ("responsibleAt", toJson ([0, 109, 110, 111, 119, 120, 121, 999].map fun m => t.responsibleAt m)),
      ("handovers", Json.arr (t.handovers.map fun h => Json.mkObj [("revision", h.revision), ("giver", h.giver),
        ("receiver", h.receiver), ("recorder", h.recorder), ("minute", toJson h.minute)]).toArray),
      ("facts", Json.arr (t.facts.map fun f => Json.mkObj [("kind", f.kind.code), ("revision", f.revision),
        ("author", f.author)]).toArray)])

/-- A right command of member `m` at the revision `r` and the minute `at_`. -/
def good (kind : Kind) (m : Nat) (r : Int) (at_ : Int) : Order :=
  { kind, author := ⟨1, m⟩, employee := ⟨1, m⟩, expected := r, time := .at_ at_ }

/-- Member 3, a supervisor, gives the trip to the member `to_`. -/
def give (to_ : Nat) (r : Int) (at_ : Int) : Order :=
  { good .handover 3 r at_ with receiver := ⟨1, to_⟩, employee := ⟨1, to_⟩ }

/-- One thing wrong at a time, and two at once to see which check comes first. -/
def wrong (o : Order) : List Order :=
  [ { o with organization := 2 }, { o with author := ⟨1, 0⟩ }, { o with author := ⟨2, o.author.id⟩ },
    { o with author := ⟨1, 5⟩ }, { o with author := ⟨1, 5⟩, expected := 9 },
    { o with author := ⟨1, 5⟩, reason := .absent }, { o with expected := 0 }, { o with expected := o.expected + 1 },
    { o with expected := o.expected - 1 }, { o with reason := .bad }, { o with reason := .absent },
    { o with reason := .absent, time := .absent }, { o with time := .absent }, { o with time := .bad },
    { o with time := .at_ 99 }, { o with time := .at_ 100 }, { o with time := .at_ 99, expected := 9 } ]

def wrongHandover (o : Order) : List Order :=
  [ { o with receiver := ⟨1, 0⟩ }, { o with receiver := ⟨2, 2⟩ }, { o with employee := ⟨1, 0⟩ },
    { o with employee := ⟨2, 2⟩ }, { o with author := ⟨1, 1⟩ }, { o with author := ⟨1, 2⟩ },
    { o with receiver := ⟨1, 1⟩ }, { o with receiver := ⟨1, 3⟩ }, { o with time := .at_ 109 },
    { o with time := .at_ 110 }, { o with time := .at_ 0 } ]

/-- A command that the code cannot be given: a finish has no wrong evidence here, and a closure has no time. -/
def Order.usable (o : Order) : Bool := match o.kind with
  | .finish => o.reason ≠ .bad
  | .close => o.reason = .good && o.time ≠ .bad && o.time ≠ .absent
  | _ => true

def tripCases : Array Json :=
  let histories : List (List Order × Nat) :=
    [ ([], 1), ([good .pause 1 1 105], 1), ([give 2 1 110], 2), ([good .cancel 1 1 105], 1),
      ([good .finish 1 1 105], 1), ([good .close 4 1 0], 1) ]
  let alone := histories.flatMap fun (before, holder) =>
    let r : Int := before.length + 1
    let kinds := [good .pause holder r 130, good .resume holder r 130, good .cancel holder r 130,
      good .finish holder r 130, give (3 - holder) r 130, good .close 4 r 130]
    let wrongs := if before.length = 0 ∨ holder = 2 then
        kinds.flatMap fun o => wrong o ++ (if o.kind = .handover then wrongHandover o else [])
      else []
    ((kinds ++ wrongs).filter Order.usable).map fun o => before ++ [o]
  let long : List (List Order) :=
    [ [give 2 1 110, give 1 2 120, good .pause 1 3 125, good .resume 1 4 126, good .finish 1 5 130],
      [give 2 1 110, give 1 2 120, good .pause 2 3 125], [give 2 1 110, give 4 2 120], [give 2 1 110, give 4 2 110],
      [give 2 1 110, give 4 2 109], [give 2 1 110, give 4 1 120], [good .pause 1 1 105, good .resume 1 1 106],
      -- Two commands that saw the same revision, in both orders.
      [give 2 1 110, good .pause 1 1 115], [good .pause 1 1 115, give 2 1 110],
      [good .pause 1 1 115, good .cancel 1 1 116], [good .cancel 1 1 116, good .pause 1 1 115],
      -- The closure: by the one who started, by the one who has the trip now, by the driver's record, by a third one.
      [give 2 1 110, good .close 1 2 0], [give 2 1 110, good .close 2 2 0], [give 2 1 110, good .close 4 2 0],
      [{ good .close 4 1 0 with employee := ⟨1, 1⟩ }], [{ good .close 4 1 0 with employee := ⟨1, 0⟩ }],
      [{ good .close 4 1 0 with employee := ⟨2, 4⟩ }], [give 2 1 110, { good .close 4 1 0 with employee := ⟨1, 2⟩ }],
      [give 2 1 110, { good .close 1 2 0 with employee := ⟨1, 5⟩ }],
      [give 2 1 110, { good .close 2 2 0 with employee := ⟨1, 5⟩ }],
      [good .close 4 1 0, good .finish 1 2 130, give 2 2 130, good .close 4 2 0],
      -- The starter takes the trip back.
      [give 2 1 110, give 1 2 110, good .cancel 1 3 120] ]
  ((alone ++ long).map tripCase).toArray

def Receipt.json : Receipt → Json
  | .accepted r => Json.mkObj [("result", "ACCEPTED"), ("revision", r)]
  | .held code => Json.mkObj [("result", code), ("revision", (0 : Nat))]
  | .malformed => Json.mkObj [("result", "MALFORMED"), ("revision", (0 : Nat))]
  | .forbidden => Json.mkObj [("result", "FORBIDDEN"), ("revision", (0 : Nat))]

def receiptCases : Array Json := Id.run do
  let mut out := #[]
  for before in [[], [good .pause 1 1 105], [good .cancel 1 1 105], [good .finish 1 1 105], [good .close 4 1 0]] do
    let r : Int := before.length + 1
    for kind in [Kind.pause, .resume, .cancel] do
      let o := good kind 1 r 130
      for x in o :: [{ o with author := ⟨1, 2⟩ }, { o with expected := r + 1 }, { o with expected := r - 1 },
          { o with time := .at_ 99 }, { o with time := .at_ 100 }, { o with time := .at_ 99, expected := r + 1 },
          { o with author := ⟨1, 2⟩, time := .at_ 99 }, { o with reason := .absent }] do
        out := out.push (vector (Json.mkObj [("startedAt", toJson begun.startedAt),
          ("before", Json.arr (before.map (·.json)).toArray), ("order", x.json)]) (receive (run begun before) x).json)
  return out

def vectors : List Vectors :=
  [⟨"emp3/trip-commands", ["B-BR-EMP-390", "B-BR-EMP-394", "B-BR-EMP-395", "B-BR-EMP-396", "B-BR-EMP-397",
      "B-BR-EMP-399"], tripCases⟩,
   ⟨"emp3/trip-receipt", ["B-BR-EMP-391"], receiptCases⟩]

end Abastevo.Emp3Trip

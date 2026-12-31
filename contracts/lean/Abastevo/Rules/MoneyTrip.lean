import Abastevo.Rules.MoneyFleetUse

/-! The life of a trip: its commands, the distance that its own readings prove, and what becomes of a start that finds
the asset taken (`docs/enterprise/modules/trips.md` §4, `docs/enterprise/modules/fleet.md` §4). -/

namespace Abastevo.MoneyTrip

open Lean
open Abastevo.MoneyFleetUse (Life Decision Facts Starter decide_ optional)

/-! ### The table of the states -/

inductive State | planned | assigned | accepted | inProgress | paused | completed | cancelled
  deriving DecidableEq

def State.code : State → String
  | planned => "PLANNED" | assigned => "ASSIGNED" | accepted => "ACCEPTED" | inProgress => "IN_PROGRESS"
  | paused => "PAUSED" | completed => "COMPLETED" | cancelled => "CANCELLED"

def State.terminal : State → Bool | completed | cancelled => true | _ => false

/-- `close` is the closure of an open trip by a supervisor. -/
inductive Command | start | finish | pause | resume | cancel | close
  deriving DecidableEq

def Command.code : Command → String
  | start => "START" | finish => "FINISH" | pause => "PAUSE" | resume => "RESUME" | cancel => "CANCEL"
  | close => "CLOSE"

inductive Refusal
  | scope | invalid | incomplete | forbidden | self | transition | unsupported | conflict | finishBeforeStart
  | beforeStart
  deriving DecidableEq

def Refusal.code : Refusal → String
  | scope => "SCOPE" | invalid => "INVALID" | incomplete => "INCOMPLETE" | forbidden => "FORBIDDEN"
  | self => "SELF_CLOSURE"
  | transition => "INVALID_TRANSITION" | unsupported => "UNSUPPORTED_COMMAND" | conflict => "CONFLICT"
  | finishBeforeStart => "FINISH_BEFORE_START" | beforeStart => "BEFORE_START"

/-- `trip.Transition`. -/
def next (s : State) (c : Command) : Except Refusal State :=
  if s.terminal then .error .transition
  else if s ≠ .inProgress && s ≠ .paused then .error .unsupported
  else match c, s with
    | .finish, _ => .ok .completed
    | .close, _ => .ok .completed
    | .cancel, _ => .ok .cancelled
    | .pause, .inProgress => .ok .paused
    | .resume, .paused => .ok .inProgress
    | _, _ => .error .transition

/-! ### The commands of one trip (BR-TRIP-001, 003). Times are minutes. -/

structure Order where
  command : Command
  organization : Nat
  author : Nat
  /-- The employee of a supervisor; the other commands do not read it. -/
  employee : Nat
  /-- The revision that the author saw; `finish` and `close` do not read it. -/
  expected : Nat
  /-- The reason of a cancellation, the final reading of a finish or the reason why there is none. -/
  evidence : Bool
  at_ : Option Int

structure Fact where
  command : Command
  revision : Nat
  to_ : State
  author : Nat
  at_ : Option Int

structure Trip where
  organization : Nat
  asset : Nat
  driver : Nat
  author : Nat
  startedAt : Int
  state : State
  revision : Nat
  history : List Fact

/-- The trip with one more fact. -/
def Trip.record (t : Trip) (c : Command) (to_ : State) (author : Nat) (at_ : Option Int) : Trip :=
  { t with state := to_, revision := t.revision + 1, history := t.history ++ [⟨c, t.revision + 1, to_, author, at_⟩] }

/-- `Trip.Pause`, `Resume`, `Cancel`, `Finish` and `Close`, in the order of their checks. -/
def Trip.apply (t : Trip) (o : Order) : Except Refusal Trip :=
  let done (to_ : State) : Trip := t.record o.command to_ o.author (if o.command = .close then none else o.at_)
  if o.organization ≠ t.organization then .error .scope
  else match o.command with
    | .start => .error .invalid
    | .close =>
      if o.author = t.author ∨ o.employee = t.driver then .error .self
      else match next t.state .close with
        | .error e => .error e
        | .ok to_ => .ok (done to_)
    | .finish =>
      match o.at_ with
      | none => .error .incomplete
      | some at_ =>
        if !o.evidence then .error .incomplete
        else if o.author ≠ t.author then .error .forbidden
        else match next t.state .finish with
          | .error e => .error e
          | .ok to_ => if at_ < t.startedAt then .error .finishBeforeStart else .ok (done to_)
    | c =>
      if o.expected < 1 then .error .invalid
      else match o.at_ with
        | none => .error .incomplete
        | some at_ =>
          if c = .cancel ∧ o.evidence = false then .error .incomplete
          else if o.author ≠ t.author then .error .forbidden
          else if t.state.terminal then .error .transition
          else if o.expected ≠ t.revision then .error .conflict
          else match next t.state c with
            | .error e => .error e
            | .ok to_ => if at_ < t.startedAt then .error .beforeStart else .ok (done to_)

/-- What is refused changes nothing. -/
def Trip.step (t : Trip) (o : Order) : Trip := match t.apply o with | .ok u => u | .error _ => t
def Trip.run (t : Trip) (orders : List Order) : Trip := orders.foldl Trip.step t

/-- What an accepted order writes, and everything that had to be right for it. -/
theorem accepted (t u : Trip) (o : Order) (h : t.apply o = .ok u) :
    ∃ to_ at_, u = t.record o.command to_ o.author at_ ∧
      o.organization = t.organization ∧ next t.state o.command = .ok to_ ∧
      (∀ a, at_ = some a → o.at_ = some a ∧ t.startedAt ≤ a) ∧
      (o.command ≠ .close → o.author = t.author) ∧
      (o.command ≠ .close → o.command ≠ .finish → o.expected = t.revision) := by
  simp only [Trip.apply] at h
  split at h
  · simp at h
  · rename_i scope
    have own : o.organization = t.organization := Decidable.not_not.mp scope
    split at h
    · simp at h
    · rename_i kind
      split at h
      · simp at h
      · split at h
        · simp at h
        · rename_i to_ ok
          simp only [Except.ok.injEq] at h
          refine ⟨to_, none, ?_, own, by rw [kind]; exact ok, by simp, by simp [kind], by simp [kind]⟩
          rw [← h, kind]
    · rename_i kind
      split at h
      · simp at h
      · rename_i at_ said
        split at h
        · simp at h
        · split at h
          · simp at h
          · rename_i same
            split at h
            · simp at h
            · rename_i to_ ok
              split at h
              · simp at h
              · rename_i late
                simp only [Except.ok.injEq] at h
                refine ⟨to_, some at_, ?_, own, by rw [kind]; exact ok, ?_, fun _ => Decidable.not_not.mp same,
                  by simp [kind]⟩
                · rw [← h]; simp [kind, said]
                · intro a is; simp only [Option.some.injEq] at is; subst is; exact ⟨said, by omega⟩
    · rename_i notStart notClose notFinish
      split at h
      · simp at h
      · split at h
        · simp at h
        · rename_i at_ said
          split at h
          · simp at h
          · split at h
            · simp at h
            · rename_i same
              split at h
              · simp at h
              · split at h
                · simp at h
                · rename_i seen
                  split at h
                  · simp at h
                  · rename_i to_ ok
                    split at h
                    · simp at h
                    · rename_i late
                      simp only [Except.ok.injEq] at h
                      refine ⟨to_, some at_, ?_, own, ok, ?_, fun _ => Decidable.not_not.mp same,
                        fun _ _ => Decidable.not_not.mp seen⟩
                      · rw [← h]; simp [said]
                      · intro a is; simp only [Option.some.injEq] at is; subst is; exact ⟨said, by omega⟩

/-- A trip keeps its organization, its asset, its driver, who started it and when. Each fact names who wrote it. -/
@[rule "BR-TRIP-001"]
theorem a_trip_keeps_what_it_is_about (t : Trip) (orders : List Order) :
    (t.run orders).organization = t.organization ∧ (t.run orders).asset = t.asset ∧
      (t.run orders).driver = t.driver ∧ (t.run orders).author = t.author ∧
      (t.run orders).startedAt = t.startedAt ∧
      ∃ added, (t.run orders).history = t.history ++ added ∧ ∀ f ∈ added, ∃ o ∈ orders,
        o.organization = t.organization ∧ f.command = o.command ∧ f.author = o.author := by
  induction orders generalizing t with
  | nil => exact ⟨rfl, rfl, rfl, rfl, rfl, [], by simp [Trip.run], by simp⟩
  | cons o rest ih =>
    have one : (t.run (o :: rest)) = (t.step o).run rest := rfl
    rw [one]
    obtain ⟨a, b, c, d, e, added, all, each⟩ := ih (t.step o)
    simp only [Trip.step] at a b c d e all each ⊢
    split at a
    · rename_i u ok
      obtain ⟨to_, at_, rfl, own, _⟩ := accepted t u o ok
      simp only [ok] at a b c d e all each ⊢
      refine ⟨a, b, c, d, e, _ :: added, by rw [all, Trip.record, List.append_assoc]; rfl, fun f m => ?_⟩
      cases List.mem_cons.mp m with
      | inl same => exact ⟨o, by simp, own, by rw [same], by rw [same]⟩
      | inr inside => obtain ⟨x, mx, rest_⟩ := each f inside; exact ⟨x, List.mem_cons_of_mem _ mx, rest_⟩
    · rename_i e_ no
      simp only [no] at a b c d e all each ⊢
      refine ⟨a, b, c, d, e, added, all, fun f m => ?_⟩
      obtain ⟨x, mx, rest_⟩ := each f m
      exact ⟨x, List.mem_cons_of_mem _ mx, rest_⟩

/-- Another organization never changes a trip, whatever it sends. -/
@[rule "BR-TRIP-001"]
theorem another_organization_changes_nothing (t : Trip) (orders : List Order)
    (others : ∀ o ∈ orders, o.organization ≠ t.organization) : t.run orders = t := by
  induction orders with
  | nil => rfl
  | cons o rest ih =>
    have refused : t.step o = t := by simp [Trip.step, Trip.apply, others o (by simp)]
    show (t.step o).run rest = t
    rw [refused]; exact ih fun x m => others x (List.mem_cons_of_mem _ m)

/-- After a trip is closed no command changes it: a late fact goes to the review and never into the trip. -/
@[rule "BR-TRIP-003"]
theorem a_closed_trip_is_final (t : Trip) (orders : List Order) (closed : t.state.terminal = true) :
    t.run orders = t := by
  induction orders with
  | nil => rfl
  | cons o rest ih =>
    have refused : t.step o = t := by
      simp only [Trip.step]
      split
      · rename_i u ok
        obtain ⟨to_, _, _, _, moves, _⟩ := accepted t u o ok
        simp [next, closed] at moves
      · rfl
    show (t.step o).run rest = t
    rw [refused]; exact ih

/-- The same order sent again changes nothing: it saw a revision that is gone, or the trip is over. -/
@[rule "BR-TRIP-003"]
theorem a_repeated_order_changes_nothing (t u : Trip) (o : Order) (first : t.apply o = .ok u) : u.step o = u := by
  obtain ⟨to_, at_, new, _, moves, _, _, seen⟩ := accepted t u o first
  simp only [Trip.step]
  split
  · rename_i v again
    obtain ⟨_, _, _, _, moves2, _, _, seen2⟩ := accepted u v o again
    have state : u.state = to_ := by rw [new]; rfl
    have revision : u.revision = t.revision + 1 := by rw [new]; rfl
    by_cases c : o.command = .close
    · rw [c] at moves moves2
      have : to_ = .completed := by
        simp only [next] at moves; split at moves; simp at moves; split at moves <;> simp at moves; exact moves.symm
      simp [next, state, this, State.terminal] at moves2
    · by_cases f : o.command = .finish
      · rw [f] at moves moves2
        have : to_ = .completed := by
          simp only [next] at moves; split at moves; simp at moves; split at moves <;> simp at moves; exact moves.symm
        simp [next, state, this, State.terminal] at moves2
      · have := seen c f; have := seen2 c f; omega
  · rfl

/-- The revision counts every accepted fact, so nothing is written or lost in silence, and no fact is before the
start. -/
@[rule "BR-TRIP-003" "BR-TRIP-004"]
theorem every_fact_has_its_revision_and_none_is_before_the_start (t : Trip) (orders : List Order)
    (count : t.revision = t.history.length + 1)
    (start : ∀ f ∈ t.history, ∀ a, f.at_ = some a → t.startedAt ≤ a) :
    (t.run orders).revision = (t.run orders).history.length + 1 ∧
      ∀ f ∈ (t.run orders).history, ∀ a, f.at_ = some a → t.startedAt ≤ a := by
  induction orders generalizing t with
  | nil => exact ⟨count, start⟩
  | cons o rest ih =>
    show ((t.step o).run rest).revision = ((t.step o).run rest).history.length + 1 ∧
      ∀ f ∈ ((t.step o).run rest).history, ∀ a, f.at_ = some a → t.startedAt ≤ a
    simp only [Trip.step]
    split
    · rename_i u ok
      obtain ⟨to_, at_, rfl, _, _, late, _⟩ := accepted t u o ok
      refine ih (t.record o.command to_ o.author at_) (by simp [Trip.record, count]) ?_
      intro f m a is
      simp only [Trip.record, List.mem_append, List.mem_singleton] at m
      cases m with
      | inl old => exact start f old a is
      | inr new => subst new; exact (late a is).2
    · exact ih t count start

/-! ### The distance of a trip (BR-TRIP-004, BR-METER-022) -/

structure Reading where
  segment : Nat
  value : Nat
  deriving DecidableEq

/-- How the trip ended. A reading that nobody made is `none`. -/
inductive Ending | running | finished (reading : Option Reading) | cancelled | closed
  deriving DecidableEq

inductive Usage | measured (delta : Nat) | notMeasured (reason : String)
  deriving DecidableEq

/-- `Trip.MeterUsage`. -/
def usage (departure : Option Reading) : Ending → Usage
  | .cancelled => .notMeasured "CANCELLED"
  | .closed => .notMeasured "READING_ABSENT"
  | .running => .notMeasured "NOT_FINISHED"
  | .finished arrival => match departure, arrival with
    | some a, some b =>
      if a.segment ≠ b.segment then .notMeasured "DIFFERENT_SEGMENT"
      else if b.value < a.value then .notMeasured "DECREASING"
      else .measured (b.value - a.value)
    | _, _ => .notMeasured "READING_ABSENT"

/-- A distance exists only between the two readings of the trip itself, on one segment, and it is their exact
difference. Without one of them there is no distance. -/
@[rule "BR-TRIP-004" "BR-METER-022"]
theorem a_trip_never_invents_its_distance (departure : Option Reading) (ending : Ending) (delta : Nat) :
    usage departure ending = .measured delta ↔ ∃ segment value,
      departure = some ⟨segment, value⟩ ∧ ending = .finished (some ⟨segment, value + delta⟩) := by
  constructor
  · intro h
    cases ending with
    | finished arrival =>
      cases departure with
      | none => simp [usage] at h
      | some a =>
        cases arrival with
        | none => simp [usage] at h
        | some b =>
          obtain ⟨s, v⟩ := a
          obtain ⟨s', v'⟩ := b
          simp only [usage] at h
          by_cases same : s = s'
          · by_cases less : v' < v
            · simp [same, less] at h
            · simp only [same, ne_eq, not_true_eq_false, less, ite_false, Usage.measured.injEq] at h
              refine ⟨s, v, rfl, ?_⟩
              have : v' = v + delta := by omega
              rw [same, this]
          · simp [same] at h
    | _ => simp [usage] at h
  · rintro ⟨segment, value, rfl, rfl⟩
    simp only [usage, ne_eq, not_true_eq_false, ite_false]
    rw [ite_eq_right (by omega)]; congr 1; omega

/-! ### A start that finds the asset taken (BR-FLEET-009, 026, 027, BR-TRIP-002) -/

/-- What the authority said about the author of the start. -/
inductive Disposition | apply | permissionChanged | disposalEnded
  deriving DecidableEq

def Disposition.code : Disposition → String
  | apply => "APPLY" | permissionChanged => "HOLD_PERMISSION_CHANGED" | disposalEnded => "HOLD_DISPOSAL_ENDED"

inductive Hold | permissionChanged | busy | unavailable
  deriving DecidableEq

def Hold.code : Hold → String
  | permissionChanged => "PERMISSION_CHANGED" | busy => "ASSET_BUSY" | unavailable => "ASSET_UNAVAILABLE"

/-- What the server found when it received a start. -/
structure Found where
  disposition : Disposition
  life : Life
  disposedAt : Option Int
  /-- The instant that the start declares. -/
  at_ : Int
  decision : Decision

/-- `startHold` of the intake: the reason to hold the start for review, or none. `active` is whether the asset has a
trip in progress now. -/
def hold (f : Found) (active : Bool) : Option Hold :=
  if f.disposition = .permissionChanged then some .permissionChanged
  else if f.life ≠ .active ∨ f.disposedAt.any (fun d => decide (d ≤ f.at_)) = true then some .unavailable
  else if f.disposition = .disposalEnded then some .permissionChanged
  else match f.decision with
    | .busy => some .busy
    | .unavailable => some .unavailable
    | .admitted => if active then some .busy else none

/-- An operation from the disposal on is held, and so is any other while the asset is out of service. -/
@[rule "BR-FLEET-009" "BR-FLEET-027"]
theorem an_operation_after_the_disposal_is_held (f : Found) (active : Bool)
    (gone : f.life ≠ .active ∨ ∃ d, f.disposedAt = some d ∧ d ≤ f.at_) :
    hold f active = some .unavailable ∨ hold f active = some .permissionChanged := by
  have found : f.life ≠ .active ∨ f.disposedAt.any (fun d => decide (d ≤ f.at_)) = true := by
    cases gone with
    | inl out => exact .inl out
    | inr sold => obtain ⟨d, is, le⟩ := sold; exact .inr (by simp [is, le])
  simp only [hold, found, ite_true]
  split
  · exact .inr rfl
  · exact .inl rfl

/-- Busy means another trip, and nothing else stands against the start. -/
@[rule "BR-FLEET-027"]
theorem busy_always_means_another_trip (f : Found) (active : Bool) (h : hold f active = some .busy) :
    f.life = .active ∧ f.disposition = .apply ∧ (f.decision = .busy ∨ (f.decision = .admitted ∧ active = true)) := by
  obtain ⟨disposition, life, disposedAt, at_, decision⟩ := f
  simp only [hold] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i fine
      simp only [not_or] at fine
      split at h
      · simp at h
      · refine ⟨Decidable.not_not.mp fine.1, by cases disposition <;> simp_all, ?_⟩
        cases decision <;> cases active <;> simp_all

/-- A start is applied only when the asset admits it and has no trip. -/
@[rule "BR-FLEET-027"]
theorem a_start_is_applied_only_on_a_free_asset (facts : Facts) (starter : Starter) (at_ now : Int)
    (disposition : Disposition) (disposedAt : Option Int) (active : Bool)
    (h : hold ⟨disposition, facts.life, disposedAt, at_, decide_ facts starter at_ now⟩ active = none) :
    disposition = .apply ∧ facts.life = .active ∧ decide_ facts starter at_ now = .admitted ∧ active = false := by
  generalize decide_ facts starter at_ now = decision at h
  generalize facts.life = life at h
  simp only [hold] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i fine
      simp only [not_or] at fine
      split at h
      · simp at h
      · refine ⟨by cases disposition <;> simp_all, Decidable.not_not.mp fine.1, ?_⟩
        cases decision <;> cases active <;> simp_all

/-- What the server receives about one asset, one after the other: the lock of the asset puts them in a line. -/
inductive Event | start (trip : Nat) (found : Found) | end_ (trip : Nat)

structure Asset where
  active : List Nat
  over : List Nat
  held : List (Nat × Hold)

def Asset.receive (a : Asset) : Event → Asset
  | .start trip found => match hold found (!a.active.isEmpty) with
    | none => { a with active := trip :: a.active }
    | some reason => { a with held := (trip, reason) :: a.held }
  | .end_ trip => ⟨a.active.filter (· ≠ trip), a.active.filter (· = trip) ++ a.over, a.held⟩

/-- An asset never has two trips at once, whatever arrives and in whatever order. -/
@[rule "BR-FLEET-026" "BR-TRIP-002"]
theorem an_asset_has_at_most_one_active_trip (events : List Event) (a : Asset) (one : a.active.length ≤ 1) :
    (events.foldl Asset.receive a).active.length ≤ 1 := by
  induction events generalizing a with
  | nil => exact one
  | cons e rest ih =>
    refine ih _ ?_
    cases e with
    | start trip found =>
      simp only [Asset.receive]
      split
      · rename_i free
        have empty : a.active = [] := by
          cases h : a.active with
          | nil => rfl
          | cons x y =>
            simp only [h, List.isEmpty_cons, Bool.not_false, hold] at free
            split at free <;> try simp at free
            split at free <;> try simp at free
            split at free <;> try simp at free
            split at free <;> simp at free
        simp [empty]
      · exact one
    | end_ trip => exact Nat.le_trans (List.length_filter_le ..) one

/-- And no start is lost: it is the active trip, a trip that is over, or it waits for a person with its reason. -/
@[rule "BR-FLEET-027" "BR-TRIP-002"]
theorem no_start_is_ever_discarded (events : List Event) (a : Asset) (trip : Nat)
    (sent : (∃ found, .start trip found ∈ events) ∨ trip ∈ a.active ∨ trip ∈ a.over ∨ ∃ r, (trip, r) ∈ a.held) :
    let b := events.foldl Asset.receive a
    trip ∈ b.active ∨ trip ∈ b.over ∨ ∃ r, (trip, r) ∈ b.held := by
  induction events generalizing a with
  | nil => simpa using sent
  | cons e rest ih =>
    refine ih (a.receive e) ?_
    have kept : (trip ∈ a.active ∨ trip ∈ a.over ∨ ∃ r, (trip, r) ∈ a.held) →
        trip ∈ (a.receive e).active ∨ trip ∈ (a.receive e).over ∨ ∃ r, (trip, r) ∈ (a.receive e).held := by
      intro h
      cases e with
      | start other found =>
        simp only [Asset.receive]
        split
        · rcases h with h | h | h
          · exact .inl (List.mem_cons_of_mem _ h)
          · exact .inr (.inl h)
          · exact .inr (.inr h)
        · rcases h with h | h | ⟨r, h⟩
          · exact .inl h
          · exact .inr (.inl h)
          · exact .inr (.inr ⟨r, List.mem_cons_of_mem _ h⟩)
      | end_ other =>
        simp only [Asset.receive, List.mem_filter, List.mem_append, decide_eq_true_eq]
        rcases h with h | h | h
        · by_cases same : trip = other
          · exact .inr (.inl (.inl ⟨h, same⟩))
          · exact .inl ⟨h, same⟩
        · exact .inr (.inl (.inr h))
        · exact .inr (.inr h)
    rcases sent with ⟨found, m⟩ | old
    · cases List.mem_cons.mp m with
      | inr later => exact .inl ⟨found, later⟩
      | inl now_ =>
        subst now_
        refine .inr ?_
        simp only [Asset.receive]
        split
        · exact .inl (by simp)
        · rename_i reason _; exact .inr (.inr ⟨reason, by simp⟩)
    · exact .inr (kept old)

/-! ### Cases for the code -/

def State.all : List State := [.planned, .assigned, .accepted, .inProgress, .paused, .completed, .cancelled]

def transitionCases : Array Json :=
  (State.all.flatMap fun s => [Command.start, .finish, .pause, .resume, .cancel].map fun c =>
    vector (Json.mkObj [("from", s.code), ("command", c.code)]) (match next s c with
      | .ok to_ => Json.mkObj [("to", to_.code), ("refusal", "")]
      | .error e => Json.mkObj [("to", ""), ("refusal", e.code)])).toArray

def Order.json (o : Order) : Json := Json.mkObj [("command", o.command.code), ("organization", o.organization),
  ("author", o.author), ("employee", o.employee), ("expected", o.expected), ("evidence", o.evidence),
  ("at", optional o.at_)]

/-- What each order of a list was answered. -/
def answers (t : Trip) : List Order → List String
  | [] => []
  | o :: rest => (match t.apply o with | .ok _ => "" | .error e => e.code) :: answers (t.step o) rest

def begun : Trip := ⟨1, 1, 1, 1, 100, .inProgress, 1, []⟩

def commandCase (orders : List Order) : Json :=
  let t := begun.run orders
  vector (Json.mkObj [("startedAt", toJson begun.startedAt), ("orders", Json.arr (orders.map (·.json)).toArray)])
    (Json.mkObj [("answers", toJson (answers begun orders)), ("organization", t.organization), ("asset", t.asset),
      ("driver", t.driver), ("author", t.author), ("startedAt", toJson t.startedAt), ("state", t.state.code),
      ("revision", t.revision), ("history", Json.arr (t.history.map fun f => Json.mkObj [("command", f.command.code),
        ("revision", f.revision), ("to", f.to_.code), ("author", f.author), ("at", optional f.at_)]).toArray)])

def commandCases : Array Json :=
  let good (c : Command) (expected : Nat) (at_ : Int) : Order :=
    { command := c, organization := 1, author := if c = .close then 2 else 1, employee := if c = .close then 2 else 1,
      expected, evidence := true, at_ := some at_ }
  let kinds : List Command := [.pause, .resume, .cancel, .finish, .close]
  let before : List (List Order) := [[], [good .pause 1 110], [good .finish 1 150]]
  let wrong (o : Order) : List Order := [{ o with organization := 2 }, { o with author := 3 - o.author },
    { o with employee := 3 - o.employee }, { o with expected := 0 }, { o with expected := o.expected + 1 },
    { o with expected := o.expected - 1 }, { o with evidence := false }, { o with at_ := none },
    { o with at_ := some 99 },
    { o with at_ := some 100 }]
  -- Each command with one thing wrong, on a trip that runs, one that is paused and one that is over.
  let alone := before.flatMap fun list => kinds.flatMap fun c =>
    let o := good c (list.length + 1) 160
    -- `close` always states why there is no reading.
    (o :: (wrong o).filter fun w => c ≠ .close || w.evidence).map fun w => list ++ [w]
  let long : List (List Order) :=
    [ [good .pause 1 110, good .resume 2 120], [good .pause 1 110, good .resume 2 120, good .pause 3 130],
      [good .cancel 1 110], [good .close 1 0], [good .pause 1 110, good .cancel 2 120],
      [good .pause 1 110, good .finish 1 120],
      [good .pause 1 110, good .close 1 0],
      -- The same order twice.
      [good .pause 1 110, good .pause 1 110], [good .cancel 1 110, good .cancel 1 110],
      [good .finish 1 150, good .finish 1 150],
      [good .close 1 0, good .close 1 0], [good .pause 1 110, good .resume 2 120, good .resume 2 120],
      -- After the end.
      [good .cancel 1 110, good .resume 2 120], [good .cancel 1 110, good .finish 1 150],
      [good .cancel 1 110, good .close 1 0],
      [good .close 1 0, good .finish 1 150], [good .close 1 0, good .cancel 2 120],
      [good .finish 1 150, good .close 1 0],
      -- What is refused leaves no trace in the middle.
      [good .resume 1 105, good .pause 1 110, { good .cancel 2 115 with author := 2 }, good .resume 2 120,
      good .finish 1 99,
        good .finish 1 150, good .pause 4 160] ]
  ((alone ++ long).map commandCase).toArray

def Usage.json : Usage → Json
  | .measured delta => Json.mkObj [("status", "MEASURED"), ("reason", ""), ("delta", delta)]
  | .notMeasured reason => Json.mkObj [("status", "NOT_MEASURED"), ("reason", reason), ("delta", .null)]

def usageCases : Array Json :=
  let reading : Option Reading → Json
    | some r => Json.mkObj [("segment", r.segment), ("value", r.value)]
    | none => .null
  let arrivals : List (Option Reading) := [none, some ⟨1, 0⟩, some ⟨1, 99999⟩, some ⟨1, 100000⟩, some ⟨1, 100001⟩,
    some ⟨1, 250500⟩, some ⟨2, 250500⟩, some ⟨2, 100000⟩]
  let endings : List (String × Option Reading × Ending) := [("RUNNING", none, .running),
    ("CANCELLED", none, .cancelled),
    ("CLOSED", none, .closed)] ++ arrivals.map fun a => ("FINISHED", a, .finished a)
  ([none, some ⟨1, 100000⟩, some ⟨1, 0⟩].flatMap fun departure => endings.map fun (name, arrival, ending) =>
    vector (Json.mkObj [("departure", reading departure), ("ending", name), ("arrival", reading arrival)])
      (usage departure ending).json).toArray

def holdCases : Array Json :=
  let one (f : Found) (active : Bool) : Json :=
    vector (Json.mkObj [("disposition", f.disposition.code), ("life", f.life.code),
      ("disposedAt", optional f.disposedAt),
        ("at", toJson f.at_), ("decision", f.decision.code), ("active", active)])
      (((hold f active).map Hold.code).getD "")
  ([Disposition.apply, .permissionChanged, .disposalEnded].flatMap fun disposition =>
    [Life.active, .inactive, .disposed].flatMap fun life =>
      [none, some 99, some 100, some 101].flatMap fun disposedAt =>
      [Decision.admitted, .busy, .unavailable].flatMap fun decision => [false, true].map fun active =>
        one ⟨disposition, life, disposedAt, 100, decision⟩ active) ++
    ([Life.draft, .archived].map fun life => one ⟨.apply, life, none, 100, .admitted⟩ false) |>.toArray

def vectors : List Vectors :=
  [ ⟨"money/trip-transition", ["BR-TRIP-003"], transitionCases⟩,
    ⟨"money/trip-commands", ["BR-TRIP-001", "BR-TRIP-003", "BR-TRIP-004"], commandCases⟩,
    ⟨"money/trip-usage", ["BR-TRIP-004", "BR-METER-022"], usageCases⟩,
    ⟨"money/trip-start-hold", ["BR-FLEET-009", "BR-FLEET-026", "BR-FLEET-027", "BR-TRIP-002"], holdCases⟩ ]

end Abastevo.MoneyTrip

import Abastevo.Rules.MoneyTrip

/-! The session that records the way of one trip (`docs/enterprise/contract.md`, B-BR-EMP-421 to 426). Times are
minutes and `none` is an instant that was not set; an identity is 0 when it is absent. The history of a session has its
newest entry first. -/

namespace Abastevo.Emp4Session

open Lean (Json toJson)

inductive State | notStarted | recording | suspended | interrupted | ended
  deriving DecidableEq

def State.code : State → String
  | notStarted => "NOT_STARTED" | recording => "RECORDING" | suspended => "SUSPENDED" | interrupted => "INTERRUPTED"
  | ended => "ENDED"

inductive Permission | precise | approximate | denied | absent
  deriving DecidableEq

def Permission.code : Permission → String
  | precise => "PRECISE" | approximate => "APPROXIMATE" | denied => "NONE" | absent => ""

inductive Origin | screen | notification | personal | boot | worker | push | geofence | server | absent
  deriving DecidableEq

def Origin.code : Origin → String
  | screen => "TRIP_SCREEN" | notification => "NOTIFICATION" | personal => "PERSONAL" | boot => "BOOT"
  | worker => "WORKER" | push => "PUSH" | geofence => "GEOFENCE" | server => "SERVER" | absent => ""

inductive Policy | off | optional | expected | absent
  deriving DecidableEq

def Policy.code : Policy → String
  | off => "OFF" | optional => "OPTIONAL" | expected => "EXPECTED" | absent => ""

inductive Cause
  | notStarted | permissionDenied | notificationBlocked | tripPaused | longStationary | permissionRevoked
  | processStopped | deviceRestarted | stoppedByDriver | ownerChanged | precisionReduced | tripCompleted
  | tripCancelled | membershipEnded | deviceRevoked | absent
  deriving DecidableEq

def Cause.code : Cause → String
  | notStarted => "NOT_STARTED" | permissionDenied => "PERMISSION_DENIED"
  | notificationBlocked => "NOTIFICATION_BLOCKED" | tripPaused => "TRIP_PAUSED" | longStationary => "LONG_STATIONARY"
  | permissionRevoked => "PERMISSION_REVOKED" | processStopped => "PROCESS_STOPPED"
  | deviceRestarted => "DEVICE_RESTARTED" | stoppedByDriver => "STOPPED_BY_DRIVER" | ownerChanged => "OWNER_CHANGED"
  | precisionReduced => "PRECISION_REDUCED" | tripCompleted => "TRIP_COMPLETED" | tripCancelled => "TRIP_CANCELLED"
  | membershipEnded => "MEMBERSHIP_ENDED" | deviceRevoked => "DEVICE_REVOKED" | absent => ""

inductive Actor | driver | device | trip | server
  deriving DecidableEq

def Actor.code : Actor → String
  | driver => "DRIVER" | device => "DEVICE" | trip => "TRIP" | server => "SERVER"

/-- A member, a trip or a session, of its organization. -/
structure Ref where
  organization : Nat
  id : Nat
  deriving DecidableEq

/-- What the owner of the trips says about the trip; an unknown state is `none`. -/
structure Facts where
  ref : Ref
  driver : Ref
  state : Option MoneyTrip.State
  deriving DecidableEq

structure Entry where
  state : State
  cause : Cause
  actor : Actor
  permission : Permission
  minute : Int
  deriving DecidableEq

structure Session where
  ref : Ref
  trip : Ref
  owner : Ref
  history : List Entry
  deriving DecidableEq

def Session.state (s : Session) : State := (s.history.head?.map (·.state)).getD .notStarted
def Session.lastMinute (s : Session) : Int := (s.history.head?.map (·.minute)).getD 0

inductive Refusal
  | scope | invalid | forbidden | off | personal | implicit | sessionExists | transition | tripState | outOfOrder
  deriving DecidableEq

def Refusal.code : Refusal → String
  | scope => "SCOPE" | invalid => "INVALID" | forbidden => "FORBIDDEN" | off => "TRACKING_OFF"
  | personal => "PERSONAL_TRIP" | implicit => "IMPLICIT_START" | sessionExists => "SESSION_EXISTS"
  | transition => "INVALID_TRANSITION" | tripState => "TRIP_STATE" | outOfOrder => "OUT_OF_ORDER"

/-- The first refusal of a list of checks. -/
def first : List (Bool × Refusal) → Option Refusal
  | [] => none
  | (wrong, r) :: rest => if wrong then some r else first rest

theorem first_none (l : List (Bool × Refusal)) : first l = none ↔ ∀ x ∈ l, x.1 = false := by
  induction l with
  | nil => simp [first]
  | cons a rest ih =>
    obtain ⟨wrong, r⟩ := a
    cases wrong <;> simp [first, ih]

/-! ### Opening (B-BR-EMP-421) -/

structure Opening where
  organization : Nat := 1
  session : Ref := ⟨1, 9⟩
  trip : Facts
  author : Ref
  origin : Origin := .screen
  policy : Policy := .optional
  minute : Option Int := some 0
  /-- The session that the trip already has, with its own trip. -/
  existing : Option (Ref × Ref) := none
  deriving DecidableEq

def Ref.checks (r : Ref) (organization : Nat) : List (Bool × Refusal) :=
  [(decide (r.id = 0), .invalid), (decide (r.organization ≠ organization), .scope)]

def Facts.checks (f : Facts) (organization : Nat) : List (Bool × Refusal) :=
  f.ref.checks organization ++ f.driver.checks organization ++ [(f.state.isNone, .invalid)]

def Origin.checks (o : Origin) : List (Bool × Refusal) :=
  [(decide (o = .personal), .personal), (decide (o ≠ .screen), .implicit)]

/-- `Open`: the first check that fails. -/
def Opening.refuse (o : Opening) : Option Refusal := first <|
  o.session.checks o.organization ++ o.trip.checks o.organization ++ o.author.checks o.organization ++
  [(decide (o.origin = .absent), .invalid), (decide (o.policy = .absent), .invalid), (o.minute.isNone, .invalid)] ++
  (match o.existing with
    | none => []
    | some (ref, trip) => ref.checks o.organization ++ [(decide (trip ≠ o.trip.ref), .scope)]) ++
  o.origin.checks ++
  [(decide (o.author ≠ o.trip.driver), .forbidden), (decide (o.policy = .off), .off),
    (decide (o.trip.state ≠ some .inProgress), .tripState), (o.existing.isSome, .sessionExists)]

def Opening.open_ (o : Opening) : Except Refusal Session := match o.refuse with
  | some r => .error r
  | none => .ok ⟨o.session, o.trip.ref, o.author,
      [⟨.notStarted, .notStarted, .driver, .absent, o.minute.getD 0⟩]⟩

/-! ### The commands (B-BR-EMP-422 to 425) -/

inductive Kind | start | resume | suspend | interrupt | reduce | end_ | follow
  deriving DecidableEq

def Kind.code : Kind → String
  | start => "START" | resume => "RESUME" | suspend => "SUSPEND" | interrupt => "INTERRUPT" | reduce => "REDUCE"
  | end_ => "END" | follow => "FOLLOW"

structure Order where
  kind : Kind
  organization : Nat := 1
  trip : Facts
  author : Ref := ⟨1, 1⟩
  origin : Origin := .screen
  permission : Permission := .precise
  /-- The notification of the recording is visible. -/
  visible : Bool := true
  cause : Cause := .absent
  minute : Option Int
  deriving DecidableEq

structure Rule where
  kind : Kind
  to_ : State
  actor : Actor
  trip : List MoneyTrip.State
  deriving DecidableEq

def Cause.rule : Cause → Option Rule
  | .tripPaused => some ⟨.suspend, .suspended, .trip, [.paused]⟩
  | .longStationary => some ⟨.suspend, .suspended, .device, [.inProgress]⟩
  | .stoppedByDriver => some ⟨.interrupt, .interrupted, .driver, [.inProgress]⟩
  | .permissionRevoked | .notificationBlocked | .processStopped | .deviceRestarted | .ownerChanged =>
    some ⟨.interrupt, .interrupted, .device, [.inProgress]⟩
  | .precisionReduced => some ⟨.reduce, .recording, .device, [.inProgress]⟩
  | .tripCompleted => some ⟨.end_, .ended, .trip, [.completed]⟩
  | .tripCancelled => some ⟨.end_, .ended, .trip, [.cancelled]⟩
  | .membershipEnded | .deviceRevoked =>
    some ⟨.end_, .ended, .server, [.inProgress, .paused, .completed, .cancelled]⟩
  | .notStarted | .permissionDenied | .absent => none

/-- A reduction, or the first entry after a time without recording, opens a period with its own precision. -/
def opens (e : Entry) (before : List Entry) : Bool :=
  decide (e.state = .recording) &&
    (decide (e.cause = .precisionReduced) || !(before.head?.any fun x => decide (x.state = .recording)))

/-- `Session.Precision`; `absent` when nothing is recorded. -/
def precisionOf : List Entry → Permission
  | [] => .absent
  | e :: before => if e.state ≠ .recording then .absent else if opens e before then e.permission else precisionOf before

def Session.precision (s : Session) : Permission := precisionOf s.history

/-- The entry that an accepted command adds. A trip that is followed may ask for nothing. -/
def entry (s : Session) (o : Order) : Option Entry :=
  let minute := o.minute.getD 0
  match o.kind with
  | .start | .resume => some <|
    if o.permission = .denied then ⟨s.state, .permissionDenied, .driver, o.permission, minute⟩
    else if o.visible = false then ⟨s.state, .notificationBlocked, .driver, o.permission, minute⟩
    else ⟨.recording, .absent, .driver, o.permission, minute⟩
  | .follow => match o.trip.state with
    | some .paused => if s.state = .recording then some ⟨.suspended, .tripPaused, .trip, .absent, minute⟩ else none
    | some .completed => if s.state = .ended then none else some ⟨.ended, .tripCompleted, .trip, .absent, minute⟩
    | some .cancelled => if s.state = .ended then none else some ⟨.ended, .tripCancelled, .trip, .absent, minute⟩
    | _ => none
  | _ => o.cause.rule.map fun r =>
    ⟨r.to_, o.cause, r.actor, if o.kind = .reduce then .approximate else .absent, minute⟩

/-- Whether the state of the session takes the command. -/
def allows (s : Session) : Kind → Bool
  | .start => decide (s.state = .notStarted)
  | .resume => decide (s.state = .suspended) || decide (s.state = .interrupted)
  | .suspend | .interrupt => decide (s.state = .recording)
  | .reduce => decide (s.precision = .precise)
  | .end_ => decide (s.state ≠ .ended)
  | .follow => true

/-- `Session.check`, then the checks of each command. -/
def refuse (s : Session) (o : Order) : Option Refusal := first <|
  s.ref.checks o.organization ++ o.trip.checks o.organization ++ [(decide (o.trip.ref ≠ s.trip), .scope)] ++
  (match o.kind with
    | .start | .resume => o.author.checks o.organization ++
      [(decide (o.origin = .absent), .invalid), (decide (o.permission = .absent), .invalid),
        (o.minute.isNone, .invalid)] ++ o.origin.checks ++
      [(decide (o.author ≠ s.owner) || decide (o.trip.driver ≠ s.owner), .forbidden), (!allows s o.kind, .transition),
        (decide (o.trip.state ≠ some .inProgress), .tripState)]
    | .follow => [(o.minute.isNone, .invalid), (!(o.trip.state.any fun t =>
        [MoneyTrip.State.inProgress, .paused, .completed, .cancelled].contains t), .tripState)]
    | _ => match o.cause.rule with
      | none => [(true, .invalid)]
      | some r => [(o.minute.isNone, .invalid), (decide (r.kind ≠ o.kind), .invalid)] ++
        (if r.actor = .driver then o.author.checks o.organization ++ [(decide (o.author ≠ s.owner), .forbidden)]
          else []) ++
        [(!allows s o.kind, .transition), (!(o.trip.state.any r.trip.contains), .tripState)]) ++
  [((entry s o).any fun e => decide (e.minute < s.lastMinute), .outOfOrder)]

def apply (s : Session) (o : Order) : Except Refusal Session := match refuse s o with
  | some r => .error r
  | none => .ok { s with history := (entry s o).toList ++ s.history }

/-- What is refused changes nothing. -/
def step (s : Session) (o : Order) : Session := match apply s o with | .ok n => n | .error _ => s
def run (s : Session) (orders : List Order) : Session := orders.foldl step s

/-- `Session.Collecting`: whether a position may be collected now, and how good it is. -/
def collecting (s : Session) (f : Facts) : Option Permission :=
  if f.state = some .inProgress ∧ f.driver = s.owner ∧ s.state = .recording then some s.precision else none

theorem apply_ok {s n : Session} {o : Order} (h : apply s o = .ok n) :
    refuse s o = none ∧ n = { s with history := (entry s o).toList ++ s.history } := by
  unfold apply at h
  split at h
  · simp at h
  · rename_i free; simp only [Except.ok.injEq] at h; exact ⟨free, h.symm⟩

/-! ### What the rules say -/

/-- A session opens only for a trip in progress, for the member who runs it, from the screen of the trip, while the
organization records and only when the trip never had one. Nothing is collected by opening it. -/
@[rule "B-BR-EMP-421"]
theorem a_session_opens_for_the_driver_of_a_running_trip (o : Opening) (s : Session) (h : o.open_ = .ok s) :
    o.trip.state = some .inProgress ∧ o.author = o.trip.driver ∧ o.origin = .screen ∧ o.policy ≠ .off ∧
      o.existing = none ∧ s.trip = o.trip.ref ∧ s.trip.organization = o.organization ∧ s.owner = o.author ∧
      s.owner.organization = o.organization ∧ s.state = .notStarted ∧ ∀ f, collecting s f = none := by
  unfold Opening.open_ at h
  split at h
  · simp at h
  rename_i free
  simp only [Except.ok.injEq] at h; subst h
  have alone : o.existing = none := by
    cases e : o.existing with
    | none => rfl
    | some x =>
      have := (first_none _).mp free (o.existing.isSome, .sessionExists) (by simp)
      simp [e] at this
  simp only [Opening.refuse, alone, first_none] at free
  simp only [Facts.checks, Ref.checks, Origin.checks, List.append_nil, List.cons_append, List.nil_append,
    List.mem_cons, List.not_mem_nil, or_false, forall_eq_or_imp, forall_eq, decide_eq_false_iff_not,
    Decidable.not_not, ne_eq] at free
  obtain ⟨_, _, _, a, _, _, _, _, b, _, _, _, _, c, d, e, f, _⟩ := free
  refine ⟨f, d, c, e, alone, rfl, a, rfl, b, rfl, fun x => ?_⟩
  simp [collecting, Session.state]

/-- The trip that has a session, in whatever state, never gets a second one. -/
@[rule "B-BR-EMP-421" "B-BR-EMP-424"]
theorem a_trip_has_one_session (o : Opening) (x : Ref × Ref) (h : o.existing = some x) : ∀ s, o.open_ ≠ .ok s := by
  intro s ok
  have := (a_session_opens_for_the_driver_of_a_running_trip o s ok).2.2.2.2.1
  simp [h] at this

theorem state_after {s n : Session} {o : Order} (h : apply s o = .ok n) :
    n.state = ((entry s o).map (·.state)).getD s.state := by
  rw [(apply_ok h).2]
  cases e : entry s o <;> simp [Session.state]

/-- Recording begins only by the action of the owner on the screen of a trip that runs, with a permission that was
given and a notification that is seen. No cause, no other origin and no other member begins it. -/
@[rule "B-BR-EMP-422" "B-BR-EMP-423"]
theorem only_the_driver_begins_a_recording (s n : Session) (o : Order) (h : apply s o = .ok n)
    (now : n.state = .recording) (before : s.state ≠ .recording) :
    (o.kind = .start ∨ o.kind = .resume) ∧ o.origin = .screen ∧ o.author = s.owner ∧ o.trip.driver = s.owner ∧
      o.trip.state = some .inProgress ∧ o.trip.ref = s.trip ∧ o.visible = true ∧
      (o.permission = .precise ∨ o.permission = .approximate) := by
  have free := (apply_ok h).1
  rw [state_after h] at now
  unfold refuse at free
  cases k : o.kind with
  | start | resume =>
    simp only [k, first_none] at free
    simp only [Facts.checks, Ref.checks, Origin.checks, List.cons_append, List.nil_append,
      List.mem_cons, List.not_mem_nil, or_false, forall_eq_or_imp, forall_eq, decide_eq_false_iff_not,
      Decidable.not_not, ne_eq, Bool.or_eq_false_iff] at free
    obtain ⟨_, _, _, _, _, _, _, t, _, _, _, p, _, _, screen, ⟨mine, his⟩, _, runs, _⟩ := free
    simp only [entry, k] at now
    refine ⟨by simp, screen, mine, his, runs, t, ?_⟩
    by_cases denied : o.permission = .denied
    · simp [denied, before] at now
    · by_cases seen : o.visible = false
      · simp [denied, seen, before] at now
      · refine ⟨by simpa using seen, ?_⟩
        cases q : o.permission <;> simp_all
  | follow =>
    simp only [entry, k] at now
    repeat' split at now
    all_goals simp_all
  | suspend | interrupt | end_ =>
    exfalso
    simp only [k] at free
    cases r : o.cause.rule with
    | none => simp [entry, k, r, before] at now
    | some x =>
      have := (first_none _).mp free (decide (x.kind ≠ o.kind), .invalid) (by simp [r, k])
      simp only [ne_eq, decide_eq_false_iff_not, Decidable.not_not, k] at this
      simp only [entry, k, r] at now
      cases c : o.cause <;> simp [c, Cause.rule] at r <;> subst r <;> simp at now this
  | reduce =>
    exfalso
    simp only [k] at free
    cases r : o.cause.rule with
    | none =>
      have := (first_none _).mp free (true, .invalid) (by simp [r])
      simp at this
    | some x =>
      have := (first_none _).mp free (!allows s o.kind, .transition) (by simp [r, k])
      simp only [k, allows, Bool.not_eq_false', decide_eq_true_eq] at this
      apply before
      unfold Session.precision at this
      cases hist : s.history with
      | nil => simp [hist, precisionOf] at this
      | cons e rest =>
        simp only [hist, precisionOf] at this
        by_cases y : e.state = .recording
        · simp [Session.state, hist, y]
        · simp [y] at this

/-- When the driver tries without the permission, or with the notification hidden, the attempt is written down with its
reason and the session stays where it was: it is not lost and it does not record. -/
@[rule "B-BR-EMP-422"]
theorem a_refused_permission_is_written_down (s n : Session) (o : Order) (kind : o.kind = .start ∨ o.kind = .resume)
    (h : apply s o = .ok n) (blocked : o.permission = .denied ∨ o.visible = false) :
    n.state = s.state ∧ ∃ e, n.history = e :: s.history ∧ e.actor = .driver ∧
      e.cause = if o.permission = .denied then .permissionDenied else .notificationBlocked := by
  have new := (apply_ok h).2
  have state := state_after h
  rcases kind with k | k <;> (
    simp only [entry, k] at state new
    by_cases denied : o.permission = .denied
    · simp only [denied, ite_true] at state new
      exact ⟨state, _, by rw [new]; rfl, rfl, by simp [denied]⟩
    · have seen : o.visible = false := by simp_all
      simp only [denied, seen, ite_true, ite_false] at state new
      exact ⟨state, _, by rw [new]; rfl, rfl, by simp [denied]⟩)

/-- Every reason belongs to one command and to its own state of the trip; a reason that comes with another command is
refused. A stop by the driver is only of the owner. -/
@[rule "B-BR-EMP-423" "B-BR-EMP-424"]
theorem a_reason_belongs_to_its_command (s n : Session) (o : Order)
    (kind : o.kind ≠ .start ∧ o.kind ≠ .resume ∧ o.kind ≠ .follow) (h : apply s o = .ok n) :
    ∃ r, o.cause.rule = some r ∧ r.kind = o.kind ∧ n.state = r.to_ ∧ (∃ t ∈ r.trip, o.trip.state = some t) ∧
      (r.actor = .driver → o.author = s.owner) ∧ s.state ≠ .ended := by
  have free := (apply_ok h).1
  have state := state_after h
  unfold refuse at free
  cases r : o.cause.rule with
  | none =>
    have := (first_none _).mp free (true, .invalid) (by cases k : o.kind <;> simp_all)
    simp at this
  | some x =>
    have a := (first_none _).mp free (decide (x.kind ≠ o.kind), .invalid) (by cases k : o.kind <;> simp_all)
    have b := (first_none _).mp free (!allows s o.kind, .transition) (by cases k : o.kind <;> simp_all)
    have c := (first_none _).mp free (!(o.trip.state.any x.trip.contains), .tripState)
      (by cases k : o.kind <;> simp_all)
    simp only [ne_eq, decide_eq_false_iff_not, Decidable.not_not] at a
    simp only [Bool.not_eq_false', Option.any_eq_true, List.contains_iff_mem] at c
    obtain ⟨t, is, inside⟩ := c
    have to_ : n.state = x.to_ := by
      rw [state]; cases k : o.kind <;> simp_all [entry]
    refine ⟨x, rfl, a, to_, ⟨t, inside, is⟩, fun d => ?_, fun over => ?_⟩
    · have := (first_none _).mp free (decide (o.author ≠ s.owner), .forbidden) (by cases k : o.kind <;> simp_all)
      simpa using this
    · have none_ : s.precision = .absent := by
        unfold Session.precision
        cases hist : s.history with
        | nil => rfl
        | cons e rest => simp only [Session.state, hist] at over; simp only [precisionOf]; simp_all
      cases k : o.kind <;> simp_all [allows]

/-- Without a new start or resume of the driver the precision only gets worse. -/
@[rule "B-BR-EMP-423"]
theorem precision_never_rises_by_itself (s n : Session) (o : Order) (kind : o.kind ≠ .start ∧ o.kind ≠ .resume)
    (h : apply s o = .ok n) (good : n.precision = .precise) : s.precision = .precise := by
  have new := (apply_ok h).2
  cases e : entry s o with
  | none => rw [new, e] at good; exact good
  | some x =>
    rw [new, e] at good
    simp only [Session.precision, Option.toList, List.cons_append, List.nil_append, precisionOf] at good
    by_cases r : x.state = .recording
    · simp only [r, ne_eq, not_true_eq_false, ite_false] at good
      split at good
      · exfalso
        have : x.permission ≠ .precise := by
          cases k : o.kind with
          | start => exact absurd k kind.1
          | resume => exact absurd k kind.2
          | follow =>
            simp only [entry, k] at e
            repeat' split at e
            all_goals first
              | (simp at e; done)
              | (simp only [Option.some.injEq] at e; subst e; simp)
          | suspend | interrupt | end_ | reduce =>
            simp only [entry, k] at e
            cases c : o.cause.rule <;> simp [c] at e
            subst e; simp
        exact this good
      · exact good
    · simp [r] at good

/-! ### The end (B-BR-EMP-424) -/

theorem ended_step (s : Session) (o : Order) (over : s.state = .ended) : step s o = s := by
  unfold step
  split
  case h_2 => rfl
  rename_i n ok
  by_cases follow : o.kind = .follow
  · rw [(apply_ok ok).2]
    have : entry s o = none := by simp only [entry, follow, over]; repeat' split
                                  all_goals simp_all
    rw [this]; rfl
  · by_cases begins : o.kind = .start ∨ o.kind = .resume
    · exfalso
      have free := (apply_ok ok).1
      unfold refuse at free
      have := (first_none _).mp free (!allows s o.kind, .transition) (by rcases begins with k | k <;> simp [k])
      rcases begins with k | k <;> simp [k, allows, over] at this
    · simp only [not_or] at begins
      obtain ⟨_, _, _, _, _, _, open_⟩ := a_reason_belongs_to_its_command s n o ⟨begins.1, begins.2, follow⟩ ok
      exact absurd over open_

/-- A session that ended takes nothing more: no command, in whatever order, brings it back or adds to its history. -/
@[rule "B-BR-EMP-424"]
theorem an_ended_session_never_returns (s : Session) (orders : List Order) (over : s.state = .ended) :
    run s orders = s := by
  induction orders with
  | nil => rfl
  | cons o rest ih => show run (step s o) rest = s; rw [ended_step s o over]; exact ih

/-! ### The trip goes first (B-BR-EMP-425) -/

/-- To follow the trip never fails because of the state of the session, never begins a recording, and leaves nothing
open after the trip ended. -/
@[rule "B-BR-EMP-425"]
theorem following_the_trip_never_blocks_and_never_records (s : Session) (o : Order) (kind : o.kind = .follow) :
    refuse s o ≠ some .transition ∧
      ∀ n, apply s o = .ok n → (n.state = .recording → s.state = .recording) ∧
        (o.trip.state = some .completed ∨ o.trip.state = some .cancelled → n.state = .ended) ∧
        (o.trip.state = some .paused → n.state ≠ .recording) := by
  constructor
  · have never : ∀ l : List (Bool × Refusal), (∀ x ∈ l, x.2 ≠ .transition) → first l ≠ some .transition := by
      intro l
      induction l with
      | nil => simp [first]
      | cons a rest ih =>
        obtain ⟨wrong, r⟩ := a
        intro all
        cases wrong with
        | true => simpa [first] using all _ (List.mem_cons_self ..)
        | false => simpa [first] using ih fun x m => all x (List.mem_cons_of_mem _ m)
    apply never
    simp [kind, Facts.checks, Ref.checks]
  · intro n ok
    have state := state_after ok
    simp only [entry, kind] at state
    refine ⟨fun r => ?_, fun t => ?_, fun t r => ?_⟩
    · rw [r] at state; repeat' split at state
      all_goals simp at state
      all_goals exact state.symm
    · rcases t with t | t <;> (simp only [t] at state; split at state <;> simp_all)
    · simp only [t] at state; split at state <;> simp_all

/-- What `collecting` asks, for the theorem below and for the files that build on this one. -/
theorem nothing_is_collected_outside_a_running_trip (s : Session) (orders : List Order) (f : Facts) (p : Permission)
    (h : collecting (run s orders) f = some p) :
    f.state = some .inProgress ∧ f.driver = (run s orders).owner ∧ (run s orders).state = .recording ∧
      p = (run s orders).precision := by
  unfold collecting at h
  split at h
  · rename_i c; simp only [Option.some.injEq] at h; exact ⟨c.1, c.2.1, c.2.2, h.symm⟩
  · simp at h

/-! ### The history (B-BR-EMP-426) -/

/-- No instant of the history is before the one that came earlier. -/
def Ordered (history : List Entry) : Prop := history.Pairwise fun new old => old.minute ≤ new.minute

theorem step_grows (s : Session) (o : Order) (sound : Ordered s.history) :
    Ordered (step s o).history ∧ (∃ more, (step s o).history = more ++ s.history) ∧
      (step s o).ref = s.ref ∧ (step s o).trip = s.trip ∧ (step s o).owner = s.owner := by
  unfold step
  split
  case h_2 => exact ⟨sound, ⟨[], rfl⟩, rfl, rfl, rfl⟩
  rename_i n ok
  obtain ⟨free, new⟩ := apply_ok ok
  subst new
  refine ⟨?_, ⟨_, rfl⟩, rfl, rfl, rfl⟩
  cases e : entry s o with
  | none => exact sound
  | some x =>
    have late := (first_none _).mp free ((entry s o).any fun e => decide (e.minute < s.lastMinute), .outOfOrder)
      (by simp)
    simp only [e, Option.any_some, decide_eq_false_iff_not, Int.not_lt] at late
    show Ordered (x :: s.history)
    refine List.pairwise_cons.mpr ⟨fun old m => ?_, sound⟩
    cases hist : s.history with
    | nil => simp [hist] at m
    | cons y rest =>
      simp only [Session.lastMinute, hist, List.head?_cons, Option.map_some, Option.getD_some] at late
      rw [hist] at m sound
      cases List.mem_cons.mp m with
      | inl is => rw [is]; exact late
      | inr far => have := (List.pairwise_cons.mp sound).1 old far; omega

/-- The history only grows, in the order of the instants, and no earlier entry changes. The session stays of its
organization, of its trip and of its owner for its whole life. -/
@[rule "B-BR-EMP-426" "B-BR-EMP-421"]
theorem the_history_only_grows (s : Session) (orders : List Order) (sound : Ordered s.history) :
    Ordered (run s orders).history ∧ (∃ more, (run s orders).history = more ++ s.history) ∧
      (run s orders).ref = s.ref ∧ (run s orders).trip = s.trip ∧ (run s orders).owner = s.owner := by
  induction orders generalizing s with
  | nil => exact ⟨sound, ⟨[], rfl⟩, rfl, rfl, rfl⟩
  | cons o rest ih =>
    obtain ⟨a, ⟨x, b⟩, c, d, e⟩ := step_grows s o sound
    obtain ⟨a', ⟨y, b'⟩, c', d', e'⟩ := ih (step s o) a
    exact ⟨a', ⟨y ++ x, by show (run (step s o) rest).history = _; rw [b', b, List.append_assoc]⟩, c'.trans c,
      d'.trans d, e'.trans e⟩

/-- A time of recording, from its first instant to its end, which is not part of it. -/
structure Period where
  start : Int
  stop : Option Int
  precision : Permission
  deriving DecidableEq

def Period.holds (p : Period) (minute : Int) : Prop := p.start ≤ minute ∧ ∀ stop, p.stop = some stop → minute < stop

def recordingNow (history : List Entry) : Bool := history.head?.any fun e => decide (e.state = .recording)

/-- `Session.RecordingPeriods`, the newest one first. -/
def periods : List Entry → List Period
  | [] => []
  | e :: before =>
    let cut := decide (e.state ≠ .recording) || decide (e.cause = .precisionReduced)
    let old := if recordingNow before && cut then (match periods before with
      | p :: rest => { p with stop := some e.minute } :: rest
      | [] => []) else periods before
    if opens e before then ⟨e.minute, none, e.permission⟩ :: old else old

/-- The shape of the periods: only the newest is open, and exactly while the session records; the others ended before
the one that follows them began. -/
def Tidy (history : List Entry) (l : List Period) : Prop :=
  (∀ p ∈ l, ∀ stop, p.stop = some stop → p.start ≤ stop ∧ stop ≤ (history.head?.map (·.minute)).getD 0) ∧
  (∀ p ∈ l, p.start ≤ (history.head?.map (·.minute)).getD 0) ∧
  (l.Pairwise fun new old => ∃ stop, old.stop = some stop ∧ stop ≤ new.start) ∧
  (recordingNow history = true → ∃ p rest, l = p :: rest ∧ p.stop = none) ∧
  (recordingNow history = false → ∀ p ∈ l, p.stop ≠ none)

theorem periods_tidy (history : List Entry) (sound : Ordered history) : Tidy history (periods history) := by
  induction history with
  | nil => exact ⟨by simp [periods], by simp [periods], by simp [periods], by simp [recordingNow], by simp [periods]⟩
  | cons e before ih =>
    obtain ⟨le, sound'⟩ := List.pairwise_cons.mp sound
    obtain ⟨a, b, c, d, f⟩ := ih sound'
    have last : periods before ≠ [] → (before.head?.map (·.minute)).getD 0 ≤ e.minute := by
      intro some_
      cases before with
      | nil => simp [periods] at some_
      | cons x rest => simpa using le x (by simp)
    -- The periods before this entry, the newest one closed when this entry closes it.
    have old (l : List Period) (is : l = if recordingNow before && (decide (e.state ≠ .recording) ||
          decide (e.cause = .precisionReduced)) then (match periods before with
            | p :: rest => { p with stop := some e.minute } :: rest | [] => []) else periods before) :
        (∀ p ∈ l, ∀ stop, p.stop = some stop → p.start ≤ stop ∧ stop ≤ e.minute) ∧
        (∀ p ∈ l, p.start ≤ e.minute) ∧
        (l.Pairwise fun new old => ∃ stop, old.stop = some stop ∧ stop ≤ new.start) ∧
        (recordingNow before = true → e.state = .recording → e.cause ≠ .precisionReduced →
          ∃ p rest, l = p :: rest ∧ p.stop = none) ∧
        (recordingNow before = false ∨ e.state ≠ .recording ∨ e.cause = .precisionReduced →
          ∀ p ∈ l, p.stop ≠ none) := by
      have plain : (∀ p ∈ periods before, ∀ stop, p.stop = some stop → p.start ≤ stop ∧ stop ≤ e.minute) ∧
          (∀ p ∈ periods before, p.start ≤ e.minute) :=
        ⟨fun p m stop is => by
            have := a p m stop is; have := last (fun e => by simp [e] at m); omega,
          fun p m => by have := b p m; have := last (fun e => by simp [e] at m); omega⟩
      by_cases r : recordingNow before = true
      · obtain ⟨p, rest, shape, open_⟩ := d r
        rw [shape] at plain c
        by_cases cut : e.state ≠ .recording ∨ e.cause = .precisionReduced
        · have : l = { p with stop := some e.minute } :: rest := by
            rw [is, shape]; simp only [r, Bool.true_and]; rcases cut with x | x <;> simp [x]
          subst this
          obtain ⟨c1, c2⟩ := List.pairwise_cons.mp c
          refine ⟨?_, ?_, List.pairwise_cons.mpr ⟨fun q m => c1 q m, c2⟩, fun _ x y => ?_, fun _ => ?_⟩
          · intro q m stop is
            cases List.mem_cons.mp m with
            | inl x =>
              subst x; simp only [Option.some.injEq] at is; subst is
              exact ⟨plain.2 p (by simp), Int.le_refl _⟩
            | inr x => exact plain.1 q (List.mem_cons_of_mem _ x) stop is
          · intro q m
            cases List.mem_cons.mp m with
            | inl x => subst x; exact plain.2 p (by simp)
            | inr x => exact plain.2 q (List.mem_cons_of_mem _ x)
          · rcases cut with z | z
            · exact absurd x z
            · exact absurd z y
          · intro q m
            cases List.mem_cons.mp m with
            | inl x => subst x; simp
            | inr x => obtain ⟨stop, z, _⟩ := c1 q x; simp [z]
        · simp only [not_or, Decidable.not_not] at cut
          have : l = p :: rest := by rw [is, shape]; simp [cut.1, cut.2]
          subst this
          refine ⟨plain.1, plain.2, c, fun _ _ _ => ⟨p, rest, rfl, open_⟩, fun x => ?_⟩
          rcases x with x | x | x
          · simp [r] at x
          · exact absurd cut.1 x
          · exact absurd x cut.2
      · have no : recordingNow before = false := by simpa using r
        have : l = periods before := by rw [is]; simp [no]
        subst this
        exact ⟨plain.1, plain.2, c, fun x => absurd x r, fun _ => f no⟩
    obtain ⟨a', b', c', d', f'⟩ := old _ rfl
    simp only [periods]
    by_cases o : opens e before = true
    · have isRecording : e.state = .recording := by
        simp only [opens, Bool.and_eq_true, decide_eq_true_eq] at o; exact o.1
      have closes : recordingNow before = false ∨ e.state ≠ .recording ∨ e.cause = .precisionReduced := by
        simp only [opens, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, Bool.not_eq_true'] at o
        rcases o.2 with x | x
        · exact .inr (.inr x)
        · exact .inl x
      rw [ite_eq_left o]
      refine ⟨?_, ?_, List.pairwise_cons.mpr ⟨fun q m => ?_, c'⟩, fun _ => ⟨_, _, rfl, rfl⟩, fun x => ?_⟩
      · intro q m stop is
        cases List.mem_cons.mp m with
        | inl x => subst x; simp at is
        | inr x => simpa using a' q x stop is
      · intro q m
        cases List.mem_cons.mp m with
        | inl x => subst x; simp
        | inr x => simpa using b' q x
      · cases s : q.stop with
        | none => exact absurd s (f' closes q m)
        | some stop => exact ⟨stop, rfl, (a' q m stop s).2⟩
      · simp [recordingNow, isRecording] at x
    · rw [ite_eq_right o]
      refine ⟨by simpa using a', by simpa using b', c', fun x => ?_, fun x => ?_⟩
      · have isRecording : e.state = .recording := by simpa [recordingNow] using x
        simp only [opens, isRecording, decide_true, Bool.true_and, Bool.or_eq_true, decide_eq_true_eq,
          Bool.not_eq_true', not_or, Bool.not_eq_false] at o
        exact d' o.2 isRecording o.1
      · have stopped : e.state ≠ .recording := by simpa [recordingNow] using x
        exact f' (.inr (.inl stopped))

/-- The times of recording follow from the history. No minute is in two of them, and only the newest one can be open,
exactly while the session records. -/
@[rule "B-BR-EMP-426"]
theorem the_recorded_times_never_overlap (s : Session) (orders : List Order) (sound : Ordered s.history) :
    (periods (run s orders).history).Pairwise (fun new old => ∀ minute, ¬(new.holds minute ∧ old.holds minute)) ∧
      ((∃ p ∈ periods (run s orders).history, p.stop = none) ↔ (run s orders).state = .recording) := by
  obtain ⟨sorted, _⟩ := the_history_only_grows s orders sound
  generalize run s orders = n at sorted
  obtain ⟨_, _, apart, open_, closed⟩ := periods_tidy n.history sorted
  have same : recordingNow n.history = true ↔ n.state = .recording := by
    cases h : n.history <;> simp [recordingNow, Session.state, h]
  refine ⟨apart.imp ?_, ?_, fun r => ?_⟩
  · rintro new old ⟨stop, is, le⟩ minute ⟨⟨after, _⟩, ⟨_, until_⟩⟩
    have := until_ stop is; omega
  · rintro ⟨p, m, none_⟩
    cases r : recordingNow n.history with
    | true => exact same.mp r
    | false => exact absurd none_ (closed r p m)
  · obtain ⟨p, rest, e, none_⟩ := open_ (same.mpr r)
    exact ⟨p, by simp [e], none_⟩

/-- While the session records, the quality of a position is that of the one time that is open. -/
theorem periods_head (history : List Entry) (now : recordingNow history = true) :
    ∃ p rest, periods history = p :: rest ∧ p.stop = none ∧ p.precision = precisionOf history := by
  induction history with
  | nil => simp [recordingNow] at now
  | cons e before ih =>
    have records : e.state = .recording := by simpa [recordingNow] using now
    by_cases o : opens e before = true
    · exact ⟨_, _, by simp only [periods]; rw [ite_eq_left o], rfl, by simp [precisionOf, records, o]⟩
    · have goes : recordingNow before = true ∧ e.cause ≠ .precisionReduced := by
        simp only [opens, records, decide_true, Bool.true_and, Bool.or_eq_true, decide_eq_true_eq,
          Bool.not_eq_true', not_or, Bool.not_eq_false] at o
        exact ⟨o.2, o.1⟩
      obtain ⟨p, rest, a, b, c⟩ := ih goes.1
      refine ⟨p, rest, ?_, b, ?_⟩
      · simp only [periods]; rw [ite_eq_right o]; simp [records, goes.2, a]
      · rw [c]; simp [precisionOf, records, o]

/-- Whatever happened before, a position is collected only while the trip runs and its driver is the member who opened
the session, inside the one time of recording that is open, and with the quality of that time. So a trip that ended or
paused, or that has another driver, collects nothing, also when the session did not hear of it. -/
@[rule "B-BR-EMP-425"]
theorem what_is_collected_belongs_to_the_open_time (s : Session) (orders : List Order) (sound : Ordered s.history)
    (f : Facts) (p : Permission) (h : collecting (run s orders) f = some p) :
    f.state = some .inProgress ∧ f.driver = s.owner ∧
      ∃ time before, periods (run s orders).history = time :: before ∧ time.stop = none ∧ time.precision = p ∧
        ∀ old ∈ before, old.stop ≠ none := by
  obtain ⟨sorted, _, _, _, owner⟩ := the_history_only_grows s orders sound
  obtain ⟨runs, driver, records, quality⟩ := nothing_is_collected_outside_a_running_trip s orders f p h
  have now : recordingNow (run s orders).history = true := by
    cases l : (run s orders).history <;> simp [recordingNow, Session.state, l] at records ⊢; exact records
  obtain ⟨time, before, shape, open_, same⟩ := periods_head _ now
  refine ⟨runs, driver.trans owner, time, before, shape, open_, same.trans quality.symm, fun old m => ?_⟩
  have apart := (periods_tidy _ sorted).2.2.1
  rw [shape] at apart
  obtain ⟨stop, is, _⟩ := (List.pairwise_cons.mp apart).1 old m
  simp [is]

/-! ### Cases for the code -/

def Ref.json (r : Ref) : Json := Json.mkObj [("organization", r.organization), ("id", r.id)]

def stateCode : Option MoneyTrip.State → String | some s => s.code | none => "LOST"

def Facts.json (f : Facts) : Json :=
  Json.mkObj [("ref", f.ref.json), ("driver", f.driver.json), ("state", stateCode f.state)]

def optional (value : Option Int) : Json := match value with | some n => toJson n | none => Json.null

def Entry.json (e : Entry) : Json := Json.mkObj [("state", e.state.code), ("cause", e.cause.code),
  ("actor", e.actor.code), ("permission", e.permission.code), ("minute", toJson e.minute)]

def running : Facts := ⟨⟨1, 1⟩, ⟨1, 1⟩, some .inProgress⟩

def Opening.json (o : Opening) : Json := Json.mkObj [("organization", o.organization), ("session", o.session.json),
  ("trip", o.trip.json), ("author", o.author.json), ("origin", o.origin.code), ("policy", o.policy.code),
  ("minute", optional o.minute), ("existing", match o.existing with | none => Json.null | some (_, t) => t.json)]

def tripStates : List (Option MoneyTrip.State) :=
  [some .planned, some .assigned, some .accepted, some .inProgress, some .paused, some .completed, some .cancelled,
    none]

def origins : List Origin :=
  [.screen, .notification, .personal, .boot, .worker, .push, .geofence, .server, .absent]

def openCases : Array Json := Id.run do
  let good : Opening := { trip := running, author := ⟨1, 1⟩ }
  let old : Ref × Ref := (⟨1, 8⟩, ⟨1, 1⟩)
  let mut all : List Opening := []
  for policy in ([.off, .optional, .expected, .absent] : List Policy) do
    all := all ++ [{ good with policy }, { good with policy, existing := some old },
      { good with policy, trip := { running with state := some .paused } }, { good with policy, author := ⟨1, 2⟩ }]
  for origin in origins do
    all := all ++ [{ good with origin }, { good with origin, author := ⟨1, 2⟩ }, { good with origin, policy := .off }]
  for state in tripStates do
    all := all ++ [{ good with trip := { running with state } },
      { good with trip := { running with state }, existing := some old }]
  all := all ++ [{ good with minute := none }, { good with minute := some 7 }, { good with author := ⟨2, 1⟩ },
    { good with author := ⟨1, 0⟩ }, { good with organization := 2 }, { good with session := ⟨2, 9⟩ },
    { good with session := ⟨1, 0⟩ }, { good with trip := { running with ref := ⟨2, 1⟩ } },
    { good with trip := { running with ref := ⟨1, 0⟩ } }, { good with trip := { running with driver := ⟨2, 1⟩ } },
    { good with trip := { running with driver := ⟨1, 0⟩ } }, { good with trip := { running with driver := ⟨1, 2⟩ } },
    { good with existing := some (⟨1, 8⟩, ⟨1, 2⟩) },
    { good with existing := some (⟨1, 8⟩, ⟨2, 1⟩), origin := .personal }]
  let mut out : Array Json := #[]
  for given in all do
    -- The code reads the organization of an existing session from its trip.
    let o : Opening := { given with existing := given.existing.map fun x => (⟨x.2.organization, 8⟩, x.2) }
    out := out.push (vector o.json (match o.open_ with
      | .error r => Json.mkObj [("refusal", r.code), ("history", Json.arr #[])]
      | .ok s => Json.mkObj [("refusal", ""), ("history", Json.arr (s.history.reverse.map Entry.json).toArray)]))
  return out

def Order.json (o : Order) : Json := Json.mkObj [("kind", o.kind.code), ("organization", o.organization),
  ("trip", o.trip.json), ("author", o.author.json), ("origin", o.origin.code), ("permission", o.permission.code),
  ("visible", o.visible), ("cause", o.cause.code), ("minute", optional o.minute)]

def answers (s : Session) : List Order → List String
  | [] => []
  | o :: rest => (match apply s o with | .ok _ => "" | .error r => r.code) :: answers (step s o) rest

def Period.json (p : Period) : Json := Json.mkObj [("start", toJson p.start), ("stop", optional p.stop),
  ("precision", p.precision.code)]

/-- The facts of the trip at which each case asks whether a position is collected. -/
def asked : List Facts := [running, { running with driver := ⟨1, 2⟩ }, { running with state := some .paused },
  { running with state := some .completed }]

def traceCase (orders : List Order) : Json :=
  let s : Session := ⟨⟨1, 9⟩, ⟨1, 1⟩, ⟨1, 1⟩, [⟨.notStarted, .notStarted, .driver, .absent, 0⟩]⟩
  let n := run s orders
  vector (Json.arr (orders.map (·.json)).toArray)
    (Json.mkObj [("answers", toJson (answers s orders)), ("state", n.state.code), ("precision", n.precision.code),
      ("history", Json.arr (n.history.reverse.map (·.json)).toArray),
      ("periods", Json.arr ((periods n.history).reverse.map (·.json)).toArray),
      ("collecting", toJson (asked.map fun f => match collecting n f with | some p => p.code | none => "NO"))])

def causes : List Cause :=
  [.notStarted, .permissionDenied, .notificationBlocked, .tripPaused, .longStationary, .permissionRevoked,
    .processStopped, .deviceRestarted, .stoppedByDriver, .ownerChanged, .precisionReduced, .tripCompleted,
    .tripCancelled, .membershipEnded, .deviceRevoked, .absent]

def traceCases : Array Json := Id.run do
  let begin (kind : Kind) (permission : Permission) (minute : Int) : Order :=
    { kind, permission, minute := some minute, trip := running }
  let event (kind : Kind) (cause : Cause) (state : MoneyTrip.State) (minute : Int) : Order :=
    { kind, cause, minute := some minute, trip := { running with state := some state } }
  let recording := [begin .start .precise 10]
  let suspended := recording ++ [event .suspend .longStationary .inProgress 20]
  let prefixes : List (List Order) := [[], [begin .start .denied 10], recording, [begin .start .approximate 10],
    recording ++ [event .reduce .precisionReduced .inProgress 20], suspended,
    recording ++ [event .interrupt .processStopped .inProgress 20],
    suspended ++ [begin .resume .approximate 25], recording ++ [event .end_ .membershipEnded .inProgress 20]]
  -- What each state answers to each command.
  let each : List Order := [begin .start .precise 30, begin .start .denied 30, begin .resume .precise 30,
    begin .resume .approximate 30, begin .resume .denied 30, { begin .resume .precise 30 with visible := false },
    { begin .start .approximate 30 with visible := false }, event .suspend .tripPaused .paused 30,
    event .interrupt .stoppedByDriver .inProgress 30, event .reduce .precisionReduced .inProgress 30,
    event .end_ .tripCompleted .completed 30, event .end_ .tripCancelled .cancelled 30,
    event .end_ .deviceRevoked .paused 30, event .follow .absent .inProgress 30, event .follow .absent .paused 30,
    event .follow .absent .completed 30, event .follow .absent .cancelled 30]
  let mut all : List (List Order) := prefixes.flatMap fun p => each.map fun o => p ++ [o]
  -- Every reason with every command.
  for cause in causes do
    for kind in ([.suspend, .interrupt, .reduce, .end_] : List Kind) do
      let state : MoneyTrip.State := match cause.rule with | some r => r.trip.headD .inProgress | none => .inProgress
      all := all ++ [recording ++ [event kind cause state 30]]
  -- Every reason, and every other command, at every state of the trip.
  for state in tripStates do
    let trip := { running with state }
    for (kind, cause) in ([(.suspend, .tripPaused), (.suspend, .longStationary), (.interrupt, .ownerChanged),
        (.reduce, .precisionReduced), (.end_, .tripCompleted), (.end_, .tripCancelled), (.end_, .membershipEnded),
        (.follow, .absent)] : List (Kind × Cause)) do
      all := all ++ [recording ++ [{ kind, cause, trip, minute := some 30 }]]
    all := all ++ [[{ begin .start .precise 30 with trip }], suspended ++ [{ begin .resume .precise 30 with trip }]]
  for origin in origins do
    all := all ++ [[{ begin .start .precise 30 with origin }], suspended ++ [{ begin .resume .precise 30 with origin }]]
  -- Wrong people, wrong trips, wrong instants, one by one.
  let stop := event .interrupt .stoppedByDriver .inProgress 30
  for o in [begin .resume .precise 30, stop, event .follow .absent .paused 30] do
    let start := if o.kind = .resume then suspended else recording
    let last : Int := if o.kind = .resume then 20 else 10
    let wrong : List Order := [{ o with author := ⟨1, 2⟩ }, { o with author := ⟨2, 1⟩ }, { o with author := ⟨1, 0⟩ },
      { o with organization := 2 }, { o with trip := { o.trip with ref := ⟨1, 2⟩ } },
      { o with trip := { o.trip with ref := ⟨2, 1⟩ } }, { o with trip := { o.trip with ref := ⟨1, 0⟩ } },
      { o with trip := { o.trip with driver := ⟨1, 2⟩ } }, { o with trip := { o.trip with driver := ⟨2, 1⟩ } },
      { o with trip := { o.trip with driver := ⟨1, 0⟩ } }, { o with minute := none },
      { o with minute := some (last - 1) }, { o with minute := some last }, { o with permission := .absent }]
    all := all ++ wrong.map fun w => start ++ [w]
  -- One whole trip, with everything that may happen on the way.
  all := all ++ [[begin .start .denied 5, begin .start .precise 6, event .follow .absent .paused 60,
    begin .resume .precise 90, event .reduce .precisionReduced .inProgress 100, event .interrupt .deviceRestarted
    .inProgress 120, begin .resume .precise 121, event .follow .absent .completed 240, begin .resume .precise 250,
    event .end_ .tripCompleted .completed 260]]
  return (all.map traceCase).toArray

def vectors : List Vectors :=
  [⟨"emp4/session-open", ["B-BR-EMP-421", "B-BR-EMP-424"], openCases⟩,
   ⟨"emp4/session-trace", ["B-BR-EMP-422", "B-BR-EMP-423", "B-BR-EMP-424", "B-BR-EMP-425", "B-BR-EMP-426"], traceCases⟩]

end Abastevo.Emp4Session

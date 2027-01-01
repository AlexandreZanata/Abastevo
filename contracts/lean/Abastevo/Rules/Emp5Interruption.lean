import Abastevo.Rules.Emp4Session

/-! When a phone records and what it says when it stops (`docs/enterprise/contract.md`, B-BR-EMP-500, 544 and 547).
The session, its commands and its history are the ones of `Emp4Session`, which the server follows; the cases here run on
the session of the phone. -/

namespace Abastevo.Emp5Interruption

open Lean (Json toJson)
open Emp4Session (Session Opening Order Entry State Cause Origin Policy Permission Facts Ref step run apply)

/-! ### Nothing records by itself (B-BR-EMP-500 and 547) -/

/-- The tap of the owner on the screen of the running trip, with a permission and a notification that is seen. -/
def Tap (s : Session) (o : Order) : Prop :=
  (o.kind = .start ∨ o.kind = .resume) ∧ o.origin = .screen ∧ o.author = s.owner ∧ o.trip.driver = s.owner ∧
    o.trip.state = some .inProgress ∧ o.trip.ref = s.trip ∧ o.visible = true ∧
    (o.permission = .precise ∨ o.permission = .approximate)

theorem same_owner (s : Session) (o : Order) : (step s o).owner = s.owner ∧ (step s o).trip = s.trip := by
  unfold step
  cases h : apply s o with
  | error _ => exact ⟨rfl, rfl⟩
  | ok n => rw [(Emp4Session.apply_ok h).2]; exact ⟨rfl, rfl⟩

/-- Whatever happens to a session that does not record — a boot, a notification, a server, a worker, a pause, another
member — it records again only after a tap of its owner on the screen. -/
@[rule "B-BR-EMP-547"]
theorem only_a_tap_brings_the_recording_back (s : Session) (orders : List Order) (still : s.state ≠ .recording)
    (now : (run s orders).state = .recording) : ∃ o ∈ orders, Tap s o := by
  induction orders generalizing s with
  | nil => exact absurd now still
  | cons o rest ih =>
    by_cases began : (step s o).state = .recording
    · refine ⟨o, by simp, ?_⟩
      unfold step at began
      cases h : apply s o with
      | error _ => simp only [h] at began; exact absurd began still
      | ok n => simp only [h] at began; exact Emp4Session.only_the_driver_begins_a_recording s n o h began still
    · obtain ⟨x, m, t⟩ := ih (step s o) began now
      obtain ⟨a, b⟩ := same_owner s o
      exact ⟨x, by simp [m], by simpa [Tap, a, b] using t⟩

/-- A phone that collects positions does it for a trip of the member and of the company, opened from its screen while
the company records; a policy that is off or was never read, a personal trip or a foreign one collect nothing. -/
@[rule "B-BR-EMP-500"]
theorem a_position_needs_a_policy_a_trip_and_a_tap (o : Opening) (s : Session) (orders : List Order) (f : Facts)
    (p : Permission) (opened : o.open_ = .ok s) (collects : Emp4Session.collecting (run s orders) f = some p) :
    (o.policy = .optional ∨ o.policy = .expected) ∧ o.origin = .screen ∧ o.trip.ref.organization = o.organization ∧
      o.author = o.trip.driver ∧ o.author.organization = o.organization ∧ f.state = some .inProgress ∧
      f.driver = o.author ∧ ∃ t ∈ orders, Tap s t := by
  obtain ⟨_, mine, screen, on, _, isTrip, org, isOwner, ownerOrg, begins, _⟩ :=
    Emp4Session.a_session_opens_for_the_driver_of_a_running_trip o s opened
  obtain ⟨runs, driver, records, _⟩ := Emp4Session.nothing_is_collected_outside_a_running_trip s orders f p collects
  have owner : ∀ (orders : List Order) (s : Session), (run s orders).owner = s.owner := by
    intro orders
    induction orders with
    | nil => intro s; rfl
    | cons o rest ih => intro s; exact (ih (step s o)).trans (same_owner s o).1
  have read : o.policy ≠ .absent := by
    intro absent_
    have : o.refuse = none := by
      cases r : o.refuse with
      | none => rfl
      | some x => simp [Opening.open_, r] at opened
    have := (Emp4Session.first_none _).mp this (decide (o.policy = .absent), .invalid) (by simp)
    simp [absent_] at this
  refine ⟨?_, screen, by rw [← isTrip]; exact org, mine, by rw [← isOwner]; exact ownerOrg, runs,
    by rw [driver, owner, isOwner], only_a_tap_brings_the_recording_back s orders (by simp [begins]) records⟩
  cases q : o.policy <;> simp_all

/-! ### The interruptions that a screen lists (B-BR-EMP-544) -/

/-- One entry of the stored history, oldest first. -/
structure Row where
  state : State
  cause : Cause
  minute : Int
  deriving DecidableEq

structure Interval where
  state : State
  cause : Cause
  start : Int
  stop : Option Int
  deriving DecidableEq

structure Reading where
  /-- The intervals that ended, newest first. -/
  over : List Interval := []
  current : Option Row := none
  recording : Bool := false

def stopped (s : State) : Bool := decide (s = .suspended) || decide (s = .interrupted)

def read (r : Reading) (row : Row) : Reading :=
  let recording := decide (row.state = .recording)
  match r.current with
  | some c => if row.state = .recording ∨ row.state = .ended then
      ⟨⟨c.state, c.cause, c.minute, some row.minute⟩ :: r.over, none, recording⟩ else { r with recording }
  | none => if r.recording && stopped row.state then { r with current := some row, recording } else { r with recording }

def Reading.intervals (r : Reading) : List Interval :=
  r.over.reverse ++ (r.current.map fun c => ⟨c.state, c.cause, c.minute, none⟩).toList

/-- `TrackingInterruptions.of`. -/
def interruptions (rows : List Row) : List Interval := (rows.foldl read {}).intervals

/-- A stop is only written while the session records or is already stopped, and a session that began is never again one
that did not: the session of the phone writes no other history. -/
def Follows (before : Option State) (row : Row) : Prop :=
  (stopped row.state = true → ∃ b, before = some b ∧ (b = .recording ∨ stopped b = true)) ∧
    (row.state = .notStarted → before = none ∨ before = some .notStarted)

def Sound : Option State → List Row → Prop
  | _, [] => True
  | before, row :: rest => Follows before row ∧ Sound (some row.state) rest

structure Tidy (before : Option State) (r : Reading) : Prop where
  over : ∀ i ∈ r.over, i.stop ≠ none
  recording : r.recording = true ↔ before = some .recording
  current : r.current ≠ none ↔ ∃ b, before = some b ∧ stopped b = true

theorem tidy_read (before : Option State) (r : Reading) (row : Row) (t : Tidy before r) (f : Follows before row) :
    Tidy (some row.state) (read r row) := by
  obtain ⟨a, b, c⟩ := t
  cases cur : r.current with
  | some x =>
    obtain ⟨old, is, st⟩ := c.mp (by simp [cur])
    by_cases ends : row.state = .recording ∨ row.state = .ended
    · refine ⟨fun i m => ?_, by simp [read, cur, ends], ?_⟩
      · simp only [read, cur, ends, ite_true] at m
        rcases List.mem_cons.mp m with rfl | m
        · simp
        · exact a i m
      · rcases ends with e | e <;> simp [read, cur, e, stopped]
    · have : stopped row.state = true := by
        cases q : row.state with
        | notStarted => rcases f.2 q with n | n <;> simp [n] at is; subst is; simp [stopped] at st
        | recording => simp [q] at ends
        | ended => simp [q] at ends
        | suspended | interrupted => rfl
      exact ⟨by simpa [read, cur, ends] using a, by simp [read, cur, ends], by simp [read, cur, ends, this]⟩
  | none =>
    have free : ¬∃ b, before = some b ∧ stopped b = true := fun h => c.mpr h cur
    by_cases stop : stopped row.state = true
    · obtain ⟨old, is, st⟩ := f.1 stop
      have rec_ : r.recording = true := b.mpr (by
        rcases st with e | e
        · rw [is, e]
        · exact absurd ⟨old, is, e⟩ free)
      exact ⟨by simpa [read, cur, rec_, stop] using a, by simp [read, cur, rec_, stop], by simp [read, cur, rec_, stop]⟩
    · exact ⟨by simpa [read, cur, stop] using a, by simp [read, cur, stop], by simp [read, cur, stop]⟩

theorem tidy_all (rows : List Row) (last : Row) (before : Option State) (r : Reading) (t : Tidy before r)
    (s : Sound before (rows ++ [last])) : Tidy (some last.state) ((rows ++ [last]).foldl read r) := by
  induction rows generalizing before r with
  | nil => exact tidy_read before r last t s.1
  | cons row rest ih => exact ih (some row.state) (read r row) (tidy_read before r row t s.1) s.2

/-- What was once shown stays: more history can only give an interruption its end. -/
@[rule "B-BR-EMP-544"]
theorem an_interruption_never_disappears (rows more : List Row) (i : Interval) (h : i ∈ interruptions rows) :
    ∃ j ∈ interruptions (rows ++ more), j.state = i.state ∧ j.cause = i.cause ∧ j.start = i.start ∧
      (i.stop ≠ none → j = i) := by
  have keep : ∀ (more : List Row) (r : Reading), (∀ i ∈ r.over, i ∈ (more.foldl read r).over) ∧
      ∀ c, r.current = some c → ∃ j ∈ (more.foldl read r).intervals, j.state = c.state ∧ j.cause = c.cause ∧
        j.start = c.minute := by
    intro more
    induction more with
    | nil => intro r; exact ⟨fun i m => m, fun c is => ⟨⟨c.state, c.cause, c.minute, none⟩,
        by simp [Reading.intervals, is], rfl, rfl,
        rfl⟩⟩
    | cons row rest ih =>
      intro r
      obtain ⟨a, b⟩ := ih (read r row)
      constructor
      · intro i m
        refine a i ?_
        unfold read
        repeat' split
        all_goals simp [m]
      · intro c is
        by_cases ends : row.state = .recording ∨ row.state = .ended
        · have : (⟨c.state, c.cause, c.minute, some row.minute⟩ : Interval) ∈ (read r row).over := by
            simp [read, is, ends]
          exact ⟨_, by simp only [List.foldl_cons, Reading.intervals, List.mem_append, List.mem_reverse]
                       exact .inl (a _ this), rfl, rfl, rfl⟩
        · exact b c (by simp [read, is, ends])
  unfold interruptions at h ⊢
  rw [List.foldl_append]
  obtain ⟨a, b⟩ := keep more (rows.foldl read {})
  rcases List.mem_append.mp h with m | m
  · exact ⟨i, List.mem_append.mpr (.inl (List.mem_reverse.mpr (a i (List.mem_reverse.mp m)))), rfl, rfl, rfl,
      fun _ => rfl⟩
  · cases c : (rows.foldl read {}).current with
    | none => simp [c] at m
    | some row =>
      simp only [c, Option.map_some, Option.toList, List.mem_singleton] at m
      subst m
      obtain ⟨j, m, x, y, z⟩ := b row c
      exact ⟨j, m, x, y, z, by simp⟩

/-- At every moment of a session that stopped, the screen shows an interruption without an end; while it records, or
after it ended, none is open. So a session that does not collect is never shown as recording. -/
@[rule "B-BR-EMP-544"]
theorem a_stopped_session_shows_an_open_interruption (rows : List Row) (last : Row)
    (sound : Sound none (rows ++ [last])) :
    (stopped last.state = true → ∃ i ∈ interruptions (rows ++ [last]), i.stop = none) ∧
      (last.state = .recording ∨ last.state = .ended → ∀ i ∈ interruptions (rows ++ [last]), i.stop ≠ none) := by
  obtain ⟨over, _, current⟩ := tidy_all rows last none {} ⟨by simp, by simp, by simp⟩ sound
  unfold interruptions Reading.intervals
  constructor
  · intro stop
    cases c : ((rows ++ [last]).foldl read {}).current with
    | none => exact absurd c (current.mpr ⟨_, rfl, stop⟩)
    | some x => exact ⟨⟨x.state, x.cause, x.minute, none⟩, List.mem_append.mpr (.inr (by simp)), rfl⟩
  · intro free i m
    have none_ : ((rows ++ [last]).foldl read {}).current = none := by
      cases c : ((rows ++ [last]).foldl read {}).current with
      | none => rfl
      | some x =>
        obtain ⟨b, is, st⟩ := current.mp (by rw [c]; exact Option.some_ne_none x)
        simp only [Option.some.injEq] at is; subst is
        rcases free with e | e <;> simp [e, stopped] at st
    simp only [none_, Option.map_none, Option.toList, List.append_nil, List.mem_reverse] at m
    exact over i m

/-! ### Why it stopped -/

/-- `TrackingInterruptions.observedCause`. A boot is a number; `none` is what the phone could not read. -/
def observed (boots : List Nat) (boot : Nat) (permission : Option Permission) (visible : Option Bool) : Cause :=
  if boots.any (· != boot) then .deviceRestarted else if permission = some .denied then .permissionRevoked
  else if visible = some false then .notificationBlocked else .processStopped

/-- "It stopped without your command" is only said when nothing else explains it, and a restart is told whatever the
permission and the notification are now. -/
@[rule "B-BR-EMP-544"]
theorem the_plain_stop_is_the_last_explanation (boots : List Nat) (boot : Nat) (permission : Option Permission)
    (visible : Option Bool) :
    (observed boots boot permission visible = .processStopped ↔
      (∀ b ∈ boots, b = boot) ∧ permission ≠ some .denied ∧ visible ≠ some false) ∧
      (observed boots boot permission visible = .deviceRestarted ↔ ∃ b ∈ boots, b ≠ boot) := by
  unfold observed
  by_cases r : boots.any (· != boot) = true
  · have other : ∃ b ∈ boots, b ≠ boot := by simpa using r
    refine ⟨?_, by simp only [r, ite_true, true_iff]; exact other⟩
    simp only [r, ite_true, reduceCtorEq, false_iff]
    rintro ⟨all, _⟩; obtain ⟨b, m, no⟩ := other; exact no (all b m)
  · have same : ∀ b ∈ boots, b = boot := by simpa using r
    refine ⟨?_, ?_⟩
    · by_cases p : permission = some .denied <;> by_cases v : visible = some false <;> simp [r, p, v]
      exact same
    · have : ¬∃ b ∈ boots, b ≠ boot := fun ⟨b, m, no⟩ => no (same b m)
      by_cases p : permission = some .denied <;> by_cases v : visible = some false <;> simp [r, p, v] <;> exact same

/-! ### Cases for the code of the phone -/

def refusals (s : Session) : List Order → List String
  | [] => []
  | o :: rest => (match apply s o with | .ok _ => "" | .error r => r.code) :: refusals (step s o) rest

def Order.json (o : Order) : Json := Json.mkObj [("kind", o.kind.code), ("origin", o.origin.code),
  ("author", o.author.id), ("driver", o.trip.driver.id), ("trip", o.trip.ref.id), ("organization", o.organization),
  ("state", (o.trip.state.map (·.code)).getD ""), ("permission", o.permission.code), ("visible", o.visible),
  ("cause", o.cause.code), ("minute", toJson (o.minute.getD 0))]

def Permission.answer : Option Permission → String | none => "NO" | some p => p.code

def sessionCases : Array Json := Id.run do
  let member (n : Nat) : Ref := ⟨1, n⟩
  let trip : Facts := ⟨⟨1, 1⟩, member 1, some .inProgress⟩
  let start : Order := { kind := .start, trip, minute := some 1 }
  let resume : Order := { start with kind := .resume, minute := some 9 }
  let event (kind : Emp4Session.Kind) (cause : Cause) (minute : Int) : Order :=
      { start with kind, cause, minute := some minute }
  let mut all : List (Opening × List Order) := []
  for policy in [Policy.off, .optional, .expected, .absent] do
    for origin in [Origin.screen, .notification, .personal, .boot, .worker, .push, .geofence, .server, .absent] do
      all := all ++ [({ trip, author := member 1, policy, origin }, [start])]
  let opening : Opening := { trip, author := member 1 }
  for state in [none, some MoneyTrip.State.planned, some .paused, some .completed, some .cancelled] do
    all := all ++ [({ opening with trip := { trip with state } }, [start]),
        (opening, [{ start with trip := { trip with state } }])]
  for origin in [Origin.notification, .personal, .boot, .worker, .push, .geofence, .server, .absent] do
    all := all ++ [(opening, [{ start with origin }]),
      (opening, [start, event .interrupt .deviceRestarted 5, { resume with origin }, resume])]
  all := all ++ [({ opening with author := member 2 }, [start]),
      ({ opening with trip := { trip with driver := member 2 } }, [start]),
    ({ opening with organization := 2 }, [start]), (opening, [{ start with author := member 2 }]),
    (opening, [{ start with trip := { trip with driver := member 2 } }]), (opening, [{ start with organization := 2 }]),
    (opening, [{ start with trip := { trip with ref := ⟨1, 2⟩ } }]), (opening, [resume]), (opening, [start, start])]
  for permission in [Permission.precise, .approximate, .denied, .absent] do
    for visible in [true, false] do
      all := all ++ [(opening, [{ start with permission, visible }]),
        (opening, [start, event .interrupt .processStopped 5, { resume with permission, visible }])]
  for (kind, cause) in ([(.suspend, .longStationary), (.interrupt, .permissionRevoked),
      (.interrupt, .notificationBlocked),
      (.interrupt, .processStopped), (.interrupt, .deviceRestarted), (.interrupt, .stoppedByDriver), (.interrupt,
          .ownerChanged),
      (.reduce, .precisionReduced), (.end_, .membershipEnded), (.end_,
          .deviceRevoked)] : List (Emp4Session.Kind × Cause)) do
    all := all ++ [(opening, [event kind cause 5]), (opening, [start, event kind cause 5]),
      (opening, [start, event kind cause 5, event .interrupt .processStopped 6]), (opening,
          [start, event kind cause 5, resume])]
  for state in [MoneyTrip.State.paused, .completed, .cancelled, .inProgress] do
    let follow : Order := { start with kind := .follow, trip := { trip with state := some state }, minute := some 5 }
    all := all ++ [(opening, [follow]), (opening, [start, follow]), (opening, [start, follow, resume])]
  let mut out := #[]
  for (o, orders) in all do
    let input := Json.mkObj [("policy", o.policy.code), ("origin", o.origin.code), ("author", o.author.id),
      ("driver", o.trip.driver.id), ("organization", o.organization), ("state", (o.trip.state.map (·.code)).getD ""),
      ("orders", Json.arr (orders.map Order.json).toArray)]
    match o.open_ with
    | .error r => out := out.push (vector input (Json.mkObj [("opening", r.code), ("answers", Json.arr #[]),
        ("state", ""),
        ("collecting", "NO")]))
    | .ok s =>
      let last := run s orders
      out := out.push (vector input (Json.mkObj [("opening", ""), ("answers", toJson (refusals s orders)),
        ("state", last.state.code), ("collecting", Permission.answer (Emp4Session.collecting last trip))]))
  return out

def Interval.json (i : Interval) : Json := Json.mkObj [("state", i.state.code), ("cause", i.cause.code),
  ("start", toJson i.start), ("stop", match i.stop with | none => .null | some m => toJson m)]

def interruptionCases : Array Json := Id.run do
  let r (s : State) (c : Cause) (m : Int) : Row := ⟨s, c, m⟩
  let rec_ := r .recording .absent
  let list : List (List Row) := [[], [r .notStarted .notStarted 0],
      [r .notStarted .notStarted 0, r .notStarted .permissionDenied 1],
    [r .notStarted .notStarted 0, rec_ 1], [r .notStarted .notStarted 0, rec_ 1, r .suspended .tripPaused 5],
    [r .notStarted .notStarted 0, rec_ 1, r .suspended .longStationary 5, rec_ 6],
    [r .notStarted .notStarted 0, rec_ 1, r .suspended .longStationary 5, r .suspended .notificationBlocked 7, rec_ 9],
    [r .notStarted .notStarted 0, rec_ 1, r .interrupted .deviceRestarted 5, r .interrupted .permissionDenied 7],
    [r .notStarted .notStarted 0, rec_ 1, r .interrupted .stoppedByDriver 5, r .ended .tripCompleted 8],
    [r .notStarted .notStarted 0, rec_ 1, r .ended .tripCompleted 8], [r .notStarted .notStarted 0,
        r .ended .tripCancelled 8],
    [r .notStarted .notStarted 0, rec_ 1, r .recording .precisionReduced 4, r .interrupted .processStopped 5, rec_ 5,
      r .interrupted .permissionRevoked 6, rec_ 9, r .suspended .tripPaused 9, r .ended .membershipEnded 9],
    [r .interrupted .processStopped 5], [r .notStarted .notStarted 0, r .suspended .tripPaused 5, rec_ 6]]
  let mut out := #[]
  for rows in list do
    out := out.push (vector (Json.mkObj [("rows", Json.arr (rows.map fun x => Json.mkObj [("state", x.state.code),
      ("cause", x.cause.code), ("minute",
          toJson x.minute)]).toArray)]) (Json.arr ((interruptions rows).map Interval.json).toArray))
  return out

def causeCases : Array Json := Id.run do
  let mut out := #[]
  for boots in ([[], [1], [2], [1, 1], [1, 2], [2, 1], [2, 2]] : List (List Nat)) do
    for permission in [none, some Permission.denied, some .approximate, some .precise] do
      for visible in [none, some true, some false] do
        out := out.push (vector (Json.mkObj [("boots", toJson boots), ("boot", toJson (1 : Nat)),
          ("permission", match permission with | none => .null | some p => p.code),
          ("visible", match visible with | none => .null | some v => toJson v)])
          (observed boots 1 permission visible).code)
  return out

def vectors : List Vectors :=
  [⟨"emp5/phone-session", ["B-BR-EMP-500", "B-BR-EMP-547"], sessionCases⟩,
    ⟨"emp5/interruptions", ["B-BR-EMP-544"], interruptionCases⟩, ⟨"emp5/interruption-cause", ["B-BR-EMP-544"],
        causeCases⟩]

end Abastevo.Emp5Interruption

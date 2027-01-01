import Abastevo.Rules.Emp4Track

/-! The distances of one finished trip: the odometer, the recorded track, and what is made of them
(`docs/enterprise/contract.md`, B-BR-EMP-491 to 494). Metres are exact whole numbers; what is not known is a reason and
never zero. -/

namespace Abastevo.Emp4Distance

open Lean (Json toJson)
open Emp4Track (Quality)

/-! ### What the code reads -/

inductive State | inProgress | paused | completed | cancelled
  deriving DecidableEq

def State.code : State → String
  | inProgress => "IN_PROGRESS" | paused => "PAUSED" | completed => "COMPLETED" | cancelled => "CANCELLED"

structure Anchor where
  instant : Int
  value : Int
  deriving DecidableEq

/-- What the meter of the vehicle answers about the time of the trip. -/
inductive Meter
  | noOdometer
  | notReady
  /-- `reason` is why there is no usage; `strange` is a reason that the contract does not know. -/
  | usage (reason : String) (metres : Int) (start stop : Option Anchor)
  deriving DecidableEq

structure Summary where
  quality : Quality
  distance : Option Int
  deriving DecidableEq

structure Trip where
  state : State
  start : Int := 0
  finish : Option Int := none
  closed : Bool := false
  meter : Meter
  /-- The reader has no access to the recorded track. -/
  withheld : Bool := false
  session : Bool := true
  summary : Option Summary := none
  metres : Int := 2000
  percent : Int := 10

inductive Reason
  | tripNotFinished | tripCancelled | noMeter | noStartReading | noFinalReading | noReadingBefore | meterGap
  | meterUnavailable | noTrack | notProcessed | noGpsDistance | noOdometerDistance | gpsWithheld | gpsNotPrecise
  deriving DecidableEq

def Reason.code : Reason → String
  | tripNotFinished => "TRIP_NOT_FINISHED" | tripCancelled => "TRIP_CANCELLED" | noMeter => "NO_METER"
  | noStartReading => "NO_START_READING" | noFinalReading => "NO_FINAL_READING" | noReadingBefore => "NO_READING_BEFORE"
  | meterGap => "METER_GAP" | meterUnavailable => "METER_UNAVAILABLE" | noTrack => "NO_TRACK"
  | notProcessed => "NOT_PROCESSED" | noGpsDistance => "NO_GPS_DISTANCE" | noOdometerDistance => "NO_ODOMETER_DISTANCE"
  | gpsWithheld => "GPS_WITHHELD" | gpsNotPrecise => "GPS_NOT_PRECISE"

def ceiling : Int := 1000000000000

/-! ### The odometer (B-BR-EMP-491) -/

/-- `ReadOdometer`: metres or a reason; no answer when the stored facts contradict each other. -/
def odometer (t : Trip) : Option (Except Reason Int) := match t.state with
  | .inProgress | .paused => if t.finish.isSome ∨ t.closed = true then none else some (.error .tripNotFinished)
  | .cancelled => some (.error .tripCancelled)
  | .completed => match t.finish, t.closed with
    | none, false | some _, true => none
    | none, true => some (.error .noFinalReading)
    | some finish, false => match t.meter with
      | .noOdometer => some (.error .noMeter)
      | .notReady => some (.error .meterUnavailable)
      | .usage reason metres start stop =>
        if reason = "NO_READING_BEFORE" then if metres = 0 then some (.error .noReadingBefore) else none
        else if reason = "METER_GAP" then if metres = 0 then some (.error .meterGap) else none
        else if reason ≠ "" then none
        else match start, stop with
          | some a, some b =>
            if metres < 0 ∨ ceiling < metres then none
            else if a.instant ≠ t.start then some (.error .noStartReading)
            else if b.instant ≠ finish then some (.error .noFinalReading)
            else some (.ok metres)
          | _, _ => none

/-- An odometer distance exists only for a completed trip that its driver finished, from a known usage between two
readings of exactly the start and the finish; then it is that usage and nothing else. -/
@[rule "B-BR-EMP-491"]
theorem the_odometer_distance_is_between_the_two_readings_of_the_trip (t : Trip) (m : Int) :
    odometer t = some (.ok m) ↔ t.state = .completed ∧ t.closed = false ∧ 0 ≤ m ∧ m ≤ ceiling ∧
      ∃ finish a b, t.finish = some finish ∧ t.meter = .usage "" m (some a) (some b) ∧
        a.instant = t.start ∧ b.instant = finish := by
  obtain ⟨state, start, finish, closed, meter, _, _, _, _, _⟩ := t
  cases state <;> simp only [odometer, reduceCtorEq, false_and, iff_false]
  · split <;> simp
  · split <;> simp
  · cases finish <;> cases closed <;> simp only [reduceCtorEq, false_and, true_and, and_false, exists_false,
      Option.some.injEq]
    rename_i finish
    cases meter with
    | noOdometer => simp
    | notReady => simp
    | usage reason metres a b =>
      simp only [Meter.usage.injEq]
      split
      · rename_i e; subst e; split <;> simp
      split
      · rename_i e; subst e; split <;> simp
      split
      · rename_i e; have e : ¬reason = "" := e; simp [e]
      rename_i e
      have e : reason = "" := Decidable.not_not.mp e
      subst e
      cases a <;> cases b <;> simp only [reduceCtorEq, and_false, false_and, exists_false]
      rename_i a b
      simp only [Option.some.injEq, true_and]
      constructor
      · intro h
        split at h
        · simp at h
        split at h
        · simp at h
        split at h
        · simp at h
        simp only [Option.some.injEq, Except.ok.injEq] at h; subst h
        exact ⟨by omega, by omega, finish, a, b, rfl, ⟨rfl, rfl, rfl⟩, by omega, by omega⟩
      · rintro ⟨lo, hi, _, _, _, rfl, ⟨rfl, rfl, rfl⟩, x, y⟩
        rw [ite_eq_right (by omega), ite_eq_right (by simp [x]), ite_eq_right (by simp [y])]
  · simp

/-- Without that, the reason says which reading or which figure is missing. -/
@[rule "B-BR-EMP-491"]
theorem a_missing_odometer_distance_says_why (t : Trip) (r : Reason) (h : odometer t = some (.error r)) :
    (r = .tripNotFinished ↔ t.state = .inProgress ∨ t.state = .paused) ∧ (r = .tripCancelled ↔ t.state = .cancelled) ∧
    (r = .noMeter → t.meter = .noOdometer) ∧ (r = .meterUnavailable → t.meter = .notReady) ∧
    (r = .noStartReading → ∃ m a b, t.meter = .usage "" m (some a) b ∧ a.instant ≠ t.start) ∧
    (r = .noFinalReading → t.closed = true ∨ ∃ m a b, t.meter = .usage "" m a (some b) ∧ t.finish ≠ some b.instant) ∧
    (r = .noReadingBefore → ∃ a b, t.meter = .usage "NO_READING_BEFORE" 0 a b) ∧
    (r = .meterGap → ∃ a b, t.meter = .usage "METER_GAP" 0 a b) := by
  obtain ⟨state, start, finish, closed, meter, _, _, _, _, _⟩ := t
  cases state
  · simp only [odometer] at h; split at h <;> simp at h; subst h; simp
  · simp only [odometer] at h; split at h <;> simp at h; subst h; simp
  · cases finish <;> cases closed <;> simp only [odometer, reduceCtorEq] at h
    · simp at h; subst h; simp
    rename_i finish
    cases meter with
    | noOdometer => simp at h; subst h; simp
    | notReady => simp at h; subst h; simp
    | usage reason metres a b =>
      dsimp only at h
      split at h
      · rename_i e; subst e; split at h <;> simp at h; rename_i z; subst z; subst h; simp
      split at h
      · rename_i e; subst e; split at h <;> simp at h; rename_i z; subst z; subst h; simp
      split at h
      · simp at h
      rename_i e
      have e : reason = "" := Decidable.not_not.mp e
      subst e
      cases a <;> cases b <;> simp only [reduceCtorEq] at h
      rename_i a b
      split at h
      · simp at h
      split at h
      · rename_i away; simp only [Option.some.injEq, Except.error.injEq] at h; subst h
        simp only [reduceCtorEq, or_false, Bool.false_eq_true, false_or, forall_const, false_implies,
          iff_self, true_and, and_true]
        exact ⟨_, _, _, rfl, away⟩
      split at h
      · rename_i away; simp only [Option.some.injEq, Except.error.injEq] at h; subst h
        simp only [reduceCtorEq, or_false, Bool.false_eq_true, false_or, forall_const, false_implies,
          iff_self, true_and, and_true]
        exact ⟨_, _, _, rfl, fun e => away (Option.some.inj e).symm⟩
      · simp at h
  · simp only [odometer] at h; simp at h; subst h; simp

/-! ### The recorded track (B-BR-EMP-491 and 494) -/

inductive Track
  | measured (metres : Int) (quality : Quality)
  | absent (reason : Reason) (quality : Option Quality)
  | withheld
  deriving DecidableEq

/-- `TrackOf`. -/
def track (t : Trip) : Option Track :=
  if t.withheld = true then if t.session = true ∨ t.summary.isSome then none else some .withheld
  else if t.session = false then if t.summary.isSome then none else some (.absent .noTrack none)
  else match t.summary with
    | none => some (.absent .notProcessed none)
    | some ⟨q, none⟩ => some (.absent .noGpsDistance (some q))
    | some ⟨q, some m⟩ => if q = .insufficient ∨ m < 0 ∨ ceiling < m then none else some (.measured m q)

/-- A distance of the track is the one of its summary, never of an insufficient track; and without the access nothing
is stated, not even that a track exists. -/
@[rule "B-BR-EMP-491" "B-BR-EMP-494"]
theorem the_track_states_its_summary_or_nothing (t : Trip) (a : Track) (h : track t = some a) :
    (∀ m q, a = .measured m q ↔ t.withheld = false ∧ t.session = true ∧ t.summary = some ⟨q, some m⟩ ∧
      q ≠ .insufficient ∧ 0 ≤ m ∧ m ≤ ceiling) ∧
    (a = .withheld ↔ t.withheld = true) ∧
    (∀ r q, a = .absent r q → t.withheld = false ∧
      (r = .noTrack ∧ t.session = false ∨ r = .notProcessed ∧ t.summary = none ∨
        r = .noGpsDistance ∧ ∃ s, t.summary = some s ∧ s.distance = none ∧ q = some s.quality)) := by
  unfold track at h
  split at h
  · rename_i w; split at h <;> simp at h; subst h; simp [w]
  rename_i w
  have w : t.withheld = false := by simpa using w
  split at h
  · rename_i s; split at h <;> simp at h; subst h; simp [w, s]
  rename_i s
  have s : t.session = true := by simpa using s
  split at h
  · rename_i e; simp at h; subst h; simp [w, e]
  · rename_i q e; simp at h; subst h; simp [w, e]
  · rename_i q m e
    split at h
    · simp at h
    rename_i good
    simp at h; subst h
    simp only [not_or, Int.not_lt] at good
    simp only [w, s, e, Track.measured.injEq, Option.some.injEq, Summary.mk.injEq, true_and, reduceCtorEq,
      Bool.false_eq_true, false_implies, implies_true, and_true]
    intro m' q'
    constructor
    · rintro ⟨rfl, rfl⟩; exact ⟨⟨rfl, rfl⟩, good.1, good.2.1, good.2.2⟩
    · rintro ⟨⟨rfl, rfl⟩, _⟩; exact ⟨rfl, rfl⟩

/-! ### What is made of the two (B-BR-EMP-492 and 493) -/

inductive Travelled
  | byOdometer (metres : Int)
  | byTrack (metres : Int)
  | unknown (reason : Reason)
  deriving DecidableEq

def travelled : Except Reason Int → Track → Travelled
  | .ok m, _ => .byOdometer m
  | .error _, .measured m .precise => .byTrack m
  | .error r, _ => .unknown r

inductive Signal
  | raised (difference : Int)
  | notRaised (difference : Int)
  | notEvaluated (reason : Reason)
  deriving DecidableEq

def signal (metres percent : Int) : Except Reason Int → Track → Signal
  | .error _, _ => .notEvaluated .noOdometerDistance
  | .ok _, .withheld => .notEvaluated .gpsWithheld
  | .ok _, .absent .. => .notEvaluated .noGpsDistance
  | .ok o, .measured g .precise =>
    let difference : Int := (g - o).natAbs
    if metres < difference ∧ percent * o < difference * 100 then .raised difference else .notRaised difference
  | .ok _, .measured .. => .notEvaluated .gpsNotPrecise

structure Answer where
  odometer : Except Reason Int
  track : Track
  travelled : Travelled
  signal : Signal

/-- `ReadOdometer` and `ComposeDistances`. -/
def distances (t : Trip) : Option Answer :=
  match odometer t, track t with
  | some o, some g =>
    if t.metres < 500 ∨ 10000 < t.metres ∨ t.percent < 5 ∨ 30 < t.percent then none
    else some ⟨o, g, travelled o g, signal t.metres t.percent o g⟩
  | _, _ => none

theorem distances_parts {t : Trip} {a : Answer} (h : distances t = some a) :
    odometer t = some a.odometer ∧ track t = some a.track ∧ a.travelled = travelled a.odometer a.track ∧
      a.signal = signal t.metres t.percent a.odometer a.track ∧ 500 ≤ t.metres ∧ 0 < t.percent := by
  unfold distances at h
  split at h
  · rename_i o g eo eg
    split at h
    · simp at h
    · simp only [Option.some.injEq] at h; subst h; exact ⟨eo, eg, rfl, rfl, by omega, by omega⟩
  · simp at h

/-- The travelled distance is the odometer's whenever there is one, whatever the track says; else that of a precise
track; else there is no number and the reason is the odometer's. An approximate track is never travelled distance. -/
@[rule "B-BR-EMP-492"]
theorem the_travelled_distance_has_one_basis (t : Trip) (a : Answer) (h : distances t = some a) :
    (∀ m, a.travelled = .byOdometer m ↔ a.odometer = .ok m) ∧
    (∀ m, a.travelled = .byTrack m ↔ (∃ r, a.odometer = .error r) ∧ a.track = .measured m .precise) ∧
    (∀ r, a.travelled = .unknown r ↔ a.odometer = .error r ∧ ∀ m, a.track ≠ .measured m .precise) := by
  obtain ⟨_, _, e, _⟩ := distances_parts h
  rw [e]
  generalize a.odometer = o
  generalize a.track = g
  cases o with
  | ok m => simp [travelled]
  | error r =>
    cases g with
    | measured m q => cases q <;> simp [travelled]
    | absent => simp [travelled]
    | withheld => simp [travelled]

/-- A difference is looked at only between an odometer distance and a precise track. It is raised exactly when it is
over both limits, and it says the difference; a difference inside one of the two limits never raises it. -/
@[rule "B-BR-EMP-493"]
theorem a_divergence_is_over_both_limits (t : Trip) (a : Answer) (h : distances t = some a) (d : Int) :
    (a.signal = .raised d ↔ ∃ o g, a.odometer = .ok o ∧ a.track = .measured g .precise ∧ d = (g - o).natAbs ∧
      t.metres < d ∧ t.percent * o < d * 100) ∧
    (a.signal = .notRaised d → d ≤ t.metres ∨ ∃ o, a.odometer = .ok o ∧ d * 100 ≤ t.percent * o) := by
  obtain ⟨_, _, _, e, _⟩ := distances_parts h
  rw [e]
  generalize a.odometer = o
  generalize a.track = g
  cases o with
  | error r => simp [signal]
  | ok m =>
    cases g with
    | absent => simp [signal]
    | withheld => simp [signal]
    | measured g q =>
      cases q <;> simp only [signal, reduceCtorEq, false_iff, false_implies, and_true]
      · rintro ⟨_, _, _, e, _⟩; simp at e
      · rintro ⟨_, _, _, e, _⟩; simp at e
      · split
        · rename_i over
          simp only [Signal.raised.injEq, reduceCtorEq, false_implies, and_true]
          constructor
          · rintro rfl; exact ⟨m, g, rfl, rfl, rfl, over⟩
          · rintro ⟨o', g', eo, eg, ed, _⟩
            simp only [Except.ok.injEq, Track.measured.injEq, and_true] at eo eg; subst eo eg; exact ed.symm
        · rename_i under
          simp only [Signal.notRaised.injEq, reduceCtorEq, false_iff]
          constructor
          · rintro ⟨o', g', eo, eg, ed, over⟩
            simp only [Except.ok.injEq, Track.measured.injEq, and_true] at eo eg; subst eo eg
            rw [ed] at over; exact under over
          · rintro rfl
            by_cases small : ((g - m).natAbs : Int) ≤ t.metres
            · exact .inl small
            · exact .inr ⟨m, rfl, by
                have := fun x => under ⟨by omega, x⟩
                omega⟩

/-- Every other case says why it was not evaluated, in the order of the rule. -/
@[rule "B-BR-EMP-493"]
theorem a_divergence_that_is_not_evaluated_says_why (t : Trip) (a : Answer) (h : distances t = some a) (r : Reason)
    (s : a.signal = .notEvaluated r) :
    (r = .noOdometerDistance ↔ ∀ m, a.odometer ≠ .ok m) ∧
    (r ≠ .noOdometerDistance → (r = .gpsWithheld ↔ a.track = .withheld) ∧
      (r = .noGpsDistance ↔ ∃ why q, a.track = .absent why q) ∧
      (r = .gpsNotPrecise ↔ ∃ m q, a.track = .measured m q ∧ q ≠ .precise)) := by
  obtain ⟨_, _, _, e, _⟩ := distances_parts h
  rw [e] at s
  revert s
  generalize a.odometer = o
  generalize a.track = g
  cases o with
  | error _ => simp only [signal, Signal.notEvaluated.injEq]; rintro rfl; simp
  | ok m =>
    cases g with
    | absent why q => simp only [signal, Signal.notEvaluated.injEq]; rintro rfl; simp
    | withheld => simp only [signal, Signal.notEvaluated.injEq]; rintro rfl; simp
    | measured g q =>
      cases q <;> simp only [signal]
      · simp only [Signal.notEvaluated.injEq]; rintro rfl; simp; exact ⟨_, _, ⟨rfl, rfl⟩, by simp⟩
      · simp only [Signal.notEvaluated.injEq]; rintro rfl; simp; exact ⟨_, _, ⟨rfl, rfl⟩, by simp⟩
      · split <;> simp

/-- Two readers of the same trip, one of them without access to its track: that one sees the same odometer, no figure of
the track, no travelled distance by it and no signal. What the track says cannot change that answer. -/
@[rule "B-BR-EMP-494"]
theorem without_the_access_the_track_leaves_no_trace (t : Trip) (a : Answer) (h : distances t = some a)
    (withheld : t.withheld = true) :
    a.track = .withheld ∧ (∀ m, a.travelled ≠ .byTrack m) ∧
      (a.signal = .notEvaluated .gpsWithheld ∨ a.signal = .notEvaluated .noOdometerDistance) ∧
      odometer t = some a.odometer := by
  obtain ⟨eo, eg, ed, es, _⟩ := distances_parts h
  have hidden := (the_track_states_its_summary_or_nothing t _ eg).2.1.mpr withheld
  rw [ed, es, hidden]
  refine ⟨rfl, ?_, ?_, eo⟩
  · cases a.odometer <;> simp [travelled]
  · cases a.odometer <;> simp [signal]

/-! ### Cases for the code -/

def optional (value : Option Int) : Json := match value with | some n => toJson n | none => Json.null

def Anchor.json (a : Option Anchor) : Json := match a with
  | some a => Json.arr #[toJson a.instant, toJson a.value]
  | none => Json.null

def Trip.json (t : Trip) : Json := Json.mkObj <| [("state", Json.str t.state.code), ("start", toJson t.start),
  ("finish", optional t.finish), ("closed", t.closed), ("withheld", t.withheld), ("session", t.session),
  ("metres", toJson t.metres), ("percent", toJson t.percent),
  ("quality", match t.summary with | some s => Json.str s.quality.code | none => ""),
  ("distance", optional (t.summary.bind (·.distance)))] ++ match t.meter with
    | .noOdometer => [("meter", Json.str "NONE")]
    | .notReady => [("meter", "NOT_READY")]
    | .usage reason m a b => [("meter", "USAGE"), ("reason", reason), ("usage", toJson m), ("from", Anchor.json a),
        ("to", Anchor.json b)]

def Answer.json (a : Answer) : Json := Json.mkObj <|
  (match a.odometer with
    | .ok m => [("odometer", toJson m), ("odometerReason", Json.str "")]
    | .error r => [("odometer", Json.null), ("odometerReason", Json.str r.code)]) ++
  (match a.track with
    | .measured m q => [("track", toJson m), ("trackStatus", Json.str "OK"), ("trackQuality", Json.str q.code)]
    | .absent r q => [("track", Json.null), ("trackStatus", Json.str r.code),
        ("trackQuality", Json.str ((q.map Quality.code).getD ""))]
    | .withheld => [("track", Json.null), ("trackStatus", "WITHHELD"), ("trackQuality", "")]) ++
  (match a.travelled with
    | .byOdometer m => [("basis", Json.str "ODOMETER"), ("travelled", toJson m)]
    | .byTrack m => [("basis", "GPS"), ("travelled", toJson m)]
    | .unknown r => [("basis", r.code), ("travelled", Json.null)]) ++
  (match a.signal with
    | .raised d => [("signal", Json.str "RAISED"), ("difference", toJson d)]
    | .notRaised d => [("signal", "NOT_RAISED"), ("difference", toJson d)]
    | .notEvaluated r => [("signal", r.code), ("difference", Json.null)])

def tripCases : Array Json := Id.run do
  let read (m : Int) (a : Int := 0) (b : Int := 100) (reason : String := "") : Meter :=
    .usage reason m (some ⟨a, 5000⟩) (some ⟨b, 5000 + m⟩)
  let ended (meter : Meter) (summary : Option Summary := some ⟨.precise, some 262000⟩) : Trip :=
    { state := .completed, finish := some 100, meter, summary }
  let mut all : List Trip := []
  -- Every state of the trip, with and without its finish and its closure.
  for state in [State.inProgress, .paused, .completed, .cancelled] do
    for finish in ([none, some 100] : List (Option Int)) do
      for closed in [false, true] do
        all := all ++ [{ state, finish, closed, meter := read 290000, summary := some ⟨.precise, some 262000⟩ }]
  let meters : List Meter := [.noOdometer, .notReady, read 290000, read 0, read (-1), read ceiling, read (ceiling + 1),
    read 290000 (-1), read 290000 1, read 290000 0 99, read 290000 0 101, read 290000 (-1) 99, read 0 0 0,
    read 0 0 100 "NO_READING_BEFORE", read 5 0 100 "NO_READING_BEFORE", read 0 0 100 "METER_GAP",
    read 5 0 100 "METER_GAP", read 0 0 100 "ESTIMATED", .usage "NO_READING_BEFORE" 0 none (some ⟨100, 5⟩),
    .usage "" 7 none (some ⟨100, 5⟩), .usage "" 7 (some ⟨0, 5⟩) none, .usage "" 7 none none]
  let tracks : List (Bool × Bool × Option Summary) := [(true, false, none), (true, true, none),
    (true, true, some ⟨.precise, some 262000⟩), (false, false, none), (false, false, some ⟨.precise, some 1⟩),
    (false, true, none), (false, true, some ⟨.precise, none⟩), (false, true, some ⟨.approximate, none⟩),
    (false, true, some ⟨.insufficient, none⟩), (false, true, some ⟨.insufficient, some 0⟩),
    (false, true, some ⟨.precise, some 0⟩), (false, true, some ⟨.precise, some 262000⟩),
    (false, true, some ⟨.approximate, some 262000⟩), (false, true, some ⟨.precise, some (-1)⟩),
    (false, true, some ⟨.precise, some ceiling⟩), (false, true, some ⟨.precise, some (ceiling + 1)⟩)]
  for meter in meters do
    all := all ++ [ended meter, ended meter (some ⟨.approximate, some 262000⟩),
      { ended meter none with withheld := true, session := false }]
  for (withheld, session, summary) in tracks do
    for meter in [read 290000, .noOdometer] do
      all := all ++ [{ ended meter summary with withheld := withheld, session := session }]
  -- Both limits of the signal, on each side, above and below the odometer.
  for (o, g, metres, percent) in ([(20000, 18000, 2000, 10), (20000, 17999, 2000, 10), (20000, 22000, 2000, 10),
      (20000, 22001, 2000, 10), (20010, 22010, 2000, 10), (20010, 22011, 2000, 10), (20010, 22012, 2000, 10),
      (30000, 33000, 2000, 10), (30000, 33001, 2000, 10), (30000, 27000, 2000, 10), (30000, 26999, 2000, 10),
      (40000, 38000, 500, 5), (40000, 37999, 500, 5), (40000, 42001, 500, 5), (100000, 130000, 10000, 30),
      (100000, 130001, 10000, 30), (0, 500, 500, 5), (0, 501, 500, 5), (20000, 30000, 10000, 30),
      (20000, 30001, 10000, 30), (20000, 20000, 500, 5)] : List (Int × Int × Int × Int)) do
    all := all ++ [{ ended (read o) (some ⟨.precise, some g⟩) with metres, percent }]
  for (metres, percent) in ([(499, 10), (500, 10), (10000, 10), (10001, 10), (2000, 4), (2000, 5), (2000, 30),
      (2000, 31)] : List (Int × Int)) do
    all := all ++ [{ ended (read 290000) with metres, percent }]
  return (all.map fun t => vector t.json (match distances t with | some a => a.json | none => Json.null)).toArray

def vectors : List Vectors :=
  [⟨"emp4/trip-distances", ["B-BR-EMP-491", "B-BR-EMP-492", "B-BR-EMP-493", "B-BR-EMP-494"], tripCases⟩]

end Abastevo.Emp4Distance

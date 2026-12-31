import Abastevo.Rules.Emp4Session

/-! What the server does with a session operation and with a batch of positions (`docs/enterprise/contract.md`,
B-BR-EMP-429, 431, 432 and 433). Instants are whole minutes; the trip is the stored one. -/

namespace Abastevo.Emp4Batch

open Lean (Json toJson)
open Emp4Session (Permission Policy Cause Session Order Entry Refusal Facts Period Ordered Tidy apply apply_ok entry
  refuse first_none periods periods_tidy recordingNow state_after running)

/-! ### The stored trip -/

abbrev State := MoneyTrip.State

structure Change where
  minute : Int
  to_ : State
  deriving DecidableEq

/-- A trip in progress from its start, and what happened to it. -/
structure Journey where
  start : Int := 0
  changes : List Change := []

def next : State → State → Bool
  | .inProgress, .paused | .inProgress, .cancelled | .inProgress, .completed => true
  | .paused, .inProgress | .paused, .cancelled | .paused, .completed => true
  | _, _ => false

/-- The stored changes are a path of the trip, in the order of their instants. -/
def path (s : State) (from_ : Int) : List Change → Bool
  | [] => true
  | c :: rest => decide (from_ ≤ c.minute) && next s c.to_ && path c.to_ c.minute rest

def Journey.sound (j : Journey) : Bool := path .inProgress j.start j.changes

def stateFrom (s : State) (minute : Int) : List Change → State
  | [] => s
  | c :: rest => stateFrom (if c.minute ≤ minute then c.to_ else s) minute rest

/-- `TripFactsAt`: the state of the trip at an instant; none before it started. -/
def Journey.at_ (j : Journey) (minute : Int) : Option State :=
  if minute < j.start then none else some (stateFrom .inProgress minute j.changes)

/-- `Bounds`: the end of the trip and its pauses. -/
def bounds (paused : Option Int) : List Change → Option Int × List (Int × Option Int)
  | [] => (none, paused.toList.map (·, none))
  | c :: rest => match c.to_ with
    | .paused => bounds (some c.minute) rest
    | .inProgress => match paused with
      | some p => ((bounds none rest).1, (p, some c.minute) :: (bounds none rest).2)
      | none => bounds none rest
    | _ => (some c.minute, paused.toList.map (·, some c.minute))

def within (b : Option Int × List (Int × Option Int)) (minute : Int) : Bool :=
  !(b.1.any fun stop => decide (stop ≤ minute)) &&
    b.2.all fun p => !(decide (p.1 ≤ minute) && !(p.2.any fun stop => decide (stop ≤ minute)))

/-- `TripBounds.Running`. -/
def Journey.runs (j : Journey) (minute : Int) : Bool :=
  !decide (minute < j.start) && within (bounds none j.changes) minute

theorem state_before (l : List Change) (x : State) (from_ minute : Int) (ok : path x from_ l = true)
    (early : minute < from_) (s : State) : stateFrom s minute l = s := by
  induction l generalizing x from_ with
  | nil => rfl
  | cons c rest ih =>
    simp only [path, Bool.and_eq_true, decide_eq_true_eq] at ok
    simp only [stateFrom]
    rw [ite_eq_right (by omega)]
    exact ih _ _ ok.2 (by omega)

theorem over (l : List Change) (s : State) (from_ : Int) (ok : path s from_ l = true)
    (ended : s = .cancelled ∨ s = .completed) : l = [] := by
  cases l with
  | nil => rfl
  | cons c rest =>
    simp only [path, Bool.and_eq_true] at ok
    rcases ended with e | e <;> simp [e, next] at ok

theorem within_bounds (l : List Change) (minute : Int) :
    (∀ from_, path .inProgress from_ l = true →
      (within (bounds none l) minute = true ↔ stateFrom .inProgress minute l = .inProgress)) ∧
    (∀ from_ p, path .paused from_ l = true → p ≤ from_ →
      (within (bounds (some p) l) minute = true ↔ minute < p ∨ stateFrom .paused minute l = .inProgress)) := by
  induction l with
  | nil =>
    refine ⟨fun _ _ => by simp [bounds, within, stateFrom], fun _ p _ _ => ?_⟩
    simp [bounds, within, stateFrom]
  | cons c rest ih =>
    obtain ⟨one, two⟩ := ih
    constructor
    · intro from_ ok
      simp only [path, Bool.and_eq_true, decide_eq_true_eq] at ok
      obtain ⟨⟨_, n⟩, more⟩ := ok
      cases to : c.to_ <;> simp only [to, next, Bool.false_eq_true] at n <;> rw [to] at more
      · have := two c.minute c.minute more (Int.le_refl _)
        simp only [bounds, to, stateFrom, this]
        split
        · constructor
          · rintro (h | h)
            · omega
            · exact h
          · exact .inr
        · exact ⟨fun _ => state_before rest _ _ minute more (by omega) _, fun _ => .inl (by omega)⟩
      all_goals
        have := over rest _ _ more (by simp)
        subst this
        simp only [bounds, to, stateFrom, within, Option.toList, List.map_nil, List.all_nil, Bool.and_true,
          Option.any_some]
        split <;> simp_all
    · intro from_ p ok le
      simp only [path, Bool.and_eq_true, decide_eq_true_eq] at ok
      obtain ⟨⟨_, n⟩, more⟩ := ok
      cases to : c.to_ <;> simp only [to, next, Bool.false_eq_true] at n <;> rw [to] at more
      · have inner := one c.minute more
        have shape : within (bounds (some p) (c :: rest)) minute = (within (bounds none rest) minute &&
            !(decide (p ≤ minute) && !decide (c.minute ≤ minute))) := by
          simp only [bounds, to, within, List.all_cons, Option.any_some]
          cases !((bounds none rest).1.any fun stop => decide (stop ≤ minute)) <;>
            simp [Bool.and_comm]
        rw [shape, Bool.and_eq_true, inner]
        simp only [stateFrom, to]
        split
        · rename_i le'; simp [le']; omega
        · rename_i no
          rw [state_before rest _ _ minute more (by omega), state_before rest _ _ minute more (by omega)]
          simp [no]
      all_goals
        have := over rest _ _ more (by simp)
        subst this
        simp only [bounds, to, stateFrom, within, Option.toList, List.map_cons, List.map_nil, List.all_cons,
          List.all_nil, Bool.and_true, Option.any_some, Bool.and_eq_true, Bool.not_eq_true', decide_eq_false_iff_not,
          Bool.and_eq_false_iff]
        split <;> simp_all <;> omega

/-- The times without a pause, from the start to the end, are exactly the times in which the trip was in progress. -/
@[rule "B-BR-EMP-429" "B-BR-EMP-432"]
theorem the_trip_runs_exactly_while_it_is_in_progress (j : Journey) (sound : j.sound = true) (minute : Int) :
    j.runs minute = true ↔ j.at_ minute = some .inProgress := by
  unfold Journey.runs Journey.at_
  split
  · rename_i early; simp [early]
  · rename_i late; simp [late, (within_bounds j.changes minute).1 _ sound]

/-! ### The session follows its trip (B-BR-EMP-429) -/

/-- What `FollowTrip` tells the session: every change of the trip from its last entry and before the instant. -/
def told (j : Journey) (s : Session) (before : Int) : List Order :=
  (j.changes.filter fun c => decide (s.lastMinute ≤ c.minute) && decide (c.minute < before)).map fun c =>
    { kind := .follow, trip := { running with state := j.at_ c.minute }, minute := some c.minute }

def obey : Session → List Order → Option Session
  | s, [] => some s
  | s, o :: rest => match apply s o with
    | .ok n => obey n rest
    | .error _ => none

def follow (j : Journey) (s : Session) (before : Int) : Option Session := obey s (told j s before)

/-- An entry that only the trip can write. -/
def OfTrip (e : Entry) : Prop :=
  e.actor = .trip ∧ (e.state = .suspended ∧ e.cause = .tripPaused ∨
    e.state = .ended ∧ (e.cause = .tripCompleted ∨ e.cause = .tripCancelled))

theorem obey_facts (orders : List Order) (s n : Session) (h : obey s orders = some n)
    (kind : ∀ o ∈ orders, o.kind = .follow) :
    (∃ more, n.history = more ++ s.history ∧ ∀ e ∈ more, OfTrip e ∧ ∃ o ∈ orders, e.minute = o.minute.getD 0) ∧
      n.ref = s.ref ∧ n.trip = s.trip ∧ n.owner = s.owner ∧
      (n.state = .recording → s.state = .recording ∧ ∀ o ∈ orders, o.trip.state = some .inProgress) := by
  induction orders generalizing s with
  | nil =>
    simp only [obey, Option.some.injEq] at h; subst h
    exact ⟨⟨[], rfl, by simp⟩, rfl, rfl, rfl, fun x => ⟨x, by simp⟩⟩
  | cons o rest ih =>
    unfold obey at h
    split at h
    case h_2 => simp at h
    rename_i m ok
    have mine := kind o (by simp)
    obtain ⟨⟨more, a, b⟩, c, d, e, f⟩ := ih m h fun x mx => kind x (List.mem_cons_of_mem _ mx)
    obtain ⟨free, new⟩ := apply_ok ok
    have trip : ∀ e ∈ (entry s o).toList, OfTrip e ∧ e.minute = o.minute.getD 0 := by
      intro e me
      simp only [entry, mine] at me
      repeat' split at me
      all_goals simp at me
      all_goals subst me; simp [OfTrip]
    refine ⟨⟨more ++ (entry s o).toList, by rw [a, new, List.append_assoc], fun e me => ?_⟩, ?_, ?_, ?_, fun r => ?_⟩
    · rcases List.mem_append.mp me with me | me
      · obtain ⟨x, o', mo, y⟩ := b e me; exact ⟨x, o', List.mem_cons_of_mem _ mo, y⟩
      · obtain ⟨x, y⟩ := trip e me; exact ⟨x, o, by simp, y⟩
    · rw [c, new]
    · rw [d, new]
    · rw [e, new]
    · obtain ⟨r', all⟩ := f r
      obtain ⟨x, y, z⟩ := (Emp4Session.following_the_trip_never_blocks_and_never_records s o mine).2 m ok
      refine ⟨x r', fun o' mo => ?_⟩
      rcases List.mem_cons.mp mo with mo | mo
      · subst mo
        -- Follow takes only the four states of a trip that has started.
        have taken := (first_none _).mp free (!(o'.trip.state.any fun t =>
          [MoneyTrip.State.inProgress, .paused, .completed, .cancelled].contains t), .tripState) (by simp [mine])
        cases st : o'.trip.state with
        | none => simp [st] at taken
        | some t =>
          cases t <;> simp only [st, Option.any_some, List.contains_cons, List.contains_nil] at taken <;>
            first
            | rfl
            | (exfalso; revert taken; decide)
            | (exfalso; exact z st r')
            | (exfalso; have := y (by simp [st]); rw [r'] at this; simp at this)
      · exact all o' mo

/-! ### One operation of the session (B-BR-EMP-429) -/

inductive Answer | accepted (s : Session) | malformed | forbidden | off | unavailable
  deriving DecidableEq

def Answer.code : Answer → String
  | accepted _ => "ACCEPTED" | malformed => "MALFORMED" | forbidden => "FORBIDDEN" | off => "OFF"
  | unavailable => "UNAVAILABLE"

/-- `Refusal`: how the receipt calls what the session refused. -/
def answer : Refusal → Answer | .off => .off | .forbidden => .forbidden | _ => .malformed

/-- The session that a first start opens. -/
def opening (policy : Policy) (o : Order) : Emp4Session.Opening :=
  { trip := o.trip, author := o.author, origin := o.origin, policy, minute := o.minute }

def ask (s : Session) (o : Order) : Answer := match apply s o with | .ok n => .accepted n | .error r => answer r

/-- `TripFactsAt`, `FollowTrip` and `Decide` for one operation at its own instant. -/
def decide_ (j : Journey) (stored : Option Session) (policy : Policy) (asked : Order) : Answer :=
  let minute := asked.minute.getD 0
  if j.sound = false then .unavailable else match j.at_ minute with
  | none => .malformed
  | some state =>
    let o := { asked with trip := { running with state := some state } }
    match stored with
    | some s => (match follow j s minute with
      | none => .unavailable
      | some s => ask s o)
    | none => if o.kind ≠ .start then .unavailable else match (opening policy o).open_ with
      | .error r => answer r
      | .ok s => ask s o

theorem ask_accepted {s n : Session} {o : Order} (h : ask s o = .accepted n) : apply s o = .ok n := by
  unfold ask at h
  split at h
  · rename_i m ok; simp only [Answer.accepted.injEq] at h; rw [ok, h]
  · rename_i r _; cases r <;> simp [answer] at h

/-- An accepted operation of a stored session adds entries and changes none. Before it stand only entries of the trip,
between the last stored one and the operation. If the session records after it, then the driver began the recording
now, or the session was recording and no pause, cancellation or finish of the trip came in between. -/
@[rule "B-BR-EMP-429"]
theorem an_operation_is_decided_after_the_trip (j : Journey) (s n : Session) (policy : Policy) (o : Order)
    (h : decide_ j (some s) policy o = .accepted n) :
    (∃ mine trips, n.history = mine ++ trips ++ s.history ∧ mine.length ≤ 1 ∧
      ∀ e ∈ trips, OfTrip e ∧ s.lastMinute ≤ e.minute ∧ e.minute < o.minute.getD 0) ∧
    n.ref = s.ref ∧ n.trip = s.trip ∧ n.owner = s.owner ∧
    (n.state = .recording → o.kind = .start ∨ o.kind = .resume ∨ s.state = .recording ∧
      ∀ c ∈ j.changes, s.lastMinute ≤ c.minute → c.minute < o.minute.getD 0 → j.at_ c.minute = some .inProgress) := by
  unfold decide_ at h
  dsimp only at h
  split at h
  · simp at h
  split at h
  · simp at h
  rename_i state here
  split at h
  · simp at h
  rename_i followed is
  have ok := ask_accepted h
  obtain ⟨free, new⟩ := apply_ok ok
  obtain ⟨⟨trips, a, b⟩, c, d, e, f⟩ := obey_facts _ _ _ is (by
    intro o' mo; obtain ⟨_, _, is'⟩ := List.mem_map.mp mo; rw [← is'])
  have times : ∀ o' ∈ told j s (o.minute.getD 0),
      s.lastMinute ≤ o'.minute.getD 0 ∧ o'.minute.getD 0 < o.minute.getD 0 := by
    intro o' mo
    obtain ⟨x, mx, is'⟩ := List.mem_map.mp mo
    have := (List.mem_filter.mp mx).2
    simp only [Bool.and_eq_true, decide_eq_true_eq] at this
    rw [← is']; exact this
  refine ⟨⟨(entry followed _).toList, trips, by rw [new, a, List.append_assoc],
      by cases entry followed { o with trip := { running with state := some state } } <;> simp, fun x mx => ?_⟩,
    by rw [new]; exact c, by rw [new]; exact d, by rw [new]; exact e, fun r => ?_⟩
  · obtain ⟨p, o', mo, q⟩ := b x mx
    have := times o' mo
    exact ⟨p, by omega, by omega⟩
  · by_cases k1 : o.kind = .start
    · exact .inl k1
    by_cases k2 : o.kind = .resume
    · exact .inr (.inl k2)
    · refine .inr (.inr ?_)
      have was : followed.state = .recording := by
        by_cases w : followed.state = .recording
        · exact w
        · rcases (Emp4Session.only_the_driver_begins_a_recording _ _ _ ok r w).1 with x | x
          · exact absurd x k1
          · exact absurd x k2
      obtain ⟨x, y⟩ := f was
      refine ⟨x, fun c mc lo hi => ?_⟩
      exact y { kind := .follow, trip := { running with state := j.at_ c.minute }, minute := some c.minute }
        (List.mem_map.mpr ⟨c, List.mem_filter.mpr ⟨mc, by simp [lo, hi]⟩, rfl⟩)

/-- What the driver begins, he begins while the trip is in progress at that instant, and his first start opens the
session of that trip with nothing collected before it. -/
@[rule "B-BR-EMP-429"]
theorem a_recording_begins_in_a_trip_in_progress (j : Journey) (stored : Option Session) (n : Session)
    (policy : Policy) (o : Order) (h : decide_ j stored policy o = .accepted n)
    (k : o.kind = .start ∨ o.kind = .resume) :
    j.at_ (o.minute.getD 0) = some .inProgress ∧
      (stored = none → o.kind = .start ∧ policy ≠ .off ∧ n.owner = o.author ∧ n.history.length = 2 ∧
        ∃ first, n.history.getLast? = some first ∧ first.state = .notStarted ∧ first.minute = o.minute.getD 0) := by
  have started : ∀ (s : Session) (state : State),
      apply s { o with trip := { running with state := some state } } = .ok n → state = .inProgress := by
    intro s state ok
    have free := (apply_ok ok).1
    have := (first_none _).mp free (decide (some state ≠ some MoneyTrip.State.inProgress), .tripState) (by
      rcases k with k | k <;> simp [k])
    simpa using this
  unfold decide_ at h
  dsimp only at h
  split at h
  · simp at h
  split at h
  · simp at h
  rename_i state here
  rw [here]
  split at h
  · split at h
    · simp at h
    · refine ⟨by rw [started _ _ (ask_accepted h)], by simp⟩
  · split at h
    · simp at h
    rename_i start
    have start : o.kind = .start := Decidable.not_not.mp start
    split at h
    · rename_i r _; cases r <;> simp [answer] at h
    rename_i s opened
    have ok := ask_accepted h
    have facts := Emp4Session.a_session_opens_for_the_driver_of_a_running_trip _ _ opened
    refine ⟨by rw [started _ _ ok], fun _ => ⟨start, facts.2.2.2.1, ?_⟩⟩
    obtain ⟨_, new⟩ := apply_ok ok
    unfold Emp4Session.Opening.open_ at opened
    split at opened
    · simp at opened
    simp only [Except.ok.injEq] at opened; subst opened
    subst new
    simp [entry, start, opening]

/-- Without a policy that records, a first start opens nothing. -/
@[rule "B-BR-EMP-429"]
theorem an_organization_that_does_not_record_opens_nothing (j : Journey) (o : Order) (n : Session) :
    decide_ j none .off o ≠ .accepted n := by
  intro h
  by_cases k : o.kind = .start
  · have := (a_recording_begins_in_a_trip_in_progress j none n .off o h (.inl k)).2 rfl
    exact this.2.1 rfl
  · unfold decide_ at h
    dsimp only at h
    split at h
    · simp at h
    split at h
    · simp at h
    · simp at h

/-! ### Which positions of a batch are stored (B-BR-EMP-432 and 433) -/

/-- The entry that is in force at an instant: the latest one at or before it. -/
def inForce (history : List Entry) (minute : Int) : Option Entry := history.find? fun e => decide (e.minute ≤ minute)

/-- `periodOf`: the newest period that began at or before the instant, unless it is over. -/
def periodOf (minute : Int) : List Period → Option Permission
  | [] => none
  | p :: rest => if minute < p.start then periodOf minute rest
    else if (p.stop.any fun stop => decide (stop ≤ minute)) = true then none else some p.precision

theorem periodOf_holds (l : List Period) (minute : Int) (q : Permission) (h : periodOf minute l = some q) :
    ∃ p ∈ l, p.holds minute ∧ p.precision = q := by
  induction l with
  | nil => simp [periodOf] at h
  | cons p rest ih =>
    unfold periodOf at h
    split at h
    · obtain ⟨a, b, c⟩ := ih h; exact ⟨a, List.mem_cons_of_mem _ b, c⟩
    · split at h
      · simp at h
      · rename_i on open_
        simp only [Option.some.injEq] at h
        refine ⟨p, by simp, ⟨by omega, fun stop is => ?_⟩, h⟩
        simp [is] at open_; exact open_

/-- A position is inside a period exactly when the latest entry of the history at that instant records. -/
theorem inside_is_recording (history : List Entry) (sound : Ordered history) (minute : Int) :
    (periodOf minute (periods history)).isSome = true ↔
      ∃ e, inForce history minute = some e ∧ e.state = .recording := by
  induction history with
  | nil => simp [periods, periodOf, inForce]
  | cons e before ih =>
    have older := (List.pairwise_cons.mp sound).2
    obtain ⟨_, starts, _, open_, closed⟩ := periods_tidy _ sound
    have ih := ih older
    simp only [List.head?_cons, Option.map_some, Option.getD_some] at starts
    by_cases late : e.minute ≤ minute
    · have now : inForce (e :: before) minute = some e := by simp [inForce, late]
      rw [now]
      simp only [Option.some.injEq, exists_eq_left']
      cases r : recordingNow (e :: before) with
      | true =>
        obtain ⟨p, rest, shape, none_⟩ := open_ r
        have := starts p (by simp [shape])
        rw [shape]
        simp only [periodOf, none_, Option.any_none]
        rw [ite_eq_right (by omega)]
        simpa [recordingNow] using r
      | false =>
        have all := closed r
        have quiet : ∀ l : List Period, (∀ p ∈ l, ∃ stop, p.stop = some stop ∧ stop ≤ minute) →
            periodOf minute l = none := by
          intro l
          induction l with
          | nil => intros; rfl
          | cons p rest ih' =>
            intro h
            obtain ⟨stop, is, le⟩ := h p (by simp)
            simp only [periodOf, is, Option.any_some, le, decide_true, ite_true]
            split
            · exact ih' fun x m => h x (List.mem_cons_of_mem _ m)
            · rfl
        have ends := (periods_tidy _ sound).1
        simp only [List.head?_cons, Option.map_some, Option.getD_some] at ends
        rw [quiet _ fun p m => by
          cases is : p.stop with
          | none => exact absurd is (all p m)
          | some stop => exact ⟨stop, rfl, by have := (ends p m stop is).2; omega⟩]
        simpa [recordingNow] using r
    · have skip : inForce (e :: before) minute = inForce before minute := by simp [inForce, late]
      rw [skip, ← ih]
      have same : ∀ l : List Period, periodOf minute (match l with
          | p :: rest => { p with stop := some e.minute } :: rest
          | [] => []) = periodOf minute l ∨ ∃ p rest, l = p :: rest ∧ p.stop ≠ none := by
        intro l
        cases l with
        | nil => exact .inl rfl
        | cons p rest =>
          cases is : p.stop with
          | none => left; simp [periodOf, is, late]
          | some x => right; exact ⟨p, rest, rfl, by simp [is]⟩
      have old : periodOf minute (if recordingNow before && (decide (e.state ≠ .recording) ||
          decide (e.cause = .precisionReduced)) then (match periods before with
            | p :: rest => { p with stop := some e.minute } :: rest
            | [] => []) else periods before) = periodOf minute (periods before) := by
        split
        · rename_i cut
          simp only [Bool.and_eq_true] at cut
          obtain ⟨p, rest, shape, none_⟩ := (periods_tidy _ older).2.2.2.1 cut.1
          rcases same (periods before) with x | ⟨p', rest', x, y⟩
          · exact x
          · rw [shape] at x; simp only [List.cons.injEq] at x; rw [← x.1] at y; exact absurd none_ y
        · rfl
      rw [periods]
      split
      · rw [periodOf, ite_eq_left (by simpa using late)]
        exact iff_of_eq (congrArg (fun o : Option Permission => o.isSome = true) old)
      · exact iff_of_eq (congrArg (fun o : Option Permission => o.isSome = true) old)

structure Fix where
  minute : Int
  mock : Bool := false
  /-- What the device says; it decides nothing. -/
  coarse : Bool := false
  deriving DecidableEq

structure Segment where
  /-- The instants that are stored, and whether they are approximate. -/
  fixes : List (Int × Bool) := []
  duplicates : Nat := 0
  outside : Nat := 0
  mock : Nat := 0
  deriving DecidableEq

/-- `Admit`. `seen` are the instants that the session already has. -/
def admit (inside : Int → Option Permission) (runs : Int → Bool) (seen : List Int) : List Fix → Segment
  | [] => {}
  | f :: rest =>
    if f.mock = true then let s := admit inside runs seen rest; { s with mock := s.mock + 1 }
    else match inside f.minute, runs f.minute with
      | some p, true =>
        if f.minute ∈ seen then let s := admit inside runs seen rest; { s with duplicates := s.duplicates + 1 }
        else let s := admit inside runs (f.minute :: seen) rest
          { s with fixes := (f.minute, decide (p = .approximate)) :: s.fixes }
      | _, _ => let s := admit inside runs seen rest; { s with outside := s.outside + 1 }

def stored (inside : Int → Option Permission) (runs : Int → Bool) (seen : List Int) (fixes : List Fix) : List Int :=
  (admit inside runs seen fixes).fixes.map (·.1)

/-- Every position that arrives is stored or counted, once. -/
@[rule "B-BR-EMP-432" "B-BR-EMP-433"]
theorem every_position_is_stored_or_counted (inside : Int → Option Permission) (runs : Int → Bool) (seen : List Int)
    (fixes : List Fix) : let s := admit inside runs seen fixes
    s.fixes.length + s.duplicates + s.outside + s.mock = fixes.length := by
  induction fixes generalizing seen with
  | nil => rfl
  | cons f rest ih =>
    simp only [admit, List.length_cons]
    have a := ih seen
    have b := ih (f.minute :: seen)
    dsimp only at a b
    repeat' split
    all_goals simp only [List.length_cons]
    all_goals omega

theorem stored_iff (inside : Int → Option Permission) (runs : Int → Bool) (seen : List Int) (fixes : List Fix)
    (x : Int × Bool) : x ∈ (admit inside runs seen fixes).fixes ↔ x.1 ∉ seen ∧ (∃ f ∈ fixes, f.minute = x.1 ∧
      f.mock = false) ∧ runs x.1 = true ∧ ∃ p, inside x.1 = some p ∧ x.2 = decide (p = .approximate) := by
  induction fixes generalizing seen with
  | nil => simp [admit]
  | cons f rest ih =>
    simp only [admit]
    split
    · rename_i m
      simp only [ih, List.mem_cons, exists_eq_or_imp, m, Bool.true_eq_false, and_false, false_or]
    rename_i m
    have m : f.mock = false := by simpa using m
    split
    · rename_i p here on
      split
      · rename_i old
        simp only [ih, List.mem_cons, exists_eq_or_imp, m, and_true]
        constructor
        · rintro ⟨a, b, c⟩; exact ⟨a, .inr b, c⟩
        · rintro ⟨a, b | b, c⟩
          · exact absurd (b ▸ old) a
          · exact ⟨a, b, c⟩
      · rename_i new
        simp only [List.mem_cons, ih, exists_eq_or_imp, m, and_true, not_or]
        constructor
        · rintro (e | ⟨⟨a, b⟩, c, d⟩)
          · subst e; exact ⟨new, .inl rfl, on, p, here, rfl⟩
          · exact ⟨b, .inr c, d⟩
        · rintro ⟨a, b, c, q, d, e⟩
          by_cases same : x.1 = f.minute
          · left
            rw [same, here] at d; simp only [Option.some.injEq] at d; subst d
            exact Prod.ext same e
          · right
            exact ⟨⟨same, a⟩, b.resolve_left fun h => same h.symm, c, q, d, e⟩
    · rename_i no
      simp only [ih, List.mem_cons, exists_eq_or_imp, m, and_true]
      constructor
      · rintro ⟨a, b, c⟩; exact ⟨a, .inr b, c⟩
      · rintro ⟨a, b | b, c, q, d, e⟩
        · exact absurd c (by rw [← b] at c d ⊢; exact fun c => no q d c)
        · exact ⟨a, b, c, q, d, e⟩

/-- A position is stored only when it is not a simulated one, the trip was in progress at its instant and the latest
entry of the session at or before it records; its precision is that of the recorded time, not what the device says. -/
@[rule "B-BR-EMP-432"]
theorem only_positions_inside_the_session_are_stored (j : Journey) (sound : j.sound = true) (history : List Entry)
    (ordered : Ordered history) (seen : List Int) (fixes : List Fix) (minute : Int) (coarse : Bool)
    (m : (minute, coarse) ∈ (admit (periodOf · (periods history)) j.runs seen fixes).fixes) :
    (∃ f ∈ fixes, f.minute = minute ∧ f.mock = false) ∧ j.at_ minute = some .inProgress ∧
      (∃ e, inForce history minute = some e ∧ e.state = .recording) ∧
      ∃ p ∈ periods history, p.holds minute ∧ coarse = decide (p.precision = .approximate) := by
  obtain ⟨_, a, b, p, c, d⟩ := (stored_iff _ _ _ _ _).mp m
  refine ⟨a, (the_trip_runs_exactly_while_it_is_in_progress j sound _).mp b,
    (inside_is_recording history ordered minute).mp (by simp [c]), ?_⟩
  obtain ⟨q, mq, holds, is⟩ := periodOf_holds _ _ _ c
  exact ⟨q, mq, holds, by rw [is]; exact d⟩

/-- What is followed keeps the order of the history. -/
theorem obey_ordered (orders : List Order) (s n : Session) (h : obey s orders = some n) (sound : Ordered s.history) :
    Ordered n.history := by
  induction orders generalizing s with
  | nil => simp only [obey, Option.some.injEq] at h; subst h; exact sound
  | cons o rest ih =>
    unfold obey at h
    split at h
    case h_2 => simp at h
    rename_i m ok
    have := (Emp4Session.step_grows s o sound).1
    simp only [Emp4Session.step, ok] at this
    exact ih m h this

/-- A session that records hears of the first change that stops the trip: the entry is not later than that change. -/
theorem obey_hears (orders : List Order) (s n : Session) (h : obey s orders = some n) (r : s.state = .recording)
    (kind : ∀ o ∈ orders, o.kind = .follow) (sorted : orders.Pairwise fun a b => a.minute.getD 0 ≤ b.minute.getD 0) :
    ∀ o ∈ orders, o.trip.state ≠ some .inProgress →
      ∃ more, n.history = more ++ s.history ∧ ∃ e ∈ more, e.minute ≤ o.minute.getD 0 := by
  induction orders with
  | nil => simp
  | cons a rest ih =>
    intro o mo stops
    obtain ⟨less, sorted'⟩ := List.pairwise_cons.mp sorted
    have mine := kind a (by simp)
    unfold obey at h
    split at h
    case h_2 => simp at h
    rename_i m ok
    obtain ⟨free, new⟩ := apply_ok ok
    by_cases go : a.trip.state = some .inProgress
    · have none_ : entry s a = none := by simp [entry, mine, go]
      have same : m = s := by rw [new, none_]; rfl
      rw [same] at h
      rcases List.mem_cons.mp mo with x | x
      · subst x; exact absurd go stops
      · exact ih h (fun x mx => kind x (List.mem_cons_of_mem _ mx)) sorted' o x stops
    · have written : ∃ e, entry s a = some e ∧ e.minute = a.minute.getD 0 := by
        have taken := (first_none _).mp free (!(a.trip.state.any fun t =>
          [MoneyTrip.State.inProgress, .paused, .completed, .cancelled].contains t), .tripState) (by simp [mine])
        cases st : a.trip.state with
        | none => simp [st] at taken
        | some t =>
          cases t <;> simp only [st, Option.any_some] at taken go <;> first
            | (exfalso; revert taken; decide)
            | (exfalso; exact go rfl)
            | (exfalso; exact go trivial)
            | simp [entry, mine, st, r]
      obtain ⟨e, is, at_⟩ := written
      obtain ⟨⟨more, x, _⟩, _⟩ := obey_facts rest m n h fun x mx => kind x (List.mem_cons_of_mem _ mx)
      refine ⟨more ++ [e], by rw [x, new, is]; simp, e, by simp, ?_⟩
      rcases List.mem_cons.mp mo with y | y
      · subst y; omega
      · have := less o y; omega

/-- The batch of a session: `FollowTrip` up to its last position, then `Admit`. -/
def take (j : Journey) (s : Session) (seen : List Int) (fixes : List Fix) : Option Segment :=
  if j.sound = false then none else (follow j s ((fixes.getLast?.map (·.minute)).getD 0 + 1)).map fun n =>
    admit (periodOf · (periods n.history)) j.runs seen fixes

theorem path_sorted (l : List Change) (x : State) (from_ : Int) (ok : path x from_ l = true) :
    l.Pairwise (fun a b => a.minute ≤ b.minute) ∧ ∀ c ∈ l, from_ ≤ c.minute := by
  induction l generalizing x from_ with
  | nil => simp
  | cons c rest ih =>
    simp only [path, Bool.and_eq_true, decide_eq_true_eq] at ok
    obtain ⟨a, b⟩ := ih _ _ ok.2
    refine ⟨List.pairwise_cons.mpr ⟨b, a⟩, fun d m => ?_⟩
    rcases List.mem_cons.mp m with m | m
    · subst m; exact ok.1.1
    · have := b d m; omega

/-- Of a whole batch: what is stored lies in the times that the stored session recorded, and no pause, cancellation or
finish of the trip lies between the last entry of the session and the position, also when the device did not say so. -/
@[rule "B-BR-EMP-432"]
theorem a_pause_of_the_trip_ends_the_recording (j : Journey) (s : Session) (ordered : Ordered s.history)
    (seen : List Int) (fixes : List Fix) (last : ∀ f ∈ fixes, f.minute ≤ (fixes.getLast?.map (·.minute)).getD 0)
    (taken : Segment) (h : take j s seen fixes = some taken) (minute : Int) (coarse : Bool)
    (m : (minute, coarse) ∈ taken.fixes) :
    j.at_ minute = some .inProgress ∧ (∃ e ∈ s.history, e.state = .recording ∧ e.minute ≤ minute) ∧
      ∀ c ∈ j.changes, s.lastMinute ≤ c.minute → c.minute ≤ minute → j.at_ c.minute = some .inProgress := by
  unfold take at h
  split at h
  · simp at h
  rename_i sound
  have sound : j.sound = true := by simpa using sound
  obtain ⟨n, is, e⟩ := Option.map_eq_some_iff.mp h
  subst e
  have after := obey_ordered _ _ _ is ordered
  obtain ⟨⟨f, mf, fm, _⟩, runs, ⟨e, now, rec_⟩, _⟩ :=
    only_positions_inside_the_session_are_stored j sound _ after seen fixes minute coarse m
  have follows : ∀ o ∈ told j s ((fixes.getLast?.map (·.minute)).getD 0 + 1), o.kind = .follow := by
    intro o mo; obtain ⟨_, _, is'⟩ := List.mem_map.mp mo; rw [← is']
  obtain ⟨⟨more, a, b⟩, _⟩ := obey_facts _ _ _ is follows
  have before := List.find?_some now
  simp only [decide_eq_true_eq] at before
  -- The entry in force records, so it is not one of the trip, and none of those is at or before the position.
  have later : ∀ x ∈ more, minute < x.minute := by
    intro x mx
    by_cases le : x.minute ≤ minute
    · exfalso
      rw [a] at now
      unfold inForce at now
      rw [List.find?_append] at now
      cases g : more.find? fun e => decide (e.minute ≤ minute) with
      | none => have := List.find?_eq_none.mp g x mx; simp [le] at this
      | some y =>
        rw [g] at now
        simp only [Option.some_or, Option.some.injEq] at now
        have := (b y (List.mem_of_find?_eq_some g)).1.2
        rw [now, rec_] at this; simp at this
    · omega
  have mine : inForce s.history minute = some e := by
    rw [a] at now
    unfold inForce at now ⊢
    rw [List.find?_append] at now
    have : more.find? (fun e => decide (e.minute ≤ minute)) = none :=
      List.find?_eq_none.mpr fun x mx => by have := later x mx; simp; omega
    rw [this] at now; simpa using now
  refine ⟨runs, ⟨e, List.mem_of_find?_eq_some mine, rec_, before⟩, fun c mc lo hi => ?_⟩
  -- The session records at its last entry, because the position is not before that.
  have recording : s.state = .recording := by
    cases hist : s.history with
    | nil => rw [hist] at mine; simp [inForce] at mine
    | cons x rest =>
      have first : inForce s.history minute = some x := by
        have : x.minute ≤ minute := by
          simp only [Session.lastMinute, hist, List.head?_cons, Option.map_some, Option.getD_some] at lo; omega
        simp [inForce, hist, this]
      rw [first] at mine
      simp only [Option.some.injEq] at mine
      simp [Session.state, hist, mine, rec_]
  by_cases go : j.at_ c.minute = some .inProgress
  · exact go
  exfalso
  have sorted : (told j s ((fixes.getLast?.map (·.minute)).getD 0 + 1)).Pairwise
      fun a b => a.minute.getD 0 ≤ b.minute.getD 0 :=
    List.pairwise_map.mpr (((path_sorted _ _ _ sound).1).filter _)
  have within_ := last f mf
  obtain ⟨more', a', x, mx, le⟩ := obey_hears _ _ _ is recording follows sorted
    { kind := .follow, trip := { running with state := j.at_ c.minute }, minute := some c.minute }
    (List.mem_map.mpr ⟨c, List.mem_filter.mpr ⟨mc, by simp only [Bool.and_eq_true, decide_eq_true_eq]; omega⟩, rfl⟩) go
  have same : more' = more := List.append_cancel_right (a'.symm.trans a)
  rw [same] at mx
  have := later x mx
  simp only [Option.getD_some] at le; omega

/-- An instant is stored at most once for a session. -/
@[rule "B-BR-EMP-433"]
theorem an_instant_is_stored_once (inside : Int → Option Permission) (runs : Int → Bool) (seen : List Int)
    (fixes : List Fix) : (stored inside runs seen fixes).Nodup ∧ ∀ m ∈ stored inside runs seen fixes, m ∉ seen := by
  constructor
  · unfold stored
    induction fixes generalizing seen with
    | nil => simp [admit]
    | cons f rest ih =>
      simp only [admit]
      repeat' split
      all_goals first
        | exact ih _
        | (simp only [List.map_cons, List.nodup_cons]
           refine ⟨fun m => ?_, ih _⟩
           obtain ⟨x, mx, is⟩ := List.mem_map.mp m
           exact ((stored_iff _ _ _ _ _).mp mx).1 (by simp [is]))
  · intro m h
    obtain ⟨x, mx, is⟩ := List.mem_map.mp h
    exact is ▸ ((stored_iff _ _ _ _ _).mp mx).1

/-- Two batches with instants in common leave the session with the same instants, in whatever order they arrive; and a
batch that arrives again stores nothing more. -/
@[rule "B-BR-EMP-433"]
theorem the_order_of_arrival_changes_nothing (inside : Int → Option Permission) (runs : Int → Bool) (seen : List Int)
    (a b : List Fix) (m : Int) :
    let after (seen : List Int) (fixes : List Fix) := stored inside runs seen fixes ++ seen
    (m ∈ after (after seen a) b ↔ m ∈ after (after seen b) a) ∧ (m ∈ after (after seen a) a ↔ m ∈ after seen a) := by
  have is : ∀ (seen : List Int) (fixes : List Fix) (m : Int), m ∈ stored inside runs seen fixes ++ seen ↔
      m ∈ seen ∨ (∃ f ∈ fixes, f.minute = m ∧ f.mock = false) ∧ runs m = true ∧ (inside m).isSome = true := by
    intro seen fixes m
    simp only [List.mem_append, stored, List.mem_map, stored_iff]
    constructor
    · rintro (⟨x, ⟨_, a, b, p, c, _⟩, rfl⟩ | h)
      · exact .inr ⟨a, b, by simp [c]⟩
      · exact .inl h
    · intro h
      by_cases old : m ∈ seen
      · exact .inr old
      · obtain ⟨a, b, c⟩ := h.resolve_left old
        obtain ⟨p, c⟩ := Option.isSome_iff_exists.mp c
        exact .inl ⟨(m, decide (p = .approximate)), ⟨old, a, b, p, c, rfl⟩, rfl⟩
  dsimp only
  simp only [is]
  constructor
  · constructor <;> (rintro ((h | h) | h) <;> simp [h])
  · constructor
    · rintro ((h | h) | h) <;> simp [h]
    · exact .inl

/-! ### The limits of one batch (B-BR-EMP-431) -/

/-- One position as the device sends it: what changed since the one before it. -/
structure Raw where
  offset : Int
  lat : Int := 0
  lon : Int := 0
  accuracy : Int := 5
  speed : Option Int := none
  bearing : Option Int := none
  flags : Int := 0
  deriving DecidableEq

structure Batch where
  sequence : Int := 1
  phone : Bool := true
  /-- The device names its boot, and how long it ran since. -/
  boot : Bool := true
  elapsed : Option Int := some 0
  lat : Int := 0
  lon : Int := 0
  dropped : List Int := [0, 0, 0, 0]
  fixes : List Raw
  deriving DecidableEq

structure Place where
  offset : Int
  lat : Int
  lon : Int
  deriving DecidableEq

def between (low high : Int) (value : Int) : Bool := decide (low ≤ value) && decide (value ≤ high)

def Raw.fits (r : Raw) : Bool :=
  between 0 86400000 r.offset && between 0 10000 r.accuracy && r.speed.all (between 0 100000) &&
    r.bearing.all (between 0 359) && between 0 3 r.flags

def Place.fits (p : Place) : Bool := between (-900000000) 900000000 p.lat && between (-1800000000) 1800000000 p.lon

/-- Each position from the one before it; none when one is not in order or not on the earth. -/
def places (before : Place) : List Raw → Option (List Place)
  | [] => some []
  | r :: rest =>
    let here : Place := ⟨r.offset, before.lat + r.lat, before.lon + r.lon⟩
    if r.fits && here.fits && decide (before.offset < r.offset) then (places here rest).map (here :: ·) else none

/-- `ParseBatch`. -/
def Batch.read (b : Batch) : Option (List Place) :=
  let base : Place := ⟨-1, b.lat, b.lon⟩
  if between 1 2147483647 b.sequence && b.phone && decide (b.boot = b.elapsed.isSome) &&
      b.elapsed.all (between 0 9007199254740992) && base.fits && b.dropped.all (between 0 1000000) &&
      decide (1 ≤ b.fixes.length) && decide (b.fixes.length ≤ 200) then places base b.fixes else none

/-- The differences between the positions, from the first one to the base. -/
def differences (before : Place) : List Place → List (Int × Int × Int)
  | [] => []
  | p :: rest => (p.offset, p.lat - before.lat, p.lon - before.lon) :: differences p rest

theorem places_facts (l : List Raw) (before : Place) (found : List Place) (h : places before l = some found) :
    differences before found = l.map (fun r => (r.offset, r.lat, r.lon)) ∧ (∀ p ∈ found, p.fits = true ∧
      before.offset < p.offset ∧ p.offset ≤ 86400000) ∧ found.Pairwise (fun a b => a.offset < b.offset) ∧
      ∀ r ∈ l, r.fits = true := by
  induction l generalizing before found with
  | nil => simp only [places, Option.some.injEq] at h; subst h; simp [differences]
  | cons r rest ih =>
    simp only [places] at h
    split at h
    case isFalse => simp at h
    rename_i good
    simp only [Bool.and_eq_true, decide_eq_true_eq] at good
    obtain ⟨more, a, is⟩ := Option.map_eq_some_iff.mp h
    subst is
    obtain ⟨b, c, d, e⟩ := ih _ _ a
    have high : r.offset ≤ 86400000 := by
      have := good.1.1; simp only [Raw.fits, between, Bool.and_eq_true, decide_eq_true_eq] at this; omega
    refine ⟨?_, ?_, List.pairwise_cons.mpr ⟨fun x m => (c x m).2.1, d⟩, ?_⟩
    · simp only [differences, b, List.map_cons, List.cons.injEq, Prod.mk.injEq, true_and, and_true]; omega
    · intro p m
      rcases List.mem_cons.mp m with m | m
      · subst m; exact ⟨good.1.2, good.2, high⟩
      · have := c p m; exact ⟨this.1, by have := this.2.1; dsimp only at this; omega, this.2.2⟩
    · intro x m
      rcases List.mem_cons.mp m with m | m
      · subst m; exact good.1.1
      · exact e x m

/-- A batch that is read has 1 to 200 positions, each later than the one before it and within 24 hours of the base, on
the earth and with values inside the limits; the positions are exactly the base and the differences that the device
sent. -/
@[rule "B-BR-EMP-431"]
theorem a_batch_is_bounded_and_exact (b : Batch) (found : List Place) (h : b.read = some found) :
    1 ≤ found.length ∧ found.length ≤ 200 ∧ found.Pairwise (fun a b => a.offset < b.offset) ∧
      (∀ p ∈ found, 0 ≤ p.offset ∧ p.offset ≤ 86400000 ∧ -900000000 ≤ p.lat ∧ p.lat ≤ 900000000 ∧
        -1800000000 ≤ p.lon ∧ p.lon ≤ 1800000000) ∧
      differences ⟨-1, b.lat, b.lon⟩ found = b.fixes.map (fun r => (r.offset, r.lat, r.lon)) ∧
      (∀ r ∈ b.fixes, r.fits = true) ∧ 1 ≤ b.sequence ∧ b.phone = true ∧ (b.boot = true ↔ b.elapsed ≠ none) := by
  simp only [Batch.read] at h
  split at h
  case isFalse => simp at h
  rename_i good
  simp only [Bool.and_eq_true, decide_eq_true_eq, between] at good
  obtain ⟨a, c, d, e⟩ := places_facts _ _ _ h
  have size : ∀ (l : List Place) (x : Place), (differences x l).length = l.length := by
    intro l
    induction l with
    | nil => intro; rfl
    | cons y more ih => intro; simp [differences, ih]
  have same : found.length = b.fixes.length := by
    rw [← size found ⟨-1, b.lat, b.lon⟩, a, List.length_map]
  refine ⟨by omega, by omega, d, fun p m => ?_, a, e, by omega, good.1.1.1.1.1.1.2, ?_⟩
  · obtain ⟨x, y, z⟩ := c p m
    simp only [Place.fits, between, Bool.and_eq_true, decide_eq_true_eq] at x
    dsimp only at y
    omega
  · have := good.1.1.1.1.1.2; rw [this]; cases b.elapsed <;> simp

/-- One position that is wrong refuses the whole batch: nothing of it is read. -/
@[rule "B-BR-EMP-431"]
theorem one_wrong_position_refuses_the_batch (b : Batch) (r : Raw) (m : r ∈ b.fixes) (wrong : r.fits = false) :
    b.read = none := by
  cases h : b.read with
  | none => rfl
  | some found =>
    have := (a_batch_is_bounded_and_exact b found h).2.2.2.2.2.1 r m
    rw [wrong] at this; simp at this

/-! ### Cases for the code -/

def optional (value : Option Int) : Json := match value with | some n => toJson n | none => Json.null

def Journey.json (j : Journey) : Json := Json.mkObj [("start", toJson j.start), ("changes",
  Json.arr (j.changes.map fun c => Json.mkObj [("minute", toJson c.minute), ("to", c.to_.code)]).toArray)]

/-- The orders that made the stored session, without the trip, which was in progress. -/
def brief (o : Order) : Json := Json.mkObj [("kind", o.kind.code), ("permission", o.permission.code),
  ("origin", o.origin.code), ("author", o.author.id), ("visible", o.visible), ("cause", o.cause.code),
  ("minute", optional o.minute)]

def born : Session := ⟨⟨1, 9⟩, ⟨1, 1⟩, ⟨1, 1⟩, [⟨.notStarted, .notStarted, .driver, .absent, 0⟩]⟩

def order (kind : Emp4Session.Kind) (minute : Int) (cause : Cause := .absent) : Order :=
  { kind, minute := some minute, cause, trip := running }

/-- The stored sessions: each a list of orders from its opening at 0. -/
def sessions : List (List Order) :=
  let start := order .start 10
  [[], [start], [start, order .suspend 20 .longStationary],
    [start, order .suspend 20 .longStationary, order .resume 30],
    [{ start with permission := .approximate }], [{ start with permission := .denied }],
    [start, order .interrupt 20 .processStopped], [start, order .reduce 20 .precisionReduced],
    [start, order .end_ 20 .membershipEnded]]

def journeys : List Journey := [{}, { changes := [⟨15, .paused⟩] }, { changes := [⟨15, .paused⟩, ⟨18, .inProgress⟩] },
  { changes := [⟨20, .paused⟩, ⟨40, .inProgress⟩] }, { changes := [⟨15, .paused⟩, ⟨25, .cancelled⟩] },
  { changes := [⟨25, .completed⟩] }, { changes := [⟨15, .paused⟩, ⟨15, .inProgress⟩] }, { changes := [⟨45, .paused⟩] },
  { changes := [⟨15, .paused⟩, ⟨12, .inProgress⟩] }]

def later : List Journey := [{ start := 14, changes := [⟨20, .paused⟩, ⟨26, .completed⟩] },
  { start := 14, changes := [⟨14, .paused⟩, ⟨20, .inProgress⟩, ⟨20, .paused⟩, ⟨26, .cancelled⟩] },
  { start := 14, changes := [⟨13, .paused⟩] }, { start := 14, changes := [⟨14, .completed⟩] }]

def clockCases : Array Json := (journeys ++ later).map (fun j =>
  let minutes : List Int := [-1, 0, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 24, 25, 26, 27, 39, 40, 41, 44, 45, 46,
    90]
  vector (Json.mkObj [("trip", j.json), ("minutes", toJson minutes)])
    (Json.mkObj [("states", toJson (minutes.map fun m => if j.sound = false then "UNAVAILABLE" else match j.at_ m with
        | some s => s.code
        | none => "MALFORMED")),
      ("runs", toJson (minutes.map fun m => j.sound && j.runs m))])) |>.toArray

def operationCase (j : Journey) (before : Option (List Order)) (policy : Policy) (o : Order) : Json :=
  let answer := decide_ j (before.map (Emp4Session.run born)) policy o
  vector (Json.mkObj [("trip", j.json), ("policy", policy.code), ("order", brief o), ("stored", match before with
      | none => Json.null
      | some l => Json.arr (l.map brief).toArray)])
    (Json.mkObj [("result", answer.code), ("history", Json.arr (match answer with
      | .accepted n => (n.history.reverse.map (·.json)).toArray
      | _ => #[]))])

def operationCases : Array Json := Id.run do
  let mut all : Array Json := #[]
  for j in journeys do
    for l in sessions do
      for o in [order .resume 22, order .resume 50, order .interrupt 50 .stoppedByDriver] do
        all := all.push (operationCase j (some l) .optional o)
  for l in sessions do
    for o in [order .start 50, order .suspend 50 .longStationary, order .suspend 50 .tripPaused,
        order .reduce 50 .precisionReduced, order .end_ 50 .membershipEnded, order .end_ 50 .tripCompleted] do
      for j in [{}, { changes := [⟨50, .paused⟩] }] do
        all := all.push (operationCase j (some l) .off o)
  -- The first start, which opens the session.
  for policy in ([.optional, .expected, .off] : List Policy) do
    for j in journeys do
      all := all.push (operationCase j none policy (order .start 16))
  for o in [order .start (-1), order .start 0, { order .start 16 with permission := .denied },
      { order .start 16 with permission := .approximate }, { order .start 16 with visible := false },
      { order .start 16 with origin := .personal }, { order .start 16 with origin := .geofence },
      { order .start 16 with author := ⟨1, 2⟩ }, order .resume 16, order .end_ 16 .membershipEnded] do
    all := all.push (operationCase {} none .expected o)
    all := all.push (operationCase {} (some [order .start 10]) .expected o)
  return all

def takeCase (j : Journey) (orders : List Order) (seen : List Int) (fixes : List Fix) : Json :=
  vector (Json.mkObj [("trip", j.json), ("stored", Json.arr (orders.map brief).toArray), ("seen", toJson seen),
      ("fixes", Json.arr (fixes.map fun f => Json.arr #[toJson f.minute, f.mock, f.coarse]).toArray)])
    (match take j (Emp4Session.run born orders) seen fixes with
      | none => Json.null
      | some s => Json.mkObj [("fixes", Json.arr (s.fixes.map fun (m, c) => Json.arr #[toJson m, c]).toArray),
          ("duplicates", s.duplicates), ("outside", s.outside), ("mock", s.mock)])

def takeCases : Array Json := Id.run do
  let mut all : Array Json := #[]
  let minutes : List Int := [9, 10, 11, 14, 15, 16, 19, 20, 21, 24, 25, 26, 29, 30, 31, 39, 40, 41, 46]
  let whole : List Fix := minutes.map ({ minute := · })
  let odd := whole.map fun f => { f with mock := f.minute % 5 = 1, coarse := f.minute % 2 = 0 }
  for j in journeys do
    for l in sessions do
      all := all.push (takeCase j l [] whole)
  let two := [order .start 10, order .suspend 20 .longStationary, order .resume 30, order .reduce 40 .precisionReduced]
  for j in journeys do
    all := all.push (takeCase j two [10, 31, 41] odd)
  for seen in ([[], [12], [12, 13], [11, 12, 13, 14], [90]] : List (List Int)) do
    all := all.push (takeCase {} [order .start 10] seen [⟨12, false, false⟩, ⟨13, false, true⟩])
    all := all.push (takeCase {} [order .start 10] seen [⟨12, true, false⟩, ⟨13, true, true⟩])
    all := all.push (takeCase {} [order .start 10] seen [⟨12, false, false⟩, ⟨12, false, true⟩, ⟨13, false, false⟩])
  all := all.push (takeCase { start := 12 } [order .start 10] [] (whole.take 6))
  return all

def Raw.json (r : Raw) : Json := Json.arr #[toJson r.offset, toJson r.lat, toJson r.lon, toJson r.accuracy,
  optional r.speed, optional r.bearing, toJson r.flags]

def Batch.json (b : Batch) : Json := Json.mkObj [("sequence", toJson b.sequence), ("phone", b.phone), ("boot", b.boot),
  ("elapsed", optional b.elapsed), ("lat", toJson b.lat), ("lon", toJson b.lon), ("dropped", toJson b.dropped),
  ("fixes", Json.arr (b.fixes.map Raw.json).toArray)]

def limitCases : Array Json := Id.run do
  let one : Raw := { offset := 0 }
  let good : Batch := { fixes := [one, { offset := 5, lat := 7, lon := -3 }] }
  let many (n : Nat) : List Raw := (List.range n).map fun (i : Nat) => { offset := i, lat := 1 }
  let only (r : Raw) : Batch := { good with fixes := [r] }
  let mut all : List Batch := [good, { good with fixes := [] }, { good with fixes := many 199 },
    { good with fixes := many 200 }, { good with fixes := many 201 }, { good with phone := false },
    { good with boot := false }, { good with boot := false, elapsed := none }, { good with elapsed := none }]
  for sequence in ([-1, 0, 1, 2147483647, 2147483648] : List Int) do all := all ++ [{ good with sequence }]
  for e in ([-1, 0, 9007199254740992, 9007199254740993] : List Int) do all := all ++ [{ good with elapsed := some e }]
  for offset in ([-1, 0, 1, 86399999, 86400000, 86400001] : List Int) do all := all ++ [only { offset }]
  for second in ([4, 5, 6] : List Int) do
    all := all ++ [{ good with fixes := [{ offset := 5 }, { offset := second }] }]
  for accuracy in ([-1, 0, 10000, 10001] : List Int) do all := all ++ [only { offset := 0, accuracy }]
  for v in ([-1, 0, 100000, 100001] : List Int) do all := all ++ [only { offset := 0, speed := some v }]
  for v in ([-1, 0, 359, 360] : List Int) do all := all ++ [only { offset := 0, bearing := some v }]
  for flags in ([-1, 0, 1, 2, 3, 4] : List Int) do all := all ++ [only { offset := 0, flags }]
  for v in ([-1, 1000000, 1000001] : List Int) do
    all := all ++ (List.range 4).map fun i =>
      { good with dropped := (List.range 4).map fun k => if k = i then v else 0 }
  -- The base and each position stay on the earth; the way between them may be long.
  for (base, step) in ([(900000000, 0), (900000001, 0), (900000000, 1), (900000000, -1), (-900000000, 0),
      (-900000001, 0), (-900000000, -1), (-900000000, 1800000000), (900000000, -1800000000),
      (900000000, -1800000001)] : List (Int × Int)) do
    all := all ++ [{ good with lat := base, fixes := [{ offset := 0, lat := step }] },
      { good with lon := 2 * base, fixes := [{ offset := 0, lon := 2 * step }] },
      { good with lon := base, fixes := [{ offset := 0, lon := step }, { offset := 1, lon := step }] }]
  return (all.map fun b => vector b.json (match b.read with
    | none => Json.null
    | some l => Json.arr (l.map fun p => Json.arr #[toJson p.offset, toJson p.lat, toJson p.lon]).toArray)).toArray

def vectors : List Vectors :=
  [⟨"emp4/trip-clock", ["B-BR-EMP-429", "B-BR-EMP-432"], clockCases⟩,
   ⟨"emp4/session-operation", ["B-BR-EMP-429"], operationCases⟩,
   ⟨"emp4/batch-positions", ["B-BR-EMP-432", "B-BR-EMP-433"], takeCases⟩,
   ⟨"emp4/batch-limits", ["B-BR-EMP-431"], limitCases⟩]

end Abastevo.Emp4Batch

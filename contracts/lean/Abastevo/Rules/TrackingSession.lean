import Abastevo.Rules.Emp4Batch
import Abastevo.Rules.Emp5Interruption

/-! What the module document says of the session that records a trip (`docs/enterprise/modules/gps-navigation.md`,
BR-GPS-001, 002, 004 to 006, 008 to 011 and 014). The session is the one of `Emp4Session`, whose cases run on the
server and on the phone; here are the statements of the document over whole lives of a session, in any order. -/

namespace Abastevo.TrackingSession

open Emp4Session
open Emp5Interruption (Tap only_a_tap_brings_the_recording_back same_owner)

theorem owner_of_a_life (s : Session) (orders : List Order) :
    (run s orders).owner = s.owner ∧ (run s orders).trip = s.trip := by
  induction orders generalizing s with
  | nil => exact ⟨rfl, rfl⟩
  | cons o rest ih =>
    obtain ⟨a, b⟩ := ih (step s o)
    obtain ⟨c, d⟩ := same_owner s o
    exact ⟨a.trans c, b.trans d⟩

/-- A session that was opened and collects positions is of a trip of its company that is in progress now, and records
now. A trip that only waits, is paused, ended or was cancelled feeds nothing, whatever was asked of the session. -/
@[rule "BR-GPS-001"]
theorem positions_are_collected_only_for_a_trip_in_progress (o : Opening) (s : Session) (orders : List Order)
    (now : Facts) (opened : o.open_ = .ok s)
    (state : now.state ≠ some .inProgress ∨ (run s orders).state ≠ .recording) :
    collecting (run s orders) now = none ∧ (run s orders).trip = o.trip.ref ∧
      (run s orders).trip.organization = o.organization := by
  obtain ⟨_, _, _, _, _, trip, company, _⟩ := a_session_opens_for_the_driver_of_a_running_trip o s opened
  have same := (owner_of_a_life s orders).2
  refine ⟨?_, by rw [same, trip], by rw [same, company]⟩
  unfold collecting
  split
  · rename_i all; rcases state with no | no
    · exact absurd all.1 no
    · exact absurd all.2.2 no
  · rfl

/-- Of a batch of the phone, the server keeps no position of a moment in which the trip was not in progress or the
session did not record, in whatever order the batches come. -/
@[rule "BR-GPS-001" "BR-GPS-022"]
theorem the_company_keeps_no_position_of_another_moment (j : Emp4Batch.Journey) (sound : j.sound = true)
    (history : List Entry) (ordered : Ordered history) (seen : List Int) (fixes : List Emp4Batch.Fix) (minute : Int)
    (wrong : j.at_ minute ≠ some .inProgress ∨ ∀ p ∈ periods history, ¬p.holds minute) :
    minute ∉ Emp4Batch.stored (Emp4Batch.periodOf · (periods history)) j.runs seen fixes := by
  intro m
  obtain ⟨⟨m', coarse⟩, inside, is⟩ := List.mem_map.mp m
  simp only at is; subst is
  obtain ⟨_, runs, _, p, mp, holds, _⟩ :=
    Emp4Batch.only_positions_inside_the_session_are_stored j sound history ordered seen fixes m' coarse inside
  rcases wrong with w | w
  · exact w runs
  · exact w p mp holds

/-- The first recording of a session, whatever came before it, was begun by a tap of the driver on the screen of the
trip. Orders of a boot, a worker, a message, a fence, a server or the trip itself, in any number, begin none. -/
@[rule "BR-GPS-002"]
theorem nothing_but_the_driver_begins_a_recording (o : Opening) (s : Session) (orders : List Order)
    (opened : o.open_ = .ok s) (nobody : ∀ x ∈ orders, x.origin ≠ .screen ∨ x.author ≠ o.trip.driver) :
    (run s orders).state ≠ .recording ∧ ∀ f, collecting (run s orders) f = none := by
  obtain ⟨_, mine, _, _, _, _, _, owner, _, begins, _⟩ := a_session_opens_for_the_driver_of_a_running_trip o s opened
  have still : (run s orders).state ≠ .recording := by
    intro now
    obtain ⟨x, m, _, screen, author, _⟩ :=
      only_a_tap_brings_the_recording_back s orders (by simp [begins]) now
    rcases nobody x m with no | no
    · exact no screen
    · exact no (by rw [author, owner, mine])
  exact ⟨still, fun f => by simp [collecting, still]⟩

/-- While the notification cannot be shown nothing records: the attempt of the driver is written down with that reason,
the session stays where it was, and a later recording needs a tap with a notification that is seen. -/
@[rule "BR-GPS-004"]
theorem without_a_visible_notification_nothing_records (s n : Session) (o : Order)
    (kind : o.kind = .start ∨ o.kind = .resume) (given : o.permission ≠ .denied) (hidden : o.visible = false)
    (h : apply s o = .ok n) (still : s.state ≠ .recording) :
    (∃ e, n.history = e :: s.history ∧ e.cause = .notificationBlocked ∧ e.state = s.state) ∧
      ∀ orders, (run n orders).state = .recording → ∃ x ∈ orders, x.visible = true ∧ Tap n x := by
  obtain ⟨state, e, new, _, cause⟩ := a_refused_permission_is_written_down s n o kind h (.inr hidden)
  refine ⟨⟨e, new, by simpa [given] using cause, ?_⟩, fun orders now => ?_⟩
  · have : n.state = e.state := by simp [Session.state, new]
    rw [← this, state]
  · obtain ⟨x, m, tap⟩ := only_a_tap_brings_the_recording_back n orders (by rw [state]; exact still) now
    exact ⟨x, m, tap.2.2.2.2.2.2.1, tap⟩

/-- To tell the session that its trip is running, is paused, was finished or was cancelled is never refused: not by the
permission, not by the notification, not by the state in which the session is. So the trip never waits for it. -/
@[rule "BR-GPS-005"]
theorem the_trip_is_never_held_by_its_session (s : Session) (o : Order) (minute : Int) (state : MoneyTrip.State)
    (kind : o.kind = .follow) (at_ : o.minute = some minute) (late : s.lastMinute ≤ minute)
    (live : o.trip.state = some state)
    (started : state = .inProgress ∨ state = .paused ∨ state = .completed ∨ state = .cancelled)
    (mine : s.ref.id ≠ 0 ∧ s.ref.organization = o.organization) (his : o.trip.ref = s.trip)
    (trip : s.trip.id ≠ 0 ∧ s.trip.organization = o.organization)
    (driver : o.trip.driver.id ≠ 0 ∧ o.trip.driver.organization = o.organization) :
    ∃ n, apply s o = .ok n ∧ n.owner = s.owner ∧
      (state = .completed ∨ state = .cancelled → n.state = .ended) := by
  have free : refuse s o = none := by
    unfold refuse
    simp only [kind, first_none]
    intro x m
    simp only [Facts.checks, Ref.checks, his, live, at_, List.cons_append, List.nil_append, List.mem_cons,
      List.not_mem_nil, or_false] at m
    rcases m with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl
    · simp [mine.1]
    · simp [mine.2]
    · simp [trip.1]
    · simp [trip.2]
    · simp [driver.1]
    · simp [driver.2]
    · simp
    · simp
    · simp
    · rcases started with e | e | e | e <;> simp [e]
    · have small : ∀ e : Entry, entry s o = some e → e.minute = minute := by
        intro e is
        simp only [entry, kind, at_, live] at is
        repeat' split at is
        all_goals simp at is
        all_goals exact is ▸ rfl
      cases is : entry s o with
      | none => rfl
      | some e => simp only [Option.any_some, decide_eq_false_iff_not]; have := small e is; omega
  have ok : apply s o = .ok { s with history := (entry s o).toList ++ s.history } := by simp [apply, free]
  refine ⟨_, ok, rfl, fun over => ?_⟩
  exact ((following_the_trip_never_blocks_and_never_records s o kind).2 _ ok).2.1 (by simpa [live] using over)

/-- A session exists only while the company records, as a choice or as something that it expects. With tracking off or
with no policy that was read, no request opens one. The supervisor list of trips without a recording in
BR-GPS-006 is covered by a separate integration test and is outside this theorem. -/
theorem a_session_needs_a_company_that_records (o : Opening) :
    (∀ s, o.open_ = .ok s → o.policy = .optional ∨ o.policy = .expected) ∧
      (o.policy = .off ∨ o.policy = .absent → ∃ r, o.open_ = .error r) := by
  have needs : ∀ s, o.open_ = .ok s → o.policy = .optional ∨ o.policy = .expected := by
    intro s ok
    have on := (a_session_opens_for_the_driver_of_a_running_trip o s ok).2.2.2.1
    have free : o.refuse = none := by
      cases r : o.refuse with
      | none => rfl
      | some x => simp [Opening.open_, r] at ok
    have := (first_none _).mp free (decide (o.policy = .absent), .invalid) (by simp)
    cases p : o.policy <;> simp_all
  refine ⟨needs, fun no => ?_⟩
  cases h : o.open_ with
  | error r => exact ⟨r, rfl⟩
  | ok s => rcases needs s h with p | p <;> rcases no with q | q <;> simp [p] at q

/-- Every change of the session is one new line of its history with the new state, the instant of the order and who did
it, and it has a reason except when the driver begins to record. What changes nothing in the history changes no
state. -/
@[rule "BR-GPS-008"]
theorem every_change_of_the_session_is_written_down (s : Session) (o : Order) (changed : (step s o).state ≠ s.state) :
    ∃ e, (step s o).history = e :: s.history ∧ e.state = (step s o).state ∧ e.minute = o.minute.getD 0 ∧
      (e.cause = .absent → e.actor = .driver ∧ e.state = .recording) := by
  unfold step at changed ⊢
  cases h : apply s o with
  | error r => simp [h] at changed
  | ok n =>
    simp only [h] at changed ⊢
    have new := (apply_ok h).2
    cases is : entry s o with
    | none => rw [new, is] at changed; exact absurd rfl changed
    | some e =>
      rw [is] at new
      refine ⟨e, by rw [new]; rfl, by simp [new, Session.state], ?_, ?_⟩
      · unfold entry at is
        repeat' split at is
        all_goals first
          | (simp at is; done)
          | (simp only [Option.some.injEq] at is; subst is; rfl)
          | (obtain ⟨r, _, rfl⟩ := Option.map_eq_some_iff.mp is; rfl)
      · intro silent
        unfold entry at is
        repeat' split at is
        all_goals first
          | (simp at is; done)
          | (simp only [Option.some.injEq] at is; subst is; simp at silent; done)
          | (simp only [Option.some.injEq] at is; subst is; exact ⟨rfl, rfl⟩)
          | (obtain ⟨r, known, rfl⟩ := Option.map_eq_some_iff.mp is
             simp only at silent
             simp [silent, Cause.rule] at known)

/-- The sessions that a trip gets when its requests are served one after the other. -/
def served (existing : Option (Ref × Ref)) : List Opening → List Session
  | [] => []
  | o :: rest => match ({ o with existing } : Opening).open_ with
    | .ok s => s :: served (some (s.ref, s.trip)) rest
    | .error _ => served existing rest

/-- However often a session is asked for one trip, by whomever and in whatever state, the trip gets one at the most;
once it has one, open or ended, every other request is refused. -/
@[rule "BR-GPS-008"]
theorem a_trip_never_has_two_sessions (requests : List Opening) :
    (served none requests).length ≤ 1 ∧ ∀ x, served (some x) requests = [] := by
  have shut : ∀ (requests : List Opening) x, served (some x) requests = [] := by
    intro requests
    induction requests with
    | nil => intro x; rfl
    | cons o rest ih =>
      intro x
      simp only [served]
      split
      · rename_i s ok; exact absurd ok (a_trip_has_one_session { o with existing := some x } x rfl s)
      · exact ih x
  refine ⟨?_, shut requests⟩
  induction requests with
  | nil => simp [served]
  | cons o rest ih =>
    simp only [served]
    split
    · simp [shut rest]
    · exact ih

/-- The pause of the trip suspends the recording and nothing is collected until the driver resumes it by a tap on the
screen while the trip is in progress again: no other order brings it back. -/
@[rule "BR-GPS-009"]
theorem a_pause_holds_until_the_driver_resumes (s n : Session) (o : Order) (orders : List Order)
    (kind : o.kind = .follow) (paused : o.trip.state = some .paused) (h : apply s o = .ok n)
    (was : s.state = .recording) :
    n.state = .suspended ∧ (∀ f, collecting n f = none) ∧
      ((∀ f, collecting (run n orders) f = none) ∨ ∃ x ∈ orders, Tap n x ∧ x.trip.state = some .inProgress) := by
  have state : n.state = .suspended := by
    rw [state_after h]; simp [entry, kind, paused, was]
  refine ⟨state, fun f => by simp [collecting, state], ?_⟩
  by_cases now : (run n orders).state = .recording
  · obtain ⟨x, m, tap⟩ := only_a_tap_brings_the_recording_back n orders (by simp [state]) now
    exact .inr ⟨x, m, tap, tap.2.2.2.2.1⟩
  · exact .inl fun f => by simp [collecting, now]

/-- After the trip was finished or cancelled the session is over and nothing is collected any more: neither the driver
nor anybody else brings it back, and its history stays as it is. -/
@[rule "BR-GPS-010"]
theorem the_end_of_the_trip_ends_the_collection (s n : Session) (o : Order) (orders : List Order) (f : Facts)
    (kind : o.kind = .follow) (over : o.trip.state = some .completed ∨ o.trip.state = some .cancelled)
    (h : apply s o = .ok n) : n.state = .ended ∧ run n orders = n ∧ collecting (run n orders) f = none := by
  have ended := ((following_the_trip_never_blocks_and_never_records s o kind).2 n h).2.1 over
  have same := an_ended_session_never_returns n orders ended
  exact ⟨ended, same, by rw [same]; simp [collecting, ended]⟩

/-- A restart of the phone, a stop of the app, a lost permission or a hidden notification leaves the session
interrupted with that reason in its history, and only a tap of the driver on the screen records again. -/
@[rule "BR-GPS-011"]
theorem an_interrupted_session_waits_for_the_driver (s n : Session) (o : Order) (orders : List Order)
    (kind : o.kind = .interrupt) (h : apply s o = .ok n) :
    n.state = .interrupted ∧ (∃ e, n.history = e :: s.history ∧ e.cause = o.cause ∧ e.state = .interrupted) ∧
      ((run n orders).state = .recording → ∃ x ∈ orders, Tap n x) := by
  obtain ⟨r, known, same, state, _⟩ := a_reason_belongs_to_its_command s n o (by simp [kind]) h
  have to_ : r.to_ = .interrupted := by
    rw [kind] at same
    cases c : o.cause <;> simp [c, Cause.rule] at known <;> subst known <;> simp at same ⊢
  have new := (apply_ok h).2
  have line : entry s o = some ⟨r.to_, o.cause, r.actor, .absent, o.minute.getD 0⟩ := by simp [entry, kind, known]
  exact ⟨by rw [state, to_], ⟨_, by rw [new, line]; rfl, rfl, to_⟩,
    only_a_tap_brings_the_recording_back n orders (by rw [state, to_]; simp)⟩

/-- A session belongs to who opened it for its whole life. What another member asks is refused and leaves no trace, and
when the trip has another driver nothing more is collected by it. -/
@[rule "BR-GPS-014"]
theorem a_session_is_never_of_another_person (o : Opening) (s : Session) (orders : List Order)
    (opened : o.open_ = .ok s) :
    (run s orders).owner = o.author ∧ (run s orders).owner = o.trip.driver ∧
      (∀ x : Order, x.author ≠ o.author → x.kind = .start ∨ x.kind = .resume →
        step (run s orders) x = run s orders) ∧
      ∀ f : Facts, f.driver ≠ o.author → collecting (run s orders) f = none := by
  obtain ⟨_, mine, _, _, _, _, _, owner, _⟩ := a_session_opens_for_the_driver_of_a_running_trip o s opened
  have is : (run s orders).owner = o.author := by rw [(owner_of_a_life s orders).1, owner]
  refine ⟨is, is.trans mine, fun x other begins => ?_, fun f no => ?_⟩
  · unfold step
    cases h : apply (run s orders) x with
    | error _ => rfl
    | ok n =>
      exfalso
      have free := (apply_ok h).1
      unfold refuse at free
      have := (first_none _).mp free
        (decide (x.author ≠ (run s orders).owner) || decide (x.trip.driver ≠ (run s orders).owner), .forbidden) (by
          rcases begins with k | k <;> simp [k])
      simp only [ne_eq, Bool.or_eq_false_iff, decide_eq_false_iff_not, Decidable.not_not] at this
      exact other (this.1.trans is)
  · unfold collecting
    split
    · rename_i all; exact absurd (all.2.1.trans is) no
    · rfl

def vectors : List Vectors := []

end Abastevo.TrackingSession

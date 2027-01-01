import Abastevo.Rules.Emp3Logbook
import Abastevo.Rules.Emp3Review

/-! What the closure of a trip by a supervisor leaves behind: no distance, no part in the review, and what the driver
sends later (`docs/enterprise/contract.md`, B-BR-EMP-400, 401 and 402). The commands of the trip are the ones of
`Emp3Trip`, its logbook of `Emp3Logbook` and its review of `Emp3Review`; their cases hold the code. -/

namespace Abastevo.Emp4Closure

open Emp3Trip
open MoneyTrip (Reading Ending Usage usage)

/-- How a trip ended, as `Trip.MeterUsage` reads it. `arrival` is the reading of the finish, if one was made. -/
def ending (t : Trip) (arrival : Option Reading) : Ending :=
  if Emp3Logbook.Trip.closed t then .closed
  else match t.state with
    | .completed => .finished arrival
    | .cancelled => .cancelled
    | _ => .running

theorem closed_after (t u : Trip) (o : Order) (kind : o.kind = .close) (h : apply t o = .ok u) (later : List Order) :
    run u later = u ∧ Emp3Logbook.Trip.closed u = true ∧ u.state = .completed ∧ u.endedAt = t.endedAt := by
  obtain ⟨state, _, ended, _, _, facts⟩ := a_closure_completes_the_trip_and_invents_nothing t u o kind h
  refine ⟨a_finished_trip_takes_nothing u later (by rw [state]; rfl), ?_, state, ended⟩
  simp [Emp3Logbook.Trip.closed, facts]

/-- A trip that a supervisor closed never shows a distance, whatever reading it started with and whatever arrives after
the closure, also a finish with a good reading. No instant of an end is made up either. -/
@[rule "B-BR-EMP-400"]
theorem a_closed_trip_never_shows_a_distance (t u : Trip) (o : Order) (kind : o.kind = .close)
    (h : apply t o = .ok u) (later : List Order) (departure arrival : Option Reading) (delta : Nat) :
    usage departure (ending (run u later) arrival) ≠ .measured delta ∧ (run u later).endedAt = t.endedAt := by
  obtain ⟨same, closed, _, ended⟩ := closed_after t u o kind h later
  rw [same]
  refine ⟨fun m => ?_, ended⟩
  obtain ⟨_, _, _, e⟩ := (MoneyTrip.a_trip_never_invents_its_distance _ _ _).mp m
  simp [ending, closed] at e

/-- Who closes a trip is neither its author, nor who answers for it, nor its driver. -/
@[rule "B-BR-EMP-401"]
theorem who_closes_is_not_of_the_trip (t u : Trip) (o : Order) (kind : o.kind = .close) (h : apply t o = .ok u) :
    o.author.id ≠ t.author ∧ o.author.id ≠ t.responsible ∧ o.employee.id ≠ t.driver := by
  obtain ⟨_, _, _, _, _, _, a, b, c, _⟩ := (nobody_closes_the_own_trip t o kind).mp ((apply_ok t u o).mp h).1
  exact ⟨a, b, c⟩

/-- Who closed the trip decides none of its revisions, whatever happened to the review before: one identity in common
with the closing person is enough to be refused. -/
@[rule "B-BR-EMP-401"]
theorem who_closed_never_decides_a_revision (p : Emp3Review.People) (r : Emp3Review.Review)
    (acts : List Emp3Review.Act) (closer actor : AccessReview.Person) (key : Nat) (v : Emp3Review.Verdict)
    (expected : Nat) (reason locked : Bool) (part : closer ∈ p.others) (mine : key ∈ actor) (theirs : key ∈ closer) :
    ∀ n, Emp3Review.apply p (Emp3Review.run p r acts) actor (.decide_ v expected reason locked) ≠ .ok n := by
  intro n ok
  exact Emp3Review.nobody_who_took_part_decides p _ n actor closer key v expected reason locked ok
    (by simp [Emp3Review.Review.parties, part]) mine theirs

/-- After the closure the trip takes nothing more: the finish of the driver finds a trip that is over, and an event
waits for a person whatever hour it declares, because the closure has no hour to compare with. -/
@[rule "B-BR-EMP-402"]
theorem what_comes_after_a_closure_waits (t u : Trip) (o finish : Order) (kind : o.kind = .close)
    (h : apply t o = .ok u) (isFinish : finish.kind = .finish) (whole : finish.complete u.organization)
    (mine : finish.author.id = u.responsible) (e : Emp3Logbook.Event) (minute : Int)
    (complete : e.complete u.organization minute) (his : e.author.id = u.responsibleAt minute)
    (started : u.startedAt ≤ minute) :
    refuse u finish = some ⟨.transition, []⟩ ∧ run u [finish] = u ∧
      Emp3Logbook.receive (Emp3Logbook.log u e) = .held := by
  obtain ⟨same, closed, state, _⟩ := closed_after t u o kind h [finish]
  refine ⟨?_, same, Emp3Logbook.after_a_closure_every_event_waits u e minute complete his started closed⟩
  obtain ⟨a, b, c, d, parts⟩ := whole
  rw [refuse_own u finish (by simp [isFinish, Kind.own]), refuseCommand, ite_eq_right (by simp [a]), ite_eq_right b,
    ite_eq_right (by simp [c]), ite_eq_right d, ite_eq_right (by simp [parts])]
  simp [mine, state, MoneyTrip.State.terminal]

/-- When the finish came first, the closure is refused and the finish stays as it was written. -/
@[rule "B-BR-EMP-402"]
theorem a_finished_trip_is_never_closed (t u : Trip) (finish close : Order) (isFinish : finish.kind = .finish)
    (h : apply t finish = .ok u) : refuse u { close with kind := .close } ≠ none ∧
      run u [{ close with kind := .close }] = u := by
  have over : u.state.terminal = true := by
    obtain ⟨free, new⟩ := (apply_ok t u finish).mp h
    have := (a_command_needs_the_responsible_member_and_the_current_revision t finish
      (by simp [isFinish, Kind.own]) free).2.2.2.2.2
    rw [new]
    rw [isFinish] at this
    cases s : t.state <;> simp [s, moved, MoneyTrip.next, MoneyTrip.State.terminal] at this <;>
      rw [← this] <;> rfl
  refine ⟨fun free => ?_, a_finished_trip_takes_nothing u _ over⟩
  obtain ⟨_, _, _, _, _, _, _, _, _, open_⟩ := (nobody_closes_the_own_trip u _ rfl).mp free
  rcases open_ with s | s <;> simp [s, MoneyTrip.State.terminal] at over

/-- The cases of the three models that these theorems join are written by their own files. -/
def vectors : List Vectors := []

end Abastevo.Emp4Closure

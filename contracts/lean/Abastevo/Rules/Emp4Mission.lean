import Abastevo.Rules.Emp3Mission
import Abastevo.Rules.MoneyFleetUse

/-! The mission that a trip executes, and the reservation of its vehicle (`docs/enterprise/contract.md`, B-BR-EMP-412,
413 and 414). The table of the states is the one of `Emp3Mission`; an identity is 0 when it is absent. -/

namespace Abastevo.Emp4Mission

open Lean (Json toJson)
open Emp3Mission (State Command table)
open MoneyFleetUse (Booking Step Reservation)

/-! ### Which mission a start may name (B-BR-EMP-412) -/

/-- What the server reads of the named mission when the start arrives. -/
structure Named where
  state : State
  linked : Bool := false
  member : Nat := 0
  employee : Nat := 0
  vehicle : Nat := 0
  deriving DecidableEq

structure Start where
  author : Nat
  driver : Nat
  vehicle : Nat
  deriving DecidableEq

/-- `MissionEligible`. -/
def eligible (m : Named) (s : Start) : Bool :=
  decide (m.state = .accepted) && !m.linked && decide (m.member ≠ 0) && decide (m.member = s.author) &&
    decide (m.employee = s.driver) && (decide (m.vehicle = 0) || decide (m.vehicle = s.vehicle))

/-- An eligible start links the mission and puts it in progress; any other start leaves it alone. -/
def receive (m : Named) (s : Start) : Named × Bool :=
  if eligible m s then ({ m with linked := true, state := .inProgress }, true) else (m, false)

def receiveAll (m : Named) : List Start → List Bool
  | [] => []
  | s :: rest => (receive m s).2 :: receiveAll (receive m s).1 rest

/-- Only the member who accepted starts the mission, as its driver and with its vehicle. -/
@[rule "B-BR-EMP-412"]
theorem only_the_assignee_starts_an_accepted_mission (m : Named) (s : Start) (h : eligible m s = true) :
    m.state = .accepted ∧ m.linked = false ∧ s.author ≠ 0 ∧ s.author = m.member ∧ s.driver = m.employee ∧
      (m.vehicle ≠ 0 → s.vehicle = m.vehicle) := by
  simp only [eligible, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, Bool.not_eq_true'] at h
  obtain ⟨⟨⟨⟨⟨a, b⟩, c⟩, d⟩, e⟩, f⟩ := h
  refine ⟨a, b, by rw [← d]; exact c, d.symm, e.symm, fun n => ?_⟩
  rcases f with f | f
  · exact absurd f n
  · exact f.symm

/-- However many starts name one mission, and in whatever order they arrive, one trip at most executes it. -/
@[rule "B-BR-EMP-412"]
theorem one_mission_is_executed_by_one_trip (m : Named) (starts : List Start) :
    (receiveAll m starts).count true ≤ 1 := by
  have done (l : List Start) (x : Named) (linked : x.linked = true) : (receiveAll x l).count true = 0 := by
    induction l with
    | nil => rfl
    | cons s rest ih =>
      have : receive x s = (x, false) := by simp [receive, eligible, linked]
      simp [receiveAll, this, ih]
  induction starts with
  | nil => simp [receiveAll]
  | cons s rest ih =>
    by_cases e : eligible m s = true
    · have : receive m s = ({ m with linked := true, state := .inProgress }, true) := by simp [receive, e]
      simp only [receiveAll, this, List.count_cons_self]
      rw [done rest _ rfl]; omega
    · have : receive m s = (m, false) := by simp [receive, e]
      simp only [receiveAll, this]; simpa using ih

/-! ### The mission follows its trip (B-BR-EMP-413) -/

/-- A command that the table refuses changes nothing. -/
def step (s : State) (c : Command) : State := (table s c).getD s
def run (s : State) (commands : List Command) : State := commands.foldl step s

theorem run_append (s : State) (a b : List Command) : run s (a ++ b) = run (run s a) b := List.foldl_append ..

/-- A mission is completed only by the end of the trip that it was started with: it was accepted, then its trip started
and then its trip ended. No order of a planner or of a driver takes a shorter way. -/
@[rule "B-BR-EMP-413"]
theorem a_mission_completes_only_through_its_trip (s : State) (commands : List Command)
    (new : s ≠ .completed ∧ s ≠ .inProgress) (h : run s commands = .completed) :
    ∃ before between after, commands = before ++ .start :: between ++ .complete :: after ∧
      run s before = .accepted ∧ run s (before ++ .start :: between) = .inProgress := by
  have finish : ∀ (l : List Command), run .inProgress l = .completed →
      ∃ between after, l = between ++ .complete :: after ∧ run .inProgress between = .inProgress := by
    intro l
    induction l with
    | nil => intro x; simp [run] at x
    | cons c rest ih =>
      intro x
      by_cases end_ : c = .complete
      · exact ⟨[], rest, by rw [end_]; rfl, rfl⟩
      by_cases stop : c = .cancel
      · exfalso
        have stay : ∀ l, run .cancelled l = .cancelled := by
          intro l; induction l with
          | nil => rfl
          | cons d more ih => cases d <;> exact ih
        have : run .inProgress (c :: rest) = run .cancelled rest := by rw [stop]; rfl
        rw [this, stay] at x; simp at x
      have waits : step .inProgress c = .inProgress := by cases c <;> simp_all [step, table]
      have same (l : List Command) : run .inProgress (c :: l) = run .inProgress l := by
        show run (step .inProgress c) l = _; rw [waits]
      rw [same] at x
      obtain ⟨b, a, e, r⟩ := ih x
      exact ⟨c :: b, a, by rw [e]; rfl, by rw [same]; exact r⟩
  induction commands generalizing s with
  | nil => exact absurd h new.1
  | cons c rest ih =>
    have next : run s (c :: rest) = run (step s c) rest := rfl
    rw [next] at h
    by_cases starts : step s c = .inProgress
    · have : s = .accepted ∧ c = .start := by
        cases s <;> cases c <;> simp [step, table] at starts new ⊢
      obtain ⟨rfl, rfl⟩ := this
      rw [starts] at h
      obtain ⟨b, a, e, r⟩ := finish rest h
      exact ⟨[], b, a, by simp [e], rfl, r⟩
    · have open_ : step s c ≠ .completed := by
        intro x; cases s <;> cases c <;> simp [step, table] at x new
      obtain ⟨x, y, z, e, r, t⟩ := ih (step s c) ⟨open_, starts⟩ h
      exact ⟨c :: x, y, z, by simp [e], r, t⟩

/-- While the trip runs only its end or a cancellation moves the mission. What a cancelled mission receives later, also
the end of its trip, changes nothing. -/
@[rule "B-BR-EMP-413"]
theorem a_mission_in_progress_waits_for_its_trip (c : Command) (commands : List Command) :
    (c ≠ .complete → c ≠ .cancel → run .inProgress [c] = .inProgress) ∧
      run (step .inProgress .cancel) commands = .cancelled := by
  constructor
  · intro a b; cases c <;> simp_all [run, step, table]
  · show run .cancelled commands = _
    induction commands with
    | nil => rfl
    | cons d more ih => cases d <;> exact ih

/-! ### The reservation of the vehicle (B-BR-EMP-414) -/

structure Mission where
  state : State
  revision : Nat
  vehicle : Nat := 0
  deriving DecidableEq

inductive Refusal | invalid | conflict | transition
  deriving DecidableEq

def Refusal.code : Refusal → String
  | invalid => "INVALID" | conflict => "CONFLICT" | transition => "INVALID_TRANSITION"

/-- `Mission.Reserve`. -/
def reserve (m : Mission) (expected : Int) : Except Refusal Mission :=
  if expected < 1 then .error .invalid
  else if expected ≠ m.revision then .error .conflict
  else if m.state.terminal = true ∨ m.state = .draft ∨ m.state = .inProgress then .error .transition
  else if m.vehicle = 0 then .error .invalid
  else .ok { m with revision := m.revision + 1 }

/-- A vehicle is asked for a mission that was planned and has not started, at the revision that the planner saw. The
mission stays as it was, one revision later, so the same order does not pass twice. -/
@[rule "B-BR-EMP-414"]
theorem a_reservation_is_asked_once_for_a_mission_that_waits (m n : Mission) (expected : Int)
    (h : reserve m expected = .ok n) :
    (m.state = .planned ∨ m.state = .assigned ∨ m.state = .accepted ∨ m.state = .declined) ∧ m.vehicle ≠ 0 ∧
      n.state = m.state ∧ n.vehicle = m.vehicle ∧ reserve n expected = .error .conflict := by
  unfold reserve at h
  split at h
  · simp at h
  rename_i low
  split at h
  · simp at h
  rename_i seen
  split at h
  · simp at h
  rename_i state
  split at h
  · simp at h
  rename_i vehicle
  simp only [Except.ok.injEq] at h; subst h
  simp only [not_or, Bool.not_eq_true] at state
  refine ⟨?_, vehicle, rfl, rfl, ?_⟩
  · cases s : m.state <;> simp [s, State.terminal] at state ⊢
  · unfold reserve
    rw [ite_eq_right low, ite_eq_left (by dsimp only; omega)]

/-- What the server does with the steps of one reservation: a refused one changes nothing. -/
def settle (b : Booking) (steps : List Step) : Booking := steps.foldl (fun b s => (b.after s).getD b) b

theorem settled_stays (b : Booking) (steps : List Step) (final : b ≠ .requested ∧ b ≠ .confirmed) :
    settle b steps = b := by
  induction steps with
  | nil => rfl
  | cons s rest ih =>
    have : (b.after s).getD b = b := by cases b <;> cases s <;> simp_all [Booking.after]
    show settle ((b.after s).getD b) rest = b
    rw [this]; exact ih

/-- A reservation has one outcome. The one that a trip used is never missed, cancelled or used again; the one that was
missed, cancelled or left without an answer is never used. -/
@[rule "B-BR-EMP-414"]
theorem a_reservation_has_one_outcome (b : Booking) (steps later : List Step)
    (h : settle b steps ≠ .requested ∧ settle b steps ≠ .confirmed) :
    settle b (steps ++ later) = settle b steps ∧ (settle b steps).after .fulfil = none := by
  constructor
  · unfold settle; rw [List.foldl_append]; exact settled_stays _ later h
  · cases s : settle b steps <;> simp_all [Booking.after]

/-- A trip uses only a confirmed reservation, and only before the hour at which it counts as missed. -/
@[rule "B-BR-EMP-414"]
theorem a_missed_reservation_is_never_used (r : Reservation) (now : Int)
    (h : ((r.stateAt now).after .fulfil).isSome = true) : r.state = .confirmed ∧ now < r.deadline := by
  simp only [Reservation.stateAt] at h
  cases s : r.state <;> simp only [s] at h
  case requested => split at h <;> simp [Booking.after] at h
  case confirmed =>
    split at h
    · simp [Booking.after] at h
    · exact ⟨rfl, by omega⟩
  all_goals simp [Booking.after] at h

/-! ### Cases for the code -/

def states : List State := [.draft, .planned, .assigned, .accepted, .declined, .inProgress, .completed, .cancelled]

def namedCases : Array Json := Id.run do
  let mut out := #[]
  let start : Start := ⟨1, 2, 3⟩
  let good : Named := { state := .accepted, member := 1, employee := 2, vehicle := 3 }
  let mut all : List (Named × Start) := []
  for state in states do
    for linked in [false, true] do
      all := all ++ [({ good with state, linked }, start)]
  for vehicle in [0, 3, 4] do
    for used in [0, 3, 4] do
      all := all ++ [({ good with vehicle }, { start with vehicle := used })]
  for member in [0, 1, 2] do
    for author in [0, 1, 2] do
      for employee in [0, 1, 2] do
        for driver in [1, 2] do
          all := all ++ [({ good with member, employee }, { start with author, driver })]
  for (m, s) in all do
    out := out.push (vector (Json.mkObj [("state", m.state.code), ("linked", m.linked), ("member", m.member),
      ("employee", m.employee), ("vehicle", m.vehicle), ("author", s.author), ("driver", s.driver),
      ("used", s.vehicle)]) (eligible m s))
  return out

def pathCases : Array Json := Id.run do
  let trail (s : State) (l : List Command) : List String :=
    (l.foldl (fun (now, seen) c => (step now c, seen ++ [(step now c).code])) (s, [])).2
  let commands : List Command := [.plan, .assign, .accept, .decline, .start, .complete, .cancel]
  let mut paths : List (State × List Command) := []
  -- Every command after each state of the way of a mission, and what the end of the trip does then.
  for way in ([[], [.plan], [.plan, .assign], [.plan, .assign, .accept], [.plan, .assign, .decline],
      [.plan, .assign, .accept, .start], [.plan, .assign, .accept, .start, .complete],
      [.plan, .assign, .accept, .start, .cancel]] : List (List Command)) do
    for c in commands do
      for last in ([.complete, .start, .cancel] : List Command) do
        paths := paths ++ [(.draft, way ++ [c, last])]
  let mut out := #[]
  for (s, l) in paths do
    out := out.push (vector (Json.mkObj [("state", s.code), ("commands", toJson (l.map (·.code)))])
      (toJson (trail s l)))
  return out

def Mission.json (m : Mission) : Json :=
  Json.mkObj [("state", m.state.code), ("revision", m.revision), ("vehicle", m.vehicle)]

def reserveCases : Array Json := Id.run do
  let mut out := #[]
  for state in states do
    let revision := if state = .draft then 1 else 4
    for vehicle in [0, 7] do
      for expected in ([-1, 0, 1, 3, 4, 5] : List Int) do
        let m : Mission := ⟨state, revision, vehicle⟩
        out := out.push (vector (Json.mkObj [("mission", m.json), ("expected", toJson expected)])
          (match reserve m expected with
            | .ok n => Json.mkObj [("refusal", ""), ("mission", n.json)]
            | .error e => Json.mkObj [("refusal", e.code), ("mission", Json.null)]))
  return out

def vectors : List Vectors :=
  [⟨"emp4/mission-named", ["B-BR-EMP-412"], namedCases⟩, ⟨"emp4/mission-path", ["B-BR-EMP-413"], pathCases⟩,
   ⟨"emp4/mission-reserve", ["B-BR-EMP-414"], reserveCases⟩]

end Abastevo.Emp4Mission

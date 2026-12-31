import Abastevo.Kernel.Contract

/-! A driver's work session (`docs/product/driver-suite/README.md`, B-BR-DRV-06, -07 and -17). Times are
milliseconds: `elapsed` runs since the phone started and `utc` is the clock of the wall. -/

namespace Abastevo.VehiclesShift

open Lean

inductive State | ready | running | paused | closed | recovery
  deriving DecidableEq, Repr

inductive Action | start | pause | resume | finish | checkpoint | recover | review
  deriving DecidableEq, Repr

structure Clock where
  boot : String
  elapsed : Int
  utc : Int
  deriving DecidableEq, Repr

/-- A stretch that no clock can prove. The driver reviews it and says how much of it was work, or leaves it unknown. -/
structure Gap where
  id : Nat
  reason : String
  reviewed : Bool := false
  work : Option Int := none
  deriving DecidableEq, Repr

structure Command where
  id : Nat
  action : Action
  expected : Nat
  clock : Clock
  gap : Option Nat := none
  work : Option Int := none
  deriving DecidableEq, Repr

structure Shift where
  state : State := .ready
  version : Nat := 0
  last : Option Clock := none
  active : Int := 0
  reviewed : Int := 0
  gaps : List Gap := []
  receipts : List Command := []
  deriving DecidableEq, Repr

structure Policy where
  longestGap : Int
  tolerance : Int
  deriving Repr

def maxAmount : Int := 1000000000000

/-- How many of the last commands the session remembers. -/
def remembered : Nat := 50
def lastOnes (l : List Command) : List Command := l.drop (l.length - remembered)

def Command.ok (c : Command) : Bool :=
  decide (0 ≤ c.clock.elapsed) &&
  if c.action = .review then c.gap.isSome && c.work.all fun w => decide (0 ≤ w ∧ w ≤ maxAmount)
  else c.gap.isNone && c.work.isNone

/-- `transitionAllowed`. -/
def allowed : State → Action → Bool
  | .ready, .start | .paused, .resume | .running, .pause | .running, .checkpoint | .running, .finish
  | .paused, .finish | .running, .recover | .paused, .recover | .recovery, .review | .paused, .review => true
  | _, _ => false

def after : State → Action → State
  | _, .start | _, .resume | _, .checkpoint => .running
  | _, .pause | _, .recover => .paused
  | _, .finish => .closed
  | s, .review => s

def Shift.accept (s : Shift) (c : Command) (state : State) (active : Int) (gaps : List Gap) : Option Shift :=
  if active ≤ maxAmount then
    some { s with state := state, active := active, gaps := gaps, version := s.version + 1, last := some c.clock,
                  receipts := lastOnes (s.receipts ++ [c]) }
  else none

/-- The time stops here until the driver reviews what happened. -/
def Shift.stop (s : Shift) (c : Command) (reason : String) : Option Shift :=
  if 50 ≤ s.gaps.length then none else s.accept c .recovery s.active (s.gaps ++ [{ id := c.id, reason := reason }])

/-- What the two clocks say since the last command: a time that can be trusted, or why not. -/
def between (p : Policy) (running : Bool) (last now : Clock) : Except String Int :=
  let mono := now.elapsed - last.elapsed
  let wall := now.utc - last.utc
  if last.boot ≠ now.boot then .error "boot-changed"
  else if mono < 0 ∨ wall < 0 ∨ p.tolerance < wall - mono ∨ p.tolerance < mono - wall then .error "clock-discontinuity"
  else if running = true ∧ p.longestGap < mono then .error "checkpoint-gap"
  else .ok mono

def Shift.review (s : Shift) (c : Command) : Option Shift :=
  match s.gaps.find? fun g => some g.id == c.gap with
  | none => none
  | some g =>
    if g.reviewed then none
    else
      (s.accept c .paused (s.active + c.work.getD 0)
        (s.gaps.map fun h => if some h.id == c.gap then { h with reviewed := true, work := c.work } else h)).map
        fun t => { t with reviewed := s.reviewed + c.work.getD 0 }

/-- One command that was not seen before. -/
def step (p : Policy) (s : Shift) (c : Command) : Option Shift :=
  if c.expected ≠ s.version ∨ allowed s.state c.action = false then none
  else if c.action = .review then s.review c
  else if c.action = .recover ∧ s.state = .running then s.stop c "process-recovery"
  else match s.last with
    | none => s.accept c (after s.state c.action) s.active s.gaps
    | some last => match between p (s.state == .running) last c.clock with
      | .error reason => s.stop c reason
      | .ok time =>
        s.accept c (after s.state c.action) (if s.state = .running then s.active + time else s.active) s.gaps

/-- `Shift.Apply`: the same command again gives the same session and another one with its number is refused, as long as
the command is one of the last fifty. -/
def apply (p : Policy) (s : Shift) (c : Command) : Option Shift :=
  if !c.ok then none
  else match s.receipts.find? (·.id == c.id) with
    | some old => if old = c then some s else none
    | none => step p s c

/-- `CompleteWorkSeconds`. -/
def Shift.seconds (s : Shift) : Option Int := if s.gaps.any (·.work.isNone) then none else some (s.active / 1000)

theorem accepted {s t : Shift} {c : Command} {state : State} {active : Int} {gaps : List Gap}
    (h : s.accept c state active gaps = some t) :
    t = { s with state := state, active := active, gaps := gaps, version := s.version + 1, last := some c.clock,
                 receipts := lastOnes (s.receipts ++ [c]) } := by
  unfold Shift.accept at h; split at h <;> simp_all

theorem stopped {s t : Shift} {c : Command} {reason : String} (h : s.stop c reason = some t) :
    t.state = .recovery ∧ t.active = s.active ∧ t.receipts = lastOnes (s.receipts ++ [c]) := by
  unfold Shift.stop at h; split at h
  · contradiction
  · rw [accepted h]; exact ⟨rfl, rfl, rfl⟩

/-- A closed session never opens again and nothing changes it. -/
@[rule "B-BR-DRV-06"]
theorem a_closed_session_stays_closed (p : Policy) (s : Shift) (c : Command) (h : s.state = .closed) :
    step p s c = none := by
  unfold step; rw [h]; cases c.action <;> simp [allowed]

/-- A pause is not work: whatever is sent while the session is paused adds no time, except the time that the driver
says at a review. -/
@[rule "B-BR-DRV-06"]
theorem a_pause_is_never_work (p : Policy) (s t : Shift) (c : Command) (h : s.state = .paused) (k : c.action ≠ .review)
    (e : step p s c = some t) : t.active = s.active := by
  unfold step at e
  split at e; · contradiction
  split at e
  · exact (stopped e).2.1
  · split at e
    · rw [accepted e]
    · split at e
      · exact (stopped e).2.1
      · rw [accepted e]; simp [h]

/-- After a restart of the phone the session asks for a review and counts nothing of what passed in between. -/
@[rule "B-BR-DRV-07"]
theorem a_restart_never_counts_as_work (p : Policy) (s t : Shift) (c : Command) (last : Clock) (h : s.last = some last)
    (boot : last.boot ≠ c.clock.boot) (k : c.action ≠ .review) (e : step p s c = some t) :
    t.state = .recovery ∧ t.active = s.active := by
  unfold step at e
  split at e; · contradiction
  split at e
  · exact ⟨(stopped e).1, (stopped e).2.1⟩
  · rw [h] at e; simp only [between, ne_eq, boot, not_false_eq_true, ite_true] at e
    exact ⟨(stopped e).1, (stopped e).2.1⟩

/-- Time enters the session only while it runs and only as the clock of the phone measured it: not negative, not
longer than the longest silence allowed and in agreement with the clock of the wall. -/
@[rule "B-BR-DRV-07"]
theorem added_time_is_measured_time (p : Policy) (s t : Shift) (c : Command) (k : c.action ≠ .review)
    (e : step p s c = some t) (more : t.active ≠ s.active) :
    s.state = .running ∧ ∃ last, s.last = some last ∧ last.boot = c.clock.boot ∧
      t.active = s.active + (c.clock.elapsed - last.elapsed) ∧ 0 ≤ c.clock.elapsed - last.elapsed ∧
      c.clock.elapsed - last.elapsed ≤ p.longestGap ∧
      (c.clock.utc - last.utc) - (c.clock.elapsed - last.elapsed) ≤ p.tolerance ∧
      (c.clock.elapsed - last.elapsed) - (c.clock.utc - last.utc) ≤ p.tolerance := by
  unfold step at e
  split at e; · contradiction
  split at e
  · exact absurd (stopped e).2.1 more
  · split at e
    · rw [accepted e] at more; exact absurd rfl more
    · rename_i last found
      cases time : between p (s.state == .running) last c.clock with
      | error reason => rw [time] at e; exact absurd (stopped e).2.1 more
      | ok ms =>
        rw [time] at e
        have shape := accepted e
        by_cases run : s.state = .running
        · unfold between at time; simp only at time
          split at time; · contradiction
          rename_i boot
          split at time; · contradiction
          rename_i steady
          split at time; · contradiction
          rename_i short
          simp only [Except.ok.injEq] at time
          simp only [run, beq_self_eq_true, true_and] at short
          refine ⟨run, last, found, Decidable.not_not.1 boot, ?_, by omega, by omega, by omega, by omega⟩
          rw [shape]; simp [run, time]
        · rw [shape] at more; simp [run] at more

/-- The work time is complete only when each gap has a reviewed time; until then it is unknown, never the part that
is known. -/
@[rule "B-BR-DRV-07"]
theorem an_open_gap_leaves_the_work_time_unknown (s : Shift) (g : Gap) (h : g ∈ s.gaps) (k : g.work = none) :
    s.seconds = none := by
  unfold Shift.seconds
  have : s.gaps.any (·.work.isNone) = true := List.any_eq_true.2 ⟨g, h, by simp [k]⟩
  simp [this]

theorem kept (p : Policy) (s t : Shift) (c : Command) (e : step p s c = some t) :
    t.receipts = lastOnes (s.receipts ++ [c]) := by
  unfold step at e
  split at e; · contradiction
  split at e
  · unfold Shift.review at e
    split at e; · contradiction
    split at e; · contradiction
    simp only [Option.map_eq_some_iff] at e; obtain ⟨u, hu, rfl⟩ := e
    rw [accepted hu]
  · split at e
    · exact (stopped e).2.2
    · split at e
      · rw [accepted e]
      · split at e
        · exact (stopped e).2.2
        · rw [accepted e]

/-- The newest command is always one of those that are remembered. -/
theorem the_newest_is_remembered (l : List Command) (c : Command) (f : l.find? (·.id == c.id) = none) :
    (lastOnes (l ++ [c])).find? (·.id == c.id) = some c := by
  have fits : l.length + 1 - remembered ≤ l.length := by unfold remembered; omega
  have old : (l.drop (l.length + 1 - remembered)).find? (·.id == c.id) = none := by
    rw [List.find?_eq_none] at f ⊢; exact fun x m => f x (List.mem_of_mem_drop m)
  unfold lastOnes
  rw [List.length_append, List.length_singleton, List.drop_append_of_le_length fits, List.find?_append, old]; simp

/-- Sending the same command again after a lost answer changes nothing: no minute is counted twice. -/
@[rule "B-BR-DRV-17"]
theorem the_same_command_twice_is_one (p : Policy) (s t : Shift) (c : Command) (e : apply p s c = some t) :
    apply p t c = some t := by
  unfold apply at e ⊢
  split at e; · contradiction
  rename_i ok
  rw [ite_eq_right ok]
  cases f : s.receipts.find? (·.id == c.id) with
  | some old =>
    rw [f] at e; simp only at e; split at e
    · simp only [Option.some.injEq] at e; subst e; rename_i same; simp [f, same]
    · contradiction
  | none =>
    rw [f] at e; simp only at e
    rw [kept p s t c e, the_newest_is_remembered _ _ f]; simp

/-- A copy that comes late, after any number of other commands, never changes the session: each command was made for a
version that has passed. So a copy adds no time even when its number is not remembered any more. -/
@[rule "B-BR-DRV-17"]
theorem a_late_copy_changes_nothing (p : Policy) (s : Shift) (c : Command) (late : c.expected < s.version) :
    apply p s c = none ∨ apply p s c = some s := by
  have refused : step p s c = none := by
    unfold step; rw [ite_eq_left (Or.inl (by omega))]
  unfold apply; split
  · exact .inl rfl
  · split
    · split; · exact .inr rfl
      · exact .inl rfl
    · exact .inl refused

/-- Another command with a number that the session remembers is refused. -/
@[rule "B-BR-DRV-17"]
theorem a_remembered_number_never_carries_another_command (p : Policy) (s : Shift) (c old : Command)
    (h : s.receipts.find? (·.id == c.id) = some old) (k : old ≠ c) : apply p s c = none := by
  unfold apply; rw [h]; simp [k]

/-! ### Cases for the code -/

def State.code : State → String
  | ready => "READY" | running => "RUNNING" | paused => "PAUSED" | closed => "CLOSED" | recovery => "RECOVERY_REQUIRED"
def Action.code : Action → String
  | start => "START" | pause => "PAUSE" | resume => "RESUME" | finish => "END" | checkpoint => "CHECKPOINT"
  | recover => "RECOVER" | review => "REVIEW_GAP"

def policy : Policy := ⟨60000, 2000⟩

/-- A refused command leaves the session as it was. -/
def play (s : Shift) : List Command → List (Option Shift)
  | [] => []
  | c :: cs => match apply policy s c with
    | none => none :: play s cs
    | some t => some t :: play t cs

def cases : Array Json :=
  let optInt : Option Int → Json := fun v => match v with
    | none => Json.null
    | some n => n
  let one (cs : List Command) := vector
    (Json.arr (cs.map fun c => Json.mkObj
      [("id", c.id), ("action", c.action.code), ("expected", c.expected), ("boot", c.clock.boot),
       ("elapsed", c.clock.elapsed), ("utc", c.clock.utc), ("gap", match c.gap with | none => Json.null | some g => g),
       ("work", optInt c.work)]).toArray)
    (Json.arr ((play {} cs).map fun r => match r with
      | none => Json.null
      | some s => Json.mkObj [("state", s.state.code), ("version", s.version), ("active", s.active),
          ("reviewed", s.reviewed), ("gaps", Json.arr (s.gaps.map fun g => (g.reason : Json)).toArray),
          ("seconds", optInt s.seconds)]).toArray)
  -- Both clocks agree unless a case says otherwise.
  let at_ (id : Nat) (a : Action) (expected : Nat) (ms : Int) : Command := ⟨id, a, expected, ⟨"b1", ms, ms⟩, none, none⟩
  let boot (c : Command) : Command := { c with clock := { c.clock with boot := "b2" } }
  let wall (c : Command) (more : Int) : Command := { c with clock := { c.clock with utc := c.clock.utc + more } }
  let look (id expected : Nat) (ms : Int) (gap : Option Nat) (work : Option Int) : Command :=
    ⟨id, .review, expected, ⟨"b1", ms, ms⟩, gap, work⟩
  let begin := at_ 1 .start 0 1000
  let actions : List Action := [.start, .pause, .resume, .finish, .checkpoint, .recover, .review]
  let every (before : List Command) (expected : Nat) : List (List Command) := actions.map fun a =>
    before ++ [{ at_ 9 a expected 5000 with gap := if a = .review then some 1 else none }]
  ((every [] 0 ++ every [begin] 1 ++ every [begin, at_ 2 .pause 1 3000] 2 ++ every [begin, at_ 2 .finish 1 3000] 2 ++
    every [begin, boot (at_ 2 .checkpoint 1 3000)] 2) ++
   [ [begin, at_ 2 .checkpoint 1 61000, at_ 3 .checkpoint 2 121000, at_ 4 .finish 3 150500],
     [begin, at_ 2 .checkpoint 1 61001], [begin, at_ 2 .pause 1 61001], [begin, wall (at_ 2 .checkpoint 1 9000) 2000],
     [begin, wall (at_ 2 .checkpoint 1 9000) 2001], [begin, wall (at_ 2 .checkpoint 1 9000) (-2000)],
     [begin, wall (at_ 2 .checkpoint 1 9000) (-2001)], [begin, at_ 2 .checkpoint 1 999],
     [begin, at_ 2 .checkpoint 1 1000], [begin, wall (at_ 2 .checkpoint 1 2000) (-1001)],
     [begin, at_ 2 .pause 1 3000, at_ 3 .resume 2 900000, at_ 4 .finish 3 905000],
     [begin, at_ 2 .pause 1 3000, boot (at_ 3 .resume 2 9000)], [begin, begin, at_ 2 .pause 1 3000, begin],
     [begin, at_ 1 .pause 1 3000], [begin, at_ 1 .start 0 2000], [begin, at_ 2 .pause 0 3000],
     [begin, at_ 2 .pause 2 3000],
     [begin, at_ 2 .recover 1 4000, look 3 2 9000 (some 2) (some 3000), at_ 4 .resume 3 10000, at_ 5 .finish 4 12000],
     [begin, at_ 2 .recover 1 4000, look 3 2 9000 (some 2) none, at_ 4 .finish 3 10000],
     [begin, at_ 2 .recover 1 4000, look 3 2 9000 (some 2) (some 0), look 4 3 9500 (some 2) (some 5)],
     [begin, at_ 2 .recover 1 4000, look 3 2 9000 (some 7) (some 1)],
     [begin, at_ 2 .recover 1 4000, look 3 2 9000 none (some 1)],
     [begin, at_ 2 .recover 1 4000, look 3 2 9000 (some 2) (some (-1))],
     [begin, at_ 2 .recover 1 4000, look 3 2 9000 (some 2) (some 1000000000000)],
     [begin, at_ 2 .checkpoint 1 2000, at_ 3 .recover 2 4000, look 4 3 9000 (some 3) (some 1000000000000)],
     [{ begin with work := some 5 }], [{ begin with gap := some 5 }], [at_ 1 .start 0 (-1)], [at_ 1 .start 0 0],
     [begin, at_ 2 .recover 1 4000, at_ 3 .finish 2 5000],
     [begin, at_ 2 .recover 1 4000, look 3 2 9000 (some 2) (some 1500), at_ 4 .recover 3 9500,
       at_ 5 .resume 4 9600, at_ 6 .recover 5 9700, look 7 6 9800 (some 6) (some 499)],
     -- With 50 commands the first one is remembered. After one more it is not: its copy is refused by the version, and
     -- its number can carry a new command, while the number of the second one cannot.
     begin :: ((List.range 49).map fun n => at_ (n + 2) .checkpoint (n + 1) (2000 + 1000 * n)) ++
       [begin, at_ 1 .checkpoint 50 60000, at_ 51 .checkpoint 50 60000, begin, at_ 2 .checkpoint 51 61000,
        at_ 1 .checkpoint 51 61000, at_ 1 .checkpoint 51 61000] ]
    |>.map one).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/work-session", ["B-BR-DRV-06", "B-BR-DRV-07", "B-BR-DRV-17"], cases⟩ ]

end Abastevo.VehiclesShift

import Abastevo.Kernel.Contract

/-! Active defence: which mode is in force in one process (`docs/security/active-defense.md`). -/

namespace Abastevo.DefenseSwitch

open Lean

inductive Mode | off | observe | suggest | act
  deriving DecidableEq, Repr

namespace Mode
def all : List Mode := [off, observe, suggest, act]
def code : Mode → String | off => "off" | observe => "observe" | suggest => "suggest" | act => "act"
def rank : Mode → Nat | off => 0 | observe => 1 | suggest => 2 | act => 3
end Mode

/-- What the owner chose, with the number of the choice. A newer choice has a larger number. -/
structure Choice where
  mode : Mode
  revision : Nat
  deriving DecidableEq, Repr

/-- `application.Watch`, without the clock. -/
structure Watch where
  failures : Nat := 0
  stopped : Bool := false
  /-- The newest choice that the local stop overrules; zero while it is not known. -/
  overruled : Nat := 0
  read : Option Choice := none

def mostFailures : Nat := 5

/-- `Watch.decide`. -/
def decide_ (ceiling : Mode) (w : Watch) : Mode × String :=
  if mostFailures ≤ w.failures then (.off, "broken")
  else if w.stopped then (.off, "stopped")
  else match w.read with
    | none => (.off, "starting")
    | some c => if ceiling.rank < c.mode.rank then (ceiling, "ceiling") else (c.mode, "chosen")

/-- What can happen to a process. The database answers the stop with the number of the stored choice, or not at all. -/
inductive Event
  | failed
  | stop (stored : Option Nat)
  | cycle (reading : Option Choice)
  /-- The stop arrives while a reading is on its way, so the reading is older than the stop. -/
  | crossed (reading : Choice) (stored : Option Nat)

def halt (w : Watch) (stored : Option Nat) : Watch := { w with stopped := true, overruled := stored.getD 0 }

/-- `Watch.Failed`, `Watch.Stop` and `Watch.Cycle`. -/
def step (w : Watch) : Event → Watch
  | .failed => { w with failures := w.failures + 1 }
  | .stop stored => halt w stored
  | .cycle none => w
  | .cycle (some c) =>
    if w.stopped = false then { w with read := some c }
    else if w.overruled = 0 then { w with read := some c, overruled := c.revision }
    else if w.overruled < c.revision then { w with read := some c, stopped := false }
    else { w with read := some c }
  | .crossed c stored => { halt w stored with read := some c }

def run (w : Watch) (events : List Event) : Watch := events.foldl step w

/-! ### Two switches (DEF-02) -/

/-- Whatever happens and in any order, the mode never passes what the server allows. -/
@[rule "DEF-02"]
theorem never_above_the_server (ceiling : Mode) (events : List Event) :
    (decide_ ceiling (run {} events)).1.rank ≤ ceiling.rank := by
  generalize run {} events = w
  unfold decide_
  split
  · simp [Mode.rank]
  · split
    · simp [Mode.rank]
    · split
      · simp [Mode.rank]
      · split
        · exact Nat.le_refl _
        · exact Nat.le_of_not_lt ‹_›

/-- A running defence was chosen by the owner, at least as high as it runs: nothing starts it by itself. -/
@[rule "DEF-02"]
theorem a_running_defence_was_chosen (ceiling : Mode) (w : Watch) (on : (decide_ ceiling w).1 ≠ .off) :
    ∃ c, w.read = some c ∧ (decide_ ceiling w).1.rank ≤ c.mode.rank := by
  unfold decide_ at on ⊢
  split at on
  · exact absurd rfl on
  · split at on
    · exact absurd rfl on
    · split at on
      · exact absurd rfl on
      · rename_i not_broken not_stopped _ c read
        refine ⟨c, read, ?_⟩
        rw [ite_eq_right not_broken, ite_eq_right not_stopped]
        split <;> simp <;> omega

/-- Before the first reading the defence is off, however often the database fails to answer. -/
@[rule "DEF-02"]
theorem off_until_the_first_reading (ceiling : Mode) (events : List Event)
    (none_ : ∀ e ∈ events, e = .failed ∨ (∃ s, e = .stop s) ∨ e = .cycle none) :
    (decide_ ceiling (run {} events)).1 = .off := by
  have unread : ∀ (w : Watch), w.read = none → (run w events).read = none := by
    induction events with
    | nil => intro w h; exact h
    | cons e rest ih =>
      intro w h
      refine ih (fun e m => none_ e (List.mem_cons_of_mem _ m)) (step w e) ?_
      rcases none_ e List.mem_cons_self with rfl | ⟨s, rfl⟩ | rfl <;> simp [step, halt, h]
  have := unread {} rfl
  unfold decide_
  rw [this]
  split
  · rfl
  · split <;> rfl

/-! ### A defence that fails turns itself off (DEF-10) -/

theorem failures_never_go_down (w : Watch) (events : List Event) : w.failures ≤ (run w events).failures := by
  induction events generalizing w with
  | nil => exact Nat.le_refl _
  | cons e rest ih =>
    refine Nat.le_trans ?_ (ih (step w e))
    unfold step halt
    split
    · exact Nat.le_succ _
    · exact Nat.le_refl _
    · exact Nat.le_refl _
    · split
      · exact Nat.le_refl _
      · split
        · exact Nat.le_refl _
        · split <;> exact Nat.le_refl _
    · exact Nat.le_refl _

/-- After five failures of its own the defence stays off whatever the owner chooses: only a restart brings it back. -/
@[rule "DEF-10"]
theorem a_broken_defence_stays_off (ceiling : Mode) (w : Watch) (events : List Event)
    (broken : mostFailures ≤ w.failures) : decide_ ceiling (run w events) = (.off, "broken") := by
  have := failures_never_go_down w events
  rw [decide_, ite_eq_left (by omega)]

/-! ### The stop command (DEF-18) -/

/-- The events of a process that hears only of choices up to `newest`. -/
def UpTo (newest : Nat) (events : List Event) : Prop :=
  ∀ e ∈ events, match e with
    | .cycle (some c) => c.revision ≤ newest
    | .crossed c stored => c.revision ≤ newest ∧ stored = some newest
    | .stop stored => stored = some newest
    | _ => True

/-- The stop wins over every choice made before it, however often the process reads that choice again. -/
@[rule "DEF-18"]
theorem a_stop_outlives_every_older_choice (ceiling : Mode) (w : Watch) (newest : Nat) (known : 0 < newest)
    (events : List Event) (old : UpTo newest events) :
    (decide_ ceiling (run (step w (.stop (some newest))) events)).1 = .off := by
  have stays : ∀ (w : Watch), w.stopped = true ∧ w.overruled = newest → (run w events).stopped = true := by
    induction events with
    | nil => intro w h; exact h.1
    | cons e rest ih =>
      intro w h
      refine ih (fun e m => old e (List.mem_cons_of_mem _ m)) (step w e) ?_
      have mine := old e List.mem_cons_self
      cases e with
      | failed => exact h
      | stop stored => simp only at mine; subst mine; exact ⟨rfl, rfl⟩
      | crossed c stored => simp only at mine; rw [mine.2]; exact ⟨rfl, rfl⟩
      | cycle reading =>
        cases reading with
        | none => exact h
        | some c =>
          simp only at mine
          have a : newest ≠ 0 := by omega
          have b : ¬ newest < c.revision := by omega
          simp [step, h.1, a, b, h.2]
  have := stays (step w (.stop (some newest))) ⟨rfl, rfl⟩
  unfold decide_
  rw [this]
  split <;> rfl

/-- Without the database the stop cannot know the newest choice. The first one that it reads is older than the stop or
cannot be told from an older one, so it does not start the defence, and from then on it is the one to beat. -/
@[rule "DEF-18"]
theorem the_first_choice_after_a_lonely_stop_does_not_start (ceiling : Mode) (w : Watch) (c again : Choice)
    (known : 0 < c.revision) (not_newer : again.revision ≤ c.revision) :
    (decide_ ceiling (run w [.stop none, .cycle (some c), .cycle (some again)])).1 = .off := by
  have a : c.revision ≠ 0 := by omega
  have b : ¬ c.revision < again.revision := by omega
  simp only [run, List.foldl_cons, List.foldl_nil, step, halt, Option.getD_none]
  simp only [Bool.true_eq_false, ite_false, ite_true, a, b]
  unfold decide_
  split <;> rfl

/-- A newer choice does start it again: the stop is not a trap. -/
@[rule "DEF-18"]
theorem a_newer_choice_starts_it_again (ceiling : Mode) (w : Watch) (stored : Nat) (c : Choice) (known : 0 < stored)
    (newer : stored < c.revision) (sound : w.failures < mostFailures) :
    decide_ ceiling (run w [.stop (some stored), .cycle (some c)]) =
      if ceiling.rank < c.mode.rank then (ceiling, "ceiling") else (c.mode, "chosen") := by
  have a : stored ≠ 0 := by omega
  have b : ¬ mostFailures ≤ w.failures := by omega
  simp [run, step, halt, decide_, a, b, newer]

/-! ### Cases for the code: the mode and the reason after each event -/

def trace (ceiling : Mode) (events : List Event) : List (Mode × String) :=
  (events.foldl (fun (s : Watch × List (Mode × String)) e =>
    let w := step s.1 e
    (w, s.2 ++ [decide_ ceiling w])) (({} : Watch), [])).2

def optional (n : Option Nat) : Json := match n with | some n => .num n | none => .null

def Event.json : Event → Json
  | .failed => Json.mkObj [("do", "failed")]
  | .stop s => Json.mkObj [("do", "stop"), ("stored", optional s)]
  | .cycle none => Json.mkObj [("do", "lost")]
  | .cycle (some c) => Json.mkObj [("do", "read"), ("mode", c.mode.code), ("revision", c.revision)]
  | .crossed c s =>
    Json.mkObj [("do", "crossed"), ("mode", c.mode.code), ("revision", c.revision), ("stored", optional s)]

def histories : List (List Event) :=
  let read (m : Mode) (r : Nat) : Event := .cycle (some ⟨m, r⟩)
  (Mode.all.map fun m => [read m 3]) ++
  [ [.cycle none, .cycle none, read .act 1, .cycle none],
    [read .observe 1, read .act 2, read .off 3, read .suggest 4],
    -- the stop reaches the database
    [read .act 4, .stop (some 5), read .off 5, read .act 5, read .act 6],
    [read .act 4, .stop (some 5), read .act 4, .cycle none, read .suggest 6, .stop (some 7), read .off 7],
    -- it does not
    [read .act 4, .stop none, read .act 4, read .act 4, read .suggest 5],
    [read .observe 4, .stop none, .cycle none, read .act 5, read .act 5, read .act 6],
    [.stop none, read .act 1, read .act 1, read .act 2],
    [.stop none, .stop none, read .act 9, .stop none, read .act 10, read .act 11],
    [read .act 4, .stop none, read .act 4, .stop (some 5), read .act 5, read .act 6],
    -- it arrives in the middle of a reading
    [read .act 4, .crossed ⟨.act, 4⟩ (some 5), read .off 5, read .act 6],
    [read .act 4, .crossed ⟨.act, 4⟩ none, read .act 4, read .act 5],
    -- the choice 5 may be older than the stop: nobody read it before
    [read .act 4, .crossed ⟨.act, 4⟩ none, read .act 5, read .act 6],
    [.crossed ⟨.act, 4⟩ none, .crossed ⟨.act, 4⟩ (some 5), read .act 5, read .act 6],
    -- failures of the defence itself
    [read .act 1, .failed, .failed, .failed, .failed, read .act 2, .failed, read .act 3, .stop none, read .act 4],
    [.failed, .failed, .failed, .failed, read .suggest 1, .stop (some 2), .failed, read .act 3],
    [read .act 1, .stop (some 2), .failed, .failed, .failed, .failed, read .act 3, .failed, .failed, read .act 4] ]

def cases : Array Json :=
  (Mode.all.flatMap fun ceiling => histories.map fun events =>
    vector (Json.mkObj [("ceiling", ceiling.code), ("events", .arr (events.map Event.json).toArray)])
      (.arr ((trace ceiling events).map fun (m, why) => Json.str (m.code ++ " " ++ why)).toArray)).toArray

def vectors : List Vectors := [⟨"defense/switch", ["DEF-02", "DEF-10", "DEF-18"], cases⟩]

end Abastevo.DefenseSwitch

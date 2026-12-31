import Abastevo.Kernel.Contract

/-! The time of an activity that runs on a phone (`docs/enterprise/business-rules.md` §5, BR-TIME-005): only the
monotonic clock of one boot counts, and everything else becomes a gap that a person reviews. Times are
milliseconds. -/

namespace Abastevo.MoneyShift

open Lean

structure Clock where
  /-- The identity of the boot. -/
  boot : Nat
  /-- The monotonic clock, which starts again at each boot. -/
  mono : Int
  /-- The clock that the owner of the phone can change. -/
  wall : Int
  deriving DecidableEq

structure Policy where
  maximumGap : Int
  tolerance : Int

inductive State | ready | running | paused | closed | recovery
  deriving DecidableEq

inductive Action | start | pause | resume | end_ | checkpoint | recover | review
  deriving DecidableEq

structure Command where
  id : Nat
  action : Action
  expected : Nat
  clock : Clock
  gap : Option Nat
  reviewed : Option Int
  deriving DecidableEq

structure Gap where
  id : Nat
  reason : String
  reviewed : Option Int

structure Shift where
  state : State
  version : Nat
  last : Option Clock
  active : Int
  /-- The part of `active` that a person stated in a review. -/
  stated : Int
  gaps : List Gap
  /-- The last fifty commands that were accepted, newest first. -/
  receipts : List Command

def fresh : Shift := ⟨.ready, 0, none, 0, 0, [], []⟩

def allowed (s : State) : Action → Bool
  | .start => s = .ready
  | .resume => s = .paused
  | .pause | .checkpoint => s = .running
  | .end_ | .recover => s = .running || s = .paused
  | .review => s = .recovery || s = .paused

/-- Why the time between two clocks is not known, or `none`. -/
def broken (p : Policy) (s : State) (a : Action) (last now : Clock) : Option String :=
  if a = .recover ∧ s = .running then some "process-recovery"
  else if last.boot ≠ now.boot then some "boot-changed"
  else
    let mono := now.mono - last.mono
    let wall := now.wall - last.wall
    if mono < 0 ∨ wall < 0 ∨ p.tolerance < wall - mono ∨ p.tolerance < mono - wall then some "clock-discontinuity"
    else if s = .running ∧ p.maximumGap < mono then some "checkpoint-gap"
    else none

def Action.leads : Action → State
  | .start | .resume | .checkpoint => .running
  | .pause | .recover | .review => .paused
  | .end_ => .closed

/-- An accepted command: the version and the receipt. -/
def Shift.accept (s : Shift) (c : Command) (t : Shift) : Shift :=
  { t with version := s.version + 1, receipts := (c :: s.receipts).take 50 }

/-- `DriverShift.apply`. -/
def Shift.apply (p : Policy) (s : Shift) (c : Command) : Except String Shift :=
  match s.receipts.find? (·.id == c.id) with
  | some old => if old = c then .ok s else .error "driver-operation-conflict"
  | none =>
    if c.expected ≠ s.version then .error "driver-stale-shift"
    else if !allowed s.state c.action then .error "driver-invalid-transition"
    else if c.action ≠ .review ∧ (c.gap.isSome ∨ c.reviewed.isSome) then .error "invalid"
    else if c.action = .review then
      match s.gaps.find? (some ·.id == c.gap) with
      | none => .error "driver-gap-missing"
      | some g =>
        if g.reviewed.isSome then .error "driver-gap-already-reviewed"
        else if c.reviewed.isNone ∧ s.state ≠ .recovery then .error "invalid"
        else
          let extra := c.reviewed.getD 0
          let gaps := s.gaps.map fun x => if x.id = g.id then { x with reviewed := c.reviewed } else x
          .ok (s.accept c { s with state := .paused, last := some c.clock, active := s.active + extra,
                                   stated := s.stated + extra, gaps })
    else match s.last with
      | none => .ok (s.accept c { s with state := c.action.leads, last := some c.clock })
      | some last => match broken p s.state c.action last c.clock with
        | some reason =>
          if 50 ≤ s.gaps.length then .error "driver-gap-review-required"
          else .ok (s.accept c { s with state := .recovery, last := some c.clock,
                                        gaps := s.gaps ++ [⟨c.id, reason, none⟩] })
        | none => .ok (s.accept c { s with state := c.action.leads, last := some c.clock,
                                           active := if s.state = .running then s.active + (c.clock.mono - last.mono)
                                                     else s.active })

def Shift.step (p : Policy) (s : Shift) (c : Command) : Shift := match s.apply p c with | .ok t => t | .error _ => s
def Shift.run (p : Policy) (s : Shift) (list : List Command) : Shift := list.foldl (Shift.step p) s

/-- What one command can do to the time: nothing, the exact time of the monotonic clock of one boot while the
activity ran, or what a person stated in a review. -/
theorem time_moves (p : Policy) (s t : Shift) (c : Command) (h : s.apply p c = .ok t) :
    t = s ∨ (t.last = some c.clock ∧
      ((t.active = s.active ∧ t.stated = s.stated) ∨
        (∃ last, s.last = some last ∧ s.state = .running ∧ broken p s.state c.action last c.clock = none ∧
          t.active = s.active + (c.clock.mono - last.mono) ∧ t.stated = s.stated) ∨
        (c.action = .review ∧ t.active - s.active = c.reviewed.getD 0 ∧ t.stated - s.stated = c.reviewed.getD 0))) := by
  simp only [Shift.apply] at h
  split at h
  · split at h
    · simp only [Except.ok.injEq] at h; exact .inl h.symm
    · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · split at h
        · simp at h
        · refine .inr ?_
          split at h
          · rename_i review
            split at h
            · simp at h
            · split at h
              · simp at h
              · split at h
                · simp at h
                · simp only [Except.ok.injEq] at h; subst h
                  exact ⟨rfl, .inr (.inr ⟨review, by simp only [Shift.accept]; omega,
                    by simp only [Shift.accept]; omega⟩)⟩
          · split at h
            · simp only [Except.ok.injEq] at h; subst h; exact ⟨rfl, .inl ⟨rfl, rfl⟩⟩
            · rename_i last known
              split at h
              · split at h
                · simp at h
                · simp only [Except.ok.injEq] at h; subst h; exact ⟨rfl, .inl ⟨rfl, rfl⟩⟩
              · rename_i whole
                simp only [Except.ok.injEq] at h; subst h
                by_cases r : s.state = .running
                · exact ⟨rfl, .inr (.inl ⟨last, known, r, whole, by simp [Shift.accept, r], rfl⟩)⟩
                · exact ⟨rfl, .inl ⟨by simp [Shift.accept, r], rfl⟩⟩

/-- Time that counts without a person was measured in one boot, while the activity ran, by a clock that agreed with
the clock of the phone, and without a missing checkpoint. -/
@[rule "BR-TIME-005"]
theorem only_the_monotonic_clock_of_one_boot_counts (p : Policy) (s t : Shift) (c : Command)
    (h : s.apply p c = .ok t) (more : t.active ≠ s.active) (alone : c.action ≠ .review) :
    ∃ last, s.last = some last ∧ s.state = .running ∧ last.boot = c.clock.boot ∧
      t.active - s.active = c.clock.mono - last.mono ∧ 0 ≤ c.clock.mono - last.mono ∧
      c.clock.mono - last.mono ≤ p.maximumGap ∧
      (c.clock.wall - last.wall) - (c.clock.mono - last.mono) ≤ p.tolerance ∧
      (c.clock.mono - last.mono) - (c.clock.wall - last.wall) ≤ p.tolerance := by
  rcases time_moves p s t c h with same | ⟨_, same | ⟨last, known, runs, whole, adds, _⟩ | ⟨review, _⟩⟩
  · exact absurd (by rw [same]) more
  · exact absurd same.1 more
  · simp only [broken] at whole
    split at whole
    · simp at whole
    · split at whole
      · simp at whole
      · rename_i boot
        split at whole
        · simp at whole
        · split at whole
          · simp at whole
          · rename_i steady close
            simp only [not_or, Int.not_lt] at steady
            simp only [runs, true_and, Int.not_lt] at close
            exact ⟨last, known, runs, Decidable.not_not.mp boot, by omega, by omega, close, by omega, by omega⟩
  · exact absurd review alone

/-- A reboot, a changed clock or a missing checkpoint adds no time: it opens a gap that waits for a person. -/
@[rule "BR-TIME-005"]
theorem a_broken_clock_opens_a_gap_and_adds_nothing (p : Policy) (s t : Shift) (c : Command) (last : Clock)
    (reason : String) (h : s.apply p c = .ok t) (new : s.receipts.find? (·.id == c.id) = none)
    (alone : c.action ≠ .review) (known : s.last = some last)
    (bad : broken p s.state c.action last c.clock = some reason) :
    t.state = .recovery ∧ t.active = s.active ∧ t.stated = s.stated ∧ t.gaps = s.gaps ++ [⟨c.id, reason, none⟩] := by
  simp only [Shift.apply, new, alone, known, bad, ite_false] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · split at h
        · simp at h
        · simp only [Except.ok.injEq] at h; subst h; exact ⟨rfl, rfl, rfl, rfl⟩

/-- In one boot the activity never counts more than the monotonic clock from its first to its last command, plus what
a person stated. However often the clock of the phone is changed, it adds nothing. -/
@[rule "BR-TIME-005"]
theorem the_work_fits_between_the_first_and_the_last_command (p : Policy) (list : List Command) (first : Int)
    (s : Shift) (started : ∀ l, s.last = some l → first ≤ l.mono ∧ s.active - s.stated ≤ l.mono - first)
    (none_ : s.last = none → s.active - s.stated ≤ 0) (later : Int)
    (reach : ∀ l, s.last = some l → l.mono ≤ later) (start : first ≤ later)
    (forward : ∀ c ∈ list, first ≤ c.clock.mono ∧ c.clock.mono ≤ later)
    (inOrder : (list.map (·.clock.mono)).Pairwise (· ≤ ·))
    (follows : ∀ l, s.last = some l → ∀ c ∈ list, l.mono ≤ c.clock.mono) :
    (s.run p list).active - (s.run p list).stated ≤ later - first := by
  induction list generalizing s with
  | nil =>
    show s.active - s.stated ≤ later - first
    cases l : s.last with
    | none => have := none_ l; omega
    | some x => have := started x l; have := reach x l; omega
  | cons c rest ih =>
    simp only [List.map_cons, List.pairwise_cons] at inOrder
    have here := forward c (by simp)
    have rest_ : ∀ x ∈ rest, first ≤ x.clock.mono ∧ x.clock.mono ≤ later :=
      fun x m => forward x (List.mem_cons_of_mem _ m)
    show ((s.step p c).run p rest).active - ((s.step p c).run p rest).stated ≤ later - first
    simp only [Shift.step]
    split
    · rename_i t ok
      rcases time_moves p s t c ok with same | ⟨seen, moved⟩
      · subst same
        exact ih t started none_ reach rest_ inOrder.2 fun l is x m => follows l is x (List.mem_cons_of_mem _ m)
      · have small : t.active - t.stated ≤ c.clock.mono - first := by
          rcases moved with ⟨a, b⟩ | ⟨last, known, _, _, a, b⟩ | ⟨_, a, b⟩
          · rw [a, b]
            cases l : s.last with
            | none => have := none_ l; omega
            | some x => have := started x l; have := follows x l c (by simp); omega
          · have := started last known; omega
          · have : t.active - t.stated = s.active - s.stated := by omega
            rw [this]
            cases l : s.last with
            | none => have := none_ l; omega
            | some x => have := started x l; have := follows x l c (by simp); omega
        refine ih t (fun l is => ?_) (fun n => by rw [seen] at n; simp at n) (fun l is => ?_) rest_ inOrder.2
          (fun l is x m => ?_)
        · rw [seen] at is; simp only [Option.some.injEq] at is; subst is; exact ⟨here.1, small⟩
        · rw [seen] at is; simp only [Option.some.injEq] at is; subst is; exact here.2
        · rw [seen] at is; simp only [Option.some.injEq] at is; subst is
          exact inOrder.1 _ (List.mem_map_of_mem m)
    · exact ih s started none_ reach rest_ inOrder.2 fun l is x m => follows l is x (List.mem_cons_of_mem _ m)

/-- The same command sent twice counts once. -/
@[rule "BR-TIME-005"]
theorem a_repeated_command_counts_once (p : Policy) (s t : Shift) (c : Command) (h : s.apply p c = .ok t) :
    t.apply p c = .ok t := by
  by_cases seen : s.receipts.find? (·.id == c.id) = none
  · have kept : t.receipts = (c :: s.receipts).take 50 := by
      simp only [Shift.apply, seen] at h
      repeat' split at h
      all_goals first
        | (simp at h; done)
        | (simp only [Except.ok.injEq] at h; subst h; rfl)
    have found : t.receipts.find? (·.id == c.id) = some c := by simp [kept]
    simp only [Shift.apply, found, ite_true]
  · obtain ⟨old, is⟩ := Option.ne_none_iff_exists'.mp seen
    simp only [Shift.apply, is] at h
    split at h
    · simp only [Except.ok.injEq] at h; subst h
      rename_i same
      simp only [Shift.apply, is, same, ite_true]
    · simp at h

/-! ### Cases for the code -/

def State.code : State → String
  | ready => "READY" | running => "RUNNING" | paused => "PAUSED" | closed => "CLOSED" | recovery => "RECOVERY_REQUIRED"

def Action.code : Action → String
  | start => "START" | pause => "PAUSE" | resume => "RESUME" | end_ => "END" | checkpoint => "CHECKPOINT"
  | recover => "RECOVER" | review => "REVIEW_GAP"

def orNull (n : Option Int) : Json := match n with | some x => toJson x | none => .null

def Command.json (c : Command) : Json := Json.mkObj [("id", c.id), ("action", c.action.code), ("expected", c.expected),
  ("boot", c.clock.boot), ("mono", toJson c.clock.mono), ("wall", toJson c.clock.wall),
  ("gap", match c.gap with | some g => toJson g | none => .null), ("reviewed", orNull c.reviewed)]

def answers (p : Policy) (s : Shift) : List Command → List String
  | [] => []
  | c :: rest => (match s.apply p c with | .ok _ => "" | .error e => e) :: answers p (s.step p c) rest

/-- Whole seconds, only when no gap waits for a review. -/
def Shift.complete (s : Shift) : Option Int := if s.gaps.all (·.reviewed.isSome) then some (s.active / 1000) else none

def shiftCase (list : List Command) : Json :=
  let p : Policy := ⟨60000, 2000⟩
  let s := fresh.run p list
  vector (Json.mkObj [("maximumGap", toJson p.maximumGap), ("tolerance", toJson p.tolerance),
      ("commands", Json.arr (list.map (·.json)).toArray)])
    (Json.mkObj [("answers", toJson (answers p fresh list)), ("state", s.state.code), ("version", s.version),
      ("active", toJson s.active), ("stated", toJson s.stated), ("complete", orNull s.complete),
      ("gaps", Json.arr (s.gaps.map fun g => Json.mkObj [("id", g.id), ("reason", g.reason),
        ("reviewed", orNull g.reviewed)]).toArray)])

def shiftCases : Array Json :=
  let at_ (n : Nat) (a : Action) (mono wall : Int) (boot : Nat := 1) : Command :=
    ⟨n, a, n - 1, ⟨boot, mono, wall⟩, none, none⟩
  let review (n gap : Nat) (reviewed : Option Int) (mono wall : Int) (boot : Nat := 1) : Command :=
    ⟨n, .review, n - 1, ⟨boot, mono, wall⟩, some gap, reviewed⟩
  let begin_ := at_ 1 .start 1000 500000
  let paused := [begin_, at_ 2 .pause 31000 530000]
  let gone := [begin_, at_ 2 .checkpoint 500 531000 2]
  let actions : List Action := [.start, .pause, .resume, .end_, .checkpoint, .recover, .review]
  -- Each action from each state.
  ([[], [begin_], paused, gone, [begin_, at_ 2 .end_ 31000 530000]].flatMap fun list => actions.map fun a =>
      list ++ [at_ (list.length + 1) a 41000 540000]) ++
  -- One step of a running activity: the checkpoint, the change of the clock, the boot.
  (([(1000, 500000), (1001, 500001), (61000, 560000), (61001, 560001), (999, 500000), (1001, 499999), (31000, 532000),
      (31000, 532001), (31000, 528000), (31000, 527999), (31000, 4000000), (31000, 0)] : List (Int × Int)).flatMap
    fun (mono, wall) => [Action.checkpoint, .pause, .end_].map fun a => [begin_, at_ 2 a mono wall]) ++
  -- While it is paused a long time is no gap, and it counts nothing.
  [ paused ++ [at_ 3 .resume 9000000 9499000],
    paused ++ [at_ 3 .resume 9000000 9499000, at_ 4 .pause 9010000 9509000],
    paused ++ [at_ 3 .resume 41000 940000], paused ++ [at_ 3 .resume 100 540000 2],
    paused ++ [at_ 3 .recover 41000 540000],
    [begin_, at_ 2 .recover 31000 530000], [begin_, at_ 2 .checkpoint 31000 530000, at_ 3 .checkpoint 61000 560000],
    -- The review: stated time, no statement, zero, the wrong gap, twice.
    gone ++ [review 3 2 (some 5000) 600 531100 2], gone ++ [review 3 2 none 600 531100 2],
    gone ++ [review 3 2 (some 0) 600 531100 2], gone ++ [review 3 9 (some 5000) 600 531100 2],
    gone ++ [review 3 2 (some 5000) 600 531100 2, review 4 2 (some 5000) 700 531200 2],
    gone ++ [review 3 2 none 600 531100 2, review 4 2 (some 5000) 700 531200 2],
    gone ++ [review 3 2 none 600 531100 2, review 4 2 none 700 531200 2],
    gone ++ [review 3 2 none 600 531100 2, at_ 4 .resume 700 531200 2, at_ 5 .end_ 10700 541200 2],
    gone ++ [review 3 2 (some 5000) 600 531100 2, at_ 4 .resume 700 531200 2, at_ 5 .end_ 10700 541200 2],
    -- The same command again, another one with its identity, and an old version.
    [begin_, begin_], paused ++ [at_ 2 .pause 31000 530000], paused ++ [at_ 2 .pause 32000 531000],
    paused ++ [{ at_ 3 .resume 41000 540000 with expected := 1 }],
    paused ++ [{ at_ 3 .resume 41000 540000 with expected := 3 }],
    -- Only a review names a gap or states time.
    [{ begin_ with gap := some 1 }],
    [begin_, { at_ 2 .pause 31000 530000 with reviewed := some 5000 }] ] |>.map shiftCase |>.toArray

def vectors : List Vectors := [⟨"money/shift-clock", ["BR-TIME-005"], shiftCases⟩]

end Abastevo.MoneyShift

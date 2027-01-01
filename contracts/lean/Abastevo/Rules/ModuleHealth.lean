import Abastevo.Kernel.Contract

/-! When a module of the product is told to be broken (`docs/operations/module-health.md`). -/

namespace Abastevo.ModuleHealth

open Lean

inductive Level | healthy | degraded | broken
  deriving DecidableEq, Repr

namespace Level
def all : List Level := [.healthy, .degraded, .broken]
def code : Level → String | healthy => "HEALTHY" | degraded => "DEGRADED" | broken => "BROKEN"
def rank : Level → Nat | healthy => 0 | degraded => 1 | broken => 2
end Level

/-! ### One look at the answers of a module -/

structure Answers where
  answered : Nat
  failed : Nat
  slow : Nat

/-- `modulehealth.JudgeAnswers`. `answered` includes the failed and the slow ones. -/
def judge (a : Answers) : Level :=
  if (3 ≤ a.failed ∧ a.failed = a.answered) ∨ (5 ≤ a.failed ∧ a.answered ≤ a.failed * 5) then .broken
  else if (3 ≤ a.failed ∧ a.answered ≤ a.failed * 50) ∨ (5 ≤ a.slow ∧ a.answered ≤ a.slow * 4) then .degraded
  else .healthy

/-- One or two failures say nothing about a module, however few people use it. -/
@[rule "B-BR-MODULE-03"]
theorem two_failures_are_not_an_incident (a : Answers) (f : a.failed ≤ 2) (s : a.slow ≤ 4) : judge a = .healthy := by
  have h1 : ¬ (3 ≤ a.failed) := by omega
  have h2 : ¬ (5 ≤ a.failed) := by omega
  have h3 : ¬ (5 ≤ a.slow) := by omega
  simp [judge, h1, h2, h3]

/-- A module that fails every request is broken from the third one, also with little use. -/
@[rule "B-BR-MODULE-03"]
theorem always_failing_is_broken (a : Answers) (f : 3 ≤ a.failed) (e : a.failed = a.answered) : judge a = .broken := by
  have c : (3 ≤ a.failed ∧ a.failed = a.answered) ∨ (5 ≤ a.failed ∧ a.answered ≤ a.failed * 5) := .inl ⟨f, e⟩
  simp only [judge, c, ↓reduceIte]

/-- More failures among the same answers never look better. -/
@[rule "B-BR-MODULE-03"]
theorem more_failures_never_look_better (n s f g : Nat) (h : f ≤ g) (b : judge ⟨n, f, s⟩ = .broken) (le : g ≤ n) :
    judge ⟨n, g, s⟩ = .broken := by
  have c : (3 ≤ f ∧ f = n) ∨ (5 ≤ f ∧ n ≤ f * 5) := by
    simp only [judge] at b
    split at b
    · assumption
    · split at b <;> cases b
  have d : (3 ≤ g ∧ g = n) ∨ (5 ≤ g ∧ n ≤ g * 5) := by omega
  simp only [judge, d, ↓reduceIte]

/-! ### From looks to incidents -/

/-- What one look says. `none`: the look itself failed and says nothing. -/
abbrev Look := Option Level

structure Watch where
  opened : Bool
  level : Level
  bad : Nat
  clean : Nat
  deriving DecidableEq, Repr

inductive Event | none | opened | worse | closed
  deriving DecidableEq, Repr

def Event.code : Event → String | none => "" | opened => "OPENED" | worse => "WORSE" | closed => "CLOSED"

/-- Clean looks in a row that end an incident. -/
def cleanToClose : Nat := 3
/-- The counters stop here: they only have to pass the limits. -/
def cap : Nat := 1000

/-- `modulehealth.Watch.Next`. `confirm` is how many bad looks in a row open an incident. -/
def next (confirm : Nat) (w : Watch) : Look → Watch × Event
  | none => (w, .none)
  | some .healthy =>
    let clean := min (w.clean + 1) cap
    if w.opened = true ∧ cleanToClose ≤ clean then (⟨false, .healthy, 0, clean⟩, .closed)
    else (⟨w.opened, w.level, 0, clean⟩, .none)
  | some level =>
    let bad := min (w.bad + 1) cap
    if w.opened = true then
      if w.level.rank < level.rank then (⟨true, level, bad, 0⟩, .worse) else (⟨true, w.level, bad, 0⟩, .none)
    else if confirm ≤ bad then (⟨true, level, bad, 0⟩, .opened)
    else (⟨false, .healthy, bad, 0⟩, .none)

/-- A look that failed neither opens nor closes anything. -/
@[rule "B-BR-MODULE-04"]
theorem unknown_changes_nothing (c : Nat) (w : Watch) : next c w none = (w, .none) := rfl

/-! ### A check that does not answer -/

/-- Looks in a row that must fail before a person hears of it. -/
def blindToTell : Nat := 3

/-- `modulehealth.nextBlind`: the looks in a row that failed. -/
def nextBlind (blind : Nat) : Look → Nat
  | none => min (blind + 1) cap
  | some _ => 0

/-- The alert `modules_blind` names the check. -/
def told (blind : Nat) : Bool := decide (blindToTell ≤ blind)

theorem told_iff (blind : Nat) : told blind = true ↔ 3 ≤ blind := by unfold told; rw [decide_eq_true_iff]; rfl

def blinds (blind : Nat) (ls : List Look) : Nat := ls.foldl nextBlind blind

/-- One or two failed looks between answers are no news, whatever came before them. -/
@[rule "B-BR-MODULE-10"]
theorem two_failed_looks_are_not_told (b : Nat) (l : Level) :
    told (blinds b [some l, none]) = false ∧ told (blinds b [some l, none, none]) = false := by
  simp [blinds, nextBlind, told, blindToTell, cap]

/-- A check that does not answer is always told, at the third look. -/
@[rule "B-BR-MODULE-10"]
theorem three_failed_looks_are_told (b : Nat) : told (blinds b [none, none, none]) = true := by
  rw [told_iff]; simp only [blinds, List.foldl, nextBlind, cap]; omega

/-- While it does not answer it stays told. -/
@[rule "B-BR-MODULE-10"]
theorem a_failed_look_keeps_it_told (b : Nat) (h : told b = true) : told (nextBlind b none) = true := by
  rw [told_iff] at h ⊢; simp only [nextBlind, cap]; omega

/-- One answer, also a bad one, ends it: from there the incident of the module speaks. -/
@[rule "B-BR-MODULE-10"]
theorem an_answer_ends_it (b : Nat) (l : Level) : told (nextBlind b (some l)) = false := rfl

/-- Minutes between two looks while something is wrong. -/
def interval : Nat := 5
/-- The most minutes between two looks of a check that does not answer and that a person knows about. -/
def blindPace : Nat := 60

/-- `modulehealth.pace`, in minutes. -/
def pace (every bad : Nat) (opened : Bool) (blind : Nat) : Nat :=
  if blindToTell ≤ blind then min every blindPace
  else if 0 < blind ∨ 0 < bad ∨ opened = true then min every interval
  else every

/-- Nothing makes a check wait longer than its contract says. -/
@[rule "B-BR-MODULE-10"]
theorem never_later_than_the_contract (e b : Nat) (o : Bool) (n : Nat) : pace e b o n ≤ e := by
  simp only [pace]; repeat' split
  all_goals omega

/-- The looks that decide whether a failure is told come five minutes apart, also for a daily check. -/
@[rule "B-BR-MODULE-10"]
theorem a_failed_look_is_repeated_soon (e b : Nat) (o : Bool) (n : Nat) (h : 0 < n) (t : told n = false) :
    pace e b o n ≤ interval := by
  simp only [told, decide_eq_false_iff_not] at t
  simp only [pace, t, h, true_or, ↓reduceIte]
  omega

/-- A question that always runs out of time goes back to its own interval, or to one hour when
that is longer: the watch is not a load. -/
@[rule "B-BR-MODULE-05"]
theorem a_told_check_is_not_a_load (e b : Nat) (o : Bool) (n : Nat) (h : told n = true) :
    pace e b o n = min e blindPace := by
  simp only [told, decide_eq_true_eq] at h
  simp only [pace, h, ↓reduceIte]

/-- An incident is told once: it cannot open while it is open. -/
@[rule "B-BR-MODULE-04"]
theorem an_open_incident_never_opens_again (c : Nat) (w : Watch) (l : Look) (h : w.opened = true) :
    (next c w l).2 ≠ .opened := by
  cases l with
  | none => simp [next]
  | some level => cases level <;> simp only [next, h] <;> (repeat' split) <;> simp_all

/-- With two looks to confirm, one bad look between good ones never opens an incident. -/
@[rule "B-BR-MODULE-04"]
theorem one_bad_look_never_opens (w : Watch) (l : Look) (c : Nat) (h : 2 ≤ c) (b : w.bad = 0) :
    (next c w l).2 ≠ .opened := by
  cases l with
  | none => simp [next]
  | some level =>
    have : ¬ c ≤ min (0 + 1) cap := by simp only [cap]; omega
    cases level <;> simp only [next, b] <;> (repeat' split) <;> simp_all

/-- A bad look never closes an incident. -/
@[rule "B-BR-MODULE-04"]
theorem a_bad_look_never_closes (c : Nat) (w : Watch) (level : Level) (h : level ≠ .healthy) (o : w.opened = true) :
    (next c w (some level)).1.opened = true ∧ (next c w (some level)).2 ≠ .closed := by
  cases level <;> simp only [next, o] <;> (repeat' split) <;> simp_all

/-- Looks one after the other. -/
def looks (c : Nat) (w : Watch) (ls : List Look) : Watch := ls.foldl (fun w l => (next c w l).1) w

theorem a_clean_look (c : Nat) (w : Watch) :
    (next c w (some .healthy)).1.clean = min (w.clean + 1) cap ∧
    ((next c w (some .healthy)).1.opened = true → w.opened = true ∧ min (w.clean + 1) cap < cleanToClose) := by
  simp only [next]
  split
  · exact ⟨rfl, by simp⟩
  · rename_i h
    refine ⟨rfl, fun o => ⟨o, ?_⟩⟩
    exact Nat.lt_of_not_le fun le => h ⟨o, le⟩

/-- Three clean looks in a row end every incident. -/
@[rule "B-BR-MODULE-04"]
theorem three_clean_looks_close (c : Nat) (w : Watch) :
    (looks c w [some .healthy, some .healthy, some .healthy]).opened = false := by
  simp only [looks, List.foldl]
  generalize h1 : (next c w (some .healthy)).1 = w1
  generalize h2 : (next c w1 (some .healthy)).1 = w2
  have a1 := a_clean_look c w
  have a2 := a_clean_look c w1
  have a3 := a_clean_look c w2
  rw [h1] at a1; rw [h2] at a2
  cases o : (next c w2 (some .healthy)).1.opened with
  | false => rfl
  | true =>
    have last := (a3.2 o).2
    simp only [cleanToClose, cap] at last a1 a2
    omega

/-- An incident that is open only gets worse or ends; its level never falls on the way. -/
@[rule "B-BR-MODULE-04"]
theorem the_level_never_falls_while_open (c : Nat) (w : Watch) (l : Look) (o : w.opened = true)
    (s : (next c w l).1.opened = true) : w.level.rank ≤ (next c w l).1.level.rank := by
  cases l with
  | none => simp [next]
  | some level => cases level <;> simp only [next, o] at s ⊢ <;> (repeat' split) <;> simp_all <;> omega

/-! ### Cases for the code -/

def answerCases : Array Json :=
  ([(0, 0, 0), (1, 1, 0), (2, 2, 0), (3, 3, 0), (4, 3, 0), (4, 4, 0), (24, 5, 0), (25, 5, 0), (26, 5, 0), (30, 6, 0),
    (31, 6, 0), (100, 2, 0), (149, 3, 0), (150, 3, 0), (151, 3, 0), (1000, 20, 0), (1001, 20, 0), (1000, 199, 0),
    (1000, 200, 0), (20, 0, 4), (20, 0, 5), (21, 0, 5), (100, 0, 24), (100, 0, 25), (100, 0, 26), (25, 5, 25),
    (3, 3, 3), (1000000, 200000, 0), (1000000, 19999, 0)] : List (Nat × Nat × Nat)).toArray.map fun (n, f, s) =>
    vector (Json.mkObj [("answered", n), ("failed", f), ("slow", s)]) (judge ⟨n, f, s⟩).code

def Watch.json (w : Watch) : Json :=
  Json.mkObj [("open", w.opened), ("level", w.level.code), ("bad", w.bad), ("clean", w.clean)]

def watchCases : Array Json :=
  let starts : List Watch := [⟨false, .healthy, 0, 0⟩, ⟨false, .healthy, 1, 0⟩, ⟨false, .healthy, 0, 2⟩, ⟨false, .healthy, 0, cap⟩,
    ⟨true, .degraded, 1, 0⟩, ⟨true, .degraded, 0, 1⟩, ⟨true, .degraded, 0, 2⟩, ⟨true, .broken, 2, 0⟩, ⟨true, .broken, 0, 2⟩, ⟨true, .broken, cap, 0⟩]
  let seen : List Look := [none, some .healthy, some .degraded, some .broken]
  (starts.flatMap fun w => seen.flatMap fun l => [1, 2].map fun (c : Nat) =>
    let after := next c w l
    vector (Json.mkObj [("watch", w.json), ("look", (l.map Level.code).getD "UNKNOWN"), ("confirm", c)])
      (Json.mkObj [("watch", after.1.json), ("event", after.2.code)])).toArray

def blindCases : Array Json :=
  ([0, 1, 2, 3, cap - 1, cap].flatMap fun b => ([none, some .healthy, some .degraded, some .broken] : List Look).map fun l =>
    let after := nextBlind b l
    vector (Json.mkObj [("blind", (b : Nat)), ("look", (l.map Level.code).getD "UNKNOWN")])
      (Json.mkObj [("blind", after), ("told", told after)])).toArray

def paceCases : Array Json :=
  ([5, 60, 1440].flatMap fun e => ([(0, false), (1, false), (0, true), (2, true)] : List (Nat × Bool)).flatMap fun (b, o) =>
    [0, 1, 2, 3, cap].map fun n =>
    vector (Json.mkObj [("every", (e : Nat)), ("bad", b), ("open", o), ("blind", (n : Nat))]) (pace e b o n)).toArray

def vectors : List Vectors :=
  [ ⟨"module-health/answers", ["B-BR-MODULE-03"], answerCases⟩,
    ⟨"module-health/watch", ["B-BR-MODULE-04"], watchCases⟩,
    ⟨"module-health/blind", ["B-BR-MODULE-10"], blindCases⟩,
    ⟨"module-health/pace", ["B-BR-MODULE-05", "B-BR-MODULE-10"], paceCases⟩ ]

end Abastevo.ModuleHealth

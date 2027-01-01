import Abastevo.Kernel.Contract

/-! The state of a data source on one day, and what an alert says of it (`docs/operations/source-health.md`,
B-BR-HEALTH-02, 03, 05, 08 and 09). Days are counted from any one day. -/

namespace Abastevo.PricesHealth

open Lean (Json toJson)

/-! ### The age of the data -/

/-- The days after `from_` and up to `n` days later that count for the age. -/
def age (paused : Nat → Bool) (from_ : Nat) : Nat → Nat
  | 0 => 0
  | n + 1 => age paused from_ n + if paused (from_ + n + 1) then 0 else 1

/-- `Limit.passed`: more days than the limit went by. -/
def passed (paused : Nat → Bool) (limit from_ day : Nat) : Bool := decide (limit < age paused from_ (day - from_))

theorem age_without_a_pause (from_ n : Nat) : age (fun _ => false) from_ n = n := by
  induction n with
  | zero => rfl
  | succ n ih => simp [age, ih]

/-- A source is late on the day after its limit, and not on it. -/
@[rule "B-BR-HEALTH-03"]
theorem late_on_the_day_after_the_limit (limit from_ day : Nat) :
    passed (fun _ => false) limit from_ day = true ↔ from_ + limit < day := by
  simp only [passed, age_without_a_pause, decide_eq_true_eq]; omega

/-- A day of the year-end pause makes nothing older. -/
@[rule "B-BR-HEALTH-03"]
theorem a_day_of_the_pause_does_not_count (paused : Nat → Bool) (limit from_ day : Nat) (a : from_ ≤ day)
    (h : paused (day + 1) = true) : passed paused limit from_ (day + 1) = passed paused limit from_ day := by
  have e : day + 1 - from_ = (day - from_) + 1 := by omega
  have p : paused (from_ + (day - from_) + 1) = true := by
    have : from_ + (day - from_) + 1 = day + 1 := by omega
    rw [this]; exact h
  simp [passed, e, age, p]

/-- With the pause, a source is late when more days outside it than the limit went by after its data. -/
@[rule "B-BR-HEALTH-03"]
theorem late_when_more_days_outside_the_pause_went_by (paused : Nat → Bool) (limit from_ day : Nat) :
    passed paused limit from_ day = true ↔
      limit < ((List.range (day - from_)).filter fun n => !paused (from_ + n + 1)).length := by
  have count : ∀ n, age paused from_ n = ((List.range n).filter fun n => !paused (from_ + n + 1)).length := by
    intro n; induction n with
    | zero => rfl
    | succ n ih => rw [age, ih, List.range_succ]; cases h : paused (from_ + n + 1) <;> simp [h]
  simp [passed, count]

/-- A source that is late stays late until newer data comes. -/
@[rule "B-BR-HEALTH-03"]
theorem late_stays_late (paused : Nat → Bool) (limit from_ day later : Nat) (a : day ≤ later)
    (h : passed paused limit from_ day = true) : passed paused limit from_ later = true := by
  have more : ∀ n k, age paused from_ n ≤ age paused from_ (n + k) := by
    intro n k; induction k with
    | zero => exact Nat.le_refl _
    | succ k ih => rw [← Nat.add_assoc, age]; omega
  have m := more (day - from_) (later - from_ - (day - from_))
  have e : day - from_ + (later - from_ - (day - from_)) = later - from_ := by omega
  simp only [passed, decide_eq_true_eq] at *
  rw [e] at m; omega

/-! ### The state -/

inductive Answer | nothing | fine | newer | changed | silent
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | nothing => "" | fine => "ok" | newer => "newer-edition" | changed => "no-week-links" | silent => "not-answering"

inductive State | first | held | changed | unreachable | late | healthy | off
  deriving DecidableEq, Repr

def State.code : State → String
  | first => "" | held => "HELD" | changed => "CHANGED" | unreachable => "UNREACHABLE" | late => "LATE"
  | healthy => "HEALTHY" | off => "OFF"

structure Source where
  /-- The greatest age in days; none for a source without a date. -/
  limit : Option Nat := some 11
  /-- A newer edition has one night to arrive. -/
  secondDay : Bool := true
  deriving DecidableEq, Repr

structure Signal where
  off : Bool := false
  served : Bool := true
  held : List String := []
  loaded : Option Nat := some 0
  /-- A reason to be old before the limit, as the price of diesel. -/
  moved : Bool := false
  second : Bool := false
  deriving DecidableEq, Repr

/-- The check of the day before; the first one has no state. -/
structure Before where
  state : State := .first
  reason : String := ""
  since : Nat := 0
  answer : Answer := .nothing
  failed : Nat := 0
  loaded : Option Nat := none
  deriving DecidableEq, Repr

structure Check where
  state : State
  reason : String
  since : Nat
  answer : Answer
  failed : Nat
  deriving DecidableEq, Repr

/-- How many checks in a row have no answer. A source that is off is not asked. -/
def failed (g : Signal) (a : Answer) (b : Before) : Nat := if g.off then 0 else if a = .silent then b.failed + 1 else 0

/-- The last answer that said something. -/
def answered (g : Signal) (a : Answer) (b : Before) : Answer :=
  if g.off then .nothing else if a = .silent then b.answer else a

def old (paused : Nat → Bool) (s : Source) (day : Nat) (g : Signal) : Bool :=
  match s.limit, g.loaded with
  | some limit, some from_ => passed paused limit from_ day
  | some _, none => true
  | none, _ => false

def newerCounts (s : Source) (g : Signal) (a : Answer) (b : Before) : Bool :=
  if 0 < failed g a b then b.reason == "newer-edition" && b.loaded == g.loaded
  else !s.secondDay || b.answer == .newer

/-- `judge`: the first state that fits, with its reason. -/
def judge (paused : Nat → Bool) (s : Source) (day : Nat) (g : Signal) (a : Answer) (b : Before) : State × String :=
  match g.held with
  | reason :: _ => (.held, reason)
  | [] =>
    if g.off then
      if g.served = false then (.off, "switched-off")
      else if old paused s day g then (.late, "import-off") else (.healthy, "import-off")
    else if answered g a b = .changed then (.changed, "no-week-links")
    else if 3 ≤ failed g a b then (.unreachable, "not-answering")
    else if s.limit.isSome ∧ g.loaded = none then (.late, "never-loaded")
    else if old paused s day g then (.late, "older-than-limit")
    else if g.moved then (.late, "diesel-moved")
    else if answered g a b = .newer ∧ newerCounts s g a b then (.late, "newer-edition")
    else (.healthy, if g.second then "known-second-address" else "")

/-- `Decide`. -/
def decide_ (paused : Nat → Bool) (s : Source) (day : Nat) (g : Signal) (a : Answer) (b : Before) : Check :=
  let j := judge paused s day g a b
  ⟨j.1, j.2, if b.state = j.1 ∧ b.reason = j.2 then b.since else day, answered g a b, failed g a b⟩

variable (paused : Nat → Bool) (s : Source) (day : Nat) (g : Signal) (a : Answer) (b : Before)

/-- A file that waits for a decision comes before everything else. -/
@[rule "B-BR-HEALTH-02"]
theorem held_comes_first (h : g.held ≠ []) : (judge paused s day g a b).1 = .held := by
  unfold judge; cases e : g.held with
  | nil => exact absurd e h
  | cons => rfl

/-- Then a source that answers something else, however old its data is. -/
@[rule "B-BR-HEALTH-02"]
theorem changed_comes_second (h : g.held = []) (o : g.off = false) (c : a = .changed) :
    (judge paused s day g a b).1 = .changed := by subst c; simp [judge, h, o, answered]

/-- Three checks in a row without an answer, and not two. -/
@[rule "B-BR-HEALTH-02"]
theorem unreachable_needs_three_checks_in_a_row (h : (judge paused s day g a b).1 = .unreachable) :
    a = .silent ∧ 2 ≤ b.failed := by
  unfold judge at h
  split at h
  · cases h
  · by_cases o : g.off = true
    · simp only [o, ite_true] at h; split at h
      · cases h
      · split at h <;> cases h
    · by_cases c : answered g a b = .changed
      · simp [o, c] at h
      · by_cases f : 3 ≤ failed g a b
        · unfold failed at f; simp only [o] at f
          by_cases q : a = .silent
          · simp [q] at f; exact ⟨q, by omega⟩
          · simp [q] at f
        · simp only [o, c, f, ite_false] at h
          repeat' split at h
          all_goals cases h

/-- After it, unless the source said something else before it went away, it is told before the age of the data. -/
@[rule "B-BR-HEALTH-02"]
theorem unreachable_comes_before_late (h : g.held = []) (o : g.off = false) (q : a = .silent) (f : 2 ≤ b.failed)
    (c : b.answer ≠ .changed) : (judge paused s day g a b).1 = .unreachable := by
  have : 3 ≤ b.failed + 1 := by omega
  simp [judge, h, o, answered, failed, q, c, this]

/-- Old data, data that never came and an edition that did not arrive are late: healthy means none of them. -/
@[rule "B-BR-HEALTH-02"]
theorem healthy_means_that_no_other_state_fits (o : g.off = false) (h : (judge paused s day g a b).1 = .healthy) :
    g.held = [] ∧ answered g a b ≠ .changed ∧ failed g a b < 3 ∧ old paused s day g = false ∧ g.moved = false ∧
      ¬(answered g a b = .newer ∧ newerCounts s g a b = true) := by
  unfold judge at h
  split at h
  · cases h
  · next e =>
    refine ⟨e, ?_⟩
    by_cases c : answered g a b = .changed
    · simp [o, c] at h
    · by_cases f : 3 ≤ failed g a b
      · simp [o, c, f] at h
      · by_cases n : s.limit.isSome = true ∧ g.loaded = none
        · simp [o, c, f, n] at h
        · by_cases d : old paused s day g = true
          · simp [o, c, f, n, d] at h
          · by_cases m : g.moved = true
            · simp [o, c, f, n, d, m] at h
            · by_cases w : answered g a b = .newer ∧ newerCounts s g a b = true
              · simp [o, f, n, d, m, w] at h
              · exact ⟨c, by omega, by simpa using d, by simpa using m, w⟩

/-- One day without an answer neither ends nor repeats an alert: a source that answered something else stays so, since
the same day. -/
@[rule "B-BR-HEALTH-02"]
theorem a_day_without_an_answer_changes_no_alert (h : g.held = []) (o : g.off = false) (q : a = .silent)
    (c : b.answer = .changed) (s₀ : b.state = .changed) (r : b.reason = "no-week-links") :
    decide_ paused s day g a b = ⟨.changed, "no-week-links", b.since, .changed, b.failed + 1⟩ := by
  simp [decide_, judge, h, o, q, answered, failed, c, s₀, r]

/-- A source that is switched off is `OFF` only when people see nothing of it. -/
@[rule "B-BR-HEALTH-05"]
theorem off_means_that_nobody_sees_it (h : (judge paused s day g a b).1 = .off) : g.off = true ∧ g.served = false := by
  unfold judge at h
  split at h
  · cases h
  · cases o : g.off with
    | false =>
      simp only [o, Bool.false_eq_true, ite_false] at h
      repeat' split at h
      all_goals cases h
    | true => cases v : g.served with
      | false => exact ⟨rfl, rfl⟩
      | true => simp only [o, v, ite_true, Bool.true_eq_false, ite_false] at h; split at h <;> cases h

/-- While old data stays on the page it is judged by its age, with the reason `import-off`. -/
@[rule "B-BR-HEALTH-05"]
theorem what_is_still_seen_is_judged_by_its_age (h : g.held = []) (o : g.off = true) (v : g.served = true) :
    judge paused s day g a b = (if old paused s day g then .late else .healthy, "import-off") := by
  simp only [judge, h, o, v, ite_true, Bool.true_eq_false, ite_false]; split <;> simp_all

/-- What a source that is off would answer decides nothing. -/
@[rule "B-BR-HEALTH-05"]
theorem the_answer_of_a_source_that_is_off_is_not_used (o : g.off = true) (a₂ : Answer) (b₂ : Before) :
    judge paused s day g a b = judge paused s day g a₂ b₂ := by simp [judge, o]

/-! ### The price of diesel in the freight table -/

/-- `withDiesel`: more than 5% away from the price in the act; no price says nothing. -/
def dieselMoved (mean reference : Nat) : Bool :=
  decide (0 < mean ∧ reference * 5 < (max mean reference - min mean reference) * 100)

theorem moved_is_told (h : g.held = []) (o : g.off = false) (fresh : old paused s day g = false) (l : g.loaded ≠ none) :
    judge paused s day g .fine b = (.late, "diesel-moved") ↔ g.moved = true := by
  have a' : answered g .fine b = .fine := by simp [answered, o]
  have f' : failed g .fine b = 0 := by simp [failed, o]
  cases m : g.moved <;> cases q : g.second <;> simp [judge, h, o, a', f', fresh, l, m, q]

/-- The freight table is late when diesel S10 is more than 5% away, up or down, and it is not at 5%. -/
@[rule "B-BR-HEALTH-08"]
theorem the_freight_table_is_late_past_five_percent (mean reference : Nat) (m : 0 < mean) (h : g.held = [])
    (o : g.off = false) (fresh : old paused s day g = false) (l : g.loaded ≠ none) :
    judge paused s day { g with moved := dieselMoved mean reference } .fine b = (.late, "diesel-moved") ↔
      reference * 105 < mean * 100 ∨ mean * 100 < reference * 95 := by
  rw [moved_is_told paused s day { g with moved := dieselMoved mean reference } b h o fresh l]
  simp only [dieselMoved, m, true_and, decide_eq_true_eq]; omega

/-! ### What an alert says -/

/-- One source of the newest checks. -/
structure Told where
  survey : Bool
  state : State
  importOff : Bool
  deriving DecidableEq, Repr

/-- `unhealthySources` names a source, or says nothing of it. -/
def inTheList (t : Told) : Bool :=
  !(t.state == .healthy || t.state == .off || t.importOff) && !(t.survey && t.state == .held)

/-- `heldSurvey`, the rule that reminds every 24 hours. -/
def heldSurvey (l : List Told) : Bool := l.any fun t => t.survey && t.state == .held

/-- What somebody switched off is never told, and neither is a healthy source. -/
@[rule "B-BR-HEALTH-09"]
theorem what_is_switched_off_is_never_told (t : Told) (h : t.state = .off ∨ t.importOff = true ∨ t.state = .healthy) :
    inTheList t = false := by rcases h with h | h | h <;> simp [inTheList, h]

/-- Every other source with a problem is told, and a held survey by its own rule. -/
@[rule "B-BR-HEALTH-09"]
theorem every_problem_is_told_by_one_rule (t : Told) (n : t.importOff = false)
    (h : t.state = .held ∨ t.state = .changed ∨ t.state = .unreachable ∨ t.state = .late) :
    inTheList t = !(heldSurvey [t]) := by
  rcases h with h | h | h | h <;> cases t.survey <;> simp [inTheList, heldSurvey, h, n]

/-- The first two days without an answer are never told: on them a source that was well is still healthy. -/
@[rule "B-BR-HEALTH-09"]
theorem two_days_without_an_answer_are_not_told (h : g.held = []) (o : g.off = false) (n : b.failed < 2)
    (w : b.answer = .fine) (f : old paused s day g = false) (l : g.loaded ≠ none) (m : g.moved = false) :
    (judge paused s day g .silent b).1 = .healthy := by
  have : ¬ 3 ≤ b.failed + 1 := by omega
  simp [judge, h, o, answered, failed, w, this, f, l, m]

/-- `staleChecks`: no check at all, or the newest one is older than thirty hours. Seconds. -/
def stale (ages : List Nat) : Bool := match ages.min? with | none => true | some a => decide (30 * 3600 < a)

/-! ### Cases for the code. Day 0 is 2026-12-01, so the pause is from day 23 to day 31. -/

def yearEnd (d : Nat) : Bool := decide (23 ≤ d ∧ d ≤ 31)

def number (o : Option Nat) : Json := (o.map toJson).getD Json.null

def ageCases : Array Json :=
  ([(0, 11), (0, 10), (0, 1), (18, 11), (22, 10), (23, 3), (30, 2), (31, 1), (32, 4), (0, 60)].flatMap
    fun ((f, l) : Nat × Nat) =>
    [true, false].flatMap fun (p : Bool) => [0, 1, 2, 3, 4, 10, 11, 12, 13, 19, 20, 21, 60, 61, 69, 70].map
      fun (n : Nat) =>
      vector (Json.mkObj [("from", f), ("limit", l), ("pause", p), ("day", f + n)])
        (passed (if p then yearEnd else fun _ => false) l f (f + n))).toArray

def stateCase (s : Source) (day : Nat) (g : Signal) (a : Answer) (b : Before) : Json :=
  let c := decide_ (fun _ => false) s day g a b
  vector (Json.mkObj [("limit", number s.limit), ("second_day", s.secondDay), ("day", day), ("off", g.off),
      ("served", g.served), ("held", toJson g.held), ("loaded", number g.loaded), ("moved", g.moved),
      ("second", g.second), ("answer", a.code),
      ("before", Json.mkObj [("state", b.state.code), ("reason", b.reason), ("since", b.since),
        ("answer", b.answer.code), ("failed", b.failed), ("loaded", number b.loaded)])])
    (Json.mkObj [("state", c.state.code), ("reason", c.reason), ("since", c.since), ("answer", c.answer.code),
      ("failed", c.failed)])

def stateCases : Array Json :=
  let answers := [Answer.nothing, .fine, .newer, .changed, .silent]
  let befores : List Before :=
    [{}, ⟨.healthy, "", 3, .fine, 0, some 0⟩, ⟨.healthy, "", 3, .fine, 1, some 0⟩, ⟨.healthy, "", 3, .fine, 2, some 0⟩,
     ⟨.healthy, "", 9, .newer, 0, some 0⟩, ⟨.late, "newer-edition", 5, .newer, 0, some 0⟩,
     ⟨.late, "newer-edition", 5, .newer, 1, some 1⟩, ⟨.changed, "no-week-links", 4, .changed, 2, some 0⟩,
     ⟨.unreachable, "not-answering", 6, .fine, 3, some 0⟩]
  let on := answers.flatMap fun a => befores.flatMap fun b => [10, 12].map fun d => stateCase {} d {} a b
  let signals : List Signal :=
    [{ held := ["price-jump", "row-drop"] }, { held := ["row-drop"], off := true, served := false }, { off := true },
     { off := true, served := false }, { off := true, loaded := none }, { loaded := none }, { moved := true },
     { second := true }, { moved := true, second := true }]
  let others := signals.flatMap fun g => answers.flatMap fun a => [11, 12].flatMap fun d =>
    [({} : Before), ⟨.late, "import-off", 2, .fine, 2, some 0⟩].map fun b => stateCase {} d g a b
  let sources := [({ limit := none } : Source), { secondDay := false }].flatMap fun s => answers.flatMap fun a =>
    [({} : Signal), { loaded := none }].map fun g => stateCase s 400 g a {}
  (on ++ others ++ sources).toArray

def dieselCases : Array Json :=
  ([6000, 6100, 7].flatMap fun (r : Nat) => [0, 1, r * 94 / 100, r * 95 / 100, r * 95 / 100 + 1, r - 1, r, r + 1,
    r * 105 / 100 - 1, r * 105 / 100, r * 105 / 100 + 1, 2 * r].map fun (m : Nat) =>
      vector (Json.mkObj [("mean", m), ("reference", r)]) (dieselMoved m r)).toArray

def toldCases : Array Json :=
  let states := [State.held, .changed, .unreachable, .late, .healthy, .off]
  let one := [true, false].flatMap fun u => states.flatMap fun s => [true, false].map fun i => [Told.mk u s i]
  let more : List (List Told) := [[], [⟨true, .held, false⟩, ⟨false, .late, false⟩],
    [⟨false, .held, false⟩, ⟨false, .changed, false⟩],
    [⟨true, .late, false⟩, ⟨false, .off, false⟩], [⟨false, .unreachable, false⟩, ⟨true, .held, false⟩]]
  ((one ++ more).map fun (l : List Told) =>
    vector (Json.mkObj [("checks", Json.arr (l.map fun t =>
        Json.mkObj [("survey", t.survey), ("state", t.state.code), ("import_off", t.importOff)]).toArray)])
      (Json.mkObj [("list", (l.filter inTheList).length), ("held", heldSurvey l)])).toArray

def staleCases : Array Json :=
  ([[], [0], [107999], [108000], [108001], [108001, 5], [108001, 200000], [90000, 300000]].map fun (l : List Nat) =>
    vector (Json.mkObj [("ages", toJson l)]) (stale l)).toArray

def vectors : List Vectors :=
  [⟨"prices/source-age", ["B-BR-HEALTH-03"], ageCases⟩,
   ⟨"prices/source-state", ["B-BR-HEALTH-02", "B-BR-HEALTH-05"], stateCases⟩,
   ⟨"prices/source-diesel", ["B-BR-HEALTH-08"], dieselCases⟩,
   ⟨"prices/source-alert", ["B-BR-HEALTH-09"], toldCases⟩,
   ⟨"prices/source-stale", ["B-BR-HEALTH-09"], staleCases⟩]

end Abastevo.PricesHealth

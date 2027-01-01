import Abastevo.Kernel.Contract

/-! What a phone records of a trip (`docs/enterprise/contract.md`, B-BR-EMP-501 to 505, 545 and 546): each report of
the platform is filtered, sampled and written, and time without a report is a gap. Times are milliseconds from one
instant; a place is a distance along a meridian in ten-millionths of a degree. -/

namespace Abastevo.Emp5Sampler

open Lean

inductive Precision | none_ | approximate | precise
  deriving DecidableEq, Repr

/-- One report of the platform, as it reaches the service at `now`. -/
structure Report where
  now : Int
  age : Int := 0
  /-- `none` when the coordinates are no numbers. -/
  place : Option Int
  accuracy : Option Int := some 5
  mock : Bool := false
  /-- Centimetres a second, and degrees. -/
  speed : Option Int := none
  bearing : Option Int := none
  precision : Precision := .precise
  /-- Less than 15 % of battery and no charger. -/
  economy : Bool := false
  deriving DecidableEq, Repr

structure Fix where
  instant : Int
  place : Int
  accuracy : Int
  speed : Option Int
  bearing : Option Int
  coarse : Bool
  deriving DecidableEq, Repr

inductive Reason | signalLost | providerDisabled | mockLocation
  deriving DecidableEq, Repr

structure Gap where
  reason : Reason
  start : Int
  end_ : Option Int
  deriving DecidableEq, Repr

structure Dropped where
  accuracy : Nat := 0
  stale : Nat := 0
  jump : Nat := 0
  mock : Nat := 0
  deriving DecidableEq, Repr

/-- `SessionBuffer`. The lists are newest first; `waiting` is what the buffer already held. -/
structure Buffer where
  waiting : Nat := 0
  fixes : List Fix := []
  /-- The instant and the place of the last report that passed the filter. -/
  accepted : Option (Int × Int) := none
  gaps : List Gap := []
  mock : Bool := false
  dropped : Dropped := {}
  overflow : Nat := 0
  deriving DecidableEq, Repr

inductive Outcome | recorded | notRecorded | dropped | overflow | ignored
  deriving DecidableEq, Repr

/-- Nanometres of one ten-millionth of a degree, on the sphere of the code. -/
def nanometres : Int := 11119508

def away (a b : Int) : Int := (a - b).natAbs * nanometres

/-- `TrackingSampler.moving`: whether a fix shows movement after the last written one. A fast report does. A slow one
needs a metre of displacement, and one that names no speed, or zero, must also leave both circles of accuracy. -/
def moves (l f : Fix) : Bool :=
  !l.coarse && !f.coarse && (decide (150 ≤ f.speed.getD 0) ||
    (decide (1000000000 ≤ away l.place f.place) && (decide (0 < f.speed.getD 0) ||
      decide (max l.accuracy f.accuracy * 1000000000 < away l.place f.place))))

/-- `TrackingSampler.record` (sampling-v2): whether an accepted fix is written after the last written one. The interval
is met by a fix that the platform delivers up to 300 ms early. -/
def writes (last : Option Fix) (f : Fix) (precision : Precision) (economy : Bool) : Bool :=
  match last with
  | none => true
  | some l =>
    let since := f.instant - l.instant
    if l.coarse = true ∧ precision = .precise then true
    else if 120000 ≤ since then true
    else if precision = .approximate then false
    else decide ((if economy then 30000 else 3000) - 300 ≤ since) && moves l f

def closeHead (t : Int) : List Gap → List Gap
  | g :: rest => (match g.end_ with | none => { g with end_ := some t } | some _ => g) :: rest
  | [] => []

def fixOf (r : Report) (place accuracy : Int) : Fix :=
  ⟨r.now - max r.age 0, place, accuracy, r.speed, r.bearing, decide (r.precision = .approximate)⟩

/-- `TrackingSampler.observe` in the recording period that began at `start`. -/
def observe (start : Int) (b : Buffer) (r : Report) : Buffer × Outcome :=
  let instant := r.now - max r.age 0
  if r.precision = .none_ then (b, .ignored)
  else match r.place with
    | none => (b, .ignored)
    | some place =>
      if r.mock then ({ b with mock := true, dropped := { b.dropped with mock := b.dropped.mock + 1 } }, .dropped)
      else if r.age < 0 ∨ 15000 < r.age ∨ instant < start then
        ({ b with dropped := { b.dropped with stale := b.dropped.stale + 1 } }, .dropped)
      else match r.accuracy with
        | none => ({ b with dropped := { b.dropped with accuracy := b.dropped.accuracy + 1 } }, .dropped)
        | some accuracy =>
          if accuracy < 0 ∨ (r.precision = .precise ∧ 50 < accuracy) then
            ({ b with dropped := { b.dropped with accuracy := b.dropped.accuracy + 1 } }, .dropped)
          else if b.accepted.any (fun a => decide (instant ≤ a.1)) then (b, .ignored)
          else if r.precision = .precise ∧ b.accepted.any (fun a =>
              decide (70 * 1000000 * (instant - a.1) < away a.2 place)) then
            ({ b with dropped := { b.dropped with jump := b.dropped.jump + 1 } }, .dropped)
          else
            let f := fixOf r place accuracy
            let kept := { b with accepted := some (instant, place), gaps := closeHead instant b.gaps, mock := false }
            if writes b.fixes.head? f r.precision r.economy = false then (kept, .notRecorded)
            else if 2000 ≤ b.waiting + b.fixes.length then ({ kept with overflow := b.overflow + 1 }, .overflow)
            else ({ kept with fixes := f :: b.fixes }, .recorded)

def isOpen (gaps : List Gap) : Bool := match gaps with | g :: _ => g.end_.isNone | [] => false

/-- Since when nothing good arrived. -/
def since (start : Int) (b : Buffer) : Int := match b.accepted with | some a => max a.1 start | none => start

/-- `TrackingSampler.tick`. -/
def tick (start : Int) (b : Buffer) (now : Int) (enabled : Bool) : Buffer :=
  if isOpen b.gaps then b
  else if enabled = true ∧ now - since start b ≤ 180000 then b
  else { b with gaps := ⟨if enabled then (if b.mock then .mockLocation else .signalLost) else .providerDisabled,
    since start b, none⟩ :: b.gaps }

/-- `TrackingSampler.closePeriod`. -/
def close (b : Buffer) (at_ : Int) : Buffer :=
  match b.gaps with
  | g :: rest => if g.end_.isNone then { b with gaps := { g with end_ := some (max at_ g.start) } :: rest } else b
  | [] => b

inductive Event | report (r : Report) | tick (now : Int) (enabled : Bool)

def step (start : Int) (b : Buffer) : Event → Buffer
  | .report r => (observe start b r).1
  | .tick now enabled => tick start b now enabled

def record (start : Int) (events : List Event) (b : Buffer) : Buffer := events.foldl (step start) b

/-! ### What is written -/

/-- What `observe` may do to the buffer. -/
theorem observe_cases (start : Int) (b : Buffer) (r : Report) :
    ((observe start b r).1.fixes = b.fixes ∧ (observe start b r).1.accepted = b.accepted ∧
      (observe start b r).1.gaps = b.gaps ∧ (observe start b r).1.waiting = b.waiting) ∨
    ∃ place accuracy, r.place = some place ∧ r.accuracy = some accuracy ∧ r.mock = false ∧ 0 ≤ r.age ∧ r.age ≤ 15000 ∧
      start ≤ r.now - r.age ∧ (r.precision = .precise → accuracy ≤ 50) ∧ r.precision ≠ .none_ ∧
      (∀ a, b.accepted = some a → a.1 < r.now - r.age ∧
        (r.precision = .precise → away a.2 place ≤ 70 * 1000000 * (r.now - r.age - a.1))) ∧
      (observe start b r).1.accepted = some (r.now - r.age, place) ∧
      (observe start b r).1.gaps = closeHead (r.now - r.age) b.gaps ∧ (observe start b r).1.waiting = b.waiting ∧
      (fixOf r place accuracy).instant = r.now - r.age ∧
      ((observe start b r).1.fixes = b.fixes ∨
        (writes b.fixes.head? (fixOf r place accuracy) r.precision r.economy = true ∧
          b.waiting + b.fixes.length < 2000 ∧ (observe start b r).1.fixes = fixOf r place accuracy :: b.fixes)) := by
  unfold observe
  by_cases p : r.precision = .none_
  · simp [p]
  · cases pl : r.place with
    | none => simp [p]
    | some place =>
      by_cases m : r.mock = true
      · simp [p, m]
      · by_cases old : r.age < 0 ∨ 15000 < r.age ∨ r.now - max r.age 0 < start
        · simp [p, m, old]
        · have age : max r.age 0 = r.age := by omega
          rw [age] at old ⊢
          cases ac : r.accuracy with
          | none => simp [p, m, old]
          | some accuracy =>
            by_cases bad : accuracy < 0 ∨ (r.precision = .precise ∧ 50 < accuracy)
            · simp [p, m, old, bad]
            · by_cases before : b.accepted.any (fun a => decide (r.now - r.age ≤ a.1)) = true
              · simp [p, m, old, bad, before]
              · by_cases jump : r.precision = .precise ∧ b.accepted.any (fun a =>
                    decide (70 * 1000000 * (r.now - r.age - a.1) < away a.2 place)) = true
                · left
                  simp only [p, ite_false, m, Bool.false_eq_true, old, bad, before]
                  rw [ite_eq_left jump]
                  exact ⟨rfl, rfl, rfl, rfl⟩
                · right
                  have base : ∀ a, b.accepted = some a → a.1 < r.now - r.age ∧
                      (r.precision = .precise → away a.2 place ≤ 70 * 1000000 * (r.now - r.age - a.1)) := by
                    intro a is
                    simp only [is, Option.any_some, decide_eq_true_eq] at before jump
                    exact ⟨by omega, fun q => Int.not_lt.mp fun x => jump ⟨q, x⟩⟩
                  refine ⟨place, accuracy, rfl, rfl, by simpa using m, by omega, by omega, by omega,
                    fun q => Int.not_lt.mp fun x => bad (.inr ⟨q, x⟩), p, base, ?_⟩
                  simp only [p, ite_false, m, Bool.false_eq_true, old, bad, before, jump]
                  have same : (fixOf r place accuracy).instant = r.now - r.age := by simp only [fixOf]; omega
                  by_cases w : writes b.fixes.head? (fixOf r place accuracy) r.precision r.economy = false
                  · rw [ite_eq_left w]; exact ⟨rfl, rfl, rfl, same, .inl rfl⟩
                  · rw [ite_eq_right w]
                    by_cases full : 2000 ≤ b.waiting + b.fixes.length
                    · rw [ite_eq_left full]; exact ⟨rfl, rfl, rfl, same, .inl rfl⟩
                    · rw [ite_eq_right full]
                      exact ⟨rfl, rfl, rfl, same, .inr ⟨by simpa using w, by omega, rfl⟩⟩

/-- A fix that is written is one of the reports, with its place and its own instant: a real one, not older than
fifteen seconds, inside the period, with an accuracy, and not worse than 50 metres when it claims to be precise. An
approximate one says so. -/
def Real (start : Int) (f : Fix) (r : Report) : Prop :=
  r.place = some f.place ∧ f.instant = r.now - r.age ∧ r.accuracy = some f.accuracy ∧ r.mock = false ∧ 0 ≤ r.age ∧
    r.age ≤ 15000 ∧ start ≤ f.instant ∧ (f.coarse = false → r.precision = .precise ∧ f.accuracy ≤ 50) ∧
    (f.coarse = true → r.precision = .approximate)

/-- Nothing that the phone writes is invented, moved, simulated, old or less precise than it says. -/
@[rule "B-BR-EMP-502" "B-BR-EMP-546"]
theorem every_fix_is_one_real_report (start : Int) (events : List Event) (n : Nat) :
    ∀ f ∈ (record start events { waiting := n }).fixes, ∃ r, .report r ∈ events ∧ Real start f r := by
  have all : ∀ (events : List Event) (b : Buffer) (f : Fix), f ∈ (record start events b).fixes →
      f ∈ b.fixes ∨ ∃ r, .report r ∈ events ∧ Real start f r := by
    intro events
    induction events with
    | nil => intro b f h; exact .inl h
    | cons e rest ih =>
      intro b f h
      rcases ih (step start b e) f h with h | ⟨r, m, real⟩
      · cases e with
        | tick now enabled =>
          left; revert h; simp only [step, tick]; split
          · exact id
          · split <;> exact id
        | report r =>
          rcases observe_cases start b r with ⟨same, _⟩ | ⟨p, a, hp, ha, m, x, y, z, q, u, _, _, _, _, i, w⟩
          · left; simp only [step, same] at h; exact h
          · simp only [step] at h
            rcases w with w | ⟨_, _, w⟩
            · rw [w] at h; exact .inl h
            · rw [w] at h
              rcases List.mem_cons.mp h with rfl | h
              · refine .inr ⟨r, by simp, hp, i, ha, m, x, y, by omega, fun c => ?_, fun c => by simpa [fixOf] using c⟩
                have : r.precision = .precise := by
                  cases k : r.precision with
                  | none_ => exact absurd k u
                  | approximate => simp [fixOf, k] at c
                  | precise => rfl
                exact ⟨this, q this⟩
              · exact .inl h
      · exact .inr ⟨r, List.mem_cons_of_mem _ m, real⟩
  intro f h
  rcases all events _ f h with h | h
  · simp at h
  · exact h

/-- `f` is not inside the gap. -/
def Outside (f : Fix) (g : Gap) : Prop := f.instant ≤ g.start ∨ ∃ e, g.end_ = some e ∧ e ≤ f.instant

structure Good (b : Buffer) : Prop where
  passed : ∀ f ∈ b.fixes, ∃ a, b.accepted = some a ∧ f.instant ≤ a.1
  apart : ∀ g ∈ b.gaps, ∀ f ∈ b.fixes, Outside f g
  closed : ∀ g ∈ b.gaps.tail, g.end_ ≠ none
  ends : ∀ g ∈ b.gaps, ∀ e, g.end_ = some e → ∃ a, b.accepted = some a ∧ e ≤ a.1
  order : b.fixes.Pairwise (fun a b => b.instant < a.instant)

theorem mem_closeHead (t : Int) (l : List Gap) (g : Gap) (h : g ∈ closeHead t l) :
    (g ∈ l ∧ g.end_ ≠ none) ∨ (g ∈ l ∧ g ∈ l.tail) ∨ ∃ o ∈ l, o.end_ = none ∧ g = { o with end_ := some t } := by
  cases l with
  | nil => simp [closeHead] at h
  | cons o rest =>
    simp only [closeHead] at h
    rcases List.mem_cons.mp h with h | h
    · cases k : o.end_ with
      | none => simp only [k] at h; exact .inr (.inr ⟨o, by simp, k, h⟩)
      | some e => simp only [k] at h; subst h; exact .inl ⟨by simp, by simp [k]⟩
    · exact .inr (.inl ⟨by simp [h], by simp [h]⟩)

theorem good_step (start : Int) (b : Buffer) (e : Event) (h : Good b) : Good (step start b e) := by
  cases e with
  | tick now enabled =>
    simp only [step, tick]
    split
    · exact h
    · rename_i shut
      split
      · exact h
      · have allClosed : ∀ g ∈ b.gaps, g.end_ ≠ none := by
          intro g m
          cases l : b.gaps with
          | nil => simp [l] at m
          | cons o rest =>
            rw [l] at m
            rcases List.mem_cons.mp m with rfl | m
            · simpa [isOpen, l, Option.isNone_iff_eq_none] using shut
            · exact h.closed g (by simp [l, m])
        refine ⟨h.passed, ?_, by simpa using allClosed, ?_, h.order⟩
        · intro g m f fm
          rcases List.mem_cons.mp m with rfl | m
          · obtain ⟨a, is, le⟩ := h.passed f fm
            left; simp only [since, is]; omega
          · exact h.apart g m f fm
        · intro g m x is
          rcases List.mem_cons.mp m with rfl | m
          · simp at is
          · exact h.ends g m x is
  | report r =>
    simp only [step]
    rcases observe_cases start b r with ⟨f, a, g, _⟩ | ⟨p, a, _, _, _, _, _, _, _, _, base, ac, ga, _, i, w⟩
    · exact ⟨by rw [f, a]; exact h.passed, by rw [f, g]; exact h.apart, by rw [g]; exact h.closed,
        by rw [g, a]; exact h.ends, by rw [f]; exact h.order⟩
    · have old : ∀ f ∈ b.fixes, f.instant < r.now - r.age := by
        intro f m; obtain ⟨x, is, le⟩ := h.passed f m; have := (base x is).1; omega
      have gapsOld : ∀ g ∈ (observe start b r).1.gaps, (∀ f ∈ b.fixes, Outside f g) ∧
          ∃ e, g.end_ = some e ∧ e ≤ r.now - r.age := by
        intro g m
        rw [ga] at m
        have shut : ∀ g ∈ b.gaps, g.end_ ≠ none → (∀ f ∈ b.fixes,
            Outside f g) ∧ ∃ e, g.end_ = some e ∧ e ≤ r.now - r.age := by
          intro g m c
          refine ⟨h.apart g m, ?_⟩
          cases k : g.end_ with
          | none => exact absurd k c
          | some e => obtain ⟨x, is, le⟩ := h.ends g m e k; have := (base x is).1; exact ⟨e, rfl, by omega⟩
        rcases mem_closeHead _ _ _ m with ⟨m, c⟩ | ⟨m, t⟩ | ⟨o, inside, c, rfl⟩
        · exact shut g m c
        · exact shut g m (h.closed g t)
        · refine ⟨fun f fm => ?_, _, rfl, Int.le_refl _⟩
          rcases h.apart o inside f fm with x | ⟨e, x, _⟩
          · exact .inl x
          · rw [c] at x; simp at x
      have tailOk : ∀ g ∈ (observe start b r).1.gaps.tail, g.end_ ≠ none := by
        intro g m; obtain ⟨_, e, is, _⟩ := gapsOld g (List.mem_of_mem_tail m); simp [is]
      have endsOk : ∀ g ∈ (observe start b r).1.gaps, ∀ e, g.end_ = some e →
          ∃ a, (observe start b r).1.accepted = some a ∧ e ≤ a.1 := by
        intro g m e is
        obtain ⟨_, e', is', le⟩ := gapsOld g m
        rw [is, Option.some.injEq] at is'; subst is'
        exact ⟨_, ac, le⟩
      rcases w with w | ⟨_, _, w⟩
      · refine ⟨?_, ?_, tailOk, endsOk, by rw [w]; exact h.order⟩
        · rw [w]; intro f m; exact ⟨_, ac, by have := old f m; simp only; omega⟩
        · rw [w]; exact fun g m => (gapsOld g m).1
      · refine ⟨?_, ?_, tailOk, endsOk, ?_⟩
        · rw [w]; intro f m
          rcases List.mem_cons.mp m with rfl | m
          · exact ⟨_, ac, Int.le_of_eq i⟩
          · exact ⟨_, ac, by have := old f m; simp only; omega⟩
        · rw [w]; intro g m f fm
          obtain ⟨x, e, is, le⟩ := gapsOld g m
          rcases List.mem_cons.mp fm with rfl | fm
          · exact .inr ⟨e, is, by omega⟩
          · exact x f fm
        · rw [w]; exact List.pairwise_cons.mpr ⟨by rw [i]; exact old, h.order⟩

theorem good_all (start : Int) (events : List Event) (b : Buffer) (h : Good b) : Good (record start events b) := by
  induction events generalizing b with
  | nil => exact h
  | cons e rest ih => exact ih _ (good_step start b e h)

theorem good_empty (n : Nat) : Good { waiting := n } := ⟨by simp, by simp, by simp, by simp, .nil⟩

/-- No position lies inside a gap, neither while it is open nor after the period closed it, and the fixes are in
strict order of time: a map can never draw the vehicle where the phone knew nothing. -/
@[rule "B-BR-EMP-505"]
theorem nothing_is_written_inside_a_gap (start : Int) (events : List Event) (n : Nat) (stop : Int) :
    (∀ g ∈ (record start events { waiting := n }).gaps, ∀ f ∈ (record start events { waiting := n }).fixes,
        Outside f g) ∧
      (∀ g ∈ (close (record start events { waiting := n }) stop).gaps, g.end_ ≠ none ∧
        ∀ f ∈ (record start events { waiting := n }).fixes, Outside f g) ∧
      (record start events { waiting := n }).fixes.Pairwise (fun a b => b.instant < a.instant) := by
  have h := good_all start events _ (good_empty n)
  refine ⟨h.apart, ?_, h.order⟩
  generalize record start events { waiting := n } = b at h
  intro g m
  unfold close at m
  cases l : b.gaps with
  | nil => simp [l] at m
  | cons o rest =>
    simp only [l] at m
    by_cases k : o.end_.isNone = true
    · simp only [k, ite_true] at m
      rcases List.mem_cons.mp m with rfl | m
      · refine ⟨by simp, fun f fm => ?_⟩
        rcases h.apart o (by simp [l]) f fm with x | ⟨e, x, _⟩
        · exact .inl x
        · simp [x] at k
      · exact ⟨h.closed g (by simp [l, m]), h.apart g (by simp [l, m])⟩
    · simp only [k, Bool.false_eq_true, ite_false, l] at m
      refine ⟨?_, h.apart g (by rw [l]; exact m)⟩
      rcases List.mem_cons.mp m with rfl | m
      · simpa [Option.isNone_iff_eq_none] using k
      · exact h.closed g (by simp [l, m])

/-- After three minutes without a good report the gap is there with its reason, from the last good report on, and only
simulated reports make it a simulated one. -/
@[rule "B-BR-EMP-505"]
theorem silence_always_becomes_a_gap (start now : Int) (b : Buffer) (enabled : Bool)
    (silent : ∀ a, b.accepted = some a → a.1 + 180000 < now) (late : start + 180000 < now) :
    isOpen (tick start b now enabled).gaps = true := by
  unfold tick
  split
  · assumption
  · have : ¬(enabled = true ∧ now - since start b ≤ 180000) := by
      rintro ⟨_, x⟩
      unfold since at x
      cases a : b.accepted with
      | none => simp only [a] at x; omega
      | some a' => have := silent a' a; simp only [a] at x; omega
    simp [this, isOpen]

/-! ### How often -/

/-- Two fixes written one after the other: precise ones are at least 2.7 seconds apart (three seconds, less what the
platform may be early), and an approximate one comes at least two minutes after the one before it. -/
def Paced : List Fix → Prop
  | f :: g :: rest => (g.coarse = false → 2700 ≤ f.instant - g.instant) ∧
      (f.coarse = true → 120000 ≤ f.instant - g.instant) ∧ Paced (g :: rest)
  | _ => True

/-- What allows a fix to be written: a precise period that begins after an approximate one, the heartbeat, or real
movement once the interval of the battery passed. -/
theorem written_only_when_due (l f : Fix) (p : Precision) (economy : Bool) (w : writes (some l) f p economy = true) :
    (l.coarse = true ∧ p = .precise) ∨ 120000 ≤ f.instant - l.instant ∨
      (p ≠ .approximate ∧ (if economy then 29700 else 2700) ≤ f.instant - l.instant ∧ moves l f = true) := by
  simp only [writes] at w
  split at w
  · rename_i h; exact .inl h
  · split at w
    · rename_i h; exact .inr (.inl h)
    · split at w
      · simp at w
      · rename_i h
        simp only [Bool.and_eq_true, decide_eq_true_eq] at w
        refine .inr (.inr ⟨h, ?_, w.2⟩)
        cases economy <;> simp_all <;> omega

/-- The battery and the network are spared whatever the platform delivers: the pace holds for every sequence of
reports, and no more than 2000 fixes ever wait. -/
@[rule "B-BR-EMP-501" "B-BR-EMP-503"]
theorem the_pace_and_the_bound_always_hold (start : Int) (events : List Event) (n : Nat) (few : n ≤ 2000) :
    Paced (record start events { waiting := n }).fixes ∧
    n + (record start events { waiting := n }).fixes.length ≤ 2000 := by
  have all : ∀ (events : List Event) (b : Buffer), Paced b.fixes ∧ b.waiting = n ∧ n + b.fixes.length ≤ 2000 →
      Paced (record start events b).fixes ∧ n + (record start events b).fixes.length ≤ 2000 := by
    intro events
    induction events with
    | nil => intro b h; exact ⟨h.1, h.2.2⟩
    | cons e rest ih =>
      intro b ⟨p, w, l⟩
      refine ih (step start b e) ?_
      cases e with
      | tick now enabled =>
        simp only [step, tick]; split
        · exact ⟨p, w, l⟩
        · split <;> exact ⟨p, w, l⟩
      | report r =>
        simp only [step]
        rcases observe_cases start b r with ⟨f, _, _, w'⟩ | ⟨pl, a, _, _, _, _, _, _, _, _, _, _, _, w', _, x⟩
        · exact ⟨by rw [f]; exact p, by rw [w', w], by rw [f]; exact l⟩
        · rcases x with x | ⟨ok, room, x⟩
          · exact ⟨by rw [x]; exact p, by rw [w', w], by rw [x]; exact l⟩
          · refine ⟨?_, by rw [w', w], by rw [x]; simp only [List.length_cons]; omega⟩
            rw [x]
            cases k : b.fixes with
            | nil => trivial
            | cons g more =>
              rw [k] at p ok
              have due := written_only_when_due g _ _ _ ok
              refine ⟨fun fine => ?_, fun coarse => ?_, p⟩
              · rcases due with ⟨c, _⟩ | d | ⟨_, d, _⟩
                · rw [fine] at c; simp at c
                · omega
                · split at d <;> omega
              · have coarse : r.precision = .approximate := by simpa [fixOf] using coarse
                rcases due with ⟨_, c⟩ | d | ⟨c, _⟩
                · rw [coarse] at c; simp at c
                · exact d
                · exact absurd coarse c
  exact all events _ ⟨trivial, rfl, by simpa using few⟩

/-- A vehicle that sends good reports is never lost for more than two minutes: once that time passed since the last
written fix, the next good report is written, in every precision, speed and battery, unless the buffer is full. -/
@[rule "B-BR-EMP-501"]
theorem a_heartbeat_is_always_written (last f : Fix) (p : Precision) (economy : Bool)
    (long : last.instant + 120000 ≤ f.instant) : writes (some last) f p economy = true := by
  have : 120000 ≤ f.instant - last.instant := by omega
  simp only [writes, this, ite_true]; split <;> rfl

/-- The noise of a parked vehicle is not a journey: a report without a speed that stays inside the accuracy of either
fix, or within a metre at any low speed, is written by the heartbeat alone. -/
@[rule "B-BR-EMP-501"]
theorem a_parked_vehicle_writes_only_its_heartbeat (last f : Fix) (p : Precision) (economy : Bool)
    (fine : last.coarse = false) (slow : f.speed.getD 0 < 150)
    (still : away last.place f.place < 1000000000 ∨
      (f.speed.getD 0 ≤ 0 ∧ away last.place f.place ≤ max last.accuracy f.accuracy * 1000000000)) :
    writes (some last) f p economy = true ↔ 120000 ≤ f.instant - last.instant := by
  constructor
  · intro w
    rcases written_only_when_due last f p economy w with ⟨c, _⟩ | d | ⟨_, _, m⟩
    · rw [fine] at c; simp at c
    · exact d
    · simp only [moves, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at m
      omega
  · intro d; exact a_heartbeat_is_always_written last f p economy (by omega)

/-- A manoeuvre in a yard is not lost: precise movement is written as soon as the interval passed, for a fast report
at once and for a slow one from a metre on, and with a low battery it only waits longer. -/
@[rule "B-BR-EMP-501"]
theorem movement_is_written_when_the_interval_passed (last f : Fix) (economy : Bool) (fine : last.coarse = false)
    (sharp : f.coarse = false) (late : (if economy then 29700 else 2700) ≤ f.instant - last.instant)
    (goes : 150 ≤ f.speed.getD 0 ∨ (0 < f.speed.getD 0 ∧ 1000000000 ≤ away last.place f.place) ∨
      (1000000000 ≤ away last.place f.place ∧
        max last.accuracy f.accuracy * 1000000000 < away last.place f.place)) :
    writes (some last) f .precise economy = true := by
  have m : moves last f = true := by
    simp only [moves, fine, sharp, Bool.not_false, Bool.true_and, Bool.or_eq_true, Bool.and_eq_true,
      decide_eq_true_eq]
    omega
  have t : (if economy then (30000 : Int) else 3000) - 300 ≤ f.instant - last.instant := by
    cases economy <;> simp_all <;> omega
  simp [writes, fine, m, t]

/-! ### Batches (B-BR-EMP-504). Only instants, oldest first. -/

/-- `TrackingBatching.nextRun`. -/
def nextRun (gaps pending : List Int) : List Int :=
  match pending with
  | [] => []
  | first :: _ =>
    let run := pending.takeWhile fun t => gaps.all fun g => decide (g ≤ first) || decide (t ≤ g)
    (run.take 200).takeWhile fun t => decide (t - first ≤ 86400000)

/-- Sealing until nothing waits. -/
def batches : Nat → List Int → List Int → List (List Int)
  | 0, _, _ => []
  | n + 1, gaps, pending => match nextRun gaps pending with
    | [] => []
    | run => run :: batches n gaps (pending.drop run.length)

theorem holds_in_takeWhile (p : Int → Bool) : ∀ (l : List Int) (x : Int), x ∈ l.takeWhile p → p x = true := by
  intro l
  induction l with
  | nil => simp
  | cons a rest ih =>
    intro x m
    by_cases h : p a = true
    · simp only [List.takeWhile_cons, h, ite_true] at m
      rcases List.mem_cons.mp m with rfl | m
      · exact h
      · exact ih x m
    · simp [h] at m

theorem take_prefix (gaps pending : List Int) : ∃ rest, pending = nextRun gaps pending ++ rest := by
  unfold nextRun
  cases pending with
  | nil => exact ⟨[], rfl⟩
  | cons first more =>
    have a : ∀ (p : Int → Bool) (l : List Int), l.takeWhile p <+: l := fun p l => List.takeWhile_prefix p
    obtain ⟨r, e⟩ := ((a _ _).trans ((List.take_prefix 200 _).trans (a _ _)))
    exact ⟨r, e.symm⟩

theorem first_leaves (gaps : List Int) (first : Int) (more : List Int) : nextRun gaps (first :: more) ≠ [] := by
  have ok : (gaps.all fun g => decide (g ≤ first) || decide (first ≤ g)) = true := by
    simp only [List.all_eq_true, Bool.or_eq_true, decide_eq_true_eq]; intro g _; omega
  simp [nextRun, ok]

/-- Sealing puts every waiting fix in exactly one batch and in its order: none is lost, sent twice or moved. No batch
has more than 200 fixes or spans more than 24 hours, and a gap that opened after the first fix of a batch ends it. -/
@[rule "B-BR-EMP-504" "B-BR-EMP-547"]
theorem every_fix_leaves_in_one_batch (gaps pending : List Int) :
    (batches pending.length gaps pending).flatten = pending ∧ ∀ batch ∈ batches pending.length gaps pending,
      batch ≠ [] ∧ batch.length ≤ 200 ∧ ∃ first, batch.head? = some first ∧ (∀ t ∈ batch, t - first ≤ 86400000) ∧
        ∀ g ∈ gaps, first < g → ∀ t ∈ batch, t ≤ g := by
  have fuel : ∀ (n : Nat) (pending : List Int), pending.length ≤ n →
      (batches n gaps pending).flatten = pending ∧ ∀ batch ∈ batches n gaps pending,
        batch ≠ [] ∧ batch.length ≤ 200 ∧ ∃ first, batch.head? = some first ∧ (∀ t ∈ batch, t - first ≤ 86400000) ∧
          ∀ g ∈ gaps, first < g → ∀ t ∈ batch, t ≤ g := by
    intro n
    induction n with
    | zero => intro pending h; have : pending = [] := List.length_eq_zero_iff.mp (by omega); subst this; simp [batches]
    | succ n ih =>
      intro pending h
      cases pending with
      | nil => simp [batches, nextRun]
      | cons first more =>
        obtain ⟨rest, e⟩ := take_prefix gaps (first :: more)
        have some_ := first_leaves gaps first more
        have limits : (nextRun gaps (first :: more)).length ≤ 200 ∧
            (∀ t ∈ nextRun gaps (first :: more), t - first ≤ 86400000) ∧
            ∀ g ∈ gaps, first < g → ∀ t ∈ nextRun gaps (first :: more), t ≤ g := by
          refine ⟨?_, ?_, ?_⟩
          · have := (List.takeWhile_prefix (fun t => decide (t - first ≤ 86400000))
              (l := ((first :: more).takeWhile fun t =>
              gaps.all fun g => decide (g ≤ first) || decide (t ≤ g)).take 200)).length_le
            have := List.length_take_le 200 ((first :: more).takeWhile fun t =>
                gaps.all fun g => decide (g ≤ first) || decide (t ≤ g))
            unfold nextRun; simp only; omega
          · intro t m; simpa using holds_in_takeWhile _ _ _ m
          · intro g gm lt t m
            have m := (List.takeWhile_prefix _).subset m
            have m := (List.take_prefix 200 _).subset m
            have := holds_in_takeWhile _ _ _ m
            simp only [List.all_eq_true, Bool.or_eq_true, decide_eq_true_eq] at this
            have := this g gm; omega
        cases run : nextRun gaps (first :: more) with
        | nil => exact absurd run some_
        | cons f tail =>
          rw [run] at e limits
          have same : f = first := by simp at e; exact e.1.symm
          subst same
          have drop_ : (f :: more).drop (f :: tail).length = rest := by rw [e]; simp
          have shorter : rest.length ≤ n := by
            have := congrArg List.length e; simp at this h; omega
          obtain ⟨a, b⟩ := ih rest shorter
          simp only [batches, run, drop_]
          refine ⟨by rw [List.flatten_cons, a]; exact e.symm, ?_⟩
          intro batch m
          rcases List.mem_cons.mp m with rfl | m
          · exact ⟨by simp, limits.1, f, rfl, limits.2.1, limits.2.2⟩
          · exact b batch m
  exact fuel pending.length pending (Nat.le_refl _)

/-! ### Precision and runs (B-BR-EMP-545 and 546) -/

def Precision.rank : Precision → Nat | none_ => 0 | approximate => 1 | precise => 2

/-- `TrackingInterruptions.fixPrecision`. -/
def claims (period granted : Option Precision) : Option Precision :=
  match period with
  | none | some .none_ => none
  | some p => match granted with
    | some .none_ => none | some .approximate => some .approximate | _ => some p

/-- A fix never claims more than its period or than the permission of the moment, and without a permission none is
written. -/
@[rule "B-BR-EMP-546"]
theorem no_fix_claims_more_than_the_phone_allowed (period granted : Option Precision) :
    (∀ c, claims period granted = some c → c ≠ .none_ ∧ (∀ p, period = some p → c.rank ≤ p.rank) ∧
      ∀ g, granted = some g → c.rank ≤ g.rank) ∧ (granted = some .none_ → claims period granted = none) := by
  cases period with
  | none => simp [claims]
  | some p => cases granted with
    | none => cases p <;> simp [claims]
    | some g => cases p <;> cases g <;> simp [claims, Precision.rank]

/-- `TrackingInterruptions.enterRun`. -/
def enterRun (b : Buffer) (runStart : Int) (previousEnd : Option Int) : Buffer :=
  match b.gaps with
  | g :: _ => if g.end_.isNone ∧ g.start < runStart then close b (min (previousEnd.getD runStart) runStart) else b
  | [] => b

/-- A new run never inherits an open gap of the run before it: that gap ends with its own run, at the latest when the
new one starts, and no fix is touched. -/
@[rule "B-BR-EMP-545"]
theorem a_new_run_inherits_no_gap (b : Buffer) (runStart : Int) (previousEnd : Option Int) (g : Gap) (rest : List Gap)
    (l : b.gaps = g :: rest) (before : g.start < runStart) (isOpen_ : g.end_ = none) :
    ∃ e, (enterRun b runStart previousEnd).gaps = { g with end_ := some e } :: rest ∧ e ≤ runStart ∧ g.start ≤ e ∧
      (∀ p, previousEnd = some p → g.start ≤ p → e ≤ p) ∧ (enterRun b runStart previousEnd).fixes = b.fixes := by
  have c : (g.end_.isNone = true ∧ g.start < runStart) := ⟨by simp [isOpen_], before⟩
  refine ⟨max (min (previousEnd.getD runStart) runStart) g.start, ?_, by omega, by omega, ?_, ?_⟩
  · simp [enterRun, l, c, close, isOpen_]
  · intro p is le; simp only [is, Option.getD_some]; omega
  · simp [enterRun, l, c, close, isOpen_]

/-! ### Cases for the code -/

def optional : Option Int → Json | none => .null | some v => toJson v

def Precision.code : Precision → String | none_ => "NONE" | approximate => "APPROXIMATE" | precise => "PRECISE"

def Reason.code : Reason → String
  | signalLost => "SIGNAL_LOST" | providerDisabled => "PROVIDER_DISABLED" | mockLocation => "MOCK_LOCATION"

def Outcome.code : Outcome → String
  | recorded => "RECORDED" | notRecorded => "ACCEPTED_NOT_RECORDED" | dropped => "DROPPED" | overflow => "OVERFLOW"
  | ignored => "IGNORED"

def Report.json (r : Report) : Json := Json.mkObj [("kind", "REPORT"), ("now", toJson r.now), ("age", toJson r.age),
  ("place", optional r.place), ("accuracy", optional r.accuracy), ("mock", r.mock), ("speed", optional r.speed),
  ("bearing", optional r.bearing), ("precision", r.precision.code), ("economy", r.economy)]

def Event.json : Event → Json
  | .report r => r.json
  | .tick now enabled => Json.mkObj [("kind", "TICK"), ("now", toJson now), ("enabled", enabled)]

def Gap.json (g : Gap) : Json :=
  Json.mkObj [("reason", g.reason.code), ("start", toJson g.start), ("end", optional g.end_)]

def Fix.json (f : Fix) : Json := Json.mkObj [("at", toJson f.instant), ("place", toJson f.place),
  ("accuracy", toJson f.accuracy), ("speed", optional f.speed), ("bearing", optional f.bearing), ("coarse", f.coarse)]

/-- The outcomes of the reports, in order. -/
def outcomes (start : Int) (b : Buffer) : List Event → List String
  | [] => []
  | .report r :: rest => (observe start b r).2.code :: outcomes start (step start b (.report r)) rest
  | e :: rest => outcomes start (step start b e) rest

def recordCase (waiting : Nat) (events : List Event) (stop : Option Int := none) : Json :=
  let b := record 1000000 events { waiting }
  let b := match stop with | none => b | some t => close b t
  vector (Json.mkObj [("start", toJson (1000000 : Int)), ("waiting", waiting),
      ("events", Json.arr (events.map Event.json).toArray), ("stop", optional stop)])
    (Json.mkObj [("outcomes", toJson (outcomes 1000000 { waiting } events)),
      ("fixes", Json.arr (b.fixes.reverse.map Fix.json).toArray), ("gaps",
          Json.arr (b.gaps.reverse.map Gap.json).toArray),
      ("dropped", toJson [b.dropped.accuracy, b.dropped.stale, b.dropped.jump, b.dropped.mock]), ("overflow",
          b.overflow)])

def recordCases : Array Json :=
  let first : Report := { now := 1000000, place := some 0 }
  let one (r : Report) : List Event := [.report r]
  let two (r : Report) : List Event := [.report { first with bearing := some 10 }, .report r]
  let later (ms : Int) : Report := { first with now := 1000000 + ms }
  let moving (ms : Int) (b : Option Int) : Report :=
      { later ms with speed := some 150, bearing := b, place := some 100 }
  let alone := [first, { first with precision := .none_ }, { first with place := none }, { first with mock := true },
    { later 20000 with age := -1 }, { later 20000 with age := 15000 }, { later 20000 with age := 15001 },
    { later 10 with age := 10 }, { later 10 with age := 11 }, { first with accuracy := none },
        { first with accuracy := some (-1) },
    { first with accuracy := some 50 }, { first with accuracy := some 51 }, { first with accuracy := some 0 },
    { first with precision := .approximate, accuracy := some 51 },
        { first with precision := .approximate, accuracy := some 2000 },
    { first with mock := true, precision := .approximate }, { first with place := none, mock := true }]
  let slow (ms speed place : Int) : Report := { later ms with speed := some speed, place := some place }
  let after := [later 0, later 1, later 119999, later 120000, moving 2699 none, moving 2700 none, moving 3000 none,
    moving 2699 (some 90), moving 2700 (some 190), { moving 3000 none with speed := some 149, place := some 89 },
    { moving 29699 none with economy := true }, { moving 29700 none with economy := true },
    { moving 30000 (some 90) with economy := true }, { moving 2700 none with economy := true },
    slow 2699 1 90, slow 2700 1 90, slow 2700 1 89, slow 2700 1 (-90), slow 2700 149 90, slow 2700 150 0,
    slow 2700 0 449, slow 2700 0 450, slow 2700 0 (-450), { later 2700 with place := some 449 },
    { later 2700 with place := some 450 }, { later 2699 with place := some 450 },
    { later 2700 with place := some 899, accuracy := some 10 },
    { later 2700 with place := some 900, accuracy := some 10 },
    { later 2700 with place := some 450, accuracy := some 1 },
    { later 2700 with place := some 449, accuracy := some 1 },
    { slow 29699 1 90 with economy := true }, { slow 29700 1 90 with economy := true },
    { later 1000 with place := some 6295 }, { later 1000 with place := some 6296 },
    { later 1000 with place := some 6296, precision := .approximate },
    { later 1000 with place := some 4497, mock := true },
    { later 119999 with place := some 9000, precision := .approximate },
    { later 120000 with precision := .approximate },
    { moving 119999 (some 200) with precision := .approximate }, { later 5000 with age := 5000 },
    { later 5000 with age := 5001 }]
  let days : List (Nat × List Event × Option Int) := [
    (0, [.tick 1180000 true], none), (0, [.tick 1180001 true], none), (0, [.tick 1000001 false], none),
    (0, [.report { first with mock := true }, .tick 1180001 true], none),
    (0, [.report { first with mock := true }, .report (later 5000), .tick 1185001 true], none),
    (0, [.report { first with mock := true }, .report (later 5000), .tick 1185000 true], none),
    (0, [.report first, .tick 1180001 true, .tick 1300000 false, .report (later 400000), .report (later 401000)], none),
    (0, [.report first, .tick 1180001 true, .report { later 400000 with accuracy := some 90 }, .report (later 401000)],
        none),
    (0, [.report first, .tick 1000005 false, .report (later 20000), .tick 1020001 false, .tick 1300000 true],
        some 1400000),
    (0, [.report first, .tick 1180001 true], some 1200000), (0, [.report first, .tick 1180001 true], some 900000),
    (0, [.report first], some 1200000),
    (0, [.report first, .report { later 5000 with place := some 90000 },
        .report { later 15000 with place := some 90000 }], none),
    -- A precise period after an approximate one starts afresh; an approximate one after a precise one does not.
    (0, [.report { first with precision := .approximate }, .report (later 1), .report (later 2)], none),
    (0, [.report { first with precision := .approximate }, .report { later 119999 with precision := .approximate },
      .report { later 120000 with precision := .approximate }], none),
    (0, [.report first, .report { moving 3000 none with precision := .approximate }, .report (moving 3001 none)], none),
    -- A fix is measured from the last written one, not from the last good one.
    (0, [.report first, .report (moving 1500 none), .report (moving 2700 none), .report (moving 5399 none),
      .report (moving 5400 none)], none),
    (1999, [.report first, .report (later 120000), .report (later 240000)], none), (2000,
        [.report first, .tick 1180001 true], none)]
  ((alone.map fun r => recordCase 0 (one r)) ++ (after.map fun r => recordCase 0 (two r)) ++
    days.map fun (w, e, s) => recordCase w e s).toArray

/-- Batches of waiting fixes; the case gives the instants of the fixes and of the gaps. -/
def batchCases : Array Json :=
  let every (n : Nat) (ms : Nat) : List Int := (List.range n).map fun i => ((i * ms : Nat) : Int)
  let list : List (List Int × List Int) := [([], []), ([], [0]), ([], every 199 1000), ([], every 200 1000),
      ([], every 201 1000),
    ([], every 401 1000), ([5000], every 12 1000), ([5500], every 12 1000), ([0], every 3 1000), ([11000],
        every 12 1000),
    ([2000, 7000], every 12 1000), ([7000, 2000], every 12 1000), ([], [0, 86400000]), ([], [0, 86400001]), ([],
        [0, 86400001, 172800001]),
    ([20000], [0, 10000]), ([0, 200000], [0, 200000, 210000])]
  (list.map fun (gaps, pending) => vector (Json.mkObj [("gaps", toJson gaps), ("pending", toJson pending)])
    (toJson (batches pending.length gaps pending))).toArray

def claimCases : Array Json := Id.run do
  let mut out := #[]
  let all := [none, some Precision.none_, some .approximate, some .precise]
  let json : Option Precision → Json := fun p => match p with | none => .null | some p => p.code
  for period in all do
    for granted in all do
      out := out.push (vector (Json.mkObj [("period", json period),
          ("granted", json granted)]) (json (claims period granted)))
  return out

def runCases : Array Json := Id.run do
  let mut out := #[]
  let gap (e : Option Int) : Gap := ⟨.signalLost, 1000, e⟩
  for gaps in ([[], [gap (some 1500)], [gap none], [gap none, gap (some 1000)]] : List (List Gap)) do
    for runStart in ([999, 1000, 1001, 3000] : List Int) do
      for previous in ([none, some 500, some 1000, some 2000, some 3000, some 4000] : List (Option Int)) do
        let b := enterRun { gaps } runStart previous
        out := out.push (vector (Json.mkObj [("gaps", Json.arr (gaps.reverse.map Gap.json).toArray),
            ("runStart", toJson runStart),
          ("previousEnd", optional previous)]) (Json.arr (b.gaps.reverse.map Gap.json).toArray))
  return out

def vectors : List Vectors :=
  [⟨"emp5/track-record", ["B-BR-EMP-501", "B-BR-EMP-502", "B-BR-EMP-503", "B-BR-EMP-505"], recordCases⟩,
    ⟨"emp5/track-batches", ["B-BR-EMP-504", "B-BR-EMP-547"], batchCases⟩, ⟨"emp5/fix-precision", ["B-BR-EMP-546"],
        claimCases⟩,
    ⟨"emp5/track-run", ["B-BR-EMP-545"], runCases⟩]

end Abastevo.Emp5Sampler

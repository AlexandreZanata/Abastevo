import Abastevo.Rules.CoreFleet
import Abastevo.Rules.Emp0Sync
import Abastevo.Rules.Emp4Batch
import Abastevo.Rules.Emp4Track
import Abastevo.Rules.Emp5Sampler

/-! What the module document says of the positions of a trip, from the phone to the summary
(`docs/enterprise/modules/gps-navigation.md`, BR-GPS-007, 017 to 022, 024 to 026 and 037). The functions are the ones
of the sampler of the phone (`Emp5Sampler`), of the intake (`Emp4Batch`), of the summary (`Emp4Track`) and of the fence
(`CoreFleet`), whose cases run on the code. -/

namespace Abastevo.TrackingTrack

open Lean (Json toJson)

/-! ### Approximate positions (BR-GPS-007 and 037) -/

/-- A position that was recorded only under an approximate permission is stored as approximate, whatever the phone says
of it. -/
@[rule "BR-GPS-007"]
theorem an_approximate_permission_marks_every_position (j : Emp4Batch.Journey) (sound : j.sound = true)
    (history : List Emp4Session.Entry) (ordered : Emp4Session.Ordered history) (seen : List Int)
    (fixes : List Emp4Batch.Fix) (minute : Int) (coarse : Bool)
    (only : ∀ p ∈ Emp4Session.periods history, p.holds minute → p.precision = .approximate)
    (m : (minute, coarse) ∈
      (Emp4Batch.admit (Emp4Batch.periodOf · (Emp4Session.periods history)) j.runs seen fixes).fixes) :
    coarse = true := by
  obtain ⟨_, _, _, p, mp, holds, is⟩ :=
    Emp4Batch.only_positions_inside_the_session_are_stored j sound history ordered seen fixes minute coarse m
  simpa [only p mp holds] using is

open Emp4Track in
/-- One approximate part keeps the whole track from being precise, and a trip that was recorded only with approximate
permission has no measured distance at all, not even a small one. -/
@[rule "BR-GPS-007"]
theorem an_approximate_recording_measures_no_way (i : Input) (r : Result) (h : i.result = some r) :
    ((∃ p ∈ i.pieces, p.mode = .recording .approximate) → r.quality ≠ .precise) ∧
      ((∀ p ∈ i.pieces, p.mode ≠ .recording .precise) → i.runs = [] ∧ r.distance = none) := by
  constructor
  · rintro ⟨p, m, mode⟩ precise
    simp only [Input.result, Option.map_eq_some_iff] at h
    obtain ⟨⟨coverage, quality⟩, c, is⟩ := h
    subst is
    have := ((the_quality_follows_the_missing_time _ _ _ _ _ _ c).1.mp precise).2.2.1
    have marked : (i.pieces.any fun p => decide (p.mode = .recording .approximate)) = true :=
      List.any_eq_true.mpr ⟨p, m, by simp [mode]⟩
    rw [marked] at this; simp at this
  · intro none_
    have empty : i.runs = [] := by
      unfold Input.runs
      rw [List.flatMap_eq_nil_iff]
      intro p m
      unfold runsOf
      split
      · rename_i mode; exact absurd mode (none_ p m)
      · rfl
    refine ⟨empty, ((an_unmeasured_distance_is_absent i r h).1).mpr (.inr ?_)⟩
    simp [empty]

open CoreFleet in
/-- A fence sees only precise positions: with any number of approximate or inaccurate ones in between, it tells exactly
the same crossings at the same instants. With no precise one it tells nothing. -/
@[rule "BR-GPS-007" "BR-GPS-037" "B-BR-EMP-567"]
theorem a_fence_sees_only_precise_positions (g : Fence) (now : Nat) (s : Side) (fixes : List Seen) :
    watch g now s fixes = watch g now s (fixes.filter (·.precise)) := by
  induction fixes generalizing s with
  | nil => rfl
  | cons f rest ih =>
    by_cases p : f.precise = true
    · simp only [p, List.filter_cons_of_pos, watch]; rw [ih]
    · have no : f.precise = false := by simpa using p
      rw [List.filter_cons_of_neg (by simp [no])]
      have still : cross g now s f = ([], s) := by simp [cross, no]
      simp only [watch, still, List.nil_append]; exact ih s

open CoreFleet in
/-- Each crossing has the instant of its position and says whether it is too late for an alert: exactly when it was
found more than half an hour after the position. It is kept in both cases. -/
@[rule "BR-GPS-037" "B-BR-EMP-567"]
theorem a_late_crossing_is_kept_without_an_alert (g : Fence) (now : Nat) (s : Side) (fixes : List Seen) (e : Event)
    (h : e ∈ watch g now s fixes) :
    (∃ f ∈ fixes, f.precise = true ∧ f.time = e.time) ∧ (e.late = true ↔ e.time + 1800 < now) := by
  refine ⟨an_event_has_the_time_of_a_precise_fix g now s fixes e h, ?_⟩
  induction fixes generalizing s with
  | nil => simp [watch] at h
  | cons f rest ih =>
    unfold watch at h
    rcases List.mem_append.1 h with here | later
    · unfold cross at here
      simp only at here
      repeat' split at here
      all_goals simp only [List.mem_singleton, List.not_mem_nil] at here
      all_goals subst here; simp
    · exact ih _ later

/-! ### The shape of a fence (B-BR-EMP-567) -/

/-- A corner on a flat grid. The code measures in metres around the first corner. -/
abbrev Corner := Int × Int

/-- Which side of the line from `o` to `a` holds `b`: positive, negative, or zero on the line. -/
def turn (o a b : Corner) : Int := (a.1 - o.1) * (b.2 - o.2) - (a.2 - o.2) * (b.1 - o.1)

def between (a b p : Corner) : Bool :=
  decide (min a.1 b.1 ≤ p.1 ∧ p.1 ≤ max a.1 b.1 ∧ min a.2 b.2 ≤ p.2 ∧ p.2 ≤ max a.2 b.2)

def opposite (a b : Int) : Bool := decide ((0 < a ∧ b < 0) ∨ (a < 0 ∧ 0 < b))

/-- `segmentsIntersect`: two edges cross, or one touches the other. -/
def meet (a b c d : Corner) : Bool :=
  opposite (turn c d a) (turn c d b) && opposite (turn a b c) (turn a b d)
    || turn c d a == 0 && between c d a || turn c d b == 0 && between c d b
    || turn a b c == 0 && between a b c || turn a b d == 0 && between a b d

def corner (c : List Corner) (i : Nat) : Corner := c.getD (i % c.length) (0, 0)

/-- Two edges that are not neighbours meet. Edge `i` goes from corner `i` to the next one. -/
def tangled (c : List Corner) : Bool :=
  (List.range c.length).any fun i => (List.range c.length).any fun j =>
    decide (i < j) && (i + 1) % c.length != j && (j + 1) % c.length != i &&
      meet (corner c i) (corner c (i + 1)) (corner c j) (corner c (j + 1))

/-- An edge without length. -/
def still (c : List Corner) : Bool := (List.range c.length).any fun i => corner c i == corner c (i + 1)

/-- Twice the area, with the sign of the direction in which the corners go. -/
def area (c : List Corner) : Int :=
  ((List.range c.length).map fun i => (corner c i).1 * (corner c (i + 1)).2 - (corner c (i + 1)).1 * (corner c i).2).sum

inductive Shape
  | circle (radius : Int)
  | polygon (corners : List Corner)

/-- `GeofenceSpec.Validate`, the part about the drawing. -/
def drawn : Shape → Bool
  | .circle radius => decide (50 ≤ radius ∧ radius ≤ 50000)
  | .polygon c => decide (3 ≤ c.length ∧ c.length ≤ 100) && !still c && area c != 0 && !tangled c

/-- A circle has 50 m to 50 km and a polygon 3 to 100 corners, with some area. -/
@[rule "B-BR-EMP-567"]
theorem a_fence_has_a_size (s : Shape) (ok : drawn s = true) :
    match s with
    | .circle radius => 50 ≤ radius ∧ radius ≤ 50000
    | .polygon c => 3 ≤ c.length ∧ c.length ≤ 100 ∧ area c ≠ 0 := by
  cases s with
  | circle radius => simpa [drawn] using ok
  | polygon c =>
    simp only [drawn, Bool.and_eq_true, decide_eq_true_eq, bne_iff_ne] at ok
    exact ⟨ok.1.1.1.1, ok.1.1.1.2, ok.1.2⟩

/-- The border never passes twice by one corner: the test of the edges sees it even when no two of them cross. -/
@[rule "B-BR-EMP-567"]
theorem no_corner_is_used_twice (c : List Corner) (ok : drawn (.polygon c) = true) (i j : Nat) (before : i < j)
    (inside : j < c.length) : corner c i ≠ corner c j := by
  intro same
  simp only [drawn, Bool.and_eq_true, Bool.not_eq_true'] at ok
  have moving : ∀ k, k < c.length → corner c k ≠ corner c (k + 1) := fun k small equal => by
    have : still c = true := List.any_eq_true.mpr ⟨k, List.mem_range.mpr small, by simpa using equal⟩
    simp [this] at ok
  have wrap : ∀ k, corner c k = corner c (k % c.length) := fun k => by simp [corner]
  by_cases next : (i + 1) % c.length = j
  · exact moving i (by omega) (by rw [wrap (i + 1), next]; exact same)
  by_cases last : (j + 1) % c.length = i
  · exact moving j inside (by rw [wrap (j + 1), last]; exact same.symm)
  have touch : ∀ a b d : Corner, meet a b a d = true := fun a b d => by
    have on : turn a d a = 0 := by simp [turn]
    have edge : between a d a = true := by simp only [between, decide_eq_true_eq]; omega
    simp [meet, on, edge]
  have : tangled c = true := by
    refine List.any_eq_true.mpr ⟨i, List.mem_range.mpr (by omega), ?_⟩
    refine List.any_eq_true.mpr ⟨j, List.mem_range.mpr inside, ?_⟩
    rw [← same]
    simp [before, next, last, touch]
  simp [this] at ok

/-! ### The filter and the pace of the phone (BR-GPS-017, 018 and 019) -/

section
open Emp5Sampler

/-- How many reports were refused, under any reason. -/
def Dropped.all (d : Dropped) : Nat := d.accuracy + d.stale + d.jump + d.mock

/-- A report that counts passes every limit of the document at once: it has a place and an accuracy, is at most fifteen
seconds old, is no simulation, and with a precise permission has at most 50 metres of error and is not reached faster
than 70 metres a second from the last one that counted. -/
@[rule "BR-GPS-017"]
theorem a_report_that_counts_passes_every_limit (start : Int) (b : Buffer) (r : Report)
    (h : (observe start b r).2 = .recorded ∨ (observe start b r).2 = .notRecorded ∨ (observe start b r).2 = .overflow) :
    r.mock = false ∧ 0 ≤ r.age ∧ r.age ≤ 15000 ∧ ∃ place accuracy, r.place = some place ∧ r.accuracy = some accuracy ∧
      0 ≤ accuracy ∧ (r.precision = .precise → accuracy ≤ 50 ∧
        ∀ a, b.accepted = some a → away a.2 place ≤ 70 * 1000000 * (r.now - r.age - a.1)) := by
  unfold observe at h
  simp only at h
  split at h
  · simp at h
  split at h
  · simp at h
  rename_i place is
  split at h
  · simp at h
  rename_i real
  split at h
  · simp at h
  rename_i young
  split at h
  · simp at h
  rename_i accuracy known
  split at h
  · simp at h
  rename_i good
  split at h
  · simp at h
  split at h
  · simp at h
  rename_i slow
  have age : max r.age 0 = r.age := by omega
  refine ⟨by simpa using real, by omega, by omega, place, accuracy, is, known, by omega, fun precise => ⟨by
    simp only [precise, true_and, not_or] at good; omega, fun a was => ?_⟩⟩
  simp only [precise, was, Option.any_some, true_and, decide_eq_true_eq, Int.not_lt, age] at slow
  exact slow

/-- A report that is refused is counted once, under one reason, and nothing of it is written: no position and no new
starting point for the next one. -/
@[rule "BR-GPS-017"]
theorem a_refused_report_is_counted_and_not_stored (start : Int) (b : Buffer) (r : Report)
    (h : (observe start b r).2 = .dropped) :
    (observe start b r).1.fixes = b.fixes ∧ (observe start b r).1.accepted = b.accepted ∧
      Dropped.all (observe start b r).1.dropped = Dropped.all b.dropped + 1 := by
  unfold observe at h ⊢
  simp only at h ⊢
  by_cases none_ : r.precision = .none_
  · simp [none_] at h
  cases place : r.place with
  | none => simp [none_, place] at h
  | some at_ =>
    simp only [none_, place, ite_false] at h ⊢
    by_cases mock : r.mock = true
    · simp only [mock, ite_true, Dropped.all, true_and]; omega
    · simp only [mock, Bool.false_eq_true, ite_false] at h ⊢
      by_cases old : r.age < 0 ∨ 15000 < r.age ∨ r.now - max r.age 0 < start
      · simp only [old, ite_true, Dropped.all, true_and]; omega
      · simp only [old, ite_false] at h ⊢
        cases accuracy : r.accuracy with
        | none => simp only [Dropped.all, true_and]; omega
        | some n =>
          simp only [accuracy] at h ⊢
          by_cases far : n < 0 ∨ r.precision = .precise ∧ 50 < n
          · simp only [far, ite_true, Dropped.all, true_and]; omega
          · simp only [far, ite_false] at h ⊢
            by_cases again : b.accepted.any (fun a => decide (r.now - max r.age 0 ≤ a.1)) = true
            · simp [again] at h
            · simp only [again, Bool.false_eq_true, ite_false] at h ⊢
              split at h
              · rename_i jump; rw [ite_eq_left jump]; simp only [Dropped.all, true_and]; omega
              · repeat' split at h
                all_goals simp at h

/-- The pace of the document for a good report after a written one, with a precise permission and a battery that is not
low: at the latest after two minutes, and otherwise three seconds after the last one, only when the vehicle moved. It
moved when it is fast, when it is slow and a metre away, or when it names no speed and left both circles of accuracy.
In every other case the report counts and is not written. A report that Android gives up to 300 ms early is in time. -/
@[rule "BR-GPS-018"]
theorem a_precise_report_is_written_at_the_pace_of_the_policy (last f : Fix) (fine : last.coarse = false)
    (sharp : f.coarse = false) :
    writes (some last) f .precise false = true ↔
      last.instant + 120000 ≤ f.instant ∨
      (last.instant + 3000 ≤ f.instant + 300 ∧ (150 ≤ f.speed.getD 0 ∨
        (1000000000 ≤ away last.place f.place ∧ (0 < f.speed.getD 0 ∨
          max last.accuracy f.accuracy * 1000000000 < away last.place f.place)))) := by
  unfold writes moves
  simp only [fine, sharp, reduceCtorEq, false_and, ite_false, Bool.false_eq_true, Bool.not_false, Bool.true_and]
  by_cases beat : 120000 ≤ f.instant - last.instant
  · simp only [beat, ite_true, true_iff]; exact .inl (by omega)
  · have early : ¬ last.instant + 120000 ≤ f.instant := by omega
    have pace : 3000 - 300 ≤ f.instant - last.instant ↔ last.instant + 3000 ≤ f.instant + 300 := by omega
    simp only [beat, early, ite_false, false_or, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq, pace]

/-- A low battery only ever writes less: what is written then would be written with a full one. The positions are at
least thirty seconds apart (300 ms are for the clock of Android), also of a fast vehicle, and the sign of life of two
minutes stays. The first precise position after approximate ones is written at once in both cases. -/
@[rule "BR-GPS-019"]
theorem a_low_battery_only_writes_less (last f : Fix) (p : Precision) :
    (writes (some last) f p true = true → writes (some last) f p false = true) ∧
      (writes (some last) f p true = true → last.coarse = false → last.instant + 30000 ≤ f.instant + 300) ∧
      (last.instant + 120000 ≤ f.instant → writes (some last) f p true = true) := by
  refine ⟨fun h => ?_, fun h fine => ?_, a_heartbeat_is_always_written last f p true⟩
  · unfold writes at h ⊢
    simp only [ite_true, Bool.false_eq_true, ite_false] at h ⊢
    split
    · rfl
    · rename_i a; rw [ite_eq_right a] at h
      split
      · rfl
      · rename_i b; rw [ite_eq_right b] at h
        split
        · rename_i c; rw [ite_eq_left c] at h; exact h
        · rename_i c; rw [ite_eq_right c] at h
          simp only [Bool.and_eq_true, decide_eq_true_eq] at h ⊢
          exact ⟨by omega, h.2⟩
  · unfold writes at h
    simp only [fine, Bool.false_eq_true, false_and, ite_false, ite_true] at h
    split at h
    · omega
    · split at h
      · simp at h
      · simp only [Bool.and_eq_true, decide_eq_true_eq] at h; omega

/-! ### Batches (BR-GPS-020 and 021) -/

/-- Whatever a phone recorded leaves in batches that the server reads: every position is in exactly one, in its order,
no batch is empty or has more than 200, and its instants grow and span at most a day, which are the limits of the
intake. -/
@[rule "BR-GPS-020"]
theorem every_recorded_position_leaves_in_a_batch_that_the_server_reads (start : Int) (events : List Event) (n : Nat)
    (gaps : List Int) :
    let pending := (record start events { waiting := n }).fixes.reverse.map (·.instant)
    (batches pending.length gaps pending).flatten = pending ∧
      ∀ batch ∈ batches pending.length gaps pending, 1 ≤ batch.length ∧ batch.length ≤ 200 ∧
        batch.Pairwise (· < ·) ∧
          ∃ first, batch.head? = some first ∧ ∀ t ∈ batch, 0 ≤ t - first ∧ t - first ≤ 86400000 := by
  intro pending
  obtain ⟨all, each⟩ := every_fix_leaves_in_one_batch gaps pending
  refine ⟨all, fun batch m => ?_⟩
  obtain ⟨some_, few, first, is, day, _⟩ := each batch m
  have order : pending.Pairwise (· < ·) := by
    have := (nothing_is_written_inside_a_gap start events n 0).2.2
    exact List.pairwise_map.mpr (List.pairwise_reverse.mpr this)
  have mine : batch.Pairwise (· < ·) := by
    have inside : batch.Sublist pending := by rw [← all]; exact List.sublist_flatten_of_mem m
    exact order.sublist inside
  refine ⟨by cases batch <;> simp_all, few, mine, first, is, fun t mt => ⟨?_, day t mt⟩⟩
  cases batch with
  | nil => simp at is
  | cons a rest =>
    simp only [List.head?_cons, Option.some.injEq] at is; subst is
    rcases List.mem_cons.mp mt with rfl | mt
    · omega
    · have := (List.pairwise_cons.mp mine).1 t mt; omega

/-- A batch that comes again is the same work and stores nothing more; its identifier with any other content is told
from it; and an instant that the session already has is counted as repeated and not stored. -/
@[rule "BR-GPS-021"]
theorem a_batch_that_comes_again_stores_nothing (inside : Int → Option Emp4Session.Permission) (runs : Int → Bool)
    (seen : List Int) (fixes : List Emp4Batch.Fix) (a b : Emp0Sync.Operation) :
    Emp4Batch.stored inside runs (Emp4Batch.stored inside runs seen fixes ++ seen) fixes = [] ∧
      Emp0Sync.same a a = "same" ∧ (a.id = b.id → a.payload ≠ b.payload → Emp0Sync.same a b = "reused") := by
  refine ⟨?_, ?_, fun id other => ?_⟩
  · rw [List.eq_nil_iff_forall_not_mem]
    intro m h
    obtain ⟨x, mx, is⟩ := List.mem_map.mp h
    obtain ⟨new, a, b, c⟩ := (Emp4Batch.stored_iff _ _ _ _ _).mp mx
    apply new
    refine List.mem_append.mpr (.inl (List.mem_map.mpr ⟨x, ?_, rfl⟩))
    refine (Emp4Batch.stored_iff _ _ _ _ _).mpr ⟨fun old => new (List.mem_append.mpr (.inr old)), a, b, c⟩
  · exact Emp0Sync.the_same_work_sent_again_is_recognised a a.depends a.soft a.files (fun _ => Iff.rfl)
      (fun _ => Iff.rfl) (fun _ => Iff.rfl)
  · unfold Emp0Sync.same
    rw [ite_eq_right (by simpa using id), ite_eq_right]
    rintro ⟨rest, _⟩
    simp only [Emp0Sync.Operation.rest, Emp0Sync.Operation.mk.injEq] at rest
    exact other rest.2.2.2.2.2.2.2.2.2.2.2.2.2.2.2.2

/-- A position of a moment that was not recorded is thrown away and counted: when none of a batch was recorded, nothing
is stored and every one that is no simulation counts as outside. -/
@[rule "BR-GPS-022"]
theorem positions_outside_the_session_are_counted (inside : Int → Option Emp4Session.Permission) (runs : Int → Bool)
    (seen : List Int) (fixes : List Emp4Batch.Fix) (out : ∀ f ∈ fixes, inside f.minute = none ∨ runs f.minute = false) :
    (Emp4Batch.admit inside runs seen fixes).fixes = [] ∧
      (Emp4Batch.admit inside runs seen fixes).outside = (fixes.filter fun f => !f.mock).length := by
  induction fixes with
  | nil => exact ⟨rfl, rfl⟩
  | cons f rest ih =>
    obtain ⟨a, b⟩ := ih fun x m => out x (List.mem_cons_of_mem _ m)
    cases mock : f.mock with
    | true => simp [Emp4Batch.admit, mock, a, b]
    | false =>
      rcases out f (by simp) with no | no
      · simp [Emp4Batch.admit, mock, no, a, b]
      · cases i : inside f.minute <;> simp [Emp4Batch.admit, mock, no, i, a, b]

/-! ### The gaps (BR-GPS-024) -/

/-- The phone writes nothing where it knew nothing: after three minutes without a report that counts a gap is open, and
no written position lies inside a gap, also after it was closed. -/
@[rule "BR-GPS-024"]
theorem the_phone_opens_a_gap_and_writes_nothing_in_it (start now stop : Int) (events : List Event) (n : Nat)
    (enabled : Bool)
    (silent : ∀ a, (record start events { waiting := n }).accepted = some a → a.1 + 180000 < now)
    (late : start + 180000 < now) :
    isOpen (tick start (record start events { waiting := n }) now enabled).gaps = true ∧
      ∀ g ∈ (close (record start events { waiting := n }) stop).gaps,
        ∀ f ∈ (record start events { waiting := n }).fixes, Outside f g :=
  ⟨silence_always_becomes_a_gap start now _ enabled silent late,
    fun g m => ((nothing_is_written_inside_a_gap start events n stop).2.1 g m).2⟩

end

section
open Emp4Track

/-- One gap holds the time from `a` to `b`. -/
def Covered (l : List Gap) (a b : Int) : Prop := ∃ g ∈ l, g.start ≤ a ∧ b ≤ g.stop

theorem silent_covers (stop : Int) (l : List Fix) (last a b : Int) (from_ : last ≤ a) (until_ : b ≤ stop)
    (long : 180000 < b - a) (none_ : ∀ f ∈ l, f.at_ ≤ a ∨ b ≤ f.at_) :
    ∃ g ∈ silent stop last l, g.start ≤ a ∧ b ≤ g.stop := by
  induction l generalizing last with
  | nil =>
    have : tooLong last stop = true := by simp only [tooLong, decide_eq_true_eq]; omega
    exact ⟨⟨last, stop⟩, by simp [silent, this], from_, until_⟩
  | cons f rest ih =>
    rcases none_ f (by simp) with before | after
    · obtain ⟨g, m, x⟩ := ih f.at_ before fun y m => none_ y (List.mem_cons_of_mem _ m)
      exact ⟨g, by simp only [silent, List.mem_append]; exact .inr m, x⟩
    · have : tooLong last f.at_ = true := by simp only [tooLong, decide_eq_true_eq]; omega
      exact ⟨⟨last, f.at_⟩, by simp [silent, this], from_, after⟩

theorem glue_covers (l : List Gap) (real : ∀ g ∈ l, g.start ≤ g.stop) :
    (∀ g ∈ glue l, g.start ≤ g.stop) ∧ ∀ g ∈ l, ∃ h ∈ glue l, h.start ≤ g.start ∧ g.stop ≤ h.stop := by
  induction l with
  | nil => simp [glue]
  | cons g rest ih =>
    obtain ⟨good, all⟩ := ih fun x m => real x (List.mem_cons_of_mem _ m)
    have mine := real g (by simp)
    unfold glue
    split
    · rename_i n more shape
      rw [shape] at good all
      split
      · rename_i same
        have touch : g.stop = n.start := by
          simp only [alike, Bool.and_eq_true, decide_eq_true_eq] at same; exact same.1.1
        have next := good n (by simp)
        constructor
        · intro x m
          rcases List.mem_cons.mp m with rfl | m
          · simp only; omega
          · exact good x (List.mem_cons_of_mem _ m)
        · intro x m
          rcases List.mem_cons.mp m with rfl | m
          · exact ⟨_, List.mem_cons_self .., by simp, by simp only; omega⟩
          · obtain ⟨h, mh, a, b⟩ := all x m
            rcases List.mem_cons.mp mh with rfl | mh
            · exact ⟨_, List.mem_cons_self .., by simp only; omega, b⟩
            · exact ⟨h, List.mem_cons_of_mem _ mh, a, b⟩
      · constructor
        · intro x m
          rcases List.mem_cons.mp m with rfl | m
          · exact mine
          · exact good x m
        · intro x m
          rcases List.mem_cons.mp m with rfl | m
          · exact ⟨x, by simp, Int.le_refl _, Int.le_refl _⟩
          · obtain ⟨h, mh, a⟩ := all x m; exact ⟨h, List.mem_cons_of_mem _ mh, a⟩
    · rename_i shape
      rw [shape] at all
      refine ⟨by simpa using mine, fun x m => ?_⟩
      rcases List.mem_cons.mp m with rfl | m
      · exact ⟨x, by simp, Int.le_refl _, Int.le_refl _⟩
      · obtain ⟨h, mh, _⟩ := all x m; simp at mh

theorem pieces_real (i : Input) (p : Span) (m : p ∈ i.pieces) : p.start < p.stop := by
  obtain ⟨r, _, mp⟩ := List.mem_flatMap.mp m
  obtain ⟨s, _, is⟩ := List.mem_filterMap.mp mp
  simp only [cut, Option.map_eq_some_iff] at is
  obtain ⟨g, c, rfl⟩ := is
  unfold clip at c
  split at c
  · rename_i real; simp only [Option.some.injEq] at c; subst c; exact real
  · simp at c

/-- No silence hides. In the running time of a trip, more than three minutes of a recording without a position that
counts lie inside one gap of the summary, and so does the whole time in which the session did not record. -/
@[rule "BR-GPS-024"]
theorem every_long_silence_is_inside_a_gap (i : Input) (valid : i.valid = true) (p : Span) (mp : p ∈ i.pieces) :
    (∀ precision, p.mode = .recording precision → ∀ a b, p.start ≤ a → b ≤ p.stop → 180000 < b - a →
      (∀ f ∈ inside p i.kept, f.at_ ≤ a ∨ b ≤ f.at_) → Covered i.gaps a b) ∧
    (∀ reason detector, p.mode = .stopped reason detector → Covered i.gaps p.start p.stop) := by
  have real : ∀ g ∈ i.pieces.flatMap (gapsOf i.kept), g.start ≤ g.stop := by
    intro g m
    obtain ⟨q, mq, mg⟩ := List.mem_flatMap.mp m
    have whole := pieces_real i q mq
    unfold gapsOf at mg
    split at mg
    · simp only [List.mem_singleton] at mg; subst mg; simp only; omega
    · obtain ⟨x, mx, rfl⟩ := List.mem_map.mp mg
      obtain ⟨sorted, bounds⟩ := inside_facts i valid q
      have := (silent_row q.stop _ q.start sorted bounds (by omega)).2.2 x mx
      simp only [Interval.length] at this ⊢; omega
  have lift : ∀ g ∈ gapsOf i.kept p, ∀ a b, g.start ≤ a → b ≤ g.stop → Covered i.gaps a b := by
    intro g m a b x y
    obtain ⟨h, mh, u, v⟩ := (glue_covers _ real).2 g (List.mem_flatMap.mpr ⟨p, mp, m⟩)
    exact ⟨h, mh, by omega, by omega⟩
  constructor
  · intro precision mode a b from_ until_ long none_
    obtain ⟨g, m, x, y⟩ := silent_covers p.stop _ p.start a b from_ until_ long none_
    exact lift ⟨g, none, .server⟩ (by simp only [gapsOf, mode]; exact List.mem_map.mpr ⟨g, m, rfl⟩) a b x y
  · intro reason detector mode
    exact lift ⟨p.toInterval, reason, detector⟩ (by simp [gapsOf, mode]) _ _ (Int.le_refl _) (Int.le_refl _)

/-! ### The distance and the quality (BR-GPS-025 and 026) -/

/-- The way of one run with every step, also the small ones. -/
def whole : List Fix → Nat | [] => 0 | a :: rest => path a rest

/-- The distance of a trip is made only of runs: unbroken lines of precise positions that count, inside one recorded
time and never over a silence. It is at most the way between those positions, and a vehicle that only moves around one
place in each run has gone zero metres. -/
@[rule "BR-GPS-025"]
theorem the_distance_is_made_only_of_unbroken_runs (i : Input) (r : Result) (d : Nat) (h : i.result = some r)
    (is : r.distance = some d) :
    d ≤ (i.runs.map whole).sum ∧
      (∀ run ∈ i.runs, Unbroken run ∧ ∃ p ∈ i.pieces, p.mode = .recording .precise ∧
        ∀ f ∈ run, p.holds f.at_ = true ∧ f.coarse = false ∧ (f, p) ∈ i.kept) ∧
      ((∀ a rest, a :: rest ∈ i.runs → ∀ f ∈ rest, (f.metre - a.metre).natAbs < 10) → d = 0) := by
  have value : d = (i.runs.map way).sum := by
    simp only [Input.result, Option.map_eq_some_iff] at h
    obtain ⟨⟨coverage, quality⟩, _, rfl⟩ := h
    simp only at is
    repeat' split at is
    all_goals first | (simp at is; done) | (simp only [Option.some.injEq] at is; exact is.symm)
  subst value
  refine ⟨?_, fun run m => a_run_never_crosses_a_gap i run m, fun still => ?_⟩
  · generalize i.runs = l
    induction l with
    | nil => simp
    | cons run rest ih =>
      have : way run ≤ whole run := by
        cases run with
        | nil => simp [way]
        | cons a more => exact (the_distance_is_not_longer_than_the_path a more).1
      simp only [List.map_cons, List.sum_cons]; omega
  · generalize i.runs = l at still
    induction l with
    | nil => simp
    | cons run rest ih =>
      have : way run = 0 := by
        cases run with
        | nil => rfl
        | cons a more => exact (the_distance_is_not_longer_than_the_path a more).2 (still a more (by simp))
      simp only [List.map_cons, List.sum_cons, this, ih fun a more m => still a more (List.mem_cons_of_mem _ m)]

/-- The coverage is the part of the running time of the trip outside the gaps, in whole permille and rounded down, and
the quality follows from it: precise from 900 with only precise recording, insufficient under 500, else approximate.
Fewer than two positions are never enough. -/
@[rule "BR-GPS-026"]
theorem the_quality_follows_the_coverage (i : Input) (valid : i.valid = true) (r : Result) (h : i.result = some r) :
    r.expected = total i.running / 1000 ∧ (r.coverage = none ↔ r.expected = 0) ∧
      ∀ c, r.coverage = some c → 0 ≤ c ∧ c ≤ 1000 ∧ c * r.expected ≤ (r.expected - r.gap) * 1000 ∧
        (r.expected - r.gap) * 1000 < (c + 1) * r.expected ∧
        (r.quality = .precise ↔ 900 ≤ c ∧ (∀ p ∈ i.pieces, p.mode ≠ .recording .approximate) ∧ 2 ≤ i.kept.length) ∧
        (r.quality = .insufficient ↔ c < 500 ∨ i.kept.length < 2) := by
  obtain ⟨_, _, _, same⟩ := pieces_row i valid
  simp only [Input.result, Option.map_eq_some_iff] at h
  obtain ⟨⟨coverage, quality⟩, found, is⟩ := h
  subst is
  refine ⟨by simp only [same], ?_⟩
  generalize total (i.pieces.map (·.toInterval)) / 1000 = expected at found ⊢
  generalize min expected ((total (i.gaps.map (·.toInterval)) + 999) / 1000) = gap at found ⊢
  have marked : (i.pieces.any fun p => decide (p.mode = .recording .approximate)) = false ↔
      ∀ p ∈ i.pieces, p.mode ≠ .recording .approximate := by simp [List.any_eq_false]
  have bounds := (the_quality_follows_the_missing_time _ _ _ _ _ _ found).2.2
  unfold classify at found
  split at found
  · simp at found
  rename_i sane
  split at found
  · rename_i zero
    simp only [Option.some.injEq, Prod.mk.injEq] at found; obtain ⟨rfl, rfl⟩ := found
    simp [zero]
  rename_i some_
  simp only [Option.some.injEq, Prod.mk.injEq] at found
  obtain ⟨rfl, rfl⟩ := found
  refine ⟨by simp [some_], fun c is => ?_⟩
  obtain ⟨low, high⟩ := bounds c is
  simp only [Option.some.injEq] at is
  have positive : 0 < expected := by omega
  have under := Int.ediv_mul_le ((expected - gap) * 1000) (Int.ne_of_gt positive)
  have over := Int.lt_ediv_add_one_mul_self ((expected - gap) * 1000) positive
  rw [is] at under over ⊢
  refine ⟨low, high, under, over, ?_, ?_⟩
  · rw [← marked]
    by_cases few : (i.kept.length : Int) < 2 ∨ c < 500
    · rw [ite_eq_left few]; simp only [reduceCtorEq, false_iff]; rintro ⟨_, _, _⟩; omega
    · rw [ite_eq_right few]
      split
      · rename_i mid; simp only [reduceCtorEq, false_iff]; rintro ⟨_, fine, _⟩
        rcases mid with mid | mid
        · rw [fine] at mid; simp at mid
        · omega
      · rename_i mid; rw [not_or] at mid
        simp only [true_iff]; exact ⟨by omega, by simpa using mid.1, by omega⟩
  · by_cases few : (i.kept.length : Int) < 2 ∨ c < 500
    · rw [ite_eq_left few]; simp only [true_iff]; omega
    · rw [ite_eq_right few]; split <;> simp only [reduceCtorEq, false_iff] <;> omega

end

/-! ### Cases -/

def shapeCases : Array Json :=
  let circle (radius : Int) : Json := vector (Json.mkObj [("radius", radius)]) (drawn (.circle radius))
  let polygon (c : List Corner) : Json :=
    vector (Json.mkObj [("corners", toJson (c.map fun p => [p.1, p.2]))]) (drawn (.polygon c))
  -- `n` corners of a comb: one side goes along a line, the other comes back above it.
  let comb (n : Nat) : List Corner :=
    let half := n / 2
    (List.range half).map (fun (i : Nat) => ((i : Int), (0 : Int))) ++
      ((List.range (n - half)).reverse.map fun (i : Nat) => ((i : Int), (2 : Int) + (i % 2 : Nat)))
  let shapes : List (List Corner) :=
    [ [(0, 0), (4, 0), (4, 4), (0, 4)], [(0, 4), (4, 4), (4, 0), (0, 0)], [(0, 0), (4, 0), (0, 4)],
      -- a bow tie, a flat line, a corner repeated, a spike and a corner that is met twice
      [(0, 0), (4, 4), (4, 0), (0, 4)], [(0, 0), (4, 4), (8, 8)], [(0, 0), (0, 0), (4, 0), (4, 4)],
      [(0, 0), (4, 0), (4, 4), (0, 0)], [(0, 0), (8, 0), (4, 0), (4, 4)], [(8, 0), (4, 0), (4, 4), (0, 0)],
      [(0, 0), (4, 0), (4, 4), (8, 4), (8, 8), (4, 4), (0, 4)],
      -- an edge that touches the middle of another one, and a shape that turns inwards without touching
      [(0, 0), (8, 0), (8, 8), (4, 0), (0, 8)], [(4, 0), (0, 8), (0, 0), (8, 0), (8, 8)],
      [(0, 8), (0, 0), (8, 0), (8, 8), (4, 0)],
      [(0, 0), (8, 0), (8, 8), (4, 1), (0, 8)],
      -- two edges that cross and leave some area, in both directions: the bow tie above has none and says nothing here
      [(0, 0), (8, 0), (2, 6), (6, 6)], [(6, 6), (2, 6), (8, 0), (0, 0)], [(8, 0), (2, 6), (6, 6), (0, 0)],
      -- a spike that only the end of an edge touches
      [(4, 4), (4, 0), (8, 0), (0, 0)], [(8, 0), (0, 0), (4, 4), (4, 0)],
      [], [(0, 0)], [(0, 0), (4, 0)] ]
  ([49, 50, 51, 200, 49999, 50000, 50001, 0, -200].map circle ++
    (shapes ++ [3, 32, 33, 99, 100, 101].map comb).map polygon).toArray

def vectors : List Vectors := [⟨"tracking/fence-shape", ["B-BR-EMP-567"], shapeCases⟩]

end Abastevo.TrackingTrack

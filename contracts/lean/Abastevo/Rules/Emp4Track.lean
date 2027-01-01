import Abastevo.Rules.Emp4Session

/-! What the server derives from the positions of a finished session: which ones count, the time without a record, the
quality and the distance (`docs/enterprise/contract.md`, B-BR-EMP-427, 462, 463 and 464). Times are milliseconds. The
positions of the model lie on one line and are whole metres, so a distance is exact here; the sphere of the code has its
own tests. -/

namespace Abastevo.Emp4Track

open Lean (Json toJson)
open Emp4Session (Cause)

/-! ### The quality (B-BR-EMP-427) -/

inductive Quality | insufficient | approximate | precise
  deriving DecidableEq

def Quality.code : Quality → String
  | insufficient => "INSUFFICIENT" | approximate => "APPROXIMATE" | precise => "PRECISE"

def Quality.rank : Quality → Nat | insufficient => 0 | approximate => 1 | precise => 2

/-- `Classify`: seconds in, permille out. No answer for values that cannot be. -/
def classify (expected gap fixes : Int) (coarse : Bool) : Option (Option Int × Quality) :=
  if expected < 0 ∨ gap < 0 ∨ fixes < 0 ∨ 1000000000000 < expected ∨ expected < gap then none
  else if expected = 0 then some (none, .insufficient)
  else
    let coverage := (expected - gap) * 1000 / expected
    some (some coverage, if fixes < 2 ∨ coverage < 500 then .insufficient
      else if coarse = true ∨ coverage < 900 then .approximate else .precise)

theorem covers {expected gap : Int} (positive : 0 < expected) (limit : Int) :
    (expected - gap) * 1000 / expected < limit ↔ (expected - gap) * 1000 < limit * expected :=
  Int.ediv_lt_iff_lt_mul positive

/-- The rounded permille never moves a limit: a track is precise exactly when at most a tenth of its time is missing,
no part of it was approximate and it has two positions; it is insufficient exactly when more than half is missing, or
there is no time or no second position. -/
@[rule "B-BR-EMP-427"]
theorem the_quality_follows_the_missing_time (expected gap fixes : Int) (coarse : Bool) (coverage : Option Int)
    (q : Quality) (h : classify expected gap fixes coarse = some (coverage, q)) :
    (q = .precise ↔ 0 < expected ∧ 2 ≤ fixes ∧ coarse = false ∧ gap * 10 ≤ expected) ∧
    (q = .insufficient ↔ expected = 0 ∨ fixes < 2 ∨ expected < gap * 2) ∧
    (∀ c, coverage = some c → 0 ≤ c ∧ c ≤ 1000) := by
  unfold classify at h
  split at h
  · simp at h
  rename_i sane
  split at h
  · simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h
    refine ⟨by simp; omega, by simp_all, by simp⟩
  rename_i some_
  have positive : 0 < expected := by omega
  simp only [Option.some.injEq, Prod.mk.injEq] at h
  obtain ⟨rfl, rfl⟩ := h
  have half := covers (gap := gap) positive 500
  have tenth := covers (gap := gap) positive 900
  refine ⟨?_, ?_, fun c is => ?_⟩
  · by_cases low : fixes < 2 ∨ (expected - gap) * 1000 / expected < 500
    · rw [ite_eq_left low]; rw [half] at low
      simp only [reduceCtorEq, false_iff]; rintro ⟨_, _, _, _⟩; omega
    · rw [ite_eq_right low]; rw [half] at low
      by_cases mid : coarse = true ∨ (expected - gap) * 1000 / expected < 900
      · rw [ite_eq_left mid]; rw [tenth] at mid
        simp only [reduceCtorEq, false_iff]; rintro ⟨_, _, fine, _⟩
        rcases mid with mid | mid
        · simp [fine] at mid
        · omega
      · rw [ite_eq_right mid]; rw [tenth, not_or] at mid
        simp only [true_iff]; exact ⟨positive, by omega, by simpa using mid.1, by omega⟩
  · repeat' split
    all_goals simp only [reduceCtorEq, false_iff, true_iff]
    all_goals simp only [half, tenth, not_or] at *
    all_goals omega
  · simp only [Option.some.injEq] at is; subst is
    refine ⟨Int.ediv_nonneg (by omega) (by omega), ?_⟩
    have := covers (gap := gap) positive 1001
    omega

/-- More recorded time, more positions or no approximate part never make the quality worse. -/
@[rule "B-BR-EMP-427"]
theorem a_better_record_is_never_worse (expected gap gap' fixes fixes' : Int) (coarse coarse' : Bool)
    (c c' : Option Int) (q q' : Quality) (h : classify expected gap fixes coarse = some (c, q))
    (h' : classify expected gap' fixes' coarse' = some (c', q')) (less : gap' ≤ gap) (more : fixes ≤ fixes')
    (finer : coarse' = true → coarse = true) : q.rank ≤ q'.rank := by
  obtain ⟨a, b, _⟩ := the_quality_follows_the_missing_time _ _ _ _ _ _ h
  obtain ⟨a', b', _⟩ := the_quality_follows_the_missing_time _ _ _ _ _ _ h'
  cases q <;> cases q' <;> simp [Quality.rank] at * <;> first
    | omega
    | (cases coarse <;> cases coarse' <;> simp at * <;> omega)

/-! ### The input of one track -/

inductive Precision | precise | approximate
  deriving DecidableEq

inductive Detector | device | server
  deriving DecidableEq

def Detector.code : Detector → String | device => "DEVICE" | server => "SERVER"

/-- Why nothing was recorded; `none` is a lost signal. -/
abbrev Reason := Option Cause

def reasonCode : Reason → String | none => "SIGNAL_LOST" | some c => c.code

/-- `GapReasonOf`: a reduced precision goes on recording. -/
def isReason : Reason → Bool | none | some .precisionReduced | some .absent => false | _ => true

inductive Mode
  | recording (precision : Precision)
  | stopped (reason : Reason) (detector : Detector)
  deriving DecidableEq

structure Interval where
  start : Int
  stop : Int
  deriving DecidableEq

structure Span extends Interval where
  mode : Mode
  deriving DecidableEq

structure Fix where
  at_ : Int
  metre : Int
  accuracy : Int := 5
  coarse : Bool := false
  deriving DecidableEq

structure Input where
  /-- The times in which the trip ran, without its pauses. -/
  running : List Interval
  opened : Int
  ended : Int
  /-- What the session did from its opening to its end. -/
  states : List Span
  endReason : Reason := some .tripCompleted
  endDetector : Detector := .server
  fixes : List Fix

/-- One after the other, with nothing between them. -/
def Tile (lo hi : Int) : List Interval → Prop
  | [] => lo = hi
  | g :: rest => g.start = lo ∧ g.start < g.stop ∧ Tile g.stop hi rest

/-- One after the other, perhaps with something between them. -/
def Row (lo hi : Int) : List Interval → Prop
  | [] => lo ≤ hi
  | g :: rest => lo ≤ g.start ∧ g.start < g.stop ∧ Row g.stop hi rest

def isTile (hi : Int) : Int → List Interval → Bool
  | lo, [] => decide (lo = hi)
  | lo, g :: rest => decide (g.start = lo) && decide (g.start < g.stop) && isTile hi g.stop rest

def isRow : Option Int → List Interval → Bool
  | _, [] => true
  | lo, g :: rest => lo.all (fun x => decide (x ≤ g.start)) && decide (g.start < g.stop) && isRow (some g.stop) rest

def rising : List Fix → Bool
  | a :: b :: rest => decide (a.at_ < b.at_) && rising (b :: rest)
  | _ => true

def Mode.valid : Mode → Bool | .recording _ => true | .stopped r _ => isReason r

/-- `TrackInput.validate`. -/
def Input.valid (i : Input) : Bool :=
  isRow none i.running && decide (i.opened ≤ i.ended) && isReason i.endReason &&
    isTile i.ended i.opened (i.states.map (·.toInterval)) && i.states.all (·.mode.valid) && rising i.fixes &&
    i.fixes.all fun f => decide (0 ≤ f.accuracy)

/-! ### The running time, cut by the states of the session -/

def clip (r g : Interval) : Option Interval :=
  if max r.start g.start < min r.stop g.stop then some ⟨max r.start g.start, min r.stop g.stop⟩ else none

def cut (r : Interval) (s : Span) : Option Span := (clip r s.toInterval).map fun i => ⟨i, s.mode⟩

/-- The whole time around one running interval: before the session, in it and after it. -/
def Input.around (i : Input) (r : Interval) : List Span :=
  ⟨⟨r.start, i.opened⟩, .stopped (some .notStarted) .server⟩ :: i.states ++
    [⟨⟨i.ended, r.stop⟩, .stopped i.endReason i.endDetector⟩]

def Input.pieces (i : Input) : List Span := i.running.flatMap fun r => (i.around r).filterMap (cut r)

def Interval.length (g : Interval) : Int := g.stop - g.start
def total (l : List Interval) : Int := (l.map Interval.length).sum

theorem tile_total (l : List Interval) (lo hi : Int) (h : Tile lo hi l) : total l = hi - lo ∧ lo ≤ hi := by
  induction l generalizing lo with
  | nil => simp only [Tile] at h; subst h; simp [total]
  | cons g rest ih =>
    obtain ⟨a, b, c⟩ := h
    obtain ⟨d, e⟩ := ih _ c
    simp only [total, List.map_cons, List.sum_cons, Interval.length] at d ⊢; omega

theorem tile_row (l : List Interval) (lo hi : Int) (h : Tile lo hi l) : Row lo hi l := by
  induction l generalizing lo with
  | nil => simp only [Tile] at h; simp [Row, h]
  | cons g rest ih => exact ⟨by have := h.1; omega, h.2.1, ih _ h.2.2⟩

theorem row_append (a b : List Interval) (lo mid hi : Int) (x : Row lo mid a) (y : Row mid hi b) :
    Row lo hi (a ++ b) := by
  induction a generalizing lo with
  | nil =>
    simp only [Row] at x
    cases b with
    | nil => simp only [Row, List.append_nil] at *; omega
    | cons g rest => exact ⟨by have := y.1; omega, y.2⟩
  | cons g rest ih => exact ⟨x.1, x.2.1, ih _ x.2.2⟩

theorem tile_append (a b : List Interval) (lo mid hi : Int) (x : Tile lo mid a) (y : Tile mid hi b) :
    Tile lo hi (a ++ b) := by
  induction a generalizing lo with
  | nil => simp only [Tile] at x; subst x; exact y
  | cons g rest ih => exact ⟨x.1, x.2.1, ih _ x.2.2⟩

/-- An instant seen from inside one interval. -/
def into (r : Interval) (x : Int) : Int := min (max x r.start) r.stop

theorem clip_tile (r g : Interval) (real : r.start < r.stop) (le : into r g.start ≤ into r g.stop) :
    Tile (into r g.start) (into r g.stop) (clip r g).toList := by
  unfold clip into at *
  split
  · simp only [Option.toList, Tile]; omega
  · simp only [Option.toList, Tile]; omega

theorem clips_tile (r : Interval) (real : r.start < r.stop) (l : List Interval) (lo hi : Int) (h : Tile lo hi l) :
    Tile (into r lo) (into r hi) (l.filterMap (clip r)) := by
  induction l generalizing lo with
  | nil => simp only [Tile] at h; simp [Tile, h]
  | cons g rest ih =>
    obtain ⟨a, b, c⟩ := h
    have one := clip_tile r g real (by unfold into; omega)
    have more := tile_append _ _ _ _ _ one (ih _ c)
    rw [← a]
    cases e : clip r g <;> simpa [List.filterMap_cons, e] using more

theorem isTile_iff (l : List Interval) (lo hi : Int) : isTile hi lo l = true ↔ Tile lo hi l := by
  induction l generalizing lo with
  | nil => simp [isTile, Tile]
  | cons g rest ih => simp only [isTile, Tile, Bool.and_eq_true, decide_eq_true_eq, ih, and_assoc]

theorem isRow_iff (l : List Interval) (lo : Option Int) : isRow lo l = true ↔
    ∃ hi, Row (lo.getD ((l.head?.map (·.start)).getD hi)) hi l := by
  induction l generalizing lo with
  | nil =>
    refine ⟨fun _ => ⟨lo.getD 0, ?_⟩, fun _ => rfl⟩
    cases lo <;> simp [Row]
  | cons g rest ih =>
    have low : (lo.all fun x => decide (x ≤ g.start)) = true ↔ lo.getD g.start ≤ g.start := by cases lo <;> simp
    simp only [isRow, Bool.and_eq_true, decide_eq_true_eq, ih, low, List.head?_cons, Option.map_some,
      Option.getD_some, Row]
    exact ⟨fun ⟨⟨a, b⟩, hi, c⟩ => ⟨hi, a, b, c⟩, fun ⟨hi, a, b, c⟩ => ⟨⟨a, b⟩, hi, c⟩⟩

theorem cut_shape (r : Interval) (l : List Span) :
    (l.filterMap (cut r)).map (·.toInterval) = (l.map (·.toInterval)).filterMap (clip r) := by
  induction l with
  | nil => rfl
  | cons s rest ih =>
    simp only [List.filterMap_cons, List.map_cons, cut]
    cases clip r s.toInterval <;> simp [ih]

theorem around_tile (i : Input) (r : Interval) (valid : i.valid = true) (real : r.start < r.stop) :
    Tile r.start r.stop (((i.around r).filterMap (cut r)).map (·.toInterval)) := by
  simp only [Input.valid, Bool.and_eq_true, decide_eq_true_eq] at valid
  obtain ⟨⟨⟨⟨⟨⟨_, order⟩, _⟩, states⟩, _⟩, _⟩, _⟩ := valid
  rw [cut_shape]
  have first := clip_tile r ⟨r.start, i.opened⟩ real (by unfold into; simp only; omega)
  have last := clip_tile r ⟨i.ended, r.stop⟩ real (by unfold into; simp only; omega)
  have mid := clips_tile r real _ _ _ ((isTile_iff _ _ _).mp states)
  have all := tile_append _ _ _ _ _ first (tile_append _ _ _ _ _ mid last)
  have lo : into r r.start = r.start := by unfold into; omega
  have hi : into r r.stop = r.stop := by unfold into; omega
  rw [lo, hi] at all
  have shape : ((i.around r).map (·.toInterval)).filterMap (clip r) =
      (clip r ⟨r.start, i.opened⟩).toList ++ ((i.states.map (·.toInterval)).filterMap (clip r) ++
        (clip r ⟨i.ended, r.stop⟩).toList) := by
    simp only [Input.around, List.cons_append, List.map_cons, List.map_append, List.map_nil, List.filterMap_cons,
      List.filterMap_append, List.filterMap_nil]
    cases clip r ⟨r.start, i.opened⟩ <;> cases clip r ⟨i.ended, r.stop⟩ <;> simp
  rw [shape]; exact all

theorem pieces_row (i : Input) (valid : i.valid = true) :
    ∃ lo hi, Row lo hi (i.pieces.map (·.toInterval)) ∧ total (i.pieces.map (·.toInterval)) = total i.running := by
  have rows : ∃ lo hi, Row lo hi i.running := by
    simp only [Input.valid, Bool.and_eq_true] at valid
    obtain ⟨hi, row⟩ := (isRow_iff _ _).mp valid.1.1.1.1.1.1
    exact ⟨_, hi, row⟩
  obtain ⟨lo, hi, row⟩ := rows
  have go : ∀ (l : List Interval) (lo : Int), Row lo hi l →
      Row lo hi ((l.flatMap fun r => (i.around r).filterMap (cut r)).map (·.toInterval)) ∧
        total ((l.flatMap fun r => (i.around r).filterMap (cut r)).map (·.toInterval)) = total l := by
    intro l
    induction l with
    | nil => intro lo h; exact ⟨h, rfl⟩
    | cons r rest ih =>
      intro lo h
      obtain ⟨a, b, c⟩ := h
      have tile := around_tile i r valid b
      obtain ⟨x, y⟩ := ih _ c
      simp only [List.flatMap_cons, List.map_append]
      refine ⟨row_append _ _ _ _ _ ?_ x, ?_⟩
      · have := tile_row _ _ _ tile
        exact row_append [] _ lo r.start _ a this
      · have := (tile_total _ _ _ tile).1
        simp only [total, List.map_append, List.sum_append, List.map_cons, List.sum_cons] at this y ⊢
        simp only [Interval.length] at this ⊢; omega
  exact ⟨lo, hi, go _ _ row⟩

/-! ### Which positions count (B-BR-EMP-462) -/

inductive Fate | outside | inaccurate | tooFast | accepted (piece : Span)
  deriving DecidableEq

def Fate.isAccepted : Fate → Bool | .accepted _ => true | _ => false

theorem accepted_counts (p : Span) : (Fate.accepted p).isAccepted = true := rfl
theorem others_do_not : Fate.outside.isAccepted = false ∧ Fate.inaccurate.isAccepted = false ∧
    Fate.tooFast.isAccepted = false := ⟨rfl, rfl, rfl⟩

def Interval.holds (g : Interval) (t : Int) : Bool := decide (g.start ≤ t) && decide (t < g.stop)

def tooFast (before f : Fix) : Bool :=
  decide (70 * (f.at_ - before.at_) < (f.metre - before.metre).natAbs * 1000)

/-- What becomes of one position. `before` is the last precise one that counted. -/
def judge (pieces : List Span) (before : Option Fix) (f : Fix) : Fate :=
  match pieces.find? (·.holds f.at_) with
  | none => .outside
  | some p => match p.mode with
    | .stopped .. => .outside
    | .recording precision =>
      if f.coarse ≠ decide (precision = .approximate) then .outside
      else if f.coarse = true then .accepted p
      else if 50 < f.accuracy then .inaccurate
      else if before.any (tooFast · f) = true then .tooFast
      else .accepted p

def after (before : Option Fix) (f : Fix) (fate : Fate) : Option Fix :=
  if fate.isAccepted && !f.coarse then some f else before

/-- The positions in the order of their instants, each with its fate. -/
def sift (pieces : List Span) : Option Fix → List Fix → List (Fix × Fate)
  | _, [] => []
  | before, f :: rest => (f, judge pieces before f) :: sift pieces (after before f (judge pieces before f)) rest

/-- Every stored position keeps its place and its values and has one fate: it counts, or it is counted under one reason.
None disappears. -/
@[rule "B-BR-EMP-462"]
theorem every_position_is_counted_once (pieces : List Span) (before : Option Fix) (fixes : List Fix) :
    (sift pieces before fixes).map (·.1) = fixes ∧
      ((sift pieces before fixes).filter (·.2.isAccepted)).length + (sift pieces before fixes).countP (·.2 = .outside) +
        (sift pieces before fixes).countP (·.2 = .inaccurate) + (sift pieces before fixes).countP (·.2 = .tooFast) =
      fixes.length := by
  induction fixes generalizing before with
  | nil => simp [sift]
  | cons f rest ih =>
    obtain ⟨a, b⟩ := ih (after before f (judge pieces before f))
    refine ⟨by simp [sift, a], ?_⟩
    simp only [sift, List.countP_cons, List.filter_cons, List.length_cons]
    cases h : judge pieces before f <;> simp only [h] at b <;> simp [accepted_counts, others_do_not] <;> omega

theorem judge_accepted {pieces : List Span} {before : Option Fix} {f : Fix} {p : Span}
    (h : judge pieces before f = .accepted p) :
    p ∈ pieces ∧ p.holds f.at_ = true ∧ (∃ precision, p.mode = .recording precision ∧
      (f.coarse = true ↔ precision = .approximate)) ∧
      (f.coarse = false → f.accuracy ≤ 50 ∧ ∀ b, before = some b → tooFast b f = false) := by
  unfold judge at h
  split at h
  · simp at h
  rename_i q found
  split at h
  · simp at h
  rename_i precision mode
  split at h
  · simp at h
  rename_i agree
  have agree : f.coarse = true ↔ precision = .approximate := by
    cases c : f.coarse <;> cases precision <;> simp [c] at agree ⊢
  have place := List.mem_of_find?_eq_some found
  have holds := List.find?_some found
  split at h
  · rename_i coarse
    simp only [Fate.accepted.injEq] at h; subst h
    exact ⟨place, holds, ⟨_, mode, agree⟩, fun x => by simp [coarse] at x⟩
  · split at h
    · simp at h
    rename_i accurate
    split at h
    · simp at h
    rename_i slow
    simp only [Fate.accepted.injEq] at h; subst h
    refine ⟨place, holds, ⟨_, mode, agree⟩, fun _ => ⟨by omega, fun b is => ?_⟩⟩
    cases t : tooFast b f <;> simp [is, t] at slow ⊢

/-- The precise positions that count, in order. -/
def precise (l : List (Fix × Fate)) : List Fix := (l.filter fun x => x.2.isAccepted && !x.1.coarse).map (·.1)

/-- Each position of the list and the one after it. -/
def Linked (r : Fix → Fix → Prop) : List Fix → Prop
  | a :: b :: rest => r a b ∧ Linked r (b :: rest)
  | _ => True

/-- A position counts only inside a time that was recorded with its own precision; a precise one has at most 50 m of
error and is never reached faster than 70 m/s from the precise one before it. -/
@[rule "B-BR-EMP-462"]
theorem what_counts_was_recorded_and_is_plausible (pieces : List Span) (before : Option Fix) (fixes : List Fix) :
    (∀ x ∈ sift pieces before fixes, ∀ p, x.2 = .accepted p → p ∈ pieces ∧ p.holds x.1.at_ = true ∧
      (∃ precision, p.mode = .recording precision ∧ (x.1.coarse = true ↔ precision = .approximate)) ∧
      (x.1.coarse = false → x.1.accuracy ≤ 50)) ∧
    Linked (tooFast · · = false) (before.toList ++ precise (sift pieces before fixes)) := by
  induction fixes generalizing before with
  | nil => refine ⟨by simp [sift], ?_⟩; cases before <;> simp [sift, precise, Linked]
  | cons f rest ih =>
    obtain ⟨a, b⟩ := ih (after before f (judge pieces before f))
    constructor
    · intro x m p is
      simp only [sift, List.mem_cons] at m
      rcases m with m | m
      · subst m
        obtain ⟨u, v, w, z⟩ := judge_accepted is
        exact ⟨u, v, w, fun c => (z c).1⟩
      · exact a x m p is
    · by_cases counts : ((judge pieces before f).isAccepted && !f.coarse) = true
      · have shape : precise (sift pieces before (f :: rest)) =
            f :: precise (sift pieces (after before f (judge pieces before f)) rest) := by
          simp only [sift, precise, List.filter_cons]
          simp only [counts]; rfl
        have next : after before f (judge pieces before f) = some f := by simp [after, counts]
        rw [shape]
        rw [next] at b ⊢
        simp only [Option.toList, List.singleton_append] at b
        cases before with
        | none => exact b
        | some y =>
          simp only [Bool.and_eq_true, Bool.not_eq_true'] at counts
          cases j : judge pieces (some y) f with
          | accepted p => exact ⟨((judge_accepted j).2.2.2 counts.2).2 y rfl, b⟩
          | outside | inaccurate | tooFast => simp [j, Fate.isAccepted] at counts
      · have shape : precise (sift pieces before (f :: rest)) =
            precise (sift pieces (after before f (judge pieces before f)) rest) := by
          simp only [sift, precise, List.filter_cons]
          simp only [counts]; rfl
        have next : after before f (judge pieces before f) = before := by simp [after, counts]
        rw [shape]; rw [next] at b ⊢; exact b

/-! ### The time without a record (B-BR-EMP-463) -/

structure Gap extends Interval where
  reason : Reason
  detector : Detector
  deriving DecidableEq

def Input.sifted (i : Input) : List (Fix × Fate) := sift i.pieces none i.fixes

/-- The positions that count, each with the piece that recorded it. -/
def Input.kept (i : Input) : List (Fix × Span) := i.sifted.filterMap fun x => match x.2 with
  | .accepted p => some (x.1, p)
  | _ => none

def inside (p : Span) (kept : List (Fix × Span)) : List Fix := (kept.filter (·.2 = p)).map (·.1)

def tooLong (a b : Int) : Bool := decide (180000 < b - a)

/-- The silences of a recorded time: more than three minutes without a position that counts. -/
def silent (stop : Int) (last : Int) : List Fix → List Interval
  | [] => if tooLong last stop then [⟨last, stop⟩] else []
  | f :: rest => (if tooLong last f.at_ then [⟨last, f.at_⟩] else []) ++ silent stop f.at_ rest

def gapsOf (kept : List (Fix × Span)) (p : Span) : List Gap := match p.mode with
  | .stopped reason detector => [⟨p.toInterval, reason, detector⟩]
  | .recording _ => (silent p.stop p.start (inside p kept)).map fun g => ⟨g, none, .server⟩

/-- Two gaps are one when they touch and say the same. -/
def alike (a b : Gap) : Bool :=
  decide (a.stop = b.start) && decide (a.reason = b.reason) && decide (a.detector = b.detector)

def glue : List Gap → List Gap
  | [] => []
  | g :: rest => match glue rest with
    | n :: more => if alike g n then ⟨⟨g.start, n.stop⟩, g.reason, g.detector⟩ :: more else g :: n :: more
    | [] => [g]

def Input.gaps (i : Input) : List Gap := glue (i.pieces.flatMap (gapsOf i.kept))

theorem kept_in_order (i : Input) (valid : i.valid = true) :
    i.kept.Pairwise fun a b => a.1.at_ < b.1.at_ := by
  have order : ∀ l : List Fix, rising l = true → l.Pairwise fun a b => a.at_ < b.at_ := by
    intro l
    induction l with
    | nil => simp
    | cons a rest ih =>
      intro h
      cases rest with
      | nil => simp
      | cons b more =>
        simp only [rising, Bool.and_eq_true, decide_eq_true_eq] at h
        have tail := ih h.2
        refine List.pairwise_cons.mpr ⟨fun x m => ?_, tail⟩
        cases List.mem_cons.mp m with
        | inl e => rw [e]; exact h.1
        | inr far => have := (List.pairwise_cons.mp tail).1 x far; omega
  simp only [Input.valid, Bool.and_eq_true] at valid
  have whole : (i.sifted.map (·.1)).Pairwise fun a b => a.at_ < b.at_ := by
    unfold Input.sifted; rw [(every_position_is_counted_once _ _ _).1]; exact order _ valid.1.2
  refine (List.pairwise_map.mp whole).filterMap _ fun a b less x hx y hy => ?_
  cases fa : a.2 <;> simp [fa] at hx
  cases fb : b.2 <;> simp [fb] at hy
  rw [← hx, ← hy]; exact less

/-- What the answer of `judge` says about each position that is kept. -/
theorem kept_facts (i : Input) (x : Fix × Span) (m : x ∈ i.kept) :
    x.2 ∈ i.pieces ∧ x.2.holds x.1.at_ = true ∧
      ∃ precision, x.2.mode = .recording precision ∧ (x.1.coarse = true ↔ precision = .approximate) := by
  obtain ⟨y, my, is⟩ := List.mem_filterMap.mp m
  cases fate : y.2 <;> simp [fate] at is
  subst is
  obtain ⟨a, b, c, _⟩ := (what_counts_was_recorded_and_is_plausible i.pieces none i.fixes).1 y my _ fate
  exact ⟨a, b, c⟩

theorem inside_facts (i : Input) (valid : i.valid = true) (p : Span) :
    (inside p i.kept).Pairwise (fun a b => a.at_ < b.at_) ∧
      ∀ f ∈ inside p i.kept, p.start ≤ f.at_ ∧ f.at_ < p.stop := by
  constructor
  · exact List.pairwise_map.mpr ((kept_in_order i valid).filter _)
  · intro f m
    obtain ⟨x, mx, is⟩ := List.mem_map.mp m
    obtain ⟨mk, e⟩ := List.mem_filter.mp mx
    have h := (kept_facts i x mk).2.1
    simp only [decide_eq_true_eq] at e
    rw [e, is] at h
    simpa [Interval.holds] using h

theorem silent_row (stop : Int) (l : List Fix) (last : Int) (sorted : l.Pairwise fun a b => a.at_ < b.at_)
    (bounds : ∀ f ∈ l, last ≤ f.at_ ∧ f.at_ < stop) (le : last ≤ stop) :
    Row last stop (silent stop last l) ∧ total (silent stop last l) ≤ stop - last ∧
      ∀ g ∈ silent stop last l, 180000 < g.length := by
  induction l generalizing last with
  | nil =>
    simp only [silent, tooLong, decide_eq_true_eq]
    split
    · exact ⟨⟨Int.le_refl _, by dsimp only; omega, Int.le_refl _⟩, by simp [total, Interval.length],
        by simp [Interval.length]; omega⟩
    · exact ⟨le, by simp [total]; omega, by simp⟩
  | cons f rest ih =>
    obtain ⟨a, b⟩ := bounds f (by simp)
    obtain ⟨less, sorted'⟩ := List.pairwise_cons.mp sorted
    obtain ⟨x, y, z⟩ := ih f.at_ sorted'
      (fun g m => ⟨by have := less g m; omega, (bounds g (by simp [m])).2⟩) (by omega)
    simp only [silent, tooLong, decide_eq_true_eq]
    split
    · refine ⟨⟨Int.le_refl _, by dsimp only; omega, x⟩, ?_, ?_⟩
      · simp only [total, List.singleton_append, List.map_cons, List.sum_cons, Interval.length] at y ⊢; omega
      · intro g m
        simp only [List.singleton_append, List.mem_cons] at m
        rcases m with m | m
        · subst m; simp [Interval.length]; omega
        · exact z g m
    · refine ⟨row_append [] _ last f.at_ stop a x, by simp only [List.nil_append]; omega, by simpa using z⟩

theorem glue_keeps (l : List Gap) (lo hi : Int) (row : Row lo hi (l.map (·.toInterval)))
    (long : ∀ g ∈ l, g.reason = none → 180000 < g.length ∧ g.detector = .server) :
    Row lo hi ((glue l).map (·.toInterval)) ∧ total ((glue l).map (·.toInterval)) = total (l.map (·.toInterval)) ∧
      (∀ g ∈ glue l, g.reason = none → 180000 < g.length ∧ g.detector = .server) := by
  induction l generalizing lo with
  | nil => exact ⟨row, rfl, by simp [glue]⟩
  | cons g rest ih =>
    obtain ⟨a, b, c⟩ := row
    obtain ⟨x, y, z⟩ := ih _ c fun n m => long n (List.mem_cons_of_mem _ m)
    have mine := long g (by simp)
    unfold glue
    split
    · rename_i n more e
      rw [e] at x y z
      obtain ⟨u, v, w⟩ := x
      split
      · rename_i same
        simp only [alike, Bool.and_eq_true, decide_eq_true_eq] at same
        refine ⟨⟨a, by dsimp only; dsimp only at b u v; omega, w⟩, ?_, ?_⟩
        · simp only [total, List.map_cons, List.sum_cons, Interval.length] at y ⊢; omega
        · intro q m none_
          simp only [List.mem_cons] at m
          rcases m with m | m
          · subst m
            obtain ⟨len, by_⟩ := mine none_
            refine ⟨?_, by_⟩
            simp only [Interval.length] at len ⊢; dsimp only at v; omega
          · exact z q (by simp [m]) none_
      · refine ⟨⟨a, b, u, v, w⟩, ?_, ?_⟩
        · simp only [total, List.map_cons, List.sum_cons, Interval.length] at y ⊢; omega
        · intro q m none_
          rcases List.mem_cons.mp m with m | m
          · subst m; exact mine none_
          · exact z q m none_
    · rename_i e
      rw [e] at x y
      refine ⟨⟨a, b, x⟩, ?_, ?_⟩
      · simp only [total, List.map_cons, List.sum_cons, List.map_nil, List.sum_nil] at y ⊢; omega
      · intro q m none_
        simp only [List.mem_singleton] at m; subst m; exact mine none_

/-- Neighbours in a list of gaps. -/
def Apart : List Gap → Prop
  | a :: b :: rest => alike a b = false ∧ Apart (b :: rest)
  | _ => True

theorem glue_apart (l : List Gap) : Apart (glue l) := by
  induction l with
  | nil => simp [glue, Apart]
  | cons g rest ih =>
    unfold glue
    split
    · rename_i n more e
      rw [e] at ih
      split
      · rename_i same
        simp only [alike, Bool.and_eq_true, decide_eq_true_eq] at same
        cases more with
        | nil => simp [Apart]
        | cons m more =>
          refine ⟨?_, ih.2⟩
          have := ih.1
          simp only [alike] at this ⊢
          rw [same.1.2, same.2]; exact this
      · rename_i no; exact ⟨by simpa using no, ih⟩
    · simp [Apart]

/-- The gaps are in order and never overlap, two that touch say something different, a lost signal lasted more than
three minutes and only the server says it, and all of them together are not longer than the time of the trip. -/
@[rule "B-BR-EMP-463"]
theorem the_gaps_are_a_part_of_the_running_time (i : Input) (valid : i.valid = true) :
    ∃ lo hi, Row lo hi (i.gaps.map (·.toInterval)) ∧ Apart i.gaps ∧
      (∀ g ∈ i.gaps, g.reason = none → 180000 < g.length ∧ g.detector = .server) ∧
      total (i.gaps.map (·.toInterval)) ≤ total i.running := by
  obtain ⟨lo, hi, row, same⟩ := pieces_row i valid
  have go : ∀ (l : List Span) (lo : Int), Row lo hi (l.map (·.toInterval)) →
      Row lo hi ((l.flatMap (gapsOf i.kept)).map (·.toInterval)) ∧
      total ((l.flatMap (gapsOf i.kept)).map (·.toInterval)) ≤ total (l.map (·.toInterval)) := by
    intro l
    induction l with
    | nil => intro lo h; exact ⟨h, Int.le_refl _⟩
    | cons p rest ih =>
      intro lo h
      obtain ⟨a, b, c⟩ := h
      obtain ⟨x, y⟩ := ih _ c
      have one : Row p.start p.stop ((gapsOf i.kept p).map (·.toInterval)) ∧
          total ((gapsOf i.kept p).map (·.toInterval)) ≤ p.stop - p.start := by
        unfold gapsOf
        split
        · exact ⟨⟨Int.le_refl _, b, Int.le_refl _⟩, by simp [total, Interval.length]⟩
        · obtain ⟨sorted, bounds⟩ := inside_facts i valid p
          obtain ⟨u, v, _⟩ := silent_row p.stop _ p.start sorted bounds (Int.le_of_lt b)
          rw [List.map_map]
          have : ((fun g : Gap => g.toInterval) ∘ fun g => (⟨g, none, .server⟩ : Gap)) = id := rfl
          rw [this, List.map_id]; exact ⟨u, v⟩
      simp only [List.flatMap_cons, List.map_append]
      refine ⟨row_append [] _ lo p.start hi a (row_append _ _ _ _ _ one.1 x), ?_⟩
      have := one.2
      simp only [total, List.map_append, List.sum_append, List.map_cons, List.sum_cons] at this y ⊢
      simp only [Interval.length] at this y ⊢; omega
  obtain ⟨x, y⟩ := go _ _ row
  have long : ∀ g ∈ i.pieces.flatMap (gapsOf i.kept), g.reason = none → 180000 < g.length ∧ g.detector = .server := by
    intro g m none_
    obtain ⟨p, mp, mg⟩ := List.mem_flatMap.mp m
    unfold gapsOf at mg
    split at mg
    · rename_i reason detector mode
      exfalso
      simp only [List.mem_singleton] at mg; subst mg
      -- A piece that was not recorded always has a reason.
      have reasons : ∀ q ∈ i.pieces, q.mode.valid = true := by
        simp only [Input.valid, Bool.and_eq_true, List.all_eq_true] at valid
        intro q mq
        obtain ⟨r, _, mr⟩ := List.mem_flatMap.mp mq
        obtain ⟨s, ms, is⟩ := List.mem_filterMap.mp mr
        have : q.mode = s.mode := by
          simp only [cut, Option.map_eq_some_iff] at is; obtain ⟨_, _, e⟩ := is; rw [← e]
        rw [this]
        simp only [Input.around, List.cons_append, List.mem_cons, List.mem_append, List.not_mem_nil, or_false] at ms
        rcases ms with ms | ms | ms
        · subst ms; rfl
        · exact valid.1.1.2 s ms
        · subst ms; exact valid.1.1.1.1.2
      have := reasons p mp
      simp only at none_
      rw [mode, none_] at this; simp [Mode.valid, isReason] at this
    · obtain ⟨q, mq, is⟩ := List.mem_map.mp mg
      subst is
      obtain ⟨sorted, bounds⟩ := inside_facts i valid p
      have real : p.start ≤ p.stop := by
        have piece : ∀ (l : List Span) (lo : Int), Row lo hi (l.map (·.toInterval)) → ∀ q ∈ l, q.start < q.stop := by
          intro l
          induction l with
          | nil => simp
          | cons a rest ih =>
            intro lo h q m
            cases List.mem_cons.mp m with
            | inl e => rw [e]; exact h.2.1
            | inr e => exact ih _ h.2.2 q e
        have := piece _ _ row p mp; omega
      exact ⟨(silent_row p.stop _ p.start sorted bounds real).2.2 q mq, rfl⟩
  obtain ⟨u, v, w⟩ := glue_keeps _ _ _ x long
  exact ⟨lo, hi, u, glue_apart _, w, by unfold Input.gaps; rw [v, ← same]; exact y⟩

/-- The members of a row lie between its limits. -/
theorem row_member (l : List Interval) (lo hi : Int) (row : Row lo hi l) :
    lo ≤ hi ∧ ∀ g ∈ l, lo ≤ g.start ∧ g.start < g.stop ∧ g.stop ≤ hi := by
  induction l generalizing lo with
  | nil => exact ⟨row, by simp⟩
  | cons g rest ih =>
    obtain ⟨a, b, c⟩ := row
    obtain ⟨d, e⟩ := ih _ c
    refine ⟨by omega, fun q m => ?_⟩
    rcases List.mem_cons.mp m with m | m
    · subst m; exact ⟨a, b, d⟩
    · have := e q m; exact ⟨by omega, this.2⟩

/-- Putting neighbours together loses no time, adds none and changes no reason. -/
theorem glue_same (l : List Gap) (real : ∀ g ∈ l, g.start ≤ g.stop) :
    (∀ g ∈ glue l, g.start ≤ g.stop) ∧
      (∀ g ∈ l, ∃ n ∈ glue l, n.start ≤ g.start ∧ g.stop ≤ n.stop ∧ n.reason = g.reason ∧ n.detector = g.detector) ∧
      ∀ n ∈ glue l, ∀ t, n.start ≤ t → t < n.stop →
        ∃ g ∈ l, g.start ≤ t ∧ t < g.stop ∧ g.reason = n.reason ∧ g.detector = n.detector := by
  induction l with
  | nil => simp [glue]
  | cons g rest ih =>
    obtain ⟨x, y, z⟩ := ih fun n m => real n (List.mem_cons_of_mem _ m)
    have mine := real g (by simp)
    unfold glue
    split
    · rename_i n more e
      rw [e] at x y z
      have next := x n (by simp)
      split
      · rename_i same
        simp only [alike, Bool.and_eq_true, decide_eq_true_eq] at same
        obtain ⟨⟨touch, reason⟩, by_⟩ := same
        refine ⟨fun q m => ?_, fun q m => ?_, fun q m t after before => ?_⟩
        · rcases List.mem_cons.mp m with m | m
          · subst m; dsimp only; omega
          · exact x q (by simp [m])
        · rcases List.mem_cons.mp m with m | m
          · subst m; exact ⟨_, List.mem_cons_self .., Int.le_refl _, by dsimp only; omega, rfl, rfl⟩
          · obtain ⟨w, mw, a, b, c, d⟩ := y q m
            rcases List.mem_cons.mp mw with mw | mw
            · subst mw
              exact ⟨_, List.mem_cons_self .., by dsimp only; omega, b, reason.trans c, by_.trans d⟩
            · exact ⟨w, List.mem_cons_of_mem _ mw, a, b, c, d⟩
        · rcases List.mem_cons.mp m with m | m
          · subst m
            dsimp only at after before ⊢
            by_cases early : t < g.stop
            · exact ⟨g, by simp, after, early, rfl, rfl⟩
            · obtain ⟨w, mw, a, b, c, d⟩ := z n (by simp) t (by omega) before
              exact ⟨w, List.mem_cons_of_mem _ mw, a, b, c.trans reason.symm, d.trans by_.symm⟩
          · obtain ⟨w, mw, rest_⟩ := z q (by simp [m]) t after before
            exact ⟨w, List.mem_cons_of_mem _ mw, rest_⟩
      · refine ⟨fun q m => ?_, fun q m => ?_, fun q m t after before => ?_⟩
        · rcases List.mem_cons.mp m with m | m
          · subst m; exact mine
          · exact x q m
        · rcases List.mem_cons.mp m with m | m
          · subst m; exact ⟨q, by simp, Int.le_refl _, Int.le_refl _, rfl, rfl⟩
          · obtain ⟨w, mw, rest_⟩ := y q m
            exact ⟨w, List.mem_cons_of_mem _ mw, rest_⟩
        · rcases List.mem_cons.mp m with m | m
          · subst m; exact ⟨q, by simp, after, before, rfl, rfl⟩
          · obtain ⟨w, mw, rest_⟩ := z q m t after before
            exact ⟨w, List.mem_cons_of_mem _ mw, rest_⟩
    · rename_i e
      rw [e] at y
      refine ⟨by simpa using mine, fun q m => ?_, fun q m t after before => ?_⟩
      · rcases List.mem_cons.mp m with m | m
        · subst m; exact ⟨q, by simp, Int.le_refl _, Int.le_refl _, rfl, rfl⟩
        · obtain ⟨w, mw, _⟩ := y q m; simp at mw
      · simp only [List.mem_singleton] at m; subst m; exact ⟨q, by simp, after, before, rfl, rfl⟩

/-- More than three minutes without a position are inside one silence, wherever they are looked at. -/
theorem silence_is_seen (stop : Int) (l : List Fix) (last a b : Int) (lo : last ≤ a) (hi : b ≤ stop)
    (long : 180000 < b - a) (nothing : ∀ f ∈ l, ¬(a < f.at_ ∧ f.at_ < b)) :
    ∃ g ∈ silent stop last l, g.start ≤ a ∧ b ≤ g.stop := by
  induction l generalizing last with
  | nil =>
    refine ⟨⟨last, stop⟩, ?_, lo, hi⟩
    simp only [silent, tooLong, decide_eq_true_eq]
    rw [ite_eq_left (by omega)]; simp
  | cons f rest ih =>
    simp only [silent]
    by_cases before : f.at_ ≤ a
    · obtain ⟨g, m, x⟩ := ih f.at_ before fun q m => nothing q (List.mem_cons_of_mem _ m)
      exact ⟨g, List.mem_append.mpr (.inr m), x⟩
    · have later := nothing f (by simp)
      refine ⟨⟨last, f.at_⟩, List.mem_append.mpr (.inl ?_), lo, by dsimp only; omega⟩
      simp only [tooLong, decide_eq_true_eq]
      rw [ite_eq_left (by omega)]; simp

theorem pieces_real (i : Input) (valid : i.valid = true) (p : Span) (m : p ∈ i.pieces) : p.start < p.stop := by
  obtain ⟨_, _, row, _⟩ := pieces_row i valid
  exact ((row_member _ _ _ row).2 p.toInterval (List.mem_map_of_mem m)).2.1

theorem gapsOf_inside (i : Input) (valid : i.valid = true) (p : Span) (m : p ∈ i.pieces) (g : Gap)
    (mg : g ∈ gapsOf i.kept p) : p.start ≤ g.start ∧ g.start < g.stop ∧ g.stop ≤ p.stop := by
  have real := pieces_real i valid p m
  unfold gapsOf at mg
  split at mg
  · simp only [List.mem_singleton] at mg; subst mg; exact ⟨Int.le_refl _, real, Int.le_refl _⟩
  · obtain ⟨q, mq, is⟩ := List.mem_map.mp mg
    subst is
    obtain ⟨sorted, bounds⟩ := inside_facts i valid p
    exact (row_member _ _ _ (silent_row p.stop _ p.start sorted bounds (by omega)).1).2 q mq

theorem gaps_real (i : Input) (valid : i.valid = true) : ∀ g ∈ i.pieces.flatMap (gapsOf i.kept), g.start ≤ g.stop := by
  intro g m
  obtain ⟨p, mp, mg⟩ := List.mem_flatMap.mp m
  have := gapsOf_inside i valid p mp g mg; omega

/-- No time without a record is left out. Each instant of the trip at which the session did not record, also before it
opened and after it ended, is in a gap with the reason and the detector of that state; and wherever more than three
minutes of a recorded time have no position that counts, they are in a gap that the server calls a lost signal. -/
@[rule "B-BR-EMP-463"]
theorem no_time_without_a_record_is_left_out (i : Input) (valid : i.valid = true) :
    (∀ r ∈ i.running, ∀ s ∈ i.around r, ∀ reason detector, s.mode = .stopped reason detector →
      ∀ t, r.holds t = true → s.holds t = true →
        ∃ g ∈ i.gaps, g.holds t = true ∧ g.reason = reason ∧ g.detector = detector) ∧
    ∀ p ∈ i.pieces, ∀ precision, p.mode = .recording precision → ∀ a b, p.start ≤ a → b ≤ p.stop → 180000 < b - a →
      (∀ x ∈ i.kept, ¬(a < x.1.at_ ∧ x.1.at_ < b)) →
        ∃ g ∈ i.gaps, g.start ≤ a ∧ b ≤ g.stop ∧ g.reason = none ∧ g.detector = .server := by
  have whole := (glue_same _ (gaps_real i valid)).2.1
  constructor
  · intro r mr s ms reason detector mode t inR inS
    simp only [Interval.holds, Bool.and_eq_true, decide_eq_true_eq] at inR inS
    have piece : cut r s = some ⟨⟨max r.start s.start, min r.stop s.stop⟩, s.mode⟩ := by
      simp only [cut, clip]; rw [ite_eq_left (by omega)]; rfl
    have mp : (⟨⟨max r.start s.start, min r.stop s.stop⟩, s.mode⟩ : Span) ∈ i.pieces :=
      List.mem_flatMap.mpr ⟨r, mr, List.mem_filterMap.mpr ⟨s, ms, piece⟩⟩
    obtain ⟨n, mn, a, b, c, d⟩ := whole ⟨⟨max r.start s.start, min r.stop s.stop⟩, reason, detector⟩
      (List.mem_flatMap.mpr ⟨_, mp, by simp [gapsOf, mode]⟩)
    dsimp only at a b c d
    exact ⟨n, mn, by simp only [Interval.holds, Bool.and_eq_true, decide_eq_true_eq]; omega, c, d⟩
  · intro p mp precision mode a b lo hi long nothing
    obtain ⟨g, mg, x, y⟩ := silence_is_seen p.stop (inside p i.kept) p.start a b lo hi long (by
      intro f m
      obtain ⟨z, mz, is⟩ := List.mem_map.mp m
      rw [← is]; exact nothing z (List.mem_filter.mp mz).1)
    obtain ⟨n, mn, u, v, w, z⟩ := whole ⟨g, none, .server⟩
      (List.mem_flatMap.mpr ⟨p, mp, by simp only [gapsOf, mode]; exact List.mem_map_of_mem mg⟩)
    dsimp only at u v w z
    exact ⟨n, mn, by omega, by omega, w, z⟩

/-- No gap is invented: each of its instants lies in the time of the trip, where the session did not record for that
reason, or where it recorded and the signal was lost. -/
@[rule "B-BR-EMP-463"]
theorem every_gap_is_a_time_of_the_trip_without_a_record (i : Input) (valid : i.valid = true) (g : Gap)
    (m : g ∈ i.gaps) (t : Int) (inG : g.holds t = true) :
    ∃ p ∈ i.pieces, p.holds t = true ∧ (p.mode = .stopped g.reason g.detector ∨
      (∃ precision, p.mode = .recording precision) ∧ g.reason = none ∧ g.detector = .server) := by
  simp only [Interval.holds, Bool.and_eq_true, decide_eq_true_eq] at inG
  obtain ⟨o, mo, a, b, c, d⟩ := (glue_same _ (gaps_real i valid)).2.2 g m t inG.1 inG.2
  obtain ⟨p, mp, mg⟩ := List.mem_flatMap.mp mo
  have limits := gapsOf_inside i valid p mp o mg
  refine ⟨p, mp, by simp only [Interval.holds, Bool.and_eq_true, decide_eq_true_eq]; omega, ?_⟩
  unfold gapsOf at mg
  split at mg
  · rename_i reason detector mode
    simp only [List.mem_singleton] at mg; subst mg
    exact .inl (by rw [mode, ← c, ← d])
  · rename_i precision mode
    obtain ⟨q, _, is⟩ := List.mem_map.mp mg
    subst is
    exact .inr ⟨⟨precision, mode⟩, c.symm, d.symm⟩

/-! ### The distance (B-BR-EMP-464) -/

/-- The precise positions of one recorded time, cut at every silence. -/
def runs (last : Int) (run : List Fix) : List Fix → List (List Fix)
  | [] => if run = [] then [] else [run]
  | f :: rest =>
    if tooLong last f.at_ then (if run = [] then [] else [run]) ++ runs f.at_ [f] rest else runs f.at_ (run ++ [f]) rest

def runsOf (kept : List (Fix × Span)) (p : Span) : List (List Fix) := match p.mode with
  | .recording .precise => runs p.start [] (inside p kept)
  | _ => []

def Input.runs (i : Input) : List (List Fix) := i.pieces.flatMap (runsOf i.kept)

/-- The way from an anchor. A step of less than ten metres does not count and does not move the anchor. -/
def steps (anchor : Fix) : List Fix → Nat
  | [] => 0
  | f :: rest =>
    let step := (f.metre - anchor.metre).natAbs
    if 10 ≤ step then step + steps f rest else steps anchor rest

def way : List Fix → Nat | [] => 0 | a :: rest => steps a rest

structure Result where
  expected : Int
  gap : Int
  coverage : Option Int
  quality : Quality
  distance : Option Nat

/-- `ProcessTrack`, without the counters and the gaps, which are above. -/
def Input.result (i : Input) : Option Result :=
  let expected := total (i.pieces.map (·.toInterval)) / 1000
  let gap := min expected ((total (i.gaps.map (·.toInterval)) + 999) / 1000)
  let coarse := i.pieces.any fun p => decide (p.mode = .recording .approximate)
  (classify expected gap i.kept.length coarse).map fun (coverage, quality) =>
    { expected, gap, coverage, quality,
      distance := if quality = .insufficient then none
        else if i.runs.all (fun r => decide (r.length < 2)) then none else some (i.runs.map way).sum }

/-- Each position of a run and the next one. -/
def Unbroken : List Fix → Prop
  | a :: b :: rest => b.at_ - a.at_ ≤ 180000 ∧ Unbroken (b :: rest)
  | _ => True

theorem unbroken_append (l : List Fix) (f : Fix) (last : Int) (h : Unbroken l)
    (end_ : ∀ x, l.getLast? = some x → x.at_ = last) (le : f.at_ - last ≤ 180000) : Unbroken (l ++ [f]) := by
  induction l with
  | nil => simp [Unbroken]
  | cons a rest ih =>
    cases rest with
    | nil => have := end_ a rfl; exact ⟨by omega, by simp [Unbroken]⟩
    | cons b more => exact ⟨h.1, ih h.2 fun x is => end_ x (by simpa [List.getLast?_cons_cons] using is)⟩

theorem runs_facts (l : List Fix) (last : Int) (run : List Fix) (h : Unbroken run)
    (end_ : ∀ x, run.getLast? = some x → x.at_ = last) :
    ∀ r ∈ runs last run l, Unbroken r ∧ ∀ f ∈ r, f ∈ run ∨ f ∈ l := by
  induction l generalizing last run with
  | nil =>
    intro r m; unfold runs at m
    split at m
    · simp at m
    · simp only [List.mem_singleton] at m; subst m; exact ⟨h, fun f m => .inl m⟩
  | cons f rest ih =>
    intro r m; unfold runs at m
    split at m
    · rcases List.mem_append.mp m with m | m
      · split at m
        · simp at m
        · simp only [List.mem_singleton] at m; subst m; exact ⟨h, fun f m => .inl m⟩
      · obtain ⟨a, b⟩ := ih f.at_ [f] (by simp [Unbroken]) (by simp) r m
        refine ⟨a, fun x mx => .inr ?_⟩
        rcases b x mx with y | y <;> simp_all
    · rename_i short
      have le : f.at_ - last ≤ 180000 := by simp only [tooLong, decide_eq_true_eq] at short; omega
      obtain ⟨a, b⟩ := ih f.at_ (run ++ [f]) (unbroken_append run f last h end_ le) (by simp) r m
      refine ⟨a, fun x mx => ?_⟩
      rcases b x mx with y | y
      · rcases List.mem_append.mp y with y | y
        · exact .inl y
        · simp only [List.mem_singleton] at y; subst y; exact .inr (by simp)
      · exact .inr (by simp [y])

/-- What is measured is one unbroken record: every run is of one precise time of recording, with precise positions that
count and never more than three minutes between two of them. So nothing is added across a gap nor from an approximate
time. -/
@[rule "B-BR-EMP-464"]
theorem a_run_never_crosses_a_gap (i : Input) (r : List Fix) (m : r ∈ i.runs) :
    Unbroken r ∧ ∃ p ∈ i.pieces, p.mode = .recording .precise ∧
      ∀ f ∈ r, p.holds f.at_ = true ∧ f.coarse = false ∧ (f, p) ∈ i.kept := by
  obtain ⟨p, mp, mr⟩ := List.mem_flatMap.mp m
  unfold runsOf at mr
  split at mr
  · rename_i mode
    obtain ⟨a, b⟩ := runs_facts _ _ [] (by simp [Unbroken]) (by simp) r mr
    refine ⟨a, p, mp, mode, fun f mf => ?_⟩
    have := (b f mf).resolve_left (by simp)
    obtain ⟨x, mx, is⟩ := List.mem_map.mp this
    obtain ⟨mk, e⟩ := List.mem_filter.mp mx
    simp only [decide_eq_true_eq] at e
    obtain ⟨_, holds, precision, recorded, coarse⟩ := kept_facts i x mk
    rw [e, is] at holds
    rw [e, mode] at recorded
    simp only [Mode.recording.injEq] at recorded
    rw [is, ← recorded] at coarse
    exact ⟨holds, by cases c : f.coarse <;> simp_all, by rw [← e, ← is]; exact mk⟩
  · simp at mr

/-- Two runs that follow each other are parted by more than three minutes. -/
def Parted : List (List Fix) → Prop
  | r :: next :: rest => (∃ x y, r.getLast? = some x ∧ next.head? = some y ∧ 180000 < y.at_ - x.at_) ∧
      Parted (next :: rest)
  | _ => True

theorem runs_whole (l : List Fix) (last : Int) (run : List Fix)
    (end_ : ∀ x, run.getLast? = some x → x.at_ = last) :
    (runs last run l).flatten = run ++ l ∧ Parted (runs last run l) ∧
      (run ≠ [] → ∃ r more, runs last run l = r :: more ∧ r.head? = run.head?) := by
  induction l generalizing last run with
  | nil =>
    unfold runs
    split
    · rename_i none_; subst none_; simp [Parted]
    · simp [Parted]
  | cons f rest ih =>
    unfold runs
    split
    · rename_i long
      simp only [tooLong, decide_eq_true_eq] at long
      obtain ⟨a, b, c⟩ := ih f.at_ [f] (by simp)
      obtain ⟨r, more, shape, first⟩ := c (by simp)
      by_cases none_ : run = []
      · subst none_; simp [a, b]
      · rw [ite_eq_right none_]
        refine ⟨by simp [a], ?_, fun _ => ⟨run, _, rfl, rfl⟩⟩
        rw [shape] at b ⊢
        refine ⟨⟨run.getLast none_, f, List.getLast?_eq_some_getLast none_, by simpa using first, ?_⟩, b⟩
        rw [end_ _ (List.getLast?_eq_some_getLast none_)]; exact long
    · obtain ⟨a, b, c⟩ := ih f.at_ (run ++ [f]) (by simp)
      refine ⟨by simp [a], b, fun some_ => ?_⟩
      obtain ⟨r, more, shape, first⟩ := c (by simp)
      exact ⟨r, more, shape, by rw [first]; cases run <;> simp at some_ ⊢⟩

/-- The runs of a precise time hold every precise position that counts, once and in order, and one run ends only where
more than three minutes have no position. So no part of the way is left out in silence. -/
@[rule "B-BR-EMP-464"]
theorem the_runs_leave_no_position_out (i : Input) (p : Span) (mode : p.mode = .recording .precise) :
    (runsOf i.kept p).flatten = inside p i.kept ∧ Parted (runsOf i.kept p) := by
  have := runs_whole (inside p i.kept) p.start [] (by simp)
  simp only [runsOf, mode]; exact ⟨by simpa using this.1, this.2.1⟩

/-- The whole path between the positions, with every small step. -/
def path (anchor : Fix) : List Fix → Nat
  | [] => 0
  | f :: rest => (f.metre - anchor.metre).natAbs + path f rest

theorem steps_le (l : List Fix) (a : Fix) (b : Fix) : steps a l ≤ (b.metre - a.metre).natAbs + path b l := by
  induction l generalizing a b with
  | nil => simp [steps]
  | cons f rest ih =>
    simp only [steps, path]
    split
    · have := ih f f; omega
    · have := ih a f; omega

/-- Small movements around one place add nothing, and the distance is never longer than the path of the positions. -/
@[rule "B-BR-EMP-464"]
theorem the_distance_is_not_longer_than_the_path (a : Fix) (rest : List Fix) :
    way (a :: rest) ≤ path a rest ∧ ((∀ f ∈ rest, (f.metre - a.metre).natAbs < 10) → way (a :: rest) = 0) := by
  refine ⟨by have := steps_le rest a a; simp only [way]; omega, fun small => ?_⟩
  simp only [way]
  induction rest with
  | nil => rfl
  | cons f more ih =>
    have near := small f (by simp)
    simp only [steps]
    rw [ite_eq_right (by omega)]
    exact ih fun x m => small x (List.mem_cons_of_mem _ m)

/-- When every step reaches ten metres, the distance is the whole path. -/
@[rule "B-BR-EMP-464"]
theorem every_step_of_ten_metres_counts (a : Fix) (rest : List Fix)
    (far : Linked (fun x y => 10 ≤ (y.metre - x.metre).natAbs) (a :: rest)) : way (a :: rest) = path a rest := by
  simp only [way]
  induction rest generalizing a with
  | nil => rfl
  | cons f more ih =>
    simp only [steps, path]
    rw [ite_eq_left far.1, ih f far.2]

/-- A distance that cannot be measured is absent and never zero: it exists exactly when the quality is enough and one
run has two positions. -/
@[rule "B-BR-EMP-464"]
theorem an_unmeasured_distance_is_absent (i : Input) (r : Result) (h : i.result = some r) :
    (r.distance = none ↔ r.quality = .insufficient ∨ ∀ run ∈ i.runs, run.length < 2) ∧
      (r.quality ≠ .insufficient → 2 ≤ i.kept.length ∧ r.gap * 2 ≤ r.expected) := by
  simp only [Input.result, Option.map_eq_some_iff] at h
  obtain ⟨⟨coverage, quality⟩, c, is⟩ := h
  subst is
  constructor
  · dsimp only
    by_cases q : quality = .insufficient
    · simp [q]
    · simp only [q, ite_false, false_or]
      split
      · rename_i all; simp only [List.all_eq_true, decide_eq_true_eq] at all; simpa using all
      · rename_i all; simp only [List.all_eq_true, decide_eq_true_eq] at all; simpa using all
  · intro enough
    have := (the_quality_follows_the_missing_time _ _ _ _ _ _ c).2.1
    dsimp only at enough ⊢
    have no := mt this.mpr enough
    simp only [not_or, Int.not_lt] at no
    omega

/-! ### Cases for the code -/

def optional (value : Option Int) : Json := match value with | some n => toJson n | none => Json.null

def classifyCases : Array Json := Id.run do
  let mut all : List (Int × Int × Int × Bool) := []
  for coarse in [false, true] do
    for fixes in ([-1, 0, 1, 2, 3] : List Int) do
      all := all ++ [(1000, 0, fixes, coarse), (1000, 600, fixes, coarse), (0, 0, fixes, coarse)]
    -- The limits of 900 and 500 permille, also where the division rounds.
    for (expected, gap) in ([(1000, 99), (1000, 100), (1000, 101), (1000, 499), (1000, 500), (1000, 501), (1000, 1000),
        (1000, 1001), (999, 99), (999, 100), (999, 499), (999, 500), (1001, 100), (1001, 101), (1001, 500), (1001, 501),
        (7, 0), (7, 1), (7, 3), (7, 4), (1, 0), (1, 1), (0, 0), (0, 1), (-1, 0), (10, -1), (20400, 1020),
        (1000000000000, 100000000000), (1000000000000, 100000000001), (1000000000001, 0)] : List (Int × Int)) do
      all := all ++ [(expected, gap, 2, coarse)]
  return (all.map fun (expected, gap, fixes, coarse) =>
    vector (Json.mkObj [("expected", toJson expected), ("gap", toJson gap), ("fixes", toJson fixes),
        ("coarse", coarse)])
      (match classify expected gap fixes coarse with
        | none => Json.null
        | some (c, q) => Json.mkObj [("coverage", optional c), ("quality", q.code)])).toArray

def Mode.json : Mode → List (String × Json)
  | .recording .precise => [("precision", "PRECISE"), ("reason", ""), ("detector", "")]
  | .recording .approximate => [("precision", "APPROXIMATE"), ("reason", ""), ("detector", "")]
  | .stopped r d => [("precision", ""), ("reason", reasonCode r), ("detector", d.code)]

def Interval.json (g : Interval) : List (String × Json) := [("start", toJson g.start), ("stop", toJson g.stop)]

def Input.json (i : Input) : Json := Json.mkObj [
  ("running", Json.arr (i.running.map fun r => Json.mkObj r.json).toArray), ("opened", toJson i.opened),
  ("ended", toJson i.ended),
  ("states", Json.arr (i.states.map fun s => Json.mkObj (s.toInterval.json ++ s.mode.json)).toArray),
  ("endReason", reasonCode i.endReason), ("endDetector", i.endDetector.code),
  ("fixes", Json.arr (i.fixes.map fun f => Json.arr #[toJson f.at_, toJson f.metre, toJson f.accuracy,
    toJson (if f.coarse then (1 : Int) else 0)]).toArray)]

def trackCase (i : Input) : Json := vector i.json <|
  match (if i.valid then i.result else none) with
  | none => Json.null
  | some r =>
    let count (p : Fate → Bool) : Nat := i.sifted.countP fun x => p x.2
    Json.mkObj [("expected", toJson r.expected), ("gap", toJson r.gap), ("coverage", optional r.coverage),
      ("quality", r.quality.code), ("distance", optional (r.distance.map Int.ofNat)), ("accepted", i.kept.length),
      ("coarse", i.kept.countP (·.1.coarse)), ("outside", count (· = .outside)),
      ("inaccurate", count (· = .inaccurate)),
      ("tooFast", count (· = .tooFast)),
      ("lines", if r.quality = .insufficient then 0 else i.runs.countP fun run => decide (2 ≤ run.length)),
      ("gaps", Json.arr (i.gaps.map fun g => Json.mkObj (g.toInterval.json ++
        [("reason", Json.str (reasonCode g.reason)), ("detector", Json.str g.detector.code)])).toArray)]

def trackCases : Array Json := Id.run do
  let sec (n : Int) : Int := n * 1000
  let on (a b : Int) (precision : Precision := .precise) : Span := ⟨⟨sec a, sec b⟩, .recording precision⟩
  let off (a b : Int) (c : Cause) (d : Detector := .device) : Span := ⟨⟨sec a, sec b⟩, .stopped (some c) d⟩
  let at_ (t m : Int) (accuracy : Int := 5) (coarse : Bool := false) : Fix := ⟨sec t, m, accuracy, coarse⟩
  let line (a b every speed : Nat) (coarse : Bool := false) : List Fix :=
    (List.range ((b - a) / every + 1)).map fun (n : Nat) => at_ (a + n * every) ((a + n * every) * speed) 5 coarse
  let one (states : List Span) (fixes : List Fix) : Input :=
    { running := [⟨0, sec 1200⟩], opened := 0, ended := sec 1200, states, fixes }
  let whole (fixes : List Fix) : Input := one [on 0 1200] fixes
  let steady := line 0 1200 60 1
  let mut all : List Input := [whole steady, whole [], whole [at_ 0 0], whole [at_ 0 0, at_ 60 60],
    whole (line 0 1140 60 1)]
  -- The silence of three minutes, one millisecond on each side, at the start, in the middle and at the end.
  for ms in ([179999, 180000, 180001] : List Int) do
    all := all ++ [whole (⟨ms, 0, 5, false⟩ :: (line 240 1140 60 1)), whole ((line 0 600 60 1) ++
        [⟨sec 600 + ms, 900, 5, false⟩] ++ line 840 1140 60 1),
      whole ((line 0 960 60 1) ++ [⟨sec 1200 - ms, 1100, 5, false⟩])]
  -- Coverage around its two limits: the silence of the middle grows.
  for missing in ([120, 121, 599, 600, 601, 700] : List Int) do
    all := all ++ [whole ((line 0 60 60 1) ++ (line 0 1140 60 1).filterMap fun f =>
        if sec (60 + missing) ≤ f.at_ then some f else none),
      one [on 0 1200] ((line 0 300 60 1) ++ [at_ (300 + missing) (300 + missing)] ++ (line 0 1140 60 1).filter fun f =>
        decide (sec (300 + missing) < f.at_)),
      one [on 0 400, off 400 (400 + missing) .processStopped, on (400 + missing) 1200] steady]
  -- The accuracy, the speed and the coarse flag of single positions.
  for accuracy in ([0, 49, 50, 51, 900] : List Int) do
    all := all ++ [whole (steady.map fun f => if f.at_ = sec 300 then { f with accuracy } else f)]
  for metre in ([300 + 69, 300 + 71, 300 - 69, 300 - 71, 300] : List Int) do
    all := all ++ [whole ((line 0 300 60 1) ++ [at_ 301 metre] ++ line 360 1200 60 1)]
  all := all ++ [whole (steady.map fun f => if f.at_ = sec 300 then { f with coarse := true } else f),
    whole (steady.map fun f => if f.at_ = sec 300 then { f with accuracy := 51, metre := 90000 } else f)]
  -- Small steps: around one place, just under and just over ten metres.
  for step in ([0, 4, 5, 9, 11, 12] : List Int) do
    all := all ++ [whole ((List.range 21).map fun (n : Nat) => at_ (n * 60) (step * n)),
      whole ((List.range 21).map fun (n : Nat) => at_ (n * 60) (if n % 2 = 0 then 0 else step))]
  -- An approximate time alone, first, in the middle and after a reduction.
  all := all ++ [one [on 0 1200 .approximate] (line 0 1140 60 1 true), one [on 0 1200 .approximate] steady,
    one [on 0 600, on 600 1200 .approximate] ((line 0 540 60 1) ++ line 600 1140 60 1 true),
    one [on 0 600 .approximate, on 600 1200] ((line 0 540 60 1 true) ++ line 600 1140 60 1),
    one [on 0 600, on 600 1200 .approximate] steady]
  -- The states of the session: a late opening, an early end, pauses and interruptions that touch.
  let states : List Input := [
    { whole steady with opened := sec 60, states := [on 60 1200] },
    { whole steady with ended := sec 1100, states := [on 0 1100], endReason := some .membershipEnded },
    { whole steady with ended := sec 1100, states := [on 0 1100], endDetector := .device },
    { whole steady with opened := sec 60, states := [off 60 90 .notStarted, on 90 1200] },
    { whole steady with opened := sec 60, states := [off 60 90 .notStarted .server, on 90 1200] },
    one [off 0 1200 .permissionDenied] steady, one [off 0 30 .notStarted, on 30 1200] steady,
    one [on 0 300, off 300 360 .processStopped, off 360 400 .processStopped, on 400 1200] steady,
    one [on 0 300, off 300 360 .processStopped, off 360 400 .processStopped .server, on 400 1200] steady,
    one [on 0 300, off 300 360 .deviceRestarted, off 360 400 .processStopped, on 400 1200] steady,
    one [on 0 300, off 300 360 .tripPaused, on 360 1200] steady,
    { whole steady with running := [⟨0, sec 300⟩, ⟨sec 420, sec 1200⟩] },
    { whole steady with running := [⟨0, sec 300⟩, ⟨sec 300, sec 1200⟩] },
    { whole steady with running := [⟨0, sec 300⟩, ⟨sec 420, sec 1200⟩], states := [on 0 300, off 300 420 .tripPaused,
      on 420 1200] },
    { whole steady with running := [] }, { whole steady with opened := sec 1200, states := [] },
    { whole steady with opened := sec 1300, ended := sec 1400, states := [on 1300 1400] },
    { whole steady with running := [⟨sec 1300, sec 1500⟩] },
    { whole steady with running := [⟨0, 1200500⟩], ended := 1200500, states := [on 0 600, ⟨⟨sec 600, 1200500⟩,
      .recording .precise⟩] },
    { whole steady with running := [⟨0, sec 1200⟩], states := [on 0 400, ⟨⟨sec 400, 400001⟩, .stopped (some
      .notificationBlocked) .device⟩, ⟨⟨400001, sec 1200⟩, .recording .precise⟩] }]
  all := all ++ states
  -- What the code refuses to read.
  all := all ++ [{ whole steady with ended := sec 1100 }, { whole steady with opened := sec 1 },
    { whole steady with running := [⟨0, 0⟩] }, { whole steady with running := [⟨0, sec 300⟩, ⟨sec 299, sec 1200⟩] },
    one [on 0 600, on 601 1200] steady, one [on 0 600, on 599 1200] steady, one [on 0 1200, on 1200 1200] steady,
    { whole steady with endReason := none }, { whole steady with endReason := some .precisionReduced },
    one [on 0 600, ⟨⟨sec 600, sec 1200⟩, .stopped none .server⟩] steady,
    one [on 0 600, off 600 1200 .precisionReduced] steady, whole [at_ 0 0, at_ 0 1], whole [at_ 60 0, at_ 0 1],
    whole [at_ 0 0 (-1), at_ 60 1], { whole [] with opened := sec 1300, ended := sec 1200, states := [] }]
  return (all.map trackCase).toArray

def vectors : List Vectors :=
  [⟨"emp4/track-quality", ["B-BR-EMP-427"], classifyCases⟩,
   ⟨"emp4/track-process", ["B-BR-EMP-462", "B-BR-EMP-463", "B-BR-EMP-464"], trackCases⟩]

end Abastevo.Emp4Track

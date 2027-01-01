import Abastevo.Kernel.Contract

/-!
Offline games: the random sequence, the records and the place of the table
(`docs/android/games.md`, B-BR-GAME-02, 05 and 07).
-/

namespace Abastevo.Fis4GameCore

open Lean

/-! ### One result for one start (B-BR-GAME-02) -/

/-- xorshift32: 32-bit wrap and a logical right shift. -/
def step (x : BitVec 32) : BitVec 32 :=
  let a := x ^^^ (x <<< 13)
  let b := a ^^^ (a >>> 17)
  b ^^^ (b <<< 5)

/-- Seed 0 starts as 1. -/
def start (seed : BitVec 32) : BitVec 32 := if seed = 0#32 then 1#32 else seed

/-- `GameRandom.next`: the unsigned state modulo the bound, and the new state. -/
def draw (s : BitVec 32) (bound : Nat) : Nat × BitVec 32 := ((step s).toNat % bound, step s)

/-- From the last item down to the second: item `i` changes place with item `next(i + 1)`. -/
def shuffleFrom {α : Type} : Nat → BitVec 32 → Array α → Array α × BitVec 32
  | 0, s, items => (items, s)
  | i + 1, s, items => shuffleFrom i (draw s (i + 2)).2 (items.swapIfInBounds (i + 1) (draw s (i + 2)).1)

/-- `GameRandom.shuffled`. -/
def shuffled {α : Type} (s : BitVec 32) (items : List α) : List α × BitVec 32 :=
  let r := shuffleFrom (items.length - 1) s items.toArray
  (r.1.toList, r.2)

theorem left_part_keeps (x : BitVec 32) (n : Nat) (hn : 0 < n) (h : x ^^^ (x <<< n) = 0#32) : x = 0#32 := by
  have e : x = x <<< n := by
    have := congrArg (· ^^^ (x <<< n)) h
    simpa [BitVec.xor_assoc] using this
  have many (k : Nat) : x = x <<< (n * k) := by
    induction k with
    | zero => simp
    | succ k ih => rw [Nat.mul_succ, BitVec.shiftLeft_add, ← ih]; exact e
  rw [many 32]
  exact BitVec.shiftLeft_eq_zero (Nat.le_mul_of_pos_left 32 hn)

theorem right_part_keeps (x : BitVec 32) (n : Nat) (hn : 0 < n) (h : x ^^^ (x >>> n) = 0#32) : x = 0#32 := by
  have e : x = x >>> n := by
    have := congrArg (· ^^^ (x >>> n)) h
    simpa [BitVec.xor_assoc] using this
  have many (k : Nat) : x = x >>> (n * k) := by
    induction k with
    | zero => simp
    | succ k ih => rw [Nat.mul_succ, BitVec.shiftRight_add, ← ih]; exact e
  rw [many 32]
  exact BitVec.ushiftRight_eq_zero (Nat.le_mul_of_pos_left 32 hn)

/-- The sequence never falls into the state 0, where every number would be 0. -/
@[rule "B-BR-GAME-02"]
theorem sequence_never_stops (seed : BitVec 32) (n : Nat) : Nat.repeat step n (start seed) ≠ 0#32 := by
  induction n with
  | zero => simp only [Nat.repeat, start]; split <;> simp_all
  | succ n ih =>
    intro h
    simp only [Nat.repeat, step] at h
    exact ih (left_part_keeps _ 13 (by omega) (right_part_keeps _ 17 (by omega) (left_part_keeps _ 5 (by omega) h)))

/-- `next(n)` is one of the `n` places. -/
@[rule "B-BR-GAME-02"]
theorem draw_is_below_its_bound (s : BitVec 32) (bound : Nat) (h : 0 < bound) : (draw s bound).1 < bound :=
  Nat.mod_lt _ h

theorem shuffle_from_keeps {α : Type} (i : Nat) (s : BitVec 32) (items : Array α) :
    (shuffleFrom i s items).1.Perm items := by
  induction i generalizing s items with
  | zero => exact Array.Perm.refl _
  | succ i ih =>
    refine (ih _ _).trans ?_
    unfold Array.swapIfInBounds
    split
    · split
      · exact Array.swap_perm _ _
      · exact Array.Perm.refl _
    · exact Array.Perm.refl _

/-- A shuffle loses no item and repeats none. -/
@[rule "B-BR-GAME-02" "B-BR-GAME-20" "B-BR-GAME-50"]
theorem shuffle_keeps_every_item_once {α : Type} (s : BitVec 32) (items : List α) :
    (shuffled s items).1.Perm items := by
  have h := (shuffle_from_keeps (items.length - 1) s items.toArray).toList
  simpa [shuffled] using h

/-! ### Records (B-BR-GAME-05) -/

inductive Game | tiles | cargo | solitaire | checkers | dominoes
  deriving DecidableEq, Repr

namespace Game
def all : List Game := [.tiles, .cargo, .solitaire, .checkers, .dominoes]
def code : Game → String
  | tiles => "TILES" | cargo => "CARGO" | solitaire => "SOLITAIRE" | checkers => "CHECKERS" | dominoes => "DOMINOES"
end Game

def highest : Int := 9999999

/-- A stored number that no game can give means that there is no record. -/
def sanitize (value : Int) : Int := if 0 ≤ value ∧ value ≤ highest then value else 0

/-- `GameRecords.next`. The result is the score, the rows, the seconds, or 1 for a won game or match. -/
def record (game : Game) (previous result : Int) : Int :=
  let old := sanitize previous
  if result < 1 ∨ highest < result then old
  else match game with
    | .tiles | .cargo => max old result
    | .solitaire => if old = 0 then result else min old result
    | .checkers | .dominoes => min (old + 1) highest

theorem sanitize_same (old : Int) (o : 0 ≤ old ∧ old ≤ highest) : sanitize old = old := ite_eq_left o

theorem record_of_a_result (game : Game) (old result : Int) (o : 0 ≤ old ∧ old ≤ highest)
    (r : 1 ≤ result ∧ result ≤ highest) : record game old result = match game with
      | .tiles | .cargo => max old result
      | .solitaire => if old = 0 then result else min old result
      | .checkers | .dominoes => min (old + 1) highest := by
  have n : ¬(result < 1 ∨ highest < result) := by omega
  simp only [record, sanitize_same old o, ite_eq_right n]

/-- Best score and most rows: the record is the higher of the two and never falls. -/
@[rule "B-BR-GAME-05"]
theorem scores_and_rows_keep_the_highest (game : Game) (old result : Int) (g : game = .tiles ∨ game = .cargo)
    (o : 0 ≤ old ∧ old ≤ highest) (r : 1 ≤ result ∧ result ≤ highest) :
    old ≤ record game old result ∧ result ≤ record game old result ∧
      (record game old result = old ∨ record game old result = result) := by
  rw [record_of_a_result game old result o r]
  rcases g with rfl | rfl <;> simp only <;> omega

/-- Best time: with a record, the shorter of the two stays; it never becomes longer. -/
@[rule "B-BR-GAME-05"]
theorem time_keeps_the_shortest (old result : Int) (o : 1 ≤ old ∧ old ≤ highest) (r : 1 ≤ result ∧ result ≤ highest) :
    record .solitaire old result ≤ old ∧ record .solitaire old result ≤ result ∧
      (record .solitaire old result = old ∨ record .solitaire old result = result) := by
  have z : ¬old = 0 := by omega
  rw [record_of_a_result .solitaire old result (by omega) r]
  simp only [ite_eq_right z]; omega

/-- Each won game or match counts as one. -/
@[rule "B-BR-GAME-05"]
theorem a_win_counts_once (game : Game) (old : Int) (g : game = .checkers ∨ game = .dominoes)
    (o : 0 ≤ old ∧ old < highest) : record game old 1 = old + 1 := by
  rw [record_of_a_result game old 1 (by omega) (by decide)]
  rcases g with rfl | rfl <;> simp only <;> omega

/-- Zero means none yet: the first result of any game becomes its record. -/
@[rule "B-BR-GAME-05"]
theorem zero_means_no_record (game : Game) (result : Int) (r : 1 ≤ result ∧ result ≤ highest) :
    1 ≤ record game 0 result ∧
      (game ≠ .checkers → game ≠ .dominoes → record game 0 result = result) := by
  rw [record_of_a_result game 0 result (by decide) r]
  cases game <;> simp [highest] at * <;> omega

/-- Whatever arrives, also what a game gives after an undo, no record gets worse: scores, rows and wins never fall,
and a best time never becomes longer or disappears. -/
@[rule "B-BR-GAME-05"]
theorem nothing_makes_a_record_worse (game : Game) (old result : Int) (o : 0 ≤ old ∧ old ≤ highest) :
    (game ≠ .solitaire → old ≤ record game old result) ∧
      (game = .solitaire → old ≠ 0 → 1 ≤ record game old result ∧ record game old result ≤ old) := by
  simp only [record, sanitize_same old o]
  by_cases r : result < 1 ∨ highest < result
  · simp only [ite_eq_left r]; omega
  · simp only [ite_eq_right r]
    cases game <;> simp only [reduceCtorEq, ne_eq, not_true_eq_false, not_false_eq_true, false_implies, true_implies,
      and_true, true_and] <;> first | omega | (intro z; rw [ite_eq_right z]; omega)

/-! ### Table (B-BR-GAME-07). Scales are fractions `n / d` with `d > 0`. -/

structure Fit where
  n : Nat
  d : Nat
  title : Bool
  deriving Repr

/-- The width decides, up to 1.6 times. -/
def wide (width : Nat) : Nat × Nat := if width * 10 ≤ 16 * 412 then (width, 412) else (16, 10)

/-- The smaller of two fractions. -/
def least (a b : Nat × Nat) : Nat × Nat := if a.1 * b.2 ≤ b.1 * a.2 then a else b

/-- `GameTableFit.of`. `title` and `board` are heights in units; the board has the line of instruction. -/
def fit (width height title board : Nat) : Fit :=
  let w := wide width
  -- height / (title + board) ≥ 9/10 of the width scale
  if 9 * w.1 * (title + board) ≤ 10 * height * w.2 then
    let r := least w (height, title + board); ⟨r.1, r.2, true⟩
  else let r := least w (height, board); ⟨r.1, r.2, false⟩

theorem wide_bounds (width : Nat) :
    0 < (wide width).2 ∧ (wide width).1 * 412 ≤ width * (wide width).2 ∧ 10 * (wide width).1 ≤ 16 * (wide width).2 := by
  simp only [wide]; split <;> simp_all <;> omega

/-- The page of 412 units never passes the width of the room. -/
@[rule "B-BR-GAME-07"]
theorem table_fits_the_width (width height title board : Nat) (b : 0 < board) :
    (fit width height title board).n * 412 ≤ width * (fit width height title board).d := by
  have ⟨p, q, _⟩ := wide_bounds width
  have key (h t : Nat) (_ : 0 < t) : (least (wide width) (h, t)).1 * 412 ≤ width * (least (wide width) (h, t)).2 := by
    simp only [least]; split
    · exact q
    · rename_i c
      have c' : h * (wide width).2 ≤ (wide width).1 * t := by omega
      refine Nat.le_of_mul_le_mul_right ?_ p
      calc h * 412 * (wide width).2 = h * (wide width).2 * 412 := by ac_rfl
        _ ≤ (wide width).1 * t * 412 := Nat.mul_le_mul_right _ c'
        _ = (wide width).1 * 412 * t := by ac_rfl
        _ ≤ width * (wide width).2 * t := Nat.mul_le_mul_right _ q
        _ = width * t * (wide width).2 := by ac_rfl
  simp only [fit]; split
  · exact key height (title + board) (by omega)
  · exact key height board b

/-- The table is never larger than 1.6 times. -/
@[rule "B-BR-GAME-07"]
theorem table_is_at_most_one_and_six_tenths (width height title board : Nat) (b : 0 < board) :
    10 * (fit width height title board).n ≤ 16 * (fit width height title board).d := by
  have ⟨p, _, q⟩ := wide_bounds width
  have key (h t : Nat) (_ : 0 < t) : 10 * (least (wide width) (h, t)).1 ≤ 16 * (least (wide width) (h, t)).2 := by
    simp only [least]; split
    · exact q
    · rename_i c
      have c' : h * (wide width).2 ≤ (wide width).1 * t := by omega
      refine Nat.le_of_mul_le_mul_right ?_ p
      calc 10 * h * (wide width).2 = 10 * (h * (wide width).2) := by ac_rfl
        _ ≤ 10 * ((wide width).1 * t) := Nat.mul_le_mul_left _ c'
        _ = 10 * (wide width).1 * t := by ac_rfl
        _ ≤ 16 * (wide width).2 * t := Nat.mul_le_mul_right _ q
        _ = 16 * t * (wide width).2 := by ac_rfl
  simp only [fit]; split
  · exact key height (title + board) (by omega)
  · exact key height board b

theorem least_right (a : Nat × Nat) (h t : Nat) (_ : 0 < a.2) : (least a (h, t)).1 * t ≤ h * (least a (h, t)).2 := by
  simp only [least]; split
  · assumption
  · exact Nat.le_refl _

/-- Everything that is drawn fits in the height: with the title when it shows, else the board alone. -/
@[rule "B-BR-GAME-07"]
theorem table_fits_the_height (width height title board : Nat) :
    (fit width height title board).n * (board + if (fit width height title board).title then title else 0) ≤
      height * (fit width height title board).d := by
  have ⟨p, _, _⟩ := wide_bounds width
  simp only [fit]; split
  · simpa [Nat.add_comm] using least_right (wide width) height (title + board) p
  · simpa using least_right (wide width) height board p

/-- The title costs the table at most a tenth: while it shows, the scale is 90 percent of the width scale or more. -/
@[rule "B-BR-GAME-07"]
theorem the_title_costs_at_most_a_tenth (width height title board : Nat)
    (h : (fit width height title board).title = true) :
    9 * (wide width).1 * (fit width height title board).d ≤ 10 * (fit width height title board).n * (wide width).2 := by
  simp only [fit] at h ⊢; split at h
  · rename_i c
    simp only [c, ↓reduceIte, least]; split
    · exact Nat.mul_le_mul_right _ (Nat.mul_le_mul_right _ (by omega))
    · exact c
  · contradiction

/-- The title does not leave too early: when it is gone, every scale that shows it with the board in this height is
below 90 percent of the width scale. -/
@[rule "B-BR-GAME-07"]
theorem the_title_leaves_only_below_ninety_percent (width height title board n d : Nat) (p : 0 < d)
    (gone : (fit width height title board).title = false) (holds : n * (title + board) ≤ height * d) :
    10 * n * (wide width).2 < 9 * (wide width).1 * d := by
  have c : 10 * height * (wide width).2 < 9 * (wide width).1 * (title + board) := by
    simp only [fit] at gone; split at gone
    · contradiction
    · omega
  refine Nat.lt_of_mul_lt_mul_right (a := title + board) ?_
  calc 10 * n * (wide width).2 * (title + board) = n * (title + board) * (10 * (wide width).2) := by ac_rfl
    _ ≤ height * d * (10 * (wide width).2) := Nat.mul_le_mul_right _ holds
    _ = 10 * height * (wide width).2 * d := by ac_rfl
    _ < 9 * (wide width).1 * (title + board) * d := Nat.mul_lt_mul_of_pos_right c p
    _ = 9 * (wide width).1 * d * (title + board) := by ac_rfl

/-! ### Cases -/

def seeds : List Nat := [0, 1, 2, 7, 42, 2147483647, 2147483648, 4294967295, 20261231, 3141592653]

def drawsOf : List Nat → BitVec 32 → List Nat
  | [], _ => []
  | b :: rest, s => (draw s b).1 :: drawsOf rest (draw s b).2

def randomCases : Array Json := Id.run do
  let mut out := #[]
  for seed in seeds do
    for (bounds, items) in ([([1, 2, 3, 9, 10, 16, 28, 52, 1000003], 2), ([7, 7, 7, 7], 9), ([2147483647, 10], 28),
        ([1], 52), ([16, 10, 15, 10], 1)] : List (List Nat × Nat)) do
      let s := start (BitVec.ofNat 32 seed)
      let last := bounds.foldl (fun s b => (draw s b).2) s
      out := out.push (vector
        (Json.mkObj [("seed", seed), ("bounds", toJson bounds), ("items", items)])
        (Json.mkObj [("drawn", toJson (drawsOf bounds s)), ("order", toJson (shuffled last (List.range items)).1),
          ("state", (shuffled last (List.range items)).2.toNat)]))
  return out

def recordCases : Array Json := Id.run do
  let mut out := #[]
  for g in Game.all do
    for old in [-1, 0, 1, 2, 100, 9999998, 9999999, 10000000] do
      for r in [-5, 0, 1, 2, 99, 100, 101, 9999999, 10000000] do
        out := out.push (vector (Json.mkObj [("game", g.code), ("previous", toJson (old : Int)),
            ("result", toJson (r : Int))])
          (toJson (record g old r)))
  return out

/-- Thousandths, rounded; `none` near a tie, where the code works with rounded numbers. -/
def thousandths (f : Fit) : Option Nat :=
  let r := (2000 * f.n + f.d) % (2 * f.d)
  if r * 50 < 2 * f.d ∨ (2 * f.d - r) * 50 < 2 * f.d then none else some ((2000 * f.n + f.d) / (2 * f.d))

def fitCases : Array Json := Id.run do
  let mut out := #[]
  for width in [280, 320, 360, 411, 412, 413, 600, 659, 660, 900] do
    for height in [300, 540, 600, 640, 700, 741, 800, 899, 900, 1000, 1500] do
      for (title, board) in [(60, 580), (100, 900), (48, 700)] do
        let f := fit width height title board
        let w := wide width
        let tie := 9 * w.1 * (title + board) = 10 * height * w.2
        -- 412 is the exact scale 1, so this tie is exact in the code too
        if tie && width != 412 then continue
        if let some t := thousandths f then
          out := out.push (vector
            (Json.mkObj [("width", width), ("height", height), ("title", title), ("board", board)])
            (Json.mkObj [("scale", t), ("title", f.title)]))
  return out

def vectors : List Vectors := [
  ⟨"fis4/game-random", ["B-BR-GAME-02"], randomCases⟩,
  ⟨"fis4/game-record", ["B-BR-GAME-05"], recordCases⟩,
  ⟨"fis4/game-table", ["B-BR-GAME-07"], fitCases⟩]

end Abastevo.Fis4GameCore

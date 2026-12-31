import Abastevo.Rules.Fis4GameCore

/-! 2048 (`docs/android/games.md`, B-BR-GAME-10 and 11). A plate is its number; 0 is an empty place. -/

namespace Abastevo.Fis4GameTiles

open Lean Fis4GameCore

/-- Four places, counted from the side that the plates go to. -/
structure Line where
  (a b c d : Nat)
  deriving DecidableEq, Repr

namespace Line
def list (l : Line) : List Nat := [l.a, l.b, l.c, l.d]
def of (v : List Nat) : Line := ⟨v.getD 0 0, v.getD 1 0, v.getD 2 0, v.getD 3 0⟩
def sum (l : Line) : Nat := l.a + l.b + l.c + l.d
def flip (l : Line) : Line := ⟨l.d, l.c, l.b, l.a⟩
end Line

/-- Two equal plates that meet become their sum, once, from the side of the move. -/
def join : List Nat → List Nat
  | x :: y :: rest => if x = y then (x + y) :: join rest else x :: join (y :: rest)
  | rest => rest
termination_by v => v.length

/-- The sums that a move makes. -/
def gain : List Nat → Nat
  | x :: y :: rest => if x = y then x + y + gain rest else gain (y :: rest)
  | _ => 0
termination_by v => v.length

/-- Every plate goes as far as it can. -/
def push (l : Line) : Line := Line.of (join (l.list.filter (· ≠ 0)))
def points (l : Line) : Nat := gain (l.list.filter (· ≠ 0))

/-- The code's question for one line: a plate has an empty or an equal place ahead. -/
def canPush (l : Line) : Bool :=
  (l.b ≠ 0 && (l.a = 0 || l.a = l.b)) || (l.c ≠ 0 && (l.b = 0 || l.b = l.c)) || (l.d ≠ 0 && (l.c = 0 || l.c = l.d))

theorem join_keeps_sum (v : List Nat) : (join v).sum = v.sum := by
  fun_induction join v with
  | case1 x rest ih => simp only [List.sum_cons, ih]; omega
  | case2 x y rest h ih => simp only [List.sum_cons, ih]
  | case3 => rfl

/-- A plate that was joined never joins again in that move: what comes out was there, or is twice what was there. -/
@[rule "B-BR-GAME-10"]
theorem plates_join_once (v : List Nat) (x : Nat) (h : x ∈ join v) : x ∈ v ∨ ∃ y ∈ v, x = 2 * y := by
  fun_induction join v with
  | case1 a rest ih =>
    rcases List.mem_cons.mp h with rfl | h
    · exact .inr ⟨a, by simp, by omega⟩
    · rcases ih h with m | ⟨y, m, q⟩
      · exact .inl (by simp [m])
      · exact .inr ⟨y, by simp [m], q⟩
  | case2 a b rest e ih =>
    rcases List.mem_cons.mp h with rfl | h
    · exact .inl (by simp)
    · rcases ih h with m | ⟨y, m, q⟩
      · exact .inl (List.mem_cons_of_mem _ m)
      · exact .inr ⟨y, List.mem_cons_of_mem _ m, q⟩
  | case3 => exact .inl h

/-- Four equal plates give two sums, and three give the sum at the side of the move. -/
@[rule "B-BR-GAME-10"]
theorem joins_start_at_the_side_of_the_move (x : Nat) (h : x ≠ 0) :
    push ⟨x, x, x, x⟩ = ⟨2 * x, 2 * x, 0, 0⟩ ∧ push ⟨x, x, x, 0⟩ = ⟨2 * x, x, 0, 0⟩ ∧
      push ⟨0, x, x, x⟩ = ⟨2 * x, x, 0, 0⟩ ∧ push ⟨x, 0, 0, x⟩ = ⟨2 * x, 0, 0, 0⟩ := by
  refine ⟨?_, ?_, ?_, ?_⟩ <;> simp [push, Line.list, Line.of, h, join] <;> omega

theorem join_short (v : List Nat) : (join v).length ≤ v.length := by
  fun_induction join v with
  | case1 x rest ih => simp only [List.length_cons]; omega
  | case2 x y rest h ih => simp only [List.length_cons] at *; omega
  | case3 => exact Nat.le_refl _

theorem of_sum (v : List Nat) (h : v.length ≤ 4) : (Line.of v).sum = v.sum := by
  match v, h with
  | [], _ | [_], _ | [_, _], _ | [_, _, _], _ | [_, _, _, _], _ => simp [Line.of, Line.sum]; try omega

theorem push_keeps_sum (l : Line) : (push l).sum = l.sum := by
  have short : (l.list.filter (· ≠ 0)).length ≤ 4 := List.length_filter_le _ _
  rw [push, of_sum _ (Nat.le_trans (join_short _) short), join_keeps_sum]
  obtain ⟨a, b, c, d⟩ := l
  simp only [Line.list, Line.sum, List.filter]
  by_cases ha : a = 0 <;> by_cases hb : b = 0 <;> by_cases hc : c = 0 <;> by_cases hd : d = 0 <;> simp [*] <;> omega

/-- The question of the code is the question of the rule: does the move change the line? -/
theorem can_push_is_change (l : Line) : canPush l = true ↔ push l ≠ l := by
  obtain ⟨a, b, c, d⟩ := l
  by_cases ha : a = 0 <;> by_cases hb : b = 0 <;> by_cases hc : c = 0 <;> by_cases hd : d = 0 <;>
    by_cases ab : a = b <;> by_cases ac : a = c <;> by_cases ad : a = d <;> by_cases bc : b = c <;>
    by_cases bd : b = d <;> by_cases cd : c = d <;>
    first
    | (exfalso; omega)
    | (subst_vars; simp_all [canPush, push, Line.list, Line.of, join] <;> omega)
    | (subst_vars; simp_all [canPush, push, Line.list, Line.of, join])

/-! ### The board -/

structure Board where
  (r0 r1 r2 r3 : Line)
  deriving DecidableEq, Repr

inductive Dir | left | right | up | down
  deriving DecidableEq, Repr

namespace Dir
def all : List Dir := [.left, .right, .up, .down]
def code : Dir → String | left => "LEFT" | right => "RIGHT" | up => "UP" | down => "DOWN"
end Dir

namespace Board
/-- Reading order. -/
def list (b : Board) : List Nat := b.r0.list ++ b.r1.list ++ b.r2.list ++ b.r3.list
def of (v : List Nat) : Board := ⟨Line.of v, Line.of (v.drop 4), Line.of (v.drop 8), Line.of (v.drop 12)⟩
def total (b : Board) : Nat := b.r0.sum + b.r1.sum + b.r2.sum + b.r3.sum
def turn (b : Board) : Board :=
  ⟨⟨b.r0.a, b.r1.a, b.r2.a, b.r3.a⟩, ⟨b.r0.b, b.r1.b, b.r2.b, b.r3.b⟩,
   ⟨b.r0.c, b.r1.c, b.r2.c, b.r3.c⟩, ⟨b.r0.d, b.r1.d, b.r2.d, b.r3.d⟩⟩
def map (f : Line → Line) (b : Board) : Board := ⟨f b.r0, f b.r1, f b.r2, f b.r3⟩
/-- The four lines as the move sees them. The same step brings them back. -/
def view (b : Board) : Dir → Board
  | .left => b
  | .right => b.map Line.flip
  | .up => b.turn
  | .down => b.turn.map Line.flip
def back (b : Board) : Dir → Board
  | .left => b
  | .right => b.map Line.flip
  | .up => b.turn
  | .down => (b.map Line.flip).turn
end Board

def slide (b : Board) (m : Dir) : Board := ((b.view m).map push).back m
def gained (b : Board) (m : Dir) : Nat :=
  points (b.view m).r0 + points (b.view m).r1 + points (b.view m).r2 + points (b.view m).r3
def anyPush (v : Board) : Bool := canPush v.r0 || canPush v.r1 || canPush v.r2 || canPush v.r3
def canMove (b : Board) (m : Dir) : Bool := anyPush (b.view m)

theorem any_push_is_change (v : Board) : anyPush v = true ↔ v.map push ≠ v := by
  obtain ⟨r0, r1, r2, r3⟩ := v
  simp only [anyPush, Bool.or_eq_true, can_push_is_change, Board.map, Ne, Board.mk.injEq]
  constructor
  · rintro (((h | h) | h) | h) ⟨h0, h1, h2, h3⟩ <;> contradiction
  · intro h
    by_cases h0 : push r0 = r0 <;> by_cases h1 : push r1 = r1 <;> by_cases h2 : push r2 = r2 <;> simp_all

theorem back_view (b : Board) (m : Dir) : (b.view m).back m = b := by
  cases m <;> rfl
theorem view_back (b : Board) (m : Dir) : (b.back m).view m = b := by
  cases m <;> rfl
theorem view_total (b : Board) (m : Dir) : (b.view m).total = b.total := by
  cases m <;> simp only [Board.view, Board.total, Board.map, Board.turn, Line.flip, Line.sum] <;> omega
theorem back_total (b : Board) (m : Dir) : (b.back m).total = b.total := by
  have := view_total (b.back m) m; rw [view_back] at this; exact this.symm

/-- Plates move and join; no plate is lost and none appears. -/
@[rule "B-BR-GAME-10"]
theorem a_move_keeps_the_sum_of_the_plates (b : Board) (m : Dir) : (slide b m).total = b.total := by
  rw [slide, back_total, ← view_total b m]
  simp only [Board.total, Board.map, push_keeps_sum]

/-- The code asks for an empty or equal place ahead; that is true exactly when the move changes the board. -/
@[rule "B-BR-GAME-10" "B-BR-GAME-11"]
theorem a_move_is_one_that_changes_something (b : Board) (m : Dir) : canMove b m = true ↔ slide b m ≠ b := by
  have same : slide b m = b ↔ (b.view m).map push = b.view m := by
    constructor
    · intro h; have := congrArg (Board.view · m) h; simpa [slide, view_back] using this
    · intro h; rw [slide, h, back_view]
  rw [Ne, same]; exact any_push_is_change _

/-! ### One plate enters -/

/-- The plate goes to the empty place number `k`, in reading order. -/
def enter (value : Nat) : Nat → List Nat → List Nat
  | _, [] => []
  | 0, 0 :: rest => value :: rest
  | k + 1, 0 :: rest => 0 :: enter value k rest
  | k, (x + 1) :: rest => (x + 1) :: enter value k rest

def empties (v : List Nat) : Nat := v.countP (· = 0)

theorem enter_length (value k : Nat) (v : List Nat) : (enter value k v).length = v.length := by
  fun_induction enter value k v <;> simp_all

/-- One plate enters, in a place that was empty; all others stay where they were. -/
@[rule "B-BR-GAME-10"]
theorem one_plate_enters_an_empty_place (value k : Nat) (v : List Nat) (h : k < empties v) :
    ∃ i, v[i]? = some 0 ∧ empties (v.take i) = k ∧ enter value k v = v.set i value := by
  fun_induction enter value k v with
  | case1 => simp [empties] at h
  | case2 rest => exact ⟨0, by simp [empties]⟩
  | case3 k rest ih =>
    obtain ⟨i, a, b, c⟩ := ih (by simp [empties] at h ⊢; exact h)
    exact ⟨i + 1, by simpa using a, by simp [empties] at b ⊢; exact b, by simp [c]⟩
  | case4 k x rest ih =>
    obtain ⟨i, a, b, c⟩ := ih (by simpa [empties] using h)
    exact ⟨i + 1, by simpa using a, by simpa [empties] using b, by simp [c]⟩

/-- `TilesRules.deal`: first the place, then 4 when `next(10)` is 0 and 2 otherwise. -/
def deal (v : List Nat) (s : BitVec 32) : List Nat × BitVec 32 :=
  let place := draw s (empties v)
  let value := draw place.2 10
  (enter (if value.1 = 0 then 4 else 2) place.1 v, value.2)

/-! ### A game -/

structure State where
  board : Board
  score : Nat
  random : BitVec 32
  deriving Repr

def begin_ (seed : BitVec 32) : State :=
  let one := deal (List.replicate 16 0) (start seed)
  let two := deal one.1 one.2
  ⟨Board.of two.1, 0, two.2⟩

def play (g : State) (m : Dir) : Option State :=
  if slide g.board m = g.board then none
  else
    let next := deal (slide g.board m).list g.random
    some ⟨Board.of next.1, g.score + gained g.board m, next.2⟩

def isOver (b : Board) : Bool := Dir.all.all fun m => !canMove b m

/-- Exactly the moves that change nothing are refused; an accepted one adds only what its own plates gave. -/
@[rule "B-BR-GAME-10" "B-BR-GAME-02"]
theorem a_move_that_changes_nothing_is_no_move (g : State) (m : Dir) :
    (play g m = none ↔ canMove g.board m = false) ∧
      ∀ n, play g m = some n → n.score = g.score + gained g.board m := by
  have c := a_move_is_one_that_changes_something g.board m
  by_cases e : slide g.board m = g.board
  · have no : canMove g.board m = false := by simpa [e] using c
    simp [play, e, no]
  · have yes : canMove g.board m = true := c.mpr e
    refine ⟨by simp [play, e, yes], fun n h => ?_⟩
    simp only [play, e, ↓reduceIte, Option.some.injEq] at h; subst h; rfl

/-- The game ends exactly when no move changes anything. -/
@[rule "B-BR-GAME-11"]
theorem the_game_ends_when_nothing_can_change (g : State) :
    isOver g.board = true ↔ ∀ m, play g m = none := by
  simp only [isOver, Dir.all, List.all_eq_true, play]
  constructor
  · intro h m
    have := h m (by cases m <;> simp)
    have : ¬canMove g.board m = true := by simpa using this
    rw [a_move_is_one_that_changes_something] at this
    simp at this; simp [this]
  · intro h m _
    have := h m
    have e : slide g.board m = g.board := by
      by_cases e : slide g.board m = g.board
      · exact e
      · simp [e] at this
    have n : ¬canMove g.board m = true := by rw [a_move_is_one_that_changes_something]; simp [e]
    simpa using n

/-- Reaching 2048, or any number, does not end the game: with one empty place there is always a move. -/
@[rule "B-BR-GAME-11"]
theorem an_empty_place_keeps_the_game_going (b : Board) (p : b.total ≠ 0) (e : 0 ∈ b.list) : isOver b = false := by
  -- otherwise the lines have no plate behind an empty place in any direction
  have key (l : Line) (h : canPush l = false) (f : canPush l.flip = false) : l.sum = 0 ∨ 0 ∉ l.list := by
    obtain ⟨a, b, c, d⟩ := l
    simp [canPush, Line.flip] at h f
    by_cases ha : a = 0 <;> by_cases hb : b = 0 <;> by_cases hc : c = 0 <;> by_cases hd : d = 0 <;>
      simp_all [Line.sum, Line.list] <;> omega
  by_cases o : isOver b = true
  · exfalso
    simp only [isOver, Dir.all, List.all_cons, List.all_nil, Bool.and_true, Bool.and_eq_true, Bool.not_eq_true',
      canMove, anyPush, Bool.or_eq_false_iff, Board.view, Board.map] at o
    obtain ⟨⟨⟨⟨l0, l1⟩, l2⟩, l3⟩, ⟨⟨⟨f0, f1⟩, f2⟩, f3⟩, ⟨⟨⟨u0, u1⟩, u2⟩, u3⟩, ⟨⟨⟨d0, d1⟩, d2⟩, d3⟩⟩ := o
    have r0 := key _ l0 f0; have r1 := key _ l1 f1; have r2 := key _ l2 f2; have r3 := key _ l3 f3
    have c0 := key _ u0 d0; have c1 := key _ u1 d1; have c2 := key _ u2 d2; have c3 := key _ u3 d3
    clear key l0 l1 l2 l3 f0 f1 f2 f3 u0 u1 u2 u3 d0 d1 d2 d3
    simp only [Board.turn, Board.list, Board.total, Line.sum, Line.list, List.mem_cons, List.mem_append,
        List.not_mem_nil,
      or_false, not_or] at p e r0 r1 r2 r3 c0 c1 c2 c3
    omega
  · simpa using o

/-! ### Cases -/

/-- Every line of empty places, 2 and 4, four at a time, and boards with large plates. -/
def slideBoards : List (List Nat) :=
  let digit (n k : Nat) : Nat := [0, 2, 4].getD (n / 3 ^ k % 3) 0
  let line (n : Nat) : List Nat := [digit n 0, digit n 1, digit n 2, digit n 3]
  (List.range 41).map (fun n => line n ++ line (n + 13) ++ line (n + 27) ++ line (n + 40)) ++
  [[2, 4, 2, 4, 4, 2, 4, 2, 2, 4, 2, 4, 4, 2, 4, 2], [2048, 4, 2, 4, 4, 2, 4, 2, 2, 4, 2, 4, 4, 2, 4, 2],
   [1024, 1024, 2, 4, 8, 16, 32, 64, 2, 4, 2, 4, 4, 2, 4, 2],
       [2048, 2048, 1024, 1024, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0],
   [2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2, 2], [8, 4, 4, 0, 4, 4, 8, 0, 2, 2, 4, 8, 16, 8, 8, 0],
   [2, 4, 2, 4, 4, 2, 4, 2, 2, 4, 2, 4, 4, 2, 4, 4], [2, 4, 2, 4, 4, 2, 4, 2, 2, 4, 2, 4, 2, 8, 16, 32]]

def slideCases : Array Json := Id.run do
  let mut out := #[]
  for v in slideBoards do
    for m in Dir.all do
      let b := Board.of v
      out := out.push (vector (Json.mkObj [("board", toJson v), ("move", m.code)])
        (Json.mkObj [("board", toJson (slide b m).list), ("points", if canMove b m then gained b m else 0),
          ("changes", canMove b m)]))
  return out

/-- Moves that also ask for what the rules forbid. A forbidden one is counted and changes nothing. -/
def run (seed : Nat) (asked : List Dir) : State × Nat :=
  asked.foldl (fun (g, no) m => match play g m with | some n => (n, no) | none => (g, no + 1))
    (begin_ (BitVec.ofNat 32 seed), 0)

def answer (r : State × Nat) : Json := Json.mkObj [("board", toJson r.1.board.list), ("score", r.1.score),
  ("over", isOver r.1.board), ("refused", r.2), ("movable", toJson ((Dir.all.filter (canMove r.1.board)).map Dir.code))]

def cycle (pattern : List Dir) (n : Nat) : List Dir :=
    (List.range n).map fun i => pattern.getD (i % pattern.length) .left

def gameCases : Array Json := Id.run do
  let mut out := #[]
  for seed in seeds do
    for (pattern, n) in ([([], 0), ([.left], 5), ([.left, .down], 40), ([.up, .right, .down, .left], 90),
        ([.left, .down, .left, .right, .down, .up], 1500)] : List (List Dir × Nat)) do
      let asked := cycle pattern n
      out := out.push (vector
        (Json.mkObj [("seed", seed), ("moves", toJson (pattern.map Dir.code)), ("count", n)])
        (answer (run seed asked)))
  return out

def vectors : List Vectors := [
  ⟨"fis4/tiles-slide", ["B-BR-GAME-10", "B-BR-GAME-11"], slideCases⟩,
  ⟨"fis4/tiles-game", ["B-BR-GAME-02", "B-BR-GAME-10", "B-BR-GAME-11"], gameCases⟩]

end Abastevo.Fis4GameTiles

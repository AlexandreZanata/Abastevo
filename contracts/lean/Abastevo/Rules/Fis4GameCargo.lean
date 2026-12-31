import Abastevo.Rules.Fis4GameCore

/-! Carga Certa (`docs/android/games.md`, B-BR-GAME-20 to 22). A piece is its number, 0 to 8. -/

namespace Abastevo.Fis4GameCargo

open Lean Fis4GameCore

def columns : Nat := 9
def rowsOfField : Nat := 14

/-! ### The nine pieces -/

def letters : List String := ["i", "l", "I", "O", "L", "J", "T", "S", "Z"]
def drawings : List (List String) :=
  [["###"], ["#.", "##"], ["####"], ["##", "##"], ["..#", "###"], ["#..", "###"], [".#.", "###"], [".##", "##."],
   ["##.", ".##"]]

def cellsOf (drawing : List String) : List (Nat × Nat) :=
  (drawing.zipIdx.map fun (line, r) =>
    line.toList.zipIdx.filterMap fun (sign, c) => if sign = '#' then some (r, c) else none).flatten

/-- A quarter turn clockwise, from row 0 and column 0. -/
def quarter (cells : List (Nat × Nat)) : List (Nat × Nat) :=
  let last := (cells.map (·.1)).foldl max 0
  cells.map fun (r, c) => (c, last - r)

def table : List (List (List (Nat × Nat))) :=
  drawings.map fun d => let a := cellsOf d; [a, quarter a, quarter (quarter a), quarter (quarter (quarter a))]

def shape (piece turn : Nat) : List (Nat × Nat) := (table.getD piece []).getD turn []

/-- Nine pieces of three or four crates, whatever their turn, and no crate twice. -/
@[rule "B-BR-GAME-20"]
theorem nine_pieces_of_three_or_four_crates :
    table.length = 9 ∧ ∀ p < 9, ∀ t < 4, ((shape p t).length = 3 ∨ (shape p t).length = 4) ∧ (shape p t).Nodup := by
  decide +kernel

def sameCells (a b : List (Nat × Nat)) : Bool := a.all b.contains && b.all a.contains

/-- A piece is no other piece turned: the nine drawings are nine pieces. -/
@[rule "B-BR-GAME-20"]
theorem the_pieces_are_different :
    ∀ p < 9, ∀ q < 9, ∀ t < 4, sameCells (shape p t) (shape q 0) = true → p = q := by decide +kernel

theorem shape_has_a_crate (p t : Nat) (hp : p < 9) (ht : t < 4) : shape p t ≠ [] := by
  have := (nine_pieces_of_three_or_four_crates.2 p hp t ht).1
  intro e; simp [e] at this

def width (piece turn : Nat) : Nat := ((shape piece turn).map (·.2)).foldl max 0 + 1
/-- In the middle; with an odd number of free columns the smaller half is on the left. -/
def entryColumn (piece : Nat) : Int := Int.ofNat ((columns - width piece 0) / 2)

/-! ### Pace (B-BR-GAME-21) -/

inductive Pace | calm | normal | fast
  deriving DecidableEq, Repr

namespace Pace
def all : List Pace := [.calm, .normal, .fast]
def code : Pace → String | calm => "CALM" | normal => "NORMAL" | fast => "FAST"
/-- Ticks for one row at the start, and the least of them. -/
def limits : Pace → Nat × Nat | calm => (60, 60) | normal => (42, 24) | fast => (27, 12)
end Pace

/-- `CargoPace.interval`. -/
def interval (pace : Pace) (closed : Nat) : Nat := max (pace.limits.1 - closed / 5) pace.limits.2

@[rule "B-BR-GAME-21"]
theorem calm_never_speeds_up (closed : Nat) : interval .calm closed = 60 := by
  simp only [interval, Pace.limits]; omega

/-- Normal starts at 42 and fast at 27; each group of five closed rows takes one tick, down to 24 and 12. -/
@[rule "B-BR-GAME-21"]
theorem others_lose_one_tick_for_five_rows (closed : Nat) :
    interval .normal 0 = 42 ∧ interval .fast 0 = 27 ∧
    (closed < 90 → interval .normal (closed + 5) + 1 = interval .normal closed) ∧
    (90 ≤ closed → interval .normal closed = 24) ∧
    (closed < 75 → interval .fast (closed + 5) + 1 = interval .fast closed) ∧
    (75 ≤ closed → interval .fast closed = 12) := by
  simp only [interval, Pace.limits]; omega

theorem interval_positive (pace : Pace) (closed : Nat) : 0 < interval pace closed := by
  cases pace <;> simp only [interval, Pace.limits] <;> omega

/-! ### The field -/

abbrev Row := List (Option Nat)
abbrev Field := List Row

def emptyRow : Row := List.replicate columns none
def crate (f : Field) (r c : Nat) : Option Nat := ((f[r]?).bind fun row => row[c]?).join
def put (piece : Nat) (f : Field) (cell : Nat × Nat) : Field :=
  f.modify cell.1 fun row => row.set cell.2 (some piece)
def isFull (row : Row) : Bool := row.all Option.isSome
/-- Full rows leave together and what is above comes down as whole rows. -/
def clear (f : Field) : Field := List.replicate (f.countP isFull) emptyRow ++ f.filter fun row => !isFull row
def crates (f : Field) : Nat := (f.map fun row => row.countP Option.isSome).sum
def Sized (f : Field) : Prop := f.length = rowsOfField ∧ ∀ row ∈ f, row.length = columns

theorem put_sized (piece : Nat) (f : Field) (cell : Nat × Nat) (h : Sized f) : Sized (put piece f cell) := by
  refine ⟨by simp [put, h.1], ?_⟩
  intro row m
  obtain ⟨i, hi, rfl⟩ := List.getElem_of_mem m
  simp only [put, List.getElem_modify]
  have hi' : i < f.length := by simpa [put] using hi
  have base := h.2 _ (List.getElem_mem hi')
  split <;> simp [base]

theorem fold_sized (piece : Nat) (cells : List (Nat × Nat)) (f : Field) (h : Sized f) :
    Sized (cells.foldl (put piece) f) := by
  induction cells generalizing f with
  | nil => exact h
  | cons c rest ih => exact ih _ (put_sized piece f c h)

theorem crate_put (piece : Nat) (f : Field) (cell : Nat × Nat) (h : Sized f) (a : cell.1 < rowsOfField)
    (b : cell.2 < columns) (r c : Nat) :
    crate (put piece f cell) r c = if (r, c) = cell then some piece else crate f r c := by
  obtain ⟨x, y⟩ := cell
  have hx : x < f.length := by rw [h.1]; exact a
  have hy : y < f[x].length := by rw [h.2 _ (List.getElem_mem hx)]; exact b
  simp only [crate, put, List.getElem?_modify, Prod.mk.injEq]
  by_cases e : x = r
  · subst e
    by_cases e2 : y = c
    · subst e2; simp [List.getElem?_eq_getElem hx, List.getElem?_set_self hy]
    · simp [List.getElem?_eq_getElem hx, List.getElem?_set_ne e2, Ne.symm e2]
  · simp [e, Ne.symm e]

/-- The crates of the piece stay where it stopped, and no other place of the field changes. -/
@[rule "B-BR-GAME-21"]
theorem a_piece_stays_where_it_stopped (piece : Nat) (cells : List (Nat × Nat)) (f : Field) (h : Sized f)
    (inside : ∀ q ∈ cells, q.1 < rowsOfField ∧ q.2 < columns) (r c : Nat) :
    crate (cells.foldl (put piece) f) r c = if (r, c) ∈ cells then some piece else crate f r c := by
  induction cells generalizing f with
  | nil => simp
  | cons q rest ih =>
    have hq := inside q (by simp)
    rw [List.foldl_cons, ih _ (put_sized piece f q h) fun q' m => inside q' (List.mem_cons_of_mem _ m),
      crate_put piece f q h hq.1 hq.2]
    by_cases m : (r, c) ∈ rest <;> by_cases e : (r, c) = q <;> simp [m, e]

/-- After full rows leave, none is left, the field keeps its size and the other rows keep their order. -/
@[rule "B-BR-GAME-21"]
theorem full_rows_leave_together (f : Field) (h : Sized f) :
    (clear f).countP isFull = 0 ∧ Sized (clear f) ∧
        (clear f).drop (f.countP isFull) = f.filter fun row => !isFull row := by
  have split := List.length_eq_countP_add_countP isFull (l := f)
  have size : (f.filter fun row => !isFull row).length = f.countP fun row => !isFull row :=
    List.countP_eq_length_filter.symm
  refine ⟨?_, ⟨?_, ?_⟩, ?_⟩
  · rw [clear, List.countP_append, List.countP_replicate, List.countP_filter]
    simp [emptyRow, isFull, columns]
  · rw [clear, List.length_append, List.length_replicate, size, ← h.1]
    simp only [Bool.not_eq_true] at split ⊢; rw [split]
    congr 1
  · intro row m
    rcases List.mem_append.mp m with m | m
    · rw [(List.mem_replicate.mp m).2]; simp [emptyRow]
    · exact h.2 row (List.mem_filter.mp m).1
  · rw [clear]; exact List.drop_left' (List.length_replicate ..)

/-- Each full row takes nine crates away and no other crate is lost. -/
@[rule "B-BR-GAME-21"]
theorem only_full_rows_lose_crates (f : Field) (h : ∀ row ∈ f, row.length = columns) :
    crates (clear f) + columns * f.countP isFull = crates f := by
  have empties (n : Nat) : ((List.replicate n emptyRow).map fun row => row.countP Option.isSome).sum = 0 := by
    induction n with
    | zero => rfl
    | succ n ih => rw [List.replicate_succ, List.map_cons, List.sum_cons, ih]; simp [emptyRow]
  rw [crates, clear, List.map_append, List.sum_append, empties, Nat.zero_add]
  induction f with
  | nil => rfl
  | cons row rest ih =>
    have tail := ih fun q m => h q (List.mem_cons_of_mem _ m)
    have len := h row (by simp)
    by_cases full : isFull row = true
    · have all : row.countP Option.isSome = columns := by
        rw [← len, List.countP_eq_length]; simpa [isFull] using full
      simp only [crates, List.map_cons, List.sum_cons, List.filter_cons, full, List.countP_cons] at tail ⊢
      simp only [all, Bool.not_true, Bool.false_eq_true, ↓reduceIte, columns] at tail ⊢; omega
    · simp only [crates, List.map_cons, List.sum_cons, List.filter_cons, List.countP_cons] at tail ⊢
      simp only [full, Bool.not_false, ↓reduceIte, List.map_cons, List.sum_cons]; simp; omega

/-- One to four rows. Rows that leave together are worth more than the same rows one by one. -/
def points (closed : Nat) : Nat := [0, 100, 250, 450, 700].getD closed 0

@[rule "B-BR-GAME-21"]
theorem points_of_the_rows : points 1 = 100 ∧ points 2 = 250 ∧ points 3 = 450 ∧ points 4 = 700 ∧
    ∀ n ≤ 4, 100 * n ≤ points n := by decide

/-! ### A game -/

structure State where
  field : Field
  piece : Nat
  turn : Nat
  row : Nat
  column : Int
  next : Nat
  queue : List Nat
  random : BitVec 32
  score : Nat
  rows : Nat
  placed : Nat
  pace : Pace
  ticks : Nat
  deriving Repr

def fitsAt (g : State) (turn row : Nat) (column : Int) : Bool :=
  (shape g.piece turn).all fun (r, c) =>
    decide (row + r < rowsOfField) && decide (0 ≤ column + c) && decide (column + c < columns) &&
      (crate g.field (row + r) (column + c).toNat).isNone

/-- B-BR-GAME-22: the new piece does not fit. -/
def isOver (g : State) : Bool := !fitsAt g g.turn g.row g.column

def landFrom (g : State) : Nat → Nat → Nat
  | 0, row => row
  | fuel + 1, row => if fitsAt g g.turn (row + 1) g.column then landFrom g fuel (row + 1) else row
/-- The row where the piece stops when it goes straight down. -/
def landing (g : State) : Nat := landFrom g rowsOfField g.row

def fresh (seed : BitVec 32) (pace : Pace) : State :=
  let r := shuffled (start seed) (List.range 9)
  let first := r.1.getD 0 0
  ⟨List.replicate rowsOfField emptyRow, first, 0, 0, entryColumn first, r.1.getD 1 0, r.1.drop 2, r.2, 0, 0, 0, pace,
    interval pace 0⟩

/-- What comes after the next piece: the rest of the round, or a new round of the nine. -/
def follow (queue : List Nat) (random : BitVec 32) : List Nat × BitVec 32 :=
  if queue.isEmpty then shuffled random (List.range 9) else (queue, random)

def lock (g : State) : State :=
  let filled := ((shape g.piece g.turn).map fun (r, c) => (g.row + r, (g.column + c).toNat)).foldl (put g.piece) g.field
  let closed := filled.countP isFull
  let order := follow g.queue g.random
  { g with
    field := clear filled, piece := g.next, turn := 0, row := 0, column := entryColumn g.next
    next := order.1.headD 0, queue := order.1.tail, random := order.2, score := g.score + points closed
    rows := g.rows + closed, placed := g.placed + 1, ticks := interval g.pace (g.rows + closed) }

def lower (g : State) (row : Nat) : State :=
  if g.row < landing g then { g with row := row, ticks := interval g.pace g.rows } else lock g

def tick (g : State) : State :=
  if isOver g then g else if 1 < g.ticks then { g with ticks := g.ticks - 1 } else lower g (g.row + 1)

inductive Action | left | right | turn | drop
  deriving DecidableEq, Repr

def move (g : State) (turn : Nat) (column : Int) : Option State :=
  if fitsAt g turn g.row column then some { g with turn := turn, column := column } else none

def act (g : State) (a : Action) : Option State :=
  if isOver g then none else match a with
    | .left => move g g.turn (g.column - 1)
    | .right => move g g.turn (g.column + 1)
    | .turn =>
      let t := (g.turn + 1) % 4
      (move g t g.column).or ((move g t (g.column - 1)).or (move g t (g.column + 1)))
    | .drop => some (lower g (landing g))

/-! ### B-BR-GAME-20: rounds -/

/-- A round ends before another begins, and a new round is the nine pieces, each once. -/
@[rule "B-BR-GAME-20"]
theorem rounds_hold_each_piece_once (queue : List Nat) (random : BitVec 32) :
    (queue ≠ [] → follow queue random = (queue, random)) ∧
      (queue = [] → (follow queue random).1.Perm (List.range 9)) := by
  constructor
  · intro h; cases queue <;> simp_all [follow]
  · rintro rfl; simpa [follow] using shuffle_keeps_every_item_once random (List.range 9)

@[rule "B-BR-GAME-20"]
theorem the_first_round_is_the_nine_pieces (seed : BitVec 32) (pace : Pace) :
    ((fresh seed pace).piece :: (fresh seed pace).next :: (fresh seed pace).queue).Perm (List.range 9) := by
  have p := shuffle_keeps_every_item_once (start seed) (List.range 9)
  have len := p.length_eq
  simp only [fresh]
  generalize (shuffled (start seed) (List.range 9)).1 = v at *
  match v, len with
  | a :: b :: rest, _ => simpa using p

/-! ### B-BR-GAME-21 and 22: falling, moving and the end -/

theorem fits_inside (g : State) (t r : Nat) (c : Int) (hp : g.piece < 9) (ht : t < 4) (h : fitsAt g t r c = true) :
    r < rowsOfField := by
  have := shape_has_a_crate g.piece t hp ht
  match e : shape g.piece t, this with
  | q :: _, _ =>
    simp only [fitsAt, e, List.all_cons, Bool.and_eq_true, decide_eq_true_eq] at h
    omega

theorem land_from (g : State) (fuel row : Nat) :
    row ≤ landFrom g fuel row ∧ landFrom g fuel row ≤ row + fuel ∧
      (∀ r, row < r → r ≤ landFrom g fuel row → fitsAt g g.turn r g.column = true) ∧
      (landFrom g fuel row < row + fuel → fitsAt g g.turn (landFrom g fuel row + 1) g.column = false) := by
  induction fuel generalizing row with
  | zero => exact ⟨Nat.le_refl _, Nat.le_refl _, by intro r a b; simp [landFrom] at b; omega, by simp [landFrom]⟩
  | succ fuel ih =>
    simp only [landFrom]
    by_cases h : fitsAt g g.turn (row + 1) g.column = true
    · simp only [h, ↓reduceIte]
      obtain ⟨a, b, c, d⟩ := ih (row + 1)
      refine ⟨by omega, by omega, fun r lo hi => ?_, fun lt => d (by omega)⟩
      by_cases e : r = row + 1
      · exact e ▸ h
      · exact c r (by omega) hi
    · have h : fitsAt g g.turn (row + 1) g.column = false := by simpa using h
      simp only [h, Bool.false_eq_true, ↓reduceIte]
      exact ⟨Nat.le_refl _, by omega, fun r a b => absurd b (by omega), fun _ => by first | exact h | trivial⟩

/-- "Descer" goes to the landing place: every row on the way is free and the next one is not. -/
@[rule "B-BR-GAME-22"]
theorem the_landing_place_is_the_last_free_row (g : State) (hp : g.piece < 9) (ht : g.turn < 4) :
    (∀ r, g.row < r → r ≤ landing g → fitsAt g g.turn r g.column = true) ∧
      fitsAt g g.turn (landing g + 1) g.column = false := by
  obtain ⟨a, b, c, d⟩ := land_from g rowsOfField g.row
  refine ⟨c, ?_⟩
  by_cases lt : landing g < g.row + rowsOfField
  · exact d lt
  · by_cases h : fitsAt g g.turn (landing g + 1) g.column = true
    · have := fits_inside g g.turn _ g.column hp ht h; omega
    · simpa using h

theorem interval_above_one (pace : Pace) (closed : Nat) : 1 < interval pace closed := by
  cases pace <;> simp only [interval, Pace.limits] <;> omega

/-- "Descer" goes to the landing place at once and fixes nothing: the same piece is there, its clock starts again and
it still slides to a free side. -/
@[rule "B-BR-GAME-22"]
theorem after_descer_the_piece_can_still_slide (g : State) (o : isOver g = false) (h : g.row < landing g) :
    ∃ n, act g .drop = some n ∧ n.row = landing g ∧ n.piece = g.piece ∧ n.field = g.field ∧ n.placed = g.placed ∧
      1 < n.ticks ∧ (fitsAt n n.turn n.row (n.column - 1) = true → (act n .left).isSome = true) ∧
      (fitsAt n n.turn n.row (n.column + 1) = true → (act n .right).isSome = true) := by
  have free := (land_from g rowsOfField g.row).2.2.1 (landing g) h (Nat.le_refl _)
  have still : isOver { g with row := landing g, ticks := interval g.pace g.rows } = false := by
    rw [isOver, Bool.not_eq_false']; exact free
  refine ⟨{ g with row := landing g, ticks := interval g.pace g.rows }, by simp [act, o, lower, h], rfl, rfl, rfl, rfl,
    interval_above_one _ _, fun f => ?_, fun f => ?_⟩ <;>
  · simp only [act, still, Bool.false_eq_true, ↓reduceIte, move, f, Option.isSome_some]

/-- Left, right and turn act at once: only the place and the turn change, never the clock, the row or the field. -/
@[rule "B-BR-GAME-22"]
theorem a_slide_changes_only_the_place (g n : State) (a : Action) (d : a ≠ .drop) (h : act g a = some n) :
    n = { g with turn := n.turn, column := n.column } ∧ fitsAt g n.turn g.row n.column = true := by
  have key (t : Nat) (c : Int) (e : move g t c = some n) :
      n = { g with turn := n.turn, column := n.column } ∧ fitsAt g n.turn g.row n.column = true := by
    simp only [move] at e; split at e
    · rename_i f; injection e with e; subst e; exact ⟨rfl, f⟩
    · contradiction
  simp only [act] at h; split at h
  · contradiction
  · cases a with
    | left => exact key _ _ h
    | right => exact key _ _ h
    | drop => contradiction
    | turn =>
      simp only [Option.or_eq_some_iff] at h
      rcases h with h | ⟨_, h | ⟨_, h⟩⟩
      · exact key _ _ h
      · exact key _ _ h
      · exact key _ _ h

/-- A turn that does not fit tries one place to the left, then one to the right, and else nothing happens. -/
@[rule "B-BR-GAME-22"]
theorem a_turn_tries_left_then_right (g : State) (o : isOver g = false) :
    let t := (g.turn + 1) % 4
    act g .turn =
      if fitsAt g t g.row g.column then some { g with turn := t }
      else if fitsAt g t g.row (g.column - 1) then some { g with turn := t, column := g.column - 1 }
      else if fitsAt g t g.row (g.column + 1) then some { g with turn := t, column := g.column + 1 }
      else none := by
  simp only [act, o, move, Bool.false_eq_true, ↓reduceIte]
  split <;> simp
  split <;> simp

/-- A tick before its turn only moves the clock. -/
@[rule "B-BR-GAME-21"]
theorem the_piece_waits_for_its_turn (g : State) (o : isOver g = false) (n : Nat) (h : n < g.ticks) :
    Nat.repeat tick n g = { g with ticks := g.ticks - n } := by
  induction n with
  | zero => rfl
  | succ n ih =>
    rw [Nat.repeat, ih (by omega)]
    have o' : isOver { g with ticks := g.ticks - n } = false := o
    have w : 1 < g.ticks - n := by omega
    simp only [tick, o', Bool.false_eq_true, ↓reduceIte, w]
    congr 1

/-- At its turn a piece goes down one row, and one that cannot fall stays there. -/
@[rule "B-BR-GAME-21"]
theorem at_its_turn_it_falls_one_row_or_stays (g : State) (o : isOver g = false) (h : g.ticks = 1) :
    (g.row < landing g → tick g = { g with row := g.row + 1, ticks := interval g.pace g.rows }) ∧
      (¬g.row < landing g → tick g = lock g) := by
  simp only [tick, o, h, lower, Bool.false_eq_true, ↓reduceIte, Nat.lt_irrefl]
  constructor <;> intro l <;> simp [l]

/-- A game that is over stands still. It ends only when a piece has stopped and the new one does not fit: no slide, no
turn, no fall and no wait ends it. -/
@[rule "B-BR-GAME-22"]
theorem only_a_new_piece_ends_the_game (g : State) :
    (isOver g = true → (∀ a, act g a = none) ∧ tick g = g) ∧
      ∀ n, isOver g = false → (tick g = n ∨ ∃ a, act g a = some n) → isOver n = true →
        n = lock g ∧ n.placed = g.placed + 1 := by
  refine ⟨fun o => by simp [act, tick, o], fun n o step over => ?_⟩
  suffices n = lock g from ⟨this, this ▸ rfl⟩
  have falls (r : Nat) (a : g.row < r) (b : r ≤ landing g) (e : lower g r = n) : n = lock g := by
    simp only [lower, show g.row < landing g by omega, ↓reduceIte] at e
    subst e
    have free := (land_from g rowsOfField g.row).2.2.1 r a b
    rw [isOver, Bool.not_eq_true'] at over
    exact absurd (over.symm.trans free) (by decide)
  rcases step with e | ⟨a, e⟩
  · simp only [tick, o, Bool.false_eq_true, ↓reduceIte] at e
    split at e
    · subst e; exact absurd (o.symm.trans over) (by decide)
    · by_cases l : g.row < landing g
      · exact falls (g.row + 1) (by omega) (by omega) e
      · simpa [lower, l] using e.symm
  · by_cases d : a = .drop
    · subst d
      simp only [act, o, Bool.false_eq_true, ↓reduceIte, Option.some.injEq] at e
      by_cases l : g.row < landing g
      · exact falls (landing g) l (Nat.le_refl _) e
      · simpa [lower, l] using e.symm
    · obtain ⟨same, free⟩ := a_slide_changes_only_the_place g n a d e
      rw [same, isOver, Bool.not_eq_true'] at over
      exact absurd (over.symm.trans free) (by decide)

theorem full_rows_after_a_crate (piece : Nat) (f : Field) (cell : Nat × Nat) :
    (put piece f cell).countP isFull ≤ f.countP isFull + 1 := by
  obtain ⟨r, c⟩ := cell
  simp only [put]
  induction f generalizing r with
  | nil => simp
  | cons row rest ih =>
    cases r with
    | zero => simp only [List.modify_zero_cons, List.countP_cons]; split <;> split <;> omega
    | succ r => simp only [List.modify_succ_cons, List.countP_cons]; have := ih r; omega

theorem full_rows_after_a_piece (piece : Nat) (cells : List (Nat × Nat)) (f : Field) :
    (cells.foldl (put piece) f).countP isFull ≤ f.countP isFull + cells.length := by
  induction cells generalizing f with
  | nil => simp
  | cons q rest ih =>
    have := ih (put piece f q); have := full_rows_after_a_crate piece f q
    simp only [List.foldl_cons, List.length_cons]; omega

/-- A piece that stops closes at most four rows, so the four prices of the rule cover every case; they are counted and
paid once and the next piece finds no full row again. -/
@[rule "B-BR-GAME-21"]
theorem a_piece_closes_at_most_four_rows (g : State) (sized : Sized g.field) (none_ : g.field.countP isFull = 0)
    (hp : g.piece < 9) (ht : g.turn < 4) :
    ∃ closed ≤ 4, (lock g).rows = g.rows + closed ∧ (lock g).score = g.score + points closed ∧
      (lock g).field.countP isFull = 0 ∧ Sized (lock g).field := by
  refine ⟨_, ?_, rfl, rfl, ?_⟩
  · have few := (nine_pieces_of_three_or_four_crates.2 g.piece hp g.turn ht).1
    refine Nat.le_trans (full_rows_after_a_piece ..) ?_
    rw [none_, List.length_map]; omega
  · have after := full_rows_leave_together _ (fold_sized g.piece
      ((shape g.piece g.turn).map fun (r, c) => (g.row + r, (g.column + c).toNat)) g.field sized)
    exact ⟨after.1, after.2.1⟩

/-! ### Cases -/

def drawRow (row : Row) : String :=
    String.join (row.map fun q => match q with | none => "." | some p => letters.getD p "?")
def draw_ (f : Field) : Json := toJson (f.map drawRow)
def readRow (text : String) : Row := text.toList.map fun sign => letters.findIdx? (· = String.singleton sign)

def answer (r : State × Nat) : Json :=
  let g := r.1
  Json.mkObj [("field", draw_ g.field), ("piece", letters.getD g.piece "?"), ("turn", g.turn), ("row", g.row),
    ("column", toJson g.column), ("next", letters.getD g.next "?"),
    ("queue", String.join (g.queue.map fun p => letters.getD p "?")), ("random", g.random.toNat), ("score", g.score),
    ("rows", g.rows), ("placed", g.placed), ("ticks", g.ticks), ("over", isOver g), ("landing", landing g),
    ("refused", r.2)]

/-- `L R T D` act, `.` is one tick, `-` is 25 ticks. -/
def step_ (r : State × Nat) (sign : Char) : State × Nat :=
  let try_ (a : Action) := match act r.1 a with | some n => (n, r.2) | none => (r.1, r.2 + 1)
  match sign with
  | 'L' => try_ .left | 'R' => try_ .right | 'T' => try_ .turn | 'D' => try_ .drop
  | '.' => (tick r.1, r.2)
  | _ => (Nat.repeat tick 25 r.1, r.2)

def runText (g : State) (script : String) : State × Nat := script.toList.foldl step_ (g, 0)

/-- How bad a field is: closed places and height. Only to make good games for the cases. -/
def worth (g : State) : Nat := Id.run do
  let mut bad := 0
  for c in List.range columns do
    let column := g.field.map fun row => (row.getD c none).isSome
    let top := column.dropWhile (!·)
    bad := bad + 40 * (top.countP (!·)) + top.length * top.length
  return bad

/-- A script that places `n` pieces well. -/
def goodGame (g : State) (n : Nat) : String := Id.run do
  let mut g := g
  let mut script := ""
  for _ in List.range n do
    let mut best := "DD"
    let mut least := 1000000000
    for turns in ["", "T", "TT", "TTT"] do
      let turned := (runText g turns).1
      for c in List.range 9 do
        let d := (c : Int) - turned.column
        let way := turns ++ String.ofList (List.replicate d.natAbs (if d < 0 then 'L' else 'R')) ++ "DD"
        let after := (runText g way).1
        let w := worth after
        if w < least then
          least := w; best := way
    script := script ++ best
    g := (runText g best).1
  return script

def gameCases : Array Json := Id.run do
  let mut out := #[]
  let mut i := 0
  for seed in seeds do
    let pace := Pace.all.getD (i % 3) .calm
    i := i + 1
    let g := fresh (BitVec.ofNat 32 seed) pace
    for script in ["", "....L-T-R-D-", "LLLLLLTTTTDRR-DD", "TRRRRRRRTDTLD.D", "TLLLLLLTTDDD--",
        "D-D-D-D-DDDDDDDDDDDDDDDDDDDDDDDDLRT.-", "-------------------------------------------------------------",
        goodGame g 34, goodGame g 12 ++ "TL.-"] do
      out := out.push (vector (Json.mkObj [("seed", seed), ("pace", pace.code),
          ("script", script)]) (answer (runText g script)))
  return out

/-- A field with prepared rows, one piece and one place: zero to four rows close. -/
def lockCases : Array Json := Id.run do
  let mut out := #[]
  let gap (sign : String) := sign ++ String.ofList (List.replicate 7 'O') ++ "."
  let two := "..SSSSSSS"
  -- a crate where the turned piece would stand: it goes left, then right when the left is taken too, then nowhere
  let turned (third : String) := ["...I.....", ".........", third] ++ List.replicate 11 "........."
  for (rows, piece, script) in ([
      ([gap "I", gap "L", gap "J", gap "T"], 2, "TRRRRRRRDD"),
          ([gap "I", gap "L", "SS.SSSSS.", gap "T"], 2, "TRRRRRRRDD"),
      ([gap "I", "SS.SSSSS.", gap "J", "SS.SSSSS."], 2, "TRRRRRRRDD"), ([gap "L", gap "J", gap "T"], 0, "TRRRRRRRDD"),
      ([gap "L", gap "J", gap "T"], 2, "TRRRRRRRDD"), ([two, two], 3, "LLLLLDD"),
          ([two, two, "SSSSSSS.."], 3, "LLLLLDD"),
      (["SSSSSSS.."], 1, "RRRRRRDD"), ([two], 8, "LLLLDD"), ([], 6, "DD"),
      (["Z........", "OOOOOO...", "OOOOO...."], 7, "RRRRRDD"), (turned ".........", 7, "T."),
      (turned "...I.....", 7, "T."), (turned "...I.I...", 7, "T.")] : List (List String × Nat × String)) do
    for (rows0, pace) in ([(0, .calm), (4, .normal), (14, .fast), (149, .fast), (88, .normal)] : List (Nat × Pace)) do
      let g := fresh 7#32 pace
      let field := List.replicate (rowsOfField - rows.length) emptyRow ++ rows.map readRow
      let g := { g with field := field, piece := piece, column := entryColumn piece, rows := rows0,
                        ticks := interval pace rows0 }
      out := out.push (vector
        (Json.mkObj [("rows", toJson rows), ("piece", letters.getD piece "?"), ("closed", rows0), ("pace", pace.code),
          ("script", script)]) (answer (runText g script)))
  return out

def byPlace (a b : Nat × Nat) : Bool := a.1 < b.1 || (a.1 = b.1 && a.2 ≤ b.2)

def pieceCases : Array Json := Id.run do
  let mut out := #[]
  for p in List.range 9 do
    for t in List.range 4 do
      out := out.push (vector (Json.mkObj [("piece", letters.getD p "?"), ("turn", t)])
        (toJson (((shape p t).mergeSort byPlace).map fun q => [q.1, q.2])))
  return out

def paceCases : Array Json := Id.run do
  let mut out := #[]
  for p in Pace.all do
    for n in ([0, 1, 4, 5, 6, 9, 10, 49, 50, 74, 75, 76, 84, 85, 89, 90, 91, 100, 299, 300, 5000] : List Nat) do
      out := out.push (vector (Json.mkObj [("pace", p.code), ("closed", n)]) (interval p n))
  return out

def vectors : List Vectors := [
  ⟨"fis4/cargo-piece", ["B-BR-GAME-20"], pieceCases⟩,
  ⟨"fis4/cargo-pace", ["B-BR-GAME-21"], paceCases⟩,
  ⟨"fis4/cargo-lock", ["B-BR-GAME-21", "B-BR-GAME-22"], lockCases⟩,
  ⟨"fis4/cargo-game", ["B-BR-GAME-02", "B-BR-GAME-20", "B-BR-GAME-21", "B-BR-GAME-22"], gameCases⟩]

end Abastevo.Fis4GameCargo

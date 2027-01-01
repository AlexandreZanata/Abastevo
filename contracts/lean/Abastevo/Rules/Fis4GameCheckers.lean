import Abastevo.Rules.Fis4GameCore

/-! Damas (`docs/android/games.md`, B-BR-GAME-40 to 42). A square is 8 * row + column, from 0 (far left) to 63
(near right). The player walks to row 0 and the phone to row 7. -/

namespace Abastevo.Fis4GameCheckers

open Lean Fis4GameCore

inductive Side | player | phone
  deriving DecidableEq, Repr

namespace Side
def other : Side → Side | player => phone | phone => player
def code : Side → String | player => "PLAYER" | phone => "PHONE"
end Side

structure Position where
  own : List Nat
  foe : List Nat
  kings : List Nat
  /-- The side that has the turn; its pieces are `own`. -/
  turn : Side
  deriving DecidableEq, Repr

/-- One whole move: every square where the piece lands and every piece that it passes over. -/
structure Way where
  origin : Nat
  path : List Nat
  taken : List Nat
  deriving DecidableEq, Repr

def Way.target (w : Way) : Nat := w.path.getLastD w.origin

/-- One square on: far left, far right, near left, near right. -/
def step (square way : Nat) : Option Nat :=
  let r := square / 8
  let c := square % 8
  match way with
  | 0 => if 0 < r ∧ 0 < c then some (square - 9) else none
  | 1 => if 0 < r ∧ c < 7 then some (square - 7) else none
  | 2 => if r < 7 ∧ 0 < c then some (square + 7) else none
  | _ => if r < 7 ∧ c < 7 then some (square + 9) else none

def ray : Nat → Nat → Nat → List Nat
  | 0, _, _ => []
  | fuel + 1, square, way => match step square way with
    | some next => next :: ray fuel next way
    | none => []

/-- The piece that is passed over and the squares where the capture can land. -/
def jump (king : Bool) (empty : Nat → Bool) (foe taken : List Nat) (square way : Nat) : List (Nat × Nat) :=
  let ahead := ray 7 square way
  match if king then ahead.dropWhile empty else ahead with
  | piece :: rest =>
    if piece ∈ foe ∧ piece ∉ taken then
      ((if king then rest.takeWhile empty else (rest.takeWhile empty).take 1)).map fun land => (piece, land)
    else []
  | [] => []

/-- Every capture, also the ones that could go on. The passed pieces stay on the board until the end. -/
def captureFrom (king : Bool) (empty : Nat → Bool) (foe : List Nat) (origin : Nat) :
    Nat → Nat → List Nat → List Nat → List Way
  | 0, _, _, _ => []
  | fuel + 1, square, path, taken =>
    (List.range 4).flatMap fun way => (jump king empty foe taken square way).flatMap fun (piece, land) =>
      ⟨origin, path ++ [land], taken ++ [piece]⟩ ::
        captureFrom king empty foe origin fuel land (path ++ [land]) (taken ++ [piece])

namespace Position

def king (p : Position) (square : Nat) : Bool := p.kings.contains square

def captures (p : Position) : List Way :=
  p.own.flatMap fun origin =>
    captureFrom (p.king origin) (fun s => !p.foe.contains s &&
        (!p.own.contains s || s = origin)) p.foe origin 13 origin [] []

/-- A man walks one square forward; a king flies. -/
def steps (p : Position) : List Way :=
  p.own.flatMap fun origin =>
    let free (s : Nat) := !p.foe.contains s && !p.own.contains s
    let ways := if p.king origin then [0, 1, 2, 3] else if p.turn = .player then [0, 1] else [2, 3]
    ways.flatMap fun way =>
      let ahead := (ray 7 origin way).takeWhile free
      (if p.king origin then ahead else ahead.take 1).map fun land => ⟨origin, [land], []⟩

def most (ways : List Way) : Nat := (ways.map (·.taken.length)).foldl max 0

/-- Every way that the rules allow. -/
def ways (p : Position) : List Way :=
  if p.captures.isEmpty then p.steps else p.captures.filter fun w => w.taken.length = most p.captures

def lastRow (turn : Side) (square : Nat) : Bool :=
    match turn with | .player => square / 8 = 0 | .phone => square / 8 = 7

def after (p : Position) (w : Way) : Position :=
  { own := p.foe.filter (!w.taken.contains ·)
    foe := (w.target :: p.own.filter (· ≠ w.origin)).mergeSort
    kings := ((if p.king w.origin || lastRow p.turn w.target then [w.target] else []) ++
      p.kings.filter fun s => s ≠ w.origin && !w.taken.contains s).mergeSort
    turn := p.turn.other }

end Position

open Position

/-! ### B-BR-GAME-40 -/

theorem foldl_max_ge (v : List Nat) (a : Nat) : a ≤ v.foldl max a ∧ ∀ x ∈ v, x ≤ v.foldl max a := by
  induction v generalizing a with
  | nil => simp
  | cons y rest ih =>
    have ⟨p, q⟩ := ih (max a y)
    simp only [List.foldl_cons, List.mem_cons]
    refine ⟨by omega, ?_⟩
    rintro x (rfl | m)
    · omega
    · exact q x m

theorem capture_takes (king : Bool) (empty : Nat → Bool) (foe : List Nat) (origin fuel square : Nat)
    (path taken : List Nat)
    (once : taken.Nodup) (theirs : ∀ s ∈ taken, s ∈ foe) (w : Way)
    (h : w ∈ captureFrom king empty foe origin fuel square path taken) :
    w.taken ≠ [] ∧ w.taken.Nodup ∧ ∀ s ∈ w.taken, s ∈ foe := by
  induction fuel generalizing square path taken with
  | zero => simp [captureFrom] at h
  | succ fuel ih =>
    simp only [captureFrom, List.mem_flatMap] at h
    obtain ⟨way, _, ⟨piece, land⟩, j, m⟩ := h
    have new : piece ∈ foe ∧ piece ∉ taken := by
      simp only [jump] at j; split at j
      · split at j
        · rename_i c; simp only [List.mem_map, Prod.mk.injEq] at j; obtain ⟨_, _, e, _⟩ := j; exact e ▸ c
        · simp at j
      · simp at j
    have once' : (taken ++ [piece]).Nodup := by
      rw [List.nodup_append]; refine ⟨once, by simp, ?_⟩
      intro a ha b hb; simp at hb; subst hb; rintro rfl; exact new.2 ha
    have theirs' : ∀ s ∈ taken ++ [piece], s ∈ foe := by
      intro s hs; rcases List.mem_append.mp hs with hs | hs
      · exact theirs s hs
      · simp at hs; exact hs ▸ new.1
    rcases List.mem_cons.mp m with rfl | m
    · exact ⟨by simp, once', theirs'⟩
    · exact ih land _ _ once' theirs' m

theorem captures_take (p : Position) (w : Way) (h : w ∈ p.captures) :
    w.taken ≠ [] ∧ w.taken.Nodup ∧ ∀ s ∈ w.taken, s ∈ p.foe := by
  simp only [captures, List.mem_flatMap] at h
  obtain ⟨origin, _, m⟩ := h
  exact capture_takes _ _ _ _ _ _ _ _ List.nodup_nil (by simp) w m

/-- Capturing is an obligation: when one capture exists, every way that the rules allow captures. -/
@[rule "B-BR-GAME-40"]
theorem capturing_is_an_obligation (p : Position) (c : p.captures ≠ []) (w : Way) (h : w ∈ p.ways) :
    w ∈ p.captures ∧ w.taken ≠ [] := by
  have e : p.captures.isEmpty = false := by cases q : p.captures <;> simp_all
  simp only [ways, e, Bool.false_eq_true, ↓reduceIte, List.mem_filter] at h
  exact ⟨h.1, (captures_take p w h.1).1⟩

/-- Only the ways that take the most pieces count, over all pieces of the side. -/
@[rule "B-BR-GAME-40"]
theorem only_the_largest_captures_count (p : Position) (w other : Way) (h : w ∈ p.ways) (o : other ∈ p.captures) :
    other.taken.length ≤ w.taken.length := by
  have e : p.captures.isEmpty = false := by cases q : p.captures <;> simp_all
  simp only [ways, e, Bool.false_eq_true, ↓reduceIte, List.mem_filter, decide_eq_true_eq] at h
  rw [h.2, most]
  exact (foldl_max_ge _ 0).2 _ (List.mem_map.mpr ⟨other, o, rfl⟩)

/-- A piece is passed over once, and only pieces of the other side are. -/
@[rule "B-BR-GAME-40"]
theorem a_piece_is_passed_over_once (p : Position) (w : Way) (h : w ∈ p.ways) :
    w.taken.Nodup ∧ ∀ s ∈ w.taken, s ∈ p.foe := by
  by_cases e : p.captures = []
  · simp only [ways, e, List.isEmpty_nil, ↓reduceIte, steps, List.mem_flatMap, List.mem_map] at h
    obtain ⟨_, _, _, _, _, _, rfl⟩ := h; simp
  · exact (captures_take p w (capturing_is_an_obligation p e w h).1).2

/-- The passed pieces, and no others, leave the board, at the end of the move; of its own pieces only one has moved. -/
@[rule "B-BR-GAME-40"]
theorem taken_pieces_leave_at_the_end (p : Position) (w : Way) (s : Nat) :
    (s ∈ (p.after w).own ↔ s ∈ p.foe ∧ s ∉ w.taken) ∧
      (s ∈ (p.after w).foe ↔ s = w.target ∨ s ∈ p.own ∧ s ≠ w.origin) := by simp [after]

theorem ray_head (fuel square way : Nat) (x : Nat) (h : x ∈ (ray fuel square way).take 1) :
    step square way = some x := by
  cases fuel with
  | zero => simp [ray] at h
  | succ fuel => simp only [ray] at h; split at h <;> simp_all

/-- Without a capture a man walks one square forward: up for the player, down for the phone. -/
@[rule "B-BR-GAME-40"]
theorem a_man_walks_one_square_forward (p : Position) (c : p.captures = []) (w : Way) (h : w ∈ p.ways)
    (man : p.king w.origin = false) :
    match p.turn with
    | .player => w.target / 8 + 1 = w.origin / 8
    | .phone => w.target / 8 = w.origin / 8 + 1 := by
  simp only [ways, c, List.isEmpty_nil, ↓reduceIte, steps, List.mem_flatMap, List.mem_map] at h
  obtain ⟨origin, _, way, hw, land, m, rfl⟩ := h
  simp only [man, Bool.false_eq_true, ↓reduceIte] at hw m
  have near : step origin way = some land := by
    refine ray_head 7 origin way land ?_
    have sub : List.Sublist ((ray 7 origin way).takeWhile fun s => !p.foe.contains s &&
        !p.own.contains s) (ray 7 origin way) :=
      List.takeWhile_sublist _
    generalize ray 7 origin way = v at *
    cases v with
    | nil => simp at m
    | cons x rest => simp only [List.takeWhile_cons] at m; split at m <;> simp_all
  simp only [Way.target, List.getLastD_cons, List.getLastD_nil]
  cases t : p.turn with
  | player =>
    simp only [t, ↓reduceIte, List.mem_cons, List.not_mem_nil, or_false] at hw
    rcases hw with rfl | rfl <;> simp only [step] at near <;> split at near <;>
      first | (injection near with near; simp only [← near]; omega) | contradiction
  | phone =>
    simp only [t, reduceCtorEq, ↓reduceIte, List.mem_cons, List.not_mem_nil, or_false] at hw
    rcases hw with rfl | rfl <;> simp only [step] at near <;> split at near <;>
      first | (injection near with near; simp only [← near]; omega) | contradiction

/-- Only the square where the move ends crowns a man; a last row that it only passes does not. -/
@[rule "B-BR-GAME-40"]
theorem crowned_only_where_the_move_ends (p : Position) (w : Way) (man : p.king w.origin = false)
    (free : w.target ∉ p.kings) : w.target ∈ (p.after w).kings ↔ lastRow p.turn w.target = true := by
  simp only [after, man, Bool.false_or, List.mem_mergeSort, List.mem_append, List.mem_filter, free, false_and, or_false]
  split <;> simp_all

/-- A king stays a king. -/
@[rule "B-BR-GAME-40"]
theorem a_king_stays_a_king (p : Position) (w : Way) (k : p.king w.origin = true) : w.target ∈ (p.after w).kings := by
  simp [after, k]

/-! ### B-BR-GAME-41 -/

inductive Result | playerWins | phoneWins | drawKings | drawRepetition
  deriving DecidableEq, Repr
def Result.code : Result → String
  | playerWins => "PLAYER_WINS" | phoneWins => "PHONE_WINS" | drawKings => "DRAW_KINGS"
  | drawRepetition => "DRAW_REPETITION"

structure Play where
  opener : Side
  position : Position
  log : List Way
  /-- From the last capture or move of a man until now. -/
  recent : List Position
  deriving Repr

def winner : Side → Result | .player => .playerWins | .phone => .phoneWins

def result (g : Play) : Option Result :=
  if g.position.ways.isEmpty then some (winner g.position.turn.other)
  else if 3 ≤ g.recent.count g.position then some .drawRepetition
  else if 40 < g.recent.length then some .drawKings
  else none

def quiet (p : Position) (w : Way) : Bool := w.taken.isEmpty && p.king w.origin

/-- One allowed way while the game is open. -/
def advance (g : Play) (w : Way) : Option Play :=
  if (result g).isSome || !g.position.ways.contains w then none
  else
    let next := g.position.after w
    some ⟨g.opener, next, g.log ++ [w], if quiet g.position w then g.recent ++ [next] else [next]⟩

/-- A side without a move loses, before any draw is counted. -/
@[rule "B-BR-GAME-41"]
theorem a_side_without_a_move_loses (g : Play) (h : g.position.ways = []) :
    result g = some (winner g.position.turn.other) := by simp [result, h]

/-- A draw needs the same position with the same side to move a third time, or more than forty quiet moves. -/
@[rule "B-BR-GAME-41"]
theorem when_a_game_is_drawn (g : Play) (h : g.position.ways ≠ []) :
    (result g = some .drawRepetition ↔ 3 ≤ g.recent.count g.position) ∧
      (result g = some .drawKings ↔ g.recent.count g.position < 3 ∧ 40 < g.recent.length) ∧
      (result g = none ↔ g.recent.count g.position < 3 ∧ g.recent.length ≤ 40) := by
  have e : g.position.ways.isEmpty = false := by cases q : g.position.ways <;> simp_all
  by_cases a : 3 ≤ g.recent.count g.position <;> by_cases b : 40 < g.recent.length <;>
    simp only [result, e, a, b, Bool.false_eq_true, ↓reduceIte] <;> simp <;> omega

/-- A capture or a move of a man starts the count again; a quiet move of a king adds one. -/
@[rule "B-BR-GAME-41"]
theorem what_counts_for_a_draw (g n : Play) (w : Way) (h : advance g w = some n) :
    n.recent.length = if w.taken = [] ∧ g.position.king w.origin = true then g.recent.length + 1 else 1 := by
  simp only [advance] at h; split at h
  · contradiction
  · injection h with h; subst h
    by_cases q : quiet g.position w = true
    · have : w.taken = [] ∧ g.position.king w.origin = true := by simpa [quiet] using q
      simp [q, this]
    · have : ¬(w.taken = [] ∧ g.position.king w.origin = true) := by simpa [quiet] using q
      simp [q, this]

/-- A finished game accepts no move, and neither does a way that the rules forbid. -/
@[rule "B-BR-GAME-40" "B-BR-GAME-02"]
theorem only_allowed_ways_are_played (g n : Play) (w : Way) (h : advance g w = some n) :
    result g = none ∧ w ∈ g.position.ways := by
  simp only [advance] at h; split at h
  · contradiction
  · rename_i c; simp only [Bool.or_eq_true, not_or, Bool.not_eq_true', Bool.not_eq_true, Bool.not_eq_false] at c
    exact ⟨by simpa using c.1, by simpa using c.2⟩

/-! ### B-BR-GAME-42 -/

def opening (turn : Side) : Position :=
  let dark := (List.range 64).filter fun s => (s / 8 + s % 8) % 2 = 1
  let far := dark.filter (· < 24)
  let near := dark.filter (40 ≤ ·)
  match turn with | .player => ⟨near, far, [], turn⟩ | .phone => ⟨far, near, [], turn⟩

def begin_ (opener : Side) : Play := ⟨opener, opening opener, [], [opening opener]⟩

/-- `CheckersGame.nextOpener`. -/
def nextOpener : Option Side → Side | none => .player | some last => last.other

/-- The player opens the first game, and no side opens two games in a row. -/
@[rule "B-BR-GAME-42"]
theorem the_opening_alternates (last : Side) :
    nextOpener none = .player ∧ nextOpener (some last) ≠ last ∧ nextOpener (some (nextOpener (some last))) = last := by
  cases last <;> simp [nextOpener, Side.other]

/-- The red caps of the player stand on the near side. -/
@[rule "B-BR-GAME-42"]
theorem the_player_is_on_the_near_side (opener : Side) :
    let p := opening opener
    let mine := match opener with | .player => p.own | .phone => p.foe
    mine.length = 12 ∧ ∀ s ∈ mine, 5 ≤ s / 8 := by cases opener <;> decide

def replay (g : Play) (ways : List Way) : Option Play := ways.foldlM advance g

/-- Where the last move of the player is in the log. -/
def lastOwn (g : Play) : Int := if g.position.turn = .player then (g.log.length : Int) - 2 else (g.log.length : Int) - 1

def undo (g : Play) : Option Play :=
  if 0 ≤ lastOwn g ∧ result g ≠ some .playerWins then replay (begin_ g.opener) (g.log.take (lastOwn g).toNat) else none

theorem advance_opener (g n : Play) (w : Way) (h : advance g w = some n) :
    n.opener = g.opener ∧ n.log = g.log ++ [w] ∧ n.position.turn = g.position.turn.other := by
  simp only [advance] at h; split at h
  · contradiction
  · injection h with h; subst h; exact ⟨rfl, rfl, rfl⟩

theorem replay_opener (g n : Play) (ways : List Way) (h : replay g ways = some n) :
    n.opener = g.opener ∧ n.log = g.log ++ ways := by
  induction ways generalizing g with
  | nil => simp [replay] at h; subst h; simp
  | cons w rest ih =>
    simp only [replay, List.foldlM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨m, a, b⟩ := h
    have ⟨p, q, _⟩ := advance_opener g m w a
    have ⟨r, s⟩ := ih m b
    exact ⟨r.trans p, by simp [s, q]⟩

/-- "Desfazer" takes back the last move of the player and the answer of the phone, and nothing else. -/
@[rule "B-BR-GAME-42"]
theorem undo_takes_back_the_move_and_the_answer (opener : Side) (ways : List Way) (g m n : Play) (mine answer : Way)
    (reached : replay (begin_ opener) ways = some g) (turn : g.position.turn = .player)
    (a : advance g mine = some m) (b : advance m answer = some n) (open_ : result n ≠ some .playerWins) :
    undo n = some g := by
  have ⟨o, l⟩ := replay_opener _ _ _ reached
  have ⟨o1, l1, t1⟩ := advance_opener g m mine a
  have ⟨o2, l2, t2⟩ := advance_opener m n answer b
  have t : n.position.turn = .player := by rw [t2, t1, turn]; rfl
  have log : n.log = ways ++ [mine, answer] := by rw [l2, l1, l]; simp [begin_]
  have at_ : lastOwn n = (ways.length : Int) := by simp [lastOwn, t, log]
  have op : n.opener = opener := by rw [o2, o1, o]; rfl
  simp only [undo, at_, op, log]
  simpa [open_] using reached

/-! ### Cases -/

def wayJson (w : Way) : Json := toJson [[w.origin], w.path, w.taken]
def ofSide (p : Position) (s : Side) : List Nat := if p.turn = s then p.own else p.foe
def positionJson (p : Position) : Json := Json.mkObj [("player", toJson (ofSide p .player)),
  ("phone", toJson (ofSide p .phone)), ("kings", toJson p.kings), ("turn", p.turn.code)]

/-- Some pieces on the dark squares, by the shared random sequence. -/
def scattered (seed men foes kings : Nat) (turn : Side) : Position :=
  let dark := (List.range 64).filter fun s => (s / 8 + s % 8) % 2 = 1
  let order := (shuffled (start (BitVec.ofNat 32 seed)) dark).1
  let own := order.take men
  let foe := (order.drop men).take foes
  -- a man never stands on its last row
  let must (side : Side) (s : Nat) := lastRow side s
  let crowned := (own.take kings ++ foe.take kings ++ own.filter (must turn) ++ foe.filter (must turn.other)).eraseDups
  ⟨own.mergeSort, foe.mergeSort, crowned.mergeSort, turn⟩

def positions : List Position :=
  [opening .player, opening .phone,
   -- a man that only passes over the last row, a square passed twice, and a king that chooses its landing
   ⟨[17], [10, 12, 28], [], .player⟩, ⟨[46], [19, 21, 35, 37], [], .player⟩, ⟨[56], [21, 42], [56], .player⟩,
   ⟨[7], [21, 26, 42, 44], [7], .phone⟩, ⟨[40], [1], [], .player⟩, ⟨[], [1], [], .player⟩,
       ⟨[40], [26, 33], [], .player⟩] ++
  (List.range 72).map fun i =>
    scattered (i * 7919 + 13) ([2, 4, 6, 8, 10, 12].getD (i % 6) 3) ([3, 5, 8, 11].getD (i % 4) 3) (i % 3)
      (if i % 2 = 0 then .player else .phone)

def moveCases : Array Json := Id.run do
  let mut out := #[]
  for p in positions do
    out := out.push (vector (positionJson p)
      (Json.mkObj [("ways", toJson (p.ways.map wayJson)), ("after",
          toJson ((p.ways.take 6).map fun w => positionJson (p.after w)))]))
  return out

/-- Ways that start, end and take the same are one move. -/
def ends (w : Way) : List Nat := w.origin :: w.target :: w.taken.mergeSort
def moves (g : Play) : List Way :=
  if (result g).isSome then [] else
    g.position.ways.foldl (fun seen w => if seen.any (ends · == ends w) then seen else seen ++ [w]) []

/-- At each turn the move with this number, counted around the list of moves. -/
def runPicks (g : Play) (picks : List Nat) : Play :=
  picks.foldl (fun g k =>
    match (moves g)[k % max 1 (moves g).length]? with | some w => (advance g w).getD g | none => g) g

def gameJson (g : Play) : Json := Json.mkObj [("position", positionJson g.position), ("played", g.log.length),
  ("recent", g.recent.length), ("result", toJson ((result g).map Result.code)), ("moves", (moves g).length),
  ("undo", toJson ((undo g).map (·.log.length)))]

def gameCases : Array Json := Id.run do
  let mut out := #[]
  for seed in seeds do
    for (opener, n) in ([(.player, 1), (.phone, 2), (.player, 24), (.phone, 70), (.player, 200)] : List (Side × Nat)) do
      let picks := drawsOf (List.replicate n 1000) (start (BitVec.ofNat 32 (seed + n)))
      out := out.push (vector (Json.mkObj [("opener", opener.code), ("picks", toJson picks)])
        (gameJson (runPicks (begin_ opener) picks)))
  return out

/-- Moves after which nothing can be taken, and that repeat no position a third time (or repeat on purpose). -/
def quietPicks (repeats : Bool) : Nat → Play → List Nat
  | 0, _ => []
  | n + 1, g =>
    let good (w : Way) := match advance g w with
      | some next => next.position.captures.isEmpty && (repeats || next.recent.count next.position < 2) &&
          w.taken.isEmpty
      | none => false
    let k := ((moves g).findIdx? good).getD 0
    k :: quietPicks repeats n (runPicks g [k])

/-- Kings alone: the third time of a position, and forty quiet moves. No undo, because the start is not the opening. -/
def endCases : Array Json := Id.run do
  let mut out := #[]
  let base : List Position := [⟨[62], [1], [1, 62], .player⟩, ⟨[1], [62], [1, 62], .phone⟩,
      ⟨[58, 62], [1], [1, 58, 62], .player⟩,
    ⟨[44, 62], [1], [1, 62], .player⟩, ⟨[62], [1, 3], [1, 3, 62], .player⟩]
  for p in base do
    let g : Play := ⟨p.turn, p, [], [p]⟩
    for long in [quietPicks false 44 g, quietPicks true 44 g, List.replicate 44 0, (List.range 44).map (· * 7)] do
      for n in [1, 7, 8, 9, 38, 39, 40, 41, 44] do
        let picks := long.take n
        let g := runPicks g picks
        out := out.push (vector (Json.mkObj [("start", positionJson p), ("picks", toJson picks)])
          (Json.mkObj [("position", positionJson g.position), ("played", g.log.length), ("recent", g.recent.length),
            ("result", toJson ((result g).map Result.code))]))
  return out

/-- Nobody opened before, and each side after the other. -/
def openerCases : Array Json := #[none, some .player, some .phone].map fun last =>
  vector (Json.mkObj [("last", toJson (last.map Side.code))]) (toJson (nextOpener last).code)

def vectors : List Vectors := [
  ⟨"fis4/checkers-opener", ["B-BR-GAME-42"], openerCases⟩,
  ⟨"fis4/checkers-ways", ["B-BR-GAME-40"], moveCases⟩,
  ⟨"fis4/checkers-game", ["B-BR-GAME-02", "B-BR-GAME-40", "B-BR-GAME-41", "B-BR-GAME-42"], gameCases⟩,
  ⟨"fis4/checkers-end", ["B-BR-GAME-41"], endCases⟩]

end Abastevo.Fis4GameCheckers

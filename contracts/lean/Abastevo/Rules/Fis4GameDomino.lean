import Abastevo.Rules.Fis4GameCore

/-! Dominó (`docs/android/games.md`, B-BR-GAME-50 and 51). -/

namespace Abastevo.Fis4GameDomino

open Lean Fis4GameCore

inductive Side | player | phone
  deriving DecidableEq, Repr
def Side.other : Side → Side | player => phone | phone => player
def Side.code : Side → String | player => "PLAYER" | phone => "PHONE"

/-- The smaller number first. -/
structure Tile where
  a : Nat
  b : Nat
  deriving DecidableEq, Repr

namespace Tile
def pips (t : Tile) : Nat := t.a + t.b
def has (t : Tile) (n : Nat) : Bool := t.a = n || t.b = n
def other (t : Tile) (n : Nat) : Nat := if t.a = n then t.b else t.a
/-- The order of the tiles that may open a match: any double first, then the heavier tile. -/
def opening (t : Tile) : Nat := (if t.a = t.b then 1000 else 0) + 10 * t.pips + t.b
end Tile

def allTiles : List Tile := (List.range 7).flatMap fun a => (List.range (7 - a)).map fun k => ⟨a, a + k⟩

/-- A tile on the table, as the line reads from the left end to the right end. -/
def tileOf (link : Nat × Nat) : Tile := ⟨min link.1 link.2, max link.1 link.2⟩

structure Outcome where
  /-- `none` is a tie. -/
  winner : Option Side
  points : Nat
  blocked : Bool
  deriving DecidableEq, Repr

structure State where
  player : List Tile
  phone : List Tile
  playerPoints : Nat
  phonePoints : Nat
  pile : List Tile
  turn : Side
  opener : Side
  /-- The only tile that may open the first round of a match. -/
  openingTile : Option Tile
  rounds : Nat
  random : BitVec 32
  chain : List (Nat × Nat)
  outcome : Option Outcome
  deriving Repr

namespace State
def hand (g : State) : Side → List Tile | .player => g.player | .phone => g.phone
def withHand (g : State) (s : Side) (h : List Tile) : State :=
  match s with | .player => { g with player := h } | .phone => { g with phone := h }
def ends (g : State) : List Nat :=
  match g.chain.head?, g.chain.getLast? with | some l, some r => [l.1, r.2] | _, _ => []
def total (h : List Tile) : Nat := (h.map Tile.pips).sum
end State

inductive End | left | right
  deriving DecidableEq, Repr

open State

/-- Where a tile fits. The tile that opens a round lies to the right. -/
def endsFor (g : State) (t : Tile) : List End :=
  if g.openingTile.any (· ≠ t) then []
  else match g.chain.head?, g.chain.getLast? with
    | some l, some r => (if t.has l.1 then [.left] else []) ++ (if t.has r.2 then [.right] else [])
    | _, _ => [.right]

def playable (g : State) (t : Tile) : List End :=
  if g.outcome = none ∧ t ∈ g.hand g.turn then endsFor g t else []

def stuck (g : State) : Bool := g.outcome = none && (g.hand g.turn).all fun t => (endsFor g t).isEmpty
def canDraw (g : State) : Bool := stuck g && !g.pile.isEmpty
def canPass (g : State) : Bool := stuck g && g.pile.isEmpty

def link (g : State) (t : Tile) (e : End) : List (Nat × Nat) :=
  match g.chain.head?, g.chain.getLast? with
  | some l, some r => match e with
    | .left => (t.other l.1, l.1) :: g.chain
    | .right => g.chain ++ [(r.2, t.other r.2)]
  | _, _ => [(t.a, t.b)]

/-- Nobody can play: all seven tiles of every open number are on the table. -/
def closed (g : State) : Bool := g.ends.all fun n => 7 ≤ g.chain.countP fun l => (tileOf l).has n

def winnerOf (g : State) : Option Side :=
  if g.player = [] then some .player else if g.phone = [] then some .phone
  else if total g.player = total g.phone then none
  else if total g.player < total g.phone then some .player else some .phone

/-- The difference of the two hands. With an empty hand it is all that is left in the other. -/
def difference (g : State) : Nat := (total g.player - total g.phone) + (total g.phone - total g.player)

/-- `DominoGame.counted`. -/
def counted (g : State) : State :=
  if g.player = [] ∨ g.phone = [] ∨ closed g = true then
    let w := winnerOf g
    { g with
      playerPoints := g.playerPoints + if w = some .player then difference g else 0
      phonePoints := g.phonePoints + if w = some .phone then difference g else 0
      rounds := g.rounds + 1
      outcome := some ⟨w, difference g, !(g.player.isEmpty || g.phone.isEmpty)⟩ }
  else g

inductive Action | play (t : Tile) (e : End) | draw | pass
  deriving DecidableEq, Repr

def laid (g : State) (t : Tile) (e : End) : State :=
  { g.withHand g.turn ((g.hand g.turn).erase t) with chain := link g t e, openingTile := none, turn := g.turn.other }

def act (g : State) : Action → Option State
  | .play t e => if e ∈ playable g t then some (counted (laid g t e)) else none
  | .draw => match g.pile with
    | next :: rest => if canDraw g then some { g.withHand g.turn (g.hand g.turn ++ [next]) with pile := rest } else none
    | [] => none
  | .pass => if canPass g then some { g with turn := g.turn.other } else none

def goal : Nat := 100
def matchWinner (g : State) : Option Side :=
  if goal ≤ g.playerPoints then some .player else if goal ≤ g.phonePoints then some .phone else none

/-- The best of the tiles in the order `opening`; the first one wins a tie. -/
def highest : List Tile → Option Tile
  | [] => none
  | t :: rest => some (rest.foldl (fun best next => if best.opening < next.opening then next else best) t)

/-- Player, phone, pile. Without an opener it is the holder of the opening tile. -/
def deal (random : BitVec 32) (opener : Option Side) (playerPoints phonePoints rounds : Nat) : State :=
  let r := shuffled random allTiles
  let player := r.1.take 7
  let phone := (r.1.drop 7).take 7
  let tile := match opener with | none => highest (player ++ phone) | some _ => none
  let side := opener.getD (if tile.any (player.contains ·) then .player else .phone)
  ⟨player, phone, playerPoints, phonePoints, r.1.drop 14, side, side, tile, rounds, r.2, [], none⟩

def begin_ (seed : BitVec 32) : State := deal (start seed) none 0 0 0

/-- The winner of a round opens the next one; after a tie the same side opens again. -/
def nextRound (g : State) : Option State :=
  match g.outcome with
  | none => none
  | some o =>
    if (matchWinner g).isSome then none
    else some (deal g.random (some (o.winner.getD g.opener)) g.playerPoints g.phonePoints g.rounds)

/-! ### B-BR-GAME-50 -/

/-- Double six: 28 different tiles, seven of each number. -/
@[rule "B-BR-GAME-50"]
theorem double_six_has_28_tiles : allTiles.length = 28 ∧ allTiles.Nodup ∧
    (∀ t ∈ allTiles, t.a ≤ t.b ∧ t.b ≤ 6) ∧ ∀ n < 7, allTiles.countP (·.has n) = 7 := by decide +kernel

/-- Every tile of the set: two hands, the pile and the table. -/
def everything (g : State) : List Tile := g.player ++ g.phone ++ g.pile ++ g.chain.map tileOf

/-- Seven tiles each, fourteen in the pile, and together they are the whole set. -/
@[rule "B-BR-GAME-50"]
theorem seven_each_and_fourteen_in_the_pile (random : BitVec 32) (opener : Option Side) (p q r : Nat) :
    let g := deal random opener p q r
    g.player.length = 7 ∧ g.phone.length = 7 ∧ g.pile.length = 14 ∧ (everything g).Perm allTiles := by
  have perm := shuffle_keeps_every_item_once random allTiles
  have len : (shuffled random allTiles).1.length = 28 := perm.length_eq.trans double_six_has_28_tiles.1
  simp only [deal, everything]
  refine ⟨by simp [len], by simp [len], by simp [len], ?_⟩
  have e : List.take 7 (shuffled random allTiles).1 ++ List.take 7 (List.drop 7 (shuffled random allTiles).1) ++
      List.drop 14 (shuffled random allTiles).1 = (shuffled random allTiles).1 := by
    have : List.drop 14 (shuffled random allTiles).1 = List.drop 7 (List.drop 7 (shuffled random allTiles).1) := by simp
    rw [this, List.append_assoc, List.take_append_drop, List.take_append_drop]
  rw [e]; simpa using perm

/-- A double opens before any other tile, a higher double before a lower one, and without a double the heavier tile. -/
@[rule "B-BR-GAME-50"]
theorem the_order_of_the_opening_tiles : ∀ x ∈ allTiles, ∀ y ∈ allTiles,
    (x.a = x.b → y.a ≠ y.b → y.opening < x.opening) ∧
    (x.a = x.b → y.a = y.b → y.a < x.a → y.opening < x.opening) ∧
    (x.a ≠ x.b → y.a ≠ y.b → y.pips < x.pips → y.opening < x.opening) ∧
    (x.opening = y.opening → x = y) := by decide +kernel

theorem highest_is_highest (hand : List Tile) (t : Tile) (h : highest hand = some t) :
    t ∈ hand ∧ ∀ x ∈ hand, x.opening ≤ t.opening := by
  cases hand with
  | nil => simp [highest] at h
  | cons first rest =>
    simp only [highest, Option.some.injEq] at h
    have key (rest : List Tile) (first t : Tile)
        (h : rest.foldl (fun best next => if best.opening < next.opening then next else best) first = t) :
        t ∈ first :: rest ∧ ∀ x ∈ first :: rest, x.opening ≤ t.opening := by
      induction rest generalizing first with
      | nil => simp at h; subst h; simp
      | cons y rest ih =>
        rw [List.foldl_cons] at h
        obtain ⟨m, o⟩ := ih _ h
        have top := o _ (List.mem_cons_self ..)
        by_cases c : first.opening < y.opening <;> simp only [c, ↓reduceIte, List.mem_cons] at m o top <;>
          refine ⟨by simp only [List.mem_cons]; rcases m with m | m <;> simp [m], fun x hx => ?_⟩ <;>
          rcases List.mem_cons.mp hx with e | hx
        · rw [e]; omega
        · rcases List.mem_cons.mp hx with e | hx
          · rw [e]; omega
          · exact o x (.inr hx)
        · rw [e]; omega
        · rcases List.mem_cons.mp hx with e | hx
          · rw [e]; omega
          · exact o x (.inr hx)
    exact key rest first t h

/-- The first round of a match opens with the best tile of the two hands, by the side that holds it. -/
@[rule "B-BR-GAME-50"]
theorem the_first_round_opens_with_the_best_tile (seed : BitVec 32) :
    let g := begin_ seed
    ∃ t, g.openingTile = some t ∧ t ∈ g.hand g.turn ∧ (∀ x ∈ g.player ++ g.phone, x.opening ≤ t.opening) ∧
      g.turn = g.opener := by
  have len := seven_each_and_fourteen_in_the_pile (start seed) none 0 0 0
  simp only [begin_] at *
  simp only [deal] at *
  generalize e1 : List.take 7 (shuffled (start seed) allTiles).1 = mine at *
  generalize e2 : List.take 7 (List.drop 7 (shuffled (start seed) allTiles).1) = theirs at *
  cases h : highest (mine ++ theirs) with
  | none =>
    cases mine with
    | nil => simp at len
    | cons _ _ => simp [highest] at h
  | some t =>
    have ⟨m, o⟩ := highest_is_highest _ t h
    refine ⟨t, rfl, ?_, o, by first | rfl | trivial⟩
    by_cases c : t ∈ mine
    · simp [hand, c]
    · have : t ∈ theirs := by simpa [c] using m
      simp [hand, c, this]

/-- The winner opens the next round with any tile; after a tie the same side opens again. -/
@[rule "B-BR-GAME-50" "B-BR-GAME-51"]
theorem who_opens_the_next_round (g n : State) (o : Outcome) (h : g.outcome = some o) (r : nextRound g = some n) :
    n.opener = o.winner.getD g.opener ∧ n.turn = n.opener ∧ n.openingTile = none ∧
      n.playerPoints = g.playerPoints ∧ n.phonePoints = g.phonePoints := by
  simp only [nextRound, h] at r; split at r
  · contradiction
  · injection r with r; subst r; simp [deal]

/-- While a round is open the side with the turn has exactly one kind of action: it plays when a tile fits, draws when
none fits and the pile has tiles, and passes only with an empty pile. -/
@[rule "B-BR-GAME-50"]
theorem one_kind_of_action (g : State) (h : g.outcome = none) :
    (canDraw g = true ↔ (∀ t ∈ g.hand g.turn, playable g t = []) ∧ g.pile ≠ []) ∧
      (canPass g = true ↔ (∀ t ∈ g.hand g.turn, playable g t = []) ∧ g.pile = []) := by
  have s : stuck g = true ↔ ∀ t ∈ g.hand g.turn, playable g t = [] := by
    simp only [stuck, h, decide_true, Bool.true_and, List.all_eq_true, List.isEmpty_iff, playable, true_and]
    constructor
    · intro a t m; simp [m, a t m]
    · intro a t m; have := a t m; simpa [m] using this
  simp only [canDraw, canPass, Bool.and_eq_true, s, Bool.not_eq_true', List.isEmpty_iff]
  cases g.pile <;> simp

/-- A tile fits only at an open number (or on the empty table), and what the rules forbid changes nothing. -/
@[rule "B-BR-GAME-50" "B-BR-GAME-02"]
theorem a_tile_must_fit (g n : State) (t : Tile) (e : End) (h : act g (.play t e) = some n) :
    g.outcome = none ∧ t ∈ g.hand g.turn ∧ (g.openingTile = none ∨ g.openingTile = some t) ∧
      (g.chain = [] ∨ ∃ x ∈ g.ends, t.has x = true) := by
  have m : e ∈ playable g t := by
    by_cases m : e ∈ playable g t
    · exact m
    · simp [act, m] at h
  simp only [playable] at m; split at m
  · rename_i c
    refine ⟨c.1, c.2, ?_, ?_⟩
    · simp only [endsFor] at m; split at m
      · simp at m
      · rename_i o; cases q : g.openingTile with
        | none => exact .inl rfl
        | some x => right; simp [q] at o; rw [o]
    · simp only [endsFor] at m; split at m
      · simp at m
      · cases q : g.chain with
        | nil => exact .inl rfl
        | cons l rest =>
          right
          simp only [ends, q, List.head?_cons] at m ⊢
          cases w : (l :: rest).getLast? with
          | none => simp at w
          | some r =>
            simp only [w] at m
            rcases List.mem_append.mp m with m | m <;> split at m <;> rename_i c2
            · exact ⟨l.1, by simp, c2⟩
            · simp at m
            · exact ⟨r.2, by simp, c2⟩
            · simp at m
  · simp at m

/-- Neighbours on the table show the same number. -/
def Matches : List (Nat × Nat) → Prop
  | x :: y :: rest => x.2 = y.1 ∧ Matches (y :: rest)
  | _ => True

theorem matches_before (x : Nat × Nat) (v : List (Nat × Nat)) (h : Matches v)
    (e : ∀ y, v.head? = some y → x.2 = y.1) : Matches (x :: v) := by
  cases v with
  | nil => trivial
  | cons y rest => exact ⟨e y rfl, h⟩

theorem matches_behind (v : List (Nat × Nat)) (x : Nat × Nat) (h : Matches v)
    (e : ∀ y, v.getLast? = some y → y.2 = x.1) : Matches (v ++ [x]) := by
  induction v with
  | nil => trivial
  | cons y rest ih =>
    cases rest with
    | nil => exact ⟨e y rfl, trivial⟩
    | cons z rest => exact ⟨h.1, ih h.2 fun w hw => e w (by simpa using hw)⟩

theorem laid_matches (g : State) (t : Tile) (e : End) (h : Matches g.chain) : Matches (laid g t e).chain := by
  have c : (laid g t e).chain = link g t e := by cases g.turn <;> rfl
  rw [c]
  simp only [link]; split
  · rename_i l r hl hr
    cases e with
    | left => exact matches_before _ _ h fun y hy => by rw [hl] at hy; injection hy with hy; subst hy; rfl
    | right => exact matches_behind _ _ h fun y hy => by rw [hr] at hy; injection hy with hy; subst hy; rfl
  · trivial

theorem counted_same (g : State) : (counted g).chain = g.chain ∧ (counted g).player = g.player ∧
    (counted g).phone = g.phone ∧ (counted g).pile = g.pile := by
  simp only [counted]; split <;> exact ⟨rfl, rfl, rfl, rfl⟩

/-- The line of play always matches, whatever is played, drawn or passed. -/
@[rule "B-BR-GAME-50"]
theorem the_line_always_matches (g n : State) (a : Action) (h : Matches g.chain) (r : act g a = some n) :
    Matches n.chain := by
  cases a with
  | play t e =>
    simp only [act] at r; split at r
    · injection r with r; subst r; rw [(counted_same _).1]; exact laid_matches g t e h
    · contradiction
  | draw =>
    simp only [act] at r; split at r
    · split at r
      · injection r with r; subst r; cases g.turn <;> exact h
      · contradiction
    · contradiction
  | pass =>
    simp only [act] at r; split at r
    · injection r with r; subst r; exact h
    · contradiction

theorem tile_of_link (t : Tile) (n : Nat) (o : t.a ≤ t.b) (h : t.has n = true) :
    tileOf (t.other n, n) = t ∧ tileOf (n, t.other n) = t := by
  obtain ⟨a, b⟩ := t
  simp only [Tile.has, Bool.or_eq_true, decide_eq_true_eq, tileOf, Tile.other, Tile.mk.injEq] at *
  split <;> omega

/-- No tile appears or is lost: hands, pile and table are always the whole set. -/
@[rule "B-BR-GAME-50"]
theorem no_tile_is_lost (g n : State) (a : Action) (h : (everything g).Perm allTiles) (r : act g a = some n) :
    (everything n).Perm allTiles := by
  refine List.Perm.trans ?_ h
  rw [List.perm_iff_count]; intro x
  cases a with
  | play t e =>
    simp only [act] at r; split at r
    · rename_i m
      injection r with r; subst r
      have fit := a_tile_must_fit g (counted (laid g t e)) t e (by simp [act, m])
      have own : t ∈ g.hand g.turn := fit.2.1
      have inSet : t ∈ allTiles := h.mem_iff.mp (by
        cases q : g.turn <;> simp only [q, hand] at own <;> simp [everything, own])
      have order := (double_six_has_28_tiles.2.2.1 t inSet).1
      have table : ((link g t e).map tileOf).count x = (g.chain.map tileOf).count x + [t].count x := by
        simp only [playable] at m; split at m
        · simp only [endsFor] at m; split at m
          · simp at m
          · simp only [link]
            split at m
            · rename_i l r hl hr
              rcases List.mem_append.mp m with m | m <;> split at m <;> rename_i c <;> simp at m <;> subst m
              · simp only [List.map_cons, (tile_of_link t l.1 order c).1, List.count_cons, List.count_nil]; omega
              · simp only [List.map_append, List.map_cons, List.map_nil, (tile_of_link t r.2 order c).2,
                  List.count_append]
            · rename_i none_
              have empty : g.chain = [] := by
                cases q : g.chain with
                | nil => rfl
                | cons l rest =>
                  cases w : (l :: rest).getLast? with
                  | none => simp at w
                  | some r => exact absurd w (by simpa [q] using none_ l r (by simp [q]))
              have self : tileOf (t.a, t.b) = t := by
                obtain ⟨a, b⟩ := t; simp only [tileOf, Tile.mk.injEq] at *; omega
              simp [empty, self]
        · simp at m
      have took : ((g.hand g.turn).erase t).count x + [t].count x = (g.hand g.turn).count x := by
        have := (List.perm_cons_erase own).count_eq x
        rw [this]; simp only [List.count_cons, List.count_nil]; omega
      obtain ⟨c1, c2, c3, c4⟩ := counted_same (laid g t e)
      simp only [everything, c1, c2, c3, c4, List.count_append]
      cases q : g.turn <;> simp only [q, hand] at took <;>
        simp only [laid, q, withHand, hand] <;> omega
    · contradiction
  | draw =>
    simp only [act] at r; split at r
    · rename_i next rest q
      split at r
      · injection r with r; subst r
        cases p : g.turn <;> simp [everything, withHand, hand, q, List.count_append, List.count_cons] <;> omega
      · contradiction
    · contradiction
  | pass =>
    simp only [act] at r; split at r
    · injection r with r; subst r; simp [everything]
    · contradiction

/-! ### B-BR-GAME-51 -/

/-- An empty hand wins all that is left in the other hand. -/
@[rule "B-BR-GAME-51"]
theorem an_empty_hand_wins_the_other_hand (g : State) (h : g.player = []) :
    (counted g).outcome = some ⟨some .player, total g.phone, false⟩ ∧
      (counted g).playerPoints = g.playerPoints + total g.phone ∧ (counted g).phonePoints = g.phonePoints := by
  simp [counted, h, winnerOf, difference, total]

@[rule "B-BR-GAME-51"]
theorem an_empty_hand_of_the_phone_wins_too (g : State) (h : g.phone = []) (p : g.player ≠ []) :
    (counted g).outcome = some ⟨some .phone, total g.player, false⟩ ∧
      (counted g).phonePoints = g.phonePoints + total g.player ∧ (counted g).playerPoints = g.playerPoints := by
  simp [counted, h, p, winnerOf, difference, total]

/-- In a blocked round the hand with fewer points gets the difference, and a tie gives nothing. -/
@[rule "B-BR-GAME-51"]
theorem a_blocked_round_gives_the_difference (g : State) (p : g.player ≠ []) (q : g.phone ≠ []) (c : closed g = true) :
    (total g.player < total g.phone → (counted g).playerPoints = g.playerPoints + (total g.phone - total g.player) ∧
      (counted g).phonePoints = g.phonePoints) ∧
    (total g.phone < total g.player → (counted g).phonePoints = g.phonePoints + (total g.player - total g.phone) ∧
      (counted g).playerPoints = g.playerPoints) ∧
    (total g.player = total g.phone → (counted g).playerPoints = g.playerPoints ∧
        (counted g).phonePoints = g.phonePoints ∧
      (counted g).outcome = some ⟨none, 0, true⟩) := by
  refine ⟨fun h => ?_, fun h => ?_, fun h => ?_⟩
  · have a : ¬total g.player = total g.phone := by omega
    simp [counted, p, q, c, winnerOf, a, h, difference]; omega
  · have a : ¬total g.player = total g.phone := by omega
    have b : ¬total g.player < total g.phone := by omega
    simp [counted, p, q, c, winnerOf, a, b, difference]; omega
  · simp [counted, p, q, c, winnerOf, h, difference]

/-- The round is closed by numbers only when really nobody can play: no hand and no tile of the pile has them. -/
@[rule "B-BR-GAME-51"]
theorem a_closed_round_has_no_tile_left_to_play (g : State) (h : (everything g).Perm allTiles) (c : closed g = true)
    (n : Nat) (small : n < 7) (open_ : n ∈ g.ends) (t : Tile) (left : t ∈ g.player ++ g.phone ++ g.pile) :
    t.has n = false := by
  have seven := double_six_has_28_tiles.2.2.2 n small
  rw [← h.countP_eq] at seven
  simp only [closed, List.all_eq_true, decide_eq_true_eq] at c
  have table := c n open_
  simp only [everything] at seven
  rw [List.countP_append, List.countP_map] at seven
  have zero : (g.player ++ g.phone ++ g.pile).countP (·.has n) = 0 := by
    have : (g.chain.countP ((fun t : Tile => t.has n) ∘ tileOf)) = g.chain.countP fun l => (tileOf l).has n := rfl
    omega
  have := List.countP_eq_zero.mp zero t left
  simpa using this

/-- The first to reach 100 wins, and then no other round is dealt. -/
@[rule "B-BR-GAME-51"]
theorem the_match_ends_at_one_hundred (g : State) :
    (matchWinner g = none ↔ g.playerPoints < 100 ∧ g.phonePoints < 100) ∧
      (matchWinner g ≠ none → nextRound g = none) := by
  constructor
  · by_cases a : 100 ≤ g.playerPoints <;> by_cases b : 100 ≤ g.phonePoints <;> simp [matchWinner, goal, a, b] <;> omega
  · intro h
    have : (matchWinner g).isSome = true := by cases q : matchWinner g <;> simp_all
    simp only [nextRound]; split <;> simp [this]

/-! ### Cases -/

def tileText (t : Tile) : String := s!"{t.a}{t.b}"
def endCode : End → String | .left => "L" | .right => "R"

/-- What the rules allow now, in the order of the hand. -/
def allowed (g : State) : List Action :=
  (g.hand g.turn).flatMap (fun t => (playable g t).map (.play t ·)) ++ (if canDraw g then [.draw] else []) ++
    (if canPass g then [.pass] else [])

def anyAction (k : Nat) : Action :=
  if k % 58 = 56 then .draw else if k % 58 = 57 then .pass
  else .play (allTiles.getD (k % 58 / 2) ⟨0, 0⟩) (if k % 2 = 0 then .left else .right)

/-- A pick is an allowed action by its number, or, when it is a multiple of 5, any action at all. -/
def pick (r : State × Nat) (k : Nat) : State × Nat :=
  let (g, no) := r
  if g.outcome.isSome then match nextRound g with | some n => (n, no) | none => (g, no + 1)
  else
    let a := if k % 5 = 0 then anyAction (k / 5) else (allowed g).getD (k % (allowed g).length) .pass
    match act g a with | some n => (n, no) | none => (g, no + 1)

def answer (r : State × Nat) : Json :=
  let g := r.1
  Json.mkObj [("player", toJson (g.player.map tileText)), ("phone", toJson (g.phone.map tileText)),
    ("pile", toJson (g.pile.map tileText)), ("chain", toJson (g.chain.map fun l => s!"{l.1}{l.2}")),
    ("points", toJson [g.playerPoints, g.phonePoints]), ("turn", g.turn.code), ("opener", g.opener.code),
    ("opening", toJson (g.openingTile.map tileText)), ("rounds", g.rounds),
    ("result", match g.outcome with
      | none => Json.null
      | some o => Json.mkObj [("winner", toJson (o.winner.map Side.code)), ("points", o.points),
          ("blocked", o.blocked)]),
    ("match", toJson ((matchWinner g).map Side.code)), ("refused", r.2)]

def gameCases : Array Json := Id.run do
  let mut out := #[]
  for seed in seeds ++ [5, 6, 8, 9, 10, 11] do
    let picks := drawsOf (List.replicate 700 100000) (start (BitVec.ofNat 32 (seed + 99)))
    let mut r := (begin_ (BitVec.ofNat 32 seed), 0)
    let mut round := none
    let mut at_ : Nat := 0
    out := out.push (vector (Json.mkObj [("seed", seed), ("count", (0 : Nat))]) (answer r))
    for k in picks do
      let before := r.1.outcome
      r := pick r k
      at_ := at_ + 1
      -- one case in the middle of the first rounds, one at the end of each round
      if at_ = 9 || at_ = 21 || (before.isNone && r.1.outcome.isSome && round != some r.1.rounds) then
        round := some r.1.rounds
        out := out.push (vector (Json.mkObj [("seed", seed), ("count", at_)]) (answer r))
    out := out.push (vector (Json.mkObj [("seed", seed), ("count", at_)]) (answer r))
  -- ties are rare: look for three, and take the deal after each one too
  let mut ties := 0
  for seed in List.range 900 do
    if ties < 3 then
      let mut r := (begin_ (BitVec.ofNat 32 seed), 0)
      let mut at_ : Nat := 0
      for k in drawsOf (List.replicate 120 100000) (start (BitVec.ofNat 32 (seed + 99))) do
        r := pick r k
        at_ := at_ + 1
        if r.1.outcome.any (·.winner.isNone) then
          ties := ties + 1
          out := out.push (vector (Json.mkObj [("seed", seed), ("count", at_)]) (answer r))
          out := out.push (vector (Json.mkObj [("seed", seed), ("count", (at_ + 1 : Nat))]) (answer (pick r 1)))
          break
  return out

def vectors : List Vectors := [⟨"fis4/domino-game", ["B-BR-GAME-02", "B-BR-GAME-50", "B-BR-GAME-51"], gameCases⟩]

end Abastevo.Fis4GameDomino

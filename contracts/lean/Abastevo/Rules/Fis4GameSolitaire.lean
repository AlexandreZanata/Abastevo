import Abastevo.Rules.Fis4GameCore

/-! Paciência (`docs/android/games.md`, B-BR-GAME-30 to 32). A card is 0 to 51: ace to king of spades, hearts,
diamonds and clubs. -/

namespace Abastevo.Fis4GameSolitaire

open Lean Fis4GameCore

def suit (card : Nat) : Nat := card / 13
/-- 1 for the ace, 13 for the king. -/
def rank (card : Nat) : Nat := card % 13 + 1
def isRed (s : Nat) : Bool := s = 1 || s = 2
/-- One lower and of the other colour. -/
def fits (card onto : Nat) : Bool := rank card + 1 = rank onto && isRed (suit card) != isRed (suit onto)

inductive Place | stock | waste | pile (i : Nat) | column (i : Nat)
  deriving DecidableEq, Repr

inductive Action | draw | move (origin : Place) (count : Nat) (target : Place)
  deriving DecidableEq, Repr

/-- Both lists start with the card that lies deepest. -/
structure Column where
  closed : List Nat
  opened : List Nat
  deriving DecidableEq, Repr

structure Board where
  columns : List Column
  /-- The last card is the next one to turn. -/
  stock : List Nat
  waste : List Nat
  /-- How many cards each suit pile has. -/
  piles : List Nat
  points : Int
  deriving DecidableEq, Repr

namespace Board

/-- The cards that a player can take. -/
def cardsAt (b : Board) : Place → List Nat
  | .stock => []
  | .waste => b.waste.getLast?.toList
  | .pile i => if 0 < b.piles.getD i 0 then [i * 13 + b.piles.getD i 0 - 1] else []
  | .column i => ((b.columns[i]?).map (·.opened)).getD []

def goesUp (b : Board) (card : Nat) : Bool := rank card = b.piles.getD (suit card) 0 + 1

def receives (card : Nat) (c : Column) : Bool :=
  match c.opened.getLast? with
  | none => rank card = 13
  | some last => fits card last

def columnsFor (b : Board) (card : Nat) : List Nat :=
  (List.range b.columns.length).filter fun i => (b.columns[i]?).any (receives card)

/-- The card that goes first, with all that lie on it. -/
def leads (b : Board) (origin : Place) (count : Nat) : Option Nat :=
  if count = 0 then none else
    if (b.cardsAt origin).length < count then none else (b.cardsAt origin)[(b.cardsAt origin).length - count]?

/-- Where the rules let a card or run go: its suit pile, then the columns from the left. -/
def targets (b : Board) (origin : Place) (count : Nat) : List Place :=
  match b.leads origin count with
  | none => []
  | some card => (if count = 1 && b.goesUp card then [.pile (suit card)] else []) ++ (b.columnsFor card).map .column

def opens (c : Column) (count : Nat) : Bool := c.opened.length = count && !c.closed.isEmpty

/-- What stays in a column when cards leave it: a closed card opens when no open one is left. -/
def leave (count : Nat) (c : Column) : Column :=
  if opens c count then ⟨c.closed.dropLast, c.closed.getLast?.toList⟩
  else ⟨c.closed, c.opened.take (c.opened.length - count)⟩

def removed (b : Board) (count : Nat) : Place → Board
  | .column i =>
    { b with
      columns := b.columns.modify i (leave count)
      points := b.points + if (b.columns[i]?).any (opens · count) then 5 else 0 }
  | .pile i => { b with piles := b.piles.modify i (· - 1), points := b.points - 10 }
  | .waste => { b with waste := b.waste.dropLast }
  | .stock => b

def added (b : Board) (origin : Place) (run : List Nat) : Place → Board
  | .column i =>
    { b with
      columns := b.columns.modify i fun c => { c with opened := c.opened ++ run }
      points := b.points + if origin = .waste then 5 else 0 }
  | .pile i => { b with piles := b.piles.modify i (· + 1), points := b.points + 10 }
  | _ => b

/-- `SolitaireBoard.play`. A forbidden action is `none`. -/
def play (b : Board) : Action → Option Board
  | .draw =>
    match b.stock.getLast? with
    | some card => some { b with stock := b.stock.dropLast, waste := b.waste ++ [card] }
    | none => if b.waste = [] then none else some { b with stock := b.waste.reverse, waste := [] }
  | .move origin count target =>
    if target ∈ b.targets origin count then
      some ((b.removed count origin).added origin
        ((b.cardsAt origin).drop ((b.cardsAt origin).length - count)) target)
    else none

/-- `SolitaireBoard.best`: what one touch does. -/
def best (b : Board) (origin : Place) (count : Nat) : Option Action :=
  let empties := match origin with
    | .column i => (b.columns[i]?).any fun c => c.closed.isEmpty && c.opened.length = count
    | _ => false
  ((b.targets origin count).find? fun target => match target with
    | .column i => !empties || (b.columns[i]?).any fun c => !c.opened.isEmpty
    | _ => true).map (.move origin count ·)

def canFinish (b : Board) : Bool := b.piles.any (· ≠ 13) && b.columns.all (·.closed.isEmpty)

/-- `SolitaireBoard.finishStep`: the lowest card that goes up, or one card more from the pile. -/
def finishStep (b : Board) : Action :=
  let places := (List.range b.columns.length).map Place.column ++ [.waste]
  let ups := places.filterMap fun p => (b.cardsAt p).getLast?.bind fun card => if b.goesUp card then
    some (p, card) else none
  match ups with
  | [] => .draw
  | first :: rest =>
    let low := rest.foldl (fun best next => if rank next.2 < rank best.2 then next else best) first
    .move low.1 1 (.pile (suit low.2))

end Board

open Board

/-- Row by row from the left, the last card of each column open. The rest is the stock. -/
def deal (deck : List Nat) : Board :=
  let column (i : Nat) : List Nat := (List.range (i + 1)).map fun r => deck.getD (r * 7 - r * (r - 1) / 2 + (i - r)) 0
  ⟨(List.range 7).map fun i => ⟨(column i).dropLast, (column i).getLast?.toList⟩, deck.drop 28, [], [0, 0, 0, 0], 0⟩

/-! ### B-BR-GAME-30 -/

theorem target_column (b : Board) (origin : Place) (count i : Nat) (h : .column i ∈ b.targets origin count) :
    ∃ card c, b.leads origin count = some card ∧ b.columns[i]? = some c ∧ receives card c = true := by
  simp only [targets] at h; split at h
  · simp at h
  · rename_i card e
    refine ⟨card, ?_⟩
    have m : i ∈ b.columnsFor card := by
      rcases List.mem_append.mp h with m | m
      · split at m <;> simp at m
      · simpa using m
    simp only [columnsFor, List.mem_filter, Option.any_eq_true] at m
    obtain ⟨_, c, q, r⟩ := m
    exact ⟨c, e, q, r⟩

/-- Kings go to empty columns, and only kings; elsewhere a card or run goes on a card one higher of the other colour. -/
@[rule "B-BR-GAME-30"]
theorem what_a_column_receives (b n : Board) (origin : Place) (count i : Nat)
    (h : b.play (.move origin count (.column i)) = some n) :
    ∃ card c, b.leads origin count = some card ∧ b.columns[i]? = some c ∧
      ((c.opened = [] ∧ rank card = 13) ∨
        ∃ last, c.opened.getLast? = some last ∧ rank card + 1 = rank last ∧ isRed (suit card) ≠ isRed (suit last)) := by
  have m : Place.column i ∈ b.targets origin count := by
    by_cases m : Place.column i ∈ b.targets origin count
    · exact m
    · simp [play, m] at h
  obtain ⟨card, c, e, q, r⟩ := target_column b origin count i m
  refine ⟨card, c, e, q, ?_⟩
  simp only [receives] at r; split at r
  · rename_i none_; exact .inl ⟨List.getLast?_eq_none_iff.mp none_, by simpa using r⟩
  · rename_i last some_; exact .inr ⟨last, some_, by simpa [fits] using r⟩

/-- A run of open cards moves together, in its order. -/
@[rule "B-BR-GAME-30"]
theorem a_run_moves_together (b n : Board) (i j count : Nat) (ne : i ≠ j) (c d : Column) (hc : b.columns[i]? = some c)
    (hd : b.columns[j]? = some d) (h : b.play (.move (.column i) count (.column j)) = some n) :
    n.columns[j]? = some { d with opened := d.opened ++ c.opened.drop (c.opened.length - count) } ∧
      n.columns[i]? = some (leave count c) := by
  simp only [play] at h; split at h
  · injection h with h; subst h
    simp only [removed, added, cardsAt, hc, List.getElem?_modify, ne, Ne.symm ne, ↓reduceIte, hd, Option.map_some,
      Option.getD_some]
    exact ⟨rfl, rfl⟩
  · contradiction

/-- A card may come back from its suit pile to a column. -/
@[rule "B-BR-GAME-30"]
theorem a_card_comes_back_from_its_pile (b : Board) (s i : Nat) (c : Column) (p : 0 < b.piles.getD s 0)
    (hc : b.columns[i]? = some c) (r : receives (s * 13 + b.piles.getD s 0 - 1) c = true) :
    (b.play (.move (.pile s) 1 (.column i))).isSome = true := by
  have l : b.leads (.pile s) 1 = some (s * 13 + b.piles.getD s 0 - 1) := by simp only [leads, cardsAt, p]; rfl
  have m : Place.column i ∈ b.targets (.pile s) 1 := by
    simp only [targets, l]
    refine List.mem_append.mpr (.inr (List.mem_map.mpr ⟨i, ?_, rfl⟩))
    have inside : i < b.columns.length := (List.getElem?_eq_some_iff.mp hc).1
    simp only [columnsFor, List.mem_filter, List.mem_range, hc, Option.any_some, r, and_true]; exact inside
  simp [play, m]

/-- One card at a time: a draw turns exactly the next card. -/
theorem a_draw_turns_one_card (b : Board) (rest : List Nat) (card : Nat) (h : b.stock = rest ++ [card]) :
    b.play .draw = some { b with stock := rest, waste := b.waste ++ [card] } := by
  simp [play, h]

/-- The pile turns over in the same order and at no cost. -/
theorem the_pile_turns_over_without_a_limit (b : Board) (h : b.stock = []) (w : b.waste ≠ []) :
    b.play .draw = some { b with stock := b.waste.reverse, waste := [] } := by
  simp [play, h, w]

/-- `n` draws in a row, while they are possible. -/
def draws : Nat → Board → Option Board
  | 0, b => some b
  | n + 1, b => (b.play .draw).bind (draws n)

theorem draw_all (stock : List Nat) (b : Board) (h : b.stock = stock.reverse) :
    draws stock.length b = some { b with stock := [], waste := b.waste ++ stock } := by
  induction stock generalizing b with
  | nil => simp [draws]; cases b; simp_all
  | cons card rest ih =>
    rw [List.length_cons, draws, a_draw_turns_one_card b rest.reverse card (by simpa using h), Option.bind_some,
      ih _ rfl]
    simp

/-- One card at a time and any number of turns: after a whole turn through the pile the whole board is as before, with
the same cards in the same order and the same points, so the next turn is possible again. -/
@[rule "B-BR-GAME-30"]
theorem every_turn_shows_the_same_cards (b : Board) (h : b.stock = []) (w : b.waste ≠ []) :
    draws (b.waste.length + 1) b = some b := by
  rw [draws, the_pile_turns_over_without_a_limit b h w, Option.bind_some, draw_all b.waste _ rfl]
  cases b; simp_all

/-! ### B-BR-GAME-31 -/

/-- What an action adds: 10 for a suit pile, 5 for a card from the turned ones to a column, 5 for a closed card that
opens, 10 less for a card that leaves a suit pile. -/
def worth (b : Board) : Action → Int
  | .draw => 0
  | .move origin count target =>
    (match target with | .pile _ => 10 | _ => 0) +
    (match origin, target with | .waste, .column _ => 5 | _, _ => 0) +
    (match origin with | .column i => if (b.columns[i]?).any (opens · count) then 5 else 0 | _ => 0) -
    (match origin with | .pile _ => 10 | _ => 0)

/-- Every action gives exactly its points. -/
@[rule "B-BR-GAME-31"]
theorem points_of_every_action (b n : Board) (a : Action) (h : b.play a = some n) :
    n.points = b.points + worth b a := by
  cases a with
  | draw =>
    simp only [play] at h; split at h
    · injection h with h; subst h; simp [worth]
    · split at h
      · contradiction
      · injection h with h; subst h; simp [worth]
  | move origin count target =>
    simp only [play] at h; split at h
    · injection h with h; subst h
      rename_i m
      have notStock : target ≠ .stock ∧ target ≠ .waste := by
        constructor <;> rintro rfl <;>
          (simp only [targets] at m; split at m
           · simp at m
           · rcases List.mem_append.mp m with m | m
             · split at m <;> simp at m
             · simp at m)
      cases origin <;> cases target <;> simp_all [removed, added, worth] <;> omega
    · contradiction

theorem sum_lower (v : List Nat) (i : Nat) (h : 0 < v.getD i 0) : (v.modify i (· - 1)).sum + 1 = v.sum := by
  induction v generalizing i with
  | nil => simp at h
  | cons x rest ih =>
    cases i with
    | zero => simp at h ⊢; omega
    | succ i => have := ih i (by simpa using h); simp at this ⊢; omega

theorem sum_raise (v : List Nat) (i : Nat) : (v.modify i (· + 1)).sum ≤ v.sum + 1 := by
  induction v generalizing i with
  | nil => simp
  | cons x rest ih =>
    cases i with
    | zero => simp; omega
    | succ i => have := ih i; simp at this ⊢; omega

/-- The points hold at least ten for each card that lies on a suit pile. -/
def Paid (b : Board) : Prop := 10 * (b.piles.sum : Int) ≤ b.points

theorem play_keeps_paid (b n : Board) (a : Action) (p : Paid b) (h : b.play a = some n) : Paid n := by
  have total := points_of_every_action b n a h
  cases a with
  | draw =>
    simp only [play] at h; split at h
    · injection h with h; subst h; exact p
    · split at h
      · contradiction
      · injection h with h; subst h; exact p
  | move origin count target =>
    simp only [play] at h; split at h
    · rename_i m
      injection h with h; subst h
      simp only [Paid] at p ⊢
      rw [total]
      have out : ∀ i, origin = .pile i → 0 < b.piles.getD i 0 := by
        rintro i rfl
        by_cases z : 0 < b.piles.getD i 0
        · exact z
        · exfalso; simp only [targets, leads, cardsAt, z, ↓reduceIte] at m
          by_cases c : count = 0 <;> simp [c] at m
      have five (i : Nat) : (0 : Int) ≤ if (b.columns[i]?).any (opens · count) then 5 else 0 := by
        by_cases f : (b.columns[i]?).any (opens · count) = true <;> simp [f]
      cases origin with
      | pile i =>
        have low := sum_lower b.piles i (out i rfl)
        cases target with
        | pile j => have := sum_raise (b.piles.modify i (· - 1)) j; simp only [removed, added, worth]; omega
        | _ => simp only [removed, added, worth]; omega
      | column i =>
        have := five i
        cases target with
        | pile j => have := sum_raise b.piles j; simp only [removed, added, worth]; omega
        | _ => simp only [removed, added, worth]; omega
      | _ =>
        cases target with
        | pile j => have := sum_raise b.piles j; simp only [removed, added, worth]; omega
        | _ => simp only [removed, added, worth]; omega
    · contradiction

/-- Any list of actions; a forbidden one changes nothing. -/
def run (b : Board) (actions : List Action) : Board := actions.foldl (fun b a => (b.play a).getD b) b

/-- The points are never below zero, whatever is done: a card that leaves a suit pile brought its ten before. -/
@[rule "B-BR-GAME-31"]
theorem points_never_below_zero (deck : List Nat) (actions : List Action) : 0 ≤ (run (deal deck) actions).points := by
  have all (b : Board) (p : Paid b) : Paid (run b actions) := by
    induction actions generalizing b with
    | nil => exact p
    | cons a rest ih =>
      refine ih ((b.play a).getD b) ?_
      cases e : b.play a with
      | none => exact p
      | some n => exact play_keeps_paid b n a p e
  have := all (deal deck) (by simp [Paid, deal])
  simp only [Paid] at this; omega

/-! ### B-BR-GAME-32 -/

/-- A touch sends a single card to its suit pile when it can go there, before any column. -/
@[rule "B-BR-GAME-32"]
theorem a_touch_goes_to_the_suit_pile_first (b : Board) (origin : Place) (card : Nat)
    (l : b.leads origin 1 = some card) (up : b.goesUp card = true) :
    b.best origin 1 = some (.move origin 1 (.pile (suit card))) := by
  simp [best, targets, l, up]

/-- What a touch does is a move that the rules allow. It does nothing only when nothing takes the card or run, or when
a whole column (a king and what lies on it) could only change to another empty column. -/
@[rule "B-BR-GAME-32"]
theorem a_touch_is_an_allowed_move (b : Board) (origin : Place) (count : Nat) :
    (∀ a, b.best origin count = some a → (b.play a).isSome = true) ∧
      (b.best origin count = none → ∀ target ∈ b.targets origin count,
        ∃ i c j d, target = .column i ∧ b.columns[i]? = some c ∧ c.opened = [] ∧
          origin = .column j ∧ b.columns[j]? = some d ∧ d.closed = [] ∧ d.opened.length = count) := by
  constructor
  · intro a h
    simp only [best, Option.map_eq_some_iff] at h
    obtain ⟨target, f, rfl⟩ := h
    simp [play, List.mem_of_find?_eq_some f]
  · intro h target m
    simp only [best, Option.map_eq_none_iff, List.find?_eq_none] at h
    have no := h target m
    cases target with
    | column i =>
      obtain ⟨_, c, _, q, _⟩ := target_column b origin count i m
      cases origin with
      | column j =>
        cases w : b.columns[j]? with
        | none => simp [w] at no
        | some d => simp [w, q] at no; exact ⟨i, c, j, d, rfl, q, no.2, rfl, w, no.1.1, no.1.2⟩
      | _ => simp at no
    | _ => simp at no

/-- Whether a closed card opens depends on what leaves and never on the column that receives, so among the columns
every choice opens the same card. -/
@[rule "B-BR-GAME-32"]
theorem every_column_opens_the_same_card (b : Board) (origin : Place) (count i j : Nat) :
    worth b (.move origin count (.column i)) = worth b (.move origin count (.column j)) := by
  cases origin <;> simp [worth]

/-- With every card open, the lowest card that is not on a suit pile lies free at the end of its column, so
"Terminar" is never stuck behind another card. -/
@[rule "B-BR-GAME-32"]
theorem the_lowest_missing_card_is_free (cards : List Nat) (piles : Nat → Nat) (card : Nat)
    (falls : cards.Pairwise fun above below => rank below < rank above)
    (missing : ∀ x ∈ cards, piles (suit x) < rank x) (m : card ∈ cards)
    (lowest : ∀ s, rank card ≤ piles s + 1) : cards.getLast? = some card := by
  obtain ⟨before, after, rfl⟩ := List.append_of_mem m
  cases after with
  | nil => simp
  | cons next rest =>
    exfalso
    have a := (List.pairwise_append.mp falls).2.1
    have b := (List.pairwise_cons.mp a).1 next (by simp)
    have c := missing next (by simp)
    have d := lowest (suit next)
    omega

/-! ### Cases -/

def places : List Char := "wSHDC1234567".toList
def counts : List Char := "0123456789abcd".toList
def placeCode : Place → String
  | .stock => "d" | .waste => "w" | .pile i => (places.getD (i + 1) '?').toString
  | .column i => (places.getD (i + 5) '?').toString
def actionCode : Action → String
  | .draw => "d"
  | .move origin count target => placeCode origin ++ placeCode target ++ (counts.getD count '?').toString

def boardJson (b : Board) (moves refused : Nat) : Json := Json.mkObj [
  ("columns", toJson (b.columns.map fun c => [c.closed, c.opened])), ("stock", toJson b.stock),
      ("waste", toJson b.waste),
  ("piles", toJson b.piles), ("points", toJson b.points), ("moves", moves), ("refused", refused),
  ("finish", b.canFinish), ("over", b.piles.all (· = 13))]

/-- A player who opens closed cards first, for games that go far. -/
def choose (b : Board) : Action :=
  let all := (List.range 7).filterMap fun i => match b.columns[i]? with
    | some c => if c.closed.isEmpty then none else b.best (.column i) c.opened.length
    | none => none
  let ups := (Place.waste :: (List.range 7).map .column).filterMap fun p =>
    match b.best p 1 with | some (.move o k (.pile s)) => some (Action.move o k (.pile s)) | _ => none
  let turned := (b.best .waste 1).toList
  (all ++ ups ++ turned).headD .draw

def scriptOf : Nat → Board → List Action
  | 0, _ => []
  | n + 1, b => if b.canFinish then [] else let a := choose b; a :: scriptOf n ((b.play a).getD b)

/-- The same script with actions that the rules forbid between its own. -/
def disturbed (script : List Action) : List Action :=
  (script.zipIdx.map fun (a, i) =>
    if i % 5 = 2 then [Action.move .stock 1 (.column 0), a]
    else if i % 7 = 3 then [.move (.column (i % 7)) 1 (.column 2), a]
    else if i % 11 = 4 then [.move (.pile (i % 4)) 1 (.column (i % 7)), .move .waste 2 (.column 1), a] else [a]).flatten

def played (b : Board) (actions : List Action) : Board × Nat × Nat :=
  actions.foldl (fun (b, ok, no) a => match b.play a with | some n => (n, ok + 1, no) | none => (b, ok, no + 1))
    (b, 0, 0)

def textOf (actions : List Action) : String := String.join (actions.map actionCode)
def boardOf (seed : Nat) : Board := deal (shuffled (start (BitVec.ofNat 32 seed)) (List.range 52)).1

def moreSeeds : List Nat := seeds ++ [3, 4, 5, 6, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20]

def gameCases : Array Json := Id.run do
  let mut out := #[]
  for seed in moreSeeds do
    let script := scriptOf 160 (boardOf seed)
    for asked in [script.take 12, disturbed (script.take 45), script] do
      let r := played (boardOf seed) asked
      out := out.push (vector (Json.mkObj [("seed", seed), ("actions", textOf asked)]) (boardJson r.1 r.2.1 r.2.2))
  return out

/-- `SolitaireGame.touch` without a hint. -/
def touch (b : Board) (p : Place) (index : Nat) : Option Action :=
  match p with
  | .stock => if b.stock.isEmpty && b.waste.isEmpty then none else some .draw
  | .pile _ => none
  | p => if index < (b.cardsAt p).length then b.best p ((b.cardsAt p).length - index) else none

def touchCases : Array Json := Id.run do
  let mut out := #[]
  for seed in moreSeeds.take 14 do
    let script := scriptOf 160 (boardOf seed)
    for n in [0, 30, 160] do
      let b := (played (boardOf seed) (script.take n)).1
      let all := [Place.stock, .waste, .pile 0, .pile 3] ++ (List.range 7).map .column
      let answers := all.map fun p =>
        (List.range ((b.cardsAt p).length + 1)).map fun i => ((touch b p i).map actionCode).getD "-"
      out := out.push (vector (Json.mkObj [("seed", seed), ("actions", textOf (script.take n))]) (toJson answers))
  return out

def finish : Nat → Board → List Action × Board
  | 0, b => ([], b)
  | n + 1, b =>
    if b.canFinish then let r := finish n ((b.play b.finishStep).getD b); (b.finishStep :: r.1, r.2) else ([], b)

/-- Games that the player above brings to the point where every card is open. -/
def finishCases : Array Json := Id.run do
  let mut out := #[]
  for seed in List.range 90 do
    let script := scriptOf 200 (boardOf seed)
    let b := (played (boardOf seed) script).1
    if b.canFinish then
      let r := finish 400 b
      out := out.push (vector (Json.mkObj [("seed", seed), ("actions", textOf script)])
        (Json.mkObj [("steps", textOf r.1), ("piles", toJson r.2.piles), ("points", toJson r.2.points)]))
  return out

def vectors : List Vectors := [
  ⟨"fis4/solitaire-game", ["B-BR-GAME-02", "B-BR-GAME-30", "B-BR-GAME-31"], gameCases⟩,
  ⟨"fis4/solitaire-touch", ["B-BR-GAME-32"], touchCases⟩,
  ⟨"fis4/solitaire-finish", ["B-BR-GAME-32"], finishCases⟩]

end Abastevo.Fis4GameSolitaire

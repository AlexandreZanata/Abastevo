import Abastevo.Kernel.Contract

/-! The division of one approved expense among cost centres or vehicles (`docs/enterprise/contract.md`,
B-BR-EMP-800, 801, 803 and 804). Amounts are centavos. -/

namespace Abastevo.Emp8Split

open Lean

inductive State | draft | submitted | inReview | approved | returned | rejected | cancelled
  deriving DecidableEq, Repr

namespace State
def all : List State := [draft, submitted, inReview, approved, returned, rejected, cancelled]
def code : State → String
  | draft => "DRAFT" | submitted => "SUBMITTED" | inReview => "IN_REVIEW" | approved => "APPROVED"
  | returned => "RETURNED" | rejected => "REJECTED" | cancelled => "CANCELLED"
end State

inductive Dimension | costCentre | asset | none | unknown
  deriving DecidableEq, Repr

namespace Dimension
def all : List Dimension := [costCentre, asset, none, unknown]
def code : Dimension → String
  | costCentre => "COST_CENTRE" | asset => "ASSET" | none => "NONE" | unknown => "UNIT"
end Dimension

/-- The last entry of the review. `approved` is the lower amount that a partial approval accepted. -/
structure Head where
  sequence : Nat := 3
  state : State := .approved
  company : Nat := 5001
  approved : Option Nat := .none
  deriving DecidableEq, Repr

/-- One stored version: the review entry that it divided and how. -/
structure Version where
  sequence : Nat := 3
  dimension : Dimension := .asset
  deriving DecidableEq, Repr

/-- What can be divided: only an approval has an amount. -/
def amount (h : Head) : Option Nat := if h.state = .approved then some (h.approved.getD h.company) else .none

/-- `ViewSplit`: the figures use the last version, while the approval that it divided is still the last entry. -/
def inEffect (h : Head) (vs : List Version) : Bool := match vs.getLast? with
  | some v => decide (h.state = .approved ∧ v.sequence = h.sequence ∧ v.dimension ≠ .none)
  | .none => false

/-- Place 0 stands for a text that is no identifier. -/
structure Part where
  place : Nat
  amount : Int
  deriving DecidableEq, Repr

structure Command where
  sequence : Nat := 3
  version : Nat := 0
  dimension : Dimension := .asset
  /-- The length of the reason. -/
  reason : Nat := 10
  parts : List Part := []
  deriving DecidableEq, Repr

inductive Refusal | invalid | conflict
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String | invalid => "INVALID" | conflict => "CONFLICT"

def ceiling : Int := 1000000000000

/-- What is wrong by itself, whatever is on the screen. -/
def malformed (c : Command) : Bool :=
  decide (c.reason = 0 ∨ 280 < c.reason ∨ c.dimension = .unknown) ||
    (if c.dimension = .none then decide (c.parts ≠ []) else decide (c.parts.length < 2 ∨ 50 < c.parts.length)) ||
    c.parts.any (fun p => decide (p.amount < 1 ∨ ceiling < p.amount ∨ p.place = 0)) ||
    !decide (c.parts.map Part.place).Nodup

/-- `SplitView.Admit`: the amount that is divided, or why nothing is stored. -/
def admit (h : Head) (vs : List Version) (c : Command) : Except Refusal Nat :=
  if malformed c then .error .invalid
  else match amount h with
    | .none => .error .conflict
    | some total =>
      if c.sequence ≠ h.sequence ∨ c.version ≠ vs.length ∨ (c.dimension = .none ∧ inEffect h vs = false) then
        .error .conflict
      else if c.dimension ≠ .none ∧ (c.parts.map Part.amount).sum ≠ total then .error .invalid
      else .ok total

/-- What the company has after a command: one more version, or the same ones. -/
def store (h : Head) (vs : List Version) (c : Command) : List Version := match admit h vs c with
  | .ok _ => vs ++ [⟨h.sequence, c.dimension⟩]
  | .error _ => vs

theorem admitted {h : Head} {vs : List Version} {c : Command} {total : Nat} (ok : admit h vs c = .ok total) :
    malformed c = false ∧ amount h = some total ∧ c.sequence = h.sequence ∧ c.version = vs.length ∧
      (c.dimension = .none → inEffect h vs = true) ∧
      (c.dimension ≠ .none → (c.parts.map Part.amount).sum = total) := by
  unfold admit at ok
  split at ok
  · simp at ok
  · rename_i shape
    split at ok
    · simp at ok
    · rename_i t known
      split at ok
      · simp at ok
      · rename_i screen
        split at ok
        · simp at ok
        · rename_i sums
          simp only [Except.ok.injEq] at ok
          subst ok
          refine ⟨by simpa using shape, known, ?_, ?_, ?_, ?_⟩
          · exact Decidable.byContradiction fun w => screen (.inl w)
          · exact Decidable.byContradiction fun w => screen (.inr (.inl w))
          · intro d
            cases e : inEffect h vs with
            | true => rfl
            | false => exact absurd (.inr (.inr ⟨d, e⟩)) screen
          · intro d
            exact Decidable.byContradiction fun w => sums ⟨d, w⟩

/-- Before the approval the amount is not known, so nothing is divided. What is divided is what was approved. -/
@[rule "B-BR-EMP-800"]
theorem only_an_approved_amount_is_divided (h : Head) (vs : List Version) (c : Command) (total : Nat)
    (ok : admit h vs c = .ok total) : h.state = .approved ∧ total = h.approved.getD h.company := by
  have known := (admitted ok).2.1
  unfold amount at known
  split at known
  · rename_i s; exact ⟨s, by simpa using known.symm⟩
  · simp at known

/-- One split names from 2 to 50 different places, all of the same one of the two kinds. -/
@[rule "B-BR-EMP-800"]
theorem a_split_names_2_to_50_different_places (h : Head) (vs : List Version) (c : Command) (total : Nat)
    (ok : admit h vs c = .ok total) (d : c.dimension ≠ .none) :
    2 ≤ c.parts.length ∧ c.parts.length ≤ 50 ∧ (c.parts.map Part.place).Nodup ∧
      (c.dimension = .costCentre ∨ c.dimension = .asset) := by
  have shape := (admitted ok).1
  simp only [malformed, d, ite_false, Bool.or_eq_false_iff, Bool.not_eq_false', decide_eq_false_iff_not,
    decide_eq_true_eq, not_or] at shape
  refine ⟨by omega, by omega, shape.2, ?_⟩
  cases e : c.dimension <;> simp_all

/-- No other sum is ever accepted, and no part is empty or negative: no centavo is created or lost. -/
@[rule "B-BR-EMP-801"]
theorem the_parts_are_the_approved_amount (h : Head) (vs : List Version) (c : Command) (total : Nat)
    (ok : admit h vs c = .ok total) (d : c.dimension ≠ .none) :
    (c.parts.map Part.amount).sum = total ∧ ∀ p ∈ c.parts, 1 ≤ p.amount := by
  refine ⟨(admitted ok).2.2.2.2.2 d, fun p at_ => ?_⟩
  have shape := (admitted ok).1
  simp only [malformed, Bool.or_eq_false_iff, List.any_eq_false, decide_eq_true_eq, not_or] at shape
  have := shape.1.2 p at_
  omega

/-- After any later entry of the review the split that was stored counts nowhere. -/
@[rule "B-BR-EMP-803"]
theorem a_later_entry_ends_the_split (h later : Head) (vs : List Version) (c : Command) (total : Nat)
    (ok : admit h vs c = .ok total) (after : h.sequence < later.sequence) :
    inEffect later (store h vs c) = false := by
  have : h.sequence ≠ later.sequence := by omega
  simp [store, ok, inEffect, this]

/-- While a split counts, what it divided is the amount that is approved now. The review only grows, so an entry with
the same number is the same entry. -/
@[rule "B-BR-EMP-803"]
theorem a_split_in_effect_divides_the_amount_approved_now (h now : Head) (vs : List Version) (c : Command)
    (total : Nat) (ok : admit h vs c = .ok total) (grows : now.sequence = h.sequence → now = h)
    (on : inEffect now (store h vs c) = true) : amount now = some total := by
  simp [store, ok, inEffect] at on
  rw [grows on.2.1.symm]
  exact (admitted ok).2.1

/-- Of two commands from one screen, one wins: after the first, the second is refused whatever it asks. -/
@[rule "B-BR-EMP-804"]
theorem of_two_commands_from_one_screen_one_wins (h : Head) (vs : List Version) (first second : Command)
    (total : Nat) (ok : admit h vs first = .ok total) (same : second.version = first.version) (again : Nat) :
    admit h (store h vs first) second ≠ .ok again := by
  intro yes
  have a := (admitted ok).2.2.2.1
  have b := (admitted yes).2.2.2.1
  simp only [store, ok, List.length_append, List.length_singleton] at b
  omega

/-- An old screen of the review or of the split stores nothing. -/
@[rule "B-BR-EMP-804"]
theorem an_old_screen_stores_nothing (h : Head) (vs : List Version) (c : Command)
    (old : c.sequence ≠ h.sequence ∨ c.version ≠ vs.length) : store h vs c = vs := by
  unfold store
  split
  · rename_i t ok
    have := admitted ok
    rcases old with o | o
    · exact absurd this.2.2.1 o
    · exact absurd this.2.2.2.1 o
  · rfl

/-- Any commands over any later state of the review keep every earlier version, in its place. -/
@[rule "B-BR-EMP-804"]
theorem no_version_is_changed_or_deleted (work : List (Head × Command)) (vs : List Version) :
    vs <+: work.foldl (fun now w => store w.1 now w.2) vs := by
  induction work generalizing vs with
  | nil => exact List.prefix_refl _
  | cons w rest ih =>
    have step : vs <+: store w.1 vs w.2 := by
      unfold store
      split
      · exact List.prefix_append _ _
      · exact List.prefix_refl _
    exact step.trans (ih _)

/-- Ending needs a split in effect, and after it the whole amount is back at the recorded place. -/
@[rule "B-BR-EMP-804"]
theorem an_end_needs_a_split_and_leaves_none (h : Head) (vs : List Version) (c : Command) (total : Nat)
    (ok : admit h vs c = .ok total) (d : c.dimension = .none) :
    inEffect h vs = true ∧ inEffect h (store h vs c) = false :=
  ⟨(admitted ok).2.2.2.2.1 d, by simp [store, ok, inEffect, d]⟩

/-! ### Equal parts -/

/-- `equalParts` of the panel and the allocator with equal weights. -/
def equal (total n : Nat) : List Nat := (List.range n).map fun i => total / n + if i < total % n then 1 else 0

theorem sum_of_the_first (q r k : Nat) :
    ((List.range k).map fun i => q + if i < r then 1 else 0).sum = k * q + min k r := by
  induction k with
  | zero => simp
  | succ k ih =>
    rw [List.range_succ, List.map_append, List.sum_append, ih, Nat.succ_mul]
    simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil]
    split <;> omega

/-- Equal parts give the whole amount away, to the last centavo. -/
@[rule "B-BR-EMP-801"]
theorem equal_parts_add_up (total n : Nat) (h : 0 < n) : (equal total n).sum = total := by
  have small := Nat.mod_lt total h
  rw [equal, sum_of_the_first, Nat.min_eq_right (by omega)]
  exact Nat.div_add_mod total n

/-- Each place gets the whole centavos of the division or one more, and an earlier place never gets less than a
later one: the remaining centavos go one by one to the first places. -/
@[rule "B-BR-EMP-801"]
theorem the_first_places_get_the_remaining_centavos (total n i j : Nat) (hi : i < (equal total n).length)
    (hj : j < (equal total n).length) (order : i ≤ j) :
    (equal total n)[j] ≤ (equal total n)[i] ∧ (equal total n)[i] ≤ (equal total n)[j] + 1 := by
  simp only [equal, List.getElem_map, List.getElem_range]
  split <;> split <;> omega

/-! ### Cases for the code -/

def headJson (h : Head) : Json := Json.mkObj [("sequence", h.sequence), ("state", h.state.code),
  ("company", h.company), ("approved", h.approved.elim Json.null fun n => (n : Json))]

def versionJson (v : Version) : Json := Json.mkObj [("sequence", v.sequence), ("dimension", v.dimension.code)]

def list (l : List Json) : Json := Json.arr l.toArray

def commandJson (c : Command) : Json := Json.mkObj [("sequence", c.sequence), ("version", c.version),
  ("dimension", c.dimension.code), ("reason", c.reason),
  ("parts", list (c.parts.map fun p => list [(p.place : Json), (p.amount : Json)]))]

def heads : List Head :=
  (State.all.map fun s => { state := s }) ++
    [{ approved := some 5000 }, { sequence := 4 }, { sequence := 4, state := .returned },
        { sequence := 5, approved := some 1 }]

def histories : List (List Version) :=
  [[], [{}], [{ dimension := .costCentre }], [{}, { dimension := .none }], [{ sequence := 2 }],
    [{ sequence := 2 }, {}], [{}, { dimension := .costCentre }, { sequence := 5 }]]

def viewCases : Array Json :=
  (heads.flatMap fun h => histories.map fun vs => vector
    (Json.mkObj [("head", headJson h), ("versions", list (vs.map versionJson))])
    (Json.mkObj [("amount", (amount h).elim "" fun n => toString n), ("version", vs.length),
      ("in_effect", list ((List.range vs.length).map fun i => (decide (i + 1 = vs.length) &&
          inEffect h vs : Bool)))])).toArray

def halves : List Part := [⟨1, 2501⟩, ⟨2, 2500⟩]
def ones (n : Nat) : List Part := (List.range n).map fun i => ⟨i + 1, 1⟩

def commands : List (Head × List Version × Command) :=
  let base : Command := { parts := halves }
  let on : List Version := [{}]
  let present : Head := {}
  (Dimension.all.flatMap fun d => [[], halves].map fun parts =>
      (present, on, { base with version := 1, dimension := d, parts })) ++
  ([0, 1, 280, 281].map fun n => (present, [], { base with reason := n })) ++
  ([(2, 2), (49, 49), (50, 50), (51, 51), (1, 1)].map fun (n, total) =>
    ({ company := total }, [], { base with parts := ones n })) ++
  ([[⟨1, 5001⟩], [⟨1, 5000⟩, ⟨2, 1⟩], [⟨1, 5001⟩, ⟨2, 0⟩], [⟨1, 5002⟩, ⟨2, -1⟩], [⟨1, 2501⟩, ⟨1, 2500⟩],
    [⟨1, 2501⟩, ⟨0, 2500⟩], [⟨1, 2501⟩, ⟨2, 2499⟩], [⟨1, 2501⟩, ⟨2, 2501⟩], [⟨2, 2500⟩, ⟨1, 2501⟩],
    [⟨1, 2000⟩, ⟨2, 2000⟩, ⟨3, 1001⟩], [⟨1, 1⟩, ⟨2, 1⟩, ⟨1, 4999⟩], [⟨1, ceiling + 1⟩, ⟨2, 1⟩]].map fun parts =>
      (present, [], { base with parts })) ++
  [({ company := 1000000000000 }, [], { base with parts := [⟨1, 999999999999⟩, ⟨2, 1⟩] })] ++
  ([2, 3, 4].flatMap fun s => [0, 1, 2].map fun v => (present, on, { base with sequence := s, version := v })) ++
  (heads.map fun h => (h, [], { base with sequence := h.sequence })) ++
  ([5000, 5001].map fun n => ({ approved := some 5000 }, [], { base with parts := [⟨1, n - 1⟩, ⟨2, 1⟩] })) ++
  -- A stale screen is told before a sum that no longer fits, and a wrong shape before both.
  [({ sequence := 4, company := 9 }, on, { base with version := 1 }),
    ({ sequence := 4 }, on, { base with version := 1, reason := 0 })] ++
  (histories.map fun vs => (present, vs, { version := vs.length, dimension := .none })) ++
  (histories.map fun vs => ({ sequence := 5 }, vs, { sequence := 5, version := vs.length, dimension := .none }))

def admitCases : Array Json :=
  (commands.map fun (h, vs, c) => vector
    (Json.mkObj [("head", headJson h), ("versions", list (vs.map versionJson)), ("command", commandJson c)])
    (match admit h vs c with
      | .ok total => Json.mkObj [("refused", ""), ("total", total), ("parts", list (c.parts.map fun p =>
          (p.amount : Json))),
          ("in_effect", inEffect h (store h vs c))]
      | .error e => Json.mkObj [("refused", e.code), ("total", 0), ("parts", list []),
          ("in_effect", inEffect h (store h vs c))])).toArray

def equalCases : Array Json :=
  let all : List (Nat × Nat) := [2, 3, 7, 49, 50].flatMap fun n =>
    [n, n + 1, 2 * n - 1, max 100 n, 5001, 1000000000000].map fun total => (total, n)
  (all.map fun (total, n) => vector (Json.mkObj [("total", total), ("places", n)])
    (list ((equal total n).map fun (p : Nat) => (p : Json)))).toArray

def vectors : List Vectors :=
  [ ⟨"emp8/split-view", ["B-BR-EMP-800", "B-BR-EMP-803"], viewCases⟩,
    ⟨"emp8/split-admit", ["B-BR-EMP-800", "B-BR-EMP-801", "B-BR-EMP-804"], admitCases⟩,
    ⟨"emp8/split-equal", ["B-BR-EMP-801"], equalCases⟩ ]

end Abastevo.Emp8Split

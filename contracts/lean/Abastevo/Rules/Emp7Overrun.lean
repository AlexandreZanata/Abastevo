import Abastevo.Kernel.Contract

/-! An approval above a budget line (`docs/enterprise/contract.md`, B-BR-EMP-790 and 791). Amounts are centavos and a
reason is its number of letters. -/

namespace Abastevo.Emp7Overrun

open Lean

def largest : Int := 1000000000000

/-- Whether an approval may pass a line, and how far above its limit a line may stay. Zero is no maximum. -/
structure Rule where
  allowed : Bool := false
  maximum : Int := 0
  deriving DecidableEq

/-- `OverrunRule.Validate`. -/
def Rule.valid (r : Rule) : Bool :=
  !(decide (r.maximum < 0) || decide (largest < r.maximum) || (!r.allowed && r.maximum != 0))

/-- `OverrunRule.Covers`: `over` is how far above its limit each line stays after the approval. -/
def Rule.covers (r : Rule) (over : List Int) : Bool :=
  r.allowed && !over.any fun o => decide (0 < r.maximum) && decide (r.maximum < o)

/-- What a person confirms: the revision of the rule, a reason, and each line with the amount above its limit. A line of
number 0 is one that nobody can name. -/
structure Exception where
  revision : Int := 1
  reason : Nat := 20
  lines : List (Nat × Int)

def distinct : List Nat → Bool
  | [] => true
  | a :: rest => !rest.contains a && distinct rest

/-- `Exception.Validate`. -/
def Exception.valid (e : Exception) : Bool :=
  decide (1 ≤ e.revision) && decide (1 ≤ e.reason) && decide (e.reason ≤ 280) && !e.lines.isEmpty
    && decide (e.lines.length ≤ 100) && e.lines.all (fun l => l.1 != 0 && decide (1 ≤ l.2))
    && distinct (e.lines.map (·.1))

/-! ### The life of the lines: the guard of the postings -/

structure Line where
  id : Nat
  limit : Nat
  consumed : Nat := 0

def Line.over (l : Line) : Int := l.consumed - l.limit

/-- One approval: its amount enters the lines that it matches. -/
structure Approval where
  amount : Nat
  matches_ : List Nat
  exception : Option Exception := none

def spend (lines : List Line) (a : Approval) : List Line :=
  lines.map fun l => if a.matches_.contains l.id then { l with consumed := l.consumed + a.amount } else l

/-- The lines that the approval passes, with the amount above each limit. -/
def passed (lines : List Line) (a : Approval) : List (Nat × Int) :=
  ((spend lines a).filter fun l => a.matches_.contains l.id && decide (0 < l.over)).map fun l => (l.id, l.over)

/-- An approval stands when it passes no line and has no exception, or when its exception is about the rule in force and
about exactly these lines and amounts. Otherwise nothing changes. -/
def post (rule : Rule) (revision : Int) (lines : List Line) (a : Approval) : List Line :=
  match a.exception with
  | none => if passed lines a = [] then spend lines a else lines
  | some e =>
    if passed lines a ≠ [] ∧ e.valid = true ∧ e.revision = revision ∧ e.lines = passed lines a
        ∧ rule.covers ((passed lines a).map (·.2)) = true then spend lines a else lines

/-! ### Theorems -/

/-- By default no approval passes a line, and a maximum exists only where the company allows it, in whole centavos from
one up. -/
@[rule "B-BR-EMP-790"]
theorem a_maximum_exists_only_where_an_exception_is_allowed (r : Rule) :
    r.valid = true ↔ 0 ≤ r.maximum ∧ r.maximum ≤ largest ∧ (r.maximum ≠ 0 → r.allowed = true) := by
  simp only [Rule.valid, Bool.not_eq_true', Bool.or_eq_false_iff, Bool.and_eq_false_iff, decide_eq_false_iff_not,
    Bool.not_eq_false', bne_eq_false_iff_eq]
  constructor
  · rintro ⟨⟨a, b⟩, c⟩; exact ⟨by omega, by omega, fun n => c.resolve_right n⟩
  · rintro ⟨a, b, c⟩; exact ⟨⟨by omega, by omega⟩, by by_cases z : r.maximum = 0 <;> simp_all⟩

/-- The rule covers the lines when it is on and no line stays above the maximum; the maximum itself is inside. -/
@[rule "B-BR-EMP-790"]
theorem the_maximum_bounds_every_line (r : Rule) (over : List Int) :
    r.covers over = true ↔ r.allowed = true ∧ (0 < r.maximum → ∀ o ∈ over, o ≤ r.maximum) := by
  simp only [Rule.covers, Bool.and_eq_true, Bool.not_eq_true', List.any_eq_false, decide_eq_true_eq, not_and,
    Int.not_lt]
  constructor
  · rintro ⟨a, b⟩; exact ⟨a, fun m o mem => b o mem m⟩
  · rintro ⟨a, b⟩; exact ⟨a, fun o mem m => b m o mem⟩

theorem over_is_bounded {rule : Rule} {revision : Int} {lines : List Line} {a : Approval} {room : Nat}
    (fits : ∀ l ∈ lines, l.consumed ≤ l.limit + room)
    (rule_ : ∀ over, rule.covers over = true → ∀ o ∈ over, o ≤ (room : Int)) :
    ∀ l ∈ post rule revision lines a, l.consumed ≤ l.limit + room := by
  have spent : (∀ p ∈ passed lines a, p.2 ≤ (room : Int)) → ∀ l ∈ spend lines a, l.consumed ≤ l.limit + room := by
    intro bound l mem
    by_cases hit : a.matches_.contains l.id = true
    · by_cases above : 0 < l.over
      · have kept : l ∈ (spend lines a).filter fun l => a.matches_.contains l.id && decide (0 < l.over) :=
          List.mem_filter.mpr ⟨mem, by simp [above]; simpa using hit⟩
        have := bound (l.id, l.over) (List.mem_map.mpr ⟨l, kept, rfl⟩)
        simp only [Line.over] at this
        omega
      · simp only [Line.over] at above; omega
    · obtain ⟨before, there, same⟩ := List.mem_map.mp mem
      split at same
      · rename_i inside; subst same; exact absurd inside hit
      · subst same; exact fits _ there
  unfold post
  split
  · split
    · rename_i none_; exact spent (by simp [none_])
    · exact fits
  · split
    · rename_i ok
      exact spent fun p mem => rule_ _ ok.2.2.2.2 p.2 (List.mem_map.mpr ⟨p, mem, rfl⟩)
    · exact fits

/-- The maximum bounds the line and not one approval: after any number of approvals and exceptions no line stays more
than the maximum above its limit. -/
@[rule "B-BR-EMP-790"]
theorem many_exceptions_never_pass_the_maximum (rule : Rule) (revision : Int) (room : Nat) (on : 0 < room)
    (maximum : rule.maximum = room) (approvals : List Approval) (lines : List Line)
    (start : ∀ l ∈ lines, l.consumed ≤ l.limit + room) :
    ∀ l ∈ approvals.foldl (post rule revision) lines, l.consumed ≤ l.limit + room := by
  induction approvals generalizing lines with
  | nil => exact start
  | cons a rest ih =>
    exact ih _ (over_is_bounded start fun over covers o mem => by
      have := ((the_maximum_bounds_every_line rule over).mp covers).2 (by omega) o mem
      omega)

/-- While the company allows no exception, no line ever passes its limit, whatever the approvals carry. -/
@[rule "B-BR-EMP-790"]
theorem without_a_rule_no_line_passes_its_limit (rule : Rule) (revision : Int) (off : rule.allowed = false)
    (approvals : List Approval) (lines : List Line) (start : ∀ l ∈ lines, l.consumed ≤ l.limit) :
    ∀ l ∈ approvals.foldl (post rule revision) lines, l.consumed ≤ l.limit := by
  induction approvals generalizing lines with
  | nil => exact start
  | cons a rest ih =>
    exact ih _ (over_is_bounded (room := 0) (by simpa using start) fun over covers => by
      simp [Rule.covers, off] at covers)

theorem distinct_iff (ids : List Nat) : distinct ids = true ↔ ids.Nodup := by
  induction ids with
  | nil => simp [distinct]
  | cons a rest ih => simp [distinct, ih]

/-- An exception names the rule, says why in 1 to 280 letters, and names each line once with an amount above it. -/
@[rule "B-BR-EMP-791"]
theorem an_exception_names_the_rule_a_reason_and_each_line_once (e : Exception) (h : e.valid = true) :
    1 ≤ e.revision ∧ 1 ≤ e.reason ∧ e.reason ≤ 280 ∧ e.lines ≠ [] ∧ e.lines.length ≤ 100
      ∧ (∀ l ∈ e.lines, l.1 ≠ 0 ∧ 1 ≤ l.2) ∧ (e.lines.map (·.1)).Nodup := by
  simp only [Exception.valid, Bool.and_eq_true, decide_eq_true_eq, Bool.not_eq_true', List.isEmpty_eq_false_iff,
    List.all_eq_true, bne_iff_ne, distinct_iff] at h
  exact ⟨h.1.1.1.1.1.1, h.1.1.1.1.1.2, h.1.1.1.1.2, h.1.1.1.2, h.1.1.2, h.1.2, h.2⟩

/-! ### Cases -/

def ruleCases : Array Json := ([true, false].flatMap fun (allowed : Bool) =>
  ([-1, 0, 1, 100, largest, largest + 1] : List Int).map fun maximum =>
    vector (Json.mkObj [("allowed", allowed), ("maximum", toJson maximum)])
      (Json.bool (Rule.valid ⟨allowed, maximum⟩))).toArray

def coverCases : Array Json := ([true, false].flatMap fun (allowed : Bool) => ([0, 1, 100] : List Int).flatMap
  fun maximum => ([[], [1], [2], [99, 100], [100, 101], [101, 1], [9000000000000]] : List (List Int)).map fun over =>
    vector (Json.mkObj [("allowed", allowed), ("maximum", toJson maximum), ("over", toJson over)])
      (Json.bool (Rule.covers ⟨allowed, maximum⟩ over))).toArray

def exceptions : List Exception := [
  { lines := [(1, 1)] }, { lines := [(1, 1), (2, 500)] }, { lines := [] }, { lines := [(1, 1), (1, 2)] },
  { lines := [(1, 1), (2, 1), (1, 1)] }, { lines := [(1, 0)] }, { lines := [(1, 5), (2, 0)] }, { lines := [(1, -1)] },
  { lines := [(0, 1)] }, { revision := 0, lines := [(1, 1)] }, { revision := 9, lines := [(1, 1)] },
  { reason := 0, lines := [(1, 1)] }, { reason := 1, lines := [(1, 1)] }, { reason := 280, lines := [(1, 1)] },
  { reason := 281, lines := [(1, 1)] }, { lines := (List.range 100).map fun n => (n + 1, 1) },
  { lines := (List.range 101).map fun n => (n + 1, 1) }]

def exceptionCases : Array Json := (exceptions.map fun e =>
  vector (Json.mkObj [("revision", toJson e.revision), ("reason", e.reason),
    ("lines", Json.arr (e.lines.map fun l => Json.mkObj [("line", toJson l.1), ("over", toJson l.2)]).toArray)])
    (Json.bool e.valid)).toArray

def vectors : List Vectors := [
  ⟨"emp7/overrun-rule", ["B-BR-EMP-790"], ruleCases⟩, ⟨"emp7/overrun-covers", ["B-BR-EMP-790"], coverCases⟩,
  ⟨"emp7/overrun-exception", ["B-BR-EMP-791"], exceptionCases⟩]

end Abastevo.Emp7Overrun

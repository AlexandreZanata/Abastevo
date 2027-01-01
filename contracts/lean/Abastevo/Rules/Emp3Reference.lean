import Abastevo.Kernel.Contract

/-! The list of the vehicles of a member that the phone keeps (`docs/enterprise/contract.md`, B-BR-EMP-339). A vehicle
is a number and its content is another one, the digest. -/

namespace Abastevo.Emp3Reference

open Lean

/-- What the feed says of one vehicle: its content, or none for a vehicle that left the list. -/
abbrev Fact := Option Nat

/-- What to write for a vehicle: nothing when the feed already says it. -/
def change : Option Fact → Option Nat → Option Fact
  | some (some old), some new => if old = new then none else some (some new)
  | _, some new => some (some new)
  | some (some _), none => some none
  | _, none => none

/-- `application.DiffReference`: what to write between the last word on every vehicle and the vehicles of now. -/
def diff (last : List (Nat × Fact)) (current : List (Nat × Nat)) : List (Nat × Fact) :=
  let ids := (current.map (·.1) ++ (last.map (·.1)).filter fun e => (current.lookup e).isNone).mergeSort (· ≤ ·)
  ids.filterMap fun e => (change (last.lookup e) (current.lookup e)).map (e, ·)

theorem lookup_none {β : Type} (l : List (Nat × β)) (e : Nat) (h : e ∉ l.map (·.1)) : l.lookup e = none := by
  induction l with
  | nil => rfl
  | cons a rest ih =>
    simp only [List.map_cons, List.mem_cons, not_or] at h
    rw [List.lookup_cons, beq_eq_false_iff_ne.mpr h.1]; exact ih h.2

theorem lookup_filterMap (ids : List Nat) (g : Nat → Option Fact) (e : Nat) :
    (ids.filterMap fun e => (g e).map (e, ·)).lookup e = if e ∈ ids then g e else none := by
  induction ids with
  | nil => rfl
  | cons a rest ih =>
    by_cases same : e = a
    · subst same
      cases x : g e with
      | none =>
        simp only [List.filterMap_cons, x, Option.map_none, ih, List.mem_cons, true_or, ite_true]; split <;> simp
      | some v => simp [x]
    · cases x : g a with
      | none => simp only [List.filterMap_cons, x, Option.map_none, ih, List.mem_cons, same, false_or]
      | some v =>
        simp only [List.filterMap_cons, x, Option.map_some, List.lookup_cons, beq_eq_false_iff_ne.mpr same, ih,
          List.mem_cons, same, false_or]

theorem diff_lookup (last : List (Nat × Fact)) (current : List (Nat × Nat)) (e : Nat) :
    (diff last current).lookup e = change (last.lookup e) (current.lookup e) := by
  simp only [diff, lookup_filterMap, List.mem_mergeSort, List.mem_append, List.mem_filter]
  split
  · rfl
  · rename_i absent
    simp only [not_or, not_and, Bool.not_eq_true] at absent
    have now := lookup_none current e absent.1
    have before : last.lookup e = none := by
      apply lookup_none; intro m; have := absent.2 m; simp [now] at this
    rw [now, before]; rfl

/-- After the write the feed says exactly the vehicles of now: every one of them with its content, and every vehicle
that left, for whatever reason, as gone. -/
@[rule "B-BR-EMP-339"]
theorem the_feed_says_exactly_the_vehicles_of_now (last : List (Nat × Fact)) (current : List (Nat × Nat)) (e : Nat) :
    (((diff last current).lookup e).getD (last.lookup e).join) = current.lookup e := by
  rw [diff_lookup]
  rcases last.lookup e with _ | _ | old <;> rcases current.lookup e with _ | new <;> simp [change] <;> split <;>
    simp_all

/-- Only a real change is written: never a content that the feed already has, never a second word that a vehicle left
and never a word on one that it did not know. -/
@[rule "B-BR-EMP-339"]
theorem only_a_real_change_is_written (last : List (Nat × Fact)) (current : List (Nat × Nat)) (e : Nat) (fact : Fact)
    (h : (diff last current).lookup e = some fact) : fact ≠ (last.lookup e).join ∧ fact = current.lookup e := by
  rw [diff_lookup] at h
  revert h
  rcases last.lookup e with _ | _ | old <;> rcases current.lookup e with _ | new <;> simp only [change] <;>
    first | (split <;> simp_all) | simp_all
  all_goals intro h; subst h; simp_all
  all_goals exact fun same => absurd same.symm (by assumption)

/-! ### A phone that was away -/

/-- One written word. -/
structure Entry where
  revision : Nat
  vehicle : Nat
  fact : Fact

/-- What a feed, newest word first, says of a vehicle. -/
def says (log : List Entry) (e : Nat) : Fact := (log.find? fun x => x.vehicle = e).bind (·.fact)

/-- What a phone knew at a revision. -/
def knew (log : List Entry) (v e : Nat) : Fact := says (log.filter fun x => x.revision ≤ v) e

/-- The answer to a phone that is at a revision: the last word on every vehicle that was named after it. -/
def news (log : List Entry) (v e : Nat) : Option Fact :=
  match log.find? fun x => x.vehicle = e with
  | some x => if v < x.revision then some x.fact else none
  | none => none

/-- A phone that takes the changes after its revision, however long it was away, holds exactly what the feed says now:
no vehicle is left behind and none is lost. -/
@[rule "B-BR-EMP-339"]
theorem a_phone_that_was_away_holds_the_same_list (log : List Entry) (v e : Nat)
    (falling : log.Pairwise fun a b => b.revision < a.revision) :
    (news log v e).getD (knew log v e) = says log e := by
  induction log with
  | nil => rfl
  | cons x rest ih =>
    have tail := ih (List.pairwise_cons.mp falling).2
    have older := (List.pairwise_cons.mp falling).1
    by_cases mine : x.vehicle = e
    · by_cases new : v < x.revision
      · simp [news, says, mine, new]
      · simp [news, knew, says, mine, new, show x.revision ≤ v by omega]
    · have same : says (x :: rest) e = says rest e := by simp [says, mine]
      have asked : news (x :: rest) v e = news rest v e := by simp [news, mine]
      have held : knew (x :: rest) v e = knew rest v e := by
        by_cases kept : x.revision ≤ v <;> simp [knew, says, kept, mine]
      rw [same, asked, held, tail]

/-! ### Cases for the code -/

def factJson (f : Nat × Fact) : Json := Json.mkObj [("vehicle", f.1),
  ("content", match f.2 with | none => Json.null | some d => toJson d)]

def diffCase (last : List (Nat × Fact)) (current : List (Nat × Nat)) : Json :=
  vector (Json.mkObj [("last", Json.arr (last.map factJson).toArray),
      ("current", Json.arr (current.map fun c => factJson (c.1, some c.2)).toArray)])
    (Json.arr ((diff last current).map factJson).toArray)

def diffCases : Array Json := Id.run do
  let before : List (Option Fact) := [none, some none, some (some 1), some (some 2)]
  let now : List (Option Nat) := [none, some 1, some 2]
  let pick {β : Type} (list : List (Nat × Option β)) : List (Nat × β) := list.filterMap fun (e, x) => x.map (e, ·)
  let mut out := #[]
  for a in before do
    for b in before do
      for x in now do
        for y in now do
          out := out.push (diffCase (pick [(9, a), (4, b)]) (pick [(9, x), (4, y)]))
  out := out.push (diffCase [(1, some 1), (2, some 2), (3, none), (4, some 4)] [(5, 5), (3, 3), (2, 2), (4, 1)])
  return out

def vectors : List Vectors := [⟨"emp3/reference-changes", ["B-BR-EMP-339"], diffCases⟩]

end Abastevo.Emp3Reference

import Abastevo.Kernel.Contract

/-! The pages of the lists of a company (`docs/enterprise/contract.md`, B-BR-EMP-12). -/

namespace Abastevo.Emp0Page

open Lean

/-- `Page.Normalize`: how many records a page has, or nothing when the request is refused. -/
def size (asked : Int) : Option Nat :=
  let n := if asked = 0 then 20 else asked
  if n < 1 ∨ 100 < n then none else some n.toNat

/-- Nobody gets more than a hundred records at once, whatever the request says. -/
@[rule "B-BR-EMP-12"]
theorem a_page_never_has_more_than_a_hundred (asked : Int) (n : Nat) (h : size asked = some n) :
    1 ≤ n ∧ n ≤ 100 ∧ (asked = n ∨ asked = 0 ∧ n = 20) := by
  unfold size at h
  simp only at h
  split at h <;> split at h <;> simp only [Option.some.injEq, reduceCtorEq] at h <;> omega

/-- Who asks and for which list. Numbers stand for the ids, the route and the text of the filters. -/
structure Ask where
  origin : Nat := 1
  company : Nat := 1
  account : Nat := 1
  member : Nat := 1
  route : Nat := 1
  filters : Nat := 1
  deriving DecidableEq, Repr

/-- The mark that a page gives for the next one. -/
structure Cursor where
  made : Ask
  /-- The second of the answer. -/
  at_ : Nat
  /-- The server signed it. -/
  genuine : Bool := true
  deriving DecidableEq, Repr

def Ask.binding (a : Ask) : List Nat := [a.origin, a.company, a.account, a.member, a.route, a.filters]

/-- `Gateway.OpenCursor`. -/
def opens (c : Cursor) (a : Ask) (now : Nat) : Bool :=
  c.genuine && c.made.binding == a.binding && decide (now < c.at_ + 15 * 60)

/-- A mark that one member got is of no use to another one, to another company or to another list. -/
@[rule "B-BR-EMP-12"]
theorem a_cursor_serves_one_member_and_one_list (c : Cursor) (a b : Ask) (now later : Nat) (ha : opens c a now = true)
    (hb : opens c b later = true) : a = b := by
  simp only [opens, Bool.and_eq_true, beq_iff_eq] at ha hb
  have same : a.binding = b.binding := ha.1.2.symm.trans hb.1.2
  cases a; cases b
  simp only [Ask.binding, List.cons.injEq, and_true] at same
  simp only [Ask.mk.injEq]
  exact same

/-- Fifteen minutes after the answer its mark is dead for everybody, and it does not come back. -/
@[rule "B-BR-EMP-12"]
theorem a_cursor_is_dead_after_fifteen_minutes (c : Cursor) (a : Ask) (now : Nat) (late : c.at_ + 900 ≤ now) :
    opens c a now = false := by
  have : ¬ now < c.at_ + 15 * 60 := by omega
  simp [opens, this]

/-! ### Cases -/

def sizeCases : Array Json :=
  #[-100, -1, 0, 1, 2, 19, 20, 21, 50, 99, 100, 101, 1000].map fun (asked : Int) =>
    vector (Json.mkObj [("limit", toJson asked)]) (match size asked with | none => Json.null | some n => toJson n)

def cursorCases : Array Json := Id.run do
  let mut out := #[]
  let add (a : Ask) (genuine : Bool) (now : Nat) : Json :=
    let c : Cursor := { made := {}, at_ := 1000, genuine }
    vector (Json.mkObj [("origin", a.origin), ("company", a.company), ("account", a.account), ("member", a.member),
      ("route", a.route), ("filters", a.filters), ("genuine", genuine), ("now", now)]) (opens c a now)
  for origin in [1, 2] do
    for company in [1, 2] do
      for account in [1, 2] do
        for member in [1, 2] do
          for route in [1, 2] do
            for filters in [1, 2] do
              out := out.push (add { origin, company, account, member, route, filters } true 1000)
  for genuine in [true, false] do
    for now in [1001, 1899, 1900, 1901] do
      out := out.push (add {} genuine now)
  return out

def vectors : List Vectors :=
  [⟨"emp0/page-size", ["B-BR-EMP-12"], sizeCases⟩, ⟨"emp0/page-cursor", ["B-BR-EMP-12"], cursorCases⟩]

end Abastevo.Emp0Page

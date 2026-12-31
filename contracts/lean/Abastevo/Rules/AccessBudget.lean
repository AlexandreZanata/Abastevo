import Abastevo.Kernel.Contract

/-! Access: the money of one budget line (`docs/enterprise/modules/expenses-finance.md`, BR-BUDG-001).

No theorem here carries the rule: no command of the product calls `Reserve` or `Post` yet. The database checks the limit
when an expense is approved (`org_budget_guard_approval`), and the integration tests hold that. `CoreScenarios`
reads this model. -/

namespace Abastevo.AccessBudget

open Lean

/-- A reservation; a closed one keeps its number and holds nothing. -/
structure Hold where
  id : Nat
  amount : Nat
  active : Bool
  deriving DecidableEq, Repr

/-- The facts of one line. Nothing else is stored: what is available is always derived. Amounts are centavos. -/
structure Line where
  limit : Nat
  consumed : Nat := 0
  expenses : List Nat := []
  holds : List Hold := []
  deriving DecidableEq, Repr

def Hold.held (h : Hold) : Nat := if h.active then h.amount else 0

def Line.held (l : Line) : Nat := (l.holds.map Hold.held).sum

/-- `Capacity.AvailableCentavos`; an overrun shows as a negative number. -/
def Line.available (l : Line) : Int := (l.limit : Int) - l.consumed - l.held

inductive Request
  | reserve (id amount : Nat)
  /-- An approved expense; with a hold it uses the money of that reservation. -/
  | post (expense amount : Nat) (hold : Option Nat)
  /-- A reservation is released or expires. -/
  | close (hold : Nat)
  deriving Repr

inductive Answer | activate | post | exceeds (missing : Int) | closed | invalid | duplicate | notActive
  deriving DecidableEq, Repr

/-- The active reservation with this number. -/
def Line.active (l : Line) (id : Nat) : Option Hold := l.holds.find? fun h => h.id == id && h.active

def closeHold (id : Nat) (holds : List Hold) : List Hold :=
  holds.map fun h => if h.id == id then { h with active := false } else h

/-- `Reserve`, `Post` and `Hold.Release`, with what the store then writes. -/
def decide_ (l : Line) : Request → Answer × Line
  | .reserve id amount =>
    if amount = 0 then (.invalid, l)
    else if l.holds.any (·.id == id) then (.duplicate, l)
    else if (amount : Int) ≤ l.available then (.activate, { l with holds := ⟨id, amount, true⟩ :: l.holds })
    else (.exceeds (amount - l.available), l)
  | .post expense amount hold =>
    if l.expenses.contains expense then (.duplicate, l)
    else match hold with
      | none =>
        if amount = 0 ∨ (amount : Int) ≤ l.available then
          (.post, { l with consumed := l.consumed + amount, expenses := expense :: l.expenses })
        else (.exceeds (amount - l.available), l)
      | some id => match l.active id with
        | none => (.notActive, l)
        | some h =>
          if amount = 0 ∨ (amount : Int) ≤ l.available + h.amount then
            (.post, { l with consumed := l.consumed + amount, expenses := expense :: l.expenses,
                             holds := closeHold id l.holds })
          else (.exceeds (amount - (l.available + h.amount)), l)
  | .close id => match l.active id with
    | none => (.notActive, l)
    | some _ => (.closed, { l with holds := closeHold id l.holds })

/-- The line after all requests, one behind the other: the store serializes them against the line. -/
def run (requests : List Request) (l : Line) : Line := requests.foldl (fun l r => (decide_ l r).2) l

theorem closing_only_frees (id : Nat) (holds : List Hold) :
    ((closeHold id holds).map Hold.held).sum ≤ (holds.map Hold.held).sum := by
  induction holds with
  | nil => simp [closeHold]
  | cons h rest ih =>
    simp only [closeHold, List.map_cons, List.sum_cons] at ih ⊢
    have : (if h.id == id then { h with active := false } else h).held ≤ h.held := by
      split <;> simp [Hold.held]
    omega

/-- Closing an active reservation frees at least its amount. -/
theorem closing_frees_the_amount (id : Nat) (h : Hold) (holds : List Hold)
    (found : holds.find? (fun h => h.id == id && h.active) = some h) :
    ((closeHold id holds).map Hold.held).sum + h.amount ≤ (holds.map Hold.held).sum := by
  induction holds with
  | nil => simp at found
  | cons first rest ih =>
    have others := closing_only_frees id rest
    simp only [closeHold, List.map_cons, List.sum_cons] at ih others ⊢
    by_cases here : (first.id == id && first.active) = true
    · simp only [List.find?_cons, here, Option.some.injEq] at found
      subst found
      simp only [Bool.and_eq_true] at here
      simp only [here.1, here.2, Hold.held, ↓reduceIte, Bool.false_eq_true]
      omega
    · simp only [List.find?_cons, Bool.eq_false_iff.mpr here] at found
      have := ih found
      have : (if first.id == id then { first with active := false } else first).held ≤ first.held := by
        split <;> simp [Hold.held]
      omega

/-- One decision never makes an overrun, and never makes an existing one deeper. -/
theorem one_decision_keeps_the_limit (l : Line) (r : Request) : min 0 l.available ≤ (decide_ l r).2.available := by
  cases r with
  | reserve id amount =>
    simp only [decide_]
    repeat (split; · exact Int.min_le_right ..)
    split
    · rename_i fits
      simp only [Line.available, Line.held, List.map_cons, List.sum_cons, Hold.held, ↓reduceIte] at fits ⊢
      omega
    · exact Int.min_le_right ..
  | post expense amount hold =>
    simp only [decide_]
    split
    · exact Int.min_le_right ..
    · cases hold with
      | none =>
        simp only
        split
        · rename_i fits
          simp only [Line.available, Line.held] at fits ⊢
          omega
        · exact Int.min_le_right ..
      | some id =>
        simp only
        cases found : l.active id with
        | none => exact Int.min_le_right ..
        | some h =>
          simp only
          split
          · rename_i fits
            have frees := closing_frees_the_amount id h l.holds found
            simp only [Line.available, Line.held] at fits ⊢
            omega
          · exact Int.min_le_right ..
  | close id =>
    simp only [decide_]
    cases found : l.active id with
    | none => exact Int.min_le_right ..
    | some h =>
      have frees := closing_frees_the_amount id h l.holds found
      simp only [Line.available, Line.held] at *
      omega

/-- However many people reserve and post, and in any order, the line never passes its limit. -/
theorem the_same_money_is_never_spent_twice (requests : List Request) (l : Line) (start : 0 ≤ l.available) :
    (run requests l).consumed + (run requests l).held ≤ (run requests l).limit := by
  have kept : 0 ≤ (run requests l).available := by
    induction requests generalizing l with
    | nil => exact start
    | cons r rest ih =>
      apply ih
      have := one_decision_keeps_the_limit l r
      show 0 ≤ (decide_ l r).2.available
      omega
  simp only [Line.available] at kept
  omega

/-- A limit that was lowered below what is spent stops new reservations until there is room again. -/
theorem no_reservation_without_room (l : Line) (id amount : Nat) (over : l.available ≤ 0) :
    (decide_ l (.reserve id amount)).2 = l := by
  simp only [decide_]
  repeat (split; · rfl)
  split
  · omega
  · rfl

/-- Two reservations that both pass fit together in what was available before the first. -/
theorem two_accepted_reservations_fit_together (l : Line) (a b first second : Nat)
    (one : (decide_ l (.reserve a first)).1 = .activate)
    (two : (decide_ (decide_ l (.reserve a first)).2 (.reserve b second)).1 = .activate) :
    (first : Int) + second ≤ l.available := by
  have step : (decide_ l (.reserve a first)).2 = { l with holds := ⟨a, first, true⟩ :: l.holds } := by
    revert one
    simp only [decide_]
    repeat (split; · simp)
    simp
  rw [step] at two
  simp only [decide_] at two
  repeat (split at two; · simp at two)
  split at two
  · rename_i fits
    simp only [Line.available, Line.held, List.map_cons, List.sum_cons, Hold.held, ↓reduceIte] at fits ⊢
    omega
  · simp at two

/-! ### Cases: a line and requests that follow one another -/

def Request.json : Request → Json
  | .reserve id amount => Json.mkObj [("do", "RESERVE"), ("id", id), ("amount", amount), ("hold", 0)]
  | .post expense amount hold =>
    Json.mkObj [("do", "POST"), ("id", expense), ("amount", amount), ("hold", hold.getD 0)]
  | .close hold => Json.mkObj [("do", "CLOSE"), ("id", 0), ("amount", 0), ("hold", hold)]

def Answer.json : Answer → Json
  | .activate => "ACTIVATE" | .post => "POST" | .exceeds missing => s!"EXCEEDS {missing}" | .closed => "CLOSED"
  | .invalid => "INVALID" | .duplicate => "DUPLICATE" | .notActive => "HOLD_NOT_ACTIVE"

def answers : List Request → Line → List Json
  | [], _ => []
  | r :: rest, l =>
    let (answer, next) := decide_ l r
    Json.mkObj [("answer", answer.json), ("available", toJson next.available)] :: answers rest next

def budgetCase (limit : Nat) (requests : List Request) : Json :=
  vector (Json.mkObj [("limit", limit), ("requests", Json.arr (requests.map (·.json)).toArray)])
    (Json.arr (answers requests { limit }).toArray)

def alphabet : List Request := [
  .reserve 1 0, .reserve 1 60, .reserve 2 40, .reserve 2 41, .reserve 2 100, .reserve 3 101,
  .post 11 0 none, .post 11 60 none, .post 12 40 none, .post 12 41 none, .post 13 101 none,
  .post 14 60 (some 1), .post 14 61 (some 1), .post 14 100 (some 1), .post 14 101 (some 1), .close 1, .close 2]

def budgetCases : Array Json := Id.run do
  let mut out := #[]
  for a in alphabet do
    out := out.push (budgetCase 100 [a])
    for b in alphabet do
      out := out.push (budgetCase 100 [a, b])
  for c in alphabet do
    out := out.push (budgetCase 100 [.reserve 1 60, .post 14 30 (some 1), c])
    out := out.push (budgetCase 100 [.reserve 1 60, .close 1, c])
    out := out.push (budgetCase 100 [.reserve 1 60, .reserve 2 40, .post 11 0 none, c, .post 15 1 none])
  return out

def vectors : List Vectors := [⟨"access/budget", [], budgetCases⟩]

end Abastevo.AccessBudget

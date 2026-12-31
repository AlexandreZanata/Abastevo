import Abastevo.Kernel.Contract

/-! EMP-BUDG-001: what a budget line has left, and what may take from it (`docs/enterprise/contract.md`). -/

namespace Abastevo.Emp2Budget

open Lean

inductive Review | draft | submitted | inReview | approved | returned | rejected | cancelled | voided | unknown
  deriving DecidableEq, Repr
inductive Stage | active | consumed | released | expired
  deriving DecidableEq, Repr
inductive Refusal | invalid | scope | outOfPeriod | dimension | duplicate | notApproved | notActive
  deriving DecidableEq, Repr

/-- Where a stored fact belongs: its organization, its reporting day and its unit (0 is no unit). -/
structure Place where
  org : Nat := 1
  day : Nat := 14
  unit : Nat := 0
  deriving DecidableEq, Repr

structure Expense where
  id : Nat
  /-- The fueling that caused the cost; 0 when the expense is its own origin. -/
  fueling : Nat := 0
  place : Place := {}
  review : Review := .approved
  amount : Nat
  deriving DecidableEq, Repr

structure Hold where
  id : Nat
  place : Place := {}
  amount : Nat
  stage : Stage := .active
  /-- The expense that used the money of a consumed hold. -/
  usedBy : Option Nat := none
  deriving DecidableEq, Repr

/-- A line of organization 1, for the days `first ≤ day < last`; unit 0 is the whole organization. -/
structure Line where
  first : Nat := 1
  last : Nat := 31
  unit : Nat := 0
  limit : Nat
  deriving DecidableEq, Repr

structure Facts where
  expenses : List Expense := []
  holds : List Hold := []
  deriving DecidableEq, Repr

def Line.misplaced (l : Line) (p : Place) : Option Refusal :=
  if p.org ≠ 1 then some .scope
  else if p.day < l.first ∨ l.last ≤ p.day then some .outOfPeriod
  else if l.unit ≠ 0 ∧ p.unit ≠ l.unit then some .dimension
  else none

/-- `Line.Covers`. -/
def Line.covers (l : Line) (x : Expense) : Option Refusal :=
  if x.review = .unknown then some .invalid else l.misplaced x.place

/-- The same record, or the same fueling under another number. -/
def Expense.same (x y : Expense) : Bool := x.id == y.id || (x.fueling != 0 && x.fueling == y.fueling)

def Line.checkExpenses (l : Line) : List Expense → List Expense → Option Refusal
  | _, [] => none
  | seen, x :: rest => match l.covers x with
    | some r => some r
    | none => if seen.any (Expense.same x) then some .duplicate else l.checkExpenses (x :: seen) rest

def Line.checkHolds (l : Line) : List Hold → List Hold → Option Refusal
  | _, [] => none
  | seen, h :: rest => match l.misplaced h.place with
    | some r => some r
    | none => if seen.any (·.id == h.id) then some .duplicate else l.checkHolds (h :: seen) rest

def Expense.spent (x : Expense) : Nat := if x.review = .approved then x.amount else 0
def Expense.pending (x : Expense) : Nat := if x.review = .submitted ∨ x.review = .inReview then x.amount else 0
def Hold.held (h : Hold) : Nat := if h.stage = .active then h.amount else 0

def Facts.spent (f : Facts) : Nat := (f.expenses.map Expense.spent).sum
def Facts.pending (f : Facts) : Nat := (f.expenses.map Expense.pending).sum
def Facts.held (f : Facts) : Nat := (f.holds.map Hold.held).sum
/-- `Capacity.AvailableCentavos`: never stored, and negative when the line is over-committed. -/
def Facts.available (f : Facts) (l : Line) : Int := (l.limit : Int) - f.spent - f.held

/-- `ComputeCapacity`: the first bad fact decides, and then there is no figure. -/
def capacity (l : Line) (f : Facts) : Except Refusal Int :=
  match l.checkExpenses [] f.expenses with
  | some r => .error r
  | none => match l.checkHolds [] f.holds with
    | some r => .error r
    | none => .ok (f.available l)

theorem accepted_expenses_belong (l : Line) (todo seen : List Expense) (ok : l.checkExpenses seen todo = none) :
    (∀ x ∈ todo, l.covers x = none) ∧ todo.Pairwise (fun a b => b.same a = false) ∧
      ∀ x ∈ todo, ∀ s ∈ seen, x.same s = false := by
  induction todo generalizing seen with
  | nil => simp
  | cons x rest ih =>
    unfold Line.checkExpenses at ok
    cases fits : l.covers x with
    | some r => simp [fits] at ok
    | none =>
      simp only [fits] at ok
      split at ok
      · simp at ok
      · rename_i fresh
        obtain ⟨placed, apart, away⟩ := ih (x :: seen) ok
        have fresh' : ∀ s ∈ seen, x.same s = false := by simpa using fresh
        refine ⟨?_, ?_, ?_⟩
        · intro y mem
          rcases List.mem_cons.mp mem with rfl | later
          · exact fits
          · exact placed y later
        · exact List.pairwise_cons.mpr ⟨fun y mem => away y mem x (by simp), apart⟩
        · intro y mem s old
          rcases List.mem_cons.mp mem with rfl | later
          · exact fresh' s old
          · exact away y later s (by simp [old])

theorem accepted_holds_belong (l : Line) (todo seen : List Hold) (ok : l.checkHolds seen todo = none) :
    (∀ h ∈ todo, l.misplaced h.place = none) ∧ todo.Pairwise (fun a b => a.id ≠ b.id) ∧
      ∀ h ∈ todo, ∀ s ∈ seen, s.id ≠ h.id := by
  induction todo generalizing seen with
  | nil => simp
  | cons h rest ih =>
    unfold Line.checkHolds at ok
    cases fits : l.misplaced h.place with
    | some r => simp [fits] at ok
    | none =>
      simp only [fits] at ok
      split at ok
      · simp at ok
      · rename_i fresh
        obtain ⟨placed, apart, away⟩ := ih (h :: seen) ok
        have fresh' : ∀ s ∈ seen, s.id ≠ h.id := by simpa using fresh
        refine ⟨?_, ?_, ?_⟩
        · intro y mem
          rcases List.mem_cons.mp mem with rfl | later
          · exact fits
          · exact placed y later
        · exact List.pairwise_cons.mpr ⟨fun y mem => away y mem h (by simp), apart⟩
        · intro y mem s old
          rcases List.mem_cons.mp mem with rfl | later
          · exact fresh' s old
          · exact away y later s (by simp [old])

/-- A figure exists only when every fact is of this organization, period and dimension, and none counts twice. -/
@[rule "B-BR-EMP-200"]
theorem a_figure_rests_only_on_facts_of_the_line_and_each_once (l : Line) (f : Facts) (n : Int)
    (ok : capacity l f = .ok n) :
    (∀ x ∈ f.expenses, x.review ≠ .unknown ∧ l.misplaced x.place = none) ∧
      (∀ h ∈ f.holds, l.misplaced h.place = none) ∧
      f.expenses.Pairwise (fun a b => a.id ≠ b.id ∧ (a.fueling = 0 ∨ a.fueling ≠ b.fueling)) ∧
      f.holds.Pairwise (fun a b => a.id ≠ b.id) := by
  unfold capacity at ok
  cases one : l.checkExpenses [] f.expenses with
  | some r => simp [one] at ok
  | none =>
    cases two : l.checkHolds [] f.holds with
    | some r => simp [one, two] at ok
    | none =>
      obtain ⟨placed, apart, _⟩ := accepted_expenses_belong l f.expenses [] one
      obtain ⟨holds, distinct, _⟩ := accepted_holds_belong l f.holds [] two
      refine ⟨fun x mem => ?_, holds, apart.imp ?_, distinct⟩
      · have := placed x mem
        unfold Line.covers at this
        split at this <;> simp_all
      · intro a b
        simp only [Expense.same, Bool.or_eq_false_iff, beq_eq_false_iff_ne, Bool.and_eq_false_iff,
          bne_eq_false_iff_eq, ne_eq]
        intro ⟨ids, origins⟩
        exact ⟨fun e => ids e.symm, by omega⟩

/-- A person who answers for an expense moves the line only by approving it, and then by its exact amount. -/
@[rule "B-BR-EMP-200"]
theorem only_an_approval_takes_from_the_line (l : Line) (before after : List Expense) (holds : List Hold)
    (x : Expense) (was now : Review) (waiting : was ≠ .approved) :
    Facts.available ⟨before ++ { x with review := now } :: after, holds⟩ l =
      Facts.available ⟨before ++ { x with review := was } :: after, holds⟩ l -
        (if now = .approved then (x.amount : Int) else 0) := by
  simp only [Facts.available, Facts.spent, Facts.held, List.map_append, List.map_cons, List.sum_append,
    List.sum_cons, Expense.spent, waiting, ↓reduceIte]
  split <;> omega

/-- The order in which the facts are read never changes the money that is left. -/
@[rule "B-BR-EMP-200"]
theorem the_order_of_the_facts_does_not_matter (l : Line) (f g : Facts) (xs : f.expenses.Perm g.expenses)
    (hs : f.holds.Perm g.holds) : f.available l = g.available l := by
  simp only [Facts.available, Facts.spent, Facts.held]
  rw [(xs.map _).sum_nat, (hs.map _).sum_nat]

/-! ### Decisions (B-BR-EMP-201) -/

inductive Request
  | reserve (id amount : Nat) (place : Place)
  | post (x : Expense) (hold : Option Nat)
  | release (hold : Nat)
  | expire (hold : Nat)
  deriving DecidableEq, Repr

inductive Answer | activate | post | exceeds (missing : Int) | closed | refused (why : Refusal)
  deriving DecidableEq, Repr

def Facts.active (f : Facts) (id : Nat) : Option Hold := f.holds.find? fun h => h.id == id && h.stage == .active

def Hold.close (id : Nat) (to_ : Stage) (usedBy : Option Nat) (h : Hold) : Hold :=
  if h.id = id ∧ h.stage = .active then { h with stage := to_, usedBy := usedBy } else h

def Facts.close (f : Facts) (id : Nat) (to_ : Stage) (usedBy : Option Nat) : Facts :=
  { f with holds := f.holds.map (Hold.close id to_ usedBy) }

def Facts.end_ (f : Facts) (id : Nat) (to_ : Stage) : Answer × Facts :=
  match f.active id with
  | none => (.refused .notActive, f)
  | some _ => (.closed, f.close id to_ none)

/-- `Reserve`, `Post`, `Hold.Release` and `Hold.Expire`, with what the store writes after each of them. -/
def decide_ (l : Line) (f : Facts) : Request → Answer × Facts
  | .reserve id amount place =>
    if amount = 0 then (.refused .invalid, f)
    else match l.misplaced place with
      | some r => (.refused r, f)
      | none =>
        if f.holds.any (·.id == id) then (.refused .duplicate, f)
        else if (amount : Int) ≤ f.available l then
          (.activate, { f with holds := f.holds ++ [{ id, amount, place }] })
        else (.exceeds (amount - f.available l), f)
  | .post x hold => match l.covers x with
    | some r => (.refused r, f)
    | none =>
      if x.review ≠ .approved then (.refused .notApproved, f)
      else if f.expenses.any (Expense.same x) then (.refused .duplicate, f)
      else match hold with
        | none =>
          if x.amount = 0 ∨ (x.amount : Int) ≤ f.available l then (.post, { f with expenses := f.expenses ++ [x] })
          else (.exceeds (x.amount - f.available l), f)
        | some id => match f.active id with
          | none => (.refused .notActive, f)
          | some h =>
            if x.amount = 0 ∨ (x.amount : Int) ≤ f.available l + h.amount then
              (.post, { f.close id .consumed (some x.id) with expenses := f.expenses ++ [x] })
            else (.exceeds (x.amount - (f.available l + h.amount)), f)
  | .release id => f.end_ id .released
  | .expire id => f.end_ id .expired

/-- The requests one behind the other: the line is locked while each is decided. -/
def run (l : Line) (f : Facts) (list : List Request) : Facts := list.foldl (fun f r => (decide_ l f r).2) f

/-- What is refused, and what does not fit, changes no fact. -/
@[rule "B-BR-EMP-201"]
theorem a_request_that_is_refused_or_exceeds_changes_nothing (l : Line) (f : Facts) (r : Request)
    (no : (∃ why, (decide_ l f r).1 = .refused why) ∨ ∃ n, (decide_ l f r).1 = .exceeds n) :
    (decide_ l f r).2 = f := by
  revert no
  cases r with
  | reserve id amount place => simp only [decide_]; repeat (split <;> try simp)
  | post x hold => simp only [decide_]; repeat (split <;> try simp)
  | release id => simp only [decide_, Facts.end_]; split <;> simp
  | expire id => simp only [decide_, Facts.end_]; split <;> simp

theorem one_request_keeps_a_closed_hold (l : Line) (f : Facts) (r : Request) (h : Hold) (mem : h ∈ f.holds)
    (closed : h.stage ≠ .active) : h ∈ (decide_ l f r).2.holds := by
  have kept (id : Nat) (to_ : Stage) (by_ : Option Nat) : h ∈ (f.close id to_ by_).holds :=
    List.mem_map.mpr ⟨h, mem, by simp [Hold.close, closed]⟩
  cases r with
  | reserve id amount place => simp only [decide_]; repeat (split <;> try simp [mem])
  | post x hold =>
    simp only [decide_]
    split
    · exact mem
    · split
      · exact mem
      · split
        · exact mem
        · split
          · split <;> exact mem
          · split
            · exact mem
            · split
              · exact kept ..
              · exact mem
  | release id =>
    simp only [decide_, Facts.end_]
    split
    · exact mem
    · exact kept ..
  | expire id =>
    simp only [decide_, Facts.end_]
    split
    · exact mem
    · exact kept ..

/-- A hold closes once: how it ended, its amount and the expense that used it never change again. -/
@[rule "B-BR-EMP-201"]
theorem a_closed_hold_is_final (l : Line) (list : List Request) (f : Facts) (h : Hold) (mem : h ∈ f.holds)
    (closed : h.stage ≠ .active) : h ∈ (run l f list).holds := by
  induction list generalizing f with
  | nil => exact mem
  | cons r rest ih => exact ih _ (one_request_keeps_a_closed_hold l f r h mem closed)

/-- The number is taken, and no hold with it is active. -/
def Facts.over (f : Facts) (id : Nat) : Prop :=
  (∃ h ∈ f.holds, h.id = id) ∧ ∀ h ∈ f.holds, h.id = id → h.stage ≠ .active

theorem close_keeps_ids (id : Nat) (to_ : Stage) (by_ : Option Nat) (h : Hold) :
    (Hold.close id to_ by_ h).id = h.id := by
  unfold Hold.close; split <;> rfl

theorem closing_keeps_it_over (f : Facts) (n id : Nat) (to_ : Stage) (by_ : Option Nat) (o : f.over n)
    (other : to_ ≠ .active) : (f.close id to_ by_).over n := by
  obtain ⟨⟨h, mem, is⟩, all⟩ := o
  refine ⟨⟨_, List.mem_map.mpr ⟨h, mem, rfl⟩, by rw [close_keeps_ids]; exact is⟩, ?_⟩
  intro k kmem kid
  obtain ⟨g, gmem, rfl⟩ := List.mem_map.mp kmem
  rw [close_keeps_ids] at kid
  have := all g gmem kid
  unfold Hold.close
  split
  · exact other
  · exact this

theorem one_request_keeps_it_over (l : Line) (f : Facts) (r : Request) (n : Nat) (o : f.over n) :
    (decide_ l f r).2.over n := by
  cases r with
  | reserve id amount place =>
    simp only [decide_]
    split
    · exact o
    · split
      · exact o
      · split
        · exact o
        · rename_i fresh
          split
          · obtain ⟨⟨h, mem, is⟩, all⟩ := o
            refine ⟨⟨h, by simp [mem], is⟩, ?_⟩
            intro k kmem kid
            simp only [List.mem_append, List.mem_singleton] at kmem
            rcases kmem with old | rfl
            · exact all k old kid
            · simp only [List.any_eq_true, beq_iff_eq, not_exists, not_and] at fresh
              exact absurd (is.trans kid.symm) (fresh h mem)
          · exact o
  | post x hold =>
    simp only [decide_]
    split
    · exact o
    · split
      · exact o
      · split
        · exact o
        · split
          · split <;> exact o
          · split
            · exact o
            · split
              · exact closing_keeps_it_over f n _ .consumed _ o (by simp)
              · exact o
  | release id =>
    simp only [decide_, Facts.end_]
    split
    · exact o
    · exact closing_keeps_it_over f n _ _ _ o (by simp)
  | expire id =>
    simp only [decide_, Facts.end_]
    split
    · exact o
    · exact closing_keeps_it_over f n _ _ _ o (by simp)

theorem nothing_active_when_over (f : Facts) (n : Nat) (o : f.over n) : f.active n = none := by
  simp only [Facts.active, List.find?_eq_none, Bool.and_eq_true, beq_iff_eq, not_and]
  exact fun h mem is => o.2 h mem is

/-- Whatever happens in between, a hold that ended is not released, expired, used or reserved again. -/
@[rule "B-BR-EMP-201"]
theorem a_hold_that_ended_is_never_used_again (l : Line) (list : List Request) (f : Facts) (n : Nat) (o : f.over n)
    (x : Expense) (amount : Nat) (place : Place) :
    let later := run l f list
    (decide_ l later (.release n)).1 = .refused .notActive ∧ (decide_ l later (.expire n)).1 = .refused .notActive ∧
      (decide_ l later (.post x (some n))).1 ≠ .post ∧
      (decide_ l later (.reserve n amount place)).1 ≠ .activate := by
  have still : (run l f list).over n := by
    induction list generalizing f with
    | nil => exact o
    | cons r rest ih => exact ih _ (one_request_keeps_it_over l f r n o)
  have none_ := nothing_active_when_over _ n still
  refine ⟨by simp [decide_, Facts.end_, none_], by simp [decide_, Facts.end_, none_], ?_, ?_⟩
  · simp only [decide_, none_]
    repeat (split <;> try simp)
  · obtain ⟨⟨h, mem, is⟩, _⟩ := still
    have taken : (run l f list).holds.any (·.id == n) = true := by
      simp only [List.any_eq_true, beq_iff_eq]; exact ⟨h, mem, is⟩
    simp only [decide_, taken, ↓reduceIte]
    repeat (split <;> try simp)

theorem closing_only_frees (id : Nat) (to_ : Stage) (by_ : Option Nat) (other : to_ ≠ .active) (holds : List Hold) :
    ((holds.map (Hold.close id to_ by_)).map Hold.held).sum ≤ (holds.map Hold.held).sum := by
  induction holds with
  | nil => simp
  | cons h rest ih =>
    simp only [List.map_cons, List.sum_cons] at ih ⊢
    have : (Hold.close id to_ by_ h).held ≤ h.held := by
      unfold Hold.close; split <;> simp [Hold.held, other]
    omega

theorem closing_frees_the_amount (id : Nat) (to_ : Stage) (by_ : Option Nat) (other : to_ ≠ .active) (h : Hold)
    (holds : List Hold) (found : holds.find? (fun h => h.id == id && h.stage == .active) = some h) :
    ((holds.map (Hold.close id to_ by_)).map Hold.held).sum + h.amount ≤ (holds.map Hold.held).sum := by
  induction holds with
  | nil => simp at found
  | cons first rest ih =>
    have others := closing_only_frees id to_ by_ other rest
    simp only [List.map_cons, List.sum_cons] at ih others ⊢
    by_cases here : (first.id == id && first.stage == .active) = true
    · simp only [List.find?_cons, here, Option.some.injEq] at found
      subst found
      simp only [Bool.and_eq_true, beq_iff_eq] at here
      simp only [Hold.close, here.1, here.2, and_self, ↓reduceIte, Hold.held, other]
      omega
    · simp only [List.find?_cons, Bool.eq_false_iff.mpr here] at found
      have := ih found
      have : (Hold.close id to_ by_ first).held ≤ first.held := by
        unfold Hold.close; split <;> simp [Hold.held, other]
      omega

theorem one_request_keeps_the_limit (l : Line) (f : Facts) (r : Request) :
    min 0 (f.available l) ≤ (decide_ l f r).2.available l := by
  have same : min 0 (f.available l) ≤ f.available l := Int.min_le_right ..
  have ends (id : Nat) (to_ : Stage) (other : to_ ≠ .active) :
      min 0 (f.available l) ≤ (f.end_ id to_).2.available l := by
    unfold Facts.end_
    split
    · exact same
    · have := closing_only_frees id to_ none other f.holds
      simp only [Facts.available, Facts.held, Facts.spent, Facts.close] at *
      omega
  cases r with
  | reserve id amount place =>
    simp only [decide_]
    split
    · exact same
    · split
      · exact same
      · split
        · exact same
        · split
          · rename_i fits
            simp only [Facts.available, Facts.held, Facts.spent, List.map_append, List.map_cons, List.map_nil,
              List.sum_append, List.sum_cons, List.sum_nil, Hold.held, ↓reduceIte] at *
            omega
          · exact same
  | post x hold =>
    simp only [decide_]
    split
    · exact same
    · split
      · exact same
      · rename_i approved
        simp only [ne_eq, Decidable.not_not] at approved
        split
        · exact same
        · split
          · split
            · simp only [Facts.available, Facts.held, Facts.spent, List.map_append, List.map_cons, List.map_nil,
                List.sum_append, List.sum_cons, List.sum_nil, Expense.spent, approved, ↓reduceIte] at *
              omega
            · exact same
          · split
            · exact same
            · rename_i h found
              split
              · have := closing_frees_the_amount _ .consumed (some x.id) (by simp) h f.holds found
                simp only [Facts.available, Facts.held, Facts.spent, Facts.close, List.map_append, List.map_cons,
                  List.map_nil, List.sum_append, List.sum_cons, List.sum_nil, Expense.spent, approved,
                  ↓reduceIte] at *
                omega
              · exact same
  | release id => exact ends id .released (by simp)
  | expire id => exact ends id .expired (by simp)

/-- No list of reservations and postings, in any order, takes more than the limit of the line. -/
@[rule "B-BR-EMP-201"]
theorem decisions_never_pass_the_limit (l : Line) (list : List Request) (f : Facts) (start : 0 ≤ f.available l) :
    (run l f list).spent + (run l f list).held ≤ l.limit := by
  have kept : 0 ≤ (run l f list).available l := by
    induction list generalizing f with
    | nil => exact start
    | cons r rest ih =>
      apply ih
      have := one_request_keeps_the_limit l f r
      show 0 ≤ (decide_ l f r).2.available l
      omega
  simp only [Facts.available] at kept
  omega

/-- The shortfall is what is missing, to the cent: with it the reservation passes, with one cent less it does not. -/
@[rule "B-BR-EMP-201"]
theorem the_shortfall_is_exactly_what_is_missing (l : Line) (f : Facts) (id amount : Nat) (place : Place)
    (missing : Nat) (no : (decide_ l f (.reserve id amount place)).1 = .exceeds missing) :
    0 < missing ∧ (decide_ { l with limit := l.limit + missing } f (.reserve id amount place)).1 = .activate ∧
      (decide_ { l with limit := l.limit + (missing - 1) } f (.reserve id amount place)).1 = .exceeds 1 := by
  revert no
  have placed (n : Nat) : Line.misplaced { l with limit := n } place = l.misplaced place := rfl
  have more (n : Nat) : f.available { l with limit := l.limit + n } = f.available l + n := by
    simp only [Facts.available]; omega
  simp only [decide_, placed, more]
  split
  · simp
  · cases l.misplaced place with
    | some r => simp
    | none =>
      simp only
      split
      · simp
      · by_cases fits : (amount : Int) ≤ f.available l
        · simp [fits]
        · simp only [fits, ↓reduceIte, Answer.exceeds.injEq]
          intro no
          have enough : (amount : Int) ≤ f.available l + missing := by omega
          have short : ¬ (amount : Int) ≤ f.available l + ((missing - 1 : Nat) : Int) := by omega
          simp only [enough, short, ↓reduceIte, Answer.exceeds.injEq, true_and]
          omega

/-! ### Cases -/

def Review.code : Review → String
  | draft => "DRAFT" | submitted => "SUBMITTED" | inReview => "IN_REVIEW" | approved => "APPROVED"
  | returned => "RETURNED" | rejected => "REJECTED" | cancelled => "CANCELLED" | voided => "VOIDED"
  | unknown => "PAID"
def Stage.code : Stage → String
  | active => "ACTIVE" | consumed => "CONSUMED" | released => "RELEASED" | expired => "EXPIRED"
def Refusal.code : Refusal → String
  | invalid => "INVALID" | scope => "SCOPE" | outOfPeriod => "OUT_OF_PERIOD" | dimension => "DIMENSION_MISMATCH"
  | duplicate => "DUPLICATE" | notApproved => "NOT_APPROVED" | notActive => "HOLD_NOT_ACTIVE"
def Answer.code : Answer → String
  | activate => "ACTIVATE" | post => "POST" | exceeds n => s!"EXCEEDS {n}" | closed => "CLOSED" | refused r => r.code

def Expense.json (x : Expense) : Json := Json.mkObj [("id", x.id), ("fueling", x.fueling), ("org", x.place.org),
  ("day", x.place.day), ("unit", x.place.unit), ("review", x.review.code), ("amount", x.amount)]
def Hold.json (h : Hold) : Json := Json.mkObj [("id", h.id), ("org", h.place.org), ("day", h.place.day),
  ("unit", h.place.unit), ("amount", h.amount), ("stage", h.stage.code), ("usedBy", h.usedBy.getD 0)]
def Line.json (l : Line) : Json :=
  Json.mkObj [("first", l.first), ("last", l.last), ("unit", l.unit), ("limit", l.limit)]
def arr {α : Type} (f : α → Json) (list : List α) : Json := Json.arr (list.map f).toArray

def capacityCase (l : Line) (f : Facts) (claims : List String) : Json :=
  let out := match capacity l f with
    | .error r => Json.mkObj [("refused", r.code), ("available", 0), ("spent", 0), ("pending", 0), ("held", 0),
        ("claims", Json.arr #[])]
    | .ok n => Json.mkObj [("refused", ""), ("available", toJson n), ("spent", f.spent), ("pending", f.pending),
        ("held", f.held), ("claims", arr toJson (claims.map fun c => if c = toString n then "CURRENT" else
          if c ∈ ["", "+40", "040", "-0", "4 0", "40.0"] then "INVALID" else "STALE_AVAILABLE"))]
  vector (Json.mkObj [("line", l.json), ("expenses", arr Expense.json f.expenses), ("holds", arr Hold.json f.holds),
    ("claims", arr toJson claims)]) out

def reviews : List Review :=
  [.draft, .submitted, .inReview, .approved, .returned, .rejected, .cancelled, .voided, .unknown]
def places : List Place := [{}, { org := 2 }, { day := 9 }, { day := 10 }, { day := 19 }, { day := 20 }, { unit := 7 },
  { unit := 8 }, { org := 2, day := 9 }, { day := 9, unit := 8 }]

def hundred : Line := { limit := 100 }

def capacityCases : Array Json := (
  (reviews.map fun r =>
    capacityCase hundred ⟨[{ id := 1, review := r, amount := 60 }], []⟩ ["40", "100", "-40"]) ++
  ([Stage.active, .consumed, .released, .expired].map fun s =>
    let usedBy := if s = .consumed then some 9 else none
    capacityCase hundred ⟨[], [{ id := 1, amount := 60, stage := s, usedBy }]⟩ ["40", "100"]) ++
  (places.flatMap fun p => [0, 7].flatMap fun unit =>
    let l : Line := { first := 10, last := 20, unit, limit := 50 }
    [capacityCase l ⟨[{ id := 2, amount := 5, place := p }], []⟩ [],
      capacityCase l ⟨[{ id := 2, amount := 5, place := p, review := .unknown }], []⟩ [],
      capacityCase l ⟨[], [{ id := 3, amount := 5, place := p }]⟩ []]) ++
  [capacityCase hundred ⟨[{ id := 1, amount := 30 }, { id := 1, amount := 5 }], []⟩ [],
    capacityCase hundred ⟨[{ id := 1, fueling := 4, amount := 30 }, { id := 2, fueling := 4, amount := 5 }], []⟩ [],
    capacityCase hundred ⟨[{ id := 1, fueling := 4, amount := 30 }, { id := 2, fueling := 5, amount := 5 }], []⟩ ["65"],
    capacityCase hundred ⟨[{ id := 1, amount := 30, review := .draft }, { id := 1, amount := 5 }], []⟩ [],
    capacityCase hundred ⟨[], [{ id := 1, amount := 30 }, { id := 1, amount := 5, stage := .released }]⟩ [],
    capacityCase hundred
      ⟨[{ id := 1, amount := 5, place := { org := 2 } }], [{ id := 1, amount := 5, place := { day := 40 } }]⟩ [],
    capacityCase hundred ⟨[{ id := 1, amount := 80 }], [{ id := 1, amount := 50 }]⟩ ["-30", "0", "30"],
    capacityCase { limit := 0 } ⟨[{ id := 1, amount := 1 }], []⟩ ["-1", "0"],
    capacityCase hundred ⟨[{ id := 1, amount := 60 }], []⟩
      ["40", "+40", "040", "-0", "", "4 0", "40.0", "41", "39", "-40"]]).toArray

def Request.json : Request → Json
  | .reserve id amount place => Json.mkObj [("do", "RESERVE"),
      ("holdFact", Hold.json { id, amount, place }), ("expense", Json.null), ("hold", 0)]
  | .post x hold => Json.mkObj [("do", "POST"), ("holdFact", Json.null), ("expense", x.json), ("hold", hold.getD 0)]
  | .release id => Json.mkObj [("do", "RELEASE"), ("holdFact", Json.null), ("expense", Json.null), ("hold", id)]
  | .expire id => Json.mkObj [("do", "EXPIRE"), ("holdFact", Json.null), ("expense", Json.null), ("hold", id)]

def answers (l : Line) : Facts → List Request → List Json
  | _, [] => []
  | f, r :: rest =>
    let (answer, next) := decide_ l f r
    Json.mkObj [("answer", answer.code), ("available", toJson (next.available l)),
      ("holds", arr toJson (next.holds.map fun h => s!"{h.id} {h.stage.code} {h.usedBy.getD 0}"))] ::
        answers l next rest

def decisionCase (f : Facts) (list : List Request) : Json :=
  let l : Line := { first := 10, last := 20, unit := 7, limit := 100 }
  vector (Json.mkObj [("line", l.json), ("expenses", arr Expense.json f.expenses), ("requests", arr Request.json list)])
    (arr id (answers l f list))

def here : Place := { unit := 7 }
/-- Expense 9 waits for review; it takes nothing, and it cannot be posted a second time under its number. -/
def start : Facts := ⟨[{ id := 9, place := here, review := .submitted, amount := 70 }], []⟩

def alphabet : List Request := [
  .reserve 1 60 here, .reserve 2 40 here, .reserve 2 41 here, .reserve 3 101 here, .reserve 4 0 here,
  .reserve 5 1 { unit := 8 }, .reserve 5 1 { org := 1, day := 20, unit := 7 },
  .post { id := 11, place := here, amount := 60 } (some 1), .post { id := 12, place := here, amount := 100 } (some 1),
  .post { id := 13, place := here, amount := 101 } (some 1), .post { id := 14, place := here, amount := 0 } none,
  .post { id := 15, place := here, amount := 40 } none, .post { id := 16, place := here, amount := 41 } none,
  .post { id := 17, place := here, amount := 1, review := .inReview } none,
  .post { id := 9, place := here, amount := 1 } none, .post { id := 18, place := { unit := 8 }, amount := 1 } none,
  .release 1, .expire 1, .release 6]

def decisionCases : Array Json := (
  (alphabet.map fun a => decisionCase start [a]) ++
  (alphabet.map fun a => decisionCase start [.reserve 1 60 here, a, .release 1, .reserve 1 1 here]) ++
  (alphabet.map fun a => decisionCase start [.reserve 1 60 here, .expire 1, a, .expire 1]) ++
  (alphabet.map fun a => decisionCase start
    [.reserve 1 60 here, .post { id := 21, place := here, amount := 60 } (some 1), a, .release 1]) ++
  (let short := (alphabet.drop 1).take 2 ++ (alphabet.drop 7).take 6
   short.flatMap fun a => short.map fun b => decisionCase start [.reserve 1 60 here, a, b])).toArray

def vectors : List Vectors := [
  ⟨"emp2/budget-capacity", ["B-BR-EMP-200"], capacityCases⟩,
  ⟨"emp2/budget-decisions", ["B-BR-EMP-201"], decisionCases⟩]

end Abastevo.Emp2Budget

import Abastevo.Rules.Emp1Expense
import Abastevo.Rules.Emp1Review

/-! What a company owes: who it owes, from which costs, what was settled, and why none of it is a second cost
(`docs/enterprise/contract.md`, B-BR-EMP-194 to 197). -/

namespace Abastevo.Emp1Payable

open Lean
open Money (parse maxTotal)
open Emp1Expense (Entry Ref Scope Apart amountOf)
open Emp1Review (Text Runs text runsJson longest)

inductive Kind | supplier | reimbursement | cardStatement
  deriving DecidableEq, Repr

def Kind.code : Kind → String
  | supplier => "SUPPLIER" | reimbursement => "REIMBURSEMENT" | cardStatement => "CARD_STATEMENT"

inductive Error
  | invalid | scope | notCostOrigin | duplicateSource | notEligible | exceedsSource | partialReimbursement
  | duplicateEntry | exceedsRemaining | cancelled | hasSettlement
  deriving DecidableEq, Repr

def Error.code : Error → String
  | invalid => "INVALID" | scope => "SCOPE" | notCostOrigin => "NOT_COST_ORIGIN" | duplicateSource => "DUPLICATE_SOURCE"
  | notEligible => "NOT_ELIGIBLE" | exceedsSource => "EXCEEDS_SOURCE" | partialReimbursement => "PARTIAL_REIMBURSEMENT"
  | duplicateEntry => "DUPLICATE_ENTRY" | exceedsRemaining => "EXCEEDS_REMAINING" | cancelled => "CANCELLED"
  | hasSettlement => "HAS_SETTLEMENT"

/-- One line: an expense, who paid it (nobody: the company), and the part of it that is owed. -/
structure Line where
  cost : Entry
  paidBy : Option Ref := none
  amount : Option (List Char)
  deriving Repr

structure Input where
  ref : Ref
  kind : Kind
  beneficiary : Option Ref := none
  supplier : Option Ref := none
  document : Option Ref := none
  statement : Option Ref := none
  lines : List Line
  deriving Repr

def Input.fits (i : Input) : Bool := match i.kind with
  | .reimbursement => i.beneficiary.isSome && i.supplier.isNone && i.document.isNone && i.statement.isNone
  | .supplier => i.supplier.isSome && i.beneficiary.isNone && i.statement.isNone
  | .cardStatement => i.statement.isSome && i.beneficiary.isNone && i.supplier.isNone && i.document.isNone

/-- The number that a line writes. An absent amount and a zero are no amount. -/
def Line.value (l : Line) : Option Nat := if l.cost.state = .unknown then none else l.amount.bind (parse 1 maxTotal)

/-- Each line with its number, or nothing when one of them has none. -/
def values : List Line → Option (List (Entry × Nat))
  | [] => some []
  | l :: rest => match l.value, values rest with
    | some n, some more => some ((l.cost, n) :: more)
    | _, _ => none

def Input.owners (i : Input) : List Nat :=
  i.ref.org :: ([i.beneficiary, i.supplier, i.document, i.statement].filterMap id).map (·.org)
    ++ i.lines.flatMap fun l => l.cost.org :: (l.paidBy.map (·.org)).toList

/-- The numbers under which an expense is known: its own, and the one of its fueling or work order. -/
def costIds (e : Entry) : List Nat := e.id :: (if e.kind = .direct then [] else [e.source])

def Input.poses (i : Input) (id : Nat) : Bool := id == i.ref.id || i.statement.any (·.id == id)

/-- An approved cost, paid by who is owed for it. -/
def eligible (i : Input) (l : Line) : Bool :=
  l.cost.state == .approved && (match i.kind with
    | .reimbursement => match l.paidBy, i.beneficiary with | some p, some b => p.id == b.id | _, _ => false
    | _ => l.paidBy.isNone)

instance : DecidableRel Apart := fun a b => inferInstanceAs (Decidable (a.id ≠ b.id ∧ a.key ≠ b.key))

/-- No two costs of the list are the same one. -/
def distinct : List Entry → Bool
  | [] => true
  | e :: rest => rest.all (fun x => decide (Apart e x)) && distinct rest

theorem distinct_iff (l : List Entry) : distinct l = true ↔ l.Pairwise Apart := by
  induction l with
  | nil => simp [distinct]
  | cons e rest ih => simp [distinct, List.pairwise_cons, ih]

def boundError (kind : Kind) : List (Entry × Nat) → Option Error
  | [] => none
  | (e, n) :: rest =>
    if e.company < n then some .exceedsSource
    else if kind = .reimbursement ∧ n < e.company then some .partialReimbursement
    else boundError kind rest

/-- One thing that the company owes. Its state and what is left are never kept: they come from the entries. -/
structure Payable where
  id : Nat
  statement : Option Nat := none
  lines : List (Entry × Nat)
  settlements : List (Nat × Nat) := []
  cancelled : Bool := false
  deriving Repr

def obligationOf (lines : List (Entry × Nat)) : Nat := (lines.map (·.2)).sum
def Payable.obligation (p : Payable) : Nat := obligationOf p.lines
def Payable.settled (p : Payable) : Nat := (p.settlements.map (·.2)).sum
def Payable.remaining (p : Payable) : Nat := if p.cancelled then 0 else p.obligation - p.settled

/-- `New`: the obligation of one request, in organization `org`. -/
def recognize (org : Nat) (i : Input) : Except Error Payable :=
  if !i.fits || i.lines.isEmpty || decide (1000 < i.lines.length)
      || (i.kind == .reimbursement && i.lines.length != 1) then .error .invalid
  else match values i.lines with
    | none => .error .invalid
    | some lines =>
      if maxTotal < obligationOf lines then .error .invalid
      else if i.owners.any (· != org) then .error .scope
      else if i.lines.any fun l => (costIds l.cost).any i.poses then .error .notCostOrigin
      else if !distinct (lines.map (·.1)) then .error .duplicateSource
      else if i.lines.any fun l => !eligible i l then .error .notEligible
      else match boundError i.kind lines with
        | some e => .error e
        | none => .ok { id := i.ref.id, statement := i.statement.map (·.id), lines }

theorem values_ok {lines : List Line} {v : List (Entry × Nat)} (h : values lines = some v) :
    v.map (·.1) = lines.map (·.cost) ∧ ∀ x ∈ v, 1 ≤ x.2 := by
  induction lines generalizing v with
  | nil => simp [values] at h; subst h; simp
  | cons l rest ih =>
    simp only [values] at h
    split at h
    · rename_i n more one others
      cases h
      have r := ih others
      refine ⟨by simp [r.1], ?_⟩
      intro x mem
      rcases List.mem_cons.mp mem with rfl | mem
      · simp only [Line.value] at one
        split at one
        · simp at one
        · obtain ⟨t, _, p⟩ := Option.bind_eq_some_iff.mp one
          exact (Money.an_accepted_value_is_inside_its_bounds _ _ _ _ p).1
      · exact r.2 x mem
    · simp at h

theorem bounds_ok {kind : Kind} {lines : List (Entry × Nat)} (h : boundError kind lines = none) :
    ∀ x ∈ lines, x.2 ≤ x.1.company ∧ (kind = .reimbursement → x.2 = x.1.company) := by
  induction lines with
  | nil => simp
  | cons y rest ih =>
    simp only [boundError] at h
    split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i low high
        intro x mem
        rcases List.mem_cons.mp mem with rfl | mem
        · refine ⟨by omega, fun k => ?_⟩
          simp only [k, true_and] at high
          omega
        · exact ih h x mem

structure Recognized (org : Nat) (i : Input) (p : Payable) : Prop where
  fits : i.fits = true
  single : i.kind = .reimbursement → i.lines.length = 1
  costs : p.lines.map (·.1) = i.lines.map (·.cost)
  positive : ∀ x ∈ p.lines, 1 ≤ x.2
  ceiling : p.obligation ≤ maxTotal
  owned : ∀ o ∈ i.owners, o = org
  apart : (p.lines.map (·.1)).Pairwise Apart
  honest : ∀ l ∈ i.lines, ∀ id ∈ costIds l.cost, i.poses id = false
  right : ∀ l ∈ i.lines, eligible i l = true
  bounds : ∀ x ∈ p.lines, x.2 ≤ x.1.company ∧ (i.kind = .reimbursement → x.2 = x.1.company)
  new : p.settlements = [] ∧ p.cancelled = false ∧ p.id = i.ref.id ∧ p.statement = i.statement.map (·.id)

theorem recognized {org : Nat} {i : Input} {p : Payable} (h : recognize org i = .ok p) : Recognized org i p := by
  unfold recognize at h
  split at h
  · simp at h
  · rename_i shape
    split at h
    · simp at h
    · rename_i lines read
      split at h
      · simp at h
      · rename_i ceiling
        split at h
        · simp at h
        · rename_i owned
          split at h
          · simp at h
          · rename_i honest
            split at h
            · simp at h
            · rename_i apart
              split at h
              · simp at h
              · rename_i right
                split at h
                · simp at h
                · rename_i bounds
                  cases h
                  have v := values_ok read
                  simp only [Bool.or_eq_true, Bool.not_eq_eq_eq_not, Bool.not_true, Bool.and_eq_true, beq_iff_eq,
                    bne_iff_ne, ne_eq, decide_eq_true_eq, not_or, Bool.not_eq_false, not_and,
                    Decidable.not_not] at shape
                  exact {
                    fits := shape.1.1.1
                    single := shape.2
                    costs := v.1
                    positive := v.2
                    ceiling := by simpa [Payable.obligation] using ceiling
                    owned := by simpa using owned
                    apart := by simpa [distinct_iff] using apart
                    honest := by simpa using honest
                    right := by simpa using right
                    bounds := bounds_ok bounds
                    new := ⟨rfl, rfl, rfl, rfl⟩ }

/-! ### Who is owed, and from which costs (B-BR-EMP-194, 195) -/

/-- Nothing is owed for a cost that nobody approved. A reimbursement is owed only to the employee who paid; a supplier
and a card statement only for what the company paid. -/
@[rule "B-BR-EMP-194"]
theorem only_an_approved_cost_is_owed_to_who_paid_it (org : Nat) (i : Input) (p : Payable) (h : recognize org i = .ok p)
    (l : Line) (mem : l ∈ i.lines) :
    l.cost.state = .approved
      ∧ (i.kind = .reimbursement → ∃ who b, l.paidBy = some who ∧ i.beneficiary = some b ∧ who.id = b.id)
      ∧ (i.kind ≠ .reimbursement → l.paidBy = none) := by
  have r := (recognized h).right l mem
  simp only [eligible, Bool.and_eq_true, beq_iff_eq] at r
  refine ⟨r.1, fun k => ?_, fun k => ?_⟩
  · have r := r.2
    simp only [k] at r
    split at r
    · rename_i who b hw hb; exact ⟨who, b, hw, hb, by simpa using r⟩
    · simp at r
  · have r := r.2
    cases e : i.kind <;> simp_all

/-- Exactly one counterparty, the one of its kind, and everything of one organization. -/
@[rule "B-BR-EMP-194"]
theorem one_counterparty_of_the_same_organization (org : Nat) (i : Input) (p : Payable) (h : recognize org i = .ok p) :
    ([i.beneficiary, i.supplier, i.statement].filterMap id).length = 1 ∧ (∀ l ∈ i.lines, l.cost.org = org)
      ∧ ∀ c ∈ [i.beneficiary, i.supplier, i.document, i.statement].filterMap id, c.org = org := by
  have r := recognized h
  refine ⟨?_, fun l mem => ?_, fun c mem => ?_⟩
  · have f := r.fits
    unfold Input.fits at f
    cases k : i.kind <;> cases b : i.beneficiary <;> cases s : i.supplier <;> cases t : i.statement <;> simp_all
  · exact r.owned _ (List.mem_append_right _ (List.mem_flatMap.mpr ⟨l, mem, List.mem_cons_self⟩))
  · refine r.owned _ (List.mem_append_left _ (List.mem_cons_of_mem _ (List.mem_map_of_mem mem)))

/-- The company never owes more than the approved costs give: each line stays inside its own expense, no expense is
used twice, and a reimbursement is exactly what was approved. -/
@[rule "B-BR-EMP-195"]
theorem an_obligation_never_passes_its_costs (org : Nat) (i : Input) (p : Payable) (h : recognize org i = .ok p) :
    0 < p.obligation ∧ p.obligation ≤ amountOf (· == .approved) (i.lines.map (·.cost)) ∧ p.obligation ≤ maxTotal
      ∧ (i.lines.map (·.cost)).Pairwise Apart
      ∧ (i.kind = .reimbursement → p.obligation = amountOf (· == .approved) (i.lines.map (·.cost))) := by
  have r := recognized h
  have approved : ∀ e ∈ i.lines.map (·.cost), e.state = .approved := by
    intro e mem
    obtain ⟨l, m, rfl⟩ := List.mem_map.mp mem
    exact (only_an_approved_cost_is_owed_to_who_paid_it org i p h l m).1
  have all : amountOf (· == .approved) (i.lines.map (·.cost)) = (p.lines.map (·.1.company)).sum := by
    rw [amountOf, List.filter_eq_self.mpr (by simpa using approved), ← r.costs, List.map_map]; rfl
  have le : ∀ l : List (Entry × Nat), (∀ x ∈ l, x.2 ≤ x.1.company) → obligationOf l ≤ (l.map (·.1.company)).sum := by
    intro l
    induction l with
    | nil => simp [obligationOf]
    | cons x rest ih =>
      intro b
      have := b x List.mem_cons_self
      have := ih fun y m => b y (List.mem_cons_of_mem _ m)
      simp only [obligationOf, List.map_cons, List.sum_cons] at this ⊢
      omega
  have eq : ∀ l : List (Entry × Nat), (∀ x ∈ l, x.2 = x.1.company) → obligationOf l = (l.map (·.1.company)).sum := by
    intro l b
    rw [obligationOf, List.map_congr_left b]
  have some_ : p.lines ≠ [] := by
    intro e
    have f := r.costs
    rw [e] at f
    have : i.lines = [] := by simpa using f.symm
    unfold recognize at h
    simp [this] at h
  refine ⟨?_, ?_, r.ceiling, ?_, fun k => ?_⟩
  · cases e : p.lines with
    | nil => exact absurd e some_
    | cons x rest =>
      have := r.positive x (by simp [e])
      simp only [Payable.obligation, obligationOf, e, List.map_cons, List.sum_cons]
      omega
  · rw [all]; exact le _ fun x m => (r.bounds x m).1
  · rw [← r.costs]; exact r.apart
  · rw [all]; exact eq _ fun x m => (r.bounds x m).2 k

/-! ### Settlement (B-BR-EMP-196) -/

inductive State | open_ | partly | settled | cancelled
  deriving DecidableEq, Repr

def State.code : State → String
  | open_ => "OPEN" | partly => "PARTIALLY_SETTLED" | settled => "SETTLED" | cancelled => "CANCELLED"

/-- `Payable.State`. -/
def Payable.state (p : Payable) : State :=
  if p.cancelled then .cancelled else if p.settled = 0 then .open_ else if p.settled < p.obligation then .partly
  else .settled

def Payable.posesAsCost (p : Payable) (id : Nat) : Bool :=
  id == p.id || p.statement == some id || p.lines.any fun l => id == l.1.id || id == l.1.key.2

inductive Act | settle (id amount : Nat) | cancel (reason : Text)
  deriving Repr

/-- `Settle` and `Cancel`. -/
def act (p : Payable) : Act → Except Error Payable
  | .settle id amount =>
    if amount = 0 ∨ maxTotal < amount then .error .invalid
    else if p.posesAsCost id then .error .notCostOrigin
    else if p.cancelled then .error .cancelled
    else if p.settlements.any (·.1 == id) then .error .duplicateEntry
    else if p.obligation - p.settled < amount then .error .exceedsRemaining
    else .ok { p with settlements := p.settlements ++ [(id, amount)] }
  | .cancel reason =>
    if !reason.clean || !reason.says || decide (longest < reason.length) then .error .invalid
    else if p.cancelled then .error .cancelled
    else if !p.settlements.isEmpty then .error .hasSettlement
    else .ok { p with cancelled := true }

/-- Any requests, in any order; the refused ones leave the payable as it is. -/
def run (acts : List Act) (p : Payable) : Payable :=
  acts.foldl (fun p a => match act p a with | .ok p' => p' | .error _ => p) p

structure Sound (p : Payable) : Prop where
  fits : p.settled ≤ p.obligation
  unique : (p.settlements.map (·.1)).Nodup
  free : p.cancelled = true → p.settlements = []
  positive : ∀ s ∈ p.settlements, 0 < s.2
  honest : ∀ s ∈ p.settlements, p.posesAsCost s.1 = false

theorem act_keeps {p p' : Payable} {a : Act} (h : act p a = .ok p') (s : Sound p) :
    Sound p' ∧ p'.lines = p.lines ∧ (p.cancelled = true → p' = p) := by
  cases a with
  | settle id amount =>
    simp only [act] at h
    iterate 5 (split at h; · simp at h)
    rename_i amounts honest live fresh room
    cases h
    have live : p.cancelled = false := by simpa using live
    refine ⟨?_, rfl, fun c => absurd c (by simp [live])⟩
    simp only [Payable.settled, Payable.obligation] at room
    exact {
      fits := by
        have := s.fits
        simp only [Payable.settled, Payable.obligation, List.map_append, List.sum_append, List.map_cons, List.map_nil,
          List.sum_cons, List.sum_nil] at this ⊢
        omega
      unique := by
        simp only [List.map_append, List.map_cons, List.map_nil]
        refine List.nodup_append.mpr ⟨s.unique, by simp, ?_⟩
        intro x mx y my
        simp only [List.mem_singleton] at my
        subst my
        obtain ⟨e, me, rfl⟩ := List.mem_map.mp mx
        intro same
        apply fresh
        exact List.any_eq_true.mpr ⟨e, me, by simpa using same⟩
      free := fun c => absurd c (by simp [live])
      positive := by
        intro x mem
        rcases List.mem_append.mp mem with m | m
        · exact s.positive x m
        · simp only [List.mem_singleton] at m; subst m; simp only; omega
      honest := by
        intro x mem
        rcases List.mem_append.mp mem with m | m
        · exact s.honest x m
        · simp only [List.mem_singleton] at m; subst m; simpa [Payable.posesAsCost] using honest }
  | cancel reason =>
    simp only [act] at h
    iterate 3 (split at h; · simp at h)
    rename_i _ live none_
    cases h
    have none_ : p.settlements = [] := by simpa using none_
    refine ⟨?_, rfl, fun c => absurd c live⟩
    exact {
      fits := by simp [Payable.settled, none_]
      unique := by simp [none_]
      free := fun _ => none_
      positive := by simp [none_]
      honest := by simp [none_] }

theorem run_keeps (acts : List Act) (p : Payable) (s : Sound p) :
    Sound (run acts p) ∧ (run acts p).lines = p.lines ∧ (p.cancelled = true → run acts p = p) := by
  induction acts generalizing p with
  | nil => exact ⟨s, rfl, fun _ => rfl⟩
  | cons a rest ih =>
    simp only [run, List.foldl_cons] at ih ⊢
    split
    · rename_i p' ok
      obtain ⟨s', l, c⟩ := act_keeps ok s
      obtain ⟨t, m, d⟩ := ih p' s'
      refine ⟨t, m.trans l, fun x => ?_⟩
      have := c x
      subst this
      exact d x
    · exact ih p s

theorem new_is_sound {org : Nat} {i : Input} {p : Payable} (h : recognize org i = .ok p) : Sound p := by
  have n := (recognized h).new
  exact ⟨by simp [Payable.settled, n.1], by simp [n.1], fun _ => n.1, by simp [n.1], by simp [n.1]⟩

/-- Whatever is sent, and however often: nobody is paid more than is owed, and what was settled and what is left always
give what is owed. The obligation itself never changes. -/
@[rule "B-BR-EMP-196"]
theorem never_more_is_paid_than_is_owed (org : Nat) (i : Input) (p : Payable) (h : recognize org i = .ok p)
    (acts : List Act) :
    let q := run acts p
    q.settled ≤ p.obligation ∧ q.obligation = p.obligation
      ∧ (q.cancelled = false → q.settled + q.remaining = p.obligation) := by
  intro q
  obtain ⟨s, l, _⟩ := run_keeps acts p (new_is_sound h)
  have same : q.obligation = p.obligation := by simp only [Payable.obligation]; rw [l]
  have fits := s.fits
  rw [← same]
  refine ⟨fits, rfl, fun live => ?_⟩
  simp only [Payable.remaining, live, Bool.false_eq_true, ↓reduceIte]
  have : q.settled ≤ q.obligation := fits
  omega

/-- The same settlement sent again is counted once: every entry of a payable has its own number. -/
@[rule "B-BR-EMP-196"]
theorem a_settlement_is_counted_once (org : Nat) (i : Input) (p : Payable) (h : recognize org i = .ok p)
    (acts : List Act) : ((run acts p).settlements.map (·.1)).Nodup :=
  (run_keeps acts p (new_is_sound h)).1.unique

/-- A cancelled payable is final, nothing was ever paid on it and nothing is left of it. -/
@[rule "B-BR-EMP-196"]
theorem a_cancelled_payable_is_final_and_unpaid (org : Nat) (i : Input) (p : Payable) (h : recognize org i = .ok p)
    (before after : List Act) (c : (run before p).cancelled = true) :
    run after (run before p) = run before p ∧ (run before p).settled = 0 ∧ (run before p).remaining = 0 := by
  have s := (run_keeps before p (new_is_sound h)).1
  refine ⟨(run_keeps after _ s).2.2 c, by simp [Payable.settled, s.free c], by simp [Payable.remaining, c]⟩

/-- The state is what the entries say: settled exactly when all is paid, open exactly when nothing is. -/
@[rule "B-BR-EMP-196"]
theorem the_state_is_what_the_entries_say (org : Nat) (i : Input) (p : Payable) (h : recognize org i = .ok p)
    (acts : List Act) :
    let q := run acts p
    (q.state = .settled ↔ q.cancelled = false ∧ q.settled = p.obligation)
      ∧ (q.state = .open_ ↔ q.cancelled = false ∧ q.settlements = []) := by
  intro q
  obtain ⟨s, l, _⟩ := run_keeps acts p (new_is_sound h)
  have same : q.obligation = p.obligation := by simp only [Payable.obligation]; rw [l]
  have fits : q.settled ≤ q.obligation := s.fits
  have some_ : 0 < p.obligation := (an_obligation_never_passes_its_costs org i p h).1
  have zero : q.settled = 0 ↔ q.settlements = [] := by
    constructor
    · intro z
      cases e : q.settlements with
      | nil => rfl
      | cons x rest =>
        have := s.positive x (by rw [show (run acts p).settlements = q.settlements from rfl, e]; simp)
        simp only [Payable.settled, e, List.map_cons, List.sum_cons] at z
        omega
    · intro e; simp [Payable.settled, e]
  simp only [Payable.state]
  cases c : q.cancelled <;> simp only [Bool.false_eq_true, ↓reduceIte]
  · rw [← zero]
    by_cases z : q.settled = 0
    · simp only [z, ↓reduceIte]
      simp
      omega
    · simp only [z, ↓reduceIte]
      by_cases f : q.settled < q.obligation <;> simp [f] <;> omega
  · simp

/-! ### Never a second cost (B-BR-EMP-197) -/

def Payable.ids (p : Payable) : List Nat := p.id :: p.settlements.map (·.1)
def Payable.posing (p : Payable) : List Nat := p.ids ++ p.statement.toList
def Payable.costs (p : Payable) : List Entry := p.lines.map (·.1)

def check (ids : List Nat) (live : List Entry) : List Payable → Option Error
  | [] => none
  | p :: rest =>
    if ¬ p.ids.Nodup ∨ p.ids.any ids.contains then some .duplicateEntry
    else if p.cancelled then check (p.ids ++ ids) live rest
    else if ¬ p.costs.Pairwise Apart ∨ ¬ ∀ x ∈ live, ∀ y ∈ p.costs, Apart x y then some .duplicateSource
    else check (p.ids ++ ids) (live ++ p.costs) rest

structure Views where
  cost : Emp1Expense.Totals
  obligation : Nat
  settled : Nat
  remaining : Nat
  count : State → Nat

/-- `ComputeViews`: the costs alone, and next to them what is owed. -/
def views (s : Scope) (costs : List Entry) (payables : List Payable) : Except (Emp1Expense.Error ⊕ Error) Views :=
  match Emp1Expense.totals s costs with
  | .error e => .error (.inl e)
  | .ok cost => match check [] [] payables with
    | some e => .error (.inr e)
    | none =>
      if costs.any fun c => (costIds c).any fun id => payables.any fun p => p.posing.contains id then
        .error (.inr .notCostOrigin)
      else .ok {
        cost
        obligation := ((payables.filter fun p => !p.cancelled).map (·.obligation)).sum
        settled := (payables.map (·.settled)).sum
        remaining := (payables.map (·.remaining)).sum
        count := fun state => (payables.filter fun p => p.state == state).length }

def live (payables : List Payable) : List Entry := (payables.filter fun p => !p.cancelled).flatMap (·.costs)

theorem check_ok (payables : List Payable) (ids : List Nat) (seen : List Entry) (h : check ids seen payables = none)
    (start : seen.Pairwise Apart) :
    (seen ++ live payables).Pairwise Apart := by
  induction payables generalizing ids seen with
  | nil => simpa [live] using start
  | cons p rest ih =>
    simp only [check] at h
    split at h
    · simp at h
    · split at h
      · rename_i c
        have := ih _ _ h start
        simpa [live, c] using this
      · rename_i c
        split at h
        · simp at h
        · rename_i free
          simp only [not_or, Decidable.not_not] at free
          have := ih _ _ h (List.pairwise_append.mpr ⟨start, free.1, free.2⟩)
          simpa [live, c, List.append_assoc] using this

/-- What is owed and what was paid change no cost figure, and no obligation, settlement or statement enters the costs
under another name: the fueling of 973.50 that is reimbursed costs 973.50, not 1,947.00. -/
@[rule "B-BR-EMP-197"]
theorem no_payable_changes_a_cost (s : Scope) (costs : List Entry) (payables : List Payable) (v : Views)
    (h : views s costs payables = .ok v) :
    Emp1Expense.totals s costs = .ok v.cost
      ∧ ∀ c ∈ costs, ∀ p ∈ payables, ∀ id ∈ costIds c,
          id ≠ p.id ∧ id ∉ p.settlements.map (·.1) ∧ p.statement ≠ some id := by
  unfold views at h
  split at h
  · simp at h
  · rename_i cost ok
    split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i free
        cases h
        refine ⟨ok, fun c mc p mp id mi => ?_⟩
        simp only [List.any_eq_true, not_exists, not_and] at free
        have := free c mc id mi p mp
        simp only [Payable.posing, Payable.ids, List.contains_iff_mem, List.mem_append, List.mem_cons, not_or,
          Option.mem_toList] at this
        exact ⟨this.1.1, this.1.2, fun e => this.2 e⟩

theorem nothing_is_lost (payables : List Payable) (sound : ∀ p ∈ payables, Sound p) :
    (payables.map (·.settled)).sum + (payables.map (·.remaining)).sum
      = ((payables.filter fun p => !p.cancelled).map (·.obligation)).sum := by
  induction payables with
  | nil => rfl
  | cons p rest ih =>
    have one := sound p List.mem_cons_self
    have more := ih fun q m => sound q (List.mem_cons_of_mem _ m)
    have fits := one.fits
    cases c : p.cancelled
    · have a : p.remaining = p.obligation - p.settled := by simp [Payable.remaining, c]
      simp only [List.map_cons, List.sum_cons, List.filter_cons, c, Bool.not_false, ↓reduceIte, a]
      omega
    · have a : p.remaining = 0 := by simp [Payable.remaining, c]
      have b : p.settled = 0 := by simp [Payable.settled, one.free c]
      simp only [List.map_cons, List.sum_cons, List.filter_cons, c, Bool.not_true, Bool.false_eq_true, ↓reduceIte, a, b]
      omega

/-- One expense is owed by one live payable only, and over all of them what was paid and what is left give what is
owed. -/
@[rule "B-BR-EMP-197"]
theorem one_cost_is_owed_once (s : Scope) (costs : List Entry) (payables : List Payable) (v : Views)
    (h : views s costs payables = .ok v) (sound : ∀ p ∈ payables, Sound p) :
    (live payables).Pairwise Apart ∧ v.settled + v.remaining = v.obligation := by
  unfold views at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i free
      split at h
      · simp at h
      · cases h
        exact ⟨by simpa using check_ok payables [] [] free .nil, nothing_is_lost payables sound⟩

/-! ### Cases for the code -/

def refJson : Option Ref → Json
  | none => Json.null
  | some r => Json.arr #[r.org, r.id]

def Line.json (l : Line) : Json := Json.mkObj [("cost", l.cost.json), ("paidBy", refJson l.paidBy),
  ("amount", match l.amount with | none => Json.null | some t => Json.str (String.ofList t))]

/-- `many` stands for that many lines of one centavo, too long to write. -/
def Input.json (i : Input) (many : Nat) : Json := Json.mkObj [("ref", refJson (some i.ref)), ("kind", i.kind.code),
  ("beneficiary", refJson i.beneficiary), ("supplier", refJson i.supplier), ("document", refJson i.document),
  ("statement", refJson i.statement), ("lines", if many = 0 then toJson (i.lines.map Line.json) else Json.arr #[]),
  ("many", many)]

def fuel : Entry := { id := 1, source := 101, day := 7, company := 100 }
def toll : Entry := { id := 2, kind := .workOrder, source := 102, day := 8, company := 50 }
def wash : Entry := { id := 3, kind := .direct, source := 3, day := 9, company := 1000000000000 }

def employee : Ref := ⟨1, 60⟩

def line (e : Entry) (amount : String) (paidBy : Option Ref := none) : Line := ⟨e, paidBy, some amount.toList⟩

def refund : Input :=
  { ref := ⟨1, 50⟩, kind := .reimbursement, beneficiary := some employee, lines := [line fuel "100" (some employee)] }
def both : List Line := [line fuel "60", line toll "40"]
def bill : Input := { ref := ⟨1, 51⟩, kind := .supplier, supplier := some ⟨1, 70⟩, lines := both }
def card : Input := { ref := ⟨1, 52⟩, kind := .cardStatement, statement := some ⟨1, 80⟩, lines := both }

def manyLines (n : Nat) : List Line := (List.range n).map fun i =>
  line { id := 1000 + i, source := 5000 + i, day := 7, company := 1 } "1"

def inputCase (i : Input) (many : Nat := 0) : Json :=
  let i := if many = 0 then i else { i with lines := manyLines many }
  vector (i.json many) (match recognize 1 i with
    | .error e => Json.mkObj [("error", e.code), ("obligation", 0)]
    | .ok p => Json.mkObj [("error", ""), ("obligation", p.obligation)])

def inputCases : Array Json :=
  let other := some (⟨1, 77⟩ : Ref)
  let first (i : Input) (l : Line) : Input := { i with lines := l :: i.lines.drop 1 }
  let payer (i : Input) : Option Ref := if i.kind = .reimbursement then some employee else none
  let amounts := ["0", "1", "99", "100", "101", "-1", "01", "1.5", "", "1000000000000", "1000000000001"]
  ([refund, bill, card].flatMap (fun i =>
      [inputCase i, inputCase { i with lines := [] }, inputCase { i with beneficiary := none },
        inputCase { i with supplier := none }, inputCase { i with statement := none },
        inputCase { i with beneficiary := other }, inputCase { i with supplier := other },
        inputCase { i with document := other }, inputCase { i with statement := other },
        inputCase { i with ref := ⟨2, 50⟩ }, inputCase (first i { cost := fuel, amount := none }),
        inputCase { i with lines := i.lines ++ i.lines }, inputCase (first i (line { fuel with org := 2 } "60")),
        inputCase { i with ref := ⟨1, 1⟩ }, inputCase { i with ref := ⟨1, 101⟩ }]
      ++ amounts.map (fun a => inputCase (first i (line fuel a (payer i))))
      ++ Emp1Expense.State.all.map (fun state =>
          inputCase (first i (line { fuel with state } "100" (payer i))))
      ++ ([none, some employee, other, some ⟨2, 60⟩] : List (Option Ref)).map (fun who =>
          inputCase (first i (line fuel "100" who))))
    ++ [ inputCase { bill with document := some ⟨2, 77⟩ }, inputCase { bill with supplier := some ⟨2, 70⟩ },
      inputCase { card with statement := some ⟨2, 80⟩ }, inputCase { refund with beneficiary := some ⟨2, 60⟩ },
      inputCase { card with statement := some ⟨1, 2⟩ }, inputCase { card with statement := some ⟨1, 102⟩ },
      inputCase { card with lines := [line fuel "60", line { fuel with id := 9 } "10"] },
      inputCase { card with lines := [line fuel "60", line { toll with id := 1 } "10"] },
      inputCase { card with lines := [line fuel "60", line { toll with source := 101 } "10"] },
      inputCase { card with lines := [line wash "1000000000000"] },
      inputCase { card with lines := [line wash "999999999999", line fuel "1"] },
      inputCase { card with lines := [line wash "1000000000000", line fuel "1"] },
      inputCase { card with lines := [line wash "3"], statement := some ⟨1, 3⟩ },
      -- The first question that fails gives the answer, not the first line.
      inputCase { card with lines := [line fuel "101", line { toll with state := .draft } "40"] },
      inputCase { card with lines := [line { fuel with state := .draft } "60", line { toll with org := 2 } "40"] },
      inputCase { card with lines := [line { fuel with org := 2 } "60", line toll "0"] },
      inputCase card 1000, inputCase card 1001 ]).toArray

/-- An action with the way to write it. -/
def pay (id amount : Nat) : Act × Json :=
  (.settle id amount, Json.mkObj [("settle", id), ("amount", amount), ("reason", Json.null)])
def stop (runs : Runs) : Act × Json :=
  (.cancel (text runs), Json.mkObj [("settle", 0), ("amount", 0), ("reason", runsJson runs)])

/-- What each action answers, and the payable after it. -/
def life (p : Payable) : List Act → List String
  | [] => []
  | a :: rest =>
    let (code, next) := match act p a with | .ok q => ("OK", q) | .error e => (e.code, p)
    s!"{code} {next.state.code} {next.settled} {next.remaining}" :: life next rest

def lifeCase (i : Input) (acts : List (Act × Json)) : Json :=
  vector (Json.mkObj [("input", i.json 0), ("acts", toJson (acts.map (·.2)))])
    (match recognize 1 i with
      | .error _ => Json.arr #[]
      | .ok p => toJson (life p (acts.map (·.1))))

def good : Runs := [(.letter, 9)]

def lifeCases : Array Json :=
  let acts := [pay 90 60, pay 90 40, pay 91 40, pay 91 41, pay 92 100, stop good]
  let single := [pay 90 0, pay 90 101, pay 90 1000000000000, pay 90 1000000000001, pay 1 10, pay 101 10, pay 102 10,
    pay 52 10, pay 80 10, stop [], stop [(.space, 4)], stop [(.letter, 280)], stop [(.letter, 281)],
    stop [(.wide, 280)], stop [(.letter, 1), (.control, 1)], stop [(.letter, 1), (.broken, 1)]]
  (single.map (fun a => lifeCase card [a, pay 93 1])
    ++ acts.flatMap (fun a => acts.flatMap fun b => acts.map fun c => lifeCase card [a, b, c])
    ++ [lifeCase refund [pay 90 97, pay 91 3, pay 92 1, stop good], lifeCase bill [stop good, stop good, pay 90 1],
      lifeCase bill [pay 70 10, pay 77 10]]).toArray

def viewCase (costs : List Entry) (payables : List (Input × List (Act × Json))) : Json :=
  let built := payables.filterMap fun p => match recognize 1 p.1 with
    | .ok q => some (run (p.2.map (·.1)) q) | .error _ => none
  vector (Json.mkObj [("costs", toJson (costs.map Entry.json)), ("payables", toJson (payables.map fun p =>
      Json.mkObj [("input", p.1.json 0), ("acts", toJson (p.2.map (·.2)))]))])
    (match views { start := 5, stop := 20 } costs built with
      | .error (.inl e) => Json.mkObj [("error", e.code), ("value", Json.null)]
      | .error (.inr e) => Json.mkObj [("error", e.code), ("value", Json.null)]
      | .ok v => Json.mkObj [("error", ""), ("value", Json.mkObj [("cost", v.cost.approved),
          ("obligation", v.obligation), ("settled", v.settled), ("remaining", v.remaining),
          ("counts", toJson ([State.open_, .partly, .settled, .cancelled].map v.count))])])

def viewCases : Array Json :=
  let costs := [fuel, toll]
  let again := { card with ref := ⟨1, 53⟩, lines := [line toll "10"] }
  #[ viewCase costs [], viewCase costs [(refund, [])], viewCase costs [(refund, [pay 90 100])],
    viewCase costs [(refund, [pay 90 40])], viewCase costs [(refund, [stop good])],
    viewCase [] [(refund, [pay 90 100])], viewCase [fuel, { fuel with id := 9 }] [(refund, [])],
    viewCase [{ fuel with day := 30 }] [(refund, [])], viewCase [{ fuel with state := .submitted }] [(refund, [])],
    viewCase costs [(refund, []), (again, [])], viewCase costs [(refund, [pay 90 100]), (again, [pay 91 10])],
    viewCase costs [(card, []), (again, [])], viewCase costs [(card, [stop good]), (again, [])],
    viewCase costs [(again, []), (card, [stop good])], viewCase costs [(again, [stop good]), (card, [stop good])],
    viewCase costs [(refund, []), (refund, [])], viewCase costs [(refund, [stop good]), (refund, [stop good])],
    viewCase costs [(refund, [pay 90 1]), (again, [pay 90 1])], viewCase costs [(refund, [pay 53 1]), (again, [])],
    viewCase costs [(refund, []), (again, [pay 50 1])], viewCase [{ fuel with id := 50 }] [(refund, [])],
    viewCase [{ fuel with source := 50 }] [(refund, [])], viewCase [{ fuel with id := 90 }] [(refund, [pay 90 1])],
    viewCase [{ fuel with source := 90 }] [(refund, [pay 90 1])], viewCase [{ fuel with id := 80 }] [(again, [])],
    viewCase [{ fuel with source := 80 }] [(again, [])], viewCase [{ fuel with id := 80 }] [(again, [stop good])],
    viewCase [{ fuel with id := 50, day := 30 }] [(refund, []), (refund, [])],
    viewCase [{ fuel with id := 50 }] [(refund, []), (refund, [])] ]

def vectors : List Vectors :=
  [ ⟨"emp1/payable", ["B-BR-EMP-194", "B-BR-EMP-195"], inputCases⟩, ⟨"emp1/payable-life", ["B-BR-EMP-196"], lifeCases⟩,
    ⟨"emp1/payable-views", ["B-BR-EMP-197"], viewCases⟩ ]

end Abastevo.Emp1Payable

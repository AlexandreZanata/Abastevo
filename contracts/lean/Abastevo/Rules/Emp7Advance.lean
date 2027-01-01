import Abastevo.Rules.Emp1Expense
import Abastevo.Rules.Emp6Money

/-! Money that an employee received before the expense (`docs/enterprise/contract.md`, B-BR-EMP-770 to 776). Amounts
are centavos. Days are numbers, and day 1 is 2000-01-01, the first one that the ledger takes. -/

namespace Abastevo.Emp7Advance

open Lean

inductive Kind | given | settlement | returned | reversal | other
  deriving DecidableEq, Repr
def Kind.code : Kind → String
  | given => "GIVEN" | settlement => "SETTLEMENT" | returned => "RETURN" | reversal => "REVERSAL" | other => "LOAN"

/-- One movement. `part` is what it changes: a reversal changes the part of the entry that it undoes. -/
structure Entry where
  id : Nat
  kind : Kind
  part : Kind
  amount : Nat
  undoes : Nat := 0
  deriving DecidableEq

/-- The view `org_advances`: what each part adds up to, with a reversal below zero. -/
def total (part : Kind) (entries : List Entry) : Int :=
  (entries.map fun e =>
    if e.part = part then (if e.kind = .reversal then -(e.amount : Int) else (e.amount : Int)) else 0).sum

structure Ledger where
  entries : List Entry := []
  givenOn : Nat := 0

namespace Ledger
def given (l : Ledger) : Int := total .given l.entries
def settled (l : Ledger) : Int := total .settlement l.entries
def returned (l : Ledger) : Int := total .returned l.entries
def open_ (l : Ledger) : Int := l.given - l.settled - l.returned
/-- Some reversal names this entry. -/
def undone (l : Ledger) (id : Nat) : Bool := l.entries.any fun e => e.kind == .reversal && e.undoes == id
end Ledger

structure Request where
  kind : Kind
  seen : Nat
  /-- The person is the one who received the money. -/
  own : Bool := false
  active : Bool := true
  amount : String := ""
  /-- Nothing is a text that is no day. -/
  day : Option Nat := none
  method : String := ""
  /-- The number of letters. -/
  note : Nat := 0
  /-- A settlement names a cost. -/
  cost : Bool := false
  undoes : Nat := 0

inductive Refusal | self | conflict | invalid | later | early | missing
  deriving DecidableEq, Repr
def Refusal.code : Refusal → String
  | self => "SELF_APPROVAL" | conflict => "CONFLICT" | invalid => "INVALID" | later => "DAY_AFTER_TODAY"
  | early => "DAY_TOO_EARLY" | missing => "NOT_FOUND"

def methods : List String := ["PIX", "TRANSFER", "CASH", "PAYROLL", "OTHER"]

def amountOf (raw : String) : Option Nat :=
  match Emp1Expense.amounts (some raw.toList) (some raw.toList) with
  | .ok a => if a.2 = 0 then none else some a.2
  | .error _ => none

def dayError (first : Nat) (day : Option Nat) (today : Nat) : Option Refusal :=
  match day with
  | none => some .invalid
  | some d => if first ≤ d ∧ d ≤ today then none else if today < d then some .later else some .early

/-- `AdvanceFacts.Admit`: the exact amount of the new entry. -/
def admit (l : Ledger) (today : Nat) (r : Request) : Except Refusal Nat :=
  if r.own then .error .self
  else if r.seen ≠ l.entries.length then .error .conflict
  else if 280 < r.note ∨ (r.note = 0 ∧ (r.kind = .given ∨ r.kind = .reversal)) then .error .invalid
  else match r.kind with
    | .other => .error .invalid
    | .given => match amountOf r.amount with
      | none => .error .invalid
      | some a =>
        if !r.active || !methods.contains r.method then .error .invalid
        else match dayError 1 r.day today with | some e => .error e | none => .ok a
    | .settlement => match amountOf r.amount with
      | none => .error .invalid
      | some a => if l.open_ < a ∨ r.cost = false then .error .invalid else .ok a
    | .returned => match amountOf r.amount with
      | none => .error .invalid
      | some a =>
        if l.open_ < a ∨ methods.contains r.method = false then .error .invalid
        else match dayError l.givenOn r.day today with | some e => .error e | none => .ok a
    | .reversal => match l.entries.find? fun e => e.id == r.undoes with
      | none => .error .missing
      | some u =>
        if u.kind = .reversal then .error .missing
        else if l.undone u.id then .error .conflict
        else if u.kind = .given ∧ l.open_ ≠ l.given then .error .conflict
        else .ok u.amount

/-- What the new entry changes. -/
def partOf (l : Ledger) (r : Request) : Kind :=
  if r.kind = .reversal then ((l.entries.find? fun e => e.id == r.undoes).map (·.kind)).getD .other else r.kind

/-- One request to one advance. Money that is given again is another advance, and a refused request changes nothing. -/
def step (l : Ledger) (today : Nat) (r : Request) : Ledger :=
  if r.kind = .given ∧ l.entries ≠ [] then l
  else match admit l today r with
    | .error _ => l
    | .ok amount => { entries := l.entries ++ [⟨l.entries.length + 1, r.kind, partOf l r, amount, r.undoes⟩],
                      givenOn := if r.kind = .given then r.day.getD 0 else l.givenOn }

def life (requests : List (Nat × Request)) : Ledger := requests.foldl (fun l r => step l r.1 r.2) {}

/-! ### What an admitted entry is -/

theorem amount_ok {raw : String} {a : Nat} (h : amountOf raw = some a) : 1 ≤ a := by
  unfold amountOf at h
  repeat' split at h
  all_goals simp at h
  omega

theorem day_ok {first : Nat} {day : Option Nat} {today : Nat} (h : dayError first day today = none) :
    ∃ d, day = some d ∧ first ≤ d ∧ d ≤ today := by
  unfold dayError at h
  repeat' split at h
  all_goals simp at h
  rename_i d inside
  exact ⟨d, rfl, inside.1, inside.2⟩

theorem admitted {l : Ledger} {today : Nat} {r : Request} {a : Nat} (h : admit l today r = .ok a) :
    r.own = false ∧ r.seen = l.entries.length ∧ r.note ≤ 280 ∧ (r.kind = .given ∨ r.kind = .reversal → 1 ≤ r.note)
      ∧ match r.kind with
        | .other => False
        | .given => 1 ≤ a ∧ r.active = true ∧ r.method ∈ methods ∧ ∃ d, r.day = some d ∧ 1 ≤ d ∧ d ≤ today
        | .settlement => 1 ≤ a ∧ (a : Int) ≤ l.open_ ∧ r.cost = true
        | .returned => 1 ≤ a ∧ (a : Int) ≤ l.open_ ∧ r.method ∈ methods
            ∧ ∃ d, r.day = some d ∧ l.givenOn ≤ d ∧ d ≤ today
        | .reversal => ∃ u ∈ l.entries, l.entries.find? (fun e => e.id == r.undoes) = some u ∧ u.id = r.undoes
            ∧ u.kind ≠ .reversal ∧ l.undone u.id = false ∧ u.amount = a ∧ (u.kind = .given → l.open_ = l.given) := by
  unfold admit at h
  split at h
  · cases h
  · rename_i own
    split at h
    · cases h
    · rename_i seen
      split at h
      · cases h
      · rename_i note
        refine ⟨by simpa using own, by simpa using seen, by omega, ?_, ?_⟩
        · intro k
          have : r.note ≠ 0 := fun z => note (.inr ⟨z, k⟩)
          omega
        · cases k : r.kind <;> simp only [k] at h ⊢
          · split at h
            · cases h
            · rename_i b amount
              split at h
              · cases h
              · rename_i who
                split at h
                · cases h
                · rename_i day
                  cases h
                  simp only [Bool.or_eq_true, not_or, Bool.not_eq_true', Bool.not_eq_false, List.contains_eq_mem,
                    decide_eq_true_eq] at who
                  exact ⟨amount_ok amount, by simpa using who.1, by simpa using who.2, day_ok day⟩
          · split at h
            · cases h
            · rename_i b amount
              split at h
              · cases h
              · rename_i inside
                cases h
                exact ⟨amount_ok amount, by omega, by simpa using fun c => inside (.inr c)⟩
          · split at h
            · cases h
            · rename_i b amount
              split at h
              · cases h
              · rename_i inside
                split at h
                · cases h
                · rename_i day
                  cases h
                  refine ⟨amount_ok amount, by omega, ?_, day_ok day⟩
                  have : ¬ methods.contains r.method = false := fun c => inside (.inr c)
                  simpa using this
          · split at h
            · cases h
            · rename_i u found
              split at h
              · cases h
              · rename_i kind
                split at h
                · cases h
                · rename_i fresh
                  split at h
                  · cases h
                  · rename_i unused
                    cases h
                    refine ⟨u, List.mem_of_find?_eq_some found, found, by simpa using List.find?_some found, kind,
                      by simpa using fresh, rfl, fun g => ?_⟩
                    exact Decidable.not_not.mp fun ne => unused ⟨g, ne⟩
          · cases h

/-- Money is given to an active employee, from one centavo, on a real day that has come, by a known means and with a
reason. -/
@[rule "B-BR-EMP-770"]
theorem money_is_given_to_an_active_employee_with_a_reason (l : Ledger) (today : Nat) (r : Request) (a : Nat)
    (kind : r.kind = .given) (h : admit l today r = .ok a) :
    1 ≤ a ∧ r.active = true ∧ r.method ∈ methods ∧ 1 ≤ r.note ∧ r.note ≤ 280
      ∧ ∃ d, r.day = some d ∧ 1 ≤ d ∧ d ≤ today := by
  obtain ⟨_, _, long, why, rest⟩ := admitted h
  simp only [kind] at rest
  exact ⟨rest.1, rest.2.1, rest.2.2.1, why (.inl kind), long, rest.2.2.2⟩

/-- Whoever received the money records nothing of it, whatever the request and the roles. -/
@[rule "B-BR-EMP-776"]
theorem nobody_records_their_own_advance (l : Ledger) (today : Nat) (r : Request) (own : r.own = true) :
    admit l today r = .error .self ∧ step l today r = l := by
  have no : admit l today r = .error .self := by simp [admit, own]
  exact ⟨no, by simp [step, no]⟩

/-- Money that comes back is at most what is open, on a day from the giving to today, by a known means. -/
@[rule "B-BR-EMP-773"]
theorem what_comes_back_is_at_most_what_is_open (l : Ledger) (today : Nat) (r : Request) (a : Nat)
    (kind : r.kind = .returned) (h : admit l today r = .ok a) :
    1 ≤ a ∧ (a : Int) ≤ l.open_ ∧ r.method ∈ methods ∧ ∃ d, r.day = some d ∧ l.givenOn ≤ d ∧ d ≤ today := by
  have := (admitted h).2.2.2.2
  simpa only [kind] using this

/-- A settlement pays at most what is open in the advance and at most what the company still owes for the cost, over the
last revision of both. The payment of the reimbursement is judged by its own ledger, with the same amount. -/
@[rule "B-BR-EMP-772"]
theorem a_settlement_never_passes_the_advance_nor_the_debt (l : Ledger) (today : Nat) (r : Request) (a : Nat)
    (cost : Emp6Money.Ledger) (payment : Emp6Money.Request) (kind : r.kind = .settlement)
    (h : admit l today r = .ok a) (paid : Emp6Money.admit cost payment = .ok (.payment, a)) :
    1 ≤ a ∧ (a : Int) ≤ l.open_ ∧ (a : Int) ≤ cost.due - Emp6Money.balance cost.entries ∧ r.cost = true
      ∧ r.seen = l.entries.length ∧ payment.seen = cost.revision := by
  have advance := admitted h
  have rest := advance.2.2.2.2
  simp only [kind] at rest
  obtain ⟨_, seen, _, owed, _⟩ := Emp6Money.paid paid
  exact ⟨rest.1, rest.2.1, owed, rest.2.2, advance.2.1, seen⟩

/-! ### The balance after any life -/

/-- What an entry still weighs: nothing after it was undone. -/
def weight (l : List Entry) (part : Kind) (e : Entry) : Nat :=
  if e.kind = part ∧ (l.any fun x => x.kind == .reversal && x.undoes == e.id) = false then e.amount else 0

def live (part : Kind) (l : List Entry) : Nat := (l.map (weight l part)).sum

structure Sound (l : List Entry) : Prop where
  ids : (l.map (·.id)).Nodup
  within_ : ∀ e ∈ l, e.id ≤ l.length
  names : ∀ e ∈ l, e.kind = .reversal → ∃ u ∈ l, u.id = e.undoes ∧ u.kind ≠ .reversal
  once : (l.filter (·.kind == .reversal)).Pairwise fun a b => a.undoes ≠ b.undoes
  sums : ∀ part, part ≠ .reversal → total part l = live part l
  fits : live .settlement l + live .returned l ≤ live .given l

theorem sum_without (f : Entry → Nat) (id : Nat) (l : List Entry) (u : Entry) (mem : u ∈ l) (named : u.id = id)
    (distinct : (l.map (·.id)).Nodup) : (l.map fun e => if e.id = id then 0 else f e).sum + f u = (l.map f).sum := by
  induction l with
  | nil => simp at mem
  | cons a rest ih =>
    simp only [List.map_cons, List.nodup_cons, List.sum_cons] at distinct ⊢
    rcases List.mem_cons.mp mem with here | far
    · subst here
      have others : (rest.map fun e => if e.id = id then 0 else f e) = rest.map f :=
        List.map_congr_left fun e he => by
          have : e.id ≠ id := fun same => distinct.1 (List.mem_map.mpr ⟨e, he, by omega⟩)
          simp [this]
      simp only [named, ite_true, others]; omega
    · have : a.id ≠ id := fun same => distinct.1 (List.mem_map.mpr ⟨u, far, by omega⟩)
      have := ih far distinct.2
      simp only [‹a.id ≠ id›, ite_false]; omega

theorem weight_append (l : List Entry) (x e : Entry) (part : Kind) :
    weight (l ++ [x]) part e = if x.kind = .reversal ∧ e.id = x.undoes then 0 else weight l part e := by
  unfold weight
  simp only [List.any_append, List.any_cons, List.any_nil, Bool.or_false, Bool.or_eq_false_iff, Bool.and_eq_false_iff,
    beq_eq_false_iff_ne, ne_eq]
  by_cases r : x.kind = .reversal <;> by_cases n : x.undoes = e.id <;> simp [r, n, Ne.symm] <;> grind

theorem total_append (part : Kind) (l : List Entry) (x : Entry) : total part (l ++ [x]) = total part l +
    (if x.part = part then (if x.kind = .reversal then -(x.amount : Int) else (x.amount : Int)) else 0) := by
  simp [total, List.sum_append]

/-- Every entry that is not a reversal is new, so it weighs all of its amount and changes no other one. -/
theorem sound_add {l : List Entry} (s : Sound l) (kind : Kind) (amount undoes : Nat) (plain : kind ≠ .reversal)
    (fits : (if kind = .settlement ∨ kind = .returned then amount else 0) + live .settlement l + live .returned l
      ≤ live .given l) : Sound (l ++ [⟨l.length + 1, kind, kind, amount, undoes⟩]) := by
  have never : (l.any fun x => x.kind == .reversal && x.undoes == l.length + 1) = false := by
    apply Bool.eq_false_iff.mpr
    intro h
    obtain ⟨e, mem, ok⟩ := List.any_eq_true.mp h
    simp only [Bool.and_eq_true, beq_iff_eq] at ok
    obtain ⟨u, there, id, _⟩ := s.names e mem ok.1
    have := s.within_ u there
    omega
  have adds : ∀ part, live part (l ++ [⟨l.length + 1, kind, kind, amount, undoes⟩])
      = live part l + if kind = part then amount else 0 := by
    intro part
    have old : (l.map (weight (l ++ [⟨l.length + 1, kind, kind, amount, undoes⟩]) part)) = l.map (weight l part) :=
      List.map_congr_left fun e _ => by rw [weight_append]; simp [plain]
    simp only [live, List.map_append, List.map_cons, List.map_nil, List.sum_append, old, List.sum_cons, List.sum_nil,
      weight_append, plain, false_and, ite_false, Nat.add_zero, Nat.add_left_cancel_iff]
    unfold weight
    simp only [never, and_true]
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · simp only [List.map_append, List.map_cons, List.map_nil]
    refine List.nodup_append.mpr ⟨s.ids, by simp, fun a ha b hb => ?_⟩
    obtain ⟨e, mem, id⟩ := List.mem_map.mp ha
    have := s.within_ e mem
    simp only [List.mem_singleton] at hb
    omega
  · intro e mem
    simp only [List.length_append, List.length_cons, List.length_nil]
    rcases List.mem_append.mp mem with old | new
    · have := s.within_ e old; omega
    · simp only [List.mem_singleton] at new; subst new; simp
  · intro e mem r
    rcases List.mem_append.mp mem with old | new
    · obtain ⟨u, there, rest⟩ := s.names e old r
      exact ⟨u, List.mem_append_left _ there, rest⟩
    · simp only [List.mem_singleton] at new; subst new; exact absurd r plain
  · have : ((⟨l.length + 1, kind, kind, amount, undoes⟩ : Entry).kind == .reversal) = false := by simpa using plain
    simp only [List.filter_append, List.filter_cons, List.filter_nil, this, Bool.false_eq_true, ite_false,
      List.append_nil]
    exact s.once
  · intro part some_
    rw [total_append, adds, s.sums part some_]
    simp only [plain, ite_false]
    split <;> simp
  · rw [adds, adds, adds]
    cases kind <;> simp_all <;> omega

/-- A reversal takes the whole amount of one entry that still weighed. -/
theorem sound_undo {l : List Entry} (s : Sound l) (u : Entry) (mem : u ∈ l) (plain : u.kind ≠ .reversal)
    (fresh : (l.any fun x => x.kind == .reversal && x.undoes == u.id) = false)
    (unused : u.kind = .given → live .settlement l + live .returned l = 0) :
    Sound (l ++ [⟨l.length + 1, .reversal, u.kind, u.amount, u.id⟩]) ∧ ∀ part, part ≠ .reversal →
      live part (l ++ [⟨l.length + 1, .reversal, u.kind, u.amount, u.id⟩]) + (if u.kind = part then u.amount else 0)
        = live part l := by
  have takes : ∀ part, part ≠ .reversal →
      live part (l ++ [⟨l.length + 1, .reversal, u.kind, u.amount, u.id⟩]) + (if u.kind = part then u.amount else 0)
        = live part l := by
    intro part some_
    have old : (l.map (weight (l ++ [⟨l.length + 1, .reversal, u.kind, u.amount, u.id⟩]) part))
        = l.map fun e => if e.id = u.id then 0 else weight l part e :=
      List.map_congr_left fun e _ => by rw [weight_append]; simp
    have itself : weight l part u = if u.kind = part then u.amount else 0 := by simp [weight, fresh]
    have none_ : weight (l ++ [⟨l.length + 1, .reversal, u.kind, u.amount, u.id⟩]) part
        ⟨l.length + 1, .reversal, u.kind, u.amount, u.id⟩ = 0 := by
      unfold weight; simp [Ne.symm some_]
    simp only [live, List.map_append, List.map_cons, List.map_nil, List.sum_append, old, List.sum_cons, List.sum_nil,
      none_, Nat.add_zero, ← itself]
    exact sum_without (weight l part) u.id l u mem rfl s.ids
  refine ⟨⟨?_, ?_, ?_, ?_, ?_, ?_⟩, takes⟩
  · simp only [List.map_append, List.map_cons, List.map_nil]
    refine List.nodup_append.mpr ⟨s.ids, by simp, fun a ha b hb => ?_⟩
    obtain ⟨e, there, id⟩ := List.mem_map.mp ha
    have := s.within_ e there
    simp only [List.mem_singleton] at hb
    omega
  · intro e there
    simp only [List.length_append, List.length_cons, List.length_nil]
    rcases List.mem_append.mp there with old | new
    · have := s.within_ e old; omega
    · simp only [List.mem_singleton] at new; subst new; simp
  · intro e there r
    rcases List.mem_append.mp there with old | new
    · obtain ⟨w, inside, rest⟩ := s.names e old r
      exact ⟨w, List.mem_append_left _ inside, rest⟩
    · simp only [List.mem_singleton] at new; subst new
      exact ⟨u, List.mem_append_left _ mem, rfl, plain⟩
  · simp only [List.filter_append, List.filter_cons, List.filter_nil, beq_self_eq_true, ite_true]
    refine List.pairwise_append.mpr ⟨s.once, by simp, fun a ha b hb => ?_⟩
    simp only [List.mem_singleton] at hb; subst hb
    obtain ⟨there, r⟩ := List.mem_filter.mp ha
    intro same
    have := List.any_eq_false.mp fresh a there
    simp only [beq_iff_eq] at r same
    simp [r, same] at this
  · intro part some_
    have := takes part some_
    rw [total_append, s.sums part some_]
    dsimp only
    split <;> simp_all <;> omega
  · have a := takes .settlement (by simp)
    have b := takes .returned (by simp)
    have c := takes .given (by simp)
    have := s.fits
    cases k : u.kind <;> simp only [k, reduceCtorEq, ite_false, ite_true, forall_const] at a b c unused <;> omega

theorem step_sound (l : Ledger) (today : Nat) (r : Request) (s : Sound l.entries) :
    Sound (step l today r).entries := by
  unfold step
  split
  · exact s
  · rename_i again
    split
    · exact s
    · rename_i a h
      have ok := (admitted h).2.2.2.2
      have opened : l.open_ = live .given l.entries - live .settlement l.entries - live .returned l.entries := by
        simp only [Ledger.open_, Ledger.given, Ledger.settled, Ledger.returned, s.sums _ (by simp : Kind.given ≠ _),
          s.sums _ (by simp : Kind.settlement ≠ _), s.sums _ (by simp : Kind.returned ≠ _)]
      cases k : r.kind with
      | other => simp [k] at ok
      | given =>
        simp only [partOf, k, reduceCtorEq, ite_false]
        exact sound_add s .given a r.undoes (by simp) (by simpa using s.fits)
      | settlement =>
        simp only [k] at ok
        simp only [partOf, k, reduceCtorEq, ite_false]
        exact sound_add s .settlement a r.undoes (by simp) (by simp only [true_or, ite_true]; omega)
      | returned =>
        simp only [k] at ok
        simp only [partOf, k, reduceCtorEq, ite_false]
        exact sound_add s .returned a r.undoes (by simp) (by simp only [or_true, ite_true]; omega)
      | reversal =>
        simp only [k] at ok
        obtain ⟨u, mem, found, id, plain, fresh, amount, unused⟩ := ok
        have : partOf l r = u.kind := by simp [partOf, k, found]
        simp only [this, ← amount, ← id]
        refine (sound_undo s u mem plain fresh fun g => ?_).1
        have := unused g
        rw [opened, Ledger.given, s.sums _ (by simp)] at this
        omega

theorem life_sound (requests : List (Nat × Request)) : Sound (life requests).entries := by
  have start : Sound ({} : Ledger).entries :=
    ⟨by simp, by simp, by simp, by simp, by simp [total, live], by simp [live]⟩
  have : ∀ l : Ledger, Sound l.entries → Sound (requests.foldl (fun l r => step l r.1 r.2) l).entries := by
    induction requests with
    | nil => exact fun _ s => s
    | cons r rest ih => exact fun l s => ih _ (step_sound l r.1 r.2 s)
  exact this _ start

/-- After any life of an advance, what was given is exactly what was settled, came back and is open, and no part is
negative or above what was given. -/
@[rule "B-BR-EMP-771"]
theorem the_balance_is_exact_after_any_life (requests : List (Nat × Request)) :
    let l := life requests
    l.given = l.settled + l.returned + l.open_ ∧ 0 ≤ l.settled ∧ 0 ≤ l.returned ∧ 0 ≤ l.open_
      ∧ l.settled ≤ l.given ∧ l.returned ≤ l.given ∧ l.open_ ≤ l.given := by
  have s := life_sound requests
  have := s.fits
  simp only [Ledger.open_, Ledger.given, Ledger.settled, Ledger.returned, s.sums _ (by simp : Kind.given ≠ _),
    s.sums _ (by simp : Kind.settlement ≠ _), s.sums _ (by simp : Kind.returned ≠ _)]
  omega

inductive State | paid | partly | accounted | cancelled
  deriving DecidableEq, Repr
def State.code : State → String
  | paid => "PAID" | partly => "PARTIALLY_ACCOUNTED" | accounted => "ACCOUNTED" | cancelled => "CANCELLED"

/-- `StateOfAdvance`. -/
def state (handed waits : Int) : State :=
  if handed = 0 then .cancelled else if waits = 0 then .accounted else if waits = handed then .paid else .partly

/-- The state says where the money is: untouched, in part, all accounted for, or never given. -/
@[rule "B-BR-EMP-771"]
theorem the_state_says_where_the_money_is (requests : List (Nat × Request)) :
    let l := life requests
    (state l.given l.open_ = .cancelled ↔ l.given = 0)
      ∧ (state l.given l.open_ = .paid ↔ 0 < l.given ∧ l.settled = 0 ∧ l.returned = 0)
      ∧ (state l.given l.open_ = .accounted ↔ 0 < l.given ∧ l.settled + l.returned = l.given)
      ∧ (state l.given l.open_ = .partly ↔ 0 < l.open_ ∧ 0 < l.settled + l.returned) := by
  have := the_balance_is_exact_after_any_life requests
  simp only at this ⊢
  unfold state
  refine ⟨?_, ?_, ?_, ?_⟩ <;> repeat' split
  all_goals simp only [reduceCtorEq, false_iff, true_iff, not_and] <;> omega

/-- In any life each entry is undone at most once. -/
@[rule "B-BR-EMP-774"]
theorem an_entry_is_undone_once (requests : List (Nat × Request)) :
    ((life requests).entries.filter (·.kind == .reversal)).Pairwise fun a b => a.undoes ≠ b.undoes :=
  (life_sound requests).once

/-- A request only adds an entry: nothing that was recorded changes or goes away. -/
@[rule "B-BR-EMP-774"]
theorem no_entry_is_changed_or_deleted (l : Ledger) (today : Nat) (r : Request) :
    ∃ more, (step l today r).entries = l.entries ++ more ∧ more.length ≤ 1 := by
  unfold step
  split
  · exact ⟨[], by simp⟩
  · split
    · exact ⟨[], by simp⟩
    · exact ⟨_, rfl, by simp⟩

/-- A reversal has a reason and names an entry that is not a reversal and was not undone. It gives back the whole amount
of that entry, and the giving is undone only while nothing of it was settled or came back. -/
@[rule "B-BR-EMP-774"]
theorem a_reversal_gives_the_whole_amount_back (requests : List (Nat × Request)) (today : Nat) (r : Request) (a : Nat)
    (kind : r.kind = .reversal) (h : admit (life requests) today r = .ok a) :
    let before := life requests
    let after := step before today r
    1 ≤ r.note ∧ ∃ u ∈ before.entries, u.id = r.undoes ∧ u.kind ≠ .reversal ∧ before.undone u.id = false ∧ u.amount = a
      ∧ (u.kind = .settlement → after.open_ = before.open_ + a ∧ after.settled = before.settled - a)
      ∧ (u.kind = .returned → after.open_ = before.open_ + a ∧ after.returned = before.returned - a)
      ∧ (u.kind = .given → before.settled = 0 ∧ before.returned = 0) := by
  have s := life_sound requests
  have balance := the_balance_is_exact_after_any_life requests
  simp only at balance ⊢
  obtain ⟨_, _, _, why, rest⟩ := admitted h
  simp only [kind] at rest
  obtain ⟨u, mem, found, id, plain, fresh, amount, unused⟩ := rest
  have part : partOf (life requests) r = u.kind := by simp [partOf, kind, found]
  have after : (step (life requests) today r).entries
      = (life requests).entries ++ [⟨(life requests).entries.length + 1, .reversal, u.kind, u.amount, u.id⟩] := by
    simp [step, kind, h, part, amount, id]
  refine ⟨why (.inr kind), u, mem, id, plain, fresh, amount, ?_, ?_, ?_⟩
  · intro k
    simp only [Ledger.open_, Ledger.given, Ledger.settled, Ledger.returned, after, total_append, k, reduceCtorEq,
      ite_false, ite_true]
    omega
  · intro k
    simp only [Ledger.open_, Ledger.given, Ledger.settled, Ledger.returned, after, total_append, k, reduceCtorEq,
      ite_false, ite_true]
    omega
  · intro k
    have := unused k
    omega

/-! ### Cases -/

def entry (id : Nat) (kind : Kind) (amount : Nat) : Entry := ⟨id, kind, kind, amount, 0⟩

/-- 500.00 given; 32.50 settled; 100.00 came back and that was undone. -/
def used : Ledger := { givenOn := 10, entries :=
  [entry 1 .given 50000, entry 2 .settlement 3250, entry 3 .returned 10000, ⟨4, .reversal, .returned, 10000, 3⟩] }
def untouched : Ledger := { givenOn := 10, entries := [entry 1 .given 50000] }
/-- The settlement was undone, so the giving can be undone too. -/
def free : Ledger := { givenOn := 10, entries :=
  [entry 1 .given 50000, entry 2 .settlement 3250, ⟨3, .reversal, .settlement, 3250, 2⟩] }
def cancelled : Ledger := { givenOn := 10, entries := [entry 1 .given 50000, ⟨2, .reversal, .given, 50000, 1⟩] }

def give : Request :=
  { kind := .given, seen := 0, amount := "50000", day := some 20, method := "PIX", note := 9 }
def settle : Request := { kind := .settlement, seen := 4, amount := "46750", cost := true }
def back : Request := { kind := .returned, seen := 4, amount := "46750", day := some 15, method := "CASH" }
def undo : Request := { kind := .reversal, seen := 4, note := 9, undoes := 2 }

def Entry.json (e : Entry) : Json := Json.mkObj [("id", e.id), ("kind", e.kind.code), ("part", e.part.code),
  ("amount", e.amount), ("undoes", e.undoes)]

def requestJson (r : Request) : Json := Json.mkObj [("kind", r.kind.code), ("seen", r.seen), ("own", r.own),
  ("active", r.active), ("amount", r.amount), ("method", r.method), ("note", r.note), ("cost", r.cost),
  ("undoes", r.undoes), ("day", match r.day with | none => Json.null | some d => toJson d)]

/-- Today is day 20. -/
def case_ (l : Ledger) (r : Request) : Json :=
  let answer : List (String × Json) := match admit l 20 r with
    | .ok a => [("answer", "ADMITTED"), ("amount", a)]
    | .error e => [("answer", e.code), ("amount", (0 : Nat))]
  vector (Json.mkObj [("given", toJson l.given), ("open", toJson l.open_), ("given_on", l.givenOn),
    ("entries", Json.arr (l.entries.map (·.json)).toArray), ("request", requestJson r)]) (Json.mkObj answer)

def admitCases : Array Json := Id.run do
  let mut out := #[]
  for r in [give, settle, back, undo] do
    let l := if r.kind = .given then {} else used
    let limit := if r.kind = .given then 1000000000000 else 46750
    for amount in ["", "0", "1", "-1", "10.5", "01", toString limit, toString (limit + 1)] do
      out := out.push (case_ l { r with amount })
    for day in [none, some 0, some 1, some 9, some 10, some 20, some 21] do
      out := out.push (case_ l { r with day })
    for method in methods ++ ["", "CHEQUE", "pix"] do
      out := out.push (case_ l { r with method })
    for note in [0, 1, 280, 281] do
      out := out.push (case_ l { r with note })
    for seen in [0, 3, 4, 5] do
      out := out.push (case_ l { r with seen })
    out := out ++ #[case_ l { r with own := true }, case_ l { r with own := true, seen := 9 },
      case_ l { r with own := true, active := false }, case_ l { r with active := false },
      case_ l { r with cost := !r.cost }, case_ l { r with kind := .other }]
  for l in [untouched, used, free, cancelled] do
    for undoes in List.range 6 do
      out := out.push (case_ l { undo with seen := l.entries.length, undoes })
    for r in [settle, back] do
      for amount in ["1", "46750", "50000", "50001"] do
        out := out.push (case_ l { r with seen := l.entries.length, amount })
  return out

def stateCases : Array Json := ([(0, 0), (50000, 50000), (50000, 49999), (50000, 1), (50000, 0), (1, 1), (1, 0)].map
  fun ((handed, waits) : Nat × Nat) => vector (Json.mkObj [("given", handed), ("open", waits)])
    (state handed waits).code).toArray

def vectors : List Vectors := [
  ⟨"emp7/advance-entry", ["B-BR-EMP-770", "B-BR-EMP-772", "B-BR-EMP-773", "B-BR-EMP-774", "B-BR-EMP-776"],
    admitCases⟩,
  ⟨"emp7/advance-state", ["B-BR-EMP-771"], stateCases⟩]

end Abastevo.Emp7Advance

import Abastevo.Kernel.Contract

/-! What the company still owes a supplier (`docs/enterprise/contract.md`, B-BR-EMP-820 to 828 and 846). Amounts are
centavos. Days are numbers, and day 1 is 2000-01-01. -/

namespace Abastevo.Emp8Payable

open Lean

inductive Refusal | invalid | conflict | later | early | missing
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | invalid => "INVALID" | conflict => "CONFLICT" | later => "AFTER_TODAY" | early => "TOO_EARLY"
  | missing => "NOT_FOUND"

def ceiling : Nat := 1000000000000

/-! ### The day of money that changed hands (`admitDay`, `dayProblem` of the panel) -/

/-- Nothing is a text that is no day. -/
def dayError (first : Nat) (day : Option Nat) (today : Nat) : Option Refusal := match day with
  | none => some .invalid
  | some d => if today < d then some .later else if d < first then some .early else none

/-- A day is accepted exactly between its record and the today of the company. -/
@[rule "B-BR-EMP-846"]
theorem a_day_is_accepted_from_its_record_to_today (first today : Nat) (day : Option Nat) :
    dayError first day today = none ↔ ∃ d, day = some d ∧ first ≤ d ∧ d ≤ today := by
  unfold dayError
  split
  · simp
  · rename_i d
    constructor
    · intro h
      refine ⟨d, rfl, ?_⟩
      split at h
      · simp at h
      · split at h
        · simp at h
        · omega
    · rintro ⟨x, e, a, b⟩
      cases e
      have : ¬ today < d := by omega
      have : ¬ d < first := by omega
      simp [*]

/-- The civil day of an instant, in minutes, in a zone with this offset. -/
def dayIn (offset : Int) (minute : Int) : Int := (minute + offset) / 1440

/-- The day changes at midnight in the zone of the company, wherever the person is. -/
@[rule "B-BR-EMP-846"]
theorem the_day_changes_at_midnight_of_the_company (offset minute day : Int) :
    dayIn offset minute = day ↔ day * 1440 ≤ minute + offset ∧ minute + offset < (day + 1) * 1440 := by
  unfold dayIn
  omega

/-! ### The state (`StateOfPayable`) -/

inductive State | open_ | partially | settled | overpaid | cancelled
  deriving DecidableEq, Repr

def State.code : State → String
  | open_ => "OPEN" | partially => "PARTIALLY_SETTLED" | settled => "SETTLED" | overpaid => "OVERPAID"
  | cancelled => "CANCELLED"

def stateOf (owed paid : Int) (cancelled : Bool) : State :=
  if cancelled then .cancelled
  else if owed < paid then .overpaid
  else if paid = owed then .settled
  else if paid = 0 then .open_ else .partially

/-! ### One payable and its commands (`PayableFacts.Admit`) -/

inductive Kind | payment | reversal | cancellation | other
  deriving DecidableEq, Repr

def Kind.code : Kind → String
  | payment => "PAYMENT" | reversal => "REVERSAL" | cancellation => "CANCELLATION" | other => "OTHER"

/-- One entry after the record, which is number 1. `undoes` is the payment that a reversal names. -/
structure Entry where
  id : Nat
  kind : Kind
  amount : Nat
  undoes : Nat := 0
  deriving DecidableEq, Repr

abbrev Book := List Entry

/-- The view `org_payables`: payments less reversals. -/
def paid (b : Book) : Int :=
  (b.map fun e => match e.kind with | .payment => (e.amount : Int) | .reversal => -(e.amount : Int) | _ => 0).sum

def cancelled (b : Book) : Bool := b.any fun e => e.kind == .cancellation

/-- Some reversal names this payment. -/
def undone (b : Book) (id : Nat) : Bool := b.any fun e => e.kind == .reversal && e.undoes == id

/-- `cost` is what the expenses cost now. A cancelled payable owes nothing. -/
def owed (b : Book) (cost : Nat) : Int := if cancelled b then 0 else cost

structure Command where
  kind : Kind := .payment
  seen : Nat := 1
  amount : Nat := 100
  day : Option Nat := some 10
  method : String := "PIX"
  /-- The length of the note. -/
  note : Nat := 5
  undoes : Nat := 0
  deriving DecidableEq, Repr

/-- What the world says when a command arrives. -/
structure Now where
  cost : Nat := 1000
  first : Nat := 5
  today : Nat := 20
  deriving DecidableEq, Repr

def methods : List String := ["PIX", "TRANSFER", "BANK_SLIP", "CARD", "CASH", "OTHER"]

def payment (b : Book) (id : Nat) : Option Entry := b.find? fun e => e.kind == .payment && e.id == id

def admit (b : Book) (n : Now) (c : Command) : Except Refusal Nat :=
  if c.seen ≠ b.length + 1 ∨ cancelled b = true then .error .conflict
  else if 280 < c.note ∨ (c.note = 0 ∧ c.kind ≠ .payment) then .error .invalid
  else match c.kind with
    | .payment =>
      if c.amount = 0 ∨ ceiling < c.amount ∨ owed b n.cost - paid b < c.amount ∨ c.method ∉ methods then .error .invalid
      else match dayError n.first c.day n.today with
        | some e => .error e
        | none => .ok c.amount
    | .reversal => if undone b c.undoes then .error .conflict else match payment b c.undoes with
      | some e => .ok e.amount
      | none => .error .missing
    | .cancellation => if paid b ≠ 0 then .error .conflict else .ok 0
    | .other => .error .invalid

/-- A refused command stores nothing. -/
def step (b : Book) (w : Now × Command) : Book := match admit b w.1 w.2 with
  | .ok amount => b ++ [⟨b.length + 2, w.2.kind, amount, w.2.undoes⟩]
  | .error _ => b

/-- Any commands, while the costs and the days change between them. -/
def life (work : List (Now × Command)) : Book := work.foldl step []

/-! ### What an admitted command is -/

theorem seen_now {b : Book} {n : Now} {c : Command} {a : Nat} (h : admit b n c = .ok a) :
    c.seen = b.length + 1 ∧ cancelled b = false ∧ c.note ≤ 280 ∧ (c.kind ≠ .payment → 1 ≤ c.note) := by
  unfold admit at h
  split at h
  · simp at h
  · rename_i screen
    split at h
    · simp at h
    · rename_i note
      simp only [not_or, Decidable.not_not, Bool.not_eq_true] at screen
      refine ⟨screen.1, screen.2, by omega, fun k => ?_⟩
      have : c.note ≠ 0 := fun z => note (.inr ⟨z, k⟩)
      omega

theorem paid_now {b : Book} {n : Now} {c : Command} {a : Nat} (k : c.kind = .payment) (h : admit b n c = .ok a) :
    a = c.amount ∧ 1 ≤ a ∧ paid b + a ≤ owed b n.cost ∧ c.method ∈ methods ∧ dayError n.first c.day n.today = none := by
  unfold admit at h
  simp only [k] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i inside
        split at h
        · simp at h
        · rename_i day
          simp only [Except.ok.injEq] at h
          subst h
          have m : c.method ∈ methods := Decidable.byContradiction fun w => inside (.inr (.inr (.inr w)))
          exact ⟨rfl, by omega, by omega, m, day⟩

theorem reversed_now {b : Book} {n : Now} {c : Command} {a : Nat} (k : c.kind = .reversal) (h : admit b n c = .ok a) :
    undone b c.undoes = false ∧ ∃ e, payment b c.undoes = some e ∧ e.amount = a := by
  unfold admit at h
  simp only [k] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i free
        split at h
        · rename_i e found
          simp only [Except.ok.injEq] at h
          exact ⟨by simpa using free, e, found, h⟩
        · simp at h

theorem cancelled_now {b : Book} {n : Now} {c : Command} {a : Nat} (k : c.kind = .cancellation)
    (h : admit b n c = .ok a) : paid b = 0 ∧ a = 0 := by
  unfold admit at h
  simp only [k] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i zero
        simp only [Except.ok.injEq] at h
        exact ⟨by simpa using zero, h.symm⟩

theorem never_other {b : Book} {n : Now} {c : Command} {a : Nat} (h : admit b n c = .ok a) : c.kind ≠ .other := by
  intro k
  unfold admit at h
  simp only [k] at h
  split at h
  · simp at h
  · split at h <;> simp at h

/-! ### The ledger stays exact -/

/-- What stands of the payments: each one that no reversal undid, whole. -/
def standing (b : Book) : Int :=
  (b.map fun e => if e.kind = .payment ∧ undone b e.id = false then (e.amount : Int) else 0).sum

/-- Entries are numbered in order, and a reversal names an earlier payment. -/
structure Sound (b : Book) : Prop where
  numbered : ∀ e ∈ b, e.id < b.length + 2
  distinct : (b.map Entry.id).Nodup
  named : ∀ e ∈ b, e.kind = .reversal → e.undoes < b.length + 2

theorem without_one (b : Book) (p : Entry → Bool) (u : Entry) (at_ : u ∈ b) (d : (b.map Entry.id).Nodup) :
    (b.map fun e => if p e ∧ e.id ≠ u.id then (e.amount : Int) else 0).sum
      = (b.map fun e => if p e then (e.amount : Int) else 0).sum - (if p u then (u.amount : Int) else 0) := by
  induction b with
  | nil => simp at at_
  | cons e rest ih =>
    simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at d
    simp only [List.map_cons, List.sum_cons]
    rcases List.mem_cons.mp at_ with same | later
    · subst same
      have rest_same : (rest.map fun e => if p e = true ∧ e.id ≠ u.id then (e.amount : Int) else 0)
          = rest.map fun e => if p e = true then (e.amount : Int) else 0 := by
        apply List.map_congr_left
        intro x hx
        have := d.1 x hx
        simp [this]
      rw [rest_same]
      simp only [ne_eq, not_true_eq_false, and_false, ite_false]
      omega
    · have other : e.id ≠ u.id := fun w => d.1 u later w.symm
      rw [ih later d.2]
      simp only [other, ne_eq, not_false_eq_true, and_true]
      omega

theorem undone_append (b : Book) (e : Entry) (id : Nat) :
    undone (b ++ [e]) id = (undone b id || (e.kind == .reversal && e.undoes == id)) := by simp [undone]

theorem no_reversal_changes_nothing (b : Book) (e : Entry) (k : e.kind ≠ .reversal) :
    (b.map fun x => if x.kind = .payment ∧ undone (b ++ [e]) x.id = false then (x.amount : Int) else 0).sum =
        standing b := by
  have : ∀ id, undone (b ++ [e]) id = undone b id := by intro id; simp [undone_append, k]
  simp [this, standing]

theorem step_sound (b : Book) (w : Now × Command) (s : Sound b) (exact_ : paid b = standing b) :
    Sound (step b w) ∧ paid (step b w) = standing (step b w) := by
  unfold step
  split
  · rename_i a ok
    generalize new : (⟨b.length + 2, w.2.kind, a, w.2.undoes⟩ : Entry) = e
    have id_ : e.id = b.length + 2 := by rw [← new]
    have kind_ : e.kind = w.2.kind := by rw [← new]
    have amount_ : e.amount = a := by rw [← new]
    have undoes_ : e.undoes = w.2.undoes := by rw [← new]
    have fresh : undone b e.id = false := by
      cases f : undone b e.id with
      | false => rfl
      | true =>
        simp only [undone, List.any_eq_true, Bool.and_eq_true, beq_iff_eq] at f
        obtain ⟨x, hx, k, u⟩ := f
        have := s.named x hx k
        omega
    have sound : Sound (b ++ [e]) := by
      refine ⟨?_, ?_, ?_⟩
      · intro x hx
        simp only [List.length_append, List.length_singleton]
        rcases List.mem_append.mp hx with old | last
        · have := s.numbered x old; omega
        · rw [List.mem_singleton.mp last]; omega
      · simp only [List.map_append, List.map_cons, List.map_nil]
        refine List.nodup_append.mpr ⟨s.distinct, by simp, ?_⟩
        intro x hx y hy same
        obtain ⟨z, hz, eq⟩ := List.mem_map.mp hx
        have := s.numbered z hz
        have : y = e.id := by simpa using hy
        omega
      · intro x hx k
        simp only [List.length_append, List.length_singleton]
        rcases List.mem_append.mp hx with old | last
        · have := s.named x old k; omega
        · rw [List.mem_singleton.mp last] at k ⊢
          rw [kind_] at k
          obtain ⟨_, p, found, _⟩ := reversed_now k ok
          have at_ := List.mem_of_find?_eq_some found
          have := List.find?_some found
          simp only [Bool.and_eq_true, beq_iff_eq] at this
          have := s.numbered p at_
          omega
    refine ⟨sound, ?_⟩
    have split_ : standing (b ++ [e]) = (b.map fun x => if x.kind = .payment ∧ undone (b ++ [e]) x.id = false then
        (x.amount : Int) else 0).sum + (if e.kind = .payment ∧ undone (b ++ [e]) e.id = false then
            (e.amount : Int) else 0) := by
      simp [standing]
    have sum_ : paid (b ++ [e]) = paid b + (match e.kind with
        | .payment => (e.amount : Int) | .reversal => -(e.amount : Int) | _ => 0) := by simp [paid]
    rw [split_, sum_]
    cases k : w.2.kind with
    | payment =>
      rw [no_reversal_changes_nothing b e (by rw [kind_, k]; decide), exact_]
      simp [kind_, k, undone_append, fresh]
    | cancellation =>
      rw [no_reversal_changes_nothing b e (by rw [kind_, k]; decide), exact_]
      simp [kind_, k]
    | other => exact absurd k (never_other ok)
    | reversal =>
      obtain ⟨free, p, found, amount⟩ := reversed_now k ok
      have at_ := List.mem_of_find?_eq_some found
      have named := List.find?_some found
      simp only [Bool.and_eq_true, beq_iff_eq] at named
      have less := without_one b (fun x => decide (x.kind = .payment ∧ undone b x.id = false)) p at_ s.distinct
      have now_ : (b.map fun x => if x.kind = .payment ∧ undone (b ++ [e]) x.id = false then (x.amount : Int) else 0)
          = b.map fun x => if (decide (x.kind = .payment ∧ undone b x.id = false)) = true ∧ x.id ≠ p.id then
            (x.amount : Int) else 0 := by
        apply List.map_congr_left
        intro x _
        have names : (e.undoes == x.id) = decide (x.id = p.id) := by
          rw [undoes_, ← named.2, Bool.eq_iff_iff, beq_iff_eq, decide_eq_true_eq]; exact eq_comm
        rw [undone_append, names, kind_, k]
        by_cases q : x.id = p.id
        · simp only [q, decide_true, ne_eq, not_true_eq_false, and_false, ite_false, beq_self_eq_true, Bool.true_and,
            Bool.or_true, Bool.true_eq_false]
        · simp only [q, decide_false, ne_eq, not_false_eq_true, and_true, beq_self_eq_true, Bool.true_and,
            Bool.or_false, decide_eq_true_eq]
      rw [now_, less]
      have on : (decide (p.kind = .payment ∧ undone b p.id = false)) = true := by
        exact decide_eq_true ⟨named.1, by rw [named.2]; exact free⟩
      simp only [on, ite_true, kind_, k, amount_, amount, exact_, standing]
      simp
      omega
  · exact ⟨s, exact_⟩

/-- Whatever is commanded, and whatever happens to the costs, what is paid is exactly the payments that nobody
undid: a reversal takes its own payment back once and whole, and no centavo appears or is lost. -/
@[rule "B-BR-EMP-824"]
theorem what_is_paid_is_what_stands (work : List (Now × Command)) : paid (life work) = standing (life work) := by
  suffices ∀ b, Sound b → paid b = standing b →
      Sound (work.foldl step b) ∧ paid (work.foldl step b) = standing (work.foldl step b) from
    (this [] ⟨by simp, by simp, by simp⟩ rfl).2
  induction work with
  | nil => intro b s e; exact ⟨s, e⟩
  | cons w rest ih => intro b s e; exact ih _ (step_sound b w s e).1 (step_sound b w s e).2

/-- A payment is of one centavo or more, never above what remains, with a known means and a day from the oldest
expense to the today of the company. -/
@[rule "B-BR-EMP-824"]
theorem a_payment_never_passes_what_remains (b : Book) (n : Now) (c : Command) (a : Nat) (k : c.kind = .payment)
    (h : admit b n c = .ok a) :
    1 ≤ a ∧ paid (step b (n, c)) ≤ owed b n.cost ∧ c.method ∈ methods ∧ ∃ d, c.day = some d ∧ n.first ≤ d ∧
        d ≤ n.today := by
  obtain ⟨_, one, most, means, day⟩ := paid_now k h
  refine ⟨one, ?_, means, (a_day_is_accepted_from_its_record_to_today _ _ _).mp day⟩
  simp only [step, h, paid, List.map_append, List.sum_append, List.map_cons, List.map_nil, k, List.sum_cons,
      List.sum_nil]
  simp only [paid] at most
  omega

/-- The five states say exactly how the two amounts stand, so a stored one could only be wrong. -/
@[rule "B-BR-EMP-825"]
theorem the_state_says_how_the_amounts_stand (o p : Int) (c : Bool) :
    (stateOf o p c = .cancelled ↔ c = true) ∧ (c = false →
      (stateOf o p c = .settled ↔ p = o) ∧ (stateOf o p c = .overpaid ↔ o < p) ∧
      (stateOf o p c = .open_ ↔ p = 0 ∧ 0 < o) ∧ (stateOf o p c = .partially ↔ p ≠ 0 ∧ p < o)) := by
  unfold stateOf
  cases c
  · refine ⟨?_, fun _ => ⟨?_, ?_, ?_, ?_⟩⟩ <;> simp only [Bool.false_eq_true, ite_false] <;> repeat' split
    all_goals simp_all
    all_goals omega
  · simp

/-- When the costs fall below what was paid, the difference stays `OVERPAID` for a person: no payment enters, and
any payment that stands can be reversed. A cost that rises opens the difference. -/
@[rule "B-BR-EMP-826"]
theorem an_overpaid_payable_only_goes_back (b : Book) (n : Now) (c : Command) (a : Nat)
    (over : owed b n.cost < paid b) (h : admit b n c = .ok a) (live : 0 < paid b) : c.kind = .reversal := by
  cases k : c.kind with
  | payment => have := paid_now k h; omega
  | reversal => rfl
  | cancellation => have := cancelled_now k h; omega
  | other => exact absurd k (never_other h)

/-- The costs are the only thing that a later correction changes: what was paid is the same, and what is owed is
the new sum while the payable is not cancelled. -/
@[rule "B-BR-EMP-826"]
theorem a_changed_cost_opens_or_overpays (b : Book) (cost : Nat) (live : cancelled b = false) (some_ : 0 < paid b) :
    (paid b < cost → stateOf (owed b cost) (paid b) (cancelled b) = .partially) ∧
      ((cost : Int) < paid b → stateOf (owed b cost) (paid b) (cancelled b) = .overpaid) ∧
      (stateOf (owed b 0) (paid b) (cancelled b) = .overpaid) := by
  simp only [owed, live, Bool.false_eq_true, ite_false, stateOf]
  refine ⟨fun h => ?_, fun h => ?_, ?_⟩
  · have : ¬ (cost : Int) < paid b := by omega
    have : paid b ≠ cost := by omega
    have : paid b ≠ 0 := by omega
    simp [*]
  · simp [h]
  · have : ((0 : Nat) : Int) < paid b := some_
    simp only [this, ite_true]

/-- Nobody cancels while a payment stands, and a cancellation needs a reason. -/
@[rule "B-BR-EMP-827"]
theorem only_an_unpaid_payable_is_cancelled (b : Book) (n : Now) (c : Command) (a : Nat) (k : c.kind = .cancellation)
    (h : admit b n c = .ok a) : paid b = 0 ∧ 1 ≤ c.note :=
  ⟨(cancelled_now k h).1, (seen_now h).2.2.2 (by rw [k]; decide)⟩

theorem a_cancelled_book_stays (work : List (Now × Command)) (b : Book) (c : cancelled b = true) :
    work.foldl step b = b := by
  induction work with
  | nil => rfl
  | cons w rest ih =>
    have : step b w = b := by
      unfold step
      split
      · rename_i a ok; simp [(seen_now ok).2.1] at c
      · rfl
    rw [List.foldl_cons, this, ih]

/-- A cancelled payable is final: it owes nothing, nothing was paid, and no command changes it again. -/
@[rule "B-BR-EMP-827"]
theorem a_cancelled_payable_is_final (before more : List (Now × Command)) (n : Now) (c : Command) (a : Nat)
    (k : c.kind = .cancellation) (h : admit (life before) n c = .ok a) (cost : Nat) :
    let end_ := step (life before) (n, c)
    more.foldl step end_ = end_ ∧ paid end_ = 0 ∧ owed end_ cost = 0 := by
  have done_ : cancelled (step (life before) (n, c)) = true := by simp [step, h, cancelled, k]
  refine ⟨a_cancelled_book_stays _ _ done_, ?_, by simp [owed, done_]⟩
  have := (cancelled_now k h).1
  simp only [step, h, paid, List.map_append, List.sum_append, List.map_cons, List.map_nil, k, List.sum_cons,
      List.sum_nil]
  simp only [paid] at this
  omega

/-- Of two commands from one page, one is stored. The other finds a newer revision, also a second payment that would
still fit. -/
@[rule "B-BR-EMP-828"]
theorem of_two_commands_from_one_page_one_is_stored (b : Book) (n later : Now) (first second : Command) (a again : Nat)
    (ok : admit b n first = .ok a) (same : second.seen = first.seen) :
    admit (step b (n, first)) later second ≠ .ok again := by
  intro yes
  have x := (seen_now ok).1
  have y := (seen_now yes).1
  simp only [step, ok, List.length_append, List.length_singleton] at y
  omega

/-- A day is refused by its own name only when the rest of the entry is right, so the person corrects only the day. -/
@[rule "B-BR-EMP-846"]
theorem a_day_is_named_only_when_the_rest_is_right (b : Book) (n : Now) (c : Command)
    (h : admit b n c = .error .later ∨ admit b n c = .error .early) :
    c.kind = .payment ∧ c.seen = b.length + 1 ∧ 1 ≤ c.amount ∧ (c.amount : Int) ≤ owed b n.cost - paid b ∧
        c.method ∈ methods ∧
      ∃ d, c.day = some d ∧ (admit b n c = .error .later → n.today < d) ∧ (admit b n c = .error .early →
          d < n.first) := by
  unfold admit at h ⊢
  split at h
  · simp at h
  · rename_i screen
    split at h
    · simp at h
    · rename_i note
      simp only [screen, note, ite_false]
      split at h
      · rename_i k
        split at h
        · simp at h
        · rename_i inside
          have m : c.method ∈ methods := Decidable.byContradiction fun w => inside (.inr (.inr (.inr w)))
          refine ⟨k, by omega, by omega, by omega, m, ?_⟩
          simp only [inside, ite_false]
          cases e : c.day with
          | none => simp [dayError, e] at h
          | some d =>
            refine ⟨d, rfl, ?_, ?_⟩ <;> by_cases l : n.today < d <;> by_cases f : d < n.first <;> simp [dayError, l, f]
      · split at h
        · simp at h
        · split at h <;> simp at h
      · split at h <;> simp at h
      · simp at h

/-! ### The record of a payable (`admitRecord`) -/

/-- What the store found: how many of the named expenses cost something now for the company, how many are in
another payable, and their sum. -/
structure Sources where
  supplier : Bool := true
  found : Nat := 2
  taken : Nat := 0
  sum : Nat := 1500
  deriving DecidableEq, Repr

structure Record where
  expenses : List Nat := [1, 2]
  /-- The sum that the person saw. -/
  amount : Nat := 1500
  /-- The length of the number of the invoice. -/
  document : Nat := 7
  /-- No day is written as nothing; a text that is no day is `some none`. -/
  due : Option (Option Nat) := some (some 9000)
  deriving DecidableEq, Repr

/-- 2099-12-31. -/
def lastDue : Nat := 36525

def dueKnown : Option (Option Nat) → Bool
  | none => true
  | some none => false
  | some (some d) => decide (1 ≤ d ∧ d ≤ lastDue)

def record (s : Sources) (r : Record) : Except Refusal Nat :=
  if r.amount = 0 ∨ ceiling < r.amount ∨ r.expenses = [] ∨ 100 < r.expenses.length ∨ ¬ r.expenses.Nodup ∨
      60 < r.document ∨
      dueKnown r.due = false ∨
      s.supplier = false ∨ s.found ≠ r.expenses.length then .error .invalid
  else if 0 < s.taken ∨ s.sum ≠ r.amount then .error .conflict
  else .ok r.amount

theorem recorded {s : Sources} {r : Record} {a : Nat} (h : record s r = .ok a) :
    a = r.amount ∧ 1 ≤ r.amount ∧ r.expenses ≠ [] ∧ r.expenses.length ≤ 100 ∧ r.expenses.Nodup ∧ s.supplier = true ∧
      s.found = r.expenses.length ∧ s.taken = 0 ∧ s.sum = r.amount := by
  unfold record at h
  split at h
  · simp at h
  · rename_i shape
    split at h
    · simp at h
    · rename_i facts
      simp only [Except.ok.injEq] at h
      simp only [not_or, Decidable.not_not, Bool.not_eq_false] at shape facts
      exact ⟨h.symm, by omega, shape.2.2.1, by omega, shape.2.2.2.2.1, shape.2.2.2.2.2.2.2.1, shape.2.2.2.2.2.2.2.2,
        by omega, facts.2⟩

/-- A payable names from 1 to 100 different expenses, every one of them approved and paid by the company with a cost
above zero, and a supplier in use. -/
@[rule "B-BR-EMP-820"]
theorem a_payable_names_real_costs_of_one_supplier (s : Sources) (r : Record) (a : Nat) (h : record s r = .ok a) :
    s.supplier = true ∧ 1 ≤ r.expenses.length ∧ r.expenses.length ≤ 100 ∧ r.expenses.Nodup ∧
        s.found = r.expenses.length := by
  obtain ⟨_, _, some_, most, once, supplier, found, _⟩ := recorded h
  exact ⟨supplier, List.length_pos_iff.mpr some_, most, once, found⟩

/-- What is recorded is the sum that the expenses cost now and that the person saw; an expense that another payable
holds never enters a second one. -/
@[rule "B-BR-EMP-821"]
theorem a_payable_owes_the_present_sum_once (s : Sources) (r : Record) (a : Nat) (h : record s r = .ok a) :
    a = s.sum ∧ r.amount = s.sum ∧ 1 ≤ s.sum ∧ s.taken = 0 := by
  obtain ⟨same, one, _, _, _, _, _, free, sum⟩ := recorded h
  exact ⟨by omega, sum.symm, by omega, free⟩

/-! ### Cases for the code -/

def list (l : List Json) : Json := Json.arr l.toArray
def opt (n : Option Nat) : Json := n.elim Json.null fun d => (d : Json)
def answer : Except Refusal Nat → List (String × Json)
  | .ok a => [("refused", ""), ("amount", a)]
  | .error e => [("refused", e.code), ("amount", 0)]

def dayCases : Array Json :=
  let days : List (Option Nat) := [none, some 1, some 4, some 5, some 6, some 19, some 20, some 21, some 400]
  let limits : List (Nat × Nat) := [(5, 20), (20, 20), (21, 20), (1, 20)]
  (limits.flatMap fun (first, today) => days.map fun day => vector
    (Json.mkObj [("first", first), ("today", today), ("day", opt day)])
    ((dayError first day today).elim "" Refusal.code : String)).toArray

def zoneCases : Array Json :=
  let zones : List (String × Int) := [("America/Manaus", -240), ("America/Sao_Paulo", -180), ("America/Noronha", -120),
    ("America/Rio_Branco", -300), ("UTC", 0)]
  let base : Int := 20445 * 1440
  let minutes : List Int := [0, 119, 120, 179, 180, 239, 240, 299, 300, 720, 1439]
  (zones.flatMap fun (zone, offset) => minutes.map fun m => vector
    (Json.mkObj [("zone", zone), ("minute", (base + m : Int))]) (dayIn offset (base + m) : Json)).toArray

def stateCases : Array Json :=
  let amounts : List Int := [0, 1, 2, 999, 1000, 1001]
  (amounts.flatMap fun (o : Int) => amounts.flatMap fun (p : Int) => [false, true].map fun (c : Bool) => vector
    (Json.mkObj [("owed", o), ("paid", p), ("cancelled", c)]) (stateOf o p c).code).toArray

def commandJson (w : Now × Command) : Json := Json.mkObj [("cost", w.1.cost), ("first", w.1.first),
    ("today", w.1.today),
  ("kind", w.2.kind.code), ("seen", w.2.seen), ("amount", w.2.amount), ("day", opt w.2.day), ("method", w.2.method),
  ("note", w.2.note), ("undoes", w.2.undoes)]

def pay (seen amount : Nat) : Command := { seen, amount }
def back (seen id : Nat) : Command := { kind := .reversal, seen, undoes := id }
def stop (seen : Nat) : Command := { kind := .cancellation, seen }

def one (c : Command) (n : Now := {}) : Now × Command := (n, c)

/-- A payable that was paid in part and then reversed, before one more command. -/
def paidOnce : List (Now × Command) := [one (pay 1 400)]
def reversedOnce : List (Now × Command) := paidOnce ++ [one (back 2 2)]

def lives : List (List (Now × Command)) :=
  let grid : List Command :=
    [pay 1 0, pay 1 1, pay 1 600, pay 1 601, pay 1 1000, pay 1 1001, pay 1 ceiling, pay 1 (ceiling + 1), pay 0 1,
        pay 2 1,
      { note := 0 }, { note := 1 }, { note := 280 }, { note := 281 }, { day := none }, { day := some 4 },
          { day := some 5 },
      { day := some 20 }, { day := some 21 }, { day := some 21, amount := 1001 },
          { day := some 4, method := "PAYROLL" }] ++
    (methods ++ ["PAYROLL", "", "pix"]).map (fun method => ({ method } : Command)) ++
    [back 1 2, { back 1 2 with note := 0 }, back 1 9, stop 1, { stop 1 with note := 0 }, { stop 1 with note := 281 },
      { kind := .other }, { kind := .other, note := 0 }]
  let again (n : Nat) (c : Command) : Command := { c with seen := c.seen + n }
  (grid.map fun c => [one c]) ++ (grid.map fun c => paidOnce ++ [one (again 1 c)]) ++
  (grid.map fun c => reversedOnce ++ [one (again 2 c)]) ++
  [ -- several payments settle one payable, and nothing more enters
    [one (pay 1 400), one (pay 2 599), one (pay 3 1), one (pay 4 1), one (stop 4), one (back 4 3), one (pay 5 599)],
    -- the same payment is not undone twice, and a reversal is no payment
    paidOnce ++ [one (back 2 2), one (back 3 2), one (back 3 3), one (stop 3), one (pay 4 1), one (back 4 2),
        one (stop 4)],
    -- the cost falls, then rises
    [one (pay 1 1000), one (pay 2 1) { cost := 900 }, one (stop 2) { cost := 0 }, one (back 2 2) { cost := 0 },
      one (pay 3 1) { cost := 0 }, one (pay 3 1200) { cost := 1200 }, one (pay 4 100) { cost := 1300 }],
    -- two commands from one page
    [one (pay 1 100), one (pay 1 100), one (pay 2 100), one (back 2 2), one (back 3 3), one (back 4 2), one (stop 5)] ]

def standJson (b : Book) (cost : Nat) : Json := Json.mkObj [("owed", owed b cost), ("paid", paid b),
  ("state", (stateOf (owed b cost) (paid b) (cancelled b)).code)]

/-- Each answer, and what the payable is after it. -/
def told : Book → List (Now × Command) → List Json
  | _, [] => []
  | b, w :: rest => Json.mkObj (answer (admit b w.1 w.2) ++ [("after", standJson (step b w) w.1.cost)]) :: told
      (step b w) rest

def lifeCases : Array Json :=
  (lives.map fun work => vector (Json.mkObj [("commands", list (work.map commandJson))]) (list (told [] work))).toArray

def dueJson : Option (Option Nat) → Json | none => "" | some none => "2026-02-30" | some (some d) => (d : Json)

def records : List (Sources × Record) :=
  let numbers (n : Nat) : List Nat := (List.range n).map (· + 1)
  let of (r : Record) : Sources × Record := ({ found := r.expenses.length, sum := r.amount }, r)
  ([[], [1], [1, 2], [1, 1], [1, 2, 1], numbers 100, numbers 101].map fun expenses => of { expenses }) ++
  ([0, 1, 1500, ceiling, ceiling + 1].map fun amount => of { amount }) ++
  ([0, 60, 61].map fun document => of { document }) ++
  ([none, some none, some (some 0), some (some 1), some (some lastDue), some (some (lastDue + 1))].map fun due =>
      of { due }) ++
  ([({ supplier := false } : Sources), { found := 1 }, { found := 3 }, { taken := 1 }, { taken := 2 }, { sum := 1499 },
      { sum := 1501 },
    { taken := 1, supplier := false }, { taken := 1, sum := 0 }].map fun s => (s, ({} : Record)))

def recordCases : Array Json :=
  (records.map fun (s, r) => vector
    (Json.mkObj [("supplier", s.supplier), ("found", s.found), ("taken", s.taken), ("sum", s.sum),
      ("expenses", list (r.expenses.map fun (n : Nat) => (n : Json))), ("amount", r.amount), ("document", r.document),
          ("due", dueJson r.due)])
    (Json.mkObj (answer (record s r)))).toArray

def vectors : List Vectors :=
  [ ⟨"emp8/day-limits", ["B-BR-EMP-846"], dayCases⟩,
    ⟨"emp8/company-day", ["B-BR-EMP-846"], zoneCases⟩,
    ⟨"emp8/payable-state", ["B-BR-EMP-825"], stateCases⟩,
    ⟨"emp8/payable-life", ["B-BR-EMP-824", "B-BR-EMP-826", "B-BR-EMP-827", "B-BR-EMP-828", "B-BR-EMP-846"], lifeCases⟩,
    ⟨"emp8/payable-record", ["B-BR-EMP-820", "B-BR-EMP-821"], recordCases⟩ ]

end Abastevo.Emp8Payable

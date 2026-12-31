import Abastevo.Kernel.Contract

/-! Fiscal: receivables, payables, payments and statement matches (`docs/enterprise/fiscal/cash.md`,
`settlements.md`, `corrections.md`; `internal/modules/fiscalissuance/domain/cash`). The adapter locks the account,
resolves the original event and hashes the reference; this model starts after that. A digest is a number here, and
zero is a malformed one. -/

namespace Abastevo.Fis1Cash

open Lean

def maxValue : Int := 1000000000000
def maxRevision : Int := 2 ^ 53 - 1

inductive Dir | in_ | out
  deriving DecidableEq, Repr

namespace Dir
def code : Dir → String | in_ => "IN" | out => "OUT"
def flip : Dir → Dir | in_ => out | out => in_
end Dir

inductive Source | sale | service | openingReceivable | purchase | expense | openingPayable | withdrawal
  deriving DecidableEq, Repr

namespace Source
def all : List Source := [.sale, .service, .openingReceivable, .purchase, .expense, .openingPayable, .withdrawal]
def code : Source → String
  | sale => "SALE" | service => "SERVICE" | openingReceivable => "OPENING_RECEIVABLE" | purchase => "PURCHASE"
  | expense => "EXPENSE" | openingPayable => "OPENING_PAYABLE" | withdrawal => "WITHDRAWAL"
/-- A receivable, a payable, or no account at all. -/
def direction : Source → Option Dir
  | sale | service | openingReceivable => some .in_
  | purchase | expense | openingPayable => some .out
  | withdrawal => none
end Source

inductive EventKind | settle | refund | match_ | reverse | writeOff
  deriving DecidableEq, Repr

namespace EventKind
def code : EventKind → String
  | settle => "SETTLE" | refund => "REFUND" | match_ => "MATCH" | reverse => "REVERSE" | writeOff => "WRITE_OFF"
end EventKind

inductive State | open_ | part | settled | overpaid | cancelled
  deriving DecidableEq, Repr

namespace State
def code : State → String
  | open_ => "OPEN" | part => "PARTIAL" | settled => "SETTLED" | overpaid => "OVERPAID" | cancelled => "CANCELLED"
end State

inductive Refusal | invalid | conflict | unavailable | reference
  deriving DecidableEq, Repr

namespace Refusal
def code : Refusal → String
  | invalid => "invalid" | conflict => "conflict" | unavailable => "unavailable" | reference => "reference"
end Refusal

def methods : List String := ["PIX", "CASH", "CARD", "TRANSFER", "OTHER"]

/-- The parts of one payment; all zero when it has none. -/
structure Components where
  principal : Int := 0
  interest : Int := 0
  discount : Int := 0
  fee : Int := 0
  reason : String := ""
  deriving DecidableEq, Repr

structure Account where
  kind : Source
  face : Int
  paid : Int := 0
  revision : Int := 1
  unmatched : Int := 0
  corrected : Bool := false
  adjustments : Int := 0
  current : Int := 0
  customerReturns : Bool := false
  writeOffs : Int := 0
  deriving DecidableEq, Repr

structure Event where
  kind : EventKind
  method : String := "PIX"
  direction : Option Dir := none
  digest : Nat := 0
  amount : Int := 0
  total : Int := 0
  isMatched : Bool := false
  reversed : Bool := false
  parts : Components := {}
  deriving DecidableEq, Repr

structure Command where
  kind : EventKind
  method : String := ""
  direction : Option Dir := none
  digest : Nat := 0
  amount : Int := 0
  revision : Int := 1
  total : Int := 0
  original : Option Event := none
  deriving DecidableEq, Repr

structure Position where
  due : Int
  balance : Int
  direction : Dir
  state : State
  deriving DecidableEq, Repr

abbrev amountOk (n : Int) : Prop := 1 ≤ n ∧ n ≤ maxValue

def Event.whole (e : Event) : Int := if e.total = 0 then e.amount else e.total

/-! ### The position of one account -/

def Account.due (a : Account) : Int :=
  if a.corrected = true then 0 else if 0 < a.adjustments then a.current else a.face

/-- A purchase can have been corrected upwards; a sale can only fall. -/
def Account.ceiling (a : Account) : Int := if 0 < a.adjustments ∧ a.kind = .purchase then maxValue else a.face

abbrev Account.adjustmentsOk (a : Account) : Prop :=
  if a.adjustments = 0 then a.current = 0 ∧ a.customerReturns = false
  else if a.customerReturns = true then a.kind = .sale ∧ a.corrected = false ∧ a.current ≤ a.face
  else a.kind = .purchase

abbrev Account.events (a : Account) : Int := a.revision - 1 - a.adjustments - (if a.corrected = true then 1 else 0)

/-- What a stored account must satisfy before anything is read from it. -/
abbrev Account.readable (a : Account) : Prop :=
  amountOk a.face ∧ 0 ≤ a.paid ∧ a.paid ≤ a.ceiling ∧ 1 ≤ a.revision ∧ a.revision ≤ maxRevision ∧
  0 ≤ a.adjustments ∧ a.adjustments < a.revision ∧ 0 ≤ a.current ∧ a.current ≤ maxValue ∧ a.adjustmentsOk ∧
  0 ≤ a.writeOffs ∧ a.writeOffs ≤ 1 ∧ ¬(0 < a.writeOffs ∧ (a.paid = 0 ∨ a.paid ≠ a.due)) ∧
  0 ≤ a.unmatched ∧ a.unmatched ≤ a.events - a.writeOffs ∧ ¬(a.events = 0 ∧ 0 < a.paid) ∧
  ¬(a.events = 1 ∧ (a.paid = 0 ∨ a.unmatched + a.writeOffs ≠ 1)) ∧
  ¬(a.corrected = false ∧ a.adjustments = 0 ∧ a.paid < a.unmatched)

def place (a : Account) (d : Dir) : Position :=
  if a.due < a.paid then ⟨a.due, a.paid - a.due, d.flip, .overpaid⟩
  else if a.due = 0 then ⟨0, 0, d, .cancelled⟩
  else if a.paid = 0 then ⟨a.due, a.due, d, .open_⟩
  else if a.paid = a.due then ⟨a.due, 0, d, .settled⟩
  else ⟨a.due, a.due - a.paid, d, .part⟩

/-- `Account.Position`. -/
def position (a : Account) : Except Refusal Position :=
  match a.kind.direction with
  | none => .error .unavailable
  | some d => if a.readable then .ok (place a d) else .error .unavailable

/-! ### Components of a payment and a write-off -/

/-- `Components.Bank`: the money that moves for this principal. -/
def Components.bank (c : Components) (d : Option Dir) : Option Int :=
  if ¬amountOk c.principal ∨ c.reason ≠ "" ∨ c.interest < 0 ∨ maxValue < c.interest ∨ c.discount < 0 ∨
      c.principal < c.discount ∨ c.fee < 0 ∨ maxValue < c.fee then none
  else match d with
    | none => none
    | some d =>
      let total := c.principal + c.interest - c.discount + (match d with | .in_ => -c.fee | .out => c.fee)
      if amountOk total then some total else none

abbrev Components.closes (c : Components) (d : Dir) : Prop :=
  amountOk c.principal ∧ c.interest = 0 ∧ c.discount = 0 ∧ c.fee = 0 ∧
    c.reason = (match d with | .in_ => "UNCOLLECTIBLE" | .out => "FORGIVEN")

/-- `Event.principal`: what an event cleared; an inconsistent row has none. -/
def Event.principal (e : Event) : Option Int :=
  if e.parts = {} then some e.amount
  else if e.kind = .settle ∧ e.parts.bank e.direction = some e.amount then some e.parts.principal else none

/-! ### One more event -/

def undoWriteOff (a : Account) (c : Command) (o : Event) : Except Refusal Event :=
  if c.kind ≠ .reverse ∨ o.reversed = true ∨ a.writeOffs ≠ 1 then .error .conflict
  else match o.direction, a.kind.direction with
    | some d, some own =>
      if d ≠ own ∨ ¬o.parts.closes d ∨ a.paid < o.parts.principal ∨ o.isMatched = true ∨ o.method ≠ "OTHER" ∨
          o.total ≠ 0 ∨ o.amount ≠ 0 ∨ o.digest ≠ 0 then .error .unavailable
      else .ok { kind := .reverse, method := "OTHER", direction := some d.flip, parts := o.parts }
    | _, _ => .error .unavailable

/-- The way the money went in a stored event of this account. -/
def Event.flow (o : Event) (own : Dir) : Dir := if o.kind = .refund then own.flip else own

/-- A match or a reversal of one stored payment or refund. -/
def link (a : Account) (c : Command) : Except Refusal Event :=
  match c.original with
  | none => .error .conflict
  | some o =>
    if o.kind = .writeOff then undoWriteOff a c o
    else if c.kind = .reverse ∧ a.writeOffs ≠ 0 then .error .conflict
    else if o.reversed = true ∨ (o.kind ≠ .settle ∧ o.kind ≠ .refund) then .error .conflict
    else match o.principal, o.direction, a.kind.direction with
      | some principal, some flow, some own =>
        if ¬amountOk o.amount ∨ a.ceiling < principal ∨ methods.contains o.method = false ∨ o.digest = 0 ∨
            ¬amountOk o.whole ∨ o.whole < o.amount then .error .unavailable
        else if o.kind = .refund ∧ a.corrected = false ∧ a.adjustments = 0 then .error .conflict
        else if o.flow own ≠ flow then .error .conflict
        else if c.kind = .match_ ∧ (o.isMatched = true ∨ c.amount ≠ o.whole ∨ c.direction ≠ some flow ∨
            c.digest ≠ o.digest) then .error .conflict
        else if c.kind ≠ .match_ ∧ ((o.kind = .settle ∧ a.paid < principal) ∨
            (o.kind = .refund ∧ a.ceiling - a.paid < principal)) then .error .conflict
        else if o.isMatched = false ∧ a.unmatched = 0 then .error .unavailable
        else if c.kind = .match_ then
          .ok { kind := .match_, amount := o.amount, direction := some flow, method := o.method }
        else .ok { kind := .reverse, amount := o.amount, direction := some flow.flip, method := o.method,
                   parts := o.parts }
      | _, _, _ => .error .unavailable

/-- `cash.Apply`. -/
def apply (a : Account) (c : Command) : Except Refusal Event :=
  match position a with
  | .error e => .error e
  | .ok p =>
    if c.revision < 1 ∨ maxRevision < c.revision then .error .invalid
    else if c.revision ≠ a.revision ∨ maxRevision - 2 < a.revision then .error .conflict
    else match c.kind with
      | .settle | .refund =>
        let e : Event := { kind := c.kind, method := c.method, amount := c.amount, direction := some p.direction,
                           total := c.total, digest := c.digest }
        if c.original.isSome = true ∨ c.direction.isSome = true ∨ ¬amountOk c.amount ∨
            methods.contains c.method = false ∨
            c.digest = 0 then .error .invalid
        else if ¬(c.kind = .refund ↔ p.state = .overpaid) ∨ p.balance < c.amount then .error .conflict
        else if ¬amountOk e.whole ∨ e.whole < c.amount then .error .invalid
        else .ok { e with total := if c.total = c.amount then 0 else c.total }
      | .match_ =>
        if c.total ≠ 0 ∨ c.method ≠ "" ∨ ¬amountOk c.amount ∨ c.direction = none ∨ c.digest = 0 then .error .invalid
        else link a c
      | .reverse =>
        if c.amount ≠ 0 ∨ c.total ≠ 0 ∨ c.direction ≠ none ∨ c.method ≠ "" ∨ c.digest ≠ 0 then .error .invalid
        else link a c
      | .writeOff => .error .invalid

/-- `Account.Settle`: one part of one bank observation. -/
def settle (a : Account) (parts : Components) (digest : Nat) (method : String) (total revision : Int) :
    Except Refusal Event :=
  match parts.bank a.kind.direction with
  | none => .error .invalid
  | some bank =>
    if ¬amountOk total ∨ total < bank then .error .invalid
    else (apply a { kind := .settle, amount := parts.principal, digest := digest, method := method,
                    revision := revision }).map
      fun e => { e with amount := bank, parts := parts, total := if bank < total then total else e.total }

/-- `Account.WriteOff`. -/
def writeOff (a : Account) (amount : Int) (reason : String) (revision : Int) : Except Refusal Event :=
  match position a, a.kind.direction with
  | .error e, _ => .error e
  | .ok _, none => .error .unavailable
  | .ok p, some d =>
    let parts : Components := { principal := amount, reason := reason }
    if ¬parts.closes d then .error .invalid
    else if revision ≠ a.revision ∨ maxRevision - 2 < revision ∨ a.writeOffs ≠ 0 ∨ p.state = .overpaid ∨
        p.balance ≠ amount then .error .conflict
    else .ok { kind := .writeOff, method := "OTHER", direction := some p.direction, parts := parts }

/-! ### One bank transaction for several accounts (B-BR-FIS-138) -/

structure Transfer where
  total : Int := 0
  allocated : Int := 0
  direction : Option Dir := none
  method : String := ""
  deriving DecidableEq, Repr

/-- `Transfer.Allocate`: the active sum after one more part. -/
def allocate (t : Transfer) (e : Event) : Except Refusal Int :=
  if (e.kind ≠ .settle ∧ e.kind ≠ .refund) ∨ ¬amountOk e.amount ∨ ¬amountOk e.whole ∨ e.whole < e.amount then
    .error .invalid
  else if t = {} then .ok e.amount
  else if ¬amountOk t.total ∨ t.allocated < 1 ∨ t.total < t.allocated then .error .unavailable
  else if t.total ≠ e.whole ∨ t.direction ≠ e.direction ∨ t.method ≠ e.method ∨ t.total - t.allocated < e.amount then
    .error .reference
  else .ok (t.allocated + e.amount)

/-! ### Several matches at once (B-BR-FIS-036) -/

/-- Entries and originals are numbers here, and zero is an empty one. -/
structure Row where
  entry : Nat
  original : Nat
  account : Account
  command : Command
  deriving DecidableEq, Repr

/-- `cash.PlanMatches`: `done` holds the rows before this one, the last one first. -/
def planFrom (done : List Row) : List Row → Except Refusal (List (Int × Event))
  | [] => .ok []
  | row :: rest =>
    if row.entry = 0 ∨ row.original = 0 ∨ (done.map (·.original)).contains row.original = true ∨
        (done.map (·.command.digest)).contains row.command.digest = true ∨ row.command.kind ≠ .match_ then
            .error .invalid
    else
      let same := done.filter (·.entry = row.entry)
      let before : Int := same.length
      if same.any (fun one => one.account ≠ row.account) = true then .error .unavailable
      else if row.command.revision ≠ row.account.revision then .error .conflict
      else
        let now := { row.account with revision := row.account.revision + before,
                                      unmatched := row.account.unmatched - before }
        match apply now { row.command with revision := now.revision } with
        | .error e => .error e
        | .ok event => (planFrom (row :: done) rest).map ((now.revision, event) :: ·)

def plan (rows : List Row) : Except Refusal (List (Int × Event)) :=
  if rows = [] ∨ 20 < rows.length then .error .invalid else planFrom [] rows

/-- An accepted answer passed every refusal before it. -/
theorem passed {α : Type} {p : Prop} [Decidable p] {e : Refusal} {x : Except Refusal α} {r : α}
    (h : (if p then .error e else x) = .ok r) : ¬p ∧ x = .ok r := by
  by_cases t : p
  · rw [ite_eq_left t] at h; cases h
  · rw [ite_eq_right t] at h; exact ⟨t, h⟩

/-! ### Position (B-BR-FIS-011, 012 and 277) -/

theorem position_ok {a : Account} {p : Position} (h : position a = .ok p) :
    ∃ d, a.kind.direction = some d ∧ a.readable ∧ p = place a d := by
  unfold position at h
  split at h
  · cases h
  · rename_i d hd
    split at h
    · rename_i r; injection h with h; exact ⟨d, hd, r, h.symm⟩
    · cases h

theorem due_nonneg {a : Account} (r : a.readable) : 0 ≤ a.due := by
  have := r.1.1; have := r.2.2.2.2.2.2.2.1
  unfold Account.due; split
  · omega
  · split <;> omega

theorem place_turns (a : Account) (d : Dir) :
    ((place a d).state = .overpaid ↔ a.due < a.paid) ∧
      (place a d).direction = if a.due < a.paid then d.flip else d := by
  unfold place
  by_cases h : a.due < a.paid
  · simp only [h, ite_true, and_self]
  · simp only [h, ite_false, iff_false]
    split
    · exact ⟨by simp, rfl⟩
    split
    · exact ⟨by simp, rfl⟩
    split <;> exact ⟨by simp, rfl⟩

/-- Merchandise and services sold give one receivable; purchases and expenses give one payable; nothing else has an
account. The direction only turns while the company, or the customer, holds an excess. -/
@[rule "B-BR-FIS-011"]
theorem each_source_has_one_direction (a : Account) (p : Position) (h : position a = .ok p) :
    (a.kind = .sale ∨ a.kind = .service ∨ a.kind = .openingReceivable →
      p.direction = if p.state = .overpaid then .out else .in_) ∧
    (a.kind = .purchase ∨ a.kind = .expense ∨ a.kind = .openingPayable →
      p.direction = if p.state = .overpaid then .in_ else .out) ∧ a.kind ≠ .withdrawal := by
  obtain ⟨d, hd, _, e⟩ := position_ok h
  subst e
  obtain ⟨state, turn⟩ := place_turns a d
  refine ⟨fun k => ?_, fun k => ?_, fun k => by simp [k, Source.direction] at hd⟩
  all_goals
    rw [turn]
    simp only [state]
    rcases k with k | k | k <;> (rw [k] at hd; cases Option.some.inj hd; rfl)

/-- The balance is what is missing, or the excess, and never negative. The amount due is the original face until the
source is corrected (then zero) or adjusted (then its present value). -/
@[rule "B-BR-FIS-011" "B-BR-FIS-012" "B-BR-FIS-277"]
theorem balance_is_the_difference (a : Account) (p : Position) (h : position a = .ok p) :
    p.due = a.due ∧ 0 ≤ p.balance ∧ p.balance = (if a.due < a.paid then a.paid - a.due else a.due - a.paid) ∧
      (p.state = .overpaid ↔ a.due < a.paid) ∧ (a.corrected = true → p.due = 0) ∧
      (a.corrected = false ∧ a.adjustments = 0 → p.due = a.face) ∧
      (a.corrected = false ∧ 0 < a.adjustments → p.due = a.current) := by
  obtain ⟨d, _, r, e⟩ := position_ok h
  have := due_nonneg r
  have := r.2.1
  subst e
  have key : (place a d).due = a.due ∧ 0 ≤ (place a d).balance ∧
      (place a d).balance = (if a.due < a.paid then a.paid - a.due else a.due - a.paid) ∧
      ((place a d).state = .overpaid ↔ a.due < a.paid) := by
    unfold place; repeat' split
    all_goals simp; try omega
  refine ⟨key.1, key.2.1, key.2.2.1, key.2.2.2, ?_, ?_, ?_⟩
  · intro c; rw [key.1]; simp [Account.due, c]
  · intro ⟨c, n⟩; rw [key.1]; simp [Account.due, c, n]
  · intro ⟨c, n⟩; rw [key.1]; simp [Account.due, c, n]

/-! ### Payments and refunds (B-BR-FIS-012 and 277) -/

theorem apply_ok {a : Account} {c : Command} {e : Event} (h : apply a c = .ok e) :
    ∃ p, position a = .ok p ∧ c.revision = a.revision ∧ a.revision ≤ maxRevision - 2 := by
  unfold apply at h
  split at h
  · cases h
  · rename_i p hp
    split at h
    · cases h
    split at h
    · cases h
    exact ⟨p, hp, by omega, by omega⟩

/-- A command written over an older revision never changes the account, even when the balance is the same again. -/
@[rule "B-BR-FIS-012" "B-BR-FIS-013"]
theorem stale_revision_conflicts (a : Account) (c : Command) (h : c.revision ≠ a.revision) :
    ∀ e, apply a c ≠ .ok e := by
  intro e ok
  obtain ⟨_, _, r, _⟩ := apply_ok ok
  exact h r

theorem flow_ok {a : Account} {c : Command} {e : Event} (k : c.kind = .settle ∨ c.kind = .refund)
    (h : apply a c = .ok e) :
    ∃ p, position a = .ok p ∧ (c.kind = .refund ↔ p.state = .overpaid) ∧ 0 < c.amount ∧ c.amount ≤ p.balance ∧
      c.digest ≠ 0 ∧ c.method ∈ methods ∧ e.kind = c.kind ∧ e.amount = c.amount ∧ e.direction = some p.direction ∧
      e.digest = c.digest ∧ c.amount ≤ e.whole := by
  unfold apply at h
  split at h
  · cases h
  · rename_i p hp
    split at h
    · cases h
    split at h
    · cases h
    have body : (let e : Event := { kind := c.kind, method := c.method, amount := c.amount,
                                    direction := some p.direction, total := c.total, digest := c.digest }
        if c.original.isSome = true ∨ c.direction.isSome = true ∨ ¬amountOk c.amount ∨
            methods.contains c.method = false ∨
            c.digest = 0 then Except.error Refusal.invalid
        else if ¬(c.kind = .refund ↔ p.state = .overpaid) ∨ p.balance < c.amount then .error .conflict
        else if ¬amountOk e.whole ∨ e.whole < c.amount then .error .invalid
        else .ok { e with total := if c.total = c.amount then 0 else c.total }) = .ok e := by
      rcases k with k | k <;> simp only [k] at h ⊢ <;> exact h
    simp only at body
    split at body
    · cases body
    split at body
    · cases body
    split at body
    · cases body
    rename_i x y z
    injection body with body
    subst body
    have method : methods.contains c.method = true := by
      cases t : methods.contains c.method <;> simp_all
    refine ⟨p, hp, ?_, by omega, by omega, by omega, by simpa using method, rfl, rfl, rfl, rfl, ?_⟩
    · by_cases t : (c.kind = .refund ↔ p.state = .overpaid)
      · exact t
      · exact absurd (Or.inl t) y
    · simp only [Event.whole] at z ⊢
      by_cases one : c.total = c.amount
      · simp [one]
      · by_cases zero : c.total = 0
        · simp [zero]
        · simp only [zero, ite_false] at z
          simp only [one, zero, ite_false]
          omega

/-- A payment is positive, never above what is still due, and never on a source that was returned or reversed. -/
@[rule "B-BR-FIS-012"]
theorem payment_never_exceeds_the_debt (a : Account) (c : Command) (e : Event) (k : c.kind = .settle)
    (h : apply a c = .ok e) :
    0 < e.amount ∧ a.paid + e.amount ≤ a.due ∧ a.corrected = false ∧ e.direction = a.kind.direction := by
  obtain ⟨p, hp, st, pos, le, _, _, _, am, dir, _⟩ := flow_ok (.inl k) h
  obtain ⟨_, _, bal, over, corr, _⟩ := balance_is_the_difference a p hp
  obtain ⟨d, hd, r, ep⟩ := position_ok hp
  have notOver : ¬ p.state = .overpaid := by intro t; have := st.2 t; simp [k] at this
  have notLess : ¬ a.due < a.paid := fun t => notOver (over.2 t)
  simp only [notLess, ite_false] at bal
  have := r.2.1
  refine ⟨by omega, by omega, ?_, ?_⟩
  · cases t : a.corrected with
    | false => rfl
    | true =>
      have : a.due = 0 := by simp [Account.due, t]
      omega
  · rw [dir, hd, ep]; unfold place; simp only [notLess, ite_false]; repeat' split
    all_goals rfl

/-- An observation with interest, discount or fee clears its principal alone, under the same limit. The money of the
event is what moved in the bank. -/
@[rule "B-BR-FIS-012"]
theorem only_the_principal_is_cleared (a : Account) (parts : Components) (digest : Nat) (method : String)
    (total revision : Int) (e : Event) (h : settle a parts digest method total revision = .ok e) :
    0 < parts.principal ∧ a.paid + parts.principal ≤ a.due ∧ e.parts = parts ∧
      parts.bank a.kind.direction = some e.amount ∧ e.amount ≤ total ∧ revision = a.revision := by
  unfold settle at h
  cases hb : parts.bank a.kind.direction with
  | none => rw [hb] at h; cases h
  | some bank =>
    rw [hb] at h
    obtain ⟨x, h⟩ := passed h
    cases inner : apply a { kind := .settle, amount := parts.principal, digest := digest, method := method,
                            revision := revision } with
    | error _ => rw [inner] at h; cases h
    | ok one =>
      rw [inner] at h
      simp only [Except.map] at h
      injection h with h
      have := payment_never_exceeds_the_debt a _ one rfl inner
      obtain ⟨_, _, _, _, _, _, _, _, amount, _⟩ := flow_ok (.inl rfl) inner
      obtain ⟨_, _, same, _⟩ := apply_ok inner
      simp only at amount same
      subst h
      exact ⟨by omega, by omega, rfl, rfl, by simp only; omega, same⟩

/-- A refund only gives back the excess, in the opposite direction: the net payment never falls below what is due. -/
@[rule "B-BR-FIS-012" "B-BR-FIS-277"]
theorem refund_returns_only_the_excess (a : Account) (c : Command) (e : Event) (k : c.kind = .refund)
    (h : apply a c = .ok e) :
    0 < e.amount ∧ a.due ≤ a.paid - e.amount ∧ e.direction = a.kind.direction.map Dir.flip := by
  obtain ⟨p, hp, st, pos, le, _, _, _, am, dir, _⟩ := flow_ok (.inr k) h
  obtain ⟨_, _, bal, over, _⟩ := balance_is_the_difference a p hp
  obtain ⟨d, hd, _, ep⟩ := position_ok hp
  have less : a.due < a.paid := over.1 (st.1 k)
  simp only [less, ite_true] at bal
  refine ⟨by omega, by omega, ?_⟩
  rw [dir, hd, ep]; unfold place; simp [less]

/-! ### Matches and reversals (B-BR-FIS-012, 013 and 282) -/

theorem linked {a : Account} {c : Command} {e : Event} (k : c.kind = .match_ ∨ c.kind = .reverse)
    (h : apply a c = .ok e) : link a c = .ok e := by
  unfold apply at h
  cases hp : position a with
  | error _ => rw [hp] at h; cases h
  | ok p =>
    rw [hp] at h
    obtain ⟨_, h⟩ := passed h
    obtain ⟨_, h⟩ := passed h
    rcases k with k | k <;> (rw [k] at h; exact (passed h).2)

theorem link_ok {a : Account} {c : Command} {e : Event} (h : link a c = .ok e) :
    ∃ o, c.original = some o ∧ o.reversed = false ∧ (o.kind = .settle ∨ o.kind = .refund ∨ o.kind = .writeOff) := by
  unfold link at h
  cases ho : c.original with
  | none => rw [ho] at h; cases h
  | some o =>
    rw [ho] at h
    refine ⟨o, rfl, ?_⟩
    by_cases w : o.kind = .writeOff
    · simp only [w, ite_true] at h
      unfold undoWriteOff at h
      obtain ⟨x, _⟩ := passed h
      exact ⟨by cases t : o.reversed <;> simp_all, .inr (.inr w)⟩
    · simp only [w, ite_false] at h
      obtain ⟨_, h⟩ := passed h
      obtain ⟨x, _⟩ := passed h
      refine ⟨by cases t : o.reversed <;> simp_all, ?_⟩
      by_cases s : o.kind = .settle
      · exact .inl s
      · by_cases t : o.kind = .refund
        · exact .inr (.inl t)
        · exact absurd (.inr ⟨s, t⟩) x

/-- Everything that an accepted match or reversal of a payment or refund passed. -/
theorem flow_link {a : Account} {c : Command} {e : Event} {o : Event} (ho : c.original = some o)
    (pay : o.kind ≠ .writeOff) (h : link a c = .ok e) :
    ∃ principal flow, o.principal = some principal ∧ o.direction = some flow ∧ (o.kind = .settle ∨ o.kind = .refund) ∧
      (c.kind = .match_ → o.isMatched = false ∧ c.amount = o.whole ∧ c.direction = some flow ∧ c.digest = o.digest ∧
        a.unmatched ≠ 0) ∧
      (c.kind ≠ .match_ → (o.kind = .settle → principal ≤ a.paid) ∧
          (o.kind = .refund → a.paid + principal ≤ a.ceiling) ∧
        e = { kind := .reverse, amount := o.amount, direction := some flow.flip, method := o.method,
              parts := o.parts }) := by
  unfold link at h
  rw [ho] at h
  simp only [pay, ite_false] at h
  obtain ⟨_, h⟩ := passed h
  obtain ⟨kinds, h⟩ := passed h
  have two : o.kind = .settle ∨ o.kind = .refund := by
    by_cases s : o.kind = .settle
    · exact .inl s
    · by_cases t : o.kind = .refund
      · exact .inr t
      · exact absurd (.inr ⟨s, t⟩) kinds
  cases hp : o.principal with
  | none => rw [hp] at h; cases h
  | some principal =>
    cases hf : o.direction with
    | none => rw [hp, hf] at h; cases h
    | some flow =>
      cases hd : a.kind.direction with
      | none => rw [hp, hf, hd] at h; cases h
      | some own =>
        rw [hp, hf, hd] at h
        obtain ⟨_, h⟩ := passed h
        obtain ⟨_, h⟩ := passed h
        obtain ⟨_, h⟩ := passed h
        obtain ⟨x, h⟩ := passed h
        obtain ⟨y, h⟩ := passed h
        obtain ⟨z, h⟩ := passed h
        refine ⟨principal, flow, rfl, rfl, two, fun k => ?_, fun k => ⟨fun s => ?_, fun s => ?_, ?_⟩⟩
        · have w : ¬(o.isMatched = true ∨ c.amount ≠ o.whole ∨ c.direction ≠ some flow ∨ c.digest ≠ o.digest) :=
            fun t => x ⟨k, t⟩
          simp only [not_or, Bool.not_eq_true, ne_eq, Classical.not_not] at w
          exact ⟨w.1, w.2.1, w.2.2.1, w.2.2.2, fun t => z ⟨w.1, t⟩⟩
        · by_cases t : a.paid < principal
          · exact absurd ⟨k, .inl ⟨s, t⟩⟩ y
          · omega
        · by_cases t : a.ceiling - a.paid < principal
          · exact absurd ⟨k, .inr ⟨s, t⟩⟩ y
          · omega
        · rw [ite_eq_right k] at h; injection h with h; exact h.symm

/-- A match repeats the whole bank transaction, its direction and its reference exactly, once per payment, and never
on a payment that was reversed or on a write-off. -/
@[rule "B-BR-FIS-013" "B-BR-FIS-282"]
theorem match_needs_the_exact_evidence (a : Account) (c : Command) (e : Event) (k : c.kind = .match_)
    (h : apply a c = .ok e) :
    ∃ o, c.original = some o ∧ (o.kind = .settle ∨ o.kind = .refund) ∧ o.reversed = false ∧ o.isMatched = false ∧
      c.amount = o.whole ∧ c.direction = o.direction ∧ c.digest = o.digest ∧ 0 < a.unmatched := by
  obtain ⟨_, hp, _⟩ := apply_ok h
  obtain ⟨_, _, r, _⟩ := position_ok hp
  have low : 0 ≤ a.unmatched := r.2.2.2.2.2.2.2.2.2.2.2.2.2.1
  have l := linked (.inl k) h
  obtain ⟨o, ho, live, _⟩ := link_ok l
  have pay : o.kind ≠ .writeOff := by
    intro w
    unfold link at l
    rw [ho] at l
    simp only [w, ite_true] at l
    unfold undoWriteOff at l
    obtain ⟨x, _⟩ := passed l
    simp [k] at x
  obtain ⟨_, flow, _, hf, two, exact_, _⟩ := flow_link ho pay l
  obtain ⟨m, amount, direction, digest, some_⟩ := exact_ k
  exact ⟨o, ho, two, live, m, amount, by rw [direction, hf], digest, by omega⟩

/-- What an original event cleared of the debt; a refund gave it back. -/
def Event.cleared (o : Event) : Int :=
  if o.parts = {} then o.amount else o.parts.principal

/-- A reversal repeats the stored amount and components in the opposite direction, once, and the net payment stays
between zero and the highest amount that the source could owe. -/
@[rule "B-BR-FIS-012"]
theorem reversal_repeats_the_stored_values (a : Account) (c : Command) (e : Event) (k : c.kind = .reverse)
    (h : apply a c = .ok e) :
    ∃ o, c.original = some o ∧ o.reversed = false ∧ e.kind = .reverse ∧ e.amount = o.amount ∧ e.parts = o.parts ∧
      e.direction = o.direction.map Dir.flip ∧
      (o.kind = .refund → o.parts = {} ∧ a.paid + o.amount ≤ a.ceiling) ∧
      (o.kind ≠ .refund → o.cleared ≤ a.paid) := by
  have l := linked (.inr k) h
  obtain ⟨o, ho, live, _⟩ := link_ok l
  refine ⟨o, ho, live, ?_⟩
  by_cases w : o.kind = .writeOff
  · unfold link at l
    rw [ho] at l
    simp only [w, ite_true] at l
    unfold undoWriteOff at l
    obtain ⟨_, l⟩ := passed l
    split at l
    · rename_i d own hd _
      obtain ⟨x, l⟩ := passed l
      injection l with l; subst l
      simp only [not_or, ne_eq, Classical.not_not] at x
      have some_ : o.parts ≠ {} := by
        intro t; have := x.2.1.1.1; rw [t] at this; simp at this
      refine ⟨rfl, x.2.2.2.2.2.2.1.symm, rfl, by simp [hd], fun t => by simp [w] at t, fun _ => ?_⟩
      simp only [Event.cleared, some_, ite_false]
      omega
    · cases l
  · obtain ⟨principal, flow, hp, hf, two, _, undone⟩ := flow_link ho w l
    obtain ⟨settled, refunded, e_⟩ := undone (by simp [k])
    subst e_
    have clearedIs : principal = o.cleared ∧ (o.kind = .refund → o.parts = {}) := by
      unfold Event.principal at hp
      split at hp
      · rename_i t; injection hp with hp; simp [Event.cleared, t, hp]
      · rename_i t; split at hp
        · rename_i s; injection hp with hp; simp [Event.cleared, t, hp, s.1]
        · cases hp
    refine ⟨rfl, rfl, rfl, by simp [hf], fun t => ⟨clearedIs.2 t, ?_⟩, fun t => ?_⟩
    · have := clearedIs.2 t
      have e : principal = o.amount := by rw [clearedIs.1]; simp [Event.cleared, this]
      have := refunded t
      omega
    · rw [← clearedIs.1]
      exact settled (two.resolve_right t)

/-- No event can be used twice: a reversed one accepts neither a match nor another reversal. -/
@[rule "B-BR-FIS-012" "B-BR-FIS-013"]
theorem reversed_event_is_spent (a : Account) (c : Command) (o : Event) (k : c.kind = .match_ ∨ c.kind = .reverse)
    (ho : c.original = some o) (spent : o.reversed = true) : ∀ e, apply a c ≠ .ok e := by
  intro e ok
  obtain ⟨o', ho', live, _⟩ := link_ok (linked k ok)
  rw [ho] at ho'; injection ho' with ho'; subst ho'; simp [spent] at live

/-! ### Write-off (B-BR-FIS-282) -/

/-- A write-off closes exactly the whole open balance, once, with the reason of its direction. No money moves and no
reference is kept. -/
@[rule "B-BR-FIS-282"]
theorem write_off_closes_the_exact_balance (a : Account) (amount revision : Int) (reason : String) (e : Event)
    (h : writeOff a amount reason revision = .ok e) :
    0 < amount ∧ a.paid + amount = a.due ∧ revision = a.revision ∧ a.writeOffs = 0 ∧ e.amount = 0 ∧ e.digest = 0 ∧
      e.parts = { principal := amount, reason := reason } ∧ e.direction = a.kind.direction ∧
      (a.kind.direction = some .in_ → reason = "UNCOLLECTIBLE") ∧
          (a.kind.direction = some .out → reason = "FORGIVEN") := by
  unfold writeOff at h
  split at h
  · cases h
  · cases h
  · rename_i p d hp hd
    simp only at h
    split at h
    · cases h
    split at h
    · cases h
    rename_i x y
    injection h with h; subst h
    have closes : ({ principal := amount, reason := reason } : Components).closes d := by
      by_cases t : ({ principal := amount, reason := reason } : Components).closes d
      · exact t
      · exact absurd t x
    obtain ⟨_, _, bal, over, _⟩ := balance_is_the_difference a p hp
    have notOver : ¬ p.state = .overpaid := fun t => y (.inr (.inr (.inr (.inl t))))
    have notLess : ¬ a.due < a.paid := fun t => notOver (over.2 t)
    simp only [notLess, ite_false] at bal
    have pos : 1 ≤ amount := closes.1.1
    obtain ⟨d', hd', _, ep⟩ := position_ok hp
    rw [hd] at hd'; injection hd' with hd'; subst hd'
    refine ⟨by omega, by omega, by omega, by omega, rfl, rfl, rfl, ?_, ?_, ?_⟩
    · rw [hd, ep]; unfold place; simp only [notLess, ite_false]; repeat' split
      all_goals rfl
    · intro t; rw [hd] at t; injection t with t; subst t; exact closes.2.2.2.2
    · intro t; rw [hd] at t; injection t with t; subst t; exact closes.2.2.2.2

/-- While a write-off stands, no earlier payment can be reversed: the write-off itself is undone first. -/
@[rule "B-BR-FIS-282"]
theorem write_off_is_undone_first (a : Account) (c : Command) (o : Event) (k : c.kind = .reverse)
    (ho : c.original = some o) (pay : o.kind ≠ .writeOff) (stands : a.writeOffs ≠ 0) : ∀ e, apply a c ≠ .ok e := by
  intro e ok
  have l := linked (.inr k) ok
  simp [link, ho, pay, k, stands] at l

/-! ### Bank transaction in parts (B-BR-FIS-138) -/

/-- The active parts never pass the whole transaction, and every part repeats its total, method and direction. A
reference without active parts starts again. -/
@[rule "B-BR-FIS-138"]
theorem parts_never_pass_the_transaction (t : Transfer) (e : Event) (n : Int) (h : allocate t e = .ok n) :
    n = t.allocated + e.amount ∧ 0 < n ∧ n ≤ e.whole ∧
      (t ≠ {} → t.total = e.whole ∧ t.direction = e.direction ∧ t.method = e.method) := by
  unfold allocate at h
  split at h
  · cases h
  split at h
  · rename_i x z
    injection h with h
    subst z
    exact ⟨by simp; omega, by omega, by omega, fun t => absurd rfl t⟩
  split at h
  · cases h
  split at h
  · cases h
  rename_i x z y w
  injection h with h
  have total : t.total = e.whole := by
    by_cases s : t.total = e.whole
    · exact s
    · exact absurd (.inl s) w
  have direction : t.direction = e.direction := by
    by_cases s : t.direction = e.direction
    · exact s
    · exact absurd (.inr (.inl s)) w
  have method : t.method = e.method := by
    by_cases s : t.method = e.method
    · exact s
    · exact absurd (.inr (.inr (.inl s))) w
  exact ⟨h.symm, by omega, by omega, fun _ => ⟨total, direction, method⟩⟩

/-! ### Batches (B-BR-FIS-036) -/

theorem planFrom_ok {rows : List Row} : ∀ {done : List Row} {out}, planFrom done rows = .ok out →
    out.length = rows.length ∧
    (∀ r ∈ rows, r.command.kind = .match_ ∧ r.entry ≠ 0 ∧ r.original ≠ 0 ∧ r.command.revision = r.account.revision ∧
      r.original ∉ done.map (·.original) ∧ r.command.digest ∉ done.map (·.command.digest)) ∧
    (rows.map (·.original)).Nodup ∧ (rows.map (·.command.digest)).Nodup := by
  induction rows with
  | nil => intro done out h; simp only [planFrom] at h; injection h with h; subst h; simp
  | cons row rest ih =>
    intro done out h
    simp only [planFrom] at h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    rename_i x _ y _ event _
    cases inner : planFrom (row :: done) rest with
    | error e => simp [inner, Except.map] at h
    | ok tail =>
      simp only [inner, Except.map] at h
      injection h with h
      subst h
      obtain ⟨len, each, first, second⟩ := ih inner
      simp only [List.contains_eq_mem, decide_eq_true_eq, not_or, ne_eq, Classical.not_not] at x
      have rev : row.command.revision = row.account.revision := by omega
      refine ⟨by simp [len], ?_, ?_, ?_⟩
      · intro r hr
        rcases List.mem_cons.1 hr with e | hr
        · subst e; exact ⟨x.2.2.2.2, x.1, x.2.1, rev, x.2.2.1, x.2.2.2.1⟩
        · obtain ⟨a, b, c, d, e, f⟩ := each r hr
          exact ⟨a, b, c, d, fun t => e (by simp only [List.map_cons, List.mem_cons]; exact .inr t),
            fun t => f (by simp only [List.map_cons, List.mem_cons]; exact .inr t)⟩
      · simp only [List.map_cons, List.nodup_cons]
        refine ⟨?_, first⟩
        intro t; obtain ⟨r, hr, e⟩ := List.mem_map.1 t
        exact (each r hr).2.2.2.2.1 (by simp [e])
      · simp only [List.map_cons, List.nodup_cons]
        refine ⟨?_, second⟩
        intro t; obtain ⟨r, hr, e⟩ := List.mem_map.1 t
        exact (each r hr).2.2.2.2.2 (by simp [e])

/-- A batch has 1 to 20 matches of distinct payments and references, each reviewed at the present revision of its
account. It answers one event per line, or nothing at all. -/
@[rule "B-BR-FIS-036"]
theorem batch_is_whole_and_distinct (rows : List Row) (out : List (Int × Event)) (h : plan rows = .ok out) :
    0 < rows.length ∧ rows.length ≤ 20 ∧ out.length = rows.length ∧
      (rows.map (·.original)).Nodup ∧ (rows.map (·.command.digest)).Nodup ∧
      ∀ r ∈ rows, r.command.kind = .match_ ∧ r.command.revision = r.account.revision := by
  unfold plan at h
  split at h
  · cases h
  · rename_i x
    obtain ⟨len, each, a, b⟩ := planFrom_ok h
    have : rows.length ≠ 0 := fun t => x (.inl (List.length_eq_zero_iff.1 t))
    exact ⟨by omega, by omega, len, a, b, fun r hr => ⟨(each r hr).1, (each r hr).2.2.2.1⟩⟩

/-- Each match of the same account takes the next revision. -/
@[rule "B-BR-FIS-036"]
theorem each_match_takes_the_next_revision (done : List Row) (row : Row) (rest : List Row) (r : Int) (e : Event)
    (tail : List (Int × Event)) (h : planFrom done (row :: rest) = .ok ((r, e) :: tail)) :
    r = row.account.revision + (done.filter (·.entry = row.entry)).length := by
  simp only [planFrom] at h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  split at h
  · cases h
  cases inner : planFrom (row :: done) rest with
  | error _ => simp [inner, Except.map] at h
  | ok t => simp only [inner, Except.map] at h; injection h with h; injection h with h; injection h with h; exact h.symm

/-! ### Cases for the code -/

def dirCode (d : Option Dir) : String := d.elim "" Dir.code

def accountJson (a : Account) : Json := Json.mkObj [("kind", a.kind.code), ("corrected", a.corrected),
  ("customer_returns", a.customerReturns),
  ("n", toJson [a.face, a.paid, a.revision, a.unmatched, a.adjustments, a.current, a.writeOffs])]

def eventJson (e : Event) : Json := Json.mkObj [("kind", e.kind.code), ("method", e.method),
  ("direction", dirCode e.direction), ("digest", e.digest), ("matched", e.isMatched), ("reversed", e.reversed),
  ("reason", e.parts.reason),
  ("n", toJson [e.amount, e.total, e.parts.principal, e.parts.interest, e.parts.discount, e.parts.fee])]

def noEvent : Json := Json.null

def answer : Except Refusal Event → Json
  | .ok e => Json.mkObj [("refused", ""), ("event", eventJson e)]
  | .error r => Json.mkObj [("refused", r.code), ("event", noEvent)]

def commandJson (c : Command) : Json := Json.mkObj [("kind", c.kind.code), ("method", c.method),
  ("direction", dirCode c.direction), ("digest", c.digest), ("n", toJson [c.amount, c.revision, c.total]),
  ("original", c.original.elim Json.null eventJson)]

def positionCase (a : Account) : Json :=
  vector (accountJson a) (match position a with
    | .ok p => Json.mkObj [("refused", ""), ("n", toJson [p.due, p.balance]), ("direction", p.direction.code),
        ("state", p.state.code)]
    | .error r => Json.mkObj [("refused", r.code), ("n", toJson ([0, 0] : List Int)), ("direction", ""), ("state", "")])

/-- One payment of the account, still without a match. -/
def paid (k : Source) (n : Int) : Account := { kind := k, face := 100, paid := n, revision := 2, unmatched := 1 }

def good : List Account :=
  [ { kind := .sale, face := 100 }, paid .sale 40, paid .sale 100,
      { paid .sale 40 with corrected := true, revision := 3 },
    { kind := .sale, face := 100, corrected := true, revision := 2 },
    { paid .sale 100 with adjustments := 1, revision := 3, current := 70, customerReturns := true },
    { paid .purchase 100 with adjustments := 1, revision := 3, current := 60 }, paid .purchase 30,
    { paid .purchase 100 with adjustments := 1, revision := 3, current := 250 }, paid .expense 100, paid .service 1,
    { kind := .openingReceivable, face := 100 }, { kind := .openingPayable, face := 100 } ]

/-- The same account with one number out of place. -/
def spoiled (a : Account) : List Account :=
  [ { a with face := 0 }, { a with face := maxValue + 1 }, { a with paid := -1 }, { a with paid := 101 },
    { a with revision := 0 }, { a with revision := maxRevision }, { a with revision := maxRevision + 1 },
    { a with unmatched := -1 }, { a with unmatched := 2 }, { a with adjustments := -1 },
        { a with adjustments := a.revision },
    { a with current := -1 }, { a with current := 101 }, { a with writeOffs := 1 }, { a with writeOffs := 2 },
    { a with customerReturns := !a.customerReturns }, { a with revision := a.revision - 1 }, { a with paid := 0 } ]

def positionCases : List Json :=
  (Source.all.map fun k => positionCase { kind := k, face := 100 }) ++ good.map positionCase ++
  (good.take 8).flatMap (fun a => (spoiled a).map positionCase) ++
  [ positionCase { kind := .sale, face := 100, paid := 100, revision := 2, writeOffs := 1 },
    positionCase { kind := .sale, face := 100, paid := 90, revision := 2, writeOffs := 1 },
    positionCase { kind := .sale, face := maxValue }, positionCase { paid .sale 1 with unmatched := 2, revision := 3 } ]

def applyCase (a : Account) (c : Command) : Json :=
  vector (Json.mkObj [("account", accountJson a), ("command", commandJson c)]) (answer (apply a c))

def pay (n : Int) (r : Int) : Command := { kind := .settle, method := "PIX", digest := 7, amount := n, revision := r }

def paymentCases : List Json :=
  (good.flatMap fun a => ([1, 60, 61, 100, 101] : List Int).flatMap fun n =>
    [applyCase a (pay n a.revision), applyCase a { pay n a.revision with kind := .refund }]) ++
  (let a : Account := { kind := .sale, face := 100 }
   let c := pay 40 1
   [ { c with revision := 0 }, { c with revision := 2 }, { c with revision := maxRevision + 1 }, { c with amount := 0 },
     { c with amount := -5 }, { c with amount := maxValue + 1 }, { c with method := "" }, { c with method := "CHEQUE" },
     { c with method := "CASH" }, { c with method := "CARD" }, { c with method := "TRANSFER" },
         { c with method := "OTHER" },
     { c with digest := 0 }, { c with direction := some .in_ }, { c with original := some { kind := .settle } },
     { c with total := 40 }, { c with total := 39 }, { c with total := 41 }, { c with total := -1 },
     { c with total := maxValue }, { c with total := maxValue + 1 },
         { c with kind := .writeOff } ].map (applyCase a)) ++
  [ applyCase { paid .sale 40 with revision := maxRevision - 1 } (pay 1 (maxRevision - 1)),
    applyCase { paid .sale 40 with revision := maxRevision - 2 } (pay 1 (maxRevision - 2)) ]

/-- The payment of 40 that the cases match and reverse. -/
def stored : Event := { kind := .settle, direction := some .in_, digest := 7, amount := 40 }

def matching (r : Int) (o : Event) : Command :=
  { kind := .match_, direction := some .in_, digest := 7, amount := 40, revision := r, original := some o }

def undoing (r : Int) (o : Event) : Command := { kind := .reverse, revision := r, original := some o }

def linkCases : List Json :=
  let a := paid .sale 40
  let returned : Account := { paid .sale 100 with corrected := true, revision := 4, paid := 60, unmatched := 2 }
  let back : Event := { stored with kind := .refund, direction := some .out }
  let parts : Components := { principal := 40, interest := 5, discount := 2, fee := 1 }
  let whole : Event := { stored with amount := 42, parts := parts }
  let closed : Account := { kind := .sale, face := 100, paid := 100, revision := 3, unmatched := 1, writeOffs := 1 }
  let off : Event :=
    { kind := .writeOff, method := "OTHER", direction := some .in_,
      parts := { principal := 60, reason := "UNCOLLECTIBLE" } }
  let events : List Event :=
    [ stored, { stored with isMatched := true }, { stored with reversed := true }, { stored with kind := .match_ },
      { stored with kind := .reverse }, { stored with direction := some .out }, { stored with direction := none },
      { stored with digest := 0 }, { stored with digest := 8 }, { stored with method := "" },
          { stored with amount := 0 },
      { stored with amount := 41 }, { stored with amount := 101 }, { stored with total := 40 },
          { stored with total := 39 },
      { stored with total := 50 }, back, whole, { whole with amount := 41 }, { whole with kind := .refund }, off ]
  (events.flatMap fun o => [applyCase a (matching 2 o), applyCase a (undoing 2 o)]) ++
  ([back, stored, { back with direction := some .in_ }].flatMap fun o =>
    [ applyCase returned { matching 4 o with direction := some .out }, applyCase returned (matching 4 o),
      applyCase returned (undoing 4 o) ]) ++
  [ applyCase { returned with paid := 61 } (undoing 4 back), applyCase { returned with paid := 39 } (undoing 4 stored),
    applyCase a { matching 2 stored with amount := 39 }, applyCase a { matching 2 stored with digest := 8 },
    applyCase a { matching 2 stored with digest := 0 }, applyCase a { matching 2 stored with direction := some .out },
    applyCase a { matching 2 stored with direction := none }, applyCase a { matching 2 stored with method := "PIX" },
    applyCase a { matching 2 stored with total := 40 }, applyCase a { matching 2 stored with original := none },
    applyCase a { matching 1 stored with revision := 1 },
        applyCase a { matching 2 { stored with total := 50 } with amount := 50 },
    applyCase { a with unmatched := 0, revision := 3 } (matching 3 stored),
    applyCase { a with unmatched := 0, revision := 3 } (undoing 3 { stored with isMatched := true }),
    applyCase a { undoing 2 stored with amount := 40 }, applyCase a { undoing 2 stored with digest := 7 },
    applyCase a { undoing 2 stored with direction := some .in_ }, applyCase a { undoing 2 stored with method := "PIX" },
    applyCase a { undoing 2 stored with total := 1 }, applyCase a { undoing 2 stored with original := none },
    applyCase closed (undoing 3 stored), applyCase closed (undoing 3 off), applyCase closed (matching 3 off),
    applyCase closed (undoing 3 { off with reversed := true }),
        applyCase closed (undoing 3 { off with isMatched := true }),
    applyCase closed (undoing 3 { off with direction := some .out }),
        applyCase closed (undoing 3 { off with amount := 60 }),
    applyCase closed (undoing 3 { off with parts := { principal := 60, reason := "FORGIVEN" } }),
    applyCase closed (undoing 3 { off with parts := { principal := 101, reason := "UNCOLLECTIBLE" } }),
    applyCase closed (matching 3 stored) ]

def writeOffCases : List Json :=
  (good.flatMap fun a => ([(a.due - a.paid, "UNCOLLECTIBLE"), (a.due - a.paid, "FORGIVEN"), (a.due - a.paid - 1,
      "UNCOLLECTIBLE"),
      (a.due - a.paid + 1, "FORGIVEN"), (a.due - a.paid, "")] : List (Int × String)).map fun (n, reason) =>
    vector (Json.mkObj [("account", accountJson a), ("amount", n), ("reason", reason), ("revision", a.revision)])
      (answer (writeOff a n reason a.revision))) ++
  ([({ kind := .sale, face := 100 }, 100, 2),
      ({ kind := .sale, face := 100, paid := 100, revision := 2, writeOffs := 1 }, 0, 2),
    ({ paid .sale 40 with revision := maxRevision - 1 }, 60, maxRevision - 1),
    ({ kind := .withdrawal, face := 100 }, 100, 1)] : List (Account × Int × Int)).map fun (a, n, r) =>
    vector (Json.mkObj [("account", accountJson a), ("amount", n), ("reason", "UNCOLLECTIBLE"), ("revision", r)])
      (answer (writeOff a n "UNCOLLECTIBLE" r))

def settleCases : List Json :=
  let one (a : Account) (p : Components) (total : Int) : Json :=
    vector (Json.mkObj [("account", accountJson a), ("n", toJson [p.principal, p.interest, p.discount, p.fee]),
      ("reason", p.reason), ("total", total), ("revision", a.revision)]) (answer (settle a p 7 "PIX" total a.revision))
  let parts : List Components :=
    [ { principal := 40 }, { principal := 40, interest := 5, discount := 2, fee := 1 },
        { principal := 40, discount := 40 },
      { principal := 40, discount := 41 }, { principal := 40, interest := 5, discount := 41 },
          { principal := 40, discount := 39, fee := 1 },
          { principal := 40, fee := 40 },
      { principal := 0, interest := 5 }, { principal := 40, interest := -1 }, { principal := 40, fee := -1 },
      { principal := 40, discount := -1 }, { principal := 101 }, { principal := 40, reason := "FORGIVEN" },
      { principal := 40, interest := maxValue }, { principal := 40, interest := maxValue + 1 },
      { principal := 40, fee := maxValue + 1 } ]
  [ { kind := .sale, face := 100 }, { kind := .purchase, face := 100 },
      { kind := .withdrawal, face := 100 } ].flatMap fun a =>
    parts.flatMap fun p => [one a p 40, one a p 42, one a p 44, one a p 0]

def allocateCases : List Json :=
  let transfers : List Transfer :=
    [ {}, ⟨100, 60, some .in_, "PIX"⟩, ⟨100, 100, some .in_, "PIX"⟩, ⟨100, 60, some .out, "PIX"⟩, ⟨100, 60,
        some .in_, "CASH"⟩,
      ⟨100, 0, some .in_, "PIX"⟩, ⟨100, 101, some .in_, "PIX"⟩, ⟨0, 1, some .in_, "PIX"⟩, ⟨99, 60, some .in_, "PIX"⟩ ]
  let events : List Event := [ { stored with total := 100 }, { stored with amount := 41, total := 100 }, stored,
    { stored with amount := 100 }, { stored with amount := 0 }, { stored with total := 39 },
        { stored with kind := .match_ },
    { stored with kind := .refund, total := 100 }, { stored with amount := 1, total := maxValue + 1 } ]
  transfers.flatMap fun t => events.map fun e =>
    vector (Json.mkObj [("total", t.total), ("allocated", t.allocated), ("direction", dirCode t.direction),
        ("method", t.method),
      ("event", eventJson e)]) (match allocate t e with
        | .ok n => Json.mkObj [("refused", ""), ("allocated", n)]
        | .error r => Json.mkObj [("refused", r.code), ("allocated", 0)])

def planCases : List Json :=
  let two : Account := { kind := .sale, face := 100, paid := 80, revision := 3, unmatched := 2 }
  let row (entry original : Nat) (a : Account) (digest : Nat) : Row :=
    ⟨entry, original, a, { matching a.revision { stored with digest := digest } with digest := digest }⟩
  let a := row 1 11 two 7
  let b := row 1 12 two 8
  let c := row 2 13 (paid .sale 40) 9
  let other : Row := ⟨3, 14, paid .purchase 30,
    { matching 2 { stored with digest := 10, amount := 25, direction := some .out, method := "CASH" } with
      digest := 10, amount := 25, direction := some .out }⟩
  let many (n : Nat) : List Row := (List.range n).map fun i => row (i + 1) (i + 100) (paid .sale 40) (i + 1)
  let runs : List (List Row) :=
    [ [], [a], [a, b], [a, b, c], [a, c, b], [a, other], [a, a], [a, { b with original := 11 }], [a, row 1 12 two 7],
        [{ a with entry := 0 }],
      [{ a with original := 0 }], [a, { b with account := { two with paid := 81 } }],
      [a, { b with command := { b.command with revision := 4 } }], [c,
          { b with command := { b.command with amount := 41 } }],
      [{ a with command := { a.command with kind := .settle } }], [a, b, row 1 14 two 10],
      [row 1 11 (paid .sale 40) 7, row 1 12 (paid .sale 40) 8], many 20, many 21 ]
  -- The events come too: what is written must be the match of its own line, not only the right number of lines.
  runs.map fun rows =>
    vector (toJson (rows.map fun r => Json.mkObj [("entry", r.entry), ("original", r.original), ("account",
        accountJson r.account),
      ("command", commandJson r.command)])) (match plan rows with
        | .ok out => Json.mkObj [("refused", ""), ("revisions", toJson (out.map (·.1))),
            ("events", toJson (out.map (eventJson ·.2)))]
        | .error r => Json.mkObj [("refused", r.code), ("revisions", toJson ([] : List Int)),
            ("events", toJson ([] : List Json))])

def vectors : List Vectors :=
  [ ⟨"fis1/cash-position", ["B-BR-FIS-011", "B-BR-FIS-012", "B-BR-FIS-277"], positionCases.toArray⟩,
    ⟨"fis1/cash-payment", ["B-BR-FIS-012", "B-BR-FIS-277"], paymentCases.toArray⟩,
    ⟨"fis1/cash-link", ["B-BR-FIS-012", "B-BR-FIS-013", "B-BR-FIS-282"], linkCases.toArray⟩,
    ⟨"fis1/cash-write-off", ["B-BR-FIS-282"], writeOffCases.toArray⟩,
    ⟨"fis1/cash-components", ["B-BR-FIS-012"], settleCases.toArray⟩,
    ⟨"fis1/cash-allocate", ["B-BR-FIS-138"], allocateCases.toArray⟩,
    ⟨"fis1/cash-plan", ["B-BR-FIS-036"], planCases.toArray⟩ ]

end Abastevo.Fis1Cash

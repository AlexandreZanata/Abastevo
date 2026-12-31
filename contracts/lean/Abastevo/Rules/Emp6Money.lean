import Abastevo.Kernel.Contract

/-! Costs that wait for a decision and money that is given back to an employee (`docs/enterprise/contract.md`,
B-BR-EMP-637, 666, 667 and 668). Amounts are centavos. -/

namespace Abastevo.Emp6Money

open Lean

/-! ### A held cost (`heldcost.Decide`) -/

inductive Choice | accept | refuse | other
  deriving DecidableEq, Repr

namespace Choice
def all : List Choice := [accept, refuse, other]
def code : Choice → String | accept => "ACCEPT" | refuse => "REFUSE" | other => "APPROVE"
end Choice

inductive Reason | empty | blank | said | long | twoLines
  deriving DecidableEq, Repr

namespace Reason
def all : List Reason := [empty, blank, said, long, twoLines]
def text : Reason → String
  | empty => "" | blank => "  " | said => "Synthetic" | long => "".pushn 'a' 281 | twoLines => "a\nb"
end Reason

/-- What the store reads of an item: its revision is 2 after the decision. -/
structure Item where
  revision : Nat := 1
  resolved : Bool := false
  /-- The reader signed the item or is responsible for it. -/
  own : Bool := false
  /-- Why it can only be refused; nothing when it can still be stored. -/
  blocked : String := ""
  /-- The deadline of the review passed. -/
  late : Bool := false
  deriving DecidableEq, Repr

structure Command where
  choice : Choice := .accept
  reason : Reason := .empty
  /-- The revision that the reviewer read. -/
  seen : Nat := 1
  same : Bool := true
  deriving DecidableEq, Repr

inductive Answer | accepted | refused | invalid | reasonRequired | conflict | self | unacceptable
  deriving DecidableEq, Repr

def Answer.code : Answer → String
  | accepted => "ACCEPTED" | refused => "REFUSED" | invalid => "INVALID" | reasonRequired => "REASON_REQUIRED"
  | conflict => "CONFLICT" | self => "SELF_APPROVAL" | unacceptable => "UNACCEPTABLE"

/-- `NewDecision` and then `Decide`. -/
def decide_ (i : Item) (c : Command) : Answer :=
  if c.seen = 0 ∨ c.choice = .other ∨ c.reason = .long ∨ c.reason = .twoLines then .invalid
  else if c.choice = .refuse ∧ (c.reason = .empty ∨ c.reason = .blank) then .reasonRequired
  else if c.reason = .blank then .invalid
  else if i.revision ≠ 1 ∨ i.resolved = true ∨ c.seen ≠ i.revision ∨ c.same = false then .conflict
  else if i.own = true then .self
  else if c.choice = .accept ∧ i.blocked ≠ "" then .unacceptable
  else if c.choice = .accept then .accepted else .refused

/-- The item after an answer. -/
def after (i : Item) (a : Answer) : Item :=
  if a = .accepted ∨ a = .refused then { i with revision := 2, resolved := true } else i

theorem decided {i : Item} {c : Command} {a : Answer} (h : decide_ i c = a) (w : a = .accepted ∨ a = .refused) :
    i.revision = 1 ∧ i.resolved = false ∧ i.own = false ∧ (a = .accepted → i.blocked = "") ∧
      (a = .refused → c.reason = .said) := by
  unfold decide_ at h
  split at h
  · subst h; simp at w
  · rename_i shape
    split at h
    · subst h; simp at w
    · rename_i why
      split at h
      · subst h; simp at w
      · split at h
        · subst h; simp at w
        · rename_i version
          split at h
          · subst h; simp at w
          · rename_i own
            simp only [not_or, Decidable.not_not] at version shape
            refine ⟨version.1, by simpa using version.2.1, by simpa using own, ?_⟩
            split at h
            · subst h; simp at w
            · rename_i fits
              split at h
              · rename_i yes; subst h; simpa [yes] using fits
              · rename_i no
                subst h
                have : c.choice = .refuse := by cases k : c.choice <;> simp_all
                simp only [this, true_and, not_or] at why
                refine ⟨nofun, fun _ => ?_⟩
                cases r : c.reason <;> simp_all

/-- Nobody decides a cost that they signed or are responsible for. -/
@[rule "B-BR-EMP-637"]
theorem nobody_decides_their_own_cost (i : Item) (c : Command) (h : i.own = true) :
    decide_ i c ≠ .accepted ∧ decide_ i c ≠ .refused := by
  constructor <;> intro a
  · exact absurd (decided a (.inl rfl)).2.2.1 (by simp [h])
  · exact absurd (decided a (.inr rfl)).2.2.1 (by simp [h])

/-- A cost is decided once: whatever comes after the first decision changes nothing, so it is never stored twice. -/
@[rule "B-BR-EMP-637"]
theorem a_cost_is_decided_once (i : Item) (first second : Command)
    (h : decide_ i first = .accepted ∨ decide_ i first = .refused) :
    decide_ (after i (decide_ i first)) second ≠ .accepted ∧ decide_ (after i (decide_ i first)) second ≠ .refused := by
  have done : (after i (decide_ i first)).revision = 2 := by simp [after, h]
  constructor <;> intro a
  · have := (decided a (.inl rfl)).1; omega
  · have := (decided a (.inr rfl)).1; omega

/-- A cost that can no longer be stored is only refused, and a refusal says why. -/
@[rule "B-BR-EMP-637"]
theorem what_no_longer_fits_is_only_refused (i : Item) (c : Command) :
    (i.blocked ≠ "" → decide_ i c ≠ .accepted) ∧ (decide_ i c = .refused → c.reason = .said) :=
  ⟨fun b a => b ((decided a (.inl rfl)).2.2.2.1 rfl), fun r => (decided r (.inr rfl)).2.2.2.2 rfl⟩

/-- The deadline of the review closes nothing: after it, another person still accepts or refuses. -/
@[rule "B-BR-EMP-637"]
theorem a_late_cost_is_still_decided (i : Item) (open_ : i.revision = 1 ∧ i.resolved = false) (other : i.own = false) :
    decide_ i { choice := .refuse, reason := .said } = .refused ∧
      (i.blocked = "" → decide_ i {} = .accepted) := by
  constructor
  · simp [decide_, open_, other]
  · intro b; simp [decide_, open_, other, b]

/-! ### What the company owes to an employee (`ReimbursementFacts.Admit`) -/

inductive Kind | payment | reversal
  deriving DecidableEq, Repr

structure Entry where
  id : Nat
  kind : Kind
  amount : Nat
  /-- The payment that a reversal takes back. -/
  of : Nat := 0
  deriving DecidableEq, Repr

/-- `due` is the share of the company in the approved cost. Days are numbers. -/
structure Ledger where
  due : Nat := 3250
  first : Nat := 2
  today : Nat := 20
  entries : List Entry := []
  deriving DecidableEq, Repr

/-- What was paid and not taken back; the store sums it in the same way. -/
def balance : List Entry → Int
  | [] => 0
  | e :: rest => (match e.kind with | .payment => (e.amount : Int) | .reversal => -(e.amount : Int)) + balance rest

/-- Every entry makes the next revision. -/
def Ledger.revision (l : Ledger) : Nat := l.entries.length + 1

def methods : List String := ["PIX", "TRANSFER", "CASH", "PAYROLL", "OTHER"]

/-- Nothing in `reverses` is a payment. A missing amount, day or method is empty, and day zero is no real day. -/
structure Request where
  seen : Nat := 1
  own : Bool := false
  amount : Option Nat := some 1250
  day : Option Nat := some 20
  method : String := "PIX"
  note : Reason := .empty
  reverses : Option Nat := none
  deriving DecidableEq, Repr

inductive Refusal | self | conflict | invalid | early | later | missing
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String
  | self => "SELF_APPROVAL" | conflict => "CONFLICT" | invalid => "INVALID" | early => "DAY_TOO_EARLY"
  | later => "DAY_AFTER_TODAY" | missing => "NOT_FOUND"

/-- The first entry that settles the question: the reversal of the same payment, or the payment itself. -/
def admit (l : Ledger) (r : Request) : Except Refusal (Kind × Nat) :=
  if r.own = true then .error .self
  else if r.seen ≠ l.revision then .error .conflict
  else if r.note = .blank ∨ r.note = .long ∨ r.note = .twoLines then .error .invalid
  else match r.reverses with
    | none =>
      match r.amount with
      | none => .error .invalid
      | some a =>
        if a = 0 ∨ (l.due : Int) - balance l.entries < a ∨ methods.contains r.method = false then .error .invalid
        else match r.day with
          | none | some 0 => .error .invalid
          | some d => if l.today < d then .error .later else if d < l.first then .error .early else .ok (.payment, a)
    | some id =>
      if r.amount.isSome ∨ r.day.isSome ∨ r.method ≠ "" ∨ r.note = .empty then .error .invalid
      else if l.entries.any (fun e => e.kind == .reversal && e.of == id) then .error .conflict
      else match l.entries.find? (fun e => e.kind == .payment && e.id == id) with
        | none => .error .missing
        | some e => .ok (.reversal, e.amount)

/-- The ledger after an accepted request; its entry has the number of its revision. -/
def record (l : Ledger) (r : Request) (kind : Kind) (amount : Nat) : Ledger :=
  { l with entries := l.entries ++ [⟨l.revision, kind, amount, r.reverses.getD 0⟩] }

def step (l : Ledger) (r : Request) : Ledger :=
  match admit l r with | .ok (kind, amount) => record l r kind amount | .error _ => l

theorem balance_append (a b : List Entry) : balance (a ++ b) = balance a + balance b := by
  induction a with
  | nil => simp [balance]
  | cons e rest ih => simp only [List.cons_append, balance, ih]; omega

/-- An accepted payment: the right person, the last revision, and an amount inside what is still owed. -/
theorem paid {l : Ledger} {r : Request} {a : Nat} (h : admit l r = .ok (.payment, a)) :
    r.own = false ∧ r.seen = l.revision ∧ 1 ≤ a ∧ (a : Int) ≤ l.due - balance l.entries ∧ r.reverses = none ∧
      ∃ d, r.day = some d ∧ l.first ≤ d ∧ d ≤ l.today := by
  unfold admit at h
  split at h
  · cases h
  · split at h
    · cases h
    · rename_i own seen
      split at h
      · cases h
      · split at h
        · split at h
          · cases h
          · split at h
            · cases h
            · rename_i none_ _ b _ inside
              simp only [not_or] at inside
              split at h
              · cases h
              · cases h
              · rename_i d _ day
                split at h
                · cases h
                · split at h
                  · cases h
                  · simp only [Except.ok.injEq, Prod.mk.injEq, true_and] at h
                    subst h
                    exact ⟨by simpa using own, by simpa using seen, by omega, by omega, none_, d, day,
                      by omega, by omega⟩
        · split at h
          · cases h
          · split at h
            · cases h
            · split at h <;> cases h

/-- An accepted reversal: the right person, the last revision, and the exact amount of a payment not yet reversed. -/
theorem taken_back {l : Ledger} {r : Request} {a : Nat} (h : admit l r = .ok (.reversal, a)) :
    r.own = false ∧ r.seen = l.revision ∧ r.note = .said ∧ ∃ id, r.reverses = some id ∧
      (∀ e ∈ l.entries, e.kind = .reversal → e.of ≠ id) ∧
      ∃ e ∈ l.entries, e.kind = .payment ∧ e.id = id ∧ e.amount = a := by
  unfold admit at h
  split at h
  · cases h
  · split at h
    · cases h
    · rename_i own seen
      split at h
      · cases h
      · rename_i note
        split at h
        · split at h
          · cases h
          · split at h
            · cases h
            · split at h
              · cases h
              · cases h
              · split at h
                · cases h
                · split at h <;> cases h
        · rename_i id named
          split at h
          · cases h
          · rename_i shape
            split at h
            · cases h
            · rename_i fresh
              split at h
              · cases h
              · rename_i e found
                simp only [Except.ok.injEq, Prod.mk.injEq, true_and] at h
                have at_ := List.find?_some found
                simp only [Bool.and_eq_true, beq_iff_eq] at at_
                refine ⟨by simpa using own, by simpa using seen, ?_, id, named, ?_, e, List.mem_of_find?_eq_some found,
                  at_.1, at_.2, h⟩
                · simp only [not_or] at note shape
                  cases r' : r.note <;> simp_all
                · intro x m k o
                  apply fresh
                  simp only [List.any_eq_true, Bool.and_eq_true, beq_iff_eq]
                  exact ⟨x, m, k, o⟩

/-- Nobody records or takes back the money that they receive. -/
@[rule "B-BR-EMP-667"]
theorem nobody_records_their_own_money (l : Ledger) (r : Request) (h : r.own = true) : step l r = l := by
  simp [step, admit, h]

/-- What was paid never passes what is owed, one payment after the other, in any order of requests. -/
@[rule "B-BR-EMP-667"]
theorem the_company_never_pays_more_than_it_owes (requests : List Request) (l : Ledger)
    (h : balance l.entries ≤ l.due) : balance (requests.foldl step l).entries ≤ l.due := by
  suffices ∀ m : Ledger, m.due = l.due → balance m.entries ≤ l.due →
      balance (requests.foldl step m).entries ≤ l.due from this l rfl h
  induction requests with
  | nil => intro m _ b; exact b
  | cons r rest ih =>
    intro m same b
    simp only [List.foldl_cons]
    refine ih _ ?_ ?_
    · unfold step; split <;> simp [record, same]
    · unfold step
      split
      · rename_i kind a ok
        simp only [record, balance_append, balance]
        cases kind
        · have := (paid ok).2.2.2.1; simp only; omega
        · simp only; omega
      · exact b

/-- Two people that read the same revision cannot both pay: after the first one, the other is refused. -/
@[rule "B-BR-EMP-667"]
theorem the_same_debt_is_not_paid_twice (l : Ledger) (one other : Request) (a : Kind × Nat)
    (h : admit l one = .ok a) (read : other.seen = one.seen) (someone : other.own = false) :
    admit (step l one) other = .error .conflict := by
  have seen : one.seen = l.revision := by
    obtain ⟨kind, n⟩ := a
    cases kind
    · exact (paid h).2.1
    · exact (taken_back h).2.1
  have next : (step l one).revision = l.revision + 1 := by simp [step, h, record, Ledger.revision]
  have : other.seen ≠ (step l one).revision := by omega
  simp [admit, someone, this]

/-- A payment has a day of its own: not before the cost and not after today. -/
@[rule "B-BR-EMP-667"]
theorem a_payment_is_from_the_cost_to_today (l : Ledger) (r : Request) (a : Nat) (h : admit l r = .ok (.payment, a)) :
    1 ≤ a ∧ ∃ d, r.day = some d ∧ l.first ≤ d ∧ d ≤ l.today := ⟨(paid h).2.2.1, (paid h).2.2.2.2.2⟩

/-- A reversal has a reason and gives back exactly one payment, whole. Nothing is removed from the history. -/
@[rule "B-BR-EMP-668"]
theorem a_reversal_gives_back_one_whole_payment (l : Ledger) (r : Request) (a : Nat)
    (h : admit l r = .ok (.reversal, a)) : r.note = .said ∧ balance (step l r).entries = balance l.entries - a ∧
      l.entries <+: (step l r).entries ∧ ∃ e ∈ l.entries, e.kind = .payment ∧ e.amount = a := by
  obtain ⟨_, _, note, id, _, _, e, m, kind, _, amount⟩ := taken_back h
  refine ⟨note, ?_, ?_, e, m, kind, amount⟩
  · simp only [step, h, record, balance_append, balance]; omega
  · simp only [step, h, record]; exact List.prefix_append ..

/-- A payment is given back once: after its reversal no other request reverses it, whatever happened in between. -/
@[rule "B-BR-EMP-668"]
theorem a_payment_is_reversed_once (l : Ledger) (r again : Request) (a b : Nat) (later : List Request)
    (h : admit l r = .ok (.reversal, a)) (same : again.reverses = r.reverses) :
    admit (later.foldl step (step l r)) again ≠ .ok (.reversal, b) := by
  intro twice
  obtain ⟨_, _, _, id, named, _⟩ := taken_back h
  obtain ⟨_, _, _, id', named', fresh, _⟩ := taken_back twice
  obtain rfl : id = id' := by rw [same, named] at named'; exact Option.some.inj named'
  have grows : ∀ (rs : List Request) (m : Ledger) (e : Entry), e ∈ m.entries → e ∈ (rs.foldl step m).entries := by
    intro rs
    induction rs with
    | nil => intro m e k; exact k
    | cons x rest ih =>
      intro m e k
      refine ih _ e ?_
      unfold step; split
      · simp only [record, List.mem_append]; exact .inl k
      · exact k
  refine fresh ⟨l.revision, .reversal, a, id⟩ (grows later _ _ ?_) rfl rfl
  simp [step, h, record, named]

/-- The states that a person reads. -/
inductive State | «open» | partly | settled | over
  deriving DecidableEq, Repr

def State.code : State → String
  | «open» => "OPEN" | partly => "PARTIALLY_SETTLED" | settled => "SETTLED" | over => "OVERPAID"

/-- `ReimbursementState`. -/
def state (due paid : Int) : State :=
  if due < paid then .over else if paid = due then .settled else if paid = 0 then .«open» else .partly

/-- The state tells the money: settled when nothing is owed, open when nothing was paid, and paid too much only when
the company has something to receive. -/
@[rule "B-BR-EMP-667" "B-BR-EMP-668"]
theorem the_state_tells_the_money (due paid : Int) (_ : 0 ≤ paid) :
    (state due paid = .settled ↔ due - paid = 0) ∧ (state due paid = .over ↔ due < paid) ∧
    (state due paid = .«open» ↔ paid = 0 ∧ 0 < due) ∧ (state due paid = .partly ↔ 0 < paid ∧ paid < due) := by
  unfold state
  repeat' split
  all_goals simp
  all_goals omega

/-- A fueling voided after its payment owes nothing, asks for the money back, and is settled when every payment
returned. -/
@[rule "B-BR-EMP-668"]
theorem a_voided_cost_asks_for_the_money_back (paid : Int) (_ : 0 < paid) :
    state 0 paid = .over ∧ state 0 (paid - paid) = .settled := by
  constructor
  · unfold state; split <;> first | rfl | omega
  · simp [state]

/-! ### Cases for the code -/

def heldCases : Array Json :=
  let one (i : Item) (c : Command) :=
    vector (Json.mkObj [("revision", i.revision), ("resolved", i.resolved), ("own", i.own), ("blocked", i.blocked),
      ("late", i.late), ("choice", c.choice.code), ("reason", c.reason.text), ("seen", c.seen), ("same", c.same)])
      (decide_ i c).code
  let commands := Choice.all.flatMap fun k => Reason.all.map fun r => { choice := k, reason := r : Command }
  let items : List Item := [{}, { late := true }, { own := true }, { blocked := "IDENTITY_TAKEN" },
    { own := true, blocked := "READING_DOES_NOT_FIT" }, { revision := 2, resolved := true },
    { blocked := "HELD_CHANGE" },
    { blocked := "ASSET_IN_DRAFT", late := true }]
  -- Either sign of a decision, alone, is enough to refuse a second one.
  let stale := [0, 1, 2, 3].flatMap fun s => [true, false].flatMap fun x => [Item.mk 1 false false "" false,
    Item.mk 2 true true "" false, Item.mk 1 true false "" false, Item.mk 2 false false "" false].map fun i =>
      one i { seen := s, same := x }
  ((items.flatMap fun i => commands.map (one i)) ++ stale).toArray

def ledgers : List Ledger :=
  [{}, { entries := [⟨1, .payment, 2000, 0⟩] }, { entries := [⟨1, .payment, 2000, 0⟩, ⟨2, .payment, 1250, 0⟩] },
   { entries := [⟨1, .payment, 2000, 0⟩, ⟨2, .reversal, 2000, 1⟩] }, { due := 0, entries := [⟨1, .payment, 2000, 0⟩] },
   { due := 0, entries := [⟨1, .payment, 2000, 0⟩, ⟨2, .reversal, 2000, 1⟩] }]

def admitCases : Array Json :=
  let one (l : Ledger) (r : Request) :=
    vector (Json.mkObj [("due", l.due), ("paid", balance l.entries), ("first", l.first), ("today", l.today),
        ("entries", Json.arr (l.entries.map fun e => Json.mkObj [("id", e.id), ("kind",
          match e.kind with | .payment => "PAYMENT" | .reversal => "REVERSAL"), ("amount", e.amount),
              ("of", e.of)]).toArray),
        ("seen", r.seen), ("own", r.own), ("amount", toJson r.amount), ("day", toJson r.day), ("method", r.method),
        ("note", r.note.text), ("reverses", toJson r.reverses)])
      (match admit l r with
        | .ok (k, a) => Json.mkObj [("answer", match k with | .payment => "PAYMENT" | .reversal => "REVERSAL"),
            ("amount", a)]
        | .error e => Json.mkObj [("answer", e.code), ("amount", (0 : Nat))])
  let back (id : Nat) (l : Ledger) : Request :=
    { seen := l.revision, amount := none, day := none, method := "", note := .said, reverses := some id }
  let amounts := ledgers.flatMap fun l => [0, 1, 1249, 1250, 1251, 2000, 3250, 3251].map fun a =>
    one l { seen := l.revision, amount := some a }
  let reversals := ledgers.flatMap fun l => [1, 2, 3].map fun id => one l (back id l)
  let l : Ledger := { entries := [⟨1, .payment, 2000, 0⟩] }
  let ok : Request := { seen := 2 }
  let days := [none, some 0, some 1, some 2, some 20, some 21].map fun d => one l { ok with day := d }
  let texts := Reason.all.flatMap fun n => [one l { ok with note := n }, one l { back 1 l with note := n }]
  let means := (methods ++ ["", "CHEQUE", "pix"]).map fun m => one l { ok with method := m }
  let others := [one l { ok with amount := none }, one l { ok with own := true },
      one l { ok with own := true, seen := 9 },
    one l { ok with seen := 1 }, one l { ok with seen := 3 }, one l { back 1 l with own := true },
    one l { back 1 l with seen := 1 }, one l { back 1 l with amount := some 1 }, one l { back 1 l with day := some 20 },
    one l { back 1 l with method := "PIX" }]
  (amounts ++ reversals ++ days ++ texts ++ means ++ others).toArray

def stateCases : Array Json :=
  ([0, 1, 3250].flatMap fun due => [0, 1, 2, 3249, 3250, 3251].map fun p =>
    vector (Json.mkObj [("due", (due : Nat)), ("paid", (p : Nat))]) (state due p).code).toArray

def vectors : List Vectors :=
  [ ⟨"emp6/held-cost", ["B-BR-EMP-637"], heldCases⟩,
    ⟨"emp6/reimbursement-entry", ["B-BR-EMP-667", "B-BR-EMP-668"], admitCases⟩,
    ⟨"emp6/reimbursement-state", ["B-BR-EMP-667", "B-BR-EMP-668"], stateCases⟩ ]

end Abastevo.Emp6Money

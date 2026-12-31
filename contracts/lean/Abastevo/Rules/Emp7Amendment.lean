import Abastevo.Kernel.Contract

/-! The correction of an approved fueling, proposed by one person and decided by another
(`docs/enterprise/contract.md`, B-BR-EMP-760 to 764). People and proposals are numbers. A reason is its number of
letters: 1 to 280 are a reason. -/

namespace Abastevo.Emp7Amendment

open Lean

inductive Stand | inReview | approved | voided
  deriving DecidableEq, Repr
def Stand.code : Stand → String | inReview => "IN_REVIEW" | approved => "APPROVED" | voided => "VOIDED"

inductive Fill | full | partial_ | unknown
  deriving DecidableEq, Repr
def Fill.code : Fill → String | full => "FULL" | partial_ => "PARTIAL" | unknown => "UNKNOWN"

/-- What a correction may change, and nothing else. -/
structure Values where
  quantity : Nat
  paid : Nat
  fill : Fill
  deriving DecidableEq

inductive Fate | pending | approved | refused | withdrawn
  deriving DecidableEq, Repr
def Fate.code : Fate → String
  | pending => "PENDING" | approved => "APPROVED" | refused => "REFUSED" | withdrawn => "WITHDRAWN"

structure Proposal where
  id : Nat
  fate : Fate := .pending
  values : Values
  /-- Who proposed, and who passed the right for it (0 is nobody). -/
  proposer : Nat
  giver : Nat := 0
  warnings : List String := []
  deriving DecidableEq

/-- A fueling as a reviewer reads it. -/
structure View where
  sequence : Nat := 6
  revision : Nat := 2
  state : Stand := .approved
  values : Values
  /-- A line of a card statement names the fueling. -/
  held : Bool := false
  author : Nat := 1
  responsible : Nat := 2
  /-- The last one first. -/
  proposals : List Proposal := []

def View.open? (v : View) : Option Proposal := v.proposals.find? fun p => p.fate == .pending

inductive Refusal | invalid | forbidden | self | conflict | reason | month | notes
  deriving DecidableEq, Repr
def Refusal.code : Refusal → String
  | invalid => "INVALID" | forbidden => "FORBIDDEN" | self => "SELF_APPROVAL" | conflict => "CONFLICT"
  | reason => "REASON_REQUIRED" | month => "PERIOD_LOCKED" | notes => "WARNING_NOTES_REQUIRED"

def says (letters : Nat) : Bool := decide (1 ≤ letters) && decide (letters ≤ 280)

/-! ### The three commands: `CheckProposal`, `CheckAmendmentDecision` and `CheckWithdrawal` -/

/-- `none` accepts. -/
def checkProposal (v : View) (locked : Bool) (sequence : Nat) (new : Values) (reason : Nat) : Option Refusal :=
  if sequence < 1 then some .invalid
  else if sequence ≠ v.sequence ∨ v.state ≠ .approved ∨ v.open? ≠ none then some .conflict
  else if new = v.values then some .invalid
  else if v.held = true ∧ new.paid ≠ v.values.paid then some .conflict
  else if !says reason then some .reason
  else if locked then some .month
  else none

/-- The open proposal that a command names. -/
def onScreen (v : View) (locked : Bool) (id sequence : Nat) : Except Refusal Proposal :=
  if sequence < 1 then .error .invalid
  else match v.open? with
    | none => .error .conflict
    | some p =>
      if p.id ≠ id ∨ sequence ≠ v.sequence then .error .conflict
      else if locked then .error .month else .ok p

structure Decision where
  id : Nat
  sequence : Nat
  /-- Otherwise it refuses. -/
  approves : Bool
  reason : Nat := 0
  /-- One note, by its letters, for each warning code. -/
  notes : List (String × Nat) := []
  actor : Nat
  permitted : Bool := true
  deriving DecidableEq

def answered (warnings : List String) (notes : List (String × Nat)) : Bool :=
  notes.length == warnings.length && warnings.all fun code => says ((notes.lookup code).getD 0)

/-- Everybody with a part in the proposal: who proposed and who passed the right. -/
def Proposal.people (p : Proposal) : List Nat := if p.giver = 0 then [p.proposer] else [p.proposer, p.giver]

/-- The people of the proposal that the decision names. -/
def View.peopleOf (v : View) (id : Nat) : List Nat := (v.proposals.filter (·.id == id)).flatMap Proposal.people

def checkDecision (v : View) (locked : Bool) (d : Decision) : Except Refusal Proposal :=
  if d.approves = false ∧ d.notes ≠ [] then .error .invalid
  else if d.permitted = false then .error .forbidden
  else if d.actor = v.author ∨ d.actor = v.responsible then .error .self
  else if (v.peopleOf d.id).contains d.actor then .error .self
  else if (d.approves = false ∨ d.reason ≠ 0) ∧ says d.reason = false then .error .reason
  else match onScreen v locked d.id d.sequence with
    | .error e => .error e
    | .ok p =>
      if d.approves = false then .ok p
      else if v.held = true ∧ p.values.paid ≠ v.values.paid then .error .conflict
      else if !answered p.warnings d.notes then .error .notes
      else .ok p

def checkWithdrawal (v : View) (locked : Bool) (id sequence actor : Nat) : Option Refusal :=
  match onScreen v locked id sequence with
  | .error e => some e
  | .ok p => if p.proposer = actor then none else some .forbidden

/-- `CheckVoid`: `independent` says that the person has the right and neither wrote nor drove the fueling. -/
def checkVoid (v : View) (locked independent : Bool) (sequence reason : Nat) : Option Refusal :=
  if sequence < 1 then some .invalid
  else if independent = false then some .self
  else if sequence ≠ v.sequence ∨ v.state ≠ .approved ∨ v.open? ≠ none then some .conflict
  else if !says reason then some .reason
  else if locked then some .month
  else none

/-! ### The life of an approved fueling -/

inductive Command
  | propose (id sequence : Nat) (new : Values) (reason proposer giver : Nat) (warnings : List String)
  | decide_ (d : Decision)
  | withdraw (id sequence actor : Nat)
  | void (independent : Bool) (sequence reason : Nat)

/-- Ends one proposal; nothing else of the list changes. -/
def close (proposals : List Proposal) (id : Nat) (fate : Fate) : List Proposal :=
  proposals.map fun p => if p.id = id ∧ p.fate = .pending then { p with fate } else p

/-- One command, while the month is `locked` or not. A refused command changes nothing. -/
def act (v : View) (locked : Bool) : Command → View
  | .propose id sequence new reason proposer giver warnings =>
    if (checkProposal v locked sequence new reason).isSome then v
    else { v with proposals := { id, values := new, proposer, giver, warnings } :: v.proposals }
  | .decide_ d => match checkDecision v locked d with
    | .error _ => v
    | .ok p =>
      if d.approves then { v with sequence := v.sequence + 1, revision := v.revision + 1, values := p.values,
                                  proposals := close v.proposals p.id .approved }
      else { v with proposals := close v.proposals p.id .refused }
  | .withdraw id sequence actor =>
    if (checkWithdrawal v locked id sequence actor).isSome then v
    else { v with proposals := close v.proposals id .withdrawn }
  | .void independent sequence reason =>
    if (checkVoid v locked independent sequence reason).isSome then v
    else { v with sequence := v.sequence + 1, state := .voided }

/-- What the figures of the company read. -/
def View.effect (v : View) : Stand × Nat × Values := (v.state, v.revision, v.values)

/-! ### Theorems -/

theorem on_screen {v : View} {locked : Bool} {id sequence : Nat} {p : Proposal}
    (h : onScreen v locked id sequence = .ok p) :
    v.open? = some p ∧ p.id = id ∧ sequence = v.sequence ∧ locked = false := by
  unfold onScreen at h
  repeat' split at h
  all_goals simp_all

theorem open_is_there {v : View} {p : Proposal} (h : v.open? = some p) : p ∈ v.proposals ∧ p.fate = .pending :=
  ⟨List.mem_of_find?_eq_some h, by simpa using List.find?_some h⟩

/-- A proposal is over the approved version on screen, with a reason of 1 to 280 letters, in an open month, while no
other one waits, and at least one of quantity, amount paid and fill level changes. -/
@[rule "B-BR-EMP-760"]
theorem a_proposal_changes_a_value_of_the_approved_version (v : View) (locked : Bool) (sequence : Nat) (new : Values)
    (reason : Nat) (h : checkProposal v locked sequence new reason = none) :
    v.state = .approved ∧ sequence = v.sequence ∧ v.open? = none ∧ 1 ≤ reason ∧ reason ≤ 280 ∧ locked = false
      ∧ (new.quantity ≠ v.values.quantity ∨ new.paid ≠ v.values.paid ∨ new.fill ≠ v.values.fill) := by
  unfold checkProposal at h
  repeat' split at h
  all_goals simp at h
  rename_i _ here new_ _ says_ open_
  simp only [not_or, Decidable.not_not] at here
  simp only [says, Bool.not_eq_true', Bool.not_eq_false, Bool.and_eq_true, decide_eq_true_eq] at says_
  refine ⟨here.2.1, here.1, here.2.2, says_.1, says_.2, by simpa using open_, ?_⟩
  by_cases q : new.quantity = v.values.quantity <;> by_cases a : new.paid = v.values.paid <;>
    by_cases f : new.fill = v.values.fill <;> simp_all
  apply new_
  cases new; cases e : v.values
  simp_all

def waiting (proposals : List Proposal) : Nat := (proposals.filter fun p => p.fate == .pending).length

theorem none_waits {v : View} (h : v.open? = none) : waiting v.proposals = 0 := by
  simp only [View.open?, List.find?_eq_none] at h
  simp only [waiting, List.length_eq_zero_iff, List.filter_eq_nil_iff]
  exact h

theorem close_waits_less (proposals : List Proposal) (id : Nat) (fate : Fate) (over : fate ≠ .pending) :
    waiting (close proposals id fate) ≤ waiting proposals := by
  induction proposals with
  | nil => simp [close, waiting]
  | cons p rest ih =>
    simp only [close, waiting, List.map_cons, List.filter_cons] at ih ⊢
    split
    · rename_i e
      simp only [e.2, beq_self_eq_true, ite_true, List.length_cons]
      have : (fate == Fate.pending) = false := by simpa using over
      simp only [this, Bool.false_eq_true, ite_false]
      omega
    · split
      · simp only [List.length_cons]; omega
      · exact ih

/-- However many people propose and decide, at most one proposal waits at a time. -/
@[rule "B-BR-EMP-760"]
theorem at_most_one_proposal_waits (events : List (Bool × Command)) (v : View) (h : waiting v.proposals ≤ 1) :
    waiting (events.foldl (fun v e => act v e.1 e.2) v).proposals ≤ 1 := by
  induction events generalizing v with
  | nil => exact h
  | cons e rest ih =>
    refine ih _ ?_
    obtain ⟨locked, c⟩ := e
    cases c with
    | propose id sequence new reason proposer giver warnings =>
      simp only [act]
      split
      · exact h
      · rename_i ok
        have ok : checkProposal v locked sequence new reason = none := by simpa using ok
        have none_ := none_waits (a_proposal_changes_a_value_of_the_approved_version _ _ _ _ _ ok).2.2.1
        simp only [waiting] at none_
        simp [waiting, none_]
    | decide_ d =>
      simp only [act]
      split
      · exact h
      · split <;> exact Nat.le_trans (close_waits_less _ _ _ (by simp)) h
    | withdraw id sequence actor =>
      simp only [act]
      split
      · exact h
      · exact Nat.le_trans (close_waits_less _ _ _ (by simp)) h
    | void independent sequence reason => simp only [act]; split <;> exact h

/-- While a proposal is open the fueling cannot be voided. -/
@[rule "B-BR-EMP-760"]
theorem an_open_proposal_keeps_the_fueling_from_being_voided (v : View) (locked independent : Bool)
    (sequence reason : Nat) (p : Proposal) (open_ : v.open? = some p) :
    checkVoid v locked independent sequence reason ≠ none := by
  unfold checkVoid
  repeat' split
  all_goals simp_all

/-- What the company counts changes only when a proposal is approved: it then takes the proposed values, with the next
sequence and the next revision, once. A proposal, a refusal and a withdrawal change nothing of it. -/
@[rule "B-BR-EMP-761"]
theorem only_an_approval_changes_what_counts (v : View) (locked : Bool) (c : Command)
    (notVoid : ∀ i s r, c ≠ .void i s r) :
    ((act v locked c).effect = v.effect ∧ (act v locked c).sequence = v.sequence)
      ∨ ∃ d p, c = .decide_ d ∧ d.approves = true ∧ checkDecision v locked d = .ok p
          ∧ (act v locked c).effect = (v.state, v.revision + 1, p.values)
          ∧ (act v locked c).sequence = v.sequence + 1 := by
  cases c with
  | propose => left; simp only [act]; split <;> simp [View.effect]
  | withdraw => left; simp only [act]; split <;> simp [View.effect]
  | void i s r => exact absurd rfl (notVoid i s r)
  | decide_ d =>
    cases r : checkDecision v locked d with
    | error e => left; simp [act, r]
    | ok p =>
      cases a : d.approves with
      | false => left; simp [act, r, a, View.effect]
      | true => right; exact ⟨d, p, rfl, a, r, by simp [act, r, a, View.effect], by simp [act, r, a]⟩

/-- No proposal is ever removed or rewritten: each one keeps its values and its people, and one that ended stays as it
ended. -/
@[rule "B-BR-EMP-761"]
theorem every_proposal_stays_readable (events : List (Bool × Command)) (v : View) (p : Proposal)
    (h : p ∈ v.proposals) : ∃ p' ∈ (events.foldl (fun v e => act v e.1 e.2) v).proposals,
      p'.id = p.id ∧ p'.values = p.values ∧ p'.people = p.people ∧ (p.fate ≠ .pending → p' = p) := by
  have closed : ∀ (proposals : List Proposal) (id : Nat) (fate : Fate), ∀ p ∈ proposals, ∃ p' ∈ close proposals id fate,
      p'.id = p.id ∧ p'.values = p.values ∧ p'.people = p.people ∧ (p.fate ≠ .pending → p' = p) := by
    intro proposals id fate p mem
    refine ⟨_, List.mem_map.mpr ⟨p, mem, rfl⟩, ?_⟩
    split
    · rename_i e; exact ⟨rfl, rfl, rfl, fun over => absurd e.2 over⟩
    · exact ⟨rfl, rfl, rfl, fun _ => rfl⟩
  induction events generalizing v p with
  | nil => exact ⟨p, h, rfl, rfl, rfl, fun _ => rfl⟩
  | cons e rest ih =>
    have one : ∃ p' ∈ (act v e.1 e.2).proposals,
        p'.id = p.id ∧ p'.values = p.values ∧ p'.people = p.people ∧ (p.fate ≠ .pending → p' = p) := by
      obtain ⟨locked, c⟩ := e
      cases c with
      | propose => simp only [act]; split
                   · exact ⟨p, h, rfl, rfl, rfl, fun _ => rfl⟩
                   · exact ⟨p, List.mem_cons_of_mem _ h, rfl, rfl, rfl, fun _ => rfl⟩
      | decide_ d =>
        simp only [act]
        split
        · exact ⟨p, h, rfl, rfl, rfl, fun _ => rfl⟩
        · split <;> exact closed _ _ _ p h
      | withdraw => simp only [act]; split
                    · exact ⟨p, h, rfl, rfl, rfl, fun _ => rfl⟩
                    · exact closed _ _ _ p h
      | void => simp only [act]; split <;> exact ⟨p, h, rfl, rfl, rfl, fun _ => rfl⟩
    obtain ⟨p1, mem1, id1, values1, people1, same1⟩ := one
    obtain ⟨p2, mem2, id2, values2, people2, same2⟩ := ih _ p1 mem1
    refine ⟨p2, mem2, id2.trans id1, values2.trans values1, people2.trans people1, fun over => ?_⟩
    have e := same1 over
    exact (same2 (by rw [e]; exact over)).trans e

theorem decided {v : View} {locked : Bool} {d : Decision} {p : Proposal} (h : checkDecision v locked d = .ok p) :
    d.permitted = true ∧ d.actor ≠ v.author ∧ d.actor ≠ v.responsible ∧ d.actor ∉ v.peopleOf d.id
      ∧ (d.approves = false → says d.reason = true) ∧ onScreen v locked d.id d.sequence = .ok p
      ∧ (d.approves = true → (v.held = true → p.values.paid = v.values.paid) ∧ answered p.warnings d.notes = true) := by
  unfold checkDecision at h
  repeat' split at h
  all_goals simp_all

/-- Who approves or refuses has the right to review and is neither the author, nor the responsible employee, nor who
proposed, nor who passed the right to propose. -/
@[rule "B-BR-EMP-762"]
theorem nobody_with_a_part_in_it_decides_a_proposal (v : View) (locked : Bool) (d : Decision) (p : Proposal)
    (h : checkDecision v locked d = .ok p) :
    d.permitted = true ∧ d.actor ≠ v.author ∧ d.actor ≠ v.responsible ∧ d.actor ≠ p.proposer
      ∧ (p.giver ≠ 0 → d.actor ≠ p.giver) := by
  obtain ⟨may, author, responsible, people, _, screen, _⟩ := decided h
  obtain ⟨open_, id, _⟩ := on_screen screen
  have mem := (open_is_there open_).1
  have inside : ∀ n ∈ p.people, n ∈ v.peopleOf d.id := fun n hn =>
    List.mem_flatMap.mpr ⟨p, List.mem_filter.mpr ⟨mem, by simp [id]⟩, hn⟩
  refine ⟨may, author, responsible, fun e => people (e ▸ inside _ ?_), fun g e => people (e ▸ inside _ ?_)⟩
  · unfold Proposal.people; split <;> simp
  · simp [Proposal.people, g]

/-- A refusal says why. -/
@[rule "B-BR-EMP-762"]
theorem a_refusal_says_why (v : View) (locked : Bool) (d : Decision) (p : Proposal)
    (h : checkDecision v locked d = .ok p) (refuses : d.approves = false) : 1 ≤ d.reason ∧ d.reason ≤ 280 := by
  have := (decided h).2.2.2.2.1 refuses
  simpa [says] using this

/-- Only who proposed withdraws the proposal. -/
@[rule "B-BR-EMP-762"]
theorem only_who_proposed_withdraws (v : View) (locked : Bool) (id sequence actor : Nat)
    (h : checkWithdrawal v locked id sequence actor = none) :
    ∃ p, v.open? = some p ∧ p.id = id ∧ p.proposer = actor := by
  unfold checkWithdrawal at h
  split at h
  · simp at h
  · rename_i p screen
    obtain ⟨open_, id_, _⟩ := on_screen screen
    exact ⟨p, open_, id_, by simpa using h⟩

/-- Of two commands over the same proposal one wins: once it ended, whoever names it again changes nothing. -/
@[rule "B-BR-EMP-762"]
theorem the_second_of_two_commands_is_a_conflict (v : View) (locked later : Bool) (first second : Decision)
    (p : Proposal) (one : waiting v.proposals ≤ 1) (h : checkDecision v locked first = .ok p) :
    ∀ q, checkDecision (act v locked (.decide_ first)) later second ≠ .ok q := by
  obtain ⟨open_, id, _⟩ := on_screen (decided h).2.2.2.2.2.1
  have none_ : ∀ fate, fate ≠ .pending → waiting (close v.proposals p.id fate) = 0 := by
    intro fate over
    have there := open_is_there open_
    clear h open_ id
    revert there one
    generalize v.proposals = proposals
    induction proposals with
    | nil => simp
    | cons a rest ih =>
      intro one there
      have fate_ : (fate == Fate.pending) = false := by simpa using over
      simp only [waiting, close, List.map_cons, List.filter_cons] at ih one ⊢
      by_cases pending : a.fate = .pending
      · simp only [pending, beq_self_eq_true, ite_true, List.length_cons] at one
        have zero : waiting rest = 0 := by simp only [waiting]; omega
        have rest_ := close_waits_less rest p.id fate over
        simp only [waiting, close] at rest_ zero
        rcases List.mem_cons.mp there.1 with here | far
        · simp only [here, true_and, pending, ite_true, fate_, Bool.false_eq_true, ite_false]
          simp only [← here]; omega
        · have : p ∈ rest.filter fun p => p.fate == .pending := List.mem_filter.mpr ⟨far, by simp [there.2]⟩
          rw [List.length_eq_zero_iff.mp zero] at this; simp at this
      · have not_ : (a.fate == Fate.pending) = false := by simpa using pending
        simp only [pending, and_false, ite_false, not_, Bool.false_eq_true] at one ⊢
        rcases List.mem_cons.mp there.1 with here | far
        · exact absurd (here ▸ there.2) pending
        · exact ih one ⟨far, there.2⟩
  intro q again
  obtain ⟨open', _⟩ := on_screen (decided again).2.2.2.2.2.1
  have there := open_is_there open'
  have : waiting (act v locked (.decide_ first)).proposals = 0 := by
    simp only [act, h]
    split <;> exact none_ _ (by simp)
  have member : q ∈ (act v locked (.decide_ first)).proposals.filter fun p => p.fate == .pending :=
    List.mem_filter.mpr ⟨there.1, by simp [there.2]⟩
  rw [List.length_eq_zero_iff.mp this] at member
  simp at member

/-- A locked month refuses every command of a proposal. -/
@[rule "B-BR-EMP-764"]
theorem a_locked_month_changes_nothing (v : View) (c : Command) : act v true c = v := by
  have screen : ∀ id sequence p, onScreen v true id sequence ≠ .ok p := fun id sequence p h => by
    simpa using (on_screen h).2.2.2
  cases c with
  | propose id sequence new reason proposer giver warnings =>
    simp only [act]
    split
    · rfl
    · rename_i ok
      have ok : checkProposal v true sequence new reason = none := by simpa using ok
      simpa using (a_proposal_changes_a_value_of_the_approved_version _ _ _ _ _ ok).2.2.2.2.2.1
  | decide_ d =>
    cases r : checkDecision v true d with
    | error e => simp [act, r]
    | ok p => exact absurd (decided r).2.2.2.2.2.1 (screen _ _ _)
  | withdraw id sequence actor =>
    simp only [act]
    split
    · rfl
    · rename_i ok
      cases r : onScreen v true id sequence with
      | error e => simp [checkWithdrawal, r] at ok
      | ok p => exact absurd r (screen _ _ _)
  | void independent sequence reason =>
    simp only [act]
    split
    · rfl
    · rename_i ok
      unfold checkVoid at ok
      repeat' split at ok
      all_goals simp_all

/-- While a card statement names the fueling, no proposal and no approval changes the amount paid. -/
@[rule "B-BR-EMP-764"]
theorem an_amount_on_a_card_statement_never_changes (v : View) (locked : Bool) (c : Command) (h : v.held = true) :
    (act v locked c).values.paid = v.values.paid := by
  cases c with
  | propose => simp only [act]; split <;> rfl
  | withdraw => simp only [act]; split <;> rfl
  | void => simp only [act]; split <;> rfl
  | decide_ d =>
    cases r : checkDecision v locked d with
    | error e => simp [act, r]
    | ok p =>
      cases a : d.approves with
      | false => simp [act, r, a]
      | true => simpa [act, r, a] using ((decided r).2.2.2.2.2.2 a).1 h

/-! ### Cases -/

def was : Values := ⟨148000, 90000, .full⟩
def will : Values := ⟨108000, 90000, .full⟩
def open_ : Proposal := { id := 11, values := will, proposer := 3, giver := 4, warnings := ["OVER_CAPACITY"] }
def ended (id : Nat) (fate : Fate) : Proposal := { id, fate, values := will, proposer := 5 }

def Values.json (v : Values) : Json :=
  Json.mkObj [("quantity", v.quantity), ("paid", v.paid), ("fill", v.fill.code)]

def Proposal.json (p : Proposal) : Json := Json.mkObj [("id", p.id), ("fate", p.fate.code), ("values", p.values.json),
  ("proposer", p.proposer), ("giver", p.giver), ("warnings", toJson p.warnings)]

def View.json (v : View) : Json := Json.mkObj [("sequence", v.sequence), ("revision", v.revision),
  ("state", v.state.code), ("values", v.values.json), ("held", v.held), ("author", v.author),
  ("responsible", v.responsible), ("proposals", Json.arr (v.proposals.map (·.json)).toArray)]

def told (r : Option Refusal) : Json := match r with | none => "" | some r => r.code

def plain : View := { values := was }
def views : List View := [
  plain, { plain with state := .inReview }, { plain with state := .voided }, { plain with held := true },
  { plain with proposals := [open_] }, { plain with proposals := [ended 12 .refused] },
  { plain with proposals := [ended 12 .withdrawn, ended 13 .approved] },
  { plain with held := true, proposals := [open_, ended 12 .refused] },
  { plain with held := true, proposals := [{ open_ with values := ⟨148000, 90001, .full⟩ }] }]

def proposalCases : Array Json := Id.run do
  let mut out := #[]
  for v in views do
    for (new, sequence, reason, locked) in [(will, 6, 20, false), (will, 6, 20, true), (was, 6, 20, false)] do
      out := out.push (of v locked sequence new reason)
  for v in [plain, { plain with held := true }] do
    for new in [⟨148001, 90000, .full⟩, ⟨148000, 89999, .full⟩, ⟨148000, 90000, .partial_⟩,
        ⟨148000, 90000, .unknown⟩, (⟨1, 2, .partial_⟩ : Values)] do
      out := out.push (of v false 6 new 20)
  for reason in [0, 1, 280, 281] do
    for locked in [false, true] do
      out := out.push (of plain locked 6 will reason)
  for sequence in [0, 5, 7] do
    out := out.push (of plain false sequence will 20)
  return out
where
  of (v : View) (locked : Bool) (sequence : Nat) (new : Values) (reason : Nat) : Json :=
    vector (Json.mkObj [("view", v.json), ("locked", locked), ("sequence", sequence), ("new", new.json),
      ("reason", reason)]) (told (checkProposal v locked sequence new reason))

def Decision.json (d : Decision) : Json := Json.mkObj [("id", d.id), ("sequence", d.sequence),
  ("approves", d.approves), ("reason", d.reason), ("actor", d.actor), ("permitted", d.permitted),
  ("notes", Json.mkObj (d.notes.map fun n => (n.1, toJson n.2)))]

def yes : Decision := { id := 11, sequence := 6, approves := true, notes := [("OVER_CAPACITY", 5)], actor := 9 }
def no : Decision := { id := 11, sequence := 6, approves := false, reason := 20, actor := 9 }

/-- What the fueling becomes, by the words of the entry that the server adds. -/
def decisionCase (v : View) (locked : Bool) (d : Decision) : Json :=
  let after := act v locked (.decide_ d)
  let refused := match checkDecision v locked d with | .error e => some e | .ok _ => none
  vector (Json.mkObj [("view", v.json), ("locked", locked), ("decision", d.json)])
    (Json.mkObj [("answer", told refused), ("values", (if refused.isSome then v.values else
      if d.approves then after.values else v.values).json)])

def decisionCases : Array Json := Id.run do
  let mut out := #[]
  let waits := { plain with proposals := [open_, ended 12 .refused] }
  for v in views do
    for d in [yes, no, { yes with id := 12 }] do
      for locked in [false, true] do
        out := out.push (decisionCase v locked d)
  for d in [yes, no] do
    for actor in [1, 2, 3, 4, 5, 9] do
      for permitted in [true, false] do
        out := out.push (decisionCase waits false { d with actor, permitted })
    for reason in [0, 1, 280, 281] do
      out := out.push (decisionCase waits false { d with reason })
    for sequence in [0, 5, 7] do
      out := out.push (decisionCase waits false { d with sequence })
    for notes in [[], [("OVER_CAPACITY", 0)], [("OVER_CAPACITY", 280)], [("OVER_CAPACITY", 281)], [("LATE_ENTRY", 5)],
        [("LATE_ENTRY", 5), ("OVER_CAPACITY", 5)]] do
      out := out.push (decisionCase waits false { d with notes })
  for warnings in [[], ["LATE_ENTRY", "SIMILAR_FUELING"]] do
    for notes in [[], [("LATE_ENTRY", 1)], [("LATE_ENTRY", 1), ("SIMILAR_FUELING", 1)]] do
      out := out.push (decisionCase { plain with proposals := [{ open_ with warnings }] } false { yes with notes })
  return out

def withdrawalCases : Array Json := Id.run do
  let mut out := #[]
  for v in views do
    for ((id, sequence, actor, locked) : Nat × Nat × Nat × Bool) in [(11, 6, 3, false), (11, 6, 4, false),
        (11, 6, 9, false), (12, 6, 5, false), (11, 5, 3, false), (11, 0, 3, false), (11, 6, 3, true),
        (11, 6, 9, true)] do
      out := out.push (vector (Json.mkObj [("view", v.json), ("locked", locked), ("id", id), ("sequence", sequence),
        ("actor", actor)]) (told (checkWithdrawal v locked id sequence actor)))
  return out

def voidCases : Array Json := (views.flatMap fun v => [false, true].flatMap fun (locked : Bool) =>
  [true, false].flatMap fun (independent : Bool) => ([(6, 20), (5, 20), (0, 20), (6, 0)] : List (Nat × Nat)).map fun
    (sequence, reason) => vector (Json.mkObj [("view", v.json), ("locked", locked), ("independent", independent),
      ("sequence", sequence), ("reason", reason)]) (told (checkVoid v locked independent sequence reason))).toArray

def vectors : List Vectors := [
  ⟨"emp7/amendment-propose", ["B-BR-EMP-760", "B-BR-EMP-764"], proposalCases⟩,
  ⟨"emp7/amendment-decide", ["B-BR-EMP-761", "B-BR-EMP-762", "B-BR-EMP-764"], decisionCases⟩,
  ⟨"emp7/amendment-withdraw", ["B-BR-EMP-762", "B-BR-EMP-764"], withdrawalCases⟩,
  ⟨"emp7/amendment-void", ["B-BR-EMP-760"], voidCases⟩]

end Abastevo.Emp7Amendment

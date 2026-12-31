import Abastevo.Kernel.Contract

/-! The subscription of a company: its states, the evidence that moves it, what it allows and when a plan changes
(`docs/enterprise/contract.md`, B-BR-EMP-602, 603, 608 and 609). -/

namespace Abastevo.Emp6Billing

open Lean

/-- `new` is a subscription that no fact has started. -/
inductive State | new | trialing | active | pastDue | suspended | cancelling | cancelled
  deriving DecidableEq, Repr

namespace State
def code : State → String
  | new => "" | trialing => "TRIALING" | active => "ACTIVE" | pastDue => "PAST_DUE" | suspended => "SUSPENDED"
  | cancelling => "CANCELLING" | cancelled => "CANCELLED"
end State

inductive Kind | startTrial | settle | reportPastDue | suspend | restore | scheduleEnd | confirmEnd | finishTerm
  deriving DecidableEq, Repr

namespace Kind
def all : List Kind :=
  [.startTrial, .settle, .reportPastDue, .suspend, .restore, .scheduleEnd, .confirmEnd, .finishTerm]
def code : Kind → String
  | startTrial => "START_TRIAL" | settle => "CONFIRM_SETTLEMENT" | reportPastDue => "REPORT_PAST_DUE"
  | suspend => "SUSPEND_ACCESS" | restore => "RESTORE_ACCESS" | scheduleEnd => "SCHEDULE_CANCELLATION"
  | confirmEnd => "CONFIRM_CANCELLATION" | finishTerm => "FINISH_TERM"
end Kind

/-- Who states a fact. -/
inductive Source | trialPolicy | billing | operator | clock
  deriving DecidableEq, Repr

namespace Source
def all : List Source := [.trialPolicy, .billing, .operator, .clock]
def code : Source → String
  | trialPolicy => "TRIAL_POLICY" | billing => "VERIFIED_BILLING" | operator => "REVIEWED_OPERATOR"
  | clock => "SERVER_CLOCK"
end Source

/-- Seconds. Zero is the absence of an instant. -/
structure Term where
  start : Nat
  stop : Nat
  deriving DecidableEq, Repr

/-- The end is outside. -/
def Term.contains (t : Term) (at_ : Nat) : Bool :=
  t.start ≠ 0 && decide (t.start < t.stop) && decide (t.start ≤ at_) && decide (at_ < t.stop)

/-- A plan is its product, its code and its revision; here the two codes are numbers. -/
structure Plan where
  product : Nat
  plan : Nat
  revision : Nat
  deriving DecidableEq, Repr

structure Sub where
  plan : Plan
  state : State := .new
  prior : State := .new
  term : Term := ⟨0, 0⟩
  revision : Nat := 0
  last : Nat := 0
  deriving DecidableEq, Repr

structure Fact where
  /-- It names this company and this subscription. -/
  own : Bool := true
  expected : Nat
  kind : Kind
  source : Source
  at_ : Nat
  reference : Bool := true
  term : Option Term := none
  plan : Option Plan := none
  deriving DecidableEq, Repr

inductive Refusal | unbound | stale | invalid
  deriving DecidableEq, Repr

def Refusal.code : Refusal → String | unbound => "UNBOUND" | stale => "STALE" | invalid => "INVALID"

/-- `LifecycleEvent.admittedSource`. -/
def admitted : Kind → Source → Bool
  | .startTrial, .trialPolicy | .settle, .billing | .reportPastDue, .billing | .confirmEnd, .billing => true
  | .suspend, .operator | .restore, .operator | .scheduleEnd, .operator | .scheduleEnd, .billing => true
  | .finishTerm, .clock => true
  | _, _ => false

/-- `SubscriptionSnapshot.canSettle`. -/
def canSettle (s : Sub) (paid : Term) : Bool :=
  match s.state with
  | .new => true
  | .trialing => decide (s.term.start ≤ paid.start)
  | .active => decide (s.term.stop ≤ paid.start)
  | .pastDue => paid == s.term || decide (s.term.stop ≤ paid.start)
  | _ => false

/-- `SubscriptionSnapshot.next`; the term of a trial and of a payment is already checked. -/
def next (s : Sub) (kind : Kind) (at_ : Nat) (term : Term) : Option Sub :=
  match kind with
  | .startTrial => if s.state = .new then some { s with state := .trialing, term } else none
  | .settle => if canSettle s term then some { s with state := .active, term } else none
  | .reportPastDue => if s.state = .active then some { s with state := .pastDue } else none
  | .suspend =>
    if s.state = .trialing ∨ s.state = .active ∨ s.state = .pastDue then
      some { s with state := .suspended, prior := s.state } else none
  | .restore => if s.state = .suspended then some { s with state := s.prior, prior := .new } else none
  | .scheduleEnd =>
    if s.state ≠ .new ∧ s.state ≠ .cancelled ∧ s.state ≠ .cancelling ∧ at_ < s.term.stop then
      some { s with state := .cancelling, prior := s.state } else none
  | .confirmEnd =>
    if s.state ≠ .new ∧ s.state ≠ .cancelled then some { s with state := .cancelled, prior := .new } else none
  | .finishTerm =>
    if (s.state = .trialing ∨ s.state = .cancelling) ∧ s.term.stop ≤ at_ then
      some { s with state := .cancelled, prior := .new } else none

/-- The largest revision that the server stores. -/
def lastRevision : Nat := 9223372036854775807

/-- Only a trial and a payment bring a term, and it holds the instant of the fact. -/
def termFits (f : Fact) : Bool :=
  match f.kind, f.term with
  | .startTrial, some t | .settle, some t => t.contains f.at_
  | .startTrial, none | .settle, none => false
  | _, t => t.isNone

/-- Another plan of the same product comes only with a payment, from the end of the current term. -/
def planFits (s : Sub) (f : Fact) : Bool :=
  match f.plan with
  | none => true
  | some p => decide (f.kind = .settle) && decide (s.revision ≠ 0) && decide (1 ≤ p.revision) &&
      decide (p.product = s.plan.product) && decide (p ≠ s.plan) && decide (f.term.map Term.start = some s.term.stop)

/-- `Subscription.Apply`. -/
def apply (s : Sub) (f : Fact) : Except Refusal Sub :=
  if (f.own && admitted f.kind f.source && f.reference && decide (f.at_ ≠ 0) && decide (s.last ≤ f.at_)) = false then
    .error .unbound
  else if f.expected ≠ s.revision ∨ s.revision = lastRevision then .error .stale
  else if termFits f = false then .error .invalid
  else if planFits s f = false then .error .invalid
  else match next s f.kind f.at_ (f.term.getD s.term) with
    | none => .error .invalid
    | some n => .ok { n with plan := f.plan.getD s.plan, revision := s.revision + 1, last := f.at_ }

/-- What was checked when a fact was accepted. -/
theorem accepted {s t : Sub} {f : Fact} (h : apply s f = .ok t) :
    f.own = true ∧ admitted f.kind f.source = true ∧ s.last ≤ f.at_ ∧ f.expected = s.revision ∧
    termFits f = true ∧ planFits s f = true ∧ ∃ n, next s f.kind f.at_ (f.term.getD s.term) = some n ∧
      t = { n with plan := f.plan.getD s.plan, revision := s.revision + 1, last := f.at_ } := by
  simp only [apply] at h
  split at h
  · cases h
  · rename_i bound
    split at h
    · cases h
    · rename_i fresh
      split at h
      · cases h
      · rename_i term
        split at h
        · cases h
        · rename_i plan
          split at h
          · cases h
          · rename_i n step
            simp only [Bool.and_eq_false_iff, decide_eq_false_iff_not, not_or, Bool.not_eq_false,
              Decidable.not_not] at bound
            simp only [Bool.not_eq_false] at term plan
            exact ⟨bound.1.1.1.1, bound.1.1.1.2, bound.2, by omega, term, plan, n, step, by cases h; rfl⟩

/-- A record as the server accepts it from the ledger: `RestoreSubscription`. -/
def valid (s : Sub) : Bool :=
  decide (1 ≤ s.revision) && decide (s.last ≠ 0) && decide (s.term.start ≠ 0) && decide (s.term.start < s.term.stop) &&
  decide (s.term.start ≤ s.last) &&
  match s.state, s.prior with
  | .trialing, .new | .active, .new | .pastDue, .new | .cancelled, .new => true
  | .suspended, .trialing | .suspended, .active | .suspended, .pastDue => true
  | .cancelling, .trialing | .cancelling, .active | .cancelling, .pastDue | .cancelling, .suspended => true
  | _, _ => false

/-- A subscription that no fact has started. -/
def fresh (plan : Plan) : Sub := { plan }

/-- Every accepted fact leaves a record that the server can read again, so no fact locks a company out. -/
@[rule "B-BR-EMP-602"]
theorem an_accepted_fact_leaves_a_readable_record {s t : Sub} {f : Fact} (start : s = fresh s.plan ∨ valid s = true)
    (h : apply s f = .ok t) : valid t = true := by
  obtain ⟨_, _, later, _, term, _, n, step, rfl⟩ := accepted h
  obtain ⟨own, expected, kind, source, at_, reference, given, plan⟩ := f
  obtain ⟨plan, state, prior, ⟨a, b⟩, revision, last⟩ := s
  rcases start with new | known
  · simp only [fresh, Sub.mk.injEq] at new
    obtain ⟨-, rfl, rfl, ⟨rfl, rfl⟩, rfl, rfl⟩ := new
    cases kind <;> simp [next, canSettle] at step <;> subst step <;> cases given <;>
      simp_all [termFits, Term.contains, valid] <;> omega
  · cases kind <;> simp only [next, Option.ite_none_right_eq_some, Option.some.injEq] at step <;>
      obtain ⟨allowed, rfl⟩ := step <;> cases given <;> cases state <;> cases prior <;>
      simp_all [termFits, Term.contains, valid, canSettle] <;> omega

/-- Only verified billing starts a paid term or says that a payment is late, only the approved policy starts a trial,
and an operator brings back nothing but the state that the suspension kept. -/
@[rule "B-BR-EMP-602"]
theorem each_state_needs_its_own_evidence {s t : Sub} {f : Fact} (h : apply s f = .ok t) :
    (t.state = .active → f.source = .billing ∨ f.source = .operator ∧ s.state = .suspended ∧ s.prior = .active) ∧
    (t.state = .pastDue → f.source = .billing ∨ f.source = .operator ∧ s.state = .suspended ∧ s.prior = .pastDue) ∧
    (t.state = .trialing →
      f.source = .trialPolicy ∨ f.source = .operator ∧ s.state = .suspended ∧ s.prior = .trialing) ∧
    (t.state = .suspended → f.source = .operator) := by
  obtain ⟨_, source, _, _, _, _, n, step, rfl⟩ := accepted h
  obtain ⟨own, expected, kind, from_, at_, reference, given, plan⟩ := f
  cases kind <;> cases from_ <;> simp [admitted] at source <;>
    simp only [next, Option.ite_none_right_eq_some, Option.some.injEq] at step <;>
    obtain ⟨allowed, rfl⟩ := step <;> simp_all

/-- A suspension that is lifted gives back exactly the billing state, the term and the plan of before. -/
@[rule "B-BR-EMP-602"]
theorem a_lifted_suspension_changes_no_billing_state {s t u : Sub} {f g : Fact} (known : valid s = true)
    (stop : f.kind = .suspend) (h : apply s f = .ok t) (back : g.kind = .restore) (k : apply t g = .ok u) :
    u.state = s.state ∧ u.prior = s.prior ∧ u.term = s.term ∧ u.plan = s.plan := by
  obtain ⟨_, _, _, _, _, p, n, step, rfl⟩ := accepted h
  obtain ⟨_, _, _, _, _, q, m, again, rfl⟩ := accepted k
  have p' : f.plan = none := by cases e : f.plan <;> simp_all [planFits]
  have q' : g.plan = none := by cases e : g.plan <;> simp_all [planFits]
  simp only [stop, next, Option.ite_none_right_eq_some, Option.some.injEq] at step
  obtain ⟨allowed, rfl⟩ := step
  simp only [back, next, Option.ite_none_right_eq_some, Option.some.injEq] at again
  obtain ⟨-, rfl⟩ := again
  refine ⟨rfl, ?_, rfl, by simp [p', q']⟩
  rcases allowed with a | a | a <;> simp only [valid, a, Bool.and_eq_true] at known <;>
    cases e : s.prior <;> simp_all

/-- A subscription ends on a verified cancellation, or by the clock at the end of its term and never before it. -/
@[rule "B-BR-EMP-602"]
theorem it_ends_on_proof_or_at_the_end_of_the_term {s t : Sub} {f : Fact} (h : apply s f = .ok t)
    (ended : t.state = .cancelled) (live : s.state = .suspended → s.prior ≠ .cancelled) :
    f.kind = .confirmEnd ∧ f.source = .billing ∨ f.kind = .finishTerm ∧ f.source = .clock ∧ s.term.stop ≤ f.at_ := by
  obtain ⟨_, source, _, _, _, _, n, step, rfl⟩ := accepted h
  obtain ⟨own, expected, kind, from_, at_, reference, given, plan⟩ := f
  cases kind <;> simp only [next, Option.ite_none_right_eq_some, Option.some.injEq] at step <;>
    obtain ⟨allowed, rfl⟩ := step <;> cases from_ <;> simp_all [admitted]

/-- A refused fact leaves the record as it is. -/
def step (s : Sub) (f : Fact) : Sub := match apply s f with | .ok t => t | .error _ => s

def run (facts : List Fact) (s : Sub) : Sub := facts.foldl step s

/-- After the end nothing moves the subscription again. -/
@[rule "B-BR-EMP-602"]
theorem an_ended_subscription_never_moves (facts : List Fact) (s : Sub) (ended : s.state = .cancelled) :
    run facts s = s := by
  have still : ∀ f, step s f = s := fun f => by
    simp only [step]
    split
    · rename_i t h
      obtain ⟨_, _, _, _, _, _, n, move, _⟩ := accepted h
      exfalso
      cases k : f.kind <;> simp [k, next, ended, canSettle] at move
    · rfl
  induction facts with
  | nil => rfl
  | cons f rest ih => simp only [run, List.foldl_cons, still f]; exact ih

theorem run_keeps (facts : List Fact) (s : Sub) :
    s.revision ≤ (run facts s).revision ∧ s.last ≤ (run facts s).last := by
  induction facts generalizing s with
  | nil => exact ⟨Nat.le_refl _, Nat.le_refl _⟩
  | cons f rest ih =>
    have one : s.revision ≤ (step s f).revision ∧ s.last ≤ (step s f).last := by
      simp only [step]
      split
      · rename_i t h
        obtain ⟨_, _, later, _, _, _, n, _, rfl⟩ := accepted h
        exact ⟨Nat.le_succ _, later⟩
      · exact ⟨Nat.le_refl _, Nat.le_refl _⟩
    have := ih (step s f)
    simp only [run, List.foldl_cons] at this ⊢
    omega

/-- One fact acts once: whatever happened since, the same fact is refused, so no payment gives a second term. -/
@[rule "B-BR-EMP-602" "B-BR-EMP-608"]
theorem a_fact_is_never_applied_twice {s t : Sub} {f : Fact} (facts : List Fact) (h : apply s f = .ok t) (u : Sub) :
    apply (run facts t) f ≠ .ok u := by
  intro again
  obtain ⟨_, _, _, seen, _, _, n, _, rfl⟩ := accepted h
  obtain ⟨_, _, _, now, _⟩ := accepted again
  have := (run_keeps facts { n with plan := f.plan.getD s.plan, revision := s.revision + 1, last := f.at_ }).1
  simp only at this; omega

/-- A started subscription has no second trial, whatever happened since. -/
@[rule "B-BR-EMP-609"]
theorem a_trial_never_starts_twice {s t : Sub} {f g : Fact} (facts : List Fact)
    (start : s = fresh s.plan ∨ valid s = true) (h : apply s f = .ok t) (trial : g.kind = .startTrial) (u : Sub) :
    apply (run facts t) g ≠ .ok u := by
  have readable : ∀ (facts : List Fact) (s : Sub), valid s = true → valid (run facts s) = true := by
    intro facts
    induction facts with
    | nil => intro s h; exact h
    | cons f rest ih =>
      intro s h
      simp only [run, List.foldl_cons]
      apply ih
      simp only [step]
      split
      · rename_i k; exact an_accepted_fact_leaves_a_readable_record (.inr h) k
      · exact h
  have known := readable facts t (an_accepted_fact_leaves_a_readable_record start h)
  intro again
  obtain ⟨_, _, _, _, _, _, n, move, _⟩ := accepted again
  simp only [trial, next, Option.ite_none_right_eq_some] at move
  simp [valid, move.1] at known

/-- A trial has the term of its approved policy, and it starts inside it. -/
@[rule "B-BR-EMP-609"]
theorem a_trial_comes_from_the_policy_and_charges_nothing {s t : Sub} {f : Fact} (h : apply s f = .ok t)
    (trial : f.kind = .startTrial) : f.source = .trialPolicy ∧ t.state = .trialing ∧ t.plan = s.plan ∧
      f.term = some t.term ∧ t.term.start ≤ f.at_ ∧ f.at_ < t.term.stop := by
  obtain ⟨_, source, _, _, term, plan, n, move, rfl⟩ := accepted h
  have same : f.plan = none := by cases e : f.plan <;> simp_all [planFits]
  simp only [trial, next, Option.ite_none_right_eq_some, Option.some.injEq] at move
  obtain ⟨-, rfl⟩ := move
  cases e : f.term with
  | none => simp [termFits, trial, e] at term
  | some given =>
    simp only [termFits, trial, e, Term.contains, Bool.and_eq_true, decide_eq_true_eq] at term
    refine ⟨?_, rfl, by simp [same], by simp, by simpa using term.1.2, by simpa using term.2⟩
    cases k : f.source <;> simp_all [admitted]

/-- A plan changes only with a verified payment of the same product, whose term starts exactly where the current one
ends, and never before that end. -/
@[rule "B-BR-EMP-608"]
theorem a_plan_changes_only_at_the_end_of_the_term {s t : Sub} {f : Fact} (h : apply s f = .ok t)
    (other : t.plan ≠ s.plan) : f.kind = .settle ∧ f.source = .billing ∧ t.state = .active ∧
      t.term.start = s.term.stop ∧ s.term.stop ≤ f.at_ ∧ t.plan.product = s.plan.product ∧ f.plan = some t.plan := by
  obtain ⟨_, source, _, _, term, plan, n, move, rfl⟩ := accepted h
  cases e : f.plan with
  | none => simp [e] at other
  | some p =>
    simp only [planFits, e, Bool.and_eq_true, decide_eq_true_eq] at plan
    obtain ⟨⟨⟨⟨⟨kind, _⟩, _⟩, product⟩, _⟩, from_⟩ := plan
    simp only [kind, next, Option.ite_none_right_eq_some, Option.some.injEq] at move
    obtain ⟨-, rfl⟩ := move
    cases g : f.term with
    | none => simp [g] at from_
    | some given =>
      simp only [g, Option.map_some, Option.some.injEq] at from_
      simp only [termFits, kind, g, Term.contains, Bool.and_eq_true, decide_eq_true_eq] at term
      refine ⟨kind, ?_, rfl, by simpa using from_, by have := term.1.2; omega, by simpa using product, by simp⟩
      cases k : f.source <;> simp_all [admitted]

/-! ### What a subscription allows -/

/-- `CapabilityAllowed`: the plan of the subscription, a term that covers now and a trial or a paid state. -/
def allowed (own samePlan includes : Bool) (s : Sub) (now : Nat) : Bool :=
  own && samePlan && decide (s.last ≤ now) && s.term.contains now && includes &&
    let state := if s.state = .cancelling then s.prior else s.state
    decide (state = .trialing ∨ state = .active)

/-- No right without the own company, the exact plan and a capability of that plan, and none outside the term. -/
@[rule "B-BR-EMP-603"]
theorem a_right_is_own_named_and_inside_the_term {own same includes : Bool} {s : Sub} {now : Nat}
    (h : allowed own same includes s now = true) :
    own = true ∧ same = true ∧ includes = true ∧ s.term.start ≤ now ∧ now < s.term.stop := by
  simp only [allowed, Term.contains, Bool.and_eq_true, decide_eq_true_eq] at h
  exact ⟨h.1.1.1.1.1, h.1.1.1.1.2, h.1.2, h.1.1.2.1.2, h.1.1.2.2⟩

/-- A late payment, a suspension and the end give no right at all. -/
@[rule "B-BR-EMP-603"]
theorem debt_suspension_and_end_give_nothing (own same includes : Bool) (s : Sub) (now : Nat)
    (h : s.state = .pastDue ∨ s.state = .suspended ∨ s.state = .cancelled ∨ s.state = .new) :
    allowed own same includes s now = false := by
  rcases h with h | h | h | h <;> simp [allowed, h]

/-- A cancellation that waits for the end of the term neither takes nor gives a right: until the end the company has
what it had. -/
@[rule "B-BR-EMP-603"]
theorem a_scheduled_end_keeps_every_right_until_the_end {s t : Sub} {f : Fact} (h : apply s f = .ok t)
    (kind : f.kind = .scheduleEnd) (own same includes : Bool) (now : Nat) (later : f.at_ ≤ now) :
    allowed own same includes t now = allowed own same includes s now := by
  obtain ⟨_, _, order, _, _, _, n, move, rfl⟩ := accepted h
  simp only [kind, next, Option.ite_none_right_eq_some, Option.some.injEq] at move
  obtain ⟨⟨_, _, open_, _⟩, rfl⟩ := move
  have : s.last ≤ now := by omega
  simp [allowed, open_, later, this]

/-- A suspension takes every right at once, also while a cancellation waits. -/
@[rule "B-BR-EMP-603"]
theorem a_suspended_company_that_cancels_gains_nothing {s t : Sub} {f : Fact} (h : apply s f = .ok t)
    (kind : f.kind = .scheduleEnd) (off : s.state = .suspended) (own same includes : Bool) (now : Nat) :
    allowed own same includes t now = false := by
  obtain ⟨_, _, _, _, _, _, n, move, rfl⟩ := accepted h
  simp only [kind, next, Option.ite_none_right_eq_some, Option.some.injEq] at move
  obtain ⟨-, rfl⟩ := move
  simp [allowed, off]

/-! ### Cases for the code -/

def planJson (p : Plan) : Json := Json.arr #[p.product, p.plan, p.revision]

def subJson (s : Sub) : Json := Json.mkObj
  [("plan", planJson s.plan), ("state", s.state.code), ("prior", s.prior.code), ("start", s.term.start),
   ("stop", s.term.stop), ("revision", s.revision), ("last", s.last)]

def termJson : Option Term → Json | none => Json.null | some t => Json.arr #[t.start, t.stop]

def applyCase (s : Sub) (f : Fact) : Json :=
  vector (Json.mkObj [("sub", subJson s), ("own", f.own), ("expected", f.expected), ("kind", f.kind.code),
      ("source", f.source.code), ("at", f.at_), ("reference", f.reference), ("term", termJson f.term),
      ("plan", (f.plan.map planJson).getD Json.null)])
    (match apply s f with
      | .ok t => Json.mkObj [("error", ""), ("sub", subJson t)]
      | .error e => Json.mkObj [("error", e.code), ("sub", Json.null)])

def basic : Plan := ⟨1, 1, 1⟩

def held (state : State) (prior : State := .new) : Sub :=
  { plan := basic, state, prior, term := ⟨100, 200⟩, revision := 3, last := 120 }

/-- One record of every state, with every prior state that it can keep. -/
def subs : List Sub :=
  [fresh basic, held .trialing, held .active, held .pastDue, held .cancelled] ++
  [State.trialing, .active, .pastDue].map (held .suspended ·) ++
  [State.trialing, .active, .pastDue, .suspended].map (held .cancelling ·)

def rightSource : Kind → Source
  | .startTrial => .trialPolicy
  | .settle | .reportPastDue | .confirmEnd => .billing
  | .suspend | .restore | .scheduleEnd => .operator
  | .finishTerm => .clock

def bringsTerm (k : Kind) : Bool := k == .startTrial || k == .settle

def plain (s : Sub) (k : Kind) (at_ : Nat) (term : Option Term := none) : Fact :=
  { expected := s.revision, kind := k, source := rightSource k, at_, term }

def applyCases : Array Json :=
  let moves := subs.flatMap fun s => Kind.all.flatMap fun k =>
    if bringsTerm k then
      [(150, Term.mk 150 250), (150, ⟨100, 200⟩), (200, ⟨200, 300⟩), (199, ⟨199, 300⟩)].map fun (at_, t) =>
        (s, plain s k at_ (some t))
    else [150, 199, 200].map fun at_ => (s, plain s k at_)
  let active := held .active
  let sources := Kind.all.flatMap fun k => Source.all.map fun source =>
    let s := if k = .startTrial then fresh basic else if k = .restore then held .suspended .active
      else if k = .finishTerm then held .trialing else active
    let term := if bringsTerm k then some ⟨200, 300⟩ else none
    (s, { plain s k 200 term with source })
  let paid := plain active .settle 200 (some ⟨200, 300⟩)
  let odd := [(active, { paid with own := false }), (active, { paid with reference := false }),
    (active, { paid with at_ := 0 }), (active, { paid with expected := 2 }), (active, { paid with expected := 4 }),
    (active, { paid with term := none }), (active, { paid with term := some ⟨200, 200⟩ }),
    (active, { paid with term := some ⟨201, 300⟩ }), (active, { paid with term := some ⟨90, 200⟩ }),
    (active, { paid with at_ := 299 }), (active, { paid with at_ := 300 }),
    (active, plain active .suspend 119), (active, plain active .suspend 120),
    (active, { plain active .suspend 150 with term := some ⟨100, 200⟩ }),
    ({ active with revision := lastRevision }, { plain active .suspend 150 with expected := lastRevision }),
    ({ active with revision := lastRevision - 1 }, { plain active .suspend 150 with expected := lastRevision - 1 }),
    (held .trialing, plain (held .trialing) .settle 130 (some ⟨99, 200⟩)),
    (held .trialing, plain (held .trialing) .settle 130 (some ⟨100, 200⟩))]
  let plans := [Plan.mk 1 2 1, ⟨1, 1, 2⟩, ⟨1, 1, 1⟩, ⟨2, 1, 1⟩, ⟨1, 2, 0⟩].map fun p =>
    (active, { paid with plan := some p })
  let changed := { paid with plan := some ⟨1, 2, 1⟩ }
  let late := [(active, { changed with term := some ⟨201, 300⟩, at_ := 201 }),
    (active, { changed with term := some ⟨199, 300⟩ }), (held .pastDue, changed), (held .trialing, changed),
    (held .suspended .active, changed), (fresh basic, { changed with expected := 0 }),
    (active, { plain active .suspend 150 with plan := some ⟨1, 2, 1⟩ })]
  (moves ++ sources ++ odd ++ plans ++ late).map (fun (s, f) => applyCase s f) |>.toArray

def allowedCases : Array Json :=
  let one (own same includes : Bool) (s : Sub) (now : Nat) :=
    vector (Json.mkObj [("own", own), ("same", same), ("includes", includes), ("sub", subJson s), ("now", now)])
      (allowed own same includes s now)
  let times := subs.flatMap fun s => [99, 119, 120, 199, 200].map (one true true true s)
  let gates := [(false, true, true), (true, false, true), (true, true, false)].flatMap fun (a, b, c) =>
    [held .active, held .trialing, held .cancelling .active].map (one a b c · 150)
  (times ++ gates).toArray

def validCases : Array Json :=
  let states : List State := [.new, .trialing, .active, .pastDue, .suspended, .cancelling, .cancelled]
  let kept := states.flatMap fun a => states.map (held a ·)
  let odd := [{ held .active with revision := 0 }, { held .active with last := 0 }, { held .active with last := 99 },
    { held .active with last := 100 }, { held .active with term := ⟨0, 200⟩ },
    { held .active with term := ⟨100, 100⟩ }, { held .active with term := ⟨100, 101⟩ }]
  (kept ++ odd).map (fun s => vector (subJson s) (valid s)) |>.toArray

def vectors : List Vectors :=
  [ ⟨"emp6/subscription", ["B-BR-EMP-602", "B-BR-EMP-608", "B-BR-EMP-609"], applyCases⟩,
    ⟨"emp6/subscription-record", ["B-BR-EMP-602", "B-BR-EMP-609"], validCases⟩,
    ⟨"emp6/plan-right", ["B-BR-EMP-603"], allowedCases⟩ ]

end Abastevo.Emp6Billing

import Abastevo.Rules.Emp7Approval
import Abastevo.Rules.Emp1Review

/-! The review rules that every company record shares (`docs/enterprise/business-rules.md`, section 7), over a whole
life of requests and not one command. The review is the one of `Emp1Review`, more than one approval is the one of
`Emp7Approval` and the totals are the ones of `Emp1Expense`; their cases are replayed against the real functions. -/

namespace Abastevo.ReportsReview

open Emp1Review

theorem run_cons (r : Command × Facts) (rest : List (Command × Facts)) (c : Case) :
    run (r :: rest) c = run rest (run [r] c) := rfl

theorem refused_changes_nothing {c : Case} {cmd : Command} {f : Facts} (h : ∀ c', apply c cmd f ≠ .ok c') :
    run [(cmd, f)] c = c := by
  unfold run
  simp only [List.foldl]
  cases a : apply c cmd f with
  | error e => rfl
  | ok c' => exact absurd a (h c')

/-- What is true of one accepted command, and of a refused one, is true of any number of them. -/
theorem run_keeps {P : Case → Prop} (requests : List (Command × Facts))
    (one : ∀ r ∈ requests, ∀ c c', P c → apply c r.1 r.2 = .ok c' → P c') (c : Case) (start : P c) :
    P (run requests c) := by
  induction requests generalizing c with
  | nil => exact start
  | cons r rest ih =>
    rw [run_cons]
    refine ih (fun q m => one q (List.mem_cons_of_mem _ m)) _ ?_
    unfold run
    simp only [List.foldl]
    cases a : apply c r.1 r.2 with
    | error e => exact start
    | ok c' => exact one r (List.mem_cons_self ..) c c' start a

/-! ### Submission exists on the server (BR-REV-002) -/

/-- Without a word of the server a phone never shows a record as submitted: a sending that waits is a draft that is
ready to go. -/
@[rule "BR-REV-002"]
theorem a_waiting_sending_is_shown_as_a_draft (waiting : Option Kind) (shown : Shown)
    (h : present none waiting = some shown) :
    shown.state = .draft ∧ shown.confirmed = false ∧ (shown.ready = true ↔ waiting = some .submit) := by
  cases waiting with
  | none => simp only [present, Option.some.injEq] at h; subst h; simp
  | some k => cases k <;> simp_all [present, Kind.ofAuthor] <;> (subst h; simp)

/-- On the server a record is submitted only by an accepted sending of its own author, and that sending is the last
entry of its history. -/
@[rule "BR-REV-002"]
theorem only_an_accepted_sending_submits (c c' : Case) (cmd : Command) (f : Facts) (h : apply c cmd f = .ok c')
    (sent : c'.state = .submitted) :
    (cmd.kind = .submit ∨ cmd.kind = .resubmit) ∧ f.actor.same f.author = true
      ∧ c'.history = c.history ++ [⟨cmd.kind, c'.revision, .submitted, cmd.reason⟩] := by
  obtain ⟨_, _, author, _, _, state, move, rfl⟩ := accepted h
  have e : state = .submitted := sent
  subst e
  have kind : cmd.kind = .submit ∨ cmd.kind = .resubmit := by
    revert move; cases c.state <;> cases cmd.kind <;> simp [next]
  exact ⟨kind, author (by rcases kind with k | k <;> simp [k, Kind.ofAuthor]), rfl⟩

/-! ### No self-approval (BR-REV-003) -/

/-- One person, by any account, membership or employee number, wrote the record or is paid by it. -/
def OwnRecord (f : Facts) : Prop :=
  ∃ id ∈ f.actor.ids, id ∈ f.author.ids ∨ ∃ b, f.beneficiary = some b ∧ id ∈ b.ids

/-- As long as only the author and the person who is paid send commands, whatever their permissions and however often
they try, the record is a draft, sent or cancelled: it is never opened, approved, returned or rejected. -/
@[rule "BR-REV-003"]
theorem alone_the_author_and_the_beneficiary_decide_nothing (requests : List (Command × Facts))
    (own : ∀ r ∈ requests, OwnRecord r.2) :
    (run requests {}).state = .draft ∨ (run requests {}).state = .submitted
      ∨ (run requests {}).state = .cancelled := by
  refine run_keeps (P := fun c => c.state = .draft ∨ c.state = .submitted ∨ c.state = .cancelled) requests ?_ {}
    (.inl rfl)
  intro r m c c' before h
  have author : r.1.kind.ofAuthor = true := by
    cases k : r.1.kind.ofAuthor with
    | true => rfl
    | false =>
      obtain ⟨id, mine, theirs⟩ := own r m
      have no := nobody_decides_their_own_record c c' r.1 r.2 k h id mine
      rcases theirs with a | ⟨b, e, inside⟩
      · exact absurd a no.1
      · exact absurd inside (no.2 b e)
  obtain ⟨_, _, _, _, _, state, move, rfl⟩ := accepted h
  show state = .draft ∨ state = .submitted ∨ state = .cancelled
  revert move author
  rcases before with b | b | b <;> rw [b] <;> cases r.1.kind <;> simp [next, Kind.ofAuthor] <;> intro e <;>
    simp [← e]

/-! ### The permission is the one of the decision (BR-REV-004) -/

/-- Whatever was allowed before, requests that arrive without the permission change nothing, and every entry that was
ever written had it at its own moment. -/
@[rule "BR-REV-004"]
theorem requests_without_the_permission_of_now_change_nothing (earlier later : List (Command × Facts)) (c : Case)
    (lost : ∀ r ∈ later, r.2.permitted = false) : run (earlier ++ later) c = run earlier c := by
  have step : ∀ (l : List (Command × Facts)) (c : Case), (∀ r ∈ l, r.2.permitted = false) → run l c = c := by
    intro l
    induction l with
    | nil => intro c _; rfl
    | cons r rest ih =>
      intro c all
      rw [run_cons, refused_changes_nothing (c := c) (cmd := r.1) (f := r.2) (by
        intro c' h
        have yes := (accepted h).2.1
        rw [all r (List.mem_cons_self ..)] at yes
        cases yes)]
      exact ih c fun q m => all q (List.mem_cons_of_mem _ m)
  have split_ : run (earlier ++ later) c = run later (run earlier c) := by
    unfold run; rw [List.foldl_append]
  rw [split_, step later _ lost]

/-! ### What the last entry says -/

/-- The state of a case is the one of its last entry, and a returned or rejected one was reached by that decision. -/
def LastSays (c : Case) : Prop :=
  (c.state = .returned → ∃ old r, c.history = old ++ [⟨.sendBack, c.revision, .returned, r⟩] ∧ r.says = true)
    ∧ (c.state = .rejected → ∃ old r, c.history = old ++ [⟨.reject, c.revision, .rejected, r⟩] ∧ r.says = true)

theorem last_says (c : Case) (h : Reached c) : LastSays c := by
  cases h with
  | new => exact ⟨nofun, nofun⟩
  | @step c c' cmd f _ h =>
    obtain ⟨reason, _, _, _, _, state, move, rfl⟩ := accepted h
    have says := (reason_ok reason).2.2.1
    constructor <;> intro e
    · have e : state = .returned := e
      subst e
      have k : cmd.kind = .sendBack := by revert move; cases c.state <;> cases cmd.kind <;> simp [next]
      exact ⟨c.history, cmd.reason, by simp [Case.push, k, after], says (by simp [k, Kind.policy])⟩
    · have e : state = .rejected := e
      subst e
      have k : cmd.kind = .reject := by revert move; cases c.state <;> cases cmd.kind <;> simp [next]
      exact ⟨c.history, cmd.reason, by simp [Case.push, k, after], says (by simp [k, Kind.policy])⟩

/-- A returned record says what to fix, and what the author sends next is a new revision after everything that was
there: the returned one and its reason stay. -/
@[rule "BR-REV-005"]
theorem a_return_says_what_to_fix_and_the_correction_is_a_new_revision (c c' : Case) (cmd : Command) (f : Facts)
    (h : Reached c) (returned : c.state = .returned) (sent : apply c cmd f = .ok c') (fixed : c'.state = .submitted) :
    (∃ old r, c.history = old ++ [⟨.sendBack, c.revision, .returned, r⟩] ∧ r.says = true)
      ∧ c'.revision = c.revision + 1 ∧ ∃ e, c'.history = c.history ++ [e] ∧ e.revision = c.revision + 1 := by
  refine ⟨(last_says c h).1 returned, ?_⟩
  obtain ⟨_, _, _, _, _, state, move, rfl⟩ := accepted sent
  have e : state = .submitted := fixed
  subst e
  have k : cmd.kind = .resubmit := by revert move; rw [returned]; cases cmd.kind <;> simp [next]
  exact ⟨by simp [Case.push, k, after], _, rfl, by simp [k, after]⟩

/-- A rejected record says why, counts in no cost, and stays rejected whatever anybody sends afterwards. -/
@[rule "BR-REV-006"]
theorem a_rejection_is_final_explained_and_costs_nothing (c : Case) (h : Reached c) (rejected : c.state = .rejected)
    (requests : List (Command × Facts)) :
    (∃ old r, c.history = old ++ [⟨.reject, c.revision, .rejected, r⟩] ∧ r.says = true)
      ∧ run requests c = c ∧ basis (run requests c).state = .excluded := by
  have same := a_final_case_never_changes requests c (by rw [rejected]; rfl)
  exact ⟨(last_says c h).2 rejected, same, by rw [same, rejected]; rfl⟩

/-! ### Decisions name a revision (BR-REV-007) -/

/-- Any number of decisions about other revisions leaves the case as it is, and an accepted decision is written under
the revision that it judged. -/
@[rule "BR-REV-007"]
theorem a_decision_reaches_only_the_revision_it_names (c : Case) :
    (∀ requests : List (Command × Facts), (∀ r ∈ requests, r.1.revision ≠ c.revision) → run requests c = c)
      ∧ ∀ cmd f c', cmd.kind.ofAuthor = false → apply c cmd f = .ok c' →
          c'.revision = cmd.revision ∧ ∃ e, c'.history = c.history ++ [e] ∧ e.revision = cmd.revision := by
  constructor
  · intro requests
    induction requests with
    | nil => intro _; rfl
    | cons r rest ih =>
      intro all
      rw [run_cons, a_stale_command_changes_nothing c r.1 r.2 (all r (List.mem_cons_self ..))]
      exact ih fun q m => all q (List.mem_cons_of_mem _ m)
  · intro cmd f c' reviewer h
    obtain ⟨_, _, _, _, revision, state, _, rfl⟩ := accepted h
    have k : after cmd.kind c.revision = cmd.revision := by
      rw [revision]; revert reviewer; cases cmd.kind <;> simp [after, Kind.ofAuthor]
    exact ⟨k, _, rfl, k⟩

/-! ### All the levels (BR-REV-008) -/

open Emp7Approval (Limits levels Step approve Collected) in
/-- A cost that reaches the third limit of its company closes only with three different people, and one that reaches
the second only with two, whatever the limits were when the earlier ones approved. -/
@[rule "BR-REV-008"]
theorem a_cost_closes_only_with_the_people_of_its_limits (default_ : Nat) (l : Limits) (ok : l.valid = true)
    (amount : Nat) (steps : List Step) (s : Step) (h : Collected amount steps)
    (last : approve (levels default_ l amount) amount steps s = .last) :
    ((steps ++ [s]).map (·.person)).Nodup ∧ default_ ≤ (steps ++ [s]).length
      ∧ (0 < l.second → l.second ≤ amount → 2 ≤ (steps ++ [s]).length)
      ∧ (0 < l.third → l.third ≤ amount → 3 ≤ (steps ++ [s]).length) := by
  have people := Emp7Approval.a_cost_closes_only_after_as_many_different_people_as_it_needs _ amount steps s h last
  obtain ⟨low, second, third, _⟩ := Emp7Approval.the_amount_itself_is_inside_the_limit default_ l ok amount
  exact ⟨people.2.2, Nat.le_trans low people.1,
    fun pos reached => Nat.le_trans ((second pos).mpr (.inr reached)) people.1,
    fun pos reached => Nat.le_trans ((third pos).mpr (.inr reached)) people.1⟩

/-! ### What counts

The panel adds the costs in SQL and not with this function, so BR-REV-009 and BR-EXP-002 are held by a test. -/

open Emp1Expense (Scope Totals totals amountOf) in
/-- The figure without a label is the same with and without the records that nobody approved: a draft, a returned or a
waiting one never moves it by a centavo. The figure with the pending ones differs from it exactly by what waits. -/
@[rule "B-BR-EMP-184"]
theorem what_was_not_approved_never_moves_the_cost (s : Scope) (all : List Emp1Expense.Entry) (t t' : Totals)
    (h : totals s all = .ok t) (h' : totals s (all.filter fun e => e.state = .approved) = .ok t') :
    t.figure false = t'.figure false ∧ t.figure true = t.figure false + amountOf Emp1Expense.State.pending all
      ∧ t'.figure true = t'.figure false := by
  have a := Emp1Expense.the_cost_is_only_what_was_approved s all t h
  have b := Emp1Expense.the_cost_is_only_what_was_approved s _ t' h'
  have approved : amountOf (· == .approved) (all.filter fun e => e.state = .approved)
      = amountOf (· == .approved) all := by
    unfold amountOf
    rw [List.filter_filter]
    congr 2
    apply List.filter_congr
    intro e _
    cases e.state <;> rfl
  have none_ : amountOf Emp1Expense.State.pending (all.filter fun e => e.state = .approved) = 0 := by
    unfold amountOf
    rw [List.filter_filter]
    have empty : (all.filter fun e => e.state.pending && decide (e.state = .approved)) = [] := by
      apply List.filter_eq_nil_iff.mpr
      intro e _
      cases e.state <;> decide
    rw [empty]; rfl
  exact ⟨by rw [a.1, b.1, approved], by rw [a.2.1, a.1], by rw [b.2.1, b.1, none_]; rfl⟩

def vectors : List Vectors := []

end Abastevo.ReportsReview

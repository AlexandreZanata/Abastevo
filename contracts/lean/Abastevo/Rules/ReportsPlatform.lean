import Abastevo.Rules.CoreConsensus
import Abastevo.Rules.Emp0Access
import Abastevo.Rules.Emp1Document
import Abastevo.Rules.Emp2Notice
import Abastevo.Rules.Emp5Content
import Abastevo.Rules.Emp6Billing
import Abastevo.Rules.Emp6Connector
import Abastevo.Rules.Emp6Data
import Abastevo.Rules.Emp6Settlement

/-! What the plan, the documents, the market data, the notices and the connections of a company promise as a whole
(`docs/enterprise/modules/`: BR-SUBS, BR-DOC, BR-DATA, BR-NOTIF and BR-INTEG; `business-rules.md`: BR-TRUTH and
BR-SRC). The models are the ones of the smaller rules and their cases are replayed against the real functions; here are
the promises over a whole life of commands and over two models at once. -/

namespace Abastevo.ReportsPlatform

/-! ### A plan grants no role (BR-SUBS-001) -/

section Plan

open AccessGate Emp6Billing

/-- The subscription of a company as a request finds it. -/
structure Held where
  own : Bool
  same : Bool
  includes : Bool
  sub : Sub
  now : Nat

/-- One request with what the subscription answers about its capability. -/
def ask (q : Request) (p : Held) : Answer :=
  gate { q with plan := if Emp6Billing.allowed p.own p.same p.includes p.sub p.now then .allowed
    else .entitlementRequired }

theorem stops {first : Answer} (no : first ≠ .allowed) (x y : Answer) : first.then_ x = first.then_ y := by
  unfold Answer.then_; rw [ite_eq_right no, ite_eq_right no]

/-- Two companies with any two subscriptions, the best and none, answer the same to a person who is not a current
member, who has no role with the right or who asks for a record outside it: and the answer is never yes. -/
@[rule "BR-SUBS-001"]
theorem no_subscription_makes_a_member_or_a_role (q : Request) (best none_ : Held)
    (outside : q.membership ≠ .active ∨ q.right = false ∨ q.target ≠ .covered) :
    ask q best = ask q none_ ∧ ask q best ≠ .allowed := by
  have before : ∀ a b : Answer, gate { q with plan := a } = gate { q with plan := b } := by
    intro a b
    rcases outside with m | r | t
    · have g : membershipGate q ≠ .allowed := by
        unfold membershipGate; revert m; cases q.membership <;> simp
      exact congrArg (Answer.then_ _) (stops g _ _)
    · rw [a_plan_never_gives_a_right q a r, a_plan_never_gives_a_right q b r]
    · have g : targetGate q.target ≠ .allowed := by revert t; cases q.target <;> simp [targetGate]
      exact congrArg (Answer.then_ _) (congrArg (Answer.then_ _) (congrArg (Answer.then_ _)
        (congrArg (Answer.then_ _) (stops g _ _))))
  refine ⟨before _ _, fun yes => ?_⟩
  have all := (allowed_exactly_when_the_four_conditions_hold _).mp yes
  rcases outside with m | r | t
  · exact m all.2.1.1
  · have := all.2.2.1.1; simp only at this; rw [r] at this; cases this
  · exact t all.2.2.1.2

/-! ### Only a confirmed source starts a plan (BR-SUBS-002) -/

/-- Whatever an operator, the clock or anything that names another company sends, and however often, a subscription
that no verified payment and no approved trial started stays as it was: it has no term and gives no right. -/
@[rule "BR-SUBS-002"]
theorem without_a_verified_payment_or_an_approved_trial_nothing_starts (plan : Plan) (facts : List Fact)
    (unproved : ∀ f ∈ facts, f.own = false ∨ f.source = .operator ∨ f.source = .clock) :
    run facts (Emp6Billing.fresh plan) = Emp6Billing.fresh plan ∧ ∀ own same includes now,
      Emp6Billing.allowed own same includes (run facts (Emp6Billing.fresh plan)) now = false := by
  have still : run facts (Emp6Billing.fresh plan) = Emp6Billing.fresh plan := by
    induction facts with
    | nil => rfl
    | cons f rest ih =>
      have one : step (Emp6Billing.fresh plan) f = Emp6Billing.fresh plan := by
        unfold step
        cases a : apply (Emp6Billing.fresh plan) f with
        | error _ => rfl
        | ok t =>
          obtain ⟨own, source, _, _, _, _, n, move, _⟩ := accepted a
          have kind := unproved f (List.mem_cons_self ..)
          revert source move
          rw [own] at kind
          rcases kind with k | k | k
          · cases k
          all_goals rw [k]; cases f.kind <;> simp [admitted, next, Emp6Billing.fresh]
      show run rest (step (Emp6Billing.fresh plan) f) = _
      rw [one]
      exact ih fun g m => unproved g (List.mem_cons_of_mem _ m)
  refine ⟨still, fun own same includes now => ?_⟩
  rw [still]
  exact debt_suspension_and_end_give_nothing own same includes (Emp6Billing.fresh plan) now (.inr (.inr (.inr rfl)))

/-- A payment is a fact only as the provider holds it: one that it did not settle, of another amount or of another
company counts at no moment. -/
@[rule "BR-SUBS-002"]
theorem a_payment_that_the_provider_does_not_hold_counts_never (b : Emp6Settlement.Binding) (n : Emp6Settlement.Notice)
    (f : Emp6Settlement.Fact) (now start : Nat)
    (wrong : f.settled = false ∨ f.gross ≠ b.offer.price ∨ f.org ≠ b.org ∨ b.offer.approved = false) :
    Emp6Settlement.settle b n f now ≠ .ok start := by
  intro h
  obtain ⟨approved, org, _, _, _, _, _, _, settled, gross, _⟩ := Emp6Settlement.only_the_reviewed_payment_counts h
  rcases wrong with w | w | w | w
  · rw [w] at settled; cases settled
  · exact w gross
  · exact w org
  · rw [w] at approved; cases approved

/-! ### What a lost plan leaves (BR-SUBS-003) -/

/-- The plan goes away and the history stays within reach: what the company could read, export or take away from
somebody before, it still can. -/
@[rule "BR-SUBS-003"]
theorem a_lost_plan_leaves_the_history_and_its_export (s : Emp0Access.Switch) (effect : Effect)
    (kept : effect = .read ∨ effect = .retainedExport ∨ effect = .reduceAccess ∨ effect = .regularizePlan)
    (h : s.check effect = .allowed) : ({ s with plan := .refuses } : Emp0Access.Switch).check effect = .allowed := by
  revert h
  unfold Emp0Access.Switch.check
  simp only
  split
  · simp
  · split
    · simp
    · split
      · simp
      · split
        · simp
        · rename_i no
          have only : effect = .retainedExport := by
            rcases kept with e | e | e | e
            · exact absurd (by rw [e]; rfl) no
            · exact e
            · exact absurd (by rw [e]; rfl) no
            · exact absurd (by rw [e]; rfl) no
          subst only
          cases s.plan <;> simp only [ne_eq, not_true_eq_false, or_false] <;> intro h
          · revert h; cases s.enabled <;> simp
          · revert h; cases s.enabled <;> simp
          · revert h; split <;> simp_all
          · exact h
          · cases h

end Plan

/-! ### The six checks of a document (BR-DOC-001, BR-TRUTH-001 and 002) -/

section Documents

open Emp1Document

theorem run_cons (a : Act) (rest : List Act) (d : Doc) :
    run (a :: rest) d = run rest (match act d a with | .ok d' => d' | .error _ => d) := rfl

/-- A reading, a structure check, a conference or a consultation that nobody made is never shown as made: whatever
happens to a document, a check that no command named stays where it was. -/
@[rule "BR-DOC-001" "BR-TRUTH-001"]
theorem no_check_follows_from_another_one (acts : List Act) (d : Doc) (dim : Dimension)
    (own : dim ≠ .storage ∧ dim ≠ .reconciliation) (silent : ∀ f t at_, .step (.move dim f t at_) ∉ acts) :
    (run acts d).state dim = d.state dim := by
  induction acts generalizing d with
  | nil => rfl
  | cons a rest ih =>
    rw [run_cons, ih _ fun f t at_ m => silent f t at_ (List.mem_cons_of_mem _ m)]
    cases r : act d a with
    | error _ => rfl
    | ok d' =>
      by_cases same : d'.state dim = d.state dim
      · exact same
      · obtain ⟨f, t, at_, e, _⟩ := a_check_is_only_what_its_own_command_said d d' a r dim own same
        exact absurd (e ▸ List.mem_cons_self ..) (silent f t at_)

/-- A new document that was stored, read, structurally right, conferred and reconciled still says that nobody asked the
tax office: only a consultation, with its instant, says that a fiscal document is authorized or cancelled. -/
@[rule "BR-TRUTH-002" "BR-TRUTH-001"]
theorem reading_a_document_never_authorizes_it (acts : List Act) (org id : Nat) (digest : String)
    (said : (run acts { org, id, digest }).fiscal ≠ .notConsulted) :
    (∃ f t at_, .step (.move .fiscal f t at_) ∈ acts) ∧ (run acts { org, id, digest }).consultedAt.isSome = true := by
  constructor
  · apply Classical.byContradiction
    intro none_
    exact said (no_check_follows_from_another_one acts { org, id, digest } .fiscal ⟨nofun, nofun⟩
      fun f t at_ m => none_ ⟨f, t, at_, m⟩)
  · exact (a_consultation_is_never_undone_by_an_older_one acts [] org id digest).1.mp said

/-! ### Allocations and links (BR-DOC-002 and 003) -/

/-- While nobody writes a lower amount, no order of links, allocations and divisions gives more of a document than its
own amount. -/
@[rule "BR-DOC-003"]
theorem no_allocations_pass_the_document (acts : List Act) (d : Doc) (start : d.reconciliation ≠ .over)
    (amount : ∀ n, .step (.amount n) ∉ acts) : (run acts d).reconciliation ≠ .over := by
  induction acts generalizing d with
  | nil => exact start
  | cons a rest ih =>
    rw [run_cons]
    refine ih _ ?_ fun n m => amount n (List.mem_cons_of_mem _ m)
    cases r : act d a with
    | error _ => exact start
    | ok d' =>
      intro over
      obtain ⟨n, e, _⟩ := only_a_lower_amount_makes_too_much d d' a r over start
      exact amount n (e ▸ List.mem_cons_self ..)

open Access Emp5Content in
/-- Whoever has none of the five reading roles opens only the files that he sent himself, whatever records he sees and
whatever is linked to them; and no role opens anything outside its company or its time. -/
@[rule "BR-DOC-002"]
theorem a_link_opens_no_file_of_somebody_else (member now : Nat) (document : Record) (grants : List Grant)
    (h : allows content member now document grants) :
    ∃ g ∈ grants, g.company = document.company ∧ g.member = member ∧ g.live now = true
      ∧ (g.role ∈ readers ∨ document.own member = true) := by
  obtain ⟨ours, here, g, mem, opens⟩ := (allows_iff _ _ _ _ _).mp h
  simp only [Grant.opens, Bool.and_eq_true, beq_iff_eq, bne_iff_ne, Bool.or_eq_true] at opens
  obtain ⟨⟨⟨⟨⟨mine, live⟩, some_⟩, _⟩, own⟩, _⟩ := opens
  refine ⟨g, mem, (here g mem).trans ours.symm, mine, live, ?_⟩
  cases c : (g.cell content).coverage with
  | denied => exact absurd c some_
  | assigned => exact .inl ((assigned_iff g).2 c).1
  | own => rcases own with o | o
           · exact absurd c o
           · exact .inr o

end Documents

/-! ### Market data (BR-DATA-001 to 004, BR-SRC-005) -/

section Market

open Emp6Data

/-- An admitted dataset falls with one objection and with one changed file: the same reviews with one of them
withdrawn, or the same reviews with another content of the registry, admit nothing. -/
@[rule "BR-DATA-001"]
theorem one_objection_or_another_file_ends_the_admission (d : Dataset) (reviews : List Review)
    (h : admission d reviews = .admitted) :
    (∀ before after r, reviews = before ++ r :: after →
        admission d (before ++ { r with rights := .withdrawn } :: after) ≠ .admitted)
      ∧ ∀ other : Pin, other ≠ d.registry → other ≠ d.prices →
          admission { d with registry := other } reviews ≠ .admitted := by
  constructor
  · intro before after r _
    exact one_withdrawn_or_foreign_review_holds_the_dataset d _ { r with rights := .withdrawn } (by simp)
      (.inl (by simp))
  · intro other changed foreign again
    obtain ⟨r, m, pin, _⟩ :=
      each_input_needs_its_own_approval { d with registry := other } reviews again other (.inl rfl)
    refine one_withdrawn_or_foreign_review_holds_the_dataset d reviews r m (.inr ?_) h
    rw [pin]
    exact ⟨changed, foreign⟩

/-- An export with one file more than the three official ones, of a company or of anybody else, or with one text of the
forum, is not the input of any dataset. -/
@[rule "BR-DATA-002" "BR-SRC-005"]
theorem one_foreign_file_makes_the_whole_export_unusable (d : Dataset) (m : Manifest) (name : String) (digest : Nat)
    (foreign : name ∉ fileNames) :
    bound d { m with files := (name, digest) :: m.files } ≠ some true
      ∧ (0 < m.posts ∨ m.forum = true → bound d m ≠ some true) := by
  constructor
  · intro h
    exact foreign ((only_the_reviewed_official_files_are_read d _ h).2.2.1 (name, digest) (List.mem_cons_self ..))
  · intro texts h
    obtain ⟨forum, posts, _⟩ := only_the_reviewed_official_files_are_read d m h
    rcases texts with t | t
    · omega
    · rw [t] at forum; cases forum

/-- No figure goes out without its basis: a series has its dates, its source and enough stations for each fuel, and a
comparison has one named method, two whole periods and enough stations on both sides. -/
@[rule "BR-DATA-003"]
theorem no_market_figure_goes_out_without_its_basis (dates source : Bool) (samples : List Sample) (threshold : Int)
    (b r : Survey) (difference : Int × Nat) :
    (published dates source samples threshold = true →
        dates = true ∧ source = true ∧ ∀ s ∈ samples, threshold ≤ s.stations)
      ∧ ((market b r).2 = some difference → b.method ≠ "" ∧ b.method = r.method ∧ b.start ≤ b.stop ∧ r.start ≤ r.stop
          ∧ b.start ≠ 0 ∧ r.start ≠ 0 ∧ 5 ≤ b.sample.stations ∧ 5 ≤ r.sample.stations) := by
  constructor
  · intro h
    have enough := (no_small_or_impossible_sample_is_published dates source samples threshold h).2
    unfold published at h
    simp only [Bool.and_eq_true] at h
    exact ⟨h.1.1.1, h.1.1.2, fun s m => (enough s m).1⟩
  · intro h
    have like := a_difference_needs_a_comparable_basis b r difference h
    have basis : comparable b r = true := by
      unfold market at h
      split at h
      · cases h
      · split at h
        · cases h
        · rename_i c; simpa using c
    unfold comparable at basis
    simp only [Bool.and_eq_true, decide_eq_true_eq] at basis
    obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨_, method⟩, _⟩, _⟩, _⟩, one⟩, two⟩, three⟩, four⟩, _⟩ := basis
    exact ⟨method, like.2.1, two, four, one, three, like.2.2.2.2.1, like.2.2.2.2.2.1⟩

/-- One rotation: the scopes, the overlap, the end and the instant that somebody asks for. -/
structure Turn where
  scopes : List String
  overlap : Nat
  expires : Nat
  now : Nat

/-- A key after any rotations: the refused ones leave the key that there was. -/
def turned (k : Key) (turns : List Turn) : Key :=
  turns.foldl (fun k t => if rotation k t.scopes t.overlap t.expires t.now = none then new t.scopes t.expires t.now
    else k) k

/-- However many times a key is changed for another one, the last one reads nothing that the first one could not. -/
@[rule "BR-DATA-004"]
theorem no_chain_of_rotations_widens_a_key (k : Key) (turns : List Turn) (later : Nat) (need : String)
    (reads : live (turned k turns) later need = true) : need ∈ k.scopes := by
  induction turns generalizing k with
  | nil => exact (a_key_reads_only_its_scope_and_time k later need reads).1
  | cons t rest ih =>
    have next := ih _ reads
    simp only at next
    split at next
    · rename_i ok
      unfold rotation at ok
      split at ok
      · cases ok
      · split at ok
        · rename_i inside
          simpa using List.all_eq_true.mp inside need next
        · cases ok
    · exact next

/-- And a revoked key gives birth to no other: nothing that is asked later opens it again. -/
@[rule "BR-DATA-004"]
theorem a_dead_key_stays_dead (k : Key) (turns : List Turn) (dead : k.state = .revoked) (later : Nat) (need : String) :
    turned k turns = k ∧ live (turned k turns) later need = false := by
  have same : turned k turns = k := by
    induction turns with
    | nil => rfl
    | cons t rest ih =>
      have refused : rotation k t.scopes t.overlap t.expires t.now ≠ none := by
        unfold rotation; rw [ite_eq_left (.inl (by rw [dead]; decide))]; simp
      show turned (if _ then _ else k) rest = k
      rw [ite_eq_right refused]
      exact ih
  refine ⟨same, ?_⟩
  rw [same]
  cases a : live k later need with
  | false => rfl
  | true => exact absurd dead (a_key_reads_only_its_scope_and_time k later need a).2.2.2.1

end Market

/-! ### Notices and connections (BR-NOTIF-001, BR-INTEG-001 and 002) -/

section Outside

open Emp2Notice in
/-- In a whole hour of requests, whoever gets a notice has the right to it at that moment and did not refuse its kind,
unless the kind is one that nobody may refuse. -/
@[rule "BR-NOTIF-001"]
theorem only_a_current_recipient_who_did_not_refuse_gets_a_notice (used : Nat) (people : List Person) (i : Nat)
    (got : (hour used people)[i]? = some .delivered) :
    ∃ p, people[i]? = some p ∧ p.eligible = true ∧ (p.mandatory = true ∨ p.muted = false) := by
  induction people generalizing used i with
  | nil => simp [hour] at got
  | cons p rest ih =>
    cases i with
    | succ i => exact ih _ i (by simpa [hour] using got)
    | zero =>
      have first : (settle used p).1 = .delivered := by simpa [hour] using got
      have rules := the_right_comes_first_and_the_preference_counts_only_for_optional_kinds used p
      have right := (rules.2.2.2.1 first).2
      refine ⟨p, rfl, right, ?_⟩
      cases m : p.mandatory with
      | true => exact .inl rfl
      | false =>
        cases u : p.muted with
        | false => exact .inr rfl
        | true => have := rules.2.2.1 right m u; rw [first] at this; cases this

open Emp2Notice in
/-- A producer cannot put a text into a notice, under any name and in any kind: with one free text among the declared
parameters the whole request is refused, so what is stored are references. -/
@[rule "BR-INTEG-002"]
theorem no_text_of_a_producer_is_stored (r : Request) (name words : String) (k : Kind) (kind : r.kind = some k)
    (declared : name ∈ k.params.map (·.1)) (sent : lookup name r.params = some (.text words)) :
    prepare r = none ∧ ∀ r' p, prepare r' = some p → ∀ entry ∈ p.params, ∀ text, entry.2 ≠ .text text := by
  refine ⟨free_text_is_refused r name words k kind declared sent, ?_⟩
  intro r' p ok entry m text e
  obtain ⟨_, _, _, only⟩ := a_notice_says_only_typed_references r' p ok
  rcases only entry m with ⟨_, x⟩ | ⟨_, _, x, _⟩ | ⟨_, x, _⟩ | x <;> rw [e] at x <;> cases x

open Emp6Connector in
/-- A connection starts only with a review that is approved, that names this adapter and this resource, that has a
budget of bytes and of items, that is already ready and, except for a sheet that a person brings, that has a
credential. Without one of them it does not start. -/
@[rule "BR-INTEG-001"]
theorem nothing_connects_without_its_review (a : Approval) (kind : String) (resource now : Nat)
    (missing : a.decision ≠ "APPROVED" ∨ a.kind ≠ kind ∨ a.resource ≠ resource ∨ a.bytes < 1 ∨ a.items < 1
      ∨ now < a.ready ∨ a.ready = 0 ∨ a.credential = false ∧ kind ≠ "FUEL_CARD_STATEMENT") :
    check a kind resource now true ≠ .allowed := by
  intro h
  obtain ⟨decision, same, own, bytes, items⟩ := an_approval_serves_only_what_it_names a kind resource now true h
  obtain ⟨some_, ready, credential⟩ := nothing_is_activated_before_it_is_ready a kind resource now h
  rcases missing with m | m | m | m | m | m | m | ⟨m, card⟩
  · exact m decision
  · exact m same
  · exact m own
  · omega
  · omega
  · omega
  · exact some_ m
  · rcases credential with c | c
    · exact card c
    · rw [m] at c; cases c

end Outside

/-! ### Price sources are never merged (BR-SRC-001) -/

section Prices

open CoreConsensus

/-- The community price is always the amount that one person of the community saw at the station and sent, inside the
48 hours: never an average, and never a number of another source. This is one of the four prices of BR-SRC-001, so the
rule itself is held by its tests. -/
theorem the_community_price_is_one_that_somebody_saw (now : Nat) (review : Bool) (vs : List Vote)
    (price : (compute now review vs).verdict = "PRICE") :
    ∃ v ∈ vs, v.amount = (compute now review vs).amount ∧ v.confirmation = false ∧ eligible now v = true := by
  have seen : ∀ g ∈ ranked now (counted now vs), ∃ v ∈ vs, v.amount = g.amount ∧ v.confirmation = false
      ∧ eligible now v = true := by
    intro g inside
    simp only [ranked, List.mem_mergeSort, List.mem_filter, List.mem_map, decide_eq_true_eq] at inside
    obtain ⟨⟨amount, _, rfl⟩, anchored⟩ := inside
    have some_ : 0 < ((counted now vs).filter fun v => decide (v.amount = amount)).countP fun v => !v.confirmation :=
      anchored
    obtain ⟨v, m, first⟩ := List.countP_pos_iff.mp some_
    simp only [List.mem_filter, decide_eq_true_eq, counted, latest] at m
    exact ⟨v, m.1.1.1, m.2, by simpa using first, m.1.1.2⟩
  unfold compute at price ⊢
  simp only at price ⊢
  split at price; · simp at price
  rename_i counts
  split at price; · simp at price
  rename_i anchored
  simp only [counts, anchored]
  cases found : ranked now (counted now vs) with
  | nil => rw [found] at price; simp at price
  | cons leader rest =>
    rw [found] at price
    simp only at price ⊢
    split at price
    · simp at price
    · split at price
      · simp at price
      · rename_i calm agreed
        simp only [calm, agreed]
        exact seen leader (by rw [found]; exact List.mem_cons_self ..)

end Prices

def vectors : List Vectors := []

end Abastevo.ReportsPlatform

import Abastevo.Rules.Emp2Fleet
import Abastevo.Rules.Emp3Incident
import Abastevo.Rules.Emp4Checklist
import Abastevo.Rules.Emp5Gate

/-! What the rules of the checklists and of the incidents (`docs/enterprise/modules/maintenance.md` §4) ask of the
models that these functions already have. The cases of those models replay the code; only a block that lasts for days
has cases of its own. -/

namespace Abastevo.ClaimsCheck

open Lean (Json toJson)
open Emp3Checklist (Candidate Name Context Kind Item Mode Reply Result Outcome Match resolve free naming naming_some
  naming_none evaluate itemsFit policyFits policyAt Revision)
open Emp4Checklist (Facts Claim Recheck recheck)
open Emp3Incident (Current Command decide_ decide_ok handle)

/-! ### The template that applies (BR-CHECK-002) -/

/-- The nearest template always answers: the one that names the asset; without it, the one that names its category;
without both, the default of the organization; and without any, no checklist is asked for. -/
@[rule "BR-CHECK-002"]
theorem the_nearest_template_applies (list : List Candidate) (context : Context) (asset category : Nat)
    (ok : free list = true) (known : context ≠ .unknown) (some_ : asset ≠ 0) (kind : category ≠ 0) :
    let byAsset : Name := ⟨context, .assets, asset⟩
    let byCategory : Name := ⟨context, .categories, category⟩
    let byDefault : Name := ⟨context, .organization, 0⟩
    (∀ c ∈ list, byAsset ∈ c.names → resolve list context asset category = some (c.template, .asset)) ∧
    ((∀ c ∈ list, byAsset ∉ c.names) →
      (∀ c ∈ list, byCategory ∈ c.names → resolve list context asset category = some (c.template, .category)) ∧
      ((∀ c ∈ list, byCategory ∉ c.names) →
        (∀ c ∈ list, byDefault ∈ c.names → resolve list context asset category = some (c.template, .organization)) ∧
        ((∀ c ∈ list, byDefault ∉ c.names) → resolve list context asset category = some (0, .none_)))) := by
  dsimp only
  have shape : ¬(context = .unknown ∨ asset = 0 ∨ category = 0 ∨ free list = false) := by simp [known, some_, kind, ok]
  have named (n : Name) (c : Candidate) (m : c ∈ list) (is : n ∈ c.names) : naming list n = some c.template :=
    (naming_some list n c.template ok).mpr ⟨c, m, is, rfl⟩
  refine ⟨fun c m is => ?_, fun a => ⟨fun c m is => ?_, fun b => ⟨fun c m is => ?_, fun d => ?_⟩⟩⟩
  · unfold resolve; rw [ite_eq_right shape, named _ c m is]
  · unfold resolve; rw [ite_eq_right shape, (naming_none ..).mpr a, named _ c m is]
  · unfold resolve; rw [ite_eq_right shape, (naming_none ..).mpr a, (naming_none ..).mpr b, named _ c m is]
  · unfold resolve; rw [ite_eq_right shape, (naming_none ..).mpr a, (naming_none ..).mpr b, (naming_none ..).mpr d]

/-! ### The answers and the outcome (BR-CHECK-003, 004, 005) -/

/-- One question without an answer, with an answer that is not one of the three, or "not applicable" where the question
is not optional, and the run does not complete, whatever the others say. -/
@[rule "BR-CHECK-003"]
theorem one_open_question_keeps_the_run_open (items : List Item) (mode : Mode) (validity : Int) (replies : List Reply)
    (h : ∃ row ∈ items.zip replies, row.2.answer = .none_ ∨ row.2.answer = .unknown ∨
      (row.2.answer = .notApplicable ∧ row.1.optional = false)) (r : Result) :
    evaluate items mode validity replies ≠ .ok r := by
  intro done
  obtain ⟨row, m, wrong⟩ := h
  have right := ((Emp3Checklist.a_completed_checklist_leaves_no_question_open _ _ _ _ _ done).2 row m).1
  rcases wrong with w | w | ⟨w, not⟩
  · simp [w] at right
  · simp [w] at right
  · simp [w, not] at right

/-- The three outcomes, each exactly when the answers say so: nobody chooses it. -/
@[rule "BR-CHECK-004"]
theorem the_answers_choose_the_outcome (items : List Item) (mode : Mode) (validity : Int) (replies : List Reply)
    (r : Result) (h : evaluate items mode validity replies = .ok r) :
    let wrong := ∃ row ∈ items.zip replies, row.2.answer = .notOk
    let critical := ∃ row ∈ items.zip replies, row.2.answer = .notOk ∧ row.1.critical = true
    (r.outcome = .completedOk ↔ ¬wrong) ∧ (r.outcome = .blocking ↔ critical ∧ mode = .block) ∧
      (r.outcome = .withIssues ↔ wrong ∧ ¬(critical ∧ mode = .block)) := by
  have facts := Emp3Checklist.the_outcome_follows_from_the_answers items mode validity replies r h
  dsimp only at facts ⊢
  refine ⟨facts.1, facts.2.1, ?_⟩
  have none_ := facts.1
  have stop := facts.2.1
  generalize (∃ row ∈ items.zip replies, row.2.answer = .notOk) = wrong at none_ ⊢
  generalize ((∃ row ∈ items.zip replies, row.2.answer = .notOk ∧ row.1.critical = true) ∧ mode = .block) = block
    at stop ⊢
  cases o : r.outcome <;> simp [o] at none_ stop ⊢ <;> simp_all

/-- One critical question that is not right decides the start: under a policy that blocks, the run that has it never
opens a trip, with or without a checklist asked for; under one that warns, the author must say that it was seen and the
same run opens the trip. -/
@[rule "BR-CHECK-005"]
theorem a_wrong_critical_question_stops_the_start_only_under_block (items : List Item) (mode : Mode) (validity : Int)
    (replies : List Reply) (r : Result) (h : evaluate items mode validity replies = .ok r)
    (critical : ∃ row ∈ items.zip replies, row.2.answer = .notOk ∧ row.1.critical = true)
    (run : Emp5Gate.Run) (is : run.blocking = decide (r.outcome = .blocking)) (n author asset : Nat) (at_ : Int)
    (own : Emp5Gate.Counts run n .departure author asset) (required : Bool)
    (inside : run.completed ≤ at_ ∧ at_ < run.completed + run.validity * Emp5Gate.second) :
    (mode = .block → Emp5Gate.gate required (some n) (some run) author asset at_ = .held .blocking .unavailable) ∧
      (mode = .warn → r.acknowledge = true ∧
        Emp5Gate.gate required (some n) (some run) author asset at_ = .link) := by
  have facts := Emp3Checklist.the_outcome_follows_from_the_answers items mode validity replies r h
  dsimp only at facts
  constructor <;> intro m
  · have blocks : run.blocking = true := by rw [is]; simpa using facts.2.1.mpr ⟨critical, m⟩
    exact (Emp5Gate.the_first_failure_is_the_reason required n run author asset at_).2.1 own blocks
  · have free : run.blocking = false := by
      rw [is, decide_eq_false_iff_not, facts.2.1]; rintro ⟨_, b⟩; rw [m] at b; cases b
    exact ⟨facts.2.2.mpr ⟨critical, m⟩, (Emp5Gate.only_a_valid_own_run_opens_the_gate ..).mpr
      ⟨n, run, rfl, rfl, own, free, inside.1, inside.2⟩⟩

/-! ### The recheck (BR-CHECK-007 and 008) -/

/-- What is stored does not depend on what the device says: with any other outcome and any other known policy named, the
same answers give the same outcome under the same policy of the server, and the difference is marked. -/
@[rule "BR-CHECK-007"]
theorem the_device_never_changes_what_is_stored (f : Facts) (c : Claim) (r : Recheck) (h : recheck f c = .ok r)
    (said : Outcome) (named : Int) (known : 1 ≤ named ∧ named ≤ f.policies.length) :
    ∃ other, recheck f { c with outcome := some said, policy := named, acknowledged := false } = .ok other ∧
      other.result = r.result ∧ other.policy = r.policy ∧ other.device = said ∧
      (other.differs = true ↔ said ≠ r.result.outcome) := by
  have moved : recheck f { c with policy := named } = .ok r := by
    have takes := (Emp4Checklist.recheck_parts h).1
    have same : f.takes { c with policy := named } = f.takes c := by
      rw [takes]
      simp only [Facts.takes, Bool.and_eq_true, decide_eq_true_eq] at takes ⊢
      exact ⟨⟨⟨takes.1.1.1, known.1⟩, known.2⟩, takes.2⟩
    rw [← h]; unfold recheck; rw [same]
  obtain ⟨other, a, b, p, _, d, e⟩ := Emp4Checklist.a_disagreement_is_marked_and_keeps_the_run f _ r moved said
  exact ⟨other, a, b, p, d, e⟩

/-- A run that the server finds blocking is kept, whatever the device had said, and the trip that started on it is held
for review with that reason: neither is refused. -/
@[rule "BR-CHECK-008"]
theorem a_stricter_server_keeps_the_run_and_holds_the_start (f : Facts) (c : Claim) (r : Recheck)
    (h : recheck f c = .ok r) (blocks : r.result.outcome = .blocking) (said : Outcome) (run : Emp5Gate.Run)
    (is : run.blocking = decide (r.result.outcome = .blocking)) (n author asset : Nat) (at_ : Int) (required : Bool)
    (own : Emp5Gate.Counts run n .departure author asset) :
    (∃ other, recheck f { c with outcome := some said, acknowledged := false } = .ok other ∧
      other.result = r.result ∧ (other.differs = true ↔ said ≠ .blocking)) ∧
    Emp5Gate.gate required (some n) (some run) author asset at_ = .held .blocking .unavailable := by
  obtain ⟨other, a, b, _, _, _, e⟩ := Emp4Checklist.a_disagreement_is_marked_and_keeps_the_run f c r h said
  exact ⟨⟨other, a, b, by rw [e, blocks]⟩,
    (Emp5Gate.the_first_failure_is_the_reason required n run author asset at_).2.1 own (by simp [is, blocks])⟩

/-! ### One run, one start, one moment (BR-CHECK-012 and 013) -/

theorem day_links (starts : List Emp5Gate.Start) (links : List (Nat × Nat)) (trip run : Nat)
    (h : (trip, run) ∈ Emp5Gate.day starts links) : (trip, run) ∈ links ∨ ∃ s ∈ starts, s.trip = trip ∧
      ∃ r, s.stored = some r ∧ r.id = run ∧ s.named = some run ∧ r.blocking = false ∧ r.completed ≤ s.at_ ∧
        s.at_ < r.completed + r.validity * Emp5Gate.second := by
  induction starts generalizing links with
  | nil => exact .inl h
  | cons s rest ih =>
    rcases ih _ h with early | ⟨s', m, found⟩
    · simp only [Emp5Gate.start] at early
      split at early
      · rename_i r opened isRun
        rcases List.mem_cons.mp early with now | before
        · simp only [Prod.mk.injEq] at now
          obtain ⟨n, r', named, same, c, free, low, high⟩ := (Emp5Gate.only_a_valid_own_run_opens_the_gate ..).mp opened
          have eq : r = r' := by rw [isRun] at same; exact Option.some.inj same
          subst eq
          cases st : s.stored with
          | none => simp [st] at isRun
          | some q =>
            simp only [st, Option.map_some, Option.some.injEq] at isRun
            subst isRun
            exact .inr ⟨s, List.mem_cons_self, now.1.symm, q, st, now.2.symm, by rw [named, ← c.1, now.2], free, low,
              high⟩
        · exact .inl before
      · exact .inl early
    · exact .inr ⟨s', List.mem_cons_of_mem _ m, found⟩

/-- Whatever starts arrive in whatever order, a run opens one trip at most, and only a start from the instant of the run
to the end of its validity, that end already outside. -/
@[rule "BR-CHECK-012"]
theorem a_run_opens_one_trip_inside_its_validity (starts : List Emp5Gate.Start) :
    ((Emp5Gate.day starts []).map (·.2)).Nodup ∧ ∀ trip run, (trip, run) ∈ Emp5Gate.day starts [] →
      ∃ s ∈ starts, s.trip = trip ∧ ∃ r, s.stored = some r ∧ r.id = run ∧ s.named = some run ∧ r.blocking = false ∧
        r.completed ≤ s.at_ ∧ s.at_ < r.completed + r.validity * Emp5Gate.second :=
  ⟨Emp5Gate.a_run_opens_at_most_one_trip starts [] (by simp), fun trip run h =>
    (day_links starts [] trip run h).resolve_left (by simp)⟩

/-- The validity that a policy may give is from 1 to 72 hours, for every policy of the history. -/
@[rule "BR-CHECK-012"]
theorem a_validity_is_from_one_hour_to_three_days (history : List Revision) (at_ : Int) (found : Revision)
    (h : policyAt history at_ = some (some found)) : 1 * 3600 ≤ found.validity ∧ found.validity ≤ 72 * 3600 := by
  have facts := Emp3Checklist.the_last_started_policy_is_in_force history at_ _ h
  have inside := (facts.2.2 found rfl).1
  have := (facts.1 found inside).2
  omega

/-- The return run is taken with the finish whatever it found, a blocking one like the others; and from then on a
blocking one admits no start of the vehicle, whoever asks. -/
@[rule "BR-CHECK-013"]
theorem a_blocking_return_run_lets_the_trip_end_and_stops_the_next (n : Nat) (r : Emp5Gate.Run) (author asset : Nat)
    (started finished : Int) (f : MoneyFleetUse.Facts) (x : MoneyFleetUse.Fact) (run : x ∈ f.checklists)
    (starter : MoneyFleetUse.Starter) (at_ now : Int) (open_ : x.period.holds at_ = true) :
    Emp5Gate.returnLinks n (some { r with blocking := true }) author asset started finished =
      Emp5Gate.returnLinks n (some { r with blocking := false }) author asset started finished ∧
    MoneyFleetUse.decide_ f starter at_ now ≠ .admitted := by
  refine ⟨rfl, fun admitted => ?_⟩
  have := (MoneyFleetUse.an_admitted_start_has_nothing_against_it f starter at_ now admitted)
  simp_all

/-! ### The handling of a report (BR-CHECK-017) -/

/-- Every state after the acknowledgement has its written word: the action, the resolution or the reason, with at most
500 characters; only a dismissed report names the one that it repeats, and never itself. -/
@[rule "BR-CHECK-017"]
theorem every_treatment_has_its_written_word (c n : Current) (o : Command) (h : decide_ c o = .ok n) :
    (n.state = .inTreatment ∨ n.state = .resolved ∨ n.state = .dismissed →
      ∃ note, o.note = some note ∧ 1 ≤ note.length ∧ note.length ≤ 500) ∧
    (∀ d, o.duplicate = some d → n.state = .dismissed ∧ d ≠ 0 ∧ d ≠ c.report) := by
  obtain ⟨_, fit, _, _, _, rfl⟩ := decide_ok c n o h
  simp only [Command.fits, Bool.and_eq_true, decide_eq_true_eq] at fit
  obtain ⟨⟨_, note⟩, duplicate⟩ := fit
  refine ⟨fun later => ?_, fun d is => ?_⟩
  · cases said : o.note with
    | none =>
      simp only [said, decide_eq_true_eq] at note
      simp [note, Emp3Incident.Action.target] at later
    | some text =>
      simp only [said, Bool.and_eq_true, Emp3Checklist.textFits, decide_eq_true_eq, Bool.not_true, Bool.false_and,
        Bool.or_false, List.any_eq_true] at note
      obtain ⟨_, ⟨most, _⟩, ch, inside, _⟩ := note
      have : 0 < text.toList.length := List.length_pos_of_mem inside
      rw [String.length_toList] at this
      exact ⟨text, rfl, this, most⟩
  · simp only [is, Option.all_some, Bool.and_eq_true, decide_eq_true_eq] at duplicate
    exact ⟨by simp [duplicate.1.1, Emp3Incident.Action.target], duplicate.1.2, duplicate.2⟩

/-- Whatever is asked for a report, it stays the same report, of the same person, with its mark. That no command deletes
one is in the shape of the commands and not in this proof. -/
@[rule "BR-CHECK-017"]
theorem every_command_keeps_whose_report_it_is (c : Current) (orders : List Command) :
    (handle c orders).report = c.report ∧ (handle c orders).reporter = c.reporter ∧
      (handle c orders).blocks = c.blocks ∧ c.revision ≤ (handle c orders).revision := by
  induction orders generalizing c with
  | nil => simp [handle]
  | cons o rest ih =>
    simp only [handle]
    split
    · rename_i n h
      have step := Emp3Incident.a_step_only_goes_forward c n o h
      have later := ih n
      exact ⟨by rw [later.1, step.2.2.1], by rw [later.2.1, step.2.2.2.1], by rw [later.2.2.1, step.2.2.2.2],
        by have := later.2.2.2; omega⟩
    · exact ih c

/-! ### Cases for the code: a block does not end by itself (BR-CHECK-013) -/

/-- A run blocked the vehicle at the minute 0; its driver starts later, with or without a release of the run. -/
def blockCases : Array Json :=
  let day : Int := 1440
  let driver : MoneyFleetUse.Starter := ⟨1, true, 0⟩
  let blocked (stop : Option Int) : MoneyFleetUse.Facts := ⟨.active, [], [], [], [⟨1, ⟨0, stop⟩⟩], []⟩
  (([none, some day, some (30 * day)] : List (Option Int)).flatMap fun stop =>
    ([-1, 0, 1, day - 1, day, 3 * day, 30 * day - 1, 30 * day, 365 * day] : List Int).map fun at_ =>
      vector (Json.mkObj [("to", MoneyFleetUse.optional stop), ("at", toJson at_)])
        (MoneyFleetUse.decide_ (blocked stop) driver at_ at_).code).toArray

def vectors : List Vectors := [⟨"claims/return-block", ["BR-CHECK-013"], blockCases⟩]

end Abastevo.ClaimsCheck

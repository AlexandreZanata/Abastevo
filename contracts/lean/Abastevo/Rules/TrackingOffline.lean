import Abastevo.Rules.Emp0Sync
import Abastevo.Rules.Emp3Late
import Abastevo.Rules.Emp5Mission
import Abastevo.Rules.Emp5Revocation

/-! Work recorded without a connection (`docs/enterprise/offline-sync.md`, BR-OFFL-003, 004, 006 to 010, 012, 013, 015,
016 and 018). Most of it rests on models that were written for the rules of the contract, whose cases are replayed where
they were made; the limits of a delivery are a model of this file. -/

namespace Abastevo.TrackingOffline

open Lean (Json toJson)

/-! ### One piece of work -/

section Work
open Emp0Sync

/-- What was recorded for one company, by one member, on one phone cannot come back as the work of another company, of
another member or of another phone: the server takes it for a misuse of the identifier. -/
@[rule "BR-OFFL-003"]
theorem the_context_of_a_work_cannot_be_changed (o : Operation) (company membership enrolment : Nat)
    (moved : company ≠ o.company ∨ membership ≠ o.membership ∨ enrolment ≠ o.enrolment) :
    same o { o with company, membership, enrolment } = "reused" := by
  by_cases s : same o { o with company, membership, enrolment } = "same"
  · obtain ⟨_, _, _, a, b, c, _⟩ := a_repeat_is_the_same_work_in_the_same_company _ _ s
    simp only at a b c
    rcases moved with x | x | x
    · exact absurd a.symm x
    · exact absurd b.symm x
    · exact absurd c.symm x
  · unfold same at s ⊢
    simp only [ne_eq, not_true_eq_false, ite_false] at s ⊢
    split
    · rename_i all; simp [all] at s
    · rfl

/-- One identifier is one piece of work: sent again it is recognised, and with any other content it is refused as
reused. The phone ends its wait only by a final answer to this identifier with this content. -/
@[rule "BR-OFFL-004"]
theorem one_identifier_is_one_piece_of_work (a b : Operation) (one : a.id = b.id) (r : Reply) :
    same a a = "same" ∧ (same a b = "same" ∨ same a b = "reused") ∧
      (a.payload ≠ b.payload ∨ a.entity ≠ b.entity ∨ a.revision ≠ b.revision ∨ a.occurred ≠ b.occurred →
        same a b = "reused") ∧
      (r.read = .ok true → r.sameOperation = true ∧ r.sameDigest = true) := by
  have two : same a b = "same" ∨ same a b = "reused" := by
    unfold same; simp only [one, ne_eq, not_true_eq_false, ite_false]; split <;> simp
  refine ⟨the_same_work_sent_again_is_recognised a a.depends a.soft a.files (by simp) (by simp) (by simp), two,
    fun other => two.resolve_left fun s => ?_, fun h => ?_⟩
  · unfold same at s
    simp only [one, ne_eq, not_true_eq_false, ite_false] at s
    split at s
    · rename_i all
      have rest := all.1
      simp only [Operation.rest, Operation.mk.injEq] at rest
      rcases other with x | x | x | x <;> simp_all
    · simp at s
  · have := only_an_answer_about_this_work_ends_the_wait r h
    exact ⟨this.1, this.2.1⟩

/-- A conflict with the business is never the reason of a refusal: a final answer that names one keeps the work, says
that it waits for a person and says where. -/
@[rule "BR-OFFL-006"]
theorem a_conflict_keeps_the_work_for_a_person (r : Reply) (final : Bool) (h : r.read = .ok final)
    (conflict : r.reason ∈ reviewReasons) : r.result = "ACCEPTED_FOR_REVIEW" ∧ final = true ∧ r.review = .good := by
  have facts := a_refusal_has_a_reason_and_no_effect r final h
  have apart : ∀ reason ∈ reviewReasons, reason ≠ "" ∧ reason ∉ refusalReasons ∧ reason ∉ waitReasons := by decide
  obtain ⟨some_, refusal, wait⟩ := apart _ conflict
  unfold Reply.read at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · rename_i made
    simp only [Except.ok.injEq] at h
    simp only [Reply.wellMade, Bool.and_eq_true] at made
    have branch := made.2
    split at branch
    · rename_i is; exact absurd (facts.2.2 is).1 some_
    split at branch
    · rename_i is; exact ⟨is, by rw [← h, is]; decide, (facts.2.1 is).1⟩
    split at branch
    · rename_i is; exact absurd (facts.1 is).2 refusal
    split at branch
    · simp only [Bool.and_eq_true, List.contains_iff_mem] at branch
      exact absurd branch.1.1.1 wait
    · simp at branch
  · simp at h

end Work

/-! ### Two times and one authority -/

section Late
open Emp3Late

/-- Work from before the end of an access is refused for one reason only: the time to send it is over. -/
@[rule "BR-OFFL-006"]
theorem earlier_work_is_refused_only_after_the_window (e : Evidence) (declared received : Nat) (claimed : Option Nat)
    (fits : e.fits received) (before : declared < e.endedAt) :
    ∃ d, late e (some declared) claimed received = some d ∧
      answer e d = if e.endedAt + e.days.toNat * 86400 < received then ("REJECTED", "INTAKE_WINDOW_CLOSED")
        else ("ACCEPTED_FOR_REVIEW", "ACCESS_ENDED_BEFORE_RECEIPT") := by
  obtain ⟨d, is, closed, holds⟩ :=
    late_work_waits_only_inside_the_window_and_from_before_the_end e declared received claimed fits
  refine ⟨d, is, ?_⟩
  by_cases past : e.endedAt + e.days.toNat * 86400 < received
  · rw [ite_eq_left past, closed.mpr past]; rfl
  · rw [ite_eq_right past]
    have := holds.mpr ⟨by omega, .inr before⟩
    cases d <;> simp_all [Late.holds, answer]

/-- The time that the phone declares moves no limit: whether the window is closed, and whether the plan lets the work
apply, are the same for every declared time. -/
@[rule "BR-OFFL-008"]
theorem the_declared_time_moves_no_limit (e : Evidence) (p : Plan) (claimed : Option Nat) (one other received : Nat) :
    (late e (some one) claimed received = some .closed ↔ late e (some other) claimed received = some .closed) ∧
      (plan p (some one) received = some .apply ↔ plan p (some other) received = some .apply) := by
  constructor
  · by_cases same : late e (some one) claimed received = late e (some other) claimed received
    · rw [same]
    · rcases the_device_clock_only_asks_for_a_look e one other received claimed same with ⟨a, b⟩ | ⟨a, b⟩ <;>
        simp [a, b]
  · have all : ∀ one other, plan p (some one) received = some .apply → plan p (some other) received = some .apply := by
      intro one other h
      unfold plan at h ⊢
      cases s : p.state <;> cases c : p.changedAt <;> simp only [s, c] at h ⊢ <;> repeat' split at h
      all_goals simp_all
    exact ⟨all one other, all other one⟩

/-- After a right ended, no work is accepted without a person, not even work that the phone dates before the end; and
after a part of the product was turned off, none applies. -/
@[rule "BR-OFFL-009"]
theorem no_work_is_accepted_alone_after_a_right_ended (e : Evidence) (p : Plan) (claimed : Option Nat)
    (declared received : Nat) :
    (∀ d, late e (some declared) claimed received = some d → (answer e d).1 ≠ "ACCEPTED" ∧
      (declared < e.endedAt → d = .closed ∨ (answer e d).1 = "ACCEPTED_FOR_REVIEW")) ∧
      (p.state = .disabled → plan p (some declared) received ≠ some .apply) := by
  constructor
  · intro d h
    refine ⟨by cases d <;> simp [answer], fun before => ?_⟩
    cases d with
    | closed => exact .inl rfl
    | holdClaim | holdDeclared => exact .inr rfl
    | ended =>
      unfold late at h
      split at h
      · simp at h
      · simp only at h
        repeat' split at h
        all_goals simp_all
  · intro off h
    unfold plan at h
    cases c : p.changedAt <;> simp only [off, c] at h
    · simp at h
    · repeat' split at h
      all_goals simp_all

end Late

/-! ### The queue of the phone -/

section Queue
open Emp1Queue

/-- What an operation declares that it needs leaves the phone before it, as long as the phone still has it. -/
@[rule "BR-OFFL-007"]
theorem what_a_work_needs_is_sent_first (q : Queue) (unique : (ids q).Nodup) (o needed : Op) (ho : o ∈ q)
    (hn : needed ∈ q) (other : needed.id ≠ o.id) (needs : needed.id ∈ o.depends) (before after : List Nat)
    (sent : order q = before ++ o.id :: after) : needed.id ∈ before := by
  refine a_parent_goes_before_its_child q unique before after o ho sent needed.id ?_
  have known : needed.id ∈ ids q := List.mem_map.mpr ⟨needed, hn, rfl⟩
  simp only [parents, List.mem_filter, List.mem_append]
  exact ⟨.inl needs, by simp [other, known]⟩

/-- A record says "accepted" only after the company accepted it, at once or by a review, and "needs review" only while
the review is open. A refused one stays in sight until the person hides it. -/
@[rule "BR-OFFL-010"]
theorem a_record_shows_what_the_company_said (i : Item) (sending : Bool) (h : i.valid = true) :
    (i.status sending = .accepted ↔ i.answer = some .accepted ∨ i.decision = some true) ∧
      (i.status sending = .needsReview ↔ i.answer = some .review ∧ i.decision = none) ∧
      (i.status sending = .saved ∨ i.status sending = .sending ↔ i.answer = none) ∧
      (i.status sending = .rejected → (i.pending = true ↔ i.hidden = false)) := by
  rcases i with ⟨_ | _ | _ | _, _, _ | _ | _, _, _ | _, _⟩ <;> cases sending <;>
    simp_all [Item.valid, Item.refused, Item.status, Item.pending]

/-- Work without an answer is never thrown away by the phone itself: no number of failures ends the attempts, it can not
be hidden, and when an access only ended the records are erased with such work inside only after the company closed the
time to send. -/
@[rule "BR-OFFL-013"]
theorem work_without_an_answer_is_never_thrown_away (failures : Nat) (some_ : 1 ≤ failures) (i : Item)
    (h : i.valid = true) (waits : i.answer = none) (l : List Emp5Revocation.Entry) (inside : none ∈ l) :
    (∃ wait, delay base cap failures 0 none = some wait ∧ wait ≤ cap) ∧ i.pending = true ∧
      (Emp5Revocation.decide_ .ended l = .erase → some .window ∈ l) := by
  refine ⟨?_, ?_, fun erase => ?_⟩
  · have := the_wait_doubles_up_to_six_hours_and_never_gives_up failures 0 some_
    obtain ⟨wait, is, _, most⟩ := this.1 (Nat.zero_le _)
    exact ⟨wait, is, Nat.le_trans most this.2.2.1⟩
  · rcases i with ⟨_ | _ | _ | _, _, _ | _ | _, _, _ | _, _⟩ <;>
      simp_all [Item.valid, Item.refused, Item.status, Item.pending]
  · rcases (Emp5Revocation.nothing_that_waits_is_thrown_away .ended l).mp erase with x | x | x
    · exact absurd rfl x
    · exact absurd rfl (x none inside)
    · exact x

/-- An operation can be accepted before its files arrive: the record then counts as accepted, stays in the pending list
and counts exactly the files whose delivery nobody confirmed. -/
@[rule "BR-OFFL-015"]
theorem an_operation_is_accepted_before_its_files (files : Nat) :
    let i : Item := { answer := some .accepted, files }
    (totals [i]).accepted = 1 ∧ (totals [i]).unconfirmed = files ∧ ((totals [i]).pending = 1 ↔ 0 < files) := by
  cases files <;> simp [totals, Item.status, Item.pending]

end Queue

/-- A lost phone and a member who left are not the same: while work waits and the company still takes it, the phone of
the member who left goes on delivering, and a lost one erases at once and never says that it can still deliver. -/
@[rule "BR-OFFL-012"]
theorem a_lost_phone_delivers_nothing_and_a_member_who_left_does (l : List Emp5Revocation.Entry) (verified : Bool)
    (waits : none ∈ l) (open_ : some .window ∉ l) :
    Emp5Revocation.decide_ .ended l = .deliver ∧ Emp5Revocation.shown .ended l false = some .intakeOnly ∧
      Emp5Revocation.decide_ .lost l = .erase ∧ Emp5Revocation.shown .lost l verified ≠ some .intakeOnly := by
  have stays : Emp5Revocation.decide_ .ended l = .deliver := by
    cases d : Emp5Revocation.decide_ .ended l with
    | deliver => rfl
    | erase =>
      rcases (Emp5Revocation.nothing_that_waits_is_thrown_away .ended l).mp d with x | x | x
      · exact absurd rfl x
      · exact absurd rfl (x none waits)
      · exact absurd x open_
  refine ⟨stays, by simp [Emp5Revocation.shown, stays], rfl, ?_⟩
  cases verified <;> simp [Emp5Revocation.shown, Emp5Revocation.decide_]

/-! ### The age of a copy -/

/-- A copy without a warning is less than a day old. A copy of unknown age is labelled, and while the phone stays on,
to change its clock neither hides nor invents the age. -/
@[rule "BR-OFFL-016"]
theorem an_old_copy_says_so_whatever_the_clock_of_the_phone_says (received now : Emp5Mission.Clock) (wall : Int) :
    (Emp5Mission.stale received now = false → ∃ a, Emp5Mission.age received now = some a ∧ 0 ≤ a ∧ a < 86400000) ∧
      (Emp5Mission.age received now = none → Emp5Mission.stale received now = true) ∧
      (now.boot = received.boot →
        Emp5Mission.age received { now with wall } = Emp5Mission.age received now) := by
  refine ⟨(Emp5Mission.a_copy_without_a_warning_is_of_today received now).1, fun none_ => ?_, fun same => ?_⟩
  · simp [Emp5Mission.stale, none_]
  · simp [Emp5Mission.age, same]

/-! ### The limits of one delivery -/

/-- What the operator configured: operations of a body, bytes of a body, bytes of an operation, and levels. -/
structure Bounds where
  operations : Int := 50
  body : Int := 65536
  operation : Int := 8192
  depth : Int := 64

/-- `protocol.NewLimits`. -/
def Bounds.valid (b : Bounds) : Bool :=
  !(decide (b.operations < 1) || decide (50 < b.operations) || decide (b.body < 1) || decide (65536 < b.body) ||
    decide (b.operation < 1) || decide (8192 < b.operation) || decide (b.body < b.operation) || decide (b.depth < 4) ||
    decide (64 < b.depth))

/-- `ParseBatch` and `Preflight`: one body of `length` bytes with operations of these sizes. -/
def take (b : Bounds) (length : Nat) (sizes : List Nat) : String :=
  if !b.valid then "CONFIGURATION"
  else if b.body < length then "LIMIT"
  else if b.operations < sizes.length then "LIMIT"
  else if sizes.any (fun s => decide (b.operation < s)) then "LIMIT"
  else "TAKEN"

/-- No configuration widens the limits: whatever was configured, a body that is taken has at most 50 operations and
64 KiB, and no operation above 8 KiB. -/
@[rule "BR-OFFL-018"]
theorem no_configuration_widens_the_limits (b : Bounds) (length : Nat) (sizes : List Nat)
    (h : take b length sizes = "TAKEN") : sizes.length ≤ 50 ∧ length ≤ 65536 ∧ ∀ s ∈ sizes, s ≤ 8192 := by
  unfold take at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · simp at h
  · rename_i valid body count large
    have valid : b.valid = true := by simpa using valid
    simp only [Bounds.valid, Bool.not_eq_true', Bool.or_eq_false_iff, decide_eq_false_iff_not] at valid
    simp only [List.any_eq_true, decide_eq_true_eq, not_exists, not_and] at large
    refine ⟨by omega, by omega, fun s m => ?_⟩
    have := large s m
    omega

/-- Without another configuration, those limits are the only ones: a body that keeps to them is taken. -/
@[rule "BR-OFFL-018"]
theorem a_body_within_the_limits_is_taken (length : Nat) (sizes : List Nat) (count : sizes.length ≤ 50)
    (body : length ≤ 65536) (small : ∀ s ∈ sizes, s ≤ 8192) : take {} length sizes = "TAKEN" := by
  have valid : ({} : Bounds).valid = true := by decide
  have none_ : ¬sizes.any (fun s => decide ((8192 : Int) < s)) = true := by
    simp only [List.any_eq_true, decide_eq_true_eq, not_exists, not_and]
    intro s m; have := small s m; omega
  unfold take
  rw [ite_eq_right (by simp [valid]), ite_eq_right (by simp only; omega), ite_eq_right (by simp only; omega),
    ite_eq_right none_]

/-! ### Cases for the code -/

/-- `count` operations of `size` bytes, the last one of `last`, in a body of `length` bytes. -/
def limitCase (b : Bounds) (count size last length : Nat) : Json :=
  vector (Json.mkObj [("operations", toJson b.operations), ("body", toJson b.body), ("operation", toJson b.operation),
      ("depth", toJson b.depth), ("count", count), ("size", size), ("last", last), ("length", length)])
    (take b length (List.replicate (count - 1) size ++ if count = 0 then [] else [last]))

def limitCases : Array Json := Id.run do
  let mut out := #[]
  for count in [0, 1, 2, 49, 50, 51] do
    for length in [64000, 65535, 65536, 65537] do out := out.push (limitCase {} count 1200 1200 length)
  for count in [1, 3] do
    for last in [8191, 8192, 8193] do out := out.push (limitCase {} count 1200 last 30000)
  -- A smaller configuration is obeyed, a wider one is refused.
  for (b : Bounds) in [{ operations := 2 }, { body := 20000 }, { operation := 4000 },
      { operations := 1, body := 8192 }] do
    for count in [1, 2, 3] do
      for last in [1200, 4000, 4001] do
        for length in [12000, 20000, 20001] do out := out.push (limitCase b count 1200 last length)
  for (b : Bounds) in [{ operations := 0 }, { operations := 51 }, { operations := -1 }, { body := 0 },
      { body := 65537 }, { operation := 0 }, { operation := 8193 }, { body := 8191 }, { body := 8192 }, { depth := 3 },
      { depth := 4 }, { depth := 65 }] do
    out := out.push (limitCase b 0 1200 1200 500)
  return out

def vectors : List Vectors := [⟨"tracking/batch-limits", ["BR-OFFL-018"], limitCases⟩]

end Abastevo.TrackingOffline

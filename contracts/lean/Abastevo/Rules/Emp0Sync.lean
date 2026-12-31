import Abastevo.Rules.MoneyFleetLife

/-! Work sent by a phone, and the names of the machines of a company
(`docs/enterprise/contract.md`, B-BR-EMP-97 to 99). -/

namespace Abastevo.Emp0Sync

open Lean

/-! ### The sealed operation -/

/-- What a phone seals when somebody works without a connection. Numbers stand for identifiers and texts. -/
structure Operation where
  id : Nat := 1
  owner : Nat := 1
  origin : Nat := 1
  company : Nat := 1
  membership : Nat := 1
  enrolment : Nat := 1
  kind : Nat := 1
  schema : Nat := 1
  entity : Nat := 1
  revision : Option Nat := some 9
  occurred : Nat := 1
  zone : Nat := 1
  offset : Int := -14400
  depends : List Nat := [2, 3]
  soft : List Nat := [4, 5]
  files : List Nat := [6, 7]
  payload : Nat := 1
  deriving DecidableEq, Repr

/-- The same members, whatever the order is. A repeated one was refused before. -/
def together (a b : List Nat) : Bool := a.all b.contains && b.all a.contains

/-- Everything except the three lists. -/
def Operation.rest (o : Operation) : Operation := { o with depends := [], soft := [], files := [] }

/-- `SameIntent`: another operation, the same one again, or an identifier that was used for something else. The digest
is taken as what it stands for, all the content with its lists in one order. -/
def same (a b : Operation) : String :=
  if a.id ≠ b.id then "another"
  else if a.rest = b.rest ∧ together a.depends b.depends = true ∧ together a.soft b.soft = true
      ∧ together a.files b.files = true then "same"
  else "reused"

theorem together_iff (a b : List Nat) : together a b = true ↔ ∀ x, x ∈ a ↔ x ∈ b := by
  simp only [together, Bool.and_eq_true, List.all_eq_true, List.contains_iff_mem]
  exact ⟨fun h x => ⟨h.1 x, h.2 x⟩, fun h => ⟨fun x m => (h x).mp m, fun x m => (h x).mpr m⟩⟩

/-- A repeat is accepted only when it is the same work, of the same person, on the same server and in the same company.
Nothing that somebody did for one company can come back as work for another one. -/
@[rule "B-BR-EMP-98"]
theorem a_repeat_is_the_same_work_in_the_same_company (a b : Operation) (h : same a b = "same") :
    a.id = b.id ∧ a.owner = b.owner ∧ a.origin = b.origin ∧ a.company = b.company ∧ a.membership = b.membership
      ∧ a.enrolment = b.enrolment ∧ a.payload = b.payload ∧ a.occurred = b.occurred ∧ a.revision = b.revision
      ∧ (∀ x, x ∈ a.depends ↔ x ∈ b.depends) ∧ (∀ x, x ∈ a.files ↔ x ∈ b.files) := by
  unfold same at h
  split at h
  · simp at h
  split at h
  · rename_i one all
    obtain ⟨rest, d, _, f⟩ := all
    simp only [Operation.rest, Operation.mk.injEq] at rest
    exact ⟨by simpa using one, rest.2.1, rest.2.2.1, rest.2.2.2.1, rest.2.2.2.2.1, rest.2.2.2.2.2.1,
      rest.2.2.2.2.2.2.2.2.2.2.2.2.2.2.2.2, rest.2.2.2.2.2.2.2.2.2.2.1, rest.2.2.2.2.2.2.2.2.2.1,
      (together_iff _ _).mp d, (together_iff _ _).mp f⟩
  · simp at h

/-- Sending the same work again is always recognised, also when the phone lists its parts in another order. -/
@[rule "B-BR-EMP-98"]
theorem the_same_work_sent_again_is_recognised (a : Operation) (depends soft files : List Nat)
    (d : ∀ x, x ∈ a.depends ↔ x ∈ depends) (s : ∀ x, x ∈ a.soft ↔ x ∈ soft) (f : ∀ x, x ∈ a.files ↔ x ∈ files) :
    same a { a with depends, soft, files } = "same" := by
  simp [same, Operation.rest, (together_iff _ _).mpr d, (together_iff _ _).mpr s, (together_iff _ _).mpr f]

/-! ### The answer of the server -/

/-- A text field of an answer: nothing, one that can be used, or one that cannot. -/
inductive Field | absent | good | bad
  deriving DecidableEq, Repr

namespace Field
def all : List Field := [.absent, .good, .bad]
def code : Field → String | absent => "ABSENT" | good => "GOOD" | bad => "BAD"
end Field

structure Reply where
  result : String := "ACCEPTED"
  reason : String := ""
  /-- The version of the record after the work. -/
  revision : Option Int := none
  received : Field := .good
  review : Field := .absent
  /-- How many times the warning about the clock is there. -/
  warnings : Nat := 0
  sameOperation : Bool := true
  sameDigest : Bool := true
  deriving DecidableEq, Repr

def reviewReasons : List String := ["ORPHAN_REFERENCE", "ACCESS_ENDED_BEFORE_RECEIPT", "PERMISSION_CHANGED",
  "ASSET_UNAVAILABLE", "ASSET_BUSY", "TRIP_ALREADY_CLOSED", "PERIOD_LOCKED", "STALE_REVISION", "ORG_SUSPENDED_GRACE",
  "PLAN_CHANGED"]
def refusalReasons : List String := ["OPERATION_ID_REUSED", "MALFORMED", "DEVICE_REVOKED", "MEMBERSHIP_ENDED",
  "INTAKE_WINDOW_CLOSED", "FORBIDDEN", "ORG_SUSPENDED"]
def waitReasons : List String := ["DEPENDENCY_PENDING", "UNAVAILABLE"]

def Reply.wellMade (r : Reply) : Bool :=
  decide (∀ n, r.revision = some n → 0 < n) && r.review != .bad && decide (r.warnings ≤ 1) &&
    (if r.result = "ACCEPTED" then r.reason == "" && r.review == .absent && r.revision.isSome && r.received == .good
     else if r.result = "ACCEPTED_FOR_REVIEW" then
       reviewReasons.contains r.reason && r.review == .good && r.received == .good
     else if r.result = "REJECTED" then
       refusalReasons.contains r.reason && r.review == .absent && r.revision.isNone && r.received == .good
     else if r.result = "RETRY" then
       waitReasons.contains r.reason && r.review == .absent && r.revision.isNone && r.received == .absent
     else false)

/-- `NewAcknowledgement` and `ParseAcknowledgement`: a refusal, or whether the answer is final. -/
def Reply.read (r : Reply) : Except String Bool :=
  if r.sameOperation = false then .error "binding"
  else if r.sameDigest = false then .error "digest"
  else if r.wellMade then .ok (r.result != "RETRY") else .error "invalid"

/-- Only an answer about this very work ends the wait of the phone. The answer to something else never does. -/
@[rule "B-BR-EMP-99"]
theorem only_an_answer_about_this_work_ends_the_wait (r : Reply) (h : r.read = .ok true) :
    r.sameOperation = true ∧ r.sameDigest = true ∧ r.received = .good ∧ r.result ≠ "RETRY" := by
  unfold Reply.read at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · rename_i one two made
    simp only [Except.ok.injEq, bne_iff_ne] at h
    refine ⟨by simpa using one, by simpa using two, ?_, h⟩
    simp only [Reply.wellMade, Bool.and_eq_true] at made
    have branch := made.2
    split at branch
    · simp only [Bool.and_eq_true, beq_iff_eq] at branch; exact branch.2
    split at branch
    · simp only [Bool.and_eq_true, beq_iff_eq] at branch; exact branch.2
    split at branch
    · simp only [Bool.and_eq_true, beq_iff_eq] at branch; exact branch.2
    · simp at branch
  · simp at h

/-- "Try again" promises nothing: it has no version, no receipt and no review, so nobody can take it for an effect. -/
@[rule "B-BR-EMP-99"]
theorem try_again_promises_nothing (r : Reply) (h : r.read = .ok false) :
    r.result = "RETRY" ∧ r.revision = none ∧ r.received = .absent ∧ r.review = .absent := by
  unfold Reply.read at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · rename_i made
    simp only [Except.ok.injEq, bne_eq_false_iff_eq] at h
    simp only [Reply.wellMade, h, Bool.and_eq_true] at made
    have branch := made.2
    simp only [show ("RETRY" = "ACCEPTED") = False from by decide,
      show ("RETRY" = "ACCEPTED_FOR_REVIEW") = False from by decide,
      show ("RETRY" = "REJECTED") = False from by decide, ↓reduceIte, Bool.and_eq_true, beq_iff_eq,
      Option.isNone_iff_eq_none] at branch
    exact ⟨h, branch.1.2, branch.2, branch.1.1.2⟩
  · simp at h

/-- A refused work changed nothing, and work that waits for a person says where. -/
@[rule "B-BR-EMP-99"]
theorem a_refusal_has_a_reason_and_no_effect (r : Reply) (final : Bool) (h : r.read = .ok final) :
    (r.result = "REJECTED" → r.revision = none ∧ r.reason ∈ refusalReasons)
      ∧ (r.result = "ACCEPTED_FOR_REVIEW" → r.review = .good ∧ r.reason ∈ reviewReasons)
      ∧ (r.result = "ACCEPTED" → r.reason = "" ∧ ∃ n, r.revision = some n ∧ 0 < n) := by
  unfold Reply.read at h
  split at h
  · simp at h
  split at h
  · simp at h
  split at h
  · rename_i made
    simp only [Reply.wellMade, Bool.and_eq_true, decide_eq_true_eq] at made
    obtain ⟨⟨⟨positive, _⟩, _⟩, branch⟩ := made
    refine ⟨fun is => ?_, fun is => ?_, fun is => ?_⟩
    · simp only [is, show ("REJECTED" = "ACCEPTED") = False from by decide,
        show ("REJECTED" = "ACCEPTED_FOR_REVIEW") = False from by decide, ↓reduceIte, Bool.and_eq_true,
        Option.isNone_iff_eq_none, List.contains_iff_mem] at branch
      exact ⟨branch.1.2, branch.1.1.1⟩
    · simp only [is, show ("ACCEPTED_FOR_REVIEW" = "ACCEPTED") = False from by decide, ↓reduceIte, Bool.and_eq_true,
        beq_iff_eq, List.contains_iff_mem] at branch
      exact ⟨branch.1.2, branch.1.1⟩
    · simp only [is, ↓reduceIte, Bool.and_eq_true, beq_iff_eq, Option.isSome_iff_exists] at branch
      obtain ⟨n, has⟩ := branch.1.2
      exact ⟨branch.1.1.1, n, has, positive n has⟩
  · simp at h

/-! ### The names of a machine -/

/-- A plate in small letters, with a space or a hyphen anywhere, is the same plate for the phone and for the server;
and what was compared reads as itself, so a second reading never makes a second machine. -/
@[rule "B-BR-EMP-97"]
theorem one_machine_has_one_key (plate : Bool) (raw out : List Nat) (h : MoneyFleetLife.key plate raw = some out) :
    MoneyFleetLife.key plate (raw.map MoneyFleetLife.flip) = some out ∧ MoneyFleetLife.key plate out = some out
      ∧ (plate = true → out.length = 7) ∧ out ≠ [] := by
  refine ⟨by rw [MoneyFleetLife.the_case_of_the_letters_does_not_matter]; exact h,
    MoneyFleetLife.a_key_is_its_own_key plate raw out h, ?_, ?_⟩
  · intro is
    subst is
    simp only [MoneyFleetLife.key] at h
    split at h
    · simp at h
    · rename_i good
      simp only [Option.some.injEq] at h
      simp only [Bool.not_true, Bool.false_and, Bool.true_and, Bool.false_or, Bool.or_eq_true, not_or,
        bne_iff_ne, Decidable.not_not] at good
      rw [← h]
      exact good.2.1
  · simp only [MoneyFleetLife.key] at h
    split at h
    · simp at h
    · rename_i good
      simp only [Option.some.injEq] at h
      simp only [Bool.or_eq_true, not_or, List.isEmpty_iff] at good
      rw [← h]
      exact good.1.2

/-- A tank measures all its products in one unit and holds at most one million of it. -/
@[rule "B-BR-EMP-97"]
theorem a_tank_has_one_unit_and_a_limit (capacity : Nat) (codes : List String) (t : MoneyFleetLife.Tank)
    (h : MoneyFleetLife.tank capacity codes = some t) :
    1 ≤ t.capacity ∧ t.capacity ≤ 1000000000 ∧ ∀ p ∈ t.products, MoneyFleetLife.unitOf p = some t.unit := by
  have facts := MoneyFleetLife.the_products_of_a_tank_share_its_unit capacity codes t h
  refine ⟨facts.1, ?_, facts.2.2.2⟩
  simp only [MoneyFleetLife.tank] at h
  split at h
  · simp at h
  split at h
  · rename_i good
    simp only [Option.some.injEq] at h
    rw [← h]
    exact good.2.1
  · simp at h

/-! ### Cases -/

def optional (value : Option Nat) : Json := match value with | none => .null | some n => toJson n
def numbers (list : List Nat) : Json := Json.arr (list.map (toJson ·)).toArray

def Operation.json (o : Operation) : Json := Json.mkObj [("id", o.id), ("owner", o.owner), ("origin", o.origin),
  ("company", o.company), ("membership", o.membership), ("enrolment", o.enrolment), ("kind", o.kind),
  ("schema", o.schema), ("entity", o.entity), ("revision", optional o.revision), ("occurred", o.occurred),
  ("zone", o.zone), ("offset", toJson o.offset), ("depends", numbers o.depends), ("soft", numbers o.soft),
  ("files", numbers o.files), ("payload", o.payload)]

def sameCases : Array Json :=
  let base : Operation := {}
  let others : List Operation := [base, { base with id := 11 }, { base with owner := 2 }, { base with origin := 2 },
    { base with company := 2 }, { base with membership := 2 }, { base with enrolment := 2 }, { base with kind := 2 },
    { base with schema := 2 }, { base with entity := 2 }, { base with revision := none },
    { base with revision := some 10 }, { base with occurred := 2 }, { base with zone := 2 },
    { base with offset := 0 }, { base with offset := -14399 },
    { base with depends := [3, 2] }, { base with depends := [2] }, { base with depends := [] },
    { base with depends := [2, 4] }, { base with soft := [5, 4] }, { base with soft := [4] },
    { base with soft := [4, 5, 6] }, { base with files := [7, 6] }, { base with files := [6] },
    { base with files := [6, 8] }, { base with payload := 2 }, { base with id := 11, payload := 2 },
    { base with depends := [3, 2], soft := [5, 4], files := [7, 6] }, { base with company := 2, membership := 2 }]
  (others.map fun other =>
    vector (Json.mkObj [("first", base.json), ("second", other.json)]) (same base other)).toArray

def replyCases : Array Json := Id.run do
  let mut out := #[]
  let add (r : Reply) : Json :=
    vector (Json.mkObj [("result", r.result), ("reason", r.reason),
      ("revision", match r.revision with | none => .null | some n => toJson n), ("received", r.received.code),
      ("review", r.review.code), ("warnings", r.warnings), ("sameOperation", r.sameOperation),
      ("sameDigest", r.sameDigest)])
      (match r.read with
        | .ok final => Json.mkObj [("refusal", ""), ("final", final)]
        | .error e => Json.mkObj [("refusal", e), ("final", false)])
  let whole : List Reply := [{ revision := some 10 },
    { result := "ACCEPTED_FOR_REVIEW", reason := "ORPHAN_REFERENCE", review := .good },
    { result := "REJECTED", reason := "FORBIDDEN" },
    { result := "RETRY", reason := "UNAVAILABLE", received := .absent }]
  for r in whole do
    for received in Field.all do
      for review in Field.all do
        for revision in ([none, some 10] : List (Option Int)) do
          out := out.push (add { r with received, review, revision })
    for reason in [""] ++ reviewReasons ++ refusalReasons ++ waitReasons ++ ["ANOTHER"] do
      out := out.push (add { r with reason })
    for r in [{ r with warnings := 1 }, { r with warnings := 2 }, { r with revision := some 0 },
        { r with revision := some (-1) }, { r with revision := some 1 }, { r with sameOperation := false },
        { r with sameDigest := false }, { r with sameOperation := false, sameDigest := false },
        { r with result := "" }, { r with result := "accepted" }, { r with result := "DONE" }] do
      out := out.push (add r)
  return out

def vectors : List Vectors :=
  [⟨"emp0/same-operation", ["B-BR-EMP-98"], sameCases⟩, ⟨"emp0/server-answer", ["B-BR-EMP-99"], replyCases⟩]

end Abastevo.Emp0Sync

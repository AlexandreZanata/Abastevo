import Abastevo.Kernel.Contract

/-! What one reply of an authority decides about a submitted document
(`docs/enterprise/fiscal/journal-outcomes.md`, `nfce-journal.md`, `nfe-events.md`, `event-journal.md`,
`dps-recovery.md`, `nfse-integration.md`). Model of `Batch55.Refused` and `Observe55`, of `EventBatch` and
`ObserveEvent`, and of `reply.definitive`. The XML, the signature and the independent policy are outside: a case
says only what they answered. -/

namespace Abastevo.Fis2Reply

open Lean

/-- What the journal does with a reply that is not a registration. -/
inductive Outcome
  | matched | rejected
  /-- Uncertain, with the sealed reply as evidence. -/
  | kept
  /-- Uncertain, and nothing of the reply stays. -/
  | dropped
  deriving DecidableEq, Repr

/-! ### Refusals of an invoice -/

/-- The closed list. Each code judges only the submitted document. -/
def judged : List Nat := [207, 209, 213, 228, 297, 298, 502, 503, 564, 703, 778]

/-- The rule on an old date of issue is written for model 55 alone. -/
def definitive (retail : Bool) (code : Nat) : Bool := judged.contains code && !(retail && code == 228)

inductive Digest | absent | same | other
  deriving DecidableEq, Repr

structure Reply where
  retail : Bool
  /-- The reply came from a consultation, not from the submission. -/
  lookup : Bool
  /-- The status of the whole lot. -/
  lot : Nat
  /-- The reply names one document. -/
  document : Bool
  code : Nat
  /-- The access key is ours. -/
  key : Bool
  digest : Digest
  /-- A protocol number means that the authority stored the document. -/
  protocol : Bool
  restricted : Bool
  approved : Bool
  deriving DecidableEq, Repr

def Reply.refuses (r : Reply) : Bool :=
  !r.lookup && r.document && r.key && r.digest != .other && !r.protocol && r.restricted && r.lot == 104 &&
    definitive r.retail r.code && r.approved

/-- The reply answers this document and this operation. A refused lot names no document. -/
def Reply.ours (r : Reply) : Bool := r.restricted && (r.key || !r.lookup && !r.document)

def invoice (r : Reply) : Outcome := if r.refuses then .rejected else if r.ours then .kept else .dropped

/-- An attempt ends as rejected only with the whole proof. -/
@[rule "B-BR-FIS-121"]
theorem rejection_needs_the_whole_proof (r : Reply) (h : invoice r = .rejected) :
    r.lookup = false ∧ r.document = true ∧ r.key = true ∧ r.digest ≠ .other ∧ r.protocol = false ∧ r.lot = 104 ∧
      r.approved = true ∧ r.code ∈ judged := by
  unfold invoice at h
  split at h
  · rename_i k
    simp only [Reply.refuses, definitive, Bool.and_eq_true, Bool.not_eq_true', bne_iff_ne, beq_iff_eq,
      List.contains_iff_mem] at k
    obtain ⟨⟨⟨⟨⟨⟨⟨⟨a, b⟩, c⟩, d⟩, e⟩, _⟩, f⟩, g, _⟩, i⟩ := k
    exact ⟨a, b, c, d, e, f, i, g⟩
  · split at h <;> cases h

/-- Duplicates, denials, voided numbers and states of the service never end an attempt. -/
@[rule "B-BR-FIS-121"]
theorem earlier_use_never_rejects (r : Reply)
    (h : r.code ∈ [100, 108, 109, 110, 204, 205, 206, 215, 217, 218, 225, 301, 302, 539, 562, 656, 999]) :
    invoice r ≠ .rejected := by
  intro k
  have m := (rejection_needs_the_whole_proof r k).2.2.2.2.2.2.2
  have : ∀ c ∈ [100, 108, 109, 110, 204, 205, 206, 215, 217, 218, 225, 301, 302, 539, 562, 656, 999],
      c ∉ judged := by decide
  exact this _ h m

/-- A consumer invoice answered with 228 stays uncertain, and with any other code the two models agree. -/
@[rule "B-BR-FIS-213"]
theorem old_date_refuses_only_model_55 (r : Reply) :
    (r.code = 228 → invoice { r with retail := true } ≠ .rejected) ∧
      (r.code ≠ 228 → invoice { r with retail := true } = invoice { r with retail := false }) := by
  constructor
  · intro e k
    unfold invoice at k
    split at k
    · rename_i h
      simp [Reply.refuses, definitive, e] at h
    · split at k <;> cases k
  · intro e
    simp [invoice, Reply.refuses, Reply.ours, definitive, e]

/-- A reply about another document or another environment leaves nothing, whatever it says. -/
@[rule "B-BR-FIS-125"]
theorem foreign_reply_leaves_nothing (r : Reply) (h : r.restricted = false ∨ r.key = false ∧ r.document = true) :
    invoice r = .dropped := by
  rcases h with h | ⟨h, d⟩ <;> simp [invoice, Reply.refuses, Reply.ours, h] <;> simp [d]

/-- A refused lot is kept as the answer to the submission, never as a rejection. -/
@[rule "B-BR-FIS-125"]
theorem refused_lot_is_only_kept (r : Reply) (h : r.document = false) (s : r.lookup = false)
    (e : r.restricted = true) : invoice r = .kept := by
  simp [invoice, Reply.refuses, Reply.ours, h, s, e]

/-! ### Replies about an event -/

inductive Kind | cancel | replace | correct
  deriving DecidableEq, Repr

inductive Number
  | none | new
  /-- The protocol of the invoice itself. -/
  | invoice
  deriving DecidableEq, Repr

inductive Meaning | registered | late | unlinked | duplicate | refused
  deriving DecidableEq, Repr

/-- The rejections that the reviewed pages name for an event. -/
def eventRejections : List Nat :=
  [170, 187, 188, 203, 219, 221, 222, 236, 240, 249, 250, 252, 304, 408, 450, 455, 466, 489, 490, 494, 501, 572, 574,
   577, 578, 579, 580, 594, 614, 615, 616, 617, 619, 690, 784, 811, 826, 910, 911, 912, 913, 914, 915, 916, 917, 918,
   919, 920, 921, 939, 940]

structure Answer where
  kind : Kind
  retail : Bool
  lookup : Bool
  status : Nat
  number : Number
  /-- The lot is ours. A consultation has none. -/
  lot : Bool
  key : Bool
  approved : Bool
  deriving DecidableEq, Repr

def Answer.meaning (a : Answer) : Option Meaning :=
  if a.status = 135 ∧ a.number = .new then some .registered
  else if a.status = 155 ∧ a.number = .new ∧ a.kind = .cancel ∧ a.retail = false then some .late
  else if a.status = 136 ∧ a.number = .new then some .unlinked
  else if a.status = 573 ∧ a.number = .none then some .duplicate
  else if eventRejections.contains a.status ∧ a.number = .none then some .refused
  else none

def event (a : Answer) : Outcome :=
  if a.key = false ∨ a.lot = false ∧ a.lookup = false then .dropped
  else if a.meaning = some .registered ∧ a.approved = true then .matched
  else if a.meaning = some .refused ∧ a.lookup = false ∧ a.approved = true then .rejected
  else .kept

theorem registered_iff (a : Answer) : a.meaning = some .registered ↔ a.status = 135 ∧ a.number = .new := by
  unfold Answer.meaning
  constructor
  · intro h
    split at h
    · assumption
    · repeat (split at h; · cases h)
      cases h
  · intro h; simp [h]

theorem refused_only (a : Answer) (h : a.meaning = some .refused) : a.status ∈ eventRejections ∧ a.number = .none := by
  unfold Answer.meaning at h
  iterate 4 (split at h; · cases h)
  split at h
  · rename_i k
    exact ⟨by simpa using k.1, k.2⟩
  · cases h

/-- Only an ordinary registration with its own new protocol, accepted by the policy, has an effect. -/
@[rule "B-BR-FIS-166" "B-BR-FIS-219" "BR-FIS-009"]
theorem only_a_registration_matches (a : Answer) (h : event a = .matched) :
    a.status = 135 ∧ a.number = .new ∧ a.key = true ∧ a.approved = true ∧ (a.lot = true ∨ a.lookup = true) := by
  unfold event at h
  split at h
  · cases h
  rename_i ours
  split at h
  · rename_i k
    have r := (registered_iff a).mp k.1
    refine ⟨r.1, r.2, ?_, k.2, ?_⟩ <;> cases e : a.key <;> cases l : a.lot <;> simp_all
  · split at h <;> cases h

/-- A consultation never ends an attempt as rejected. -/
@[rule "B-BR-FIS-219"]
theorem consultation_never_rejects (a : Answer) (h : a.lookup = true) : event a ≠ .rejected := by
  unfold event
  split
  · simp
  · split
    · simp
    · simp [h]

/-- A rejection is on the reviewed list, answers the submission of our own lot and key and carries no protocol. -/
@[rule "B-BR-FIS-166" "B-BR-FIS-219"]
theorem rejection_is_listed_and_has_no_protocol (a : Answer) (h : event a = .rejected) :
    a.status ∈ eventRejections ∧ a.number = .none ∧ a.lookup = false ∧ a.approved = true ∧ a.key = true ∧
      a.lot = true := by
  unfold event at h
  split at h
  · cases h
  rename_i ours
  split at h
  · cases h
  split at h
  · rename_i k
    refine ⟨(refused_only a k.1).1, (refused_only a k.1).2, k.2.1, k.2.2, ?_⟩
    cases e : a.key <;> cases l : a.lot <;> simp_all
  · cases h

/-- Late, unlinked and duplicate answers wait for a person, on both routes and with every protocol. -/
@[rule "B-BR-FIS-166" "B-BR-FIS-219"]
theorem late_unlinked_or_duplicate_waits (a : Answer) (h : a.status = 155 ∨ a.status = 136 ∨ a.status = 573) :
    event a = .kept ∨ event a = .dropped := by
  match e : event a with
  | .kept => exact .inl rfl
  | .dropped => exact .inr rfl
  | .matched => have := (only_a_registration_matches a e).1; omega
  | .rejected =>
    have m := (rejection_is_listed_and_has_no_protocol a e).1
    have : 155 ∉ eventRejections ∧ 136 ∉ eventRejections ∧ 573 ∉ eventRejections := by decide
    rcases h with h | h | h <;> rw [h] at m
    · exact absurd m this.1
    · exact absurd m this.2.1
    · exact absurd m this.2.2

/-! ### Refusals of a service document -/

structure Refusal where
  codes : List String
  /-- The reply names a generated document. -/
  document : Bool
  alerts : Nat
  deriving DecidableEq, Repr

def serviceRejections : List String := ["E0010", "E0015", "E0714", "E0715", "E0717", "E1228", "E1229", "E1235"]

/-- `definitive`: every code is reviewed, and nothing else came with them. -/
def Refusal.final (r : Refusal) : Bool :=
  !r.document && r.alerts == 0 && !r.codes.isEmpty && r.codes.all serviceRejections.contains

/-- One code outside the reviewed list keeps the whole answer open. -/
@[rule "B-BR-FIS-035"]
theorem one_open_code_keeps_the_doubt (r : Refusal) (c : String) (mem : c ∈ r.codes)
    (open_ : c ∉ serviceRejections) : r.final = false := by
  have : r.codes.all serviceRejections.contains = false := by
    rw [List.all_eq_false]
    exact ⟨c, mem, by simpa using open_⟩
  simp [Refusal.final, this]

/-- A duplicate identity never rejects, even beside reviewed codes: the earlier operation may have issued. -/
@[rule "B-BR-FIS-035"]
theorem duplicate_identity_never_rejects (r : Refusal) (h : "E0014" ∈ r.codes) : r.final = false :=
  one_open_code_keeps_the_doubt r "E0014" h (by decide)

/-- A refusal has at least one code and names no document. -/
@[rule "B-BR-FIS-035"]
theorem refusal_says_why_and_names_no_document (r : Refusal) (h : r.final = true) :
    r.codes ≠ [] ∧ r.document = false ∧ r.alerts = 0 := by
  simp only [Refusal.final, Bool.and_eq_true, Bool.not_eq_true', beq_iff_eq] at h
  refine ⟨fun e => ?_, h.1.1.1, h.1.1.2⟩
  simp [e] at h

/-! ### Cases -/

def Outcome.code : Outcome → String
  | matched => "MATCHED" | rejected => "REJECTED" | kept => "KEPT" | dropped => "DROPPED"

def Digest.code : Digest → String
  | absent => "ABSENT" | same => "SAME" | other => "OTHER"

def invoiceCases : Array Json :=
  let good : Reply := ⟨false, false, 104, true, 297, true, .same, false, true, true⟩
  let codes : List Nat := judged ++ [100, 108, 109, 110, 120, 150, 204, 205, 206, 208, 215, 217, 218, 225, 227, 229,
    296, 299, 301, 302, 539, 562, 613, 656, 777, 779, 999]
  let changes (r : Reply) : List Reply :=
    [r, { r with lookup := true }, { r with document := false }, { r with document := false, lot := 225 },
     { r with document := false, lookup := true }, { r with document := false, key := false, lookup := true },
     { r with key := false }, { r with key := false, lookup := true }, { r with digest := .absent },
     { r with digest := .other }, { r with digest := .other, lookup := true }, { r with protocol := true },
     { r with protocol := true, lookup := true }, { r with restricted := false },
     { r with restricted := false, lookup := true }, { r with lot := 103 }, { r with lot := 105 },
     { r with approved := false }, { r with approved := false, lookup := true }]
  let cases : List Reply := [false, true].flatMap fun m =>
    (codes.map fun c => { good with retail := m, code := c }) ++
      ([297, 228, 204].flatMap fun c => changes { good with retail := m, code := c })
  (cases.map fun r =>
    vector (Json.mkObj [("model", if r.retail then "65" else "55"), ("lookup", r.lookup), ("lot", r.lot),
      ("document", r.document), ("code", r.code), ("key", r.key), ("digest", r.digest.code), ("protocol", r.protocol),
      ("restricted", r.restricted), ("approved", r.approved)]) (invoice r).code).toArray

def Kind.code : Kind → String
  | cancel => "110111" | replace => "110112" | correct => "110110"

def Number.code : Number → String
  | none => "" | new => "NEW" | invoice => "INVOICE"

def Meaning.code : Meaning → String
  | registered => "REGISTERED" | late => "REGISTERED_LATE" | unlinked => "UNLINKED" | duplicate => "DUPLICATE"
  | refused => "REFUSED"

def eventCases : Array Json :=
  let forms : List (Kind × Bool) := [(.cancel, false), (.cancel, true), (.replace, true), (.correct, false)]
  let marked : List Nat := [135, 136, 155, 573, 501]
  let base (k : Kind) (m : Bool) (s : Nat) (n : Number) : Answer := ⟨k, m, false, s, n, true, true, true⟩
  let cases : List Answer :=
    (forms.flatMap fun (k, m) => marked.flatMap fun s => [Number.none, .new, .invoice].flatMap fun n =>
      [base k m s n, { base k m s n with lookup := true }]) ++
    (eventRejections.map fun s => base .cancel false s .none) ++
    ([100, 101, 102, 128, 134, 137, 154, 156, 204, 217, 502, 571, 575, 656, 999].flatMap fun s =>
      [base .cancel true s .none, base .correct false s .new]) ++
    ([(135, .new), (501, .none), (999, .none)].flatMap fun ((s, n) : Nat × Number) =>
      let a := base .replace true s n
      [{ a with approved := false }, { a with approved := false, lookup := true }, { a with key := false },
       { a with key := false, lookup := true }, { a with lot := false }, { a with lot := false, lookup := true }])
  (cases.map fun a =>
    vector (Json.mkObj [("kind", a.kind.code), ("model", if a.retail then "65" else "55"), ("lookup", a.lookup),
      ("status", a.status), ("number", a.number.code), ("lot", a.lot), ("key", a.key), ("approved", a.approved)])
      (Json.mkObj [("meaning", ((if a.key then a.meaning else none).map Meaning.code).getD ""),
        ("outcome", (event a).code)])).toArray

def serviceCases : Array Json :=
  let r : Refusal := ⟨["E0714"], false, 0⟩
  let cases : List Refusal :=
    (serviceRejections.map fun c => { r with codes := [c] }) ++
    (["E0014", "E9999", "E0716", "E1234", "E0011", "", "E071", "e0714", "E0714 "].flatMap fun c =>
      [{ r with codes := [c] }, { r with codes := [c, "E0714"] }, { r with codes := ["E0714", "E1235", c] }]) ++
    [{ r with codes := [] }, { r with codes := serviceRejections }, { r with codes := ["E0714", "E0714"] },
     { r with document := true }, { r with alerts := 1 }, { r with document := true, codes := [] }]
  (cases.map fun r =>
    vector (Json.mkObj [("codes", Json.arr (r.codes.map (Json.str ·)).toArray), ("document", r.document),
      ("alerts", r.alerts)]) (r.final : Json)).toArray

def vectors : List Vectors :=
  [ ⟨"fis2/invoice-reply", ["B-BR-FIS-121", "B-BR-FIS-125", "B-BR-FIS-213"], invoiceCases⟩,
    ⟨"fis2/event-reply", ["B-BR-FIS-166", "B-BR-FIS-219"], eventCases⟩,
    ⟨"fis2/service-refusal", ["B-BR-FIS-035"], serviceCases⟩ ]

end Abastevo.Fis2Reply

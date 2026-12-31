import Abastevo.Kernel.Contract

/-! Fiscal journals: the order of the events of one document, the numbers of each model, the approvals and their
deadlines, and the account of a series (`docs/enterprise/fiscal/event-journal.md`, `nfce-journal.md`,
`nfe-recovery.md`, `dps-recovery.md`, `journal-outcomes.md`). Model of `chainOf`, `goods.Numbering`, the
approvals, `deadline`, `JournalCommand.valid` and `series` of the fiscal adapters. -/

namespace Abastevo.Fis2Chain

open Lean

/-! ### The events of one document -/

inductive Stage
  | reserved | signing | signed | sending | checking | uncertain | matched | rejected | review | abandoned
  deriving DecidableEq, Repr

/-- One stored event. The end of a document and its letters are two histories. -/
structure Row where
  id : Nat
  ending : Bool
  stage : Stage
  sequence : Nat
  attempt : Nat
  deriving DecidableEq, Repr

/-- The place of a new event. Identifier 0 is none. -/
structure Place where
  last : Nat
  lastSequence : Nat
  prior : Nat
  attempt : Nat
  deriving DecidableEq, Repr

def Stage.failed (s : Stage) : Bool := s == .rejected || s == .abandoned
def Stage.closed (s : Stage) : Bool := s == .matched || s.failed

/-- A stored event that refuses a new one. -/
def Row.blocks (letter : Bool) (r : Row) : Bool :=
  if r.ending then !r.stage.failed else letter && !r.stage.closed

/-- The place after one more stored event of the same history, with the failed attempt that has to be named. -/
def after (p : Place × Nat) (r : Row) : Place × Nat :=
  if r.stage = .matched then (⟨r.id, r.sequence, r.id, 1⟩, 0)
  else (⟨p.1.last, p.1.lastSequence, r.id, r.attempt + 1⟩, r.id)

def others (rows : List Row) (own : Nat) : List Row := rows.filter fun r => r.id != own

def history (rows : List Row) (own : Nat) (letter : Bool) : List Row :=
  (others rows own).filter fun r => r.ending != letter

/-- `chainOf`. -/
def chain (rows : List Row) (own : Nat) (letter : Bool) (sequence supersedes : Nat) : Option Place :=
  let p := (history rows own letter).foldl after (⟨0, 0, 0, 1⟩, 0)
  if (others rows own).any (Row.blocks letter) then none
  else if p.2 ≠ supersedes ∨ sequence ≠ p.1.lastSequence + 1 then none
  else some p.1

/-- A registered or unresolved end leaves no place for any other event of the document. -/
@[rule "B-BR-FIS-215" "B-BR-FIS-218" "BR-FIS-009"]
theorem end_closes_the_document (rows : List Row) (own sequence supersedes : Nat) (letter : Bool) (r : Row)
    (mem : r ∈ rows) (other : r.id ≠ own) (ending : r.ending = true) (stage : r.stage.failed = false) :
    chain rows own letter sequence supersedes = none := by
  have : (others rows own).any (Row.blocks letter) = true := by
    simp only [others, List.any_eq_true, List.mem_filter, bne_iff_ne]
    exact ⟨r, ⟨mem, other⟩, by simp [Row.blocks, ending, stage]⟩
  simp [chain, this]

/-- An unresolved letter refuses the next letter. -/
@[rule "B-BR-FIS-218"]
theorem open_letter_refuses_the_next_letter (rows : List Row) (own sequence supersedes : Nat) (r : Row) (mem : r ∈ rows)
    (other : r.id ≠ own) (letter : r.ending = false) (stage : r.stage.closed = false) :
    chain rows own true sequence supersedes = none := by
  have : (others rows own).any (Row.blocks true) = true := by
    simp only [others, List.any_eq_true, List.mem_filter, bne_iff_ne]
    exact ⟨r, ⟨mem, other⟩, by simp [Row.blocks, letter, stage]⟩
  simp [chain, this]

/-- The letters of a document, open or not, never change the answer for a cancellation. -/
@[rule "B-BR-FIS-215" "B-BR-FIS-218"]
theorem letters_never_delay_an_end (rows : List Row) (own sequence supersedes : Nat) :
    chain rows own false sequence supersedes = chain (rows.filter (·.ending)) own false sequence supersedes := by
  have h : history rows own false = history (rows.filter (·.ending)) own false := by
    simp only [history, others, List.filter_filter]
    congr 1
    funext r
    cases r.ending <;> simp
  have b : (others rows own).any (Row.blocks false) = (others (rows.filter (·.ending)) own).any (Row.blocks false) := by
    simp only [others, List.any_filter]
    congr 1
    funext r
    cases e : r.ending <;> simp [Row.blocks, e]
  simp only [chain, h, b]

/-- After an attempt without registration, a new one exists only if that attempt failed for good and is named. -/
@[rule "B-BR-FIS-218"]
theorem next_attempt_names_the_failed_one (rows before : List Row) (own sequence supersedes : Nat) (letter : Bool)
    (r : Row) (p : Place) (latest : history rows own letter = before ++ [r]) (stage : r.stage ≠ .matched)
    (h : chain rows own letter sequence supersedes = some p) :
    supersedes = r.id ∧ p.prior = r.id ∧ p.attempt = r.attempt + 1 ∧ r.stage.failed = true := by
  have mem : r ∈ history rows own letter := by simp [latest]
  simp only [chain] at h
  split at h
  · cases h
  rename_i free
  split at h
  · cases h
  rename_i place
  simp only [Option.some.injEq] at h
  simp only [latest, List.foldl_append, List.foldl_cons, List.foldl_nil] at h place
  generalize List.foldl after (⟨0, 0, 0, 1⟩, 0) before = q at h place
  simp only [after, ite_eq_right stage] at h place
  simp only [not_or, Decidable.not_not] at place
  subst h
  refine ⟨place.1.symm, rfl, rfl, ?_⟩
  simp only [history, List.mem_filter] at mem
  have not : Row.blocks letter r = false := by
    simp only [List.any_eq_true, not_exists, not_and, Bool.not_eq_true] at free
    exact free r mem.1
  unfold Row.blocks at not
  cases e : r.ending
  · have l : letter = true := by have := mem.2; rw [e] at this; cases letter <;> simp_all
    have m : (r.stage == .matched) = false := by simp [stage]
    simpa [e, l, Stage.closed, m] using not
  · simpa [e] using not

theorem place_is_registered (rows : List Row) (p : Place × Nat) (l : List Row)
    (h : p.1.lastSequence = 0 ∨ ∃ r ∈ rows, r.stage = .matched ∧ r.id = p.1.last ∧ r.sequence = p.1.lastSequence)
    (sub : ∀ r ∈ l, r ∈ rows) :
    (l.foldl after p).1.lastSequence = 0 ∨ ∃ r ∈ rows, r.stage = .matched ∧ r.id = (l.foldl after p).1.last ∧
      r.sequence = (l.foldl after p).1.lastSequence := by
  induction l generalizing p with
  | nil => exact h
  | cons a l ih =>
    refine ih (after p a) ?_ fun r hr => sub r (by simp [hr])
    unfold after
    by_cases m : a.stage = .matched
    · exact Or.inr ⟨a, sub a (by simp), m, by simp [m], by simp [m]⟩
    · simpa [m] using h

/-- Every sequence after the first follows a registered event with the number just before it. -/
@[rule "B-BR-FIS-218" "BR-FIS-009"]
theorem next_letter_follows_a_registered_one (rows : List Row) (own sequence supersedes : Nat) (letter : Bool)
    (p : Place) (h : chain rows own letter sequence supersedes = some p) :
    sequence = 1 ∨ ∃ r ∈ history rows own letter, r.stage = .matched ∧ r.id = p.last ∧ r.sequence + 1 = sequence := by
  simp only [chain] at h
  split at h
  · cases h
  split at h
  · cases h
  rename_i place
  simp only [Option.some.injEq] at h
  simp only [not_or, Decidable.not_not] at place
  have k := place_is_registered (history rows own letter) (⟨0, 0, 0, 1⟩, 0) (history rows own letter) (.inl rfl)
    fun _ hr => hr
  rcases k with k | ⟨r, mem, m, i, s⟩
  · exact .inl (by omega)
  · exact .inr ⟨r, mem, m, by rw [i, h], by omega⟩

/-! ### Numbers and lots -/

/-- One reservation of an invoice. `retail` is model 65. -/
structure Ask where
  retail : Bool
  series : Nat
  number : Int
  lot : Int
  deriving DecidableEq, Repr

/-- The next number of each model and series, and the next lot of each model. -/
structure Counters where
  number : Bool → Nat → Int
  lot : Bool → Int

def maxNumber : Int := 999999999
def maxLot : Int := 999999999999999

/-- `Numbering.Next` with the approved first pair. -/
def admits (first firstLot : Int) (c : Counters) (a : Ask) : Bool :=
  decide (0 < first ∧ first ≤ a.number ∧ a.number ≤ maxNumber ∧ 0 < firstLot ∧ firstLot ≤ a.lot ∧ a.lot ≤ maxLot) &&
    decide (c.number a.retail a.series = a.number ∧ c.lot a.retail = a.lot)

def Counters.take (c : Counters) (a : Ask) : Counters where
  number m s := if m = a.retail ∧ s = a.series then c.number m s + 1 else c.number m s
  lot m := if m = a.retail then c.lot m + 1 else c.lot m

/-- The reservations that a sequence of requests obtains, in order. -/
def reserved (first firstLot : Int) : Counters → List Ask → List Ask
  | _, [] => []
  | c, a :: rest =>
    if admits first firstLot c a then a :: reserved first firstLot (c.take a) rest else reserved first firstLot c rest

/-- The numbers of one model and series run without a gap or a repetition, whatever is asked between them. -/
@[rule "B-BR-FIS-039" "BR-FIS-005"]
theorem numbers_follow_each_other (first firstLot : Int) (c : Counters) (asks : List Ask) (m : Bool) (s : Nat) :
    ((reserved first firstLot c asks).filter fun a => a.retail = m ∧ a.series = s).map (·.number) =
      (List.range ((reserved first firstLot c asks).filter fun a => a.retail = m ∧ a.series = s).length).map
        fun (i : Nat) => c.number m s + (i : Int) := by
  induction asks generalizing c with
  | nil => rfl
  | cons a rest ih =>
    unfold reserved
    by_cases ok : admits first firstLot c a = true
    · rw [ite_eq_left ok]
      have eq : c.number a.retail a.series = a.number := by
        simp only [admits, Bool.and_eq_true, decide_eq_true_eq] at ok; exact ok.2.1
      by_cases k : a.retail = m ∧ a.series = s
      · obtain ⟨rfl, rfl⟩ := k
        simp only [List.filter_cons, and_self, decide_true, ite_true, List.map_cons, List.length_cons,
          List.range_succ_eq_map, List.map_map]
        rw [ih (c.take a)]
        simp only [eq, Counters.take, and_self, ite_true, List.cons.injEq]
        refine ⟨by simp, List.map_congr_left fun i _ => ?_⟩
        simp only [Function.comp, Nat.succ_eq_add_one]
        omega
      · have k' : ¬ (m = a.retail ∧ s = a.series) := fun h => k ⟨h.1.symm, h.2.symm⟩
        simp only [List.filter_cons, k, decide_false, Bool.false_eq_true, ite_false]
        rw [ih (c.take a)]
        simp only [Counters.take, k', ite_false]
    · rw [ite_eq_right ok]
      exact ih c

/-- The lots of one model run across all its series. -/
@[rule "B-BR-FIS-039"]
theorem lots_run_across_the_series (first firstLot : Int) (c : Counters) (asks : List Ask) (m : Bool) :
    ((reserved first firstLot c asks).filter fun a => a.retail = m).map (·.lot) =
      (List.range ((reserved first firstLot c asks).filter fun a => a.retail = m).length).map
        fun (i : Nat) => c.lot m + (i : Int) := by
  induction asks generalizing c with
  | nil => rfl
  | cons a rest ih =>
    unfold reserved
    by_cases ok : admits first firstLot c a = true
    · rw [ite_eq_left ok]
      have eq : c.lot a.retail = a.lot := by
        simp only [admits, Bool.and_eq_true, decide_eq_true_eq] at ok; exact ok.2.2
      by_cases k : a.retail = m
      · subst k
        simp only [List.filter_cons, decide_true, ite_true, List.map_cons, List.length_cons,
          List.range_succ_eq_map, List.map_map]
        rw [ih (c.take a)]
        simp only [eq, Counters.take, ite_true, List.cons.injEq]
        refine ⟨by simp, List.map_congr_left fun i _ => ?_⟩
        simp only [Function.comp, Nat.succ_eq_add_one]
        omega
      · have k' : ¬ m = a.retail := fun h => k h.symm
        simp only [List.filter_cons, k, decide_false, Bool.false_eq_true, ite_false]
        rw [ih (c.take a)]
        simp only [Counters.take, k', ite_false]
    · rw [ite_eq_right ok]
      exact ih c

/-- No sequence passes its last number: it stops, it never starts again. -/
@[rule "B-BR-FIS-039" "BR-FIS-005"]
theorem numbers_never_wrap (first firstLot : Int) (c : Counters) (asks : List Ask) (a : Ask)
    (h : a ∈ reserved first firstLot c asks) : first ≤ a.number ∧ a.number ≤ maxNumber ∧ a.lot ≤ maxLot := by
  induction asks generalizing c with
  | nil => cases h
  | cons b rest ih =>
    unfold reserved at h
    split at h
    · rename_i ok
      rcases List.mem_cons.mp h with e | e
      · subst e
        simp only [admits, Bool.and_eq_true, decide_eq_true_eq] at ok
        exact ⟨ok.1.2.1, ok.1.2.2.1, ok.1.2.2.2.2.2⟩
      · exact ih _ e
    · exact ih _ h

theorem one_model_at_a_time (first firstLot : Int) (m : Bool) (asks : List Ask) (c d : Counters)
    (n : ∀ s, c.number m s = d.number m s) (l : c.lot m = d.lot m) :
    (reserved first firstLot c asks).filter (fun a => a.retail = m) =
      reserved first firstLot d (asks.filter fun a => a.retail = m) := by
  induction asks generalizing c d with
  | nil => rfl
  | cons a rest ih =>
    by_cases k : a.retail = m
    · have same : admits first firstLot c a = admits first firstLot d a := by
        subst k; simp [admits, n a.series, l]
      simp only [List.filter_cons, k, decide_true, ite_true]
      unfold reserved
      rw [same]
      split
      · simp only [List.filter_cons, k, decide_true, ite_true, List.cons.injEq, true_and]
        refine ih (c.take a) (d.take a) (fun s => ?_) ?_ <;> simp [Counters.take, n, l]
      · exact ih c d n l
    · have k' : ¬ m = a.retail := fun h => k h.symm
      simp only [List.filter_cons, k, decide_false, Bool.false_eq_true, ite_false]
      conv => lhs; unfold reserved
      split
      · simp only [List.filter_cons, k, decide_false, Bool.false_eq_true, ite_false]
        refine ih (c.take a) d (fun s => ?_) ?_ <;> simp [Counters.take, k', n, l]
      · exact ih c d n l

/-- Model 65 obtains exactly what it would obtain if model 55 did not exist, and the other way round. -/
@[rule "B-BR-FIS-210"]
theorem models_never_share_a_number (first firstLot : Int) (m : Bool) (asks : List Ask) (c : Counters) :
    (reserved first firstLot c asks).filter (fun a => a.retail = m) =
      reserved first firstLot c (asks.filter fun a => a.retail = m) :=
  one_model_at_a_time first firstLot m asks c c (fun _ => rfl) rfl

/-! ### Approvals and deadlines -/

inductive Journal | dps | nfe | event
  deriving DecidableEq, Repr

inductive Action | sign | submit | lookup
  deriving DecidableEq, Repr

/-- The minimum delay after the last step, in seconds. -/
def delay (checks : Nat) : Int := 60 * 2 ^ (min checks 3)

/-- When a running step loses its lease. All times are seconds after the last step. `closes` is the end of the
reviewed term of an event. -/
def deadline (j : Journal) (a : Action) (checks : Nat) (expires closes : Int) : Int :=
  if a = .lookup then delay checks
  else if j = .event then min (delay checks) (min expires closes) else min (delay checks) expires

/-- A signature or a submission never runs past the approval, the lease or the reviewed term. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039"]
theorem work_ends_in_time (j : Journal) (a : Action) (checks : Nat) (expires closes : Int) (h : a ≠ .lookup) :
    deadline j a checks expires closes ≤ expires ∧ deadline j a checks expires closes ≤ delay checks ∧
      (j = .event → deadline j a checks expires closes ≤ closes) := by
  unfold deadline
  rw [ite_eq_right h]
  split <;> rename_i k
  · exact ⟨by omega, by omega, fun _ => by omega⟩
  · exact ⟨by omega, by omega, fun e => absurd e k⟩

/-- A lookup keeps its time even after the approval ended, so a sent document can always be found again. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039"]
theorem recovery_outlives_the_approval (j : Journal) (checks : Nat) (expires closes : Int) :
    deadline j .lookup checks expires closes = delay checks ∧ 60 ≤ deadline j .lookup checks expires closes := by
  have : (1 : Int) ≤ 2 ^ (min checks 3) := by
    have : min checks 3 = 0 ∨ min checks 3 = 1 ∨ min checks 3 = 2 ∨ min checks 3 = 3 := by omega
    rcases this with h | h | h | h <;> rw [h] <;> decide
  constructor
  · simp [deadline]
  · simp only [deadline, ite_true, delay]; omega

inductive Named | none | own | document | another
  deriving DecidableEq, Repr

structure Approval where
  /-- The reviewer is not the operator. -/
  independent : Bool
  /-- Seconds until the approval ends. -/
  left : Int
  first : Int
  number : Int
  firstLot : Int
  lot : Int
  /-- The attempt that this one follows. -/
  supersedes : Named
  deriving DecidableEq, Repr

def Approval.valid (j : Journal) (a : Approval) : Bool :=
  a.independent && decide (0 < a.left) && a.supersedes != .own &&
    match j with
    | .dps => decide (0 < a.first) && decide (a.first ≤ a.number)
    | .nfe => decide (0 < a.first ∧ a.first ≤ a.number ∧ a.number ≤ maxNumber ∧ 0 < a.firstLot ∧ a.firstLot ≤ a.lot ∧
        a.lot ≤ maxLot)
    | .event => a.supersedes != .document

/-- Nobody approves an own document, and an approval is over at its exact second. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039"]
theorem approval_is_independent_and_current (j : Journal) (a : Approval) (h : a.valid j = true) :
    a.independent = true ∧ 0 < a.left := by
  simp only [Approval.valid, Bool.and_eq_true, decide_eq_true_eq] at h
  exact ⟨h.1.1.1, h.1.1.2⟩

/-- No approval starts below the reviewed first number of its journal. -/
@[rule "B-BR-FIS-035" "B-BR-FIS-039"]
theorem approval_starts_at_the_reviewed_number (j : Journal) (a : Approval) (h : a.valid j = true) (n : j ≠ .event) :
    0 < a.first ∧ a.first ≤ a.number := by
  cases j <;> simp [Approval.valid] at h n <;> omega

/-! ### Operator commands -/

inductive Reason | sourceChanged | approvalExpired | operatorRequest | authorityRecovered | evidenceReviewed | other
  deriving DecidableEq, Repr

inductive Verb | abandon | reopen
  deriving DecidableEq, Repr

def reasons : Verb → List Reason
  | .abandon => [.sourceChanged, .approvalExpired, .operatorRequest]
  | .reopen => [.authorityRecovered, .evidenceReviewed]

/-- `JournalCommand.valid`. `separate` says that the command is not the attempt itself. -/
def command (v : Verb) (r : Reason) (revision : Int) (separate : Bool) : Bool :=
  separate && decide (0 < revision) && (reasons v).contains r

/-- The reason of one command never serves the other, and a reason outside the lists serves none. -/
@[rule "B-BR-FIS-120" "B-BR-FIS-122"]
theorem reason_serves_one_command (r : Reason) (n m : Int) (s t : Bool) (h : command .abandon r n s = true) :
    command .reopen r m t = false ∧ r ≠ .other ∧ 0 < n := by
  simp only [command, Bool.and_eq_true, decide_eq_true_eq] at h
  refine ⟨?_, ?_, h.1.2⟩ <;> cases r <;> simp_all [command, reasons]

/-! ### The account of a series -/

structure Account where
  first : Int
  last : Int
  reserved : Int
  used : Int
  unused : Int
  deriving DecidableEq, Repr

/-- `series`: the open numbers, or no report. -/
def report (a : Account) : Option Int :=
  if a.last - a.first + 1 ≠ a.reserved ∨ a.reserved - a.used - a.unused < 0 then none
  else some (a.reserved - a.used - a.unused)

/-- A report exists only when the range has all its rows, and then every number has exactly one place. -/
@[rule "B-BR-FIS-126"]
theorem report_places_every_number (a : Account) (opened : Int) (h : report a = some opened) :
    a.last - a.first + 1 = a.reserved ∧ a.reserved = a.used + opened + a.unused ∧ 0 ≤ opened := by
  unfold report at h
  split at h
  · cases h
  · simp only [Option.some.injEq] at h; omega

/-! ### Cases -/

def Stage.code : Stage → String
  | reserved => "RESERVED" | signing => "SIGNING" | signed => "SIGNED" | sending => "SENDING"
  | checking => "CHECKING" | uncertain => "UNCERTAIN" | matched => "MATCHED" | rejected => "REJECTED"
  | review => "REVIEW" | abandoned => "ABANDONED"

def stages : List Stage :=
  [.reserved, .signing, .signed, .sending, .checking, .uncertain, .matched, .rejected, .review, .abandoned]

def chainCases : Array Json :=
  let answer (rows : List Row) (own : Nat) (letter : Bool) (sequence supersedes : Nat) : Json :=
    vector (Json.mkObj [("rows", Json.arr (rows.map fun r => Json.mkObj [("id", r.id), ("end", r.ending),
        ("stage", r.stage.code), ("sequence", r.sequence), ("attempt", r.attempt)]).toArray), ("own", own),
        ("letter", letter), ("sequence", sequence), ("supersedes", supersedes)])
      (match chain rows own letter sequence supersedes with
        | none => Json.null
        | some p => Json.mkObj [("last", p.last), ("lastSequence", p.lastSequence), ("prior", p.prior),
            ("attempt", p.attempt)])
  let fin (id : Nat) (s : Stage) (n : Nat) : Row := ⟨id, true, s, 1, n⟩
  let note (id : Nat) (s : Stage) (q n : Nat) : Row := ⟨id, false, s, q, n⟩
  ((stages.flatMap fun s => [false, true].flatMap fun letter => [0, 1].flatMap fun named =>
      [answer [fin 1 s 1] 0 letter 1 named, answer [note 1 s 1 1] 0 letter 1 named,
        answer [note 1 s 1 1] 0 letter 2 named]) ++
    (stages.flatMap fun s => [answer [fin 1 s 1] 1 false 1 0, answer [note 1 s 1 1] 1 true 1 0,
      answer [fin 2 s 1, note 1 .signed 1 1] 1 true 1 0,
      answer [note 1 .matched 1 1, note 2 s 2 1] 0 true 2 2, answer [note 1 .matched 1 1, note 2 s 2 1] 0 true 3 0]) ++
    [answer [] 0 false 1 0, answer [] 0 true 1 0, answer [] 0 false 0 0, answer [] 0 false 2 0, answer [] 0 true 2 0,
      answer [] 0 false 1 1] ++
    ([0, 1, 2, 3].flatMap fun named =>
      [answer [fin 1 .rejected 1, fin 2 .abandoned 2] 0 false 1 named,
       answer [fin 1 .rejected 1, fin 2 .abandoned 2, fin 3 .rejected 3] 0 false 1 named,
       answer [note 1 .rejected 1 1, note 2 .matched 1 2] 0 true 2 named,
       answer [note 1 .matched 1 1, note 2 .rejected 2 1, note 3 .rejected 2 2] 0 true 2 named,
       answer [fin 1 .rejected 1, note 2 .matched 1 1, note 3 .rejected 2 1] 0 false 1 named]) ++
    ([0, 1, 2, 3, 4].map fun q => answer [note 1 .matched 1 1, note 2 .matched 2 1] 0 true q 0) ++
    [answer [note 1 .matched 1 1, note 2 .matched 2 1] 0 false 1 0]).toArray

def numberCases : Array Json :=
  let start (first lot : Int) : Counters := ⟨fun _ _ => first, fun _ => lot⟩
  let answers (first lot : Int) (asks : List Ask) : List Bool :=
    (asks.foldl (fun (s : Counters × List Bool) a =>
      if admits first lot s.1 a then (s.1.take a, s.2 ++ [true]) else (s.1, s.2 ++ [false])) (start first lot, [])).2
  let answer (first lot : Int) (asks : List Ask) : Json :=
    vector (Json.mkObj [("first", first), ("firstLot", lot), ("asks", Json.arr (asks.map fun a =>
        Json.mkObj [("model", if a.retail then "65" else "55"), ("series", a.series), ("number", a.number),
          ("lot", a.lot)]).toArray)])
      (Json.arr ((answers first lot asks).map (Json.bool ·)).toArray)
  let a : Ask := ⟨false, 1, 7, 42⟩
  let b : Ask := ⟨true, 1, 7, 42⟩
  let run : List Ask := [a, { a with number := 8, lot := 43 }, { a with number := 9, lot := 44 }]
  ([answer 7 42 [], answer 7 42 [a], answer 7 42 run, answer 7 42 [a, a], answer 7 42 [a, { a with number := 8 }],
    answer 7 42 [a, { a with lot := 43 }], answer 7 42 [a, { a with number := 9, lot := 43 }],
    answer 7 42 [a, { a with number := 8, lot := 44 }], answer 7 42 [a, { a with series := 2 }],
    answer 7 42 [a, { a with series := 2, lot := 43 }, { a with number := 8, lot := 44 }],
    answer 7 42 [a, b], answer 7 42 (run ++ [b, { b with number := 8, lot := 43 }]),
    answer 7 42 [a, { b with number := 8, lot := 43 }], answer 7 42 [a, { b with lot := 43 }],
    answer 7 42 [b, a, { b with number := 8, lot := 43 }, { a with number := 8, lot := 43 }],
    answer 7 42 [{ a with number := 6 }, a], answer 7 42 [{ a with lot := 41 }, a],
    answer 0 1 [{ a with number := 0, lot := 1 }], answer 1 0 [{ a with number := 1, lot := 0 }],
    answer (-1) 1 [{ a with number := -1, lot := 1 }]] ++
    ([maxNumber - 1, maxNumber, maxNumber + 1].map fun n =>
      answer n 1 [{ a with number := n, lot := 1 }, { a with number := n + 1, lot := 2 },
        { a with number := 1, lot := 2 }]) ++
    ([maxLot - 1, maxLot, maxLot + 1].map fun n =>
      answer 1 n [{ a with number := 1, lot := n }, { a with number := 2, lot := n + 1 },
        { a with number := 2, lot := 1 }])).toArray

def Journal.code : Journal → String
  | dps => "DPS" | nfe => "NFE" | event => "EVENT"

def journals : List Journal := [.dps, .nfe, .event]

def Action.code : Action → String
  | sign => "SIGN" | submit => "SUBMIT" | lookup => "LOOKUP"

def deadlineCases : Array Json :=
  (journals.flatMap fun j => [Action.sign, .submit, .lookup].flatMap fun a =>
    ([(0, 3600, 3600), (0, 59, 3600), (0, 60, 3600), (0, 61, 3600), (0, 3600, 59), (0, 3600, 60), (0, 3600, 61),
      (0, 10, 20), (0, 20, 10), (0, -5, 3600), (0, 3600, -5), (1, 3600, 3600), (2, 3600, 3600), (3, 3600, 3600),
      (4, 3600, 3600), (6, 3600, 3600), (3, 479, 480), (3, -100, -200)] : List (Nat × Int × Int)).map fun (c, e, t) =>
      vector (Json.mkObj [("journal", j.code), ("action", a.code), ("checks", c), ("expires", e), ("closes", t)])
        (deadline j a c e t : Json)).toArray

def Named.code : Named → String
  | none => "" | own => "OWN" | document => "DOCUMENT" | another => "ANOTHER"

def approvalCases : Array Json :=
  let a : Approval := ⟨true, 1, 7, 8, 41, 42, .none⟩
  let cases : List Approval :=
    [a, { a with independent := false }, { a with left := 0 }, { a with left := -1 }, { a with left := 3600 },
     { a with first := 8 }, { a with first := 9 }, { a with first := 0 }, { a with first := -1 },
     { a with firstLot := 42 }, { a with firstLot := 43 }, { a with firstLot := 0 }, { a with lot := maxLot },
     { a with lot := maxLot + 1 }, { a with number := maxNumber }, { a with number := maxNumber + 1 },
     { a with supersedes := .own }, { a with supersedes := .document }, { a with supersedes := .another }]
  (journals.flatMap fun j => cases.map fun a =>
    vector (Json.mkObj [("journal", j.code), ("independent", a.independent), ("left", a.left), ("first", a.first),
      ("number", a.number), ("firstLot", a.firstLot), ("lot", a.lot), ("supersedes", a.supersedes.code)])
      (a.valid j : Json)).toArray

def Reason.code : Reason → String
  | sourceChanged => "source_changed" | approvalExpired => "approval_expired" | operatorRequest => "operator_request"
  | authorityRecovered => "authority_recovered" | evidenceReviewed => "evidence_reviewed" | other => "other"

def commandCases : Array Json :=
  let all : List Reason :=
    [.sourceChanged, .approvalExpired, .operatorRequest, .authorityRecovered, .evidenceReviewed, .other]
  ([Verb.abandon, .reopen].flatMap fun v =>
    (all.flatMap fun r => [(r, 1, true), (r, 0, true), (r, -1, true), (r, 1, false)]).map
      fun ((r, n, s) : Reason × Int × Bool) =>
      vector (Json.mkObj [("verb", if v = .abandon then "abandon" else "reopen"), ("reason", r.code), ("revision", n),
        ("separate", s)]) (command v r n s : Json)).toArray

def accountCases : Array Json :=
  let cases : List Account := [⟨7, 11, 5, 2, 2⟩, ⟨7, 11, 5, 3, 2⟩, ⟨7, 11, 5, 4, 2⟩, ⟨7, 11, 5, 0, 0⟩, ⟨7, 11, 5, 5, 0⟩,
    ⟨7, 11, 5, 0, 5⟩, ⟨7, 11, 4, 0, 0⟩, ⟨7, 11, 6, 0, 0⟩, ⟨7, 6, 0, 0, 0⟩, ⟨7, 6, 1, 0, 0⟩, ⟨7, 7, 1, 1, 0⟩,
    ⟨7, 7, 1, 1, 1⟩, ⟨7, 5, -1, 0, 0⟩, ⟨1, maxNumber, maxNumber, 1, 1⟩, ⟨1, maxNumber, maxNumber - 1, 1, 1⟩]
  (cases.map fun a =>
    vector (Json.mkObj [("first", a.first), ("last", a.last), ("reserved", a.reserved), ("used", a.used),
      ("unused", a.unused)]) (match report a with | none => Json.null | some n => (n : Json))).toArray

def vectors : List Vectors :=
  [ ⟨"fis2/event-chain", ["B-BR-FIS-215", "B-BR-FIS-218"], chainCases⟩,
    ⟨"fis2/journal-number", ["B-BR-FIS-039", "B-BR-FIS-210"], numberCases⟩,
    ⟨"fis2/journal-deadline", ["B-BR-FIS-035", "B-BR-FIS-039", "B-BR-FIS-217"], deadlineCases⟩,
    ⟨"fis2/journal-approval", ["B-BR-FIS-035", "B-BR-FIS-039"], approvalCases⟩,
    ⟨"fis2/journal-command", ["B-BR-FIS-120", "B-BR-FIS-122"], commandCases⟩,
    ⟨"fis2/series-account", ["B-BR-FIS-126"], accountCases⟩ ]

end Abastevo.Fis2Chain

import Abastevo.Rules.Money

/-! One private document of a company: its original, its six separate states, its links and how its amount is divided
(`docs/enterprise/contract.md`, B-BR-EMP-185 to 189). -/

namespace Abastevo.Emp1Document

open Lean
open Money (maxTotal divide)

inductive Dimension | storage | extraction | structure_ | conference | reconciliation | fiscal
  deriving DecidableEq, Repr

def Dimension.code : Dimension → String
  | storage => "STORAGE" | extraction => "EXTRACTION" | structure_ => "STRUCTURE" | conference => "CONFERENCE"
  | reconciliation => "RECONCILIATION" | fiscal => "FISCAL"

inductive State
  | uploading | received | stored | quarantined | storageFailed | replaced | deleted
  | none_ | pending | done | extractionFailed
  | notApplicable | unchecked | structureOk | structureInvalid
  | unconferred | conferredOk | divergent | illegible
  | unallocated | partially | reconciled | over
  | notConsulted | authorized | cancelled | unavailable
  deriving DecidableEq, Repr

namespace State

def all : List State :=
  [ uploading, received, stored, quarantined, storageFailed, replaced, deleted, none_, pending, done,
    extractionFailed, notApplicable, unchecked, structureOk, structureInvalid, unconferred, conferredOk, divergent,
    illegible, unallocated,
    partially, reconciled, over, notConsulted, authorized, cancelled, unavailable ]

def dim : State → Dimension
  | uploading | received | stored | quarantined | storageFailed | replaced | deleted => .storage
  | none_ | pending | done | extractionFailed => .extraction
  | notApplicable | unchecked | structureOk | structureInvalid => .structure_
  | unconferred | conferredOk | divergent | illegible => .conference
  | unallocated | partially | reconciled | over => .reconciliation
  | notConsulted | authorized | cancelled | unavailable => .fiscal

def code : State → String
  | uploading => "UPLOADING" | received => "RECEIVED" | stored => "STORED" | quarantined => "QUARANTINED"
  | storageFailed => "FAILED" | replaced => "REPLACED" | deleted => "DELETED"
  | none_ => "NONE" | pending => "PENDING" | done => "DONE" | extractionFailed => "FAILED"
  | notApplicable => "NOT_APPLICABLE" | unchecked => "UNCHECKED" | structureOk => "STRUCTURE_OK"
  | structureInvalid => "STRUCTURE_INVALID"
  | unconferred => "UNCONFERRED" | conferredOk => "CONFERRED_OK" | divergent => "DIVERGENT" | illegible => "ILLEGIBLE"
  | unallocated => "UNALLOCATED" | partially => "PARTIALLY_ALLOCATED" | reconciled => "RECONCILED"
  | over => "OVER_ALLOCATED"
  | notConsulted => "NOT_CONSULTED" | authorized => "AUTHORIZED_AS_OF" | cancelled => "CANCELLED_AS_OF"
  | unavailable => "UNAVAILABLE"

end State

/-- `ParseState`: a token of that dimension, letter by letter. -/
def read (d : Dimension) (raw : String) : Option State := State.all.find? fun s => s.dim == d && s.code == raw

/-- The commands that the rule allows. `REPLACED` is in none of them. -/
def allowed : State → List State
  | .uploading => [.received, .storageFailed]
  | .received => [.stored, .quarantined, .storageFailed]
  | .stored | .quarantined | .replaced => [.deleted]
  | .none_ | .extractionFailed => [.pending]
  | .pending => [.done, .extractionFailed]
  | .notApplicable | .structureInvalid => [.unchecked]
  | .unchecked => [.structureOk, .structureInvalid]
  | .unconferred => [.conferredOk, .divergent, .illegible]
  | .conferredOk => [.unconferred, .divergent, .illegible]
  | .divergent => [.unconferred, .conferredOk, .illegible]
  | .illegible => [.unconferred, .conferredOk, .divergent]
  | .notConsulted | .authorized | .cancelled | .unavailable => [.authorized, .cancelled, .unavailable]
  | _ => []

inductive Kind | fueling | expense | workOrder | trip | asset | employee | meterReading | incident
  deriving DecidableEq, Repr

def Kind.all : List Kind := [.fueling, .expense, .workOrder, .trip, .asset, .employee, .meterReading, .incident]

/-- The seven kinds of the rule and the one that B-BR-EMP-372 adds. -/
def Kind.code : Kind → String
  | fueling => "FUELING" | expense => "EXPENSE" | workOrder => "WORK_ORDER" | trip => "TRIP" | asset => "ASSET"
  | employee => "EMPLOYEE" | meterReading => "METER_READING" | incident => "INCIDENT"

structure Target where
  org : Nat
  kind : Kind
  id : Nat
  deriving DecidableEq, Repr

inductive Error
  | invalid | scope | transition | conflict | derived | duplicate | notLinked | notAllocatable | exceedsAmount
  | amountMissing
  deriving DecidableEq, Repr

def Error.code : Error → String
  | invalid => "INVALID" | scope => "SCOPE" | transition => "INVALID_TRANSITION" | conflict => "CONFLICT"
  | derived => "DERIVED" | duplicate => "DUPLICATE" | notLinked => "NOT_LINKED" | notAllocatable => "NOT_ALLOCATABLE"
  | exceedsAmount => "EXCEEDS_AMOUNT" | amountMissing => "AMOUNT_MISSING"

structure Doc where
  org : Nat
  id : Nat
  digest : String
  replaces : Option Nat := none
  replacedBy : Option Nat := none
  storage : State := .uploading
  extraction : State := .none_
  structure_ : State := .notApplicable
  conference : State := .unconferred
  fiscal : State := .notConsulted
  consultedAt : Option Int := none
  amount : Option Nat := none
  links : List Target := []
  lines : List (Target × Nat) := []
  deriving Repr

def sum (lines : List (Target × Nat)) : Nat := (lines.map (·.2)).sum

def Doc.reconciliation (d : Doc) : State :=
  if sum d.lines = 0 then .unallocated else if sum d.lines < d.amount.getD 0 then .partially
  else if sum d.lines = d.amount.getD 0 then .reconciled else .over

def Doc.state (d : Doc) : Dimension → State
  | .storage => d.storage | .extraction => d.extraction | .structure_ => d.structure_ | .conference => d.conference
  | .reconciliation => d.reconciliation | .fiscal => d.fiscal

def Doc.set (d : Doc) (to_ : State) : Doc := match to_.dim with
  | .storage => { d with storage := to_ } | .extraction => { d with extraction := to_ }
  | .structure_ => { d with structure_ := to_ } | .conference => { d with conference := to_ }
  | .fiscal => { d with fiscal := to_ } | .reconciliation => d

/-- 64 lowercase hexadecimal digits. -/
def isDigest (raw : String) : Bool :=
  raw.length == 64 && raw.toList.all fun c => c.isDigit || (decide ('a' ≤ c) && decide (c ≤ 'f'))

/-- `New`. -/
def create (org id : Nat) (digest : String) : Except Error Doc :=
  if isDigest digest then .ok { org, id, digest } else .error .invalid

/-- `MatchesOriginal`. -/
def Doc.isOriginal (d : Doc) (raw : String) : Except Error Bool :=
  if isDigest raw then .ok (raw == d.digest) else .error .invalid

/-- Years 1 to 9999, in seconds. -/
def inTime (at_ : Int) : Bool := decide (-62135596800 ≤ at_) && decide (at_ < 253402300800)

inductive Step
  | move (dim : Dimension) (from_ to_ : String) (at_ : Option Int := none)
  | amount (value : Int)
  | link (org : Nat) (kind : String) (id : Option Nat)
  | allocate (lines : List (Target × Int))
  | split (targets : List Target)
  deriving Repr

def change (d : Doc) (dim : Dimension) (from_ to_ : String) (at_ : Option Int) : Except Error Doc :=
  match read dim from_, read dim to_ with
  | some f, some t =>
    if dim = .reconciliation then .error .derived
    else if (dim == .fiscal) != at_.isSome then .error .invalid
    else if at_.any (!inTime ·) then .error .invalid
    else if d.state dim ≠ f then .error .conflict
    else if t ∉ allowed f then .error .transition
    else match dim, at_ with
      | .fiscal, some now =>
        if d.consultedAt.any (now ≤ ·) then .error .conflict else .ok { d.set t with consultedAt := some now }
      | _, _ => .ok (d.set t)
  | _, _ => .error .invalid

/-- May money of this document go to the target? -/
def claim (d : Doc) (seen : List Target) (t : Target) : Option Error :=
  if t ∈ seen then some .duplicate else if t.kind ≠ .expense then some .notAllocatable
  else if t ∈ d.links then none else some .notLinked

def checkLines (d : Doc) (seen : List Target) : List (Target × Int) → Except Error (List (Target × Nat))
  | [] => .ok []
  | (t, n) :: rest =>
    if t.org ≠ d.org then .error .scope
    else if n < 1 ∨ (maxTotal : Int) < n then .error .invalid
    else match claim d seen t with
      | some e => .error e
      | none => match checkLines d (t :: seen) rest with
        | .error e => .error e
        | .ok more => .ok ((t, n.toNat) :: more)

def allocate (d : Doc) (lines : List (Target × Int)) : Except Error Doc := match d.amount with
  | none => .error .amountMissing
  | some amount =>
    if 1000 < lines.length then .error .invalid
    else match checkLines d [] lines with
      | .error e => .error e
      | .ok lines => if amount < sum lines then .error .exceedsAmount else .ok { d with lines }

def checkTargets (d : Doc) (seen : List Target) : List Target → Option Error
  | [] => none
  | t :: rest => if t.org ≠ d.org then some .scope else match claim d seen t with
    | some e => some e
    | none => checkTargets d (t :: seen) rest

/-- The equal parts of the amount, in the order of the targets, without the empty ones. -/
def parts (amount : Nat) (targets : List Target) : List (Target × Nat) :=
  (divide amount ((List.range targets.length).map (·, 1))).filterMap fun p =>
    if p.2 = 0 then none else targets[p.1]?.map (·, p.2)

def split (d : Doc) (targets : List Target) : Except Error Doc := match d.amount with
  | none => .error .amountMissing
  | some amount =>
    if targets = [] ∨ 1000 < targets.length then .error .invalid
    else match checkTargets d [] targets with
      | some e => .error e
      | none => allocate d ((parts amount targets).map fun p => (p.1, (p.2 : Int)))

def step (d : Doc) : Step → Except Error Doc
  | .move dim f t at_ => change d dim f t at_
  | .amount n => if n < 0 ∨ (maxTotal : Int) < n then .error .invalid else .ok { d with amount := some n.toNat }
  | .link org kind id => match Kind.all.find? (·.code == kind), id with
    | some kind, some id =>
      if org ≠ d.org then .error .scope else if ⟨org, kind, id⟩ ∈ d.links then .error .duplicate
      else .ok { d with links := d.links ++ [⟨org, kind, id⟩] }
    | _, _ => .error .invalid
  | .allocate lines => allocate d lines
  | .split targets => split d targets

/-- `Replace`: the old document and the new one, after it. -/
def replace (old new : Doc) : Except Error (Doc × Doc) :=
  if old.org ≠ new.org then .error .scope else if old.id = new.id then .error .invalid
  else if new.replaces.isSome then .error .duplicate
  else if (old.storage ≠ .stored ∧ old.storage ≠ .quarantined) ∨ new.storage ≠ .stored then .error .transition
  else .ok ({ old with storage := .replaced, replacedBy := some new.id }, { new with replaces := some old.id })

/-- Everything that can happen to one document. -/
inductive Act | step (s : Step) | replacedBy (new : Doc) | replaces (old : Doc)

def act (d : Doc) : Act → Except Error Doc
  | .step s => step d s
  | .replacedBy new => (replace d new).map (·.1)
  | .replaces old => (replace old d).map (·.2)

def run (acts : List Act) (d : Doc) : Doc :=
  acts.foldl (fun d a => match act d a with | .ok d' => d' | .error _ => d) d

/-- What every accepted act keeps, a whole life keeps. -/
theorem run_keeps {P : Doc → Doc → Prop} (refl : ∀ d, P d d) (trans : ∀ a b c, P a b → P b c → P a c)
    (one : ∀ d a d', act d a = .ok d' → P d d') (acts : List Act) (d : Doc) : P d (run acts d) := by
  induction acts generalizing d with
  | nil => exact refl d
  | cons a rest ih =>
    simp only [run, List.foldl_cons] at ih ⊢
    split
    · rename_i d' ok; exact trans _ _ _ (one d a d' ok) (ih d')
    · exact ih d

/-! ### What each accepted act does -/

theorem read_ok {dim : Dimension} {raw : String} {s : State} (h : read dim raw = some s) :
    s.dim = dim ∧ s.code = raw := by
  have := List.find?_some h
  simpa using this

theorem set_state (d : Doc) (t : State) (dim : Dimension) (n : t.dim ≠ .reconciliation) :
    (d.set t).state dim = if dim = t.dim then t else d.state dim := by
  cases t <;> first | exact absurd rfl n | (cases dim <;> rfl)

theorem set_rest (d : Doc) (t : State) : (d.set t).org = d.org ∧ (d.set t).id = d.id ∧ (d.set t).digest = d.digest
    ∧ (d.set t).links = d.links ∧ (d.set t).lines = d.lines ∧ (d.set t).amount = d.amount
    ∧ (d.set t).consultedAt = d.consultedAt := by
  cases t <;> simp [Doc.set, State.dim]

/-- Everything that an accepted command proves about what was there and what is there after it. -/
structure Changed (d d' : Doc) (dim : Dimension) (f t : State) (at_ : Option Int) : Prop where
  before : d.state dim = f ∧ f.dim = dim
  table : t ∈ allowed f ∧ t.dim = dim ∧ dim ≠ .reconciliation
  states : ∀ x, d'.state x = if x = dim then t else d.state x
  rest : d'.org = d.org ∧ d'.id = d.id ∧ d'.digest = d.digest ∧ d'.links = d.links ∧ d'.lines = d.lines
    ∧ d'.amount = d.amount
  time : (dim = .fiscal ∧ ∃ now, at_ = some now ∧ d'.consultedAt = some now
      ∧ ∀ old, d.consultedAt = some old → old < now)
    ∨ (dim ≠ .fiscal ∧ at_ = none ∧ d'.consultedAt = d.consultedAt)

theorem changed {d d' : Doc} {dim : Dimension} {f t : String} {at_ : Option Int} (h : change d dim f t at_ = .ok d') :
    ∃ from_ to_, from_.code = f ∧ to_.code = t ∧ Changed d d' dim from_ to_ at_ := by
  unfold change at h
  split at h
  · rename_i from_ to_ rf rt
    have rf := read_ok rf
    have rt := read_ok rt
    iterate 5 (split at h; · simp at h)
    rename_i real present _ current known
    have current : d.state dim = from_ := by simpa using current
    have known : to_ ∈ allowed from_ := by simpa using known
    have s := fun x => set_state d to_ x (by rw [rt.1]; exact real)
    obtain ⟨r1, r2, r3, r4, r5, r6, r7⟩ := set_rest d to_
    refine ⟨from_, to_, rf.2, rt.2, ?_⟩
    by_cases fiscal : dim = .fiscal
    · subst fiscal
      cases at_ with
      | none => simp at present
      | some now =>
        simp only at h
        split at h
        · simp at h
        · rename_i later
          cases h
          refine ⟨⟨current, rf.1⟩, ⟨known, rt.1, real⟩, fun x => ?_, ⟨r1, r2, r3, r4, r5, r6⟩,
            .inl ⟨rfl, now, rfl, rfl, ?_⟩⟩
          · have := s x
            rw [rt.1] at this
            rw [← this]
            cases x <;> rfl
          · intro old e
            simpa [e] using later
    · cases at_ with
      | some now => simp [fiscal] at present
      | none =>
        have : d' = d.set to_ := by cases dim <;> simp_all
        subst this
        refine ⟨⟨current, rf.1⟩, ⟨known, rt.1, real⟩, fun x => ?_, ⟨r1, r2, r3, r4, r5, r6⟩, .inr ⟨fiscal, rfl, r7⟩⟩
        rw [s x, rt.1]
  · simp at h

/-- What an allocation proves: whose costs, linked, once each, and inside the amount. -/
structure Fits (d : Doc) (lines : List (Target × Nat)) : Prop where
  known : ∀ l ∈ lines, l.1.org = d.org ∧ l.1.kind = .expense ∧ l.1 ∈ d.links ∧ 1 ≤ l.2 ∧ l.2 ≤ maxTotal
  once : (lines.map (·.1)).Nodup
  inside : ∃ amount, d.amount = some amount ∧ sum lines ≤ amount

theorem claim_ok {d : Doc} {seen : List Target} {t : Target} (h : claim d seen t = none) :
    t ∉ seen ∧ t.kind = .expense ∧ t ∈ d.links := by
  unfold claim at h
  repeat (split at h; · simp at h)
  split at h
  · rename_i a b c; exact ⟨a, by simpa using b, c⟩
  · simp at h

theorem lines_ok {d : Doc} {todo : List (Target × Int)} {seen : List Target} {lines : List (Target × Nat)}
    (h : checkLines d seen todo = .ok lines) :
    (∀ l ∈ lines, l.1.org = d.org ∧ l.1.kind = .expense ∧ l.1 ∈ d.links ∧ 1 ≤ l.2 ∧ l.2 ≤ maxTotal)
      ∧ (lines.map (·.1)).Nodup ∧ (∀ l ∈ lines, l.1 ∉ seen) ∧ lines = todo.map fun l => (l.1, l.2.toNat) := by
  induction todo generalizing seen lines with
  | nil => simp only [checkLines] at h; cases h; simp
  | cons l rest ih =>
    obtain ⟨t, n⟩ := l
    simp only [checkLines] at h
    split at h
    · simp at h
    · rename_i mine
      split at h
      · simp at h
      · rename_i range
        split at h
        · simp at h
        · rename_i free
          split at h
          · simp at h
          · rename_i more ok
            cases h
            obtain ⟨a, b, c, e⟩ := ih ok
            have f := claim_ok free
            refine ⟨?_, ?_, ?_, by simp [e]⟩
            · intro l mem
              rcases List.mem_cons.mp mem with rfl | mem
              · exact ⟨by simpa using mine, f.2.1, f.2.2, by simp only; omega, by simp only; omega⟩
              · exact a l mem
            · simp only [List.map_cons, List.nodup_cons]
              refine ⟨fun mem => ?_, b⟩
              obtain ⟨l, ml, el⟩ := List.mem_map.mp mem
              exact c l ml (by simp [el])
            · intro l mem
              rcases List.mem_cons.mp mem with rfl | mem
              · exact f.1
              · exact fun s => c l mem (List.mem_cons_of_mem _ s)

theorem allocated {d d' : Doc} {todo : List (Target × Int)} (h : allocate d todo = .ok d') :
    d' = { d with lines := d'.lines } ∧ Fits d d'.lines ∧ d'.lines = todo.map fun l => (l.1, l.2.toNat) := by
  unfold allocate at h
  split at h
  · simp at h
  · rename_i amount known
    split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i lines ok
        split at h
        · simp at h
        · rename_i room
          cases h
          have r := lines_ok ok
          exact ⟨rfl, ⟨r.1, r.2.1, amount, known, by simpa using room⟩, r.2.2.2⟩

theorem splitted {d d' : Doc} {targets : List Target} (h : split d targets = .ok d') :
    ∃ amount, d.amount = some amount ∧ targets ≠ []
      ∧ allocate d ((parts amount targets).map fun p => (p.1, (p.2 : Int))) = .ok d' := by
  unfold split at h
  split at h
  · simp at h
  · rename_i amount known
    split at h
    · simp at h
    · rename_i shape
      split at h
      · simp at h
      · exact ⟨amount, known, by simp only [not_or] at shape; exact shape.1, h⟩

/-- Every accepted act is a change of one state, or it leaves the five commanded states alone. -/
inductive Did (d d' : Doc) : Act → Prop
  | moved {dim f t at_} (from_ to_ : State) (named : from_.code = f ∧ to_.code = t)
      (c : Changed d d' dim from_ to_ at_) : Did d d' (.step (.move dim f t at_))
  | valued {n : Int} (range : 0 ≤ n ∧ n ≤ maxTotal) (e : d' = { d with amount := some n.toNat }) :
      Did d d' (.step (.amount n))
  | linked {org kind id} (t : Target) (mine : t.org = d.org) (fresh : t ∉ d.links)
      (e : d' = { d with links := d.links ++ [t] }) : Did d d' (.step (.link org kind id))
  | allocated {s} (kind : (∃ l, s = .allocate l) ∨ ∃ l, s = .split l) (fits : Fits d d'.lines)
      (e : d' = { d with lines := d'.lines }) : Did d d' (.step s)
  | replaced {new} (was : d.storage = .stored ∨ d.storage = .quarantined)
      (e : d' = { d with storage := .replaced, replacedBy := some new.id }) : Did d d' (.replacedBy new)
  | successor {old} (was : d.storage = .stored) (e : d' = { d with replaces := some old.id }) :
      Did d d' (.replaces old)

theorem replace_ok {old new : Doc} {r : Doc × Doc} (h : replace old new = .ok r) :
    old.org = new.org ∧ old.id ≠ new.id ∧ new.replaces = none ∧ (old.storage = .stored ∨ old.storage = .quarantined)
      ∧ new.storage = .stored ∧ r.1 = { old with storage := .replaced, replacedBy := some new.id }
      ∧ r.2 = { new with replaces := some old.id } := by
  unfold replace at h
  iterate 4 (split at h; · simp at h)
  rename_i org id free stage
  cases h
  simp only [not_or, not_and, Decidable.not_not] at stage
  refine ⟨by simpa using org, id, by simpa using free, ?_, stage.2, rfl, rfl⟩
  by_cases s : old.storage = .stored
  · exact .inl s
  · exact .inr (stage.1 s)

theorem did {d d' : Doc} {a : Act} (h : act d a = .ok d') : Did d d' a := by
  cases a with
  | step s =>
    cases s with
    | move dim f t at_ => obtain ⟨from_, to_, a, b, c⟩ := changed h; exact .moved from_ to_ ⟨a, b⟩ c
    | amount n =>
      simp only [act, step] at h
      split at h
      · simp at h
      · cases h; exact .valued (by omega) rfl
    | link org kind id =>
      simp only [act, step] at h
      split at h
      · iterate 2 (split at h; · simp at h)
        rename_i mine fresh
        cases h
        exact .linked _ (by simpa using mine) fresh rfl
      · simp at h
    | allocate lines => have r := allocated h; exact .allocated (.inl ⟨_, rfl⟩) r.2.1 r.1
    | split targets =>
      obtain ⟨_, _, _, ok⟩ := splitted h
      have r := allocated ok
      exact .allocated (.inr ⟨_, rfl⟩) r.2.1 r.1
  | replacedBy new =>
    simp only [act] at h
    cases e : replace d new with
    | error x => simp [e, Except.map] at h
    | ok r =>
      have o := replace_ok e
      simp only [e, Except.map] at h
      cases h
      exact .replaced o.2.2.2.1 o.2.2.2.2.2.1
  | replaces old =>
    simp only [act] at h
    cases e : replace old d with
    | error x => simp [e, Except.map] at h
    | ok r =>
      have o := replace_ok e
      simp only [e, Except.map] at h
      cases h
      exact .successor o.2.2.2.2.1 o.2.2.2.2.2.2

/-! ### The original (B-BR-EMP-185) -/

/-- Whatever happens to a document, it stays the document of the same organization, with the same number and the same
original. -/
@[rule "B-BR-EMP-185"]
theorem the_original_never_changes (acts : List Act) (d : Doc) :
    (run acts d).org = d.org ∧ (run acts d).id = d.id ∧ (run acts d).digest = d.digest := by
  refine run_keeps (P := fun a b => b.org = a.org ∧ b.id = a.id ∧ b.digest = a.digest) (fun _ => ⟨rfl, rfl, rfl⟩)
    (fun _ _ _ x y => ⟨y.1.trans x.1, y.2.1.trans x.2.1, y.2.2.trans x.2.2⟩) (fun d a d' h => ?_) acts d
  cases did h with
  | moved _ _ _ c => exact ⟨c.rest.1, c.rest.2.1, c.rest.2.2.1⟩
  | valued _ e => rw [e]; simp
  | linked _ _ _ e => rw [e]; simp
  | allocated _ _ e => rw [e]; simp
  | replaced _ e => rw [e]; simp
  | successor _ e => rw [e]; simp

/-- A replacement is another stored document of the same organization, and the first of its own original. Each one names
the other, and nothing of either is lost. -/
@[rule "B-BR-EMP-185"]
theorem a_replacement_keeps_both_documents (old new old' new' : Doc) (h : replace old new = .ok (old', new')) :
    old.org = new.org ∧ old.id ≠ new.id ∧ new.storage = .stored ∧ (old.storage = .stored ∨ old.storage = .quarantined)
      ∧ old'.storage = .replaced ∧ old'.replacedBy = some new'.id ∧ new'.replaces = some old'.id
      ∧ (old'.digest, old'.links, old'.lines) = (old.digest, old.links, old.lines)
      ∧ (new'.digest, new'.links, new'.lines, new'.storage) = (new.digest, new.links, new.lines, new.storage) := by
  obtain ⟨a, b, _, c, d, e, f⟩ := replace_ok h
  simp only at e f
  subst e; subst f
  exact ⟨a, b, d, c, rfl, rfl, rfl, rfl, rfl⟩

/-! ### Six separate states (B-BR-EMP-186) -/

/-- One act changes one state at most. -/
@[rule "B-BR-EMP-186"]
theorem one_act_changes_one_state_at_most (d d' : Doc) (a : Act) (h : act d a = .ok d') :
    ∃ dim, ∀ other, other ≠ dim → d'.state other = d.state other := by
  cases did h with
  | moved from_ to_ _ c =>
    exact ⟨from_.dim, fun x n => by rw [c.states x, ite_eq_right (by rw [← c.before.2]; exact n)]⟩
  | valued _ e => exact ⟨.reconciliation, fun x n => by rw [e]; cases x <;> first | rfl | exact absurd rfl n⟩
  | linked _ _ _ e => exact ⟨.storage, fun x _ => by rw [e]; cases x <;> rfl⟩
  | allocated _ _ e => exact ⟨.reconciliation, fun x n => by rw [e]; cases x <;> first | rfl | exact absurd rfl n⟩
  | replaced _ e => exact ⟨.storage, fun x n => by rw [e]; cases x <;> first | rfl | exact absurd rfl n⟩
  | successor _ e => exact ⟨.storage, fun x _ => by rw [e]; cases x <;> rfl⟩

/-- Nothing but its own command changes one of these states: no upload, extraction, allocation, link or replacement
makes a document checked by a person or authorized by the tax office. -/
@[rule "B-BR-EMP-186"]
theorem a_check_is_only_what_its_own_command_said (d d' : Doc) (a : Act) (h : act d a = .ok d') (dim : Dimension)
    (own : dim ≠ .storage ∧ dim ≠ .reconciliation) (new : d'.state dim ≠ d.state dim) :
    ∃ f t at_, a = .step (.move dim f t at_) ∧ (d'.state dim).code = t := by
  cases did h with
  | @moved dim' f t at_ from_ to_ named c =>
    by_cases e : dim = dim'
    · subst e; exact ⟨f, t, at_, rfl, by rw [c.states]; simpa using named.2⟩
    · exact absurd (by rw [c.states, ite_eq_right e]) new
  | valued _ e => exact absurd (by rw [e]; cases dim <;> first | rfl | exact absurd rfl own.2) new
  | linked _ _ _ e => exact absurd (by rw [e]; cases dim <;> rfl) new
  | allocated _ _ e => exact absurd (by rw [e]; cases dim <;> first | rfl | exact absurd rfl own.2) new
  | replaced _ e => exact absurd (by rw [e]; cases dim <;> first | rfl | exact absurd rfl own.1) new
  | successor _ e => exact absurd (by rw [e]; cases dim <;> rfl) new

/-- A state always is one of its own dimension, for the whole life of a document. -/
@[rule "B-BR-EMP-186"]
theorem a_state_is_of_its_own_dimension (acts : List Act) (org id : Nat) (digest : String) (dim : Dimension) :
    ((run acts { org, id, digest }).state dim).dim = dim := by
  have := run_keeps (P := fun a b => (∀ x, (a.state x).dim = x) → ∀ x, (b.state x).dim = x) (fun _ h => h)
    (fun _ _ _ x y h => y (x h)) (fun d a d' h good x => ?_) acts { org, id, digest }
  · exact this (by intro x; cases x <;> rfl) dim
  · have rec_ : ∀ d : Doc, d.reconciliation.dim = .reconciliation := by
      intro d; unfold Doc.reconciliation; repeat (split; · rfl)
      rfl
    have kept {e : Doc} (a : e.storage = d.storage) (b : e.extraction = d.extraction) (c : e.structure_ = d.structure_)
        (f : e.conference = d.conference) (g : e.fiscal = d.fiscal) (x : Dimension) : (e.state x).dim = x := by
      cases x with
      | storage => simp only [Doc.state, a]; exact good .storage
      | reconciliation => exact rec_ _
      | extraction => simp only [Doc.state, b]; exact good .extraction
      | structure_ => simp only [Doc.state, c]; exact good .structure_
      | conference => simp only [Doc.state, f]; exact good .conference
      | fiscal => simp only [Doc.state, g]; exact good .fiscal
    cases did h with
    | moved from_ to_ _ c =>
      rw [c.states]
      split
      · rename_i e; rw [e]; exact c.table.2.1
      · exact good x
    | valued _ e => exact kept (by rw [e]) (by rw [e]) (by rw [e]) (by rw [e]) (by rw [e]) x
    | linked _ _ _ e => subst e; exact kept rfl rfl rfl rfl rfl x
    | allocated _ _ e => exact kept (by rw [e]) (by rw [e]) (by rw [e]) (by rw [e]) (by rw [e]) x
    | replaced _ e =>
      rw [e]
      cases x with
      | storage => rfl
      | reconciliation => exact rec_ _
      | extraction => exact good .extraction
      | structure_ => exact good .structure_
      | conference => exact good .conference
      | fiscal => exact good .fiscal
    | successor _ e => subst e; exact kept rfl rfl rfl rfl rfl x

/-! ### Commands with the expected state (B-BR-EMP-187) -/

/-- A command has effect only on the state that it expects: two people who decide on the same state never both win,
unless the second one starts from what the first one decided. -/
@[rule "B-BR-EMP-187"]
theorem a_command_must_name_the_present_state (d d' : Doc) (dim : Dimension) (f t : String) (at_ : Option Int)
    (h : act d (.step (.move dim f t at_)) = .ok d') : (d.state dim).code = f ∧ (d'.state dim).code = t := by
  cases did h with
  | moved from_ to_ named c => exact ⟨by rw [c.before.1]; exact named.1, by rw [c.states]; simpa using named.2⟩
  | allocated kind => rcases kind with ⟨_, e⟩ | ⟨_, e⟩ <;> simp at e

/-- A failed or deleted original stays so for ever. -/
@[rule "B-BR-EMP-187"]
theorem a_failed_or_deleted_original_is_final (acts : List Act) (d : Doc)
    (over : d.storage = .storageFailed ∨ d.storage = .deleted) : (run acts d).storage = d.storage := by
  refine run_keeps (P := fun a b => (a.storage = .storageFailed ∨ a.storage = .deleted) → b.storage = a.storage)
    (fun _ _ => rfl) (fun _ _ _ x y o => (y (by rw [x o]; exact o)).trans (x o)) (fun d a d' h over => ?_) acts d over
  cases did h with
  | @moved dim _ _ _ from_ to_ _ c =>
    have s := c.states .storage
    simp only [Doc.state] at s
    split at s
    · rename_i e
      have b := c.before.1
      have t := c.table.1
      rw [← e] at b
      simp only [Doc.state] at b
      rcases over with o | o <;> rw [← b, o] at t <;> simp [allowed] at t
    · exact s
  | valued _ e => rw [e]
  | linked _ _ _ e => rw [e]
  | allocated _ _ e => rw [e]
  | replaced was e => rcases over with o | o <;> rcases was with w | w <;> simp [o] at w
  | successor _ e => rw [e]

/-- A replaced original stays kept as replaced until it is deleted: no command makes it a current document again. -/
@[rule "B-BR-EMP-187"]
theorem a_replaced_original_never_comes_back (acts : List Act) (d : Doc) (old : d.storage = .replaced) :
    (run acts d).storage = .replaced ∨ (run acts d).storage = .deleted := by
  refine run_keeps (P := fun a b => (a.storage = .replaced ∨ a.storage = .deleted)
      → (b.storage = .replaced ∨ b.storage = .deleted)) (fun _ h => h) (fun _ _ _ x y h => y (x h))
    (fun d a d' h over => ?_) acts d (.inl old)
  cases did h with
  | @moved dim _ _ _ from_ to_ _ c =>
    have s := c.states .storage
    simp only [Doc.state] at s
    split at s
    · rename_i e
      have b := c.before.1
      have t := c.table.1
      rw [← e] at b
      simp only [Doc.state] at b
      rcases over with o | o <;> rw [← b, o] at t <;> simp [allowed] at t
      exact .inr (by rw [s, t])
    · rw [s]; exact over
  | valued _ e => rw [e]; exact over
  | linked _ _ _ e => rw [e]; exact over
  | allocated _ _ e => rw [e]; exact over
  | replaced _ e => rw [e]; exact .inl rfl
  | successor _ e => rw [e]; exact over

/-- A document becomes replaced only by a replacement, never by a command. -/
@[rule "B-BR-EMP-187"]
theorem only_a_replacement_makes_a_document_replaced (d d' : Doc) (s : Step) (h : act d (.step s) = .ok d')
    (before : d.storage ≠ .replaced) : d'.storage ≠ .replaced := by
  cases did h with
  | moved from_ to_ _ c =>
    have s := c.states .storage
    simp only [Doc.state] at s
    split at s
    · rw [s]
      have t := c.table.1
      intro e
      rw [e] at t
      cases from_ <;> simp [allowed] at t
    · rw [s]; exact before
  | valued _ e => rw [e]; exact before
  | linked _ _ _ e => rw [e]; exact before
  | allocated _ _ e => rw [e]; exact before

/-- Once the tax office was asked, a document never becomes "not consulted" again, and an older answer never takes the
place of a later one. -/
@[rule "B-BR-EMP-187"]
theorem a_consultation_is_never_undone_by_an_older_one (acts more : List Act) (org id : Nat) (digest : String) :
    let d := run acts { org, id, digest }
    let e := run more d
    (d.fiscal ≠ .notConsulted ↔ d.consultedAt.isSome) ∧ (∀ x, d.consultedAt = some x →
      ∃ y, e.consultedAt = some y ∧ x ≤ y ∧ (y = x → e.fiscal = d.fiscal)) := by
  intro d e
  have grows : ∀ a b : Doc, ∀ x, act a x = .ok b → (∀ y, a.consultedAt = some y → ∃ z, b.consultedAt = some z ∧ y ≤ z
      ∧ (z = y → b.fiscal = a.fiscal)) ∧ ((a.fiscal ≠ .notConsulted ↔ a.consultedAt.isSome)
        → (b.fiscal ≠ .notConsulted ↔ b.consultedAt.isSome)) := by
    intro a b x h
    have same : b.consultedAt = a.consultedAt → b.fiscal = a.fiscal → (∀ y, a.consultedAt = some y →
        ∃ z, b.consultedAt = some z ∧ y ≤ z ∧ (z = y → b.fiscal = a.fiscal))
        ∧ ((a.fiscal ≠ .notConsulted ↔ a.consultedAt.isSome) → (b.fiscal ≠ .notConsulted ↔ b.consultedAt.isSome)) := by
      intro c f
      rw [c, f]
      exact ⟨fun y e => ⟨y, e, Int.le_refl _, fun _ => rfl⟩, fun h => h⟩
    cases did h with
    | moved from_ to_ _ c =>
      have s := c.states .fiscal
      simp only [Doc.state] at s
      rcases c.time with ⟨rfl, now, _, set, later⟩ | ⟨n, _, set⟩
      · refine ⟨fun y e => ⟨now, set, Int.le_of_lt (later y e), fun z => absurd (later y e) (by omega)⟩, fun _ => ?_⟩
        have t := c.table.1
        have b := c.before.2
        rw [ite_eq_left rfl] at s
        rw [s, set]
        simp only [Option.isSome_some, iff_true]
        intro e
        rw [e] at t
        cases from_ <;> simp [allowed] at t
      · rw [ite_eq_right (fun x => n x.symm)] at s
        exact same set s
    | valued _ e => exact same (by rw [e]) (by rw [e])
    | linked _ _ _ e => exact same (by rw [e]) (by rw [e])
    | allocated _ _ e => exact same (by rw [e]) (by rw [e])
    | replaced _ e => exact same (by rw [e]) (by rw [e])
    | successor _ e => exact same (by rw [e]) (by rw [e])
  constructor
  · exact run_keeps (P := fun a b => (a.fiscal ≠ .notConsulted ↔ a.consultedAt.isSome)
      → (b.fiscal ≠ .notConsulted ↔ b.consultedAt.isSome)) (fun _ h => h) (fun _ _ _ x y h => y (x h))
      (fun a x b h => (grows a b x h).2) acts { org, id, digest } (by simp)
  · refine run_keeps (P := fun a b => ∀ x, a.consultedAt = some x → ∃ y, b.consultedAt = some y ∧ x ≤ y
      ∧ (y = x → b.fiscal = a.fiscal)) (fun a x h => ⟨x, h, Int.le_refl _, fun _ => rfl⟩) ?_
      (fun a x b h => (grows a b x h).1) more d
    intro a b c f g x hx
    obtain ⟨y, hy, xy, sy⟩ := f x hx
    obtain ⟨z, hz, yz, sz⟩ := g y hy
    exact ⟨z, hz, by omega, fun e => (sz (by omega)).trans (sy (by omega))⟩

/-! ### Links (B-BR-EMP-188) -/

/-- Every link of a document is of its own organization and is there once; links are only added, at the end. -/
@[rule "B-BR-EMP-188"]
theorem links_are_owned_and_unique (acts more : List Act) (org id : Nat) (digest : String) :
    let d := run acts { org, id, digest }
    (∀ t ∈ d.links, t.org = org) ∧ d.links.Nodup ∧ d.links <+: (run more d).links := by
  intro d
  have one : ∀ a x b, act a x = .ok b → b.org = a.org ∧ (b.links = a.links
      ∨ ∃ t, t.org = a.org ∧ t ∉ a.links ∧ b.links = a.links ++ [t]) := by
    intro a x b h
    cases did h with
    | moved _ _ _ c => exact ⟨c.rest.1, .inl c.rest.2.2.2.1⟩
    | valued _ e => rw [e]; exact ⟨rfl, .inl rfl⟩
    | linked t mine fresh e => rw [e]; exact ⟨rfl, .inr ⟨t, mine, fresh, rfl⟩⟩
    | allocated _ _ e => rw [e]; exact ⟨rfl, .inl rfl⟩
    | replaced _ e => rw [e]; exact ⟨rfl, .inl rfl⟩
    | successor _ e => rw [e]; exact ⟨rfl, .inl rfl⟩
  have good := run_keeps (P := fun a b => ((∀ t ∈ a.links, t.org = a.org) ∧ a.links.Nodup)
      → ((∀ t ∈ b.links, t.org = b.org) ∧ b.links.Nodup)) (fun _ h => h) (fun _ _ _ x y h => y (x h))
    (fun a x b h g => by
      obtain ⟨o, l | ⟨t, mine, fresh, l⟩⟩ := one a x b h
      · rw [o, l]; exact g
      · rw [o, l]
        refine ⟨fun y m => ?_, List.nodup_append.mpr ⟨g.2, by simp, ?_⟩⟩
        · rcases List.mem_append.mp m with m | m
          · exact g.1 y m
          · rw [List.mem_singleton.mp m]; exact mine
        · intro y my z mz e
          rw [List.mem_singleton.mp mz] at e
          exact fresh (e ▸ my)) acts { org, id, digest } ⟨by simp, by simp⟩
  have mine := (the_original_never_changes acts { org, id, digest }).1
  refine ⟨fun t m => (good.1 t m).trans mine, good.2, ?_⟩
  refine run_keeps (P := fun a b => a.links <+: b.links) (fun _ => List.prefix_refl _)
    (fun _ _ _ => List.IsPrefix.trans) (fun a x b h => ?_) more d
  rcases (one a x b h).2 with l | ⟨t, _, _, l⟩
  · rw [l]; exact List.prefix_refl _
  · rw [l]; exact List.prefix_append _ _

/-- A link says nothing about the document and moves no money. -/
@[rule "B-BR-EMP-188"]
theorem a_link_changes_no_state_and_no_amount (d d' : Doc) (org : Nat) (kind : String) (id : Option Nat)
    (h : act d (.step (.link org kind id)) = .ok d') :
    (∀ dim, d'.state dim = d.state dim) ∧ d'.amount = d.amount ∧ d'.lines = d.lines := by
  cases did h with
  | linked t _ _ e => rw [e]; exact ⟨fun dim => by cases dim <;> rfl, rfl, rfl⟩
  | allocated k => rcases k with ⟨_, e⟩ | ⟨_, e⟩ <;> simp at e

/-! ### Allocation (B-BR-EMP-189) -/

/-- What is recorded for a document always is for linked costs of its own organization, once each; and when it was
recorded it fitted the amount. -/
@[rule "B-BR-EMP-189"]
theorem an_allocation_never_passes_the_amount (d d' : Doc) (s : Step) (h : act d (.step s) = .ok d')
    (kind : (∃ l, s = .allocate l) ∨ ∃ l, s = .split l) : Fits d' d'.lines ∧ d'.reconciliation ≠ .over := by
  have key : ∀ d d' : Doc, Fits d d'.lines → d' = { d with lines := d'.lines } → Fits d' d'.lines
      ∧ d'.reconciliation ≠ .over := by
    intro d d' fits e
    have f : Fits d' d'.lines := by
      have o : d'.org = d.org := by rw [e]
      have l : d'.links = d.links := by rw [e]
      have a : d'.amount = d.amount := by rw [e]
      exact ⟨by rw [o, l]; exact fits.known, fits.once, by rw [a]; exact fits.inside⟩
    refine ⟨f, ?_⟩
    obtain ⟨amount, known, fit⟩ := f.inside
    unfold Doc.reconciliation
    rw [known]
    simp only [Option.getD_some]
    repeat (split; · simp)
    omega
  cases did h with
  | allocated _ fits e => exact key d d' fits e
  | moved => rcases kind with ⟨_, e⟩ | ⟨_, e⟩ <;> simp at e
  | valued => rcases kind with ⟨_, e⟩ | ⟨_, e⟩ <;> simp at e
  | linked => rcases kind with ⟨_, e⟩ | ⟨_, e⟩ <;> simp at e

/-- More than the amount is allocated only after the amount itself was corrected to less. -/
@[rule "B-BR-EMP-189"]
theorem only_a_lower_amount_makes_too_much (d d' : Doc) (a : Act) (h : act d a = .ok d')
    (over : d'.reconciliation = .over) (before : d.reconciliation ≠ .over) :
    ∃ n, a = .step (.amount n) ∧ n.toNat < sum d.lines := by
  cases did h with
  | moved _ _ _ c =>
    exfalso; apply before; rw [← over]; unfold Doc.reconciliation; rw [c.rest.2.2.2.2.1, c.rest.2.2.2.2.2]
  | @valued n _ e =>
    refine ⟨n, rfl, ?_⟩
    rw [e] at over
    simp only [Doc.reconciliation, Option.getD_some] at over
    split at over
    · simp at over
    · split at over
      · simp at over
      · split at over
        · simp at over
        · omega
  | linked _ _ _ e => rw [e] at over; exact absurd over before
  | allocated kind fits e => exact absurd over (an_allocation_never_passes_the_amount d d' _ h kind).2
  | replaced _ e => rw [e] at over; exact absurd over before
  | successor _ e => rw [e] at over; exact absurd over before

theorem parts_sum (amount : Nat) (targets : List Target) (some_ : targets ≠ []) :
    sum (parts amount targets) = amount := by
  have basis : 0 < Money.total (((List.range targets.length).map (·, 1)).map (·.2)) := by
    have len : 0 < targets.length := List.length_pos_iff.mpr some_
    simp only [Money.total, List.map_map]
    cases e : targets.length with
    | zero => omega
    | succ n => simp [List.range_succ]
  have total := Money.the_parts_sum_exactly_to_the_amount amount _ basis
  have inside : ∀ p ∈ divide amount ((List.range targets.length).map (·, 1)), p.1 < targets.length := by
    intro p m
    obtain ⟨l, ml, e, _⟩ := Money.a_part_is_its_floor_or_one_centavo_more _ _ p m
    obtain ⟨i, mi, rfl⟩ := List.mem_map.mp ml
    rw [e]; simpa using mi
  have keep : ∀ l : List (Nat × Nat), (∀ p ∈ l, p.1 < targets.length) →
      sum (l.filterMap fun p => if p.2 = 0 then none else targets[p.1]?.map (·, p.2)) = (l.map (·.2)).sum := by
    intro l
    induction l with
    | nil => intro _; rfl
    | cons p rest ih =>
      intro inside
      have ih := ih fun q m => inside q (List.mem_cons_of_mem _ m)
      have here := inside p List.mem_cons_self
      by_cases z : p.2 = 0
      · rw [List.filterMap_cons_none (by simp [z]), ih]
        simp [z]
      · rw [List.filterMap_cons_some (b := (targets[p.1], p.2)) (by simp [z, here])]
        simp only [sum, List.map_cons, List.sum_cons] at ih ⊢
        rw [ih]
  exact (keep _ inside).trans total

/-- An even split gives the whole amount away, to the centavo, and two parts of it never differ by more than one. -/
@[rule "B-BR-EMP-189"]
theorem an_even_split_gives_exactly_the_amount (d d' : Doc) (targets : List Target)
    (h : act d (.step (.split targets)) = .ok d') :
    d.amount = some (sum d'.lines) ∧ (0 < sum d'.lines → d'.reconciliation = .reconciled)
      ∧ ∀ a ∈ d'.lines, ∀ b ∈ d'.lines, a.2 ≤ b.2 + 1 := by
  obtain ⟨amount, known, some_, ok⟩ := splitted h
  obtain ⟨e, _, l⟩ := allocated ok
  have l : d'.lines = parts amount targets := by
    rw [l, List.map_map]
    exact List.map_id _
  have total : sum d'.lines = amount := by rw [l]; exact parts_sum amount targets some_
  have a' : d'.amount = some amount := by rw [e]; exact known
  refine ⟨by rw [total]; exact known, fun pos => ?_, ?_⟩
  · simp only [Doc.reconciliation, a', Option.getD_some, total]
    rw [total] at pos
    rw [ite_eq_right (by omega), ite_eq_right (by omega)]
    simp
  · have part : ∀ x ∈ d'.lines, x.2 = amount / targets.length ∨ x.2 = amount / targets.length + 1 := by
      intro x m
      rw [l] at m
      obtain ⟨p, mp, e⟩ := List.mem_filterMap.mp m
      split at e
      · simp at e
      · obtain ⟨t, _, rfl⟩ := Option.map_eq_some_iff.mp e
        obtain ⟨w, mw, _, r⟩ := Money.a_part_is_its_floor_or_one_centavo_more _ _ p mp
        obtain ⟨i, _, rfl⟩ := List.mem_map.mp mw
        have all : Money.total (((List.range targets.length).map (·, 1)).map (·.2)) = targets.length := by
          have ones : (fun x : Nat × Nat => x.2) ∘ (fun x : Nat => (x, 1)) = fun _ => 1 := rfl
          rw [Money.total, List.map_map, ones, List.map_const']
          simp
        rw [all, Nat.mul_one] at r
        exact r
    intro a ma b mb
    rcases part a ma with x | x <;> rcases part b mb with y | y <;> omega

/-! ### Cases for the code -/

def Target.json (t : Target) : Json := Json.mkObj [("org", t.org), ("kind", t.kind.code), ("id", t.id)]

def int (value : Option Int) : Json := match value with | none => Json.null | some n => Json.num (JsonNumber.fromInt n)

/-- `many` stands for that many costs in a row, too long to write. -/
def Step.json : Step → Json
  | .move dim f t at_ => Json.mkObj [("do", "MOVE"), ("dimension", dim.code), ("from", f), ("to", t), ("at", int at_)]
  | .amount n => Json.mkObj [("do", "AMOUNT"), ("value", int (some n))]
  | .link org kind id => Json.mkObj [("do", "LINK"), ("org", org), ("kind", kind), ("id", toJson id)]
  | .allocate lines => Json.mkObj [("do", "ALLOCATE"), ("targets", toJson (lines.map fun l => l.1.json)),
      ("centavos", Json.arr (lines.map fun l => int (some l.2)).toArray)]
  | .split targets => Json.mkObj [("do", "SPLIT"), ("targets", toJson (targets.map Target.json))]

def dimensions : List Dimension := [.storage, .extraction, .structure_, .conference, .reconciliation, .fiscal]

def Doc.show (d : Doc) : String :=
  " ".intercalate (dimensions.map fun dim => (d.state dim).code) ++ s!" {sum d.lines} "
    ++ (match d.amount with | none => "-" | some n => toString ((n : Int) - sum d.lines))

def life (d : Doc) : List Step → List String × Doc
  | [] => ([], d)
  | s :: rest =>
    let (code, next) := match step d s with | .ok d' => ("OK", d') | .error e => (e.code, d)
    let (more, last) := life next rest
    (s!"{code} {next.show}" :: more, last)

def lifeCase (steps : List Step) : Json :=
  let (answers, d) := life { org := 1, id := 1, digest := "" } steps
  vector (Json.mkObj [("steps", toJson (steps.map Step.json))]) (Json.mkObj [("answers", toJson answers),
    ("links", toJson (d.links.map fun t => s!"{t.kind.code} {t.id}")),
    ("lines", toJson (d.lines.map fun l => s!"{l.1.kind.code} {l.1.id} {l.2}"))])

def move (f t : State) (at_ : Option Int := none) : Step := .move t.dim f.code t.code at_

/-- How a document gets to a state, for each state that a command can give. -/
def path : State → List Step
  | .received => [move .uploading .received] | .storageFailed => [move .uploading .storageFailed]
  | .stored => [move .uploading .received, move .received .stored]
  | .quarantined => [move .uploading .received, move .received .quarantined]
  | .deleted => [move .uploading .received, move .received .stored, move .stored .deleted]
  | .pending => [move .none_ .pending] | .done => [move .none_ .pending, move .pending .done]
  | .extractionFailed => [move .none_ .pending, move .pending .extractionFailed]
  | .unchecked => [move .notApplicable .unchecked]
  | .structureOk => [move .notApplicable .unchecked, move .unchecked .structureOk]
  | .structureInvalid => [move .notApplicable .unchecked, move .unchecked .structureInvalid]
  | .conferredOk => [move .unconferred .conferredOk] | .divergent => [move .unconferred .divergent]
  | .illegible => [move .unconferred .illegible]
  | .authorized => [move .notConsulted .authorized (some 100)]
  | .cancelled => [move .notConsulted .cancelled (some 100)]
  | .unavailable => [move .notConsulted .unavailable (some 100)]
  | _ => []

def reachable : List State := State.all.filter fun s => s.dim != .reconciliation && s != .replaced

/-- Every pair of states of a dimension, from where the document really is. -/
def moveCases : List Json := reachable.flatMap fun f =>
  (State.all.filter fun t => t.dim == f.dim).map fun t =>
    lifeCase (path f ++ [.move f.dim f.code t.code (if f.dim = .fiscal then some 101 else none)])

def tokenCases : List Json :=
  let one (dim : Dimension) (f t : String) (at_ : Option Int := none) : Json := lifeCase [.move dim f t at_]
  (["", "received", " RECEIVED", "RECEIVED ", "VALIDATED", "PENDING", "CONFERRED_OK", "RECEIVED"].flatMap fun t =>
      [one .storage "UPLOADING" t, one .storage t "UPLOADING"])
  ++ (State.all.filter fun s => s.dim == .reconciliation).map (fun t => one .reconciliation "UNALLOCATED" t.code)
  ++ [ one .reconciliation "UNALLOCATED" "STORED", one .reconciliation "UNALLOCATED" "RECONCILED" (some 5),
    -- The expected state is not the present one.
    one .storage "RECEIVED" "STORED", one .extraction "PENDING" "DONE", one .structure_ "UNCHECKED" "STRUCTURE_OK",
    one .conference "DIVERGENT" "UNCONFERRED", one .fiscal "AUTHORIZED_AS_OF" "CANCELLED_AS_OF" (some 5),
    one .fiscal "AUTHORIZED_AS_OF" "NOT_CONSULTED" (some 5), one .storage "STORED" "RECEIVED",
    -- An instant belongs to a consultation, and to nothing else.
    one .fiscal "NOT_CONSULTED" "AUTHORIZED_AS_OF", one .storage "UPLOADING" "RECEIVED" (some 5),
    one .fiscal "NOT_CONSULTED" "AUTHORIZED_AS_OF" (some (-62135596800)),
    one .fiscal "NOT_CONSULTED" "AUTHORIZED_AS_OF" (some (-62135596801)),
    one .fiscal "NOT_CONSULTED" "AUTHORIZED_AS_OF" (some 253402300799),
    one .fiscal "NOT_CONSULTED" "AUTHORIZED_AS_OF" (some 253402300800) ]
  ++ ([99, 100, 101] : List Int).map (fun at_ => lifeCase
      [move .notConsulted .authorized (some 100), move .authorized .cancelled (some at_),
        move .authorized .authorized (some 102)])
  ++ [lifeCase [move .uploading .received, move .none_ .pending, move .unconferred .conferredOk, move .pending .done,
        move .notApplicable .unchecked, move .received .quarantined, move .notConsulted .unavailable (some 7),
        move .unchecked .structureInvalid, move .conferredOk .divergent, move .quarantined .deleted]]

def cost (id : Nat) : Target := ⟨1, .expense, id⟩
def linkOf (t : Target) : Step := .link t.org t.kind.code (some t.id)

def linkCases : List Json :=
  Kind.all.map (fun k => lifeCase [linkOf ⟨1, k, 5⟩, linkOf ⟨1, k, 5⟩, linkOf ⟨1, k, 6⟩, linkOf ⟨1, .asset, 5⟩])
  ++ [ lifeCase [.link 1 "CARD_STATEMENT" (some 5),
      .link 1 "expense" (some 5), .link 1 "" (some 5), .link 1 "EXPENSE" none],
    lifeCase [linkOf ⟨2, .expense, 5⟩, linkOf (cost 5), linkOf ⟨2, .expense, 5⟩],
    lifeCase [linkOf (cost 9), linkOf (cost 3), linkOf ⟨1, .trip, 9⟩, linkOf (cost 7)] ]

def linked : List Step := [linkOf (cost 1), linkOf (cost 2), linkOf (cost 3), linkOf ⟨1, .fueling, 4⟩]

def moneyCases : List Json :=
  let top : Int := 1000000000000
  ([-1, 0, 1, top, top + 1] : List Int).map (fun n => lifeCase [.amount n])
  ++ ([[(cost 1, 60000), (cost 2, 30000), (cost 3, 7350)], [(cost 1, 60000), (cost 2, 30000), (cost 3, 7351)], [],
      [(cost 1, 97350)], [(cost 1, 97351)], [(cost 1, 1)], [(cost 1, 0)], [(cost 1, -1)], [(cost 1, top + 1)],
      [(cost 1, 5), (cost 1, 5)], [(cost 1, 5), (cost 1, 0)], [(cost 8, 5)], [(⟨1, .fueling, 4⟩, 5)],
      [(⟨1, .trip, 9⟩, 5)], [(⟨2, .expense, 1⟩, 5)], [(⟨2, .expense, 1⟩, 0)], [(cost 8, 5), (⟨2, .expense, 1⟩, 5)]]
      : List (List (Target × Int))).flatMap (fun lines =>
        [lifeCase (linked ++ [.amount 97350, .allocate lines]),
          lifeCase (linked ++ [.amount 97350, .allocate [(cost 3, 10)], .allocate lines, .amount 97349, .amount 5])])
  ++ [ lifeCase (linked ++ [.allocate [(cost 1, 5)], .split [cost 1]]),
    lifeCase (linked ++ [.amount top, .allocate [(cost 1, top)], .allocate [(cost 1, top), (cost 2, 1)]]) ]
  ++ ([0, 1, 2, 3, 4, 100, 97350, 97351, top] : List Int).flatMap (fun n =>
      [lifeCase (linked ++ [.amount n, .split [cost 1, cost 2, cost 3]]),
        lifeCase (linked ++ [.amount n, .split [cost 3, cost 1]])])
  ++ ([[], [cost 1, cost 1], [cost 8], [⟨1, .fueling, 4⟩], [⟨2, .expense, 1⟩], [cost 8, ⟨2, .expense, 1⟩]]
      : List (List Target)).map (fun ts => lifeCase (linked ++ [.amount 90, .split ts]))

def many (n : Nat) : List Target := (List.range n).map fun i => cost (1000 + i)

/-- A thousand lines are allowed, one more is not. -/
def manyCase (n : Nat) (amount : Int) : Json :=
  let d : Doc := { org := 1, id := 1, digest := "", links := many n }
  let answer (r : Except Error Doc) : Json := match r with
    | .error e => Json.str e.code | .ok d => Json.str s!"OK {(d.lines.map (·.2)).take 3} {d.lines.length}"
  vector (Json.mkObj [("lines", n), ("amount", int (some amount))]) (match step d (.amount amount) with
    | .error e => Json.arr #[Json.str e.code]
    | .ok d => Json.arr #[answer (step d (.allocate ((many n).map (·, 1)))), answer (step d (.split (many n)))])

/-- With `later`, the old document gets these commands after the replacement, and then one more replacement. -/
def replaceCase (old new : Nat × Nat × List Step) (again : Bool := false) (later : Option (List Step) := none) :
    Json :=
  let doc (x : Nat × Nat × List Step) : Doc := (life { org := x.1, id := x.2.1, digest := "" } x.2.2).2
  let name (d : Doc) (id : Option Nat) : String := match id with | none => s!"{d.show} -" | some n => s!"{d.show} {n}"
  let write (x : Nat × Nat × List Step) : Json :=
    Json.mkObj [("org", x.1), ("id", x.2.1), ("steps", toJson (x.2.2.map Step.json))]
  let first := doc new
  -- The new document already took the place of another one.
  let first := if again then { first with replaces := some 77 } else first
  let (code, o, n) := match replace (doc old) first with
    | .ok r => ("OK", r) | .error e => (e.code, doc old, first)
  let more : List String := match later with
    | none => []
    | some steps =>
      let (answers, last) := life o steps
      let third := (life { org := 1, id := 3, digest := "" } (path .stored)).2
      answers ++ [match replace last third with | .ok _ => "OK" | .error e => e.code]
  vector (Json.mkObj [("old", write old), ("new", write new), ("again", again),
      ("later", match later with | none => Json.null | some steps => toJson (steps.map Step.json))])
    (Json.mkObj [("answer", code), ("old", name o o.replacedBy), ("new", name n n.replaces), ("later", toJson more)])

def replaceCases : Array Json :=
  let states : List State := [.uploading, .received, .stored, .quarantined, .storageFailed, .deleted]
  let rich := [linkOf (cost 1), .amount 90, .split [cost 1], move .unconferred .divergent]
  (states.flatMap (fun a => states.map fun b => replaceCase (1, 1, path a) (1, 2, path b))
    ++ [ replaceCase (1, 1, path .stored) (2, 2, path .stored), replaceCase (1, 1, path .stored) (1, 1, path .stored),
      replaceCase (1, 1, path .uploading) (1, 1, path .stored), replaceCase (1, 1, path .stored) (2, 1, path .stored),
      replaceCase (1, 1, path .stored) (1, 2, path .stored) true,
      replaceCase (1, 1, path .uploading) (1, 2, path .stored) true,
      replaceCase (1, 1, path .stored ++ rich) (1, 2, path .stored),
      replaceCase (1, 1, path .quarantined) (1, 2, path .stored ++ rich) ]
    -- A replaced original can be deleted, and nothing else.
    ++ (State.all.filter fun s => s.dim == .storage).map (fun t =>
      replaceCase (1, 1, path .stored) (1, 2, path .stored) false (some [move .replaced t]))
    ++ [[], [move .stored .deleted], [move .replaced .deleted, move .deleted .stored],
        [move .unconferred .divergent]].map
      (fun steps => replaceCase (1, 1, path .stored) (1, 2, path .stored) false (some steps))).toArray

def digestCases : Array Json :=
  let text (n : Nat) (last : String) : String := String.ofList (List.replicate n 'a') ++ last
  let good := text 63 "0"
  ([good, text 63 "f", text 63 "g", text 63 "F", text 63 "`", text 63 "/", text 63 ":", text 63 " ", text 63 "",
      text 64 "0", text 62 "é", ""].flatMap fun raw => [(raw, good), (good, raw)]).map (fun p =>
        vector (Json.mkObj [("digest", p.1), ("supplied", p.2)]) (match create 1 1 p.1 with
          | .error e => Json.str e.code
          | .ok d => match d.isOriginal p.2 with
            | .error e => Json.str s!"MATCH {e.code}" | .ok same => Json.str s!"MATCH {same}")) |>.toArray

def vectors : List Vectors :=
  [ ⟨"emp1/document-life", ["B-BR-EMP-186", "B-BR-EMP-187", "B-BR-EMP-188", "B-BR-EMP-189"],
      (moveCases ++ tokenCases ++ linkCases ++ moneyCases).toArray⟩,
    ⟨"emp1/document-lines", ["B-BR-EMP-189"], #[manyCase 1000 1000, manyCase 1000 999, manyCase 1000 2500,
      manyCase 1001 2000]⟩,
    ⟨"emp1/document-replace", ["B-BR-EMP-185", "B-BR-EMP-187"], replaceCases⟩,
    ⟨"emp1/document-digest", ["B-BR-EMP-185"], digestCases⟩ ]

end Abastevo.Emp1Document

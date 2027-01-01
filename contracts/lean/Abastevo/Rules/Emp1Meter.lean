import Abastevo.Rules.MoneyMeter
import Abastevo.Rules.Emp1Review

/-! The evidence of a meter: exact values, whose reading it is, corrections that rewrite nothing, and the use between
two instants (`docs/enterprise/contract.md`, B-BR-EMP-131 to 135). -/

namespace Abastevo.Emp1Meter

open Lean
open MoneyMeter (Kind Form Point before before_iff entry)
open Emp1Review (Text Runs text runsJson longest)

inductive Error | invalid | scope | superseded | reused
  deriving DecidableEq, Repr

def Error.code : Error → String
  | invalid => "INVALID" | scope => "SCOPE" | superseded => "READING_ALREADY_SUPERSEDED"
  | reused => "OPERATION_ID_REUSED"

/-- `meter.reason`: something to read, short and without control characters. -/
def good (reason : Text) : Bool := reason.clean && reason.says && decide (reason.length ≤ longest)

/-! ### Exact values (B-BR-EMP-131) -/

/-- What somebody noted at a meter: a number, or why there is none. -/
inductive Presence | observed (units : Nat) | missing (reason : Text)

def presence (kind : Kind) (form : Form) (typed minutes : List Char) (modulus : Option Nat) (reason : Option Text) :
    Option Presence :=
  match reason with
  | some r => if good r then some (.missing r) else none
  | none => (entry kind form typed minutes modulus).map .observed

/-- A missing observation always says why, and is never a zero; an observed one is inside the ceiling of its kind and
under the modulus of its meter. -/
@[rule "B-BR-EMP-131"]
theorem a_missing_observation_is_never_a_number (kind : Kind) (form : Form) (typed minutes : List Char)
    (modulus : Option Nat) (reason : Option Text) (p : Presence)
    (h : presence kind form typed minutes modulus reason = some p) :
    (∀ r, reason = some r → p = .missing r ∧ r.says = true)
      ∧ (reason = none → ∃ n, p = .observed n ∧ n ≤ kind.bound ∧ ∀ m ∈ modulus, n < m) := by
  cases reason with
  | some r =>
    simp only [presence] at h
    split at h
    · rename_i ok
      simp only [good, Bool.and_eq_true] at ok
      cases h
      exact ⟨fun x e => by cases e; exact ⟨rfl, ok.1.2⟩, by simp⟩
    · simp at h
  | none =>
    simp only [presence, Option.map_eq_some_iff] at h
    obtain ⟨n, e, rfl⟩ := h
    exact ⟨by simp, fun _ => ⟨n, rfl, MoneyMeter.no_entry_passes_the_ceiling _ _ _ _ _ _ e⟩⟩

/-- No rounding: what was typed in kilometres or hours is the stored number of metres or seconds, exactly; one digit
too many is refused, and never cut. -/
@[rule "B-BR-EMP-131"]
theorem nothing_typed_is_rounded (modulus : Option Nat) (whole part : List Char) (plain : ∀ c ∈ whole, c ≠ '.')
    (v : Nat) :
    (MoneyMeter.kilometres modulus (whole ++ '.' :: part) = some v → part.length ≤ 3
        ∧ v * 10 ^ part.length = (Money.units whole.reverse * 10 ^ part.length + Money.units part.reverse) * 1000)
      ∧ (MoneyMeter.decimalHours modulus (whole ++ '.' :: part) = some v → part.length ≤ 2
        ∧ v * 10 ^ part.length = (Money.units whole.reverse * 10 ^ part.length + Money.units part.reverse) * 3600) := by
  refine ⟨fun h => ⟨?_, MoneyMeter.kilometres_convert_exactly _ _ _ _ plain h⟩,
    fun h => ⟨?_, MoneyMeter.hours_convert_exactly _ _ _ _ plain h⟩⟩
  · rcases Nat.lt_or_ge 3 part.length with long | ok
    · rw [MoneyMeter.kilometres, MoneyMeter.more_digits_than_the_unit_has_are_refused _ _ _ _ _ _ plain long] at h
      simp at h
    · exact ok
  · rcases Nat.lt_or_ge 2 part.length with long | ok
    · rw [MoneyMeter.decimalHours, MoneyMeter.more_digits_than_the_unit_has_are_refused _ _ _ _ _ _ plain long] at h
      simp at h
    · exact ok

/-! ### Whose evidence it is (B-BR-EMP-132) -/

/-- A reference of an organization; `known` is false for one that nobody filled in. -/
structure Ref where
  org : Nat := 1
  known : Bool := true
  deriving DecidableEq, Repr

inductive Source | device (r : Ref) | capture (kind : String) (r : Ref) | both (device capture : Ref) | none_
  deriving Repr

structure Draft where
  reading : Ref := {}
  author : Ref := {}
  operation : Ref := {}
  source : Source := .device {}
  photo : Option Ref := none
  /-- The declared instant, with a zone that exists; `none` when nothing was declared. -/
  declared : Option Bool := some true
  received : Bool := true
  origin : String := "STANDALONE"
  method : String := "TYPED"
  state : String := "VALID"
  kind : Kind := .odometer
  valueKind : Kind := .odometer
  count : Nat := 10
  modulus : Option Nat := none
  deriving Repr

def origins : List String := ["TRIP_START", "TRIP_END", "HANDOVER", "FUELING", "CHECKLIST", "MAINTENANCE", "STANDALONE",
  "IMPORT", "METER_INSTALLATION", "METER_REMOVAL"]
def methods : List String := ["TYPED", "TYPED_WITH_PHOTO", "IMPORTED", "INTEGRATION"]

def checkRef (org : Nat) (r : Ref) : Option Error :=
  if !r.known then some .invalid else if r.org ≠ org then some .scope else none

def checkSource (org : Nat) : Source → Option Error
  | .device r => checkRef org r
  | .capture kind r => if kind = "ENROLLED_DEVICE" ∨ kind = "WEB_SESSION" then checkRef org r else some .invalid
  | .both _ _ | .none_ => some .invalid

/-- `NewReading`. -/
def accept (org : Nat) (d : Draft) : Option Error :=
  (checkRef org d.reading).or <| (checkRef org d.author).or <| (checkRef org d.operation).or <|
    (checkSource org d.source).or <| (d.photo.bind (checkRef org)).or <|
      if d.declared ≠ some true ∨ !d.received ∨ d.valueKind ≠ d.kind ∨ d.origin ∉ origins ∨ d.method ∉ methods
          ∨ (d.state ≠ "VALID" ∧ d.state ≠ "SUSPECT") ∨ MoneyMeter.bounded d.kind d.modulus d.count = none
        then some .invalid else none

theorem ref_ok {org : Nat} {r : Ref} (h : checkRef org r = none) : r.org = org ∧ r.known = true := by
  unfold checkRef at h
  repeat (split at h; · simp at h)
  rename_i a b
  exact ⟨by simpa using b, by simpa using a⟩

/-- A reading is evidence of one organization only: its meter, its author, its operation, the phone or session that made
it and its photo. -/
@[rule "B-BR-EMP-132"]
theorem all_of_a_reading_is_of_one_organization (org : Nat) (d : Draft) (h : accept org d = none) :
    d.reading.org = org ∧ d.author.org = org ∧ d.operation.org = org ∧ (∀ p, d.photo = some p → p.org = org)
      ∧ ∃ r, (d.source = .device r ∨ ∃ kind, d.source = .capture kind r) ∧ r.org = org ∧ r.known = true := by
  simp only [accept, Option.or_eq_none_iff] at h
  obtain ⟨a, b, c, s, p, _⟩ := h
  refine ⟨(ref_ok a).1, (ref_ok b).1, (ref_ok c).1, fun x e => (ref_ok (by simpa [e] using p)).1, ?_⟩
  cases e : d.source with
  | device r => rw [e] at s; exact ⟨r, .inl rfl, ref_ok s⟩
  | capture kind r =>
    rw [e] at s
    simp only [checkSource] at s
    split at s
    · exact ⟨r, .inr ⟨kind, rfl⟩, ref_ok s⟩
    · simp at s
  | both => rw [e] at s; simp [checkSource] at s
  | none_ => rw [e] at s; simp [checkSource] at s

/-- Nothing is accepted without a declared instant and a receipt, and nobody records a reading that is void from the
start or that is over the ceiling of its meter. -/
@[rule "B-BR-EMP-132"]
theorem an_accepted_reading_is_complete (org : Nat) (d : Draft) (h : accept org d = none) :
    d.declared = some true ∧ d.received = true ∧ d.origin ∈ origins ∧ d.method ∈ methods ∧ d.state ≠ "VOIDED"
      ∧ d.valueKind = d.kind ∧ d.count ≤ d.kind.bound ∧ ∀ m ∈ d.modulus, d.count < m := by
  simp only [accept, Option.or_eq_none_iff] at h
  obtain ⟨_, _, _, _, _, e⟩ := h
  split at e
  · simp at e
  · rename_i ok
    simp only [not_or, Decidable.not_not, not_and] at ok
    obtain ⟨a, b, c, o, m, s, v⟩ := ok
    refine ⟨a, by simpa using b, o, m, fun x => ?_, c, ?_⟩
    · have := s (by rw [x]; decide)
      rw [x] at this
      exact absurd this (by decide)
    · cases w : MoneyMeter.bounded d.kind d.modulus d.count with
      | none => exact absurd w v
      | some n =>
        have := MoneyMeter.a_value_stays_under_its_ceiling_and_its_modulus _ _ _ _ w
        rw [this.1] at this
        exact this.2

/-! ### Readings and corrections (B-BR-EMP-133, 134) -/

structure Reading extends Point where
  /-- Of the segment of the series, or of another one. -/
  here : Bool := true
  op : Nat
  valid : Bool := true
  deriving DecidableEq

/-- Why and in which operation a reading was given up; `next` is the reading that takes its place. -/
structure Fact where
  id : Nat
  op : Nat
  target : Nat
  next : Option Nat := none
  deriving DecidableEq

structure Series where
  readings : List Reading
  facts : List Fact := []

def Series.gone (s : Series) (id : Nat) : Bool := s.facts.any (·.target == id)
def Series.idUsed (s : Series) (id : Nat) : Bool := s.readings.any (·.id == id) || s.facts.any (·.id == id)
def Series.opUsed (s : Series) (op : Nat) : Bool := s.readings.any (·.op == op) || s.facts.any (·.op == op)

inductive Step
  | append (r : Reading)
  | void (f : Fact) (reason : Text)
  | supersede (f : Fact) (reason : Text) (r : Reading)

def checkReading (s : Series) (r : Reading) : Option Error :=
  if !r.here then some .scope else if s.idUsed r.id then some .invalid else if s.opUsed r.op then some .reused else none

def checkFact (s : Series) (f : Fact) (reason : Text) : Option Error :=
  if !s.readings.any (·.id == f.target) then some .invalid
  else if s.gone f.target then some .superseded
  else if !good reason then some .invalid
  else if s.idUsed f.id then some .invalid
  else if s.opUsed f.op then some .reused
  else none

/-- `Append`, `Void` and `Supersede`. -/
def step (s : Series) : Step → Except Error Series
  | .append r => match checkReading s r with
    | some e => .error e
    | none => .ok { s with readings := s.readings ++ [r] }
  | .void f reason => match checkFact s f reason with
    | some e => .error e
    | none => .ok { s with facts := s.facts ++ [{ f with next := none }] }
  | .supersede f reason r => match checkFact s f reason with
    | some e => .error e
    | none => match checkReading s r with
      | some e => .error e
      | none =>
        if r.op ≠ f.op ∨ r.id = f.id then .error .invalid
        else .ok ⟨s.readings ++ [r], s.facts ++ [{ f with next := some r.id }]⟩

def run (steps : List Step) (s : Series) : Series :=
  steps.foldl (fun s x => match step s x with | .ok s' => s' | .error _ => s) s

/-- What every step keeps: one number is one record; each reading is given up at most once, and only one that is
there. -/
structure Sound (s : Series) : Prop where
  ids : (s.readings.map (·.id) ++ s.facts.map (·.id)).Nodup
  readingOps : (s.readings.map (·.op)).Nodup
  factOps : (s.facts.map (·.op)).Nodup
  once : (s.facts.map (·.target)).Nodup
  real : ∀ f ∈ s.facts, f.target ∈ s.readings.map (·.id)
    ∧ ∀ n, f.next = some n → n ∈ s.readings.map (·.id) ∧ n ≠ f.target

theorem fresh_id {s : Series} {id : Nat} (h : s.idUsed id = false) :
    id ∉ s.readings.map (·.id) ∧ id ∉ s.facts.map (·.id) := by
  simp only [Series.idUsed, Bool.or_eq_false_iff, List.any_eq_false, beq_iff_eq] at h
  refine ⟨fun m => ?_, fun m => ?_⟩ <;> obtain ⟨x, mx, e⟩ := List.mem_map.mp m
  · exact h.1 x mx e
  · exact h.2 x mx e

theorem fresh_op {s : Series} {op : Nat} (h : s.opUsed op = false) :
    op ∉ s.readings.map (·.op) ∧ op ∉ s.facts.map (·.op) := by
  simp only [Series.opUsed, Bool.or_eq_false_iff, List.any_eq_false, beq_iff_eq] at h
  refine ⟨fun m => ?_, fun m => ?_⟩ <;> obtain ⟨x, mx, e⟩ := List.mem_map.mp m
  · exact h.1 x mx e
  · exact h.2 x mx e

theorem reading_ok {s : Series} {r : Reading} (h : checkReading s r = none) :
    r.here = true ∧ s.idUsed r.id = false ∧ s.opUsed r.op = false := by
  unfold checkReading at h
  repeat (split at h; · simp at h)
  rename_i a b c
  exact ⟨by simpa using a, by simpa using b, by simpa using c⟩

theorem fact_ok {s : Series} {f : Fact} {reason : Text} (h : checkFact s f reason = none) :
    f.target ∈ s.readings.map (·.id) ∧ s.gone f.target = false ∧ good reason = true ∧ s.idUsed f.id = false
      ∧ s.opUsed f.op = false := by
  unfold checkFact at h
  repeat (split at h; · simp at h)
  rename_i a b c d e
  refine ⟨?_, by simpa using b, by simpa using c, by simpa using d, by simpa using e⟩
  have a : s.readings.any (·.id == f.target) = true := by simpa using a
  obtain ⟨x, mx, e⟩ := List.any_eq_true.mp a
  exact List.mem_map.mpr ⟨x, mx, by simpa using e⟩

theorem add_end {l : List Nat} {x : Nat} (n : l.Nodup) (fresh : x ∉ l) : (l ++ [x]).Nodup :=
  List.nodup_append.mpr ⟨n, by simp, fun a ma b mb e => fresh (by rw [List.mem_singleton.mp mb] at e; exact e ▸ ma)⟩

theorem not_gone {s : Series} {id : Nat} (h : s.gone id = false) : id ∉ s.facts.map (·.target) := by
  intro m
  obtain ⟨x, mx, e⟩ := List.mem_map.mp m
  simp only [Series.gone, List.any_eq_false, beq_iff_eq] at h
  exact h x mx e

theorem step_keeps {s s' : Series} {x : Step} (h : step s x = .ok s') (k : Sound s) :
    Sound s' ∧ s.readings <+: s'.readings ∧ s.facts <+: s'.facts := by
  cases x with
  | append r =>
    simp only [step] at h
    split at h
    · simp at h
    · rename_i free
      have r_ := reading_ok free
      have id_ := fresh_id r_.2.1
      have op_ := fresh_op r_.2.2
      cases h
      refine ⟨⟨?_, ?_, k.factOps, k.once, fun f m => ?_⟩, List.prefix_append _ _, List.prefix_refl _⟩
      · have p : ((s.readings ++ [r]).map (·.id) ++ s.facts.map (·.id)).Perm
            ((s.readings.map (·.id) ++ s.facts.map (·.id)) ++ [r.id]) := by
          simp only [List.map_append, List.map_cons, List.map_nil, List.append_assoc]
          exact List.Perm.append_left _ List.perm_append_comm
        exact p.nodup_iff.mpr (add_end k.ids (by simp only [List.mem_append, not_or]; exact id_))
      · simp only [List.map_append, List.map_cons, List.map_nil]; exact add_end k.readingOps op_.1
      · have t := k.real f m
        simp only [List.map_append, List.mem_append]
        exact ⟨.inl t.1, fun n e => ⟨.inl (t.2 n e).1, (t.2 n e).2⟩⟩
  | void f reason =>
    simp only [step] at h
    split at h
    · simp at h
    · rename_i free
      obtain ⟨there, live, _, id_, op_⟩ := fact_ok free
      cases h
      refine ⟨⟨?_, k.readingOps, ?_, ?_, fun g m => ?_⟩, List.prefix_refl _, List.prefix_append _ _⟩
      · simp only [List.map_append, List.map_cons, List.map_nil, ← List.append_assoc]
        exact add_end k.ids (by simp only [List.mem_append, not_or]; exact fresh_id id_)
      · simp only [List.map_append, List.map_cons, List.map_nil]; exact add_end k.factOps (fresh_op op_).2
      · simp only [List.map_append, List.map_cons, List.map_nil]; exact add_end k.once (not_gone live)
      · rcases List.mem_append.mp m with m | m
        · exact k.real g m
        · rw [List.mem_singleton.mp m]; exact ⟨there, by simp⟩
  | supersede f reason r =>
    simp only [step] at h
    split at h
    · simp at h
    · rename_i free
      split at h
      · simp at h
      · rename_i ok
        split at h
        · simp at h
        · rename_i pair
          simp only [not_or, Decidable.not_not] at pair
          obtain ⟨there, live, _, id_, op_⟩ := fact_ok free
          have r_ := reading_ok ok
          have rid := fresh_id r_.2.1
          have fid := fresh_id id_
          cases h
          refine ⟨⟨?_, ?_, ?_, ?_, fun g m => ?_⟩, List.prefix_append _ _, List.prefix_append _ _⟩
          · have p : ((s.readings ++ [r]).map (·.id)
                ++ (s.facts ++ [({ f with next := some r.id } : Fact)]).map (·.id)).Perm
                (((s.readings.map (·.id) ++ s.facts.map (·.id)) ++ [r.id]) ++ [f.id]) := by
              simp only [List.map_append, List.map_cons, List.map_nil, List.append_assoc]
              refine List.Perm.append_left _ ?_
              rw [← List.append_assoc, ← List.append_assoc]
              exact List.Perm.append_right _ List.perm_append_comm
            refine p.nodup_iff.mpr (add_end (add_end k.ids ?_) ?_)
            · simp only [List.mem_append, not_or]; exact rid
            · simp only [List.mem_append, List.mem_singleton, not_or]; exact ⟨⟨fid.1, fid.2⟩, fun e => pair.2 e.symm⟩
          · simp only [List.map_append, List.map_cons, List.map_nil]; exact add_end k.readingOps (fresh_op r_.2.2).1
          · simp only [List.map_append, List.map_cons, List.map_nil]; exact add_end k.factOps (fresh_op op_).2
          · simp only [List.map_append, List.map_cons, List.map_nil]; exact add_end k.once (not_gone live)
          · simp only [List.map_append, List.mem_append]
            rcases List.mem_append.mp m with m | m
            · have t := k.real g m
              exact ⟨.inl t.1, fun n e => ⟨.inl (t.2 n e).1, (t.2 n e).2⟩⟩
            · rw [List.mem_singleton.mp m]
              refine ⟨.inl there, fun n e => ?_⟩
              cases e
              exact ⟨.inr (by simp), fun e => rid.1 (by rw [e]; exact there)⟩

theorem run_keeps (steps : List Step) (s : Series) (k : Sound s) :
    Sound (run steps s) ∧ s.readings <+: (run steps s).readings ∧ s.facts <+: (run steps s).facts := by
  induction steps generalizing s with
  | nil => exact ⟨k, List.prefix_refl _, List.prefix_refl _⟩
  | cons x rest ih =>
    simp only [run, List.foldl_cons] at ih ⊢
    split
    · rename_i s' ok
      obtain ⟨k', a, b⟩ := step_keeps ok k
      obtain ⟨r, c, d⟩ := ih s' k'
      exact ⟨r, a.trans c, b.trans d⟩
    · exact ih s k

/-- `NewSeries`: the first observation of a segment. -/
def start (opening : Reading) : Series := ⟨[opening], []⟩

theorem start_sound (r : Reading) : Sound (start r) := ⟨by simp [start], by simp [start], by simp [start],
  by simp [start], by simp [start]⟩

/-- No correction changes or removes an observation or an earlier correction: both lists only grow at the end. And a
reading that was given up never comes back. -/
@[rule "B-BR-EMP-134"]
theorem a_correction_rewrites_nothing (opening : Reading) (steps more : List Step) :
    let s := run steps (start opening)
    s.readings <+: (run more s).readings ∧ s.facts <+: (run more s).facts
      ∧ ∀ id, s.gone id = true → (run more s).gone id = true := by
  intro s
  have k := (run_keeps steps _ (start_sound opening)).1
  obtain ⟨_, a, b⟩ := run_keeps more s k
  refine ⟨a, b, fun id g => ?_⟩
  obtain ⟨rest, e⟩ := b
  simp only [Series.gone, ← e, List.any_append, Bool.or_eq_true]
  exact .inl g

/-- Each reading is given up at most once, by a correction with its own operation, and what takes its place is another
reading that is there. So no chain of corrections comes back to where it began. -/
@[rule "B-BR-EMP-134"]
theorem a_reading_is_corrected_at_most_once (opening : Reading) (steps : List Step) :
    let s := run steps (start opening)
    (s.facts.map (·.target)).Nodup ∧ (s.facts.map (·.op)).Nodup
      ∧ ∀ f ∈ s.facts, f.target ∈ s.readings.map (·.id)
        ∧ ∀ n, f.next = some n → n ∈ s.readings.map (·.id) ∧ n ≠ f.target := by
  intro s
  have k := (run_keeps steps _ (start_sound opening)).1
  exact ⟨k.once, k.factOps, k.real⟩

/-- A correction always says why, and it and the reading that it brings are one operation with two fresh numbers. -/
@[rule "B-BR-EMP-134"]
theorem a_replacement_and_its_reason_are_one_operation (s s' : Series) (f : Fact) (reason : Text) (r : Reading)
    (h : step s (.supersede f reason r) = .ok s') :
    good reason = true ∧ r.op = f.op ∧ r.id ≠ f.id ∧ s.idUsed r.id = false ∧ s.idUsed f.id = false
      ∧ s'.gone f.target = true ∧ r ∈ s'.readings := by
  simp only [step] at h
  split at h
  · simp at h
  · rename_i free
    split at h
    · simp at h
    · rename_i ok
      split at h
      · simp at h
      · rename_i pair
        simp only [not_or, Decidable.not_not] at pair
        cases h
        have x := fact_ok free
        exact ⟨x.2.2.1, pair.1, pair.2, (reading_ok ok).2.1, x.2.2.2.1, by simp [Series.gone], by simp⟩

/-- A number is of one record and an operation is of one observation: sending it again adds nothing. -/
@[rule "B-BR-EMP-133"]
theorem an_operation_gives_one_observation (opening : Reading) (steps : List Step) :
    let s := run steps (start opening)
    (s.readings.map (·.id) ++ s.facts.map (·.id)).Nodup ∧ (s.readings.map (·.op)).Nodup := by
  intro s
  have k := (run_keeps steps _ (start_sound opening)).1
  exact ⟨k.ids, k.readingOps⟩

/-! ### The latest reading (B-BR-EMP-133) -/

def pick (best : Option Reading) (r : Reading) : Option Reading := match best with
  | none => some r
  | some b => if before b.toPoint r.toPoint then some r else some b

def Series.counts (s : Series) (at_ : Int) (r : Reading) : Bool :=
  r.valid && !s.gone r.id && decide (r.occurred ≤ at_)

/-- `Latest`. -/
def Series.latest (s : Series) (at_ : Int) : Option Reading := (s.readings.filter (s.counts at_)).foldl pick none

theorem pick_all (l : List Reading) (best : Option Reading) :
    (l.foldl pick best = none ↔ best = none ∧ l = []) ∧ ∀ x, l.foldl pick best = some x →
      (x ∈ l ∨ best = some x) ∧ (∀ y ∈ l, before x.toPoint y.toPoint = false)
        ∧ ∀ y, best = some y → before x.toPoint y.toPoint = false := by
  have irr : ∀ p : Point, before p p = false := fun p => by
    cases h : before p p with
    | false => rfl
    | true => rw [before_iff] at h; omega
  induction l generalizing best with
  | nil =>
    simp only [List.foldl_nil, and_true]
    refine ⟨trivial, fun x e => ⟨.inr e, by simp, fun y f => ?_⟩⟩
    rw [e] at f; cases f; exact irr _
  | cons r rest ih =>
    simp only [List.foldl_cons]
    obtain ⟨n, s⟩ := ih (pick best r)
    have some_ : ∃ b, pick best r = some b ∧ before b.toPoint r.toPoint = false ∧ (b = r ∨ best = some b)
        ∧ ∀ y, best = some y → before b.toPoint y.toPoint = false := by
      cases best with
      | none => exact ⟨r, rfl, irr _, .inl rfl, by simp⟩
      | some b =>
        simp only [pick]
        split
        · rename_i later
          refine ⟨r, rfl, irr _, .inl rfl, fun y e => ?_⟩
          cases e
          cases h : before r.toPoint b.toPoint with
          | false => rfl
          | true => rw [before_iff] at h later; omega
        · rename_i no
          exact ⟨b, rfl, by simpa using no, .inr rfl, fun y e => by cases e; exact irr _⟩
    obtain ⟨b, e, br, from_, bb⟩ := some_
    refine ⟨by rw [n, e]; simp, fun x h => ?_⟩
    obtain ⟨m, all, first⟩ := s x h
    have xb := first b e
    have down : ∀ y : Reading, before b.toPoint y.toPoint = false → before x.toPoint y.toPoint = false := by
      intro y hy
      cases h : before x.toPoint y.toPoint with
      | false => rfl
      | true =>
        exfalso
        have a := before_iff x.toPoint b.toPoint
        have c := before_iff b.toPoint y.toPoint
        rw [xb] at a; rw [hy] at c; rw [before_iff] at h
        simp only [Bool.false_eq_true, false_iff] at a c
        omega
    refine ⟨?_, fun y my => ?_, fun y ey => down y (bb y ey)⟩
    · rcases m with m | m
      · exact .inl (List.mem_cons_of_mem _ m)
      · rw [e] at m; cases m
        rcases from_ with rfl | f
        · exact .inl List.mem_cons_self
        · exact .inr f
    · rcases List.mem_cons.mp my with rfl | my
      · exact down _ br
      · exact all y my

/-- The reading that counts at an instant is a valid one that nobody gave up, not from later, and no other one of these
is newer. Without one there is no answer, and no zero. -/
@[rule "B-BR-EMP-133"]
theorem the_latest_is_the_newest_that_counts (s : Series) (at_ : Int) :
    (s.latest at_ = none ↔ ∀ r ∈ s.readings, s.counts at_ r = false)
      ∧ ∀ x, s.latest at_ = some x → x ∈ s.readings ∧ x.valid = true ∧ s.gone x.id = false ∧ x.occurred ≤ at_
        ∧ ∀ y ∈ s.readings, s.counts at_ y = true → before x.toPoint y.toPoint = false := by
  obtain ⟨n, h⟩ := pick_all (s.readings.filter (s.counts at_)) none
  refine ⟨by simp only [Series.latest, n, List.filter_eq_nil_iff]; simp, fun x e => ?_⟩
  obtain ⟨m, all, _⟩ := h x e
  have m : x ∈ s.readings.filter (s.counts at_) := by simpa using m
  obtain ⟨mx, c⟩ := List.mem_filter.mp m
  simp only [Series.counts, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq] at c
  exact ⟨mx, c.1.1, c.1.2, c.2, fun y my cy => all y (List.mem_filter.mpr ⟨my, cy⟩)⟩

/-- Whichever phone sends first, the answer is the same. -/
@[rule "B-BR-EMP-133"]
theorem the_order_of_arrival_does_not_matter (s t : Series) (at_ : Int) (same : s.readings.Perm t.readings)
    (facts : s.facts.Perm t.facts) (unique : (s.readings.map (·.id)).Nodup) : s.latest at_ = t.latest at_ := by
  have gone : ∀ id, s.gone id = t.gone id := fun id => facts.any_eq
  have counts : ∀ r, s.counts at_ r = t.counts at_ r := fun r => by simp [Series.counts, gone]
  obtain ⟨sn, sx⟩ := the_latest_is_the_newest_that_counts s at_
  obtain ⟨tn, tx⟩ := the_latest_is_the_newest_that_counts t at_
  cases a : s.latest at_ with
  | none =>
    refine (tn.mpr fun r m => ?_).symm
    rw [← counts]; exact sn.mp a r (same.mem_iff.mpr m)
  | some x => cases b : t.latest at_ with
    | none =>
      have := sn.mpr fun r m => by rw [counts]; exact tn.mp b r (same.mem_iff.mp m)
      rw [this] at a; simp at a
    | some y =>
      obtain ⟨mx, vx, gx, ox, nx⟩ := sx x a
      obtain ⟨my, vy, gy, oy, ny⟩ := tx y b
      have my' := same.mem_iff.mpr my
      have xy := nx y my' (by rw [counts]; simp [Series.counts, vy, gy, oy])
      have yx := ny x (same.mem_iff.mp mx) (by rw [← counts]; simp [Series.counts, vx, gx, ox])
      have id_ : x.id = y.id := by
        rcases Nat.lt_trichotomy x.id y.id with l | e | l
        all_goals first
          | exact e
          | (have := MoneyMeter.two_readings_have_exactly_one_order x.toPoint y.toPoint (by omega)
             rw [xy, yx] at this; simp at this)
      have inj : ∀ l : List Reading, (l.map (·.id)).Nodup → x ∈ l → y ∈ l → x = y := by
        intro l
        induction l with
        | nil => simp
        | cons r rest ih =>
          intro u hx hy
          simp only [List.map_cons, List.nodup_cons] at u
          rcases List.mem_cons.mp hx with p | p <;> rcases List.mem_cons.mp hy with q | q
          · rw [p, q]
          · exact absurd (List.mem_map.mpr ⟨y, q, by rw [← id_, p]⟩) u.1
          · exact absurd (List.mem_map.mpr ⟨x, p, by rw [id_, q]⟩) u.1
          · exact ih u.2 p q
      rw [inj _ unique mx my']

/-! ### Use between two instants (B-BR-EMP-135) -/

inductive Usage | known (delta : Nat) (from_ to_ : Reading) | noReading (from_ to_ : Option Reading)
  deriving DecidableEq

/-- `Usage`. -/
def Series.usage (s : Series) (a b : Int) : Except Error Usage :=
  if b < a then .error .invalid
  else match s.latest a, s.latest b with
    | some x, some y => if y.value < x.value then .error .invalid else .ok (.known (y.value - x.value).toNat x y)
    | x, y => .ok (.noReading x y)

/-- The use is the difference of two readings that somebody really made, the latest at each end, and never less than
nothing. Nothing is estimated between them: without a reading at one end there is no number. -/
@[rule "B-BR-EMP-135"]
theorem use_is_the_difference_of_two_real_readings (s : Series) (a b : Int) (u : Usage) (h : s.usage a b = .ok u) :
    (∀ n x y, u = .known n x y → x ∈ s.readings ∧ y ∈ s.readings ∧ x.valid = true ∧ y.valid = true
        ∧ s.latest a = some x ∧ s.latest b = some y ∧ (n : Int) = y.value - x.value)
      ∧ (s.latest a = none ∨ s.latest b = none → u = .noReading (s.latest a) (s.latest b)) := by
  unfold Series.usage at h
  split at h
  · simp at h
  · split at h
    · rename_i x y ex ey
      split at h
      · simp at h
      · cases h
        have mx := (the_latest_is_the_newest_that_counts s a).2 x ex
        have my := (the_latest_is_the_newest_that_counts s b).2 y ey
        refine ⟨fun n p q e => ?_, by simp [ex, ey]⟩
        cases e
        exact ⟨mx.1, my.1, mx.2.1, my.2.1, ex, ey, by omega⟩
    · rename_i missing
      cases h
      refine ⟨by simp, fun _ => rfl⟩

/-- Two periods that follow each other add up to the whole one: no metre is lost between them or counted twice. -/
@[rule "B-BR-EMP-135"]
theorem two_periods_in_a_row_add_up (s : Series) (a b c : Int) (m n : Nat) (w x y z : Reading)
    (first : s.usage a b = .ok (.known m w x)) (second : s.usage b c = .ok (.known n y z)) :
    s.usage a c = .ok (.known (m + n) w z) := by
  have f := (use_is_the_difference_of_two_real_readings s a b _ first).1 m w x rfl
  have g := (use_is_the_difference_of_two_real_readings s b c _ second).1 n y z rfl
  have e : x = y := by have := f.2.2.2.2.2.1.symm.trans g.2.2.2.2.1; simpa using this
  have ab : a ≤ b := by unfold Series.usage at first; split at first; (· simp at first); omega
  have bc : b ≤ c := by unfold Series.usage at second; split at second; (· simp at second); omega
  subst e
  unfold Series.usage
  rw [f.2.2.2.2.1, g.2.2.2.2.2.1, ite_eq_right (by omega)]
  simp only
  rw [ite_eq_right (by omega)]
  congr 2
  omega

/-! ### Cases for the code -/

def orNull {α : Type} (f : α → Json) : Option α → Json
  | none => Json.null
  | some a => f a

def valueCase (kind : Kind) (form : Form) (typed : String) (minutes : String := "") (modulus : Option Nat := none)
    (reason : Option Runs := none) : Json :=
  vector (Json.mkObj [("kind", kind.code), ("form", form.code), ("text", typed), ("minutes", minutes),
      ("modulus", toJson modulus), ("reason", orNull runsJson reason)])
    (match presence kind form typed.toList minutes.toList modulus (reason.map text) with
      | none => "INVALID" | some (.missing _) => "MISSING" | some (.observed n) => Json.str (toString n))

def valueCases : Array Json :=
  let typed := ["", "0", "1", "00", "01", "0.0", "184532.4", "0.001", "0.0001", "12.34", "12.345", "12.3456", ".5",
    "5.", "1.2.3",
    "-1", "+1", "1,5", "1e3", " 1", "1 ", "1 000", "4212.5", "0.01", "9999999999999999999999"]
  let kinds : List Kind := [.odometer, .hours]
  let forms : List Form := [.base, .km, .decimal, .clock]
  (typed.flatMap (fun t => [valueCase .odometer .km t, valueCase .hours .decimal t, valueCase .odometer .base t])
    ++ kinds.flatMap (fun k => forms.map fun f => valueCase k f "3" "30")
    ++ ["0", "59", "60", "", "01", "1.5", "-1"].map (fun m => valueCase .hours .clock "3" m)
    ++ [ valueCase .odometer .km "1000000000", valueCase .odometer .km "1000000000.001",
      valueCase .odometer .km "1000000001",
      valueCase .odometer .base "1000000000000", valueCase .odometer .base "1000000000001",
      valueCase .hours .decimal "1000000", valueCase .hours .decimal "1000000.01", valueCase .hours .base "3600000000",
      valueCase .hours .base "3600000001", valueCase .hours .clock "1000000" "0",
        valueCase .hours .clock "1000000" "1" ]
    ++ [1, 9, 10, 11].map (fun m => valueCase .odometer .base "10" "" (some m))
    ++ [9999, 10000, 10001].map (fun m => valueCase .odometer .km "10" "" (some m))
    ++ ([[], [(.space, 3)], [(.letter, 1)], [(.letter, 280)], [(.letter, 281)], [(.wide, 280)], [(.wide, 281)],
        [(.letter, 3), (.control, 1)], [(.letter, 3), (.broken, 1)], [(.space, 279), (.letter, 1)]] : List Runs).map
      (fun t => valueCase .odometer .base "0" "" none (some t))).toArray

def Ref.json (r : Ref) : Json := Json.mkObj [("org", r.org), ("known", r.known)]

def Draft.json (d : Draft) : Json :=
  let (device, kind, capture) : Option Ref × String × Option Ref := match d.source with
    | .device r => (some r, "", none) | .capture k r => (none, k, some r)
    | .both a b => (some a, "ENROLLED_DEVICE", some b) | .none_ => (none, "", none)
  Json.mkObj [("reading", d.reading.json), ("author", d.author.json), ("operation", d.operation.json),
    ("device", orNull Ref.json device), ("captureKind", kind), ("capture", orNull Ref.json capture),
    ("photo", orNull Ref.json d.photo), ("declared", toJson d.declared), ("received", d.received), ("origin", d.origin),
    ("method", d.method), ("state", d.state), ("kind", d.kind.code), ("valueKind", d.valueKind.code), ("count",
      d.count),
    ("modulus", toJson d.modulus)]

def draftCase (d : Draft) : Json :=
  vector d.json (match accept 1 d with | none => "OK" | some e => Json.str e.code)

def draftCases : Array Json :=
  let bad : List Ref := [⟨1, true⟩, ⟨2, true⟩, ⟨1, false⟩]
  (bad.flatMap (fun r => [draftCase { reading := r }, draftCase { author := r }, draftCase { operation := r },
      draftCase { source := .device r }, draftCase { source := .capture "WEB_SESSION" r },
        draftCase { photo := some r },
      draftCase { source := .capture "ENROLLED_DEVICE" r }, draftCase { source := .capture "PHONE" r },
      draftCase { reading := r, author := ⟨1, false⟩ }, draftCase { reading := ⟨2, true⟩, author := r },
      draftCase { author := r, operation := ⟨2, true⟩ }, draftCase { photo := some r, state := "VOIDED" }])
    ++ [draftCase { source := .both {} {} }, draftCase { source := .none_ }, draftCase { declared := none },
      draftCase { declared := some false }, draftCase { received := false }]
    ++ (origins ++ ["", "trip_start", "OTHER"]).map (fun origin => draftCase { origin })
    ++ (methods ++ ["", "typed", "OCR"]).map (fun method => draftCase { method })
    ++ ["VALID", "SUSPECT", "VOIDED", "", "valid"].map (fun state => draftCase { state })
    ++ [ draftCase { kind := .hours }, draftCase { valueKind := .hours },
      draftCase { kind := .hours, valueKind := .hours },
      draftCase { modulus := some 10 }, draftCase { modulus := some 11 }, draftCase { count := 1000000000000 },
      draftCase { count := 0 } ]).toArray

def Reading.json (r : Reading) : Json := Json.mkObj [("id", r.id), ("op", r.op), ("value", toJson r.value),
  ("at", toJson r.occurred), ("received", toJson r.received), ("here", r.here), ("valid", r.valid)]

def factJson (f : Fact) (reason : Runs) : List (String × Json) :=
  [("fact", f.id), ("factOp", f.op), ("target", f.target), ("reason", runsJson reason)]

/-- A step with the way to write it. -/
def add (r : Reading) : Step × Json := (.append r, Json.mkObj [("do", "APPEND"), ("reading", r.json)])
def why : Runs := [(.letter, 5)]
def drop (f : Fact) (reason : Runs := why) : Step × Json :=
  (.void f (text reason), Json.mkObj (("do", "VOID") :: factJson f reason))
def swap (f : Fact) (r : Reading) (reason : Runs := why) : Step × Json :=
  (.supersede f (text reason) r, Json.mkObj (("do", "SUPERSEDE") :: ("reading", r.json) :: factJson f reason))

def answers (s : Series) : List Step → List String
  | [] => []
  | x :: rest => match step s x with
    | .ok s' => "OK" :: answers s' rest
    | .error e => e.code :: answers s rest

def opening : Reading := { id := 20, value := 1000, occurred := 0, received := 10, op := 30 }

def seriesCase (steps : List (Step × Json)) : Json :=
  let s := run (steps.map (·.1)) (start opening)
  let times : List Int := [-1, 0, 5, 9, 10, 11, 50]
  let name : Option Reading → String | none => "-" | some r => toString r.id
  vector (Json.mkObj [("opening", opening.json), ("steps", toJson (steps.map (·.2))), ("times", toJson times)])
    (Json.mkObj [("answers", toJson (answers (start opening) (steps.map (·.1)))),
      ("states", toJson (s.readings.map fun r =>
        s!"{r.id} {if s.gone r.id then "VOIDED" else if r.valid then "VALID" else "SUSPECT"}")),
      ("latest", toJson (times.map fun t => name (s.latest t))),
      ("usages", toJson (times.flatMap fun a => [(0 : Int), 10, 50].map fun b => match s.usage a b with
        | .error e => e.code
        | .ok (.noReading x y) => s!"NO_READING_BEFORE {name x} {name y}"
        | .ok (.known n x y) => s!"{n} {x.id} {y.id}"))])

def seriesCases : Array Json :=
  let at_ (id op : Nat) (value occurred : Int) (received : Int := 60) (valid : Bool := true) : Reading :=
    { id, op, value, occurred, received, valid }
  let a := at_ 21 31 1500 10
  let b := at_ 22 32 1400 10
  let one : List (Step × Json) := [add a, add (at_ 21 33 1600 5), add (at_ 23 31 1600 5),
    add (at_ 23 33 1600 5 60 false),
    drop { id := 40, op := 41, target := 21 }, swap { id := 42, op := 32, target := 21 } b]
  (([] : List (Step × Json)) :: (one.map fun x => [x]) ++ one.flatMap (fun x => one.map fun y => [x, y])
    ++ [ -- A chain of corrections, and a second correction of each part of it.
      [add a, swap { id := 42, op := 32, target := 21 } b,
        swap { id := 43, op := 34, target := 22 } (at_ 24 34 1450 10),
        swap { id := 44, op := 35, target := 21 } (at_ 25 35 1450 10), drop { id := 45, op := 36, target := 22 },
        drop { id := 46, op := 37, target := 24 }, drop { id := 47, op := 38, target := 24 }],
      -- The numbers of a correction and of its reading.
      [add a, swap { id := 42, op := 33, target := 21 } b], [add a, swap { id := 22, op := 32, target := 21 } b],
      [add a, swap { id := 42, op := 31, target := 21 } (at_ 22 31 1400 10)],
      [add a, swap { id := 20, op := 32, target := 21 } b], [add a,
        swap { id := 42, op := 32, target := 21 } { b with id := 21 }],
      [add a, swap { id := 42, op := 32, target := 21 } { b with here := false }], [add { a with here := false }],
      [add a, drop { id := 21, op := 41, target := 21 }], [add a, drop { id := 40, op := 30, target := 21 }],
      [add a, drop { id := 40, op := 41, target := 99 }], [drop { id := 40, op := 41, target := 20 }],
      -- The same instant: the later receipt counts, and then the higher number.
      [add (at_ 21 31 1500 10 60), add (at_ 22 32 1500 10 61)], [add (at_ 22 32 1500 10 61),
        add (at_ 21 31 1500 10 60)],
      [add (at_ 21 31 1500 10 60), add (at_ 22 32 1500 10 60)], [add (at_ 22 32 1500 10 60),
        add (at_ 21 31 1500 10 60)],
      -- The later receipt counts also when its number is the lower one.
      [add (at_ 21 31 1500 10 61), add (at_ 22 32 1600 10 60)], [add (at_ 22 32 1600 10 60),
        add (at_ 21 31 1500 10 61)],
      [add (at_ 21 31 1500 10 60 false)], [add (at_ 21 31 900 10)], [add (at_ 21 31 1000 10)],
      [add (at_ 21 31 1500 10), add (at_ 22 32 1400 11)], [add (at_ 21 31 1500 5), add (at_ 22 32 1700 50)] ]
    ++ ([[], [(.space, 2)], [(.letter, 280)], [(.letter, 281)], [(.letter, 1), (.control, 1)], [(.letter, 1), (.broken,
      1)]]
        : List Runs).flatMap (fun t => [[add a, drop { id := 40, op := 41, target := 21 } t],
          [add a, swap { id := 42, op := 32, target := 21 } b t]])).map seriesCase |>.toArray

def vectors : List Vectors :=
  [ ⟨"emp1/meter-value", ["B-BR-EMP-131"], valueCases⟩, ⟨"emp1/meter-reading", ["B-BR-EMP-132"], draftCases⟩,
    ⟨"emp1/meter-series", ["B-BR-EMP-133", "B-BR-EMP-134", "B-BR-EMP-135"], seriesCases⟩ ]

end Abastevo.Emp1Meter

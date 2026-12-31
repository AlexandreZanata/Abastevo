import Abastevo.Rules.Access

/-! EMP-METER-002 and EMP-FUEL-002: a fact that arrives later from a device, and the rights that its author had all the
time in between (`docs/enterprise/contract.md`, `internal/modules/organization/adapters/meter_intake_authority.go`). -/

namespace Abastevo.Emp2Intake

open Lean AccessCatalog Access

/-! ### Periods and what they cover together -/

/-- `[start, stop)`; without `stop` the period is open. -/
structure Period where
  start : Int
  stop : Option Int := none
  deriving DecidableEq, Repr

def Period.holds (p : Period) (t : Int) : Prop := p.start ≤ t ∧ ∀ e ∈ p.stop, t < e
def Period.ends (p : Period) (t : Int) : Bool := p.stop.any (· ≤ t)

theorem Period.holds_iff (p : Period) (t : Int) : p.holds t ↔ p.start ≤ t ∧ p.ends t = false := by
  cases h : p.stop <;> simp [Period.holds, Period.ends, h, Int.not_le]

mutual
/-- The walk of `coverageDisposition` over the periods in the order of their start. `reached` is where the part that is
covered without a gap ends, once the first instant is covered. -/
def walk (first last : Int) : Option Int → List Period → Bool
  | _, [] => false
  | none, p :: rest =>
    if first < p.start || p.ends first then walk first last none rest else reach first last p.stop rest
  | some u, p :: rest =>
    if u < p.start then false else reach first last (p.stop.map (max u ·)) rest
def reach (first last : Int) : Option Int → List Period → Bool
  | none, _ => true
  | some e, rest => if last < e then true else walk first last (some e) rest
end

/-- What the walk accepts was covered at every instant: no gap is ever jumped. -/
theorem walk_sound (first last : Int) (all : List Period) (l : List Period) :
    (∀ p ∈ l, p ∈ all) → ∀ s : Option Int, (∀ u ∈ s, ∀ t, first ≤ t → t < u → ∃ p ∈ all, p.holds t) →
      walk first last s l = true → ∀ t, first ≤ t → t ≤ last → ∃ p ∈ all, p.holds t := by
  induction l with
  | nil => intro _ s _ h; cases s <;> simp [walk] at h
  | cons p rest ih =>
    intro mem s so h t low high
    have here := mem p (by simp)
    have later := fun q hq => mem q (List.mem_cons_of_mem _ hq)
    have go (v : Option Int) (known : ∀ x, first ≤ x → (∀ e ∈ v, x < e) → ∃ q ∈ all, q.holds x)
        (ok : reach first last v rest = true) : ∃ q ∈ all, q.holds t := by
      cases v with
      | none => exact known t low (by simp)
      | some e =>
        simp only [reach] at ok
        split at ok
        · exact known t low (by simp; omega)
        · exact ih later (some e) (by simpa using fun x a b => known x a (by simpa using b)) ok t low high
    cases s with
    | none =>
      simp only [walk] at h
      split at h
      · exact ih later none (by simp) h t low high
      · rename_i starts
        simp only [Bool.or_eq_true, decide_eq_true_eq, not_or, Bool.not_eq_true, Int.not_lt] at starts
        exact go p.stop (fun x a b => ⟨p, here, by omega, b⟩) h
    | some u =>
      simp only [walk] at h
      split at h
      · cases h
      · rename_i joined
        refine go _ (fun x a b => ?_) h
        by_cases old : x < u
        · exact so u rfl x a old
        · refine ⟨p, here, by omega, ?_⟩
          intro e he
          have := b (max u e) (Option.map_eq_some_iff.mpr ⟨e, he, rfl⟩)
          omega

/-- What was covered at every instant is accepted, when the periods come in the order of their start. -/
theorem walk_complete (first last : Int) (order : first ≤ last) (l : List Period)
    (sorted : l.Pairwise fun a b => a.start ≤ b.start) :
    ∀ s : Option Int, (∀ u ∈ s, u ≤ last ∧ first ≤ u) →
      (∀ t, first ≤ t → (∀ u ∈ s, u ≤ t) → t ≤ last → ∃ p ∈ l, p.holds t) → walk first last s l = true := by
  induction l with
  | nil =>
    intro s bound cover
    have := cover (s.getD first) (by cases s <;> simp_all) (by cases s <;> simp) (by cases s <;> simp_all)
    simp at this
  | cons p rest ih =>
    intro s bound cover
    obtain ⟨before, tail⟩ := List.pairwise_cons.mp sorted
    have go (v : Option Int) (low : ∀ e ∈ v, first ≤ e)
        (need : ∀ e ∈ v, ∀ t, first ≤ t → e ≤ t → t ≤ last → ∃ q ∈ rest, q.holds t) :
        reach first last v rest = true := by
      cases v with
      | none => simp [reach]
      | some e =>
        simp only [reach]
        split
        · rfl
        · rename_i short
          exact ih tail (some e) (by simpa using ⟨by omega, low e rfl⟩)
            (fun t a b c => need e rfl t a (by simpa using b) c)
    cases s with
    | none =>
      simp only [walk]
      split
      · rename_i skipped
        refine ih tail none (by simp) (fun t a _ c => ?_)
        obtain ⟨q, mem, holds⟩ := cover t a (by simp) c
        rcases List.mem_cons.mp mem with rfl | later
        · -- The first period does not hold the first instant, so some later one does, and it starts no earlier.
          rcases (Bool.or_eq_true _ _).mp skipped with late | over
          · simp only [decide_eq_true_eq] at late
            obtain ⟨r, memr, holdsr⟩ := cover first (Int.le_refl _) (by simp) order
            rcases List.mem_cons.mp memr with rfl | laterr
            · have := holdsr.1; omega
            · have := before r laterr; have := holdsr.1; omega
          · simp only [Period.ends, Option.any_eq_true, decide_eq_true_eq] at over
            obtain ⟨e, he, small⟩ := over
            have := holds.2 e he; omega
        · exact ⟨q, later, holds⟩
      · rename_i starts
        simp only [Bool.or_eq_true, decide_eq_true_eq, not_or, Bool.not_eq_true, Int.not_lt] at starts
        have long : ∀ e ∈ p.stop, first < e := by
          intro e he
          have := starts.2
          simp only [Period.ends, Option.mem_def.mp he, Option.any_some, decide_eq_false_iff_not] at this; omega
        refine go p.stop (fun e he => by have := long e he; omega) (fun e he t a b c => ?_)
        obtain ⟨q, mem, holds⟩ := cover t a (by simp) c
        rcases List.mem_cons.mp mem with rfl | later
        · have := holds.2 e he; omega
        · exact ⟨q, later, holds⟩
    | some u =>
      obtain ⟨high, low⟩ := bound u rfl
      simp only [walk]
      split
      · rename_i gap
        obtain ⟨q, mem, holds⟩ := cover u low (by simp) high
        have := holds.1
        rcases List.mem_cons.mp mem with rfl | later
        · omega
        · have := before q later; omega
      · refine go _ (fun e he => ?_) (fun e he t a b c => ?_)
        · obtain ⟨x, _, rfl⟩ := Option.map_eq_some_iff.mp he; omega
        · obtain ⟨x, stop, rfl⟩ := Option.map_eq_some_iff.mp he
          obtain ⟨q, mem, holds⟩ := cover t a (by simp; omega) c
          rcases List.mem_cons.mp mem with rfl | later
          · have := holds.2 x stop; omega
          · exact ⟨q, later, holds⟩

inductive Answer | apply | held | heldByDisposal | forbidden | unavailable
  deriving DecidableEq, Repr

/-- `coverageDisposition`: the instant that the device declares and the one of the server, in any order. -/
def disposition (declared received : Int) (periods : List Period) (unsupported : Bool) : Answer :=
  if !periods.any (·.start ≤ received) then if unsupported then .unavailable else .forbidden
  else if !periods.any (fun p => p.start ≤ received && !p.ends received) then .held
  else if walk (min declared received) (max declared received) none (periods.mergeSort fun a b => a.start ≤ b.start)
    then .apply else .held

/-- A fact is applied exactly when the right was there at every instant between the one that the device declares and
the receipt, both included. A gap of one instant is enough to hold it, and no other thing holds it. -/
theorem applied_iff_never_a_gap (declared received : Int) (periods : List Period) (unsupported : Bool) :
    disposition declared received periods unsupported = .apply ↔
      ∀ t, min declared received ≤ t → t ≤ max declared received → ∃ p ∈ periods, p.holds t := by
  have perm := List.mergeSort_perm periods (fun a b => decide (a.start ≤ b.start))
  have sorted : (periods.mergeSort fun a b => a.start ≤ b.start).Pairwise fun a b => a.start ≤ b.start := by
    simpa using List.pairwise_mergeSort (le := fun a b : Period => decide (a.start ≤ b.start))
      (by simp; omega) (by simp; omega) periods
  have whole : walk (min declared received) (max declared received) none
      (periods.mergeSort fun a b => a.start ≤ b.start) = true ↔
        ∀ t, min declared received ≤ t → t ≤ max declared received → ∃ p ∈ periods, p.holds t := by
    constructor
    · exact fun h => walk_sound _ _ periods _ (fun p mem => perm.mem_iff.mp mem) none (by simp) h
    · intro h
      refine walk_complete _ _ (by omega) _ sorted none (by simp) (fun t a _ c => ?_)
      obtain ⟨p, mem, holds⟩ := h t a c
      exact ⟨p, perm.mem_iff.mpr mem, holds⟩
  constructor
  · intro h
    unfold disposition at h
    split at h
    · split at h <;> cases h
    split at h
    · cases h
    split at h
    · rename_i ok; exact whole.mp ok
    · cases h
  · intro h
    obtain ⟨p, mem, holds⟩ := h received (by omega) (by omega)
    rw [Period.holds_iff] at holds
    have past : periods.any (·.start ≤ received) = true := List.any_eq_true.mpr ⟨p, mem, by simp [holds.1]⟩
    have now : periods.any (fun p => p.start ≤ received && !p.ends received) = true :=
      List.any_eq_true.mpr ⟨p, mem, by simp [holds.1, holds.2]⟩
    simp only [disposition, past, now, whole.mpr h, Bool.not_true, Bool.false_eq_true, ite_false, ite_true]

theorem forbidden_iff_never (declared received : Int) (periods : List Period) (unsupported : Bool) :
    (disposition declared received periods unsupported = .forbidden ↔
      unsupported = false ∧ ∀ p ∈ periods, received < p.start) ∧
    (disposition declared received periods unsupported = .unavailable ↔
      unsupported = true ∧ ∀ p ∈ periods, received < p.start) := by
  have never : (periods.any (·.start ≤ received)) = false ↔ ∀ p ∈ periods, received < p.start := by
    simp [List.any_eq_false, Int.not_le]
  unfold disposition
  cases some_ : periods.any (·.start ≤ received)
  · rw [some_] at never
    have all := never.mp rfl
    cases unsupported <;> simp [eq_true all]
  · have no : ¬ ∀ p ∈ periods, received < p.start := by rw [← never, some_]; decide
    simp only [Bool.not_true, Bool.false_eq_true, ite_false, no, and_false, iff_false]
    constructor
    · split
      · decide
      · split <;> decide
    · split
      · decide
      · split <;> decide

/-! ### The grants and the assigned assets -/

/-- The owning right of a producer and how the two kinds of grant cover its record. -/
structure Rule where
  row : Row
  /-- A role over own records, given for the whole company, covers the record: a new fueling is its author's own. -/
  ownInCompany : Bool
  /-- The person of the device is the one responsible for the record. -/
  selfCovers : Bool

structure Held where
  role : Role
  scope : Scope
  created : Int
  start : Int
  stop : Option Int := none
  ended : Option Int := none
  deriving Repr

/-- One period in which the asset was assigned to the person, and whether it ended because the asset left. -/
structure Span where
  period : Period
  disposal : Bool := false
  deriving Repr

def earlier : Option Int → Option Int → Option Int
  | none, b => b
  | a, none => a
  | some a, some b => some (min a b)

/-- From the later of its start and its recording to the earlier of its end and its ending. -/
def Held.period (h : Held) : Period := ⟨max h.start h.created, earlier h.stop h.ended⟩
def Held.empty (h : Held) : Bool := h.period.ends h.period.start

def Rule.positive (r : Rule) (h : Held) : Bool := (h.role |> r.row.cell).coverage != .denied
def Rule.company (r : Rule) (h : Held) : Bool :=
  h.scope == .org && (r.row.cell h.role).needs.isEmpty &&
    ((r.row.cell h.role).coverage == .assigned || r.ownInCompany)
def Rule.self (r : Rule) (h : Held) : Bool := h.scope == .self && (r.row.cell h.role).needs.isEmpty

def meet (a b : Period) : Period := ⟨max a.start b.start, earlier a.stop b.stop⟩

/-- `opened` removes the ends that came from the disposal of the asset. -/
def spans (opened : Bool) (all : List Span) : List Period :=
  all.map fun s => if opened && s.disposal then ⟨s.period.start, none⟩ else s.period

/-- The periods in which one grant covers the asset. -/
def Held.covers (r : Rule) (assigned : Option (List Span)) (opened : Bool) (h : Held) : List Period :=
  if !r.positive h || (h.scope == .self && !r.selfCovers) || h.empty then []
  else if r.company h then [h.period]
  else match r.self h, assigned with
    | true, some all => ((spans opened all).map (meet h.period)).filter fun p => !p.ends p.start
    | _, _ => []

/-- A grant that this intake does not know how to resolve, and that was in force at the receipt or before. -/
def Held.unsupported (r : Rule) (assigned : Option (List Span)) (received : Int) (h : Held) : Bool :=
  !(!r.positive h || (h.scope == .self && !r.selfCovers) || h.empty) && !r.company h &&
    !(r.self h && assigned.isSome) && decide (h.period.start ≤ received)

/-- `historyDisposition`, for a complete and well-formed history. -/
def classify (r : Rule) (declared received : Int) (held : List Held) (assigned : Option (List Span)) : Answer :=
  let unsupported := held.any (·.unsupported r assigned received)
  let answer := disposition declared received (held.flatMap (·.covers r assigned false)) unsupported
  if answer = .held ∧ disposition declared received (held.flatMap (·.covers r assigned true)) unsupported = .apply
  then .heldByDisposal else answer

/-- The right at one instant: a grant of the whole company that was recorded and in force, or a grant over own records
in force while the asset was assigned to the person. -/
def Held.gives (r : Rule) (assigned : Option (List Span)) (opened : Bool) (h : Held) (t : Int) : Prop :=
  (r.row.cell h.role).coverage ≠ .denied ∧ h.created ≤ t ∧ h.start ≤ t ∧ (∀ e ∈ h.stop, t < e) ∧
    (∀ e ∈ h.ended, t < e) ∧
    ((h.scope = .org ∧ r.company h = true) ∨
      (h.scope = .self ∧ r.self h = true ∧ r.selfCovers = true ∧ ∃ all ∈ assigned, ∃ p ∈ spans opened all, p.holds t))

theorem earlier_holds (a b : Option Int) (t : Int) :
    (∀ e ∈ earlier a b, t < e) ↔ (∀ e ∈ a, t < e) ∧ ∀ e ∈ b, t < e := by
  cases a <;> cases b <;> simp [earlier]; omega

theorem period_holds (h : Held) (t : Int) : h.period.holds t ↔
    h.created ≤ t ∧ h.start ≤ t ∧ (∀ e ∈ h.stop, t < e) ∧ ∀ e ∈ h.ended, t < e := by
  simp only [Period.holds, Held.period, earlier_holds]
  constructor
  · rintro ⟨a, b, c⟩; exact ⟨by omega, by omega, b, c⟩
  · rintro ⟨a, b, c, d⟩; exact ⟨by omega, c, d⟩

theorem meet_holds (a b : Period) (t : Int) : (meet a b).holds t ↔ a.holds t ∧ b.holds t := by
  simp only [Period.holds, meet, earlier_holds]
  constructor
  · rintro ⟨x, y, z⟩; exact ⟨⟨by omega, y⟩, ⟨by omega, z⟩⟩
  · rintro ⟨⟨x, y⟩, ⟨z, w⟩⟩; exact ⟨by omega, y, w⟩

/-- A period that holds an instant is not empty. -/
theorem not_empty (p : Period) (t : Int) (h : p.holds t) : p.ends p.start = false := by
  obtain ⟨a, b⟩ := h
  cases stop : p.stop with
  | none => simp [Period.ends, stop]
  | some e => have := b e stop; simp [Period.ends, stop]; omega

theorem covers_iff (r : Rule) (assigned : Option (List Span)) (opened : Bool) (h : Held) (t : Int) :
    (∃ p ∈ h.covers r assigned opened, p.holds t) ↔ h.gives r assigned opened t := by
  unfold Held.covers Held.gives
  by_cases none_ : (!r.positive h || (h.scope == .self && !r.selfCovers) || h.empty) = true
  · simp only [none_, ite_true, List.not_mem_nil, false_and, exists_false, false_iff]
    rintro ⟨positive, a, b, c, d, how⟩
    have live : h.period.holds t := (period_holds h t).mpr ⟨a, b, c, d⟩
    have full : h.empty = false := not_empty _ _ live
    simp only [Rule.positive, full, Bool.or_false, Bool.or_eq_true, Bool.not_eq_true', bne_eq_false_iff_eq,
      Bool.and_eq_true, beq_iff_eq] at none_
    rcases none_ with denied | ⟨self, other⟩
    · exact positive denied
    · rcases how with ⟨org, _⟩ | ⟨_, _, own, _⟩
      · rw [self] at org; cases org
      · rw [other] at own; cases own
  · have some_ := none_
    simp only [Rule.positive, Bool.or_eq_true, not_or, Bool.not_eq_true, Bool.not_eq_false', bne_iff_ne, ne_eq,
      Bool.and_eq_false_iff] at some_
    obtain ⟨⟨positive, own⟩, _⟩ := some_
    simp only [none_, Bool.false_eq_true, ite_false]
    by_cases company : r.company h = true
    · have org : h.scope = .org := by
        simp only [Rule.company, Bool.and_eq_true, beq_iff_eq] at company; exact company.1.1
      simp only [company, ite_true, List.mem_singleton, exists_eq_left, period_holds]
      constructor
      · rintro ⟨a, b, c, d⟩; exact ⟨positive, a, b, c, d, .inl ⟨org, trivial⟩⟩
      · rintro ⟨_, a, b, c, d, _⟩; exact ⟨a, b, c, d⟩
    · simp only [company, Bool.false_eq_true, ite_false, and_false, false_or]
      cases self : r.self h with
      | false => simp
      | true =>
        have scope : h.scope = .self := by
          simp only [Rule.self, Bool.and_eq_true, beq_iff_eq] at self; exact self.1
        have mine : r.selfCovers = true := by
          rcases own with other | own
          · simp [scope] at other
          · simpa using own
        cases assigned with
        | none => simp
        | some all =>
          simp only [List.mem_filter, List.mem_map, Bool.not_eq_true']
          constructor
          · rintro ⟨p, ⟨⟨q, mem, rfl⟩, _⟩, holds⟩
            obtain ⟨live, here⟩ := (meet_holds _ _ _).mp holds
            obtain ⟨a, b, c, d⟩ := (period_holds h t).mp live
            exact ⟨positive, a, b, c, d, scope, trivial, mine, all, rfl, q, mem, here⟩
          · rintro ⟨_, a, b, c, d, _, _, _, _, same, q, mem, here⟩
            cases same
            have holds := (meet_holds h.period q t).mpr ⟨(period_holds h t).mpr ⟨a, b, c, d⟩, here⟩
            exact ⟨_, ⟨⟨q, mem, rfl⟩, not_empty _ _ holds⟩, holds⟩

theorem all_covers_iff (r : Rule) (assigned : Option (List Span)) (opened : Bool) (held : List Held) (t : Int) :
    (∃ p ∈ held.flatMap (·.covers r assigned opened), p.holds t) ↔ ∃ h ∈ held, h.gives r assigned opened t := by
  simp only [List.mem_flatMap, ← covers_iff]
  constructor
  · rintro ⟨p, ⟨h, mem, here⟩, holds⟩; exact ⟨h, mem, p, here, holds⟩
  · rintro ⟨h, mem, p, here, holds⟩; exact ⟨p, ⟨h, mem, here⟩, holds⟩

/-- A fact of a device is applied exactly when, at every instant from the one that it declares to the receipt, some
grant of its author gave the right: one for the whole company, or one over own records while the asset was assigned to
that person. A person without the asset, or with it only for a part of the time, applies nothing. -/
@[rule "B-BR-EMP-259" "B-BR-EMP-266"]
theorem a_fact_is_applied_only_under_an_uninterrupted_right (r : Rule) (declared received : Int) (held : List Held)
    (assigned : Option (List Span)) : classify r declared received held assigned = .apply ↔
      ∀ t, min declared received ≤ t → t ≤ max declared received → ∃ h ∈ held, h.gives r assigned false t := by
  have plain := applied_iff_never_a_gap declared received (held.flatMap (·.covers r assigned false))
    (held.any (·.unsupported r assigned received))
  simp only [all_covers_iff] at plain
  rw [← plain]
  unfold classify
  simp only []
  split
  · rename_i both; simp [both.1]
  · rfl

/-- Who never had the right until the receipt is refused, with nothing stored. Who had it at some time and lost it, or
got it later than the declared instant, has the fact held: it is neither applied nor refused. -/
@[rule "B-BR-EMP-260" "B-BR-EMP-266"]
theorem never_covered_is_refused_and_formerly_covered_is_held (r : Rule) (declared received : Int) (held : List Held)
    (assigned : Option (List Span)) (known : ∀ h ∈ held, h.unsupported r assigned received = false) :
    (classify r declared received held assigned = .forbidden ↔
      ∀ h ∈ held, ∀ p ∈ h.covers r assigned false, received < p.start) ∧
    classify r declared received held assigned ≠ .unavailable := by
  have none_ : held.any (·.unsupported r assigned received) = false := by simpa [List.any_eq_false] using known
  have base := forbidden_iff_never declared received (held.flatMap (·.covers r assigned false)) false
  have same (x : Answer) (ne : x ≠ .heldByDisposal) (ne2 : x ≠ .held) :
      classify r declared received held assigned = x ↔
        disposition declared received (held.flatMap (·.covers r assigned false)) false = x := by
    unfold classify
    simp only [none_]
    split
    · rename_i both; rw [both.1]; constructor <;> intro h <;> simp_all
    · rfl
  constructor
  · rw [same _ (by decide) (by decide), base.1]
    simp only [true_and, List.mem_flatMap]
    constructor
    · exact fun h g mem p here => h p ⟨g, mem, here⟩
    · rintro h p ⟨g, mem, here⟩; exact h g mem p here
  · rw [ne_eq, same _ (by decide) (by decide), base.2]; simp

/-- The label of the disposal is only for a fact that is held anyway, and only when nothing but the disposal of the
asset ended the right: any other loss in between keeps the label of a changed permission. -/
@[rule "B-BR-EMP-261"]
theorem the_disposal_explains_a_hold_only_when_nothing_else_ended (r : Rule) (declared received : Int)
    (held : List Held) (assigned : Option (List Span))
    (h : classify r declared received held assigned = .heldByDisposal) :
    (∃ t, min declared received ≤ t ∧ t ≤ max declared received ∧ ¬ ∃ g ∈ held, g.gives r assigned false t) ∧
      ∀ t, min declared received ≤ t → t ≤ max declared received → ∃ g ∈ held, g.gives r assigned true t := by
  unfold classify at h
  simp only [] at h
  split at h
  · rename_i both
    have opened := (applied_iff_never_a_gap _ _ _ _).mp both.2
    simp only [all_covers_iff] at opened
    refine ⟨?_, opened⟩
    have not_ := mt (applied_iff_never_a_gap declared received (held.flatMap (·.covers r assigned false))
      (held.any (·.unsupported r assigned received))).mpr (by rw [both.1]; decide)
    simp only [all_covers_iff] at not_
    exact Classical.byContradiction fun none_ => not_ fun t a b =>
      Classical.byContradiction fun gap => none_ ⟨t, a, b, gap⟩
  · rename_i other
    -- No answer of the base has the label.
    unfold disposition at h
    split at h
    · split at h <;> cases h
    split at h
    · cases h
    split at h <;> cases h

/-- Without an asset that left, a hold always says that the permission changed. -/
@[rule "B-BR-EMP-261"]
theorem without_a_disposal_the_permission_changed (r : Rule) (declared received : Int) (held : List Held)
    (all : List Span) (stays : ∀ s ∈ all, s.disposal = false) :
    classify r declared received held (some all) ≠ .heldByDisposal := by
  intro h
  obtain ⟨⟨t, a, b, gap⟩, opened⟩ := the_disposal_explains_a_hold_only_when_nothing_else_ended _ _ _ _ _ h
  have same : spans true all = spans false all := by
    unfold spans
    exact List.map_congr_left fun s mem => by simp [stays s mem]
  obtain ⟨g, mem, gives⟩ := opened t a b
  refine gap ⟨g, mem, ?_⟩
  simpa only [Held.gives, Option.mem_def, Option.some.injEq, exists_eq_left', same] using gives

/-- A grant that this intake cannot resolve never applies a fact: without it the answer would be the same, or the
refusal that the server is then not able to prove. -/
@[rule "B-BR-EMP-262"]
theorem an_unsupported_grant_never_applies (r : Rule) (declared received : Int) (held : List Held)
    (assigned : Option (List Span)) (unknown : Held) (h : unknown.unsupported r assigned received = true) :
    unknown.covers r assigned false = [] ∧
      (classify r declared received (unknown :: held) assigned = .apply ↔
        classify r declared received held assigned = .apply) ∧
      classify r declared received (unknown :: held) assigned ≠ .forbidden := by
  have gives : ∀ opened, unknown.covers r assigned opened = [] := by
    intro opened
    simp only [Held.unsupported, Bool.and_eq_true, Bool.not_eq_true'] at h
    obtain ⟨⟨⟨usable, company⟩, own⟩, _⟩ := h
    simp only [Held.covers, usable, company, Bool.false_eq_true, ite_false]
    cases self : r.self unknown <;> cases assigned <;> simp_all
  refine ⟨gives false, ?_, ?_⟩
  · rw [a_fact_is_applied_only_under_an_uninterrupted_right, a_fact_is_applied_only_under_an_uninterrupted_right]
    have nothing : ∀ t, ¬ unknown.gives r assigned false t := by
      intro t g; rw [← covers_iff, gives false] at g; simp at g
    simp [nothing]
  · intro refused
    have flag : (unknown :: held).any (·.unsupported r assigned received) = true := by simp [h]
    unfold classify at refused
    simp only [flag] at refused
    split at refused
    · cases refused
    · have := (forbidden_iff_never declared received _ true).1.mp refused
      cases this.1

/-! ### Cases -/

def meter : Rule := ⟨rowOf "meter.reading.record", false, true⟩
def fueling (own : Bool) : Rule := ⟨rowOf "fuel.fueling.record", true, own⟩

def optional (t : Option Int) : Json := (t.map toJson).getD Json.null

def Answer.code : Answer → String
  | .apply => "APPLY" | .held => "HOLD_PERMISSION_CHANGED" | .heldByDisposal => "HOLD_DISPOSAL_ENDED"
  | .forbidden => "FORBIDDEN" | .unavailable => "UNAVAILABLE"

/-- The receipt is at 100 in every case. -/
def intakeCase (name : String) (r : Rule) (declared : Int) (held : List Held) (assigned : Option (List Span)) : Json :=
  vector (Json.mkObj [("producer", name), ("declared", toJson declared), ("received", toJson (100 : Int)),
      ("grants", Json.arr (held.map fun h => Json.mkObj [("role", h.role.code), ("scope", h.scope.code),
        ("created", toJson h.created), ("from", toJson h.start), ("to", optional h.stop),
        ("ended", optional h.ended)]).toArray),
      ("assigned", (assigned.map fun all => Json.arr (all.map fun s => Json.mkObj [("from", toJson s.period.start),
        ("to", optional s.period.stop), ("disposal", s.disposal)]).toArray).getD Json.null)])
    (classify r declared 100 held assigned).code

def intakeCases : Array Json := Id.run do
  let mut out := #[]
  let grant (role : Role) (scope : Scope) (start : Int) (stop ended : Option Int := none) : Held :=
    { role, scope, created := start, start, stop, ended }
  let producers := [("meter", meter), ("fueling", fueling true), ("fueling-of-another", fueling false)]
  -- Every kind of grant with an asset that is assigned, was never assigned, or whose source is not there.
  for (name, r) in producers do
    for role in [Role.owner, .supervisor, .finance, .driver, .auditor] do
      for scope in [Scope.org, .self, .unit, .asset] do
        -- The owner is always of the whole company.
        if role = .owner && scope != .org then continue
        for assigned in [some [⟨⟨50, none⟩, false⟩], some [], none] do
          out := out.push (intakeCase name r 70 [grant role scope 40] assigned)
  -- Limits of one grant of the whole company, and of two that follow each other.
  let company : List (List Held) := [[grant .admin .org 70], [grant .admin .org 71], [grant .admin .org 69],
    [grant .admin .org 40 (some 100)], [grant .admin .org 40 (some 101)], [grant .admin .org 40 none (some 100)],
    [grant .admin .org 40 none (some 101)], [grant .admin .org 40 (some 90) (some 120)],
    [grant .admin .org 40 none (some 60)],
    [grant .admin .org 100], [{ grant .admin .org 101 with created := 90 }],
    [{ grant .admin .org 40 with created := 71 }], [{ grant .admin .org 40 with created := 70 }],
    [grant .admin .org 40 (some 80), grant .supervisor .org 80],
    [grant .admin .org 40 (some 80), grant .supervisor .org 81],
    [grant .supervisor .org 80, grant .admin .org 40 (some 80)],
    [grant .admin .org 40 (some 80), grant .supervisor .org 60 (some 90), grant .fleetManager .org 85],
    [grant .admin .org 40, grant .supervisor .org 50 (some 60)],
    [grant .admin .org 40 (some 85), grant .supervisor .org 45 (some 75), grant .fleetManager .org 80], []]
  for held in company do
    for declared in [70, 100, 130] do
      out := out.push (intakeCase "meter" meter declared held (some []))
  -- Limits of the assigned periods, with and without the disposal of the asset.
  let mine := [grant .driver .self 40]
  let periods : List (List Span) := [[⟨⟨70, none⟩, false⟩], [⟨⟨71, none⟩, false⟩], [⟨⟨50, some 100⟩, false⟩],
    [⟨⟨50, some 101⟩, false⟩], [⟨⟨50, some 60⟩, false⟩], [⟨⟨50, some 80⟩, false⟩, ⟨⟨80, none⟩, false⟩],
    [⟨⟨50, some 80⟩, false⟩, ⟨⟨81, none⟩, false⟩], [⟨⟨100, none⟩, false⟩], [⟨⟨101, none⟩, false⟩],
    [⟨⟨50, some 90⟩, true⟩], [⟨⟨50, some 60⟩, true⟩], [⟨⟨75, some 90⟩, true⟩],
    [⟨⟨50, some 80⟩, false⟩, ⟨⟨80, some 90⟩, true⟩],
    [⟨⟨50, some 80⟩, false⟩, ⟨⟨85, some 90⟩, true⟩], [⟨⟨50, some 80⟩, true⟩, ⟨⟨85, some 90⟩, false⟩]]
  for assigned in periods do
    for declared in [70, 95, 100, 130] do
      out := out.push (intakeCase "meter" meter declared mine (some assigned))
    out := out.push (intakeCase "meter" meter 70 [grant .driver .self 40 none (some 95)] (some assigned))
    out := out.push (intakeCase "fueling" (fueling true) 70 mine (some assigned))
  -- Two kinds of grant together, and one that cannot be resolved beside one that can.
  let unresolved := [grant .supervisor .unit 40, { grant .supervisor .unit 101 with created := 90 },
    grant .driver .org 40]
  for other in unresolved do
    for held in [[grant .admin .org 40], [grant .admin .org 80], [grant .admin .org 40 none (some 60)], []] do
      out := out.push (intakeCase "meter" meter 70 (other :: held) (some []))
  out := out.push (intakeCase "meter" meter 60 [grant .admin .org 40 none (some 80), grant .driver .self 40]
    (some [⟨⟨75, none⟩, false⟩]))
  return out

def vectors : List Vectors :=
  [⟨"emp2/intake-right", ["B-BR-EMP-259", "B-BR-EMP-260", "B-BR-EMP-261", "B-BR-EMP-262", "B-BR-EMP-266"], intakeCases⟩]

end Abastevo.Emp2Intake

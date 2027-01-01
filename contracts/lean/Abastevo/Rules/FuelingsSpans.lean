import Abastevo.Kernel.Contract

/-! Fuelings: consumption between two full tanks (`docs/enterprise/modules/fuelings.md`, BR-FUEL-025..036). -/

namespace Abastevo.FuelingsSpans

open Lean

def maxInt64 : Int := 9223372036854775807

/-- Why a figure does not exist. -/
inductive Reason
  | importedOrder | declaredGap | pendingReview | cng | method | sharedUsage | notAccepted | readingMissing
  | readingSuspect | meterChanged | importedMix | mixedProducts | readingOrder | noFullTank
  deriving DecidableEq, Repr

def Reason.code : Reason → String
  | importedOrder => "IMPORTED_ORDER" | declaredGap => "DECLARED_GAP" | pendingReview => "PENDING_REVIEW"
  | cng => "CNG_METHOD_UNSUPPORTED" | method => "METHOD_UNSUPPORTED" | sharedUsage => "SHARED_USAGE"
  | notAccepted => "PRODUCT_NOT_ACCEPTED" | readingMissing => "READING_MISSING" | readingSuspect => "READING_SUSPECT"
  | meterChanged => "METER_CHANGED" | importedMix => "IMPORTED_MIX" | mixedProducts => "MIXED_PRODUCTS"
  | readingOrder => "READING_ORDER" | noFullTank => "NO_FULL_TANK"

def text (r : Option Reason) : String := (r.map Reason.code).getD ""

/-- `domain.FuelMeasurement`: one fueling, as the review and the fleet left it. -/
structure Fuel where
  id : String
  asset : String := "A"
  product : String := "DIESEL_S10"
  unit : String := "L"
  segment : String := "s1"
  hourMeter : Bool := false
  approved : Bool := true
  refused : Bool := false
  imported : Bool := false
  unordered : Bool := false
  valid : Bool := true
  singleTank : Bool := true
  compatible : Bool := true
  full : Bool := true
  inPeriod : Bool := true
  reading : Int
  quantity : Int := 40000
  cents : Int := 24000

/-- The first missing evidence of one fueling: `FuelMeasurement.problem`. -/
def problem (hours : Bool) (m : Fuel) : Option Reason :=
  if m.unordered then some .importedOrder
  else if m.refused then some .declaredGap
  else if !m.approved && !m.imported then some .pendingReview
  else if m.product = "CNG" then some .cng
  else if m.unit ≠ "L" ∨ m.product = "" ∨ m.asset = "" ∨ m.quantity ≤ 0 ∨ m.cents < 0 then some .method
  else if !m.singleTank then some .sharedUsage
  else if !m.compatible then some .notAccepted
  else if m.segment = "" then some .readingMissing
  else if !m.valid ∨ m.reading < 0 then some .readingSuspect
  else if m.hourMeter ≠ hours then some .meterChanged
  else none

/-- A full tank that may open or close a span. -/
def anchor (hours : Bool) (m : Fuel) : Bool := m.full && decide (problem hours m = none)

/-- The span that waits for its closing full tank. -/
structure Open where
  opening : Fuel
  reason : Option Reason := none
  quantity : Int := 0
  cents : Int := 0
  last : Int
  imported : Bool
  count : Nat := 0

def start (m : Fuel) : Open := { opening := m, last := m.reading, imported := m.imported }

/-- Why the span has no figure once `m` entered the tank. -/
def why (hours : Bool) (o : Open) (m : Fuel) : Option Reason :=
  if m.imported ≠ o.opening.imported then some .importedMix
  else if o.reason ≠ none then o.reason
  else if problem hours m ≠ none then problem hours m
  else if m.product ≠ o.opening.product then some .mixedProducts
  else if m.segment ≠ o.opening.segment then some .meterChanged
  else if m.reading < o.last ∨ (anchor hours m = true ∧ m.reading ≤ o.opening.reading) then some .readingOrder
  else if maxInt64 - m.quantity < o.quantity ∨ maxInt64 - m.cents < o.cents then some .method
  else none

def add (hours : Bool) (o : Open) (m : Fuel) : Open :=
  { opening := o.opening, reason := why hours o m
    quantity := if why hours o m = none then o.quantity + m.quantity else o.quantity
    cents := if why hours o m = none then o.cents + m.cents else o.cents
    last := if why hours o m = none then m.reading else o.last
    imported := o.imported || m.imported, count := o.count + 1 }

/-- `domain.ConsumptionSpan`. -/
structure Span where
  openedBy : String
  closedBy : String
  asset : String
  product : String
  inPeriod : Bool
  imported : Bool
  reason : Option Reason
  openingReading : Int
  closingReading : Int
  usage : Int
  quantity : Int
  cents : Int
  fuelings : Nat

/-- The full tank `m` is already in `o`. -/
def close (o : Open) (m : Fuel) : Span :=
  { openedBy := o.opening.id, closedBy := m.id, asset := o.opening.asset, product := o.opening.product
    inPeriod := m.inPeriod, imported := o.imported, reason := o.reason
    openingReading := o.opening.reading, closingReading := m.reading
    usage := if o.reason = none then m.reading - o.opening.reading else 0
    quantity := if o.reason = none then o.quantity else 0
    cents := if o.reason = none then o.cents else 0, fuelings := o.count }

/-- What a vehicle still waits for after its last full tank. -/
structure Tail where
  openedBy : Option String := none
  reason : Option Reason := none
  fuelings : Nat := 0

structure State where
  waiting : Option Open := none
  spans : List Span := []
  tails : String → Option Tail := fun _ => none

/-- Another vehicle never continues the span of the previous one. -/
def current (s : State) (m : Fuel) : Option Open :=
  match s.waiting with
  | some o => if o.opening.asset = m.asset then some o else none
  | none => none

def tailAfter (hours : Bool) (s : State) (m : Fuel) : Tail :=
  let t := (s.tails m.asset).getD {}
  if anchor hours m then { openedBy := some m.id }
  else match current s m with
    | some o => { t with fuelings := t.fuelings + 1, reason := why hours o m }
    | none =>
      { t with fuelings := t.fuelings + 1
               reason := if m.full then problem hours m else if t.reason = none then some .noFullTank else t.reason }

/-- One turn of `domain.ConsumptionSpans`. -/
def step (hours : Bool) (s : State) (m : Fuel) : State :=
  { waiting := if anchor hours m then some (start m) else (current s m).map fun o => add hours o m
    spans := match current s m with
      | some o => if anchor hours m then s.spans ++ [close (add hours o m) m] else s.spans
      | none => s.spans
    tails := fun a => if a = m.asset then some (tailAfter hours s m) else s.tails a }

def run (hours : Bool) (events : List Fuel) : State := events.foldl (step hours) {}

/-! ### What an anchor is -/

/-- A full tank counts only with a decision, a usable reading and one tank for one liquid fuel. -/
@[rule "BR-FUEL-026"]
theorem an_anchor_is_a_full_tank_with_every_evidence (hours : Bool) (m : Fuel) (h : anchor hours m = true) :
    m.full = true ∧ (m.approved = true ∨ m.imported = true) ∧ m.refused = false ∧ m.valid = true ∧ m.segment ≠ "" ∧
      0 ≤ m.reading ∧ m.product ≠ "CNG" ∧ m.unit = "L" ∧ m.singleTank = true ∧ m.compatible = true ∧
      m.hourMeter = hours := by
  simp only [anchor, Bool.and_eq_true, decide_eq_true_eq] at h
  obtain ⟨full, clean⟩ := h
  unfold problem at clean
  repeat' split at clean
  all_goals cases said : m.approved <;> simp_all

/-- A partial or unknown fill never becomes a full tank, whatever the quantity. -/
@[rule "BR-FUEL-006"]
theorem no_quantity_makes_a_tank_full (hours : Bool) (m : Fuel) (q : Int) (h : m.full = false) :
    anchor hours { m with quantity := q } = false := by simp [anchor, h]

/-- With a second tank or energy source on one meter, no fueling opens, closes or enters a figure, and when nothing
else is missing the reason is `SHARED_USAGE`. Tanks that take the same products are one group and reach this
rule as `singleTank`, with one full tank for the whole group (BR-FUEL-036, `anchorTankGroups`). -/
@[rule "BR-FUEL-035"]
theorem a_second_tank_never_gives_a_figure (hours : Bool) (m : Fuel) (h : m.singleTank = false) :
    anchor hours m = false ∧ problem hours m ≠ none ∧
      (problem hours { m with singleTank := true } = none → problem hours m = some .sharedUsage) := by
  have p : problem hours m ≠ none := by
    unfold problem
    repeat' split
    all_goals simp_all
  refine ⟨by simp [anchor, p], p, fun clean => ?_⟩
  unfold problem at clean ⊢
  repeat' split at clean
  all_goals simp_all
  have decided : ¬ (m.approved = false ∧ m.imported = false) := by rintro ⟨x, y⟩; simp_all
  have amounts : ¬ (m.quantity ≤ 0 ∨ m.cents < 0) := by omega
  simp only [decided, amounts, ite_false]

/-! ### What a span is made of -/

def litres (l : List Fuel) : Int := (l.map Fuel.quantity).sum
def paid (l : List Fuel) : Int := (l.map Fuel.cents).sum

/-- A fueling that may be summed after this opening. -/
def Counts (hours : Bool) (o m : Fuel) : Prop :=
  problem hours m = none ∧ m.product = o.product ∧ m.segment = o.segment ∧ m.imported = o.imported

/-- What the span that waits stands for, after the fuelings `seen`. -/
def Holds (hours : Bool) (seen : List Fuel) (o : Open) : Prop :=
  ∃ before middle, seen = before ++ o.opening :: middle ∧ anchor hours o.opening = true ∧
    (∀ m ∈ middle, anchor hours m = false) ∧ (∀ m ∈ middle, m.asset = o.opening.asset) ∧
    o.count = middle.length ∧
    (o.reason = none → (∀ m ∈ middle, Counts hours o.opening m) ∧ o.quantity = litres middle ∧ o.cents = paid middle)

/-- What a finished span stands for. -/
def Good (hours : Bool) (seen : List Fuel) (s : Span) : Prop :=
  ∃ before opening middle closing after, seen = before ++ opening :: (middle ++ closing :: after) ∧
    anchor hours opening = true ∧ anchor hours closing = true ∧ (∀ m ∈ middle, anchor hours m = false) ∧
    (∀ m ∈ middle ++ [closing], m.asset = opening.asset) ∧
    s.openedBy = opening.id ∧ s.closedBy = closing.id ∧ s.fuelings = middle.length + 1 ∧
    (s.reason = none →
      (∀ m ∈ middle ++ [closing], Counts hours opening m) ∧
      s.usage = closing.reading - opening.reading ∧ 0 < s.usage ∧
      s.quantity = litres (middle ++ [closing]) ∧ s.cents = paid (middle ++ [closing])) ∧
    (s.reason ≠ none → s.usage = 0 ∧ s.quantity = 0 ∧ s.cents = 0)

theorem good_stays (hours : Bool) (seen : List Fuel) (m : Fuel) (s : Span) (h : Good hours seen s) :
    Good hours (seen ++ [m]) s := by
  obtain ⟨before, opening, middle, closing, after, e, rest⟩ := h
  exact ⟨before, opening, middle, closing, after ++ [m], by simp [e], rest⟩

/-- No figure survives a fueling that is not clean, of another product or of another meter. -/
theorem a_clean_step (hours : Bool) (o : Open) (m : Fuel) (h : why hours o m = none) :
    o.reason = none ∧ Counts hours o.opening m ∧ (anchor hours m = true → o.opening.reading < m.reading) := by
  unfold why at h
  repeat' split at h
  all_goals simp_all [Counts]

theorem holds_after (hours : Bool) (seen : List Fuel) (o : Open) (m : Fuel) (h : Holds hours seen o)
    (same : o.opening.asset = m.asset) (plain : anchor hours m = false) :
    Holds hours (seen ++ [m]) (add hours o m) := by
  obtain ⟨before, middle, e, full, between, vehicle, count, sums⟩ := h
  refine ⟨before, middle ++ [m], by simp [e, add], full, ?_, ?_, by simp [add, count], ?_⟩
  · intro x hx
    rcases List.mem_append.mp hx with hx | hx
    · exact between x hx
    · simp at hx; subst hx; exact plain
  · intro x hx
    rcases List.mem_append.mp hx with hx | hx
    · exact vehicle x hx
    · simp at hx; subst hx; exact same.symm
  · intro figure
    have clean : why hours o m = none := figure
    obtain ⟨r, c, _⟩ := a_clean_step hours o m clean
    obtain ⟨all, q, p⟩ := sums r
    refine ⟨?_, by simp [add, clean, q, litres], by simp [add, clean, p, paid]⟩
    intro x hx
    rcases List.mem_append.mp hx with hx | hx
    · exact all x hx
    · simp at hx; subst hx; exact c

theorem closed_is_good (hours : Bool) (seen : List Fuel) (o : Open) (m : Fuel) (h : Holds hours seen o)
    (same : o.opening.asset = m.asset) (full : anchor hours m = true) :
    Good hours (seen ++ [m]) (close (add hours o m) m) := by
  obtain ⟨before, middle, e, opened, between, vehicle, count, sums⟩ := h
  refine ⟨before, o.opening, middle, m, [], by simp [e], opened, full, between, ?_, rfl, rfl,
    by simp [close, add, count], ?_, ?_⟩
  · intro x hx
    rcases List.mem_append.mp hx with hx | hx
    · exact vehicle x hx
    · simp at hx; subst hx; exact same.symm
  · intro figure
    have clean : why hours o m = none := figure
    obtain ⟨r, c, ahead⟩ := a_clean_step hours o m clean
    obtain ⟨all, q, p⟩ := sums r
    refine ⟨?_, by simp [close, add, clean], ?_, by simp [close, add, clean, q, litres],
      by simp [close, add, clean, p, paid]⟩
    · intro x hx
      rcases List.mem_append.mp hx with hx | hx
      · exact all x hx
      · simp at hx; subst hx; exact c
    · have := ahead full
      simp [close, add, clean]
      omega
  · intro lost
    have bad : ¬ why hours o m = none := lost
    simp [close, add, bad]

def Inv (hours : Bool) (seen : List Fuel) (s : State) : Prop :=
  (∀ o, s.waiting = some o → Holds hours seen o) ∧ ∀ x ∈ s.spans, Good hours seen x

theorem current_same (s : State) (m : Fuel) (o : Open) (h : current s m = some o) :
    s.waiting = some o ∧ o.opening.asset = m.asset := by
  unfold current at h
  split at h
  · split at h <;> simp_all
  · simp at h

theorem inv_step (hours : Bool) (seen : List Fuel) (s : State) (m : Fuel) (h : Inv hours seen s) :
    Inv hours (seen ++ [m]) (step hours s m) := by
  obtain ⟨waits, spans⟩ := h
  constructor
  · intro o ho
    simp only [step] at ho
    split at ho
    · rename_i full
      simp at ho; subst ho
      exact ⟨seen, [], rfl, full, by simp, by simp, rfl, fun _ => ⟨by simp, rfl, rfl⟩⟩
    · rename_i plain
      cases c : current s m with
      | none => simp [c] at ho
      | some x =>
        simp [c] at ho; subst ho
        obtain ⟨w, same⟩ := current_same s m x c
        exact holds_after hours seen x m (waits x w) same (by simpa using plain)
  · intro x hx
    simp only [step] at hx
    cases c : current s m with
    | none => simp [c] at hx; exact good_stays hours seen m x (spans x hx)
    | some o =>
      simp only [c] at hx
      split at hx
      · rename_i full
        rcases List.mem_append.mp hx with hx | hx
        · exact good_stays hours seen m x (spans x hx)
        · simp at hx; subst hx
          obtain ⟨w, same⟩ := current_same s m o c
          exact closed_is_good hours seen o m (waits o w) same full
      · exact good_stays hours seen m x (spans x hx)

theorem inv_all (hours : Bool) (events seen : List Fuel) (s : State) (h : Inv hours seen s) :
    Inv hours (seen ++ events) (events.foldl (step hours) s) := by
  induction events generalizing seen s with
  | nil => simpa using h
  | cons m rest ih =>
    have := ih (seen ++ [m]) (step hours s m) (inv_step hours seen s m h)
    simpa using this

/-- The whole rule of the method. Every span lies between two consecutive full tanks of one vehicle. With a
figure, each fueling after the first tank up to the last one has all the evidence, the same product and the same
meter; the figure sums exactly them, and the usage is the last reading minus the first. Without one, it is zero. -/
@[rule "BR-FUEL-025" "BR-FUEL-027" "BR-FUEL-028" "BR-FUEL-029" "BR-FUEL-030"]
theorem every_span_is_proven_from_full_to_full (hours : Bool) (events : List Fuel) (s : Span)
    (h : s ∈ (run hours events).spans) : Good hours events s := by
  have := inv_all hours events [] {} ⟨by simp, by simp⟩
  simp only [List.nil_append] at this
  exact this.2 s h

/-- Both ends of every span are fuelings that somebody declared full, with a decision, a valid reading and one tank.
Nothing that was declared partial or unknown opens or closes one, however large it is. -/
@[rule "BR-FUEL-006" "BR-FUEL-026"]
theorem a_span_lies_between_two_declared_full_tanks (hours : Bool) (events : List Fuel) (s : Span)
    (h : s ∈ (run hours events).spans) :
    ∃ opening ∈ events, ∃ closing ∈ events, opening.id = s.openedBy ∧ closing.id = s.closedBy ∧
      ∀ m ∈ [opening, closing], m.full = true ∧ (m.approved = true ∨ m.imported = true) ∧ m.refused = false ∧
        m.valid = true ∧ m.singleTank = true := by
  obtain ⟨before, opening, middle, closing, after, e, o, c, _, _, i, j, _⟩ :=
    every_span_is_proven_from_full_to_full hours events s h
  refine ⟨opening, by simp [e], closing, by simp [e], i.symm, j.symm, ?_⟩
  intro m hm
  have full : anchor hours m = true := by
    rcases List.mem_cons.mp hm with hm | hm
    · exact hm ▸ o
    · exact (List.mem_singleton.mp hm) ▸ c
  obtain ⟨a, b, d, v, _, _, _, _, one, _⟩ := an_anchor_is_a_full_tank_with_every_evidence hours m full
  exact ⟨a, b, d, v, one⟩

/-- One fueling without a decision anywhere in the span takes the figure away. -/
@[rule "BR-FUEL-029"]
theorem a_measured_span_has_no_open_or_refused_fueling (hours : Bool) (o m : Fuel) (h : Counts hours o m) :
    (m.approved = true ∨ m.imported = true) ∧ m.refused = false := by
  have clean := h.1
  unfold problem at clean
  repeat' split at clean
  all_goals cases said : m.approved <;> simp_all

/-- A missing, suspect or voided reading takes it away too, and so does natural gas. -/
@[rule "BR-FUEL-028" "BR-FUEL-030"]
theorem a_measured_span_has_only_valid_readings_and_no_gas (hours : Bool) (o m : Fuel) (h : Counts hours o m) :
    m.segment ≠ "" ∧ m.valid = true ∧ m.product ≠ "CNG" := by
  have clean := h.1
  unfold problem at clean
  repeat' split at clean
  all_goals simp_all

/-- The first fueling that lacks evidence gives its own reason, and another product gives `MIXED_PRODUCTS`. -/
@[rule "BR-FUEL-028" "BR-FUEL-029" "BR-FUEL-030"]
theorem what_stops_a_span_is_named (hours : Bool) (o : Open) (m : Fuel) (first : o.reason = none)
    (kind : m.imported = o.opening.imported) :
    (∀ r, problem hours m = some r → (add hours o m).reason = some r) ∧
      (problem hours m = none → m.product ≠ o.opening.product → (add hours o m).reason = some .mixedProducts) := by
  constructor
  · intro r h; simp [add, why, kind, first, h]
  · intro h p; simp [add, why, kind, first, h, p]

/-- Later evidence never gives a lost figure back. -/
@[rule "BR-FUEL-028" "BR-FUEL-029"]
theorem a_lost_figure_stays_lost (hours : Bool) (o : Open) (m : Fuel) (h : o.reason ≠ none) :
    (add hours o m).reason ≠ none := by
  simp only [add, why]
  split
  · simp
  · simp [h]

/-! ### A vehicle without a figure says why -/

def TailInv (s : State) : Prop :=
  (∀ o, s.waiting = some o → ∃ t, s.tails o.opening.asset = some t ∧ t.openedBy ≠ none) ∧
    ∀ a t, s.tails a = some t → t.openedBy = none → t.reason ≠ none

theorem tail_step (hours : Bool) (s : State) (m : Fuel) (h : TailInv s) : TailInv (step hours s m) := by
  obtain ⟨opened, said⟩ := h
  constructor
  · intro o ho
    simp only [step] at ho ⊢
    split at ho
    · rename_i full
      simp at ho; subst ho
      exact ⟨tailAfter hours s m, by simp [start], by simp [tailAfter, full]⟩
    · rename_i plain
      cases c : current s m with
      | none => simp [c] at ho
      | some x =>
        simp [c] at ho; subst ho
        obtain ⟨w, same⟩ := current_same s m x c
        obtain ⟨t, ht, named⟩ := opened x w
        refine ⟨tailAfter hours s m, by simp [add, same], ?_⟩
        rw [same] at ht
        simp [tailAfter, plain, c, ht, named]
  · intro a t ht never
    simp only [step] at ht
    split at ht
    · rename_i here
      simp at ht; subst ht
      by_cases full : anchor hours m = true
      · simp [tailAfter, full] at never
      · cases c : current s m with
        | some x =>
          obtain ⟨w, same⟩ := current_same s m x c
          obtain ⟨t, ht, named⟩ := opened x w
          rw [same] at ht
          simp [tailAfter, full, c, ht, named] at never
        | none =>
          simp only [tailAfter, full, c]
          by_cases f : m.full = true
          · have dirty : problem hours m ≠ none := fun clean => full (by simp [anchor, f, clean])
            simpa [f] using dirty
          · by_cases r : ((s.tails m.asset).getD {}).reason = none <;> simp [f, r]
    · exact said a t ht never

/-- A vehicle that was never filled with every evidence shows a reason instead of a number. -/
@[rule "BR-FUEL-031"]
theorem no_full_tank_always_gives_a_reason (hours : Bool) (events : List Fuel) (a : String) (t : Tail)
    (h : (run hours events).tails a = some t) (never : t.openedBy = none) : t.reason ≠ none := by
  have keep : ∀ (l : List Fuel) (s : State), TailInv s → TailInv (l.foldl (step hours) s) := by
    intro l
    induction l with
    | nil => exact fun _ h => h
    | cons m rest ih => exact fun s h => ih _ (tail_step hours s m h)
  exact (keep events {} ⟨by simp, by simp⟩).2 a t h never

/-- Without two full tanks of one vehicle there is no figure, whatever else was bought in between: neither one
fueling alone nor a distance divided by the last purchase ever gives one. -/
@[rule "BR-FUEL-025" "BR-FUEL-031"]
theorem without_two_full_tanks_there_is_no_figure (hours : Bool) (events : List Fuel)
    (few : ∀ asset, (events.filter fun m => m.full && decide (m.asset = asset)).length ≤ 1) :
    (run hours events).spans = [] := by
  apply List.eq_nil_iff_forall_not_mem.mpr
  intro s h
  obtain ⟨before, opening, middle, closing, after, e, o, c, _, same, _⟩ :=
    every_span_is_proven_from_full_to_full hours events s h
  have one := (an_anchor_is_a_full_tank_with_every_evidence hours opening o).1
  have two := (an_anchor_is_a_full_tank_with_every_evidence hours closing c).1
  have vehicle := same closing (by simp)
  have := few opening.asset
  simp [e, List.filter_append, one, two, vehicle] at this
  omega

/-! ### Which spans a period sums -/

/-- `domain.ClosedIntervals` and `ClosedHourIntervals`: the measured spans and how many were left out. -/
def closedIn (spans : List Span) : List Span × Nat :=
  let inside := spans.filter (·.inPeriod)
  (inside.filter fun s => decide (s.reason = none), (inside.filter fun s => decide (s.reason ≠ none)).length)

/-- Every span that closes in the period is in the figure or in the count beside it. -/
@[rule "BR-FUEL-032"]
theorem what_is_left_out_is_counted (spans : List Span) :
    (closedIn spans).1.length + (closedIn spans).2 = (spans.filter (·.inPeriod)).length ∧
      ∀ s ∈ (closedIn spans).1, s.reason = none := by
  constructor
  · simp only [closedIn]
    induction spans.filter (·.inPeriod) with
    | nil => rfl
    | cons s rest ih => by_cases r : s.reason = none <;> simp [r] <;> simp at ih <;> omega
  · intro s hs
    simpa using (List.mem_filter.mp hs).2

/-! ### Ratios are ratios of sums (BR-MONEY-008) -/

structure Interval where
  product : String := "DIESEL_S10"
  usage : Int
  quantity : Int
  cents : Int
  deriving Inhabited

/-- An interval without usage or quantity has no weight. -/
def counted (i : Interval) : Bool := decide (0 < i.usage) && decide (0 < i.quantity)

def usages (l : List Interval) : Int := (l.map (·.usage)).sum
def quantities (l : List Interval) : Int := (l.map (·.quantity)).sum
def costs (l : List Interval) : Int := (l.map (·.cents)).sum

/-- Half up, for a non-negative ratio: the display of `formatRatDecimal`. -/
def rounded (num den : Int) : Int := (2 * num + den) / (2 * den)

/-- `domain.costPerUnit`. -/
def perUnit (cents scale usage : Int) : Int := (cents * scale + usage / 2) / usage

structure Figure where
  usage : Int
  quantity : Int
  cents : Int
  /-- The displayed ratio in hundredths: kilometres per litre or litres per hour. -/
  shown : Int
  /-- Cents per kilometre or hour. -/
  rate : Int
  count : Nat
  deriving DecidableEq

/-- The checks and sums that both ratios share. A distance is refused for gas even without weight. -/
def figure (hours : Bool) (l : List Interval) : Except String Figure :=
  let used := l.filter counted
  let (d, q, c) := (usages used, quantities used, costs used)
  let empty := if hours then "NO_HOUR_BASIS" else "NO_CLOSED_INTERVAL"
  let rate := perUnit c (if hours then 3600 else 1000) d
  if (if hours then used else l).any (fun i => i.product = "CNG") then .error "METHOD_UNSUPPORTED"
  else if used.any (fun i => i.cents < 0) then .error "METHOD_UNSUPPORTED"
  else if used.any (fun i => i.product ≠ (used.map (·.product)).headD "") then .error "METHOD_UNSUPPORTED"
  else if maxInt64 < d ∨ maxInt64 < q ∨ maxInt64 < c then .error "METHOD_UNSUPPORTED"
  else if d ≤ 0 ∨ q ≤ 0 then .error empty
  else if maxInt64 < rate then .error "METHOD_UNSUPPORTED"
  else .ok { usage := d, quantity := q, cents := c, rate, count := used.length
             shown := if hours then rounded (q * 360) d else rounded (d * 100) q }

theorem rounded_is_the_nearest (n d : Int) (h : 0 < d) :
    2 * (rounded n d * d) ≤ 2 * n + d ∧ 2 * n - d < 2 * (rounded n d * d) := by
  have low := Int.ediv_mul_le (2 * n + d) (b := 2 * d) (by omega)
  have high := Int.lt_ediv_add_one_mul_self (2 * n + d) (b := 2 * d) (by omega)
  have e : (2 * n + d) / (2 * d) * (2 * d) = 2 * (rounded n d * d) := by simp only [rounded]; grind
  have e' : ((2 * n + d) / (2 * d) + 1) * (2 * d) = 2 * (rounded n d * d) + 2 * d := by simp only [rounded]; grind
  omega

/-- A figure divides the summed usage by the summed quantity, rounded only for the display. Nothing of a refused
or empty interval is in it, and all of it is one product. -/
@[rule "BR-FUEL-032"]
theorem a_distance_figure_divides_the_sums (l : List Interval) (f : Figure) (h : figure false l = .ok f) :
    f.usage = usages (l.filter counted) ∧ f.quantity = quantities (l.filter counted) ∧
      f.cents = costs (l.filter counted) ∧ f.count = (l.filter counted).length ∧ 0 < f.usage ∧ 0 < f.quantity ∧
      2 * (f.shown * f.quantity) ≤ 2 * (f.usage * 100) + f.quantity ∧
      2 * (f.usage * 100) - f.quantity < 2 * (f.shown * f.quantity) ∧
      ∀ i ∈ l, i.product ≠ "CNG" := by
  simp only [figure, Bool.false_eq_true, ↓reduceIte] at h
  repeat' split at h
  all_goals simp at h
  subst h
  rename_i gas _ _ _ _ _
  have near := rounded_is_the_nearest (usages (l.filter counted) * 100) (quantities (l.filter counted)) (by omega)
  refine ⟨rfl, rfl, rfl, rfl, by simp; omega, by simp; omega, ?_, ?_, ?_⟩
  · simpa using near.1
  · simpa using near.2
  · simpa using gas

theorem weight (l : List Interval) (a b : Int) (h : ∀ i ∈ l, i.usage * b ≤ a * i.quantity) :
    usages l * b ≤ a * quantities l := by
  induction l with
  | nil => simp [usages, quantities]
  | cons i rest ih =>
    have one := h i (by simp)
    have others := ih fun x hx => h x (by simp [hx])
    simp only [usages, quantities, List.map_cons, List.sum_cons] at *
    rw [Int.add_mul, Int.mul_add]
    omega

/-- The figure is never better than its best interval. An average of ratios would let a short interval weigh as
much as a long one; a ratio of sums cannot. -/
@[rule "BR-FUEL-032"]
theorem a_figure_is_never_better_than_its_best_interval (l : List Interval) (f : Figure) (a b : Int)
    (h : figure false l = .ok f) (best : ∀ i ∈ l, counted i = true → i.usage * b ≤ a * i.quantity) :
    f.usage * b ≤ a * f.quantity := by
  obtain ⟨u, q, _⟩ := a_distance_figure_divides_the_sums l f h
  rw [u, q]
  refine weight _ a b fun i hi => ?_
  have := List.mem_filter.mp hi
  exact best i this.1 this.2

/-- No ratio mixes two products, and an interval of another one is never dropped in silence. -/
@[rule "BR-FUEL-005"]
theorem a_figure_is_of_one_product (hours : Bool) (l : List Interval) (f : Figure) (h : figure hours l = .ok f)
    (i j : Interval) (hi : i ∈ l.filter counted) (hj : j ∈ l.filter counted) : i.product = j.product := by
  simp only [figure] at h
  repeat' split at h
  all_goals first | (simp at h; done) | skip
  all_goals rename_i _ _ one _ _ _
  all_goals simp only [List.any_eq_true, decide_eq_true_eq, not_exists, not_and, Decidable.not_not] at one
  all_goals exact (one i hi).trans (one j hj).symm

theorem sums_ignore_the_order (a b : List Interval) (h : a.Perm b) :
    usages a = usages b ∧ quantities a = quantities b ∧ costs a = costs b := by
  induction h with
  | nil => simp
  | cons x _ ih => simpa [usages, quantities, costs] using ih
  | swap x y l => simp [usages, quantities, costs]; omega
  | trans _ _ one two => exact ⟨one.1.trans two.1, one.2.1.trans two.2.1, one.2.2.trans two.2.2⟩

/-- Another product than the first one is there exactly when two products are there. -/
theorem mixed_means_two_products (l : List Interval) :
    l.any (fun i => i.product ≠ (l.map (·.product)).headD "") = true ↔ ∃ i ∈ l, ∃ j ∈ l, i.product ≠ j.product := by
  simp only [List.any_eq_true, decide_eq_true_eq]
  cases l with
  | nil => simp
  | cons first rest =>
    simp only [List.map_cons, List.headD_cons]
    constructor
    · rintro ⟨i, hi, other⟩
      exact ⟨i, hi, first, by simp, other⟩
    · rintro ⟨i, hi, j, hj, other⟩
      by_cases same : i.product = first.product
      · exact ⟨j, hj, fun e => other (same.trans e.symm)⟩
      · exact ⟨i, hi, same⟩

/-- The order in which the intervals arrive changes neither the figure nor the reason for not having one. -/
@[rule "BR-FUEL-032"]
theorem the_order_of_the_intervals_changes_nothing (hours : Bool) (a b : List Interval) (h : a.Perm b) :
    figure hours a = figure hours b := by
  have used := h.filter counted
  obtain ⟨u, q, c⟩ := sums_ignore_the_order _ _ used
  have mixed : (a.filter counted).any (fun i => i.product ≠ ((a.filter counted).map (·.product)).headD "") =
      (b.filter counted).any (fun i => i.product ≠ ((b.filter counted).map (·.product)).headD "") := by
    rw [Bool.eq_iff_iff, mixed_means_two_products, mixed_means_two_products]
    simp only [used.mem_iff]
  have gas : (if hours then a.filter counted else a).any (fun i => i.product = "CNG") =
      (if hours then b.filter counted else b).any (fun i => i.product = "CNG") := by
    cases hours
    · exact h.any_eq
    · exact used.any_eq
  have cost : (a.filter counted).any (fun i => i.cents < 0) = (b.filter counted).any (fun i => i.cents < 0) :=
    used.any_eq
  simp only [figure, u, q, c, mixed, gas, cost, used.length_eq]

/-! ### Cases for the code -/

def fuelJson (m : Fuel) : Json :=
  let flags := [("HourMeter", m.hourMeter), ("Approved", m.approved), ("Refused", m.refused), ("Imported", m.imported),
    ("Unordered", m.unordered), ("Valid", m.valid), ("SingleTank", m.singleTank), ("Compatible", m.compatible),
    ("Full", m.full), ("InPeriod", m.inPeriod)]
  -- A flag that is absent is false.
  Json.mkObj <| [("ID", Json.str m.id), ("AssetID", Json.str m.asset), ("Product", Json.str m.product),
    ("Unit", Json.str m.unit), ("Segment", Json.str m.segment), ("Reading", toJson m.reading),
    ("Quantity", toJson m.quantity), ("Cents", toJson m.cents)] ++
    (flags.filter (·.2)).map fun f => (f.1, Json.bool true)

def spanJson (s : Span) : Json :=
  Json.mkObj [("OpenedBy", s.openedBy), ("ClosedBy", s.closedBy), ("AssetID", s.asset), ("Product", s.product),
    ("InPeriod", s.inPeriod), ("Imported", s.imported), ("Reason", text s.reason),
    ("OpeningReading", toJson s.openingReading), ("ClosingReading", toJson s.closingReading),
    ("Usage", toJson s.usage), ("QuantityMilli", toJson s.quantity), ("CostCentavos", toJson s.cents),
    ("Fuelings", s.fuelings)]

def tailJson (t : Tail) : Json :=
  Json.mkObj [("OpenedBy", t.openedBy.getD ""), ("Reason", text t.reason), ("Fuelings", t.fuelings)]

/-- One fueling for each thing that can be wrong with it, and some that are right. -/
def variants : List (Fuel → Fuel) :=
  [ id, fun m => { m with full := false }, fun m => { m with unordered := true }, fun m => { m with refused := true },
    fun m => { m with approved := false }, fun m => { m with approved := false, refused := true },
    fun m => { m with product := "CNG", unit := "M3" }, fun m => { m with product := "ELECTRICITY", unit := "KWH" },
    fun m => { m with product := "" }, fun m => { m with quantity := 0 }, fun m => { m with cents := -1 },
    fun m => { m with cents := 0 }, fun m => { m with singleTank := false }, fun m => { m with compatible := false },
    fun m => { m with segment := "" }, fun m => { m with valid := false }, fun m => { m with reading := -1 },
    fun m => { m with segment := "s2" }, fun m => { m with product := "DIESEL_S500" },
    fun m => { m with hourMeter := true }, fun m => { m with approved := false, imported := true },
    fun m => { m with inPeriod := false }, fun m => { m with asset := "B" }, fun m => { m with asset := "" },
    fun m => { m with full := false, reading := 90 }, fun m => { m with full := false, reading := 100 },
    fun m => { m with full := false, quantity := maxInt64 }, fun m => { m with full := false, cents := maxInt64 } ]

def fill (id : String) (reading : Int) : Fuel := { id, reading }

/-- The variant opens, enters, closes or follows a span; then two variants meet in one span. -/
def histories : List (List Fuel) :=
  let part (id : String) (r : Int) : Fuel := { fill id r with full := false }
  let pairs := [1, 3, 4, 14, 15, 17, 18, 20].filterMap fun i => variants[i]?
  [[], [part "a" 100], [part "a" 100, part "b" 200], [fill "a" 100, fill "b" 100], [fill "a" 100, fill "b" 101],
    [fill "a" 100, part "b" 300, part "c" 200, fill "d" 400], [fill "a" 100, fill "b" 200, fill "c" 350],
    [fill "a" 100, part "b" 200, fill "c" 300, part "d" 400, fill "e" 500, part "f" 600],
    [fill "a" 100, { fill "b" 50 with asset := "B" }, fill "c" 200, { fill "d" 90 with asset := "B" }]] ++
  variants.map (fun v => [v (fill "a" 100), fill "b" 200]) ++
  variants.map (fun v => [fill "a" 100, v (part "b" 150), fill "c" 200]) ++
  variants.map (fun v => [fill "a" 100, v (fill "b" 200), part "c" 250]) ++
  variants.map (fun v => [v (part "a" 100)]) ++
  pairs.flatMap fun v => pairs.map fun w => [fill "a" 100, v (part "b" 150), w (part "c" 160), fill "d" 200]

def spanCases : Array Json :=
  ((histories.map fun l => (false, l)) ++ [(true, [fill "a" 100, fill "b" 200]),
    (true, [{ fill "a" 100 with hourMeter := true }, { fill "b" 200 with hourMeter := true }]),
    (true, [{ fill "a" 100 with hourMeter := true }, { fill "b" 200 with hourMeter := true, approved := false },
      { fill "c" 300 with hourMeter := true }])]).map (fun (hours, l) =>
    let s := run hours l
    let assets := (l.map (·.asset)).eraseDups
    vector (Json.mkObj [("hours", hours), ("events", Json.arr (l.map fuelJson).toArray)])
      (Json.mkObj [("spans", Json.arr (s.spans.map spanJson).toArray),
        ("measured", Json.arr ((closedIn s.spans).1.map fun x => Json.str x.closedBy).toArray),
        ("excluded", (closedIn s.spans).2),
        ("tails", Json.mkObj (assets.map fun a => (a, tailJson ((s.tails a).getD {}))))])) |>.toArray

def ratioCases : Array Json :=
  let i (u q c : Int) : Interval := { usage := u, quantity := q, cents := c }
  let one := [i 380000 40000 24000, i 100000 9000 5400, i 1 1 0, i 7 3 1, i 3 7 5, i 200 1 1, i 0 5 5, i 5 0 5,
    i (-5) 5 5, i 5 5 (-1), i 8 1000 0, { i 5 5 5 with product := "CNG" }, { i 0 5 5 with product := "CNG" },
    { i 9000 700 400 with product := "ETHANOL" }, { i 0 700 400 with product := "ETHANOL" },
    i maxInt64 5 5, i 5 maxInt64 5, i 1 1 maxInt64]
  let lists := [] :: one.map (fun x => [x]) ++
    one.flatMap (fun x => [one[0]!, one[3]!, one[13]!].map fun y => [y, x]) ++
    [[i 1 1 1, i 1 1 1, i 1 1 1], [i 1000 100 60, i 2000 150 90, i 0 1 1, i 3000 280 170],
      [i 2 3 1, i 2 3 1, i 2 3 1, i 2 3 1]]
  ([false, true].flatMap fun (hours : Bool) => lists.map fun l =>
    vector (Json.mkObj [("hours", hours), ("intervals", Json.arr (l.map fun x => Json.mkObj [("product", x.product),
        ("usage", toJson x.usage), ("quantity", toJson x.quantity), ("cents", toJson x.cents)]).toArray)])
      (match figure hours l with
        | .error reason => Json.mkObj [("reason", reason)]
        | .ok f => Json.mkObj [("usage", toJson f.usage), ("quantity", toJson f.quantity), ("cents", toJson f.cents),
            ("shown", toString f.shown), ("rate", toJson f.rate), ("count", f.count),
              ("small", decide (f.count < 3))])).toArray

def vectors : List Vectors :=
  [ ⟨"fuelings/consumption-spans", ["BR-FUEL-006", "BR-FUEL-025", "BR-FUEL-026", "BR-FUEL-027", "BR-FUEL-028",
      "BR-FUEL-029", "BR-FUEL-030", "BR-FUEL-031", "BR-FUEL-032", "BR-FUEL-035"], spanCases⟩,
    ⟨"fuelings/consumption-ratio", ["BR-FUEL-005", "BR-FUEL-032"], ratioCases⟩ ]

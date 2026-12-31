import Abastevo.Rules.CoreFleet
import Abastevo.Rules.FuelingsSpans

/-! Indicators of a company (`docs/enterprise/modules/intelligence.md` §4, BR-KPI-004, 009 and 015). The spans and
the figures are those of `FuelingsSpans`, the price comparison is the one of `CoreFleet`. -/

namespace Abastevo.ClaimsKpi

open FuelingsSpans

/-! ### A ratio divides sums (BR-KPI-004, BR-KPI-015) -/

/-- What stands behind a figure, for distances and for hours. -/
theorem behind_a_figure (hours : Bool) (l : List Interval) (f : Figure) (h : figure hours l = .ok f) :
    let used := l.filter counted
    f.usage = usages used ∧ f.quantity = quantities used ∧ f.cents = costs used ∧ f.count = used.length ∧
      0 < f.usage ∧ 0 < f.quantity ∧
      f.shown = (if hours then rounded (quantities used * 360) (usages used)
        else rounded (usages used * 100) (quantities used)) ∧
      f.rate = perUnit (costs used) (if hours then 3600 else 1000) (usages used) := by
  simp only [figure] at h
  repeat' split at h
  all_goals simp at h
  all_goals subst h
  all_goals simp_all
  all_goals omega

/-- One record or the same record in many parts, wherever it stands in the group: the figure and the cost of the group
are the same. An average of the ratios of the records would change with the number of parts. -/
@[rule "BR-KPI-004"]
theorem dividing_a_record_changes_no_figure (hours : Bool) (before after parts : List Interval) (whole : Interval)
    (f g : Figure) (weighs : counted whole = true) (all : ∀ p ∈ parts, counted p = true)
    (u : usages parts = whole.usage) (q : quantities parts = whole.quantity) (c : costs parts = whole.cents)
    (one : figure hours (before ++ whole :: after) = .ok f)
    (many : figure hours (before ++ (parts ++ after)) = .ok g) :
    f.shown = g.shown ∧ f.rate = g.rate ∧ f.usage = g.usage ∧ f.quantity = g.quantity ∧ f.cents = g.cents := by
  have keep : parts.filter counted = parts := List.filter_eq_self.mpr all
  have x := behind_a_figure hours _ f one
  have y := behind_a_figure hours _ g many
  simp only [List.filter_append, List.filter_cons, weighs, ite_true, keep, usages, quantities, costs, List.map_append,
    List.map_cons, List.sum_append, List.sum_cons] at x y u q c
  obtain ⟨x1, x2, x3, _, _, _, x4, x5⟩ := x
  obtain ⟨y1, y2, y3, _, _, _, y4, y5⟩ := y
  have a := u; have b := q; have d := c
  rw [← Int.add_assoc, ← Int.add_assoc] at *
  simp_all

/-- Only what a person sees is rounded, to the nearest hundredth and to the nearest centavo. The sums that are kept
beside it are exact, so the exact ratio is never lost. -/
@[rule "BR-KPI-015"]
theorem only_the_shown_number_is_rounded (hours : Bool) (l : List Interval) (f : Figure)
    (h : figure hours l = .ok f) :
    let used := l.filter counted
    let (over, under) := if hours then (f.quantity * 360, f.usage) else (f.usage * 100, f.quantity)
    let paid := f.cents * (if hours then 3600 else 1000)
    f.usage = usages used ∧ f.quantity = quantities used ∧ f.cents = costs used ∧
      (2 * (f.shown * under) ≤ 2 * over + under ∧ 2 * over - under < 2 * (f.shown * under)) ∧
      (2 * (f.rate * f.usage) ≤ 2 * paid + f.usage ∧ 2 * paid - f.usage < 2 * (f.rate * f.usage)) := by
  obtain ⟨u, q, c, _, pu, pq, s, r⟩ := behind_a_figure hours l f h
  have near : ∀ (cents scale usage : Int), 0 < usage →
      2 * (perUnit cents scale usage * usage) ≤ 2 * (cents * scale) + usage ∧
        2 * (cents * scale) - usage < 2 * (perUnit cents scale usage * usage) := by
    intro cents scale usage pos
    have low := Int.ediv_mul_le (cents * scale + usage / 2) (b := usage) (by omega)
    have high := Int.lt_ediv_add_one_mul_self (cents * scale + usage / 2) (b := usage) pos
    simp only [perUnit]
    rw [Int.add_mul, Int.one_mul] at high
    omega
  have rate := near f.cents (if hours then 3600 else 1000) f.usage pu
  rw [c, u, ← r, ← c, ← u] at rate
  cases hours
  · have shown_ := rounded_is_the_nearest (f.usage * 100) f.quantity pq
    simp only [Bool.false_eq_true, ite_false] at s ⊢
    rw [u, q, ← s, ← u, ← q] at shown_
    exact ⟨u, q, c, shown_, rate⟩
  · have shown_ := rounded_is_the_nearest (f.quantity * 360) f.usage pu
    simp only [ite_true] at s ⊢
    rw [u, q, ← s, ← u, ← q] at shown_
    exact ⟨u, q, c, shown_, rate⟩

/-! ### The period of an interval (BR-KPI-009) -/

/-- The fuelings as the reader of a period sees them: `day` is the reporting day, and the period holds its first day
and not the one after its last. -/
def seenFrom (day : String → Nat) (first next : Nat) (m : Fuel) : Fuel :=
  { m with inPeriod := decide (first ≤ day m.id ∧ day m.id < next) }

def dated (day : String → Nat) (first next : Nat) (s : Span) : Span :=
  { s with inPeriod := decide (first ≤ day s.closedBy ∧ day s.closedBy < next) }

/-- A period never changes which intervals exist: it only marks each one by the day of the fueling that closes it. -/
theorem a_period_only_marks_the_intervals (hours : Bool) (day : String → Nat) (first next : Nat)
    (events : List Fuel) :
    (run hours (events.map (seenFrom day first next))).spans =
      (run hours events).spans.map (dated day first next) := by
  let mark := seenFrom day first next
  let open_ (o : Open) : Open := { o with opening := mark o.opening }
  have all : ∀ (l : List Fuel) (s t : State), t.waiting = s.waiting.map open_ →
      t.spans = s.spans.map (dated day first next) →
      ((l.map mark).foldl (step hours) t).spans = (l.foldl (step hours) s).spans.map (dated day first next) := by
    intro l
    induction l with
    | nil => intro s t _ e; exact e
    | cons m rest ih =>
      intro s t w e
      have same : anchor hours (mark m) = anchor hours m := rfl
      have now : current t (mark m) = (current s m).map open_ := by
        unfold current
        rw [w]
        cases s.waiting with
        | none => rfl
        | some o =>
          show (if o.opening.asset = m.asset then some (open_ o) else none) = _
          by_cases v : o.opening.asset = m.asset <;> simp [v]
      refine ih (step hours s m) (step hours t (mark m)) ?_ ?_
      · simp only [step, same, now]
        split
        · rfl
        · cases current s m <;> rfl
      · simp only [step, same, now]
        cases current s m with
        | none => exact e
        | some o =>
          simp only [Option.map_some]
          split
          · rw [e, List.map_append]; rfl
          · exact e
  exact all events {} {} rfl rfl

/-- Two periods that touch hold every interval of the time they cover exactly once, in the figure or in the count of
what was left out, whatever day its first fueling has: nothing falls between them and nothing counts twice. -/
@[rule "BR-KPI-009"]
theorem periods_that_touch_count_each_interval_once (hours : Bool) (day : String → Nat) (first middle next : Nat)
    (events : List Fuel) (order_ : first ≤ middle ∧ middle ≤ next) :
    let within a b := closedIn (run hours (events.map (seenFrom day a b))).spans
    (within first next).1.length = (within first middle).1.length + (within middle next).1.length ∧
      ((within first next).1.map (·.usage)).sum =
        ((within first middle).1.map (·.usage)).sum + ((within middle next).1.map (·.usage)).sum ∧
      ((within first next).1.map (·.quantity)).sum =
        ((within first middle).1.map (·.quantity)).sum + ((within middle next).1.map (·.quantity)).sum ∧
      (within first next).2 = (within first middle).2 + (within middle next).2 := by
  simp only [a_period_only_marks_the_intervals, closedIn]
  induction (run hours events).spans with
  | nil => simp
  | cons s rest ih =>
    obtain ⟨a, b, c, d⟩ := ih
    by_cases x : first ≤ day s.closedBy <;> by_cases y : day s.closedBy < middle <;>
      by_cases z : day s.closedBy < next <;> by_cases r : s.reason = none <;>
      (first | omega | skip) <;>
      simp [dated, x, y, z, r, show middle ≤ day s.closedBy ↔ ¬day s.closedBy < middle by omega] at a b c d ⊢ <;>
      omega

/-! ### A price needs a fair reference

No code of the product compares a price yet, so BR-KPI-012 does not rest on this theorem. -/

open CoreFleet (Comparison compare)

/-- One wrong fact of the reference is enough: no other fact of the comparison brings the amount back. -/
theorem one_wrong_fact_of_the_reference_leaves_no_amount (c : Comparison) (other : String)
    (differs : other ≠ c.condition) (few : Nat) (low : few < c.minStations) :
    ∀ spoiled ∈ [{ c with reference := none }, { c with sameProduct := false }, { c with sameUnit := false },
        { c with place := false }, { c with age := c.maxAge + 1 }, { c with city := true, stations := few },
        { c with referenceCondition := other }],
      ∃ reason, compare spoiled = .error reason := by
  have refused : ∀ x : Comparison, (∀ v, compare x ≠ .ok v) → ∃ reason, compare x = .error reason := by
    intro x no
    cases e : compare x with
    | error reason => exact ⟨reason, rfl⟩
    | ok v => exact absurd e (no v)
  intro spoiled m
  refine refused spoiled fun v ok => ?_
  obtain ⟨⟨p, is, _⟩, product, unit, place, age, stations, condition⟩ :=
    CoreFleet.a_difference_needs_a_fair_reference spoiled v ok
  simp only [List.mem_cons, List.not_mem_nil, or_false] at m
  rcases m with rfl | rfl | rfl | rfl | rfl | rfl | rfl
  · simp at is
  · simp at product
  · simp at unit
  · simp at place
  · simp only at age; omega
  · have := stations rfl; simp only at this; omega
  · exact differs condition.symm

def vectors : List Vectors := []

end Abastevo.ClaimsKpi

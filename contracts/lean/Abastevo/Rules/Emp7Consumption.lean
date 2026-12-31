import Abastevo.Rules.FuelingsSpans

/-! What the panel shows of the consumption of a vehicle (`docs/enterprise/contract.md`, B-BR-EMP-741 and 742). The
model of the intervals and its cases are the ones of `FuelingsSpans`; the lines of a vehicle are here. -/

namespace Abastevo.Emp7Consumption

open Lean FuelingsSpans

/-- Induction from the end of a list, as the fuelings arrive. -/
theorem from_the_end {α : Type} {motive : List α → Prop} (nil : motive [])
    (append_singleton : ∀ before last, motive before → motive (before ++ [last])) (l : List α) : motive l := by
  have back : ∀ r : List α, motive r.reverse := by
    intro r
    induction r with
    | nil => simpa using nil
    | cons a rest ih => simpa using append_singleton _ a ih
  simpa using back l.reverse

theorem run_append (hours : Bool) (events : List Fuel) (m : Fuel) :
    run hours (events ++ [m]) = step hours (run hours events) m := by simp [run]

/-- Every interval ends in a fueling of the list, which says whether it lies in the period. -/
theorem closed_by_a_fueling (hours : Bool) (events : List Fuel) :
    ∀ s ∈ (run hours events).spans, ∃ m ∈ events, m.full = true ∧ m.id = s.closedBy ∧ m.inPeriod = s.inPeriod := by
  induction events using from_the_end with
  | nil => simp [run]
  | append_singleton before m ih =>
    intro s mem
    rw [run_append] at mem
    have old : s ∈ (run hours before).spans →
        ∃ x ∈ before ++ [m], x.full = true ∧ x.id = s.closedBy ∧ x.inPeriod = s.inPeriod := fun h =>
      let ⟨x, there, rest⟩ := ih s h
      ⟨x, List.mem_append_left _ there, rest⟩
    simp only [step] at mem
    split at mem
    · split at mem
      · rename_i full
        rcases List.mem_append.mp mem with h | h
        · exact old h
        · simp only [List.mem_singleton] at h
          subst h
          simp only [anchor, Bool.and_eq_true] at full
          exact ⟨m, by simp, full.1, rfl, rfl⟩
      · exact old mem
    · exact old mem

/-- What the panel sums lies between two full tanks with a valid reading, approved or imported (B-BR-EMP-839). It is
every fueling that entered after the first one up to and including the last one. The last one is inside the period of
the filter. -/
@[rule "B-BR-EMP-741"]
theorem the_panel_sums_only_what_was_measured_between_two_full_tanks (hours : Bool) (events : List Fuel) (s : Span)
    (h : s ∈ (closedIn (run hours events).spans).1) :
    (∃ before opening middle closing after, events = before ++ opening :: (middle ++ closing :: after)
      ∧ anchor hours opening = true ∧ anchor hours closing = true
      ∧ s.openedBy = opening.id ∧ s.closedBy = closing.id ∧ (∀ m ∈ middle, m.asset = opening.asset ∧ m.full = false)
      ∧ closing.asset = opening.asset ∧ s.usage = closing.reading - opening.reading ∧ 0 < s.usage
      ∧ s.quantity = litres (middle ++ [closing]) ∧ s.cents = paid (middle ++ [closing]))
      ∧ ∃ m ∈ events, m.full = true ∧ m.id = s.closedBy ∧ m.inPeriod = true := by
  obtain ⟨inside, clean⟩ := List.mem_filter.mp h
  obtain ⟨mem, period⟩ := List.mem_filter.mp inside
  simp only [decide_eq_true_eq] at clean
  obtain ⟨before, opening, middle, closing, after, whole, first, last, plain, asset, by_, to_, _, sums, _⟩ :=
    every_span_is_proven_from_full_to_full hours events s mem
  obtain ⟨counts, usage, more, quantity, cents⟩ := sums clean
  refine ⟨⟨before, opening, middle, closing, after, whole, first, last, by_, to_,
    fun m hm => ⟨asset m (by simp [hm]), ?_⟩, asset closing (by simp), usage, more, quantity, cents⟩, ?_⟩
  · have no := plain m hm
    have fine := (counts m (by simp [hm])).1
    simpa [anchor, fine] using no
  · obtain ⟨m, there, full, id, at_⟩ := closed_by_a_fueling hours events s mem
    exact ⟨m, there, full, id, at_.trans period⟩

/-! ### The lines of a vehicle -/

/-- One interval of the period, as `consumptionTotals` receives it. -/
structure Piece where
  asset : String := "A"
  product : String := "DIESEL_S10"
  hours : Bool := false
  imported : Bool := false
  reason : Option Reason := none
  usage : Int := 0
  quantity : Int := 0
  cents : Int := 0

/-- `application.ConsumptionTotal`, with the vehicle it belongs to. -/
structure Line where
  asset : String
  product : String
  hours : Bool
  imported : Bool
  usage : Int := 0
  quantity : Int := 0
  cents : Int := 0
  spans : Nat := 0
  insufficient : Nat := 0

/-- What one line is about: a vehicle, a fuel, a meter, and either records or history. -/
abbrev Key := String × String × Bool × Bool

def Piece.key (p : Piece) : Key := (p.asset, p.product, p.hours, p.imported)
def Line.key (t : Line) : Key := (t.asset, t.product, t.hours, t.imported)

/-- An interval with a reason, or one that no longer fits the sum, is only counted. -/
def put (p : Piece) (t : Line) : Line :=
  if p.reason ≠ none ∨ maxInt64 - p.usage < t.usage ∨ maxInt64 - p.quantity < t.quantity
      ∨ maxInt64 - p.cents < t.cents then { t with insufficient := t.insufficient + 1 }
  else { t with usage := t.usage + p.usage, quantity := t.quantity + p.quantity, cents := t.cents + p.cents
                spans := t.spans + 1 }

def blank (p : Piece) : Line := { asset := p.asset, product := p.product, hours := p.hours, imported := p.imported }

/-- The first line with the same key takes the interval; without one there is a new line at the end. -/
def enter (p : Piece) : List Line → List Line
  | [] => [put p (blank p)]
  | t :: rest => if t.key = p.key then put p t :: rest else t :: enter p rest

/-- `adapters.consumptionTotals`, with the vehicles in one list. -/
def lines (pieces : List Piece) : List Line := pieces.foldl (fun l p => enter p l) []

theorem lines_append (pieces : List Piece) (p : Piece) : lines (pieces ++ [p]) = enter p (lines pieces) := by
  simp [lines]

theorem put_key (p : Piece) (t : Line) : (put p t).key = t.key := by
  unfold put; split <;> rfl

theorem enter_keys (p : Piece) (l : List Line) :
    (enter p l).map (·.key) = if p.key ∈ l.map (·.key) then l.map (·.key) else l.map (·.key) ++ [p.key] := by
  induction l with
  | nil =>
    have key : (put p (blank p)).key = p.key := put_key p (blank p)
    simp [enter, key]
  | cons t rest ih =>
    by_cases same : t.key = p.key
    · simp [enter, same, put_key]
    · have other : ¬p.key = t.key := fun h => same h.symm
      simp only [enter, same, ite_false, List.map_cons, ih, List.mem_cons, other, false_or]
      split <;> simp

/-- With one line for each key, a line afterwards is an old one of another key, or the one that took the interval. -/
theorem enter_lines (p : Piece) (l : List Line) (once : (l.map (·.key)).Nodup) (t : Line) (h : t ∈ enter p l) :
    (t ∈ l ∧ t.key ≠ p.key) ∨ (∃ old ∈ l, old.key = p.key ∧ t = put p old)
      ∨ (p.key ∉ l.map (·.key) ∧ t = put p (blank p)) := by
  induction l with
  | nil => simp only [enter, List.mem_singleton] at h; exact .inr (.inr ⟨by simp, h⟩)
  | cons first rest ih =>
    simp only [List.map_cons, List.nodup_cons] at once
    by_cases same : first.key = p.key
    · simp only [enter, same, ite_true, List.mem_cons] at h
      rcases h with h | h
      · exact .inr (.inl ⟨first, by simp, same, h⟩)
      · refine .inl ⟨by simp [h], fun mine => once.1 ?_⟩
        rw [same, ← mine]
        exact List.mem_map.mpr ⟨t, h, rfl⟩
    · simp only [enter, same, ite_false, List.mem_cons] at h
      rcases h with h | h
      · subst h; exact .inl ⟨by simp, same⟩
      · rcases ih once.2 h with ⟨there, no⟩ | ⟨old, there, mine, eq⟩ | ⟨no, eq⟩
        · exact .inl ⟨by simp [there], no⟩
        · exact .inr (.inl ⟨old, by simp [there], mine, eq⟩)
        · refine .inr (.inr ⟨?_, eq⟩)
          simp only [List.map_cons, List.mem_cons, not_or]
          exact ⟨fun h => same h.symm, no⟩

/-- The measured intervals of one line, and the ones without a figure. -/
def measured (k : Key) (pieces : List Piece) : List Piece :=
  pieces.filter fun p => decide (p.key = k) && decide (p.reason = none)
def missing (k : Key) (pieces : List Piece) : List Piece :=
  pieces.filter fun p => decide (p.key = k) && decide (p.reason ≠ none)

def total (f : Piece → Int) (pieces : List Piece) : Int := (pieces.map f).sum

theorem total_append (f : Piece → Int) (a b : List Piece) : total f (a ++ b) = total f a + total f b := by simp [total]

theorem part_of_the_total (f : Piece → Int) (keep : Piece → Bool) (pieces : List Piece) (sign : ∀ p ∈ pieces, 0 ≤ f p) :
    total f (pieces.filter keep) ≤ total f pieces := by
  induction pieces with
  | nil => simp [total]
  | cons p rest ih =>
    have more := ih fun x hx => sign x (by simp [hx])
    have here := sign p (by simp)
    simp only [total] at more
    by_cases k : keep p = true <;> simp [total, k] <;> omega

/-- The values of the intervals are not negative and their sums fit 64 bits. -/
def Fits (pieces : List Piece) : Prop :=
  (∀ p ∈ pieces, 0 ≤ p.usage ∧ 0 ≤ p.quantity ∧ 0 ≤ p.cents) ∧ total (·.usage) pieces ≤ maxInt64
    ∧ total (·.quantity) pieces ≤ maxInt64 ∧ total (·.cents) pieces ≤ maxInt64

/-- A line is exactly the sums of its own measured intervals and the count of the ones without a figure. -/
def Exact (pieces : List Piece) (t : Line) : Prop :=
  t.usage = total (·.usage) (measured t.key pieces) ∧ t.quantity = total (·.quantity) (measured t.key pieces)
    ∧ t.cents = total (·.cents) (measured t.key pieces) ∧ t.spans = (measured t.key pieces).length
    ∧ t.insufficient = (missing t.key pieces).length

theorem put_is_exact (pieces : List Piece) (p : Piece) (t : Line) (fits : Fits (pieces ++ [p])) (mine : t.key = p.key)
    (old : Exact pieces t) : Exact (pieces ++ [p]) (put p t) := by
  obtain ⟨usage, quantity, cents, spans, count⟩ := old
  obtain ⟨sign, u, q, c⟩ := fits
  by_cases known : p.reason = none
  · have grown : measured t.key (pieces ++ [p]) = measured t.key pieces ++ [p] := by simp [measured, mine, known]
    have same : missing t.key (pieces ++ [p]) = missing t.key pieces := by simp [missing, known]
    have bound (f : Piece → Int) (s : ∀ x ∈ pieces ++ [p], 0 ≤ f x) :
        total f (measured t.key pieces) + f p ≤ total f (pieces ++ [p]) := by
      have le := part_of_the_total f (fun x => decide (x.key = t.key) && decide (x.reason = none)) (pieces ++ [p]) s
      have eq : total f (measured t.key (pieces ++ [p])) = total f (measured t.key pieces) + f p := by
        rw [grown, total_append]; simp [total]
      simp only [measured] at eq le ⊢
      omega
    have bu := bound (·.usage) fun x hx => (sign x hx).1
    have bq := bound (·.quantity) fun x hx => (sign x hx).2.1
    have bc := bound (·.cents) fun x hx => (sign x hx).2.2
    have room : ¬(p.reason ≠ none ∨ maxInt64 - p.usage < t.usage ∨ maxInt64 - p.quantity < t.quantity
        ∨ maxInt64 - p.cents < t.cents) := by
      simp only [known, ne_eq, not_true_eq_false, false_or, not_or, Int.not_lt]
      omega
    have more (f : Piece → Int) :
        total f (measured t.key (pieces ++ [p])) = total f (measured t.key pieces) + f p := by
      rw [grown, total_append]; simp [total]
    have done_ : put p t = { t with usage := t.usage + p.usage, quantity := t.quantity + p.quantity,
                                    cents := t.cents + p.cents, spans := t.spans + 1 } := by
      simp only [put, room, ite_false]
    unfold Exact
    rw [put_key, more, more, more, same, grown, done_]
    exact ⟨by simp [usage], by simp [quantity], by simp [cents], by simp [spans], count⟩
  · have same : measured t.key (pieces ++ [p]) = measured t.key pieces := by simp [measured, known]
    have grown : missing t.key (pieces ++ [p]) = missing t.key pieces ++ [p] := by simp [missing, mine, known]
    have key := put_key p t
    refine ⟨?_, ?_, ?_, ?_, ?_⟩ <;> rw [key] <;> simp [put, known, same, grown, usage, quantity, cents, spans, count]

/-- The lines of every history: one for each key, each exact, and every interval in one of them. -/
theorem lines_are_exact (pieces : List Piece) (fits : Fits pieces) :
    ((lines pieces).map (·.key)).Nodup ∧ (∀ t ∈ lines pieces, Exact pieces t)
      ∧ ∀ p ∈ pieces, p.key ∈ (lines pieces).map (·.key) := by
  induction pieces using from_the_end with
  | nil => simp [lines]
  | append_singleton before p ih =>
    obtain ⟨sign, u, q, c⟩ := fits
    have last := sign p (by simp)
    simp only [total_append] at u q c
    have one (f : Piece → Int) : total f [p] = f p := by simp [total]
    obtain ⟨once, exact_, all_⟩ := ih ⟨fun x hx => sign x (by simp [hx]), by have := one (·.usage); omega,
      by have := one (·.quantity); omega, by have := one (·.cents); omega⟩
    have fits' : Fits (before ++ [p]) := ⟨sign, by simpa only [total_append] using u,
      by simpa only [total_append] using q, by simpa only [total_append] using c⟩
    rw [lines_append]
    refine ⟨?_, fun t ht => ?_, fun x hx => ?_⟩
    · rw [enter_keys]
      split
      · exact once
      · rename_i no
        exact List.nodup_append.mpr ⟨once, by simp, fun a ha b hb => by
          simp only [List.mem_singleton] at hb; subst hb; exact fun h => no (h ▸ ha)⟩
    · rcases enter_lines p _ once t ht with ⟨there, no⟩ | ⟨old, there, mine, eq⟩ | ⟨no, eq⟩
      · have other : ¬p.key = t.key := fun h => no h.symm
        have m : measured t.key (before ++ [p]) = measured t.key before := by simp [measured, other]
        have n : missing t.key (before ++ [p]) = missing t.key before := by simp [missing, other]
        unfold Exact; rw [m, n]
        exact exact_ t there
      · subst eq; exact put_is_exact before p old fits' mine (exact_ old there)
      · subst eq
        refine put_is_exact before p (blank p) fits' rfl ?_
        have none_ (keep : Piece → Bool) (k : ∀ x, keep x = true → x.key = p.key) : before.filter keep = [] :=
          List.filter_eq_nil_iff.mpr fun x hx yes => no (k x yes ▸ all_ x hx)
        have key : (blank p).key = p.key := rfl
        have m : measured (blank p).key before = [] := none_ _ fun x hx => by
          simp only [Bool.and_eq_true, decide_eq_true_eq] at hx; exact hx.1.trans key
        have n : missing (blank p).key before = [] := none_ _ fun x hx => by
          simp only [Bool.and_eq_true, decide_eq_true_eq] at hx; exact hx.1.trans key
        unfold Exact; rw [m, n]
        simp [blank, total]
    · rw [enter_keys]
      rcases List.mem_append.mp hx with hx | hx
      · split
        · exact all_ x hx
        · exact List.mem_append_left _ (all_ x hx)
      · simp only [List.mem_singleton] at hx
        subst hx
        split
        · assumption
        · simp

/-- Each fuel of a vehicle has its own line. The line sums every measured interval of that fuel and of that meter, and
nothing else, so what the panel divides are sums. Records and imported history never share a line (B-BR-EMP-839). -/
@[rule "B-BR-EMP-741"]
theorem each_fuel_has_its_own_line_with_the_sums_of_its_intervals (pieces : List Piece) (fits : Fits pieces) :
    (∀ p ∈ pieces, ∃ t ∈ lines pieces, t.key = p.key) ∧ ((lines pieces).map (·.key)).Nodup
      ∧ ∀ t ∈ lines pieces, t.usage = total (·.usage) (measured t.key pieces)
        ∧ t.quantity = total (·.quantity) (measured t.key pieces)
        ∧ t.cents = total (·.cents) (measured t.key pieces) ∧ t.spans = (measured t.key pieces).length := by
  obtain ⟨once, exact_, all_⟩ := lines_are_exact pieces fits
  exact ⟨fun p hp => List.mem_map.mp (all_ p hp), once,
    fun t ht => ⟨(exact_ t ht).1, (exact_ t ht).2.1, (exact_ t ht).2.2.1, (exact_ t ht).2.2.2.1⟩⟩

theorem per_unit_is_the_nearest (cents scale usage : Int) (h : 0 < usage) :
    2 * (perUnit cents scale usage * usage) ≤ 2 * (cents * scale) + usage ∧
      2 * (cents * scale) - usage ≤ 2 * (perUnit cents scale usage * usage) := by
  have low := Int.ediv_mul_le (cents * scale + usage / 2) (b := usage) (by omega)
  have high := Int.lt_ediv_add_one_mul_self (cents * scale + usage / 2) (b := usage) h
  rw [Int.add_mul, Int.one_mul] at high
  simp only [perUnit]
  omega

/-- A line divides the sums of its intervals, never an average of ratios: the consumption is the nearest hundredth and
the cost the nearest cent of the kilometre or the hour. The cases of `figure` are replayed against the panel. -/
@[rule "B-BR-EMP-741"]
theorem a_line_divides_the_sums (hours : Bool) (l : List Interval) (f : Figure) (h : figure hours l = .ok f) :
    (f.usage = usages (l.filter counted) ∧ f.quantity = quantities (l.filter counted)
      ∧ f.cents = costs (l.filter counted) ∧ 0 < f.usage ∧ 0 < f.quantity)
      ∧ f.shown = (if hours then rounded (f.quantity * 360) f.usage else rounded (f.usage * 100) f.quantity)
      ∧ 2 * (f.rate * f.usage) ≤ 2 * (f.cents * if hours then 3600 else 1000) + f.usage
      ∧ 2 * (f.cents * if hours then 3600 else 1000) - f.usage ≤ 2 * (f.rate * f.usage) := by
  simp only [figure] at h
  repeat' split at h
  all_goals first | cases h | skip
  all_goals
    have near := per_unit_is_the_nearest (costs (l.filter counted)) (if hours then 3600 else 1000)
      (usages (l.filter counted)) (by omega)
    refine ⟨⟨rfl, rfl, rfl, by simp only; omega, by simp only; omega⟩, by simp_all, ?_, ?_⟩
    · simpa [*] using near.1
    · simpa [*] using near.2

/-- The count of the intervals without a figure stands in the line of their fuel. -/
@[rule "B-BR-EMP-742"]
theorem the_count_of_what_is_missing_stands_beside_the_figure (pieces : List Piece) (fits : Fits pieces) :
    ∀ t ∈ lines pieces, t.insufficient = (missing t.key pieces).length :=
  fun t ht => ((lines_are_exact pieces fits).2.1 t ht).2.2.2.2

/-- An interval that cannot be measured has no number, and one of the period is in the count beside the figure. -/
@[rule "B-BR-EMP-742"]
theorem an_interval_without_a_figure_has_a_reason_and_no_number (hours : Bool) (events : List Fuel) (s : Span)
    (h : s ∈ (run hours events).spans) (lost : s.reason ≠ none) :
    s.usage = 0 ∧ s.quantity = 0 ∧ s.cents = 0 ∧ s ∉ (closedIn (run hours events).spans).1
      ∧ (s.inPeriod = true → 0 < (closedIn (run hours events).spans).2) := by
  obtain ⟨_, _, _, _, _, _, _, _, _, _, _, _, _, _, none_⟩ := every_span_is_proven_from_full_to_full hours events s h
  obtain ⟨usage, quantity, cents⟩ := none_ lost
  refine ⟨usage, quantity, cents, fun mem => ?_, fun period => ?_⟩
  · have := (List.mem_filter.mp mem).2
    simp only [decide_eq_true_eq] at this
    exact lost this
  · exact List.length_pos_of_mem (List.mem_filter.mpr ⟨List.mem_filter.mpr ⟨h, period⟩, by simp [lost]⟩)

/-- What entered after the last full tank waits: it is counted, under the full tank that opened the interval. -/
@[rule "B-BR-EMP-742"]
theorem what_came_after_the_last_full_tank_waits (hours : Bool) (events later : List Fuel) (last : Fuel)
    (full : anchor hours last = true) (same : ∀ m ∈ later, m.asset = last.asset ∧ anchor hours m = false) :
    ∃ t, (run hours (events ++ last :: later)).tails last.asset = some t ∧ t.openedBy = some last.id
      ∧ t.fuelings = later.length := by
  have both : (∃ t, (run hours (events ++ last :: later)).tails last.asset = some t ∧ t.openedBy = some last.id
      ∧ t.fuelings = later.length)
      ∧ ∃ o, (run hours (events ++ last :: later)).waiting = some o ∧ o.opening.asset = last.asset := by
    induction later using from_the_end with
    | nil =>
      rw [run_append]
      exact ⟨⟨{ openedBy := some last.id }, by simp [step, tailAfter, full], rfl, rfl⟩,
        ⟨start last, by simp [step, full], rfl⟩⟩
    | append_singleton before m ih =>
      obtain ⟨⟨t, tail, by_, count⟩, ⟨o, waits, asset⟩⟩ := ih fun x hx => same x (by simp [hx])
      obtain ⟨mine, plain⟩ := same m (by simp)
      have split_ : events ++ last :: (before ++ [m]) = (events ++ last :: before) ++ [m] := by simp
      rw [split_, run_append]
      have now : current (run hours (events ++ last :: before)) m = some o := by simp [current, waits, asset, mine]
      refine ⟨⟨{ t with fuelings := t.fuelings + 1, reason := why hours o m }, ?_, by_, by simp [count]⟩,
        ⟨add hours o m, ?_, asset⟩⟩
      · simp [step, mine, tailAfter, plain, now, tail]
      · simp [step, plain, now]
  exact both.1

/-- A vehicle that was never filled completely has no interval and says exactly that. -/
@[rule "B-BR-EMP-742"]
theorem a_vehicle_that_was_never_filled_says_so (hours : Bool) (events : List Fuel) (some_ : events ≠ [])
    (asset : String) (same : ∀ m ∈ events, m.asset = asset ∧ m.full = false) :
    (run hours events).spans = [] ∧ (run hours events).tails asset = some
      { openedBy := none, reason := some .noFullTank, fuelings := events.length } := by
  have all_ : (run hours events).waiting = none ∧ (run hours events).spans = [] ∧ (events = [] ∧
      (run hours events).tails asset = none ∨ (run hours events).tails asset = some
        { openedBy := none, reason := some .noFullTank, fuelings := events.length }) := by
    induction events using from_the_end with
    | nil => simp [run]
    | append_singleton before m ih =>
      obtain ⟨mine, plain⟩ := same m (by simp)
      have no : anchor hours m = false := by simp [anchor, plain]
      have before_ : (run hours before).waiting = none ∧ (run hours before).spans = [] ∧ (before = [] ∧
          (run hours before).tails asset = none ∨ (run hours before).tails asset = some
            { openedBy := none, reason := some .noFullTank, fuelings := before.length }) := by
        by_cases empty : before = []
        · subst empty; simp [run]
        · exact ih empty fun x hx => same x (by simp [hx])
      obtain ⟨waits, spans, tail⟩ := before_
      have now : current (run hours before) m = none := by simp [current, waits]
      rw [run_append]
      refine ⟨by simp [step, no, now], by simp [step, now, spans], .inr ?_⟩
      rcases tail with ⟨empty, tail⟩ | tail <;> simp [step, mine, tailAfter, no, now, plain, tail]
      simp [empty]
  rcases all_.2.2 with ⟨empty, _⟩ | tail
  · exact absurd empty some_
  · exact ⟨all_.2.1, tail⟩

/-! ### Cases -/

def lineJson (t : Line) : Json :=
  Json.mkObj [("product", t.product), ("hours", t.hours), ("imported", t.imported), ("usage", toJson t.usage),
    ("quantity", toJson t.quantity), ("cents", toJson t.cents), ("spans", t.spans), ("insufficient", t.insufficient)]

def pieceJson (p : Piece) : Json :=
  Json.mkObj [("asset", p.asset), ("product", p.product), ("hours", p.hours), ("imported", p.imported),
    ("reason", text p.reason), ("usage", toJson p.usage), ("quantity", toJson p.quantity), ("cents", toJson p.cents)]

/-- Intervals that differ in one thing each, some without a figure and some at the end of 64 bits. -/
def samples : List Piece :=
  let p : Piece := { usage := 600, quantity := 60, cents := 389 }
  [p, { p with usage := 100, quantity := 9, cents := 51 }, { p with product := "ETHANOL" }, { p with hours := true },
    { p with imported := true }, { p with asset := "B" }, { reason := some .pendingReview },
    { reason := some .mixedProducts, product := "ETHANOL" }, { reason := some .importedMix, imported := true },
    { p with usage := maxInt64 }, { p with quantity := maxInt64 }, { p with cents := maxInt64 }]

def lineCases : Array Json :=
  let lists := [] :: samples.map (fun x => [x]) ++ (samples.flatMap fun x => samples.map fun y => [x, y]) ++
    samples.map (fun x => samples.take 2 ++ x :: samples.take 1 ++ [x])
  (lists.map fun l => vector (Json.mkObj [("spans", Json.arr (l.map pieceJson).toArray)])
    (Json.mkObj ((l.map (·.asset)).eraseDups.map fun a =>
      (a, Json.arr (((lines l).filter fun t => t.asset == a).map lineJson).toArray)))).toArray

def vectors : List Vectors := [⟨"emp7/consumption-lines", ["B-BR-EMP-741", "B-BR-EMP-742"], lineCases⟩]

end Abastevo.Emp7Consumption

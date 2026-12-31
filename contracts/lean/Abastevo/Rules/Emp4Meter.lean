import Abastevo.Rules.MoneyMeterUse

/-! Usage over the segments of the meters of a vehicle, and the boundaries between them
(`docs/enterprise/contract.md`, B-BR-EMP-482 to 486 and 489). The models are those of `MoneyMeter` and `MoneyMeterUse`;
here is what these rules add. -/

namespace Abastevo.Emp4Meter

open Lean (Json toJson)
open MoneyMeter (State Flag Entry Kind Point Config Steady previousOf nextOf)
open MoneyMeterUse (Span Anchor Figure anchorAt closed cumulative between replace reset rollover lastBefore Boundary)

/-! ### The answer about a time (B-BR-EMP-482 and 489) -/

structure Answer where
  figure : Figure
  /-- The readings that were used; one that exists is named also when there is no figure. -/
  start : Option Nat
  finish : Option Nat
  deriving DecidableEq

/-- `Track.Between`: instants in the other order are refused. -/
def usage (spans : List Span) (anchors : List Anchor) (from_ to_ : Int) : Option Answer :=
  if to_ < from_ then none
  else some ⟨between spans anchors from_ to_, (anchorAt anchors from_).map (·.id), (anchorAt anchors to_).map (·.id)⟩

/-- `Figure.Equivalent`: what one display that never changed would show. -/
def equivalent (spans : List Span) (anchors : List Anchor) (at_ : Int) : Option Int :=
  match cumulative spans anchors at_ with
  | .usage u => some ((spans.getD 0 default).open_ + u)
  | _ => none

/-- Usage between two instants is the difference of the running totals, and also of the equivalent displays: a new
meter, a reset or a rollover on the way changes nothing in it. -/
@[rule "B-BR-EMP-482"]
theorem usage_is_the_difference_of_the_equivalent_displays (spans : List Span) (anchors : List Anchor)
    (sorted : anchors.Pairwise fun a b => a.span ≤ b.span) (known : ∀ a ∈ anchors, a.span < spans.length)
    (s t e f w : Int) (le : s ≤ t) (he : equivalent spans anchors s = some e) (hf : equivalent spans anchors t = some f)
    (hw : between spans anchors s t = .usage w) : w = f - e := by
  unfold equivalent at he hf
  split at he
  · rename_i u hu
    split at hf
    · rename_i v hv
      have := MoneyMeterUse.usage_is_the_difference_of_the_running_totals spans anchors sorted known s t u v w le hu hv
        hw
      simp only [Option.some.injEq] at he hf; omega
    · simp at hf
  · simp at he

/-- Inside one segment the total is what the segment showed since it opened, on top of the segments before it. -/
@[rule "B-BR-EMP-482"]
theorem the_total_adds_what_each_segment_counted (spans : List Span) (anchors : List Anchor) (at_ u : Int)
    (h : cumulative spans anchors at_ = .usage u) : ∃ a, anchorAt anchors at_ = some a ∧ a.occurred ≤ at_ ∧
      ∃ before, closed (spans.take a.span) = some before ∧
        u = before + (a.value - (spans.getD a.span default).open_) := by
  unfold cumulative at h
  split at h
  · simp at h
  · rename_i a is
    split at h
    · simp at h
    · rename_i n sum
      simp only [Figure.usage.injEq] at h
      have := (List.mem_filter.mp (List.mem_of_getLast? is)).2
      exact ⟨a, is, by simpa using this, n, sum, h.symm⟩

/-- A segment on the way that closed with a value that nobody read makes the figure unknown, and so does an instant
before every reading. The one reading that exists is still named. -/
@[rule "B-BR-EMP-482" "B-BR-EMP-489"]
theorem what_is_not_known_has_no_figure (spans : List Span) (anchors : List Anchor) (s t : Int) (le : s ≤ t) :
    ((∀ a ∈ anchors, s < a.occurred) → usage spans anchors s t =
      some ⟨.noReading, none, (anchorAt anchors t).map (·.id)⟩) ∧
    ∀ a b k, anchorAt anchors s = some a → anchorAt anchors t = some b → a.span ≤ k → k < b.span →
      b.span ≤ spans.length → (spans.getD k default).close = none →
      usage spans anchors s t = some ⟨.gap, some a.id, some b.id⟩ := by
  have order : ¬t < s := by omega
  refine ⟨fun h => ?_, fun a b k ha hb low high fits unread => ?_⟩
  · have none_ : anchorAt anchors s = none := by
      simp only [anchorAt, List.getLast?_eq_none_iff, List.filter_eq_nil_iff, decide_eq_true_eq]
      intro a m; have := h a m; omega
    rw [usage, ite_eq_right order, (MoneyMeterUse.without_a_reading_there_is_no_figure spans anchors s t h).1, none_]
    rfl
  · rw [usage, ite_eq_right order,
      MoneyMeterUse.usage_across_an_unread_display_is_unknown spans anchors s t a b k ha hb low high fits unread, ha,
      hb]
    rfl

/-- Nothing is interpolated: while no reading falls between two instants, the answer at both is the same. -/
@[rule "B-BR-EMP-482" "B-BR-EMP-489"]
theorem nothing_changes_without_a_reading (spans : List Span) (anchors : List Anchor) (s t later : Int) (first : s ≤ t)
    (second : t ≤ later) (quiet : ∀ a ∈ anchors, a.occurred ≤ t ∨ later < a.occurred) :
    usage spans anchors s later = usage spans anchors s t ∧
      cumulative spans anchors later = cumulative spans anchors t := by
  have same : anchorAt anchors later = anchorAt anchors t := by
    unfold anchorAt
    refine congrArg _ (List.filter_congr fun a m => ?_)
    have := quiet a m
    rw [decide_eq_decide]; omega
  constructor
  · rw [usage, usage, ite_eq_right (by omega), ite_eq_right (by omega), between, between, same]
  · rw [cumulative, cumulative, same]

/-- The answer is refused only for instants in the other order. -/
@[rule "B-BR-EMP-489"]
theorem only_a_time_that_runs_back_is_refused (spans : List Span) (anchors : List Anchor) (s t : Int) :
    usage spans anchors s t = none ↔ t < s := by
  unfold usage; split <;> simp_all

/-- Example C: a meter from 183 000 km to 184 532 km, read at 184 190 km, and then a new one from 0. -/
def exampleC : List Span × List Anchor :=
  ([⟨183000000, some 184532000⟩, ⟨0, none⟩],
    [⟨1, 0, 183000000, 0⟩, ⟨2, 0, 184190000, 30⟩, ⟨3, 0, 184532000, 40⟩, ⟨4, 1, 0, 40⟩, ⟨5, 1, 412000, 60⟩])

/-- Example D: a display with six digits, read at 999 950 km, that wrapped and shows 120 km. -/
def exampleD : List Span × List Anchor :=
  ([⟨999000000, some 1000000000⟩, ⟨0, none⟩], [⟨1, 0, 999000000, 0⟩, ⟨2, 0, 999950000, 30⟩, ⟨3, 1, 120000, 40⟩])

/-- The two examples of the contract give its numbers. -/
@[rule "B-BR-EMP-482"]
theorem the_examples_of_the_contract_hold :
    cumulative exampleC.1 exampleC.2 60 = .usage 1944000 ∧ equivalent exampleC.1 exampleC.2 60 = some 184944000 ∧
      between exampleC.1 exampleC.2 30 60 = .usage 754000 ∧ between exampleD.1 exampleD.2 30 40 = .usage 170000 ∧
      equivalent exampleD.1 exampleD.2 40 = some 1000120000 := by decide

/-! ### A display that may have wrapped (B-BR-EMP-483) -/

theorem candidate_iff (c : Config) (series : List Entry) (p : Point) (kept : Option Bool) :
    (Flag.possibleRollover ∈ (c.verdict series p kept).flags ↔ c.wraps series p = true) ∧
      (Flag.belowPrevious ∈ (c.verdict series p kept).flags ↔
        MoneyMeter.below series p = true ∧ c.wraps series p = false) := by
  simp only [Config.verdict, List.mem_append]
  cases MoneyMeter.below series p <;> cases c.wraps series p <;> cases MoneyMeter.above series p <;>
    cases c.tooFast series p <;> cases kept.getD (c.future p) <;> simp

/-- A lower reading is a possible rollover only on a meter with a modulus, with nothing that counts after it, and when
the way over the end of the display passes the limit of speed. Then it says so instead of being below the one before;
any other lower reading is below the one before. In both cases it waits for a person. -/
@[rule "B-BR-EMP-483"]
theorem a_rollover_is_only_a_candidate (c : Config) (series : List Entry) (p : Point) (kept : Option Bool) :
    (Flag.possibleRollover ∈ (c.verdict series p kept).flags ↔
      ∃ m v, c.modulus = some m ∧ previousOf series p = some v ∧ p.value < v.value ∧ nextOf series p = none ∧
        c.plausible (m - v.value + p.value) (p.occurred - v.occurred) = true) ∧
    (Flag.possibleRollover ∈ (c.verdict series p kept).flags →
      (c.verdict series p kept).state = .suspect ∧ Flag.belowPrevious ∉ (c.verdict series p kept).flags) ∧
    (∀ v, previousOf series p = some v → p.value < v.value → (c.verdict series p kept).state = .suspect ∧
      (Flag.possibleRollover ∈ (c.verdict series p kept).flags ∨
        Flag.belowPrevious ∈ (c.verdict series p kept).flags)) := by
  have flags := candidate_iff c series p kept
  have waits (f : Flag) (h : f ∈ (c.verdict series p kept).flags) : (c.verdict series p kept).state = .suspect := by
    unfold MoneyMeter.Verdict.state; split
    · rename_i e; rw [e] at h; simp at h
    · rfl
  refine ⟨?_, fun h => ⟨waits _ h, ?_⟩, fun v is lower => ?_⟩
  · rw [flags.1]
    unfold Config.wraps
    constructor
    · intro h
      split at h
      · rename_i m v hm hn hp
        simp only [Bool.and_eq_true, decide_eq_true_eq] at h
        exact ⟨m, v, hm, hp, h.1, hn, h.2⟩
      · simp at h
    · rintro ⟨m, v, hm, hp, low, hn, fast⟩
      rw [hm, hn, hp]; simp [low, fast]
  · rw [flags.2]; rw [flags.1] at h; simp [h]
  · have low : MoneyMeter.below series p = true := by simp [MoneyMeter.below, is, lower]
    have either : Flag.possibleRollover ∈ (c.verdict series p kept).flags ∨
        Flag.belowPrevious ∈ (c.verdict series p kept).flags := by
      rw [flags.1, flags.2]; cases c.wraps series p <;> simp [low]
    exact ⟨either.elim (waits _) (waits _), either⟩

/-! ### The boundaries that a person records (B-BR-EMP-484 to 486) -/

/-- The last reading that counts before an instant is as high as any other before it. -/
theorem last_is_highest (series : List Entry) (steady : Steady series) (at_ : Int) (p : Entry)
    (h : lastBefore series at_ = some p) (e : Entry) (m : e ∈ series) (v : e.state = .valid)
    (early : e.occurred < at_) : e.value ≤ p.value := by
  obtain ⟨front, whole⟩ := List.getLast?_eq_some_iff.mp h
  have order := steady.sublist (List.filter_sublist (p := fun e : Entry =>
    decide (e.state = .valid) && decide (e.occurred < at_)))
  have inside : e ∈ series.filter fun e => decide (e.state = .valid) && decide (e.occurred < at_) :=
    List.mem_filter.mpr ⟨m, by simp [v, early]⟩
  have counts : p.state = .valid := by
    have := (List.mem_filter.mp (List.mem_of_getLast? h)).2; simp only [Bool.and_eq_true, decide_eq_true_eq] at this
    exact this.1
  rw [whole] at order inside
  cases List.mem_append.mp inside with
  | inl f => exact (List.pairwise_append.mp order).2.2 e f p (by simp) v counts
  | inr f => simp only [List.mem_singleton] at f; rw [f]; exact Int.le_refl _

/-- A replacement comes after the opening and after every reading of the old meter that is not void. The final value is
not below any reading that counts and is under the old modulus; the new meter opens under its own modulus. The usage is
what the old meter counted since its last reading, or unknown when nobody read the final value. -/
@[rule "B-BR-EMP-484"]
theorem a_replacement_takes_nothing_back (kind : Kind) (modulus new : Option Int) (series : List Entry)
    (steady : Steady series) (at_ opening : Int) (final : Option Int) (b : Boundary)
    (h : replace kind modulus series at_ final new opening = some b) :
    (∃ first, series.head? = some first ∧ first.occurred < at_) ∧
      (∀ e ∈ series, e.state ≠ .voided → e.occurred < at_) ∧ b.close = final ∧ b.open_ = opening ∧ 0 ≤ opening ∧
      (∀ m, new = some m → 0 < m ∧ opening < m) ∧ (final = none → b.implied = none) ∧
      ∀ v, final = some v → (∀ m, modulus = some m → v < m) ∧ (∀ e ∈ series, e.state = .valid → e.value ≤ v) ∧
        ∃ p ∈ series, p.state = .valid ∧ p.id = b.previous ∧ b.implied = some (v - p.value) := by
  obtain ⟨p, is, name, open_, close, none_, some_⟩ :=
    MoneyMeterUse.a_replacement_closes_at_or_after_the_last_reading kind modulus new series at_ opening final b h
  have counts := List.mem_filter.mp (List.mem_of_getLast? is)
  simp only [Bool.and_eq_true, decide_eq_true_eq] at counts
  unfold replace at h
  split at h
  case isFalse => simp at h
  rename_i ok
  simp only [Bool.and_eq_true, MoneyMeterUse.afterFirst, MoneyMeterUse.fits, List.all_eq_true, Bool.or_eq_true,
    decide_eq_true_eq] at ok
  obtain ⟨⟨⟨start, positive⟩, ⟨low, _⟩, under⟩, late⟩ := ok
  have before (e : Entry) (m : e ∈ series) (n : e.state ≠ .voided) : e.occurred < at_ := (late e m).resolve_left n
  refine ⟨?_, before, close, open_, low, fun m is => ?_, none_, fun v is_ => ⟨fun m limit => ?_, fun e m c => ?_, ?_⟩⟩
  · cases first : series.head? with
    | none => simp [first] at start
    | some f => exact ⟨f, rfl, by simpa [first] using start⟩
  · exact ⟨by simpa [is] using positive, by simpa [is] using under⟩
  · rw [is_, is] at h; dsimp only at h
    split at h
    · rename_i fine
      simp only [MoneyMeterUse.fits, Bool.and_eq_true, limit, Option.all_some, decide_eq_true_eq] at fine
      exact fine.1.2
    · simp at h
  · have := last_is_highest series steady at_ p is e m c (before e m (by rw [c]; decide))
    have := (some_ v is_).1; omega
  · exact ⟨p, counts.1, counts.2.1, name.symm, (some_ v is_).2⟩

/-- A reset comes after every reading that counts, and not at the instant of another one. The value before it is not
below any reading that counts, and both values are under the modulus. The usage is what the meter counted since its last
reading; the count goes on from the value after it. -/
@[rule "B-BR-EMP-485"]
theorem a_reset_takes_nothing_back (kind : Kind) (modulus : Option Int) (series : List Entry) (steady : Steady series)
    (at_ old new : Int) (b : Boundary) (h : reset kind modulus series at_ old new = some b) :
    (∃ first, series.head? = some first ∧ first.occurred < at_) ∧
      (∀ e ∈ series, (e.state = .valid → e.occurred < at_ ∧ e.value ≤ old) ∧ (e.state ≠ .voided → e.occurred ≠ at_)) ∧
      (∀ m, modulus = some m → old < m ∧ new < m) ∧ b.close = some old ∧ b.open_ = new ∧
      ∃ p ∈ series, p.state = .valid ∧ b.implied = some (old - p.value) := by
  obtain ⟨close, open_, early, p, is, least, implied⟩ :=
    MoneyMeterUse.a_reset_keeps_the_count_before_it kind modulus series at_ old new b h
  have counts := List.mem_filter.mp (List.mem_of_getLast? is)
  simp only [Bool.and_eq_true, decide_eq_true_eq] at counts
  unfold reset at h
  split at h
  case isFalse => simp at h
  rename_i ok
  simp only [Bool.and_eq_true, MoneyMeterUse.afterFirst, MoneyMeterUse.fits, List.all_eq_true, Bool.not_eq_true',
    Bool.and_eq_false_iff, decide_eq_false_iff_not, decide_eq_true_eq] at ok
  obtain ⟨⟨⟨start, ⟨_, _⟩, underOld⟩, ⟨_, _⟩, underNew⟩, apart⟩ := ok
  refine ⟨?_, fun e m => ⟨fun c => ⟨early e m c, ?_⟩, fun n => ?_⟩, fun m limit => ?_, close, open_, p, counts.1,
    counts.2.1, implied⟩
  · cases first : series.head? with
    | none => simp [first] at start
    | some f => exact ⟨f, rfl, by simpa [first] using start⟩
  · have := last_is_highest series steady at_ p is e m c (early e m c); omega
  · exact (apart e m).2.resolve_left fun x => x n
  · exact ⟨by simpa [limit] using underOld, by simpa [limit] using underNew⟩

/-- A person confirms a rollover only of a waiting reading that was marked as one, on a meter with a modulus, with
nothing that counts after it and no other reading at its instant. The old count goes to the modulus and the new one
starts at zero, so the usage is the way to the end of the display and the way after it, which is more than nothing. -/
@[rule "B-BR-EMP-486"]
theorem a_confirmed_rollover_counts_both_ways (modulus : Option Int) (front back : List Entry) (t : Entry)
    (b : Boundary) (h : rollover modulus front t back = some b) :
    t.state = .suspect ∧ Flag.possibleRollover ∈ t.flags ∧ (∀ e ∈ back, e.state ≠ .valid) ∧
      (∀ e ∈ front ++ back, e.state ≠ .voided → e.occurred ≠ t.occurred) ∧
      ∃ m, modulus = some m ∧ b.close = some m ∧ b.open_ = 0 ∧
        ∃ p ∈ front, p.state = .valid ∧ p.occurred < t.occurred ∧ t.value < p.value ∧
          b.implied = some ((m - p.value) + t.value) := by
  unfold rollover at h
  split at h
  case h_2 => simp at h
  rename_i m p hp
  split at h
  case isFalse => simp at h
  rename_i ok
  obtain ⟨waits, flagged, early, low, after, apart⟩ := ok
  simp only [Option.some.injEq] at h; subst h
  have counts := List.mem_filter.mp (List.mem_of_getLast? hp)
  simp only [List.all_eq_true, decide_eq_true_eq, Bool.or_eq_true] at after apart counts
  exact ⟨waits, flagged, after, fun e i n => (apart e i).resolve_left n, m, rfl, rfl, rfl, p, counts.1, counts.2, early,
    low, rfl⟩

/-- A reading that counts already, or that was not marked, is never a rollover; and without a modulus there is none. -/
@[rule "B-BR-EMP-486"]
theorem nothing_else_is_confirmed_as_a_rollover (modulus : Option Int) (front back : List Entry) (t : Entry)
    (h : modulus = none ∨ t.state ≠ .suspect ∨ Flag.possibleRollover ∉ t.flags) :
    rollover modulus front t back = none := by
  cases r : rollover modulus front t back with
  | none => rfl
  | some b =>
    obtain ⟨waits, flagged, _, _, m, is, _⟩ := a_confirmed_rollover_counts_both_ways modulus front back t b r
    rcases h with n | n | n
    · rw [n] at is; simp at is
    · exact absurd waits n
    · exact absurd flagged n

/-! ### Cases for the code -/

def reasonOf : Figure → String | .noReading => "NO_READING_BEFORE" | .gap => "METER_GAP" | .usage _ => ""
def valueOf : Figure → Int | .usage v => v | _ => 0

/-- A segment with its meter and its times, as the code needs them to accept the chain. -/
structure Part where
  meter : String
  reason : String
  opened : Int
  closed : Option Int
  span : Span

def usageCase (parts : List Part) (anchors : List Anchor) (from_ to_ : Int) : Json :=
  let spans := parts.map (·.span)
  vector (Json.mkObj [("from", toJson from_), ("to", toJson to_),
      ("spans", Json.arr (parts.map fun p => Json.mkObj [("meter", p.meter), ("reason", p.reason),
        ("opened", toJson p.opened), ("closed", toJson p.closed), ("open", toJson p.span.open_),
        ("close", toJson p.span.close)]).toArray),
      ("anchors", Json.arr (anchors.map fun a => Json.mkObj [("id", a.id), ("span", a.span), ("value", toJson a.value),
        ("occurred", toJson a.occurred)]).toArray)])
    (Json.mkObj [("between", match usage spans anchors from_ to_ with
        | none => Json.null
        | some a => Json.mkObj [("reason", reasonOf a.figure), ("value", toJson (valueOf a.figure)),
            ("from", toJson (a.start.getD 0)), ("to", toJson (a.finish.getD 0))]),
      ("total", Json.mkObj [("reason", reasonOf (cumulative spans anchors to_)),
        ("value", toJson (valueOf (cumulative spans anchors to_))),
        ("equivalent", toJson ((equivalent spans anchors to_).getD 0)),
        ("to", toJson (((anchorAt anchors to_).map (·.id)).getD 0))])])

def usageCases : Array Json := Id.run do
  let replaced (span : Nat → Span) : List Part :=
    [⟨"a", "INSTALLATION", 0, some 40, span 0⟩, ⟨"b", "INSTALLATION", 40, none, span 1⟩]
  let part (list : List Span) (n : Nat) : Span := list.getD n default
  let unread : List Span := [⟨183000000, none⟩, ⟨0, none⟩]
  let wrapped : List Part :=
    [⟨"a", "INSTALLATION", 0, some 40, part exampleD.1 0⟩, ⟨"a", "ROLLOVER", 40, none, part exampleD.1 1⟩]
  let mut all : Array Json := #[]
  let times : List (Int × Int) := [(-1, -1), (-1, 0), (0, 0), (0, 29), (0, 30), (29, 30), (30, 39), (30, 40), (30, 60),
    (39, 60), (40, 59), (40, 60), (0, 60), (-1, 60), (60, 90), (1, 0), (60, 30), (31, 30)]
  for (from_, to_) in times do
    all := all.push (usageCase (replaced (part exampleC.1)) exampleC.2 from_ to_)
    all := all.push (usageCase (replaced (part unread)) (exampleC.2.filter (·.id ≠ 3)) from_ to_)
    all := all.push (usageCase wrapped exampleD.2 from_ to_)
    -- The second meter was installed with a display that already showed something.
    all := all.push (usageCase (replaced (part [⟨100, some 180⟩, ⟨1000, none⟩]))
      [⟨1, 0, 100, 0⟩, ⟨2, 0, 150, 30⟩, ⟨3, 1, 1000, 40⟩, ⟨4, 1, 1025, 60⟩] from_ to_)
  return all

def vectors : List Vectors := [⟨"emp4/meter-usage", ["B-BR-EMP-482", "B-BR-EMP-489"], usageCases⟩]

end Abastevo.Emp4Meter

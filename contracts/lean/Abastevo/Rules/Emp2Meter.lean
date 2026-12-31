import Abastevo.Rules.MoneyMeter

/-! EMP-METER-003: a new reading against the readings that count (`docs/enterprise/contract.md`,
`internal/modules/fleet/domain/meter/validation.go`). The order, the verdict and the re-evaluation are the models of
BR-METER-008 to BR-METER-012; here are what these rules add and the calls that are refused. -/

namespace Abastevo.Emp2Meter

open Lean MoneyMeter

/-! ### Neighbours (B-BR-EMP-280) -/

def counts (e : Entry) : Bool := decide (e.state = .valid)

theorem previous_counts (series : List Entry) (p : Point) :
    previousOf (series.filter counts) p = previousOf series p := by
  simp only [previousOf, List.filter_filter]
  congr 2
  funext e
  cases h : decide (e.state = .valid) <;> simp [counts, h]

theorem next_counts (series : List Entry) (p : Point) : nextOf (series.filter counts) p = nextOf series p := by
  simp only [nextOf, List.filter_filter]
  congr 2
  funext e
  cases h : decide (e.state = .valid) <;> simp [counts, h]

theorem verdict_of_neighbours (c : Config) (first second : List Entry) (p : Point) (kept : Option Bool)
    (same : first.filter counts = second.filter counts) : c.verdict first p kept = c.verdict second p kept := by
  have a : previousOf first p = previousOf second p := by rw [← previous_counts, same, previous_counts]
  have b : nextOf first p = nextOf second p := by rw [← next_counts, same, next_counts]
  have w : c.wraps first p = c.wraps second p := by unfold Config.wraps; rw [a, b]
  have x : below first p = below second p := by unfold below; rw [a]
  have y : above first p = above second p := by unfold above; rw [b]
  have z : c.tooFast first p = c.tooFast second p := by unfold Config.tooFast; rw [a, b]
  unfold Config.verdict
  rw [a, b, w, x, y, z]

/-- A suspect or voided reading changes no answer about another one: it is neither compared nor in the way. -/
@[rule "B-BR-EMP-280" "B-BR-EMP-284"]
theorem a_reading_that_does_not_count_changes_no_answer (c : Config) (first second : List Entry) (e : Entry) (p : Point)
    (kept : Option Bool) (out : e.state ≠ .valid) :
    c.verdict (first ++ e :: second) p kept = c.verdict (first ++ second) p kept ∧
      previousOf (first ++ e :: second) p = previousOf (first ++ second) p := by
  have same : (first ++ e :: second).filter counts = (first ++ second).filter counts := by
    simp [counts, out]
  exact ⟨verdict_of_neighbours c _ _ p kept same, by rw [← previous_counts, same, previous_counts]⟩

/-- The predecessor counts, comes before the reading, and no other reading that counts is between the two. -/
@[rule "B-BR-EMP-280"]
theorem the_predecessor_is_the_last_that_counts (series : List Entry) (p : Point) (e : Entry) (ordered : Ordered series)
    (h : previousOf series p = some e) :
    e ∈ series ∧ e.state = .valid ∧ before e.toPoint p = true ∧
      ∀ x ∈ series, x.state = .valid → before x.toPoint p = true → x = e ∨ before x.toPoint e.toPoint = true := by
  simp only [previousOf] at h
  obtain ⟨front, whole⟩ := List.getLast?_eq_some_iff.mp h
  have inside : e ∈ series.filter fun e => decide (e.state = .valid) && before e.toPoint p := by simp [whole]
  obtain ⟨mem, good⟩ := List.mem_filter.mp inside
  simp only [Bool.and_eq_true, decide_eq_true_eq] at good
  refine ⟨mem, good.1, good.2, fun x hx vx bx => ?_⟩
  have there : x ∈ series.filter fun e => decide (e.state = .valid) && before e.toPoint p :=
    List.mem_filter.mpr ⟨hx, by simp [vx, bx]⟩
  have sorted := ordered.sublist (List.filter_sublist (p := fun e => decide (e.state = .valid) && before e.toPoint p))
  rw [whole] at sorted there
  rcases List.mem_append.mp there with a | b
  · exact .inr ((List.pairwise_append.mp sorted).2.2 x a e (by simp))
  · exact .inl (List.mem_singleton.mp b)

/-- And the successor is the first one that counts after it. -/
@[rule "B-BR-EMP-280"]
theorem the_successor_is_the_first_that_counts (series : List Entry) (p : Point) (e : Entry) (ordered : Ordered series)
    (h : nextOf series p = some e) :
    e ∈ series ∧ e.state = .valid ∧ before e.toPoint p = false ∧
      ∀ x ∈ series, x.state = .valid → before x.toPoint p = false → x = e ∨ before e.toPoint x.toPoint = true := by
  simp only [nextOf] at h
  obtain ⟨tail, whole⟩ := List.head?_eq_some_iff.mp h
  have inside : e ∈ series.filter fun e => decide (e.state = .valid) && !before e.toPoint p := by simp [whole]
  obtain ⟨mem, good⟩ := List.mem_filter.mp inside
  simp only [Bool.and_eq_true, decide_eq_true_eq, Bool.not_eq_true'] at good
  refine ⟨mem, good.1, good.2, fun x hx vx bx => ?_⟩
  have there : x ∈ series.filter fun e => decide (e.state = .valid) && !before e.toPoint p :=
    List.mem_filter.mpr ⟨hx, by simp [vx, bx]⟩
  have sorted := ordered.sublist (List.filter_sublist (p := fun e => decide (e.state = .valid) && !before e.toPoint p))
  rw [whole] at sorted there
  rcases List.mem_cons.mp there with a | b
  · exact .inl a
  · exact .inr ((List.pairwise_cons.mp sorted).1 x b)

/-! ### Flags (B-BR-EMP-281 to 284) -/

theorem flag_iff (c : Config) (series : List Entry) (p : Point) (kept : Option Bool) (f : Flag) :
    f ∈ (c.verdict series p kept).flags ↔ match f with
      | .belowPrevious => below series p = true ∧ c.wraps series p = false
      | .aboveNext => above series p = true
      | .implausibleRate => c.tooFast series p = true
      | .futureInstant => kept.getD (c.future p) = true
      | .possibleRollover => c.wraps series p = true := by
  simp only [Config.verdict]
  cases below series p <;> cases above series p <;> cases c.wraps series p <;> cases c.tooFast series p <;>
    cases kept.getD (c.future p) <;> cases f <;> simp

/-- Without a modulus, a value is flagged as lower exactly when the predecessor has a higher one, and as higher
exactly when the successor has a lower one. An equal value passes on both sides. -/
@[rule "B-BR-EMP-281"]
theorem only_a_value_out_of_order_is_flagged (c : Config) (series : List Entry) (p : Point) (kept : Option Bool)
    (plain : c.modulus = none) :
    (Flag.belowPrevious ∈ (c.verdict series p kept).flags ↔ ∃ e, previousOf series p = some e ∧ p.value < e.value) ∧
    (Flag.aboveNext ∈ (c.verdict series p kept).flags ↔ ∃ e, nextOf series p = some e ∧ e.value < p.value) := by
  have w : c.wraps series p = false := by simp [Config.wraps, plain]
  rw [flag_iff, flag_iff]
  constructor
  · cases h : previousOf series p <;> simp [below, h, w]
  · cases h : nextOf series p <;> simp [above, h]

/-- The rate is flagged exactly when one of the two new pairs, whose values do not go down, is too fast. -/
@[rule "B-BR-EMP-282"]
theorem the_rate_is_of_the_two_new_pairs (c : Config) (series : List Entry) (p : Point) (kept : Option Bool) :
    Flag.implausibleRate ∈ (c.verdict series p kept).flags ↔
      (∃ e, previousOf series p = some e ∧ e.value ≤ p.value ∧
        c.plausible (p.value - e.value) (p.occurred - e.occurred) = false) ∨
      (∃ e, nextOf series p = some e ∧ p.value ≤ e.value ∧
        c.plausible (e.value - p.value) (e.occurred - p.occurred) = false) := by
  rw [flag_iff]
  cases h : previousOf series p <;> cases k : nextOf series p <;> simp [Config.tooFast, h, k]

/-- Two readings of the same instant may differ by one kilometre or by five minutes, and by nothing more. More time
never makes a distance less plausible, and a longer distance is never more plausible than a shorter one. -/
@[rule "B-BR-EMP-282"]
theorem the_tolerance_is_of_one_kilometre_or_five_minutes (c : Config) (usage less elapsed more : Int)
    (positive : 0 ≤ c.limit) :
    (c.plausible usage 0 = true ↔ usage ≤ match c.kind with | .odometer => 1000 | .hours => 300) ∧
      (less ≤ usage → elapsed ≤ more → c.plausible usage elapsed = true → c.plausible less more = true) := by
  have grow : elapsed ≤ more → c.limit * elapsed ≤ c.limit * more := fun h => Int.mul_le_mul_of_nonneg_left h positive
  cases h : c.kind
  · simp only [Config.plausible, h, decide_eq_true_eq, Int.mul_zero]
    simp only [second]
    constructor
    · omega
    · intro a b d; have := grow b; omega
  · simp only [Config.plausible, h, decide_eq_true_eq]
    simp only [second]
    constructor
    · omega
    · intro a b d; omega

/-- The clock is flagged exactly beyond the limit: at the limit it still passes. -/
@[rule "B-BR-EMP-283"]
theorem the_clock_passes_up_to_its_limit (c : Config) (series : List Entry) (p : Point) :
    Flag.futureInstant ∈ (c.verdict series p none).flags ↔ p.received + c.skew * 1000000000 < p.occurred := by
  rw [flag_iff]
  simp only [Option.getD_none, Config.future, decide_eq_true_eq]
  simp only [second]
  omega

/-- A reading is suspect exactly when it has a flag. The flags have one order and none is there twice. A later reading
that counts gives only a note. -/
@[rule "B-BR-EMP-282" "B-BR-EMP-284"]
theorem a_flag_makes_it_suspect_and_a_note_does_not (c : Config) (series : List Entry) (p : Point)
    (kept : Option Bool) :
    ((c.verdict series p kept).state = .suspect ↔ (c.verdict series p kept).flags ≠ []) ∧
      (c.verdict series p kept).flags.Sublist
        [.belowPrevious, .aboveNext, .implausibleRate, .futureInstant, .possibleRollover] ∧
      ((c.verdict series p kept).retroactive = true ↔ ∃ e, nextOf series p = some e) := by
  refine ⟨?_, ?_, ?_⟩
  · simp only [Verdict.state]; split <;> simp_all
  · simp only [Config.verdict]
    cases below series p <;> cases above series p <;> cases c.wraps series p <;> cases c.tooFast series p <;>
      cases kept.getD (c.future p) <;> decide
  · simp only [Config.verdict, Option.isSome_iff_exists]

/-! ### Re-evaluation (B-BR-EMP-283, 285) -/

/-- Who a reading is and what the clock said about it. -/
def clock (e : Entry) : Nat × Bool := (e.id, e.flags.contains .futureInstant)

theorem recheck_clock (c : Config) (others : List Entry) (e : Entry) : clock (c.recheck others e) = clock e := by
  unfold Config.recheck
  split
  · have := flag_iff c others e.toPoint (some (e.flags.contains .futureInstant)) .futureInstant
    simp only [Option.getD_some] at this
    simp only [clock, Prod.mk.injEq, true_and]
    rw [Bool.eq_iff_iff, List.contains_iff_mem]; exact this
  · rfl

theorem sweep_clock (c : Config) (done rest : List Entry) :
    (c.sweep done rest).map clock = (done ++ rest).map clock := by
  induction rest generalizing done with
  | nil => simp [Config.sweep]
  | cons e rest ih => rw [Config.sweep, ih]; simp [recheck_clock]

/-- Checking again never takes away what was said about the clock, and never adds it. So the system alone never gives
back a reading from the future: only a person does. -/
@[rule "B-BR-EMP-283"]
theorem checking_again_keeps_the_flag_of_the_clock (c : Config) (passes : Nat) (series : List Entry) :
    (c.reevaluate passes series).map clock = series.map clock := by
  induction passes generalizing series with
  | zero => rfl
  | succ n ih =>
    have one := sweep_clock c [] series
    simp only [Config.reevaluate]
    split
    · exact one
    · rw [ih, one]; rfl

theorem counted_grows {l m : List Entry} (h : Grows l m) : counted l ≤ counted m := by
  induction h with
  | nil => exact Nat.le_refl _
  | cons a b l m _ s _ ih =>
    simp only [counted, List.filter_cons] at ih ⊢
    by_cases v : a.state = .valid
    · have : b.state = .valid := by rw [s v]; exact v
      simp only [v, this, decide_true, ite_true, List.length_cons]; omega
    · simp only [v, decide_false, Bool.false_eq_true, ite_false]
      split
      · simp only [List.length_cons]; omega
      · exact ih

theorem counted_append (l m : List Entry) : counted (l ++ m) = counted l + counted m := by
  simp [counted, List.filter_append]

/-- A pass that gives no reading back leaves each one with the answer that the others give it now. -/
theorem a_quiet_pass_is_settled (c : Config) (done rest : List Entry)
    (quiet : counted (c.sweep done rest) = counted (done ++ rest)) :
    ∃ after, c.sweep done rest = done ++ after ∧ after.filter counts = rest.filter counts ∧
      ∀ first : List Entry, first.filter counts = done.filter counts → c.sweep first after = first ++ after := by
  induction rest generalizing done with
  | nil => exact ⟨[], by simp [Config.sweep], rfl, by simp [Config.sweep]⟩
  | cons e rest ih =>
    have keep := recheck_keeps c (done ++ rest) e
    have here : Grows [e] [c.recheck (done ++ rest) e] := .cons _ _ _ _ keep.1 keep.2 .nil
    have up := counted_grows here
    have later := counted_grows (sweep_grows c (done ++ [c.recheck (done ++ rest) e]) rest)
    simp only [Config.sweep] at quiet
    rw [show done ++ e :: rest = done ++ ([e] ++ rest) from rfl, counted_append, counted_append] at quiet
    rw [counted_append, counted_append] at later
    have calm : counted [c.recheck (done ++ rest) e] = counted [e] := by omega
    obtain ⟨after, whole, same, still⟩ := ih (done ++ [c.recheck (done ++ rest) e]) (by
      rw [counted_append, counted_append]; omega)
    have one : [c.recheck (done ++ rest) e].filter counts = [e].filter counts := by
      by_cases v : e.state = .valid
      · rw [keep.2 v]
      · have : (c.recheck (done ++ rest) e).state ≠ .valid := by
          intro w; simp [counted, v, w] at calm
        simp [counts, v, this]
    refine ⟨c.recheck (done ++ rest) e :: after, by simp only [Config.sweep]; rw [whole]; simp, ?_, ?_⟩
    · rw [← List.singleton_append, List.filter_append, one, same, ← List.filter_append, List.singleton_append]
    · intro first alike
      have again : c.recheck (first ++ after) (c.recheck (done ++ rest) e) = c.recheck (done ++ rest) e := by
        have near : (first ++ after).filter counts = (done ++ rest).filter counts := by
          rw [List.filter_append, List.filter_append, alike, same]
        have saw := recheck_clock c (done ++ rest) e
        by_cases s : e.state = .suspect
        · have was : c.recheck (done ++ rest) e = { e with
              state := (c.verdict (done ++ rest) e.toPoint (some (e.flags.contains .futureInstant))).state,
              flags := (c.verdict (done ++ rest) e.toPoint (some (e.flags.contains .futureInstant))).flags } := by
            simp only [Config.recheck, s, ite_true]
          simp only [clock, Prod.mk.injEq] at saw
          generalize hx : c.recheck (done ++ rest) e = x at was saw ⊢
          unfold Config.recheck
          split
          · rw [saw.2, show x.toPoint = e.toPoint by rw [was], verdict_of_neighbours c _ _ _ _ near]
            rw [was]
          · rfl
        · have : c.recheck (done ++ rest) e = e := by simp [Config.recheck, s]
          rw [this]; simp [Config.recheck, s]
      rw [Config.sweep, again, still (first ++ [c.recheck (done ++ rest) e]) (by
        rw [List.filter_append, List.filter_append, alike])]
      simp

/-- The checks go on until one more pass over the whole segment would change nothing: no suspect reading is left with
an answer that its neighbours no longer give. There are enough passes when there is one more than the readings. -/
@[rule "B-BR-EMP-285"]
theorem the_checks_stop_only_when_nothing_changes (c : Config) (passes : Nat) (series : List Entry)
    (enough : series.length < passes) : c.sweep [] (c.reevaluate passes series) = c.reevaluate passes series := by
  have go : ∀ (n : Nat) (s : List Entry), s.length < n + counted s →
      c.sweep [] (c.reevaluate n s) = c.reevaluate n s := by
    intro n
    induction n with
    | zero =>
      intro s h
      have : counted s ≤ s.length := List.length_filter_le _ _
      omega
    | succ n ih =>
      intro s h
      simp only [Config.reevaluate]
      split
      · rename_i quiet
        obtain ⟨after, whole, _, still⟩ := a_quiet_pass_is_settled c [] s (by simpa using quiet)
        rw [whole]
        simpa using still [] rfl
      · rename_i more
        have up := counted_grows (sweep_grows c [] s)
        have long := (sweep_grows c [] s).length
        simp only [List.nil_append] at up long
        exact ih _ (by omega)
  exact go passes series (by omega)

/-- What counts stays exactly as it was, whatever is checked again, and the readings that count never go back. -/
@[rule "B-BR-EMP-285"]
theorem a_reading_that_counts_is_never_demoted (c : Config) (passes : Nat) (series : List Entry)
    (ordered : Ordered series) (steady : Steady series) :
    (∀ (i : Nat) (e : Entry), series[i]? = some e → e.state = .valid → (c.reevaluate passes series)[i]? = some e) ∧
      (c.reevaluate passes series).length = series.length ∧ Steady (c.reevaluate passes series) := by
  have grown := reevaluate_grows c passes series
  refine ⟨fun i e h v => ?_, grown.length, readings_that_count_never_decrease c passes series ordered steady⟩
  have small : i < (c.reevaluate passes series).length := by
    have := (List.getElem?_eq_some_iff.mp h).1
    have := grown.length
    omega
  rw [List.getElem?_eq_getElem small, (grown.at i e _ h (List.getElem?_eq_getElem small)).2 v]

/-! ### Refused calls (B-BR-EMP-280, 282, 283) -/

/-- `NewPlausibility` and the refusals of `CheckMeter`: the limits of the company, a value that the meter cannot show,
a reading that is there already, and one before the opening of the segment. -/
def Config.admits (c : Config) (series : List Entry) (p : Point) : Bool :=
  decide (20000 ≤ c.limit ∧ c.limit ≤ 200000 ∧ 0 ≤ c.skew) &&
    decide (0 ≤ p.value ∧ p.value ≤ c.kind.bound) && c.modulus.all (fun m => decide (p.value < m)) &&
    series.all (·.id != p.id) && series.head?.any fun opening => before opening.toPoint p

def Config.check (c : Config) (series : List Entry) (p : Point) : Option Verdict :=
  if Config.admits c series p then some (c.verdict series p none) else none

/-- A reading before the opening of its segment gets no verdict at all, so there is nothing to store. -/
@[rule "B-BR-EMP-280"]
theorem before_the_opening_there_is_no_verdict (c : Config) (opening : Entry) (rest : List Entry) (p : Point)
    (early : before opening.toPoint p = false) : Config.check c (opening :: rest) p = none := by
  simp [Config.check, Config.admits, early]

def checkCase (c : Config) (series : List Entry) (p : Point) : Json :=
  vector (Json.mkObj (configFields c ++ [("series", Json.arr (series.map entryJson).toArray),
      ("candidate", Json.mkObj (pointFields p))]))
    (match Config.check c series p with
      | none => Json.mkObj [("refused", true)]
      | some v => Json.mkObj [("state", v.state.code), ("flags", toJson (v.flags.map (·.code))),
          ("retroactive", v.retroactive), ("previous", named v.previous), ("next", named v.next)])

def checkCases : Array Json := Id.run do
  let mut out := #[]
  let series := [at_ 5 100000 0, at_ 6 900000 hour .suspect [.implausibleRate], at_ 7 300000 (2 * hour)]
  let later := (at_ 9 300000 (3 * hour)).toPoint
  -- The limits of the configuration.
  for limit in [0, 19999, 20000, 150000, 200000, 200001] do
    out := out.push (checkCase { road with limit } series later)
  for skew in [-1, 0, 1, 300, 9000000000] do
    out := out.push (checkCase { road with skew } series { later with received := later.occurred - second })
  -- Around the opening: the instant, then the receipt, then the identifier.
  for (id, after, late) in ([(9, -1, 0), (9, 0, 0), (4, 0, 0), (4, 0, 1), (9, 0, -1), (9, 1, 0), (4, 1, 0)] :
      List (Nat × Int × Int)) do
    out := out.push (checkCase road series ⟨id, 100000, start + after, start + after + late⟩)
  for id in [5, 6, 7, 8] do out := out.push (checkCase road series { later with id })
  -- Between two readings that count: lower, the same and higher than each of them.
  for value in [99999, 100000, 100001, 299999, 300000, 300001] do
    out := out.push (checkCase road series (at_ 8 value (hour + 1)).toPoint)
  -- What a meter can show, and numbers that do not fit in 64 bits when they are multiplied.
  let century := 100 * 365 * 24 * hour
  let values := [-1, 0, 299999, 359999, 360000, 999999, 1000000, 3600000000, 3600000001, 1000000000000, 1000000000001]
  for c in [road, engine, { road with modulus := some 1000000 }, { engine with modulus := some 360000 }] do
    for value in values do
      for after in [3 * hour, century] do
        out := out.push (checkCase c [at_ 5 1000 0, at_ 7 300000 (2 * hour)] (at_ 9 value after).toPoint)
  return out

def vectors : List Vectors :=
  [⟨"emp2/meter-check", ["B-BR-EMP-280", "B-BR-EMP-281", "B-BR-EMP-282", "B-BR-EMP-283", "B-BR-EMP-284"], checkCases⟩]

end Abastevo.Emp2Meter

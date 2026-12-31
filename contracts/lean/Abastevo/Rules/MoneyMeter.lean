import Abastevo.Rules.Money

/-! Meter readings: exact entry, order, and what makes a reading suspect
(`docs/enterprise/modules/fleet.md` §4, §6.5 and §10.2). -/

namespace Abastevo.MoneyMeter

open Lean

inductive Kind | odometer | hours
  deriving DecidableEq, Repr

def Kind.code : Kind → String
  | odometer => "ODOMETER" | hours => "HOUR_METER"

/-- Metres of an odometer, seconds of an hour meter. -/
def Kind.bound : Kind → Nat
  | odometer => 1000000000000 | hours => 3600000000

/-! ### Entry (BR-METER-004, 023) -/

/-- `meter.NewValue`. -/
def bounded (kind : Kind) (modulus : Option Nat) (count : Nat) : Option Nat :=
  if count ≤ kind.bound ∧ (∀ m ∈ modulus, 0 < m ∧ count < m) then some count else none

@[rule "BR-METER-023"]
theorem a_value_stays_under_its_ceiling_and_its_modulus (kind : Kind) (modulus : Option Nat) (count v : Nat)
    (h : bounded kind modulus count = some v) : v = count ∧ v ≤ kind.bound ∧ ∀ m ∈ modulus, v < m := by
  simp only [bounded] at h
  split at h
  · rename_i ok; simp only [Option.some.injEq] at h; subst h; exact ⟨rfl, ok.1, fun m hm => (ok.2 m hm).2⟩
  · simp at h

/-- `meter.decimal`: a whole part, and after a point at most `digits` digits. -/
def decimal (kind : Kind) (scale digits : Nat) (modulus : Option Nat) (text : List Char) : Option Nat :=
  match Money.parse 0 (kind.bound / scale) (text.takeWhile (· != '.')), text.dropWhile (· != '.') with
  | none, _ => none
  | some whole, [] => bounded kind modulus (whole * scale)
  | some whole, _ :: part =>
    if part.length < 1 ∨ digits < part.length ∨ part.any (!·.isDigit) = true then none
    else bounded kind modulus (whole * scale + Money.units part.reverse * (scale / 10 ^ part.length))

def kilometres := decimal .odometer 1000 3
def decimalHours := decimal .hours 3600 2

theorem cut (whole part : List Char) (plain : ∀ c ∈ whole, c ≠ '.') :
    (whole ++ '.' :: part).takeWhile (· != '.') = whole ∧
    (whole ++ '.' :: part).dropWhile (· != '.') = '.' :: part := by
  induction whole with
  | nil => simp
  | cons c rest ih =>
    have := ih fun d hd => plain d (by simp [hd])
    have : (c != '.') = true := by simp [plain c (by simp)]
    simp_all

theorem decimal_is_exact (kind : Kind) (scale digits : Nat) (modulus : Option Nat) (whole part : List Char) (v : Nat)
    (plain : ∀ c ∈ whole, c ≠ '.') (divides : 10 ^ digits ∣ scale)
    (h : decimal kind scale digits modulus (whole ++ '.' :: part) = some v) :
    v * 10 ^ part.length = (Money.units whole.reverse * 10 ^ part.length + Money.units part.reverse) * scale := by
  simp only [decimal, (cut whole part plain).1, (cut whole part plain).2] at h
  split at h
  · simp at h
  · simp_all
  · rename_i w _ rest hw e
    simp only [List.cons.injEq] at e
    rw [← e.2] at h
    split at h
    · simp at h
    · rename_i shape
      have value := (Money.parse_shape _ _ _ _ hw).2.2.2
      have := (a_value_stays_under_its_ceiling_and_its_modulus _ _ _ _ h).1
      subst this
      have small : part.length ≤ digits := by omega
      have := Nat.div_mul_cancel (Nat.dvd_trans (Nat.pow_dvd_pow 10 small) divides)
      rw [value, Nat.add_mul, Nat.add_mul, Nat.mul_assoc (Money.units part.reverse), this]
      ac_rfl

/-- Kilometres become metres without a remainder: 184532.4 km is 184532400 m. -/
@[rule "BR-METER-004" "BR-MONEY-002"]
theorem kilometres_convert_exactly (modulus : Option Nat) (whole part : List Char) (v : Nat)
    (plain : ∀ c ∈ whole, c ≠ '.') (h : kilometres modulus (whole ++ '.' :: part) = some v) :
    v * 10 ^ part.length = (Money.units whole.reverse * 10 ^ part.length + Money.units part.reverse) * 1000 :=
  decimal_is_exact _ _ _ _ _ _ _ plain ⟨1, rfl⟩ h

/-- Decimal hours become seconds without a remainder: 4212.5 h is 15165000 s. -/
@[rule "BR-METER-004" "BR-MONEY-002"]
theorem hours_convert_exactly (modulus : Option Nat) (whole part : List Char) (v : Nat)
    (plain : ∀ c ∈ whole, c ≠ '.') (h : decimalHours modulus (whole ++ '.' :: part) = some v) :
    v * 10 ^ part.length = (Money.units whole.reverse * 10 ^ part.length + Money.units part.reverse) * 3600 :=
  decimal_is_exact _ _ _ _ _ _ _ plain ⟨36, rfl⟩ h

/-- A fourth decimal of a kilometre, or a third of an hour, is refused. It is not cut off. -/
@[rule "BR-METER-004"]
theorem more_digits_than_the_unit_has_are_refused (kind : Kind) (scale digits : Nat) (modulus : Option Nat)
    (whole part : List Char) (plain : ∀ c ∈ whole, c ≠ '.') (long : digits < part.length) :
    decimal kind scale digits modulus (whole ++ '.' :: part) = none := by
  simp only [decimal, (cut whole part plain).1, (cut whole part plain).2]
  split
  · rfl
  · simp_all
  · rename_i e; simp only [List.cons.injEq] at e; rw [← e.2]; simp [long]

def hoursMinutes (modulus : Option Nat) (hours minutes : List Char) : Option Nat :=
  match Money.parse 0 (Kind.hours.bound / 3600) hours, Money.parse 0 59 minutes with
  | some h, some m => bounded .hours modulus (h * 3600 + m * 60)
  | _, _ => none

inductive Form | base | km | decimal | clock
  deriving DecidableEq, Repr

def Form.code : Form → String
  | base => "BASE" | km => "KM" | decimal => "HOURS" | clock => "HM"

/-- `meter.ParseEntry`: the kind and the form are given, never guessed from the text. -/
def entry (kind : Kind) (form : Form) (text minutes : List Char) (modulus : Option Nat) : Option Nat :=
  match form, kind with
  | .base, _ => (Money.parse 0 kind.bound text).bind (bounded kind modulus)
  | .km, .odometer => kilometres modulus text
  | .decimal, .hours => decimalHours modulus text
  | .clock, .hours => hoursMinutes modulus text minutes
  | _, _ => none

/-- Kilometres never enter an hour meter and hours never enter an odometer. -/
@[rule "BR-METER-021"]
theorem no_unit_enters_the_other_meter (form : Form) (text minutes : List Char) (modulus : Option Nat) (v : Nat) :
    (entry .hours form text minutes modulus = some v → form ≠ .km) ∧
    (entry .odometer form text minutes modulus = some v → form = .base ∨ form = .km) := by
  cases form <;> simp [entry]

/-- Whatever the form, nothing over the ceiling or the modulus is accepted. -/
@[rule "BR-METER-023"]
theorem no_entry_passes_the_ceiling (kind : Kind) (form : Form) (text minutes : List Char) (modulus : Option Nat)
    (v : Nat) (h : entry kind form text minutes modulus = some v) : v ≤ kind.bound ∧ ∀ m ∈ modulus, v < m := by
  have use := fun k c => a_value_stays_under_its_ceiling_and_its_modulus k modulus c v
  cases form <;> cases kind <;> simp only [entry, kilometres, decimalHours, decimal, hoursMinutes] at h
  all_goals repeat' split at h
  all_goals first
    | exact (use _ _ h).2
    | (obtain ⟨n, _, hn⟩ := Option.bind_eq_some_iff.mp h; exact (use _ _ hn).2)
    | simp at h

/-! ### Order (BR-METER-008). Instants are nanoseconds. -/

structure Point where
  id : Nat
  value : Int
  occurred : Int
  received : Int
  deriving DecidableEq

def before (a b : Point) : Bool :=
  if a.occurred ≠ b.occurred then decide (a.occurred < b.occurred)
  else if a.received ≠ b.received then decide (a.received < b.received)
  else decide (a.id < b.id)

theorem before_iff (a b : Point) : before a b = true ↔
    a.occurred < b.occurred ∨ (a.occurred = b.occurred ∧ (a.received < b.received ∨
      (a.received = b.received ∧ a.id < b.id))) := by
  simp only [before]
  split
  · simp only [decide_eq_true_eq]; omega
  · split <;> simp only [decide_eq_true_eq] <;> omega

/-- Two readings always have one order, whichever arrived first. -/
@[rule "BR-METER-008"]
theorem two_readings_have_exactly_one_order (a b : Point) (differ : a.id ≠ b.id) :
    before a b = !before b a := by
  have x := before_iff a b
  have y := before_iff b a
  cases h : before a b <;> cases k : before b a <;> simp_all <;> omega

@[rule "BR-METER-008"]
theorem the_order_has_no_cycle (a b c : Point) (h : before a b = true) (k : before b c = true) :
    before a c = true ∧ before c a = false := by
  have ac : before a c = true := by rw [before_iff] at *; omega
  refine ⟨ac, Bool.eq_false_iff.mpr fun ca => ?_⟩
  rw [before_iff] at *; omega

/-- A late arrival takes the place of its observation. -/
@[rule "BR-METER-008"]
theorem the_observation_decides_before_the_arrival (a b : Point) (h : a.occurred < b.occurred) :
    before a b = true := (before_iff a b).mpr (.inl h)

/-! ### Classification (BR-METER-009, 010, 011, 012, 017, 020) -/

inductive State | valid | suspect | voided
  deriving DecidableEq, Repr

def State.code : State → String
  | valid => "VALID" | suspect => "SUSPECT" | voided => "VOIDED"

inductive Flag | belowPrevious | aboveNext | implausibleRate | futureInstant | possibleRollover
  deriving DecidableEq, Repr

def Flag.code : Flag → String
  | belowPrevious => "READING_BELOW_PREVIOUS" | aboveNext => "READING_ABOVE_NEXT"
  | implausibleRate => "IMPLAUSIBLE_RATE" | futureInstant => "FUTURE_INSTANT"
  | possibleRollover => "POSSIBLE_ROLLOVER"

structure Entry extends Point where
  state : State
  flags : List Flag

structure Config where
  kind : Kind
  /-- Metres per hour. -/
  limit : Int
  /-- Seconds. -/
  skew : Int
  modulus : Option Int

def second : Int := 1000000000

/-- The limits of §10.2, without a division: 1000 m and 300 s are tolerated. -/
def Config.plausible (c : Config) (usage elapsed : Int) : Bool :=
  match c.kind with
  | .odometer => decide (usage * 3600 * second ≤ c.limit * elapsed + 3600000 * second)
  | .hours => decide (usage * second ≤ elapsed + 300 * second)

structure Verdict where
  flags : List Flag
  retroactive : Bool
  previous : Option Nat
  next : Option Nat

def Verdict.state (v : Verdict) : State := if v.flags = [] then .valid else .suspect

/-- The closest VALID reading before a point, in an ordered series. -/
def previousOf (series : List Entry) (p : Point) : Option Entry :=
  (series.filter fun e => decide (e.state = .valid) && before e.toPoint p).getLast?

def nextOf (series : List Entry) (p : Point) : Option Entry :=
  (series.filter fun e => decide (e.state = .valid) && !before e.toPoint p).head?

def Config.wraps (c : Config) (series : List Entry) (p : Point) : Bool :=
  match c.modulus, nextOf series p, previousOf series p with
  | some m, none, some e => decide (p.value < e.value) &&
      c.plausible (m - e.value + p.value) (p.occurred - e.occurred)
  | _, _, _ => false

def below (series : List Entry) (p : Point) : Bool := (previousOf series p).any fun e => decide (p.value < e.value)
def above (series : List Entry) (p : Point) : Bool := (nextOf series p).any fun e => decide (e.value < p.value)

def Config.tooFast (c : Config) (series : List Entry) (p : Point) : Bool :=
  (previousOf series p).any (fun e => decide (e.value ≤ p.value) &&
    !c.plausible (p.value - e.value) (p.occurred - e.occurred)) ||
  (nextOf series p).any (fun e => decide (p.value ≤ e.value) &&
    !c.plausible (e.value - p.value) (e.occurred - p.occurred))

def Config.future (c : Config) (p : Point) : Bool := decide (c.skew * second < p.occurred - p.received)

/-- `Plausibility.verdict`. A re-evaluation keeps what was decided about the clock. -/
def Config.verdict (c : Config) (series : List Entry) (p : Point) (kept : Option Bool) : Verdict where
  flags :=
    (if below series p && !c.wraps series p then [.belowPrevious] else []) ++
    (if above series p then [.aboveNext] else []) ++
    (if c.tooFast series p then [.implausibleRate] else []) ++
    (if kept.getD (c.future p) then [.futureInstant] else []) ++
    (if c.wraps series p then [.possibleRollover] else [])
  retroactive := (nextOf series p).isSome
  previous := (previousOf series p).map (·.id)
  next := (nextOf series p).map (·.id)

def Ordered (series : List Entry) : Prop := series.Pairwise fun a b => before a.toPoint b.toPoint = true

/-- The readings that count never go back. -/
def Steady (series : List Entry) : Prop :=
  series.Pairwise fun a b => a.state = .valid → b.state = .valid → a.value ≤ b.value

theorem previous_is_highest (series : List Entry) (p : Point) (steady : Steady series) (e : Entry) (m : e ∈ series)
    (v : e.state = .valid) (b : before e.toPoint p = true) :
    ∃ last, previousOf series p = some last ∧ e.value ≤ last.value := by
  have inside : e ∈ series.filter fun e => decide (e.state = .valid) && before e.toPoint p :=
    List.mem_filter.mpr ⟨m, by simp [v, b]⟩
  simp only [previousOf]
  cases h : (series.filter fun e => decide (e.state = .valid) && before e.toPoint p).getLast? with
  | none => rw [List.getLast?_eq_none_iff] at h; rw [h] at inside; simp at inside
  | some last =>
    refine ⟨last, rfl, ?_⟩
    obtain ⟨front, whole⟩ := List.getLast?_eq_some_iff.mp h
    have sorted := steady.sublist (List.filter_sublist (p := fun e => decide (e.state = .valid) && before e.toPoint p))
    have good : last.state = .valid := by
      have : last ∈ series.filter fun e => decide (e.state = .valid) && before e.toPoint p := by simp [whole]
      have := (List.mem_filter.mp this).2
      simp only [Bool.and_eq_true, decide_eq_true_eq] at this; exact this.1
    rw [whole] at sorted inside
    cases List.mem_append.mp inside with
    | inl f => exact (List.pairwise_append.mp sorted).2.2 e f last (by simp) v good
    | inr f => simp only [List.mem_singleton] at f; rw [f]; exact Int.le_refl _

theorem next_is_lowest (series : List Entry) (p : Point) (steady : Steady series) (e : Entry) (m : e ∈ series)
    (v : e.state = .valid) (b : before e.toPoint p = false) :
    ∃ first, nextOf series p = some first ∧ first.value ≤ e.value := by
  have inside : e ∈ series.filter fun e => decide (e.state = .valid) && !before e.toPoint p :=
    List.mem_filter.mpr ⟨m, by simp [v, b]⟩
  simp only [nextOf]
  cases h : (series.filter fun e => decide (e.state = .valid) && !before e.toPoint p).head? with
  | none => rw [List.head?_eq_none_iff] at h; rw [h] at inside; simp at inside
  | some first =>
    refine ⟨first, rfl, ?_⟩
    obtain ⟨tail, whole⟩ := List.head?_eq_some_iff.mp h
    have sorted := steady.sublist (List.filter_sublist (p := fun e => decide (e.state = .valid) && !before e.toPoint p))
    have good : first.state = .valid := by
      have : first ∈ series.filter fun e => decide (e.state = .valid) && !before e.toPoint p := by simp [whole]
      have := (List.mem_filter.mp this).2
      simp only [Bool.and_eq_true, decide_eq_true_eq] at this; exact this.1
    rw [whole] at sorted inside
    cases List.mem_cons.mp inside with
    | inl f => rw [f]; exact Int.le_refl _
    | inr f => exact (List.pairwise_cons.mp sorted).1 e f good v

theorem wrap_is_below (c : Config) (series : List Entry) (p : Point) (h : c.wraps series p = true) :
    below series p = true := by
  simp only [Config.wraps] at h
  split at h
  · rename_i e hp; simp only [Bool.and_eq_true] at h; simp [below, hp, h.1]
  · simp at h

theorem valid_means_no_flag (c : Config) (series : List Entry) (p : Point) (kept : Option Bool)
    (h : (c.verdict series p kept).state = .valid) :
    below series p = false ∧ above series p = false ∧ c.tooFast series p = false ∧
    kept.getD (c.future p) = false ∧ c.wraps series p = false := by
  have e : (c.verdict series p kept).flags = [] := by
    simp only [Verdict.state] at h
    split at h
    · assumption
    · simp at h
  simp only [Config.verdict, List.append_eq_nil_iff] at e
  obtain ⟨⟨⟨⟨a, b⟩, d⟩, f⟩, g⟩ := e
  have w : c.wraps series p = false := by cases x : c.wraps series p <;> simp_all
  refine ⟨?_, ?_, ?_, ?_, w⟩
  · cases x : below series p <;> simp_all
  · cases x : above series p <;> simp_all
  · cases x : c.tooFast series p <;> simp_all
  · cases x : kept.getD (c.future p) <;> simp_all

/-- A reading that counts lies between all the readings that count, not only its neighbours. -/
@[rule "BR-METER-009" "BR-METER-017"]
theorem a_valid_reading_fits_the_whole_series (c : Config) (series : List Entry) (p : Point) (kept : Option Bool)
    (steady : Steady series) (h : (c.verdict series p kept).state = .valid) (e : Entry) (m : e ∈ series)
    (v : e.state = .valid) :
    (before e.toPoint p = true → e.value ≤ p.value) ∧ (before e.toPoint p = false → p.value ≤ e.value) := by
  obtain ⟨noBelow, noAbove, _⟩ := valid_means_no_flag c series p kept h
  constructor
  · intro b
    obtain ⟨last, hl, le⟩ := previous_is_highest series p steady e m v b
    simp only [below, hl, Option.any_some, decide_eq_false_iff_not] at noBelow
    omega
  · intro b
    obtain ⟨first, hf, le⟩ := next_is_lowest series p steady e m v b
    simp only [above, hf, Option.any_some, decide_eq_false_iff_not] at noAbove
    omega

/-- A reading below an earlier one is suspect, also when a wrap of the display would explain it.
The system never decides a rollover by itself, and never refuses the reading. -/
@[rule "BR-METER-009" "BR-METER-020"]
theorem a_lower_reading_never_counts_by_itself (c : Config) (series : List Entry) (p : Point) (kept : Option Bool)
    (steady : Steady series) (e : Entry) (m : e ∈ series) (v : e.state = .valid)
    (earlier : before e.toPoint p = true) (lower : p.value < e.value) :
    (c.verdict series p kept).state = .suspect := by
  cases h : (c.verdict series p kept).state with
  | suspect => rfl
  | valid => have := (a_valid_reading_fits_the_whole_series c series p kept steady h e m v).1 earlier; omega
  | voided => simp only [Verdict.state] at h; split at h <;> simp at h

/-- Only a meter with a modulus can be asked about a rollover. -/
@[rule "BR-METER-020"]
theorem without_a_modulus_there_is_no_rollover (c : Config) (series : List Entry) (p : Point) (kept : Option Bool)
    (none_ : c.modulus = none) : Flag.possibleRollover ∉ (c.verdict series p kept).flags := by
  have : c.wraps series p = false := by simp [Config.wraps, none_]
  simp only [Config.verdict, this]
  simp only [List.mem_append]
  intro h
  rcases h with (((h | h) | h) | h) | h <;> (split at h <;> simp_all)

/-- A usage over the limit, or an instant beyond the tolerance of the clock, is suspect. -/
@[rule "BR-METER-010"]
theorem too_fast_or_in_the_future_never_counts (c : Config) (series : List Entry) (p : Point)
    (h : c.tooFast series p = true ∨ c.skew * second < p.occurred - p.received) :
    (c.verdict series p none).state = .suspect := by
  cases s : (c.verdict series p none).state with
  | suspect => rfl
  | valid =>
    obtain ⟨_, _, slow, now, _⟩ := valid_means_no_flag c series p none s
    simp only [Option.getD_none, Config.future, decide_eq_false_iff_not] at now
    cases h with
    | inl f => rw [slow] at f; simp at f
    | inr f => exact absurd f now
  | voided => simp only [Verdict.state] at s; split at s <;> simp at s

/-- A late reading that lies between its neighbours at a plausible rate counts, with its note. -/
@[rule "BR-METER-017"]
theorem a_late_reading_between_its_neighbours_counts (c : Config) (series : List Entry) (p : Point)
    (last first : Entry) (hl : previousOf series p = some last) (hf : nextOf series p = some first)
    (low : last.value ≤ p.value) (high : p.value ≤ first.value) (slow : c.tooFast series p = false)
    (clock : p.occurred - p.received ≤ c.skew * second) :
    (c.verdict series p none).state = .valid ∧ (c.verdict series p none).retroactive = true := by
  have a : below series p = false := by simp only [below, hl, Option.any_some, decide_eq_false_iff_not]; omega
  have b : above series p = false := by simp only [above, hf, Option.any_some, decide_eq_false_iff_not]; omega
  have d : c.wraps series p = false := by
    cases x : c.wraps series p with
    | false => rfl
    | true => rw [wrap_is_below c series p x] at a; simp at a
  have e : c.future p = false := by simp only [Config.future, decide_eq_false_iff_not]; omega
  simp [Verdict.state, Config.verdict, a, b, d, e, slow, hf]

/-! ### Re-evaluation: what happens to a suspect reading later -/

/-- A suspect reading against the others. Its answer about the clock stays. -/
def Config.recheck (c : Config) (others : List Entry) (e : Entry) : Entry :=
  if e.state = .suspect then
    let v := c.verdict others e.toPoint (some (e.flags.contains .futureInstant))
    { e with state := v.state, flags := v.flags }
  else e

/-- One pass over the series, in order; each answer already uses the ones before it. -/
def Config.sweep (c : Config) : List Entry → List Entry → List Entry
  | done, [] => done
  | done, e :: rest => c.sweep (done ++ [c.recheck (done ++ rest) e]) rest

def counted (series : List Entry) : Nat := (series.filter fun e => decide (e.state = .valid)).length

/-- `Plausibility.Reevaluate`: passes until none gives a reading back. -/
def Config.reevaluate (c : Config) : Nat → List Entry → List Entry
  | 0, series => series
  | passes + 1, series =>
    let next := c.sweep [] series
    if counted next = counted series then next else c.reevaluate passes next

/-- The same readings, and those that counted still do. -/
inductive Grows : List Entry → List Entry → Prop
  | nil : Grows [] []
  | cons (a b : Entry) (l m : List Entry) (point : b.toPoint = a.toPoint) (stays : a.state = .valid → b = a)
      (rest : Grows l m) : Grows (a :: l) (b :: m)

theorem Grows.refl : ∀ l, Grows l l
  | [] => .nil
  | a :: l => .cons a a l l rfl (fun _ => rfl) (.refl l)

theorem Grows.trans {l m n : List Entry} (h : Grows l m) (k : Grows m n) : Grows l n := by
  induction h generalizing n with
  | nil => exact k
  | cons a b l m p s _ ih =>
    cases k with
    | cons _ d _ o q t r =>
      exact .cons a d l o (q.trans p) (fun v => by have e := s v; have := t (by rw [e]; exact v); rw [this, e]) (ih r)

theorem Grows.append {l m x y : List Entry} (h : Grows l m) (k : Grows x y) : Grows (l ++ x) (m ++ y) := by
  induction h with
  | nil => exact k
  | cons a b l m p s _ ih => exact .cons a b _ _ p s ih

theorem recheck_keeps (c : Config) (others : List Entry) (e : Entry) :
    (c.recheck others e).toPoint = e.toPoint ∧ (e.state = .valid → c.recheck others e = e) := by
  simp only [Config.recheck]
  constructor
  · split <;> rfl
  · intro v; simp [v]

theorem sweep_grows (c : Config) (done rest : List Entry) : Grows (done ++ rest) (c.sweep done rest) := by
  induction rest generalizing done with
  | nil => simp only [List.append_nil, Config.sweep]; exact .refl done
  | cons e rest ih =>
    have keep := recheck_keeps c (done ++ rest) e
    have step := ih (done ++ [c.recheck (done ++ rest) e])
    simp only [Config.sweep]
    refine Grows.trans ?_ step
    rw [List.append_assoc]
    exact (Grows.refl done).append (.cons _ _ _ _ keep.1 keep.2 (.refl rest))

theorem reevaluate_grows (c : Config) (passes : Nat) (series : List Entry) :
    Grows series (c.reevaluate passes series) := by
  induction passes generalizing series with
  | zero => exact .refl series
  | succ n ih =>
    have one := sweep_grows c [] series
    simp only [Config.reevaluate]
    split
    · exact one
    · exact one.trans (ih _)

theorem one_step_is_steady (c : Config) (done rest : List Entry) (e : Entry) (ordered : Ordered (done ++ e :: rest))
    (steady : Steady (done ++ e :: rest)) : Steady (done ++ c.recheck (done ++ rest) e :: rest) := by
  by_cases s : e.state = .suspect
  · have without : (done ++ rest).Sublist (done ++ e :: rest) :=
      (List.Sublist.refl done).append (List.sublist_cons_self e rest)
    have calm : Steady (done ++ rest) := steady.sublist without
    simp only [Steady, Ordered, List.pairwise_append, List.pairwise_cons, List.mem_cons] at ordered steady ⊢
    have fits := fun v => a_valid_reading_fits_the_whole_series c (done ++ rest) e.toPoint
      (some (e.flags.contains .futureInstant)) calm v
    have value : (c.recheck (done ++ rest) e).value = e.value := by rw [(recheck_keeps c (done ++ rest) e).1]
    have state : (c.recheck (done ++ rest) e).state =
        (c.verdict (done ++ rest) e.toPoint (some (e.flags.contains .futureInstant))).state := by
      simp only [Config.recheck, s, ite_true]
    refine ⟨steady.1, ⟨fun b hb vb vd => ?_, steady.2.1.2⟩, fun a ha b hb va vb => ?_⟩
    · rw [value]
      have later := ordered.2.1.1 b hb
      have : before b.toPoint e.toPoint = false := by
        cases x : before b.toPoint e.toPoint with
        | false => rfl
        | true => rw [before_iff] at x later; omega
      exact (fits (state ▸ vb) b (by simp [hb]) vd).2 this
    · cases hb with
      | inl h =>
        subst h; rw [value]
        exact (fits (state ▸ vb) a (by simp [ha]) va).1 (ordered.2.2 a ha e (.inl rfl))
      | inr h => exact steady.2.2 a ha b (.inr h) va vb
  · have : c.recheck (done ++ rest) e = e := by simp [Config.recheck, s]
    rw [this]; exact steady

theorem ordered_of_grows {l m : List Entry} (h : Grows l m) (o : Ordered l) : Ordered m := by
  have points : ∀ {l m : List Entry}, Grows l m → m.map (·.toPoint) = l.map (·.toPoint) := by
    intro l m g
    induction g with
    | nil => rfl
    | cons a b l m p _ _ ih => simp [p, ih]
  have move : ∀ l : List Entry, Ordered l ↔ (l.map (·.toPoint)).Pairwise fun a b => before a b = true :=
    fun l => by simp only [Ordered, List.pairwise_map]
  rw [move, points h, ← move]; exact o

theorem sweep_is_steady (c : Config) (done rest : List Entry) (ordered : Ordered (done ++ rest))
    (steady : Steady (done ++ rest)) : Steady (c.sweep done rest) := by
  induction rest generalizing done with
  | nil => simpa [Config.sweep] using steady
  | cons e rest ih =>
    have keep := recheck_keeps c (done ++ rest) e
    have grown : Grows (done ++ e :: rest) (done ++ c.recheck (done ++ rest) e :: rest) :=
      (Grows.refl done).append (.cons _ _ _ _ keep.1 keep.2 (.refl rest))
    apply ih (done ++ [c.recheck (done ++ rest) e])
    · rw [List.append_assoc]; exact ordered_of_grows grown ordered
    · rw [List.append_assoc]; exact one_step_is_steady c done rest e ordered steady

/-- Whatever is corrected, voided or checked again, the readings that count never go back. -/
@[rule "BR-METER-009" "BR-METER-012"]
theorem readings_that_count_never_decrease (c : Config) (passes : Nat) (series : List Entry)
    (ordered : Ordered series) (steady : Steady series) : Steady (c.reevaluate passes series) := by
  induction passes generalizing series with
  | zero => exact steady
  | succ n ih =>
    have one := sweep_is_steady c [] series ordered steady
    simp only [Config.reevaluate]
    split
    · exact one
    · exact ih _ (ordered_of_grows (sweep_grows c [] series) ordered) one

theorem Grows.at {l m : List Entry} (h : Grows l m) (i : Nat) (a b : Entry) (ha : l[i]? = some a)
    (hb : m[i]? = some b) : b.toPoint = a.toPoint ∧ (a.state = .valid → b = a) := by
  induction h generalizing i with
  | nil => simp at ha
  | cons x y l m p s _ ih =>
    cases i with
    | zero => simp only [List.getElem?_cons_zero, Option.some.injEq] at ha hb; subst ha; subst hb; exact ⟨p, s⟩
    | succ i => simp only [List.getElem?_cons_succ] at ha hb; exact ih i ha hb

theorem Grows.length {l m : List Entry} (h : Grows l m) : m.length = l.length := by
  induction h with
  | nil => rfl
  | cons _ _ _ _ _ _ _ ih => simp [ih]

/-- A reading below an earlier one that counts stays suspect as long as that one counts:
no number of new checks lets it through. -/
@[rule "BR-METER-012"]
theorem a_lower_reading_waits_for_its_neighbour (c : Config) (passes : Nat) (series : List Entry)
    (ordered : Ordered series) (steady : Steady series) (i j : Nat) (first later after : Entry) (earlier : i < j)
    (hi : series[i]? = some first) (hj : series[j]? = some later) (counts : first.state = .valid)
    (lower : later.value < first.value) (h : (c.reevaluate passes series)[j]? = some after) :
    after.state ≠ .valid := by
  intro valid
  have grown := reevaluate_grows c passes series
  have calm := readings_that_count_never_decrease c passes series ordered steady
  have small : i < (c.reevaluate passes series).length := by
    have := (List.getElem?_eq_some_iff.mp h).1; omega
  have still := grown.at i first _ hi (List.getElem?_eq_getElem small)
  have same := still.2 counts
  have point := (grown.at j later after hj h).1
  have pair := (List.pairwise_iff_getElem.mp calm) i j small (List.getElem?_eq_some_iff.mp h).1 earlier
  rw [same, (List.getElem?_eq_some_iff.mp h).2] at pair
  have := pair counts valid
  rw [point] at this; omega

/-! ### Cases for the code -/

def count (value : Option Nat) : Json := match value with
  | some n => toJson n
  | none => Json.null

def entryCases : Array Json :=
  let one (kind : Kind) (form : Form) (modulus : Option Nat) (text : String) (minutes : String := "") :=
    vector (Json.mkObj [("kind", kind.code), ("form", form.code), ("text", text), ("minutes", minutes),
      ("modulus", count modulus)]) (count (entry kind form text.toList minutes.toList modulus))
  (["0", "1", "1.5", "0.5", "184532.4", "184532.40", "184532.400", "184532.4000", "0.001", "0.0001", "1000000000",
    "1000000000.001",
      "1000000001", ".5", "5.", "1.2.3", "1,5", "-1", "+1", "01", "00.5", "", ".", " 1",
      "1e3"].map (one .odometer .km none)) ++
  (["999.999", "1000", "1000.000", "0"].map (one .odometer .km (some 1000000))) ++
  (["4212.5", "4212.50", "4212.505", "0.01", "0.25", "1000000", "1000000.01", "999999.99", "7", "7.", "1:30"].map
      (one .hours .decimal none)) ++
  (["99.99", "100"].map (one .hours .decimal (some 360000))) ++
  ([("4212", "30"), ("0", "0"), ("0", "59"), ("0", "60"), ("1000000", "0"), ("1000000", "1"), ("1", ""), ("", "1"),
      ("1", "05"), ("1", "5"), ("1", "-1")].map fun (h, m) => one .hours .clock none h m) ++
  (["0", "1", "007", "1000000000000", "1000000000001", "3600000000", "3600000001", "1.5"].flatMap fun t =>
      [one .odometer .base none t, one .hours .base none t]) ++
  (["99", "100", "101"].map (one .odometer .base (some 100))) ++
  [one .hours .km none "1", one .odometer .decimal none "1", one .odometer .clock none "1" "1"] |>.toArray

/-- Identifiers of two digits keep the order of their numbers. -/
def name (id : Nat) : String := s!"r{id / 10}{id % 10}"

def named (id : Option Nat) : String := (id.map name).getD ""

def pointFields (p : Point) : List (String × Json) :=
  [("id", Json.str (name p.id)), ("value", toJson p.value), ("occurred", toJson p.occurred),
    ("received", toJson p.received)]

def entryJson (e : Entry) : Json :=
  Json.mkObj (pointFields e.toPoint ++ [("state", Json.str e.state.code), ("flags", toJson (e.flags.map (·.code)))])

def configFields (c : Config) : List (String × Json) :=
  [("kind", Json.str c.kind.code), ("limit", toJson c.limit), ("skew", toJson c.skew),
    ("modulus", Money.number c.modulus)]

def start : Int := 1700000000 * second
def hour : Int := 3600 * second

/-- A reading `after` nanoseconds from the start, received at once. -/
def at_ (id : Nat) (value after : Int) (state : State := .valid) (flags : List Flag := []) : Entry :=
  { id, value, occurred := start + after, received := start + after, state, flags }

def verdictCase (c : Config) (series : List Entry) (p : Point) : Json :=
  let v := c.verdict series p none
  vector (Json.mkObj (configFields c ++ [("series", Json.arr (series.map entryJson).toArray),
      ("candidate", Json.mkObj (pointFields p))]))
    (Json.mkObj [("state", v.state.code), ("flags", toJson (v.flags.map (·.code))), ("retroactive", v.retroactive),
      ("previous", named v.previous), ("next", named v.next)])

def road : Config := ⟨.odometer, 150000, 300, none⟩
def engine : Config := ⟨.hours, 150000, 300, none⟩

def verdictCases : Array Json :=
  let base := [at_ 1 100000 0, at_ 2 200000 hour, at_ 3 400000 (3 * hour)]
  let gaps := [at_ 1 100000 0, at_ 2 900000 hour .suspect [.implausibleRate], at_ 3 150000 (2 * hour) .voided,
    at_ 4 180000 (3 * hour)]
  let values (c : Config) (series : List Entry) (after : Int) (list : List Int) :=
    list.map fun v => verdictCase c series (at_ 9 v after).toPoint
  -- After the last one, between two, and at the limits of the rate on both sides.
  values road base (4 * hour) [399999, 400000, 400001, 551000, 551001] ++
  values road base (2 * hour) [199999, 200000, 248999, 249000, 300000, 351000, 351001, 400000, 400001] ++
  values road base 1 [99999, 100000, 101000, 101001] ++
  values { road with limit := 20000 } base (4 * hour) [421000, 421001] ++
  values { road with limit := 200000 } base (4 * hour) [601000, 601001] ++
  -- Readings that do not count are no neighbours.
  values road gaps (4 * hour) [179999, 180000, 331000, 331001] ++
  values road gaps (2 * hour) [99999, 100000, 180000, 180001] ++
  -- The same instant: the receipt decides, then the identifier.
  (([(0, 200000, 0), (9, 200000, 0), (0, 200000, 1), (9, 200000, -1), (0, 199999, 0), (9, 199999, 0),
      (0, 200001, 0), (9, 200001, 0)] : List (Nat × Int × Int)).map fun (id, v, late) =>
      verdictCase road base { id, value := v, occurred := start + hour, received := start + hour + late }) ++
  -- The clock of the device.
  (([(300 * second, 300), (300 * second + 1, 300), (0, 0), (1, 0), (-1, 0), (-900 * second, 300)]
      : List (Int × Int)).map fun (ahead, skew) => verdictCase { road with skew } base
        { id := 9, value := 400000, occurred := start + 4 * hour, received := start + 4 * hour - ahead }) ++
  -- A wrap: 1000 m to the end of the display and the rest after it.
  values { road with modulus := some 1000000 } [at_ 1 999000 0] hour [0, 500, 150000, 150001, 998999, 999000, 999999] ++
  values road [at_ 1 999000 0] hour [0, 500] ++
  values { road with modulus := some 1000000 } [at_ 1 999000 0, at_ 2 999500 (2 * hour)] hour [500, 999200] ++
  -- An hour meter never counts faster than the clock.
  values engine [at_ 1 3600 0] hour [3599, 3600, 7200, 7500, 7501] ++
  values { engine with modulus := some 360000 } [at_ 1 359000 0] hour [2900, 2901] |>.toArray

def reevaluateCase (c : Config) (series : List Entry) : Json :=
  let after := c.reevaluate (series.length + 1) series
  vector (Json.mkObj (configFields c ++ [("series", Json.arr (series.map entryJson).toArray)]))
    (Json.arr (after.map fun e => Json.mkObj
      [("id", name e.id), ("state", e.state.code), ("flags", toJson (e.flags.map (·.code)))]).toArray)

def reevaluateCases : Array Json :=
  let low (id : Nat) (v after : Int) := at_ id v after .suspect [.belowPrevious]
  -- A wrong high value made the next ones suspect. It is in place, voided, or suspect itself.
  ([State.valid, .voided].flatMap fun second_ => [150000, 250000, 900000, 900001].flatMap fun v =>
    [180000, 300000].map fun w =>
      reevaluateCase road
        [at_ 1 100000 0, at_ 2 900000 (24 * hour) second_, low 3 v (25 * hour), low 4 w (26 * hour)]) ++
  [ reevaluateCase road [at_ 1 100000 0],
    reevaluateCase road [at_ 1 100000 0, at_ 2 100001 hour .suspect [.implausibleRate]],
    -- What the clock said stays.
    reevaluateCase road [at_ 1 100000 0, at_ 2 100001 hour .suspect [.futureInstant]],
    reevaluateCase road [at_ 1 100000 0, at_ 2 99999 hour .suspect [.belowPrevious, .futureInstant]],
    reevaluateCase road [at_ 1 100000 0, at_ 2 100001 hour .suspect [.belowPrevious, .futureInstant]],
    -- One that comes back changes the answer of another.
    reevaluateCase road [at_ 1 100000 0, at_ 2 500000 hour .suspect [.implausibleRate], at_ 3 120000 (2 * hour) .suspect
      [.belowPrevious], at_ 4 110000 (3 * hour) .suspect [.belowPrevious]],
    reevaluateCase road [at_ 1 100000 0, at_ 2 400000 hour .suspect [.aboveNext], at_ 3 420000 (2 * hour)],
    reevaluateCase road [at_ 1 100000 0, at_ 2 200000 hour .suspect [.aboveNext], at_ 3 240000 (2 * hour)],
    reevaluateCase road [at_ 1 100000 0, at_ 2 260000 hour .suspect [.implausibleRate], at_ 3 200000 (2 * hour) .suspect
      [.belowPrevious], at_ 4 390000 (3 * hour)],
    reevaluateCase { road with modulus := some 1000000 } [at_ 1 999000 0, at_ 2 500 hour .suspect [.possibleRollover]],
    reevaluateCase { road with modulus := some 1000000 } [at_ 1 999000 0 .voided, at_ 2 500 hour .suspect
      [.possibleRollover]],
    reevaluateCase { road with modulus := some 1000000 } [at_ 1 999000 0, at_ 2 500 hour .suspect [.possibleRollover],
      at_ 3 999500 (2 * hour)],
    reevaluateCase engine [at_ 1 3600 0, at_ 2 9000 hour .suspect [.implausibleRate], at_ 3 9000 (2 * hour) .suspect
      [.implausibleRate]] ] |>.toArray

def vectors : List Vectors :=
  [ ⟨"money/meter-entry", ["BR-METER-004", "BR-METER-021", "BR-METER-023", "BR-MONEY-002"], entryCases⟩,
    ⟨"money/meter-verdict", ["BR-METER-008", "BR-METER-009", "BR-METER-010", "BR-METER-017", "BR-METER-020"],
      verdictCases⟩,
    ⟨"money/meter-reevaluate", ["BR-METER-009", "BR-METER-011", "BR-METER-012"], reevaluateCases⟩ ]

end Abastevo.MoneyMeter

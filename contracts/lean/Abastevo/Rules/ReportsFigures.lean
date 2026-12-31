import Abastevo.Rules.Emp5Maintenance
import Abastevo.Rules.MoneyMeterUse
import Abastevo.Rules.MoneyRatios

/-! The figures of the company overview (`docs/enterprise/modules/intelligence.md` §10, IND-003 to 010, 012, 017 and
018). None of these functions shows a number for something unknown. Consumption is the model of `MoneyRatios`, usage
between two instants the one of `MoneyMeterUse` and the time of a vehicle in service the one of `Emp5Maintenance`; the
observed windows, the cost for each kilometre or hour, availability and the change of a period are modelled here. -/

namespace Abastevo.ReportsFigures

open Lean (Json toJson)
open Emp5Maintenance (Hold covers count inService holdsJson)
open MoneyMeterUse (Span Anchor Figure between)
open MoneyRatios (rounded maxInt Interval Outcome totals column)

/-- A figure is a value or the reason why there is none. -/
inductive Shown (α : Type)
  | value (v : α)
  | missing (reason : String)
  deriving DecidableEq, Repr

/-! ### Consumption (IND-003 to 007) -/

/-- What a ratio is made of: the sums of the closed intervals of one product, both above zero. The value of an
interval that is not closed never enters, and no average of two ratios does. -/
@[rule "IND-003" "IND-004" "IND-005" "IND-006" "IND-007"]
theorem a_consumption_divides_the_sums_of_the_closed_intervals (hours : Bool) (list open_ : List Interval)
    (s : MoneyRatios.Sums) (notClosed : ∀ i ∈ open_, i.counts = false) (h : totals hours (list ++ open_) = .sums s) :
    s.usage = column (·.usage) list ∧ s.quantity = column (·.quantity) list ∧ s.cost = column (·.cost) list ∧
      0 < s.usage ∧ 0 < s.quantity ∧ ∀ a ∈ list, ∀ b ∈ list, a.counts = true → b.counts = true →
        a.product = b.product := by
  have sums := MoneyRatios.a_ratio_divides_the_sums hours (list ++ open_) s h
  have none_ : open_.filter (·.counts) = [] := by
    simp only [List.filter_eq_nil_iff, Bool.not_eq_true]; exact notClosed
  have same : ∀ f : Interval → Int, column f (list ++ open_) = column f list := by
    intro f; simp [column, List.filter_append, none_]
  rw [same, same, same] at sums
  refine ⟨sums.1, sums.2.1, sums.2.2.1, sums.2.2.2.1, sums.2.2.2.2, fun a ha b hb ca cb => ?_⟩
  apply Decidable.byContradiction
  intro differ
  obtain ⟨reason, none_⟩ := MoneyRatios.two_products_give_no_figure hours (list ++ open_) a b
    (List.mem_append_left _ ha) (List.mem_append_left _ hb) ca cb differ
  rw [none_] at h; cases h

/-- Without a closed interval there is no figure, and the reason is the one of its kind: nothing is estimated from
what is open. -/
@[rule "IND-003" "IND-004" "IND-005" "IND-006" "IND-007"]
theorem without_a_closed_interval_there_is_a_reason (hours : Bool) (list : List Interval)
    (notClosed : ∀ i ∈ list, i.counts = false) (noGas : ∀ i ∈ list, i.product ≠ "CNG") :
    totals hours list = .insufficient (if hours then "NO_HOUR_BASIS" else "NO_CLOSED_INTERVAL") := by
  have none_ : list.filter (·.counts) = [] := by
    simp only [List.filter_eq_nil_iff, Bool.not_eq_true]; exact notClosed
  have gas : MoneyRatios.hasGas hours list = false := by
    cases hours
    · simp only [MoneyRatios.hasGas, Bool.false_eq_true, ite_false, List.any_eq_false, beq_iff_eq]; exact noGas
    · simp [MoneyRatios.hasGas, none_]
  have nothing : ∀ (l : List Interval) (s : MoneyRatios.Sums), (∀ i ∈ l, i.counts = false) →
      MoneyRatios.gather l s = some s := by
    intro l
    induction l with
    | nil => intros; rfl
    | cons i rest ih =>
      intro s no
      have := no i (by simp)
      simp only [MoneyRatios.gather, this, ite_true]
      exact ih s fun j m => no j (by simp [m])
  simp [totals, gas, MoneyRatios.oneProduct, none_, nothing list _ notClosed, MoneyRatios.zero, MoneyRatios.nothing]

/-! ### The observed usage of the assets (IND-017, 018) -/

/-- A reading that counts, with the stay of the asset in the unit that was asked for. -/
structure Seen where
  stay : Nat
  at_ : Anchor

structure Asset where
  spans : List Span
  seen : List Seen

/-- For the whole company there is one window for each asset; for a unit there is one for each stay. -/
def Asset.stays (a : Asset) (byUnit : Bool) : List Nat :=
  (a.seen.map fun s => if byUnit then s.stay else 0).eraseDups

def Asset.times (a : Asset) (byUnit : Bool) (stay : Nat) : List Int :=
  (a.seen.filter fun s => (if byUnit then s.stay else 0) == stay).map (·.at_.occurred)

def least : List Int → Int | [] => 0 | t :: rest => rest.foldl min t
def most : List Int → Int | [] => 0 | t :: rest => rest.foldl max t

/-- The figure of one window: from its first reading to its last one. One instant alone is no window. -/
def Asset.window (a : Asset) (byUnit : Bool) (stay : Nat) : Figure :=
  let (first, last) := (least (a.times byUnit stay), most (a.times byUnit stay))
  if last ≤ first then .noReading else between a.spans (a.seen.map (·.at_)) first last

def figures (assets : List Asset) (byUnit : Bool) : List Figure :=
  assets.flatMap fun a => (a.stays byUnit).map (a.window byUnit)

structure Total where
  value : Int := 0
  windows : Nat := 0
  excluded : Nat := 0
  gap : Bool := false
  deriving DecidableEq, Repr

def Total.add (t : Total) : Figure → Total
  | .usage v => { t with value := t.value + v, windows := t.windows + 1 }
  | .gap => { t with excluded := t.excluded + 1, gap := true }
  | .noReading => { t with excluded := t.excluded + 1 }

/-- `usageTotal.addAsset` for one asset after the other. -/
def total (list : List Figure) : Total := list.foldl Total.add {}

inductive Meter | odometer | hourMeter
  deriving DecidableEq, Repr

def Meter.reason : Meter → String | .odometer => "NO_DISTANCE_BASIS" | .hourMeter => "NO_HOUR_BASIS"

/-- `usageTotal.indicator`. -/
def Total.usage (t : Total) (m : Meter) : Shown Int :=
  if 0 < t.windows then .value t.value else .missing (if t.gap then "METER_GAP" else m.reason)

def known : List Figure → List Int
  | [] => []
  | .usage v :: rest => v :: known rest
  | _ :: rest => known rest

theorem added (list : List Figure) (t : Total) :
    (list.foldl Total.add t).value = t.value + (known list).sum ∧
      (list.foldl Total.add t).windows = t.windows + (known list).length ∧
      (list.foldl Total.add t).windows + (list.foldl Total.add t).excluded = t.windows + t.excluded + list.length ∧
      ((list.foldl Total.add t).gap = true ↔ t.gap = true ∨ Figure.gap ∈ list) := by
  induction list generalizing t with
  | nil => simp [known]
  | cons f rest ih =>
    have := ih (t.add f)
    cases f <;> simp only [Total.add, known, List.foldl_cons, List.sum_cons, List.length_cons, List.mem_cons,
      reduceCtorEq, false_or, true_or, or_true] at this ⊢
    all_goals refine ⟨by omega, by omega, by omega, ?_⟩
    all_goals first
      | exact this.2.2.2
      | (have := this.2.2.2; simp_all)

/-- The distance or the hours of a group are the sum of the windows that are known, one for each asset and stay.
Every other window is counted as left out: none is missing in silence and none counts as zero. -/
@[rule "IND-017" "IND-018"]
theorem the_usage_is_the_sum_of_the_known_windows (assets : List Asset) (byUnit : Bool) (m : Meter) (v : Int)
    (h : (total (figures assets byUnit)).usage m = .value v) :
    v = (known (figures assets byUnit)).sum ∧ known (figures assets byUnit) ≠ [] ∧
      (total (figures assets byUnit)).windows + (total (figures assets byUnit)).excluded =
        (figures assets byUnit).length := by
  have := added (figures assets byUnit) {}
  unfold Total.usage at h
  split at h
  · rename_i some_
    simp only [Shown.value.injEq] at h
    simp only [total] at *
    refine ⟨by omega, fun e => ?_, by omega⟩
    rw [e] at this; simp at this; omega
  · cases h

theorem least_le (list : List Int) (t : Int) (m : t ∈ list) : least list ≤ t := by
  cases list with
  | nil => simp at m
  | cons a rest =>
    have low : ∀ (l : List Int) (x : Int), l.foldl min x ≤ x ∧ ∀ y ∈ l, l.foldl min x ≤ y := by
      intro l
      induction l with
      | nil => simp
      | cons b l ih =>
        intro x
        have := ih (min x b)
        simp only [List.foldl_cons, List.mem_cons, forall_eq_or_imp]
        exact ⟨by omega, by omega, this.2⟩
    have := low rest a
    rcases List.mem_cons.mp m with rfl | m
    · exact this.1
    · exact this.2 t m

theorem most_mem (list : List Int) (some_ : list ≠ []) : most list ∈ list := by
  cases list with
  | nil => exact absurd rfl some_
  | cons a rest =>
    have inside : ∀ (l : List Int) (x : Int), l.foldl max x = x ∨ l.foldl max x ∈ l := by
      intro l
      induction l with
      | nil => simp
      | cons b l ih =>
        intro x
        simp only [List.foldl_cons, List.mem_cons]
        rcases ih (max x b) with e | e
        · rw [e]
          by_cases h : x ≤ b
          · right; left; omega
          · left; omega
        · right; right; exact e
    rcases inside rest a with e | e
    · simp [most, e]
    · simp [most, e]

/-- One reading, or many of one instant, is no usage: without two different instants in a stay there is no figure,
and the answer says which reading is missing. It never says zero. -/
@[rule "IND-017" "IND-018"]
theorem two_instants_are_needed (assets : List Asset) (byUnit : Bool) (m : Meter)
    (one : ∀ a ∈ assets, ∀ r ∈ a.seen, ∀ s ∈ a.seen, r.at_.occurred = s.at_.occurred) :
    (total (figures assets byUnit)).usage m = .missing m.reason := by
  have none_ : ∀ f ∈ figures assets byUnit, f = .noReading := by
    intro f mf
    obtain ⟨a, ha, mf⟩ := List.mem_flatMap.mp mf
    obtain ⟨stay, _, rfl⟩ := List.mem_map.mp mf
    unfold Asset.window
    simp only
    rw [ite_eq_left_iff]
    intro later
    exfalso; apply later
    cases e : a.times byUnit stay with
    | nil => simp [least, most]
    | cons t rest =>
      have big := most_mem (t :: rest) (by simp)
      have small := least_le (t :: rest) (most (t :: rest)) big
      have low : least (t :: rest) ∈ (t :: rest) ∨ True := .inr trivial
      rw [← e] at big ⊢
      obtain ⟨r, hr, er⟩ := List.mem_map.mp big
      have all : ∀ y ∈ a.times byUnit stay, y = most (a.times byUnit stay) := by
        intro y my
        obtain ⟨s, hs, es⟩ := List.mem_map.mp my
        rw [← er, ← es]
        exact one a ha s (List.mem_filter.mp hs).1 r (List.mem_filter.mp hr).1
      have least_mem : least (a.times byUnit stay) = most (a.times byUnit stay) := by
        have : ∀ (l : List Int) (x v : Int), x = v → (∀ y ∈ l, y = v) → l.foldl min x = v := by
          intro l
          induction l with
          | nil => intro x v h _; exact h
          | cons b l ih =>
            intro x v h rest_
            simp only [List.foldl_cons]
            have b_ := rest_ b (by simp)
            exact ih _ v (by omega) fun y my => rest_ y (by simp [my])
        rw [e] at all ⊢
        exact this rest t _ (all t (by simp)) fun y my => all y (by simp [my])
      omega
  have empty : known (figures assets byUnit) = [] ∧ Figure.gap ∉ figures assets byUnit := by
    generalize figures assets byUnit = l at none_
    induction l with
    | nil => simp [known]
    | cons f rest ih =>
      have := none_ f (by simp); subst this
      have := ih fun g mg => none_ g (by simp [mg])
      simp [known, this]
  have sums := added (figures assets byUnit) {}
  have gap : (total (figures assets byUnit)).gap = false := by
    apply Bool.eq_false_iff.mpr; intro e
    rcases sums.2.2.2.mp e with e | e
    · simp at e
    · exact empty.2 e
  have windows : (total (figures assets byUnit)).windows = 0 := by
    have := sums.2.1; rw [empty.1] at this; simpa [total] using this
  simp [Total.usage, windows, gap]

/-- A meter that was taken away without its last value is a gap: the window over it enters no sum. -/
@[rule "IND-017" "IND-018"]
theorem a_window_over_an_unread_meter_is_left_out (a : Asset) (byUnit : Bool) (stay k : Nat) (x y : Anchor)
    (hx : MoneyMeterUse.anchorAt (a.seen.map (·.at_)) (least (a.times byUnit stay)) = some x)
    (hy : MoneyMeterUse.anchorAt (a.seen.map (·.at_)) (most (a.times byUnit stay)) = some y)
    (low : x.span ≤ k) (high : k < y.span) (fits : y.span ≤ a.spans.length)
    (unread : (a.spans.getD k default).close = none) (rest : List Figure) :
    known (a.window byUnit stay :: rest) = known rest := by
  unfold Asset.window
  simp only
  split
  · rfl
  · rw [MoneyMeterUse.usage_across_an_unread_display_is_unknown a.spans _ _ _ x y k hx hy low high fits unread]; rfl

/-! ### The cost of each kilometre and hour (IND-009, 010)

The two rules are not carried: they ask for a list of the vehicles that are left out, and the screen gives a number.
The rate itself is right. -/

def Meter.scale : Meter → Nat | .odometer => 1000 | .hourMeter => 3600

/-- `costPerUnit`: a half goes up. -/
def nearest (cents usage : Int) (m : Meter) : Nat := (cents.toNat * m.scale + usage.toNat / 2) / usage.toNat

/-- `OperatingRate`. -/
def rate (cents usage : Int) (m : Meter) : Shown Nat :=
  if cents < 0 ∨ usage < 0 then .missing "METHOD_UNSUPPORTED"
  else if usage = 0 then .missing "ZERO_DENOMINATOR"
  else if maxInt < nearest cents usage m then .missing "METHOD_UNSUPPORTED"
  else .value (nearest cents usage m)

/-- `usageTotal.rate`: the cost comes from the same windows. -/
def Total.rate (t : Total) (cents : Int) (m : Meter) : Shown Nat :=
  if t.windows = 0 then .missing (if t.gap then "METER_GAP" else m.reason) else ReportsFigures.rate cents t.value m

theorem half_up (n d : Nat) (pos : 0 < d) :
    2 * ((n + d / 2) / d * d) ≤ 2 * n + d ∧ 2 * n < 2 * ((n + d / 2) / d * d) + d := by
  have low := Nat.div_mul_le_self (n + d / 2) d
  have high := Nat.lt_div_mul_add (a := n + d / 2) (b := d) pos
  omega

/-- The cost of a kilometre or of an hour is the whole cost of the group over the whole usage of the same windows,
to the nearest centavo and a half up. It is never the average of the vehicles. -/
theorem the_rate_is_the_whole_cost_over_the_whole_usage (assets : List Asset) (byUnit : Bool) (m : Meter)
    (cents : Int) (v : Nat) (h : (total (figures assets byUnit)).rate cents m = .value v) :
    let usage := (known (figures assets byUnit)).sum
    let scaled := cents * m.scale
    0 < usage ∧ 0 ≤ cents ∧ 2 * (v * usage) ≤ 2 * scaled + usage ∧ 2 * scaled < 2 * (v * usage) + usage := by
  have sums := (added (figures assets byUnit) {}).1
  simp only [Int.zero_add] at sums
  intro usage scaled
  unfold Total.rate at h
  split at h
  · cases h
  · rw [show (total (figures assets byUnit)).value = usage from sums] at h
    unfold ReportsFigures.rate at h
    split at h
    · cases h
    split at h
    · cases h
    split at h
    · cases h
    rename_i signs zero _
    simp only [Shown.value.injEq] at h
    have near := half_up (cents.toNat * m.scale) usage.toNat (by omega)
    rw [show (cents.toNat * m.scale + usage.toNat / 2) / usage.toNat = v from h] at near
    have u : ((usage.toNat : Nat) : Int) = usage := Int.toNat_of_nonneg (by omega)
    have c : ((cents.toNat : Nat) : Int) = cents := Int.toNat_of_nonneg (by omega)
    have product : ((v * usage.toNat : Nat) : Int) = v * usage := by rw [Int.natCast_mul, u]
    have whole : ((cents.toNat * m.scale : Nat) : Int) = scaled := by rw [Int.natCast_mul, c]
    refine ⟨by omega, by omega, ?_, ?_⟩ <;> omega

/-- Vehicles that did not move, a window that is missing and a meter with a gap give three different reasons and no
rate, whatever the cost is. -/
theorem no_usage_gives_no_rate (t : Total) (cents : Int) (m : Meter) (whole : 0 ≤ cents) :
    (0 < t.windows → t.value = 0 → t.rate cents m = .missing "ZERO_DENOMINATOR") ∧
      (t.windows = 0 → t.gap = true → t.rate cents m = .missing "METER_GAP") ∧
      (t.windows = 0 → t.gap = false → t.rate cents m = .missing m.reason) := by
  refine ⟨fun some_ zero => ?_, fun none_ gap => ?_, fun none_ gap => ?_⟩
  · have a : ¬ t.windows = 0 := by omega
    have b : ¬ (cents < 0 ∨ t.value < 0) := by omega
    rw [Total.rate, ite_eq_right a, ReportsFigures.rate, ite_eq_right b, ite_eq_left zero]
  · simp [Total.rate, none_, gap]
  · simp [Total.rate, none_, gap]

/-! ### Availability and the change of a period

The rule of the change (IND-020) is not carried: the screen does not give it the inputs that the rule asks for. The
function still never invents a number. -/

/-- `ComputeAvailability`: tenths of a percent. -/
def availability (active unavailable : Int) : Shown Nat :=
  if active ≤ 0 then .missing "NO_AVAILABILITY_HISTORY"
  else
    let lost := min (max unavailable 0) active
    .value (rounded ((active - lost).toNat * 1000) active.toNat)

/-- Tenths of a percent of a signed fraction with a positive denominator: the nearest one, a half away from zero. -/
def tenths (num : Int) (den : Nat) : Int :=
  let size : Int := rounded (num.natAbs * 1000) den
  if num < 0 then -size else size

/-- `ComputeVariation`, for denominators that are not negative. -/
def change (baseNum curNum baseDen curDen : Int) (sameMethod : Bool) : Shown Int :=
  if sameMethod = false then .missing "METHOD_MISMATCH"
  else if baseDen = 0 ∨ curDen = 0 ∨ baseNum = 0 then .missing "ZERO_BASELINE"
  else
    let num := curNum * baseDen - baseNum * curDen
    let den := baseNum * curDen
    .value (if den < 0 then tenths (-num) den.natAbs else tenths num den.natAbs)

/-- Without a history there is no availability, so never a hundred percent by itself; without a baseline there is no
change. Each says why. -/
theorem a_missing_history_is_never_a_number (active lost baseNum curNum baseDen curDen : Int) (same : Bool) :
    (active ≤ 0 → availability active lost = .missing "NO_AVAILABILITY_HISTORY") ∧
      (baseNum = 0 ∨ baseDen = 0 ∨ curDen = 0 →
        ∃ why, change baseNum curNum baseDen curDen same = .missing why) := by
  refine ⟨fun h => by simp [availability, h], fun h => ?_⟩
  cases same
  · exact ⟨"METHOD_MISMATCH", rfl⟩
  · refine ⟨"ZERO_BASELINE", ?_⟩
    have : baseDen = 0 ∨ curDen = 0 ∨ baseNum = 0 := by omega
    simp [change, this]

/-- An availability is never below zero nor above a hundred percent, and it is a hundred only when less than a
two-thousandth of the time was lost. -/
theorem an_availability_is_a_part_of_the_time (active lost : Int) (v : Nat)
    (h : availability active lost = .value v) : v ≤ 1000 ∧ (v = 1000 → 2000 * min (max lost 0) active ≤ active) := by
  unfold availability at h
  split at h
  · cases h
  · rename_i pos
    simp only [Shown.value.injEq] at h
    have near := MoneyRatios.shown_numbers_round_half_up ((active - min (max lost 0) active).toNat * 1000)
      active.toNat (by omega)
    rw [h] at near
    generalize lost_ : min (max lost 0) active = l at near ⊢
    have small : (active - l).toNat ≤ active.toNat := by omega
    constructor
    · apply Decidable.byContradiction
      intro more
      have : 1001 * active.toNat ≤ v * active.toNat := Nat.mul_le_mul_right _ (by omega)
      omega
    · intro e; subst e; omega

/-- `fleetAvailability`: each vehicle brings its periods of service and what stopped it. Without one recorded stop
there is no history to divide. -/
def fleetTime (vehicles : List (List Hold × List Hold)) (from_ to_ : Nat) : Nat × Nat :=
  let times := vehicles.map fun v => inService v.1 v.2 from_ to_
  ((times.map (·.1)).sum, (times.map (·.2)).sum)

def fleetAvailability (vehicles : List (List Hold × List Hold)) (from_ to_ : Nat) : Shown Nat :=
  let time := fleetTime vehicles from_ to_
  availability (if time.2 = 0 then 0 else time.1) time.2

/-- The seconds of the period in which the vehicle was in service, and those in which it was also stopped. -/
def served (v : List Hold × List Hold) (from_ t : Nat) : Bool := decide (from_ ≤ t) && v.1.any (covers · t)
def lost (v : List Hold × List Hold) (from_ t : Nat) : Bool :=
  decide (from_ ≤ t) && (v.1.any (covers · t) && v.2.any (covers · t))

theorem count_zero (n : Nat) (p : Nat → Bool) : count n p = 0 ↔ ∀ t < n, p t = false := by
  induction n with
  | zero => simp [count]
  | succ n ih =>
    rw [Emp5Maintenance.count_succ]
    constructor
    · intro h t lt
      rcases Nat.lt_succ_iff_lt_or_eq.mp lt with less | rfl
      · exact ih.mp (by omega) t less
      · cases v : p t <;> simp_all
    · intro h
      rw [ih.mpr fun t lt => h t (by omega), h n (by omega)]; simp

theorem fleet_time (vehicles : List (List Hold × List Hold)) (from_ to_ : Nat) :
    fleetTime vehicles from_ to_ = ((vehicles.map fun v => count to_ (served v from_)).sum,
      (vehicles.map fun v => count to_ (lost v from_)).sum)
      ∧ (fleetTime vehicles from_ to_).2 ≤ (fleetTime vehicles from_ to_).1 := by
  induction vehicles with
  | nil => simp [fleetTime]
  | cons v rest ih =>
    obtain ⟨a, b, c⟩ := Emp5Maintenance.a_stop_counts_once_and_only_in_service v.1 v.2 from_ to_
    simp only [fleetTime, List.map_map] at ih ⊢
    simp only [List.map_cons, List.sum_cons, Function.comp_apply, Prod.mk.injEq] at ih ⊢
    refine ⟨⟨?_, ?_⟩, by omega⟩
    · rw [ih.1.1, a]; rfl
    · rw [ih.1.2, b]; rfl

/-- The percentage divides the seconds without a stop by the seconds in service, both added over the same vehicles and
the same period: two vehicles that are stopped together lose the time of both, and a vehicle out of service brings
nothing to either side. -/
@[rule "IND-012" "BR-KPI-005" "B-BR-EMP-579" "BR-MAINT-035"]
theorem the_availability_divides_the_time_of_each_vehicle (vehicles : List (List Hold × List Hold)) (from_ to_ v : Nat)
    (h : fleetAvailability vehicles from_ to_ = .value v) :
    let active := (vehicles.map fun v => count to_ (served v from_)).sum
    let stopped := (vehicles.map fun v => count to_ (lost v from_)).sum
    0 < stopped ∧ stopped ≤ active ∧ v = rounded ((active - stopped) * 1000) active := by
  obtain ⟨sums, le⟩ := fleet_time vehicles from_ to_
  rw [sums] at le
  simp only [fleetAvailability, sums] at h
  intro active stopped
  change stopped ≤ active at le
  change availability (if stopped = 0 then 0 else active) stopped = .value v at h
  by_cases none_ : stopped = 0
  · simp [none_, availability] at h
  · rw [ite_eq_right none_] at h
    unfold availability at h
    rw [ite_eq_right (by omega)] at h
    simp only [Shown.value.injEq] at h
    refine ⟨by omega, le, h.symm.trans ?_⟩
    congr 2 <;> omega

/-- A percentage exists exactly when a stop of a vehicle in service was recorded in the period. A company that never
recorded one is told so, and never reads a hundred percent by itself. -/
@[rule "IND-012" "BR-KPI-003" "B-BR-EMP-579"]
theorem without_a_recorded_stop_there_is_no_percentage (vehicles : List (List Hold × List Hold)) (from_ to_ : Nat) :
    fleetAvailability vehicles from_ to_ = .missing "NO_AVAILABILITY_HISTORY" ↔
      ∀ v ∈ vehicles, ∀ t < to_, lost v from_ t = false := by
  obtain ⟨sums, le⟩ := fleet_time vehicles from_ to_
  rw [sums] at le
  simp only [fleetAvailability, sums]
  have all : (vehicles.map fun v => count to_ (lost v from_)).sum = 0 ↔
      ∀ v ∈ vehicles, ∀ t < to_, lost v from_ t = false := by
    clear sums le
    induction vehicles with
    | nil => simp
    | cons v rest ih =>
      simp only [List.map_cons, List.sum_cons, Nat.add_eq_zero_iff, ih, count_zero, List.forall_mem_cons]
  rw [← all]
  generalize (vehicles.map fun v => count to_ (lost v from_)).sum = stopped at le ⊢
  constructor
  · intro h
    apply Decidable.byContradiction
    intro some_
    rw [ite_eq_right some_] at h
    unfold availability at h
    rw [ite_eq_right (by simp only at le; omega)] at h
    cases h
  · intro none_; simp [none_, availability]

/-! ### Cases -/

def Shown.json {α : Type} [Lean.ToJson α] (zero : α) : Shown α → Json
  | .value v => Json.mkObj [("value", toJson v), ("reason", "")]
  | .missing why => Json.mkObj [("value", toJson zero), ("reason", why)]

def Meter.code : Meter → String | .odometer => "ODOMETER" | .hourMeter => "HOUR_METER"

/-- Each segment is of a new meter and ends when the next one begins; the times are in the readings. -/
def Asset.json (a : Asset) : Json :=
  Json.mkObj [("spans", Json.arr (a.spans.map fun s => Json.mkObj [("open", toJson s.open_),
      ("close", toJson s.close)]).toArray),
    ("readings", Json.arr (a.seen.map fun s => Json.mkObj [("stay", s.stay), ("span", s.at_.span),
      ("value", toJson s.at_.value), ("occurred", toJson s.at_.occurred)]).toArray)]

def usageCase (m : Meter) (byUnit : Bool) (cents : Int) (assets : List Asset) : Json :=
  let t := total (figures assets byUnit)
  vector (Json.mkObj [("meter", m.code), ("byUnit", byUnit), ("cents", toJson cents),
      ("assets", Json.arr (assets.map Asset.json).toArray)])
    (Json.mkObj [("windows", t.windows), ("excluded", t.excluded), ("usage", (t.usage m).json 0),
      ("rate", (t.rate cents m).json 0)])

/-- Segment `n` runs from day `100 n` to day `100 (n + 1)`. -/
def read (stay span : Nat) (value occurred : Int) : Seen := ⟨stay, ⟨0, span, value, occurred⟩⟩

def fleet : List Asset :=
  [ ⟨[⟨0, none⟩], []⟩,
    ⟨[⟨0, none⟩], [read 1 0 500 10]⟩,
    ⟨[⟨0, none⟩], [read 1 0 500 10, read 1 0 500 10]⟩,
    ⟨[⟨0, none⟩], [read 1 0 500 10, read 1 0 500 20]⟩,
    ⟨[⟨0, none⟩], [read 1 0 500 10, read 1 0 1500 20]⟩,
    ⟨[⟨0, none⟩], [read 1 0 0 10, read 1 0 100 20, read 2 0 5000 60, read 2 0 5010 70]⟩,
    ⟨[⟨0, none⟩], [read 1 0 0 10, read 2 0 40 20, read 1 0 100 30]⟩,
    ⟨[⟨0, some 900⟩, ⟨50, none⟩], [read 1 0 500 10, read 1 0 700 60, read 1 1 80 110]⟩,
    ⟨[⟨0, none⟩, ⟨50, none⟩], [read 1 0 500 10, read 1 0 700 60, read 1 1 80 110]⟩,
    ⟨[⟨0, none⟩, ⟨50, none⟩], [read 1 0 500 10, read 1 0 700 60, read 2 1 80 110, read 2 1 90 120]⟩,
    ⟨[⟨0, some 900⟩, ⟨50, some 60⟩, ⟨7, none⟩], [read 1 0 500 10, read 1 2 9 210]⟩,
    ⟨[⟨0, some 900⟩, ⟨50, none⟩, ⟨7, none⟩], [read 1 0 500 10, read 1 2 9 210]⟩,
    ⟨[⟨0, none⟩], [read 1 0 0 10, read 1 0 3 11]⟩ ]

def usageCases : Array Json := Id.run do
  let mut out := #[]
  for m in [Meter.odometer, .hourMeter] do
    for byUnit in [false, true] do
      out := out.push (usageCase m byUnit 1000 [])
      out := out.push (usageCase m byUnit 1000 fleet)
      for a in fleet do
        for cents in [0, 1000, -1] do
          out := out.push (usageCase m byUnit cents [a])
        -- Beside a vehicle that has a window, and between two of them.
        out := out.push (usageCase m byUnit 777 [⟨[⟨0, none⟩], [read 1 0 0 1, read 1 0 250 2]⟩, a])
  return out

def rateCases : Array Json := Id.run do
  let mut out := #[]
  for m in [Meter.odometer, .hourMeter] do
    for (cents, usage) in ([(0, 0), (0, 1), (1, 0), (-1, 0), (-1, 1), (1, -1), (0, -1), (1, 1), (98150, 412000),
        (24000, 412000), (1, 2000), (1, 2001), (1, 1999), (1, 7200), (1, 7201), (1, 7199), (3, 2000), (1, 3), (2, 3),
        (100000, 3600), (100000, 3601), (maxInt, 1000), (maxInt, 3600), (maxInt, 999), (maxInt, 3599), (maxInt, 1),
        (maxInt, maxInt), (1, maxInt), (9223372036854775, 1), (9223372036854776, 1), (2562047788015215, 1),
        (2562047788015216, 1)] : List (Int × Int)) do
      out := out.push (vector (Json.mkObj [("cents", toJson cents), ("usage", toJson usage), ("meter", m.code)])
        ((rate cents usage m).json 0))
  return out

/-- One decimal. -/
def oneDecimal (v : Int) : String := (if v < 0 then "-" else "") ++ s!"{v.natAbs / 10}.{v.natAbs % 10}"

def Shown.text : Shown Int → Json
  | .value v => Json.mkObj [("shown", oneDecimal v), ("reason", "")]
  | .missing why => Json.mkObj [("shown", ""), ("reason", why)]

def availabilityCases : Array Json := Id.run do
  let mut out := #[]
  for active in ([-1, 0, 1, 3, 1999, 2000, 2001, 2592000] : List Int) do
    for lost in ([-1, 0, 1, 2, 999, 1000, 2000, 2001, 864000, 2592000, 2592001] : List Int) do
      let answer := match availability active lost with
        | .value v => Shown.value (v : Int)
        | .missing why => .missing why
      out := out.push (vector (Json.mkObj [("active", toJson active), ("lost", toJson lost)]) answer.text)
  return out

def Shown.whole : Shown Nat → Shown Int | .value v => .value v | .missing why => .missing why

/-- Vehicles by what is recorded of each one, in the hundred seconds of the period. -/
def fleetCases : Array Json := Id.run do
  let mut out := #[]
  let whole : List Hold := [(0, 200)]
  let kinds : List (List Hold × List Hold) := [(whole, []), (whole, [(100, 150)]), (whole, [(100, 200)]),
    (whole, [(20, 90)]), ([(150, 200)], [(170, 200)]), ([(120, 160)], [(100, 110), (150, 200)]),
    (whole, [(110, 130), (120, 140), (110, 115)]), ([], [(100, 200)])]
  for a in kinds do
    for b in [none] ++ kinds.map some do
      let fleet := [a] ++ b.toList
      out := out.push (vector (Json.mkObj [("from", (100 : Nat)), ("to", (200 : Nat)), ("vehicles",
        toJson (fleet.map fun v => Json.mkObj [("service", holdsJson v.1), ("stops", holdsJson v.2)]))])
        (fleetAvailability fleet 100 200).whole.text)
  let three := [kinds[1]!, kinds[4]!, kinds[6]!]
  for fleet in [[], three, three.reverse, three ++ three] do
    out := out.push (vector (Json.mkObj [("from", (100 : Nat)), ("to", (200 : Nat)), ("vehicles",
      toJson (fleet.map fun v => Json.mkObj [("service", holdsJson v.1), ("stops", holdsJson v.2)]))])
      (fleetAvailability fleet 100 200).whole.text)
  return out

def changeCases : Array Json := Id.run do
  let mut out := #[]
  for same in [true, false] do
    for (a, b, c, d) in ([(0, 0, 0, 0), (0, 5, 1, 1), (5, 0, 1, 1), (5, 5, 1, 1), (5, 5, 0, 1), (5, 5, 1, 0),
        (100, 110, 1, 1),
        (100, 90, 1, 1), (100, 300, 1, 1), (3, 4, 1, 1), (3, 2, 1, 1), (2000, 2001, 1, 1), (2000, 1999, 1, 1),
        (2001, 2002, 1, 1), (2001, 2000, 1, 1), (-100, -90, 1, 1), (-100, 100, 1, 1), (100, 100, 2, 3),
        (100, 150, 2, 3), (98150, 81000, 412000, 390000)] : List (Int × Int × Int × Int)) do
      out := out.push (vector (Json.mkObj [("baseNum", toJson a), ("curNum", toJson b), ("baseDen", toJson c),
        ("curDen", toJson d), ("sameMethod", same)]) (change a b c d same).text)
  return out

def vectors : List Vectors :=
  [ ⟨"reports/observed-usage", ["IND-009", "IND-010", "IND-017", "IND-018"], usageCases⟩,
    ⟨"reports/operating-rate", ["IND-009", "IND-010"], rateCases⟩,
    ⟨"reports/availability", ["BR-TRUTH-003"], availabilityCases⟩,
    ⟨"reports/fleet-availability", ["IND-012", "BR-KPI-003", "BR-KPI-005", "B-BR-EMP-579"], fleetCases⟩,
    ⟨"reports/variation", ["BR-TRUTH-003"], changeCases⟩ ]

end Abastevo.ReportsFigures

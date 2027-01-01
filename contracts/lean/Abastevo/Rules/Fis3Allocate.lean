import Abastevo.Rules.Fis3Number
import Abastevo.Rules.Money

/-! B-BR-FIS-158: a discount over the lines and the comparison with a declared document
(`docs/enterprise/fiscal/tax-calculation.md`, `internal/modules/fiscalissuance/domain/tax/reconcile.go`). The division
is the one of `Money`: whole parts first, then one centavo by the largest remainder. -/

namespace Abastevo.Fis3Allocate

open Lean Fis3Number

/-! ### The discount -/

def numbered (values : List Int) : List (Nat × Nat) := values.zipIdx.map fun x => (x.2, x.1.toNat)

/-- The line of each share and the share. -/
def split (discount : Int) (values : List Int) : List (Nat × Nat) := Money.divide discount.toNat (numbered values)

def allocate (discount : Int) (values : List Int) : Answer (List Int) := do
  stop (values = [] ∨ 990 < values.length) "INVALID_INPUT" "values"
  stop (discount < 0 ∨ maxMoney < discount) "OUT_OF_RANGE" "discount"
  stop (values.any (fun v => decide (v < 0) || decide (maxMoney < v)) = true) "OUT_OF_RANGE" "values"
  stop (maxMoney < values.sum) "OUT_OF_RANGE" "values"
  stop (values.sum < discount) "NEGATIVE_BASE" "discount"
  if discount = 0 then .ok (values.map fun _ => 0) else .ok ((split discount values).map fun s => (s.2 : Int))

theorem numbered_sum : ∀ (values : List Int) (i : Nat), (∀ v ∈ values, 0 ≤ v) →
    (((((values.zipIdx i).map fun x => (x.2, x.1.toNat)).map (·.2)).sum : Nat) : Int) = values.sum := by
  intro values
  induction values with
  | nil => intro i _; rfl
  | cons v rest ih =>
    intro i pos
    simp only [List.zipIdx_cons, List.map_cons, List.sum_cons]
    have := ih (i + 1) fun x m => pos x (List.mem_cons_of_mem _ m)
    have := pos v List.mem_cons_self
    simp only [List.map_map] at *
    omega

/-- When one of them is zero, numbers below `a` add to less than one `a` for each. -/
theorem short_sum (a : Nat) : ∀ l : List Nat, (∀ x ∈ l, x < a) →
    l.sum ≤ l.length * a ∧ (0 ∈ l → l.sum + a ≤ l.length * a) := by
  intro l
  induction l with
  | nil => intro _; simp
  | cons x rest ih =>
    intro small
    obtain ⟨p, q⟩ := ih fun y m => small y (List.mem_cons_of_mem _ m)
    have := small x List.mem_cons_self
    simp only [List.sum_cons, List.length_cons, Nat.add_mul, Nat.one_mul]
    refine ⟨by omega, fun z => ?_⟩
    rcases List.mem_cons.mp z with e | m
    · subst e; omega
    · have := q m; omega

/-- A line without a remainder never gets a spare centavo: there are as many remainders as centavos. -/
theorem a_served_line_has_a_remainder (source : Nat) (lines : List (Nat × Nat))
    (pos : 0 < Money.total (lines.map (·.2))) (s : Money.Share) (h : s ∈
      ((Money.shares source (Money.total (lines.map (·.2))) lines).mergeSort Money.ahead).take
        (Money.leftover source (Money.shares source (Money.total (lines.map (·.2))) lines))) : 0 < s.rem := by
  have fits := Money.leftover_fits source lines pos
  have whole_ := Money.floors_and_remainders source (Money.total (lines.map (·.2))) lines
  generalize hq : Money.shares source (Money.total (lines.map (·.2))) lines = list at h fits whole_
  have rems : (list.map (·.rem)).sum = Money.leftover source list * Money.total (lines.map (·.2)) := by
    simp only [Money.leftover]
    rw [Nat.sub_mul, Nat.mul_comm (list.map (·.floor)).sum]
    omega
  have small : ∀ x ∈ list, x.rem < Money.total (lines.map (·.2)) := by
    intro x m
    rw [← hq] at m
    obtain ⟨l, _, rfl⟩ := List.mem_map.mp m
    exact Nat.mod_lt _ pos
  have size : list.length = lines.length := by rw [← hq]; simp [Money.shares]
  generalize Money.leftover source list = extra at *
  generalize Money.total (lines.map (·.2)) = all at *
  apply Nat.pos_of_ne_zero
  intro zero
  have rest : (((list.mergeSort Money.ahead).drop extra).map (·.rem)).sum = 0 := by
    have : ∀ l : List Money.Share, (∀ x ∈ l, x.rem = 0) → (l.map (·.rem)).sum = 0 := by
      intro l
      induction l with
      | nil => intro _; rfl
      | cons x r ih => intro k; simp [k x List.mem_cons_self, ih fun y m => k y (List.mem_cons_of_mem _ m)]
    refine this _ fun x m => ?_
    have := Money.the_largest_remainder_is_served_first list extra s x h m
    omega
  have two : (list.map (·.rem)).sum = (((list.mergeSort Money.ahead).take extra).map (·.rem)).sum +
      (((list.mergeSort Money.ahead).drop extra).map (·.rem)).sum := by
    rw [← List.sum_append, ← List.map_append, List.take_append_drop, ((List.mergeSort_perm _ _).map _).sum_nat]
  have few := (short_sum all (((list.mergeSort Money.ahead).take extra).map (·.rem)) fun x m => by
    obtain ⟨y, my, rfl⟩ := List.mem_map.mp m
    exact small y (List.mem_mergeSort.mp (List.mem_of_mem_take my))).2 (List.mem_map.mpr ⟨s, h, zero⟩)
  rw [List.length_map, List.length_take, List.length_mergeSort, Nat.min_eq_left (by omega)] at few
  omega

theorem a_share_fits (source : Nat) (lines : List (Nat × Nat)) (pos : 0 < Money.total (lines.map (·.2)))
    (enough : source ≤ Money.total (lines.map (·.2))) (part : Nat × Nat) (h : part ∈ Money.divide source lines) :
    ∃ l ∈ lines, part.1 = l.1 ∧ part.2 ≤ l.2 := by
  have floor (w : Nat) : source * w / Money.total (lines.map (·.2)) ≤ w :=
    Nat.div_le_of_le_mul (Nat.mul_le_mul_right w enough)
  simp only [Money.divide, List.mem_mergeSort, Money.give, List.mem_append, List.mem_map] at h
  rcases h with ⟨s, hs, e⟩ | ⟨s, hs, e⟩
  · have rem := a_served_line_has_a_remainder source lines pos s hs
    have m := List.mem_of_mem_take hs
    simp only [List.mem_mergeSort, Money.shares, List.mem_map] at m
    obtain ⟨l, hl, r⟩ := m
    subst r; subst e
    refine ⟨l, hl, rfl, ?_⟩
    simp only at rem ⊢
    have exact_ := Nat.div_add_mod (source * l.2) (Money.total (lines.map (·.2)))
    have up := Nat.mul_le_mul_right l.2 enough
    apply Nat.lt_of_mul_lt_mul_left (a := Money.total (lines.map (·.2)))
    omega
  · have m := List.mem_of_mem_drop hs
    simp only [List.mem_mergeSort, Money.shares, List.mem_map] at m
    obtain ⟨l, hl, r⟩ := m
    subst r; subst e
    exact ⟨l, hl, rfl, floor _⟩

theorem allocate_ok {discount : Int} {values shares : List Int} (h : allocate discount values = .ok shares) :
    0 ≤ discount ∧ discount ≤ values.sum ∧ (∀ v ∈ values, 0 ≤ v) ∧
      (discount = 0 ∧ shares = values.map (fun _ => 0) ∨
        discount ≠ 0 ∧ shares = (split discount values).map fun s => (s.2 : Int)) := by
  simp only [allocate, bind_ok, passed, stop_ok] at h
  obtain ⟨_, a, b, _, c, d⟩ := h
  refine ⟨by omega, by omega, fun v m => ?_, ?_⟩
  · exact Int.not_lt.mp fun k => b (List.any_eq_true.mpr ⟨v, m, by simp [k]⟩)
  · split at d
    · exact .inl ⟨‹_›, (Except.ok.inj d).symm⟩
    · exact .inr ⟨‹_›, (Except.ok.inj d).symm⟩

/-- The shares of the lines add to the discount: no centavo is created and none is lost. -/
@[rule "B-BR-FIS-158"]
theorem the_shares_add_to_the_discount {discount : Int} {values shares : List Int}
    (h : allocate discount values = .ok shares) : shares.sum = discount := by
  obtain ⟨a, b, pos, z | z⟩ := allocate_ok h
  · obtain ⟨e, s⟩ := z
    subst s; rw [e]; clear b h pos
    induction values with
    | nil => rfl
    | cons v rest ih => simp [ih]
  · obtain ⟨n, s⟩ := z
    have sum := numbered_sum values 0 pos
    have := Money.the_parts_sum_exactly_to_the_amount discount.toNat (numbered values)
      (by simp only [Money.total, numbered]; omega)
    have cast : ∀ l : List (Nat × Nat), (l.map fun s => (s.2 : Int)).sum = (((l.map (·.2)).sum : Nat) : Int) := by
      intro l; induction l with
      | nil => rfl
      | cons x r ih => simp only [List.map_cons, List.sum_cons, ih]; omega
    rw [s, cast, split]; omega

/-- No line gives more than its own value, and a share is never below zero. -/
@[rule "B-BR-FIS-158"]
theorem no_line_gives_more_than_its_value {discount : Int} {values shares : List Int} (n : discount ≠ 0)
    (h : allocate discount values = .ok shares) : shares = (split discount values).map (fun s => (s.2 : Int)) ∧
      ∀ s ∈ split discount values, ∃ v, values[s.1]? = some v ∧ (s.2 : Int) ≤ v := by
  obtain ⟨a, b, pos, z | z⟩ := allocate_ok h
  · exact absurd z.1 n
  refine ⟨z.2, fun s m => ?_⟩
  have sum := numbered_sum values 0 pos
  obtain ⟨l, ml, e, fit⟩ := a_share_fits discount.toNat (numbered values) (by simp only [Money.total, numbered]; omega)
    (by simp only [Money.total, numbered]; omega) s m
  simp only [numbered, List.mem_map] at ml
  obtain ⟨⟨v, i⟩, mv, rfl⟩ := ml
  have at_ := List.mem_zipIdx_iff_getElem?.mp mv
  exact ⟨v, by rw [e]; exact at_, by have := pos v (List.mem_of_getElem? at_); simp only at fit; omega⟩

/-- Each share is the whole part of its proportion or one centavo more, and the spare centavos go to the largest
remainders: a tie goes to the lower line. -/
@[rule "B-BR-FIS-158"]
theorem a_spare_centavo_goes_to_the_largest_remainder (discount : Int) (values : List Int) :
    (∀ s ∈ split discount values, ∃ l ∈ numbered values, s.1 = l.1 ∧
      (s.2 = discount.toNat * l.2 / Money.total ((numbered values).map (·.2)) ∨
        s.2 = discount.toNat * l.2 / Money.total ((numbered values).map (·.2)) + 1)) ∧
    ∀ (extra : Nat) (got not : Money.Share),
      got ∈ ((Money.shares discount.toNat (Money.total ((numbered values).map (·.2))) (numbered values)).mergeSort
        Money.ahead).take extra →
      not ∈ ((Money.shares discount.toNat (Money.total ((numbered values).map (·.2))) (numbered values)).mergeSort
        Money.ahead).drop extra →
      not.rem < got.rem ∨ (got.rem = not.rem ∧ got.order ≤ not.order) :=
  ⟨fun s m => Money.a_part_is_its_floor_or_one_centavo_more _ _ s m,
    fun extra got not => Money.the_largest_remainder_is_served_first _ extra got not⟩

/-! ### The comparison -/

/-- The amounts that a document declares, by tax. -/
abbrev Amounts := List (String × Int)

def of (l : Amounts) (tax : String) : Int := ((l.find? fun a => decide (a.1 = tax)).map (·.2)).getD 0

structure Expected where
  taxes : List String
  /-- The displayed taxes of each line, in the order of `taxes`. -/
  lines : List Amounts
  totals : Amounts
  document : Int

structure Declared where
  lines : List Amounts
  totals : Amounts
  document : Int

structure Difference where
  path : String
  declared : Int
  expected : Int
  tolerated : Bool
  deriving DecidableEq

def outside (v : Int) : Prop := v < 0 ∨ maxMoney < v
instance (v : Int) : Decidable (outside v) := inferInstanceAs (Decidable (_ ∨ _))

/-- Every tax once and only them, with a value inside the limits. -/
def complete (taxes : List String) (l : Amounts) (field : String) : Answer Unit := do
  stop (l.length ≠ taxes.length ∨ taxes.any (fun t => !(l.map (·.1)).contains t) = true) "MISSING_COMPONENT" field
  stop (l.any (fun a => decide (outside a.2)) = true) "OUT_OF_RANGE" field

/-- Every pair of values that is compared: the lines, their declared sum, the totals and the document. -/
def compared (e : Expected) (d : Declared) : List (String × Int × Int) :=
  (d.lines.zip e.lines).zipIdx.flatMap (fun x => e.taxes.map fun t =>
    (s!"lines.{x.2 + 1}.{t}", of x.1.1 t, of x.1.2 t)) ++
  e.taxes.flatMap (fun t => [(s!"sum.{t}", of d.totals t, (d.lines.map (of · t)).sum),
    (s!"totals.{t}", of d.totals t, of e.totals t)]) ++ [("document_total", d.document, e.document)]

def differ (tolerance : Int) (x : String × Int × Int) : Option Difference :=
  if x.2.1 = x.2.2 then none
  else some ⟨x.1, x.2.1, x.2.2, decide (x.2.1 - x.2.2 ≤ tolerance ∧ x.2.2 - x.2.1 ≤ tolerance)⟩

def reconcile (e : Expected) (d : Declared) (tolerance : Int) : Answer (List Difference) := do
  stop (tolerance ≠ 0 ∧ tolerance ≠ 1) "INVALID_INPUT" "tolerance"
  stop (e.lines = [] ∨ d.lines.length ≠ e.lines.length) "MISSING_COMPONENT" "lines"
  stop (outside d.document) "OUT_OF_RANGE" "document_total"
  let _ ← each (fun x => complete e.taxes x.1 s!"lines.{x.2 + 1}") d.lines.zipIdx
  complete e.taxes d.totals "totals"
  .ok ((compared e d).filterMap (differ tolerance))

theorem reconcile_ok {e : Expected} {d : Declared} {tolerance : Int} {l : List Difference}
    (h : reconcile e d tolerance = .ok l) : (tolerance = 0 ∨ tolerance = 1) ∧
      l = (compared e d).filterMap (differ tolerance) := by
  simp only [reconcile, bind_ok, passed, stop_ok, Except.ok.injEq] at h
  obtain ⟨a, _, _, _, _, _, b⟩ := h
  exact ⟨by omega, b.symm⟩

/-- Every pair that is not equal is reported, also when the difference is inside the tolerance: the tolerance only marks
it. A pair that is equal is never reported. -/
@[rule "B-BR-FIS-158"]
theorem every_difference_is_reported {e : Expected} {d : Declared} {tolerance : Int} {l : List Difference}
    (h : reconcile e d tolerance = .ok l) (path : String) (got want : Int) (m : (path, got, want) ∈ compared e d) :
    (got ≠ want → ∃ x ∈ l, x.path = path ∧ x.declared = got ∧ x.expected = want ∧
      (x.tolerated = true ↔ got - want ≤ tolerance ∧ want - got ≤ tolerance)) ∧
    (∀ x ∈ l, x.declared ≠ x.expected ∧ (x.path, x.declared, x.expected) ∈ compared e d) := by
  obtain ⟨_, rfl⟩ := reconcile_ok h
  constructor
  · intro n
    exact ⟨_, List.mem_filterMap.mpr ⟨_, m, by rw [differ, ite_eq_right (by exact n)]⟩, rfl, rfl, rfl, by simp⟩
  · intro x mx
    obtain ⟨y, my, k⟩ := List.mem_filterMap.mp mx
    simp only [differ] at k
    split at k
    · cases k
    · cases k; exact ⟨‹_›, my⟩

/-- The four comparisons are independent: the total of a tax meets the sum of the declared lines and also the expected
total, and the document meets the expected document. None of them balances another. -/
@[rule "B-BR-FIS-158"]
theorem the_comparisons_are_independent (e : Expected) (d : Declared) :
    (∀ t ∈ e.taxes, ("sum." ++ t, of d.totals t, (d.lines.map (of · t)).sum) ∈ compared e d ∧
      ("totals." ++ t, of d.totals t, of e.totals t) ∈ compared e d) ∧
    ("document_total", d.document, e.document) ∈ compared e d := by
  refine ⟨fun t m => ⟨?_, ?_⟩, by simp [compared]⟩ <;>
    simp only [compared, List.mem_append, List.mem_flatMap] <;> exact .inl (.inr ⟨t, m, by simp [toString]⟩)

/-- Only no tolerance or one centavo. -/
@[rule "B-BR-FIS-158"]
theorem a_tolerance_is_at_most_one_centavo {e : Expected} {d : Declared} {tolerance : Int} {l : List Difference}
    (h : reconcile e d tolerance = .ok l) : ∀ x ∈ l, x.tolerated = true →
      x.declared - x.expected ≤ 1 ∧ x.expected - x.declared ≤ 1 := by
  obtain ⟨t, rfl⟩ := reconcile_ok h
  intro x mx ok
  obtain ⟨y, my, k⟩ := List.mem_filterMap.mp mx
  simp only [differ] at k
  split at k
  · cases k
  · cases k; simp only [decide_eq_true_eq] at ok ⊢; omega

/-! ### Cases for the code -/

def allocateCases : Array Json :=
  let lists : List (List Int) := [[], [0], [1], [100], [1, 1, 1], [1, 2, 3], [3, 2, 1], [0, 0, 5], [0, 10, 0, 10],
    [333, 333, 334],
    [7, 11, 13, 17, 19], [1000, 1], [maxMoney], [maxMoney, 1], [maxMoney - 1, 1], [maxMoney + 1], [-1, 5], [5, 5, 5, 5],
    [600000000000, 400000000000], [33333333333, 66666666667, 1]]
  let some_ : List (Int × List Int) := lists.flatMap fun l =>
    ([-1, 0, 1, 2, l.sum / 3, l.sum - 1, l.sum, l.sum + 1, maxMoney, maxMoney + 1] : List Int).map (·, l)
  let long : List (Int × List Int) := [(990, List.replicate 990 1), (17, List.replicate 990 1),
    (17, List.replicate 991 1)]
  (some_.map (fun ((d, l) : Int × List Int) => vector (Json.mkObj [("discount", d), ("values", toJson l)])
    (match allocate d l with
    | .ok s => Json.mkObj [("shares", toJson s), ("refusal", "")]
    | .error e => Json.mkObj [("refusal", e.code ++ " " ++ e.field)])) ++
  long.map fun ((d, l) : Int × List Int) => vector (Json.mkObj [("discount", d), ("values", toJson l)])
    (match allocate d l with
    | .ok s => Json.mkObj [("shares", toJson s), ("refusal", "")]
    | .error e => Json.mkObj [("refusal", e.code ++ " " ++ e.field)])).toArray

def amountsJson (l : Amounts) : Json := Json.arr (l.map fun a => Json.mkObj [("tax", a.1), ("value", a.2)]).toArray

def reconcileCases : Array Json :=
  let taxes := ["CBS", "IBS_STATE"]
  let one : Expected := ⟨taxes, [[("CBS", 90), ("IBS_STATE", 10)]], [("CBS", 90), ("IBS_STATE", 10)], 1000⟩
  let two : Expected := ⟨taxes, [[("CBS", 90), ("IBS_STATE", 10)], [("CBS", 45), ("IBS_STATE", 5)]],
    [("CBS", 135), ("IBS_STATE", 15)], 1500⟩
  let same (e : Expected) : Declared := ⟨e.lines, e.totals, e.document⟩
  let list : List (Expected × Declared) :=
    [(one, same one), (two, same two), (one, same two), (two, same one),
     (⟨taxes, [], [("CBS", 0), ("IBS_STATE", 0)], 0⟩, ⟨[], [], 0⟩)] ++
    ([-1, 0, 88, 89, 90, 91, 92, maxMoney, maxMoney + 1] : List Int).flatMap (fun v =>
      [(one, { same one with lines := [[("IBS_STATE", 10), ("CBS", v)]] }),
       (one, { same one with totals := [("CBS", v), ("IBS_STATE", 10)] }),
        (one, { same one with document := v }), (one, { same one with document := 910 + v }),
        (one, { same one with lines := [[("CBS", v), ("IBS_STATE", 10)]], totals := [("CBS", v),
          ("IBS_STATE", 10)] })]) ++
    -- Two errors that cancel in the sum are both reported.
    [(two, { same two with lines := [[("CBS", 91), ("IBS_STATE", 10)], [("CBS", 44), ("IBS_STATE", 5)]] }),
      (two, { same two with lines := [[("CBS", 91), ("IBS_STATE", 10)], [("CBS", 45), ("IBS_STATE", 5)]] }),
      (one, { same one with lines := [[("CBS", 90)]] }), (one, { same one with lines := [[("CBS", 90), ("CBS", 10)]] }),
      (one, { same one with lines := [[("CBS", 90), ("IBS_STATE", 10), ("IBS_CITY", 0)]] }),
      (one, { same one with totals := [("CBS", 90)] }), (one, { same one with totals := [("CBS", 90), ("CBS", 90)] }),
      (one, { same one with totals := [("CBS", 90), ("IBS_CITY", 10)] }),
      (one, { same one with totals := [("CBS", 90), ("IBS_STATE", -1)] }),
      (two, { same two with lines := [[("CBS", 90), ("IBS_STATE", 10)], [("CBS", 45)]] })]
  (list.flatMap fun (e, d) => ([-1, 0, 1, 2] : List Int).map fun (tolerance : Int) =>
    vector (Json.mkObj [("taxes", toJson e.taxes), ("lines", Json.arr (e.lines.map amountsJson).toArray),
        ("totals", amountsJson e.totals), ("document", e.document),
        ("declared", Json.mkObj [("lines", Json.arr (d.lines.map amountsJson).toArray),
          ("totals", amountsJson d.totals),
          ("document", d.document)]), ("tolerance", tolerance)])
      (match reconcile e d tolerance with
        | .error x => Json.mkObj [("refusal", x.code ++ " " ++ x.field)]
        | .ok l => Json.mkObj ([("refusal", Json.str "")] ++ if l = [] then []
          else [("differences", Json.arr (l.map fun x =>
            Json.mkObj [("path", x.path), ("declared", x.declared), ("expected", x.expected),
              ("tolerated", x.tolerated)]).toArray)]))).toArray

def vectors : List Vectors := [⟨"fis3/allocate", ["B-BR-FIS-158"], allocateCases⟩,
  ⟨"fis3/reconcile", ["B-BR-FIS-158"], reconcileCases⟩]

end Abastevo.Fis3Allocate

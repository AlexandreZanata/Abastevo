import Abastevo.Rules.Fis3Table

/-! B-BR-FIS-156: the single payment of small companies (`docs/enterprise/fiscal/tax-calculation.md`,
`internal/modules/fiscalissuance/domain/tax/{simples,table}.go`). -/

namespace Abastevo.Fis3Simples

open Lean Fis3Number Fis3Table

structure Share where
  tax : String
  rate : Int
  deriving DecidableEq

structure Band where
  annex : String := "III"
  since : Nat := 20260101
  until_ : Nat := 20261231
  above : Int
  upTo : Int
  rate : Int
  deduct : Int
  shares : List Share
  /-- The shares of the part above the limit of the service tax. -/
  excess : List Share := []
  deriving DecidableEq

structure Facts where
  date : Nat
  annex : String
  trailing : Int
  revenue : Int
  rounding : String

structure Result where
  numerator : Int
  effective : Int
  total : Int
  capped : Bool
  shares : List (String × Int)

/-! ### A band -/

def taxes : List String := ["IRPJ", "CSLL", "COFINS", "PIS_PASEP", "CPP", "ICMS", "ISS"]

def wholeShares (l : List Share) : Bool :=
  l.all (fun s => taxes.contains s.tax && decide (0 < s.rate) && decide (s.rate ≤ whole)) &&
    decide (l.map (·.tax)).Nodup && decide ((l.map (·.rate)).sum = whole)

def Band.valid (b : Band) : Bool :=
  label b.annex 10 && validDate b.since && validDate b.until_ && decide (b.since ≤ b.until_) &&
    decide (0 ≤ b.above ∧ b.above ≤ maxMoney) && decide (0 ≤ b.upTo ∧ b.upTo ≤ maxMoney) && decide (b.above < b.upTo) &&
    decide (0 < b.rate ∧ b.rate ≤ whole) && decide (0 ≤ b.deduct ∧ b.deduct ≤ maxMoney) && wholeShares b.shares &&
    (decide (b.excess = []) || (wholeShares b.excess && b.excess.all (fun s => decide (s.tax ≠ "ISS")) &&
      b.shares.all (fun s => decide (s.tax = "ISS") || (b.excess.map (·.tax)).contains s.tax) &&
      decide (b.excess.length + 1 = b.shares.length)))

def Band.overlaps (a b : Band) : Bool :=
  decide (a.annex = b.annex) && decide (a.since ≤ b.until_) && decide (b.since ≤ a.until_) &&
    decide (a.above < b.upTo) && decide (b.above < a.upTo)

def build (before : List Band) : List Band → Answer (List Band)
  | [] => .ok before
  | b :: rest => do
    stop (b.valid = false) "INVALID_INPUT" "band"
    stop (before.any (Band.overlaps b) = true) "OVERLAPPING_VALIDITY" "band"
    build (before ++ [b]) rest

/-! ### The payment -/

def fivePercent : Int := 5000000

def Band.holds (b : Band) (f : Facts) : Bool :=
  decide (b.annex = f.annex) && decide (b.since ≤ f.date) && decide (f.date ≤ b.until_) &&
    decide (b.above < f.trailing) &&
    decide (f.trailing ≤ b.upTo)

def find (bands : List Band) (f : Facts) : Answer Band := match bands.find? (·.holds f) with
  | some b => .ok b
  | none => refuse "NO_BAND" "trailing"

/-- The first of the largest shares. -/
def top (first : Share) : List Share → Share
  | [] => first
  | s :: rest => top (if first.rate < s.rate then s else first) rest

/-- The service tax is above 5% of the revenue: compared exactly, before any rounding. -/
def caps (numerator trailing : Int) (shares : List Share) : Bool :=
  shares.any fun s => decide (s.tax = "ISS") && decide (trailing * whole * fivePercent < numerator * s.rate)

def rateOf (l : List Share) (tax : String) : Int := ((l.find? fun s => decide (s.tax = tax)).map (·.rate)).getD 0

/-- The rounded part of a tax that does not take the difference. -/
def part (f : Facts) (capped : Bool) (numerator : Int) (list : List Share) (last : String) (own : Share) :
    Answer (String × Int) :=
  if own.tax = last then .ok (own.tax, 0)
  else do
    let v ← number_ ("share." ++ own.tax) maxMoney
      (if capped && decide (own.tax = "ISS") then divide (f.revenue * fivePercent) whole (named f.rounding)
       else divide (f.revenue * numerator * rateOf list own.tax) (f.trailing * whole * whole) (named f.rounding))
    .ok (own.tax, v)

def settle (last : String) (value : Int) (l : List (String × Int)) : List (String × Int) :=
  l.map fun x => if x.1 = last then (x.1, value) else x

def pay (f : Facts) (b : Band) : Answer Result := do
  stop (4611686018427387904 < b.deduct * whole) "OUT_OF_RANGE" "effective.deduction"
  let numerator := f.trailing * b.rate - b.deduct * whole
  stop (numerator ≤ 0) "NEGATIVE_BASE" "effective.numerator"
  let effective ← number_ "effective" whole (divide numerator f.trailing (named f.rounding))
  let total ← number_ "total" maxMoney (divide (f.revenue * numerator) (f.trailing * whole) (named f.rounding))
  let capped := caps numerator f.trailing b.shares
  stop (capped = true ∧ b.excess = []) "NO_RATE" "iss_excess"
  let list := if capped then b.excess else b.shares
  let last := (top (list.headD ⟨"", 0⟩) list).tax
  let parts ← each (part f capped (if capped then numerator - f.trailing * fivePercent
    else numerator) list last) b.shares
  let rest ← bounded (total - (parts.map (·.2)).sum) "NEGATIVE_BASE" ("share." ++ last)
  .ok ⟨numerator, effective, total, capped, settle last rest parts⟩

def calculate (bands : List Band) (f : Facts) : Answer Result := do
  checkDate f.date
  stop (allowed (named f.rounding) = false) "INVALID_INPUT" "rounding"
  stop (f.trailing < 0 ∨ maxMoney < f.trailing ∨ f.revenue < 0 ∨ maxMoney < f.revenue) "OUT_OF_RANGE" "revenue"
  stop (f.trailing = 0) "START_OF_ACTIVITY" "trailing"
  stop (360000000 < f.trailing) "ABOVE_SUBLIMIT" "trailing"
  let b ← find bands f
  pay f b

/-! ### Proofs -/

theorem build_valid {l : List Band} : ∀ {before table : List Band}, build before l = .ok table →
    (∀ b ∈ before, b.valid = true) → ∀ b ∈ table, b.valid = true := by
  induction l with
  | nil => intro before table h good; cases h; exact good
  | cons x rest ih =>
    intro before table h good
    simp only [build, bind_ok, passed, stop_ok] at h
    refine ih h.2.2 fun b m => ?_
    rcases List.mem_append.mp m with m | m
    · exact good b m
    · rw [List.mem_singleton] at m; subst m; simpa using h.1

theorem calculate_ok {bands : List Band} {f : Facts} {r : Result} (h : calculate bands f = .ok r) :
    0 < f.trailing ∧ f.trailing ≤ 360000000 ∧ ∃ b ∈ bands, b.holds f = true ∧ pay f b = .ok r := by
  simp only [calculate, bind_ok, passed, stop_ok] at h
  obtain ⟨_, _, range, zero, limit, b, hb, hp⟩ := h
  simp only [not_or, Int.not_lt] at range
  refine ⟨by omega, by omega, b, ?_⟩
  simp only [find, refuse] at hb
  split at hb
  · rename_i e; cases hb; exact ⟨List.mem_of_find?_eq_some e, List.find?_some (p := fun b : Band => b.holds f) e, hp⟩
  · cases hb

/-- The start of the activity, a revenue above the limit of the State and a revenue without a band have no answer: a
number means that one band of this annex and this day covers the revenue. -/
@[rule "B-BR-FIS-156"]
theorem a_payment_needs_a_band_of_the_annex_and_the_day {bands : List Band} {f : Facts} {r : Result}
    (h : calculate bands f = .ok r) : 0 < f.trailing ∧ f.trailing ≤ 360000000 ∧ ∃ b ∈ bands, b.annex = f.annex ∧
      b.since ≤ f.date ∧ f.date ≤ b.until_ ∧ b.above < f.trailing ∧ f.trailing ≤ b.upTo := by
  obtain ⟨a, b, x, m, k, _⟩ := calculate_ok h
  simp only [Band.holds, Bool.and_eq_true, decide_eq_true_eq] at k
  exact ⟨a, b, x, m, k.1.1.1.1, k.1.1.1.2, k.1.1.2, k.1.2, k.2⟩

theorem pay_ok {f : Facts} {b : Band} {r : Result} (h : pay f b = .ok r) :
    r.numerator = f.trailing * b.rate - b.deduct * whole ∧ 0 < r.numerator ∧
      divide (f.revenue * r.numerator) (f.trailing * whole) (named f.rounding) = .ok r.total ∧
      r.capped = caps r.numerator f.trailing b.shares ∧ (r.capped = true → b.excess ≠ []) ∧
      ∃ list last parts rest, list = (if r.capped then b.excess else b.shares) ∧
        last = (top (list.headD ⟨"", 0⟩) list).tax ∧
        each (part f r.capped (if r.capped then r.numerator - f.trailing * fivePercent
          else r.numerator) list last) b.shares =
          .ok parts ∧ rest = r.total - (parts.map (·.2)).sum ∧ r.shares = settle last rest parts := by
  simp only [pay, bind_ok, passed, stop_ok, Except.ok.injEq] at h
  obtain ⟨_, pos, effective, _, total, ht, excess, parts, hp, rest, hr, rfl⟩ := h
  exact ⟨rfl, by simp only; omega, (number_ok ht).1, rfl, fun c e => excess ⟨c, e⟩, _, _, parts, rest, rfl, rfl, hp,
    (bounded_ok hr).1, rfl⟩

/-- The payment is the revenue of the month times the exact fraction `(RBT12 × rate − deduction) / RBT12`, rounded once:
the fraction itself is never rounded before. -/
@[rule "B-BR-FIS-156"]
theorem the_total_comes_from_the_exact_fraction {bands : List Band} {f : Facts} {r : Result}
    (h : calculate bands f = .ok r) : ∃ b ∈ bands, b.holds f = true ∧ 0 < f.trailing * b.rate - b.deduct * whole ∧
      divide (f.revenue * (f.trailing * b.rate - b.deduct * whole)) (f.trailing * whole) (named f.rounding) =
        .ok r.total := by
  obtain ⟨_, _, b, m, k, p⟩ := calculate_ok h
  obtain ⟨n, pos, t, _⟩ := pay_ok p
  exact ⟨b, m, k, n ▸ pos, n ▸ t⟩

theorem top_mem (l : List Share) : ∀ first, top first l = first ∨ top first l ∈ l := by
  induction l with
  | nil => intro first; exact .inl rfl
  | cons s rest ih =>
    intro first
    simp only [top]
    rcases ih (if first.rate < s.rate then s else first) with e | m
    · rw [e]; split
      · exact .inr List.mem_cons_self
      · exact .inl rfl
    · exact .inr (List.mem_cons_of_mem _ m)

theorem top_max (l : List Share) : ∀ first, first.rate ≤ (top first l).rate ∧ ∀ s ∈ l, s.rate ≤ (top first l).rate := by
  induction l with
  | nil => intro first; exact ⟨Int.le_refl _, by simp⟩
  | cons s rest ih =>
    intro first
    simp only [top]
    obtain ⟨a, b⟩ := ih (if first.rate < s.rate then s else first)
    refine ⟨?_, fun x m => ?_⟩
    · split at a <;> split <;> omega
    · rcases List.mem_cons.mp m with rfl | m
      · split at a <;> split <;> omega
      · exact b x m

theorem parts_taxes {f : Facts} {capped : Bool} {n : Int} {list : List Share} {last : String} :
    ∀ {shares : List Share} {parts : List (String × Int)}, each (part f capped n list last) shares = .ok parts →
      parts.map (·.1) = shares.map (·.tax) ∧ ∀ x ∈ parts, x.1 = last → x.2 = 0 := by
  intro shares
  induction shares with
  | nil => intro parts h; cases h; exact ⟨rfl, by simp⟩
  | cons s rest ih =>
    intro parts h
    simp only [each, bind_ok, Except.ok.injEq] at h
    obtain ⟨x, hx, more, hm, rfl⟩ := h
    obtain ⟨a, b⟩ := ih hm
    have own : x.1 = s.tax ∧ (x.1 = last → x.2 = 0) := by
      simp only [part] at hx
      split at hx
      · cases hx; exact ⟨rfl, fun _ => rfl⟩
      · rename_i other
        simp only [bind_ok, Except.ok.injEq] at hx
        obtain ⟨v, _, rfl⟩ := hx
        exact ⟨rfl, fun e => absurd e other⟩
    refine ⟨by simp [a, own.1], fun y m => ?_⟩
    rcases List.mem_cons.mp m with rfl | m
    · exact own.2
    · exact b y m

theorem settle_adds (last : String) (value : Int) : ∀ l : List (String × Int), (l.map (·.1)).Nodup →
    (∀ x ∈ l, x.1 = last → x.2 = 0) →
    ((settle last value l).map (·.2)).sum = (l.map (·.2)).sum + (if last ∈ l.map (·.1) then value else 0) := by
  intro l
  induction l with
  | nil => simp [settle]
  | cons x rest ih =>
    intro once zero
    simp only [List.map_cons, List.nodup_cons] at once
    have next := ih once.2 fun y m => zero y (List.mem_cons_of_mem _ m)
    simp only [settle, List.map_cons, List.sum_cons, List.mem_cons] at next ⊢
    by_cases e : x.1 = last
    · have z := zero x List.mem_cons_self e
      have no : last ∉ rest.map (·.1) := by rw [← e]; exact once.1
      simp only [e, no, ite_true, ite_false, true_or] at next ⊢
      omega
    · simp only [e, ite_false, show ¬(last = x.1) from fun y => e y.symm, false_or] at next ⊢
      omega

/-- As many taxes without a repetition, all of them in the other list: the lists have the same taxes. -/
theorem same_taxes : ∀ {a b : List String}, a.Nodup → a ⊆ b → b.length ≤ a.length → b ⊆ a := by
  intro a
  induction a with
  | nil => intro b _ _ n x m; have := List.length_pos_of_mem m; simp at n; subst n; simp at m
  | cons x rest ih =>
    intro b once sub n y m
    rw [List.nodup_cons] at once
    have mx : x ∈ b := sub List.mem_cons_self
    by_cases e : y = x
    · rw [e]; exact List.mem_cons_self
    · refine List.mem_cons_of_mem _ (ih (b := b.erase x) once.2 (fun z mz => ?_) ?_ ((List.mem_erase_of_ne e).mpr m))
      · exact (List.mem_erase_of_ne (fun h => once.1 (by rw [← h]; exact mz))).mpr (sub (List.mem_cons_of_mem _ mz))
      · rw [List.length_erase_of_mem mx]; simp only [List.length_cons] at n; omega

theorem last_is_a_tax {b : Band} (valid : b.valid = true) {capped : Bool} (iss : capped = true → "ISS" ∈ b.shares.map
    (·.tax))
    (some_ : capped = true → b.excess ≠ []) :
    let list := if capped then b.excess else b.shares
    (top (list.headD ⟨"", 0⟩) list).tax ∈ b.shares.map (·.tax) ∧ (b.shares.map (·.tax)).Nodup := by
  simp only [Band.valid, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at valid
  obtain ⟨⟨_, own⟩, extra⟩ := valid
  have once (l : List Share) (h : wholeShares l = true) : (l.map (·.tax)).Nodup ∧ l ≠ [] := by
    simp only [wholeShares, Bool.and_eq_true, decide_eq_true_eq] at h
    refine ⟨h.1.2, fun e => ?_⟩
    subst e; exact absurd h.2 (by decide)
  have among (l : List Share) (h : l ≠ []) : (top (l.headD ⟨"", 0⟩) l).tax ∈ l.map (·.tax) := by
    cases l with
    | nil => exact absurd rfl h
    | cons s rest =>
      rcases top_mem (s :: rest) s with e | m
      · simp only [List.headD_cons, e, List.map_cons]; exact List.mem_cons_self
      · exact List.mem_map_of_mem m
  refine ⟨?_, (once _ own).1⟩
  cases capped with
  | false => exact among _ (once _ own).2
  | true =>
    rcases extra with e | ⟨⟨⟨w, noIss⟩, all⟩, size⟩
    · exact absurd e (some_ rfl)
    · have inside := among b.excess (some_ rfl)
      -- The excess has every other tax of the band and one tax less, so it has no tax of its own.
      have sub : (b.excess.map (·.tax)) ⊆ (b.shares.map (·.tax)).erase "ISS" := by
        apply same_taxes ((once _ own).1.erase _)
        · intro x m
          have m' := (once _ own).1.mem_erase_iff.mp m
          obtain ⟨s, ms, rfl⟩ := List.mem_map.mp m'.2
          have := List.all_eq_true.mp all s ms
          simpa [m'.1] using this
        · rw [List.length_erase_of_mem (iss rfl)]; simp only [List.length_map]; omega
      exact List.mem_of_mem_erase (sub inside)

/-- The parts of the taxes are the payment, to the centavo. -/
@[rule "B-BR-FIS-156"]
theorem the_shares_add_to_the_total {l bands : List Band} (built : build [] l = .ok bands) {f : Facts} {r : Result}
    (h : calculate bands f = .ok r) : (r.shares.map (·.2)).sum = r.total := by
  obtain ⟨_, _, b, m, _, p⟩ := calculate_ok h
  obtain ⟨_, _, _, cap, excess, list, last, parts, rest, rfl, rfl, hp, hr, hs⟩ := pay_ok p
  have valid := build_valid built (by simp) b m
  obtain ⟨names, zero⟩ := parts_taxes hp
  have iss : r.capped = true → "ISS" ∈ b.shares.map (·.tax) := by
    intro c
    rw [cap, caps, List.any_eq_true] at c
    obtain ⟨s, ms, e⟩ := c
    simp only [Bool.and_eq_true, decide_eq_true_eq] at e
    exact List.mem_map.mpr ⟨s, ms, e.1⟩
  obtain ⟨inside, once⟩ := last_is_a_tax valid iss excess
  rw [hs, settle_adds _ _ _ (names ▸ once) zero, ite_eq_left (names ▸ inside), hr]
  omega

/-- Only one tax takes the centavos of the difference, the one of the largest share. Every other tax has the rounding of
its own share, and none of them depends on the others. -/
@[rule "B-BR-FIS-156"]
theorem only_the_largest_share_takes_the_difference {f : Facts} {b : Band} {r : Result} (h : pay f b = .ok r) :
    ∃ last list, list = (if r.capped then b.excess else b.shares) ∧
      (∀ s ∈ list, s.rate ≤ (top (list.headD ⟨"", 0⟩) list).rate) ∧ last = (top (list.headD ⟨"", 0⟩) list).tax ∧
      ∀ x ∈ r.shares, x.1 ≠ last → ∃ s ∈ b.shares, x.1 = s.tax ∧
        (if r.capped && decide (s.tax = "ISS") then divide (f.revenue * fivePercent) whole (named f.rounding)
         else divide (f.revenue * (if r.capped then r.numerator - f.trailing * fivePercent else r.numerator) *
          rateOf list s.tax) (f.trailing * whole * whole) (named f.rounding)) = .ok x.2 := by
  obtain ⟨_, _, _, _, _, list, last, parts, rest, hl, ht, hp, _, hs⟩ := pay_ok h
  refine ⟨last, list, hl, (top_max list _).2, ht, fun x m other => ?_⟩
  rw [hs] at m
  obtain ⟨y, my, e⟩ := List.mem_map.mp m
  by_cases z : y.1 = last
  · rw [ite_eq_left z] at e; subst e; exact absurd z other
  · rw [ite_eq_right z] at e; subst e
    obtain ⟨s, ms, k⟩ := each_mem hp y my
    simp only [part] at k
    split at k
    · rename_i q; cases k; exact absurd q z
    · simp only [bind_ok, Except.ok.injEq] at k
      obtain ⟨v, hv, rfl⟩ := k
      exact ⟨s, ms, rfl, (number_ok hv).1⟩

/-- The service tax is cut exactly when its part of the fraction is above 5%, and then it is 5% of the revenue. -/
@[rule "B-BR-FIS-156"]
theorem the_service_tax_stops_at_five_percent {f : Facts} {b : Band} {r : Result} (valid : b.valid = true)
    (h : pay f b = .ok r) :
    (r.capped = true ↔ ∃ s ∈ b.shares, s.tax = "ISS" ∧ f.trailing * whole * fivePercent < r.numerator * s.rate) ∧
      (r.capped = true → ∀ x ∈ r.shares, x.1 = "ISS" →
        divide (f.revenue * fivePercent) whole (named f.rounding) = .ok x.2) := by
  obtain ⟨_, _, _, cap, excess, _⟩ := pay_ok h
  constructor
  · rw [cap]; simp [caps, List.any_eq_true]
  · intro c x m e
    obtain ⟨last, list, hl, _, ht, all⟩ := only_the_largest_share_takes_the_difference h
    have other : last ≠ "ISS" := by
      simp only [Band.valid, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at valid
      rcases valid.2 with n | ⟨⟨⟨_, no⟩, _⟩, _⟩
      · exact absurd n (excess c)
      · rw [c, ite_eq_left rfl] at hl
        subst hl
        rw [ht]
        intro bad
        cases k : b.excess with
        | nil => exact excess c k
        | cons s rest =>
          rw [k] at bad no
          rcases top_mem (s :: rest) s with q | q
          · simp only [List.headD_cons, q] at bad
            exact absurd bad (by simpa using List.all_eq_true.mp no s List.mem_cons_self)
          · simp only [List.headD_cons] at bad
            exact absurd bad (by simpa using List.all_eq_true.mp no _ q)
    obtain ⟨s, _, t, v⟩ := all x m (fun q => other (q ▸ e))
    rw [ite_eq_left (by simp [c, ← t, e])] at v
    exact v

/-! ### Cases for the code -/

def sharesJson (l : List Share) : Json := Json.arr
  (l.map fun s => Json.mkObj [("tax", s.tax), ("rate", s.rate)]).toArray

def Band.json (b : Band) : Json := Json.mkObj [("annex", b.annex), ("from", b.since), ("until", b.until_),
  ("above", b.above), ("up_to", b.upTo), ("rate", b.rate), ("deduct", b.deduct), ("shares", sharesJson b.shares),
  ("excess", sharesJson b.excess)]

def bandsJson (l : List Band) : Json := Json.arr (l.map Band.json).toArray

/-- Synthetic bands: the numbers are not the ones of the law. -/
def serviceShares : List Share := [⟨"IRPJ", 4000000⟩, ⟨"CSLL", 3500000⟩, ⟨"COFINS", 12820000⟩, ⟨"PIS_PASEP", 2780000⟩,
  ⟨"CPP", 43400000⟩, ⟨"ISS", 33500000⟩]
def otherShares : List Share := [⟨"CPP", 65260000⟩, ⟨"IRPJ", 6020000⟩, ⟨"CSLL", 5260000⟩, ⟨"COFINS", 19280000⟩,
  ⟨"PIS_PASEP", 4180000⟩]
def halves : List Share := [⟨"IRPJ", 50000000⟩, ⟨"ISS", 50000000⟩]

def bands : List Band :=
  [⟨"III", 20260101, 20261231, 0, 18000000, 6000000, 0, serviceShares, []⟩,
    ⟨"III", 20260101, 20261231, 18000000, 36000000, 11200000, 936000, serviceShares, otherShares⟩,
    ⟨"III", 20260101, 20261231, 36000000, 360000000, 21000000, 12564000, serviceShares, otherShares⟩,
    ⟨"IV", 20260101, 20261231, 0, 100000, 10000000, 0, halves, [⟨"IRPJ", 100000000⟩]⟩,
    ⟨"IV", 20260101, 20261231, 100000, 200000, 12000000, 0, halves, []⟩,
    ⟨"IV", 20260101, 20261231, 200000, 300000, 1000000, 2000, halves, []⟩,
    ⟨"IV", 20260101, 20261231, 300000, 400000, 1000000, 50000000000, halves, []⟩,
    ⟨"IV", 20260101, 20261231, 400000, 1000000000, 50000000, 0, halves, [⟨"IRPJ", 100000000⟩]⟩,
    ⟨"V", 20260101, 20261231, 0, 100, 10000000, 0, ["IRPJ", "CSLL", "COFINS", "PIS_PASEP", "CPP"].map (⟨·, 20000000⟩),
     []⟩]

def facts : List Facts :=
  (["III"].flatMap fun annex => ([1, 17999999, 18000000, 18000001, 20000000, 30000000, 36000000, 36000001, 100000000,
      359999999, 360000000, 360000001] : List Int).flatMap fun trailing =>
        ([0, 1, 7, 99, 12345, 1000000] : List Int).flatMap
      fun revenue => ["HALF_UP", "DOWN"].map fun mode => (⟨20260615, annex, trailing, revenue, mode⟩ : Facts)) ++
  (([100000, 100001, 200000, 200001, 250000, 300001, 400001] : List Int).flatMap fun trailing =>
    ([0, 1, 3, 1001, 99999] : List Int).flatMap fun revenue => ["HALF_UP", "HALF_EVEN", "DOWN"].map fun mode =>
      ⟨20261231, "IV", trailing, revenue, mode⟩) ++
  -- Five equal shares of half a centavo: the four that round up pass the total, and the payment is refused.
  (([24, 25, 35, 100] : List Int).map fun revenue => ⟨20260615, "V", 100, revenue, "HALF_UP"⟩) ++
  [⟨20260615, "III", 0, 100, "HALF_UP"⟩, ⟨20260615, "III", -1, 100, "HALF_UP"⟩, ⟨20260615, "III", 1, -1, "HALF_UP"⟩,
    ⟨20260615, "III", maxMoney + 1, 1, "HALF_UP"⟩, ⟨20260615, "III", 1, maxMoney + 1, "HALF_UP"⟩,
    ⟨20260615, "III", 1, maxMoney, "HALF_UP"⟩, ⟨20260615, "III", maxMoney, 1, "HALF_UP"⟩,
    ⟨20260615, "I", 1, 1, "HALF_UP"⟩,
    ⟨20260615, "III", 1, 1, ""⟩, ⟨20260615, "III", 1, 1, "EXACT"⟩, ⟨20251231, "III", 1, 1, "HALF_UP"⟩,
    ⟨20270101, "III", 1, 1, "HALF_UP"⟩, ⟨20260101, "III", 1, 1, "HALF_UP"⟩]

def answered (a : Answer Result) : Json := match a with
  | .error e => Json.mkObj [("refusal", e.code ++ " " ++ e.field)]
  | .ok r => Json.mkObj [("refusal", ""), ("numerator", r.numerator), ("effective", r.effective), ("total", r.total),
      ("capped", r.capped), ("shares", Json.arr (r.shares.map fun s => Json.mkObj [("tax", s.1),
        ("amount", s.2)]).toArray)]

def simplesCases : Array Json :=
  #[vector (Json.mkObj [("bands", bandsJson bands), ("facts", Json.arr (facts.map fun f => Json.mkObj [("date", f.date),
      ("annex", f.annex), ("trailing", f.trailing), ("revenue", f.revenue), ("rounding", f.rounding)]).toArray)])
    (Json.arr (facts.map fun f => answered (calculate bands f)).toArray)]

def bandCases : Array Json :=
  let one : Band := ⟨"III", 20260101, 20261231, 100, 200, 6000000, 5, serviceShares, otherShares⟩
  let lists : List (List Band) :=
    [[one], [{ one with annex := "" }], [{ one with annex := String.ofList (List.replicate 11 'I') }],
      [{ one with since := 20270101 }], [{ one with until_ := 20260230 }], [{ one with above := -1 }],
      [{ one with above := 199 }], [{ one with above := 200 }], [{ one with upTo := maxMoney + 1 }],
      [{ one with upTo := maxMoney }], [{ one with rate := 0 }], [{ one with rate := 1 }], [{ one with rate := whole }],
      [{ one with rate := whole + 1 }], [{ one with deduct := -1 }], [{ one with deduct := maxMoney + 1 }],
      [{ one with shares := [] }], [{ one with shares := halves, excess := [] }], [{ one with shares := halves }],
      [{ one with shares := halves, excess := [⟨"IRPJ", 100000000⟩] }],
      [{ one with shares := halves, excess := [⟨"ISS", 100000000⟩] }],
      [{ one with shares := halves, excess := [⟨"CSLL", 100000000⟩] }],
      [{ one with shares := [⟨"IRPJ", 50000000⟩, ⟨"ISS", 49999999⟩], excess := [] }],
      [{ one with shares := [⟨"IRPJ", 50000000⟩, ⟨"IRPJ", 50000000⟩], excess := [] }],
      [{ one with shares := [⟨"IRPJ", 100000000⟩, ⟨"ISS", 0⟩], excess := [] }],
      [{ one with shares := [⟨"IRPJ", 100000001⟩, ⟨"ISS", -1⟩], excess := [] }],
      [{ one with shares := [⟨"CBS", 100000000⟩], excess := [] }], [{ one with shares := [⟨"IRPJ", 100000000⟩] }],
      [one, one], [one, { one with above := 200, upTo := 300 }], [one, { one with above := 199, upTo := 300 }],
      [one, { one with above := 0, upTo := 100 }], [one, { one with above := 0, upTo := 101 }],
      [one, { one with annex := "I" }], [one, { one with since := 20261231, until_ := 20271231 }],
      [one, { one with since := 20270101, until_ := 20271231 }]]
  (lists.map fun l => vector (Json.mkObj [("bands", bandsJson l)]) (Json.str (match build [] l with
    | .ok _ => ""
    | .error e => e.code ++ " " ++ e.field))).toArray

def vectors : List Vectors :=
  [⟨"fis3/simples", ["B-BR-FIS-156"], simplesCases⟩, ⟨"fis3/simples-band", ["B-BR-FIS-151", "B-BR-FIS-156"], bandCases⟩]

end Abastevo.Fis3Simples

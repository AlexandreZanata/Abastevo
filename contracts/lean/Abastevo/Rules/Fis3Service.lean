import Abastevo.Rules.Fis3Operation

/-! B-BR-FIS-157: the service tax and the net value of a service (`docs/enterprise/fiscal/tax-calculation.md`,
`internal/modules/fiscalissuance/domain/tax/service.go`). The bounds of the rate of a city are in `Fis3Table`. -/

namespace Abastevo.Fis3Service

open Lean Fis3Number Fis3Table Fis3Operation

/-- An amount or a percentage, never both. -/
structure Adjustment where
  amount : Int := 0
  percent : Int := 0
  deriving DecidableEq

def Adjustment.present (a : Adjustment) : Bool := decide (a.amount ≠ 0) || decide (a.percent ≠ 0)

structure Service where
  date : Nat := 20260601
  regime : String := "ORDINARY"
  incidence : String := "9999999"
  code : String := "010101"
  price : Int := 100000
  discount : Int := 0
  conditional : Int := 0
  deduction : Adjustment := {}
  benefit : Adjustment := {}
  party : String := "PROVIDER"
  pis : Int := 0
  cofins : Int := 0
  /-- CP, IRRF, CSLL, PIS and Cofins that the customer withholds, in this order. -/
  withheld : List Int := [0, 0, 0, 0, 0]
  adjustment : Int := 0
  duties : String := "MET"
  rounding : String := "HALF_UP"

structure Answered where
  deduction : Int
  benefit : Int
  base : Int
  rate : Int
  iss : Int
  withheld : Int
  net : Int
  taxes : Result
  document : Int
  charged : Int

def adjust (field : String) (base : Int) (a : Adjustment) (mode : Mode) : Answer Int :=
  if a.percent ≠ 0 then number_ field maxMoney (divide (base * a.percent) whole mode)
  else bounded a.amount "INVALID_INPUT" field

def Service.amounts (s : Service) : List Int :=
  [s.price, s.discount, s.conditional, s.deduction.amount, s.benefit.amount, s.pis, s.cofins, s.adjustment] ++
    s.withheld

/-- The contributions of the service, its own and the withheld ones. -/
def Service.contributions (s : Service) : Int := s.pis + s.cofins + s.withheld.getD 3 0 + s.withheld.getD 4 0

/-- What the row of the city permits. -/
def permits (row : Row) (s : Service) : Answer Unit := do
  stop (s.deduction.present = true ∧ row.deduction = false) "NOT_PERMITTED" "deduction"
  stop (s.benefit.present = true ∧ row.benefit = false) "NOT_PERMITTED" "benefit"
  stop (s.party = "CUSTOMER" ∧ row.withholding = false) "NOT_PERMITTED" "withholding"
  stop (20290101 ≤ s.date ∧ (s.deduction.present = true ∨ s.benefit.present = true)) "UNSUPPORTED_DATE"
    "service.adjustment"

/-- The base, the rate and the tax of the city. -/
structure City where
  deduction : Int
  benefit : Int
  base : Int
  rate : Int
  iss : Int

def city (row : Row) (s : Service) : Answer City := do
  let discounted ← bounded (s.price - s.discount) "NEGATIVE_BASE" "discounted"
  let deduction ← adjust "deduction" discounted s.deduction (named s.rounding)
  let remaining ← bounded (discounted - deduction) "NEGATIVE_BASE" "deducted"
  let benefit ← adjust "benefit" remaining s.benefit (named s.rounding)
  let base ← bounded (remaining - benefit) "NEGATIVE_BASE" "iss.base"
  let rate ← scaled row s.date
  let iss ← number_ "iss" maxMoney (divide (base * rate) whole (named s.rounding))
  stop (row.exempt = false ∧ (s.deduction.present = true ∨ s.benefit.present = true) ∧
    base * rate < s.price * (2 * onePercent)) "BELOW_ISS_FLOOR" "iss"
  .ok ⟨deduction, benefit, base, rate, iss⟩

/-- The federal and state taxes of the same service: the tax of the city leaves their base. -/
def asOperation (s : Service) (iss : Int) : Operation :=
  let line : Line :=
    { price := s.price, discount := s.discount, adjustment := s.adjustment, iss := iss, pis := s.pis,
      cofins := s.cofins }
  ⟨s.date, "99", "9999999", s.regime, s.duties, s.rounding, [line]⟩

def calculate (t : Table) (s : Service) : Answer Answered := do
  checkDate s.date
  stop (digits s.incidence 7 = false ∨ digits s.code 6 = false) "INVALID_INPUT" "service"
  stop (allowed (named s.rounding) = false) "INVALID_INPUT" "rounding"
  stop (s.regime ≠ "ORDINARY") "UNSUPPORTED_REGIME" "regime"
  stop (s.party ≠ "PROVIDER" ∧ s.party ≠ "CUSTOMER") "INVALID_INPUT" "iss_party"
  stop (s.amounts.any (fun a => decide (a < 0) || decide (maxMoney < a)) = true) "OUT_OF_RANGE" "service.amount"
  stop ([s.deduction, s.benefit].any (fun a => decide (a.percent < 0) || decide (whole < a.percent) ||
    (decide (a.amount ≠ 0) && decide (a.percent ≠ 0))) = true) "INVALID_INPUT" "service.adjustment"
  stop (20270101 ≤ s.date ∧ s.contributions ≠ 0) "CONFLICTING_RULE" "service.contributions"
  let row ← look t.rates "ISS" s.incidence s.code s.date
  permits row s
  let c ← city row s
  let withheld ← bounded (s.withheld.sum + if s.party = "CUSTOMER" then c.iss else 0) "INVALID_INPUT" "withheld"
  let net ← bounded (s.price - s.discount - s.conditional - withheld) "NEGATIVE_NET" "net"
  let r ← Fis3Operation.calculate t (asOperation s c.iss)
  let document ← bounded (net + (r.document - r.net)) "INVALID_INPUT" "document_total"
  let charged ← bounded (net + (r.charged - r.net)) "INVALID_INPUT" "charged_total"
  .ok ⟨c.deduction, c.benefit, c.base, c.rate, c.iss, withheld, net, r, document, charged⟩

/-! ### Proofs -/

theorem calculate_ok {t : Table} {s : Service} {a : Answered} (h : calculate t s = .ok a) :
    ∃ row, look t.rates "ISS" s.incidence s.code s.date = .ok row ∧ permits row s = .ok () ∧
      city row s = .ok ⟨a.deduction, a.benefit, a.base, a.rate, a.iss⟩ ∧
      a.withheld = s.withheld.sum + (if s.party = "CUSTOMER" then a.iss else 0) ∧
      a.net = s.price - s.discount - s.conditional - a.withheld ∧ 0 ≤ a.net ∧
      Fis3Operation.calculate t (asOperation s a.iss) = .ok a.taxes ∧
      (20270101 ≤ s.date → s.contributions = 0) := by
  simp only [calculate, bind_ok, passed, stop_ok, Except.ok.injEq] at h
  obtain ⟨_, _, _, _, _, _, _, contributions, row, hr, hp, c, hc, w, hw, n, hn, r, ho, _, _, _, _, rfl⟩ := h
  exact ⟨row, hr, hp, hc, (bounded_ok hw).1, (bounded_ok hn).1, by have := bounded_ok hn; simp only; omega, ho,
    fun d => Decidable.not_not.mp fun x => contributions ⟨d, x⟩⟩

theorem adjust_ok {field : String} {base v : Int} {a : Adjustment} {mode : Mode}
    (h : adjust field base a mode = .ok v) :
    (a.percent = 0 → v = a.amount) ∧ (a.percent ≠ 0 → divide (base * a.percent) whole mode = .ok v) := by
  simp only [adjust] at h
  split at h
  · rename_i p; exact ⟨fun e => absurd e p, fun _ => (number_ok h).1⟩
  · rename_i p; exact ⟨fun _ => (bounded_ok h).1, fun e => absurd e p⟩

theorem city_ok {row : Row} {s : Service} {c : City} (h : city row s = .ok c) :
    0 ≤ c.base ∧ c.base = s.price - s.discount - c.deduction - c.benefit ∧
      adjust "deduction" (s.price - s.discount) s.deduction (named s.rounding) = .ok c.deduction ∧
      adjust "benefit" (s.price - s.discount - c.deduction) s.benefit (named s.rounding) = .ok c.benefit ∧
      scaled row s.date = .ok c.rate ∧ divide (c.base * c.rate) whole (named s.rounding) = .ok c.iss ∧
      (row.exempt = false → s.deduction.present = true ∨ s.benefit.present = true →
        s.price * (2 * onePercent) ≤ c.base * c.rate) := by
  simp only [city, bind_ok, passed, stop_ok, Except.ok.injEq] at h
  obtain ⟨d, hd, x, hx, m, hm, y, hy, b, hb, r, hr, i, hi, floor, rfl⟩ := h
  have hd := (bounded_ok hd).1
  have hm := (bounded_ok hm).1
  have hb := bounded_ok hb
  subst hd hm
  exact ⟨by simp only; omega, by simp only; omega, hx, hy, hr, (number_ok hi).1, fun e p =>
    Int.not_lt.mp fun l => floor ⟨e, p, l⟩⟩

/-- The base of the city is the price less the discount, the deduction and the benefit, never below zero. A percentage
of deduction is of the price after the discount, and one of benefit is of what remains after the deduction. -/
@[rule "B-BR-FIS-157"]
theorem the_base_takes_each_reduction_in_its_order {t : Table} {s : Service} {a : Answered}
    (h : calculate t s = .ok a) :
    0 ≤ a.base ∧ a.base = s.price - s.discount - a.deduction - a.benefit ∧
      (s.deduction.percent = 0 → a.deduction = s.deduction.amount) ∧
      (s.deduction.percent ≠ 0 →
        divide ((s.price - s.discount) * s.deduction.percent) whole (named s.rounding) = .ok a.deduction) ∧
      (s.benefit.percent = 0 → a.benefit = s.benefit.amount) ∧
      (s.benefit.percent ≠ 0 →
        divide ((s.price - s.discount - a.deduction) * s.benefit.percent) whole (named s.rounding) =
          .ok a.benefit) := by
  obtain ⟨_, _, _, c, _⟩ := calculate_ok h
  obtain ⟨p, b, d, e, _⟩ := city_ok c
  exact ⟨p, b, (adjust_ok d).1, (adjust_ok d).2, (adjust_ok e).1, (adjust_ok e).2⟩

/-- A deduction, a benefit or a withholding exists only when the row of the city permits it. -/
@[rule "B-BR-FIS-157"]
theorem the_city_permits_each_adjustment {t : Table} {s : Service} {a : Answered} (h : calculate t s = .ok a) :
    ∃ row, look t.rates "ISS" s.incidence s.code s.date = .ok row ∧
      (s.deduction.present = true → row.deduction = true) ∧
      (s.benefit.present = true → row.benefit = true) ∧ (s.party = "CUSTOMER" → row.withholding = true) := by
  obtain ⟨row, hr, p, _⟩ := calculate_ok h
  simp only [permits, bind_ok, passed, stop_ok] at p
  obtain ⟨x, y, z, _⟩ := p
  refine ⟨row, hr, fun e => ?_, fun e => ?_, fun e => ?_⟩
  · cases k : row.deduction <;> simp_all
  · cases k : row.benefit <;> simp_all
  · cases k : row.withholding <;> simp_all

/-- A deduction or a benefit never takes the tax below 2% of the full price, compared before the rounding, unless the
row says that the floor does not apply. -/
@[rule "B-BR-FIS-157"]
theorem a_reduction_keeps_two_percent_of_the_full_price {t : Table} {s : Service} {a : Answered}
    (h : calculate t s = .ok a) (less : s.deduction.present = true ∨ s.benefit.present = true) :
    ∃ row, look t.rates "ISS" s.incidence s.code s.date = .ok row ∧
      (row.exempt = true ∨ s.price * (2 * onePercent) ≤ a.base * a.rate) := by
  obtain ⟨row, hr, _, c, _⟩ := calculate_ok h
  refine ⟨row, hr, ?_⟩
  cases e : row.exempt with
  | true => exact .inl rfl
  | false => exact .inr ((city_ok c).2.2.2.2.2.2 e less)

/-- The net value is the price less both discounts and everything that is withheld. The tax of the city is withheld only
when the customer owes it. -/
@[rule "B-BR-FIS-157"]
theorem the_net_takes_both_discounts_and_the_withheld {t : Table} {s : Service} {a : Answered}
    (h : calculate t s = .ok a) : 0 ≤ a.net ∧ a.net = s.price - s.discount - s.conditional - s.withheld.sum -
      (if s.party = "CUSTOMER" then a.iss else 0) := by
  obtain ⟨_, _, _, _, w, n, pos, _⟩ := calculate_ok h
  exact ⟨pos, by rw [n, w]; omega⟩

/-- Who owes the tax changes the net value and never the tax, nor its base, nor the other taxes. -/
@[rule "B-BR-FIS-157"]
theorem withholding_changes_the_net_and_not_the_tax {t : Table} {s : Service} {a b : Answered}
    (ha : calculate t { s with party := "PROVIDER" } = .ok a) (hb : calculate t { s with party := "CUSTOMER" } =
      .ok b) :
    a.iss = b.iss ∧ a.base = b.base ∧ a.taxes = b.taxes ∧ b.net = a.net - a.iss := by
  obtain ⟨r, r1, _, c1, w1, n1, _, t1, _⟩ := calculate_ok ha
  obtain ⟨r', r2, _, c2, w2, n2, _, t2, _⟩ := calculate_ok hb
  rw [show ({ s with party := "PROVIDER" } : Service).incidence = ({ s with party := "CUSTOMER" } : Service).incidence
    from rfl] at r1
  have one : r = r' := Except.ok.inj (r1.symm.trans r2)
  subst one
  have same := Except.ok.inj (c1.symm.trans c2)
  simp only [City.mk.injEq] at same
  obtain ⟨_, _, base, _, iss⟩ := same
  rw [← iss] at t2 w2
  simp only [show ("PROVIDER" : String) ≠ "CUSTOMER" by decide, ite_false, ite_true] at w1 w2 n1 n2
  exact ⟨iss, base, Except.ok.inj (t1.symm.trans t2), by omega⟩

/-- The tax of the city is not in the base of the federal and state taxes. -/
@[rule "B-BR-FIS-157"]
theorem the_city_tax_leaves_the_other_base {t : Table} {s : Service} {a : Answered} (h : calculate t s = .ok a) :
    ∀ x ∈ a.taxes.lines, x.base = s.price - s.discount - s.adjustment - a.iss - s.pis - s.cofins := by
  obtain ⟨_, _, _, _, _, _, _, o, _⟩ := calculate_ok h
  intro x m
  obtain ⟨l, ml, _, e, _⟩ := (the_base_excludes_the_discount_and_the_old_taxes o).2 x m
  simp only [asOperation, List.mem_singleton] at ml
  subst ml
  rw [e]; simp only; omega

/-! ### Cases for the code -/

def table_ : Table :=
  let row (city : String) (rate : Int) (transition : String := "STATUTORY") (exempt : Bool := false) : Row :=
    { tax := "ISS", jurisdiction := city, subject := "010101", since := 20260101, until_ := 20301231, rate := rate,
      transition := transition, exempt := exempt, deduction := true, benefit := true, withholding := true,
      evidence := rehearsed }
  let closed (r : Row) (code : String) (d b w : Bool) : Row :=
    { r with subject := code, deduction := d, benefit := b, withholding := w }
  { table with rates := table.rates ++ [row "9999999" 5000000, closed (row "9999999" 4000000) "020202" false true true,
    closed (row "9999999" 4000000) "030303" true false true, closed (row "9999999" 4000000) "040404" true true false,
    row "8888888" 2000000, row "7777777" 1000000 "STATUTORY" true, row "4444444" 2000000 "ADJUSTED",
    { row "6666666" 1800000 "ADJUSTED" with since := 20290101 },
    row "5555555" 2000001] }

def services : List Service :=
  let s : Service := {}
  [s, { s with date := 20251231 }, { s with date := 20270301, duties := "" }, { s with date := 20270115, duties := "" },
    { s with date := 20290601, duties := "" }, { s with date := 20301231, duties := "" },
    { s with incidence := "999999" },
    { s with code := "01010" }, { s with rounding := "" }, { s with regime := "SIMPLES" }, { s with party := "" },
    { s with party := "CUSTOMER" }, { s with party := "OTHER" }, { s with incidence := "9999998" },
    { s with duties := "" }, { s with duties := "NOT_MET" }] ++
  ([-1, 0, 1, 10, 30, 50, 12345, maxMoney, maxMoney + 1] : List Int).flatMap (fun p =>
    [{ s with price := p }, { s with price := p, rounding := "DOWN", party := "CUSTOMER" },
      { s with price := p, rounding := "HALF_EVEN" }]) ++
  ([0, 1, 99999, 100000, 100001] : List Int).flatMap (fun v =>
    [{ s with discount := v }, { s with conditional := v }, { s with conditional := v, party := "CUSTOMER" },
      { s with deduction := ⟨v, 0⟩, incidence := "7777777" }, { s with benefit := ⟨v, 0⟩, incidence := "7777777" },
      { s with adjustment := v }, { s with pis := v }, { s with cofins := v }, { s with withheld := [v, 0, 0, 0, 0] },
      { s with withheld := [0, v, 0, 1, 1] },
      { s with withheld := [0, 0, v, 0, 0], date := 20270301, duties := "" }]) ++
  ([-1, 0, 1, 25000000, 59999999, 60000000, 60000001, whole, whole + 1] : List Int).flatMap (fun p =>
    [{ s with deduction := ⟨0, p⟩ }, { s with benefit := ⟨0, p⟩ },
     { s with deduction := ⟨0, p⟩, incidence := "7777777" },
      { s with deduction := ⟨0, p⟩, benefit := ⟨0, 50000000⟩, incidence := "7777777", discount := 333 }]) ++
  [{ s with deduction := ⟨1, 1⟩ }, { s with benefit := ⟨1, 1⟩ }, { s with deduction := ⟨60000, 0⟩ },
    { s with deduction := ⟨60001, 0⟩ }, { s with benefit := ⟨60000, 0⟩ }, { s with benefit := ⟨60001, 0⟩ },
    { s with deduction := ⟨30000, 0⟩, benefit := ⟨30000, 0⟩ },
    { s with deduction := ⟨30000, 0⟩, benefit := ⟨30001, 0⟩ },
    { s with discount := 20000, deduction := ⟨40000, 0⟩ }, { s with discount := 20000, deduction := ⟨40001, 0⟩ },
    { s with incidence := "8888888" }, { s with incidence := "8888888", discount := 1 },
    { s with incidence := "8888888", deduction := ⟨1, 0⟩ }, { s with incidence := "4444444" },
    { s with incidence := "4444444", deduction := ⟨1, 0⟩ }, { s with incidence := "6666666" },
    { s with incidence := "6666666", date := 20290601, duties := "" },
    { s with incidence := "5555555", date := 20290601, duties := "" }] ++
  ["020202", "030303", "040404"].flatMap (fun c => [{ s with code := c }, { s with code := c, deduction := ⟨1, 0⟩ },
    { s with code := c, benefit := ⟨0, 1⟩ }, { s with code := c, party := "CUSTOMER" }]) ++
  ([(20261231, "MET"), (20270101, ""), (20281231, ""), (20290101, "")] : List (Nat × String)).flatMap (fun (d, u) =>
    [{ s with date := d, duties := u, deduction := ⟨100, 0⟩ }, { s with date := d, duties := u, benefit := ⟨100, 0⟩ },
      { s with date := d, duties := u, pis := 1 }, { s with date := d, duties := u, withheld := [0, 0, 0, 0, 1] },
      { s with date := d, duties := u, incidence := "4444444" },
      { s with date := d, duties := u, incidence := "6666666" }]) ++
  [{ s with withheld := [maxMoney, 1, 0, 0, 0] }, { s with withheld := [-1, 0, 0, 0, 0] }]

def adjustmentJson (a : Adjustment) : Json := Json.mkObj [("amount", a.amount), ("percent", a.percent)]

def Service.json (s : Service) : Json := Json.mkObj [("date", s.date), ("regime", s.regime), ("incidence", s.incidence),
  ("code", s.code), ("price", s.price), ("discount", s.discount), ("conditional", s.conditional),
  ("deduction", adjustmentJson s.deduction), ("benefit", adjustmentJson s.benefit), ("party", s.party), ("pis", s.pis),
  ("cofins", s.cofins), ("withheld", toJson s.withheld), ("adjustment", s.adjustment), ("duties", s.duties),
  ("rounding", s.rounding)]

def answered_ (a : Answer Answered) : Json := match a with
  | .error e => Json.mkObj [("refusal", e.code ++ " " ++ e.field)]
  | .ok a => Json.mkObj [("refusal", ""), ("deduction", a.deduction), ("benefit", a.benefit), ("base", a.base),
      ("rate", a.rate), ("iss", a.iss), ("withheld", a.withheld), ("net", a.net),
      ("bases", toJson (a.taxes.lines.map (·.base))), ("document", a.document), ("charged", a.charged)]

def serviceCases : Array Json :=
  #[vector (Json.mkObj [("table", table_.json), ("services", Json.arr (services.map Service.json).toArray)])
    (Json.arr (services.map fun s => answered_ (calculate table_ s)).toArray)]

def vectors : List Vectors := [⟨"fis3/service", ["B-BR-FIS-157"], serviceCases⟩]

end Abastevo.Fis3Service

import Abastevo.Rules.Fis3Table

/-! B-BR-FIS-152, 153 and 154: the taxes of an operation (`docs/enterprise/fiscal/tax-calculation.md`,
`internal/modules/fiscalissuance/domain/tax/operation.go`). The rates come from the table of `Fis3Table`. -/

namespace Abastevo.Fis3Operation

open Lean Fis3Number Fis3Table

structure Line where
  treatment : String := "ON_VALUE"
  subject : String := ""
  price : Int := 0
  additions : Int := 0
  discount : Int := 0
  adjustment : Int := 0
  icms : Int := 0
  iss : Int := 0
  pis : Int := 0
  cofins : Int := 0
  quantity : Int := 0
  unit : String := ""

structure Window where
  since : Nat
  until_ : Nat
  components : List String
  collection : String
  inTotal : Bool
  contributions : Bool

structure Reduction where
  subject : String
  since : Nat
  until_ : Nat
  cbs : Int
  ibs : Int

structure Table where
  rates : List Row
  windows : List Window
  reductions : List Reduction

structure Operation where
  date : Nat
  state : String
  city : String
  regime : String
  duties : String
  rounding : String
  lines : List Line

structure Component where
  tax : String
  base : Int
  effective : Int
  displayed : Int
  collectible : Int

structure LineResult where
  net : Int
  base : Int
  components : List Component

structure Total where
  tax : String
  displayed : Int
  collectible : Int

structure Result where
  lines : List LineResult
  totals : List Total
  net : Int
  document : Int
  charged : Int

/-- Whether the tax of the window is due. The conditional one asks for the statement about the duties of 2026. -/
def Window.due (w : Window) (duties : String) : Answer Bool :=
  if w.collection = "CONDITIONAL" then
    if duties = "MET" then .ok false else if duties = "NOT_MET" then .ok true
    else refuse "UNDECIDED_COLLECTION" "duties"
  else if duties = "" then .ok (decide (w.collection = "COLLECTIBLE")) else refuse "INVALID_INPUT" "duties"

def window (t : Table) (date : Nat) : Answer Window :=
  match t.windows.find? fun w => decide (w.since ≤ date) && decide (date ≤ w.until_) with
  | some w => .ok w
  | none => refuse "NO_WINDOW" "date"

/-- The reviewed reduction of the exact subject. An ordinary line has none. -/
def reduction (t : Table) (subject : String) (date : Nat) : Answer (Int × Int) :=
  if subject = "" then .ok (0, 0)
  else match t.reductions.find? fun r => decide (r.subject = subject) && decide (r.since ≤ date) &&
      decide (date ≤ r.until_) with
    | some r => .ok (r.cbs, r.ibs)
    | none => refuse "NO_RATE" "reduction"

def place (op : Operation) (tax : String) : String :=
  if tax = "IBS_STATE" then op.state else if tax = "IBS_CITY" then op.city else "BR"

/-- The tax by quantity: only the federal one, at the stage where the fuel is taxed. -/
def Line.byQuantity (l : Line) (tax : String) : Prop :=
  tax ≠ "IBS_STATE" ∧ tax ≠ "IBS_CITY" ∧ l.treatment = "FUEL_TAXABLE"

instance (l : Line) (tax : String) : Decidable (l.byQuantity tax) := inferInstanceAs (Decidable (_ ∧ _))

def component (t : Table) (op : Operation) (due : Bool) (line : Line) (base : Int) (less : Int × Int)
    (tax : String) : Answer Component :=
  if line.byQuantity tax then do
    stop (line.subject = "") "NO_RATE" tax
    let row ← look t.rates tax (place op tax) line.subject op.date
    stop (row.unit ≠ line.unit) "UNIT_MISMATCH" "line.unit"
    let d ← number_ tax maxMoney (divide (line.quantity * row.unitRate) 100000000 (named op.rounding))
    .ok ⟨tax, base, 0, d, if due then d else 0⟩
  else do
    let row ← look t.rates tax (place op tax) "" op.date
    let less := if tax = "IBS_STATE" ∨ tax = "IBS_CITY" then less.2 else less.1
    let effective ← number_ (tax ++ ".effective") whole (divide ((row.rate - row.less) * (whole - less)) whole .exact)
    let d ← number_ tax maxMoney (divide (base * effective) whole (named op.rounding))
    .ok ⟨tax, base, effective, d, if due then d else 0⟩

def Line.amounts (l : Line) : List Int :=
  [l.price, l.additions, l.discount, l.adjustment, l.icms, l.iss, l.pis, l.cofins]

def Line.legacy (l : Line) : Int := l.icms + l.iss + l.pis + l.cofins + l.adjustment

/-- What each treatment asks of the line. -/
def treat (date : Nat) (l : Line) : Answer Unit :=
  if l.treatment = "ON_VALUE" then stop (l.quantity ≠ 0 ∨ l.unit ≠ "") "INVALID_INPUT" "line.quantity"
  else if l.treatment = "FUEL_TAXABLE" then do
    stop (date < 20270101 ∨ 20281231 < date) "UNSUPPORTED_DATE" "line.treatment"
    stop (l.quantity ≤ 0 ∨ 100000000000 < l.quantity ∨ l.unit = "") "INVALID_INPUT" "line.quantity"
    stop (l.legacy ≠ 0) "CONFLICTING_RULE" "line.base"
  else if l.treatment = "FUEL_RESALE" then refuse "TAXED_UPSTREAM" "line.treatment"
  else refuse "UNSUPPORTED_TREATMENT" "line.treatment"

/-- The reduction of the line, for the federal tax and for the two others. -/
def lessOf (t : Table) (op : Operation) (l : Line) : Answer (Int × Int) :=
  if l.treatment = "ON_VALUE" then reduction t l.subject op.date else .ok (0, 0)

def lineOf (t : Table) (op : Operation) (w : Window) (due : Bool) (l : Line) : Answer LineResult := do
  stop (l.amounts.any (fun a => decide (a < 0) || decide (maxMoney < a)) = true) "OUT_OF_RANGE" "line.amount"
  stop (l.subject ≠ "" ∧ label l.subject 40 = false) "INVALID_INPUT" "line.subject"
  treat op.date l
  stop (w.contributions = false ∧ (l.pis ≠ 0 ∨ l.cofins ≠ 0)) "CONFLICTING_RULE" "line.contributions"
  let net ← bounded (l.price + l.additions - l.discount) "NEGATIVE_BASE" "net"
  let base ← bounded (net - l.adjustment - l.icms - l.iss - l.pis - l.cofins) "NEGATIVE_BASE" "base"
  let less ← lessOf t op l
  let components ← each (component t op due l base less) w.components
  .ok ⟨net, base, components⟩

/-- The rounded lines of one tax, added. -/
def added (lines : List LineResult) (tax : String) (f : Component → Int) : Int :=
  (((lines.flatMap (·.components)).filter fun c => decide (c.tax = tax)).map f).sum

def totals (w : Window) (lines : List LineResult) : Answer Result := do
  let net ← bounded (lines.map (·.net)).sum "INVALID_INPUT" "net"
  let list ← each (fun tax => do
    let displayed ← bounded (added lines tax (·.displayed)) "INVALID_INPUT" (tax ++ ".displayed")
    let collectible ← bounded (added lines tax (·.collectible)) "INVALID_INPUT" (tax ++ ".collectible")
    .ok (⟨tax, displayed, collectible⟩ : Total)) w.components
  let document ← bounded (net + if w.inTotal then (list.map (·.displayed)).sum else 0) "INVALID_INPUT" "document_total"
  let charged ← bounded (net + if w.inTotal then (list.map (·.collectible)).sum else 0) "INVALID_INPUT" "charged_total"
  .ok ⟨lines, list, net, document, charged⟩

def calculate (t : Table) (op : Operation) : Answer Result := do
  checkDate op.date
  stop (digits op.state 2 = false ∨ digits op.city 7 = false ∨ op.city.toList.take 2 ≠ op.state.toList)
    "INVALID_INPUT" "destination"
  stop (allowed (named op.rounding) = false) "INVALID_INPUT" "rounding"
  stop (op.regime ≠ "ORDINARY") "UNSUPPORTED_REGIME" "regime"
  stop (op.lines = [] ∨ 990 < op.lines.length) "INVALID_INPUT" "lines"
  let w ← window t op.date
  let due ← w.due op.duties
  let lines ← each (lineOf t op w due) op.lines
  totals w lines

/-! ### Proofs -/

/-- What an accepted operation went through. -/
theorem calculate_ok {t : Table} {op : Operation} {r : Result} (h : calculate t op = .ok r) :
    checkDate op.date = .ok () ∧ allowed (named op.rounding) = true ∧ op.regime = "ORDINARY" ∧
      ∃ w due, window t op.date = .ok w ∧ w.due op.duties = .ok due ∧
        each (lineOf t op w due) op.lines = .ok r.lines ∧ totals w r.lines = .ok r := by
  simp only [calculate, bind_ok, passed, stop_ok] at h
  obtain ⟨a, _, b, c, _, w, hw, due, hd, lines, hl, ht⟩ := h
  have : lines = r.lines := by
    simp only [totals, bind_ok, Except.ok.injEq] at ht
    obtain ⟨_, _, _, _, _, _, _, _, rfl⟩ := ht; rfl
  subst this
  exact ⟨a, by simpa using b, by simpa using c, w, due, hw, hd, hl, ht⟩

theorem due_iff {w : Window} {duties : String} {due : Bool} (h : w.due duties = .ok due) :
    due = true ↔ w.collection = "COLLECTIBLE" ∨ (w.collection = "CONDITIONAL" ∧ duties = "NOT_MET") := by
  simp only [Window.due, refuse] at h
  split at h
  · rename_i c
    split at h
    · rename_i d; cases h; simp [c, d]
    split at h
    · rename_i d; cases h; simp [c, d]
    · cases h
  · rename_i c
    split at h
    · cases h; simp [c]
    · cases h

/-- What a component is, by value and by quantity. -/
theorem component_ok {t : Table} {op : Operation} {due : Bool} {l : Line} {base : Int} {less : Int × Int}
    {tax : String} {c : Component} (h : component t op due l base less tax = .ok c) :
    c.tax = tax ∧ c.base = base ∧ c.collectible = (if due then c.displayed else 0) ∧
      (l.byQuantity tax → ∃ row, look t.rates tax (place op tax) l.subject op.date = .ok row ∧ row.unit = l.unit ∧
        divide (l.quantity * row.unitRate) 100000000 (named op.rounding) = .ok c.displayed) ∧
      (¬l.byQuantity tax → ∃ row, look t.rates tax (place op tax) "" op.date = .ok row ∧
        whole * c.effective =
          (row.rate - row.less) * (whole - if tax = "IBS_STATE" ∨ tax = "IBS_CITY" then less.2 else less.1) ∧
        divide (base * c.effective) whole (named op.rounding) = .ok c.displayed) := by
  unfold component at h
  split at h
  · rename_i q
    simp only [bind_ok, passed, stop_ok, Decidable.not_not, Except.ok.injEq] at h
    obtain ⟨_, row, hr, u, d, hd, rfl⟩ := h
    exact ⟨rfl, rfl, rfl, fun _ => ⟨row, hr, u, (number_ok hd).1⟩, fun n => absurd q n⟩
  · rename_i q
    simp only [bind_ok, Except.ok.injEq] at h
    obtain ⟨row, hr, e, he, d, hd, rfl⟩ := h
    exact ⟨rfl, rfl, rfl, fun y => absurd y q, fun _ =>
      ⟨row, hr, an_exact_division_loses_nothing (number_ok he).1, (number_ok hd).1⟩⟩

theorem line_ok {t : Table} {op : Operation} {w : Window} {due : Bool} {l : Line} {r : LineResult}
    (h : lineOf t op w due l = .ok r) :
    treat op.date l = .ok () ∧ r.net = l.price + l.additions - l.discount ∧
      r.base = r.net - l.adjustment - l.icms - l.iss - l.pis - l.cofins ∧ 0 ≤ r.base ∧ 0 ≤ r.net ∧
      ∃ less, lessOf t op l = .ok less ∧
        each (component t op due l r.base less) w.components = .ok r.components := by
  simp only [lineOf, bind_ok, passed, stop_ok, Except.ok.injEq] at h
  obtain ⟨_, _, tr, _, net, hn, base, hb, less, hl, comps, hc, rfl⟩ := h
  obtain ⟨n1, n2, _⟩ := bounded_ok hn
  obtain ⟨b1, b2, _⟩ := bounded_ok hb
  exact ⟨tr, n1, b1, by simp only; omega, by simp only; omega, less, hl, hc⟩

/-- Each line and each component of an accepted operation, with the line that it came from. -/
theorem from_a_line {t : Table} {op : Operation} {r : Result} (h : calculate t op = .ok r) {w : Window}
    (hw : window t op.date = .ok w) {x : LineResult} (hx : x ∈ r.lines) :
    ∃ due l, w.due op.duties = .ok due ∧ l ∈ op.lines ∧ lineOf t op w due l = .ok x := by
  obtain ⟨_, _, _, w', due, hw', hd, hl, _⟩ := calculate_ok h
  rw [hw] at hw'; cases hw'
  obtain ⟨l, m, e⟩ := each_mem hl x hx
  exact ⟨due, l, hd, m, e⟩

/-- The displayed tax and the tax to collect are two results: the second one is the first one only when the window
collects, or when it is conditional and the duties were not met. In every other case it is zero. -/
@[rule "B-BR-FIS-152"]
theorem a_tax_is_collected_only_when_it_is_due {t : Table} {op : Operation} {r : Result} (h : calculate t op = .ok r)
    {w : Window} (hw : window t op.date = .ok w) {x : LineResult} (hx : x ∈ r.lines) {c : Component}
    (hc : c ∈ x.components) :
    (w.collection = "COLLECTIBLE" ∨ (w.collection = "CONDITIONAL" ∧ op.duties = "NOT_MET") →
      c.collectible = c.displayed) ∧
    (¬(w.collection = "COLLECTIBLE" ∨ (w.collection = "CONDITIONAL" ∧ op.duties = "NOT_MET")) →
      c.collectible = 0) := by
  obtain ⟨due, l, hd, _, e⟩ := from_a_line h hw hx
  obtain ⟨_, _, _, _, _, less, _, parts⟩ := line_ok e
  obtain ⟨tax, _, k⟩ := each_mem parts c hc
  have said := (component_ok k).2.2.1
  have iff_ := due_iff hd
  constructor <;> intro y
  · rw [iff_.mpr y] at said; simpa using said
  · have : due = false := by cases due with
      | false => rfl
      | true => exact absurd (iff_.mp rfl) y
    rw [this] at said; simpa using said

/-- Without a window of the day, or without the statement that a conditional window asks for, there is no answer. -/
@[rule "B-BR-FIS-152"]
theorem an_undecided_collection_is_never_guessed (t : Table) (op : Operation) (r : Result)
    (h : calculate t op = .ok r) : ∃ w, window t op.date = .ok w ∧
      (w.collection = "CONDITIONAL" → op.duties = "MET" ∨ op.duties = "NOT_MET") ∧
      (w.collection ≠ "CONDITIONAL" → op.duties = "") := by
  obtain ⟨_, _, _, w, due, hw, hd, _, _⟩ := calculate_ok h
  refine ⟨w, hw, fun c => ?_, fun c => ?_⟩ <;> simp only [Window.due, refuse] at hd
  · rw [ite_eq_left c] at hd
    split at hd
    · exact .inl ‹_›
    split at hd
    · exact .inr ‹_›
    · cases hd
  · rw [ite_eq_right c] at hd
    split at hd
    · assumption
    · cases hd

/-- The totals are the rounded lines added. The document takes the displayed taxes and the charged amount only the
collected ones, and both only when the window says that they enter the total. -/
@[rule "B-BR-FIS-152"]
theorem the_totals_add_the_rounded_lines {t : Table} {op : Operation} {r : Result} (h : calculate t op = .ok r)
    {w : Window} (hw : window t op.date = .ok w) :
    r.net = (r.lines.map (·.net)).sum ∧
      (∀ x ∈ r.totals, x.displayed = added r.lines x.tax (·.displayed) ∧
        x.collectible = added r.lines x.tax (·.collectible)) ∧
      r.document = r.net + (if w.inTotal then (r.totals.map (·.displayed)).sum else 0) ∧
      r.charged = r.net + (if w.inTotal then (r.totals.map (·.collectible)).sum else 0) := by
  obtain ⟨_, _, _, w', due, hw', _, _, ht⟩ := calculate_ok h
  rw [hw] at hw'; cases hw'
  generalize r.lines = lines at ht
  simp only [totals, bind_ok, Except.ok.injEq] at ht
  obtain ⟨net, hn, list, hl, document, hd, charged, hc, rfl⟩ := ht
  refine ⟨(bounded_ok hn).1, fun x m => ?_, (bounded_ok hd).1, (bounded_ok hc).1⟩
  obtain ⟨tax, _, e⟩ := each_mem hl x m
  simp only [bind_ok, Except.ok.injEq] at e
  obtain ⟨a, ha, b, hb, rfl⟩ := e
  exact ⟨(bounded_ok ha).1, (bounded_ok hb).1⟩

/-- The base is the value charged plus the additions, less the unconditional discount, the adjustment and the four old
taxes. It is never below zero, and nobody outside the ordinary regime gets one. -/
@[rule "B-BR-FIS-153"]
theorem the_base_excludes_the_discount_and_the_old_taxes {t : Table} {op : Operation} {r : Result}
    (h : calculate t op = .ok r) : op.regime = "ORDINARY" ∧ ∀ x ∈ r.lines, ∃ l ∈ op.lines, 0 ≤ x.base ∧
      x.base = l.price + l.additions - l.discount - l.adjustment - l.icms - l.iss - l.pis - l.cofins ∧
      ∀ c ∈ x.components, c.base = x.base := by
  obtain ⟨_, _, regime, w, _, hw, _⟩ := calculate_ok h
  refine ⟨regime, fun x hx => ?_⟩
  obtain ⟨due, l, _, m, e⟩ := from_a_line h hw hx
  obtain ⟨_, n, b, pos, _, less, _, parts⟩ := line_ok e
  refine ⟨l, m, pos, by omega, fun c hc => ?_⟩
  obtain ⟨tax, _, k⟩ := each_mem parts c hc
  exact (component_ok k).2.1

/-- On value, the effective rate is the rate of the table less its points, with the reviewed reduction, and nothing of
it is lost. Each of the three taxes is rounded alone, once, from the base and its own effective rate. -/
@[rule "B-BR-FIS-153"]
theorem each_tax_is_rounded_alone_from_an_exact_rate {t : Table} {op : Operation} {r : Result}
    (h : calculate t op = .ok r) {x : LineResult} (hx : x ∈ r.lines) {c : Component} (hc : c ∈ x.components) :
    ∃ l ∈ op.lines, l.byQuantity c.tax ∨ ∃ row less, look t.rates c.tax (place op c.tax) "" op.date = .ok row ∧
      lessOf t op l = .ok less ∧
      whole * c.effective = (row.rate - row.less) *
        (whole - if c.tax = "IBS_STATE" ∨ c.tax = "IBS_CITY" then less.2 else less.1) ∧
      divide (c.base * c.effective) whole (named op.rounding) = .ok c.displayed := by
  obtain ⟨_, _, _, w, _, hw, _⟩ := calculate_ok h
  obtain ⟨due, l, _, m, e⟩ := from_a_line h hw hx
  obtain ⟨_, _, _, _, _, less, hless, parts⟩ := line_ok e
  obtain ⟨tax, _, k⟩ := each_mem parts c hc
  obtain ⟨rfl, b, _, _, value⟩ := component_ok k
  refine ⟨l, m, ?_⟩
  by_cases q : l.byQuantity c.tax
  · exact .inl q
  · obtain ⟨row, hr, ex, d⟩ := value q
    exact .inr ⟨row, less, hr, hless, ex, by rw [b]; exact d⟩

/-- Fuel at the taxed stage is accepted only in 2027 and 2028 and without an old tax or an adjustment, and a resale
after that stage never has an answer: it is a refusal, not a tax of zero. -/
@[rule "B-BR-FIS-154"]
theorem fuel_has_its_own_dates_and_a_resale_has_no_answer {t : Table} {op : Operation} {r : Result}
    (h : calculate t op = .ok r) : ∀ x ∈ r.lines, ∃ l ∈ op.lines, l.treatment ≠ "FUEL_RESALE" ∧
      (l.treatment = "FUEL_TAXABLE" → 20270101 ≤ op.date ∧ op.date ≤ 20281231 ∧ 0 < l.quantity ∧ l.unit ≠ "" ∧
        l.legacy = 0) := by
  intro x hx
  obtain ⟨_, _, _, w, _, hw, _⟩ := calculate_ok h
  obtain ⟨due, l, _, m, e⟩ := from_a_line h hw hx
  have tr := (line_ok e).1
  refine ⟨l, m, fun a => ?_, fun a => ?_⟩
  · simp [treat, a, refuse] at tr
  · rw [treat, ite_eq_right (by rw [a]; decide), ite_eq_left a] at tr
    simp only [bind_ok, passed, stop_ok] at tr
    obtain ⟨d, q, leg⟩ := tr
    simp only [not_or, Int.not_le, Int.not_lt, Nat.not_lt] at d q
    exact ⟨d.1, d.2, q.1, q.2.2, by simpa using leg⟩

/-- The federal tax of fuel is the approved quantity times the rate of the same subject and unit. Neither the price nor
the tax of the State or of the city changes it. -/
@[rule "B-BR-FIS-154"]
theorem the_federal_tax_of_fuel_ignores_the_price {t : Table} {op : Operation} {due due' : Bool} {a b : Line}
    {base base' : Int} {less less' : Int × Int} {c d : Component} (ha : a.treatment = "FUEL_TAXABLE")
    (hb : b.treatment = "FUEL_TAXABLE") (same : a.subject = b.subject ∧ a.quantity = b.quantity)
    (hc : component t op due a base less "CBS" = .ok c) (hd : component t op due' b base' less' "CBS" = .ok d) :
    c.displayed = d.displayed ∧ ∃ row, look t.rates "CBS" "BR" a.subject op.date = .ok row ∧ row.unit = a.unit ∧
      divide (a.quantity * row.unitRate) 100000000 (named op.rounding) = .ok c.displayed := by
  obtain ⟨row, r1, u1, v1⟩ := (component_ok hc).2.2.2.1 ⟨by decide, by decide, ha⟩
  obtain ⟨row', r2, _, v2⟩ := (component_ok hd).2.2.2.1 ⟨by decide, by decide, hb⟩
  rw [same.1, r2] at r1
  have one := Except.ok.inj r1
  subst one
  rw [same.2, v2] at v1
  have equal := Except.ok.inj v1
  exact ⟨equal.symm, _, by rw [same.1]; exact r2, u1, by rw [same.2, ← equal]; exact v2⟩

/-- The taxes of the State and of the city of the same fuel are on the value of the operation, as on any other line. -/
@[rule "B-BR-FIS-154"]
theorem the_other_taxes_of_fuel_are_on_the_value {t : Table} {op : Operation} {due : Bool} {l : Line} {base : Int}
    {less : Int × Int} {tax : String} {c : Component} (local_ : tax = "IBS_STATE" ∨ tax = "IBS_CITY")
    (h : component t op due l base less tax = .ok c) :
    divide (base * c.effective) whole (named op.rounding) = .ok c.displayed := by
  obtain ⟨_, _, v⟩ := (component_ok h).2.2.2.2 (fun q => by rcases local_ with e | e <;> simp [Line.byQuantity, e] at q)
  exact v.2

/-! ### Cases for the code -/

def Line.json (l : Line) : Json :=
  let amount (name : String) (v : Int) : List (String × Json) := if v = 0 then [] else [(name, toJson v)]
  let text (name v : String) : List (String × Json) := if v = "" then [] else [(name, Json.str v)]
  Json.mkObj ([("treatment", Json.str l.treatment)] ++ text "subject" l.subject ++ amount "price" l.price ++
    amount "additions" l.additions ++ amount "discount" l.discount ++ amount "adjustment" l.adjustment ++
    amount "icms" l.icms ++ amount "iss" l.iss ++ amount "pis" l.pis ++ amount "cofins" l.cofins ++
    amount "quantity" l.quantity ++ text "unit" l.unit)

def Operation.json (o : Operation) : Json := Json.mkObj [("date", o.date), ("state", o.state), ("city", o.city),
  ("regime", o.regime), ("duties", o.duties), ("rounding", o.rounding),
  ("lines", Json.arr (o.lines.map Line.json).toArray)]

def Table.json (t : Table) : Json := Json.mkObj [("rates", Json.arr (t.rates.map Row.json).toArray),
  ("windows", Json.arr (t.windows.map fun w => Json.mkObj [("from", w.since), ("until", w.until_),
    ("components", toJson w.components), ("collection", w.collection), ("in_total", w.inTotal),
    ("contributions", w.contributions)]).toArray),
  ("reductions", Json.arr (t.reductions.map fun r => Json.mkObj [("subject", r.subject), ("from", r.since),
    ("until", r.until_), ("cbs", r.cbs), ("ibs", r.ibs)]).toArray)]

def Component.json (c : Component) : Json := Json.mkObj [("tax", c.tax), ("base", c.base), ("effective", c.effective),
  ("displayed", c.displayed), ("collectible", c.collectible)]

def Result.json (r : Result) : Json := Json.mkObj [("refusal", ""),
  ("lines", Json.arr (r.lines.map fun l => Json.mkObj [("net", l.net), ("base", l.base),
    ("components", Json.arr (l.components.map Component.json).toArray)]).toArray),
  ("totals", Json.arr (r.totals.map fun t => Json.mkObj [("tax", t.tax), ("displayed", t.displayed),
    ("collectible", t.collectible)]).toArray),
  ("net", r.net), ("document", r.document), ("charged", r.charged)]

def answered (a : Answer Result) : Json := match a with
  | .ok r => r.json
  | .error e => Json.mkObj [("refusal", e.code ++ " " ++ e.field)]

/-- Synthetic rates: none of them is a rate of the law. -/
def table : Table :=
  let row (tax place : String) (since until_ : Nat) (rate : Int) (less : Int := 0) : Row :=
    { tax := tax, jurisdiction := place, subject := "", since := since, until_ := until_, rate := rate, less := less,
      evidence := rehearsed }
  let three := ["CBS", "IBS_STATE", "IBS_CITY"]
  { rates := [row "CBS" "BR" 20260101 20261231 900000, row "IBS_STATE" "99" 20260101 20261231 100000,
      row "CBS" "BR" 20270101 20291231 10500000 100000, row "IBS_STATE" "99" 20270101 20291231 50000,
      row "IBS_CITY" "9999999" 20270101 20291231 50000, row "IBS_STATE" "88" 20270101 20291231 33333333,
      { row "CBS" "BR" 20270101 20291231 0 with subject := "FUEL-A", unit := "L", unitRate := 253700 },
      { row "CBS" "BR" 20270101 20291231 7000000 with subject := "FUEL-B" }]
    windows := [⟨20260101, 20261231, ["CBS", "IBS_STATE"], "CONDITIONAL", false, true⟩,
      ⟨20270101, 20270228, three, "DISPLAY_ONLY", true, false⟩, ⟨20270301, 20281231, three, "COLLECTIBLE", true, false⟩,
      ⟨20290101, 20291231, ["IBS_CITY", "CBS"], "COLLECTIBLE", false, true⟩]
    reductions := [⟨"SYNTH-60", 20260101, 20281231, 60000000, 60000000⟩,
      ⟨"SYNTH-100", 20270101, 20281231, 100000000, 100000000⟩, ⟨"SYNTH-CBS", 20270101, 20281231, 50000000, 0⟩,
      ⟨"SYNTH-3", 20270101, 20281231, 33333333, 0⟩] }

def plain : Operation := ⟨20270301, "99", "9999999", "ORDINARY", "", "HALF_UP", [{ price := 100000 }]⟩

def fuel : Line :=
  { treatment := "FUEL_TAXABLE", subject := "FUEL-A", price := 600000, quantity := 10000000, unit := "L" }

def operations : List Operation :=
  let day (date : Nat) (duties : String := "") : Operation := { plain with date := date, duties := duties }
  let one (l : Line) : Operation := { plain with lines := [l] }
  ([20251231, 20260101, 20261231, 20270101, 20270228, 20270301, 20281231, 20290101, 20291231, 20300101, 20301231,
    20310101,
      20260230].flatMap fun date => ["", "MET", "NOT_MET", "OTHER"].map fun d => day date d) ++
  (["HALF_UP", "HALF_EVEN", "DOWN", "EXACT", ""].flatMap fun mode =>
    ([1, 480, 481, 1000, 3000, 100000, 99995] : List Int).map
    fun price => { plain with rounding := mode, lines := [{ price := price }] }) ++
  ["SIMPLES", "MEI", ""].map (fun regime => { plain with regime := regime }) ++
  [("9", "9999999"), ("99", "999999"), ("99", "8899999"), ("9A", "9A99999"), ("88", "8899999"), ("77", "7799999")].map
    (fun (s, c) => { plain with state := s, city := c }) ++
  [{ plain with lines := [] }, { plain with lines := List.replicate 991 { price := 0 } },
    one { price := maxMoney }, one { price := maxMoney + 1 }, one { price := -1 },
    one { price := maxMoney, additions := 1 },
    { plain with lines := [{ price := maxMoney }, { price := 1 }] }, one { price := 900000000000 }] ++
  ([{ price := 100, additions := 50, discount := 150 }, { price := 100, additions := 50, discount := 151 },
      { price := 1000, icms := 180, iss := 20, adjustment := 300 }, { price := 1000, icms := 500, iss := 500 },
      { price := 1000, icms := 500, iss := 501 }, { price := 1000, adjustment := 1001 }, { price := 1000, pis := 1 },
      { price := 1000, cofins := 1 }] : List Line).flatMap (fun l =>
    [one l, { day 20260601 "NOT_MET" with lines := [l] }, { day 20290601 with lines := [{ l with subject := "" }] }]) ++
  ([{ price := 1000, pis := 16, cofins := 76 }, { price := 1000, pis := 500, cofins := 501 }] : List Line).map (fun l =>
    { day 20260601 "MET" with lines := [l] }) ++
  ["SYNTH-60", "SYNTH-100", "SYNTH-CBS", "SYNTH-3", "SYNTH-61", " A", "FUEL-A"].flatMap (fun s =>
    [one { price := 12345, subject := s }, { day 20260601 "NOT_MET" with lines :=
      [{ price := 12345, subject := s }] }]) ++
  [one { price := 100, quantity := 1 }, one { price := 100, unit := "L" },
   one { price := 100, treatment := "FUEL_RESALE" },
    one { fuel with treatment := "FUEL_RESALE" }, one { price := 100, treatment := "" }] ++
  [20260601, 20261231, 20270101, 20270301, 20281231, 20290101].map (fun date =>
    { day date (if date < 20270101 then "NOT_MET" else "") with lines := [fuel] }) ++
  ([fuel, { fuel with price := 1 }, { fuel with price := 0 }, { fuel with quantity := 0 }, { fuel with quantity := -1 },
      { fuel with quantity := 1 }, { fuel with quantity := 19708 }, { fuel with quantity := 19709 },
      { fuel with quantity := 100000000000 }, { fuel with quantity := 100000000001 }, { fuel with unit := "" },
      { fuel with unit := "KG" }, { fuel with subject := "" }, { fuel with subject := "FUEL-B" },
      { fuel with subject := "FUEL-C" }, { fuel with icms := 1 }, { fuel with iss := 1 }, { fuel with pis := 1 },
      { fuel with cofins := 1 }, { fuel with adjustment := 1 }, { fuel with discount := 600001 },
      { fuel with discount := 1000 }] : List Line).map one ++
  -- Three lines that round apart: the total adds the rounded lines and is not the rounding of the sum.
  [{ plain with lines := [{ price := 5 }, { price := 5 }, { price := 5 }] },
    { plain with lines := [{ price := 1005 }, fuel, { price := 777, subject := "SYNTH-60", discount := 7 }] },
    { plain with lines := [{ price := 1005 }, { price := 100, treatment := "FUEL_RESALE" }] },
    { day 20270115 with lines := [{ price := 1005 }, fuel] },
    { day 20290115 with lines := [{ price := 1005 }, { price := 7 }] }]

def operationCases : Array Json :=
  #[vector (Json.mkObj [("table", table.json), ("operations", Json.arr (operations.map Operation.json).toArray)])
    (Json.arr (operations.map fun o => answered (calculate table o)).toArray)]

def vectors : List Vectors :=
  [⟨"fis3/operation", ["B-BR-FIS-152", "B-BR-FIS-153", "B-BR-FIS-154"], operationCases⟩]

end Abastevo.Fis3Operation

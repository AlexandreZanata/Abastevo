import Abastevo.Kernel.Contract

/-!
The figures of the Fiscal panel: the sums of one overview page, the cursor to
the next page and the monthly report. Amounts are signed centavos.
-/

namespace Abastevo.Fis4Report

open Lean

/-! ## The sums of one page -/

structure Amounts where
  revenue : Int
  service : Int
  cost : Int
  expense : Int
  adjustment : Int
  deriving DecidableEq

def Amounts.zero : Amounts := ⟨0, 0, 0, 0, 0⟩

def Amounts.add (a b : Amounts) : Amounts :=
  ⟨a.revenue + b.revenue, a.service + b.service, a.cost + b.cost, a.expense + b.expense, a.adjustment + b.adjustment⟩

/-- A reversal is the record with every sign changed. -/
def Amounts.undo (a : Amounts) : Amounts := ⟨-a.revenue, -a.service, -a.cost, -a.expense, -a.adjustment⟩

def sums (rows : List Amounts) : Amounts := rows.foldr Amounts.add .zero

@[rule "B-BR-FIS-WEB-002"]
theorem a_record_and_its_reversal_leave_the_sums_as_they_were (rows : List Amounts) (a : Amounts) :
    sums (a :: a.undo :: rows) = sums rows := by
  simp only [sums, List.foldr_cons, Amounts.add, Amounts.undo]
  congr 1 <;> omega

@[rule "B-BR-FIS-WEB-002"]
theorem the_order_of_the_records_does_not_change_the_sums (rows : List Amounts) (a b : Amounts) :
    sums (a :: b :: rows) = sums (b :: a :: rows) := by
  simp only [sums, List.foldr_cons, Amounts.add]
  congr 1 <;> omega

/-! ## The next page -/

/-- A cursor of the server, by its first characters and its size. -/
structure Token where
  id : Nat
  size : Nat
  deriving DecidableEq

/-- `visited` holds one token for each page before this one. -/
def accept (visited : List Token) (next : Option Token) (more : Bool) (rows : Nat) : Bool :=
  match next with
  | none => !more
  | some t => more && t.size ≤ 2048 && !visited.contains t && 0 < rows

/-- The overview is only a part when a page comes before or after it. -/
def partialPage (visited : List Token) (more : Bool) : Bool := more || !visited.isEmpty

@[rule "B-BR-FIS-WEB-005"]
theorem no_accepted_page_leads_back_to_a_visited_one {visited : List Token} {t : Token} {more : Bool} {rows : Nat}
    (h : accept visited (some t) more rows = true) (fresh : visited.Nodup) :
    (visited ++ [t]).Nodup ∧ t.size ≤ 2048 ∧ more = true := by
  simp only [accept, Bool.and_eq_true, decide_eq_true_eq, Bool.not_eq_true', List.contains_eq_mem,
    decide_eq_false_iff_not] at h
  obtain ⟨⟨⟨more, size⟩, new⟩, -⟩ := h
  refine ⟨List.nodup_append.mpr ⟨fresh, by simp, ?_⟩, size, more⟩
  rintro a here b hb rfl
  exact new (by simpa [List.mem_singleton.mp hb] using here)

@[rule "B-BR-FIS-WEB-005"]
theorem the_end_mark_and_the_cursor_agree {visited : List Token} {next : Option Token} {more : Bool} {rows : Nat}
    (h : accept visited next more rows = true) : more = next.isSome := by
  cases next <;> simp [accept] at h ⊢ <;> grind

@[rule "B-BR-FIS-WEB-002"]
theorem a_page_with_another_before_or_after_it_is_called_partial (visited : List Token) (more : Bool) :
    partialPage visited more = false ↔ visited = [] ∧ more = false := by
  cases visited <;> cases more <;> simp [partialPage]

/-! ## The monthly report -/

/-- The categories in the order of the answer, which is the order of their codes. -/
def categories : List String := ["MAINTENANCE", "OTHER", "PAYROLL", "RENT", "SERVICES", "STOCK_CONSUMPTION", "TAXES",
  "TRANSPORT", "UNCLASSIFIED", "UTILITIES"]

structure Group where
  category : Nat
  charges : Int
  reversed : Int
  net : Int

def stockConsumption : Nat := 5

def Group.ok (g : Group) : Bool :=
  g.category < 10 && 0 ≤ g.charges && 0 ≤ g.reversed && g.net == g.charges - g.reversed &&
    (g.category == stockConsumption || 0 < g.charges || 0 < g.reversed)

def ordered : List Nat → Bool
  | a :: b :: rest => a < b && ordered (b :: rest)
  | _ => true

structure Report where
  revenue : Int
  cost : Int
  expense : Int
  adjustment : Int
  result : Int
  entries : Nat
  sales : Nat
  groups : List Group

def Report.ok (r : Report) : Bool :=
  r.result == r.revenue - r.cost - r.expense + r.adjustment && r.sales ≤ r.entries &&
    r.groups.length ≤ r.entries && r.groups.all Group.ok && ordered (r.groups.map (·.category)) &&
    (r.groups.map (·.net)).sum == r.expense

@[rule "B-BR-FIS-WEB-006"]
theorem a_shown_report_keeps_the_identity_of_the_result {r : Report} (h : r.ok = true) :
    r.result = r.revenue - r.cost - r.expense + r.adjustment ∧ r.sales ≤ r.entries := by
  simp only [Report.ok, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at h
  exact ⟨h.1.1.1.1.1, h.1.1.1.1.2⟩

theorem nets_are_charges_less_reversals {groups : List Group} (h : groups.all Group.ok = true) :
    (groups.map (·.net)).sum = (groups.map (·.charges)).sum - (groups.map (·.reversed)).sum := by
  induction groups with
  | nil => simp
  | cons g rest ih =>
    simp only [List.all_cons, Bool.and_eq_true] at h
    have here := h.1
    simp only [Group.ok, Bool.and_eq_true, beq_iff_eq] at here
    simp only [List.map_cons, List.sum_cons, ih h.2, here.1.2]
    omega

@[rule "B-BR-FIS-WEB-006"]
theorem the_categories_add_up_to_the_expense_of_the_month {r : Report} (h : r.ok = true) :
    (r.groups.map (·.net)).sum = r.expense ∧
      r.expense = (r.groups.map (·.charges)).sum - (r.groups.map (·.reversed)).sum := by
  simp only [Report.ok, Bool.and_eq_true, beq_iff_eq] at h
  exact ⟨h.2, by rw [← h.2]; exact nets_are_charges_less_reversals h.1.1.2⟩

theorem ordered_after {a : Nat} {rest : List Nat} (h : ordered (a :: rest) = true) :
    ordered rest = true ∧ ∀ b ∈ rest, a < b := by
  induction rest generalizing a with
  | nil => simp [ordered]
  | cons b rest ih =>
    simp only [ordered, Bool.and_eq_true, decide_eq_true_eq] at h
    refine ⟨h.2, ?_⟩
    intro c hc
    rcases List.mem_cons.mp hc with rfl | hc
    · exact h.1
    · exact Nat.lt_trans h.1 ((ih h.2).2 c hc)

theorem ordered_nodup {codes : List Nat} (h : ordered codes = true) : codes.Nodup := by
  induction codes with
  | nil => simp
  | cons a rest ih =>
    obtain ⟨tail, below⟩ := ordered_after h
    exact List.nodup_cons.mpr ⟨fun mem => Nat.lt_irrefl a (below a mem), ih tail⟩

@[rule "B-BR-FIS-WEB-006"]
theorem no_category_appears_twice {r : Report} (h : r.ok = true) : (r.groups.map (·.category)).Nodup := by
  simp only [Report.ok, Bool.and_eq_true] at h
  exact ordered_nodup h.1.2

/-- January 2000 to December 2099. -/
def monthInRange (year month : Nat) : Bool := 2000 ≤ year && year ≤ 2099 && 1 ≤ month && month ≤ 12

/-! ## Cases -/

def records : List (String × Amounts) := [
  ("SALE", ⟨1200, 0, 975, 0, 0⟩), ("SERVICE", ⟨5000, 5000, 0, 0, 0⟩), ("EXPENSE", ⟨0, 0, 0, 700, 0⟩),
  ("WITHDRAWAL", ⟨0, 0, 0, 90, 0⟩), ("COUNT", ⟨0, 0, 0, 0, 33⟩), ("COUNT", ⟨0, 0, 0, 0, -41⟩), ("PURCHASE", .zero)]

def amountsJson (a : Amounts) : Json := toJson [a.revenue, a.service, a.cost, a.expense, a.adjustment]

def pageCases : Array Json := Id.run do
  let mut out := #[]
  for n in List.range 8 do
    for undone in ([[], [0], [1], [2, 3], [4, 5], [6], [0, 1, 2, 3, 4, 5, 6]] : List (List Nat)) do
      let rows := records.take n
      let undone := undone.filter (· < n)
      let both := rows.map (·.2) ++ undone.map fun i => (rows[i]?.map (·.2.undo)).getD .zero
      for (visited, more) in [(0, false), (0, true), (2, false), (1, true)] do
        if undone.isEmpty || visited == 2 then
          let tokens := (List.range visited).map fun i => (⟨i, 9⟩ : Token)
          let answer := Json.mkObj [("sums", amountsJson (sums both)), ("partial", partialPage tokens more)]
          if both.length > 0 then
            out := out.push <| vector (Json.mkObj [
              ("rows", Json.arr (rows.map fun (k, a) => Json.mkObj [("kind", k), ("amounts", amountsJson a)]).toArray),
              ("undone", toJson undone), ("visited", visited), ("more", more)]) answer
  return out

def cursorCases : Array Json := Id.run do
  let mut out := #[]
  let tokens : List (Option Token) := [none, some ⟨1, 1⟩, some ⟨1, 2047⟩, some ⟨1, 2048⟩, some ⟨1, 2049⟩, some ⟨7, 40⟩,
      some ⟨8, 40⟩]
  for visited in ([[], [⟨7, 40⟩], [⟨8, 40⟩, ⟨7, 40⟩], [⟨7, 41⟩]] : List (List Token)) do
    for next in tokens do
      for more in [true, false] do
        for rows in ([0, 1] : List Nat) do
          let show' := fun (t : Token) => toJson [t.id, t.size]
          out := out.push <| vector (Json.mkObj [("visited", Json.arr (visited.map show').toArray),
            ("next", (next.map show').getD .null), ("more", more), ("rows", rows)]) (accept visited next more rows)
  return out

def groupJson (g : Group) : Json := Json.mkObj [("category", categories[g.category]?.getD "TRAVEL"),
  ("charges", g.charges), ("reversed", g.reversed), ("net", g.net)]

def reportCases : Array Json := Id.run do
  let lists : List (List Group) := [[], [⟨3, 700, 0, 700⟩], [⟨3, 700, 700, 0⟩], [⟨3, 0, 700, -700⟩], [⟨3, 700, 1, 700⟩],
    [⟨3, 0, 0, 0⟩], [⟨5, 0, 0, 0⟩], [⟨3, 400, 0, 400⟩, ⟨6, 300, 0, 300⟩], [⟨6, 300, 0, 300⟩, ⟨3, 400, 0, 400⟩],
    [⟨3, 400, 0, 400⟩, ⟨3, 300, 0, 300⟩], [⟨0, 1, 0, 1⟩, ⟨1, 1, 0, 1⟩, ⟨9, 698, 0, 698⟩], [⟨10, 700, 0, 700⟩],
    [⟨3, -1, 0, -1⟩], [⟨3, 0, -1, 1⟩],
    (List.range 10).map fun (i : Nat) => ⟨i, 70, 0, 70⟩, [⟨5, 0, 0, 0⟩, ⟨8, 700, 0, 700⟩]]
  let mut out := #[]
  for groups in lists do
    let sum := (groups.map (·.net)).sum
    for expense in ([sum, sum + 1] : List Int) do
      for off in ([0, 1, -1] : List Int) do
        for (entries, sales) in ([(12, 12), (12, 13), (1, 1)] : List (Nat × Nat)) do
          if off == 0 || entries == 12 && sales == 12 && expense == sum then
            let r : Report := ⟨5000, 1200, expense, -33, 5000 - 1200 - expense - 33 + off, entries, sales, groups⟩
            out := out.push <| vector (Json.mkObj [("revenue", r.revenue), ("cost", r.cost), ("expense", r.expense),
              ("adjustment", r.adjustment), ("result", r.result), ("entries", entries), ("sales", sales),
              ("groups", Json.arr (groups.map groupJson).toArray)]) r.ok
  return out

def monthCases : Array Json := Id.run do
  let mut out := #[]
  for year in ([1999, 2000, 2026, 2099, 2100] : List Nat) do
    for month in ([0, 1, 9, 10, 12, 13] : List Nat) do
      out := out.push <| vector (Json.mkObj [("year", year), ("month", month)]) (monthInRange year month)
  return out

def vectors : List Vectors := [
  ⟨"fis4/overview-page", ["B-BR-FIS-WEB-002"], pageCases⟩,
  ⟨"fis4/overview-cursor", ["B-BR-FIS-WEB-005"], cursorCases⟩,
  ⟨"fis4/monthly-report", ["B-BR-FIS-WEB-006"], reportCases⟩,
  ⟨"fis4/report-month", ["B-BR-FIS-WEB-006"], monthCases⟩]

end Abastevo.Fis4Report

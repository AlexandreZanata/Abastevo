import Abastevo.Rules.Fis3Archive

/-! B-BR-FIS-257 and 258: the figures that leave the ledger for the accountant (`docs/enterprise/fiscal/accountant.md`,
`internal/modules/fiscalissuance/domain/accountant/accountant.go`). Amounts are whole centavos of any size. -/

namespace Abastevo.Fis3Accountant

open Lean (Json toJson)
open Abastevo.Fis3Protocol (dayNumber number)
open Abastevo.Fis3Archive (readDay readMonth)

/-! ### The period -/

/-- `ParsePeriod` over months that were read: how many whole months it has. -/
def period (a b : Nat × Nat) : Option Nat :=
  let count : Int := ((b.1 * 12 + b.2 : Nat) : Int) - ((a.1 * 12 + a.2 : Nat) : Int) + 1
  if a.1 < 2000 ∨ 2099 < a.1 ∨ b.1 < 2000 ∨ 2099 < b.1 ∨ count < 1 ∨ 12 < count then none else some count.toNat

/-- A period has both of its ends and every month between them, one to twelve, all in this century. -/
@[rule "B-BR-FIS-257"]
theorem a_period_has_one_to_twelve_whole_months (a b : Nat × Nat) (n : Nat) (h : period a b = some n) :
    1 ≤ n ∧ n ≤ 12 ∧ a.1 * 12 + a.2 + n = b.1 * 12 + b.2 + 1 ∧ 2000 ≤ a.1 ∧ b.1 ≤ 2099 := by
  simp only [period] at h
  split at h
  · simp at h
  · simp only [Option.some.injEq] at h
    omega

/-- The same month at both ends is one month, and the same month of the next year is one too many. -/
@[rule "B-BR-FIS-257"]
theorem the_limits_of_a_period (y m : Nat) (h : 2000 ≤ y ∧ y ≤ 2098) :
    period (y, m) (y, m) = some 1 ∧ period (y, m + 1) (y + 1, m) = some 12 ∧ period (y, m) (y + 1, m) = none := by
  refine ⟨?_, ?_, ?_⟩
  · simp only [period]
    rw [ite_eq_right (by omega)]
    congr 1
    omega
  · simp only [period]
    rw [ite_eq_right (by omega)]
    congr 1
    omega
  · simp only [period]
    rw [ite_eq_left (by omega)]

/-! ### The statement of a month and of a period -/

/-- What the ledger gives for one month. -/
structure Facts where
  gross : Int
  returned : Int
  reversed : Int
  revenue : Int
  cost : Int
  expense : Int
  adjustment : Int
  entries : Int
  deriving DecidableEq, Repr

structure Statement where
  facts : Facts
  grossProfit : Int
  result : Int
  deriving DecidableEq, Repr

/-- `Facts.Resolve`. -/
def Facts.resolve (f : Facts) : Option Statement :=
  if f.gross < 0 ∨ f.returned < 0 ∨ f.reversed < 0 ∨ f.entries < 0 ∨ f.gross - f.returned - f.reversed ≠ f.revenue then
    none
  else some ⟨f, f.revenue - f.cost, f.revenue - f.cost - f.expense + f.adjustment⟩

def Facts.add (a b : Facts) : Facts :=
  ⟨a.gross + b.gross, a.returned + b.returned, a.reversed + b.reversed, a.revenue + b.revenue, a.cost + b.cost,
   a.expense + b.expense, a.adjustment + b.adjustment, a.entries + b.entries⟩

def sum (months : List Facts) : Facts := months.foldr Facts.add ⟨0, 0, 0, 0, 0, 0, 0, 0⟩

/-- `Total`: each month is proved before the sum is. -/
def total (months : List Facts) : Option Statement :=
  if months.all fun f => f.resolve.isSome then (sum months).resolve else none

/-- The statement is what it says: net revenue is gross less returns and reversals, gross profit takes the cost, and the
result takes the expenses and adds the adjustments. -/
@[rule "B-BR-FIS-257"]
theorem a_statement_adds_up (f : Facts) (s : Statement) (h : f.resolve = some s) :
    s.facts = f ∧ s.facts.gross - s.facts.returned - s.facts.reversed = s.facts.revenue ∧
      s.facts.revenue - s.facts.cost = s.grossProfit ∧
      s.grossProfit - s.facts.expense + s.facts.adjustment = s.result ∧
      0 ≤ s.facts.gross ∧ 0 ≤ s.facts.returned ∧ 0 ≤ s.facts.reversed := by
  unfold Facts.resolve at h
  split at h
  · simp at h
  · simp only [Option.some.injEq] at h
    subst h
    simp only [true_and]
    omega

/-- One centavo of difference refuses the month: it is never corrected and never shown. -/
@[rule "B-BR-FIS-257"]
theorem a_month_that_does_not_add_up_is_refused (f : Facts) (h : f.gross - f.returned - f.reversed ≠ f.revenue) :
    f.resolve = none := by
  unfold Facts.resolve
  exact ite_eq_left (.inr (.inr (.inr (.inr h))))

theorem resolved {f : Facts} : f.resolve.isSome = true ↔
    0 ≤ f.gross ∧ 0 ≤ f.returned ∧ 0 ≤ f.reversed ∧ 0 ≤ f.entries ∧ f.gross - f.returned - f.reversed = f.revenue := by
  unfold Facts.resolve
  split <;> simp <;> omega

theorem sum_resolves (months : List Facts) (h : months.all (fun f => f.resolve.isSome) = true) :
    (sum months).resolve.isSome = true := by
  induction months with
  | nil => decide
  | cons f rest ih =>
    simp only [List.all_cons, Bool.and_eq_true] at h
    have a := resolved.mp h.1
    have b := resolved.mp (ih h.2)
    apply resolved.mpr
    simp only [sum, List.foldr_cons, Facts.add] at b ⊢
    omega

/-- One wrong month refuses the whole period, also when two wrong months cancel each other. -/
@[rule "B-BR-FIS-257"]
theorem one_wrong_month_refuses_the_total (months : List Facts) (f : Facts) (own : f ∈ months) (h : f.resolve = none) :
    total months = none := by
  unfold total
  apply ite_eq_right
  intro all
  have := List.all_eq_true.mp all f own
  simp [h] at this

/-- The total of the period is the sum of its months in every line, and it always exists when each month is right. -/
@[rule "B-BR-FIS-257"]
theorem the_total_is_the_sum_of_the_months (months : List Facts) (each : ∀ f ∈ months, f.resolve.isSome = true) :
    ∃ t, total months = some t ∧ t.facts = sum months ∧
      t.grossProfit = ((months.filterMap Facts.resolve).map (·.grossProfit)).sum ∧
      t.result = ((months.filterMap Facts.resolve).map (·.result)).sum := by
  have all : months.all (fun f => f.resolve.isSome) = true := List.all_eq_true.mpr each
  obtain ⟨t, ht⟩ := Option.isSome_iff_exists.mp (sum_resolves months all)
  refine ⟨t, by simp [total, all, ht], (a_statement_adds_up _ _ ht).1, ?_⟩
  have lines (months : List Facts) (each : ∀ f ∈ months, f.resolve.isSome = true) :
      (sum months).revenue - (sum months).cost = ((months.filterMap Facts.resolve).map (·.grossProfit)).sum ∧
        (sum months).revenue - (sum months).cost - (sum months).expense + (sum months).adjustment =
          ((months.filterMap Facts.resolve).map (·.result)).sum := by
    induction months with
    | nil => simp [sum]
    | cons f rest ih =>
      obtain ⟨s, hs⟩ := Option.isSome_iff_exists.mp (each f (by simp))
      obtain ⟨own, _, c, d, _⟩ := a_statement_adds_up f s hs
      obtain ⟨x, y⟩ := ih fun g own => each g (by simp [own])
      rw [List.filterMap_cons_some hs]
      simp only [List.map_cons, List.sum_cons, ← x, ← y]
      rw [own] at c d
      simp only [sum, List.foldr_cons, Facts.add] at c d ⊢
      omega
  have l := lines months each
  obtain ⟨own, _, c, d, _⟩ := a_statement_adds_up _ _ ht
  rw [own] at c d
  omega

/-! ### The age of an open part -/

inductive Bucket
  | notDue | first | second | third | older | undated
  deriving DecidableEq, Repr

namespace Bucket
def all : List Bucket := [.notDue, .first, .second, .third, .older, .undated]
def code : Bucket → String
  | notDue => "NOT_DUE" | first => "DAYS_1_30" | second => "DAYS_31_60" | third => "DAYS_61_90" | older => "OVER_90"
  | undated => "UNDATED"
end Bucket

/-- `BucketOf`, over the days since 1970. No date is a bucket of its own. -/
def bucketOf (due : Option Int) (today : Int) : Bucket :=
  match due with
  | none => .undated
  | some d =>
    if today - d ≤ 0 then .notDue
    else if today - d ≤ 30 then .first
    else if today - d ≤ 60 then .second
    else if today - d ≤ 90 then .third
    else .older

/-- Due today or later is not late. The first bucket ends with the thirtieth day, the second with the sixtieth and the
third with the ninetieth, whole days counted from the due date. -/
@[rule "B-BR-FIS-258"]
theorem the_days_of_each_bucket (d today : Int) :
    (bucketOf (some d) today = .notDue ↔ today ≤ d) ∧
      (bucketOf (some d) today = .first ↔ d + 1 ≤ today ∧ today ≤ d + 30) ∧
      (bucketOf (some d) today = .second ↔ d + 31 ≤ today ∧ today ≤ d + 60) ∧
      (bucketOf (some d) today = .third ↔ d + 61 ≤ today ∧ today ≤ d + 90) ∧
      (bucketOf (some d) today = .older ↔ d + 91 ≤ today) := by
  simp only [bucketOf]
  refine ⟨?_, ?_, ?_, ?_, ?_⟩ <;> (repeat' split) <;> simp <;> omega

/-- A part without a due date is shown as undated on every day, and no other part is. -/
@[rule "B-BR-FIS-258"]
theorem an_undated_part_never_gets_an_age (due : Option Int) (today : Int) :
    bucketOf due today = .undated ↔ due = none := by
  cases due with
  | none => simp [bucketOf]
  | some d => simp only [bucketOf]; (repeat' split) <;> simp

/-! ### The buckets against the balance -/

structure Open where
  bucket : Bucket
  amount : Int
  parts : Int
  deriving DecidableEq, Repr

/-- `Parts.Add` accepts a positive sum of at least one part. -/
def Open.accepted (o : Open) : Bool := decide (1 ≤ o.parts ∧ 0 < o.amount)

def amountOf (b : Bucket) (list : List Open) : Int := ((list.filter (·.bucket = b)).map (·.amount)).sum

def partsOf (b : Bucket) (list : List Open) : Int := ((list.filter (·.bucket = b)).map (·.parts)).sum

/-- `Parts.Side`: every bucket in the fixed order, only when together they are the balance of the accounts. -/
def side (list : List Open) (balance : Int) : Option (List Open) :=
  let good := list.filter Open.accepted
  let shown := Bucket.all.map fun b => Open.mk b (amountOf b good) (partsOf b good)
  if (shown.map (·.amount)).sum = balance then some shown else none

theorem all_buckets_are_everything (list : List Open) :
    ((Bucket.all.map fun b => amountOf b list).sum) = (list.map (·.amount)).sum := by
  induction list with
  | nil => decide
  | cons o rest ih =>
    simp only [Bucket.all, List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, amountOf] at ih ⊢
    obtain ⟨b, a, n⟩ := o
    cases b <;> simp only [List.filter_cons, reduceCtorEq, decide_true, decide_false, ite_true, ite_false,
      Bool.false_eq_true, List.map_cons, List.sum_cons] <;> omega

/-- The buckets are shown exactly when all open parts together are the balance that the accounts give without any date.
A centavo of difference shows nothing. -/
@[rule "B-BR-FIS-258"]
theorem the_buckets_are_the_whole_balance_or_nothing (list : List Open) (balance : Int) :
    (side list balance).isSome = true ↔ ((list.filter Open.accepted).map (·.amount)).sum = balance := by
  have e := all_buckets_are_everything (list.filter Open.accepted)
  unfold side
  simp only [List.map_map, Function.comp_def, ← e]
  split <;> simp_all

/-- What is shown has the six buckets, once each and in their order, and its sum is the balance. -/
@[rule "B-BR-FIS-258"]
theorem every_bucket_is_shown_in_its_order (list shown : List Open) (balance : Int)
    (h : side list balance = some shown) :
    shown.map (·.bucket) = [.notDue, .first, .second, .third, .older, .undated] ∧
      (shown.map (·.amount)).sum = balance := by
  unfold side at h
  simp only at h
  split at h
  · rename_i c
    simp only [Option.some.injEq] at h
    subst h
    exact ⟨by simp [Bucket.all], c⟩
  · simp at h

/-! ### Cases for the code -/

def periodQuestions : List (String × String) :=
  [("2026-12", "2026-12"), ("2026-01", "2026-12"), ("2026-03", "2027-02"), ("2000-01", "2000-01"),
   ("2099-12", "2099-12"),
   ("2026-01", "2027-01"), ("2026-12", "2026-11"), ("1999-12", "2000-01"), ("2099-12", "2100-01"),
   ("2026-1", "2026-12"),
   ("2026-01", "2026-1"), ("2026-13", "2026-13"), ("2026-00", "2026-01"), ("", ""), ("2026-01", ""),
   ("2026-12-01", "2026-12-01"), ("2099-01", "2099-12"), ("2000-01", "2000-12"), ("2026-02", "2027-02"),
   ("2026-12", "2027-01"), ("2026-12", "2027-11"), ("2026-12", "2027-12"), ("2025-12", "2027-01"),
   (" 2026-01", "2026-02")]

def periodCases : Array Json := (periodQuestions.map fun (q : String × String) =>
  vector (Json.mkObj [("from", q.1), ("to", q.2)]) (toJson (match readMonth q.1, readMonth q.2 with
    | some a, some b => (period a b).getD 0
    | _, _ => 0))).toArray

/-- An amount as the ledger writes it: whole centavos, no sign for a positive one and no other spelling. -/
def readAmount (s : String) : Option Int := do
  let cs := s.toList
  let minus := cs.head? = some '-'
  let n ← number (if minus then cs.drop 1 else cs)
  let v : Int := if minus then -(n : Int) else n
  if cs ≠ [] ∧ toString v = s then some v else none

def readFacts (texts : List String) (entries : Int) : Option Facts := do
  match ← texts.mapM readAmount with
  | [a, b, c, d, e, f, g] => some ⟨a, b, c, d, e, f, g, entries⟩
  | _ => none

/-- Gross, returned, reversed, net revenue, cost, expense and adjustment, and then the number of entries. -/
def right : List (List String × Int) :=
  [(["100000", "20000", "5000", "75000", "30000", "10000", "-1500"], 7), (["0", "700", "0", "-700", "-300", "0", "0"],
    1),
   (["92233720368547758079999", "0", "0", "92233720368547758079999", "1", "0", "0"], 1),
   (["0", "0", "0", "0", "0", "0", "0"], 0), (["1", "0", "0", "1", "0", "2", "0"], 1),
   (["5", "0", "5", "0", "0", "0", "3"], 2),
   (["10", "4", "6", "0", "-4", "0", "-9"], 3)]

def wrong : List (List String × Int) :=
  [(["100000", "20000", "5000", "75001", "30000", "10000", "-1500"], 7),
   (["100000", "20000", "5000", "74999", "30000", "10000", "-1500"], 7), (["100", "-50", "150", "0", "0", "0", "0"], 1),
   (["100", "150", "-50", "0", "0", "0", "0"], 1), (["-1", "0", "0", "-1", "0", "0", "0"], 1),
   (["100", "0", "0", "100", "300.00", "0", "0"], 1), (["100", "0", "0", "100", "0", "", "0"], 1),
   (["100", "0", "0", "100", "0", "0", "+1"], 1), (["100", "0", "0", "100", "0", "0", "-0"], 1),
   (["0100", "0", "0", "100", "0", "0", "0"], 1), (["100", "0", "0", "100", "0", "0", "0"], -1),
   (["100", "0", "0", "100", "1e2", "0", "0"], 1), (["100", "0", "0", "100", " 1", "0", "0"], 1),
   (["100", "0", "0", "100", "0", "-", "0"], 1)]

/-- Single months, pairs with a wrong one on either side, two that cancel each other, a whole year and nothing. -/
def statementQuestions : List (List (List String × Int)) :=
  (right ++ wrong).map ([·]) ++ wrong.map (fun w => [right.head!, w]) ++ wrong.map (fun w => [w, right.head!]) ++
    [wrong.take 2, right, [], (right ++ right).take 12]

def Statement.lines (s : Statement) : List Int :=
  [s.facts.gross, s.facts.returned, s.facts.reversed, s.facts.revenue, s.facts.cost, s.grossProfit, s.facts.expense,
   s.facts.adjustment, s.result]

/-- One question is a list of months; a list of one is also asked alone. -/
def statementCases : Array Json := (statementQuestions.map fun (months : List (List String × Int)) =>
  let answer := do total (← months.mapM fun (m : List String × Int) => readFacts m.1 m.2)
  vector (toJson (months.map fun (m : List String × Int) =>
      Json.mkObj [("amounts", toJson m.1), ("entries", toJson m.2)]))
    (match answer with
      | some s => Json.mkObj [("shown", true), ("lines", toJson (s.lines.map toString)),
        ("entries", toJson s.facts.entries)]
      | none => Json.mkObj [("shown", false), ("lines", toJson (List.replicate 9 "")),
        ("entries", toJson (0 : Int))])).toArray

def dues : List String :=
  ["", "2027-03-02", "2027-03-01", "2027-02-28", "2027-01-30", "2027-01-29", "2026-12-31", "2026-12-30", "2026-12-01",
   "2026-11-30", "2025-01-25", "2000-01-01", "2028-02-29", "2027-02-29", "2027-2-01", "2027-13-01", "01/02/2027"]

def todays : List String := ["2027-03-01", "2028-02-29", "2026-12-31", "2000-01-01", "", "today", "2027-02-29"]

def readNumber (s : String) : Option Int := (readDay s).map fun d => dayNumber d.y d.m d.d

/-- The bucket and the days overdue, or nothing for a date that does not exist. -/
def age (due today : String) : Option (Bucket × Int) := do
  let now ← readNumber today
  if due = "" then some (.undated, 0)
  else do
    let day ← readNumber due
    some (bucketOf (some day) now, max 0 (now - day))

def ageCases : Array Json := ((todays.flatMap fun t => dues.map fun d => (d, t)).map fun (q : String × String) =>
  vector (Json.mkObj [("due", q.1), ("today", q.2)]) (match age q.1 q.2 with
    | some (b, n) => Json.mkObj [("bucket", b.code), ("days", toJson n)]
    | none => Json.mkObj [("bucket", ""), ("days", toJson (0 : Int))])).toArray

def readBucket (s : String) : Option Bucket := Bucket.all.find? (·.code == s)

/-- One part as it arrives: refused when the bucket, the amount or the count is not one. -/
def readOpen (q : String × String × Int) : Option Open := do
  let b ← readBucket q.1
  let a ← readAmount q.2.1
  let o : Open := ⟨b, a, q.2.2⟩
  if o.accepted then some o else none

def openQuestions : List (List (String × String × Int) × String) :=
  let mixed := [("OVER_90", "10", 1), ("UNDATED", "40", 1), ("NOT_DUE", "1", 1), ("UNDATED", "50", 1)]
  let each := Bucket.all.zipIdx.map fun (b, i) => (b.code, toString (10 ^ i), (i : Int) + 1)
  (["101", "100", "102", "0", "-101", "", "101.0", "+101", "0101"].map fun balance => (mixed, balance)) ++
    [([], "0"), ([], "1"), ([], "-1"), (each, "111111"), (each, "111110"), (each.reverse, "111111"),
     ([("NOT_DUE", "-1", 1)], "0"), ([("NOT_DUE", "0", 1)], "0"), ([("LATER", "1", 1)], "0"),
     ([("NOT_DUE", "1", 0)], "0"),
     ([("NOT_DUE", "1.5", 1)], "0"), ([("", "1", 1)], "0"), ([("NOT_DUE", "-1", 1)], "-1"),
     ([("NOT_DUE", "5", -1)], "5"),
     ([("DAYS_1_30", "92233720368547758079999", 3), ("DAYS_61_90", "1", 1)], "92233720368547758080000"),
     ([("DAYS_1_30", "7", 2), ("DAYS_1_30", "8", 3), ("DAYS_31_60", "-15", 1)], "15")]

def openCases : Array Json := (openQuestions.map fun (q : List (String × String × Int) × String) =>
  let good := q.1.filterMap readOpen
  let answer := do side good (← readAmount q.2)
  vector (Json.mkObj [("balance", q.2), ("open", toJson (q.1.map fun (p : String × String × Int) =>
      Json.mkObj [("bucket", p.1), ("amount_centavos", p.2.1), ("parts", toJson p.2.2)]))])
    (Json.mkObj [("accepted", toJson (q.1.map fun p => (readOpen p).isSome)),
      ("shown", toJson ((answer.getD []).map fun (o : Open) =>
        Json.mkObj [("bucket", o.bucket.code), ("amount_centavos", toString o.amount),
          ("parts", toJson o.parts)]))])).toArray

def vectors : List Vectors :=
  [⟨"fis3/period", ["B-BR-FIS-257"], periodCases⟩, ⟨"fis3/statement", ["B-BR-FIS-257"], statementCases⟩,
   ⟨"fis3/age", ["B-BR-FIS-258"], ageCases⟩, ⟨"fis3/open-balance", ["B-BR-FIS-258"], openCases⟩]

end Abastevo.Fis3Accountant

import Abastevo.Rules.Fis3Number

/-! B-BR-FIS-151, 155 and the bounds of 157: the table of rates and the steps of the old taxes
(`docs/enterprise/fiscal/tax-calculation.md`, `internal/modules/fiscalissuance/domain/tax/table.go`). Labels are ASCII
here; the code also accepts other printable letters. -/

namespace Abastevo.Fis3Table

open Lean Fis3Number

/-! ### Evidence -/

/-- The shapes of a source that the code tells apart. -/
inductive Source
  | absent | https
  /-- A link without protection, with a name inside, or no link at all. -/
  | http | login | text
  deriving DecidableEq, Repr

structure Evidence where
  act : String
  source : Source
  reviewer : String
  /-- `yyyymmdd`, and 0 when it is absent. -/
  on_ : Nat
  synthetic : Bool
  deriving DecidableEq, Repr

def label (text : String) (limit : Nat) : Bool :=
  !text.isEmpty && decide (text.length ≤ limit) && text.toList.head? != some ' ' && text.toList.getLast? != some ' ' &&
    text.toList.all fun c => decide (32 ≤ c.toNat) && decide (c.toNat ≤ 126)

def Evidence.check (e : Evidence) (rehearsal : Bool) (field : String) : Answer Unit :=
  if !label e.act 200 then refuse "INVALID_INPUT" (field ++ ".act")
  else if e.synthetic then
    if e.reviewer ≠ "" ∨ e.on_ ≠ 0 ∨ (e.source ≠ .absent ∧ e.source ≠ .https) then
      refuse "INVALID_INPUT" (field ++ ".evidence")
    else if !rehearsal then refuse "UNREVIEWED" (field ++ ".evidence") else .ok ()
  else if e.source ≠ .https ∨ label e.reviewer 120 = false ∨ validDate e.on_ = false then
    refuse "UNREVIEWED" (field ++ ".evidence")
  else .ok ()

/-- What a person reviewed: a link, who and when. -/
def Evidence.reviewed (e : Evidence) : Prop :=
  e.synthetic = false ∧ e.source = .https ∧ e.reviewer ≠ "" ∧ validDate e.on_ = true

theorem label_some {text : String} {limit : Nat} (h : label text limit = true) : text ≠ "" := by
  intro e; subst e; simp [label] at h

theorem ordinary_evidence {e : Evidence} {field : String} (h : e.check false field = .ok ()) : e.reviewed := by
  simp only [Evidence.check, refuse] at h
  split at h
  · cases h
  split at h
  · split at h
    · cases h
    · simp at h
  · split at h
    · cases h
    · rename_i a b c
      simp only [not_or, Bool.not_eq_true, Bool.not_eq_false, Decidable.not_not] at b c
      exact ⟨b, c.1, label_some c.2.1, c.2.2⟩

theorem rehearsal_evidence {e : Evidence} {field : String} (h : e.check true field = .ok ()) :
    e.reviewed ∨ (e.synthetic = true ∧ e.reviewer = "" ∧ e.on_ = 0) := by
  simp only [Evidence.check, refuse] at h
  split at h
  · cases h
  split at h
  · split at h
    · cases h
    · rename_i a b c
      simp only [not_or, Decidable.not_not] at c
      exact .inr ⟨b, c.1, c.2.1⟩
  · split at h
    · cases h
    · rename_i a b c
      simp only [not_or, Bool.not_eq_true, Bool.not_eq_false, Decidable.not_not] at b c
      exact .inl ⟨b, c.1, label_some c.2.1, c.2.2⟩

/-! ### A row -/

structure Row where
  tax : String
  jurisdiction : String
  subject : String
  since : Nat
  until_ : Nat
  rate : Int
  less : Int := 0
  unit : String := ""
  unitRate : Int := 0
  transition : String := ""
  deduction : Bool := false
  benefit : Bool := false
  withholding : Bool := false
  exempt : Bool := false
  evidence : Evidence
  deriving DecidableEq, Repr

def onePercent : Int := 1000000

def digits (text : String) (width : Nat) : Bool :=
  decide (text.length = width) && text.toList.all (·.isDigit)

def transitions (t : String) : Bool := decide (t = "STATUTORY") || decide (t = "ADJUSTED")

def Row.municipal (r : Row) : Bool := r.deduction || r.benefit || r.withholding || r.exempt

/-- Tenths of an old tax that are in force in the year. -/
def step (date : Nat) : Int := if date / 10000 = 2029 then 9 else if date / 10000 = 2030 then 8 else 10

/-- The least rate of a city: 2%, and for a rate that is already adjusted the step of 2% on the first day of the row,
which is the highest of its days. -/
def Row.floor (r : Row) : Int :=
  if r.transition = "ADJUSTED" then 2 * onePercent / 10 * step r.since else 2 * onePercent

def Row.shape (r : Row) : Bool := match r.tax with
  | "CBS" => decide (r.jurisdiction = "BR") && !r.municipal && decide (r.transition = "")
  | "IBS_STATE" => digits r.jurisdiction 2 && !r.municipal && decide (r.transition = "")
  | "IBS_CITY" => digits r.jurisdiction 7 && !r.municipal && decide (r.transition = "")
  | "ICMS" => digits r.jurisdiction 2 && !r.municipal && transitions r.transition
  | "ISS" => digits r.jurisdiction 7 && decide (r.subject ≠ "") && transitions r.transition &&
      decide (r.rate ≤ 5 * onePercent) &&
      (r.exempt || decide (r.floor ≤ r.rate))
  | _ => false

def Row.valid (r : Row) : Bool :=
  validDate r.since && validDate r.until_ && decide (r.since ≤ r.until_) &&
    decide (0 ≤ r.rate ∧ r.rate ≤ whole) && decide (0 ≤ r.unitRate ∧ r.unitRate ≤ 1000000000000) &&
    decide (0 ≤ r.less ∧ r.less ≤ r.rate) && (decide (r.less = 0) || decide (r.tax = "CBS")) &&
    (decide (r.subject = "") || label r.subject 40) &&
    (if r.unit = "" then decide (r.unitRate = 0)
     else decide (r.tax = "CBS") && decide (r.subject ≠ "") && label r.unit 6 && decide (r.rate = 0) &&
       decide (r.unitRate ≠ 0)) && r.shape

/-- The rate of the service tax of a city is at most 5%, and at least 2% unless the row says that the floor does not
apply. The word ADJUSTED lowers that floor only for a row that starts in 2029, to 1.8%, or in 2030, to 1.6%: before 2029
there is no step, and after 2030 no date is calculated, so there it changes nothing. -/
@[rule "B-BR-FIS-157"]
theorem a_city_rate_is_between_two_and_five_percent (r : Row) (h : r.valid = true) (iss : r.tax = "ISS") :
    r.rate ≤ 5 * onePercent ∧ (r.exempt = false →
      (r.transition = "STATUTORY" ∨ r.since / 10000 < 2029 ∨ 2030 < r.since / 10000 → 2 * onePercent ≤ r.rate) ∧
      (r.since / 10000 < 2030 → 1800000 ≤ r.rate) ∧ 1600000 ≤ r.rate) := by
  simp only [Row.valid, Row.shape, iss, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at h
  refine ⟨h.2.1.2, fun e => ?_⟩
  have x : r.floor ≤ r.rate := h.2.2.resolve_left (by simp [e])
  by_cases a : r.transition = "ADJUSTED"
  · simp only [Row.floor, a, ite_true, step, onePercent] at x ⊢
    refine ⟨fun s => ?_, fun s => ?_, ?_⟩
    · have : r.since / 10000 < 2029 ∨ 2030 < r.since / 10000 := s.resolve_left (by decide)
      split at x <;> (try split at x) <;> omega
    · split at x <;> (try split at x) <;> omega
    · split at x <;> (try split at x) <;> omega
  · simp only [Row.floor, a, ite_false, onePercent] at x ⊢
    exact ⟨fun _ => x, fun _ => by omega, by omega⟩

/-! ### The table (B-BR-FIS-151) -/

def Row.same (r s : Row) : Bool :=
  decide (r.tax = s.tax) && decide (r.jurisdiction = s.jurisdiction) && decide (r.subject = s.subject)

def Row.overlaps (r s : Row) : Bool := decide (r.since ≤ s.until_) && decide (s.since ≤ r.until_)

def Row.covers (r : Row) (date : Nat) : Bool := decide (r.since ≤ date) && decide (date ≤ r.until_)

def admit (rehearsal : Bool) (before : List Row) (r : Row) : Answer Unit :=
  if !r.valid then refuse "INVALID_INPUT" "rate"
  else match r.evidence.check rehearsal "rate" with
    | .error e => .error e
    | .ok _ => if before.any (fun s => r.same s && r.overlaps s) then refuse "OVERLAPPING_VALIDITY" "rate" else .ok ()

def build (rehearsal : Bool) (before : List Row) : List Row → Answer (List Row)
  | [] => .ok before
  | r :: rest => match admit rehearsal before r with
    | .error e => .error e
    | .ok _ => build rehearsal (before ++ [r]) rest

def look (rows : List Row) (tax jurisdiction subject : String) (date : Nat) : Answer Row :=
  match rows.find? fun r => decide (r.tax = tax) && decide (r.jurisdiction = jurisdiction) &&
      decide (r.subject = subject) && r.covers date with
  | some r => .ok r
  | none => refuse "NO_RATE" tax

/-- Two rows of one key never share a day. -/
def apart (r s : Row) : Prop := ¬(r.same s = true ∧ r.overlaps s = true)

theorem apart_symm {r s : Row} (h : apart r s) : apart s r := by
  simp only [apart, Row.same, Row.overlaps, Bool.and_eq_true, decide_eq_true_eq] at h ⊢
  rintro ⟨⟨⟨a, b⟩, c⟩, d, e⟩
  exact h ⟨⟨⟨a.symm, b.symm⟩, c.symm⟩, e, d⟩

theorem admit_ok {rehearsal : Bool} {before : List Row} {r : Row} (h : admit rehearsal before r = .ok ()) :
    r.valid = true ∧ r.evidence.check rehearsal "rate" = .ok () ∧ ∀ s ∈ before, apart r s := by
  simp only [admit, refuse] at h
  split at h
  · cases h
  rename_i valid
  split at h
  · cases h
  · rename_i ok
    split at h
    · cases h
    · rename_i none_
      refine ⟨by simpa using valid, ok, fun s m x => none_ (List.any_eq_true.mpr ⟨s, m, by simp [x.1, x.2]⟩)⟩

theorem build_ok {rehearsal : Bool} (rows : List Row) : ∀ {before table : List Row},
    build rehearsal before rows = .ok table →
    (before.Pairwise apart ∧ ∀ r ∈ before, r.valid = true ∧ r.evidence.check rehearsal "rate" = .ok ()) →
    table = before ++ rows ∧ table.Pairwise apart ∧
      ∀ r ∈ table, r.valid = true ∧ r.evidence.check rehearsal "rate" = .ok () := by
  induction rows with
  | nil => intro before table h good; cases h; exact ⟨by simp, good⟩
  | cons r rest ih =>
    intro before table h good
    simp only [build] at h
    split at h
    · cases h
    rename_i ok
    obtain ⟨valid, evidence, far⟩ := admit_ok ok
    have := ih h ⟨List.pairwise_append.mpr ⟨good.1, List.pairwise_singleton _ _, fun a m b n => by
        rw [List.mem_singleton] at n; subst n; exact apart_symm (far a m)⟩, fun a m => by
        rcases List.mem_append.mp m with m | m
        · exact good.2 a m
        · rw [List.mem_singleton] at m; subst m; exact ⟨valid, evidence⟩⟩
    rw [List.append_assoc] at this
    exact this

theorem apart_or_equal {l : List Row} (h : l.Pairwise apart) : ∀ {a b : Row}, a ∈ l → b ∈ l → ¬apart a b → a = b := by
  induction h with
  | nil => intro a b m; cases m
  | cons far _ ih =>
    intro a b ma mb n
    rcases List.mem_cons.mp ma with ea | ia
    · rcases List.mem_cons.mp mb with eb | ib
      · rw [ea, eb]
      · rw [ea] at n; exact absurd (far b ib) n
    · rcases List.mem_cons.mp mb with eb | ib
      · rw [eb] at n; exact absurd (apart_symm (far a ia)) n
      · exact ih ia ib n

/-- In an accepted table a key has one row at most on a day, wherever the rows are: the order of the table never
decides a rate. -/
@[rule "B-BR-FIS-151"]
theorem a_key_has_one_row_on_a_day {rehearsal : Bool} {rows table : List Row}
    (h : build rehearsal [] rows = .ok table) (r s : Row) (hr : r ∈ table) (hs : s ∈ table)
    (key : r.tax = s.tax ∧ r.jurisdiction = s.jurisdiction ∧ r.subject = s.subject) (date : Nat)
    (cr : r.covers date = true) (cs : s.covers date = true) : r = s := by
  have pair := (build_ok rows h ⟨.nil, by simp⟩).2.1
  refine apart_or_equal pair hr hs ?_
  simp only [Row.covers, Bool.and_eq_true, decide_eq_true_eq] at cr cs
  simp only [apart, Row.same, Row.overlaps, Bool.and_eq_true, decide_eq_true_eq, Decidable.not_not]
  exact ⟨⟨⟨key.1, key.2.1⟩, key.2.2⟩, by omega, by omega⟩

/-- A rate that is found is of this tax, this place, this subject and this day. There is no other row to fall back
to: not another subject, not another city and not the last rate that was known. -/
@[rule "B-BR-FIS-151"]
theorem a_rate_is_of_the_exact_key_and_day {rows : List Row} {tax jurisdiction subject : String} {date : Nat} {r : Row}
    (h : look rows tax jurisdiction subject date = .ok r) :
    r ∈ rows ∧ r.tax = tax ∧ r.jurisdiction = jurisdiction ∧ r.subject = subject ∧ r.since ≤ date ∧
      date ≤ r.until_ := by
  simp only [look, refuse] at h
  split at h
  · rename_i f
    cases h
    have := List.find?_some f
    simp only [Row.covers, Bool.and_eq_true, decide_eq_true_eq] at this
    exact ⟨List.mem_of_find?_eq_some f, this.1.1.1, this.1.1.2, this.1.2, this.2.1, this.2.2⟩
  · cases h

/-- A gap means no calculation, and a row that covers the day is always the one that answers. -/
@[rule "B-BR-FIS-151"]
theorem a_gap_is_refused_and_a_covering_row_is_found {rehearsal : Bool} {rows table : List Row}
    (built : build rehearsal [] rows = .ok table) (tax jurisdiction subject : String) (date : Nat) :
    (∀ r ∈ table, r.tax = tax → r.jurisdiction = jurisdiction → r.subject = subject → r.covers date = true →
      look table tax jurisdiction subject date = .ok r) ∧
    ((∀ r ∈ table, ¬(r.tax = tax ∧ r.jurisdiction = jurisdiction ∧ r.subject = subject ∧ r.covers date = true)) →
      look table tax jurisdiction subject date = refuse "NO_RATE" tax) := by
  constructor
  · intro r m a b c d
    cases e : look table tax jurisdiction subject date with
    | ok s =>
      obtain ⟨n, a', b', c', d', e'⟩ := a_rate_is_of_the_exact_key_and_day e
      rw [a_key_has_one_row_on_a_day built s r n m ⟨a'.trans a.symm, b'.trans b.symm, c'.trans c.symm⟩ date
        (by simp [Row.covers, d', e']) d]
    | error x =>
      simp only [look, refuse] at e
      split at e
      · cases e
      · rename_i f
        exact absurd (List.find?_eq_none.mp f r m) (by simp [a, b, c, d])
  · intro none_
    cases e : look table tax jurisdiction subject date with
    | ok s =>
      obtain ⟨n, a', b', c', d', e'⟩ := a_rate_is_of_the_exact_key_and_day e
      exact absurd ⟨a', b', c', by simp [Row.covers, d', e']⟩ (none_ s n)
    | error x =>
      simp only [look, refuse] at e ⊢
      split at e
      · cases e
      · exact e.symm

/-- The ordinary constructor takes a table only when a person reviewed every row of it: one row of a rehearsal refuses
the whole table. A rehearsal row never claims a reviewer or a date of review. -/
@[rule "B-BR-FIS-151"]
theorem an_ordinary_table_holds_only_reviewed_rows {rows table : List Row} :
    (build false [] rows = .ok table → ∀ r ∈ rows, r.evidence.reviewed) ∧
    (build true [] rows = .ok table → ∀ r ∈ rows, r.evidence.reviewed ∨
      (r.evidence.synthetic = true ∧ r.evidence.reviewer = "" ∧ r.evidence.on_ = 0)) := by
  constructor <;> intro h r m <;> obtain ⟨same, _, all⟩ := build_ok rows h ⟨.nil, by simp⟩ <;>
    rw [List.nil_append] at same <;> subst same
  · exact ordinary_evidence (all r m).2
  · exact rehearsal_evidence (all r m).2

/-! ### The steps of the old taxes (B-BR-FIS-155) -/

/-- Only a rate that still has the value of its statute takes the step of the year. -/
def tenths (transition : String) (date : Nat) : Int := if transition = "STATUTORY" then step date else 10

def scaled (r : Row) (date : Nat) : Answer Int :=
  match divide ((r.rate - r.less) * tenths r.transition date) 10 .exact with
  | .ok v => .ok v
  | .error e => .error ⟨e.code, r.tax ++ ".rate"⟩

def legacy (rows : List Row) (tax jurisdiction subject : String) (date : Nat) : Answer Int :=
  match checkDate date with
  | .error e => .error e
  | .ok _ =>
    if tax ≠ "ICMS" ∧ tax ≠ "ISS" then refuse "INVALID_INPUT" "tax"
    else match look rows tax jurisdiction subject date with
      | .error e => .error e
      | .ok r => scaled r date

/-- A statutory rate is worth nine tenths in 2029, eight tenths in 2030 and all of it before. A rate that the city or
the State already adjusted is never scaled again. The answer is exact: a rate that would lose a decimal is refused. -/
@[rule "B-BR-FIS-155"]
theorem the_step_is_applied_once_and_exactly {rehearsal : Bool} {rows table : List Row}
    (built : build rehearsal [] rows = .ok table) {tax jurisdiction subject : String} {date : Nat} {v : Int}
    (h : legacy table tax jurisdiction subject date = .ok v) :
    ∃ r ∈ table, r.tax = tax ∧ r.jurisdiction = jurisdiction ∧ r.subject = subject ∧ r.covers date = true ∧
      (r.transition = "ADJUSTED" → v = r.rate) ∧ (r.transition = "STATUTORY" →
        (date / 10000 < 2029 → v = r.rate) ∧ (date / 10000 = 2029 → 10 * v = 9 * r.rate) ∧
        (date / 10000 = 2030 → 10 * v = 8 * r.rate)) := by
  simp only [legacy, refuse] at h
  split at h
  · cases h
  rename_i ok
  have range : 20260101 ≤ date ∧ date ≤ 20301231 := by
    simp only [checkDate, refuse] at ok
    split at ok
    · cases ok
    split at ok
    · cases ok
    · omega
  split at h
  · cases h
  rename_i own
  split at h
  · cases h
  rename_i r e
  obtain ⟨m, a, b, c, d1, d2⟩ := a_rate_is_of_the_exact_key_and_day e
  have less : r.less = 0 := by
    have := ((build_ok rows built ⟨.nil, by simp⟩).2.2 r m).1
    simp only [Row.valid, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at this
    rcases this.1.1.1.2 with x | x
    · exact x
    · rw [a] at x; subst x; exact absurd ⟨by decide, by decide⟩ own
  simp only [scaled] at h
  split at h
  · rename_i w q
    cases h
    have q := an_exact_division_loses_nothing q
    rw [less] at q
    refine ⟨r, m, a, b, c, by simp [Row.covers, d1, d2], fun t => ?_, fun t => ⟨fun y => ?_, fun y => ?_, fun y => ?_⟩⟩
    · rw [show tenths r.transition date = 10 by rw [t]; simp [tenths]] at q; omega
    · rw [show tenths r.transition date = 10 by
        simp only [tenths, step, t, ite_true]; rw [ite_eq_right (by omega), ite_eq_right (by omega)]] at q; omega
    · rw [show tenths r.transition date = 9 by
        simp only [tenths, step, t, ite_true]; rw [ite_eq_left (by omega)]] at q; omega
    · rw [show tenths r.transition date = 8 by
        simp only [tenths, step, t, ite_true]; rw [ite_eq_right (by omega), ite_eq_left (by omega)]] at q; omega
  · cases h

/-- The step gives no rate to another tax, and outside the five years of the calendar it gives none at all. -/
@[rule "B-BR-FIS-155"]
theorem the_step_creates_no_other_rate (rows : List Row) (tax jurisdiction subject : String) (date : Nat) (v : Int)
    (h : legacy rows tax jurisdiction subject date = .ok v) :
    (tax = "ICMS" ∨ tax = "ISS") ∧ 20260101 ≤ date ∧ date ≤ 20301231 := by
  simp only [legacy, refuse] at h
  split at h
  · cases h
  rename_i ok
  split at h
  · cases h
  rename_i own
  refine ⟨by by_cases x : tax = "ICMS" <;> by_cases y : tax = "ISS" <;> simp_all, ?_⟩
  simp only [checkDate, refuse] at ok
  split at ok
  · cases ok
  split at ok
  · cases ok
  · omega

/-- Both words lead to one floor: on every day the rate that is applied is at least the step of that day on 2%, so a
row that is already adjusted never gives less than its statute could. -/
@[rule "B-BR-FIS-157"]
theorem the_applied_city_rate_keeps_the_step_of_two_percent {rehearsal : Bool} {rows table : List Row}
    (built : build rehearsal [] rows = .ok table) {jurisdiction subject : String} {date : Nat} {v : Int}
    (h : legacy table "ISS" jurisdiction subject date = .ok v) :
    ∃ r ∈ table, r.tax = "ISS" ∧ r.jurisdiction = jurisdiction ∧ r.subject = subject ∧ r.covers date = true ∧
      (r.exempt = false → 2 * onePercent * step date ≤ 10 * v) := by
  have range := (the_step_creates_no_other_rate table "ISS" jurisdiction subject date v h).2
  obtain ⟨r, m, a, b, c, d, adjusted, statutory⟩ := the_step_is_applied_once_and_exactly built h
  refine ⟨r, m, a, b, c, d, fun e => ?_⟩
  have valid := ((build_ok rows built ⟨.nil, by simp⟩).2.2 r m).1
  simp only [Row.valid, Row.shape, a, transitions, Bool.and_eq_true, Bool.or_eq_true, decide_eq_true_eq] at valid
  have x : r.floor ≤ r.rate := valid.2.2.resolve_left (by simp [e])
  simp only [Row.covers, Bool.and_eq_true, decide_eq_true_eq] at d
  rcases valid.2.1.1.2 with t | t
  · obtain ⟨before, first, second⟩ := statutory t
    simp only [Row.floor, t, show ("STATUTORY" : String) ≠ "ADJUSTED" by decide, ite_false, onePercent] at x
    simp only [step, onePercent]
    split
    · have := first (by omega); omega
    · split
      · have := second (by omega); omega
      · have := before (by omega); omega
  · have same := adjusted t
    simp only [Row.floor, t, ite_true, step, onePercent] at x
    simp only [step, onePercent]
    split <;> (try split) <;> split at x <;> (try split at x) <;> omega

/-! ### Cases for the code -/

def Source.text_ : Source → String
  | .absent => "" | .https => "https" | .http => "http" | .login => "login" | .text => "text"

def Evidence.json (e : Evidence) : Json := Json.mkObj [("act", e.act), ("source", e.source.text_),
  ("reviewer", e.reviewer), ("reviewed_on", e.on_), ("synthetic", e.synthetic)]

def Row.json (r : Row) : Json := Json.mkObj [("tax", r.tax), ("jurisdiction", r.jurisdiction), ("subject", r.subject),
  ("from", r.since), ("until", r.until_), ("rate", r.rate), ("less", r.less), ("unit", r.unit),
  ("unit_rate", r.unitRate),
  ("transition", r.transition), ("deduction", r.deduction), ("benefit", r.benefit), ("withholding", r.withholding),
  ("floor_exempt", r.exempt), ("evidence", r.evidence.json)]

def rehearsed : Evidence := ⟨"Synthetic act 1", .absent, "", 0, true⟩
def seen : Evidence := ⟨"Synthetic act 2", .https, "Reviewer A", 20261201, false⟩

def rowCase (rehearsal : Bool) (r : Row) : Json :=
  vector (Json.mkObj [("rehearsal", rehearsal), ("row", r.json)]) (Json.str (match build rehearsal [] [r] with
    | .ok _ => ""
    | .error e => e.code ++ " " ++ e.field))

def rowCases : Array Json :=
  let icms : Row :=
    { tax := "ICMS", jurisdiction := "51", subject := "", since := 20260101, until_ := 20301231, rate := 17000000,
      transition := "STATUTORY", evidence := rehearsed }
  let cbs : Row := { icms with tax := "CBS", jurisdiction := "BR", transition := "", rate := 900000 }
  let iss : Row := { icms with tax := "ISS", jurisdiction := "5107925", subject := "010101", rate := 3000000 }
  let fuel : Row := { cbs with subject := "FUEL-A", rate := 0, unit := "L", unitRate := 250000 }
  let rows : List Row :=
    [icms, cbs, iss, fuel, { icms with since := 20260102, until_ := 20260101 }, { icms with since := 20260230 },
      { icms with until_ := 20270229 }, { icms with since := 20250101, until_ := 20250101 }] ++
    ([-1, 0, 1, whole, whole + 1] : List Int).map (fun x => { icms with rate := x }) ++
    ([-1, 0, 899999, 900000, 900001] : List Int).map (fun x => { cbs with less := x }) ++
    [{ icms with less := 1 }, { iss with less := 1 }] ++
    ([-1, 0, 1, 1000000000000, 1000000000001] : List Int).map (fun x => { fuel with unitRate := x }) ++
    [{ fuel with rate := 1 }, { fuel with subject := "" }, { fuel with unit := "" }, { fuel with unit := "LITROS" },
      { fuel with unit := "LITROS7" }, { fuel with unit := " L" }, { icms with unit := "L", rate := 0, unitRate := 5 },
      { cbs with unitRate := 5 }] ++
    ["CBS", "IBS_STATE", "IBS_CITY", "ICMS", "ISS", "IRPJ", "PIS_PASEP", "", "cbs"].flatMap (fun tax =>
      ["BR", "51", "5107925", "5A", "510792", ""].flatMap fun place => ["", "STATUTORY", "ADJUSTED", "OTHER"].map
        fun t =>
          { icms with tax := tax, jurisdiction := place, transition := t, subject := "010101", rate := 3000000 }) ++
    [true, false].flatMap (fun e => ["STATUTORY", "ADJUSTED"].flatMap fun t =>
      ([0, 1999999, 2000000, 4999999, 5000000, 5000001] : List Int).map fun x =>
        { iss with exempt := e, transition := t, rate := x }) ++
    -- The floor of an adjusted rate follows the first day of its row, and that of a statutory rate never moves.
    ([(20250101, 2000000), (20281231, 2000000), (20290101, 1800000), (20291231, 1800000), (20300101, 1600000),
      (20301231, 1600000), (20310101, 2000000)] : List (Nat × Int)).flatMap (fun (day, floor) =>
        ([floor - 1, floor] : List Int).map (fun x =>
          { iss with transition := "ADJUSTED", since := day, until_ := 20311231, rate := x }) ++
        [{ iss with since := day, until_ := 20311231, rate := 1999999 },
          { iss with since := day, until_ := 20311231, rate := 2000000 }]) ++
    [{ iss with subject := "" }, { iss with deduction := true, benefit := true, withholding := true },
      { icms with deduction := true }, { icms with exempt := true }, { cbs with benefit := true },
      { cbs with withholding := true }, { icms with subject := "A B" }, { icms with subject := " A" },
      { icms with subject := "A " }, { icms with subject := "A\n" },
      { icms with subject := String.ofList (List.replicate 40 'A') },
      { icms with subject := String.ofList (List.replicate 41 'A') }]
  let proofs : List Evidence :=
    [seen, rehearsed, { seen with source := .absent }, { seen with source := .http }, { seen with source := .login },
      { seen with source := .text }, { seen with reviewer := "" }, { seen with reviewer := " A" },
      { seen with reviewer := String.ofList (List.replicate 120 'A') },
      { seen with reviewer := String.ofList (List.replicate 121 'A') }, { seen with on_ := 0 },
      { seen with on_ := 20260230 }, { seen with act := "" },
      { seen with act := String.ofList (List.replicate 200 'A') },
      { seen with act := String.ofList (List.replicate 201 'A') }, { seen with synthetic := true },
      { rehearsed with source := .https }, { rehearsed with source := .http },
      { rehearsed with reviewer := "Reviewer A" },
      { rehearsed with on_ := 20261201 }, { rehearsed with act := "" }, { rehearsed with synthetic := false }]
  (rows.map (rowCase true) ++ [true, false].flatMap fun rehearsal => proofs.map fun e =>
    rowCase rehearsal { icms with evidence := e }).toArray

/-- A table of old taxes and of the city tax, and one that is refused. -/
def tables : List (List Row) :=
  let icms (since until_ : Nat) (rate : Int) (transition : String := "STATUTORY") (subject : String := "") : Row :=
    { tax := "ICMS", jurisdiction := "51", subject := subject, since := since, until_ := until_, rate := rate,
      transition := transition, evidence := rehearsed }
  let iss (city : String) (rate : Int) (transition : String) (since : Nat := 20260101) : Row :=
    { tax := "ISS", jurisdiction := city, subject := "010101", since := since, until_ := 20301231, rate := rate,
      transition := transition, evidence := rehearsed }
  [[],
    [icms 20260101 20280630 17000000, icms 20280702 20301231 19500000,
     icms 20260101 20301231 12000001 "STATUTORY" "FOOD",
      { (icms 20260101 20301231 18000000) with jurisdiction := "35" }, iss "5107925" 3000000 "STATUTORY",
      iss "5107958" 2500000 "ADJUSTED", iss "5107941" 1800000 "ADJUSTED" 20290101],
    [icms 20280702 20301231 19500000, icms 20260101 20280702 17000000],
    [icms 20260101 20260101 17000000, icms 20260102 20260102 16000000, icms 20260101 20260101 15000000]]

def look_ (rows : List Row) (tax jurisdiction subject : String) (date : Nat) : Answer Int :=
  match build true [] rows with
  | .error e => .error e
  | .ok t => (look t tax jurisdiction subject date).map (·.rate)

/-- One table and many questions. -/
def asked (rows : List Row) (ask : List Row → String → String → String → Nat → Answer Int)
    (keys : List (String × String × String)) (dates : List Nat) : Json :=
  let questions := keys.flatMap fun (tax, place, subject) => dates.map fun date => (tax, place, subject, date)
  vector (Json.mkObj [("rows", Json.arr (rows.map Row.json).toArray), ("questions", Json.arr (questions.map fun
      (tax, place, subject, date) => Json.mkObj [("tax", tax), ("jurisdiction", place), ("subject", subject),
        ("date", date)]).toArray)])
    (Json.arr (questions.map fun (tax, place, subject, date) => answer 0 (ask rows tax place subject date)).toArray)

def tableCases : Array Json := (tables.map fun rows => asked rows look_
  [("ICMS", "51", ""), ("ICMS", "51", "FOOD"), ("ICMS", "35", ""), ("ICMS", "35", "FOOD"), ("ICMS", "33", ""),
    ("ISS", "5107925", "010101"), ("ISS", "5107925", ""), ("ISS", "51", "")]
  [20251231, 20260101, 20260102, 20280630, 20280701, 20280702, 20301231, 20310101]).toArray

def legacyCases : Array Json := (tables.drop 1 |>.take 1 |>.map fun rows => asked rows legacy
  [("ICMS", "51", ""), ("ICMS", "51", "FOOD"), ("ICMS", "35", ""), ("ISS", "5107925", "010101"),
    ("ISS", "5107958", "010101"), ("ISS", "5107941", "010101"), ("IBS_STATE", "51", ""), ("CBS", "BR", "")]
  [20251231, 20260101, 20260230, 20270601, 20280701, 20281231, 20290101, 20290630, 20291231, 20300101, 20301231,
    20310101]).toArray

def vectors : List Vectors := [⟨"fis3/rate-row", ["B-BR-FIS-151", "B-BR-FIS-157"], rowCases⟩,
  ⟨"fis3/rate-table", ["B-BR-FIS-151"], tableCases⟩, ⟨"fis3/legacy", ["B-BR-FIS-155"], legacyCases⟩]

end Abastevo.Fis3Table

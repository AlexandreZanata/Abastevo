import Abastevo.Kernel.Contract

/-! Maintenance: when a plan is due and what a work order needs (`docs/enterprise/modules/maintenance.md`). -/

namespace Abastevo.FuelingsMaintenance

open Lean

/-! ### When a plan is due (BR-MAINT-001, BR-MAINT-004). A day is a number of days. -/

inductive Due | upcoming | due | overdue
  deriving DecidableEq, Repr

def Due.code : Due → String | upcoming => "UPCOMING" | due => "DUE" | overdue => "OVERDUE"

inductive Kind | distance | hours | time
  deriving DecidableEq, Repr

def Kind.code : Kind → String | distance => "DISTANCE" | hours => "HOURS" | time => "TIME"

/-- A distance or hour trigger: without `current` its usage is unknown. -/
structure Usage where
  interval : Int
  lead : Option Int
  baseline : Option Int
  current : Option Int

/-- A trigger in calendar days. -/
structure Days where
  interval : Int
  lead : Option Int

structure Plan where
  distance : Option Usage := none
  hours : Option Usage := none
  time : Option Days := none
  baselineDay : Int := 0

/-- One trigger with a known usage: what is left and from when it warns. -/
structure Trigger where
  kind : Kind
  remaining : Int
  lead : Int

def Usage.valid (u : Usage) : Bool :=
  match u.lead, u.baseline with
  | some lead, some _ => decide (0 < u.interval) && decide (0 < lead) && decide (lead ≤ u.interval)
  | _, _ => false

def Days.valid (d : Days) : Bool := match d.lead with | some lead => decide (0 < lead) | none => false

/-- `PlanSpec.Validate`. -/
def Plan.valid (p : Plan) : Bool :=
  (p.distance.isSome || p.hours.isSome || p.time.isSome) &&
    p.distance.all Usage.valid && p.hours.all Usage.valid && p.time.all Days.valid

def Usage.trigger (k : Kind) (u : Usage) : Option Trigger :=
  match u.lead, u.baseline, u.current with
  | some lead, some base, some now => some ⟨k, u.interval - (now - base), lead⟩
  | _, _, _ => none

def Days.trigger (baseline today : Int) (d : Days) : Option Trigger :=
  d.lead.map fun lead => ⟨.time, baseline + max d.interval 0 - today, lead⟩

/-- The triggers that a plan can evaluate today. -/
def Plan.triggers (p : Plan) (today : Int) : List Trigger :=
  [p.distance.bind (·.trigger .distance), p.hours.bind (·.trigger .hours),
    p.time.bind (·.trigger p.baselineDay today)].filterMap id

/-- One trigger alone: the due value itself is still inside the warning. -/
def Trigger.state (t : Trigger) : Due :=
  if t.remaining < 0 then .overdue else if t.remaining ≤ t.lead then .due else .upcoming

def rank : Due → Nat | .upcoming => 1 | .due => 2 | .overdue => 3

structure Verdict where
  state : Due := .upcoming
  decides : Option Kind := none
  deriving DecidableEq

def advance (v : Verdict) (t : Trigger) : Verdict :=
  if rank v.state < rank t.state then ⟨t.state, some t.kind⟩ else v

def verdict (l : List Trigger) : Verdict := l.foldl advance {}

/-- `plan.Evaluate`, without the projection of a day. -/
def evaluate (p : Plan) (today : Int) : Option Verdict :=
  if p.valid then some (verdict (p.triggers today)) else none

theorem rank_injective (a b : Due) (h : rank a = rank b) : a = b := by cases a <;> cases b <;> simp_all [rank]

theorem advance_rank (v : Verdict) (t : Trigger) : rank (advance v t).state = max (rank v.state) (rank t.state) := by
  simp only [advance]
  split
  · show rank t.state = _; omega
  · omega

/-- The verdict is at least as severe as every trigger, and one of them has it. -/
theorem fold_is_the_worst (l : List Trigger) (v : Verdict) :
    rank v.state ≤ rank (l.foldl advance v).state ∧ (∀ t ∈ l, rank t.state ≤ rank (l.foldl advance v).state) ∧
      (l.foldl advance v = v ∨ ∃ t ∈ l, (l.foldl advance v).state = t.state ∧
        (l.foldl advance v).decides = some t.kind) := by
  induction l generalizing v with
  | nil => simp
  | cons t rest ih =>
    obtain ⟨low, all, who⟩ := ih (advance v t)
    have r := advance_rank v t
    simp only [List.foldl_cons]
    refine ⟨by omega, ?_, ?_⟩
    · intro x hx
      rcases List.mem_cons.mp hx with hx | hx
      · subst hx; omega
      · exact all x hx
    · rcases who with who | ⟨x, hx, sx, kx⟩
      · rw [who]
        by_cases worse : rank v.state < rank t.state
        · exact .inr ⟨t, by simp, by simp [advance, worse], by simp [advance, worse]⟩
        · exact .inl (by simp [advance, worse])
      · exact .inr ⟨x, by simp [hx], sx, kx⟩

/-- A plan without a trigger, or with one that lacks its interval, its warning or its baseline, is refused. -/
@[rule "BR-MAINT-001"]
theorem a_plan_needs_a_trigger (p : Plan) (today : Int) (v : Verdict) (h : evaluate p today = some v) :
    (p.distance ≠ none ∨ p.hours ≠ none ∨ p.time ≠ none) ∧
      (∀ u, p.distance = some u ∨ p.hours = some u → 0 < u.interval ∧ u.baseline ≠ none ∧
        ∃ lead, u.lead = some lead ∧ 0 < lead ∧ lead ≤ u.interval) ∧
      ∀ d, p.time = some d → ∃ lead, d.lead = some lead ∧ 0 < lead := by
  simp only [evaluate] at h
  split at h
  · rename_i ok
    simp only [Plan.valid, Bool.and_eq_true, Bool.or_eq_true] at ok
    obtain ⟨⟨⟨some_, d⟩, w⟩, t⟩ := ok
    refine ⟨by cases a : p.distance <;> cases b : p.hours <;> cases c : p.time <;> simp_all, ?_, ?_⟩
    · intro u hu
      have good : u.valid = true := by
        rcases hu with hu | hu
        · simpa [hu] using d
        · simpa [hu] using w
      simp only [Usage.valid] at good
      split at good
      · rename_i lead base l b
        simp only [Bool.and_eq_true, decide_eq_true_eq] at good
        exact ⟨good.1.1, by simp [b], lead, l, good.1.2, good.2⟩
      · simp at good
    · intro x hx
      have good : x.valid = true := by simpa [hx] using t
      simp only [Days.valid] at good
      split at good
      · rename_i lead l; exact ⟨lead, l, by simpa using good⟩
      · simp at good
  · simp at h

/-- Every trigger is evaluated and the earliest one decides: nothing that is due hides behind another. -/
@[rule "BR-MAINT-001"]
theorem the_earliest_trigger_decides (p : Plan) (today : Int) (v : Verdict) (h : evaluate p today = some v) :
    (∀ t ∈ p.triggers today, rank t.state ≤ rank v.state) ∧
      (v = {} ∨ ∃ t ∈ p.triggers today, v.state = t.state ∧ v.decides = some t.kind) := by
  simp only [evaluate] at h
  split at h
  · simp at h; subst h
    obtain ⟨_, all, who⟩ := fold_is_the_worst (p.triggers today) {}
    exact ⟨all, who⟩
  · simp at h

/-- `OVERDUE` exactly when one trigger passed its due value. -/
@[rule "BR-MAINT-004"]
theorem overdue_only_after_the_due_value (p : Plan) (today : Int) (v : Verdict) (h : evaluate p today = some v) :
    v.state = .overdue ↔ ∃ t ∈ p.triggers today, t.remaining < 0 := by
  obtain ⟨all, who⟩ := the_earliest_trigger_decides p today v h
  constructor
  · intro o
    rcases who with who | ⟨t, ht, s, _⟩
    · simp [who] at o
    · refine ⟨t, ht, ?_⟩
      rw [o] at s
      by_cases r : t.remaining < 0
      · exact r
      · simp only [Trigger.state, r, ite_false] at s
        split at s <;> simp at s
  · rintro ⟨t, ht, r⟩
    have := all t ht
    simp only [Trigger.state, r, ite_true] at this
    cases s : v.state <;> simp_all [rank]

/-- `UPCOMING` exactly while every trigger has more left than its warning. -/
@[rule "BR-MAINT-004"]
theorem upcoming_only_before_every_warning (p : Plan) (today : Int) (v : Verdict) (h : evaluate p today = some v)
    (warned : ∀ t ∈ p.triggers today, 0 ≤ t.lead) :
    v.state = .upcoming ↔ ∀ t ∈ p.triggers today, t.lead < t.remaining := by
  obtain ⟨all, who⟩ := the_earliest_trigger_decides p today v h
  constructor
  · intro u t ht
    have := all t ht
    have lead := warned t ht
    simp only [Trigger.state, u] at this
    split at this
    · simp [rank] at this
    · split at this
      · simp [rank] at this
      · omega
  · intro far
    rcases who with who | ⟨t, ht, s, _⟩
    · simp [who]
    · have := far t ht
      have lead := warned t ht
      rw [s]
      have a : ¬ t.remaining < 0 := by omega
      have b : ¬ t.remaining ≤ t.lead := by omega
      simp [Trigger.state, a, b]

/-- More usage or a later day never makes a trigger less urgent. -/
@[rule "BR-MAINT-004"]
theorem less_left_is_never_less_urgent (a b : Trigger) (h : b.remaining ≤ a.remaining) (lead : a.lead = b.lead) :
    rank a.state ≤ rank b.state := by
  simp only [Trigger.state]
  repeat' split
  all_goals simp [rank]
  all_goals omega

/-! ### Work order states (BR-MAINT-024) -/

inductive WO
  | draft | requested | quoted | approved | scheduled | inExecution | completed | closed | rejected | cancelled
  deriving DecidableEq, Repr

namespace WO
def all : List WO :=
  [draft, requested, quoted, approved, scheduled, inExecution, completed, closed, rejected, cancelled]
def code : WO → String
  | draft => "DRAFT" | requested => "REQUESTED" | quoted => "QUOTED" | approved => "APPROVED"
  | scheduled => "SCHEDULED" | inExecution => "IN_EXECUTION" | completed => "COMPLETED" | closed => "CLOSED"
  | rejected => "REJECTED" | cancelled => "CANCELLED"
end WO

/-- `plan.CanTransitionWorkOrder`. -/
def moves : WO → WO → Bool
  | .draft, .requested | .draft, .cancelled => true
  | .requested, .quoted | .requested, .approved | .requested, .rejected | .requested, .cancelled => true
  | .quoted, .quoted | .quoted, .approved | .quoted, .rejected | .quoted, .cancelled => true
  | .approved, .scheduled | .approved, .inExecution | .approved, .cancelled => true
  | .scheduled, .approved | .scheduled, .inExecution | .scheduled, .cancelled => true
  | .inExecution, .completed => true
  | .completed, .inExecution | .completed, .closed => true
  | _, _ => false

/-- A history of states that the product accepts. -/
def follows : WO → List WO → Bool
  | _, [] => true
  | s, t :: rest => moves s t && follows t rest

/-- The states of an order that nobody approved. -/
def undecided : WO → Bool
  | .draft | .requested | .quoted | .rejected | .cancelled => true
  | _ => false

/-- Whatever the path, the work starts only after an approval. -/
@[rule "BR-MAINT-024"]
theorem no_execution_without_approval (before after : List WO) (s : WO) (new : undecided s = true)
    (h : follows s (before ++ .inExecution :: after) = true) : WO.approved ∈ before := by
  induction before generalizing s with
  | nil => cases s <;> simp_all [follows, moves, undecided]
  | cons t rest ih =>
    simp only [List.cons_append, follows, Bool.and_eq_true] at h
    by_cases a : t = .approved
    · simp [a]
    · have still : undecided t = true := by cases s <;> cases t <;> simp_all [moves, undecided]
      exact List.mem_cons_of_mem _ (ih t still h.2)

/-- The first start comes from the approval or the schedule; only rework comes back from a completed order. -/
@[rule "BR-MAINT-024"]
theorem execution_starts_from_an_approved_or_scheduled_order (s : WO) (h : moves s .inExecution = true) :
    s = .approved ∨ s = .scheduled ∨ s = .completed := by cases s <;> simp_all [moves]

/-- A closed order takes no other state, and work that started is never cancelled. -/
theorem a_closed_order_is_final (s : WO) : moves .closed s = false ∧ moves .inExecution .cancelled = false := by
  cases s <;> simp [moves]

/-! ### The decision over a quote

No theorem here carries BR-MAINT-022: that rule asks for the shared review engine and its approval levels, and a work
order has its own decision without them. -/

inductive Reason | empty | blank | said | long
  deriving DecidableEq, Repr

def Reason.text : Reason → String
  | empty => "" | blank => "  " | said => "The price is right" | long => "".pushn 'a' 501

/-- `plan.QuoteReview`. Days are numbers and an absent selector is empty. -/
structure Quote where
  state : WO
  requester : String := "asked"
  selector : String := "selected"
  reviewer : String := "reviewed"
  selected : Option Int := some 90000
  approved : Option Int := some 90000
  validUntil : Option Int := none
  today : Int := 10
  decision : String := "APPROVE"
  reason : Reason := .said

inductive Answer | self | transition | invalid | quoteRequired | expired | next (s : WO)
  deriving DecidableEq, Repr

def quoteLimit : Int := 1000000000000

/-- `QuoteReview.Decide`. -/
def decideQuote (q : Quote) : Answer :=
  if q.state ≠ .requested ∧ q.state ≠ .quoted then .transition
  else if q.reviewer = q.selector ∧ q.selector ≠ "" then .self
  else if q.reviewer = "" ∨ q.requester = q.reviewer then .self
  else if q.reason = .long then .invalid
  else if q.decision = "REJECT" then (if q.reason = .said then .next .rejected else .invalid)
  else if q.decision = "RETURN" ∨ q.decision = "APPROVE" then
    match q.selected with
    | none => .quoteRequired
    | some amount =>
      if q.state ≠ .quoted ∨ q.selector = "" then .quoteRequired
      else if q.decision = "RETURN" then (if q.reason = .said then .next .quoted else .invalid)
      else if amount < 0 ∨ quoteLimit < amount ∨ (q.approved ≠ none ∧ q.approved ≠ some amount) then .invalid
      else if q.validUntil.any (· < q.today) then .expired
      else .next .approved
  else .invalid

/-- Nobody approves, returns or rejects a request that they made or a quote that they selected. -/
theorem the_reviewer_is_another_person (q : Quote) (s : WO) (h : decideQuote q = .next s) :
    q.reviewer ≠ q.requester ∧ q.reviewer ≠ q.selector ∧ q.reviewer ≠ "" := by
  unfold decideQuote at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · rename_i a b
        refine ⟨fun e => b (.inr e.symm), fun e => ?_, fun e => b (.inl e)⟩
        by_cases empty : q.selector = ""
        · exact b (.inl (e.trans empty))
        · exact a ⟨e, empty⟩

/-- An approval is of one selected quote, in its exact amount and while the quote is valid. -/
theorem an_approval_is_of_the_selected_quote (q : Quote) (h : decideQuote q = .next .approved) :
    q.state = .quoted ∧ q.selector ≠ "" ∧ q.decision = "APPROVE" ∧
      ∃ amount, q.selected = some amount ∧ 0 ≤ amount ∧ (q.approved = none ∨ q.approved = some amount) ∧
        ∀ day, q.validUntil = some day → q.today ≤ day := by
  unfold decideQuote at h
  repeat' split at h
  all_goals first | (simp at h; done) | skip
  rename_i amount given state _ sum late
  refine ⟨by simp_all, by simp_all, by simp_all, amount, given, by omega, ?_, ?_⟩
  · by_cases none : q.approved = none
    · exact .inl none
    · by_cases same : q.approved = some amount
      · exact .inr same
      · exact absurd (.inr (.inr ⟨none, same⟩)) sum
  · intro day e
    simp [e] at late
    exact late

/-- A refusal and a return say why. -/
theorem a_refusal_and_a_return_say_why (q : Quote) (s : WO) (h : decideQuote q = .next s) (n : s ≠ .approved) :
    q.reason = .said := by
  unfold decideQuote at h
  repeat' split at h
  all_goals simp_all

/-! ### What the work may cost

The lines of BR-MAINT-020 and the limit of BR-MAINT-027. No theorem carries the second rule: the refusal to close
stands in the store, and an approval of the difference does not exist. -/

inductive LineKind | part | service | labor
  deriving DecidableEq, Repr

def LineKind.code : LineKind → String | part => "PART" | service => "SERVICE" | labor => "LABOR"

/-- Milli-units, or seconds of labour, at milli-BRL a unit or an hour, and the total that the invoice states. -/
structure Line where
  kind : LineKind
  quantity : Int
  price : Int
  invoiced : Option Int := none

/-- What the line should cost in cents, half up. -/
def Line.cents (l : Line) : Int :=
  let per := match l.kind with | .labor => 36000 | _ => 10000
  (l.quantity * l.price + per / 2) / per

/-- The total of a line: the one of the invoice when it states one. -/
def Line.total (l : Line) : Int := l.invoiced.getD l.cents

/-- The tolerance of BR-MONEY-005. -/
def apart (a b : Int) : Bool := decide (1 < a - b) || decide (1 < b - a)

structure Total where
  parts : Int
  service : Int
  ceiling : Int
  mismatch : Bool
  overrun : Bool
  deriving DecidableEq

/-- `plan.EvaluateWorkOrder`. -/
def total (lines : List Line) (approved tolerance discount paid : Int) : Option Total :=
  if approved < 0 ∨ tolerance < 0 ∨ 100 < tolerance ∨ discount < 0 ∨ paid < 0 then none
  else if lines.any fun l => l.quantity ≤ 0 || l.price < 0 || l.invoiced.any (· < 0) then none
  else
    let parts := ((lines.filter fun l => decide (l.kind = .part)).map Line.total).sum
    let service := ((lines.filter fun l => decide (l.kind ≠ .part)).map Line.total).sum
    let ceiling := approved + approved * tolerance / 100
    let warns := lines.any (fun l => apart l.total l.cents) || apart (paid + discount) (parts + service)
    some ⟨parts, service, ceiling, warns, decide (ceiling < paid)⟩

/-- An overrun is there exactly when the paid total is above the approved one by more than the tolerance; no
rounding of the tolerance lets one more centavo through, or refuses one that is inside. -/
theorem an_overrun_is_more_than_the_tolerance (lines : List Line) (approved tolerance discount paid : Int) (t : Total)
    (h : total lines approved tolerance discount paid = some t) :
    t.overrun = true ↔ approved * tolerance < (paid - approved) * 100 := by
  simp only [total] at h
  repeat' split at h
  all_goals simp at h
  subst h
  simp only [decide_eq_true_eq]
  generalize approved * tolerance = x
  omega

/-- The lines, the discount and the arithmetic warning never hide or create an overrun. -/
theorem only_the_paid_total_decides_an_overrun (a b : List Line) (approved tolerance d e paid : Int) (s t : Total)
    (h : total a approved tolerance d paid = some s) (k : total b approved tolerance e paid = some t) :
    s.overrun = t.overrun := by
  have x := an_overrun_is_more_than_the_tolerance a approved tolerance d paid s h
  have y := an_overrun_is_more_than_the_tolerance b approved tolerance e paid t k
  cases p : s.overrun <;> cases q : t.overrun <;> simp only [p, q, true_iff, Bool.false_eq_true, false_iff] at x y ⊢
  all_goals omega

/-- One line is its exact product to the nearest centavo. -/
@[rule "BR-MAINT-020"]
theorem a_line_is_the_nearest_centavo (l : Line) :
    let per : Int := match l.kind with | .labor => 36000 | _ => 10000
    2 * (l.cents * per - l.quantity * l.price) ≤ per ∧ 2 * (l.quantity * l.price - l.cents * per) ≤ per := by
  cases k : l.kind <;> simp only [Line.cents, k] <;> generalize l.quantity * l.price = x <;> omega

/-- Parts and services together are the sum of the line totals: nothing falls between the two kinds. -/
theorem split_sum (lines : List Line) :
    ((lines.filter fun l => decide (l.kind = .part)).map Line.total).sum +
      ((lines.filter fun l => decide (l.kind ≠ .part)).map Line.total).sum = (lines.map Line.total).sum := by
  induction lines with
  | nil => simp
  | cons l rest ih =>
    by_cases k : l.kind = .part
    · simp only [List.filter_cons, k, decide_true, ite_true, not_true_eq_false, decide_false, List.map_cons,
        List.sum_cons, ne_eq, Bool.false_eq_true, ite_false] at ih ⊢
      omega
    · simp only [List.filter_cons, k, decide_false, ite_true, not_false_eq_true, decide_true, List.map_cons,
        List.sum_cons, ne_eq, Bool.false_eq_true, ite_false] at ih ⊢
      omega

/-- The total of a line as invoiced is the one that counts, whatever its quantity and its price say. -/
@[rule "BR-MAINT-020"]
theorem the_invoiced_total_is_authoritative (lines : List Line) (approved tolerance discount paid : Int) (t : Total)
    (h : total lines approved tolerance discount paid = some t) :
    t.parts + t.service = (lines.map fun l => l.invoiced.getD l.cents).sum := by
  simp only [total] at h
  repeat' split at h
  all_goals simp at h
  subst h
  exact split_sum lines

/-- The warning is there exactly when a line or the whole differs by more than one centavo. -/
@[rule "BR-MAINT-020"]
theorem one_centavo_is_rounding (lines : List Line) (approved tolerance discount paid : Int) (t : Total)
    (h : total lines approved tolerance discount paid = some t) :
    t.mismatch = false ↔
      (∀ l ∈ lines, l.total - l.cents ≤ 1 ∧ l.cents - l.total ≤ 1) ∧
        paid + discount - (t.parts + t.service) ≤ 1 ∧ t.parts + t.service - (paid + discount) ≤ 1 := by
  simp only [total] at h
  repeat' split at h
  all_goals simp at h
  subst h
  simp only [Bool.or_eq_false_iff, List.any_eq_false, apart, Bool.or_eq_true, decide_eq_true_eq,
    decide_eq_false_iff_not]
  constructor
  · rintro ⟨each, all⟩
    exact ⟨fun l hl => by have := each l hl; omega, by omega⟩
  · rintro ⟨each, all⟩
    exact ⟨fun l hl => by have := each l hl; omega, by omega⟩

/-- The arithmetic only warns: whether an order is accepted does not depend on what its invoice adds up to. -/
@[rule "BR-MAINT-020"]
theorem the_arithmetic_refuses_nothing (lines : List Line) (approved tolerance discount paid other : Int)
    (a : 0 ≤ paid) (b : 0 ≤ other) :
    (total lines approved tolerance discount paid).isSome = (total lines approved tolerance discount other).isSome := by
  have x : ¬ paid < 0 := by omega
  have y : ¬ other < 0 := by omega
  simp only [total, x, y, or_false]
  repeat' split
  all_goals simp_all

/-! ### Cases for the code -/

def optional (name : String) (v : Option Int) : List (String × Json) := (v.map fun x => (name, toJson x)).toList

def usageJson (u : Usage) : Json :=
  Json.mkObj <| [("interval", toJson u.interval)] ++ optional "lead" u.lead ++ optional "baseline" u.baseline ++
    optional "current" u.current

def planJson (p : Plan) (today : Int) : Json :=
  Json.mkObj <| (p.distance.map fun u => ("distance", usageJson u)).toList ++
    (p.hours.map fun u => ("hours", usageJson u)).toList ++
    (p.time.map fun d => ("time", Json.mkObj <| [("interval", toJson d.interval)] ++ optional "lead" d.lead)).toList ++
    [("baselineDay", toJson p.baselineDay), ("today", toJson today)]

def left (l : List Trigger) (k : Kind) : List (String × Json) :=
  (l.filter fun t => decide (t.kind = k)).map fun t => (k.code, toJson t.remaining)

def dueCases : Array Json :=
  let usage (current : Option Int) : Usage := { interval := 1000, lead := some 100, baseline := some 5000, current }
  let points := [4000, 5000, 5899, 5900, 5901, 5999, 6000, 6001].map fun x => some (usage (some x))
  let few := [none, some (usage none), some (usage (some 5899)), some (usage (some 6000)), some (usage (some 6001))]
  let days := [none, some (⟨30, some 7⟩ : Days)]
  let valid := (points.flatMap fun d => [22, 23].map fun (n : Int) => ({ distance := d } , n)) ++
    (points.map fun h => ({ hours := h }, 0)) ++
    ([-1, 0, 22, 23, 29, 30, 31, 60].map fun n => ({ time := some ⟨30, some 7⟩ }, n)) ++
    ([0, 1, 3].map fun n => ({ time := some ⟨0, some 2⟩, baselineDay := 1 }, n)) ++
    (few.flatMap fun d => few.flatMap fun h => days.flatMap fun t => [10, 25, 31].map fun n =>
      ({ distance := d, hours := h, time := t }, n))
  let broken := [ { usage (some 5500) with lead := none }, { usage (some 5500) with baseline := none },
    { usage (some 5500) with interval := 0 }, { usage (some 5500) with lead := some 0 },
    { usage (some 5500) with lead := some 1001 }, { usage (some 5500) with lead := some 1000 } ]
  let refused := broken.flatMap (fun u => [({ distance := some u }, 1), ({ hours := some u }, 1)]) ++
    [none, some 0, some (-1), some 1].map (fun lead => ({ time := some ⟨30, lead⟩ }, 1))
  ((valid ++ refused : List (Plan × Int)).map fun (p, today) => vector (planJson p today) (match evaluate p today with
    | none => Json.mkObj [("refused", true)]
    | some v => Json.mkObj [("state", v.state.code), ("trigger", (v.decides.map Kind.code).getD "NONE"),
        ("left", Json.mkObj ([Kind.distance, .hours, .time].flatMap (left (p.triggers today))))])).toArray

def moveCases : Array Json :=
  (WO.all.flatMap fun a => WO.all.map fun b =>
    vector (Json.mkObj [("from", a.code), ("to", b.code)]) (moves a b)).toArray

def Answer.json : Answer → Json
  | self => "SELF_APPROVAL" | transition => "STATE" | invalid => "INVALID" | quoteRequired => "QUOTE_REQUIRED"
  | expired => "QUOTE_EXPIRED" | next s => s.code

def quoteCases : Array Json :=
  let decisions := ["APPROVE", "RETURN", "REJECT", "CLOSE"]
  let people := [("reviewed", "asked", "selected"), ("asked", "asked", "selected"), ("selected", "asked", "selected"),
    ("reviewed", "asked", ""), ("asked", "asked", ""), ("", "asked", "selected"), ("", "asked", "")]
  let reasons := [Reason.empty, .blank, .said, .long]
  let sums : List (Option Int × Option Int) := [(none, none), (some 90000, none), (some 90000, some 90000),
    (some 90000, some 89999), (some 0, some 0), (some (-1), some (-1)), (some quoteLimit, some quoteLimit),
    (some (quoteLimit + 1), some (quoteLimit + 1)), (none, some 90000)]
  let list := (WO.all.flatMap fun state => decisions.map fun decision => ({ state, decision } : Quote)) ++
    ([WO.quoted, .requested].flatMap fun state => decisions.flatMap fun decision =>
      people.map fun (reviewer, requester, selector) =>
      ({ state, decision, reviewer, requester, selector } : Quote)) ++
    (decisions.flatMap fun decision => reasons.map fun reason => { state := .quoted, decision, reason }) ++
    (decisions.flatMap fun decision => sums.map fun (selected, approved) =>
      { state := .quoted, decision, selected, approved }) ++
    (["APPROVE", "RETURN"].flatMap fun decision => [none, some 9, some 10, some 11].map fun validUntil =>
      { state := .quoted, decision, validUntil })
  (list.map fun q => vector
    (Json.mkObj <| [("state", Json.str q.state.code), ("requester", Json.str q.requester),
      ("selector", Json.str q.selector),
      ("reviewer", Json.str q.reviewer), ("today", toJson q.today), ("decision", Json.str q.decision),
      ("reason", Json.str q.reason.text)] ++ optional "selected" q.selected ++ optional "approved" q.approved ++
      optional "validUntil" q.validUntil)
    (decideQuote q).json).toArray

def totalCases : Array Json :=
  let item (kind : LineKind) (quantity price : Int) : Line := { kind, quantity, price }
  let lines : List (List Line) := [[], [item .part 1000 100], [item .part 1 5000], [item .part 1 4999],
    [item .labor 3600 80000], [item .labor 1 18000], [item .labor 1 17999],
    [item .service 2000 45005, item .part 1500 33333, item .labor 5400 120000],
    [item .part 0 5], [item .part (-1) 5], [item .service 1 (-1)], [item .service 1000 0]]
  -- 10 centavos by quantity and price, and every distance of the invoice and of the payment around them.
  let stated : List (Option Int) := [none, some 8, some 9, some 10, some 11, some 12, some 0, some (-1)]
  let invoiced : List (List Line × Int × Int × Int × Int) := stated.flatMap fun i =>
    [LineKind.part, .service].flatMap fun kind => [8, 9, 10, 11, 12, 13].map fun paid =>
      ([⟨kind, 1000, 100, i⟩], (1000, 10, 0, paid))
  let sums : List (Int × Int × Int × Int) := [(10000, 10, 0, 11000), (10000, 10, 0, 11001), (10000, 10, 500, 10999),
    (10000, 0, 0, 10000), (10000, 0, 0, 10001), (10000, 30, 0, 13000), (10000, 30, 0, 13001), (99, 10, 0, 108),
    (99, 10, 0, 109), (0, 30, 0, 0), (0, 30, 0, 1), (10000, 100, 0, 20001), (10000, 101, 0, 1), (-1, 10, 0, 1),
    (10000, -1, 0, 1), (10000, 10, -1, 1), (10000, 10, 0, -1), (10, 10, 0, 10), (10, 10, 1, 9), (10, 10, 0, 11),
    (10, 10, 1, 10)]
  let plain := lines.flatMap fun l => sums.map fun s => (l, s)
  ((plain ++ invoiced).map fun (l, approved, tolerance, discount, paid) => vector
    (Json.mkObj [("lines", Json.arr (l.map fun x => Json.mkObj <| [("kind", Json.str x.kind.code),
        ("quantity", toJson x.quantity), ("price", toJson x.price)] ++ optional "invoiced" x.invoiced).toArray),
      ("approved", toJson approved), ("tolerance", toJson tolerance), ("discount", toJson discount),
      ("paid", toJson paid)])
    (match total l approved tolerance discount paid with
      | none => Json.mkObj [("refused", true)]
      | some t => Json.mkObj [("parts", toJson t.parts), ("service", toJson t.service), ("ceiling", toJson t.ceiling),
          ("mismatch", t.mismatch), ("overrun", t.overrun)])).toArray

def vectors : List Vectors :=
  [ ⟨"fuelings/plan-due", ["BR-MAINT-001", "BR-MAINT-004"], dueCases⟩,
    ⟨"fuelings/work-order-transition", ["BR-MAINT-024"], moveCases⟩,
    ⟨"fuelings/quote-review", ["BR-MAINT-022"], quoteCases⟩,
    ⟨"fuelings/work-order-total", ["BR-MAINT-020", "BR-MAINT-027"], totalCases⟩ ]

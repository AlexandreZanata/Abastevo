import Abastevo.Rules.AccessAgreement
import Abastevo.Rules.AccessAmend
import Abastevo.Rules.AccessBudget
import Abastevo.Rules.AccessGate
import Abastevo.Rules.AccessMembership
import Abastevo.Rules.FuelingsMaintenance
import Abastevo.Rules.FuelingsSpans
import Abastevo.Rules.Money
import Abastevo.Rules.MoneyDay
import Abastevo.Rules.MoneyFleetUse

/-! Core: the calculation of the enterprise scenarios (`docs/enterprise/testing.md` §4).

The functions are the models that the rule files next to this one replay against the product. A scenario
adds no function: it joins the answers of several of them. The numbers of the text are cases, and next
to them a theorem says what holds for every other number. -/

namespace Abastevo.CoreScenarios

/-! ### VAL-03 and VAL-21: what each lost condition answers -/

section Access
open Abastevo.AccessGate

/-- A request that every condition allows. -/
def granted (effect : Effect) : Request := { effect }

/-- The role, the membership and the company are read again in every request: the first one after the
change is refused, with the answer of what was lost, although session, device and record are the same.
VAL-03 is not marked: it asks for MEMBERSHIP_ENDED where the code and permissions.md say NOT_FOUND. -/
@[rule "VAL-21"]
theorem each_lost_condition_is_refused_in_the_next_request (effect : Effect) :
    gate (granted effect) = .allowed ∧
    gate { granted effect with right := false } = .forbidden ∧
    gate { granted effect with target := .outside } = .forbidden ∧
    gate { granted effect with membership := .suspended } = .membershipSuspended ∧
    gate { granted effect with membership := .ended } = .notFound ∧
    gate { granted effect with membership := .absent } = .notFound ∧
    gate { granted effect with target := .foreign } = .recordNotFound ∧
    gate { granted effect with plan := .entitlementRequired } = .entitlementRequired := by
  cases effect <;> simp [granted, gate, membershipGate, companyGate, targetGate, Answer.then_]

/-- With several conditions lost, the answer is of the first one in the written order, so a later
condition never shows something to a person that an earlier one refuses. -/
@[rule "VAL-21"]
theorem the_first_lost_condition_answers (q : Request) :
    (q.signedIn = false → gate q = .unauthenticated) ∧
    (q.signedIn = true → q.membership = .suspended → gate q = .membershipSuspended) ∧
    (q.signedIn = true → membershipGate q = .allowed → companyGate q.company q.effect ≠ .allowed →
      gate q = companyGate q.company q.effect) ∧
    (q.signedIn = true → membershipGate q = .allowed → companyGate q.company q.effect = .allowed →
      q.right = false → gate q = .forbidden) := by
  refine ⟨fun a => ?_, fun a b => ?_, fun a b c => ?_, fun a b c d => ?_⟩
  · simp [gate, Answer.then_, a]
  · simp [gate, Answer.then_, membershipGate, a, b]
  · simp [gate, Answer.then_, a, b, c]
  · simp [gate, Answer.then_, a, b, c, d]

/-- Suspending a company stops its writes and keeps its reads, and changes nothing for another one:
the answer uses only the company of the request. When it is active again, every request has the answer
that it had before. -/
@[rule "VAL-22"]
theorem a_suspended_company_reads_and_does_not_write (q : Request)
    (clear : gate { q with company := .active } = .allowed) :
    (gate { q with company := .suspended } = .allowed ↔
      q.effect = .read ∨ q.effect = .reduceAccess ∨ q.effect = .regularizePlan) ∧
    (¬(q.effect = .read ∨ q.effect = .reduceAccess ∨ q.effect = .regularizePlan) →
      gate { q with company := .suspended } = .companySuspended) := by
  have all := (allowed_exactly_when_the_four_conditions_hold _).mp clear
  obtain ⟨signed, ⟨active, employed, web⟩, ⟨right, covered⟩, ⟨_, plan⟩, proof, record⟩ := all
  simp only at signed active employed web right covered plan proof record
  constructor
  · rw [allowed_exactly_when_the_four_conditions_hold]
    simp only [signed, active, employed, web, right, covered, plan, proof, record, true_and, and_true]
    cases q.effect <;> simp [companyGate]
  · intro write
    have stopped : companyGate .suspended q.effect = .companySuspended := by
      cases e : q.effect <;> simp_all [companyGate]
    simp [gate, membershipGate, Answer.then_, signed, active, employed, web, stopped]

end Access

/-! ### VAL-07: two trips started on one vehicle -/

section Trips
open Abastevo.MoneyFleetUse

/-- The vehicle after one start: only an admitted start uses it. -/
def afterStart (f : Facts) (s : Starter) (at_ now : Int) (trip : Fact) : Facts :=
  if decide_ f s at_ now = .admitted then { f with uses := trip :: f.uses } else f

/-- The starts that reach the server, in the order in which it receives them. -/
def receive (f : Facts) : List (Starter × Int × Int × Fact) → Facts
  | [] => f
  | (s, at_, now, trip) :: rest => receive (afterStart f s at_ now trip) rest

/-- Whatever the phones declare and in whatever order the starts arrive, the vehicle never has two
trips in progress. -/
@[rule "VAL-07"]
theorem no_order_of_arrival_gives_two_trips (starts : List (Starter × Int × Int × Fact)) (f : Facts)
    (free : f.uses.length ≤ 1) : (receive f starts).uses.length ≤ 1 := by
  induction starts generalizing f with
  | nil => exact free
  | cons start rest ih =>
    obtain ⟨s, at_, now, trip⟩ := start
    apply ih
    unfold afterStart
    split
    · rename_i yes
      have := (an_admitted_start_has_nothing_against_it f s at_ now yes).2.1
      simp [this]
    · exact free

/-- The first one received has the vehicle, also when the other one declares an earlier hour; the
other start is answered as busy, which keeps it for the review. -/
@[rule "VAL-07"]
theorem the_second_start_is_busy_even_when_it_declares_an_earlier_hour (f : Facts) (first second : Starter)
    (atFirst atSecond now later : Int) (trip : Fact) (yes : decide_ f first atFirst now = .admitted) :
    decide_ (afterStart f first atFirst now trip) second atSecond later = .busy := by
  have active := (an_admitted_start_has_nothing_against_it f first atFirst now yes).1
  rw [busy_means_another_trip_of_an_active_asset]
  simp [afterStart, yes, active]

end Trips

/-! ### VAL-08 and VAL-09: the money of a fueling and of a division -/

section Amounts
open Abastevo.Money

/-- The fueling of the scenario: 150 000 mL at 6 490 thousandths of a real. -/
def receipt (paid discount : Int) : Record := ⟨some paid, some 150000, some 6490, some discount, "L"⟩

/-- Of this fueling, exactly the receipts from 973.49 to 973.51, discount included, are consistent.
Every other one has the warning, and all of them keep the paid total. -/
@[rule "VAL-08"]
theorem only_one_centavo_is_tolerated (paid discount : Int) (hp : 0 ≤ paid ∧ paid ≤ maxTotal)
    (hd : 0 ≤ discount ∧ discount ≤ maxTotal) :
    ∃ a, reconcile (receipt paid discount) = some a ∧ a.paid = some paid ∧ expected 150000 6490 = 97350 ∧
      (a.warning = false ↔ 97349 ≤ paid + discount ∧ paid + discount ≤ 97351) := by
  obtain ⟨a, h, same, _⟩ := a_mismatch_is_accepted_with_the_paid_total paid 150000 6490 discount hp hd
    (by decide) (by decide)
  have price : expected 150000 6490 = 97350 := by decide
  have warned := warned_exactly_beyond_one_centavo _ a paid 150000 6490 discount h rfl rfl rfl rfl
  rw [price] at warned
  refine ⟨a, h, same, price, ?_⟩
  cases w : a.warning <;> simp only [w, Bool.false_eq_true, false_iff, true_iff, reduceCtorEq] at warned ⊢ <;> omega

/-- The five receipts of the scenario and its half centavo, which goes up. -/
@[rule "VAL-08"]
theorem the_five_receipts_of_the_scenario :
    ([(97350, 0), (96850, 500), (97000, 0), (97349, 0), (97348, 0)].map fun (paid, discount) =>
      (reconcile (receipt paid discount)).map (·.warning)) = [some false, some false, some true, some false, some true]
    ∧ expected 1000 6495 = 650 := by decide

/-- The three divisions of the scenario, to the centavo. -/
@[rule "VAL-09"]
theorem the_three_divisions_of_the_scenario :
    divide 10000 [(1, 1), (2, 1), (3, 1)] = [(1, 3334), (2, 3333), (3, 3333)] ∧
    divide 5 [(1, 1), (2, 1), (3, 1)] = [(1, 2), (2, 2), (3, 1)] ∧
    divide 10000 [(1, 1), (2, 1), (3, 4)] = [(1, 1667), (2, 1667), (3, 6666)] := by
  simp [divide, shares, total, give, leftover, ahead, List.mergeSort, List.MergeSort.Internal.splitInTwo]

theorem parts_of {source : Nat} {lines : List (Nat × Nat)} (all : 0 < total (lines.map (·.2))) :
    ((divide source lines).map (·.2)).sum = source := the_parts_sum_exactly_to_the_amount source lines all

/-- Three equal parts of any amount: the whole is kept, and two parts are never more than one centavo
apart, so 10 000 gives 3 334, 3 333, 3 333 and 5 gives 2, 2, 1. -/
@[rule "VAL-09"]
theorem three_equal_parts_keep_the_whole (source : Nat) :
    let parts := divide source [(1, 1), (2, 1), (3, 1)]
    (parts.map (·.2)).sum = source ∧ ∀ p ∈ parts, source / 3 ≤ p.2 ∧ p.2 ≤ source / 3 + 1 := by
  intro parts
  refine ⟨parts_of (by decide), fun p m => ?_⟩
  obtain ⟨l, there, same, value⟩ := a_part_is_its_floor_or_one_centavo_more source _ p m
  have one : l.2 = 1 := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at there
    rcases there with h | h | h <;> simp [h]
  have three : total ([(1, 1), (2, 1), (3, 1)].map (·.2)) = 3 := by decide
  rw [one, three, Nat.mul_one] at value
  omega

end Amounts

/-! ### VAL-10, VAL-11 and VAL-20: consumption from full tank to full tank -/

section Consumption
open Abastevo.FuelingsSpans

def gasoline (id : String) (full : Bool) (reading quantity cents : Int) : Fuel :=
  { id, asset := "FR-002", product := "GASOLINE_REGULAR", full, reading, quantity, cents }

/-- The three fuelings of the scenario, with the partial one still open. -/
def month (quantity cents : Int) : List Fuel :=
  [gasoline "opens" true 1000000 35000 21350, gasoline "partial" false 1200000 quantity cents,
    gasoline "closes" true 1400000 20000 12200]

/-- What the product shows for the spans of a history: the ratio of the sums. -/
def shown (events : List Fuel) : Except String Figure :=
  figure false ((run false events).spans.map fun s =>
    { product := s.product, usage := s.usage, quantity := s.quantity, cents := s.cents })

/-- Whatever the partial fueling holds, the span is one, its distance is from full to full, its litres
and its cost are the partial one plus the closing one, and the first fill is in neither of them. A
correction of the partial fueling changes exactly these two sums. -/
@[rule "VAL-10" "VAL-20"]
theorem the_opening_tank_never_counts (quantity cents : Int) (some_ : 0 < quantity ∧ quantity ≤ 1000000000)
    (paid : 0 ≤ cents ∧ cents ≤ 1000000000000) :
    ((run false (month quantity cents)).spans.map fun s =>
      (s.openedBy, s.closedBy, s.reason, s.usage, s.quantity, s.cents)) =
      [("opens", "closes", none, 400000, quantity + 20000, cents + 12200)] := by
  have q : ¬quantity ≤ 0 := by omega
  have c : ¬cents < 0 := by omega
  have qm : ¬maxInt64 - quantity < 0 := by simp only [maxInt64]; omega
  have cm : ¬maxInt64 - cents < 0 := by simp only [maxInt64]; omega
  have qn : ¬maxInt64 - 20000 < quantity := by simp only [maxInt64]; omega
  have cn : ¬maxInt64 - 12200 < cents := by simp only [maxInt64]; omega
  simp [run, step, month, gasoline, current, anchor, problem, start, add, why, close, q, c, qm, cm, qn, cn]

/-- 10 km/L and R$ 0.61 per kilometre before the correction; 8.89 km/L and R$ 0.69 after it. The mean of
the two fills alone would be another number. -/
@[rule "VAL-10" "VAL-20"]
theorem the_figures_before_and_after_the_correction :
    (shown (month 20000 12200)).toOption.map (fun f => (f.shown, f.rate)) = some (1000, 61) ∧
    (shown (month 25000 15250)).toOption.map (fun f => (f.shown, f.rate)) = some (889, 69) := by decide

/-- Without a full tank there is no span, however many fuelings come and whatever they say; the reason
is given, and the first full tank opens a span and closes none. -/
@[rule "VAL-11"]
theorem partial_fuelings_never_give_a_figure (events : List Fuel) (last : Fuel)
    (partial_ : ∀ m ∈ events, m.full = false) :
    (run false (events ++ [last])).spans = [] ∧ (run false events).waiting = none ∧
      shown events = .error "NO_CLOSED_INTERVAL" := by
  have quiet : ∀ (l : List Fuel) (s : State), s.waiting = none → s.spans = [] → (∀ m ∈ l, m.full = false) →
      (l.foldl (step false) s).waiting = none ∧ (l.foldl (step false) s).spans = [] := by
    intro l
    induction l with
    | nil => intro s w e _; exact ⟨w, e⟩
    | cons m rest ih =>
      intro s w e all
      have half := all m List.mem_cons_self
      exact ih (step false s m) (by simp [step, anchor, half, current, w]) (by simp [step, current, w, e])
        fun x mem => all x (List.mem_cons_of_mem _ mem)
  obtain ⟨w, e⟩ := quiet events {} rfl rfl partial_
  refine ⟨?_, w, ?_⟩
  · rw [run, List.foldl_append]
    simp [step, current, w, e]
  · simp only [shown, run, e]
    rfl

end Consumption

/-! ### A race for the last amount of a budget

Nothing here carries VAL-14: the server has no holds. A trigger of the database refuses the second approval, and the
test that the row names shows it. The model is the plan of the holds. -/

section Budget
open Abastevo.AccessBudget

/-- Two holds that do not fit together: the first one that is decided gets the money, the other one is
refused with exactly what is missing and changes nothing, and the release of the first gives back the
amount of before. The order of a race decides who wins, never how much is held. -/
theorem of_two_holds_that_do_not_fit_only_one_is_active (l : Line) (first second a b : Nat)
    (free : ∀ h ∈ l.holds, h.id ≠ first ∧ h.id ≠ second) (different : first ≠ second) (positive : 0 < a ∧ 0 < b)
    (fits : (a : Int) ≤ l.available) (over : l.available < a + b) :
    let one := decide_ l (.reserve first a)
    let two := decide_ one.2 (.reserve second b)
    let released := decide_ two.2 (.close first)
    one.1 = .activate ∧ one.2.available = l.available - a ∧
      two.1 = .exceeds (a + b - l.available) ∧ two.2 = one.2 ∧
      released.1 = .closed ∧ released.2.available = l.available := by
  have noFirst : l.holds.any (·.id == first) = false := by
    simp only [List.any_eq_false, beq_iff_eq]; exact fun h m => (free h m).1
  have noSecond : l.holds.any (·.id == second) = false := by
    simp only [List.any_eq_false, beq_iff_eq]; exact fun h m => (free h m).2
  have held : ({ l with holds := ⟨first, a, true⟩ :: l.holds } : Line).available = l.available - a := by
    simp only [Line.available, Line.held, List.map_cons, List.sum_cons, Hold.held, ite_true]; omega
  have one : decide_ l (.reserve first a) = (.activate, { l with holds := ⟨first, a, true⟩ :: l.holds }) := by
    simp [decide_, noFirst, fits, show a ≠ 0 by omega]
  have late : ¬(b : Int) ≤ l.available - a := by omega
  have two : decide_ { l with holds := ⟨first, a, true⟩ :: l.holds } (.reserve second b) =
      (.exceeds (a + b - l.available), { l with holds := ⟨first, a, true⟩ :: l.holds }) := by
    simp only [decide_, held, List.any_cons, noSecond, beq_iff_eq, different, Bool.or_false, late,
      show b ≠ 0 by omega, ite_false]
    simp only [Prod.mk.injEq, Answer.exceeds.injEq, and_true]; omega
  have kept : closeHold first l.holds = l.holds := by
    simp only [closeHold]
    conv => rhs; rw [← List.map_id l.holds]
    apply List.map_congr_left
    intro h m
    simp [(free h m).1]
  simp only [one, two, held, true_and]
  refine ⟨by simp [decide_, Line.active], ?_⟩
  have closed : closeHold first (⟨first, a, true⟩ :: l.holds) = ⟨first, a, false⟩ :: l.holds := by
    show _ :: closeHold first l.holds = _
    rw [kept]; simp
  simp [decide_, Line.active, closed, Line.available, Line.held, Hold.held]

/-- The numbers of the scenario: 500.00 are left, two holds of 300.00 arrive. -/
theorem the_race_of_the_scenario :
    let l : Line := { limit := 500000, consumed := 450000 }
    let one := decide_ l (.reserve 1 30000)
    l.available = 50000 ∧ one.1 = .activate ∧ one.2.available = 20000 ∧
      (decide_ one.2 (.reserve 2 30000)).1 = .exceeds 10000 := by decide

end Budget

/-! ### VAL-19 and VAL-26: the correction of an approved record -/

section Corrections
open Abastevo.AccessAmend

/-- An approved record of a locked month: no amendment is accepted, whoever asks and however the request
is written. Only an adjustment that goes to an open month is, and it keeps the approved revision. -/
@[rule "VAL-19"]
theorem in_a_locked_month_only_an_adjustment_is_accepted (f : Facts) (r : Request) (d : Decision)
    (approved : f.state = .approved) (locked : f.period = .locked) (h : decide_ f r = .ok d) :
    r.intent = .adjust ∧ d.effective = f.effective ∧ d.revision = 0 ∧
      (r.posting = some .open_ ∨ r.posting = some (.reopened true .given)) := by
  have never := fun kind => a_locked_month_accepts_no_amendment_and_no_void f r d h kind
  have fixed := an_approved_record_never_changes_in_place f r d h approved
  have kind : r.intent = .adjust := by
    cases k : r.intent with
    | edit => exact absurd k fixed.1
    | amend => simp [locked] at never; exact absurd k never.1
    | void => simp [locked] at never; exact absurd k never.2
    | adjust => rfl
  obtain ⟨_, asked, _, _, _, plan, _, _, period, rev, _, eff, _⟩ := accepted h
  refine ⟨kind, eff, ?_, ?_⟩
  · simp only [planError, kind] at plan
    split at plan
    · simp at plan
    · simp_all
  · simp only [periodError, kind, locked, Period.closed] at period
    cases p : r.posting with
    | none => simp [p] at period
    | some month =>
      cases month with
      | open_ => exact .inl rfl
      | locked => simp [p] at period
      | reopened authorized reason => cases authorized <;> cases reason <;> simp_all

/-- The two ways of the scenario give the same total: 973.50 less the adjustment of 32.45 is the cost of
the corrected quantity, 941.05. -/
@[rule "VAL-19"]
theorem the_adjustment_is_the_difference_of_the_two_costs :
    Money.expected 145000 6490 = 94105 ∧ Money.expected 150000 6490 - 3245 = 94105 := by decide

/-- 2026-11-01T02:30Z is 31 October in the unit of the vehicle, so the record belongs to the locked month. -/
@[rule "VAL-19"]
theorem the_fueling_belongs_to_october (organization : MoneyDay.Zone) :
    (MoneyDay.attributed organization (some MoneyDay.saoPaulo) 1793500200).day = 20757 ∧
      MoneyDay.saoPaulo.start 20758 = 1793502000 := by
  simp only [MoneyDay.attributed]; decide

/-- An amendment of an approved record is a new revision over the approved one, which stays in effect until
the amendment is approved, whatever happens to it before. -/
@[rule "VAL-20" "VAL-26"]
theorem the_approved_revision_counts_until_the_amendment_is_approved (x : Record) (r : Request) (d : Decision)
    (events : List Event) (approved : x.facts.state = .approved) (amend : r.intent = .amend)
    (asked : decide_ x.facts r = .ok d) (unapproved : ∀ e ∈ events, e.approves = false) :
    let later := run events (step x (.ask r))
    later.facts.effective = x.facts.effective ∧ d.base = x.facts.effective ∧ x.facts.latest < d.revision ∧
      ∃ new, later.revisions = new ++ d.revision :: x.revisions := by
  intro later
  have fixed := an_approved_record_never_changes_in_place x.facts r d asked approved
  obtain ⟨_, _, _, _, _, plan, _, _, _, rev, _, _, voided⟩ := accepted asked
  have above : x.facts.latest < d.revision := by
    simp only [planError, amend] at plan
    split at plan
    · simp at plan
    · omega
  have after : step x (.ask r) =
      { facts := { x.facts with state := .draft, latest := d.revision }, revisions := d.revision :: x.revisions } := by
    simp [step, asked, voided, amend, show d.revision ≠ 0 by omega]
  have effect := only_an_approval_changes_what_is_in_effect events (step x (.ask r)) unapproved
  obtain ⟨new, kept⟩ := no_revision_is_ever_lost events (step x (.ask r))
  rw [after] at effect kept
  exact ⟨by simpa [later, after] using effect, fixed.2.2.1, above, new, by simpa [later, after] using kept⟩

end Corrections

/-! ### VAL-31: maintenance due from a meter and a date -/

section Maintenance
open Abastevo.FuelingsMaintenance

/-- The plan of the scenario: every 10 000 km or 180 days, done at 180 000 km. Warnings: 1 000 km, 7 days. -/
def plan (reading : Option Int) : Plan :=
  { distance := some ⟨10000000, some 1000000, some 180000000, reading⟩, time := some ⟨180, some 7⟩, baselineDay := 0 }

def dueOn (reading : Option Int) (day : Int) : Option (String × Option Kind) :=
  (evaluate (plan reading) day).map fun v => (v.state.code, v.decides)

/-- For every reading and every day: due exactly when one of the two has reached its warning, whichever
comes first. A correction of the reading takes the plan back, because only the reading of now is used. -/
@[rule "VAL-31"]
theorem the_first_of_the_two_makes_it_due (reading day : Int) :
    (dueOn (some reading) day).map (·.1) = some "UPCOMING" ↔ reading < 189000000 ∧ day < 173 := by
  have ok : (plan (some reading)).valid = true := by simp [plan, Plan.valid, Usage.valid, Days.valid]
  obtain ⟨v, h⟩ : ∃ v, evaluate (plan (some reading)) day = some v := by simp [evaluate, ok]
  have rows := upcoming_only_before_every_warning (plan (some reading)) day v h
    (by simp [plan, Plan.triggers, Usage.trigger, Days.trigger])
  have words : (dueOn (some reading) day).map (·.1) = some "UPCOMING" ↔ v.state = .upcoming := by
    simp only [dueOn, h, Option.map_some, Option.some.injEq]
    cases v.state <;> simp [Due.code]
  rw [words, rows]
  simp only [plan, Plan.triggers, Usage.trigger, Days.trigger, Option.bind_some, Option.bind_none, Option.map_some,
    List.filterMap_cons, List.filterMap_nil, id_eq, List.mem_cons, List.not_mem_nil, or_false, forall_eq_or_imp,
    forall_eq]
  omega

/-- The readings and the days of the scenario; without a reading the date alone decides. -/
@[rule "VAL-31"]
theorem the_dates_of_the_scenario :
    dueOn (some 184610000) 162 = some ("UPCOMING", none) ∧ dueOn (some 190000000) 172 = some ("DUE", some .distance) ∧
    dueOn (some 184610000) 180 = some ("DUE", some .time) ∧ dueOn none 162 = some ("UPCOMING", none) := by decide

end Maintenance

/-! ### VAL-34: a fueling authorized for one station -/

section Station
open Abastevo.AccessAgreement

/-- However many times the station redeems the code, there is one settlement of the agreed price: 943.50
for the 150 litres. Another product, one millilitre or one centavo more is refused before that.
VAL-34 is not marked: this is only its amount. What each side may read is not in the model, and the
scenario refuses a second redemption that the code answers with the first receipt. -/
theorem an_authorization_settles_once_at_the_agreed_price (events : List Event) (until_ : Nat) :
    let v : Voucher := { maxQuantity := 150000, maxTotal := 94350, validUntil := until_ }
    let all := run (.redeem 1 150000 94350 until_ :: events) (v, [])
    Money.expected 150000 6290 = 94350 ∧ all.2 = [94350] ∧ all.1.status = .redeemed := by
  intro v all
  have ok : consume v 1 150000 94350 until_ = .ok := by simp [consume, v]
  have first : all = run events ({ v with status := .redeemed }, [94350]) := by
    simp [all, run, step, ok]
  rw [first, a_finished_voucher_never_changes events _ _ (by simp)]
  exact ⟨by decide, rfl, rfl⟩

end Station

/-! ### Cases: the histories of VAL-10, 11 and 20 and the readings of VAL-31 -/

open Lean

def histories : List (List FuelingsSpans.Fuel) :=
  let part (id : String) (reading quantity : Int) := gasoline id false reading quantity (quantity * 61 / 100)
  ([(20000, 12200), (25000, 15250), (1, 0), (20001, 12200), (0, 0), (1000000000, 1000000000000)].map fun (q, c) =>
    month q c) ++
  [ [part "a" 2000000 15000, part "b" 2300000 20000, part "c" 2650000 18000],
    [part "a" 2000000 15000, part "b" 2300000 20000, part "c" 2650000 18000, gasoline "d" true 2900000 30000 18300],
    [part "a" 2000000 15000, gasoline "d" true 2900000 30000 18300, gasoline "e" true 3200000 30000 18300],
    [part "a" 2000000 15000, part "b" 2300000 20000], [],
    -- Two spans: the ratio of the sums, not the mean of the two ratios.
    month 20000 12200 ++ [gasoline "next" true 1500000 40000 24400] ]

def consumptionCases : Array Json := (histories.map fun events =>
  vector (Json.mkObj [("events", Json.arr (events.map FuelingsSpans.fuelJson).toArray)])
    (match shown events with
      | .error reason => Json.mkObj [("reason", reason), ("usage", 0), ("quantity", 0), ("cents", 0), ("shown", "0"),
          ("rate", 0)]
      | .ok f => Json.mkObj [("reason", ""), ("usage", toJson f.usage), ("quantity", toJson f.quantity),
          ("cents", toJson f.cents), ("shown", toString f.shown), ("rate", toJson f.rate)])).toArray

def maintenanceCases : Array Json :=
  (([none, some 180000000, some 184610000, some 188999999, some 189000000, some 189400000, some 190000000,
      some 190000001, some 190400000] : List (Option Int)).flatMap fun reading =>
    ([0, 162, 172, 173, 180, 181] : List Int).map fun day =>
      vector (Json.mkObj [("reading", toJson reading), ("day", toJson day)])
        (match dueOn reading day with
          | none => Json.null
          | some (state, trigger) =>
            Json.mkObj [("state", state), ("trigger", (trigger.map (·.code)).getD "NONE")])).toArray

def vectors : List Vectors :=
  [ ⟨"core/scenario-consumption", ["VAL-10", "VAL-11", "VAL-20"], consumptionCases⟩,
    ⟨"core/scenario-maintenance", ["VAL-31"], maintenanceCases⟩ ]

end Abastevo.CoreScenarios

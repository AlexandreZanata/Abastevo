import Abastevo.Kernel.Contract

/-! Electric charging: what a session costs, how offers are ordered, what a live status needs and what a new
catalogue may lose (`docs/product/ev/README.md`). Energy is Wh, time is seconds and money is centavos. -/

namespace Abastevo.VehiclesCharging

open Lean

/-! ### The price of a declared session (B-BR-EV-04, -11 and -12) -/

inductive Dimension | energy | charging | idle | session | parking
  deriving DecidableEq, Repr

def Dimension.code : Dimension → String
  | energy => "ENERGY_WH" | charging => "CHARGING_SECOND" | idle => "IDLE_SECOND" | session => "SESSION"
  | parking => "PARKING_SECOND"

def Dimension.timed : Dimension → Bool
  | charging | idle | parking => true
  | energy | session => false

/-- A rate is an exact fraction of a centavo for each base unit. -/
structure Component where
  dimension : Dimension
  num : Nat
  den : Nat := 1
  step : Nat := 1
  grace : Nat := 0
  deriving DecidableEq, Repr

inductive Condition | standard | app | member | employer | unknown
  deriving DecidableEq, Repr

def Condition.code : Condition → String
  | standard => "STANDARD" | app => "APP" | member => "MEMBER" | employer => "EMPLOYER" | unknown => "UNKNOWN"

structure Tariff where
  currency : String := "BRL"
  condition : Condition := .standard
  qualifier : Option String := none
  start : Nat := 100
  until_ : Option Nat := none
  tax : String := "INCLUDED"
  complete : Bool := true
  minimum : Option Nat := none
  maximum : Option Nat := none
  /-- The only rounding that is known: once, at the end, half up. -/
  finalRounding : Bool := true
  components : List Component
  deriving Repr

structure Scenario where
  condition : Condition := .standard
  qualifier : Option String := none
  start : Nat := 200
  end_ : Nat := 300
  energy : Option Int := none
  charging : Option Int := none
  idle : Option Int := none
  session : Option Int := none
  parking : Option Int := none
  deriving Repr

def Scenario.quantity (s : Scenario) : Dimension → Option Int
  | .energy => s.energy | .charging => s.charging | .idle => s.idle | .session => s.session | .parking => s.parking

def maxCentavos : Nat := 1000000000000
def maxSeconds : Nat := 31622400

/-- A benefit names who gives it; the standard price and an unknown one name nobody. -/
def conditionOk (c : Condition) (q : Option String) : Bool :=
  match c, q with
  | .standard, none | .unknown, none => true
  | .app, some q | .member, some q | .employer, some q => decide (0 < q.length ∧ q.length ≤ 128)
  | _, _ => false

def Component.ok (c : Component) : Bool := decide
  (c.num ≤ maxCentavos ∧ 1 ≤ c.den ∧ c.den ≤ 1000000000 ∧ Nat.gcd c.num c.den = 1 ∧ 1 ≤ c.step ∧
    c.step ≤ 1000000000 ∧ c.grace ≤ maxSeconds ∧ (0 < c.grace → c.dimension.timed = true) ∧
    (c.dimension = .session → c.step = 1))

def Tariff.ok (t : Tariff) : Bool :=
  conditionOk t.condition t.qualifier && t.until_.all (decide <| t.start ≤ ·) &&
  decide (1 ≤ t.components.length ∧ t.components.length ≤ 32) && decide (t.components.map (·.dimension)).Nodup &&
  t.components.all Component.ok && t.minimum.all (decide <| · ≤ maxCentavos) &&
  t.maximum.all (decide <| · ≤ maxCentavos) && t.minimum.all fun a => t.maximum.all fun b => decide (a ≤ b)

def quantityOk (d : Dimension) (v : Int) : Bool :=
  match d with
  | .energy => decide (0 ≤ v ∧ v ≤ 1000000000)
  | .session => decide (v = 1)
  | _ => decide (0 ≤ v ∧ v ≤ maxSeconds)

def Scenario.ok (s : Scenario) : Bool :=
  decide (s.start < s.end_) && conditionOk s.condition s.qualifier &&
  [Dimension.energy, .charging, .idle, .session, .parking].all fun d => (s.quantity d).all (quantityOk d)

/-- What is charged for one quantity: a session is one, the free time comes off first and a started step is whole. -/
def billed (c : Component) (v : Nat) : Nat :=
  if c.dimension = .session then 1 else (v - c.grace + (c.step - 1)) / c.step * c.step

/-- Exact sum of the components as one fraction: nothing is rounded here. -/
def exact (s : Scenario) (components : List Component) : Nat × Nat :=
  components.foldr (fun c sum =>
    (sum.1 * c.den + c.num * billed c ((s.quantity c.dimension).getD 0).toNat * sum.2, sum.2 * c.den)) (0, 1)

def halfUp (n d : Nat) : Nat := (2 * n + d) / (2 * d)

theorem half_up_is_near (n d : Nat) (h : 0 < d) :
    2 * (d * halfUp n d) ≤ 2 * n + d ∧ 2 * n < 2 * (d * halfUp n d) + d := by
  have a := Nat.div_add_mod (2 * n + d) (2 * d)
  have b := Nat.mod_lt (2 * n + d) (show 0 < 2 * d by omega)
  rw [Nat.mul_assoc] at a; unfold halfUp; omega

inductive Price | refused (code : String) | unknown (reason : String) | known (cents : Nat)
  deriving DecidableEq, Repr

/-- `charging.Calculate`. -/
def calculate (t : Tariff) (s : Scenario) : Price :=
  if !t.ok then .refused "invalid-tariff"
  else if !s.ok then .refused "invalid-scenario"
  else if t.condition = .unknown ∨ s.condition = .unknown ∨ t.condition ≠ s.condition ∨ t.qualifier ≠ s.qualifier then
    .refused "ineligible-condition"
  else if t.currency ≠ "BRL" then .unknown "UNSUPPORTED_CURRENCY"
  else if t.tax ≠ "INCLUDED" ∨ t.complete = false ∨ t.minimum ≠ none ∨ t.maximum ≠ none ∨ t.finalRounding = false then
    .unknown "UNKNOWN_FEES"
  else if s.start < t.start ∨ t.until_.any (decide <| · < s.end_) then .unknown "MISMATCHED_WINDOW"
  else if t.components.any fun c => (s.quantity c.dimension).isNone then .refused "missing-scenario-quantity"
  else if ¬ t.components.any (·.dimension == .energy) then .unknown "UNKNOWN_FEES"
  else if maxCentavos < halfUp (exact s t.components).1 (exact s t.components).2 then .unknown "OVERFLOW"
  else .known (halfUp (exact s t.components).1 (exact s t.components).2)

/-- What a known price stands on. -/
structure Complete (t : Tariff) (s : Scenario) : Prop where
  valid : t.ok = true ∧ s.ok = true
  sameCondition : t.condition = s.condition ∧ t.condition ≠ .unknown ∧ t.qualifier = s.qualifier
  allFees : t.currency = "BRL" ∧ t.tax = "INCLUDED" ∧ t.complete = true ∧ t.minimum = none ∧ t.maximum = none
  inside : t.start ≤ s.start ∧ ∀ u, t.until_ = some u → s.end_ ≤ u
  quantities : ∀ c ∈ t.components, (s.quantity c.dimension).isSome = true
  energyPriced : ∃ c ∈ t.components, c.dimension = .energy

/-- A price is known only for the same condition and the same giver of the benefit, inside the validity, with the
taxes and all the mandatory components stated and with each quantity declared. An unknown is never a price. -/
@[rule "B-BR-EV-11" "B-BR-EV-12"]
theorem a_known_price_has_its_whole_context (t : Tariff) (s : Scenario) (cents : Nat)
    (h : calculate t s = .known cents) : Complete t s := by
  unfold calculate at h
  split at h; · contradiction
  rename_i a
  split at h; · contradiction
  rename_i b
  split at h; · contradiction
  rename_i c
  split at h; · contradiction
  rename_i d
  split at h; · contradiction
  rename_i e
  split at h; · contradiction
  rename_i f
  split at h; · contradiction
  rename_i g
  split at h; · contradiction
  rename_i i
  refine ⟨⟨by simpa using a, by simpa using b⟩, ?_, ?_, ?_, ?_, ?_⟩
  · simp only [not_or, ne_eq, Decidable.not_not] at c; exact ⟨c.2.2.1, c.1, c.2.2.2⟩
  · simp only [not_or, ne_eq, Decidable.not_not, Bool.not_eq_false] at d e; exact ⟨d, e.1, e.2.1, e.2.2.1, e.2.2.2.1⟩
  · simp only [not_or, Nat.not_lt] at f
    refine ⟨f.1, fun u hu => ?_⟩
    have := f.2; simp [hu] at this; exact this
  · intro c' hc
    simp only [List.any_eq_true, not_exists, not_and, Bool.not_eq_true, Option.isNone_eq_false_iff] at g
    exact g c' hc
  · simp only [Decidable.not_not, List.any_eq_true, beq_iff_eq] at i; exact i

/-- The benefit of a member, of an app or of an employer is never the price of everybody. -/
@[rule "B-BR-EV-11"]
theorem a_benefit_is_never_the_standard_price (t : Tariff) (s : Scenario) (cents : Nat) (h : t.condition ≠ .standard)
    (k : s.condition = .standard) : calculate t s ≠ .known cents := fun e =>
  h ((a_known_price_has_its_whole_context t s cents e).sameCondition.1.trans k)

theorem exact_positive (s : Scenario) (cs : List Component) (h : ∀ c ∈ cs, 0 < c.den) : 0 < (exact s cs).2 := by
  induction cs with
  | nil => simp [exact]
  | cons c cs ih =>
    have := ih fun c' hc => h c' (List.mem_cons_of_mem _ hc)
    exact Nat.mul_pos this (h c List.mem_cons_self)

/-- The total is the exact sum rounded once: it is at most half a centavo away, and it fits the money limit. -/
@[rule "B-BR-EV-04"]
theorem the_total_is_rounded_once_and_fits (t : Tariff) (s : Scenario) (cents : Nat)
    (h : calculate t s = .known cents) :
    0 < (exact s t.components).2 ∧ cents ≤ maxCentavos ∧
    2 * ((exact s t.components).2 * cents) ≤ 2 * (exact s t.components).1 + (exact s t.components).2 ∧
    2 * (exact s t.components).1 < 2 * ((exact s t.components).2 * cents) + (exact s t.components).2 := by
  have valid := (a_known_price_has_its_whole_context t s cents h).valid.1
  have positive : 0 < (exact s t.components).2 := by
    apply exact_positive
    simp only [Tariff.ok, Bool.and_eq_true, List.all_eq_true] at valid
    intro c hc
    have := valid.1.1.1.2 c hc
    simp only [Component.ok, decide_eq_true_eq] at this; omega
  unfold calculate at h
  repeat (split at h; · contradiction)
  rename_i fits
  simp only [Price.known.injEq] at h
  subst h
  exact ⟨positive, by omega, half_up_is_near _ _ positive⟩

/-- A quantity that the person did not declare is refused, never taken as zero. -/
@[rule "B-BR-EV-04"]
theorem a_missing_quantity_is_never_zero (t : Tariff) (s : Scenario) (cents : Nat) (c : Component)
    (h : c ∈ t.components) (k : s.quantity c.dimension = none) : calculate t s ≠ .known cents := fun e => by
  have := (a_known_price_has_its_whole_context t s cents e).quantities c h
  rw [k] at this; contradiction

/-- Inside the free time nothing is charged. After it, the charged amount covers the use and is less than one step
above it. -/
@[rule "B-BR-EV-11"]
theorem steps_and_free_time_are_charged_as_stated (c : Component) (v : Nat) (h : 0 < c.step)
    (k : c.dimension ≠ .session) :
    (v ≤ c.grace → billed c v = 0) ∧ v - c.grace ≤ billed c v ∧ billed c v < v - c.grace + c.step ∧
    billed c v % c.step = 0 := by
  unfold billed; rw [ite_eq_right k]
  have a := Nat.div_add_mod (v - c.grace + (c.step - 1)) c.step
  have b := Nat.mod_lt (v - c.grace + (c.step - 1)) h
  rw [Nat.mul_comm] at a
  refine ⟨fun free => ?_, by omega, by omega, Nat.mul_mod_left _ _⟩
  rw [Nat.div_eq_of_lt (by omega)]; simp

/-! ### The order of the offers (B-BR-EV-12) -/

/-- One offer: its place in the request and its total, when there is one. -/
abbrev Offer := Nat × Option Nat

/-- A known total comes before an unknown one, then the lower total, then the order of the request. -/
def before (a b : Offer) : Bool :=
  match a.2, b.2 with
  | some x, some y => decide (x < y ∨ x = y ∧ a.1 ≤ b.1)
  | some _, none => true
  | none, some _ => false
  | none, none => decide (a.1 ≤ b.1)

/-- `RankHandler.rank`. -/
def rank (offers : List Offer) : List Offer := offers.mergeSort before

/-- No offer disappears and none is added; an offer without a total never comes before one that has it, and the known
ones go from the lowest to the highest. -/
@[rule "B-BR-EV-12"]
theorem an_incomplete_offer_is_never_the_cheapest (offers : List Offer) :
    (rank offers).Perm offers ∧
    (rank offers).Pairwise fun a b => (a.2 = none → b.2 = none) ∧ ∀ x y, a.2 = some x → b.2 = some y → x ≤ y := by
  refine ⟨List.mergeSort_perm _ _, ?_⟩
  have sorted := List.pairwise_mergeSort (le := before)
    (by
      intro a b c h k
      obtain ⟨i, a⟩ := a; obtain ⟨j, b⟩ := b; obtain ⟨l, c⟩ := c
      cases a <;> cases b <;> cases c <;> simp_all [before] <;> omega)
    (by
      intro a b
      obtain ⟨i, a⟩ := a; obtain ⟨j, b⟩ := b
      cases a <;> cases b <;> simp [before] <;> omega) offers
  refine sorted.imp fun {a b} h => ?_
  obtain ⟨i, a⟩ := a; obtain ⟨j, b⟩ := b
  cases a <;> cases b <;> simp_all [before]
  omega

/-! ### The live status of a charger (B-BR-EV-15)

A reading counts from its own second until the age that the contract with the operator accepts. Before and after that
the charger is unknown, not free or busy. The theorems carry no rule: the rule also asks for a source of each
equipment, and the client asks for a whole place. -/

inductive Status | available | unavailable | unknown | other
  deriving DecidableEq, Repr

def Status.code : Status → String
  | available => "AVAILABLE" | unavailable => "UNAVAILABLE" | unknown => "UNKNOWN" | other => "CHARGING"

/-- The answer of the operator: a fault or a status, the second of the reading when it says one, and the seconds that
the contract accepts for a reading. -/
structure Operator where
  /-- The contract with the operator: a credential, its last moment and a reviewed route. -/
  credential : Bool
  expires : Nat
  route : Bool
  fault : Option String
  status : Status
  read : Option Nat
  fresh : Nat
  deriving Repr

inductive Live | shown (s : Status) | refused (reason : String)
  deriving DecidableEq, Repr

def knownFaults : List String :=
  ["wrong-scope", "replay-refused", "stale-timestamp", "provider-outage", "quota-exceeded", "revoked"]

/-- A dated status, as it counts now. -/
def dated (now fresh : Nat) (read : Option Nat) (s : Status) : Live :=
  match read with
  | none => .refused "invalid-state"
  | some t => if now < t then .shown .unknown else if t + fresh ≤ now then .shown .unknown else .shown s

/-- `licensed.Client.Status`. -/
def live (now : Nat) (o : Operator) : Live :=
  if o.credential = false then .refused "no-credential"
  else if o.expires ≤ now then .refused "grant-expired"
  else if o.route = false then .refused "route-unpinned"
  else match o.fault with
    | some f => .refused (if f ∈ knownFaults then f else "invalid-state")
    | none => match o.status with
      | .available => dated now o.fresh o.read .available
      | .unavailable => dated now o.fresh o.read .unavailable
      | .unknown => .shown .unknown
      | .other => .refused "invalid-state"

/-- A charger is shown as available only when an operator with a credential, a current grant and a reviewed route said
so, without a fault, in a reading that is not of the future and has not passed the accepted age. -/
theorem available_needs_an_authorised_current_reading (now : Nat) (o : Operator) (h : live now o = .shown .available) :
    o.credential = true ∧ now < o.expires ∧ o.route = true ∧ o.fault = none ∧ o.status = .available ∧
      ∃ t, o.read = some t ∧ t ≤ now ∧ now < t + o.fresh := by
  obtain ⟨c, e, r, f, s, d, a⟩ := o
  unfold live at h; simp only at h
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  cases f with
  | some f => simp at h
  | none =>
    cases s <;> cases d <;> simp only [dated] at h <;> (try contradiction) <;>
      (split at h; · simp at h) <;> (split at h; · simp at h) <;> simp_all <;> omega

/-- An outage, an expired grant, a status that nobody knows, an old reading or one of the future never becomes a status
that is shown as live. -/
theorem trouble_is_never_a_live_status (now : Nat) (o : Operator) (s : Status)
    (h : o.fault ≠ none ∨ o.expires ≤ now ∨ o.status = .unknown ∨ o.status = .other ∨
      ∃ t, o.read = some t ∧ (now < t ∨ t + o.fresh ≤ now)) (k : live now o = .shown s) :
    s = .unknown := by
  obtain ⟨c, e, r, f, w, d, a⟩ := o
  unfold live at k; simp only at k h
  split at k; · contradiction
  split at k; · contradiction
  split at k; · contradiction
  cases f with
  | some f => simp at k
  | none =>
    cases w <;> cases d <;> simp only [dated] at k <;> (try split at k) <;> (try split at k) <;> simp_all <;> omega

/-! ### What a new catalogue may lose (B-BR-EV-06) -/

/-- Chargers of one state before and after. -/
def allowedLoss (old : Nat) : Nat := old / 100 * 15 + old % 100 * 15 / 100
def drops (old next : Nat) : Bool := decide (next < old - allowedLoss old)

/-- The limit is 15% rounded down, whatever the size, without the product that could overflow. -/
@[rule "B-BR-EV-06"]
theorem a_state_that_lost_more_than_15_percent_stops_the_catalogue (old next : Nat) :
    drops old next = true ↔ 100 * next + 15 * old < 100 * old := by
  unfold drops allowedLoss; rw [decide_eq_true_eq]; omega

/-- A partial import that brings nothing of a state is always one of those, so it cannot close its chargers. -/
@[rule "B-BR-EV-06"]
theorem a_missing_state_never_closes_its_chargers (old : Nat) (h : 0 < old) : drops old 0 = true := by
  rw [a_state_that_lost_more_than_15_percent_stops_the_catalogue]; omega

/-! ### Cases for the code -/

def optNat : Option Nat → Json
  | none => Json.null
  | some n => n
def optInt : Option Int → Json
  | none => Json.null
  | some n => n
def optText : Option String → Json
  | none => Json.null
  | some s => s

def Tariff.json (t : Tariff) : Json := Json.mkObj
  [("currency", t.currency), ("condition", t.condition.code), ("qualifier", optText t.qualifier), ("start", t.start),
   ("until", optNat t.until_), ("tax", t.tax), ("complete", t.complete), ("minimum", optNat t.minimum),
   ("maximum", optNat t.maximum), ("final_rounding", t.finalRounding),
   ("components", Json.arr (t.components.map fun c => Json.mkObj
      [("dimension", c.dimension.code), ("num", c.num), ("den", c.den), ("step", c.step), ("grace", c.grace)]).toArray)]

def Scenario.json (s : Scenario) : Json := Json.mkObj
  [("condition", s.condition.code), ("qualifier", optText s.qualifier), ("start", s.start), ("end", s.end_),
   ("energy", optInt s.energy), ("charging", optInt s.charging), ("idle", optInt s.idle),
   ("session", optInt s.session), ("parking", optInt s.parking)]

def tariffCases : Array Json :=
  let one (t : Tariff) (s : Scenario) := vector (Json.mkObj [("tariff", t.json), ("scenario", s.json)])
    (match calculate t s with
      | .refused c => Json.mkObj [("state", "REFUSED"), ("reason", c), ("cents", Json.null)]
      | .unknown r => Json.mkObj [("state", "UNKNOWN"), ("reason", r), ("cents", Json.null)]
      | .known n => Json.mkObj [("state", "KNOWN"), ("reason", ""), ("cents", n)])
  let kwh : Component := { dimension := .energy, num := 199, den := 1000 }
  let base : Tariff := { components := [kwh] }
  let whole : Tariff := { components := [kwh, { dimension := .charging, num := 1, den := 60, step := 60, grace := 600 },
    { dimension := .idle, num := 5, den := 3, step := 60, grace := 300 }, { dimension := .session, num := 250 },
    { dimension := .parking, num := 1, den := 7, step := 900 }] }
  let ten : Scenario := { energy := some 10000 }
  let all : Scenario :=
    { energy := some 12345, charging := some 3601, idle := some 301, session := some 1, parking := some 5400 }
  let conditions : List (Condition × Option String) :=
    [(.standard, none), (.app, some "a"), (.member, some "a"), (.member, some "b"), (.employer, some "a"),
     (.unknown, none), (.standard, some "a"), (.member, none), (.app, some "")]
  let tariffs : List Tariff :=
    [ base, whole, { base with currency := "USD" }, { base with tax := "EXCLUDED" }, { base with tax := "UNKNOWN" },
      { base with complete := false }, { base with minimum := some 1 }, { base with maximum := some 1 },
      { base with minimum := some 2, maximum := some 1 }, { base with finalRounding := false },
      { base with start := 200 }, { base with start := 201 }, { base with until_ := some 300 },
      { base with until_ := some 299 }, { base with until_ := some 99 }, { base with until_ := some 100 },
      { base with components := [] }, { base with components := [kwh, kwh] },
      { base with components := [{ dimension := .session, num := 100 }] },
      { base with components := [{ kwh with num := 2, den := 4 }] },
      { base with components := [{ kwh with den := 0 }] },
      { base with components := [{ kwh with num := 0, den := 1 }] },
      { base with components := [{ kwh with num := 0, den := 2 }] },
      { base with components := [{ kwh with step := 0 }] },
      { base with components := [{ kwh with step := 1000 }] },
      { base with components := [{ kwh with step := 1000000001 }] },
      { base with components := [{ kwh with grace := 1 }] },
      { base with components := [{ kwh with num := 1000000000000, den := 1 }] },
      { base with components := [{ kwh with num := 1000000000001, den := 1 }] },
      { base with components := [{ kwh with num := 100000000, den := 1 }] },
      { base with components := [{ kwh with num := 1, den := 20000 }] },
      { base with components := [{ kwh with num := 1, den := 20001 }] },
      { base with components := [kwh, { dimension := .session, num := 100, step := 2 }] },
      { base with components := [kwh, { dimension := .idle, num := 1, grace := 31622400 }] },
      { base with components := [kwh, { dimension := .idle, num := 1, grace := 31622401 }] } ]
  let scenarios : List Scenario :=
    [ ten, all, {}, { ten with energy := some 0 }, { ten with energy := some (-1) },
      { ten with energy := some 1000000000 },
      { ten with energy := some 1000000001 }, { ten with end_ := 200 }, { all with charging := some 600 },
      { all with charging := some 601 }, { all with idle := some 300 }, { all with idle := some 360 },
      { all with parking := some 0 }, { all with parking := some 901 }, { all with session := some 2 },
      { all with session := some 0 }, { all with charging := some 31622400 }, { all with charging := some 31622401 },
      { all with idle := none }, { all with session := none } ]
  ((tariffs.flatMap fun t => [ten, all].map fun s => one t s) ++
    ([base, whole].flatMap fun t => scenarios.map fun s => one t s) ++
    (conditions.flatMap fun (c, q) => conditions.map fun (d, r) =>
      one { base with condition := c, qualifier := q } { ten with condition := d, qualifier := r })).toArray

def rankCases : Array Json :=
  let one (totals : List (Option Nat)) := vector (Json.arr (totals.map optNat).toArray)
    (Json.arr ((rank (totals.zipIdx.map fun (t, i) => (i, t))).map fun o => Json.mkObj
      [("index", o.1), ("total", optNat o.2)]).toArray)
  ([[some 100], [none], [some 200, some 100], [none, some 100], [some 100, none], [none, none],
    [some 5, some 5, some 5], [some 5, none, some 5, none, some 4], [none, none, some 0, some 1, some 0],
    [some 3, some 2, some 1, none, some 9, some 2], [none, some 1000000, none, some 999999, none, some 0, some 1000000]]
    |>.map one).toArray

def liveCases : Array Json :=
  let one (now : Nat) (o : Operator) := vector
    (Json.mkObj [("now", now), ("credential", o.credential), ("expires", o.expires), ("route", o.route),
      ("fault", optText o.fault), ("status", o.status.code), ("read", match o.read with
        | none => Json.null
        | some second => second), ("fresh", o.fresh)])
    (match live now o with
      | .shown s => Json.mkObj [("shown", s.code), ("refused", "")]
      | .refused r => Json.mkObj [("shown", ""), ("refused", r)])
  let bools : List Bool := [true, false]
  let answers : List (Option String × Status) :=
    [(none, .available), (none, .unavailable), (none, .unknown), (none, .other), (some "strange", .available)] ++
      knownFaults.map fun f => (some f, .available)
  let moments : List Nat := [99, 100, 101]
  -- Readings around the two limits, one of 31 years ago and one of 31 years from now.
  let today := 1000000000
  let ages : List Nat := [0, today - 61, today - 60, today - 59, today, today + 1, 2 * today]
  ((answers.flatMap fun (f, s) => [some 99, none].map fun t => one 99 ⟨true, 100, true, f, s, t, 60⟩) ++
    (moments.flatMap fun n => bools.flatMap fun (c : Bool) => bools.map fun (r : Bool) =>
      one n ⟨c, 100, r, none, .available, some n, 60⟩) ++
    ([Status.available, .unavailable, .unknown].flatMap fun s => ages.map fun t =>
      one today ⟨true, today + 60, true, none, s, some t, 60⟩)).toArray

def dropCases : Array Json :=
  let one (old next : Nat) := vector (Json.mkObj [("before", old), ("after", next)]) (drops old next)
  let olds : List Nat := [0, 1, 6, 7, 19, 20, 99, 100, 101, 113, 1000]
  ((olds.flatMap fun o => [0, o * 85 / 100 - 1, o * 85 / 100, o * 85 / 100 + 1, o, o + 1].map fun n => one o n) ++
    [one 9007199254740993 7656119366529844, one 9007199254740993 7656119366529843]).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/charge-tariff", ["B-BR-EV-04", "B-BR-EV-11", "B-BR-EV-12"], tariffCases⟩,
    ⟨"vehicles/charge-rank", ["B-BR-EV-12"], rankCases⟩,
    ⟨"vehicles/charge-live", ["B-BR-EV-15"], liveCases⟩,
    ⟨"vehicles/charge-coverage", ["B-BR-EV-06"], dropCases⟩ ]

end Abastevo.VehiclesCharging

import Abastevo.Kernel.Contract

/-! The cost that a company recognizes: the one expense of a stored fueling, and the expense that a driver sends
(`docs/enterprise/contract.md`, B-BR-EMP-444 to 447). Money is whole centavos. An identity is a number; 0 is one that
is not canonical. -/

namespace Abastevo.Emp4Expense

open Lean (Json toJson)

inductive Origin | fueling | direct | other
  deriving DecidableEq

def Origin.code : Origin → String | fueling => "FUELING" | direct => "DIRECT" | other => "WORK_ORDER"

inductive Payer | company | employee | other
  deriving DecidableEq

def Payer.code : Payer → String | company => "COMPANY" | employee => "EMPLOYEE" | other => "SUPPLIER"

def ceiling : Int := 1000000000000

def fuel : String := "FUEL"
def direct : List String := ["FINE", "INSURANCE", "LEASE", "MAINTENANCE", "OTHER", "PARKING", "TOLL"]

/-- What a fueling and its cost have in common. -/
structure Facts where
  operation : Nat := 31
  digest : Nat := 1
  asset : Nat := 21
  author : Nat := 3
  employee : Nat := 5
  enrollment : Nat := 4
  payer : Payer := .employee
  minute : Int := 0
  /-- The time zone of the device, by a number, and its distance from UTC in seconds. -/
  zone : Nat := 1
  offset : Int := -14400
  unit : Option Nat := some 60
  centre : Option Nat := some 61
  submitted : Bool := true
  deriving DecidableEq

structure Fueling where
  id : Nat := 30
  facts : Facts := {}
  revision : Int := 1
  paid : Int := 97350
  deriving DecidableEq

structure Record where
  id : Nat := 70
  origin : Origin := .fueling
  source : Nat := 30
  /-- 0 when it names no fueling. -/
  fueling : Nat := 30
  sourceRevision : Int := 1
  facts : Facts := {}
  category : String := fuel
  paid : Int := 97350
  company : Int := 97350
  /-- The day of the month to which the cost belongs. -/
  day : Nat := 1
  revision : Int := 1
  deriving DecidableEq

/-! ### The expense of a fueling (B-BR-EMP-445) -/

def Facts.proven (f : Facts) (zoned : Bool) : Bool :=
  f.submitted && decide (f.payer ≠ .other) && decide (f.digest ≠ 0) && !(f.centre.isSome && f.unit.isNone) &&
    decide (f.unit.isSome = zoned) && [f.operation, f.asset, f.author, f.employee, f.enrollment].all (· ≠ 0) &&
    f.unit.all (· ≠ 0) && f.centre.all (· ≠ 0)

/-- `ProjectFueling`. `zoned` says that the time zone of a unit is given. -/
def project (expense : Nat) (f : Fueling) (zoned : Bool) : Option Record :=
  if f.revision = 1 ∧ f.facts.proven zoned = true ∧ f.id ≠ 0 ∧ expense ≠ 0 ∧ 0 ≤ f.paid ∧ f.paid ≤ ceiling then
    some { id := expense, source := f.id, fueling := f.id, facts := f.facts, paid := f.paid, company := f.paid }
  else none

/-- The expense of a fueling is a cost of fuel of exactly its paid total, for the company the same amount, with the
payer, the vehicle, the author and the place of the fueling. Only its own identity is new. -/
@[rule "B-BR-EMP-445"]
theorem the_expense_is_the_paid_total_of_the_fueling (expense : Nat) (f : Fueling) (zoned : Bool) (r : Record)
    (h : project expense f zoned = some r) :
    r.origin = .fueling ∧ r.source = f.id ∧ r.fueling = f.id ∧ r.category = "FUEL" ∧ r.paid = f.paid ∧
      r.company = f.paid ∧ r.facts = f.facts ∧ r.id = expense ∧ r.revision = 1 ∧ 0 ≤ r.paid ∧ r.paid ≤ ceiling := by
  unfold project at h
  split at h
  · rename_i c; simp only [Option.some.injEq] at h; subst h
    exact ⟨rfl, rfl, rfl, rfl, rfl, rfl, rfl, rfl, rfl, c.2.2.2.2⟩
  · simp at h

/-! ### One cost, whatever is asked again (B-BR-EMP-446) -/

/-- `sameCost`: everything but the identity of the expense. -/
def sameCost (a b : Record) : Bool := decide ({ a with id := 0 } = { b with id := 0 })

inductive Decision | insert | unchanged | stale | unavailable
  deriving DecidableEq

def Decision.code : Decision → String
  | insert => "INSERT" | unchanged => "UNCHANGED" | stale => "STALE" | unavailable => "UNAVAILABLE"

/-- `DecideProjection`. -/
def decide_ (requested : Record) (stored : Option Record) : Decision :=
  if requested.origin ≠ .fueling ∨ requested.fueling = 0 ∨ requested.source ≠ requested.fueling ∨
      requested.sourceRevision < 1 then .unavailable
  else match stored with
    | none => .insert
    | some s =>
      if s.origin ≠ requested.origin ∨ s.fueling ≠ requested.fueling ∨ s.source ≠ requested.source then .unavailable
      else if requested.sourceRevision < s.sourceRevision then .stale
      else if s.sourceRevision < requested.sourceRevision ∨ sameCost requested s = false then .unavailable
      else .unchanged

/-- What is stored for the fueling after one request. -/
def serve (stored : Option Record) (requested : Record) : Option Record :=
  if decide_ requested stored = .insert then some requested else stored

/-- The first expense that is stored for a fueling stays as it is, whatever is requested after it. -/
@[rule "B-BR-EMP-446"]
theorem a_stored_expense_is_never_overwritten (s : Record) (requests : List Record) :
    requests.foldl serve (some s) = some s := by
  induction requests with
  | nil => rfl
  | cons r rest ih =>
    have : serve (some s) r = some s := by
      have never : decide_ r (some s) ≠ .insert := by
        unfold decide_
        dsimp only
        repeat' split
        all_goals simp
      simp [serve, never]
    rw [List.foldl_cons, this]; exact ih

/-- So the recognized amount of a fueling is counted once: after any number of projections of it, under whatever new
identities, there is one expense, of the paid total. -/
@[rule "B-BR-EMP-446" "B-BR-EMP-445"]
theorem a_fueling_costs_its_paid_total_once (f : Fueling) (zoned : Bool) (first : Record) (requests : List Record)
    (own : ∀ r ∈ first :: requests, ∃ expense, project expense f zoned = some r) :
    (first :: requests).foldl serve none = some first ∧ first.paid = f.paid ∧
      ∀ r ∈ requests, decide_ r (some first) = .unchanged := by
  have shape : ∀ r ∈ first :: requests, decide_ r none = .insert ∧ { r with id := 0 } = { first with id := 0 } ∧
      r.sourceRevision = 1 ∧ r.paid = f.paid := by
    obtain ⟨e₀, h₀⟩ := own first (by simp)
    intro r m
    obtain ⟨e, h⟩ := own r m
    unfold project at h h₀
    split at h
    · rename_i c
      simp only [Option.some.injEq] at h
      rw [ite_eq_left ⟨c.1, c.2.1, c.2.2.1, by
        intro z; rw [z] at h₀; simp at h₀, c.2.2.2.2⟩] at h₀
      simp only [Option.some.injEq] at h₀
      subst h h₀
      exact ⟨by simp [decide_, c.2.2.1], rfl, rfl, rfl⟩
    · simp at h
  have one := shape first (by simp)
  refine ⟨?_, one.2.2.2, fun r m => ?_⟩
  · rw [List.foldl_cons]
    have : serve none first = some first := by simp [serve, one.1]
    rw [this]; exact a_stored_expense_is_never_overwritten first requests
  · obtain ⟨a, b, c, _⟩ := shape r (List.mem_cons_of_mem _ m)
    have same := congrArg Record.origin b
    have fuelled := congrArg Record.fueling b
    have sourced := congrArg Record.source b
    dsimp only at same fuelled sourced
    unfold decide_ at a ⊢
    split at a
    · simp at a
    rename_i good
    rw [ite_eq_right good]
    dsimp only
    rw [ite_eq_right (by simp [same, fuelled, sourced]), ite_eq_right (by omega), ite_eq_right (by
      simp only [sameCost, b, decide_true, Bool.true_eq_false, or_false]; omega)]

/-- An older projection is stale; a newer one, or one with other facts, waits. None of the three writes. -/
@[rule "B-BR-EMP-446"]
theorem another_projection_is_stale_or_waits (r s : Record) (same : s.origin = r.origin ∧ s.fueling = r.fueling ∧
    s.source = r.source) (own : decide_ r none = .insert) :
    (decide_ r (some s) = .stale ↔ r.sourceRevision < s.sourceRevision) ∧
    (decide_ r (some s) = .unchanged ↔ r.sourceRevision = s.sourceRevision ∧ { r with id := 0 } = { s with id := 0 }) ∧
    (decide_ r (some s) = .unavailable ∨ decide_ r (some s) = .stale ∨ decide_ r (some s) = .unchanged) := by
  unfold decide_ at own ⊢
  split at own
  · simp at own
  rename_i good
  rw [ite_eq_right good]
  dsimp only
  rw [ite_eq_right (by simp [same])]
  split
  · rename_i old; simp only [true_iff, reduceCtorEq, false_iff, or_false, or_true, and_true]
    exact ⟨old, by omega⟩
  · rename_i late
    split
    · rename_i other
      refine ⟨by simp; omega, ?_, .inl rfl⟩
      simp only [reduceCtorEq, false_iff, not_and]
      rcases other with x | x
      · omega
      · intro _ e; simp [sameCost, e] at x
    · rename_i fine
      simp only [not_or, Bool.not_eq_false, sameCost, decide_eq_true_eq] at fine
      exact ⟨by simp; omega, by simp only [true_iff]; exact ⟨by omega, fine.2⟩, .inr (.inr rfl)⟩

/-! ### What a stored expense may be (B-BR-EMP-444) -/

/-- `Record.Expense`: whether a stored record is a cost at all. -/
def Record.sound (r : Record) : Bool :=
  decide (r.revision = 1) && decide (r.sourceRevision = 1) && r.facts.submitted && decide (r.facts.payer ≠ .other) &&
  (match r.origin with
    | .fueling => decide (r.category = fuel) && decide (r.source = r.fueling) && decide (r.fueling ≠ 0)
    | .direct => direct.contains r.category && decide (r.fueling = 0) && decide (r.source = r.id)
    | .other => false) &&
  decide (r.id ≠ 0) && decide (0 ≤ r.company) && decide (r.company ≤ r.paid) && decide (r.paid ≤ ceiling)

/-- A stored cost comes from a fueling or from itself. The one of a fueling is of fuel, the other never is and names no
fueling; the company never pays more than was paid. -/
@[rule "B-BR-EMP-444"]
theorem a_stored_cost_has_one_of_two_origins (r : Record) (h : r.sound = true) :
    (r.origin = .fueling ∧ r.category = "FUEL" ∧ r.source = r.fueling ∧ r.fueling ≠ 0 ∨
      r.origin = .direct ∧ r.category ∈ direct ∧ r.category ≠ "FUEL" ∧ r.fueling = 0 ∧ r.source = r.id) ∧
      0 ≤ r.company ∧ r.company ≤ r.paid ∧ r.paid ≤ ceiling ∧ r.revision = 1 ∧ r.sourceRevision = 1 := by
  unfold Record.sound at h
  simp only [Bool.and_eq_true, decide_eq_true_eq] at h
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨a, b⟩, _⟩, _⟩, o⟩, _⟩, c⟩, d⟩, e⟩ := h
  refine ⟨?_, c, d, e, a, b⟩
  cases k : r.origin <;> simp only [k, Bool.and_eq_true, decide_eq_true_eq, Bool.false_eq_true] at o
  · exact .inl ⟨rfl, o.1.1, o.1.2, o.2⟩
  · have mine : r.category ∈ direct := by simpa using o.1.1
    refine .inr ⟨rfl, mine, fun f => ?_, o.1.2, o.2⟩
    rw [f] at mine; revert mine; decide

/-- What is projected from a fueling can be stored. -/
@[rule "B-BR-EMP-444"]
theorem a_projected_expense_can_be_stored (expense : Nat) (f : Fueling) (zoned : Bool) (r : Record)
    (h : project expense f zoned = some r) : r.sound = true := by
  unfold project at h
  split at h
  · rename_i c
    simp only [Option.some.injEq] at h; subst h
    have p := c.2.1
    simp only [Facts.proven, Bool.and_eq_true, decide_eq_true_eq] at p
    simp [Record.sound, c, p.1.1.1.1.1.1.1, p.1.1.1.1.1.1.2]
  · simp at h

/-! ### The expense that a driver sends (B-BR-EMP-447) -/

inductive Keys | exact | missing | extra
  deriving DecidableEq

def Keys.code : Keys → String | exact => "EXACT" | missing => "MISSING" | extra => "EXTRA"

/-- A reference that may be there: absent, an identity, or something else. -/
inductive Reference | absent | valid | wrong
  deriving DecidableEq

def Reference.code : Reference → String | absent => "ABSENT" | valid => "VALID" | wrong => "WRONG"

structure Submission where
  /-- The operation, its entity without a revision and its identity are those of an expense. -/
  entity : Bool := true
  keys : Keys := .exact
  asset : Bool := true
  category : String := "TOLL"
  /-- `none` when the text is not a canonical amount. -/
  paid : Option Int := some 1250
  company : Option Int := some 1250
  payer : Payer := .employee
  /-- The field `trip_id` of the payload. -/
  trip : Reference := .absent
  attachments : Bool := false
  depends : Bool := false
  /-- The soft reference to a trip, which only an intake with the trips takes. -/
  soft : Reference := .absent
  withTrips : Bool := false
  deriving DecidableEq

def isUpper (c : Char) : Bool := decide ('A' ≤ c) && decide (c ≤ 'Z')

/-- The profile of a category code. -/
def isCode (s : String) : Bool := match s.toList with
  | [] => false
  | c :: rest => isUpper c && decide (rest.length ≤ 63) &&
      rest.all fun c => isUpper c || (decide ('0' ≤ c) && decide (c ≤ '9')) || c == '_'

def isAmount (value : Option Int) : Bool := value.any fun n => decide (0 ≤ n) && decide (n ≤ ceiling)

def Submission.wrong (s : Submission) : Bool :=
  !s.entity || decide (s.keys ≠ .exact) || !s.asset || !isCode s.category || decide (s.category = fuel) ||
    !isAmount s.paid || !isAmount s.company || decide (s.payer = .other) || decide (s.trip = .wrong) ||
    decide (s.paid.getD 0 < s.company.getD 0)

/-- A form that the contract knows and this version does not take yet. -/
def Submission.later (s : Submission) : Bool :=
  decide (s.trip = .valid) || !direct.contains s.category || s.attachments || s.depends ||
    (decide (s.soft ≠ .absent) && !(s.withTrips && decide (s.soft = .valid)))

inductive Answer | accepted | malformed | unsupported
  deriving DecidableEq

def Answer.code : Answer → String
  | accepted => "ACCEPTED" | malformed => "MALFORMED" | unsupported => "UNSUPPORTED"

/-- `ParseOperation` and `ParseOperationWithTrip`. -/
def Submission.read (s : Submission) : Answer :=
  if s.wrong = true then .malformed else if s.later = true then .unsupported else .accepted

/-- What is accepted is one direct expense of one of the seven categories, with whole amounts, the part of the company
inside the paid total, and a known payer. -/
@[rule "B-BR-EMP-447"]
theorem an_accepted_submission_is_a_direct_expense (s : Submission) (h : s.read = .accepted) :
    s.category ∈ direct ∧ s.keys = .exact ∧ s.asset = true ∧ s.payer ≠ .other ∧ s.trip = .absent ∧
      s.attachments = false ∧ s.depends = false ∧
      ∃ paid company, s.paid = some paid ∧ s.company = some company ∧ 0 ≤ company ∧ company ≤ paid ∧
        paid ≤ ceiling := by
  unfold Submission.read at h
  split at h
  · simp at h
  rename_i right
  split at h
  · simp at h
  rename_i now
  simp only [Submission.wrong, Submission.later, Bool.or_eq_true, Bool.not_eq_true', decide_eq_true_eq, not_or,
    Bool.not_eq_true, Bool.not_eq_false, Decidable.not_not] at right now
  obtain ⟨⟨⟨⟨⟨⟨⟨⟨⟨_, keys⟩, asset⟩, _⟩, _⟩, paid⟩, company⟩, payer⟩, trip⟩, less⟩ := right
  obtain ⟨⟨⟨⟨noTrip, known⟩, attachments⟩, depends⟩, _⟩ := now
  refine ⟨by simpa using known, keys, asset, payer, by cases t : s.trip <;> simp_all, attachments, depends, ?_⟩
  cases p : s.paid with
  | none => simp [isAmount, p] at paid
  | some p' =>
    cases c : s.company with
    | none => simp [isAmount, c] at company
    | some c' =>
      simp only [isAmount, p, c, Option.any_some, Bool.and_eq_true, decide_eq_true_eq, Option.getD_some]
        at paid company less
      exact ⟨p', c', rfl, rfl, company.1, by omega, paid.2⟩

/-- A cost of fuel is never sent as an expense, and more for the company than was paid is never taken: both are final
refusals. -/
@[rule "B-BR-EMP-447"]
theorem fuel_and_a_larger_company_part_are_refused (s : Submission) :
    (s.category = "FUEL" → s.read = .malformed) ∧
      (∀ paid company, s.paid = some paid → s.company = some company → paid < company → s.read = .malformed) := by
  refine ⟨fun f => ?_, fun p c ep ec less => ?_⟩
  · have : s.wrong = true := by simp [Submission.wrong, f, fuel]
    simp [Submission.read, this]
  · have : s.wrong = true := by simp [Submission.wrong, ep, ec, less]
    simp [Submission.read, this]

/-- Only a form that is right in every field waits for a later version; a wrong one never waits. -/
@[rule "B-BR-EMP-447"]
theorem only_a_right_form_waits (s : Submission) : s.read = .unsupported ↔ s.wrong = false ∧ s.later = true := by
  unfold Submission.read
  split
  · rename_i w; simp [w]
  · rename_i w; split <;> simp_all

/-! ### Cases for the code -/

def Facts.json (f : Facts) : List (String × Json) := [("operation", toJson f.operation), ("digest", toJson f.digest),
  ("asset", toJson f.asset), ("author", toJson f.author), ("employee", toJson f.employee),
  ("enrollment", toJson f.enrollment), ("payer", f.payer.code), ("minute", toJson f.minute),
  ("zone", toJson f.zone), ("offset", toJson f.offset), ("unit", toJson f.unit),
  ("centre", toJson f.centre), ("submitted", f.submitted)]

def Record.json (r : Record) : Json := Json.mkObj (r.facts.json ++ [("id", toJson r.id), ("origin", r.origin.code),
  ("source", toJson r.source), ("fueling", toJson r.fueling), ("sourceRevision", toJson r.sourceRevision),
  ("category", r.category), ("paid", toJson r.paid), ("company", toJson r.company), ("day", toJson r.day),
  ("revision", toJson r.revision)])

def someFacts : List Facts :=
  let f : Facts := {}
  [f, { f with operation := 32 }, { f with digest := 2 }, { f with asset := 22 }, { f with author := 7 },
    { f with employee := 8 }, { f with enrollment := 9 }, { f with payer := .company }, { f with minute := 1 },
    { f with zone := 2 }, { f with offset := -10800 }, { f with unit := some 62 },
    { f with centre := some 63 }, { f with centre := none }, { f with submitted := false }]

def projectCases : Array Json := Id.run do
  let f : Facts := {}
  let g : Fueling := {}
  let mut all : List (Nat × Fueling × Bool) := []
  for facts in someFacts ++ [{ f with operation := 0 }, { f with digest := 0 }, { f with asset := 0 },
      { f with author := 0 }, { f with employee := 0 }, { f with enrollment := 0 }, { f with payer := .other },
      { f with unit := some 0 }, { f with centre := some 0 }] do
    all := all ++ [(70, { g with facts }, true)]
  for zoned in [false, true] do
    for (unit, centre) in ([(none, none), (some 60, none), (none, some 61), (some 60, some 61)] :
        List (Option Nat × Option Nat)) do
      all := all ++ [(70, { g with facts := { f with unit, centre } }, zoned)]
  for paid in ([-1, 0, 1, ceiling, ceiling + 1] : List Int) do all := all ++ [(70, { g with paid }, true)]
  for revision in ([0, 1, 2] : List Int) do all := all ++ [(70, { g with revision }, true)]
  all := all ++ [(0, g, true), (71, g, true), (70, { g with id := 0 }, true), (70, { g with id := 33 }, true)]
  return (all.map fun (expense, f, zoned) =>
    vector (Json.mkObj ([("expense", toJson expense), ("zoned", toJson zoned), ("id", toJson f.id),
        ("revision", toJson f.revision), ("paid", toJson f.paid)] ++ f.facts.json))
      (match project expense f zoned with | some r => r.json | none => Json.null)).toArray

def decideCases : Array Json := Id.run do
  let one : Record := {}
  let mut all : List (Record × Option Record) := [(one, none), ({ one with origin := .direct }, none),
    ({ one with fueling := 0 }, none), ({ one with fueling := 0, source := 0 }, none),
    ({ one with source := 33 }, none), ({ one with sourceRevision := 0 }, none),
    ({ one with sourceRevision := 2 }, none), ({ one with id := 71 }, some one)]
  for facts in someFacts do all := all ++ [(one, some { one with facts })]
  for sourceRevision in ([1, 2, 3] : List Int) do
    for theirs in ([1, 2, 3] : List Int) do
      all := all ++ [({ one with sourceRevision }, some { one with sourceRevision := theirs }),
        ({ one with sourceRevision, paid := 1 }, some { one with sourceRevision := theirs })]
  for other in ([{ one with fueling := 33, source := 33 }, { one with origin := .direct }, { one with source := 33 },
      { one with paid := 97349 }, { one with company := 97349 }, { one with category := "OTHER" },
      { one with revision := 2 }, { one with id := 71 }, { one with day := 2 }] : List Record) do
    all := all ++ [(one, some other)]
  return (all.map fun (r, s) => vector (Json.mkObj [("requested", r.json),
    ("stored", match s with | some s => s.json | none => Json.null)]) (Json.str (decide_ r s).code)).toArray

def storedCases : Array Json := Id.run do
  let own : Record := {}
  let mine : Record := { origin := .direct, source := 70, fueling := 0, category := "TOLL" }
  let mut all : List Record := [own, mine, { own with origin := .other }, { mine with origin := .other }]
  for category in "FUEL" :: "MEALS" :: "" :: direct do all := all ++ [{ own with category }, { mine with category }]
  for r in [own, mine] do
    for (paid, company) in ([(0, 0), (10, 0), (10, 9), (10, 10), (10, 11), (10, -1), (ceiling, ceiling),
        (ceiling + 1, 5)] : List (Int × Int)) do
      all := all ++ [{ r with paid, company }]
    all := all ++ [{ r with revision := 2 }, { r with sourceRevision := 2 }, { r with id := 0 }, { r with id := 71 },
      { r with fueling := 33 }, { r with source := 33 }, { r with fueling := 0 },
      { r with source := 70, fueling := 70 },
      { r with facts := { submitted := false } }, { r with facts := { payer := .other } },
      { r with facts := { payer := .company } }]
  return (all.map fun r => vector r.json (toJson r.sound)).toArray

def Submission.json (s : Submission) : Json := Json.mkObj [("entity", s.entity), ("keys", s.keys.code),
  ("asset", s.asset), ("category", s.category), ("paid", toJson s.paid), ("company", toJson s.company),
  ("payer", s.payer.code), ("trip", s.trip.code), ("attachments", s.attachments), ("depends", s.depends),
  ("soft", s.soft.code), ("withTrips", s.withTrips)]

def readCases : Array Json := Id.run do
  let good : Submission := {}
  let long (n : Nat) : String := String.ofList (List.replicate n 'A')
  let mut all : List Submission := []
  for category in direct ++ ["FUEL", "MEALS", "A", "", "toll", "Toll", "1TOLL", "_TOLL", "T1_2", "TOLL ", "TOLL-1",
      "PEDÁGIO", long 64, long 65] do
    all := all ++ [{ good with category }, { good with category, attachments := true }]
  for paid in ([none, some (-1), some 0, some 1250, some ceiling, some (ceiling + 1)] : List (Option Int)) do
    for company in ([none, some (-1), some 0, some 1249, some 1250, some 1251, some ceiling] : List (Option Int)) do
      all := all ++ [{ good with paid, company }]
  for payer in [Payer.company, .employee, .other] do
    all := all ++ [{ good with payer }, { good with payer, depends := true }]
  for trip in [Reference.absent, .valid, .wrong] do
    for soft in [Reference.absent, .valid, .wrong] do
      for withTrips in [false, true] do
        all := all ++ [{ good with trip, soft, withTrips }]
  all := all ++ [{ good with entity := false }, { good with entity := false, trip := .valid },
    { good with keys := .missing },
    { good with keys := .extra }, { good with keys := .extra, attachments := true }, { good with asset := false },
    { good with asset := false, category := "MEALS" }, { good with attachments := true }, { good with depends := true },
    { good with depends := true, soft := .valid, withTrips := true }]
  return (all.map fun s => vector s.json (Json.str s.read.code)).toArray

def vectors : List Vectors :=
  [⟨"emp4/expense-project", ["B-BR-EMP-445"], projectCases⟩,
   ⟨"emp4/expense-decide", ["B-BR-EMP-446"], decideCases⟩,
   ⟨"emp4/expense-stored", ["B-BR-EMP-444"], storedCases⟩,
   ⟨"emp4/expense-submit", ["B-BR-EMP-447"], readCases⟩]

end Abastevo.Emp4Expense

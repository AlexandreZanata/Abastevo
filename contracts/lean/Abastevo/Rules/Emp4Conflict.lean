import Abastevo.Kernel.Contract

/-! A trip fact that arrived in conflict with another one, and the person who decides it
(`docs/enterprise/contract.md`, B-BR-EMP-408, 409 and 410). Times are minutes; an identity is 0 when it is absent. -/

namespace Abastevo.Emp4Conflict

open Lean

/-! ### The decision (B-BR-EMP-408, 409) -/

inductive Kind | start | finish | event | submit | pause | resume | cancel
  deriving DecidableEq

def Kind.all : List Kind := [.start, .finish, .event, .submit, .pause, .resume, .cancel]

def Kind.code : Kind → String
  | start => "trip.start" | finish => "trip.finish" | event => "trip.event.record" | submit => "trip.submit"
  | pause => "trip.pause" | resume => "trip.resume" | cancel => "trip.cancel"

inductive Choice | accept | refuse | other
  deriving DecidableEq

def Choice.code : Choice → String | accept => "ACCEPT" | refuse => "REFUSE" | other => "ATTACH"

inductive Reason | absent | blank | control | text (letters : Nat)
  deriving DecidableEq

/-- A stored trip of the same asset. It holds the asset from its start to its end, also while it is paused. -/
structure Trip where
  id : Nat
  start : Int
  stop : Option Int
  deriving DecidableEq

def Trip.active (t : Trip) (minute : Int) : Prop := t.start ≤ minute ∧ ∀ stop, t.stop = some stop → minute < stop

/-- The item of the queue, with what the server knows about it when somebody decides. -/
structure Item where
  kind : Kind
  revision : Nat := 1
  resolved : Bool := false
  trip : Nat := 1
  declared : Int
  assetActive : Bool := true
  disposed : Option Int := none
  authorCurrent : Bool := true
  driverActive : Bool := true
  trips : List Trip := []
  deriving DecidableEq

structure Order where
  choice : Choice
  expected : Nat := 1
  reason : Reason := .absent
  /-- The order names this item. -/
  same : Bool := true
  deriving DecidableEq

inductive Refusal | invalid | reasonRequired | conflict | unacceptable
  deriving DecidableEq

def Refusal.code : Refusal → String
  | invalid => "INVALID" | reasonRequired => "REASON_REQUIRED" | conflict => "CONFLICT"
  | unacceptable => "UNACCEPTABLE"

/-- `NewConflictDecision`. -/
def Order.fault (o : Order) : Option Refusal :=
  if o.expected < 1 ∨ o.choice = .other then some .invalid
  else match o.reason with
    | .control => some .invalid
    | .text n => if 280 < n then some .invalid else none
    | .absent => if o.choice = .refuse then some .reasonRequired else none
    | .blank => if o.choice = .refuse then some .reasonRequired else some .invalid

def Trip.overlaps (t : Trip) (declared : Int) : Bool := t.stop.all fun stop => decide (declared < stop)

/-- `NewConflictDecision` and `DecideConflict`: the first check that fails. -/
def refuse (i : Item) (o : Order) : Option Refusal := match o.fault with
  | some r => some r
  | none =>
    if i.revision ≠ 1 ∨ i.resolved = true ∨ o.expected ≠ i.revision ∨ o.same = false then some .conflict
    else match o.choice with
      | .refuse => none
      | .other => some .invalid
      | .accept =>
        if i.kind ≠ .start then some .unacceptable
        else if i.assetActive = false ∨ i.disposed.any (fun d => decide (d ≤ i.declared)) = true ∨
            i.authorCurrent = false ∨ i.driverActive = false then some .unacceptable
        else if i.trips.any (fun t => decide (t.id ≠ i.trip) && t.overlaps i.declared) = true then some .unacceptable
        else none

/-- An accepted start becomes the trip that it declared: in progress, with no end. -/
def accepted (i : Item) : Trip := ⟨i.trip, i.declared, none⟩

/-- What a decision leaves behind: the item is closed, and only an accepted start adds a trip. -/
def resolve (i : Item) (o : Order) : Item := match refuse i o with
  | some _ => i
  | none => { i with revision := i.revision + 1, resolved := true,
                     trips := if o.choice = .accept then i.trips ++ [accepted i] else i.trips }

theorem open_ (i : Item) (o : Order) (h : refuse i o = none) :
    o.fault = none ∧ i.revision = 1 ∧ i.resolved = false ∧ o.expected = 1 ∧ o.same = true ∧
      (o.choice = .refuse ∨ (o.choice = .accept ∧ i.kind = .start ∧ i.assetActive = true ∧
        (∀ d, i.disposed = some d → i.declared < d) ∧ i.authorCurrent = true ∧ i.driverActive = true ∧
        ∀ t ∈ i.trips, t.id ≠ i.trip → ∃ stop, t.stop = some stop ∧ stop ≤ i.declared)) := by
  unfold refuse at h
  split at h
  · simp at h
  rename_i shape
  split at h
  · simp at h
  rename_i fresh
  simp only [not_or, Decidable.not_not, Bool.not_eq_true, Bool.not_eq_false] at fresh
  obtain ⟨a, b, c, d⟩ := fresh
  refine ⟨shape, a, b, by omega, d, ?_⟩
  split at h
  · rename_i r; exact .inl r
  · simp at h
  rename_i r
  split at h
  · simp at h
  rename_i kind
  split at h
  · simp at h
  rename_i facts
  split at h
  · simp at h
  rename_i alone
  simp only [not_or, Bool.not_eq_true, Bool.not_eq_false, Option.any_eq_false, decide_eq_false_iff_not] at facts
  simp only [Bool.not_eq_true, List.any_eq_false, Bool.and_eq_true, decide_eq_true_eq, not_and] at alone
  refine .inr ⟨r, Decidable.not_not.mp kind, facts.1, fun d is => by have := facts.2.1 d is; omega, facts.2.2.1,
    facts.2.2.2, fun t m other => ?_⟩
  have := alone t m other
  cases s : t.stop with
  | none => simp [Trip.overlaps, s] at this
  | some stop => simp [Trip.overlaps, s] at this; exact ⟨stop, rfl, this⟩

/-- Only a held start is accepted, and a refusal always says why. The two answers are the only ones. -/
@[rule "B-BR-EMP-408"]
theorem only_a_start_is_accepted_and_a_refusal_has_a_reason (i : Item) (o : Order) (h : refuse i o = none) :
    (o.choice = .accept ∧ i.kind = .start) ∨
      (o.choice = .refuse ∧ ∃ letters, o.reason = .text letters ∧ letters ≤ 280) := by
  obtain ⟨shape, _, _, _, _, r | ⟨a, k, _⟩⟩ := open_ i o h
  · refine .inr ⟨r, ?_⟩
    unfold Order.fault at shape
    split at shape
    · simp at shape
    cases reason : o.reason <;> simp [reason] at shape
    exact ⟨_, rfl, by omega⟩
  · exact .inl ⟨a, k⟩

/-- A refusal never depends on the asset, on the people or on the other trips: a reviewer can always say no. -/
@[rule "B-BR-EMP-408"]
theorem an_open_item_can_always_be_refused (i : Item) (letters : Nat) (few : letters ≤ 280)
    (fresh : i.revision = 1 ∧ i.resolved = false) :
    refuse i { choice := .refuse, reason := .text letters } = none := by
  have : ¬ 280 < letters := by omega
  simp [refuse, Order.fault, fresh, this]

/-- A decision never touches the trips that are stored. An accepted start is one more trip; a refusal adds nothing. -/
@[rule "B-BR-EMP-408"]
theorem a_decision_never_changes_the_trip_that_won (i : Item) (o : Order) :
    ∃ more, (resolve i o).trips = i.trips ++ more ∧ (∀ t ∈ more, t = accepted i ∧ o.choice = .accept) := by
  unfold resolve
  split
  · exact ⟨[], by simp, by simp⟩
  · by_cases a : o.choice = .accept
    · exact ⟨[accepted i], by simp [a], by simp [a]⟩
    · exact ⟨[], by simp [a], by simp⟩

/-- At no minute are two trips of the asset active because of a resolution: each stored trip ended by the minute at
which the accepted one starts. -/
@[rule "B-BR-EMP-409"]
theorem an_acceptance_never_makes_two_trips_active (i : Item) (o : Order) (h : refuse i o = none)
    (accept : o.choice = .accept) (t : Trip) (m : t ∈ i.trips) (other : t.id ≠ i.trip) (minute : Int) :
    ¬(t.active minute ∧ (accepted i).active minute) := by
  obtain ⟨_, _, _, _, _, r | ⟨_, _, _, _, _, _, alone⟩⟩ := open_ i o h
  · simp [accept] at r
  · obtain ⟨stop, is, le⟩ := alone t m other
    rintro ⟨⟨_, before⟩, ⟨after, _⟩⟩
    have := before stop is
    simp only [accepted] at after; omega

/-- An acceptance needs an asset that is active and was not disposed of, an author and a driver who are still there. -/
@[rule "B-BR-EMP-409"]
theorem an_acceptance_needs_the_asset_and_both_people (i : Item) (o : Order) (h : refuse i o = none)
    (accept : o.choice = .accept) :
    i.assetActive = true ∧ i.authorCurrent = true ∧ i.driverActive = true ∧
      ∀ d, i.disposed = some d → i.declared < d := by
  obtain ⟨_, _, _, _, _, r | ⟨_, _, a, b, c, d, _⟩⟩ := open_ i o h
  · simp [accept] at r
  · exact ⟨a, c, d, b⟩

/-- Of two starts that wait for the same asset, whatever their hours, only one is accepted while its trip runs. -/
@[rule "B-BR-EMP-409"]
theorem of_two_held_starts_only_one_is_accepted (first second : Item) (o p : Order) (apart : first.trip ≠ second.trip)
    (one : refuse first o = none) (accept : o.choice = .accept)
    (shared : second.trips = (resolve first o).trips) (again : p.choice = .accept) : refuse second p ≠ none := by
  intro h
  obtain ⟨_, _, _, _, _, r | ⟨_, _, _, _, _, _, alone⟩⟩ := open_ second p h
  · simp [again] at r
  · have inside : accepted first ∈ second.trips := by rw [shared]; simp [resolve, one, accept]
    obtain ⟨stop, is, _⟩ := alone _ inside apart
    simp [accepted] at is

/-- One item has one decision. After it every other order gets the same conflict, whatever it says. -/
@[rule "B-BR-EMP-410"]
theorem one_item_has_one_decision (i : Item) (o p : Order) (first : refuse i o = none) (shape : p.fault = none) :
    refuse (resolve i o) p = some .conflict := by
  have : (resolve i o).resolved = true := by simp [resolve, first]
  simp [refuse, shape, this]

/-! ### Nobody decides about the own trip (B-BR-EMP-410) -/

/-- The identities of a person: the account, the membership and each employee record after merges. -/
structure Person where
  account : Nat := 0
  membership : Nat := 0
  employees : List Nat := []

/-- `SelfReview`. -/
def Person.shares (a b : Person) : Bool :=
  (decide (a.account ≠ 0) && decide (a.account = b.account)) ||
  (decide (a.membership ≠ 0) && decide (a.membership = b.membership)) ||
  a.employees.any fun e => decide (e ≠ 0) && b.employees.contains e

def selfReview (reviewer : Person) (parties : List Person) : Bool := parties.any reviewer.shares

/-- Who is let through shares no identity with the author nor with the driver; one identity in common is enough to be
refused, whatever the other ones are. -/
@[rule "B-BR-EMP-410"]
theorem a_reviewer_shares_no_identity_with_the_parties (reviewer : Person) (parties : List Person) :
    selfReview reviewer parties = false ↔ ∀ p ∈ parties,
      (reviewer.account ≠ 0 → reviewer.account ≠ p.account) ∧
      (reviewer.membership ≠ 0 → reviewer.membership ≠ p.membership) ∧
      ∀ e ∈ reviewer.employees, e ≠ 0 → e ∉ p.employees := by
  simp only [selfReview, List.any_eq_false, Person.shares, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq,
    List.any_eq_true, List.contains_iff_mem, not_or, not_and, not_exists, and_assoc]

/-! ### Cases for the code -/

def optional (value : Option Int) : Json := match value with | some n => toJson n | none => Json.null

def Reason.json : Reason → Json
  | absent => "" | blank => "BLANK" | control => "CONTROL" | text n => toString n

def itemCase (i : Item) (o : Order) : Json :=
  vector (Json.mkObj [("kind", i.kind.code), ("revision", i.revision), ("resolved", i.resolved), ("trip", i.trip),
      ("declared", toJson i.declared), ("assetActive", i.assetActive), ("disposed", optional i.disposed),
      ("authorCurrent", i.authorCurrent), ("driverActive", i.driverActive),
      ("trips", Json.arr (i.trips.map fun t => Json.mkObj [("id", t.id), ("start", toJson t.start),
        ("stop", optional t.stop)]).toArray),
      ("choice", o.choice.code), ("expected", o.expected), ("reason", o.reason.json), ("same", o.same)])
    (match refuse i o with | none => "" | some r => r.code)

def itemCases : Array Json := Id.run do
  let yes : Order := { choice := .accept }
  let no : Order := { choice := .refuse, reason := .text 6 }
  let base : Item := { kind := .start, declared := 100 }
  let mut out := #[]
  -- Every kind with every answer, and the shape of the answer.
  for kind in Kind.all do
    for o in [yes, no, { no with choice := .other }] do
      out := out.push (itemCase { base with kind } o)
  for reason in ([.absent, .blank, .control, .text 1, .text 280, .text 281] : List Reason) do
    out := out ++ #[itemCase base { yes with reason }, itemCase base { no with reason },
      itemCase { base with resolved := true, revision := 2 } { no with reason }]
  -- The revision and the item that the order names.
  for revision in [0, 1, 2, 3] do
    for expected in [0, 1, 2, 3] do
      for o in [yes, no] do
        out := out.push (itemCase { base with revision, resolved := revision != 1 } { o with expected })
  for o in [yes, no] do
    out := out ++ #[itemCase base { o with same := false }, itemCase { base with resolved := true } o]
  -- The asset and the people, one by one and together.
  for mask in List.range 8 do
    let i := { base with assetActive := mask % 2 = 0, authorCurrent := mask / 2 % 2 = 0, driverActive := mask / 4 = 0 }
    out := out ++ #[itemCase i yes, itemCase i no]
  for d in ([99, 100, 101] : List Int) do
    out := out ++ #[itemCase { base with disposed := some d } yes, itemCase { base with disposed := some d } no]
  -- The other trips of the asset around the declared minute.
  let one (start : Int) (stop : Option Int) : Trip := ⟨2, start, stop⟩
  for t in ([one 40 (some 99), one 40 (some 100), one 40 (some 101), one 40 none, one 100 none, one 105 none,
      one 105 (some 200), one 99 (some 99), one 100 (some 100)] : List Trip) do
    out := out ++ #[itemCase { base with trips := [t] } yes, itemCase { base with trips := [t] } no,
      itemCase { base with trips := [⟨3, 10, some 20⟩, t] } yes,
      itemCase { base with trips := [{ t with id := 1 }] } yes,
      itemCase { base with trips := [t, ⟨3, 10, some 20⟩], disposed := some 101 } yes]
  return out

def Person.json (p : Person) : Json :=
  Json.mkObj [("account", p.account), ("membership", p.membership), ("employees", toJson p.employees)]

def personCases : Array Json := Id.run do
  let author : Person := { account := 1, membership := 2, employees := [3, 4] }
  let driver : Person := { employees := [5] }
  let mut out := #[]
  for reviewer in ([⟨9, 8, [10]⟩, ⟨1, 8, [10]⟩, ⟨9, 2, [10]⟩, ⟨9, 8, [3]⟩, ⟨9, 8, [10, 4]⟩, ⟨9, 8, [5]⟩, ⟨2, 1, [10]⟩,
      ⟨0, 0, []⟩, ⟨0, 0, [0]⟩, ⟨9, 8, []⟩, ⟨3, 3, [1, 2]⟩, ⟨0, 2, []⟩, ⟨1, 0, []⟩, ⟨9, 8, [0, 5]⟩] : List Person) do
    for parties in [[author, driver], [author], [driver], [], [{ employees := [0, 5] }, {}]] do
      out := out.push (vector (Json.mkObj [("reviewer", reviewer.json),
        ("parties", Json.arr (parties.map (·.json)).toArray)]) (selfReview reviewer parties))
  return out

def vectors : List Vectors :=
  [⟨"emp4/conflict-decision", ["B-BR-EMP-408", "B-BR-EMP-409", "B-BR-EMP-410"], itemCases⟩,
   ⟨"emp4/conflict-self", ["B-BR-EMP-410"], personCases⟩]

end Abastevo.Emp4Conflict

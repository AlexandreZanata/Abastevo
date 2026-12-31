import Abastevo.Rules.MoneyTrip

/-! What the intake answers to a start (`docs/enterprise/contract.md`, B-BR-EMP-300 and 313). The two functions are the
ones of `MoneyFleetUse` and `MoneyTrip`; here they are one answer, and each code is stated with all of its causes. -/

namespace Abastevo.Emp3Start

open Lean MoneyFleetUse
open MoneyTrip hiding Fact

/-- Something stands against the asset at that instant: maintenance, a block or a failed checklist. -/
def Stopped (f : Facts) (at_ : Int) : Prop :=
  ∃ x, (x ∈ f.holds ∨ x ∈ f.blocks ∨ x ∈ f.checklists) ∧ x.period.holds at_ = true

/-- A reservation holds the asset and names neither the one who starts nor the mission of the start. -/
def ForOthers (f : Facts) (s : Starter) (at_ now : Int) : Prop :=
  ∃ r ∈ f.reservations, r.holds at_ now = true ∧ r.names s = false

theorem admitted_iff (f : Facts) (s : Starter) (at_ now : Int) :
    decide_ f s at_ now = .admitted ↔ f.life = .active ∧ f.uses = [] ∧ ¬Stopped f at_ ∧ ¬ForOthers f s at_ now ∧
      (s.assigned = true ∨ ∃ r ∈ f.reservations, r.holds at_ now = true) := by
  constructor
  · intro h
    have free := an_admitted_start_has_nothing_against_it f s at_ now h
    refine ⟨free.1, free.2.1, ?_, ?_, ?_⟩
    · rintro ⟨x, m | m | m, holds⟩
      · simp [free.2.2.1 x m] at holds
      · simp [free.2.2.2.1 x m] at holds
      · simp [free.2.2.2.2.1 x m] at holds
    · rintro ⟨r, m, holds, other⟩
      simp [free.2.2.2.2.2.1 r m holds] at other
    · rcases free.2.2.2.2.2.2 with mine | ⟨r, m, holds, _⟩
      · exact .inl mine
      · exact .inr ⟨r, m, holds⟩
  · rintro ⟨life, uses, clear, ours, right_⟩
    have empty (list : List Fact) (sub : ∀ x ∈ list, x ∈ f.holds ∨ x ∈ f.blocks ∨ x ∈ f.checklists) :
        applying list at_ = [] := by
      refine List.filter_eq_nil_iff.mpr fun x m holds => clear ⟨x, sub x m, holds⟩
    have holds := empty f.holds fun x m => .inl m
    have blocks := empty f.blocks fun x m => .inr (.inl m)
    have lists := empty f.checklists fun x m => .inr (.inr m)
    by_cases none_ : reserving f at_ now = []
    · have free : status f at_ now = .available := by simp [status, life, uses, holds, blocks, lists, none_]
      rw [a_free_asset_needs_an_assignment f s at_ now free]
      rcases right_ with mine | ⟨r, m, on⟩
      · exact mine
      · have : r ∈ reserving f at_ now := List.mem_filter.mpr ⟨m, on⟩
        simp [none_] at this
    · have held : status f at_ now = .reserved := by simp [status, life, uses, holds, blocks, lists, none_]
      rw [a_reservation_admits_the_one_it_names f s at_ now held]
      intro r m on
      cases named : r.names s with
      | true => rfl
      | false => exact absurd ⟨r, m, on, named⟩ ours

/-- The two codes with all of their causes: another trip makes an active asset busy; any other obstacle makes it
unavailable, and nothing else holds a start. -/
@[rule "B-BR-EMP-300"]
theorem each_held_start_has_its_precise_code (f : Facts) (s : Starter) (at_ now : Int) :
    (decide_ f s at_ now = .busy ↔ f.life = .active ∧ f.uses ≠ []) ∧
    (decide_ f s at_ now = .unavailable ↔ f.life ≠ .active ∨ (f.uses = [] ∧
      (Stopped f at_ ∨ ForOthers f s at_ now ∨
        (s.assigned = false ∧ ∀ r ∈ f.reservations, r.holds at_ now = false)))) := by
  refine ⟨busy_means_another_trip_of_an_active_asset f s at_ now, ?_⟩
  have yes := admitted_iff f s at_ now
  have busy := busy_means_another_trip_of_an_active_asset f s at_ now
  have none_ : (¬∃ r ∈ f.reservations, r.holds at_ now = true) ↔ ∀ r ∈ f.reservations, r.holds at_ now = false := by
    simp
  have assigned : s.assigned = false ↔ ¬s.assigned = true := by simp
  rw [assigned, ← none_]
  cases decision : decide_ f s at_ now
  · have := yes.mp decision
    simp only [reduceCtorEq, false_iff]
    intro bad; rcases bad with a | ⟨_, a | a | a⟩
    · exact a this.1
    · exact this.2.2.1 a
    · exact this.2.2.2.1 a
    · exact this.2.2.2.2.elim a.1 a.2
  · have := busy.mp decision
    simp only [reduceCtorEq, false_iff]
    intro bad; rcases bad with a | ⟨a, _⟩
    · exact a this.1
    · exact this.2 a
  · simp only [true_iff]
    have no : ¬(f.life = .active ∧ f.uses ≠ []) := fun h => by simp [busy.mpr h] at decision
    have other : ¬_ := fun h => by have := yes.mpr h; simp [this] at decision
    by_cases life : f.life = .active
    · have uses : f.uses = [] := Classical.byContradiction fun h => no ⟨life, h⟩
      refine .inr ⟨uses, ?_⟩
      by_cases a : Stopped f at_
      · exact .inl a
      by_cases b : ForOthers f s at_ now
      · exact .inr (.inl b)
      refine .inr (.inr ⟨fun c => other ⟨life, uses, a, b, .inl c⟩, fun c => other ⟨life, uses, a, b, .inr c⟩⟩)
    · exact .inl life

/-- The one that a reservation names needs no assignment: only the asset itself can stop the start. -/
@[rule "B-BR-EMP-300"]
theorem the_named_member_starts_without_an_assignment (f : Facts) (s : Starter) (at_ now : Int) (r : Reservation)
    (mine : r ∈ f.reservations) (on : r.holds at_ now = true) (only : ¬ForOthers f s at_ now) :
    decide_ f s at_ now = .admitted ↔ f.life = .active ∧ f.uses = [] ∧ ¬Stopped f at_ := by
  rw [admitted_iff]
  exact ⟨fun h => ⟨h.1, h.2.1, h.2.2.1⟩, fun h => ⟨h.1, h.2.1, h.2.2, only, .inr ⟨r, mine, on⟩⟩⟩

/-! ### The whole intake (B-BR-EMP-313) -/

/-- The intake of a start: the decision of the asset, then the checks under the locks. -/
def intake (f : Facts) (s : Starter) (at_ now : Int) (disposition : Disposition) (disposedAt : Option Int)
    (active : Bool) : Option Hold := hold ⟨disposition, f.life, disposedAt, at_, decide_ f s at_ now⟩ active

theorem kept_iff (disposedAt : Option Int) (at_ : Int) :
    (∀ d, disposedAt = some d → at_ < d) ↔ disposedAt.any (fun d => decide (d ≤ at_)) = false := by
  cases disposedAt <;> simp

theorem free_iff (f : Found) (active : Bool) : hold f active = none ↔
    f.disposition = .apply ∧ f.life = .active ∧ (∀ d, f.disposedAt = some d → f.at_ < d) ∧ f.decision = .admitted ∧
      active = false := by
  obtain ⟨disposition, life, disposedAt, at_, decision⟩ := f
  simp only [hold, kept_iff]
  generalize disposedAt.any (fun d => decide (d ≤ at_)) = gone
  by_cases on : life = .active <;> cases gone <;> cases disposition <;> cases decision <;> cases active <;> simp [on]

/-- A trip begins only for an asset in service, not yet disposed of at that instant, with nothing against it, with no
trip in progress and with the right unchanged. Every other start is held with a reason. -/
@[rule "B-BR-EMP-313"]
theorem a_start_becomes_a_trip_only_on_a_free_asset (f : Facts) (s : Starter) (at_ now : Int)
    (disposition : Disposition) (disposedAt : Option Int) (active : Bool) :
    intake f s at_ now disposition disposedAt active = none ↔ disposition = .apply ∧
      (∀ d, disposedAt = some d → at_ < d) ∧ active = false ∧ f.life = .active ∧ f.uses = [] ∧ ¬Stopped f at_ ∧
      ¬ForOthers f s at_ now ∧ (s.assigned = true ∨ ∃ r ∈ f.reservations, r.holds at_ now = true) := by
  simp only [intake, free_iff, admitted_iff]
  constructor
  · rintro ⟨a, b, c, d, e⟩; exact ⟨a, c, e, d⟩
  · rintro ⟨a, c, e, d⟩; exact ⟨a, d.1, c, d, e⟩

/-- A changed right answers before everything, an asset out of service before a busy one. -/
@[rule "B-BR-EMP-313"]
theorem the_reasons_answer_in_their_order (f : Facts) (s : Starter) (at_ now : Int) (disposition : Disposition)
    (disposedAt : Option Int) (active : Bool) :
    (disposition = .permissionChanged →
      intake f s at_ now disposition disposedAt active = some .permissionChanged) ∧
    (disposition ≠ .permissionChanged → (f.life ≠ .active ∨ ∃ d, disposedAt = some d ∧ d ≤ at_) →
      intake f s at_ now disposition disposedAt active = some .unavailable) := by
  refine ⟨fun h => by simp [intake, hold, h], fun other gone => ?_⟩
  have : f.life ≠ .active ∨ disposedAt.any (fun d => decide (d ≤ at_)) = true := by
    rcases gone with a | ⟨d, is, le⟩
    · exact .inl a
    · exact .inr (by simp [is, le])
  simp only [intake, hold, other, this, ite_true, ite_false]

/-- Of two starts that the free asset would admit, the one received first is the trip and the other waits as busy. -/
@[rule "B-BR-EMP-313"]
theorem the_first_received_is_the_trip_and_the_second_waits (first second : Nat) (f g : Found)
    (ok : hold f false = none) (also : hold g false = none) (over : List Nat) (held : List (Nat × Hold)) :
    ([Event.start first f, .start second g].foldl Asset.receive ⟨[], over, held⟩) =
      ⟨[first], over, (second, .busy) :: held⟩ := by
  have late : hold g true = some .busy := by
    have free := (free_iff g false).mp also
    obtain ⟨disposition, life, disposedAt, at_, decision⟩ := g
    obtain ⟨a, b, c, d, _⟩ := free
    simp only at a b c d
    simp [hold, a, b, d, (kept_iff disposedAt at_).mp c]
  simp [Asset.receive, ok, late]

/-- Whatever arrives, and in whatever order, an asset never has two trips in progress. -/
@[rule "B-BR-EMP-313"]
theorem never_two_trips_in_progress (events : List Event) (over : List Nat) (held : List (Nat × Hold)) :
    (events.foldl Asset.receive ⟨[], over, held⟩).active.length ≤ 1 :=
  an_asset_has_at_most_one_active_trip events _ (by simp)

/-! ### Cases for the code -/

def around (id : Nat) : Fact := ⟨id, ⟨100, some 280⟩⟩

def booking (id employee mission : Nat) : Reservation :=
  { window .confirmed true with id, employee, mission }

/-- The obstacles of an asset, one or none. -/
def obstacles : List (String × Facts) :=
  let free : Facts := ⟨.active, [], [], [], [], []⟩
  [("", free), ("MAINTENANCE", { free with holds := [around 1] }), ("BLOCK", { free with blocks := [around 1] }),
    ("CHECKLIST", { free with checklists := [around 1] })]

/-- Who the reservations name; the member who starts is employee 1 on the mission 7. -/
def bookings : List (String × List Reservation) :=
  [("", []), ("MEMBER", [booking 1 1 0]), ("OTHER", [booking 1 2 0]), ("MISSION", [booking 1 0 7]),
    ("MEMBER_AND_OTHER", [booking 1 1 0, booking 2 2 0])]

structure Scene where
  life : Life := .active
  inUse : Bool := false
  obstacle : String × Facts := ("", ⟨.active, [], [], [], [], []⟩)
  booked : String × List Reservation := ("", [])
  assigned : Bool := true
  at_ : Int := 120
  disposition : Disposition := .apply
  disposedAt : Option Int := none
  active : Bool := false

def Scene.json (c : Scene) : Json :=
  let facts := { c.obstacle.2 with
    life := c.life, reservations := c.booked.2, uses := if c.inUse then [⟨1, ⟨0, none⟩⟩] else [] }
  let starter : Starter := ⟨1, c.assigned, 7⟩
  vector (Json.mkObj [("life", c.life.code), ("inUse", c.inUse), ("obstacle", c.obstacle.1), ("booked", c.booked.1),
      ("assigned", c.assigned), ("at", toJson c.at_), ("disposition", c.disposition.code),
      ("disposedAt", optional c.disposedAt), ("active", c.active)])
    (Json.mkObj [("decision", (decide_ facts starter c.at_ 120).code),
      ("hold", ((intake facts starter c.at_ 120 c.disposition c.disposedAt c.active).map Hold.code).getD "")])

def cases : Array Json := Id.run do
  let mut out := #[]
  for life in [Life.active, .inactive] do
    for inUse in [false, true] do
      for obstacle in obstacles do
        for booked in bookings do
          for assigned in [true, false] do
            out := out.push (Scene.json { life, inUse, obstacle, booked, assigned })
  for life in [Life.draft, .disposed, .archived] do out := out.push (Scene.json { life })
  -- The obstacle holds from its first instant until its end, which is already free.
  for obstacle in obstacles do
    for booked in bookings do
      for at_ in [99, 100, 279, 280] do out := out.push (Scene.json { obstacle, booked, at_ })
  for disposition in [Disposition.apply, .permissionChanged, .disposalEnded] do
    for disposedAt in [none, some 119, some 120, some 121] do
      for active in [false, true] do
        for assigned in [true, false] do
          out := out.push (Scene.json { disposition, disposedAt, active, assigned })
        out := out.push (Scene.json { disposition, disposedAt, active, inUse := true })
  return out

def vectors : List Vectors := [⟨"emp3/start-intake", ["B-BR-EMP-300", "B-BR-EMP-313"], cases⟩]

end Abastevo.Emp3Start

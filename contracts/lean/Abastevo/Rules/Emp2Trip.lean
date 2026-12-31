import Abastevo.Rules.MoneyDay
import Abastevo.Rules.MoneyTrip

/-! EMP-TRIP-001 and EMP-TRIP-017: the start and the finish of a trip, its day and its duration
(`docs/enterprise/contract.md`, `internal/modules/trip/domain/{trip,time}.go`). -/

namespace Abastevo.Emp2Trip

open Lean MoneyDay
open Abastevo.MoneyTrip (State Refusal Reading Usage Ending next)

/-! ### What a device sends -/

/-- Instants are nanoseconds from 1970-01-01 in UTC. -/
def nano : Int := 1000000000

structure Ref where
  organization : Nat
  id : Nat
  deriving DecidableEq

/-- A reading of a meter, or the stated reason why there is none. -/
inductive Evidence | stated | reading (of_ : Ref) (id segment value : Nat)
  deriving DecidableEq

structure Declared where
  instant : Int
  zone : String
  offset : Int
  deriving DecidableEq

structure Clock where
  boot : String
  millis : Int
  deriving DecidableEq

/-- Two zones that have the same offset in every year: they reach the ends of the calendar. -/
def west : Zone := ⟨"Etc/GMT+3", -10800⟩
def east : Zone := ⟨"Etc/GMT-9", 32400⟩

def zoneOf (name : String) : Option Zone :=
  [saoPaulo, cuiaba, rioBranco, noronha, utc, west, east].find? (·.name = name)

/-- The local days from 0001-01-01 to 9999-12-31. -/
def inYears (day : Int) : Bool := decide (-719162 ≤ day ∧ day ≤ 2932896)

def Declared.good (d : Declared) : Bool :=
  inYears (d.instant / nano / 86400) && decide (-64800 ≤ d.offset ∧ d.offset ≤ 64800) && (zoneOf d.zone).isSome

def Clock.good (c : Clock) : Bool :=
  decide (0 ≤ c.millis) && decide (1 ≤ c.boot.length ∧ c.boot.length ≤ 64) &&
    c.boot.all fun x => x.isAlphanum || x = '.' || x = '_' || x = '-'

def Evidence.foreign (organization : Nat) (asset : Option Ref) : Evidence → Bool
  | .stated => false
  | .reading of_ .. => of_.organization != organization || asset.any (· != of_)

inductive Stop | refused (r : Refusal) | incomplete (parts : List String)
  deriving DecidableEq

/-! ### The trip -/

structure Event where
  author : Nat
  declared : Declared
  evidence : Evidence
  clock : Option Clock
  deriving DecidableEq

structure Trip where
  organization : Nat
  reference : Nat
  asset : Nat
  driver : Nat
  state : State
  start : Event
  reporting : Attribution
  /-- The end and its local day in the zone of the trip. -/
  finish : Option (Event × Int) := none

structure StartInput where
  reference : Option Ref
  author : Option Ref
  asset : Option Ref
  driver : Option Ref
  departure : Option Evidence
  declared : Option Declared
  clock : Option Clock
  organizationZone : String
  unitZone : Option String

/-- `orgtime.AttributeReportingDay`: a zone of the unit that is not a zone never falls back to the organization. -/
def attribution (organization : String) (unit : Option String) (instant : Int) : Option Attribution :=
  match zoneOf organization, unit with
  | none, _ => none
  | some o, none => (some (attributed o none (instant / nano))).filter (inYears ·.day)
  | some o, some u => match zoneOf u with
    | none => none
    | some z => (some (attributed o (some z) (instant / nano))).filter (inYears ·.day)

def named (absent : Bool) (name : String) : List String := if absent then [name] else []

def StartInput.missing (i : StartInput) : List String :=
  named i.asset.isNone "ASSET" ++ named i.driver.isNone "DRIVER" ++ named i.departure.isNone "DEPARTURE_EVIDENCE" ++
    named i.declared.isNone "DECLARATION"

def outside (organization : Nat) (r : Option Ref) : Bool := r.any (·.organization != organization)

def startRefusal (organization : Nat) (i : StartInput) : Option Stop :=
  if i.reference.isNone then some (.refused .invalid)
  else if outside organization i.reference then some (.refused .scope)
  else if i.author.isNone then some (.refused .invalid)
  else if outside organization i.author then some (.refused .scope)
  else if outside organization i.asset then some (.refused .scope)
  else if outside organization i.driver then some (.refused .scope)
  else if i.departure.any (·.foreign organization i.asset) then some (.refused .scope)
  else if i.declared.any (!·.good) then some (.refused .invalid)
  else if i.clock.any (!·.good) then some (.refused .invalid)
  else if i.missing ≠ [] then some (.incomplete i.missing)
  else none

/-- `domain.Start`. -/
def start (organization : Nat) (i : StartInput) : Except Stop Trip :=
  match startRefusal organization i with
  | some s => .error s
  | none => match i.reference, i.author, i.asset, i.driver, i.departure, i.declared with
    | some r, some a, some v, some p, some e, some d =>
      match attribution i.organizationZone i.unitZone d.instant with
      | some day => .ok ⟨organization, r.id, v.id, p.id, .inProgress, ⟨a.id, d, e, i.clock⟩, day, none⟩
      | none => .error (.refused .invalid)
    | _, _, _, _, _, _ => .error (.refused .invalid)

structure FinishInput where
  author : Option Ref
  final : Option Evidence
  declared : Option Declared
  clock : Option Clock

def FinishInput.missing (i : FinishInput) : List String :=
  named i.final.isNone "FINAL_EVIDENCE" ++ named i.declared.isNone "DECLARATION"

def Evidence.same : Evidence → Evidence → Bool
  | .reading _ a .., .reading _ b .. => a == b
  | _, _ => false

def finishRefusal (organization : Nat) (t : Trip) (i : FinishInput) : Option Stop :=
  if t.organization ≠ organization then some (.refused .scope)
  else if i.author.isNone then some (.refused .invalid)
  else if outside organization i.author then some (.refused .scope)
  else if i.final.any (·.foreign organization (some ⟨t.organization, t.asset⟩)) then some (.refused .scope)
  else if i.final.any (·.same t.start.evidence) then some (.refused .invalid)
  else if i.declared.any (!·.good) then some (.refused .invalid)
  else if i.clock.any (!·.good) then some (.refused .invalid)
  else if i.missing ≠ [] then some (.incomplete i.missing)
  else none

def Trip.endDay (t : Trip) (d : Declared) : Int := t.reporting.zone.day (d.instant / nano)

/-- `Trip.Finish`, for a trip that was not handed over. -/
def finish (organization : Nat) (t : Trip) (i : FinishInput) : Except Stop Trip :=
  match finishRefusal organization t i with
  | some s => .error s
  | none => match i.author, i.final, i.declared with
    | some a, some e, some d =>
      if a.id ≠ t.start.author then .error (.refused .forbidden)
      else match next t.state .finish with
        | .error r => .error (.refused r)
        | .ok s =>
          if d.instant < t.start.declared.instant then .error (.refused .finishBeforeStart)
          else if !inYears (t.endDay d) then .error (.refused .invalid)
          else .ok { t with state := s, finish := some (⟨a.id, d, e, i.clock⟩, t.endDay d) }
    | _, _, _ => .error (.refused .invalid)

/-! ### Start (B-BR-EMP-268, 269, 270) -/

theorem gate {p : Prop} [Decidable p] {x : Stop} {rest : Option Stop} :
    (if p then some x else rest) = none ↔ ¬p ∧ rest = none := by split <;> simp_all

theorem named_nil (absent : Bool) (name : String) : named absent name = [] ↔ absent = false := by
  cases absent <;> simp [named]

theorem inside (organization : Nat) (r : Option Ref) (some_ : r.isNone = false) (own : outside organization r = false) :
    ∃ id, r = some ⟨organization, id⟩ := by
  cases r with
  | none => cases some_
  | some r => obtain ⟨o, id⟩ := r; simp [outside] at own; exact ⟨id, by rw [own]⟩

theorem start_ok (organization : Nat) (i : StartInput) (t : Trip) : start organization i = .ok t ↔
    ∃ r a v p e d day, i.reference = some ⟨organization, r⟩ ∧ i.author = some ⟨organization, a⟩ ∧
      i.asset = some ⟨organization, v⟩ ∧ i.driver = some ⟨organization, p⟩ ∧ i.departure = some e ∧
      e.foreign organization (some ⟨organization, v⟩) = false ∧ i.declared = some d ∧ d.good = true ∧
      (∀ c ∈ i.clock, c.good = true) ∧ attribution i.organizationZone i.unitZone d.instant = some day ∧
      t = ⟨organization, r, v, p, .inProgress, ⟨a, d, e, i.clock⟩, day, none⟩ := by
  constructor
  · intro h
    unfold start at h
    split at h
    · cases h
    · rename_i none_
      simp only [startRefusal, gate, StartInput.missing, ne_eq, Decidable.not_not, List.append_eq_nil_iff, named_nil,
        Bool.not_eq_true, and_true] at none_
      obtain ⟨hr, or_, ha, oa, ov, op, foreign, good, clock, ⟨⟨hv, hp⟩, he⟩, hd⟩ := none_
      obtain ⟨r, er⟩ := inside _ _ hr or_
      obtain ⟨a, ea⟩ := inside _ _ ha oa
      obtain ⟨v, ev⟩ := inside _ _ hv ov
      obtain ⟨p, ep⟩ := inside _ _ hp op
      obtain ⟨e, ee⟩ := Option.isSome_iff_exists.mp (by simpa using he)
      obtain ⟨d, ed⟩ := Option.isSome_iff_exists.mp (by simpa using hd)
      simp only [er, ea, ev, ep, ee, ed] at h
      split at h
      · rename_i day eq
        refine ⟨r, a, v, p, e, d, day, er, ea, ev, ep, ee, ?_, ed, ?_, ?_, eq, (Except.ok.inj h).symm⟩
        · simpa [ee, ev] using foreign
        · simpa [ed] using good
        · simpa [Option.any_eq_false] using clock
      · cases h
  · rintro ⟨r, a, v, p, e, d, day, er, ea, ev, ep, ee, foreign, ed, good, clock, eq, rfl⟩
    have none_ : startRefusal organization i = none := by
      simp only [startRefusal, gate, StartInput.missing, ne_eq, Decidable.not_not, List.append_eq_nil_iff, named_nil,
        Bool.not_eq_true, and_true]
      simp [er, ea, ev, ep, ee, ed, outside, foreign, good, Option.any_eq_false]
      exact clock
    simp only [start, none_, er, ea, ev, ep, ee, ed, eq]

/-- A trip begins only with its whole context: the asset, the driver, the evidence of the departure and the instant,
all of the same organization, and a reading only of that asset. It begins in progress. -/
@[rule "B-BR-EMP-268" "B-BR-EMP-269"]
theorem a_trip_begins_only_with_its_whole_context (organization : Nat) (i : StartInput) (t : Trip)
    (h : start organization i = .ok t) :
    t.organization = organization ∧ t.state = .inProgress ∧ t.finish = none ∧
      i.asset = some ⟨organization, t.asset⟩ ∧ i.driver = some ⟨organization, t.driver⟩ ∧
      i.author = some ⟨organization, t.start.author⟩ ∧ i.declared = some t.start.declared ∧
      i.departure = some t.start.evidence ∧
      ∀ of_ id segment value, t.start.evidence = .reading of_ id segment value → of_ = ⟨organization, t.asset⟩ := by
  obtain ⟨r, a, v, p, e, d, day, er, ea, ev, ep, ee, foreign, ed, _, _, _, rfl⟩ := (start_ok ..).mp h
  refine ⟨rfl, rfl, rfl, ev, ep, ea, ed, ee, ?_⟩
  intro of_ id segment value reads
  simp only at reads
  rw [reads] at foreign
  simp only [Evidence.foreign, Option.any_some, Bool.or_eq_false_iff, bne_eq_false_iff_eq] at foreign
  exact foreign.2.symm

/-- An incomplete start names every part that is absent, no other one, and only when nothing that is there is of
another organization or asset: that is refused first. -/
@[rule "B-BR-EMP-269"]
theorem the_absent_parts_are_named_together (organization : Nat) (i : StartInput) (parts : List String)
    (h : start organization i = .error (.incomplete parts)) :
    parts ≠ [] ∧ ("ASSET" ∈ parts ↔ i.asset = none) ∧ ("DRIVER" ∈ parts ↔ i.driver = none) ∧
      ("DEPARTURE_EVIDENCE" ∈ parts ↔ i.departure = none) ∧ ("DECLARATION" ∈ parts ↔ i.declared = none) ∧
      outside organization i.asset = false ∧ outside organization i.driver = false ∧
      i.departure.any (·.foreign organization i.asset) = false := by
  unfold start at h
  split at h
  · rename_i stop eq
    cases h
    have one {p : Prop} [Decidable p] {x : Refusal} {rest : Option Stop}
        (g : (if p then some (.refused x) else rest) = some (.incomplete parts)) :
        ¬p ∧ rest = some (.incomplete parts) := by
      split at g
      · cases g
      · exact ⟨by assumption, g⟩
    unfold startRefusal at eq
    obtain ⟨_, eq⟩ := one eq
    obtain ⟨_, eq⟩ := one eq
    obtain ⟨_, eq⟩ := one eq
    obtain ⟨_, eq⟩ := one eq
    obtain ⟨asset, eq⟩ := one eq
    obtain ⟨driver, eq⟩ := one eq
    obtain ⟨departure, eq⟩ := one eq
    obtain ⟨_, eq⟩ := one eq
    obtain ⟨_, eq⟩ := one eq
    split at eq
    · rename_i some_
      cases eq
      refine ⟨some_, ?_, ?_, ?_, ?_, by simpa using asset, by simpa using driver, by simpa using departure⟩ <;>
        (cases ha : i.asset <;> cases hd : i.driver <;> cases he : i.departure <;> cases hw : i.declared <;>
          simp [StartInput.missing, named, ha, hd, he, hw])
    · cases eq
  · split at h
    · split at h <;> cases h
    · cases h

theorem attribution_day (organization : String) (unit : Option String) (instant : Int) (day : Attribution)
    (h : attribution organization unit instant = some day) :
    day.day = day.zone.day (instant / nano) ∧ zoneOf (unit.getD organization) = some day.zone ∧
      (day.source = "unit" ↔ unit.isSome = true) := by
  unfold attribution at h
  split at h
  · cases h
  · rename_i o _ eq
    simp only [Option.filter_eq_some_iff, Option.some.injEq] at h
    obtain ⟨rfl, _⟩ := h
    exact ⟨rfl, eq, by simp [attributed]⟩
  · split at h
    · cases h
    · rename_i z eq
      simp only [Option.filter_eq_some_iff, Option.some.injEq] at h
      obtain ⟨rfl, _⟩ := h
      exact ⟨rfl, eq, by simp [attributed]⟩

/-- The day of a trip is the local day of its start in the zone of the unit, or of the organization without a unit.
What the device says about its own zone and offset never changes it. -/
@[rule "B-BR-EMP-270"]
theorem the_device_never_decides_the_day (organization : Nat) (i : StartInput) (t u : Trip) (d e : Declared)
    (first : start organization { i with declared := some d } = .ok t)
    (second : start organization { i with declared := some e } = .ok u) (same : d.instant = e.instant) :
    t.reporting = u.reporting ∧ t.reporting.day = t.reporting.zone.day (d.instant / nano) ∧
      zoneOf (i.unitZone.getD i.organizationZone) = some t.reporting.zone := by
  obtain ⟨_, _, _, _, _, d', day, _, _, _, _, _, _, ed, _, _, a, rfl⟩ := (start_ok ..).mp first
  obtain ⟨_, _, _, _, _, e', day', _, _, _, _, _, _, ee, _, _, b, rfl⟩ := (start_ok ..).mp second
  cases ed; cases ee
  simp only at a b
  rw [same, b] at a
  cases a
  obtain ⟨x, y, _⟩ := attribution_day _ _ _ _ b
  exact ⟨rfl, by rw [same]; exact x, y⟩

/-- A unit whose zone cannot be used refuses the start: the zone of the organization is not taken in its place. -/
@[rule "B-BR-EMP-270"]
theorem an_unusable_unit_zone_never_falls_back (organization : Nat) (i : StartInput) (unit : String)
    (is : i.unitZone = some unit) (bad : zoneOf unit = none) : ∀ t, start organization i ≠ .ok t := by
  intro t h
  obtain ⟨_, _, _, _, _, _, day, _, _, _, _, _, _, _, _, _, a, _⟩ := (start_ok ..).mp h
  have := (attribution_day _ _ _ _ a).2.1
  rw [is, Option.getD_some, bad] at this
  cases this

/-! ### Finish (B-BR-EMP-268, 271, 272, 276, 277) -/

/-- Only a trip in progress or paused moves. Finishing or closing it completes it, cancelling it cancels it, and no
command brings it back to the states before the departure. -/
@[rule "B-BR-EMP-268"]
theorem only_an_open_trip_moves (s s' : State) (c : MoneyTrip.Command) (h : next s c = .ok s') :
    (s = .inProgress ∨ s = .paused) ∧ (s' = .completed ↔ c = .finish ∨ c = .close) ∧ (s' = .cancelled ↔ c = .cancel) ∧
      s' ≠ .planned ∧ s' ≠ .assigned ∧ s' ≠ .accepted := by
  revert h; cases s <;> cases c <;> cases s' <;> simp [next, State.terminal]

theorem finish_ok (organization : Nat) (t u : Trip) (i : FinishInput) : finish organization t i = .ok u ↔
    ∃ e d, organization = t.organization ∧ i.author = some ⟨organization, t.start.author⟩ ∧ i.final = some e ∧
      e.foreign organization (some ⟨organization, t.asset⟩) = false ∧ e.same t.start.evidence = false ∧
      i.declared = some d ∧ d.good = true ∧ (∀ c ∈ i.clock, c.good = true) ∧
      (t.state = .inProgress ∨ t.state = .paused) ∧ t.start.declared.instant ≤ d.instant ∧
      inYears (t.endDay d) = true ∧
      u = { t with state := .completed, finish := some (⟨t.start.author, d, e, i.clock⟩, t.endDay d) } := by
  have moves (s : State) :
      next t.state .finish = .ok s ↔ (t.state = .inProgress ∨ t.state = .paused) ∧ s = .completed := by
    cases t.state <;> cases s <;> simp [next, State.terminal]
  constructor
  · intro h
    unfold finish at h
    split at h
    · cases h
    · rename_i none_
      simp only [finishRefusal, gate, FinishInput.missing, ne_eq, Decidable.not_not, List.append_eq_nil_iff, named_nil,
        Bool.not_eq_true, and_true] at none_
      obtain ⟨own, ha, oa, foreign, same, good, clock, he, hd⟩ := none_
      obtain ⟨a, ea⟩ := inside _ _ ha oa
      obtain ⟨e, ee⟩ := Option.isSome_iff_exists.mp (by simpa using he)
      obtain ⟨d, ed⟩ := Option.isSome_iff_exists.mp (by simpa using hd)
      simp only [ea, ee, ed] at h
      split at h
      · cases h
      · rename_i mine
        simp only [ne_eq, Decidable.not_not] at mine
        split at h
        · cases h
        · rename_i s move
          obtain ⟨open_, rfl⟩ := (moves s).mp move
          split at h
          · cases h
          · rename_i order
            split at h
            · cases h
            · rename_i years
              refine ⟨e, d, own.symm, by rw [ea, mine], ee, ?_, ?_, ed, ?_, ?_, open_, by omega, ?_, ?_⟩
              · simpa [ee, own] using foreign
              · simpa [ee] using same
              · simpa [ed] using good
              · simpa [Option.any_eq_false] using clock
              · simpa using years
              · rw [← mine]; exact (Except.ok.inj h).symm
  · rintro ⟨e, d, own, ea, ee, foreign, same, ed, good, clock, open_, order, years, rfl⟩
    have none_ : finishRefusal organization t i = none := by
      simp only [finishRefusal, gate, FinishInput.missing, ne_eq, Decidable.not_not, List.append_eq_nil_iff, named_nil,
        Bool.not_eq_true, and_true]
      simp [ea, ee, ed, outside, ← own, foreign, same, good, Option.any_eq_false]
      exact clock
    have move := (moves .completed).mpr ⟨open_, rfl⟩
    have late : ¬ d.instant < t.start.declared.instant := by omega
    simp only [finish, none_, ea, ee, ed, move, late, years, ne_eq, not_true_eq_false, Bool.not_true,
      Bool.false_eq_true, ite_false]

/-- Only the member who has the trip finishes it, while it is open, with evidence of its own asset that is not the
reading of the departure, and at an instant that is not before the start: the same instant is accepted. -/
@[rule "B-BR-EMP-272"]
theorem who_started_the_trip_finishes_it_and_not_before_its_start (organization : Nat) (t u : Trip) (i : FinishInput)
    (h : finish organization t i = .ok u) :
    organization = t.organization ∧ i.author = some ⟨t.organization, t.start.author⟩ ∧ u.state = .completed ∧
      (t.state = .inProgress ∨ t.state = .paused) ∧
      ∃ e d, u.finish = some (⟨t.start.author, d, e, i.clock⟩, t.endDay d) ∧ i.declared = some d ∧
        t.start.declared.instant ≤ d.instant ∧
        ∀ of_ id segment value, e = .reading of_ id segment value → of_ = ⟨t.organization, t.asset⟩ ∧
          ∀ of' id' segment' value', t.start.evidence = .reading of' id' segment' value' → id ≠ id' := by
  obtain ⟨e, d, own, ea, _, foreign, same, ed, _, _, open_, order, _, rfl⟩ := (finish_ok ..).mp h
  refine ⟨own, by rw [ea, own], rfl, open_, e, d, rfl, ed, order, ?_⟩
  rintro of_ id segment value rfl
  simp only [Evidence.foreign, Option.any_some, Bool.or_eq_false_iff, bne_eq_false_iff_eq] at foreign
  refine ⟨by rw [← own]; exact foreign.2.symm, ?_⟩
  intro of' id' segment' value' begun
  rw [begun] at same
  simpa [Evidence.same] using same

/-- An instant before the start is refused with its own name, when nothing else is wrong. -/
@[rule "B-BR-EMP-272"]
theorem before_the_start_has_its_own_name (organization : Nat) (t u : Trip) (i : FinishInput) (d e : Declared)
    (h : finish organization t { i with declared := some d } = .ok u) (good : e.good = true) :
    finish organization t { i with declared := some e } = .error (.refused .finishBeforeStart) ↔
      e.instant < t.start.declared.instant := by
  obtain ⟨ev, d', own, ea, ee, foreign, same, _, _, clock, open_, _, _, _⟩ := (finish_ok ..).mp h
  simp only at ea ee clock
  have none_ : finishRefusal organization t { i with declared := some e } = none := by
    simp only [finishRefusal, gate, FinishInput.missing, ne_eq, Decidable.not_not, List.append_eq_nil_iff, named_nil,
      Bool.not_eq_true, and_true]
    simp [ea, ee, outside, ← own, foreign, same, good, Option.any_eq_false]
    exact clock
  have move : next t.state .finish = .ok .completed := by
    rcases open_ with s | s <;> simp [s, next, State.terminal]
  have whole : finish organization t { i with declared := some e } =
      if e.instant < t.start.declared.instant then .error (.refused .finishBeforeStart)
      else if !inYears (t.endDay e) then .error (.refused .invalid)
      else .ok { t with state := .completed, finish := some (⟨t.start.author, e, ev, i.clock⟩, t.endDay e) } := by
    unfold finish
    rw [none_]
    simp only [ea, ee, move, ne_eq, not_true_eq_false, ite_false]
  rw [whole]
  constructor
  · intro g
    split at g
    · assumption
    · split at g <;> cases g
  · intro less; rw [ite_eq_left less]

/-- Whatever ends the trip, what it is about, its start and its day stay as they were. -/
@[rule "B-BR-EMP-271" "B-BR-EMP-276"]
theorem a_finish_changes_nothing_of_the_start (organization : Nat) (t u : Trip) (i : FinishInput)
    (h : finish organization t i = .ok u) :
    u.organization = t.organization ∧ u.reference = t.reference ∧ u.asset = t.asset ∧ u.driver = t.driver ∧
      u.start = t.start ∧ u.reporting = t.reporting := by
  obtain ⟨_, _, _, _, _, _, _, _, _, _, _, _, _, rfl⟩ := (finish_ok ..).mp h
  exact ⟨rfl, rfl, rfl, rfl, rfl, rfl⟩

structure Crossing where
  midnight : Bool
  entryZone : Bool
  offset : Bool
  deriving DecidableEq

/-- `Trip.Crossing`, for a finished trip. -/
def crossing (t : Trip) : Option Crossing := t.finish.map fun (f, day) =>
  ⟨day != t.reporting.day, f.declared.zone != t.start.declared.zone, f.declared.offset != t.start.declared.offset⟩

/-- A trip crosses midnight exactly when the next local midnight of its own zone is not after its end. Its day stays
the one of the start, and the end is never on an earlier day. -/
@[rule "B-BR-EMP-276"]
theorem a_trip_crosses_midnight_in_its_own_zone (organization : Nat) (i : StartInput) (j : FinishInput) (t u : Trip)
    (began : start organization i = .ok t) (ended : finish organization t j = .ok u) (d : Declared)
    (is : j.declared = some d) :
    ∃ c day, crossing u = some c ∧ (u.finish.map Prod.snd) = some day ∧ u.reporting.day ≤ day ∧
      u.reporting.day = u.reporting.zone.day (t.start.declared.instant / nano) ∧
      (c.midnight = true ↔ u.reporting.zone.start (u.reporting.day + 1) ≤ d.instant / nano) := by
  obtain ⟨_, _, _, _, _, s, day, _, _, _, _, _, _, _, _, _, a, rfl⟩ := (start_ok ..).mp began
  obtain ⟨_, d', _, _, _, _, _, ed, _, _, _, order, _, rfl⟩ := (finish_ok ..).mp ended
  rw [is] at ed; cases ed
  obtain ⟨x, _⟩ := attribution_day _ _ _ _ a
  simp only at order
  have ordered : s.instant / nano ≤ d.instant / nano := Int.ediv_le_ediv (by decide) order
  refine ⟨_, _, rfl, rfl, ?_, x, ?_⟩
  · simp only [Trip.endDay, x, Zone.day]; omega
  · simp only [Trip.endDay, x, Zone.day, Zone.start, bne_iff_ne, ne_eq]; omega

/-- Each end keeps its own instant, zone and offset, as declared. The two changes are told apart: one is about the
zones, the other about the offsets, and neither one moves the day. -/
@[rule "B-BR-EMP-277"]
theorem each_end_keeps_its_own_clock (organization : Nat) (t u : Trip) (j : FinishInput)
    (ended : finish organization t j = .ok u) :
    ∃ f day c, u.finish = some (f, day) ∧ j.declared = some f.declared ∧ u.start.declared = t.start.declared ∧
      crossing u = some c ∧ (c.entryZone = false ↔ f.declared.zone = t.start.declared.zone) ∧
      (c.offset = false ↔ f.declared.offset = t.start.declared.offset) ∧
      day = t.reporting.zone.day (f.declared.instant / nano) := by
  obtain ⟨_, d, _, _, _, _, _, ed, _, _, _, _, _, rfl⟩ := (finish_ok ..).mp ended
  exact ⟨_, _, _, rfl, ed, rfl, rfl, by simp, by simp, rfl⟩

/-! ### Usage (B-BR-EMP-273) -/

def Evidence.reading? : Evidence → Option Reading
  | .stated => none
  | .reading _ _ segment value => some ⟨segment, value⟩

def Trip.ending (t : Trip) : Ending :=
  if t.state = .cancelled then .cancelled
  else match t.finish with
    | none => .running
    | some (f, _) => .finished f.evidence.reading?

def Trip.usage (t : Trip) : Usage := MoneyTrip.usage t.start.evidence.reading? t.ending

/-- A finish is accepted with any reading of the asset, and a distance exists only when the two readings are of one
segment and the second is not smaller: then it is their difference. -/
@[rule "B-BR-EMP-273"]
theorem a_finished_trip_measures_only_between_its_own_readings (organization : Nat) (t u : Trip) (j : FinishInput)
    (delta : Nat) (ended : finish organization t j = .ok u) :
    u.usage = .measured delta ↔ ∃ segment value, t.start.evidence.reading? = some ⟨segment, value⟩ ∧
      j.final.bind Evidence.reading? = some ⟨segment, value + delta⟩ := by
  obtain ⟨e, d, _, _, ee, _, _, _, _, _, _, _, _, rfl⟩ := (finish_ok ..).mp ended
  simp only [Trip.usage, MoneyTrip.a_trip_never_invents_its_distance, Trip.ending, ee, Option.bind_some]
  simp

/-- Without a finish there is no distance at all. -/
@[rule "B-BR-EMP-273"]
theorem an_open_trip_has_no_distance (t : Trip) (open_ : t.finish = none) (delta : Nat) :
    t.usage ≠ .measured delta := by
  intro h
  obtain ⟨_, _, _, e⟩ := (MoneyTrip.a_trip_never_invents_its_distance _ _ _).mp h
  simp only [Trip.ending, open_] at e
  split at e <;> cases e

/-! ### Duration (B-BR-EMP-278, 279) -/

inductive Elapsed
  | refused | notFinished | declared (seconds nanos : Int) | confirmed (seconds nanos : Int) | gap (reason : String)
  deriving DecidableEq

/-- `Trip.Elapsed`, with a tolerance in milliseconds. -/
def Trip.elapsed (t : Trip) (tolerance : Int) : Elapsed :=
  if tolerance < 0 then .refused
  else match t.finish with
    | none => .notFinished
    | some (f, _) =>
      let span := f.declared.instant - t.start.declared.instant
      match t.start.clock, f.clock with
      | some a, some b =>
        if a.boot ≠ b.boot then .gap "BOOT_CHANGED"
        else if b.millis < a.millis ∨ tolerance * 1000000 < (span - (b.millis - a.millis) * 1000000).natAbs then
          .gap "CLOCK_DISCONTINUITY"
        else .confirmed (span / nano) (span % nano)
      | _, _ => .declared (span / nano) (span % nano)

/-- A duration is the exact distance between the two instants, and never negative. No zone, offset or local clock face
enters it. -/
@[rule "B-BR-EMP-278"]
theorem a_duration_is_the_distance_of_the_instants (organization : Nat) (t u : Trip) (j : FinishInput) (d : Declared)
    (ended : finish organization t j = .ok u) (is : j.declared = some d) (tolerance seconds nanos : Int)
    (h : u.elapsed tolerance = .declared seconds nanos ∨ u.elapsed tolerance = .confirmed seconds nanos) :
    seconds * 1000000000 + nanos = d.instant - t.start.declared.instant ∧ 0 ≤ seconds ∧ 0 ≤ nanos ∧
      nanos < 1000000000 := by
  obtain ⟨_, d', _, _, _, _, _, ed, _, _, _, order, _, rfl⟩ := (finish_ok ..).mp ended
  rw [is] at ed; cases ed
  have both : seconds = (d.instant - t.start.declared.instant) / nano ∧
      nanos = (d.instant - t.start.declared.instant) % nano := by
    unfold Trip.elapsed at h
    simp only at h
    split at h
    · rcases h with h | h <;> cases h
    · split at h
      · split at h
        · rcases h with h | h <;> cases h
        · split at h
          · rcases h with h | h <;> cases h
          · rcases h with h | h <;> cases h; exact ⟨rfl, rfl⟩
      · rcases h with h | h <;> cases h; exact ⟨rfl, rfl⟩
  obtain ⟨rfl, rfl⟩ := both
  unfold nano
  omega

/-- A duration is confirmed exactly when both ends have a count of the same boot that went forward and agrees with the
instants within the tolerance. Another boot, or a count that does not agree, is a gap, and a gap has no value. -/
@[rule "B-BR-EMP-279"]
theorem a_duration_is_confirmed_only_by_one_running_clock (t : Trip) (f : Event) (day tolerance : Int)
    (ended : t.finish = some (f, day)) (valid : 0 ≤ tolerance) :
    ((∃ s n, t.elapsed tolerance = .confirmed s n) ↔ ∃ a b, t.start.clock = some a ∧ f.clock = some b ∧
      a.boot = b.boot ∧ a.millis ≤ b.millis ∧ ((f.declared.instant - t.start.declared.instant) -
        (b.millis - a.millis) * 1000000).natAbs ≤ tolerance * 1000000) ∧
    ((∃ s n, t.elapsed tolerance = .declared s n) ↔ t.start.clock = none ∨ f.clock = none) := by
  have go : ¬ tolerance < 0 := by omega
  cases ha : t.start.clock with
  | none => simp [Trip.elapsed, go, ended, ha]
  | some a =>
    cases hb : f.clock with
    | none => simp [Trip.elapsed, go, ended, ha, hb]
    | some b =>
      by_cases boot : a.boot = b.boot
      · by_cases off : b.millis < a.millis ∨ tolerance * 1000000 <
            ((f.declared.instant - t.start.declared.instant) - (b.millis - a.millis) * 1000000).natAbs
        · have no : ¬ (a.millis ≤ b.millis ∧ ((f.declared.instant - t.start.declared.instant) -
              (b.millis - a.millis) * 1000000).natAbs ≤ tolerance * 1000000) := by omega
          simp [Trip.elapsed, go, ended, ha, hb, boot, off, no]
        · have yes : a.millis ≤ b.millis ∧ ((f.declared.instant - t.start.declared.instant) -
              (b.millis - a.millis) * 1000000).natAbs ≤ tolerance * 1000000 := by omega
          simp [Trip.elapsed, go, ended, ha, hb, boot, off, yes]
      · simp [Trip.elapsed, go, ended, ha, hb, boot]

/-- The facts are kept whatever the clock says: a well-formed count, or none, never decides if a finish is accepted. -/
@[rule "B-BR-EMP-279"]
theorem the_clock_never_refuses_a_finish (organization : Nat) (t u : Trip) (i : FinishInput) (c : Clock)
    (good : c.good = true) (h : finish organization t { i with clock := none } = .ok u) :
    ∃ v, finish organization t { i with clock := some c } = .ok v ∧ v.state = u.state := by
  obtain ⟨e, d, a, b, c', f, g, k, l, _, m, n, o, rfl⟩ := (finish_ok ..).mp h
  exact ⟨_, (finish_ok ..).mpr ⟨e, d, a, b, c', f, g, k, l, by simpa using good, m, n, o, rfl⟩, rfl⟩

/-! ### Cases -/

def orNull (x : Option Json) : Json := x.getD Json.null

def Ref.json (r : Ref) : Json := Json.mkObj [("organization", r.organization), ("id", r.id)]

def Evidence.json : Evidence → Json
  | .stated => Json.mkObj [("stated", true)]
  | .reading of_ id segment value => Json.mkObj [("organization", of_.organization), ("asset", of_.id), ("id", id),
      ("segment", segment), ("value", value)]

def Declared.json (d : Declared) : Json := Json.mkObj [("seconds", toJson (d.instant / nano)),
  ("nanos", toJson (d.instant % nano)), ("zone", d.zone), ("offset", toJson d.offset)]

def Clock.json (c : Clock) : Json := Json.mkObj [("boot", c.boot), ("millis", toJson c.millis)]

def StartInput.json (i : StartInput) : Json := Json.mkObj [("reference", orNull (i.reference.map (·.json))),
  ("author", orNull (i.author.map (·.json))), ("asset", orNull (i.asset.map (·.json))),
  ("driver", orNull (i.driver.map (·.json))), ("departure", orNull (i.departure.map (·.json))),
  ("declared", orNull (i.declared.map (·.json))), ("clock", orNull (i.clock.map (·.json))),
  ("organizationZone", i.organizationZone), ("unitZone", orNull (i.unitZone.map Json.str))]

def FinishInput.json (i : FinishInput) : Json := Json.mkObj [("author", orNull (i.author.map (·.json))),
  ("final", orNull (i.final.map (·.json))), ("declared", orNull (i.declared.map (·.json))),
  ("clock", orNull (i.clock.map (·.json)))]

def Stop.code : Stop → String
  | .refused r => r.code
  | .incomplete parts => ",".intercalate parts

def Elapsed.text : Elapsed → String
  | .refused => "INVALID" | .notFinished => "NOT_FINISHED" | .gap reason => s!"GAP {reason}"
  | .declared s n => s!"DECLARED {s} {n}" | .confirmed s n => s!"CONFIRMED {s} {n}"

def usageText : Usage → String
  | .measured delta => s!"MEASURED {delta}" | .notMeasured reason => s!"NOT_MEASURED {reason}"

def Trip.json (t : Trip) (tolerance : Int) : Json :=
  Json.mkObj <| [("state", Json.str t.state.code), ("asset", toJson t.asset), ("driver", toJson t.driver),
      ("day", toJson t.reporting.day), ("zone", Json.str t.reporting.zone.name),
      ("source", Json.str t.reporting.source),
      ("usage", Json.str (usageText t.usage)), ("elapsed", Json.str (t.elapsed tolerance).text)] ++
    match crossing t, t.finish with
    | some c, some (_, day) => [("endDay", toJson day), ("midnight", toJson c.midnight),
        ("entryZone", toJson c.entryZone), ("offset", toJson c.offset)]
    | _, _ => []

/-- 2026-11-14 12:00 UTC. -/
def noon : Int := 1794657600 * nano

def mine (id : Nat) : Option Ref := some ⟨1, id⟩
def theirs (id : Nat) : Option Ref := some ⟨2, id⟩
def told (instant : Int) (zone : String := "America/Cuiaba") (offset : Int := -14400) : Option Declared :=
  some ⟨instant, zone, offset⟩
def read (id : Nat) (value : Nat) (segment : Nat := 1) (of_ : Ref := ⟨1, 3⟩) : Option Evidence :=
  some (.reading of_ id segment value)

def whole : StartInput := ⟨mine 1, mine 2, mine 3, mine 4, read 1 1000, told noon, none, "America/Sao_Paulo", none⟩

def startCases : Array Json := Id.run do
  let mut out := #[]
  let case_ (i : StartInput) : Json := vector i.json (match start 1 i with
    | .error s => Json.mkObj [("refusal", s.code)]
    | .ok t => t.json 0)
  let mut inputs : List StartInput := [whole]
  -- One part of another organization, absent or wrong, alone and with a part that is absent beside it.
  let wrong : List StartInput := [{ whole with reference := none }, { whole with reference := theirs 1 },
    { whole with author := none }, { whole with author := theirs 2 }, { whole with asset := theirs 3 },
    { whole with driver := theirs 4 }, { whole with departure := read 1 1000 1 ⟨2, 3⟩ },
    { whole with departure := read 1 1000 1 ⟨1, 5⟩ }, { whole with declared := told noon "Mars/Olympus" },
    { whole with declared := told noon "America/Cuiaba" 64801 },
    { whole with declared := told noon "America/Cuiaba" 64800 },
    { whole with declared := told noon "America/Cuiaba" (-64801) }, { whole with clock := some ⟨"", 5⟩ },
    { whole with clock := some ⟨"boot-1", -1⟩ }, { whole with clock := some ⟨"boot-1", 0⟩ },
    { whole with clock := some ⟨"boot 1", 5⟩ }, { whole with clock := some ⟨"".pushn 'b' 64, 5⟩ },
    { whole with clock := some ⟨"".pushn 'b' 65, 5⟩ }, { whole with departure := some .stated }]
  inputs := inputs ++ wrong ++ wrong.map ({ · with declared := none }) ++ wrong.map ({ · with asset := none }) ++
    wrong.map ({ · with driver := none, organizationZone := "Mars/Olympus" })
  inputs := inputs ++ [{ whole with reference := none, author := theirs 2 },
    { whole with reference := theirs 1, author := none },
    { whole with asset := theirs 3, clock := some ⟨"", 5⟩ },
    { whole with driver := theirs 4, declared := told noon "" }]
  -- Every set of absent parts.
  for a in [true, false] do for d in [true, false] do for e in [true, false] do for w in [true, false] do
    let first := { whole with asset := (mine 3).filter fun _ => a, driver := (mine 4).filter fun _ => d }
    let second := { first with departure := (read 1 1000).filter fun _ => e }
    inputs := inputs ++ [{ second with declared := (told noon).filter fun _ => w }]
  -- The zone that decides, at the midnights of each one, whatever the zone of the device.
  let midnight := noon + 12 * 3600 * nano
  for (organization, unit) in [("America/Sao_Paulo", none), ("America/Sao_Paulo", some "America/Cuiaba"),
      ("America/Cuiaba", some "America/Noronha"), ("UTC", none), ("America/Sao_Paulo", some "Mars/Olympus"),
      ("Mars/Olympus", none), ("Mars/Olympus", some "America/Cuiaba")] do
    for hours in [0, 2, 3, 4] do
      for (zone, offset) in [("America/Cuiaba", -14400), ("UTC", 3600)] do
        for step in [-1, 0] do
          let declared := told (midnight + hours * 3600 * nano + step) zone offset
          inputs := inputs ++ [{ whole with organizationZone := organization, unitZone := unit, declared }]
  -- The first and the last day of the calendar.
  let first := -719162 * 86400 * nano
  let last := 2932897 * 86400 * nano
  for (zone, instants) in [("Etc/GMT+3", [first, first + 10800 * nano - 1, first + 10800 * nano]),
      ("Etc/GMT-9", [last - 32400 * nano - 1, last - 32400 * nano, last - 1]), ("UTC", [first, last - 1])] do
    for instant in instants do
      inputs := inputs ++ [{ whole with organizationZone := zone, declared := told instant "UTC" 0 }]
  for i in inputs do out := out.push (case_ i)
  return out

inductive Prior | none_ | paused | cancelled | finished
  deriving DecidableEq

def Prior.code : Prior → String | none_ => "" | paused => "PAUSE" | cancelled => "CANCEL" | finished => "FINISH"

def ending : FinishInput := ⟨mine 2, read 2 1500, told (noon + 3600 * nano), none⟩

/-- The trip before the finish. The pause and the cancellation are the models of BR-TRIP-003 and EMP-TRIP-011: only
the state that they leave matters here. -/
def before (i : StartInput) : Prior → Option Trip
  | .none_ => (start 1 i).toOption
  | .paused => (start 1 i).toOption.map ({ · with state := .paused })
  | .cancelled => (start 1 i).toOption.map ({ · with state := .cancelled })
  | .finished => (start 1 i).toOption.bind fun t => (finish 1 t ending).toOption

def finishCase (i : StartInput) (p : Prior) (organization : Nat) (j : FinishInput) (tolerance : Int) : Option Json :=
  (before i p).map fun t => vector (Json.mkObj [("start", i.json), ("prior", p.code), ("organization", organization),
      ("finish", j.json), ("tolerance", toJson tolerance)])
    (let answer := finish organization t j
     Json.mkObj [("refusal", match answer with | .error s => Json.str s.code | .ok _ => ""),
      ("trip", (match answer with | .error _ => t | .ok u => u).json tolerance)])

def finishCases : Array Json := Id.run do
  let mut out := #[]
  let bad : List FinishInput := [{ ending with author := none }, { ending with author := theirs 2 },
    { ending with author := mine 9 }, { ending with final := none }, { ending with final := read 2 1500 1 ⟨2, 3⟩ },
    { ending with final := read 2 1500 1 ⟨1, 5⟩ },
    { ending with final := read 1 1500 }, { ending with declared := none },
    { ending with declared := told noon "Mars/Olympus" }, { ending with declared := told (noon - 1) },
    { ending with declared := told noon }, { ending with clock := some ⟨"", 5⟩ },
    { ending with clock := some ⟨"b", 5⟩ },
    { ending with final := none, declared := none }, { ending with author := mine 9, declared := told (noon - 1) },
    { ending with author := mine 9, final := none }, { ending with final := read 1 1500, declared := none },
    { ending with final := none, declared := told noon "" }, ending]
  for p in [Prior.none_, .paused, .cancelled, .finished] do
    for j in bad do out := out ++ (finishCase whole p 1 j 0).toArray
    out := out ++ (finishCase whole p 2 ending 0).toArray
    out := out ++ (finishCase whole p 2 { ending with author := theirs 2 } 0).toArray
  -- The usage between two readings.
  for from_ in [read 1 1000, some .stated] do
    for to_ in [read 2 1000, read 2 999, read 2 1001, read 2 1500 2, read 2 900 2, some .stated] do
      out := out ++ (finishCase { whole with departure := from_ } .none_ 1 { ending with final := to_ } 0).toArray
  -- Midnight in the zone of the trip, the last day of the calendar and the clocks that the device shows.
  let late := noon + (12 + 3) * 3600 * nano
  for (organization, unit) in [("America/Sao_Paulo", none), ("America/Sao_Paulo", some "America/Cuiaba"),
      ("UTC", none)] do
    let i := { whole with organizationZone := organization, unitZone := unit, declared := told (late - 5400 * nano) }
    for step in [-1, 0, 3600 * nano - 1, 3600 * nano, 86400 * nano, 5 * 86400 * nano] do
      for (zone, offset) in [("America/Cuiaba", -14400), ("America/Sao_Paulo", -14400), ("America/Cuiaba", -10800)] do
        out := out ++ (finishCase i .none_ 1 { ending with declared := told (late + step) zone offset } 0).toArray
  let last := 2932897 * 86400 * nano - 32400 * nano
  let eastern := { whole with organizationZone := "Etc/GMT-9", declared := told (last - 7200 * nano) "UTC" 0 }
  for step in [-1, 0, 3600 * nano] do
    out := out ++ (finishCase eastern .none_ 1 { ending with declared := told (last + step) "UTC" 0 } 0).toArray
  let early := told (last - 7200 * nano - 1) "UTC" 0
  out := out ++ (finishCase eastern .none_ 1 { ending with declared := early } 0).toArray
  -- The counts of the device: 90.5 seconds between the instants.
  let span := 90500000000
  for (a, b) in [(some (Clock.mk "b1" 1000), some (Clock.mk "b1" 91500)), (some ⟨"b1", 1000⟩, some ⟨"b1", 91510⟩),
      (some ⟨"b1", 1000⟩, some ⟨"b1", 91490⟩), (some ⟨"b1", 1000⟩, some ⟨"b2", 91500⟩), (some ⟨"b1", 1000⟩, none),
      (none, some ⟨"b1", 91500⟩), (none, none), (some ⟨"b1", 1000⟩, some ⟨"b1", 999⟩),
      (some ⟨"b1", 1000⟩, some ⟨"b1", 1000⟩)] do
    for tolerance in [-1, 0, 9, 10, 90499, 90500, 90501] do
      out := out ++ (finishCase { whole with clock := a } .none_ 1
        { ending with declared := told (noon + span), clock := b } tolerance).toArray
  for extra in [1, 999999, 1000000, 1000001] do
    for tolerance in [0, 1] do
      out := out ++ (finishCase { whole with clock := some ⟨"b1", 0⟩ } .none_ 1
        { ending with declared := told (noon + span + extra), clock := some ⟨"b1", 90500⟩ } tolerance).toArray
  -- A start with a larger part of a second than the finish: one second is borrowed.
  let began := noon + 700000000
  for (after, count) in [(500000000, 500), (3599500000000, 3599500), (299999999, 299), (300000000, 300)] do
    for clock in [none, some (Clock.mk "b1" (1000 + count))] do
      out := out ++ (finishCase { whole with declared := told began, clock := some ⟨"b1", 1000⟩ } .none_ 1
        { ending with declared := told (began + after), clock } 0).toArray
  return out

def vectors : List Vectors :=
  [⟨"emp2/trip-start", ["B-BR-EMP-268", "B-BR-EMP-269", "B-BR-EMP-270"], startCases⟩,
   ⟨"emp2/trip-finish", ["B-BR-EMP-268", "B-BR-EMP-271", "B-BR-EMP-272", "B-BR-EMP-273", "B-BR-EMP-276", "B-BR-EMP-277",
     "B-BR-EMP-278", "B-BR-EMP-279"], finishCases⟩]

end Abastevo.Emp2Trip

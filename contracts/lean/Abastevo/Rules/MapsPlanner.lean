import Abastevo.Rules.MapsEnergy

/-! Charging stops of an electric trip on the phone (`docs/product/ev/charging-stop-planner.md`, B-BR-MAP27-01 to 08):
which chargers can be a stop or an alternative, what a charge costs, when a charger is open and which input is refused.
The road legs come from the native router and are not modelled here. -/

namespace Abastevo.MapsPlanner

open Lean (Json toJson)
open Abastevo.MapsEnergy (Estimate Battery Consumption up opt)

inductive Access | public_ | unknown | private_
  deriving DecidableEq, Repr

inductive Hours
  | unknown
  | closed
  | daily (opens closes : Nat) (offset : Int)
  deriving DecidableEq, Repr

inductive Open | open_ | closed | unknown
  deriving DecidableEq, Repr

/-- The minute of the day on the clock of the charger. `offset` is its zone, in minutes from UTC. -/
def localMinute (offset : Int) (minute : Nat) : Nat := ((minute : Int) + offset).emod 1440 |>.toNat

/-- `EvHours.statusAt`. `minute` is the UTC minute of the arrival, when it is known. -/
def Hours.statusAt (h : Hours) (minute : Option Nat) : Open :=
  match h, minute with
  | .unknown, _ => .unknown
  | .closed, _ => .closed
  | .daily .., none => .unknown
  | .daily opens closes offset, some utc =>
    let now := localMinute offset utc
    if opens = closes then .closed
    else if opens < closes then (if opens ≤ now ∧ now < closes then .open_ else .closed)
    else (if opens ≤ now ∨ now < closes then .open_ else .closed)

/-- `EvChargingCandidate`, with the identities as numbers. The tariff is milli-BRL for one kWh. -/
structure Charger where
  id : Nat
  site : Nat
  equipment : Nat
  connector : Nat
  fits : Bool := true
  direct : Bool := false
  power : Option Nat := none
  access : Access := .public_
  hours : Hours := .unknown
  tariff : Option Nat := none
  dated : Bool := false
  deriving DecidableEq, Repr

inductive Issue
  | incompatible | accessPrivate | accessUnknown | hoursClosed | hoursUnknown | powerUnknown | tariffUnknown |
      dateUnknown
  deriving DecidableEq, Repr

def Issue.code : Issue → String
  | incompatible => "INCOMPATIBLE_CONNECTOR" | accessPrivate => "ACCESS_PRIVATE" | accessUnknown => "ACCESS_UNKNOWN"
  | hoursClosed => "HOURS_CLOSED" | hoursUnknown => "HOURS_UNKNOWN" | powerUnknown => "POWER_UNKNOWN"
  | tariffUnknown => "TARIFF_UNKNOWN" | dateUnknown => "REPORT_DATE_UNKNOWN"

/-- `EvChargingPlanRules.eligibility`. -/
def eligibility (c : Charger) (minute : Option Nat) : List Issue :=
  (if c.fits then [] else [.incompatible]) ++
  (match c.access with | .private_ => [.accessPrivate] | .unknown => [.accessUnknown] | .public_ => []) ++
  (match c.hours.statusAt minute with | .closed => [.hoursClosed] | .unknown => [.hoursUnknown] | .open_ => []) ++
  (if c.power = none then [.powerUnknown] else []) ++
  (if c.tariff = none then [.tariffUnknown] else []) ++
  (if c.dated then [] else [.dateUnknown])

inductive Scope | site | equipment | connector
  deriving DecidableEq, Repr

/-- `EvFailure`. The site is always known. -/
structure Failure where
  scope : Scope
  site : Nat
  equipment : Nat
  connector : Nat

def Failure.hits (f : Failure) (c : Charger) : Bool :=
  match f.scope with
  | .site => f.site == c.site
  | .equipment => f.equipment == c.equipment
  | .connector => f.connector == c.connector

/-- `EvChargingPlanRules.excluded`. -/
def excluded (c : Charger) (failures : List Failure) (alternative : Bool) : Bool :=
  if alternative && failures.any (fun f => f.site == c.site) then true else failures.any (·.hits c)

/-- The order inside one site: declared power, then direct current, then the identity. -/
def better (a b : Charger) : Bool :=
  let power (c : Charger) : Int := match c.power with | none => -1 | some w => w
  if power a ≠ power b then decide (power b < power a)
  else if a.direct ≠ b.direct then a.direct
  else decide (a.id < b.id)

def keep (kept : List Charger) (c : Charger) : List Charger :=
  match kept with
  | [] => [c]
  | k :: rest => if k.site = c.site then (if better c k then c else k) :: rest else k :: keep rest c

/-- `EvChargingPlanRules.bestPerSite`. -/
def bestPerSite (chargers : List Charger) : List Charger := chargers.foldl keep []

/-- `EvChargingPlanRules.energyToTargetWh`. -/
def energyToTarget (capacity portion : Option Int) (current target : Int) : Estimate :=
  match capacity with
  | none => .unknown "capacity-missing"
  | some c =>
    if c < 1 ∨ MapsEnergy.maxEnergy < c then .unknown "input-out-of-range"
    else if current < 0 ∨ 10000 < current ∨ target < 0 ∨ 10000 < target then .unknown "input-out-of-range"
    else if portion.getD 1000 < 1 ∨ 1000 < portion.getD 1000 then .unknown "input-out-of-range"
    else if target ≤ current then .known 0
    else .known (up (c.toNat * (target.toNat - current.toNat) * (portion.getD 1000).toNat) 10000000)

/-- `EvChargingPlanRules.chargeCostMilliBrl`. -/
def chargeCost (energy : Int) (tariff : Option Nat) : Estimate :=
  if energy < 0 then .unknown "negative-input"
  else match tariff with
    | none => .unknown "tariff-unknown"
    | some amount => .known (up (energy.toNat * amount) 1000)

/-- `EvChargingPlanRules.failureReachability`: the charge at the alternative, from what was left at the failed one. -/
def afterFailure (capacity portion : Option Nat) (left : Int) (c : Consumption) (detour : Int) : Estimate :=
  match capacity with
  | none => .unknown "capacity-missing"
  | some cap =>
    let own := match portion with | none => cap | some p => max (cap * p / 1000) 1
    MapsEnergy.arrival (some (own : Int)) (some left) (some detour) c

/-- `EvChargingPlanRules.isReachable`. -/
def reachable (arrival reserve : Option Int) : Bool :=
  match arrival, reserve with
  | some a, some r => decide (r ≤ a)
  | _, _ => false

/-! ### Input of a plan -/

/-- What `EvChargingPlanRules.validate` looks at. The points are judged by one flag. -/
structure Input where
  points : Bool := true
  battery : Battery := ⟨some 60000, some 8000, some 2000, none⟩
  startSoc : Option Int := none
  consumption : Consumption := ⟨some 150000, some 0⟩
  connector : Bool := true
  target : Int := 8000
  stops : Int := 3
  radius : Int := 25000
  candidates : Int := 200
  calls : Int := 48
  probes : Int := 6
  checks : Int := 6

def inside (v low high : Int) : Bool := decide (low ≤ v ∧ v ≤ high)

def Input.bounded (i : Input) : Bool :=
  inside i.stops 0 5 && inside i.radius 1000 100000 && inside i.candidates 1 500 && inside i.calls 1 200 &&
    inside i.probes 1 20 && inside i.checks 1 20

def Input.aboveReserve (i : Input) : Bool :=
  match i.battery.reserve with
  | none => true
  | some r => decide (r < i.target)

def batteryIssues (i : Input) : List String :=
  match MapsEnergy.usable i.battery with
  | .unknown reason => if reason = "capacity-missing" then ["BATTERY_MISSING"] else ["INVALID_BATTERY"]
  | .known _ => if inside (i.startSoc.getD 0) 0 10000 then [] else ["INVALID_BATTERY"]

def consumptionIssues (i : Input) : List String :=
  match MapsEnergy.segment (some 0) i.consumption with
  | .unknown reason => if reason = "consumption-missing" then ["CONSUMPTION_MISSING"] else ["INVALID_CONSUMPTION"]
  | .known _ => []

def validate (i : Input) : List String :=
  (if i.points then [] else ["INVALID_ROUTE"]) ++ batteryIssues i ++ consumptionIssues i ++
  (if i.connector then [] else ["VEHICLE_CONNECTOR_MISSING"]) ++
  (if inside i.target 0 10000 && i.aboveReserve then [] else ["INVALID_TARGET_SOC"]) ++
  (if i.bounded then [] else ["INVALID_LIMITS"])

/-! ### Chargers -/

/-- What nobody told stays unknown and is named: a missing power, tariff, date or access is never read as a good one,
and unknown hours are never read as open. -/
@[rule "B-BR-MAP27-01" "B-BR-MAP27-05"]
theorem every_missing_fact_is_named (c : Charger) (minute : Option Nat) :
    (.powerUnknown ∈ eligibility c minute ↔ c.power = none) ∧
        (.tariffUnknown ∈ eligibility c minute ↔ c.tariff = none) ∧
      (.dateUnknown ∈ eligibility c minute ↔ c.dated = false) ∧
      (.accessUnknown ∈ eligibility c minute ↔ c.access = .unknown) ∧
      (.hoursUnknown ∈ eligibility c minute ↔ c.hours.statusAt minute = .unknown) := by
  unfold eligibility
  cases c.fits <;> cases c.access <;> cases c.hours.statusAt minute <;> cases c.power <;> cases c.tariff <;>
    cases c.dated <;> simp

/-- Nothing wrong was said about a charger only when it fits the car, is public and is open at the hour of arrival. -/
@[rule "B-BR-MAP27-05"]
theorem a_private_or_closed_charger_never_passes (c : Charger) (minute : Option Nat)
    (blocking : ∀ issue ∈ [Issue.incompatible, .accessPrivate, .hoursClosed], issue ∉ eligibility c minute) :
    c.fits = true ∧ c.access ≠ .private_ ∧ c.hours ≠ .closed ∧ c.hours.statusAt minute ≠ .closed := by
  have fits := blocking .incompatible (by simp)
  have access := blocking .accessPrivate (by simp)
  have hours := blocking .hoursClosed (by simp)
  unfold eligibility at fits access hours
  refine ⟨?_, ?_, ?_, ?_⟩
  · cases h : c.fits
    · simp [h] at fits
    · rfl
  · intro h; simp [h] at access
  · intro h; simp [h, Hours.statusAt] at hours
  · intro h; simp [h] at hours

/-- A charger that is open from one hour to another is closed exactly in the rest of the day, also when the hours pass
midnight: the two windows share no minute and leave none out. -/
@[rule "B-BR-MAP27-05"]
theorem the_day_is_split_once (opens closes : Nat) (offset : Int) (utc : Nat) (different : opens ≠ closes) :
    (Hours.daily opens closes offset).statusAt (some utc) = .open_ ↔
      (Hours.daily closes opens offset).statusAt (some utc) = .closed := by
  simp only [Hours.statusAt, ite_eq_right different, ite_eq_right (Ne.symm different)]
  generalize localMinute offset utc = now
  by_cases less : opens < closes <;> by_cases more : closes < opens <;> by_cases a : opens ≤ now <;>
    by_cases b : now < closes <;> by_cases c : closes ≤ now <;> by_cases d : now < opens <;>
    simp [less, more, a, b, c, d] <;> omega

/-- The hours are read on the clock of the charger: an hour later in its zone is the same as an hour later on the road,
so one zone for the whole country would give another answer. Without the hour of arrival nothing is said. -/
@[rule "B-BR-MAP27-05"]
theorem the_clock_is_the_one_of_the_charger (opens closes : Nat) (offset : Int) (utc later : Nat) :
    (Hours.daily opens closes (offset + later)).statusAt (some utc) =
      (Hours.daily opens closes offset).statusAt (some (utc + later)) ∧
    (Hours.daily opens closes offset).statusAt none = .unknown := by
  refine ⟨?_, rfl⟩
  have same : localMinute (offset + later) utc = localMinute offset (utc + later) := by
    unfold localMinute; congr 2; omega
  simp only [Hours.statusAt, same]

/-- Nothing at a failed site is offered as the alternative, not even another connector of it, and another failure never
brings a charger back. -/
@[rule "B-BR-MAP27-04" "B-BR-MAP-11"]
theorem the_failed_site_is_never_the_alternative (c : Charger) (f : Failure) (failures more : List Failure)
    (known : f ∈ failures) :
    (f.site = c.site → excluded c failures true = true) ∧
      (f.scope = .site → f.site = c.site → excluded c failures false = true) ∧
      (excluded c failures false = true → excluded c failures true = true) ∧
      ∀ alternative, excluded c failures alternative = true → excluded c (more ++ failures) alternative = true := by
  refine ⟨?_, ?_, ?_, ?_⟩
  · intro same
    have : failures.any (fun f => f.site == c.site) = true := List.any_eq_true.mpr ⟨f, known, by simp [same]⟩
    simp [excluded, this]
  · intro scope same
    simp only [excluded, Bool.false_and, Bool.false_eq_true, ite_false]
    exact List.any_eq_true.mpr ⟨f, known, by simp [Failure.hits, scope, same]⟩
  · intro h
    simp only [excluded, Bool.false_and, Bool.false_eq_true, ite_false] at h
    simp only [excluded, h, ite_self]
  · intro alternative h
    unfold excluded at *
    simp only [List.any_append]
    split at h
    · rename_i hit
      simp only [Bool.and_eq_true] at hit
      simp [hit.1, hit.2]
    · simp [h]

theorem keep_sites (kept : List Charger) (c : Charger) (site : Nat) :
    site ∈ (keep kept c).map Charger.site ↔ site ∈ kept.map Charger.site ∨ site = c.site := by
  induction kept with
  | nil => simp [keep]
  | cons k rest ih =>
    unfold keep
    split
    · rename_i same
      split <;> simp only [List.map_cons, List.mem_cons, same] <;> grind
    · simp only [List.map_cons, List.mem_cons, ih, or_assoc]

theorem keep_nodup (kept : List Charger) (c : Charger) (h : (kept.map Charger.site).Nodup) :
    ((keep kept c).map Charger.site).Nodup := by
  induction kept with
  | nil => simp [keep]
  | cons k rest ih =>
    simp only [List.map_cons, List.nodup_cons] at h
    unfold keep
    split
    · rename_i same
      split <;> simp only [List.map_cons, List.nodup_cons]
      · rw [← same]; exact h
      · exact h
    · rename_i other
      simp only [List.map_cons, List.nodup_cons, keep_sites, not_or]
      exact ⟨⟨h.1, other⟩, ih h.2⟩

/-- `a` may stand for `b`: it has at least its declared power. -/
def asStrong (a b : Charger) : Prop := ∀ w, b.power = some w → ∃ v, a.power = some v ∧ w ≤ v

theorem better_is_as_strong {a b : Charger} (h : better a b = true) : asStrong a b := by
  intro w hw
  unfold better at h
  cases ha : a.power with
  | none => simp [ha, hw] at h; omega
  | some v =>
    refine ⟨v, rfl, ?_⟩
    simp only [ha, hw] at h
    split at h
    · simp only [decide_eq_true_eq] at h; omega
    · rename_i same; simp only [ne_eq, Decidable.not_not] at same; omega

theorem not_better_is_as_strong {a b : Charger} (h : better a b = false) : asStrong b a := by
  intro w hw
  unfold better at h
  cases hb : b.power with
  | none => simp [hb, hw] at h; omega
  | some v =>
    refine ⟨v, rfl, ?_⟩
    simp only [hb, hw] at h
    split at h
    · simp only [decide_eq_false_iff_not] at h; omega
    · rename_i same; simp only [ne_eq, Decidable.not_not] at same; omega

theorem strong_trans {a b c : Charger} (x : asStrong a b) (y : asStrong b c) : asStrong a c := by
  intro w hw
  obtain ⟨v, hv, le⟩ := y w hw
  obtain ⟨u, hu, le'⟩ := x v hv
  exact ⟨u, hu, by omega⟩

theorem keep_covers (kept : List Charger) (c : Charger) :
    (∀ k ∈ keep kept c, k = c ∨ k ∈ kept) ∧ (∃ k ∈ keep kept c, k.site = c.site ∧ asStrong k c) ∧
      ∀ old ∈ kept, ∃ k ∈ keep kept c, k.site = old.site ∧ asStrong k old := by
  have self (x : Charger) : asStrong x x := fun w hw => ⟨w, hw, Nat.le_refl w⟩
  induction kept with
  | nil => exact ⟨by simp [keep], ⟨c, by simp [keep], rfl, self c⟩, by simp⟩
  | cons k rest ih =>
    unfold keep
    split
    · rename_i same
      split
      · rename_i wins
        refine ⟨by simp only [List.mem_cons]; grind, ⟨c, by simp, rfl, self c⟩, ?_⟩
        intro old h
        rcases List.mem_cons.mp h with rfl | h
        · exact ⟨c, by simp, same.symm, better_is_as_strong wins⟩
        · exact ⟨old, by simp [h], rfl, self old⟩
      · rename_i stays
        refine ⟨by simp only [List.mem_cons]; grind, ⟨k, by simp, same,
            not_better_is_as_strong (by simpa using stays)⟩, ?_⟩
        intro old h
        exact ⟨old, h, rfl, self old⟩
    · obtain ⟨from_, new, olds⟩ := ih
      refine ⟨?_, ?_, ?_⟩
      · intro x hx
        rcases List.mem_cons.mp hx with rfl | hx
        · simp
        · rcases from_ x hx with h | h <;> simp [h]
      · obtain ⟨x, hx, p⟩ := new; exact ⟨x, by simp [hx], p⟩
      · intro old h
        rcases List.mem_cons.mp h with rfl | h
        · exact ⟨old, by simp, rfl, self old⟩
        · obtain ⟨x, hx, p⟩ := olds old h; exact ⟨x, by simp [hx], p⟩

/-- Two connectors of one place are one choice: each site gives exactly one charger, a real one, and none of the same
site declares more power. A charger without a declared power is taken only where nobody declares one. -/
@[rule "B-BR-MAP27-02"]
theorem one_choice_for_each_site (chargers : List Charger) :
    ((bestPerSite chargers).map Charger.site).Nodup ∧ (∀ k ∈ bestPerSite chargers, k ∈ chargers) ∧
      ∀ c ∈ chargers, ∃ k ∈ bestPerSite chargers, k.site = c.site ∧ asStrong k c := by
  have all : ∀ (rest kept : List Charger), (kept.map Charger.site).Nodup →
      ((rest.foldl keep kept).map Charger.site).Nodup ∧ (∀ k ∈ rest.foldl keep kept, k ∈ kept ∨ k ∈ rest) ∧
        ∀ c, c ∈ kept ∨ c ∈ rest → ∃ k ∈ rest.foldl keep kept, k.site = c.site ∧ asStrong k c := by
    intro rest
    induction rest with
    | nil => intro kept h; exact ⟨h, by simp, fun c hc => ⟨c, by simpa using hc, rfl, fun w hw => ⟨w, hw,
        Nat.le_refl w⟩⟩⟩
    | cons c rest ih =>
      intro kept h
      obtain ⟨once, real, covers⟩ := ih (keep kept c) (keep_nodup kept c h)
      obtain ⟨from_, new, olds⟩ := keep_covers kept c
      refine ⟨once, ?_, ?_⟩
      · intro k hk
        rcases real k hk with h | h
        · rcases from_ k h with h | h <;> simp [h]
        · simp [h]
      · intro x hx
        have step : ∃ y, (y ∈ keep kept c ∨ y ∈ rest) ∧ y.site = x.site ∧ asStrong y x := by
          rcases hx with h | h
          · obtain ⟨y, hy, p⟩ := olds x h; exact ⟨y, .inl hy, p⟩
          · rcases List.mem_cons.mp h with rfl | h
            · obtain ⟨y, hy, p⟩ := new; exact ⟨y, .inl hy, p⟩
            · exact ⟨x, .inr h, rfl, fun w hw => ⟨w, hw, Nat.le_refl w⟩⟩
        obtain ⟨y, hy, site, strong⟩ := step
        obtain ⟨k, hk, site', strong'⟩ := covers y hy
        exact ⟨k, hk, site'.trans site, strong_trans strong' strong⟩
  obtain ⟨once, real, covers⟩ := all chargers [] (by simp)
  exact ⟨once, fun k hk => by simpa using real k hk, fun c hc => covers c (.inr hc)⟩

/-! ### Energy and money of a stop -/

/-- A charge brings the car to the target and stops there: the energy is enough for the difference, above it by less
than one Wh, never more than the battery, and nothing at all when the target was already reached. -/
@[rule "B-BR-MAP27-03"]
theorem a_charge_ends_at_the_target (capacity : Nat) (portion : Option Int) (current target : Int) (w : Nat)
    (h : energyToTarget (some (capacity : Int)) portion current target = .known w) :
    ∃ share : Nat, portion.getD 1000 = share ∧ (target ≤ current → w = 0) ∧
      (current < target → capacity * (target - current).toNat * share ≤ w * 10000000 ∧
        w * 10000000 < capacity * (target - current).toNat * share + 10000000) ∧ w ≤ capacity := by
  unfold energyToTarget at h
  split at h
  · simp at h
  · rename_i c same
    simp only [Option.some.injEq] at same; subst same
    split at h
    · simp at h
    · split at h
      · simp at h
      · split at h
        · simp at h
        · rename_i levels share
          refine ⟨(portion.getD 1000).toNat, by omega, ?_⟩
          split at h
          · simp only [Estimate.known.injEq] at h
            exact ⟨fun _ => h.symm, fun _ => by omega, by omega⟩
          · simp only [Estimate.known.injEq, Int.toNat_natCast] at h
            have gap : (target - current).toNat = target.toNat - current.toNat := by omega
            rw [gap]; subst h
            have enough := MapsEnergy.up_covers (capacity * (target.toNat - current.toNat) * (portion.getD 1000).toNat)
              10000000 (by omega)
            have tight := Nat.div_mul_le_self
              (capacity * (target.toNat - current.toNat) * (portion.getD 1000).toNat + 10000000 - 1) 10000000
            refine ⟨fun _ => by omega, fun _ => ⟨enough, by unfold up; omega⟩, ?_⟩
            apply MapsEnergy.up_is_tight _ _ _ (by omega)
            rw [Nat.mul_assoc]
            apply Nat.mul_le_mul_left
            exact Nat.mul_le_mul (show target.toNat - current.toNat ≤ 10000 by omega)
              (show (portion.getD 1000).toNat ≤ 1000 by omega)

/-- A leg counts as reached exactly when the battery at its start holds the energy of the road and the whole reserve, so
the two roundings on the way never spend a part of it. Without the arrival or without the reserve nothing is reached. -/
@[rule "B-BR-MAP27-03" "B-BR-MAP-11"]
theorem a_leg_is_reached_only_with_the_reserve_left (cap s r : Nat) (d : Option Int) (c : Consumption) (a w : Nat)
    (is : MapsEnergy.arrival (some (cap : Int)) (some (s : Int)) d c = .known a)
    (costs : MapsEnergy.segment d c = .known w) :
    (reachable (some (a : Int)) (some (r : Int)) = true ↔ cap * r + w * 10000 ≤ cap * s) ∧
      reachable none (some (r : Int)) = false ∧ reachable (some (a : Int)) none = false := by
  obtain ⟨cap', s', m, e, hc, hs, hd, he, positive, _, _, _, paid, rfl⟩ := MapsEnergy.arrival_known is
  obtain ⟨e', m', he', hm', rfl, _⟩ := MapsEnergy.segment_known costs
  have same := (MapsEnergy.metres_known hm').1
  rw [he] at he'
  simp only [Option.some.injEq, Except.ok.injEq] at hc hs hd he' same
  have : cap' = cap := by omega
  have : s' = s := by omega
  have : m' = m := by simp only [hd, Option.some.injEq] at same; omega
  subst cap' s' m' he'
  refine ⟨?_, rfl, rfl⟩
  simp only [reachable, decide_eq_true_eq, Int.ofNat_le]
  rw [Nat.le_div_iff_mul_le positive, Nat.mul_comm r cap]
  omega

/-- A charger that failed gave no energy: the car reaches the alternative with no more than it had left there, and a
longer way to it never leaves more. -/
@[rule "B-BR-MAP27-04"]
theorem a_failed_charger_gives_no_energy (capacity portion : Option Nat) (left near far : Nat) (c : Consumption)
    (a b : Nat) (h : afterFailure capacity portion left c near = .known a) (farther : near ≤ far)
    (h' : afterFailure capacity portion left c far = .known b) : a ≤ left ∧ b ≤ a := by
  unfold afterFailure at h h'
  cases capacity with
  | none => simp at h
  | some cap =>
    simp only at h h'
    obtain ⟨own, s, m, e, ho, hs, hm, he, positive, _, _, _, paid, rfl⟩ := MapsEnergy.arrival_known h
    obtain ⟨own', s', m', e', ho', hs', hm', he', _, _, _, _, _, rfl⟩ := MapsEnergy.arrival_known h'
    rw [he] at he'
    simp only [Option.some.injEq, Except.ok.injEq] at ho hs hm he' ho' hs' hm'
    have : own' = own := by omega
    have : s' = s := by omega
    subst this; subst own'; subst he'
    have : s' = left := by omega
    have dearer : up (m * e) 1000000000 ≤ up (m' * e) 1000000000 :=
      MapsEnergy.up_mono _ (Nat.mul_le_mul_right _ (by omega))
    have same := Nat.mul_div_cancel_left s' positive
    refine ⟨?_, Nat.div_le_div_right (by omega)⟩
    have := Nat.le_trans (Nat.div_le_div_right (c := own) (Nat.sub_le (own * s') (up (m * e) 1000000000 * 10000)))
      (Nat.le_of_eq same)
    omega

/-- Without a tariff there is no cost, not a free charge. With one, energy always costs something, the cost is never
below the exact one and it is above it by less than one thousandth of a real. -/
@[rule "B-BR-MAP27-06"]
theorem an_unknown_tariff_is_never_free (energy : Nat) (tariff : Option Nat) (cost : Nat)
    (h : chargeCost energy tariff = .known cost) :
    ∃ amount, tariff = some amount ∧ energy * amount ≤ cost * 1000 ∧ cost * 1000 < energy * amount + 1000 ∧
      (0 < energy → 0 < amount → 0 < cost) := by
  unfold chargeCost at h
  rw [ite_eq_right (by omega)] at h
  cases tariff with
  | none => simp at h
  | some amount =>
    simp only [Int.toNat_natCast, Estimate.known.injEq] at h
    subst h
    have enough := MapsEnergy.up_covers (energy * amount) 1000 (by omega)
    have tight := Nat.div_mul_le_self (energy * amount + 1000 - 1) 1000
    refine ⟨amount, rfl, enough, by unfold up; omega, fun pe pa => ?_⟩
    have := Nat.mul_pos pe pa
    omega

/-! ### Refusals -/

theorem battery_reasons (i : Input) (x : String) (h : x ∈ batteryIssues i) : x = "BATTERY_MISSING" ∨ x =
    "INVALID_BATTERY" := by
  unfold batteryIssues at h
  split at h <;> split at h <;> simp_all

theorem consumption_reasons (i : Input) (x : String) (h : x ∈ consumptionIssues i) :
    x = "CONSUMPTION_MISSING" ∨ x = "INVALID_CONSUMPTION" := by
  unfold consumptionIssues at h
  split at h
  · split at h <;> simp_all
  · simp at h

theorem another_reason {b : Battery} {c : Int} (some_ : b.capacity = some c) {reason : String}
    (h : MapsEnergy.usable b = .unknown reason) : reason ≠ "capacity-missing" := by
  obtain ⟨capacity, soc, reserve, portion⟩ := b
  simp only at some_; subst some_
  unfold MapsEnergy.usable at h
  split at h
  · rename_i r refused
    simp only [Estimate.unknown.injEq] at h; subst h
    unfold Battery.check at refused
    cases soc <;> cases reserve <;> cases portion <;> simp only at refused <;> (try split at refused) <;>
      (try split at refused) <;> simp_all
    all_goals rw [← refused]; decide
  · simp at h

theorem consumption_missing (i : Input) : "CONSUMPTION_MISSING" ∈ consumptionIssues i ↔ i.consumption.milli = none := by
  unfold consumptionIssues
  obtain ⟨milli, margin⟩ := i.consumption
  cases milli with
  | none => simp [MapsEnergy.segment, Consumption.effective]
  | some n =>
    split
    · rename_i reason h
      have other : reason ≠ "consumption-missing" := by
        unfold MapsEnergy.segment at h
        split at h
        · rename_i r refused
          simp only [Estimate.unknown.injEq] at h; subst h
          unfold Consumption.effective at refused
          simp only at refused
          split at refused <;> (try split at refused) <;> (try split at refused) <;> simp_all
          all_goals rw [← refused]; decide
        · rename_i r refused
          have zero : MapsEnergy.metres (some 0) = .ok 0 := rfl
          rw [zero] at refused; cases refused
        · split at h <;> simp at h
          rw [← h]; decide
      simp [other]
    · simp

theorem capacity_missing (i : Input) : "BATTERY_MISSING" ∈ batteryIssues i ↔ i.battery.capacity = none := by
  unfold batteryIssues
  cases capacity : i.battery.capacity with
  | none => simp [MapsEnergy.usable, Battery.check, capacity]
  | some c =>
    split
    · rename_i reason h; simp [another_reason capacity h]
    · split <;> simp

/-- A plan is refused for its limits exactly when one of them is passed, whatever else is wrong with it: no plan may
state more than five stops, five hundred chargers or two hundred roads. -/
@[rule "B-BR-MAP27-07"]
theorem a_plan_never_passes_its_limits (i : Input) :
    "INVALID_LIMITS" ∉ validate i ↔
      0 ≤ i.stops ∧ i.stops ≤ 5 ∧ 1 ≤ i.candidates ∧ i.candidates ≤ 500 ∧ 1 ≤ i.calls ∧ i.calls ≤ 200 ∧
        1 ≤ i.probes ∧ i.probes ≤ 20 ∧ 1 ≤ i.checks ∧ i.checks ≤ 20 ∧ 1000 ≤ i.radius ∧ i.radius ≤ 100000 := by
  have battery : "INVALID_LIMITS" ∉ batteryIssues i :=
    fun is => (battery_reasons i _ is).elim (by decide) (by decide)
  have consumption : "INVALID_LIMITS" ∉ consumptionIssues i :=
    fun is => (consumption_reasons i _ is).elim (by decide) (by decide)
  have only : "INVALID_LIMITS" ∉ validate i ↔ i.bounded = true := by simp [validate, battery, consumption]
  rw [only]
  simp only [Input.bounded, inside, Bool.and_eq_true, decide_eq_true_eq]
  omega

/-- Each thing that is missing or wrong keeps its own reason, whatever else is wrong, and an input without a reason has
a battery, a consumption, a connector and a target above the reserve. -/
@[rule "B-BR-MAP27-08"]
theorem every_refusal_keeps_its_reason (i : Input) :
    ("INVALID_ROUTE" ∈ validate i ↔ i.points = false) ∧ ("BATTERY_MISSING" ∈ validate i ↔ i.battery.capacity = none) ∧
      ("VEHICLE_CONNECTOR_MISSING" ∈ validate i ↔ i.connector = false) ∧
      ("CONSUMPTION_MISSING" ∈ validate i ↔ i.consumption.milli = none) ∧
      ("INVALID_TARGET_SOC" ∈ validate i ↔ i.target < 0 ∨ 10000 < i.target ∨ ∃ r, i.battery.reserve = some r ∧
        i.target ≤ r) ∧
      (validate i = [] → (∃ u, MapsEnergy.usable i.battery = .known u) ∧
        (∃ w, MapsEnergy.segment (some 0) i.consumption = .known w) ∧
            ∀ r, i.battery.reserve = some r → r < i.target) := by
  have battery (x : String) (h : x ≠ "BATTERY_MISSING") (h' : x ≠ "INVALID_BATTERY") : x ∉ batteryIssues i :=
    fun is => (battery_reasons i x is).elim h h'
  have consumption (x : String) (h : x ≠ "CONSUMPTION_MISSING") (h' : x ≠ "INVALID_CONSUMPTION") : x ∉
      consumptionIssues i :=
    fun is => (consumption_reasons i x is).elim h h'
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · simp [validate, battery "INVALID_ROUTE", consumption "INVALID_ROUTE"]
  · simp [validate, capacity_missing, consumption "BATTERY_MISSING"]
  · simp [validate, battery "VEHICLE_CONNECTOR_MISSING", consumption "VEHICLE_CONNECTOR_MISSING"]
  · simp [validate, consumption_missing, battery "CONSUMPTION_MISSING"]
  · simp only [validate, List.mem_append, battery "INVALID_TARGET_SOC" (by decide) (by decide),
      consumption "INVALID_TARGET_SOC" (by decide) (by decide)]
    cases reserve : i.battery.reserve <;> simp [inside, Input.aboveReserve, reserve] <;> omega
  · intro h
    simp only [validate, List.append_eq_nil_iff] at h
    obtain ⟨⟨⟨⟨⟨_, battery⟩, consumption⟩, _⟩, target⟩, _⟩ := h
    refine ⟨?_, ?_, ?_⟩
    · unfold batteryIssues at battery
      split at battery
      · split at battery <;> simp at battery
      · exact ⟨_, by assumption⟩
    · unfold consumptionIssues at consumption
      split at consumption
      · split at consumption <;> simp at consumption
      · exact ⟨_, by assumption⟩
    · intro r reserve
      cases above : i.aboveReserve
      · simp [above] at target
      · simpa [Input.aboveReserve, reserve] using above

/-! ### Cases for the code -/

def Access.code : Access → String
  | public_ => "PUBLIC" | unknown => "UNKNOWN" | private_ => "PRIVATE"

def Open.code : Open → String
  | open_ => "OPEN" | closed => "CLOSED" | unknown => "UNKNOWN"

def Scope.code : Scope → String
  | site => "SITE" | equipment => "EQUIPMENT" | connector => "CONNECTOR"

def optNat : Option Nat → Json
  | none => Json.null
  | some v => toJson v

/-- Zones of the country, with their minutes from UTC. -/
def zones : List (String × Int) :=
  [("UTC", 0), ("America/Noronha", -120), ("America/Sao_Paulo", -180), ("America/Manaus", -240),
    ("America/Rio_Branco", -300)]

def hoursJson (h : Hours) : Json :=
  match h with
  | .unknown => "UNKNOWN"
  | .closed => "CLOSED"
  | .daily opens closes offset =>
    Json.mkObj [("opens", toJson opens), ("closes", toJson closes),
      ("zone", ((zones.find? (·.2 = offset)).map (·.1)).getD "UTC")]

def hoursCases : Array Json :=
  let one (h : Hours) (minute : Option Nat) :=
    vector (Json.mkObj [("hours", hoursJson h), ("minute", optNat minute)]) (h.statusAt minute).code
  let still := [Hours.unknown, .closed, .daily 480 1080 0].map (one · none)
  let fixed := [Hours.unknown, .closed].map (one · (some 600))
  let windows := [(480, 1080), (1320, 360), (0, 1439), (1439, 0), (600, 600)].flatMap fun (opens, closes) =>
    zones.flatMap fun (_, offset) =>
      ([opens, closes].flatMap fun edge => [1439, 0, 1].map fun step =>
        one (.daily opens closes offset) (some (((edge + step : Nat) - offset).emod 1440).toNat)) ++
        [one (.daily opens closes offset) (some 720)]
  (still ++ fixed ++ windows).toArray

def chargerJson (c : Charger) : List (String × Json) :=
  [("id", toJson c.id), ("site", toJson c.site), ("equipment", toJson c.equipment), ("connector", toJson c.connector),
    ("fits", c.fits), ("direct", c.direct), ("power", optNat c.power), ("access", c.access.code),
    ("hours", hoursJson c.hours), ("tariff", optNat c.tariff), ("dated", c.dated)]

def usual : Charger := { id := 1, site := 1, equipment := 11, connector := 111 }

def eligibilityCases : Array Json :=
  ([true, false].flatMap fun fits => [Access.public_, .unknown, .private_].flatMap fun access =>
    [Hours.unknown, .closed, .daily 480 1080 (-180)].flatMap fun hours =>
      [(none, none, false), (some 50000, some 1890, true), (some 50000, none, true), (none, some 1, false)].flatMap
        fun (power, tariff, dated) => [none, some 659, some 660].map fun minute =>
          let c := { usual with fits, access, hours, power, tariff, dated }
          vector (Json.mkObj [("charger", Json.mkObj (chargerJson c)), ("minute", optNat minute)])
            (toJson ((eligibility c minute).map Issue.code))).toArray

def excludedCases : Array Json :=
  let failures : List Failure :=
    [⟨.site, 1, 11, 111⟩, ⟨.site, 2, 11, 111⟩, ⟨.equipment, 1, 11, 111⟩, ⟨.equipment, 1, 12, 121⟩,
      ⟨.equipment, 2, 21, 211⟩, ⟨.connector, 1, 11, 111⟩, ⟨.connector, 1, 11, 112⟩, ⟨.connector, 2, 21, 211⟩]
  let sets := [] :: (failures.map ([·])) ++ [[⟨.connector, 2, 21, 211⟩, ⟨.equipment, 1, 12, 121⟩]]
  let places := [(1, 11, 111), (1, 12, 121), (2, 21, 211), (3, 31, 311)]
  (sets.flatMap fun set => places.flatMap fun (site, equipment, connector) =>
    [false, true].map fun (alternative : Bool) =>
      let c := { usual with site, equipment, connector }
      vector (Json.mkObj [("charger", Json.mkObj (chargerJson c)), ("alternative", toJson alternative),
        ("failures", Json.arr (set.toArray.map fun f => Json.mkObj [("scope", f.scope.code), ("site", toJson f.site),
          ("equipment", toJson f.equipment), ("connector", toJson f.connector)]))])
        (excluded c set alternative)).toArray

def bestCases : Array Json :=
  let c (id site : Nat) (power : Option Nat) (direct : Bool := false) : Charger :=
      { usual with id, site, power, direct }
  let lists : List (List Charger) :=
    [[], [c 1 1 none], [c 1 1 (some 7000), c 2 1 (some 50000)], [c 2 1 (some 50000), c 1 1 (some 7000)],
      [c 1 1 (some 50000), c 2 1 (some 50000) true], [c 2 1 (some 50000) true, c 1 1 (some 50000)],
      [c 2 1 (some 50000), c 1 1 (some 50000)], [c 1 1 (some 50000), c 2 1 (some 50000)], [c 2 1 none true, c 1 1 none],
      [c 1 2 (some 1), c 2 1 (some 2), c 3 2 (some 3), c 4 3 none, c 5 1 (some 1), c 6 3 none],
      [c 5 3 (some 9), c 4 3 (some 9), c 3 3 (some 9) true, c 2 3 (some 9) true, c 1 1 none],
      [c 1 1 none, c 2 1 (some 1)], [c 2 1 (some 1), c 1 1 none], [c 1 1 none true, c 2 1 (some 1)],
      [c 2 1 (some 1), c 1 1 none true],
      [c 3 1 none, c 2 1 (some 5), c 1 1 none true],
      [c 1 1 none, c 2 2 (some 7), c 3 1 (some 4), c 4 2 none true, c 5 1 (some 6) true]]
  lists.toArray.map fun l =>
    vector (Json.mkObj [("chargers", Json.arr (l.toArray.map fun c => Json.mkObj (chargerJson c)))])
      (toJson ((bestPerSite l).map Charger.id))

def targetCases : Array Json :=
  let one (capacity portion : Option Int) (current target : Int) :=
    vector (Json.mkObj [("capacity", opt capacity), ("portion", opt portion), ("current", toJson current),
        ("target", toJson target)])
      (energyToTarget capacity portion current target).json
  let levels := [-1, 0, 1, 2000, 7999, 8000, 10000, 10001].flatMap fun (current : Int) =>
    [-1, 0, 8000, 8001, 10000, 10001].map fun (target : Int) => one (some 60001) none current target
  let batteries := [none, some 0, some 1, some 1000000000000, some 1000000000001].flatMap fun capacity =>
    [none, some 0, some 1, some 333, some 1000, some 1001].map fun portion => one capacity portion 1999 8000
  (levels ++ batteries).toArray

def costCases : Array Json :=
  ([-1, 0, 1, 999, 1000, 1001, 36120, 1000000].flatMap fun (energy : Int) =>
    [none, some 1, some 999, some 1000, some 1890, some 1000000000].map fun tariff =>
      vector (Json.mkObj [("energy", toJson energy), ("tariff", optNat tariff)])
        (chargeCost energy tariff).json).toArray

def failureCases : Array Json :=
  ([(some 60000, none), (some 60000, some 500), (some 60000, some 1000), (some 1, some 1), (some 18301, some 333),
      (none, some 500)].flatMap fun (capacity, portion) =>
    [0, 2000, 3500, 10000, 10001].flatMap fun (left : Int) => [0, 1, 20000, 60000, 400000].map fun (detour : Int) =>
      vector (Json.mkObj [("capacity", optNat capacity), ("portion", optNat portion), ("left", toJson left),
        ("detour", toJson detour)]) (afterFailure capacity portion left ⟨some 150000, some 100⟩ detour).json).toArray

def reachableCases : Array Json :=
  ([none, some 0, some 1999, some 2000, some 2001].flatMap fun a => [none, some 0, some 2000].map fun r =>
    vector (Json.mkObj [("arrival", opt a), ("reserve", opt r)]) (reachable a r)).toArray

def inputCases : Array Json :=
  let base : Input := {}
  let inputs : List Input :=
    [base, { base with points := false }, { base with connector := false },
      { base with points := false, connector := false, target := 2000, calls := 0 },
      { base with battery := ⟨none, some 8000, some 2000, none⟩ },
      { base with battery := ⟨some 0, some 8000, some 2000, none⟩ },
      { base with battery := ⟨some 60000, none, some 2000, none⟩ },
      { base with battery := ⟨some 60000, some 8000, none, none⟩ },
      { base with battery := ⟨some 60000, some 8000, some 2000, some 1001⟩ },
      { base with battery := ⟨none, some 8000, some 2000, none⟩, consumption := ⟨none, none⟩ },
      { base with consumption := ⟨none, some 0⟩ }, { base with consumption := ⟨some 0, some 0⟩ },
      { base with consumption := ⟨some 150000, some 1001⟩ }] ++
    ([none, some (-1), some 0, some 10000, some 10001].map fun startSoc => { base with startSoc }) ++
    ([-1, 0, 1999, 2000, 2001, 10000, 10001].map fun target => { base with target }) ++
    ([-1, 0, 5, 6].map fun stops => { base with stops }) ++
    ([999, 1000, 100000, 100001].map fun radius => { base with radius }) ++
    ([0, 1, 500, 501].map fun candidates => { base with candidates }) ++
    ([0, 1, 200, 201].map fun calls => { base with calls }) ++
    ([0, 1, 20, 21].map fun probes => { base with probes }) ++ ([0, 1, 20, 21].map fun checks => { base with checks })
  inputs.toArray.map fun i =>
    vector (Json.mkObj ([("points", (i.points : Json)), ("connector", i.connector), ("startSoc", opt i.startSoc),
      ("target", toJson i.target), ("stops", toJson i.stops), ("radius", toJson i.radius),
      ("candidates", toJson i.candidates), ("calls", toJson i.calls), ("probes", toJson i.probes),
          ("checks", toJson i.checks)] ++ i.battery.fields ++
      i.consumption.fields)) (toJson (validate i))

def vectors : List Vectors :=
  [ ⟨"maps/charger-hours", ["B-BR-MAP27-05"], hoursCases⟩,
    ⟨"maps/charger-eligibility", ["B-BR-MAP27-01", "B-BR-MAP27-05"], eligibilityCases⟩,
    ⟨"maps/charger-excluded", ["B-BR-MAP27-04", "B-BR-MAP-11"], excludedCases⟩,
    ⟨"maps/charger-per-site", ["B-BR-MAP27-02"], bestCases⟩,
    ⟨"maps/charge-to-target", ["B-BR-MAP27-03"], targetCases⟩,
    ⟨"maps/charge-cost", ["B-BR-MAP27-06"], costCases⟩,
    ⟨"maps/charge-after-failure", ["B-BR-MAP27-04"], failureCases⟩,
    ⟨"maps/charge-reachable", ["B-BR-MAP27-03", "B-BR-MAP-11"], reachableCases⟩,
    ⟨"maps/plan-input", ["B-BR-MAP27-07", "B-BR-MAP27-08"], inputCases⟩ ]

end Abastevo.MapsPlanner

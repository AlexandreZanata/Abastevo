import Abastevo.Kernel.Contract

/-! Electric cars, the plug of a charger and the reading of an old odometer (`docs/product/ev/README.md`, B-BR-EV-01,
-09 and -10, and `docs/product/driver-suite/odometer-review.md`, B-BR-DRV-03). -/

namespace Abastevo.VehiclesElectric

open Lean

/-! ### What a car of each kind carries (B-BR-EV-01) -/

inductive Kind | ice | bev | phev | hev | mhev
  deriving DecidableEq

namespace Kind
def all : List Kind := [.ice, .bev, .phev, .hev, .mhev]
def code : Kind → String
  | .ice => "ICE" | .bev => "BEV" | .phev => "PHEV" | .hev => "HEV" | .mhev => "MHEV"
def charges (k : Kind) : Bool := k == .bev || k == .phev
end Kind

/-- Which of the four parts a car has a value for. -/
structure Parts where
  tank : Bool
  fuel : Bool
  battery : Bool
  plug : Bool
  deriving DecidableEq

/-- `Vehicle` of the phone, and the same without the plug in `NormalizeVehicle` of the server. -/
def accepted (k : Kind) (p : Parts) : Bool :=
  p.battery == k.charges && (k.charges || !p.plug) &&
    if k = .bev then !p.tank && !p.fuel else p.tank && p.fuel

/-- An electric car is kept without a tank and without a liquid fuel, and a plug-in hybrid with both energies. -/
theorem an_electric_car_needs_no_fuel (p : Parts) :
    (accepted .bev p = true → p.tank = false ∧ p.fuel = false ∧ p.battery = true) ∧
    (accepted .phev p = true → p.tank = true ∧ p.fuel = true ∧ p.battery = true) := by
  rcases p with ⟨t, f, b, g⟩; cases t <;> cases f <;> cases b <;> cases g <;> decide

/-- A car that burns fuel, a hybrid and a mild hybrid never get a plug or a battery to charge. -/
theorem a_hybrid_is_never_offered_a_charger (k : Kind) (p : Parts) (h : k ≠ .bev ∧ k ≠ .phev)
    (a : accepted k p = true) : p.plug = false ∧ p.battery = false := by
  rcases p with ⟨t, f, b, g⟩
  cases k <;> cases t <;> cases f <;> cases b <;> cases g <;> simp_all [accepted, Kind.charges]

/-- The plug may stay unknown. -/
theorem an_unknown_plug_is_kept (k : Kind) (p : Parts) (a : accepted k p = true) :
    accepted k { p with plug := false } = true := by
  rcases p with ⟨t, f, b, g⟩
  cases k <;> cases t <;> cases f <;> cases b <;> cases g <;> simp_all [accepted, Kind.charges]

/-- The rule wants an unknown capability to stay unknown. The battery may not: without a number of Wh no electric car
and no plug-in hybrid can be kept. -/
theorem an_unknown_battery_is_refused (k : Kind) (p : Parts) (h : k.charges = true) (b : p.battery = false) :
    accepted k p = false := by simp [accepted, h, b]

/-! ### The plug of a charger and the car (B-BR-EV-10) -/

inductive Verdict | compatible | unknown | incompatible
  deriving DecidableEq

def Verdict.code : Verdict → String
  | .compatible => "COMPATIBLE" | .unknown => "UNKNOWN" | .incompatible => "INCOMPATIBLE"

/-- Every plug of the closed list; `UNKNOWN` is what a word from a newer source becomes. -/
def plugs : List String :=
  ["CCS2", "TYPE2", "CHADEMO", "NACS", "UNKNOWN", "TYPE1", "CCS1", "GBT_AC", "GBT_DC", "NBR14136", "TESLA_LEGACY"]

def read (known : List String) (word : String) : String := if known.contains word then word else "UNKNOWN"

/-- `ChargingCompatibility.assess`: the plug of the car against the plugs of a place. -/
def assess (car : Option String) (groups : List String) : Verdict :=
  match car with
  | none => .unknown
  | some c =>
    if groups = [] then .unknown
    else if c ∈ groups then .compatible
    else if "UNKNOWN" ∈ groups then .unknown
    else .incompatible

/-- No plug on either side is no answer, never a match and never a refusal. -/
theorem without_evidence_the_answer_is_unknown (car : Option String) (groups : List String)
    (h : car = none ∨ groups = []) : assess car groups = .unknown := by
  rcases h with rfl | rfl
  · rfl
  · cases car <;> rfl

/-- For a car whose plug is known: it fits only when a group has it, and it is refused only when every group has another
known plug. -/
theorem a_plug_is_refused_only_with_evidence (c : String) (groups : List String) :
    (assess (some c) groups = .compatible ↔ c ∈ groups) ∧
    (assess (some c) groups = .incompatible → groups ≠ [] ∧ ∀ g ∈ groups, g ≠ c ∧ g ≠ "UNKNOWN") ∧
    ("UNKNOWN" ∈ groups → c ∉ groups → assess (some c) groups = .unknown) := by
  unfold assess
  by_cases e : groups = []
  · subst e; simp
  · by_cases m : c ∈ groups
    · simp [e, m]
    · by_cases u : "UNKNOWN" ∈ groups
      · simp [e, m, u]
      · simp only [e, m, u, ite_false]
        refine ⟨by simp, fun _ => ⟨by simpa using e, ?_⟩, by simp⟩
        intro g hg; exact ⟨fun h => m (h ▸ hg), fun h => u (h ▸ hg)⟩

/-- The rule never makes an unknown plug better than unknown. The code does: a car whose plug is `UNKNOWN`, which the
form of the car offers, is called compatible with a charger whose plug is also unknown. -/
theorem two_unknown_plugs_are_called_compatible : assess (some "UNKNOWN") ["UNKNOWN"] = .compatible := by decide

/-- The code also refuses without evidence: the same car is called incompatible with every charger of known plugs. -/
theorem an_unknown_plug_of_the_car_is_refused (groups : List String) (some_plug : groups ≠ [])
    (all_known : "UNKNOWN" ∉ groups) : assess (some "UNKNOWN") groups = .incompatible := by
  simp [assess, some_plug, all_known]

/-! ### The filter of the chargers and what the source did not say (B-BR-EV-09) -/

structure Group where
  plug : String
  current : String
  watts : Option Nat

structure Asked where
  plug : Option String
  current : Option String
  access : Option String
  watts : Option Nat

def fits (a : Asked) (g : Group) : Bool :=
  (a.plug.all (g.plug == ·)) && (a.current.all (g.current == ·)) &&
    a.watts.all fun least => g.watts.any (least ≤ ·)

/-- `ChargingCompatibility.matches` for a place whose access the source wrote as `word`. -/
def shown (a : Asked) (word : String) (groups : List Group) : Bool :=
  a.access.all (read ["PUBLIC"] word == ·) &&
    (a.plug.isNone && a.current.isNone && a.watts.isNone || groups.any (fits a))

/-- A place enters the list of public chargers only when its source says so with that word. An empty word, a word of
a newer version and a restriction of any kind do not. -/
@[rule "B-BR-EV-09"]
theorem only_what_the_source_calls_public_is_shown_as_public (a : Asked) (word : String) (groups : List Group)
    (p : a.access = some "PUBLIC") (h : shown a word groups = true) : word = "PUBLIC" := by
  unfold shown at h; rw [p] at h
  simp only [Option.all_some, Bool.and_eq_true, beq_iff_eq] at h
  have := h.1; unfold read at this
  split at this
  · exact this
  · exact absurd this (by decide)

/-- A power that nobody declared never satisfies a least power, and the plug, the current and the power asked for
belong to one and the same group. -/
@[rule "B-BR-EV-09"]
theorem an_undeclared_power_is_not_assumed (a : Asked) (word : String) (groups : List Group) (least : Nat)
    (w : a.watts = some least) (h : shown a word groups = true) :
    ∃ g ∈ groups, (∃ n, g.watts = some n ∧ least ≤ n) ∧ (∀ c, a.plug = some c → g.plug = c) ∧
      ∀ c, a.current = some c → g.current = c := by
  unfold shown at h
  simp only [w, Option.isNone_some, Bool.and_false, Bool.false_or, Bool.and_eq_true, List.any_eq_true] at h
  obtain ⟨_, g, member, ok⟩ := h
  refine ⟨g, member, ?_⟩
  unfold fits at ok
  simp only [w, Option.all_some, Bool.and_eq_true] at ok
  obtain ⟨⟨plug, current⟩, power⟩ := ok
  refine ⟨?_, fun c e => ?_, fun c e => ?_⟩
  · cases k : g.watts with
    | none => rw [k] at power; simp at power
    | some n => rw [k] at power; exact ⟨n, rfl, by simpa using power⟩
  · rw [e] at plug; simpa using plug
  · rw [e] at current; simpa using current

/-! ### The review of an old odometer reading (B-BR-DRV-03) -/

inductive Record | refuel | expense | charge
  deriving DecidableEq

def Record.code : Record → String
  | .refuel => "refuel" | .expense => "expense" | .charge => "charge"

/-- The largest reading in metres that each kind of record holds. -/
def Record.limit : Record → Nat
  | .charge => 1000000000
  | _ => 1000000000000

inductive Choice | metres | kilometres
  deriving DecidableEq

def Choice.code : Choice → String
  | .metres => "AS_METRES" | .kilometres => "AS_KILOMETRES"

/-- `LegacyOdometerReview.preview`: the number that was kept and the metres that it becomes. -/
def review (r : Record) (value : Option Nat) (c : Choice) : Option (Nat × Nat) :=
  value.bind fun v =>
    let metres := if c = .kilometres then 1000 * v else v
    if r.limit < metres then none else some (v, metres)

/-- The number is multiplied only when the owner says that it was in kilometres, whatever its size; the old number
stays beside the new one, and a result above the limit is refused, not cut. -/
@[rule "B-BR-DRV-03"]
theorem a_reading_changes_only_as_its_owner_says (r : Record) (v old new : Nat) (c : Choice)
    (h : review r (some v) c = some (old, new)) :
    old = v ∧ new ≤ r.limit ∧ (c = .metres → new = v) ∧ (c = .kilometres → new = 1000 * v) := by
  cases c <;> simp only [review, Option.bind_some, reduceCtorEq, ite_true, ite_false] at h <;> split at h <;>
    first | contradiction | (simp only [Option.some.injEq, Prod.mk.injEq] at h; obtain ⟨rfl, rfl⟩ := h; simp; omega)

/-! ### Cases -/

def optStr : Option String → Json
  | none => Json.null
  | some s => s

def optNat : Option Nat → Json
  | none => Json.null
  | some n => n

def bools : List Bool := [false, true]

def kindCases : Array Json :=
  (Kind.all.flatMap fun k => bools.flatMap fun (t : Bool) => bools.flatMap fun (f : Bool) =>
    bools.flatMap fun (b : Bool) => bools.map fun (g : Bool) => vector
      (Json.mkObj [("kind", k.code), ("tank", t), ("fuel", f), ("battery", b), ("plug", g)])
      (accepted k (Parts.mk t f b g))).toArray

/-- The server knows no plug, and a car without a tank travels with the capacity zero. -/
def cloudCases : Array Json :=
  (Kind.all.flatMap fun k => bools.flatMap fun (t : Bool) => bools.map fun (b : Bool) =>
    vector (Json.mkObj [("kind", k.code), ("tank", t), ("battery", b)])
      (accepted k ⟨t, k != .bev, b, false⟩)).toArray

def plugCases : Array Json :=
  let one (car : Option String) (groups : List String) := vector
    (Json.mkObj [("car", optStr car), ("groups", Json.arr (groups.map Json.str).toArray)])
    (assess (car.map (read plugs)) (groups.map (read plugs))).code
  let groups : List (List String) := [[], ["CCS2"], ["UNKNOWN"], ["TYPE2", "CCS2"], ["CHADEMO", "UNKNOWN"],
    ["MEGAWATT"], ["ccs2"], ["TYPE2", "TYPE2"], [""], ["NACS", "TYPE1", "CCS1", "GBT_AC", "GBT_DC", "NBR14136"]]
  ((none :: plugs.map some).flatMap fun c => groups.map fun g => one c g).toArray

def groupJson (g : Group) : Json := Json.mkObj [("plug", g.plug), ("current", g.current), ("watts", optNat g.watts)]

def shownCases : Array Json :=
  let one (a : Asked) (word : String) (groups : List Group) := vector
    (Json.mkObj [("plug", optStr a.plug), ("current", optStr a.current), ("access", optStr a.access),
      ("watts", optNat a.watts), ("word", word), ("groups", Json.arr (groups.map groupJson).toArray)])
    (shown a word groups)
  let slow : Group := ⟨"TYPE2", "AC", some 22000⟩
  let quick : Group := ⟨"CCS2", "DC", some 50000⟩
  let silent : Group := ⟨"CCS2", "UNKNOWN", none⟩
  let places : List (List Group) := [[], [slow], [quick], [slow, quick], [silent], [slow, silent]]
  let asked : List Asked := [⟨none, none, none, none⟩, ⟨some "CCS2", none, none, none⟩, ⟨none, some "DC", none, none⟩,
    ⟨some "TYPE2", some "DC", none, none⟩, ⟨none, none, none, some 50000⟩, ⟨none, none, none, some 50001⟩,
    ⟨some "TYPE2", none, none, some 22001⟩, ⟨some "CCS2", some "DC", some "PUBLIC", some 49999⟩]
  let words : List String := ["PUBLIC", "UNKNOWN", "", "public", "PRIVATE", "CUSTOMERS", "MEMBERS_ONLY"]
  let access : List (Option String) := [none, some "PUBLIC", some "UNKNOWN"]
  ((asked.flatMap fun a => places.map fun p => one a "PUBLIC" p) ++
    (access.flatMap fun a => words.flatMap fun w => [[], [slow]].map fun p => one ⟨none, none, a, none⟩ w p) ++
    (words.map fun w => one ⟨some "TYPE2", none, some "PUBLIC", none⟩ w [slow])).toArray

def reviewCases : Array Json :=
  let one (r : Record) (v : Option Nat) (c : Choice) := vector
    (Json.mkObj [("record", r.code), ("value", optNat v), ("choice", c.code)])
    (match review r v c with
      | none => Json.null
      | some (old, new) => Json.mkObj [("original", old), ("metres", new)])
  let values (r : Record) : List (Option Nat) := [none, some 0, some 1, some 999, some 10000, some 85000,
    some (r.limit / 1000), some (r.limit / 1000 + 1), some r.limit]
  ([.refuel, .expense, .charge].flatMap fun r => (values r).flatMap fun v =>
    [.metres, .kilometres].map fun c => one r v c).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/energy-parts", ["B-BR-EV-01"], kindCases⟩,
    ⟨"vehicles/energy-parts-cloud", ["B-BR-EV-01"], cloudCases⟩,
    ⟨"vehicles/charger-plug", ["B-BR-EV-10"], plugCases⟩,
    ⟨"vehicles/charger-filter", ["B-BR-EV-09", "B-BR-EV-10"], shownCases⟩,
    ⟨"vehicles/odometer-review", ["B-BR-DRV-03"], reviewCases⟩ ]

end Abastevo.VehiclesElectric

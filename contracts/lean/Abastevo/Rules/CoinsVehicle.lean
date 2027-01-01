import Abastevo.Kernel.Contract

/-! Vehicles of a driver: slots and consumption (`docs/product/vehicles-and-occurrences.md`,
B-BR-MEX-01 to -03, and `docs/product/premium/financial-method.md`). Money is centavos, distance is metres. -/

namespace Abastevo.CoinsVehicle

open Lean

/-! ### Slots on the server (B-BR-MEX-01, -02) -/

inductive Refusal | invalid | quota | denied
  deriving DecidableEq, Repr

/-- `RequireVehicleRegistration`: may one more vehicle enter an account that holds this many? -/
def register (held : Int) (multiple : Bool) : Option Refusal :=
  if held < 0 then some .invalid
  else if 3 ≤ held then some .quota
  else if 1 ≤ held ∧ multiple = false then some .denied
  else none

/-- Each command comes with the capability of its moment. -/
def garage (held : Int) (commands : List Bool) : Int :=
  commands.foldl (fun n multiple => if register n multiple = none then n + 1 else n) held

theorem one_command (n : Int) (m : Bool) (h : 0 ≤ n) :
    let next := if register n m = none then n + 1 else n
    n ≤ next ∧ (next ≤ 3 ∨ next = n) ∧ (m = false → next ≤ 1 ∨ next = n) := by
  simp only [register]
  cases m <;> repeat' split
  all_goals simp_all
  all_goals omega

/-- However many commands arrive, an account registers three vehicles at most, and one without Premium. A driver who
already had more keeps every one. -/
@[rule "B-BR-MEX-01" "B-BR-MEX-02"]
theorem slots_are_bounded_and_nothing_is_taken (commands : List Bool) (held : Int) (h : 0 ≤ held) :
    held ≤ garage held commands ∧ garage held commands ≤ max held 3 ∧
    ((∀ m ∈ commands, m = false) → garage held commands ≤ max held 1) := by
  induction commands generalizing held with
  | nil => simp [garage]; omega
  | cons m rest ih =>
    have s := one_command held m h
    simp only at s
    have k := ih (if register held m = none then held + 1 else held) (by omega)
    have e : garage held (m :: rest) = garage (if register held m = none then held + 1 else held) rest := rfl
    rw [e]
    refine ⟨by omega, by omega, fun all => ?_⟩
    have a := s.2.2 (all m (by simp))
    have b := k.2.2 (fun x hx => all x (by simp [hx]))
    omega

/-- A free place is never refused: one without Premium and three with it. -/
@[rule "B-BR-MEX-01"]
theorem a_vehicle_enters_exactly_in_a_free_place (held : Int) (multiple : Bool) :
    register held multiple = none ↔ 0 ≤ held ∧ held < (if multiple then 3 else 1) := by
  unfold register; cases multiple <;> repeat' split
  all_goals simp_all
  all_goals omega

/-! ### Slots on the device (B-BR-MEX-01, -02) -/

inductive Authority | none | expired | server | lease | rollback | stale | unknownPolicy
  deriving DecidableEq, Repr

namespace Authority
def all : List Authority := [.none, .expired, .server, .lease, .rollback, .stale, .unknownPolicy]
def code : Authority → String
  | none => "NONE" | expired => "EXPIRED" | server => "SERVER_VERIFIED" | lease => "LOCAL_VALID_LEASE"
  | rollback => "CLOCK_ROLLBACK" | stale => "PROOF_STALE" | unknownPolicy => "UNKNOWN_POLICY"
end Authority

inductive Outcome | accept | premium | capacity | hosted
  deriving DecidableEq, Repr

def Outcome.code : Outcome → String
  | accept => "ACCEPT" | premium => "PREMIUM_REQUIRED" | capacity => "CAPACITY_EXCEEDED"
  | hosted => "HOSTED_AUTHORITY_REQUIRED"

/-- `VehicleAdmissionRule.decide`. -/
def decideNew (hosted : Bool) (authority : Authority) (before new : Nat) : Outcome :=
  if hosted = true ∧ authority ≠ .server then .hosted
  else if new = 0 then .accept
  else if before + new ≤ 1 then .accept
  else if 3 < before + new then .capacity
  else if authority = .server ∨ authority = .lease then .accept
  else .premium

/-- The first vehicle and any correction of what is already there are free on the device, also without a network and
above the limit. One more needs a verified capability, a fourth is never accepted, and a hosted one needs the server. -/
@[rule "B-BR-MEX-01" "B-BR-MEX-02"]
theorem only_one_more_vehicle_needs_a_capability (hosted : Bool) (a : Authority) (before new : Nat) :
    decideNew hosted a before new = .accept ↔ (hosted = true → a = .server) ∧
      (new = 0 ∨ before + new ≤ 1 ∨ (before + new ≤ 3 ∧ (a = .server ∨ a = .lease))) := by
  unfold decideNew; repeat' split
  all_goals simp_all
  all_goals omega

/-- What the device kept of the last answer of the server. -/
structure Lease where
  known : Bool
  mine : Bool
  verified : Int
  paidThrough : Int
  revoked : Bool
  deriving Repr

/-- `VehicleAdmissionRule.resolveLocalAuthority`. -/
def resolve (lease : Option Lease) (now : Int) : Authority :=
  match lease with
  | none => .none
  | some l =>
    if l.known = false then .unknownPolicy
    else if l.mine = false then .none
    else if l.revoked = true then .expired
    else if now < l.verified then .rollback
    else if l.paidThrough ≤ l.verified then .unknownPolicy
    else if min (l.verified + 86400) l.paidThrough ≤ now then .expired
    else .lease

/-- Without a network the capability lasts a day at most, never past the paid time, never for another account. -/
@[rule "B-BR-MEX-01"]
theorem an_offline_capability_is_short_and_owned (lease : Option Lease) (now : Int) (h : resolve lease now = .lease) :
    ∃ l, lease = some l ∧ l.mine = true ∧ l.revoked = false ∧ l.verified ≤ now ∧ now < l.verified + 86400 ∧
      now < l.paidThrough := by
  cases lease with
  | none => simp [resolve] at h
  | some l =>
    simp only [resolve] at h
    repeat (split at h; · contradiction)
    rename_i _ m r a _ e
    exact ⟨l, rfl, by simpa using m, by simpa using r, by omega, by omega, by omega⟩

/-! ### Consumption from full tank to full tank (B-BR-MEX-03) -/

inductive Fuel | ethanol | regular | additived | podium | s500 | s10 | cng
  deriving DecidableEq, Repr

namespace Fuel
def all : List Fuel := [.ethanol, .regular, .additived, .podium, .s500, .s10, .cng]
def code : Fuel → String
  | ethanol => "ETHANOL" | regular => "GASOLINE_REGULAR" | additived => "GASOLINE_ADDITIVED"
  | podium => "GASOLINE_PREMIUM_GRADE" | s500 => "DIESEL_S500" | s10 => "DIESEL_S10" | cng => "CNG"
/-- Natural gas is sold by the cubic metre. -/
def cubic : Fuel → Bool
  | cng => true
  | _ => false
end Fuel

structure Fill where
  milli : Int
  cost : Int
  full : Bool
  fuel : Fuel
  /-- The record is in cubic metres and not in litres. -/
  cubic : Bool
  deriving Repr

structure Interval where
  first : Fill
  fills : List Fill
  distance : Int
  gap : Bool
  reset : Bool
  missing : Bool
  deriving Repr

inductive Unknown
  | bounds | odometer | gap | segment | distance | unit | gas | mixed | anchors
  deriving DecidableEq, Repr

def Unknown.code : Unknown → String
  | bounds => "input-out-of-bounds" | odometer => "odometer-missing" | gap => "declared-fill-gap"
  | segment => "odometer-segment-boundary" | distance => "distance-nonpositive" | unit => "incompatible-unit"
  | gas => "unsupported-gnv-method" | mixed => "unsupported-mixed-method" | anchors => "full-anchors-required"

def money : Int := 1000000000000
def biggest : Int := 9223372036854775807

def Fill.bad (f : Fill) : Bool :=
  decide (f.milli < 0) || decide (1000000000 < f.milli) || decide (f.cost < 0) || decide (money < f.cost)

structure Answer where
  milli : Int
  cost : Int
  distance : Int
  deriving DecidableEq, Repr

def milliOf (l : List Fill) : Int := (l.map Fill.milli).sum
def costOf (l : List Fill) : Int := (l.map Fill.cost).sum

/-- `Interval.Compute`. -/
def compute (i : Interval) : Except Unknown Answer :=
  if i.first.bad = true ∨ i.fills.any Fill.bad = true ∨ i.distance < 0 ∨ money < i.distance then .error .bounds
  else if i.missing = true then .error .odometer
  else if i.gap = true then .error .gap
  else if i.reset = true then .error .segment
  else if i.distance ≤ 0 then .error .distance
  else if i.first.cubic ≠ i.first.fuel.cubic ∨ i.fills.any (fun f => f.cubic != f.fuel.cubic) = true ∨
      i.fills.any (fun f => f.cubic != i.first.cubic) = true then .error .unit
  else if i.first.fuel = .cng then .error .gas
  else if i.fills.any (fun f => decide (f.fuel ≠ i.first.fuel)) = true then .error .mixed
  else if i.first.full = false ∨ i.fills.getLast?.any Fill.full = false then .error .anchors
  else if biggest < milliOf i.fills ∨ biggest < costOf i.fills then .error .bounds
  else if milliOf i.fills ≤ 0 then .error .anchors
  else .ok ⟨milliOf i.fills, costOf i.fills, i.distance⟩

/-- The tank that was full at the start was burned before: its litres and its price never change the answer. -/
@[rule "B-BR-MEX-03"]
theorem the_first_tank_is_never_counted (i : Interval) (milli cost : Int) (a : i.first.bad = false)
    (b : ({ i.first with milli := milli, cost := cost } : Fill).bad = false) :
    compute { i with first := { i.first with milli := milli, cost := cost } } = compute i := by
  unfold compute; simp only [a, b]

theorem only_gas_is_cubic (f : Fuel) (h : f ≠ .cng) : f.cubic = false := by
  cases f <;> first | rfl | contradiction

/-- A measured consumption needs a full tank at both ends, one liquid fuel, and a road without gaps or resets. It
counts every fill in between, the partial ones too. -/
@[rule "B-BR-MEX-03"]
theorem a_measure_needs_two_full_tanks_of_one_liquid (i : Interval) (a : Answer) (h : compute i = .ok a) :
    i.first.full = true ∧ (∃ last, i.fills.getLast? = some last ∧ last.full = true) ∧
    (∀ f ∈ i.fills, f.fuel = i.first.fuel ∧ f.cubic = false) ∧ i.first.fuel ≠ .cng ∧
    i.gap = false ∧ i.reset = false ∧ i.missing = false ∧
    a = ⟨milliOf i.fills, costOf i.fills, i.distance⟩ ∧ 0 < a.milli ∧ 0 < a.distance := by
  unfold compute at h
  repeat (split at h; · contradiction)
  rename_i bounds missing gap reset distance unit gas mixed anchors _ positive
  injection h with h; subst h
  simp only [not_or, Bool.not_eq_false] at anchors
  refine ⟨anchors.1, ?_, ?_, gas, by simpa using gap, by simpa using reset, by simpa using missing, rfl, ?_, ?_⟩
  · cases k : i.fills.getLast? with
    | none => rw [k] at anchors; simp at anchors
    | some l => rw [k] at anchors; exact ⟨l, rfl, by simpa using anchors.2⟩
  · intro f hf
    have same : f.fuel = i.first.fuel := by
      have := mixed
      simp only [List.any_eq_true, decide_eq_true_eq, not_exists, not_and, Decidable.not_not] at this
      exact this f hf
    refine ⟨same, ?_⟩
    simp only [not_or, List.any_eq_true, bne_iff_ne, ne_eq, not_exists, not_and, Decidable.not_not] at unit
    rw [unit.2.1 f hf, same]
    exact only_gas_is_cubic _ gas
  · simp only; omega
  · simp only; omega

/-! ### Cases for the code -/

def registerCases : Array Json :=
  ([-1, 0, 1, 2, 3, 4, 9].flatMap fun (n : Int) => [false, true].map fun m =>
    vector (toJson (n, m)) (match register n m with
      | none => "ok" | some .invalid => "invalid" | some .quota => "quota" | some .denied => "denied")).toArray

def admissionCases : Array Json :=
  ([false, true].flatMap fun (h : Bool) => Authority.all.flatMap fun a => [0, 1, 2, 3, 5].flatMap fun b =>
    [0, 1, 2, 3].map fun n =>
    vector (Json.mkObj [("hosted", h), ("authority", a.code), ("before", toJson b), ("new", toJson n)])
      (decideNew h a b n).code).toArray

def leaseCases : Array Json :=
  let base : Lease := ⟨true, true, 1000, 1000000, false⟩
  let bools := [false, true]
  let kinds := bools.flatMap fun k => bools.flatMap fun m => bools.map fun r =>
    { base with known := k, mine := m, revoked := r }
  let ends := [999, 1000, 1001, 87399, 87400, 87401].map fun p => { base with paidThrough := p }
  let leases := none :: (kinds ++ ends).map some
  (leases.flatMap fun l => [999, 1000, 87399, 87400].map fun (now : Int) =>
    vector (Json.mkObj [("now", toJson now), ("lease", match l with
        | none => Json.null
        | some l => Json.mkObj [("known", l.known), ("mine", l.mine), ("verified", toJson l.verified),
            ("paid_through", toJson l.paidThrough), ("revoked", l.revoked)])]) (resolve l now).code).toArray

/-- A fraction in its lowest terms, as the code writes it. -/
def ratio (n d : Int) : String :=
  let g := Int.gcd n d
  if d ≤ 0 then "" else if d / g = 1 then toString (n / g) else s!"{n / g}/{d / g}"

def Fill.json (f : Fill) : Json := Json.mkObj [("milli", toJson f.milli), ("cost", toJson f.cost), ("full", f.full),
  ("fuel", f.fuel.code), ("unit", if f.cubic then "M3" else "L")]

def answerJson (r : Except Unknown Answer) : Json :=
  match r with
  | .error u => toJson [u.code, "", ""]
  | .ok a => toJson ["", ratio a.distance a.milli, ratio (a.cost * 1000) a.distance]

def intervalJson (i : Interval) : Json := Json.mkObj [("first", i.first.json),
  ("fills", toJson (i.fills.map Fill.json)),
  ("distance", toJson i.distance), ("gap", i.gap), ("reset", i.reset), ("missing", i.missing)]

def tank (milli cost : Int) (full : Bool) : Fill := ⟨milli, cost, full, .ethanol, false⟩

def intervals : List Interval :=
  let base : Interval := ⟨tank 50000 30000 true, [tank 20000 12000 false, tank 20000 12400 true], 400000, false, false,
    false⟩
  let bools := [false, true]
  let flags := bools.flatMap fun g => bools.flatMap fun r => bools.map fun m =>
    { base with gap := g, reset := r, missing := m }
  let roads := [-1, 0, 1, money, money + 1].map fun d => { base with distance := d }
  let anchors := [{ base with first := tank 50000 30000 false }, { base with fills := [] },
    { base with fills := [tank 20000 12000 true, tank 1 1 false] }, { base with fills := [tank 0 0 true] },
    { base with fills := [tank 40000 24000 true] }]
  let amounts := [-1, 0, 1, 1000000000, 1000000001].flatMap fun q => [{ base with first := tank q 10 true },
    { base with fills := [tank q 10 false, tank 7000 4200 true] }]
  let prices := [-1, 0, money, money + 1].flatMap fun c => [{ base with first := tank 9 c true },
    { base with fills := [tank 9000 c true] }]
  let fuels := Fuel.all.flatMap fun a => [Fuel.ethanol, .s10, .cng].map fun b =>
    { base with first := ⟨50000, 1, true, a, a.cubic⟩, fills := [⟨9000, 5000, true, b, b.cubic⟩] }
  let units := Fuel.all.flatMap fun a => bools.flatMap fun x => bools.map fun y =>
    { base with first := ⟨50000, 1, true, a, x⟩, fills := [⟨9000, 5000, true, a, y⟩] }
  flags ++ roads ++ anchors ++ amounts ++ prices ++ fuels ++ units

def computeCases : Array Json := (intervals.map fun i => vector (intervalJson i) (answerJson (compute i))).toArray

def vectors : List Vectors :=
  [ ⟨"coins/vehicle-registration", ["B-BR-MEX-01", "B-BR-MEX-02"], registerCases⟩,
    ⟨"coins/vehicle-admission", ["B-BR-MEX-01", "B-BR-MEX-02"], admissionCases⟩,
    ⟨"coins/vehicle-lease", ["B-BR-MEX-01"], leaseCases⟩,
    ⟨"coins/consumption", ["B-BR-MEX-03"], computeCases⟩ ]

end Abastevo.CoinsVehicle

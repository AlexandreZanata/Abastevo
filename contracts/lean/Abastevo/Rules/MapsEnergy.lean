import Abastevo.Kernel.Contract

/-! Energy of an electric trip on the phone (`docs/product/ev/energy-model.md`, B-BR-MAP26-01 to 06). Capacity and
energy are Wh, charge and reserve are basis points of the capacity, consumption is milli-Wh/km and distance is metres.
A number that is missing stays missing: it is never read as zero. -/

namespace Abastevo.MapsEnergy

open Lean (Json toJson)

/-- `EnergyEstimate`. -/
inductive Estimate
  | known (value : Nat)
  | unknown (reason : String)
  deriving DecidableEq, Repr

def maxEnergy : Nat := 1000000000000
def maxDistance : Nat := 1000000000000
def maxConsumption : Nat := 1000000000

/-- `BatteryInput`. -/
structure Battery where
  capacity : Option Int
  soc : Option Int
  reserve : Option Int
  portion : Option Int := none

/-- The four numbers after the checks. A car without a declared share uses the whole battery. -/
structure Checked where
  capacity : Nat
  soc : Nat
  reserve : Nat
  portion : Nat

def Battery.check (b : Battery) : Except String Checked :=
  match b.capacity, b.soc, b.reserve with
  | none, _, _ => .error "capacity-missing"
  | some _, none, _ => .error "soc-missing"
  | some _, some _, none => .error "reserve-missing"
  | some c, some s, some r =>
    if c < 1 ∨ maxEnergy < c ∨ s < 0 ∨ 10000 < s ∨ r < 0 ∨ 10000 < r then .error "input-out-of-range"
    else match b.portion with
      | none => .ok ⟨c.toNat, s.toNat, r.toNat, 1000⟩
      | some p => if p < 1 ∨ 1000 < p then .error "input-out-of-range" else .ok ⟨c.toNat, s.toNat, r.toNat, p.toNat⟩

/-- `usableEnergyWh`. Nat subtraction: at or below the reserve nothing is left. -/
def usable (b : Battery) : Estimate :=
  match b.check with
  | .error reason => .unknown reason
  | .ok k => .known (k.capacity * (k.soc - k.reserve) * k.portion / 10000000)

/-- `ConsumptionInput`. -/
structure Consumption where
  milli : Option Int
  margin : Option Int := some 0

/-- Consumption with its margin, in thousandths of a milli-Wh/km. -/
def Consumption.effective (c : Consumption) : Except String Nat :=
  match c.milli with
  | none => .error "consumption-missing"
  | some milli =>
    if milli ≤ 0 then .error "consumption-nonpositive"
    else if maxConsumption < milli then .error "input-out-of-range"
    else if c.margin.getD 0 < 0 ∨ 1000 < c.margin.getD 0 then .error "margin-invalid"
    else .ok (milli.toNat * (1000 + (c.margin.getD 0).toNat))

def metres (d : Option Int) : Except String Nat :=
  match d with
  | none => .error "distance-missing"
  | some d => if d < 0 then .error "negative-input" else if maxDistance < d then .error "input-out-of-range"
      else .ok d.toNat

def up (n k : Nat) : Nat := (n + k - 1) / k

/-- `segmentEnergyWh`. -/
def segment (d : Option Int) (c : Consumption) : Estimate :=
  match c.effective, metres d with
  | .error reason, _ => .unknown reason
  | .ok _, .error reason => .unknown reason
  | .ok e, .ok m => if maxEnergy < up (m * e) 1000000000 then .unknown "out-of-bounds"
      else .known (up (m * e) 1000000000)

/-- `reachableDistanceMetres`. -/
def reach (b : Battery) (c : Consumption) : Estimate :=
  match usable b, c.effective with
  | .unknown reason, _ => .unknown reason
  | .known _, .error reason => .unknown reason
  | .known u, .ok e => if maxDistance < u * 1000000000 / e then .unknown "out-of-bounds"
      else .known (u * 1000000000 / e)

/-- `arrivalSocBp`. -/
def arrival (capacity soc d : Option Int) (c : Consumption) : Estimate :=
  match capacity, soc, c.effective, d with
  | none, _, _, _ => .unknown "capacity-missing"
  | some _, none, _, _ => .unknown "soc-missing"
  | some _, some _, .error reason, _ => .unknown reason
  | some _, some _, .ok _, none => .unknown "distance-missing"
  | some cap, some s, .ok e, some d =>
    if cap < 1 ∨ maxEnergy < cap ∨ s < 0 ∨ 10000 < s then .unknown "input-out-of-range"
    else match metres (some d) with
      | .error reason => .unknown reason
      | .ok m =>
        if cap.toNat * s.toNat < up (m * e) 1000000000 * 10000 then .unknown "energy-exceeds-battery"
        else .known ((cap.toNat * s.toNat - up (m * e) 1000000000 * 10000) / cap.toNat)

/-- `minimumChargeSeconds`. -/
def chargeSeconds (energy power : Option Int) : Estimate :=
  match energy, power with
  | none, _ => .unknown "energy-missing"
  | some _, none => .unknown "power-missing"
  | some e, some p =>
    if e < 0 then .unknown "negative-input"
    else if p ≤ 0 then .unknown "power-nonpositive"
    else if maxEnergy < e then .unknown "input-out-of-range"
    else .known (e.toNat * 3600 / p.toNat)

/-- `CalibrationSession`. -/
structure Session where
  energy : Int
  distance : Int

def Session.valid (s : Session) : Bool :=
  decide (0 < s.energy ∧ 0 < s.distance ∧ s.energy ≤ maxEnergy ∧ s.distance ≤ maxDistance)

def total (of : Session → Int) (sessions : List Session) : Nat := (sessions.map fun s => (of s).toNat).sum

/-- `calibrateConsumptionMilli`. -/
def calibrate (sessions : List Session) : Estimate :=
  if sessions = [] then .unknown "calibration-insufficient"
  else if !sessions.all Session.valid then .unknown "session-invalid"
  else if total Session.distance sessions < 20000 then .unknown "calibration-insufficient"
  else
    let milli := up (total Session.energy sessions * 1000000) (total Session.distance sessions)
    if maxConsumption < milli then .unknown "out-of-bounds" else .known milli

/-! ### What the arithmetic guarantees -/

theorem energy_limit : maxEnergy = 1000000000000 := rfl
theorem distance_limit : maxDistance = 1000000000000 := rfl

/-- A distance inside the limit is read as it is. -/
theorem metres_of_nat (n : Nat) (inside : n ≤ maxDistance) : metres (some (n : Int)) = .ok n := by
  have : ¬((n : Int) < 0) := by omega
  have : ¬((maxDistance : Int) < (n : Int)) := by omega
  simp [metres, *]

theorem segment_of_nat {c : Consumption} {e n : Nat} (he : c.effective = .ok e) (inside : n ≤ maxDistance)
    (small : up (n * e) 1000000000 ≤ maxEnergy) : segment (some (n : Int)) c = .known (up (n * e) 1000000000) := by
  have : ¬maxEnergy < up (n * e) 1000000000 := by omega
  simp [segment, he, metres_of_nat n inside, this]

theorem up_covers (n k : Nat) (h : 0 < k) : n ≤ up n k * k := by
  have := Nat.div_add_mod (n + k - 1) k
  have := Nat.mod_lt (n + k - 1) h
  unfold up; rw [Nat.mul_comm]; omega

theorem up_is_tight (n k v : Nat) (h : 0 < k) (enough : n ≤ v * k) : up n k ≤ v := by
  unfold up
  apply Nat.le_of_lt_succ
  rw [Nat.div_lt_iff_lt_mul h, Nat.succ_mul]; omega

theorem up_mono {n m : Nat} (k : Nat) (h : n ≤ m) : up n k ≤ up m k := Nat.div_le_div_right (by omega)

theorem checked {b : Battery} {k : Checked} (h : b.check = .ok k) :
    b.capacity = some (k.capacity : Int) ∧ b.soc = some (k.soc : Int) ∧ b.reserve = some (k.reserve : Int) ∧
      (b.portion = none ∧ k.portion = 1000 ∨ b.portion = some (k.portion : Int)) ∧
      0 < k.capacity ∧ k.capacity ≤ maxEnergy ∧ k.soc ≤ 10000 ∧ k.reserve ≤ 10000 ∧ 0 < k.portion ∧
          k.portion ≤ 1000 := by
  obtain ⟨capacity, soc, reserve, portion⟩ := b
  cases capacity <;> cases soc <;> cases reserve <;> simp only [Battery.check] at h
  all_goals try exact absurd h (by simp)
  split at h
  · simp at h
  · rename_i c s r inside
    simp only [maxEnergy] at inside
    cases portion with
    | none => simp only [Except.ok.injEq] at h; subst h; simp [maxEnergy]; omega
    | some p =>
      simp only at h
      split at h
      · simp at h
      · simp only [Except.ok.injEq] at h; subst h; simp [maxEnergy]; omega

theorem usable_known {b : Battery} {u : Nat} (h : usable b = .known u) :
    ∃ k, b.check = .ok k ∧ u = k.capacity * (k.soc - k.reserve) * k.portion / 10000000 := by
  unfold usable at h
  split at h
  · simp at h
  · rename_i k ok; exact ⟨k, ok, by simpa using h.symm⟩

theorem effective_known {c : Consumption} {e : Nat} (h : c.effective = .ok e) :
    ∃ milli margin : Nat, c.milli = some (milli : Int) ∧ c.margin.getD 0 = (margin : Int) ∧ 0 < milli ∧
      milli ≤ maxConsumption ∧ margin ≤ 1000 ∧ e = milli * (1000 + margin) := by
  unfold Consumption.effective at h
  split at h
  · simp at h
  · rename_i milli present
    split at h
    · simp at h
    · split at h
      · simp at h
      · split at h
        · simp at h
        · simp only [maxConsumption] at *
          refine ⟨milli.toNat, (c.margin.getD 0).toNat, by rw [present]; congr 1; omega, by omega, by omega, by omega,
            by omega, by simpa using h.symm⟩

theorem effective_positive {c : Consumption} {e : Nat} (h : c.effective = .ok e) : 0 < e := by
  obtain ⟨milli, margin, _, _, positive, _, _, rfl⟩ := effective_known h
  exact Nat.mul_pos positive (by omega)

theorem metres_known {d : Option Int} {m : Nat} (h : metres d = .ok m) : d = some (m : Int) ∧ m ≤ maxDistance := by
  unfold metres at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · simp only [Except.ok.injEq] at h; simp only [maxDistance] at *; subst h; constructor
        · congr 1; omega
        · omega

theorem segment_known {d : Option Int} {c : Consumption} {w : Nat} (h : segment d c = .known w) :
    ∃ e m, c.effective = .ok e ∧ metres d = .ok m ∧ w = up (m * e) 1000000000 ∧ w ≤ maxEnergy := by
  unfold segment at h
  split at h
  · simp at h
  · simp at h
  · rename_i e m he hm
    split at h
    · simp at h
    · simp only [Estimate.known.injEq] at h; exact ⟨e, m, he, hm, h.symm, by omega⟩

/-- The usable energy is the part above the reserve and nothing else: with the reserve it is never more than what the
battery holds, and at or below the reserve it is zero, not negative. A plug-in hybrid counts only its declared share.
Nothing else is taken away: less than one Wh is lost in the rounding. -/
@[rule "B-BR-MAP26-02" "B-BR-MAP-11"]
theorem the_reserve_is_never_spent (b : Battery) (u : Nat) (h : usable b = .known u) :
    ∃ c s r p : Nat, b.capacity = some (c : Int) ∧ b.soc = some (s : Int) ∧ b.reserve = some (r : Int) ∧
      b.portion.getD 1000 = (p : Int) ∧ (s ≤ r → u = 0) ∧ (r ≤ s → u * 10000 + c * r ≤ c * s) ∧
      u * 10000000 ≤ c * (s - r) * p ∧ c * (s - r) * p < (u + 1) * 10000000 := by
  obtain ⟨k, ok, rfl⟩ := usable_known h
  obtain ⟨c, s, r, p, _, _, _, _, _, small⟩ := checked ok
  have floor := Nat.div_mul_le_self (k.capacity * (k.soc - k.reserve) * k.portion) 10000000
  have share : k.capacity * (k.soc - k.reserve) * k.portion ≤ k.capacity * (k.soc - k.reserve) * 1000 :=
    Nat.mul_le_mul_left _ small
  refine ⟨_, _, _, k.portion, c, s, r, ?_, ?_, ?_, floor, ?_⟩
  · rcases p with ⟨none_, whole⟩ | some_
    · rw [none_, whole]; rfl
    · rw [some_]; rfl
  · intro below; rw [Nat.sub_eq_zero_of_le below]; simp only [Nat.mul_zero, Nat.zero_mul, Nat.zero_div]
  · intro above
    have whole : k.capacity * k.soc = k.capacity * (k.soc - k.reserve) + k.capacity * k.reserve := by
      rw [← Nat.mul_add, Nat.sub_add_cancel above]
    rw [whole]
    apply Nat.add_le_add_right
    refine Nat.le_of_mul_le_mul_right (Nat.le_trans ?_ share) (by decide : 0 < 1000)
    rw [Nat.mul_assoc]; exact floor
  · exact Nat.lt_mul_of_div_lt (Nat.lt_succ_self _) (by omega)

/-- Rounding is always against the driver: the energy of a road is never below the exact one, and it is above it by less
than one Wh. -/
@[rule "B-BR-MAP26-01"]
theorem the_energy_of_a_road_is_rounded_up (d : Option Int) (c : Consumption) (w : Nat) (h : segment d c = .known w) :
    ∃ e m : Nat, c.effective = .ok e ∧ d = some (m : Int) ∧ m * e ≤ w * 1000000000 ∧
      w * 1000000000 < m * e + 1000000000 := by
  obtain ⟨e, m, he, hm, rfl, _⟩ := segment_known h
  refine ⟨e, m, he, (metres_known hm).1, up_covers _ _ (by omega), ?_⟩
  have := Nat.div_mul_le_self (m * e + 1000000000 - 1) 1000000000
  unfold up; omega

/-- The road that the battery is said to cover costs no more than the usable energy, so nobody is sent on a road that
the reserve would have to pay, and one metre more would cost more than it. -/
@[rule "B-BR-MAP26-01" "B-BR-MAP26-03"]
theorem the_reach_is_paid_without_the_reserve (b : Battery) (c : Consumption) (m : Nat) (h : reach b c = .known m) :
    ∃ u, usable b = .known u ∧ (∃ w, segment (some (m : Int)) c = .known w ∧ w ≤ u) ∧
      ∀ w, segment (some ((m + 1 : Nat) : Int)) c = .known w → u < w := by
  unfold reach at h
  split at h
  · simp at h
  · simp at h
  · rename_i u e hu he
    split at h
    · simp at h
    · rename_i near
      simp only [Estimate.known.injEq] at h
      have positive := effective_positive he
      have bounded : u ≤ maxEnergy := by
        obtain ⟨k, ok, rfl⟩ := usable_known hu
        obtain ⟨_, _, _, _, _, most, full, _, _, small⟩ := checked ok
        apply Nat.le_trans (Nat.div_le_div_right
          (Nat.mul_le_mul (Nat.mul_le_mul_left _ (show k.soc - k.reserve ≤ 10000 by omega)) small))
        omega
      have covered : up (m * e) 1000000000 ≤ u := by
        apply up_is_tight _ _ _ (by omega); rw [← h]; exact Nat.div_mul_le_self _ _
      have limit := distance_limit
      have limit' := energy_limit
      refine ⟨u, hu, ⟨up (m * e) 1000000000, segment_of_nat he (by omega) (by omega), covered⟩, ?_⟩
      · intro w hw
        obtain ⟨e', m', he', hm', rfl, _⟩ := segment_known hw
        rw [he] at he'; simp only [Except.ok.injEq] at he'; subst he'
        have := (metres_known hm').1
        have : m' = m + 1 := by simp only [Option.some.injEq] at this; omega
        subst this
        have enough := up_covers ((m + 1) * e) 1000000000 (by omega)
        have beyond : u * 1000000000 < (m + 1) * e := by
          rw [← Nat.div_lt_iff_lt_mul positive]; omega
        apply Nat.lt_of_mul_lt_mul_right (a := 1000000000); omega

theorem arrival_known {capacity soc d : Option Int} {c : Consumption} {a : Nat}
    (h : arrival capacity soc d c = .known a) :
    ∃ cap s m e : Nat, capacity = some (cap : Int) ∧ soc = some (s : Int) ∧ d = some (m : Int) ∧ c.effective = .ok e ∧
      0 < cap ∧ cap ≤ maxEnergy ∧ s ≤ 10000 ∧ m ≤ maxDistance ∧ up (m * e) 1000000000 * 10000 ≤ cap * s ∧
      a = (cap * s - up (m * e) 1000000000 * 10000) / cap := by
  unfold arrival at h
  split at h
  · simp at h
  · simp at h
  · simp at h
  · simp at h
  · rename_i cap s e d he
    split at h
    · simp at h
    · rename_i inside
      split at h
      · simp at h
      · rename_i m hm
        split at h
        · simp at h
        · rename_i enough
          simp only [Estimate.known.injEq] at h
          have ⟨same, far⟩ := metres_known hm
          simp only [maxEnergy] at *
          exact ⟨cap.toNat, s.toNat, m, e, by congr 1; omega, by congr 1; omega, same, he, by omega, by omega, by omega,
            far, by omega, h.symm⟩

/-- The charge at the end of a road is never above the exact one, so never above the charge at its start, and it is less
than one basis point below it. A larger margin never gives a better arrival. -/
@[rule "B-BR-MAP26-01" "B-BR-MAP26-03"]
theorem the_arrival_is_never_flattered (capacity soc d : Option Int) (milli : Option Int) (margin more : Nat)
    (a a' : Nat) (is : arrival capacity soc d ⟨milli, some (margin : Int)⟩ = .known a) (le : margin ≤ more)
    (worse : arrival capacity soc d ⟨milli, some (more : Int)⟩ = .known a') :
    a' ≤ a ∧ ∃ cap s : Nat, capacity = some (cap : Int) ∧ soc = some (s : Int) ∧ a ≤ s ∧
      ∃ w, segment d ⟨milli, some (margin : Int)⟩ = .known w ∧ a * cap + w * 10000 ≤ cap * s ∧
        cap * s < (a + 1) * cap + w * 10000 := by
  obtain ⟨cap, s, m, e, rfl, rfl, rfl, he, positive, most, full, far, paid, rfl⟩ := arrival_known is
  obtain ⟨cap', s', m', e', hc, hs, hm, he', _, _, _, _, _, rfl⟩ := arrival_known worse
  have : cap' = cap := by simp only [Option.some.injEq] at hc; omega
  have : s' = s := by simp only [Option.some.injEq] at hs; omega
  have : m' = m := by simp only [Option.some.injEq] at hm; omega
  subst cap' s' m'
  obtain ⟨n, k, hn, hk, _, _, _, rfl⟩ := effective_known he
  obtain ⟨n', k', hn', hk', _, _, _, rfl⟩ := effective_known he'
  simp only [Option.getD_some] at hk hk'
  have : n' = n := by simp only at hn hn'; rw [hn] at hn'; simp only [Option.some.injEq] at hn'; omega
  subst n'
  have dearer : up (m * (n * (1000 + k))) 1000000000 ≤ up (m * (n * (1000 + k'))) 1000000000 :=
    up_mono _ (Nat.mul_le_mul_left _ (Nat.mul_le_mul_left _ (by omega)))
  have floor := Nat.div_mul_le_self (cap * s - up (m * (n * (1000 + k))) 1000000000 * 10000) cap
  have next : cap * s - up (m * (n * (1000 + k))) 1000000000 * 10000 <
      ((cap * s - up (m * (n * (1000 + k))) 1000000000 * 10000) / cap + 1) * cap :=
    Nat.lt_mul_of_div_lt (Nat.lt_succ_self _) positive
  refine ⟨Nat.div_le_div_right (by omega), cap, s, rfl, rfl, ?_, up (m * (n * (1000 + k))) 1000000000, ?_, by omega,
    by omega⟩
  · have same := Nat.mul_div_cancel_left s positive
    exact Nat.le_trans (Nat.div_le_div_right (Nat.sub_le _ _)) (Nat.le_of_eq same)
  · have inside : up (m * (n * (1000 + k))) 1000000000 ≤ maxEnergy := by
      have : cap * s ≤ maxEnergy * 10000 := Nat.mul_le_mul most full
      omega
    exact segment_of_nat he far inside

/-- A road that costs no more than the usable energy ends with the reserve still in the battery. -/
@[rule "B-BR-MAP26-03" "B-BR-MAP-11"]
theorem a_paid_road_ends_with_the_reserve (cap s r : Int) (d : Option Int) (c : Consumption) (u w : Nat)
    (has : usable ⟨some cap, some s, some r, none⟩ = .known u) (costs : segment d c = .known w) (paid : w ≤ u)
    (charged : r ≤ s) : ∃ a : Nat, arrival (some cap) (some s) d c = .known a ∧ r ≤ a := by
  obtain ⟨k, ok, rfl⟩ := usable_known has
  obtain ⟨hc, hs, hr, hp, positive, most, full, _, _, _⟩ := checked ok
  obtain ⟨e, m, he, hm, rfl, _⟩ := segment_known costs
  have whole : k.portion = 1000 := by rcases hp with ⟨_, whole⟩ | other; exact whole; simp at other
  simp only [Option.some.injEq] at hc hs hr
  have ⟨same, far⟩ := metres_known hm
  subst same
  rw [whole] at paid
  have floor := Nat.div_mul_le_self (k.capacity * (k.soc - k.reserve) * 1000) 10000000
  have split : k.capacity * k.soc = k.capacity * (k.soc - k.reserve) + k.capacity * k.reserve := by
    rw [← Nat.mul_add]; congr 1; omega
  refine ⟨(k.capacity * k.soc - up (m * e) 1000000000 * 10000) / k.capacity, ?_, ?_⟩
  · have limit := energy_limit
    have inside : ¬((k.capacity : Int) < 1 ∨ (maxEnergy : Int) < k.capacity ∨ (k.soc : Int) < 0 ∨ 10000 < (k.soc :
        Int)) := by
      omega
    have enough : ¬k.capacity * k.soc < up (m * e) 1000000000 * 10000 := by omega
    subst hc hs
    simp only [arrival, he, hm, Int.toNat_natCast, ite_eq_right inside, ite_eq_right enough]
  · rw [hr]; apply Int.ofNat_le.mpr
    rw [Nat.le_div_iff_mul_le positive, Nat.mul_comm]; omega

/-- No real charge ends before the stated time: the charger may deliver less than its declared power, never more. The
limit is not a safe zero either: at the declared power the charge ends inside the next second. -/
@[rule "B-BR-MAP26-05"]
theorem no_charge_ends_before_the_stated_time (energy power t : Nat)
    (h : chargeSeconds (some (energy : Int)) (some (power : Int)) = .known t) :
    (∀ delivered seconds, delivered ≤ power → energy * 3600 ≤ delivered * seconds → t ≤ seconds) ∧
      energy * 3600 < (t + 1) * power := by
  simp only [chargeSeconds] at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · split at h
      · simp at h
      · simp only [Int.toNat_natCast, Estimate.known.injEq] at h
        subst h
        refine ⟨fun delivered seconds weaker done => ?_, Nat.lt_mul_of_div_lt (Nat.lt_succ_self _) (by omega)⟩
        apply Nat.div_le_of_le_mul
        exact Nat.le_trans done (Nat.mul_le_mul_right _ weaker)

theorem total_perm (of : Session → Int) {a b : List Session} (p : a.Perm b) : total of a = total of b :=
  (p.map fun s => (of s).toNat).sum_nat

/-- The consumption is the whole energy over the whole distance: the order of the sessions does not matter and one
session told in two parts gives the same number, which an average of ratios would not. -/
@[rule "B-BR-MAP26-04"]
theorem the_calibration_adds_before_it_divides (sessions : List Session) :
    (∀ other, sessions.Perm other → calibrate other = calibrate sessions) ∧
      ∀ e₁ e₂ d₁ d₂ : Int, 0 < e₁ → 0 < e₂ → 0 < d₁ → 0 < d₂ → e₁ + e₂ ≤ maxEnergy → d₁ + d₂ ≤ maxDistance →
        calibrate (⟨e₁, d₁⟩ :: ⟨e₂, d₂⟩ :: sessions) = calibrate (⟨e₁ + e₂, d₁ + d₂⟩ :: sessions) := by
  constructor
  · intro other p
    have empty : (other = []) = (sessions = []) := propext ⟨fun h => by subst h; exact p.eq_nil,
      fun h => by subst h; exact p.symm.eq_nil⟩
    have valid : other.all Session.valid = sessions.all Session.valid := p.symm.all_eq
    simp only [calibrate, empty, valid, ← total_perm _ p]
  · intro e₁ e₂ d₁ d₂ pe₁ pe₂ pd₁ pd₂ me md
    have energy : total Session.energy (⟨e₁, d₁⟩ :: ⟨e₂, d₂⟩ :: sessions) = total Session.energy (⟨e₁ + e₂,
        d₁ + d₂⟩ :: sessions) := by
      simp only [total, List.map_cons, List.sum_cons]; omega
    have distance : total Session.distance (⟨e₁, d₁⟩ :: ⟨e₂, d₂⟩ :: sessions) =
        total Session.distance (⟨e₁ + e₂, d₁ + d₂⟩ :: sessions) := by
      simp only [total, List.map_cons, List.sum_cons]; omega
    have valid : (⟨e₁, d₁⟩ :: ⟨e₂, d₂⟩ :: sessions).all Session.valid = (⟨e₁ + e₂,
        d₁ + d₂⟩ :: sessions).all Session.valid := by
      have first : Session.valid ⟨e₁, d₁⟩ = true := by simp only [Session.valid, decide_eq_true_eq]; omega
      have second : Session.valid ⟨e₂, d₂⟩ = true := by simp only [Session.valid, decide_eq_true_eq]; omega
      have both : Session.valid ⟨e₁ + e₂, d₁ + d₂⟩ = true := by simp only [Session.valid, decide_eq_true_eq]; omega
      simp [first, second, both]
    simp only [calibrate, energy, distance, valid, List.cons_ne_nil, ite_false]

/-- A calibration needs twenty kilometres of finished sessions, all of them sound. It never states less than was used,
and above it by less than one thousandth of a Wh for each kilometre. -/
@[rule "B-BR-MAP26-04"]
theorem a_calibration_needs_twenty_kilometres (sessions : List Session) (milli : Nat) (h : calibrate sessions = .known
    milli) :
    20000 ≤ total Session.distance sessions ∧ (∀ s ∈ sessions, 0 < s.energy ∧ 0 < s.distance) ∧
      total Session.energy sessions * 1000000 ≤ milli * total Session.distance sessions ∧
      milli * total Session.distance sessions <
        total Session.energy sessions * 1000000 + total Session.distance sessions := by
  unfold calibrate at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · rename_i sound
      split at h
      · simp at h
      · rename_i far
        simp only at h
        split at h
        · simp at h
        · simp only [Estimate.known.injEq] at h; subst h
          have tight := Nat.div_mul_le_self
            (total Session.energy sessions * 1000000 + total Session.distance sessions - 1)
            (total Session.distance sessions)
          refine ⟨by omega, ?_, up_covers _ _ (by omega), by unfold up; omega⟩
          intro s inside
          have all : sessions.all Session.valid = true := by simpa using sound
          have := List.all_eq_true.mp all s inside
          simp only [Session.valid, decide_eq_true_eq] at this
          exact ⟨this.1, this.2.1⟩

/-- A number needs every input, each one inside its range. Whatever is missing or impossible gives a reason instead. -/
@[rule "B-BR-MAP26-06"]
theorem a_number_needs_every_input (b : Battery) (d energy power : Option Int) (c : Consumption) (x y z t : Nat) :
    (usable b = .known x → ∃ cap s r : Int, b.capacity = some cap ∧ b.soc = some s ∧ b.reserve = some r ∧
      1 ≤ cap ∧ cap ≤ maxEnergy ∧ 0 ≤ s ∧ s ≤ 10000 ∧ 0 ≤ r ∧ r ≤ 10000) ∧
    (segment d c = .known y → ∃ far milli : Int, d = some far ∧ c.milli = some milli ∧ 0 ≤ far ∧ far ≤ maxDistance ∧
      0 < milli ∧ milli ≤ maxConsumption ∧ y ≤ maxEnergy) ∧
    (reach b c = .known z → z ≤ maxDistance ∧ (∃ u, usable b = .known u) ∧ ∃ milli : Int, c.milli = some milli ∧
        0 < milli) ∧
    (chargeSeconds energy power = .known t → ∃ e p : Int, energy = some e ∧ power = some p ∧ 0 ≤ e ∧ 0 < p) := by
  refine ⟨fun h => ?_, fun h => ?_, fun h => ?_, fun h => ?_⟩
  · obtain ⟨k, ok, _⟩ := usable_known h
    obtain ⟨hc, hs, hr, _, _, _, _, _, _, _⟩ := checked ok
    exact ⟨_, _, _, hc, hs, hr, by omega, by omega, by omega, by omega, by omega, by omega⟩
  · obtain ⟨e, m, he, hm, _, most⟩ := segment_known h
    obtain ⟨milli, _, hn, _, positive, small, _, _⟩ := effective_known he
    have ⟨same, far⟩ := metres_known hm
    exact ⟨_, _, same, hn, by omega, by omega, by omega, by omega, most⟩
  · unfold reach at h
    split at h
    · simp at h
    · simp at h
    · rename_i u e hu he
      split at h
      · simp at h
      · simp only [Estimate.known.injEq] at h
        obtain ⟨milli, _, hn, _, positive, _, _, _⟩ := effective_known he
        exact ⟨by omega, ⟨u, hu⟩, _, hn, by omega⟩
  · unfold chargeSeconds at h
    split at h
    · simp at h
    · simp at h
    · rename_i e p
      split at h
      · simp at h
      · split at h
        · simp at h
        · exact ⟨e, p, rfl, rfl, by omega, by omega⟩

/-! ### Cases for the code -/

def opt : Option Int → Json
  | none => Json.null
  | some v => toJson v

def Estimate.json : Estimate → Json
  | .known v => Json.mkObj [("known", toJson v)]
  | .unknown reason => Json.mkObj [("unknown", reason)]

def Battery.fields (b : Battery) : List (String × Json) :=
  [("capacity", opt b.capacity), ("soc", opt b.soc), ("reserve", opt b.reserve), ("portion", opt b.portion)]

def Consumption.fields (c : Consumption) : List (String × Json) := [("milli", opt c.milli), ("margin", opt c.margin)]

def usableCases : Array Json :=
  let whole := [none, some 0, some 1, some 60000, some 1000000000000, some 1000000000001].flatMap fun c =>
    [none, some (-1), some 0, some 1999, some 2000, some 2001, some 10000, some 10001].map fun s =>
      (⟨c, s, some 2000, none⟩ : Battery)
  let reserves := [none, some (-1), some 0, some 9999, some 10000, some 10001].map fun r =>
    (⟨some 45300, some 9999, r, none⟩ : Battery)
  let hybrids := [some (-1), some 0, some 1, some 333, some 999, some 1000, some 1001].flatMap fun p =>
    [(18301, 7777, 1500), (18301, 1500, 1500), (3, 10000, 0)].map fun (c, s, r) => (⟨some c, some s, some r,
      p⟩ : Battery)
  (whole ++ reserves ++ hybrids).toArray.map fun b => vector (Json.mkObj b.fields) (usable b).json

def consumptions : List Consumption :=
  [⟨none, some 0⟩, ⟨some (-1), some 0⟩, ⟨some 0, some 0⟩, ⟨some 1, some 0⟩, ⟨some 150000, none⟩, ⟨some 150000, some 0⟩,
    ⟨some 150001, some 99⟩, ⟨some 150000, some 1000⟩, ⟨some 150000, some 1001⟩, ⟨some 150000, some (-1)⟩,
    ⟨some 1000000000, some 0⟩, ⟨some 1000000001, some 0⟩]

def segmentCases : Array Json :=
  (consumptions.flatMap fun c =>
    [none, some (-1), some 0, some 1, some 6666, some 6667, some 100000, some 1000000000, some 1000000001,
      some 1000000000000, some 1000000000001].map fun d =>
      vector (Json.mkObj (("distance", opt d) :: c.fields)) (segment d c).json).toArray

def reachCases : Array Json :=
  (consumptions.flatMap fun c =>
    [⟨some 60000, some 8000, some 2000, none⟩, ⟨some 60000, some 2000, some 2000, none⟩,
      ⟨some 45301, some 10000, some 1, some 500⟩, ⟨none, some 8000, some 2000, none⟩,
      ⟨some 1000000, some 10000, some 0, none⟩, ⟨some 1000001, some 10000, some 0, none⟩,
      ⟨some 1000000000000, some 10000, some 0, none⟩].map fun (b : Battery) =>
      vector (Json.mkObj (b.fields ++ c.fields)) (reach b c).json).toArray

def arrivalCases : Array Json :=
  let one (capacity soc d : Option Int) (c : Consumption) :=
    vector (Json.mkObj ([("capacity", opt capacity), ("soc", opt soc), ("distance", opt d)] ++ c.fields))
      (arrival capacity soc d c).json
  let usual : Consumption := ⟨some 150000, some 0⟩
  let inputs := [none, some 0, some 1, some 60000, some 1000000000001].flatMap fun c =>
    [none, some (-1), some 0, some 8000, some 10000, some 10001].flatMap fun s =>
      [none, some (-1), some 0, some 1, some 1000000000001].map fun d => one c s d usual
  let roads := [319999, 320000, 320001, 240000, 1, 6667].map fun d => one (some 60000) (some 8000) (some d) usual
  let margins := consumptions.map fun c => one (some 60000) (some 8000) (some 100000) c
  (inputs ++ roads ++ margins).toArray

def chargeCases : Array Json :=
  ([none, some (-1), some 0, some 1, some 27001, some 1000000000000, some 1000000000001].flatMap fun e =>
    [none, some (-1), some 0, some 1, some 7400, some 50000, some 97203601].map fun p =>
      vector (Json.mkObj [("energy", opt e), ("power", opt p)]) (chargeSeconds e p).json).toArray

def calibrationCases : Array Json :=
  let runs : List (List (Int × Int)) :=
    [[], [(3000, 20000)], [(3000, 19999)], [(3000, 20001)], [(1500, 10000), (1500, 10000)], [(1500, 10000),
      (1500, 9999)],
      [(1000, 10000), (9000, 30000)], [(9000, 30000), (1000, 10000)], [(10000, 40000)], [(1, 20000)], [(7, 21001)],
      [(3000, 20000), (0, 5)], [(3000, 20000), (5, 0)], [(3000, 20000), (-1, 5)], [(3000, 20000), (5, -1)],
      [(1000000000000, 1000000000000)], [(1000000000001, 1000000000000)], [(1000000000, 1000000000001)],
      [(20000000, 20000)], [(20000001, 20000)], [(1000000000000, 1000000000000), (1000000000000, 1000000000000)]]
  runs.toArray.map fun run =>
    vector (Json.mkObj [("sessions", Json.arr (run.toArray.map fun (e, d) =>
      Json.mkObj [("energy", toJson e), ("distance", toJson d)]))])
      (calibrate (run.map fun (e, d) => ⟨e, d⟩)).json

def vectors : List Vectors :=
  [ ⟨"maps/ev-usable", ["B-BR-MAP26-02", "B-BR-MAP26-06", "B-BR-MAP-11"], usableCases⟩,
    ⟨"maps/ev-segment", ["B-BR-MAP26-01", "B-BR-MAP26-03", "B-BR-MAP26-06"], segmentCases⟩,
    ⟨"maps/ev-reach", ["B-BR-MAP26-01", "B-BR-MAP26-03", "B-BR-MAP26-06"], reachCases⟩,
    ⟨"maps/ev-arrival", ["B-BR-MAP26-01", "B-BR-MAP26-03", "B-BR-MAP-11"], arrivalCases⟩,
    ⟨"maps/ev-charge-time", ["B-BR-MAP26-05", "B-BR-MAP26-06"], chargeCases⟩,
    ⟨"maps/ev-calibration", ["B-BR-MAP26-04"], calibrationCases⟩ ]

end Abastevo.MapsEnergy

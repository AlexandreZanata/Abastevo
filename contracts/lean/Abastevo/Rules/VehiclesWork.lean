import Abastevo.Kernel.Contract

/-! The money, time and distance of a driver's work (`docs/product/driver-suite/README.md`). Money is centavos,
distance is metres and time is seconds. An amount is 0 to R$ 10 billion; a result can be negative. -/

namespace Abastevo.VehiclesWork

open Lean

def maxAmount : Int := 1000000000000
def amountOk (v : Int) : Bool := decide (0 ≤ v ∧ v ≤ maxAmount)
def inBounds (v : Int) : Bool := decide (-maxAmount ≤ v ∧ v ≤ maxAmount)
def bounded (v : Int) : Option Int := if inBounds v then some v else none

theorem bounded_eq {v r : Int} (h : bounded v = some r) : r = v := by
  unfold bounded at h; split at h <;> simp_all

/-! ### What was earned (B-BR-DRV-04 and -05) -/

structure Slip where
  basis : String
  gross : Option Int := none
  fees : Option Int := none
  tips : Option Int := none
  bonus : Option Int := none
  refund : Option Int := none
  net : Option Int := none
  deriving Repr

/-- `Earnings.Earned`. -/
def Slip.earned (s : Slip) : Option Int :=
  if s.basis = "INCLUSIVE_NET" then
    match s.net, s.gross, s.fees, s.tips, s.bonus, s.refund with
    | some n, none, none, none, none, none => if amountOk n then some n else none
    | _, _, _, _, _, _ => none
  else if s.basis = "DETAILED" then
    match s.net, s.gross, s.fees, s.tips, s.bonus, s.refund with
    | none, some g, some f, some t, some b, some r =>
      if amountOk g && amountOk f && amountOk t && amountOk b && amountOk r then bounded (g - f + t + b - r) else none
    | _, _, _, _, _, _ => none
  else none

/-- A net summary already has its tips and bonuses: with one of them typed beside it there is no answer, so none is
added twice, and the net value says nothing about the gross one. -/
@[rule "B-BR-DRV-04" "B-BR-DRV-05"]
theorem a_net_summary_adds_nothing (s : Slip) (v : Int) (h : s.basis = "INCLUSIVE_NET") (k : s.earned = some v) :
    s.net = some v ∧ s.gross = none ∧ s.fees = none ∧ s.tips = none ∧ s.bonus = none ∧ s.refund = none := by
  obtain ⟨b, g, f, t, bo, r, n⟩ := s
  simp only at h; subst h
  cases n <;> cases g <;> cases f <;> cases t <;> cases bo <;> cases r <;> simp_all [Slip.earned]

/-- A detailed one needs every part, and each part counts once with its own sign. -/
@[rule "B-BR-DRV-04"]
theorem a_detailed_slip_counts_each_part_once (s : Slip) (v : Int) (h : s.basis = "DETAILED") (k : s.earned = some v) :
    s.net = none ∧ ∃ g f t b r, s.gross = some g ∧ s.fees = some f ∧ s.tips = some t ∧ s.bonus = some b ∧
      s.refund = some r ∧ v = g - f + t + b - r := by
  obtain ⟨b, g, f, t, bo, r, n⟩ := s
  simp only at h; subst h
  cases n <;> cases g <;> cases f <;> cases t <;> cases bo <;> cases r <;> simp [Slip.earned] at k ⊢
  exact bounded_eq k.2

/-! ### Earned and received are two views (B-BR-DRV-04 and -12) -/

structure Cash where
  id : String
  kind : String := "PAYOUT"
  account : String := "BANK"
  amount : Int
  deriving Repr

def Cash.ok (c : Cash) : Bool :=
  c.id != "" && amountOk c.amount && ["PAYOUT", "WALLET_TRANSFER", "CASH_RECEIPT"].contains c.kind &&
    ["BANK", "CASH", "WALLET"].contains c.account

def received (cash : List Cash) (account : String) : Int :=
  ((cash.filter (·.account == account)).map (·.amount)).sum

structure Seen where
  earned : Int
  bank : Int
  cash : Int
  wallet : Int
  deriving DecidableEq, Repr

/-- `Views`. -/
def views (earned : List Int) (cash : List Cash) : Option Seen :=
  if earned.all inBounds && inBounds earned.sum && cash.all Cash.ok && decide (cash.map (·.id)).Nodup &&
      ["BANK", "CASH", "WALLET"].all fun a => decide (received cash a ≤ maxAmount) then
    some ⟨earned.sum, received cash "BANK", received cash "CASH", received cash "WALLET"⟩
  else none

/-- A payout, a transfer between accounts or money received in hand never becomes a second earning. -/
@[rule "B-BR-DRV-04" "B-BR-DRV-12"]
theorem received_money_is_never_a_new_earning (earned : List Int) (cash more : List Cash) (a b : Seen)
    (h : views earned cash = some a) (k : views earned more = some b) :
    a.earned = earned.sum ∧ b.earned = a.earned := by
  unfold views at h k; split at h <;> split at k <;> simp_all
  rw [← h, ← k]; simp

/-! ### The result of a window (B-BR-DRV-12 and -14) -/

structure Cost where
  id : String
  amount : Int
  /-- The cost belongs to exactly the window of the report. -/
  here : Bool := true
  deriving Repr

structure Outcome where
  recorded : Option Int
  modeled : Option Int
  missing : String
  deriving DecidableEq, Repr

def total (costs : List Cost) : Int := (costs.map (·.amount)).sum

def costsOk (costs others : List Cost) : Bool :=
  costs.all (fun c => c.id != "" && amountOk c.amount && c.here) && decide ((others ++ costs).map (·.id)).Nodup

/-- `Result`; nothing is an input that is refused. -/
def result (earned : Int) (sameWindow complete : Bool) (costs : List Cost) (estimates : Option (List Cost)) :
    Option Outcome :=
  if !inBounds earned then none
  else if !sameWindow then some ⟨none, none, "unmatched-period-window"⟩
  else if !complete then some ⟨none, none, "cost-coverage-incomplete"⟩
  else if !costsOk costs [] then none
  else match bounded (earned - total costs), estimates with
    | none, _ => none
    | some r, none => some ⟨some r, none, "model-assumptions-missing"⟩
    | some r, some e =>
      if !costsOk e costs then none else (bounded (r - total e)).map fun m => ⟨some r, some m, ""⟩

/-- There is a recorded result only for a complete and matched window, and it is what was earned less each recorded
cost. The estimates never enter it: with any other scenario it is the same. -/
@[rule "B-BR-DRV-12" "B-BR-DRV-14"]
theorem the_recorded_result_has_no_estimate (earned r : Int) (sameWindow complete : Bool) (costs : List Cost)
    (estimates : Option (List Cost)) (o : Outcome) (h : result earned sameWindow complete costs estimates = some o)
    (k : o.recorded = some r) :
    sameWindow = true ∧ complete = true ∧ r = earned - total costs ∧
      result earned sameWindow complete costs none = some ⟨some r, none, "model-assumptions-missing"⟩ := by
  unfold result at h ⊢
  split at h; · contradiction
  rename_i a
  split at h; · simp at h; subst h; simp at k
  rename_i b
  split at h; · simp at h; subst h; simp at k
  rename_i c
  split at h; · contradiction
  rename_i d
  rw [ite_eq_right a, ite_eq_right b, ite_eq_right c, ite_eq_right d]
  cases e : bounded (earned - total costs) with
  | none => simp [e] at h
  | some v =>
    have : r = v := by
      cases estimates with
      | none => simp [e] at h; subst h; simpa using k.symm
      | some es =>
        simp only [e] at h; split at h; · contradiction
        simp only [Option.map_eq_some_iff] at h; obtain ⟨m, _, rfl⟩ := h; simpa using k.symm
    subst this
    exact ⟨by simpa using b, by simpa using c, bounded_eq e, rfl⟩

/-- The modeled result is always beside a recorded one, and lower than it by exactly the estimates. -/
@[rule "B-BR-DRV-14"]
theorem the_modeled_result_is_the_recorded_less_the_estimates (earned m : Int) (sameWindow complete : Bool)
    (costs : List Cost) (estimates : Option (List Cost)) (o : Outcome)
    (h : result earned sameWindow complete costs estimates = some o) (k : o.modeled = some m) :
    ∃ r e, o.recorded = some r ∧ estimates = some e ∧ m = r - total e := by
  unfold result at h
  split at h; · contradiction
  split at h; · simp at h; subst h; simp at k
  split at h; · simp at h; subst h; simp at k
  split at h; · contradiction
  cases e : bounded (earned - total costs) with
  | none => simp [e] at h
  | some v =>
    cases estimates with
    | none => simp [e] at h; subst h; simp at k
    | some es =>
      simp only [e] at h; split at h; · contradiction
      simp only [Option.map_eq_some_iff] at h; obtain ⟨n, near, rfl⟩ := h
      simp only [Option.some.injEq] at k; subst k
      exact ⟨v, es, rfl, rfl, bounded_eq near⟩

/-! ### A reserve and the expense that replaced it (B-BR-DRV-14) -/

structure Reserve where
  id : String
  amount : Option Int
  deriving Repr

structure Reconciled where
  additional : Option Int
  actual : Int
  missing : String
  deriving DecidableEq, Repr

def standing (reserves : List Reserve) (links : List (String × String)) : List Reserve :=
  reserves.filter fun r => !(links.map (·.1)).contains r.id

/-- `ReconcileReserves`, for one window. A link names a reserve and the expense that took its place. -/
def reconcile (reserves : List Reserve) (actual : List Cost) (links : List (String × String)) : Option Reconciled :=
  if !(decide ((reserves.map (·.id)) ++ actual.map (·.id)).Nodup && reserves.all (·.amount.all amountOk) &&
      actual.all (amountOk ·.amount) && inBounds (total actual) && decide (links.map (·.1)).Nodup &&
      decide (links.map (·.2)).Nodup &&
      links.all fun l => (reserves.map (·.id)).contains l.1 && (actual.map (·.id)).contains l.2) then none
  else if (standing reserves links).any (·.amount.isNone) then some ⟨none, total actual, "model-assumptions-missing"⟩
  else (bounded ((standing reserves links).map (·.amount.getD 0)).sum).map fun v => ⟨some v, total actual, ""⟩

/-- Once the expense is there, the reserve that it replaced counts for nothing: with any other value of it the answer
is the same, so the two are never both subtracted. -/
@[rule "B-BR-DRV-14"]
theorem a_replaced_reserve_is_not_subtracted_too (reserves : List Reserve) (links : List (String × String))
    (other : Reserve → Option Int) :
    standing (reserves.map fun r => if (links.map (·.1)).contains r.id then { r with amount := other r } else r) links =
      standing reserves links := by
  unfold standing
  induction reserves with
  | nil => rfl
  | cons r rs ih =>
    rw [List.map_cons, List.filter_cons, List.filter_cons, ih]
    by_cases h : (links.map (·.1)).contains r.id = true <;> simp only [h, ite_true] <;> simp_all

/-! ### Sharing one cost (B-BR-DRV-13) -/

structure Part where
  id : String
  weight : Nat
  deriving Repr

/-- The part, its whole centavos and what is left over of the division. -/
structure Share where
  id : String
  whole : Nat
  rest : Nat
  deriving Repr

def weights (ps : List Part) : Nat := (ps.map (·.weight)).sum
def share (source all : Nat) (p : Part) : Share := ⟨p.id, source * p.weight / all, source * p.weight % all⟩

/-- The largest rest first; the name decides between equal ones, so the answer never depends on the order. -/
def ahead (a b : Share) : Bool := decide (b.rest < a.rest ∨ a.rest = b.rest ∧ a.id ≤ b.id)

def shares (source : Nat) (ps : List Part) : List Share := (ps.map (share source (weights ps))).mergeSort ahead
def spare (source : Nat) (ps : List Part) : Nat := source - ((shares source ps).map (·.whole)).sum

/-- `Allocate`, for weights that are not all zero. -/
def allocate (source : Nat) (ps : List Part) : List (String × Nat) :=
  ((shares source ps).take (spare source ps)).map (fun s => (s.id, s.whole + 1)) ++
    ((shares source ps).drop (spare source ps)).map fun s => (s.id, s.whole)

theorem perm_sum {a b : List Nat} (h : a.Perm b) : a.sum = b.sum := by
  induction h with
  | nil => rfl
  | cons x _ ih => simp [ih]
  | swap x y l => simp; omega
  | trans _ _ a b => exact a.trans b

theorem whole_and_rest (source all : Nat) (ps : List Part) :
    all * ((ps.map (share source all)).map (·.whole)).sum + ((ps.map (share source all)).map (·.rest)).sum =
      source * weights ps := by
  induction ps with
  | nil => simp [weights]
  | cons p ps ih =>
    have := Nat.div_add_mod (source * p.weight) all
    simp only [weights, share, List.map_cons, List.sum_cons, Nat.mul_add] at ih ⊢; omega

theorem rests_are_small (source all : Nat) (h : 0 < all) (ps : List Part) :
    ((ps.map (share source all)).map (·.rest)).sum ≤ all * ps.length := by
  induction ps with
  | nil => simp
  | cons p ps ih =>
    have := Nat.mod_lt (source * p.weight) h
    simp only [share, List.map_cons, List.sum_cons, List.length_cons, Nat.mul_add, Nat.mul_one] at ih ⊢; omega

theorem one_more_each (l : List Share) : (l.map fun s => s.whole + 1).sum = (l.map (·.whole)).sum + l.length := by
  induction l with
  | nil => rfl
  | cons s l ih => simp [ih]; omega

/-- The parts always add up to the source: no centavo is lost and none is created. -/
@[rule "B-BR-DRV-13"]
theorem the_parts_add_up_to_the_cost (source : Nat) (ps : List Part) (h : 0 < weights ps) :
    ((allocate source ps).map (·.2)).sum = source := by
  have order : (shares source ps).Perm (ps.map (share source (weights ps))) := List.mergeSort_perm _ _
  have wholes := perm_sum (order.map (·.whole))
  have both := whole_and_rest source (weights ps) ps
  have small := rests_are_small source (weights ps) h ps
  have size : (shares source ps).length = ps.length := by rw [order.length_eq, List.length_map]
  rw [← wholes, Nat.mul_comm source] at both
  generalize hw : ((shares source ps).map (·.whole)).sum = whole at both
  have fits : whole ≤ source := Nat.le_of_mul_le_mul_left (by omega) h
  have few : source - whole ≤ ps.length := by
    apply Nat.le_of_mul_le_mul_left _ h
    rw [Nat.mul_sub]; omega
  have cut : ((shares source ps).take (source - whole)).length = source - whole := by
    rw [List.length_take, size]; omega
  have joined : (((shares source ps).take (source - whole)).map (·.whole)).sum +
      (((shares source ps).drop (source - whole)).map (·.whole)).sum = whole := by
    rw [← List.sum_append_nat, ← List.map_append, List.take_append_drop, hw]
  have sp : spare source ps = source - whole := by unfold spare; rw [hw]
  unfold allocate
  rw [sp, List.map_append, List.sum_append_nat, List.map_map, List.map_map]
  have := one_more_each ((shares source ps).take (source - whole))
  show (((shares source ps).take (source - whole)).map fun s => s.whole + 1).sum +
    (((shares source ps).drop (source - whole)).map (·.whole)).sum = source
  omega

/-- Nobody gets more than one centavo away from the exact share. -/
@[rule "B-BR-DRV-13"]
theorem each_part_is_within_one_centavo (source : Nat) (ps : List Part) (h : 0 < weights ps) (one : String × Nat)
    (k : one ∈ allocate source ps) :
    ∃ p ∈ ps, p.id = one.1 ∧ weights ps * one.2 ≤ source * p.weight + weights ps ∧
      source * p.weight < weights ps * one.2 + weights ps := by
  have from_share (s : Share) (hs : s ∈ shares source ps) (extra : Nat) (he : extra ≤ 1)
      (e : one = (s.id, s.whole + extra)) : ∃ p ∈ ps, p.id = one.1 ∧
        weights ps * one.2 ≤ source * p.weight + weights ps ∧ source * p.weight < weights ps * one.2 + weights ps := by
    have := (List.mergeSort_perm _ _).mem_iff.1 hs
    obtain ⟨p, hp, rfl⟩ := List.mem_map.1 this
    refine ⟨p, hp, by rw [e]; rfl, ?_⟩
    have a := Nat.div_add_mod (source * p.weight) (weights ps)
    have b := Nat.mod_lt (source * p.weight) h
    rw [e]; simp only [share, Nat.mul_add]
    have : extra = 0 ∨ extra = 1 := by omega
    rcases this with rfl | rfl <;> simp <;> omega
  rcases List.mem_append.1 k with m | m
  · obtain ⟨s, hs, e⟩ := List.mem_map.1 m
    exact from_share s (List.mem_of_mem_take hs) 1 (by omega) e.symm
  · obtain ⟨s, hs, e⟩ := List.mem_map.1 m
    exact from_share s (List.mem_of_mem_drop hs) 0 (by omega) e.symm

/-! ### Earned per km and per hour (B-BR-DRV-15) -/

/-- One window: what it earned, its distance and its time. -/
structure Window where
  amount : Int
  metres : Nat
  seconds : Nat
  deriving DecidableEq, Repr

def join (ws : List Window) : Window :=
  ⟨(ws.map (·.amount)).sum, (ws.map (·.metres)).sum, (ws.map (·.seconds)).sum⟩

/-- An exact fraction; nothing when there is nothing to divide by. -/
def per (scale : Nat) (amount : Int) (by_ : Nat) : Option (Int × Nat) :=
  if by_ = 0 then none else some (amount * scale, by_)

/-- `WeightedRatios`: per km and per hour. -/
def weighted (ws : List Window) : Option (Int × Nat) × Option (Int × Nat) :=
  (per 1000 (join ws).amount (join ws).metres, per 3600 (join ws).amount (join ws).seconds)

/-- The sums come first: two groups of windows give the same as one window for each group. The average of the ratios of
the windows would not. -/
@[rule "B-BR-DRV-15"]
theorem the_ratio_is_of_the_sums (a b : List Window) : weighted (a ++ b) = weighted [join a, join b] := by
  have : join (a ++ b) = join [join a, join b] := by
    simp only [join, List.map_append, List.sum_append_nat, List.sum_append_int, List.map_cons, List.map_nil,
      List.sum_cons, List.sum_nil, Nat.add_zero, Int.add_zero]
  unfold weighted; rw [this]

/-- Without distance there is nothing per km and without time nothing per hour; one of them never stands for the
other. -/
@[rule "B-BR-DRV-15"]
theorem no_distance_means_no_value_per_km (ws : List Window) :
    ((weighted ws).1 = none ↔ (join ws).metres = 0) ∧ ((weighted ws).2 = none ↔ (join ws).seconds = 0) := by
  simp only [weighted, per]; constructor <;> split <;> simp_all

/-- `DriverDayEarnings.centavosPerKm`: half away from zero, once. -/
def dayPerKm (net : Option Int) (metres : Option Int) : Option Int :=
  match net, metres with
  | some n, some m =>
    if m ≤ 0 then none
    else some (if 0 ≤ n then (2 * (n * 1000) + m) / (2 * m) else -((2 * (-n * 1000) + m) / (2 * m)))
  | _, _ => none

/-- The day has a value only with earnings and with a positive distance, and it is at most half a centavo away from the
exact one. -/
@[rule "B-BR-DRV-15"]
theorem the_day_value_is_rounded_once (net metres : Option Int) (v : Int) (h : dayPerKm net metres = some v) :
    ∃ n m, net = some n ∧ metres = some m ∧ 0 < m ∧ 2 * (m * v) ≤ 2 * (n * 1000) + m ∧
      2 * (n * 1000) ≤ 2 * (m * v) + m := by
  cases net <;> cases metres <;> simp only [dayPerKm] at h <;> try contradiction
  rename_i n m
  split at h; · contradiction
  rename_i positive
  refine ⟨n, m, rfl, rfl, by omega, ?_⟩
  have near (x : Int) : 2 * (m * ((2 * x + m) / (2 * m))) ≤ 2 * x + m ∧
      2 * x ≤ 2 * (m * ((2 * x + m) / (2 * m))) + m := by
    have a := Int.mul_ediv_add_emod (2 * x + m) (2 * m)
    have b := Int.emod_nonneg (2 * x + m) (show 2 * m ≠ 0 by omega)
    have c := Int.emod_lt_of_pos (2 * x + m) (show 0 < 2 * m by omega)
    rw [Int.mul_assoc] at a; omega
  simp only [Option.some.injEq] at h; subst h
  split
  · exact near _
  · have := near (-n * 1000)
    rw [Int.mul_neg]; omega

/-! ### One distance for each window (B-BR-DRV-08) -/

structure Observation where
  id : String
  basis : String
  metres : Option Int
  complete : Bool := true
  gap : Bool := false
  here : Bool := true
  deriving Repr

inductive Distance | refused | unknown (reason : String) | known (metres : Int)
  deriving DecidableEq, Repr

def measured : List String := ["ODOMETER", "GPS_ESTIMATE", "PAID_REPORTED", "MANUAL_TRIP"]

/-- `SelectDistance`. An observation that is refused before one of another window decides, in the order of the list. -/
def scan (seen : List String) : List Observation → Option Distance
  | [] => none
  | o :: os =>
    if o.id = "" ∨ o.id ∈ seen ∨ o.metres.any (!amountOk ·) then some .refused
    else if o.here = false then some (.unknown "unmatched-period-window")
    else scan (o.id :: seen) os

def select (basis : String) (os : List Observation) : Distance :=
  if basis = "ROUTE_PREDICTION" then .unknown "prediction-not-measured"
  else if basis ∉ measured then .refused
  else match scan [] os with
    | some stop => stop
    | none => match os.filter (·.basis == basis) with
      | [o] => match o.gap, o.complete, o.metres with
        | false, true, some m => .known m
        | _, _, _ => .unknown "distance-coverage-incomplete"
      | _ => .unknown "distance-source-ambiguous-or-missing"

/-- A known distance is the one of a single observation of the chosen kind, whole and without a gap. Two sources are
never added and a predicted route is never a measured distance. -/
@[rule "B-BR-DRV-08"]
theorem a_distance_comes_from_one_source (basis : String) (os : List Observation) (m : Int)
    (h : select basis os = .known m) :
    basis ≠ "ROUTE_PREDICTION" ∧ ∃ o, os.filter (·.basis == basis) = [o] ∧ o.metres = some m ∧ o.complete = true ∧
      o.gap = false := by
  have stop (seen : List String) (l : List Observation) : scan seen l ≠ some (.known m) := by
    induction l generalizing seen with
    | nil => simp [scan]
    | cons o l ih =>
      unfold scan; split; · simp
      split; · simp
      exact ih _
  unfold select at h
  split at h; · contradiction
  rename_i predicted
  split at h; · contradiction
  split at h
  · rename_i s e; exact absurd (h ▸ e) (stop [] os)
  · split at h
    · rename_i o one
      split at h
      · rename_i g c e
        simp only [Distance.known.injEq] at h; subst h
        exact ⟨predicted, o, one, e, c, g⟩
      · contradiction
    · contradiction

/-- `PartitionDistance`: the empty metres and the paid part of the work, in percent, as a fraction. -/
structure Partition where
  empty : Option Int
  paidOf : Option (Int × Int)
  missing : String
  deriving DecidableEq, Repr

def partition (all : Int) (work paid personal : Option Int) (complete : Bool) : Option Partition :=
  if !(amountOk all && [work, paid, personal].all fun v => v.all fun n => amountOk n && decide (n ≤ all)) then none
  else if work.any (fun w => paid.any fun p => decide (w < p)) then none
  else match complete, work, paid, personal with
    | true, some w, some p, some q =>
      if w + q ≠ all then none
      else if w = 0 then some ⟨some (w - p), none, "work-distance-nonpositive"⟩
      else some ⟨some (w - p), some (p * 100, w), ""⟩
    | _, _, _, _ => some ⟨none, none, "distance-classification-incomplete"⟩

/-- Paid, empty and personal metres are told only when each was classified, and then they are the whole distance. -/
@[rule "B-BR-DRV-08"]
theorem the_partition_is_the_whole_distance (all e : Int) (work paid personal : Option Int) (complete : Bool)
    (p : Partition) (h : partition all work paid personal complete = some p) (k : p.empty = some e) :
    complete = true ∧ ∃ a b, paid = some a ∧ personal = some b ∧ a + e + b = all ∧ 0 ≤ e := by
  unfold partition at h
  split at h; · contradiction
  split at h; · contradiction
  rename_i order
  split at h
  · rename_i w a b _
    split at h; · contradiction
    rename_i whole
    have : e = w - a := by split at h <;> simp at h <;> subst h <;> simpa using k.symm
    simp at order
    exact ⟨rfl, a, b, rfl, rfl, by omega, by omega⟩
  · simp at h; subst h; simp at k

/-! ### Two apps at the same time (B-BR-DRV-06) -/

/-- From a second, up to but not including another one. -/
abbrev Span := Nat × Nat

def covers (spans : List Span) (t : Nat) : Bool := spans.any fun s => decide (s.1 ≤ t ∧ t < s.2)

/-- `OnlineUnion` says how many seconds are inside at least one span; `last` is after all of them. -/
def online (last : Nat) (spans : List Span) : Nat := (List.range last).countP (covers spans)

theorem count_or (l : List Nat) (p q : Nat → Bool) :
    l.countP (fun x => p x || q x) + l.countP (fun x => p x && q x) = l.countP p + l.countP q := by
  induction l with
  | nil => rfl
  | cons x l ih => cases hp : p x <;> cases hq : q x <;> simp [hp, hq] <;> omega

/-- The same second in a second app is not counted again: adding a span adds only its seconds that were still free. -/
@[rule "B-BR-DRV-06"]
theorem the_same_second_counts_once (last : Nat) (s : Span) (spans : List Span) :
    online last (s :: spans) + (List.range last).countP (fun t => covers [s] t && covers spans t) =
      online last [s] + online last spans := by
  have both := count_or (List.range last) (covers [s]) (covers spans)
  have joined : online last (s :: spans) = (List.range last).countP fun t => covers [s] t || covers spans t :=
    List.countP_congr fun t _ => by simp [covers]
  rw [joined]; exact both

/-- The union is never more than the sum of the apps and never less than one of them. -/
@[rule "B-BR-DRV-06"]
theorem the_union_is_between_one_app_and_the_sum (last : Nat) (s : Span) (spans : List Span) :
    online last (s :: spans) ≤ online last [s] + online last spans ∧ online last spans ≤ online last (s :: spans) := by
  refine ⟨by have := the_same_second_counts_once last s spans; omega, ?_⟩
  exact List.countP_mono_left fun t _ h => by simp_all [covers]

/-! ### Who can write (B-BR-DRV-17) -/

structure Proof where
  /-- What the signature proves; nothing when it is not valid. -/
  signer : Option (String × String)
  contributor : Bool := true
  key : Bool := true
  deriving Repr

/-- `CommandService.authorize`. -/
def mayWrite (origin owner : String) (p : Proof) : Bool :=
  match p.signer with
  | none => false
  | some (who, place) => owner != "" && origin != "" && who == owner && place == origin && p.contributor && p.key

/-- Only the owner, from the same installation and with a valid signature, writes: nobody writes for somebody else. -/
@[rule "B-BR-DRV-17"]
theorem only_the_signed_owner_writes (origin owner : String) (p : Proof) (h : mayWrite origin owner p = true) :
    p.signer = some (owner, origin) ∧ owner ≠ "" := by
  unfold mayWrite at h; split at h
  · contradiction
  · simp_all

/-! ### Cases for the code -/

def optInt : Option Int → Json
  | none => Json.null
  | some n => n
def fraction : Option (Int × Nat) → Json
  | none => ""
  | some (n, d) =>
    let g := Nat.gcd n.natAbs d
    if d / g = 1 then toString (n / g) else s!"{n / g}/{d / g}"

def slipCases : Array Json :=
  let one (s : Slip) := vector (Json.mkObj
    [("basis", s.basis), ("gross", optInt s.gross), ("fees", optInt s.fees), ("tips", optInt s.tips),
     ("bonus", optInt s.bonus), ("refund", optInt s.refund), ("net", optInt s.net)]) (optInt s.earned)
  let full : Slip := ⟨"DETAILED", some 10000, some 2500, some 300, some 700, some 50, none⟩
  let net : Slip := { basis := "INCLUSIVE_NET", net := some 8450 }
  ([ full, net, { full with gross := none }, { full with fees := none }, { full with tips := none },
     { full with bonus := none }, { full with refund := none }, { full with net := some 1 },
     { net with gross := some 0 },
     { net with fees := some 0 }, { net with tips := some 0 }, { net with bonus := some 0 },
     { net with refund := some 0 }, { net with net := none }, { net with net := some 0 }, { net with net := some (-1) },
     { net with net := some 1000000000000 }, { net with net := some 1000000000001 }, { full with gross := some 0 },
     { full with fees := some (-1) }, { full with refund := some 1000000000000 },
     { full with gross := some 0, refund := some 1000000000000, fees := some 0, tips := some 0, bonus := some 0 },
     { full with gross := some 1000000000000, tips := some 1, fees := some 0, bonus := some 0, refund := some 0 },
     { full with basis := "" }, { net with basis := "NET" } ].map one).toArray

def viewCases : Array Json :=
  let one (earned : List Int) (cash : List Cash) := vector
    (Json.mkObj [("earned", Json.arr (earned.map fun (n : Int) => (n : Json)).toArray),
      ("cash", Json.arr (cash.map fun c => Json.mkObj
        [("id", c.id), ("kind", c.kind), ("account", c.account), ("amount", c.amount)]).toArray)])
    (match views earned cash with
      | none => Json.null
      | some s => Json.mkObj [("earned", s.earned), ("bank", s.bank), ("cash", s.cash), ("wallet", s.wallet)])
  let top : Int := 1000000000000
  ([ ([], []), ([500], []), ([500, -200], [{ id := "a", amount := 300 }]),
     ([500], [{ id := "a", amount := 500 }, { id := "b", kind := "WALLET_TRANSFER", account := "WALLET", amount := 20 },
       { id := "c", kind := "CASH_RECEIPT", account := "CASH", amount := 7 }, { id := "d", amount := 1 }]),
     ([500], [{ id := "a", amount := 1 }, { id := "a", amount := 1 }]), ([500], [{ id := "", amount := 1 }]),
     ([500], [{ id := "a", amount := -1 }]), ([500], [{ id := "a", kind := "EARNING", amount := 1 }]),
     ([500], [{ id := "a", account := "CARD", amount := 1 }]), ([top], [{ id := "a", amount := top }]),
     ([top, 1], []), ([top + 1], []), ([-top, -1], []),
     ([500], [{ id := "a", amount := top }, { id := "b", amount := 1 }]),
     ([500], [{ id := "a", amount := top }, { id := "b", account := "CASH", amount := 1 }]) ].map
    fun (e, c) => one e c).toArray

def costsJson (cs : List Cost) : Json := Json.arr (cs.map fun c => Json.mkObj
  [("id", c.id), ("amount", c.amount), ("here", c.here)]).toArray

def resultCases : Array Json :=
  let one (earned : Int) (same complete : Bool) (costs : List Cost) (estimates : Option (List Cost)) := vector
    (Json.mkObj [("earned", earned), ("same_window", same), ("complete", complete), ("costs", costsJson costs),
      ("estimates", match estimates with | none => Json.null | some e => costsJson e)])
    (match result earned same complete costs estimates with
      | none => Json.null
      | some o => Json.mkObj [("recorded", optInt o.recorded), ("modeled", optInt o.modeled), ("missing", o.missing)])
  let fuel : Cost := ⟨"fuel", 4000, true⟩
  let wash : Cost := ⟨"wash", 1500, true⟩
  let tyres : Cost := ⟨"tyres", 900, true⟩
  let top : Int := 1000000000000
  let sets : List (List Cost) := [[], [fuel], [fuel, wash], [fuel, fuel], [{ fuel with here := false }],
    [{ fuel with amount := -1 }], [{ fuel with id := "" }], [{ fuel with amount := top }]]
  let models : List (Option (List Cost)) :=
    [none, some [], some [tyres], some [fuel], some [{ tyres with here := false }]]
  ((sets.flatMap fun s => models.map fun m => one 10000 true true s m) ++
    [one 10000 false true [fuel] (some []), one 10000 true false [fuel] (some []), one 10000 false false [fuel] none,
     one 3999 true true [fuel] (some [tyres]), one (top + 1) true true [] none, one top true true [] (some []),
     one (-top) true true [] none, one (-top) true true [wash] none, one 0 true true [] (some [tyres])]).toArray

def reserveCases : Array Json :=
  let one (rs : List Reserve) (actual : List Cost) (links : List (String × String)) := vector
    (Json.mkObj [("reserves", Json.arr (rs.map fun r => Json.mkObj
        [("id", r.id), ("amount", optInt r.amount)]).toArray),
      ("actual", costsJson actual), ("links", Json.arr (links.map fun l => Json.arr #[l.1, l.2]).toArray)])
    (match reconcile rs actual links with
      | none => Json.null
      | some r => Json.mkObj [("additional", optInt r.additional), ("actual", r.actual), ("missing", r.missing)])
  let tyres : Reserve := ⟨"tyres", some 900⟩
  let oil : Reserve := ⟨"oil", some 200⟩
  let blank : Reserve := ⟨"blank", none⟩
  let bill : Cost := ⟨"bill", 1100, true⟩
  let note : Cost := ⟨"note", 250, true⟩
  ([ ([], [], []), ([tyres, oil], [], []), ([tyres, oil], [bill], []), ([tyres, oil], [bill], [("tyres", "bill")]),
     ([tyres, oil], [bill, note], [("tyres", "bill"), ("oil", "note")]), ([tyres, blank], [bill], []),
     ([tyres, blank], [bill], [("blank", "bill")]), ([tyres, oil], [bill], [("tyres", "bill"), ("oil", "bill")]),
     ([tyres, oil], [bill, note], [("tyres", "bill"), ("tyres", "note")]), ([tyres], [bill], [("oil", "bill")]),
     ([tyres], [bill], [("tyres", "note")]), ([tyres, tyres], [], []), ([tyres], [⟨"tyres", 5, true⟩], []),
     ([⟨"tyres", some (-1)⟩], [], []), ([tyres], [bill, bill], []) ].map fun (r, a, l) => one r a l).toArray

def allocateCases : Array Json :=
  let one (source : Nat) (ps : List Part) := vector
    (Json.mkObj [("source", source), ("parts", Json.arr (ps.map fun p => Json.mkObj
      [("id", p.id), ("weight", p.weight)]).toArray)])
    (if weights ps = 0 then Json.null else Json.mkObj ((allocate source ps).map fun a => (a.1, (a.2 : Json))))
  let lists : List (List Part) :=
    [ [], [⟨"a", 0⟩], [⟨"a", 1⟩], [⟨"a", 1⟩, ⟨"b", 1⟩], [⟨"b", 1⟩, ⟨"a", 1⟩, ⟨"c", 1⟩], [⟨"a", 2⟩, ⟨"b", 1⟩],
      [⟨"a", 0⟩, ⟨"b", 7⟩, ⟨"c", 3⟩], [⟨"work", 153⟩, ⟨"home", 47⟩, ⟨"b", 211⟩, ⟨"c", 13⟩, ⟨"d", 1⟩],
      [⟨"d", 1⟩, ⟨"c", 1⟩, ⟨"b", 1⟩, ⟨"a", 1⟩, ⟨"e", 1⟩, ⟨"f", 1⟩, ⟨"g", 1⟩], [⟨"a", 1000000000000⟩, ⟨"b", 1⟩] ]
  (lists.flatMap fun l => [0, 1, 2, 5, 100, 101, 9999, 1000000000000].map fun s => one s l).toArray

def ratioCases : Array Json :=
  let one (ws : List Window) := vector (Json.arr (ws.map fun w => Json.mkObj
      [("amount", w.amount), ("metres", w.metres), ("seconds", w.seconds)]).toArray)
    (Json.mkObj [("per_km", fraction (weighted ws).1), ("per_hour", fraction (weighted ws).2)])
  ([ [⟨10000, 100000, 7200⟩], [⟨10000, 100000, 7200⟩, ⟨100, 90000, 60⟩], [⟨1000, 1000, 0⟩, ⟨0, 99000, 0⟩],
     [⟨-700, 3000, 3600⟩], [⟨5, 0, 0⟩], [⟨5, 0, 1⟩], [⟨5, 1, 0⟩], [⟨0, 5, 5⟩], [⟨-3, 7, 11⟩, ⟨3, 7, 11⟩],
     [⟨1, 3, 7⟩, ⟨1, 3, 7⟩, ⟨1, 3, 7⟩], [⟨12345, 67891, 23456⟩, ⟨-345, 1, 1⟩] ].map one).toArray

def dayCases : Array Json :=
  let one (net metres : Option Int) := vector (Json.mkObj [("net", optInt net), ("metres", optInt metres)])
    (optInt (dayPerKm net metres))
  let nets : List (Option Int) :=
    [none, some 0, some 1, some 2, some 3, some 15230, some (-1), some (-3), some (-15230)]
  let ways : List (Option Int) :=
    [none, some (-1), some 0, some 1, some 1999, some 2000, some 2001, some 6000, some 123456]
  (nets.flatMap fun n => ways.map fun m => one n m).toArray

def selectCases : Array Json :=
  let one (basis : String) (os : List Observation) := vector
    (Json.mkObj [("basis", basis), ("observations", Json.arr (os.map fun o => Json.mkObj
      [("id", o.id), ("basis", o.basis), ("metres", optInt o.metres), ("complete", o.complete), ("gap", o.gap),
       ("here", o.here)]).toArray)])
    (match select basis os with
      | .refused => Json.null
      | .unknown r => Json.mkObj [("metres", Json.null), ("missing", r)]
      | .known m => Json.mkObj [("metres", m), ("missing", "")])
  let odo : Observation := { id := "o", basis := "ODOMETER", metres := some 50000 }
  let gps : Observation := { id := "g", basis := "GPS_ESTIMATE", metres := some 48000 }
  let paid : Observation := { id := "p", basis := "PAID_REPORTED", metres := some 30000 }
  let sets : List (List Observation) :=
    [ [], [odo], [odo, gps], [odo, gps, paid], [odo, { odo with id := "o2" }], [{ odo with gap := true }],
      [{ odo with complete := false }], [{ odo with metres := none }], [{ odo with here := false }],
      [odo, { gps with here := false }], [odo, { gps with id := "o" }], [{ odo with id := "" }],
      [{ odo with metres := some (-1) }], [{ odo with metres := some 0 }],
      [{ odo with here := false }, { gps with id := "" }], [{ gps with gap := true }, odo] ]
  ((measured ++ ["ROUTE_PREDICTION", "OTHER"]).flatMap fun b => sets.map fun s => one b s).toArray

def partitionCases : Array Json :=
  let one (all : Int) (w p q : Option Int) (complete : Bool) := vector
    (Json.mkObj [("all", all), ("work", optInt w), ("paid", optInt p), ("personal", optInt q), ("complete", complete)])
    (match partition all w p q complete with
      | none => Json.null
      | some r => Json.mkObj [("empty", optInt r.empty), ("missing", r.missing),
          ("paid_percent", fraction (r.paidOf.map fun (a, b) => (a, b.toNat)))])
  ([ (100, some 80, some 60, some 20, true), (100, some 80, some 60, some 20, false),
     (100, some 80, some 60, some 21, true), (100, some 80, some 60, some 19, true),
     (100, some 80, some 80, some 20, true), (100, some 80, some 81, some 20, true),
     (100, some 0, some 0, some 100, true), (100, none, some 60, some 20, true), (100, some 80, none, some 20, true),
     (100, some 80, some 60, none, true), (100, some 101, some 1, some 0, false),
     (100, some (-1), some 0, some 0, true), (-1, none, none, none, true), (0, some 0, some 0, some 0, true),
     (100, some 70, some 33, some 30, true),
     (100, none, none, none, false), (100, some 10, some 20, none, false) ].map
    fun (a, w, p, q, c) => one a w p q c).toArray

def onlineCases : Array Json :=
  let one (spans : List Span) := vector (Json.arr (spans.map fun s => Json.arr #[s.1, s.2]).toArray) (online 60 spans)
  ([ [], [(0, 10)], [(0, 10), (0, 10)], [(0, 10), (10, 20)], [(0, 10), (9, 20)], [(0, 10), (11, 20)],
     [(5, 30), (10, 12), (40, 41)], [(40, 59), (0, 3), (2, 41)], [(1, 2), (3, 4), (5, 6)], [(3, 9), (3, 4), (3, 20)],
     [(0, 59), (1, 2), (57, 60)], [(20, 30), (10, 25), (0, 12), (31, 32)] ].map one).toArray

def proofCases : Array Json :=
  let one (origin owner : String) (p : Proof) := vector
    (Json.mkObj [("origin", origin), ("owner", owner), ("signer", match p.signer with
      | none => Json.null
      | some (a, b) => Json.arr #[a, b]), ("contributor", p.contributor), ("key", p.key)]) (mayWrite origin owner p)
  let signers : List (Option (String × String)) :=
    [none, some ("me", "phone"), some ("other", "phone"), some ("me", "site"), some ("", "phone"), some ("me", "")]
  let owners : List String := ["me", "other", ""]
  let places : List String := ["phone", ""]
  ((signers.flatMap fun s => owners.flatMap fun o => places.map fun p => one p o ⟨s, true, true⟩) ++
    [one "phone" "me" ⟨some ("me", "phone"), false, true⟩,
     one "phone" "me" ⟨some ("me", "phone"), true, false⟩]).toArray

def vectors : List Vectors :=
  [ ⟨"vehicles/work-earned", ["B-BR-DRV-04", "B-BR-DRV-05"], slipCases⟩,
    ⟨"vehicles/work-views", ["B-BR-DRV-04", "B-BR-DRV-12"], viewCases⟩,
    ⟨"vehicles/work-result", ["B-BR-DRV-12", "B-BR-DRV-14"], resultCases⟩,
    ⟨"vehicles/work-reserve", ["B-BR-DRV-14"], reserveCases⟩,
    ⟨"vehicles/work-allocate", ["B-BR-DRV-13"], allocateCases⟩,
    ⟨"vehicles/work-ratios", ["B-BR-DRV-15"], ratioCases⟩,
    ⟨"vehicles/work-day", ["B-BR-DRV-15"], dayCases⟩,
    ⟨"vehicles/work-distance", ["B-BR-DRV-08"], selectCases⟩,
    ⟨"vehicles/work-partition", ["B-BR-DRV-08"], partitionCases⟩,
    ⟨"vehicles/work-online", ["B-BR-DRV-06"], onlineCases⟩,
    ⟨"vehicles/work-owner", ["B-BR-DRV-17"], proofCases⟩ ]

end Abastevo.VehiclesWork

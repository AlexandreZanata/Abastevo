import Abastevo.Kernel.Contract

/-! The figures of a price page (`docs/enterprise/portal-routes.md`): the mean of a sample, the comparison with the
survey before and the ratio between ethanol and gasoline. Money is in thousandths of a real. -/

namespace Abastevo.SiteMean

open Lean (Json toJson)

/-! ### The mean of a sample -/

/-- `sampleMean`: the municipal minimum of stations is five. -/
def mean (sum stations : Nat) : Option Nat :=
  if stations < 5 ∨ sum = 0 then none else some ((2 * sum + stations) / (2 * stations))

theorem mean_some {sum n m : Nat} (h : mean sum n = some m) : 5 ≤ n ∧ 0 < sum ∧ m = (2 * sum + n) / (2 * n) := by
  unfold mean at h
  split at h
  · cases h
  · next c => exact ⟨by omega, by omega, (Option.some.inj h).symm⟩

/-- A mean needs five stations, and the number on the page is the nearest thousandth of the exact division: it is
at most half a thousandth away, and exactly in the middle it goes up. -/
@[rule "B-BR-SEO-10"]
theorem the_mean_is_the_nearest_thousandth_of_five_stations (sum n m : Nat) (h : mean sum n = some m) :
    5 ≤ n ∧ 2 * (n * m) ≤ 2 * sum + n ∧ 2 * sum < 2 * (n * m) + n := by
  obtain ⟨a, _, rfl⟩ := mean_some h
  have p : 0 < 2 * n := by omega
  have x := Nat.div_mul_le_self (2 * sum + n) (2 * n)
  have y := Nat.lt_div_mul_add (a := 2 * sum + n) p
  have e : (2 * sum + n) / (2 * n) * (2 * n) = 2 * (n * ((2 * sum + n) / (2 * n))) := by
    rw [Nat.mul_comm, Nat.mul_assoc]
  omega

theorem sum_bounds (lo hi : Nat) : ∀ l : List Nat, (∀ p ∈ l, lo ≤ p ∧ p ≤ hi) →
    l.length * lo ≤ l.sum ∧ l.sum ≤ l.length * hi
  | [], _ => by simp
  | a :: t, h => by
    have ⟨x, y⟩ := sum_bounds lo hi t fun p m => h p (.tail _ m)
    have := h a (.head _)
    simp only [List.length_cons, List.sum_cons, Nat.succ_mul]; omega

/-- The mean of a page is between its lowest and its highest price. -/
@[rule "B-BR-SEO-10"]
theorem the_mean_is_between_the_lowest_and_the_highest (prices : List Nat) (lo hi m : Nat)
    (b : ∀ p ∈ prices, lo ≤ p ∧ p ≤ hi) (h : mean prices.sum prices.length = some m) : lo ≤ m ∧ m ≤ hi := by
  have ⟨a, x, y⟩ := the_mean_is_the_nearest_thousandth_of_five_stations _ _ _ h
  have ⟨p, q⟩ := sum_bounds lo hi prices b
  generalize prices.length = n at *
  constructor
  · apply Nat.le_of_not_lt; intro c
    have : n * (m + 1) ≤ n * lo := Nat.mul_le_mul_left n c
    rw [Nat.mul_succ] at this; omega
  · apply Nat.le_of_not_lt; intro c
    have : n * (hi + 1) ≤ n * m := Nat.mul_le_mul_left n c
    rw [Nat.mul_succ] at this; omega

/-! ### The comparison with the survey before -/

/-- One fuel of one place in one survey; `who` stands for the stations of the sample. -/
structure Sample where
  who : Nat
  stations : Nat
  sum : Nat
  low : Nat
  high : Nat
  deriving DecidableEq, Repr

/-- A row says how much each figure moved, or that the sample changed and what the figures were. -/
inductive Row
  | moved (low high : Int) (mean : Option Int)
  | changed (low high : Nat) (mean : Option Nat)
  deriving DecidableEq, Repr

/-- `generator.comparison` for one fuel. -/
def compare (before : Option Sample) (now : Sample) : Option Row :=
  before.bind fun b =>
    if b.stations = now.stations ∧ b.who = now.who then
      if b.stations = 0 then none
      else some (.moved ((now.low : Int) - b.low) ((now.high : Int) - b.high)
        (match mean now.sum now.stations, mean b.sum b.stations with
          | some x, some y => some ((x : Int) - y)
          | _, _ => none))
    else some (.changed b.low b.high (mean b.sum b.stations))

/-- A movement is shown only for the same stations in both surveys. -/
@[rule "B-BR-SEO-10"]
theorem a_movement_needs_the_same_stations (before : Option Sample) (now : Sample) (l h : Int) (m : Option Int)
    (e : compare before now = some (.moved l h m)) :
    ∃ b, before = some b ∧ b.who = now.who ∧ b.stations = now.stations ∧ (∀ d, m = some d → 5 ≤ now.stations) := by
  cases before with
  | none => cases e
  | some b =>
    simp only [compare, Option.bind_some] at e
    split at e
    · next c =>
      split at e
      · cases e
      · refine ⟨b, rfl, c.2, c.1, fun d hd => ?_⟩
        simp only [Option.some.injEq, Row.moved.injEq] at e
        rw [hd] at e
        have r := e.2.2
        split at r
        · next x y ex ey => exact (mean_some ex).1
        · cases r
    · cases e

/-- When the stations changed, the row depends on the survey before alone: nothing of the new figures, which would
look like a movement, reaches it. -/
@[rule "B-BR-SEO-10"]
theorem a_changed_sample_tells_no_movement (b now other : Sample) (n : b.who ≠ now.who) (o : b.who ≠ other.who) :
    compare (some b) now = compare (some b) other ∧
      compare (some b) now = some (.changed b.low b.high (mean b.sum b.stations)) := by
  simp [compare, n, o]

/-! ### Ethanol or gasoline -/

/-- `fuelRatio`, in tenths of a percent. -/
def ratio (sumE nE sumG nG : Nat) : Option Nat :=
  if nE < 5 ∨ nG < 5 ∨ sumE = 0 ∨ sumG = 0 then none
  else some ((2 * (sumE * nG * 1000) + sumG * nE) / (2 * (sumG * nE)))

inductive Side | below | at_ | above
  deriving DecidableEq, Repr
def Side.code : Side → String | below => "abaixo de 70%" | at_ => "em 70%" | above => "acima de 70%"

/-- `parityPosition`. -/
def side (tenths : Nat) : Side := if tenths < 700 then .below else if 700 < tenths then .above else .at_

theorem ratio_some {sumE nE sumG nG r : Nat} (h : ratio sumE nE sumG nG = some r) :
    5 ≤ nE ∧ 5 ≤ nG ∧ 0 < sumG * nE ∧
      r * (2 * (sumG * nE)) ≤ 2 * (sumE * nG * 1000) + sumG * nE ∧
      2 * (sumE * nG * 1000) < r * (2 * (sumG * nE)) + sumG * nE := by
  unfold ratio at h
  split at h
  · cases h
  · next c =>
    have pos : 0 < sumG * nE := Nat.mul_pos (by omega) (by omega)
    obtain rfl := Option.some.inj h
    have x := Nat.div_mul_le_self (2 * (sumE * nG * 1000) + sumG * nE) (2 * (sumG * nE))
    have y := Nat.lt_div_mul_add (a := 2 * (sumE * nG * 1000) + sumG * nE) (show 0 < 2 * (sumG * nE) by omega)
    exact ⟨by omega, by omega, pos, x, by omega⟩

/-- The ratio needs five stations of each fuel, and it is the exact fraction rounded once to the nearest tenth. -/
@[rule "B-BR-SEO-12"]
theorem the_ratio_is_the_exact_fraction_rounded_once (sumE nE sumG nG r : Nat) (h : ratio sumE nE sumG nG = some r) :
    5 ≤ nE ∧ 5 ≤ nG ∧ (2 * r) * (sumG * nE) ≤ 2 * (sumE * nG * 1000) + sumG * nE ∧
      2 * (sumE * nG * 1000) < (2 * r + 1) * (sumG * nE) := by
  obtain ⟨a, b, _, x, y⟩ := ratio_some h
  have e : r * (2 * (sumG * nE)) = (2 * r) * (sumG * nE) := by rw [Nat.mul_comm 2 r, Nat.mul_assoc]
  rw [e] at x y
  exact ⟨a, b, x, by rw [Nat.add_mul, Nat.one_mul]; exact y⟩

/-- The words never contradict the exact means: "below" and "above" 70% are true before the rounding too. -/
@[rule "B-BR-SEO-12"]
theorem the_words_agree_with_the_exact_means (sumE nE sumG nG r : Nat) (h : ratio sumE nE sumG nG = some r) :
    (side r = .below → sumE * nG * 1000 < 700 * (sumG * nE)) ∧
      (side r = .above → 700 * (sumG * nE) < sumE * nG * 1000) := by
  obtain ⟨_, _, x, y⟩ := the_ratio_is_the_exact_fraction_rounded_once _ _ _ _ _ h
  have ⟨_, _, pos, _, _⟩ := ratio_some h
  generalize sumE * nG * 1000 = e at *
  generalize sumG * nE = g at *
  constructor
  · intro s
    have lt : r < 700 := by unfold side at s; split at s <;> first | assumption | (split at s <;> cases s)
    have : (2 * r + 1) * g ≤ 1399 * g := Nat.mul_le_mul_right g (by omega)
    omega
  · intro s
    have lt : 700 < r := by
      unfold side at s; split at s
      · cases s
      · split at s
        · assumption
        · cases s
    have : 1402 * g ≤ (2 * r) * g := Nat.mul_le_mul_right g (by omega)
    omega

/-- One place: the samples of the two fuels. -/
structure Place where
  nE : Nat
  sumE : Nat
  nG : Nat
  sumG : Nat
  deriving DecidableEq, Repr

/-- What a page of a place shows: the ratio, and the two means that it hands to the calculator. -/
structure Line where
  tenths : Nat
  side : Side
  handed : Option (Nat × Nat)
  deriving DecidableEq, Repr

/-- `planParity` and `parityLine`; the first place is Brazil. The calculator takes at most R$ 30 for a litre. -/
def lines : List Place → List (Option Line)
  | [] => []
  | brazil :: rest => (brazil :: rest).map fun p =>
    if (ratio brazil.sumE brazil.nE brazil.sumG brazil.nG).isNone then none
    else (ratio p.sumE p.nE p.sumG p.nG).map fun r =>
      ⟨r, side r, match mean p.sumE p.nE, mean p.sumG p.nG with
        | some e, some g => if 0 < e ∧ e ≤ 30000 ∧ 0 < g ∧ g ≤ 30000 then some (e, g) else none
        | _, _ => none⟩

/-- No place shows a ratio while Brazil has none, because the line links a page that would not exist. A place that
shows one has five stations of each fuel, and only means inside the limits of the calculator are handed on. -/
@[rule "B-BR-SEO-12"]
theorem a_line_needs_its_place_and_brazil (brazil : Place) (rest : List Place) (l : Line)
    (h : some l ∈ lines (brazil :: rest)) : 5 ≤ brazil.nE ∧ 5 ≤ brazil.nG ∧
      ∃ p ∈ brazil :: rest, 5 ≤ p.nE ∧ 5 ≤ p.nG ∧ ratio p.sumE p.nE p.sumG p.nG = some l.tenths ∧
        ∀ e g, l.handed = some (e, g) → mean p.sumE p.nE = some e ∧ mean p.sumG p.nG = some g ∧ e ≤ 30000 ∧
          g ≤ 30000 := by
  simp only [lines, List.mem_map] at h
  obtain ⟨p, m, e⟩ := h
  split at e
  · cases e
  · next n =>
    obtain ⟨b, hb⟩ := Option.isSome_iff_exists.1 (by simpa [Option.isSome_iff_ne_none] using n)
    have nb := ratio_some hb
    obtain ⟨r, hr, rfl⟩ := Option.map_eq_some_iff.1 e
    have np := ratio_some hr
    refine ⟨nb.1, nb.2.1, p, m, np.1, np.2.1, hr, fun x y s => ?_⟩
    simp only at s
    split at s
    · next u v eu ev =>
      split at s
      · next c =>
        simp only [Option.some.injEq, Prod.mk.injEq] at s
        obtain ⟨rfl, rfl⟩ := s
        exact ⟨eu, ev, c.2.1, c.2.2.2⟩
      · cases s
    · cases s

/-! ### The two prices of one station -/

inductive Fuel | ethanol | gasoline | other
  deriving DecidableEq, Repr
def Fuel.code : Fuel → String
  | ethanol => "ETHANOL" | gasoline => "GASOLINE_REGULAR" | other => "DIESEL_S10"

/-- A price on the table of a station: its fuel, whether it is of a litre, its amount and the day it was seen. -/
structure Shown where
  fuel : Fuel
  litre : Bool
  amount : Nat
  day : Nat
  deriving DecidableEq, Repr

def usable (s : Shown) : Bool := s.litre && decide (0 < s.amount ∧ s.amount ≤ 30000)

def pick (f : Fuel) (rows : List Shown) : Option Shown :=
  (rows.filter fun s => usable s && decide (s.fuel = f)).getLast?

/-- `stationCalculator`: ethanol, gasoline and their day. -/
def pair (rows : List Shown) : Option (Nat × Nat × Nat) :=
  match pick .ethanol rows, pick .gasoline rows with
  | some e, some g => if e.day = g.day then some (e.amount, g.amount, e.day) else none
  | _, _ => none

/-- A station hands on a pair only when both prices are on its table, per litre, inside the limits and seen on the
same day. -/
@[rule "B-BR-SEO-12"]
theorem a_pair_is_of_one_day (rows : List Shown) (e g d : Nat) (h : pair rows = some (e, g, d)) :
    ∃ x ∈ rows, ∃ y ∈ rows, x.fuel = .ethanol ∧ y.fuel = .gasoline ∧ x.amount = e ∧ y.amount = g ∧
      x.day = d ∧ y.day = d ∧ x.litre = true ∧ y.litre = true ∧ 0 < e ∧ e ≤ 30000 ∧ 0 < g ∧ g ≤ 30000 := by
  unfold pair at h
  split at h
  · next x y ex ey =>
    split at h
    · next same =>
      simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl, rfl⟩ := h
      have mx := List.mem_filter.1 (List.mem_of_getLast? ex)
      have my := List.mem_filter.1 (List.mem_of_getLast? ey)
      simp only [usable, Bool.and_eq_true, decide_eq_true_eq] at mx my
      exact ⟨x, mx.1, y, my.1, mx.2.2, my.2.2, rfl, rfl, rfl, same.symm, mx.2.1.1, my.2.1.1, mx.2.1.2.1,
        mx.2.1.2.2, my.2.1.2.1, my.2.1.2.2⟩
    · cases h
  · cases h

/-! ### Cases for the code -/

def meanCases : Array Json :=
  let sums (n : Nat) : List Nat :=
    [0, 1, 6000 * n, 6000 * n + n / 2, 6000 * n + (n + 1) / 2, 6000 * n + n / 2 + 1, 6001 * n - 1, 30510]
  ([0, 1, 4, 5, 6, 7, 10, 47, 211].flatMap fun n => (sums n).map fun (s : Nat) =>
    vector (Json.mkObj [("sum", s), ("stations", n)]) (toJson (mean s n))).toArray

def sampleJson (s : Sample) : Json :=
  Json.mkObj [("who", s.who), ("stations", s.stations), ("sum", s.sum), ("low", s.low), ("high", s.high)]

def comparisonCases : Array Json :=
  let answer : Option Row → Json
    | none => Json.null
    | some (.moved l h m) => Json.mkObj [("moved", true), ("low", toJson l), ("high", toJson h), ("mean", toJson m)]
    | some (.changed l h m) => Json.mkObj [("moved", false), ("low", l), ("high", h), ("mean", toJson m)]
  let one (b : Option Sample) (n : Sample) : Json :=
    vector (Json.mkObj [("before", match b with | none => Json.null | some s => sampleJson s), ("now", sampleJson n)])
      (answer (compare b n))
  let five : Sample := ⟨1, 5, 30000, 5900, 6100⟩
  let four : Sample := ⟨1, 4, 24000, 5900, 6100⟩
  let nows : List Sample := [five, { five with sum := 30510, low := 6000, high := 6200 },
    { five with sum := 29490, low := 5700, high := 6050 }, { five with sum := 30002 }, { five with sum := 30003 },
    { five with who := 2, sum := 31000 }, { five with stations := 6, sum := 36500 }, four,
    { four with sum := 24100, low := 6000 }, { four with who := 2 }]
  ((none :: [five, four, { five with who := 2 }, { five with sum := 29998, high := 6000 }].map some).flatMap fun b =>
    nows.map (one b)).toArray

def placeJson (p : Place) : Json := Json.mkObj [("nE", p.nE), ("sumE", p.sumE), ("nG", p.nG), ("sumG", p.sumG)]

def ratioCases : Array Json :=
  let answer : Option Line → Json
    | none => Json.null
    | some l => Json.mkObj [("tenths", l.tenths), ("side", l.side.code),
        ("handed", match l.handed with | none => Json.null | some (e, g) => toJson [e, g])]
  let one (ps : List Place) : Json :=
    vector (Json.mkObj [("places", Json.arr (ps.map placeJson).toArray)]) (Json.arr ((lines ps).map answer).toArray)
  let brazil : Place := ⟨100, 420000, 120, 720000⟩
  let even (e : Nat) : Place := ⟨10, e, 10, 100000⟩
  let edges := [69949, 69950, 69951, 69999, 70000, 70001, 70049, 70050, 70051, 100000].map even
  let small : List Place := [⟨4, 16000, 5, 30000⟩, ⟨5, 20000, 4, 24000⟩, ⟨5, 20000, 5, 30000⟩, ⟨5, 0, 5, 30000⟩,
    ⟨5, 20000, 5, 0⟩, ⟨0, 0, 0, 0⟩, ⟨7, 29417, 9, 54013⟩]
  let limits : List Place := [⟨5, 150000, 5, 150000⟩, ⟨5, 150002, 5, 150000⟩, ⟨5, 150003, 5, 150000⟩,
    ⟨5, 150000, 5, 150003⟩, ⟨5, 150000, 5, 200000⟩, ⟨5, 2, 5, 30000⟩, ⟨5, 3, 5, 30000⟩]
  #[one [brazil], one (brazil :: edges), one (brazil :: small), one (brazil :: limits),
    one (⟨4, 16000, 100, 600000⟩ :: small), one (⟨100, 420000, 4, 24000⟩ :: edges)]

def pairCases : Array Json :=
  let e : Shown := ⟨.ethanol, true, 4000, 12⟩
  let g : Shown := ⟨.gasoline, true, 6000, 12⟩
  let d : Shown := ⟨.other, true, 5800, 12⟩
  let rows : List (List Shown) := [[], [e], [g], [e, g], [g, e], [d, e, d, g], [e, d], [{ e with day := 11 }, g],
    [e, { g with day := 13 }], [{ e with amount := 30000 }, g], [{ e with amount := 30001 }, g],
    [e, { g with amount := 30000 }], [e, { g with amount := 30001 }], [{ e with amount := 0 }, g],
    [{ e with litre := false }, g], [e, { g with litre := false }], [{ e with amount := 1 }, { g with amount := 1 }]]
  (rows.map fun r => vector (Json.mkObj [("rows", Json.arr (r.map fun s => Json.mkObj [("fuel", s.fuel.code),
    ("litre", s.litre), ("amount", s.amount), ("day", s.day)]).toArray)])
    (match pair r with | none => Json.null | some (x, y, z) => toJson [x, y, z])).toArray

def vectors : List Vectors :=
  [ ⟨"site/sample-mean", ["B-BR-SEO-10"], meanCases⟩,
    ⟨"site/survey-comparison", ["B-BR-SEO-10"], comparisonCases⟩,
    ⟨"site/ethanol-ratio", ["B-BR-SEO-12"], ratioCases⟩,
    ⟨"site/station-pair", ["B-BR-SEO-12"], pairCases⟩ ]

end Abastevo.SiteMean

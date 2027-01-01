import Abastevo.Kernel.Contract

/-! One price in one request (`docs/backend/api.md`, B-BR-AGENT-01). Money is in thousandths of a real. -/

namespace Abastevo.RestAnswer

open Lean (Json toJson)

/-! ### The figures -/

/-- What the ranking says about the stations of one area. -/
structure Area where
  sum : Nat
  stations : Nat
  low : Nat
  high : Nat
  deriving DecidableEq, Repr

def one (price : Nat) : Area := ⟨price, 1, price, price⟩

def Area.add (a b : Area) : Area := ⟨a.sum + b.sum, a.stations + b.stations, min a.low b.low, max a.high b.high⟩

def merge : Option Area → Option Area → Option Area
  | none, b => b
  | some a, none => some a
  | some a, some b => some (a.add b)

/-- The loop of `AnswerFuel`: areas are joined one after the other. -/
def joined (areas : List Area) : Option Area := areas.foldl (fun r a => merge r (some a)) none

inductive Status | ok | small | noData
  deriving DecidableEq, Repr
def Status.code : Status → String | ok => "OK" | small => "SMALL_SAMPLE" | noData => "NO_DATA"

structure Answer where
  status : Status
  stations : Nat
  mean : Option Nat
  low : Option Nat
  high : Option Nat
  deriving DecidableEq, Repr

/-- `AnswerFuel` and the figures that `wireFuelAnswer` writes. -/
def answer (areas : List Area) : Answer :=
  match joined areas with
  | none => ⟨.noData, 0, none, none, none⟩
  | some t =>
    if t.stations < 5 then ⟨.small, t.stations, none, some t.low, some t.high⟩
    else ⟨.ok, t.stations, some ((2 * t.sum + t.stations) / (2 * t.stations)), some t.low, some t.high⟩

theorem Area.add_assoc (a b c : Area) : (a.add b).add c = a.add (b.add c) := by
  simp [Area.add, Nat.add_assoc, Nat.min_assoc, Nat.max_assoc]

theorem merge_assoc (a b c : Option Area) : merge (merge a b) c = merge a (merge b c) := by
  cases a <;> cases b <;> cases c <;> simp [merge, Area.add_assoc]

theorem joined_from (s : Option Area) (l : List Area) :
    l.foldl (fun r a => merge r (some a)) s = merge s (joined l) := by
  induction l generalizing s with
  | nil => cases s <;> rfl
  | cons a t ih =>
    show List.foldl _ (merge s (some a)) t = merge s (List.foldl _ (merge none (some a)) t)
    rw [ih, ih, merge_assoc]; rfl

theorem joined_append (x y : List Area) : joined (x ++ y) = merge (joined x) (joined y) := by
  show List.foldl _ none (x ++ y) = _
  rw [List.foldl_append, joined_from]; rfl

theorem joined_cons (a : Area) (l : List Area) : joined (a :: l) = merge (some a) (joined l) := by
  have := joined_append [a] l; exact this

/-- One state of the ranking: the prices of its stations, the last one of each. A state without a price is no row. -/
def state (prices : List Nat) : Option Area := joined (prices.map one)

theorem joined_states (states : List (List Nat)) : joined (states.filterMap state) = state states.flatten := by
  induction states with
  | nil => rfl
  | cons s t ih =>
    have r : state (s :: t).flatten = merge (state s) (state t.flatten) := by simp [state, joined_append]
    rw [r, ← ih, List.filterMap_cons]
    cases h : state s with
    | none => rfl
    | some a => exact joined_cons a _

/-- Brazil is the sum of its states: whatever the size of each state, the answer is that of all the stations
together, never a mean of means. -/
@[rule "B-BR-AGENT-01"]
theorem brazil_is_the_answer_of_all_its_stations (states : List (List Nat)) :
    answer (states.filterMap state) = answer (states.flatten.map one) := by
  have h := joined_states states
  simp only [answer, h]; rfl

theorem state_figures : ∀ (prices : List Nat) (a : Area), state prices = some a →
    a.sum = prices.sum ∧ a.stations = prices.length ∧ (∀ p ∈ prices, a.low ≤ p ∧ p ≤ a.high) ∧
      a.low ∈ prices ∧ a.high ∈ prices
  | [], a, h => by cases h
  | p :: t, a, h => by
    have e : state (p :: t) = merge (some (one p)) (state t) := joined_cons _ _
    rw [e] at h
    cases r : state t with
    | none =>
      have nil : t = [] := by
        cases t with
        | nil => rfl
        | cons q u =>
          have k : state (q :: u) = merge (some (one q)) (state u) := joined_cons _ _
          rw [k] at r; cases x : state u <;> simp [x, merge] at r
      subst nil
      rw [r] at h
      obtain rfl := Option.some.inj h
      simp [one]
    | some b =>
      have ⟨s, n, all, lo, hi⟩ := state_figures t b r
      rw [r] at h
      obtain rfl := Option.some.inj h
      have least : min p b.low = p ∨ min p b.low = b.low := by omega
      have most : max p b.high = p ∨ max p b.high = b.high := by omega
      refine ⟨by simp [Area.add, one, s], by simp [Area.add, one, n]; omega, fun q m => ?_, ?_, ?_⟩
      · simp only [Area.add, one]
        rcases List.mem_cons.mp m with rfl | m
        · omega
        · have := all q m; omega
      · show min p b.low ∈ p :: t
        rcases least with x | x <;> rw [x] <;> simp [lo]
      · show max p b.high ∈ p :: t
        rcases most with x | x <;> rw [x] <;> simp [hi]

theorem state_none (prices : List Nat) (h : state prices = none) : prices = [] := by
  cases prices with
  | nil => rfl
  | cons p t =>
    have k : state (p :: t) = merge (some (one p)) (state t) := joined_cons _ _
    rw [k] at h; cases x : state t <;> simp [x, merge] at h

/-- An area without a price is `NO_DATA`, with no figure at all, and only such an area is. -/
@[rule "B-BR-AGENT-01"]
theorem no_price_is_no_data_and_never_zero (prices : List Nat) :
    ((answer (prices.map one)).status = .noData ↔ prices = []) ∧
      answer ([].map one) = ⟨.noData, 0, none, none, none⟩ := by
  refine ⟨⟨fun h => ?_, fun h => by subst h; rfl⟩, rfl⟩
  apply state_none
  cases x : state prices with
  | none => rfl
  | some a =>
    have x' : joined (prices.map one) = some a := x
    simp only [answer, x'] at h; split at h <;> cases h

/-- The stations of the answer are the stations of the area, and its lowest and highest are prices of two of them. -/
@[rule "B-BR-AGENT-01"]
theorem the_figures_are_of_the_surveyed_stations (prices : List Nat) (ne : prices ≠ []) :
    ∃ lo hi, (answer (prices.map one)).stations = prices.length ∧ (answer (prices.map one)).low = some lo ∧
      (answer (prices.map one)).high = some hi ∧ lo ∈ prices ∧ hi ∈ prices ∧ ∀ p ∈ prices, lo ≤ p ∧ p ≤ hi := by
  cases x : state prices with
  | none => exact absurd (state_none _ x) ne
  | some a =>
    have ⟨_, n, all, lo, hi⟩ := state_figures prices a x
    have x' : joined (prices.map one) = some a := x
    refine ⟨a.low, a.high, ?_⟩
    simp only [answer, x']
    split <;> exact ⟨n, rfl, rfl, lo, hi, all⟩

theorem sum_bounds (lo hi : Nat) : ∀ l : List Nat, (∀ p ∈ l, lo ≤ p ∧ p ≤ hi) →
    l.length * lo ≤ l.sum ∧ l.sum ≤ l.length * hi
  | [], _ => by simp
  | a :: t, h => by
    have ⟨x, y⟩ := sum_bounds lo hi t fun p m => h p (.tail _ m)
    have := h a (.head _)
    simp only [List.length_cons, List.sum_cons, Nat.succ_mul]; omega

/-- There is a mean exactly when there are five stations or more. It is the nearest thousandth of the exact division,
up when it is in the middle, and it stays between the lowest and the highest price. -/
@[rule "B-BR-AGENT-01"]
theorem the_mean_needs_five_stations_and_is_rounded_half_up (prices : List Nat) :
    ((answer (prices.map one)).mean = none ↔ prices.length < 5) ∧
      ∀ m, (answer (prices.map one)).mean = some m →
        (answer (prices.map one)).status = .ok ∧
          2 * (prices.length * m) ≤ 2 * prices.sum + prices.length ∧
          2 * prices.sum < 2 * (prices.length * m) + prices.length ∧
          ∀ lo hi, (∀ p ∈ prices, lo ≤ p ∧ p ≤ hi) → lo ≤ m ∧ m ≤ hi := by
  cases x : state prices with
  | none =>
    obtain rfl := state_none _ x
    exact ⟨by simp [answer, joined], by simp [answer, joined]⟩
  | some a =>
    have ⟨s, n, _, _, _⟩ := state_figures prices a x
    have x' : joined (prices.map one) = some a := x
    simp only [answer, x']
    split
    · next c => exact ⟨by simp; omega, fun m h => by cases h⟩
    · next c =>
      refine ⟨by simp; omega, fun m h => ?_⟩
      obtain rfl := Option.some.inj h
      rw [s, n] at *
      have five : 5 ≤ prices.length := by omega
      have u := Nat.div_mul_le_self (2 * prices.sum + prices.length) (2 * prices.length)
      have v := Nat.lt_div_mul_add (a := 2 * prices.sum + prices.length) (b := 2 * prices.length) (by omega)
      have e : ∀ q, q * (2 * prices.length) = 2 * (prices.length * q) := fun q => by rw [Nat.mul_comm, Nat.mul_assoc]
      rw [e] at u v
      generalize (2 * prices.sum + prices.length) / (2 * prices.length) = q at *
      refine ⟨rfl, by omega, by omega, fun lo hi b => ?_⟩
      have ⟨g, k⟩ := sum_bounds lo hi prices b
      generalize prices.length = l at *
      constructor
      · apply Nat.le_of_not_lt; intro w
        have := Nat.mul_le_mul_left l (show q + 1 ≤ lo from w)
        rw [Nat.mul_succ] at this; omega
      · apply Nat.le_of_not_lt; intro w
        have := Nat.mul_le_mul_left l (show hi + 1 ≤ q from w)
        rw [Nat.mul_succ] at this; omega

/-- The ranking hands over the mean as a reduced fraction; `AnswerFuel` gets the exact sum back from it. -/
@[rule "B-BR-AGENT-01"]
theorem the_reduced_fraction_gives_the_exact_sum (a : Area) (some_ : 0 < a.stations) :
    a.sum / Nat.gcd a.sum a.stations * (a.stations / (a.stations / Nat.gcd a.sum a.stations)) = a.sum := by
  rw [Nat.div_div_self (Nat.gcd_dvd_right _ _) (by omega), Nat.div_mul_cancel (Nat.gcd_dvd_left _ _)]

/-! ### The question -/

/-- What came in the address: every value of each name, whether another name came, and whether it can be read. -/
structure Request where
  readable : Bool
  fuel : List String
  uf : List String
  city : List String
  other : Bool
  deriving Repr

inductive Place | country | uf (code : String) | city (code : String)
  deriving DecidableEq, Repr

inductive Reading
  | asked (fuel : String) (place : Place)
  | refused (field code : String)
  deriving DecidableEq, Repr

/-- `FuelAnswerHandler.question`; `fuels`, `states` and `cities` are the words that it knows. -/
def question (fuels : String → Option String) (states cities : String → Bool) (r : Request) : Reading :=
  if r.readable = false then .refused "query" "malformed"
  else if 1 < r.fuel.length then .refused "fuel" "repeated"
  else if 1 < r.uf.length then .refused "state" "repeated"
  else if 1 < r.city.length then .refused "city" "repeated"
  else if r.other then .refused "query" "unknown"
  else match r.fuel with
  | [] => .refused "fuel" "required"
  | word :: _ => match fuels word with
    | none => .refused "fuel" "enum"
    | some fuel => match r.uf, r.city with
      | [], [] => .asked fuel .country
      | _ :: _, _ :: _ => .refused "city" "conflict"
      | s :: _, [] => if states s then .asked fuel (.uf s) else .refused "state" "enum"
      | [], c :: _ => if cities c then .asked fuel (.city c) else .refused "city" "unknown"

def Request.named (r : Request) : Place → Prop
  | .country => r.uf = [] ∧ r.city = []
  | .uf s => r.uf = [s] ∧ r.city = []
  | .city c => r.uf = [] ∧ r.city = [c]

/-- A question is answered only when it can be read, has one known fuel, nothing else, and at most one known area;
the answer is then about that same product and that same area. -/
@[rule "B-BR-AGENT-01"]
theorem an_answer_is_about_the_one_fuel_and_the_one_area_that_were_sent (fuels : String → Option String)
    (states cities : String → Bool) (r : Request) (fuel : String) (place : Place)
    (h : question fuels states cities r = .asked fuel place) :
    r.readable = true ∧ r.other = false ∧ (∃ word, r.fuel = [word] ∧ fuels word = some fuel) ∧ r.named place ∧
      (∀ s, place = .uf s → states s = true) ∧ (∀ c, place = .city c → cities c = true) := by
  obtain ⟨readable, fuel', uf, city, other⟩ := r
  simp only [question] at h
  split at h; · cases h
  next a =>
  split at h; · cases h
  next b =>
  split at h; · cases h
  next c =>
  split at h; · cases h
  next d =>
  split at h; · cases h
  next e =>
  match fuel', b with
  | [], _ => cases h
  | word :: x :: y, b => simp at b
  | [word], _ =>
    simp only at h
    cases f : fuels word with
    | none => rw [f] at h; cases h
    | some g =>
      rw [f] at h
      refine ⟨by simpa using a, by simpa using e, ⟨word, rfl, ?_⟩, ?_⟩ <;> revert h <;>
        match uf, city, c, d with
        | [], [], _, _ => intro h; cases h; simp [Request.named, f]
        | [s], [], _, _ => simp only; split <;> intro h <;> cases h <;> simp_all [Request.named]
        | [], [t], _, _ => simp only; split <;> intro h <;> cases h <;> simp_all [Request.named]
        | _ :: _, _ :: _, _, _ => intro h; cases h
        | _ :: _ :: _, _, c, _ => simp at c
        | _, _ :: _ :: _, _, d => simp at d

/-- A refusal names `fuel`, `state` or `city` when one of them is wrong, and `query` for anything else. -/
@[rule "B-BR-AGENT-01"]
theorem a_refusal_names_the_wrong_parameter (fuels : String → Option String) (states cities : String → Bool)
    (r : Request) (field code : String) (h : question fuels states cities r = .refused field code) :
    (field = "query" ∧ (r.readable = false ∨ r.other = true)) ∨ (field = "fuel" ∧
        (r.fuel.length ≠ 1 ∨ ∀ w ∈ r.fuel, fuels w = none)) ∨
      (field = "state" ∧ (1 < r.uf.length ∨ ∃ s ∈ r.uf, states s = false)) ∨
      (field = "city" ∧ (1 < r.city.length ∨ (r.uf ≠ [] ∧ r.city ≠ []) ∨ ∃ c ∈ r.city, cities c = false)) := by
  obtain ⟨readable, fuel', uf, city, other⟩ := r
  simp only [question] at h
  split at h; · next a => cases h; simp [a]
  split at h; · next a => cases h; simp; omega
  next b =>
  split at h; · next a => cases h; simp [a]
  split at h; · next a => cases h; simp [a]
  split at h; · next a => cases h; simp [a]
  match fuel', b with
  | [], _ => cases h; simp
  | word :: x :: y, b => simp at b
  | [word], _ =>
    simp only at h
    cases f : fuels word with
    | none => rw [f] at h; cases h; simp [f]
    | some g =>
      rw [f] at h
      match uf, city with
      | [], [] => cases h
      | s :: _, [] =>
        simp only at h; split at h
        · cases h
        · next n => cases h; exact .inr (.inr (.inl ⟨rfl, .inr ⟨s, by simp, by simpa using n⟩⟩))
      | [], t :: _ =>
        simp only at h; split at h
        · cases h
        · next n => cases h; exact .inr (.inr (.inr ⟨rfl, .inr (.inr ⟨t, by simp, by simpa using n⟩)⟩))
      | _ :: _, _ :: _ => cases h; simp

/-! ### Cases -/

def places (n : Nat) : String :=
  let r := toString (n % 1000)
  s!"{n / 1000}.{String.join (List.replicate (3 - r.length) "0")}{r}"

def lists : List (List (List Nat)) :=
  let l := [
    [], [[]], [[6829]], [[6000, 6001]], [[6000, 6001, 6003, 6010]], [[6000, 6001, 6003, 6010, 6011]],
    [[6000, 6000, 6000, 6000, 6000]], [[6000, 6000, 6000, 6000, 6001]], [[6000, 6000, 6000, 6001, 6001]],
    -- Exactly in the middle of two thousandths.
    [[5000, 5000, 5000, 5001, 5001, 5001]], [[1, 1, 1, 0, 0, 0]], [[999, 999, 999, 1000, 1000, 1000]],
    -- States of different sizes: a mean of means would be another number.
    [[5000], [7000, 7000, 7000, 7000, 7000]], [[5000, 5100], [7000, 7000, 7001]], [[7000, 7000, 7001], [5000, 5100]],
    [[5000, 5000], [6000, 6000]], [[5000, 5000], [6000, 6000], [4000]], [[5000, 5000], [], [6000, 6000], [9000]],
    [[4000, 4001, 4002], [3999, 5000, 5003], [6400]], [[12, 7], [120, 80, 95]], [[20005, 20010, 20020, 20090, 20099]]]
  l ++ (List.range 24).map fun n => (List.range 3).map fun s =>
    (List.range ((n + 2 * s) % 5)).map fun i => 4000 + (n * 37 + s * 211 + i * 503) % 997

def figures : Vectors where
  name := "rest/fuel-answer"
  rules := ["B-BR-AGENT-01"]
  cases := (lists.map fun states =>
    let areas := states.filterMap state
    let a := answer areas
    let money : Option Nat → Json := fun m => m.elim Json.null fun n => toJson (places n)
    vector (Json.mkObj [("areas", toJson (areas.map fun t =>
        let g := Nat.gcd t.sum t.stations
        [t.sum / g, t.stations / g, t.stations, t.low, t.high]))])
      (Json.mkObj [("status", toJson a.status.code), ("stations", toJson a.stations), ("mean", money a.mean),
        ("lowest", money a.low), ("highest", money a.high), ("cited", toJson a.low.isSome),
        ("citesMean", toJson a.mean.isSome)])).toArray

/-- Some of the words of `FindAnswerFuel`, with the product that each one means. -/
def words : List (String × String) := [("GASOLINE_REGULAR", "GASOLINE_REGULAR"), ("gasolina-comum", "GASOLINE_REGULAR"),
  ("gasolina", "GASOLINE_REGULAR"), ("GASOLINE_ADDITIVED", "GASOLINE_ADDITIVED"),
  ("gasolina-aditivada", "GASOLINE_ADDITIVED"), ("GASOLINE_PREMIUM_GRADE", "GASOLINE_PREMIUM_GRADE"),
  ("gasolina-premium", "GASOLINE_PREMIUM_GRADE"), ("ETHANOL", "ETHANOL"), ("etanol", "ETHANOL"), ("alcool", "ETHANOL"),
  ("DIESEL_S10", "DIESEL_S10"), ("diesel-s10", "DIESEL_S10"), ("diesel", "DIESEL_S10"), ("DIESEL_S500", "DIESEL_S500"),
  ("diesel-s500", "DIESEL_S500"), ("CNG", "CNG"), ("gnv", "CNG"), ("LPG_P13", "LPG_P13"), ("glp", "LPG_P13"),
  ("gas-de-cozinha", "LPG_P13")]

def ask (r : Request) : Reading :=
  question (fun w => List.lookup w words) (fun s => ["MT", "SP", "DF"].contains s)
    (fun c => ["5107925", "3550308"].contains c) r

def requests : List Request :=
  let fuel := (words.map (·.1) ++ ["", "Gasolina", "GASOLINA", "ethanol", "etanol ", "querosene", "diesel-s50"]).map
    fun w => (⟨true, [w], [], [], false⟩ : Request)
  let mixed := [[], ["etanol"], ["nafta"], ["etanol", "etanol"]].flatMap fun f =>
    [[], ["MT"], ["mt"], ["XX"], ["MT", "SP"]].flatMap fun s =>
      [[], ["5107925"], ["0000000"], ["5107925", "3550308"]].flatMap fun c =>
        [false, true].map fun o => (⟨true, f, s, c, o⟩ : Request)
  fuel ++ mixed ++ [⟨false, ["etanol"], [], [], false⟩, ⟨false, [], ["MT"], ["5107925"], true⟩,
    ⟨true, ["gnv"], ["SP"], [], false⟩, ⟨true, ["gnv"], ["DF"], [], false⟩, ⟨true, ["gnv"], [""], [], false⟩, ⟨true,
      ["gnv"], [], [""], false⟩,
    ⟨true, ["gnv"], [], ["3550308"], false⟩]

def questions : Vectors where
  name := "rest/fuel-question"
  rules := ["B-BR-AGENT-01"]
  cases := (requests.map fun r =>
    let place : Place → List Json := fun
      | .country => ["COUNTRY", Json.null, Json.null]
      | .uf s => ["STATE", toJson s, Json.null]
      | .city c => ["MUNICIPALITY", toJson (if c = "3550308" then "SP" else "MT"), toJson c]
    vector (Json.mkObj [("readable", toJson r.readable), ("fuel", toJson r.fuel), ("state", toJson r.uf),
        ("city", toJson r.city), ("other", toJson r.other)])
      (match ask r with
        | .asked f p => Json.mkObj [("fuel", toJson f), ("area", Json.arr (place p).toArray), ("refused", Json.null)]
        | .refused f c => Json.mkObj [("fuel", toJson ""), ("area", Json.null), ("refused", toJson [f, c])])).toArray

def vectors : List Vectors := [figures, questions]

end Abastevo.RestAnswer

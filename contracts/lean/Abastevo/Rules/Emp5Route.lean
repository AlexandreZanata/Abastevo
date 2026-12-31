import Abastevo.Kernel.Contract

/-! The stations that a planned route could use and the phone that guides it (`docs/enterprise/contract.md`,
B-BR-EMP-568 and 569). Metres, millilitres, centavos and thousandths of a real. -/

namespace Abastevo.Emp5Route

open Lean

/-! ### One station against the reference price (B-BR-EMP-569) -/

structure Price where
  source : Nat := 1
  product : Nat := 1
  unit : Nat := 1
  payment : Nat := 1
  milli : Int := 6000
  age : Int := 0
  deriving DecidableEq, Repr

structure Station where
  id : Nat
  price : Option Price
  metres : Int
  seconds : Int
  /-- The station pays for a plan, or has an agreement with this company. -/
  paid : Bool := false
  agreement : Bool := false
  deriving DecidableEq, Repr

structure Request where
  product : Nat := 1
  volume : Int := 100000
  metres : Int := 100000
  seconds : Int := 3600
  /-- Metres and millilitres of the measured consumption of the vehicle. -/
  consumption : Option (Int × Int) := some (10000, 1000)
  fresh : Int := 86400
  reference : Option Price := some {}
  deriving DecidableEq, Repr

structure Evaluation where
  id : Nat
  price : Option Price
  metres : Int
  seconds : Int
  fuel : Option Int := none
  cost : Option Int := none
  reference : Option Int := none
  candidate : Option Int := none
  gross : Option Int := none
  net : Option Int := none
  comparable : Bool := false
  reason : String := ""
  exceeds : Bool := false
  deriving DecidableEq, Repr

/-- Centavos of a volume at a price, half up. -/
def cents (volume milli : Int) : Int := (volume * milli + 5000) / 10000

/-- Why two prices cannot be compared, in the order of the code. -/
def gap (r : Request) (reference price : Price) : Option String :=
  if reference.source ≠ price.source then some "SOURCE_KIND_MISMATCH"
  else if reference.product ≠ price.product ∨ price.product ≠ r.product then some "PRODUCT_MISMATCH"
  else if reference.unit ≠ price.unit then some "UNIT_MISMATCH"
  else if reference.payment ≠ price.payment then some "PAYMENT_CONDITION_MISMATCH"
  else if r.fresh < reference.age ∨ r.fresh < price.age then some "STALE_PRICE"
  else none

/-- `EvaluateSuggestion`: `none` when the request itself is refused. -/
def evaluate (r : Request) (s : Station) : Option Evaluation :=
  if r.product = 0 ∨ r.volume ≤ 0 ∨ r.metres < 0 ∨ r.seconds < 0 ∨ r.fresh ≤ 0 ∨ s.metres < r.metres ∨
      s.seconds < r.seconds then none
  else if r.consumption.any (fun c => decide (c.1 ≤ 0) || decide (c.2 ≤ 0)) then none
  else
    let out : Evaluation :=
        { id := s.id, price := s.price, metres := s.metres - r.metres, seconds := s.seconds - r.seconds }
    match s.price with
    | none => some { out with reason := "NO_CANDIDATE_PRICE" }
    | some price =>
      if price.age < 0 ∨ price.milli ≤ 0 then none
      else
        let fuel := r.consumption.map fun c => (out.metres * c.2 + c.1 / 2) / c.1
        let cost := fuel.map (cents · price.milli)
        let out := { out with fuel := fuel, cost := cost, candidate := some (cents r.volume price.milli) }
        match r.reference with
        | none => some { out with reason := "NO_REFERENCE_PRICE" }
        | some reference =>
          if reference.age < 0 ∨ reference.milli ≤ 0 then none
          else
            let out := { out with reference := some (cents r.volume reference.milli) }
            match gap r reference price with
            | some reason => some { out with reason }
            | none =>
              let gross := cents r.volume reference.milli - cents r.volume price.milli
              some { out with
                comparable := true, gross := some gross, net := cost.map (gross - ·)
                exceeds := cost.any (fun c => decide (gross < c)) }

/-- Two prices are compared only when both are of the same kind of source, product, unit and payment and both are
recent; the product is the one that the vehicle takes. -/
@[rule "B-BR-EMP-569"]
theorem only_like_prices_are_compared (r : Request) (s : Station) (e : Evaluation) (h : evaluate r s = some e) :
    e.comparable = true ↔ ∃ a b, r.reference = some a ∧ s.price = some b ∧ a.source = b.source ∧
      a.product = b.product ∧ b.product = r.product ∧ a.unit = b.unit ∧ a.payment = b.payment ∧
      a.age ≤ r.fresh ∧ b.age ≤ r.fresh := by
  unfold evaluate at h
  split at h
  · simp at h
  · split at h
    · simp at h
    · cases price : s.price with
      | none => simp only [price, Option.some.injEq] at h; subst h; simp
      | some b =>
        simp only [price] at h
        split at h
        · simp at h
        · cases reference : r.reference with
          | none => simp only [reference, Option.some.injEq] at h; subst h; simp
          | some a =>
            simp only [reference] at h
            split at h
            · simp at h
            · cases why : gap r a b with
              | some reason =>
                simp only [why, Option.some.injEq] at h
                subst h
                simp only [Bool.false_eq_true, false_iff]
                rintro ⟨a', b', ha, hb, c⟩
                simp only [Option.some.injEq] at ha hb
                subst ha; subst hb
                obtain ⟨c1, c2, c3, c4, c5, c6, c7⟩ := c
                have x : ¬(a.product ≠ b.product ∨ b.product ≠ r.product) := by omega
                have y : ¬(r.fresh < a.age ∨ r.fresh < b.age) := by omega
                simp [gap, c1, c2, c3, c4, c5] at why
                omega
              | none =>
                simp only [why, Option.some.injEq] at h
                subst h
                simp only [true_iff]
                refine ⟨a, b, rfl, rfl, ?_⟩
                unfold gap at why
                repeat' split at why
                all_goals simp at why
                refine ⟨?_, ?_, ?_, ?_, ?_, ?_, ?_⟩ <;> omega

/-- A saving is shown only against a comparable price. With a measured consumption it is what remains after the fuel of
the detour, at the price of that station; without one no net saving is stated. -/
@[rule "B-BR-EMP-569"]
theorem a_net_saving_pays_the_detour_first (r : Request) (s : Station) (e : Evaluation) (h : evaluate r s = some e) :
    (∀ n, e.net = some n → e.comparable = true ∧ ∃ g c reference candidate, e.gross = some g ∧ e.cost = some c ∧
      e.reference = some reference ∧ e.candidate = some candidate ∧ g = reference - candidate ∧
      n + c + candidate = reference ∧
      (e.exceeds = true ↔ n < 0)) ∧
    (r.consumption = none → e.net = none ∧ e.cost = none) ∧ (e.comparable = false → e.gross = none ∧ e.net = none) := by
  unfold evaluate at h
  repeat' split at h
  all_goals first | (simp at h; done) | skip
  all_goals simp only [Option.some.injEq] at h
  all_goals subst h
  all_goals refine ⟨?_, ?_, ?_⟩
  all_goals try (intro n hn; simp at hn; done)
  all_goals try (intro hn; simp [hn]; done)
  all_goals try (intro hn; simp at hn; done)
  intro n hn
  cases c : r.consumption with
  | none => simp [c] at hn
  | some v =>
    simp only [c, Option.map_some, Option.some.injEq] at hn
    subst hn
    refine ⟨rfl, _, _, _, _, rfl, rfl, rfl, rfl, rfl, ?_, ?_⟩
    · simp only; omega
    · simp only [Option.map_some, Option.any_some, decide_eq_true_eq]; omega

/-! ### The list of stations -/

/-- What `RankSuggestions` compares: `a` comes before `b`. -/
def before (a b : Evaluation) : Bool :=
  if a.comparable ≠ b.comparable then a.comparable
  else match a.net, b.net with
    | some x, some y => if x ≠ y then decide (y < x) else rest a b
    | _, _ => rest a b
where
  rest (a b : Evaluation) : Bool :=
    match (if a.comparable && b.comparable then (match a.gross, b.gross with
      | some x, some y => if x ≠ y then some (decide (y < x)) else none | _, _ => none) else none) with
    | some r => r
    | none =>
      if a.metres ≠ b.metres then decide (a.metres < b.metres)
      else match a.price, b.price with
        | some p, some q => if p.milli ≠ q.milli then decide (p.milli < q.milli) else decide (a.id < b.id)
        | _, _ => decide (a.id < b.id)

def place (e : Evaluation) : List Evaluation → List Evaluation
  | [] => [e]
  | f :: rest => if before f e then f :: place e rest else e :: f :: rest

/-- A stable sort by `before`. -/
def rank (list : List Evaluation) : List Evaluation := list.foldr place []

/-- `a` may stand above `b`: a comparable price before one that is not, and no smaller net saving before a larger. -/
def Fair (a b : Evaluation) : Prop :=
  (b.comparable = true → a.comparable = true) ∧ ∀ y, b.net = some y → ∃ x, a.net = some x ∧ y ≤ x

/-- All the evaluations of one vehicle: either each comparable one has a net saving, or none has. -/
def OneVehicle (measured : Bool) (e : Evaluation) : Prop := e.net.isSome = (e.comparable && measured)

theorem fair_trans {a b c : Evaluation} (x : Fair a b) (y : Fair b c) : Fair a c := by
  refine ⟨fun h => x.1 (y.1 h), fun n h => ?_⟩
  obtain ⟨m, hm, le⟩ := y.2 n h
  obtain ⟨k, hk, le'⟩ := x.2 m hm
  exact ⟨k, hk, by omega⟩

theorem before_fair (measured : Bool) (a b : Evaluation) (ha : OneVehicle measured a) (hb : OneVehicle measured b) :
    (before a b = true → Fair a b) ∧ (before a b = false → Fair b a) := by
  unfold OneVehicle at ha hb
  cases ca : a.comparable <;> cases cb : b.comparable <;> cases na : a.net <;> cases nb : b.net <;>
    cases measured <;> simp [ca, cb, na, nb] at ha hb <;> (refine ⟨?_, ?_⟩ <;> intro h) <;>
    simp [before, ca, cb, na, nb] at h <;> refine ⟨by simp [ca, cb], ?_⟩ <;> intro y hy <;>
    simp [na, nb] at hy ⊢ <;> try simp at h
  all_goals subst hy
  all_goals split at h
  all_goals first | (simp at h; omega) | omega

theorem mem_place (e x : Evaluation) (l : List Evaluation) : x ∈ place e l ↔ x = e ∨ x ∈ l := by
  induction l with
  | nil => simp [place]
  | cons f rest ih =>
    unfold place
    split
    · simp only [List.mem_cons, ih]
      constructor
      · rintro (h | h | h)
        · exact .inr (.inl h)
        · exact .inl h
        · exact .inr (.inr h)
      · rintro (h | h | h)
        · exact .inr (.inl h)
        · exact .inl h
        · exact .inr (.inr h)
    · simp

theorem place_perm (e : Evaluation) (l : List Evaluation) : (place e l).Perm (e :: l) := by
  induction l with
  | nil => exact .refl _
  | cons f rest ih =>
    unfold place
    split
    · exact (ih.cons f).trans (.swap _ _ _)
    · exact .refl _

/-- The list keeps every station, puts what can be compared first, and never shows a smaller net saving above a larger
one. A paid plan or an agreement is not an input of the order, so the cases change both and expect the same list. -/
@[rule "B-BR-EMP-569"]
theorem the_list_is_ordered_by_what_the_vehicle_saves (measured : Bool) (list : List Evaluation)
    (one : ∀ e ∈ list, OneVehicle measured e) : (rank list).Perm list ∧ (rank list).Pairwise Fair := by
  induction list with
  | nil => exact ⟨.refl _, .nil⟩
  | cons e rest ih =>
    obtain ⟨perm, sorted⟩ := ih fun x h => one x (List.mem_cons_of_mem _ h)
    refine ⟨(place_perm e (rank rest)).trans (perm.cons e), ?_⟩
    have mine := one e (by simp)
    have theirs : ∀ x ∈ rank rest, OneVehicle measured x := fun x h =>
      one x (List.mem_cons_of_mem _ (perm.mem_iff.mp h))
    show (place e (rank rest)).Pairwise Fair
    generalize rank rest = l at sorted theirs
    induction l with
    | nil => simp [place]
    | cons f more ih' =>
      obtain ⟨top, sorted'⟩ := List.pairwise_cons.mp sorted
      have fine := before_fair measured f e (theirs f (by simp)) mine
      unfold place
      split
      · rename_i b
        refine List.pairwise_cons.mpr ⟨fun x h => ?_, ih' sorted' fun x h => theirs x (List.mem_cons_of_mem _ h)⟩
        rcases (mem_place e x more).mp h with rfl | h
        · exact fine.1 b
        · exact top x h
      · rename_i b
        have fe := fine.2 (by simpa using b)
        refine List.pairwise_cons.mpr ⟨fun x h => ?_, sorted⟩
        rcases List.mem_cons.mp h with rfl | h
        · exact fe
        · exact fair_trans fe (top x h)

/-! ### The points of a plan (B-BR-EMP-568) -/

/-- What `ValidateRoutePlanInput` says of the places of a plan, each one a number. -/
def points (places : List Nat) : String :=
  if 102 < places.length then "ROUTE_POINT_LIMIT"
  else if places.length < 2 then "VALIDATION_FAILED"
  else if places.eraseDups.length < places.length then "VALIDATION_FAILED" else "OK"

/-! ### One location subscription for two uses (B-BR-EMP-568) -/

inductive Use | tracking | guidance
  deriving DecidableEq, Repr

inductive Step | acquire (u : Use) | release (u : Use)
  deriving DecidableEq, Repr

structure Lease where
  active : List Use := []
  starts : Nat := 0
  stops : Nat := 0
  deriving DecidableEq

/-- `LocationLeaseCoordinator.acquire` and `release`. -/
def lease (l : Lease) : Step → Lease
  | .acquire u => { l with active := if u ∈ l.active then l.active else l.active ++ [u],
                           starts := l.starts + if l.active = [] then 1 else 0 }
  | .release u => { l with active := l.active.filter (· ≠ u),
                           stops := l.stops + if l.active ≠ [] ∧ l.active.filter (· ≠ u) = [] then 1 else 0 }

def leases (steps : List Step) : Lease := steps.foldl lease {}

/-- The phone listens to its location with one subscription, or with none: tracking and guidance never open a second
one, whatever the order and however often each one starts and stops. It carries no rule: the services of the phone
ask this coordinator nothing. -/
theorem the_phone_never_listens_twice (steps : List Step) :
    (leases steps).starts = (leases steps).stops + if (leases steps).active = [] then 0 else 1 := by
  have all : ∀ (steps : List Step) (l : Lease), l.starts = l.stops + (if l.active = [] then 0 else 1) →
      (steps.foldl lease l).starts = (steps.foldl lease l).stops +
        if (steps.foldl lease l).active = [] then 0 else 1 := by
    intro steps
    induction steps with
    | nil => intro l h; exact h
    | cons s rest ih =>
      intro l h
      refine ih (lease l s) ?_
      cases s with
      | acquire u =>
        by_cases e : l.active = []
        · simp [lease, e] at h ⊢; exact h
        · have : (if u ∈ l.active then l.active else l.active ++ [u]) ≠ [] := by split <;> simp [e]
          simp only [lease, this, e, ite_false] at h ⊢; omega
      | release u =>
        by_cases e : l.active = []
        · simp [lease, e] at h ⊢; exact h
        · by_cases z : l.active.filter (· ≠ u) = []
          · have both : l.active ≠ [] ∧ l.active.filter (· ≠ u) = [] := ⟨e, z⟩
            simp only [lease, e, ite_false, z, ite_true] at h ⊢
            simp [e]; omega
          · simp only [lease, e, z, and_false, ite_false] at h ⊢; omega
  exact all steps {} rfl

/-- A use that ended gets no more fixes, until it asks again: guidance that stops leaves tracking as it was. -/
theorem an_ended_use_gets_no_fix (l : Lease) (u v : Use) :
    v ∈ (lease l (.release u)).active ↔ v ∈ l.active ∧ v ≠ u := by simp [lease]

/-- `DrivingModePolicy`: from 1.5 m/s on, details are closed and four quick actions at most remain. -/
def driving (speed : Option Int) : Bool := match speed with | some v => decide (150 ≤ v) | none => false

def quick (speed : Option Int) (asked : List Nat) : List Nat :=
  if driving speed then asked.eraseDups.take 4 else asked.eraseDups

/-! ### Cases for the code -/

def optional : Option Int → Json | none => .null | some v => toJson v

def Price.json (p : Price) : Json := Json.mkObj [("source", p.source), ("product", p.product), ("unit", p.unit),
  ("payment", p.payment), ("milli", toJson p.milli), ("age", toJson p.age)]

def Station.json (s : Station) : Json := Json.mkObj [("id", s.id), ("price", (s.price.map Price.json).getD .null),
  ("metres", toJson s.metres), ("seconds", toJson s.seconds), ("paid", s.paid), ("agreement", s.agreement)]

def Request.json (r : Request) : Json := Json.mkObj [("product", r.product), ("volume", toJson r.volume),
  ("metres", toJson r.metres), ("seconds", toJson r.seconds),
  ("consumption", (r.consumption.map fun c => toJson [c.1, c.2]).getD .null), ("fresh", toJson r.fresh),
  ("reference", (r.reference.map Price.json).getD .null)]

def Evaluation.json (e : Evaluation) : Json := Json.mkObj [("id", e.id), ("metres", toJson e.metres),
  ("seconds", toJson e.seconds), ("fuel", optional e.fuel), ("cost", optional e.cost),
  ("reference", optional e.reference), ("candidate", optional e.candidate), ("gross", optional e.gross),
  ("net", optional e.net), ("comparable", e.comparable), ("reason", e.reason), ("exceeds", e.exceeds)]

def suggestionCases : Array Json :=
  let near : Station := { id := 1, price := some { milli := 5800 }, metres := 110000, seconds := 4000 }
  let prices : List (Option Price) := [none, some {}, some { source := 2 }, some { product := 2 }, some { unit := 2 },
    some { payment := 2 }, some { age := 86400 }, some { age := 86401 }, some { age := -1 }, some { milli := 0 },
    some { milli := 1 }, some { source := 2, product := 2 }, some { product := 2, unit := 2 },
    some { unit := 2, payment := 2 }, some { payment := 2, age := 86401 }]
  let requests : List Request := [{}, { product := 0 }, { product := 2 }, { volume := 0 }, { volume := 1 },
    { metres := -1 }, { metres := 110000 }, { metres := 110001 }, { seconds := -1 }, { seconds := 4000 },
    { seconds := 4001 }, { fresh := 0 }, { fresh := 1 }, { consumption := none }, { consumption := some (0, 1) },
    { consumption := some (1, 0) }, { consumption := some (3, 1) }, { consumption := some (20001, 1) },
    { consumption := some (20000, 1) }, { volume := 25000 }, { volume := 28999 }, { volume := 29000 }]
  let list : List (Request × Station) := (requests.map fun r => (r, near)) ++
    (prices.flatMap fun a => prices.map fun b => ({ reference := a }, { near with price := b })) ++
    [(({} : Request), { near with paid := true }), (({} : Request), { near with agreement := true })]
  (list.map fun (r, s) => vector (Json.mkObj [("request", r.json), ("station", s.json)])
    (((evaluate r s).map Evaluation.json).getD .null)).toArray

/-- The stations of one route, in every arrangement of their contracts. -/
def rankCases : Array Json := Id.run do
  let mut out := #[]
  let at_ (id : Nat) (milli : Int) (metres : Int) : Station :=
    { id, price := some { milli }, metres, seconds := 4000 }
  let lists : List (List Station) := [
    [at_ 1 6000 100000, at_ 2 5800 100000, at_ 3 5900 100000], [at_ 1 5800 190000, at_ 2 5990 100000],
    [at_ 3 6000 100000, at_ 2 6000 100000, at_ 1 6000 100000],
    [at_ 1 5000 110000, at_ 2 5001 100000, { at_ 3 5000 100000 with price := some { milli := 1, source := 2 } }],
    [{ at_ 1 0 120000 with price := some { milli := 9, source := 2 } }, at_ 2 9000 200000,
      { at_ 3 0 110000 with price := some { milli := 10, source := 2 } }],
    [at_ 4 5800 100000, at_ 3 5800 100001, at_ 2 5800 100000],
    [{ at_ 2 0 100000 with price := some { milli := 7, unit := 2 } },
        { at_ 1 0 100000 with price := some { milli := 7, unit := 2 } },
      { at_ 3 0 100000 with price := some { milli := 6, unit := 2 } }]]
  for r in ([{}, { consumption := none }, { consumption := some (1000, 500) }] : List Request) do
    for list in lists do
      for paid in ([[], [1], [2], [3], [1, 3]] : List (List Nat)) do
        for agreement in ([false, true] : List Bool) do
          let stations := list.map fun s =>
              { s with paid := paid.contains s.id, agreement := agreement && paid.contains s.id }
          out := out.push (vector (Json.mkObj [("request", r.json),
              ("stations", Json.arr (stations.map Station.json).toArray)])
            (toJson ((rank (stations.filterMap (evaluate r))).map (·.id))))
  return out

def pointCases : Array Json := ([[], [1], [1, 2], [1, 1], [1, 2, 1], List.range 101, List.range 102, List.range 103,
    List.range 101 ++ [0], List.range 102 ++ [0]].map fun places =>
  vector (Json.mkObj [("places", toJson places)]) (points places)).toArray

def Use.code : Use → String | tracking => "TRACKING" | guidance => "GUIDANCE"

/-- Every order of five steps. -/
def leaseCases : Array Json :=
  let steps : List Step := [.acquire .tracking, .acquire .guidance, .release .tracking, .release .guidance]
  let more (l : List (List Step)) : List (List Step) := l.flatMap fun s => steps.map fun x => s ++ [x]
  let all := (more [[]]) ++ more (more [[]]) ++ more (more (more [[]])) ++ more (more (more (more [[]])))
  (all.map fun s =>
    let l := leases s
    vector (Json.mkObj [("steps", Json.arr (s.map fun x => match x with
      | .acquire u => Json.arr #["ACQUIRE", u.code] | .release u => Json.arr #["RELEASE", u.code]).toArray)])
    (Json.mkObj [("active", toJson (l.active.map Use.code)), ("starts", l.starts), ("stops", l.stops)])).toArray

def drivingCases : Array Json := Id.run do
  let mut out := #[]
  for speed in [none, some 0, some 149, some 150, some 151, some 3000] do
    for asked in [[], [0], [0, 1, 2, 3], [3, 3, 2, 1, 0, 0], [0, 0, 0, 0, 1]] do
      out := out.push (vector (Json.mkObj [("speed", optional speed), ("asked", toJson asked)])
        (Json.mkObj [("driving", driving speed), ("quick", toJson (quick speed asked))]))
  return out

def vectors : List Vectors :=
  [⟨"emp5/suggestion", ["B-BR-EMP-569"], suggestionCases⟩, ⟨"emp5/suggestion-rank", ["B-BR-EMP-569"], rankCases⟩,
    ⟨"emp5/route-points", ["B-BR-EMP-568"], pointCases⟩, ⟨"emp5/location-lease", ["B-BR-EMP-568"], leaseCases⟩,
    ⟨"emp5/driving", ["B-BR-EMP-568"], drivingCases⟩]

end Abastevo.Emp5Route

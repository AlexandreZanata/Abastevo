import Abastevo.Rules.Emp5Route

/-! What the module document says of a planned route and of the guidance (`docs/enterprise/modules/gps-navigation.md`,
BR-ROUTE-002 to 005, 010 and 020 to 022). The stations are the ones of `Emp5Route`; new here is the whole command that
saves a plan, with the computation of the engine that comes with it. -/

namespace Abastevo.TrackingRoute

open Lean Emp5Route

/-! ### The plan that is saved -/

/-- An identifier as it arrives: absent, a canonical UUID or another text. -/
inductive Id | none | good | bad
  deriving DecidableEq, Repr

/-- `RouteWaypoint`: a place is a number, a text is its number of letters. -/
structure Point where
  place : Nat
  /-- The coordinates are on the Earth. -/
  valid : Bool := true
  label : Nat := 5
  note : Nat := 0
  source : String := "COORDINATES"
  own : Id := .none
  station : Id := .none
  deriving DecidableEq, Repr

/-- `RouteComputationInput`. -/
structure Computation where
  engine : Nat := 5
  data : Nat := 5
  profile : String := "CAR"
  kind : String := "PLANNING"
  metres : Int := 181000
  seconds : Int := 7200
  /-- It says when it was made. -/
  dated : Bool := true
  line : Nat := 2
  deriving DecidableEq, Repr

/-- `RoutePlanSaveCommand`. -/
structure Plan where
  expected : Option Int := none
  owner : String := "TRIP"
  ownerId : Id := .good
  points : List Point
  metres : Option Int := none
  source : Option String := none
  computation : Option Computation := none
  deriving DecidableEq, Repr

inductive Answer | ok | malformed | tooMany | invalid | unsupported
  deriving DecidableEq, Repr

def sources : List String := ["ORGANIZATION_PLACE", "STATION_CATALOG", "OFFLINE_MAP_SEARCH", "COORDINATES"]

def Point.ok (p : Point) : Bool :=
  decide (1 ≤ p.label ∧ p.label ≤ 160 ∧ p.note ≤ 280 ∧ p.source ∈ sources ∧ p.valid = true ∧ p.own ≠ .bad ∧
    p.station ≠ .bad ∧ (p.source = "ORGANIZATION_PLACE" → p.own ≠ .none) ∧
    (p.source = "STATION_CATALOG" → p.station ≠ .none))

/-- The loop of `ValidateRoutePlanInput`, which remembers the places that it saw. -/
def walk (seen : List Nat) : List Point → Bool
  | [] => true
  | p :: rest => p.ok && !seen.contains p.place && walk (p.place :: seen) rest

/-- The planned distance: with a source, of 1 metre to 100 000 km, and with a computation when the engine is named. -/
def Plan.distance (p : Plan) : Bool := match p.metres, p.source with
  | none, none => true
  | none, some _ | some _, none => false
  | some m, some s =>
    decide (0 < m ∧ m ≤ 100000000 ∧ (s = "MANUAL" ∨ s = "ENGINE") ∧ (s = "ENGINE" → p.computation ≠ none))

/-- `ValidateRouteComputation`. -/
def Computation.check (c : Computation) : Answer :=
  if c.kind ∉ ["PLANNING", "DEPARTURE", "RECALCULATION"] then .invalid
  else if c.profile ≠ "" ∧ c.profile ≠ "CAR" then .unsupported
  else if 1 ≤ c.engine ∧ c.engine ≤ 64 ∧ 1 ≤ c.data ∧ c.data ≤ 64 ∧ 0 ≤ c.metres ∧ c.metres ≤ 100000000 ∧
      0 ≤ c.seconds ∧ c.seconds ≤ 10000000 ∧ c.dated = true ∧ c.line ≤ 1000 then .ok
  else .invalid

/-- `RoutePlanSaveCommand.Validate`. -/
def save (p : Plan) : Answer :=
  if p.expected.any (· < 0) then .malformed
  else if p.source = some "ENGINE" ∧ p.computation = none then .invalid
  else if (p.owner ≠ "MISSION" ∧ p.owner ≠ "TRIP") ∨ p.ownerId ≠ .good then .invalid
  else if 102 < p.points.length then .tooMany
  else if p.points.length < 2 ∨ walk [] p.points = false ∨ p.distance = false then .invalid
  else match p.computation with
    | none => .ok
    | some c =>
      if c.check ≠ .ok then c.check
      else if p.source = some "ENGINE" ∧ p.metres ≠ some c.metres then .invalid
      else .ok

theorem walked (seen : List Nat) (l : List Point) :
    walk seen l = true ↔ (∀ p ∈ l, p.ok = true) ∧ (l.map (·.place)).Nodup ∧ ∀ p ∈ l, p.place ∉ seen := by
  induction l generalizing seen with
  | nil => simp [walk]
  | cons p rest ih =>
    simp only [walk, Bool.and_eq_true, Bool.not_eq_true', ih, List.map_cons, List.nodup_cons, List.mem_cons]
    constructor
    · rintro ⟨⟨a, b⟩, c, d, e⟩
      have new : p.place ∉ rest.map (·.place) := fun m => by
        obtain ⟨q, mq, eq⟩ := List.mem_map.mp m
        exact e q mq (.inl eq)
      refine ⟨?_, ⟨new, d⟩, ?_⟩
      · rintro q (rfl | m)
        · exact a
        · exact c q m
      · rintro q (rfl | m)
        · simpa using b
        · exact fun h => e q m (.inr h)
    · rintro ⟨a, ⟨b, c⟩, d⟩
      refine ⟨⟨a p (.inl rfl), by simpa using d p (.inl rfl)⟩, fun q m => a q (.inr m), c, fun q m => ?_⟩
      rintro (eq | h)
      · exact b (List.mem_map.mpr ⟨q, m, eq⟩)
      · exact d q (.inr m) h

theorem saved (p : Plan) (ok : save p = .ok) :
    ((p.owner = "MISSION" ∨ p.owner = "TRIP") ∧ p.ownerId = .good) ∧ (2 ≤ p.points.length ∧ p.points.length ≤ 102) ∧
      (∀ w ∈ p.points, w.ok = true) ∧ (p.points.map (·.place)).Nodup ∧ p.distance = true ∧
      ∀ c, p.computation = some c → c.check = .ok ∧ (p.source = some "ENGINE" → p.metres = some c.metres) := by
  unfold save at ok
  split at ok
  · simp at ok
  split at ok
  · simp at ok
  split at ok
  · simp at ok
  rename_i owner
  split at ok
  · simp at ok
  split at ok
  · simp at ok
  rename_i shape
  simp only [not_or, Bool.not_eq_false] at shape
  obtain ⟨all, distinct, _⟩ := (walked [] p.points).mp shape.2.1
  refine ⟨?_, by omega, all, distinct, shape.2.2, fun c is => ?_⟩
  rotate_left
  · simp only [is] at ok
    split at ok
    · rename_i bad; exact absurd ok bad
    rename_i good
    split at ok
    · simp at ok
    rename_i copied
    exact ⟨Decidable.not_not.mp good, fun engine => Decidable.not_not.mp fun other => copied ⟨engine, other⟩⟩
  simp only [not_or, Decidable.not_not] at owner
  refine ⟨?_, owner.2⟩
  by_cases m : p.owner = "MISSION"
  · exact .inl m
  · by_cases t : p.owner = "TRIP"
    · exact .inr t
    · exact absurd ⟨m, t⟩ owner.1

/-- A plan that is saved has an origin, a destination and at most a hundred stops between them, no two of them at the
same place, in the order in which they came. A plan of an own mission or trip with one point more than that is refused
with a code of its own, whatever else is wrong with its points, its distance or its computation. -/
@[rule "BR-ROUTE-002"]
theorem a_plan_has_two_to_a_hundred_and_two_places (p : Plan) :
    (save p = .ok → 2 ≤ p.points.length ∧ p.points.length ≤ 102 ∧ (p.points.map (·.place)).Nodup) ∧
      (102 < p.points.length → save p ≠ .ok ∧
        (p.expected = none → p.owner = "TRIP" ∨ p.owner = "MISSION" → p.ownerId = .good →
          (p.source = some "ENGINE" → p.computation ≠ none) → save p = .tooMany)) := by
  refine ⟨fun ok => ?_, fun over => ⟨fun ok => ?_, fun first owner id engine => ?_⟩⟩
  · obtain ⟨_, a, _, b, _⟩ := saved p ok; exact ⟨a.1, a.2, b⟩
  · have := (saved p ok).2.1; omega
  · have a : ¬(p.source = some "ENGINE" ∧ p.computation = none) := fun h => engine h.1 h.2
    have b : ¬((p.owner ≠ "MISSION" ∧ p.owner ≠ "TRIP") ∨ p.ownerId ≠ .good) := by
      rcases owner with o | o <;> simp [o, id]
    simp only [save, first, Option.any_none, Bool.false_eq_true, ite_false, a, b, over, ite_true]

/-- Every point of a saved plan says where it comes from: a place of the company and a station of the catalogue are
named by their identifier, the others come from the search of the offline map or were typed. A point of any other
origin, a text without a place among them, makes the whole plan be refused. -/
@[rule "BR-ROUTE-003"]
theorem every_point_says_where_it_comes_from (p : Plan) :
    (save p = .ok → ∀ w ∈ p.points, (w.source = "ORGANIZATION_PLACE" ∧ w.own = .good) ∨
        (w.source = "STATION_CATALOG" ∧ w.station = .good) ∨ w.source = "OFFLINE_MAP_SEARCH" ∨
        w.source = "COORDINATES") ∧
      ((∃ w ∈ p.points, w.source ∉ sources) → save p ≠ .ok) := by
  refine ⟨fun ok w m => ?_, fun ⟨w, m, strange⟩ ok => ?_⟩
  · have good := (saved p ok).2.2.1 w m
    simp only [Point.ok, decide_eq_true_eq] at good
    obtain ⟨_, _, _, known, _, own, station, place, catalogue⟩ := good
    simp only [sources, List.mem_cons, List.not_mem_nil, or_false] at known
    rcases known with k | k | k | k
    · refine .inl ⟨k, ?_⟩
      have := place k
      cases h : w.own <;> simp_all
    · refine .inr (.inl ⟨k, ?_⟩)
      have := catalogue k
      cases h : w.station <;> simp_all
    · exact .inr (.inr (.inl k))
    · exact .inr (.inr (.inr k))
  · have good := (saved p ok).2.2.1 w m
    simp only [Point.ok, decide_eq_true_eq] at good
    exact strange good.2.2.2.1

/-- A plan has no distance and no source, or a distance of at least one metre that was typed, or the very distance of the
computation that came with it when the engine is the source. An absent distance is never zero. -/
@[rule "BR-ROUTE-004"]
theorem a_planned_distance_has_a_source (p : Plan) (ok : save p = .ok) :
    (p.metres = none ↔ p.source = none) ∧
      ∀ m, p.metres = some m → 0 < m ∧
        (p.source = some "MANUAL" ∨ p.source = some "ENGINE" ∧
          ∃ c, p.computation = some c ∧ c.check = .ok ∧ c.metres = m) := by
  obtain ⟨_, _, _, _, distance, computed⟩ := saved p ok
  unfold Plan.distance at distance
  split at distance
  · rename_i a b; simp [a, b]
  · simp at distance
  · simp at distance
  · rename_i m s a b
    simp only [decide_eq_true_eq] at distance
    refine ⟨by simp [a, b], fun m' is => ?_⟩
    rw [a, Option.some.injEq] at is
    subst is
    refine ⟨distance.1, ?_⟩
    rcases distance.2.2.1 with k | k
    · exact .inl (by rw [b, k])
    · have := distance.2.2.2 k
      cases c : p.computation with
      | none => exact absurd c this
      | some c' =>
        have made := computed c' c
        have copy := made.2 (by rw [b, k])
        rw [a, Option.some.injEq] at copy
        exact .inr ⟨by rw [b, k], c', rfl, made.1, copy.symm⟩

def two : List Point := [{ place := 1 }, { place := 2 }]

/-- A distance that the computation next to it does not say is no copy of it, and a typed one may be any other. -/
theorem a_distance_of_the_engine_is_the_one_of_its_computation :
    save { points := two, metres := some 999, source := some "ENGINE", computation := some { metres := 181000 } } =
        .invalid ∧
      save { points := two, metres := some 999, source := some "MANUAL", computation := some { metres := 181000 } } =
        .ok := by decide

/-- What the server holds of BR-ROUTE-005: a saved computation names its engine and its map data, says when and why it
was made, how far and how long, and was made for a car. -/
theorem a_computation_says_how_it_was_made (p : Plan) (c : Computation) (ok : save p = .ok)
    (is : p.computation = some c) :
    1 ≤ c.engine ∧ 1 ≤ c.data ∧ c.dated = true ∧ 0 ≤ c.metres ∧ 0 ≤ c.seconds ∧
      c.kind ∈ ["PLANNING", "DEPARTURE", "RECALCULATION"] ∧ (c.profile = "" ∨ c.profile = "CAR") := by
  have good := ((saved p ok).2.2.2.2.2 c is).1
  unfold Computation.check at good
  split at good
  · simp at good
  rename_i kind
  split at good
  · simp at good
  rename_i car
  split at good
  · rename_i all
    obtain ⟨engine, _, data, _, metres, _, seconds, _, dated, _⟩ := all
    refine ⟨engine, data, dated, metres, seconds, Decidable.not_not.mp kind, ?_⟩
    by_cases e : c.profile = ""
    · exact .inl e
    · by_cases f : c.profile = "CAR"
      · exact .inr f
      · exact absurd ⟨e, f⟩ car
  · simp at good

/-! ### The stations on the way -/

/-- Each station keeps its own price, with its source and its age. A difference is stated only between two prices of the
same source, product, unit and payment that are both inside the limit of age; every other pair is shown side by side
with a reason and no difference. -/
@[rule "BR-ROUTE-020"]
theorem unlike_prices_are_shown_without_a_difference (r : Request) (s : Station) (e : Evaluation)
    (h : evaluate r s = some e) :
    e.price = s.price ∧
      ((e.gross ≠ none ∨ e.net ≠ none) → ∃ a b, r.reference = some a ∧ s.price = some b ∧ a.source = b.source ∧
        a.product = b.product ∧ a.unit = b.unit ∧ a.payment = b.payment ∧ a.age ≤ r.fresh ∧ b.age ≤ r.fresh) ∧
      (e.comparable = false → e.reason ≠ "" ∧ e.gross = none ∧ e.net = none) := by
  have like := only_like_prices_are_compared r s e h
  have saving := a_net_saving_pays_the_detour_first r s e h
  refine ⟨?_, fun some_ => ?_, fun no => ⟨?_, saving.2.2 no⟩⟩
  · unfold evaluate at h
    repeat' split at h
    all_goals first | (simp at h; done) | skip
    all_goals simp only [Option.some.injEq] at h
    all_goals subst h
    all_goals rfl
  · cases c : e.comparable with
    | false => obtain ⟨a, b⟩ := saving.2.2 c; rcases some_ with x | x <;> contradiction
    | true =>
      obtain ⟨a, b, x1, x2, x3, x4, _, x5, x6, x7, x8⟩ := like.mp c
      exact ⟨a, b, x1, x2, x3, x4, x5, x6, x7, x8⟩
  · intro silent
    unfold evaluate at h
    repeat' split at h
    all_goals first | (simp at h; done) | skip
    all_goals simp only [Option.some.injEq] at h
    all_goals subst h
    all_goals first | (simp at silent; done) | (simp at no; done) | skip
    rename_i why
    simp only at silent; subst silent
    unfold gap at why
    repeat' split at why
    all_goals simp at why

/-- The detour is the difference of two computed routes, never negative. Its fuel comes from the measured consumption of
the vehicle, so without one there is neither a cost nor a net value; with one, the net value is what is left of the
difference after that cost, and all the figures that make it are shown. -/
@[rule "BR-ROUTE-021"]
theorem a_net_value_shows_what_it_is_made_of (r : Request) (s : Station) (e : Evaluation)
    (h : evaluate r s = some e) :
    (e.metres = s.metres - r.metres ∧ e.seconds = s.seconds - r.seconds ∧ 0 ≤ e.metres ∧ 0 ≤ e.seconds) ∧
      (r.consumption = none → e.fuel = none ∧ e.cost = none ∧ e.net = none) ∧
      ∀ n, e.net = some n → ∃ g c, e.gross = some g ∧ e.cost = some c ∧ n = g - c ∧ e.fuel ≠ none := by
  unfold evaluate at h
  split at h
  · simp at h
  rename_i good
  repeat' split at h
  all_goals first | (simp at h; done) | skip
  all_goals simp only [Option.some.injEq] at h
  all_goals subst h
  all_goals refine ⟨⟨rfl, rfl, by simp only; omega, by simp only; omega⟩, fun no => by simp [no], fun n is => ?_⟩
  all_goals first | (simp at is; done) | skip
  cases c : r.consumption with
  | none => simp [c] at is
  | some v =>
    simp only [c, Option.map_some, Option.some.injEq] at is
    subst is
    exact ⟨_, _, rfl, rfl, rfl, by simp⟩

/-- Whatever each station pays or has agreed with the company, the list is the same: the stations that can be compared
come first, a smaller net value never stands above a larger one, and no station is left out. -/
@[rule "BR-ROUTE-022"]
theorem what_a_station_pays_changes_no_place (r : Request) (stations : List Station) (paid agreement : Station → Bool)
    (list : List Evaluation) (all : stations.mapM (evaluate r) = some list) :
    (stations.map fun s => { s with paid := paid s, agreement := agreement s }).mapM (evaluate r) = some list ∧
      (rank list).Perm list ∧ (rank list).length = stations.length ∧ (rank list).Pairwise Fair := by
  have parts : ∀ (stations : List Station) (list : List Evaluation), stations.mapM (evaluate r) = some list →
      (stations.map fun s => { s with paid := paid s, agreement := agreement s }).mapM (evaluate r) = some list ∧
        list.length = stations.length ∧ ∀ e ∈ list, ∃ s, evaluate r s = some e := by
    intro stations
    induction stations with
    | nil => intro list is; simp at is; subst is; simp
    | cons s rest ih =>
      intro list is
      cases one : evaluate r s with
      | none => simp [one] at is
      | some e =>
        cases more : rest.mapM (evaluate r) with
        | none => simp [one, more] at is
        | some tail =>
          simp only [List.mapM_cons, one, more, Option.pure_def, Option.bind_eq_bind, Option.bind_some,
            Option.some.injEq] at is
          subst is
          obtain ⟨a, b, c⟩ := ih tail more
          have same : evaluate r { s with paid := paid s, agreement := agreement s } = some e := one
          refine ⟨by simp [same, a], by simp [b], fun x m => ?_⟩
          rcases List.mem_cons.mp m with rfl | m
          · exact ⟨s, one⟩
          · exact c x m
  obtain ⟨a, b, c⟩ := parts stations list all
  have vehicle : ∀ e ∈ list, OneVehicle r.consumption.isSome e := by
    intro e m
    obtain ⟨s, is⟩ := c e m
    unfold evaluate at is
    repeat' split at is
    all_goals first | (simp at is; done) | skip
    all_goals simp only [Option.some.injEq] at is
    all_goals subst is
    all_goals simp [OneVehicle]
  obtain ⟨perm, fair⟩ := the_list_is_ordered_by_what_the_vehicle_saves r.consumption.isSome list vehicle
  exact ⟨a, perm, by rw [perm.length_eq, b], fair⟩

/-! ### Cases for the code -/

def Id.code : Id → String | none => "" | good => "GOOD" | bad => "BAD"

def Answer.code : Answer → String
  | ok => "OK" | malformed => "MALFORMED" | tooMany => "ROUTE_POINT_LIMIT" | invalid => "VALIDATION_FAILED"
  | unsupported => "ROUTE_PROFILE_UNSUPPORTED"

def Point.json (p : Point) : Json := Json.mkObj [("place", p.place), ("valid", p.valid), ("label", p.label),
  ("note", p.note), ("source", p.source), ("own", p.own.code), ("station", p.station.code)]

def Computation.json (c : Computation) : Json := Json.mkObj [("engine", c.engine), ("data", c.data),
  ("profile", c.profile), ("kind", c.kind), ("metres", toJson c.metres), ("seconds", toJson c.seconds),
  ("dated", c.dated), ("line", c.line)]

def Plan.json (p : Plan) : Json := Json.mkObj [("expected", optional p.expected), ("owner", p.owner),
  ("ownerId", p.ownerId.code), ("points", Json.arr (p.points.map Point.json).toArray), ("metres", optional p.metres),
  ("source", (p.source.map Json.str).getD .null), ("computation", (p.computation.map Computation.json).getD .null)]

def planCases : Array Json :=
  let first : Point := { place := 1 }
  let with_ (p : Point) : Plan := { points := [first, { p with place := 2 }] }
  let long (n : Nat) : List Point := (List.range n).map fun i => { place := i }
  let ids : List Id := [.none, .good, .bad]
  let points : List Point := (sources ++ ["TEXT_ONLY", ""]).flatMap (fun source => ids.flatMap fun own =>
      ids.map fun station => { place := 2, source, own, station }) ++
    [{ place := 2, valid := false }, { place := 2, label := 0 }, { place := 2, label := 1 },
      { place := 2, label := 160 }, { place := 2, label := 161 }, { place := 2, note := 280 },
      { place := 2, note := 281 }]
  let made : Computation := {}
  let computations : List Computation := [made] ++
    ["PLANNING", "DEPARTURE", "RECALCULATION", "LATER", ""].map (fun kind => { made with kind }) ++
    ["", "CAR", "TRUCK", "car"].map (fun profile => { made with profile }) ++
    [0, 1, 64, 65].flatMap (fun n => [{ made with engine := n }, { made with data := n }]) ++
    ([-1, 0, 100000000, 100000001] : List Int).map (fun metres => { made with metres }) ++
    ([-1, 0, 10000000, 10000001] : List Int).map (fun seconds => { made with seconds }) ++
    [{ made with dated := false }, { made with line := 0 }, { made with line := 1000 }, { made with line := 1001 },
      { made with kind := "LATER", profile := "TRUCK" }, { made with profile := "TRUCK", engine := 0 }]
  let distances : List (Option Int × Option String) := ([none, some (-1), some 0, some 1, some 999, some 180999,
      some 181000, some 181001, some 100000000, some 100000001] : List (Option Int)).flatMap fun metres =>
    [none, some "MANUAL", some "ENGINE", some "GUESS"].map fun source => (metres, source)
  let plans : List Plan := points.map with_ ++
    [0, 1, 2, 3, 101, 102, 103].map (fun n => { points := long n }) ++
    [{ points := [first, first] }, { points := [first, { place := 2 }, first] },
      { points := long 102 ++ [first], metres := some 0, source := some "GUESS" },
      { points := long 102 ++ [first], owner := "ASSET" }, { points := long 103, computation := some { kind := "" } },
      { points := long 103, source := some "ENGINE" }] ++
    (["MISSION", "TRIP", "ASSET", ""].flatMap fun owner => ids.map fun ownerId => { points := two, owner, ownerId }) ++
    ([-1, 0, 5] : List Int).map (fun e => { points := two, expected := some e }) ++
    [{ points := [], expected := some (-1) }] ++
    computations.map (fun c => { points := two, computation := some c }) ++
    distances.flatMap (fun (metres, source) => [{ points := two, metres, source },
      { points := two, metres, source, computation := some made }])
  (plans.map fun p => vector p.json (save p).code).toArray

def vectors : List Vectors :=
  [⟨"tracking/route-plan", ["BR-ROUTE-002", "BR-ROUTE-003", "BR-ROUTE-004", "BR-ROUTE-005"], planCases⟩]

end Abastevo.TrackingRoute
